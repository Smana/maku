// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/sponsored"
)

// testHandoffID is a handoff id in the broker's shape.
const testHandoffID = "abcdefghijklmnopqrstuvwxyz"

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

type rpc struct {
	Method string `json:"method"`
	Params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	} `json:"params"`
}

// fakeBroker answers every tools/call with result, recording what it was sent. accept is the one
// bearer it takes; "" accepts any.
type fakeBroker struct {
	mu      sync.Mutex
	calls   []rpc
	headers []http.Header
	accept  string
	result  string
	srv     *httptest.Server
}

func newFakeBroker(t *testing.T, accept, result string) *fakeBroker {
	t.Helper()
	f := &fakeBroker{accept: accept, result: result}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var c rpc
		_ = json.Unmarshal(b, &c)
		f.mu.Lock()
		f.calls = append(f.calls, c)
		f.headers = append(f.headers, r.Header.Clone())
		f.mu.Unlock()
		if r.URL.Path != "/mcp" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if f.accept != "" && r.Header.Get("Authorization") != "Bearer "+f.accept {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":%s}`, f.result)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func staticTokens(tok string) *Tokens {
	return &Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: tok, Expiry: time.Now().Add(time.Hour)}, nil
	}}
}

func TestBrokerRefusalIsRefused(t *testing.T) {
	f := newFakeBroker(t, "", `{"isError":true,"content":[{"type":"text","text":"rejected: template"}]}`)
	b := Broker{URL: f.srv.URL, Tokens: staticTokens("tok"), HC: f.srv.Client()}
	_, err := b.RunCreate(context.Background(), RunCreate{Repo: "Smana/x", Title: "t"})
	var r Refused
	if !errors.As(err, &r) || string(r) != "rejected: template" || err.Error() != "rejected: template" {
		t.Fatalf("%T %v", err, err)
	}
}

func TestBrokerRunCreate(t *testing.T) {
	f := newFakeBroker(t, "", `{"structuredContent":{"room":"r-1","issue":42,"duplicate":true}}`)
	b := Broker{URL: f.srv.URL, Tokens: staticTokens("tok"), HC: f.srv.Client()}
	body := "## What is wrong\nx\n## What it should be\ny\n## Acceptance check\nz"
	ref := "slack/T01ABC/C03/1729.0001"
	res, err := b.RunCreate(context.Background(), RunCreate{
		Repo: "Smana/ai-native-ref", Title: "docs(agents): the link is dead", Body: body,
		MaxCostUSD: 2, OnBehalfOf: "slack:T01ABC/U02DEF", Ref: ref, Key: "T01ABC/C03/1729.0002"})
	if err != nil || !reflect.DeepEqual(res, RunResult{Room: "r-1", Issue: 42, Duplicate: true}) {
		t.Fatalf("%+v %v", res, err)
	}
	want := map[string]any{"repo": "Smana/ai-native-ref", "title": "docs(agents): the link is dead",
		"text": body, "dataClass": "public",
		"max_cost": 2.0, "on_behalf_of": "slack:T01ABC/U02DEF", "ref": ref,
		"idempotency_key": "T01ABC/C03/1729.0002"}
	c := f.calls[0]
	if c.Params.Name != "run_create" || !maps.Equal(c.Params.Arguments, want) {
		t.Fatalf("%+v", c.Params)
	}
	if !sponsored.ValidRef(ref) {
		t.Fatalf("broker would refuse ref %q", ref)
	}
}

func TestBrokerRoutineDigestAndRetry401(t *testing.T) {
	var attempts int
	var gotMethod, gotPath, gotQuery, gotAuth, gotCT string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		if attempts == 1 {
			http.Error(w, "expired", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"window":"7d","repositories":[{"repository":"Smana/maku","routines":[{"name":"dead-links","runs":2,"merged":1,"costUSD":0.5}]}]}`))
	}))
	defer srv.Close()

	var tokSeq int
	tokens := &Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
		tokSeq++
		return &oauth2.Token{AccessToken: fmt.Sprintf("tok-%d", tokSeq), Expiry: time.Now().Add(time.Hour)}, nil
	}}
	b := Broker{URL: srv.URL, Tokens: tokens, HC: srv.Client()}
	got, err := b.RoutineDigest(t.Context(), []string{"Smana/maku"}, "7d")
	if err != nil {
		t.Fatalf("RoutineDigest error: %v", err)
	}
	if attempts != 2 || gotMethod != http.MethodGet || gotPath != "/api/routines/digest" || gotAuth != "Bearer tok-2" || gotCT != "" {
		t.Fatalf("attempts=%d method=%s path=%s auth=%s ct=%q", attempts, gotMethod, gotPath, gotAuth, gotCT)
	}
	if !strings.Contains(gotQuery, "window=7d") || !strings.Contains(gotQuery, "repositories=Smana%2Fmaku") {
		t.Fatalf("query = %q", gotQuery)
	}
	if got.Window != "7d" || len(got.Repositories) != 1 || got.Repositories[0].Routines[0].Name != "dead-links" {
		t.Fatalf("decoded digest = %+v", got)
	}
}

// A draft's run_create arguments are exactly today's; a proposal's send handoff and plan_hash in
// place of title, text and plan (UX2).
func TestRunCreateSendsTheHandoff(t *testing.T) {
	f := newFakeBroker(t, "", `{"structuredContent":{"room":"r-1","issue":42}}`)
	b := Broker{URL: f.srv.URL, Tokens: staticTokens("tok"), HC: f.srv.Client()}
	body := "## What is wrong\nx\n## What it should be\ny\n## Acceptance check\nz"
	draft := RunCreate{
		Repo: "Smana/ai-native-ref", Title: "docs(agents): the link is dead", Body: body,
		MaxCostUSD: 2, OnBehalfOf: "slack:T01ABC/U02DEF", Ref: "slack/T01ABC/C03/1729.0001", Key: "T01ABC/C03/1729.0001"}

	if _, err := b.RunCreate(context.Background(), draft); err != nil {
		t.Fatalf("run_create: %v", err)
	}
	plain := map[string]any{"repo": "Smana/ai-native-ref", "title": "docs(agents): the link is dead",
		"text": body, "dataClass": "public", "max_cost": 2.0, "on_behalf_of": "slack:T01ABC/U02DEF",
		"ref": "slack/T01ABC/C03/1729.0001", "idempotency_key": "T01ABC/C03/1729.0001"}
	if got := f.calls[0].Params.Arguments; !reflect.DeepEqual(got, plain) {
		t.Fatalf("the draft's arguments moved: %+v", got)
	}

	const planHash = "sha256:0d6c3b1b"
	proposal := RunCreate{
		Repo:       "Smana/ai-native-ref",
		Handoff:    testHandoffID,
		PlanHash:   planHash,
		MaxCostUSD: 2, OnBehalfOf: "slack:T01ABC/U02DEF", Ref: "slack/T01ABC/C03/1729.0001", Key: "T01ABC/C03/1729.0001"}
	if _, err := b.RunCreate(context.Background(), proposal); err != nil {
		t.Fatalf("run_create with a handoff: %v", err)
	}
	want := map[string]any{"repo": "Smana/ai-native-ref", "handoff": testHandoffID, "plan_hash": planHash,
		"dataClass": "public", "max_cost": 2.0, "on_behalf_of": "slack:T01ABC/U02DEF",
		"ref": "slack/T01ABC/C03/1729.0001", "idempotency_key": "T01ABC/C03/1729.0001"}
	got := f.calls[1].Params.Arguments
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("a proposal's arguments: %+v, want %+v", got, want)
	}
}

func TestBrokerNeverSendsTasks(t *testing.T) {
	f := newFakeBroker(t, "", `{"structuredContent":{}}`)
	b := Broker{URL: f.srv.URL, Tokens: staticTokens("tok"), HC: f.srv.Client()}
	_, _ = b.RunCreate(context.Background(), RunCreate{})
	for _, c := range f.calls {
		if strings.HasPrefix(c.Method, "tasks/") {
			t.Fatalf("sent %s", c.Method)
		}
	}
}

// L9: a 401 drops the token and retries once on a new one; a second 401 fails.
func TestBrokerRefreshesOn401(t *testing.T) {
	f := newFakeBroker(t, "t2", `{"structuredContent":{"repo":"Smana/x","title":"t","body":"b"}}`)
	var n atomic.Int32
	tokens := &Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: fmt.Sprintf("t%d", n.Add(1)), Expiry: time.Now().Add(time.Hour)}, nil
	}}
	b := Broker{URL: f.srv.URL, Tokens: tokens, HC: f.srv.Client()}
	if _, err := b.RunCreate(context.Background(), RunCreate{Repo: "Smana/x", Title: "t"}); err != nil || n.Load() != 2 {
		t.Fatalf("err %v fetches %d", err, n.Load())
	}

	f2 := newFakeBroker(t, "never", `{}`)
	n.Store(0)
	tokens = &Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: fmt.Sprintf("t%d", n.Add(1)), Expiry: time.Now().Add(time.Hour)}, nil
	}}
	b = Broker{URL: f2.srv.URL, Tokens: tokens, HC: f2.srv.Client()}
	if _, err := b.RunCreate(context.Background(), RunCreate{Repo: "Smana/x", Title: "t"}); err == nil || n.Load() != 2 {
		t.Fatalf("err %v fetches %d", err, n.Load())
	}
}

// The token cache is reused until it expires.
func TestTokensCache(t *testing.T) {
	var n int
	s := &Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
		n++
		return &oauth2.Token{AccessToken: "a", Expiry: time.Now().Add(time.Hour)}, nil
	}}
	for range 3 {
		if _, err := s.Token(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n != 1 {
		t.Fatalf("fetched %d times", n)
	}
}

// L9: the token fetch goes through the audited egress client, passed in the context.
func TestTokenFetchUsesHTTPClientFromContext(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"x","token_type":"Bearer","expires_in":3600}`))
	}))
	defer srv.Close()
	cc := clientcredentials.Config{ClientID: "i", ClientSecret: "s", TokenURL: srv.URL + "/oauth/v2/token"}
	hc := httpx.New(5*time.Second, nil)
	tokens := &Tokens{Fetch: func(ctx context.Context) (*oauth2.Token, error) {
		return cc.Token(context.WithValue(ctx, oauth2.HTTPClient, hc))
	}}
	if tok, err := tokens.Token(context.Background()); err != nil || tok != "x" || hits.Load() != 1 {
		t.Fatalf("%q %v %d", tok, err, hits.Load())
	}
}

// slack_link_code's answer reaches the user only as the link page with one code; slack_unlink says
// whether a link went; a broker without the tools is ErrUnknownTool.
func TestBrokerSlackLink(t *testing.T) {
	f := newFakeBroker(t, "tok", `{"structuredContent":{"url":"https://rooms.example/link/slack?code=abcdefghijklmnopqrstuvwxyz","expiresAt":"x"}}`)
	b := Broker{URL: f.srv.URL, Tokens: staticTokens("tok"), HC: f.srv.Client()}
	u, err := b.SlackLinkCode(context.Background(), "T01ABC", "U02DEF", "dana.h", "dana")
	if err != nil || u != "https://rooms.example/link/slack?code=abcdefghijklmnopqrstuvwxyz" {
		t.Fatalf("%q %v", u, err)
	}
	if c := f.calls[0]; c.Params.Name != "slack_link_code" || c.Params.Arguments["team"] != "T01ABC" || c.Params.Arguments["user"] != "U02DEF" ||
		c.Params.Arguments["handle"] != "dana.h" || c.Params.Arguments["name"] != "dana" {
		t.Fatalf("%+v", c)
	}
	for _, bad := range []string{"https://evil.example/phish?code=abcdefghijklmnopqrstuvwxyz", "https://rooms.example/link/slack?code=x",
		"https://rooms.example/link/slack?code=abcdefghijklmnopqrstuvwxyz&next=evil", "javascript:alert(1)"} {
		f.result = `{"structuredContent":{"url":` + jsonString(bad) + `}}`
		if _, err := b.SlackLinkCode(context.Background(), "T01ABC", "U02DEF", "", ""); err == nil {
			t.Errorf("%s: passed on", bad)
		}
	}
	f.result = `{"structuredContent":{"unlinked":true}}`
	if gone, err := b.SlackUnlink(context.Background(), "T01ABC", "U02DEF"); err != nil || !gone {
		t.Fatalf("%v %v", gone, err)
	}
	off := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"unknown tool: slack_link_code"}}`)
	}))
	t.Cleanup(off.Close)
	b.URL, b.HC = off.URL, off.Client()
	if _, err := b.SlackLinkCode(context.Background(), "T01ABC", "U02DEF", "", ""); !errors.Is(err, ErrUnknownTool) {
		t.Fatalf("off: %v", err)
	}
}

// handoff's schema exactly: a mention sends text and candidates, a reply continues by id and answer;
// handoff_check reads or pins the stored plan's workflow.
func TestHandoffCall(t *testing.T) {
	f := newFakeBroker(t, "", `{"structuredContent":{"id":"`+testHandoffID+`","text":"Repository Smana/ai-native-ref","question":{"text":"Which repository should this go to?","recommended":"Smana/ai-native-ref"},"ready":false,"workflow":"links-solo","budget":1.5}}`)
	b := Broker{URL: f.srv.URL, Tokens: staticTokens("tok"), HC: f.srv.Client()}

	got, err := b.Handoff(context.Background(), HandoffRequest{Text: "the install link in the README is dead",
		OnBehalfOf: "slack:T01ABC/U02DEF", Candidates: []string{"Smana/ai-native-ref"}, CeilingUSD: 1.5})
	want := HandoffResult{ID: testHandoffID, Text: "Repository Smana/ai-native-ref",
		Question: &HandoffQuestion{Text: "Which repository should this go to?", Recommended: "Smana/ai-native-ref"},
		Ready:    false, Workflow: "links-solo", Budget: 1.5}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("the result is %+v (%v), want %+v", got, err, want)
	}
	c := f.calls[0]
	if c.Method != "tools/call" || c.Params.Name != "handoff" {
		t.Fatalf("%+v", c)
	}
	wantArgs := map[string]any{"text": "the install link in the README is dead",
		"candidates": []any{"Smana/ai-native-ref"}, "on_behalf_of": "slack:T01ABC/U02DEF", "ceiling": 1.5}
	if !reflect.DeepEqual(c.Params.Arguments, wantArgs) {
		t.Fatalf("the arguments are %+v, want exactly %+v", c.Params.Arguments, wantArgs)
	}

	if _, err := b.Handoff(context.Background(), HandoffRequest{ID: testHandoffID, Answer: "the README in root",
		OnBehalfOf: "slack:T01ABC/U02DEF", CeilingUSD: 1.5}); err != nil {
		t.Fatalf("handoff continuation: %v", err)
	}
	cont := f.calls[1].Params.Arguments
	wantCont := map[string]any{"id": testHandoffID, "answer": "the README in root",
		"on_behalf_of": "slack:T01ABC/U02DEF", "ceiling": 1.5}
	if !reflect.DeepEqual(cont, wantCont) {
		t.Fatalf("continuation arguments: %+v, want %+v", cont, wantCont)
	}
}

func TestTokensSingleflightAndInvalidateDuringFetch(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	toks := &Tokens{
		Fetch: func(context.Context) (*oauth2.Token, error) {
			n := calls.Add(1)
			if n == 1 {
				close(entered)
				<-release
				return &oauth2.Token{AccessToken: "tok-1", Expiry: time.Now().Add(time.Hour)}, nil
			}
			return &oauth2.Token{AccessToken: "tok-2", Expiry: time.Now().Add(time.Hour)}, nil
		},
	}

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			got, err := toks.Token(t.Context())
			if err != nil || got != "tok-1" {
				t.Errorf("concurrent Token: %q, %v", got, err)
			}
		})
	}
	<-entered
	time.Sleep(10 * time.Millisecond)

	// Invalidate must not block on the in-flight Fetch (mu is not held across HTTP I/O).
	invDone := make(chan struct{})
	go func() {
		defer close(invDone)
		toks.Invalidate()
	}()
	select {
	case <-invDone:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("Invalidate blocked while Fetch was in flight")
	}

	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("coalesced Fetch calls = %d, want 1", calls.Load())
	}

	// Because Invalidate ran while tok-1 was in flight, tok-1 must not have been cached.
	got, err := toks.Token(t.Context())
	if err != nil || got != "tok-2" {
		t.Fatalf("after Invalidate: got %q, %v; want tok-2", got, err)
	}
	if calls.Load() != 2 {
		t.Fatalf("Fetch calls after Invalidate = %d, want 2", calls.Load())
	}
}

// intent_classify's wire, both ends one task's (R9): the room the guards read is sent, and the
// broker's shadow and reason come back.
func TestBrokerIntentClassify(t *testing.T) {
	f := newFakeBroker(t, "", `{"structuredContent":{"intent":"unknown","text":"","textHash":"sha256:x","confidence":0,`+
		`"expires":"2026-11-12T09:10:00Z","shadow":true,"reason":"private_classifier_unavailable"}}`)
	b := Broker{URL: f.srv.URL, Tokens: staticTokens("tok"), HC: f.srv.Client()}
	res, err := b.IntentClassify(context.Background(), IntentRequest{Team: "T01ABC", User: "U02DEF", Channel: "D01ABC",
		Room: "abcdefgh", Reply: "approve the plan", Phase: "waiting-you"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Intent != "unknown" || !res.Shadow || res.Reason != "private_classifier_unavailable" {
		t.Fatalf("%+v", res)
	}
	want := map[string]any{"team": "T01ABC", "user": "U02DEF", "channel": "D01ABC", "room": "abcdefgh",
		"reply": "approve the plan", "phase": "waiting-you", "collect": false}
	if c := f.calls[0]; c.Params.Name != "intent_classify" || !maps.Equal(c.Params.Arguments, want) {
		t.Fatalf("%+v", c.Params)
	}
}

func TestBrokerGetCommentExtendedFields(t *testing.T) {
	var gotMethod, gotPath, gotAuth string
	var status int
	var answer string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()

	b := Broker{URL: srv.URL, Tokens: staticTokens("tok"), HC: srv.Client()}

	t.Run("decodes extended comment fields", func(t *testing.T) {
		status = http.StatusOK
		answer = `{
			"room":"26zfnuxm",
			"seq":12,
			"author":"alice",
			"via":"web",
			"text":"@bob please check",
			"restricted":false,
			"originChannel":"C03TEAM",
			"originThread":"1729.0001",
			"repository":"Smana/maku",
			"issue":42,
			"roomTitle":"Fix flaky retry",
			"mentions":[
				{"login":"bob","userId":"U02BOB"},
				{"userId":"U03CAROL","stubOnly":true,"delivered":true}
			],
			"dmThreads":[
				{"room":"26zfnuxm","userId":"U02BOB","channel":"D02BOB","thread":"1729.0010","lastSeq":11}
			]
		}`
		got, err := b.GetComment(t.Context(), "26zfnuxm", 12)
		if err != nil {
			t.Fatalf("GetComment: %v", err)
		}
		if gotMethod != http.MethodGet || gotPath != "/api/chat/comments/26zfnuxm/12" || gotAuth != "Bearer tok" {
			t.Fatalf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
		}
		want := Comment{
			Room:          "26zfnuxm",
			Seq:           12,
			Author:        "alice",
			Via:           "web",
			Text:          "@bob please check",
			Restricted:    false,
			OriginChannel: "C03TEAM",
			OriginThread:  "1729.0001",
			Repository:    "Smana/maku",
			Issue:         42,
			RoomTitle:     "Fix flaky retry",
			Mentions: []MentionTarget{
				{Login: "bob", UserID: "U02BOB"},
				{UserID: "U03CAROL", StubOnly: true, Delivered: true},
			},
			DMThreads: []DMThread{
				{Room: "26zfnuxm", UserID: "U02BOB", Channel: "D02BOB", Thread: "1729.0010", LastSeq: 11},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("GetComment = %+v\nwant         %+v", got, want)
		}
	})

	t.Run("backward compatible with minimal payload", func(t *testing.T) {
		status = http.StatusOK
		answer = `{"room":"26zfnuxm","seq":7,"author":"alice","via":"web","text":"hi","restricted":false}`
		got, err := b.GetComment(t.Context(), "26zfnuxm", 7)
		if err != nil {
			t.Fatalf("GetComment: %v", err)
		}
		want := Comment{Room: "26zfnuxm", Seq: 7, Author: "alice", Via: "web", Text: "hi"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("GetComment = %+v, want %+v", got, want)
		}
	})
}

func TestBrokerDMThreads(t *testing.T) {
	type captured struct {
		method string
		path   string
		auth   string
		ct     string
		body   map[string]any
	}
	var mu sync.Mutex
	var last captured
	var respStatus int
	var respBody string
	var failOnce atomic.Bool

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var decoded map[string]any
		_ = json.Unmarshal(raw, &decoded)
		mu.Lock()
		last = captured{
			method: r.Method,
			path:   r.URL.Path,
			auth:   r.Header.Get("Authorization"),
			ct:     r.Header.Get("Content-Type"),
			body:   decoded,
		}
		st, body := respStatus, respBody
		mu.Unlock()
		if failOnce.CompareAndSwap(true, false) {
			http.Error(w, "expired", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(st)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	var tokSeq atomic.Int32
	tokens := &Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
		return &oauth2.Token{
			AccessToken: fmt.Sprintf("tok-%d", tokSeq.Add(1)),
			Expiry:      time.Now().Add(time.Hour),
		}, nil
	}}
	b := Broker{URL: srv.URL, Tokens: tokens, HC: srv.Client()}

	setResp := func(st int, body string) {
		mu.Lock()
		respStatus, respBody = st, body
		mu.Unlock()
	}
	getLast := func() captured {
		mu.Lock()
		defer mu.Unlock()
		return last
	}

	t.Run("PutDMThread sends PUT with full payload and retries 401", func(t *testing.T) {
		setResp(http.StatusOK, `{"result":"ok"}`)
		failOnce.Store(true)
		err := b.PutDMThread(t.Context(), DMThreadPut{
			Room:         "26zfnuxm",
			UserID:       "U02BOB",
			Channel:      "D02BOB",
			Thread:       "1729.0010",
			LastSeq:      12,
			DeliveredSeq: 12,
		})
		if err != nil {
			t.Fatalf("PutDMThread: %v", err)
		}
		got := getLast()
		wantBody := map[string]any{
			"room":         "26zfnuxm",
			"userId":       "U02BOB",
			"channel":      "D02BOB",
			"thread":       "1729.0010",
			"lastSeq":      float64(12),
			"deliveredSeq": float64(12),
		}
		if got.method != http.MethodPut || got.path != "/api/chat/dm-threads" || got.ct != "application/json" ||
			got.auth != "Bearer tok-2" || !reflect.DeepEqual(got.body, wantBody) {
			t.Fatalf("captured = %+v, want body %+v", got, wantBody)
		}
	})

	t.Run("PutDMThread omits zero optional seqs", func(t *testing.T) {
		setResp(http.StatusNoContent, "")
		err := b.PutDMThread(t.Context(), DMThreadPut{
			Room:    "26zfnuxm",
			UserID:  "U02BOB",
			Channel: "D02BOB",
			Thread:  "1729.0010",
		})
		if err != nil {
			t.Fatalf("PutDMThread: %v", err)
		}
		got := getLast()
		wantBody := map[string]any{
			"room":    "26zfnuxm",
			"userId":  "U02BOB",
			"channel": "D02BOB",
			"thread":  "1729.0010",
		}
		if !reflect.DeepEqual(got.body, wantBody) {
			t.Fatalf("body = %+v, want %+v", got.body, wantBody)
		}
	})

	t.Run("PutDMThread maps non-2xx to RouteError", func(t *testing.T) {
		setResp(http.StatusBadRequest, `{"result":"bad_request"}`)
		err := b.PutDMThread(t.Context(), DMThreadPut{Room: "bad"})
		var re *RouteError
		if !errors.As(err, &re) || re.Status != http.StatusBadRequest || re.Code != "bad_request" {
			t.Fatalf("err = %v, want *RouteError 400 bad_request", err)
		}
		setResp(http.StatusInternalServerError, "boom")
		err = b.PutDMThread(t.Context(), DMThreadPut{Room: "26zfnuxm"})
		if err == nil || errors.As(err, &re) {
			t.Fatalf("plain 500 err = %v, want non-RouteError error", err)
		}
	})

	t.Run("RecordMentionDelivery returns alreadyDelivered false and true", func(t *testing.T) {
		for _, already := range []bool{false, true} {
			setResp(http.StatusOK, fmt.Sprintf(`{"alreadyDelivered":%t}`, already))
			gotAlready, err := b.RecordMentionDelivery(t.Context(), "26zfnuxm", 12, "U02BOB")
			if err != nil || gotAlready != already {
				t.Fatalf("already=%t: got (%t, %v)", already, gotAlready, err)
			}
			got := getLast()
			wantBody := map[string]any{
				"room":   "26zfnuxm",
				"seq":    float64(12),
				"userId": "U02BOB",
			}
			if got.method != http.MethodPost || got.path != "/api/chat/dm-threads/delivered" ||
				got.ct != "application/json" || !reflect.DeepEqual(got.body, wantBody) {
				t.Fatalf("captured = %+v, want body %+v", got, wantBody)
			}
		}
	})

	t.Run("RecordMentionDelivery maps non-2xx to RouteError", func(t *testing.T) {
		setResp(http.StatusNotFound, `{"result":"not_found"}`)
		_, err := b.RecordMentionDelivery(t.Context(), "26zfnuxm", 99, "U02BOB")
		var re *RouteError
		if !errors.As(err, &re) || re.Status != http.StatusNotFound || re.Code != "not_found" {
			t.Fatalf("err = %v, want *RouteError 404 not_found", err)
		}
	})

	t.Run("MuteRoom sends POST to mute path", func(t *testing.T) {
		setResp(http.StatusOK, `{"result":"muted"}`)
		if err := b.MuteRoom(t.Context(), "26zfnuxm", "U02BOB"); err != nil {
			t.Fatalf("MuteRoom: %v", err)
		}
		got := getLast()
		wantBody := map[string]any{"userId": "U02BOB"}
		if got.method != http.MethodPost || got.path != "/api/chat/dm-threads/26zfnuxm/mute" ||
			got.ct != "application/json" || !reflect.DeepEqual(got.body, wantBody) {
			t.Fatalf("captured = %+v, want body %+v", got, wantBody)
		}
	})

	t.Run("MuteRoom maps non-2xx to RouteError", func(t *testing.T) {
		setResp(http.StatusForbidden, `{"result":"not_linked"}`)
		err := b.MuteRoom(t.Context(), "26zfnuxm", "U09UNK")
		var re *RouteError
		if !errors.As(err, &re) || re.Status != http.StatusForbidden || re.Code != "not_linked" {
			t.Fatalf("err = %v, want *RouteError 403 not_linked", err)
		}
	})
}
