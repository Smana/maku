// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/mcpwire"
)

// The relay's bounds.
const (
	maxLine     = 4 << 20 // one stdio message, either way
	maxReply    = 8 << 20 // one answer from the broker
	maxInFlight = 8       // requests relayed at once; past it, a request is refused, never queued
	defaultPoll = 5 * time.Second
	maxPoll     = 30 * time.Second
	roomWait    = 60 * time.Second // how long issue_file waits for the room of an issue it started
	rootsWait   = 5 * time.Second  // how long the relay waits for the client's roots
)

// defaultElicitWait caps the wait for the developer's answer to start's form. A client may declare
// elicitation and never render the form (OpenCode, 2026-11-09), so the wait is bounded and the draft
// fallback follows. It is long enough to read the issue and answer: at 60 s a developer reading the
// form lost it (aws-0, 2026-11-18). maku setup gives OpenCode a 15 min tool timeout, above it.
const defaultElicitWait = 5 * time.Minute

// elicitWait is how long issue_file waits for the developer's answer; a var so a test can shorten it.
var elicitWait = defaultElicitWait

// defaultTaskResultWait bounds one tasks/result call. The broker already ends a task at its ttl
// (15 min at most), so this is a backstop for a broker that never reports a terminal status: it
// sits past that ttl, so a healthy wait is never cut.
const defaultTaskResultWait = 20 * time.Minute

// taskResultWait is that bound; a var so a test can shorten it.
var taskResultWait = defaultTaskResultWait

// Relay is maku mcp: an MCP server on stdio for a local coding agent. It relays each message to
// the broker's /mcp with the developer's token (factory interfaces F2), and serves one tool of its
// own, issue_file, which files a drafted issue with the developer's gh once they confirm it (F3).
// It blocks tasks/result itself, polling tasks/get, so no request to the broker outlives its proxy.
type Relay struct {
	URL   string                                // https://rooms.<private domain>
	Token func(context.Context) (string, error) // a valid access token, asked for on every request
	HC    *http.Client                          // httpx: each request bounded
	File  IssueFiler                            // files an accepted draft; nil refuses issue_file
	// Issues reads and edits an existing issue for need_answer; nil refuses that tool.
	Issues IssueEditor
	// FactoryLogin is the only comment author need_answer trusts for its public fallback.
	// Empty disables that fallback; an authorized brief question remains available.
	FactoryLogin string
	// Label puts a label on the issue just filed, as the developer; nil refuses to start one.
	Label Labeler
	// Unlabel removes a label before Label re-applies it when answer restarts an escalated task;
	// nil skips the removal step.
	Unlabel Labeler
	// Advanced lists the rare tools after the six, then every other tool the broker lists (maku mcp
	// --advanced). Without it only the six are listed; an unlisted tool is still relayed when called.
	Advanced bool
	// ClassLabel puts a planned issue's workflow:<p> pin on it before Label starts the factory
	// (P5, P7); nil starts without it, and the factory then decides itself.
	ClassLabel Labeler
	// Dir is the directory maku keeps its files in: what the client declares at initialize is
	// recorded beside config.json there. Empty records nothing, so a relay built as a probe (maku
	// doctor's) leaves no trace and claims nothing about a client it did not meet.
	Dir string
	// RoomWait bounds how long issue_file waits for the room of an issue it started; zero is roomWait.
	RoomWait time.Duration
	// After waits d; nil is time.After. Tests step their own.
	After func(d time.Duration) <-chan time.Time
	// Log is where maku mcp says what it did not do for the client (stderr in the CLI); nil is silent.
	Log *slog.Logger
	// RootsWait bounds the client's answer to roots/list; zero is rootsWait.
	RootsWait time.Duration
	// Git runs room_checkout's git; nil is RunGit. Tests replace it.
	Git Git
	// Workspace is where the developer works; empty is the directory maku mcp was started in, which
	// is the project for every agent that starts a stdio server. Tests set it.
	Workspace string
	// Login is what the relay signs the developer in with when a tool call finds no valid token;
	// nil (a local broker, a probe) leaves sign-in to `maku login`.
	Login *DeviceLogin
	// handlers are the local tools; nil is the relay's own (localHandlers). Tests replace them.
	handlers map[string]localTool

	out     io.Writer
	outMu   sync.Mutex
	mu      sync.Mutex
	version string                          // the revision initialize settled on
	forms   bool                            // the client can ask its human in a form (elicitation)
	urls    bool                            // the client can open a URL for its human (elicitation, URL mode)
	roots   bool                            // the client answers roots/list
	local   map[string]*localEntry          // the local tool calls in flight, by request id (idKey)
	waiting map[string]chan json.RawMessage // the relay's own requests to the client, by id
	nextID  int
	// handoffFails counts the handoff refusals in a row that a second try can pass (handoffFailed).
	handoffFails int
	// offline is why the relay last answered a handshake or a tool list for the broker; causeNone
	// once the broker has answered since.
	offline cause
	// signin is the one device authorization the relay may have open; bg owns its goroutine.
	signin signIn
	bg     sync.WaitGroup
}

// log is the relay's logger, discarding when none was injected.
func (r *Relay) log() *slog.Logger {
	if r.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return r.Log
}

// message is any JSON-RPC message, read far enough to route it.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

// Serve relays the messages read from in, one per line, writing each answer to out, until in ends
// or ctx does. Requests run concurrently, at most maxInFlight; the client's answers to the relay's
// own requests are read at once, so a request waiting on one never blocks the line.
func (r *Relay) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	r.out, r.waiting, r.local = out, map[string]chan json.RawMessage{}, map[string]*localEntry{}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	g := &errgroup.Group{}
	g.SetLimit(maxInFlight)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var m message
		if json.Unmarshal(line, &m) != nil || m.JSONRPC != "2.0" {
			r.write(mcpwire.Response(nil, nil, &mcpwire.Error{Code: mcpwire.ParseError, Message: "parse error"}))
			continue
		}
		if m.Method == "" { // an answer: the relay asks the client nothing it waits on, so there is none to take
			continue
		}
		raw := append([]byte(nil), line...)
		if len(m.ID) == 0 {
			// A notification is posted before the next line is read: MCP wants the client's
			// notifications (initialized above all) to reach the broker ahead of its later requests.
			// A hung broker holds the line only as long as one forward, which HC bounds.
			r.handle(ctx, m, raw, nil)
			continue
		}
		// A local call is registered here, before its goroutine starts: the client's cancellation
		// is handled inline, and may be the very next line.
		pre := r.reserve(ctx, m)
		if !g.TryGo(func() error { r.handle(ctx, m, raw, pre); return nil }) {
			r.release(pre)
			r.write(mcpwire.Response(m.ID, nil, &mcpwire.Error{Code: mcpwire.InternalError, Message: "busy: 8 requests in flight"}))
		}
	}
	cancel() // stdin closed: the client is gone, so are the answers it waited for
	_ = g.Wait()
	r.bg.Wait() // a sign-in still polling: ctx has ended it
	return sc.Err()
}

// handle serves one request or notification.
func (r *Relay) handle(ctx context.Context, m message, raw []byte, pre *localEntry) {
	if len(m.ID) == 0 { // a notification: relayed, never answered
		if m.Method == "notifications/cancelled" && r.cancelLocal(m.Params) {
			return // the client's cancellation of a call only the relay serves
		}
		_, _ = r.forward(ctx, raw)
		return
	}
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			Capabilities    struct {
				Elicitation json.RawMessage `json:"elicitation"`
				Roots       json.RawMessage `json:"roots"`
				Prompts     json.RawMessage `json:"prompts"`
			} `json:"capabilities"`
			ClientInfo struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(m.Params, &p)
		forms, urls := elicitationModes(p.Capabilities.Elicitation)
		roots, prompts := present(p.Capabilities.Roots), present(p.Capabilities.Prompts)
		r.mu.Lock()
		r.urls = urls
		r.mu.Unlock()
		res, err := r.relay(ctx, raw)
		if err != nil {
			// The handshake never fails: a client that is refused here drops the server for the whole
			// session. The relay answers it, and the first tool call says why.
			r.wentOffline(err)
			res, _ = json.Marshal(localInitialize(p.ProtocolVersion))
		}
		var v struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if json.Unmarshal(res, &v) == nil {
			r.mu.Lock()
			r.version = v.ProtocolVersion
			r.mu.Unlock()
		}
		// Whatever the broker answered, this client has now declared itself: what a later
		// `maku doctor --client <name>` may say about it is what is recorded here (fast-follow 4).
		r.recordCaps(Caps{Client: p.ClientInfo.Name, Version: p.ClientInfo.Version, Protocol: p.ProtocolVersion,
			Forms: forms, URLs: urls, Roots: roots, Prompts: prompts})
		r.reply(m, res, nil)
	case "tools/list":
		res, err := r.relay(ctx, raw)
		switch {
		case err == nil:
			if r.Advanced {
				res, err = withLocalTools(res)
			}
			if err == nil {
				r.saveTools(res)
				r.backOnline(false) // the client now holds the broker's list
			}
		case causeOf(err) != causeNone:
			// The broker did not answer: the last list it gave, else the everyday tools by name.
			r.wentOffline(err)
			res, err = r.offlineTools(), nil
		}
		r.reply(m, res, err)
	case "prompts/list":
		res, err := r.relay(ctx, raw)
		if causeOf(err) != causeNone { // no prompt to offer, and no error to show for it
			res, err = json.RawMessage(`{"prompts":[]}`), nil
		}
		r.reply(m, res, err)
	case "tools/call":
		if pre != nil {
			if r.localSignedIn(ctx, m, pre) {
				r.callLocal(m, pre)
			}
			return
		}
		res, err := r.relay(ctx, raw)
		if causeOf(err) == causeSignedOut {
			// The call found no valid token: sign in where the developer is, then run it once.
			refusal, ok := r.signedIn(ctx, ctx)
			if !ok {
				if refusal != nil {
					r.write(mcpwire.Response(m.ID, refusal, nil))
				}
				return
			}
			res, err = r.relay(ctx, raw)
		}
		if err == nil {
			r.backOnline(true)
		}
		if msg, old := olderBroker(callName(m.Params), err); old {
			r.write(mcpwire.Response(m.ID, mcpwire.ToolError(msg), nil))
			return
		}
		r.reply(m, res, err)
	default:
		res, err := r.relay(ctx, raw)
		r.reply(m, res, err)
	}
}

// relayed is the broker's JSON-RPC answer to one request: its result, or its error as is.
type relayed struct{ e json.RawMessage }

func (e relayed) Error() string { return string(e.e) }

// relay sends raw to the broker and returns the answer's result; a JSON-RPC error comes back as
// relayed, a refusal of the request as a *Refusal or a transport error.
func (r *Relay) relay(ctx context.Context, raw []byte) (json.RawMessage, error) {
	body, err := r.forward(ctx, raw)
	if err != nil {
		return nil, err
	}
	var a message
	if err := json.Unmarshal(body, &a); err != nil {
		return nil, fmt.Errorf("the broker's answer: %w", err)
	}
	if len(a.Error) > 0 {
		return nil, relayed{a.Error}
	}
	return a.Result, nil
}

// reply answers m with res, or with err: the broker's own error as is; a refusal or a failure to
// reach it as a tool result that names its cause for tools/call, so the model can tell the
// developer, else as -32603.
func (r *Relay) reply(m message, res json.RawMessage, err error) {
	var rel relayed
	switch {
	case err == nil:
		r.write(mcpwire.Response(m.ID, res, nil))
	case errors.As(err, &rel):
		r.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": rel.e})
	case m.Method == "tools/call":
		r.write(mcpwire.Response(m.ID, causeResult(err), nil))
	default:
		r.write(mcpwire.Response(m.ID, nil, &mcpwire.Error{Code: mcpwire.InternalError, Message: explainRelay(err)}))
	}
}

// explainRelay says what the developer does about err, in one line: the words of the relay's own
// tools and of the maku commands. A relayed tool call answers with causeResult instead.
func explainRelay(err error) string {
	var refused *Refusal
	switch {
	case errors.Is(err, errToken), errors.As(err, &refused) && refused.Code == http.StatusUnauthorized && refused.Reason == "":
		return "not_logged_in: run maku login in a terminal; maku mcp reads the new token on the next call, with no restart"
	case errors.As(err, &refused) && refused.Code == http.StatusNotFound:
		return "mcp_off: the broker serves no /mcp; an operator turns on human.mcp.enabled"
	case errors.As(err, &refused) && (refused.Reason == mcpNeedsMaku || refused.Reason == mcpNeedsRoomctl):
		return mcpNeedsMaku + ": the broker takes maku's own token only"
	case errors.As(err, &refused):
		return refused.Error()
	}
	return "unavailable: " + err.Error() + "\nnext: " + nextDoctor
}

// movedTools are the tools maku mcp served itself until the broker took them over.
var movedTools = []string{mcpwire.Start, mcpwire.Wait, mcpwire.Answer, mcpwire.Cancel}

// brokerTooOld is the reason a call to one of movedTools fails against a broker that does not serve
// it yet.
const brokerTooOld = "broker_too_old"

// olderBroker reads err as an older broker's answer to one of movedTools: its -32602 "unknown tool".
// maku mcp keeps no copy of those tools to fall back to, so the answer is the one line the developer
// acts on.
func olderBroker(name string, err error) (string, bool) {
	var rel relayed
	if !slices.Contains(movedTools, name) || !errors.As(err, &rel) {
		return "", false
	}
	var e struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(rel.e, &e) != nil || e.Code != mcpwire.InvalidParams || !strings.HasPrefix(strings.ToLower(e.Message), "unknown tool") {
		return "", false
	}
	return brokerTooOld + ": this broker does not serve " + name + " yet, and maku mcp no longer does. " +
		"Ask its operator to upgrade Maku, or install the maku release that matches the broker.\n" +
		"next: show the developer this line as it is and stop", true
}

// mcpNeedsMaku is the broker's 403 for a token that is not maku's; mcpNeedsRoomctl is its
// pre-rename spelling, accepted during release N.
const (
	mcpNeedsMaku    = "mcp_needs_maku"
	mcpNeedsRoomctl = "mcp_needs_roomctl"
)

// forward posts raw to the broker's /mcp and returns the JSON-RPC answer: nil for a notification.
func (r *Relay) forward(ctx context.Context, raw []byte) ([]byte, error) {
	tok, err := r.Token(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errToken, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.URL+"/mcp", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if tok != "" { // a local broker takes no token
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	r.mu.Lock()
	settled := r.version
	r.mu.Unlock()
	metadataHeaders(req.Header, raw, settled)
	resp, err := r.HC.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mcp: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusAccepted:
		return nil, nil
	// A 400 carries a JSON-RPC error (the protocol version, a header mismatch), and so does a
	// 2026-07-28 broker's 404 for a method it does not serve; a 404 with any other body is no /mcp.
	case http.StatusOK, http.StatusBadRequest, http.StatusNotFound:
		if resp.StatusCode == http.StatusOK || strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
			body, err := httpx.ReadBody(resp.Body, maxReply)
			if err != nil {
				return nil, fmt.Errorf("mcp: %w", err)
			}
			if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
				return lastData(body), nil
			}
			return body, nil
		}
	}
	why, _ := httpx.ReadBody(resp.Body, 1<<10)
	ref := &Refusal{Op: "mcp", Code: resp.StatusCode}
	if r := strings.TrimSpace(string(why)); r == userInactive || r == mcpNeedsMaku || r == mcpNeedsRoomctl {
		ref.Reason = r
	}
	return nil, ref
}

// metadataHeaders writes the request metadata the HTTP transport requires for raw. A 2026-07-28
// message names its revision in _meta: it is mirrored with the method and, for the three methods
// that have one, the name. Any other message carries the revision initialize settled on, if any.
func metadataHeaders(h http.Header, raw []byte, settled string) {
	var m struct {
		Method string `json:"method"`
		Params struct {
			Name string                     `json:"name"`
			URI  string                     `json:"uri"`
			Meta map[string]json.RawMessage `json:"_meta"`
		} `json:"params"`
	}
	_ = json.Unmarshal(raw, &m)
	var version string
	_ = json.Unmarshal(m.Params.Meta["io.modelcontextprotocol/protocolVersion"], &version)
	if version == "" {
		if settled != "" {
			h.Set("MCP-Protocol-Version", settled)
		}
		return
	}
	h.Set("MCP-Protocol-Version", version)
	h.Set("Mcp-Method", m.Method)
	name := ""
	switch m.Method {
	case "tools/call", "prompts/get":
		name = m.Params.Name
	case "resources/read":
		name = m.Params.URI
	}
	if name != "" {
		h.Set("Mcp-Name", headerValue(name))
	}
}

// headerValue is v as an Mcp-Name value: as it is when it is visible ASCII with no space at either
// end and does not look like the sentinel, else the transport's Base64 form of its UTF-8 bytes.
func headerValue(v string) string {
	plain := v == strings.TrimSpace(v) && !(strings.HasPrefix(v, "=?base64?") && strings.HasSuffix(v, "?="))
	for i := 0; plain && i < len(v); i++ {
		plain = v[i] >= 0x20 && v[i] <= 0x7e
	}
	if plain {
		return v
	}
	return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(v)) + "?="
}

// lastData is a server-sent event stream's last data line: the answer.
func lastData(body []byte) []byte {
	var last []byte
	for line := range bytes.SplitSeq(body, []byte("\n")) {
		if d, ok := bytes.CutPrefix(bytes.TrimRight(line, "\r"), []byte("data: ")); ok {
			last = d
		}
	}
	return last
}

// taskResult blocks for the client, which may: it polls tasks/get at the task's pollInterval
// until the task is terminal, then relays tasks/result.
func (r *Relay) taskResult(ctx context.Context, m message, raw []byte) (json.RawMessage, error) {
	var p struct {
		TaskID string `json:"taskId"`
	}
	_ = json.Unmarshal(m.Params, &p)
	ctx, cancel := context.WithTimeout(ctx, taskResultWait)
	defer cancel()
	get, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "maku-poll", "method": "tasks/get", "params": map[string]string{"taskId": p.TaskID}})
	for {
		res, err := r.relay(ctx, get)
		if err != nil {
			return nil, err
		}
		var t struct {
			Status       string `json:"status"`
			PollInterval int64  `json:"pollInterval"`
		}
		if err := json.Unmarshal(res, &t); err != nil {
			return nil, fmt.Errorf("tasks/get: %w", err)
		}
		if t.Status != "working" && t.Status != "input_required" {
			return r.relay(ctx, raw)
		}
		wait := min(max(time.Duration(t.PollInterval)*time.Millisecond, time.Second), maxPoll)
		if t.PollInterval <= 0 {
			wait = defaultPoll
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-r.after(wait):
		}
	}
}

func (r *Relay) after(d time.Duration) <-chan time.Time {
	if r.After != nil {
		return r.After(d)
	}
	return time.After(d)
}

// ask sends the client a request of the relay's own and waits for its answer, its result or its
// error object, for at most elicitWait.
func (r *Relay) ask(ctx context.Context, method string, params any) (message, error) {
	r.mu.Lock()
	r.nextID++
	id := "maku-" + strconv.Itoa(r.nextID)
	ch := make(chan json.RawMessage, 1)
	r.waiting[id] = ch
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.waiting, id)
		r.mu.Unlock()
	}()
	r.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	ctx, cancel := context.WithTimeout(ctx, elicitWait)
	defer cancel()
	select {
	case <-ctx.Done():
		// Take the question back: the client stops asking its human, and its answer is not waited for.
		r.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/cancelled",
			"params": map[string]any{"requestId": id, "reason": "the request that needed the answer ended"}})
		return message{}, ctx.Err()
	case raw := <-ch:
		var m message
		return m, json.Unmarshal(raw, &m)
	}
}

// answered hands the client's answer to the request of the relay's that waits for it.
func (r *Relay) answered(m message) {
	var id string
	if json.Unmarshal(m.ID, &id) != nil {
		return
	}
	r.mu.Lock()
	ch, ok := r.waiting[id]
	if ok {
		delete(r.waiting, id)
	}
	r.mu.Unlock()
	if !ok {
		return
	}
	raw, _ := json.Marshal(m)
	select {
	case ch <- raw:
	default:
	}
}

// write sends one message to the client, a line at a time.
func (r *Relay) write(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	r.outMu.Lock()
	defer r.outMu.Unlock()
	_, _ = r.out.Write(append(b, '\n'))
}

// resolveCall is the tools/call m with its room reference, the argument key, resolved to an id, or
// the refusal.
func (r *Relay) resolveCall(ctx context.Context, m message, key string) ([]byte, any) {
	var p map[string]json.RawMessage
	if json.Unmarshal(m.Params, &p) != nil {
		return nil, nil
	}
	args, refusal := r.resolveArgs(ctx, p["arguments"], key)
	if refusal != nil {
		return nil, refusal
	}
	if args != nil {
		p["arguments"] = args
	}
	params, _ := json.Marshal(p)
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "method": m.Method, "params": json.RawMessage(params)})
	return raw, nil
}
