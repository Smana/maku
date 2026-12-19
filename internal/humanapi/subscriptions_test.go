// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

type fakeSubStore struct {
	mu   sync.Mutex
	rows map[string]store.Subscription // key: principal|kind|id
	err  error
}

func newFakeSubStore() *fakeSubStore {
	return &fakeSubStore{rows: map[string]store.Subscription{}}
}

func subKey(principal, kind, id string) string { return principal + "|" + kind + "|" + id }

func (f *fakeSubStore) UpsertSubscription(_ context.Context, sub store.Subscription) (store.Subscription, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return store.Subscription{}, f.err
	}
	sub.UpdatedAt = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	f.rows[subKey(sub.Principal, sub.TargetKind, sub.TargetID)] = sub
	return sub, nil
}

func (f *fakeSubStore) DeleteSubscription(_ context.Context, principal, kind, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return false, f.err
	}
	k := subKey(principal, kind, id)
	_, ok := f.rows[k]
	delete(f.rows, k)
	return ok, nil
}

func (f *fakeSubStore) SubscriptionsFor(_ context.Context, principal string) ([]store.Subscription, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := []store.Subscription{}
	for _, s := range f.rows {
		if s.Principal == principal {
			out = append(out, s)
		}
	}
	return out, nil
}

func subsOn(f *fakeSubStore) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) { s.Subscriptions = f }
}

func doReq(t *testing.T, e env, method, path, body string, h http.Header) (int, string) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, e.ts.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = h.Clone()
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestSubscriptionRoutesAndMetrics(t *testing.T) {
	exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(t.Context()) }()
	m, err := metrics.New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}

	subs := newFakeSubStore()
	projs := &fakeProjects{items: []factoryv1.Project{
		testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen, testMember("Smana/a", 413, "open", roomID)),
		testProject(projectOld, "Smana/secret", 99, factoryv1.ProjectOpen, testMember("Smana/secret", 100, "open", roomB)),
	}}
	w := world(map[string][]string{"Smana/a": {"dev1"}})
	e := setup(t, w.option(), projectsOn(projs), subsOn(subs), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Metrics = m
		s.Rooms = roomClient(t, repoRoom(roomID, "Smana/a"), repoRoom(roomB, "Smana/secret"))
	})

	// Follow readable room.
	code, body := doReq(t, e, http.MethodPut, "/api/subscriptions/room/"+roomID, `{"mode":"follow"}`, header("dev1"))
	if code != http.StatusOK {
		t.Fatalf("PUT room follow = %d %s, want 200", code, body)
	}
	var res struct {
		Kind      string    `json:"kind"`
		ID        string    `json:"id"`
		Mode      string    `json:"mode"`
		UpdatedAt time.Time `json:"updatedAt"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatalf("decode response: %v (%s)", err, body)
	}
	if res.Kind != store.TargetRoom || res.ID != roomID || res.Mode != store.SubFollow || res.UpdatedAt.IsZero() {
		t.Fatalf("unexpected PUT response: %+v", res)
	}

	// Switch room to mute.
	code, body = doReq(t, e, http.MethodPut, "/api/subscriptions/room/"+roomID, `{"mode":"mute"}`, header("dev1"))
	if code != http.StatusOK || !strings.Contains(body, `"mode":"mute"`) {
		t.Fatalf("PUT room mute = %d %s", code, body)
	}

	// Follow readable project.
	code, body = doReq(t, e, http.MethodPut, "/api/subscriptions/project/"+projectSSO, `{"mode":"follow"}`, header("dev1"))
	if code != http.StatusOK || !strings.Contains(body, `"kind":"project"`) {
		t.Fatalf("PUT project follow = %d %s", code, body)
	}

	// Delete room and project subscriptions.
	code, body = doReq(t, e, http.MethodDelete, "/api/subscriptions/room/"+roomID, "", header("dev1"))
	if code != http.StatusNoContent {
		t.Fatalf("DELETE room = %d %s, want 204", code, body)
	}
	code, body = doReq(t, e, http.MethodDelete, "/api/subscriptions/project/"+projectSSO, "", header("dev1"))
	if code != http.StatusNoContent {
		t.Fatalf("DELETE project = %d %s, want 204", code, body)
	}

	// Verify unreadable and missing targets return 404 on both PUT and DELETE (never leaking existence).
	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
		want   int
	}{
		{"unreadable room PUT", http.MethodPut, "/api/subscriptions/room/" + roomB, `{"mode":"follow"}`, http.StatusNotFound},
		{"unreadable room DELETE", http.MethodDelete, "/api/subscriptions/room/" + roomB, "", http.StatusNotFound},
		{"missing room PUT", http.MethodPut, "/api/subscriptions/room/zzzzzzzz", `{"mode":"follow"}`, http.StatusNotFound},
		{"missing room DELETE", http.MethodDelete, "/api/subscriptions/room/zzzzzzzz", "", http.StatusNotFound},
		{"unreadable project PUT", http.MethodPut, "/api/subscriptions/project/" + projectOld, `{"mode":"follow"}`, http.StatusNotFound},
		{"unreadable project DELETE", http.MethodDelete, "/api/subscriptions/project/" + projectOld, "", http.StatusNotFound},
		{"missing project PUT", http.MethodPut, "/api/subscriptions/project/zzzzzzzz", `{"mode":"follow"}`, http.StatusNotFound},
		{"invalid kind", http.MethodPut, "/api/subscriptions/repo/" + roomID, `{"mode":"follow"}`, http.StatusBadRequest},
		{"invalid id", http.MethodPut, "/api/subscriptions/room/BAD-ID!", `{"mode":"follow"}`, http.StatusBadRequest},
		{"invalid mode", http.MethodPut, "/api/subscriptions/room/" + roomID, `{"mode":"watch"}`, http.StatusBadRequest},
		{"unknown body field", http.MethodPut, "/api/subscriptions/room/" + roomID, `{"mode":"follow","extra":1}`, http.StatusBadRequest},
		{"invalid id DELETE", http.MethodDelete, "/api/subscriptions/room/BAD-ID!", "", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, b := doReq(t, e, tc.method, tc.path, tc.body, header("dev1"))
			if got != tc.want {
				t.Fatalf("%s %s = %d %q, want %d", tc.method, tc.path, got, b, tc.want)
			}
		})
	}

	// Verify rooms_subscriptions_total scraped as maku_rooms_subscriptions_total.
	rec := httptest.NewRecorder()
	exp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	scraped := rec.Body.String()
	for _, want := range []string{
		`maku_rooms_subscriptions_total{action="follow",target="room"} 1`,
		`maku_rooms_subscriptions_total{action="mute",target="room"} 1`,
		`maku_rooms_subscriptions_total{action="delete",target="room"} 1`,
		`maku_rooms_subscriptions_total{action="follow",target="project"} 1`,
		`maku_rooms_subscriptions_total{action="delete",target="project"} 1`,
	} {
		if !strings.Contains(scraped, want+"\n") {
			t.Errorf("metrics missing %s\n%s", want, scraped)
		}
	}
}

type sponsoredHumanAuth struct{ p authn.Principal }

func (a sponsoredHumanAuth) Authenticate(*http.Request) (authn.Principal, error) { return a.p, nil }

func TestSubscriptionRefusesSponsoredAndUnavailableStore(t *testing.T) {
	t.Run("sponsored principal refused", func(t *testing.T) {
		subs := newFakeSubStore()
		sp := authn.Principal{Kind: envelope.ActorHuman, ID: "human:bot", Sub: "bot", Groups: []string{"agents-admin"},
			Sponsored: true, Expiry: time.Now().Add(time.Hour)}
		e := setup(t, subsOn(subs), func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.Humans = sponsoredHumanAuth{p: sp}
		})
		for _, method := range []string{http.MethodPut, http.MethodDelete} {
			code, _ := doReq(t, e, method, "/api/subscriptions/room/"+roomID, `{"mode":"follow"}`, http.Header{})
			if code != http.StatusForbidden {
				t.Fatalf("sponsored %s = %d, want 403", method, code)
			}
		}
	})

	t.Run("store nil returns 503", func(t *testing.T) {
		e := setup(t)
		code, _ := doReq(t, e, http.MethodPut, "/api/subscriptions/room/"+roomID, `{"mode":"follow"}`, admin("boss"))
		if code != http.StatusServiceUnavailable {
			t.Fatalf("nil store PUT = %d, want 503", code)
		}
	})

	t.Run("store error on following=1 returns 503", func(t *testing.T) {
		subs := newFakeSubStore()
		subs.err = errors.New("db down")
		e := setup(t, subsOn(subs))
		code, _ := get(t, e, "/api/rooms?following=1", admin("boss"))
		if code != http.StatusServiceUnavailable {
			t.Fatalf("GET /api/rooms?following=1 with store error = %d, want 503", code)
		}
	})
}

func TestRoomListFollowingFilterAndAuthorAndProjects(t *testing.T) {
	const (
		roomInProj     = "aaaaaaaa"
		roomMutedInPrj = "bbbbbbbb"
		roomFollowed   = "cccccccc"
		roomOther      = "dddddddd"
		roomSecret     = "eeeeeeee"
		roomHostile    = "ffffffff"
	)
	subs := newFakeSubStore()
	projs := &fakeProjects{items: []factoryv1.Project{
		testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
			testMember("Smana/a", 413, "open", roomInProj),
			testMember("Smana/a", 414, "open", roomMutedInPrj),
			testMember("Smana/secret", 415, "open", roomSecret),
		),
	}}
	w := world(map[string][]string{"Smana/a": {"dev1"}})

	rProj := repoRoom(roomInProj, "Smana/a")
	rProj.Status.Task = &v1alpha1.TaskStatus{Phase: "Running", Issue: 413, IssueTitle: "In project", IssueAuthor: "issue-author", LabelledBy: "alice"}

	rMuted := repoRoom(roomMutedInPrj, "Smana/a")
	rMuted.Status.Task = &v1alpha1.TaskStatus{Phase: "Running", Issue: 414, IssueTitle: "Muted in project", IssueAuthor: "bob"}

	rFollow := repoRoom(roomFollowed, "Smana/a")
	rFollow.Status.Task = &v1alpha1.TaskStatus{Phase: "Running", Issue: 416, IssueTitle: "Direct follow", IssueAuthor: "carol"}

	rOther := repoRoom(roomOther, "Smana/a")
	rOther.Status.Task = &v1alpha1.TaskStatus{Phase: "Running", Issue: 417, IssueTitle: "Unfollowed", IssueAuthor: "dave"}

	rSecret := repoRoom(roomSecret, "Smana/secret")
	rSecret.Status.Task = &v1alpha1.TaskStatus{Phase: "Running", Issue: 415, IssueTitle: "Secret", IssueAuthor: "eve"}

	rHostile := repoRoom(roomHostile, "Smana/a")
	rHostile.Status.Task = &v1alpha1.TaskStatus{Phase: "Running", Issue: 418, IssueTitle: "Hostile author", LabelledBy: "bad\nlogin", IssueAuthor: "also bad"}

	e := setup(t, w.option(), projectsOn(projs), subsOn(subs), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Rooms = roomClient(t, rProj, rMuted, rFollow, rOther, rSecret, rHostile)
	})

	// Seed subscriptions for human:dev1: follow projectSSO, follow roomFollowed, mute roomMutedInPrj,
	// plus a stale direct follow on roomSecret (unreadable by dev1).
	for _, sub := range []store.Subscription{
		{Principal: "human:dev1", TargetKind: store.TargetProject, TargetID: projectSSO, Mode: store.SubFollow},
		{Principal: "human:dev1", TargetKind: store.TargetRoom, TargetID: roomFollowed, Mode: store.SubFollow},
		{Principal: "human:dev1", TargetKind: store.TargetRoom, TargetID: roomMutedInPrj, Mode: store.SubMute},
		{Principal: "human:dev1", TargetKind: store.TargetRoom, TargetID: roomSecret, Mode: store.SubFollow},
	} {
		if _, err := subs.UpsertSubscription(t.Context(), sub); err != nil {
			t.Fatal(err)
		}
	}

	// Full GET /api/rooms checks Author derivation and Following flag.
	allRows := rowsFor(t, e, "", header("dev1"))
	byID := map[string]roomRow{}
	for _, r := range allRows {
		byID[r.ID] = r
	}
	if byID[roomInProj].Author != "alice" || !byID[roomInProj].Following {
		t.Fatalf("roomInProj = %+v, want author=alice following=true", byID[roomInProj])
	}
	if byID[roomMutedInPrj].Author != "bob" || byID[roomMutedInPrj].Following {
		t.Fatalf("roomMutedInPrj = %+v, want author=bob following=false", byID[roomMutedInPrj])
	}
	if byID[roomFollowed].Author != "carol" || !byID[roomFollowed].Following {
		t.Fatalf("roomFollowed = %+v, want author=carol following=true", byID[roomFollowed])
	}
	if byID[roomOther].Author != "dave" || byID[roomOther].Following {
		t.Fatalf("roomOther = %+v, want author=dave following=false", byID[roomOther])
	}
	if byID[roomHostile].Author != "" {
		t.Fatalf("hostile author not stripped: %q", byID[roomHostile].Author)
	}
	if _, leaked := byID[roomSecret]; leaked {
		t.Fatalf("unreadable roomSecret leaked into room list")
	}

	// GET /api/rooms?following=1 returns only roomInProj and roomFollowed (never muted or secret).
	followedRows := rowsFor(t, e, "?following=1", header("dev1"))
	gotIDs := roomIDs(followedRows)
	slices.Sort(gotIDs)
	wantIDs := []string{roomInProj, roomFollowed}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("GET /api/rooms?following=1 = %v, want %v", gotIDs, wantIDs)
	}

	// GET /api/projects/{id} carries Member.Author and View.Following.
	code, body := get(t, e, "/api/projects/"+projectSSO, header("dev1"))
	if code != http.StatusOK {
		t.Fatalf("GET /api/projects/%s = %d %s", projectSSO, code, body)
	}
	var view projectwire.View
	if err := json.Unmarshal([]byte(body), &view); err != nil {
		t.Fatal(err)
	}
	if !view.Following {
		t.Fatalf("project view Following = false, want true")
	}
	if len(view.Groups) != 1 || len(view.Groups[0].Members) != 2 {
		t.Fatalf("unexpected groups: %+v", view.Groups)
	}
	if view.Groups[0].Members[0].Author != "alice" || view.Groups[0].Members[1].Author != "bob" {
		t.Fatalf("project member authors = (%q, %q), want (alice, bob)",
			view.Groups[0].Members[0].Author, view.Groups[0].Members[1].Author)
	}

	// GET /api/projects index carries Row.Following.
	code, body = get(t, e, "/api/projects", header("dev1"))
	if code != http.StatusOK {
		t.Fatalf("GET /api/projects = %d %s", code, body)
	}
	var projRows []projectwire.Row
	if err := json.Unmarshal([]byte(body), &projRows); err != nil {
		t.Fatal(err)
	}
	if len(projRows) != 1 || !projRows[0].Following {
		t.Fatalf("GET /api/projects rows = %+v, want 1 row with Following=true", projRows)
	}
}

func TestAdHocRoomAuthorAndSnapshotFollowing(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"dev1"}})
	subs := newFakeSubStore()
	r := repoRoom(roomID, "Smana/a")
	r.Spec.Owner = "human:dev1"
	e := setup(t, w.option(), subsOn(subs), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Rooms = roomClient(t, r)
	})

	// Prime dev1's cached GitHub login via a normal room read, then follow the room.
	code, body := doReq(t, e, http.MethodPut, "/api/subscriptions/room/"+roomID, `{"mode":"follow"}`, header("dev1"))
	if code != http.StatusOK {
		t.Fatalf("PUT room follow = %d %s", code, body)
	}

	// Ad-hoc room (Task == nil) falls back to the owner's cached GitHub login.
	code, body = get(t, e, "/api/rooms", header("dev1"))
	if code != http.StatusOK {
		t.Fatalf("GET /api/rooms = %d %s", code, body)
	}
	var rows []roomRow
	if err := json.Unmarshal([]byte(body), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Author != "dev1" || !rows[0].Following {
		t.Fatalf("ad-hoc row = %+v, want Author=dev1 Following=true", rows)
	}

	// WebSocket FrameState snapshot carries both Author and Following for /r/{id}.
	after := int64(10)
	c := dial(t, e, "dev1", hello(&after, 0))
	f := readRaw(t, c)
	if f.Type != wire.FrameState || f.Snapshot == nil {
		t.Fatalf("first frame = %+v, want FrameState with snapshot", f)
	}
	if f.Snapshot.Author != "dev1" || !f.Snapshot.Following {
		t.Fatalf("snapshot = (author=%q, following=%v), want (dev1, true)", f.Snapshot.Author, f.Snapshot.Following)
	}
}
