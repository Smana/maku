// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/projectview"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/summary"
)

// fakeProjects is the factory's Project objects, as projectview.Source reads them.
type fakeProjects struct {
	mu    sync.Mutex
	items []factoryv1.Project
	err   error
	lists int
}

func (f *fakeProjects) List(context.Context) ([]factoryv1.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	if f.err != nil {
		return nil, f.err
	}
	return f.items, nil
}

func (f *fakeProjects) Get(_ context.Context, id string) (factoryv1.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return factoryv1.Project{}, f.err
	}
	for i := range f.items {
		if f.items[i].Name == id {
			return f.items[i], nil
		}
	}
	return factoryv1.Project{}, projectview.ErrNoProject
}

func (f *fakeProjects) listed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists
}

func projectsOn(f *fakeProjects) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) { s.Projects = f }
}

const (
	projectSSO = "k3f7a2qz" // open, its umbrella on Smana/a
	projectOld = "m4g7b3ra" // closed, its umbrella on Smana/a
)

func testMember(repo string, issue int32, state string, tasks ...string) factoryv1.ProjectMember {
	n := strconv.Itoa(int(issue))
	m := factoryv1.ProjectMember{Repository: repo, Issue: issue, Title: "member " + n,
		URL: "https://github.com/" + repo + "/issues/" + n, State: state}
	for _, name := range tasks {
		m.Tasks = append(m.Tasks, factoryv1.ProjectTask{Name: name, CostMicroUSD: 1_500_000})
	}
	return m
}

func testProject(id, repo string, issue int32, state string, members ...factoryv1.ProjectMember) factoryv1.Project {
	n := strconv.Itoa(int(issue))
	at := metav1.NewTime(time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC))
	return factoryv1.Project{ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: namespace},
		Spec: factoryv1.ProjectSpec{Repository: repo, Issue: issue},
		Status: factoryv1.ProjectStatus{Title: "Project " + n, URL: "https://github.com/" + repo + "/issues/" + n,
			State: state, ObservedAt: &at, Members: members}}
}

// ssoProjects is an open project whose members' rooms are A (Smana/a, closed issue) and B
// (Smana/b, open issue), and a closed project with one member and no room.
func ssoProjects() *fakeProjects {
	return &fakeProjects{items: []factoryv1.Project{
		testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
			testMember("Smana/a", 413, "closed", roomID),
			testMember("Smana/b", 7, "open", roomB)),
		testProject(projectOld, "Smana/a", 300, factoryv1.ProjectClosed,
			testMember("Smana/a", 301, "closed")),
	}}
}

// ssoEnv serves rooms A, B and C and f's projects: dev1 reads Smana/a, dev2 reads Smana/b.
func ssoEnv(t *testing.T, f *fakeProjects, opts ...option) (env, *gitHubWorld) {
	t.Helper()
	w := world(map[string][]string{"Smana/a": {"dev1"}, "Smana/b": {"dev2"}})
	return setup(t, append([]option{abc(t), w.option(), projectsOn(f)}, opts...)...), w
}

func projectRows(t *testing.T, e env, q string, h http.Header) []projectwire.Row {
	t.Helper()
	code, body := get(t, e, "/api/projects"+q, h)
	var rows []projectwire.Row
	if code != http.StatusOK || json.Unmarshal([]byte(body), &rows) != nil {
		t.Fatalf("GET /api/projects%s: %d %s", q, code, body)
	}
	return rows
}

func TestProjectsIndexFiltersPerViewer(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects())
	sso := projectwire.Row{ID: projectSSO, Title: "Project 412", URL: "https://github.com/Smana/a/issues/412",
		Repository: "Smana/a", Issue: 412, State: "open", Repositories: 2, Progress: projectwire.Progress{Done: 1, Total: 2}, Open: 1}
	ssoForDev1 := sso
	ssoForDev1.Repositories, ssoForDev1.Progress, ssoForDev1.Open = 1, projectwire.Progress{Done: 1, Total: 1}, 0
	old := projectwire.Row{ID: projectOld, Title: "Project 300", URL: "https://github.com/Smana/a/issues/300",
		Repository: "Smana/a", Issue: 300, State: "closed", Repositories: 1, Progress: projectwire.Progress{Done: 1, Total: 1}}
	for _, tc := range []struct {
		name string
		h    http.Header
		q    string
		want []projectwire.Row
	}{
		{"an admin sees every member", admin("boss"), "", []projectwire.Row{sso}},
		{"a member counts the repositories they read", header("dev1"), "", []projectwire.Row{ssoForDev1}},
		{"no read on the umbrella's repository hides the project", header("dev2"), "", []projectwire.Row{}},
		{"closed=1 adds the closed projects after the open ones", admin("boss"), "?closed=1", []projectwire.Row{sso, old}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := projectRows(t, e, tc.q, tc.h); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// The count is the room list's: the split proposal on splitRoom waits on a maintainer.
func TestProjectsIndexCountsWhatNeedsTheViewer(t *testing.T) {
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
		testMember("Smana/a", 2238, "open", splitRoom), testMember("Smana/a", 50, "open", roomC))}}
	e := setup(t, needsWorld(t, nil), projectsOn(f))
	rows := projectRows(t, e, "", admin("dev"))
	if len(rows) != 1 || rows[0].NeedsYou != 1 || rows[0].Open != 2 {
		t.Fatalf("%+v", rows)
	}
}

func projectsCapability(t *testing.T, e env) bool {
	t.Helper()
	code, body := get(t, e, "/api/install", admin("boss"))
	var got struct {
		Capabilities struct {
			Projects *bool `json:"projects"`
		} `json:"capabilities"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil || got.Capabilities.Projects == nil {
		t.Fatalf("GET /api/install: %d %s", code, body)
	}
	return *got.Capabilities.Projects
}

func TestProjectsAreServedOnlyWhileOn(t *testing.T) {
	ui := func(s *Server, _ *fanout.Hub, _ *hubView) { s.UI = assetsFS() }
	on := setup(t, ui, projectsOn(ssoProjects()))
	off := setup(t, ui)
	if !projectsCapability(t, on) || projectsCapability(t, off) {
		t.Fatal("capabilities.projects must follow the wired source")
	}
	for _, path := range []string{"/projects", "/projects/" + projectSSO, "/plans/mfrggzdfmztwq2lknnwg23tpoa"} {
		if code, _, body := getUI(t, on.ts, path); code != http.StatusOK || body != "<html>" {
			t.Errorf("on, %s: %d %q", path, code, body)
		}
		if code, _, _ := getUI(t, off.ts, path); code != http.StatusNotFound {
			t.Errorf("off, %s: %d", path, code)
		}
	}
	if code, _ := get(t, off, "/api/projects", admin("boss")); code != http.StatusNotFound {
		t.Errorf("off, the API: %d", code)
	}
}

func TestProjectsUnavailableIsA503(t *testing.T) {
	e, _ := ssoEnv(t, &fakeProjects{err: errors.New("apiserver down")})
	if code, body := get(t, e, "/api/projects", admin("boss")); code != http.StatusServiceUnavailable || body != "projects unavailable\n" {
		t.Fatalf("%d %q", code, body)
	}
}

func TestProjectListIsReadOncePerTTL(t *testing.T) {
	f := ssoProjects()
	var mu sync.Mutex
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	e, _ := ssoEnv(t, f, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	})
	projectRows(t, e, "", admin("boss"))
	projectRows(t, e, "", header("dev1"))
	if got := f.listed(); got != 1 {
		t.Fatalf("two reads inside the TTL listed %d times", got)
	}
	mu.Lock()
	now = now.Add(projectsTTL)
	mu.Unlock()
	projectRows(t, e, "", admin("boss"))
	if got := f.listed(); got != 2 {
		t.Fatalf("a read past the TTL listed %d times", got)
	}
}

// projectPage is GET /api/projects/{id} for h: the view, its raw keys and the status.
func projectPage(t *testing.T, e env, id string, h http.Header) (projectwire.View, map[string]json.RawMessage, int) {
	t.Helper()
	code, body := get(t, e, "/api/projects/"+id, h)
	var view projectwire.View
	keys := map[string]json.RawMessage{}
	if code == http.StatusOK && (json.Unmarshal([]byte(body), &view) != nil || json.Unmarshal([]byte(body), &keys) != nil) {
		t.Fatalf("GET /api/projects/%s: %d %s", id, code, body)
	}
	return view, keys, code
}

// issueOf is view's member repo#issue, as its steps list it.
func issueOf(t *testing.T, view projectwire.View, repo string, issue int) projectwire.Member {
	t.Helper()
	for _, s := range view.Steps {
		for _, m := range s.Members {
			if m.Repository == repo && m.Issue == issue {
				return m
			}
		}
	}
	t.Fatalf("no step lists %s#%d: %+v", repo, issue, view.Steps)
	return projectwire.Member{}
}

func groupNames(v projectwire.View) string {
	names := []string{}
	for _, g := range v.Groups {
		names = append(names, g.Repository)
	}
	return strings.Join(names, ",")
}

func TestProjectPageFiltersPerViewer(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects())
	t.Run("an admin reads every group and the cost", func(t *testing.T) {
		view, _, code := projectPage(t, e, projectSSO, admin("boss"))
		if code != http.StatusOK || view.Schema != projectwire.Schema || view.ID != projectSSO || groupNames(view) != "Smana/a,Smana/b" ||
			view.Progress != (projectwire.Progress{Done: 1, Total: 2}) || view.Restricted != 0 ||
			view.CostMicroUSD == nil || *view.CostMicroUSD != 3_000_000 {
			t.Fatalf("%d %+v", code, view)
		}
		if a, b := view.Groups[0].Members[0], view.Groups[1].Members[0]; a.Room != roomID || b.Room != roomB {
			t.Fatalf("rooms %q %q", a.Room, b.Room)
		}
	})
	t.Run("a member's unreadable repository is a count, and the cost is withheld", func(t *testing.T) {
		view, keys, code := projectPage(t, e, projectSSO, header("dev1"))
		if code != http.StatusOK || groupNames(view) != "Smana/a" || view.Restricted != 1 ||
			view.Progress != (projectwire.Progress{Done: 1, Total: 1}) {
			t.Fatalf("%d %+v", code, view)
		}
		if _, has := keys["costMicroUSD"]; has {
			t.Fatal("the cost must be absent while a member is restricted")
		}
	})
	for name, tc := range map[string]struct {
		id string
		h  http.Header
	}{
		"no read on the umbrella's repository": {projectSSO, header("dev2")},
		"a project that does not exist":        {"aaaaaaaa", admin("boss")},
		"an id that is no id":                  {"NOPE", admin("boss")},
	} {
		t.Run(name, func(t *testing.T) {
			if code, body := get(t, e, "/api/projects/"+tc.id, tc.h); code != http.StatusNotFound || body != "no such project\n" {
				t.Fatalf("%d %q", code, body)
			}
		})
	}
}

// A member's status is the room list's row status for the same caller, never a second computation.
func TestProjectMembersCarryTheRoomRowsStatus(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects(), func(s *Server, _ *fanout.Hub, _ *hubView) {
		b := repoRoom(roomB, "Smana/b")
		b.Status.Task = &v1alpha1.TaskStatus{Phase: "Queued", Issue: 7}
		s.Rooms = roomClient(t, repoRoom(roomID, "Smana/a"), b)
	})
	var want *rowStatus
	for _, r := range rowsFor(t, e, "", admin("boss")) {
		if r.ID == roomB {
			want = r.Status
		}
	}
	if want == nil {
		t.Fatal("the fixture's queued room has no status line")
	}
	view, _, code := projectPage(t, e, projectSSO, admin("boss"))
	if code != http.StatusOK {
		t.Fatalf("%d", code)
	}
	got := issueOf(t, view, "Smana/b", 7).Status
	if got == nil || got.Kind != want.Kind || got.Icon != want.Icon || got.Text != want.Text {
		t.Fatalf("member status %+v, the row's is %+v", got, want)
	}
}

// F7: a member whose task waits links to its room, which exists from the start, and says what it waits for.
func TestAProjectMemberThatWaitsLinksToItsRoom(t *testing.T) {
	waits := testMember("Smana/a", 413, "open", roomID)
	waits.Tasks[0].Waiting = true
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen, waits)}}
	e, _ := ssoEnv(t, f, func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Rooms = roomClient(t, waitingRoom(v, roomID, "Smana/a"))
	})
	view, _, code := projectPage(t, e, projectSSO, admin("boss"))
	if code != http.StatusOK {
		t.Fatalf("%d", code)
	}
	m := issueOf(t, view, "Smana/a", 413)
	if m.Reason != projectwire.ReasonBlocked || m.Room != roomID || m.Status == nil || m.Status.Text != "Waits for #12" || m.Status.Kind != summary.KindWaiting {
		t.Fatalf("room %q, status %+v", m.Room, m.Status)
	}
	if code, body := get(t, e, "/api/rooms/"+m.Room+"/summary", admin("boss")); code != http.StatusOK || !strings.Contains(body, `"waitsFor":{"issue":12`) {
		t.Fatalf("the room behind the link: %d %s", code, body)
	}
}

// What a member asks of the caller is the room list's: the split proposal on splitRoom waits on a maintainer.
func TestAProjectMembersNeedIsItsRoomRows(t *testing.T) {
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
		testMember("Smana/a", 2238, "open", splitRoom))}}
	e := setup(t, needsWorld(t, nil), projectsOn(f))
	view, _, _ := projectPage(t, e, projectSSO, admin("dev"))
	m := issueOf(t, view, "Smana/a", 2238)
	want := projectwire.Need{Room: splitRoom, Kind: summary.NeedPlanConfirmation, ID: "2238", Label: "Review", Text: "Say whether to split the task"}
	if m.Reason != projectwire.ReasonNeedsYou || m.Need == nil || *m.Need != want {
		t.Fatalf("%s, %+v, want %+v", m.Reason, m.Need, want)
	}
}

// A blocker outside the project, and the pull request that did the work in another repository, are named to a
// viewer who reads their repository and to nobody else.
func TestProjectPageNamesOnlyWhatTheViewerReads(t *testing.T) {
	done, waits := testMember("Smana/a", 413, "closed"), testMember("Smana/a", 414, "open")
	done.Work = factoryv1.WorkDone
	done.PullRequests = []factoryv1.ProjectPullRequest{{Repository: "Smana/b", Number: 91, State: "merged", URL: "https://github.com/Smana/b/pull/91"}}
	waits.BlockedBy = []factoryv1.ProjectBlocker{{Repository: "Smana/b", Issue: 90}}
	waits.Tasks = []factoryv1.ProjectTask{{Name: "d2k9x4mf", Waiting: true}}
	w := world(map[string][]string{"Smana/a": {"dev1", "dev2"}, "Smana/b": {"dev2"}})
	e := setup(t, abc(t), w.option(), projectsOn(&fakeProjects{items: []factoryv1.Project{
		testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen, done, waits)}}))
	for name, tc := range map[string]struct {
		h             http.Header
		merged, waits string
		links         int
	}{
		"who reads both":             {header("dev2"), "Merged in b#91", "Waits for b#90", 1},
		"who reads the umbrella's":   {header("dev1"), "Closed as completed", "Waits for an issue you can't see", 0},
		"an admin, who is not asked": {admin("boss"), "Merged in b#91", "Waits for b#90", 1},
	} {
		t.Run(name, func(t *testing.T) {
			view, _, _ := projectPage(t, e, projectSSO, tc.h)
			d, m := issueOf(t, view, "Smana/a", 413), issueOf(t, view, "Smana/a", 414)
			if d.Status.Text != tc.merged || m.Status.Text != tc.waits || len(d.PullRequests) != tc.links {
				t.Errorf("%q, %q, links %+v", d.Status.Text, m.Status.Text, d.PullRequests)
			}
		})
	}
}

// Whoever may push a tag to the repository is asked to release it, on the index as on the page. Anyone else who
// reads it is told that a release is missing, and so is an admin when GitHub cannot say what they may do.
func TestAReleaseIsAskedOfWhoMayPushATag(t *testing.T) {
	waits := testMember("Smana/a", 414, "open")
	waits.Tasks = []factoryv1.ProjectTask{{Name: "h2k9x4mb", Waiting: true}}
	waits.BlockedBy = []factoryv1.ProjectBlocker{{Repository: "Smana/b", Issue: 90, Work: factoryv1.WorkDone, Release: &factoryv1.ProjectRelease{State: factoryv1.ReleaseWaiting}}}
	for name, tc := range map[string]struct {
		h     http.Header
		down  bool
		title string // the release's, empty for none
		asked bool
	}{
		"who writes it":                        {h: header("writer"), title: "You release b", asked: true},
		"who reads it, and writes another":     {h: header("reader"), title: "b needs a release"},
		"an admin who writes it":               {h: admin("writer"), title: "You release b", asked: true},
		"an admin who does not":                {h: admin("boss"), title: "b needs a release"},
		"an admin, and GitHub does not answer": {h: admin("writer"), down: true, title: "b needs a release"},
		"an admin with no GitHub account":      {h: admin("unlinked"), title: "b needs a release"},
		"who does not read it is told of none": {h: header("dev1")},
	} {
		t.Run(name, func(t *testing.T) {
			w := world(map[string][]string{"Smana/a": {"writer", "reader", "dev1"}, "Smana/b": {"writer", "reader"}}, "unlinked")
			w.writes, w.down = map[string][]string{"Smana/a": {"reader"}, "Smana/b": {"writer"}}, tc.down
			e := setup(t, abc(t), w.option(), projectsOn(&fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen, waits)}}))
			view, _, _ := projectPage(t, e, projectSSO, tc.h)
			var got projectwire.Release
			for _, r := range view.Steps[0].Releases {
				got = r
			}
			asks := 0
			if tc.asked {
				asks = 1
			}
			if got.Title != tc.title || (got.Need != "") != tc.asked || view.NeedsYou != asks {
				t.Errorf("%d need them, %+v", view.NeedsYou, got)
			}
			if rows := projectRows(t, e, "", tc.h); rows[0].NeedsYou != asks {
				t.Errorf("the index says %d, want %d", rows[0].NeedsYou, asks)
			}
		})
	}
}

func TestProjectPageFailsClosed(t *testing.T) {
	t.Run("an access check that cannot run is a 503 naming no repository", func(t *testing.T) {
		e, w := ssoEnv(t, ssoProjects())
		w.set(func() { w.down = true })
		if code, body := get(t, e, "/api/projects/"+projectSSO, header("dev1")); code != http.StatusServiceUnavailable || body != reasonAccessUnverified+"\n" {
			t.Fatalf("%d %q", code, body)
		}
		if rows := projectRows(t, e, "", header("dev1")); len(rows) != 0 {
			t.Fatalf("the index must hide what it cannot verify: %+v", rows)
		}
	})
	t.Run("objects that cannot be read are a 503", func(t *testing.T) {
		e, _ := ssoEnv(t, &fakeProjects{err: errors.New("apiserver down")})
		if code, body := get(t, e, "/api/projects/"+projectSSO, admin("boss")); code != http.StatusServiceUnavailable || body != "projects unavailable\n" {
			t.Fatalf("%d %q", code, body)
		}
	})
}

func roomIDs(rows []roomRow) []string {
	ids := []string{}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestRoomRowsNameTheirProject(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects())
	for _, tc := range []struct {
		name  string
		h     http.Header
		rooms []string
		want  map[string]string // room id to project id
	}{
		{"an admin sees it on both rooms", admin("boss"), []string{roomID, roomB, roomC}, map[string]string{roomID: projectSSO, roomB: projectSSO}},
		{"a member sees it on the rooms they read", header("dev1"), []string{roomID}, map[string]string{roomID: projectSSO}},
		{"no read on the umbrella: the room is listed, its project is not", header("dev2"), []string{roomB}, map[string]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := rowsFor(t, e, "", tc.h)
			if got := roomIDs(rows); !slices.Equal(got, tc.rooms) {
				t.Fatalf("rooms %v, want %v", got, tc.rooms)
			}
			got := map[string]string{}
			for _, r := range rows {
				if r.Project != nil {
					got[r.ID] = r.Project.ID
					if r.Project.Title != "Project 412" {
						t.Errorf("title %q", r.Project.Title)
					}
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("projects %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRoomsProjectFilter(t *testing.T) {
	on, _ := ssoEnv(t, ssoProjects())
	off := setup(t, abc(t), w0().option())
	for _, tc := range []struct {
		name string
		e    env
		id   string
		h    http.Header
		want []string
	}{
		{"the rooms of the project's members", on, projectSSO, admin("boss"), []string{roomID, roomB}},
		{"only the members the caller reads", on, projectSSO, header("dev1"), []string{roomID}},
		{"a project the caller may not see lists nothing", on, projectSSO, header("dev2"), []string{}},
		{"an unknown project lists nothing", on, "aaaaaaaa", admin("boss"), []string{}},
		{"a project whose members have no room lists nothing", on, projectOld, admin("boss"), []string{}},
		{"with the view off, a project names no room", off, projectSSO, admin("boss"), []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := roomIDs(rowsFor(t, tc.e, "?project="+tc.id, tc.h)); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// The closed view keeps a project's ended rooms: the factory deleted their Room objects, and the
// Project still names their tasks.
func TestTheClosedListKeepsAProjectsRooms(t *testing.T) {
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
		testMember("Smana/a", 2740, "closed", closedRoom))}}
	e, _ := ssoEnv(t, f, func(s *Server, _ *fanout.Hub, _ *hubView) { s.FactoryPrincipal = "system:factory" })
	closedLog(e.log, envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}, "Smana/a")
	rows := rowsFor(t, e, "?closed=1&project="+projectSSO, header("dev1"))
	if len(rows) != 1 || rows[0].ID != closedRoom || rows[0].Project == nil || rows[0].Project.ID != projectSSO {
		t.Fatalf("%+v", rows)
	}
	if rows := rowsFor(t, e, "?closed=1&project=aaaaaaaa", header("dev1")); len(rows) != 0 {
		t.Fatalf("an unknown project lists %+v", rows)
	}
	if rows := rowsFor(t, e, "?closed=1", header("dev1")); len(rows) != 1 || rows[0].Project == nil {
		t.Fatalf("the unfiltered closed view must name the project too: %+v", rows)
	}
}

func TestNeedsProjectFilter(t *testing.T) {
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
		testMember("Smana/a", 2238, "open", splitRoom))}}
	e := setup(t, needsOn, needsWorld(t, nil), projectsOn(f))
	for _, tc := range []struct {
		name string
		q    string
		want []string
	}{
		{"no filter: every room's needs", "", []string{"26zfnuxm/plan_confirmation/2238", "3kq7x2ma/merge/2239"}},
		{"a project: the needs of its members' rooms", "?project=" + projectSSO, []string{"26zfnuxm/plan_confirmation/2238"}},
		{"an unknown project: nothing, and no error", "?project=aaaaaaaa", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, code := needsOf(t, e, tc.q, admin("dev"))
			if keys := needKeys(got.Items); code != http.StatusOK || !slices.Equal(keys, tc.want) {
				t.Fatalf("%d %v, want %v", code, keys, tc.want)
			}
		})
	}
}

// summaryProject is the project GET /api/rooms/{id}/summary names for h.
func summaryProject(t *testing.T, e env, room string, h http.Header) *projectwire.Ref {
	t.Helper()
	code, body := get(t, e, "/api/rooms/"+room+"/summary", h)
	var got struct {
		Status struct {
			Project *projectwire.Ref `json:"project"`
		} `json:"status"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("summary of %s: %d %s", room, code, body)
	}
	return got.Status.Project
}

func TestSummaryNamesTheRoomsProject(t *testing.T) {
	// elsewhere: room A's issue sits under an umbrella on Smana/b, which dev1 cannot read.
	elsewhere := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/b", 9, factoryv1.ProjectOpen,
		testMember("Smana/a", 413, "open", roomID))}}
	for _, tc := range []struct {
		name string
		f    *fakeProjects
		h    http.Header
		want *projectwire.Ref
	}{
		{"a reader of the umbrella's repository", ssoProjects(), header("dev1"), &projectwire.Ref{ID: projectSSO, Title: "Project 412"}},
		{"an admin", elsewhere, admin("boss"), &projectwire.Ref{ID: projectSSO, Title: "Project 9"}},
		{"a reader of the room who may not see the umbrella", elsewhere, header("dev1"), nil},
		{"a room in no project", &fakeProjects{}, header("dev1"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := ssoEnv(t, tc.f)
			if got := summaryProject(t, e, roomID, tc.h); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	t.Run("with the view off", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		if got := summaryProject(t, setup(t, abc(t), w.option()), roomID, header("dev1")); got != nil {
			t.Fatalf("got %+v", got)
		}
	})
}

func TestRoomsProjectFilterTakesTheThreeSpellings(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects())
	for _, tc := range []struct {
		name    string
		spelled string
		want    []string
	}{
		{"the id", projectSSO, []string{roomID, roomB}},
		{"owner/name#N", "Smana/a#412", []string{roomID, roomB}},
		{"owner/name#N in another case", "smana/A#412", []string{roomID, roomB}},
		{"the umbrella's URL", "https://github.com/Smana/a/issues/412", []string{roomID, roomB}},
		{"another issue of the repository", "Smana/a#413", []string{}},
		{"a spelling that is none names no room", "SSO for tenants", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := rowsFor(t, e, "?project="+url.QueryEscape(tc.spelled), admin("boss"))
			if got := roomIDs(rows); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRoomsListToolFiltersByProject(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects(), mcpOn)
	ids := func(t *testing.T, got toolCall) []string {
		t.Helper()
		var res struct {
			Rooms []roomRow `json:"rooms"`
		}
		if got.isError || json.Unmarshal(got.structured, &res) != nil {
			t.Fatalf("rooms_list: %s", got.text)
		}
		return roomIDs(res.Rooms)
	}
	boss := viaRoomctl("boss", "X-Test-Admin", "1")
	for _, tc := range []struct {
		name string
		h    http.Header
		args map[string]any
		want []string
	}{
		{"no project: every room", boss, map[string]any{}, []string{roomID, roomB, roomC}},
		{"a project by id", boss, map[string]any{"project": projectSSO}, []string{roomID, roomB}},
		{"a project by its umbrella", boss, map[string]any{"project": "Smana/a#412"}, []string{roomID, roomB}},
		{"only the members the caller reads", viaRoomctl("dev1"), map[string]any{"project": projectSSO}, []string{roomID}},
		{"a project the caller may not see lists nothing", viaRoomctl("dev2"), map[string]any{"project": projectSSO}, []string{}},
		{"an unknown project lists nothing", boss, map[string]any{"project": "aaaaaaaa"}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ids(t, call(t, e, tc.h, "rooms_list", tc.args)); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
	bad := call(t, e, boss, "rooms_list", map[string]any{"project": "SSO for tenants"})
	if !bad.isError || bad.code != "invalid_arguments" {
		t.Fatalf("a spelling that is none: %+v", bad)
	}
}

func TestInboxToolFiltersByProject(t *testing.T) {
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
		testMember("Smana/a", 2238, "open", splitRoom))}}
	e := setup(t, mcpOn, needsOn, needsWorld(t, nil), projectsOn(f))
	dev := viaRoomctl("dev", "X-Test-Admin", "1")
	for _, tc := range []struct {
		name string
		args map[string]any
		want []string
	}{
		{"no project: every room's needs", map[string]any{}, []string{"26zfnuxm/plan_confirmation/2238", "3kq7x2ma/merge/2239"}},
		{"a project by id", map[string]any{"project": projectSSO}, []string{"26zfnuxm/plan_confirmation/2238"}},
		{"a project by its umbrella's URL", map[string]any{"project": "https://github.com/Smana/a/issues/412"}, []string{"26zfnuxm/plan_confirmation/2238"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := call(t, e, dev, "inbox", tc.args)
			if got.isError {
				t.Fatalf("inbox: %s", got.text)
			}
			if keys := needKeysOf(t, got); !slices.Equal(keys, tc.want) {
				t.Fatalf("got %v, want %v", keys, tc.want)
			}
		})
	}
	bad := call(t, e, dev, "inbox", map[string]any{"project": "SSO for tenants"})
	if !bad.isError || bad.code != "invalid_arguments" {
		t.Fatalf("a spelling that is none: %+v", bad)
	}
}
