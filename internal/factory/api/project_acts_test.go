// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/projectstart"
)

const dollar = 1_000_000

// startEnv serves project linkOpen: of actRepo, #413 and #414 are to do, #410 is done and #411 has a task that someone
// labelled by hand; of Smana/web, #7 is to do. "sam" may start tasks in both repositories, "ana" in Smana/web only,
// and "reader" nowhere. "outsider" cannot read the umbrella's repository.
func startEnv(t *testing.T) *actEnv {
	t.Helper()
	todo := func(repository string, issue int32, dollars int64) factoryv1.ProjectMember {
		return factoryv1.ProjectMember{Repository: repository, Issue: issue, State: factoryv1.ProjectOpen, CeilingMicroUSD: dollars * dollar}
	}
	pr := linkProject(linkOpen, actRepo, 412, factoryv1.ProjectOpen)
	done, byHand := todo(actRepo, 410, 5), todo(actRepo, 411, 5)
	done.State, done.Work = factoryv1.ProjectClosed, factoryv1.WorkDone
	byHand.Tasks = []factoryv1.ProjectTask{{Name: "3buqdlot"}}
	pr.Status.Members = []factoryv1.ProjectMember{done, byHand, todo(actRepo, 413, 5), todo(linkMember, 7, 15), todo(actRepo, 414, 5)}

	env := newActEnv(t, pr)
	cfg := env.srv.Cfg.(*config.Config)
	cfg.Projects = config.Projects{Label: "maku/project"}
	cfg.Repositories[0].Maintainers = []string{"sam", "nowrite"}
	cfg.Repositories = append(cfg.Repositories, config.Repository{Name: linkMember, Maintainers: []string{"Sam", "ana", "nowrite"}})
	env.srv.Auth = actTokens{
		"sam":      {Kind: envelope.ActorHuman, ID: "human:1", Sub: "zsub-sam"},
		"ana":      {Kind: envelope.ActorHuman, ID: "human:2", Sub: "zsub-ana"},
		"reader":   {Kind: envelope.ActorHuman, ID: "human:3", Sub: "zsub-reader"},
		"nowrite":  {Kind: envelope.ActorHuman, ID: "human:4", Sub: "zsub-nowrite"},
		"nolink":   {Kind: envelope.ActorHuman, ID: "human:5", Sub: "zsub-nolink"},
		"outsider": {Kind: envelope.ActorHuman, ID: "human:6", Sub: "zsub-sam"},
		"slack":    {Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true, AccessToken: "slack"},
	}
	env.srv.Logins = actLogins{"zsub-sam": "sam", "zsub-ana": "ana", "zsub-reader": "reader", "zsub-nowrite": "nowrite"}
	reads := linkAccess{}
	for _, human := range []string{"1", "2", "3", "4", "5"} {
		reads["human:"+human+"|"+actRepo] = true
	}
	env.srv.Access = reads
	env.srv.Writers = func(_ context.Context, _, login string) (bool, error) { return login == "sam" || login == "ana", nil }
	return env
}

// project is the served project as it is stored now.
func (e *actEnv) project(t *testing.T) *factoryv1.Project {
	t.Helper()
	var pr factoryv1.Project
	if err := e.client.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: linkOpen}, &pr); err != nil {
		t.Fatal(err)
	}
	return &pr
}

// edit changes the stored project as the factory's poller would.
func (e *actEnv) edit(t *testing.T, change func(*factoryv1.Project)) {
	t.Helper()
	pr := e.project(t)
	change(pr)
	if err := e.client.Status().Update(t.Context(), pr); err != nil {
		t.Fatal(err)
	}
}

// record is what the project's record says, in a line per Start.
func record(p *factoryv1.Project) string {
	rec := p.Status.Record
	if rec == nil {
		return ""
	}
	var out []string
	for _, s := range rec.Starts {
		line := fmt.Sprintf("%s $%d", s.By, s.AmountMicroUSD/dollar)
		for _, i := range s.Issues {
			line += fmt.Sprintf(" %s#%d", i.Repository, i.Issue)
		}
		if s.Stopped != nil {
			line += " stopped by " + s.Stopped.By
		}
		out = append(out, line)
	}
	if rec.Paused != nil {
		out = append(out, "paused by "+rec.Paused.By)
	}
	return strings.Join(out, "; ")
}

func (e *actEnv) press(t *testing.T, who, act, body string) (code int, answer string) {
	t.Helper()
	rec := postAct(t, e.srv, who, "/v1/projects/"+linkOpen+"/"+act, body)
	return rec.Code, rec.Body.String()
}

const (
	all     = `{"issues":[{"repository":"` + actRepo + `","issue":413},{"repository":"` + linkMember + `","issue":7},{"repository":"` + actRepo + `","issue":414}],"amountMicroUSD":25000000}`
	webOnly = `{"issues":[{"repository":"` + linkMember + `","issue":7}],"amountMicroUSD":15000000}`
	samsAll = "sam $25 " + actRepo + "#413 " + linkMember + "#7 " + actRepo + "#414"
	anasWeb = "ana $15 " + linkMember + "#7"
)

// A Start records what the person saw, or nothing: who, when, which issues, how much.
func TestStartAProject(t *testing.T) {
	part := `{"issues":[{"repository":"` + actRepo + `","issue":413}],"amountMicroUSD":5000000}`
	for name, tc := range map[string]struct {
		who, body string
		given     func(t *testing.T, e *actEnv)
		code      int
		refused   string
		want      string // the record afterwards
	}{
		"everything they may start": {"sam", all, nil, 200, "", samsAll},
		"in another order, and case": {"sam", `{"issues":[{"repository":"` + actRepo + `","issue":414},{"repository":"` + strings.ToUpper(linkMember) + `","issue":7},{"repository":"` +
			strings.ToLower(actRepo) + `","issue":413}],"amountMicroUSD":25000000}`, nil, 200, "", samsAll},
		"who may start in one repository covers that one": {"ana", webOnly, nil, 200, "", anasWeb},
		"one repository of the two they may start in":     {"sam", webOnly, nil, 200, "", "sam $15 " + linkMember + "#7"},
		"a repository where they may not start tasks":     {"ana", all, nil, 403, "may_not_start", ""},
		"a repository this factory does not serve":        {"sam", `{"issues":[{"repository":"Other/x","issue":5}],"amountMicroUSD":5000000}`, nil, 403, "may_not_start", ""},
		"who maintains it and lost their write access":    {"nowrite", all, nil, 403, "may_not_start", ""},
		"who may start tasks nowhere":                     {"reader", all, nil, 403, "may_not_start", ""},
		"who linked no GitHub account":                    {"nolink", all, nil, 403, "not_linked", ""},
		"who cannot read the umbrella's repository":       {"outsider", all, nil, 404, "project_unknown", ""},
		"no human":                      {"slack", all, nil, 403, "human_only", ""},
		"nobody":                        {"", all, nil, 401, "unauthenticated", ""},
		"a part of what it would cover": {"sam", part, nil, 409, "project_changed", ""},
		"another amount":                {"sam", strings.Replace(all, "25000000", "20000000", 1), nil, 409, "project_changed", ""},
		"an issue twice":                {"sam", strings.Replace(all, "414", "413", 1), nil, 409, "project_changed", ""},
		"no issue":                      {"sam", `{"issues":[],"amountMicroUSD":5000000}`, nil, 400, "bad_start", ""},
		"no amount":                     {"sam", `{"issues":[{"repository":"` + actRepo + `","issue":413}]}`, nil, 400, "bad_start", ""},
		"an issue that is no number":    {"sam", strings.Replace(all, "414", "0", 1), nil, 400, "bad_start", ""},
		"a repository that is no name":  {"sam", strings.Replace(all, linkMember, "web", 1), nil, 400, "bad_start", ""},
		"a field nobody knows":          {"sam", `{"all":true}`, nil, 400, "bad_json", ""},
		"an issue done since": {"sam", all, func(t *testing.T, e *actEnv) {
			e.edit(t, func(p *factoryv1.Project) { p.Status.Members[2].Work = factoryv1.WorkDone })
		}, 409, "project_changed", ""},
		"an issue that costs more since": {"sam", all, func(t *testing.T, e *actEnv) {
			e.edit(t, func(p *factoryv1.Project) { p.Status.Members[2].CeilingMicroUSD = 15 * dollar })
		}, 409, "project_changed", ""},
		"a paused project": {"sam", all, func(t *testing.T, e *actEnv) {
			e.edit(t, func(p *factoryv1.Project) { projectstart.Pause(p, "ana", actNow) })
		}, 409, "project_paused", "paused by ana"},
		"a closed project": {"sam", all, func(t *testing.T, e *actEnv) {
			e.edit(t, func(p *factoryv1.Project) { p.Status.State = factoryv1.ProjectClosed })
		}, 409, "project_closed", ""},
		"private code nobody agreed to send to a model": {"sam", all, func(_ *testing.T, e *actEnv) { e.srv.PrivateRefused = func(r string) bool { return r == linkMember } }, 403, "private_code_unacknowledged", ""},
		"a factory that knows no price":                 {"sam", all, func(_ *testing.T, e *actEnv) { e.srv.Cfg.(*config.Config).Meter.Prices = nil }, 503, "meter_unpriced", ""},
		"a factory that follows no project":             {"sam", all, func(_ *testing.T, e *actEnv) { e.srv.Cfg.(*config.Config).Projects.Label = "" }, 404, "404 page not found", ""},
		"another factory's repository":                  {"sam", all, func(_ *testing.T, e *actEnv) { e.srv.Owned = func(r string) bool { return r == actRepo } }, 403, "may_not_start", ""},
		"their access cannot be read": {"sam", all, func(_ *testing.T, e *actEnv) {
			e.srv.Writers = func(context.Context, string, string) (bool, error) { return false, context.DeadlineExceeded }
		}, 503, "access_unverified", ""},
		"an amount is all it has, and nobody pressed Start": {"ana", webOnly, func(t *testing.T, e *actEnv) {
			e.edit(t, func(p *factoryv1.Project) { projectstart.Begin(p, "sam", actNow, nil, dollar) })
		}, 200, "", "sam $1; " + anasWeb},
	} {
		t.Run(name, func(t *testing.T) {
			e := startEnv(t)
			if tc.given != nil {
				tc.given(t, e)
			}
			code, answer := e.press(t, tc.who, "start", tc.body)
			if code != tc.code || !strings.Contains(answer, tc.refused) || (code == http.StatusOK) != (answer == "") {
				t.Fatalf("%d %q, want %d %q", code, answer, tc.code, tc.refused)
			}
			if got := record(e.project(t)); got != tc.want {
				t.Fatalf("the record is %q, want %q", got, tc.want)
			}
		})
	}
}

// Pressing again changes nothing while the first Start speaks for the issues. One whose task ended with its work not
// done needs a Start of its own.
func TestStartIsPressedAgain(t *testing.T) {
	e := startEnv(t)
	for range 2 {
		if code, answer := e.press(t, "sam", "start", all); code != http.StatusOK {
			t.Fatalf("%d %s", code, answer)
		}
	}
	if code, answer := e.press(t, "ana", "start", webOnly); code != http.StatusOK {
		t.Fatalf("ana, for what sam started: %d %s", code, answer)
	}
	if got := record(e.project(t)); got != samsAll {
		t.Fatalf("the record is %q", got)
	}
	e.edit(t, func(p *factoryv1.Project) {
		p.Status.Members[3].Tasks = []factoryv1.ProjectTask{{Name: "aaaaaaa2", Ended: true, Start: &p.Status.Record.Starts[0].At}}
	})
	if code, answer := e.press(t, "sam", "start", all); code != http.StatusConflict || !strings.Contains(answer, "project_changed") {
		t.Fatalf("the list of before, once one task ended: %d %s", code, answer)
	}
	if code, answer := e.press(t, "ana", "start", webOnly); code != http.StatusOK {
		t.Fatalf("%d %s", code, answer)
	}
	if got := record(e.project(t)); got != samsAll+"; "+anasWeb {
		t.Fatalf("the record is %q", got)
	}
}

// meanwhile makes the API's next write of the project meet someone else's.
func (e *actEnv) meanwhile(t *testing.T, change func(*factoryv1.Project)) {
	t.Helper()
	wrote := false
	e.srv.Rooms = interceptor.NewClient(e.client.(client.WithWatch), interceptor.Funcs{
		SubResourceUpdate: func(ctx context.Context, c client.Client, sub string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
			if !wrote {
				wrote = true
				e.edit(t, change)
			}
			return c.SubResource(sub).Update(ctx, obj, opts...)
		}})
}

// Two people press at once. Each Start is judged on what the other one left.
func TestTwoPeopleStartAtOnce(t *testing.T) {
	by := func(who string, micro int64, issues ...factoryv1.ProjectStartIssue) func(*factoryv1.Project) {
		return func(p *factoryv1.Project) { projectstart.Begin(p, who, actNow, issues, micro) }
	}
	web, auth := factoryv1.ProjectStartIssue{Repository: linkMember, Issue: 7}, factoryv1.ProjectStartIssue{Repository: actRepo, Issue: 413}
	for name, tc := range map[string]struct {
		other   func(*factoryv1.Project)
		who     string
		body    string
		code    int
		refused string
		want    string
	}{
		"the same issues":             {by("sam", 15*dollar, web), "ana", webOnly, 200, "", "sam $15 " + linkMember + "#7"},
		"other issues":                {by("sam", 5*dollar, auth), "ana", webOnly, 200, "", "sam $5 " + actRepo + "#413; " + anasWeb},
		"a part of them":              {by("ana", 15*dollar, web), "sam", all, 409, "project_changed", anasWeb},
		"the other one paused it":     {func(p *factoryv1.Project) { projectstart.Pause(p, "ana", actNow) }, "sam", all, 409, "project_paused", "paused by ana"},
		"the poller wrote its mirror": {func(p *factoryv1.Project) { p.Status.Title = "Sign in with a passkey" }, "sam", all, 200, "", samsAll},
	} {
		t.Run(name, func(t *testing.T) {
			e := startEnv(t)
			e.meanwhile(t, tc.other)
			code, answer := e.press(t, tc.who, "start", tc.body)
			if code != tc.code || !strings.Contains(answer, tc.refused) {
				t.Fatalf("%d %q, want %d %q", code, answer, tc.code, tc.refused)
			}
			if got := record(e.project(t)); got != tc.want {
				t.Fatalf("the record is %q, want %q", got, tc.want)
			}
		})
	}
}

// An amount goes on top of the amount that the person saw approved, once.
func TestAddToAProject(t *testing.T) {
	add := func(amount, approved int64) string {
		return fmt.Sprintf(`{"amountMicroUSD":%d,"approvedMicroUSD":%d}`, amount*dollar, approved*dollar)
	}
	for name, tc := range map[string]struct {
		who, body string
		given     func(*factoryv1.Project)
		code      int
		refused   string
		want      string
	}{
		"on top of what they saw":                   {"sam", add(10, 25), nil, 200, "", samsAll + "; sam $10"},
		"on top of another amount":                  {"sam", add(10, 20), nil, 409, "project_changed", samsAll},
		"what somebody else just added":             {"sam", add(10, 25), func(p *factoryv1.Project) { projectstart.Begin(p, "ana", actNow, nil, 10*dollar) }, 200, "", samsAll + "; ana $10"},
		"once the project was stopped":              {"sam", add(10, 25), func(p *factoryv1.Project) { projectstart.Stop(p, "ana", actNow) }, 409, "project_changed", samsAll + " stopped by ana"},
		"to a stopped project, as it is":            {"sam", add(10, 0), func(p *factoryv1.Project) { projectstart.Stop(p, "ana", actNow) }, 409, "project_changed", samsAll + " stopped by ana"},
		"to a closed project":                       {"sam", add(10, 25), func(p *factoryv1.Project) { p.Status.State = factoryv1.ProjectClosed }, 409, "project_closed", samsAll},
		"to a paused one":                           {"sam", add(10, 25), func(p *factoryv1.Project) { projectstart.Pause(p, "ana", actNow) }, 200, "", samsAll + "; sam $10; paused by ana"},
		"who may not start tasks at the umbrella's": {"ana", add(10, 25), nil, 403, "may_not_start", samsAll},
		"nothing":                  {"sam", add(0, 25), nil, 400, "bad_amount", samsAll},
		"less than nothing":        {"sam", add(-10, 25), nil, 400, "bad_amount", samsAll},
		"more than a typo's worth": {"sam", add(1_000_001, 25), nil, 400, "bad_amount", samsAll},
	} {
		t.Run(name, func(t *testing.T) {
			e := startEnv(t)
			if code, answer := e.press(t, "sam", "start", all); code != http.StatusOK {
				t.Fatalf("%d %s", code, answer)
			}
			if tc.given != nil {
				e.edit(t, tc.given)
			}
			for range 2 { // pressed twice
				code, answer := e.press(t, tc.who, "add", tc.body)
				if code != tc.code || !strings.Contains(answer, tc.refused) || (code == http.StatusOK) != (answer == "") {
					t.Fatalf("%d %q, want %d %q", code, answer, tc.code, tc.refused)
				}
				if got := record(e.project(t)); got != tc.want {
					t.Fatalf("the record is %q, want %q", got, tc.want)
				}
			}
		})
	}
}

// A project keeps a hundred Starts and added amounts, and says so when it is full.
func TestAProjectIsFull(t *testing.T) {
	e := startEnv(t)
	e.edit(t, func(p *factoryv1.Project) {
		for range projectstart.MaxStarts {
			projectstart.Begin(p, "sam", actNow, nil, dollar)
		}
	})
	for act, body := range map[string]string{"start": all, "add": `{"amountMicroUSD":1000000,"approvedMicroUSD":100000000}`} {
		if code, answer := e.press(t, "sam", act, body); code != http.StatusConflict || !strings.Contains(answer, "project_full") {
			t.Errorf("%s: %d %s", act, code, answer)
		}
	}
}

// Anyone who may start tasks in the umbrella's repository pauses, resumes and stops the project. Each act is done once,
// however often it is pressed.
func TestPauseResumeAndStop(t *testing.T) {
	e := startEnv(t)
	for _, act := range []string{"resume", "stop"} {
		if code, _ := e.press(t, "sam", act, "{}"); code != http.StatusOK || e.project(t).Status.Record != nil {
			t.Fatalf("%s before any Start: %d, record %+v", act, code, e.project(t).Status.Record)
		}
	}
	if code, answer := e.press(t, "sam", "start", all); code != http.StatusOK {
		t.Fatalf("%d %s", code, answer)
	}
	for _, step := range []struct {
		who, act string
		code     int
		refused  string
		want     string
	}{
		{"ana", "pause", 403, "may_not_start", samsAll}, // she starts tasks in Smana/web only
		{"sam", "pause", 200, "", samsAll + "; paused by sam"},
		{"sam", "pause", 200, "", samsAll + "; paused by sam"},
		{"ana", "resume", 403, "may_not_start", samsAll + "; paused by sam"},
		{"sam", "resume", 200, "", samsAll},
		{"sam", "resume", 200, "", samsAll},
		{"ana", "stop", 403, "may_not_start", samsAll},
		{"sam", "stop", 200, "", samsAll + " stopped by sam"},
		{"sam", "stop", 200, "", samsAll + " stopped by sam"},
	} {
		code, answer := e.press(t, step.who, step.act, "{}")
		if code != step.code || !strings.Contains(answer, step.refused) || (code == http.StatusOK) != (answer == "") {
			t.Fatalf("%s %s: %d %q", step.who, step.act, code, answer)
		}
		if got := record(e.project(t)); got != step.want {
			t.Fatalf("%s %s: the record is %q, want %q", step.who, step.act, got, step.want)
		}
	}
	if at := e.project(t).Status.Record.Starts[0].Stopped.At; !at.Time.Equal(actNow.Truncate(time.Second)) {
		t.Fatalf("stopped at %s", at)
	}
}

// The five answers of a project that the person may not see are those of one that does not exist.
func TestAProjectActDoesNotTellAProjectExists(t *testing.T) {
	e := startEnv(t)
	for act, body := range map[string]string{"start": all, "add": `{"amountMicroUSD":1000000,"approvedMicroUSD":0}`, "pause": "{}", "resume": "{}", "stop": "{}"} {
		unknown := postAct(t, e.srv, "outsider", "/v1/projects/aaaaaaaa/"+act, body)
		hidden := postAct(t, e.srv, "outsider", "/v1/projects/"+linkOpen+"/"+act, body)
		if unknown.Code != http.StatusNotFound || unknown.Code != hidden.Code || unknown.Body.String() != hidden.Body.String() {
			t.Errorf("%s: unknown %d %q, hidden %d %q", act, unknown.Code, unknown.Body, hidden.Code, hidden.Body)
		}
	}
}
