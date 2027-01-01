// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
)

// fakeActor is the factory's side of a project's buttons: what it was sent, and its answer.
type fakeActor struct {
	sent []string
	err  error
}

func (f *fakeActor) ActOnProject(_ context.Context, token, project, act string, body any) error {
	raw, _ := json.Marshal(body)
	f.sent = append(f.sent, strings.Join([]string{token, project, act, string(raw)}, " "))
	return f.err
}

// pressing is a person signed in to the web UI.
func pressing(user string) http.Header {
	h := web(user)
	h.Set("X-Test-Token", "tok-"+user)
	return h
}

func TestAProjectsButtonsReachTheFactory(t *testing.T) {
	const (
		mine   = `{"issues":[{"repository":"Smana/a","issue":414}],"amountMicroUSD":5100000}`
		both   = `{"issues":[{"repository":"Smana/a","issue":414},{"repository":"Smana/b","issue":7}],"amountMicroUSD":10200000}`
		add    = `{"amountMicroUSD":5100000,"approvedMicroUSD":10000000}`
		acted  = "{}\n"
		nobody = "tok-dev3"
	)
	for name, tc := range map[string]struct {
		user, act, body string
		answers         error // the factory's
		down            bool  // GitHub's
		code            int
		want            string // the answer
		sent            string
	}{
		"start, in every repository where they may": {user: "dev1", act: "start", body: both, code: 200, want: acted, sent: "tok-dev1 k3f7a2qz start " + both},
		"start, in one where they may not":          {user: "dev2", act: "start", body: both, code: 403, want: "may_not_start"},
		"start, in the other alone":                 {user: "dev2", act: "start", body: mine, code: 200, want: acted, sent: "tok-dev2 k3f7a2qz start " + mine},
		"start, matching repository case-insensitively": {user: "dev2", act: "start", body: strings.ReplaceAll(mine, "Smana/a", "smana/a"), code: 200, want: acted,
			sent: "tok-dev2 k3f7a2qz start " + strings.ReplaceAll(mine, "Smana/a", "smana/a")},
		"start, in a repository not on the page": {user: "dev1", act: "start", body: strings.ReplaceAll(mine, "Smana/a", "Smana/c"), code: 409, want: "project_changed"},
		"start, with a field nobody knows":       {user: "dev1", act: "start", body: `{"issues":[],"amountMicroUSD":1,"force":true}`, code: 400, want: "bad_json"},
		"add":                                    {user: "dev1", act: "add", body: add, code: 200, want: acted, sent: "tok-dev1 k3f7a2qz add " + add},
		"add, by someone who reads":              {user: "dev3", act: "add", body: add, code: 403, want: "may_not_start"},
		"pause":                                  {user: "dev2", act: "pause", body: "{}", code: 200, want: acted, sent: "tok-dev2 k3f7a2qz pause {}"},
		"resume":                                 {user: "dev2", act: "resume", body: "{}", code: 200, want: acted, sent: "tok-dev2 k3f7a2qz resume {}"},
		"stop":                                   {user: "dev2", act: "stop", body: "{}", code: 200, want: acted, sent: "tok-dev2 k3f7a2qz stop {}"},
		"stop, by someone who reads":             {user: "dev3", act: "stop", body: "{}", code: 403, want: "may_not_start"},
		"a project they cannot read":             {user: "dev4", act: "pause", body: "{}", code: 404, want: "project_unknown"},
		"GitHub does not answer":                 {user: "dev1", act: "pause", body: "{}", down: true, code: 503, want: "access_unverified"},
		"the factory refuses": {user: "dev1", act: "start", body: mine, answers: runrequest.ErrRefused{Status: 409, Reason: "project_paused"}, code: 409, want: "project_paused",
			sent: "tok-dev1 k3f7a2qz start " + mine},
		"the factory does not answer": {user: "dev1", act: "pause", body: "{}", answers: errors.New("down"), code: 503, want: "projects_unavailable", sent: "tok-dev1 k3f7a2qz pause {}"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeActor{err: tc.answers}
			e, w := starters(t, &fakeCatalogue{byUser: map[string]bool{"tok-dev1": true, "tok-dev2": true, nobody: true}},
				func(s *Server, _ *fanout.Hub, _ *hubView) { s.ProjectActs, s.PublicURL = f, publicURL })
			w.set(func() {
				w.reads, w.down = map[string][]string{"Smana/a": {"dev3"}, "Smana/b": {"dev2", "dev3"}}, tc.down
			})
			code, body := sendJSON(t, e, http.MethodPost, "/api/projects/"+projectSSO+"/"+tc.act, pressing(tc.user), tc.body)
			if want := strings.Trim(tc.want, "{}\n"); code != tc.code || !strings.Contains(body, want) || (code == 200) != (body == acted) {
				t.Errorf("%d %s, want %d %s", code, body, tc.code, tc.want)
			}
			var want []string
			if tc.sent != "" {
				want = []string{tc.sent}
			}
			if !slices.Equal(f.sent, want) {
				t.Errorf("the factory was sent %q, want %q", f.sent, want)
			}
		})
	}
}

// A press comes from the page: neither a coding agent nor a script sends one with the person's token.
func TestAProjectsButtonsAreThePagesAlone(t *testing.T) {
	change := func(key, value string) http.Header {
		h := pressing("dev1")
		if h.Del(key); value != "" {
			h.Set(key, value)
		}
		return h
	}
	for name, tc := range map[string]struct {
		h    http.Header
		code int
		want string
	}{
		"maku's token":          {change("X-Test-Client", "maku"), 403, "web_only"},
		"another site":          {change("Origin", "https://evil.example"), 403, "cross_origin"},
		"a form":                {change("Content-Type", "application/x-www-form-urlencoded"), 415, "unsupported_media_type"},
		"no token of their own": {change("X-Test-Token", ""), 403, "human_only"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeActor{}
			e, _ := starters(t, &fakeCatalogue{byUser: map[string]bool{"tok-dev1": true}},
				func(s *Server, _ *fanout.Hub, _ *hubView) { s.ProjectActs, s.PublicURL = f, publicURL })
			code, body := sendJSON(t, e, http.MethodPost, "/api/projects/"+projectSSO+"/pause", tc.h, "{}")
			if code != tc.code || !strings.Contains(body, tc.want) || len(f.sent) != 0 {
				t.Errorf("%d %s, sent %q; want %d %s and nothing sent", code, body, f.sent, tc.code, tc.want)
			}
		})
	}
}
