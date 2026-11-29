// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

// chatHomeOn is the App Home's world: system:slack-app on T01ABC (Lock 3 set to allowPrivate),
// Slack user U02 linked to dev, and three rooms dev may read on GitHub:
//   - roomID on Smana/a, dev's task, a pull request waiting for dev's merge, bound to a thread;
//   - roomB on Smana/b, eve's task: not dev's room, and nothing waits on dev there;
//   - roomC on Smana/secret, internal, dev's task with a pull request waiting for dev's merge,
//     bound to a thread too.
func chatHomeOn(t *testing.T, allowPrivate bool) option {
	t.Helper()
	w := world(nil)
	w.set(func() { w.writes = map[string][]string{"Smana/a": {"dev"}, "Smana/secret": {"dev"}} })
	return func(s *Server, h *fanout.Hub, v *hubView) {
		w.gate(s)
		s.ChatProof = &ChatProof{Providers: []ProviderConfig{{Name: "slack", Principal: sponsoredP.ID, WorkspaceID: slackTeam,
			Transport: config.ChatTransportSocket, AllowPrivateRepos: allowPrivate}}, Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}}}
		s.ChatLinks = chatLinkTable{"slack/" + slackTeam + "/U02": "dev", "slack/" + slackTeam + "/U03": "eve"}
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
