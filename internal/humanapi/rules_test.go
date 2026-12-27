// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/rulebook"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
)

type fakeRules struct {
	got    []runrequest.RuleRequest
	tokens []string
	err    error
}

func (f *fakeRules) ProposeRule(_ context.Context, token string, in runrequest.RuleRequest) (rulebook.Result, error) {
	if token == "" {
		return rulebook.Result{}, runrequest.ErrForbidden
	}
	f.tokens = append(f.tokens, token)
	f.got = append(f.got, in)
	return rulebook.Result{Status: rulebook.Proposed, File: "AGENTS.md", Text: in.Text, Number: 57}, f.err
}

func rulesSetup(t *testing.T, f *fakeRules) env {
	t.Helper()
	return setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		w := world(map[string][]string{"Smana/maku": {"alice", "bob"}})
		w.writes = map[string][]string{"Smana/maku": {"bob"}}
		w.gate(s)
		s.Humans = tokenAuth{} // the factory is asked with the person's own token
		if f != nil {
			s.Rules = f
		}
	})
}

func TestRoomRulesSaysWhoMayTeach(t *testing.T) {
	for name, tc := range map[string]struct {
		who  string
		f    *fakeRules
		want string
	}{
		"a writer":   {"bob", &fakeRules{}, `"canTeach":true`},
		"a reader":   {"alice", &fakeRules{}, `"canTeach":false`},
		"no factory": {"bob", nil, `"canTeach":false`},
	} {
		t.Run(name, func(t *testing.T) {
			code, body := sendJSON(t, rulesSetup(t, tc.f), http.MethodGet, "/api/rooms/"+roomID+"/rules", as(tc.who, false), nil)
			if code != http.StatusOK || !strings.Contains(body, tc.want) || !strings.Contains(body, `"repository":"Smana/maku"`) {
				t.Fatalf("%d %s, want %s", code, body, tc.want)
			}
		})
	}
}

func TestTeachRule(t *testing.T) {
	for name, tc := range map[string]struct {
		who  string
		body map[string]any
		err  error
		code int
		want string
		sent int
	}{
		"a writer, from a room":     {"bob", map[string]any{"repository": "Smana/maku", "text": "Run it.", "roomID": roomID, "seq": 4}, nil, 200, `Proposed in #57`, 1},
		"a writer, from the CLI":    {"bob", map[string]any{"repository": "Smana/maku", "text": "Run it."}, nil, 200, `"number":57`, 1},
		"a reader":                  {"alice", map[string]any{"repository": "Smana/maku", "text": "Run it."}, nil, 403, "You need write access to Smana/maku", 0},
		"another repository's room": {"bob", map[string]any{"repository": "Smana/other", "text": "x", "roomID": roomID}, nil, 403, "write access", 0},
		"the factory's refusal": {"bob", map[string]any{"repository": "Smana/maku", "text": "x"},
			&runrequest.RuleRefusedError{Status: 422, Reason: "text_has_secret", Message: "No secrets."}, 422, "No secrets.", 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeRules{err: tc.err}
			code, body := sendJSON(t, rulesSetup(t, f), http.MethodPost, "/api/rules", as(tc.who, false), tc.body)
			if code != tc.code || !strings.Contains(body, tc.want) || len(f.got) != tc.sent {
				t.Fatalf("%d %s, %d sent", code, body, len(f.got))
			}
			if tc.body["roomID"] != nil && tc.sent == 1 && (f.got[0].RoomID != roomID || f.got[0].Seq != 4) {
				t.Fatalf("sent %+v", f.got[0])
			}
		})
	}
}

// Under human.mode local, the unsponsored local operator proposes rules with the broker's factory
// token (D33), reusing LocalSkills.TokenFile; without one, roomRules hides the button and POST fails
// cleanly with the setup instructions.
func TestRulesLocalOperator(t *testing.T) {
	body := map[string]any{"repository": "Smana/maku", "text": "Run it."}
	for name, tc := range map[string]struct {
		local     bool
		file      func(*testing.T) string
		who       http.Header
		err       error
		canTeach  string
		postCode  int
		want      string
		sentToken string
	}{
		"configured local operator": {
			true, func(t *testing.T) string { return tokenFile(t, "sys-token\n") }, as("local", true), nil,
			`"canTeach":true`, 200, "Proposed in #57", "sys-token",
		},
		"no token file configured": {
			true, func(*testing.T) string { return "" }, as("local", true), nil,
			`"canTeach":false`, 503, "rules_unconfigured", "",
		},
		"missing token file": {
			true, func(t *testing.T) string { return filepath.Join(t.TempDir(), "none") }, as("local", true), nil,
			`"canTeach":true`, 503, "rules_unavailable", "",
		},
		"empty token file": {
			true, func(t *testing.T) string { return tokenFile(t, " \n") }, as("local", true), nil,
			`"canTeach":true`, 503, "rules_unavailable", "",
		},
		"factory rejects token (401)": {
			true, func(t *testing.T) string { return tokenFile(t, "sys-token") }, as("local", true),
			&runrequest.RuleRefusedError{Status: http.StatusUnauthorized, Reason: "unauthenticated"},
			`"canTeach":true`, 503, "api.systemIssuerMode", "sys-token",
		},
		"factory omits systemRepositories (403)": {
			true, func(t *testing.T) string { return tokenFile(t, "sys-token") }, as("local", true),
			&runrequest.RuleRefusedError{Status: http.StatusForbidden, Reason: "not_permitted"},
			`"canTeach":true`, 503, "api.systemRepositories", "sys-token",
		},
		"token-bearing writer in local mode uses own token": {
			true, func(t *testing.T) string { return tokenFile(t, "sys-token") }, withToken(as("bob", false), "human-token"), nil,
			`"canTeach":true`, 200, "Proposed in #57", "human-token",
		},
		"local ID outside local mode": {
			false, func(*testing.T) string { return "" }, as("local", true), nil,
			`"canTeach":false`, 403, "write access", "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeRules{err: tc.err}
			e := rulesSetup(t, f)
			// local mode carries no user AccessToken unless the request supplies one.
			e.srv.Humans = headerAuth{}
			if tc.local {
				e.srv.LocalSkills = &LocalSkillReads{TokenFile: tc.file(t)}
			}
			code, rb := sendJSON(t, e, http.MethodGet, "/api/rooms/"+roomID+"/rules", tc.who, nil)
			if code != http.StatusOK || !strings.Contains(rb, tc.canTeach) {
				t.Fatalf("GET rules = %d %s, want %s", code, rb, tc.canTeach)
			}
			code, pb := sendJSON(t, e, http.MethodPost, "/api/rules", tc.who, body)
			if code != tc.postCode || !strings.Contains(pb, tc.want) {
				t.Fatalf("POST rules = %d %s, want %d %q", code, pb, tc.postCode, tc.want)
			}
			if tc.sentToken == "" && len(f.tokens) != 0 || tc.sentToken != "" && (len(f.tokens) != 1 || f.tokens[0] != tc.sentToken) {
				t.Fatalf("tokens = %q, want %q", f.tokens, tc.sentToken)
			}
		})
	}
}
