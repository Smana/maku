// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/summary"
)

type stepClock struct {
	mu    sync.Mutex
	now   time.Time
	waits []time.Duration
}

func (c *stepClock) on(s *Server, _ *fanout.Hub, _ *hubView) {
	s.Now = func() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
	s.Timer = func(d time.Duration) (<-chan time.Time, func() bool) {
		c.mu.Lock()
		c.now = c.now.Add(d)
		c.waits = append(c.waits, d)
		c.mu.Unlock()
		f := make(chan time.Time, 1)
		f <- time.Time{}
		return f, func() bool { return true }
	}
}
func TestWaitConditions(t *testing.T) {
	open := waitMark{Room: roomID}
	need := &summary.Need{Kind: "question", ID: "q1"}
	for name, tc := range map[string]struct {
		base waitMark
		now  roomRow
		want string
	}{
		"none":  {open, roomRow{ID: roomID, State: "running"}, ""},
		"need":  {open, roomRow{ID: roomID, NeedsYou: 1, Need: need}, condNeedsYou},
		"pr":    {open, roomRow{ID: roomID, PR: 7}, condPROpened},
		"ended": {open, roomRow{ID: roomID, State: summary.StateDone}, condEnded},
	} {
		t.Run(name, func(t *testing.T) {
			task := waitTask{V: 1, By: "human:dev", Marks: []waitMark{tc.base}}
			if _, got := task.hit(map[string]roomRow{roomID: tc.now}); got != tc.want {
				t.Fatalf("%q", got)
			}
		})
	}
}
func TestWaitTaskIDIsBound(t *testing.T) {
	now := time.Now()
	task := waitTask{V: 1, By: "human:dev", Marks: []waitMark{{Room: roomID}}, Created: now.UnixMilli(), TTL: 300000}
	p := authn.Principal{ID: "human:dev"}
	if _, ok := decodeWaitTask(task.id(), p, now); !ok {
		t.Fatal("valid id refused")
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
