// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

// chatHomeOn is the App Home's world: system:slack-app on T01ABC (Lock 3 set to allowPrivate),
// Slack user U02 linked to dev, and three rooms dev may read on GitHub:
//   - roomID on Smana/a, dev's task, a pull request waiting for dev's merge, bound to a thread;
//   - roomB on Smana/b, eve's task: not dev's room, and nothing waits on dev there;
//   - roomC on Smana/secret, internal, dev's task with a pull request waiting for dev's merge,
//     bound to a thread too.
func chatHomeOn(t *testing.T, allowPrivate bool) option {
	t.Helper()
	return chatHomeIn(t, allowPrivate, world(nil))
}

// chatHomeIn is chatHomeOn on w's GitHub and ZITADEL, where dev writes Smana/a and Smana/secret.
func chatHomeIn(t *testing.T, allowPrivate bool, w *gitHubWorld) option {
	t.Helper()
	w.set(func() { w.writes = map[string][]string{"Smana/a": {"dev"}, "Smana/secret": {"dev"}} })
	return func(s *Server, h *fanout.Hub, v *hubView) {
		chatHomeProvider(s, allowPrivate)
		w.gate(s)
		threads := &memThreads{}
		for _, b := range []store.ChatThread{
			{Provider: "slack", Workspace: slackTeam, Channel: "C0DOCS", Thread: "1700000000.000100", RoomID: roomID, Repository: "Smana/a"},
			{Provider: "slack", Workspace: slackTeam, Channel: "C0SECRET", Thread: "1700000000.000300", RoomID: roomC, Repository: "Smana/secret"},
		} {
			if err := threads.UpsertChatThread(t.Context(), b, s.now()); err != nil {
				t.Fatal(err)
			}
		}
		s.ChatThreads = threads

		mine := repoRoom(roomID, "Smana/a")
		mine.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 2239, Issue: 41, IssueTitle: "Fix the docs links", IssueAuthor: "dev"}
		eves := repoRoom(roomB, "Smana/b")
		eves.Status.Task = &v1alpha1.TaskStatus{Phase: "Running", Issue: 42, IssueTitle: "Eve's own task", IssueAuthor: "eve"}
		secret := repoRoom(roomC, "Smana/secret")
		secret.Spec.DataClass = "internal"
		secret.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 7, Issue: 43, IssueTitle: "Rotate the signing key", IssueAuthor: "dev"}
		s.Rooms = roomClient(t, mine, eves, secret)
		s.PublicURL = "https://rooms.test"
		v.evs = append(v.evs,
			needsFacts(roomID, 11, envelope.TaskFacts{Phase: "AwaitingHuman",
				PR: &envelope.PRFact{Number: 2239, URL: "https://github.com/Smana/a/pull/2239"}}),
			needsFacts(roomB, 12, envelope.TaskFacts{Phase: "Running"}),
			needsFacts(roomC, 13, envelope.TaskFacts{Phase: "AwaitingHuman",
				PR: &envelope.PRFact{Number: 7, URL: "https://github.com/Smana/secret/pull/7"}}))
		_ = h
	}
}

// chatHomeProvider makes system:slack-app the provider on T01ABC, U02 linked to dev and U03 to eve.
func chatHomeProvider(s *Server, allowPrivate bool) {
	s.ChatProof = &ChatProof{Providers: []ProviderConfig{{Name: "slack", Principal: sponsoredP.ID, WorkspaceID: slackTeam,
		Transport: config.ChatTransportSocket, AllowPrivateRepos: allowPrivate}}, Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}}}
	s.ChatLinks = chatLinkTable{"slack/" + slackTeam + "/U02": "dev", "slack/" + slackTeam + "/U03": "eve"}
}

// chatHomeBody is GET /api/chat/home's answer, decoded.
type chatHomeBody struct {
	Linked bool   `json:"linked"`
	Login  string `json:"login"`
	Needs  []struct {
		Kind, What, URL, Room, Channel, Thread string
	} `json:"needs"`
	Rooms []struct {
		Room, Repository, Title, Phase, URL string
		Restricted                          bool
	} `json:"rooms"`
	NeedsMore       int `json:"needsMore"`
	RestrictedCount int `json:"restrictedCount"`
}

func chatHomeOf(t *testing.T, e env, q string) (int, chatHomeBody, string) {
	t.Helper()
	code, out := chatDo(t, e, http.MethodGet, "/api/chat/home"+q, "slack-app", "")
	raw, _ := json.Marshal(out)
	var got chatHomeBody
	_ = json.Unmarshal(raw, &got)
	return code, got, string(raw)
}

func TestChatHome_UnlinkedUserReadsNothing(t *testing.T) {
	e := setup(t, withSponsored(sponsoredP), chatHomeOn(t, false))
	code, got, raw := chatHomeOf(t, e, "?user=U99")
	if code != http.StatusOK || got.Linked || len(got.Needs) != 0 || len(got.Rooms) != 0 {
		t.Fatalf("%d %s", code, raw)
	}
	if !strings.Contains(raw, `"needs":[]`) || !strings.Contains(raw, `"rooms":[]`) {
		t.Fatalf("lists must be present and empty: %s", raw)
	}
}

func TestChatHome_RequestedReviewInMineAndPrivateTeammateNoStubLeak(t *testing.T) {
	const (
		reviewRoom = "reva1111"
		privTeam   = "priv2222"
	)
	w := world(map[string][]string{"Smana/a": {"dev", "alice"}, "Smana/secret": {"dev", "alice"}})
	w.set(func() { w.writes = map[string][]string{"Smana/a": {"dev", "alice"}, "Smana/secret": {"dev", "alice"}} })
	e := setup(t, withSponsored(sponsoredP), func(s *Server, _ *fanout.Hub, v *hubView) {
		chatHomeProvider(s, false)
		w.gate(s)
		s.PublicURL = "https://rooms.test"

		rev := repoRoom(reviewRoom, "Smana/a")
		rev.Spec.Owner = "system:factory"
		rev.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 88, Issue: 87, IssueTitle: "Alice PR for dev review", LabelledBy: "alice", PRReviewers: []string{"dev"}}

		// Private teammate room where dev is NOT directly assigned/invited/mentioned: must not emit a stub under mine.
		priv := repoRoom(privTeam, "Smana/secret")
		priv.Spec.Owner = "system:factory"
		priv.Spec.DataClass = "internal"
		priv.Status.Task = &v1alpha1.TaskStatus{Phase: "Escalated", Issue: 99, IssueTitle: "Private split", LabelledBy: "alice"}

		s.Rooms = roomClient(t, rev, priv)
		v.evs = append(v.evs,
			needsFacts(reviewRoom, 1, envelope.TaskFacts{Phase: "AwaitingHuman", PR: &envelope.PRFact{Number: 88, URL: "https://github.com/Smana/a/pull/88"}}),
			needsFacts(privTeam, 2, envelope.TaskFacts{Phase: "Escalated", Reason: "split_proposed", Issue: &envelope.IssueFact{Number: 99, URL: "https://github.com/Smana/secret/issues/99"}}),
		)
	})

	code, got, raw := chatHomeOf(t, e, "?user=U02")
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, raw)
	}
	if len(got.Needs) != 1 || got.Needs[0].Room != reviewRoom || got.Needs[0].Kind != summary.NeedReview {
		t.Fatalf("expected requested PR review in chat home needs: %s", raw)
	}
	if got.RestrictedCount != 0 || strings.Contains(raw, privTeam) || strings.Contains(raw, "secret") {
		t.Fatalf("private teammate room leaked stub into mine chat home: %s", raw)
	}
}

func TestChatHome_LinkedUserNeedsAndRooms(t *testing.T) {
	e := setup(t, withSponsored(sponsoredP), chatHomeOn(t, true))
	code, got, raw := chatHomeOf(t, e, "?user=U02")
	if code != http.StatusOK || !got.Linked || got.Login != "dev" {
		t.Fatalf("%d %s", code, raw)
	}
	needs := map[string]int{}
	for i, n := range got.Needs {
		needs[n.Room] = i
	}
	i, ok := needs[roomID]
	if !ok || got.Needs[i].Kind != "merge" || got.Needs[i].URL == "" || got.Needs[i].What == "" {
		t.Fatalf("dev's merge on %s: %s", roomID, raw)
	}
	if got.Needs[i].Channel != "C0DOCS" || got.Needs[i].Thread != "1700000000.000100" {
		t.Fatalf("the need names its thread: %s", raw)
	}
	if _, ok := needs[roomB]; ok {
		t.Fatalf("nothing waits on dev in eve's room: %s", raw)
	}
	rooms := map[string]int{}
	for i, r := range got.Rooms {
		rooms[r.Room] = i
	}
	j, ok := rooms[roomID]
	if !ok || got.Rooms[j].Title != "Fix the docs links" || got.Rooms[j].Repository != "Smana/a" ||
		got.Rooms[j].Phase != "AwaitingHuman" || got.Rooms[j].URL != "https://rooms.test/r/"+roomID || got.Rooms[j].Restricted {
		t.Fatalf("dev's room: %s", raw)
	}
	if k, ok := rooms[roomC]; !ok || got.Rooms[k].Title != "Rotate the signing key" {
		t.Fatalf("Lock 3 open: the internal room reads in full: %s", raw)
	}
	if _, ok := rooms[roomB]; ok {
		t.Fatalf("another user's room is listed: %s", raw)
	}
}

// Another linked user reads their own Home: eve's room is hers, dev's are not, and nothing of dev's
// leaks into it.
func TestChatHome_AnotherUsersRoomsNeverReturned(t *testing.T) {
	e := setup(t, withSponsored(sponsoredP), chatHomeOn(t, true))
	code, got, raw := chatHomeOf(t, e, "?user=U03")
	if code != http.StatusOK || !got.Linked {
		t.Fatalf("%d %s", code, raw)
	}
	if len(got.Rooms) != 1 || got.Rooms[0].Room != roomB {
		t.Fatalf("eve's rooms: %s", raw)
	}
	if len(got.Needs) != 0 || strings.Contains(raw, "docs links") || strings.Contains(raw, "signing key") {
		t.Fatalf("dev's work leaks into eve's Home: %s", raw)
	}
}

// Lock 3 off: the internal room is a stub in rooms, contributes no need, and names neither its
// title, its repository, its pull request nor its thread.
func TestChatHome_InternalRoomIsAStubWithoutLock3(t *testing.T) {
	e := setup(t, withSponsored(sponsoredP), chatHomeOn(t, false))
	code, got, raw := chatHomeOf(t, e, "?user=U02")
	if code != http.StatusOK || !got.Linked {
		t.Fatalf("%d %s", code, raw)
	}
	for _, leak := range []string{"secret", "Rotate", "C0SECRET", "1700000000.000300", "/pull/7"} {
		if strings.Contains(raw, leak) {
			t.Fatalf("leaks %q: %s", leak, raw)
		}
	}
	var stub bool
	for _, r := range got.Rooms {
		if r.Room == roomC {
			stub = r.Restricted && r.URL == "https://rooms.test/r/"+roomC && r.Title == "" && r.Repository == "" && r.Phase == ""
		}
	}
	if !stub {
		t.Fatalf("no stub for %s: %s", roomC, raw)
	}
	for _, n := range got.Needs {
		if n.Room == roomC {
			t.Fatalf("a restricted room's need: %s", raw)
		}
	}
	if len(got.Needs) != 1 || got.Needs[0].Room != roomID {
		t.Fatalf("the public need stays: %s", raw)
	}
}

func TestChatHome_CallersScopeOnly(t *testing.T) {
	e := setup(t, withSponsored(sponsoredP, otherBot), chatHomeOn(t, false))
	for _, c := range []struct {
		q, bearer string
		want      int
	}{
		{"?user=U02&workspace=T09PEER", "slack-app", http.StatusForbidden},
		{"?user=U02&provider=teams", "slack-app", http.StatusForbidden},
		{"?user=bob", "slack-app", http.StatusBadRequest},
		{"?user=U02", "other-bot", http.StatusForbidden},
	} {
		if got, out := chatDo(t, e, http.MethodGet, "/api/chat/home"+c.q, c.bearer, ""); got != c.want {
			t.Fatalf("%s as %s: %d %v, want %d", c.q, c.bearer, got, out, c.want)
		}
	}
	if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/home?user=U02&workspace="+slackTeam+"&provider=slack", "slack-app", ""); got != http.StatusOK {
		t.Fatalf("the caller's own scope: %d", got)
	}
}

// ZITADEL's active state is checked explicitly: an inactive person reads as unlinked, and a state
// that cannot be read is unavailable, never an empty Home.
func TestChatHome_ChecksTheLinkedPersonIsActive(t *testing.T) {
	for name, c := range map[string]struct {
		w      func(*gitHubWorld)
		code   int
		linked bool
	}{
		"active":           {w: func(*gitHubWorld) {}, code: http.StatusOK, linked: true},
		"inactive":         {w: func(w *gitHubWorld) { w.inactive["dev"] = true }, code: http.StatusOK},
		"state unreadable": {w: func(w *gitHubWorld) { w.stateErr = true }, code: http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			w := world(nil)
			w.set(func() { c.w(w) })
			e := setup(t, withSponsored(sponsoredP), chatHomeIn(t, true, w))
			code, got, raw := chatHomeOf(t, e, "?user=U02")
			if code != c.code || got.Linked != c.linked {
				t.Fatalf("%d %s, want %d linked %v", code, raw, c.code, c.linked)
			}
			if !c.linked && (len(got.Needs) != 0 || len(got.Rooms) != 0 || strings.Contains(raw, "docs links")) {
				t.Fatalf("an inactive person's Home: %s", raw)
			}
		})
	}
}

// Under Lock 3 a coordination child's authorization is dropped: its sentence names the child's
// repository. Every other need, and every need with Lock 3 open, is listed.
func TestChatHomeShows(t *testing.T) {
	for _, c := range []struct {
		reason       string
		allowPrivate bool
		want         bool
	}{
		{summary.ReasonCoordinationChild, false, false},
		{summary.ReasonCoordinationChild, true, true},
		{"coordination_parent", false, true},
		{"", false, true}, // a facts need
		{"split_proposed", false, true},
	} {
		n := summary.Need{Kind: summary.NeedPlanConfirmation, Source: summary.NeedSource{Kind: "room", Reason: c.reason}}
		if got := chatHomeShows(ProviderConfig{AllowPrivateRepos: c.allowPrivate}, n); got != c.want {
			t.Errorf("reason %q, allowPrivate %v: %v, want %v", c.reason, c.allowPrivate, got, c.want)
		}
	}
	if summary.ReasonCoordinationChild != "coordination_child" {
		t.Fatalf("the reason coordinationNeeds stamps changed: %q", summary.ReasonCoordinationChild)
	}
}

// homeID is the ith generated room id: eight base32 characters, as a room id is.
func homeID(i int) string {
	const a = "abcdefghijklmnopqrstuvwxyz234567"
	return "homeaa" + string(a[i/32]) + string(a[i%32])
}

// chatHomeMany is n of dev's open rooms on Smana/a, each with a merge waiting on dev, room i having
// moved i minutes after the first; a closed room and an ended task of dev's that moved last; and
// eve's internal room on Smana/secret, where a merge waits on dev too. Lock 3 is closed.
func chatHomeMany(t *testing.T, n int) option {
	t.Helper()
	w := world(nil)
	w.set(func() { w.writes = map[string][]string{"Smana/a": {"dev"}, "Smana/secret": {"dev"}} })
	return func(s *Server, _ *fanout.Hub, v *hubView) {
		chatHomeProvider(s, false)
		w.gate(s)
		s.PublicURL = "https://rooms.test"
		base := time.Now().Add(-time.Hour)
		v.lastEventAt = map[string]time.Time{}
		var objs []client.Object
		room := func(id, repo, author, phase string, pr int, at time.Time) *v1alpha1.Room {
			r := repoRoom(id, repo)
			r.Status.Task = &v1alpha1.TaskStatus{Phase: phase, PR: int32(pr), IssueTitle: "task " + id, IssueAuthor: author}
			v.evs = append(v.evs, needsFacts(id, int64(pr), envelope.TaskFacts{Phase: phase,
				PR: &envelope.PRFact{Number: pr, URL: "https://github.com/" + repo + "/pull/" + strconv.Itoa(pr)}}))
			v.lastEventAt[id] = at
			objs = append(objs, r)
			return r
		}
		for i := range n {
			room(homeID(i), "Smana/a", "dev", "AwaitingHuman", 100+i, base.Add(time.Duration(i)*time.Minute))
		}
		room(homeID(40), "Smana/a", "dev", "AwaitingHuman", 140, base.Add(time.Hour)).Status.Phase = "Closed"
		room(homeID(41), "Smana/a", "dev", "Done", 141, base.Add(time.Hour))
		r42 := room(homeID(42), "Smana/secret", "eve", "AwaitingHuman", 142, base)
		r42.Spec.DataClass = "internal"
		r42.Spec.Members = []v1alpha1.Member{{Principal: "human:dev", Role: "collaborator"}}
		s.Rooms = roomClient(t, objs...)
	}
}

func TestChatHome_BoundsOrderAndRestrictedCount(t *testing.T) {
	t.Run("past the bounds", func(t *testing.T) {
		e := setup(t, withSponsored(sponsoredP), chatHomeMany(t, 22))
		code, got, raw := chatHomeOf(t, e, "?user=U02")
		if code != http.StatusOK || len(got.Needs) != chatHomeMaxNeeds || got.NeedsMore != 2 {
			t.Fatalf("needs: %d listed, %d more: %s", len(got.Needs), got.NeedsMore, raw)
		}
		if len(got.Rooms) != chatHomeMaxRooms {
			t.Fatalf("rooms: %d: %s", len(got.Rooms), raw)
		}
		// The most recently moved first; the closed room and the ended task take no slot.
		for i, r := range got.Rooms {
			if want := homeID(21 - i); r.Room != want || r.Restricted {
				t.Fatalf("room %d is %s, want %s: %s", i, r.Room, want, raw)
			}
		}
		// eve's internal room did not fit, and is still counted.
		if got.RestrictedCount != 1 || strings.Contains(raw, homeID(42)) || strings.Contains(raw, "secret") {
			t.Fatalf("restricted: %d: %s", got.RestrictedCount, raw)
		}
	})
	t.Run("a restricted room with a need, not the person's", func(t *testing.T) {
		e := setup(t, withSponsored(sponsoredP), chatHomeMany(t, 1))
		code, got, raw := chatHomeOf(t, e, "?user=U02")
		if code != http.StatusOK || len(got.Needs) != 1 || got.NeedsMore != 0 || got.RestrictedCount != 1 {
			t.Fatalf("%d %s", code, raw)
		}
		if len(got.Rooms) != 2 || got.Rooms[0].Room != homeID(0) || got.Rooms[1].Room != homeID(42) || !got.Rooms[1].Restricted ||
			got.Rooms[1].URL != "https://rooms.test/r/"+homeID(42) || strings.Contains(raw, "secret") {
			t.Fatalf("rooms: %s", raw)
		}
	})
}

func TestChatHome_RestrictedRoomsDoNotHidePublicRooms(t *testing.T) {
	makeRig := func(t *testing.T, nRestricted, nPublic int) option {
		t.Helper()
		w := world(nil)
		w.set(func() { w.writes = map[string][]string{"Smana/a": {"dev"}, "Smana/secret": {"dev"}} })
		return func(s *Server, _ *fanout.Hub, v *hubView) {
			chatHomeProvider(s, false)
			w.gate(s)
			s.PublicURL = "https://rooms.test"
			base := time.Now().Add(-time.Hour)
			v.lastEventAt = map[string]time.Time{}
			var objs []client.Object
			for i := range nPublic {
				id := homeID(i)
				r := repoRoom(id, "Smana/a")
				r.Status.Task = &v1alpha1.TaskStatus{Phase: "Running", IssueTitle: "public " + id, IssueAuthor: "dev"}
				v.lastEventAt[id] = base.Add(time.Duration(i) * time.Minute)
				objs = append(objs, r)
			}
			for i := range nRestricted {
				id := homeID(50 + i)
				r := repoRoom(id, "Smana/secret")
				r.Spec.DataClass = "internal"
				r.Status.Task = &v1alpha1.TaskStatus{Phase: "Running", IssueTitle: "secret " + id, IssueAuthor: "dev"}
				// Newer than every public room so restricted rooms sort first in rows.
				v.lastEventAt[id] = base.Add(time.Duration(20+i) * time.Minute)
				objs = append(objs, r)
			}
			s.Rooms = roomClient(t, objs...)
		}
	}

	t.Run("public rooms appear ahead of restricted stubs", func(t *testing.T) {
		e := setup(t, withSponsored(sponsoredP), makeRig(t, 12, 3))
		code, got, raw := chatHomeOf(t, e, "?user=U02")
		if code != http.StatusOK || got.RestrictedCount != 12 || len(got.Rooms) != chatHomeMaxRooms || got.Login != "dev" {
			t.Fatalf("%d restricted=%d rooms=%d login=%q: %s", code, got.RestrictedCount, len(got.Rooms), got.Login, raw)
		}
		for i := range 3 {
			want := homeID(2 - i)
			if got.Rooms[i].Room != want || got.Rooms[i].Restricted {
				t.Fatalf("room %d = %+v, want public %s", i, got.Rooms[i], want)
			}
		}
		for i := 3; i < chatHomeMaxRooms; i++ {
			if !got.Rooms[i].Restricted {
				t.Fatalf("room %d = %+v, want restricted stub", i, got.Rooms[i])
			}
		}
	})

	t.Run("ten public rooms fill all visible slots without crowding", func(t *testing.T) {
		e := setup(t, withSponsored(sponsoredP), makeRig(t, 12, 10))
		code, got, raw := chatHomeOf(t, e, "?user=U02")
		if code != http.StatusOK || got.RestrictedCount != 12 || len(got.Rooms) != chatHomeMaxRooms || got.Login != "dev" {
			t.Fatalf("%d restricted=%d rooms=%d login=%q: %s", code, got.RestrictedCount, len(got.Rooms), got.Login, raw)
		}
		for i, r := range got.Rooms {
			want := homeID(9 - i)
			if r.Room != want || r.Restricted {
				t.Fatalf("room %d = %+v, want public %s", i, r, want)
			}
		}
		if strings.Contains(raw, "secret") {
			t.Fatalf("secret leaked: %s", raw)
		}
	})
}
