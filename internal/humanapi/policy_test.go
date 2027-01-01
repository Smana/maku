// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/policyview"
	promotepkg "github.com/Smana/maku/internal/factory/promote"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

const policyRepo = "Smana/maku"

// fakePolicyFactory is the factory's evidence: docs-links at clean, eligible as given; revert live.
type fakePolicyFactory struct {
	clean   int
	bad     int
	drill   string
	unread  []int
	tokens  []string
	refusal string
	// minimum is the class's own (MR4); 0 is standard's 20.
	minimum int
	status  promotepkg.Status
	// repoStatus is the report's Repository status when set: a repository-held repository's
	// authority and promotion intents, as the factory's cache holds them.
	repoStatus *evidence.RepositoryStatusView
	// promoted and promoteErr are PolicyPromote's answer when set.
	promoted   promotepkg.Result
	promoteErr error
}

func (f *fakePolicyFactory) PolicyEvidence(_ context.Context, token, repository string) (evidence.Report, error) {
	f.tokens = append(f.tokens, token)
	if !strings.EqualFold(repository, policyRepo) {
		return evidence.Report{}, runrequest.ErrRefused{Status: http.StatusNotFound, Reason: "not_found"}
	}
	// No drill is evidence still being read.
	var ev *evidence.Evidence
	var at *time.Time
	if f.drill != "" {
		minimum := cmp.Or(f.minimum, 20)
		ev = &evidence.Evidence{Clean: f.clean, Bad: f.bad, Drill: f.drill, Minimum: minimum, Unread: f.unread, Refusal: f.refusal}
		ev.Eligible = f.clean >= minimum && f.bad == 0 && f.drill == evidence.DrillPassed
		read := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
		at = &read
	}
	return evidence.Report{Repository: policyRepo, Minimum: 20, ReadAt: time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC), EvidenceAt: at, Classes: []evidence.ClassReport{
		{Class: "docs-links", Source: "repository", Mode: "shadow", Evidence: ev,
			Proposal: &evidence.Proposal{Path: repopath.OldFile, Line: 6, File: "factory: aws-0\n", EditURL: "https://github.com/Smana/maku/edit/main/.github/agent-factory.yaml"}},
		{Class: "revert", Source: "repository", Mode: "live", Unproposed: "not_shadow"},
	}, RepositoryStatus: f.repoStatus}, nil
}

func (f *fakePolicyFactory) PolicyPreview(_ context.Context, token, repository, file string) (policyview.Preview, error) {
	f.tokens = append(f.tokens, token)
	if !strings.EqualFold(repository, policyRepo) {
		return policyview.Preview{}, runrequest.ErrRefused{Status: http.StatusNotFound, Reason: "not_found"}
	}
	return policyview.Preview{Valid: true, Proposal: &evidence.Proposal{Path: repopath.OldFile, File: file}}, nil
}

func (f *fakePolicyFactory) PolicyDecisions(_ context.Context, token, repository string, pr int) (policyview.Timeline, error) {
	f.tokens = append(f.tokens, token)
	if !strings.EqualFold(repository, policyRepo) {
		return policyview.Timeline{}, runrequest.ErrRefused{Status: http.StatusNotFound, Reason: "not_found"}
	}
	return policyview.Timeline{Repository: policyRepo, PullRequest: pr, Decisions: []policyview.Decision{}}, nil
}

func (f *fakePolicyFactory) PolicyRecentDecisions(_ context.Context, token, repository, since string) (policyview.Recent, error) {
	f.tokens = append(f.tokens, token)
	if !strings.EqualFold(repository, policyRepo) {
		return policyview.Recent{}, runrequest.ErrRefused{Status: http.StatusNotFound, Reason: "not_found"}
	}
	return policyview.Recent{Repository: policyRepo, Since: since, Decisions: []policyview.RecentDecision{}}, nil
}

func (f *fakePolicyFactory) PolicyBacktest(_ context.Context, token, repository string, request policyview.BacktestRequest, since string) (policyview.Backtest, error) {
	f.tokens = append(f.tokens, token)
	if !strings.EqualFold(repository, policyRepo) {
		return policyview.Backtest{}, runrequest.ErrRefused{Status: http.StatusNotFound, Reason: "not_found"}
	}
	return policyview.Backtest{Valid: true, Repository: repository, Since: since,
		Counts: policyview.BacktestCounts{Considered: 1, Changed: 1},
		Rows:   []policyview.BacktestRow{{PullRequest: 42, Policy: request.Policy, Change: "changed"}}}, nil
}

func (f *fakePolicyFactory) PolicyPromote(_ context.Context, token, _, class string, _ int) (promotepkg.Result, error) {
	f.tokens = append(f.tokens, token)
	if f.promoteErr != nil {
		return promotepkg.Result{}, f.promoteErr
	}
	if f.promoted.PullRequest != 0 {
		return f.promoted, nil
	}
	return promotepkg.Result{Proposal: evidence.Proposal{Path: repopath.OldFile, Line: 6, File: "factory: aws-0\n"},
		PullRequest: 91, PullRequestURL: "https://github.com/Smana/maku/pull/91", Branch: "factory/promote-Smana-maku-" + class}, nil
}

func (f *fakePolicyFactory) PolicyPromotionStatus(_ context.Context, _, _, _ string, _ int) (promotepkg.Status, error) {
	if f.status.PullRequestState != "" {
		return f.status, nil
	}
	return promotepkg.Status{PullRequestState: "OPEN", ServedMode: "shadow"}, nil
}

func (f *fakePolicyFactory) PolicyWrong(_ context.Context, token, _ string, number int, reason string) (runrequest.PolicyWrongResult, error) {
	f.tokens = append(f.tokens, token)
	return runrequest.PolicyWrongResult{Number: number, URL: "https://github.com/Smana/maku/pull/41 " + reason}, nil
}

func (f *fakePolicyFactory) PolicyDrill(_ context.Context, token, _ string, number int) (runrequest.PolicyDrillResult, error) {
	f.tokens = append(f.tokens, token)
	return runrequest.PolicyDrillResult{Number: number + 1, URL: "https://github.com/Smana/maku/pull/92"}, nil
}

func (f *fakePolicyFactory) PolicyList(_ context.Context, token string) ([]evidence.PolicyReport, error) {
	f.tokens = append(f.tokens, token)
	return []evidence.PolicyReport{{Name: "dead-links", Generation: 4}}, nil
}

func (f *fakePolicyFactory) Policy(_ context.Context, token, name string) (evidence.PolicyReport, error) {
	f.tokens = append(f.tokens, token)
	if name != "dead-links" {
		return evidence.PolicyReport{}, runrequest.ErrRefused{Status: http.StatusNotFound, Reason: "not_found"}
	}
	return evidence.PolicyReport{Name: name, Generation: 4}, nil
}

func (f *fakePolicyFactory) PolicyPreviewBindings(_ context.Context, token, _ string, bs []config.Binding) (policyview.BindingPreview, error) {
	f.tokens = append(f.tokens, token)
	return policyview.BindingPreview{Valid: true, ManifestPath: "repository-maku.yaml", Bindings: []policyview.BindingResult{{Name: bs[0].Name}}}, nil
}

func (f *fakePolicyFactory) PolicyPreviewPolicy(_ context.Context, token, name string, _ config.PolicySpec) (policyview.PolicyPreview, error) {
	f.tokens = append(f.tokens, token)
	return policyview.PolicyPreview{Valid: true, ManifestPath: "mergepolicy-" + name + ".yaml"}, nil
}

func (f *fakePolicyFactory) PolicyRepositories(_ context.Context, token string) (runrequest.PolicyIndex, error) {
	f.tokens = append(f.tokens, token)
	return runrequest.PolicyIndex{Repositories: []string{policyRepo}, Maintains: []string{}}, nil
}

// memRecords is the store's promotion workflow, in memory, with its refusals.
type memRecords struct {
	mu         sync.Mutex
	promotions map[string]store.Promotion
	exceptions map[string]store.Exception
}

func (m *memRecords) RecordPromotion(_ context.Context, p store.Promotion) (store.Promotion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, o := range m.promotions {
		if o.Repository == p.Repository && o.Class == p.Class && (o.State == store.PromotionRequested || o.State == store.PromotionPROpened) {
			return store.Promotion{}, store.ErrPromotionOpen
		}
	}
	p.State, p.RequestedAt = store.PromotionRequested, time.Now()
	m.promotions[p.ID] = p
	return p, nil
}

func (m *memRecords) OpenPromotion(_ context.Context, id string, number int, url, branch string) (store.Promotion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.promotions[id]
	if !ok {
		return p, store.ErrNoPolicyRecord
	}
	p.State, p.PullRequest, p.PullRequestURL, p.Branch = store.PromotionPROpened, number, url, branch
	m.promotions[id] = p
	return p, nil
}

func (m *memRecords) MovePromotion(_ context.Context, id, state string, pr int, by string) (store.Promotion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.promotions[id]
	if !ok {
		return p, store.ErrNoPolicyRecord
	}
	if p.State != store.PromotionRequested && p.State != store.PromotionPROpened {
		return p, store.ErrPolicyMoved
	}
	p.State, p.ClosedBy = state, by
	if pr > 0 {
		p.PullRequest = pr
	}
	m.promotions[id] = p
	return p, nil
}

func (m *memRecords) Promotion(_ context.Context, id string) (store.Promotion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.promotions[id]
	if !ok {
		return p, store.ErrNoPolicyRecord
	}
	return p, nil
}

func (m *memRecords) RequestException(_ context.Context, e store.Exception) (store.Exception, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e.State = store.ExceptionRequested
	m.exceptions[e.ID] = e
	return e, nil
}

func (m *memRecords) DecideException(_ context.Context, id, state, by, note string, expires time.Time) (store.Exception, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.exceptions[id]
	if !ok {
		return e, store.ErrNoPolicyRecord
	}
	if e.State != store.ExceptionRequested {
		return e, store.ErrPolicyMoved
	}
	e.State, e.DecidedBy, e.Note = state, by, note
	if state == store.ExceptionApproved {
		e.ExpiresAt = &expires
	}
	m.exceptions[id] = e
	return e, nil
}

func (m *memRecords) Exception(_ context.Context, id string) (store.Exception, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.exceptions[id]
	if !ok {
		return e, store.ErrNoPolicyRecord
	}
	return e, nil
}

func (m *memRecords) PolicyAudit(_ context.Context, repository string) ([]store.Promotion, []store.Exception, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ps, es := []store.Promotion{}, []store.Exception{}
	for _, p := range m.promotions {
		if p.Repository == repository {
			ps = append(ps, p)
		}
	}
	for _, e := range m.exceptions {
		if e.Repository == repository {
			es = append(es, e)
		}
	}
	return ps, es, nil
}

var policyIndex = fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html>maku</html>")}}

// policyOn wires the workflow: "maint" writes the repository, "ops" is the operator, everyone else
// reads it (w0's world).
func policyOn(f *fakePolicyFactory, m *memRecords) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		w := w0()
		w.writes = map[string][]string{policyRepo: {"maint"}}
		w.gate(s)
		s.Humans, s.PublicURL, s.UI = tokenAuth{}, publicURL, policyIndex
		n := 0
		s.Policy = &Policy{Factory: f, Records: m, Operator: func(l string) bool { return l == "ops" },
			NewID: func() string { n++; return strings.Repeat(string(rune('a'+n)), 8) }}
	}
}

func newPolicy(clean int) (*fakePolicyFactory, *memRecords) {
	return &fakePolicyFactory{clean: clean, drill: evidence.DrillPassed},
		&memRecords{promotions: map[string]store.Promotion{}, exceptions: map[string]store.Exception{}}
}

func getPolicy(t *testing.T, e env, path string, h http.Header) (int, string) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.ts.URL+path, nil)
	req.Header = h.Clone()
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

var policyPaths = []struct{ method, path string }{
	{http.MethodGet, "/policies"}, {http.MethodGet, "/policies/Smana/maku"},
	{http.MethodGet, "/policies/Smana/maku/decisions/12"}, {http.MethodGet, "/policies/policies/dead-links"},
	{http.MethodGet, "/policies/evidence"},
	{http.MethodGet, "/settings/merge-policies"}, {http.MethodGet, "/settings/merge-policies/Smana/maku"},
	{http.MethodGet, "/settings/evidence"}, {http.MethodGet, "/settings/merge-policies/Smana/maku/decisions/12"},
	{http.MethodGet, "/settings/merge-policies/policies/dead-links"},
	{http.MethodPost, "/api/policy/repositories/Smana/maku/preview"}, {http.MethodPost, "/api/policy/repositories/Smana/maku/backtest"},
	{http.MethodGet, "/api/policy/repositories/Smana/maku/decisions/12"},
	{http.MethodGet, "/api/policy/repositories/Smana/maku/decisions?since=2026-11-01"},
	{http.MethodGet, "/api/policy/repositories"}, {http.MethodGet, "/api/policy/repositories/Smana/maku"},
	{http.MethodPost, "/api/policy/promotions"}, {http.MethodPost, "/api/policy/promotions/bbbbbbbb"},
	{http.MethodPost, "/api/policy/exceptions"}, {http.MethodPost, "/api/policy/exceptions/bbbbbbbb"},
	{http.MethodGet, "/api/policy/policies"}, {http.MethodGet, "/api/policy/policies/dead-links"},
	{http.MethodPost, "/api/policy/policies/dead-links/preview"},
}

// Off (policyManagement.promotion false), every stage 6 path answers exactly as a path that never
// existed, and nothing reads the factory or the store. The pages an install without policies still
// needs stay: a repository's, which holds its skills, the index that lists them, /system and /settings.
func TestPolicyOffIsByteIdentical(t *testing.T) {
	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Humans, s.UI = tokenAuth{}, policyIndex })
	wantCode, want := sendJSON(t, e, http.MethodGet, "/never-a-route", header("maint"), "")
	pages := []string{"/policies", "/policies/Smana/maku", "/policies/policies/dead-links", "/system", "/settings"}
	for _, p := range policyPaths {
		if slices.Contains(pages, p.path) {
			continue
		}
		if code, body := sendJSON(t, e, p.method, p.path, header("maint"), "{}"); code != wantCode || body != want {
			t.Errorf("%s %s: %d %q, want %d %q", p.method, p.path, code, body, wantCode, want)
		}
	}
	for _, p := range pages {
		if code, body := getPolicy(t, e, p, header("anyone")); code != http.StatusOK || !strings.Contains(body, "maku</html>") {
			t.Errorf("%s with Policy nil: %d %q", p, code, body)
		}
	}
}

// On, the policy and legacy settings pages serve the SPA on a direct load.
func TestSettingsPagesServeTheApp(t *testing.T) {
	f, m := newPolicy(20)
	e := setup(t, policyOn(f, m))
	for _, p := range append(policyPaths[:10], struct{ method, path string }{http.MethodGet, "/system"}, struct{ method, path string }{http.MethodGet, "/settings"}) {
		if code, body := getPolicy(t, e, p.path, header("anyone")); code != http.StatusOK || !strings.Contains(body, "maku</html>") {
			t.Errorf("%s: %d %q", p.path, code, body)
		}
	}
}

// A reader reads the evidence, the records and what they may do; the factory reads with their own
// token and refuses a repository they cannot read.
func TestPolicyRepositoryReadsForAReader(t *testing.T) {
	f, m := newPolicy(20)
	e := setup(t, policyOn(f, m))
	code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku", header("anyone"))
	var got struct {
		Report evidence.Report `json:"report"`
		You    roles           `json:"you"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil || got.Report.Repository != policyRepo ||
		got.You != (roles{Login: "anyone"}) || f.tokens[0] != "tok-anyone" {
		t.Fatalf("%d %s %q", code, body, f.tokens)
	}
	if code, _ := getPolicy(t, e, "/api/policy/repositories/Smana/elsewhere", header("anyone")); code != http.StatusNotFound {
		t.Fatalf("%d", code)
	}
	if code, _ := getPolicy(t, e, "/api/policy/repositories", header("anyone", "X-Test-Kind", "system")); code != http.StatusForbidden {
		t.Fatalf("a machine reads: %d", code)
	}
}

func promote(t *testing.T, e env, user string, body any) (int, string) {
	t.Helper()
	return sendJSON(t, e, http.MethodPost, "/api/policy/promotions", web(user), body)
}

// MP7 server side: a maintainer's request is recorded on the evidence read again here; anyone
// else, a short count, or a class with no proposal is refused, and nothing is recorded.
func TestPromotionRequest(t *testing.T) {
	req := map[string]string{"repository": policyRepo, "class": "docs-links"}
	for name, tc := range map[string]struct {
		user   string
		clean  int
		bad    int
		drill  string
		body   any
		code   int
		reason string
	}{
		"a maintainer, eligible": {"maint", 20, 0, evidence.DrillPassed, req, http.StatusCreated, ""},
		// MR4: a class at evidence low needs its own 5, not the report's 20.
		"low evidence, five": {"maint", 5, 0, evidence.DrillPassed, req, http.StatusCreated, ""},
		"low evidence, four": {"maint", 4, 0, evidence.DrillPassed, req, http.StatusConflict, "not_eligible"},
		"a reader":           {"anyone", 20, 0, evidence.DrillPassed, req, http.StatusForbidden, "not_a_maintainer"},
		"nineteen":           {"maint", 19, 0, evidence.DrillPassed, req, http.StatusConflict, "not_eligible"},
		"a wrong call before the count restarted": {"maint", 30, 1, evidence.DrillPassed, req, http.StatusCreated, ""},
		"no drill":                             {"maint", 30, 0, evidence.DrillOpen, req, http.StatusConflict, "not_eligible"},
		"a history that may hide a wrong call": {"maint", 30, 0, evidence.DrillPassed, req, http.StatusConflict, "history_unread"},
		"refused once live":                    {"maint", 30, 0, evidence.DrillPassed, req, http.StatusConflict, "needs a rendered proof"},
		"evidence being read":                  {"maint", 30, 0, "", req, http.StatusConflict, "evidence_pending"},
		"a live class":                         {"maint", 30, 0, evidence.DrillPassed, map[string]string{"repository": policyRepo, "class": "revert"}, http.StatusConflict, "not_promotable"},
		"no such class":                        {"maint", 30, 0, evidence.DrillPassed, map[string]string{"repository": policyRepo, "class": "nope"}, http.StatusNotFound, "no_such_class"},
		"another repository":                   {"maint", 30, 0, evidence.DrillPassed, map[string]string{"repository": "Smana/other", "class": "docs-links"}, http.StatusNotFound, "not_found"},
		"an unknown field":                     {"maint", 30, 0, evidence.DrillPassed, `{"repository":"Smana/maku","class":"docs-links","mode":"live"}`, http.StatusBadRequest, "bad_json"},
		"an unbounded body":                    {"maint", 30, 0, evidence.DrillPassed, `{"repository":"` + strings.Repeat("a", 9<<10) + `"}`, http.StatusBadRequest, "bad_json"},
	} {
		t.Run(name, func(t *testing.T) {
			f, m := newPolicy(tc.clean)
			f.bad, f.drill = tc.bad, tc.drill
			if name == "refused once live" {
				f.refusal = "class docs-links: it needs a rendered proof"
			}
			if strings.HasPrefix(name, "low evidence") {
				f.minimum = 5
			}
			if tc.reason == evidence.BlockUnread {
				f.unread = []int{9}
			}
			e := setup(t, policyOn(f, m))
			code, body := promote(t, e, tc.user, tc.body)
			if code != tc.code || (tc.reason != "" && !strings.Contains(body, tc.reason)) {
				t.Fatalf("%d %s", code, body)
			}
			if (code == http.StatusCreated) != (len(m.promotions) == 1) {
				t.Fatalf("recorded %d", len(m.promotions))
			}
		})
	}
}

// The recorded request carries its evidence, threshold and requester, and the answer is the
// proposal the maintainer submits; a second open request of the class is refused; the maintainer
// then names their pull request. The counter has one series per change.
func TestPromotionRecordsTheEvidenceAndMoves(t *testing.T) {
	f, m := newPolicy(20)
	e := setup(t, policyOn(f, m))
	code, body := promote(t, e, "maint", map[string]string{"repository": policyRepo, "class": "docs-links"})
	var out struct {
		Promotion store.Promotion   `json:"promotion"`
		Proposal  evidence.Proposal `json:"proposal"`
	}
	if code != http.StatusCreated || json.Unmarshal([]byte(body), &out) != nil || out.Promotion.RequestedBy != "maint" ||
		out.Promotion.Threshold != 20 || !strings.Contains(string(out.Promotion.Evidence), `"clean":20`) || out.Proposal.Line != 6 {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := promote(t, e, "maint", map[string]string{"repository": policyRepo, "class": "docs-links"}); code != http.StatusConflict ||
		!strings.Contains(body, "promotion_open") {
		t.Fatalf("%d %s", code, body)
	}
	path := "/api/policy/promotions/" + out.Promotion.ID
	if code, _ := sendJSON(t, e, http.MethodPost, path, web("anyone"), map[string]any{"state": "pr_opened", "pullRequest": 12}); code != http.StatusForbidden {
		t.Fatalf("a reader moved it: %d", code)
	}
	if code, _ := sendJSON(t, e, http.MethodPost, path, web("maint"), map[string]any{"state": "requested"}); code != http.StatusBadRequest {
		t.Fatalf("back to requested: %d", code)
	}
	if code, body := sendJSON(t, e, http.MethodPost, path, web("maint"), map[string]any{"state": "pr_opened", "pullRequest": 12}); code != http.StatusOK ||
		!strings.Contains(body, `"pullRequest":12`) {
		t.Fatalf("%d %s", code, body)
	}
	scraped := scrape(t, e)
	for _, change := range []string{"promotion_pr_opened"} {
		if !strings.Contains(scraped, `maku_rooms_policy_changes_total{change="`+change+`",class="docs-links",repository="Smana/maku"} 2`) {
			t.Errorf("%s uncounted", change)
		}
	}
}

// MP7's exception: a maintainer asks below the minimum with a justification, an operator alone
// decides it, once, and the approved exception carries a promotion at its own minimum.
func TestExceptionIsAnOperatorsDecision(t *testing.T) {
	f, m := newPolicy(12)
	e := setup(t, policyOn(f, m))
	ask := map[string]any{"repository": policyRepo, "class": "docs-links", "minimum": 10, "justification": "a narrow class: ten clean decisions bound it"}
	if code, body := sendJSON(t, e, http.MethodPost, "/api/policy/exceptions", web("maint"),
		map[string]any{"repository": policyRepo, "class": "docs-links", "minimum": 20, "justification": ask["justification"]}); code != http.StatusBadRequest ||
		!strings.Contains(body, "minimum_not_below") {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := sendJSON(t, e, http.MethodPost, "/api/policy/exceptions", web("anyone"), ask); code != http.StatusForbidden {
		t.Fatalf("a reader asked: %d", code)
	}
	code, body := sendJSON(t, e, http.MethodPost, "/api/policy/exceptions", web("maint"), ask)
	var exc store.Exception
	if code != http.StatusCreated || json.Unmarshal([]byte(body), &exc) != nil || exc.RequestedBy != "maint" {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := promote(t, e, "maint", map[string]string{"repository": policyRepo, "class": "docs-links", "exceptionId": exc.ID}); code != http.StatusConflict ||
		!strings.Contains(body, "exception_unusable") {
		t.Fatalf("a requested exception carried it: %d %s", code, body)
	}
	path := "/api/policy/exceptions/" + exc.ID
	if code, _ := sendJSON(t, e, http.MethodPost, path, web("maint"), map[string]string{"decision": "approved"}); code != http.StatusForbidden {
		t.Fatalf("a maintainer approved: %d", code)
	}
	if code, body := sendJSON(t, e, http.MethodPost, path, web("ops"), map[string]string{"decision": "approved", "note": "ok for the canary"}); code != http.StatusOK ||
		!strings.Contains(body, `"decidedBy":"ops"`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := sendJSON(t, e, http.MethodPost, path, web("ops"), map[string]string{"decision": "refused"}); code != http.StatusConflict {
		t.Fatalf("decided twice: %d", code)
	}
	code, body = promote(t, e, "maint", map[string]string{"repository": policyRepo, "class": "docs-links", "exceptionId": exc.ID})
	if code != http.StatusCreated || !strings.Contains(body, `"threshold":10`) || !strings.Contains(body, `"exceptionId":"`+exc.ID+`"`) {
		t.Fatalf("%d %s", code, body)
	}
}

// MP17, one row per role per handler: anyone who reads the repository views; a maintainer
// (write) previews, gets the edit link, requests and moves promotions and asks for exceptions;
// an operator decides exceptions; a machine and an anonymous caller do nothing.
func TestPolicyHandlersByRole(t *testing.T) {
	type route struct{ method, path, body string }
	routes := map[string]route{
		"repositories":     {http.MethodGet, "/api/policy/repositories", ""},
		"repository":       {http.MethodGet, "/api/policy/repositories/Smana/maku", ""},
		"decisions":        {http.MethodGet, "/api/policy/repositories/Smana/maku/decisions/12", ""},
		"recent decisions": {http.MethodGet, "/api/policy/repositories/Smana/maku/decisions?since=2026-11-01", ""},
		"settings":         {http.MethodGet, "/settings/merge-policies/Smana/maku", ""},
		"preview":          {http.MethodPost, "/api/policy/repositories/Smana/maku/preview", `{"file":"factory: aws-0\n"}`},
		"promote":          {http.MethodPost, "/api/policy/promotions", `{"repository":"Smana/maku","class":"docs-links"}`},
		"move":             {http.MethodPost, "/api/policy/promotions/pppppppp", `{"state":"pr_opened","pullRequest":12}`},
		"ask exception":    {http.MethodPost, "/api/policy/exceptions", `{"repository":"Smana/maku","class":"docs-links","minimum":10,"justification":"a narrow class: ten clean decisions bound it"}`},
		"decide exception": {http.MethodPost, "/api/policy/exceptions/xxxxxxxx", `{"decision":"approved"}`},
	}
	ok := func(code int) map[string]int {
		return map[string]int{"repositories": 200, "repository": 200, "decisions": 200, "recent decisions": 200, "settings": 200, "preview": code,
			"promote": code, "move": code, "ask exception": code, "decide exception": 403}
	}
	maint := ok(200)
	maint["promote"], maint["ask exception"] = 201, 201
	ops := ok(403)
	ops["decide exception"] = 200
	refused := func(code int) map[string]int {
		m := map[string]int{}
		for n := range routes {
			m[n] = code
		}
		m["settings"] = 200 // the page loads; every call it makes is refused
		return m
	}
	machine := web("bot")
	machine.Set("X-Test-Kind", "system")
	for role, want := range map[string]struct {
		h     http.Header
		codes map[string]int
	}{
		"reader":     {web("anyone"), ok(403)},
		"maintainer": {web("maint"), maint},
		"operator":   {web("ops"), ops},
		"machine":    {machine, refused(403)},
		"anonymous":  {http.Header{"Origin": {publicURL}, "Content-Type": {"application/json"}}, refused(401)},
	} {
		for name, rt := range routes {
			t.Run(role+" "+name, func(t *testing.T) {
				f, m := newPolicy(20)
				m.promotions["pppppppp"] = store.Promotion{ID: "pppppppp", Repository: policyRepo, Class: "revert", State: store.PromotionRequested}
				m.exceptions["xxxxxxxx"] = store.Exception{ID: "xxxxxxxx", Repository: policyRepo, Class: "docs-links", Minimum: 10, State: store.ExceptionRequested}
				e := setup(t, policyOn(f, m))
				var body any = ""
				if rt.body != "" {
					body = rt.body
				}
				code, out := sendJSON(t, e, rt.method, rt.path, want.h, body)
				if code != want.codes[name] {
					t.Fatalf("%d %s, want %d", code, out, want.codes[name])
				}
			})
		}
	}
}

// Profile choice at intake, stage 1: the repository page carries what the factory's catalogue says
// the repository offers, read with the caller's own token, so each class card can show its profiles;
// a catalogue that cannot be read leaves the page whole, with catalogue null.
func TestPolicyRepositoryCarriesCatalogue(t *testing.T) {
	f, m := newPolicy(20)
	src := &fakeFactoryCatalogue{}
	e := setup(t, policyOn(f, m), withCatalogue(src))
	code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku", header("anyone"))
	var got struct {
		Report    evidence.Report      `json:"report"`
		Catalogue *catalogue.Catalogue `json:"catalogue"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil || got.Catalogue == nil ||
		len(got.Catalogue.Classes) != 2 || got.Catalogue.Evaluation.Mode != "observe" || !got.Catalogue.Profiles["review-frontier"].Offered ||
		!strings.Contains(body, `"stages":[{"role":"implementer","judge":"evidence","rounds":2},{"role":"reviewer","rounds":2}]`) {
		t.Fatalf("%d %s", code, body)
	}
	if len(src.asked) != 1 || src.asked[0] != "Smana/maku|" {
		t.Fatalf("asked %q: the catalogue is read for the caller, with no onBehalfOf", src.asked)
	}

	t.Run("an unreadable catalogue leaves the page whole", func(t *testing.T) {
		down := &fakeFactoryCatalogue{byRepo: map[string]error{"Smana/maku": errors.New("factory down")}}
		e := setup(t, policyOn(f, m), withCatalogue(down))
		code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku", header("anyone"))
		var got struct {
			Report    evidence.Report `json:"report"`
			Catalogue json.RawMessage `json:"catalogue"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil || got.Report.Repository != policyRepo || string(got.Catalogue) != "null" {
			t.Fatalf("%d %s", code, body)
		}
	})
	t.Run("no reader wired is the same", func(t *testing.T) {
		e := setup(t, policyOn(f, m))
		code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku", header("anyone"))
		if code != http.StatusOK || !strings.Contains(body, `"catalogue":null`) {
			t.Fatalf("%d %s", code, body)
		}
	})
}

// B16: the broker forwards the policy pages' reads and previews with the caller's own token, and
// the factory's 404 for an unknown policy reaches the page as it is.
func TestPoliciesForwardWithTheCallersToken(t *testing.T) {
	f, m := newPolicy(20)
	e := setup(t, policyOn(f, m))
	code, body := getPolicy(t, e, "/api/policy/policies", header("anyone"))
	if code != http.StatusOK || !strings.Contains(body, `"name":"dead-links"`) || f.tokens[len(f.tokens)-1] != "tok-anyone" {
		t.Fatalf("%d %s %q", code, body, f.tokens)
	}
	if code, body := getPolicy(t, e, "/api/policy/policies/dead-links", header("anyone")); code != http.StatusOK || !strings.Contains(body, `"generation":4`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := getPolicy(t, e, "/api/policy/policies/nope", header("anyone")); code != http.StatusNotFound || !strings.Contains(body, "not_found") {
		t.Fatalf("an unknown policy: %d %s", code, body)
	}
	if code, body := sendJSON(t, e, http.MethodPost, "/api/policy/policies/dead-links/preview", header("anyone"), map[string]any{"spec": map[string]any{"maxPerDay": 2}}); code != http.StatusOK ||
		!strings.Contains(body, "mergepolicy-dead-links.yaml") {
		t.Fatalf("policy preview: %d %s", code, body)
	}
	// A binding edit is a maintainer's, as a file edit is.
	bindings := map[string]any{"kind": "binding", "bindings": []map[string]string{{"name": "docs-links", "mode": "live"}}}
	if code, body := sendJSON(t, e, http.MethodPost, "/api/policy/repositories/Smana/maku/preview", header("maint"), bindings); code != http.StatusOK ||
		!strings.Contains(body, "repository-maku.yaml") || f.tokens[len(f.tokens)-1] != "tok-maint" {
		t.Fatalf("binding preview: %d %s", code, body)
	}
	if code, _ := sendJSON(t, e, http.MethodPost, "/api/policy/repositories/Smana/maku/preview", header("anyone"), bindings); code != http.StatusForbidden {
		t.Fatalf("a reader previews a binding edit: %d", code)
	}
	backtest := map[string]any{"kind": "policy", "policy": "docs-links", "spec": map[string]any{"maxPerDay": 2}, "since": "2026-11-01"}
	if code, body := sendJSON(t, e, http.MethodPost, "/api/policy/repositories/Smana/maku/backtest", header("maint"), backtest); code != http.StatusOK ||
		!strings.Contains(body, `"pullRequest":42`) || !strings.Contains(body, `"since":"2026-11-01"`) || f.tokens[len(f.tokens)-1] != "tok-maint" {
		t.Fatalf("policy backtest: %d %s", code, body)
	}
	// Review of #546: an unknown kind is refused here, as the factory refuses it.
	if code, body := sendJSON(t, e, http.MethodPost, "/api/policy/repositories/Smana/maku/preview", header("maint"), map[string]any{"kind": "other"}); code != http.StatusBadRequest ||
		!strings.Contains(body, "kind_unknown") {
		t.Fatalf("an unknown kind: %d %s", code, body)
	}
}

// SEC-H7 (P18): every mutating policy route requires the web UI's session, a matching Origin and
// application/json Content-Type; a maku CLI bearer, missing/foreign Origin or wrong Content-Type
// is refused without touching the store.
func TestPolicyWritesRequireWebSessionOriginJSON(t *testing.T) {
	type route struct {
		path string
		user string
		body any
	}
	routes := map[string]route{
		"request promotion": {"/api/policy/promotions", "maint", map[string]string{"repository": policyRepo, "class": "docs-links"}},
		"move promotion":    {"/api/policy/promotions/pppppppp", "maint", map[string]any{"state": "pr_opened", "pullRequest": 12}},
		"request exception": {"/api/policy/exceptions", "maint", map[string]any{"repository": policyRepo, "class": "docs-links", "minimum": 10, "justification": "a narrow class: ten clean decisions bound it"}},
		"decide exception":  {"/api/policy/exceptions/xxxxxxxx", "ops", map[string]string{"decision": "approved"}},
	}
	for rname, rt := range routes {
		maku := web(rt.user)
		maku.Set("X-Test-Client", "maku")
		noOrigin := web(rt.user)
		noOrigin.Del("Origin")
		foreign := web(rt.user)
		foreign.Set("Origin", "https://evil.test")
		wrongCT := web(rt.user)
		wrongCT.Set("Content-Type", "text/plain")
		noCT := web(rt.user)
		noCT.Del("Content-Type")
		charsetCT := web(rt.user)
		charsetCT.Set("Content-Type", "application/json; charset=utf-8")

		for cname, tc := range map[string]struct {
			h      http.Header
			code   int
			reason string
		}{
			"cli token":       {maku, http.StatusForbidden, "web_only"},
			"missing origin":  {noOrigin, http.StatusForbidden, "cross_origin"},
			"foreign origin":  {foreign, http.StatusForbidden, "cross_origin"},
			"wrong ctype":     {wrongCT, http.StatusUnsupportedMediaType, "unsupported_media_type"},
			"missing ctype":   {noCT, http.StatusUnsupportedMediaType, "unsupported_media_type"},
			"json with param": {charsetCT, http.StatusOK, ""},
		} {
			if rname == "request promotion" && cname == "cli token" {
				tc.code, tc.reason = http.StatusOK, ""
			}
			t.Run(rname+"/"+cname, func(t *testing.T) {
				f, m := newPolicy(20)
				m.promotions["pppppppp"] = store.Promotion{ID: "pppppppp", Repository: policyRepo, Class: "revert", State: store.PromotionRequested}
				m.exceptions["xxxxxxxx"] = store.Exception{ID: "xxxxxxxx", Repository: policyRepo, Class: "docs-links", Minimum: 10, State: store.ExceptionRequested, RequestedBy: "maint"}
				e := setup(t, policyOn(f, m))
				code, body := sendJSON(t, e, http.MethodPost, rt.path, tc.h, rt.body)
				if tc.reason == "" {
					if code != http.StatusOK && code != http.StatusCreated {
						t.Fatalf("%d %s, want 200 or 201", code, body)
					}
					return
				}
				if code != tc.code || !strings.Contains(body, `"`+tc.reason+`"`) {
					t.Fatalf("%d %s, want %d %s", code, body, tc.code, tc.reason)
				}
			})
		}
	}
}

// SEC-H7: an operator who requested an exception cannot approve their own request (case-insensitive).
func TestDecideExceptionRefusesSelfApproval(t *testing.T) {
	f, m := newPolicy(12)
	m.exceptions["selfexc1"] = store.Exception{ID: "selfexc1", Repository: policyRepo, Class: "docs-links", Minimum: 10, State: store.ExceptionRequested, RequestedBy: "Ops"}
	e := setup(t, policyOn(f, m))
	code, body := sendJSON(t, e, http.MethodPost, "/api/policy/exceptions/selfexc1", web("ops"), map[string]string{"decision": "approved"})
	if code != http.StatusForbidden || !strings.Contains(body, `"self_approval"`) {
		t.Fatalf("self-approval: %d %s, want 403 self_approval", code, body)
	}
	if m.exceptions["selfexc1"].State != store.ExceptionRequested {
		t.Fatalf("exception mutated on self-approval: %+v", m.exceptions["selfexc1"])
	}
	// Refusing one's own request is still permitted.
	code, body = sendJSON(t, e, http.MethodPost, "/api/policy/exceptions/selfexc1", web("ops"), map[string]string{"decision": "refused"})
	if code != http.StatusOK || m.exceptions["selfexc1"].State != store.ExceptionRefused {
		t.Fatalf("self-refusal: %d %s", code, body)
	}
}

func TestPromotionRecordsCloseFromFactoryState(t *testing.T) {
	f, m := newPolicy(20)
	m.promotions["pppppppp"] = store.Promotion{ID: "pppppppp", Repository: policyRepo, Class: "docs-links", State: store.PromotionPROpened, PullRequest: 91}
	f.status = promotepkg.Status{PullRequestState: "CLOSED", ServedMode: "shadow"}
	e := setup(t, policyOn(f, m))
	if code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku", header("anyone")); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if got := m.promotions["pppppppp"]; got.State != store.PromotionAbandoned {
		t.Fatalf("an unmerged close did not abandon: %+v", got)
	}
	m.promotions["qqqqqqqq"] = store.Promotion{ID: "qqqqqqqq", Repository: policyRepo, Class: "docs-links", State: store.PromotionPROpened, PullRequest: 92}
	f.status = promotepkg.Status{PullRequestState: "MERGED", ServedMode: "live"}
	if code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku", header("anyone")); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if got := m.promotions["qqqqqqqq"]; got.State != store.PromotionMerged {
		t.Fatalf("a served live binding did not close merged: %+v", got)
	}
	// RP8: a repository-held promotion closes by its intent's state as the factory reads it: a merge
	// the recognizer recognised closes merged, a changed, class_changed or vetoed merge promotes
	// nothing and closes abandoned, so the next request can open; one still open stays.
	for i, tc := range []struct {
		name   string
		status promotepkg.Status
		want   string
	}{
		{"an open pull request that changed stays open", promotepkg.Status{PullRequestState: "OPEN", ServedMode: "shadow", Intent: "changed"}, store.PromotionPROpened},
		{"an open pull request with an open intent stays open", promotepkg.Status{PullRequestState: "OPEN", ServedMode: "shadow", Intent: "open"}, store.PromotionPROpened},
		{"a merge awaiting recognition stays open", promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow", Intent: "open"}, store.PromotionPROpened},
		{"a merged change abandons", promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow", Intent: "changed"}, store.PromotionAbandoned},
		{"a merge whose class changed abandons", promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow", Intent: "class_changed"}, store.PromotionAbandoned},
		{"a vetoed merge abandons", promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow", Intent: "vetoed"}, store.PromotionAbandoned},
		{"a recognised merge closes merged before this replica lifts", promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow", Intent: "recognized"}, store.PromotionMerged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := fmt.Sprintf("rrrrrrr%d", i)
			m.promotions[id] = store.Promotion{ID: id, Repository: policyRepo, Class: "docs-links", State: store.PromotionPROpened, PullRequest: 93 + i}
			f.status = tc.status
			if code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku", header("anyone")); code != http.StatusOK {
				t.Fatalf("%d %s", code, body)
			}
			if got := m.promotions[id]; got.State != tc.want {
				t.Fatalf("state %q, want %q: %+v", got.State, tc.want, got)
			}
			delete(m.promotions, id) // the next case reads only its own record
		})
	}
	// A merged record whose intent the factory no longer holds (absent, or a newer request's for
	// another pull request) can never be recognised: it closes abandoned, decided from the
	// Repository's status, never from the pull request. Not while the pull request is open, nor
	// for a central repository or an unread status, where no intent is expected.
	held := func(intents ...factoryv1.PromotionIntent) *evidence.RepositoryStatusView {
		return &evidence.RepositoryStatusView{Status: factoryv1.RepositoryStatus{Authority: config.ClassAuthorityRepository, Promotions: intents}}
	}
	for i, tc := range []struct {
		name   string
		repo   *evidence.RepositoryStatusView
		status promotepkg.Status
		want   string
	}{
		{"a merge whose intent is gone abandons", held(), promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow"}, store.PromotionAbandoned},
		{"a merge whose intent a newer request replaced abandons",
			held(factoryv1.PromotionIntent{Class: "docs-links", State: factoryv1.PromotionOpen, PullRequest: 999}),
			promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow"}, store.PromotionAbandoned},
		{"another class's intent for the same number does not hold it",
			held(factoryv1.PromotionIntent{Class: "revert", State: factoryv1.PromotionOpen, PullRequest: 110}),
			promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow"}, store.PromotionAbandoned},
		{"an open pull request whose intent is gone stays open", held(), promotepkg.Status{PullRequestState: "OPEN", ServedMode: "shadow"}, store.PromotionPROpened},
		{"a merge served live from the record closes merged", held(), promotepkg.Status{PullRequestState: "MERGED", ServedMode: "live"}, store.PromotionMerged},
		{"a merge whose intent the status still holds stays open",
			held(factoryv1.PromotionIntent{Class: "docs-links", State: factoryv1.PromotionOpen}),
			promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow"}, store.PromotionPROpened},
		{"a merge whose intent awaits its pull request number stays open",
			held(factoryv1.PromotionIntent{Class: "docs-links", State: factoryv1.PromotionOpen, PullRequest: -1}),
			promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow"}, store.PromotionPROpened},
		{"a central repository's merge not yet served stays open",
			&evidence.RepositoryStatusView{Status: factoryv1.RepositoryStatus{Authority: config.ClassAuthorityCentral}},
			promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow"}, store.PromotionPROpened},
		{"an unread Repository status decides nothing", nil, promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow"}, store.PromotionPROpened},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := fmt.Sprintf("ssssssa%d", i)
			number := 110 + i
			m.promotions[id] = store.Promotion{ID: id, Repository: policyRepo, Class: "docs-links", State: store.PromotionPROpened, PullRequest: number}
			f.repoStatus, f.status = tc.repo, tc.status
			if f.repoStatus != nil {
				for j := range f.repoStatus.Status.Promotions {
					switch f.repoStatus.Status.Promotions[j].PullRequest {
					case 0:
						f.repoStatus.Status.Promotions[j].PullRequest = number // the record's own intent
					case -1:
						f.repoStatus.Status.Promotions[j].PullRequest = 0 // Open's second write not yet seen
					}
				}
			}
			if code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku", header("anyone")); code != http.StatusOK {
				t.Fatalf("%d %s", code, body)
			}
			if got := m.promotions[id]; got.State != tc.want {
				t.Fatalf("state %q, want %q: %+v", got.State, tc.want, got)
			}
			delete(m.promotions, id)
		})
	}
}

func TestPolicyDrillAndRefusalCounts(t *testing.T) {
	f, m := newPolicy(20)
	e := setup(t, policyOn(f, m))
	if code, body := sendJSON(t, e, http.MethodPost, "/api/policy/repositories/Smana/maku/drill", web("maint"), map[string]any{"pullRequest": 41}); code != http.StatusOK ||
		!strings.Contains(body, `"number":42`) || !strings.Contains(body, `"url":"https://github.com/Smana/maku/pull/92"`) {
		t.Fatalf("drill: %d %s", code, body)
	}
	wrong := "/api/policy/repositories/Smana/maku/wrong"
	if code, body := sendJSON(t, e, http.MethodPost, wrong, web("maint"), map[string]any{"pullRequest": 41, "reason": "It names the wrong flag."}); code != http.StatusOK ||
		!strings.Contains(body, `"number":41`) || !strings.Contains(body, "It names the wrong flag.") {
		t.Fatalf("wrong: %d %s", code, body)
	}
	if code, body := sendJSON(t, e, http.MethodPost, wrong, web("maint"), map[string]any{"pullRequest": 41}); code != http.StatusBadRequest {
		t.Fatalf("wrong without a reason: %d %s", code, body)
	}
	for name, tc := range map[string]struct {
		h      http.Header
		reason string
		code   int
		says   string
	}{
		"not a maintainer":  {web("anyone"), "r", http.StatusForbidden, "not_a_maintainer"},
		"a foreign origin":  {func() http.Header { h := web("maint"); h.Set("Origin", "https://evil.test"); return h }(), "r", http.StatusForbidden, "cross_origin"},
		"a reason too long": {web("maint"), strings.Repeat("é", narrate.MaxWrongReason+1), http.StatusBadRequest, "reason_too_long"},
	} {
		if code, body := sendJSON(t, e, http.MethodPost, wrong, tc.h, map[string]any{"pullRequest": 41, "reason": tc.reason}); code != tc.code || !strings.Contains(body, tc.says) {
			t.Fatalf("%s: %d %s", name, code, body)
		}
	}
	f.clean = 12
	if code, body := promote(t, e, "maint", map[string]string{"repository": policyRepo, "class": "docs-links"}); code != http.StatusConflict ||
		!strings.Contains(body, `"blockers":["below_minimum"]`) || !strings.Contains(body, `"clean":12`) || !strings.Contains(body, `"minimum":20`) || !strings.Contains(body, `"bad":0`) {
		t.Fatalf("refusal counts: %d %s", code, body)
	}
}

type failAuditRecords struct {
	*memRecords
	auditCalls int
}

func (f *failAuditRecords) PolicyAudit(ctx context.Context, repository string) ([]store.Promotion, []store.Exception, error) {
	f.auditCalls++
	return f.memRecords.PolicyAudit(ctx, repository)
}

func TestPolicyRepositorySummarySkipsAuditRolesAndCatalogue(t *testing.T) {
	f, base := newPolicy(20)
	recs := &failAuditRecords{memRecords: base}
	cat := &fakeFactoryCatalogue{}
	e := setup(t, policyOn(f, base), withCatalogue(cat), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Policy.Records = recs
	})

	code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku?summary=1", header("anyone"))
	if code != http.StatusOK {
		t.Fatalf("summary = %d %s", code, body)
	}
	var got struct {
		Repository string          `json:"repository"`
		Report     evidence.Report `json:"report"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode summary: %v (%s)", err, body)
	}
	if got.Repository != policyRepo || got.Report.Repository != policyRepo || len(got.Report.Classes) != 2 {
		t.Fatalf("unexpected summary: %+v", got)
	}
	if recs.auditCalls != 0 {
		t.Fatalf("PolicyAudit called %d times on ?summary=1, want 0", recs.auditCalls)
	}
	if len(cat.asked) != 0 {
		t.Fatalf("Catalogue called %d times on ?summary=1, want 0", len(cat.asked))
	}
	if strings.Contains(body, `"promotions"`) || strings.Contains(body, `"catalogue"`) {
		t.Fatalf("summary included full fields: %s", body)
	}
}

// RP12: a repository-held promotion answers its pull request, its kind and its head, with no command.
func TestPromotionForwardsTheFactorysAnswer(t *testing.T) {
	f, m := newPolicy(20)
	f.promoted = promotepkg.Result{PullRequest: 93, PullRequestURL: "https://github.com/Smana/maku/pull/93", Branch: "factory/promote-docs-links-ba5e000",
		Kind: "raise", Head: "c0ffee0000000000000000000000000000000000", Proposal: evidence.Proposal{Path: repopath.OldFile, Line: 4, File: "factory: aws-0\n"}}
	e := setup(t, policyOn(f, m))
	code, body := promote(t, e, "maint", map[string]string{"repository": policyRepo, "class": "docs-links"})
	if code != http.StatusCreated || !strings.Contains(body, `"pullRequestURL":"https://github.com/Smana/maku/pull/93"`) ||
		!strings.Contains(body, `"kind":"raise"`) || !strings.Contains(body, `"head":"c0ffee0000000000000000000000000000000000"`) ||
		strings.Contains(body, `"command"`) {
		t.Fatalf("%d %s", code, body)
	}
}

// RP5, RP12: the factory's promotion refusals reach the page in its own words, a not_eligible with
// its blockers; its auth and plumbing refusals, and anything unexpected, read promotion_unavailable,
// with the factory's code logged.
func TestPromotionForwardsOnlyThePromotionRefusals(t *testing.T) {
	refused := func(status int, reason string, blockers ...string) error {
		return runrequest.ErrRefused{Status: status, Reason: reason, Blockers: blockers}
	}
	unavailable := `{"error":"promotion_unavailable"}`
	for name, tc := range map[string]struct {
		err    error
		code   int
		body   string
		logged string
	}{
		"policy_moving is forwarded":           {refused(http.StatusConflict, "policy_moving"), http.StatusConflict, `{"error":"policy_moving"}`, ""},
		"no_write_connection is forwarded":     {refused(http.StatusServiceUnavailable, "no_write_connection"), http.StatusServiceUnavailable, `{"error":"no_write_connection"}`, ""},
		"promotion_superseded is forwarded":    {refused(http.StatusConflict, "promotion_superseded"), http.StatusConflict, `{"error":"promotion_superseded"}`, ""},
		"promotion_branch_exists is forwarded": {refused(http.StatusConflict, "promotion_branch_exists"), http.StatusConflict, `{"error":"promotion_branch_exists"}`, ""},
		"no_repository_object is forwarded":    {refused(http.StatusServiceUnavailable, "no_repository_object"), http.StatusServiceUnavailable, `{"error":"no_repository_object"}`, ""},
		"requester_too_long is forwarded":      {refused(http.StatusBadRequest, "requester_too_long"), http.StatusBadRequest, `{"error":"requester_too_long"}`, ""},
		"not_promotable is forwarded":          {refused(http.StatusConflict, "not_promotable"), http.StatusConflict, `{"error":"not_promotable"}`, ""},
		"evidence_pending is forwarded":        {refused(http.StatusConflict, "evidence_pending"), http.StatusConflict, `{"error":"evidence_pending"}`, ""},
		"the factory's promotion_unavailable is forwarded": {refused(http.StatusServiceUnavailable, "promotion_unavailable"),
			http.StatusServiceUnavailable, unavailable, ""},
		"not_eligible is forwarded with its blockers": {refused(http.StatusConflict, "not_eligible", "below_minimum", "no_drill"),
			http.StatusConflict, `{"blockers":["below_minimum","no_drill"],"error":"not_eligible"}`, ""},
		"unauthenticated reads promotion_unavailable":    {refused(http.StatusUnauthorized, "unauthenticated"), http.StatusServiceUnavailable, unavailable, "unauthenticated"},
		"human_only reads promotion_unavailable":         {refused(http.StatusForbidden, "human_only"), http.StatusServiceUnavailable, unavailable, "human_only"},
		"not_a_maintainer reads promotion_unavailable":   {refused(http.StatusForbidden, "not_a_maintainer"), http.StatusServiceUnavailable, unavailable, "not_a_maintainer"},
		"link_unverified reads promotion_unavailable":    {refused(http.StatusServiceUnavailable, "link_unverified"), http.StatusServiceUnavailable, unavailable, "link_unverified"},
		"an unreadable code reads promotion_unavailable": {refused(http.StatusBadGateway, "refused"), http.StatusServiceUnavailable, unavailable, "refused"},
		"an unknown code reads promotion_unavailable, its blockers dropped": {refused(http.StatusConflict, "brand_new_code", "no_drill"),
			http.StatusServiceUnavailable, unavailable, "brand_new_code"},
		"a transport error reads promotion_unavailable": {errors.New("dial tcp: connection refused"), http.StatusServiceUnavailable, unavailable, "transport"},
	} {
		t.Run(name, func(t *testing.T) {
			f, m := newPolicy(20)
			f.promoteErr = tc.err
			var logs syncBuffer
			e := setup(t, policyOn(f, m), func(s *Server, _ *fanout.Hub, _ *hubView) {
				s.Logger = slog.New(slog.NewTextHandler(&logs, nil))
			})
			code, body := promote(t, e, "maint", map[string]string{"repository": policyRepo, "class": "docs-links"})
			if code != tc.code || strings.TrimSpace(body) != tc.body {
				t.Fatalf("%d %s (want %d %s)", code, body, tc.code, tc.body)
			}
			if tc.logged != "" && !strings.Contains(logs.String(), "code="+tc.logged) {
				t.Fatalf("the factory's code is not logged: %s", logs.String())
			}
			if strings.Contains(logs.String(), "connection refused") {
				t.Fatalf("an error's text is logged: %s", logs.String())
			}
		})
	}
}

// A drill writes on GitHub as the merger: it takes the CLI and this broker's own page, never the MCP
// client nor another site's page.
func TestPolicyDrillRefusesTheMCPClientAndForeignPages(t *testing.T) {
	with := func(kv ...string) http.Header {
		h := web("maint")
		for i := 0; i+1 < len(kv); i += 2 {
			h.Set(kv[i], kv[i+1])
		}
		return h
	}
	cli := with("X-Test-Client", "maku")
	cli.Del("Origin")
	for name, tc := range map[string]struct {
		h    http.Header
		code int
		says string
	}{
		"the page":         {with(), http.StatusOK, `"number":42`},
		"the CLI":          {cli, http.StatusOK, `"number":42`},
		"the MCP client":   {with("X-Test-Client", "maku-mcp"), http.StatusForbidden, "mcp_no_approval"},
		"a foreign origin": {with("Origin", "https://evil.test"), http.StatusForbidden, "cross_origin"},
		"a form post":      {with("Content-Type", "text/plain"), http.StatusUnsupportedMediaType, "unsupported_media_type"},
	} {
		t.Run(name, func(t *testing.T) {
			f, m := newPolicy(20)
			e := setup(t, policyOn(f, m), func(s *Server, _ *fanout.Hub, _ *hubView) {
				s.MCPDirect, s.MCPClient = true, func() string { return "maku-mcp" }
			})
			code, body := sendJSON(t, e, http.MethodPost, "/api/policy/repositories/Smana/maku/drill", tc.h, map[string]any{"pullRequest": 41})
			if code != tc.code || !strings.Contains(body, tc.says) {
				t.Fatalf("%d %s", code, body)
			}
		})
	}
}

func TestForwardedLogsUnderlyingErrorOn503(t *testing.T) {
	var buf bytes.Buffer
	s := &Server{Logger: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))}
	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/policy/repositories/Smana/cloud-native-ref", nil)
	cause := fmt.Errorf("runrequest: factory: %w: over 65536 bytes", httpx.ErrBodyTooLarge)

	if ok := s.forwarded(w, req, "Smana/cloud-native-ref", cause); ok {
		t.Fatal("expected forwarded to return false")
	}
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"evidence_unavailable"`) {
		t.Fatalf("got %d %q, want 503 evidence_unavailable", w.Code, w.Body.String())
	}
	logged := buf.String()
	for _, want := range []string{"WARN", "Smana/cloud-native-ref", "response body too large", "/api/policy/repositories/Smana/cloud-native-ref"} {
		if !strings.Contains(logged, want) {
			t.Errorf("log %q missing %q", logged, want)
		}
	}
}
