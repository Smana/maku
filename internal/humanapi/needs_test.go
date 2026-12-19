// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

// splitRoom is PR 3's split-proposal room: a task an Escalated scoper bounced with a proposed split (G4).
const splitRoom = "26zfnuxm"

// needsBody is GET /api/needs' answer, as a client reads it (CD28).
type needsBody struct {
	APIVersion string         `json:"apiVersion"`
	Scope      string         `json:"scope"`
	Items      []summary.Need `json:"items"`
	TeamItems  []summary.Need `json:"teamItems"`
	Cursor     string         `json:"cursor"`
	Access     string         `json:"access"`
	Unread     []string       `json:"unread"`
}

// needsOn turns the human door on, as human.needs.enabled does (D4: a switch ships with the code
// that reads it).
func needsOn(s *Server, _ *fanout.Hub, _ *hubView) { s.Needs = true }

// needsFacts is a room's last task facts, as the factory's write lands them in its log.
func needsFacts(room string, seq int64, f envelope.TaskFacts) envelope.Event {
	return envelope.Event{V: 1, Seq: seq, RoomID: room, Type: envelope.StateChanged, TS: time.Now(),
		Payload: envelope.TaskStatePayload(f)}
}

// needsRooms is the fixture behind every /api/needs test: the split proposal on splitRoom (G4), the
// pull request waiting for a maintainer's merge on roomID (CD26), and a room with no task at all — which
// is not unread, it has no news. approval, when set, is a live approval of roomID: the lexically later
// room on purpose, so the list's order across rooms is observable (CD21).
func needsRooms(t *testing.T, approval *store.Approval) option {
	t.Helper()
	return func(s *Server, _ *fanout.Hub, v *hubView) {
		split := repoRoom(splitRoom, "Smana/a")
		split.Status.Task = &v1alpha1.TaskStatus{Phase: "Escalated", Issue: 2238}
		merge := repoRoom(roomID, "Smana/a")
		merge.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 2239}
		if approval != nil {
			target := merge
			if approval.RoomID == roomC {
				c := repoRoom(roomC, "Smana/a")
				c.Status.PendingApprovals = 1
				s.Rooms = roomClient(t, split, merge, c)
				v.approvals = []store.Approval{*approval}
				s.PublicURL = "https://rooms.test"
				v.evs = append(v.evs,
					needsFacts(splitRoom, 1, envelope.TaskFacts{Phase: "Escalated", Reason: "split_proposed",
						Issue: &envelope.IssueFact{Number: 2238, URL: "https://github.com/Smana/a/issues/2238"}}),
					needsFacts(roomID, 11, envelope.TaskFacts{Phase: "AwaitingHuman",
						PR: &envelope.PRFact{Number: 2239, URL: "https://github.com/Smana/a/pull/2239"}}))
				return
			}
			target.Status.PendingApprovals = 1 // the room projects it; the store below holds it
			v.approvals = []store.Approval{*approval}
		}
		s.Rooms = roomClient(t, split, merge, repoRoom(roomC, "Smana/a"))
		s.PublicURL = "https://rooms.test"
		v.evs = append(v.evs,
			needsFacts(splitRoom, 1, envelope.TaskFacts{Phase: "Escalated", Reason: "split_proposed",
				Issue: &envelope.IssueFact{Number: 2238, URL: "https://github.com/Smana/a/issues/2238"}}),
			needsFacts(roomID, 11, envelope.TaskFacts{Phase: "AwaitingHuman",
				PR: &envelope.PRFact{Number: 2239, URL: "https://github.com/Smana/a/pull/2239"}}))
	}
}

// needsWorld is needsRooms, and a GitHub on which dev may write Smana/a: the merge on roomID is theirs
// whether or not they own the room (CD26).
func needsWorld(t *testing.T, approval *store.Approval) option {
	t.Helper()
	w := world(nil)
	w.set(func() { w.writes = map[string][]string{"Smana/a": {"dev"}} })
	gate, rooms := w.option(), needsRooms(t, approval)
	return func(s *Server, h *fanout.Hub, v *hubView) {
		gate(s, h, v)
		rooms(s, h, v)
	}
}

// unreadableFacts is a log whose task facts cannot be read for the rooms named, as a store read that
// fails does: the other rooms' are still read (Review Focus 1).
type unreadableFacts struct {
	*memLog
	rooms map[string]bool
}

func (l unreadableFacts) LastTaskState(ctx context.Context, room string, after int64) (json.RawMessage, error) {
	if l.rooms[room] {
		return nil, errors.New("store down")
	}
	return l.memLog.LastTaskState(ctx, room, after)
}

// unreadableFactsRooms makes those rooms' task facts unreadable, every other read unchanged.
func unreadableFactsRooms(rooms ...string) option {
	return func(s *Server, _ *fanout.Hub, v *hubView) {
		set := map[string]bool{}
		for _, r := range rooms {
			set[r] = true
		}
		s.Log = unreadableFacts{memLog: v.memLog, rooms: set}
	}
}

// needsOf is GET /api/needs+q for h: the answer, and the status it came with.
func needsOf(t *testing.T, e env, q string, h http.Header) (needsBody, int) {
	t.Helper()
	code, body := get(t, e, "/api/needs"+q, h)
	var got needsBody
	if code == http.StatusOK && json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("GET /api/needs%s: %d %s", q, code, body)
	}
	return got, code
}

// needKeys is items' identities, in the order the list gives them (CD21: one order, every surface).
func needKeys(items []summary.Need) []string {
	keys := make([]string, 0, len(items))
	for _, n := range items {
		keys = append(keys, n.Key())
	}
	return keys
}

// CD10: the human door lists the caller's needs across rooms, in the one order, with a cursor.
func TestNeedsAcrossRooms(t *testing.T) {
	e := setup(t, needsOn, needsWorld(t, nil))
	got, code := needsOf(t, e, "", admin("dev"))
	if code != http.StatusOK {
		t.Fatalf("%d", code)
	}
	if got.APIVersion != "needs/v1" {
		t.Errorf("apiVersion %q, want needs/v1", got.APIVersion)
	}
	if keys := needKeys(got.Items); !slices.Equal(keys, []string{"26zfnuxm/plan_confirmation/2238", "3kq7x2ma/merge/2239"}) {
		t.Fatalf("%v", keys)
	}
	if _, err := time.Parse(time.RFC3339, got.Cursor); err != nil {
		t.Errorf("cursor %q is no RFC 3339 instant: %v", got.Cursor, err)
	}
	if len(got.Unread) != 0 || got.Access != accessOK {
		t.Errorf("unread %v, access %q; want none and ok", got.Unread, got.Access)
	}
	if h := accessOfNeeds(t, e, admin("dev")); h != accessOK {
		t.Errorf("%s = %q, want ok", accessHeader, h)
	}
}

// accessOfNeeds is the X-Rooms-Access header GET /api/needs gives h, the header the room list sets.
func accessOfNeeds(t *testing.T, e env, h http.Header) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.ts.URL+"/api/needs", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = h
	r, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/needs: %d", r.StatusCode)
	}
	return r.Header.Get(accessHeader)
}

// A broker with human.needs.enabled off serves no door: the route is not mounted, so it is a 404 like
// any path it does not know.
func TestNeedsRouteFollowsItsSwitch(t *testing.T) {
	e := setup(t, needsWorld(t, nil)) // needsOn left out: the switch is off
	if _, code := needsOf(t, e, "", admin("dev")); code != http.StatusNotFound {
		t.Fatalf("%d, want 404 while human.needs.enabled is off", code)
	}
}

// R13, C18: /api/needs is the human token's door. A sponsored token stays unauthenticated there, as on
// every route but /mcp: the App reads its rooms' needs through its own tool, never through this one
// (CD28: needs_list is the App's door, and TestSponsoredNeedsListIsTheRooms is that side).
func TestNeedsRefusesASponsoredToken(t *testing.T) {
	e := setup(t, needsOn, needsWorld(t, nil), withSponsored(sponsoredP))
	if code, body := get(t, e, "/api/needs", bearer("slack-app")); code != http.StatusUnauthorized {
		t.Fatalf("%d %s, want 401", code, body)
	}
}

// Review Focus 3: a cursor that is not an RFC 3339 instant, or one in the future, is refused — never read
// as everything, and never as nothing: a future cursor would filter every dated item away and answer a
// quiet list nobody is in.
func TestNeedsRefusesAMalformedSince(t *testing.T) {
	e := setup(t, needsOn, needsWorld(t, nil))
	future := e.srv.now().Add(time.Hour).UTC().Format(time.RFC3339)
	for _, since := range []string{"yesterday", "2026-11-04 19:10:00", "9999-99-99T00:00:00Z", future} {
		code, body := get(t, e, "/api/needs?since="+url.QueryEscape(since), admin("dev"))
		if code != http.StatusBadRequest || !strings.Contains(body, "since is an RFC 3339 instant") {
			t.Errorf("%s: %d %s", since, code, body)
		}
	}
}

// Review Focus 1: a room whose facts cannot be read contributes no item, is named in unread, and the other
// rooms still answer. A room with no task is not unread: it has no news to read.
func TestNeedsSaysWhenARoomsStateIsUnread(t *testing.T) {
	e := setup(t, needsOn, needsWorld(t, nil), unreadableFactsRooms(roomID))
	got, code := needsOf(t, e, "", admin("dev"))
	if code != http.StatusOK {
		t.Fatalf("%d", code)
	}
	if keys := needKeys(got.Items); !slices.Equal(keys, []string{"26zfnuxm/plan_confirmation/2238"}) {
		t.Fatalf("%v, want the readable room's item alone", keys)
	}
	if !slices.Equal(got.Unread, []string{roomID}) {
		t.Fatalf("unread %v, want [%s]", got.Unread, roomID)
	}
}

// Phase G5: the one inbox order spans rooms (question, plan, review, blocked, failed), and each
// task appears at most once with its most urgent type.
func TestNeedsOrderSpansRooms(t *testing.T) {
	approval := &store.Approval{ID: "01J9A", RoomID: roomC, Class: "shell", State: "pending",
		RequestedAt: time.Date(2026, 11, 4, 19, 0, 0, 0, time.UTC), ExpiresAt: time.Now().Add(time.Hour)}
	e := setup(t, needsOn, needsWorld(t, approval))
	want := []string{"26zfnuxm/plan_confirmation/2238", "3kq7x2ma/merge/2239", roomC + "/approval/01J9A"}
	got := mustNeeds(t, e, "", admin("dev")).Items
	if keys := needKeys(got); !slices.Equal(keys, want) {
		t.Fatalf("%v, want %v: plan, then review, then blocked", keys, want)
	}
	wantTypes := []string{summary.TypePlan, summary.TypeReview, summary.TypeBlocked}
	for i, n := range got {
		if n.Type != wantTypes[i] {
			t.Fatalf("item %d (%s) type = %q, want %q", i, n.Key(), n.Type, wantTypes[i])
		}
	}
}

// `since` keeps only the items whose cause is newer than it: an approval asked at 19:00 is out at 19:05.
// An item with no date is kept: a zero At is unknown, never old (Review Focus 3).
func TestNeedsSinceFiltersByTheItemsOwnTime(t *testing.T) {
	askedAt := time.Date(2026, 11, 4, 19, 0, 0, 0, time.UTC)
	approval := &store.Approval{ID: "01J9A", RoomID: roomC, Class: "shell", State: "pending",
		RequestedAt: askedAt, ExpiresAt: time.Now().Add(time.Hour)}
	e := setup(t, needsOn, needsWorld(t, approval), factsDatedAt(askedAt))
	split, merge, asked := splitRoom+"/plan_confirmation/2238", roomID+"/merge/2239", roomC+"/approval/01J9A"
	// No cursor lists everything, in the five-type inbox order: plan, review, blocked.
	if keys := needKeys(mustNeeds(t, e, "", admin("dev")).Items); !slices.Equal(keys, []string{split, merge, asked}) {
		t.Fatalf("no cursor: %v", keys)
	}
	// The approval was asked at 19:00, so a cursor past it drops it; the items this broker cannot date
	// (no room of theirs was folded here) stay, because unknown is not old.
	if keys := needKeys(mustNeeds(t, e, "?since="+url.QueryEscape("2026-11-04T19:01:00Z"), admin("dev")).Items); !slices.Equal(keys, []string{split, merge}) {
		t.Fatalf("since 19:01: %v", keys)
	}
	if keys := needKeys(mustNeeds(t, e, "?since="+url.QueryEscape("2026-11-04T18:59:00Z"), admin("dev")).Items); !slices.Equal(keys, []string{split, merge, asked}) {
		t.Fatalf("since 18:59: %v", keys)
	}
	// Read once, the split room's facts carry their own date (summary.State.FactsAt, 19:00 here), so the
	// same 19:01 cursor drops that item too; the merge, which no room of its own dated, stays. The answer
	// names the instant to ask from next, and it is never in the future.
	if code, body := get(t, e, "/api/rooms/"+splitRoom+"/summary", admin("dev")); code != http.StatusOK {
		t.Fatalf("summary: %d %s", code, body)
	}
	next := mustNeeds(t, e, "?since="+url.QueryEscape("2026-11-04T19:01:00Z"), admin("dev"))
	if keys := needKeys(next.Items); !slices.Equal(keys, []string{merge}) {
		t.Fatalf("since 19:01 after the fold: %v", keys)
	}
	if at, err := time.Parse(time.RFC3339, next.Cursor); err != nil || time.Since(at) > time.Minute || time.Until(at) > time.Minute {
		t.Fatalf("cursor %q, want this answer's instant", next.Cursor)
	}
}

// factsDatedAt dates every task-facts event of the fixture's log at ts, so a test can fold a room whose
// facts did not land now, and a `since` past them filters the item that stands on them. The fixture's log
// serves one page for the whole store (memLog.Range ignores the room, as a shared fixture), so each event
// that could date a fold is dated, not just one room's.
func factsDatedAt(ts time.Time) option {
	return func(_ *Server, _ *fanout.Hub, v *hubView) {
		for i := range v.evs {
			if v.evs[i].Type == envelope.StateChanged {
				v.evs[i].TS = ts
			}
		}
	}
}

// mustNeeds is GET /api/needs+q for h, which must answer 200.
func mustNeeds(t *testing.T, e env, q string, h http.Header) needsBody {
	t.Helper()
	got, code := needsOf(t, e, q, h)
	if code != http.StatusOK {
		t.Fatalf("GET /api/needs%s: %d", q, code)
	}
	return got
}

// The series the dashboard queries exist for this route, and under the spec's names: maku_needs_list_total
// counts the list, and maku_needs_items says what it held, by kind. MakuName's needs_ case is what makes
// those the names, so this is the test that keeps the dashboard's queries true rather than plausible.
func TestNeedsAreMeasured(t *testing.T) {
	e := setup(t, needsOn, needsWorld(t, nil))
	mustNeeds(t, e, "", admin("dev"))
	body := scrape(t, e)
	for _, want := range []string{
		`maku_needs_list_total{outcome="ok",principal="human:dev",surface="api"} 1`,
		`maku_needs_items{kind="merge"} 1`,
		`maku_needs_items{kind="plan_confirmation"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s in\n%s", want, body)
		}
	}
}

// The list narrows to one room and to one repository, and a filter never reveals an unreadable room: one
// that matches nothing answers an empty list, not an error and not another room's items.
func TestNeedsRoomAndRepoFilters(t *testing.T) {
	e := setup(t, needsOn, needsWorld(t, nil))
	if keys := needKeys(mustNeeds(t, e, "?room="+roomID, admin("dev")).Items); !slices.Equal(keys, []string{"3kq7x2ma/merge/2239"}) {
		t.Fatalf("room: %v", keys)
	}
	if keys := needKeys(mustNeeds(t, e, "?room="+splitRoom, admin("dev")).Items); !slices.Equal(keys, []string{"26zfnuxm/plan_confirmation/2238"}) {
		t.Fatalf("room: %v", keys)
	}
	if keys := needKeys(mustNeeds(t, e, "?repo=smana/A", admin("dev")).Items); len(keys) != 2 {
		t.Fatalf("repo, as the room list matches it: %v", keys)
	}
	for _, q := range []string{"?repo=Smana/b", "?room=" + roomC} {
		got := mustNeeds(t, e, q, admin("dev"))
		if len(got.Items) != 0 || len(got.Unread) != 0 {
			t.Errorf("%s: %+v", q, got)
		}
	}
}

type noListReader struct {
	client.Reader
	listCalls int
	getCalls  int
}

func (n *noListReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	n.getCalls++
	return n.Reader.Get(ctx, key, obj, opts...)
}

func (n *noListReader) List(_ context.Context, _ client.ObjectList, _ ...client.ListOption) error {
	n.listCalls++
	return errors.New("unexpected List call when filtering by room")
}

func TestNeedsRoomFilterLooksUpSingleRoomWithoutList(t *testing.T) {
	var wrapped *noListReader
	e := setup(t, needsOn, needsWorld(t, nil), func(s *Server, _ *fanout.Hub, _ *hubView) {
		wrapped = &noListReader{Reader: s.Rooms}
		s.Rooms = wrapped
	})

	got := mustNeeds(t, e, "?room="+roomID, admin("dev"))
	if keys := needKeys(got.Items); !slices.Equal(keys, []string{"3kq7x2ma/merge/2239"}) {
		t.Fatalf("items = %v", keys)
	}
	if wrapped.listCalls != 0 || wrapped.getCalls != 1 {
		t.Fatalf("listCalls=%d getCalls=%d, want 0 and 1", wrapped.listCalls, wrapped.getCalls)
	}

	// Non-existent and invalid room IDs both answer 200 with empty items and never call List.
	for _, id := range []string{"aaaaaaaa", "not-a-room-id"} {
		empty := mustNeeds(t, e, "?room="+id, admin("dev"))
		if len(empty.Items) != 0 || len(empty.Unread) != 0 || empty.Access != accessOK {
			t.Fatalf("room=%s: %+v", id, empty)
		}
	}
	if wrapped.listCalls != 0 {
		t.Fatalf("listCalls=%d after missing/invalid rooms, want 0", wrapped.listCalls)
	}
}

func TestNeedsRefusesInvalidScope(t *testing.T) {
	e := setup(t, needsOn, needsWorld(t, nil))
	for _, scope := range []string{"all", "other", "MINE", "team "} {
		t.Run(scope, func(t *testing.T) {
			code, body := get(t, e, "/api/needs?scope="+url.QueryEscape(scope), admin("dev"))
			if code != http.StatusBadRequest || !strings.Contains(body, "scope") {
				t.Fatalf("scope=%q: got %d %q, want 400", scope, code, body)
			}
		})
	}
}

func TestNeedsScopeMineAndTeam(t *testing.T) {
	const (
		roomOwn      = "aaaa1111"
		roomMention  = "bbbb2222"
		roomFourEyes = "cccc3333"
		roomReview   = "dddd4444"
		roomSplit    = "eeee5555"
		roomMuted    = "ffff6666"
		roomSecret   = "gggg7777"
		roomSealed   = "hhhh2222"
	)
	now := time.Now().UTC().Truncate(time.Second)

	ms := newFakeMentionStore()
	_, _ = ms.RecordMentions(t.Context(), roomMention, 12, "alice", []string{"bob"})
	_, _ = ms.RecordMentions(t.Context(), roomSecret, 13, "mallory", []string{"bob"})
	_, _ = ms.RecordMentions(t.Context(), roomSealed, 14, "alice", []string{"bob"})

	subs := newFakeSubStore()
	if _, err := subs.UpsertSubscription(t.Context(), store.Subscription{
		Principal:  "human:bob",
		TargetKind: store.TargetRoom,
		TargetID:   roomMuted,
		Mode:       store.SubMute,
	}); err != nil {
		t.Fatal(err)
	}

	rOwn := repoRoom(roomOwn, "Smana/a")
	rOwn.Spec.Owner = "system:factory"
	rOwn.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", Issue: 10, PR: 11, LabelledBy: "bob"}

	rMention := repoRoom(roomMention, "Smana/a")
	rMention.Spec.Owner = "system:factory"
	rMention.Status.Task = &v1alpha1.TaskStatus{Phase: "Implementing", Issue: 20, LabelledBy: "alice"}

	rFourEyes := repoRoom(roomFourEyes, "Smana/a")
	rFourEyes.Spec.Owner = "system:factory"
	rFourEyes.Spec.Approvals.FourEyes = true
	rFourEyes.Spec.Members = []v1alpha1.Member{
		{Principal: v1alpha1.GitHubMemberPrefix + "alice", Role: "watcher", Approver: true},
		{Principal: v1alpha1.GitHubMemberPrefix + "bob", Role: "watcher", Approver: true},
	}
	rFourEyes.Status.PendingApprovals = 1
	rFourEyes.Status.Task = &v1alpha1.TaskStatus{Phase: "Implementing", Issue: 30, LabelledBy: "alice"}

	rReview := repoRoom(roomReview, "Smana/a")
	rReview.Spec.Owner = "system:factory"
	rReview.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", Issue: 40, PR: 41, LabelledBy: "alice", PRReviewers: []string{"bob"}}

	rSplit := repoRoom(roomSplit, "Smana/a")
	rSplit.Spec.Owner = "system:factory"
	rSplit.Status.Task = &v1alpha1.TaskStatus{Phase: "Escalated", Issue: 50, LabelledBy: "alice"}

	rMuted := repoRoom(roomMuted, "Smana/a")
	rMuted.Spec.Owner = "system:factory"
	rMuted.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", Issue: 60, LabelledBy: "alice"}

	rSecret := repoRoom(roomSecret, "Smana/secret")
	rSecret.Spec.Owner = "system:factory"
	rSecret.Status.Task = &v1alpha1.TaskStatus{Phase: "Escalated", Issue: 70, LabelledBy: "mallory"}

	rSealed := repoRoom(roomSealed, "Smana/a")
	rSealed.Spec.Owner = "system:factory"
	rSealed.Status.Phase = "Closed"
	rSealed.Status.Task = &v1alpha1.TaskStatus{Phase: "Done", Issue: 80, LabelledBy: "alice"}

	w := world(map[string][]string{
		"Smana/a":      {"alice", "bob", "carol"},
		"Smana/secret": {"mallory"},
	})
	w.set(func() {
		w.writes = map[string][]string{"Smana/a": {"alice", "bob"}}
	})

	e := setup(t, needsOn, w.option(), mentionsOn(ms), subsOn(subs), func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Now = func() time.Time { return now }
		s.PublicURL = "https://rooms.test"
		s.Rooms = roomClient(t, rOwn, rMention, rFourEyes, rReview, rSplit, rMuted, rSecret, rSealed)
		v.approvals = []store.Approval{{
			ID:          "01FOUR",
			RoomID:      roomFourEyes,
			Class:       "forge.push",
			State:       store.ApprovalPending,
			Prompters:   []string{"human:alice"},
			RequestedAt: now.Add(-5 * time.Minute),
			ExpiresAt:   now.Add(time.Hour),
		}}
		v.evs = append(v.evs,
			needsFacts(roomOwn, 1, envelope.TaskFacts{Phase: "AwaitingHuman", PR: &envelope.PRFact{Number: 11, URL: "https://github.com/Smana/a/pull/11"}}),
			needsFacts(roomMention, 2, envelope.TaskFacts{Phase: "Implementing", Issue: &envelope.IssueFact{Number: 20, URL: "https://github.com/Smana/a/issues/20"}}),
			needsFacts(roomFourEyes, 3, envelope.TaskFacts{Phase: "Implementing", Issue: &envelope.IssueFact{Number: 30, URL: "https://github.com/Smana/a/issues/30"}}),
			needsFacts(roomReview, 4, envelope.TaskFacts{Phase: "AwaitingHuman", PR: &envelope.PRFact{Number: 41, URL: "https://github.com/Smana/a/pull/41"}}),
			needsFacts(roomSplit, 5, envelope.TaskFacts{Phase: "Escalated", Reason: "split_proposed", Issue: &envelope.IssueFact{Number: 50, URL: "https://github.com/Smana/a/issues/50"}}),
			needsFacts(roomMuted, 6, envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "plan_review", Issue: &envelope.IssueFact{Number: 60, URL: "https://github.com/Smana/a/issues/60"}}),
			needsFacts(roomSecret, 7, envelope.TaskFacts{Phase: "Escalated", Reason: "split_proposed", Issue: &envelope.IssueFact{Number: 70, URL: "https://github.com/Smana/secret/issues/70"}}),
		)
	})

	t.Run("default mine scope keeps bob's own task and unread mention only", func(t *testing.T) {
		got := mustNeeds(t, e, "", header("bob"))
		if got.Scope != "mine" {
			t.Errorf("scope = %q, want mine", got.Scope)
		}
		wantMine := []string{roomMention + "/mention/12", roomOwn + "/merge/11"}
		if keys := needKeys(got.Items); !slices.Equal(keys, wantMine) {
			t.Fatalf("mine items = %v, want %v", keys, wantMine)
		}
		if len(got.TeamItems) != 0 {
			t.Fatalf("mine teamItems = %+v, want empty", got.TeamItems)
		}
	})

	t.Run("team scope adds actionable teammate unblocks and excludes muted and unreadable", func(t *testing.T) {
		got := mustNeeds(t, e, "?scope=team", header("bob"))
		if got.Scope != "team" {
			t.Errorf("scope = %q, want team", got.Scope)
		}
		wantMine := []string{roomMention + "/mention/12", roomOwn + "/merge/11"}
		if keys := needKeys(got.Items); !slices.Equal(keys, wantMine) {
			t.Fatalf("items = %v, want %v", keys, wantMine)
		}
		// Urgency order: plan (split), review (PR review), blocked (four-eyes approval).
		wantTeam := []string{
			roomSplit + "/plan_confirmation/50",
			roomReview + "/review/41",
			roomFourEyes + "/approval/01FOUR",
		}
		if keys := needKeys(got.TeamItems); !slices.Equal(keys, wantTeam) {
			t.Fatalf("teamItems = %v, want %v", keys, wantTeam)
		}
		for _, item := range got.TeamItems {
			if item.Author != "alice" {
				t.Errorf("team item %s author = %q, want alice", item.Key(), item.Author)
			}
		}
	})

	t.Run("alice cannot decide her own four-eyes approval", func(t *testing.T) {
		got := mustNeeds(t, e, "?scope=team", header("alice"))
		for _, n := range append(slices.Clone(got.Items), got.TeamItems...) {
			if n.Room == roomFourEyes && n.Kind == summary.NeedApproval {
				t.Fatalf("alice received her own four-eyes approval: %+v", n)
			}
		}
	})

	t.Run("read-only watcher carol gets no team unblocks she cannot act on", func(t *testing.T) {
		got := mustNeeds(t, e, "?scope=team", header("carol"))
		if len(got.Items) != 0 || len(got.TeamItems) != 0 {
			t.Fatalf("carol items=%v teamItems=%v, want empty", needKeys(got.Items), needKeys(got.TeamItems))
		}
	})

	t.Run("room and since filters apply to team items too", func(t *testing.T) {
		byRoom := mustNeeds(t, e, "?scope=team&room="+roomFourEyes, header("bob"))
		if len(byRoom.Items) != 0 || !slices.Equal(needKeys(byRoom.TeamItems), []string{roomFourEyes + "/approval/01FOUR"}) {
			t.Fatalf("room filter: items=%v team=%v", needKeys(byRoom.Items), needKeys(byRoom.TeamItems))
		}
		// Approval was requested at now-5m, so since=now-2m filters it out while undated facts stay.
		since := now.Add(-2 * time.Minute).UTC().Format(time.RFC3339)
		cut := mustNeeds(t, e, "?scope=team&since="+url.QueryEscape(since), header("bob"))
		if slices.Contains(needKeys(cut.TeamItems), roomFourEyes+"/approval/01FOUR") {
			t.Fatalf("since filter kept older approval: %v", needKeys(cut.TeamItems))
		}
		// Repo filter narrows both mine and team items without leaking unreadable repositories.
		otherRepo := mustNeeds(t, e, "?scope=team&repo=Smana/secret", header("bob"))
		if len(otherRepo.Items) != 0 || len(otherRepo.TeamItems) != 0 {
			t.Fatalf("unreadable repo filter leaked: items=%v team=%v", otherRepo.Items, otherRepo.TeamItems)
		}
	})
}
