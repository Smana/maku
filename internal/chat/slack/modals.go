// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intent"
)

// Native Slack Modals (Slack v6, D10, D12):
// Pause cards (needs_author, plan_review) and live task cards expose adapter-local trigger buttons
// (Answer, Revise plan, Queue note) that call views.open with trigger_id and bounded JSON
// private_metadata ({action, room, channel, thread, cardTS}). Submitting the modal arrives as
// type: "view_submission" on both Socket Mode (SocketInteractive) and Events API (handleInteraction),
// validates input and metadata, dispatches to /api/chat/answers, /api/chat/plans, or
// /api/chat/steers, closes pause cards in place on success, posts an ephemeral confirmation or
// refusal, and counts slack_modal_submissions_total{action, outcome}.

const (
	actionModalAnswer     = "factory_modal_answer"
	actionModalPlanRevise = "factory_modal_plan_revise"
	actionModalQueue      = "factory_modal_queue"

	modalActionAnswer     = "answer"
	modalActionPlanRevise = "plan_revise"
	modalActionQueue      = "queue"

	modalAnswerLabel     = "Answer"
	modalPlanReviseLabel = "Revise plan"
	modalQueueLabel      = "Queue note"

	modalInputBlockID  = "maku_modal_input"
	modalInputActionID = "text"

	maxModalMetaBytes = 512

	modalEmptyInputLine = "Please enter a message before submitting."
	steerNowLineFormat  = "Live mid-run steering happens on the room page. Use Queue note (or `@maku queue: …`) for the next run, or steer live here: %s"
)

// ModalRecorder counts slack_modal_submissions_total{action, outcome}; a Recorder that does not
// implement it skips this family.
type ModalRecorder interface {
	ModalSubmission(ctx context.Context, action, outcome string)
}

func (a *App) modalCount(ctx context.Context, action, outcome string) {
	if r, ok := a.Metrics.(ModalRecorder); ok {
		r.ModalSubmission(ctx, action, outcome)
	}
}

type modalMeta struct {
	Action  string `json:"action"`
	Room    string `json:"room"`
	Channel string `json:"channel"`
	Thread  string `json:"thread"`
	CardTS  string `json:"cardTS,omitempty"`
}

type modalView struct {
	Type            string       `json:"type"`
	CallbackID      string       `json:"callback_id"`
	PrivateMetadata string       `json:"private_metadata"`
	Title           kitText      `json:"title"`
	Submit          kitText      `json:"submit"`
	Close           kitText      `json:"close"`
	Blocks          []modalBlock `json:"blocks"`
}

type modalBlock struct {
	Type    string            `json:"type"`
	BlockID string            `json:"block_id"`
	Label   kitText           `json:"label"`
	Element modalInputElement `json:"element"`
}

type modalInputElement struct {
	Type        string   `json:"type"`
	ActionID    string   `json:"action_id"`
	Multiline   bool     `json:"multiline,omitempty"`
	MaxLength   int      `json:"max_length,omitempty"`
	Placeholder *kitText `json:"placeholder,omitempty"`
}

type viewSubmissionPayload struct {
	Type                string `json:"type"`
	IsEnterpriseInstall bool   `json:"is_enterprise_install"`
	Team                struct {
		ID string `json:"id"`
	} `json:"team"`
	User struct {
		ID string `json:"id"`
	} `json:"user"`
	TriggerID string `json:"trigger_id"`
	View      struct {
		ID              string `json:"id"`
		CallbackID      string `json:"callback_id"`
		PrivateMetadata string `json:"private_metadata"`
		Hash            string `json:"hash"`
		State           struct {
			Values map[string]map[string]struct {
				Value string `json:"value"`
			} `json:"values"`
		} `json:"state"`
	} `json:"view"`
}

type viewSubmission struct {
	Team, User, TriggerID string
	ViewID, ViewHash      string
	Meta                  modalMeta
	RawText               string
	Text                  string
	Proof                 *chat.RawProof
	inline                bool
}

func modalValue(action, room string) string {
	return pressVersion + "|modal|" + action + "|" + room
}

func parseModalValue(v string) (action, room string, ok bool) {
	parts := strings.Split(v, "|")
	if len(parts) != 4 || parts[0] != pressVersion || parts[1] != "modal" || !validModalAction(parts[2]) || !roomRE.MatchString(parts[3]) {
		return "", "", false
	}
	return parts[2], parts[3], true
}

func validModalAction(action string) bool {
	switch action {
	case modalActionAnswer, modalActionPlanRevise, modalActionQueue:
		return true
	}
	return false
}

func modalActionForTrigger(actionID string) (string, bool) {
	switch actionID {
	case actionModalAnswer:
		return modalActionAnswer, true
	case actionModalPlanRevise:
		return modalActionPlanRevise, true
	case actionModalQueue:
		return modalActionQueue, true
	}
	return "", false
}

func modalCallbackID(action string) string { return "maku_modal_" + action }

func modalActGate(action string) string {
	switch action {
	case modalActionAnswer:
		return actAnswer
	case modalActionPlanRevise:
		return gatePlan
	default:
		return actSteer
	}
}

func modalInternalAct(action string) string {
	switch action {
	case modalActionAnswer:
		return actAnswer
	case modalActionPlanRevise:
		return actPlanRevise
	default:
		return actSteer
	}
}

func modalTextLimit(action string) (limit int, oneLine bool) {
	switch action {
	case modalActionAnswer:
		return chat.MaxAnswerText, true
	case modalActionPlanRevise:
		return intent.MaxPlanNote, true
	default:
		return intent.MaxSteerText, false
	}
}

func buildModalView(action string, meta modalMeta) modalView {
	metaBytes, _ := json.Marshal(meta)
	limit, _ := modalTextLimit(action)
	var title, submit, label, placeholder string
	switch action {
	case modalActionAnswer:
		title, submit = "Answer question", "Send answer"
		label, placeholder = "Your answer", "Type your answer for the scoper"
	case modalActionPlanRevise:
		title, submit = "Revise plan", "Send revision"
		label, placeholder = "What should change?", "Describe how the plan should be revised"
	default:
		title, submit = "Queue note", "Queue note"
		label, placeholder = "Note for the next run", "Guidance queued for the next agent run"
	}
	return modalView{
		Type:            "modal",
		CallbackID:      modalCallbackID(action),
		PrivateMetadata: string(metaBytes),
		Title:           kitText{Type: "plain_text", Text: title},
		Submit:          kitText{Type: "plain_text", Text: submit},
		Close:           kitText{Type: "plain_text", Text: actCancelLabel},
		Blocks: []modalBlock{{
			Type:    "input",
			BlockID: modalInputBlockID,
			Label:   kitText{Type: "plain_text", Text: label},
			Element: modalInputElement{
				Type:        "plain_text_input",
				ActionID:    modalInputActionID,
				Multiline:   true,
				MaxLength:   limit,
				Placeholder: &kitText{Type: "plain_text", Text: placeholder},
			},
		}},
	}
}

// modalOpenAction deduplicates and dispatches a modal trigger button press.
func (a *App) modalOpenAction(ctx context.Context, in interaction) string {
	key := proposalDedupKey(in)
	if !a.events.add(key) {
		return "duplicate"
	}
	if !a.enqueueFor(in, func() {
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
		defer cancel()
		a.count(hctx, "interactions", a.openModal(hctx, in))
	}) {
		a.events.forget(key)
		return "busy"
	}
	return "queued"
}

// openModal validates the trigger press and calls views.open with bounded private_metadata.
func (a *App) openModal(ctx context.Context, in interaction) string {
	wantAct, ok := modalActionForTrigger(in.ActionID)
	act, room, valOK := parseModalValue(in.Value)
	if !ok || !valOK || wantAct != act || in.TriggerID == "" {
		return "ignored"
	}
	thread := cmp.Or(in.ThreadTS, in.MessageTS)
	msg, err := a.Slack.Message(ctx, in.Channel, in.MessageTS)
	if err != nil {
		a.log().Warn("slack modal trigger message unreadable", "channel", in.Channel, "ts", in.MessageTS, "err", err)
		return a.pressAnswer(ctx, in, thread, actUnreadableLine, "error")
	}
	if msg.User == "" || msg.User != a.BotUserID || (msg.Metadata != nil && msg.Metadata.EventType == actClosedEventType) {
		return a.pressAnswer(ctx, in, thread, actGoneLine, "refused")
	}
	if msg.ThreadTS != "" {
		thread = msg.ThreadTS
	}
	if !a.channelActsOn(in.Channel, modalActGate(act)) {
		return a.pressAnswer(ctx, in, thread, actDisabledLine(modalInternalAct(act)), "not_enabled")
	}
	meta := modalMeta{
		Action:  act,
		Room:    room,
		Channel: in.Channel,
		Thread:  thread,
		CardTS:  in.MessageTS,
	}
	rawMeta, err := json.Marshal(meta)
	if err != nil || len(rawMeta) > maxModalMetaBytes {
		return "ignored"
	}
	if err := a.Slack.OpenView(ctx, in.TriggerID, buildModalView(act, meta)); err != nil {
		a.log().Warn("slack views.open failed", "action", act, "room", room, "err", err)
		return a.pressAnswer(ctx, in, thread, actUnavailableLine, "error")
	}
	return "opened"
}

// parseViewSubmissionPayload extracts and validates a view_submission JSON payload.
// Returns (sub, isViewSubmission, accepted): isViewSubmission is true whenever the JSON declares
// type == "view_submission", so callers know not to fall through to block_actions parsing.
func (a *App) parseViewSubmissionPayload(raw []byte) (viewSubmission, bool, bool) {
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &head) != nil || head.Type != "view_submission" {
		return viewSubmission{}, false, false
	}
	var p viewSubmissionPayload
	if json.Unmarshal(raw, &p) != nil || p.IsEnterpriseInstall ||
		!teamRE.MatchString(p.Team.ID) || p.Team.ID != a.TeamID ||
		!userRE.MatchString(p.User.ID) {
		return viewSubmission{}, true, false
	}
	if len(p.View.PrivateMetadata) == 0 || len(p.View.PrivateMetadata) > maxModalMetaBytes {
		return viewSubmission{}, true, false
	}
	var meta modalMeta
	dec := json.NewDecoder(strings.NewReader(p.View.PrivateMetadata))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&meta); err != nil || dec.More() {
		return viewSubmission{}, true, false
	}
	if !validModalAction(meta.Action) || p.View.CallbackID != modalCallbackID(meta.Action) ||
		!roomRE.MatchString(meta.Room) || !channelRE.MatchString(meta.Channel) || !tsRE.MatchString(meta.Thread) ||
		(meta.CardTS != "" && !tsRE.MatchString(meta.CardTS)) {
		return viewSubmission{}, true, false
	}
	if _, served := a.Channels[meta.Channel]; !served && !isDM(meta.Channel) {
		return viewSubmission{}, true, false
	}
	rawText := p.View.State.Values[modalInputBlockID][modalInputActionID].Value
	return viewSubmission{
		Team:      p.Team.ID,
		User:      p.User.ID,
		TriggerID: p.TriggerID,
		ViewID:    p.View.ID,
		ViewHash:  p.View.Hash,
		Meta:      meta,
		RawText:   rawText,
	}, true, true
}

func extractFormPayload(body []byte) ([]byte, bool) {
	q, err := url.ParseQuery(string(body))
	if err != nil {
		return nil, false
	}
	payloads := q["payload"]
	if len(payloads) != 1 || payloads[0] == "" || len(payloads[0]) > maxPressPayload {
		return nil, false
	}
	return []byte(payloads[0]), true
}

// modalNormalizeAndValidate checks that submitted modal text is non-empty and within the action's
// byte cap before normalizing control characters and whitespace.
func modalNormalizeAndValidate(action, raw string) (text, errMsg string) {
	limit, oneLine := modalTextLimit(action)
	clean := strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, raw)
	if oneLine {
		clean = intent.OneLine(clean)
	} else {
		clean = strings.TrimSpace(clean)
	}
	if clean == "" {
		return "", modalEmptyInputLine
	}
	if len(clean) > limit {
		return "", fmt.Sprintf("Text is too long (maximum %d bytes).", limit)
	}
	return clean, ""
}

// handleViewSubmissionHTTP handles a Slack Modal view_submission arriving on the Events API door.
// Returns true when body was a view_submission and the HTTP response has already been written.
func (a *App) handleViewSubmissionHTTP(w http.ResponseWriter, r *http.Request, body []byte, proof *chat.RawProof) bool {
	raw, ok := extractFormPayload(body)
	if !ok {
		return false
	}
	sub, isSub, accepted := a.parseViewSubmissionPayload(raw)
	if !isSub {
		return false
	}
	ctx := r.Context()
	if !accepted {
		a.count(ctx, "interactions", "ignored")
		w.WriteHeader(http.StatusOK)
		return true
	}
	if a.transport() == chat.TransportEvents {
		if !a.freshProof(proof) {
			a.count(ctx, "interactions", "bad_signature")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return true
		}
		sub.Proof = proof
	}
	text, errMsg := modalNormalizeAndValidate(sub.Meta.Action, sub.RawText)
	if errMsg != "" {
		a.modalCount(ctx, sub.Meta.Action, "refused")
		a.count(ctx, "interactions", "refused")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"response_action": "errors",
			"errors":          map[string]string{modalInputBlockID: errMsg},
		})
		return true
	}
	sub.Text = text
	switch outcome := a.dispatchViewSubmission(ctx, sub); outcome {
	case "queued":
		w.WriteHeader(http.StatusOK)
	case "busy":
		a.count(ctx, "interactions", outcome)
		http.Error(w, "busy", http.StatusServiceUnavailable)
	default:
		a.count(ctx, "interactions", outcome)
		w.WriteHeader(http.StatusOK)
	}
	return true
}

// handleViewSubmissionSocket handles a Slack Modal view_submission arriving over Socket Mode.
// Returns true when payload was a view_submission and has been handled.
func (a *App) handleViewSubmissionSocket(ctx context.Context, payload []byte) bool {
	sub, isSub, accepted := a.parseViewSubmissionPayload(payload)
	if !isSub {
		return false
	}
	if !accepted {
		a.count(ctx, "interactions", "ignored")
		return true
	}
	text, errMsg := modalNormalizeAndValidate(sub.Meta.Action, sub.RawText)
	if errMsg != "" {
		a.modalCount(ctx, sub.Meta.Action, "refused")
		if err := a.Slack.PostEphemeral(ctx, sub.Meta.Channel, sub.User, sub.Meta.Thread, errMsg); err != nil {
			a.log().Warn("slack modal validation ephemeral failed", "channel", sub.Meta.Channel, "err", err)
		}
		a.count(ctx, "interactions", "refused")
		return true
	}
	sub.Text = text
	sub.inline = true
	if outcome := a.dispatchViewSubmission(ctx, sub); outcome != "queued" {
		a.count(ctx, "interactions", outcome)
	}
	return true
}

func (a *App) dispatchViewSubmission(ctx context.Context, sub viewSubmission) string {
	key := "m|" + sub.Team + "/" + sub.User + "/" + sub.ViewID + "/" + sub.ViewHash + "/" + sub.TriggerID
	if !a.events.add(key) {
		return "duplicate"
	}
	run := func() {
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
		defer cancel()
		a.count(hctx, "interactions", a.submitModal(hctx, sub))
	}
	if sub.inline {
		run()
		return "queued"
	}
	if !a.enqueue(run) {
		a.events.forget(key)
		return "busy"
	}
	return "queued"
}

func (a *App) submitModal(ctx context.Context, sub viewSubmission) string {
	act := modalInternalAct(sub.Meta.Action)
	if !a.channelActsOn(sub.Meta.Channel, modalActGate(sub.Meta.Action)) {
		a.modalCount(ctx, sub.Meta.Action, "refused")
		if sub.Proof != nil {
			return "not_enabled"
		}
		if err := a.Slack.PostEphemeral(ctx, sub.Meta.Channel, sub.User, sub.Meta.Thread, actDisabledLine(act)); err != nil {
			a.log().Warn("slack ephemeral post failed", "channel", sub.Meta.Channel, "err", err)
		}
		return "not_enabled"
	}
	grammarID := actGrammar[act]
	val := ""
	if sub.Proof == nil {
		nonce := cmp.Or(modalViewNonce(sub.ViewID, sub.ViewHash), confirmNonce())
		if v, err := chat.ButtonValue(grammarID, chat.ConfirmPayload{Room: sub.Meta.Room, Nonce: nonce}, sub.Text, sub.User); err == nil {
			val = v
		}
	}
	req := a.actionRequest(sub.Team, sub.User, sub.Meta.Channel, sub.Meta.Thread, grammarID, val, sub.Proof)
	req.Room = sub.Meta.Room
	code, mirror, _, err := a.runAct(ctx, act, req, sub.Text)
	if sub.Proof != nil {
		if err != nil {
			a.log().Warn("slack signed modal submission not answered", "action", sub.Meta.Action, "err", err)
			a.modalCount(ctx, sub.Meta.Action, "error")
			return "error"
		}
		if signedSilent(code) {
			a.log().Debug("slack modal submission refused by broker", "code", code)
			a.modalCount(ctx, sub.Meta.Action, "refused")
			return "unverified"
		}
	}
	if err != nil {
		a.log().Warn("slack modal submission failed", "action", sub.Meta.Action, "err", err)
		a.modalCount(ctx, sub.Meta.Action, "error")
		if eerr := a.Slack.PostEphemeral(ctx, sub.Meta.Channel, sub.User, sub.Meta.Thread, actUnavailableLine); eerr != nil {
			a.log().Warn("slack ephemeral post failed", "channel", sub.Meta.Channel, "err", eerr)
		}
		return "error"
	}
	outcome, line, _ := loopResultLine(act, code, mirror, sub.User, sub.User)
	modalOutcome := "refused"
	switch outcome {
	case "decided":
		modalOutcome = "ok"
	case "error":
		modalOutcome = "error"
	}
	a.modalCount(ctx, sub.Meta.Action, modalOutcome)

	if shouldCloseModalPauseCard(sub.Meta.Action, code) {
		a.closeModalPauseCard(ctx, sub.Meta, line)
	}
	if eerr := a.Slack.PostEphemeral(ctx, sub.Meta.Channel, sub.User, sub.Meta.Thread, line); eerr != nil {
		a.log().Warn("slack modal confirmation ephemeral failed", "channel", sub.Meta.Channel, "err", eerr)
		return "error"
	}
	return outcome
}

func shouldCloseModalPauseCard(modalAction, code string) bool {
	switch modalAction {
	case modalActionAnswer:
		switch code {
		case "answered", "answered_restarted", "no_question", "task_ended", "sealed":
			return true
		}
	case modalActionPlanRevise:
		switch code {
		case "plan_revised", "already_decided", "no_plan", "task_ended", "sealed":
			return true
		}
	}
	return false
}

func (a *App) closeModalPauseCard(ctx context.Context, meta modalMeta, line string) {
	memoCh, memoTS := a.pauses.settle(meta.Room)
	ch, ts := meta.Channel, meta.CardTS
	if !tsRE.MatchString(ts) {
		ch, ts = memoCh, memoTS
	}
	if ch == "" || !tsRE.MatchString(ts) {
		return
	}
	unlock := a.edits.lock(ch, ts)
	defer unlock()
	if err := a.closeActMessage(ctx, ch, ts, line); err != nil {
		a.log().Warn("modal pause card close failed", "channel", ch, "ts", ts, "err", err)
	}
}

// isSteerNowPhrase reports whether text asks for live mid-run steering ("steer now …",
// "steer now: …", or "steer_now …"), which stays strictly in the OIDC Web UI under D12.
func isSteerNowPhrase(text string) bool {
	s := strings.ToLower(strings.TrimSpace(text))
	for _, prefix := range []string{"steer now", "steer_now"} {
		if s == prefix {
			return true
		}
		if rest, ok := strings.CutPrefix(s, prefix); ok && len(rest) > 0 {
			switch rest[0] {
			case ' ', '\t', '\n', ':', '?', '!', '.':
				return true
			}
		}
	}
	return false
}

func (a *App) steerNowLine(room string) string {
	return fmt.Sprintf(steerNowLineFormat, a.roomLink(room))
}

func modalViewNonce(viewID, viewHash string) string {
	switch {
	case viewID != "" && viewHash != "":
		return viewID + ":" + viewHash
	case viewID != "":
		return viewID
	default:
		return viewHash
	}
}
