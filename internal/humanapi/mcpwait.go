// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/summary"
)

const (
	waitDefault   = 300 * time.Second
	waitMax       = 1800 * time.Second
	maxWatched    = 20
	waitPoll      = 5 * time.Second
	waitMaxPoll   = 30 * time.Second
	waitPrefix    = "wait."
	condNeedsYou  = "needs_you"
	condPROpened  = "pr_opened"
	condMentioned = "mentioned"
	condEnded     = "ended"
	condTimeout   = "timeout"
)
const waitDescription = "Follow a task or project until it needs the developer, opens a pull request, mentions them, or ends."

var waitSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"task":{"type":"string","minLength":1,"description":"the room's id, #<issue>, PR #<n>, a bare number or a fragment of its title"},"project":{"type":"string","minLength":1,"maxLength":512,"description":"a project's 8-character id, owner/name#N, or umbrella issue URL; mutually exclusive with task"},"timeout":{"type":"integer","minimum":1,"maximum":1800}}}`)

type waitToolArgs struct {
	Task    string `json:"task"`
	Project string `json:"project"`
	Timeout *int   `json:"timeout"`
}

func (s *Server) waitArguments(ctx context.Context, p authn.Principal, args json.RawMessage) (waitToolArgs, time.Duration, error) {
	var a waitToolArgs
	bad := toolError("invalid_arguments: task is a task id, project is a project selector, timeout is 1 to 1800 seconds")
	if mcpwire.DecodeArgs(args, &a) != nil {
		return a, 0, bad
	}
	if a.Task != "" && a.Project != "" {
		return a, 0, toolError("invalid_arguments: pass either task or project, not both")
	}
	if a.Task != "" {
		id, err := s.resolveTaskRef(ctx, p, a.Task)
		if err != nil {
			return a, 0, err
		}
		if !envelope.ValidID(id) {
			return a, 0, bad
		}
		a.Task = id
	}
	if a.Project != "" {
		view, _, err := s.resolveProject(ctx, p, a.Project)
		if err != nil {
			return a, 0, err
		}
		a.Project = view.ID
	}
	ttl := waitDefault
	if a.Timeout != nil {
		ttl = time.Duration(*a.Timeout) * time.Second
		if ttl < time.Second || ttl > waitMax {
			return a, 0, bad
		}
	}
	return a, ttl, nil
}

type waitMark struct {
	Room           string `json:"r"`
	Needs          int    `json:"n,omitempty"`
	Need           string `json:"d,omitempty"`
	PR             bool   `json:"p,omitempty"`
	Ended          bool   `json:"e,omitempty"`
	UnreadMentions int    `json:"u,omitempty"`
}

func needKey(id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:4])
}
func rowEnded(r roomRow) bool {
	return r.State == summary.StateDone || r.State == summary.StateFailed || r.State == summary.StateStopped
}
func markOf(r roomRow, unreadMentions int) waitMark {
	m := waitMark{
		Room:           r.ID,
		Needs:          min(r.NeedsYou, 999),
		PR:             r.PR > 0,
		Ended:          rowEnded(r),
		UnreadMentions: min(max(unreadMentions, 0), 999),
	}
	if r.Need != nil {
		m.Need = needKey(r.Need.ID)
	}
	return m
}
func (m waitMark) condition(now roomRow, unreadMentions int) string {
	hasNewNeed := (now.NeedsYou > 0 && m.Needs == 0) || (now.Need != nil && needKey(now.Need.ID) != m.Need)
	isMentionOnly := now.Need != nil && now.Need.Kind == summary.NeedMention
	switch {
	case hasNewNeed && now.Need != nil && !isMentionOnly:
		return condNeedsYou
	case unreadMentions > m.UnreadMentions:
		return condMentioned
	case hasNewNeed:
		return condNeedsYou
	case !m.PR && now.PR > 0:
		return condPROpened
	case !m.Ended && rowEnded(now):
		return condEnded
	}
	return ""
}

type waitTask struct {
	V       int        `json:"v"`
	By      string     `json:"by"`
	Marks   []waitMark `json:"m"`
	Created int64      `json:"created"`
	TTL     int64      `json:"ttl"`
}

func (t waitTask) id() string {
	b, _ := json.Marshal(t)
	return waitPrefix + base64.RawURLEncoding.EncodeToString(b)
}
func (t waitTask) deadline() time.Time { return time.UnixMilli(t.Created + t.TTL) }
func (t waitTask) rooms() []string {
	ids := make([]string, len(t.Marks))
	for i, m := range t.Marks {
		ids[i] = m.Room
	}
	return ids
}
func (t waitTask) hit(rows map[string]roomRow, mentions map[string]int) (room, cond string) {
	for _, m := range t.Marks {
		if now, ok := rows[m.Room]; ok {
			if c := m.condition(now, mentions[m.Room]); c != "" {
				return m.Room, c
			}
		}
	}
	return "", ""
}
func decodeWaitTask(id string, p authn.Principal, now time.Time) (waitTask, bool) {
	raw, ok := strings.CutPrefix(id, waitPrefix)
	if !ok || len(id) > maxTaskID {
		return waitTask{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	var t waitTask
	if err != nil || mcpwire.DecodeArgs(b, &t) != nil || t.V != 1 || t.By != p.ID || p.Sponsored || len(t.Marks) == 0 || len(t.Marks) > maxWatched || t.TTL < 1000 || t.TTL > waitMax.Milliseconds() || t.Created+t.TTL < now.Add(-taskRetention).UnixMilli() || t.Created > now.Add(taskSkew).UnixMilli() {
		return waitTask{}, false
	}
	for _, m := range t.Marks {
		if !envelope.ValidID(m.Room) || m.Needs < 0 || m.Needs > 999 || (m.Need != "" && len(m.Need) != 8) || m.UnreadMentions < 0 || m.UnreadMentions > 999 {
			return waitTask{}, false
		}
	}
	return t, true
}

// unreadMentionCounts returns the caller's unread team_mentions count for each room in rows, or
// nil when mentions are unwired, the caller has no linked login, or the lookup fails.
func (s *Server) unreadMentionCounts(ctx context.Context, p authn.Principal, rows map[string]roomRow) map[string]int {
	if s.Mentions == nil || p.Sponsored || p.Kind != envelope.ActorHuman || len(rows) == 0 {
		return nil
	}
	ids := make([]string, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	// Prefer rooms with a repository first so Identity.Login can resolve the login even before
	// CachedLogin is warm.
	var login string
	tries := 0
	for _, withRepo := range []bool{true, false} {
		for _, id := range ids {
			if tries >= maxLoginTries || login != "" {
				break
			}
			repo := rows[id].Repository
			if (repo != "") != withRepo {
				continue
			}
			tries++
			var room *v1alpha1.Room
			if repo != "" {
				room = &v1alpha1.Room{Spec: v1alpha1.RoomSpec{Repository: repo}}
			}
			if l := s.actorAuthorLogin(ctx, room, p); l != "" {
				login = l
			}
		}
	}
	if login == "" {
		return nil
	}
	ms, err := s.Mentions.UnreadMentions(ctx, login, "")
	if err != nil {
		s.log().WarnContext(ctx, "wait: unread mentions unreadable", errAttr(err))
		return nil
	}
	counts := make(map[string]int, len(ms))
	for _, m := range ms {
		if _, watched := rows[m.RoomID]; watched {
			counts[m.RoomID]++
		}
	}
	return counts
}

func (s *Server) waitRows(ctx context.Context, p authn.Principal, rooms []string, project string) (map[string]roomRow, map[string]int, error) {
	f := &roomFilter{mine: len(rooms) == 0 && project == "", project: project}
	if len(rooms) > 0 {
		f.only = make(map[string]bool, len(rooms))
		for _, id := range rooms {
			f.only[id] = true
		}
	}
	rows, _, err := s.roomRows(ctx, p, f)
	if err != nil {
		return nil, nil, err
	}
	if len(rooms) == 0 {
		rows = slices.DeleteFunc(rows, rowEnded)
		slices.SortStableFunc(rows, func(x, y roomRow) int { return y.LastEventAt.Compare(x.LastEventAt) })
		rows = rows[:min(len(rows), maxWatched)]
	}
	out := map[string]roomRow{}
	for _, r := range rows {
		if envelope.ValidID(r.ID) && (len(rooms) == 0 || slices.Contains(rooms, r.ID)) {
			out[r.ID] = r
		}
	}
	return out, s.unreadMentionCounts(ctx, p, out), nil
}
func (s *Server) waitBase(ctx context.Context, p authn.Principal, task, project string, ttl time.Duration) (t waitTask, nothing any, err error) {
	var rooms []string
	if task != "" {
		rooms = []string{task}
	}
	rows, mentions, err := s.waitRows(ctx, p, rooms, project)
	switch {
	case err != nil:
		return t, nil, err
	case task != "" && len(rows) == 0:
		return t, nil, toolError("unknown_task: " + task + " is not one of the tasks you can see")
	case project != "" && len(rows) == 0:
		return t, viewResult{text: "This project has no open tasks to follow.", data: map[string]any{"task": "", "project": project, "condition": "none"}}, nil
	case len(rows) == 0:
		return t, viewResult{text: "You have no open tasks to follow.", data: map[string]any{"task": "", "condition": "none"}}, nil
	}
	ids := make([]string, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	t = waitTask{V: 1, By: p.ID, Created: s.now().UnixMilli(), TTL: ttl.Milliseconds()}
	for _, id := range ids {
		t.Marks = append(t.Marks, markOf(rows[id], mentions[id]))
	}
	for len(t.id()) > maxTaskID && len(t.Marks) > 1 {
		t.Marks = t.Marks[:len(t.Marks)-1]
	}
	return t, nil, nil
}
func (s *Server) waitBounded(ctx context.Context, p authn.Principal, t waitTask, budget time.Duration) (any, error) {
	start, interval := s.now(), waitPoll
	seqs := map[string]int64{}
	for {
		left := budget - s.now().Sub(start)
		if left <= 0 {
			s.countWait(ctx, "bounded", condTimeout)
			return s.waitTimeout(ctx, p, t), nil
		}
		fired, stop := s.timer(min(interval, left))
		select {
		case <-ctx.Done():
			stop()
			return nil, ctx.Err()
		case <-fired:
		}
		rows, mentions, err := s.waitRows(ctx, p, t.rooms(), "")
		if err != nil {
			return nil, err
		}
		if room, cond := t.hit(rows, mentions); cond != "" {
			s.countWait(ctx, "bounded", cond)
			return s.waitDone(ctx, p, room, cond), nil
		}
		moved := false
		for id, r := range rows {
			if last, seen := seqs[id]; seen && last != r.LastSeq {
				moved = true
			}
			seqs[id] = r.LastSeq
		}
		if interval = min(interval*3/2, waitMaxPoll); moved {
			interval = waitPoll
		}
	}
}
func (s *Server) waitTimeout(ctx context.Context, p authn.Principal, t waitTask) blockResult {
	data := map[string]any{"task": "", "condition": condTimeout, "next": "nothing new yet: call wait again with the same arguments"}
	excludeRoom := ""
	if len(t.Marks) == 1 {
		data["task"] = t.Marks[0].Room
		excludeRoom = t.Marks[0].Room
	}
	block := roomview.Block(roomview.BlockIn{
		State:   roomview.BlockRunning,
		Status:  "Nothing new yet.",
		Waiting: s.otherWaitingCount(ctx, p, excludeRoom),
	})
	return blockResult{
		state: roomview.BlockRunning,
		block: block,
		agent: "Call wait again.",
		data:  data,
	}
}
func (s *Server) waitDone(ctx context.Context, p authn.Principal, room, cond string) blockResult {
	data := map[string]any{"task": room, "condition": cond, "untrusted": true}
	since, _ := parseBriefSince("", s.now())
	env, err := s.readTask(ctx, room, p, since)
	if err != nil {
		data["next"] = "call task to see where it stands"
		block := roomview.Block(roomview.BlockIn{
			State:   roomview.BlockRunning,
			Title:   "Task " + room,
			Status:  cond,
			Waiting: s.otherWaitingCount(ctx, p, room),
		})
		return blockResult{state: roomview.BlockRunning, block: block, agent: "Call task to see where it stands.", data: data}
	}
	switch {
	case env.Question != nil:
		data["next"] = "call answer with the task"
	case cond == condMentioned:
		data["next"] = "tell the developer they were mentioned in Team on the task page"
	case len(env.NeedsYou) > 0 && env.NeedsYou[0].Kind == "approval":
		if link := env.NeedsYou[0].URL; taskAllowedURL(link, s.PublicURL) {
			data["link"] = link
		}
		data["next"] = "show the developer the link: approvals are decided on the room page"
	case cond == condEnded:
		data["next"] = "tell the developer how the task ended"
	default:
		data["next"] = "show the developer the task as it is"
	}
	state, block, agent := s.taskBlock(ctx, p, env, cond)
	return blockResult{state: state, block: block, agent: agent, data: data}
}
func (s *Server) waitTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	a, ttl, err := s.waitArguments(ctx, p, args)
	if err != nil {
		return nil, err
	}
	t, nothing, err := s.waitBase(ctx, p, a.Task, a.Project, ttl)
	if err != nil || nothing != nil {
		return nothing, err
	}
	if c := mcpClientFrom(ctx); c.stateless && c.tasks {
		view, _, _, err := s.waitTaskStatus(ctx, p, t)
		if err != nil {
			return nil, err
		}
		return taskHandle(task28(view, "task", nil)), nil
	}
	return s.waitBounded(ctx, p, t, min(ttl, s.waitBound()))
}
func (s *Server) waitToolEntry() mcpTool {
	return mcpTool{name: mcpwire.Wait, call: s.waitTool, description: waitDescription, schema: waitSchema, tasks: true}
}
func (s *Server) countWait(ctx context.Context, mode, cond string) {
	outcome := "settled"
	switch cond {
	case condNeedsYou, condPROpened, condMentioned:
		outcome = "needs_you"
	case condTimeout:
		outcome = "timeout"
	}
	if s.Metrics != nil {
		s.Metrics.MCPWait(ctx, mode, outcome)
	}
}

func (s *Server) waitTaskStatus(ctx context.Context, p authn.Principal, t waitTask) (view taskView, result map[string]any, cond string, err error) {
	now := s.now()
	view = taskView{TaskID: t.id(), Status: taskWorking, CreatedAt: time.UnixMilli(t.Created).UTC(), LastUpdatedAt: now.UTC(), TTL: t.TTL, PollInterval: taskPoll.Milliseconds(), StatusMessage: "following tasks"}
	rows, mentions, err := s.waitRows(ctx, p, t.rooms(), "")
	if err != nil {
		return view, nil, "", err
	}
	var done blockResult
	room, cond := t.hit(rows, mentions)
	switch {
	case cond != "":
		done = s.waitDone(ctx, p, room, cond)
	case !now.Before(t.deadline()):
		cond, done = condTimeout, s.waitTimeout(ctx, p, t)
	default:
		return view, nil, "", nil
	}
	view.Status = taskCompleted
	result = mcpwire.BlockResult(done.block, done.agent, done.data, done.isError)
	return view, result, cond, nil
}
func (s *Server) startWait(ctx context.Context, w http.ResponseWriter, id json.RawMessage, p authn.Principal, args, task json.RawMessage) {
	a, ttl, err := s.waitArguments(ctx, p, args)
	var opts struct {
		TTL *int64 `json:"ttl"`
	}
	if err == nil && mcpwire.DecodeArgs(task, &opts) != nil {
		err = toolError("invalid_arguments: task takes {ttl?}")
	}
	if err != nil {
		s.writeTool(ctx, w, id, p, mcpwire.Wait, nil, err)
		return
	}
	if opts.TTL != nil {
		ttl = time.Duration(min(max(*opts.TTL, minTailWait.Milliseconds()), waitMax.Milliseconds())) * time.Millisecond
	}
	t, nothing, err := s.waitBase(ctx, p, a.Task, a.Project, ttl)
	if err != nil || nothing != nil {
		s.writeTool(ctx, w, id, p, mcpwire.Wait, nothing, err)
		return
	}
	view, _, _, err := s.waitTaskStatus(ctx, p, t)
	if err != nil {
		s.writeTaskError(ctx, w, id, mcpwire.Wait, err)
		return
	}
	s.mcpCounted(ctx, mcpwire.Wait, "ok")
	mcpwire.Write(w, id, map[string]any{"task": view}, nil)
}
func task28(view taskView, resultType string, result map[string]any) map[string]any {
	out := map[string]any{"resultType": resultType, "taskId": view.TaskID, "status": view.Status, "statusMessage": view.StatusMessage, "createdAt": view.CreatedAt, "lastUpdatedAt": view.LastUpdatedAt, "ttlMs": view.TTL, "pollIntervalMs": view.PollInterval}
	if view.Status == taskCompleted && result != nil {
		result["resultType"] = "complete"
		out["result"] = result
	}
	return out
}
