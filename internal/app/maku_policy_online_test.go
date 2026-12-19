// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/meaning"
	"github.com/Smana/maku/internal/factory/policyview"
	makucli "github.com/Smana/maku/internal/maku"
)

func policyOnlineApp(t *testing.T) (Maku, *strings.Builder, *strings.Builder) {
	t.Helper()
	var out, errOut strings.Builder
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/policy/repositories/Smana/a/decisions":
			_, _ = w.Write([]byte(`{"repository":"Smana/a","since":"2026-11-01","decisions":[{"at":"2026-11-24T12:00:00Z","pullRequest":42,"head":"abc","outcome":"human","policy":"docs","reason":"patch_too_large","rows":{"counted":true,"files":2,"maxFiles":5,"lines":131,"maxLines":100},"commentURL":"https://github.com/Smana/a/pull/42"}]}`))
		case "/api/policy/repositories/Smana/a/decisions/42":
			_, _ = w.Write([]byte(`{"repository":"Smana/a","pullRequest":42,"decisions":[{"at":"2026-11-24T12:00:00Z","head":"abc","class":"docs","verdict":"human","reason":"patch_too_large","steps":[{"row":"condition: modified lines","status":"refused","detail":"131/100"}],"commentURL":"https://github.com/Smana/a/pull/42"}]}`))
		case "/api/policy/repositories/Smana/a":
			_, _ = w.Write(policyReportJSON(t))
		case "/api/policy/repositories/Smana/c":
			_, _ = w.Write(policyPageJSON(t))
		case "/api/policy/repositories/Smana/b/decisions/7":
			_, _ = w.Write(timelineJSON(t))
		case "/api/policy/repositories/Smana/a/backtest":
			_, _ = w.Write([]byte(`{"valid":true,"repository":"Smana/a","since":"2026-10-25","counts":{"considered":1,"changed":1,"unchanged":0,"unknown":0,"matched":0},"rows":[{"pullRequest":42,"url":"https://github.com/Smana/a/pull/42","policy":"docs","before":{"verdict":"shadow","reason":"shadow_would_arm"},"after":{"verdict":"human","reason":"patch_too_large"},"change":"changed"}]}`))
		case "/api/policy/promotions":
			var in struct {
				Class string `json:"class"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if code, ok := promoteRefusals[in.Class]; ok {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(code))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"promotion":{"id":"p1","state":"pr_opened","pullRequest":91,"pullRequestURL":"https://github.com/Smana/a/pull/91","branch":"factory/promote-docs-ba5e000"},"proposal":{"path":".github/agent-factory.yaml","line":6,"file":"factory: aws-0\n"},"kind":"raise","head":"c0ffee0000000000000000000000000000000000"}`))
		case "/api/policy/repositories/Smana/a/drill":
			_, _ = w.Write([]byte(`{"number":42,"url":"https://github.com/Smana/a/pull/42"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	if err := makucli.SaveJSON(filepath.Join(dir, "config.json"), &makucli.Config{URL: srv.URL, HumanMode: makucli.HumanModeLocal}); err != nil {
		t.Fatal(err)
	}
	if err := makucli.SaveJSON(filepath.Join(dir, "token.json"), &oauth2.Token{AccessToken: "tok", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	return Maku{Dir: dir, HC: srv.Client(), Stream: srv.Client(), Out: &out, Err: &errOut}, &out, &errOut
}

func TestPolicyListAndExplain(t *testing.T) {
	m, out, _ := policyOnlineApp(t)
	if err := m.run(t.Context(), []string{"policy", "list", "--repository", "Smana/a", "--since", "2026-11-01"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"#42", "human:patch_too_large", "docs", "2/5 files, 131/100 lines"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
	out.Reset()
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a#42"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"abc", "docs", "human:patch_too_large", "condition: modified lines", "131/100"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
}

func TestPolicyListAndExplainJSON(t *testing.T) {
	m, out, _ := policyOnlineApp(t)
	if err := m.run(t.Context(), []string{"policy", "list", "--repository", "Smana/a", "--output", "json"}); err != nil {
		t.Fatal(err)
	}
	var recent policyview.Recent
	if err := json.Unmarshal([]byte(out.String()), &recent); err != nil || len(recent.Decisions) != 1 || recent.Decisions[0].Rows.Lines != 131 {
		t.Fatalf("%s %v", out.String(), err)
	}
	out.Reset()
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a#42", "--output", "json"}); err != nil {
		t.Fatal(err)
	}
	var timeline policyview.Timeline
	if err := json.Unmarshal([]byte(out.String()), &timeline); err != nil || timeline.PullRequest != 42 || len(timeline.Decisions) != 1 {
		t.Fatalf("%s %v", out.String(), err)
	}
}

func TestPolicyValidateJSONAndMigrateAliases(t *testing.T) {
	args := boundManifests(t)
	var out, errOut bytes.Buffer
	m := Maku{Dir: t.TempDir(), Out: &out, Err: &errOut}
	if err := m.run(t.Context(), append([]string{"policy", "export"}, args...)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "maku config migrate export") {
		t.Fatalf("alias hint %q", errOut.String())
	}
	file := filepath.Join(t.TempDir(), "agent-factory.yaml")
	if err := os.WriteFile(file, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := m.run(t.Context(), append(append([]string{"policy", "validate", "--output", "json"}, args...), file)); err != nil {
		t.Fatal(err)
	}
	var report struct{ Valid bool }
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || !report.Valid {
		t.Fatalf("%s %v", out.String(), err)
	}
	out.Reset()
	if err := m.run(t.Context(), append([]string{"config", "migrate", "check"}, append(args, file)...)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "equivalent") {
		t.Fatalf("%s", out.String())
	}
}

func TestPolicyPRValidation(t *testing.T) {
	for _, value := range []string{"bad", "owner/name#0", "owner/name#x", "owner#1"} {
		if _, _, err := policyPR(value); err == nil {
			t.Errorf("%q accepted", value)
		}
	}
	if repo, pr, err := policyPR("owner/name#42"); err != nil || repo != "owner/name" || pr != 42 {
		t.Fatalf("%s %d %v", repo, pr, err)
	}
}

func TestPolicyBacktestPromoteAndDrill(t *testing.T) {
	m, out, _ := policyOnlineApp(t)
	file := filepath.Join(t.TempDir(), "agent-factory.yaml")
	if err := os.WriteFile(file, []byte("factory: aws-0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.run(t.Context(), []string{"policy", "backtest", file, "--repository", "Smana/a", "--since", "30d"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"#42", "shadow:shadow_would_arm", "human:patch_too_large", "1 considered: 1 changed, 0 unchanged, 0 unknown", "matched none"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("backtest lacks %q in %s", want, out.String())
		}
	}
	out.Reset()
	if err := m.run(t.Context(), []string{"policy", "promote", "docs", "--repository", "Smana/a"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "https://github.com/Smana/a/pull/91") {
		t.Fatalf("promotion: %s", out.String())
	}
	out.Reset()
	if err := m.run(t.Context(), []string{"policy", "promote", "docs", "--repository", "Smana/a", "--output", "json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"kind": "raise"`) || !strings.Contains(out.String(), `"head": "c0ffee0000000000000000000000000000000000"`) {
		t.Fatalf("promotion JSON: %s", out.String())
	}
	out.Reset()
	if err := m.run(t.Context(), []string{"policy", "drill", "Smana/a#41"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "https://github.com/Smana/a/pull/42") {
		t.Fatalf("drill: %s", out.String())
	}
}

// The fixture policies of Smana/a: docs in shadow (prose), alert-rules in shadow (unchecked), docs-links live.
func fixtureMeanings() map[string]meaning.Sentence {
	in := func(name, mode string, cl config.Class) meaning.Sentence {
		return meaning.Build(meaning.Input{Name: name, Mode: mode, Class: cl})
	}
	return map[string]meaning.Sentence{
		"docs":        in("docs", "shadow", config.Class{AllowedFiles: []string{`^.+\.md$`}, MaxPatchFiles: 5}),
		"alert-rules": in("alert-rules", "shadow", config.Class{AllowedFiles: []string{`^observability/.+\.ya?ml$`}}),
		"docs-links":  in("docs-links", "live", config.Class{}),
	}
}

func policyReportJSON(t *testing.T) []byte {
	t.Helper()
	m := fixtureMeanings()
	ptr := func(s meaning.Sentence) *meaning.Sentence { return &s }
	rep := evidence.Report{Repository: "Smana/a", Factory: "aws-0", Classes: []evidence.ClassReport{
		{Class: "docs", Mode: "shadow", Meaning: ptr(m["docs"]), Evidence: &evidence.Evidence{Clean: 7, Minimum: 20, Drill: "none",
			Shadow: evidence.ShadowTally{Changed: 1}, Blockers: []string{"below_minimum", "no_drill"}}},
		{Class: "alert-rules", Mode: "shadow", Source: "repository", Meaning: ptr(m["alert-rules"]), Evidence: &evidence.Evidence{Clean: 8, Minimum: 20, Pace: 6, ETAWeeks: 8}},
		{Class: "docs-links", Mode: "live", Meaning: ptr(m["docs-links"]), Evidence: &evidence.Evidence{Clean: 5, Minimum: 5,
			Outcomes: evidence.OutcomeTally{Merges: 34, Conclusive: 34}}},
		{Class: "readme", Mode: "shadow", Source: "repository", Reason: "relaxed", Unproposed: "relaxed", Meaning: ptr(m["docs"]),
			Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: "none", Blockers: []string{"no_drill"}}},
		{Class: "changelog", Mode: "shadow", Source: "repository", Reason: "relaxed", Meaning: ptr(m["docs"]),
			Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: "passed"}},
		{Class: "faq", Mode: "shadow", Source: "repository", Meaning: ptr(m["docs"]), Proposal: &evidence.Proposal{Path: ".github/agent-factory.yaml", Line: 6},
			Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: "passed", Eligible: true}},
		{Class: "glossary", Mode: "shadow", Source: "repository", Unproposed: "not_in_repository_policy", Meaning: ptr(m["docs"]),
			Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: "passed", Eligible: true}},
		{Class: "notes", Mode: "shadow", Source: "repository", Reason: "relaxed", Unproposed: "lift_refused", Meaning: ptr(m["docs"]),
			Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: "passed", Eligible: true}},
	}}
	rep.RepositoryStatus = &evidence.RepositoryStatusView{Namespace: "agent-system", Generation: 3, Status: factoryv1.RepositoryStatus{Authority: "repository",
		Classes: []factoryv1.BindingStatus{{Name: "readme", Mode: "live", ServedMode: "shadow", Reason: "relaxed", Message: "maxModifiedLines raised or removed"},
			{Name: "changelog", Mode: "live", ServedMode: "shadow", Reason: "relaxed", Message: "allowedFiles widened"},
			{Name: "notes", Mode: "live", ServedMode: "shadow", Reason: "relaxed", Message: "maxModifiedLines raised or removed"}},
		Promotions: []factoryv1.PromotionIntent{{Class: "alert-rules", Kind: "raise", PullRequest: 91, State: "open"},
			{Class: "changelog", Kind: "lift", PullRequest: 92, State: "open"}}}}
	raw, err := json.Marshal(map[string]any{"report": rep})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func timelineJSON(t *testing.T) []byte {
	t.Helper()
	raw, err := json.Marshal(policyview.Timeline{Repository: "Smana/b", PullRequest: 7, Meanings: fixtureMeanings(), Decisions: []policyview.Decision{
		{Head: "abc", Class: "alert-rules", Verdict: "shadow", Reason: "shadow_would_arm", Signal: "none"},
		{Head: "abc", Class: "docs", Verdict: "human", Reason: "patch_too_large"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Correctness signals W8: explain says whether each policy held, what checked the meaning and, with
// no signal, how to add one; the rules of the next plan are not promised.
func TestPolicyExplainSaysWhatCheckedTheMeaning(t *testing.T) {
	m, out, _ := policyOnlineApp(t)
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/b#7"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"alert-rules", "holds", "meaning checked by: nothing", "To have its meaning checked: require a plan and tests.",
		"recorded as: would have merged. Merge it unchanged if you agree", "does not hold: ", "meaning checked by: nothing: this is prose"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "Never merges without you") || strings.Contains(out.String(), "factory/wrong") {
		t.Errorf("a rule the gate does not apply is promised:\n%s", out.String())
	}
}

// W8, W1: a policy of a repository prints the sentence the factory built, its progress with the
// judge of every number, and each blocker with its next step.
func TestPolicyExplainOfAPolicy(t *testing.T) {
	m, out, _ := policyOnlineApp(t)
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a", "docs"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{fixtureMeanings()["docs"].Plain(), "7 of 20 agreed: you merged 7 unchanged, changed 1. 0 wrong calls. Rollback drill: not done.",
		"Blocks promotion: Needs 13 more decisions you agree with.", "Blocks promotion: No rollback drill on this repository yet.",
		"docs/merge-policies.md#holds-agreed-signal-checked"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a", "nope"}); err == nil {
		t.Fatal("an unknown policy explained")
	}
}

// D10, RP7: a demoted policy reads as served, shadow, says why, offers its promotion and what
// blocks it.
func TestPolicyCLISaysAPolicyIsDemoted(t *testing.T) {
	m, out, _ := policyOnlineApp(t)
	if err := m.run(t.Context(), []string{"policy", "list", "--repository", "Smana/a"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "shadow (relaxed)") {
		t.Errorf("list:\n%s", out.String())
	}
	out.Reset()
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a", "readme"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Demoted: a merged edit relaxed this live policy (maxModifiedLines raised or removed). Promote to serve it live as written, or tighten it in the file.",
		"Blocks promotion: No rollback drill on this repository yet.",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "Promote: ") {
		t.Errorf("a blocked policy offers a promote command:\n%s", out.String())
	}
}

// M4: the promote command is offered as the card offers its button: an eligible policy maku can
// propose, with no promotion open. A policy the file does not bind, or whose mode line maku cannot
// annotate, gets none, and a demoted one maku cannot lift is told only to tighten it.
func TestPolicyExplainOffersPromoteOnlyWhereTheCardDoes(t *testing.T) {
	for _, tc := range []struct {
		policy  string
		promote bool
		want    []string
		not     []string
	}{
		{policy: "faq", promote: true},
		{policy: "glossary"},
		{policy: "notes", want: []string{"Demoted: a merged edit relaxed this live policy (maxModifiedLines raised or removed). Tighten it in the file to serve it live."},
			not: []string{"Promote to serve it live"}},
	} {
		t.Run(tc.policy, func(t *testing.T) {
			m, out, _ := policyOnlineApp(t)
			if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a", tc.policy}); err != nil {
				t.Fatal(err)
			}
			line := "Promote: maku policy promote " + tc.policy + " --repository Smana/a"
			if strings.Contains(out.String(), line) != tc.promote {
				t.Errorf("promote line %v, want %v:\n%s", !tc.promote, tc.promote, out.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(out.String(), want) {
					t.Errorf("missing %q in\n%s", want, out.String())
				}
			}
			for _, not := range tc.not {
				if strings.Contains(out.String(), not) {
					t.Errorf("says %q:\n%s", not, out.String())
				}
			}
		})
	}
}

// policyPageJSON is a repository-held page with the broker's own records: its promotion requests
// and its operators' exceptions, as the class card reads them.
func policyPageJSON(t *testing.T) []byte {
	t.Helper()
	m := fixtureMeanings()
	ptr := func(s meaning.Sentence) *meaning.Sentence { return &s }
	held := func(class string, e evidence.Evidence) evidence.ClassReport {
		return evidence.ClassReport{Class: class, Mode: "shadow", Source: "repository", Meaning: ptr(m["docs"]),
			Proposal: &evidence.Proposal{Path: ".github/agent-factory.yaml", Line: 6}, Evidence: &e}
	}
	eligible := evidence.Evidence{Clean: 20, Minimum: 20, Drill: "passed", Eligible: true}
	short := evidence.Evidence{Clean: 12, Minimum: 20, Drill: "passed", Blockers: []string{"below_minimum"}}
	rep := evidence.Report{Repository: "Smana/c", Factory: "aws-0", Classes: []evidence.ClassReport{
		held("requested", eligible), held("opened", eligible), held("abandoned", eligible),
		held("excepted", short), held("expired", short), held("too-short", evidence.Evidence{Clean: 8, Minimum: 20, Drill: "passed", Blockers: []string{"below_minimum"}}),
		held("pending", short), held("wrong-call", evidence.Evidence{Clean: 12, Bad: 1, Minimum: 20, Drill: "passed", Blockers: []string{"below_minimum", "bad_outcome"}}),
	}}
	future, past := "2099-01-01T00:00:00Z", "2001-01-01T00:00:00Z"
	raw, err := json.Marshal(map[string]any{"report": rep,
		"promotions": []map[string]any{
			{"id": "p1", "class": "requested", "state": "requested"},
			{"id": "p2", "class": "opened", "state": "pr_opened", "pullRequest": 93},
			{"id": "p3", "class": "abandoned", "state": "abandoned", "pullRequest": 94},
		},
		"exceptions": []map[string]any{
			{"id": "x1", "class": "excepted", "minimum": 10, "state": "approved", "expiresAt": future},
			{"id": "x2", "class": "expired", "minimum": 10, "state": "approved", "expiresAt": past},
			{"id": "x3", "class": "too-short", "minimum": 10, "state": "approved", "expiresAt": future},
			{"id": "x4", "class": "pending", "minimum": 10, "state": "requested"},
			{"id": "x5", "class": "wrong-call", "minimum": 10, "state": "approved", "expiresAt": future},
		}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The promote command is offered where the class card offers its button (web/src/class-card.ts):
// a policy eligible under an approved, unexpired exception counts as eligible, and its command
// names the exception the broker must promote under; while the broker holds a promotion request
// or its open pull request, no second command is offered.
func TestPolicyExplainPromoteLineMatchesTheCard(t *testing.T) {
	for _, tc := range []struct {
		name, policy, line string
	}{
		{name: "a requested promotion hides the command", policy: "requested"},
		{name: "an opened promotion hides the command", policy: "opened"},
		{name: "a closed promotion does not hide it", policy: "abandoned",
			line: "Promote: maku policy promote abandoned --repository Smana/c"},
		{name: "an approved exception makes the policy eligible", policy: "excepted",
			line: "Promote: maku policy promote excepted --repository Smana/c --exception x1"},
		{name: "an expired exception does not", policy: "expired"},
		{name: "an exception whose minimum is not met does not", policy: "too-short"},
		{name: "a requested exception does not", policy: "pending"},
		{name: "an exception does not cover a wrong call", policy: "wrong-call"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, out, _ := policyOnlineApp(t)
			if err := m.run(t.Context(), []string{"policy", "explain", "Smana/c", tc.policy}); err != nil {
				t.Fatal(err)
			}
			var got string
			for l := range strings.Lines(out.String()) {
				if strings.HasPrefix(l, "Promote: ") {
					got = strings.TrimSpace(l)
				}
			}
			if got != tc.line {
				t.Errorf("promote line %q, want %q:\n%s", got, tc.line, out.String())
			}
			// Under an exception the card says so in place of the blockers it lifts.
			const under = "Eligible to promote under exception x1 (10 agreed decisions required)."
			if tc.policy == "excepted" && (!strings.Contains(out.String(), under) || strings.Contains(out.String(), "Blocks promotion")) {
				t.Errorf("an excepted policy reads:\n%s", out.String())
			}
			if tc.policy == "expired" && (strings.Contains(out.String(), "Eligible to promote") || !strings.Contains(out.String(), "Blocks promotion")) {
				t.Errorf("an expired exception reads:\n%s", out.String())
			}
		})
	}
}

// The promote command sends the exception it names, as the card's button does.
func TestPolicyPromoteSendsTheException(t *testing.T) {
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"promotion":{"id":"p1","state":"pr_opened","pullRequestURL":"https://github.com/Smana/c/pull/9"},"proposal":{"path":".github/agent-factory.yaml","line":6}}`))
	}))
	t.Cleanup(srv.Close)
	m, out, _ := policyOnlineApp(t)
	if err := makucli.SaveJSON(filepath.Join(m.Dir, "config.json"), &makucli.Config{URL: srv.URL, HumanMode: makucli.HumanModeLocal}); err != nil {
		t.Fatal(err)
	}
	m.HC = srv.Client()
	for _, tc := range []struct {
		name string
		args []string
		want map[string]string
	}{
		{name: "with an exception", args: []string{"--exception", "x1"},
			want: map[string]string{"repository": "Smana/c", "class": "excepted", "exceptionId": "x1"}},
		{name: "without one", want: map[string]string{"repository": "Smana/c", "class": "excepted"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got = nil
			args := append([]string{"policy", "promote", "excepted", "--repository", "Smana/c"}, tc.args...)
			if err := m.run(t.Context(), args); err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("sent %v, want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("sent %v, want %v", got, tc.want)
				}
			}
			if !strings.Contains(out.String(), "https://github.com/Smana/c/pull/9") {
				t.Errorf("out:\n%s", out.String())
			}
		})
	}
}

// RP7, R11: a demoted policy whose promotion pull request is open says it runs in shadow until that
// merges, as the card does: never to promote again, nor a promote command beside the open one.
func TestPolicyExplainOfADemotedPolicyWithAnOpenPromotion(t *testing.T) {
	m, out, _ := policyOnlineApp(t)
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a", "changelog"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Demoted: a merged edit relaxed this live policy (allowedFiles widened). It runs in shadow until maku's promotion pull request is merged unchanged.",
		"Pull request #92 open: merge it unchanged. https://github.com/Smana/a/pull/92",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	for _, not := range []string{"Promote to serve it live", "Promote: "} {
		if strings.Contains(out.String(), not) {
			t.Errorf("says %q:\n%s", not, out.String())
		}
	}
}

// RP12, R11: a repository-held policy's explain says what promotion opens and the factory's open
// pull request in words; with that one open it offers no second promotion, and never says to set
// mode: live by hand.
func TestPolicyExplainOfARepositoryHeldPolicy(t *testing.T) {
	m, out, _ := policyOnlineApp(t)
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a", "alert-rules"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Promotion opens a one-line pull request on this repository; merge it to take the policy live. Editing mode by hand runs it in shadow.",
		"Pull request #91 open: merge it unchanged. https://github.com/Smana/a/pull/91",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	for _, not := range []string{"set mode: live", "Promote: "} {
		if strings.Contains(out.String(), not) {
			t.Errorf("says %q:\n%s", not, out.String())
		}
	}
}

// RP12: each state of the factory's promotion pull request reads as the class card says it.
func TestIntentWords(t *testing.T) {
	for _, tc := range []struct {
		name   string
		intent factoryv1.PromotionIntent
		want   string
	}{
		{"an open pull request is merged unchanged", factoryv1.PromotionIntent{State: "open", PullRequest: 7},
			"Pull request #7 open: merge it unchanged. https://github.com/Smana/a/pull/7"},
		{"a pull request not opened yet says nothing", factoryv1.PromotionIntent{State: "open"}, ""},
		{"a changed pull request is closed and promoted again", factoryv1.PromotionIntent{State: "changed", PullRequest: 7},
			"#7 changed after maku opened it: merging it will not promote. Close it and promote again. https://github.com/Smana/a/pull/7"},
		{"a class changed on the base is promoted again", factoryv1.PromotionIntent{State: "class_changed", PullRequest: 7},
			"#7 merged, but the policy changed on the default branch since: it runs in shadow. Promote again. https://github.com/Smana/a/pull/7"},
		{"a merge by a non-maintainer does not promote", factoryv1.PromotionIntent{State: "vetoed", Reason: "merged_by_other", PullRequest: 7},
			"#7 was merged by someone who is not a maintainer here: the policy runs in shadow. https://github.com/Smana/a/pull/7"},
		{"a veto names its blocker without a count", factoryv1.PromotionIntent{State: "vetoed", Reason: "bad_outcome", PullRequest: 7},
			"#7 merged but did not promote. Wrong calls among its recent merges. https://github.com/Smana/a/pull/7"},
		{"an unknown veto shows its code", factoryv1.PromotionIntent{State: "vetoed", Reason: "evidence_unread", PullRequest: 7},
			"#7 merged but did not promote (evidence_unread). https://github.com/Smana/a/pull/7"},
		{"a veto reason that is not a code is dropped", factoryv1.PromotionIntent{State: "vetoed", Reason: "Bad\x1b[2Jcode", PullRequest: 7},
			"#7 merged but did not promote. https://github.com/Smana/a/pull/7"},
		{"a recognised merge is live", factoryv1.PromotionIntent{State: "recognized", PullRequest: 7},
			"Live since #7. https://github.com/Smana/a/pull/7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.intent.Class = "docs"
			rep := evidence.Report{Repository: "Smana/a", RepositoryStatus: &evidence.RepositoryStatusView{
				Status: factoryv1.RepositoryStatus{Promotions: []factoryv1.PromotionIntent{{Class: "other", State: "open", PullRequest: 1}, tc.intent}}}}
			if got := intentWords(rep, "docs"); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// promoteRefusals are the fixture broker's refusals, by the class asked for.
var promoteRefusals = map[string]string{
	"moving":     `{"error":"policy_moving"}`,
	"open":       `{"error":"promotion_open"}`,
	"superseded": `{"error":"promotion_superseded"}`,
	"branch":     `{"error":"promotion_branch_exists"}`,
	"no-writer":  `{"error":"no_write_connection"}`,
	"no-object":  `{"error":"no_repository_object"}`,
	"long":       `{"error":"requester_too_long"}`,
	"down":       `{"error":"promotion_unavailable"}`,
	"live":       `{"error":"not_promotable"}`,
	"blocked":    `{"error":"not_eligible","blockers":["below_minimum","bad_outcome","no_drill"]}`,
	"pending":    `{"error":"evidence_pending"}`,
	"other":      `{"error":"brand_new_code"}`,
}

// RP5, RP12, RP13: each promotion refusal reads as the cause and the next step, the reference
// page's words; a not_eligible lists its blockers; an unknown code is left as the broker said it.
func TestPolicyPromoteRefusalsInWords(t *testing.T) {
	for _, tc := range []struct {
		class string
		want  []string
	}{
		{"moving", []string{"has not read the latest .github/agent-factory.yaml", "retry after its next read, within five minutes"}},
		{"open", []string{"already has an open promotion", "merge or close it"}},
		{"superseded", []string{"moved the promotion on while this one opened it", "promote again once none is open"}},
		{"branch", []string{"a branch of that name is left on the repository", "delete it, then promote again"}},
		{"no-writer", []string{"neither the merger App nor the factory App can write to the repository", "merge.mergerLogin"}},
		{"no-object", []string{"no Repository object records the promotion", "serve the repository from a Repository"}},
		{"long", []string{"longer than the 64 characters a promotion records", "shorter principal"}},
		{"down", []string{"the factory could not be reached", "retry later"}},
		{"live", []string{"only a served shadow policy", "maku policy explain"}},
		{"blocked", []string{"not eligible for promotion yet", "Needs more decisions you agree with. Merge unchanged the pull requests it would have merged.",
			"Wrong calls among its recent merges.", "No rollback drill on this repository yet. Run `maku policy drill owner/name#PR`"}},
		{"pending", []string{"the evidence is still being read from GitHub", "wait for it, then retry"}},
		{"other", []string{"brand_new_code"}},
	} {
		t.Run(tc.class, func(t *testing.T) {
			m, out, _ := policyOnlineApp(t)
			err := m.run(t.Context(), []string{"policy", "promote", tc.class, "--repository", "Smana/a"})
			if err == nil {
				t.Fatalf("promoted: %s", out.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("missing %q in %q", want, err)
				}
			}
		})
	}
}

// CS7: list leads with each policy, what checks it and its progress, then the decisions.
func TestPolicyListLeadsWithThePolicies(t *testing.T) {
	m, out, _ := policyOnlineApp(t)
	if err := m.run(t.Context(), []string{"policy", "list", "--repository", "Smana/a"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"CHECKED BY", "WRONG CALLS", "nothing (prose)", "7 of 20 agreed · no agreed merge in 28 days", "8 of 20 agreed · about 8 weeks at the last 28 days' pace", "links-only", "34 merged alone, 34 quiet"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if !strings.HasPrefix(got, "POLICY") || strings.Index(got, "PR ") < strings.Index(got, "WRONG CALLS") {
		t.Errorf("the policies come first:\n%s", got)
	}
	if strings.Contains(strings.ToLower(got), "clean") || strings.Contains(strings.ToLower(got), "healthy") {
		t.Errorf("an old word:\n%s", got)
	}
}

// The promote command a terminal prints carries no hidden character from the class or repository.
func TestPromoteLineIsInert(t *testing.T) {
	if got, want := promoteLine("docs\u202e\x1b[2J", "Smana/\u200ba", ""), "Promote: maku policy promote docs[2J --repository Smana/a"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A repository's hidden characters never reach the terminal in the pull request's link.
func TestIntentWordsIsInert(t *testing.T) {
	rep := evidence.Report{Repository: "Smana/\u202ea\x1b", RepositoryStatus: &evidence.RepositoryStatusView{
		Status: factoryv1.RepositoryStatus{Promotions: []factoryv1.PromotionIntent{{Class: "docs", State: "recognized", PullRequest: 7}}}}}
	if got, want := intentWords(rep, "docs"), "Live since #7. https://github.com/Smana/a/pull/7"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
