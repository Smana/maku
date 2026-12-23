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

// The record holds what the render showed under the proof of its day, so a replay is unknown only
// where the outcome turns on the proof and the proposed one is not that one.
func TestABacktestIsUnknownOnlyWhereTheProofDecides(t *testing.T) {
	const factory = "ogenki-agent-factory[bot]"
	proof := func(check, allow string) *config.Proof {
		return &config.Proof{Kind: "rendered", Check: check, Workflow: ".github/workflows/rendered.yaml", Allow: allow}
	}
	strict, loose := proof("rendered", config.ProofAllowNone), proof("rendered", config.ProofAllowVersions)
	type edit func(*config.PolicySpec)
	noFiles := func(s *config.PolicySpec) { s.AllowedFiles = []string{`^other/.+$`} }
	noLines := func(s *config.PolicySpec) { s.MaxModifiedLines = 1 }
	approval := func(s *config.PolicySpec) {
		s.RequiresApproval = []config.ApprovalLeaf{{ChangedFiles: []string{"^docs/"}}}
	}
	for name, tc := range map[string]struct {
		record            string // its proof=, "" for none
		inForce, proposed *config.Proof
		edit              edit
		want              string // the outcome replayed: "unchanged", "unknown", or the reason it changes to
	}{
		"unedited, held":                  {record: "ok", inForce: loose, proposed: proof("rendered", config.ProofAllowVersions), want: "unchanged"},
		"unedited, refused":               {record: "proof_fields", inForce: loose, proposed: loose, want: "unchanged"},
		"tightened, held":                 {record: "ok", inForce: loose, proposed: strict, want: "unknown"},
		"tightened, refused":              {record: "proof_fields", inForce: loose, proposed: strict, want: "unknown"},
		"loosened, held":                  {record: "ok", inForce: strict, proposed: loose, want: "unknown"},
		"loosened, refused":               {record: "proof_fields", inForce: strict, proposed: loose, want: "unknown"},
		"another check, held":             {record: "ok", inForce: loose, proposed: proof("other", config.ProofAllowVersions), want: "unknown"},
		"added, no record":                {proposed: loose, want: "unknown"},
		"unedited, no record":             {inForce: loose, proposed: loose, want: "unknown"},
		"none, no record":                 {want: "unchanged"},
		"removed, held":                   {record: "ok", inForce: loose, want: "unchanged"},
		"removed, refused":                {record: "proof_fields", inForce: loose, want: "shadow_would_arm"},
		"edited, a file refused":          {record: "ok", inForce: loose, proposed: strict, edit: noFiles, want: "file_not_allowed"},
		"edited, too large":               {record: "proof_fields", inForce: strict, proposed: loose, edit: noLines, want: "patch_too_large"},
		"added, no record, a file":        {proposed: loose, edit: noFiles, want: "file_not_allowed"},
		"edited, an approval is after it": {record: "ok", inForce: loose, proposed: strict, edit: approval, want: "unknown"},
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
			if tc.edit != nil {
				tc.edit(&spec)
			}
			verdict, reason := "shadow", "shadow_would_arm"
			if strings.HasPrefix(tc.record, "proof_") {
				verdict, reason = "human", tc.record
			}
			recent := ReadRecent(rc.Name, "2026-10-01", factory, []evidence.PR{{Number: 1, HeadRefOid: "a1", MergeCommitOid: "f1",
				Comments: []evidence.Comment{{Author: evidence.Actor{Login: factory}, Body: proofRecord(verdict, reason, tc.record)}}}})
			got := Replay(t.Context(), cfg, rc, evidence.Report{}, BacktestRequest{Kind: "policy", Policy: "docs", Spec: &spec}, recent, bumpSource{})
			if !got.Valid {
				t.Fatal(got.Errors)
			}
			outcome := "unchanged"
			if len(got.Rows) == 1 {
				if outcome = got.Rows[0].After.Reason; got.Rows[0].Change == "unknown" {
					outcome = "unknown"
				}
			}
			if outcome != tc.want {
				t.Fatalf("got %q, want %q: %+v", outcome, tc.want, got.Rows)
			}
		})
	}
}
