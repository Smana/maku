// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intake"
)

// handoffReply is handoff/v1's fields these tests read.
type handoffReply struct {
	ID       string `json:"id"`
	Ready    bool   `json:"ready"`
	Question *struct {
		Text        string `json:"text"`
		Recommended string `json:"recommended"`
	} `json:"question"`
}

func handoffCall(t *testing.T, e env, args map[string]any) handoffReply {
	t.Helper()
	got := call(t, e, viaRoomctl("dev"), "handoff", args)
	if got.isError {
		t.Fatalf("handoff %v: %s", args, got.text)
	}
	var r handoffReply
	if err := json.Unmarshal(got.structured, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func storedPlan(t *testing.T, st *memHandoffStore, e env, id string) intake.Plan {
	t.Helper()
	row, err := st.GetHandoff(t.Context(), id, e.intake.clock())
	if err != nil {
		t.Fatal(err)
	}
	var p intake.Plan
	if err := json.Unmarshal(row.Plan, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// modelReplyFor is the gateway's answer carrying p's first issue and gaps as the model's draft.
func modelReplyFor(t *testing.T, p intake.Plan, gaps []intake.Gap) []byte {
	t.Helper()
	draft, err := json.Marshal(map[string]any{
		"repository": p.Repository,
		"issues": []any{map[string]any{
			"title": p.Issues[0].Title, "body": p.Issues[0].Body, "class": p.Issues[0].Class,
		}},
		"gaps": gaps,
	})
	if err != nil {
		t.Fatal(err)
	}
	content, err := json.Marshal(string(draft))
	if err != nil {
		t.Fatal(err)
	}
	return []byte(`{"choices":[{"message":{"content":` + string(content) + `}}],` +
		`"usage":{"prompt_tokens":10,"completion_tokens":20}}`)
}

// templateGapReply is a docs fix whose body states neither an observable result nor a check: the
// floor adds the two template gaps behind the model's one real question.
func templateGapReply(t *testing.T) []byte {
	t.Helper()
	p := planFixture(t, "single")
	p.Issues[0].Body = "## What is wrong\nThe cheat sheet lists a PR label the factory never applies.\n" +
		"[NEEDS CLARIFICATION: g1 Which label does the factory apply instead?]\n\n" +
		"## What it should be\nBetter.\n\n## Acceptance check\nFine."
	return modelReplyFor(t, p, []intake.Gap{{ID: "g1", Section: "what-is-wrong", Text: "Which label does the factory apply instead?",
		Recommended: intake.Answer{Answer: "Correct it to maku:run.", Why: "the factory applies maku:run"}}})
}

// #625: three open gaps, one question; the two template gaps are assumed as A records.
func TestHandoffAsksAtMostOneQuestion(t *testing.T) {
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st))
	e.intake.replyWith(templateGapReply(t))

	r := handoffCall(t, e, map[string]any{"text": "the cheat sheet in docs/cheatsheet.md lists a PR label the factory never applies"})
	if r.Ready || r.Question == nil || r.Question.Text != "Which label does the factory apply instead?" {
		t.Fatalf("result = %+v", r)
	}
	p := storedPlan(t, st, e, r.ID)
	if len(p.Gaps) != 1 || strings.Count(p.Issues[0].Body, "[NEEDS CLARIFICATION") != 1 ||
		!strings.Contains(p.Issues[0].Body, "A1 [g2]: assumed") || !strings.Contains(p.Issues[0].Body, "A2 [g3]: assumed") {
		t.Fatalf("gaps = %+v\n%s", p.Gaps, p.Issues[0].Body)
	}
}

// #625: only template gaps open is a ready plan, and a stated done-when is the acceptance check.
func TestHandoffTemplateGapsOnlyIsReady(t *testing.T) {
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st))
	p := planFixture(t, "single")
	p.Issues[0].Body = "## What is wrong\nThe FAIL row in docs/troubleshooting.md names factory-handoff.\n\n" +
		"## What it should be\nBetter.\n\n## Acceptance check\nFine."
	e.intake.replyWith(modelReplyFor(t, p, nil))

	r := handoffCall(t, e, map[string]any{"text": "the FAIL row in docs/troubleshooting.md names the old factory-handoff skill; done when that row names maku-handoff"})
	if !r.Ready || r.Question != nil {
		t.Fatalf("result = %+v", r)
	}
	body := storedPlan(t, st, e, r.ID).Issues[0].Body
	if !strings.Contains(body, "Done when that row names maku-handoff.") {
		t.Fatalf("the stated done-when is not the acceptance check:\n%s", body)
	}
}

// #625 comment: an answered question stays answered. The answer reaches every later re-plan of the
// handoff, and a re-plan that would ask again (here, the same two gaps) asks nothing.
func TestHandoffReplanKeepsTheAnswer(t *testing.T) {
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st),
		intakeOption(t, func(_ *fakeIntake, in *Intake) { in.MaxRounds = 3 }))
	e.intake.replyWith(twoGapModelReply(t))
	r1 := handoffCall(t, e, map[string]any{"text": "the install link in README.md is dead"})
	if r1.Question == nil || r1.Question.Text != "Which install URL?" {
		t.Fatalf("begin = %+v", r1)
	}

	cand, err := answerFirstGap(storedPlan(t, st, e, r1.ID), "https://example.test/install")
	if err != nil {
		t.Fatal(err)
	}
	e.intake.replyWith(revisionModelReply(t, cand))
	r2 := handoffCall(t, e, map[string]any{"id": r1.ID, "answer": "https://example.test/install"})
	if !r2.Ready || r2.Question != nil {
		t.Fatalf("an answered handoff asked again: %+v", r2)
	}
	if !strings.Contains(e.intake.sent(), "Answered: Which install URL? — https://example.test/install") {
		t.Fatalf("the answer did not reach the model:\n%s", e.intake.sent())
	}

	// A reply to the ready plan re-plans; the model re-opens both gaps, and neither is asked.
	e.intake.replyWith(twoGapModelReply(t))
	r3 := handoffCall(t, e, map[string]any{"id": r1.ID, "answer": "also say which page it is"})
	if !r3.Ready || r3.Question != nil {
		t.Fatalf("a re-plan re-opened an answered gap: %+v", r3)
	}
	sent := e.intake.sent()
	if !strings.Contains(sent, "Answered: Which install URL? — https://example.test/install") || !strings.Contains(sent, "also say which page it is") {
		t.Fatalf("the re-plan forgot an answer:\n%s", sent)
	}
}

// twoServed serves smana/ai-native-ref and smana/runlore-kb, both public and writable by dev, and
// answers the path lookup from holds: a path exists only in the repository it names.
func twoServed(t *testing.T, holds map[string]string) option {
	t.Helper()
	repos := intakeOption(t, func(_ *fakeIntake, in *Intake) {
		in.Allow = map[string]bool{"Smana/ai-native-ref": true, "Smana/runlore-kb": true}
		in.Public = publicRepos{"smana/ai-native-ref": true, "smana/runlore-kb": true}
		if holds != nil {
			in.Paths = func(_ context.Context, repository, path string) (bool, error) {
				return strings.EqualFold(holds[path], repository), nil
			}
		}
	})
	return func(s *Server, h *fanout.Hub, v *hubView) {
		repos(s, h, v)
		w := world(nil)
		w.set(func() {
			w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}, "smana/runlore-kb": {"dev"}}
		})
		w.gate(s)
	}
}

// #626: a path the request quotes picks the repository that holds it, before the model chooses.
func TestHandoffGroundsAQuotedPath(t *testing.T) {
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st),
		twoServed(t, map[string]string{"tooling/aws-0/agent-factory/helm-values-sponsored.yaml": "smana/ai-native-ref"}))

	r := handoffCall(t, e, map[string]any{"text": "the budget numbers in tooling/aws-0/agent-factory/helm-values-sponsored.yaml are wrong in README.md"})
	if !r.Ready {
		t.Fatalf("a grounded repository was asked about: %+v", r)
	}
	sent := e.intake.sent()
	if !strings.Contains(sent, "- smana/ai-native-ref") || strings.Contains(sent, "runlore-kb") {
		t.Fatalf("the model was offered the wrong repositories:\n%s", sent)
	}
}

// #626: several candidates and nothing that grounds one: the one question is which repository, and
// an answer that quotes a path is grounded on the re-plan.
func TestHandoffAsksWhichRepository(t *testing.T) {
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st),
		twoServed(t, map[string]string{"tooling/aws-0/agent-factory/helm-values-sponsored.yaml": "smana/ai-native-ref"}))

	r1 := handoffCall(t, e, map[string]any{"text": "the reference page README.md has the wrong budget numbers for the Slack app"})
	if r1.Ready || r1.Question == nil || !strings.HasPrefix(r1.Question.Text, "Which repository") ||
		!strings.Contains(r1.Question.Text, "smana/runlore-kb") || r1.Question.Recommended != "smana/ai-native-ref" {
		t.Fatalf("result = %+v", r1)
	}
	r2 := handoffCall(t, e, map[string]any{"id": r1.ID, "answer": "dailyUSD 5 and maxCostUSD 2, from tooling/aws-0/agent-factory/helm-values-sponsored.yaml"})
	if !r2.Ready || r2.Question != nil {
		t.Fatalf("after the answer: %+v", r2)
	}
	sent := e.intake.sent()
	if strings.Contains(sent, "- smana/runlore-kb") || !strings.Contains(sent, "Answered: Which repository") {
		t.Fatalf("the re-plan was not grounded on the answer:\n%s", sent)
	}
}

// #635: a request anchored on one served repository by a quoted path, naming another served one in
// passing, is planned for the first and never refused; a repository nothing serves is still refused.
func TestHandoffServedRepositoryInPassing(t *testing.T) {
	holds := map[string]string{"tooling/aws-0/agent-factory/helm-values-sponsored.yaml": "smana/ai-native-ref"}
	text := "the budget numbers in tooling/aws-0/agent-factory/helm-values-sponsored.yaml are wrong, as runlore-kb v0.20.0 shows"
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"no repository asked", map[string]any{"text": text}},
		{"the grounded repository asked", map[string]any{"text": text, "repository": "Smana/ai-native-ref"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(newMemHandoffStore()), twoServed(t, holds))
			r := handoffCall(t, e, tc.args)
			if !r.Ready {
				t.Fatalf("a grounded repository was asked about: %+v", r)
			}
			sent := e.intake.sent()
			if !strings.Contains(sent, "- smana/ai-native-ref") || strings.Contains(sent, "- smana/runlore-kb") {
				t.Fatalf("the model was offered the wrong repositories:\n%s", sent)
			}
		})
	}

	t.Run("an unserved repository is refused", func(t *testing.T) {
		e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(newMemHandoffStore()), twoServed(t, holds))
		got := call(t, e, viaRoomctl("dev"), "handoff", map[string]any{
			"text": "the budget numbers in tooling/aws-0/agent-factory/helm-values-sponsored.yaml are wrong, as Smana/runlore v0.20.0 shows"})
		if !got.isError || got.code != "not_watching" || !strings.Contains(got.agent, "repository_not_served_here") || !strings.Contains(got.agent, "Smana/runlore isn't served here") {
			t.Fatalf("%+v", got)
		}
	})
}

// The live aws-0 handoff of 2026-11-19: the planner asks for the values and also asks the template's
// acceptance question beside a concrete check; the developer answers with mixed-case keys. The
// answer stays as typed, the plan keeps its one concrete acceptance check, and no template default
// or its A record is added on top of a concrete correction.
func TestHandoffKeepsTheAnswerAndOneAcceptanceCheck(t *testing.T) {
	const answer = "dailyUSD 5, maxCostUSD 2"
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st),
		intakeOption(t, func(_ *fakeIntake, in *Intake) { in.MaxRounds = 3 }))
	p := planFixture(t, "single")
	p.Issues[0].Title = "docs: the Slack app budget on the config reference is wrong"
	p.Issues[0].Body = "## What is wrong\nThe config reference page shows the wrong Slack app budget.\n\n" +
		"## What it should be\nLocate the config reference page in the repository, find the Slack app budget entry, " +
		"and correct it to the right value: [NEEDS CLARIFICATION: g1 What are the right Slack app budget values?]\n\n" +
		"## Acceptance check\nThe config reference page shows the correct Slack app budget value, and no other content on the page changes.\n" +
		"[NEEDS CLARIFICATION: g2 Which command or observation proves the change is done?]"
	e.intake.replyWith(modelReplyFor(t, p, []intake.Gap{
		{ID: "g1", Section: "what-it-should-be", Text: "What are the right Slack app budget values?",
			Recommended: intake.Answer{Answer: "the values in the Slack app's Helm values", Why: "they are what the app runs with"}},
		{ID: "g2", Section: "acceptance-check", Text: "Which command or observation proves the change is done?",
			Recommended: intake.Answer{Answer: "A reviewer repeats the steps in What is wrong and the problem no longer appears, and the repository's own test gate passes.",
				Why: "The issue names no command or observation; this is the weakest check that still tells done from not done."}},
	}))
	r1 := handoffCall(t, e, map[string]any{"text": "in Smana/ai-native-ref, the Slack app budget on the config reference is wrong"})
	if r1.Question == nil || r1.Question.Text != "What are the right Slack app budget values?" {
		t.Fatalf("begin = %+v", r1)
	}

	cand, err := answerFirstGap(storedPlan(t, st, e, r1.ID), answer)
	if err != nil {
		t.Fatal(err)
	}
	e.intake.replyWith(modelReplyFor(t, cand, nil))
	r2 := handoffCall(t, e, map[string]any{"id": r1.ID, "answer": answer})
	if !r2.Ready || r2.Question != nil {
		t.Fatalf("after the answer: %+v", r2)
	}

	got := call(t, e, viaRoomctl("dev"), "handoff_check", map[string]any{"id": r1.ID})
	if got.isError {
		t.Fatalf("handoff_check: %s", got.text)
	}
	var draft struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := json.Unmarshal(got.structured, &draft); err != nil {
		t.Fatal(err)
	}
	t.Logf("issue body:\n%s", draft.Body)
	b := draft.Body
	if strings.Count(b, answer) != 2 || !strings.Contains(b, "]: "+answer) {
		t.Errorf("the answer is not kept as typed in the body and its D record:\n%s", b)
	}
	if strings.Contains(b, "MUST no longer occur") || strings.Contains(b, "repeats the steps") {
		t.Errorf("a template default was added beside a concrete plan:\n%s", b)
	}
	if n := strings.Count(b, "assumed"); n != 0 {
		t.Errorf("%d template assumptions recorded beside a concrete plan:\n%s", n, b)
	}
	for line := range strings.SplitSeq(b, "\n") {
		if strings.TrimSpace(line) != "" && strings.Count(b, line+"\n") > 1 {
			t.Errorf("line repeated: %q", line)
		}
	}
	if _, err := sanitize.CheckFinalDraft(draft.Title, b); err != nil {
		t.Errorf("the rendered body is not a final draft: %v", err)
	}
}

// aws-0, v0.53.9, glm-5.3, 2026-11-19: the planner wrote titles the template check refuses (an area
// with a space, a trailing newline). The broker repairs them and the handoff goes through.
func TestHandoffRepairsThePlannersTitle(t *testing.T) {
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st))
	p := planFixture(t, "single")
	p.Issues[0].Title = "Harness reference: a careful task splits into 5 parts, but the factory caps it at 4\n"
	e.intake.replyWith(modelReplyFor(t, p, nil))

	r := handoffCall(t, e, map[string]any{"text": "the harness reference says a careful task can split into 5 parts, but the factory caps it at 4"})
	if r.ID == "" {
		t.Fatalf("result = %+v", r)
	}
	if got := storedPlan(t, st, e, r.ID).Issues[0].Title; got != "docs: Harness reference: a careful task splits into 5 parts, but the factory caps it at 4" {
		t.Fatalf("title = %q", got)
	}
	if n := e.intake.calls(); n != 1 {
		t.Fatalf("a repaired title re-asked the planner: %d calls", n)
	}
}

// A draft the contract refuses is sent back to the planner once, with the refusal, before the
// person sees a refusal; the retry is counted under its own outcome.
func TestIntakePlanRetriesARefusedDraftOnce(t *testing.T) {
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st))
	bad := planFixture(t, "single")
	bad.Issues[0].Body = "## What is wrong\nThe install link 404s."
	e.intake.replyInOrder(modelReplyFor(t, bad, nil), modelReplyFor(t, planFixture(t, "single"), nil))

	r := handoffCall(t, e, map[string]any{"text": "the install link in README.md is dead"})
	if r.ID == "" {
		t.Fatalf("result = %+v", r)
	}
	if n := e.intake.calls(); n != 2 {
		t.Fatalf("calls = %d, want the draft and one retry", n)
	}
	if sent := e.intake.sent(); !strings.Contains(sent, "Your previous reply was refused: invalid_draft: the body needs the template's sections") {
		t.Fatalf("the retry did not carry the refusal:\n%s", sent)
	}
	if body := metricsBody(t, e); !strings.Contains(body, `maku_intake_plan_total{outcome="retried",reason="invalid_draft",surface="session"} 1`) {
		t.Fatalf("the retry is not counted:\n%s", body)
	}
}

// The retry is once: a second refused draft is the person's refusal.
func TestIntakePlanRetriesOnlyOnce(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}))
	bad := planFixture(t, "single")
	bad.Issues[0].Body = "## What is wrong\nThe install link 404s."
	e.intake.replyWith(modelReplyFor(t, bad, nil))

	got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", planArgs())
	if !got.isError || !strings.Contains(got.text, "invalid_draft") {
		t.Fatalf("result = %s", got.text)
	}
	if n := e.intake.calls(); n != 2 {
		t.Fatalf("calls = %d, want 2", n)
	}
	if !strings.Contains(e.intake.logged(), `"cause":"invalid_draft: the body needs`) {
		t.Fatalf("the refusal's cause is not logged:\n%s", e.intake.logged())
	}
}

// aws-0, v0.53.9, OpenCode and Haiku, 2026-11-19: a fully stated request, ready on the first call,
// still carried the floor's "MUST no longer occur" text. A "What it should be" that states the
// request's correct values is concrete: no template default is written beside it.
func TestHandoffStatedFixGetsNoFloorText(t *testing.T) {
	const request = "the factory configuration reference shows the Slack app budget as dailyUSD 10.20 and maxCostUSD 5.10, " +
		"but tooling/aws-0/agent-factory/helm-values-sponsored.yaml sets dailyUSD 5 and maxCostUSD 2"
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st))
	p := planFixture(t, "single")
	p.Issues[0].Title = "docs: the Slack app budget on the configuration reference is wrong"
	p.Issues[0].Body = "## What is wrong\nThe factory configuration reference gives the Slack app budget as dailyUSD 10.20 and maxCostUSD 5.10.\n\n" +
		"## What it should be\nThe configuration reference gives dailyUSD 5 and maxCostUSD 2, the values helm-values-sponsored.yaml sets.\n\n" +
		"## Acceptance check\nThe configuration reference page gives dailyUSD 5 and maxCostUSD 2."
	e.intake.replyWith(modelReplyFor(t, p, nil))

	r := handoffCall(t, e, map[string]any{"text": request})
	if !r.Ready || r.Question != nil {
		t.Fatalf("result = %+v", r)
	}
	got := call(t, e, viaRoomctl("dev"), "handoff_check", map[string]any{"id": r.ID})
	if got.isError {
		t.Fatalf("handoff_check: %s", got.text)
	}
	if strings.Contains(got.text, "MUST no longer occur") || strings.Contains(string(got.structured), "MUST no longer occur") {
		t.Fatalf("the floor's default was written beside a stated fix:\n%s", got.text)
	}
}

// The eval round on aws-0 (v0.53.9, glm-5.3, 2026-11-19): each request states the wrong value and
// the right one or its source, and the planner still asked. Each handoff is Ready on the first call,
// with the stated correction recorded and no template default.
func TestHandoffAStatedCorrectionAsksNothing(t *testing.T) {
	for name, tc := range map[string]struct{ request, question, recommended string }{
		"(a)": {
			request: "the factory configuration reference shows the Slack app budget as dailyUSD 10.20 and maxCostUSD 5.10, " +
				"but tooling/aws-0/agent-factory/helm-values-sponsored.yaml sets dailyUSD 5 and maxCostUSD 2",
			question:    "Which is the source of truth for the Slack app budget?",
			recommended: "Treat tooling/aws-0/agent-factory/helm-values-sponsored.yaml as the source of truth and correct the reference.",
		},
		"(b)": {
			request:     "the harness reference says the reviewer runs on Kimi, but the factory config sets no reviewer model",
			question:    "Should the harness reference say the reviewer has no model set?",
			recommended: "Yes",
		},
		"(c)": {
			request:     "the harness reference says a careful task can split into 5 parts, but the factory caps it at 4",
			question:    "What is the correct maximum number of parts for a careful task?",
			recommended: "4",
		},
	} {
		t.Run(name, func(t *testing.T) {
			st := newMemHandoffStore()
			e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st))
			p := planFixture(t, "single")
			p.Issues[0].Body = "## What is wrong\nThe reference disagrees with the factory.\n\n" +
				"## What it should be\nThe reference states the factory's value: [NEEDS CLARIFICATION: g1 " + tc.question + "]\n\n" +
				"## Acceptance check\nIt is right."
			e.intake.replyWith(modelReplyFor(t, p, []intake.Gap{{ID: "g1", Section: "what-it-should-be", Text: tc.question,
				Recommended: intake.Answer{Answer: tc.recommended, Why: "the planner's reading"}}}))

			r := handoffCall(t, e, map[string]any{"text": tc.request})
			if !r.Ready || r.Question != nil {
				t.Fatalf("asked for what the request states: %+v", r)
			}
			b := storedPlan(t, st, e, r.ID).Issues[0].Body
			if !strings.Contains(b, "because the request states it") || !strings.Contains(b, "The page states ") {
				t.Fatalf("the stated correction is not the plan's:\n%s", b)
			}
			if strings.Contains(b, "MUST no longer occur") || strings.Contains(b, "repeats the steps") {
				t.Fatalf("a template default beside a stated correction:\n%s", b)
			}
		})
	}
}

// A request that states no value, or no contrast, still gets its one question.
func TestHandoffWithoutAStatedCorrectionAsks(t *testing.T) {
	for _, request := range []string{
		"the harness reference is wrong about the reviewer model",
		"the harness reference says the reviewer runs on Kimi, but it is wrong",
	} {
		st := newMemHandoffStore()
		e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withHandoffs(st))
		p := planFixture(t, "single")
		const q = "What is the correct reviewer model?"
		p.Issues[0].Body = "## What is wrong\nThe reference names the wrong reviewer model.\n\n" +
			"## What it should be\nThe reference names the right model: [NEEDS CLARIFICATION: g1 " + q + "]\n\n" +
			"## Acceptance check\nThe reference page shows the right model."
		e.intake.replyWith(modelReplyFor(t, p, []intake.Gap{{ID: "g1", Section: "what-it-should-be", Text: q,
			Recommended: intake.Answer{Answer: "Kimi", Why: "the planner's reading"}}}))
		if r := handoffCall(t, e, map[string]any{"text": request}); r.Ready || r.Question == nil || r.Question.Text != q {
			t.Errorf("%q: %+v, want the question asked", request, r)
		}
	}
}
