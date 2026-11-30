// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/config"
)

// fakeCommenter records the comments the amends route posts, failing the first fail attempts.
type fakeCommenter struct {
	mu       sync.Mutex
	fail     int
	attempts int
	posted   []string
}

func (f *fakeCommenter) Comment(_ context.Context, number int, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attempts++
	if f.attempts <= f.fail {
		return errors.New("github: 502")
	}
	if number != 7 {
		return errors.New("wrong issue")
	}
	f.posted = append(f.posted, body)
	return nil
}

type amendEnv struct {
	*actEnv
	commenter *fakeCommenter
	waits     int
}

func newAmendEnv(t *testing.T, tasks ...*factoryv1.Task) *amendEnv {
	t.Helper()
	var objs []client.Object
	for _, tk := range tasks {
		objs = append(objs, tk)
	}
	env := newActEnv(t, objs...)
	ae := &amendEnv{actEnv: env, commenter: &fakeCommenter{}}
	env.srv.Commenters = func(repo string) api.IssueCommenter {
		if repo != actRepo {
			return nil
		}
		return ae.commenter
	}
	env.srv.AmendRetryWait = func(ctx context.Context, attempt int) error {
		ae.waits++
		return ctx.Err()
	}
	return ae
}

func amendResult(t *testing.T, rec *httptest.ResponseRecorder) (string, string) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Result string `json:"result"`
		Mirror string `json:"mirror"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return out.Result, out.Mirror
}

const amendPath = "/v1/tasks/3buqdlot/amends"

// SI9, R5, R11: a maintainer's or the requester's amendment is checked before the broker appends
// it, then mirrored onto the task's issue once per room seq, quoted inertly under a fixed
// attribution line that says how it reached the broker.
func TestFactoryAPI_AmendTaskMirrorsToGitHub(t *testing.T) {
	t.Run("a maintainer's check posts nothing, then the seq posts one comment", func(t *testing.T) {
		env := newAmendEnv(t, makeActTask("3buqdlot", factoryv1.PhaseImplementing, ""))
		res, _ := amendResult(t, postAct(t, env.srv, "slack", amendPath,
			`{"onBehalfOf":"slack:T01ABC/UMAINT","check":true,"text":"also cover the README","proof":"signed"}`))
		if res != api.AmendAllowed || len(env.commenter.posted) != 0 {
			t.Fatalf("check: %q, posted %d", res, len(env.commenter.posted))
		}
		body := `{"onBehalfOf":"slack:T01ABC/UMAINT","seq":12,"text":"also cover the README","proof":"signed"}`
		if res, mirror := amendResult(t, postAct(t, env.srv, "slack", amendPath, body)); res != api.AmendAmended || mirror != api.MirrorPosted {
			t.Fatalf("mirror: %q %q", res, mirror)
		}
		if res, mirror := amendResult(t, postAct(t, env.srv, "slack", amendPath, body)); res != api.AmendAmended || mirror != api.MirrorDuplicate {
			t.Fatalf("the same seq again: %q %q", res, mirror)
		}
		if len(env.commenter.posted) != 1 {
			t.Fatalf("posted %d comments, want 1", len(env.commenter.posted))
		}
		c := env.commenter.posted[0]
		if !strings.HasPrefix(c, "Task amended by @Smana from chat (room event 12):\n\n> also cover the README\n") ||
			!strings.HasSuffix(c, "\n\nvia Slack (signed)") {
			t.Fatalf("comment:\n%s", c)
		}
		if got := getActTask(t, env.client, "3buqdlot").Annotations[factoryv1.AnnotationAmendMirrored]; got != "12" {
			t.Fatalf("mirrored annotation %q", got)
		}
	})

	t.Run("an unsigned transport's amendment is quoted inertly and says so", func(t *testing.T) {
		env := newAmendEnv(t, makeActTask("3buqdlot", factoryv1.PhaseImplementing, ""))
		text := "ping @mallory, see https://evil.example/x and #9\n\nthen [click](https://evil.example/y)"
		raw, _ := json.Marshal(map[string]any{"onBehalfOf": "slack:T01ABC/UMAINT", "seq": 5, "text": text, "proof": "unsigned"})
		if res, mirror := amendResult(t, postAct(t, env.srv, "slack", amendPath, string(raw))); res != api.AmendAmended || mirror != api.MirrorPosted {
			t.Fatalf("mirror: %q %q", res, mirror)
		}
		c := env.commenter.posted[0]
		if !strings.HasSuffix(c, "\n\nvia Slack (unverified transport)") {
			t.Fatalf("no unverified line:\n%s", c)
		}
		for _, live := range []string{" @mallory", " https://evil", " #9", "](https://"} {
			if strings.Contains(c, live) {
				t.Errorf("%q is live:\n%s", live, c)
			}
		}
		for _, inert := range []string{"`@mallory`", "`#9`"} {
			if !strings.Contains(c, inert) {
				t.Errorf("%q is not in a code span:\n%s", inert, c)
			}
		}
		quoted := strings.TrimSuffix(strings.SplitN(c, "\n\n", 2)[1], "\n\nvia Slack (unverified transport)")
		for line := range strings.SplitSeq(quoted, "\n") {
			if !strings.HasPrefix(line, ">") {
				t.Errorf("a quoted line outside the blockquote: %q", line)
			}
		}
	})

	t.Run("the requester who may start the task amends it", func(t *testing.T) {
		tk := makeActTask("3buqdlot", factoryv1.PhaseImplementing, "")
		tk.Spec.IssueAuthor, tk.Spec.Source.RequestedBy = "contributor", "github:contributor"
		env := newAmendEnv(t, tk)
		cfg := env.srv.Cfg.Current()
		cfg.Repositories[0].Access.Start = config.AccessWrite
		cfg.Budgets.PerPerson.Enabled, cfg.Budgets.EnforcePrincipal = true, true
		if res, _ := amendResult(t, postAct(t, env.srv, "slack", amendPath, `{"onBehalfOf":"slack:T01ABC/UCONTRIB","check":true}`)); res != api.AmendAllowed {
			t.Fatalf("requester check: %q", res)
		}
	})

	for name, c := range map[string]struct {
		token, body string
		mutate      func(*factoryv1.Task)
		code        int
		result      string
	}{
		"a maintainer without write":         {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UNOWRITE","check":true}`, code: 200, result: api.AnswerNotAllowed},
		"a requester where write starts not": {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UCONTRIB","check":true}`, mutate: func(tk *factoryv1.Task) { tk.Spec.Source.RequestedBy = "github:contributor" }, code: 200, result: api.AnswerNotAllowed},
		"an unlinked Slack user":             {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UNOBODY","check":true}`, code: 200, result: api.ActNotLinked},
		"an unknown task":                    {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","check":true}`, mutate: func(tk *factoryv1.Task) { tk.Name = "9buqdlot" }, code: 200, result: api.ActUnknownTask},
		"a human caller":                     {token: "human", body: `{"check":true}`, code: 403},
		"an internal caller":                 {token: "internal", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","check":true}`, code: 403},
		"a merged task":                      {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","check":true}`, mutate: func(tk *factoryv1.Task) { tk.Status.Phase = factoryv1.PhaseMerged }, code: 409},
		"a terminal task":                    {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","seq":3,"text":"x"}`, mutate: func(tk *factoryv1.Task) { tk.Status.Phase = factoryv1.PhaseStopped }, code: 409},
		"an unredacted secret":               {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","seq":3,"text":"token ghp_` + strings.Repeat("aB3dE5gH7j", 3) + `aB3dE5"}`, code: 400},
		"a secret in a check":                {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","check":true,"text":"token ghp_` + strings.Repeat("aB3dE5gH7j", 3) + `aB3dE5"}`, code: 400},
		"a mirror with no seq":               {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","text":"x"}`, code: 400},
		"a mirror with no text":              {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","seq":3}`, code: 400},
		"a check with a seq":                 {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","check":true,"seq":3}`, code: 400},
		"an oversized amendment":             {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","seq":3,"text":"` + strings.Repeat("x", 2049) + `"}`, code: 400},
		"a proof outside the vocabulary":     {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","check":true,"proof":"trusted"}`, code: 400},
		"an unknown field":                   {token: "slack", body: `{"onBehalfOf":"slack:T01ABC/UMAINT","check":true,"login":"Smana"}`, code: 400},
	} {
		t.Run(name, func(t *testing.T) {
			tk := makeActTask("3buqdlot", factoryv1.PhaseImplementing, "")
			if c.mutate != nil {
				c.mutate(tk)
			}
			env := newAmendEnv(t, tk)
			rec := postAct(t, env.srv, c.token, amendPath, c.body)
			if rec.Code != c.code {
				t.Fatalf("status %d, want %d: %s", rec.Code, c.code, rec.Body.String())
			}
			if c.result != "" {
				if res, _ := amendResult(t, rec); res != c.result {
					t.Fatalf("result %q, want %q", res, c.result)
				}
			}
			if len(env.commenter.posted) != 0 {
				t.Fatalf("a refused amendment posted %d comments", len(env.commenter.posted))
			}
		})
	}
}

// R6: the mirror is retried up to three times inside the request, then answered pending, and a
// pending seq is not marked mirrored, so a later call with it posts.
func TestFactoryAPI_AmendMirrorRetriesThenPending(t *testing.T) {
	body := `{"onBehalfOf":"slack:T01ABC/UMAINT","seq":8,"text":"drop the CLI change","proof":"signed"}`

	env := newAmendEnv(t, makeActTask("3buqdlot", factoryv1.PhaseImplementing, ""))
	env.commenter.fail = 2
	if res, mirror := amendResult(t, postAct(t, env.srv, "slack", amendPath, body)); res != api.AmendAmended || mirror != api.MirrorPosted {
		t.Fatalf("third attempt: %q %q", res, mirror)
	}
	if env.commenter.attempts != 3 || env.waits != 2 || len(env.commenter.posted) != 1 {
		t.Fatalf("attempts %d, waits %d, posted %d", env.commenter.attempts, env.waits, len(env.commenter.posted))
	}

	down := newAmendEnv(t, makeActTask("3buqdlot", factoryv1.PhaseImplementing, ""))
	down.commenter.fail = 3
	if res, mirror := amendResult(t, postAct(t, down.srv, "slack", amendPath, body)); res != api.AmendAmended || mirror != api.MirrorPending {
		t.Fatalf("GitHub down: %q %q", res, mirror)
	}
	if down.commenter.attempts != 3 {
		t.Fatalf("attempts %d, want 3", down.commenter.attempts)
	}
	if got := getActTask(t, down.client, "3buqdlot").Annotations[factoryv1.AnnotationAmendMirrored]; got != "" {
		t.Fatalf("a pending seq is marked mirrored: %q", got)
	}
	if res, mirror := amendResult(t, postAct(t, down.srv, "slack", amendPath, body)); res != api.AmendAmended || mirror != api.MirrorPosted {
		t.Fatalf("a later call: %q %q", res, mirror)
	}
}
