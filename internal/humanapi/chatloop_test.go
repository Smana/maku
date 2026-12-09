// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

// loopIssue is the issue the rig's task works on: the fixed plan and split lines name it.
const loopIssue = 42

// loopCall is one request the loop's fake factory received: its path and its decoded body.
type loopCall struct {
	path string
	body map[string]any
}

// loopFactory is the factory's task-act API as the loop routes reach it: it records every call and
// answers each through answer (200 and {"result":"<path's default>"} when nil).
type loopFactory struct {
	mu     sync.Mutex
	calls  []loopCall
	answer func(path string, body map[string]any) (int, string)
}

func newLoopFactory(t *testing.T) (*loopFactory, runrequest.Factory) {
	t.Helper()
	f := &loopFactory{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.calls = append(f.calls, loopCall{path: r.URL.Path, body: body})
		answer := f.answer
		f.mu.Unlock()
		status, raw := http.StatusOK, ""
		if answer != nil {
			status, raw = answer(r.URL.Path, body)
		}
		if status == 0 { // hold the call until the caller gives up on it
			<-r.Context().Done()
			return
		}
		if raw == "" {
			raw = loopDefault(r.URL.Path, body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(raw))
	}))
	t.Cleanup(ts.Close)
	return f, runrequest.Factory{URL: ts.URL, HC: ts.Client()}
}

// loopDefault is the factory's ok answer for path and body.
func loopDefault(path string, body map[string]any) string {
	switch {
	case strings.HasSuffix(path, "/plans"):
		return map[any]string{"approve": `{"result":"plan_approved"}`, "revise": `{"result":"plan_revised"}`,
			"split": `{"result":"plan_split"}`}[body["decision"]]
	case strings.HasSuffix(path, "/splits"):
		return map[any]string{"accept": `{"result":"split_accepted"}`, "decline": `{"result":"split_declined"}`}[body["decision"]]
	case strings.HasSuffix(path, "/amends") && body["check"] == true:
		return `{"result":"amend_allowed"}`
	case strings.HasSuffix(path, "/amends"):
		return `{"result":"amended","mirror":"posted"}`
	}
	return `{"result":"stopped"}`
}

func (f *loopFactory) recorded() []loopCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *loopFactory) answering(a func(path string, body map[string]any) (int, string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer = a
}

// dedupLog is the act log with the store's idempotency: a draft whose (origin client, origin seq)
// was stored before answers the stored event and writes nothing, as Append and Enqueue do.
type dedupLog struct{ *actLog }

func (l dedupLog) Append(ctx context.Context, d envelope.Draft) (envelope.Event, bool, error) {
	if ev, ok, _ := l.Stored(ctx, d); ok {
		return ev, true, nil
	}
	return l.actLog.Append(ctx, d)
}

func (l dedupLog) Enqueue(ctx context.Context, d envelope.Draft, author, text string) (envelope.Event, error) {
	if ev, ok, _ := l.Stored(ctx, d); ok {
		return ev, nil
	}
	return l.actLog.Enqueue(ctx, d, author, text)
}

// loopEnv is one broker serving the loop routes: the factory behind them, the act log steers and
// amendments are written to, and the decide store a four-eyes check reads.
type loopEnv struct {
	env
	factory *loopFactory
	acts    *actLog
	decides *memDecides
}

// loopLinks links U02 to the room's owner (who writes Smana/a) and U07 to dana, a watcher.
var loopLinks = chatLinkTable{"slack/" + slackTeam + "/U02": "own", "slack/" + slackTeam + "/U07": "dana"}

// newLoop serves the four loop routes over transport, the task at phase and reason on issue
// loopIssue, with each option after the rig's.
func newLoop(t *testing.T, transport, phase, reason string, more ...option) loopEnv {
	t.Helper()
	factory, tasks := newLoopFactory(t)
	acts := &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory"}}
	decides := slackDecideStore(slackLinks(), slackApprovals(), &[]decided{})
	rig := newChatRig(t, transport, false)
	opts := []option{withSponsored(sponsoredP), chatActsOn(t, rig, loopLinks, tasks, nil),
		func(s *Server, h *fanout.Hub, v *hubView) {
			slackDecideRig(t, decides)(s, h, v)
			s.ChatDecide, s.SlackDecide = s.SlackDecide, nil
			s.Actor.Log = dedupLog{acts}
			if phase != "" {
				v.evs = append(v.evs, needsFacts(roomID, 11, envelope.TaskFacts{Phase: phase, Reason: reason,
					Issue: &envelope.IssueFact{Number: loopIssue}}))
			}
		}}
	return loopEnv{env: setup(t, append(opts, more...)...), factory: factory, acts: acts, decides: decides}
}

// loopValue is a Confirm's signed value for U02 in roomID, binding text when it is set.
func loopValue(t *testing.T, text string) string {
	t.Helper()
	v := map[string]string{"room": roomID, "by": "U02"}
	if text != "" {
		v["th"] = TextHash(text)
	}
	return mustJSON(t, v)
}

// lineClick is a signed click by U02 on actionID whose card shows line in its maku_text block.
func lineClick(t *testing.T, actionID, line string) ChatActionRequest {
	t.Helper()
	return shownClick(t, "U02", actionID, loopValue(t, ""), roomID, "", &line)
}

// socketCard is socketClick on a Confirm card whose value carries nonce, as the adapter writes one
// per card.
func socketCard(t *testing.T, user, actionID, text, nonce string) ChatActionRequest {
	t.Helper()
	r := socketClick(user, actionID, text)
	r.Value = mustJSON(t, map[string]string{"room": roomID, "by": user, "n": nonce})
	return r
}

// socketClick is a Socket Mode click by user on actionID in roomID carrying text.
func socketClick(user, actionID, text string) ChatActionRequest {
	return ChatActionRequest{Provider: "slack", Transport: config.ChatTransportSocket, Room: roomID, Action: actionID,
		Workspace: slackTeam, User: user, Channel: dmChannel, Thread: "1764419000.000100", Text: text}
}

// loopPost posts req to path and returns the status, the result and the mirror the answer carries.
func loopPost(t *testing.T, e env, path string, req ChatActionRequest) (int, string, string) {
	t.Helper()
	status, raw := postAct(t, e, path, bearer("slack-app"), mustJSON(t, req))
	var out struct {
		Result string `json:"result"`
		Mirror string `json:"mirror"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("%s answered %d %q", path, status, raw)
	}
	return status, out.Result, out.Mirror
}

func TestChatPlan_ForwardsApproveReviseSplit(t *testing.T) {
	who := "chat:slack:" + slackTeam + "/U02"
	t.Run("approve and split bind the fixed line the broker derives", func(t *testing.T) {
		e := newLoop(t, config.ChatTransportEvents, "AwaitingHuman", "plan_review")
		// A card that showed another issue, or no line at all, decides nothing.
		if got, res, _ := loopPost(t, e.env, chatPlanPath, lineClick(t, "plan:approve", intent.PauseLine("plan:approve", 7))); got != http.StatusBadRequest || res != chatTextHashMismatch {
			t.Fatalf("another issue's line: %d %s", got, res)
		}
		noLine := shownClick(t, "U02", "plan:approve", mustJSON(t, map[string]string{"room": roomID, "by": "U02", "n": "1"}), roomID, "", nil)
		if got, res, _ := loopPost(t, e.env, chatPlanPath, noLine); got != http.StatusBadRequest || res != chatTextHashMismatch {
			t.Fatalf("no line: %d %s", got, res)
		}
		if got, res, _ := loopPost(t, e.env, chatPlanPath, lineClick(t, "plan:approve", intent.PauseLine("plan:approve", loopIssue))); got != http.StatusOK || res != "plan_approved" {
			t.Fatalf("approve: %d %s", got, res)
		}
		if got, res, _ := loopPost(t, e.env, chatPlanPath, lineClick(t, "plan:split", intent.PauseLine("plan:split", loopIssue))); got != http.StatusOK || res != "plan_split" {
			t.Fatalf("split: %d %s", got, res)
		}
		calls := e.factory.recorded()
		if len(calls) != 2 || calls[0].path != "/v1/tasks/"+roomID+"/plans" || calls[0].body["decision"] != "approve" ||
			calls[0].body["proof"] != "signed" || calls[0].body["onBehalfOf"] != who || calls[0].body["note"] != nil ||
			calls[1].body["decision"] != "split" {
			t.Fatalf("factory calls = %+v", calls)
		}
	})

	t.Run("revise binds its note, one line and secret-free", func(t *testing.T) {
		e := newLoop(t, config.ChatTransportEvents, "AwaitingHuman", "plan_review")
		note := "keep the cache untouched"
		if got, res, _ := loopPost(t, e.env, chatPlanPath, shownClick(t, "U02", "plan:revise", loopValue(t, note), roomID, note, &note)); got != http.StatusOK || res != "plan_revised" {
			t.Fatalf("revise: %d %s", got, res)
		}
		// A note the card showed but that is not its one-line form, or over the cap, is not sent.
		multi := "keep the cache\nuntouched"
		if got, res, _ := loopPost(t, e.env, chatPlanPath, signedClick(t, "U02", "plan:revise", loopValue(t, multi), roomID, multi)); got != http.StatusBadRequest || res != slackBadRequest {
			t.Fatalf("multi-line note: %d %s", got, res)
		}
		long := strings.Repeat("a", intent.MaxPlanNote+1)
		if got, res, _ := loopPost(t, e.env, chatPlanPath, signedClick(t, "U02", "plan:revise", loopValue(t, long), roomID, long)); got != http.StatusBadRequest || res != slackBadRequest {
			t.Fatalf("long note: %d %s", got, res)
		}
		secret := "use the SECRET token"
		if got, res, _ := loopPost(t, e.env, chatPlanPath, signedClick(t, "U02", "plan:revise", loopValue(t, secret), roomID, secret)); got != http.StatusBadRequest || res != chatSecretDetected {
			t.Fatalf("secret note: %d %s", got, res)
		}
		// A note whose card showed another text: the binding refuses it.
		lie := "something else"
		if got, res, _ := loopPost(t, e.env, chatPlanPath, shownClick(t, "U02", "plan:revise", loopValue(t, note+" "), roomID, note, &lie)); got != http.StatusBadRequest || res != "text_hash_mismatch" {
			t.Fatalf("another text: %d %s", got, res)
		}
		calls := e.factory.recorded()
		if len(calls) != 1 || calls[0].body["decision"] != "revise" || calls[0].body["note"] != note {
			t.Fatalf("factory calls = %+v", calls)
		}
	})

	t.Run("approve carries no text", func(t *testing.T) {
		e := newLoop(t, config.ChatTransportSocket, "AwaitingHuman", "plan_review")
		if got, res, _ := loopPost(t, e.env, chatPlanPath, socketClick("U02", "plan:approve", "and also this")); got != http.StatusBadRequest || res != slackBadRequest {
			t.Fatalf("approve with text: %d %s", got, res)
		}
		if got, res, _ := loopPost(t, e.env, chatPlanPath, socketClick("U02", "plan:approve", "")); got != http.StatusOK || res != "plan_approved" {
			t.Fatalf("socket approve: %d %s", got, res)
		}
		if calls := e.factory.recorded(); len(calls) != 1 || calls[0].body["proof"] != "unsigned" {
			t.Fatalf("factory calls = %+v", calls)
		}
	})
}

func TestChatSplit_ForwardsAcceptDecline(t *testing.T) {
	e := newLoop(t, config.ChatTransportEvents, "Escalated", "split_proposed")
	if got, res, _ := loopPost(t, e.env, chatSplitPath, lineClick(t, "split:accept", intent.PauseLine("split:decline", loopIssue))); got != http.StatusBadRequest || res != chatTextHashMismatch {
		t.Fatalf("a card showing the other decision: %d %s", got, res)
	}
	if got, res, _ := loopPost(t, e.env, chatSplitPath, lineClick(t, "split:accept", intent.PauseLine("split:accept", loopIssue))); got != http.StatusOK || res != "split_accepted" {
		t.Fatalf("accept: %d %s", got, res)
	}
	if got, res, _ := loopPost(t, e.env, chatSplitPath, lineClick(t, "split:decline", intent.PauseLine("split:decline", loopIssue))); got != http.StatusOK || res != "split_declined" {
		t.Fatalf("decline: %d %s", got, res)
	}
	// A plan button is never a split.
	if got, res, _ := loopPost(t, e.env, chatSplitPath, lineClick(t, "plan:split", intent.PauseLine("plan:split", loopIssue))); got != http.StatusForbidden || res != "action_mismatch" {
		t.Fatalf("plan:split on splits: %d %s", got, res)
	}
	calls := e.factory.recorded()
	if len(calls) != 2 || calls[0].path != "/v1/tasks/"+roomID+"/splits" || calls[0].body["decision"] != "accept" ||
		calls[1].body["decision"] != "decline" || calls[1].body["proof"] != "signed" {
		t.Fatalf("factory calls = %+v", calls)
	}
}

// SI8 and SI17: a steer is a queued message for the next run, written by the person, never a live
// turn; the run whose brief consumes it has the steerer among its prompters, so four-eyes keeps them
// from approving that run's push.
func TestChatSteer_AppendsQueuedMessageAndTriggersFourEyes(t *testing.T) {
	e := newLoop(t, config.ChatTransportEvents, "Implementing", "")
	text := "also cover the CLI flags"
	if got, res, _ := loopPost(t, e.env, chatSteerPath, signedClick(t, "U02", "confirm:steer", loopValue(t, text), roomID, text)); got != http.StatusOK || res != chatQueued {
		t.Fatalf("steer: %d %s", got, res)
	}
	e.acts.mu.Lock()
	drafts, queue := slices.Clone(e.acts.drafts), slices.Clone(e.acts.queue)
	e.acts.mu.Unlock()
	if len(drafts) != 1 || len(queue) != 1 {
		t.Fatalf("drafts %d, queue %d", len(drafts), len(queue))
	}
	var p envelope.MessagePayload
	if err := json.Unmarshal(drafts[0].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if d := drafts[0]; d.Type != envelope.Message || d.Actor != (envelope.Actor{Kind: envelope.ActorHuman, ID: "human:own"}) ||
		p.Kind != envelope.KindChat || p.Delivery != envelope.DeliveryQueued || len(p.To) != 0 || p.Text != text ||
		p.Proof != envelope.ProofSigned {
		t.Fatalf("draft = %+v, payload %+v", d, p)
	}
	if q := queue[0]; q.Author != "human:own" || q.Text != text {
		t.Fatalf("queue row = %+v", q)
	}
	if n := len(e.factory.recorded()); n != 0 {
		t.Fatalf("a steer reached the factory: %d calls", n)
	}

	// Refusals write nothing: a secret, a text over the cap, a watcher who may not queue.
	secret := "token SECRET here"
	if got, res, _ := loopPost(t, e.env, chatSteerPath, signedClick(t, "U02", "confirm:steer", loopValue(t, secret), roomID, secret)); got != http.StatusBadRequest || res != chatSecretDetected {
		t.Fatalf("secret: %d %s", got, res)
	}
	long := strings.Repeat("x", intent.MaxSteerText+1)
	if got, res, _ := loopPost(t, e.env, chatSteerPath, signedClick(t, "U02", "confirm:steer", loopValue(t, long), roomID, long)); got != http.StatusBadRequest || res != slackBadRequest {
		t.Fatalf("long: %d %s", got, res)
	}
	dana := mustJSON(t, map[string]string{"room": roomID, "by": "U07", "th": TextHash(text)})
	if got, res, _ := loopPost(t, e.env, chatSteerPath, signedClick(t, "U07", "confirm:steer", dana, roomID, text)); got != http.StatusOK || res != slackNotPermitted {
		t.Fatalf("a watcher's steer: %d %s", got, res)
	}
	e.acts.mu.Lock()
	n := len(e.acts.drafts)
	e.acts.mu.Unlock()
	if n != 1 {
		t.Fatalf("refusals wrote %d drafts", n-1)
	}

	// The run whose brief consumed the note is prompted by its author. What is faked here is the
	// store: store.Prompters reads the queue row's author for the consuming run (TestPrompters pins
	// that on Postgres), so the approval row is given that author by hand. What this proves is the
	// rest: the author the route wrote is the human:<sub> four-eyes compares, and the steerer's own
	// approval of that run is refused.
	e.decides.mu.Lock()
	row := e.decides.rows[ap1]
	row.Prompters = []string{queue[0].Author}
	e.decides.rows[ap1] = row
	e.decides.mu.Unlock()
	line := intent.DecideLine("Smana/a", slackBranch, "")
	click := shownClick(t, "U02", "decide:approve", mustJSON(t, map[string]string{"room": roomID, "approval": ap1, "branch": slackBranch}), roomID, "", &line)
	click.Approval, click.Branch = ap1, slackBranch
	if got, res, _ := loopPost(t, e.env, chatDecidePath, click); got != http.StatusOK || res != slackFourEyes {
		t.Fatalf("the steerer approving the run they prompted: %d %s", got, res)
	}
}

// D8: queued notes stay editable and withdrawable from Slack, with ref bound in the signed button value.
func TestChatSteer_EditAndWithdraw(t *testing.T) {
	e := newLoop(t, config.ChatTransportEvents, "Implementing", "")
	// Queue a note first.
	orig := "typo note"
	req := signedClick(t, "U02", "confirm:steer", loopValue(t, orig), roomID, orig)
	if got, res, _ := loopPost(t, e.env, chatSteerPath, req); got != http.StatusOK || res != chatQueued {
		t.Fatalf("steer: %d %s", got, res)
	}
	e.acts.mu.Lock()
	ref := e.acts.queue[0].Ref
	e.acts.mu.Unlock()

	// Wrong ref in request vs signed button value is target_mismatch.
	edited := "fixed note"
	editVal := mustJSON(t, map[string]any{"room": roomID, "by": "U02", "ref": ref, "th": TextHash(edited), "n": "e1"})
	badEdit := signedClick(t, "U02", "confirm:steer_edit", editVal, roomID, edited)
	badEdit.Ref = ref + 99
	if got, res, _ := loopPost(t, e.env, chatSteerPath, badEdit); got != http.StatusForbidden || res != chatTargetMismatch {
		t.Fatalf("mismatched ref on edit: %d %s", got, res)
	}

	// Author edits with matching ref.
	editVal2 := mustJSON(t, map[string]any{"room": roomID, "by": "U02", "ref": ref, "th": TextHash(edited), "n": "e2"})
	goodEdit := signedClick(t, "U02", "confirm:steer_edit", editVal2, roomID, edited)
	goodEdit.Ref = ref
	if got, res, _ := loopPost(t, e.env, chatSteerPath, goodEdit); got != http.StatusOK || res != chatEdited {
		t.Fatalf("edit: %d %s", got, res)
	}
	q, _ := e.acts.Queue(t.Context(), roomID)
	if len(q) != 1 || q[0].Text != edited {
		t.Fatalf("queue after edit = %+v", q)
	}
	newRef := q[0].Ref

	// Mismatched ref on withdraw is target_mismatch.
	wdVal := mustJSON(t, map[string]any{"room": roomID, "by": "U02", "ref": newRef, "n": "w1"})
	badWd := signedClick(t, "U02", "confirm:steer_withdraw", wdVal, roomID, "")
	badWd.Ref = newRef + 1
	if got, res, _ := loopPost(t, e.env, chatSteerPath, badWd); got != http.StatusForbidden || res != chatTargetMismatch {
		t.Fatalf("mismatched ref on withdraw: %d %s", got, res)
	}

	// Withdraw with matching ref succeeds.
	wdVal2 := mustJSON(t, map[string]any{"room": roomID, "by": "U02", "ref": newRef, "n": "w2"})
	goodWd := signedClick(t, "U02", "confirm:steer_withdraw", wdVal2, roomID, "")
	goodWd.Ref = newRef
	if got, res, _ := loopPost(t, e.env, chatSteerPath, goodWd); got != http.StatusOK || res != chatWithdrawn {
		t.Fatalf("withdraw: %d %s", got, res)
	}

	// Withdrawing again answers not_queued.
	wdVal3 := mustJSON(t, map[string]any{"room": roomID, "by": "U02", "ref": newRef, "n": "w3"})
	againWd := signedClick(t, "U02", "confirm:steer_withdraw", wdVal3, roomID, "")
	againWd.Ref = newRef
	if got, res, _ := loopPost(t, e.env, chatSteerPath, againWd); got != http.StatusOK || res != chatNotQueued {
		t.Fatalf("withdraw twice: %d %s", got, res)
	}
}

// SI9 and R5: an amendment is authorised by the factory, appended as the person's task_amended
// message (the commit point), then mirrored onto the issue with the event's seq. A mirror that
// does not post leaves the amendment standing and answers amended with what became of it.
func TestChatAmend_AppendsKindTaskAmendedAndMirrorsIssue(t *testing.T) {
	text := "also cover the CLI flags"
	amendClick := func(t *testing.T, n string) ChatActionRequest {
		v := mustJSON(t, map[string]string{"room": roomID, "by": "U02", "th": TextHash(text), "n": n})
		return signedClick(t, "U02", "confirm:amend", v, roomID, text)
	}
	t.Run("check, append, mirror", func(t *testing.T) {
		e := newLoop(t, config.ChatTransportEvents, "Implementing", "")
		if got, res, mirror := loopPost(t, e.env, chatAmendPath, amendClick(t, "1")); got != http.StatusOK || res != "amended" || mirror != "posted" {
			t.Fatalf("amend: %d %s %s", got, res, mirror)
		}
		e.acts.mu.Lock()
		drafts := slices.Clone(e.acts.drafts)
		e.acts.mu.Unlock()
		if len(drafts) != 1 {
			t.Fatalf("drafts = %d", len(drafts))
		}
		var p envelope.MessagePayload
		if err := json.Unmarshal(drafts[0].Payload, &p); err != nil {
			t.Fatal(err)
		}
		if drafts[0].Actor.ID != "human:own" || drafts[0].Actor.Kind != envelope.ActorHuman || p.ValidateTaskAmended() != nil ||
			p.Text != text || p.Proof != envelope.ProofSigned {
			t.Fatalf("draft = %+v, payload %+v", drafts[0], p)
		}
		calls := e.factory.recorded()
		if len(calls) != 2 || calls[0].path != "/v1/tasks/"+roomID+"/amends" || calls[0].body["check"] != true ||
			calls[0].body["seq"] != nil || calls[1].body["check"] != nil || calls[1].body["seq"] != float64(1) ||
			calls[1].body["text"] != text || calls[1].body["proof"] != "signed" {
			t.Fatalf("factory calls = %+v", calls)
		}
	})

	t.Run("a refused check appends nothing", func(t *testing.T) {
		e := newLoop(t, config.ChatTransportEvents, "Implementing", "")
		e.factory.answering(func(string, map[string]any) (int, string) { return http.StatusOK, `{"result":"not_allowed"}` })
		if got, res, _ := loopPost(t, e.env, chatAmendPath, amendClick(t, "1")); got != http.StatusOK || res != slackNotAllowed {
			t.Fatalf("not allowed: %d %s", got, res)
		}
		e.factory.answering(func(string, map[string]any) (int, string) { return http.StatusConflict, `{"error":"task_ended"}` })
		if got, res, _ := loopPost(t, e.env, chatAmendPath, amendClick(t, "2")); got != http.StatusConflict || res != chatTaskEnded {
			t.Fatalf("task ended: %d %s", got, res)
		}
		secret := "the SECRET is"
		v := mustJSON(t, map[string]string{"room": roomID, "by": "U02", "th": TextHash(secret)})
		if got, res, _ := loopPost(t, e.env, chatAmendPath, signedClick(t, "U02", "confirm:amend", v, roomID, secret)); got != http.StatusBadRequest || res != chatSecretDetected {
			t.Fatalf("secret: %d %s", got, res)
		}
		e.acts.mu.Lock()
		n := len(e.acts.drafts)
		e.acts.mu.Unlock()
		if n != 0 || len(e.factory.recorded()) != 2 {
			t.Fatalf("drafts %d, factory calls %d", n, len(e.factory.recorded()))
		}
	})

	t.Run("a mirror that does not post leaves the amendment standing", func(t *testing.T) {
		e := newLoop(t, config.ChatTransportEvents, "Implementing", "")
		for i, c := range []struct {
			status int
			body   string
			mirror string
		}{
			{http.StatusServiceUnavailable, `{"error":"tasks_unavailable"}`, "pending"},
			{http.StatusOK, `{"result":"amended","mirror":"pending"}`, "pending"},
			{http.StatusOK, `{"result":"not_allowed"}`, "not_allowed"},
			{http.StatusOK, `{"result":"amended","mirror":"no_issue"}`, "no_issue"},
		} {
			e.factory.answering(func(_ string, body map[string]any) (int, string) {
				if body["check"] == true {
					return http.StatusOK, `{"result":"amend_allowed"}`
				}
				return c.status, c.body
			})
			if got, res, mirror := loopPost(t, e.env, chatAmendPath, amendClick(t, string(rune('a'+i)))); got != http.StatusOK || res != "amended" || mirror != c.mirror {
				t.Fatalf("mirror %s: %d %s %s", c.body, got, res, mirror)
			}
		}
		e.acts.mu.Lock()
		n := len(e.acts.drafts)
		e.acts.mu.Unlock()
		if n != 4 {
			t.Fatalf("each amendment is appended once: %d drafts", n)
		}
	})
}

// A plan or split decision outside its pause, and a second answer to an answered pause, are
// refused with a closed code and no side effect on both transports: under Socket Mode this state
// check stands in for the replay fence.
func TestChatLoop_PhaseGuards(t *testing.T) {
	for _, transport := range []string{config.ChatTransportEvents, config.ChatTransportSocket} {
		t.Run(transport, func(t *testing.T) {
			click := func(t *testing.T, actionID, n string) ChatActionRequest {
				if transport == config.ChatTransportSocket {
					return socketClick("U02", actionID, "")
				}
				v := mustJSON(t, map[string]string{"room": roomID, "by": "U02", "n": n})
				line := intent.PauseLine(actionID, loopIssue)
				return shownClick(t, "U02", actionID, v, roomID, "", &line)
			}
			e := newLoop(t, transport, "Implementing", "")
			if got, res, _ := loopPost(t, e.env, chatPlanPath, click(t, "plan:approve", "1")); got != http.StatusOK || res != chatNoPlan {
				t.Fatalf("plan outside plan_review: %d %s", got, res)
			}
			if got, res, _ := loopPost(t, e.env, chatSplitPath, click(t, "split:accept", "2")); got != http.StatusOK || res != chatNoSplit {
				t.Fatalf("split outside split_proposed: %d %s", got, res)
			}
			if n := len(e.factory.recorded()); n != 0 {
				t.Fatalf("a guarded click reached the factory: %d calls", n)
			}

			// A plan review the factory already holds a decision for: the second answer is refused.
			e = newLoop(t, transport, "AwaitingHuman", "plan_review")
			e.factory.answering(func(string, map[string]any) (int, string) { return http.StatusOK, `{"result":"already_decided"}` })
			if got, res, _ := loopPost(t, e.env, chatPlanPath, click(t, "plan:approve", "3")); got != http.StatusOK || res != "already_decided" {
				t.Fatalf("a second answer: %d %s", got, res)
			}
			// A split while the plan waits: still no split.
			if got, res, _ := loopPost(t, e.env, chatSplitPath, click(t, "split:decline", "4")); got != http.StatusOK || res != chatNoSplit {
				t.Fatalf("split in plan_review: %d %s", got, res)
			}

			// A sealed room takes no loop write at all.
			e = newLoop(t, transport, "AwaitingHuman", "plan_review", func(_ *Server, _ *fanout.Hub, v *hubView) { v.sealed = true })
			if got, res, _ := loopPost(t, e.env, chatPlanPath, click(t, "plan:approve", "5")); got != http.StatusOK || res != slackSealed {
				t.Fatalf("sealed: %d %s", got, res)
			}
			if n := len(e.factory.recorded()); n != 0 {
				t.Fatalf("a sealed room's click reached the factory: %d calls", n)
			}
		})
	}
}

// Lock 3: a provider without allowPrivateRepos acts on no internal room, before any write.
func TestChatLoop_PrivateRoomNeedsAllowPrivateRepos(t *testing.T) {
	internal := func(s *Server, _ *fanout.Hub, _ *hubView) {
		a := slackRoomA()
		a.Spec.DataClass = "internal"
		s.ChatAct.Rooms = roomClient(t, a, repoRoom(roomB, "Smana/b"))
	}
	e := newLoop(t, config.ChatTransportSocket, "AwaitingHuman", "plan_review", internal)
	for _, c := range []struct {
		path string
		req  ChatActionRequest
	}{
		{chatPlanPath, socketClick("U02", "plan:approve", "")},
		{chatSteerPath, socketClick("U02", "confirm:steer", "steer me")},
		{chatAmendPath, socketClick("U02", "confirm:amend", "amend me")},
	} {
		if got, res, _ := loopPost(t, e.env, c.path, c.req); got != http.StatusOK || res != reasonChatPrivateReposDisabled {
			t.Fatalf("%s on an internal room: %d %s", c.path, got, res)
		}
	}
	e.acts.mu.Lock()
	n := len(e.acts.drafts)
	e.acts.mu.Unlock()
	if n != 0 || len(e.factory.recorded()) != 0 {
		t.Fatalf("drafts %d, factory calls %d", n, len(e.factory.recorded()))
	}
}

// A provider the legacy shim synthesized serves none of the loop routes: an upgrade grants no
// authority the file did not already give.
func TestChatLoop_LegacyProviderServesNoLoopRoute(t *testing.T) {
	legacy := func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.ChatActKinds = map[ChatActionKind]bool{ChatStop: true, ChatRetry: true, ChatAnswer: true}
	}
	e := newLoop(t, config.ChatTransportSocket, "AwaitingHuman", "plan_review", legacy)
	for _, path := range []string{chatPlanPath, chatSplitPath, chatSteerPath, chatAmendPath} {
		if got, raw := postAct(t, e.env, path, bearer("slack-app"), mustJSON(t, socketClick("U02", "plan:approve", ""))); got != http.StatusNotFound {
			t.Fatalf("%s: %d %q", path, got, raw)
		}
	}
}

// I1: an amendment answers within its budget. A factory check that hangs is cut and appends
// nothing; a mirror that hangs past the route's budget answers amended with mirror pending, the
// amendment standing.
func TestChatAmend_AnswersWithinItsBudget(t *testing.T) {
	text := "also cover the CLI flags"
	click := func(n string) ChatActionRequest { return socketCard(t, "U02", "confirm:amend", text, n) }
	short := func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.ChatAmendCheckWait, s.ChatAmendBudget = 200*time.Millisecond, 600*time.Millisecond
	}
	e := newLoop(t, config.ChatTransportSocket, "Implementing", "", short)
	e.factory.answering(func(_ string, body map[string]any) (int, string) {
		if body["check"] == true {
			return 0, "" // the check hangs
		}
		return http.StatusOK, ""
	})
	start := time.Now()
	if got, res, _ := loopPost(t, e.env, chatAmendPath, click("1")); got != http.StatusServiceUnavailable || res != slackUnavailable {
		t.Fatalf("a hung check: %d %s", got, res)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("a hung check took %v", took)
	}
	e.acts.mu.Lock()
	n := len(e.acts.drafts)
	e.acts.mu.Unlock()
	if n != 0 {
		t.Fatalf("a hung check appended %d", n)
	}

	e.factory.answering(func(_ string, body map[string]any) (int, string) {
		if body["check"] == true {
			return http.StatusOK, ""
		}
		return 0, "" // the mirror hangs
	})
	start = time.Now()
	if got, res, mirror := loopPost(t, e.env, chatAmendPath, click("2")); got != http.StatusOK || res != chatAmended || mirror != chatMirrorPending {
		t.Fatalf("a hung mirror: %d %s %s", got, res, mirror)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("a hung mirror took %v", took)
	}
	e.acts.mu.Lock()
	n = len(e.acts.drafts)
	e.acts.mu.Unlock()
	if n != 1 {
		t.Fatalf("a hung mirror's amendment: %d drafts", n)
	}
}

// I3, spec §3.3: under Socket Mode, which has no replay fence, the same Confirm clicked twice is one
// event, and the amendment's second mirror names the same seq, so the factory answers duplicate.
// Two Confirms of the same text are two acts. Each event records the unsigned proof word.
func TestChatLoop_SocketRepeatIsOneEvent(t *testing.T) {
	e := newLoop(t, config.ChatTransportSocket, "Implementing", "")
	steer := socketCard(t, "U02", "confirm:steer", "also cover the CLI", "card-1")
	for range 2 {
		if got, res, _ := loopPost(t, e.env, chatSteerPath, steer); got != http.StatusOK || res != chatQueued {
			t.Fatalf("steer: %d %s", got, res)
		}
	}
	e.acts.mu.Lock()
	queue := slices.Clone(e.acts.queue)
	e.acts.mu.Unlock()
	if len(queue) != 1 {
		t.Fatalf("a repeated steer queued %d rows", len(queue))
	}
	if got, res, _ := loopPost(t, e.env, chatSteerPath, socketCard(t, "U02", "confirm:steer", "also cover the CLI", "card-2")); got != http.StatusOK || res != chatQueued {
		t.Fatalf("another card: %d %s", got, res)
	}
	e.acts.mu.Lock()
	queue = slices.Clone(e.acts.queue)
	e.acts.mu.Unlock()
	if len(queue) != 2 {
		t.Fatalf("two cards queued %d rows", len(queue))
	}

	var seqs []any
	e.factory.answering(func(_ string, body map[string]any) (int, string) {
		if body["check"] == true {
			return http.StatusOK, ""
		}
		if len(seqs) > 0 && body["seq"] == seqs[0] {
			seqs = append(seqs, body["seq"])
			return http.StatusOK, `{"result":"amended","mirror":"duplicate"}`
		}
		seqs = append(seqs, body["seq"])
		return http.StatusOK, ""
	})
	amend := socketCard(t, "U02", "confirm:amend", "drop the README", "card-3")
	for i, want := range []string{"posted", "duplicate"} {
		if got, res, mirror := loopPost(t, e.env, chatAmendPath, amend); got != http.StatusOK || res != chatAmended || mirror != want {
			t.Fatalf("amend %d: %d %s %s", i, got, res, mirror)
		}
	}
	e.acts.mu.Lock()
	drafts := slices.Clone(e.acts.drafts)
	e.acts.mu.Unlock()
	var amendments int
	for _, d := range drafts {
		var p envelope.MessagePayload
		if err := json.Unmarshal(d.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.Proof != envelope.ProofUnsigned {
			t.Fatalf("a socket event recorded proof %q", p.Proof)
		}
		if p.Kind == envelope.KindTaskAmended {
			amendments++
		}
	}
	if amendments != 1 || len(seqs) != 2 || seqs[0] != seqs[1] {
		t.Fatalf("amendments %d, mirror seqs %v", amendments, seqs)
	}
}

// Final review I1: under the Events API a second signed click of the same amend card (Slack sends a
// new request, so a new replay key) collapses onto the first click's event: one task_amended, one
// mirror post. The card's value carries its nonce and is signed, so one card is one event.
func TestChatLoop_EventsRepeatOfOneCardIsOneEvent(t *testing.T) {
	e := newLoop(t, config.ChatTransportEvents, "Implementing", "")
	var seqs []any
	e.factory.answering(func(_ string, body map[string]any) (int, string) {
		if body["check"] == true {
			return http.StatusOK, ""
		}
		seqs = append(seqs, body["seq"])
		if len(seqs) > 1 && body["seq"] == seqs[0] {
			return http.StatusOK, `{"result":"amended","mirror":"duplicate"}`
		}
		return http.StatusOK, ""
	})
	text := "drop the README"
	v := mustJSON(t, map[string]string{"room": roomID, "by": "U02", "th": TextHash(text), "n": "card-1"})
	raw := cardActions(t, slackTeam, "U02", "confirm:amend", v, &text)
	for i, body := range [][]byte{raw, bytes.Replace(raw, []byte("1764419999.123456"), []byte("1764419999.654321"), 1)} {
		req := signedAction(body, chatSecret, text)
		req.Room = roomID
		want := []string{"posted", "duplicate"}[i]
		if got, res, mirror := loopPost(t, e.env, chatAmendPath, req); got != http.StatusOK || res != chatAmended || mirror != want {
			t.Fatalf("click %d: %d %s %s", i, got, res, mirror)
		}
	}
	e.acts.mu.Lock()
	n := len(e.acts.drafts)
	e.acts.mu.Unlock()
	if n != 1 || len(seqs) != 2 || seqs[0] != seqs[1] {
		t.Fatalf("drafts %d, mirror seqs %v, want one event mirrored under one seq", n, seqs)
	}
}
