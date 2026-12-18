// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
)

// projectFar is an open project whose umbrella is in another GitHub owner than the plans'.
const projectFar = "n5h7c4sb"

// fakeProjectLinker records each link as "<token> <project> <umbrella>#<n> <repository>#<n>" and
// fails the issues fail names.
type fakeProjectLinker struct {
	mu    sync.Mutex
	calls []string
	fail  map[int]error
}

func (f *fakeProjectLinker) LinkProjectMember(_ context.Context, token string, m runrequest.ProjectMember) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("%s %s %s#%d %s#%d", token, m.Project, m.UmbrellaRepository, m.UmbrellaIssue, m.Repository, m.Issue))
	return f.fail[m.Issue]
}

func (f *fakeProjectLinker) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// handoffProjects is an open project on Smana/a#412, a closed one on Smana/a#300 and an open one
// on Other/x#5.
func handoffProjects() *fakeProjects {
	return &fakeProjects{items: []factoryv1.Project{
		testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen),
		testProject(projectOld, "Smana/a", 300, factoryv1.ProjectClosed),
		testProject(projectFar, "Other/x", 5, factoryv1.ProjectOpen),
	}}
}

// handoffProjectEnv plans drafts on Smana/ai-native-ref, which dev, dev2 and dev3 write. dev
// reads and writes the umbrellas' repositories; dev3 reads Smana/a and cannot write it, so sees
// its projects and adds to none; dev2 reads neither, so no project is visible to dev2.
func handoffProjectEnv(t *testing.T, links *fakeProjectLinker, opts ...option) (env, *memHandoffStore) {
	t.Helper()
	st := newMemHandoffStore()
	w := world(map[string][]string{"Smana/a": {"dev", "dev3"}, "Other/x": {"dev"}})
	w.set(func() {
		w.writes = map[string][]string{
			"smana/ai-native-ref": {"dev", "dev2", "dev3"}, "Smana/ai-native-ref": {"dev", "dev2", "dev3"},
			"Smana/a": {"dev"}, "Other/x": {"dev"},
		}
	})
	base := []option{mcpOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(st), w.option(),
		projectsOn(handoffProjects()),
		func(s *Server, _ *fanout.Hub, _ *hubView) { s.StartDefault, s.ProjectLinks = true, links }}
	return setup(t, append(base, opts...)...), st
}

// asUser is user's MCP caller with a token of their own, which the factory's link route needs.
func asUser(user string) http.Header { return viaRoomctl(user, "X-Test-Token", "tok-"+user) }

func draftInto(project string) map[string]any {
	args := map[string]any{
		"repository": "Smana/ai-native-ref",
		"issues":     []map[string]any{{"title": "intake: slice 1", "body": featureDraftBody}},
	}
	if project != "" {
		args["project"] = project
	}
	return args
}

func TestHandoffResolvesItsProjectBeforeAnythingIsStored(t *testing.T) {
	for _, tc := range []struct {
		name    string
		h       http.Header
		project string
		refused string // the refusal's code; "" is a stored handoff into projectSSO
	}{
		{"the id", asUser("dev"), projectSSO, ""},
		{"owner/name#N, in another case", asUser("dev"), "smana/A#412", ""},
		{"the umbrella's URL", asUser("dev"), "https://github.com/Smana/a/issues/412", ""},
		{"a project that does not exist", asUser("dev"), "aaaaaaaa", "project_unknown"},
		{"an umbrella that is no project", asUser("dev"), "Smana/a#999", "project_unknown"},
		{"a project the caller may not see", asUser("dev2"), projectSSO, "project_unknown"},
		{"a project the caller may not see, by its umbrella", asUser("dev2"), "Smana/a#412", "project_unknown"},
		{"a closed project", asUser("dev"), projectOld, "project_closed"},
		{"a closed project the caller may not see", asUser("dev2"), projectOld, "project_unknown"},
		{"a project the caller sees and cannot write", asUser("dev3"), projectSSO, "project_read_only"},
		{"a closed project the caller sees and cannot write is closed first", asUser("dev3"), projectOld, "project_closed"},
		{"an admin with no GitHub write on the umbrella's repository", viaRoomctl("boss", "X-Test-Admin", "1", "X-Test-Token", "tok-boss"), projectSSO, "project_read_only"},
		{"a project of another owner", asUser("dev"), projectFar, "project_other_owner"},
		{"a spelling that is none", asUser("dev"), "SSO for tenants", "invalid_arguments"},
		{"a caller with no token of their own", viaRoomctl("dev"), projectSSO, "project_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, st := handoffProjectEnv(t, &fakeProjectLinker{})
			got := call(t, e, tc.h, "handoff", draftInto(tc.project))
			if tc.refused != "" {
				if !got.isError || !strings.HasPrefix(got.text, tc.refused+":") {
					t.Fatalf("got %+v, want %s", got, tc.refused)
				}
				if rows := st.all(); len(rows) != 0 {
					t.Fatalf("a refused project stored %d handoffs", len(rows))
				}
				return
			}
			var out handoffResult
			if got.isError || json.Unmarshal(got.structured, &out) != nil {
				t.Fatalf("handoff: %s", got.text)
			}
			want := handoffProject{ID: projectSSO, Title: "Project 412", URL: "https://github.com/Smana/a/issues/412", Repository: "Smana/a", Issue: 412}
			if out.Project == nil || *out.Project != want {
				t.Fatalf("project %+v, want %+v", out.Project, want)
			}
			// The text names the project by ids only: its title is GitHub's text.
			if !strings.Contains(got.text, "Project: Smana/a#412 ("+projectSSO+")") || strings.Contains(got.text, "Project 412") {
				t.Fatalf("text:\n%s", got.text)
			}
			rows := st.all()
			if len(rows) != 1 || !strings.Contains(string(rows[0].Args), `"project":"`+projectSSO+`"`) {
				t.Fatalf("stored %+v", rows)
			}
		})
	}
}

// Unknown, invisible and switched off are one answer, word for word.
func TestAnUnknownAndAnInvisibleProjectReadAlike(t *testing.T) {
	e, _ := handoffProjectEnv(t, &fakeProjectLinker{})
	off, _ := handoffProjectEnv(t, &fakeProjectLinker{}, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Projects = nil })
	unknown := call(t, e, asUser("dev2"), "handoff", draftInto("aaaaaaaa"))
	for name, got := range map[string]toolCall{
		"invisible":            call(t, e, asUser("dev2"), "handoff", draftInto(projectSSO)),
		"invisible and closed": call(t, e, asUser("dev2"), "handoff", draftInto(projectOld)),
		"the view is off":      call(t, off, asUser("dev"), "handoff", draftInto(projectSSO)),
	} {
		if !got.isError || got.text != unknown.text {
			t.Errorf("%s: %q, want %q", name, got.text, unknown.text)
		}
	}
	if !strings.HasPrefix(unknown.text, "project_unknown:") {
		t.Fatalf("unknown: %q", unknown.text)
	}
}

func TestASponsoredHandoffNamesNoProject(t *testing.T) {
	st := newMemHandoffStore()
	e := setup(t, mcpOn, withSponsored(sponsoredP), actorOn(&actLog{}), withHandoffs(st), projectsOn(handoffProjects()),
		func(s *Server, _ *fanout.Hub, _ *hubView) { s.ProjectLinks = &fakeProjectLinker{} })
	got := call(t, e, bearer("slack-app"), "handoff", map[string]any{"text": "the install link in the README is dead",
		"on_behalf_of": "slack:T01ABC/U02DEF", "project": projectSSO})
	if !got.isError || !strings.HasPrefix(got.text, "project_unknown:") {
		t.Fatalf("got %+v", got)
	}
	if rows := st.all(); len(rows) != 0 {
		t.Fatalf("stored %d handoffs", len(rows))
	}
}

// Seeing a project is not adding to it. The refusal names the umbrella's repository to a caller
// who reads it already; one who cannot read it gets the unknown project's answer, word for word.
func TestHandoffIntoAProjectNeedsWriteOnItsUmbrella(t *testing.T) {
	e, st := handoffProjectEnv(t, &fakeProjectLinker{})
	seen := call(t, e, asUser("dev3"), "handoff", draftInto(projectSSO))
	if want := "project_read_only: you can see this project but cannot add to it: you need write access to Smana/a"; !seen.isError || !strings.HasPrefix(seen.text, want) {
		t.Fatalf("got %+v, want %q", seen, want)
	}
	unseen := call(t, e, asUser("dev2"), "handoff", draftInto(projectSSO))
	unknown := call(t, e, asUser("dev2"), "handoff", draftInto("aaaaaaaa"))
	if !unseen.isError || unseen.text != unknown.text || !strings.HasPrefix(unseen.text, "project_unknown:") {
		t.Fatalf("invisible %q, unknown %q", unseen.text, unknown.text)
	}
	if rows := st.all(); len(rows) != 0 {
		t.Fatalf("stored %d handoffs", len(rows))
	}
	// The pages and the filters ask for read alone: dev3 still filters the room list by the project.
	if got := call(t, e, asUser("dev3"), "rooms_list", map[string]any{"project": projectSSO}); got.isError {
		t.Fatalf("rooms_list: %+v", got)
	}
}

// The write is asked again at every check: a handoff begun with it is refused once it is gone,
// and nothing is filed.
func TestHandoffCheckRefusesOnceTheUmbrellaIsReadOnly(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"dev"}})
	w.set(func() {
		w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}, "Smana/ai-native-ref": {"dev"}, "Smana/a": {"dev"}}
	})
	links := &fakeProjectLinker{}
	e, st := handoffProjectEnv(t, links, w.option()) // this world replaces the env's own
	if began := call(t, e, asUser("dev"), "handoff", draftInto(projectSSO)); began.isError {
		t.Fatalf("handoff: %s", began.text)
	}
	rows := st.all()
	if len(rows) != 1 {
		t.Fatalf("stored %d handoffs", len(rows))
	}
	// dev keeps read and loses write on the umbrella's repository; the caches lapse.
	w.set(func() { w.now = w.now.Add(10 * time.Minute); w.writes["Smana/a"] = nil })
	check := call(t, e, asUser("dev"), "handoff_check", map[string]any{"id": rows[0].ID})
	if !check.isError || !strings.HasPrefix(check.text, "project_read_only:") {
		t.Fatalf("check: %+v", check)
	}
	if got := links.seen(); len(got) != 0 {
		t.Fatalf("linked %v", got)
	}
}

// With no repository argument the plan picks the one served repository: the owner is checked
// once the plan knows it, and again by every check of the stored handoff.
func TestHandoffChecksTheOwnerOnceThePlanHasARepository(t *testing.T) {
	e, st := handoffProjectEnv(t, &fakeProjectLinker{})
	args := draftInto(projectFar)
	delete(args, "repository")
	got := call(t, e, asUser("dev"), "handoff", args)
	if !got.isError || !strings.HasPrefix(got.text, "project_other_owner:") {
		t.Fatalf("got %+v", got)
	}
	rows := st.all()
	if len(rows) != 1 {
		t.Fatalf("stored %d handoffs, want the one the refusal came after", len(rows))
	}
	check := call(t, e, asUser("dev"), "handoff_check", map[string]any{"id": rows[0].ID})
	if !check.isError || !strings.HasPrefix(check.text, "project_other_owner:") {
		t.Fatalf("check: %+v", check)
	}
}

func TestHandoffCheckResolvesTheProjectAgain(t *testing.T) {
	e, _ := handoffProjectEnv(t, &fakeProjectLinker{})
	began := call(t, e, asUser("dev"), "handoff", draftInto(projectSSO))
	var out handoffResult
	if began.isError || json.Unmarshal(began.structured, &out) != nil {
		t.Fatalf("handoff: %s", began.text)
	}
	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
		req.Header = header("dev", "X-Test-Token", "tok-dev").Clone()
		rec := httptest.NewRecorder()
		e.srv.Routes().ServeHTTP(rec, req)
		return rec
	}

	check := call(t, e, asUser("dev"), "handoff_check", map[string]any{"id": out.ID})
	var checked handoffChecked
	if check.isError || json.Unmarshal(check.structured, &checked) != nil || checked.Project == nil || checked.Project.ID != projectSSO {
		t.Fatalf("check: %s %+v", check.text, checked.Project)
	}
	if rec := post("/api/handoffs/"+out.ID+"/check", `{}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"project":{"id":"`+projectSSO+`"`) {
		t.Fatalf("HTTP check: %d %s", rec.Code, rec.Body.String())
	}
	// A continuation carries no project of its own: the stored one stands.
	if got := call(t, e, asUser("dev"), "handoff", map[string]any{"id": out.ID, "acceptRest": true, "project": projectOld}); !got.isError ||
		!strings.HasPrefix(got.text, "invalid_arguments:") {
		t.Fatalf("a continuation with project: %+v", got)
	}

	// The umbrella is closed between the handoff and its check.
	e.srv.Projects = &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectClosed)}}
	if got := call(t, e, asUser("dev"), "handoff_check", map[string]any{"id": out.ID}); !got.isError || !strings.HasPrefix(got.text, "project_closed:") {
		t.Fatalf("check after the close: %+v", got)
	}
	if rec := post("/api/handoffs/"+out.ID+"/check", `{}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"error":"project_closed"`) {
		t.Fatalf("HTTP check after the close: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/handoffs/"+out.ID+"/start", `{}`); rec.Code != http.StatusConflict {
		t.Fatalf("HTTP start after the close: %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandoffRouteCodesAProjectRefusal(t *testing.T) {
	e, _ := handoffProjectEnv(t, &fakeProjectLinker{})
	post := func(h http.Header, body map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/handoffs", strings.NewReader(string(raw)))
		req.Header = h.Clone()
		rec := httptest.NewRecorder()
		e.srv.Routes().ServeHTTP(rec, req)
		return rec
	}
	dev := header("dev", "X-Test-Token", "tok-dev")
	for _, tc := range []struct {
		name    string
		h       http.Header
		project string
		code    int
		want    string
	}{
		{"created with its project", dev, projectSSO, http.StatusOK, `"project":{"id":"` + projectSSO + `"`},
		{"unknown", dev, "aaaaaaaa", http.StatusNotFound, `"error":"project_unknown"`},
		{"closed", dev, projectOld, http.StatusConflict, `"error":"project_closed"`},
		{"another owner", dev, projectFar, http.StatusBadRequest, `"error":"project_other_owner"`},
		{"seen, and not writable", header("dev3", "X-Test-Token", "tok-dev3"), projectSSO, http.StatusForbidden, `"error":"project_read_only"`},
		{"no token of the caller's own", header("dev"), projectSSO, http.StatusServiceUnavailable, `"error":"project_unavailable"`},
		{"a spelling that is none", dev, "SSO for tenants", http.StatusBadRequest, `"error":"invalid_arguments"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := post(tc.h, draftInto(tc.project))
			if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("got %d %s, want %d with %s", rec.Code, rec.Body.String(), tc.code, tc.want)
			}
		})
	}
}

// intake_plan shares handoff's stored arguments, and files into no project.
func TestIntakePlanTakesNoProject(t *testing.T) {
	e, _ := handoffProjectEnv(t, &fakeProjectLinker{})
	_, err := e.srv.intakePlanTool(t.Context(), authn.Principal{Kind: envelope.ActorHuman, ID: "human:dev", Sub: "dev"},
		json.RawMessage(`{"text":"the install link is dead","project":"`+projectSSO+`"}`))
	if err == nil || !strings.HasPrefix(err.Error(), "invalid_arguments:") {
		t.Fatalf("got %v", err)
	}
}

// Text handoff (CLI `maku start --project`, Web `/?new=1&into=`, MCP `handoff({text, project})`)
// resolves the project once and delegates planning to executeIntakePlan without tripping
// intake_plan's rejection of a project argument.
func TestHandoffTextIntoProjectPlansThroughExecuteIntakePlan(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"dev"}})
	w.set(func() {
		w.writes = map[string][]string{
			"smana/ai-native-ref": {"dev"},
			"Smana/ai-native-ref": {"dev"},
			"Smana/a":             {"dev"},
		}
	})
	e, _ := handoffProjectEnv(t, &fakeProjectLinker{},
		intakeOption(t, func(_ *fakeIntake, in *Intake) { in.MaxRounds = 3 }),
		w.option(),
	)
	body := `{"text":"the install link is dead","repository":"smana/ai-native-ref","project":"` + projectSSO + `"}`
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/handoffs", strings.NewReader(body))
	req.Header.Set("X-Test-User", "dev")
	req.Header.Set("X-Test-Token", "tok-dev")
	rec := httptest.NewRecorder()
	e.srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"project":{"id":"`+projectSSO+`"`) {
		t.Fatalf("got %d %s, want 200 with project %s", rec.Code, rec.Body.String(), projectSSO)
	}
}

func TestTheWebStartLinksEachIssueUnderTheProject(t *testing.T) {
	twoSlices := func(project string) string {
		args := draftInto(project)
		args["issues"] = []map[string]any{
			{"title": "intake: slice 1", "body": featureDraftBody},
			{"title": "intake: slice 2", "body": featureDraftBody, "dependsOn": []int{1}},
		}
		raw, _ := json.Marshal(args)
		return string(raw)
	}
	for _, tc := range []struct {
		name      string
		project   string
		fail      map[int]error
		wantLinks []string // each filed issue's link
		wantCalls []string
	}{
		{name: "both linked", project: projectSSO, wantLinks: []string{"linked", "linked"},
			wantCalls: []string{
				"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#101",
				"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#102",
			}},
		{name: "a failed link leaves the issue filed", project: projectSSO,
			fail:      map[int]error{102: runrequest.ErrRefused{Status: http.StatusBadGateway, Reason: "link_failed"}},
			wantLinks: []string{"linked", "project_link_failed"},
			wantCalls: []string{
				"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#101",
				"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#102",
			}},
		{name: "no project, no link", project: "", wantLinks: []string{"", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			links := &fakeProjectLinker{fail: tc.fail}
			starter, starts := &fakeIssueStarter{}, &fakeHandoffStarts{}
			e, _ := handoffProjectEnv(t, links, func(s *Server, _ *fanout.Hub, _ *hubView) {
				s.IssueStarter, s.HandoffStarts = starter, starts
			})
			post := func(path, body string) *httptest.ResponseRecorder {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
				req.Header = header("dev", "X-Test-Token", "tok-dev").Clone()
				rec := httptest.NewRecorder()
				e.srv.Routes().ServeHTTP(rec, req)
				return rec
			}
			created := post("/api/handoffs", twoSlices(tc.project))
			var c handoffCreateResponse
			if created.Code != http.StatusOK || json.Unmarshal(created.Body.Bytes(), &c) != nil || c.ID == "" {
				t.Fatalf("create: %d %s", created.Code, created.Body.String())
			}
			rec := post("/api/handoffs/"+c.ID+"/start", `{}`)
			var started handoffStartResponse
			if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &started) != nil || len(started.Issues) != 2 {
				t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
			}
			if len(starter.reqs) != 2 || len(starts.recs) != 2 {
				t.Fatalf("filed %d, recorded %d, want 2 each", len(starter.reqs), len(starts.recs))
			}
			got := []string{started.Issues[0].Link, started.Issues[1].Link}
			if !slices.Equal(got, tc.wantLinks) || started.Link != tc.wantLinks[0] {
				t.Fatalf("links %v (first %q), want %v", got, started.Link, tc.wantLinks)
			}
			if calls := links.seen(); !slices.Equal(calls, tc.wantCalls) {
				t.Fatalf("calls %v, want %v", calls, tc.wantCalls)
			}
			if tc.project == "" {
				if started.Project != nil || strings.Contains(rec.Body.String(), `"link"`) || strings.Contains(rec.Body.String(), `"project"`) {
					t.Fatalf("a handoff without project names one: %s", rec.Body.String())
				}
				return
			}
			if started.Project == nil || started.Project.URL != "https://github.com/Smana/a/issues/412" {
				t.Fatalf("project %+v", started.Project)
			}
		})
	}
}

func TestHandoffLink(t *testing.T) {
	links := &fakeProjectLinker{fail: map[int]error{102: runrequest.ErrRefused{Status: http.StatusBadGateway, Reason: "link_failed"}}}
	e, _ := handoffProjectEnv(t, links)
	begin := func(project string) string {
		t.Helper()
		got := call(t, e, asUser("dev"), "handoff", draftInto(project))
		var out handoffResult
		if got.isError || json.Unmarshal(got.structured, &out) != nil {
			t.Fatalf("handoff: %s", got.text)
		}
		return out.ID
	}
	into, plain := begin(projectSSO), begin("")

	got := call(t, e, asUser("dev"), "handoff_link", map[string]any{"id": into, "issues": []int{101, 102}})
	var res handoffLinks
	if got.isError || json.Unmarshal(got.structured, &res) != nil {
		t.Fatalf("handoff_link: %s", got.text)
	}
	want := []handoffLinkIssue{{Issue: 101, Link: "linked"}, {Issue: 102, Link: "project_link_failed"}}
	if res.Project == nil || res.Project.ID != projectSSO || res.Repository != "smana/ai-native-ref" || !slices.Equal(res.Issues, want) {
		t.Fatalf("got %+v", res)
	}
	if got.text != "#101: linked\n#102: project_link_failed" {
		t.Fatalf("text %q", got.text)
	}
	if calls := links.seen(); !slices.Equal(calls, []string{
		"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#101",
		"tok-dev " + projectSSO + " Smana/a#412 smana/ai-native-ref#102",
	}) {
		t.Fatalf("calls %v", calls)
	}

	for _, tc := range []struct {
		name string
		h    http.Header
		args map[string]any
		want string
	}{
		{"a handoff that names no project", asUser("dev"), map[string]any{"id": plain, "issues": []int{101}}, "invalid_arguments:"},
		{"another person's handoff", asUser("dev2"), map[string]any{"id": into, "issues": []int{101}}, "handoff_expired:"},
		{"no issue", asUser("dev"), map[string]any{"id": into, "issues": []int{}}, "invalid_arguments:"},
		{"six issues", asUser("dev"), map[string]any{"id": into, "issues": []int{1, 2, 3, 4, 5, 6}}, "invalid_arguments:"},
		{"an issue number that is none", asUser("dev"), map[string]any{"id": into, "issues": []int{0}}, "invalid_arguments:"},
		{"an issue named twice", asUser("dev"), map[string]any{"id": into, "issues": []int{7, 7}}, "invalid_arguments:"},
		{"a repository of the caller's choosing", asUser("dev"), map[string]any{"id": into, "issues": []int{7}, "repository": "Other/x"}, "invalid_arguments:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := len(links.seen())
			got := call(t, e, tc.h, "handoff_link", tc.args)
			if !got.isError || !strings.HasPrefix(got.text, tc.want) {
				t.Fatalf("got %+v, want %s", got, tc.want)
			}
			if after := len(links.seen()); after != before {
				t.Fatalf("a refused call linked %d issues", after-before)
			}
		})
	}

	// The tool is the relay's own: no list names it.
	_, listed := rpc(t, e, asUser("dev"), "tools/list", map[string]any{})
	if raw, _ := json.Marshal(listed); strings.Contains(string(raw), "handoff_link") {
		t.Fatal("handoff_link is listed")
	}
}

func TestHandoffLinksRoute(t *testing.T) {
	links := &fakeProjectLinker{}
	e, _ := handoffProjectEnv(t, links)
	began := call(t, e, asUser("dev"), "handoff", draftInto(projectSSO))
	var out handoffResult
	if began.isError || json.Unmarshal(began.structured, &out) != nil {
		t.Fatalf("handoff: %s", began.text)
	}
	post := func(h http.Header, id, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/handoffs/"+id+"/links", strings.NewReader(body))
		req.Header = h.Clone()
		rec := httptest.NewRecorder()
		e.srv.Routes().ServeHTTP(rec, req)
		return rec
	}
	dev := header("dev", "X-Test-Token", "tok-dev")
	rec := post(dev, out.ID, `{"issues":[101]}`)
	var res handoffLinks
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &res) != nil ||
		!slices.Equal(res.Issues, []handoffLinkIssue{{Issue: 101, Link: "linked"}}) || res.Project == nil {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	for _, tc := range []struct {
		name string
		h    http.Header
		id   string
		body string
		code int
		want string
	}{
		{"another person's handoff", header("dev2", "X-Test-Token", "tok-dev2"), out.ID, `{"issues":[101]}`, http.StatusNotFound, `"error":"handoff_expired"`},
		{"an unknown field", dev, out.ID, `{"issues":[101],"repository":"Other/x"}`, http.StatusBadRequest, `"error":"invalid_arguments"`},
		{"no issue", dev, out.ID, `{}`, http.StatusBadRequest, `"error":"invalid_arguments"`},
		{"a caller with no token of their own", header("dev"), out.ID, `{"issues":[101]}`, http.StatusServiceUnavailable, `"error":"project_unavailable"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rec := post(tc.h, tc.id, tc.body); rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("got %d %s, want %d with %s", rec.Code, rec.Body.String(), tc.code, tc.want)
			}
		})
	}
}
