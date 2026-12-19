// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

type stepClock struct {
	mu     sync.Mutex
	now    time.Time
	waits  []time.Duration
	onTick func(tick int)
}

func (c *stepClock) on(s *Server, _ *fanout.Hub, _ *hubView) {
	s.Now = func() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
	s.Timer = func(d time.Duration) (<-chan time.Time, func() bool) {
		c.mu.Lock()
		c.now = c.now.Add(d)
		c.waits = append(c.waits, d)
		tick := len(c.waits)
		cb := c.onTick
		c.mu.Unlock()
		if cb != nil {
			cb(tick)
		}
		f := make(chan time.Time, 1)
		f <- time.Time{}
		return f, func() bool { return true }
	}
}

func TestWaitConditions(t *testing.T) {
	open := waitMark{Room: roomID}
	need := &summary.Need{Kind: "question", ID: "q1"}
	approval := &summary.Need{Kind: "approval", ID: "a1"}
	for name, tc := range map[string]struct {
		base       waitMark
		now        roomRow
		mentionSeq int64
		want       string
	}{
		"none":                       {open, roomRow{ID: roomID, State: "running"}, 0, ""},
		"need":                       {open, roomRow{ID: roomID, NeedsYou: 1, Need: need}, 0, condNeedsYou},
		"second need":                {waitMark{Room: roomID, Needs: 1, Need: needKey("q1")}, roomRow{ID: roomID, NeedsYou: 2, Need: need}, 0, condNeedsYou},
		"pr":                         {open, roomRow{ID: roomID, PR: 7}, 0, condPROpened},
		"ended":                      {open, roomRow{ID: roomID, State: summary.StateDone}, 0, condEnded},
		"mention from zero":          {open, roomRow{ID: roomID, State: "running"}, 11, condMentioned},
		"new mention higher seq":     {waitMark{Room: roomID, MentionSeq: 9}, roomRow{ID: roomID, State: "running"}, 15, condMentioned},
		"mention alongside question": {waitMark{Room: roomID, Needs: 1, Need: needKey("q1"), MentionSeq: 0}, roomRow{ID: roomID, State: "running", NeedsYou: 1, Need: need}, 12, condMentioned},
		"same mention seq quiet":     {waitMark{Room: roomID, MentionSeq: 9}, roomRow{ID: roomID, State: "running"}, 9, ""},
		"mentions marked read quiet": {waitMark{Room: roomID, MentionSeq: 9}, roomRow{ID: roomID, State: "running"}, 0, ""},
		"new approval with mention":  {waitMark{Room: roomID, MentionSeq: 9}, roomRow{ID: roomID, State: "running", NeedsYou: 1, Need: approval}, 9, condNeedsYou},
		"new approval beats mention": {open, roomRow{ID: roomID, State: "running", NeedsYou: 1, Need: approval}, 12, condNeedsYou},
	} {
		t.Run(name, func(t *testing.T) {
			task := waitTask{V: 1, By: "human:dev", Marks: []waitMark{tc.base}}
			mentions := map[string]int64{}
			if tc.mentionSeq > 0 {
				mentions[roomID] = tc.mentionSeq
			}
			if _, got := task.hit(map[string]roomRow{roomID: tc.now}, mentions); got != tc.want {
				t.Fatalf("hit = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWaitTaskIDIsBound(t *testing.T) {
	now := time.Now()
	task := waitTask{V: 1, By: "human:dev", Marks: []waitMark{{Room: roomID, MentionSeq: 42}}, Created: now.UnixMilli(), TTL: 300000}
	p := authn.Principal{ID: "human:dev"}
	got, ok := decodeWaitTask(task.id(), p, now)
	if !ok || len(got.Marks) != 1 || got.Marks[0].MentionSeq != 42 {
		t.Fatalf("valid id refused or lost MentionSeq: %+v %v", got, ok)
	}
	// Legacy encoded waitTask without "s" field stays valid and decodes MentionSeq as 0.
	legacyJSON, _ := json.Marshal(map[string]any{
		"v": 1, "by": "human:dev", "m": []map[string]any{{"r": roomID}},
		"created": now.UnixMilli(), "ttl": 300000,
	})
	legacyID := waitPrefix + base64.RawURLEncoding.EncodeToString(legacyJSON)
	if dec, ok := decodeWaitTask(legacyID, p, now); !ok || dec.Marks[0].MentionSeq != 0 {
		t.Fatalf("legacy id refused: %+v %v", dec, ok)
	}
	// Negative MentionSeq is refused.
	bad := waitTask{V: 1, By: "human:dev", Marks: []waitMark{{Room: roomID, MentionSeq: -1}}, Created: now.UnixMilli(), TTL: 300000}
	if _, ok := decodeWaitTask(bad.id(), p, now); ok {
		t.Fatal("negative MentionSeq accepted")
	}
	p.ID = "human:eve"
	if _, ok := decodeWaitTask(task.id(), p, now); ok {
		t.Fatal("another caller accepted")
	}
}

func TestWaitBounded(t *testing.T) {
	clock := &stepClock{now: time.Now()}
	e := setup(t, mcpDirectOn, clock.on)
	got := call(t, e, viaMCP("dev"), "wait", map[string]any{"task": roomID})
	var sc struct{ Task, Condition, Next string }
	if got.isError || json.Unmarshal(got.structured, &sc) != nil || sc.Condition != condTimeout || !strings.Contains(sc.Next, "call wait again") {
		t.Fatalf("%+v", got)
	}
}

func TestWaitAsATask20260728(t *testing.T) {
	e := setup(t, mcpDirectOn)
	_, out := rpc28(t, e, viaMCP("dev"), "tools/call", map[string]any{"name": "wait", "arguments": map[string]any{"task": roomID, "timeout": 600}}, taskCaps)
	res, _, _ := result28(out)
	id, _ := res["taskId"].(string)
	if res["resultType"] != "task" || !strings.HasPrefix(id, "wait.") {
		t.Fatalf("%v", out)
	}
	_, out = rpc28(t, e, viaMCP("dev"), "tasks/get", map[string]any{"taskId": id}, taskCaps)
	res, _, _ = result28(out)
	if res["status"] != "working" {
		t.Fatalf("%v", out)
	}
}

func TestWaitRejectsBothTaskAndProject(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects(), mcpOn)
	got := call(t, e, viaRoomctl("boss", "X-Test-Admin", "1"), "wait", map[string]any{
		"task":    roomID,
		"project": projectSSO,
	})
	if !got.isError || got.code != "invalid_arguments" {
		t.Fatalf("got %+v, want invalid_arguments", got)
	}
}

func TestWaitProjectUnknownRefusal(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects(), mcpOn)
	off := setup(t, mcpOn)

	unknown := call(t, e, viaRoomctl("dev2"), "wait", map[string]any{"project": "aaaaaaaa"})
	if !unknown.isError || unknown.code != "project_unknown" {
		t.Fatalf("unknown = %+v, want project_unknown", unknown)
	}
	for name, got := range map[string]toolCall{
		"invisible by id":       call(t, e, viaRoomctl("dev2"), "wait", map[string]any{"project": projectSSO}),
		"invisible by umbrella": call(t, e, viaRoomctl("dev2"), "wait", map[string]any{"project": "Smana/a#412"}),
		"projects off":          call(t, off, viaRoomctl("dev1"), "wait", map[string]any{"project": projectSSO}),
	} {
		t.Run(name, func(t *testing.T) {
			if !got.isError || got.code != "project_unknown" || got.text != unknown.text || got.agent != unknown.agent {
				t.Fatalf("got (%q, %q, %q), want identical (%q, %q, %q)", got.code, got.text, got.agent, unknown.code, unknown.text, unknown.agent)
			}
		})
	}
	bad := call(t, e, viaRoomctl("dev1"), "wait", map[string]any{"project": "not a selector"})
	if !bad.isError || bad.code != "invalid_arguments" {
		t.Fatalf("invalid selector = %+v, want invalid_arguments", bad)
	}
}

func TestWaitProjectRefusesSponsoredPrincipal(t *testing.T) {
	var srv *Server
	e := setup(t, mcpOn, withSponsored(sponsoredP), projectsOn(ssoProjects()),
		func(s *Server, _ *fanout.Hub, _ *hubView) { srv = s })

	_, out := rpc(t, e, bearer("slack-app"), "tools/call", map[string]any{
		"name":      "wait",
		"arguments": map[string]any{"project": projectSSO},
	})
	if rpcCode(out) != -32602 || !strings.Contains(fmt.Sprint(out["error"]), "unknown tool: wait") {
		t.Fatalf("sponsored wait RPC = %v, want -32602 unknown tool", out)
	}
	sp := authn.Principal{ID: sponsoredP.ID, Sponsored: true}
	if _, err := srv.waitTool(t.Context(), sp, json.RawMessage(`{"project":"`+projectSSO+`"}`)); !errors.Is(err, errProjectUnknown) {
		t.Fatalf("direct waitTool for sponsored = %v, want errProjectUnknown", err)
	}
}

func TestWaitProjectWatchesTeammatesRooms(t *testing.T) {
	teammateRoom := "t3ammate"
	doneRoom := "doneroom"
	secretRoom := "s3cr3trm"
	mkRoom := func(id, repo, author, phase string, issue int32) *v1alpha1.Room {
		return &v1alpha1.Room{
			ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: namespace},
			Spec:       v1alpha1.RoomSpec{Owner: "system:factory", Driver: "system:factory", DataClass: "public", Repository: repo},
			Status: v1alpha1.RoomStatus{
				Phase: "Active", LastSeq: 10, Driver: "system:factory",
				Task: &v1alpha1.TaskStatus{Phase: phase, Issue: issue, IssueTitle: "task " + id, LabelledBy: author},
			},
		}
	}
	proj := testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
		testMember("Smana/a", 413, "open", teammateRoom),
		testMember("Smana/a", 414, "closed", doneRoom),
		testMember("Smana/b", 7, "open", secretRoom),
	)

	t.Run("wakes on PR opened in teammate room across selector spellings", func(t *testing.T) {
		for name, selector := range map[string]string{
			"by id":           projectSSO,
			"by owner/repo#N": "Smana/a#412",
			"by umbrella URL": "https://github.com/Smana/a/issues/412",
		} {
			t.Run(name, func(t *testing.T) {
				tr := mkRoom(teammateRoom, "Smana/a", "bob", "Implementing", 413)
				dr := mkRoom(doneRoom, "Smana/a", "bob", "Done", 414)
				sr := mkRoom(secretRoom, "Smana/b", "bob", "Implementing", 7)
				rooms := roomClient(t, tr, dr, sr)
				w := world(map[string][]string{"Smana/a": {"alice"}})
				clock := &stepClock{now: time.Now()}
				clock.onTick = func(tick int) {
					if tick != 1 {
						return
					}
					var cur v1alpha1.Room
					if err := rooms.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: teammateRoom}, &cur); err == nil {
						cur.Status.Task.PR = 88
						_ = rooms.Update(t.Context(), &cur)
					}
				}
				e := setup(t, mcpOn, w.option(), projectsOn(&fakeProjects{items: []factoryv1.Project{proj}}), clock.on,
					func(s *Server, _ *fanout.Hub, _ *hubView) { s.Rooms = rooms })

				got := call(t, e, viaRoomctl("alice"), "wait", map[string]any{"project": selector})
				var sc struct {
					Task      string `json:"task"`
					Condition string `json:"condition"`
				}
				if got.isError || json.Unmarshal(got.structured, &sc) != nil {
					t.Fatalf("wait failed: %+v", got)
				}
				if sc.Task != teammateRoom || sc.Condition != condPROpened {
					t.Fatalf("got task=%q cond=%q, want task=%q cond=%q", sc.Task, sc.Condition, teammateRoom, condPROpened)
				}
			})
		}
	})

	t.Run("omits restricted and done rooms and ignores mutations in secret room", func(t *testing.T) {
		tr := mkRoom(teammateRoom, "Smana/a", "bob", "Implementing", 413)
		dr := mkRoom(doneRoom, "Smana/a", "bob", "Done", 414)
		sr := mkRoom(secretRoom, "Smana/b", "bob", "Implementing", 7)
		rooms := roomClient(t, tr, dr, sr)
		w := world(map[string][]string{"Smana/a": {"alice"}})
		clock := &stepClock{now: time.Now()}
		clock.onTick = func(tick int) {
			if tick != 1 {
				return
			}
			var cur v1alpha1.Room
			if err := rooms.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: secretRoom}, &cur); err == nil {
				cur.Status.Task.PR = 99
				cur.Status.Task.Phase = "Done"
				_ = rooms.Update(t.Context(), &cur)
			}
		}
		e := setup(t, mcpDirectOn, w.option(), projectsOn(&fakeProjects{items: []factoryv1.Project{proj}}), clock.on,
			func(s *Server, _ *fanout.Hub, _ *hubView) { s.Rooms = rooms })

		// Task-mode check: waitTask marks include only teammateRoom (not doneRoom or secretRoom).
		_, out := rpc28(t, e, viaMCP("alice"), "tools/call", map[string]any{
			"name":      "wait",
			"arguments": map[string]any{"project": projectSSO, "timeout": 300},
		}, taskCaps)
		res, _, _ := result28(out)
		id, _ := res["taskId"].(string)
		wt, ok := decodeWaitTask(id, authn.Principal{ID: "human:alice"}, clock.now)
		if !ok {
			t.Fatalf("decodeWaitTask(%q) failed: %v", id, out)
		}
		if gotRooms := wt.rooms(); !slices.Equal(gotRooms, []string{teammateRoom}) {
			t.Fatalf("watched rooms = %v, want only [%s] (omitting %s and %s)", gotRooms, teammateRoom, doneRoom, secretRoom)
		}

		// Bounded wait: mutating secretRoom must not wake alice.
		got := call(t, e, viaMCP("alice"), "wait", map[string]any{"project": projectSSO, "timeout": 10})
		var sc struct{ Condition string }
		if got.isError || json.Unmarshal(got.structured, &sc) != nil || sc.Condition != condTimeout {
			t.Fatalf("mutating secretRoom woke wait: %+v", got)
		}
	})

	t.Run("project with no open tasks returns condition none", func(t *testing.T) {
		dr := mkRoom(doneRoom, "Smana/a", "bob", "Done", 414)
		onlyDone := testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
			testMember("Smana/a", 414, "closed", doneRoom),
		)
		w := world(map[string][]string{"Smana/a": {"alice"}})
		e := setup(t, mcpOn, w.option(), projectsOn(&fakeProjects{items: []factoryv1.Project{onlyDone}}),
			func(s *Server, _ *fanout.Hub, _ *hubView) { s.Rooms = roomClient(t, dr) })

		got := call(t, e, viaRoomctl("alice"), "wait", map[string]any{"project": projectSSO})
		var sc struct {
			Task      string `json:"task"`
			Condition string `json:"condition"`
		}
		if got.isError || json.Unmarshal(got.structured, &sc) != nil || sc.Condition != "none" || sc.Task != "" {
			t.Fatalf("got %+v sc=%+v, want condition none", got, sc)
		}
	})

	t.Run("caps watched project rooms at maxWatched", func(t *testing.T) {
		var objs []client.Object
		var members []factoryv1.ProjectMember
		for i := range maxWatched + 5 {
			id := fmt.Sprintf("r23456%02d", i)
			id = strings.ReplaceAll(id, "0", "a")
			id = strings.ReplaceAll(id, "1", "b")
			id = strings.ReplaceAll(id, "8", "c")
			id = strings.ReplaceAll(id, "9", "d")
			objs = append(objs, mkRoom(id, "Smana/a", "bob", "Implementing", int32(100+i)))
			members = append(members, testMember("Smana/a", int32(100+i), "open", id))
		}
		big := testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen, members...)
		w := world(map[string][]string{"Smana/a": {"alice"}})
		e := setup(t, mcpDirectOn, w.option(), projectsOn(&fakeProjects{items: []factoryv1.Project{big}}),
			func(s *Server, _ *fanout.Hub, _ *hubView) { s.Rooms = roomClient(t, objs...) })

		_, out := rpc28(t, e, viaMCP("alice"), "tools/call", map[string]any{
			"name":      "wait",
			"arguments": map[string]any{"project": projectSSO, "timeout": 300},
		}, taskCaps)
		res, _, _ := result28(out)
		id, _ := res["taskId"].(string)
		wt, ok := decodeWaitTask(id, authn.Principal{ID: "human:alice"}, time.Now())
		if !ok {
			t.Fatalf("decodeWaitTask(%q) failed: %v", id, out)
		}
		if len(wt.Marks) != maxWatched {
			t.Fatalf("watched %d rooms, want cap %d", len(wt.Marks), maxWatched)
		}
	})
}

func TestWaitMentionedWakeUp(t *testing.T) {
	t.Run("bounded wait wakes with mentioned when new mention arrives in project room", func(t *testing.T) {
		teammateRoom := "t3ammate"
		tr := &v1alpha1.Room{
			ObjectMeta: metav1.ObjectMeta{Name: teammateRoom, Namespace: namespace},
			Spec:       v1alpha1.RoomSpec{Owner: "system:factory", Driver: "system:factory", DataClass: "public", Repository: "Smana/a"},
			Status: v1alpha1.RoomStatus{
				Phase: "Active", LastSeq: 10, Driver: "system:factory",
				Task: &v1alpha1.TaskStatus{Phase: "Implementing", Issue: 413, IssueTitle: "OAuth callback", LabelledBy: "bob"},
			},
		}
		proj := testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
			testMember("Smana/a", 413, "open", teammateRoom),
		)
		ms := newFakeMentionStore()
		// Seed 1 already-unread mention at wait start to prove a 2nd mention wakes it (not the existing one).
		_, _ = ms.RecordMentions(t.Context(), teammateRoom, 9, "bob", []string{"alice"})
		w := world(map[string][]string{"Smana/a": {"alice", "bob"}})
		clock := &stepClock{now: time.Now()}
		clock.onTick = func(tick int) {
			if tick == 2 {
				_, _ = ms.RecordMentions(t.Context(), teammateRoom, 11, "bob", []string{"alice"})
			}
		}
		e := setup(t, mcpOn, w.option(), mentionsOn(ms), projectsOn(&fakeProjects{items: []factoryv1.Project{proj}}), clock.on,
			func(s *Server, _ *fanout.Hub, _ *hubView) { s.Rooms = roomClient(t, tr) })

		got := call(t, e, viaRoomctl("alice"), "wait", map[string]any{"project": projectSSO})
		var sc struct {
			Task      string `json:"task"`
			Condition string `json:"condition"`
			Untrusted bool   `json:"untrusted"`
		}
		if got.isError || json.Unmarshal(got.structured, &sc) != nil {
			t.Fatalf("wait failed: %+v", got)
		}
		if sc.Task != teammateRoom || sc.Condition != condMentioned || !sc.Untrusted {
			t.Fatalf("got %+v, want task=%q condition=%q untrusted=true", sc, teammateRoom, condMentioned)
		}
		if !strings.Contains(got.text, "Mentioned in Team") {
			t.Errorf("block text missing mention status:\n%s", got.text)
		}
		if len(clock.waits) != 2 {
			t.Errorf("waited %d ticks, want 2 (existing unread mention must not trigger tick 1)", len(clock.waits))
		}
	})

	t.Run("read-then-new-mention still wakes with mentioned despite equal unread count", func(t *testing.T) {
		ms := newFakeMentionStore()
		_, _ = ms.RecordMentions(t.Context(), roomID, 9, "bob", []string{"alice"})
		w := world(map[string][]string{"Smana/maku": {"alice", "bob"}})
		now := time.Now()
		clock := &stepClock{now: now}
		clock.onTick = func(tick int) {
			switch tick {
			case 1:
				_, _ = ms.MarkMentionsRead(t.Context(), roomID, "alice", now.Add(time.Second))
			case 2:
				_, _ = ms.RecordMentions(t.Context(), roomID, 15, "bob", []string{"alice"})
			}
		}
		e := setup(t, mcpDirectOn, w.option(), mentionsOn(ms), clock.on)

		got := call(t, e, viaMCP("alice"), "wait", map[string]any{"task": roomID})
		var sc struct {
			Task      string `json:"task"`
			Condition string `json:"condition"`
		}
		if got.isError || json.Unmarshal(got.structured, &sc) != nil {
			t.Fatalf("wait failed: %+v", got)
		}
		if sc.Task != roomID || sc.Condition != condMentioned {
			t.Fatalf("got task=%q condition=%q, want task=%q condition=%q", sc.Task, sc.Condition, roomID, condMentioned)
		}
		if !strings.Contains(got.text, "Mentioned in Team") {
			t.Errorf("block text missing mention status:\n%s", got.text)
		}
		if len(clock.waits) != 2 {
			t.Errorf("waited %d ticks, want 2", len(clock.waits))
		}
	})

	t.Run("existing unread mention does not shadow a new forge.push approval", func(t *testing.T) {
		ms := newFakeMentionStore()
		_, _ = ms.RecordMentions(t.Context(), roomID, 9, "bob", []string{"alice"})
		w := world(map[string][]string{"Smana/maku": {"alice", "bob"}})
		w.set(func() { w.writes = map[string][]string{"Smana/maku": {"alice", "bob"}} })
		r := &v1alpha1.Room{
			ObjectMeta: metav1.ObjectMeta{Name: roomID, Namespace: namespace},
			Spec: v1alpha1.RoomSpec{
				Owner: "system:factory", Driver: "system:factory", DataClass: "public", Repository: "Smana/maku",
				Members: []v1alpha1.Member{{Principal: v1alpha1.GitHubMemberPrefix + "alice", Role: "watcher", Approver: true}},
			},
			Status: v1alpha1.RoomStatus{
				Phase: "Active", LastSeq: 10, Driver: "system:factory",
				Task: &v1alpha1.TaskStatus{Phase: "Implementing", Issue: 42, IssueTitle: "push gate", LabelledBy: "bob"},
			},
		}
		rooms := roomClient(t, r)
		now := time.Now()
		clock := &stepClock{now: now}
		var log *memLog
		clock.onTick = func(tick int) {
			if tick != 1 {
				return
			}
			log.mu.Lock()
			log.approvals = append(log.approvals, store.Approval{
				ID:          "a1",
				RoomID:      roomID,
				Class:       "forge.push",
				State:       store.ApprovalPending,
				Action:      json.RawMessage(`{"branch":"agent/123"}`),
				RequestedAt: now.Add(time.Second),
				ExpiresAt:   now.Add(10 * time.Minute),
			})
			log.mu.Unlock()
			var cur v1alpha1.Room
			if err := rooms.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: roomID}, &cur); err == nil {
				cur.Status.PendingApprovals = 1
				_ = rooms.Update(t.Context(), &cur)
			}
		}
		e := setup(t, mcpDirectOn, w.option(), mentionsOn(ms), clock.on,
			func(s *Server, _ *fanout.Hub, v *hubView) {
				s.Rooms = rooms
				log = v.memLog
			})

		got := call(t, e, viaMCP("alice"), "wait", map[string]any{"task": roomID})
		var sc struct {
			Task      string `json:"task"`
			Condition string `json:"condition"`
		}
		if got.isError || json.Unmarshal(got.structured, &sc) != nil {
			t.Fatalf("wait failed: %+v", got)
		}
		if sc.Task != roomID || sc.Condition != condNeedsYou {
			t.Fatalf("got task=%q condition=%q, want task=%q condition=%q (unread mention shadowed approval)", sc.Task, sc.Condition, roomID, condNeedsYou)
		}
	})

	t.Run("mention on room with open scoper question renders Mentioned in Team and D15 guardrail", func(t *testing.T) {
		ms := newFakeMentionStore()
		w := world(map[string][]string{"Smana/maku": {"alice", "bob"}})
		clock := &stepClock{now: time.Now()}
		clock.onTick = func(tick int) {
			if tick == 1 {
				_, _ = ms.RecordMentions(t.Context(), roomID, 12, "bob", []string{"alice"})
			}
		}
		e := setup(t, mcpDirectOn, w.option(), mentionsOn(ms), clock.on,
			handoffScope(&envelope.Scope{State: envelope.ScopeQuestion, Question: "Which API version?", Assumptions: []string{"v2"}}))

		got := call(t, e, viaMCP("alice"), "wait", map[string]any{"task": roomID})
		var sc struct {
			Task      string `json:"task"`
			Condition string `json:"condition"`
			Next      string `json:"next"`
		}
		if got.isError || json.Unmarshal(got.structured, &sc) != nil {
			t.Fatalf("wait failed: %+v", got)
		}
		if sc.Task != roomID || sc.Condition != condMentioned {
			t.Fatalf("got task=%q condition=%q, want %q", sc.Task, sc.Condition, condMentioned)
		}
		if !strings.Contains(got.text, "Mentioned in Team") {
			t.Errorf("block text missing Mentioned in Team:\n%s", got.text)
		}
		if !strings.Contains(got.agent, "never reply into Team for them") {
			t.Errorf("agent instruction missing D15 guardrail: %q", got.agent)
		}
		if !strings.Contains(sc.Next, "mentioned in Team") {
			t.Errorf("structured next = %q, want mention next step", sc.Next)
		}
	})

	t.Run("task-mode wait wakes with mentioned on tasks/get", func(t *testing.T) {
		ms := newFakeMentionStore()
		w := world(map[string][]string{"Smana/maku": {"alice"}})
		e := setup(t, mcpDirectOn, w.option(), mentionsOn(ms))

		_, out := rpc28(t, e, viaMCP("alice"), "tools/call", map[string]any{
			"name":      "wait",
			"arguments": map[string]any{"task": roomID, "timeout": 300},
		}, taskCaps)
		res, _, _ := result28(out)
		id, _ := res["taskId"].(string)
		if res["resultType"] != "task" || !strings.HasPrefix(id, waitPrefix) {
			t.Fatalf("start wait task: %v", out)
		}
		// Before any mention, task is still working.
		_, out = rpc28(t, e, viaMCP("alice"), "tasks/get", map[string]any{"taskId": id}, taskCaps)
		res, _, _ = result28(out)
		if res["status"] != "working" {
			t.Fatalf("before mention: %v", out)
		}
		// Land a mention in roomID -> next tasks/get completes with condition="mentioned".
		_, _ = ms.RecordMentions(t.Context(), roomID, 12, "bob", []string{"alice"})
		_, out = rpc28(t, e, viaMCP("alice"), "tasks/get", map[string]any{"taskId": id}, taskCaps)
		res, _, _ = result28(out)
		if res["status"] != "completed" {
			t.Fatalf("after mention: %v", out)
		}
		inner, _ := res["result"].(map[string]any)
		sc, _ := inner["structuredContent"].(map[string]any)
		if sc["condition"] != condMentioned || sc["task"] != roomID {
			t.Fatalf("structuredContent = %v, want condition=%s task=%s", sc, condMentioned, roomID)
		}
	})

	t.Run("nil MentionStore does not fail or spuriously wake", func(t *testing.T) {
		clock := &stepClock{now: time.Now()}
		w := world(map[string][]string{"Smana/maku": {"alice"}})
		e := setup(t, mcpDirectOn, w.option(), clock.on)
		got := call(t, e, viaMCP("alice"), "wait", map[string]any{"task": roomID})
		var sc struct{ Condition string }
		if got.isError || json.Unmarshal(got.structured, &sc) != nil || sc.Condition != condTimeout {
			t.Fatalf("nil MentionStore wait = %+v, want timeout", got)
		}
	})
}
