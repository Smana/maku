// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/project"
	"github.com/Smana/maku/internal/projectstart"
)

// plan is a Start of issues of startEnv's project, by its umbrella.
func plan(microUSD int64, issues ...string) string {
	return fmt.Sprintf(`{"umbrella":{"repository":%q,"issue":412},"issues":[%s],"amountMicroUSD":%d}`, actRepo, strings.Join(issues, ","), microUSD)
}

const (
	auth = `{"repository":"` + actRepo + `","issue":413}`
	web  = `{"repository":"` + linkMember + `","issue":7}`
)

// planEnv is startEnv whose umbrella mirror reads from GitHub, or refuses with err.
func planEnv(t *testing.T, err error) *actEnv {
	t.Helper()
	e := startEnv(t)
	e.srv.Mirror = func(_ context.Context, repository string, issue int) (*factoryv1.Project, error) {
		if !strings.EqualFold(repository, actRepo) || issue != 412 {
			t.Errorf("mirrored %s#%d", repository, issue)
		}
		if err != nil {
			return nil, err
		}
		return e.project(t), nil
	}
	return e
}

func TestAPlansStartIsRecordedOnItsProject(t *testing.T) {
	const samsPair = "sam $20 " + actRepo + "#413 " + linkMember + "#7"
	for name, tc := range map[string]struct {
		who, body string
		given     func(t *testing.T, e *actEnv)
		mirror    error
		code      int
		refused   string
		want      string // the record
	}{
		"its issues, and no other of the project":     {"sam", plan(20*dollar, web, auth), nil, nil, 200, "", samsPair},
		"an amount below what they may cost now":      {"sam", plan(18*dollar, web, auth), nil, nil, 200, "", strings.Replace(samsPair, "$20", "$18", 1)},
		"never more than they may cost":               {"sam", plan(90*dollar, web, auth), nil, nil, 200, "", samsPair},
		"who may start in the one repository of them": {"ana", plan(15*dollar, web), nil, nil, 200, "", "ana $15 " + linkMember + "#7"},
		"a repository where they may not start tasks": {"ana", plan(20*dollar, web, auth), nil, nil, 403, "may_not_start", ""},
		"who cannot read the umbrella's repository":   {"outsider", plan(20*dollar, web, auth), nil, nil, 404, "project_unknown", ""},
		"no human":                      {"slack", plan(20*dollar, web), nil, nil, 403, "human_only", ""},
		"no umbrella":                   {"sam", strings.Replace(plan(20*dollar, web), "412", "0", 1), nil, nil, 400, "bad_start", ""},
		"no issue":                      {"sam", plan(20 * dollar), nil, nil, 400, "bad_start", ""},
		"no amount":                     {"sam", plan(0, web), nil, nil, 400, "bad_start", ""},
		"an issue that is not in it":    {"sam", plan(20*dollar, web, `{"repository":"`+actRepo+`","issue":999}`), nil, nil, 409, "project_changed", ""},
		"an umbrella without its label": {"sam", plan(20*dollar, web), nil, project.ErrNoUmbrella, 404, "project_unknown", ""},
		"a closed umbrella":             {"sam", plan(20*dollar, web), nil, project.ErrUmbrellaClosed, 409, "project_closed", ""},
		"too many projects":             {"sam", plan(20*dollar, web), nil, project.ErrTooManyProjects, 409, "projects_full", ""},
		"GitHub is down":                {"sam", plan(20*dollar, web), nil, errors.New("down"), 503, "projects_unavailable", ""},
		"mirror unwired": {"sam", plan(20*dollar, web), func(_ *testing.T, e *actEnv) {
			e.srv.Mirror = nil
		}, nil, 503, "projects_unavailable", ""},
		"more issues than a project shows": {"sam", plan(20*dollar, web, `{"repository":"`+actRepo+`","issue":999}`), func(t *testing.T, e *actEnv) {
			e.edit(t, func(p *factoryv1.Project) { p.Status.Truncated = 1 })
		}, nil, 409, "project_full", ""},
		"a paused project": {"sam", plan(20*dollar, web), func(t *testing.T, e *actEnv) {
			e.edit(t, func(p *factoryv1.Project) { projectstart.Pause(p, "ana", actNow) })
		}, nil, 409, "project_paused", "paused by ana"},
		"private code nobody agreed to send to a model": {"sam", plan(20*dollar, web), func(_ *testing.T, e *actEnv) {
			e.srv.PrivateRefused = func(r string) bool { return r == linkMember }
		}, nil, 403, "private_code_unacknowledged", ""},
		"a factory that knows no price": {"sam", plan(20*dollar, web), func(_ *testing.T, e *actEnv) { e.srv.Cfg.(*config.Config).Meter.Prices = nil }, nil, 503, "meter_unpriced", ""},
		"one of them was started from the project's page": {"sam", plan(20*dollar, web, auth), func(t *testing.T, e *actEnv) {
			e.edit(t, func(p *factoryv1.Project) {
				projectstart.Begin(p, "ana", actNow, []factoryv1.ProjectStartIssue{{Repository: linkMember, Issue: 7}}, 15*dollar)
			})
		}, nil, 200, "", "ana $15 " + linkMember + "#7; sam $5 " + actRepo + "#413"},
	} {
		t.Run(name, func(t *testing.T) {
			e := planEnv(t, tc.mirror)
			if tc.given != nil {
				tc.given(t, e)
			}
			for range 2 { // an answer that was lost is asked for again: it is the same, and adds nothing
				rec := postAct(t, e.srv, tc.who, "/v1/projects", tc.body)
				want := tc.refused
				if tc.code == http.StatusOK {
					want = `{"project":"` + linkOpen + `"}`
				}
				if rec.Code != tc.code || !strings.Contains(rec.Body.String(), want) {
					t.Fatalf("%d %s, want %d %q", rec.Code, rec.Body, tc.code, want)
				}
			}
			if got := record(e.project(t)); got != tc.want {
				t.Fatalf("the record is %q, want %q", got, tc.want)
			}
		})
	}
}

// Nobody makes this factory follow a project, or read GitHub for one, without a right to start tasks there.
func TestAPlanIsMirroredForWhoMayStartItOnly(t *testing.T) {
	e := startEnv(t)
	e.srv.Mirror = func(context.Context, string, int) (*factoryv1.Project, error) {
		t.Error("mirrored")
		return nil, errors.New("down")
	}
	for _, who := range []string{"ana", "reader", "nowrite", "nolink", "outsider", "slack"} {
		if rec := postAct(t, e.srv, who, "/v1/projects", plan(20*dollar, web, auth)); rec.Code == http.StatusOK {
			t.Errorf("%s: %d", who, rec.Code)
		}
	}
}
