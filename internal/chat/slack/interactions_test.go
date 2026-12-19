// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/chat"
)

// The card's own values, as §5 writes them into the button's value and the message's timestamp.
const (
	cardApprovalID = "01M4A1B2C3D4E5F6G7H8J9K0MN"
	cardBranch     = "agent/26zfnuxm"
	cardTS         = "1729.0500"
)

// pressPayload is a block_actions payload with every shape §6 accepts; mutate changes one thing, so
// a case tests exactly that and nothing else.
func pressPayload(t *testing.T, mutate func(map[string]any)) string {
	t.Helper()
	m := map[string]any{
		"type":                  "block_actions",
		"is_enterprise_install": false,
		"team":                  map[string]any{"id": "T01ABC"},
		"user":                  map[string]any{"id": "U02DEF"},
		"channel":               map[string]any{"id": "C03"},
		"actions": []any{map[string]any{
			"action_id": actionApprove,
			"value":     cardValue(cardApprovalID, cardBranch),
			"action_ts": "1729.0600",
		}},
		"container": map[string]any{"type": "message", "message_ts": cardTS, "channel_id": "C03"},
		"message":   map[string]any{"ts": cardTS},
	}
	if mutate != nil {
		mutate(m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal the press: %v", err)
	}
	return string(raw)
}

// action is a case's rewrite of the payload's one action.
func action(actionID, value string) []any {
	return []any{map[string]any{"action_id": actionID, "value": value, "action_ts": "1729.0600"}}
}

// approvalsRig is a channel whose approvals are on, on an install that allows unsigned decisions, so
// its forge.push cards carry decide buttons under Socket Mode (SS4).
func approvalsRig(t *testing.T) *appRig {
	t.Helper()
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2, Approvals: true})
	rig.app.AllowUnsignedDecisions = true
	return rig
}

// Invariant 5 over the second body shape, v5: the App holds no secret. A press outside the write
// grammar is verified by the broker before it is read further: unsigned, it is 401 bad_signature,
// counted, with no broker call. A decide:* press is a write: its proof rides to the broker, and a
// proof the broker refuses leaves Slack untouched (C1). A body over Slack's 1 MiB cap is 413, and the
// JSON events path still works from the same handler.
func TestSlackInteractivitySignature(t *testing.T) {
	rig := approvalsRig(t)
	eventsTransport(rig, newFakeVerify(t))
	seedCard(t, rig, cardTS, cardApprovalID)
	before := slackActivity(rig)

	open := formBody(pressPayload(t, func(m map[string]any) { m["actions"] = action(actionActStop, actValue(actStop, "26zfnuxm")) }))
	if st := rig.postInteractionAs(open, formCT, rig.now.Unix(), false); st != http.StatusUnauthorized {
		t.Fatalf("an unsigned non-write press: %d, want 401", st)
	}
	if n := rig.metrics.count("interactions", "bad_signature"); n != 1 {
		t.Fatalf("interactions/bad_signature counted %d times, want 1", n)
	}

	// A decide with no signature at all never reaches the queue; one whose signature the broker
	// refuses (forged here: the rig signs with a secret the broker's fake does not check) does, with its
	// proof, and touches nothing.
	press := formBody(pressPayload(t, nil))
	if st := rig.postInteractionAs(press, formCT, rig.now.Unix(), false); st != http.StatusUnauthorized {
		t.Fatalf("an unsigned decide: %d, want 401", st)
	}
	rig.broker.decideAnswer = "invalid_signature" // the broker's answer to a proof that does not hold
	if st := rig.postInteractionAs(press, formCT, rig.now.Unix(), true); st != http.StatusOK {
		t.Fatalf("a forged decide: %d, want 200", st)
	}
	if got := rig.broker.decided(); len(got) != 1 || got[0].Proof == nil || got[0].Transport != chat.TransportEvents {
		t.Fatalf("the forged decide reached the broker as %+v, want once with its proof", got)
	}
	if after := slackActivity(rig); after != before {
		t.Fatalf("a forged decide touched Slack: %d calls, want none", after-before)
	}
	if n := rig.metrics.count("interactions", "unverified"); n != 1 {
		t.Fatalf("interactions/unverified counted %d times, want 1", n)
	}

	// Over Slack's 1 MiB body cap.
	if st := rig.postInteraction("payload=" + strings.Repeat("a", maxSlackBody)); st != http.StatusRequestEntityTooLarge {
		t.Fatalf("an oversized press: %d, want 413", st)
	}
	if n := rig.metrics.count("interactions", "too_large"); n != 1 {
		t.Fatalf("interactions/too_large counted %d times, want 1", n)
	}

	// Signed and shaped: the press is handled, once.
	rig.broker.decideAnswer = ""
	if st := rig.postInteraction(formBody(pressPayload(t, func(m map[string]any) {
		m["actions"] = []any{map[string]any{"action_id": actionApprove, "value": cardValue(cardApprovalID, cardBranch), "action_ts": "1729.0601"}}
	}))); st != http.StatusOK {
		t.Fatalf("a signed press: %d, want 200", st)
	}
	if n := rig.metrics.count("interactions", "decided"); n != 1 {
		t.Fatalf("interactions/decided counted %d times, want 1", n)
	}

	// The JSON body shape still arrives at today's handling: a mention is planned from the same handler.
	rig.mention("C03", "1729.0001", draftText)
	if p := rig.lastPost(); !strings.HasPrefix(p.text, "Proposal v") {
		t.Fatalf("the JSON path no longer proposes: %q", p.text)
	}
	if n := rig.metrics.count("events", "bad_signature"); n != 0 {
		t.Fatalf("a press was counted on the events route %d times", n)
	}
}

// §6 step 3: a shape the App does not recognise answers 200 ignored, with no broker call and no
// message.
func TestInteractivityShape(t *testing.T) {
	press := func(t *testing.T, mutate func(map[string]any)) string {
		t.Helper()
		return formBody(pressPayload(t, mutate))
	}
	for _, tc := range []struct {
		name string
		// body is the form post; contentType overrides Slack's own; want names where the outcome is
		// counted: the press route, or the JSON route a body of this shape is not one of.
		body        func(t *testing.T) string
		contentType string
		want        int
		wantRoute   string
		wantOutcome string
	}{
		{
			// §6 step 2: the content type decides, so a form body labelled JSON is not a press and
			// today's JSON path answers it — the one case here that is not 200 ignored.
			name:        "a form body under Slack's JSON content type",
			body:        func(t *testing.T) string { return press(t, nil) },
			contentType: "application/json",
			want:        http.StatusBadRequest, wantRoute: "events", wantOutcome: "bad_request",
		},
		{
			name: "two payload fields",
			body: func(t *testing.T) string {
				return url.Values{"payload": {pressPayload(t, nil), pressPayload(t, nil)}}.Encode()
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "a form with no payload",
			body: func(*testing.T) string { return "other=1" },
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "a view_submission",
			body: func(t *testing.T) string {
				return press(t, func(m map[string]any) { m["type"] = "view_submission" })
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "two actions",
			body: func(t *testing.T) string {
				return press(t, func(m map[string]any) {
					m["actions"] = append(action(actionApprove, cardValue(cardApprovalID, cardBranch)),
						action(actionDeny, cardValue(cardApprovalID, cardBranch))...)
				})
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "an unknown action id",
			body: func(t *testing.T) string {
				return press(t, func(m map[string]any) {
					m["actions"] = action("factory_approval_maybe", cardValue(cardApprovalID, cardBranch))
				})
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "a value without the version prefix",
			body: func(t *testing.T) string {
				return press(t, func(m map[string]any) {
					m["actions"] = action(actionApprove, "forge.push|"+cardApprovalID+"|"+cardBranch)
				})
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "a value whose class is not forge.push",
			body: func(t *testing.T) string {
				return press(t, func(m map[string]any) {
					m["actions"] = action(actionApprove, strings.TrimSuffix(cardValue(cardApprovalID, cardBranch), "}")+`,"class":"forge.pr"}`)
				})
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "a value whose branch is not an agent branch",
			body: func(t *testing.T) string {
				return press(t, func(m map[string]any) {
					m["actions"] = action(actionApprove, cardValue(cardApprovalID, "main"))
				})
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "another workspace",
			body: func(t *testing.T) string {
				return press(t, func(m map[string]any) { m["team"] = map[string]any{"id": "T09XYZ"} })
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "an enterprise install",
			body: func(t *testing.T) string {
				return press(t, func(m map[string]any) { m["is_enterprise_install"] = true })
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "a user id that is not one",
			body: func(t *testing.T) string {
				return press(t, func(m map[string]any) { m["user"] = map[string]any{"id": "bob"} })
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
		{
			name: "a channel id that is not one",
			body: func(t *testing.T) string {
				return press(t, func(m map[string]any) { m["channel"] = map[string]any{"id": "general"} })
			},
			want: http.StatusOK, wantRoute: "interactions", wantOutcome: "ignored",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := approvalsRig(t)
			body := tc.body(t)
			var st int
			if tc.contentType != "" {
				st = rig.postInteractionAs(body, tc.contentType, rig.now.Unix(), true)
			} else {
				st = rig.postInteraction(body)
			}
			if st != tc.want {
				t.Fatalf("%d, want %d", st, tc.want)
			}
			if n := rig.metrics.count(tc.wantRoute, tc.wantOutcome); n != 1 {
				t.Fatalf("%s/%s counted %d times, want 1", tc.wantRoute, tc.wantOutcome, n)
			}
			if got := rig.broker.decided(); len(got) != 0 {
				t.Fatalf("the broker was called: %+v", got)
			}
			if calls := rig.broker.all(); len(calls) != 0 {
				t.Fatalf("the broker was called: %+v", calls)
			}
			if e := rig.slack.whispers(); len(e) != 0 {
				t.Fatalf("an ignored press said something: %+v", e)
			}
		})
	}

	// Review focus 3: container.message_ts names the message Slack rendered the press from, so it
	// names the card when both are present, whether or not message.ts agrees; an absent container
	// falls back to message.ts rather than refusing the click.
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
		want   string // the message the press names, "" for a press the App ignores
	}{
		{"both present and equal", nil, cardTS},
		{
			name: "no container, message.ts set",
			mutate: func(m map[string]any) {
				m["container"] = map[string]any{"type": "message", "channel_id": "C03"}
				m["message"] = map[string]any{"ts": "1729.0700"}
			},
			want: "1729.0700",
		},
		{
			name: "both present and disagreeing",
			mutate: func(m map[string]any) {
				m["message"] = map[string]any{"ts": "1729.0700"}
			},
			want: cardTS,
		},
		{
			name:   "neither present",
			mutate: func(m map[string]any) { m["container"], m["message"] = map[string]any{}, map[string]any{} },
			want:   "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := approvalsRig(t)
			if st := rig.interact(pressPayload(t, tc.mutate)); st != http.StatusOK {
				t.Fatalf("%d, want 200", st)
			}
			got := rig.broker.decided()
			if tc.want == "" {
				if len(got) != 0 || rig.metrics.count("interactions", "ignored") != 1 {
					t.Fatalf("a press naming no message was handled: %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Thread != tc.want {
				t.Fatalf("the press named %+v, want the message %s", got, tc.want)
			}
		})
	}

	// §6 step 3: a click in a channel whose approvals flag is off is answered locally, with no
	// broker call, and the clicker alone is told where the decision lives.
	t.Run("a channel whose approvals are off", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
		if st := rig.interact(pressPayload(t, nil)); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		if n := rig.metrics.count("interactions", "not_enabled"); n != 1 {
			t.Fatalf("interactions/not_enabled counted %d times, want 1", n)
		}
		if got := rig.broker.decided(); len(got) != 0 {
			t.Fatalf("a click in a channel with the flag off reached the broker: %+v", got)
		}
		e := rig.slack.whispers()
		if len(e) != 1 || e[0].user != "U02DEF" || e[0].channel != "C03" ||
			!strings.Contains(e[0].text, "https://rooms.example") {
			t.Fatalf("the clicker was not told where the decision lives: %+v", e)
		}
	})
}

// slowSlack holds chat.postEphemeral until its context ends, as a Slack that will not answer in time
// does: the call is recorded first, so a test can see the App did try to tell the clicker.
type slowSlack struct {
	*fakeSlack
	entered chan struct{}
}

func (s *slowSlack) PostEphemeral(ctx context.Context, _, _, _, _ string) error {
	select {
	case s.entered <- struct{}{}:
	default:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Second): // a fast failure for a door with no bound, never a hung test
		return errors.New("slack did not answer")
	}
}

// §6 step 5 and 6: the door's answer is Slack's three seconds, so the one Slack call it makes on the
// not_enabled path is bounded by the App, not by the client's ten-second timeout. A slow Slack leaves
// the press answered 200 inside the window, answered not_enabled once, and never turned into a
// decision — the failed ephemeral is logged and counted, never retried and never enqueued.
func TestNotEnabledAnswersWithinSlacksWindow(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	slow := &slowSlack{fakeSlack: rig.slack, entered: make(chan struct{}, 1)}
	rig.app.Slack = slow

	start := time.Now()
	if st := rig.interact(pressPayload(t, nil)); st != http.StatusOK {
		t.Fatalf("%d, want 200", st)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("the door held the press for %s, past Slack's three-second window", d)
	}
	select {
	case <-slow.entered:
	default:
		t.Fatal("the clicker was never told where the decision lives")
	}
	if n := rig.metrics.count("interactions", "not_enabled"); n != 1 {
		t.Fatalf("interactions/not_enabled counted %d times, want 1", n)
	}
	// The slow answer is never a decision, and it never becomes one later either.
	if got := rig.broker.decided(); len(got) != 0 {
		t.Fatalf("a channel with the flag off reached the broker: %+v", got)
	}
	for _, outcome := range []string{"decided", "duplicate", "refused", "error", "queued"} {
		if n := rig.metrics.count("interactions", outcome); n != 0 {
			t.Fatalf("interactions/%s counted %d times, want 0", outcome, n)
		}
	}
}

// A press answered 503 busy must be retried by Slack and handled then, never read as a duplicate and
// dropped: the dedup id is forgotten on the busy path, as the events path already does (F-10).
func TestInteractivityBusyRetries(t *testing.T) {
	rig := approvalsRig(t)
	press := formBody(pressPayload(t, nil))

	// The App set up as full: one queue slot, already taken, and no Async hook to run the work
	// instead, so enqueue reports false on the path a real backlog takes.
	rig.app.Async = nil
	rig.app.poolOnce.Do(func() {})
	rig.app.poolMu.Lock()
	rig.app.queue = make(chan func(), 1)
	rig.app.queue <- func() {}
	rig.app.draining = false
	rig.app.poolMu.Unlock()

	for i := range 2 {
		if st := rig.postInteraction(press); st != http.StatusServiceUnavailable {
			t.Fatalf("press %d while every slot is taken: %d, want 503", i, st)
		}
	}
	if n := rig.metrics.count("interactions", "busy"); n != 2 {
		t.Fatalf("interactions/busy counted %d times, want 2", n)
	}
	if got := rig.broker.decided(); len(got) != 0 {
		t.Fatalf("a press answered busy reached the broker: %+v", got)
	}

	// Slack's retry, once a slot is free: handled once, because the 503 forgot the dedup key.
	rig.app.Async = func(f func()) { f() }
	if st := rig.postInteraction(press); st != http.StatusOK {
		t.Fatalf("the retried press: %d, want 200", st)
	}
	if n := rig.metrics.count("interactions", "decided"); n != 1 {
		t.Fatalf("interactions/decided counted %d times, want 1", n)
	}
	if got := rig.broker.decided(); len(got) != 1 {
		t.Fatalf("the broker saw %d presses, want 1: %+v", len(got), got)
	}
}

// pressThread is the thread the seeded card is a reply in: a press names its channel and its message
// ts and nothing that names the thread, so the worker reads the pressed message to find it.
const pressThread = "1729.0001"

// seedCard puts the card the App posted into the rig's Slack, at ts, as a reply in pressThread.
func seedCard(t *testing.T, r *appRig, ts, approvalID string) {
	t.Helper()
	r.slack.seed(Message{TS: ts, ThreadTS: pressThread, User: "U0BOT", Text: "Approval needed: push to the forge",
		Metadata: metaOf(t, approvalEventType, ApprovalPayload{ApprovalID: approvalID, Class: pressClass, Branch: cardBranch})})
}

// pressOf is the payload of a press on the card at ts whose button carries approvalID.
func pressOf(t *testing.T, ts, approvalID, actionID string) string {
	t.Helper()
	return pressPayload(t, func(m map[string]any) {
		m["container"] = map[string]any{"type": "message", "message_ts": ts, "channel_id": "C03"}
		m["message"] = map[string]any{"ts": ts}
		m["actions"] = action(actionID, cardValue(approvalID, cardBranch))
	})
}

// §1 and §6: an Approve reaches the broker exactly once with the body of §1 and the clicker sees one
// answer; a Deny likewise. The card is the only surface: a thread reply saying "approve" reaches
// nothing (TestSlackNeverDecidesOnAThreadReply's half: only a card's two action ids decide).
func TestSlackDecidesForgePushOnly(t *testing.T) {
	t.Run("an approve press", func(t *testing.T) {
		rig := approvalsRig(t)
		seedCard(t, rig, cardTS, cardApprovalID)
		if st := rig.interact(pressPayload(t, nil)); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		got := rig.broker.decided()
		want := chat.ActionRequest{Provider: "slack", Transport: chat.TransportSocket, Action: chat.ActionDecideApprove,
			Workspace: "T01ABC", User: "U02DEF", Channel: "C03", Thread: cardTS, Room: cardRoom, Approval: cardApprovalID,
			Branch: cardBranch, Value: cardValue(cardApprovalID, cardBranch)}
		if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
			t.Fatalf("the broker was asked to record %+v, want one %+v", got, want)
		}
		e := rig.slack.whispers()
		if len(e) != 1 || e[0].user != "U02DEF" || e[0].channel != "C03" || e[0].thread != pressThread || e[0].text != lineApproved {
			t.Fatalf("the clicker saw %+v, want one %q in the card's thread", e, lineApproved)
		}
		if n := rig.metrics.count("interactions", "decided"); n != 1 {
			t.Fatalf("interactions/decided counted %d times, want 1", n)
		}
		// The card is inert afterwards: one update of the pressed message, the outcome as its text,
		// and §5's inert body — the header, the fields it knows and the clicker's own line — with no
		// deciding button and no actions block left in it.
		u := rig.slack.updatesMade()
		if len(u) != 1 || u[0].channel != "C03" || u[0].ts != cardTS || u[0].text != lineApproved ||
			strings.Contains(string(u[0].blocks), "decide:") {
			t.Fatalf("the card was updated %+v, want one inert update of %s", u, cardTS)
		}
		for _, want := range []string{
			`{"type":"header","text":{"type":"plain_text","text":"Approval needed: push to the forge"}}`,
			`*Class*\nforge.push`, `*Branch*\n` + cardBranch, `*Approval*\n` + cardApprovalID,
			`{"type":"section","text":{"type":"mrkdwn","text":"` + lineApproved + `"}}`,
		} {
			if !strings.Contains(string(u[0].blocks), want) {
				t.Errorf("the decided card is missing %s\nin %s", want, u[0].blocks)
			}
		}
		if strings.Contains(string(u[0].blocks), `"type":"actions"`) {
			t.Fatalf("a decided card kept an actions block: %s", u[0].blocks)
		}
	})

	// A second card in the same thread for another approval: pressing one decides only that one and
	// updates only its message.
	t.Run("a second card in the same thread", func(t *testing.T) {
		const otherID, otherTS = "01M4A1B2C3D4E5F6G7H8J9K0MP", "1729.0800"
		rig := approvalsRig(t)
		seedCard(t, rig, cardTS, cardApprovalID)
		seedCard(t, rig, otherTS, otherID)
		if st := rig.interact(pressOf(t, otherTS, otherID, actionApprove)); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		got := rig.broker.decided()
		if len(got) != 1 || got[0].Approval != otherID || got[0].Thread != otherTS {
			t.Fatalf("pressing the second card decided %+v", got)
		}
		u := rig.slack.updatesMade()
		if len(u) != 1 || u[0].ts != otherTS {
			t.Fatalf("the press updated %+v, want only %s", u, otherTS)
		}
	})

	// Review focus 4: the config drifted between the card and the click. The press is still the
	// broker's to decide — the interaction carries no repository, and the App must not invent one.
	t.Run("a channel whose repositories no longer list the room's", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/other-repo"}, MaxCostUSD: 2, Approvals: true})
		rig.app.AllowUnsignedDecisions = true
		seedCard(t, rig, cardTS, cardApprovalID)
		if st := rig.interact(pressPayload(t, nil)); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		if got := rig.broker.decided(); len(got) != 1 {
			t.Fatalf("a channel's config drift stopped a press the config does not decide: %+v", got)
		}
	})

	t.Run("a deny press", func(t *testing.T) {
		rig := approvalsRig(t)
		seedCard(t, rig, cardTS, cardApprovalID)
		if st := rig.interact(pressOf(t, cardTS, cardApprovalID, actionDeny)); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		got := rig.broker.decided()
		if len(got) != 1 || got[0].Action != chat.ActionDecideDeny {
			t.Fatalf("the broker was asked to record %+v, want one denied press", got)
		}
		if e := rig.slack.whispers(); len(e) != 1 || e[0].text != lineDenied {
			t.Fatalf("the clicker saw %+v, want %q", e, lineDenied)
		}
	})
}

// §6 step 4: Slack's own retry of one interaction is one broker call, one chat.update and one
// ephemeral. Two concurrent redeliveries of one press (the known race) are one decision too: the
// store's fence answers the second already_decided, and the record is one event.
func TestSlackInteractivityDedup(t *testing.T) {
	rig := approvalsRig(t)
	seedCard(t, rig, cardTS, cardApprovalID)
	press := formBody(pressPayload(t, nil))

	for i := range 2 {
		if st := rig.postInteraction(press); st != http.StatusOK {
			t.Fatalf("press %d: %d, want 200", i, st)
		}
	}
	if got := rig.broker.decided(); len(got) != 1 {
		t.Fatalf("a retried press reached the broker %d times, want 1: %+v", len(got), got)
	}
	if e := rig.slack.whispers(); len(e) != 1 {
		t.Fatalf("the clicker was answered %d times, want 1: %+v", len(e), e)
	}
	if u := rig.slack.updatesMade(); len(u) != 1 {
		t.Fatalf("the card was updated %d times, want 1: %+v", len(u), u)
	}
	if n := rig.metrics.count("interactions", "decided"); n != 1 {
		t.Fatalf("interactions/decided counted %d times, want 1", n)
	}
	if n := rig.metrics.count("interactions", "duplicate"); n != 1 {
		t.Fatalf("interactions/duplicate counted %d times, want 1", n)
	}

	// A distinct action_ts from the same user is a second press: the store's fence refuses it, and
	// the clicker reads the closed line while the card, already inert, is left alone.
	rig.broker.answerWith("already_decided")
	second := pressPayload(t, func(m map[string]any) {
		m["actions"] = []any{map[string]any{"action_id": actionApprove,
			"value": cardValue(cardApprovalID, cardBranch), "action_ts": "1729.0700"}}
	})
	if st := rig.interact(second); st != http.StatusOK {
		t.Fatalf("the second press: %d, want 200", st)
	}
	if got := rig.broker.decided(); len(got) != 2 {
		t.Fatalf("the broker saw %d presses, want 2: %+v", len(got), got)
	}
	e := rig.slack.whispers()
	if len(e) != 2 || e[1].text != lineDecided {
		t.Fatalf("the second press's answer: %+v, want %q once", e, lineDecided)
	}
	if u := rig.slack.updatesMade(); len(u) != 1 {
		t.Fatalf("a press that decided nothing rewrote the card: %+v", u)
	}
	if n := rig.metrics.count("interactions", "duplicate"); n != 2 {
		t.Fatalf("interactions/duplicate counted %d times, want 2", n)
	}

	// The known race: two goroutines post the same body, and the store (the stub, fenced) answers
	// already_decided to the loser. However many of them reached the broker, one decision is
	// recorded and the card is rewritten once.
	t.Run("two concurrent redeliveries", func(t *testing.T) {
		rig := approvalsRig(t)
		seedCard(t, rig, cardTS, cardApprovalID)
		rig.broker.fenceDecisions()
		press := formBody(pressPayload(t, nil))
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() { rig.postInteraction(press) })
		}
		wg.Wait()

		calls := rig.broker.decided()
		if len(calls) < 1 || len(calls) > 2 {
			t.Fatalf("the broker was called %d times, want 1 or 2: %+v", len(calls), calls)
		}
		recorded := 0
		for _, code := range rig.broker.decideAnswers() {
			if code == "approved" || code == "denied" {
				recorded++
			}
		}
		if recorded > 1 {
			t.Fatalf("%d decisions were recorded, want at most 1: %+v", recorded, rig.broker.decideAnswers())
		}
		if u := rig.slack.updatesMade(); len(u) != 1 {
			t.Fatalf("the card was updated %d times, want 1: %+v", len(u), u)
		}
	})
}

// Every refusal code has one fixed line, in a closed vocabulary that names no repository, branch,
// GitHub login or other person. The two success lines are fixed too, and an unknown code is
// unavailable's line: never the broker's own words.
func TestSlackDecideRefusalLines(t *testing.T) {
	const pageURL, user = "https://rooms.example", "U02DEF"
	cases := []struct{ code, line string }{
		{"not_linked", "Not decided: <@U02DEF> is not linked to a GitHub account here. Mention me with `link`, then press the button again."},
		{"link_unverified", "Not decided: the factory could not check your GitHub account just now. Press the button again in a minute."},
		{"not_permitted", "Not decided: only this room's approvers decide here. Ask an owner to add you as an approver."},
		{"repository_permission", "Not decided: your GitHub account cannot write to this room's repository."},
		{"four_eyes", "Not decided: you prompted this run, and four-eyes asks another approver to decide it."},
		{"already_decided", "Already decided; nothing changed."},
		{"approval_expired", "Not decided: the deadline had passed."},
		{"binding_mismatch", "Not decided: this card no longer matches the request. Open the room page: https://rooms.example"},
		{"text_hash_mismatch", "Not decided: this card no longer matches what it showed. Open the room page: https://rooms.example"},
		{"target_mismatch", "Not decided: this card no longer matches its target. Open the room page: https://rooms.example"},
		{"not_supported", "Not decided from Slack: this approval is on the room page only: https://rooms.example"},
		{"not_found", "Not decided: this request is no longer in the room's log."},
		{"sealed", "Not decided: this room is sealed."},
		{"rate_limited", "Too many presses just now; wait a minute."},
		{"unavailable", "Not decided: the factory could not be reached just now. Press the button again."},
		{"approved", "Decided: the push goes out."},
		{"denied", "Decided: nothing is pushed."},
	}
	for _, tc := range cases {
		if got := answerLine(tc.code, user, pageURL); got != tc.line {
			t.Errorf("%s: %q, want %q", tc.code, got, tc.line)
		}
	}
	if got := answerLine("invented", user, pageURL); got != lineUnavailable {
		t.Fatalf("an unknown code says %q, want unavailable's line", got)
	}
	// The one line a press in a channel without the flag gets is fixed too (and not a broker code:
	// no press there ever reaches the broker).
	if got := notEnabledLine("https://rooms.example/"); got !=
		"Not decided from Slack: approvals are not turned on in this channel. Decide it on the room page: https://rooms.example" {
		t.Fatalf("not_enabled: %q", got)
	}

	// The anti-oracle rule, over the exact lines above: a line names the refusal's own subject and
	// nothing else — no repository, no branch, no GitHub login, no other person.
	for _, tc := range cases {
		if strings.Contains(tc.line, "Smana/") || strings.Contains(tc.line, "agent/") {
			t.Errorf("%s names a repository or a branch: %q", tc.code, tc.line)
		}
		if rest := strings.ReplaceAll(tc.line, "<@"+user+">", ""); strings.Contains(rest, "@") {
			t.Errorf("%s names a login or a person: %q", tc.code, tc.line)
		}
		// binding_mismatch's own sentence is the one allowed to speak of the card and the request,
		// and it names no branch either.
		if tc.code != "binding_mismatch" && strings.Contains(strings.ToLower(tc.line), "branch") {
			t.Errorf("%s names a branch: %q", tc.code, tc.line)
		}
	}
}

// The refusals that are not duplicates: a closed code reaches the clicker as its one line, the
// outcome is the counter's bounded word, and a press that decided nothing leaves the card's buttons
// on it (its own line says to press again). A broker that cannot be reached is the unavailable line.
func TestSlackDecideRefusalsAreAnswered(t *testing.T) {
	for _, tc := range []struct {
		name     string
		code     string
		err      error
		outcome  string
		wantLine string
	}{
		{"a room's approvers only", "not_permitted", nil, "refused", lineNotPermit},
		{"four eyes", "four_eyes", nil, "refused", lineFourEyes},
		{"the deadline passed", "approval_expired", nil, "refused", lineExpired},
		{"another class", "not_supported", nil, "not_supported",
			"Not decided from Slack: this approval is on the room page only: https://rooms.example"},
		{"the broker is unreachable", "", errors.New("connection refused"), "error", lineUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := approvalsRig(t)
			seedCard(t, rig, cardTS, cardApprovalID)
			if tc.err != nil {
				rig.broker.decideFails(tc.err)
			} else {
				rig.broker.answerWith(tc.code)
			}
			if st := rig.interact(pressPayload(t, nil)); st != http.StatusOK {
				t.Fatalf("%d, want 200", st)
			}
			if n := rig.metrics.count("interactions", tc.outcome); n != 1 {
				t.Fatalf("interactions/%s counted %d times, want 1", tc.outcome, n)
			}
			if e := rig.slack.whispers(); len(e) != 1 || e[0].user != "U02DEF" || e[0].text != tc.wantLine {
				t.Fatalf("the clicker saw %+v, want one %q", e, tc.wantLine)
			}
			if u := rig.slack.updatesMade(); len(u) != 0 {
				t.Fatalf("a refusal took the card's buttons off: %+v", u)
			}
		})
	}
}

// ---- the card the wait draws (Task 15) ----

// cardRoom is the room every card case is filed under, in the thread the thread map knows.
const cardRoom = "aaaaaaaa"

// waitLine is today's text for a wait: what every case that is not a card must still read.
const waitLine = "Needs you (approval): answer it on the room page, https://rooms.example/r/aaaaaaaa. Nothing posted here reaches the run. If nothing is done, it stays parked until the deadline."

// waitBody is one room.waiting_for_human delivery with every field §5 draws a card from; mutate
// changes or (with a nil value) drops one, so a case tests exactly that field.
func waitBody(mutate func(map[string]any)) string {
	ev := map[string]any{
		"type": "room.waiting_for_human", "room": cardRoom, "repo": "Smana/ai-native-ref",
		"reason": "approval", "approvalId": cardApprovalID, "class": pressClass, "branch": cardBranch,
		"expiresAt": cardExpiresAt,
	}
	if mutate != nil {
		mutate(ev)
	}
	for k, v := range ev {
		if v == nil {
			delete(ev, k)
		}
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		panic(err) // a test's own map of literals
	}
	return string(raw)
}

// cardExpiresAt is a deadline after the rig's fixed clock (time.Unix(1_790_000_000, 0) is its now),
// so a card drawn for it is live.
const cardExpiresAt = "2026-09-21T14:23:20Z"

// cardDeadlineUnix is that deadline as Slack's date token carries it.
const cardDeadlineUnix = 1_790_000_600

// liveCardChannel serves the room's repository and turns approvals on.
func liveCardChannel() Channel {
	return Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2, Approvals: true}
}

// filedRig is a channel whose approvals are on and whose room has a thread: the one shape a card is
// posted into.
func filedRig(t *testing.T) *appRig {
	t.Helper()
	rig := newAppRig(t, liveCardChannel())
	rig.app.AllowUnsignedDecisions = true // the card draws its decide buttons under Socket Mode (SS4)
	rig.threads.put(cardRoom, Thread{Channel: "C03", TS: pressThread})
	return rig
}

// §5: a card only when every condition holds. Everything else keeps today's line, carries no blocks
// and has no button — so a forge.pr approval in the same thread reads exactly as it does today.
func TestCardOnlyForForgePush(t *testing.T) {
	for _, tc := range []struct {
		name    string
		channel Channel
		mutate  func(map[string]any)
		thread  bool // the room is filed from Slack
		posted  bool // today's line is posted at all
	}{
		{"a forge.pr wait", liveCardChannel(), func(m map[string]any) { m["class"] = "forge.pr" }, true, true},
		{"a mcp.write wait", liveCardChannel(), func(m map[string]any) { m["class"] = "mcp.write" }, true, true},
		{"an egress.new wait", liveCardChannel(), func(m map[string]any) { m["class"] = "egress.new" }, true, true},
		{"a wait with no approvalId", liveCardChannel(), func(m map[string]any) { m["approvalId"] = nil }, true, true},
		{"a wait with no branch", liveCardChannel(), func(m map[string]any) { m["branch"] = nil }, true, true},
		{"a channel with approvals off", Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2}, nil, true, true},
		{"a channel whose repositories do not list the room's", Channel{Repositories: []string{"Smana/other-repo"}, MaxCostUSD: 2, Approvals: true}, nil, true, true},
		{"a room with no thread and feed off", Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2, Approvals: true, FeedMode: FeedModeOff}, nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newAppRig(t, tc.channel)
			if tc.thread {
				rig.threads.put(cardRoom, Thread{Channel: "C03", TS: pressThread})
			}
			rig.webhook(waitBody(tc.mutate))
			if !tc.posted {
				if n := len(rig.posts()); n != 0 {
					t.Fatalf("%d posts: a room with no thread has nowhere to draw: %+v", n, rig.posts())
				}
				return
			}
			p := rig.lastPost()
			if p.blocks != nil || p.meta != nil || p.text != waitLine {
				t.Fatalf("a wait that is not this card must keep today's line: %+v", p)
			}
			if n := rig.metrics.count("webhooks", "card_posted"); n != 0 {
				t.Fatalf("card_posted counted %d times, want 0", n)
			}
		})
	}

	// The card itself: §5's four rows, verbatim, and the metadata that finds it again. A second
	// delivery of the same wait under a fresh webhook-id posts nothing new and rewrites that card —
	// post-or-update by approvalId, found through Thread.
	t.Run("a forge.push wait", func(t *testing.T) {
		rig := filedRig(t)
		rig.webhook(waitBody(nil))
		p := rig.lastPost()
		if p.blocks == nil || p.text != cardTitle {
			t.Fatalf("the card: %+v", p)
		}
		if p.channel != "C03" || p.thread != pressThread {
			t.Fatalf("the card went to %s/%s, want the room's thread", p.channel, p.thread)
		}
		wantMeta := `{"event_type":"factory_approval","event_payload":{"approvalId":"` + cardApprovalID +
			`","class":"forge.push","branch":"` + cardBranch + `"}}`
		if raw, err := json.Marshal(p.meta); err != nil || string(raw) != wantMeta {
			t.Fatalf("the card's metadata: %s (err %v), want %s", raw, err, wantMeta)
		}
		blocks := string(p.blocks)
		deadline := fmt.Sprintf("<!date^%d^{date_short_pretty} at {time}|by %d>", cardDeadlineUnix, cardDeadlineUnix)
		for _, want := range []string{
			`{"type":"header","text":{"type":"plain_text","text":"Approval needed: push to the forge"}}`,
			`{"type":"section","fields":[{"type":"mrkdwn","text":"*Class*\nforge.push"},` +
				`{"type":"mrkdwn","text":"*Branch*\n` + cardBranch + `"},` +
				`{"type":"mrkdwn","text":"*Approval*\n` + cardApprovalID + `"},` +
				`{"type":"mrkdwn","text":"*Deadline*\n` + deadline + `"}]}`,
			`{"type":"section","text":{"type":"mrkdwn","text":"If you approve: the push goes out and the run continues.\n` +
				`If you deny: nothing is pushed; the agent is told no and none of it runs."}}`,
			`{"type":"section","block_id":"maku_text","text":{"type":"plain_text","text":"Push to Smana/ai-native-ref ` + cardBranch + `"}}`,
			`{"type":"button","text":{"type":"plain_text","text":"Allow the push"},"action_id":"decide:approve","value":"` +
				inJSON(cardValue(cardApprovalID, cardBranch)) + `","style":"primary"}`,
			`{"type":"button","text":{"type":"plain_text","text":"Deny"},"action_id":"decide:deny","value":"` +
				inJSON(cardValue(cardApprovalID, cardBranch)) + `","style":"danger"}`,
			`{"type":"button","text":{"type":"plain_text","text":"Open the room"},"url":"https://rooms.example/r/aaaaaaaa"}`,
			`{"type":"context","elements":[{"type":"mrkdwn","text":"https://rooms.example/r/aaaaaaaa"}]}`,
		} {
			if !strings.Contains(blocks, want) {
				t.Errorf("the card is missing %s\nin %s", want, blocks)
			}
		}
		if n := rig.metrics.count("webhooks", "card_posted"); n != 1 {
			t.Fatalf("webhooks/card_posted counted %d times, want 1", n)
		}

		n := len(rig.posts())
		rig.webhook(waitBody(nil)) // a redelivery: a fresh webhook-id, the same wait
		if len(rig.posts()) != n {
			t.Fatalf("a redelivered wait drew a second card: %+v", rig.posts()[n:])
		}
		u := rig.slack.updatesMade()
		if len(u) != 1 || u[0].channel != "C03" || u[0].ts != p.ts || u[0].text != cardTitle || string(u[0].blocks) != blocks {
			t.Fatalf("the redelivery updated %+v, want the same card %s with the same blocks", u, p.ts)
		}
		if got := rig.metrics.count("webhooks", "card_updated"); got != 1 {
			t.Fatalf("webhooks/card_updated counted %d times, want 1", got)
		}
	})

	// One card per approval, not per thread: a second approval in the same thread is its own card.
	t.Run("a second approval in the same thread", func(t *testing.T) {
		const otherID = "01M4A1B2C3D4E5F6G7H8J9K0MP"
		rig := filedRig(t)
		rig.webhook(waitBody(nil))
		first := rig.lastPost()
		rig.webhook(waitBody(func(m map[string]any) { m["approvalId"] = otherID }))
		second := rig.lastPost()
		if second.ts == first.ts || second.blocks == nil || !strings.Contains(string(second.blocks), otherID) {
			t.Fatalf("a second approval in the thread drew %+v, want a card of its own", second)
		}
		if u := rig.slack.updatesMade(); len(u) != 0 {
			t.Fatalf("a second approval rewrote the first card: %+v", u)
		}
	})

	// A message that carries a card's tag but is not the App's own is not the card: the wait gets its
	// own, rather than rewriting a message the App does not own.
	t.Run("a forged card in the thread", func(t *testing.T) {
		rig := filedRig(t)
		rig.slack.seed(Message{TS: "1729.0700", ThreadTS: pressThread, User: "U02DEF", Text: "not the App's",
			Metadata: metaOf(t, approvalEventType, ApprovalPayload{ApprovalID: cardApprovalID, Class: pressClass, Branch: cardBranch})})
		rig.webhook(waitBody(nil))
		if p := rig.lastPost(); p.blocks == nil || p.text != cardTitle {
			t.Fatalf("the forged card stopped the real one: %+v", p)
		}
		if u := rig.slack.updatesMade(); len(u) != 0 {
			t.Fatalf("the App rewrote a message it does not own: %+v", u)
		}
	})

	// A thread too long to read still gets its card, and says so in the counter: the one downgrade
	// post-or-update makes, because a card it could not find may then be posted twice.
	t.Run("a thread too long to read", func(t *testing.T) {
		rig := filedRig(t)
		rig.slack.threadErr = ErrThreadTooLong
		rig.webhook(waitBody(nil))
		if p := rig.lastPost(); p.blocks == nil || p.text != cardTitle {
			t.Fatalf("a long thread got %+v, want the card anyway", p)
		}
		if n := rig.metrics.count("webhooks", "too_long"); n != 1 {
			t.Fatalf("webhooks/too_long counted %d times, want 1", n)
		}
	})
}

// Review focus 5: a wait whose deadline had already passed when the card is drawn is posted inert —
// the prose and the room link, no button that would press a request the store will refuse. The App
// decides only what it draws: a press on the card posted before the deadline still reaches the
// broker, which owns the fence (D10).
func TestCardIsPostedInertPastItsDeadline(t *testing.T) {
	rig := filedRig(t)
	rig.webhook(waitBody(func(m map[string]any) {
		m["expiresAt"] = time.Unix(1_790_000_000, 0).Add(-time.Minute).UTC().Format(time.RFC3339)
	}))
	p := rig.lastPost()
	if p.blocks == nil {
		t.Fatalf("an expired wait drew today's line, not the card: %q", p.text)
	}
	blocks := string(p.blocks)
	for _, want := range []string{
		`{"type":"header","text":{"type":"plain_text","text":"Approval needed: push to the forge"}}`,
		`*Class*`, `*Branch*`, `*Approval*`, `*Deadline*`,
		"If you approve: the push goes out and the run continues.",
		`"text":"Open the room"`, `"url":"https://rooms.example/r/aaaaaaaa"`,
	} {
		if !strings.Contains(blocks, want) {
			t.Errorf("the inert card is missing %s\nin %s", want, blocks)
		}
	}
	if strings.Contains(blocks, "decide:") {
		t.Fatalf("an expired approval was drawn with live buttons: %s", blocks)
	}
	if n := strings.Count(blocks, `"type":"button"`); n != 1 {
		t.Fatalf("%d buttons on an inert card, want the room link alone: %s", n, blocks)
	}

	// The card posted before the deadline: its press is still the broker's to refuse.
	seedCard(t, rig, cardTS, cardApprovalID)
	if st := rig.interact(pressPayload(t, nil)); st != http.StatusOK {
		t.Fatalf("%d, want 200", st)
	}
	if got := rig.broker.decided(); len(got) != 1 || got[0].Approval != cardApprovalID {
		t.Fatalf("the App became a fence over its own clock: %+v", got)
	}
}

// The card path's own read is the only one a press makes: the thread the answer lands in and the
// message the card is rewritten at come from one conversations.replies, never two.
func TestAPressReadsTheCardOnce(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*appRig)
		reads []string
	}{
		{"a recorded decision", nil, []string{"message"}},
		{"a refusal", func(r *appRig) { r.broker.answerWith("four_eyes") }, []string{"message"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := approvalsRig(t)
			seedCard(t, rig, cardTS, cardApprovalID)
			if tc.setup != nil {
				tc.setup(rig)
			}
			if st := rig.interact(pressPayload(t, nil)); st != http.StatusOK {
				t.Fatalf("%d, want 200", st)
			}
			if got := rig.slack.readsMade(); !slices.Equal(got, tc.reads) {
				t.Fatalf("the press read Slack %v, want %v", got, tc.reads)
			}
		})
	}
	// The card path reads the thread it already knows once, and only when a card is wanted.
	rig := filedRig(t)
	rig.webhook(waitBody(nil))
	if got := rig.slack.readsMade(); !slices.Equal(got, []string{"thread"}) {
		t.Fatalf("drawing a card read Slack %v, want one thread read", got)
	}
}

// ---- the teardown (Task 16) ----

// closeBody is one room.approval_closed delivery: §4's payload, which carries the decision and
// nothing else — no class, no branch, no deadline, no actor. The card it rewrites is found by its
// approval id, and the fields the wait drew come back from the card's own tag.
func closeBody(decision string) string {
	raw, err := json.Marshal(map[string]any{
		"type": "room.approval_closed", "room": cardRoom, "approvalId": cardApprovalID, "decision": decision,
	})
	if err != nil {
		panic(err) // a test's own map of literals
	}
	return string(raw)
}

// D10: room.approval_closed makes the card inert — no buttons, one fixed line — and a redelivery is
// idempotent. A thread too long to read is counted, never fatal.
func TestCardCloseIsInert(t *testing.T) {
	// The four decisions §4 clips to, and the one line each leaves on the card. They are fixed and
	// name nobody: approval_closed carries no actor, so a card that said "approved by @x" would name
	// the wrong person whenever the room page decided it.
	for _, tc := range []struct{ decision, line string }{
		{"approved", "Approved."},
		{"denied", "Denied."},
		{"expired", "The deadline passed."},
		{"superseded", "No longer open."},
	} {
		t.Run("a card closed "+tc.decision, func(t *testing.T) {
			rig := filedRig(t)
			seedCard(t, rig, cardTS, cardApprovalID)
			rig.webhook(closeBody(tc.decision))

			u := rig.slack.updatesMade()
			if len(u) != 1 || u[0].channel != "C03" || u[0].ts != cardTS {
				t.Fatalf("the close updated %+v, want the card %s in C03 once", u, cardTS)
			}
			blocks := string(u[0].blocks)
			for _, want := range []string{
				`{"type":"header","text":{"type":"plain_text","text":"Approval needed: push to the forge"}}`,
				`*Class*\nforge.push`, `*Branch*\n` + cardBranch, `*Approval*\n` + cardApprovalID,
				`{"type":"section","text":{"type":"mrkdwn","text":"` + tc.line + `"}}`,
			} {
				if !strings.Contains(blocks, want) {
					t.Errorf("the closed card is missing %s\nin %s", want, blocks)
				}
			}
			if strings.Contains(blocks, "decide:") {
				t.Fatalf("a closed card kept a deciding button: %s", blocks)
			}
			if strings.Contains(blocks, `"type":"actions"`) {
				t.Fatalf("a closed card kept an actions block: %s", blocks)
			}
			if d := len(rig.posts()); d != 0 {
				t.Fatalf("the close posted %d new messages, want the card rewritten in place: %+v", d, rig.posts())
			}
			if n := rig.metrics.count("webhooks", "card_closed"); n != 1 {
				t.Fatalf("webhooks/card_closed counted %d times, want 1", n)
			}
		})
	}

	// A redelivery under a fresh webhook-id — rig.webhook signs a new evt_<seq>, where webhookReplay
	// re-sends the same id and would prove the delivery dedup instead — rewrites the same card again
	// with the same bytes: the close is idempotent, not a duplicate to suppress.
	t.Run("a redelivery of the close", func(t *testing.T) {
		rig := filedRig(t)
		seedCard(t, rig, cardTS, cardApprovalID)
		rig.webhook(closeBody("approved"))
		rig.webhook(closeBody("approved"))
		u := rig.slack.updatesMade()
		if len(u) != 2 {
			t.Fatalf("the redelivery made %d updates, want 2: %+v", len(u), u)
		}
		if u[1].ts != cardTS || u[1].text != u[0].text || string(u[1].blocks) != string(u[0].blocks) {
			t.Fatalf("the redelivery wrote %+v, want the same card and the same blocks as %+v", u[1], u[0])
		}
		if d := len(rig.posts()); d != 0 {
			t.Fatalf("a redelivered close posted %d new messages: %+v", d, rig.posts())
		}
		if n := rig.metrics.count("webhooks", "card_closed"); n != 2 {
			t.Fatalf("webhooks/card_closed counted %d times, want 2", n)
		}
	})

	// A room that was never filed from Slack has no thread and no card: ignored, as every other
	// delivery for it is.
	t.Run("a room with no thread", func(t *testing.T) {
		rig := newAppRig(t, liveCardChannel())
		seedCard(t, rig, cardTS, cardApprovalID)
		rig.webhook(closeBody("approved"))
		if n := rig.metrics.count("webhooks", "ignored"); n != 1 {
			t.Fatalf("webhooks/ignored counted %d times, want 1", n)
		}
		if u := rig.slack.updatesMade(); len(u) != 0 {
			t.Fatalf("a room with no thread was updated: %+v", u)
		}
	})

	// A card channel whose thread holds no card for that approval: nothing to rewrite, and nothing
	// to post either — the thread already told the wait's story.
	t.Run("no card in the thread", func(t *testing.T) {
		rig := filedRig(t)
		rig.webhook(closeBody("approved"))
		if n := rig.metrics.count("webhooks", "ignored"); n != 1 {
			t.Fatalf("webhooks/ignored counted %d times, want 1", n)
		}
		if u := rig.slack.updatesMade(); len(u) != 0 {
			t.Fatalf("a close with no card was updated: %+v", u)
		}
		if d := len(rig.posts()); d != 0 {
			t.Fatalf("a close with no card posted %d messages: %+v", d, rig.posts())
		}
	})

	// A thread too long to read: the card cannot be found, so nothing is written and the failure is
	// counted — but the delivery is answered 200. A 502 would make the broker retry a card the App
	// cannot rewrite, and three given-up deliveries disable the subscriber.
	t.Run("a thread too long to read", func(t *testing.T) {
		rig := filedRig(t)
		seedCard(t, rig, cardTS, cardApprovalID)
		rig.slack.threadErr = ErrThreadTooLong
		if st := rig.webhookStatus(closeBody("approved"), "signed"); st != http.StatusOK {
			t.Fatalf("a close the App could not draw answered %d, want 200", st)
		}
		if n := rig.metrics.count("webhooks", "error"); n != 1 {
			t.Fatalf("webhooks/error counted %d times, want 1", n)
		}
		if u := rig.slack.updatesMade(); len(u) != 0 {
			t.Fatalf("a thread too long to read was written to: %+v", u)
		}
		if d := len(rig.posts()); d != 0 {
			t.Fatalf("a thread too long to read got %d posts: %+v", d, rig.posts())
		}
	})

	// A channel that draws no card (approvals off) had the wait as a text line, so its close is the
	// thread's own line: the card's absence is not a silent thread.
	t.Run("a channel that draws no card", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2, Notify: []string{"room.approval_closed"}})
		rig.threads.put(cardRoom, Thread{Channel: "C03", TS: pressThread})
		rig.webhook(closeBody("expired"))
		p := rig.lastPost()
		if p.text != "The approval closed: expired. Room: https://rooms.example/r/aaaaaaaa" || p.blocks != nil {
			t.Fatalf("the close's line: %+v", p)
		}
	})
}
