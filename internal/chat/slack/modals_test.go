// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/webhook"
)

func modalSubmissionPayload(t *testing.T, mutate func(map[string]any)) string {
	t.Helper()
	meta, err := json.Marshal(modalMeta{
		Action:  modalActionAnswer,
		Room:    answerRoom,
		Channel: "C03",
		Thread:  proposalThreadTS,
		CardTS:  "1729.1000",
	})
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{
		"type":                  "view_submission",
		"is_enterprise_install": false,
		"team":                  map[string]any{"id": "T01ABC"},
		"user":                  map[string]any{"id": "U09XYZ"},
		"trigger_id":            "trig.sub.1",
		"view": map[string]any{
			"id":               "V0123",
			"callback_id":      modalCallbackID(modalActionAnswer),
			"private_metadata": string(meta),
			"hash":             "1729.hash1",
			"state": map[string]any{
				"values": map[string]any{
					modalInputBlockID: map[string]any{
						modalInputActionID: map[string]any{
							"type":  "plain_text_input",
							"value": "use postgres 17",
						},
					},
				},
			},
		},
	}
	if mutate != nil {
		mutate(m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestClientOpenView(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, Token: func() string { return "xoxb-test" }, HC: srv.Client()}
	view := buildModalView(modalActionAnswer, modalMeta{
		Action: modalActionAnswer, Room: answerRoom, Channel: "C03", Thread: proposalThreadTS, CardTS: "1729.1000",
	})
	if err := c.OpenView(t.Context(), "trig.123", view); err != nil {
		t.Fatalf("OpenView: %v", err)
	}
	if gotAuth != "Bearer xoxb-test" || gotPath != "/views.open" {
		t.Fatalf("auth=%q path=%q", gotAuth, gotPath)
	}
	if gotBody["trigger_id"] != "trig.123" || gotBody["view"] == nil {
		t.Fatalf("body = %+v", gotBody)
	}
}

// D10: co-maintainers (neither Author nor Filer) can invoke @maku commands and card buttons;
// the broker/factory enforces unified GitHub standing (D2).
func TestCoMaintainerThreadActsAndStandingRefusals(t *testing.T) {
	t.Run("co-maintainer mentions draw confirms for stop, retry, queue, approve plan", func(t *testing.T) {
		rig, _ := routerRig(t, IntentsOff, chat.PausePlanReview, "stop", "retry", "steer", "plan")
		for i, phrase := range []string{"stop", "retry", "queue: check timeouts", "approve plan"} {
			rig.threadMention(readerUser, "1729.910"+string(rune('0'+i)), phrase)
		}
		cs := confirms(rig)
		if len(cs) != 4 {
			t.Fatalf("confirms = %d, want 4 (whispers=%+v)", len(cs), rig.slack.whispers())
		}
		for i, wantAct := range []string{actStop, actRetry, actSteer, actPlanApprove} {
			m, ok := cs[i].meta.actPayload()
			if !ok || m.Presser != readerUser || m.Action != wantAct {
				t.Fatalf("confirm[%d] = %+v, want presser=%s action=%s", i, m, readerUser, wantAct)
			}
		}
	})

	t.Run("co-maintainer clicks Stop and Approve plan buttons; broker refusal shown clearly", func(t *testing.T) {
		rig, _ := pauseRig(t, "plan_review", "plan", "stop")
		rig.webhook(pauseEvent("plan_review"))
		card := rig.lastPost()
		btns := pauseButtons(t, card)

		// Co-maintainer clicks Approve plan opener -> gets their own Confirm card.
		pressAct(t, rig, readerUser, card.ts, actionPlanApprove, btns[0].Value, "1729.0601")
		confirm := rig.lastPost()
		id, v := confirmOf(t, confirm)
		if id != chat.ActionPlanApprove || loopValue(t, v).By != readerUser {
			t.Fatalf("confirm = %s %s, want plan:approve for %s", id, v, readerUser)
		}

		// Broker refuses standing -> Confirm closes with refusal, pause card stays open.
		rig.broker.actAnswer = "not_allowed"
		pressConfirm(t, rig, readerUser, confirm, "1729.0602")
		edits := rig.slack.proposalEdits()
		if len(edits) != 1 || edits[0].ts != confirm.ts || edits[0].text != actPlanNotAllowedLine {
			t.Fatalf("edits = %+v, want refusal on confirm only", edits)
		}
	})
}

func TestModalTriggersOpenViewsWithBoundedMetadata(t *testing.T) {
	t.Run("needs_author card carries Answer modal trigger", func(t *testing.T) {
		rig, _ := questionRig(t, "answer", "stop")
		rig.webhook(`{"type":"room.waiting_for_human","room":"` + answerRoom + `","reason":"needs_author"}`)
		card := rig.lastPost()
		blocks := blocksOf(t, card.blocks)
		btns := blocks[len(blocks)-1].buttons(t)
		var answerBtn *slackButton
		for i := range btns {
			if btns[i].ActionID == actionModalAnswer {
				answerBtn = &btns[i]
			}
		}
		if answerBtn == nil || answerBtn.Text.Text != modalAnswerLabel || answerBtn.Value != modalValue(modalActionAnswer, answerRoom) {
			t.Fatalf("needs_author buttons = %+v, want Answer modal trigger", btns)
		}

		// Co-maintainer clicks Answer -> OpenView called with trigger_id and bounded metadata.
		rig.app.SocketInteractive(t.Context(), []byte(pressPayload(t, func(m map[string]any) {
			m["user"] = map[string]any{"id": readerUser}
			m["trigger_id"] = "trig.answer.1"
			m["container"] = map[string]any{"type": "message", "message_ts": card.ts, "thread_ts": proposalThreadTS, "channel_id": "C03"}
			m["message"] = map[string]any{"ts": card.ts, "thread_ts": proposalThreadTS, "blocks": card.blocks}
			m["actions"] = action(actionModalAnswer, answerBtn.Value)
		})))
		views := rig.slack.openedViews()
		if len(views) != 1 || views[0].triggerID != "trig.answer.1" {
			t.Fatalf("openedViews = %+v, want 1 with trig.answer.1", views)
		}
		var mv modalView
		raw, _ := json.Marshal(views[0].view)
		if err := json.Unmarshal(raw, &mv); err != nil {
			t.Fatal(err)
		}
		if mv.Type != "modal" || mv.CallbackID != modalCallbackID(modalActionAnswer) {
			t.Fatalf("modalView = %+v", mv)
		}
		var meta modalMeta
		if err := json.Unmarshal([]byte(mv.PrivateMetadata), &meta); err != nil {
			t.Fatal(err)
		}
		if meta != (modalMeta{Action: modalActionAnswer, Room: answerRoom, Channel: "C03", Thread: proposalThreadTS, CardTS: card.ts}) {
			t.Fatalf("meta = %+v", meta)
		}
	})

	t.Run("plan_review card carries Revise plan modal trigger", func(t *testing.T) {
		rig, _ := pauseRig(t, "plan_review", "plan")
		rig.webhook(pauseEvent("plan_review"))
		card := rig.lastPost()
		btns := pauseButtons(t, card)
		var revBtn *slackButton
		for i := range btns {
			if btns[i].ActionID == actionModalPlanRevise {
				revBtn = &btns[i]
			}
		}
		if revBtn == nil || revBtn.Text.Text != modalPlanReviseLabel || revBtn.Value != modalValue(modalActionPlanRevise, answerRoom) {
			t.Fatalf("plan_review buttons = %+v, want Revise plan modal trigger", btns)
		}
		rig.app.SocketInteractive(t.Context(), []byte(pressPayload(t, func(m map[string]any) {
			m["user"] = map[string]any{"id": readerUser}
			m["trigger_id"] = "trig.revise.1"
			m["container"] = map[string]any{"type": "message", "message_ts": card.ts, "thread_ts": proposalThreadTS, "channel_id": "C03"}
			m["message"] = map[string]any{"ts": card.ts, "thread_ts": proposalThreadTS, "blocks": card.blocks}
			m["actions"] = action(actionModalPlanRevise, revBtn.Value)
		})))
		views := rig.slack.openedViews()
		if len(views) != 1 || views[0].triggerID != "trig.revise.1" {
			t.Fatalf("openedViews = %+v", views)
		}
	})

	t.Run("universal feed task card carries Queue note modal trigger when steer enabled", func(t *testing.T) {
		rig := newAppRig(t, Channel{
			Repositories:  []string{"Smana/ai-native-ref"},
			MaxCostUSD:    2,
			FeedMode:      FeedModeAll,
			IntentActions: []string{"steer"},
		})
		sum := sampleFeedSummary()
		fb := &feedTestBroker{BrokerAPI: rig.broker, task: taskFromSummary(sum, summaryChangeSet())}
		rig.app.Broker = fb
		rig.webhook(`{"type":"room.task_triaged","room":"aaaaaaaa","repo":"Smana/ai-native-ref"}`)
		root := rig.lastPost()
		if len(root.blocks) == 0 {
			t.Fatalf("feed root had no blocks with steer enabled")
		}
		blocks := blocksOf(t, root.blocks)
		btns := blocks[len(blocks)-1].buttons(t)
		if len(btns) != 1 || btns[0].ActionID != actionModalQueue || btns[0].Text.Text != modalQueueLabel || btns[0].Value != modalValue(modalActionQueue, "aaaaaaaa") {
			t.Fatalf("feed root buttons = %+v, want Queue note", btns)
		}

		// Click Queue note on root card -> opens Queue note modal with thread=root.ts.
		rig.app.SocketInteractive(t.Context(), []byte(pressPayload(t, func(m map[string]any) {
			m["user"] = map[string]any{"id": readerUser}
			m["trigger_id"] = "trig.queue.1"
			m["container"] = map[string]any{"type": "message", "message_ts": root.ts, "channel_id": "C03"}
			m["message"] = map[string]any{"ts": root.ts, "blocks": root.blocks}
			m["actions"] = action(actionModalQueue, btns[0].Value)
		})))
		views := rig.slack.openedViews()
		if len(views) != 1 || views[0].triggerID != "trig.queue.1" {
			t.Fatalf("openedViews = %+v", views)
		}
		var mv modalView
		raw, _ := json.Marshal(views[0].view)
		_ = json.Unmarshal(raw, &mv)
		var meta modalMeta
		_ = json.Unmarshal([]byte(mv.PrivateMetadata), &meta)
		if meta.Action != modalActionQueue || meta.Room != "aaaaaaaa" || meta.Thread != root.ts || meta.CardTS != root.ts {
			t.Fatalf("queue meta = %+v", meta)
		}

		// When task ends, feed root update clears the Queue note button.
		sum.Status.Phase = "Done"
		sum.Status.State = summary.StateDone
		fb.task = taskFromSummary(sum, summaryChangeSet())
		rig.webhook(`{"type":"room.ended","room":"aaaaaaaa","repo":"Smana/ai-native-ref","state":"done"}`)
		updates := rig.slack.updatesMade()
		if len(updates) == 0 || strings.Contains(string(updates[len(updates)-1].blocks), actionModalQueue) {
			t.Fatalf("ended root update kept Queue note button: %+v", updates)
		}
	})
}

func TestModalSubmissionsSocketAndEvents(t *testing.T) {
	t.Run("socket mode dispatches answer, plan_revise, queue and updates pause cards", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			action      string
			actAnswer   string
			wantLine    string
			closesCard  bool
			checkBroker func(t *testing.T, rig *appRig)
		}{
			{
				name: "answer", action: modalActionAnswer, actAnswer: "answered_restarted",
				wantLine: actAnsweredRestartedLine, closesCard: true,
				checkBroker: func(t *testing.T, rig *appRig) {
					calls := rig.broker.answeredCalls()
					if len(calls) != 1 || calls[0].Action != chat.ActionConfirmAnswer || calls[0].Room != answerRoom ||
						calls[0].Text != "use postgres 17" || calls[0].User != readerUser {
						t.Fatalf("answeredCalls = %+v", calls)
					}
				},
			},
			{
				name: "plan_revise", action: modalActionPlanRevise, actAnswer: "plan_revised",
				wantLine: actPlanRevisedLine, closesCard: true,
				checkBroker: func(t *testing.T, rig *appRig) {
					calls := rig.broker.loopCalls(&rig.broker.plans)
					if len(calls) != 1 || calls[0].Action != chat.ActionPlanRevise || calls[0].Room != answerRoom ||
						calls[0].Text != "use postgres 17" || calls[0].User != readerUser {
						t.Fatalf("plans = %+v", calls)
					}
				},
			},
			{
				name: "queue", action: modalActionQueue, actAnswer: "queued",
				wantLine: actQueuedLine, closesCard: false,
				checkBroker: func(t *testing.T, rig *appRig) {
					calls := rig.broker.loopCalls(&rig.broker.steers)
					if len(calls) != 1 || calls[0].Action != chat.ActionConfirmSteer || calls[0].Room != answerRoom ||
						calls[0].Text != "use postgres 17" || calls[0].User != readerUser {
						t.Fatalf("steers = %+v", calls)
					}
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rig, _ := actsRig(t, "answer", "plan", "steer")
				cardTS := "1729.4000"
				rig.slack.seed(Message{TS: cardTS, ThreadTS: proposalThreadTS, User: "U0BOT", Text: "pause card"})
				rig.broker.actAnswer = tc.actAnswer
				metaJSON, _ := json.Marshal(modalMeta{
					Action: tc.action, Room: answerRoom, Channel: "C03", Thread: proposalThreadTS, CardTS: cardTS,
				})
				payload := modalSubmissionPayload(t, func(m map[string]any) {
					v := m["view"].(map[string]any)
					v["callback_id"] = modalCallbackID(tc.action)
					v["private_metadata"] = string(metaJSON)
				})
				rig.app.SocketInteractive(t.Context(), []byte(payload))

				tc.checkBroker(t, rig)
				edits := rig.slack.proposalEdits()
				if tc.closesCard {
					if len(edits) != 1 || edits[0].ts != cardTS || edits[0].text != tc.wantLine || string(edits[0].blocks) != "[]" {
						t.Fatalf("edits = %+v, want card %s closed with %q", edits, cardTS, tc.wantLine)
					}
				} else if len(edits) != 0 {
					t.Fatalf("queue submission should not overwrite task card, got edits %+v", edits)
				}
				w := rig.slack.whispers()
				if len(w) != 1 || w[0].user != readerUser || w[0].thread != proposalThreadTS || w[0].text != tc.wantLine {
					t.Fatalf("whispers = %+v, want ephemeral %q", w, tc.wantLine)
				}
				if got := rig.metrics.counted("modal"); got[tc.action+"/ok"] != 1 {
					t.Fatalf("modal metrics = %v, want %s/ok=1", got, tc.action)
				}
			})
		}
	})

	t.Run("events API handles view_submission with raw proof and inline validation errors", func(t *testing.T) {
		rig, _ := actsRig(t, "answer", "plan", "steer")
		eventsTransport(rig, newFakeVerify(t))
		cardTS := "1729.4000"
		rig.slack.seed(Message{TS: cardTS, ThreadTS: proposalThreadTS, User: "U0BOT", Text: "pause card"})
		rig.broker.actAnswer = "answered_restarted"

		// 1. Empty input returns HTTP 200 with Slack inline validation error JSON and zero broker calls.
		emptyPayload := modalSubmissionPayload(t, func(m map[string]any) {
			m["view"].(map[string]any)["state"] = map[string]any{
				"values": map[string]any{
					modalInputBlockID: map[string]any{
						modalInputActionID: map[string]any{"type": "plain_text_input", "value": "   "},
					},
				},
			}
		})
		rec := rig.postInteractionRecorder(formBody(emptyPayload), formCT, rig.now.Unix(), true)
		if rec.Code != http.StatusOK {
			t.Fatalf("empty modal status = %d, want 200", rec.Code)
		}
		var errResp struct {
			ResponseAction string            `json:"response_action"`
			Errors         map[string]string `json:"errors"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("inline error body %q: %v", rec.Body.String(), err)
		}
		if errResp.ResponseAction != "errors" || errResp.Errors[modalInputBlockID] == "" {
			t.Fatalf("inline error resp = %+v", errResp)
		}
		if len(rig.broker.answeredCalls()) != 0 {
			t.Fatalf("empty modal called broker: %+v", rig.broker.answeredCalls())
		}
		if got := rig.metrics.counted("modal"); got["answer/refused"] != 1 {
			t.Fatalf("modal metrics = %v, want answer/refused=1", got)
		}

		// 2. Over-limit input returns inline error too.
		longMeta, _ := json.Marshal(modalMeta{
			Action: modalActionPlanRevise, Room: answerRoom, Channel: "C03", Thread: proposalThreadTS, CardTS: cardTS,
		})
		longPayload := modalSubmissionPayload(t, func(m map[string]any) {
			v := m["view"].(map[string]any)
			v["callback_id"] = modalCallbackID(modalActionPlanRevise)
			v["private_metadata"] = string(longMeta)
			v["state"] = map[string]any{
				"values": map[string]any{
					modalInputBlockID: map[string]any{
						modalInputActionID: map[string]any{"type": "plain_text_input", "value": strings.Repeat("a", intent.MaxPlanNote+10)},
					},
				},
			}
		})
		recLong := rig.postInteractionRecorder(formBody(longPayload), formCT, rig.now.Unix(), true)
		if recLong.Code != http.StatusOK || !strings.Contains(recLong.Body.String(), `"response_action":"errors"`) {
			t.Fatalf("over-limit response = %d %s", recLong.Code, recLong.Body.String())
		}

		// 3. Valid Events API submission carries raw proof to broker and updates card + posts ephemeral.
		validPayload := modalSubmissionPayload(t, func(m map[string]any) {
			metaJSON, _ := json.Marshal(modalMeta{
				Action: modalActionAnswer, Room: answerRoom, Channel: "C03", Thread: proposalThreadTS, CardTS: cardTS,
			})
			m["view"].(map[string]any)["private_metadata"] = string(metaJSON)
		})
		recOK := rig.postInteractionRecorder(formBody(validPayload), formCT, rig.now.Unix(), true)
		if recOK.Code != http.StatusOK || recOK.Body.Len() != 0 {
			t.Fatalf("valid modal response = %d %q, want 200 empty", recOK.Code, recOK.Body.String())
		}
		calls := rig.broker.answeredCalls()
		if len(calls) != 1 || calls[0].Proof == nil || calls[0].User != "" || calls[0].Text != "use postgres 17" {
			t.Fatalf("events modal broker calls = %+v", calls)
		}
		if got := rig.metrics.counted("modal"); got["answer/ok"] != 1 {
			t.Fatalf("modal metrics = %v, want answer/ok=1", got)
		}
	})

	t.Run("broker standing refusal posts ephemeral refusal and keeps pause card open", func(t *testing.T) {
		rig, _ := actsRig(t, "plan")
		cardTS := "1729.4000"
		rig.slack.seed(Message{TS: cardTS, ThreadTS: proposalThreadTS, User: "U0BOT", Text: "plan card"})
		rig.broker.actAnswer = "not_allowed"
		metaJSON, _ := json.Marshal(modalMeta{
			Action: modalActionPlanRevise, Room: answerRoom, Channel: "C03", Thread: proposalThreadTS, CardTS: cardTS,
		})
		payload := modalSubmissionPayload(t, func(m map[string]any) {
			v := m["view"].(map[string]any)
			v["callback_id"] = modalCallbackID(modalActionPlanRevise)
			v["private_metadata"] = string(metaJSON)
		})
		rig.app.SocketInteractive(t.Context(), []byte(payload))
		if len(rig.slack.proposalEdits()) != 0 {
			t.Fatalf("standing refusal must not close pause card: %+v", rig.slack.proposalEdits())
		}
		w := rig.slack.whispers()
		if len(w) != 1 || w[0].user != readerUser || w[0].text != actPlanNotAllowedLine {
			t.Fatalf("whispers = %+v, want %q", w, actPlanNotAllowedLine)
		}
		if got := rig.metrics.counted("modal"); got["plan_revise/refused"] != 1 {
			t.Fatalf("modal metrics = %v, want plan_revise/refused=1", got)
		}
	})

	t.Run("invalid metadata or wrong workspace ignored safely", func(t *testing.T) {
		rig, _ := actsRig(t, "answer", "plan", "steer")
		for _, mutate := range []func(map[string]any){
			func(m map[string]any) { m["team"] = map[string]any{"id": "T09OTHER"} },
			func(m map[string]any) {
				m["view"].(map[string]any)["private_metadata"] = `{"action":"answer","room":"bad","channel":"C03","thread":"1729.0001"}`
			},
			func(m map[string]any) {
				m["view"].(map[string]any)["private_metadata"] = `{"action":"answer","room":"aaaaaaaa","channel":"C99","thread":"1729.0001"}`
			},
			func(m map[string]any) { m["view"].(map[string]any)["callback_id"] = "maku_modal_queue" },
			func(m map[string]any) {
				m["view"].(map[string]any)["private_metadata"] = `{"action":"answer","room":"aaaaaaaa","channel":"C03","thread":"1729.0001","extra":"bad"}`
			},
		} {
			rig.app.SocketInteractive(t.Context(), []byte(modalSubmissionPayload(t, mutate)))
		}
		if len(rig.broker.answeredCalls()) != 0 || len(rig.broker.loopCalls(&rig.broker.plans)) != 0 || len(rig.broker.loopCalls(&rig.broker.steers)) != 0 {
			t.Fatal("malformed modal submission reached broker")
		}
	})
}

// D12: under transport: socket (default), forge.push cards render read-only with an Open in Maku
// link and zero decide buttons, and @maku steer now replies with an ephemeral composer link.
func TestSocketModeFailClosedBoundary(t *testing.T) {
	t.Run("forge.push renders read-only with Open in Maku and refuses clicks locally", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2, Approvals: true})
		rig.app.Transport = chat.TransportSocket
		rig.app.AllowUnsignedDecisions = false
		rig.threads.put(cardRoom, Thread{Channel: "C03", TS: "1729.0001", Repository: "Smana/ai-native-ref"})

		e := webhook.Event{
			Type:       "room.waiting_for_human",
			Room:       cardRoom,
			Repo:       "Smana/ai-native-ref",
			ApprovalID: cardApprovalID,
			Class:      "forge.push",
			Branch:     cardBranch,
			ExpiresAt:  "2026-11-16T12:00:00Z",
		}
		raw, _ := json.Marshal(e)
		rig.webhook(string(raw))

		card := rig.lastPost()
		blocks := string(card.blocks)
		for _, banned := range []string{`"actions"`, `"button"`, chat.ActionDecideApprove, chat.ActionDecideDeny} {
			if strings.Contains(blocks, banned) {
				t.Fatalf("socket mode forge.push card carried %q:\n%s", banned, blocks)
			}
		}
		if !strings.Contains(blocks, "Open in Maku") || !strings.Contains(blocks, "https://rooms.example/r/"+cardRoom) {
			t.Fatalf("socket mode forge.push card missing Open in Maku link:\n%s", blocks)
		}

		// Even if an injected decide click arrives on Socket Mode with AllowUnsignedDecisions=false,
		// it is refused locally and never calls Broker.Decide.
		rig.app.SocketInteractive(t.Context(), []byte(pressPayload(t, nil)))
		if len(rig.broker.decisions) != 0 {
			t.Fatalf("socket mode decide reached broker with AllowUnsignedDecisions=false: %+v", rig.broker.decisions)
		}
	})

	t.Run("@maku steer now replies ephemerally with room composer link", func(t *testing.T) {
		for _, phrase := range []string{"steer now check the timeout", "steer now: check the timeout", "steer now"} {
			t.Run(phrase, func(t *testing.T) {
				rig, _ := routerRig(t, IntentsOff, "", "steer")
				rig.app.Transport = chat.TransportSocket
				rig.threadMention(readerUser, "1729.9001", phrase)

				if len(confirms(rig)) != 0 || len(rig.broker.loopCalls(&rig.broker.steers)) != 0 {
					t.Fatalf("steer now opened confirm or called steer: confirms=%d steers=%d",
						len(confirms(rig)), len(rig.broker.loopCalls(&rig.broker.steers)))
				}
				w := rig.slack.whispers()
				if len(w) != 1 || w[0].user != readerUser || w[0].thread != proposalThreadTS ||
					!strings.Contains(w[0].text, "https://rooms.example/r/"+answerRoom) {
					t.Fatalf("whispers = %+v, want ephemeral room composer link", w)
				}
			})
		}
	})

	t.Run("openModal fails closed when Slack.Message errors", func(t *testing.T) {
		rig, _ := questionRig(t, "answer")
		rig.webhook(`{"type":"room.waiting_for_human","room":"` + answerRoom + `","reason":"needs_author"}`)
		card := rig.lastPost()
		rig.slack.msgErr = errors.New("slackapp: slack: channel_not_found")

		rig.app.SocketInteractive(t.Context(), []byte(pressPayload(t, func(m map[string]any) {
			m["user"] = map[string]any{"id": readerUser}
			m["trigger_id"] = "trig.msg.err"
			m["container"] = map[string]any{"type": "message", "message_ts": card.ts, "thread_ts": proposalThreadTS, "channel_id": "C03"}
			m["message"] = map[string]any{"ts": card.ts, "thread_ts": proposalThreadTS, "blocks": card.blocks}
			m["actions"] = action(actionModalAnswer, modalValue(modalActionAnswer, answerRoom))
		})))

		if views := rig.slack.openedViews(); len(views) != 0 {
			t.Fatalf("OpenView called despite Slack.Message error: %+v", views)
		}
		w := rig.slack.whispers()
		if len(w) != 1 || w[0].text != actUnreadableLine {
			t.Fatalf("whispers = %+v, want actUnreadableLine", w)
		}
		if got := rig.metrics.count("interactions", "error"); got != 1 {
			t.Fatalf("interactions error count = %d, want 1", got)
		}
	})

	t.Run("modal submission with empty view id and hash falls back to random nonce", func(t *testing.T) {
		rig, _ := questionRig(t, "steer")
		rig.app.Transport = chat.TransportSocket
		meta, _ := json.Marshal(modalMeta{Action: modalActionQueue, Room: answerRoom, Channel: "C03", Thread: proposalThreadTS})
		payload := modalSubmissionPayload(t, func(m map[string]any) {
			v := m["view"].(map[string]any)
			v["id"] = ""
			v["hash"] = ""
			v["callback_id"] = modalCallbackID(modalActionQueue)
			v["private_metadata"] = string(meta)
		})
		rig.app.SocketInteractive(t.Context(), []byte(payload))
		calls := rig.broker.loopCalls(&rig.broker.steers)
		if len(calls) != 1 {
			t.Fatalf("steers = %+v, want 1", calls)
		}
		var val struct {
			Nonce string `json:"n"`
		}
		if err := json.Unmarshal([]byte(calls[0].Value), &val); err != nil {
			t.Fatal(err)
		}
		if val.Nonce == "" || val.Nonce == ":" {
			t.Fatalf("nonce = %q, want generated non-empty fallback nonce", val.Nonce)
		}
	})
}

func (r *appRig) postInteractionRecorder(body, contentType string, ts int64, signed bool) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/slack/events", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	if signed {
		tstr := strconv.FormatInt(ts, 10)
		req.Header.Set("X-Slack-Request-Timestamp", tstr)
		req.Header.Set("X-Slack-Signature", slackSign(rigSecret, tstr, body))
	}
	w := httptest.NewRecorder()
	r.app.door().ServeHTTP(w, req)
	return w
}
