// SPDX-License-Identifier: Apache-2.0

package summary

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Smana/maku/internal/envelope"
)

// maxHandoffLine bounds a run's handoff line, in runes.
const maxHandoffLine = 120

// milestonePhases are the task phases the flow marks, as strings: summary does not import the
// factory API.
var milestonePhases = map[string]bool{
	"AwaitingCI": true, "AutoMerging": true, "AwaitingHuman": true, "Merged": true,
	"Verifying": true, "Done": true, "Reverted": true, "Escalated": true,
	"Closed": true, "Stopped": true, "NoOp": true, "Rejected": true,
}

// ToolCount is a run's tool results: Failed counts error and rejected.
type ToolCount struct {
	OK     int `json:"ok"`
	Failed int `json:"failed"`
}

// JudgeMark is a run's completion-judge verdicts: how many, and the last one.
type JudgeMark struct {
	Count int    `json:"count"`
	Last  string `json:"last"`
}

// Milestone is the first appearance of a task phase in the log.
type Milestone struct {
	Phase string    `json:"phase"`
	At    time.Time `json:"at"`
	Seq   int64     `json:"seq"`
}

type flowState struct {
	runs      []flowRun // first-seen order, the last envelope.MaxRuns
	phases    []Milestone
	human     []humanMsg     // the last maxHumanMsgs steering or no-delivery human messages, by seq
	requested []requestedRun // first-seen order, at most envelope.MaxRuns: runs asked for, not yet joined
}

// maxHumanMsgs bounds the human messages kept for counting: the oldest fall off, so a node older
// than the last 512 such messages under-counts rather than the fold growing without bound.
const maxHumanMsgs = 512

type humanMsg struct {
	seq   int64
	steer bool
}

type requestedRun struct{ run, by string }

type flowRun struct {
	id, role, model, startedBy string
	effort                     string // the harness's last reported reasoning effort, an envelope.Efforts value
	reason                     string // run_phase's terminal reason, as the log holds it
	handoff                    string // its handoff summary's first line, at most 120 runes
	from, to, last             int64
	at, leftAt                 time.Time
	tools                      ToolCount
	judge                      JudgeMark
	shots                      int // its screenshot events (harness screenshots phase B)
	scoped, split              bool
}

func (f *flowState) run(id string) *flowRun {
	for i := range f.runs {
		if f.runs[i].id == id {
			return &f.runs[i]
		}
	}
	return nil
}

// foldFlow keeps, per run, what the animated view draws. Every event is offered to it, so it
// reads st.Facts after the task facts have replaced it.
func foldFlow(st *State, ev envelope.Event) {
	f := &st.flow
	if ev.Type == envelope.StateChanged {
		var k struct {
			Kind   string `json:"kind"`
			Phase  string `json:"phase"`
			Reason string `json:"reason"`
			Model  string `json:"model"`
			RunID  string `json:"runId"`
			Effort string `json:"effort"`
		}
		_ = json.Unmarshal(ev.Payload, &k) // a malformed payload still counts as the run's last event
		switch k.Kind {
		case "task":
			if st.Facts != nil && milestonePhases[st.Facts.Phase] && !f.hasPhase(st.Facts.Phase) {
				f.phases = append(f.phases, Milestone{Phase: st.Facts.Phase, At: ev.TS, Seq: ev.Seq})
			}
			return
		case "run_requested":
			if ev.Actor.Kind == envelope.ActorHuman && k.RunID != "" {
				f.requested = append(f.requested, requestedRun{k.RunID, ev.Actor.ID})
				if len(f.requested) > envelope.MaxRuns {
					f.requested = f.requested[len(f.requested)-envelope.MaxRuns:]
				}
			}
			return
		}
		if r := f.run(ev.RunID); r != nil && k.Kind == envelope.HarnessStatus {
			// As summary.go reads it: the harness's own report, an enum; the last one wins.
			if ev.Origin == envelope.OriginHarness && envelope.ValidEffort(k.Effort) {
				r.effort = k.Effort
			}
		} else if r != nil && k.Kind == "run_phase" {
			if k.Phase == "Running" && k.Model != "" {
				r.model = k.Model
			}
			if k.Phase != "Running" && k.Reason != "" {
				r.reason = k.Reason
			}
		}
	}

	if ev.Type == envelope.Participant {
		var p envelope.ParticipantPayload
		if json.Unmarshal(ev.Payload, &p) != nil || !strings.HasPrefix(p.Principal, "agent:") {
			return
		}
		id := ev.RunID
		if id == "" {
			id = strings.TrimPrefix(p.Principal, "agent:")
		}
		switch p.Change {
		case "joined":
			if f.run(id) != nil {
				return
			}
			f.runs = append(f.runs, flowRun{id: id, role: p.Role, startedBy: f.takeRequested(id), from: ev.Seq, last: ev.Seq, at: ev.TS})
			if len(f.runs) > envelope.MaxRuns {
				f.runs = f.runs[len(f.runs)-envelope.MaxRuns:]
			}
		case "left":
			if r := f.run(id); r != nil {
				r.to, r.leftAt = ev.Seq, ev.TS
				r.last = max(r.last, ev.Seq)
			}
		}
		return
	}

	if ev.Type == envelope.Message && ev.RunID == "" && ev.Actor.Kind == envelope.ActorHuman {
		f.noteHuman(ev)
		return
	}

	r := f.run(ev.RunID)
	if r == nil {
		return
	}
	r.last = max(r.last, ev.Seq)
	switch ev.Type {
	case envelope.ToolResult:
		var t envelope.ToolResultPayload
		if json.Unmarshal(ev.Payload, &t) != nil {
			return
		}
		if t.Status == "ok" {
			r.tools.OK++
		} else {
			r.tools.Failed++
		}
	case envelope.Message:
		var m envelope.MessagePayload
		if json.Unmarshal(ev.Payload, &m) == nil && m.Kind == envelope.KindJudgeVerdict {
			r.judge.Count++
			r.judge.Last = m.Verdict
		}
	case envelope.Screenshot:
		r.shots++
	case envelope.Handoff:
		var h envelope.HandoffPayload
		if json.Unmarshal(ev.Payload, &h) != nil {
			return
		}
		r.handoff, r.scoped, r.split = handoffLine(h.Summary), h.Scope != nil, h.Split != nil
	}
}

// noteHuman keeps a human's message to be counted on the nodes open at its seq. Only a human
// actor counts: system actors are not humans, since sponsored principals and the factory's
// narration both post as system, while humans acting through Slack are recorded as human. A
// steering message counts as steered, one with no delivery as chat, a queued one on no node (it
// waits for the next run).
func (f *flowState) noteHuman(ev envelope.Event) {
	var m envelope.MessagePayload
	if json.Unmarshal(ev.Payload, &m) != nil || m.Kind == envelope.KindTeamComment ||
		(m.Delivery != envelope.DeliverySteering && m.Delivery != envelope.DeliveryNone) {
		return
	}
	f.human = append(f.human, humanMsg{ev.Seq, m.Delivery == envelope.DeliverySteering})
	if len(f.human) > maxHumanMsgs {
		f.human = f.human[len(f.human)-maxHumanMsgs:]
	}
}

// MostSteered is the most messages people sent to one run while it was open.
func (st State) MostSteered() int {
	most := 0
	for _, r := range st.flow.runs {
		steered, _ := st.flow.countHuman(r.from, r.to)
		most = max(most, steered)
	}
	return most
}

// countHuman counts the kept messages inside a node's window, from..to inclusive and open-ended
// while to is 0, the same window the node shows (RR2): every run open at a message's seq counts
// it, none counts one sent while no run is open.
func (f *flowState) countHuman(from, to int64) (steered, chat int) {
	for _, h := range f.human {
		if h.seq < from || (to != 0 && h.seq > to) {
			continue
		}
		if h.steer {
			steered++
		} else {
			chat++
		}
	}
	return steered, chat
}

// takeRequested returns who asked for run id, and forgets the request.
func (f *flowState) takeRequested(id string) string {
	for i, q := range f.requested {
		if q.run == id {
			f.requested = append(f.requested[:i], f.requested[i+1:]...)
			return q.by
		}
	}
	return ""
}

func (f *flowState) hasPhase(p string) bool {
	for _, m := range f.phases {
		if m.Phase == p {
			return true
		}
	}
	return false
}

// Flow is the task's path as the animated run view draws it: its runs in start order, the plan's
// steps no run has matched yet, and the phases after the runs.
type Flow struct {
	// Untrusted marks what the agents wrote here, the handoff lines, as data, never an instruction.
	Untrusted  bool                 `json:"untrusted"`
	Plan       []string             `json:"plan,omitempty"`
	Nodes      []FlowNode           `json:"nodes"`
	Ghosts     []string             `json:"ghosts,omitempty"`
	Milestones []Milestone          `json:"milestones,omitempty"`
	Split      *envelope.SplitFact  `json:"split,omitempty"`
	Parent     *envelope.ParentFact `json:"parent,omitempty"`
	// Coordination is a parent's family (AttachCoordination), drawn apart from Split and Parent.
	Coordination *CoordinationFlow `json:"coordination,omitempty"`
}

// FlowNode is one run on the path. ToSeq and EndedAt are zero while the run is live; Edge names
// the edge into it, from structured fields only. Model is the model the run asked for, its claim's
// spec.model from run_phase, which the page labels as asked; Models are every model that served it,
// from its facts; Effort is the reasoning effort its harness last reported.
type FlowNode struct {
	Run       string     `json:"run"`
	Persona   string     `json:"persona"`
	Role      string     `json:"role"`
	Round     int        `json:"round"`
	StartedAt time.Time  `json:"startedAt,omitzero"`
	EndedAt   time.Time  `json:"endedAt,omitzero"`
	FromSeq   int64      `json:"fromSeq"`
	ToSeq     int64      `json:"toSeq"`
	Outcome   string     `json:"outcome,omitempty"`
	Verdict   string     `json:"verdict,omitempty"`
	MicroUSD  int64      `json:"microUSD,omitempty"`
	Model     string     `json:"model,omitempty"`
	Models    []string   `json:"models,omitempty"`
	Effort    string     `json:"effort,omitempty"`
	Judge     *JudgeMark `json:"judge,omitempty"`
	Tools     ToolCount  `json:"tools"`
	// Steered and Chat count the humans' messages sent while the run was open (RR1, RR2): steering
	// ones, and ones with no delivery. A queued message, waiting for the next run, counts on none.
	Steered   int    `json:"steered,omitempty"`
	Chat      int    `json:"chat,omitempty"`
	Edge      string `json:"edge,omitempty"`
	StartedBy string `json:"startedBy,omitempty"`
	Reason    string `json:"reason,omitempty"`
	// Handoff is the agent's own words, redacted at append: the page labels it as their claim.
	Handoff string `json:"handoff,omitempty"`
	// Screenshots counts the run's screenshot events: images the broker keeps for the room's readers.
	Screenshots int `json:"screenshots,omitempty"`
}

// maxFlowModels bounds a node's served models: the Task CRD's own bound.
const maxFlowModels = 8

// maxFlowField bounds a node's free-text field, its end reason among them, in bytes.
const maxFlowField = 64

// terminalPhase reports whether a task phase closes the path (animated run view, decision 5).
func terminalPhase(p string) bool {
	switch p {
	case "Merged", "Done", "Reverted", "Escalated", "Closed", "Stopped", "NoOp", "Rejected":
		return true
	}
	return false
}

// pathDone reports whether no run is ahead of a task: its phase closes the path, the merge is behind
// it, or its parts took over. The factory sets Verifying once an auto-merge landed, never Merged; a
// split parent waits in Split on its parts, not terminal, and runs nothing more itself.
func pathDone(f *envelope.TaskFacts) bool {
	return terminalPhase(f.Phase) || f.Phase == "Verifying" || f.Split != nil
}

// triggerEdges are the edges a run's trigger names.
func triggerEdges() map[string]string {
	return map[string]string{"ci": "CI red", "human": "changes requested", "retry": "retry", "resume": "resumed"}
}

// newRound reports whether an edge starts a round: a reviewer's changes, a maintainer's or red CI.
func newRound(edge string) bool {
	return edge == "CI red" || edge == "changes requested" || edge == "changes"
}

type flowJoin struct {
	node    FlowNode
	trigger string
	scoped  bool
	split   bool
}

// flowView is the flow section of st, nil when the rail is hidden: a room without task facts
// and fewer than two runs.
func flowView(st State) *Flow {
	var joins []flowJoin
	inFacts := map[string]bool{}
	if st.Facts != nil {
		for _, rf := range st.Facts.Runs {
			inFacts[rf.ID] = true
			joins = append(joins, joinRun(&st.flow, &rf, st.flow.run(rf.ID)))
		}
	}
	for i := range st.flow.runs {
		if r := &st.flow.runs[i]; !inFacts[r.id] {
			joins = append(joins, joinRun(&st.flow, nil, r))
		}
	}
	slices.SortStableFunc(joins, func(a, b flowJoin) int {
		if c := a.node.StartedAt.Compare(b.node.StartedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.node.FromSeq, b.node.FromSeq)
	})
	if len(joins) > envelope.MaxRuns {
		joins = joins[len(joins)-envelope.MaxRuns:]
	}
	if st.Facts == nil && len(joins) < 2 {
		return nil
	}

	fl := &Flow{Untrusted: true, Nodes: make([]FlowNode, 0, len(joins)), Milestones: slices.Clone(st.flow.phases)}
	var pr *envelope.PRFact
	if f := st.Facts; f != nil {
		fl.Plan, pr = slices.Clone(f.Plan), f.PR
		if f.Split != nil {
			s := envelope.SplitFact{Of: f.Split.Of}
			if len(f.Split.Parts) > 0 {
				s.Parts = make([]envelope.PartFact, len(f.Split.Parts))
				for i, p := range f.Split.Parts {
					cp := p
					cp.Outcome = plainField(p.Outcome)
					cp.State = plainField(p.State)
					cp.Phase = plainField(p.Phase)
					cp.Strip = plainBound(p.Strip, envelope.MaxPartStrip)
					cp.DependsOn = slices.Clone(p.DependsOn)
					if len(p.Runs) > 0 {
						cp.Runs = make([]envelope.PartRunFact, len(p.Runs))
						for j, pr := range p.Runs {
							pr.ID = plainField(pr.ID)
							pr.Role = plainField(pr.Role)
							pr.Outcome = plainField(pr.Outcome)
							pr.Verdict = plainField(pr.Verdict)
							if pr.Persona != "" && !envelope.ValidPersona(pr.Persona) {
								pr.Persona = "unknown"
							}
							cp.Runs[j] = pr
						}
					}
					s.Parts[i] = cp
				}
			}
			fl.Split = &s
		}
		if f.Parent != nil {
			p := *f.Parent
			fl.Parent = &p
		}
	}
	round, cursor := 1, 0
	for i, j := range joins {
		n := j.node
		if i > 0 {
			n.Edge = edgeInto(j, joins[i-1], pr)
		}
		if newRound(n.Edge) {
			round++
		}
		n.Round = round
		if k := slices.Index(fl.Plan[min(cursor, len(fl.Plan)):], n.Persona); k >= 0 {
			cursor += k + 1
		}
		fl.Nodes = append(fl.Nodes, n)
	}
	// A sealed room refuses new facts, so its task's last phase is stale and no run can join.
	if st.Facts != nil && st.Sealed == "" && !pathDone(st.Facts) && cursor < len(fl.Plan) {
		fl.Ghosts = slices.Clone(fl.Plan[cursor:])
	}
	return fl
}

// Strip renders a flow as a one-line path strip: done (✓), running (●), failed/stopped (✗), and
// planned (○), by persona. Multiple review rounds fold to the latest round. A split parent's strip
// appends a summary of its parts. Empty when there is neither a node, a plan, nor a split.
func Strip(f *Flow) string { return strip(f, false) }

// StripWithDurations renders the same path strip as Strip, appending each finished node's rounded
// minutes (or "<1m" for 1..59s) when both StartedAt and EndedAt are set.
func StripWithDurations(f *Flow) string { return strip(f, true) }

func strip(f *Flow, withDurations bool) string {
	if f == nil || (len(f.Nodes) == 0 && len(f.Ghosts) == 0 && len(f.Plan) == 0 && f.Split == nil) {
		return ""
	}
	ghosts := f.Ghosts
	if ghosts == nil && len(f.Plan) > 0 && !flowStripEnded(f) {
		cursor := 0
		for _, n := range f.Nodes {
			p := cmp.Or(n.Persona, n.Role)
			if k := slices.Index(f.Plan[min(cursor, len(f.Plan)):], p); k >= 0 {
				cursor += k + 1
			}
		}
		if cursor < len(f.Plan) {
			ghosts = f.Plan[cursor:]
		}
	}
	maxRound := 1
	for _, n := range f.Nodes {
		if n.Round > maxRound {
			maxRound = n.Round
		}
	}
	nodeToken := func(n FlowNode) string {
		name := cmp.Or(n.Persona, n.Role)
		mark := "✗"
		switch {
		case n.Outcome == "" && n.EndedAt.IsZero():
			mark = "●"
		case n.Outcome == envelope.OutcomeSucceeded:
			mark = "✓"
		}
		tok := name + " " + mark
		if withDurations && !n.StartedAt.IsZero() && !n.EndedAt.IsZero() {
			if d := n.EndedAt.Sub(n.StartedAt); d >= time.Minute {
				tok += fmt.Sprintf(" %dm", int(d.Round(time.Minute)/time.Minute))
			} else if d > 0 {
				tok += " <1m"
			}
		}
		return tok
	}
	var parts []string
	if maxRound > 1 {
		var roundParts []string
		for _, n := range f.Nodes {
			if n.Round == maxRound {
				roundParts = append(roundParts, nodeToken(n))
			}
		}
		parts = append(parts, fmt.Sprintf("round %d", maxRound), strings.Join(roundParts, " → "))
		for _, g := range ghosts {
			parts = append(parts, g+" ○")
		}
	} else {
		for _, n := range f.Nodes {
			parts = append(parts, nodeToken(n))
		}
		for _, g := range ghosts {
			parts = append(parts, g+" ○")
		}
	}
	if sp := SplitSummary(f.Split); sp != "" {
		parts = append(parts, sp)
	}
	return strings.Join(parts, " · ")
}

// PartState returns the closed display state of a split part: "merged", "working", "waiting"
// (or "waiting for #N"), "queued", "escalated", "dropped", "reverted", "stopped", or "closed".
// It reads only closed vocabulary words and positive integer dependency numbers.
func PartState(p envelope.PartFact) string {
	switch p.Outcome {
	case "landed":
		return "merged"
	case "dropped":
		return "dropped"
	case "reverted":
		return "reverted"
	}
	waitingLabel := func() string {
		if len(p.DependsOn) > 0 {
			refs := make([]string, 0, len(p.DependsOn))
			for _, d := range p.DependsOn {
				if d > 0 {
					refs = append(refs, fmt.Sprintf("#%d", d))
				}
			}
			if len(refs) > 0 {
				return "waiting for " + strings.Join(refs, ", ")
			}
		}
		return "waiting"
	}
	switch p.State {
	case "merged", "done":
		return "merged"
	case "working", "running":
		return "working"
	case "waiting":
		return waitingLabel()
	case "queued":
		if len(p.DependsOn) > 0 {
			return waitingLabel()
		}
		return "queued"
	case "escalated":
		return "escalated"
	case "dropped":
		return "dropped"
	case "reverted":
		return "reverted"
	case "stopped":
		return "stopped"
	case "closed":
		return "closed"
	}
	switch p.Phase {
	case "Done", "Merged":
		return "merged"
	case "Reverted":
		return "reverted"
	case "Escalated":
		return "escalated"
	case "Stopped":
		return "stopped"
	case "Closed":
		return "closed"
	case "AwaitingHuman":
		return "waiting"
	case "Received", "Triaged", "Queued":
		if len(p.DependsOn) > 0 {
			return waitingLabel()
		}
		return "queued"
	case "Implementing", "Reviewing", "AwaitingCI", "AutoMerging", "Verifying":
		return "working"
	}
	if len(p.DependsOn) > 0 {
		return waitingLabel()
	}
	return "working"
}

// SplitSummary renders one summary line for a parent split task, e.g.
// "3 parts: 1 merged · 1 working · 1 waiting for #12". Empty when s is nil or has no parts.
func SplitSummary(s *envelope.SplitFact) string {
	if s == nil {
		return ""
	}
	total := max(s.Of, len(s.Parts))
	if total <= 0 {
		return ""
	}
	byIndex := make(map[int]envelope.PartFact, len(s.Parts))
	for _, p := range s.Parts {
		byIndex[p.Index] = p
	}
	counts := map[string]int{}
	var waitLabels []string
	for idx := 1; idx <= total; idx++ {
		p, ok := byIndex[idx]
		st := "queued"
		if ok {
			st = PartState(p)
		}
		if strings.HasPrefix(st, "waiting") && counts[st] == 0 {
			waitLabels = append(waitLabels, st)
		}
		counts[st]++
	}
	var segs []string
	add := func(label string) {
		if n := counts[label]; n > 0 {
			segs = append(segs, fmt.Sprintf("%d %s", n, label))
		}
	}
	add("merged")
	add("working")
	for _, wl := range waitLabels {
		add(wl)
	}
	add("queued")
	add("escalated")
	add("dropped")
	add("reverted")
	add("stopped")
	add("closed")
	noun := "parts"
	if total == 1 {
		noun = "part"
	}
	return fmt.Sprintf("%d %s: %s", total, noun, strings.Join(segs, " · "))
}

func flowStripEnded(f *Flow) bool {
	if f.Split != nil {
		return true
	}
	for _, m := range f.Milestones {
		if terminalPhase(m.Phase) || m.Phase == "Verifying" {
			return true
		}
	}
	return false
}

// joinRun is one node from a run's facts, its log, or both. Everything taken from the log is
// bounded here: it is rendered as text.
func joinRun(human *flowState, rf *envelope.RunFact, r *flowRun) flowJoin {
	var j flowJoin
	n := &j.node
	if rf != nil {
		n.Run, n.Role, n.Persona, j.trigger = rf.ID, rf.Role, rf.Persona, rf.Trigger
		n.StartedAt, n.EndedAt, n.Outcome, n.Verdict, n.MicroUSD = rf.StartedAt, rf.EndedAt, rf.Outcome, rf.Verdict, rf.MicroUSD
		if p := rf.Provenance; p != nil {
			for _, m := range p.ServedModels {
				if envelope.ValidModel(m) && len(n.Models) < maxFlowModels {
					n.Models = append(n.Models, m)
				}
			}
		}
	}
	if r != nil {
		n.Run = r.id
		if n.Role == "" {
			n.Role = r.role
		}
		if n.StartedAt.IsZero() {
			n.StartedAt = r.at
		}
		if n.EndedAt.IsZero() {
			n.EndedAt = r.leftAt // a manual room's facts, or facts that lag: a run that left is over
		}
		n.FromSeq, n.ToSeq = r.from, r.to
		if n.ToSeq == 0 && rf != nil && (!rf.EndedAt.IsZero() || rf.Outcome != "") {
			n.ToSeq = r.last // a lost or superseded run never left
		}
		if envelope.ValidModel(r.model) {
			n.Model = r.model
		}
		if r.judge.Count > 0 {
			jm := r.judge
			if jm.Last != "met" && jm.Last != "not_yet" && jm.Last != "impossible" {
				jm.Last = ""
			}
			n.Judge = &jm
		}
		n.Effort = r.effort
		n.Tools, n.StartedBy, n.Reason, n.Handoff = r.tools, r.startedBy, r.reason, r.handoff
		n.Steered, n.Chat = human.countHuman(n.FromSeq, n.ToSeq)
		n.Screenshots = r.shots
		j.scoped, j.split = r.scoped, r.split
	}
	// The fold reads the log unvalidated. The model, effort, judge, persona and handoff are bounded
	// on their own, and an edge comes from a fixed table.
	for _, s := range []*string{&n.Run, &n.Role, &n.Outcome, &n.Verdict, &n.StartedBy, &n.Reason} {
		*s = plainField(*s)
	}
	if n.Persona == "" {
		n.Persona = n.Role
		// Remove once no room from before persona remains within retention (animated run view, decision 3).
		if n.Role == "triager" && j.scoped {
			n.Persona = "scoper"
		}
	}
	if !envelope.ValidPersona(n.Persona) {
		n.Persona = "unknown" // the fold reads facts unvalidated, and the role has no persona's bound
	}
	return j
}

// edgeInto is the edge from prev into j, from structured fields only (animated run view, decision 13).
func edgeInto(j, prev flowJoin, pr *envelope.PRFact) string {
	switch {
	case prev.split: // before scoped: a split handoff always carries its scope too
		return "split"
	case prev.scoped:
		return "plan"
	case triggerEdges()[j.trigger] != "":
		return triggerEdges()[j.trigger]
	case j.node.Role == "implementer" && prev.node.Role == "reviewer" && prev.node.Verdict == "changes":
		return "changes"
	case prev.node.Role == "tester":
		return "failing test"
	case j.node.Role == "reviewer" && pr != nil:
		return fmt.Sprintf("PR #%d", pr.Number)
	}
	return ""
}

// lineEnd is a rune a renderer may break a line on.
func lineEnd(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', '\u0085', '\u2028', '\u2029':
		return true
	}
	return false
}

// plainText is s on one line, without control or format characters: bidi overrides and zero-width
// characters reorder or hide what a reader sees, and MCP's text() lets them through.
func plainText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || lineEnd(r):
			return ' '
		case envelope.Control(r) || r == utf8.RuneError:
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
}

// handoffLine is a handoff summary's first line, plain, at most maxHandoffLine runes: a longer one ends
// at a word, with an ellipsis that says it was cut.
func handoffLine(summary string) string {
	if i := strings.IndexFunc(summary, lineEnd); i >= 0 {
		summary = summary[:i]
	}
	line := plainText(summary)
	rs := []rune(line)
	if len(rs) <= maxHandoffLine {
		return line
	}
	line = string(rs[:maxHandoffLine-1])
	at := len(line)
	if strings.Count(line, "`")%2 == 1 { // the cut fell inside code: the page would show a lone backtick
		at = strings.LastIndexByte(line, '`')
	} else if rs[maxHandoffLine-1] != ' ' {
		at = strings.LastIndexByte(line, ' ')
	}
	if at >= len(line)/2 { // else one long word fills the line, and stepping back would empty it
		line = line[:at]
	}
	return strings.TrimRight(line, " ") + "…"
}

// plainField is s as plainText, cut to maxFlowField bytes on a rune boundary.
func plainField(s string) string { return plainBound(s, maxFlowField) }

// plainBound is s as plainText, cut to limit bytes on a rune boundary.
func plainBound(s string, limit int) string {
	s = plainText(s)
	for len(s) > limit {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}
