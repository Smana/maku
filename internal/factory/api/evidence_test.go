// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/repopath"
)

type fakeEvidence struct {
	asked []string
	err   error
}

func (f *fakeEvidence) Report(_ context.Context, repository string) (evidence.Report, error) {
	f.asked = append(f.asked, repository)
	return evidence.Report{Repository: repository, Minimum: 20}, f.err
}

// readAccess reads by principal: "human:291" reads coordPrimary only.
type readAccess struct{ coordAccess }

func (readAccess) CanRead(_ context.Context, p authn.Principal, repository string) (bool, error) {
	if p.ID == "human:9" {
		return false, errors.New("github down")
	}
	return (p.ID == "human:291" || p.ID == "human:5") && repository == coordPrimary, nil
}

type fakeEditor struct {
	wrongs                                  int
	previews, timelines, recents, backtests int
	backtestErr                             error
	drillErr                                error
	promoteErr                              error
	promotedBy                              string
}

func (f *fakeEditor) Preview(context.Context, string, string) (any, error) {
	f.previews++
	return map[string]any{"valid": true, "kind": "file"}, nil
}

func (f *fakeEditor) PreviewBindings(context.Context, string, []config.Binding) (any, error) {
	f.previews++
	return map[string]any{"valid": true, "kind": "binding"}, nil
}

func (f *fakeEditor) PreviewPolicy(context.Context, string, config.PolicySpec, func(string) bool) (any, error) {
	f.previews++
	return map[string]any{"valid": true, "kind": "policy"}, nil
}

func (f *fakeEditor) Timeline(_ context.Context, repo string, pr int) (any, error) {
	f.timelines++
	return map[string]any{"repository": repo, "pullRequest": pr}, nil
}

func (f *fakeEditor) Recent(_ context.Context, repo, since string) (any, error) {
	f.recents++
	return map[string]any{"repository": repo, "since": since}, nil
}

func (f *fakeEditor) Backtest(_ context.Context, repo, _, _ string, _ []config.Binding, _ string, _ *config.PolicySpec, since string) (any, error) {
	f.backtests++
	if f.backtestErr != nil {
		return nil, f.backtestErr
	}
	return map[string]any{"valid": true, "repository": repo, "since": since}, nil
}

func (f *fakeEditor) Promote(_ context.Context, repo, class, requestedBy string, _ int) (any, error) {
	f.promotedBy = requestedBy
	if f.promoteErr != nil {
		return nil, f.promoteErr
	}
	return map[string]any{"repository": repo, "class": class, "pullRequest": 42, "pullRequestURL": "https://github.com/example/repo/pull/42"}, nil
}

func (f *fakeEditor) PromotionStatus(_ context.Context, _, _ string, _ int) (any, error) {
	return map[string]any{"pullRequestState": "CLOSED", "servedMode": "shadow"}, nil
}

func (f *fakeEditor) Wrong(_ context.Context, repo string, number int, reason string) (any, error) {
	f.wrongs++
	if f.drillErr != nil {
		return nil, f.drillErr
	}
	return map[string]any{"number": number, "url": "https://github.com/" + repo + "/pull/41", "reason": reason}, nil
}

func (f *fakeEditor) Drill(_ context.Context, repo string, number int) (any, error) {
	if f.drillErr != nil {
		return nil, f.drillErr
	}
	return map[string]any{"repository": repo, "pullRequest": number, "url": "https://github.com/example/repo/pull/43"}, nil
}

// managed is stage manage when on, else read: the stage below promotion.
func managed(on bool) config.PolicyManagement {
	if on {
		return config.PolicyManagement{Stage: config.StageManage}
	}
	return config.PolicyManagement{Stage: config.StageRead}
}

func evidenceServer(on bool) (*Server, *fakeEvidence) {
	f := &fakeEvidence{}
	return &Server{
		Auth: byToken{"human": coordHuman, "reader": coordReader, "slack": coordSlack,
			"flaky":      authn.Principal{Kind: coordHuman.Kind, ID: "human:9", Sub: "9"},
			"onlyreader": authn.Principal{Kind: coordHuman.Kind, ID: "human:5", Sub: "5"},
			"system":     authn.Principal{Kind: envelope.ActorSystem, ID: "system:broker", Sub: "system:serviceaccount:agent-system:broker"}},
		Cfg: &config.Config{PolicyManagement: managed(on),
			Repositories: []config.Repository{{Name: coordPrimary}, {Name: coordOther}}},
		Access: readAccess{coordAccess{principals: map[string]bool{"human:291|" + coordPrimary: true}}}, Evidence: f, Editor: &fakeEditor{},
	}, f
}

func getAs(h http.Handler, token, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// Stage 6: a reader of the repository on GitHub reads its evidence; anyone else, a machine, or an
// unconfigured repository reads nothing, and off the route does not exist.
func TestPolicyEvidenceIsForReadersOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		on           bool
		token, query string
		code         int
	}{
		"a reader":                    {true, "human", "?repository=" + coordPrimary, http.StatusOK},
		"off: no route":               {false, "human", "?repository=" + coordPrimary, http.StatusNotFound},
		"not a reader":                {true, "reader", "?repository=" + coordPrimary, http.StatusNotFound},
		"another repository":          {true, "human", "?repository=" + coordOther, http.StatusNotFound},
		"not configured":              {true, "human", "?repository=Smana/elsewhere", http.StatusNotFound},
		"no repository":               {true, "human", "", http.StatusBadRequest},
		"a sponsored principal":       {true, "slack", "?repository=" + coordPrimary, http.StatusForbidden},
		"a system principal with sub": {true, "system", "?repository=" + coordPrimary, http.StatusForbidden},
		"unauthenticated":             {true, "", "?repository=" + coordPrimary, http.StatusUnauthorized},
		"GitHub cannot say who reads": {true, "flaky", "?repository=" + coordPrimary, http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			s, f := evidenceServer(tc.on)
			w := getAs(s.Handler(), tc.token, "/v1/policy/evidence"+tc.query)
			if w.Code != tc.code {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			if (tc.code == http.StatusOK) != (len(f.asked) == 1) {
				t.Fatalf("read the evidence: %q", f.asked)
			}
		})
	}
}

func TestPolicyEvidenceAnswersTheReport(t *testing.T) {
	s, f := evidenceServer(true)
	w := getAs(s.Handler(), "human", "/v1/policy/evidence?repository="+coordPrimary)
	var r evidence.Report
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || r.Repository != coordPrimary || r.Minimum != 20 {
		t.Fatalf("%s %v", w.Body, err)
	}
	f.err = errors.New("github down")
	s.Evidence = f
	if w := getAs(s.Handler(), "human", "/v1/policy/evidence?repository="+coordPrimary); w.Code != http.StatusServiceUnavailable ||
		w.Body.String() != "{\"error\":\"evidence_unavailable\"}\n" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

// The repositories a caller may read, for the settings index.
func TestPolicyRepositoriesListsWhatTheCallerReads(t *testing.T) {
	s, _ := evidenceServer(true)
	w := getAs(s.Handler(), "human", "/v1/policy/repositories")
	if w.Code != http.StatusOK || w.Body.String() != "{\"maintains\":[],\"repositories\":[\""+coordPrimary+"\"]}\n" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := getAs(s.Handler(), "reader", "/v1/policy/repositories"); w.Body.String() != "{\"maintains\":[],\"repositories\":[]}\n" {
		t.Fatalf("%s", w.Body)
	}
}

// Developer review gap 10: the settings gear is a maintainer's, so the list says which of the
// repositories the caller reads they maintain.
func TestPolicyRepositoriesSaysWhichTheCallerMaintains(t *testing.T) {
	s, _ := evidenceServer(true)
	s.Logins = coordLogins{"291": "Smana"}
	s.Cfg.Current().Repositories[0].Maintainers = []string{"smana"}
	w := getAs(s.Handler(), "human", "/v1/policy/repositories")
	if w.Body.String() != "{\"maintains\":[\""+coordPrimary+"\"],\"repositories\":[\""+coordPrimary+"\"]}\n" {
		t.Fatalf("%s", w.Body)
	}
}

// Stage 6, one row per role per handler: readers read evidence, repositories and timelines;
// only a maintainer previews a policy; nobody else reaches the editor; off, no route exists.
func TestPolicyHandlersByRole(t *testing.T) {
	preview := `{"repository":"` + coordPrimary + `","file":"factory: aws-0\n"}`
	routes := map[string]struct{ method, path, body string }{
		"evidence":  {http.MethodGet, "/v1/policy/evidence?repository=" + coordPrimary, ""},
		"repos":     {http.MethodGet, "/v1/policy/repositories", ""},
		"decisions": {http.MethodGet, "/v1/policy/decisions?repository=" + coordPrimary + "&pr=12", ""},
		"preview":   {http.MethodPost, "/v1/policy/preview", preview},
	}
	want := map[string]map[string]int{
		"human":      {"evidence": 200, "repos": 200, "decisions": 200, "preview": 200},
		"onlyreader": {"evidence": 200, "repos": 200, "decisions": 200, "preview": 403},
		"reader":     {"evidence": 404, "repos": 200, "decisions": 404, "preview": 404},
		"slack":      {"evidence": 403, "repos": 403, "decisions": 403, "preview": 403},
		"system":     {"evidence": 403, "repos": 403, "decisions": 403, "preview": 403},
		"":           {"evidence": 401, "repos": 401, "decisions": 401, "preview": 401},
	}
	for role, codes := range want {
		for name, rt := range routes {
			t.Run(role+" "+name, func(t *testing.T) {
				for _, on := range []bool{true, false} {
					s, _ := evidenceServer(on)
					req := httptest.NewRequestWithContext(context.Background(), rt.method, rt.path, strings.NewReader(rt.body))
					if role != "" {
						req.Header.Set("Authorization", "Bearer "+role)
					}
					w := httptest.NewRecorder()
					s.Handler().ServeHTTP(w, req)
					code := codes[name]
					if !on {
						code = http.StatusNotFound
					}
					if w.Code != code {
						t.Fatalf("on=%v: %d %s, want %d", on, w.Code, w.Body, code)
					}
				}
			})
		}
	}
}

// hangingSearch answers the policy file at once and holds every search until its context ends.
type hangingSearch struct{}

func (hangingSearch) MergedRecords(ctx context.Context, _ string) ([]evidence.PR, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (hangingSearch) Record(context.Context, int) (evidence.PR, error) { return evidence.PR{}, nil }
func (hangingSearch) BodyVersions(context.Context, int) ([]evidence.BodyVersion, error) {
	return nil, nil
}
func (hangingSearch) CommentVersions(context.Context, string) ([]evidence.BodyVersion, error) {
	return nil, nil
}
func (hangingSearch) ClosedBy(context.Context, int) (string, time.Time, error) {
	return "", time.Time{}, nil
}
func (hangingSearch) Change(context.Context, int) (string, error) { return "", nil }
func (hangingSearch) RevertRecords(ctx context.Context) ([]evidence.Revert, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (hangingSearch) UnmergedRecords(ctx context.Context, _ string) ([]evidence.PR, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (hangingSearch) FenceFile(context.Context) (string, []byte, bool, error) {
	return repopath.OldFile, []byte("factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: shadow}\n  - {name: revert, mode: shadow}\n"), true, nil
}
func (hangingSearch) DefaultBranch(context.Context) (string, error) { return "main", nil }

// The live bug (v0.40.1): the route searched GitHub on the page's request, and a page gave up
// before the searches did. It answers the policy and the classes at once, the evidence pending.
func TestPolicyEvidenceAnswersWhileGitHubSearches(t *testing.T) {
	s, _ := evidenceServer(true)
	s.Evidence = &evidence.Service{Cfg: s.Cfg, Now: time.Now, Deadline: time.Second,
		Sources: func(string) (evidence.Source, bool) { return hangingSearch{}, true }}
	begin := time.Now()
	w := getAs(s.Handler(), "human", "/v1/policy/evidence?repository="+coordPrimary)
	if took := time.Since(begin); took > 500*time.Millisecond {
		t.Fatalf("answered in %s", took)
	}
	var r evidence.Report
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || w.Code != http.StatusOK ||
		r.EvidenceAt != nil || r.Policy == nil {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}
	if strings.Contains(w.Body.String(), `"evidence":`) {
		t.Fatalf("a pending class carries evidence: %s", w.Body)
	}
}

func TestPolicyRecentDecisions(t *testing.T) {
	s, _ := evidenceServer(true)
	w := getAs(s.Handler(), "human", "/v1/policy/decisions?repository="+coordPrimary+"&since=2026-11-01")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"since":"2026-11-01"`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if editor := s.Editor.(*fakeEditor); editor.recents != 1 {
		t.Fatalf("recent reads %d", editor.recents)
	}
	w = getAs(s.Handler(), "human", "/v1/policy/decisions?repository="+coordPrimary+"&since=not-a-date")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid since: %d %s", w.Code, w.Body.String())
	}
}
