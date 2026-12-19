// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

// standingFactoryRoom is a factory room on Smana/a with Bob listed by GitHub login as approver.
func standingFactoryRoom() *v1alpha1.Room {
	r := repoRoom(roomID, "Smana/a")
	r.Spec.Owner = "system:factory"
	r.Spec.Driver = "system:factory"
	r.Spec.Members = []v1alpha1.Member{
		{Principal: "system:slack-app", Role: "watcher"},
		{Principal: "github:Bob", Role: "watcher", Approver: true},
		{Principal: "github:Carol", Role: "watcher", Approver: true},
	}
	r.Status.PendingApprovals = 1
	return r
}

// D2: a non-admin writer on a factory room gets Collaborator standing on the WebSocket snapshot and
// can Queue, SteerNow, answer, retry, plan and stop without manual room membership; cannot Decide.
func TestStandingWebUINonAdminWriterOnFactoryRoom(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"dave", "bob", "carol"}})
	w.writes = map[string][]string{"Smana/a": {"dave", "bob"}}
	actL := &actLog{
		st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3, FallbackDriver: "system:factory"},
		approvals: map[string]store.Approval{
			ap1: {ID: ap1, RoomID: roomID, RunID: slackRun, Class: "forge.pr", State: store.ApprovalPending,
				RequestedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)},
		},
	}
	fa := &fakeRoomActs{
		answerRes: "answered_restarted",
		planRes:   "plan_approved",
		retryRes:  runrequest.RetryResult{Result: "retried"},
		cancelRes: "cancelled",
	}
	e := setup(t, w.option(), func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Rooms = roomClient(t, standingFactoryRoom())
		s.RoomActs = []string{"answer", "retry", "split", "plan", "stop"}
		s.Actor = &Actor{
			Log: actL, Runs: s.Runs, Groups: groups, Redactor: testRedactor{},
			Cancels: fa, Retries: fa, Answers: fa, Splits: fa, Plans: fa,
		}
		if rw, ok := s.Runs.(*runwatch.Watcher); ok {
			rw.Upsert(t.Context(), slackRunClaim(slackRun, roomID, slackBranch))
		}
		v.approvals = []store.Approval{actL.approvals[ap1]}
	})

	// GET /api/rooms reports Collaborator without Approver for dave.
	rows := rowsFor(t, e, "", header("dave"))
	if len(rows) != 1 || rows[0].You.Role != "collaborator" || rows[0].You.Approver {
		t.Fatalf("GET /api/rooms for writer dave: %+v", rows)
	}

	c, _, err := connect(t, e, header("dave", "X-Test-Token", "tok-dave"))
	if err != nil {
		t.Fatal(err)
	}
	send(t, c, hello(nil, 0))
	snap := read(t, c)
	if snap.Type != wire.FrameState || snap.Snapshot == nil {
		t.Fatalf("first frame = %+v", snap)
	}
	if snap.Snapshot.You.Role != "collaborator" || snap.Snapshot.You.Approver || !snap.Snapshot.You.WebUI {
		t.Fatalf("you = %+v, want collaborator non-approver webUI", snap.Snapshot.You)
	}
	// Drain sync + initial replay events.
	for range 11 {
		read(t, c)
	}

	var seq int64
	sendAct := func(action Action) wire.ServerFrame {
		t.Helper()
		seq++
		raw, err := json.Marshal(action)
		if err != nil {
			t.Fatal(err)
		}
		send(t, c, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: seq, Action: raw})
		return ack(t, c)
	}

	for _, tc := range []struct {
		name   string
		action Action
	}{
		{"queue", Action{Kind: "message", Text: "check edge case", Delivery: "queued"}},
		{"steer_now", Action{Kind: "steer_now", Text: "fix typo first"}},
		{"answer", Action{Kind: "answer", Text: "use Go 1.27"}},
		{"retry", Action{Kind: "retry"}},
		{"plan", Action{Kind: "plan", Decision: "approve"}},
		{"stop", Action{Kind: "stop"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if f := sendAct(tc.action); f.Rejected != "" {
				t.Fatalf("%s rejected: %+v", tc.name, f)
			}
		})
	}

	// Non-maintainer writer cannot decide approvals.
	if f := sendAct(Action{Kind: "decide", ApprovalID: ap1, Decision: "approved"}); f.Rejected != rejectNotPermitted {
		t.Fatalf("non-maintainer decide: %+v, want %s", f, rejectNotPermitted)
	}
}

// D2: a non-admin maintainer (CanWrite + listed in github:<login> approvers, case-insensitively)
// gets Collaborator + Approver on Web UI, sees the pending approval in /api/rooms and /api/needs,
// and can decide it on the Web UI.
func TestStandingWebUINonAdminMaintainerDecidesApproval(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"bob"}})
	w.writes = map[string][]string{"Smana/a": {"bob"}}
	ap := store.Approval{
		ID: ap1, RoomID: roomID, RunID: slackRun, Class: "forge.pr", State: store.ApprovalPending,
		RequestedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour),
	}
	actL := &actLog{
		st:        store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3},
		approvals: map[string]store.Approval{ap1: ap},
	}
	e := setup(t, needsOn, w.option(), func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Rooms = roomClient(t, standingFactoryRoom())
		s.Actor = &Actor{Log: actL, Runs: s.Runs, Groups: groups, Redactor: testRedactor{}}
		v.approvals = []store.Approval{ap}
	})

	rows := rowsFor(t, e, "", header("bob"))
	if len(rows) != 1 || rows[0].You.Role != "collaborator" || !rows[0].You.Approver || rows[0].NeedsYou != 1 {
		t.Fatalf("GET /api/rooms for maintainer bob: %+v", rows)
	}
	needs, code := needsOf(t, e, "", header("bob"))
	if code != http.StatusOK || len(needs.Items) != 1 {
		t.Fatalf("GET /api/needs for maintainer bob: %d %+v", code, needs)
	}

	c, _, err := connect(t, e, header("bob"))
	if err != nil {
		t.Fatal(err)
	}
	send(t, c, hello(nil, 0))
	snap := read(t, c)
	if snap.Snapshot == nil || snap.Snapshot.You.Role != "collaborator" || !snap.Snapshot.You.Approver {
		t.Fatalf("snapshot you = %+v, want collaborator approver", snap.Snapshot)
	}
	send(t, c, wire.ClientFrame{
		Type:      wire.FrameAct,
		ClientSeq: 1,
		Action:    json.RawMessage(`{"kind":"decide","approvalId":"` + ap1 + `","decision":"approved"}`),
	})
	if f := ack(t, c); f.Rejected != "" || f.Seq == 0 {
		t.Fatalf("maintainer decide: %+v", f)
	}
	if len(actL.decisions) != 1 || actL.decisions[0] != "human:bob approved " {
		t.Fatalf("decisions = %v", actL.decisions)
	}
}

// D2: a non-admin reader (CanRead only, !CanWrite — even if listed in github: approvers) stays
// Watcher without Approver and is refused Queue, SteerNow, Decide, and task acts.
func TestStandingWebUINonAdminReaderStaysWatcher(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"carol"}})
	actL := &actLog{
		st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3},
		approvals: map[string]store.Approval{
			ap1: {ID: ap1, RoomID: roomID, RunID: slackRun, Class: "forge.pr", State: store.ApprovalPending,
				RequestedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)},
		},
	}
	e := setup(t, w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Rooms = roomClient(t, standingFactoryRoom())
		s.RoomActs = []string{"answer", "retry", "split", "plan", "stop"}
		s.Actor = &Actor{Log: actL, Runs: s.Runs, Groups: groups, Redactor: testRedactor{}}
	})

	c, _, err := connect(t, e, header("carol", "X-Test-Token", "tok-carol"))
	if err != nil {
		t.Fatal(err)
	}
	send(t, c, hello(nil, 0))
	snap := read(t, c)
	if snap.Snapshot == nil || snap.Snapshot.You.Role != "watcher" || snap.Snapshot.You.Approver {
		t.Fatalf("reader snapshot you = %+v, want watcher non-approver", snap.Snapshot)
	}
	for range 11 {
		read(t, c)
	}

	var seq int64
	for _, tc := range []struct {
		name   string
		action Action
	}{
		{"queue", Action{Kind: "message", Text: "nope", Delivery: "queued"}},
		{"steer_now", Action{Kind: "steer_now", Text: "nope"}},
		{"decide", Action{Kind: "decide", ApprovalID: ap1, Decision: "approved"}},
		{"answer", Action{Kind: "answer", Text: "nope"}},
		{"stop", Action{Kind: "stop"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seq++
			raw, _ := json.Marshal(tc.action)
			send(t, c, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: seq, Action: raw})
			if f := ack(t, c); f.Rejected != rejectNotPermitted {
				t.Fatalf("reader %s: %+v, want %s", tc.name, f, rejectNotPermitted)
			}
		})
	}
}

// D16: a non-admin writer on an ad-hoc human-owned room automatically gets Collaborator standing
// without manual invitation, while owner-only acts (close, invite) stay refused.
func TestStandingAdHocRoomWriterIsCollaborator(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"alice", "bob"}})
	w.writes = map[string][]string{"Smana/a": {"alice", "bob"}}
	adHoc := repoRoom(roomID, "Smana/a")
	adHoc.Spec.Owner = "human:alice"
	adHoc.Spec.Driver = "human:alice"
	adHoc.Status.Driver = "human:alice"
	actL := &actLog{st: store.RoomState{ID: roomID, Driver: "human:alice", DriverEpoch: 1}}
	e := setup(t, w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Rooms = roomClient(t, adHoc)
		s.Actor = &Actor{Log: actL, Runs: s.Runs, Groups: groups, Redactor: testRedactor{}}
	})

	c, _, err := connect(t, e, header("bob"))
	if err != nil {
		t.Fatal(err)
	}
	send(t, c, hello(nil, 0))
	snap := read(t, c)
	if snap.Snapshot == nil || snap.Snapshot.You.Role != "collaborator" || snap.Snapshot.You.Approver {
		t.Fatalf("ad-hoc writer you = %+v, want collaborator non-approver", snap.Snapshot)
	}
	for range 11 {
		read(t, c)
	}
	send(t, c, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 1,
		Action: json.RawMessage(`{"kind":"message","text":"looks good","delivery":"queued"}`)})
	if f := ack(t, c); f.Rejected != "" {
		t.Fatalf("ad-hoc writer queue: %+v", f)
	}
	send(t, c, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 2,
		Action: json.RawMessage(`{"kind":"close"}`)})
	if f := ack(t, c); f.Rejected != rejectNotPermitted {
		t.Fatalf("ad-hoc writer close: %+v, want %s", f, rejectNotPermitted)
	}
}

// D2: when GitHub standing lookup fails past the cache, acts fail closed with access_unverified
// (never silently falling back), including for explicit Room CR owners and members on an open
// WebSocket; a deactivated user (ghidentity.ErrInactive) fails closed with not_permitted.
func TestStandingFailsClosedOnGitHubError(t *testing.T) {
	t.Run("non-admin writer during outage gets access_unverified", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dave"}})
		w.writes = map[string][]string{"Smana/a": {"dave"}}
		actL := &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3}}
		var steered []string
		e := setup(t, w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.Rooms = roomClient(t, standingFactoryRoom())
			s.Actor = &Actor{
				Log: actL, Runs: s.Runs, Groups: groups, Redactor: testRedactor{},
				OnSteer: func(_ context.Context, via, outcome string) { steered = append(steered, via+":"+outcome) },
			}
		})
		c, _, err := connect(t, e, header("dave"))
		if err != nil {
			t.Fatal(err)
		}
		send(t, c, hello(nil, 0))
		if snap := read(t, c); snap.Snapshot == nil || snap.Snapshot.You.Role != "collaborator" {
			t.Fatalf("initial snapshot = %+v", snap.Snapshot)
		}
		for range 11 {
			read(t, c)
		}
		// Expire the cache and bring GitHub down: acts must fail closed with access_unverified.
		w.set(func() { w.down, w.now = true, w.now.Add(10*time.Minute) })
		send(t, c, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 1,
			Action: json.RawMessage(`{"kind":"message","text":"after outage","delivery":"queued"}`)})
		if f := ack(t, c); f.Rejected != reasonAccessUnverified {
			t.Fatalf("queue after GitHub outage: %+v, want %s", f, reasonAccessUnverified)
		}
		send(t, c, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 2,
			Action: json.RawMessage(`{"kind":"steer_now","text":"after outage"}`)})
		if f := ack(t, c); f.Rejected != reasonAccessUnverified {
			t.Fatalf("steer_now after GitHub outage: %+v, want %s", f, reasonAccessUnverified)
		}
		if len(steered) != 1 || steered[0] != ViaWeb+":refused" {
			t.Fatalf("steer outcomes = %v, want [web:refused]", steered)
		}
	})

	t.Run("explicit CR owner and member approver fail closed on outage and deactivation", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			user   string
			action string
			outage func(*gitHubWorld)
			want   string
		}{
			{
				name:   "CR owner during GitHub outage",
				user:   "own",
				action: `{"kind":"message","text":"still acting","delivery":"queued"}`,
				outage: func(w *gitHubWorld) { w.down = true },
				want:   reasonAccessUnverified,
			},
			{
				name:   "CR owner after deactivation",
				user:   "own",
				action: `{"kind":"message","text":"after disable","delivery":"queued"}`,
				outage: func(w *gitHubWorld) { w.inactive["own"] = true },
				want:   rejectNotPermitted,
			},
			{
				name:   "CR member approver during GitHub outage",
				user:   "apr",
				action: `{"kind":"decide","approvalId":"` + ap1 + `","decision":"approved"}`,
				outage: func(w *gitHubWorld) { w.down = true },
				want:   reasonAccessUnverified,
			},
			{
				name:   "CR member approver after deactivation",
				user:   "apr",
				action: `{"kind":"decide","approvalId":"` + ap1 + `","decision":"approved"}`,
				outage: func(w *gitHubWorld) { w.inactive["apr"] = true },
				want:   rejectNotPermitted,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				w := world(map[string][]string{"Smana/a": {"own", "apr"}})
				w.writes = map[string][]string{"Smana/a": {"own", "apr"}}
				room := repoRoom(roomID, "Smana/a")
				room.Spec.Owner = "human:own"
				room.Spec.Members = []v1alpha1.Member{{Principal: "human:apr", Role: "collaborator", Approver: true}}
				ap := store.Approval{
					ID: ap1, RoomID: roomID, RunID: slackRun, Class: "forge.pr", State: store.ApprovalPending,
					RequestedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour),
				}
				actL := &actLog{
					st:        store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3},
					approvals: map[string]store.Approval{ap1: ap},
				}
				e := setup(t, w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
					s.Rooms = roomClient(t, room)
					s.Actor = &Actor{Log: actL, Runs: s.Runs, Groups: groups, Redactor: testRedactor{}}
				})
				c, _, err := connect(t, e, header(tc.user))
				if err != nil {
					t.Fatal(err)
				}
				send(t, c, hello(nil, 0))
				for range 12 { // state + sync + 10 replay events
					read(t, c)
				}
				w.set(func() { tc.outage(w); w.now = w.now.Add(10 * time.Minute) })
				send(t, c, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 1, Action: json.RawMessage(tc.action)})
				if f := ack(t, c); f.Rejected != tc.want {
					t.Fatalf("%s: got %+v, want %s", tc.name, f, tc.want)
				}
			})
		}
	})
}

// D2: POST /api/chat/steers on a factory room succeeds for any linked human with CanWrite on the
// repository, and fails closed for readers, unlinked accounts, and GitHub outages.
func TestStandingChatSteerOnFactoryRoom(t *testing.T) {
	links := chatLinkTable{
		"slack/" + slackTeam + "/U08": "writer",
		"slack/" + slackTeam + "/U07": "dana",
		"slack/" + slackTeam + "/U04": "nogh",
		"slack/" + slackTeam + "/U05": "boom",
		"slack/" + slackTeam + "/U06": "nowrite",
	}
	e := newLoop(t, config.ChatTransportEvents, "Implementing", "", func(s *Server, _ *fanout.Hub, _ *hubView) {
		rooms := roomClient(t, standingFactoryRoom(), repoRoom(roomB, "Smana/b"))
		s.Rooms = rooms
		s.ChatLinks = links
		s.ChatAct.Rooms = rooms
		s.ChatDecide.Rooms = rooms
		s.ChatAct.Identity = s.ChatDecide.Identity
		s.ChatAct.Access = s.ChatDecide.Access
	})

	text := "check timeout handling"
	steerAs := func(user, nonce string) (int, string) {
		t.Helper()
		val := mustJSON(t, map[string]string{"room": roomID, "by": user, "th": TextHash(text), "n": nonce})
		status, res, _ := loopPost(t, e.env, chatSteerPath, signedClick(t, user, "confirm:steer", val, roomID, text))
		return status, res
	}

	if got, res := steerAs("U08", "1"); got != http.StatusOK || res != chatQueued {
		t.Fatalf("factory room writer steer: %d %s, want 200 %s", got, res, chatQueued)
	}
	e.acts.mu.Lock()
	q := append([]store.Queued(nil), e.acts.queue...)
	e.acts.mu.Unlock()
	if len(q) != 1 || q[0].Author != "human:writer" || q[0].Text != text {
		t.Fatalf("queue = %+v", q)
	}

	for name, tc := range map[string]struct {
		user string
		want string
	}{
		"reader without write":    {"U07", slackNotPermitted},
		"unlinked GitHub account": {"U04", slackNotLinked},
		"identity lookup error":   {"U05", slackLinkUnverified},
		"permission lookup error": {"U06", slackLinkUnverified},
	} {
		t.Run(name, func(t *testing.T) {
			if got, res := steerAs(tc.user, name); got != http.StatusOK || res != tc.want {
				t.Fatalf("%s: %d %s, want 200 %s", name, got, res, tc.want)
			}
		})
	}
}

// D2 + P18: a non-admin writer on a factory room can queue a note through MCP (CLI token) without
// manual room membership, while P18 still refuses WebUI-only acts (decide, steer_now).
func TestStandingMCPNonAdminWriterCanQueueRespectsP18(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"bob", "carol"}})
	w.writes = map[string][]string{"Smana/a": {"bob"}}
	actL := &actLog{
		st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3},
		approvals: map[string]store.Approval{
			ap1: {ID: ap1, RoomID: roomID, RunID: slackRun, Class: "forge.pr", State: store.ApprovalPending,
				RequestedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)},
		},
	}
	e := setup(t, mcpOn, w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Rooms = roomClient(t, standingFactoryRoom())
		s.Actor = &Actor{Log: actL, Runs: s.Runs, Groups: groups, Redactor: testRedactor{}}
	})

	// Linked writer bob queues through MCP on a factory room without explicit CR membership.
	if got := call(t, e, viaRoomctl("bob"), "task_note", map[string]any{"room": roomID, "text": "cover nil case"}); got.isError {
		t.Fatalf("MCP task_note by writer bob: %+v", got)
	}
	// Reader carol is still refused.
	if got := call(t, e, viaRoomctl("carol"), "task_note", map[string]any{"room": roomID, "text": "nope"}); got.code != rejectNotPermitted {
		t.Fatalf("MCP task_note by reader carol: %+v, want %s", got, rejectNotPermitted)
	}
	// P18: even though bob is an approver+writer, a non-web client (CLI/roomctl) cannot decide or steer_now.
	c, _, err := connect(t, e, viaRoomctl("bob"))
	if err != nil {
		t.Fatal(err)
	}
	send(t, c, hello(nil, 0))
	snap := read(t, c)
	if snap.Snapshot == nil || snap.Snapshot.You.Role != "collaborator" || !snap.Snapshot.You.Approver || snap.Snapshot.You.WebUI {
		t.Fatalf("CLI snapshot you = %+v, want collaborator approver non-webUI", snap.Snapshot)
	}
	for range 11 {
		read(t, c)
	}
	send(t, c, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 1,
		Action: json.RawMessage(`{"kind":"decide","approvalId":"` + ap1 + `","decision":"approved"}`)})
	if f := ack(t, c); f.Rejected != rejectNotPermitted {
		t.Fatalf("CLI decide by approver bob: %+v, want %s", f, rejectNotPermitted)
	}
	send(t, c, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 2,
		Action: json.RawMessage(`{"kind":"steer_now","text":"nope"}`)})
	if f := ack(t, c); f.Rejected != rejectNotPermitted {
		t.Fatalf("CLI steer_now by writer bob: %+v, want %s", f, rejectNotPermitted)
	}
}

// D2: on a room where the caller is explicitly owner in the CR, revoking GitHub write still refuses
// Slack steer with repository_permission.
func TestStandingChatSteerOwnerWithoutWriteReturnsRepositoryPermission(t *testing.T) {
	e := newLoop(t, config.ChatTransportEvents, "Implementing", "", func(s *Server, _ *fanout.Hub, _ *hubView) {
		g := &decideGitHub{writes: map[string]bool{}} // nobody has GitHub write
		g.gate(s.ChatDecide)
		s.ChatAct.Identity = s.ChatDecide.Identity
		s.ChatAct.Access = s.ChatDecide.Access
	})
	text := "check timeout handling"
	if got, res, _ := loopPost(t, e.env, chatSteerPath, signedClick(t, "U02", "confirm:steer", loopValue(t, text), roomID, text)); got != http.StatusOK || res != slackRepositoryPermission {
		t.Fatalf("owner without write: %d %s, want 200 %s", got, res, slackRepositoryPermission)
	}
}

// NIT: on a factory room, decideAs rejects a user who is neither a CR approver nor listed in
// github:<login> approvers before spending a GitHub CanWrite permission lookup.
func TestDecideAsSkipsCanWriteForUnlistedFactoryRoomUser(t *testing.T) {
	var permCalls int
	var decisions []decided
	e := setup(t, withSponsored(sponsoredP), slackDecideOn(t, slackLinks(), slackApprovals(), &decisions), factoryRoomA(t),
		func(s *Server, _ *fanout.Hub, _ *hubView) {
			orig := s.SlackDecide.Access.Perm
			s.SlackDecide.Access.Perm = func(ctx context.Context, owner, repo, login string) (string, error) {
				permCalls++
				return orig(ctx, owner, repo, login)
			}
		})
	// U02 (login "own") is not listed in factoryRoomA's github: approvers.
	if got, res := decide(t, e, press(slackTeam, "U02", ap1, slackBranch, "approved")); got != http.StatusOK || res != slackNotPermitted {
		t.Fatalf("unlisted user: %d %s, want 200 %s", got, res, slackNotPermitted)
	}
	if permCalls != 0 {
		t.Fatalf("CanWrite/Perm called %d times for unlisted user, want 0", permCalls)
	}
}
