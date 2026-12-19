// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

// The store is the production ActLog.
var _ ActLog = (*store.Store)(nil)

// actLog is an in-memory ActLog with the same fencing rules as the store.
type actLog struct {
	mu      sync.Mutex
	st      store.RoomState
	drafts  []envelope.Draft
	queue   []store.Queued
	reasons []string // ChangeDriver's reasons
	seen    map[string]int
	closed  string
	// closedRoom is the room the last CloseRoom sealed, closeBounded whether its ctx had a
	// deadline; closeErr fails every CloseRoom.
	closedRoom   string
	closeBounded bool
	closeErr     error
	// onRoom moves the room after Room has taken its snapshot, as another
	// replica would between an act's read and its write.
	onRoom     func(*store.RoomState)
	appendErr  error
	appendDup  bool
	queueErr   error
	pendingErr error
	recordErrs int // how many RecordRunRequest calls fail first
	// approvals by id; decisions records each Decide that went through.
	approvals   map[string]store.Approval
	approvalErr error
	decisions   []string
	// forked is each fork's forked_from by new room, forkedRoom the last row asked for.
	forked     map[string]envelope.Event
	forkedRoom store.NewRoom
	forkErr    error
}

// Approval is the store's: one approval, or ErrNoApproval.
func (l *actLog) Approval(_ context.Context, id string) (store.Approval, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.approvalErr != nil {
		return store.Approval{}, l.approvalErr
	}
	a, ok := l.approvals[id]
	if !ok {
		return store.Approval{}, store.ErrNoApproval
	}
	return a, nil
}

// Decide is the store's: the first decision wins, a later one is ErrAlreadyDecided,
// and one on an expired approval ErrApprovalExpired.
func (l *actLog) Decide(_ context.Context, id, decision, by, reason string, d envelope.Draft) (envelope.Event, store.Approval, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.approvals[id]
	switch {
	case !ok:
		return envelope.Event{}, a, store.ErrNoApproval
	case a.State == store.ApprovalExpired:
		return envelope.Event{}, a, store.ErrApprovalExpired
	case a.State != store.ApprovalPending:
		return envelope.Event{}, a, store.ErrAlreadyDecided
	}
	a.State = decision
	l.approvals[id] = a
	l.decisions = append(l.decisions, by+" "+decision+" "+reason)
	d.Type, d.RunID = envelope.ApprovalDecided, a.RunID
	d.Payload = envelope.Must(envelope.ApprovalDecidedPayload{ApprovalID: id, Decision: decision, Reason: reason})
	return l.appendLocked(d), a, nil
}

func (l *actLog) Room(context.Context, string) (store.RoomState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	snapshot := l.st
	if l.onRoom != nil {
		l.onRoom(&l.st)
	}
	return snapshot, nil
}

func (l *actLog) appendLocked(d envelope.Draft) envelope.Event {
	l.drafts = append(l.drafts, d)
	return envelope.Event{Seq: int64(len(l.drafts)), RoomID: d.RoomID}
}

func (l *actLog) Append(_ context.Context, d envelope.Draft) (envelope.Event, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.appendErr != nil {
		return envelope.Event{}, false, l.appendErr
	}
	if l.appendDup {
		return envelope.Event{Seq: max(int64(1), int64(len(l.drafts))), RoomID: d.RoomID}, true, nil
	}
	return l.appendLocked(d), false, nil
}

func (l *actLog) AppendAsDriver(_ context.Context, driver string, epoch int64, d envelope.Draft) (envelope.Event, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if driver != l.st.Driver || epoch != l.st.DriverEpoch {
		return envelope.Event{}, false, store.ErrStaleEpoch
	}
	return l.appendLocked(d), false, nil
}

func (l *actLog) Enqueue(_ context.Context, d envelope.Draft, author, text string) (envelope.Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ev := l.appendLocked(d)
	l.queue = append(l.queue, store.Queued{Ref: ev.Seq, Author: author, Text: text, State: "queued"})
	return ev, nil
}

func (l *actLog) item(ref int64) *store.Queued {
	for i := range l.queue {
		if l.queue[i].Ref == ref && l.queue[i].State == "queued" {
			return &l.queue[i]
		}
	}
	return nil
}

func (l *actLog) PromoteQueued(_ context.Context, _ string, ref int64, driver string, epoch int64, runID string, d envelope.Draft) (envelope.Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if driver != l.st.Driver || epoch != l.st.DriverEpoch {
		return envelope.Event{}, store.ErrStaleEpoch
	}
	q := l.item(ref)
	if q == nil {
		return envelope.Event{}, store.ErrNotQueued
	}
	q.State = "promoted"
	d.Type, d.CausedBy = envelope.Message, &ref
	d.Payload = envelope.Must(envelope.MessagePayload{Kind: envelope.KindChat, Text: q.Text, To: []string{"agent:" + runID},
		Delivery: envelope.DeliverySteering})
	return l.appendLocked(d), nil
}

func (l *actLog) RemoveQueued(_ context.Context, _ string, ref int64, d envelope.Draft) (envelope.Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	q := l.item(ref)
	if q == nil {
		return envelope.Event{}, store.ErrNotQueued
	}
	if q.Author != d.Actor.ID && l.st.Driver != d.Actor.ID {
		return envelope.Event{}, store.ErrNotAuthor
	}
	q.State = "removed"
	d.Type, d.Payload = envelope.StateChanged, envelope.StatePayload("queued_removed", map[string]any{"ref": ref})
	return l.appendLocked(d), nil
}

func (l *actLog) ReplaceQueued(_ context.Context, _ string, ref int64, d envelope.Draft) (envelope.Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.st.Sealed {
		return envelope.Event{}, store.ErrSealed
	}
	q := l.item(ref)
	if q == nil {
		return envelope.Event{}, store.ErrNotQueued
	}
	if q.Author != d.Actor.ID {
		return envelope.Event{}, store.ErrNotAuthor
	}
	var p envelope.MessagePayload
	if json.Unmarshal(d.Payload, &p) != nil || p.Delivery != envelope.DeliveryQueued {
		return envelope.Event{}, store.ErrNotAQueuedMessage
	}
	d.CausedBy = &ref
	ev := l.appendLocked(d)
	q.State = "removed"
	l.queue = append(l.queue, store.Queued{Ref: ev.Seq, Author: d.Actor.ID, Text: p.Text, State: "queued"})
	rm := d
	rm.CausedBy = nil
	rm.Origin = envelope.OriginBroker
	rm.OriginClient = d.OriginClient + ":replace"
	rm.Type = envelope.StateChanged
	rm.Payload = envelope.StatePayload("queued_removed", map[string]any{"ref": ref, "replacedBy": ev.Seq})
	l.appendLocked(rm)
	return ev, nil
}

func (l *actLog) ChangeDriver(_ context.Context, _ string, expect int64, to, reason string, d envelope.Draft) (envelope.Event, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if expect != l.st.DriverEpoch {
		return envelope.Event{}, false, store.ErrStaleEpoch
	}
	if to == l.st.Driver {
		return envelope.Event{}, false, store.ErrInvalidDriver
	}
	l.st.Driver, l.st.DriverEpoch = to, expect+1
	l.reasons = append(l.reasons, reason)
	d.Type = envelope.Driver
	d.Payload = envelope.Must(envelope.DriverPayload{To: to, Epoch: expect + 1, Reason: reason})
	return l.appendLocked(d), false, nil
}

func (l *actLog) DriverSeen(_ context.Context, _, principal string, acted bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = map[string]int{}
	}
	if acted {
		principal += "+acted"
	}
	l.seen[principal]++
	return nil
}

// CloseRoom is the store's: a spent ctx fails it before anything is sealed, as pool.Begin does.
func (l *actLog) CloseRoom(ctx context.Context, roomID, reason string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closeErr != nil {
		return l.closeErr
	}
	_, l.closeBounded = ctx.Deadline()
	l.closed, l.closedRoom = reason, roomID
	return nil
}

// event is draft i as stored, seq i+1.
func event(i int, d envelope.Draft) envelope.Event {
	return envelope.Event{Seq: int64(i + 1), RoomID: d.RoomID, Actor: d.Actor, Type: d.Type, Payload: d.Payload}
}

// BriefSources is the store's: the latest agent handoff and the latest agent
// review_verdict, in seq order.
func (l *actLog) BriefSources(context.Context, string) ([]envelope.Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var handoff, verdict *envelope.Event
	for i, d := range l.drafts {
		if d.Actor.Kind != envelope.ActorAgent {
			continue
		}
		ev := event(i, d)
		var m envelope.MessagePayload
		switch {
		case d.Type == envelope.Handoff:
			handoff = &ev
		case d.Type == envelope.Message && json.Unmarshal(d.Payload, &m) == nil && m.Kind == envelope.KindReviewVerdict:
			verdict = &ev
		}
	}
	var out []envelope.Event
	for _, ev := range []*envelope.Event{handoff, verdict} {
		if ev != nil {
			out = append(out, *ev)
		}
	}
	slices.SortFunc(out, func(a, b envelope.Event) int { return int(a.Seq - b.Seq) })
	return out, nil
}

// PendingRuns is the store's, without the TTL: run_requested records whose run
// no later participant event names.
func (l *actLog) PendingRuns(context.Context, string, time.Duration) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for i, d := range l.drafts {
		var r struct{ Kind, RunID string }
		if d.Type != envelope.StateChanged || json.Unmarshal(d.Payload, &r) != nil || r.Kind != "run_requested" {
			continue
		}
		joined := false
		for _, later := range l.drafts[i+1:] {
			var p envelope.ParticipantPayload
			joined = joined || (later.Type == envelope.Participant && json.Unmarshal(later.Payload, &p) == nil && p.Principal == "agent:"+r.RunID)
		}
		if !joined {
			out = append(out, r.RunID)
		}
	}
	return out, l.pendingErr
}

func (l *actLog) Queue(context.Context, string) ([]store.Queued, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []store.Queued
	for _, q := range l.queue {
		if q.State == "queued" {
			out = append(out, q)
		}
	}
	return out, l.queueErr
}

func (l *actLog) Stored(_ context.Context, d envelope.Draft) (envelope.Event, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, s := range l.drafts {
		if s.OriginClient == d.OriginClient && s.OriginSeq == d.OriginSeq {
			return envelope.Event{Seq: int64(i + 1), RoomID: s.RoomID, Type: s.Type, Payload: s.Payload}, true, nil
		}
	}
	return envelope.Event{}, false, nil
}

func (l *actLog) RecordRunRequest(_ context.Context, d envelope.Draft, runID string, refs []int64, fields map[string]any) (envelope.Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.recordErrs > 0 {
		l.recordErrs--
		return envelope.Event{}, errors.New("conn reset")
	}
	consumed := []int64{}
	for _, ref := range refs {
		if q := l.item(ref); q != nil {
			q.State = "consumed"
			consumed = append(consumed, ref)
		}
	}
	f := map[string]any{"runId": runID, "consumed": consumed}
	for k, v := range fields {
		f[k] = v
	}
	d.Type, d.Payload = envelope.StateChanged, envelope.StatePayload("run_requested", f)
	return l.appendLocked(d), nil
}

func (l *actLog) last() envelope.Draft {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.drafts[len(l.drafts)-1]
}

// testRedactor redacts the word SECRET, anywhere in a payload.
type testRedactor struct{}

func (testRedactor) Payload(_ context.Context, raw json.RawMessage) (json.RawMessage, []string, error) {
	if !bytes.Contains(raw, []byte("SECRET")) {
		return raw, nil, nil
	}
	return bytes.ReplaceAll(raw, []byte("SECRET"), []byte("[REDACTED:test]")), []string{"test"}, nil
}

func fixture(driver string) (*Actor, *actLog, *v1alpha1.Room) {
	room := &v1alpha1.Room{ObjectMeta: metav1.ObjectMeta{Name: "3kq7x2ma", Namespace: "agent-system"},
		Spec: v1alpha1.RoomSpec{Owner: "human:own", Driver: "system:factory", DataClass: "public", Repository: "Smana/cloud-native-ref",
			Members: []v1alpha1.Member{{Principal: "human:col", Role: "collaborator"}, {Principal: "human:two", Role: "collaborator"}}}}
	w := runwatch.New(runwatch.DefaultKind)
	w.Upsert(context.Background(), &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "run-7f3cq2xz", "namespace": "agents"},
		"spec":     map[string]any{"roomRef": "3kq7x2ma", "role": "implementer"},
		"status":   map[string]any{"phase": "Running"}}})
	log := &actLog{st: store.RoomState{ID: "3kq7x2ma", Driver: driver, DriverEpoch: 7, FallbackDriver: "system:factory"}}
	return &Actor{Log: log, Runs: w, Groups: groups, Redactor: testRedactor{}}, log, room
}

func act(a *Actor, room *v1alpha1.Room, who string, seq int64, epoch *int64, action Action) wire.ServerFrame {
	raw, _ := json.Marshal(action)
	p := authn.Principal{Kind: envelope.ActorHuman, ID: who, Groups: []string{"agents-member"}}
	return a.Handle(context.Background(), p, true, "s1", room, wire.ClientFrame{Type: "act", ClientSeq: seq, Action: raw, DriverEpoch: epoch})
}

// Only the broker's chat routes record a proof word on a message (v5 §3.1): a room act that sends
// one is a bad action, and nothing is appended.
func TestARoomActCarriesNoProofWord(t *testing.T) {
	a, log, room := fixture("human:own")
	for i, raw := range []string{`{"kind":"message","text":"hi","delivery":"none","proof":"signed"}`,
		`{"kind":"message","text":"hi","delivery":"queued","Proof":"unsigned"}`} {
		p := authn.Principal{Kind: envelope.ActorHuman, ID: "human:own", Groups: []string{"agents-member"}}
		f := a.Handle(context.Background(), p, true, "s1", room, wire.ClientFrame{Type: "act", ClientSeq: int64(i + 1), Action: []byte(raw)})
		if f.Rejected != rejectBadAction {
			t.Fatalf("%s: %+v", raw, f)
		}
	}
	if n := len(log.drafts); n != 0 {
		t.Fatalf("appended %d", n)
	}
}

// SC-3: only the driver steers; after driver_give it is accepted; driver{epoch n+1}.
func TestOnlyTheDriverSteers(t *testing.T) {
	a, log, room := fixture("human:own")
	e7 := int64(7)
	steer := Action{Kind: "message", Text: "use the v2 API", Delivery: "steering"}
	if f := act(a, room, "human:col", 1, &e7, steer); f.Rejected != "not_permitted" {
		t.Fatalf("collaborator steering: %+v", f)
	}
	if f := act(a, room, "human:own", 1, &e7, Action{Kind: "driver_give", To: "human:col"}); f.Rejected != "" {
		t.Fatalf("give: %+v", f)
	}
	if log.st.Driver != "human:col" || log.st.DriverEpoch != 8 {
		t.Fatalf("driver{epoch n+1}: %+v", log.st)
	}
	if f := act(a, room, "human:col", 2, &e7, steer); f.Rejected != "stale_epoch" {
		t.Fatalf("an old epoch is fenced: %+v", f)
	}
	e8 := int64(8)
	if f := act(a, room, "human:col", 3, &e8, steer); f.Rejected != "" || f.Seq == 0 {
		t.Fatalf("the new driver steers: %+v", f)
	}
	var p envelope.MessagePayload
	_ = json.Unmarshal(log.drafts[len(log.drafts)-1].Payload, &p)
	if p.Delivery != envelope.DeliverySteering || len(p.To) != 1 || p.To[0] != "agent:7f3cq2xz" {
		t.Fatalf("steering is addressed to the running run: %+v", p)
	}
}

func TestASystemHolderYieldsAtOnce(t *testing.T) {
	a, log, room := fixture("system:factory")
	if f := act(a, room, "human:col", 1, nil, Action{Kind: "driver_request"}); f.Rejected != "" || log.st.Driver != "human:col" {
		t.Fatalf("%+v %+v", f, log.st)
	}
}

// A human holder does not yield: the request is recorded for them to answer.
func TestAHumanHolderIsAsked(t *testing.T) {
	a, log, room := fixture("human:own")
	if f := act(a, room, "human:col", 1, nil, Action{Kind: "driver_request"}); f.Rejected != "" || log.st.Driver != "human:own" {
		t.Fatalf("%+v %+v", f, log.st)
	}
	if d := log.last(); d.Type != envelope.StateChanged || string(d.Payload) != `{"by":"human:col","holder":"human:own","kind":"driver_request"}` {
		t.Fatalf("%s %s", d.Type, d.Payload)
	}
}

func TestQueueAndPromote(t *testing.T) {
	a, log, room := fixture("human:own")
	if f := act(a, room, "human:col", 1, nil, Action{Kind: "message", Text: "address L42", Delivery: "queued"}); f.Rejected != "" {
		t.Fatalf("queue: %+v", f)
	}
	e7 := int64(7)
	if f := act(a, room, "human:col", 2, &e7, Action{Kind: "promote_queued", Ref: 1}); f.Rejected != "not_permitted" {
		t.Fatalf("only the driver promotes: %+v", f)
	}
	if f := act(a, room, "human:own", 1, &e7, Action{Kind: "promote_queued", Ref: 1}); f.Rejected != "" || log.queue[0].State != "promoted" {
		t.Fatalf("promote: %+v %+v", f, log.queue)
	}
}

// Ruling P18: from a CLI session (maku), nobody steers, interrupts, promotes,
// moves the driver token or decides, whatever their standing; they read, chat,
// queue and fork. Each refused act is accepted from the web UI, so only the
// web-UI gate refuses it.
func TestCLISessionsNeverSteer(t *testing.T) {
	e7 := int64(7)
	owner := func(*testing.T) (*Actor, *v1alpha1.Room) { a, _, room := fixture("human:own"); return a, room }
	sysHeld := func(*testing.T) (*Actor, *v1alpha1.Room) { a, _, room := fixture("system:factory"); return a, room }
	held := func(*testing.T) (*Actor, *v1alpha1.Room) { a, _, room := fixture("human:col"); return a, room }
	queued := func(t *testing.T) (*Actor, *v1alpha1.Room) {
		a, _, room := fixture("human:own")
		if f := act(a, room, "human:col", 1, nil, Action{Kind: "message", Text: "later", Delivery: "queued"}); f.Rejected != "" {
			t.Fatal(f)
		}
		return a, room
	}
	approval := func(*testing.T) (*Actor, *v1alpha1.Room) {
		a, log, room := fixture("human:own")
		log.approvals = map[string]store.Approval{"ap1": {ID: "ap1", RoomID: room.Name, State: store.ApprovalPending}}
		return a, room
	}
	forkable := func(t *testing.T) (*Actor, *v1alpha1.Room) { a, _, room, _ := forkFixture(t, nil); return a, room }
	cases := []struct {
		name    string
		setup   func(*testing.T) (*Actor, *v1alpha1.Room)
		who     string
		epoch   *int64
		action  Action
		refused bool
	}{
		{"steer", owner, "human:own", &e7, Action{Kind: "message", Text: "now", Delivery: "steering"}, true},
		{"steer now", sysHeld, "human:col", nil, Action{Kind: "steer_now", Text: "wrong file"}, true},
		{"interrupt", owner, "human:own", &e7, Action{Kind: "interrupt"}, true},
		{"promote a queued message", queued, "human:own", &e7, Action{Kind: "promote_queued", Ref: 1}, true},
		{"give the token", owner, "human:own", &e7, Action{Kind: "driver_give", To: "human:col"}, true},
		{"take the token", held, "human:own", nil, Action{Kind: "driver_take", Reason: "mine"}, true},
		{"ask for the token", owner, "human:col", nil, Action{Kind: "driver_request"}, true},
		{"decide", approval, "human:own", nil, Action{Kind: "decide", ApprovalID: "ap1", Decision: "approved"}, true},
		{"chat", owner, "human:col", nil, Action{Kind: "message", Text: "hi", Delivery: "none"}, false},
		{"queue", owner, "human:col", nil, Action{Kind: "message", Text: "later", Delivery: "queued"}, false},
		{"fork", forkable, "human:col", nil, Action{Kind: "fork", Seq: 1}, false},
	}
	for _, c := range cases {
		send := func(web bool) wire.ServerFrame {
			a, room := c.setup(t)
			raw, _ := json.Marshal(c.action)
			p := authn.Principal{Kind: envelope.ActorHuman, ID: c.who, Groups: []string{"agents-member"}}
			return a.Handle(context.Background(), p, web, "s1", room, wire.ClientFrame{Type: "act", ClientSeq: 7, Action: raw, DriverEpoch: c.epoch})
		}
		t.Run(c.name, func(t *testing.T) {
			if f := send(true); c.refused && f.Rejected != "" {
				t.Fatalf("refused from the web UI too, so the case does not isolate the gate: %+v", f)
			}
			want := ""
			if c.refused {
				want = "not_permitted"
			}
			if f := send(false); f.Rejected != want {
				t.Fatalf("from maku: %+v, want %q", f, want)
			}
		})
	}
}

// §4: every human text is redacted before it is stored, the queue row included.
func TestActsRedactBeforeAppend(t *testing.T) {
	a, log, room := fixture("human:own")
	if f := act(a, room, "human:col", 1, nil, Action{Kind: "message", Text: "token SECRET", Delivery: "none"}); f.Rejected != "" {
		t.Fatalf("%+v", f)
	}
	if d := log.last(); !strings.Contains(string(d.Payload), "[REDACTED:test]") || strings.Contains(string(d.Payload), "SECRET") ||
		len(d.Redactions) != 1 {
		t.Fatalf("chat %s %v", d.Payload, d.Redactions)
	}
	if f := act(a, room, "human:col", 2, nil, Action{Kind: "message", Text: "later SECRET", Delivery: "queued"}); f.Rejected != "" {
		t.Fatalf("%+v", f)
	}
	if q := log.queue[0]; q.Text != "later [REDACTED:test]" || q.Author != "human:col" {
		t.Fatalf("queue row %+v", q)
	}
	a.Redactor = nil
	if f := act(a, room, "human:col", 3, nil, Action{Kind: "message", Text: "x", Delivery: "none"}); f.Rejected != "log_unavailable" {
		t.Fatalf("nothing is stored unredacted: %+v", f)
	}
}

func TestSteeringNeedsARunningRun(t *testing.T) {
	a, _, room := fixture("human:own")
	a.Runs = runwatch.New(runwatch.DefaultKind)
	e7 := int64(7)
	for _, action := range []Action{{Kind: "message", Text: "now", Delivery: "steering"}, {Kind: "interrupt"},
		{Kind: "promote_queued", Ref: 1}} {
		if f := act(a, room, "human:own", 1, &e7, action); f.Rejected != "no_running_run" {
			t.Fatalf("%s: %+v", action.Kind, f)
		}
	}
}

func TestInterruptNamesTheRunningRun(t *testing.T) {
	a, log, room := fixture("human:own")
	e7 := int64(7)
	if f := act(a, room, "human:own", 1, &e7, Action{Kind: "interrupt"}); f.Rejected != "" {
		t.Fatalf("%+v", f)
	}
	if d := log.last(); string(d.Payload) != `{"kind":"interrupt","runId":"7f3cq2xz"}` {
		t.Fatalf("%s", d.Payload)
	}
	if log.seen["human:own+acted"] != 1 {
		t.Fatalf("the driver's action is its lease: %v", log.seen)
	}
}

// The token goes to a collaborator or better, or back to the room's system holder.
func TestDriverGiveTargets(t *testing.T) {
	e7 := int64(7)
	for _, c := range []struct{ to, want string }{
		{"human:stranger", "bad_action"}, {"system:elsewhere", "bad_action"}, {"agent:7f3cq2xz", "bad_action"},
		{"human:own", "bad_action"}, // the holder already
		{"system:factory", ""}, {"human:two", ""},
	} {
		a, _, room := fixture("human:own")
		if f := act(a, room, "human:own", 1, &e7, Action{Kind: "driver_give", To: c.to}); f.Rejected != c.want {
			t.Fatalf("give to %s: %+v", c.to, f)
		}
	}
}

func TestDriverTakeNeedsAReason(t *testing.T) {
	a, log, room := fixture("human:col")
	for _, why := range []string{"", "   ", strings.Repeat("x", maxReason+1)} {
		if f := act(a, room, "human:own", 1, nil, Action{Kind: "driver_take", Reason: why}); f.Rejected != "bad_action" {
			t.Fatalf("reason %q: %+v", why, f)
		}
	}
	if f := act(a, room, "human:col", 1, nil, Action{Kind: "driver_take", Reason: "mine"}); f.Rejected != "not_permitted" {
		t.Fatalf("a collaborator takes: %+v", f)
	}
	if f := act(a, room, "human:own", 2, nil, Action{Kind: "driver_take", Reason: "stuck on SECRET"}); f.Rejected != "" {
		t.Fatalf("%+v", f)
	}
	if log.st.Driver != "human:own" || log.reasons[0] != "taken: stuck on [REDACTED:test]" || len(log.last().Redactions) != 1 {
		t.Fatalf("%+v %v %v", log.st, log.reasons, log.last().Redactions)
	}
}

// §2: the author or the driver removes a queued message.
func TestRemoveQueued(t *testing.T) {
	a, _, room := fixture("human:own")
	if f := act(a, room, "human:col", 1, nil, Action{Kind: "message", Text: "maybe", Delivery: "queued"}); f.Rejected != "" {
		t.Fatalf("%+v", f)
	}
	if f := act(a, room, "human:two", 1, nil, Action{Kind: "remove_queued", Ref: 1}); f.Rejected != "not_permitted" {
		t.Fatalf("another collaborator: %+v", f)
	}
	if f := act(a, room, "human:col", 2, nil, Action{Kind: "remove_queued", Ref: 1}); f.Rejected != "" {
		t.Fatalf("the author: %+v", f)
	}
	if f := act(a, room, "human:own", 1, nil, Action{Kind: "remove_queued", Ref: 1}); f.Rejected != "not_queued" {
		t.Fatalf("already removed: %+v", f)
	}
}

func TestReplaceQueued(t *testing.T) {
	a, log, room := fixture("human:own")
	log.queue = []store.Queued{{Ref: 9, Author: "human:col", Text: "typo", State: "queued"}}
	// Another collaborator or even the driver cannot rewrite someone else's note (D8).
	if f := act(a, room, "human:two", 1, nil, Action{Kind: "replace_queued", Ref: 9, Text: "nope"}); f.Rejected != "not_permitted" {
		t.Fatalf("another collaborator: %+v", f)
	}
	if f := act(a, room, "human:own", 1, nil, Action{Kind: "replace_queued", Ref: 9, Text: "nope"}); f.Rejected != "not_permitted" {
		t.Fatalf("driver editing another's note: %+v", f)
	}
	// Blank text or invalid ref is bad_action.
	if f := act(a, room, "human:col", 1, nil, Action{Kind: "replace_queued", Ref: 9, Text: "  "}); f.Rejected != "bad_action" {
		t.Fatalf("blank text: %+v", f)
	}
	if f := act(a, room, "human:col", 2, nil, Action{Kind: "replace_queued", Ref: 0, Text: "fixed"}); f.Rejected != "bad_action" {
		t.Fatalf("zero ref: %+v", f)
	}
	// Author edits in place.
	f := act(a, room, "human:col", 3, nil, Action{Kind: "replace_queued", Ref: 9, Text: "fixed"})
	if f.Rejected != "" || f.Seq < 1 {
		t.Fatalf("author replace: %+v", f)
	}
	// Old ref is no longer queued.
	if f := act(a, room, "human:col", 4, nil, Action{Kind: "replace_queued", Ref: 9, Text: "again"}); f.Rejected != "not_queued" {
		t.Fatalf("already replaced: %+v", f)
	}
	// Queue holds only the new note.
	q, _ := log.Queue(t.Context(), room.Name)
	if len(q) != 1 || q[0].Ref != f.Seq || q[0].Text != "fixed" {
		t.Fatalf("queue = %+v", q)
	}
}

func TestMalformedActs(t *testing.T) {
	a, _, room := fixture("human:own")
	var got []string
	a.OnReject = func(_ context.Context, r string) { got = append(got, r) }
	for _, c := range []struct {
		name   string
		seq    int64
		action Action
	}{
		{"no clientSeq", 0, Action{Kind: "message", Text: "x", Delivery: "none"}},
		{"an unknown kind", 1, Action{Kind: "teleport"}},
		{"an unknown delivery", 2, Action{Kind: "message", Text: "x", Delivery: "shouted"}},
		{"an empty message", 3, Action{Kind: "message", Text: " ", Delivery: "none"}},
		{"an oversize message", 4, Action{Kind: "message", Text: strings.Repeat("x", envelope.MaxHumanMessage+1), Delivery: "none"}},
	} {
		if f := act(a, room, "human:col", c.seq, nil, c.action); f.Rejected != "bad_action" {
			t.Fatalf("%s: %+v", c.name, f)
		}
	}
	if len(got) != 5 || got[0] != "bad_action" {
		t.Fatalf("rejections counted: %v", got)
	}
}

func TestActsAreRateLimited(t *testing.T) {
	a, _, room := fixture("human:own")
	limited := 0
	for i := range int64(25) {
		if f := act(a, room, "human:col", i+1, nil, Action{Kind: "message", Text: "x", Delivery: "none"}); f.Rejected == "rate_limited" {
			limited++
		}
	}
	if limited == 0 || limited > 5 {
		t.Fatalf("burst 20: %d of 25 limited", limited)
	}
}

func TestInviteAndClose(t *testing.T) {
	a, log, room := fixture("human:own")
	s := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	a.Rooms = fake.NewClientBuilder().WithScheme(s).WithObjects(room).Build()
	invite := Action{Kind: "invite", Principal: "human:new", MemberRole: "collaborator", Approver: true}
	if f := act(a, room, "human:col", 1, nil, invite); f.Rejected != "not_permitted" {
		t.Fatalf("only the owner invites: %+v", f)
	}
	for _, bad := range []Action{{Kind: "invite", Principal: "system:x", MemberRole: "watcher"},
		{Kind: "invite", Principal: "human:new", MemberRole: "admin"}} {
		if f := act(a, room, "human:own", 1, nil, bad); f.Rejected != "bad_action" {
			t.Fatalf("%+v: %+v", bad, f)
		}
	}
	read := &v1alpha1.Room{} // as the WebSocket reads it before each act
	if err := a.Rooms.Get(context.Background(), client.ObjectKeyFromObject(room), read); err != nil {
		t.Fatal(err)
	}
	if f := act(a, read, "human:own", 2, nil, invite); f.Rejected != "" {
		t.Fatalf("%+v", f)
	}
	fresh := &v1alpha1.Room{}
	if err := a.Rooms.Get(context.Background(), client.ObjectKeyFromObject(room), fresh); err != nil {
		t.Fatal(err)
	}
	if m := fresh.Spec.Members; len(m) != 3 || m[2] != (v1alpha1.Member{Principal: "human:new", Role: "collaborator", Approver: true}) {
		t.Fatalf("members %+v", m)
	}
	if d := log.last(); d.Type != envelope.Participant {
		t.Fatalf("%+v", d)
	}
	if f := act(a, read, "human:own", 3, nil, invite); f.Rejected != "conflict" {
		t.Fatalf("an invite on a stale Room: %+v", f)
	}
	if f := act(a, room, "human:own", 4, nil, Action{Kind: "close"}); f.Rejected != "" || log.closed != "closed by human:own" {
		t.Fatalf("%+v %q", f, log.closed)
	}
}

// D16: invite accepts @<github-login>, resolves it to human:<sub> via ResolveGitHubLogin, refuses
// unlinked or failed lookups with closed codes, and keeps raw human:<sub> working.
func TestInviteByGitHubLogin(t *testing.T) {
	a, log, room := fixture("human:own")
	read := rooms(t, a, room, nil)
	a.ResolveGitHubLogin = func(_ context.Context, repo, login string) (string, string) {
		if repo != room.Spec.Repository {
			t.Errorf("repo = %q, want %q", repo, room.Spec.Repository)
		}
		switch login {
		case "bob":
			return "human:sub-bob", ""
		case "ghost":
			return "", slackNotLinked
		case "boom":
			return "", reasonAccessUnverified
		default:
			return "", slackNotLinked
		}
	}

	// A GitHub-derived Collaborator (non-owner) cannot invite by @login; invite stays owner-only.
	a.Standing = func(_ context.Context, _ *v1alpha1.Room, p authn.Principal) (policy.GitHubStanding, error) {
		if p.ID == "human:writer" {
			return policy.GitHubStanding{Login: "writer", CanRead: true, CanWrite: true}, nil
		}
		return policy.GitHubStanding{}, nil
	}
	if f := act(a, read, "human:writer", 1, nil, Action{Kind: "invite", Principal: "@bob", MemberRole: "collaborator"}); f.Rejected != rejectNotPermitted {
		t.Fatalf("GitHub-derived collaborator inviting @bob: %+v, want %s", f, rejectNotPermitted)
	}

	// Malformed @ logins and bad roles are rejected as bad_action without calling the resolver.
	for _, bad := range []Action{
		{Kind: "invite", Principal: "@", MemberRole: "collaborator"},
		{Kind: "invite", Principal: "@bad/login", MemberRole: "collaborator"},
		{Kind: "invite", Principal: "@-bad", MemberRole: "collaborator"},
		{Kind: "invite", Principal: "@bob", MemberRole: "admin"},
	} {
		if f := act(a, read, "human:own", 1, nil, bad); f.Rejected != rejectBadAction {
			t.Fatalf("%+v: got %+v, want %s", bad, f, rejectBadAction)
		}
	}

	// Unlinked GitHub user returns not_linked; lookup error returns access_unverified.
	if f := act(a, read, "human:own", 2, nil, Action{Kind: "invite", Principal: "@ghost", MemberRole: "collaborator"}); f.Rejected != slackNotLinked {
		t.Fatalf("unlinked @ghost: %+v, want %s", f, slackNotLinked)
	}
	if f := act(a, read, "human:own", 3, nil, Action{Kind: "invite", Principal: "@boom", MemberRole: "collaborator"}); f.Rejected != reasonAccessUnverified {
		t.Fatalf("errored @boom: %+v, want %s", f, reasonAccessUnverified)
	}

	// Linked GitHub user @bob resolves to human:sub-bob in Room.Spec.Members and participant event.
	if f := act(a, read, "human:own", 4, nil, Action{Kind: "invite", Principal: "@bob", MemberRole: "collaborator", Approver: true}); f.Rejected != "" {
		t.Fatalf("invite @bob: %+v", f)
	}
	m := members(t, a, room)
	if len(m) != 3 || m[2] != (v1alpha1.Member{Principal: "human:sub-bob", Role: "collaborator", Approver: true}) {
		t.Fatalf("members = %+v", m)
	}
	var pp envelope.ParticipantPayload
	if err := json.Unmarshal(log.last().Payload, &pp); err != nil || pp.Principal != "human:sub-bob" || pp.Role != "collaborator" || !pp.Approver {
		t.Fatalf("participant payload = %+v (err=%v)", pp, err)
	}

	// Raw human:<sub> keeps working alongside @login.
	fresh := &v1alpha1.Room{}
	if err := a.Rooms.Get(t.Context(), client.ObjectKeyFromObject(room), fresh); err != nil {
		t.Fatal(err)
	}
	if f := act(a, fresh, "human:own", 5, nil, Action{Kind: "invite", Principal: "human:raw-sub", MemberRole: "watcher"}); f.Rejected != "" {
		t.Fatalf("invite human:raw-sub: %+v", f)
	}
	if m := members(t, a, room); len(m) != 4 || m[3] != (v1alpha1.Member{Principal: "human:raw-sub", Role: "watcher"}) {
		t.Fatalf("members after raw invite = %+v", m)
	}
}

// D16 end-to-end: Server.Routes wires Actor.ResolveGitHubLogin from Identity.UserID and
// GitHubLink.Store.SubByGitHubID, resolving @bob on a live WebSocket invite and failing closed.
func TestServerInviteByGitHubLoginEndToEnd(t *testing.T) {
	ghStore := &memGitHub{
		links: map[string]store.GitHubLink{
			"sub-bob": {Sub: "sub-bob", GitHubID: 4242, Login: "bob"},
		},
	}
	actL := &actLog{st: store.RoomState{ID: roomID, Driver: "human:own", DriverEpoch: 1}}
	room := repoRoom(roomID, "Smana/a")
	room.Spec.Owner = "human:own"
	room.Spec.Driver = "human:own"
	rc := roomClient(t, room)
	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Rooms = rc
		s.Actor = &Actor{Log: actL, Runs: s.Runs, Groups: groups, Redactor: testRedactor{}, Rooms: rc}
		s.GitHubLink = &GitHubLinker{Store: ghStore, WebOrigin: "https://github.com"}
		s.Identity.IDOf = func(_ context.Context, repo, login string) (int64, error) {
			if repo != "Smana/a" {
				return 0, errors.New("wrong repo")
			}
			switch login {
			case "bob":
				return 4242, nil
			case "unlinked":
				return 9999, nil
			case "ghost":
				return 0, nil
			case "boom":
				return 0, errors.New("github down")
			}
			return 0, nil
		}
	})

	c, _, err := connect(t, e, header("own"))
	if err != nil {
		t.Fatal(err)
	}
	send(t, c, hello(nil, 0))
	for range 12 { // state + sync + 10 events
		read(t, c)
	}
	invite := func(seq int64, principal string) wire.ServerFrame {
		t.Helper()
		raw, _ := json.Marshal(Action{Kind: "invite", Principal: principal, MemberRole: "collaborator", Approver: true})
		send(t, c, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: seq, Action: raw})
		return ack(t, c)
	}
	if f := invite(1, "@ghost"); f.Rejected != slackNotLinked {
		t.Fatalf("@ghost: %+v, want %s", f, slackNotLinked)
	}
	if f := invite(2, "@unlinked"); f.Rejected != slackNotLinked {
		t.Fatalf("@unlinked: %+v, want %s", f, slackNotLinked)
	}
	if f := invite(3, "@boom"); f.Rejected != reasonAccessUnverified {
		t.Fatalf("@boom: %+v, want %s", f, reasonAccessUnverified)
	}
	if f := invite(4, "@bob"); f.Rejected != "" {
		t.Fatalf("@bob: %+v", f)
	}
	got := &v1alpha1.Room{}
	if err := rc.Get(t.Context(), client.ObjectKeyFromObject(room), got); err != nil {
		t.Fatal(err)
	}
	if len(got.Spec.Members) != 1 || got.Spec.Members[0] != (v1alpha1.Member{Principal: "human:sub-bob", Role: "collaborator", Approver: true}) {
		t.Fatalf("room members = %+v", got.Spec.Members)
	}
}

// Review 4.2 I1, §2: the token moved on another replica between the act's read and
// its write. The store's fence, not the snapshot, decides.
func TestTheStoreFencesARacedToken(t *testing.T) {
	a, log, room := fixture("human:own")
	log.onRoom = func(st *store.RoomState) { st.Driver, st.DriverEpoch = "human:col", 8 }
	e7 := int64(7)
	for i, action := range []Action{{Kind: "message", Text: "x", Delivery: "steering"}, {Kind: "interrupt"}} {
		log.st.Driver, log.st.DriverEpoch = "human:own", 7
		if f := act(a, room, "human:own", int64(i+1), &e7, action); f.Rejected != "stale_epoch" {
			t.Fatalf("%s after the token moved: %+v", action.Kind, f)
		}
	}
	if len(log.drafts) != 0 {
		t.Fatalf("a fenced action was appended: %+v", log.drafts)
	}
}

// §2: a give carries the epoch it was decided on.
func TestDriverGiveIsFenced(t *testing.T) {
	a, log, room := fixture("human:own")
	e6 := int64(6)
	for _, epoch := range []*int64{&e6, nil} {
		if f := act(a, room, "human:own", 1, epoch, Action{Kind: "driver_give", To: "human:col"}); f.Rejected != "stale_epoch" {
			t.Fatalf("epoch %v: %+v", epoch, f)
		}
	}
	if log.st.Driver != "human:own" || log.st.DriverEpoch != 7 {
		t.Fatalf("%+v", log.st)
	}
}

// Review 4.2 M4: the store's ErrKeyConflict, a clientSeq reused for another action.
func TestAReusedClientSeqIsABadAction(t *testing.T) {
	a, log, room := fixture("human:own")
	log.appendErr = fmt.Errorf("store: append to room 3kq7x2ma: %w", store.ErrKeyConflict)
	if f := act(a, room, "human:col", 1, nil, Action{Kind: "message", Text: "x", Delivery: "none"}); f.Rejected != "bad_action" {
		t.Fatalf("%+v", f)
	}
}

// rooms serves room from a fake API server and returns it as read back, with its
// resourceVersion, as the WebSocket reads it before each act.
func rooms(t *testing.T, a *Actor, room *v1alpha1.Room, funcs *interceptor.Funcs) *v1alpha1.Room {
	t.Helper()
	s := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	b := fake.NewClientBuilder().WithScheme(s).WithObjects(room)
	if funcs != nil {
		b = b.WithInterceptorFuncs(*funcs)
	}
	a.Rooms = b.Build()
	read := &v1alpha1.Room{}
	if err := a.Rooms.Get(context.Background(), client.ObjectKeyFromObject(room), read); err != nil {
		t.Fatal(err)
	}
	return read
}

func members(t *testing.T, a *Actor, room *v1alpha1.Room) []v1alpha1.Member {
	t.Helper()
	fresh := &v1alpha1.Room{}
	if err := a.Rooms.Get(context.Background(), client.ObjectKeyFromObject(room), fresh); err != nil {
		t.Fatal(err)
	}
	return fresh.Spec.Members
}

// Review 4.2 M2: nothing is written to a sealed room, the Room CR included.
func TestASealedRoomTakesNoAction(t *testing.T) {
	a, log, room := fixture("human:own")
	read := rooms(t, a, room, nil)
	log.st.Sealed = true
	if f := act(a, read, "human:own", 1, nil, Action{Kind: "invite", Principal: "human:new", MemberRole: "watcher"}); f.Rejected != "sealed" {
		t.Fatalf("invite: %+v", f)
	}
	if m := members(t, a, room); len(m) != 2 {
		t.Fatalf("the Room changed: %+v", m)
	}
	if f := act(a, read, "human:col", 1, nil, Action{Kind: "message", Text: "x", Delivery: "none"}); f.Rejected != "sealed" || len(log.drafts) != 0 {
		t.Fatalf("chat: %+v", f)
	}
}

// Review 4.2 M3: only a conflict asks for a retry.
func TestInviteUpdateErrors(t *testing.T) {
	gk := schema.GroupKind{Group: "maku.ogenki.io", Kind: "Room"}
	for _, c := range []struct {
		err  error
		want string
	}{
		{apierrors.NewConflict(schema.GroupResource{Group: gk.Group, Resource: "rooms"}, "3kq7x2ma", errors.New("changed")), "conflict"},
		{apierrors.NewInvalid(gk, "3kq7x2ma", field.ErrorList{field.TooMany(field.NewPath("spec", "members"), 21, 20)}), "bad_action"},
		{apierrors.NewForbidden(schema.GroupResource{Group: gk.Group, Resource: "rooms"}, "3kq7x2ma", errors.New("rbac")), "log_unavailable"},
	} {
		a, _, room := fixture("human:own")
		read := rooms(t, a, room, &interceptor.Funcs{Update: func(context.Context, client.WithWatch, client.Object, ...client.UpdateOption) error {
			return c.err
		}})
		if f := act(a, read, "human:own", 1, nil, Action{Kind: "invite", Principal: "human:new", MemberRole: "watcher"}); f.Rejected != c.want {
			t.Fatalf("%v: %+v", c.err, f)
		}
	}
}

// Review 4.2 M5: the CRD's 20 members; a member's role still changes at the cap.
func TestInviteCapsMembers(t *testing.T) {
	a, _, room := fixture("human:own")
	for i := range 18 {
		room.Spec.Members = append(room.Spec.Members, v1alpha1.Member{Principal: fmt.Sprintf("human:m%02d", i), Role: "watcher"})
	}
	read := rooms(t, a, room, nil)
	if f := act(a, read, "human:own", 1, nil, Action{Kind: "invite", Principal: "human:new", MemberRole: "watcher"}); f.Rejected != "bad_action" {
		t.Fatalf("a 21st member: %+v", f)
	}
	if f := act(a, read, "human:own", 2, nil, Action{Kind: "invite", Principal: "human:m00", MemberRole: "collaborator"}); f.Rejected != "" {
		t.Fatalf("a role change at the cap: %+v", f)
	}
	if m := members(t, a, room); len(m) != 20 || m[19] != (v1alpha1.Member{Principal: "human:m00", Role: "collaborator"}) {
		t.Fatalf("%+v", m)
	}
}

// Review 4.2 M6: the token stays with a collaborator or better.
func TestInviteNeverDemotesTheDriver(t *testing.T) {
	a, _, room := fixture("human:col")
	read := rooms(t, a, room, nil)
	if f := act(a, read, "human:own", 1, nil, Action{Kind: "invite", Principal: "human:col", MemberRole: "watcher"}); f.Rejected != "bad_action" {
		t.Fatalf("the holder demoted: %+v", f)
	}
	if f := act(a, read, "human:own", 2, nil, Action{Kind: "invite", Principal: "human:two", MemberRole: "watcher"}); f.Rejected != "" {
		t.Fatalf("another member demoted: %+v", f)
	}
}

// pendingApproval is one of the room's approvals, prompted by human:own.
func pendingApproval(id, roomName string) store.Approval {
	return store.Approval{ID: id, RoomID: roomName, RunID: "7f3cq2xz", CallID: "c1", Class: "forge.pr", State: store.ApprovalPending,
		Action: []byte(`{}`), Prompters: []string{"human:own"}, RequestedAt: time.Now().Add(-time.Minute)}
}

// OD-16: with four-eyes on, whoever prompted the run cannot decide its approvals;
// another approver can.
func TestFourEyes(t *testing.T) {
	a, log, room := fixture("system:factory")
	room.Spec.Approvals.FourEyes = true
	room.Spec.Members = append(room.Spec.Members, v1alpha1.Member{Principal: "human:apr", Role: "collaborator", Approver: true})
	log.approvals = map[string]store.Approval{"ap1": pendingApproval("ap1", room.Name)}
	var waited []time.Duration
	a.OnDecided = func(d time.Duration) { waited = append(waited, d) }
	later := time.Now().Add(time.Hour)
	a.Now = func() time.Time { return later } // the request is an hour old, however long the test takes
	decide := Action{Kind: "decide", ApprovalID: "ap1", Decision: "approved"}
	if f := act(a, room, "human:own", 1, nil, decide); f.Rejected != "four_eyes" {
		t.Fatalf("the prompter decides: %+v", f)
	}
	if f := act(a, room, "human:apr", 1, nil, decide); f.Rejected != "" || f.Seq == 0 {
		t.Fatalf("another approver: %+v", f)
	}
	if len(waited) != 1 || waited[0] < time.Hour {
		t.Fatalf("decision waits %v", waited)
	}
	// Four-eyes off, the owner may decide what they prompted.
	room.Spec.Approvals.FourEyes = false
	log.approvals["ap2"] = pendingApproval("ap2", room.Name)
	if f := act(a, room, "human:own", 2, nil, Action{Kind: "decide", ApprovalID: "ap2", Decision: "denied"}); f.Rejected != "" {
		t.Fatalf("four-eyes off: %+v", f)
	}
}

// §6: the first valid decision wins; only approvers and owners decide, from the
// web UI, on this room's approvals, with approved or denied and a short reason,
// redacted.
func TestDecide(t *testing.T) {
	a, log, room := fixture("system:factory")
	room.Spec.Members = append(room.Spec.Members, v1alpha1.Member{Principal: "human:apr", Role: "collaborator", Approver: true})
	log.approvals = map[string]store.Approval{"ap1": pendingApproval("ap1", room.Name), "far": pendingApproval("far", "abcdefgh")}
	d := func(id, decision, reason string) Action {
		return Action{Kind: "decide", ApprovalID: id, Decision: decision, Reason: reason}
	}
	if f := act(a, room, "human:col", 1, nil, d("ap1", "approved", "")); f.Rejected != "not_permitted" {
		t.Fatalf("a collaborator without the flag: %+v", f)
	}
	for i, bad := range []Action{d("ap1", "expired", ""), d("ap1", "", ""), d("ap1", "Approved", ""), d("", "approved", ""),
		d("nope", "approved", ""), d("far", "approved", ""), d("ap1", "denied", strings.Repeat("x", 1025))} {
		if f := act(a, room, "human:apr", int64(10+i), nil, bad); f.Rejected != "bad_action" {
			t.Fatalf("%+v: %+v", bad, f)
		}
	}
	if f := act(a, room, "human:apr", 2, nil, d("ap1", "denied", "  leaks a SECRET  ")); f.Rejected != "" {
		t.Fatalf("deny: %+v", f)
	}
	last := log.last()
	if last.Type != envelope.ApprovalDecided || !slices.Equal(last.Redactions, []string{"test"}) ||
		!slices.Equal(log.decisions, []string{"human:apr denied leaks a [REDACTED:test]"}) {
		t.Fatalf("decision %+v %v", last, log.decisions)
	}
	if f := act(a, room, "human:own", 3, nil, d("ap1", "approved", "")); f.Rejected != "already_decided" {
		t.Fatalf("a second decision: %+v", f)
	}
	p := authn.Principal{Kind: envelope.ActorHuman, ID: "human:own", Groups: []string{"agents-member"}}
	raw, _ := json.Marshal(d("ap1", "approved", ""))
	if f := a.Handle(context.Background(), p, false, "s1", room, wire.ClientFrame{Type: "act", ClientSeq: 4, Action: raw}); f.Rejected != "not_permitted" {
		t.Fatalf("a CLI token decides: %+v", f)
	}
	log.approvalErr = errors.New("down")
	if f := act(a, room, "human:apr", 5, nil, d("ap1", "approved", "")); f.Rejected != "log_unavailable" {
		t.Fatalf("an unreadable approval: %+v", f)
	}
}

// HR28: a digest-bound approval needs repository write on the room page, the standing Slack's step
// 10 asks for; a branch-bound row decides as today.
func TestDecideDigestNeedsWrite(t *testing.T) {
	a, log, room := fixture("system:factory")
	room.Spec.Members = append(room.Spec.Members,
		v1alpha1.Member{Principal: "human:apr", Role: "collaborator", Approver: true},
		v1alpha1.Member{Principal: "human:ro", Role: "collaborator", Approver: true})
	bound := pendingApproval("01JC0000000000000000000001", room.Name)
	bound.Class, bound.BindingBranch, bound.BindingDigest, bound.BindingOutput = "forge.push", "agent/t-1", strings.Repeat("e", 64), "0123456789abcdef"
	branched := pendingApproval("ap-branch", room.Name)
	branched.Class, branched.BindingBranch = "forge.push", "agent/t-1"
	log.approvals = map[string]store.Approval{bound.ID: bound, branched.ID: branched}
	var asked []string
	d := func(id string) Action { return Action{Kind: "decide", ApprovalID: id, Decision: "approved"} }

	if f := act(a, room, "human:apr", 1, nil, d(bound.ID)); f.Rejected != "not_permitted" {
		t.Fatalf("no write check wired: %+v", f)
	}
	a.Writes = func(_ context.Context, r *v1alpha1.Room, p authn.Principal) (bool, error) {
		asked = append(asked, r.Spec.Repository+" "+p.ID)
		switch p.ID {
		case "human:apr":
			return true, nil
		case "human:ro":
			return false, nil
		}
		return false, errors.New("github down")
	}
	if f := act(a, room, "human:ro", 2, nil, d(bound.ID)); f.Rejected != "not_permitted" {
		t.Fatalf("an approver without write: %+v", f)
	}
	if f := act(a, room, "human:ro", 3, nil, d(branched.ID)); f.Rejected != "" {
		t.Fatalf("a branch-bound row decides as today: %+v", f)
	}
	if f := act(a, room, "human:apr", 4, nil, d(bound.ID)); f.Rejected != "" {
		t.Fatalf("an approver with write: %+v", f)
	}
	if !slices.Equal(asked, []string{"Smana/cloud-native-ref human:ro", "Smana/cloud-native-ref human:apr"}) {
		t.Fatalf("asked %v", asked)
	}
	room.Spec.Members = append(room.Spec.Members, v1alpha1.Member{Principal: "human:err", Role: "collaborator", Approver: true})
	other := bound
	other.ID = "01JC0000000000000000000002"
	log.approvals[other.ID] = other
	if f := act(a, room, "human:err", 5, nil, d(other.ID)); f.Rejected != reasonAccessUnverified {
		t.Fatalf("an unverifiable write: %+v", f)
	}
}

// logged runs fn with the actor's logger captured and returns the JSON lines.
func logged(a *Actor, fn func()) []map[string]any {
	var buf bytes.Buffer
	a.Logger = slog.New(slog.NewJSONHandler(&buf, nil))
	fn()
	var out []map[string]any
	for _, l := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		if len(l) == 0 {
			continue
		}
		m := map[string]any{}
		if err := json.Unmarshal(l, &m); err != nil {
			panic(err)
		}
		out = append(out, m)
	}
	return out
}

// Every act leaves one line with who, what, where and the outcome: accepted
// with its seq, refused with its reason; never the text or the reason typed.
func TestEveryActIsLogged(t *testing.T) {
	a, log, room := fixture("system:factory")
	room.Spec.Approvals.FourEyes = true
	room.Spec.Members = append(room.Spec.Members, v1alpha1.Member{Principal: "human:apr", Role: "collaborator", Approver: true})
	log.approvals = map[string]store.Approval{"ap1": pendingApproval("ap1", room.Name)}
	decide := func(who, id, decision string, seq int64) {
		act(a, room, who, seq, nil, Action{Kind: "decide", ApprovalID: id, Decision: decision, Reason: "token ghp_SECRETSECRET"})
	}
	cases := []struct {
		name string
		run  func()
		want map[string]any
	}{
		{"four_eyes", func() { decide("human:own", "ap1", "approved", 1) },
			map[string]any{"act": "decide", "principal": "human:own", "approval": "ap1", "decision": "approved", "outcome": "refused", "reason": "four_eyes"}},
		{"approved", func() { decide("human:apr", "ap1", "approved", 1) },
			map[string]any{"act": "decide", "principal": "human:apr", "approval": "ap1", "outcome": "accepted", "seq": float64(1)}},
		{"already_decided", func() { decide("human:apr", "ap1", "denied", 2) },
			map[string]any{"act": "decide", "approval": "ap1", "decision": "denied", "outcome": "refused", "reason": "already_decided"}},
		{"not permitted", func() {
			act(a, room, "human:col", 3, nil, Action{Kind: "decide", ApprovalID: "ap1", Decision: "approved"})
		}, map[string]any{"act": "decide", "principal": "human:col", "outcome": "refused", "reason": "not_permitted"}},
		{"message", func() {
			act(a, room, "human:col", 4, nil, Action{Kind: "message", Text: "hello secret-text", Delivery: "none"})
		},
			map[string]any{"act": "message", "delivery": "none", "principal": "human:col", "outcome": "accepted"}},
		{"unreadable frame", func() {
			a.Handle(context.Background(), authn.Principal{ID: "human:col"}, true, "s", room, wire.ClientFrame{ClientSeq: 5, Action: []byte("{")})
		}, map[string]any{"act": "unparsed", "outcome": "refused", "reason": "bad_action"}},
	}
	for _, c := range cases {
		lines := logged(a, c.run)
		if len(lines) != 1 {
			t.Fatalf("%s: %d lines, want 1: %v", c.name, len(lines), lines)
		}
		l := lines[0]
		if l["room"] != room.Name {
			t.Errorf("%s: room %v", c.name, l["room"])
		}
		for k, v := range c.want {
			if l[k] != v {
				t.Errorf("%s: %s = %v, want %v (%v)", c.name, k, l[k], v, l)
			}
		}
		if raw, _ := json.Marshal(l); bytes.Contains(raw, []byte("SECRET")) || bytes.Contains(raw, []byte("secret-text")) {
			t.Errorf("%s: line carries a body: %s", c.name, raw)
		}
		if (c.want["outcome"] == "refused") != (l["level"] == "WARN") {
			t.Errorf("%s: level %v", c.name, l["level"])
		}
	}
}

// A frame's strings are the client's: the line bounds them, also on a frame that
// only half unmarshalled.
func TestActLogBoundsClientFields(t *testing.T) {
	a, _, room := fixture("system:factory")
	huge := strings.Repeat("A", 32<<10)
	cases := []struct {
		name   string
		action string
		want   map[string]any
	}{
		{"oversized kind", `{"kind":"` + huge + `"}`, map[string]any{"act": "invalid", "reason": "bad_action"}},
		{"junk approval id", `{"kind":"decide","decision":"` + huge + `","approvalId":"` + huge + `"}`,
			map[string]any{"act": "decide", "decision": "invalid", "approval": strings.Repeat("A", maxLoggedApproval)}},
		{"junk delivery", `{"kind":"message","delivery":"` + huge + `","text":"x"}`, map[string]any{"act": "message", "delivery": "invalid"}},
		{"half unmarshalled", `{"kind":"` + huge + `","text":7}`, map[string]any{"act": "invalid"}},
	}
	for _, c := range cases {
		lines := logged(a, func() {
			a.Handle(context.Background(), authn.Principal{ID: "human:col"}, true, "s", room, wire.ClientFrame{ClientSeq: 1, Action: []byte(c.action)})
		})
		if len(lines) != 1 {
			t.Fatalf("%s: %d lines", c.name, len(lines))
		}
		for k, v := range c.want {
			if lines[0][k] != v {
				t.Errorf("%s: %s = %v, want %v", c.name, k, lines[0][k], v)
			}
		}
		if raw, _ := json.Marshal(lines[0]); len(raw) > 600 {
			t.Errorf("%s: line is %d bytes", c.name, len(raw))
		}
	}
}

// A rate-limited act is refused before its frame is read, and still logged.
func TestRateLimitedActIsLogged(t *testing.T) {
	a, _, room := fixture("system:factory")
	lines := logged(a, func() {
		for i := range 30 {
			act(a, room, "human:col", int64(i+1), nil, Action{Kind: "message", Text: "x", Delivery: "none"})
		}
	})
	if len(lines) != 30 {
		t.Fatalf("%d lines for 30 acts", len(lines))
	}
	last := lines[len(lines)-1]
	if last["reason"] != "rate_limited" || last["act"] != "unparsed" || last["outcome"] != "refused" {
		t.Fatalf("last line %v", last)
	}
}

// A refusal in viewer.act, before Handle, is logged too.
func TestViewerActRefusalIsLogged(t *testing.T) {
	var buf bytes.Buffer
	v := &viewer{s: &Server{Logger: slog.New(slog.NewJSONHandler(&buf, nil))}, life: context.Background(),
		p: authn.Principal{ID: "human:col"}, id: "3kq7x2ma"}
	ack := v.act(wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 3, Action: []byte(`{"kind":"decide","approvalId":"ap1","decision":"approved"}`)})
	if ack.Rejected != "not_permitted" {
		t.Fatalf("ack %+v", ack)
	}
	var l map[string]any
	if err := json.Unmarshal(buf.Bytes(), &l); err != nil {
		t.Fatalf("%v: %q", err, buf.String())
	}
	for k, want := range map[string]any{"act": "decide", "approval": "ap1", "principal": "human:col", "room": "3kq7x2ma", "outcome": "refused", "reason": "not_permitted"} {
		if l[k] != want {
			t.Errorf("%s = %v, want %v", k, l[k], want)
		}
	}
}

// A decision the store refuses as past its deadline is acked approval_expired,
// counted under that reason, and never measured as a decision.
func TestADecisionPastItsDeadlineIsApprovalExpired(t *testing.T) {
	a, log, room := fixture("system:factory")
	late := pendingApproval("ap1", room.Name)
	late.State = store.ApprovalExpired
	log.approvals = map[string]store.Approval{"ap1": late}
	var rejected []string
	var decided int
	a.OnReject = func(_ context.Context, r string) { rejected = append(rejected, r) }
	a.OnDecided = func(time.Duration) { decided++ }
	f := act(a, room, "human:own", 1, nil, Action{Kind: "decide", ApprovalID: "ap1", Decision: "approved"})
	if f.Rejected != "approval_expired" || !slices.Equal(rejected, []string{"approval_expired"}) || decided != 0 {
		t.Fatalf("ack %+v, rejected %v, decided %d", f, rejected, decided)
	}
}

type fakeRoomActs struct {
	answers []struct{ task, text, token string }
	splits  []struct{ task, decision, token string }
	plans   []struct{ task, decision, note, token string }
	retries []struct {
		task, token string
		deeper      bool
	}
	cancels []struct {
		task, token string
		discard     bool
	}
	answerRes string
	splitRes  string
	planRes   string
	retryRes  runrequest.RetryResult
	cancelRes string
	err       error
}

func (f *fakeRoomActs) AnswerTaskHuman(_ context.Context, task, text, accessToken string) (string, error) {
	f.answers = append(f.answers, struct{ task, text, token string }{task, text, accessToken})
	return f.answerRes, f.err
}

func (f *fakeRoomActs) SplitTaskHuman(_ context.Context, task, decision, accessToken string) (string, error) {
	f.splits = append(f.splits, struct{ task, decision, token string }{task, decision, accessToken})
	return f.splitRes, f.err
}

func (f *fakeRoomActs) PlanTaskHuman(_ context.Context, task, decision, note, accessToken string) (string, error) {
	f.plans = append(f.plans, struct{ task, decision, note, token string }{task, decision, note, accessToken})
	return f.planRes, f.err
}

func (f *fakeRoomActs) RetryTaskHuman(_ context.Context, task string, deeper bool, accessToken string) (runrequest.RetryResult, error) {
	f.retries = append(f.retries, struct {
		task, token string
		deeper      bool
	}{task, accessToken, deeper})
	return f.retryRes, f.err
}

func (f *fakeRoomActs) CancelTask(_ context.Context, task string, discard bool, accessToken string) (string, error) {
	f.cancels = append(f.cancels, struct {
		task, token string
		discard     bool
	}{task, accessToken, discard})
	return f.cancelRes, f.err
}

func actWithToken(a *Actor, room *v1alpha1.Room, who string, groups []string, seq int64, action Action) wire.ServerFrame {
	raw, _ := json.Marshal(action)
	p := authn.Principal{Kind: envelope.ActorHuman, ID: who, Groups: groups, AccessToken: "tok-" + who}
	return a.Handle(context.Background(), p, true, "s1", room, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: seq, Action: raw})
}

func TestAnAnswerActReachesTheFactoryAsTheViewer(t *testing.T) {
	a, _, room := fixture("system:factory")
	fa := &fakeRoomActs{answerRes: "answered_restarted"}
	a.Answers = fa

	f := actWithToken(a, room, "human:col", []string{"agents-member"}, 1, Action{Kind: "answer", Text: "use task check"})
	if f.Rejected != "" {
		t.Fatalf("unexpected rejection: %+v", f)
	}
	if len(fa.answers) != 1 || fa.answers[0] != (struct{ task, text, token string }{"3kq7x2ma", "use task check", "tok-human:col"}) {
		t.Fatalf("answers = %+v", fa.answers)
	}
	if !strings.Contains(string(f.Result), `"answered_restarted"`) {
		t.Fatalf("result = %s", f.Result)
	}
	// Multi-line answer is refused as bad_action before reaching the factory.
	if f := actWithToken(a, room, "human:col", []string{"agents-member"}, 2, Action{Kind: "answer", Text: "line1\nline2"}); f.Rejected != "bad_action" {
		t.Fatalf("multiline answer: %+v", f)
	}
	// Factory refusal propagates as the ack's rejection code.
	fa.answerRes = "not_allowed"
	if f := actWithToken(a, room, "human:col", []string{"agents-member"}, 3, Action{Kind: "answer", Text: "nope"}); f.Rejected != "not_allowed" {
		t.Fatalf("factory refusal: %+v", f)
	}
}

func TestAnActOutsideRoomActsIsRefused(t *testing.T) {
	a, _, room := fixture("system:factory")
	fa := &fakeRoomActs{
		answerRes: "answered",
		splitRes:  "split_accepted",
		planRes:   "plan_approved",
		retryRes:  runrequest.RetryResult{Result: "retried"},
		cancelRes: "cancelled",
	}
	a.Answers, a.Splits, a.Plans, a.Retries, a.Cancels = fa, fa, fa, fa, fa

	// Default RoomActs is [answer, retry]: split, plan, and stop are refused with act_not_enabled.
	for i, action := range []Action{
		{Kind: "split", Decision: "accept"},
		{Kind: "plan", Decision: "approve"},
		{Kind: "stop"},
	} {
		if f := actWithToken(a, room, "human:col", []string{"agents-member"}, int64(i+1), action); f.Rejected != rejectActNotEnabled {
			t.Fatalf("%s with default roomActs: got %+v, want %s", action.Kind, f, rejectActNotEnabled)
		}
	}
	if len(fa.splits) != 0 || len(fa.plans) != 0 || len(fa.cancels) != 0 {
		t.Fatalf("refused acts must not call factory: %+v", fa)
	}

	// Explicit empty RoomActs refuses answer and retry too.
	a.RoomActs = []string{}
	for i, action := range []Action{
		{Kind: "answer", Text: "yes"},
		{Kind: "retry"},
	} {
		if f := actWithToken(a, room, "human:col", []string{"agents-member"}, int64(i+10), action); f.Rejected != rejectActNotEnabled {
			t.Fatalf("%s with empty roomActs: got %+v, want %s", action.Kind, f, rejectActNotEnabled)
		}
	}

	// Enabling split, plan, stop allows them to reach the factory as the viewer.
	a.RoomActs = []string{"answer", "retry", "split", "plan", "stop"}
	if f := actWithToken(a, room, "human:col", []string{"agents-member"}, 20, Action{Kind: "split", Decision: "accept"}); f.Rejected != "" {
		t.Fatalf("enabled split: %+v", f)
	}
	if f := actWithToken(a, room, "human:col", []string{"agents-member"}, 21, Action{Kind: "plan", Decision: "approve"}); f.Rejected != "" {
		t.Fatalf("enabled plan: %+v", f)
	}
	if f := actWithToken(a, room, "human:col", []string{"agents-member"}, 22, Action{Kind: "stop"}); f.Rejected != "" {
		t.Fatalf("enabled stop: %+v", f)
	}
	if len(fa.splits) != 1 || fa.splits[0].token != "tok-human:col" ||
		len(fa.plans) != 1 || fa.plans[0].token != "tok-human:col" ||
		len(fa.cancels) != 1 || fa.cancels[0].token != "tok-human:col" {
		t.Fatalf("calls = %+v", fa)
	}
}

func TestAWatcherMayNotAct(t *testing.T) {
	a, _, room := fixture("system:factory")
	room.Spec.Members = append(room.Spec.Members, v1alpha1.Member{Principal: "human:watch", Role: "watcher"})
	a.RoomActs = []string{"answer", "retry", "split", "plan", "stop"}
	fa := &fakeRoomActs{
		answerRes: "answered",
		splitRes:  "split_accepted",
		planRes:   "plan_approved",
		retryRes:  runrequest.RetryResult{Result: "retried"},
		cancelRes: "cancelled",
	}
	a.Answers, a.Splits, a.Plans, a.Retries, a.Cancels = fa, fa, fa, fa, fa

	acts := []Action{
		{Kind: "answer", Text: "yes"},
		{Kind: "retry"},
		{Kind: "split", Decision: "accept"},
		{Kind: "plan", Decision: "approve"},
		{Kind: "stop"},
	}
	for _, who := range []struct {
		id     string
		groups []string
	}{
		{"human:watch", []string{"agents-member"}},     // explicit watcher member
		{"human:bystander", []string{"agents-member"}}, // implicit watcher via member group
		{"human:stranger", nil},                        // non-member
	} {
		for i, action := range acts {
			if f := actWithToken(a, room, who.id, who.groups, int64(i+1), action); f.Rejected != rejectNotPermitted {
				t.Fatalf("%s sending %s: got %+v, want %s", who.id, action.Kind, f, rejectNotPermitted)
			}
		}
	}
	if len(fa.answers)+len(fa.retries)+len(fa.splits)+len(fa.plans)+len(fa.cancels) != 0 {
		t.Fatalf("watcher/non-member must never reach factory: %+v", fa)
	}
}

func TestSteerNowDeliveredUnderSystemHolder(t *testing.T) {
	a, log, room := fixture("system:factory")
	var outcomes []string
	a.OnSteer = func(_ context.Context, via, outcome string) { outcomes = append(outcomes, via+":"+outcome) }

	f := act(a, room, "human:col", 1, nil, Action{Kind: "steer_now", Text: "fix SECRET in foo.go"})
	if f.Rejected != "" || f.Seq == 0 {
		t.Fatalf("steer_now: %+v", f)
	}
	var res struct {
		Result string `json:"result"`
		RunID  string `json:"runId"`
		Ref    int64  `json:"ref"`
	}
	if err := json.Unmarshal(f.Result, &res); err != nil {
		t.Fatalf("result json: %v (%s)", err, f.Result)
	}
	if res.Result != "delivered" || res.RunID != "7f3cq2xz" || res.Ref != 1 {
		t.Fatalf("result = %+v, want delivered/7f3cq2xz/1", res)
	}
	// Driver token must not move (D1).
	if log.st.Driver != "system:factory" || log.st.DriverEpoch != 7 {
		t.Fatalf("driver moved: %+v", log.st)
	}
	if len(log.queue) != 1 || log.queue[0].State != "promoted" || log.queue[0].Author != "human:col" {
		t.Fatalf("queue = %+v", log.queue)
	}
	// Promoted steering event carries the human actor (D3) and redacted text.
	last := log.last()
	if last.Actor.Kind != envelope.ActorHuman || last.Actor.ID != "human:col" {
		t.Fatalf("actor = %+v, want human:col", last.Actor)
	}
	var mp envelope.MessagePayload
	if err := json.Unmarshal(last.Payload, &mp); err != nil {
		t.Fatalf("payload: %v", err)
	}
	if mp.Delivery != envelope.DeliverySteering || len(mp.To) != 1 || mp.To[0] != "agent:7f3cq2xz" {
		t.Fatalf("steering payload = %+v", mp)
	}
	if strings.Contains(mp.Text, "SECRET") || !strings.Contains(mp.Text, "[REDACTED:test]") {
		t.Fatalf("text not redacted: %q", mp.Text)
	}
	if !slices.Equal(outcomes, []string{"web:delivered"}) {
		t.Fatalf("outcomes = %v", outcomes)
	}
}

func TestSteerNowQueuesUnderHumanHolder(t *testing.T) {
	a, log, room := fixture("human:own")
	var outcomes []string
	a.OnSteer = func(_ context.Context, via, outcome string) { outcomes = append(outcomes, via+":"+outcome) }

	f := act(a, room, "human:col", 1, nil, Action{Kind: "steer_now", Text: "check the edge case"})
	if f.Rejected != "" || f.Seq == 0 {
		t.Fatalf("steer_now under human holder: %+v", f)
	}
	var res struct {
		Result string `json:"result"`
		Holder string `json:"holder"`
		Ref    int64  `json:"ref"`
	}
	if err := json.Unmarshal(f.Result, &res); err != nil {
		t.Fatalf("result json: %v", err)
	}
	if res.Result != "queued" || res.Holder != "human:own" || res.Ref != 1 {
		t.Fatalf("result = %+v", res)
	}
	if log.st.Driver != "human:own" {
		t.Fatalf("human holder was overridden: %+v", log.st)
	}
	if len(log.queue) != 1 || log.queue[0].State != "queued" {
		t.Fatalf("queue = %+v", log.queue)
	}
	// Holder notification recorded as state_changed{kind: steer_requested}.
	last := log.last()
	if last.Type != envelope.StateChanged || !strings.Contains(string(last.Payload), `"kind":"steer_requested"`) ||
		!strings.Contains(string(last.Payload), `"holder":"human:own"`) {
		t.Fatalf("holder notice = %s %s", last.Type, last.Payload)
	}
	if !slices.Equal(outcomes, []string{"web:queued"}) {
		t.Fatalf("outcomes = %v", outcomes)
	}
}

func TestSteerNowQueuesWithNoLiveRun(t *testing.T) {
	a, log, room := fixture("system:factory")
	a.Runs = runwatch.New(runwatch.DefaultKind)
	var outcomes []string
	a.OnSteer = func(_ context.Context, via, outcome string) { outcomes = append(outcomes, via+":"+outcome) }

	f := act(a, room, "human:col", 1, nil, Action{Kind: "steer_now", Text: "for next run"})
	if f.Rejected != "" || f.Seq == 0 {
		t.Fatalf("steer_now without live run: %+v", f)
	}
	var res struct {
		Result string `json:"result"`
		Ref    int64  `json:"ref"`
	}
	if err := json.Unmarshal(f.Result, &res); err != nil {
		t.Fatalf("result json: %v", err)
	}
	if res.Result != "queued" || res.Ref != 1 {
		t.Fatalf("result = %+v", res)
	}
	if len(log.queue) != 1 || log.queue[0].State != "queued" {
		t.Fatalf("queue = %+v", log.queue)
	}
	if !slices.Equal(outcomes, []string{"web:queued"}) {
		t.Fatalf("outcomes = %v", outcomes)
	}
}

func TestSteerNowCapAndRefusals(t *testing.T) {
	a, log, room := fixture("system:factory")
	var rejected []string
	var outcomes []string
	a.OnReject = func(_ context.Context, r string) { rejected = append(rejected, r) }
	a.OnSteer = func(_ context.Context, via, outcome string) { outcomes = append(outcomes, via+":"+outcome) }

	// Watcher is refused.
	if f := act(a, room, "human:watch", 1, nil, Action{Kind: "steer_now", Text: "hi"}); f.Rejected != rejectNotPermitted {
		t.Fatalf("watcher steer_now: %+v", f)
	}
	// MCP bearer is refused even under a system holder.
	raw, _ := json.Marshal(Action{Kind: "steer_now", Text: "hi"})
	p := authn.Principal{Kind: envelope.ActorHuman, ID: "human:col", Groups: []string{"agents-member"}}
	if f := a.HandleVia(context.Background(), p, ViaMCP, "s1", room, wire.ClientFrame{Type: "act", ClientSeq: 1, Action: raw}); f.Rejected != rejectNotPermitted {
		t.Fatalf("mcp steer_now: %+v", f)
	}
	// Empty and oversized text are refused.
	if f := act(a, room, "human:col", 1, nil, Action{Kind: "steer_now", Text: "   "}); f.Rejected != rejectBadAction {
		t.Fatalf("blank steer_now: %+v", f)
	}
	if f := act(a, room, "human:col", 2, nil, Action{Kind: "steer_now", Text: strings.Repeat("a", intent.MaxSteerText+1)}); f.Rejected != rejectBadAction {
		t.Fatalf("oversized steer_now: %+v", f)
	}
	// 10 steer_now acts are delivered; the 11th is queued with steer_cap (A3).
	for i := 1; i <= maxSteerNowPerRun; i++ {
		f := act(a, room, "human:col", int64(10+i), nil, Action{Kind: "steer_now", Text: fmt.Sprintf("note %d", i)})
		if f.Rejected != "" || !strings.Contains(string(f.Result), `"result":"delivered"`) {
			t.Fatalf("steer %d: %+v (%s)", i, f, f.Result)
		}
	}
	f := act(a, room, "human:col", 30, nil, Action{Kind: "steer_now", Text: "note 11"})
	if f.Rejected != "" {
		t.Fatalf("11th steer_now should queue, got rejected %+v", f)
	}
	if !strings.Contains(string(f.Result), `"result":"queued"`) || !strings.Contains(string(f.Result), `"reason":"steer_cap"`) {
		t.Fatalf("11th steer_now result = %s", f.Result)
	}
	if !slices.Contains(rejected, rejectSteerCap) {
		t.Fatalf("rejected = %v, want steer_cap", rejected)
	}
	if log.queue[len(log.queue)-1].State != "queued" {
		t.Fatalf("11th note should stay queued: %+v", log.queue[len(log.queue)-1])
	}
	// Sealed room refuses steer_now.
	log.st.Sealed = true
	if f := act(a, room, "human:col", 31, nil, Action{Kind: "steer_now", Text: "too late"}); f.Rejected != rejectSealed {
		t.Fatalf("sealed steer_now: %+v", f)
	}
	if !slices.Contains(outcomes, "web:delivered") || !slices.Contains(outcomes, "web:queued") || !slices.Contains(outcomes, "web:refused") {
		t.Fatalf("outcomes = %v", outcomes)
	}
}

func TestSteerNowStaleEpochFallsBackToQueued(t *testing.T) {
	a, log, room := fixture("system:factory")
	// Simulate another human taking the driver token between Room() and PromoteQueued().
	log.onRoom = func(st *store.RoomState) {
		st.Driver = "human:own"
		st.DriverEpoch++
	}
	f := act(a, room, "human:col", 1, nil, Action{Kind: "steer_now", Text: "race test"})
	if f.Rejected != "" {
		t.Fatalf("race steer_now: %+v", f)
	}
	if !strings.Contains(string(f.Result), `"result":"queued"`) {
		t.Fatalf("result = %s, want queued", f.Result)
	}
	if len(log.queue) != 1 || log.queue[0].State != "queued" {
		t.Fatalf("queue = %+v", log.queue)
	}
}

type fakeMentionRecorder struct {
	mu    sync.Mutex
	calls []recordedMention
	err   error
}

type recordedMention struct {
	roomID      string
	seq         int64
	authorLogin string
	targets     []string
}

func (f *fakeMentionRecorder) RecordMentions(_ context.Context, roomID string, seq int64, authorLogin string, targets []string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	f.calls = append(f.calls, recordedMention{
		roomID:      roomID,
		seq:         seq,
		authorLogin: authorLogin,
		targets:     slices.Clone(targets),
	})
	return len(targets), nil
}

func TestTeamCommentAct(t *testing.T) {
	t.Run("watcher posts from web with redaction and self-mention excluded", func(t *testing.T) {
		a, log, room := fixture("system:factory")
		rec := &fakeMentionRecorder{}
		a.Mentions = rec
		a.Standing = func(_ context.Context, _ *v1alpha1.Room, _ authn.Principal) (policy.GitHubStanding, error) {
			return policy.GitHubStanding{Login: "Alice", CanRead: true}, nil
		}
		var comments, mentions []string
		a.OnTeamComment = func(_ context.Context, via, outcome string) { comments = append(comments, via+":"+outcome) }
		a.OnMention = func(_ context.Context, via, outcome string, count int64) {
			mentions = append(mentions, fmt.Sprintf("%s:%s:%d", via, outcome, count))
		}

		// human:watch has no Room CR member entry (Watcher via agents-member + CanRead).
		f := act(a, room, "human:watch", 1, nil, Action{
			Kind: "team_comment",
			Text: "Hey @Alice, please check @Bob and @carol (token SECRET) and `@ignored`",
		})
		if f.Rejected != "" || f.Seq == 0 {
			t.Fatalf("watcher team_comment = %+v, want accepted", f)
		}
		if len(log.queue) != 0 {
			t.Fatalf("team_comment must never enqueue: queue = %+v", log.queue)
		}
		if len(log.drafts) != 1 {
			t.Fatalf("drafts = %d, want 1", len(log.drafts))
		}
		d := log.drafts[0]
		if d.Type != envelope.Message || !slices.Equal(d.Redactions, []string{"test"}) {
			t.Fatalf("draft type/redactions = (%s, %v), want (message, [test])", d.Type, d.Redactions)
		}
		var p envelope.MessagePayload
		if err := json.Unmarshal(d.Payload, &p); err != nil {
			t.Fatalf("unmarshal payload: %v", err)
		}
		if p.Kind != envelope.KindTeamComment || p.Delivery != envelope.DeliveryNone || p.Via != "web" {
			t.Fatalf("payload = %+v, want team_comment/none/web", p)
		}
		if strings.Contains(p.Text, "SECRET") || !strings.Contains(p.Text, "[REDACTED:test]") {
			t.Fatalf("payload text not redacted: %q", p.Text)
		}
		if !slices.Equal(p.Mentions, []string{"bob", "carol"}) {
			t.Fatalf("mentions = %v, want [bob carol] (self @Alice excluded)", p.Mentions)
		}
		if len(rec.calls) != 1 || rec.calls[0].roomID != room.Name || rec.calls[0].seq != f.Seq ||
			rec.calls[0].authorLogin != "alice" || !slices.Equal(rec.calls[0].targets, []string{"bob", "carol"}) {
			t.Fatalf("recorded mentions = %+v", rec.calls)
		}
		if !slices.Equal(comments, []string{"web:accepted"}) || !slices.Equal(mentions, []string{"web:recorded:2"}) {
			t.Fatalf("metrics comments=%v mentions=%v", comments, mentions)
		}
	})

	t.Run("cli normalizes via to cli without machineText wrapper", func(t *testing.T) {
		a, log, room := fixture("system:factory")
		rec := &fakeMentionRecorder{}
		a.Mentions = rec
		a.AuthorLogin = func(_ context.Context, _ *v1alpha1.Room, _ authn.Principal) string { return "admin-user" }
		var comments []string
		a.OnTeamComment = func(_ context.Context, via, outcome string) { comments = append(comments, via+":"+outcome) }

		raw, _ := json.Marshal(Action{Kind: "team_comment", Text: "Heads up @bob and @admin-user"})
		p := authn.Principal{Kind: envelope.ActorHuman, ID: "human:adm", Groups: []string{"agents-admin"}}
		f := a.Handle(context.Background(), p, false, "cli1", room, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 1, Action: raw})
		if f.Rejected != "" || f.Seq == 0 {
			t.Fatalf("cli team_comment = %+v", f)
		}
		var payload envelope.MessagePayload
		_ = json.Unmarshal(log.drafts[0].Payload, &payload)
		if payload.Via != "cli" || payload.Text != "Heads up @bob and @admin-user" {
			t.Fatalf("cli payload = %+v, want via=cli and unwrapped text", payload)
		}
		if !slices.Equal(payload.Mentions, []string{"bob"}) {
			t.Fatalf("cli mentions = %v, want [bob]", payload.Mentions)
		}
		if !slices.Equal(comments, []string{"cli:accepted"}) {
			t.Fatalf("comments metric = %v", comments)
		}
	})

	t.Run("refusals: mcp, sponsored, non-human, sealed, invalid payloads", func(t *testing.T) {
		cases := []struct {
			name   string
			p      authn.Principal
			via    string
			sealed bool
			action Action
			want   string
		}{
			{
				name:   "mcp is refused per D15",
				p:      authn.Principal{Kind: envelope.ActorHuman, ID: "human:col", Groups: []string{"agents-member"}},
				via:    ViaMCP,
				action: Action{Kind: "team_comment", Text: "hi"},
				want:   rejectNotPermitted,
			},
			{
				name:   "sponsored caller is refused",
				p:      authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack", Sponsored: true},
				via:    ViaWeb,
				action: Action{Kind: "team_comment", Text: "hi"},
				want:   rejectNotPermitted,
			},
			{
				name:   "non-human agent is refused",
				p:      authn.Principal{Kind: envelope.ActorAgent, ID: "agent:run1"},
				via:    ViaWeb,
				action: Action{Kind: "team_comment", Text: "hi"},
				want:   rejectNotPermitted,
			},
			{
				name:   "sealed room is refused",
				p:      authn.Principal{Kind: envelope.ActorHuman, ID: "human:own", Groups: []string{"agents-admin"}},
				via:    ViaWeb,
				sealed: true,
				action: Action{Kind: "team_comment", Text: "late note"},
				want:   rejectSealed,
			},
			{
				name:   "empty text refused",
				p:      authn.Principal{Kind: envelope.ActorHuman, ID: "human:watch", Groups: []string{"agents-member"}},
				via:    ViaWeb,
				action: Action{Kind: "team_comment", Text: "   "},
				want:   rejectBadAction,
			},
			{
				name:   "control char refused",
				p:      authn.Principal{Kind: envelope.ActorHuman, ID: "human:watch", Groups: []string{"agents-member"}},
				via:    ViaWeb,
				action: Action{Kind: "team_comment", Text: "bad\x07bell"},
				want:   rejectBadAction,
			},
			{
				name:   "oversized text refused",
				p:      authn.Principal{Kind: envelope.ActorHuman, ID: "human:watch", Groups: []string{"agents-member"}},
				via:    ViaWeb,
				action: Action{Kind: "team_comment", Text: strings.Repeat("a", envelope.MaxHumanMessage+1)},
				want:   rejectBadAction,
			},
			{
				name:   "queued delivery refused",
				p:      authn.Principal{Kind: envelope.ActorHuman, ID: "human:watch", Groups: []string{"agents-member"}},
				via:    ViaWeb,
				action: Action{Kind: "team_comment", Text: "hi", Delivery: "queued"},
				want:   rejectBadAction,
			},
			{
				name:   "steering delivery refused",
				p:      authn.Principal{Kind: envelope.ActorHuman, ID: "human:watch", Groups: []string{"agents-member"}},
				via:    ViaWeb,
				action: Action{Kind: "team_comment", Text: "hi", Delivery: "steering"},
				want:   rejectBadAction,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				a, log, room := fixture("system:factory")
				log.st.Sealed = tc.sealed
				var outcomes []string
				a.OnTeamComment = func(_ context.Context, via, outcome string) { outcomes = append(outcomes, via+":"+outcome) }
				raw, _ := json.Marshal(tc.action)
				f := a.HandleVia(context.Background(), tc.p, tc.via, "s1", room, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 1, Action: raw})
				if f.Rejected != tc.want {
					t.Fatalf("got rejected %q, want %q", f.Rejected, tc.want)
				}
				if len(log.drafts) != 0 {
					t.Fatalf("refused team_comment appended %d drafts", len(log.drafts))
				}
				if len(outcomes) != 1 || !strings.HasSuffix(outcomes[0], ":refused") {
					t.Fatalf("outcomes = %v, want one :refused", outcomes)
				}
			})
		}
	})

	t.Run("mention store error is best-effort and logs without leaking text", func(t *testing.T) {
		a, log, room := fixture("system:factory")
		var logBuf bytes.Buffer
		a.Logger = slog.New(slog.NewTextHandler(&logBuf, nil))
		a.Mentions = &fakeMentionRecorder{err: errors.New("db down")}
		f := act(a, room, "human:watch", 1, nil, Action{Kind: "team_comment", Text: "ping @bob secret-body-xyz"})
		if f.Rejected != "" || f.Seq == 0 || len(log.drafts) != 1 {
			t.Fatalf("expected append to succeed despite mention error: %+v", f)
		}
		if strings.Contains(logBuf.String(), "secret-body-xyz") {
			t.Fatalf("log leaked comment text: %s", logBuf.String())
		}
	})

	t.Run("duplicate replay counts duplicate and skips re-recording mentions", func(t *testing.T) {
		a, log, room := fixture("system:factory")
		rec := &fakeMentionRecorder{}
		a.Mentions = rec
		log.appendDup = true
		var outcomes []string
		a.OnTeamComment = func(_ context.Context, via, outcome string) { outcomes = append(outcomes, via+":"+outcome) }
		f := act(a, room, "human:watch", 1, nil, Action{Kind: "team_comment", Text: "ping @bob"})
		if f.Rejected != "" || f.Seq == 0 {
			t.Fatalf("dup replay = %+v", f)
		}
		if !slices.Equal(outcomes, []string{"web:duplicate"}) || len(rec.calls) != 0 {
			t.Fatalf("outcomes=%v rec.calls=%d, want [web:duplicate] and 0", outcomes, len(rec.calls))
		}
	})

	t.Run("redaction expansion past MaxHumanMessage with mentions is still accepted", func(t *testing.T) {
		a, log, room := fixture("system:factory")
		rec := &fakeMentionRecorder{}
		a.Mentions = rec
		prefix := "ping @bob SECRET "
		text := prefix + strings.Repeat("a", envelope.MaxHumanMessage-len(prefix))
		if len(text) != envelope.MaxHumanMessage {
			t.Fatalf("len(text) = %d, want %d", len(text), envelope.MaxHumanMessage)
		}
		f := act(a, room, "human:watch", 1, nil, Action{Kind: "team_comment", Text: text})
		if f.Rejected != "" || f.Seq == 0 {
			t.Fatalf("near-cap redacted comment = %+v, want accepted", f)
		}
		var payload envelope.MessagePayload
		_ = json.Unmarshal(log.drafts[0].Payload, &payload)
		if len(payload.Text) <= envelope.MaxHumanMessage || !slices.Equal(payload.Mentions, []string{"bob"}) {
			t.Fatalf("payload len=%d mentions=%v, want >%d and [bob]", len(payload.Text), payload.Mentions, envelope.MaxHumanMessage)
		}
		if len(rec.calls) != 1 || !slices.Equal(rec.calls[0].targets, []string{"bob"}) {
			t.Fatalf("recorded mentions = %+v", rec.calls)
		}
	})
}
