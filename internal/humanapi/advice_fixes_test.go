// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

type fakeAdviceFixSender struct {
	reqs []runrequest.AdviceFixRequest
	res  runrequest.AdviceFixResult
	err  error
}

func (f *fakeAdviceFixSender) SendAdviceFix(_ context.Context, _ string, in runrequest.AdviceFixRequest) (runrequest.AdviceFixResult, error) {
	f.reqs = append(f.reqs, in)
	if f.err != nil {
		return runrequest.AdviceFixResult{}, f.err
	}
	return f.res, nil
}

func setupAdviceFixes(t *testing.T, st *fakeAdvice, sender AdviceFixSender, now time.Time) env {
	t.Helper()
	return setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Humans = tokenAuth{}
		s.Advice = st
		s.AdviceEntries = mustCatalogue(t)
		s.AdviceFixes = sender
		s.Now = func() time.Time { return now }
	})
}

func seedRecurringOffCourse(st *fakeAdvice, now time.Time) {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, r := range []struct {
		principal, room string
	}{
		{"human:dev1", "a2b3c4d5"},
		{"human:dev1", "b2c3d4e5"},
		{"human:dev2", "c2d3e4f5"},
	} {
		st.answers[r.principal+"|"+r.room] = fakeAdviceRow{
			AdviceAnswer: store.AdviceAnswer{Answer: advice.OffCourse},
			repository:   "acme/web",
			askedAt:      now.Add(-2 * 24 * time.Hour),
		}
	}
}

func TestAdviceFixesEligibilityAnonymityAndSend(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st := newFakeAdvice()
	seedRecurringOffCourse(st, now)
	sender := &fakeAdviceFixSender{
		res: runrequest.AdviceFixResult{URL: "https://github.com/acme/web/pull/57", Kind: advice.FixKindRule},
	}
	e := setupAdviceFixes(t, st, sender, now)

	// dev1 and dev2 each had >=1 of the 3 recurring tasks; dev3 had none.
	code, body := doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("dev1"))
	if code != http.StatusOK || !strings.Contains(body, `"fixId":"agents-scope"`) || !strings.Contains(body, `"taskCount":3`) {
		t.Fatalf("dev1 list: %d %s", code, body)
	}
	for _, forbidden := range []string{"dev1", "dev2", "human:", "askedBy", "sentBy"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("fix list leaked %q: %s", forbidden, body)
		}
	}
	code, body = doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("dev3"))
	if code != http.StatusOK || strings.TrimSpace(body) != `{"fixes":[]}` {
		t.Fatalf("dev3 should see no fixes: %d %s", code, body)
	}
	// dev3 cannot send or dismiss the fix.
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/fixes", `{"repository":"acme/web","fixId":"agents-scope","act":"send"}`, header("dev3")); code != http.StatusForbidden {
		t.Fatalf("dev3 send = %d, want 403", code)
	}

	// dev2 sends the fix -> opens anonymous PR through factory and persists sent state.
	code, body = doReq(t, e, http.MethodPost, "/api/advice/fixes", `{"repository":"acme/web","fixId":"agents-scope","act":"send"}`, header("dev2"))
	if code != http.StatusOK || !strings.Contains(body, `"url":"https://github.com/acme/web/pull/57"`) || !strings.Contains(body, `"kind":"rule"`) {
		t.Fatalf("dev2 send = %d %s", code, body)
	}
	if len(sender.reqs) != 1 || sender.reqs[0].TaskCount != 3 || len(sender.reqs[0].RoomIDs) != 3 {
		t.Fatalf("factory reqs = %+v", sender.reqs)
	}

	// Sending again is idempotent: returns cached URL without calling factory again.
	code, body = doReq(t, e, http.MethodPost, "/api/advice/fixes", `{"repository":"acme/web","fixId":"agents-scope","act":"send"}`, header("dev1"))
	if code != http.StatusOK || !strings.Contains(body, `"url":"https://github.com/acme/web/pull/57"`) || len(sender.reqs) != 1 {
		t.Fatalf("repeat send = %d %s, reqs=%d", code, body, len(sender.reqs))
	}
}

func TestAdviceFixesDismissAndImpactAndReplaceFirst(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st := newFakeAdvice()
	seedRecurringOffCourse(st, now)

	// Also seed a recurring hard_to_review pain on the same repo, and a merged unhelpful off_course rule.
	mergedAt := now.Add(-35 * 24 * time.Hour)
	st.mu.Lock()
	for _, room := range []string{"d2e3f4a5", "e2f3a4b5", "f2a3b4c5"} {
		st.answers["human:dev1|"+room] = fakeAdviceRow{
			AdviceAnswer: store.AdviceAnswer{Answer: advice.HardToReview},
			repository:   "acme/web",
			askedAt:      now.Add(-1 * 24 * time.Hour),
		}
	}
	st.fixes["acme/web|agents-scope"] = store.AdviceFix{
		Repository:  "acme/web",
		FixID:       "agents-scope",
		Pain:        advice.OffCourse,
		Kind:        advice.FixKindRule,
		State:       "merged",
		URL:         "https://github.com/acme/web/pull/40",
		MergedAt:    &mergedAt,
		BeforePain:  5,
		BeforeTotal: 14,
		AfterPain:   5,
		AfterTotal:  14, // no change -> unhelpful!
		UpdatedAt:   mergedAt,
	}
	st.mu.Unlock()

	sender := &fakeAdviceFixSender{
		res: runrequest.AdviceFixResult{URL: "https://github.com/acme/web/pull/60", Kind: advice.FixKindRule},
	}
	e := setupAdviceFixes(t, st, sender, now)

	// GET /api/advice/fixes shows the 30-day before/after impact with counts and "no change".
	code, body := doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("dev1"))
	if code != http.StatusOK {
		t.Fatalf("list = %d %s", code, body)
	}
	var resp struct {
		Fixes []adviceFixView `json:"fixes"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	var sawImpact bool
	for _, f := range resp.Fixes {
		if f.FixID == "agents-scope" && f.Impact != nil {
			sawImpact = true
			if f.Impact.Helped || !strings.Contains(f.Impact.Summary, "no change") || strings.Contains(f.Impact.Summary, "%") {
				t.Fatalf("unexpected impact: %+v", f.Impact)
			}
		}
	}
	if !sawImpact {
		t.Fatalf("expected impact on merged agents-scope fix: %s", body)
	}

	// Sending the hard_to_review rule fix passes the unhelpful agents-scope rule text in ReplaceFirst (R12).
	code, _ = doReq(t, e, http.MethodPost, "/api/advice/fixes", `{"repository":"acme/web","fixId":"agents-small-diffs","act":"send"}`, header("dev1"))
	if code != http.StatusOK || len(sender.reqs) != 1 {
		t.Fatalf("send hard_to_review = %d, reqs=%+v", code, sender.reqs)
	}
	unhelpfulFix, _ := advice.FixByID("agents-scope")
	if len(sender.reqs[0].ReplaceFirst) != 1 || sender.reqs[0].ReplaceFirst[0] != unhelpfulFix.RuleText {
		t.Fatalf("ReplaceFirst = %v, want [%q]", sender.reqs[0].ReplaceFirst, unhelpfulFix.RuleText)
	}

	// Dismissing another recurring pain (stopped) hides it from the list.
	st.mu.Lock()
	for _, room := range []string{"g2a3b4c5", "h2a3b4c5", "j2a3b4c5"} {
		st.answers["human:dev1|"+room] = fakeAdviceRow{
			AdviceAnswer: store.AdviceAnswer{Answer: advice.Stopped},
			repository:   "acme/web",
			askedAt:      now.Add(-1 * 24 * time.Hour),
		}
	}
	st.mu.Unlock()
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/fixes", `{"repository":"acme/web","fixId":"budget-scoping","act":"dismiss"}`, header("dev1")); code != http.StatusNoContent {
		t.Fatalf("dismiss = %d, want 204", code)
	}
	_, body = doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("dev1"))
	if strings.Contains(body, `"budget-scoping"`) {
		t.Fatalf("dismissed fix still listed: %s", body)
	}
}

func TestAdviceFixesDisabledReturns404(t *testing.T) {
	e := endedRoom(t, nil, closedUnmerged())
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		if code, _ := doReq(t, e, m, "/api/advice/fixes", `{}`, header("dev1")); code != http.StatusNotFound {
			t.Errorf("%s /api/advice/fixes when disabled = %d, want 404", m, code)
		}
	}
}

func TestAdviceFixesMaintainerSeesMergedImpactWithoutBeingInRecurringTasks(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	mergedAt := now.Add(-31 * 24 * time.Hour)
	st := newFakeAdvice()
	st.mu.Lock()
	st.fixes["acme/web|agents-scope"] = store.AdviceFix{
		Repository:  "acme/web",
		FixID:       "agents-scope",
		Pain:        advice.OffCourse,
		Kind:        advice.FixKindRule,
		State:       "merged",
		URL:         "https://github.com/acme/web/pull/40",
		MergedAt:    &mergedAt,
		BeforePain:  5,
		BeforeTotal: 14,
		AfterPain:   2,
		AfterTotal:  11,
		UpdatedAt:   mergedAt,
	}
	st.mu.Unlock()

	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		w := world(map[string][]string{"acme/web": {"maint", "reader"}})
		w.writes = map[string][]string{"acme/web": {"maint"}}
		w.gate(s)
		s.Humans = tokenAuth{}
		s.Advice = st
		s.AdviceEntries = mustCatalogue(t)
		s.Now = func() time.Time { return now }
	})

	// Maintainer sees the 30-day before/after impact with counts, never percentages.
	code, body := doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("maint"))
	if code != http.StatusOK || !strings.Contains(body, `"Off course: 5 of 14 tasks before, 2 of 11 after."`) || !strings.Contains(body, `"helped":true`) {
		t.Fatalf("maintainer list = %d %s", code, body)
	}
	// Reader without write access and without recurring tasks sees nothing.
	code, body = doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("reader"))
	if code != http.StatusOK || strings.TrimSpace(body) != `{"fixes":[]}` {
		t.Fatalf("reader list = %d %s", code, body)
	}
}
