// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/summary"
)

var sponsoredP = authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true, AccessToken: "t",
	Expiry: time.Now().Add(24 * time.Hour)}

// sponsoredTokens is the broker's sponsored authenticator in the tests: a bearer names its principal.
type sponsoredTokens map[string]authn.Principal

func (m sponsoredTokens) Authenticate(_ context.Context, raw string) (authn.Principal, error) {
	if p, ok := m[raw]; ok {
		return p, nil
	}
	return authn.Principal{}, authn.ErrUnauthenticated
}

// withSponsored declares ps on the broker; each one's bearer is its name after system:.
func withSponsored(ps ...authn.Principal) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		m := sponsoredTokens{}
		for _, p := range ps {
			m[strings.TrimPrefix(p.ID, "system:")] = p
		}
		s.Sponsored = m
	}
}

// bearer is a sponsored principal's request headers.
func bearer(name string) http.Header {
	h := http.Header{}
	h.Set("Authorization", "Bearer "+name)
	return h
}

// sponsoredRooms serves room A (roomID) with system:slack-app a watcher and room B without it, on
// w's GitHub, whose clock counts every access check.
func sponsoredRooms(t *testing.T, w *gitHubWorld) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		mine := repoRoom(roomID, "Smana/a")
		mine.Spec.Members = []v1alpha1.Member{{Principal: "system:slack-app", Role: "watcher"}}
		s.Rooms = roomClient(t, mine, repoRoom(roomB, "Smana/b"))
		w.gate(s)
	}
}

// toolNames is tools/list's names, in order, as h sees them.
func toolNames(t *testing.T, e env, h http.Header) string {
	t.Helper()
	list := tools(t, e, h)
	names := make([]string, 0, len(list))
	for _, tool := range list {
		name, _ := tool["name"].(string)
		names = append(names, name)
	}
	return strings.Join(names, ",")
}

// tools is tools/list's entries, as h sees them.
func tools(t *testing.T, e env, h http.Header) []map[string]any {
	t.Helper()
	_, out := rpc(t, e, h, "tools/list", nil)
	b, _ := json.Marshal(out["result"])
	var res struct{ Tools []map[string]any }
	if err := json.Unmarshal(b, &res); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	return res.Tools
}

// toolEntry is tools/list's entry for name, as h sees it: the whole tool, schema and outputSchema included.
func toolEntry(t *testing.T, e env, h http.Header, name string) map[string]any {
	t.Helper()
	for _, tool := range tools(t, e, h) {
		if tool["name"] == name {
			return tool
		}
	}
	t.Fatalf("%s: no %s", toolNames(t, e, h), name)
	return nil
}

// sponsoredMergeRoom is the sponsored door's fixture: roomID's pull request waits for a maintainer's
// merge, and system:slack-app is one of the room's watchers, as the factory makes it — the App has no
// login, and no GitHub check is made for it.
func sponsoredMergeRoom(t *testing.T) option {
	t.Helper()
	return func(s *Server, _ *fanout.Hub, v *hubView) {
		mine := repoRoom(roomID, "Smana/a")
		mine.Spec.Members = []v1alpha1.Member{{Principal: sponsoredP.ID, Role: "watcher"}}
		mine.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 2239}
		s.Rooms = roomClient(t, mine)
		s.PublicURL = "https://rooms.test"
		v.evs = append(v.evs, needsFacts(roomID, 11, envelope.TaskFacts{Phase: "AwaitingHuman",
			PR: &envelope.PRFact{Number: 2239, URL: "https://github.com/Smana/a/pull/2239"}}))
	}
}

// R13, invariant 8: a sponsored principal's tools read, and none labels, approves, steers, queues,
// forks or stops; a call to a human's tool is an unknown tool (C2). CD28: adding needs_list to the
// sponsored set is a deliberate, tested amendment — the list is closed and read-only, and the two
// legacy room reads stay need-free. CD11: room_brief is the human list's alone — a sponsored principal
// has no developer to resume for, so the App's list must not gain it.
func TestReplacedToolsAreGone(t *testing.T) {
	e := setup(t, mcpOn, needsOn, withSponsored(sponsoredP), withIntake(t, "slack"))
	gone := []string{
		"intake_plan", "plan_check", "issue_draft", "classes_list",
		"needs_list", "room_summary", "room_brief", "room_changes", "room_queue",
		"issue_file", "need_answer",
	}
	for _, caller := range []struct {
		name string
		hdr  http.Header
	}{
		{"human", viaRoomctl("dev")},
		{"sponsored", bearer("slack-app")},
	} {
		for _, tool := range gone {
			_, out := rpc(t, e, caller.hdr, "tools/call", map[string]any{"name": tool, "arguments": map[string]any{}})
			if rpcCode(out) != -32602 || !strings.Contains(fmt.Sprint(out["error"]), "unknown tool") {
				t.Errorf("%s calling %s: got %v, want -32602 unknown tool", caller.name, tool, out)
			}
		}
	}
}

func TestSponsoredToolsAfterRemoval(t *testing.T) {
	e := setup(t, mcpOn, needsOn, withSponsored(sponsoredP), withIntake(t, "slack"))
	if got := toolNames(t, e, bearer("slack-app")); got != "run_create,handoff,task,inbox,room_tail" {
		t.Fatalf("without links: got %s, want run_create,handoff,task,inbox,room_tail", got)
	}
	linked := setup(t, mcpOn, needsOn, withSponsored(sponsoredP), withIntake(t, "slack"), slackLinkOn(newMemLinks()))
	if got := toolNames(t, linked, bearer("slack-app")); got != "run_create,handoff,task,inbox,room_tail,chat_link_code,chat_unlink,slack_link_code,slack_unlink" {
		t.Fatalf("with links: got %s, want run_create,handoff,task,inbox,room_tail,chat_link_code,chat_unlink,slack_link_code,slack_unlink", got)
	}
	if got := toolNames(t, e, viaRoomctl("dev")); got != "start,wait,answer,cancel,task,inbox,handoff,project,rooms_list,room_tail,room_fork,notes,steer" {
		t.Fatalf("human broker list: got %s, want start,wait,answer,cancel,task,inbox,handoff,project,rooms_list,room_tail,room_fork,notes,steer", got)
	}
	for _, name := range []string{"room_fork", "rooms_list", "notes", "steer", "task_note"} {
		_, out := rpc(t, e, bearer("slack-app"), "tools/call", map[string]any{"name": name,
			"arguments": map[string]any{"room": roomID, "text": "x", "at": 1}})
		if rpcCode(out) != -32602 || !strings.Contains(fmt.Sprint(out["error"]), "unknown tool: "+name) {
			t.Errorf("%s: %v", name, out)
		}
	}
}

// CD28: the schema is the whole surface on the App's door too. Nothing outside {since, room, repo} is
// accepted, so no sponsored call can carry a decision — and what it does not accept, it refuses.
func TestSponsoredInboxRefusesAFieldOutsideTheSchema(t *testing.T) {
	e := setup(t, mcpOn, needsOn, withSponsored(sponsoredP), sponsoredMergeRoom(t))
	for _, args := range []map[string]any{{"decide": "01JBX3K8"}, {"approve": true}, {"merge": "01JBX3K8"}} {
		if got := call(t, e, bearer("slack-app"), "inbox", args); !got.isError || !strings.Contains(got.text, "invalid_arguments") {
			t.Errorf("%v: %+v", args, got)
		}
	}
}

// CD28 with CD26: a sponsored list is the room's, not a login's. The maintainer's merge is in it —
// with a link to the pull request and no decision — although the App has no login and may not write
// the repository. The rows and task's needsYou keep saying nothing (B1): this is the one room-scoped read.
func TestSponsoredInboxIsTheRooms(t *testing.T) {
	e := setup(t, mcpOn, needsOn, withSponsored(sponsoredP), sponsoredMergeRoom(t))
	got := call(t, e, bearer("slack-app"), "inbox", map[string]any{})
	var data struct{ Items []summary.Need }
	if got.isError || json.Unmarshal([]byte(got.structured), &data) != nil {
		t.Fatalf("%+v", got)
	}
	if keys := needKeys(data.Items); !slices.Equal(keys, []string{roomID + "/merge/2239"}) {
		t.Fatalf("%v, want the room's merge alone", keys)
	}
	if n := data.Items[0]; n.Action.Kind != "merge" || n.Action.URL != "https://github.com/Smana/a/pull/2239" {
		t.Fatalf("%+v, want a link to the pull request", n)
	}
	if !strings.Contains(got.text, "https://github.com/Smana/a/pull/2239") {
		t.Fatalf("%s, want the pull request's link", got.text)
	}
}

// CD28: one tool, one schema. The App's inbox and the human's are one entry in tools/list, so a
// field cannot appear on one door and not the other — the closed schema is the whole surface on both, and
// so is the outputSchema the answer is declared against.
func TestSponsoredInboxIsTheSameTool(t *testing.T) {
	e := setup(t, mcpOn, needsOn, withSponsored(sponsoredP), sponsoredMergeRoom(t))
	human, app := toolEntry(t, e, viaRoomctl("dev"), "inbox"), toolEntry(t, e, bearer("slack-app"), "inbox")
	if !reflect.DeepEqual(human, app) {
		t.Fatalf("the App's inbox is another tool:\nhuman %v\napp   %v", human, app)
	}
}

// R13, C28: another room's needs are not the App's. Only the rooms it is a watcher of are read, so a
// room it is not a member of contributes nothing — here the split proposal the same log holds.
func TestSponsoredInboxStaysInItsRooms(t *testing.T) {
	e := setup(t, mcpOn, needsOn, withSponsored(sponsoredP), needsWorld(t, nil),
		func(s *Server, _ *fanout.Hub, _ *hubView) {
			mine := repoRoom(roomID, "Smana/a")
			mine.Spec.Members = []v1alpha1.Member{{Principal: sponsoredP.ID, Role: "watcher"}}
			mine.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 2239}
			s.Rooms = roomClient(t, mine, repoRoom(splitRoom, "Smana/a"), repoRoom(roomC, "Smana/a"))
		})
	if keys := needKeysOf(t, call(t, e, bearer("slack-app"), "inbox", map[string]any{})); !slices.Equal(keys, []string{roomID + "/merge/2239"}) {
		t.Fatalf("%v, want its own room's merge alone", keys)
	}
}

// R13: a sponsored principal reads a room only as its member, never through GitHub, never another.
func TestSponsoredReadsItsRoomsOnly(t *testing.T) {
	w := world(nil)
	e := setup(t, mcpOn, withSponsored(sponsoredP), sponsoredRooms(t, w))
	if got := call(t, e, bearer("slack-app"), "task", map[string]any{"task": roomID}); got.isError {
		t.Fatalf("its own room: %s", got.text)
	}
	if got := call(t, e, bearer("slack-app"), "task", map[string]any{"task": roomB}); !got.isError || !strings.Contains(got.text, noSuchRoom) {
		t.Fatalf("another room: %+v", got)
	}
	if n := w.checked(); n != 0 {
		t.Fatalf("a sponsored read asked GitHub %d times", n)
	}
}

// R13, C18: a sponsored token is unauthenticated everywhere but /mcp and the App's decide route
// (v3.x Slack push approval D2), and on /mcp while no principal is declared: principal() runs the
// human authenticator, which never accepts it.
func TestSponsoredTokenElsewhere(t *testing.T) {
	var decisions []decided
	e := setup(t, mcpOn, withSponsored(sponsoredP), slackDecideOn(t, slackLinks(), slackApprovals(), &decisions))
	for _, path := range []string{"/api/rooms", "/api/rooms/" + roomID + "/summary", "/v1/ws?room=" + roomID} {
		if code, _ := get(t, e, path, bearer("slack-app")); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", path, code)
		}
	}
	// D2: the one route it does reach, and its answer is a closed code rather than a 401.
	if got, result := decide(t, e, press(slackTeam, "U02", ap1, slackBranch, "approved")); got != http.StatusOK || result != "approved" {
		t.Fatalf("the App's own route: %d %s, want 200 approved", got, result)
	}
	// A human's token on that route is the sponsored authenticator's 403, and no code: the App is
	// the only principal this path names.
	body, err := json.Marshal(press(slackTeam, "U02", ap1, slackBranch, "approved"))
	if err != nil {
		t.Fatal(err)
	}
	if code, raw := postDecide(t, e, header("own"), string(body)); code != http.StatusForbidden || strings.Contains(raw, `"result"`) {
		t.Fatalf("a human on the App's route: %d %q", code, raw)
	}
	off := setup(t, mcpOn)
	if code, _ := rpc(t, off, bearer("slack-app"), "tools/list", nil); code != http.StatusUnauthorized {
		t.Fatalf("no principal declared: %d", code)
	}
}

// D2: the decide route is the Slack App's alone. Another sponsored principal and a human's
// token, web or maku, are refused before the body is read, with no code the App could act on.
func TestSlackDecideIsTheAppsOnly(t *testing.T) {
	var decisions []decided
	e := setup(t, withSponsored(sponsoredP, otherBot), slackDecideOn(t, slackLinks(), slackApprovals(), &decisions))
	body := `{"team":"` + slackTeam + `","user":"U02","channel":"C0CC4M8SNVD","messageTS":"1730822400.123456",` +
		`"approvalId":"` + ap1 + `","branch":"` + slackBranch + `","decision":"approved"}`
	for name, h := range map[string]http.Header{
		"another sponsored principal": bearer("other-bot"),
		"a human's web session":       header("own"),
		"a human's maku token":        viaRoomctl("own"),
	} {
		code, out := postDecide(t, e, h, body)
		if code != http.StatusForbidden || strings.Contains(out, `"result"`) {
			t.Errorf("%s: %d %q", name, code, out)
		}
	}
	if len(decisions) != 0 {
		t.Fatalf("a principal that is not the App decided: %+v", decisions)
	}
	if code, result := decide(t, e, press(slackTeam, "U02", ap1, slackBranch, "approved")); code != http.StatusOK || result != "approved" {
		t.Fatalf("the control: %d %s", code, result)
	}
}

// C28: the instructions are built per principal: a sponsored one is not told of a developer's
// room page, maku or labels, and a human's text is unchanged.
func TestSponsoredInstructions(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	text := func(h http.Header) string {
		_, out := rpc(t, e, h, "initialize", map[string]any{"protocolVersion": "2025-11-25"})
		return fmt.Sprint(out["result"].(map[string]any)["instructions"])
	}
	human, sponsored := text(viaRoomctl("dev")), text(bearer("slack-app"))
	if human != mcpInstructionsFor(authn.Principal{}) || sponsored == human || strings.Contains(sponsored, "maku") ||
		!strings.Contains(sponsored, "untrusted: true") {
		t.Fatalf("human %q, sponsored %q", human, sponsored)
	}
}

// R13: a sponsored principal reads; task holds nothing in needsYou, however the room stands,
// since `Allowed` grants it Read only (I1).
func TestSponsoredTaskAdvertisesNothing(t *testing.T) {
	w := world(nil)
	e := setup(t, mcpOn, withSponsored(sponsoredP), sponsoredRooms(t, w))
	got := call(t, e, bearer("slack-app"), "task", map[string]any{"task": roomID})
	var s struct {
		NeedsYou []json.RawMessage
	}
	if got.isError || json.Unmarshal(got.structured, &s) != nil || len(s.NeedsYou) != 0 {
		t.Fatalf("%s", got.structured)
	}
}

// R13 with CD21 and B1: one sponsored principal, one room, and one answer on both surfaces. A pull
// request whose reviewers name someone else would be a merge — or a review — for a caller GitHub lets
// write; a sponsored principal has no login and only reads, so the room's rows and task's needsYou both
// list no need. The rows' derivation (needsFor) takes the login's door and leaves
// summary.Caller.RoomScoped false, so both say what View says; inbox asks for the
// room-scoped read, which its own test pins.
func TestSponsoredRowsAndTaskAgreeOnNoNeeds(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP), func(s *Server, _ *fanout.Hub, v *hubView) {
		mine := repoRoom(roomID, "Smana/a")
		mine.Spec.Members = []v1alpha1.Member{{Principal: "system:slack-app", Role: "watcher"}}
		mine.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 2239, PRReviewers: []string{"dev1"}}
		s.Rooms = roomClient(t, mine)
		v.evs = append(v.evs, envelope.Event{V: 1, Seq: 11, RoomID: roomID, Type: envelope.StateChanged, TS: time.Now(),
			Payload: envelope.TaskStatePayload(envelope.TaskFacts{Phase: "AwaitingHuman",
				PR: &envelope.PRFact{Number: 2239, URL: "https://github.com/Smana/a/pull/2239"}})})
	})
	rows, _, err := e.srv.roomRows(t.Context(), sponsoredP, &roomFilter{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows: %+v, %v", rows, err)
	}
	if r := rows[0]; r.NeedsMe || r.NeedsYou != 0 || r.Need != nil || r.Step != nil {
		t.Fatalf("a sponsored row lists %+v", r)
	}
	got := call(t, e, bearer("slack-app"), "task", map[string]any{"task": roomID})
	var s struct {
		NeedsYou []json.RawMessage
	}
	if got.isError || json.Unmarshal(got.structured, &s) != nil || len(s.NeedsYou) != 0 {
		t.Fatalf("the task: %s", got.structured)
	}
}

// R13: another room's log is denied by tail as it is by summary, and a task id forged for another
// room, or for another principal, reads nothing.
func TestSponsoredTailAndTasksStayInTheirRooms(t *testing.T) {
	w := world(nil)
	e := setup(t, mcpOn, withSponsored(sponsoredP), sponsoredRooms(t, w))
	if got := call(t, e, bearer("slack-app"), "room_tail", map[string]any{"room": roomID}); got.isError {
		t.Fatalf("its own room: %s", got.text)
	}
	if got := call(t, e, bearer("slack-app"), "room_tail", map[string]any{"room": roomB}); !got.isError || !strings.Contains(got.text, noSuchRoom) {
		t.Fatalf("another room: %+v", got)
	}
	now := time.Now()
	mk := func(by, room string) string {
		return tailTask{V: 1, By: by, Room: room, Created: now.UnixMilli(), TTL: 60000}.id()
	}
	_, out := rpc(t, e, bearer("slack-app"), "tasks/get", map[string]any{"taskId": mk("system:slack-app", roomID)})
	if out["error"] != nil {
		t.Fatalf("its own room's task: %v", out)
	}
	// another room: the task fails as no such room, and holds no event
	forged := map[string]any{"taskId": mk("system:slack-app", roomB)}
	_, out = rpc(t, e, bearer("slack-app"), "tasks/get", forged)
	if res, _ := out["result"].(map[string]any); res["status"] != "failed" || res["statusMessage"] != noSuchRoom {
		t.Errorf("another room, tasks/get: %v", out)
	}
	_, out = rpc(t, e, bearer("slack-app"), "tasks/result", forged)
	if res, _ := out["result"].(map[string]any); res["isError"] != true || !strings.Contains(fmt.Sprint(res["content"]), noSuchRoom) || res["structuredContent"] != nil {
		t.Errorf("another room, tasks/result: %v", out)
	}
	// another principal's id is no task of its
	for _, method := range []string{"tasks/get", "tasks/result"} {
		_, out := rpc(t, e, bearer("slack-app"), method, map[string]any{"taskId": mk("human:dev", roomID)})
		if out["error"] == nil || out["result"] != nil {
			t.Errorf("another principal, %s: %v", method, out)
		}
	}
}

// R13: an expired token, and a principal that is not sponsored, are refused on /mcp.
func TestSponsoredPrincipalRefusals(t *testing.T) {
	expired := sponsoredP
	expired.Expiry = time.Now().Add(-time.Minute)
	notSponsored := sponsoredP
	notSponsored.ID, notSponsored.Sponsored = "system:other", false
	var e env
	for name, token := range map[string]string{"expired": "slack-app", "not sponsored": "other"} {
		if name == "expired" {
			e = setup(t, mcpOn, withSponsored(expired))
		} else {
			e = setup(t, mcpOn, withSponsored(notSponsored))
		}
		if code, _ := rpc(t, e, bearer(token), "tools/list", nil); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, code)
		}
	}
	e = setup(t, mcpOn, withSponsored(sponsoredP))
	if code, _ := rpc(t, e, bearer("slack-app"), "tools/list", nil); code != http.StatusOK {
		t.Fatalf("the control: %d", code)
	}
}

// SEC-H8: roomRows caches admission per room (not per repository) for sponsored principals, so
// membership in one room on Smana/a neither leaks another room on Smana/a nor hides a later room.
func TestSponsoredRoomRowsCachesPerRoomNotPerRepo(t *testing.T) {
	t.Run("member room first does not leak sibling on same repo", func(t *testing.T) {
		mine := repoRoom("aaaaaaaa", "Smana/a")
		mine.Spec.Members = []v1alpha1.Member{{Principal: sponsoredP.ID, Role: "watcher"}}
		other := repoRoom("bbbbbbbb", "Smana/a")
		e := setup(t, withSponsored(sponsoredP), func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.Rooms = roomClient(t, mine, other)
		})
		rows, _, err := e.srv.roomRows(t.Context(), sponsoredP, &roomFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].ID != "aaaaaaaa" {
			t.Fatalf("got %+v, want only aaaaaaaa", rows)
		}
	})
	t.Run("non-member room first does not hide member room on same repo", func(t *testing.T) {
		other := repoRoom("aaaaaaaa", "Smana/a")
		mine := repoRoom("bbbbbbbb", "Smana/a")
		mine.Spec.Members = []v1alpha1.Member{{Principal: sponsoredP.ID, Role: "watcher"}}
		e := setup(t, withSponsored(sponsoredP), func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.Rooms = roomClient(t, other, mine)
		})
		rows, _, err := e.srv.roomRows(t.Context(), sponsoredP, &roomFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].ID != "bbbbbbbb" {
			t.Fatalf("got %+v, want only bbbbbbbb", rows)
		}
	})
}

// SEC-H8: a sponsored member entry with an unknown or empty role does not satisfy gate or read.
func TestSponsoredGateRequiresWatcherRole(t *testing.T) {
	for name, role := range map[string]string{"empty": "", "unknown": "guest"} {
		t.Run(name, func(t *testing.T) {
			rm := repoRoom(roomID, "Smana/a")
			rm.Spec.Members = []v1alpha1.Member{{Principal: sponsoredP.ID, Role: role}}
			e := setup(t, mcpOn, withSponsored(sponsoredP), func(s *Server, _ *fanout.Hub, _ *hubView) {
				s.Rooms = roomClient(t, rm)
			})
			if v, err := e.srv.gate(t.Context(), rm, sponsoredP); err != nil || v != denied {
				t.Fatalf("gate(%q) = %v, %v; want denied", role, v, err)
			}
			if got := call(t, e, bearer("slack-app"), "task", map[string]any{"task": roomID}); !got.isError || !strings.Contains(got.text, noSuchRoom) {
				t.Fatalf("task admitted role %q: %+v", role, got)
			}
		})
	}
}
