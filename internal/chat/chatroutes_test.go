// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

// routeServer is a broker's /api/chat/* listener: it records every request's path, bearer and
// decoded body, and answers the status and body the test set.
type routeServer struct {
	mu     sync.Mutex
	paths  []string
	auths  []string
	bodies []map[string]any
	raws   [][]byte
	hdrs   []http.Header
	status int
	answer string
	fail   atomic.Int32 // the next n requests answer a bare 401, as the token check does
	srv    *httptest.Server
}

func newRouteServer(t *testing.T, answer string) *routeServer {
	t.Helper()
	rs := &routeServer{status: http.StatusOK, answer: answer}
	rs.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		rs.mu.Lock()
		rs.paths, rs.auths = append(rs.paths, r.URL.Path+queryOf(r)), append(rs.auths, r.Header.Get("Authorization"))
		rs.bodies, rs.raws, rs.hdrs = append(rs.bodies, m), append(rs.raws, raw), append(rs.hdrs, r.Header.Clone())
		status, answer := rs.status, rs.answer
		rs.mu.Unlock()
		if rs.fail.Load() > 0 {
			rs.fail.Add(-1)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(rs.srv.Close)
	return rs
}

func queryOf(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return ""
	}
	return "?" + r.URL.RawQuery
}

func (rs *routeServer) set(status int, answer string) {
	rs.mu.Lock()
	rs.status, rs.answer = status, answer
	rs.mu.Unlock()
}

func (rs *routeServer) last() (string, map[string]any) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.paths[len(rs.paths)-1], rs.bodies[len(rs.bodies)-1]
}

func (rs *routeServer) count() int {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return len(rs.paths)
}

func (rs *routeServer) broker(t *testing.T) Broker {
	tokens, _ := fileTokens(t, "tok")
	return Broker{URL: rs.srv.URL, Tokens: tokens, HC: rs.srv.Client()}
}

// TestBrokerClient_ForwardsRawProof (R1): every action route takes the broker's ChatActionRequest. An
// Events API click forwards the provider's raw bytes in base64 and its headers verbatim; a Socket
// Mode click sends transport "socket", no proof, and the identity envelope with the same action
// string and the button's value. A filing names its handoff and plan hash, never a room.
func TestBrokerClient_ForwardsRawProof(t *testing.T) {
	rs := newRouteServer(t, `{"result":"stopped"}`)
	b := rs.broker(t)
	ctx := context.Background()
	raw := []byte("payload=%7B%22type%22%3A%22block_actions%22%7D")
	headers := map[string]string{"X-Slack-Signature": "v0=abc", "X-Slack-Request-Timestamp": "1764417600",
		"Content-Type": "application/x-www-form-urlencoded"}
	value := `{"room":"26zfnuxm","by":"U02DEF"}`

	routes := []struct {
		name   string
		path   string
		call   func(ActionRequest) (ActionResult, error)
		req    ActionRequest
		target map[string]any // the target keys the body carries beside the envelope
	}{
		{name: "decide", path: "/api/chat/decisions", call: func(r ActionRequest) (ActionResult, error) { return b.Decide(ctx, r) },
			req:    ActionRequest{Room: "26zfnuxm", Approval: "01M4A1B2C3D4E5F6G7H8J9K0MN", Branch: "agent/26zfnuxm", Action: ActionDecideApprove},
			target: map[string]any{"room": "26zfnuxm", "approval": "01M4A1B2C3D4E5F6G7H8J9K0MN", "branch": "agent/26zfnuxm"}},
		{name: "stop", path: "/api/chat/stops", call: func(r ActionRequest) (ActionResult, error) { return b.Stop(ctx, r) },
			req: ActionRequest{Room: "26zfnuxm", Action: ActionConfirmStop}, target: map[string]any{"room": "26zfnuxm"}},
		{name: "retry deeper", path: "/api/chat/retries", call: func(r ActionRequest) (ActionResult, error) { return b.Retry(ctx, r) },
			req: ActionRequest{Room: "26zfnuxm", Action: ActionConfirmRetryDeeper}, target: map[string]any{"room": "26zfnuxm"}},
		{name: "answer", path: "/api/chat/answers", call: func(r ActionRequest) (ActionResult, error) { return b.Answer(ctx, r) },
			req:    ActionRequest{Room: "26zfnuxm", Action: ActionConfirmAnswer, Text: "use v2"},
			target: map[string]any{"room": "26zfnuxm", "text": "use v2"}},
		{name: "file a task", path: "/api/chat/tasks", call: func(r ActionRequest) (ActionResult, error) { return b.FileTask(ctx, r) },
			req:    ActionRequest{Handoff: testHandoffID, PlanHash: "sha256:00", Action: ActionConfirmTask},
			target: map[string]any{"handoff": testHandoffID, "planHash": "sha256:00"}},
	}
	for _, r := range routes {
		t.Run(r.name+" over events", func(t *testing.T) {
			req := r.req
			req.Provider, req.Transport = "slack", TransportEvents
			req.Proof = &RawProof{Headers: headers, Body: raw}
			if _, err := r.call(req); err != nil {
				t.Fatal(err)
			}
			path, body := rs.last()
			want := map[string]any{"provider": "slack", "transport": "events", "action": req.Action,
				"proof": map[string]any{"headers": map[string]any{"X-Slack-Signature": "v0=abc", "X-Slack-Request-Timestamp": "1764417600",
					"Content-Type": "application/x-www-form-urlencoded"}, "rawBodyBase64": base64.StdEncoding.EncodeToString(raw)}}
			maps.Copy(want, r.target)
			if path != r.path || !reflect.DeepEqual(body, want) {
				t.Fatalf("sent %s %v\nwant %s %v", path, body, r.path, want)
			}
		})
		t.Run(r.name+" over socket", func(t *testing.T) {
			req := r.req
			req.Provider, req.Transport = "slack", TransportSocket
			req.Workspace, req.User, req.Channel, req.Thread, req.Value = "T01ABC", "U02DEF", "D0123ABC", "1729.0001", value
			if _, err := r.call(req); err != nil {
				t.Fatal(err)
			}
			path, body := rs.last()
			want := map[string]any{"provider": "slack", "transport": "socket", "action": req.Action, "workspace": "T01ABC",
				"user": "U02DEF", "channel": "D0123ABC", "thread": "1729.0001", "value": value}
			maps.Copy(want, r.target)
			if path != r.path || !reflect.DeepEqual(body, want) {
				t.Fatalf("sent %s %v\nwant %s %v", path, body, r.path, want)
			}
			if _, ok := body["proof"]; ok {
				t.Fatal("a socket request carried a proof")
			}
			if _, ok := body["room"]; ok && r.name == "file a task" {
				t.Fatal("a filing named a room")
			}
		})
	}
}

// Every closed code is read back as is, whatever its status: the routes answer 400, 403, 409, 429
// and 503 with {"result": code}, and the adapter's line comes from the code. A filed task carries its
// room and page. A bare 401 is the token and is retried once; a 401 with a code is the proof's
// refusal and is never retried (a replayed click would be spent twice).
func TestBrokerClient_ActionResults(t *testing.T) {
	rs := newRouteServer(t, "")
	b := rs.broker(t)
	ctx := context.Background()
	req := ActionRequest{Provider: "slack", Transport: TransportSocket, Room: "26zfnuxm", Action: ActionConfirmStop,
		Workspace: "T01ABC", User: "U02DEF"}

	for _, c := range []struct {
		status int
		code   string
	}{{200, "stopped"}, {200, "not_linked"}, {400, "bad_request"}, {403, "target_mismatch"}, {409, "confirm_expired"},
		{429, "rate_limited"}, {503, "unavailable"}, {401, "invalid_signature"}} {
		rs.set(c.status, `{"result":"`+c.code+`"}`)
		n := rs.count()
		res, err := b.Stop(ctx, req)
		if err != nil || res.Result != c.code || res.Status != c.status {
			t.Fatalf("%d %s: %+v %v", c.status, c.code, res, err)
		}
		if rs.count() != n+1 {
			t.Fatalf("%s was sent %d times", c.code, rs.count()-n)
		}
	}

	rs.set(200, `{"result":"filed","task":"t-26zfnuxm","room":"26zfnuxm","issue":42,"url":"https://rooms.example/r/26zfnuxm","duplicate":true,`+
		`"issues":[{"room":"26zfnuxm","issue":42,"repository":"Smana/ai-native-ref"},{"room":"bbbbbbbb","issue":43}]}`)
	res, err := b.FileTask(ctx, ActionRequest{Provider: "slack", Transport: TransportSocket, Handoff: testHandoffID, PlanHash: "sha256:00",
		Action: ActionConfirmTask})
	want := ActionResult{Result: "filed", Status: 200, Task: "t-26zfnuxm", Room: "26zfnuxm", Issue: 42,
		URL: "https://rooms.example/r/26zfnuxm", Duplicate: true,
		Issues: []FiledIssue{{Room: "26zfnuxm", Issue: 42}, {Room: "bbbbbbbb", Issue: 43}}}
	if err != nil || !reflect.DeepEqual(res, want) {
		t.Fatalf("filed: %+v %v", res, err)
	}

	rs.set(200, `{"result":"stopped"}`)
	rs.fail.Store(1)
	n := rs.count()
	if res, err := b.Stop(ctx, req); err != nil || res.Result != "stopped" || rs.count() != n+2 {
		t.Fatalf("a token 401 was not retried once: %+v %v after %d", res, err, rs.count()-n)
	}
	rs.fail.Store(2)
	if _, err := b.Stop(ctx, req); err == nil {
		t.Fatal("two token 401s were read as a result")
	}
	for _, body := range []string{`{}`, `{"result":""}`, `not json`} {
		rs.set(200, body)
		if _, err := b.Stop(ctx, req); err == nil {
			t.Fatalf("%s was read as a result", body)
		}
	}
	rs.set(403, "Forbidden\n")
	if _, err := b.Stop(ctx, req); err == nil {
		t.Fatal("a plain 403 (not the provider's principal) was read as a result")
	}
}

// Verify forwards a non-action event verbatim: its raw bytes as the body, its signature headers as
// headers, the App's bearer beside them.
func TestBrokerClient_Verify(t *testing.T) {
	rs := newRouteServer(t, `{"ok":true,"workspace":"T01ABC"}`)
	b := rs.broker(t)
	raw := []byte(`{"type":"event_callback","team_id":"T01ABC","event":{"type":"app_mention"}}`)
	proof := RawProof{Headers: map[string]string{"X-Slack-Signature": "v0=abc", "X-Slack-Request-Timestamp": "1764417600"}, Body: raw}

	ws, err := b.Verify(context.Background(), proof)
	if err != nil || ws != "T01ABC" {
		t.Fatalf("%q %v", ws, err)
	}
	rs.mu.Lock()
	got, hdr, path, auth := rs.raws[0], rs.hdrs[0], rs.paths[0], rs.auths[0]
	rs.mu.Unlock()
	if path != "/api/chat/verify" || string(got) != string(raw) || auth != "Bearer tok" ||
		hdr.Get("X-Slack-Signature") != "v0=abc" || hdr.Get("X-Slack-Request-Timestamp") != "1764417600" {
		t.Fatalf("sent %s %q %v %s", path, got, hdr, auth)
	}

	// A refused signature is ErrUnverified, never retried as a token: Slack resends the event itself.
	rs.set(http.StatusUnauthorized, `{"ok":false}`)
	n := rs.count()
	if _, err := b.Verify(context.Background(), proof); !errors.Is(err, ErrUnverified) || rs.count() != n+1 {
		t.Fatalf("invalid signature: %v after %d", err, rs.count()-n)
	}
	rs.set(http.StatusForbidden, `{"ok":false}`)
	if _, err := b.Verify(context.Background(), proof); !errors.Is(err, ErrUnverified) {
		t.Fatalf("refused: %v", err)
	}
	rs.set(http.StatusForbidden, "Forbidden\n")
	if _, err := b.Verify(context.Background(), proof); !errors.Is(err, ErrUnverified) {
		t.Fatalf("a plain 403 is permanent: %v", err)
	}
	rs.set(http.StatusServiceUnavailable, `{"ok":false}`)
	if _, err := b.Verify(context.Background(), proof); err == nil || errors.Is(err, ErrUnverified) {
		t.Fatalf("an unavailable broker is transport, not a refusal: %v", err)
	}
	rs.set(http.StatusOK, `{"ok":false}`)
	if _, err := b.Verify(context.Background(), proof); !errors.Is(err, ErrUnverified) {
		t.Fatalf("ok false: %v", err)
	}
}

// Repos reads /api/chat/repos for one chat user: linked, and each repository with its gate's verdict.
func TestBrokerClient_Repos(t *testing.T) {
	rs := newRouteServer(t, `{"linked":true,"login":"dana","repositories":[{"repository":"Smana/x","private":false,"eligible":true,`+
		`"allowChatPrivate":false,"defaultWorkflow":"standard","maxCostUSD":2,"dailyUSD":20},`+
		`{"repository":"Smana/secret","private":true,"eligible":false,"reason":"chat_private_repos_disabled","allowChatPrivate":false}]}`)
	b := rs.broker(t)
	got, err := b.Repos(context.Background(), "U02DEF")
	want := Repos{Linked: true, Login: "dana", Repositories: []Repo{
		{Repository: "Smana/x", Eligible: true, DefaultWorkflow: "standard", MaxCostUSD: 2, DailyUSD: 20},
		{Repository: "Smana/secret", Private: true, Reason: "chat_private_repos_disabled"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	if path, _ := rs.last(); path != "/api/chat/repos?user=U02DEF" {
		t.Fatalf("path %s", path)
	}
	rs.set(http.StatusBadRequest, `{"result":"bad_request"}`)
	var re *RouteError
	if _, err := b.Repos(context.Background(), "nope"); !errors.As(err, &re) || re.Code != "bad_request" || re.Status != 400 {
		t.Fatalf("refusal: %v", err)
	}
}

func TestBrokerClient_Project(t *testing.T) {
	rs := newRouteServer(t, `{"schema":"project/v1","id":"pppppppp","title":"Auth rollout","url":"https://rooms.example/projects/pppppppp","repository":"Smana/x","issue":10,"state":"open","progress":{"done":2,"total":5},"groups":[]}`)
	b := rs.broker(t)
	got, err := b.Project(context.Background(), "pppppppp")
	if err != nil {
		t.Fatalf("Project: %v", err)
	}
	if got.ID != "pppppppp" || got.Title != "Auth rollout" || got.Progress.Done != 2 || got.Progress.Total != 5 || got.Private {
		t.Fatalf("got = %+v", got)
	}
	if path, _ := rs.last(); path != "/api/chat/projects/pppppppp" {
		t.Fatalf("path = %q", path)
	}
	rs.set(http.StatusOK, `{"schema":"project/v1","id":"pppppppp","state":"open","restricted":3,"groups":[],"private":true}`)
	got, err = b.Project(context.Background(), "pppppppp")
	if err != nil || !got.Private || got.Restricted != 3 {
		t.Fatalf("private project = %+v, err=%v", got, err)
	}
	rs.set(http.StatusNotFound, `{"result":"not_found"}`)
	var re *RouteError
	if _, err := b.Project(context.Background(), "zzzzzzzz"); !errors.As(err, &re) || re.Status != 404 || re.Code != "not_found" {
		t.Fatalf("not found = %v", err)
	}

	rs.set(http.StatusOK, `{"schema":"project/v1","id":"pppppppp","title":"Auth rollout","repository":"Smana/x","issue":10,"state":"open","groups":[]}`)
	got, err = b.LookupProject(context.Background(), "smana/x#10", "U02DEF", []string{"Smana/x"})
	if err != nil || got.ID != "pppppppp" {
		t.Fatalf("LookupProject = %+v, err=%v", got, err)
	}
	if path, _ := rs.last(); path != "/api/chat/projects?repo=Smana%2Fx&selector=smana%2Fx%2310&user=U02DEF" {
		t.Fatalf("LookupProject path = %q", path)
	}
	rs.set(http.StatusForbidden, `{"result":"not_linked"}`)
	if _, err := b.LookupProject(context.Background(), "pppppppp", "U99", nil); !errors.As(err, &re) || re.Status != 403 || re.Code != "not_linked" {
		t.Fatalf("not_linked = %v", err)
	}
}

func TestBrokerClient_Comments(t *testing.T) {
	rs := newRouteServer(t, `{"room":"26zfnuxm","seq":7,"author":"alice","via":"web","text":"looks good","restricted":false}`)
	b := rs.broker(t)
	ctx := context.Background()

	got, err := b.GetComment(ctx, "26zfnuxm", 7)
	if err != nil {
		t.Fatalf("GetComment: %v", err)
	}
	want := Comment{Room: "26zfnuxm", Seq: 7, Author: "alice", Via: "web", Text: "looks good"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("GetComment = %+v, want %+v", got, want)
	}
	if path, _ := rs.last(); path != "/api/chat/comments/26zfnuxm/7" {
		t.Fatalf("GetComment path = %q", path)
	}

	rs.set(http.StatusOK, `{"room":"26zfnuxm","seq":7,"restricted":true}`)
	got, err = b.GetComment(ctx, "26zfnuxm", 7)
	if err != nil || !got.Restricted || got.Text != "" || got.Author != "" {
		t.Fatalf("restricted GetComment = %+v, err=%v", got, err)
	}

	rs.set(http.StatusNotFound, `{"result":"not_found"}`)
	var re *RouteError
	if _, err := b.GetComment(ctx, "26zfnuxm", 99); !errors.As(err, &re) || re.Status != 404 || re.Code != "not_found" {
		t.Fatalf("404 GetComment = %v", err)
	}

	rs.set(http.StatusOK, `{"result":"recorded","seq":11}`)
	res, err := b.PostComment(ctx, CommentRequest{
		Room:      "26zfnuxm",
		Channel:   "C03",
		Thread:    "1729.0001",
		MessageTS: "1729.0005",
		User:      "U02DEF",
		Text:      "bump timeout to 30s",
	})
	if err != nil || res.Result != "recorded" || res.Seq != 11 || res.Status != http.StatusOK {
		t.Fatalf("PostComment = %+v, err=%v", res, err)
	}
	path, body := rs.last()
	wantBody := map[string]any{
		"room":      "26zfnuxm",
		"channel":   "C03",
		"thread":    "1729.0001",
		"messageTS": "1729.0005",
		"user":      "U02DEF",
		"text":      "bump timeout to 30s",
	}
	if path != "/api/chat/comments" || !reflect.DeepEqual(body, wantBody) {
		t.Fatalf("PostComment sent %s %v, want %v", path, body, wantBody)
	}

	rs.set(http.StatusOK, `{"result":"not_linked"}`)
	res, err = b.PostComment(ctx, CommentRequest{Room: "26zfnuxm", Channel: "C03", Thread: "1729.0001", MessageTS: "1729.0006", User: "U09XYZ", Text: "hi"})
	if err != nil || res.Result != "not_linked" {
		t.Fatalf("not_linked = %+v, err=%v", res, err)
	}
}

func TestBrokerClient_ProjectCards(t *testing.T) {
	rs := newRouteServer(t, `{"cards":[{"project":"pppppppp","channel":"C03","message":"1729.1000"}]}`)
	b := rs.broker(t)
	ctx := context.Background()

	got, found, err := b.GetProjectCard(ctx, "pppppppp", "C03")
	if err != nil || !found || got.Project != "pppppppp" || got.Channel != "C03" || got.Message != "1729.1000" {
		t.Fatalf("GetProjectCard = %+v, found=%v, err=%v", got, found, err)
	}
	if path, _ := rs.last(); path != "/api/chat/project-cards?channel=C03&project=pppppppp" {
		t.Fatalf("GetProjectCard path = %q", path)
	}

	rs.set(http.StatusOK, `{"cards":[]}`)
	if _, found, err := b.GetProjectCard(ctx, "pppppppp", "C03"); err != nil || found {
		t.Fatalf("empty GetProjectCard = found=%v err=%v", found, err)
	}

	rs.set(http.StatusOK, `{"result":"ok"}`)
	if err := b.PutProjectCard(ctx, "pppppppp", "C03", "1729.1001"); err != nil {
		t.Fatalf("PutProjectCard: %v", err)
	}
	path, body := rs.last()
	wantBody := map[string]any{"project": "pppppppp", "channel": "C03", "message": "1729.1001"}
	if path != "/api/chat/project-cards" || !reflect.DeepEqual(body, wantBody) {
		t.Fatalf("PutProjectCard sent %s %v, want %v", path, body, wantBody)
	}
}
