// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/webhook"
)

// pressDM is user's press on a button of the message 1729.1000, in their own DM with the App.
func pressDM(t *testing.T, rig *appRig, channel, user, actionID, value, actionTS string) {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"type":      "block_actions",
		"team":      map[string]string{"id": rig.app.TeamID},
		"user":      map[string]string{"id": user},
		"channel":   map[string]string{"id": channel},
		"container": map[string]string{"message_ts": "1729.1000"},
		"actions":   []map[string]string{{"action_id": actionID, "value": value, "action_ts": actionTS}},
	})
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"payload": {string(payload)}}.Encode()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/slack/interactions", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	rig.app.door().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("press %s: %d", actionID, rec.Code)
	}
}

// endedTask is a task that U02DEF started in C03 and U09MNT filed.
func endedTask(t *testing.T) *appRig {
	t.Helper()
	rig := newAppRig(t, Channel{Repositories: []string{"acme/web"}, MaxCostUSD: 2})
	if err := rig.threads.Put(t.Context(), "aaaaaaaa", Thread{Channel: "C03", TS: "1729.0001", Repository: "acme/web", Author: "U02DEF", Filer: "U09MNT"}); err != nil {
		t.Fatal(err)
	}
	return rig
}

func TestTheQuestionGoesToWhoStartedTheTask(t *testing.T) {
	rig := endedTask(t)
	rig.broker.adviceDM = map[string]chat.RoomAdvice{"aaaaaaaa|U02DEF": {Ask: true, Why: "closed"}}
	if out := rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "aaaaaaaa", State: "Closed"}); out != "posted" {
		t.Fatalf("deliverEvent = %q, want posted", out)
	}
	dms := rig.slack.dms("U02DEF")
	if len(dms) != 1 || len(rig.slack.dms("U09MNT")) != 0 {
		t.Fatalf("messages: %+v to who started it, %+v to who filed it", dms, rig.slack.dms("U09MNT"))
	}
	if dms[0].thread != "" {
		t.Errorf("the message is in a thread: %q", dms[0].thread)
	}
	for _, want := range []string{"*acme/web*: The pull request was closed without merging.", "https://rooms.example/r/aaaaaaaa|Open in Maku", "What went wrong?"} {
		if !strings.Contains(dms[0].text, want) {
			t.Errorf("the message does not say %q: %q", want, dms[0].text)
		}
	}
	var at []int
	for _, want := range []string{`"text":"Off course"`, `"text":"Not really done"`, `"text":"Hard to review"`, `"text":"Something else"`, `"text":"Nothing"`,
		`"block_id":"maku_advice_dismiss"`, `"text":"Close"`, `"text":"Stop asking"`} {
		at = append(at, strings.Index(string(dms[0].blocks), want))
	}
	if at[0] < 0 || !slices.IsSorted(at) {
		t.Errorf("a button is missing, or out of order: %v in %s", at, dms[0].blocks)
	}
	if !strings.Contains(string(dms[0].blocks), "Maku asks at most once a day. Nobody else sees your answer.") {
		t.Errorf("the message does not say how often it comes, and who reads the answer: %s", dms[0].blocks)
	}
	for _, p := range rig.posts() {
		if p.channel == "C03" && strings.Contains(p.text, "What went wrong?") {
			t.Errorf("the channel was asked: %+v", p)
		}
	}
}

func TestATaskStartedOutsideSlackBringsNoMessage(t *testing.T) {
	rig := endedTask(t)
	if err := rig.threads.Put(t.Context(), "bbbbbbbb", Thread{Channel: "C03", TS: "1729.0002", Repository: "acme/web"}); err != nil {
		t.Fatal(err)
	}
	_ = rig.app.deliverEvent(t.Context(), webhook.Event{Type: "room.ended", Room: "bbbbbbbb", State: "Closed"})
	if len(rig.broker.adviceClaims) != 0 {
		t.Fatalf("the broker was asked about nobody: %q", rig.broker.adviceClaims)
	}
}

func TestNoQuestionByMessage(t *testing.T) {
	yes := map[string]chat.RoomAdvice{"aaaaaaaa|U02DEF": {Ask: true, Why: "closed"}}
	for _, c := range []struct {
		name  string
		event webhook.Event
		says  map[string]chat.RoomAdvice
		err   error
		asked int
	}{
		{"the broker says no: they had one today, or turned it off", webhook.Event{Type: "room.ended", State: "Closed"}, nil, nil, 1},
		{"the broker does not answer", webhook.Event{Type: "room.ended", State: "Closed"}, yes, errors.New("down"), 1},
		{"a routine's task", webhook.Event{Type: "room.ended", State: "Closed", Source: "routine"}, yes, nil, 0},
		{"a task that goes on", webhook.Event{Type: "room.pr_opened"}, yes, nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			rig := endedTask(t)
			rig.broker.adviceDM, rig.broker.adviceDMErr = c.says, c.err
			c.event.Room = "aaaaaaaa"
			_ = rig.app.deliverEvent(t.Context(), c.event)
			if dms := rig.slack.dms("U02DEF"); len(dms) != 0 {
				t.Errorf("sent %+v", dms)
			}
			if got := len(rig.broker.adviceClaims); got != c.asked {
				t.Errorf("the broker was asked %d times, want %d", got, c.asked)
			}
		})
	}
}

func TestAPressInTheMessage(t *testing.T) {
	tip := chat.RoomAdvice{Answer: "off_course", Tip: &chat.AdviceTip{Repository: "acme/web", Entry: "scope", Pain: "off_course",
		Line: "Next time, say what to leave alone: a path or a feature.", Source: "https://docs.example/scope", Room: "aaaaaaaa"}}
	for _, c := range []struct {
		name, action, value string
		answer              chat.RoomAdvice // the broker's
		says                []string
		buttons             bool
		answers             []adviceAnswerCall
		tips                []adviceTipCall
		stops               []string
	}{
		{name: "an answer that brings a tip", action: actionAdviceOffCourse, value: adviceAnswerValue("aaaaaaaa", "off_course"), answer: tip,
			says:    []string{"*acme/web*: Next time, say what to leave alone", "<https://docs.example/scope|Source>", "https://rooms.example/r/aaaaaaaa|Open in Maku"},
			buttons: true, answers: []adviceAnswerCall{{room: "aaaaaaaa", user: "U02DEF", answer: "off_course"}}},
		{name: "an answer that brings none", action: actionAdviceOther, value: adviceAnswerValue("aaaaaaaa", "other"),
			says: []string{"Noted."}, answers: []adviceAnswerCall{{room: "aaaaaaaa", user: "U02DEF", answer: "other"}}},
		{name: "nothing was wrong", action: actionAdviceFine, value: adviceAnswerValue("aaaaaaaa", "fine"),
			says: []string{"Noted."}, answers: []adviceAnswerCall{{room: "aaaaaaaa", user: "U02DEF", answer: "fine"}}},
		{name: "Close", action: actionAdviceClose, value: adviceAnswerValue("aaaaaaaa", "closed"),
			says: []string{"Closed."}, answers: []adviceAnswerCall{{room: "aaaaaaaa", user: "U02DEF", answer: "closed"}}},
		{name: "Stop asking", action: actionAdviceStop, value: adviceAnswerValue("aaaaaaaa", "stop"),
			says: []string{"Maku will not ask you again.", "https://rooms.example/system"}, stops: []string{"U02DEF"}},
		{name: "keep the tip", action: actionAdviceTipKeep, value: adviceTipValue("kept", "aaaaaaaa", "scope", "acme/web"),
			says: []string{"It will be in your next request on *acme/web*."},
			tips: []adviceTipCall{{user: "U02DEF", act: chat.AdviceTipAction{Repository: "acme/web", Entry: "scope", Act: "kept", Room: "aaaaaaaa"}}}},
		{name: "dismiss the tip", action: actionAdviceTipDismiss, value: adviceTipValue("dismissed", "aaaaaaaa", "scope", "acme/web"),
			says: []string{"Dismissed for 90 days on *acme/web*."},
			tips: []adviceTipCall{{user: "U02DEF", act: chat.AdviceTipAction{Repository: "acme/web", Entry: "scope", Act: "dismissed", Room: "aaaaaaaa"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			rig := endedTask(t)
			rig.broker.adviceAnswer = c.answer
			pressDM(t, rig, "D01DM", "U02DEF", c.action, c.value, "1729.2001")
			if !slices.Equal(rig.broker.adviceAnswers, c.answers) || !slices.Equal(rig.broker.adviceTips, c.tips) || !slices.Equal(rig.broker.adviceStops, c.stops) {
				t.Errorf("the broker got answers %+v, tips %+v, stops %+v", rig.broker.adviceAnswers, rig.broker.adviceTips, rig.broker.adviceStops)
			}
			updates := rig.slack.updatesMade()
			if len(updates) != 1 || updates[0].channel != "D01DM" || updates[0].ts != "1729.1000" {
				t.Fatalf("updates: %+v", updates)
			}
			for _, want := range c.says {
				if !strings.Contains(updates[0].text, want) {
					t.Errorf("the message does not say %q: %q", want, updates[0].text)
				}
			}
			if got := strings.Contains(string(updates[0].blocks), `"actions"`); got != c.buttons {
				t.Errorf("buttons left: %v, want %v: %s", got, c.buttons, updates[0].blocks)
			}
		})
	}
}

// As on the web: the message stays as it was, so the person can press again, and says so.
func TestAPressThatFailsSaysSo(t *testing.T) {
	down := errors.New("down")
	for name, press := range map[string][2]string{
		"an answer":     {actionAdviceOffCourse, adviceAnswerValue("aaaaaaaa", "off_course")},
		"Stop asking":   {actionAdviceStop, adviceAnswerValue("aaaaaaaa", "stop")},
		"an act on tip": {actionAdviceTipKeep, adviceTipValue("kept", "aaaaaaaa", "scope", "acme/web")},
	} {
		t.Run(name, func(t *testing.T) {
			rig := endedTask(t)
			rig.broker.adviceAnsErr, rig.broker.adviceTipErr, rig.broker.adviceStopErr = down, down, down
			pressDM(t, rig, "D01DM", "U02DEF", press[0], press[1], "1729.2001")
			if got := rig.slack.updatesMade(); len(got) != 0 {
				t.Errorf("the message changed: %+v", got)
			}
			want := ephemeral{channel: "D01DM", user: "U02DEF", text: "That was not saved. Try again."}
			if got := rig.slack.whispers(); !slices.Equal(got, []ephemeral{want}) {
				t.Errorf("said %+v, want %+v", got, want)
			}
		})
	}
}

func TestAdviceUpdateFailureNotifiesUser(t *testing.T) {
	rig := endedTask(t)
	rig.slack.failUpdates = 1
	pressDM(t, rig, "D01DM", "U02DEF", actionAdviceOther, adviceAnswerValue("aaaaaaaa", "other"), "1729.2001")
	if len(rig.broker.adviceAnswers) != 1 {
		t.Fatalf("broker answers = %+v, want 1", rig.broker.adviceAnswers)
	}
	want := ephemeral{channel: "D01DM", user: "U02DEF", text: adviceSavedNoUpdate}
	if got := rig.slack.whispers(); !slices.Equal(got, []ephemeral{want}) {
		t.Errorf("said %+v, want %+v", got, want)
	}
}

func TestAdviceFormattingGuards(t *testing.T) {
	for _, c := range []struct {
		name, repo, why, roomsURL, want string
	}{
		{"empty repo", "", "closed", "https://rooms.example", "The pull request was closed without merging. <https://rooms.example/r/aaaaaaaa|Open in Maku>\nWhat went wrong?"},
		{"unknown why", "acme/web", "mystery", "https://rooms.example", "*acme/web* <https://rooms.example/r/aaaaaaaa|Open in Maku>\nWhat went wrong?"},
		{"empty repo and why", "", "", "https://rooms.example", "<https://rooms.example/r/aaaaaaaa|Open in Maku>\nWhat went wrong?"},
		{"empty roomsURL", "acme/web", "closed", "", "*acme/web*: The pull request was closed without merging.\nWhat went wrong?"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _ := adviceQuestionMessage("aaaaaaaa", c.repo, c.why, c.roomsURL)
			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
			if strings.HasPrefix(got, "*: ") || strings.Contains(got, "**: ") {
				t.Errorf("malformed prefix in %q", got)
			}
		})
	}
	for _, c := range []struct {
		name, source, want string
	}{
		{"https link with ampersand", "https://docs.example/scope?a=1&b=2", "<https://docs.example/scope?a=1&amp;b=2|Source>"},
		{"http rejected", "http://docs.example/scope", ""},
		{"javascript rejected", "javascript:alert(1)", ""},
		{"pipe rejected", "https://docs.example/scope|Fake", ""},
		{"angle bracket rejected", "https://docs.example/scope>x", ""},
		{"empty source", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			text, _ := adviceTipMessage("aaaaaaaa", &chat.AdviceTip{Repository: "acme/web", Entry: "scope", Line: "Try this.", Source: c.source}, "https://rooms.example")
			if c.want == "" && strings.Contains(text, "|Source>") {
				t.Errorf("unsafe source rendered in %q", text)
			}
			if c.want != "" && !strings.Contains(text, c.want) {
				t.Errorf("got %q, want %q", text, c.want)
			}
		})
	}
}

func TestTheButtonsWorkInADMOnly(t *testing.T) {
	rig := endedTask(t)
	pressDM(t, rig, "C03", "U02DEF", actionAdviceOffCourse, adviceAnswerValue("aaaaaaaa", "off_course"), "1729.3001")
	pressDM(t, rig, "C03", "U02DEF", actionAdviceStop, adviceAnswerValue("aaaaaaaa", "stop"), "1729.3002")
	if len(rig.broker.adviceAnswers)+len(rig.broker.adviceStops) != 0 {
		t.Fatal("a press in a channel reached the broker")
	}
}

// The question is one question: Slack asks it in the web page's words.
func TestTheMessageUsesTheWebPagesWords(t *testing.T) {
	src, err := os.ReadFile("../../../web/src/advice.ts")
	if err != nil {
		t.Fatal(err)
	}
	between := func(from, to string) string {
		_, rest, ok := strings.Cut(string(src), from)
		block, _, closed := strings.Cut(rest, to)
		if !ok || !closed {
			t.Fatalf("web/src/advice.ts has no %q", from)
		}
		return block
	}
	var labels []adviceAnswerButton
	for _, m := range regexp.MustCompile(`\["(\w+)", "([^"]+)"\]`).FindAllStringSubmatch(between("const ANSWERS", "];"), -1) {
		labels = append(labels, adviceAnswerButton{answer: m[1], label: m[2]})
	}
	var ours []adviceAnswerButton
	for _, b := range adviceAnswerButtons[:len(labels)] {
		ours = append(ours, adviceAnswerButton{answer: b.answer, label: b.label})
	}
	if len(labels) != 5 || !slices.Equal(ours, labels) {
		t.Errorf("Slack's answers are %v, the page's %v", ours, labels)
	}
	why := map[string]string{}
	for _, m := range regexp.MustCompile(`(\w+): "([^"]+)"`).FindAllStringSubmatch(between("const WHY: Record<string, string> = {", "};"), -1) {
		why[m[1]] = m[2]
	}
	if !maps.Equal(why, adviceWhy) {
		t.Errorf("Slack's reasons are %v, the page's %v", adviceWhy, why)
	}
}
