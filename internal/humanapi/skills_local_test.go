// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/skills"
)

// tokenCatalogue is memSkillCatalogue that records the token each read was made with.
type tokenCatalogue struct {
	memSkillCatalogue
	mu     *sync.Mutex
	tokens *[]string
}

func (c tokenCatalogue) seen(tok string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	*c.tokens = append(*c.tokens, tok)
}

func (c tokenCatalogue) Skills(ctx context.Context, tok, repo string) (skills.Listing, error) {
	c.seen(tok)
	return c.memSkillCatalogue.Skills(ctx, tok, repo)
}

func (c tokenCatalogue) Skill(ctx context.Context, tok, repo, name string) (skills.ListedSkill, error) {
	c.seen(tok)
	return c.memSkillCatalogue.Skill(ctx, tok, repo, name)
}

// recordTokens swaps e's catalogue for one that records tokens and answers err when set.
func recordTokens(e env, err error) *[]string {
	tokens := &[]string{}
	inner := e.srv.SkillCatalogue.(memSkillCatalogue)
	inner.err = err
	e.srv.SkillCatalogue = tokenCatalogue{memSkillCatalogue: inner, mu: &sync.Mutex{}, tokens: tokens}
	return tokens
}

func tokenFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

var skillReadPaths = []string{"/api/skills?repo=Smana/maku", "/api/skills/Smana/maku/chart-check"}

// D33: under human.mode local the one local human carries no token, so the broker reads the
// catalogue with its own system token, the file forge_read posts with; a signed-in human keeps
// their own token, local mode or not.
func TestSkillsLocalModeReadsWithTheBrokerToken(t *testing.T) {
	for name, tc := range map[string]struct {
		local bool
		who   http.Header
		want  string
	}{
		"the local human, the broker's token": {true, as("local", true), "sys-token"},
		"an OIDC human, their own token":      {false, withToken(as("bob", false), "human-token"), "human-token"},
		"a token-bearing human in local mode": {true, withToken(as("bob", false), "human-token"), "human-token"},
	} {
		t.Run(name, func(t *testing.T) {
			e := skillsSetup(t, &memSkillStore{})
			if tc.local {
				e.srv.LocalSkills = &LocalSkillReads{TokenFile: tokenFile(t, "sys-token\n")}
			}
			tokens := recordTokens(e, nil)
			for _, path := range skillReadPaths {
				if code, body := get(t, e, path, tc.who); code != http.StatusOK {
					t.Fatalf("%s = %d %s", path, code, body)
				}
			}
			if len(*tokens) != 2 || (*tokens)[0] != tc.want || (*tokens)[1] != tc.want {
				t.Fatalf("tokens = %q, want %q twice", *tokens, tc.want)
			}
		})
	}
}

// D33: local mode with no factory token configured, or a factory that does not admit the broker,
// answers one sentence naming what to configure; an unreadable token is a retryable 503.
func TestSkillsLocalModeRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		file    func(t *testing.T) string
		factory error
		code    int
		reason  string
		calls   int
		name401 bool
	}{
		"no factory token configured": {func(*testing.T) string { return "" }, nil, http.StatusServiceUnavailable, "skills_unconfigured", 0, false},
		"the token file is missing":   {func(t *testing.T) string { return filepath.Join(t.TempDir(), "none") }, nil, http.StatusServiceUnavailable, "skills_unavailable", 0, false},
		"the token file is empty":     {func(t *testing.T) string { return tokenFile(t, " \n") }, nil, http.StatusServiceUnavailable, "skills_unavailable", 0, false},
		"the factory cannot vouch for the token": {func(t *testing.T) string { return tokenFile(t, "sys-token") },
			runrequest.ErrRefused{Status: http.StatusUnauthorized, Reason: "unauthenticated"}, http.StatusServiceUnavailable, "skills_unavailable", 2, true},
		"the factory does not map the broker": {func(t *testing.T) string { return tokenFile(t, "sys-token") },
			runrequest.ErrRefused{Status: http.StatusForbidden, Reason: "not_permitted"}, http.StatusServiceUnavailable, "skills_unconfigured", 2, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := skillsSetup(t, &memSkillStore{})
			e.srv.LocalSkills = &LocalSkillReads{TokenFile: tc.file(t)}
			tokens := recordTokens(e, tc.factory)
			for _, path := range skillReadPaths {
				code, body := get(t, e, path, as("local", true))
				var out lessonError
				if code != tc.code || json.Unmarshal([]byte(body), &out) != nil || out.Code != tc.reason || !strings.HasSuffix(out.Message, ".") {
					t.Fatalf("%s = %d %s, want %d %s with a sentence", path, code, body, tc.code, tc.reason)
				}
				if tc.name401 && !strings.Contains(out.Message, "api.systemIssuerMode") {
					t.Fatalf("%s: %q does not name the factory's setting", path, out.Message)
				}
				if tc.reason == "skills_unconfigured" && (!strings.Contains(out.Message, "forgeRead") || !strings.Contains(out.Message, "systemPrincipals")) {
					t.Fatalf("%s: %q does not say what to configure", path, out.Message)
				}
			}
			if len(*tokens) != tc.calls {
				t.Fatalf("factory reads = %d, want %d", len(*tokens), tc.calls)
			}
		})
	}
}

func withToken(h http.Header, tok string) http.Header {
	h.Set("X-Test-Token", tok)
	return h
}

// D33: only the unsponsored local human reads with the broker's token; a sponsored principal, or a
// non-human one, that happens to carry the local ID gets none.
func TestSkillTokenIsTheBrokersOnlyForTheLocalHuman(t *testing.T) {
	s := &Server{LocalSkills: &LocalSkillReads{TokenFile: tokenFile(t, "sys-token\n")}}
	for name, tc := range map[string]struct {
		p          authn.Principal
		want       string
		wantSystem bool
	}{
		"the local human":        {authn.Principal{Kind: envelope.ActorHuman, ID: authn.LocalPrincipal}, "sys-token", true},
		"a sponsored look-alike": {authn.Principal{Kind: envelope.ActorHuman, ID: authn.LocalPrincipal, Sponsored: true}, "", false},
		"a system look-alike":    {authn.Principal{Kind: envelope.ActorSystem, ID: authn.LocalPrincipal}, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			tok, system, ok := s.skillToken(httptest.NewRecorder(), tc.p)
			if !ok || tok != tc.want || system != tc.wantSystem {
				t.Fatalf("skillToken = %q %v %v, want %q %v", tok, system, ok, tc.want, tc.wantSystem)
			}
		})
	}
}

// D33, owner's ruling: under human.mode local the local operator may stop and resume skills with no
// GitHub account link; OIDC humans still need GitHub write, and a sponsored look-alike gets nothing.
func TestSkillsLocalOperatorMayStopAndResume(t *testing.T) {
	path := "/api/skills/Smana/maku/chart-check/actions"
	for name, tc := range map[string]struct {
		local    bool
		who      http.Header
		canStop  bool
		stopCode int
	}{
		"the local operator":                {true, as("local", false), true, http.StatusOK},
		"the local ID without local mode":   {false, as("local", true), false, http.StatusForbidden},
		"a reader in local mode, no write":  {true, as("alice", false), false, http.StatusForbidden},
		"an OIDC writer keeps GitHub write": {false, as("bob", false), true, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			st := &memSkillStore{}
			e := skillsSetup(t, st)
			if tc.local {
				e.srv.LocalSkills = &LocalSkillReads{TokenFile: tokenFile(t, "sys-token\n")}
			}
			code, body := get(t, e, "/api/skills?repo=Smana/maku", tc.who)
			var list struct {
				Viewer skillViewer `json:"viewer"`
			}
			if code != http.StatusOK || json.Unmarshal([]byte(body), &list) != nil {
				t.Fatalf("list = %d %s", code, body)
			}
			if list.Viewer.CanStop != tc.canStop || list.Viewer.CanResume != tc.canStop {
				t.Fatalf("viewer = %+v, want canStop/canResume %v", list.Viewer, tc.canStop)
			}
			if code, body := sendJSON(t, e, http.MethodPost, path, tc.who, map[string]any{"action": "stop", "reason": "Runs the wrong target."}); code != tc.stopCode {
				t.Fatalf("stop = %d %s, want %d", code, body, tc.stopCode)
			}
			if tc.stopCode != http.StatusOK {
				return
			}
			if code, body := sendJSON(t, e, http.MethodPost, path, tc.who, map[string]any{"action": "resume"}); code != http.StatusOK {
				t.Fatalf("resume = %d %s", code, body)
			}
			if len(st.history) != 2 {
				t.Fatalf("history = %+v, want the stop and the resume", st.history)
			}
		})
	}
}

// Only the unsponsored local human is the local operator; repoStanding itself is unchanged.
func TestSkillRepoStandingWidensOnlyForTheLocalOperator(t *testing.T) {
	s := &Server{LocalSkills: &LocalSkillReads{}}
	for name, tc := range map[string]struct {
		p     authn.Principal
		write bool
	}{
		"the local human":        {authn.Principal{Kind: envelope.ActorHuman, ID: authn.LocalPrincipal}, true},
		"a sponsored look-alike": {authn.Principal{Kind: envelope.ActorHuman, ID: authn.LocalPrincipal, Sponsored: true}, false},
		"a system look-alike":    {authn.Principal{Kind: envelope.ActorSystem, ID: authn.LocalPrincipal}, false},
		"another human":          {authn.Principal{Kind: envelope.ActorHuman, ID: "human:bob", Sub: "bob"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if _, write, _, err := s.skillRepoStanding(t.Context(), tc.p, "Smana/maku"); err != nil || write != tc.write {
				t.Fatalf("skillRepoStanding write = %v, %v; want %v", write, err, tc.write)
			}
			if _, write, _, _ := s.repoStanding(t.Context(), tc.p, "Smana/maku"); write {
				t.Fatal("repoStanding widened: only the skills path may")
			}
		})
	}
}

// The room Skills panel shares the Skills tab's local-operator standing: under human.mode local,
// the local operator sees canStop/canResume true on GET /api/rooms/{id}/skills.
func TestRoomSkillsLocalOperatorCanStop(t *testing.T) {
	for name, tc := range map[string]struct {
		local   bool
		who     http.Header
		canStop bool
	}{
		"the local operator":                {true, as("local", true), true},
		"the local ID without local mode":   {false, as("local", true), false},
		"a reader in local mode, no write":  {true, as("alice", false), false},
		"an OIDC writer keeps GitHub write": {false, as("bob", false), true},
	} {
		t.Run(name, func(t *testing.T) {
			e := skillsSetup(t, &memSkillStore{})
			if tc.local {
				e.srv.LocalSkills = &LocalSkillReads{TokenFile: tokenFile(t, "sys-token\n")}
			}
			code, body := get(t, e, "/api/rooms/"+roomID+"/skills", tc.who)
			var got struct {
				Viewer skillViewer `json:"viewer"`
			}
			if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil {
				t.Fatalf("room skills = %d %s", code, body)
			}
			if got.Viewer.CanStop != tc.canStop || got.Viewer.CanResume != tc.canStop {
				t.Fatalf("viewer = %+v, want canStop/canResume %v", got.Viewer, tc.canStop)
			}
		})
	}
}
