// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/store"
)

type fakeAdviceRow struct {
	store.AdviceAnswer
	repository string
	askedAt    time.Time
}

type fakeAdvice struct {
	mu            sync.Mutex
	answers       map[string]fakeAdviceRow     // key: principal|room
	tips          map[string]store.Tip         // key: principal|repo|entry
	prefs         map[string]store.AdvicePrefs // key: principal
	dms           map[string]time.Time         // key: principal
	fixes         map[string]store.AdviceFix   // key: repo|fixId
	counted       store.PainCounts             // what PainWindowCounts answers
	windows       []store.PainWindow           // what it was asked
	recordRepoErr error                        // transient error returned by RecordAdviceRepository
}

func newFakeAdvice() *fakeAdvice {
	return &fakeAdvice{
		answers: map[string]fakeAdviceRow{},
		tips:    map[string]store.Tip{},
		prefs:   map[string]store.AdvicePrefs{},
		dms:     map[string]time.Time{},
		fixes:   map[string]store.AdviceFix{},
	}
}

func (f *fakeAdvice) rows() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.answers) + len(f.tips)
}

func (f *fakeAdvice) offer(t store.Tip) {
	f.mu.Lock()
	defer f.mu.Unlock()
	repo := strings.ToLower(t.Repository)
	t.Repository = repo
	if t.State == "" {
		t.State = "open"
	}
	f.tips[t.Principal+"|"+repo+"|"+t.Entry] = t
}

func (f *fakeAdvice) AskAdvice(_ context.Context, principal, room string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := principal + "|" + room
	if _, ok := f.answers[k]; ok {
		return false, nil
	}
	f.answers[k] = fakeAdviceRow{askedAt: time.Now().UTC()}
	return true, nil
}

func (f *fakeAdvice) AdviceAnswer(_ context.Context, principal, room string) (store.AdviceAnswer, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.answers[principal+"|"+room]
	return a.AdviceAnswer, ok, nil
}

func (f *fakeAdvice) AnswerAdvice(_ context.Context, principal, room, answer string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := principal + "|" + room
	prev := f.answers[k]
	if prev.askedAt.IsZero() {
		prev.askedAt = time.Now().UTC()
	}
	if prev.Answer != answer {
		prev.Answer = answer
		prev.Entry = ""
		f.answers[k] = prev
	}
	for tk, tip := range f.tips {
		if tip.Principal == principal && tip.RoomID == room && tip.State == "open" && tip.Pain != answer {
			if tip.Shown == 0 {
				delete(f.tips, tk)
			} else {
				tip.RoomID, tip.Fresh, tip.Kept, tip.Seen = "", false, false, true
				f.tips[tk] = tip
			}
		}
	}
	return nil
}

func (f *fakeAdvice) RecordAdviceRepository(_ context.Context, principal, room, repository string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recordRepoErr != nil {
		return f.recordRepoErr
	}
	k := principal + "|" + room
	if row, ok := f.answers[k]; ok {
		row.repository = strings.ToLower(repository)
		f.answers[k] = row
	}
	return nil
}

func (f *fakeAdvice) RecurringPains(_ context.Context, principal, repository string, since time.Time, threshold int) ([]store.RecurringPain, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	type groupKey struct{ repo, pain string }
	type group struct {
		rooms   map[string]bool
		hasUser bool
	}
	groups := map[groupKey]*group{}
	for k, row := range f.answers {
		if row.repository == "" || repository != "" && row.repository != repository || row.askedAt.Before(since) {
			continue
		}
		switch row.Answer {
		case advice.OffCourse, advice.NotDone, advice.HardToReview, advice.Stopped:
		default:
			continue
		}
		p, roomID, _ := strings.Cut(k, "|")
		gk := groupKey{row.repository, row.Answer}
		g := groups[gk]
		if g == nil {
			g = &group{rooms: map[string]bool{}}
			groups[gk] = g
		}
		g.rooms[roomID] = true
		if principal == "" || p == principal {
			g.hasUser = true
		}
	}
	var out []store.RecurringPain
	for gk, g := range groups {
		if len(g.rooms) < threshold || !g.hasUser {
			continue
		}
		rooms := make([]string, 0, len(g.rooms))
		for r := range g.rooms {
			rooms = append(rooms, r)
		}
		out = append(out, store.RecurringPain{
			Repository: gk.repo,
			Pain:       gk.pain,
			Count:      len(rooms),
			RoomIDs:    rooms,
		})
	}
	return out, nil
}

func (f *fakeAdvice) AdviceFixes(_ context.Context, repositories []string) ([]store.AdviceFix, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(repositories) == 0 {
		return nil, nil
	}
	want := map[string]bool{}
	for _, r := range repositories {
		want[strings.ToLower(r)] = true
	}
	var out []store.AdviceFix
	for _, fix := range f.fixes {
		if want[strings.ToLower(fix.Repository)] {
			out = append(out, fix)
		}
	}
	return out, nil
}

func (f *fakeAdvice) AdviceFixByKey(_ context.Context, repository, fixID string) (store.AdviceFix, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fix, ok := f.fixes[strings.ToLower(repository)+"|"+fixID]
	return fix, ok, nil
}

func (f *fakeAdvice) RecordAdviceFixSent(_ context.Context, fix store.AdviceFix, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	repo := strings.ToLower(fix.Repository)
	k := repo + "|" + fix.FixID
	if prev, ok := f.fixes[k]; ok && prev.State == "merged" {
		return nil
	}
	ts := now.UTC()
	fix.Repository = repo
	fix.State = "sent"
	fix.SentAt = &ts
	fix.UpdatedAt = ts
	f.fixes[k] = fix
	return nil
}

func (f *fakeAdvice) DismissAdviceFix(_ context.Context, repository, fixID, pain, kind string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	repo := strings.ToLower(repository)
	k := repo + "|" + fixID
	if prev, ok := f.fixes[k]; ok && (prev.State == "sent" || prev.State == "merged") {
		return nil
	}
	f.fixes[k] = store.AdviceFix{
		Repository: repo,
		FixID:      fixID,
		Pain:       pain,
		Kind:       kind,
		State:      "dismissed",
		UpdatedAt:  now.UTC(),
	}
	return nil
}

func (f *fakeAdvice) SettleAdviceFix(_ context.Context, repository, fixID, state string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := repository + "|" + fixID
	fix, ok := f.fixes[k]
	if !ok || fix.State != "sent" {
		return false, nil
	}
	fix.State, fix.UpdatedAt = state, at
	if state == "merged" {
		fix.MergedAt = &at
	}
	f.fixes[k] = fix
	return true, nil
}

func (f *fakeAdvice) RecordAdviceFixAfter(_ context.Context, repository, fixID string, after store.PainCounts) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := repository + "|" + fixID
	fix := f.fixes[k]
	fix.AfterPain, fix.AfterTotal = after.Pain, after.Total
	f.fixes[k] = fix
	return nil
}

// PainWindowCounts answers counted, once per window asked for.
func (f *fakeAdvice) PainWindowCounts(_ context.Context, w store.PainWindow) (store.PainCounts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.windows = append(f.windows, w)
	return f.counted, nil
}

func (f *fakeAdvice) OfferTip(_ context.Context, t store.Tip) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	repo := strings.ToLower(t.Repository)
	k := t.Principal + "|" + repo + "|" + t.Entry
	prev, exists := f.tips[k]
	if exists && (prev.State == "dismissed" || prev.RoomID == t.RoomID) {
		return false, nil
	}
	t.Repository, t.State, t.Fresh, t.Seen = repo, "open", true, false
	t.Shown = prev.Shown
	t.UpdatedAt = time.Now().UTC()
	f.tips[k] = t
	ak := t.Principal + "|" + t.RoomID
	a := f.answers[ak]
	a.Entry = t.Entry
	f.answers[ak] = a
	return true, nil
}

func (f *fakeAdvice) Tips(_ context.Context, principal string) ([]store.Tip, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []store.Tip
	for _, t := range f.tips {
		if t.Principal == principal {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeAdvice) ActOnTip(_ context.Context, principal, repository, entry, act string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := principal + "|" + strings.ToLower(repository) + "|" + entry
	t, ok := f.tips[k]
	if !ok || t.State == "dismissed" {
		return false, nil
	}
	switch act {
	case "shown":
		t.Fresh, t.Kept = false, false
		t.Shown++
	case "kept":
		t.Kept, t.State = true, "open"
	case "used":
		t.State, t.Kept, t.Fresh, t.Seen, t.Shown = "used", false, false, true, 0
	case "dismissed":
		t.State, t.Kept, t.Fresh, t.Seen, t.RoomID = "dismissed", false, false, true, ""
	}
	t.UpdatedAt = time.Now().UTC()
	f.tips[k] = t
	return true, nil
}

func (f *fakeAdvice) MarkTipsSeen(_ context.Context, principal string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, t := range f.tips {
		if t.Principal == principal && t.State == "open" && !t.Seen {
			t.Seen = true
			f.tips[k] = t
		}
	}
	return nil
}

func (f *fakeAdvice) ClaimAdviceDM(_ context.Context, principal, room string, now time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, asked := f.answers[principal+"|"+room]
	prefs, set := f.prefs[principal]
	if last, hasDM := f.dms[principal]; asked || (set && !prefs.Ask) || (hasDM && now.Sub(last) < store.DMEvery) {
		return false, nil
	}
	f.dms[principal], f.answers[principal+"|"+room] = now, fakeAdviceRow{askedAt: now.UTC()}
	return true, nil
}

func (f *fakeAdvice) AdvicePrefs(_ context.Context, principal string) (store.AdvicePrefs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.prefs[principal]
	if !ok {
		return store.AdvicePrefs{Ask: true, Start: true}, nil
	}
	return p, nil
}

func (f *fakeAdvice) SetAdvicePrefs(ctx context.Context, principal string, ask, start *bool) error {
	p, _ := f.AdvicePrefs(ctx, principal)
	f.mu.Lock()
	defer f.mu.Unlock()
	if ask != nil {
		p.Ask = *ask
	}
	if start != nil {
		p.Start = *start
	}
	f.prefs[principal] = p
	return nil
}

func (f *fakeAdvice) AdviceDigest(_ context.Context, repository string, roomIDs []string, since time.Time) (store.AdviceDigest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := store.AdviceDigest{Answers: map[string]int{}}
	roomSet := make(map[string]bool, len(roomIDs))
	for _, id := range roomIDs {
		roomSet[id] = true
	}
	for k, a := range f.answers {
		_, room, ok := strings.Cut(k, "|")
		if ok && roomSet[room] && a.Answer != "" {
			out.Answers[a.Answer]++
		}
	}
	repo := strings.ToLower(repository)
	for _, tip := range f.tips {
		if tip.Repository != repo {
			continue
		}
		if !tip.UpdatedAt.IsZero() && tip.UpdatedAt.Before(since) {
			continue
		}
		out.TipsOffered++
		switch tip.State {
		case "used":
			out.TipsUsed++
		case "dismissed":
			out.TipsDismissed++
		}
		if tip.Kept {
			out.TipsKept++
		}
	}
	for _, fix := range f.fixes {
		if strings.ToLower(fix.Repository) == repo && fix.SentAt != nil && !fix.SentAt.Before(since) {
			out.FixesSent++
		}
	}
	return out, nil
}

func mustCatalogue(t *testing.T) []advice.Entry {
	t.Helper()
	entries, err := advice.Catalogue(nil)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func closedUnmerged() envelope.TaskFacts {
	return envelope.TaskFacts{Phase: "Closed", Source: "issue", Request: &envelope.RequestFact{},
		Issue: &envelope.IssueFact{Number: 7, URL: "https://github.com/acme/web/issues/7", Author: "someone", LabelledBy: "dev1"},
		PR:    &envelope.PRFact{Number: 12, URL: "https://github.com/acme/web/pull/12", ChangedFiles: 3}}
}

func endedRoom(t *testing.T, st AdviceStore, f envelope.TaskFacts) env {
	t.Helper()
	r := repoRoom(roomID, "acme/web")
	r.Spec.Owner = "human:dev1"
	entries := mustCatalogue(t)
	return setup(t, func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Rooms = roomClient(t, r)
		v.evs = []envelope.Event{{
			V: 1, Seq: 1, RoomID: roomID, Type: envelope.StateChanged, TS: time.Now().UTC(),
			Payload: envelope.TaskStatePayload(f),
		}}
		if st != nil {
			s.Advice, s.AdviceEntries = st, entries
		}
	})
}

func TestOnlyWhoStartedTheTaskIsAsked(t *testing.T) {
	st := newFakeAdvice()
	e := endedRoom(t, st, closedUnmerged())
	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); code != http.StatusOK || !strings.Contains(body, `"ask":true`) {
		t.Fatalf("who started it: %d %s", code, body)
	}
	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev2")); code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
		t.Fatalf("a teammate: %d %s", code, body)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice", `{"answer":"off_course"}`, header("dev2")); code != http.StatusForbidden {
		t.Fatalf("a teammate answers: %d", code)
	}
}

func TestAnAnswerBringsOneTip(t *testing.T) {
	st := newFakeAdvice()
	e := endedRoom(t, st, closedUnmerged())
	code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice", `{"answer":"off_course"}`, header("dev1"))
	if code != http.StatusOK || !strings.Contains(body, `"entry":"scope"`) || !strings.Contains(body, `"ask":false`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := doReq(t, e, http.MethodGet, "/api/advice", "", header("dev1")); code != http.StatusOK || !strings.Contains(body, `"new":true`) {
		t.Fatalf("bell before seen: %d %s", code, body)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/seen", "", header("dev1")); code != http.StatusNoContent {
		t.Fatalf("seen: %d", code)
	}
	if code, body := doReq(t, e, http.MethodGet, "/api/advice", "", header("dev1")); code != http.StatusOK || !strings.Contains(body, `"new":false`) {
		t.Fatalf("bell after seen: %d %s", code, body)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"scope","act":"dismissed"}`, header("dev1")); code != http.StatusNoContent {
		t.Fatalf("dismiss: %d", code)
	}
	if _, body = doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); strings.Contains(body, `"tip"`) {
		t.Fatalf("a dismissed tip shows: %s", body)
	}
	for _, bad := range []string{`{"answer":"sad"}`, `{"answer":"off_course","who":"dev2"}`} {
		if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice", bad, header("dev1")); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
}

func TestNothingWasWrongEndsTheQuestion(t *testing.T) {
	st := newFakeAdvice()
	e := endedRoom(t, st, closedUnmerged())
	if _, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); !strings.Contains(body, `"why":"closed"`) {
		t.Fatalf("the question does not say why: %s", body)
	}
	if code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice", `{"answer":"fine"}`, header("dev1")); code != http.StatusOK || strings.Contains(body, `"tip"`) || len(st.tips) != 0 {
		t.Fatalf("fine: %d %s", code, body)
	}
}

func TestAStoppedTaskBringsATipAndNoQuestion(t *testing.T) {
	f := closedUnmerged()
	f.Phase, f.Reason = "Escalated", "budget-task"
	st := newFakeAdvice()
	e := endedRoom(t, st, f)
	for range 2 { // a retried GET writes the same row, and never the tip
		if _, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); !strings.Contains(body, `"ask":false`) || !strings.Contains(body, `"entry":"smaller"`) || len(st.tips) != 0 {
			t.Fatalf("%s, %d tips", body, len(st.tips))
		}
	}
	// Kept without a word from the person: three such tasks are a repeated problem of the repository.
	if got := st.answers["human:dev1|"+roomID]; len(st.answers) != 1 || got.Answer != advice.Stopped || got.repository != "acme/web" {
		t.Fatalf("recorded %+v", st.answers)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"scope","act":"kept","room":"`+roomID+`"}`, header("dev1")); code != http.StatusNotFound {
		t.Fatalf("unmatched entry for stopped room: %d, want 404", code)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"smaller","act":"kept","room":"`+roomID+`"}`, header("dev1")); code != http.StatusNoContent || st.rows() == 0 {
		t.Fatalf("keeping stopped tip: %d, %d rows", code, st.rows())
	}
}

func TestAStoppedTaskRetriesRecordingRepository(t *testing.T) {
	f := closedUnmerged()
	f.Phase, f.Reason = "Escalated", "budget-task"
	st := newFakeAdvice()
	st.recordRepoErr = errors.New("transient db error")
	e := endedRoom(t, st, f)
	if code, _ := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); code != http.StatusServiceUnavailable {
		t.Fatalf("first GET with RecordAdviceRepository error: %d, want 503", code)
	}
	if got := st.answers["human:dev1|"+roomID]; got.Answer != advice.Stopped || got.repository != "" {
		t.Fatalf("after first GET: %+v, want stopped with empty repository", got)
	}
	st.mu.Lock()
	st.recordRepoErr = nil
	st.mu.Unlock()
	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); code != http.StatusOK || !strings.Contains(body, `"entry":"smaller"`) {
		t.Fatalf("second GET: %d %s", code, body)
	}
	if got := st.answers["human:dev1|"+roomID]; got.Answer != advice.Stopped || got.repository != "acme/web" {
		t.Fatalf("after retry: %+v, want stopped with acme/web", got)
	}
}

func TestASecondStoppedTaskKeepsItsOwnTip(t *testing.T) {
	f := closedUnmerged()
	f.Phase, f.Reason = "Escalated", "budget-task"
	st := newFakeAdvice()
	st.offer(store.Tip{Principal: "human:dev1", Repository: "acme/web", Entry: "smaller", Pain: "stopped", RoomID: "aaaaaaaa", State: "used"})
	e := endedRoom(t, st, f)
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"smaller","act":"kept","room":"`+roomID+`"}`, header("dev1")); code != http.StatusNoContent {
		t.Fatalf("keep: %d", code)
	}
	if _, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); !strings.Contains(body, `"kept":true`) {
		t.Fatalf("a reload offers it again: %s", body)
	}
}

func TestTheAskSwitchCoversAStoppedTask(t *testing.T) {
	f := closedUnmerged()
	f.Phase, f.Reason = "Escalated", "budget-task"
	st := newFakeAdvice()
	st.prefs["human:dev1"] = store.AdvicePrefs{Start: true}
	if _, body := doReq(t, endedRoom(t, st, f), http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); strings.TrimSpace(body) != `{"ask":false}` || st.rows() != 0 {
		t.Fatalf("switched off, still shown or recorded: %s, %d rows", body, st.rows())
	}
}

func TestAGoodTaskBringsNothing(t *testing.T) {
	f := closedUnmerged()
	f.Phase = "Merged"
	st := newFakeAdvice()
	e := endedRoom(t, st, f)
	if _, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); strings.TrimSpace(body) != `{"ask":false}` || st.rows() != 0 {
		t.Fatalf("%s, %d rows", body, st.rows())
	}
}

func TestAdviceOffServesNothing(t *testing.T) {
	e := endedRoom(t, nil, closedUnmerged())
	for _, path := range []string{"/api/advice", "/api/rooms/" + roomID + "/advice"} {
		if code, _ := doReq(t, e, http.MethodGet, path, "", header("dev1")); code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, code)
		}
	}
	if code, body := doReq(t, e, http.MethodGet, "/api/install", "", header("dev1")); code != http.StatusOK || !strings.Contains(body, `"recommendations":false`) {
		t.Fatalf("install recommendations capability: %d %s", code, body)
	}
}

func TestTheNextStartShowsTheTipOnce(t *testing.T) {
	st := newFakeAdvice()
	st.offer(store.Tip{Principal: "human:dev1", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: roomID, State: "open", Fresh: true})
	s := &Server{Advice: st, AdviceEntries: mustCatalogue(t)}
	p := authn.Principal{ID: "human:dev1", Kind: envelope.ActorHuman}
	if got := s.startTip(t.Context(), p, "acme/other"); got != nil {
		t.Fatalf("another repository: %+v", got)
	}
	if got := s.startTip(t.Context(), p, "Acme/Web"); got == nil || got.Entry != "scope" {
		t.Fatalf("the next start: %+v", got)
	}
	if got := s.startTip(t.Context(), p, "acme/web"); got != nil {
		t.Fatalf("shown twice: %+v", got)
	}
	p.Sponsored = true
	if got := s.startTip(t.Context(), p, "acme/web"); got != nil {
		t.Fatalf("a sponsored caller: %+v", got)
	}
}

func TestThePageShowsTheTipBeforeAPlan(t *testing.T) {
	st := newFakeAdvice()
	st.offer(store.Tip{Principal: "human:dev1", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: roomID, State: "open", Fresh: true})
	e := endedRoom(t, st, closedUnmerged())
	due := func(want bool) {
		t.Helper()
		code, body := doReq(t, e, http.MethodGet, "/api/advice", "", header("dev1"))
		if code != http.StatusOK || strings.Contains(body, `"atStart":true`) != want {
			t.Fatalf("due at the start, want %v: %d %s", want, code, body)
		}
	}
	due(true)
	_ = st.SetAdvicePrefs(t.Context(), "human:dev1", nil, new(false))
	due(false)
	_ = st.SetAdvicePrefs(t.Context(), "human:dev1", nil, new(true))
	if code, body := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"scope","act":"shown"}`, header("dev1")); code != http.StatusNoContent {
		t.Fatalf("shown: %d %s", code, body)
	}
	due(false)
}

// The bell says once that a problem repeats, to the people whose tasks are counted, and points at the
// repository's Suggestions, where anything is done about it.
func TestTheBellSaysAProblemRepeats(t *testing.T) {
	now := time.Now().UTC()
	st := newFakeAdvice()
	repeat(st, now, advice.OffCourse, "dev1", "dev1", "maint", "dev3")
	e := setupAdviceFixes(t, st, &fakeAdviceFixSender{}, now)
	bell := func(user string) (lines []repeatedLine, tips int) {
		t.Helper()
		code, body := doReq(t, e, http.MethodGet, "/api/advice", "", header(user))
		var out struct {
			Tips     []adviceTip    `json:"tips"`
			Repeated []repeatedLine `json:"repeated"`
		}
		if err := json.Unmarshal([]byte(body), &out); code != http.StatusOK || err != nil || out.Repeated == nil {
			t.Fatalf("%s: %d %s", user, code, body)
		}
		return out.Repeated, len(out.Tips)
	}
	act := func(method, path, body string) {
		t.Helper()
		if code, got := doReq(t, e, method, path, body, header("dev1")); code != http.StatusNoContent {
			t.Fatalf("%s %s: %d %s", method, path, code, got)
		}
	}

	line := repeatedLine{Repository: "acme/web", Entry: "repeated-off-course", Pain: advice.OffCourse, Count: 4, New: true}
	for range 2 { // new until the bell is opened, and never a tip
		if got, tips := bell("dev1"); !slices.Equal(got, []repeatedLine{line}) || tips != 0 {
			t.Fatalf("dev1's bell holds %+v and %d tips", got, tips)
		}
	}
	for _, user := range []string{"dev2", "dev3"} { // none of the tasks, or no longer a reader
		if got, _ := bell(user); len(got) != 0 {
			t.Fatalf("%s sees %+v", user, got)
		}
	}
	// Only dismissed is accepted for repeated-* entries so advice_tips and metrics are not polluted.
	for _, bad := range []string{"shown", "kept", "used"} {
		body := `{"repository":"acme/web","entry":"repeated-off-course","act":"` + bad + `"}`
		if code, got := doReq(t, e, http.MethodPost, "/api/advice/tips", body, header("dev1")); code != http.StatusBadRequest {
			t.Fatalf("POST repeated act=%s: %d %s, want 400", bad, code, got)
		}
	}
	if got, _ := bell("dev1"); !slices.Equal(got, []repeatedLine{line}) {
		t.Fatalf("rejected acts altered dev1's bell: %+v", got)
	}
	act(http.MethodPost, "/api/advice/seen", "")
	line.New = false
	if got, _ := bell("dev1"); !slices.Equal(got, []repeatedLine{line}) {
		t.Fatalf("once opened: %+v", got)
	}
	act(http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"repeated-off-course","act":"dismissed"}`)
	if got, _ := bell("dev1"); len(got) != 0 {
		t.Fatalf("once hidden: %+v", got)
	}
	if got, _ := bell("maint"); len(got) != 1 {
		t.Fatalf("dev1 hid it for maint too: %+v", got)
	}
	if code, body := actOnFix(t, e, "maint", "agents-scope", "dismiss"); code != http.StatusNoContent {
		t.Fatalf("dismiss: %d %s", code, body)
	}
	if got, _ := bell("maint"); len(got) != 0 {
		t.Fatalf("nothing is left to do about it, and the bell says %+v", got)
	}
}

func TestStartTipLine(t *testing.T) {
	if got := startTipLine(nil); got != "" {
		t.Fatalf("nil tip: %q", got)
	}
	s := &Server{AdviceEntries: mustCatalogue(t)}
	got := startTipLine(s.tipView(store.Tip{Entry: "scope", Pain: advice.OffCourse, State: "open"}))
	if want := "\n\nLast time this went off course. Say what to leave alone: a path or a feature."; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	for _, e := range s.AdviceEntries {
		if v := s.tipView(store.Tip{Entry: e.ID, Pain: e.Pain, State: "open"}); strings.Contains(v.StartLine, "ext time") {
			t.Errorf("%s speaks of next time at the start: %q", e.ID, v.StartLine)
		}
	}
}

func TestThePlanFirstTipAsksForAPlan(t *testing.T) {
	for _, e := range mustCatalogue(t) {
		want := ""
		if e.ID == "plan-first" {
			want = intake.OutcomePlanFirst
		}
		if got := intake.InferOutcome("Fix the login page\n" + e.Insert); got != want {
			t.Errorf("%s: %q asks for %q, want %q", e.ID, e.Insert, got, want)
		}
	}
}
