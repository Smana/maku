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
		case "/api/policy/repositories/Smana/b/decisions/7":
			_, _ = w.Write(timelineJSON(t))
		case "/api/policy/repositories/Smana/a/backtest":
			_, _ = w.Write([]byte(`{"valid":true,"repository":"Smana/a","since":"2026-10-25","counts":{"considered":1,"changed":1,"unchanged":0,"unknown":0,"matched":0},"rows":[{"pullRequest":42,"url":"https://github.com/Smana/a/pull/42","policy":"docs","before":{"verdict":"shadow","reason":"shadow_would_arm"},"after":{"verdict":"human","reason":"patch_too_large"},"change":"changed"}]}`))
		case "/api/policy/promotions":
			var in struct {
				Class       string `json:"class"`
				ExceptionID string `json:"exceptionId"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Class == "howto" && in.ExceptionID != "exc-howto" {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"not_eligible","blockers":["below_minimum"]}`))
				return
			}
			if code, ok := promoteRefusals[in.Class]; ok {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(code))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"promotion":{"id":"p1","state":"pr_opened","pullRequest":91,"pullRequestURL":"https://github.com/Smana/a/pull/91","branch":"factory/promote-docs-ba5e000"},"proposal":{"path":".github/agent-factory.yaml","line":6,"file":"factory: aws-0\n"},"kind":"raise","head":"c0ffee0000000000000000000000000000000000"}`))
		case "/api/policy/repositories/Smana/a/wrong":
			var in struct {
				PullRequest int    `json:"pullRequest"`
				Reason      string `json:"reason"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.PullRequest != 41 || in.Reason != "It names the wrong flag." {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"number":41,"url":"https://github.com/Smana/a/pull/41"}`))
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
		if _, _, err := policyPR("explain", value); err == nil {
			t.Errorf("%q accepted", value)
		}
	}
	if repo, pr, err := policyPR("explain", "owner/name#42"); err != nil || repo != "owner/name" || pr != 42 {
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
	// Under an exception the request names it: the broker counts the exception's minimum only then.
	if err := m.run(t.Context(), []string{"policy", "promote", "howto", "--repository", "Smana/a"}); err == nil {
		t.Fatal("promoted under an exception it did not name")
	}
	if err := m.run(t.Context(), []string{"policy", "promote", "howto", "--repository", "Smana/a", "--exception", "exc-howto"}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := m.run(t.Context(), []string{"policy", "drill", "Smana/a#41"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "https://github.com/Smana/a/pull/42") {
		t.Fatalf("drill: %s", out.String())
	}
	out.Reset()
	if err := m.run(t.Context(), []string{"policy", "wrong", "Smana/a#41", "--reason", "It names the wrong flag."}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "https://github.com/Smana/a/pull/41\n" {
		t.Fatalf("wrong: %s", out.String())
	}
	if err := m.run(t.Context(), []string{"policy", "wrong", "41", "--reason", "r"}); err == nil || !strings.Contains(err.Error(), "policy wrong:") {
		t.Fatalf("wrong on no pull request: %v", err)
	}
	if err := m.run(t.Context(), []string{"policy", "wrong", "Smana/a#41"}); err == nil || !strings.Contains(err.Error(), "--reason") {
		t.Fatalf("wrong without a reason: %v", err)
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
	// The exception and broker-record cases of the promote command: each a held shadow policy maku can
	// propose, its evidence eligible or 10 of 20 agreed with the drill done.
	short := func() *evidence.Evidence {
		return &evidence.Evidence{Clean: 10, Minimum: 20, Drill: "passed", Blockers: []string{"below_minimum"}}
	}
	full := func() *evidence.Evidence {
		return &evidence.Evidence{Clean: 20, Minimum: 20, Drill: "passed", Eligible: true}
	}
	for _, c := range []struct {
		class string
		e     *evidence.Evidence
	}{{"howto", short()}, {"guides", short()}, {"tutorial", short()}, {"cookbook", short()},
		{"recipes", full()}, {"manual", full()}, {"primer", full()}} {
		rep.Classes = append(rep.Classes, evidence.ClassReport{Class: c.class, Mode: "shadow", Source: "repository", Meaning: ptr(m["docs"]),
			Proposal: &evidence.Proposal{Path: ".github/agent-factory.yaml", Line: 9}, Evidence: c.e})
	}
	soon, past := time.Now().Add(24*time.Hour), time.Now().Add(-time.Hour)
	exceptions := []map[string]any{
		{"id": "exc-howto", "class": "howto", "minimum": 10, "state": "approved", "expiresAt": soon},
		{"id": "exc-guides", "class": "guides", "minimum": 10, "state": "approved", "expiresAt": past},
		{"id": "exc-tutorial", "class": "tutorial", "minimum": 15, "state": "approved", "expiresAt": soon},
		{"id": "exc-cookbook", "class": "cookbook", "minimum": 10, "state": "requested", "expiresAt": soon},
	}
	promotions := []map[string]any{
		{"id": "p-recipes", "class": "recipes", "state": "requested"},
		{"id": "p-manual", "class": "manual", "state": "pr_opened", "pullRequest": 93},
		{"id": "p-primer", "class": "primer", "state": "abandoned", "pullRequest": 94},
	}
	rep.RepositoryStatus = &evidence.RepositoryStatusView{Namespace: "agent-system", Generation: 3, Status: factoryv1.RepositoryStatus{Authority: "repository",
		Classes: []factoryv1.BindingStatus{{Name: "readme", Mode: "live", ServedMode: "shadow", Reason: "relaxed", Message: "maxModifiedLines raised or removed", LiveClass: "{}"},
			{Name: "changelog", Mode: "live", ServedMode: "shadow", Reason: "relaxed", Message: "allowedFiles widened"},
			{Name: "notes", Mode: "live", ServedMode: "shadow", Reason: "relaxed", Message: "maxModifiedLines raised or removed", LiveClass: "{}"}},
		Promotions: []factoryv1.PromotionIntent{{Class: "alert-rules", Kind: "raise", PullRequest: 91, State: "open"},
			{Class: "changelog", Kind: "lift", PullRequest: 92, State: "open"}}}}
	raw, err := json.Marshal(map[string]any{"report": rep, "promotions": promotions, "exceptions": exceptions})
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
	for _, want := range []string{fixtureMeanings()["docs"].Plain(), "7 of 20 agreed: you merged or approved 7 unchanged, changed 1. 0 wrong calls. Rollback drill: not done.",
		"Blocks promotion: Needs 13 more decisions you agree with.", "Blocks promotion: No rollback drill on this repository yet.",
		"https://maku.build/docs/use/automation/merge-policies/#holds-agreed-signal-checked"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a", "nope"}); err == nil {
		t.Fatal("an unknown policy explained")
	}
}

// A wrong call restarts the count: the progress names it, and so do its own line, with a link, and the
// blocker.
func TestAWrongCallIsNamed(t *testing.T) {
	e := &evidence.Evidence{Clean: 2, Minimum: 5, Bad: 1, Drill: evidence.DrillPassed, ETAWeeks: 3,
		Shadow: evidence.ShadowTally{MergedUnchanged: 13, Reverted: 1, Changed: 1, Closed: 2},
		Wrong:  &evidence.WrongCall{PullRequest: 412, Kind: evidence.WrongRequested}}
	for got, want := range map[string]string{
		meaning.Progress("shadow", meaning.Sentence{}, countsOf(e)): "2 of 5 agreed since the wrong call on #412: in all, you merged or approved 14 unchanged, changed 1, closed 2. 1 wrong call. Rollback drill: done.",
		wrongLine(e.Wrong, "Smana/a"):                               "Last wrong call: a maintainer requested changes on the commit it would have merged. https://github.com/Smana/a/pull/412",
		shadowProgress(e):                                           "2 of 5 agreed since the wrong call on #412 · about 3 weeks at the last 28 days' pace",
	} {
		if got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
	// An exception carries its own minimum: the wrong call has already restarted the count.
	later := time.Now().Add(time.Hour)
	if _, ok := usableException([]makucli.Exception{{Class: "docs", State: "approved", ExpiresAt: &later, Minimum: 2}}, "docs", e, time.Now()); !ok {
		t.Error("an exception the count meets is usable after a wrong call")
	}
	e.Unread = []int{9}
	if _, ok := usableException([]makucli.Exception{{Class: "docs", State: "approved", ExpiresAt: &later, Minimum: 2}}, "docs", e, time.Now()); ok {
		t.Error("an exception does not excuse a history that may hide a wrong call")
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
		"Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). Promote it to serve it live as written, or restore the version last served live in the file.",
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

// A policy raised by hand was never served live: it is told to be promoted, not to restore a version
// that does not exist.
func TestDemotedLineOfAPolicyNeverServedLive(t *testing.T) {
	row := factoryv1.BindingStatus{Name: "docs", Mode: "live", Message: "never served live: promote it"}
	for next, tc := range map[string]struct{ open, refused bool }{
		"Promote it to serve it live as written.":                                    {},
		"Set it back to mode: shadow in the file, then promote it.":                  {refused: true},
		"It runs in shadow until maku's promotion pull request is merged unchanged.": {open: true},
	} {
		want := "Demoted: no promotion covers this live policy as written (never served live: promote it). " + next
		if got := demotedLine(row, tc.open, tc.refused); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// M4: the promote command is offered as the card offers its button: an eligible policy maku can
// propose, with no promotion open. A policy the file does not bind, or whose mode line maku cannot
// annotate, gets none, and a demoted one maku cannot lift is told only to restore the version served live.
func TestPolicyExplainOffersPromoteOnlyWhereTheCardDoes(t *testing.T) {
	for _, tc := range []struct {
		policy  string
		promote bool
		want    []string
		not     []string
	}{
		{policy: "faq", promote: true},
		{policy: "glossary"},
		{policy: "notes", want: []string{"Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). Restore the version last served live in the file."},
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

// The promote command follows the card's two other rules: a policy is eligible under an approved,
// unexpired exception whose minimum its agreed decisions meet (the command then names it), and no
// command is offered while the broker's own record of a promotion is requested or has its pull
// request opened.
func TestPolicyExplainPromoteFollowsExceptionsAndTheBrokersRecord(t *testing.T) {
	for _, tc := range []struct {
		name, policy, promote string
		want, not             []string
	}{
		{name: "an approved exception whose minimum is met makes it eligible", policy: "howto",
			promote: "Promote: maku policy promote howto --repository Smana/a --exception exc-howto",
			want:    []string{"Eligible to promote under exception exc-howto (10 agreed decisions required)."},
			not:     []string{"Blocks promotion: "}},
		{name: "an expired exception does not", policy: "guides", want: []string{"Blocks promotion: "}},
		{name: "an exception whose minimum is not met does not", policy: "tutorial", want: []string{"Blocks promotion: "}},
		{name: "an exception not approved does not", policy: "cookbook", want: []string{"Blocks promotion: "}},
		{name: "a requested broker record offers no second", policy: "recipes"},
		{name: "a broker record whose pull request is open offers no second", policy: "manual"},
		{name: "an abandoned broker record leaves the command", policy: "primer",
			promote: "Promote: maku policy promote primer --repository Smana/a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, out, _ := policyOnlineApp(t)
			if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a", tc.policy}); err != nil {
				t.Fatal(err)
			}
			got := out.String()
			if tc.promote == "" && strings.Contains(got, "Promote: ") {
				t.Errorf("offers a promote command:\n%s", got)
			}
			if tc.promote != "" && !strings.Contains(got, tc.promote+"\n") {
				t.Errorf("missing %q in\n%s", tc.promote, got)
			}
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in\n%s", want, got)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("says %q:\n%s", not, got)
				}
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
		"Demoted: no promotion covers this live policy as written (allowedFiles widened). It runs in shadow until maku's promotion pull request is merged unchanged.",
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
	"refused":    `{"error":"not_eligible","blockers":["live_refused"],"refusal":"class x: it needs a\u001b[31m rendered proof"}`,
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
		{"moving", []string{"has not read the latest policy file", "retry after its next read, within five minutes"}},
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
		{"refused", []string{"not eligible for promotion yet. The factory would refuse it live: class x: it needs a[31m rendered proof."}},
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
	for _, want := range []string{"CHECKED BY", "WRONG CALLS", "nothing (prose)", "7 of 20 agreed · no agreed merge in 28 days", "8 of 20 agreed · about 8 weeks at the last 28 days' pace", "links-only", "34 merged, 34 quiet"} {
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

// Twenty merges a maintainer made in shadow are not Maku's: the live line counts its own alone.
func TestTheLiveLineCountsOnlyWhatMakuDidAlone(t *testing.T) {
	links := fixtureMeanings()["docs-links"]
	alone := 1
	rows := func(o evidence.OutcomeTally) (string, string) {
		e := &evidence.Evidence{Outcomes: o}
		return policyRows(evidence.Report{Classes: []evidence.ClassReport{{Class: "docs-links", Mode: "live", Meaning: &links, Evidence: e}}})[0].Progress,
			meaning.Progress("live", links, countsOf(e))
	}
	row, line := rows(evidence.OutcomeTally{Merges: 21, Alone: &alone, Conclusive: 21, Unattended: evidence.Unattended{Quiet: 1}})
	if row != "1 merged alone, 1 quiet" || line != "Live. 1 merged alone, all signal-checked by `links-only`. 1 quiet. 0 wrong calls." {
		t.Errorf("%q, %q", row, line)
	}
	// A factory that predates the count does not say which it merged alone.
	row, line = rows(evidence.OutcomeTally{Merges: 21, Conclusive: 21})
	if row != "21 merged, 21 quiet" || line != "Live. 21 merged, all signal-checked by `links-only`. 21 quiet. 0 wrong calls." {
		t.Errorf("%q, %q", row, line)
	}
}

// The promote command a terminal prints carries no hidden character from the class or repository.
func TestPromoteLineIsInert(t *testing.T) {
	if got, want := promoteLine("docs\u202e\x1b[2J", "Smana/\u200ba", ""), "Promote: maku policy promote docs[2J --repository Smana/a"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := promoteLine("docs", "Smana/a", "exc\u202e\x1b[2J-1"), "Promote: maku policy promote docs --repository Smana/a --exception exc[2J-1"; got != want {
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

// A binding refused live blocks under an exception too, and explain's counts carry the reason.
func TestARefusedBindingIsEligibleUnderNoException(t *testing.T) {
	later := time.Now().Add(time.Hour)
	es := []makucli.Exception{{Class: "docs", State: "approved", Minimum: 5, ExpiresAt: &later}}
	e := &evidence.Evidence{Clean: 9, Drill: evidence.DrillPassed}
	if _, ok := usableException(es, "docs", e, time.Now()); !ok {
		t.Fatal("setup: the exception is usable")
	}
	e.Refusal = "why"
	if _, ok := usableException(es, "docs", e, time.Now()); ok || countsOf(e).Refusal != "why" {
		t.Fatalf("eligible %v, counts %+v", ok, countsOf(e))
	}
}
