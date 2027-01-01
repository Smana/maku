// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/fanout"
)

// appGitHub is GitHub as the App files on it, from #101: it runs wait, then takes the issue unless down
// says it does not.
type appGitHub struct {
	fakeIssueStarter
	wait func(title string)
	down func(title string) bool
}

func (g *appGitHub) StartIssue(ctx context.Context, req StartIssueRequest) (StartIssueResult, error) {
	if g.wait != nil {
		g.wait(req.Title)
	}
	if g.down != nil && g.down(req.Title) {
		return StartIssueResult{}, errors.New("github is down")
	}
	return g.fakeIssueStarter.StartIssue(ctx, req)
}

// titles are the issues GitHub took, in order.
func (g *appGitHub) titles() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]string, len(g.reqs))
	for i, r := range g.reqs {
		out[i] = r.Title
	}
	return out
}

// planRig is a broker with a plan that dev handed off, one slice per title, each waiting for the one
// before.
type planRig struct {
	env
	id     string
	github *appGitHub
	starts *fakeHandoffStarts
}

var threeSlices = []string{"intake: slice 1", "intake: slice 2", "intake: slice 3"}

func newPlanRig(t *testing.T, titles ...string) planRig {
	t.Helper()
	r := planRig{github: &appGitHub{}, starts: &fakeHandoffStarts{}}
	w := world(nil)
	w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}} })
	r.env = setup(t, mcpDirectOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(newMemHandoffStore()),
		w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.StartDefault, s.IssueStarter, s.HandoffStarts = true, r.github, r.starts
		})
	issues := make([]map[string]any, len(titles))
	for i, title := range titles {
		issues[i] = map[string]any{"title": title, "body": featureDraftBody}
		if i > 0 {
			issues[i]["dependsOn"] = []int{i}
		}
	}
	plan, err := json.Marshal(map[string]any{"repository": "smana/ai-native-ref", "issues": issues})
	if err != nil {
		t.Fatal(err)
	}
	r.id = readAnswer[handoffCreateResponse](t, r.post(t, "dev", "", string(plan)), http.StatusOK).ID
	return r
}

// post asks for the plan's route as user: "/check", "/start", or "" for the handoff itself.
func (r planRig) post(t *testing.T, user, route, body string) *httptest.ResponseRecorder {
	path := "/api/handoffs"
	if route != "" {
		path += "/" + r.id + route
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	req.Header = header(user).Clone()
	rec := httptest.NewRecorder()
	r.srv.Routes().ServeHTTP(rec, req)
	return rec
}

// start presses Start: the numbers of the plan's issues, or the refusal.
func (r planRig) start(t *testing.T, status int) (issues []int, no refusalBody) {
	t.Helper()
	rec := r.post(t, "dev", "/start", `{}`)
	if status != http.StatusCreated {
		return nil, readAnswer[refusalBody](t, rec, status)
	}
	started := readAnswer[handoffStartResponse](t, rec, status)
	for _, is := range started.Issues {
		issues = append(issues, is.Issue)
	}
	return issues, no
}

func readAnswer[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != status {
		t.Fatalf("answer = %d %s, want %d", rec.Code, rec.Body, status)
	}
	return out
}

type refusalBody struct{ Error, Message string }

func TestAPlanIsFiledOnceHoweverOftenItIsStarted(t *testing.T) {
	r := newPlanRig(t, threeSlices...)
	r.github.down = func(title string) bool { return title == "intake: slice 3" }
	_, no := r.start(t, http.StatusServiceUnavailable)
	if want := "2 of 3 issues are filed: #101 and #102. GitHub did not take the next one. Start again to file the rest."; no.Error != "start_failed" || no.Message != want {
		t.Fatalf("a start GitHub stopped says %+v, want %q", no, want)
	}
	checked := readAnswer[handoffCheckResponse](t, r.post(t, "dev", "/check", `{}`), http.StatusOK)
	if want := []handoffFiled{{1, 101, "https://github.com/smana/ai-native-ref/issues/101"}, {2, 102, "https://github.com/smana/ai-native-ref/issues/102"}}; !slices.Equal(checked.Filed, want) {
		t.Fatalf("the check says %+v is filed, want %+v", checked.Filed, want)
	}

	r.github.down = nil
	for _, press := range []string{"after the failure", "after the success"} {
		if got, _ := r.start(t, http.StatusCreated); !slices.Equal(got, []int{101, 102, 103}) {
			t.Fatalf("a press %s answers issues %v", press, got)
		}
	}
	if got := r.github.titles(); !slices.Equal(got, threeSlices) {
		t.Fatalf("filed in all: %q", got)
	}
	if body := r.github.reqs[2].Body; !strings.Contains(body, "<!-- maku depends-on: #102 -->") {
		t.Fatalf("the slice filed by the second press waits for nothing:\n%s", body)
	}
	if len(r.starts.recs) != 3 || r.starts.recs[2].Slice != 3 {
		t.Fatalf("start records = %+v", r.starts.recs)
	}
}

func TestTwoStartsAtOnceFileOnePlan(t *testing.T) {
	r := newPlanRig(t, threeSlices...)
	filing, goOn := make(chan struct{}), make(chan struct{})
	r.github.wait = func(title string) {
		if title == "intake: slice 1" {
			close(filing)
			<-goOn
		}
	}
	first := make(chan *httptest.ResponseRecorder)
	go func() { first <- r.post(t, "dev", "/start", `{}`) }()
	<-filing
	_, no := r.start(t, http.StatusConflict)
	close(goOn)
	if no.Error != "start_running" || no.Message != "This plan is already being started. Open it again in a moment." {
		t.Fatalf("the second press says %+v", no)
	}
	if started := readAnswer[handoffStartResponse](t, <-first, http.StatusCreated); len(started.Issues) != 3 {
		t.Fatalf("the first press filed %+v", started.Issues)
	}
	if got := r.github.titles(); !slices.Equal(got, threeSlices) {
		t.Fatalf("filed in all: %q", got)
	}
}

func TestAFiledPlanNoLongerChanges(t *testing.T) {
	r := newPlanRig(t, threeSlices...)
	r.start(t, http.StatusCreated)
	for _, tc := range []struct{ name, route, body string }{
		{"an answer", "", `{"id":"` + r.id + `","answer":"use the other flag"}`},
		{"another workflow", "/check", `{"workflow":"careful"}`},
		{"a plan first", "/check", `{"outcome":"plan-first"}`},
	} {
		no := readAnswer[refusalBody](t, r.post(t, "dev", tc.route, tc.body), http.StatusConflict)
		if want := "plan_filed: this plan is filed as #101, #102 and #103 and can no longer change: send a new one"; no.Error != "plan_filed" || no.Message != want {
			t.Errorf("%s on a filed plan says %+v, want %q", tc.name, no, want)
		}
	}
	if rec := r.post(t, "dev", "/check", `{"outcome":"change"}`); rec.Code != http.StatusOK {
		t.Fatalf("a check that changes nothing = %d %s", rec.Code, rec.Body)
	}
}

func TestAPartlyFiledPlanSaysHowToGoOn(t *testing.T) {
	r := newPlanRig(t, threeSlices...)
	r.github.down = func(title string) bool { return title == threeSlices[2] }
	r.start(t, http.StatusServiceUnavailable)
	no := readAnswer[refusalBody](t, r.post(t, "dev", "/check", `{"workflow":"careful"}`), http.StatusConflict)
	if want := "plan_filed: 2 of 3 issues are filed: #101 and #102. This plan can no longer change: start it to file the rest, or send a new one"; no.Message != want {
		t.Fatalf("says %q, want %q", no.Message, want)
	}
}

func TestAnAgentIsNotAskedAboutAFiledPlan(t *testing.T) {
	r := newPlanRig(t, threeSlices...)
	args := map[string]any{"id": r.id, "repository": "smana/ai-native-ref"}
	dev := viaMCP("dev", "X-Test-Token", "tok-dev")
	if got := call(t, r.env, dev, "start", args); got.isError || !strings.Contains(got.text, "nothing was filed") {
		t.Fatalf("before the start: %+v", got)
	}
	r.start(t, http.StatusCreated)
	got := call(t, r.env, dev, "start", args)
	if got.isError || !strings.Contains(got.text, "This plan is filed already: #101, #102 and #103. Nothing was filed again.") {
		t.Fatalf("on a filed plan: %+v", got)
	}
	if n := len(r.github.titles()); n != 3 {
		t.Fatalf("filed %d issues, want 3", n)
	}
}

// GitHub stopped at the third issue: the agent's form asks about the rest alone, with nothing left to choose.
func TestAnAgentIsAskedAboutTheRestOfAPlan(t *testing.T) {
	r := newPlanRig(t, threeSlices...)
	r.github.down = func(title string) bool { return title == threeSlices[2] }
	r.start(t, http.StatusServiceUnavailable)
	r.github.down = nil
	dev := viaMCP("dev", "X-Test-Token", "tok-dev")
	start := func(answers map[string]any) (map[string]any, map[string]any) {
		t.Helper()
		in := map[string]any{"name": "start", "arguments": map[string]any{"id": r.id, "repository": "smana/ai-native-ref"}}
		if answers != nil {
			in["inputResponses"] = map[string]any{"confirm": answers}
		}
		_, out := rpc28(t, r.env, dev, "tools/call", in, formCaps)
		res, data, _ := result28(out)
		return res, data
	}
	asked, _ := start(nil)
	form, err := json.Marshal(asked["inputRequests"])
	if err != nil || asked["resultType"] != "input_required" {
		t.Fatalf("no form on a partly filed plan: %v %v", err, asked)
	}
	for _, want := range []string{"2 of 3 issues are filed: #101 and #102. File the rest on smana/ai-native-ref?", `"title":"File the rest"`} {
		if !strings.Contains(string(form), want) {
			t.Errorf("the form lacks %q:\n%s", want, form)
		}
	}
	for _, settled := range []string{"plan_first", `"workflow"`} {
		if strings.Contains(string(form), settled) {
			t.Errorf("the form still offers %s:\n%s", settled, form)
		}
	}
	if _, data := start(map[string]any{"action": "decline"}); data["filed"] != false || len(r.github.titles()) != 2 {
		t.Fatalf("a declined form: %v, %d issues", data, len(r.github.titles()))
	}
	if _, data := start(map[string]any{"action": "accept", "content": map[string]any{"start": true}}); data["filed"] != true {
		t.Fatalf("an accepted form: %v", data)
	}
	if got := r.github.titles(); !slices.Equal(got, threeSlices) {
		t.Fatalf("GitHub has %q", got)
	}
}
