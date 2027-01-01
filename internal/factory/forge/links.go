// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/go-github/v92/github"
)

// IssueRef names one issue of one repository.
type IssueRef struct {
	Repository string // owner/name
	Number     int
}

// String is the reference as GitHub writes it: owner/name#12.
func (r IssueRef) String() string { return fmt.Sprintf("%s#%d", r.Repository, r.Number) }

func (r IssueRef) key() IssueRef {
	return IssueRef{Repository: strings.ToLower(r.Repository), Number: r.Number}
}

// LinkPermissions is all that a token linking issues holds: GitHub asks for issues: write, and gives
// every token metadata: read.
func LinkPermissions() map[string]string {
	return map[string]string{"issues": "write", "metadata": "read"}
}

// BlockedBy are the database ids of the issues that block issue number, closed ones and those of other
// repositories too: one page of 100. One that this connection's token may not read is left out.
func (g *GitHub) BlockedBy(ctx context.Context, number int) ([]int64, error) {
	iss, _, err := g.rest.Issues.ListBlockedBy(ctx, g.owner, g.name, int64(number), &github.ListOptions{PerPage: 100})
	g.mark(err)
	if err != nil {
		return nil, wrap("list what blocks an issue", err)
	}
	ids := make([]int64, 0, len(iss))
	for _, i := range iss {
		ids = append(ids, i.GetID())
	}
	return ids, nil
}

// AddBlockedBy marks issue number as blocked by the issue whose database id is blockerID, which may be
// in another repository.
func (g *GitHub) AddBlockedBy(ctx context.Context, number int, blockerID int64) error {
	_, _, err := g.rest.Issues.AddBlockedBy(ctx, g.owner, g.name, int64(number), github.IssueDependencyRequest{IssueID: blockerID})
	g.mark(err)
	return wrap("mark an issue as blocked", err)
}

// LinkRepo is what a link needs of one repository's connection; *GitHub has it.
type LinkRepo interface {
	IssueID(ctx context.Context, number int) (int64, error)
	SubIssues(ctx context.Context, number int) ([]SubIssue, error)
	AddSubIssue(ctx context.Context, parent int, childID int64) error
	BlockedBy(ctx context.Context, number int) ([]int64, error)
	AddBlockedBy(ctx context.Context, number int, blockerID int64) error
}

// Links links the issues of one owner's repositories to one another. It reads the links an issue has and
// adds only what is missing, so a call after a failure finishes the first one. For one goroutine.
type Links struct {
	repos map[string]LinkRepo // by lowercased owner/name
	ids   map[IssueRef]int64  // database ids read so far, by key
}

// NewLinks links through repos, a connection by owner/name.
func NewLinks(repos map[string]LinkRepo) *Links {
	l := &Links{repos: make(map[string]LinkRepo, len(repos)), ids: map[IssueRef]int64{}}
	for name, r := range repos {
		l.repos[strings.ToLower(name)] = r
	}
	return l
}

// ConnectLinks mints one token over repositories (owner/name, all of one owner) with LinkPermissions, as
// the App of o, and links through it. One token for all of them: a link is listed only to a token that
// may read both of its issues. o's Repository and Permissions are unused.
func ConnectLinks(ctx context.Context, o Options, repositories []string) (*Links, error) {
	if len(repositories) == 0 {
		return nil, errors.New("forge: only repositories of one owner can be linked")
	}
	var owner string
	names := make([]string, 0, len(repositories))
	unique := make([]string, 0, len(repositories))
	seen := make(map[string]bool, len(repositories))
	for i, r := range repositories {
		own, name, _ := strings.Cut(r, "/")
		if i == 0 {
			owner = own
		}
		if !repoRE.MatchString(r) || !strings.EqualFold(own, owner) {
			return nil, errors.New("forge: only repositories of one owner can be linked")
		}
		key := strings.ToLower(r)
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, r)
		names = append(names, name)
	}
	tok, err := Mint(ctx, o.HTTP, o.APIURL, MintOptions{AppIDFile: o.AppIDFile, KeyFile: o.PrivateKeyFile, Owner: owner,
		Repositories: names, Permissions: LinkPermissions()})
	if err != nil {
		return nil, err
	}
	repos := make(map[string]LinkRepo, len(unique))
	for _, r := range unique {
		o.Repository = r
		g, err := ConnectTokens(ctx, o, fixedToken(tok.Value))
		if err != nil {
			return nil, err
		}
		repos[r] = g
	}
	return NewLinks(repos), nil
}

// fixedToken is one token already minted, for a connection that ends before it expires.
type fixedToken string

// Token implements TokenSource.
func (t fixedToken) Token(context.Context) (string, error) { return string(t), nil }

// SubIssues puts under parent each of children that is not there yet, in their order.
func (l *Links) SubIssues(ctx context.Context, parent IssueRef, children []IssueRef) error {
	repo, err := l.repo(parent)
	if err != nil {
		return err
	}
	have, err := repo.SubIssues(ctx, parent.Number)
	if err != nil {
		return fmt.Errorf("%s: %w", parent, err)
	}
	for _, s := range have {
		if s.ID != 0 {
			l.ids[IssueRef{Repository: s.Repository, Number: s.Number}.key()] = s.ID
		}
	}
	for _, c := range children {
		id, err := l.id(ctx, c)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(have, func(s SubIssue) bool { return s.ID == id }) {
			continue
		}
		if err := repo.AddSubIssue(ctx, parent.Number, id); err != nil {
			return fmt.Errorf("%s under %s: %w", c, parent, err)
		}
	}
	return nil
}

// BlockedBy marks issue as blocked by each of blockers that does not block it yet.
func (l *Links) BlockedBy(ctx context.Context, issue IssueRef, blockers []IssueRef) error {
	if len(blockers) == 0 {
		return nil
	}
	repo, err := l.repo(issue)
	if err != nil {
		return err
	}
	have, err := repo.BlockedBy(ctx, issue.Number)
	if err != nil {
		return fmt.Errorf("%s: %w", issue, err)
	}
	for _, b := range blockers {
		id, err := l.id(ctx, b)
		if err != nil {
			return err
		}
		if slices.Contains(have, id) {
			continue
		}
		if err := repo.AddBlockedBy(ctx, issue.Number, id); err != nil {
			return fmt.Errorf("%s blocked by %s: %w", issue, b, err)
		}
	}
	return nil
}

// id is an issue's database id, read once.
func (l *Links) id(ctx context.Context, ref IssueRef) (int64, error) {
	if id, ok := l.ids[ref.key()]; ok {
		return id, nil
	}
	repo, err := l.repo(ref)
	if err != nil {
		return 0, err
	}
	id, err := repo.IssueID(ctx, ref.Number)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", ref, err)
	}
	l.ids[ref.key()] = id
	return id, nil
}

func (l *Links) repo(ref IssueRef) (LinkRepo, error) {
	if r, ok := l.repos[strings.ToLower(ref.Repository)]; ok {
		return r, nil
	}
	return nil, fmt.Errorf("%s: %w", ref, ErrNoConnection)
}
