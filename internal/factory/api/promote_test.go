// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/promote"
)

func TestPromotionAndDrillRoutes(t *testing.T) {
	s := policiesServer(true)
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

// RP5, RP12, RP13: a promotion that opens nothing says why, and the factory logs the cause.
func TestPromoteRefusalNamesAndLogsItsCause(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   int
		reason string
	}{
		{promote.ErrPolicyMoving, http.StatusConflict, "policy_moving"},
		{promote.ErrNoWriteConnection, http.StatusServiceUnavailable, "no_write_connection"},
		{promote.ErrPromotionOpen, http.StatusConflict, "promotion_open"},
		{fmt.Errorf("open: %w", promote.ErrPromotionSuperseded), http.StatusConflict, "promotion_superseded"},
		{promote.ErrPromotionBranch, http.StatusConflict, "promotion_branch_exists"},
		{promote.ErrNotEligible, http.StatusConflict, "not_eligible"},
		{promote.ErrNotPromotable, http.StatusConflict, "not_promotable"},
		{promote.ErrNoRepositoryObject, http.StatusServiceUnavailable, "no_repository_object"},
		{promote.ErrRequesterTooLong, http.StatusBadRequest, "requester_too_long"},
		{errors.New("GitHub answered 502"), http.StatusServiceUnavailable, "promotion_unavailable"},
	} {
		s := policiesServer(true)
		s.Editor.(*fakeEditor).promoteErr = tc.err
		var logs bytes.Buffer
		s.Log = slog.New(slog.NewTextHandler(&logs, nil))
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/policy/promote",
			strings.NewReader(`{"repository":"`+coordPrimary+`","class":"docs"}`))
		req.Header.Set("Authorization", "Bearer human")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), `"error":"`+tc.reason+`"`) {
			t.Errorf("%v: %d %s", tc.err, w.Code, w.Body)
		}
		if !strings.Contains(logs.String(), tc.reason) {
			t.Errorf("%v: not logged: %s", tc.err, logs.String())
		}
	}
}

// RP5: an ineligible class's refusal names its blockers, in the evidence's order.
func TestPromoteNotEligibleNamesItsBlockers(t *testing.T) {
	s := policiesServer(true)
	s.Editor.(*fakeEditor).promoteErr = fmt.Errorf("open: %w", &promote.NotEligibleError{Blockers: []string{"below_minimum", "no_drill"}})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/policy/promote",
		strings.NewReader(`{"repository":"`+coordPrimary+`","class":"docs"}`))
	req.Header.Set("Authorization", "Bearer human")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	var got struct {
		Error    string   `json:"error"`
		Blockers []string `json:"blockers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusConflict || got.Error != "not_eligible" ||
		!slices.Equal(got.Blockers, []string{"below_minimum", "no_drill"}) {
		t.Fatalf("%d %s (%v)", w.Code, w.Body, err)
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
