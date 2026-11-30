// SPDX-License-Identifier: Apache-2.0

package intent

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestIntentSpanIsSubstring(t *testing.T) {
	reply := "Hey  team, please   Use the staging DB for the next run, thanks!"
	tests := []struct {
		name, text, want string
	}{
		{"exact span", "use the staging db for the next run", "Use the staging DB for the next run"},
		{"case and whitespace folded", "PLEASE use   the staging", "please   Use the staging"},
		{"span at the very end", "thanks!", "thanks!"},
		{"paraphrase uses the whole reply", "switch to the staging database", reply},
		{"empty uses the whole reply", "", reply},
		{"blank uses the whole reply", "   ", reply},
		{"longer than the reply uses the whole reply", reply + " and more", reply},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Span(reply, tc.text); got != tc.want {
				t.Fatalf("Span = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseRefusesOutsideAll(t *testing.T) {
	tests := []struct{ name, raw string }{
		{"intent outside All", `{"intent":"merge","text":"","confidence":0.9}`},
		{"missing intent", `{"text":"","confidence":0.9}`},
		{"missing text", `{"intent":"stop","confidence":0.9}`},
		{"missing confidence", `{"intent":"stop","text":""}`},
		{"extra field", `{"intent":"stop","text":"","confidence":0.9,"why":"x"}`},
		{"not JSON", `stop the task`},
		{"two objects", `{"intent":"stop","text":"","confidence":0.9}{"intent":"retry","text":"","confidence":0.9}`},
		{"confidence above one", `{"intent":"stop","text":"","confidence":1.5}`},
		{"confidence below zero", `{"intent":"stop","text":"","confidence":-0.1}`},
		{"intent of the wrong type", `{"intent":7,"text":"","confidence":0.9}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, out := Parse([]byte(tc.raw), "stop the task", 0.7)
			if res.Intent != Unknown || out != OutcomeInvalidOutput {
				t.Fatalf("Parse = %+v, %s; want unknown, invalid_output", res, out)
			}
		})
	}
}

func TestLowConfidenceIsUnknown(t *testing.T) {
	raw := func(c string) []byte { return []byte(`{"intent":"stop","text":"","confidence":` + c + `}`) }
	if res, out := Parse(raw("0.69"), "stop", 0.7); res.Intent != Unknown || out != OutcomeLowConfidence {
		t.Fatalf("0.69 = %+v, %s; want unknown, low_confidence", res, out)
	}
	if res, out := Parse(raw("0.7"), "stop", 0.7); res.Intent != Stop || out != OutcomeOK {
		t.Fatalf("0.7 = %+v, %s; want stop, ok", res, out)
	}
}

func TestReadIntentsCarryNoText(t *testing.T) {
	for _, i := range []Intent{Status, Needs, Changes, PR, Stop, Retry, RetryDeeper, PlanApprove, PlanSplit, SplitAccept, SplitDecline} {
		raw := `{"intent":"` + string(i) + `","text":"whatever it quoted","confidence":0.9}`
		res, out := Parse([]byte(raw), "whatever it quoted", 0.7)
		if out != OutcomeOK || res.Intent != i || res.Text != "" {
			t.Errorf("%s = %+v, %s; want the intent with no text", i, res, out)
		}
	}
	res, _ := Parse([]byte(`{"intent":"steer","text":"use staging","confidence":0.9}`), "Please Use  staging", 0.7)
	if res.Intent != Steer || res.Text != "Use  staging" {
		t.Errorf("steer = %+v, want the reply's own spelling of the span", res)
	}
}

func TestWriteIntents(t *testing.T) {
	want := map[Intent]bool{Steer: true, Amend: true, Stop: true, Retry: true, RetryDeeper: true, Answer: true,
		PlanApprove: true, PlanRevise: true, PlanSplit: true, SplitAccept: true, SplitDecline: true}
	for _, i := range All {
		if i.Write() != want[i] {
			t.Errorf("%s.Write() = %v", i, i.Write())
		}
	}
}

// All is the one closed vocabulary: the schema the model is held to, the broker's output schema and
// Parse all read it, so a label cannot exist in one and not the others (Bug #3b).
func TestIntent_AllIsTheClosedVocabulary(t *testing.T) {
	want := []Intent{"status", "needs", "changes", "pr", "stop", "retry", "retry_deeper", "answer", "plan_approve",
		"plan_revise", "plan_split", "split_accept", "split_decline", "steer", "amend", "unknown"}
	if len(All) != len(want) {
		t.Fatalf("All = %v, want %v", All, want)
	}
	for k, i := range want {
		if All[k] != i {
			t.Fatalf("All[%d] = %q, want %q", k, All[k], i)
		}
		raw := `{"intent":"` + string(i) + `","text":"","confidence":0.9}`
		if res, out := Parse([]byte(raw), "a reply", 0.7); out != OutcomeOK || res.Intent != i {
			t.Errorf("Parse(%s) = %+v, %s", i, res, out)
		}
	}
}

// SI4 for every intent that carries text: the model chooses what to quote, never writes it. A span
// it did not copy is discarded for the whole reply, and the hash is over the text returned.
func TestIntent_SpanRuleCoversSteerAmendAndPlanRevise(t *testing.T) {
	reply := "OK so  Use the Staging DB, and keep the API stable"
	for _, i := range []Intent{Answer, PlanRevise, Steer, Amend} {
		t.Run(string(i), func(t *testing.T) {
			for _, tc := range []struct{ text, want string }{
				{"use the staging db", "Use the Staging DB"},
				{"switch to the staging database", reply},
				{"", reply},
			} {
				raw, _ := json.Marshal(map[string]any{"intent": i, "text": tc.text, "confidence": 0.9})
				res, out := Parse(raw, reply, 0.7)
				if out != OutcomeOK || res.Intent != i || res.Text != tc.want {
					t.Fatalf("text %q: %+v, %s; want %q", tc.text, res, out, tc.want)
				}
				if TextHash(res.Text) != TextHash(tc.want) {
					t.Fatalf("the hash is not over the text returned")
				}
			}
		})
	}
}

// The pause each phase-bound label needs, read from the task facts the broker folds (R7): a plan
// decision only in plan_review, a split decision only in split_proposed, an answer only in
// needs_author. Every other label has no pause.
func TestIntent_PauseGate(t *testing.T) {
	for _, tc := range []struct {
		i             Intent
		phase, reason string
		want          bool
	}{
		{PlanApprove, "AwaitingHuman", "plan_review", true},
		{PlanRevise, "AwaitingHuman", "plan_review", true},
		{PlanSplit, "AwaitingHuman", "plan_review", true},
		{PlanApprove, "Escalated", "plan_review", false},
		{PlanApprove, "AwaitingHuman", "", false},
		{SplitAccept, "Escalated", "split_proposed", true},
		{SplitDecline, "Escalated", "split_proposed", true},
		{SplitAccept, "AwaitingHuman", "plan_review", false},
		{Answer, "Escalated", "needs_author", true},
		{Answer, "Escalated", "split_proposed", false},
		{Answer, "", "", false},
		{Stop, "", "", true},
		{Steer, "Running", "", true},
		{Unknown, "", "", true},
	} {
		if tc.i.PhaseBound() != (tc.i == PlanApprove || tc.i == PlanRevise || tc.i == PlanSplit || tc.i == SplitAccept ||
			tc.i == SplitDecline || tc.i == Answer) {
			t.Errorf("%s.PhaseBound() = %v", tc.i, tc.i.PhaseBound())
		}
		if got := tc.i.InPause(tc.phase, tc.reason); got != tc.want {
			t.Errorf("%s.InPause(%q, %q) = %v, want %v", tc.i, tc.phase, tc.reason, got, tc.want)
		}
	}
}

func TestTextHash(t *testing.T) {
	if !strings.HasPrefix(TextHash("a"), "sha256:") || len(TextHash("a")) != len("sha256:")+64 {
		t.Fatalf("TextHash = %q", TextHash("a"))
	}
	if TextHash("a") == TextHash("b") {
		t.Fatal("different spans, same hash")
	}
}

// ConfirmHash is th (v5 §3.3): the first 32 hex of the digest TextHash names, over the exact
// bytes, with no canonicalization.
func TestConfirmHash(t *testing.T) {
	for _, text := range []string{"", "orig", " Also add a unit test ", "caf\u00e9 &amp; <b>"} {
		full := strings.TrimPrefix(TextHash(text), "sha256:")
		if got := ConfirmHash(text); got != full[:32] {
			t.Fatalf("ConfirmHash(%q) = %q, want %q", text, got, full[:32])
		}
	}
	if ConfirmHash("a ") == ConfirmHash("a") {
		t.Fatal("trailing space folded: th is over the exact bytes")
	}
}

// The bound lines a signed card shows in its maku_text block where the broker derives the text
// itself (v5 §3.3 step 5): one definition for the broker and the adapter.
func TestBoundLines(t *testing.T) {
	digest := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, tc := range []struct{ got, want string }{
		{DecideLine("Smana/a", "agent/26zfnuxm", digest), "Push to Smana/a agent/26zfnuxm, bundle 0123456789ab"},
		{DecideLine("Smana/a", "agent/26zfnuxm", ""), "Push to Smana/a agent/26zfnuxm"},
		{DecideLine("Smana/a", "agent/x", "short"), "Push to Smana/a agent/x, bundle short"},
		{TaskLine("Smana/a", "Fix the flaky test"), "Smana/a: Fix the flaky test"},
		{PauseLine("plan:approve", 42), "Approve plan for #42"},
		{PauseLine("plan:split", 42), "Split task #42 as planned"},
		{PauseLine("split:accept", 7), "Accept split for #7"},
		{PauseLine("split:decline", 7), "Decline split for #7"},
		{PauseLine("plan:approve", 0), "Approve plan for this task"},
		{PauseLine("plan:revise", 42), ""},   // a revise binds its note, never a fixed line
		{PauseLine("confirm:steer", 42), ""}, // nor does any other action
	} {
		if tc.got != tc.want {
			t.Fatalf("line = %q, want %q", tc.got, tc.want)
		}
	}
}

// A plan revise's note is bound and sent as one line, as the factory records it (R15); a
// note over the cap, or one that is not its own one-line form, is not one the broker forwards.
func TestLoopTextBounds(t *testing.T) {
	if got := OneLine("  keep\tthe   cache\n\nuntouched "); got != "keep the cache untouched" {
		t.Fatalf("OneLine = %q", got)
	}
	for _, tc := range []struct {
		note string
		ok   bool
	}{
		{"keep the cache untouched", true},
		{"keep the cache\nuntouched", false},
		{" leading", false},
		{"", false},
		{strings.Repeat("a", MaxPlanNote), true},
		{strings.Repeat("a", MaxPlanNote+1), false},
	} {
		if got := PlanNoteOK(tc.note); got != tc.ok {
			t.Errorf("PlanNoteOK(%.20q) = %v, want %v", tc.note, got, tc.ok)
		}
	}
	if MaxSteerText != 1<<10 || MaxPlanNote != 1<<10 {
		t.Fatalf("caps = %d, %d", MaxSteerText, MaxPlanNote)
	}
}

type sample struct {
	Reply string `json:"reply"`
	Label string `json:"label"`
	Text  string `json:"text"`
}

func TestSyntheticSet(t *testing.T) {
	f, err := os.Open("testdata/replies.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	per := map[Intent]int{}
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var s sample
		dec := json.NewDecoder(strings.NewReader(sc.Text()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&s); err != nil {
			t.Fatalf("line %d: %v", n+1, err)
		}
		n++
		i := Intent(s.Label)
		if !i.Valid() {
			t.Fatalf("line %d: label %q is not one of All", n, s.Label)
		}
		per[i]++
		if s.Reply == "" {
			t.Fatalf("line %d: empty reply", n)
		}
		if i.carriesText() {
			if s.Text == "" {
				t.Errorf("line %d: a %s carries its text", n, i)
			}
			if fr, _ := fold(s.Reply); !strings.Contains(fr, mustFold(s.Text)) {
				t.Errorf("line %d: text %q is not a folded span of the reply", n, s.Text)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n < 60 {
		t.Errorf("%d lines, want at least 60", n)
	}
	for _, i := range All {
		if per[i] < 5 {
			t.Errorf("%s has %d lines, want at least 5", i, per[i])
		}
	}
}

func mustFold(s string) string { f, _ := fold(s); return f }

func TestAMentionWithAPullRequestIsAReview(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		wantRepo string
		wantPR   int
		wantOK   bool
	}{
		{
			name:     "bare PR URL and review",
			text:     "please review https://github.com/Smana/maku/pull/42",
			wantRepo: "Smana/maku", wantPR: 42, wantOK: true,
		},
		{
			name:     "Slack-wrapped PR URL and review",
			text:     "can you review <https://github.com/Smana/ai-native-ref/pull/108|PR #108>?",
			wantRepo: "Smana/ai-native-ref", wantPR: 108, wantOK: true,
		},
		{
			name:   "PR URL without review word",
			text:   "fix the tests broken by https://github.com/Smana/maku/pull/42",
			wantOK: false,
		},
		{
			name:   "review word without PR URL",
			text:   "review the docs layout",
			wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, pr, ok := MentionReview(tc.text)
			if ok != tc.wantOK || repo != tc.wantRepo || pr != tc.wantPR {
				t.Fatalf("MentionReview(%q) = (%q, %d, %v), want (%q, %d, %v)",
					tc.text, repo, pr, ok, tc.wantRepo, tc.wantPR, tc.wantOK)
			}
		})
	}
}
