// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

const (
	proofName = "Rendered manifest proof"
	proofPath = ".github/workflows/rendered-proof.yaml"
	proofJob  = 4242
	proofRun  = 77
	proofRef  = "renovate/kyverno-3.x" // adoptRig's head branch
)

// report is a proof.json for adoptHead holding changes and unseen, each a JSON array's text.
func report(changes, unseen string) string {
	return fmt.Sprintf(`{"version":1,"head":%q,"base":%q,"truncated":false,"changes":[%s],"unseen":[%s]}`,
		adoptHead, adoptBase, changes, unseen)
}

const (
	imageMoved = `{"object":"apps/v1/Deployment/cnpg-system/cnpg","op":"changed","field":"spec.template.spec.containers[].image","from":"ghcr.io/a/b:1.30.1","to":"ghcr.io/a/b:1.30.2"}`
	verbAdded  = `{"object":"rbac.authorization.k8s.io/v1/ClusterRole/-/cloudnative-pg","op":"changed","field":"rules[].verbs[]"}`
	gitSource  = `"source.toolkit.fluxcd.io/v1/GitRepository/flux-system/gateway-api"`
)

// proofRig is adoptRig on a live class that needs a rendered proof, its check green, run by the
// declared workflow, reporting an image tag that moved.
func proofRig(t *testing.T) *rig {
	t.Helper()
	g := adoptRig(t)
	cl := depsPatchClass()
	cl.Shadow, cl.Live = false, true
	cl.Proof = &config.Proof{Kind: config.ProofRendered, Check: proofName, Workflow: proofPath, Allow: config.ProofAllowVersions}
	g.r.Cfg.Current().Repositories[0].Classes["deps-patch"] = cl
	g.setProofCheck("SUCCESS")
	g.f.SetJobRuns(map[int64]forge.WorkflowRun{proofJob: {ID: proofRun, Path: proofPath, Event: "pull_request", Branch: proofRef}})
	g.f.SetRuns(nil, map[int64][]byte{proofRun: []byte(report(imageMoved, ""))})
	return g
}

func (g *rig) setProofCheck(state string) {
	c := green("SUCCESS")
	c.Statuses = append(c.Statuses, forge.Status{Context: ageCheck, State: "SUCCESS", Creator: bot})
	if state != "" {
		c.Runs = append(c.Runs, forge.Check{ID: proofJob, Name: proofName, State: state, Conclusion: state, App: forge.ActionsApp})
	}
	g.f.SetChecks(30, c)
}

func (g *rig) setReport(s string) { g.f.SetRuns(nil, map[int64][]byte{proofRun: []byte(s)}) }

func TestTheRenderedProofDecides(t *testing.T) {
	for name, c := range map[string]struct {
		edit   func(g *rig)
		reason string // "" merges
		says   string
	}{
		"versions only":           {func(*rig) {}, "", "rendered manifests: 1 object changed, versions only"},
		"a permission":            {func(g *rig) { g.setReport(report(imageMoved+","+verbAdded, "")) }, "proof_fields", "`ClusterRole cloudnative-pg` (`rules[].verbs[]`)"},
		"a source it cannot see":  {func(g *rig) { g.setReport(report("", gitSource)) }, "proof_unseen", "the render cannot see behind `GitRepository gateway-api`"},
		"the check failed":        {func(g *rig) { g.setProofCheck("FAILURE") }, "proof_red", "the rendered proof's check did not succeed as a GitHub Actions job"},
		"the check was skipped":   {func(g *rig) { g.setProofCheck("SKIPPED") }, "proof_red", "the rendered proof's check did not succeed as a GitHub Actions job"},
		"the artifact is missing": {func(g *rig) { g.f.SetRuns(nil, nil) }, "proof_unreadable", "the rendered proof cannot be read: the job or its report is gone, no runner of this repository ran it, or its artifact cannot be opened"},
		"the report is not JSON":  {func(g *rig) { g.setReport("versions only") }, "proof_unreadable", "the rendered proof cannot be read: its report is not valid"},
		"another commit's report": {func(g *rig) { g.setReport(strings.Replace(report(imageMoved, ""), adoptHead, adoptBase, 1)) }, "proof_unreadable", "the rendered proof cannot be read: its report is not valid"},
		"a truncated report": {func(g *rig) {
			g.setReport(strings.Replace(report(imageMoved, ""), `"truncated":false`, `"truncated":true`, 1))
		}, "proof_unreadable", "the rendered proof cannot be read: its report is not valid"},
		"another workflow reports the check": {func(g *rig) {
			g.f.SetJobRuns(map[int64]forge.WorkflowRun{proofJob: {ID: proofRun, Path: ".github/workflows/x.yaml", Event: "pull_request", Branch: proofRef}})
		}, "proof_red", "the rendered proof was reported by another workflow file than the policy names"},
		"another event ran it": {func(g *rig) {
			g.f.SetJobRuns(map[int64]forge.WorkflowRun{proofJob: {ID: proofRun, Path: proofPath, Event: "workflow_dispatch", Branch: proofRef}})
		}, "proof_red", "the rendered proof was started by another event than pull_request"},
		"a run of another branch": {func(g *rig) {
			g.f.SetJobRuns(map[int64]forge.WorkflowRun{proofJob: {ID: proofRun, Path: proofPath, Event: "pull_request", Branch: "feature/x"}})
		}, "proof_red", "the rendered proof ran on another branch than the pull request's"},
		"a run of no branch": {func(g *rig) {
			g.f.SetJobRuns(map[int64]forge.WorkflowRun{proofJob: {ID: proofRun, Path: proofPath, Event: "pull_request"}})
		}, "proof_red", "the rendered proof ran on another branch than the pull request's"},
		"the job is gone": {func(g *rig) { g.f.SetJobRuns(nil) }, "proof_unreadable", "the rendered proof cannot be read: the job or its report is gone, no runner of this repository ran it, or its artifact cannot be opened"},
	} {
		t.Run(name, func(t *testing.T) {
			g := proofRig(t)
			c.edit(g)
			tk := g.reconcile(t, adoptTask, 1)
			if c.reason == "" {
				if tk.Status.Phase != v1alpha1.PhaseAutoMerging || len(g.f.Armed()) != 1 {
					t.Fatalf("%s %q %v, want it merged", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
				}
			} else if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != c.reason || len(g.f.Armed()) != 0 {
				t.Fatalf("%s %q %v, want %q and nothing merged", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), c.reason)
			}
			if got := tk.Status.PullRequest.Decision; !strings.Contains(got, c.says) {
				t.Fatalf("the decision says %q, want %q", got, c.says)
			}
			if all := strings.Join(g.f.Comments(30), "\n"); !strings.Contains(all, " proof="+cmp.Or(c.reason, "ok")+" ") {
				t.Fatalf("the record does not hold the proof's row:\n%s", all)
			}
		})
	}
}

// A check still running, or not reported, waits; the wait names it.
func TestAPendingProofWaits(t *testing.T) {
	for _, state := range []string{"PENDING", ""} {
		g := proofRig(t)
		g.setProofCheck(state)
		tk := g.reconcile(t, adoptTask, 1)
		if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || tk.Status.Reason != "proof_pending" {
			t.Fatalf("state %q: %s %s", state, tk.Status.Phase, tk.Status.Reason)
		}
		c, _ := g.f.PullRequestChecks(t.Context(), 30)
		in := ArmInputs{Checks: c, Task: &v1alpha1.Task{}, Cfg: g.r.Cfg.Current()}
		if got := unreported(in, g.r.Cfg.Current().Repositories[0].Classes["deps-patch"]); len(got) != 1 || got[0] != proofName {
			t.Fatalf("state %q: unreported %v", state, got)
		}
	}
}

// A proof that never reports holds a shadow policy's task for half an hour, as a holdout does: the
// policy merges nothing. A live one keeps merge.awaitingCIFor.
func TestAPendingProofHoldsAShadowPolicyHalfAnHour(t *testing.T) {
	for name, c := range map[string]struct {
		live  bool
		green time.Duration
		want  string
	}{
		"shadow, past it":   {false, shadowWaitMax, "ci_wait_expired"},
		"shadow, before it": {false, shadowWaitMax - time.Minute, "proof_pending"},
		"live":              {true, shadowWaitMax, "proof_pending"},
	} {
		t.Run(name, func(t *testing.T) {
			g := proofRig(t)
			rc := &g.r.Cfg.Current().Repositories[0]
			cl := rc.Classes["deps-patch"]
			cl.Live, cl.Shadow = c.live, !c.live
			rc.Classes["deps-patch"] = cl
			rc.Merge.AwaitingCIFor = &config.Duration{Duration: 24 * time.Hour}
			g.setProofCheck("PENDING")
			checks, _ := g.f.PullRequestChecks(t.Context(), 30)
			for i := range checks.Runs {
				if checks.Runs[i].State == "SUCCESS" {
					checks.Runs[i].CompletedAt = now.Add(-c.green)
				}
			}
			g.f.SetChecks(30, checks)
			g.setPhaseSince(t, adoptTask, now.Add(-c.green))
			if tk := g.reconcile(t, adoptTask, 1); tk.Status.Reason != c.want {
				t.Fatalf("%s %s, want %s", tk.Status.Phase, tk.Status.Reason, c.want)
			}
			if named := contains(g.f.Comments(30), "had not reported as completed: "+proofName+". "); named != (c.want == "ci_wait_expired") {
				t.Fatalf("the hand-off names the check: %v\n%s", named, strings.Join(g.f.Comments(30), "\n"))
			}
		})
	}
}

// While the proof runs, the head's diff is kept for the next pass, which reads the report beside it:
// once, though an arm reads its diff again.
func TestAProofThatReportsLateIsReadWithTheKeptDiff(t *testing.T) {
	for reason, changes := range map[string]string{"": imageMoved, "proof_fields": verbAdded} {
		t.Run(cmp.Or(reason, "merges"), func(t *testing.T) {
			g := proofRig(t)
			g.setReport(report(changes, ""))
			g.setProofCheck("PENDING")
			if tk := g.reconcile(t, adoptTask, 1); tk.Status.Reason != "proof_pending" || len(g.r.diffs.items) != 1 {
				t.Fatalf("setup: %s %s, %d diffs kept", tk.Status.Phase, tk.Status.Reason, len(g.r.diffs.items))
			}
			m := &downloadCounter{Fake: g.f}
			g.r.Merger = m
			g.setProofCheck("SUCCESS")
			tk := g.reconcile(t, adoptTask, 1)
			if merged := len(g.f.Armed()) == 1; merged != (reason == "") || (reason != "" && tk.Status.Reason != reason) || m.artifacts != 1 {
				t.Fatalf("%s %q, armed %v, %d downloads", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), m.artifacts)
			}
		})
	}
}

// A change to the workflow that proves it is judged by a person, whatever the report says.
func TestAChangeToTheProofsWorkflowIsRefused(t *testing.T) {
	cl := config.Class{Proof: &config.Proof{Kind: "rendered", Check: proofName, Workflow: proofPath, Allow: "versions"}}
	in := ArmInputs{Checks: forge.Checks{Runs: []forge.Check{{ID: 1, Name: proofName, State: "SUCCESS", Conclusion: "SUCCESS", App: forge.ActionsApp}}},
		Stats: []forge.FileStat{{Path: proofPath, Status: "modified"}}}
	if reason, wait := proof(cl, in); reason != "proof_red" || wait {
		t.Fatalf("%q %v", reason, wait)
	}
	if got := proofDetail(cl, in); got != "the pull request changes the workflow that proves it" {
		t.Fatalf("says %q", got)
	}
	in.Stats = nil
	if reason, _ := proof(cl, in); reason != "proof_unreadable" { // never read: never passes
		t.Fatalf("unread: %q", reason)
	}
}

// secondProof adds an older check of the proof's name on the same head: job 11 of run 12, as given.
func (g *rig) secondProof(state string, app int64, run forge.WorkflowRun, rep string) {
	c, _ := g.f.PullRequestChecks(context.Background(), 30)
	c.Runs = append(c.Runs, forge.Check{ID: 11, Name: proofName, State: state, Conclusion: state, App: app})
	g.f.SetChecks(30, c)
	run.ID = 12
	g.f.SetJobRuns(map[int64]forge.WorkflowRun{11: run, proofJob: {ID: proofRun, Path: proofPath, Event: "pull_request", Branch: proofRef}})
	g.f.SetRuns(nil, map[int64][]byte{12: []byte(rep), proofRun: []byte(report(imageMoved, ""))})
}

// Every check of the name on the head is judged, the older ones too: the newest one's clean report
// does not cover for them.
func TestEveryCheckOfTheProofsNameIsJudged(t *testing.T) {
	declared := forge.WorkflowRun{Path: proofPath, Event: "pull_request", Branch: proofRef}
	with := func(edit func(*forge.WorkflowRun)) forge.WorkflowRun { r := declared; edit(&r); return r }
	clean := report(imageMoved, "")
	for name, c := range map[string]struct {
		state  string
		app    int64
		run    forge.WorkflowRun
		report string
		reason string // "" merges
		waits  bool
	}{
		"the same workflow, clean":  {"SUCCESS", forge.ActionsApp, declared, clean, "", false},
		"another workflow":          {"SUCCESS", forge.ActionsApp, with(func(r *forge.WorkflowRun) { r.Path = ".github/workflows/x.yaml" }), clean, "proof_red", false},
		"another event":             {"SUCCESS", forge.ActionsApp, with(func(r *forge.WorkflowRun) { r.Event = "push" }), clean, "proof_red", false},
		"another branch":            {"SUCCESS", forge.ActionsApp, with(func(r *forge.WorkflowRun) { r.Branch = "feature/x" }), clean, "proof_red", false},
		"another App":               {"SUCCESS", 99, declared, clean, "proof_red", false},
		"red":                       {"FAILURE", forge.ActionsApp, declared, clean, "proof_red", false},
		"still running":             {"PENDING", forge.ActionsApp, declared, clean, "proof_pending", true},
		"its report shows more":     {"SUCCESS", forge.ActionsApp, declared, report(verbAdded, ""), "proof_fields", false},
		"its report shows nothing":  {"SUCCESS", forge.ActionsApp, declared, report("", ""), "proof_unseen", false},
		"its report cannot be read": {"SUCCESS", forge.ActionsApp, declared, "{", "proof_unreadable", false},
	} {
		t.Run(name, func(t *testing.T) {
			g := proofRig(t)
			g.secondProof(c.state, c.app, c.run, c.report)
			tk := g.reconcile(t, adoptTask, 1)
			want := v1alpha1.PhaseAwaitingHuman
			switch {
			case c.reason == "":
				want = v1alpha1.PhaseAutoMerging
			case c.waits:
				want = v1alpha1.PhaseAwaitingCI
			}
			if tk.Status.Phase != want || tk.Status.Reason != c.reason || (len(g.f.Armed()) == 1) != (c.reason == "") {
				t.Fatalf("%s %q %v, want %s %q", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), want, c.reason)
			}
		})
	}
}

// Anyone may open a pull request from a fork that holds the same commit. What its run reports
// neither blocks the update nor proves it.
func TestAForksProofIsIgnored(t *testing.T) {
	for _, state := range []string{"SUCCESS", "FAILURE", "SKIPPED", "PENDING"} {
		t.Run(state, func(t *testing.T) {
			g := proofRig(t)
			g.secondProof(state, forge.ActionsApp, forge.WorkflowRun{}, "{")
			g.f.SetForkJobs(11)
			if tk := g.reconcile(t, adoptTask, 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging {
				t.Fatalf("beside the repository's own: %s %q", tk.Status.Phase, tk.Status.Reason)
			}

			g = proofRig(t) // the fork's alone: no proof was reported
			g.setProofCheck(state)
			g.f.SetForkJobs(proofJob)
			tk := g.reconcile(t, adoptTask, 1)
			if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || tk.Status.Reason != "proof_pending" || len(g.f.Armed()) != 0 {
				t.Fatalf("alone: %s %q %v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
			}
			c, _ := g.f.PullRequestChecks(t.Context(), 30)
			in := ArmInputs{Checks: c, Task: &v1alpha1.Task{}, Cfg: g.r.Cfg.Current(), Proof: ProofRead{Check: proofName, Forks: []int64{proofJob}}}
			if got := unreported(in, g.r.Cfg.Current().Repositories[0].Classes["deps-patch"]); !slices.Contains(got, proofName) {
				t.Fatalf("alone: unreported %v does not name the proof", got)
			}
		})
	}
}

// A GitHub failure decides nothing: the task stays where it is, and the next pass reads again.
func TestAFailedProofReadIsRetried(t *testing.T) {
	g := proofRig(t)
	outage := errors.New("502")
	g.f.FailProofReads(outage)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "agent-system", Name: adoptTask}}
	if _, err := g.r.Reconcile(t.Context(), req); !errors.Is(err, outage) {
		t.Fatalf("the pass did not fail: %v", err)
	}
	tk := g.reconcile(t, adoptTask, 0)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || len(g.f.Armed()) != 0 || len(g.f.Comments(30)) != 0 {
		t.Fatalf("%s %q %v %v", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), g.f.Comments(30))
	}
	g.f.FailProofReads(nil)
	if tk = g.reconcile(t, adoptTask, 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging {
		t.Fatalf("once GitHub answers: %s %q", tk.Status.Phase, tk.Status.Reason)
	}
}

// A shadow class with a proof reads it too: its record is what promotes it.
func TestAShadowClassReadsItsProof(t *testing.T) {
	g := proofRig(t)
	cl := g.r.Cfg.Current().Repositories[0].Classes["deps-patch"]
	cl.Shadow, cl.Live = true, false
	g.r.Cfg.Current().Repositories[0].Classes["deps-patch"] = cl
	g.setReport(report(verbAdded, ""))
	if tk := g.reconcile(t, adoptTask, 1); tk.Status.Reason != "proof_fields" {
		t.Fatalf("%s %q", tk.Status.Phase, tk.Status.Reason)
	}
}

// A class without a proof decides as it did before proofs existed: the records below were written
// by the gate before it read any. The proof reads fail here, so one read of them fails the pass.
func TestNoProofNoRecord(t *testing.T) {
	const head = "<!-- agent-factory-decision head=" + adoptHead + " class=deps-patch decision="
	for name, c := range map[string]struct {
		edit             func(g *rig)
		record, decision string
	}{
		"shadow":                  {func(*rig) {}, "shadow:shadow_would_arm files=1/3 lines=2/10 shape=ok holdout=n/a oracle=n/a age=ok evidence=ok paused=false capped=false resolved=576d94a9c472 signal=semver-patch:ok reviewer=none", "1 of 3 files, 2 of 10 lines"},
		"live":                    {liveClass, "arm:armed files=1/3 lines=2/10 shape=ok holdout=n/a oracle=n/a age=ok evidence=ok paused=false capped=false resolved=576d94a9c472 signal=semver-patch:ok reviewer=none", "1 of 3 files, 2 of 10 lines"},
		"refused by a condition":  {func(g *rig) { g.setStatus(30, ageCheck, "FAILURE", bot) }, "human:release_age_red files=1/3 lines=2/10 shape=ok holdout=n/a oracle=n/a age=release_age_red evidence=ok paused=- capped=- resolved=576d94a9c472 reviewer=none", "1 of 3 files, 2 of 10 lines"},
		"refused before the diff": {func(g *rig) { g.setHeadRef(30, "feature/x") }, "human:branch_not_allowed files=-/3 lines=-/10 shape=- holdout=- oracle=- age=- evidence=- paused=- capped=- resolved=576d94a9c472 reviewer=none", ""},
	} {
		t.Run(name, func(t *testing.T) {
			g := adoptRig(t)
			g.setProofCheck("FAILURE") // a check of that name means nothing to a class that names none
			c.edit(g)
			g.f.FailProofReads(errors.New("a proof was read"))
			tk := g.reconcile(t, adoptTask, 1)
			var got string
			for line := range strings.Lines(strings.Join(g.f.Comments(30), "\n")) {
				if strings.HasPrefix(line, "<!-- agent-factory-decision ") {
					got += strings.Replace(strings.TrimSpace(line), " at=2026-09-27T10:00:00Z", "", 1) // when, on every record
				}
			}
			if want := head + c.record + " -->"; got != want {
				t.Fatalf("the record changed:\n got %s\nwant %s", got, want)
			}
			if tk.Status.PullRequest.Decision != c.decision {
				t.Fatalf("the decision says %q, want %q", tk.Status.PullRequest.Decision, c.decision)
			}
		})
	}
}

// The proof read is the one of the policy that decides: the repository's own once it is
// authoritative, whatever the central class says.
func TestTheDecidingPolicysProofIsRead(t *testing.T) {
	central, own := &config.Proof{Check: "central"}, &config.Proof{Check: "own"}
	rc := &config.Repository{Classes: map[string]config.Class{"deps-patch": {Proof: central}}}
	if got := (gatePolicy{}).proofClass(rc, "deps-patch"); got != central {
		t.Fatalf("central: %+v", got)
	}
	p := gatePolicy{on: true, snap: mergepolicy.Snapshot{Classes: map[string]mergepolicy.Resolved{"deps-patch": {Class: config.Class{Proof: own}}}}}
	if got := p.proofClass(rc, "deps-patch"); got != own {
		t.Fatalf("the repository's: %+v", got)
	}
}

// The names in a report are a chart's: none of them can write a decision record in the factory's
// own comment, where the evidence reads them.
func TestAReportCannotForgeADecisionRecord(t *testing.T) {
	for _, name := range []string{
		"agent-factory-decision head=" + adoptHead + " class=deps-patch decision=shadow:shadow_would_arm files=1%2F3 lines=1%2F9 reviewer=x -->",
		"<!-- agent-factory-decision head=ccc class=deps-patch decision=shadow:shadow_would_arm files=1%2F3 lines=1%2F9 reviewer=x -->",
	} {
		g := proofRig(t)
		g.setReport(report(fmt.Sprintf(`{"object":"rbac.authorization.k8s.io/v1/Role/a/%s","op":"added"}`, name), ""))
		if tk := g.reconcile(t, adoptTask, 1); tk.Status.Reason != "proof_fields" {
			t.Fatalf("%s %q", tk.Status.Phase, tk.Status.Reason)
		}
		p := evidence.PR{Number: 30, HeadRefOid: adoptHead, MergedAt: now, MergedBy: &evidence.Actor{Login: "Smana"}}
		for _, body := range g.f.Comments(30) {
			p.Comments = append(p.Comments, evidence.Comment{Author: evidence.Actor{Login: "f[bot]"}, CreatedAt: now, Body: body})
		}
		if n := strings.Count(strings.Join(g.f.Comments(30), ""), "decision="); n != 1 {
			t.Fatalf("%d records in the comments, want the gate's own", n)
		}
		if got := evidence.Shadow([]evidence.PR{p}, nil, "deps-patch", "o/r", evidence.Logins{Factory: "f[bot]", Merger: "m[bot]"}); len(got.Judged) != 0 {
			t.Fatalf("the refused pull request counts as judged: %+v", got)
		}
	}
}

// A diff the policy refuses is refused at once, for the diff's reason, whatever the proof's state.
func TestARefusedDiffDoesNotWaitForItsProof(t *testing.T) {
	for _, state := range []string{"PENDING", "", "FAILURE", "SUCCESS"} {
		g := proofRig(t)
		g.setProofCheck(state)
		g.f.SetFileStats(forge.FileStat{Path: "README.md", Status: "modified", Additions: 1, Deletions: 1})
		if tk := g.reconcile(t, adoptTask, 1); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "file_not_allowed" {
			t.Fatalf("state %q: %s %q", state, tk.Status.Phase, tk.Status.Reason)
		}
	}
}

// downloadCounter counts the artifacts downloaded.
type downloadCounter struct {
	*forgetest.Fake
	artifacts int
}

func (c *downloadCounter) RunArtifact(ctx context.Context, id int64, name, file string) ([]byte, error) {
	c.artifacts++
	return c.Fake.RunArtifact(ctx, id, name, file)
}

// Two jobs of one run may carry the name: the run has one report, read once.
func TestARunsReportIsReadOnce(t *testing.T) {
	g := proofRig(t)
	c, _ := g.f.PullRequestChecks(t.Context(), 30)
	c.Runs = append(c.Runs, forge.Check{ID: 11, Name: proofName, State: "SUCCESS", Conclusion: "SUCCESS", App: forge.ActionsApp})
	g.f.SetChecks(30, c)
	run := forge.WorkflowRun{ID: proofRun, Path: proofPath, Event: "pull_request", Branch: proofRef}
	g.f.SetJobRuns(map[int64]forge.WorkflowRun{11: run, proofJob: run})
	m := &downloadCounter{Fake: g.f}
	g.r.Merger = m
	if tk := g.reconcile(t, adoptTask, 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging || m.artifacts != 1 {
		t.Fatalf("%s %q, %d downloads", tk.Status.Phase, tk.Status.Reason, m.artifacts)
	}
}

// The error behind an unread proof is logged with its job, since the comment says only which kind.
func TestAnUnreadProofIsLogged(t *testing.T) {
	for name, edit := range map[string]func(*rig){
		"the job":    func(g *rig) { g.f.SetJobRuns(nil) },
		"the report": func(g *rig) { g.setReport("{") },
	} {
		t.Run(name, func(t *testing.T) {
			g := proofRig(t)
			var buf bytes.Buffer
			g.r.Log = slog.New(slog.NewTextHandler(&buf, nil))
			edit(g)
			g.reconcile(t, adoptTask, 1)
			if !strings.Contains(buf.String(), "job=4242") || !strings.Contains(buf.String(), "err=") {
				t.Fatalf("not logged:\n%s", buf.String())
			}
		})
	}
}

// A read that keeps failing, a missing permission for one, is retried only as long as a check is
// waited for: then the pull request is handed off, in fixed words.
func TestAProofThatStaysUnreadableIsHandedOff(t *testing.T) {
	const refused = "403 Resource not accessible by integration"
	for name, c := range map[string]struct {
		live         bool
		bound, green time.Duration
		handOff      bool
	}{
		"live, past the bound":     {true, time.Hour, 2 * time.Hour, true},
		"live, before it":          {true, time.Hour, 59 * time.Minute, false},
		"live, no bound":           {true, 0, 48 * time.Hour, false},
		"shadow, past its limit":   {false, 24 * time.Hour, shadowWaitMax, true},
		"shadow, before its limit": {false, 24 * time.Hour, shadowWaitMax - time.Minute, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := proofRig(t)
			rc := &g.r.Cfg.Current().Repositories[0]
			cl := rc.Classes["deps-patch"]
			cl.Live, cl.Shadow = c.live, !c.live
			rc.Classes["deps-patch"] = cl
			rc.Merge.AwaitingCIFor = &config.Duration{Duration: c.bound}
			checks, _ := g.f.PullRequestChecks(t.Context(), 30)
			for i := range checks.Runs {
				checks.Runs[i].CompletedAt = now.Add(-c.green)
			}
			g.f.SetChecks(30, checks)
			g.setPhaseSince(t, adoptTask, now.Add(-c.green))
			outage := errors.New(refused)
			g.f.FailProofReads(outage)
			req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "agent-system", Name: adoptTask}}
			_, err := g.r.Reconcile(t.Context(), req)
			if !c.handOff {
				if !errors.Is(err, outage) || len(g.f.Comments(30)) != 0 {
					t.Fatalf("not retried: %v %v", err, g.f.Comments(30))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tk := g.reconcile(t, adoptTask, 0)
			said := strings.Join(g.f.Comments(30), "\n")
			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "proof_unreadable" || len(g.f.Armed()) != 0 {
				t.Fatalf("%s %q %v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
			}
			if !strings.Contains(said, "actions: read") || strings.Contains(said, "not accessible") {
				t.Fatalf("the comment:\n%s", said)
			}
		})
	}
}
