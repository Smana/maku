// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/webhook"
)

func pressDMButton(t *testing.T, rig *appRig, dmChannel, user, msgTS, actionID, value, actionTS string) int {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"type":    "block_actions",
		"team":    map[string]string{"id": rig.app.TeamID},
		"user":    map[string]string{"id": user},
		"channel": map[string]string{"id": dmChannel},
		"container": map[string]string{
			"message_ts": msgTS,
		},
		"actions": []map[string]string{{
			"action_id": actionID,
			"value":     value,
			"action_ts": actionTS,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"payload": {string(payload)}}.Encode()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/slack/interactions", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	rig.app.door().ServeHTTP(rec, req)
	return rec.Code
}

func TestAdviceDMQuestionOnRoomEndedAndDedup(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/maku"}, MaxCostUSD: 2})
	_ = rig.threads.Put(t.Context(), "aaaaaaaa", Thread{
		Channel:    "C03",
		TS:         "1729.0001",
		Repository: "Smana/maku",
		Author:     "U02DEF",
		Filer:      "U09MNT",
	})
	rig.broker.roomAdvice = map[string]chat.RoomAdvice{
		"aaaaaaaa|U02DEF": {Ask: true, Why: "closed"},
	}

	// First room.ended webhook posts the thread end line in C03 AND sends a private DM to U02DEF only.
	out := rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "aaaaaaaa", State: "Closed"})
	if out != "posted" {
		t.Fatalf("deliverEvent = %q, want posted", out)
	}
	dms := rig.slack.dms("U02DEF")
	if len(dms) != 1 {
		t.Fatalf("starter DMs = %d, want 1", len(dms))
	}
	if len(rig.slack.dms("U09MNT")) != 0 {
		t.Fatalf("teammate/filer received DM: %+v", rig.slack.dms("U09MNT"))
	}
	dm := dms[0]
	if dm.thread != "" {
		t.Errorf("DM should not be threaded: %q", dm.thread)
	}
	if !strings.Contains(dm.text, "closed without merging") || !strings.Contains(dm.text, "What went wrong?") {
		t.Errorf("DM text missing why/question: %q", dm.text)
	}
	blocksStr := string(dm.blocks)
	for _, want := range []string{"Off course", "Not really done", "Hard to review", "Something else", "Nothing was wrong", "Close"} {
		if !strings.Contains(blocksStr, want) {
			t.Errorf("DM blocks missing button %q: %s", want, blocksStr)
		}
	}
	// Ensure channel post does NOT contain the advice question.
	for _, p := range rig.posts() {
		if p.channel == "C03" && strings.Contains(p.text, "What went wrong?") {
			t.Fatalf("advice question leaked to channel C03: %+v", p)
		}
	}

	// Duplicate webhook delivery for the same (room, user) must NOT send a second DM.
	_ = rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "aaaaaaaa", State: "Closed"})
	if got := len(rig.slack.dms("U02DEF")); got != 1 {
		t.Fatalf("duplicate webhook sent %d DMs, want 1", got)
	}
}

func TestAdviceDMNotSentWhenAskFalseOrRoutine(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/maku"}, MaxCostUSD: 2})
	_ = rig.threads.Put(t.Context(), "aaaaaaaa", Thread{
		Channel:    "C03",
		TS:         "1729.0001",
		Repository: "Smana/maku",
		Author:     "U02DEF",
	})
	rig.broker.roomAdvice = map[string]chat.RoomAdvice{
		"aaaaaaaa|U02DEF": {Ask: false},
	}

	_ = rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "aaaaaaaa", State: "Merged"})
	if len(rig.slack.dms("U02DEF")) != 0 {
		t.Fatalf("ask=false should send no DM: %+v", rig.slack.dms("U02DEF"))
	}

	// Even if ask=true in stub, routine webhooks never ask.
	rig.broker.roomAdvice["aaaaaaaa|U02DEF"] = chat.RoomAdvice{Ask: true, Why: "closed"}
	_ = rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "aaaaaaaa", Source: "routine", State: "Closed"})
	if len(rig.slack.dms("U02DEF")) != 0 {
		t.Fatalf("routine should send no DM: %+v", rig.slack.dms("U02DEF"))
	}
}

func TestAdviceDMButtonFlowAnswerThenKeepOrDismiss(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/maku"}, MaxCostUSD: 2})
	rig.broker.adviceAnswer = chat.RoomAdvice{
		Ask:    false,
		Answer: "off_course",
		Tip: &chat.AdviceTip{
			Repository: "Smana/maku",
			Entry:      "scope",
			Pain:       "off_course",
			Line:       "Next time, say what to leave alone: a path or a feature.",
			Room:       "aaaaaaaa",
		},
	}

	// 1. User clicks "Off course" in DM -> broker receives answer, DM updates in place with tip + Keep/Dismiss buttons.
	code := pressDMButton(t, rig, "D01DM", "U02DEF", "1729.1000", actionAdviceOffCourse, adviceAnswerValue("aaaaaaaa", "off_course"), "1729.2001")
	if code != http.StatusOK {
		t.Fatalf("answer click status = %d", code)
	}
	if len(rig.broker.adviceAnswers) != 1 || rig.broker.adviceAnswers[0] != (adviceAnswerCall{room: "aaaaaaaa", user: "U02DEF", answer: "off_course"}) {
		t.Fatalf("broker answers = %+v", rig.broker.adviceAnswers)
	}
	updates := rig.slack.updatesMade()
	if len(updates) != 1 {
		t.Fatalf("updates = %d, want 1", len(updates))
	}
	if !strings.Contains(updates[0].text, "say what to leave alone") {
		t.Errorf("tip update text = %q", updates[0].text)
	}
	if !strings.Contains(string(updates[0].blocks), "Add to my next task") || !strings.Contains(string(updates[0].blocks), "Dismiss") {
		t.Errorf("tip update missing action buttons: %s", string(updates[0].blocks))
	}

	// 2. User clicks "Add to my next task" -> broker receives ActOnAdviceTip(kept), DM updates cleanly with no buttons.
	code = pressDMButton(t, rig, "D01DM", "U02DEF", "1729.1000", actionAdviceTipKeep, adviceTipValue("kept", "aaaaaaaa", "scope", "Smana/maku"), "1729.2002")
	if code != http.StatusOK {
		t.Fatalf("keep click status = %d", code)
	}
	if len(rig.broker.adviceTips) != 1 || rig.broker.adviceTips[0].act.Act != "kept" || rig.broker.adviceTips[0].act.Entry != "scope" {
		t.Fatalf("broker tip acts = %+v", rig.broker.adviceTips)
	}
	updates = rig.slack.updatesMade()
	if len(updates) != 2 || !strings.Contains(updates[1].text, "Saved") || strings.Contains(string(updates[1].blocks), `"actions"`) {
		t.Fatalf("keep update = %+v, blocks=%s", updates[1], string(updates[1].blocks))
	}

	// 3. User clicks "Dismiss" on another tip -> broker receives ActOnAdviceTip(dismissed), DM updates cleanly.
	code = pressDMButton(t, rig, "D01DM", "U02DEF", "1729.1001", actionAdviceTipDismiss, adviceTipValue("dismissed", "bbbbbbbb", "split", "Smana/maku"), "1729.2003")
	if code != http.StatusOK {
		t.Fatalf("dismiss click status = %d", code)
	}
	if len(rig.broker.adviceTips) != 2 || rig.broker.adviceTips[1].act.Act != "dismissed" {
		t.Fatalf("broker tip acts = %+v", rig.broker.adviceTips)
	}
	updates = rig.slack.updatesMade()
	if len(updates) != 3 || !strings.Contains(updates[2].text, "Dismissed") || strings.Contains(string(updates[2].blocks), `"actions"`) {
		t.Fatalf("dismiss update = %+v", updates[2])
	}
}

func TestAdviceDMFineClosedAndNonDMRefusal(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/maku"}, MaxCostUSD: 2})

	// Fine answer updates DM cleanly with no tip.
	rig.broker.adviceAnswer = chat.RoomAdvice{Ask: false, Answer: "fine"}
	pressDMButton(t, rig, "D01DM", "U02DEF", "1729.1000", actionAdviceFine, adviceAnswerValue("aaaaaaaa", "fine"), "1729.3001")
	updates := rig.slack.updatesMade()
	if len(updates) != 1 || !strings.Contains(updates[0].text, "nothing was wrong") || strings.Contains(string(updates[0].blocks), `"actions"`) {
		t.Fatalf("fine update = %+v", updates)
	}

	// Closed answer updates DM cleanly.
	rig.broker.adviceAnswer = chat.RoomAdvice{Ask: false, Answer: "closed"}
	pressDMButton(t, rig, "D01DM", "U02DEF", "1729.1001", actionAdviceClose, adviceAnswerValue("bbbbbbbb", "closed"), "1729.3002")
	updates = rig.slack.updatesMade()
	if len(updates) != 2 || !strings.Contains(updates[1].text, "Dismissed") || strings.Contains(string(updates[1].blocks), `"actions"`) {
		t.Fatalf("closed update = %+v", updates)
	}

	// Clicking an advice button in a non-DM channel is ignored (zero broker calls).
	before := len(rig.broker.adviceAnswers)
	pressDMButton(t, rig, "C03", "U02DEF", "1729.1002", actionAdviceOffCourse, adviceAnswerValue("cccccccc", "off_course"), "1729.3003")
	if len(rig.broker.adviceAnswers) != before {
		t.Fatal("advice button in non-DM channel should be ignored")
	}
}
