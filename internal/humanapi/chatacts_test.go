// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/store"
)

// dmChannel is a Slack DM's channel id: the v5 cockpit's, which every Slack route now accepts.
const dmChannel = "D01234567"

// chatActsOn serves the chat action routes for system:slack-app on T01ABC over rig's proof: the
// chat links, the rig's rooms and GitHub gate and tasks for stop, retry and answer, the decide rig's
// store for decisions (when decisions is set, recording into it), the thread bindings threads
// (when set), and the test redactor.
func chatActsOn(t *testing.T, rig *chatRig, links chatLinkTable, tasks TaskActor, decisions *[]decided, threads ...*memThreads) option {
	t.Helper()
	return func(s *Server, h *fanout.Hub, v *hubView) {
		rig.proof.Providers[0].WorkspaceID = slackTeam
		s.ChatProof, s.ChatLinks = rig.proof, links
		s.Actor = &Actor{Redactor: testRedactor{}}
		if tasks != nil {
			slackActsRig(t, nil, slackGitHub(), tasks, true, false)(s, h, v)
			s.ChatAct, s.SlackStop = s.SlackStop, nil
		}
		if decisions != nil {
			slackDecideRig(t, slackDecideStore(slackLinks(), slackApprovals(), decisions))(s, h, v)
			s.ChatDecide, s.SlackDecide = s.SlackDecide, nil
		}
		if len(threads) > 0 {
			s.ChatThreads = threads[0]
		}
	}
}

// chatPost posts req to path as the App and returns the status and the result code.
func chatPost(t *testing.T, e env, path string, req ChatActionRequest) (int, string) {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	status, raw := postAct(t, e, path, bearer("slack-app"), string(body))
	return answerOf(t, status, raw)
}

// signedClick is an Events API click by user on action id with the signed value, as the adapter
// forwards it for room; a click carrying text is on a card that shows it in its maku_text block.
func signedClick(t *testing.T, user, actionID, value, room, text string) ChatActionRequest {
	t.Helper()
	var shown *string
	if text != "" {
		shown = &text
	}
	return shownClick(t, user, actionID, value, room, text, shown)
}

// shownClick is signedClick on a card whose maku_text block shows *shown (none when nil).
func shownClick(t *testing.T, user, actionID, value, room, text string, shown *string) ChatActionRequest {
	t.Helper()
	req := signedAction(cardActions(t, slackTeam, user, actionID, value, shown), chatSecret, text)
	req.Room = room
	return req
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestChatActs_AcceptsDMChannelsAndProof(t *testing.T) {
	links := chatLinkTable{"slack/" + slackTeam + "/U02": "own", "slack/" + slackTeam + "/U07": "dana"}
	roomValue := mustJSON(t, map[string]string{"room": roomID, "by": "U02"})

	t.Run("legacy routes take a DM channel", func(t *testing.T) {
		ff, tasks := newFakeFactoryActs(t, "stopped")
		e := setup(t, withSponsored(sponsoredP), slackActsRig(t, &countingLinks{links: slackLinks()}, slackGitHub(), tasks, true, false),
			slackAnswerRig(t, &countingLinks{links: slackLinks()}, slackGitHub(), tasks, true),
			slackDecideOn(t, slackLinks(), slackApprovals(), &[]decided{}))
		stop := actPress(slackTeam, "U02", roomID)
		stop.Channel = dmChannel
		if got, res := callAct(t, e, slackStopPath, stop); got != http.StatusOK || res != "stopped" {
			t.Fatalf("stop from a DM: %d %s", got, res)
		}
		ff.mu.Lock()
		ff.result = "answered"
		ff.mu.Unlock()
		ans := answerPress(slackTeam, "U02", roomID, "use task check")
		ans.Channel = dmChannel
		if got, res := callAnswer(t, e, ans); got != http.StatusOK || res != "answered" {
			t.Fatalf("answer from a DM: %d %s", got, res)
		}
		// The legacy routes send no proof word: the factory records nothing new for them (R3).
		for _, c := range ff.recorded() {
			if c.proof != "" {
				t.Fatalf("a legacy route sent a proof word: %+v", c)
			}
		}
		dec := press(slackTeam, "U02", ap1, slackBranch, store.ApprovalApproved)
		dec.Channel = dmChannel
		if got, res := decide(t, e, dec); got != http.StatusOK || res != store.ApprovalApproved {
			t.Fatalf("decision from a DM: %d %s", got, res)
		}
		// Neither a channel nor a DM: still refused before any read.
		stop.Channel = "X01234567"
		if got, res := callAct(t, e, slackStopPath, stop); got != http.StatusBadRequest || res != slackBadRequest {
			t.Fatalf("unknown channel kind: %d %s", got, res)
		}
	})

	t.Run("signed stop runs the proof and binds the room", func(t *testing.T) {
		ff, tasks := newFakeFactoryActs(t, "stopped")
		rig := newChatRig(t, config.ChatTransportEvents, false)
		e := setup(t, withSponsored(sponsoredP), chatActsOn(t, rig, links, tasks, nil))

		click := signedClick(t, "U02", "confirm:stop", roomValue, roomID, "")
		if got, res := chatPost(t, e, chatStopPath, click); got != http.StatusOK || res != "stopped" {
			t.Fatalf("signed stop: %d %s", got, res)
		}
		calls := ff.recorded()
		if len(calls) != 1 || calls[0].path != "/v1/tasks/"+roomID+"/stops" || calls[0].onBehalfOf != "chat:slack:"+slackTeam+"/U02" ||
			calls[0].proof != "signed" {
			t.Fatalf("factory calls = %+v", calls)
		}
		// The same signed bytes again: the fence refuses them.
		if got, res := chatPost(t, e, chatStopPath, click); got != http.StatusConflict || res != "replay_detected" {
			t.Fatalf("replay: %d %s", got, res)
		}
		// A signed click on room A replayed against room B: refused before any side effect.
		moved := signedClick(t, "U02", "confirm:stop", roomValue, roomB, "")
		moved.Proof.Headers = signedHeaders(chatSecret, chatNow.Add(time.Second), mustDecode(t, moved))
		if got, res := chatPost(t, e, chatStopPath, moved); got != http.StatusForbidden || res != "target_mismatch" {
			t.Fatalf("room swap: %d %s", got, res)
		}
		noRoom := signedClick(t, "U02", "confirm:stop", `{}`, roomID, "")
		if got, res := chatPost(t, e, chatStopPath, noRoom); got != http.StatusForbidden || res != "target_mismatch" {
			t.Fatalf("value binds no room: %d %s", got, res)
		}
		// A stop is only ever its Confirm: a <kind>:<sub> button would skip by and confirmTTL.
		if got, res := chatPost(t, e, chatStopPath, signedClick(t, "U07", "stop:now", roomValue, roomID, "")); got != http.StatusForbidden || res != "action_mismatch" {
			t.Fatalf("stop:now: %d %s", got, res)
		}
		// A signed retry click is never a stop.
		retry := signedClick(t, "U02", "confirm:retry_deeper", roomValue, roomID, "")
		if got, res := chatPost(t, e, chatStopPath, retry); got != http.StatusForbidden || res != "action_mismatch" {
			t.Fatalf("retry click on stop: %d %s", got, res)
		}
		// A Confirm posted for one user, clicked by another; a card older than confirmTTL.
		if got, res := chatPost(t, e, chatStopPath, signedClick(t, "U07", "confirm:stop", roomValue, roomID, "")); got != http.StatusForbidden || res != "not_requester" {
			t.Fatalf("another user's Confirm: %d %s", got, res)
		}
		noBy := signedClick(t, "U02", "confirm:stop", mustJSON(t, map[string]string{"room": roomID}), roomID, "")
		if got, res := chatPost(t, e, chatStopPath, noBy); got != http.StatusForbidden || res != "not_requester" {
			t.Fatalf("a Confirm naming no requester: %d %s", got, res)
		}
		old := blockActions(t, slackTeam, "U02", "confirm:stop", roomValue)
		old = bytes.ReplaceAll(old, []byte("1764419990.000200"), []byte("1764410000.000200")) // the card, ~3 h before the click
		stale := signedAction(old, chatSecret, "")
		stale.Room = roomID
		if got, res := chatPost(t, e, chatStopPath, stale); got != http.StatusConflict || res != "confirm_expired" {
			t.Fatalf("an expired Confirm: %d %s", got, res)
		}
		// An unlinked clicker reaches no factory.
		stranger := signedClick(t, "U99", "confirm:stop", mustJSON(t, map[string]string{"room": roomID, "by": "U99"}), roomID, "")
		if got, res := chatPost(t, e, chatStopPath, stranger); got != http.StatusOK || res != slackNotLinked {
			t.Fatalf("unlinked: %d %s", got, res)
		}
		if n := len(ff.recorded()); n != 1 {
			t.Fatalf("refusals reached the factory: %d calls", n)
		}
	})

	t.Run("signed retry deeper and answer", func(t *testing.T) {
		ff, tasks := newFakeFactoryActs(t, "stepped_up")
		rig := newChatRig(t, config.ChatTransportEvents, false)
		e := setup(t, withSponsored(sponsoredP), chatActsOn(t, rig, links, tasks, nil))
		// retry:deeper is no longer the grammar: a deeper retry is its own Confirm, by-bound.
		if got, res := chatPost(t, e, chatRetryPath, signedClick(t, "U02", "retry:deeper", roomValue, roomID, "")); got != http.StatusForbidden || res != "action_mismatch" {
			t.Fatalf("retry:deeper: %d %s", got, res)
		}
		if got, res := chatPost(t, e, chatRetryPath, signedClick(t, "U07", "confirm:retry_deeper", roomValue, roomID, "")); got != http.StatusForbidden || res != "not_requester" {
			t.Fatalf("another user's deeper retry: %d %s", got, res)
		}
		if got, res := chatPost(t, e, chatRetryPath, signedClick(t, "U02", "confirm:retry_deeper", roomValue, roomID, "")); got != http.StatusOK || res != "stepped_up" {
			t.Fatalf("retry deeper: %d %s", got, res)
		}
		if calls := ff.recorded(); len(calls) != 1 || calls[0].path != "/v1/tasks/"+roomID+"/retries" || calls[0].proof != "signed" {
			t.Fatalf("factory calls = %+v", calls)
		}

		ff.mu.Lock()
		ff.result = "answered"
		ff.mu.Unlock()
		text := "use task check"
		bound := mustJSON(t, map[string]string{"room": roomID, "th": TextHash(text), "by": "U07"})
		if got, res := chatPost(t, e, chatAnswerPath, signedClick(t, "U07", "confirm:answer", bound, roomID, text)); got != http.StatusOK || res != "answered" {
			t.Fatalf("answer: %d %s", got, res)
		}
		// A secret in the confirmed text is refused before the factory reads it.
		secret := "token SECRET here"
		sb := mustJSON(t, map[string]string{"room": roomID, "th": TextHash(secret), "by": "U07"})
		if got, res := chatPost(t, e, chatAnswerPath, signedClick(t, "U07", "confirm:answer", sb, roomID, secret)); got != http.StatusBadRequest || res != "secret_detected" {
			t.Fatalf("secret: %d %s", got, res)
		}
		if calls := ff.recorded(); len(calls) != 2 || calls[1].path != "/v1/tasks/"+roomID+"/answers" || calls[1].proof != "signed" {
			t.Fatalf("factory calls = %+v", calls)
		}
	})

	t.Run("signed decision binds room, approval and the sub-action", func(t *testing.T) {
		var decisions []decided
		rig := newChatRig(t, config.ChatTransportEvents, false)
		e := setup(t, withSponsored(sponsoredP), chatActsOn(t, rig, links, nil, &decisions))
		value := mustJSON(t, map[string]string{"room": roomID, "approval": ap1, "branch": slackBranch})
		line := intent.DecideLine("Smana/a", slackBranch, "")
		showing := func(actionID, v, room, approval string, shown *string) ChatActionRequest {
			req := shownClick(t, "U02", actionID, v, room, "", shown)
			req.Approval, req.Branch = approval, slackBranch
			return req
		}
		at := func(actionID, v, room, approval string) ChatActionRequest {
			return showing(actionID, v, room, approval, &line)
		}
		// The card a maintainer read must be the approval the value names (v5 §3.3 step 5).
		lie := intent.DecideLine("Smana/b", slackBranch, "")
		if got, res := chatPost(t, e, chatDecidePath, showing("decide:approve", value, roomID, ap1, &lie)); got != http.StatusBadRequest || res != "text_hash_mismatch" {
			t.Fatalf("a card showing another push: %d %s", got, res)
		}
		if got, res := chatPost(t, e, chatDecidePath, showing("decide:approve", value, roomID, ap1, nil)); got != http.StatusBadRequest || res != "text_hash_mismatch" {
			t.Fatalf("a card showing no push: %d %s", got, res)
		}
		if got, res := chatPost(t, e, chatDecidePath, at("confirm:decide", value, roomID, ap1)); got != http.StatusForbidden || res != "action_mismatch" {
			t.Fatalf("confirm:decide: %d %s", got, res)
		}
		if got, res := chatPost(t, e, chatDecidePath, at("decide:maybe", value, roomID, ap1)); got != http.StatusForbidden || res != "action_mismatch" {
			t.Fatalf("decide:maybe: %d %s", got, res)
		}
		other := mustJSON(t, map[string]string{"room": roomID, "approval": ap5, "branch": slackBranch})
		if got, res := chatPost(t, e, chatDecidePath, at("decide:approve", other, roomID, ap1)); got != http.StatusForbidden || res != "target_mismatch" {
			t.Fatalf("approval swap: %d %s", got, res)
		}
		// A value that names no branch admits none in the request.
		noBranch := mustJSON(t, map[string]string{"room": roomID, "approval": ap1})
		if got, res := chatPost(t, e, chatDecidePath, at("decide:approve", noBranch, roomID, ap1)); got != http.StatusForbidden || res != "target_mismatch" {
			t.Fatalf("a branch the value does not name: %d %s", got, res)
		}
		// The value and the request agree, but the approval is not the room's.
		elsewhere := mustJSON(t, map[string]string{"room": roomB, "approval": ap1, "branch": slackBranch})
		if got, res := chatPost(t, e, chatDecidePath, at("decide:approve", elsewhere, roomB, ap1)); got != http.StatusForbidden || res != "target_mismatch" {
			t.Fatalf("approval of another room: %d %s", got, res)
		}
		if got, res := chatPost(t, e, chatDecidePath, at("decide:approve", value, roomID, ap1)); got != http.StatusOK || res != store.ApprovalApproved {
			t.Fatalf("approve: %d %s", got, res)
		}
		// The decided event records the proof word, and the legacy surface's idempotency scope.
		if len(decisions) != 1 || decisions[0].proof != "signed" || decisions[0].originClient != "human:own:slack:"+ap1 {
			t.Fatalf("decisions = %+v", decisions)
		}
	})

	t.Run("a signed decision on a digest-bound push shows its bundle", func(t *testing.T) {
		const apDigest = "01ARZ3NDEKTSV4RRFFQ69G5FB0"
		digest := strings.Repeat("0123456789abcdef", 4)
		row := slackRow(apDigest, roomID, slackRun, slackBranch)
		row.BindingDigest, row.BindingOutput = digest, "out-1"
		aps := slackApprovals()
		aps[apDigest] = row
		var decisions []decided
		rig := newChatRig(t, config.ChatTransportEvents, false)
		digestRig := func(s *Server, h *fanout.Hub, v *hubView) {
			slackDecideRig(t, slackDecideStore(slackLinks(), aps, &decisions))(s, h, v)
			s.ChatDecide, s.SlackDecide = s.SlackDecide, nil
		}
		e := setup(t, withSponsored(sponsoredP), chatActsOn(t, rig, links, nil, nil), digestRig)
		value := mustJSON(t, map[string]string{"room": roomID, "approval": apDigest, "branch": slackBranch})
		at := func(shown string) ChatActionRequest {
			req := shownClick(t, "U02", "decide:approve", value, roomID, "", &shown)
			req.Approval, req.Branch = apDigest, slackBranch
			return req
		}
		// The line without the bundle is not what a digest-bound approval's card must show.
		if got, res := chatPost(t, e, chatDecidePath, at(intent.DecideLine("Smana/a", slackBranch, ""))); got != http.StatusBadRequest || res != "text_hash_mismatch" {
			t.Fatalf("a card hiding the bundle: %d %s", got, res)
		}
		other := strings.Repeat("f", 64)
		if got, res := chatPost(t, e, chatDecidePath, at(intent.DecideLine("Smana/a", slackBranch, other))); got != http.StatusBadRequest || res != "text_hash_mismatch" {
			t.Fatalf("a card showing another bundle: %d %s", got, res)
		}
		line := intent.DecideLine("Smana/a", slackBranch, digest)
		if !strings.HasSuffix(line, ", bundle 0123456789ab") {
			t.Fatalf("line = %q", line)
		}
		if got, res := chatPost(t, e, chatDecidePath, at(line)); got != http.StatusOK || res != store.ApprovalApproved {
			t.Fatalf("the bundle's own line: %d %s", got, res)
		}
		if len(decisions) != 1 {
			t.Fatalf("decisions = %+v", decisions)
		}
	})

	t.Run("a signed click is bound to the room's thread", func(t *testing.T) {
		ff, tasks := newFakeFactoryActs(t, "stopped")
		rig := newChatRig(t, config.ChatTransportEvents, false)
		threads := &memThreads{}
		for _, th := range []store.ChatThread{
			{Provider: "slack", Workspace: slackTeam, Channel: "D0CHAT", Thread: "1764419000.000100", RoomID: roomID},
			{Provider: "slack", Workspace: slackTeam, Channel: "D0ELSE", Thread: "1764419000.000100", RoomID: roomB},
		} {
			if err := threads.UpsertChatThread(t.Context(), th, chatNow); err != nil {
				t.Fatal(err)
			}
		}
		e := setup(t, withSponsored(sponsoredP), chatActsOn(t, rig, links, tasks, nil, threads))
		if got, res := chatPost(t, e, chatStopPath, signedClick(t, "U02", "confirm:stop", roomValue, roomID, "")); got != http.StatusOK || res != "stopped" {
			t.Fatalf("a click in the room's own thread: %d %s", got, res)
		}
		other := mustJSON(t, map[string]string{"room": roomB, "by": "U02"})
		if got, res := chatPost(t, e, chatStopPath, signedClick(t, "U02", "confirm:stop", other, roomB, "")); got != http.StatusForbidden || res != "target_mismatch" {
			t.Fatalf("a click pointed at a room living in another thread: %d %s", got, res)
		}
		if n := len(ff.recorded()); n != 1 {
			t.Fatalf("factory calls = %d, want 1", n)
		}
	})

	t.Run("socket stop takes the identity envelope; socket decision fails closed", func(t *testing.T) {
		ff, tasks := newFakeFactoryActs(t, "stopped")
		rig := newChatRig(t, config.ChatTransportSocket, false)
		e := setup(t, withSponsored(sponsoredP), chatActsOn(t, rig, links, tasks, &[]decided{}))
		req := ChatActionRequest{Provider: "slack", Transport: config.ChatTransportSocket, Room: roomID, Action: "confirm:stop",
			Workspace: slackTeam, User: "U02", Channel: dmChannel, Thread: "1764419000.000100"}
		if got, res := chatPost(t, e, chatStopPath, req); got != http.StatusOK || res != "stopped" {
			t.Fatalf("socket stop: %d %s", got, res)
		}
		if calls := ff.recorded(); len(calls) != 1 || calls[0].onBehalfOf != "chat:slack:"+slackTeam+"/U02" || calls[0].proof != "unsigned" {
			t.Fatalf("factory calls = %+v", calls)
		}
		req.User = "bob"
		if got, res := chatPost(t, e, chatStopPath, req); got != http.StatusBadRequest || res != slackBadRequest {
			t.Fatalf("malformed user: %d %s", got, res)
		}
		dec := ChatActionRequest{Provider: "slack", Transport: config.ChatTransportSocket, Room: roomID, Action: "decide:approve",
			Workspace: slackTeam, User: "U02", Approval: ap1, Branch: slackBranch}
		if got, res := chatPost(t, e, chatDecidePath, dec); got != http.StatusForbidden || res != "unsigned_decisions_disabled" {
			t.Fatalf("socket decision: %d %s", got, res)
		}
	})
}

// mustDecode is req's raw provider body, decoded from its proof.
func mustDecode(t *testing.T, req ChatActionRequest) []byte {
	t.Helper()
	p, err := req.Proof.raw()
	if err != nil {
		t.Fatal(err)
	}
	return p.Body
}

// intent_classify takes a DM's channel id, in its check and in the schema it publishes (v5 Bug #6).
func TestIntentClassify_AcceptsDMChannel(t *testing.T) {
	a := intentArgs{Team: slackTeam, User: "U02", Channel: dmChannel, Reply: "stop it", Phase: "running"}
	if !a.shaped() {
		t.Fatal("a DM channel is refused by the check")
	}
	var schema struct {
		Properties map[string]struct {
			Pattern string `json:"pattern"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(intentClassifySchema, &schema); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(schema.Properties["channel"].Pattern).MatchString(dmChannel) {
		t.Fatalf("the schema's channel pattern %q refuses a DM", schema.Properties["channel"].Pattern)
	}
}
