// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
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
		Kind, What, URL, Room, Repository, Channel, Thread string
		PR, Issue                                          int
	} `json:"needs"`
	Projects []struct {
		ID, Title, Repository, URL string
		Done, Total, NeedsYou      int
		SpentMicroUSD              int64
		ApprovedMicroUSD           int64
		Restricted                 bool
	} `json:"projects"`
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
	if len(got.Needs) != 1 || got.Needs[0].Room != reviewRoom || got.Needs[0].Kind != summary.NeedReview || got.Needs[0].Repository != "Smana/a" {
		t.Fatalf("expected requested PR review with repository in chat home needs: %s", raw)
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
	if !ok || got.Needs[i].Kind != "merge" || got.Needs[i].URL == "" || got.Needs[i].What == "" || got.Needs[i].Repository != "Smana/a" {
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

func TestChatHome_ProjectsVisibilityLock3AndBounds(t *testing.T) {
	baseAt := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	mkProj := func(id, repo, title string, issue int32, state string, obs time.Time, members ...factoryv1.ProjectMember) factoryv1.Project {
		p := testProject(id, repo, issue, state, members...)
		p.Status.Title = title
		at := metav1.NewTime(obs)
		p.Status.ObservedAt = &at
		return p
	}

	t.Run("Lock 3 off filters private umbrella, private member, and internal room without leaks", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev"}, "Smana/secret": {"dev"}, "Smana/hidden": {"other"}})
		w.set(func() { w.writes = map[string][]string{"Smana/a": {"dev"}, "Smana/secret": {"dev"}} })

		pubProj := mkProj("p234567a", "Smana/a", "Public rollout", 10, factoryv1.ProjectOpen, baseAt,
			testMember("Smana/a", 11, "closed", roomID),
			testMember("Smana/a", 12, "open"),
		)
		startAt := metav1.NewTime(baseAt)
		pubProj.Status.Record = &factoryv1.ProjectRecord{Starts: []factoryv1.ProjectStart{{By: "dev", At: startAt, AmountMicroUSD: 12_000_000}}}
		pubProj.Status.SpentMicroUSD = 3_500_000

		privUmbrella := mkProj("p234567b", "Smana/secret", "Top Secret Plan", 20, factoryv1.ProjectOpen, baseAt.Add(time.Minute),
			testMember("Smana/secret", 21, "open"),
		)
		mixedMember := mkProj("p234567c", "Smana/a", "Mixed Secret Member", 30, factoryv1.ProjectOpen, baseAt.Add(2*time.Minute),
			testMember("Smana/a", 31, "open"),
			testMember("Smana/secret", 32, "open"),
		)
		internalRoomProj := mkProj("p234567d", "Smana/a", "Internal Room Project", 40, factoryv1.ProjectOpen, baseAt.Add(3*time.Minute),
			testMember("Smana/a", 41, "open", roomC),
		)
		unreadable := mkProj("p234567e", "Smana/hidden", "Other Team Project", 50, factoryv1.ProjectOpen, baseAt.Add(4*time.Minute))
		closed := mkProj("p234567f", "Smana/a", "Old Closed Project", 60, factoryv1.ProjectClosed, baseAt.Add(5*time.Minute))

		e := setup(t, withSponsored(sponsoredP), func(s *Server, _ *fanout.Hub, v *hubView) {
			chatHomeProvider(s, false)
			w.gate(s)
			s.PublicURL = "https://rooms.test"
			s.Visibility = publicRepos{"smana/a": true, "smana/secret": false}
			pubRoom := repoRoom(roomID, "Smana/a")
			pubRoom.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 11, Issue: 11, IssueTitle: "PR 11", IssueAuthor: "dev"}
			intRoom := repoRoom(roomC, "Smana/a")
			intRoom.Spec.DataClass = "internal"
			intRoom.Status.Task = &v1alpha1.TaskStatus{Phase: "Running", Issue: 41, IssueTitle: "Secret task", IssueAuthor: "dev"}
			s.Rooms = roomClient(t, pubRoom, intRoom)
			s.Projects = &fakeProjects{items: []factoryv1.Project{pubProj, privUmbrella, mixedMember, internalRoomProj, unreadable, closed}}
			v.evs = append(v.evs, needsFacts(roomID, 1, envelope.TaskFacts{Phase: "AwaitingHuman",
				PR: &envelope.PRFact{Number: 11, URL: "https://github.com/Smana/a/pull/11"}}))
		})

		code, got, raw := chatHomeOf(t, e, "?user=U02")
		if code != http.StatusOK || !got.Linked {
			t.Fatalf("%d %s", code, raw)
		}
		for _, leak := range []string{"Top Secret Plan", "Mixed Secret Member", "Internal Room Project", "Other Team Project", "Old Closed Project", "p234567e", "p234567f", "Smana/secret"} {
			if strings.Contains(raw, leak) {
				t.Fatalf("leaked %q in chat home: %s", leak, raw)
			}
		}
		if len(got.Projects) != 4 {
			t.Fatalf("got %d projects, want 4: %s", len(got.Projects), raw)
		}
		p0 := got.Projects[0]
		if p0.ID != "p234567a" || p0.Title != "Public rollout" || p0.Repository != "Smana/a" ||
			p0.Done != 1 || p0.Total != 2 || p0.NeedsYou != 1 ||
			p0.SpentMicroUSD != 3_500_000 || p0.ApprovedMicroUSD != 12_000_000 ||
			p0.URL != "https://rooms.test/projects/p234567a" || p0.Restricted {
			t.Fatalf("public project mismatch: %+v", p0)
		}
		for _, idx := range []int{1, 2, 3} {
			st := got.Projects[idx]
			if !st.Restricted || st.Title != "" || st.Repository != "" || st.URL != "https://rooms.test/projects/"+st.ID {
				t.Fatalf("expected restricted stub at %d, got %+v", idx, st)
			}
		}
	})

	t.Run("Lock 3 open, urgent-first sort, and cap at 5", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev"}, "Smana/secret": {"dev"}})
		w.set(func() { w.writes = map[string][]string{"Smana/a": {"dev"}, "Smana/secret": {"dev"}} })

		var projs []factoryv1.Project
		for i := range 7 {
			id := "p23456" + string(rune('a'+i)) + "a"
			repo := "Smana/a"
			if i == 6 {
				repo = "Smana/secret"
			}
			var members []factoryv1.ProjectMember
			if i == 1 {
				members = []factoryv1.ProjectMember{testMember(repo, int32(100+i), "open", roomID)}
			}
			projs = append(projs, mkProj(id, repo, "Proj "+strconv.Itoa(i), int32(10+i), factoryv1.ProjectOpen, baseAt.Add(time.Duration(i)*time.Minute), members...))
		}

		e := setup(t, withSponsored(sponsoredP), func(s *Server, _ *fanout.Hub, v *hubView) {
			chatHomeProvider(s, true)
			w.gate(s)
			s.PublicURL = "https://rooms.test"
			rm := repoRoom(roomID, "Smana/a")
			rm.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 101, Issue: 101, IssueAuthor: "dev"}
			s.Rooms = roomClient(t, rm)
			s.Projects = &fakeProjects{items: projs}
			v.evs = append(v.evs, needsFacts(roomID, 1, envelope.TaskFacts{Phase: "AwaitingHuman",
				PR: &envelope.PRFact{Number: 101, URL: "https://github.com/Smana/a/pull/101"}}))
		})

		code, got, raw := chatHomeOf(t, e, "?user=U02")
		if code != http.StatusOK || len(got.Projects) != chatHomeMaxProjects {
			t.Fatalf("code=%d len=%d: %s", code, len(got.Projects), raw)
		}
		// Index 1 has NeedsYou=1 so it sorts first; then most recently observed (6, 5, 4, 3).
		wantIDs := []string{"p23456ba", "p23456ga", "p23456fa", "p23456ea", "p23456da"}
		for i, want := range wantIDs {
			if got.Projects[i].ID != want || got.Projects[i].Restricted {
				t.Fatalf("project[%d] = %+v, want %s", i, got.Projects[i], want)
			}
		}
		if got.Projects[1].Repository != "Smana/secret" || got.Projects[1].Title != "Proj 6" {
			t.Fatalf("Lock 3 open should expose private project in full: %+v", got.Projects[1])
		}
	})
}
