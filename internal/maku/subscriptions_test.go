// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/wire"
)

func TestSubscriptionsClient(t *testing.T) {
	type reqLog struct {
		method, path, body, auth string
	}
	var (
		mu       sync.Mutex
		reqs     []reqLog
		statuses = map[string]int{}
	)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		reqs = append(reqs, reqLog{
			method: r.Method,
			path:   r.URL.Path,
			body:   strings.TrimSpace(string(raw)),
			auth:   r.Header.Get("Authorization"),
		})
		st := statuses[r.Method+" "+r.URL.Path]
		mu.Unlock()
		if st != 0 {
			http.Error(w, "status", st)
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"kind":"room","id":"3kq7x2ma","mode":"follow"}`)
	}))
	t.Cleanup(srv.Close)

	c := Client{URL: srv.URL, Token: fixed, HC: srv.Client(), Stream: srv.Client()}

	t.Run("follow room sends PUT with mode follow", func(t *testing.T) {
		if err := c.FollowTarget(t.Context(), TargetRoom, "3kq7x2ma"); err != nil {
			t.Fatalf("FollowTarget room: %v", err)
		}
		mu.Lock()
		got := reqs[len(reqs)-1]
		mu.Unlock()
		if got.method != http.MethodPut || got.path != "/api/subscriptions/room/3kq7x2ma" || got.body != `{"mode":"follow"}` || got.auth != "Bearer tok" {
			t.Fatalf("req = %+v", got)
		}
	})

	t.Run("mute project sends PUT with mode mute", func(t *testing.T) {
		if err := c.MuteTarget(t.Context(), TargetProject, "k3f7a2qz"); err != nil {
			t.Fatalf("MuteTarget project: %v", err)
		}
		mu.Lock()
		got := reqs[len(reqs)-1]
		mu.Unlock()
		if got.method != http.MethodPut || got.path != "/api/subscriptions/project/k3f7a2qz" || got.body != `{"mode":"mute"}` {
			t.Fatalf("req = %+v", got)
		}
	})

	t.Run("unfollow sends DELETE", func(t *testing.T) {
		if err := c.Unfollow(t.Context(), TargetProject, "k3f7a2qz"); err != nil {
			t.Fatalf("Unfollow project: %v", err)
		}
		mu.Lock()
		got := reqs[len(reqs)-1]
		mu.Unlock()
		if got.method != http.MethodDelete || got.path != "/api/subscriptions/project/k3f7a2qz" {
			t.Fatalf("req = %+v", got)
		}
	})

	t.Run("404 wraps ErrNotFound", func(t *testing.T) {
		mu.Lock()
		statuses["PUT /api/subscriptions/room/aaaaaaaa"] = http.StatusNotFound
		statuses["DELETE /api/subscriptions/project/bbbbbbbb"] = http.StatusNotFound
		mu.Unlock()
		if err := c.FollowTarget(t.Context(), TargetRoom, "aaaaaaaa"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("FollowTarget 404 = %v, want ErrNotFound", err)
		}
		if err := c.Unfollow(t.Context(), TargetProject, "bbbbbbbb"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Unfollow 404 = %v, want ErrNotFound", err)
		}
	})

	t.Run("invalid arguments fail before any HTTP call", func(t *testing.T) {
		mu.Lock()
		before := len(reqs)
		mu.Unlock()
		for name, fn := range map[string]func() error{
			"bad kind": func() error { return c.FollowTarget(t.Context(), "repo", "3kq7x2ma") },
			"bad id":   func() error { return c.FollowTarget(t.Context(), TargetRoom, "NOT-AN-ID") },
			"bad mode": func() error { return c.Subscribe(t.Context(), TargetRoom, "3kq7x2ma", "watch") },
			"unfollow": func() error { return c.Unfollow(t.Context(), TargetRoom, "BAD!") },
		} {
			if err := fn(); err == nil {
				t.Errorf("%s: expected error, got nil", name)
			}
		}
		mu.Lock()
		after := len(reqs)
		mu.Unlock()
		if after != before {
			t.Fatalf("sent %d requests on invalid inputs", after-before)
		}
	})
}

func TestProjectClient(t *testing.T) {
	const detailBody = `{"schema":"project/v1","id":"k3f7a2qz","title":"SSO for tenants","url":"https://github.com/acme/platform/issues/412",` +
		`"repository":"acme/platform","issue":412,"state":"open","progress":{"done":1,"total":3},"needsYou":1,"following":true,` +
		`"groups":[{"repository":"acme/api","members":[{"issue":42,"title":"OIDC callback","state":"open","room":"3kq7x2ma","author":"alice",` +
		`"status":{"kind":"running","icon":"●","text":"Implementing"}}]}]}`
	const listBody = `[{"id":"k3f7a2qz","title":"SSO for tenants","url":"https://github.com/acme/platform/issues/412",` +
		`"repository":"acme/platform","issue":412,"state":"open","repositories":1,"progress":{"done":1,"total":3},"needsYou":1,"open":2}]`

	var (
		mu     sync.Mutex
		paths  []string
		access string
	)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.RequestURI())
		acc := access
		mu.Unlock()
		if acc != "" {
			w.Header().Set("X-Rooms-Access", acc)
		}
		switch r.URL.Path {
		case "/api/projects":
			_, _ = io.WriteString(w, listBody)
		case "/api/projects/k3f7a2qz":
			_, _ = io.WriteString(w, detailBody)
		default:
			http.Error(w, "no such project", http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	var errs strings.Builder
	c := Client{URL: srv.URL, Token: fixed, HC: srv.Client(), Stream: srv.Client(), Err: &errs, Issuer: "https://auth.example"}

	t.Run("by id calls GET /api/projects/{id} directly", func(t *testing.T) {
		mu.Lock()
		paths = nil
		mu.Unlock()
		view, err := c.Project(t.Context(), "k3f7a2qz")
		if err != nil {
			t.Fatalf("Project by id: %v", err)
		}
		if view.ID != "k3f7a2qz" || view.Title != "SSO for tenants" || !view.Following || len(view.Groups) != 1 || view.Groups[0].Members[0].Author != "alice" {
			t.Fatalf("unexpected view: %+v", view)
		}
		mu.Lock()
		got := slices.Clone(paths)
		mu.Unlock()
		if !slices.Equal(got, []string{"/api/projects/k3f7a2qz"}) {
			t.Fatalf("paths = %v, want direct GET", got)
		}
	})

	t.Run("by owner/name#N and URL resolves via /api/projects?closed=1", func(t *testing.T) {
		for _, sel := range []string{"acme/platform#412", "https://github.com/acme/platform/issues/412"} {
			mu.Lock()
			paths = nil
			mu.Unlock()
			view, err := c.Project(t.Context(), sel)
			if err != nil || view.ID != "k3f7a2qz" {
				t.Fatalf("Project(%q) = (%+v, %v)", sel, view, err)
			}
			mu.Lock()
			got := slices.Clone(paths)
			mu.Unlock()
			if !slices.Equal(got, []string{"/api/projects?closed=1", "/api/projects/k3f7a2qz"}) {
				t.Fatalf("%s: paths = %v", sel, got)
			}
		}
	})

	t.Run("ProjectDetail renders text and raw JSON", func(t *testing.T) {
		var out strings.Builder
		if err := c.ProjectDetail(t.Context(), &out, "k3f7a2qz", ProjectDetailFilter{Format: roomview.Text}); err != nil {
			t.Fatalf("ProjectDetail text: %v", err)
		}
		for _, want := range []string{"SSO for tenants · 1 of 3 · 1 needs you", "acme/api", "#42 OIDC callback · by @alice · Implementing"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("text missing %q:\n%s", want, out.String())
			}
		}
		out.Reset()
		if err := c.ProjectDetail(t.Context(), &out, "k3f7a2qz", ProjectDetailFilter{JSON: true}); err != nil {
			t.Fatalf("ProjectDetail json: %v", err)
		}
		if strings.TrimSpace(out.String()) != detailBody {
			t.Fatalf("json = %q, want %q", out.String(), detailBody)
		}
	})

	t.Run("unknown project returns ErrNoProject", func(t *testing.T) {
		if _, err := c.Project(t.Context(), "zzzzzzzz"); !errors.Is(err, ErrNoProject) {
			t.Fatalf("unknown id = %v, want ErrNoProject", err)
		}
		if _, err := c.Project(t.Context(), "acme/platform#999"); !errors.Is(err, ErrNoProject) {
			t.Fatalf("unknown umbrella = %v, want ErrNoProject", err)
		}
	})

	t.Run("invalid selector fails before network call", func(t *testing.T) {
		mu.Lock()
		paths = nil
		mu.Unlock()
		if _, err := c.Project(t.Context(), "not a selector"); err == nil {
			t.Fatal("expected selector error")
		}
		mu.Lock()
		n := len(paths)
		mu.Unlock()
		if n != 0 {
			t.Fatalf("sent %d requests on invalid selector", n)
		}
	})
}

func TestProjectWatchLine(t *testing.T) {
	cases := []struct {
		name   string
		ev     envelope.Event
		want   string
		wantOK bool
	}{
		{
			name: "task phase transition with PR and reason",
			ev: envelope.Event{
				Seq: 2, Type: envelope.StateChanged,
				Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"},
				Payload: envelope.TaskStatePayload(envelope.TaskFacts{
					Phase:  "AwaitingHuman",
					Reason: "needs_author",
					PR:     &envelope.PRFact{Number: 88, URL: "https://github.com/acme/api/pull/88"},
				}),
			},
			want:   "phase AwaitingHuman · needs_author · PR #88",
			wantOK: true,
		},
		{
			name: "handoff with scoper question strips escapes",
			ev: envelope.Event{
				Seq: 2, Type: envelope.Handoff,
				Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:run0", Role: "triager"},
				Payload: envelope.Must(envelope.HandoffPayload{
					FromRole: "triager", ToRole: "human",
					Scope: &envelope.Scope{State: "question", Question: "Use JWT\x1b[2J or session?"},
				}),
			},
			want:   "handoff → human · needs answer: Use JWT[2J or session?",
			wantOK: true,
		},
		{
			name: "run phase transition",
			ev: envelope.Event{
				Seq: 3, Type: envelope.StateChanged,
				Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:runwatch"},
				Payload: envelope.StatePayload("run_phase", map[string]any{"phase": "Running"}),
			},
			want:   "run_phase Running",
			wantOK: true,
		},
		{
			name: "approval requested",
			ev: envelope.Event{
				Seq: 4, Type: envelope.ApprovalRequested,
				Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:policy"},
				Payload: envelope.Must(envelope.ApprovalRequestedPayload{ApprovalID: "a1", Class: "forge.push", Branch: "agent/3kq7x2ma"}),
			},
			want:   "needs approval forge.push (agent/3kq7x2ma)",
			wantOK: true,
		},
		{
			name: "team comment strips escapes",
			ev: envelope.Event{
				Seq: 5, Type: envelope.Message,
				Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: "human:bob"},
				Payload: envelope.Must(envelope.MessagePayload{
					Kind: envelope.KindTeamComment, Delivery: envelope.DeliveryNone, Via: "slack",
					Text: "Bump timeout\x1b]52;c;xx\x07 to 30s\u202e",
				}),
			},
			want:   "team human:bob (via slack): Bump timeout]52;c;xx to 30s",
			wantOK: true,
		},
		{
			name: "handoff event",
			ev: envelope.Event{
				Seq: 6, Type: envelope.Handoff,
				Actor:   envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:run1", Role: "implementer"},
				Payload: envelope.Must(envelope.HandoffPayload{FromRole: "implementer", ToRole: "reviewer", Commit: "abc1234", Summary: "Opened PR #88"}),
			},
			want:   "handoff → reviewer @ abc1234: Opened PR #88",
			wantOK: true,
		},
		{
			name: "tool call is filtered out",
			ev: envelope.Event{
				Seq: 7, Type: envelope.ToolCall,
				Actor:   envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:run1"},
				Payload: envelope.Must(map[string]any{"tool": "terminal"}),
			},
			wantOK: false,
		},
		{
			name: "harness_status is filtered out",
			ev: envelope.Event{
				Seq: 8, Type: envelope.StateChanged,
				Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:runwatch"},
				Payload: envelope.StatePayload("harness_status", map[string]any{"status": "running"}),
			},
			wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ProjectWatchLine(tc.ev)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("ProjectWatchLine = (%q, %v), want (%q, %v)", got, ok, tc.want, tc.wantOK)
			}
			if strings.ContainsRune(got, 0x1b) {
				t.Fatalf("escape sequence reached output: %q", got)
			}
		})
	}
}

type watchOut struct {
	mu      sync.Mutex
	buf     strings.Builder
	onWrite func(all string)
}

func (w *watchOut) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.buf.Write(p)
	all := w.buf.String()
	cb := w.onWrite
	w.mu.Unlock()
	if cb != nil {
		cb(all)
	}
	return n, err
}

func (w *watchOut) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

type failAfterWriter struct {
	mu        sync.Mutex
	failAfter int
	writes    int
	err       error
}

func (f *failAfterWriter) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes++
	if f.writes > f.failAfter {
		return 0, f.err
	}
	return len(p), nil
}

func TestWatchProjectStreamsAndCapsRooms(t *testing.T) {
	t.Run("multiplexes open rooms with prefix, skips nil-status rooms, and cancels cleanly", func(t *testing.T) {
		view := projectwire.View{
			Schema: projectwire.Schema, ID: "k3f7a2qz", Title: "SSO\nrollout", State: "open",
			Groups: []projectwire.Group{
				{
					Repository: "acme/api",
					Members: []projectwire.Member{
						{Issue: 42, Title: "Callback", State: "open", Room: "aaaaaaa2", Author: "alice",
							Status: &projectwire.Status{Kind: summary.KindRunning, Text: "Implementing"}},
						{Issue: 43, Title: "Done item", State: "open", Room: "aaaaaaa3", Author: "bob",
							Status: &projectwire.Status{Kind: summary.KindDone, Text: "Done"}},
						{Issue: 44, Title: "Closed item", State: "closed", Room: "aaaaaaa4", Author: "bob"},
						{Issue: 45, Title: "Not started", State: "open"},
						{Issue: 46, Title: "Deleted room CR", State: "open", Room: "aaaaaaa6", Author: "dave"},
					},
				},
				{
					Repository: "acme/web",
					Members: []projectwire.Member{
						{Issue: 7, Title: "Login button", State: "open", Room: "bbbbbbb2", Author: "carol",
							Status: &projectwire.Status{Kind: summary.KindWaitingYou, Text: "Waiting"}},
					},
				},
			},
		}
		var (
			mu     sync.Mutex
			dialed []string
		)
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/projects/k3f7a2qz" {
				_ = json.NewEncoder(w).Encode(view)
				return
			}
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			var hello wire.ClientFrame
			if wsjson.Read(r.Context(), c, &hello) != nil {
				return
			}
			mu.Lock()
			dialed = append(dialed, hello.RoomID)
			mu.Unlock()
			_ = wsjson.Write(r.Context(), c, wire.ServerFrame{
				Type: wire.FrameState, ThroughSeq: 2,
				Snapshot: &wire.Snapshot{RoomID: hello.RoomID, Phase: "Active", You: wire.You{Role: "watcher"}},
			})
			switch hello.RoomID {
			case "aaaaaaa2":
				// Noise event should be skipped.
				_ = wsjson.Write(r.Context(), c, wire.ServerFrame{
					Type: wire.FrameEvent,
					Event: &envelope.Event{Seq: 1, Type: envelope.ToolCall,
						Actor:   envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:r1"},
						Payload: envelope.Must(map[string]any{"tool": "terminal"})},
				})
				_ = wsjson.Write(r.Context(), c, wire.ServerFrame{
					Type: wire.FrameEvent,
					Event: &envelope.Event{Seq: 2, Type: envelope.StateChanged,
						Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"},
						Payload: envelope.TaskStatePayload(envelope.TaskFacts{Phase: "Reviewing", PR: &envelope.PRFact{Number: 91}})},
				})
			case "bbbbbbb2":
				_ = wsjson.Write(r.Context(), c, wire.ServerFrame{
					Type: wire.FrameEvent,
					Event: &envelope.Event{Seq: 1, Type: envelope.Message,
						Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: "human:bob"},
						Payload: envelope.Must(envelope.MessagePayload{
							Kind: envelope.KindTeamComment, Delivery: envelope.DeliveryNone, Via: "web",
							Text: "Looks great @carol",
						})},
				})
			}
			<-r.Context().Done()
		}))
		t.Cleanup(srv.Close)

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		out := &watchOut{
			onWrite: func(all string) {
				if strings.Contains(all, "[acme/api#42 @alice] phase Reviewing · PR #91") &&
					strings.Contains(all, "[acme/web#7 @carol] team human:bob (via web): Looks great @carol") {
					cancel()
				}
			},
		}
		c := Client{URL: srv.URL, Token: fixed, HC: srv.Client(), Stream: srv.Client(), Backoff: time.Millisecond}
		if err := c.WatchProject(ctx, "k3f7a2qz", 10, out); err != nil {
			t.Fatalf("WatchProject: %v", err)
		}
		mu.Lock()
		gotDialed := slices.Clone(dialed)
		mu.Unlock()
		slices.Sort(gotDialed)
		if !slices.Equal(gotDialed, []string{"aaaaaaa2", "bbbbbbb2"}) {
			t.Fatalf("dialed rooms = %v, want only open rooms [aaaaaaa2 bbbbbbb2]", gotDialed)
		}
		got := out.String()
		for _, want := range []string{
			"# watching project SSO rollout (k3f7a2qz) · 2 open rooms",
			"[acme/api#42 @alice] phase Reviewing · PR #91",
			"[acme/web#7 @carol] team human:bob (via web): Looks great @carol",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("output missing %q:\n%s", want, got)
			}
		}
		if strings.Contains(got, "terminal") {
			t.Errorf("tool_call noise leaked into project watch:\n%s", got)
		}
	})

	t.Run("caps watched rooms at 20", func(t *testing.T) {
		members := make([]projectwire.Member, 25)
		for i := range members {
			id := fmt.Sprintf("r23456%c%c", 'a'+i/5, '2'+i%5)
			members[i] = projectwire.Member{
				Issue: i + 1, Title: "Task", State: "open", Room: id, Author: "alice",
				Status: &projectwire.Status{Kind: summary.KindRunning, Text: "Implementing"},
			}
		}
		view := projectwire.View{
			Schema: projectwire.Schema, ID: "k3f7a2qz", Title: "Big project", State: "open",
			Groups: []projectwire.Group{{Repository: "acme/api", Members: members}},
		}
		var dialed atomic.Int32
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/projects/k3f7a2qz" {
				_ = json.NewEncoder(w).Encode(view)
				return
			}
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			var hello wire.ClientFrame
			if wsjson.Read(r.Context(), c, &hello) != nil {
				return
			}
			_ = wsjson.Write(r.Context(), c, wire.ServerFrame{
				Type: wire.FrameState, ThroughSeq: 1,
				Snapshot: &wire.Snapshot{RoomID: hello.RoomID, Phase: "Active", You: wire.You{Role: "watcher"}},
			})
			if dialed.Add(1) == MaxProjectWatchRooms {
				cancel()
			}
			<-r.Context().Done()
		}))
		t.Cleanup(srv.Close)

		out := &watchOut{}
		c := Client{URL: srv.URL, Token: fixed, HC: srv.Client(), Stream: srv.Client(), Backoff: time.Millisecond}
		if err := c.WatchProject(ctx, "k3f7a2qz", 0, out); err != nil {
			t.Fatalf("WatchProject cap: %v", err)
		}
		if got := dialed.Load(); got != MaxProjectWatchRooms {
			t.Fatalf("dialed %d rooms, want cap %d", got, MaxProjectWatchRooms)
		}
		if !strings.Contains(out.String(), "+5 not watched; max 20") {
			t.Fatalf("missing cap notice:\n%s", out.String())
		}
	})

	t.Run("stops watching room when snapshot is Closed or Sealed", func(t *testing.T) {
		view := projectwire.View{
			Schema: projectwire.Schema, ID: "k3f7a2qz", Title: "Closing project", State: "open",
			Groups: []projectwire.Group{{
				Repository: "acme/api",
				Members: []projectwire.Member{
					{Issue: 1, State: "open", Room: "aaaaaaa2", Author: "alice",
						Status: &projectwire.Status{Kind: summary.KindRunning, Text: "Running"}},
					{Issue: 2, State: "open", Room: "bbbbbbb2", Author: "bob",
						Status: &projectwire.Status{Kind: summary.KindRunning, Text: "Running"}},
				},
			}},
		}
		var dials atomic.Int32
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/projects/k3f7a2qz" {
				_ = json.NewEncoder(w).Encode(view)
				return
			}
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			var hello wire.ClientFrame
			if wsjson.Read(r.Context(), c, &hello) != nil {
				return
			}
			dials.Add(1)
			phase := "Closed"
			if hello.RoomID == "bbbbbbb2" {
				phase = "Sealed"
			}
			_ = wsjson.Write(r.Context(), c, wire.ServerFrame{
				Type: wire.FrameState, ThroughSeq: 5,
				Snapshot: &wire.Snapshot{RoomID: hello.RoomID, Phase: phase, You: wire.You{Role: "watcher"}},
			})
			<-r.Context().Done()
		}))
		t.Cleanup(srv.Close)

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		out := &watchOut{}
		c := Client{URL: srv.URL, Token: fixed, HC: srv.Client(), Stream: srv.Client(), Backoff: time.Millisecond}
		if err := c.WatchProject(ctx, "k3f7a2qz", 10, out); err != nil {
			t.Fatalf("WatchProject closed/sealed: %v", err)
		}
		if ctx.Err() != nil {
			t.Fatalf("WatchProject did not exit on Closed/Sealed before context deadline: %v", ctx.Err())
		}
		if got := dials.Load(); got != 2 {
			t.Fatalf("dials = %d, want 2 (no reconnect on Closed/Sealed)", got)
		}
		if strings.Contains(out.String(), "disconnected:") {
			t.Fatalf("unexpected disconnected line:\n%s", out.String())
		}
	})

	t.Run("emit write error cancels peers and returns without reconnecting", func(t *testing.T) {
		view := projectwire.View{
			Schema: projectwire.Schema, ID: "k3f7a2qz", Title: "Pipe test", State: "open",
			Groups: []projectwire.Group{{
				Repository: "acme/api",
				Members: []projectwire.Member{
					{Issue: 1, State: "open", Room: "aaaaaaa2", Author: "alice",
						Status: &projectwire.Status{Kind: summary.KindRunning, Text: "Running"}},
					{Issue: 2, State: "open", Room: "bbbbbbb2", Author: "bob",
						Status: &projectwire.Status{Kind: summary.KindRunning, Text: "Running"}},
				},
			}},
		}
		var dials atomic.Int32
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/projects/k3f7a2qz" {
				_ = json.NewEncoder(w).Encode(view)
				return
			}
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			var hello wire.ClientFrame
			if wsjson.Read(r.Context(), c, &hello) != nil {
				return
			}
			dials.Add(1)
			_ = wsjson.Write(r.Context(), c, wire.ServerFrame{
				Type: wire.FrameState, ThroughSeq: 1,
				Snapshot: &wire.Snapshot{RoomID: hello.RoomID, Phase: "Active", You: wire.You{Role: "watcher"}},
			})
			if hello.RoomID == "aaaaaaa2" {
				_ = wsjson.Write(r.Context(), c, wire.ServerFrame{
					Type: wire.FrameEvent,
					Event: &envelope.Event{Seq: 1, Type: envelope.StateChanged,
						Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"},
						Payload: envelope.TaskStatePayload(envelope.TaskFacts{Phase: "Implementing"})},
				})
			}
			<-r.Context().Done()
		}))
		t.Cleanup(srv.Close)

		brokenPipe := errors.New("broken pipe")
		// Allow header line (write #1), fail on the first emitted event line (write #2).
		w := &failAfterWriter{failAfter: 1, err: brokenPipe}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		c := Client{URL: srv.URL, Token: fixed, HC: srv.Client(), Stream: srv.Client(), Backoff: time.Millisecond}
		err := c.WatchProject(ctx, "k3f7a2qz", 10, w)
		if !errors.Is(err, brokenPipe) {
			t.Fatalf("WatchProject err = %v, want %v", err, brokenPipe)
		}
		if got := dials.Load(); got > 2 {
			t.Fatalf("reconnected after emit failure: dials = %d", got)
		}
	})

	t.Run("reconnect before first event keeps Tail and nil AfterSeq", func(t *testing.T) {
		view := projectwire.View{
			Schema: projectwire.Schema, ID: "k3f7a2qz", Title: "Early drop", State: "open",
			Groups: []projectwire.Group{{
				Repository: "acme/api",
				Members: []projectwire.Member{
					{Issue: 1, State: "open", Room: "aaaaaaa2", Author: "alice",
						Status: &projectwire.Status{Kind: summary.KindRunning, Text: "Running"}},
				},
			}},
		}
		var (
			mu     sync.Mutex
			hellos []wire.ClientFrame
		)
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/projects/k3f7a2qz" {
				_ = json.NewEncoder(w).Encode(view)
				return
			}
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			var hello wire.ClientFrame
			if wsjson.Read(r.Context(), c, &hello) != nil {
				return
			}
			mu.Lock()
			hellos = append(hellos, hello)
			attempt := len(hellos)
			mu.Unlock()
			_ = wsjson.Write(r.Context(), c, wire.ServerFrame{
				Type: wire.FrameState, ThroughSeq: 50,
				Snapshot: &wire.Snapshot{RoomID: hello.RoomID, Phase: "Active", You: wire.You{Role: "watcher"}},
			})
			if attempt == 1 {
				_ = c.Close(websocket.StatusGoingAway, "restart")
				return
			}
			_ = wsjson.Write(r.Context(), c, wire.ServerFrame{
				Type: wire.FrameEvent,
				Event: &envelope.Event{Seq: 51, Type: envelope.StateChanged,
					Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"},
					Payload: envelope.TaskStatePayload(envelope.TaskFacts{Phase: "Reviewing"})},
			})
			<-r.Context().Done()
		}))
		t.Cleanup(srv.Close)

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		out := &watchOut{
			onWrite: func(all string) {
				if strings.Contains(all, "phase Reviewing") {
					cancel()
				}
			},
		}
		c := Client{URL: srv.URL, Token: fixed, HC: srv.Client(), Stream: srv.Client(), Backoff: time.Millisecond}
		if err := c.WatchProject(ctx, "k3f7a2qz", 12, out); err != nil {
			t.Fatalf("WatchProject reconnect: %v", err)
		}
		mu.Lock()
		gotHellos := slices.Clone(hellos)
		mu.Unlock()
		if len(gotHellos) != 2 {
			t.Fatalf("hellos = %+v, want 2 attempts", gotHellos)
		}
		if gotHellos[1].AfterSeq != nil || gotHellos[1].Tail != 12 {
			t.Fatalf("reconnect hello = %+v, want AfterSeq=nil Tail=12", gotHellos[1])
		}
	})

	t.Run("all initial dials failing returns an error", func(t *testing.T) {
		view := projectwire.View{
			Schema: projectwire.Schema, ID: "k3f7a2qz", Title: "Outage", State: "open",
			Groups: []projectwire.Group{{
				Repository: "acme/api",
				Members: []projectwire.Member{
					{Issue: 1, State: "open", Room: "aaaaaaa2", Author: "alice",
						Status: &projectwire.Status{Kind: summary.KindRunning, Text: "Running"}},
					{Issue: 2, State: "open", Room: "bbbbbbb2", Author: "bob",
						Status: &projectwire.Status{Kind: summary.KindRunning, Text: "Running"}},
				},
			}},
		}
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/projects/k3f7a2qz" {
				_ = json.NewEncoder(w).Encode(view)
				return
			}
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		}))
		t.Cleanup(srv.Close)

		out := &watchOut{}
		c := Client{URL: srv.URL, Token: fixed, HC: srv.Client(), Stream: srv.Client(), Backoff: time.Millisecond}
		if err := c.WatchProject(t.Context(), "k3f7a2qz", 10, out); err == nil {
			t.Fatal("WatchProject with all dials failing: expected non-nil error")
		}
	})
}
