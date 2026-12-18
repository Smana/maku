// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
)

// callEngine invokes the internal planner or stored-plan validator directly (not via /mcp, where
// intake_plan and plan_check were removed in favour of handoff and handoff_check).
func callEngine(t *testing.T, e env, h http.Header, name string, args any) toolCall {
	t.Helper()
	rawArgs, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, e.ts.URL+"/mcp", nil)
	req.Header = h.Clone()
	p, ok := e.srv.sponsoredPrincipal(req)
	if !ok {
		rec := httptest.NewRecorder()
		p, ok = e.srv.principal(rec, req)
		if !ok {
			t.Fatalf("auth failed: %d %s", rec.Code, rec.Body.String())
		}
	}
	ctx, cancel := mcpContext(req)
	defer cancel()
	var out any
	switch name {
	case "intake_plan":
		out, err = e.srv.intakePlanTool(ctx, p, rawArgs)
	case "plan_check":
		out, err = checkPlanEngine(ctx, e.srv, p, rawArgs)
	default:
		t.Fatalf("unknown engine %q", name)
	}
	rec := httptest.NewRecorder()
	// The engine's refusal as written: a sponsored principal's answer is the text itself. A
	// developer's rendering of the same refusal is TestEverydayToolRefusalsAreCatalogueBlocks'.
	e.srv.writeTool(ctx, rec, json.RawMessage("1"), authn.Principal{Sponsored: true}, name, out, err)
	var rpcOut map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rpcOut); err != nil {
		t.Fatalf("decode engine result: %v (%s)", err, rec.Body.String())
	}
	b, _ := json.Marshal(rpcOut["result"])
	var r struct {
		Structured json.RawMessage `json:"structuredContent"`
		IsError    bool            `json:"isError"`
		Content    []struct{ Text string }
	}
	if json.Unmarshal(b, &r) != nil || len(r.Content) != 1 {
		t.Fatalf("%s: not a tool result: %v", name, rpcOut)
	}
	return toolCall{structured: r.Structured, isError: r.IsError, text: r.Content[0].Text}
}

func checkPlanEngine(ctx context.Context, s *Server, p authn.Principal, args json.RawMessage) (any, error) {
	var a struct {
		Plan       intake.Plan  `json:"plan"`
		Hash       string       `json:"hash"`
		Candidate  *intake.Plan `json:"candidate,omitempty"`
		OnBehalfOf string       `json:"on_behalf_of"`
	}
	if mcpwire.DecodeArgs(args, &a) != nil || !hashRE.MatchString(a.Hash) ||
		(a.Candidate != nil && a.Plan.APIVersion == "") {
		return nil, toolError("invalid_arguments: plan is a plan/v2 object and hash is a sha256: value, and no field outside the schema is taken")
	}
	surface := intake.SurfaceSession
	if p.Sponsored {
		surface = intake.SurfaceSlack
	}
	if a.Plan.APIVersion == intake.APIVersionV1 {
		if intake.Hash(a.Plan) != a.Hash {
			return nil, s.planCheckRefused(ctx, surface, intake.ReasonRefusal(intake.ReasonPlanChanged))
		}
		if err := claims(p, a.OnBehalfOf, 0); err != nil {
			return nil, err
		}
		next, ref := s.upgrade(ctx, p, a.OnBehalfOf, a.Plan)
		if ref != nil {
			return nil, s.planCheckRefused(ctx, surface, ref)
		}
		return replanned{plan: next}.result(s)
	}
	if a.Candidate == nil && intake.Hash(a.Plan) != a.Hash {
		return nil, s.planCheckRefused(ctx, surface, intake.ReasonRefusal(intake.ReasonPlanChanged))
	}
	if err := claims(p, a.OnBehalfOf, 0); err != nil {
		return nil, err
	}
	profileRev := a.Candidate != nil && intake.IsProfileRevision(a.Plan, *a.Candidate)
	plan, err := s.validateStoredPlan(ctx, p, a.OnBehalfOf, a.Plan, a.Hash, a.Candidate, profileRev, surface)
	if err != nil {
		return nil, err
	}
	canStart, why := false, startSponsored
	if !p.Sponsored {
		canStart, why = s.canStart(ctx, p, plan.Repository)
	}
	if s.choices.first(plan.Hash) {
		s.countChoices(ctx, plan, surface)
	}
	var text strings.Builder
	if err := roomview.Plan(&text, plan, "", s.viewOptions(false)); err != nil {
		return nil, err
	}
	return viewResult{text: text.String(), data: planChecked{Plan: plan, Hash: plan.Hash, CanStart: canStart, CanStartWhy: why}}, nil
}

// The plan server: one fake gateway, one class table and one writable public repository, which is
// what every test below reaches intake_plan through.

// intakeClasses is the class table an operator's config would carry for a docs repository: the
// roles and the ceiling are the config's, never the model's (CD17).
func intakeClasses() map[string]intake.Class {
	return map[string]intake.Class{"docs-links": {
		Roles: []string{"scoper", "implementer", "reviewer"}, CeilingUSD: 2, Source: "class:docs-links.taskUSD"}}
}

// intakeReply is a valid reply: one repository, one issue of the docs-links class, no question. It
// is the envelope a gateway answers with, and its answer is a JSON document inside a string.
var intakeReply = func() []byte {
	draft := `{"repository":"smana/ai-native-ref","evidence":[{"kind":"path","text":"the install link in the README"}],` +
		`"issues":[{"title":"docs: the install link is dead","body":"## What is wrong\nThe install link 404s.\n` +
		`## What it should be\nThe install link MUST resolve.\n## Acceptance check\nOn the link, the page MUST return 200.","class":"docs-links"}]}`
	content, err := json.Marshal(draft)
	if err != nil {
		panic(err)
	}
	return []byte(`{"id":"chatcmpl-1","object":"chat.completion","created":1762347600,"model":"glm-5.3",` +
		`"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":` + string(content) + `}}],` +
		`"usage":{"prompt_tokens":120,"completion_tokens":340,"total_tokens":460}}`)
}()

// fakeIntake is the one planner endpoint these tests reach. It counts every call — the assertion a
// refusal is held to — records the user turn the model was sent, and holds the clock `Intake.Now`
// reads, so a test steps the day instead of waiting for it.
type fakeIntake struct {
	t       *testing.T
	server  *httptest.Server
	keyPath string
	logs    *syncBuffer
	// links is the store's slack_links in these tests: a Slack user linked to an account. The ids are
	// Slack's own shape (the closed on_behalf_of pattern, as run_create's, wants two characters after
	// the T and the U; the plan's shorthand `slack:T1/U2` is a shape that pattern refuses).
	links slackLinkTable
	// surface is the surface the test expects this server's plans on, so the test asserts the one
	// the tool derived from the principal rather than the one it was told.
	surface string

	mu     sync.Mutex
	n      int // requests answered
	status int
	now    time.Time
	reply  []byte
	// queue answers the next calls in order, before reply.
	queue   [][]byte
	prompts []string
	// coordReply answers a call made with coordination_plan's system prompt, so one gateway serves
	// both tools, as the one governed route does; delay makes every answer late.
	coordReply []byte
	delay      time.Duration
}

func newFakeIntake(t *testing.T, surface string, at time.Time) *fakeIntake {
	t.Helper()
	f := &fakeIntake{t: t, surface: surface, status: http.StatusOK, now: at, logs: &syncBuffer{},
		links: slackLinkTable{"T01ABC/U02DEF": "u2", "T01ABC/U03GHI": "u3"}, reply: intakeReply}
	f.keyPath = filepath.Join(t.TempDir(), "planner-key")
	if err := os.WriteFile(f.keyPath, []byte("k-planner\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.n++
		f.prompts = append(f.prompts, userTurn(raw))
		status, reply, delay := f.status, f.reply, f.delay
		if len(f.queue) > 0 {
			reply, f.queue = f.queue[0], f.queue[1:]
		}
		if f.coordReply != nil && strings.Contains(string(raw), "You plan one coherent change") {
			reply = f.coordReply
		}
		f.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(reply)
	}))
	t.Cleanup(f.server.Close)
	return f
}

// model is the planner's client over the fake endpoint.
func (f *fakeIntake) model() *intake.Model {
	return &intake.Model{URL: f.server.URL + "/v1", APIKeyFile: f.keyPath, Alias: "tier-frontier",
		HC: f.server.Client(), Deadline: 5 * time.Second}
}

// calls is how many requests the endpoint has answered.
func (f *fakeIntake) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n
}

// advance moves the clock the planner reads.
func (f *fakeIntake) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

// advanceTo sets the clock the planner reads.
func (f *fakeIntake) advanceTo(at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = at
}

// clock is the planner's Now.
func (f *fakeIntake) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// replyWith makes the gateway answer body instead of the valid reply above.
func (f *fakeIntake) replyWith(body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply = body
}

// replyInOrder makes the gateway answer bodies, one per call, then the reply set before.
func (f *fakeIntake) replyInOrder(bodies ...[]byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queue = append(f.queue, bodies...)
}

// fail makes the gateway answer status instead of 200.
func (f *fakeIntake) fail(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

// sent is the last user turn the model was sent.
func (f *fakeIntake) sent() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.prompts) == 0 {
		return ""
	}
	return f.prompts[len(f.prompts)-1]
}

// logged is what the server's one audit line wrote.
func (f *fakeIntake) logged() string { return f.logs.String() }

// userTurn is the user message of a chat/completions body, "" when the body is not one.
func userTurn(body []byte) string {
	var req struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &req) != nil {
		return ""
	}
	for _, m := range req.Messages {
		if m.Role == "user" {
			return m.Content
		}
	}
	return ""
}

// syncBuffer is a log sink the handler writes and the test reads.
type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// slackLinkTable is the store's slack_links: a Slack user, linked to the account of that name.
type slackLinkTable map[string]string

func (l slackLinkTable) SlackLink(_ context.Context, team, user string) (string, bool, error) {
	sub, ok := l[team+"/"+user]
	return sub, ok, nil
}

// publicRepos is the visibility read in these tests: the repositories listed are public, every other
// one is not — a refusal the guard reads as "not public", never as "cannot say".
type publicRepos map[string]bool

func (p publicRepos) Public(_ context.Context, repository string) (bool, error) {
	return p[strings.ToLower(repository)], nil
}

// intakeOption runs set over the plan server the setup builds, building it on the first call: the
// tests below add their own twist (a cap, a clock, a fallback) without restating the rest.
func intakeOption(t *testing.T, set func(*fakeIntake, *Intake)) option {
	t.Helper()
	return func(s *Server, _ *fanout.Hub, v *hubView) {
		if v.intake == nil {
			v.intake = newFakeIntake(t, string(intake.SurfaceSession), time.Now())
			// The human of these tests writes one public repository; the two Slack users the link
			// table knows write it too, which is what makes the daily cap's key the only thing
			// separating them.
			w := world(nil)
			w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev", "own", "u2", "u3"}} })
			w.gate(s)
			s.Intake = &Intake{
				Classes:   intakeClasses(),
				Allow:     map[string]bool{"Smana/ai-native-ref": true},
				Model:     v.intake.model(),
				Public:    publicRepos{"smana/ai-native-ref": true},
				Links:     v.intake.links,
				Daily:     50,
				MaxRounds: 10,
				Fallback:  "off",
				Now:       v.intake.clock,
			}
			if s.Handoffs == nil {
				s.Handoffs = newMemHandoffStore()
			}
			s.Logger = slog.New(slog.NewJSONHandler(v.intake.logs, nil))
		}
		set(v.intake, s.Intake)
	}
}

// withIntake turns the planner on: the fake gateway, the docs-links class table, one writable public
// repository. surface is the one the test expects its plans on.
func withIntake(t *testing.T, surface string) option {
	t.Helper()
	if surface != string(intake.SurfaceSession) && surface != string(intake.SurfaceSlack) {
		t.Fatalf("withIntake(%q): not a surface", surface)
	}
	return intakeOption(t, func(f *fakeIntake, _ *Intake) { f.surface = surface })
}

// withIntakeDaily turns the planner on with n plans a day.
func withIntakeDaily(t *testing.T, n int) option {
	t.Helper()
	return intakeOption(t, func(_ *fakeIntake, in *Intake) { in.Daily = n })
}

// withIntakeOnHour turns the planner on with its clock fixed at at.
func withIntakeOnHour(t *testing.T, at time.Time) option {
	t.Helper()
	return intakeOption(t, func(f *fakeIntake, _ *Intake) { f.advanceTo(at) })
}

// withIntakeFallback turns the planner on with the config's fallback.
func withIntakeFallback(t *testing.T, fallback string) option {
	t.Helper()
	return intakeOption(t, func(_ *fakeIntake, in *Intake) { in.Fallback = fallback })
}

// planArgs is the one-argument call: a sentence, and no repository — the allowlist's one repository
// is the candidate set.
func planArgs() map[string]any {
	return map[string]any{"text": "the install link in the README is dead"}
}

// planFixture is a golden plan/v1, decoded through encoding/json from the planner package's own
// testdata: the human API's tests and the plan package's goldens cannot drift, so a rule `Check`
// gains is a rule plan_check is held to by the same bytes. It is the one explicit relative path in
// this package's tests.
func planFixture(t *testing.T, name string) intake.Plan {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "internal", "intake", "testdata", "plan", name+".json"))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var p intake.Plan
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return p
}

// revisionPlans is a verified round-one base with two ranked gaps and the harness's first edit:
// g1 is settled, g2 remains, and D1 is the one new record Revise's grammar requires.
func revisionPlans(t *testing.T) (base, candidate intake.Plan) {
	t.Helper()
	base = planFixture(t, "single")
	base.Rev, base.Round, base.RoundsLeft = 4, 1, 2
	base.Issues[0].Body = "## What is wrong\nThe install link 404s.\n" +
		"[NEEDS CLARIFICATION: g1 Which install URL?]\n" +
		"[NEEDS CLARIFICATION: g2 Who owns the page?]\n\n" +
		"## What it should be\nA link that resolves.\n\n" +
		"## Acceptance check\nThe link resolves."
	base.Gaps = []intake.Gap{
		{ID: "g1", Section: "what-is-wrong", Text: "Which install URL?", Recommended: intake.Answer{
			Answer: "https://example.test/install", Why: "it is the documented location"}},
		{ID: "g2", Section: "what-is-wrong", Text: "Who owns the page?", Recommended: intake.Answer{
			Answer: "The docs team owns the page.", Why: "they maintain the guide"}},
	}
	base.Question = &intake.Question{Text: base.Gaps[0].Text, Recommended: base.Gaps[0].Recommended}
	base.Hash = intake.Hash(base)
	candidate = cloneIntakePlan(t, base)
	candidate.Issues[0].Body = strings.Replace(candidate.Issues[0].Body,
		"[NEEDS CLARIFICATION: g1 Which install URL?]", "https://example.test/install", 1) +
		"\n\n## Decisions\nD1 [g1]: Use the documented install URL"
	return base, candidate
}

func cloneIntakePlan(t *testing.T, p intake.Plan) intake.Plan {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var clone intake.Plan
	if err := json.Unmarshal(raw, &clone); err != nil {
		t.Fatal(err)
	}
	return clone
}

// revisionModelReply carries the verified edit through a model re-plan, leaving g2 open.
func revisionModelReply(t *testing.T, candidate intake.Plan) []byte {
	t.Helper()
	draft, err := json.Marshal(map[string]any{
		"repository": candidate.Repository,
		"issues": []any{map[string]any{
			"title": candidate.Issues[0].Title, "body": candidate.Issues[0].Body, "class": candidate.Issues[0].Class,
		}},
		"gaps": candidate.Gaps[1:],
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

func revisionArgs(base, candidate intake.Plan) map[string]any {
	return map[string]any{"text": "the install link is dead", "plan": base,
		"hash": intake.Hash(base), "candidate": candidate}
}

// metricsBody is /metrics as these tests scrape it: the series a refused plan is counted under.
func metricsBody(t *testing.T, e env) string {
	t.Helper()
	rec := httptest.NewRecorder()
	e.exp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics: %d", rec.Code)
	}
	return rec.Body.String()
}

// CD18: one boundary, two channels, one validator. A session plans; the plan's hash is the
// broker's; roles and ceiling are the config's.
func TestIntakePlanFromASession(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session")) // a fake gateway: one repository, no question
	got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", map[string]any{"text": "the install link in README.md is dead"})
	if got.isError {
		t.Fatalf("%s", got.text)
	}
	var d struct {
		Plan     intake.Plan
		Hash     string
		Degraded bool
	}
	_ = json.Unmarshal([]byte(got.structured), &d)
	if d.Hash != intake.Hash(d.Plan) || !strings.EqualFold(d.Plan.Repository, "Smana/ai-native-ref") || d.Degraded {
		t.Fatalf("%+v", d)
	}
	if !slices.Equal(d.Plan.Issues[0].Roles, []string{"scoper", "implementer", "reviewer"}) || d.Plan.Budget.CeilingUSD != 2 {
		t.Fatalf("%+v", d.Plan.Issues[0])
	}
	// The plan says which surface produced it, and it is the caller's, not a value the request named.
	if d.Plan.Planner.Surface != e.intake.surface || d.Plan.Planner.Model != "tier-frontier" || d.Plan.Rev != 1 ||
		d.Plan.Round != 1 || d.Plan.RoundsLeft != 9 {
		t.Fatalf("%+v", d.Plan)
	}
	// The model the gateway reported is recorded beside the alias, so a swap behind it is visible.
	if d.Plan.Planner.ServedModel != "glm-5.3" {
		t.Fatalf("planner.servedModel: %+v", d.Plan.Planner)
	}
	// A session cannot claim a user or widen its ceiling: both are a sponsored principal's alone.
	for _, bad := range []map[string]any{{"text": "x", "ceiling": 99}, {"text": "x", "on_behalf_of": "slack:T01ABC/U02DEF"}} {
		if got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", bad); !got.isError || !strings.Contains(got.text, "invalid_arguments") {
			t.Errorf("%v: %s", bad, got.text)
		}
	}
	// The one audit line: the requester, the surface, the repository, the hash, the model, the
	// tokens, the outcome and the duration — and never the text that was planned.
	logs := e.intake.logged()
	for _, want := range []string{`"requester":"dev"`, `"surface":"session"`, `"repository":"smana/ai-native-ref"`,
		`"hash":"sha256:`, `"model":"tier-frontier"`, `"outcome":"planned"`, `"duration":`} {
		if !strings.Contains(logs, want) {
			t.Errorf("the audit line does not carry %s: %s", want, logs)
		}
	}
	if strings.Contains(logs, "the install link in README.md") {
		t.Errorf("the audit line carries the request's text: %s", logs)
	}
}

// CD18: the App reaches the same planner with on_behalf_of; the effective requester is the linked
// login, and a Slack user with no link is refused before any call.
func TestIntakePlanFromSlackResolvesTheLinkedLogin(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP), withIntake(t, "slack"))
	got := callEngine(t, e, bearer("slack-app"), "intake_plan", map[string]any{
		"text": "the install guide is wrong", "on_behalf_of": "slack:T01ABC/U02DEF",
		"candidates": []string{"Smana/ai-native-ref"}, "ceiling": 1.5})
	if got.isError || !strings.Contains(got.text, "$1.50") { // the channel's ceiling binds below the class's
		t.Fatalf("%s", got.text)
	}
	var d struct {
		Plan intake.Plan
	}
	_ = json.Unmarshal([]byte(got.structured), &d)
	if d.Plan.Planner.Surface != e.intake.surface || d.Plan.Budget.Source != "channel:maxCostUSD" {
		t.Fatalf("%+v", d.Plan)
	}
	// A user the link tables do not know: not_linked, zero calls to the model.
	before := e.intake.calls()
	got = callEngine(t, e, bearer("slack-app"), "intake_plan", map[string]any{"text": "x", "on_behalf_of": "slack:T01ABC/U09XYZ"})
	if !got.isError || !strings.Contains(got.text, "not_linked") || e.intake.calls() != before {
		t.Fatalf("%s (%d calls)", got.text, e.intake.calls()-before)
	}
}

// Review Focus 5: the cap is exact at the boundary, and the refusal sends no request.
func TestDailyPlanCapRefusesWithoutACall(t *testing.T) {
	e := setup(t, mcpOn, withIntakeDaily(t, 2), withIntakeOnHour(t, time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)))
	for i := 0; i < 2; i++ {
		if got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", planArgs()); got.isError {
			t.Fatalf("call %d: %s", i+1, got.text)
		}
	}
	if got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", planArgs()); !got.isError ||
		!strings.Contains(got.text, "daily_plans_reached") || e.intake.calls() != 2 {
		t.Fatalf("%s (%d)", got.text, e.intake.calls())
	}
	// The day rolls over at 00:00 UTC: the clock is the server's Now, so the test steps it.
	e.intake.advance(24 * time.Hour)
	if got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", planArgs()); got.isError {
		t.Fatalf("after midnight: %s", got.text)
	}
}

// D: the counter is the effective requester's, not the App's. Two linked Slack users each get
// their own cap; one person's plans never spend another person's allowance.
func TestTheDailyCapIsPerRequesterNotPerApp(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP), withIntakeDaily(t, 1),
		withIntakeOnHour(t, time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)))
	first := map[string]any{"text": "x", "on_behalf_of": "slack:T01ABC/U02DEF", "candidates": []string{"Smana/ai-native-ref"}}
	second := map[string]any{"text": "y", "on_behalf_of": "slack:T01ABC/U03GHI", "candidates": []string{"Smana/ai-native-ref"}}
	if got := callEngine(t, e, bearer("slack-app"), "intake_plan", first); got.isError {
		t.Fatalf("U2: %s", got.text)
	}
	if got := callEngine(t, e, bearer("slack-app"), "intake_plan", first); !got.isError || !strings.Contains(got.text, "daily_plans_reached") {
		t.Fatalf("U2 twice: %s", got.text)
	}
	if got := callEngine(t, e, bearer("slack-app"), "intake_plan", second); got.isError {
		t.Fatalf("U3 spent U2's allowance: %s", got.text)
	}
}

// Off by default: with human.intake.plan.enabled false, handoff answers the fixed unavailable line
// without calling any model.
func TestNoIntakePlansWithoutTheSwitch(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	got := call(t, e, viaRoomctl("dev"), "handoff", map[string]any{"text": "fix the dead link"})
	if !got.isError || got.code != "planning_unavailable" {
		t.Fatalf("handoff with planner off: %+v", got)
	}
}

// The model is told the class table the config defines, so a reply names one of its classes rather
// than a slug of its own (invalid_class is a refusal, not the expected answer).
func TestIntakePlanTellsTheModelTheClassTable(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"))
	if got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", planArgs()); got.isError {
		t.Fatalf("%s", got.text)
	}
	if sent := e.intake.sent(); !strings.Contains(sent, "docs-links") {
		t.Fatalf("the model was not told the classes it may name: %s", sent)
	}
}

// The design's failure contract: a request no repository of the allowlist answers names the
// repositories this requester may actually file into, so the refusal is a way forward and not a wall.
func TestARefusedRepositoryNamesTheOnesYouMayWrite(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"))
	got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", map[string]any{"text": "x", "repository": "Smana/somewhere-else"})
	if !got.isError || !strings.Contains(got.text, "repository_not_allowed") {
		t.Fatalf("%s", got.text)
	}
	if !strings.Contains(got.text, "smana/ai-native-ref") {
		t.Fatalf("the refusal does not name the repository the caller may write: %s", got.text)
	}
	if e.intake.calls() != 0 {
		t.Fatalf("a refused request called the model %d times", e.intake.calls())
	}
}

// The plan is checked before it is shown: a reply that names a repository outside the candidate set
// is refused whole, and the outsider's name is nowhere in the answer the person reads.
func TestThePlanIsCheckedBeforeItIsShown(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"))
	outsider := func() []byte {
		draft := `{"repository":"smana/ai-native-ref","alternatives":[{"repository":"smana/private-one","why":"it fits"}],` +
			`"issues":[{"title":"docs: the install link is dead","body":"## What is wrong\nThe link 404s.\n## What it should be\nA link.\n## Acceptance check\nIt resolves.","class":"docs-links"}]}`
		content, _ := json.Marshal(draft)
		return []byte(`{"choices":[{"message":{"content":` + string(content) + `}}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`)
	}()
	e.intake.replyWith(outsider)
	got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", planArgs())
	if !got.isError || !strings.Contains(got.text, "repository_not_in_candidates") {
		t.Fatalf("%s", got.text)
	}
	for _, out := range []string{got.text, string(got.structured), e.intake.logged()} {
		if strings.Contains(out, "private-one") {
			t.Fatalf("the outsider is echoed: %s", out)
		}
	}
}

// CD18: the degraded composer is reachable only when the config names it, and the plan it serves says
// so — a template draft is never mistaken for the planner's.
func TestTheComposerIsReachedOnlyWhenTheFallbackNamesIt(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"), withIntakeFallback(t, "composer"))
	e.intake.fail(http.StatusServiceUnavailable)
	got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", planArgs())
	if got.isError || !strings.Contains(got.text, intake.TemplateLabel) {
		t.Fatalf("%s", got.text)
	}
	var d struct {
		Plan     intake.Plan
		Degraded bool
	}
	_ = json.Unmarshal([]byte(got.structured), &d)
	if !d.Degraded || d.Plan.Planner.Surface != e.intake.surface || d.Plan.Round != 1 || d.Plan.RoundsLeft != 9 {
		t.Fatalf("%+v", d)
	}

	// Off, the same failure is a refusal: the composer is not a fallback anyone gets by accident.
	off := setup(t, mcpOn, withIntake(t, "session"))
	off.intake.fail(http.StatusServiceUnavailable)
	if got := callEngine(t, off, viaRoomctl("dev"), "intake_plan", planArgs()); !got.isError ||
		!strings.Contains(got.text, "planner_unavailable") {
		t.Fatalf("%s", got.text)
	}
}

// #449: the answer to the client stays generic, and the operator's audit line names the cause: the
// gateway's status here, and never the key.
func TestAPlannerFailureNamesItsCauseInTheLog(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"))
	e.intake.fail(http.StatusServiceUnavailable)
	got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", planArgs())
	if !got.isError || strings.Contains(got.text, "503") {
		t.Fatalf("the client's answer stays generic: %s", got.text)
	}
	logs := e.intake.logged()
	for _, want := range []string{`"reason":"planner_unavailable"`, `"cause":"planner_unavailable: the gateway answered 503`} {
		if !strings.Contains(logs, want) {
			t.Errorf("the audit line lacks %s: %s", want, logs)
		}
	}
}

// A below-cap revision spends exactly one model call; reaching the round cap is deterministic and
// spends none. A failed re-plan never turns into the degraded composer, which belongs to initial plans.
func TestRevisionMakesOneOrNoModelCall(t *testing.T) {
	t.Run("below cap", func(t *testing.T) {
		e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}),
			intakeOption(t, func(_ *fakeIntake, in *Intake) { in.MaxRounds = 3 }))
		base, candidate := revisionPlans(t)
		e.intake.replyWith(revisionModelReply(t, candidate))
		got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", revisionArgs(base, candidate))
		if got.isError {
			t.Fatal(got.text)
		}
		var answer planAnswer
		if err := json.Unmarshal(got.structured, &answer); err != nil {
			t.Fatal(err)
		}
		if e.intake.calls() != 1 {
			t.Fatalf("a below-cap revision made %d model calls", e.intake.calls())
		}
		if answer.Plan.Rev != 4 || answer.Plan.Round != 2 || answer.Plan.RoundsLeft != 1 {
			t.Fatalf("revision metadata = rev %d round %d left %d", answer.Plan.Rev, answer.Plan.Round, answer.Plan.RoundsLeft)
		}
		if answer.Hash == intake.Hash(base) || answer.Hash != intake.Hash(answer.Plan) || answer.Plan.Hash != answer.Hash {
			t.Fatalf("the revised hash was not renewed: %+v", answer)
		}
		if !strings.Contains(answer.Plan.Issues[0].Body, "D1 [g1]: Use the documented install URL") ||
			!strings.Contains(e.intake.sent(), "Verified candidate plan to revise:") {
			t.Fatalf("the verified candidate was not carried through: %+v", answer.Plan.Issues[0])
		}
	})

	t.Run("cap reaches a final plan without a call and spends one daily slot", func(t *testing.T) {
		e := setup(t, mcpOn, withIntakeDaily(t, 1), actorOn(&actLog{}),
			intakeOption(t, func(_ *fakeIntake, in *Intake) { in.MaxRounds = 2 }))
		base, candidate := revisionPlans(t)
		got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", revisionArgs(base, candidate))
		if got.isError {
			t.Fatal(got.text)
		}
		var answer planAnswer
		if err := json.Unmarshal(got.structured, &answer); err != nil {
			t.Fatal(err)
		}
		if e.intake.calls() != 0 {
			t.Fatalf("the cap made %d model calls", e.intake.calls())
		}
		if answer.Plan.Round != 2 || answer.Plan.RoundsLeft != 0 || len(answer.Plan.Gaps) != 0 || answer.Plan.Question != nil {
			t.Fatalf("the cap did not return a final plan: %+v", answer.Plan)
		}
		if !strings.Contains(answer.Plan.Issues[0].Body, "A2 [g2]: assumed The docs team owns the page.") ||
			strings.Contains(answer.Plan.Issues[0].Body, "NEEDS CLARIFICATION") {
			t.Fatalf("the remaining recommendation was not accepted: %s", answer.Plan.Issues[0].Body)
		}
		if got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", planArgs()); !got.isError ||
			!strings.Contains(got.text, "daily_plans_reached") || e.intake.calls() != 0 {
			t.Fatalf("the deterministic revision did not spend its daily slot: %s", got.text)
		}
	})

	t.Run("a failed revision never uses the degraded composer", func(t *testing.T) {
		e := setup(t, mcpOn, withIntakeFallback(t, "composer"), actorOn(&actLog{}),
			intakeOption(t, func(_ *fakeIntake, in *Intake) { in.MaxRounds = 3 }))
		base, candidate := revisionPlans(t)
		e.intake.fail(http.StatusServiceUnavailable)
		got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", revisionArgs(base, candidate))
		if !got.isError || !strings.Contains(got.text, "planner_unavailable") || strings.Contains(got.text, intake.TemplateLabel) {
			t.Fatalf("revision fallback = %s", got.text)
		}
		if e.intake.calls() != 1 {
			t.Fatalf("the failed revision made %d model calls", e.intake.calls())
		}
	})
}

// plan_check is the door every consumer re-validates through, so these tests hold it to the plan
// package's own goldens: a plan the broker answered is accepted as it is, and a plan that is not the
// one it answered is refused before anything is filed.

// A revision envelope returns the deterministic candidate and its new hash, without a model call.
// The legacy unmodified-plan shape remains, but neither shape can finish with a live marker.
func TestPlanCheckRevision(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}))
	base, candidate := revisionPlans(t)
	finalCandidate := cloneIntakePlan(t, candidate)
	finalCandidate.Issues[0].Body = strings.Replace(finalCandidate.Issues[0].Body,
		"[NEEDS CLARIFICATION: g2 Who owns the page?]", "The docs team owns the page.", 1) +
		"\nA2 [g2]: Accept the documented owner"
	got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{
		"plan": base, "hash": intake.Hash(base), "candidate": finalCandidate,
	})
	if got.isError {
		t.Fatal(got.text)
	}
	var checked planChecked
	if err := json.Unmarshal(got.structured, &checked); err != nil {
		t.Fatal(err)
	}
	if checked.Plan.Round != 2 || checked.Plan.RoundsLeft != 8 || checked.Plan.Rev != 4 ||
		checked.Hash == intake.Hash(base) || checked.Hash != intake.Hash(checked.Plan) || checked.Plan.Hash != checked.Hash {
		t.Fatalf("the revised answer is not the candidate's new version: %+v", checked)
	}
	if len(checked.Plan.Gaps) != 0 || strings.Contains(checked.Plan.Issues[0].Body, "NEEDS CLARIFICATION") {
		t.Fatalf("a final revision retained a gap: %+v", checked.Plan)
	}

	if got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{
		"plan": base, "hash": intake.Hash(base),
	}); !got.isError || !strings.Contains(got.text, "unresolved_marker") {
		t.Fatalf("the legacy shape accepted a live marker: %s", got.text)
	}

	changedHash := map[string]any{"plan": base, "hash": intake.Hash(base), "candidate": candidate}
	changedHash["hash"] = intake.Hash(planFixture(t, "three"))
	if got := callEngine(t, e, viaRoomctl("dev"), "plan_check", changedHash); !got.isError ||
		!strings.Contains(got.text, "plan_changed") {
		t.Fatalf("base drift = %s", got.text)
	}

	var mixed map[string]any
	raw, err := json.Marshal(candidate)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &mixed); err != nil {
		t.Fatal(err)
	}
	mixed["futureVersionField"] = true
	malformed := map[string]any{"plan": base, "hash": intake.Hash(base), "candidate": mixed}
	if got := callEngine(t, e, viaRoomctl("dev"), "plan_check", malformed); !got.isError ||
		!strings.Contains(got.text, "invalid_arguments") {
		t.Fatalf("mixed-version candidate = %s", got.text)
	}
	if got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{
		"hash": intake.Hash(base), "candidate": candidate,
	}); !got.isError || !strings.Contains(got.text, "invalid_arguments") {
		t.Fatalf("candidate without its base = %s", got.text)
	}
	if got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", map[string]any{
		"text": "revise", "candidate": candidate,
	}); !got.isError || !strings.Contains(got.text, "invalid_arguments") {
		t.Fatalf("incomplete intake revision = %s", got.text)
	}
	if e.intake.calls() != 0 {
		t.Fatalf("plan_check and malformed envelopes made %d model calls", e.intake.calls())
	}
}

// Offline proof 4, first half: a plan changed after the render is refused; an unchanged one is
// accepted and re-validated with the same validator. The refusal is the one metric plan_check writes.
func TestPlanCheckRefusesAChangedPlan(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}))
	shown := planFixture(t, "single")
	hash := intake.Hash(shown)
	if got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{"plan": shown, "hash": hash}); got.isError {
		t.Fatalf("%s", got.text)
	}
	changed := shown
	changed.Issues = slices.Clone(shown.Issues)
	changed.Issues[0].Body = strings.Replace(shown.Issues[0].Body, "## What is wrong", "## What is wrong\n- sneaked in", 1)
	if got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{"plan": changed, "hash": hash}); !got.isError ||
		!strings.Contains(got.text, "plan_changed") {
		t.Fatalf("%s", got.text)
	}
	if body := metricsBody(t, e); !strings.Contains(body, `maku_intake_plan_total{outcome="refused",reason="plan_changed",surface="session"} 1`) {
		t.Fatalf("the refusal is not counted under the closed list's reason: %s", body)
	}
	if e.intake.calls() != 0 {
		t.Fatalf("a plan_check called the model %d times", e.intake.calls())
	}
}

// The answer is the plan that was given, its hash recomputed, and whether this caller may start the
// factory on it: a caller files what it confirmed, not what a second composition produced.
func TestPlanCheckAnswersWithThePlanItWasGiven(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}))
	shown := planFixture(t, "single")
	got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{"plan": shown, "hash": intake.Hash(shown)})
	if got.isError {
		t.Fatalf("%s", got.text)
	}
	var d struct {
		Plan        intake.Plan
		Hash        string
		CanStart    bool
		CanStartWhy string
	}
	if err := json.Unmarshal(got.structured, &d); err != nil {
		t.Fatalf("%v: %s", err, got.structured)
	}
	if d.Hash != intake.Hash(d.Plan) || d.Plan.Hash != d.Hash {
		t.Fatalf("the answer's hash is not the plan's: %+v", d)
	}
	// The start field is issue_draft's: this session names no sessionStart repository, so it is off.
	if d.CanStart || d.CanStartWhy != startNotOffered {
		t.Fatalf("a plan that may not start: %+v", d)
	}
	if !strings.Contains(got.text, "Plan") || !strings.Contains(got.text, d.Hash) {
		t.Fatalf("the text is not the plan's view: %s", got.text)
	}
}

// A plan the redactor refuses is refused here too: the one validator, whichever door. The redactor in
// these tests refuses the word SECRET, so a body carrying it is the second of the two checks.
func TestPlanCheckRunsCheckDraftAndTheRedactor(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}))
	for name, mutate := range map[string]func(*intake.Plan){
		"no acceptance section": func(p *intake.Plan) { p.Issues[0].Body = "## What is wrong\nx" },
		"a secret":              func(p *intake.Plan) { p.Issues[0].Body += "\nSECRET" },
	} {
		p := planFixture(t, "single")
		mutate(&p)
		if got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{"plan": p, "hash": intake.Hash(p)}); !got.isError ||
			!strings.Contains(got.text, "invalid_draft") {
			t.Errorf("%s: %s", name, got.text)
		}
	}
}

// The plan's numbering is the contract's, and plan_check is where a read-back plan is held to it: a
// duplicate, a zero, a gap and a dependency on later work are four ways one issue is filed twice or
// out of order. Each hash here is the plan's own, so only the numbering can refuse it.
func TestPlanCheckRefusesANumberingTheContractDoesNotHave(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}))
	for name, change := range map[string]func(*intake.Plan){
		"a duplicate index":        func(p *intake.Plan) { p.Issues = append(p.Issues, p.Issues[0]) },
		"a zero index":             func(p *intake.Plan) { p.Issues[0].Index = 0 },
		"an index out of sequence": func(p *intake.Plan) { p.Issues[0].Index = 2 },
		"a forward dependency":     func(p *intake.Plan) { p.Issues[0].DependsOn = []int{2} },
	} {
		p := planFixture(t, "single")
		change(&p)
		if got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{"plan": p, "hash": intake.Hash(p)}); !got.isError ||
			!strings.Contains(got.text, "planner_invalid") {
			t.Errorf("%s: %s", name, got.text)
		}
	}
}

// The hash is the plan's, never the caller's word for it: a value that is not one, a hash of another
// plan and a field outside the schema are three argument errors, and none of them is a plan_changed.
func TestPlanCheckRefusesAHashThatIsNotThePlans(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}))
	shown := planFixture(t, "single")
	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"not a sha256": {map[string]any{"plan": shown, "hash": "sha256:nothex"}, "invalid_arguments"},
		"another plan's hash": {
			map[string]any{"plan": shown, "hash": intake.Hash(planFixture(t, "three"))}, "plan_changed"},
		"no hash": {map[string]any{"plan": shown}, "invalid_arguments"},
		"a field outside the schema": {map[string]any{"plan": shown, "hash": intake.Hash(shown),
			"candidates": []string{"Smana/ai-native-ref"}}, "invalid_arguments"},
		"a field inside the plan outside plan/v1": {map[string]any{"hash": intake.Hash(shown),
			"plan": map[string]any{"apiVersion": "plan/v1", "colour": "red"}}, "invalid_arguments"},
	} {
		if got := callEngine(t, e, viaRoomctl("dev"), "plan_check", tc.args); !got.isError || !strings.Contains(got.text, tc.want) {
			t.Errorf("%s: %s", name, got.text)
		}
	}
}

// The candidate set is the plan's own repository and its alternatives, held to the guard's allowlist,
// write and public checks: a repository this broker no longer serves is not re-validated into a
// filing, and an outsider named as an alternative refuses the plan whole without being echoed.
func TestPlanCheckHoldsThePlansRepositoriesToTheGuard(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}))
	for name, tc := range map[string]struct {
		change func(*intake.Plan)
		want   string
	}{
		"a repository the allowlist does not serve": {
			func(p *intake.Plan) { p.Repository = "Smana/somewhere-else" }, "repository_not_allowed"},
		"an outsider alternative": {
			func(p *intake.Plan) {
				p.Alternatives = []intake.Alternative{{Repository: "Smana/private-one", Why: "it fits"}}
			}, "repository_not_in_candidates"},
	} {
		p := planFixture(t, "single")
		tc.change(&p)
		got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{"plan": p, "hash": intake.Hash(p)})
		if !got.isError || !strings.Contains(got.text, tc.want) {
			t.Errorf("%s: %s", name, got.text)
			continue
		}
		for _, named := range []string{"somewhere-else", "private-one"} {
			if strings.Contains(got.text, named) {
				t.Errorf("%s: the refusal names %s: %s", name, named, got.text)
			}
		}
	}
}

// plan_check is a read that costs the requester nothing and asks nobody anything: two checks spend no
// plan — the day's one plan is still there afterwards — and no check reached the model.
func TestPlanCheckSpendsNoPlanAndCallsNoModel(t *testing.T) {
	e := setup(t, mcpOn, withIntakeDaily(t, 1), actorOn(&actLog{}))
	p := planFixture(t, "single")
	for i := range 2 {
		if got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{"plan": p, "hash": intake.Hash(p)}); got.isError {
			t.Fatalf("check %d: %s", i+1, got.text)
		}
	}
	if got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", planArgs()); got.isError {
		t.Fatalf("a check spent the day's plan: %s", got.text)
	}
	if e.intake.calls() != 1 {
		t.Fatalf("the model was called %d times for one plan and two checks", e.intake.calls())
	}
}

// The caller is resolved by the same requester() intake_plan uses: a sponsored plan_check asks GitHub
// about the linked login the plan was made for, never about the App, which has no write access to
// name. A session cannot check a plan on someone else's behalf, which is the same rule.
func TestPlanCheckResolvesTheRequesterAsIntakePlanDoes(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP), withIntake(t, "slack"), actorOn(&actLog{}))
	p := planFixture(t, "single")
	args := func(onBehalfOf string) map[string]any {
		m := map[string]any{"plan": p, "hash": intake.Hash(p)}
		if onBehalfOf != "" {
			m["on_behalf_of"] = onBehalfOf
		}
		return m
	}
	// u2 writes the repository and is linked; the App resolves no login of its own, so an answer that
	// holds is the link being read.
	got := callEngine(t, e, bearer("slack-app"), "plan_check", args("slack:T01ABC/U02DEF"))
	if got.isError {
		t.Fatalf("%s", got.text)
	}
	var d struct {
		CanStart    bool
		CanStartWhy string
	}
	_ = json.Unmarshal(got.structured, &d)
	if d.CanStart || d.CanStartWhy != startSponsored {
		t.Fatalf("a sponsored plan_check offered a start: %+v", d)
	}
	for name, tc := range map[string]struct {
		h    http.Header
		args map[string]any
		want string
	}{
		"an unlinked user":       {bearer("slack-app"), args("slack:T01ABC/U09XYZ"), "not_linked"},
		"no linked user named":   {bearer("slack-app"), args(""), "invalid_arguments"},
		"a session for a person": {viaRoomctl("dev"), args("slack:T01ABC/U02DEF"), "invalid_arguments"},
	} {
		if got := callEngine(t, e, tc.h, "plan_check", tc.args); !got.isError || !strings.Contains(got.text, tc.want) {
			t.Errorf("%s: %s", name, got.text)
		}
	}
	if e.intake.calls() != 0 {
		t.Fatalf("plan_check called the model %d times", e.intake.calls())
	}
}

// A broker with no redactor wired refuses rather than accepting a plan nobody scanned: checkDraft's
// own fail-closed rule, which is what makes every other test in this block wire an actor.
func TestPlanCheckWithoutARedactorRefuses(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"))
	p := planFixture(t, "single")
	got := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{"plan": p, "hash": intake.Hash(p)})
	if !got.isError || !strings.Contains(got.text, "unavailable") {
		t.Fatalf("%s", got.text)
	}
}

// #456, live on gcp-0: a vague request and a model that answers with one invented issue, no gaps and
// evidence it never checked. The broker adds the gaps itself, ranked, with markers in the issue, and
// labels the evidence as the model's claim, so the harness has a question to ask and nothing to file.
func TestIntakePlanVagueRequestGetsTheFloor(t *testing.T) {
	e := setup(t, mcpOn, withIntake(t, "session"))
	draft := `{"repository":"smana/ai-native-ref","evidence":[{"kind":"path","text":"README.md lacks clear status"},` +
		`{"kind":"path","text":"FACTORY_STATUS.md is missing"}],"gaps":[],` +
		`"issues":[{"title":"factory: status is unclear","body":"## What is wrong\nPeople cannot tell what is going on.\n` +
		`## What it should be\nClearer status.\n## Acceptance check\nIt is better.","class":"docs-links"}]}`
	content, _ := json.Marshal(draft)
	e.intake.replyWith([]byte(`{"model":"mistral-medium-2604","choices":[{"message":{"content":` + string(content) + `}}],` +
		`"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", map[string]any{
		"text": "the factory should be better at telling people what's going on"})
	if got.isError {
		t.Fatalf("%s", got.text)
	}
	var d struct{ Plan intake.Plan }
	_ = json.Unmarshal([]byte(got.structured), &d)
	if len(d.Plan.Gaps) != 3 || d.Plan.Question == nil || d.Plan.Gaps[0].Section != "scope" {
		t.Fatalf("gaps: %+v", d.Plan.Gaps)
	}
	if d.Plan.Hash != intake.Hash(d.Plan) || strings.Count(d.Plan.Issues[0].Body, "[NEEDS CLARIFICATION: g") != 3 {
		t.Fatalf("%+v", d.Plan)
	}
	for _, ev := range d.Plan.RepositoryEvidence {
		if ev.Kind != intake.ModelClaim {
			t.Errorf("evidence kind %q, want model_claim", ev.Kind)
		}
	}
	if d.Plan.Planner.Model != "tier-frontier" || d.Plan.Planner.ServedModel != "mistral-medium-2604" {
		t.Fatalf("%+v", d.Plan.Planner)
	}
}

// #469: a request that names a repository outside this surface's candidates is refused before any
// model call, on both surfaces, and never planned for a different repository.
func TestIntakePlanRefusesANamedRepositoryNotServedHere(t *testing.T) {
	withAllow := intakeOption(t, func(_ *fakeIntake, in *Intake) {
		in.Allow = map[string]bool{"Smana/ai-native-ref": true, "Smana/runlore": true, "Smana/runlore-kb": true}
	})
	for _, tc := range []struct {
		name    string
		sponsor bool
		args    map[string]any
		refused bool
	}{
		{"session, the live case", false, map[string]any{"text": "let's add mistral support to runlore"}, true},
		{"session, owner/name", false, map[string]any{"text": "add mistral to Smana/runlore"}, true},
		{"session, a re-plan reply in the context", false, map[string]any{"text": "the docs are wrong", "context": "Reply 1: you're wrong I specifically asked runlore"}, true},
		{"slack, the live case", true, map[string]any{"text": "let's add mistral support to runlore", "on_behalf_of": "slack:T01ABC/U02DEF",
			"candidates": []string{"Smana/cloud-native-ref", "Smana/ai-native-ref"}}, true},
		{"slack, a named candidate is planned", true, map[string]any{"text": "the ai-native-ref install guide is wrong", "on_behalf_of": "slack:T01ABC/U02DEF",
			"candidates": []string{"Smana/ai-native-ref"}}, false},
		{"session, nothing named", false, planArgs(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := []option{mcpOn, withIntake(t, "session"), withAllow}
			who := viaRoomctl("dev")
			if tc.sponsor {
				opts = []option{mcpOn, withSponsored(sponsoredP), withIntake(t, "slack"), withAllow}
				who = bearer("slack-app")
			}
			e := setup(t, opts...)
			got := callEngine(t, e, who, "intake_plan", tc.args)
			if tc.refused {
				// runlore is in the allowlist, so it is served, only not from these candidates: the
				// refusal says so and how to get there, never that an operator must add it.
				if !got.isError || !strings.Contains(got.text, "repository_served_elsewhere") ||
					!strings.Contains(got.text, "runlore is served, but not from here") || !strings.Contains(got.text, "ai-native-ref") ||
					!strings.Contains(got.text, "hand it off from that repository, or name it as the target") {
					t.Fatalf("%s", got.text)
				}
				if e.intake.calls() != 0 {
					t.Fatalf("a refused request called the model %d times", e.intake.calls())
				}
				return
			}
			if got.isError {
				t.Fatalf("%s", got.text)
			}
		})
	}
}

// v5 P0-T1: when InternalModel is configured, private repositories (and mixed candidate sets that
// include a private repository) route exclusively through InternalModel, never the public Model;
// public-only requests keep using the public Model; multi-repository coordination stays public-only.
func TestIntakePlanPrivateRoutesExclusivelyToInternalModel(t *testing.T) {
	privDraft := `{"repository":"smana/private-app","evidence":[{"kind":"path","text":"cmd/api/main.go"}],` +
		`"issues":[{"title":"api: fix auth header","body":"## What is wrong\nThe header check in cmd/api/main.go drops tokens.\n` +
		`## What it should be\nThe header check MUST accept valid bearer tokens.\n## Acceptance check\nOn GET /v1/health with a valid bearer token, the handler MUST return 200.","class":"docs-links"}]}`
	privContent, err := json.Marshal(privDraft)
	if err != nil {
		t.Fatal(err)
	}
	privReply := []byte(`{"id":"chatcmpl-priv","object":"chat.completion","created":1762347600,"model":"internal-frontier",` +
		`"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":` + string(privContent) + `}}],` +
		`"usage":{"prompt_tokens":90,"completion_tokens":210,"total_tokens":300}}`)

	internalFake := newFakeIntake(t, "session", time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
	internalFake.reply = privReply
	t.Cleanup(internalFake.server.Close)

	withPrivateWrite := option(func(s *Server, _ *fanout.Hub, _ *hubView) {
		w := world(nil)
		w.set(func() {
			w.writes = map[string][]string{
				"smana/ai-native-ref": {"dev", "own", "u2", "u3"},
				"smana/private-app":   {"dev", "own", "u2", "u3"},
			}
		})
		w.gate(s)
	})
	withPrivateInternal := intakeOption(t, func(_ *fakeIntake, in *Intake) {
		in.Allow = map[string]bool{"Smana/ai-native-ref": true, "Smana/private-app": true}
		in.Public = publicRepos{"smana/ai-native-ref": true, "smana/private-app": false}
		in.InternalModel = &intake.Model{
			URL:        internalFake.server.URL,
			APIKeyFile: internalFake.keyPath,
			Alias:      "tier-frontier",
			HC:         internalFake.server.Client(),
			Deadline:   5 * time.Second,
		}
	})

	t.Run("session private repository uses internal model only", func(t *testing.T) {
		internalFake.mu.Lock()
		internalFake.n = 0
		internalFake.mu.Unlock()
		e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withPrivateInternal, withPrivateWrite)
		got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", map[string]any{
			"text":       "fix the auth header in cmd/api/main.go",
			"repository": "Smana/private-app",
		})
		if got.isError {
			t.Fatalf("private plan refused: %s", got.text)
		}
		if e.intake.calls() != 0 {
			t.Fatalf("public model received %d calls for a private repo, want 0", e.intake.calls())
		}
		if internalFake.calls() != 1 {
			t.Fatalf("internal model received %d calls, want 1", internalFake.calls())
		}
		var out planAnswer
		if err := json.Unmarshal(got.structured, &out); err != nil {
			t.Fatal(err)
		}
		if out.Plan.Repository != "smana/private-app" {
			t.Fatalf("plan repository = %q, want smana/private-app", out.Plan.Repository)
		}
		if !strings.Contains(e.intake.logs.String(), `"dataClass":"internal"`) {
			t.Errorf("audit log missing dataClass=internal: %s", e.intake.logs.String())
		}
		// plan_check accepts the private plan when InternalModel is wired.
		chk := callEngine(t, e, viaRoomctl("dev"), "plan_check", map[string]any{"plan": out.Plan, "hash": out.Hash})
		if chk.isError {
			t.Fatalf("plan_check refused private plan: %s", chk.text)
		}
	})

	t.Run("slack sponsored private repository uses internal model only", func(t *testing.T) {
		internalFake.mu.Lock()
		internalFake.n = 0
		internalFake.mu.Unlock()
		e := setup(t, mcpOn, withSponsored(sponsoredP), withIntake(t, "slack"), withPrivateInternal, withPrivateWrite)
		got := callEngine(t, e, bearer("slack-app"), "intake_plan", map[string]any{
			"text":         "fix the auth header in cmd/api/main.go",
			"repository":   "Smana/private-app",
			"on_behalf_of": "slack:T01ABC/U02DEF",
		})
		if got.isError {
			t.Fatalf("slack private plan refused: %s", got.text)
		}
		if e.intake.calls() != 0 || internalFake.calls() != 1 {
			t.Fatalf("public=%d internal=%d, want 0 and 1", e.intake.calls(), internalFake.calls())
		}
	})

	t.Run("mixed candidates route to internal model so no private text reaches public", func(t *testing.T) {
		internalFake.mu.Lock()
		internalFake.n = 0
		internalFake.mu.Unlock()
		e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withPrivateInternal, withPrivateWrite)
		got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", map[string]any{
			"text": "fix the auth header bug",
		})
		if got.isError {
			t.Fatalf("mixed plan refused: %s", got.text)
		}
		if e.intake.calls() != 0 || internalFake.calls() != 1 {
			t.Fatalf("mixed candidates: public=%d internal=%d, want 0 and 1", e.intake.calls(), internalFake.calls())
		}
	})

	t.Run("public repository still routes to public model", func(t *testing.T) {
		internalFake.mu.Lock()
		internalFake.n = 0
		internalFake.mu.Unlock()
		e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withPrivateInternal, withPrivateWrite)
		got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", map[string]any{
			"text":       "the install link in the README 404s",
			"repository": "Smana/ai-native-ref",
		})
		if got.isError {
			t.Fatalf("public plan refused: %s", got.text)
		}
		if e.intake.calls() != 1 || internalFake.calls() != 0 {
			t.Fatalf("public repo: public=%d internal=%d, want 1 and 0", e.intake.calls(), internalFake.calls())
		}
		if !strings.Contains(e.intake.logs.String(), `"dataClass":"public"`) {
			t.Errorf("audit log missing dataClass=public: %s", e.intake.logs.String())
		}
	})

	t.Run("without InternalModel a private repository is refused with zero model calls", func(t *testing.T) {
		e := setup(t, mcpOn, withIntake(t, "session"), intakeOption(t, func(_ *fakeIntake, in *Intake) {
			in.Allow = map[string]bool{"Smana/private-app": true}
			in.Public = publicRepos{"smana/private-app": false}
		}), withPrivateWrite)
		got := callEngine(t, e, viaRoomctl("dev"), "intake_plan", map[string]any{
			"text":       "fix the auth header",
			"repository": "Smana/private-app",
		})
		if !got.isError || !strings.Contains(got.text, intake.ReasonPrivateRepository) {
			t.Fatalf("expected %s, got: %s", intake.ReasonPrivateRepository, got.text)
		}
		if e.intake.calls() != 0 {
			t.Fatalf("refused private repo made %d model calls", e.intake.calls())
		}
	})

	t.Run("multi-repository coordination remains public-only even with InternalModel", func(t *testing.T) {
		internalFake.mu.Lock()
		internalFake.n = 0
		internalFake.mu.Unlock()
		e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withPrivateInternal, withPrivateWrite)
		_, _, _, ref := e.srv.requesterClassified(t.Context(), human("dev"), intakeArgs{Repository: "Smana/private-app"}, true)
		if ref == nil || ref.Reason != intake.ReasonPrivateRepository {
			t.Fatalf("coordination publicOnly guard = %+v, want %s", ref, intake.ReasonPrivateRepository)
		}
	})
}
