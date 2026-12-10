// SPDX-License-Identifier: Apache-2.0

package policyview

import (
	"context"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

type fakeBacktestSource struct{ lines map[int]int }

func (f fakeBacktestSource) PullRequest(_ context.Context, number int) (forge.PR, error) {
	return forge.PR{Number: number, Author: "ogenki-agents[bot]", BaseRef: "main", HeadRef: "agent/recorded",
		HeadSHA: fmt.Sprintf("%040x", number)}, nil
}

func (f fakeBacktestSource) PullRequestChecks(_ context.Context, _ int) (forge.Checks, error) {
	return forge.Checks{Runs: []forge.Check{{Name: "lint", State: "SUCCESS", Conclusion: "SUCCESS", App: forge.ActionsApp}}}, nil
}

func (f fakeBacktestSource) Diff(_ context.Context, _, head string) (forge.Diff, error) {
	number, _ := strconv.ParseInt(head[len(head)-1:], 16, 0)
	n := f.lines[int(number)]
	return forge.Diff{Base: map[string]string{"docs/a.md": "old\n"}, Head: map[string]string{"docs/a.md": "new\n"},
		Files: []forge.FileStat{{Path: "docs/a.md", Status: "modified", Additions: n}}}, nil
}

func replayFixture(t *testing.T) (*config.Config, Recent) {
	t.Helper()
	cfg := boundRig(t)
	cfg.FactoryLogin = "ogenki-agent-factory[bot]"
	cfg.AgentsLogin = "ogenki-agents[bot]"
	cfg.Templates = map[string]config.Template{"solo": {Roles: []string{"reviewer"}}}
	for i := range cfg.Repositories {
		cfg.Repositories[i].Merge.MaxPerDay = 5
	}
	var prs []evidence.PR
	for _, tc := range []struct {
		number, lines int
		merge         bool
	}{{1, 12, true}, {2, 5, true}, {3, 5, false}} {
		head := fmt.Sprintf("%040x", tc.number)
		marker := decision.Marker(head, "docs", "shadow", "shadow_would_arm", decision.Rows{Counted: true, Files: 1, MaxFiles: 5,
			Lines: tc.lines, MaxLines: 20, Shape: "ok", Holdout: "ok", Reviewer: "glm-5.3"})
		pr := evidence.PR{Number: tc.number, HeadRefOid: head, BaseRefName: "main", Comments: []evidence.Comment{{
			Author: evidence.Actor{Login: cfg.FactoryLogin}, CreatedAt: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), Body: marker}}}
		if tc.merge {
			pr.MergeCommitOid = fmt.Sprintf("%040x", tc.number+100)
		}
		prs = append(prs, pr)
	}
	return cfg, ReadRecent("Smana/cloud-native-ref", "2026-11-01", cfg.FactoryLogin, prs)
}

func TestBacktestChangesOnlyRealDecisionsAndMarksUnknown(t *testing.T) {
	cfg, recent := replayFixture(t)
	spec := cfg.Policies["docs"].Spec
	spec.MaxModifiedLines = 10
	source := fakeBacktestSource{lines: map[int]int{1: 12, 2: 5, 3: 5}}
	got := Replay(t.Context(), cfg, &cfg.Repositories[0], evidence.Report{}, BacktestRequest{Kind: "policy", Policy: "docs", Spec: &spec}, recent, source)
	if !got.Valid || got.Counts != (BacktestCounts{Considered: 3, Changed: 1, Unchanged: 1, Unknown: 1, Matched: 1}) {
		t.Fatalf("%+v", got)
	}
	if len(got.Rows) != 2 || got.Rows[0].PullRequest != 1 || got.Rows[0].Before.Verdict != "shadow" ||
		got.Rows[0].After.Verdict != "human" || got.Rows[0].After.Reason != "patch_too_large" || got.Rows[0].URL == "" {
		t.Fatalf("%+v", got.Rows)
	}
	if got.Rows[1].Change != "unknown" || got.Rows[1].After.Verdict != "unknown" {
		t.Fatalf("an unrecorded diff became unchanged: %+v", got.Rows[1])
	}
}

func TestBacktestWarnsWhenTheEditedRuleMatchesNone(t *testing.T) {
	cfg, recent := replayFixture(t)
	spec := cfg.Policies["docs"].Spec
	spec.MaxModifiedLines = 1
	got := Replay(t.Context(), cfg, &cfg.Repositories[0], evidence.Report{}, BacktestRequest{Kind: "policy", Policy: "docs", Spec: &spec}, recent,
		fakeBacktestSource{lines: map[int]int{1: 12, 2: 5, 3: 5}})
	if got.Counts.Matched != 0 || got.Counts.Changed != 2 || got.Counts.Unchanged != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestBacktestReplaysTheProposedMode(t *testing.T) {
	cfg, recent := replayFixture(t)
	bindings := []config.Binding{{Name: "docs", Mode: "live"}}
	rep := evidence.Report{RepositoryObject: "cloud-native-ref", RepositoryManifest: "apiVersion: maku.ogenki.io/v1alpha1\nkind: Repository\nspec: {}\n"}
	got := Replay(t.Context(), cfg, &cfg.Repositories[0], rep, BacktestRequest{Kind: "binding", Bindings: bindings}, recent,
		fakeBacktestSource{lines: map[int]int{1: 12, 2: 5, 3: 5}})
	if got.Counts.Changed != 2 || got.Rows[0].After.Verdict != "arm" {
		t.Fatalf("%+v", got)
	}
}

// slowBacktestSource is fakeBacktestSource with a GitHub-like latency per read, counting the
// reads in flight at once.
type slowBacktestSource struct {
	fakeBacktestSource
	inFlight, peak atomic.Int32
}

func (s *slowBacktestSource) wait() {
	n := s.inFlight.Add(1)
	for {
		p := s.peak.Load()
		if n <= p || s.peak.CompareAndSwap(p, n) {
			break
		}
	}
	time.Sleep(10 * time.Millisecond)
	s.inFlight.Add(-1)
}

func (s *slowBacktestSource) Diff(ctx context.Context, base, head string) (forge.Diff, error) {
	s.wait()
	return s.fakeBacktestSource.Diff(ctx, base, head)
}

// A backtest reads its pull requests replayParallel at once, never one after another: read in
// turn, ai-native-ref's 17 outlasted the broker's 15 s call (gcp-0, 2026-11-25).
func TestBacktestReadsPullRequestsInParallel(t *testing.T) {
	cfg, recent := replayFixture(t)
	spec := cfg.Policies["docs"].Spec
	spec.MaxModifiedLines = 10
	source := &slowBacktestSource{fakeBacktestSource: fakeBacktestSource{lines: map[int]int{1: 12, 2: 5, 3: 5}}}
	got := Replay(t.Context(), cfg, &cfg.Repositories[0], evidence.Report{}, BacktestRequest{Kind: "policy", Policy: "docs", Spec: &spec}, recent, source)
	if got.Counts != (BacktestCounts{Considered: 3, Changed: 1, Unchanged: 1, Unknown: 1, Matched: 1}) {
		t.Fatalf("the parallel read changed the answer: %+v", got)
	}
	if p := source.peak.Load(); p < 2 || p > replayParallel {
		t.Fatalf("%d reads at once, want 2..%d", p, replayParallel)
	}
}

// #876 (D9): replaying unchanged bindings produces 0 changed; front-row decisions (approval,
// author, trailer) and evidence refusals keep their recorded outcome even when the PR's head moved
// and gained a later approval; editing maxModifiedLines changes only rows that reached judge.
func TestBacktestKeepsFrontAndEvidenceRowsUnchanged(t *testing.T) {
	cfg := boundRig(t)
	cfg.FactoryLogin = "ogenki-agent-factory[bot]"
	cfg.AgentsLogin = "ogenki-agents[bot]"
	ts := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

	head1 := fmt.Sprintf("%040x", 1)
	head2 := fmt.Sprintf("%040x", 2)
	head3 := fmt.Sprintf("%040x", 3)
	head4Old := fmt.Sprintf("%040x", 4)
	head4New := fmt.Sprintf("%040x", 44)
	head5 := fmt.Sprintf("%040x", 5)

	prs := []evidence.PR{
		// PR 1: reached judge, shadow_would_arm, 12 lines.
		{
			Number: 1, HeadRefOid: head1, MergeCommitOid: fmt.Sprintf("%040x", 101), BaseRefName: "main",
			Comments: []evidence.Comment{{
				Author: evidence.Actor{Login: cfg.FactoryLogin}, CreatedAt: ts,
				Body: decision.Marker(head1, "docs", "shadow", "shadow_would_arm", decision.Rows{
					Counted: true, Files: 1, MaxFiles: 5, Lines: 12, MaxLines: 20,
					Shape: "ok", Holdout: "n/a", Oracle: "n/a", Age: "n/a", Evidence: "ok", Gated: true, Reviewer: "glm-5.3",
				}),
			}},
		},
		// PR 2: stopped in front() on maintainer_approved (class=review, evidence=-).
		{
			Number: 2, HeadRefOid: head2, MergeCommitOid: fmt.Sprintf("%040x", 102), BaseRefName: "main",
			Comments: []evidence.Comment{{
				Author: evidence.Actor{Login: cfg.FactoryLogin}, CreatedAt: ts,
				Body: decision.Marker(head2, "review", "arm", "maintainer_approved", decision.Rows{
					Counted: true, Files: 1, MaxFiles: 5, Lines: 15, MaxLines: 20, Reviewer: "glm-5.3",
				}),
			}},
		},
		// PR 3: stopped at evidence row (verdict_stale).
		{
			Number: 3, HeadRefOid: head3, MergeCommitOid: fmt.Sprintf("%040x", 103), BaseRefName: "main",
			Comments: []evidence.Comment{{
				Author: evidence.Actor{Login: cfg.FactoryLogin}, CreatedAt: ts,
				Body: decision.Marker(head3, "docs", "human", "verdict_stale", decision.Rows{
					Counted: true, Files: 1, MaxFiles: 5, Lines: 15, MaxLines: 20, Evidence: "verdict_stale", Reviewer: "glm-5.3",
				}),
			}},
		},
		// PR 4: head moved after a shadow decision and gained a later maintainer approval.
		{
			Number: 4, HeadRefOid: head4New, MergeCommitOid: fmt.Sprintf("%040x", 104), BaseRefName: "main",
			Comments: []evidence.Comment{
				{
					Author: evidence.Actor{Login: cfg.FactoryLogin}, CreatedAt: ts,
					Body: decision.Marker(head4Old, "docs", "shadow", "shadow_would_arm", decision.Rows{
						Counted: true, Files: 1, MaxFiles: 5, Lines: 4, MaxLines: 20,
						Shape: "ok", Holdout: "n/a", Oracle: "n/a", Age: "n/a", Evidence: "ok", Gated: true, Reviewer: "glm-5.3",
					}),
				},
				{
					Author: evidence.Actor{Login: cfg.FactoryLogin}, CreatedAt: ts.Add(time.Minute),
					Body: decision.Marker(head4New, "review", "arm", "maintainer_approved", decision.Rows{
						Counted: true, Files: 1, MaxFiles: 5, Lines: 4, MaxLines: 20, Reviewer: "glm-5.3",
					}),
				},
			},
		},
		// PR 5: stopped in front() on approval_stale.
		{
			Number: 5, HeadRefOid: head5, MergeCommitOid: fmt.Sprintf("%040x", 105), BaseRefName: "main",
			Comments: []evidence.Comment{{
				Author: evidence.Actor{Login: cfg.FactoryLogin}, CreatedAt: ts,
				Body: decision.Marker(head5, "review", "human", "approval_stale", decision.Rows{
					Counted: true, Files: 1, MaxFiles: 5, Lines: 8, MaxLines: 20, Reviewer: "glm-5.3",
				}),
			}},
		},
	}

	recent := ReadRecent("Smana/cloud-native-ref", "2026-11-01", cfg.FactoryLogin, prs)
	source := fakeBacktestSource{lines: map[int]int{1: 12, 2: 15, 3: 15, 4: 4, 5: 8}}
	rep := evidence.Report{RepositoryObject: "cloud-native-ref", RepositoryManifest: "apiVersion: maku.ogenki.io/v1alpha1\nkind: Repository\nspec: {}\n"}

	t.Run("unchanged bindings report 0 changed", func(t *testing.T) {
		got := Replay(t.Context(), cfg, &cfg.Repositories[0], rep,
			BacktestRequest{Kind: "binding", Bindings: cfg.Repositories[0].Bindings}, recent, source)
		if !got.Valid || got.Counts.Changed != 0 || got.Counts.Unknown != 0 || got.Counts.Unchanged != 6 {
			t.Fatalf("unchanged replay should have 0 changed and 0 unknown, got %+v rows=%+v", got.Counts, got.Rows)
		}
	})

	t.Run("tightening maxModifiedLines changes only judged rows", func(t *testing.T) {
		spec := cfg.Policies["docs"].Spec
		spec.MaxModifiedLines = 10
		got := Replay(t.Context(), cfg, &cfg.Repositories[0], rep,
			BacktestRequest{Kind: "policy", Policy: "docs", Spec: &spec}, recent, source)
		if !got.Valid || got.Counts.Changed != 1 || got.Counts.Unknown != 0 || got.Counts.Unchanged != 5 {
			t.Fatalf("expected only PR 1 changed, got %+v rows=%+v", got.Counts, got.Rows)
		}
		if len(got.Rows) != 1 || got.Rows[0].PullRequest != 1 || got.Rows[0].After.Reason != "patch_too_large" {
			t.Fatalf("unexpected changed row: %+v", got.Rows)
		}
	})
}
