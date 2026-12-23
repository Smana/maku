// SPDX-License-Identifier: Apache-2.0

package policyview

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/reconciler"
)

func proofRecord(verdict, reason, proof string) string {
	return decision.Marker("a1", "docs", verdict, reason, decision.Rows{Counted: true, Files: 1, MaxFiles: 5, Lines: 2, MaxLines: 20,
		Shape: "ok", Holdout: "ok", Proof: proof, Evidence: "ok", Reviewer: "glm-5.3"})
}

func TestAProofRefusalHasAStage(t *testing.T) {
	for _, code := range []string{"proof_pending", "proof_red", "proof_unreadable", "proof_unseen", "proof_fields"} {
		if got := stageOf(code); got != "class" {
			t.Errorf("%s: stage %q, want class", code, got)
		}
	}
}

func TestTheTimelineShowsTheProofOnlyWhenRecorded(t *testing.T) {
	const factory = "ogenki-agent-factory[bot]"
	tl := Decisions("o/r", 1, factory, []Comment{
		comment(1, factory, "2026-10-01T00:00:00Z", proofRecord("human", "proof_fields", "proof_fields")),
		comment(2, factory, "2026-10-02T00:00:00Z", proofRecord("shadow", "shadow_would_arm", "")),
	})
	row := func(d Decision) int {
		return slices.IndexFunc(d.Steps, func(s Step) bool { return s.Row == "condition: rendered proof" })
	}
	if d := tl.Decisions[0]; row(d) < 0 || d.Steps[row(d)].Detail != "proof_fields" {
		t.Fatalf("%+v", d.Steps)
	}
	if d := tl.Decisions[1]; row(d) >= 0 {
		t.Fatalf("a record without a proof gained a row: %+v", d.Steps)
	}
}

// The artifact expires, so a replay reads the proof from the record. A record from before the proof
// has none: it reads as before under a policy without one.
func TestAReplayCarriesTheRecordedProof(t *testing.T) {
	const factory = "ogenki-agent-factory[bot]"
	proof := &config.Proof{Check: "rendered", Workflow: ".github/workflows/rendered.yaml"}
	for name, tc := range map[string]struct {
		record string
		proof  *config.Proof
		want   string
	}{
		"a proof that held":         {record: "ok", proof: proof},
		"a proof that refused":      {record: "proof_fields", proof: proof, want: "proof_fields"},
		"an older record, no proof": {},
		// Nothing was recorded and no check is read, so it never passes.
		"an older record, proof wanted": {proof: proof, want: "proof_pending"},
	} {
		t.Run(name, func(t *testing.T) {
			recent := ReadRecent("o/r", "2026-10-01", factory, []evidence.PR{{Number: 1, Comments: []evidence.Comment{{
				Author: evidence.Actor{Login: factory}, Body: proofRecord("shadow", "shadow_would_arm", tc.record)}}}})
			d := recent.Decisions[0]
			if d.Rows.Proof != tc.record || !reachedJudge(d) {
				t.Fatalf("%+v", d.Rows)
			}
			cl := boundRig(t).Repositories[0].Classes["docs"]
			cl.Proof = tc.proof
			diff := forge.Diff{Base: map[string]string{"docs/a.md": "old\n"}, Head: map[string]string{"docs/a.md": "new\n"},
				Files: []forge.FileStat{{Path: "docs/a.md", Status: "modified", Additions: 2}}}
			got := reconciler.DecideRecordedPolicy(toDecisionRows(d.Rows), diff, forge.Checks{}, "docs", &cl)
			refused := ""
			if got.Verdict != "shadow" {
				refused = got.Reason
			}
			if refused != tc.want {
				t.Fatalf("got %s:%s, want refusal %q", got.Verdict, got.Reason, tc.want)
			}
		})
	}
}

// A record that reached the judge only through its proof row is replayed, not kept as it was.
func TestAProofRowAloneReachedTheJudge(t *testing.T) {
	if !reachedJudge(RecentDecision{Rows: DecisionRows{Proof: "proof_red"}}) {
		t.Fatal("not replayed")
	}
}

// bumpSource is a diff the semver-patch shape holds.
type bumpSource struct{ fakeBacktestSource }

func (bumpSource) Diff(context.Context, string, string) (forge.Diff, error) {
	return forge.Diff{Base: map[string]string{"docs/a.md": "version: 1.0.0\n"}, Head: map[string]string{"docs/a.md": "version: 1.0.1\n"},
		Files: []forge.FileStat{{Path: "docs/a.md", Status: "modified", Additions: 1, Deletions: 1}}}, nil
}

// The record holds what the render showed under the policy of its day. A replay under another proof,
// or of a record with none, cannot say what that proof would have shown.
func TestABacktestNeverPassesAnUnreplayableProof(t *testing.T) {
	const factory = "ogenki-agent-factory[bot]"
	proof := func(check, allow string) *config.Proof {
		return &config.Proof{Kind: "rendered", Check: check, Workflow: ".github/workflows/rendered.yaml", Allow: allow}
	}
	inForce := proof("rendered", config.ProofAllowVersions)
	for name, tc := range map[string]struct {
		record   string
		inForce  *config.Proof
		proposed *config.Proof
		unknown  bool
	}{
		"an unedited proof that held":    {record: "ok", inForce: inForce, proposed: proof("rendered", config.ProofAllowVersions)},
		"an unedited proof that refused": {record: "proof_fields", inForce: inForce, proposed: inForce},
		"a tightened proof":              {record: "ok", inForce: inForce, proposed: proof("rendered", config.ProofAllowNone), unknown: true},
		"another check":                  {record: "ok", inForce: inForce, proposed: proof("other", config.ProofAllowVersions), unknown: true},
		"a new proof":                    {record: "ok", proposed: inForce, unknown: true},
		"no record, a proof proposed":    {inForce: inForce, proposed: inForce, unknown: true},
		"no record, no proof":            {},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := boundRig(t)
			rc := &cfg.Repositories[0]
			// Only an adopted semver policy may declare a proof.
			spec := cfg.Policies["docs"].Spec
			spec.DiffShape, spec.ModifyOnly = "semver-patch", true
			spec.Author = &config.Author{Adopt: &config.Adopt{Logins: []string{"renovate[bot]"}, Branches: []string{"^renovate/"}}}
			cl, refused := config.Resolve("docs", spec, config.Binding{Name: "docs", Mode: "shadow"}, config.PolicyContext{}, rc.Merge)
			if refused != nil {
				t.Fatal(refused)
			}
			cl.Proof = tc.inForce
			rc.Classes["docs"] = cl
			spec.Proof = tc.proposed
			record := "shadow_would_arm"
			verdict := "shadow"
			if strings.HasPrefix(tc.record, "proof_") {
				verdict, record = "human", tc.record
			}
			recent := ReadRecent(rc.Name, "2026-10-01", factory, []evidence.PR{{Number: 1, HeadRefOid: "a1", MergeCommitOid: "f1",
				Comments: []evidence.Comment{{Author: evidence.Actor{Login: factory}, Body: proofRecord(verdict, record, tc.record)}}}})
			got := Replay(t.Context(), cfg, rc, evidence.Report{}, BacktestRequest{Kind: "policy", Policy: "docs", Spec: &spec}, recent, bumpSource{})
			if !got.Valid {
				t.Fatal(got.Errors)
			}
			if (got.Counts.Unknown == 1) != tc.unknown {
				t.Fatalf("%+v %+v", got.Counts, got.Rows)
			}
			if !tc.unknown && got.Counts.Unchanged != 1 {
				t.Fatalf("%+v %+v", got.Counts, got.Rows)
			}
		})
	}
}
