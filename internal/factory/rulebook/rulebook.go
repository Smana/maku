// SPDX-License-Identifier: Apache-2.0

// Package rulebook proposes a rule a person taught as a pull request on the file a repository's coding
// agents read, AGENTS.md. A repository has one such pull request at a time; Maku never merges it.
package rulebook

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/redact"
)

const (
	// Branch is the one branch a repository's proposed rules live on.
	Branch = "maku/rules"

	agentsFile = "AGENTS.md"
	claudeFile = "CLAUDE.md"
	prTitle    = "docs: rules taught in Maku"
	// listEnd ends the description's list, where the next rule goes.
	listEnd = "<!-- maku:rules -->"
)

// Statuses of a Result.
const (
	Proposed        = "proposed"         // this call wrote the rule to the pull request
	AlreadyProposed = "already_proposed" // the open pull request held it
	AlreadyMerged   = "already_merged"   // the default branch holds it
)

var (
	// ErrNoConnection reports a repository without a GitHub connection that can write.
	ErrNoConnection = errors.New("rulebook: the repository has no connection that can write")
	// ErrLinked reports a repository whose guidance files are links, which GitHub's API cannot write through.
	ErrLinked = errors.New("rulebook: AGENTS.md and CLAUDE.md are links")
	// ErrBusy reports a file or branch that changed under both attempts.
	ErrBusy = errors.New("rulebook: the file changed meanwhile")
)

// LinkedError names the guidance file(s) that are links when no regular file exists; it unwraps to ErrLinked.
type LinkedError struct {
	Files []string
}

// Error implements error.
func (e *LinkedError) Error() string {
	if len(e.Files) == 1 {
		return fmt.Sprintf("rulebook: %s is a link", e.Files[0])
	}
	return ErrLinked.Error()
}

// Unwrap matches ErrLinked.
func (*LinkedError) Unwrap() error { return ErrLinked }

// Git is a repository's write connection; *forge.GitHub implements it.
type Git interface {
	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
	BranchFile(ctx context.Context, path, ref string) (text, blob string, found bool, err error)
	CreateBranch(ctx context.Context, branch, base string) error
	DeleteBranch(ctx context.Context, branch string) error
	UpdateFile(ctx context.Context, path, branch, message string, content []byte, blob string) error
	CreatePR(ctx context.Context, base, head, title, body string, draft bool) (forge.PR, error)
	EditPR(ctx context.Context, number int, title, body string) (forge.PR, error)
	PullRequestForBranchInto(ctx context.Context, branch, base string) (int, error)
	PullRequest(ctx context.Context, number int) (forge.PR, error)
}

var _ Git = (*forge.GitHub)(nil)

// Rule is what a person taught or a recurring-pain fix proposes. Source is a link to where it was
// taught, Evidence is an anonymous recurring-pain summary (R11), Ref is the issue or pull request;
// any of them may be empty.
type Rule struct {
	Text     string
	Source   string
	Evidence string
	Ref      int
}

// ProposeOptions configures optional behavior when proposing a rule.
type ProposeOptions struct {
	// ReplaceFirst lists existing rule texts whose 30-day before/after impact showed no improvement
	// (R12). When the section is full, matching rules are removed before older rules.
	ReplaceFirst []string
}

// Result is where a rule is now. Number and URL are zero for AlreadyMerged.
type Result struct {
	Status  string   `json:"status"`
	File    string   `json:"file"`
	Text    string   `json:"text"`
	Number  int      `json:"number,omitempty"`
	URL     string   `json:"url,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

type repoLock struct {
	mu   sync.Mutex
	refs int
}

// Service proposes rules. Git is a repository's connection, false when it has none that can write.
// Locks are per repository and refcounted so unrelated repositories never block each other inside
// one replica and idle entries are deleted; retries handle races across maku-factory replicas.
type Service struct {
	Git    func(repository string) (Git, bool)
	Redact *redact.Redactor

	mu    sync.Mutex // guards locks
	locks map[string]*repoLock
}

func (s *Service) lock(repository string) func() {
	key := strings.ToLower(repository)
	s.mu.Lock()
	if s.locks == nil {
		s.locks = map[string]*repoLock{}
	}
	l := s.locks[key]
	if l == nil {
		l = &repoLock{}
		s.locks[key] = l
	}
	l.refs++
	s.mu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		s.mu.Lock()
		l.refs--
		if l.refs == 0 {
			delete(s.locks, key)
		}
		s.mu.Unlock()
	}
}

// isRetryable reports a race on the file SHA (409) or the rules branch (422 reference already exists).
func isRetryable(err error) bool {
	return forge.IsConflict(err) || errors.Is(err, forge.ErrBranchExists)
}

// file is the guidance file a rule goes to, as it is at one ref.
type file struct {
	path, text, blob string
	note             bool // a CLAUDE.md beside it does not import it
}

// pick is the file a rule goes to at ref: AGENTS.md, else a regular CLAUDE.md, else a new AGENTS.md.
// A run reads CLAUDE.md only while there is no AGENTS.md, so a new one would hide it.
func pick(ctx context.Context, git Git, ref string) (file, error) {
	agents, ablob, afound, aerr := git.BranchFile(ctx, agentsFile, ref)
	if aerr != nil && !errors.Is(aerr, forge.ErrNotAFile) {
		return file{}, fmt.Errorf("rulebook: read %s: %w", agentsFile, aerr)
	}
	claude, cblob, cfound, cerr := git.BranchFile(ctx, claudeFile, ref)
	if cerr != nil && !errors.Is(cerr, forge.ErrNotAFile) {
		return file{}, fmt.Errorf("rulebook: read %s: %w", claudeFile, cerr)
	}
	switch {
	case aerr == nil && afound:
		imports := strings.Contains(claude, "@AGENTS.md") || strings.Contains(claude, "@./AGENTS.md")
		return file{path: agentsFile, text: agents, blob: ablob, note: cerr == nil && cfound && !imports}, nil
	case cerr == nil && cfound:
		return file{path: claudeFile, text: claude, blob: cblob}, nil
	case aerr != nil || cerr != nil:
		var files []string
		if aerr != nil {
			files = append(files, agentsFile)
		}
		if cerr != nil {
			files = append(files, claudeFile)
		}
		return file{}, &LinkedError{Files: files}
	}
	return file{path: agentsFile}, nil
}

// Propose adds rule to repository's open rules pull request, or opens one. The same rule twice writes
// nothing. A *RefusedError or *FileTooLargeError is the person's to fix.
func (s *Service) Propose(ctx context.Context, repository string, rule Rule) (Result, error) {
	return s.ProposeWith(ctx, repository, rule, ProposeOptions{})
}

// ProposeWith is Propose with additional options such as R12 replacement priority for unhelpful rules.
func (s *Service) ProposeWith(ctx context.Context, repository string, rule Rule, opts ProposeOptions) (Result, error) {
	text, err := CleanText(rule.Text, s.Redact)
	if err != nil {
		return Result{}, err
	}
	rule.Text = text
	git, ok := s.Git(repository)
	if !ok {
		return Result{}, ErrNoConnection
	}
	unlock := s.lock(repository)
	defer unlock()
	res, err := propose(ctx, git, rule, opts)
	if isRetryable(err) {
		if res, err = propose(ctx, git, rule, opts); isRetryable(err) {
			return Result{}, ErrBusy
		}
	}
	return res, err
}

func propose(ctx context.Context, git Git, rule Rule, opts ProposeOptions) (Result, error) {
	info, err := git.RepositoryInfo(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("rulebook: read the default branch: %w", err)
	}
	base := info.DefaultBranch
	f, err := pick(ctx, git, base)
	if err != nil {
		return Result{}, err
	}
	if has(f.text, rule.Text) {
		return Result{Status: AlreadyMerged, File: f.path, Text: rule.Text}, nil
	}
	pr, err := openPR(ctx, git, base)
	if err != nil {
		return Result{}, err
	}
	if pr.Number > 0 {
		if f, err = pick(ctx, git, Branch); err != nil {
			return Result{}, err
		}
		if has(f.text, rule.Text) {
			return Result{Status: AlreadyProposed, File: f.path, Text: rule.Text, Number: pr.Number, URL: pr.URL}, nil
		}
	}
	updated, removed := addWithPriority(f.text, rule.Text, rule.Ref, opts.ReplaceFirst)
	if len(updated) > MaxFileBytes {
		return Result{}, &FileTooLargeError{File: f.path, Size: len(updated)}
	}
	if pr.Number == 0 {
		// A merged or closed pull request may have left its branch, at an old commit.
		if err := git.DeleteBranch(ctx, Branch); err != nil {
			return Result{}, fmt.Errorf("rulebook: %w", err)
		}
		if err := git.CreateBranch(ctx, Branch, base); err != nil {
			return Result{}, fmt.Errorf("rulebook: %w", err)
		}
	}
	if err := git.UpdateFile(ctx, f.path, Branch, prTitle, []byte(updated), f.blob); err != nil {
		return Result{}, fmt.Errorf("rulebook: write %s: %w", f.path, err)
	}
	item := entry(rule, removed, opts.ReplaceFirst)
	if pr.Number == 0 {
		pr, err = git.CreatePR(ctx, base, Branch, prTitle, newBody(f, item), false)
	} else {
		pr, err = git.EditPR(ctx, pr.Number, pr.Title, extend(pr.Body, item))
	}
	if err != nil {
		return Result{}, fmt.Errorf("rulebook: the rules pull request: %w", err)
	}
	return Result{Status: Proposed, File: f.path, Text: rule.Text, Number: pr.Number, URL: pr.URL, Removed: removed}, nil
}

// openPR is the open pull request from Branch into base, the zero PR when there is none.
func openPR(ctx context.Context, git Git, base string) (forge.PR, error) {
	n, err := git.PullRequestForBranchInto(ctx, Branch, base)
	if err != nil {
		return forge.PR{}, fmt.Errorf("rulebook: find the rules pull request: %w", err)
	}
	if n == 0 {
		return forge.PR{}, nil
	}
	pr, err := git.PullRequest(ctx, n)
	if err != nil {
		return forge.PR{}, fmt.Errorf("rulebook: read the rules pull request: %w", err)
	}
	if pr.State != "OPEN" {
		return forge.PR{}, nil
	}
	return pr, nil
}

// entry is rule in the pull request's description, with what it removed.
func entry(rule Rule, removed, replaceFirst []string) string {
	var b strings.Builder
	b.WriteString("- " + rule.Text)
	if rule.Evidence == "" && rule.Source != "" {
		fmt.Fprintf(&b, " ([where it was taught](%s))", rule.Source)
	}
	b.WriteString("\n")
	if ev := strings.TrimSpace(rule.Evidence); ev != "" {
		lines := strings.Split(ev, "\n")
		fmt.Fprintf(&b, "  - %s\n", lines[0])
		for _, extra := range lines[1:] {
			fmt.Fprintf(&b, "  %s\n", extra)
		}
	}
	unhelpful := make(map[string]bool, len(replaceFirst))
	for _, u := range replaceFirst {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			unhelpful[trimmed] = true
		}
	}
	for _, r := range removed {
		if unhelpful[r] {
			fmt.Fprintf(&b, "  - Removes a rule that did not help, to stay under %d bytes: %s\n", MaxSectionBytes, r)
		} else {
			fmt.Fprintf(&b, "  - Removes the oldest rule, to stay under %d bytes: %s\n", MaxSectionBytes, r)
		}
	}
	return b.String()
}

func newBody(f file, entry string) string {
	b := fmt.Sprintf("Adds to `%s`, which every Maku run and most local coding agents read:\n\n%s%s\n\n", f.path, entry, listEnd)
	if f.note {
		b += "Claude Code reads `CLAUDE.md` when there is one, and this repository's does not import `AGENTS.md`. " +
			"To have it follow these rules too, add the line `@AGENTS.md` to `CLAUDE.md`.\n\n"
	}
	return b + "Maku opened this pull request and adds each new rule to it. It never merges it: the rules apply once a person does.\n"
}

// extend is body with entry at the end of its list, or at its own end when a person removed the mark.
func extend(body, entry string) string {
	if before, after, ok := strings.Cut(body, listEnd); ok {
		return before + entry + listEnd + after
	}
	return strings.TrimRight(body, "\n") + "\n\n" + entry
}
