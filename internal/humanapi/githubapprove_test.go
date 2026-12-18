// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

const (
	approveHeadA = "3f9c1e2a4b5d6e7f8091a2b3c4d5e6f708192a3b"
	approveHeadB = "9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b"
)

type postedReview struct {
	Repo, CommitID, Body string
	PR                   int
}

type fakeApproveGitHub struct {
	mu         sync.Mutex
	challenges map[string]string
	users      map[string]int64
	revoked    []string
	reviews    []postedReview
	reviewErr  error
	exchanges  int
}

func newFakeApproveGitHub() *fakeApproveGitHub {
	return &fakeApproveGitHub{challenges: map[string]string{}, users: map[string]int64{}}
}

func (f *fakeApproveGitHub) AuthorizeURL(clientID, redirect, state, challenge string) string {
	return "https://github.example.test/login/oauth/authorize?" + url.Values{
		"client_id": {clientID}, "redirect_uri": {redirect}, "state": {state},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}.Encode()
}

func (f *fakeApproveGitHub) authorize(challenge string, id int64) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	code := "ghacode-" + challenge[:8]
	f.challenges[code], f.users[code] = challenge, id
	return code
}

func (f *fakeApproveGitHub) ExchangeCode(_ context.Context, clientID, secret, code, verifier, redirect string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exchanges++
	if clientID != "Iv1.approve" || secret != "asecret" || redirect != linkOrigin+GitHubApproveCallbackPath {
		return "", errors.New("github oauth: the code exchange was refused: bad_verification_code")
	}
	if ch, ok := f.challenges[code]; !ok || ch != pkceChallenge(verifier) {
		return "", errors.New("github oauth: the code exchange was refused: bad_verification_code")
	}
	return "gho_approve_" + code, nil
}

func (f *fakeApproveGitHub) User(_ context.Context, token string) (int64, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.users[strings.TrimPrefix(token, "gho_approve_")]
	return id, "maintainer", nil
}

func (f *fakeApproveGitHub) RevokeUserToken(_ context.Context, _, _, token string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked = append(f.revoked, token)
	return nil
}

func (f *fakeApproveGitHub) CreatePullReview(_ context.Context, _ string, repository string, pr int, commitID, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reviewErr != nil {
		return f.reviewErr
	}
	f.reviews = append(f.reviews, postedReview{Repo: repository, PR: pr, CommitID: commitID, Body: body})
	return nil
}

func seedApproveFacts(e env, phase, head string, runEnded bool) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	run := &envelope.RunFact{ID: "run-1", Role: "reviewer", StartedAt: now.Add(-time.Minute)}
	if runEnded {
		run.EndedAt = now
	}
	facts := envelope.TaskFacts{
		Phase:           phase,
		MergeByApproval: true,
		Run:             run,
		PR: &envelope.PRFact{
			Number:     42,
			URL:        "https://github.com/Smana/maku/pull/42",
			Head:       head,
			Approvable: runEnded && head != "" && (phase == "AwaitingHuman" || phase == "AwaitingCI"),
		},
	}
	e.log.mu.Lock()
	defer e.log.mu.Unlock()
	seq := int64(len(e.log.evs) + 1)
	e.log.evs = append(e.log.evs, envelope.Event{
		V: 1, Seq: seq, RoomID: roomID, Type: envelope.StateChanged, TS: now,
		Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"},
		Payload: envelope.TaskStatePayload(facts),
	})
}

func githubApproveOn(m *memGitHub, gh *fakeApproveGitHub, logs *bytes.Buffer, now *time.Time) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.PublicURL = linkOrigin
		s.GitHubApprove = &GitHubApprover{
			Links:        m,
			OAuth:        gh,
			WebOrigin:    "https://github.example.test",
			ClientID:     func() (string, error) { return "Iv1.approve", nil },
			ClientSecret: func() (string, error) { return "asecret", nil },
		}
		s.Logger = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		s.Now = func() time.Time { return *now }
	}
}

func approveJSONPost(t *testing.T, e env, user string, body map[string]string) (int, string, http.Header) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, e.ts.URL+GitHubApproveStartPath, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = header(user, "Origin", linkOrigin, "Content-Type", "application/json", "Accept", "application/json")
	c := *e.ts.Client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var b bytes.Buffer
	_, _ = b.ReadFrom(resp.Body)
	return resp.StatusCode, b.String(), resp.Header
}

func cookieValue(hdr http.Header, name string) string {
	for _, sc := range hdr.Values("Set-Cookie") {
		if strings.HasPrefix(sc, name+"=") {
			rest := strings.TrimPrefix(sc, name+"=")
			val, _, _ := strings.Cut(rest, ";")
			return val
		}
	}
	return ""
}

func TestGitHubApproveOffByDefault(t *testing.T) {
	e := setup(t)
	code, _, _ := ghReq(t, e, http.MethodPost, GitHubApproveStartPath, header("dev"), nil)
	if code != http.StatusNotFound {
		t.Fatalf("start off: got %d, want 404", code)
	}
	code, _, _ = ghReq(t, e, http.MethodGet, GitHubApproveCallbackPath, http.Header{}, nil)
	if code != http.StatusNotFound {
		t.Fatalf("callback off: got %d, want 404", code)
	}
	code, body, _ := ghReq(t, e, http.MethodGet, "/api/roomctl", header("dev"), nil)
	if code != http.StatusOK || strings.Contains(body, `"githubApprove":true`) {
		t.Fatalf("setup off: %d %s", code, body)
	}
}

func TestGitHubApproveHappyPathAndRoomctl(t *testing.T) {
	m := newMemGitHub()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	m.links["dev"] = store.GitHubLink{Sub: "dev", GitHubID: 4242, Login: "dev", LinkedAt: now, LastSeenAt: now}
	gh := newFakeApproveGitHub()
	var logs bytes.Buffer
	e := setup(t, githubApproveOn(m, gh, &logs, &now))
	seedApproveFacts(e, "AwaitingHuman", approveHeadA, true)

	// GET /api/roomctl advertises githubApprove: true; /.well-known/maku does not.
	code, body, _ := ghReq(t, e, http.MethodGet, "/api/roomctl", header("dev"), nil)
	if code != http.StatusOK || !strings.Contains(body, `"githubApprove":true`) {
		t.Fatalf("setup on: %d %s", code, body)
	}
	code, body, _ = ghReq(t, e, http.MethodGet, "/.well-known/maku", http.Header{}, nil)
	if code != http.StatusOK || strings.Contains(body, `"githubApprove":true`) {
		t.Fatalf("well-known must omit githubApprove: %d %s", code, body)
	}

	// JSON POST /approve/github/start -> 200 {authorizeURL} + signed cookie.
	code, body, hdr := approveJSONPost(t, e, "dev", map[string]string{"room": roomID, "head": approveHeadA})
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, body)
	}
	var startResp struct {
		AuthorizeURL string `json:"authorizeURL"`
	}
	if err := json.Unmarshal([]byte(body), &startResp); err != nil || startResp.AuthorizeURL == "" {
		t.Fatalf("start body: %s (%v)", body, err)
	}
	ck := cookieValue(hdr, githubApproveCookie)
	if ck == "" {
		t.Fatal("start set no state cookie")
	}
	authURL, err := url.Parse(startResp.AuthorizeURL)
	if err != nil {
		t.Fatal(err)
	}
	st := authURL.Query().Get("state")
	ch := authURL.Query().Get("code_challenge")
	ghCode := gh.authorize(ch, 4242)

	// Unauthenticated callback -> exchanges, verifies link id, posts review, revokes token, redirects to room.
	cbH := http.Header{"Cookie": {githubApproveCookie + "=" + ck}}
	code, body, hdr = ghReq(t, e, http.MethodGet, GitHubApproveCallbackPath+"?state="+st+"&code="+ghCode, cbH, nil)
	if code != http.StatusSeeOther {
		t.Fatalf("callback: %d %s", code, body)
	}
	if loc := hdr.Get("Location"); loc != "/r/"+roomID+"?approve=posted&head="+approveHeadA[:7] {
		t.Fatalf("redirect = %q", loc)
	}
	if len(gh.reviews) != 1 || gh.reviews[0].Repo != "Smana/maku" || gh.reviews[0].PR != 42 ||
		gh.reviews[0].CommitID != approveHeadA || gh.reviews[0].Body != "Approved from maku room "+roomID {
		t.Fatalf("reviews = %+v", gh.reviews)
	}
	if len(gh.revoked) != 1 || !strings.HasPrefix(gh.revoked[0], "gho_approve_") {
		t.Fatalf("revoked = %v", gh.revoked)
	}
	if strings.Contains(logs.String(), "gho_approve_") {
		t.Fatalf("token leaked into logs: %s", logs.String())
	}
	got := scrape(t, e)
	if !regexp.MustCompile(`rooms_approve_flows_total\{[^}]*outcome="posted"[^}]*surface="web"[^}]*\} 1`).MatchString(got) &&
		!regexp.MustCompile(`rooms_approve_flows_total\{[^}]*surface="web"[^}]*outcome="posted"[^}]*\} 1`).MatchString(got) {
		t.Fatalf("missing posted metric in:\n%s", got)
	}
}

func TestGitHubApproveStartRefusals(t *testing.T) {
	m := newMemGitHub()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	m.links["dev"] = store.GitHubLink{Sub: "dev", GitHubID: 4242, Login: "dev", LinkedAt: now, LastSeenAt: now}
	gh := newFakeApproveGitHub()
	var logs bytes.Buffer
	e := setup(t, mcpDirectOn, githubApproveOn(m, gh, &logs, &now))
	seedApproveFacts(e, "AwaitingHuman", approveHeadA, true)

	// MCP bearer refused by noMCPApproval.
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.ts.URL+GitHubApproveStartPath, strings.NewReader(`{"room":"`+roomID+`","head":"`+approveHeadA+`"}`))
	req.Header = viaMCP("dev", "Origin", linkOrigin, "Content-Type", "application/json", "Accept", "application/json")
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("mcp bearer: got %d, want 403", resp.StatusCode)
	}

	// Cross-origin refused.
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodPost, e.ts.URL+GitHubApproveStartPath, strings.NewReader(`{"room":"`+roomID+`","head":"`+approveHeadA+`"}`))
	req.Header = header("dev", "Origin", "https://evil.example.test", "Content-Type", "application/json", "Accept", "application/json")
	resp, err = e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin: got %d, want 403", resp.StatusCode)
	}

	// Head moved refused with "a new commit arrived: read it".
	code, body, _ := approveJSONPost(t, e, "dev", map[string]string{"room": roomID, "head": approveHeadB})
	if code != http.StatusConflict || !strings.Contains(body, "a new commit arrived: read it") {
		t.Fatalf("head moved: %d %s", code, body)
	}

	// Run in progress refused.
	seedApproveFacts(e, "AwaitingHuman", approveHeadA, false)
	code, body, _ = approveJSONPost(t, e, "dev", map[string]string{"room": roomID, "head": approveHeadA})
	if code != http.StatusConflict || !strings.Contains(body, "run_in_progress") {
		t.Fatalf("run in progress: %d %s", code, body)
	}
}

func TestGitHubApproveCallbackRevokesOnEveryPath(t *testing.T) {
	cases := []struct {
		name        string
		ghID        int64
		moveHead    bool
		reviewErr   error
		wantOutcome string
	}{
		{"login mismatch", 9999, false, nil, approveOutcomeLoginMismatch},
		{"head moved", 4242, true, nil, approveOutcomeHeadMoved},
		{"github error", 4242, false, errors.New("github oauth: POST pull review: HTTP 422"), approveOutcomeGitHubError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMemGitHub()
			now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
			m.links["dev"] = store.GitHubLink{Sub: "dev", GitHubID: 4242, Login: "dev", LinkedAt: now, LastSeenAt: now}
			gh := newFakeApproveGitHub()
			gh.reviewErr = tc.reviewErr
			var logs bytes.Buffer
			e := setup(t, githubApproveOn(m, gh, &logs, &now))
			seedApproveFacts(e, "AwaitingHuman", approveHeadA, true)

			// Form POST -> 303 See Other.
			code, _, hdr := ghPost(t, e, GitHubApproveStartPath, "dev", "", url.Values{"room": {roomID}, "head": {approveHeadA}})
			if code != http.StatusSeeOther {
				t.Fatalf("form start: got %d, want 303", code)
			}
			ck := cookieValue(hdr, githubApproveCookie)
			authURL, _ := url.Parse(hdr.Get("Location"))
			st := authURL.Query().Get("state")
			ghCode := gh.authorize(authURL.Query().Get("code_challenge"), tc.ghID)

			if tc.moveHead {
				seedApproveFacts(e, "AwaitingHuman", approveHeadB, true)
			}

			cbH := http.Header{"Cookie": {githubApproveCookie + "=" + ck}}
			code, _, hdr = ghReq(t, e, http.MethodGet, GitHubApproveCallbackPath+"?state="+st+"&code="+ghCode, cbH, nil)
			if code != http.StatusSeeOther {
				t.Fatalf("callback: got %d, want 303", code)
			}
			if loc := hdr.Get("Location"); loc != "/r/"+roomID+"?approve="+tc.wantOutcome {
				t.Fatalf("redirect = %q, want outcome %q", loc, tc.wantOutcome)
			}
			if len(gh.reviews) != 0 {
				t.Fatalf("unexpected review posted: %+v", gh.reviews)
			}
			if len(gh.revoked) != 1 {
				t.Fatalf("token must be revoked on %s, got %v", tc.name, gh.revoked)
			}
			if strings.Contains(logs.String(), "gho_approve_") {
				t.Fatalf("token leaked into logs: %s", logs.String())
			}
		})
	}
}
