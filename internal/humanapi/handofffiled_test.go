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
	"time"

	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

// appGitHub is GitHub as the App files on it, from #101: it runs wait, then takes the issue unless down
// says it does not. It takes the issue titled silent and never answers, once.
type appGitHub struct {
	fakeIssueStarter
	wait   func(title string)
	down   func(title string) bool
	silent string
	took   time.Time // when it took its issues
	looked []string  // the titles looked for
}

func (g *appGitHub) FindIssue(_ context.Context, repository, title string, _ time.Time) (StartIssueResult, bool, error) {
	g.looked = append(g.looked, title)
	for i, r := range slices.Backward(g.reqs) {
		if r.Title == title {
			return StartIssueResult{Number: 101 + i, URL: issueURL(repository, 101+i), CreatedAt: g.took}, true, nil
		}
	}
	return StartIssueResult{}, false, nil
}

func (g *appGitHub) StartIssue(ctx context.Context, req StartIssueRequest) (StartIssueResult, error) {
	if g.wait != nil {
		g.wait(req.Title)
	}
	if g.down != nil && g.down(req.Title) {
		return StartIssueResult{}, errors.New("github is down")
	}
	res, err := g.fakeIssueStarter.StartIssue(ctx, req)
	if err == nil && req.Title == g.silent {
		g.silent = ""
		return StartIssueResult{}, errors.New("no answer from github")
	}
	return res, err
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
	return newPlanRigOn(t, carefulCatalogue{}, titles...)
}

// newPlanRigOn is newPlanRig on a repository with this catalogue.
func newPlanRigOn(t *testing.T, cat CatalogueSource, titles ...string) planRig {
	t.Helper()
	r := planRig{github: &appGitHub{}, starts: &fakeHandoffStarts{}}
	w := world(nil)
	w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}} })
	r.env = setup(t, mcpDirectOn, actorOn(&actLog{}), withCatalogue(cat), withHandoffs(newMemHandoffStore()),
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
	if want := []handoffFiled{{Index: 1, Issue: 101, URL: "https://github.com/smana/ai-native-ref/issues/101"}, {Index: 2, Issue: 102, URL: "https://github.com/smana/ai-native-ref/issues/102"}}; !slices.Equal(checked.Filed, want) {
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

// GitHub took an issue and its answer was lost: the next press finds it instead of filing it again.
func TestAStartFindsTheIssueWhoseAnswerWasLost(t *testing.T) {
	const late = "The issue was filed at https://github.com/smana/ai-native-ref/issues/%s by an earlier start, and the factory no longer starts it by itself: a maintainer can label it factory/ready."
	for _, tc := range []struct {
		name    string
		lost    string
		age     time.Duration // the lost issue's, at the second press
		refusal string        // the second press's; a third one goes on
		started bool          // whether the factory gets a start record for the lost issue
	}{
		{name: "soon enough for the factory to start it", lost: "intake: slice 2", age: time.Minute, started: true},
		{name: "after the factory has refused its label", lost: "intake: slice 2", age: 10 * time.Minute,
			refusal: strings.Replace(late, "%s", "102", 1) + " Start again to file the rest."},
		{name: "the last one, after the factory has refused its label", lost: "intake: slice 3", age: 10 * time.Minute,
			refusal: strings.Replace(late, "%s", "103", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPlanRig(t, threeSlices...)
			r.github.silent, r.github.took = tc.lost, r.srv.handoffNow().Add(-tc.age)
			if _, no := r.start(t, http.StatusServiceUnavailable); no.Error != "start_failed" {
				t.Fatalf("the first press says %+v", no)
			}
			if tc.refusal != "" {
				if _, no := r.start(t, http.StatusServiceUnavailable); no.Error != "start_unrecorded" || no.Message != tc.refusal {
					t.Fatalf("the second press says %+v, want %q", no, tc.refusal)
				}
			}
			if got, _ := r.start(t, http.StatusCreated); !slices.Equal(got, []int{101, 102, 103}) {
				t.Fatalf("the plan is filed as %v", got)
			}
			if got := r.github.titles(); !slices.Equal(got, threeSlices) {
				t.Fatalf("filed in all: %q", got)
			}
			if !slices.Equal(r.github.looked, []string{tc.lost}) {
				t.Fatalf("looked for %q: only a slice tried before is looked for", r.github.looked)
			}
			lost := 101 + slices.Index(threeSlices, tc.lost)
			if got := slices.ContainsFunc(r.starts.recs, func(h store.HandoffStart) bool { return h.Issue == lost }); got != tc.started {
				t.Fatalf("a start record for the lost issue = %v, want %v", got, tc.started)
			}
			if body := r.github.reqs[2].Body; !strings.Contains(body, "<!-- maku depends-on: #102 -->") {
				t.Fatalf("the last slice does not wait for the second:\n%s", body)
			}
		})
	}
}

// Two slices of one title: the first one's issue is never taken for the second's.
func TestAStartTellsTwoSlicesOfOneTitleApart(t *testing.T) {
	r := newPlanRig(t, "docs: fix a link", "docs: fix a link")
	calls := 0
	r.github.down = func(string) bool { calls++; return calls == 2 }
	r.start(t, http.StatusServiceUnavailable)
	if got, _ := r.start(t, http.StatusCreated); !slices.Equal(got, []int{101, 102}) {
		t.Fatalf("the plan is filed as %v, want two issues", got)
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

// The terminal files with the developer's own gh, and tells the broker: the page then files only the rest.
func TestWhatTheTerminalFiledIsNotFiledAgain(t *testing.T) {
	r := newPlanRig(t, threeSlices...)
	told := readAnswer[handoffCheckResponse](t, r.post(t, "dev", "/filed", `{"slice":1,"issue":42}`), http.StatusOK)
	if want := []handoffFiled{{Index: 1, Issue: 42, URL: "https://github.com/smana/ai-native-ref/issues/42"}}; !slices.Equal(told.Filed, want) {
		t.Fatalf("filed = %+v, want %+v", told.Filed, want)
	}
	if got, _ := r.start(t, http.StatusCreated); !slices.Equal(got, []int{42, 101, 102}) {
		t.Fatalf("the plan is filed as %v", got)
	}
	if body := r.github.reqs[0].Body; !strings.Contains(body, "<!-- maku depends-on: #42 -->") {
		t.Fatalf("slice 2 does not wait for the terminal's issue:\n%s", body)
	}
	// The factory trusts what the broker filed itself, never a number a caller names.
	if slices.ContainsFunc(r.starts.recs, func(h store.HandoffStart) bool { return h.Issue == 42 }) {
		t.Fatalf("a caller's number became a start record: %+v", r.starts.recs)
	}
	for _, tc := range []struct {
		name, body, user string
		status           int
	}{
		{"a slice the plan lacks", `{"slice":4,"issue":43}`, "dev", http.StatusBadRequest},
		{"no slice", `{"issue":43}`, "dev", http.StatusBadRequest},
		{"no issue", `{"slice":2,"issue":0}`, "dev", http.StatusBadRequest},
		{"an unknown field", `{"slice":2,"issue":43,"url":"x"}`, "dev", http.StatusBadRequest},
		{"somebody else's plan", `{"slice":2,"issue":43}`, "own", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rec := r.post(t, tc.user, "/filed", tc.body); rec.Code != tc.status {
				t.Fatalf("answer = %d %s, want %d", rec.Code, rec.Body, tc.status)
			}
		})
	}
}
