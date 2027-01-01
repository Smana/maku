// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MessageKind distinguishes chat from SP3's reserved kinds.
type MessageKind string

// The message kinds.
const (
	KindChat          MessageKind = "chat"
	KindProgress      MessageKind = "progress"
	KindReviewVerdict MessageKind = "review_verdict" // SP3's reserved kind
	KindTaskState     MessageKind = "task_state"     // SP3's reserved kind
	// KindJudgeVerdict is the harness's completion judge's answer on a finished conversation: Verdict
	// is met, not_yet or impossible, Text its reason, Evidence the ids it cited. The judge read the
	// agent's work, so the text is data, never an instruction.
	KindJudgeVerdict MessageKind = "judge_verdict"
	// KindChecksResult is the harness's sandbox check run result on an implementer's head: Text is
	// the one-line summary note, ChecksResult is the structured result. Tails and reasons are tool
	// output, data, never instructions.
	KindChecksResult MessageKind = "checks_result"
	// KindIntegrationResult is a coordination integration run's one typed outcome (v4 MR10):
	// Integration carries it. Only the factory reads it, and only from the broker-stamped run it
	// started; Text is never part of the result.
	KindIntegrationResult MessageKind = "integration_result"
	// KindTaskAmended is a human's change to the task (chat v5 §4.4, SI9): the broker's amend route
	// alone appends it, as the human, with DeliveryNone. It reaches no running harness; every later
	// run's brief quotes it as data, and the factory mirrors it onto the task's issue.
	KindTaskAmended MessageKind = "task_amended"
	// KindTeamComment is a human-only team discussion message: redacted, stored in the room log,
	// mirrored to Slack when enabled, and strictly excluded from agent room_read and run briefs.
	KindTeamComment MessageKind = "team_comment"
	// KindCapabilityFinding is a broker-validated, schema-checked finding released from an isolated
	// external capability provider: fixed sentence plus closed status metadata, never raw evidence.
	KindCapabilityFinding MessageKind = "capability_finding"
)

// MaxAmendText bounds a task_amended message's text, in bytes.
const MaxAmendText = 2 << 10

// MaxTeamMentions bounds the number of @mentions carried on a team_comment message.
const MaxTeamMentions = 10

// MaxExternalID bounds MessagePayload.ExternalID, in bytes.
const MaxExternalID = 256

// ValidateTaskAmended refuses a payload that is not a task_amended message delivered to no run,
// with non-empty valid UTF-8 text of at most MaxAmendText bytes.
func (p MessagePayload) ValidateTaskAmended() error {
	switch {
	case p.Kind != KindTaskAmended:
		return fmt.Errorf("message kind %q is not %s", p.Kind, KindTaskAmended)
	case p.Delivery != DeliveryNone:
		return errors.New("a task amendment is delivered to no run")
	case strings.TrimSpace(p.Text) == "" || len(p.Text) > MaxAmendText || !utf8.ValidString(p.Text):
		return fmt.Errorf("a task amendment is 1 to %d bytes of UTF-8 text", MaxAmendText)
	case p.Proof != "" && p.Proof != ProofSigned && p.Proof != ProofUnsigned:
		return fmt.Errorf("a task amendment's proof is %s or %s", ProofSigned, ProofUnsigned)
	}
	return nil
}

// Delivery is how a message reaches a running agent.
type Delivery string

// The delivery modes.
const (
	DeliveryNone     Delivery = "none"
	DeliveryQueued   Delivery = "queued"
	DeliverySteering Delivery = "steering"
)

// MessagePayload is a message event's payload.
type MessagePayload struct {
	Kind     MessageKind `json:"kind"`
	Text     string      `json:"text"`
	To       []string    `json:"to,omitempty"`
	Delivery Delivery    `json:"delivery"`
	Verdict  string      `json:"verdict,omitempty"`  // approve | changes (review_verdict); met | not_yet | impossible (judge_verdict)
	Evidence []string    `json:"evidence,omitempty"` // the ids a judge_verdict cited
	// JudgeUsage is the tokens the completion judge used so far in the run, on a judge_verdict: the harness's
	// report, never a meter. Additive.
	JudgeUsage *JudgeUsage `json:"judgeUsage,omitempty"`
	Commit     string      `json:"commit,omitempty"`
	// PullRequest is the pull request a review_verdict is about (SP2 design §3).
	// Additive: C4 v1's envelope is unchanged, and SP3 reads it (ruling P29).
	PullRequest string `json:"pullRequest,omitempty"`
	// Checks is what a review_verdict's run was asked to check, the acceptance the factory wrote on
	// its claim (runwatch.ReviewChecksAnnotation): set by room_verdict on an approve with no text
	// only, never from the model's arguments. Additive.
	Checks string `json:"checks,omitempty"`
	// ChecksResult is a checks_result message's structured sandbox check outcome.
	ChecksResult *ChecksResult `json:"checksResult,omitempty"`
	// Integration is an integration_result's outcome (v4 MR10).
	Integration *IntegrationResult `json:"integration,omitempty"`
	// Output is a safe-output event's record (hardening UH4).
	Output *OutputRecord `json:"output,omitempty"`
	// Input is an input_read record (hardening UH7, HR35): counts and levels, never text.
	Input *InputReadRecord `json:"input,omitempty"`
	// Skill is a skills_pinned or skill_loaded record (skills for task runs): names, a commit and
	// codes, never a skill's text. Additive; only the broker writes one.
	Skill *SkillRecord `json:"skill,omitempty"`
	// Proof is how a chat action that wrote this message reached the broker (v5 §3.1), as
	// ApprovalDecidedPayload.Proof: "signed" or "unsigned" on a chat steer's queued message and a
	// chat amendment's task_amended. Additive; only the broker's chat routes set it, and every other
	// writer (a bridge, a room act) is refused one.
	Proof string `json:"proof,omitempty"`
	// Timings is a run_timings message's numeric-only phase breakdown, check run count, and step count.
	Timings *RunTimings `json:"timings,omitempty"`
	// Via names the human surface that wrote a message ("web", "slack", or "cli"). Additive.
	Via string `json:"via,omitempty"`
	// Mentions are resolved GitHub user logins @mentioned in a team_comment, at most MaxTeamMentions. Additive.
	Mentions []string `json:"mentions,omitempty"`
	// ExternalID is an optional provider deduplication key (e.g. "slack:C0123:173456.000100") on
	// a team_comment mirrored from chat, at most MaxExternalID bytes of plain text. Additive.
	ExternalID string `json:"externalId,omitempty"`
	// CapabilityFinding is a broker-released cloud capability finding (external capabilities v1):
	// closed enum status and identifiers only, never raw provider data.
	CapabilityFinding *CapabilityFindingRecord `json:"capabilityFinding,omitempty"`
}

// maxJudgeTokens bounds each count of a JudgeUsage: far above any run, and far below an overflow once priced.
const maxJudgeTokens = 1_000_000_000

var judgeModel = regexp.MustCompile(`^[A-Za-z0-9._:@/-]{0,128}$`)

// JudgeUsage is what a run's completion judge used, summed over its calls. InputTokens counts CachedTokens inside it.
type JudgeUsage struct {
	Model        string `json:"model,omitempty"` // the model that answered
	InputTokens  int64  `json:"inputTokens,omitempty"`
	CachedTokens int64  `json:"cachedTokens,omitempty"`
	OutputTokens int64  `json:"outputTokens,omitempty"`
}

// Validate refuses a model that is not a plain name and counts that are not counts.
func (u JudgeUsage) Validate() error {
	switch {
	case !judgeModel.MatchString(u.Model):
		return errors.New("the judge's model is at most 128 letters, digits and ._:@/-")
	case min(u.InputTokens, u.CachedTokens, u.OutputTokens) < 0 || max(u.InputTokens, u.OutputTokens) > maxJudgeTokens:
		return fmt.Errorf("the judge's tokens are 0 to %d", maxJudgeTokens)
	case u.CachedTokens > u.InputTokens:
		return errors.New("the judge's cached tokens are part of its input")
	}
	return nil
}

// CapabilityFindingRecord is the closed, secret-free metadata stored on a capability_finding message.
type CapabilityFindingRecord struct {
	GrantID       string `json:"grantId"`
	OperationID   string `json:"operationId"`
	BindingID     string `json:"bindingId"`
	Operation     string `json:"operation"`
	Target        string `json:"target"`
	Environment   string `json:"environment"`
	Schema        string `json:"schema"`
	Status        string `json:"status"`
	FindingDigest string `json:"findingDigest"`
}

func validCommentVia(v string) bool {
	switch v {
	case "", "web", "slack", "cli":
		return true
	}
	return false
}

func validMentionLogin(s string) bool {
	return ValidLogin(s) && !strings.HasSuffix(s, "[bot]")
}

// ValidateTeamComment refuses a payload that is not a team_comment delivered to no run,
// with non-empty valid UTF-8 text of at most MaxHumanMessage bytes (no control or format chars
// other than tab, newline and carriage return), an optional known via surface ("web", "slack",
// "cli"), at most MaxTeamMentions valid GitHub user logins, and an optional plain externalId of
// at most MaxExternalID bytes. Error messages stay closed and never echo untrusted input.
func (p MessagePayload) ValidateTeamComment() error {
	switch {
	case p.Kind != KindTeamComment:
		return errors.New("message kind is not team_comment")
	case p.Delivery != DeliveryNone:
		return errors.New("a team comment is delivered to no run")
	case strings.TrimSpace(p.Text) == "" || len(p.Text) > MaxHumanMessage || !utf8.ValidString(p.Text):
		return fmt.Errorf("a team comment is 1 to %d bytes of UTF-8 text", MaxHumanMessage)
	case strings.ContainsFunc(p.Text, func(r rune) bool { return Control(r) && r != '\r' }):
		return errors.New("a team comment contains disallowed control or format characters")
	case !validCommentVia(p.Via):
		return errors.New("a team comment's via must be web, slack, or cli")
	case len(p.Mentions) > MaxTeamMentions:
		return fmt.Errorf("a team comment has at most %d mentions", MaxTeamMentions)
	case !plainPartText(p.ExternalID, MaxExternalID):
		return fmt.Errorf("a team comment's externalId is at most %d bytes of plain text", MaxExternalID)
	case p.Proof != "" && p.Proof != ProofSigned && p.Proof != ProofUnsigned:
		return fmt.Errorf("a team comment's proof is %s or %s", ProofSigned, ProofUnsigned)
	}
	for _, m := range p.Mentions {
		if !validMentionLogin(m) {
			return errors.New("a team comment mention must be a valid GitHub login")
		}
	}
	return nil
}

// ExtractMentions extracts deduplicated lowercase GitHub user logins from @login tokens in text,
// preserving first-seen order and capping at MaxTeamMentions. Email addresses, dotted/scoped
// identifiers, inline code spans, and fenced code blocks are ignored.
func ExtractMentions(text string) []string {
	var out []string
	var seen map[string]struct{}
	for i := 0; i < len(text); {
		if i == 0 || text[i-1] == '\n' {
			if after, ok := skipFencedBlock(text, i); ok {
				i = after
				continue
			}
		}
		if text[i] == '`' {
			i = skipInlineCode(text, i)
			continue
		}
		if text[i] != '@' {
			i++
			continue
		}
		if i > 0 && !validMentionBefore(text[:i]) {
			i++
			continue
		}
		j := i + 1
		for j < len(text) && isLoginChar(text[j]) {
			j++
		}
		cand := text[i+1 : j]
		if cand != "" && validMentionAfter(text[j:]) && validMentionLogin(cand) {
			lower := strings.ToLower(cand)
			if seen == nil {
				seen = make(map[string]struct{})
			}
			if _, dup := seen[lower]; !dup {
				seen[lower] = struct{}{}
				out = append(out, lower)
				if len(out) == MaxTeamMentions {
					return out
				}
			}
		}
		if j == i+1 {
			i++
		} else {
			i = j
		}
	}
	return out
}

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func isLoginChar(b byte) bool {
	return isASCIIAlnum(b) || b == '-'
}

func validMentionBefore(prefix string) bool {
	r, _ := utf8.DecodeLastRuneInString(prefix)
	if r == utf8.RuneError || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || Control(r) {
		return false
	}
	switch r {
	case '_', '.', '+', '-', '%', '/', '@':
		return false
	}
	return true
}

func validMentionAfter(rest string) bool {
	if rest == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	if r == utf8.RuneError || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || (Control(r) && r != '\r') {
		return false
	}
	switch r {
	case '_', '@', '/', '[':
		return false
	case '.':
		if len(rest) == 1 {
			return true
		}
		next, _ := utf8.DecodeRuneInString(rest[1:])
		return next != utf8.RuneError && !unicode.IsLetter(next) && !unicode.IsDigit(next) && !unicode.IsMark(next) && next != '_'
	}
	return true
}

func skipFencedBlock(text string, lineStart int) (int, bool) {
	p := lineStart
	for p < len(text) && p-lineStart < 3 && text[p] == ' ' {
		p++
	}
	if p >= len(text) || (text[p] != '`' && text[p] != '~') {
		return 0, false
	}
	ch := text[p]
	fenceLen := 0
	for p+fenceLen < len(text) && text[p+fenceLen] == ch {
		fenceLen++
	}
	if fenceLen < 3 {
		return 0, false
	}
	var info string
	var next int
	if eol := strings.IndexByte(text[p+fenceLen:], '\n'); eol < 0 {
		info = text[p+fenceLen:]
		next = len(text)
	} else {
		info = text[p+fenceLen : p+fenceLen+eol]
		next = p + fenceLen + eol + 1
	}
	if ch == '`' && strings.IndexByte(info, '`') >= 0 {
		// CommonMark: backtick fence info strings cannot contain backticks; treat as inline code.
		return 0, false
	}
	for next < len(text) {
		var line string
		var after int
		if le := strings.IndexByte(text[next:], '\n'); le < 0 {
			line = text[next:]
			after = len(text)
		} else {
			line = text[next : next+le]
			after = next + le + 1
		}
		if isClosingFence(line, ch, fenceLen) {
			return after, true
		}
		next = after
	}
	return len(text), true
}

func isClosingFence(line string, ch byte, minLen int) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	n := 0
	for i+n < len(line) && line[i+n] == ch {
		n++
	}
	if n < minLen {
		return false
	}
	for j := i + n; j < len(line); j++ {
		if line[j] != ' ' && line[j] != '\t' && line[j] != '\r' {
			return false
		}
	}
	return true
}

func skipInlineCode(text string, start int) int {
	n := 0
	for start+n < len(text) && text[start+n] == '`' {
		n++
	}
	for j := start + n; j < len(text); {
		if text[j] == '\n' && isBlankLineAfter(text, j+1) {
			return start + n
		}
		if text[j] != '`' {
			j++
			continue
		}
		m := 0
		for j+m < len(text) && text[j+m] == '`' {
			m++
		}
		if m == n {
			return j + m
		}
		j += m
	}
	return start + n
}

func isBlankLineAfter(text string, pos int) bool {
	for pos < len(text) && (text[pos] == ' ' || text[pos] == '\t' || text[pos] == '\r') {
		pos++
	}
	return pos < len(text) && text[pos] == '\n'
}

// The integration states, as the Task CRD's status.result enumerates them. A run reports only a
// terminal one.
const (
	IntegrationPending = "pending"
	IntegrationPassed  = "passed"
	IntegrationFailed  = "failed"
)

// IntegrationStates are the values IntegrationResult.State may hold on the Task.
func IntegrationStates() []string {
	return []string{IntegrationPending, IntegrationPassed, IntegrationFailed}
}

// IntegrationResult mirrors the Task CRD's status.result field for field: this package imports no
// Kubernetes types, as it mirrors TaskScope, and the reconciler asserts the two agree.
type IntegrationResult struct {
	State        string `json:"state"`
	Reason       string `json:"reason,omitempty"`
	ManifestHash string `json:"manifestHash,omitempty"`
}

var (
	integrationReason = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	manifestHash      = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Validate refuses a result that is not passed or failed with a bounded snake_case reason and the
// exact 64-hex manifest hash: no prose ever becomes a result.
func (r IntegrationResult) Validate() error {
	switch {
	case r.State != IntegrationPassed && r.State != IntegrationFailed:
		return fmt.Errorf("integration state %q is not passed or failed", r.State)
	case r.Reason != "" && !integrationReason.MatchString(r.Reason):
		return errors.New("integration reason is at most 64 bytes of snake_case")
	case !manifestHash.MatchString(r.ManifestHash):
		return errors.New("integration manifest hash is not 64-hex")
	}
	return nil
}

// TurnPayload is a turn event's payload.
type TurnPayload struct {
	RunID  string `json:"runId"`
	TurnID string `json:"turnId"`
	Phase  string `json:"phase"` // started | completed | cancelled | failed
}

// ToolCallPayload is a tool_call event's payload.
type ToolCallPayload struct {
	CallID    string          `json:"callId"`
	Tool      string          `json:"tool"`
	Args      json.RawMessage `json:"args"`
	Class     string          `json:"class,omitempty"`
	Risk      string          `json:"risk,omitempty"`
	DecidedBy *string         `json:"decidedBy"` // policy | human | null
}

// ToolResultPayload is a tool_result event's payload.
type ToolResultPayload struct {
	CallID    string `json:"callId"`
	Status    string `json:"status"` // ok | error | rejected
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
	Bytes     int    `json:"bytes"`
}

// ApprovalRequestedPayload is an approval_requested event's payload.
type ApprovalRequestedPayload struct {
	ApprovalID string `json:"approvalId"`
	CallID     string `json:"callId"`
	Class      string `json:"class"`
	// Branch is the run's branch, set by the bridge for the classes it forwards (D5): the one
	// thing a forge.push approval binds. Empty for every other class and for older requests.
	Branch string `json:"branch,omitempty"`
	// Digest and Output bind a factory-requested forge.push approval to one push bundle's sha256
	// and the output id that carries it (hardening HR28, amending D5): the bundle exists before the
	// push, so its digest is what a maintainer approves. Empty on every other approval.
	Digest    string          `json:"digest,omitempty"`
	Output    string          `json:"output,omitempty"`
	Action    json.RawMessage `json:"action"` // the raw, redacted call (T3)
	ExpiresAt time.Time       `json:"expiresAt"`
	// Prompters are the principals who prompted the turn: with four-eyes on, none of
	// them may decide it. The page reads them to say who may.
	Prompters []string `json:"prompters,omitempty"`
}

// ApprovalDecidedPayload is an approval_decided event's payload.
type ApprovalDecidedPayload struct {
	ApprovalID string `json:"approvalId"`
	Decision   string `json:"decision"` // approved | denied | expired | superseded
	Reason     string `json:"reason,omitempty"`
	// Proof is how a chat decision reached the broker (v5 §3.1): "signed" when the broker verified
	// the provider's signature over the click, "unsigned" over a transport that signs nothing.
	// Empty for every other surface.
	Proof string `json:"proof,omitempty"`
}

// ChatActFact is one chat action on a task: its kind (stop, retry, answer, plan or split) and its
// proof word.
type ChatActFact struct {
	Kind  string `json:"kind"`
	Proof string `json:"proof"`
}

// ChatActKinds are the chat actions the factory records on a task.
func ChatActKinds() []string { return []string{"stop", "retry", "answer", "plan", "split"} }

// ValidProof reports whether p is a chat proof word.
func ValidProof(p string) bool { return p == ProofSigned || p == ProofUnsigned }

// The chat proof words an event records.
const (
	ProofSigned   = "signed"
	ProofUnsigned = "unsigned"
)

// ParticipantPayload is a participant event's payload.
type ParticipantPayload struct {
	Principal string `json:"principal"`
	Change    string `json:"change"` // joined | left | role_changed
	Role      string `json:"role,omitempty"`
	Approver  bool   `json:"approver,omitempty"`
}

// DriverPayload is a driver event's payload: the driver token moved.
type DriverPayload struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Epoch  int64  `json:"epoch"`
	Reason string `json:"reason"` // given | requested | taken | lease_expired
}

// OverlapAssessment is an outcome-overlap scoper's read-only classification. Citations name only
// candidate IDs supplied in its brief; the reconciler additionally checks them against those candidates.
type OverlapAssessment struct {
	Classification string   `json:"classification"`
	Citations      []string `json:"citations,omitempty"`
	Sources        []string `json:"sources,omitempty"`
	BlindSpots     []string `json:"blindSpots,omitempty"`
	Note           string   `json:"note,omitempty"`
}

// OverlapAssessmentSchema is the triager-only overlap property of room_handoff's input schema.
const OverlapAssessmentSchema = `{"type":"object","additionalProperties":false,"required":["classification"],"properties":{` +
	`"classification":{"type":"string","enum":["active_duplicate","completed_duplicate","prior_attempt","partial_overlap","unverified_overlap","no_match"]},` +
	`"citations":{"type":"array","maxItems":20,"items":{"type":"string","minLength":1,"maxLength":128}},` +
	`"sources":{"type":"array","maxItems":4,"items":{"type":"string","enum":["tasks","runs","rooms","github"]}},` +
	`"blindSpots":{"type":"array","maxItems":8,"items":{"type":"string","minLength":1,"maxLength":256}},` +
	`"note":{"type":"string","maxLength":512}}}`

// ErrOverlapAssessment is every refusal of an assessment's bounded shape.
var ErrOverlapAssessment = errors.New("overlap: one known classification; at most 20 citations, four checked sources and eight blind spots")

// Validate checks the assessment's independent shape and bounds. Candidate-specific claims are the
// reconciler's contract: only it knows which IDs and active candidates were actually supplied.
func (a OverlapAssessment) Validate() error {
	classifications := []string{"active_duplicate", "completed_duplicate", "prior_attempt", "partial_overlap", "unverified_overlap", "no_match"}
	sources := []string{"tasks", "runs", "rooms", "github"}
	text := func(s string, limit int, required bool) bool {
		return (!required || strings.TrimSpace(s) != "") && len(s) <= limit && utf8.ValidString(s) && !strings.ContainsFunc(s, Control)
	}
	list := func(values []string, limit, each int) bool {
		if len(values) > limit {
			return false
		}
		for _, value := range values {
			if !text(value, each, true) {
				return false
			}
		}
		return true
	}
	good := slices.Contains(classifications, a.Classification) && list(a.Citations, 20, 128) && list(a.BlindSpots, 8, 256) &&
		text(a.Note, 512, false) && len(a.Sources) <= 4
	for _, source := range a.Sources {
		good = good && slices.Contains(sources, source)
	}
	if !good {
		return ErrOverlapAssessment
	}
	return nil
}

// HandoffPayload is a handoff event's payload: work passed between roles.
type HandoffPayload struct {
	FromRole string `json:"fromRole"`
	ToRole   string `json:"toRole"`
	Summary  string `json:"summary"`
	Commit   string `json:"commit"`
	Branch   string `json:"branch"`
	// Scope is the scoper's bounded task (scoper design SC6): a triager's handoff only.
	Scope *Scope `json:"scope,omitempty"`
	// Split is the scoper's second answer (splitter design SL2): a triager's handoff only, always
	// beside Scope, the whole task.
	Split *Split `json:"split,omitempty"`
	// Overlap is an outcome-overlap scoper's classification: a triager's handoff only.
	Overlap *OverlapAssessment `json:"overlap,omitempty"`
}

// MaxProgressNote bounds a progress note, in characters.
const MaxProgressNote = 280

// TaskFacts are what the factory knows about a room's task, written as state_changed{kind:task}
// so the room summary depends on the room log alone.
type TaskFacts struct {
	Phase  string `json:"phase"`
	Reason string `json:"reason,omitempty"`
	// Request is what the request said beside its text, which never enters the facts. Nil: not known.
	Request *RequestFact `json:"request,omitempty"`
	Run     *RunFact     `json:"run,omitempty"`
	Budget  *BudgetFact  `json:"budget,omitempty"`
	// Spend is the task's dollars, beside Budget's tokens (BudgetFact is unchanged).
	Spend *SpendFact `json:"spend,omitempty"`
	// SpendFinal is CD23: the Spend beside it is the task's last figure — priced again after the
	// settle window, and never bucketed by the facts key. False while the dollars may still move,
	// and for a task whose runs the meter cannot price: no figure is claimed for those.
	SpendFinal bool `json:"spendFinal,omitempty"`
	// Runs is the task's run history, oldest first, at most MaxRuns.
	Runs  []RunFact  `json:"runs,omitempty"`
	Issue *IssueFact `json:"issue,omitempty"`
	PR    *PRFact    `json:"pr,omitempty"`
	// Origin is the room of the investigate task this task's issue was published from (RunLore
	// agent-to-agent RA10), a C2 id; the webhook tracker repeats it on every event of the room.
	Origin string `json:"origin,omitempty"`
	// MergeByApproval is the gate's hand-off of an AwaitingHuman pull request (human path AM3): a
	// maintainer's approval of the head returns it to the gate, which merges it. False is the
	// bypass: the switch off, an adopted class, or a reason no approval returns.
	MergeByApproval bool `json:"mergeByApproval,omitempty"`
	// Plan is the personas the task expects to run, in order, at most MaxPlan: the factory's
	// forecast, so a view can show the steps ahead.
	Plan []string `json:"plan,omitempty"`
	// Split is the task as a parent of parts (a maintainer accepted the scoper's split).
	Split *SplitFact `json:"split,omitempty"`
	// Parent is set on a part's room: the task it was split from.
	Parent *ParentFact `json:"parent,omitempty"`
	// Monitor is the post-merge monitor's verdict (one of MonitorVerdicts), set only for a task with
	// an origin. A verdict is final once set; the webhook tracker sends it once as room.monitor_verdict.
	Monitor string `json:"monitor,omitempty"`
	// Policy is the merge policy that governs the task, as the factory's config declares it.
	Policy *PolicyFact `json:"policy,omitempty"`
	// Profile is the harness profile and evaluation cohort the task runs under.
	Profile *ProfileFact `json:"profile,omitempty"`
	// Outcome is what the task produces (phase F): empty or change for a pull request.
	Outcome string `json:"outcome,omitempty"`
	// RetryHeld: the task escalated at its task cap and a plain retry would be refused (F-4), so
	// no view offers one; a deeper retry, when offered, is decided on its own ceiling.
	RetryHeld bool `json:"retryHeld,omitempty"`
	// ChatAct is the last chat action taken on the task through the factory's stop, retry, answer,
	// plan or split route, and how it reached the broker (v5 §3.1): an audit can tell a signed click from the
	// adapter's word. Nil for every other surface.
	ChatAct *ChatActFact `json:"chatAct,omitempty"`
	// Source is the task's intake source kind (Task.spec.source.kind enum).
	Source string `json:"source,omitempty"`
	// Routine is the upkeep routine name when Source is "routine".
	Routine string `json:"routine,omitempty"`
	// WaitsFor is the issue whose work comes before the task's, or the lost part its split asks about;
	// absent once nothing holds the task back.
	WaitsFor *WaitsForFact `json:"waitsFor,omitempty"`
}

// WaitsForFact is an issue a task waits for, and what became of it: one of the Wait words.
type WaitsForFact struct {
	Issue int    `json:"issue"`
	Why   string `json:"why"`
	// Behind counts the tasks that wait behind the one that asks about a dropped or a missing issue, and
	// never ran: a discard drops them with it.
	Behind int `json:"behind,omitempty"`
}

// What became of an issue a task waits for.
const (
	WaitOpen     = "open"     // its work is not done yet
	WaitReverted = "reverted" // its work was done, then its change was reverted
	WaitDropped  = "dropped"  // it was closed as not planned, or as a duplicate
	WaitMissing  = "missing"  // it was deleted, or moved to another repository
)

func (w WaitsForFact) valid() bool {
	return w.Issue > 0 && w.Behind >= 0 && slices.Contains([]string{WaitOpen, WaitReverted, WaitDropped, WaitMissing}, w.Why)
}

var (
	routineNameRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$`)
	taskSources   = []string{"issue", "runlore", "schedule", "routine", "api", "adopt", "coordination", "review"}
)

// ValidRoutineName reports whether s is a valid upkeep routine name (1..40 lower-kebab bytes).
func ValidRoutineName(s string) bool { return routineNameRE.MatchString(s) }

// TaskSources lists the valid Task.spec.source.kind enum values.
func TaskSources() []string { return slices.Clone(taskSources) }

// ValidTaskSource reports whether s is a known Task.spec.source.kind value.
func ValidTaskSource(s string) bool { return slices.Contains(taskSources, s) }

// MaxPlan bounds TaskFacts.Plan.
const MaxPlan = 8

// SplitFact is a split parent's view of its parts: Of parts, between MinChildren and MaxChildren.
type SplitFact struct {
	Of    int        `json:"of"`
	Parts []PartFact `json:"parts,omitempty"`
}

// MaxPartRuns bounds PartFact.Runs projected onto a split parent's facts.
const MaxPartRuns = 8

// MaxPartStrip bounds PartFact.Strip, in bytes.
const MaxPartStrip = 256

// PartRunFact is one run inside a split part, carried on the parent's facts so the parent room's
// rail draws a lane of that part's runs.
type PartRunFact struct {
	ID       string `json:"id"`
	Role     string `json:"role"`
	Persona  string `json:"persona,omitempty"`
	Outcome  string `json:"outcome,omitempty"`
	Verdict  string `json:"verdict,omitempty"`
	MicroUSD int64  `json:"microUSD,omitempty"`
}

// PartFact is one part of a split: its place in the merge order (1-based), its issue and room,
// how it ended (Outcome: landed, dropped or reverted, empty while open), and its live summary
// fields (state, phase, dependencies, cost, path strip and runs) projected from the child task.
type PartFact struct {
	Index        int           `json:"index"`
	Issue        int           `json:"issue"`
	Room         string        `json:"room"`
	Outcome      string        `json:"outcome,omitempty"`
	State        string        `json:"state,omitempty"`
	Phase        string        `json:"phase,omitempty"`
	DependsOn    []int         `json:"dependsOn,omitempty"`
	CostMicroUSD int64         `json:"costMicroUSD,omitempty"`
	Strip        string        `json:"strip,omitempty"`
	Runs         []PartRunFact `json:"runs,omitempty"`
}

// ParentFact points a part's room back at the task it was split from, and says which part it is.
type ParentFact struct {
	Room  string `json:"room"`
	Issue int    `json:"issue"`
	Index int    `json:"index"`
	Of    int    `json:"of"`
}

func validPartOutcome(o string) bool {
	switch o {
	case "", "landed", "dropped", "reverted":
		return true
	}
	return false
}

func plainPartText(s string, maxBytes int) bool {
	return len(s) <= maxBytes && utf8.ValidString(s) &&
		!strings.ContainsFunc(s, func(c rune) bool { return Control(c) || c == '\n' || c == '\t' })
}

func (r PartRunFact) validate() error {
	switch {
	case r.MicroUSD < 0 || r.MicroUSD > MaxMicroUSD:
		return fmt.Errorf("microUSD is between 0 and %d", MaxMicroUSD)
	case !validOutcome(r.Outcome):
		return fmt.Errorf("outcome %q is not one of the run outcomes", r.Outcome)
	case !plainPartText(r.Verdict, MaxVerdict):
		return fmt.Errorf("verdict is at most %d bytes of plain text, with no control, bidi or zero-width characters", MaxVerdict)
	case r.Persona != "" && !ValidPersona(r.Persona):
		return errors.New("persona is a lowercase name of at most 32 characters")
	case !plainPartText(r.Role, 32):
		return errors.New("role is at most 32 bytes of plain text")
	}
	return nil
}

func (s SplitFact) validate() error {
	if s.Of < MinChildren || s.Of > MaxChildren {
		return fmt.Errorf("split is of %d to %d parts, got %d", MinChildren, MaxChildren, s.Of)
	}
	if len(s.Parts) > s.Of {
		return fmt.Errorf("part count %d is more than the split's %d", len(s.Parts), s.Of)
	}
	for i, p := range s.Parts {
		switch {
		case p.Index < 1 || p.Index > s.Of:
			return fmt.Errorf("part[%d] index is between 1 and %d", i, s.Of)
		case p.Issue < 1:
			return fmt.Errorf("part[%d] issue is at least 1", i)
		case !ValidID(p.Room):
			return fmt.Errorf("part[%d] room is a room id", i)
		case !validPartOutcome(p.Outcome):
			return fmt.Errorf("part[%d] outcome %q is not landed, dropped or reverted", i, p.Outcome)
		case p.CostMicroUSD < 0 || p.CostMicroUSD > MaxMicroUSD:
			return fmt.Errorf("part[%d] costMicroUSD is between 0 and %d", i, MaxMicroUSD)
		case !plainPartText(p.State, 64):
			return fmt.Errorf("part[%d] state is at most 64 bytes of plain text", i)
		case !plainPartText(p.Phase, 32):
			return fmt.Errorf("part[%d] phase is at most 32 bytes of plain text", i)
		case !plainPartText(p.Strip, MaxPartStrip):
			return fmt.Errorf("part[%d] strip is at most %d bytes of plain text", i, MaxPartStrip)
		case len(p.DependsOn) > MaxChildren:
			return fmt.Errorf("part[%d] dependsOn has at most %d entries", i, MaxChildren)
		case len(p.Runs) > MaxRuns:
			return fmt.Errorf("part[%d] runs are at most %d, got %d", i, MaxRuns, len(p.Runs))
		}
		for _, dep := range p.DependsOn {
			if dep < 1 {
				return fmt.Errorf("part[%d] dependsOn issue is at least 1", i)
			}
		}
		for j, r := range p.Runs {
			if err := r.validate(); err != nil {
				return fmt.Errorf("part[%d] runs[%d]: %w", i, j, err)
			}
		}
	}
	return nil
}

func (p ParentFact) validate() error {
	switch {
	case !ValidID(p.Room):
		return errors.New("parent room is a room id")
	case p.Issue < 1:
		return errors.New("parent issue is at least 1")
	case p.Of < MinChildren || p.Of > MaxChildren:
		return fmt.Errorf("parent is of %d to %d parts, got %d", MinChildren, MaxChildren, p.Of)
	case p.Index < 1 || p.Index > p.Of:
		return fmt.Errorf("parent index is between 1 and %d", p.Of)
	}
	return nil
}

// MonitorVerdicts are the values TaskFacts.Monitor may hold.
func MonitorVerdicts() []string { return []string{"healthy", "regression", "inconclusive"} }

// MaxRuns bounds TaskFacts.Runs.
const MaxRuns = 20

// MaxMicroUSD bounds every dollar amount in the facts ($1,000,000), so sums of them cannot overflow.
const MaxMicroUSD int64 = 1_000_000_000_000

// MaxVerdict bounds RunFact.Verdict, in bytes, as the Task CRD bounds RunRecord.Verdict.
const MaxVerdict = 32

// A run's outcome, once it has ended. An empty Outcome is a run that has not.
const (
	OutcomeSucceeded       = "succeeded"
	OutcomeFailed          = "failed"
	OutcomeBudgetExhausted = "budget_exhausted"
	OutcomeRevoked         = "revoked"
	OutcomeLost            = "lost"
	OutcomeEnded           = "ended"
)

func validOutcome(o string) bool {
	switch o {
	case "", OutcomeSucceeded, OutcomeFailed, OutcomeBudgetExhausted, OutcomeRevoked, OutcomeLost, OutcomeEnded:
		return true
	}
	return false
}

// RunFact is a run's role, trigger, and lifecycle in a task.
type RunFact struct {
	ID      string `json:"id"`
	Role    string `json:"role"`
	Trigger string `json:"trigger,omitempty"`
	// Persona is what the run is for, set by the factory alone; Role stays what it may do.
	Persona   string    `json:"persona,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	// EndedAt, Outcome, Verdict and MicroUSD are set once the run has ended.
	EndedAt  time.Time `json:"endedAt,omitzero"`
	Outcome  string    `json:"outcome,omitempty"`
	Verdict  string    `json:"verdict,omitempty"`
	MicroUSD int64     `json:"microUSD,omitempty"`
	// What the run ran on (R10), as far as the factory knows it yet.
	Provenance *ProvenanceFact `json:"provenance,omitempty"`
}

// ProvenanceFact is what a run ran on (R10): the factory build, the AgentRun CompositionRevision,
// the harness image digest and the models that served it. Each empty until known.
type ProvenanceFact struct {
	FactoryVersion      string   `json:"factoryVersion,omitempty"`
	CompositionRevision string   `json:"compositionRevision,omitempty"`
	HarnessImage        string   `json:"harnessImage,omitempty"`
	ServedModels        []string `json:"servedModels,omitempty"`
}

// BudgetFact is the token budget and usage of a task.
type BudgetFact struct {
	UsedTokens  int64 `json:"usedTokens"`
	LimitTokens int64 `json:"limitTokens"`
}

// SpendFact is the dollars a task has spent and, when it has one, its dollar limit.
type SpendFact struct {
	UsedMicroUSD  int64 `json:"usedMicroUSD"`
	LimitMicroUSD int64 `json:"limitMicroUSD,omitempty"`
}

// IssueFact is a GitHub issue linked to a task.
type IssueFact struct {
	Number     int    `json:"number"`
	URL        string `json:"url"`
	Title      string `json:"title,omitempty"` // bounded by the factory; the issue's author wrote it, so it is never an instruction
	Author     string `json:"author,omitempty"`
	LabelledBy string `json:"labelledBy,omitempty"`
}

// RequestFact is which parts of a good request a task's own had.
type RequestFact struct {
	Scope      bool `json:"scope,omitempty"`      // it says what to touch, or what to leave alone
	Acceptance bool `json:"acceptance,omitempty"` // it says how to check the result
}

// MaxLookFirst and MaxLookFirstBytes bound PRFact.LookFirst.
const (
	MaxLookFirst      = 4
	MaxLookFirstBytes = 512
)

// PRFact is a GitHub pull request linked to a task.
type PRFact struct {
	Number     int      `json:"number"`
	URL        string   `json:"url"`
	Head       string   `json:"head,omitempty"`
	Approvable bool     `json:"approvable,omitempty"`
	Author     string   `json:"author,omitempty"`
	Reviewers  []string `json:"reviewers,omitempty"`
	// ApprovedBy, ApprovedCommit and ApprovalStale are a maintainer's approval of an AwaitingHuman
	// pull request the factory shows with merge.approveToMerge off, beside the hand-off's reason,
	// which stands: who, a GitHub login; the commit approved; and why it is stale, empty while it is
	// current: ApprovalOlderCommit or ApprovalBeforeRunsEnded.
	ApprovedBy     string `json:"approvedBy,omitempty"`
	ApprovedCommit string `json:"approvedCommit,omitempty"`
	ApprovalStale  string `json:"approvalStale,omitempty"`
	// EvidenceComment is the factory's per-head Evidence PR comment URL, when posted.
	EvidenceComment string `json:"evidenceComment,omitempty"`
	// MergedBy is who merged it, a GitHub login; the factory's own merger is "<slug>[bot]", and the
	// policy facts' mergedHow says on what ground it merged. Empty: not merged, or not known.
	MergedBy string `json:"mergedBy,omitempty"`
	// HumanCommits: a person pushed a commit of their own to it, or updated its branch, which GitHub
	// does not tell apart.
	HumanCommits bool `json:"humanCommits,omitempty"`
	// ChangedFiles is how many files it changes, 0 when not known.
	ChangedFiles int `json:"changedFiles,omitempty"`
	// LookFirst are up to MaxLookFirst short diff facts computed when handing an awaiting-human
	// pull request to a person (outside scope, leave-alone path, code without tests, largest
	// change). File names use backticked code spans with no raw control characters.
	LookFirst []string `json:"lookFirst,omitempty"`
}

// Why a shown approval is stale (PRFact.ApprovalStale): it is of an older commit than the head, or
// of the head but submitted before the task's last pushing run ended, so before that push landed.
const (
	ApprovalOlderCommit     = "older_commit"
	ApprovalBeforeRunsEnded = "before_runs_ended"
)

// commitRE is a git object id as GitHub writes it: lowercase hex, SHA-1 or SHA-256.
var commitRE = regexp.MustCompile(`^[0-9a-f]{1,64}$`)

// ValidCommit reports whether s is empty or a commit id PRFact.ApprovedCommit may carry.
func ValidCommit(s string) bool { return s == "" || commitRE.MatchString(s) }

// VerdictPrefix is how many leading hex digits of a verdict's commit must match the head its run was
// given when the rest does not: an agent that read a 12-digit short sha sometimes guesses the other
// 28 (paired trial 2026-11-26). 48 bits of a head the factory chose itself name one commit.
const VerdictPrefix = 12

// VerdictOf reports whether commit, as a review verdict names it, is head, the full sha the run was
// given: a prefix of it of at least 7 digits, or any id whose first VerdictPrefix digits are its own.
func VerdictOf(head, commit string) bool {
	if head == "" || commit == "" {
		return false
	}
	if strings.HasPrefix(head, commit) && len(commit) >= 7 {
		return true
	}
	return len(commit) >= VerdictPrefix && len(head) >= VerdictPrefix && commit[:VerdictPrefix] == head[:VerdictPrefix]
}

// githubLogin is GitHub's rule for a user name: 1 to 39 letters and digits, single hyphens between
// them, none at either end. A GitHub App authors as its slug plus the literal suffix "[bot]".
var githubLogin = regexp.MustCompile(`^([A-Za-z0-9]+(-[A-Za-z0-9]+)*)(\[bot\])?$`)

// ValidLogin reports whether s is a GitHub login in that rule's shape: a user, or an App's
// "<slug>[bot]". Facts are not refused for an author outside it (legacy logins with double or
// trailing hyphens, Enterprise Managed Users' "name_shortcode" exist): a view that names the author
// in a sentence of its own checks it here, and says "the issue's author" otherwise.
func ValidLogin(s string) bool {
	m := githubLogin.FindStringSubmatch(s)
	return m != nil && len(m[1]) <= 39
}

var githubURL = regexp.MustCompile(`^https://github\.com/[A-Za-z0-9-]+/[A-Za-z0-9._-]+/(issues|pull)/[0-9]+$`)

var githubPRCommentURL = regexp.MustCompile(`^https://github\.com/[A-Za-z0-9-]+/[A-Za-z0-9._-]+/pull/[0-9]+#issuecomment-[0-9]+$`)

// GitHubURL reports whether s is the URL of a github.com issue or pull request.
func GitHubURL(s string) bool { return githubURL.MatchString(s) }

// GitHubPRCommentURL reports whether s is the URL of a github.com pull request comment.
func GitHubPRCommentURL(s string) bool { return githubPRCommentURL.MatchString(s) }

// validate is deliberately loose where the factory can produce it: an EndedAt without StartedAt,
// an Outcome without EndedAt, and (in SpendFact) Used above Limit, a cap overrun.
func (r RunFact) validate() error {
	switch {
	case r.MicroUSD < 0 || r.MicroUSD > MaxMicroUSD:
		return fmt.Errorf("microUSD is between 0 and %d", MaxMicroUSD)
	case !validOutcome(r.Outcome):
		return fmt.Errorf("outcome %q is not one of the run outcomes", r.Outcome)
	case len(r.Verdict) > MaxVerdict || !utf8.ValidString(r.Verdict) ||
		strings.ContainsFunc(r.Verdict, func(c rune) bool { return Control(c) || c == '\n' || c == '\t' }):
		return fmt.Errorf("verdict is at most %d bytes of plain text, with no control, bidi or zero-width characters", MaxVerdict)
	case !r.EndedAt.IsZero() && r.EndedAt.Before(r.StartedAt):
		return errors.New("endedAt is before startedAt")
	case r.Persona != "" && !ValidPersona(r.Persona):
		return errors.New("persona is a lowercase name of at most 32 characters")
	}
	return nil
}

// Validate refuses facts a broker should not store.
func (f TaskFacts) Validate() error {
	switch {
	case f.Phase == "":
		return errors.New("task facts: a phase is required")
	case f.Budget != nil && (f.Budget.UsedTokens < 0 || f.Budget.LimitTokens < 0):
		return errors.New("task facts: token counts are not negative")
	case f.Spend != nil && (f.Spend.UsedMicroUSD < 0 || f.Spend.UsedMicroUSD > MaxMicroUSD):
		return fmt.Errorf("task facts: spend usedMicroUSD is between 0 and %d", MaxMicroUSD)
	case f.Spend != nil && (f.Spend.LimitMicroUSD < 0 || f.Spend.LimitMicroUSD > MaxMicroUSD):
		return fmt.Errorf("task facts: spend limitMicroUSD is between 0 and %d", MaxMicroUSD)
	case len(f.Runs) > MaxRuns:
		return fmt.Errorf("task facts: runs are at most %d, got %d", MaxRuns, len(f.Runs))
	case f.Issue != nil && !githubURL.MatchString(f.Issue.URL):
		return errors.New("task facts: the issue URL is a github.com issue")
	case f.PR != nil && f.PR.ChangedFiles < 0:
		return errors.New("task facts: changedFiles is not negative")
	case f.PR != nil && !githubURL.MatchString(f.PR.URL):
		return errors.New("task facts: the PR URL is a github.com pull request")
	case f.PR != nil && !ValidCommit(f.PR.Head):
		return errors.New("task facts: the PR's head is a commit id")
	case f.PR != nil && (f.PR.ApprovedBy != "" || f.PR.ApprovedCommit != "" || f.PR.ApprovalStale != "") && !ValidLogin(f.PR.ApprovedBy):
		return errors.New("task facts: the PR's approvedBy is a GitHub login")
	case f.PR != nil && !ValidCommit(f.PR.ApprovedCommit):
		return errors.New("task facts: the PR's approvedCommit is a commit id")
	case f.PR != nil && f.PR.ApprovalStale != "" && f.PR.ApprovalStale != ApprovalOlderCommit && f.PR.ApprovalStale != ApprovalBeforeRunsEnded:
		return errors.New("task facts: the PR's approvalStale is older_commit or before_runs_ended")
	case f.PR != nil && f.PR.MergedBy != "" && !ValidLogin(f.PR.MergedBy):
		return errors.New("task facts: the PR's mergedBy is a GitHub login")
	case f.PR != nil && f.PR.EvidenceComment != "" && !GitHubPRCommentURL(f.PR.EvidenceComment):
		return errors.New("task facts: the PR's evidenceComment is a github.com pull request comment")
	case f.PR != nil && len(f.PR.LookFirst) > MaxLookFirst:
		return fmt.Errorf("task facts: the PR's lookFirst has at most %d lines, got %d", MaxLookFirst, len(f.PR.LookFirst))
	case f.Origin != "" && !ValidID(f.Origin):
		return errors.New("task facts: the origin is a room id")
	case f.ChatAct != nil && (!slices.Contains(ChatActKinds(), f.ChatAct.Kind) || !ValidProof(f.ChatAct.Proof)):
		return errors.New("task facts: chatAct is a stop, retry, answer, plan or split, signed or unsigned")
	case f.Monitor != "" && !slices.Contains(MonitorVerdicts(), f.Monitor):
		return errors.New("task facts: the monitor verdict is healthy, regression or inconclusive")
	case f.Outcome != "" && !slices.Contains([]string{"change", "plan-first", "review", "report"}, f.Outcome):
		return errors.New("task facts: outcome is change, plan-first, review or report")
	case len(f.Plan) > MaxPlan:
		return fmt.Errorf("task facts: plan is at most %d, got %d", MaxPlan, len(f.Plan))
	case f.Source != "" && !ValidTaskSource(f.Source):
		return errors.New("task facts: source is not a known task source")
	case f.Routine != "" && !ValidRoutineName(f.Routine):
		return errors.New("task facts: routine is not a valid routine name")
	case f.Routine != "" && f.Source != "routine":
		return errors.New("task facts: routine requires source routine")
	case f.WaitsFor != nil && !f.WaitsFor.valid():
		return errors.New("task facts: waitsFor is an issue number and why: open, reverted, dropped or missing")
	}
	if f.PR != nil {
		for i, line := range f.PR.LookFirst {
			if strings.TrimSpace(line) == "" || !plainPartText(line, MaxLookFirstBytes) {
				return fmt.Errorf("task facts: the PR's lookFirst[%d] is 1..%d bytes of plain single-line text", i, MaxLookFirstBytes)
			}
		}
	}
	for i, p := range f.Plan {
		if !ValidPersona(p) {
			return fmt.Errorf("task facts: plan[%d] is a persona name", i)
		}
	}
	if f.Policy != nil {
		if err := f.Policy.validate(); err != nil {
			return fmt.Errorf("task facts: policy: %w", err)
		}
	}
	if f.Profile != nil {
		if err := f.Profile.validate(); err != nil {
			return fmt.Errorf("task facts: profile: %w", err)
		}
	}
	if f.Split != nil {
		if err := f.Split.validate(); err != nil {
			return fmt.Errorf("task facts: split: %w", err)
		}
	}
	if f.Parent != nil {
		if err := f.Parent.validate(); err != nil {
			return fmt.Errorf("task facts: parent: %w", err)
		}
	}
	if f.Run != nil {
		if err := f.Run.validate(); err != nil {
			return fmt.Errorf("task facts: run: %w", err)
		}
	}
	for i, r := range f.Runs {
		if err := r.validate(); err != nil {
			return fmt.Errorf("task facts: runs[%d]: %w", i, err)
		}
	}
	return nil
}

// TaskStatePayload is the state_changed payload of a TaskFacts: {"kind":"task", ...facts}.
func TaskStatePayload(f TaskFacts) json.RawMessage {
	b, _ := json.Marshal(f) // a struct of strings, ints and slices: Marshal cannot fail
	var fields map[string]any
	_ = json.Unmarshal(b, &fields)
	return StatePayload("task", fields)
}
