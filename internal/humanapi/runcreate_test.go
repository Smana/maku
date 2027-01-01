// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

// fakeTaskFactory answers CreateTask as the factory would, and keeps every request.
type fakeTaskFactory struct {
	mu     sync.Mutex
	answer runrequest.TaskResult
	err    error
	got    []runrequest.TaskRequest
}

func (f *fakeTaskFactory) CreateTask(_ context.Context, r runrequest.TaskRequest) (runrequest.TaskResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, r)
	return f.answer, f.err
}

func withTaskFactory(f TaskCreator) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) { s.Tasks = f }
}

// setTaskPhase appends the factory's task_state with phase, as the factory narrates one.
func setTaskPhase(e env, phase string) {
	e.log.mu.Lock()
	defer e.log.mu.Unlock()
	e.log.evs = append(e.log.evs, logEvent(int64(len(e.log.evs)+1), envelope.StateChanged,
		envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}, envelope.TaskStatePayload(envelope.TaskFacts{Phase: phase})))
}

// getTask is tasks/get's answer for id, as h, and the JSON-RPC error's code (0 on success).
func getTask(t *testing.T, e env, h http.Header, id string) (taskView, int) {
	t.Helper()
	_, out := rpc(t, e, h, "tasks/get", map[string]any{"taskId": id})
	var v taskView
	b, _ := json.Marshal(out["result"])
	_ = json.Unmarshal(b, &v)
	return v, rpcCode(out)
}

// startRunTask calls run_create as a task and returns the CreateTaskResult's task.
func startRunTask(t *testing.T, e env, h http.Header, args map[string]any) taskView {
	t.Helper()
	_, out := rpc(t, e, h, "tools/call", map[string]any{"name": "run_create", "arguments": args, "task": map[string]any{"ttl": 86400000}})
	var res struct{ Task taskView }
	b, _ := json.Marshal(out["result"])
	if json.Unmarshal(b, &res) != nil || res.Task.TaskID == "" {
		t.Fatalf("not a task: %v", out)
	}
	return res.Task
}

const runDraft = "## What is wrong\nx\n## What it should be\ny\n## Acceptance check\nz"

// F4, F5, R14: run_create is refused without max_cost and with a secret in its draft, before the
// factory is asked; with both right, the answer is a task whose status follows the room's coarse
// state, bound to its caller.
func TestRunCreate(t *testing.T) {
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
	ci := authn.Principal{Kind: envelope.ActorSystem, ID: "system:ci", Sponsored: true, AccessToken: "u", Expiry: sponsoredP.Expiry}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP, ci), withTaskFactory(f), sponsoredRooms(t, world(nil)))
	h := bearer("slack-app")
	if got := call(t, e, h, "run_create", map[string]any{"repo": "Smana/ai-native-ref", "text": "x", "dataClass": "public"}); !got.isError ||
		!strings.Contains(got.text, "max_cost") {
		t.Fatalf("no max_cost: %+v", got)
	}
	if got := call(t, e, h, "run_create", map[string]any{"repo": "Smana/ai-native-ref", "title": "docs(x): y",
		"text": runDraft + "\ntoken SECRET", "dataClass": "public", "max_cost": 2}); !got.isError || !strings.Contains(got.text, "looks like a secret") {
		t.Fatalf("a secret in a titled draft: %+v", got)
	}
	if len(f.got) != 0 {
		t.Fatal("asked the factory")
	}
	task := startRunTask(t, e, h, map[string]any{"repo": "Smana/ai-native-ref", "title": "docs(x): y", "text": runDraft,
		"dataClass": "public", "max_cost": 2, "on_behalf_of": "slack:T01ABC/U02DEF"})
	if !strings.HasPrefix(task.TaskID, "run.") || task.Status != "working" {
		t.Fatalf("%+v", task)
	}
	if got := f.got[0]; got.AccessToken != "t" || got.MaxCostUSD != 2 || got.OnBehalfOf != "slack:T01ABC/U02DEF" ||
		!strings.HasPrefix(got.IdempotencyKey, "system:slack-app:") {
		t.Fatalf("%+v", got)
	}
	for _, c := range []struct{ phase, want string }{
		{"AwaitingHuman", "input_required"}, {"Done", "completed"}, {"Rejected", "failed"}, {"Stopped", "cancelled"},
	} {
		setTaskPhase(e, c.phase)
		if got, _ := getTask(t, e, h, task.TaskID); got.Status != c.want {
			t.Errorf("%s: %s, want %s", c.phase, got.Status, c.want)
		}
	}
	setTaskPhase(e, "AwaitingHuman")
	if got, _ := getTask(t, e, h, task.TaskID); !strings.Contains(got.StatusMessage, "/r/"+roomID) {
		t.Fatalf("a wait names the room page, never a command: %q", got.StatusMessage)
	}
	if _, code := getTask(t, e, bearer("ci"), task.TaskID); code != -32602 {
		t.Fatalf("another principal's task: %d", code)
	}
}

// C19: the room exists once triage makes it; until then, and for two minutes, the task is working.
func TestRunTaskBeforeItsRoom(t *testing.T) {
	base := time.Now()
	var later atomic.Int64 // nanoseconds past base: the handler reads the clock on its own goroutine
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomB, Room: roomB}}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f),
		func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.Rooms = roomClient(t)
			s.Now = func() time.Time { return base.Add(time.Duration(later.Load())) }
		})
	task := startRunTask(t, e, bearer("slack-app"), map[string]any{"repo": "Smana/ai-native-ref", "text": "x", "dataClass": "public", "max_cost": 1})
	if task.Status != "working" || !strings.Contains(task.StatusMessage, "not created yet") {
		t.Fatalf("%+v", task)
	}
	later.Store(int64(3 * time.Minute))
	if got, _ := getTask(t, e, bearer("slack-app"), task.TaskID); got.Status != "failed" {
		t.Fatalf("past the grace: %+v", got)
	}
}

// The factory's refusal code reaches the caller unchanged; a human never sees run_create; a long
// idempotency_key and a non-task call are refused.
func TestRunCreateRefusalsAndGate(t *testing.T) {
	f := &fakeTaskFactory{err: runrequest.ErrRefused{Status: 403, Reason: "not_linked"}}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f), sponsoredRooms(t, world(nil)))
	args := map[string]any{"repo": "Smana/ai-native-ref", "text": "x", "dataClass": "public", "max_cost": 1}
	if got := call(t, e, bearer("slack-app"), "run_create", args); !got.isError || !strings.Contains(got.text, "not_linked") {
		t.Fatalf("%+v", got)
	}
	_, out := rpc(t, e, bearer("slack-app"), "tools/call", map[string]any{"name": "run_create", "arguments": args, "task": map[string]any{}})
	if !strings.Contains(strings.ToLower(jsonOf(out)), "not_linked") {
		t.Fatalf("as a task: %v", out)
	}
	long := map[string]any{"repo": "Smana/ai-native-ref", "text": "x", "dataClass": "public", "max_cost": 1,
		"idempotency_key": strings.Repeat("k", 129)}
	if got := call(t, e, bearer("slack-app"), "run_create", long); !got.isError {
		t.Fatalf("a 129-char key: %+v", got)
	}
	_, hout := rpc(t, e, viaRoomctl("dev"), "tools/call", map[string]any{"name": "run_create", "arguments": args})
	if rpcCode(hout) != -32602 || !strings.Contains(jsonOf(hout), "unknown tool: run_create") {
		t.Fatalf("a human: %v", hout)
	}
	if strings.Contains(toolNames(t, e, viaRoomctl("dev")), "run_create") {
		t.Fatal("a human lists run_create")
	}
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

// M3: the advertised schema is enforced by the server: a bad ref or on_behalf_of never reaches the factory.
func TestRunCreateChecksRefAndSponsor(t *testing.T) {
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f), sponsoredRooms(t, world(nil)))
	base := func(k, v string) map[string]any {
		return map[string]any{"repo": "Smana/ai-native-ref", "text": "x", "dataClass": "public", "max_cost": 1, k: v}
	}
	for k, vs := range map[string][]string{
		"ref":          {"-x", "a b", "a..b", "a\nb", strings.Repeat("a", 257), "x;rm"},
		"on_behalf_of": {"slack:T01ABC", "U02DEF", "slack:t01abc/u02def", "slack:T01ABC/U02DEF\nx"},
	} {
		for _, v := range vs {
			if got := call(t, e, bearer("slack-app"), "run_create", base(k, v)); !got.isError {
				t.Errorf("%s=%q: %+v", k, v, got)
			}
		}
	}
	if len(f.got) != 0 {
		t.Fatal("asked the factory")
	}
	if got := call(t, e, bearer("slack-app"), "run_create", base("ref", "refs/heads/main")); got.isError {
		t.Fatalf("a good ref: %+v", got)
	}
}

// M5: redaction of untitled text, fail closed, and the task ids' bindings.
func TestRunCreateUntitledAndIDs(t *testing.T) {
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}
	args := map[string]any{"repo": "Smana/ai-native-ref", "text": "token SECRET", "dataClass": "public", "max_cost": 1}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f), sponsoredRooms(t, world(nil)))
	if got := call(t, e, bearer("slack-app"), "run_create", args); !got.isError || !strings.Contains(got.text, "looks like a secret") {
		t.Fatalf("untitled secret: %+v", got)
	}
	nored := setup(t, mcpOn, withSponsored(sponsoredP), withTaskFactory(f), sponsoredRooms(t, world(nil)))
	args["text"] = "fine"
	if got := call(t, nored, bearer("slack-app"), "run_create", args); !got.isError || !strings.Contains(got.text, "unavailable") {
		t.Fatalf("no redactor: %+v", got)
	}
	if len(f.got) != 0 {
		t.Fatal("asked the factory")
	}
	// A principal with no token gets unavailable, never a forwarded empty bearer.
	notoken := sponsoredP
	notoken.AccessToken = ""
	inner := &fakeTaskFactory{}
	et := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(notoken), withTaskFactory(tokenCheck{inner}), sponsoredRooms(t, world(nil)))
	if got := call(t, et, bearer("slack-app"), "run_create", args); !got.isError || !strings.Contains(got.text, "unavailable") {
		t.Fatalf("no access token: %+v", got)
	}
	// Task ids: a run. id is a sponsored principal's only; the prefixes never cross.
	ok := startRunTask(t, e, bearer("slack-app"), map[string]any{"repo": "Smana/ai-native-ref", "text": "fine", "dataClass": "public", "max_cost": 1})
	payload := strings.TrimPrefix(ok.TaskID, "run.")
	human := runTask{V: 1, By: "human:dev", Room: roomID, Created: time.Now().UnixMilli(), TTL: time.Hour.Milliseconds()}
	for _, id := range []string{human.id(), "tail." + payload, "run." + strings.TrimPrefix(
		tailTask{V: 1, By: "system:slack-app", Room: roomID, Created: time.Now().UnixMilli(), TTL: time.Minute.Milliseconds()}.id(), "tail.")} {
		if _, code := getTask(t, e, bearer("slack-app"), id); code != -32602 {
			t.Errorf("%.20s: %d", id, code)
		}
	}
	if _, code := getTask(t, e, viaRoomctl("dev"), ok.TaskID); code != -32602 {
		t.Fatalf("a human with a run id: %d", code)
	}
}

// tokenCheck refuses as runrequest.Factory does without a token.
type tokenCheck struct{ f *fakeTaskFactory }

func (c tokenCheck) CreateTask(ctx context.Context, r runrequest.TaskRequest) (runrequest.TaskResult, error) {
	if r.AccessToken == "" {
		return runrequest.TaskResult{}, runrequest.ErrForbidden
	}
	return c.f.CreateTask(ctx, r)
}

// CD19, CD27: the plan is the promise, and the four fields the App still sends are checked against it
// before the factory is asked. Any disagreement between the call and the plan it carries files nothing,
// and a call that agrees is filed as the plan's own issue.
func TestRunCreateHoldsTheTaskToItsPlan(t *testing.T) {
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withIntake(t, "slack"), withTaskFactory(f))
	plan := planFixture(t, "slack-one-issue") // one issue, $1.50 from the channel
	ok := map[string]any{"repo": plan.Repository, "title": plan.Issues[0].Title, "text": plan.Issues[0].Body,
		"dataClass": "public", "max_cost": 1.5, "on_behalf_of": "slack:T01ABC/U02DEF",
		"plan": plan, "plan_hash": intake.Hash(plan)}
	if got := call(t, e, bearer("slack-app"), "run_create", ok); got.isError {
		t.Fatalf("%s", got.text)
	}
	// What was filed is the plan's own issue: a call that agrees adds nothing to it.
	if len(f.got) != 1 {
		t.Fatalf("asked the factory %d times", len(f.got))
	}
	if got := f.got[0]; got.Repository != plan.Repository || got.Title != plan.Issues[0].Title ||
		got.Text != plan.Issues[0].Body || got.MaxCostUSD != plan.Budget.CeilingUSD || got.Class != plan.Issues[0].Class || got.Suggested != "" {
		t.Fatalf("%+v", got)
	}
	// A chat files a plan in one repository, a few issues at a time: a project starts from Maku's page.
	project := func(change func(*intake.Plan)) func(map[string]any) {
		return func(m map[string]any) {
			p := plan
			p.Issues = slices.Clone(plan.Issues)
			change(&p)
			m["plan"], m["plan_hash"] = p, intake.Hash(p)
		}
	}
	const elsewhere = "invalid_arguments: a plan over several repositories, one that makes a project"
	for _, c := range []struct {
		name   string
		mutate func(map[string]any)
		want   string
	}{
		{"an issue of another repository", project(func(p *intake.Plan) { p.Issues[0].Repository = "smana/web" }), elsewhere},
		{"a plan that makes a project", project(func(p *intake.Plan) { p.NewProject = intake.NewProject{Title: "a", Body: "b"} }), elsewhere},
		{"six issues", project(func(p *intake.Plan) { p.Issues = slices.Repeat(p.Issues, 6) }), elsewhere},
		{"a hash that moved", func(m map[string]any) { m["plan_hash"] = "sha256:" + strings.Repeat("0", 64) }, "plan_changed"},
		{"another repository", func(m map[string]any) { m["repo"] = "Smana/cloud-native-ref" }, "plan_changed"},
		{"a body changed", func(m map[string]any) { m["text"] = plan.Issues[0].Body + "\nand more" }, "plan_changed"},
		{"a title changed", func(m map[string]any) { m["title"] = "docs: another title" }, "plan_changed"},
		{"a ceiling above it", func(m map[string]any) { m["max_cost"] = 9.0 }, "invalid_arguments"},
		{"more than one issue", func(m map[string]any) { m["plan"] = planFixture(t, "three") }, "plan_changed"},
		{"no hash with the plan", func(m map[string]any) { delete(m, "plan_hash") }, "invalid_arguments"},
		{"a hash that is not one", func(m map[string]any) { m["plan_hash"] = "deadbeef" }, "invalid_arguments"},
	} {
		args := maps.Clone(ok)
		c.mutate(args)
		if got := call(t, e, bearer("slack-app"), "run_create", args); !got.isError || !strings.Contains(got.text, c.want) {
			t.Errorf("%s: %s", c.name, got.text)
		}
	}
	// One filing, from the agreeing call alone: every disagreement above stopped before the factory.
	if len(f.got) != 1 {
		t.Fatalf("asked the factory %d times", len(f.got))
	}
}

// CD3, CD5: the plan is re-validated through the same checks plan_check runs — the requester its guard
// resolves, the allowlist, the class table — so a plan this broker cannot hold is refused here rather
// than filed and left to the factory to refuse.
func TestRunCreateRevalidatesThePlanThroughItsGuard(t *testing.T) {
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withIntake(t, "slack"), withTaskFactory(f))
	plan := planFixture(t, "slack-one-issue")
	ok := map[string]any{"repo": plan.Repository, "title": plan.Issues[0].Title, "text": plan.Issues[0].Body,
		"dataClass": "public", "max_cost": 1.5, "on_behalf_of": "slack:T01ABC/U02DEF",
		"plan": plan, "plan_hash": intake.Hash(plan)}
	// A repository the allowlist does not serve, carried by a plan whose hash and fields all agree:
	// the hash proves the plan is the one the broker made, and the guard is what says this requester
	// may not file into it.
	other := plan
	other.Repository = "Smana/cloud-native-ref"
	away := maps.Clone(ok)
	away["repo"], away["plan"], away["plan_hash"] = other.Repository, other, intake.Hash(other)
	if got := call(t, e, bearer("slack-app"), "run_create", away); !got.isError || !strings.Contains(got.text, "repository_not_allowed") {
		t.Fatalf("a repository the allowlist does not serve: %s", got.text)
	}
	// A plan is re-validated for the Slack user it was planned for: one the link table does not know
	// names no requester, so nothing about it can be checked.
	unlinked := maps.Clone(ok)
	unlinked["on_behalf_of"] = "slack:T09ZZZ/U09ZZZ"
	if got := call(t, e, bearer("slack-app"), "run_create", unlinked); !got.isError || !strings.Contains(got.text, "not_linked") {
		t.Fatalf("an unlinked user: %s", got.text)
	}
	// The plan is decoded as strictly as plan_check decodes it: a field plan/v1 does not carry is not
	// an object this broker answered with, and nothing guesses at what it was for.
	var loose map[string]any
	b, _ := json.Marshal(plan)
	if err := json.Unmarshal(b, &loose); err != nil {
		t.Fatal(err)
	}
	loose["approvedBy"] = "someone"
	strict := maps.Clone(ok)
	strict["plan"] = loose
	if got := call(t, e, bearer("slack-app"), "run_create", strict); !got.isError || !strings.Contains(got.text, "invalid_arguments") {
		t.Fatalf("a plan with a field of its own: %s", got.text)
	}
	if len(f.got) != 0 {
		t.Fatalf("asked the factory: %+v", f.got)
	}
	// A broker whose planner is off made no plan, so it cannot re-validate one: the call is refused
	// rather than filed on a plan nothing checked. Its switch-off route carries no plan at all.
	off := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f))
	if got := call(t, off, bearer("slack-app"), "run_create", ok); !got.isError || !strings.Contains(got.text, "planner_unavailable") {
		t.Fatalf("a broker with no planner: %s", got.text)
	}
	if len(f.got) != 0 {
		t.Fatalf("asked the factory: %+v", f.got)
	}
}

// A hash with no plan names nothing to check, and the tool files nothing on half a pair: the plan is
// the promise, so the call that carries its hash carries the plan. A call carrying neither is the tool
// it always was — an App that has not been updated sends neither field and keeps working.
func TestRunCreateRefusesHalfAPlanPair(t *testing.T) {
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withIntake(t, "slack"), withTaskFactory(f))
	plan := planFixture(t, "slack-one-issue")
	fields := map[string]any{"repo": plan.Repository, "title": plan.Issues[0].Title, "text": plan.Issues[0].Body,
		"dataClass": "public", "max_cost": 1.5, "on_behalf_of": "slack:T01ABC/U02DEF"}
	// Half the pair: a hash with no plan. It is refused, and refused as the arguments' error rather
	// than as a plan's — there is no plan to say anything about.
	half := maps.Clone(fields)
	half["plan_hash"] = intake.Hash(plan)
	if got := call(t, e, bearer("slack-app"), "run_create", half); !got.isError || !strings.Contains(got.text, "invalid_arguments") {
		t.Fatalf("a hash with no plan: %s", got.text)
	}
	if len(f.got) != 0 {
		t.Fatalf("a hash with no plan filed: %+v", f.got)
	}
	// Neither field: today's call, filed as it always was.
	if got := call(t, e, bearer("slack-app"), "run_create", fields); got.isError {
		t.Fatalf("a call with no plan and no hash: %s", got.text)
	}
	if len(f.got) != 1 || f.got[0].Repository != plan.Repository {
		t.Fatalf("%+v", f.got)
	}
}

// A call carrying no plan is the tool it always was: an older App keeps working, and the broker keeps
// no opinion it cannot check.
func TestRunCreateWithoutAPlanIsUnchanged(t *testing.T) {
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withIntake(t, "slack"), withTaskFactory(f))
	got := call(t, e, bearer("slack-app"), "run_create", map[string]any{"repo": "Smana/ai-native-ref", "title": "docs(x): y",
		"text": runDraft, "dataClass": "public", "max_cost": 2, "on_behalf_of": "slack:T01ABC/U02DEF"})
	if got.isError {
		t.Fatalf("%s", got.text)
	}
	if len(f.got) != 1 || f.got[0].Title != "docs(x): y" {
		t.Fatalf("%+v", f.got)
	}
}

// run_create's answer names the sponsor the factory chose, so the Slack App can say who files.
func TestRunCreateNamesTheSponsor(t *testing.T) {
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42, Sponsor: "smana"}}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f), sponsoredRooms(t, world(nil)))
	got := call(t, e, bearer("slack-app"), "run_create", map[string]any{"repo": "Smana/ai-native-ref", "title": "docs(x): y",
		"text": runDraft, "dataClass": "public", "max_cost": 2, "on_behalf_of": "slack:T01ABC/U02DEF"})
	if got.isError || !strings.Contains(string(got.structured), `"sponsor":"smana"`) {
		t.Fatalf("%+v", got)
	}
}

// The live case on gcp-0: the planner lowercases the repository, the Slack App files into the channel's
// spelling. The call is about the plan's task, so the two compare case-insensitively (the hash still
// covers the plan's own form), and the factory is asked with the call's spelling.
func TestRunCreateRepositoryCase(t *testing.T) {
	for name, tc := range map[string]struct {
		repo   string
		filed  bool
		reason string
	}{
		"the channel's spelling":       {"Smana/ai-native-ref", true, ""},
		"the planner's lowercase form": {"smana/ai-native-ref", true, ""},
		"another repository":           {"Smana/cloud-native-ref", false, "plan_changed"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
			e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withIntake(t, "slack"), withTaskFactory(f))
			plan := planFixture(t, "slack-one-issue")
			plan.Repository = "smana/ai-native-ref"
			args := map[string]any{"repo": tc.repo, "title": plan.Issues[0].Title, "text": plan.Issues[0].Body,
				"dataClass": "public", "max_cost": 1.5, "on_behalf_of": "slack:T01ABC/U02DEF",
				"plan": plan, "plan_hash": intake.Hash(plan)}
			got := call(t, e, bearer("slack-app"), "run_create", args)
			if !tc.filed {
				if !got.isError || !strings.Contains(got.text, tc.reason) || len(f.got) != 0 {
					t.Fatalf("want %s, got %s (%d asks)", tc.reason, got.text, len(f.got))
				}
				return
			}
			if got.isError || len(f.got) != 1 || f.got[0].Repository != tc.repo {
				t.Fatalf("%s; the factory was asked %+v", got.text, f.got)
			}
		})
	}
}

// P7, review B2: a planned task carries the plan's class, bound by its hash, and the suggested
// workflow only as the catalogue re-derives it: an offered one is kept, one the catalogue does not
// offer or one on the config fallback is never stored.
func TestRunCreateClassBoundByPlan(t *testing.T) {
	for name, c := range map[string]struct {
		catalogue bool
		profile   string
		want      string
	}{
		"offered":             {true, "links-solo", "links-solo"},
		"not offered":         {true, "review-floor", ""},
		"the config fallback": {false, "links-solo", ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
			opts := []option{mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withIntake(t, "slack"), withTaskFactory(f)}
			if c.catalogue {
				opts = append(opts, withCatalogue(&fakeFactoryCatalogue{}))
			}
			e := setup(t, opts...)
			plan := planFixture(t, "slack-one-issue")
			plan.Issues[0].Suggestion = &intake.Suggestion{Profile: c.profile, Merge: intake.MergeShown{Outcome: "auto"}}
			args := map[string]any{"repo": plan.Repository, "title": plan.Issues[0].Title, "text": plan.Issues[0].Body,
				"dataClass": "public", "max_cost": 1.5, "on_behalf_of": "slack:T01ABC/U02DEF", "plan": plan, "plan_hash": intake.Hash(plan)}
			if got := call(t, e, bearer("slack-app"), "run_create", args); got.isError {
				t.Fatal(got.text)
			}
			if len(f.got) != 1 || f.got[0].Class != "docs-links" || f.got[0].Suggested != c.want {
				t.Fatalf("%+v", f.got)
			}
			// A class in the arguments is not run_create's: the schema is closed.
			args["class"] = "review"
			if got := call(t, e, bearer("slack-app"), "run_create", args); !got.isError || len(f.got) != 1 {
				t.Fatalf("a class beside the plan was taken: %s", got.text)
			}
		})
	}
}

// P5, P6: a planned task carries the plan's pin, bound by its hash, to the factory; a pin the
// catalogue refuses files nothing; the filed choice is counted on the Slack surface.
func TestRunCreateProfileBoundByPlan(t *testing.T) {
	for name, c := range map[string]struct {
		class, profile string
		want           string
	}{
		"honoured":           {"review", "review-frontier", ""},
		"the factory's":      {"review", "", ""},
		"a live class (WF4)": {"docs-links", "review-frontier", ""},
		"refused at intake":  {"review", "ghost", "profile_unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
			e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withIntake(t, "slack"), withTaskFactory(f),
				withCatalogue(&fakeFactoryCatalogue{}))
			plan := planFixture(t, "slack-one-issue")
			pinIssue(&plan.Issues[0], c.class, c.profile)
			args := map[string]any{"repo": plan.Repository, "title": plan.Issues[0].Title, "text": plan.Issues[0].Body,
				"dataClass": "public", "max_cost": 1.5, "on_behalf_of": "slack:T01ABC/U02DEF", "plan": plan, "plan_hash": intake.Hash(plan)}
			got := call(t, e, bearer("slack-app"), "run_create", args)
			if c.want != "" {
				if !got.isError || !strings.Contains(got.text, c.want) || len(f.got) != 0 {
					t.Fatalf("%s; asked %+v", got.text, f.got)
				}
				return
			}
			if got.isError || len(f.got) != 1 || f.got[0].Profile != c.profile || f.got[0].Class != c.class {
				t.Fatalf("%s; asked %+v", got.text, f.got)
			}
			choice := "other"
			if c.profile == "" {
				choice = "factory"
			}
			want := `maku_intake_profile_choices_total{choice="` + choice + `",class="` + c.class + `",surface="slack"} 1`
			if !strings.Contains(metricsBody(t, e), want) {
				t.Fatalf("lacks %s", want)
			}
		})
	}
}

// UX2 (Task 10): run_create takes a handoff id in place of plan and plan_hash. The broker files the
// plan it stored for that id, after the same handoffCheck the start form runs, so the App never
// carries a plan; an id that expired (or is unknown) files nothing and answers handoff_expired.
func TestRunCreateFromHandoff(t *testing.T) {
	at := time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
	st := newMemHandoffStore()
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withHandoffs(st),
		intakeOption(t, func(fi *fakeIntake, _ *Intake) { fi.surface = string(intake.SurfaceSlack); fi.advanceTo(at) }),
		withTaskFactory(f))
	plan := planFixture(t, "slack-one-issue") // one issue, $1.50 from the channel
	plan.Hash = intake.Hash(plan)
	raw, err := plan.JSON()
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"text": "the install link is dead", "on_behalf_of": "slack:T01ABC/U02DEF",
		"candidates": []string{plan.Repository}, "ceiling": 1.5})
	put := func(id string, expires time.Time) {
		if err := st.PutHandoff(context.Background(), store.Handoff{ID: id, Principal: sponsoredP.ID, Args: args, Plan: raw,
			Hash: plan.Hash, CreatedAt: at, ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
	}
	put("abcdefghijklmnopqrstuvwxyz", at.Add(24*time.Hour))
	put("zyxwvutsrqponmlkjihgfedcba", at.Add(-time.Second))

	ok := map[string]any{"handoff": "abcdefghijklmnopqrstuvwxyz", "dataClass": "public", "max_cost": 1.5,
		"on_behalf_of": "slack:T01ABC/U02DEF", "idempotency_key": "T01ABC/C03/1729.0001"}
	if got := call(t, e, bearer("slack-app"), "run_create", ok); got.isError {
		t.Fatalf("run_create {handoff}: %s", got.text)
	}
	if len(f.got) != 1 {
		t.Fatalf("asked the factory %d times", len(f.got))
	}
	if got := f.got[0]; !strings.EqualFold(got.Repository, plan.Repository) || got.Title != plan.Issues[0].Title ||
		got.Text != plan.Issues[0].Body || got.Class != plan.Issues[0].Class || got.OnBehalfOf != "slack:T01ABC/U02DEF" {
		t.Fatalf("filed %+v, want the stored plan's issue", got)
	}

	for _, c := range []struct {
		name   string
		mutate func(map[string]any)
		want   string
	}{
		{"an expired id", func(m map[string]any) { m["handoff"] = "zyxwvutsrqponmlkjihgfedcba" }, "handoff_expired"},
		{"an unknown id", func(m map[string]any) { m["handoff"] = "aaaaaaaaaaaaaaaaaaaaaaaaaa" }, "handoff_expired"},
		{"a hash the stored plan does not have", func(m map[string]any) { m["plan_hash"] = "sha256:" + strings.Repeat("0", 64) }, "plan_changed"},
		{"a plan beside the id", func(m map[string]any) { m["plan"] = plan }, "invalid_arguments"},
		{"a body beside the id", func(m map[string]any) { m["text"] = "another body" }, "invalid_arguments"},
		{"no Slack user", func(m map[string]any) { delete(m, "on_behalf_of") }, "invalid_arguments"},
	} {
		args := maps.Clone(ok)
		c.mutate(args)
		got := call(t, e, bearer("slack-app"), "run_create", args)
		if !got.isError || !strings.Contains(got.text, c.want) {
			t.Errorf("%s: %+v", c.name, got)
		}
		if strings.Contains(got.text, plan.Issues[0].Title) {
			t.Errorf("%s: the refusal leaks the stored plan: %s", c.name, got.text)
		}
	}
	if len(f.got) != 1 {
		t.Fatalf("asked the factory %d times, want the one agreeing call", len(f.got))
	}
}

// unreadablePublicity is a planner whose visibility read fails: GitHub could not answer.
type unreadablePublicity struct{}

func (unreadablePublicity) Public(context.Context, string) (bool, error) {
	return false, errors.New("github unreachable")
}

// lockOneFactory is the factory's Lock 1 (v5 §2.2): it refuses a private repository's filing as
// private_code_unacknowledged unless acknowledged, as privateRefused does, and keeps every request.
type lockOneFactory struct {
	fakeTaskFactory
	acknowledged bool
}

func (f *lockOneFactory) CreateTask(ctx context.Context, r runrequest.TaskRequest) (runrequest.TaskResult, error) {
	res, err := f.fakeTaskFactory.CreateTask(ctx, r)
	if !f.acknowledged && strings.EqualFold(r.Repository, "Smana/priv") {
		return runrequest.TaskResult{}, runrequest.ErrRefused{Status: 403, Reason: "private_code_unacknowledged"}
	}
	return res, err
}

// chatFiling is run_create's arguments for a chat user filing into repo, with the client's own word
// on dataClass, which the broker never reads.
func chatFiling(repo, dataClass string) map[string]any {
	a := map[string]any{"repo": repo, "text": "fix it", "max_cost": 1, "on_behalf_of": "slack:" + slackTeam + "/U02"}
	if dataClass != "" {
		a["dataClass"] = dataClass
	}
	return a
}

// v5 §2.2: a chat filing on a private repository goes through only when all three locks hold, with a
// dataClass the broker derived; each missing lock answers its own reason (Locks 2 and 3 the broker's,
// before the factory is asked, Lock 1 the factory's); the client saying public changes nothing.
func TestRunCreate_PrivateRepoRequiresAllThreeLocks(t *testing.T) {
	public := publicRepos{"smana/pub": true}
	for _, ack := range []bool{false, true} {
		for _, internal := range []bool{false, true} {
			for _, allow := range []bool{false, true} {
				want := ""
				switch {
				case !internal:
					want = "private_planner_unavailable"
				case !allow:
					want = "chat_private_repos_disabled"
				case !ack:
					want = "private_code_unacknowledged"
				}
				name := fmt.Sprintf("acknowledged=%v internal=%v allow=%v", ack, internal, allow)
				t.Run(name, func(t *testing.T) {
					f := &lockOneFactory{fakeTaskFactory: fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}, acknowledged: ack}
					e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f),
						chatReposOn(&starterCatalogue{}, chatLinkTable{}, public, internal, allow))
					got := call(t, e, bearer("slack-app"), "run_create", chatFiling("Smana/priv", "public"))
					if want == "" {
						if got.isError {
							t.Fatalf("all three locks hold: %+v", got)
						}
						if len(f.got) != 1 || f.got[0].DataClass != "internal" {
							t.Fatalf("the factory was asked %+v, want one internal request", f.got)
						}
						return
					}
					if !got.isError || !strings.Contains(got.text, want) {
						t.Fatalf("%+v, want %s", got, want)
					}
					if brokerLock := want != "private_code_unacknowledged"; brokerLock && len(f.got) != 0 {
						t.Fatalf("a broker lock failed and the factory was still sent the text: %+v", f.got)
					}
				})
			}
		}
	}
	t.Run("a public repository is filed public", func(t *testing.T) {
		f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}
		e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f),
			chatReposOn(&starterCatalogue{}, chatLinkTable{}, public, false, false))
		if got := call(t, e, bearer("slack-app"), "run_create", chatFiling("Smana/pub", "internal")); got.isError ||
			len(f.got) != 1 || f.got[0].DataClass != "public" {
			t.Fatalf("%+v %+v", got, f.got)
		}
	})
	t.Run("an unreadable visibility refuses, never public", func(t *testing.T) {
		f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}
		e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f),
			chatReposOn(&starterCatalogue{}, chatLinkTable{}, public, true, true),
			func(s *Server, _ *fanout.Hub, _ *hubView) { s.Intake.Public = unreadablePublicity{} })
		if got := call(t, e, bearer("slack-app"), "run_create", chatFiling("Smana/pub", "public")); !got.isError ||
			!strings.Contains(got.text, "access_unverified") || len(f.got) != 0 {
			t.Fatalf("%+v %+v", got, f.got)
		}
	})
}

// R6: dataClass is optional and never read: without it, with public and with internal, a filing is
// the same request, and the schema requires it no more.
func TestRunCreate_DataClassIsOptionalAndUnread(t *testing.T) {
	var schema struct {
		Required   []string                  `json:"required"`
		Properties map[string]map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(runCreateSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(schema.Required, "dataClass") || schema.Properties["dataClass"] == nil {
		t.Fatalf("dataClass must stay in the schema, optional: %+v", schema)
	}
	for name, chat := range map[string]bool{"a chat principal": true, "another sponsored principal": false} {
		t.Run(name, func(t *testing.T) {
			var sent []runrequest.TaskRequest
			for _, dc := range []string{"", "public", "internal"} {
				f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}
				opts := []option{mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f)}
				if chat {
					opts = append(opts, chatReposOn(&starterCatalogue{}, chatLinkTable{}, publicRepos{"smana/pub": true}, false, false))
				}
				e := setup(t, opts...)
				if got := call(t, e, bearer("slack-app"), "run_create", chatFiling("Smana/pub", dc)); got.isError || len(f.got) != 1 {
					t.Fatalf("dataClass %q: %+v %+v", dc, got, f.got)
				}
				r := f.got[0]
				r.IdempotencyKey = "" // the default key hashes the arguments, the field included
				sent = append(sent, r)
			}
			if !reflect.DeepEqual(sent[0], sent[1]) || !reflect.DeepEqual(sent[1], sent[2]) {
				t.Fatalf("the client's dataClass reached the request: %+v", sent)
			}
		})
	}
}

// v5 §2.4: a chat filing with no max_cost (a DM: no channel cap) is charged
// min(workflowCeiling, principal.maxCostUSD) from the factory's catalogue; another sponsored
// principal still has to name its ceiling (F4).
func TestRunCreate_DMMaxCostDefault(t *testing.T) {
	args := chatFiling("Smana/pub", "")
	delete(args, "max_cost")
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f),
		chatReposOn(&starterCatalogue{}, chatLinkTable{}, publicRepos{"smana/pub": true}, false, false))
	if got := call(t, e, bearer("slack-app"), "run_create", args); got.isError || len(f.got) != 1 || f.got[0].MaxCostUSD != 2 {
		t.Fatalf("the lower of the workflow's 3 and the principal's 2: %+v %+v", got, f.got)
	}
	f = &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}
	e = setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f))
	if got := call(t, e, bearer("slack-app"), "run_create", args); !got.isError || !strings.Contains(got.text, "max_cost") || len(f.got) != 0 {
		t.Fatalf("no chat provider, no default: %+v %+v", got, f.got)
	}
}

// v5 §2.2, Phase 1's ship boundary: the visibility read is the broker's own, not the planner's, so a
// chat principal on a broker with no planner (a legacy maku-slack install) still files a public
// repository; a private one is refused by Lock 2, and no read at all fails closed.
func TestRunCreate_ChatWithoutAPlanner(t *testing.T) {
	noPlanner := func(vis intake.Publicity) option {
		return func(s *Server, _ *fanout.Hub, _ *hubView) { s.Intake, s.Visibility = nil, vis }
	}
	for name, c := range map[string]struct {
		vis  intake.Publicity
		repo string
		want string // "" files with dataClass public
	}{
		"a public repository":      {publicRepos{"smana/pub": true}, "Smana/pub", ""},
		"a private repository":     {publicRepos{"smana/pub": true}, "Smana/priv", "private_planner_unavailable"},
		"no visibility read":       {nil, "Smana/pub", "access_unverified"},
		"an unreadable visibility": {unreadablePublicity{}, "Smana/pub", "access_unverified"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}
			e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f),
				chatReposOn(&starterCatalogue{}, chatLinkTable{}, nil, false, false), noPlanner(c.vis))
			got := call(t, e, bearer("slack-app"), "run_create", chatFiling(c.repo, "public"))
			if c.want == "" {
				if got.isError || len(f.got) != 1 || f.got[0].DataClass != "public" {
					t.Fatalf("%+v %+v", got, f.got)
				}
				return
			}
			if !got.isError || !strings.Contains(got.text, c.want) || len(f.got) != 0 {
				t.Fatalf("%+v %+v, want %s", got, f.got, c.want)
			}
		})
	}
}

// v5 §2.4: the DM default is also bounded by a carried plan's own ceiling, and a catalogue with no
// ceiling to read (no principal caps, no workflow ceiling) or none at all refuses as the arguments'
// error rather than guessing one.
func TestRunCreate_DMMaxCostDefaultBounds(t *testing.T) {
	t.Run("a catalogue with nothing to default to", func(t *testing.T) {
		for name, cat := range map[string]capsCatalogue{"no caps": {}, "unreadable": {fail: true}} {
			t.Run(name, func(t *testing.T) {
				args := chatFiling("Smana/pub", "")
				delete(args, "max_cost")
				f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}
				e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withTaskFactory(f),
					chatReposOn(&starterCatalogue{}, chatLinkTable{}, publicRepos{"smana/pub": true}, false, false),
					func(s *Server, _ *fanout.Hub, _ *hubView) { s.Catalogue = NewCatalogueCache(cat, nil, nil) })
				if got := call(t, e, bearer("slack-app"), "run_create", args); !got.isError ||
					!strings.Contains(got.text, "invalid_arguments") || len(f.got) != 0 {
					t.Fatalf("%+v %+v", got, f.got)
				}
			})
		}
	})
	t.Run("a plan's ceiling under the workflow's", func(t *testing.T) {
		plan := intake.Plan{Budget: intake.Budget{CeilingUSD: 1.25}, Issues: []intake.Issue{{}}}
		a := runCreateArgs{Repo: "Smana/pub", Plan: json.RawMessage(mustJSON(t, plan))}
		e := setup(t, chatReposOn(&starterCatalogue{}, chatLinkTable{}, publicRepos{"smana/pub": true}, false, false))
		got, err := e.srv.dmMaxCost(t.Context(), sponsoredP, a)
		if err != nil || got != 1.25 {
			t.Fatalf("%v %v, want the plan's 1.25 under min(3, 2)", got, err)
		}
	})
	t.Run("unreadable catalogue with a planned ceiling is retryable unavailable", func(t *testing.T) {
		plan := intake.Plan{Budget: intake.Budget{CeilingUSD: 1.5}, Issues: []intake.Issue{{}}}
		a := runCreateArgs{Repo: "Smana/pub", Plan: json.RawMessage(mustJSON(t, plan))}
		e := setup(t, chatReposOn(&starterCatalogue{}, chatLinkTable{}, publicRepos{"smana/pub": true}, false, false),
			func(s *Server, _ *fanout.Hub, _ *hubView) {
				s.Catalogue = NewCatalogueCache(capsCatalogue{fail: true}, nil, nil)
			})
		_, err := e.srv.dmMaxCost(t.Context(), sponsoredP, a)
		if err == nil || !strings.HasPrefix(err.Error(), slackUnavailable+":") {
			t.Fatalf("dmMaxCost() = %v, want %s:...", err, slackUnavailable)
		}
	})
}

func TestRunCreate_PlannedIssuesStepUpShown(t *testing.T) {
	e := setup(t)
	for _, tc := range []struct {
		name   string
		stepUp float64
		max    float64
		want   bool
	}{
		{"no step-up ceiling", 0, 10, false},
		{"no max cost cap", 5, 0, true},
		{"max cost equals step-up", 5, 5, true},
		{"max cost above step-up", 5, 8, true},
		{"max cost below step-up", 5, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := intake.Plan{
				Repository: "Smana/pub",
				Budget:     intake.Budget{CeilingUSD: 2, StepUpCeilingUSD: tc.stepUp},
				Issues:     []intake.Issue{{Index: 1, Title: "docs: x", Body: runDraft, Class: "docs-links"}},
			}
			a := runCreateArgs{Repo: plan.Repository, MaxCost: tc.max, Plan: json.RawMessage(mustJSON(t, plan))}
			_, got := e.srv.plannedIssues(t.Context(), sponsoredP, a)
			if got != tc.want {
				t.Fatalf("stepUpShown = %v, want %v", got, tc.want)
			}
		})
	}
}

// capsCatalogue is a factory whose catalogue names no ceiling (no workflow ceiling, no principal
// caps), or, with fail, cannot be read.
type capsCatalogue struct{ fail bool }

func (c capsCatalogue) Catalogue(_ context.Context, _, repository, _ string) (catalogue.Catalogue, error) {
	if c.fail {
		return catalogue.Catalogue{}, errors.New("factory unreachable")
	}
	return catalogue.Catalogue{Repository: repository, Starter: true, DefaultWorkflow: "standard"}, nil
}

func (capsCatalogue) Repositories(context.Context, string) ([]string, error) { return nil, nil }

// v5 §3.3: on an events provider, the unproofed /mcp filing would be a way to file for anyone, so
// run_create and the handoff start with a chat on_behalf_of are refused proof_required for that
// provider's principal; a socket provider's principal, a call naming nobody and a principal that is
// no chat provider's (RunLore) file as before.
func TestRunCreate_EventsProviderRequiresProof(t *testing.T) {
	transport := func(tr string) option {
		return func(s *Server, _ *fanout.Hub, _ *hubView) { s.ChatProof.Providers[0].Transport = tr }
	}
	handoff := map[string]any{"handoff": "abcdefghijklmnopqrstuvwxyz", "on_behalf_of": "slack:" + slackTeam + "/U02", "max_cost": 1}
	for _, c := range []struct {
		name      string
		transport string
		bearer    string
		args      map[string]any
		refused   bool
	}{
		{"events: a filing for a chat user", config.ChatTransportEvents, "slack-app", chatFiling("Smana/pub", ""), true},
		{"events: the handoff start", config.ChatTransportEvents, "slack-app", handoff, true},
		{"socket: a filing for a chat user", config.ChatTransportSocket, "slack-app", chatFiling("Smana/pub", ""), false},
		{"events: RunLore, no chat provider's", config.ChatTransportEvents, "other-bot", chatFiling("Smana/pub", ""), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID}}
			e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP, otherBot), withTaskFactory(f),
				chatReposOn(&starterCatalogue{}, chatLinkTable{}, publicRepos{"smana/pub": true}, false, false), transport(c.transport))
			got := call(t, e, bearer(c.bearer), "run_create", c.args)
			if c.refused {
				if !got.isError || !strings.Contains(got.text, "proof_required") || len(f.got) != 0 {
					t.Fatalf("%+v %+v, want proof_required before the factory", got, f.got)
				}
				return
			}
			if got.isError || len(f.got) != 1 {
				t.Fatalf("%+v %+v, want one filing", got, f.got)
			}
		})
	}
}
