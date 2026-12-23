// SPDX-License-Identifier: Apache-2.0

package policyview

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/reconciler"
	"github.com/Smana/maku/internal/factory/renderproof"
)

// BacktestRequest is one edited policy file, binding set, or reusable policy to replay.
type BacktestRequest struct {
	Kind     string             `json:"kind"`
	File     string             `json:"file,omitempty"`
	Bindings []config.Binding   `json:"bindings,omitempty"`
	Policy   string             `json:"policy,omitempty"`
	Spec     *config.PolicySpec `json:"spec,omitempty"`
}

// BacktestSource reads the immutable pull request, its checks, and its recorded diff.
type BacktestSource interface {
	PullRequest(ctx context.Context, number int) (forge.PR, error)
	PullRequestChecks(ctx context.Context, number int) (forge.Checks, error)
	Diff(ctx context.Context, base, head string) (forge.Diff, error)
}

// BacktestCounts summarizes every newest per-policy decision considered.
type BacktestCounts struct {
	Considered int `json:"considered"`
	Changed    int `json:"changed"`
	Unchanged  int `json:"unchanged"`
	Unknown    int `json:"unknown"`
	Matched    int `json:"matched"`
}

// BacktestRow is one changed or unknown decision, linked to its real pull request.
type BacktestRow struct {
	PullRequest int                `json:"pullRequest"`
	URL         string             `json:"url"`
	Policy      string             `json:"policy"`
	Before      reconciler.Outcome `json:"before"`
	After       reconciler.Outcome `json:"after"`
	Change      string             `json:"change"`
}

// Backtest is the last-30-days replay. Rows contains changes and unknowns, never unchanged rows.
type Backtest struct {
	Valid      bool           `json:"valid"`
	Errors     []string       `json:"errors,omitempty"`
	Repository string         `json:"repository"`
	Since      string         `json:"since"`
	Counts     BacktestCounts `json:"counts"`
	Rows       []BacktestRow  `json:"rows"`
}

type replayRecord struct {
	pr       evidence.PR
	decision RecentDecision
}

// Replay re-decides recent recorded diffs under an edited policy. Missing immutable references,
// unreadable diffs, oracle findings and a proof the record cannot answer for are unknown rather than unchanged.
func Replay(ctx context.Context, cfg *config.Config, rc *config.Repository, rep evidence.Report, req BacktestRequest, recent Recent, source BacktestSource) Backtest {
	out := Backtest{Repository: rc.Name, Since: recent.Since, Rows: []BacktestRow{}}
	classes, errs := replayClasses(cfg, rc, rep, req)
	if len(errs) > 0 {
		out.Errors = errs
		return out
	}
	out.Valid = true
	prs := map[int]evidence.PR{}
	for _, pr := range recent.pullRequests {
		prs[pr.Number] = pr
	}
	latest := map[string]bool{}
	var records []replayRecord
	for _, d := range recent.Decisions {
		key := fmt.Sprintf("%d\x00%s", d.PullRequest, d.Policy)
		if latest[key] {
			continue
		}
		latest[key] = true
		records = append(records, replayRecord{pr: prs[d.PullRequest], decision: d})
	}
	cache := prefetch(ctx, records, classes, source)
	for _, rec := range records {
		d := rec.decision
		out.Counts.Considered++
		row := BacktestRow{PullRequest: d.PullRequest, URL: d.CommentURL, Policy: d.Policy,
			Before: reconciler.Outcome{Verdict: d.Outcome, Reason: recordedReason(d.Reason)}, Change: "unknown"}
		if !reachedJudge(d) {
			out.Counts.Unchanged++
			continue
		}
		cl := classes[d.Policy]
		input, err := replayInputFor(ctx, rec, cl, source, cache)
		if err == nil && cl != nil && cl.Oracle != nil {
			err = errors.New("oracle findings were not recorded")
		}
		if err != nil {
			row.After = reconciler.Outcome{Verdict: "unknown", Reason: "diff_unrecorded"}
			out.Counts.Unknown++
			out.Rows = append(out.Rows, row)
			continue
		}
		rows := toDecisionRows(d.Rows)
		dec := reconciler.DecideRecordedPolicy(rows, input.diff, input.checks, d.Policy, cl)
		if !replaysProof(rows.Proof, rc.Classes[d.Policy].Proof, cl) && proofDecides(rows, input, d.Policy, cl) {
			row.After = reconciler.Outcome{Verdict: "unknown", Reason: "diff_unrecorded"}
			out.Counts.Unknown++
			out.Rows = append(out.Rows, row)
			continue
		}
		row.After = reconciler.Outcome{Verdict: dec.Verdict, Reason: dec.Reason}
		if dec.Matched == d.Policy && (dec.Verdict == "arm" || dec.Verdict == "shadow") {
			out.Counts.Matched++
		}
		if row.Before == row.After {
			out.Counts.Unchanged++
			continue
		}
		row.Change = "changed"
		out.Counts.Changed++
		out.Rows = append(out.Rows, row)
	}
	return out
}

// replaysProof reports whether the record's proof= stands for cl's proof: it is a reading of the
// proof in force, so of no other. A class without a proof reads none.
func replaysProof(recorded string, inForce *config.Proof, cl *config.Class) bool {
	if cl == nil || cl.Proof == nil {
		return true
	}
	return recorded != "" && reflect.DeepEqual(inForce, cl.Proof)
}

// proofDecides reports whether the outcome turns on what the proof finds: a proof that holds and one
// that refuses do not give the same. A rule that refuses before the proof gives the same.
func proofDecides(rows decision.Rows, input replayInput, policy string, cl *config.Class) bool {
	outcome := func(proof string) reconciler.Outcome {
		rows.Proof = proof
		d := reconciler.DecideRecordedPolicy(rows, input.diff, input.checks, policy, cl)
		return reconciler.Outcome{Verdict: d.Verdict, Reason: d.Reason}
	}
	return outcome("ok") != outcome(renderproof.ReasonFields)
}

// reachedJudge reports whether d got past front checks and evidence to the policy's own rows.
// Decisions that stopped earlier (author, approval, trailer, pause, evidence, steering/upkeep) are
// unaffected by policy edits and keep their recorded outcome.
func reachedJudge(d RecentDecision) bool {
	if d.Rows.Evidence != "" && d.Rows.Evidence != "-" && d.Rows.Evidence != "ok" {
		return false
	}
	if d.Reason == "steering_path" || d.Reason == "upkeep_path" {
		return false
	}
	if d.Rows.Evidence == "ok" || d.Rows.Gated {
		return true
	}
	for _, v := range []string{d.Rows.Shape, d.Rows.Holdout, d.Rows.Oracle, d.Rows.Age, d.Rows.Proof} {
		if v != "" && v != "-" {
			return true
		}
	}
	return false
}

func toDecisionRows(r DecisionRows) decision.Rows {
	return decision.Rows{
		Files:    r.Files,
		MaxFiles: r.MaxFiles,
		Lines:    r.Lines,
		MaxLines: r.MaxLines,
		Counted:  r.Counted,
		Shape:    r.Shape,
		Holdout:  r.Holdout,
		Oracle:   r.Oracle,
		Age:      r.Age,
		Proof:    r.Proof,
		Evidence: r.Evidence,
		Paused:   r.Paused,
		Capped:   r.Capped,
		Gated:    r.Gated,
		Reviewer: r.Reviewer,
	}
}

func needsChecks(cl *config.Class) bool {
	return cl != nil && (cl.ReleaseAgeCheck != "" || len(cl.HoldoutChecks) > 0)
}

func recordedReason(reason string) string {
	if reason == "clean" || reason == "armed" {
		return ""
	}
	return reason
}

// replayParallel bounds the pull requests a backtest reads at once. Each costs about five GitHub
// reads (the pull request, its checks, the compare and both sides of each file), some 2.5 s in
// all: read one after another, ai-native-ref's 17 decided pull requests outlast the broker's 15 s
// call to the factory.
const replayParallel = 6

type replayKey struct {
	pr   int
	head string
}

// prefetch reads each judged record's diff (and checks when needed), replayParallel at once.
func prefetch(ctx context.Context, records []replayRecord, classes map[string]*config.Class, source BacktestSource) map[replayKey]replayInput {
	cache := map[replayKey]replayInput{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, replayParallel)
	wantChecks := map[replayKey]bool{}
	var order []replayRecord
	seen := map[replayKey]bool{}
	for _, rec := range records {
		if !reachedJudge(rec.decision) {
			continue
		}
		k := replayKey{pr: rec.decision.PullRequest, head: rec.decision.Head}
		if needsChecks(classes[rec.decision.Policy]) {
			wantChecks[k] = true
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		order = append(order, rec)
	}
	for _, rec := range order {
		k := replayKey{pr: rec.decision.PullRequest, head: rec.decision.Head}
		readChecks := wantChecks[k]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			got := buildReplayInput(ctx, rec, readChecks, source)
			mu.Lock()
			cache[k] = got
			mu.Unlock()
		}()
	}
	wg.Wait()
	return cache
}

type replayInput struct {
	diff   forge.Diff
	checks forge.Checks
	err    error
}

func replayInputFor(ctx context.Context, rec replayRecord, cl *config.Class, source BacktestSource, cache map[replayKey]replayInput) (replayInput, error) {
	k := replayKey{pr: rec.decision.PullRequest, head: rec.decision.Head}
	got, ok := cache[k]
	if !ok {
		got = buildReplayInput(ctx, rec, needsChecks(cl), source)
		cache[k] = got
	}
	if got.err != nil {
		return replayInput{}, got.err
	}
	return replayInput{
		diff: forge.Diff{
			Base:  copyStrings(got.diff.Base),
			Head:  copyStrings(got.diff.Head),
			Files: append([]forge.FileStat(nil), got.diff.Files...),
		},
		checks: got.checks,
	}, nil
}

func copyStrings(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func buildReplayInput(ctx context.Context, rec replayRecord, readChecks bool, source BacktestSource) replayInput {
	if source == nil || rec.pr.MergeCommitOid == "" || rec.decision.Head == "" {
		return replayInput{err: errors.New("the recorded diff references are unavailable")}
	}
	diff, err := source.Diff(ctx, rec.pr.MergeCommitOid+"^1", rec.decision.Head)
	if err != nil {
		return replayInput{err: errors.New("the recorded diff is unavailable")}
	}
	var checks forge.Checks
	if readChecks {
		if rec.decision.Head != rec.pr.HeadRefOid {
			return replayInput{err: errors.New("the recorded checks are unavailable")}
		}
		checks, err = source.PullRequestChecks(ctx, rec.pr.Number)
		if err != nil {
			return replayInput{err: errors.New("the recorded checks are unavailable")}
		}
	}
	return replayInput{diff: diff, checks: checks}
}

func replayClasses(cfg *config.Config, rc *config.Repository, rep evidence.Report, req BacktestRequest) (map[string]*config.Class, []string) {
	out := map[string]*config.Class{}
	switch req.Kind {
	case "", "file":
		pv := Check(cfg, rc, rep, req.File)
		if !pv.Valid {
			return nil, pv.Errors
		}
		next, err := mergepolicy.Parse([]byte(req.File))
		if err != nil {
			return nil, []string{err.Error()}
		}
		checked, err := mergepolicy.ValidateFile(next, rc, cfg)
		if err != nil {
			return nil, strings.Split(err.Error(), "\n")
		}
		for name, resolved := range checked.Classes {
			cl := resolved.Class
			out[name] = &cl
		}
	case "binding":
		pv := CheckBindings(cfg, rc, rep, req.Bindings)
		if !pv.Valid {
			return nil, pv.Errors
		}
		for _, b := range req.Bindings {
			p, ok := cfg.Policies[b.Name]
			if !ok {
				continue
			}
			cl, refused := config.Resolve(b.Name, p.Spec, b, policyContext(cfg), rc.Merge)
			if refused != nil {
				return nil, []string{fmt.Sprintf("%s: %s: %s", b.Name, refused.Reason, refused.Message)}
			}
			out[b.Name] = &cl
		}
	case "policy":
		if req.Spec == nil || req.Policy == "" {
			return nil, []string{"policy and spec are required"}
		}
		pv := CheckPolicy(cfg, req.Policy, *req.Spec, "", func(string) bool { return true })
		if !pv.Valid {
			return nil, pv.Errors
		}
		for _, b := range rc.Bindings {
			if b.Name != req.Policy {
				continue
			}
			cl, refused := config.Resolve(req.Policy, *req.Spec, b, policyContext(cfg), rc.Merge)
			if refused != nil {
				return nil, []string{fmt.Sprintf("%s: %s: %s", b.Name, refused.Reason, refused.Message)}
			}
			out[req.Policy] = &cl
		}
	default:
		return nil, []string{"backtest kind is file, binding or policy"}
	}
	return out, nil
}
