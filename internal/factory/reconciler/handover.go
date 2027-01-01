// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/dependency"
	"github.com/Smana/maku/internal/hardening"
	"github.com/Smana/maku/internal/projectwire"
)

const (
	// What one handover quotes at most, as its sentence says.
	handoverChars = 2000 // of the description
	handoverFiles = 50
	// handoverTitle bounds a title, in bytes: folded, one of 256 characters can be thousands long.
	handoverTitle = 300
	// maxHandovers is how many are read for one task: their texts fill its brief long before.
	maxHandovers = 10
	// handoverCap bounds them all: a resumed run carries this brief, and what was queued since has to fit under
	// reviseCap beside it.
	handoverCap = 6 << 10
)

// handoverCut ends a text that the brief has no room for.
const handoverCut = "\n⟦cut: this brief has no room for the rest⟧\n"

// handover is what an issue leaves to a task that waited for it (PJ8). What GitHub did not say is left empty.
type handover struct {
	Repository string // owner/name
	Issue      int
	Title      string
	PR         int      // the pull request that merged it
	Closed     bool     // it was closed without one
	Version    string   // the version of its repository that has it, "" when a merge was enough
	Secret     bool     // it may come from a private repository, for a public one or another owner's: only Version passes
	Text       string   // the pull request's description, the issue's when it was closed without one
	Files      []string // what the pull request changed
}

// handOver is text, a first brief of t, with what the issues that t waited for leave to it.
func (r *Reconciler) handOver(ctx context.Context, t *v1alpha1.Task, text, nonce string) (string, error) {
	done, more, err := r.handovers(ctx, t)
	if err != nil {
		return "", err
	}
	return withHandover(text, done, more, nonce, t), nil
}

// handovers are what the issues that t waited for leave to it, and how many more there are. Only a project's task gets
// any. From its own repository it is what was done since the Start: its agent reads the rest in the code. From another
// one, which its agent cannot read, it is everything; from one that this factory does not serve, nothing.
func (r *Reconciler) handovers(ctx context.Context, t *v1alpha1.Task) (done []handover, more int, err error) {
	if t.Spec.Project == nil {
		return nil, 0, nil
	}
	deps, err := r.blockers(ctx, t)
	if err != nil {
		return nil, 0, err
	}
	for _, d := range deps {
		own := strings.EqualFold(d.Repository, t.Spec.Repository)
		f, served := r.gh(ctx), own
		if !own && r.Clients != nil {
			f, _, served = r.Clients(d.Repository)
		}
		switch {
		case d.Why != "", !served, own && !d.At.After(t.Spec.Project.Start.Time):
		case len(done) == maxHandovers:
			more++
		default:
			h := handover{Repository: d.Repository, Issue: d.Number, Version: d.Version, Secret: !own} // until GitHub says more
			if err := r.readHandover(ctx, f, t.Spec.Repository, d, &h); err != nil {                   // no run waits for it
				r.log().Warn("a handover is not whole", "task.id", t.Name, "err", err)
			}
			done = append(done, h)
		}
	}
	return done, more, nil
}

// readHandover fills h with what d left to a task of repository, from f, the connection of its own. It stops at the
// first thing that GitHub does not say, with what it has.
func (r *Reconciler) readHandover(ctx context.Context, f TaskForge, repository string, d dependency.Issue, h *handover) error {
	if h.Secret { // another repository's
		from, err := f.Public(ctx)
		if err != nil {
			return err
		}
		if !from { // the private repositories of one owner share it
			if to, err := r.gh(ctx).Public(ctx); err != nil || to || !projectwire.SameOwner(d.Repository, repository) {
				return err
			}
		}
		h.Secret = false
		rd, err := r.dependencyReader(ctx, d.Repository)
		if err != nil {
			return err
		}
		rd.Forge = f
		read, err := rd.Read(ctx, []int{d.Number}) // the project says no more than that it is done
		if err != nil {
			return err
		}
		d = read[0]
	}
	trust := r.Cfg.Current().TrustPolicy(d.Repository, hardening.Approved)
	// passes: whoever merged or closed it had read the text. One that changed since is its author's alone.
	passes := func(login, association string, changed bool) bool {
		return !trust.Withholds(trust.LevelOf(hardening.Author{Login: login, Association: association}, !changed))
	}
	iss, err := f.Issue(ctx, d.Number)
	if err != nil {
		return err
	}
	if passes(iss.Author, iss.Association, len(iss.EditedSince(d.At)) > 0) {
		h.Title, h.Text = iss.Title, iss.Body
	}
	h.PR = d.Pull
	if h.PR == 0 { // no task of Maku's did it: a person's pull request, or none
		linked, err := f.LinkedPullRequests(ctx, d.Number)
		if err != nil {
			return err
		}
		var last time.Time
		for _, l := range linked {
			if l.MergedAt.After(last) && strings.EqualFold(l.Repository, d.Repository) {
				h.PR, last = l.Number, l.MergedAt
			}
		}
	}
	if h.PR == 0 {
		h.Closed = true
		return nil
	}
	h.Text = ""
	pr, err := f.PullRequest(ctx, h.PR)
	if err != nil {
		return err
	}
	if passes(pr.Author, "", pr.BodyEditedAt.After(pr.MergedAt)) {
		h.Text = pr.Body
	}
	files, err := f.PullFiles(ctx, h.PR)
	for _, p := range files {
		h.Files = append(h.Files, p.Path)
	}
	return err
}

// withHandover is text, a first brief, with what t waited for before what its issue asks. They take what the rest of
// the brief leaves. When not even their sentences fit, the issue gives way to a pointer: the room has it, and nothing
// else has them.
func withHandover(text string, done []handover, more int, nonce string, t *v1alpha1.Task) string {
	issue, pointer := snapshotBlock(t, "TASK-DATA-"+nonce), snapshotPointer(t)
	if !strings.Contains(text, issue) {
		issue = pointer
	}
	before, after, ok := strings.Cut(text, issue)
	if !ok {
		return text
	}
	for _, issue := range []string{issue, pointer} {
		if b := handoverBlock(done, more, nonce, firstCap-len(before)-len(issue)-len(after)); b != "" {
			return before + b + issue + after
		}
	}
	return text
}

// handoverBlock tells a run what was done before its task could start: a sentence for each of done, then its text,
// fenced, sanitised and quoted as what it is, text from GitHub. more counts those it does not tell of.
//
// The block is at most budget bytes: every sentence, then, under handoverCap, an even share of what is left for each
// text. "" when there is nothing to say, or no room for the sentences.
func handoverBlock(done []handover, more int, nonce string, budget int) string {
	fence := "HANDOVER-DATA-" + nonce
	open := "What this task waited for is done. What it changed follows, so that you can build on it.\n" +
		untrustedNotice(fence) + "\n" + fence + "\n" + untrustedHeader + "\n"
	shut := fence + "\n\n"
	if more > 0 {
		shut = fmt.Sprintf("⟦and %d more⟧\n", more) + shut
	}
	used := len(open) + len(shut)
	var said, texts []string
	var shortest []int // the texts, by length: what one leaves of its share goes to the longer ones
	for _, h := range done {
		s, text := h.told(nonce)
		if s == "" || slices.Contains(said, s) {
			continue
		}
		shortest = append(shortest, len(said))
		said, texts = append(said, s), append(texts, text)
		used += len(s) + min(len(text), len(handoverCut))
	}
	if len(said) == 0 || used > budget {
		return ""
	}
	room := max(min(budget, handoverCap)-used, 0)
	slices.SortStableFunc(shortest, func(a, b int) int { return cmp.Compare(len(texts[a]), len(texts[b])) })
	for n, i := range shortest {
		least := min(len(texts[i]), len(handoverCut)) // counted above
		if share := least + room/(len(shortest)-n); len(texts[i]) > share {
			texts[i] = cut(texts[i], share-len(handoverCut)) + handoverCut
		}
		room -= len(texts[i]) - least
	}
	var b strings.Builder
	b.WriteString(open)
	for i := range said {
		b.WriteString(said[i] + texts[i])
	}
	b.WriteString(shut)
	return b.String()
}

// told is h's sentence, and its text with every line of GitHub's quoted: none can start a line, so none closes the
// fence or reads as this task's acceptance checks (the harness's loop_policy.acceptance).
func (h handover) told(nonce string) (said, text string) {
	inert := func(s string) string { return strings.ReplaceAll(clean(s), nonce, "⟦nonce⟧") }
	line := func(s string) string { return cut(strings.ReplaceAll(inert(s), "\n", " "), handoverTitle) }
	if h.Secret {
		if h.Version == "" {
			return "", ""
		}
		return "This task waited for work that is in " + line(h.Version) + ".\n", ""
	}
	said = fmt.Sprintf("This task waited for %s#%d", h.Repository, h.Issue)
	if h.Title != "" {
		said += `, "` + line(h.Title) + `"`
	}
	switch {
	case h.PR > 0:
		said += fmt.Sprintf(". It was merged in pull request #%d", h.PR)
	case h.Closed:
		said += ". It was closed without a pull request"
	default:
		said += ". It is done"
	}
	if h.Version != "" {
		said += " and is in " + line(h.Version)
	}
	said += "."
	description := firstChars(strings.TrimSpace(h.Text), handoverChars)
	switch files := len(h.Files) > 0; {
	case description != "" && files:
		said += " Its description (first 2,000 characters) and its changed files (first 50) follow."
	case description != "":
		said += " Its description (first 2,000 characters) follows."
	case files:
		said += " Its changed files (first 50) follow."
	}
	var b strings.Builder
	if description != "" {
		b.WriteString(quote(inert(description)) + "\n")
	}
	for i, f := range h.Files {
		if i == 0 {
			b.WriteString("Changed files:\n")
		}
		if i == handoverFiles {
			fmt.Fprintf(&b, "⟦and %d more⟧\n", len(h.Files)-i)
			break
		}
		b.WriteString(quote(line(f)) + "\n")
	}
	return said + "\n", b.String()
}

// firstChars is s's first n characters.
func firstChars(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}
