// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"golang.org/x/sync/errgroup"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/wire"
)

// MaxProjectWatchRooms bounds the number of concurrent room WebSocket tails `maku watch --project`
// opens, matching the MCP `wait` project cap (D14).
const MaxProjectWatchRooms = 20

var (
	errEmit      = errors.New("write project watch line")
	errRoomEnded = errors.New("room ended")
)

type projectWatchTarget struct {
	roomID string
	prefix string
}

// WatchProject resolves selector's open rooms (at most MaxProjectWatchRooms), opens bounded
// WebSocket tails concurrently, and writes a single prefixed live stream (`[repo#42 @alice] ...`)
// for phase transitions, pull requests, needs, and Team comments until ctx is cancelled.
func (c Client) WatchProject(ctx context.Context, selector string, tail int, out io.Writer) error {
	view, err := c.Project(ctx, selector)
	if err != nil {
		return err
	}
	targets, skipped := projectOpenTargets(view)
	var outMu sync.Mutex
	emit := func(line string) error {
		outMu.Lock()
		defer outMu.Unlock()
		if _, err := fmt.Fprintln(out, printable(line)); err != nil {
			return fmt.Errorf("%w: %w", errEmit, err)
		}
		return nil
	}
	label := projectWatchLabel(view)
	if len(targets) == 0 {
		return emit(fmt.Sprintf("# project %s · no open rooms to watch", label))
	}
	noun := "rooms"
	if len(targets) == 1 {
		noun = "room"
	}
	head := fmt.Sprintf("# watching project %s (%s) · %d open %s", label, view.ID, len(targets), noun)
	if skipped > 0 {
		head += fmt.Sprintf(" (+%d not watched; max %d)", skipped, MaxProjectWatchRooms)
	}
	if err := emit(head); err != nil {
		return err
	}
	var (
		everConnected atomic.Bool
		errMu         sync.Mutex
		firstDialErr  error
	)
	recordDialErr := func(e error) {
		errMu.Lock()
		if firstDialErr == nil {
			firstDialErr = e
		}
		errMu.Unlock()
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(MaxProjectWatchRooms)
	for _, target := range targets {
		g.Go(func() error {
			return c.watchProjectRoom(gctx, target, tail, emit, func() { everConnected.Store(true) }, recordDialErr)
		})
	}
	err = g.Wait()
	if errors.Is(err, errEmit) {
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return err
	}
	if !everConnected.Load() {
		errMu.Lock()
		dialErr := firstDialErr
		errMu.Unlock()
		if dialErr != nil {
			return fmt.Errorf("watch project: no room could be watched: %w", dialErr)
		}
		return errors.New("watch project: no room could be watched")
	}
	return nil
}

func projectWatchLabel(view projectwire.View) string {
	if t := OneLine(view.Title); t != "" {
		return t
	}
	if view.Repository != "" && view.Issue > 0 {
		return fmt.Sprintf("%s#%d", view.Repository, view.Issue)
	}
	return view.ID
}

func projectOpenTargets(view projectwire.View) (targets []projectWatchTarget, skipped int) {
	seen := make(map[string]bool)
	for _, g := range view.Groups {
		for _, m := range g.Members {
			if m.Room == "" || !envelope.ValidID(m.Room) || seen[m.Room] || !projectMemberOpen(m) {
				continue
			}
			seen[m.Room] = true
			if len(targets) >= MaxProjectWatchRooms {
				skipped++
				continue
			}
			targets = append(targets, projectWatchTarget{
				roomID: m.Room,
				prefix: projectRoomPrefix(g.Repository, m.Issue, m.Room, m.Author),
			})
		}
	}
	return targets, skipped
}

func projectMemberOpen(m projectwire.Member) bool {
	if m.State == "closed" || m.Status == nil {
		return false
	}
	switch m.Status.Kind {
	case summary.KindDone, summary.KindFailed, summary.KindStopped:
		return false
	}
	return true
}

func projectRoomPrefix(repo string, issue int, roomID, author string) string {
	ref := roomID
	if repo != "" && issue > 0 {
		ref = repo + "#" + strconv.Itoa(issue)
	}
	if a := strings.TrimPrefix(strings.TrimSpace(author), "@"); a != "" {
		ref += " @" + a
	}
	return "[" + printable(ref) + "]"
}

func (c Client) watchProjectRoom(ctx context.Context, target projectWatchTarget, tail int, emit func(string) error, onConnect func(), onDialErr func(error)) error {
	first := c.Backoff
	if first <= 0 {
		first = time.Second
	}
	wait := first
	hello := wire.ClientFrame{Type: wire.FrameHello, RoomID: target.roomID, Tail: tail}
	connected := false
	states := 0
	var last int64
	for {
		prevStates := states
		err := c.watchProjectConn(ctx, hello, target.prefix, &connected, &states, &last, emit, onConnect)
		if states > prevStates {
			wait = first
		}
		if errors.Is(err, errEmit) {
			return err
		}
		if errors.Is(err, errRoomEnded) {
			return nil
		}
		if ctx.Err() != nil {
			return nil
		}
		var refused *Refusal
		if errors.Is(err, errToken) || (errors.As(err, &refused) && refused.Code == http.StatusUnauthorized) {
			return err
		}
		if !connected || !again(err) {
			if err != nil {
				onDialErr(err)
				if emitErr := emit(target.prefix + " disconnected: " + OneLine(err.Error())); emitErr != nil {
					return emitErr
				}
			}
			return nil
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		wait = min(wait*2, maxBackoff)
		if last > 0 {
			after := last
			hello = wire.ClientFrame{Type: wire.FrameHello, RoomID: target.roomID, AfterSeq: &after}
		} else {
			hello = wire.ClientFrame{Type: wire.FrameHello, RoomID: target.roomID, Tail: tail}
		}
	}
}

func (c Client) watchProjectConn(ctx context.Context, hello wire.ClientFrame, prefix string, connected *bool, states *int, last *int64, emit func(string) error, onConnect func()) error {
	conn, err := c.dial(ctx, hello)
	if err != nil {
		return err
	}
	defer func() { _ = conn.CloseNow() }()
	for {
		var f wire.ServerFrame
		if err := wsjson.Read(ctx, conn, &f); err != nil {
			if errors.Is(err, websocket.ErrMessageTooBig) {
				return fmt.Errorf("room %s: the broker sent a frame over %d MiB, which maku does not read: %w", hello.RoomID, maxFrame>>20, err)
			}
			return err
		}
		switch {
		case f.Type == wire.FrameState:
			*states++
			*connected = true
			onConnect()
			if f.Snapshot != nil && (f.Snapshot.Phase == "Closed" || f.Snapshot.Phase == "Sealed") {
				return errRoomEnded
			}
		case f.Type == wire.FrameEvent && f.Event != nil && f.Event.Seq > *last:
			*last = f.Event.Seq
			if line, ok := ProjectWatchLine(*f.Event); ok {
				if err := emit(prefix + " " + line); err != nil {
					return err
				}
			}
		}
	}
}

// ProjectWatchLine formats an event for the multiplexed `maku watch --project` stream, returning
// (line, true) for phase transitions, pull requests, needs, verdicts, handoffs, and Team comments,
// and ("", false) for noisy per-step events (tool calls, tool results, raw agent chat, heartbeats).
// All untrusted text is stripped of non-printable control characters and clipped to maxText runes.
func ProjectWatchLine(ev envelope.Event) (string, bool) {
	switch ev.Type {
	case envelope.StateChanged:
		return projectWatchStateChanged(ev.Payload)
	case envelope.ApprovalRequested:
		var p envelope.ApprovalRequestedPayload
		if json.Unmarshal(ev.Payload, &p) != nil {
			return "", false
		}
		s := "needs approval " + p.Class
		if p.Branch != "" {
			s += " (" + p.Branch + ")"
		}
		return printable(strings.Join(strings.Fields(s), " ")), true
	case envelope.ApprovalDecided:
		var p envelope.ApprovalDecidedPayload
		if json.Unmarshal(ev.Payload, &p) != nil {
			return "", false
		}
		s := "approval " + p.Decision
		if r := clipOneLine(p.Reason); r != "" {
			s += ": " + r
		}
		return printable(strings.Join(strings.Fields(s), " ")), true
	case envelope.Handoff:
		var p envelope.HandoffPayload
		if json.Unmarshal(ev.Payload, &p) != nil {
			return "", false
		}
		parts := []string{"handoff →", p.ToRole}
		if p.Commit != "" {
			parts = append(parts, "@", p.Commit)
		}
		s := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
		var question string
		if p.Scope != nil {
			question = clipOneLine(p.Scope.Question)
		}
		switch {
		case question != "":
			s += " · needs answer: " + question
		case p.Split != nil:
			s += " · needs split decision"
		}
		if sum := clipOneLine(p.Summary); sum != "" {
			s += ": " + sum
		}
		return printable(s), true
	case envelope.Message:
		var p envelope.MessagePayload
		if json.Unmarshal(ev.Payload, &p) != nil {
			return "", false
		}
		switch p.Kind {
		case envelope.KindTeamComment:
			s := "team " + ev.Actor.ID
			if p.Via != "" {
				s += " (via " + p.Via + ")"
			}
			if txt := clipOneLine(p.Text); txt != "" {
				s += ": " + txt
			}
			return printable(s), true
		case envelope.KindReviewVerdict:
			s := strings.Join(strings.Fields("review "+p.Verdict+" "+p.PullRequest), " ")
			if txt := clipOneLine(p.Text); txt != "" {
				s += ": " + txt
			}
			return printable(s), true
		case envelope.KindJudgeVerdict:
			s := strings.Join(strings.Fields("judge "+p.Verdict), " ")
			if txt := clipOneLine(p.Text); txt != "" {
				s += ": " + txt
			}
			return printable(s), true
		}
	}
	return "", false
}

func projectWatchStateChanged(raw json.RawMessage) (string, bool) {
	var fields map[string]any
	if json.Unmarshal(raw, &fields) != nil {
		return "", false
	}
	kind, _ := fields["kind"].(string)
	switch kind {
	case "task":
		var f envelope.TaskFacts
		if json.Unmarshal(raw, &f) != nil {
			return "", false
		}
		var parts []string
		if f.Phase != "" {
			parts = append(parts, "phase "+f.Phase)
		} else {
			parts = append(parts, "task")
		}
		if f.Reason != "" {
			parts = append(parts, f.Reason)
		}
		if f.PR != nil && f.PR.Number > 0 {
			parts = append(parts, fmt.Sprintf("PR #%d", f.PR.Number))
		}
		return printable(strings.Join(parts, " · ")), true
	case "run_phase", "room_phase":
		phase, _ := fields["phase"].(string)
		reason, _ := fields["reason"].(string)
		s := strings.Join(strings.Fields(kind+" "+phase+" "+reason), " ")
		if s == "" {
			return "", false
		}
		return printable(s), true
	}
	return "", false
}

func clipOneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxText {
		return string(r[:maxText]) + "…"
	}
	return s
}
