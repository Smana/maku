// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/sync/singleflight"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/summary"
)

const (
	protocolVersion = "2025-11-25"
	maxReply        = 256 << 10
)

// Tokens caches the App's client-credentials token until it expires or the broker refuses it
// (L9): clientcredentials' own TokenSource reuses a token until it expires and cannot be told
// that the broker refused it. Fetch should go through httpx (oauth2.HTTPClient in the context).
type Tokens struct {
	Fetch func(ctx context.Context) (*oauth2.Token, error)

	mu  sync.Mutex
	tok *oauth2.Token
	gen uint64
	sf  singleflight.Group
}

// Token is the cached access token, fetched when there is none or it expired. Concurrent misses
// coalesce without holding mu across network I/O.
func (s *Tokens) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.tok.Valid() {
		tok := s.tok.AccessToken
		s.mu.Unlock()
		return tok, nil
	}
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("chat: token: %w", err)
	}

	ch := s.sf.DoChan("token", func() (any, error) {
		s.mu.Lock()
		if s.tok.Valid() {
			tok := s.tok.AccessToken
			s.mu.Unlock()
			return tok, nil
		}
		gen := s.gen
		s.mu.Unlock()

		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		t, err := s.Fetch(fctx)
		if err != nil {
			return "", fmt.Errorf("chat: token: %w", err)
		}
		s.mu.Lock()
		if s.gen == gen {
			s.tok = t
		}
		s.mu.Unlock()
		return t.AccessToken, nil
	})
	select {
	case res := <-ch:
		if res.Err != nil {
			return "", res.Err
		}
		return res.Val.(string), nil
	case <-ctx.Done():
		return "", fmt.Errorf("chat: token: %w", ctx.Err())
	}
}

// Invalidate drops the cached token after a 401, so the retry fetches a new one.
func (s *Tokens) Invalidate() {
	s.mu.Lock()
	s.tok = nil
	s.gen++
	s.mu.Unlock()
	s.sf.Forget("token")
}

// Refused is a tool's refusal ("rejected: <code>"), shown in the thread as is.
type Refused string

func (r Refused) Error() string { return string(r) }

// Broker is the room-broker's MCP endpoint, called as the App's own principal. It never calls
// tasks/*: the App follows a room through webhooks.
type Broker struct {
	URL    string // the broker's base URL, from config only
	Tokens *Tokens
	HC     *http.Client // httpx.New in production
	// AmendHC, when set, is the client Amend alone uses: the amend route answers within its own
	// budget (humanapi.DefaultChatAmendBudget, a check plus a mirror), which outlasts HC's bound.
	AmendHC *http.Client
}

// RunCreate is a draft filed as a run for the person who asked. Handoff is set when the run is a
// proposal (UX2): the id of the plan the broker stored, so the broker files that plan after
// re-validating it, and PlanHash binds the plan the message showed to the one stored — the broker
// refuses `plan_changed` when they disagree (CD20, CD27). A draft sets neither, and its arguments stay
// exactly what they were.
type RunCreate struct {
	Repo       string
	Title      string
	Body       string
	Handoff    string // the handoff id the proposal's metadata carries
	PlanHash   string // the hash the proposal showed, "" to file whatever the id holds
	MaxCostUSD float64
	OnBehalfOf string // slack:<team>/<user>
	Ref        string // slack/<team>/<channel>/<thread_ts>
	Key        string // the idempotency key
}

// FiledIssue is one filed issue of a whole-plan run_create answer (phase H2).
type FiledIssue struct {
	Task      string `json:"task"`
	Room      string `json:"room"`
	Issue     int    `json:"issue"`
	Duplicate bool   `json:"duplicate"`
	URL       string `json:"url"`
}

// RunResult is what run_create answered: Sponsor is the GitHub login the factory filed as, "" when
// it did not say. Replanned is set, and nothing was filed, when the stored plan was a plan/v1: the
// broker answered the plan/v2 to show and confirm instead (P14).
type RunResult struct {
	Room      string
	Issue     int
	Duplicate bool
	Sponsor   string
	Replanned *intake.Plan
	Issues    []FiledIssue
}

// ErrUnknownTool is the broker without the tool asked: the self-serve link is off there.
var ErrUnknownTool = errors.New("chat: the broker does not offer this tool")

// RunCreate files the run. Its arguments are run_create's schema exactly: `text` is the draft's
// body and dataClass is always public. A proposal sends `handoff` (and `plan_hash`, the hash it
// showed) in place of the repository's issue: the broker files the plan it stored, so the App carries
// no plan and no body (UX2).
func (b Broker) RunCreate(ctx context.Context, c RunCreate) (RunResult, error) {
	args := map[string]any{"dataClass": "public", "max_cost": c.MaxCostUSD, "on_behalf_of": c.OnBehalfOf,
		"ref": c.Ref, "idempotency_key": c.Key}
	if c.Repo != "" {
		args["repo"] = c.Repo
	}
	if c.Handoff != "" {
		args["handoff"] = c.Handoff
		if c.PlanHash != "" {
			args["plan_hash"] = c.PlanHash
		}
	} else {
		args["title"], args["text"] = c.Title, c.Body
	}
	sc, err := b.Call(ctx, "run_create", args)
	if err != nil {
		return RunResult{}, err
	}
	var out struct {
		Room      string       `json:"room"`
		Issue     int          `json:"issue"`
		Duplicate bool         `json:"duplicate"`
		Sponsor   string       `json:"sponsor"`
		Status    string       `json:"status"`
		Plan      intake.Plan  `json:"plan"`
		Hash      string       `json:"hash"`
		Issues    []FiledIssue `json:"issues"`
	}
	if err := json.Unmarshal(sc, &out); err != nil {
		return RunResult{}, fmt.Errorf("chat: run_create result: %w", err)
	}
	if out.Status == "replanned" {
		// The App's copy is checked like any proposal's: the hash binds the plan it came with.
		if out.Hash == "" || intake.Hash(out.Plan) != out.Hash {
			return RunResult{}, errors.New("chat: run_create replanned with a hash that does not bind its plan")
		}
		plan := out.Plan
		plan.Hash = out.Hash
		return RunResult{Replanned: &plan}, nil
	}
	return RunResult{Room: out.Room, Issue: out.Issue, Duplicate: out.Duplicate, Sponsor: out.Sponsor, Issues: out.Issues}, nil
}

// HandoffRequest is handoff's arguments, as the App has them (UX2). A mention begins one: the
// requester's own words, the channel's repositories as the candidate set, the linked Slack user the
// plan is made for and the channel's ceiling. A reply continues one: the id the proposal's metadata
// carries, with the person's answer or AcceptRest. The App picks no repository and holds no plan: the
// broker stores the plan under the id and applies the answer to it.
type HandoffRequest struct {
	Text       string
	Candidates []string
	OnBehalfOf string
	CeilingUSD float64
	// ID, Answer and AcceptRest continue a handoff: ID with exactly one of the other two.
	ID         string
	Answer     string
	AcceptRest bool
}

// HandoffQuestion is the one question a plan asks, and the answer the planner recommends.
type HandoffQuestion struct {
	Text        string `json:"text"`
	Recommended string `json:"recommended"`
}

// HandoffResult is handoff/v1: the id the plan is stored under, the plan as text to show as it is,
// the one question when something is unclear, whether the plan is ready to start, and the workflow
// and budget it would run with.
type HandoffResult struct {
	ID       string           `json:"id"`
	Text     string           `json:"text"`
	Question *HandoffQuestion `json:"question"`
	Ready    bool             `json:"ready"`
	Workflow string           `json:"workflow"`
	Budget   float64          `json:"budget"`
}

// Handoff is that tool's one call. A key the tool does not take is never sent: a sponsored principal
// states whom it plans for and the channel's ceiling on every call, since the broker checks both
// again on a continuation. ErrUnknownTool comes back untouched, and so does the planner-off line
// (a Refused), so the caller answers the mention's own line.
func (b Broker) Handoff(ctx context.Context, in HandoffRequest) (HandoffResult, error) {
	args := map[string]any{"on_behalf_of": in.OnBehalfOf, "ceiling": in.CeilingUSD}
	switch {
	case in.ID == "":
		args["text"], args["candidates"] = in.Text, in.Candidates
	case in.AcceptRest:
		args["id"], args["acceptRest"] = in.ID, true
	default:
		args["id"], args["answer"] = in.ID, in.Answer
	}
	sc, err := b.Call(ctx, mcpwire.Handoff, args)
	if err != nil {
		return HandoffResult{}, err
	}
	var out HandoffResult
	if err := json.Unmarshal(sc, &out); err != nil {
		return HandoffResult{}, fmt.Errorf("chat: handoff result: %w", err)
	}
	if !handoffIDRE.MatchString(out.ID) {
		return HandoffResult{}, errors.New("chat: handoff answered no handoff id")
	}
	return out, nil
}

// WorkflowChoice is one workflow the stored plan may be pinned to, with its description and ceiling.
// UnmarshalJSON accepts both a plain string (release A's metadata) and the structured object.
type WorkflowChoice struct {
	Name             string   `json:"name"`
	Description      string   `json:"description,omitempty"`
	CeilingUSD       float64  `json:"ceilingUSD,omitempty"`
	StepUpCeilingUSD float64  `json:"stepUpCeilingUSD,omitempty"`
	Path             []string `json:"path,omitempty"`
}

// UnmarshalJSON reads a plain name or the structured object.
func (o *WorkflowChoice) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var name string
		if err := json.Unmarshal(b, &name); err != nil {
			return err
		}
		*o = WorkflowChoice{Name: name}
		return nil
	}
	type plain WorkflowChoice
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*o = WorkflowChoice(p)
	return nil
}

// HandoffChecked is handoff_check's answer: the stored plan re-validated as start and run_create
// validate it, the hash it is stored under, the workflows the Slack user may choose (none unless
// they maintain the repository) and the issue it files.
type HandoffChecked struct {
	Plan            intake.Plan      `json:"plan"`
	Hash            string           `json:"hash"`
	Workflows       []string         `json:"workflows"`
	WorkflowChoices []WorkflowChoice `json:"workflowChoices,omitempty"`
	DefaultChoice   *WorkflowChoice  `json:"defaultChoice,omitempty"`
	ActiveChoice    *WorkflowChoice  `json:"activeChoice,omitempty"`
	Repository      string           `json:"repository"`
	Title           string           `json:"title"`
	WholePlans      bool             `json:"wholePlans,omitempty"`
}

// Choices is the workflows the Slack user may choose, each with its description and ceiling when the
// broker sent them, else their names alone.
func (h HandoffChecked) Choices() []WorkflowChoice {
	if len(h.WorkflowChoices) > 0 {
		return h.WorkflowChoices
	}
	if len(h.Workflows) == 0 {
		return nil
	}
	out := make([]WorkflowChoice, len(h.Workflows))
	for i, name := range h.Workflows {
		out[i] = WorkflowChoice{Name: name}
	}
	return out
}

// handoffCheckTool is the unlisted broker tool the workflow select and the start form share.
const handoffCheckTool = "handoff_check"

// HandoffCheck is handoff_check for the Slack user named: the stored plan, its hash and the
// workflows they may choose. workflow nil changes nothing; a value pins that workflow ("" for the
// factory's choice), which re-validates the stored plan and stores its new hash. It files nothing.
func (b Broker) HandoffCheck(ctx context.Context, id, onBehalfOf string, workflow *string) (HandoffChecked, error) {
	return b.handoffCheck(ctx, id, onBehalfOf, workflow, nil)
}

// HandoffCheckOutcome is handoff_check setting the stored plan's outcome (e.g. plan-first).
func (b Broker) HandoffCheckOutcome(ctx context.Context, id, onBehalfOf, outcome string) (HandoffChecked, error) {
	return b.handoffCheck(ctx, id, onBehalfOf, nil, &outcome)
}

func (b Broker) handoffCheck(ctx context.Context, id, onBehalfOf string, workflow, outcome *string) (HandoffChecked, error) {
	args := map[string]any{"id": id, "on_behalf_of": onBehalfOf}
	if workflow != nil {
		args["workflow"] = *workflow
	}
	if outcome != nil {
		args["outcome"] = *outcome
	}
	sc, err := b.Call(ctx, handoffCheckTool, args)
	if err != nil {
		return HandoffChecked{}, err
	}
	var out HandoffChecked
	if err := json.Unmarshal(sc, &out); err != nil {
		return HandoffChecked{}, fmt.Errorf("chat: handoff_check result: %w", err)
	}
	if out.Hash == "" || intake.Hash(out.Plan) != out.Hash {
		return HandoffChecked{}, errors.New("chat: handoff_check answered a hash that does not bind its plan")
	}
	out.Plan.Hash = out.Hash
	return out, nil
}

// Inbox is inbox for one room: the needs/v1 items alone. A sponsored caller reads a room's needs,
// never a login's, and each item's action is a link it cannot follow for anyone (CD26).
func (b Broker) Inbox(ctx context.Context, room string) ([]summary.Need, error) {
	sc, err := b.Call(ctx, mcpwire.Inbox, map[string]any{"room": room})
	if err != nil {
		return nil, err
	}
	var out struct {
		Items []summary.Need `json:"items"`
	}
	if err := json.Unmarshal(sc, &out); err != nil {
		return nil, fmt.Errorf("chat: inbox result: %w", err)
	}
	return out.Items, nil
}

// IntentRequest is intent_classify's arguments: the reply alone, its author, the channel, the room the
// thread names and the thread's phase as one closed word. Room is required: the broker reads its
// dataClass for the route and its task's pause for the plan, split and answer labels; Phase is prompt
// context only. Collect is true only for a channel that opted in to collecting replies; the App never
// sends thread history.
type IntentRequest struct {
	Team, User, Channel string
	Room                string
	Reply, Phase        string
	Collect             bool
}

// IntentResult is intent_classify's answer: a label, never an action. Text is the span of the reply a
// steer, an amend, an answer or a plan revision acts on, TextHash its hash, Expires when a confirm for
// it lapses and SampleID the stored sample's id when the channel collects. Shadow is the broker's mode
// saying the answer is recorded and never acted on; Reason, set on an unknown the broker decided, is
// private_classifier_unavailable or phase_gated.
type IntentResult struct {
	Intent     string  `json:"intent"`
	Text       string  `json:"text"`
	TextHash   string  `json:"textHash"`
	Confidence float64 `json:"confidence"`
	Expires    string  `json:"expires"`
	SampleID   int64   `json:"sampleId"`
	Shadow     bool    `json:"shadow"`
	Reason     string  `json:"reason"`
}

// IntentClassify is that tool's one call. ErrUnknownTool is a broker that lists no intent_classify, and a
// Refused is one of the closed words (not_linked, capped, ...): the caller branches on neither more than
// to fall back to today's line.
func (b Broker) IntentClassify(ctx context.Context, in IntentRequest) (IntentResult, error) {
	sc, err := b.Call(ctx, mcpwire.IntentClassify, map[string]any{"team": in.Team, "user": in.User, "channel": in.Channel,
		"room": in.Room, "reply": in.Reply, "phase": in.Phase, "collect": in.Collect})
	if err != nil {
		return IntentResult{}, err
	}
	var out IntentResult
	if err := json.Unmarshal(sc, &out); err != nil {
		return IntentResult{}, fmt.Errorf("chat: intent_classify result: %w", err)
	}
	return out, nil
}

// linkPath is the page a link code opens on the broker's public URL.
const linkPath = "/link/slack"

// SlackLinkCode asks the broker for a one-time link for the Slack user, handle and name shown on
// the page. The answer must be the link page with one code, or it is not passed on to the user.
func (b Broker) SlackLinkCode(ctx context.Context, team, user, handle, name string) (string, error) {
	sc, err := b.Call(ctx, "slack_link_code", map[string]any{"team": team, "user": user, "handle": handle, "name": name})
	if err != nil {
		return "", err
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(sc, &out); err != nil {
		return "", fmt.Errorf("chat: slack_link_code result: %w", err)
	}
	u, err := url.Parse(out.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Path != linkPath || u.User != nil ||
		u.Fragment != "" || len(u.Query()) != 1 || !handoffIDRE.MatchString(u.Query().Get("code")) {
		return "", errors.New("chat: slack_link_code answered no link page")
	}
	return u.String(), nil
}

// HandoffIDPattern is a handoff id's and a link code's shape: 26 base32 characters.
const HandoffIDPattern = `^[a-z2-7]{26}$`

var handoffIDRE = regexp.MustCompile(HandoffIDPattern)

// SlackUnlink asks the broker to remove the Slack user's link; unlinked is false when none was.
func (b Broker) SlackUnlink(ctx context.Context, team, user string) (bool, error) {
	sc, err := b.Call(ctx, "slack_unlink", map[string]any{"team": team, "user": user})
	if err != nil {
		return false, err
	}
	var out struct {
		Unlinked bool `json:"unlinked"`
	}
	if err := json.Unmarshal(sc, &out); err != nil {
		return false, fmt.Errorf("chat: slack_unlink result: %w", err)
	}
	return out.Unlinked, nil
}

// Call is one stateless tools/call, answering the tool's structuredContent. A 401 drops the token and
// retries once with a new one; ErrUnknownTool is a broker without the tool and a Refused its refusal.
func (b Broker) Call(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		return nil, err
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: "/mcp", body: body, json: true, mcp: true})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("chat: broker answered %d", status)
	}
	return decodeResult(raw)
}

var defaultBrokerHTTPClient = sync.OnceValue(func() *http.Client {
	return httpx.New(30*time.Second, nil)
})

// request is one call to the broker: the route, its body, whether the body is JSON, whether it is
// the tools endpoint (which takes its own protocol header), and the provider headers a verification
// forwards.
type request struct {
	method, path string
	body         []byte
	json, mcp    bool
	header       map[string]string
}

// unforwarded are the headers a forwarded provider request never sets: the App's own bearer and
// what the client computes.
var unforwarded = map[string]bool{"Authorization": true, "Host": true, "Content-Length": true, "Connection": true,
	"Transfer-Encoding": true, "Cookie": true}

// roundTrip is one request as the App's principal. A 401 that carries no closed code is the token's
// refusal: it drops the token and retries once on a new one. A 401 with a code ({"result"} or
// {"ok"}) is the provider proof's refusal and is answered as is: resending a click spends it twice.
func (b Broker) roundTrip(ctx context.Context, r request) ([]byte, int, error) {
	for attempt := 0; ; attempt++ {
		raw, status, err := b.do(ctx, r)
		if err != nil {
			return nil, 0, err
		}
		if status == http.StatusUnauthorized && attempt == 0 && !closedAnswer(raw) {
			b.Tokens.Invalidate()
			continue
		}
		return raw, status, nil
	}
}

// closedAnswer reports whether raw is one of the chat routes' closed answers.
func closedAnswer(raw []byte) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	_, result := m["result"]
	_, ok := m["ok"]
	return result || ok
}

// do is one attempt.
func (b Broker) do(ctx context.Context, r request) ([]byte, int, error) {
	tok, err := b.Tokens.Token(ctx)
	if err != nil {
		return nil, 0, err
	}
	var reqBody io.Reader = http.NoBody
	if r.body != nil {
		reqBody = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, strings.TrimSuffix(b.URL, "/")+r.path, reqBody)
	if err != nil {
		return nil, 0, err
	}
	for k, v := range r.header {
		if !unforwarded[http.CanonicalHeaderKey(k)] {
			req.Header.Set(k, v)
		}
	}
	if r.json {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if r.mcp {
		req.Header.Set("MCP-Protocol-Version", protocolVersion)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	hc := b.HC
	if hc == nil {
		hc = defaultBrokerHTTPClient()
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("chat: broker: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxReply)
	if err != nil {
		return nil, 0, fmt.Errorf("chat: broker reply: %w", err)
	}
	return raw, resp.StatusCode, nil
}

// RoutineDigest is the weekly upkeep scorecard returned by GET /api/routines/digest.
type RoutineDigest struct {
	Window       string              `json:"window"`
	GeneratedAt  time.Time           `json:"generatedAt"`
	Repositories []RoutineDigestRepo `json:"repositories"`
}

// RoutineDigestRepo holds one repository's routine scorecard rows.
type RoutineDigestRepo struct {
	Repository string               `json:"repository"`
	Routines   []RoutineDigestEntry `json:"routines"`
}

// RoutineDigestEntry holds bounded metrics for one routine in a digest window.
type RoutineDigestEntry struct {
	Name          string   `json:"name"`
	Runs          int      `json:"runs"`
	NoOps         int      `json:"noOps"`
	PRsOpened     int      `json:"prsOpened"`
	Merged        int      `json:"merged"`
	Closed        int      `json:"closed"`
	Stale         int      `json:"stale"`
	Escalated     int      `json:"escalated"`
	MergeRate     *float64 `json:"mergeRate"`
	CostUSD       float64  `json:"costUSD"`
	USDPerMerged  *float64 `json:"usdPerMerged"`
	Paused        bool     `json:"paused"`
	BreakerReason string   `json:"breakerReason,omitempty"`
}

// RoutineDigest fetches GET /api/routines/digest from the broker with the App's token.
func (b Broker) RoutineDigest(ctx context.Context, repos []string, window string) (RoutineDigest, error) {
	q := url.Values{}
	if window != "" {
		q.Set("window", window)
	}
	if len(repos) > 0 {
		q.Set("repositories", strings.Join(repos, ","))
	}
	path := "/api/routines/digest"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: path})
	if err != nil {
		return RoutineDigest{}, err
	}
	if status != http.StatusOK {
		return RoutineDigest{}, fmt.Errorf("chat: routine digest answered %d", status)
	}
	var out RoutineDigest
	if err := json.Unmarshal(raw, &out); err != nil {
		return RoutineDigest{}, fmt.Errorf("chat: routine digest decode: %w", err)
	}
	return out, nil
}

func decodeResult(raw []byte) (json.RawMessage, error) {
	var msg struct {
		Error  *struct{ Message string } `json:"error"`
		Result *struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			StructuredContent json.RawMessage `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, fmt.Errorf("chat: broker reply: %w", err)
	}
	switch {
	case msg.Error != nil && strings.HasPrefix(msg.Error.Message, "unknown tool"):
		return nil, ErrUnknownTool
	case msg.Error != nil:
		return nil, fmt.Errorf("chat: broker: %s", msg.Error.Message)
	case msg.Result == nil:
		return nil, errors.New("chat: broker reply has no result")
	case msg.Result.IsError:
		text := "rejected"
		if len(msg.Result.Content) > 0 {
			text = msg.Result.Content[0].Text
		}
		return nil, Refused(text)
	case len(msg.Result.StructuredContent) == 0:
		return nil, errors.New("chat: broker result has no structuredContent")
	}
	return msg.Result.StructuredContent, nil
}

// The broker's /api/chat/* routes (v5 §1.2, §3.3), each as the App's sponsored principal.
const (
	verifyPath       = "/api/chat/verify"
	reposPath        = "/api/chat/repos"
	threadsPath      = "/api/chat/threads"
	tasksPath        = "/api/chat/tasks"
	decisionsPath    = "/api/chat/decisions"
	stopsPath        = "/api/chat/stops"
	retriesPath      = "/api/chat/retries"
	answersPath      = "/api/chat/answers"
	commentsPath     = "/api/chat/comments"
	dmThreadsPath    = "/api/chat/dm-threads"
	projectsPath     = "/api/chat/projects"
	projectCardsPath = "/api/chat/project-cards"
)

// ActionRequest is the broker's ChatActionRequest, the one envelope every action route reads. Under
// the events transport the broker reads only Provider, Transport, the target (Room, Approval, Branch,
// Handoff, PlanHash), Text and Proof, and the target must equal what the signed value names; under
// socket there is no proof and Workspace, User, Channel, Thread, Action and Value are the identity
// envelope the route checks. A filing (FileTask) names Handoff and PlanHash and never a Room (R1).
type ActionRequest struct {
	Provider  string    `json:"provider"`
	Transport string    `json:"transport"`
	Room      string    `json:"room,omitempty"`
	Approval  string    `json:"approval,omitempty"`
	Branch    string    `json:"branch,omitempty"`
	Handoff   string    `json:"handoff,omitempty"`
	PlanHash  string    `json:"planHash,omitempty"`
	Ref       int64     `json:"ref,omitempty"`
	Action    string    `json:"action,omitempty"`
	Text      string    `json:"text,omitempty"`
	Workspace string    `json:"workspace,omitempty"`
	User      string    `json:"user,omitempty"`
	Channel   string    `json:"channel,omitempty"`
	Thread    string    `json:"thread,omitempty"`
	Value     string    `json:"value,omitempty"`
	Proof     *RawProof `json:"proof,omitempty"`
}

// ActionResult is an action route's answer: the closed code and the HTTP status it came with (the
// routes answer refusals with 400, 403, 409, 429 or 503 and a code, and the code is what the
// adapter's line reads). A filing that filed carries the factory's task, its room, issue and page.
type ActionResult struct {
	Result    string `json:"result"`
	Status    int    `json:"-"`
	Seq       int64  `json:"seq,omitempty"`
	Task      string `json:"task,omitempty"`
	Room      string `json:"room,omitempty"`
	Issue     int    `json:"issue,omitempty"`
	URL       string `json:"url,omitempty"`
	Duplicate bool   `json:"duplicate,omitempty"`
	// Issues is every task a filing made, in plan order (POST /api/chat/tasks): all of a wholePlans
	// plan's rooms, each bound to the thread by the broker.
	Issues []FiledIssue `json:"issues,omitempty"`
}

// Decide records one decide:approve or decide:deny click (POST /api/chat/decisions).
func (b Broker) Decide(ctx context.Context, r ActionRequest) (ActionResult, error) {
	return b.action(ctx, decisionsPath, r)
}

// Stop records one confirm:stop click (POST /api/chat/stops).
func (b Broker) Stop(ctx context.Context, r ActionRequest) (ActionResult, error) {
	return b.action(ctx, stopsPath, r)
}

// Retry records one confirm:retry or confirm:retry_deeper click (POST /api/chat/retries).
func (b Broker) Retry(ctx context.Context, r ActionRequest) (ActionResult, error) {
	return b.action(ctx, retriesPath, r)
}

// Answer records one confirm:answer click with the text the card bound (POST /api/chat/answers).
func (b Broker) Answer(ctx context.Context, r ActionRequest) (ActionResult, error) {
	return b.action(ctx, answersPath, r)
}

// FileTask files the stored handoff plan one confirm:task click names (POST /api/chat/tasks): the
// broker files the plan it stored under Handoff and PlanHash and binds the click's thread itself.
func (b Broker) FileTask(ctx context.Context, r ActionRequest) (ActionResult, error) {
	return b.action(ctx, tasksPath, r)
}

// action posts r to path and reads the closed code back, whatever its status. Anything without a
// code is transport: an error, never a result.
func (b Broker) action(ctx context.Context, path string, r ActionRequest) (ActionResult, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return ActionResult{}, err
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: path, body: body, json: true})
	if err != nil {
		return ActionResult{}, err
	}
	var out ActionResult
	if err := json.Unmarshal(raw, &out); err != nil || out.Result == "" {
		return ActionResult{}, fmt.Errorf("chat: %s answered %d with no result", path, status)
	}
	out.Status = status
	return out, nil
}

// ErrUnverified is a provider event the broker did not verify: a bad or stale signature, another
// workspace, an event kind it does not answer, or a provider not on a signed transport.
var ErrUnverified = errors.New("chat: the broker did not verify the provider's event")

// Verify forwards a non-action provider event to POST /api/chat/verify exactly as it came: its raw
// bytes as the body and its headers as headers. It answers the verified workspace ("" for an event
// that names none, a url_verification); ErrUnverified is
// the broker's permanent refusal (a 403 included, plain or not: the App's principal is not this
// provider's), any other error transport (503 included), so the caller answers the provider with a
// retryable status.
func (b Broker) Verify(ctx context.Context, p RawProof) (string, error) {
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: verifyPath, body: p.Body, header: p.Headers})
	if err != nil {
		return "", err
	}
	var out struct {
		OK        *bool  `json:"ok"`
		Workspace string `json:"workspace"`
	}
	if status == http.StatusForbidden {
		// Plain or not, a 403 is permanent: another provider's principal, or a workspace not ours.
		return "", ErrUnverified
	}
	if json.Unmarshal(raw, &out) != nil || out.OK == nil || status == http.StatusServiceUnavailable {
		return "", fmt.Errorf("chat: verify answered %d", status)
	}
	// The workspace is optional: a url_verification carries no team, and the broker answers it
	// {"ok":true} alone. The caller checks the workspace an event names.
	if status != http.StatusOK || !*out.OK {
		return "", ErrUnverified
	}
	return out.Workspace, nil
}

// RouteError is a non-action route's closed refusal: its status and code.
type RouteError struct {
	Status int
	Code   string
}

func (e *RouteError) Error() string {
	return fmt.Sprintf("chat: broker answered %d %s", e.Status, e.Code)
}

// routeError reads a non-200 answer: a *RouteError when it carries a code, else a transport error.
func routeError(path string, status int, raw []byte) error {
	var out struct {
		Result string `json:"result"`
	}
	if json.Unmarshal(raw, &out) == nil && out.Result != "" {
		return &RouteError{Status: status, Code: out.Result}
	}
	return fmt.Errorf("chat: %s answered %d", path, status)
}

// Repos is GET /api/chat/repos's answer: whether the chat user is linked, their GitHub login, and the repositories they
// may file into with each one's gate verdict.
type Repos struct {
	Linked bool `json:"linked"`
	// Login is the linked person's GitHub login, display only (R11); "" when unlinked or unreadable.
	Login        string `json:"login,omitempty"`
	Repositories []Repo `json:"repositories"`
}

// Repo is one repository as /api/chat/repos answers it (v5 §2.2, §2.3): Eligible says whether chat
// may file into it and Reason why not; the ceilings are the factory's.
type Repo struct {
	Repository       string  `json:"repository"`
	Private          bool    `json:"private"`
	Eligible         bool    `json:"eligible"`
	Reason           string  `json:"reason,omitempty"`
	AllowChatPrivate bool    `json:"allowChatPrivate"`
	DefaultWorkflow  string  `json:"defaultWorkflow,omitempty"`
	MaxCostUSD       float64 `json:"maxCostUSD,omitempty"`
	DailyUSD         float64 `json:"dailyUSD,omitempty"`
}

// Repos reads the repositories one chat user of the App's own provider and workspace may file into.
func (b Broker) Repos(ctx context.Context, user string) (Repos, error) {
	path := reposPath + "?" + url.Values{"user": {user}}.Encode()
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: path})
	if err != nil {
		return Repos{}, err
	}
	if status != http.StatusOK {
		return Repos{}, routeError(reposPath, status, raw)
	}
	var out Repos
	if err := json.Unmarshal(raw, &out); err != nil {
		return Repos{}, fmt.Errorf("chat: repos decode: %w", err)
	}
	return out, nil
}

// Project is GET /api/chat/projects/{id}'s answer: the Lock-3 filtered project/v1 view plus
// Private when Lock 3 collapsed the project's umbrella itself into a restricted stub.
type Project struct {
	projectwire.View
	Private bool `json:"private,omitempty"`
}

// Project reads one Lock-3 filtered project view for the App's sponsored principal
// (GET /api/chat/projects/{id}).
func (b Broker) Project(ctx context.Context, id string) (Project, error) {
	path := projectsPath + "/" + url.PathEscape(id)
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: path})
	if err != nil {
		return Project{}, err
	}
	if status != http.StatusOK {
		return Project{}, routeError(projectsPath, status, raw)
	}
	var out Project
	if err := json.Unmarshal(raw, &out); err != nil {
		return Project{}, fmt.Errorf("chat: project decode: %w", err)
	}
	return out, nil
}

// LookupProject resolves a project selector (8-char id, owner/name#N, or umbrella URL) on the
// broker (GET /api/chat/projects?selector=...), enforcing optional per-user chat_links + GitHub
// CanRead standing (user) and optional repository scope narrowing (repos).
func (b Broker) LookupProject(ctx context.Context, selector, user string, repos []string) (Project, error) {
	q := url.Values{"selector": {selector}}
	if user != "" {
		q.Set("user", user)
	}
	for _, r := range repos {
		if r != "" {
			q.Add("repo", r)
		}
	}
	path := projectsPath + "?" + q.Encode()
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: path})
	if err != nil {
		return Project{}, err
	}
	if status != http.StatusOK {
		return Project{}, routeError(projectsPath, status, raw)
	}
	var out Project
	if err := json.Unmarshal(raw, &out); err != nil {
		return Project{}, fmt.Errorf("chat: project lookup decode: %w", err)
	}
	return out, nil
}

// ProjectCard is one live-edited Project card binding persisted in broker chat_project_cards (D11).
type ProjectCard struct {
	Project   string    `json:"project"`
	Channel   string    `json:"channel"`
	Message   string    `json:"message"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
}

// GetProjectCard looks up the live-edited Project card binding for (project, channel) in the App's
// workspace (GET /api/chat/project-cards?project=&channel=).
func (b Broker) GetProjectCard(ctx context.Context, project, channel string) (ProjectCard, bool, error) {
	q := url.Values{"project": {project}}
	if channel != "" {
		q.Set("channel", channel)
	}
	path := projectCardsPath + "?" + q.Encode()
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: path})
	if err != nil {
		return ProjectCard{}, false, err
	}
	if status != http.StatusOK {
		return ProjectCard{}, false, routeError(projectCardsPath, status, raw)
	}
	var out struct {
		Cards []ProjectCard `json:"cards"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return ProjectCard{}, false, fmt.Errorf("chat: project cards decode: %w", err)
	}
	if len(out.Cards) == 0 {
		return ProjectCard{}, false, nil
	}
	return out.Cards[0], true, nil
}

// PutProjectCard upserts the live-edited Project card message id for (project, channel) in the
// App's workspace (PUT /api/chat/project-cards).
func (b Broker) PutProjectCard(ctx context.Context, project, channel, message string) error {
	body, err := json.Marshal(struct {
		Project string `json:"project"`
		Channel string `json:"channel"`
		Message string `json:"message"`
	}{Project: project, Channel: channel, Message: message})
	if err != nil {
		return err
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPut, path: projectCardsPath, body: body, json: true})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return routeError(projectCardsPath, status, raw)
	}
	return nil
}

// MentionTarget is one @mentioned user resolved on the broker for a KindTeamComment: their
// optional GitHub login, provider user id, whether the room is restricted to a stub-only ping,
// and whether this mention has already been delivered.
type MentionTarget struct {
	Login     string `json:"login,omitempty"`
	UserID    string `json:"userId"`
	StubOnly  bool   `json:"stubOnly,omitempty"`
	Delivered bool   `json:"delivered,omitempty"`
}

// DMThread is one user's Slack DM thread binding for a room, used for follow-up comment delivery
// and inbound DM replies.
type DMThread struct {
	Room    string `json:"room"`
	UserID  string `json:"userId"`
	Channel string `json:"channel"`
	Thread  string `json:"thread"`
	LastSeq int64  `json:"lastSeq,omitempty"`
}

// DMThreadPut is PUT /api/chat/dm-threads's body: upserts one user's Slack DM thread binding for
// a room and optionally marks a mention sequence as delivered.
type DMThreadPut struct {
	Room         string `json:"room"`
	UserID       string `json:"userId"`
	Channel      string `json:"channel"`
	Thread       string `json:"thread"`
	LastSeq      int64  `json:"lastSeq,omitempty"`
	DeliveredSeq int64  `json:"deliveredSeq,omitempty"`
}

// Comment is GET /api/chat/comments/{room}/{seq}'s answer: one redacted KindTeamComment for
// outbound mirroring to a bound chat thread and Slack DM mention/follow-up delivery. Restricted
// is true under Lock 3 (zero author/text).
type Comment struct {
	Room          string          `json:"room"`
	Seq           int64           `json:"seq"`
	Author        string          `json:"author,omitempty"`
	Via           string          `json:"via,omitempty"`
	Text          string          `json:"text,omitempty"`
	Restricted    bool            `json:"restricted"`
	OriginChannel string          `json:"originChannel,omitempty"`
	OriginThread  string          `json:"originThread,omitempty"`
	Repository    string          `json:"repository,omitempty"`
	Issue         int             `json:"issue,omitempty"`
	RoomTitle     string          `json:"roomTitle,omitempty"`
	Mentions      []MentionTarget `json:"mentions,omitempty"`
	DMThreads     []DMThread      `json:"dmThreads,omitempty"`
}

// CommentRequest is POST /api/chat/comments's body: one inbound human thread reply.
type CommentRequest struct {
	Room      string `json:"room"`
	Channel   string `json:"channel"`
	Thread    string `json:"thread"`
	MessageTS string `json:"messageTS"`
	User      string `json:"user"`
	Text      string `json:"text"`
}

// CommentResult is POST /api/chat/comments's answer: the closed result code and event seq when
// recorded or deduplicated.
type CommentResult struct {
	Result string `json:"result"`
	Seq    int64  `json:"seq,omitempty"`
	Status int    `json:"-"`
}

// GetComment reads one redacted team comment for outbound mirroring (GET /api/chat/comments/{room}/{seq}).
func (b Broker) GetComment(ctx context.Context, room string, seq int64) (Comment, error) {
	path := fmt.Sprintf("%s/%s/%d", commentsPath, url.PathEscape(room), seq)
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: path})
	if err != nil {
		return Comment{}, err
	}
	if status != http.StatusOK {
		return Comment{}, routeError(commentsPath, status, raw)
	}
	var out Comment
	if err := json.Unmarshal(raw, &out); err != nil {
		return Comment{}, fmt.Errorf("chat: comment decode: %w", err)
	}
	return out, nil
}

// PostComment records one inbound human thread reply as a KindTeamComment (POST /api/chat/comments).
func (b Broker) PostComment(ctx context.Context, in CommentRequest) (CommentResult, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return CommentResult{}, err
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: commentsPath, body: body, json: true})
	if err != nil {
		return CommentResult{}, err
	}
	var out CommentResult
	if err := json.Unmarshal(raw, &out); err != nil || out.Result == "" {
		return CommentResult{}, fmt.Errorf("chat: %s answered %d with no result", commentsPath, status)
	}
	out.Status = status
	return out, nil
}

// PutDMThread upserts a user's Slack DM thread binding for a room (PUT /api/chat/dm-threads).
func (b Broker) PutDMThread(ctx context.Context, in DMThreadPut) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPut, path: dmThreadsPath, body: body, json: true})
	if err != nil {
		return err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return routeError(dmThreadsPath, status, raw)
	}
	return nil
}

// RecordMentionDelivery records that a comment mention was delivered to userID and reports
// whether it had already been delivered (POST /api/chat/dm-threads/delivered).
func (b Broker) RecordMentionDelivery(ctx context.Context, room string, seq int64, userID string) (bool, error) {
	body, err := json.Marshal(struct {
		Room   string `json:"room"`
		Seq    int64  `json:"seq"`
		UserID string `json:"userId"`
	}{Room: room, Seq: seq, UserID: userID})
	if err != nil {
		return false, err
	}
	path := dmThreadsPath + "/delivered"
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: path, body: body, json: true})
	if err != nil {
		return false, err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return false, routeError(path, status, raw)
	}
	var out struct {
		AlreadyDelivered bool `json:"alreadyDelivered"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return false, fmt.Errorf("chat: dm mention delivery decode: %w", err)
	}
	return out.AlreadyDelivered, nil
}

// MuteRoom mutes Slack DM follow-up notifications for userID in room
// (POST /api/chat/dm-threads/{room}/mute).
func (b Broker) MuteRoom(ctx context.Context, room, userID string) error {
	body, err := json.Marshal(struct {
		UserID string `json:"userId"`
	}{UserID: userID})
	if err != nil {
		return err
	}
	path := dmThreadsPath + "/" + url.PathEscape(room) + "/mute"
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: path, body: body, json: true})
	if err != nil {
		return err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return routeError(dmThreadsPath, status, raw)
	}
	return nil
}
