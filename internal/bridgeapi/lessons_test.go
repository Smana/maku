// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/lessons"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

type fakeLessonStore struct {
	mu       sync.Mutex
	taught   []store.LessonInput
	bySource map[string]store.Lesson
	actions  []store.LessonActorAction
	recalls  []store.LessonRecall

	teachOut     store.Lesson
	teachErr     error
	actOut       store.Lesson
	actErr       error
	recallOut    store.LessonRecallResult
	recallErr    error
	codifyingOut []store.Lesson
	codifyingErr error
	finishCalls  []struct {
		repo   string
		number int
		merged bool
	}
	finishOut store.Lesson
	finishErr error
	getOut    store.Lesson
	getErr    error
	codifyPR  []int
	setErr    error
}

func (f *fakeLessonStore) GetLesson(_ context.Context, repository string, number int) (store.Lesson, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return store.Lesson{}, f.getErr
	}
	out := f.getOut
	out.Repository, out.Number = repository, number
	return out, nil
}

func (f *fakeLessonStore) SetCodifyPROnce(_ context.Context, _ string, number, pr int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.setErr != nil:
		return f.setErr
	case f.getErr != nil:
		return f.getErr
	case f.getOut.CodifyPR != nil && *f.getOut.CodifyPR != pr:
		return &lessons.RefusedError{Code: lessons.BadTransition, Detail: "already being codified by #" + strconv.Itoa(*f.getOut.CodifyPR)}
	}
	f.codifyPR = append(f.codifyPR, number, pr)
	return nil
}

func (f *fakeLessonStore) TeachLessonOnce(_ context.Context, in store.LessonInput) (store.Lesson, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if in.SourceURL != "" && (in.Origin == "" || in.Origin == "taught") {
		key := strings.ToLower(in.Repository) + "\x00" + in.SourceURL
		if existing, ok := f.bySource[key]; ok {
			return existing, false, nil
		}
	}
	f.taught = append(f.taught, in)
	if f.teachErr != nil {
		return store.Lesson{}, false, f.teachErr
	}
	out := f.teachOut
	if out.Number == 0 {
		out.Number = len(f.taught)
		out.Version = 1
		out.Repository = strings.ToLower(in.Repository)
		out.State = lessons.Active
		out.Text = in.Text
		out.Class = in.Class
		out.Paths = in.Paths
		out.DataClass = in.DataClass
		out.Origin = in.Origin
		out.TaughtBy = in.Author
		out.SourceURL = in.SourceURL
	}
	if in.SourceURL != "" && (in.Origin == "" || in.Origin == "taught") {
		if f.bySource == nil {
			f.bySource = map[string]store.Lesson{}
		}
		f.bySource[strings.ToLower(in.Repository)+"\x00"+in.SourceURL] = out
	}
	return out, true, nil
}

func (f *fakeLessonStore) ActOnLesson(_ context.Context, repository string, number int, a store.LessonActorAction) (store.Lesson, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actions = append(f.actions, a)
	if f.actErr != nil {
		return store.Lesson{}, f.actErr
	}
	out := f.actOut
	if out.Number == 0 {
		out.Repository = strings.ToLower(repository)
		out.Number = number
		out.Version = 1
		out.State = lessons.Stopped
		out.Text = "Run task chart:check."
	}
	return out, nil
}

func (f *fakeLessonStore) RecallLessons(_ context.Context, req store.LessonRecall) (store.LessonRecallResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recalls = append(f.recalls, req)
	if f.recallErr != nil {
		return store.LessonRecallResult{}, f.recallErr
	}
	return f.recallOut, nil
}

func (f *fakeLessonStore) CodifyingLessons(context.Context) ([]store.Lesson, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.codifyingErr != nil {
		return nil, f.codifyingErr
	}
	return f.codifyingOut, nil
}

func (f *fakeLessonStore) FinishCodify(_ context.Context, repository string, number int, merged bool) (store.Lesson, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finishCalls = append(f.finishCalls, struct {
		repo   string
		number int
		merged bool
	}{repo: repository, number: number, merged: merged})
	if f.finishErr != nil {
		return store.Lesson{}, f.finishErr
	}
	out := f.finishOut
	if out.Number == 0 {
		out.Repository = strings.ToLower(repository)
		out.Number = number
		out.Version = 1
		out.Text = "Run task chart:check."
		if merged {
			out.State = lessons.Codified
			pr := 91
			out.CodifyPR = &pr
		} else {
			out.State = lessons.Active
		}
	}
	return out, nil
}

func TestLessonRoutesRefuseOtherSystemCallers(t *testing.T) {
	s, _, _ := newServer(t)
	s.OutputClient = factory
	s.Lessons = &fakeLessonStore{}
	h := s.Routes()

	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/v1/lessons", map[string]any{"repository": "Smana/maku", "text": "Run checks", "author": "alice"}},
		{http.MethodPost, "/v1/lessons/Smana/maku/1/actions", map[string]any{"action": "stop", "actor": "alice"}},
		{http.MethodPost, "/v1/lessons/recall", map[string]any{"repository": "Smana/maku", "dataClass": "public", "roomID": room, "runID": runA}},
		{http.MethodGet, "/v1/lessons/codifying", nil},
		{http.MethodPost, "/v1/lessons/Smana/maku/1/codified", map[string]any{"merged": true}},
		{http.MethodGet, "/v1/lessons/Smana/maku/3", nil},
		{http.MethodPost, "/v1/lessons/Smana/maku/3/codifying", map[string]any{"pr": 42}},
	} {
		t.Run(tc.path+"/no-token", func(t *testing.T) {
			rec := call(t, h, tc.method, tc.path, "", tc.body)
			if rec.Code != http.StatusUnauthorized || reason(t, rec) != wire.ReasonUnauthenticated {
				t.Fatalf("got %d %s, want 401 %s", rec.Code, reason(t, rec), wire.ReasonUnauthenticated)
			}
		})
		t.Run(tc.path+"/other-system", func(t *testing.T) {
			rec := call(t, h, tc.method, tc.path, "sys:system:runlore", tc.body)
			if rec.Code != http.StatusForbidden || reason(t, rec) != wire.ReasonNotPermitted {
				t.Fatalf("got %d %s, want 403 %s", rec.Code, reason(t, rec), wire.ReasonNotPermitted)
			}
		})
	}
}

func TestLessonRoutesAnswerDisabled(t *testing.T) {
	s, _, _ := newServer(t)
	s.OutputClient = factory
	// s.Lessons is nil
	h := s.Routes()

	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/v1/lessons", map[string]any{"repository": "Smana/maku", "text": "Run checks", "author": "alice"}},
		{http.MethodPost, "/v1/lessons/Smana/maku/1/actions", map[string]any{"action": "stop", "actor": "alice"}},
		{http.MethodPost, "/v1/lessons/recall", map[string]any{"repository": "Smana/maku", "dataClass": "public", "roomID": room, "runID": runA}},
		{http.MethodGet, "/v1/lessons/codifying", nil},
		{http.MethodPost, "/v1/lessons/Smana/maku/1/codified", map[string]any{"merged": true}},
		{http.MethodGet, "/v1/lessons/Smana/maku/3", nil},
		{http.MethodPost, "/v1/lessons/Smana/maku/3/codifying", map[string]any{"pr": 42}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := call(t, h, tc.method, tc.path, "sys:"+factory, tc.body)
			if rec.Code != http.StatusNotFound || reason(t, rec) != wire.ReasonLearningDisabled {
				t.Fatalf("got %d %s, want 404 %s", rec.Code, reason(t, rec), wire.ReasonLearningDisabled)
			}
		})
	}
}

func TestTeachRouteCleansAndRefuses(t *testing.T) {
	s, _, _ := newServer(t)
	st := &fakeLessonStore{}
	s.OutputClient = factory
	s.Lessons = st
	h := s.Routes()

	// 600-byte text is refused by CleanText without calling the store.
	rec := call(t, h, http.MethodPost, "/v1/lessons", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"text":       strings.Repeat("a", 600),
		"author":     "alice",
		"dataClass":  "public",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversize text = %d %s, want 422", rec.Code, rec.Body.String())
	}
	var ref struct {
		Error  string `json:"error"`
		Code   string `json:"code"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ref); err != nil || ref.Error != wire.ReasonLessonRefused || ref.Code != string(lessons.TextTooLong) || !strings.Contains(ref.Detail, "600") {
		t.Fatalf("refusal = %+v (err=%v)", ref, err)
	}
	if len(st.taught) != 0 {
		t.Fatalf("store called on refused text: %d", len(st.taught))
	}

	// Secret is refused without quoting it.
	secret := "ghp_aB3dE6fG9hI2jK5lM8nO1pQ4rS7tU0vW3xY6"
	rec = call(t, h, http.MethodPost, "/v1/lessons", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"text":       "Use token " + secret,
		"author":     "alice",
	})
	if rec.Code != http.StatusUnprocessableEntity || reason(t, rec) != wire.ReasonLessonRefused || strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("secret refusal = %d %s", rec.Code, rec.Body.String())
	}

	// Valid teach succeeds with 201 and cleaned text.
	exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(t.Context()) }()
	m, err := metrics.New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.Metrics = m

	rec = call(t, h, http.MethodPost, "/v1/lessons", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"text":       "  Run\n task   chart:check  ",
		"class":      "docs",
		"paths":      []string{"charts/**"},
		"dataClass":  "public",
		"author":     "alice",
		"sourceURL":  "https://github.com/Smana/maku/pull/1#issuecomment-2",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid teach = %d %s, want 201", rec.Code, rec.Body.String())
	}
	var out struct {
		Lesson struct {
			ID      string   `json:"id"`
			Number  int      `json:"number"`
			Version int      `json:"version"`
			Text    string   `json:"text"`
			Class   string   `json:"class"`
			Paths   []string `json:"paths"`
			State   string   `json:"state"`
		} `json:"lesson"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Lesson.ID != "L-1" || out.Lesson.Number != 1 || out.Lesson.Text != "Run task chart:check" || out.Lesson.Class != "docs" || out.Lesson.State != "active" {
		t.Fatalf("lesson = %+v", out.Lesson)
	}

	// Replaying the same sourceURL returns 201 with the same lesson and does not double-count teach metric.
	rec = call(t, h, http.MethodPost, "/v1/lessons", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"text":       "Run task chart:check",
		"class":      "docs",
		"paths":      []string{"charts/**"},
		"dataClass":  "public",
		"author":     "alice",
		"sourceURL":  "https://github.com/Smana/maku/pull/1#issuecomment-2",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("replay teach = %d %s, want 201", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Lesson.ID != "L-1" || out.Lesson.Number != 1 {
		t.Fatalf("replay lesson = %+v, want L-1", out.Lesson)
	}
	mrec := call(t, exp.Handler(), http.MethodGet, "/metrics", "", nil)
	if !strings.Contains(mrec.Body.String(), `maku_learning_actions_total{action="teach",repository="smana/maku"} 1`) {
		t.Fatalf("teach metric double-counted or missing:\n%s", mrec.Body.String())
	}

	// LimitReached from store maps to 422 lesson_refused.
	st.teachErr = &lessons.RefusedError{Code: lessons.LimitReached, Detail: "200 open lessons (limit 200)"}
	rec = call(t, h, http.MethodPost, "/v1/lessons", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"text":       "One too many",
		"author":     "alice",
	})
	if rec.Code != http.StatusUnprocessableEntity || reason(t, rec) != wire.ReasonLessonRefused {
		t.Fatalf("limit reached = %d %s", rec.Code, rec.Body.String())
	}
}

func TestStopLessonRoute(t *testing.T) {
	s, _, _ := newServer(t)
	st := &fakeLessonStore{}
	s.OutputClient = factory
	s.Lessons = st
	h := s.Routes()

	rec := call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/3/actions", "sys:"+factory, map[string]any{
		"action": "stop",
		"actor":  "alice",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("stop = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if len(st.actions) != 1 || st.actions[0].Action != lessons.Stop || st.actions[0].Actor != "alice" {
		t.Fatalf("actions = %+v", st.actions)
	}

	st.actErr = store.ErrNoLesson
	rec = call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/99/actions", "sys:"+factory, map[string]any{
		"action": "stop",
		"actor":  "alice",
	})
	if rec.Code != http.StatusNotFound || reason(t, rec) != wire.ReasonNoLesson {
		t.Fatalf("missing = %d %s, want 404 %s", rec.Code, rec.Body.String(), wire.ReasonNoLesson)
	}
}

func TestRecallRouteBounds(t *testing.T) {
	s, _, _ := newServer(t)
	st := &fakeLessonStore{
		recallOut: store.LessonRecallResult{
			Outcome: "served",
			Omitted: 1,
			Lessons: []store.Lesson{{
				Repository: "smana/maku",
				Number:     12,
				Version:    2,
				State:      lessons.Active,
				Text:       "Run checks",
				Class:      "docs",
				Paths:      []string{"charts/**"},
				UpdatedAt:  time.Now(),
			}},
		},
	}
	s.OutputClient = factory
	s.Lessons = st
	h := s.Routes()

	// Unknown field -> 400
	rec := call(t, h, http.MethodPost, "/v1/lessons/recall", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"dataClass":  "public",
		"roomID":     room,
		"runID":      runA,
		"extraField": true,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// Body over 16 KiB -> 413
	rec = call(t, h, http.MethodPost, "/v1/lessons/recall", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"dataClass":  "public",
		"class":      strings.Repeat("x", 17<<10),
		"roomID":     room,
		"runID":      runA,
	})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize body = %d %s, want 413", rec.Code, rec.Body.String())
	}

	// Valid recall -> 200 {outcome, lessons, omitted}
	rec = call(t, h, http.MethodPost, "/v1/lessons/recall", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"dataClass":  "public",
		"class":      "docs",
		"roomID":     room,
		"runID":      runA,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("recall = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var out struct {
		Outcome string `json:"outcome"`
		Omitted int    `json:"omitted"`
		Lessons []struct {
			ID      string   `json:"id"`
			Version int      `json:"version"`
			Text    string   `json:"text"`
			Class   string   `json:"class"`
			Paths   []string `json:"paths"`
		} `json:"lessons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Outcome != "served" || out.Omitted != 1 || len(out.Lessons) != 1 || out.Lessons[0].ID != "L-12" || out.Lessons[0].Version != 2 {
		t.Fatalf("recall reply = %+v", out)
	}

	// Store failure -> 503
	st.recallErr = errors.New("db down")
	rec = call(t, h, http.MethodPost, "/v1/lessons/recall", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"dataClass":  "public",
		"roomID":     room,
		"runID":      runA,
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("store error = %d %s, want 503", rec.Code, rec.Body.String())
	}
}

func TestCodifyingAndFinishCodifyRoutes(t *testing.T) {
	s, _, _ := newServer(t)
	prNum := 91
	st := &fakeLessonStore{
		codifyingOut: []store.Lesson{{
			Repository: "smana/maku",
			Number:     12,
			Version:    2,
			State:      lessons.Active,
			Text:       "Run task chart:check.",
			Class:      "docs",
			CodifyPR:   &prNum,
		}},
	}
	exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(t.Context()) }()
	m, err := metrics.New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.OutputClient = factory
	s.Lessons = st
	s.Metrics = m
	h := s.Routes()

	rec := call(t, h, http.MethodGet, "/v1/lessons/codifying", "sys:"+factory, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/lessons/codifying = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var listOut struct {
		Lessons []bridgeLesson `json:"lessons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listOut); err != nil {
		t.Fatal(err)
	}
	if len(listOut.Lessons) != 1 || listOut.Lessons[0].Repository != "smana/maku" || listOut.Lessons[0].Number != 12 ||
		listOut.Lessons[0].CodifyPR == nil || *listOut.Lessons[0].CodifyPR != 91 {
		t.Fatalf("codifying = %+v", listOut.Lessons)
	}

	// Unknown field -> 400
	rec = call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/12/codified", "sys:"+factory, map[string]any{"merged": true, "extra": 1})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// Unmerged close -> 200 active, no codify metric.
	rec = call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/12/codified", "sys:"+factory, map[string]any{"merged": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("unmerged finish = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var finishOut struct {
		Lesson bridgeLesson `json:"lesson"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &finishOut); err != nil {
		t.Fatal(err)
	}
	if finishOut.Lesson.State != "active" || finishOut.Lesson.CodifyPR != nil {
		t.Fatalf("unmerged lesson = %+v", finishOut.Lesson)
	}

	// Merged -> 200 codified, records LearningAction(codify).
	rec = call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/12/codified", "sys:"+factory, map[string]any{"merged": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("merged finish = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &finishOut); err != nil {
		t.Fatal(err)
	}
	if finishOut.Lesson.State != "codified" || len(st.finishCalls) != 2 || !st.finishCalls[1].merged {
		t.Fatalf("merged lesson = %+v calls=%+v", finishOut.Lesson, st.finishCalls)
	}

	// Verify codify action metric was recorded once (for merged=true only).
	mrec := call(t, exp.Handler(), http.MethodGet, "/metrics", "", nil)
	if !strings.Contains(mrec.Body.String(), `maku_learning_actions_total{action="codify",repository="smana/maku"} 1`) {
		t.Fatalf("metrics missing codify action counter:\n%s", mrec.Body.String())
	}

	// Missing lesson -> 404 no_lesson.
	st.finishErr = store.ErrNoLesson
	rec = call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/99/codified", "sys:"+factory, map[string]any{"merged": true})
	if rec.Code != http.StatusNotFound || reason(t, rec) != wire.ReasonNoLesson {
		t.Fatalf("missing = %d %s, want 404 %s", rec.Code, rec.Body.String(), wire.ReasonNoLesson)
	}
}

// Skills design D11: the factory reads a lesson a skill request names, and marks it codifying on the
// skill's pull request so the codify watcher finishes it on merge.
func TestReadALessonAndMarkItCodifying(t *testing.T) {
	s, _, _ := newServer(t)
	s.OutputClient = factory
	st := &fakeLessonStore{getOut: store.Lesson{Version: 2, State: lessons.Active, Text: "Run task chart:check", DataClass: "internal"}}
	s.Lessons = st
	h := s.Routes()

	rec := call(t, h, http.MethodGet, "/v1/lessons/Smana/maku/3", "sys:"+factory, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"dataClass":"internal"`) ||
		!strings.Contains(rec.Body.String(), `"id":"L-3"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	rec = call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/3/codifying", "sys:"+factory, map[string]any{"pr": 42})
	if rec.Code != http.StatusOK || !reflect.DeepEqual(st.codifyPR, []int{3, 42}) {
		t.Fatalf("got %d %s, marks %v", rec.Code, rec.Body, st.codifyPR)
	}

	st.getErr = store.ErrNoLesson
	if rec := call(t, h, http.MethodGet, "/v1/lessons/Smana/maku/9", "sys:"+factory, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing lesson: %d", rec.Code)
	}
	st.getErr = nil
	st.setErr = &lessons.RefusedError{Code: lessons.BadTransition, Detail: "cannot codify a stopped lesson"}
	if rec := call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/3/codifying", "sys:"+factory, map[string]any{"pr": 42}); rec.Code != http.StatusUnprocessableEntity ||
		reason(t, rec) != wire.ReasonLessonRefused {
		t.Fatalf("a stopped lesson: %d %s, want 422 %s", rec.Code, rec.Body, wire.ReasonLessonRefused)
	}
	st.setErr = nil
	for name, pr := range map[string]int64{"pr 0": 0, "pr past int32": math.MaxInt32 + 1} {
		if rec := call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/3/codifying", "sys:"+factory, map[string]any{"pr": pr}); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d, want 400", name, rec.Code)
		}
	}
}

// A lesson number past the store's integer column is a bad request on every lesson route, never a
// store failure (500).
func TestALessonNumberPastInt32IsABadRequest(t *testing.T) {
	s, _, _ := newServer(t)
	s.OutputClient = factory
	s.Lessons = &fakeLessonStore{getOut: store.Lesson{Version: 1, State: lessons.Active}}
	h := s.Routes()
	past := strconv.Itoa(math.MaxInt32 + 1)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/v1/lessons/Smana/maku/" + past, nil},
		{http.MethodPost, "/v1/lessons/Smana/maku/" + past + "/codifying", map[string]any{"pr": 42}},
		{http.MethodPost, "/v1/lessons/Smana/maku/" + past + "/codified", map[string]any{"merged": true}},
		{http.MethodPost, "/v1/lessons/Smana/maku/" + past + "/actions", map[string]any{"action": "stop", "actor": "Smana"}},
	} {
		if rec := call(t, h, c.method, c.path, "sys:"+factory, c.body); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s %s: %d %s, want 400", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

// Ruling R9: a lesson already being codified by another pull request, such as a steering one, is
// not taken over; the read shows that pull request, and marking it again with the same one is a no-op.
func TestMarkCodifyingNeverTakesOverAnotherPullRequest(t *testing.T) {
	s, _, _ := newServer(t)
	s.OutputClient = factory
	steering := 7
	st := &fakeLessonStore{getOut: store.Lesson{Version: 1, State: lessons.Active, Text: "Run task chart:check", CodifyPR: &steering}}
	s.Lessons = st
	h := s.Routes()

	rec := call(t, h, http.MethodGet, "/v1/lessons/Smana/maku/3", "sys:"+factory, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"codifyPR":7`) {
		t.Fatalf("read: got %d %s", rec.Code, rec.Body)
	}
	rec = call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/3/codifying", "sys:"+factory, map[string]any{"pr": 42})
	if rec.Code != http.StatusUnprocessableEntity || reason(t, rec) != wire.ReasonLessonRefused || len(st.codifyPR) != 0 {
		t.Fatalf("another pr: got %d %s, marks %v", rec.Code, rec.Body, st.codifyPR)
	}
	rec = call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/3/codifying", "sys:"+factory, map[string]any{"pr": 7})
	if rec.Code != http.StatusOK {
		t.Fatalf("same pr: got %d %s", rec.Code, rec.Body)
	}
	st.getErr = store.ErrNoLesson
	if rec := call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/9/codifying", "sys:"+factory, map[string]any{"pr": 42}); rec.Code != http.StatusNotFound {
		t.Fatalf("missing lesson: %d", rec.Code)
	}
}
