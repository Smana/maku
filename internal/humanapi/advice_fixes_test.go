// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

type fakeAdviceFixSender struct {
	reqs   []runrequest.AdviceFixRequest
	res    runrequest.AdviceFixResult
	err    error
	asked  []string // "kind number" of each state read
	state  runrequest.AdviceFixState
	unread bool // the state cannot be read
}

func (f *fakeAdviceFixSender) SendAdviceFix(_ context.Context, _ string, in runrequest.AdviceFixRequest) (runrequest.AdviceFixResult, error) {
	f.reqs = append(f.reqs, in)
	return f.res, f.err
}

func (f *fakeAdviceFixSender) AdviceFixState(_ context.Context, _, _, kind string, number int) (runrequest.AdviceFixState, error) {
	f.asked = append(f.asked, fmt.Sprint(kind, " ", number))
	if f.unread {
		return runrequest.AdviceFixState{}, errors.New("GitHub is down")
	}
	return f.state, nil
}

// setupAdviceFixes is a broker on acme/web, which maint and maint2 maintain and dev1, dev2 and reader read.
func setupAdviceFixes(t *testing.T, st *fakeAdvice, sender AdviceFixSender, now time.Time) env {
	t.Helper()
	return setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		w := world(map[string][]string{"acme/web": {"dev1", "dev2", "reader", "maint", "maint2"}})
		w.writes = map[string][]string{"acme/web": {"maint", "maint2"}}
		w.gate(s)
		s.Humans = tokenAuth{}
		s.Advice = st
		s.AdviceEntries = mustCatalogue(t)
		s.AdviceFixes = sender
		s.Now = func() time.Time { return now }
	})
}

// repeat records that each of who had tasks with pain on acme/web, two days before now.
func repeat(st *fakeAdvice, now time.Time, pain string, who ...string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	for i, user := range who {
		st.answers[fmt.Sprintf("human:%s|%s%c", user, "a2b3c4d", 'a'+i)] = fakeAdviceRow{
			AdviceAnswer: store.AdviceAnswer{Answer: pain}, repository: "acme/web", askedAt: now.Add(-48 * time.Hour)}
	}
}

func listFixes(t *testing.T, e env, user string) []adviceFixView {
	t.Helper()
	code, body := doReq(t, e, http.MethodGet, "/api/advice/fixes?repository=Acme/Web", "", header(user))
	if code != http.StatusOK {
		t.Fatalf("%s lists: %d %s", user, code, body)
	}
	if strings.Contains(body, "human:") || strings.Contains(body, "dev1") || strings.Contains(body, "dev2") {
		t.Fatalf("the list names a person: %s", body)
	}
	var out struct {
		Fixes []adviceFixView `json:"fixes"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out.Fixes
}

func actOnFix(t *testing.T, e env, user, fix, act string) (int, string) {
	t.Helper()
	return doReq(t, e, http.MethodPost, "/api/advice/fixes", fmt.Sprintf(`{"repository":"acme/web","fixId":%q,"act":%q}`, fix, act), header(user))
}

func TestAFixIsForThePeopleItCameFromUntilItIsSent(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st := newFakeAdvice()
	st.counted = store.PainCounts{Pain: 3, Total: 10}
	repeat(st, now, advice.OffCourse, "dev1", "dev1", "maint")
	sender := &fakeAdviceFixSender{state: runrequest.AdviceFixState{State: runrequest.AdviceFixOpen},
		res: runrequest.AdviceFixResult{URL: "https://github.com/acme/web/pull/57", Kind: advice.FixKindRule}}
	e := setupAdviceFixes(t, st, sender, now)
	rule, _ := advice.FixByID("agents-scope")

	for user, dismisses := range map[string]bool{"dev1": false, "maint": true} {
		got := listFixes(t, e, user)
		if len(got) != 1 || got[0].FixID != rule.ID || got[0].State != "open" || got[0].TaskCount != 3 || got[0].Text != rule.RuleText || got[0].CanDismiss != dismisses {
			t.Fatalf("%s sees %+v", user, got)
		}
	}
	for _, user := range []string{"dev2", "maint2"} { // Q11: not involved, not told, not even a maintainer
		if got := listFixes(t, e, user); len(got) != 0 {
			t.Fatalf("%s sees %+v before it is sent", user, got)
		}
		if code, _ := actOnFix(t, e, user, rule.ID, "send"); code != http.StatusForbidden {
			t.Fatalf("%s sends: %d, want 403", user, code)
		}
	}
	if code, _ := doReq(t, e, http.MethodGet, "/api/advice/fixes?repository=acme/web", "", header("dev3")); code != http.StatusForbidden {
		t.Fatalf("someone who cannot read the repository: %d, want 403", code)
	}
	if code, _ := doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("dev1")); code != http.StatusBadRequest {
		t.Fatalf("no repository: %d, want 400", code)
	}

	for range 2 { // the second press sends nothing
		if code, body := actOnFix(t, e, "dev1", rule.ID, "send"); code != http.StatusOK || strings.TrimSpace(body) != `{"status":"sent","kind":"rule","url":"https://github.com/acme/web/pull/57"}` {
			t.Fatalf("send = %d %s", code, body)
		}
	}
	if len(sender.reqs) != 1 || sender.reqs[0].TaskCount != 3 || len(sender.reqs[0].RoomIDs) != 3 {
		t.Fatalf("sent %+v", sender.reqs)
	}
	if f := st.fixes["acme/web|agents-scope"]; f.BeforePain != 3 || f.BeforeTotal != 10 {
		t.Fatalf("counts before = %+v", f)
	}
	if w := st.windows; len(w) != 1 || !w[0].Start.Equal(now.Add(-advice.ImpactWindow)) || !w[0].End.Equal(now) || !slices.Contains(w[0].Nobody, "routine") {
		t.Fatalf("counted %+v", w)
	}
	for _, user := range []string{"dev2", "maint2"} { // sent: on GitHub, so every reader sees it
		if got := listFixes(t, e, user); len(got) != 1 || got[0].State != "sent" || got[0].URL == "" || got[0].TaskCount != 0 || got[0].CanDismiss {
			t.Fatalf("%s sees %+v once it is sent", user, got)
		}
	}
}

func TestAFixLinksTheLatestTasksAndCountsThemAll(t *testing.T) {
	now := time.Now().UTC()
	st := newFakeAdvice()
	repeat(st, now, advice.OffCourse, slices.Repeat([]string{"dev1"}, 25)...)
	sender := &fakeAdviceFixSender{res: runrequest.AdviceFixResult{URL: "https://github.com/acme/web/pull/57", Kind: advice.FixKindRule}}
	if code, body := actOnFix(t, setupAdviceFixes(t, st, sender, now), "dev1", "agents-scope", "send"); code != http.StatusOK {
		t.Fatalf("send = %d %s", code, body)
	}
	if got := sender.reqs[0]; got.TaskCount != 25 || len(got.RoomIDs) != advice.MaxFixTasks {
		t.Fatalf("sent %d tasks, %d links", got.TaskCount, len(got.RoomIDs))
	}
}

func TestOnlyAMaintainerDismissesAFixAndForEveryone(t *testing.T) {
	now := time.Now().UTC()
	st := newFakeAdvice()
	repeat(st, now, advice.NotDone, "dev1", "maint", "maint")
	sender := &fakeAdviceFixSender{}
	e := setupAdviceFixes(t, st, sender, now)
	if code, _ := actOnFix(t, e, "dev1", "declared-checks", "dismiss"); code != http.StatusForbidden {
		t.Fatalf("a developer dismisses: %d, want 403", code)
	}
	if code, _ := actOnFix(t, e, "maint", "declared-checks", "dismiss"); code != http.StatusNoContent {
		t.Fatalf("a maintainer dismisses: %d, want 204", code)
	}
	if got := listFixes(t, e, "dev1"); len(got) != 0 {
		t.Fatalf("still listed: %+v", got)
	}
	// Their page was open: Send tells them why, and sends nothing.
	if code, body := actOnFix(t, e, "dev1", "declared-checks", "send"); code != http.StatusConflict || !strings.Contains(body, "dismissed") || len(sender.reqs) != 0 {
		t.Fatalf("send after a dismissal = %d %s", code, body)
	}
}

func TestARuleTheRepositoryHasIsNotReportedAsSent(t *testing.T) {
	now := time.Now().UTC()
	st := newFakeAdvice()
	repeat(st, now, advice.OffCourse, "dev1", "dev1", "dev1")
	e := setupAdviceFixes(t, st, &fakeAdviceFixSender{res: runrequest.AdviceFixResult{Kind: advice.FixKindRule, Status: "already_merged"}}, now)
	if code, body := actOnFix(t, e, "dev1", "agents-scope", "send"); code != http.StatusOK || strings.TrimSpace(body) != `{"status":"already","kind":"rule"}` {
		t.Fatalf("send = %d %s", code, body)
	}
	if got := listFixes(t, e, "dev1"); len(got) != 0 {
		t.Fatalf("still suggested: %+v", got)
	}
}

func TestAFailedSendSaysWhyAndRecordsNothing(t *testing.T) {
	now := time.Now().UTC()
	st := newFakeAdvice()
	repeat(st, now, advice.OffCourse, "dev1", "dev1", "dev1")
	sender := &fakeAdviceFixSender{err: &runrequest.RuleRefusedError{Status: http.StatusServiceUnavailable, Reason: "no_connection", Message: "Maku's GitHub App cannot write to this repository."}}
	e := setupAdviceFixes(t, st, sender, now)
	if code, body := actOnFix(t, e, "dev1", "agents-scope", "send"); code != http.StatusServiceUnavailable || !strings.Contains(body, "cannot write") {
		t.Fatalf("send = %d %s", code, body)
	}
	if got := listFixes(t, e, "dev1"); len(got) != 1 || got[0].State != "open" {
		t.Fatalf("after a failed send: %+v", got)
	}
}

func TestAMergedFixGivesCountsOnceItsDaysAreOver(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for name, tc := range map[string]struct {
		merged time.Duration // before now
		want   string
		listed bool
	}{
		"just merged":            {24 * time.Hour, "", true},
		"30 days later":          {31 * 24 * time.Hour, "Off course: 3 of 10 finished tasks before, fewer than 3 of 20 after.", true},
		"90 days later, it goes": {90 * 24 * time.Hour, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			st := newFakeAdvice()
			st.counted = store.PainCounts{Pain: 1, Total: 20}
			st.fixes["acme/web|agents-scope"] = store.AdviceFix{Repository: "acme/web", FixID: "agents-scope", Pain: advice.OffCourse, Kind: advice.FixKindRule,
				State: "sent", URL: "https://github.com/acme/web/pull/40", BeforePain: 3, BeforeTotal: 10}
			sender := &fakeAdviceFixSender{state: runrequest.AdviceFixState{State: runrequest.AdviceFixDone, At: now.Add(-tc.merged)}}
			e := setupAdviceFixes(t, st, sender, now)
			for range 2 { // counted once, and GitHub asked once: the second visit reads what was kept
				got := listFixes(t, e, "reader")
				if !tc.listed {
					if len(got) != 0 {
						t.Fatalf("still listed: %+v", got)
					}
					continue
				}
				if len(got) != 1 || got[0].State != "merged" || got[0].MergedAt == nil || got[0].Outcome != tc.want {
					t.Fatalf("listed %+v, want outcome %q", got, tc.want)
				}
			}
			if !slices.Equal(sender.asked, []string{"rule 40"}) || len(st.windows) > 1 {
				t.Fatalf("asked GitHub %v, counted %d times", sender.asked, len(st.windows))
			}
		})
	}
}

func TestAFixClosedOnGitHubIsNoLongerSuggested(t *testing.T) {
	now := time.Now().UTC()
	st := newFakeAdvice()
	repeat(st, now, advice.NotDone, "dev1", "dev1", "dev1")
	sent := store.AdviceFix{Repository: "acme/web", FixID: "declared-checks", Pain: advice.NotDone, Kind: advice.FixKindIssue,
		State: "sent", URL: "https://github.com/acme/web/issues/91"}
	st.fixes["acme/web|declared-checks"] = sent
	sender := &fakeAdviceFixSender{unread: true}
	e := setupAdviceFixes(t, st, sender, now)
	if got := listFixes(t, e, "dev1"); len(got) != 1 || got[0].State != "sent" {
		t.Fatalf("GitHub unread: %+v, want it still sent", got)
	}
	sender.unread, sender.state = false, runrequest.AdviceFixState{State: runrequest.AdviceFixClosed, At: now}
	if got := listFixes(t, e, "dev1"); len(got) != 0 {
		t.Fatalf("closed, still listed: %+v", got)
	}
	if f := st.fixes["acme/web|declared-checks"]; f.State != "dismissed" || !slices.Equal(sender.asked, []string{"issue 91", "issue 91"}) {
		t.Fatalf("recorded %+v, asked %v", f, sender.asked)
	}
}

func TestAdviceFixesDisabledReturns404(t *testing.T) {
	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Humans = tokenAuth{} })
	for _, r := range [][2]string{{http.MethodGet, "/api/advice/fixes"}, {http.MethodPost, "/api/advice/fixes"}} {
		if code, _ := doReq(t, e, r[0], r[1], "{}", header("dev1")); code != http.StatusNotFound {
			t.Fatalf("%s %s = %d, want 404", r[0], r[1], code)
		}
	}
}
