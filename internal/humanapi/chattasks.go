// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/sponsored"
	"github.com/Smana/maku/internal/store"
)

// POST /api/chat/tasks (v5 §1.2, §3.3): the proof-verified filing of a confirmed handoff plan. The
// Confirm click names the stored handoff and the hash of the plan its card showed; the broker files
// the plan it stored under that pair, takes no title or text from the adapter, requires the card's
// bound line to be "<repository>: <stored plan title>", and binds the thread the click came from to
// the new room itself. It is the only way an events provider's principal files for a chat user:
// run_create refuses that call proof_required.

// chatTasksPath is the route, registered beside the other chat routes when handoffs are stored.
const chatTasksPath = "/api/chat/tasks"

// The task route's own codes: filed is its success, thread_conflict a click from a thread that
// already hosts another room's task.
const (
	chatFiled          = "filed"
	chatThreadConflict = "thread_conflict"
)

// chatToolCodeRE is a closed refusal word as the run_create path spells one before its sentence.
var chatToolCodeRE = regexp.MustCompile(`^[a-z][a-z_]{0,63}$`)

// chatTaskAnswer is the route's answer: the closed code and, once filed, the factory's task.
type chatTaskAnswer struct {
	Result    string `json:"result"`
	Task      string `json:"task,omitempty"`
	Room      string `json:"room,omitempty"`
	Issue     int    `json:"issue,omitempty"`
	URL       string `json:"url,omitempty"`
	Duplicate bool   `json:"duplicate,omitempty"`
}

// chatTasks is POST /api/chat/tasks.
func (s *Server) chatTasks(w http.ResponseWriter, r *http.Request) {
	p, req, va, ok := s.chatActionAs(w, r, ChatTask)
	if !ok {
		return
	}
	// Bounded as a /mcp call is: a filing that outlives the write deadline would be filed and then
	// answered as a failure, and the adapter's retry is a replay.
	ctx, cancel := context.WithTimeout(r.Context(), mcpTimeout)
	defer cancel()
	res, result := s.chatFile(ctx, p, req, va)
	s.ChatProof.settle(r.Context(), p.ID, ChatTask, result)
	if m := s.ChatProof.Metrics; m != nil {
		m.ChatAction(r.Context(), va.Provider, string(ChatTask), chatProofWord(va), chatActionOutcome(result))
	}
	s.chatLogged(r.Context(), ChatTask, va, res.Room, result)
	w.Header().Set("Content-Type", "application/json")
	if code := chatActStatus(result); code != http.StatusOK {
		w.WriteHeader(code)
	}
	out := chatTaskAnswer{Result: result}
	if result == chatFiled {
		out.Task, out.Room, out.Issue, out.Duplicate = res.Task, res.Room, res.Issue, res.Duplicate
		out.URL = s.PublicURL + "/r/" + res.Room
	}
	writeJSON(w, out)
}

// chatFile is everything after the proof: the binding, the shape, the clicker's link, the thread,
// the handoff's author, the card's bound line, the filing and the thread row. It answers the
// factory's task and the closed code.
func (s *Server) chatFile(ctx context.Context, p authn.Principal, req ChatActionRequest, va VerifiedAction) (runrequest.TaskResult, string) {
	none := runrequest.TaskResult{}
	if p.AccessToken == "" {
		return none, slackNotPermitted
	}
	if code := chatBound(ChatTask, req, va); code != "" {
		return none, code
	}
	if code := s.chatFresh(va); code != "" {
		return none, code
	}
	if !chatTaskShaped(req, va) {
		return none, slackBadRequest
	}
	if s.ChatLinks == nil {
		return none, slackUnavailable
	}
	if s.ChatAct != nil && !s.ChatAct.allow(va.Provider+"/"+va.WorkspaceID+"/"+va.UserID) {
		return none, slackRateLimited
	}
	switch human, found, err := s.ChatLinks.ChatLink(ctx, va.Provider, va.WorkspaceID, va.UserID); {
	case err != nil:
		s.log().WarnContext(ctx, "chat action unreadable", "read", "chat link", "err", err)
		return none, slackUnavailable
	case !found || human == "":
		return none, slackNotLinked
	}
	if s.ChatThreads != nil {
		// A thread hosts one room: a click from one already bound files nothing.
		switch _, found, err := s.ChatThreads.ChatThread(ctx, va.Provider, va.WorkspaceID, va.ChannelID, va.ThreadID, s.now()); {
		case err != nil:
			s.log().WarnContext(ctx, "chat action unreadable", "read", "chat thread", "err", err)
			return none, slackUnavailable
		case found:
			return none, chatThreadConflict
		}
	}
	onBehalfOf := sponsored.FormatChatIdentity(va.Provider, va.WorkspaceID, va.UserID)
	// The handoff must be the clicker's own: a linked user cannot file another's stored plan.
	_, _, stored, err := s.readHandoff(ctx, p, req.Handoff, onBehalfOf, true, intake.SurfaceSlack)
	if err != nil {
		return none, s.chatToolCode(ctx, err)
	}
	if len(stored.Issues) == 0 {
		return none, slackBadRequest
	}
	if va.Signed && (!va.Bound || !sameID(intent.TaskLine(stored.Repository, stored.Issues[0].Title), va.BoundText)) {
		return none, chatTextHashMismatch
	}
	args, err := json.Marshal(map[string]string{"handoff": req.Handoff, "plan_hash": req.PlanHash, "on_behalf_of": onBehalfOf})
	if err != nil {
		return none, slackUnavailable
	}
	res, _, err := s.fileTasks(ctx, p, args, true)
	if err != nil {
		return none, s.chatToolCode(ctx, err)
	}
	if s.ChatThreads != nil && res.Room != "" {
		// The broker binds the thread itself, from the verified click: the adapter names no room.
		err := s.ChatThreads.UpsertChatThread(ctx, store.ChatThread{Provider: va.Provider, Workspace: va.WorkspaceID,
			Channel: va.ChannelID, Thread: va.ThreadID, RoomID: res.Room, Repository: stored.Repository,
			AuthorUser: va.UserID, FilerUser: va.UserID, IsDM: chatIsDM(va.Provider, va.ChannelID), TaskID: res.Task}, s.now())
		if err != nil {
			// The task is filed either way; the adapter can still bind the thread through PUT.
			s.log().WarnContext(ctx, "chat thread not bound to a filed task", "room", res.Room, "err", err)
		}
	}
	return res, chatFiled
}

// chatTaskShaped checks every field the filing reads: no room, approval, branch or text; a handoff
// id and a plan hash; the clicker, its channel and its thread in the provider's shapes.
func chatTaskShaped(req ChatActionRequest, va VerifiedAction) bool {
	return req.Room == "" && req.Approval == "" && req.Branch == "" && req.Text == "" &&
		strings.TrimSpace(req.Handoff) != "" && len(req.Handoff) <= 128 && hashRE.MatchString(req.PlanHash) &&
		chatUserShaped(va.Provider, va.UserID) && chatChannelShaped(va.Provider, va.ChannelID) &&
		chatThreadShaped(va.Provider, va.ThreadID)
}

// chatToolCode is the closed code of a run_create refusal: the word its sentence starts with (the
// factory's own reason for a rejected filing), plan_changed for a replanned plan, unavailable for
// anything else. No sentence is answered: the stored plan's text stays out of the answer.
func (s *Server) chatToolCode(ctx context.Context, err error) string {
	var rp replanned
	if errors.As(err, &rp) {
		return intake.ReasonPlanChanged
	}
	if ref, ok := asRefusal(err); ok {
		return ref.Reason
	}
	var te toolError
	if errors.As(err, &te) {
		code, rest, _ := strings.Cut(string(te), ":")
		if code == "rejected" {
			code = strings.TrimSpace(rest)
		}
		if chatToolCodeRE.MatchString(code) {
			return code
		}
	}
	s.log().WarnContext(ctx, "chat filing failed", "err", err)
	return slackUnavailable
}
