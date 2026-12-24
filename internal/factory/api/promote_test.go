// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/go-github/v92/github"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/promote"
)

func TestPromotionAndDrillRoutes(t *testing.T) {
	s := policiesServer(true)
	s.Cfg.Current().Repositories[0].Maintainers = []string{"Smana"}
	s.Logins = coordLogins{"291": "Smana"}
	s.Writers = func(context.Context, string, string) (bool, error) { return true, nil }
	post := func(token, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		return w
	}
	if w := post("human", "/v1/policy/promote", `{"repository":"`+coordPrimary+`","class":"docs"}`); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"pullRequest":42`) {
		t.Fatalf("promote: %d %s", w.Code, w.Body)
	}
	if w := post("onlyreader", "/v1/policy/promote", `{"repository":"`+coordPrimary+`","class":"docs"}`); w.Code != http.StatusForbidden {
		t.Fatalf("reader promotes: %d %s", w.Code, w.Body)
	}
	if w := post("human", "/v1/policy/drill", `{"repository":"`+coordPrimary+`","pullRequest":41}`); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"pullRequest":41`) {
		t.Fatalf("drill: %d %s", w.Code, w.Body)
	}
	if w := post("human", "/v1/policy/wrong", `{"repository":"`+coordPrimary+`","pullRequest":41,"reason":"It names the wrong flag."}`); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"number":41`) || !strings.Contains(w.Body.String(), `"reason":"It names the wrong flag."`) {
		t.Fatalf("wrong: %d %s", w.Code, w.Body)
	}
	if w := post("human", "/v1/policy/wrong", `{"repository":"`+coordPrimary+`","pullRequest":41,"reason":" "}`); w.Code != http.StatusBadRequest {
		t.Fatalf("wrong without a reason: %d %s", w.Code, w.Body)
	}
	if w := post("onlyreader", "/v1/policy/wrong", `{"repository":"`+coordPrimary+`","pullRequest":41,"reason":"x"}`); w.Code != http.StatusForbidden {
		t.Fatalf("a reader calls a merge wrong: %d %s", w.Code, w.Body)
	}
	w := getAs(s.Handler(), "human", "/v1/policy/promotion?repository="+coordPrimary+"&class=docs&pr=42")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"pullRequestState":"CLOSED"`) || !strings.Contains(w.Body.String(), `"servedMode":"shadow"`) {
		t.Fatalf("status: %d %s", w.Code, w.Body)
	}
}

// A drill that opens nothing says why, and the factory logs the cause: it once answered a bare
// drill_unavailable with nothing logged.
func TestDrillRefusalNamesAndLogsItsCause(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   int
		reason string
	}{
		{promote.ErrNotMerged, http.StatusConflict, "drill_not_merged"},
		{promote.ErrNoMerger, http.StatusServiceUnavailable, "drill_no_merger"},
		{promote.ErrNoConnection, http.StatusServiceUnavailable, "drill_no_connection"},
		{errors.New("open the revert of #505: Resource not accessible by integration"), http.StatusBadGateway, "drill_revert_failed"},
	} {
		s := policiesServer(true)
		s.Cfg.Current().Repositories[0].Maintainers = []string{"Smana"}
		s.Logins = coordLogins{"291": "Smana"}
		s.Writers = func(context.Context, string, string) (bool, error) { return true, nil }
		s.Editor.(*fakeEditor).drillErr = tc.err
		var logs bytes.Buffer
		s.Log = slog.New(slog.NewTextHandler(&logs, nil))
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/policy/drill",
			strings.NewReader(`{"repository":"`+coordPrimary+`","pullRequest":505}`))
		req.Header.Set("Authorization", "Bearer human")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), `"`+tc.reason+`"`) {
			t.Errorf("%v: %d %s", tc.err, w.Code, w.Body)
		}
		if !strings.Contains(logs.String(), tc.reason) || !strings.Contains(logs.String(), tc.err.Error()) {
			t.Errorf("%v: not logged: %s", tc.err, logs.String())
		}
	}
}

// RP5, RP12, RP13: a promotion that opens nothing says why, an ineligible class with its blockers in
// the evidence's order, and the factory logs the cause.
func TestPromoteRefusalNamesAndLogsItsCause(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		code int
		body string
	}{
		"a moving policy file is policy_moving": {promote.ErrPolicyMoving, http.StatusConflict, `{"error":"policy_moving"}`},
		"no writer is no_write_connection": {promote.ErrNoWriteConnection, http.StatusServiceUnavailable,
			`{"error":"no_write_connection"}`},
		"an overtaken request, wrapped, is promotion_superseded": {fmt.Errorf("open: %w", promote.ErrPromotionSuperseded),
			http.StatusConflict, `{"error":"promotion_superseded"}`},
		"a leftover branch is promotion_branch_exists": {promote.ErrPromotionBranch, http.StatusConflict,
			`{"error":"promotion_branch_exists"}`},
		"an ineligible class names its blockers": {fmt.Errorf("open: %w", &promote.NotEligibleError{Blockers: []string{"below_minimum", "no_drill"}}),
			http.StatusConflict, `{"blockers":["below_minimum","no_drill"],"error":"not_eligible"}`},
		"a bare not-eligible is not_eligible":       {promote.ErrNotEligible, http.StatusConflict, `{"error":"not_eligible"}`},
		"a class in neither mode is not_promotable": {promote.ErrNotPromotable, http.StatusConflict, `{"error":"not_promotable"}`},
		"no Repository object is no_repository_object": {promote.ErrNoRepositoryObject, http.StatusServiceUnavailable,
			`{"error":"no_repository_object"}`},
		"an over-long principal is requester_too_long": {promote.ErrRequesterTooLong, http.StatusBadRequest,
			`{"error":"requester_too_long"}`},
		"evidence not yet read is evidence_pending": {fmt.Errorf("open: %w", promote.ErrEvidencePending), http.StatusConflict,
			`{"error":"evidence_pending"}`},
		"a refusal whose error echoes a file value logs only its code": {fmt.Errorf("digest of mode: live # FILE-VALUE: %w", promote.ErrPolicyMoving),
			http.StatusConflict, `{"error":"policy_moving"}`},
		"anything else is promotion_unavailable": {errors.New("GitHub answered 502"), http.StatusServiceUnavailable,
			`{"error":"promotion_unavailable"}`},
		"a GitHub server error is promotion_unavailable": {ghStatus(http.StatusBadGateway), http.StatusServiceUnavailable,
			`{"error":"promotion_unavailable"}`},
	} {
		t.Run(name, func(t *testing.T) {
			s := policiesServer(true)
			s.Editor.(*fakeEditor).promoteErr = tc.err
			var logs bytes.Buffer
			s.Log = slog.New(slog.NewTextHandler(&logs, nil))
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/policy/promote",
				strings.NewReader(`{"repository":"`+coordPrimary+`","class":"docs"}`))
			req.Header.Set("Authorization", "Bearer human")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, req)
			if w.Code != tc.code || strings.TrimSpace(w.Body.String()) != tc.body {
				t.Fatalf("%d %s (want %d %s)", w.Code, w.Body, tc.code, tc.body)
			}
			var reason struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &reason); err != nil || !strings.Contains(logs.String(), "policy promote: "+reason.Error) {
				t.Fatalf("not logged: %s (%v)", logs.String(), err)
			}
			// M6: a refusal is routine, at warn; only promotion_unavailable is an error. Neither logs
			// the error's text, which can echo a policy file's values.
			level := "level=WARN"
			if reason.Error == "promotion_unavailable" {
				level = "level=ERROR"
			}
			if !strings.Contains(logs.String(), level) || strings.Contains(logs.String(), tc.err.Error()) {
				t.Fatalf("want %s and no error text: %s", level, logs.String())
			}
			// promotion_unavailable names its bounded cause beside the code.
			if reason.Error == "promotion_unavailable" && !strings.Contains(logs.String(), "cause="+promoteCause(tc.err)) {
				t.Fatalf("no cause=%s: %s", promoteCause(tc.err), logs.String())
			}
		})
	}
}

// The intent names who asked: the principal the factory authenticated, never a body field.
func TestPromoteForwardsTheRequester(t *testing.T) {
	s := policiesServer(true)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/policy/promote",
		strings.NewReader(`{"repository":"`+coordPrimary+`","class":"docs"}`))
	req.Header.Set("Authorization", "Bearer human")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if got := s.Editor.(*fakeEditor).promotedBy; w.Code != http.StatusOK || got != coordHuman.ID {
		t.Fatalf("%d %s, requester %q (want %q)", w.Code, w.Body, got, coordHuman.ID)
	}
}

// ghStatus is a GitHub REST error with code, wrapped as the forge wraps it.
func ghStatus(code int) error {
	return fmt.Errorf("open the promotion: %w", &github.ErrorResponse{Response: &http.Response{StatusCode: code}, Message: "FILE-VALUE"})
}

// timeoutErr is a network error that timed out.
type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

// M6: a promotion_unavailable's cause is a bounded class of its error, read with errors.As and
// errors.Is on the forge's, apimachinery's and the context's errors, never from its text.
func TestPromoteCause(t *testing.T) {
	gr := schema.GroupResource{Group: "maku.ogenki.io", Resource: "repositories"}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"a GitHub 502":              {ghStatus(http.StatusBadGateway), "github_5xx"},
		"a GitHub 500, permanent":   {&forge.PermanentError{Status: 500, Err: errors.New("x")}, "github_5xx"},
		"a GitHub 404":              {ghStatus(http.StatusNotFound), "github_4xx"},
		"a GitHub rate limit":       {fmt.Errorf("x: %w", &github.RateLimitError{Response: &http.Response{StatusCode: 403, Request: &http.Request{Method: http.MethodGet, URL: &url.URL{}}}}), "github_4xx"},
		"a deadline":                {fmt.Errorf("open: %w", context.DeadlineExceeded), "timeout"},
		"a deadline in a URL error": {&url.Error{Op: "Get", URL: "https://api.github.com", Err: context.DeadlineExceeded}, "timeout"},
		"a network timeout":         {&url.Error{Op: "Get", URL: "https://api.github.com", Err: timeoutErr{}}, "timeout"},
		"an apiserver timeout":      {apierrors.NewTimeoutError("slow", 1), "timeout"},
		"a status write conflict":   {fmt.Errorf("record: %w", apierrors.NewConflict(gr, "r", errors.New("changed"))), "kube_conflict"},
		"an apiserver refusal":      {fmt.Errorf("record: %w", apierrors.NewForbidden(gr, "r", errors.New("no"))), "kube_other"},
		"a plain error":             {errors.New("GitHub answered 502"), "other"},
		"a cancelled request":       {context.Canceled, "other"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := promoteCause(tc.err); got != tc.want {
				t.Fatalf("promoteCause(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

// CS6: only a listed maintainer who can write calls a merge wrong: the merger puts the label, so it
// counts whoever asked. A reason must say something and fit; a success is logged without it.
func TestWrongIsAListedMaintainers(t *testing.T) {
	for name, tc := range map[string]struct {
		maintainers []string
		reason      string
		err         error
		code        int
		says        string
	}{
		"write, not listed":        {[]string{"other"}, "r", nil, http.StatusForbidden, "not_a_maintainer"},
		"nothing once inert":       {[]string{"Smana"}, "\u200b `", nil, http.StatusBadRequest, "reason_required"},
		"too long":                 {[]string{"Smana"}, strings.Repeat("é", narrate.MaxWrongReason+1), nil, http.StatusBadRequest, "reason_too_long"},
		"the reason is not posted": {[]string{"Smana"}, "secret reason", promote.ErrReasonNotPosted, http.StatusBadGateway, "wrong_reason_not_posted"},
		"recorded":                 {[]string{"Smana"}, "secret reason", nil, http.StatusOK, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := policiesServer(true)
			s.Cfg.Current().Repositories[0].Maintainers = tc.maintainers
			s.Logins = coordLogins{"291": "Smana"}
			s.Writers = func(context.Context, string, string) (bool, error) { return true, nil }
			editor := s.Editor.(*fakeEditor)
			editor.drillErr = tc.err
			var logs bytes.Buffer
			s.Log = slog.New(slog.NewTextHandler(&logs, nil))
			body, _ := json.Marshal(map[string]any{"repository": coordPrimary, "pullRequest": 41, "reason": tc.reason})
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/policy/wrong", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer human")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, req)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.says) {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			if refused := tc.code != http.StatusOK && tc.err == nil; refused && editor.wrongs != 0 {
				t.Fatal("a refused call was written")
			}
			if tc.code == http.StatusOK && (!strings.Contains(logs.String(), "human:291") || !strings.Contains(logs.String(), "pullRequest=41") ||
				strings.Contains(logs.String(), "secret reason")) {
				t.Fatalf("log: %s", logs.String())
			}
		})
	}
}

// A GitHub read that fails does not say the caller is no maintainer, and writes nothing.
func TestAWrongCallOverAnUnreadWriteCheckIsUnverified(t *testing.T) {
	s := policiesServer(true)
	s.Cfg.Current().Repositories[0].Maintainers = []string{"Smana"}
	s.Logins = coordLogins{"291": "Smana"}
	s.Writers = func(context.Context, string, string) (bool, error) { return true, errors.New("github is down") }
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/policy/wrong",
		strings.NewReader(`{"repository":"`+coordPrimary+`","pullRequest":41,"reason":"x"}`))
	req.Header.Set("Authorization", "Bearer human")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "access_unverified") || s.Editor.(*fakeEditor).wrongs != 0 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

// A drill opens a pull request as the merger, so only a listed maintainer who can write asks for one.
func TestADrillIsAListedMaintainers(t *testing.T) {
	for name, tc := range map[string]struct {
		maintainers []string
		err         error
		code        int
		says        string
	}{
		"listed":            {[]string{"Smana"}, nil, http.StatusOK, `"pullRequest":41`},
		"write, not listed": {[]string{"other"}, nil, http.StatusForbidden, "not_a_maintainer"},
		"the check failed":  {[]string{"Smana"}, errors.New("github is down"), http.StatusServiceUnavailable, "access_unverified"},
	} {
		t.Run(name, func(t *testing.T) {
			s := policiesServer(true)
			s.Cfg.Current().Repositories[0].Maintainers = tc.maintainers
			s.Logins = coordLogins{"291": "Smana"}
			s.Writers = func(context.Context, string, string) (bool, error) { return true, tc.err }
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/policy/drill",
				strings.NewReader(`{"repository":"`+coordPrimary+`","pullRequest":41}`))
			req.Header.Set("Authorization", "Bearer human")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, req)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.says) {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		})
	}
}
