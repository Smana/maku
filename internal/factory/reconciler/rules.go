// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/rulebook"
)

const (
	cmdRemember = "/factory remember"
	cmdForget   = "/factory forget"

	// ruleWindow is how long after a task ends its issue and pull request are still read for them.
	ruleWindow = 14 * 24 * time.Hour
	// rulePoll is how often an ended task is read within ruleWindow.
	rulePoll = 10 * time.Minute
)

// RuleProposer proposes a rule on a repository's AGENTS.md; *rulebook.Service implements it.
type RuleProposer interface {
	Propose(ctx context.Context, repository string, rule rulebook.Rule) (rulebook.Result, error)
}

// ruleWindowOpen reports whether rule commands should be read for t at now: always true while
// non-terminal, and for 14 days after entering a terminal phase other than PhaseStopped (superseded
// or cancelled tasks do not poll comments).
func ruleWindowOpen(t *v1alpha1.Task, now time.Time) bool {
	if t.Status.Phase == v1alpha1.PhaseStopped {
		return false
	}
	if !v1alpha1.TerminalPhase(t.Status.Phase) {
		return true
	}
	return t.Status.PhaseSince != nil && now.Sub(t.Status.PhaseSince.Time) <= ruleWindow
}

// ruleScans throttles per-process GitHub scans for rule commands so repeated reconciles
// within the scan interval (30s non-terminal, 10m terminal) do not re-fetch comments.
// Failed scans are not recorded so controller-runtime backoff retries immediately.
type ruleScans struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (s *ruleScans) due(task string, now time.Time, every time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.last[task]
	if !ok || now.Before(last) {
		return true
	}
	return now.Sub(last) >= every
}

func (s *ruleScans) mark(task string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		s.last = map[string]time.Time{}
	}
	s.last[task] = now
}

func (s *ruleScans) forget(task string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.last, task)
}

type ruleComment struct {
	comment   forge.Comment
	number    int
	sourceURL string
	cmd       ruleCommand
}

// ruleCommands reads `/factory remember` and `/factory forget` comments from the task's pull
// request (when present) and issue, executes them against the broker, marks each processed comment
// handled before queuing its reply in status.outbox, and returns the terminal requeue interval
// while the 14-day window is open.
func (r *Reconciler) ruleCommands(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (time.Duration, error) {
	now := r.Now()
	if r.Rules == nil || !ruleWindowOpen(t, now) {
		return 0, nil
	}
	terminal := v1alpha1.TerminalPhase(t.Status.Phase)
	var requeue time.Duration
	if terminal {
		requeue = rulePoll
	}
	if (t.Status.PullRequest == nil || t.Status.PullRequest.Number <= 0) && t.Spec.Issue <= 0 {
		return requeue, nil
	}
	every := heldScanEvery
	if terminal {
		every = rulePoll
	}
	if !r.ruleScans.due(t.Name, now, every) {
		return requeue, nil
	}

	var raw []ruleComment
	if t.Status.PullRequest != nil && t.Status.PullRequest.Number > 0 {
		prNum := t.Status.PullRequest.Number
		pr, err := r.gh(ctx).PullRequest(ctx, prNum)
		if err != nil {
			return requeue, err
		}
		for _, c := range pr.Comments {
			raw = append(raw, ruleComment{
				comment:   c,
				number:    prNum,
				sourceURL: fmt.Sprintf("https://github.com/%s/pull/%d#issuecomment-%d", t.Spec.Repository, prNum, c.ID),
			})
		}
	}
	if t.Spec.Issue > 0 {
		cs, err := r.gh(ctx).RecentComments(ctx, t.Spec.Issue)
		if err != nil {
			return requeue, err
		}
		for _, c := range cs {
			raw = append(raw, ruleComment{
				comment:   c,
				number:    t.Spec.Issue,
				sourceURL: fmt.Sprintf("https://github.com/%s/issues/%d#issuecomment-%d", t.Spec.Repository, t.Spec.Issue, c.ID),
			})
		}
	}

	var cands []ruleComment
	for _, cand := range raw {
		c := cand.comment
		if c.Edited || slices.Contains(t.Status.Handled, c.ID) || forge.SameLogin(c.Author, cfg.FactoryLogin) {
			continue
		}
		cmd, ok := parseRuleCommand(c.Body)
		if !ok {
			continue
		}
		cand.cmd = cmd
		cands = append(cands, cand)
	}
	slices.SortFunc(cands, func(a, b ruleComment) int {
		if d := a.comment.At.Compare(b.comment.At); d != 0 {
			return d
		}
		return cmp.Compare(a.comment.ID, b.comment.ID)
	})

	for _, cand := range cands {
		if err := r.handleRuleComment(ctx, cfg, t, cand); err != nil {
			return requeue, err
		}
	}
	r.ruleScans.mark(t.Name, now)
	return requeue, nil
}

// handleRuleComment answers one command once. A person with write access is enough: the rule is only
// proposed, and they could open that pull request by hand.
func (r *Reconciler) handleRuleComment(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, cand ruleComment) error {
	c := cand.comment
	allowed := false
	if r.CanWrite != nil {
		var err error
		if allowed, err = r.CanWrite(ctx, t.Spec.Repository, c.Author); err != nil {
			return err
		}
	}
	if !allowed {
		r.refuseInput(cfg, t, c.ID, c.Author, cand.number, "`/factory "+cand.cmd.Verb+"`")
		return nil
	}
	if cand.cmd.Verb == "forget" {
		markHandled(t, c.ID)
		narrateOn(t, cand.number, narrate.RuleForget(c.ID, t.Spec.Repository))
		return nil
	}
	res, err := r.Rules.Propose(ctx, t.Spec.Repository, rulebook.Rule{Text: cand.cmd.Text, Source: cand.sourceURL, Ref: cand.number})
	if err != nil {
		_, why, known := rulebook.Explain(err)
		if !known || errors.Is(err, rulebook.ErrBusy) {
			return err // the pass is tried again
		}
		markHandled(t, c.ID)
		narrateOn(t, cand.number, narrate.RuleRefused(c.ID, c.Author, why))
		return nil
	}
	markHandled(t, c.ID)
	narrateOn(t, cand.number, narrate.RuleProposed(c.ID, res))
	return nil
}

// ruleCommand is a parsed `/factory remember` or `/factory forget` comment command.
type ruleCommand struct {
	Verb string // "remember" or "forget"
	Text string // the rule; empty for a bare `/factory remember`
}

// parseRuleCommand parses `/factory remember <text>` (with multi-line continuation up to a
// blank line or code fence) or `/factory forget` using the same fence, quote, and line
// anchoring rules as commandLine.
func parseRuleCommand(body string) (ruleCommand, bool) {
	lines := strings.Split(body, "\n")
	fenced := false
	for i, raw := range lines {
		if l := strings.TrimSpace(raw); strings.HasPrefix(l, "```") || strings.HasPrefix(l, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		trimmed := strings.TrimRight(raw, " \t\r")
		if trimmed == cmdRemember {
			return ruleCommand{Verb: "remember"}, true
		}
		if rest, ok := strings.CutPrefix(trimmed, cmdRemember+" "); ok {
			parts := []string{strings.TrimSpace(rest)}
			for _, cont := range lines[i+1:] {
				c := strings.TrimSpace(cont)
				if c == "" || strings.HasPrefix(c, "```") || strings.HasPrefix(c, "~~~") {
					break
				}
				parts = append(parts, c)
			}
			return ruleCommand{Verb: "remember", Text: strings.Join(parts, " ")}, true
		}
		if trimmed == cmdForget || strings.HasPrefix(trimmed, cmdForget+" ") {
			return ruleCommand{Verb: "forget"}, true
		}
	}
	return ruleCommand{}, false
}
