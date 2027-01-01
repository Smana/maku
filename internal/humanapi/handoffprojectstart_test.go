// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
)

// projectGitHub is GitHub, and the factory, as the Start of a plan in a project uses them. It writes down each call
// it took, in order, and every repository counts its own issues.
type projectGitHub struct {
	mu     sync.Mutex
	took   []string
	last   map[string]int // each repository's newest issue
	issues []StartIssueRequest
	found  []StartIssueResult      // as issues, by index
	before func(call string) error // asked about each call: an error keeps it out
	lost   string                  // the beginning of a call that is taken and never answered, once
	edited string                  // an issue that someone changed after it was filed
	deaf   error                   // what GitHub answers when it is asked for those
}

func (g *projectGitHub) take(call string, do func()) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.before != nil {
		if err := g.before(call); err != nil {
			return err
		}
	}
	g.took = append(g.took, call)
	do()
	if g.lost != "" && strings.HasPrefix(call, g.lost) {
		g.lost = ""
		return errors.New("no answer")
	}
	return nil
}

func (g *projectGitHub) StartIssue(_ context.Context, req StartIssueRequest) (res StartIssueResult, err error) {
	g.mu.Lock()
	n := g.last[req.Repository] + 1
	g.mu.Unlock()
	err = g.take(fmt.Sprintf("file %s#%d %s %v", req.Repository, n, req.Title, req.Labels), func() {
		g.last[req.Repository] = n
		res = StartIssueResult{Number: n, URL: issueURL(req.Repository, n)}
		g.issues, g.found = append(g.issues, req), append(g.found, res)
	})
	if err != nil {
		return StartIssueResult{}, err
	}
	return res, nil
}

func (g *projectGitHub) FindIssue(_ context.Context, repository, title string, _ time.Time) (StartIssueResult, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, is := range slices.Backward(g.issues) {
		if is.Repository == repository && is.Title == title {
			return g.found[i], true, nil
		}
	}
	return StartIssueResult{}, false, nil
}

func (g *projectGitHub) LinkIssues(ctx context.Context, umbrella IssueRef, issues []IssueLinks) error {
	parts := make([]string, len(issues))
	for i, is := range issues {
		parts[i] = is.String()
		for j, b := range is.BlockedBy {
			parts[i] += []string{" after ", ", "}[min(j, 1)] + b.String()
		}
	}
	return errors.Join(g.take("link "+umbrella.String()+": "+strings.Join(parts, "; "), func() {}), ctx.Err())
}

func (g *projectGitHub) EditedIssue(_ context.Context, issues []IssueRef) (IssueRef, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, is := range issues {
		if is.String() == g.edited {
			return is, true, nil
		}
	}
	return IssueRef{}, false, g.deaf
}

func (g *projectGitHub) StartPlan(_ context.Context, token string, start runrequest.PlanStart) (string, error) {
	refs := make([]string, len(start.Issues))
	for i, is := range start.Issues {
		refs[i] = IssueRef{Repository: is.Repository, Number: is.Issue}.String()
	}
	umbrella := IssueRef{Repository: start.Umbrella.Repository, Number: start.Umbrella.Issue}
	return projectNew, g.take(fmt.Sprintf("start %s: %v, up to $%.2f, as %s", umbrella, refs, float64(start.AmountMicroUSD)/1e6, token), func() {})
}

// projectNew is the id that the factory gives the project of acrossPlan.
const projectNew = "n3w2pr7j"

// wholeStart is what GitHub and the factory take of acrossPlan, in order: acme/web and acme/docs each give their
// first number.
var wholeStart = []string{
	"file acme/app#101 Ship the importer [maku:project]",
	"file acme/app#102 importer: read a file [plan-first]",
	"file acme/web#1 pages: a page to import []",
	"file acme/docs#1 docs: a guide to import []",
	"link acme/app#101: acme/app#102; acme/web#1 after acme/app#102; acme/docs#1 after acme/app#102, acme/web#1",
	"start acme/app#101: [acme/app#102 acme/web#1 acme/docs#1], up to $23.80, as tok-dev",
}

// projectRig is a broker that holds dev's handoff of a plan in a project.
type projectRig struct {
	env
	id     string
	github *projectGitHub
	starts *fakeHandoffStarts
	now    time.Time // the broker's clock
	state  any       // what the last form asked the agent to send back
}

func newProjectRig(t *testing.T, plan map[string]any, opts ...option) *projectRig {
	t.Helper()
	r := &projectRig{github: &projectGitHub{last: map[string]int{"acme/app": 100}}, starts: &fakeHandoffStarts{}, now: time.Now()}
	r.env, _ = acrossEnv(t, append(opts, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.IssueStarter, s.ProjectStarts, s.HandoffStarts, s.Now = r.github, r.github, r.starts, func() time.Time { return r.now }
	})...)
	got := call(t, r.env, asUser("dev"), "handoff", plan)
	var out handoffResult
	if got.isError || json.Unmarshal(got.structured, &out) != nil {
		t.Fatalf("handoff: %+v", got)
	}
	r.id = out.ID
	return r
}

// post asks for the handoff's route as dev and reads the answer into out.
func (r *projectRig) post(t *testing.T, route, body string, status int, out any) {
	t.Helper()
	code, raw := sendJSON(t, r.env, http.MethodPost, "/api/handoffs/"+r.id+route, header("dev", "X-Test-Token", "tok-dev"), body)
	if code != status || json.Unmarshal([]byte(raw), out) != nil {
		t.Fatalf("%s = %d %s, want %d", route, code, raw, status)
	}
}

// agent calls the start tool as dev's coding agent, which shows forms. confirmed is dev's answer to the last one.
func (r *projectRig) agent(t *testing.T, confirmed bool) (res, data map[string]any, text string) {
	t.Helper()
	params := map[string]any{"name": "start", "arguments": map[string]any{"id": r.id, "repository": "acme/app"}}
	if confirmed {
		params["inputResponses"] = map[string]any{formConfirm: map[string]any{"action": "accept", "content": map[string]any{"start": true}}}
		params["requestState"] = r.state
	}
	_, out := rpc28(t, r.env, viaMCP("dev", "X-Test-Token", "tok-dev"), "tools/call", params, formCaps)
	res, data, text = result28(out)
	r.state = res["requestState"]
	return res, data, text
}

// outcomePlan is acrossPlan with a plan first for its first issue: a label that the issue is filed with.
func outcomePlan() map[string]any {
	args := acrossPlan()
	args["issues"].([]map[string]any)[0]["outcome"] = "plan-first"
	return args
}

// once keeps one copy of each call, in order: a press that goes on reads the links again.
func once(calls []string) []string {
	var out []string
	for _, c := range calls {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func TestAStartMakesTheProjectAndStartsItsIssuesLast(t *testing.T) {
	r := newProjectRig(t, outcomePlan())
	var got handoffStartResponse
	r.post(t, "/start", `{}`, http.StatusCreated, &got)
	if !slices.Equal(r.github.took, wholeStart) {
		t.Fatalf("GitHub took\n%s\nwant\n%s", strings.Join(r.github.took, "\n"), strings.Join(wholeStart, "\n"))
	}
	if want := (handoffProject{ID: projectNew, Title: "Ship the importer", URL: "https://github.com/acme/app/issues/101", Repository: "acme/app", Issue: 101}); got.Project == nil || *got.Project != want || got.More {
		t.Fatalf("project = %+v, more = %v, want %+v", got.Project, got.More, want)
	}
	want := []handoffStartIssue{
		{Index: 1, Issue: 102, URL: "https://github.com/acme/app/issues/102", Labels: []string{"plan-first"}, Link: "linked"},
		{Index: 2, Repository: "acme/web", Issue: 1, URL: "https://github.com/acme/web/issues/1", Labels: []string{}, Link: "linked"},
		{Index: 3, Repository: "acme/docs", Issue: 1, URL: "https://github.com/acme/docs/issues/1", Labels: []string{}, Link: "linked"},
	}
	if !slices.EqualFunc(got.Issues, want, func(a, b handoffStartIssue) bool { return fmt.Sprintf("%+v", a) == fmt.Sprintf("%+v", b) }) || got.Issue != 102 {
		t.Fatalf("issues = %+v, want %+v", got.Issues, want)
	}
	// The project's Start is the only one: with a record of its own, an issue would start beside the amount.
	if len(r.starts.recs) != 0 {
		t.Fatalf("start records = %+v", r.starts.recs)
	}
	if body := r.github.issues[0].Body; body != "One importer, its page and its guide." {
		t.Fatalf("the umbrella issue says %q", body)
	}
	// The links hold the order, and someone may change them on GitHub: the issue's text says nothing of it.
	for _, is := range r.github.issues[1:] {
		if strings.Contains(is.Body, "depends-on") || strings.Contains(is.Body, "Waits for") {
			t.Fatalf("%s says its order in its text:\n%s", is.Title, is.Body)
		}
	}
}

func TestAStartOfAProjectGoesOnWhereGitHubStopped(t *testing.T) {
	for i, want := range []string{
		"GitHub did not take the project's umbrella issue, so nothing is filed. Start again.",
		"Could not file the issue on GitHub right now.",
		"1 of 3 issues are filed: #102. GitHub did not take the next one. Start again to file the rest.",
		"2 of 3 issues are filed: #102 and web#1. GitHub did not take the next one. Start again to file the rest.",
		"Every issue is filed. GitHub did not take a link between them. Start again to link and start them.",
		"Every issue is filed and linked, and nothing is started: the factory did not answer. Start again.",
	} {
		t.Run(wholeStart[i], func(t *testing.T) {
			r := newProjectRig(t, outcomePlan())
			r.github.before = func(call string) error {
				if call == wholeStart[i] {
					return errors.New("github is down")
				}
				return nil
			}
			var no refusalBody
			r.post(t, "/start", `{}`, http.StatusServiceUnavailable, &no)
			if no.Error != "start_failed" || no.Message != want {
				t.Fatalf("the press that GitHub stopped says %+v, want %q", no, want)
			}
			if !slices.Equal(r.github.took, wholeStart[:i]) {
				t.Fatalf("GitHub took %q before it stopped", r.github.took)
			}
			r.github.before = nil
			for _, press := range []string{"after the failure", "after the success"} {
				var got handoffStartResponse
				r.post(t, "/start", `{}`, http.StatusCreated, &got)
				if took := once(r.github.took); !slices.Equal(took, wholeStart) || len(got.Issues) != 3 {
					t.Fatalf("a press %s: GitHub took\n%s", press, strings.Join(r.github.took, "\n"))
				}
			}
			if rest := slices.DeleteFunc(slices.Clone(r.github.took), func(c string) bool { return strings.HasPrefix(c, "link ") }); len(rest) != 5 {
				t.Fatalf("a call was made twice: %q", r.github.took)
			}
		})
	}
}

// An answer can be lost. The issue that was filed is found, though two issues of one plan may have one number,
// each in its repository. The Start is asked for again, the same: the factory knows it.
func TestAStartOfAProjectGoesOnAfterALostAnswer(t *testing.T) {
	for _, lost := range []string{"file acme/app#101", "file acme/docs#1", "start "} {
		t.Run(lost, func(t *testing.T) {
			r := newProjectRig(t, outcomePlan())
			r.github.lost = lost
			var no refusalBody
			r.post(t, "/start", `{}`, http.StatusServiceUnavailable, &no)
			r.now = r.now.Add(time.Hour) // an issue that is not started waits as long as it takes
			var got handoffStartResponse
			r.post(t, "/start", `{}`, http.StatusCreated, &got)
			if !slices.Equal(once(r.github.took), wholeStart) || len(r.github.issues) != 4 {
				t.Fatalf("GitHub took\n%s", strings.Join(r.github.took, "\n"))
			}
		})
	}
}

// The factory has the Start, and the broker could not note it: the developer hears that it is started, and the next
// press asks for the same Start.
func TestAStartOfAProjectThatWasNotNotedIsAskedForAgain(t *testing.T) {
	r := newProjectRig(t, outcomePlan())
	r.starts.err = errors.New("the database is down")
	for range 2 {
		var got handoffStartResponse
		r.post(t, "/start", `{}`, http.StatusCreated, &got)
		r.starts.err = nil
	}
	if last := len(wholeStart) - 1; !slices.Equal(once(r.github.took), wholeStart) || len(r.github.issues) != 4 || r.github.took[len(r.github.took)-1] != wholeStart[last] {
		t.Fatalf("GitHub took\n%s", strings.Join(r.github.took, "\n"))
	}
}

func TestNothingOfAProjectIsFiledWhenItCannotStart(t *testing.T) {
	r := newProjectRig(t, outcomePlan())
	r.srv.ProjectStarts = nil
	var no refusalBody
	r.post(t, "/start", `{}`, http.StatusServiceUnavailable, &no)
	if no.Error != "start_unavailable" || len(r.github.took) != 0 {
		t.Fatalf("a broker that starts no project says %+v, GitHub took %q", no, r.github.took)
	}
}

// Someone looks at the page while it files: a press answers after a few seconds, says how far it is, and the next
// one goes on.
func TestAStartOfAProjectGoesOnPressAfterPress(t *testing.T) {
	r := newProjectRig(t, outcomePlan())
	r.github.before = func(string) error { r.now = r.now.Add(2 * time.Second); return nil }
	for press, want := range []struct {
		filed int
		text  string
	}{{1, "2 of 4 filed"}, {3, "4 of 4 filed. Linking them."}, {3, ""}} {
		var got handoffStartResponse
		r.post(t, "/start", `{}`, http.StatusCreated, &got)
		if got.More != (want.text != "") || got.Text != want.text || len(got.Issues) != want.filed {
			t.Fatalf("press %d says more = %v, %q, issues %+v, want %q and %d", press+1, got.More, got.Text, got.Issues, want.text, want.filed)
		}
	}
	if !slices.Equal(r.github.took, wholeStart) {
		t.Fatalf("GitHub took\n%s", strings.Join(r.github.took, "\n"))
	}
}

// One request has 25 seconds: links that need more are cut short, and the next call adds the rest.
func TestAStartOfAProjectCutsItsLinksShort(t *testing.T) {
	r := newProjectRig(t, outcomePlan())
	r.github.before = func(call string) error {
		if strings.HasPrefix(call, "link ") {
			r.now = r.now.Add(time.Hour)
			time.Sleep(20 * time.Millisecond)
		} else if strings.HasPrefix(call, "file acme/docs") {
			r.now = r.now.Add(startWork - 10*time.Millisecond)
		}
		return nil
	}
	if _, data, text := r.agent(t, true); data["more"] != true || !slices.Equal(r.github.took, wholeStart[:5]) {
		t.Fatalf("links cut short by the time say %v\n%s\nGitHub took %q", data, text, r.github.took)
	}
}

func TestAStartIntoAnExistingProjectFilesNoUmbrella(t *testing.T) {
	plan := outcomePlan()
	delete(plan, "newProject")
	plan["project"] = projectSSO
	r := newProjectRig(t, plan)
	r.github.last["acme/app"] = 101
	var got handoffStartResponse
	r.post(t, "/start", `{}`, http.StatusCreated, &got)
	want := slices.Clone(wholeStart[1:])
	for i := 3; i < len(want); i++ {
		want[i] = strings.Replace(want[i], "acme/app#101", "Acme/app#412", 1)
	}
	if !slices.Equal(r.github.took, want) {
		t.Fatalf("GitHub took\n%s\nwant\n%s", strings.Join(r.github.took, "\n"), strings.Join(want, "\n"))
	}
	if got.Project == nil || got.Project.Issue != 412 {
		t.Fatalf("project = %+v", got.Project)
	}
}

// What the developer's own gh filed is linked with the rest. The broker never starts it: a number that a caller
// names says nothing of the issue's text.
func TestAStartOfAProjectLinksWhatTheTerminalFiled(t *testing.T) {
	r := newProjectRig(t, outcomePlan())
	var told handoffCheckResponse
	r.post(t, "/filed", `{"slice":1,"issue":42}`, http.StatusOK, &told)
	r.github.last["acme/app"] = 100
	var got handoffStartResponse
	r.post(t, "/start", `{}`, http.StatusCreated, &got)
	want := slices.Delete(slices.Clone(wholeStart), 1, 2)
	want[3] = strings.ReplaceAll(want[3], "acme/app#102", "acme/app#42")
	want[4] = "start acme/app#101: [acme/web#1 acme/docs#1], up to $18.70, as tok-dev"
	if !slices.Equal(r.github.took, want) {
		t.Fatalf("GitHub took\n%s\nwant\n%s", strings.Join(r.github.took, "\n"), strings.Join(want, "\n"))
	}
}

// Even when every slice was filed by hand (len(begin) == 0), startInProject still links them once the
// umbrella or any remaining slice is filed.
func TestAStartLinksAllHandFiledIssuesWhenNoneToStart(t *testing.T) {
	r := newProjectRig(t, outcomePlan())
	for _, tc := range []struct{ slice, issue int }{{1, 42}, {2, 7}, {3, 9}} {
		var told handoffCheckResponse
		r.post(t, "/filed", fmt.Sprintf(`{"slice":%d,"issue":%d}`, tc.slice, tc.issue), http.StatusOK, &told)
	}
	var checked handoffCheckResponse
	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &checked)
	st := &planStart{
		id:      r.id,
		by:      authn.Principal{ID: "human:dev", Sub: "dev", AccessToken: "tok-dev"},
		login:   "dev",
		plan:    checked.Plan,
		draft:   handoffDraft{Repository: checked.Repository, WholePlans: true, Approval: checked.Approval},
		toFile:  checked.Plan.Issues,
		filed:   map[int]int{1: 42, 2: 7, 3: 9},
		toStart: map[int]bool{},
		work:    startWork,
	}
	got, no := r.srv.startInProject(t.Context(), st)
	if no != nil {
		t.Fatalf("startInProject refused: %+v", no)
	}
	want := []string{
		"file acme/app#101 Ship the importer [maku:project]",
		"link acme/app#101: acme/app#42; acme/web#7 after acme/app#42; acme/docs#9 after acme/app#42, acme/web#7",
	}
	if !slices.Equal(r.github.took, want) || got.Link != projectLinked {
		t.Fatalf("GitHub took %q (link=%q), want %q", r.github.took, got.Link, want)
	}
}

func TestAHalfStartedProjectSaysSo(t *testing.T) {
	r := newProjectRig(t, outcomePlan())
	r.github.before = func(call string) error {
		if call == wholeStart[5] {
			return errors.New("the factory is down")
		}
		return nil
	}
	var no refusalBody
	r.post(t, "/start", `{}`, http.StatusServiceUnavailable, &no)
	var checked handoffCheckResponse
	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &checked)
	want := []handoffFiled{
		{Index: 1, Issue: 102, URL: "https://github.com/acme/app/issues/102", ToStart: true},
		{Index: 2, Repository: "acme/web", Issue: 1, URL: "https://github.com/acme/web/issues/1", ToStart: true},
		{Index: 3, Repository: "acme/docs", Issue: 1, URL: "https://github.com/acme/docs/issues/1", ToStart: true},
	}
	if !slices.Equal(checked.Filed, want) || checked.Project == nil || checked.Project.Issue != 101 {
		t.Fatalf("the check says %+v is filed in %+v, want %+v", checked.Filed, checked.Project, want)
	}
	var changed refusalBody
	r.post(t, "/check?projects=1", `{"outcome":"report"}`, http.StatusConflict, &changed)
	if want := "plan_filed: this plan is filed as #102, web#1 and docs#1 and can no longer change: send a new one"; changed.Message != want {
		t.Fatalf("a change says %q, want %q", changed.Message, want)
	}
}

// A coding agent asks its developer once: when one call is not enough, the next ones go on without a form.
func TestAnAgentGoesOnWithAStartItsDeveloperConfirmed(t *testing.T) {
	r := newProjectRig(t, outcomePlan())
	if res, _, _ := r.agent(t, false); res["resultType"] != "input_required" || len(r.github.took) != 0 {
		t.Fatalf("the first call = %v, GitHub took %q", res, r.github.took)
	}
	r.github.before = func(string) error { r.now = r.now.Add(6 * time.Second); return nil }
	_, data, text := r.agent(t, true)
	if data["more"] != true || data["started"] != false || !strings.Contains(text, "2 of 3 issues are filed: #102 and web#1.") {
		t.Fatalf("a call that ran out of time = %v\n%s", data, text)
	}
	if _, data, text = r.agent(t, false); data["started"] != true || data["more"] != nil || !slices.Equal(once(r.github.took), wholeStart) {
		t.Fatalf("the last call = %v\n%s\nGitHub took %q", data, text, r.github.took)
	}
	if _, _, text = r.agent(t, false); !strings.Contains(text, "This plan is filed already: #102, web#1 and docs#1. Nothing was filed again.") {
		t.Fatalf("on a started plan: %s", text)
	}
}

// The factory starts an issue on the text that it has on GitHub, and the person approved the plan's. Whoever changed
// one between the two stops the Start, and the project's page is where its new text is approved.
func TestAnIssueChangedBeforeItsStartStopsIt(t *testing.T) {
	for _, tc := range []struct {
		name       string
		edited     string
		deaf       error
		status     int
		code, says string
	}{
		{"changed", "acme/web#1", nil, http.StatusConflict, "edited_issue",
			"web#1 was changed on GitHub after it was filed, so it is not what you approved. Read it there, then start the project from its page."},
		{"GitHub does not say", "", errors.New("github is down"), http.StatusServiceUnavailable, "start_failed", "GitHub did not answer. Start again."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newProjectRig(t, outcomePlan())
			r.github.edited, r.github.deaf = tc.edited, tc.deaf
			var no refusalBody
			r.post(t, "/start", `{}`, tc.status, &no)
			if no.Error != tc.code || no.Message != "Every issue is filed and linked, and nothing is started: "+tc.says {
				t.Fatalf("the start says %+v", no)
			}
			if !slices.Equal(r.github.took, wholeStart[:5]) {
				t.Fatalf("GitHub took\n%s", strings.Join(r.github.took, "\n"))
			}
		})
	}
}

func TestAStartThatTheFactoryRefusesSaysWhy(t *testing.T) {
	for reason, want := range map[string]struct {
		status int
		code   string
		says   string
	}{
		"project_paused": {http.StatusConflict, "project_paused", "someone paused the project. Resume it on its page, then start again."},
		"projects_full":  {http.StatusConflict, "projects_full", "this factory follows 20 open projects at most, and has them. Close one, then start again."},
		"brand_new":      {http.StatusServiceUnavailable, "start_failed", "the factory refused it (brand_new). Start again."},
	} {
		t.Run(reason, func(t *testing.T) {
			r := newProjectRig(t, outcomePlan())
			r.github.before = func(call string) error {
				if strings.HasPrefix(call, "start ") {
					return runrequest.ErrRefused{Status: http.StatusConflict, Reason: reason}
				}
				return nil
			}
			var no refusalBody
			r.post(t, "/start", `{}`, want.status, &no)
			if no.Error != want.code || no.Message != "Every issue is filed and linked, and nothing is started: "+want.says {
				t.Fatalf("the start says %+v", no)
			}
		})
	}
}
