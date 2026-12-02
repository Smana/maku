// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/codify"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/lessons"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

type memLessonStore struct {
	mu      sync.Mutex
	lessons map[string][]store.Lesson
	recalls map[string][]store.LessonRecallRun
	omitted map[string]int
	taught  []store.LessonInput
	actions []store.LessonActorAction
	err     error
}

func newMemLessonStore() *memLessonStore {
	return &memLessonStore{
		lessons: map[string][]store.Lesson{},
		recalls: map[string][]store.LessonRecallRun{},
		omitted: map[string]int{},
	}
}

func (m *memLessonStore) TeachLesson(_ context.Context, in store.LessonInput) (store.Lesson, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return store.Lesson{}, m.err
	}
	repo := strings.ToLower(in.Repository)
	m.taught = append(m.taught, in)
	n := len(m.lessons[repo]) + 1
	now := time.Now().UTC()
	l := store.Lesson{
		Repository: repo,
		Number:     n,
		Version:    1,
		State:      lessons.Active,
		Text:       in.Text,
		Class:      in.Class,
		DataClass:  in.DataClass,
		Origin:     in.Origin,
		TaughtBy:   in.Author,
		SourceURL:  in.SourceURL,
		Paths:      in.Paths,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	m.lessons[repo] = append(m.lessons[repo], l)
	return l, nil
}

func (m *memLessonStore) ListLessons(_ context.Context, repository string, states []lessons.State) ([]store.Lesson, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	repo := strings.ToLower(repository)
	var out []store.Lesson
	for _, l := range m.lessons[repo] {
		if len(states) > 0 {
			matched := false
			for _, s := range states {
				if l.State == s {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, l)
	}
	return out, nil
}

func (m *memLessonStore) ActOnLessonOnce(_ context.Context, repository string, number int, a store.LessonActorAction) (store.Lesson, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return store.Lesson{}, false, m.err
	}
	m.actions = append(m.actions, a)
	repo := strings.ToLower(repository)
	for i := range m.lessons[repo] {
		l := &m.lessons[repo][i]
		if l.Number != number {
			continue
		}
		if a.Action == lessons.NotRelevant {
			for _, v := range l.Votes {
				if v.Actor == a.Actor {
					return *l, false, nil
				}
			}
			l.Votes = append(l.Votes, store.LessonVote{Actor: a.Actor, RoomID: a.RoomID, At: time.Now().UTC()})
			l.NotRelevantCount = len(l.Votes)
			if l.NotRelevantCount >= 3 && l.State == lessons.Active {
				l.State = lessons.Suspended
				l.UpdatedAt = time.Now().UTC()
			}
			return *l, true, nil
		}
		next, err := lessons.Transition(l.State, a.Action)
		if err != nil {
			return store.Lesson{}, false, &lessons.RefusedError{
				Code:   lessons.BadTransition,
				Detail: "cannot " + string(a.Action) + " a " + string(l.State) + " lesson",
			}
		}
		l.State = next
		if a.Action == lessons.Resume {
			l.NotRelevantCount = 0
			l.Votes = nil
		}
		l.UpdatedAt = time.Now().UTC()
		return *l, true, nil
	}
	return store.Lesson{}, false, store.ErrNoLesson
}

func (m *memLessonStore) GetLesson(_ context.Context, repository string, number int) (store.Lesson, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return store.Lesson{}, m.err
	}
	repo := strings.ToLower(repository)
	for _, l := range m.lessons[repo] {
		if l.Number == number {
			return l, nil
		}
	}
	return store.Lesson{}, store.ErrNoLesson
}

func (m *memLessonStore) EditLesson(_ context.Context, repository string, number, expectedVersion int, in store.LessonEdit) (store.Lesson, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return store.Lesson{}, m.err
	}
	repo := strings.ToLower(repository)
	for i := range m.lessons[repo] {
		l := &m.lessons[repo][i]
		if l.Number != number {
			continue
		}
		if l.Version != expectedVersion {
			return store.Lesson{}, store.ErrLessonVersionConflict
		}
		if l.State == lessons.Codified || l.State == lessons.Dismissed {
			return store.Lesson{}, &lessons.RefusedError{
				Code:   lessons.BadTransition,
				Detail: "cannot edit a " + string(l.State) + " lesson",
			}
		}
		if in.Text != nil {
			l.Text = *in.Text
		}
		if in.Class != nil {
			l.Class = *in.Class
		}
		if in.Paths != nil {
			l.Paths = append([]string(nil), (*in.Paths)...)
		}
		l.Version++
		l.TaughtBy = in.Author
		l.UpdatedAt = time.Now().UTC()
		return *l, nil
	}
	return store.Lesson{}, store.ErrNoLesson
}

func (m *memLessonStore) LatestOmittedRecallRun(_ context.Context, repository string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return 0, m.err
	}
	return m.omitted[strings.ToLower(repository)], nil
}

func (m *memLessonStore) SetCodifyPR(_ context.Context, repository string, number, pr int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	repo := strings.ToLower(repository)
	for i := range m.lessons[repo] {
		l := &m.lessons[repo][i]
		if l.Number != number {
			continue
		}
		if l.State != lessons.Active {
			return &lessons.RefusedError{Code: lessons.BadTransition, Detail: "cannot codify"}
		}
		l.CodifyPR = &pr
		return nil
	}
	return store.ErrNoLesson
}

func (m *memLessonStore) RoomLessons(_ context.Context, room string) ([]store.LessonRecallRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	return append([]store.LessonRecallRun(nil), m.recalls[room]...), nil
}

func lessonsSetup(t *testing.T, st *memLessonStore, enabled bool) env {
	t.Helper()
	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	return setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		w := world(map[string][]string{"Smana/maku": {"alice", "bob"}})
		w.writes = map[string][]string{"Smana/maku": {"bob"}}
		w.unlinked["carol"] = true
		w.gate(s)
		s.UI = fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html>rooms</html>")}}
		s.LearningEnabled = enabled
		if st != nil {
			s.Lessons = st
		}
		s.LessonRedactor = red
	})
}

func TestLearningPageIsAlwaysServed(t *testing.T) {
	e := lessonsSetup(t, nil, false)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/learning", nil)
	rec := httptest.NewRecorder()
	e.srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html") {
		t.Fatalf("GET /learning = %d %s, want 200 HTML", rec.Code, rec.Body.String())
	}
}

func TestDisabledAnswersEnabledFalse(t *testing.T) {
	e := lessonsSetup(t, nil, false)

	for _, path := range []string{"/api/lessons?repo=Smana/maku", "/api/rooms/" + roomID + "/lessons"} {
		code, body := get(t, e, path, as("bob", false))
		var out struct {
			Enabled bool `json:"enabled"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || out.Enabled {
			t.Fatalf("GET %s when disabled = %d %s", path, code, body)
		}
	}

	for _, tc := range []struct {
		path string
		body any
	}{
		{"/api/lessons", map[string]any{"repository": "Smana/maku", "text": "Run checks"}},
		{"/api/lessons/Smana/maku/1/actions", map[string]any{"action": "stop"}},
	} {
		code, body := sendJSON(t, e, http.MethodPost, tc.path, as("bob", false), tc.body)
		var out lessonError
		if code != http.StatusNotFound || json.Unmarshal([]byte(body), &out) != nil || out.Code != "learning_disabled" {
			t.Fatalf("POST %s when disabled = %d %s", tc.path, code, body)
		}
	}
}

func TestTeachNeedsWrite(t *testing.T) {
	st := newMemLessonStore()
	e := lessonsSetup(t, st, true)

	// Reader gets 403 with exact sentence.
	code, body := sendJSON(t, e, http.MethodPost, "/api/lessons", as("alice", false), map[string]any{
		"repository": "Smana/maku",
		"text":       "Run task check.",
	})
	var errOut lessonError
	if code != http.StatusForbidden || json.Unmarshal([]byte(body), &errOut) != nil ||
		errOut.Code != string(lessons.NotPermitted) ||
		errOut.Message != "You need write access to Smana/maku to teach a lesson." {
		t.Fatalf("reader teach = %d %s", code, body)
	}

	// Writer succeeds with 201 and Lesson JSON.
	code, body = sendJSON(t, e, http.MethodPost, "/api/lessons", as("bob", false), map[string]any{
		"repository": "Smana/maku",
		"text":       "Run `task chart:check` before handoff.",
		"class":      "docs",
		"paths":      []string{"charts/**"},
	})
	if code != http.StatusCreated {
		t.Fatalf("writer teach = %d %s, want 201", code, body)
	}
	var created struct {
		Lesson struct {
			ID               string   `json:"id"`
			Number           int      `json:"number"`
			State            string   `json:"state"`
			Text             string   `json:"text"`
			Class            string   `json:"class"`
			Paths            []string `json:"paths"`
			TaughtBy         string   `json:"taughtBy"`
			Source           string   `json:"source"`
			RecallCount      int      `json:"recallCount"`
			NotRelevantCount int      `json:"notRelevantCount"`
		} `json:"lesson"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}
	if created.Lesson.ID != "L-1" || created.Lesson.Number != 1 || created.Lesson.State != "active" || created.Lesson.TaughtBy != "bob" {
		t.Fatalf("created = %+v", created.Lesson)
	}

	// Teaching from a room refuses caller-supplied dataClass with 400.
	code, body = sendJSON(t, e, http.MethodPost, "/api/lessons", as("bob", false), map[string]any{
		"repository": "Smana/maku",
		"text":       "Rule from room",
		"dataClass":  "internal",
		"roomID":     roomID,
		"seq":        5,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("teach with roomID+dataClass = %d %s, want 400", code, body)
	}

	// Teaching from a room derives dataClass from Room.Spec.DataClass and source URL /r/<room>#<seq>.
	sc := runtime.NewScheme()
	_ = v1alpha1.AddToScheme(sc)
	e.srv.Rooms = fake.NewClientBuilder().WithScheme(sc).WithObjects(&v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: roomID, Namespace: namespace},
		Spec:       v1alpha1.RoomSpec{Owner: "human:own", Driver: "system:factory", DataClass: "internal", Repository: "Smana/maku"},
		Status:     v1alpha1.RoomStatus{Phase: "Active", LastSeq: 10, Driver: "system:factory"},
	}).Build()

	code, body = sendJSON(t, e, http.MethodPost, "/api/lessons", as("bob", false), map[string]any{
		"repository": "Smana/maku",
		"text":       "Internal room rule",
		"roomID":     roomID,
		"seq":        5,
	})
	if code != http.StatusCreated {
		t.Fatalf("room teach = %d %s, want 201", code, body)
	}
	if got := st.taught[len(st.taught)-1]; got.DataClass != "internal" || got.SourceURL != "/r/"+roomID+"#5" {
		t.Fatalf("room teach stored = %+v", got)
	}
}

func TestTeachFromClosedRoomFailsClosedToInternal(t *testing.T) {
	st := newMemLessonStore()
	e := lessonsSetup(t, st, true)
	e.srv.FactoryPrincipal = "system:factory"

	// Closed room: Room CR is deleted, sealed log names Smana/maku via factory task facts,
	// so closedRoom returns a synthetic Room with Spec.DataClass == "".
	closedLog(e.log, envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}, "Smana/maku")

	code, body := sendJSON(t, e, http.MethodPost, "/api/lessons", as("bob", false), map[string]any{
		"repository": "Smana/maku",
		"text":       "Rule from a closed room",
		"roomID":     closedRoom,
		"seq":        2,
	})
	if code != http.StatusCreated {
		t.Fatalf("closed room teach = %d %s, want 201", code, body)
	}
	if got := st.taught[len(st.taught)-1]; got.DataClass != "internal" || got.SourceURL != "/r/"+closedRoom+"#2" {
		t.Fatalf("closed room teach stored = %+v, want DataClass=internal and SourceURL=/r/%s#2", got, closedRoom)
	}
}

func TestNotRelevantNeedsRoomRead(t *testing.T) {
	st := newMemLessonStore()
	e := lessonsSetup(t, st, true)
	_, _ = st.TeachLesson(t.Context(), store.LessonInput{
		Repository: "Smana/maku", Text: "Rule 1", DataClass: "public", Origin: "taught", Author: "bob",
	})

	// Without roomID -> 400.
	code, body := sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", as("alice", false), map[string]any{
		"action": "not_relevant",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("not_relevant without roomID = %d %s, want 400", code, body)
	}

	// Room reader may vote with roomID and runID.
	code, body = sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", as("alice", false), map[string]any{
		"action": "not_relevant",
		"roomID": roomID,
		"runID":  "7f3cq2xz",
	})
	if code != http.StatusOK {
		t.Fatalf("reader not_relevant = %d %s, want 200", code, body)
	}
	if len(st.actions) != 1 || st.actions[0].RoomID != roomID || st.actions[0].RunID != "7f3cq2xz" {
		t.Fatalf("recorded vote = %+v", st.actions)
	}

	// Reader cannot stop a lesson -> 403.
	code, body = sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", as("alice", false), map[string]any{
		"action": "stop",
	})
	if code != http.StatusForbidden {
		t.Fatalf("reader stop = %d %s, want 403", code, body)
	}

	// Writer stops and resumes.
	code, body = sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", as("bob", false), map[string]any{
		"action": "stop",
	})
	if code != http.StatusOK {
		t.Fatalf("writer stop = %d %s, want 200", code, body)
	}
	code, body = sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", as("bob", false), map[string]any{
		"action": "resume",
	})
	if code != http.StatusOK {
		t.Fatalf("writer resume = %d %s, want 200", code, body)
	}
}

func TestViewerCapabilities(t *testing.T) {
	st := newMemLessonStore()
	e := lessonsSetup(t, st, true)
	_, _ = st.TeachLesson(t.Context(), store.LessonInput{
		Repository: "Smana/maku", Text: "Rule 1", DataClass: "public", Origin: "taught", Author: "bob",
	})

	check := func(user string, wantTeach, wantStop, wantResume bool) {
		t.Helper()
		code, body := get(t, e, "/api/lessons?repo=Smana/maku", as(user, false))
		var out struct {
			Enabled    bool   `json:"enabled"`
			Repository string `json:"repository"`
			Viewer     struct {
				CanTeach  bool `json:"canTeach"`
				CanStop   bool `json:"canStop"`
				CanResume bool `json:"canResume"`
			} `json:"viewer"`
			Lessons []json.RawMessage `json:"lessons"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("%s: %d %s", user, code, body)
		}
		if !out.Enabled || out.Repository != "smana/maku" || len(out.Lessons) != 1 ||
			out.Viewer.CanTeach != wantTeach || out.Viewer.CanStop != wantStop || out.Viewer.CanResume != wantResume {
			t.Fatalf("%s: got %+v", user, out)
		}
	}

	check("alice", false, false, false)
	check("bob", true, true, true)

	// Unlinked / non-reader gets 403.
	code, _ := get(t, e, "/api/lessons?repo=Smana/maku", as("carol", false))
	if code != http.StatusForbidden {
		t.Fatalf("unlinked GET /api/lessons = %d, want 403", code)
	}
}

func TestRoomLessonsMarksUnavailable(t *testing.T) {
	st := newMemLessonStore()
	e := lessonsSetup(t, st, true)

	// Append task facts listing r1 (implementer, has recall row), r2 (reviewer, no row), r3 (scoper, no row).
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	facts := envelope.TaskFacts{
		Phase: "Running",
		Runs: []envelope.RunFact{
			{ID: "aaaaaaa1", Role: "scoper", StartedAt: t1.Add(-time.Minute)},
			{ID: "aaaaaaa2", Role: "implementer", StartedAt: t1},
			{ID: "aaaaaaa3", Role: "reviewer", StartedAt: t2},
		},
	}
	e.log.mu.Lock()
	e.log.evs = append(e.log.evs, envelope.Event{
		V: 1, Seq: int64(len(e.log.evs) + 1), RoomID: roomID,
		Type: envelope.StateChanged, Payload: envelope.StatePayload("task", map[string]any{"phase": facts.Phase, "runs": facts.Runs}),
		TS: t2,
	})
	e.log.mu.Unlock()

	st.recalls[roomID] = []store.LessonRecallRun{{
		RunID:   "aaaaaaa2",
		Outcome: "served",
		At:      t1,
		Lessons: []store.Lesson{{
			Repository: "smana/maku", Number: 1, Version: 1, State: lessons.Active,
			Text: "Run task check.", TaughtBy: "bob", CreatedAt: t1, UpdatedAt: t1,
		}},
	}}

	code, body := get(t, e, "/api/rooms/"+roomID+"/lessons", as("alice", false))
	if code != http.StatusOK {
		t.Fatalf("GET /api/rooms/%s/lessons = %d %s", roomID, code, body)
	}
	var out struct {
		Enabled bool `json:"enabled"`
		Runs    []struct {
			RunID   string            `json:"runID"`
			Role    string            `json:"role"`
			Outcome string            `json:"outcome"`
			Lessons []json.RawMessage `json:"lessons"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if !out.Enabled || len(out.Runs) != 2 {
		t.Fatalf("runs = %+v", out)
	}
	if out.Runs[0].RunID != "aaaaaaa2" || out.Runs[0].Role != "implementer" || out.Runs[0].Outcome != "served" || len(out.Runs[0].Lessons) != 1 {
		t.Fatalf("runs[0] = %+v", out.Runs[0])
	}
	if out.Runs[1].RunID != "aaaaaaa3" || out.Runs[1].Role != "reviewer" || out.Runs[1].Outcome != "unavailable" || len(out.Runs[1].Lessons) != 0 {
		t.Fatalf("runs[1] = %+v", out.Runs[1])
	}
}

func TestErrorsAreSentences(t *testing.T) {
	st := newMemLessonStore()
	e := lessonsSetup(t, st, true)
	_, _ = st.TeachLesson(t.Context(), store.LessonInput{
		Repository: "Smana/maku", Text: "Rule 1", DataClass: "public", Origin: "taught", Author: "bob",
	})

	cases := []struct {
		name   string
		method string
		path   string
		user   string
		body   any
	}{
		{"missing repo query", http.MethodGet, "/api/lessons", "bob", nil},
		{"bad state query", http.MethodGet, "/api/lessons?repo=Smana/maku&state=bogus", "bob", nil},
		{"reader list forbidden", http.MethodGet, "/api/lessons?repo=Smana/maku", "carol", nil},
		{"reader teach forbidden", http.MethodPost, "/api/lessons", "alice", map[string]any{"repository": "Smana/maku", "text": "x"}},
		{"empty teach text", http.MethodPost, "/api/lessons", "bob", map[string]any{"repository": "Smana/maku", "text": "  "}},
		{"missing lesson action", http.MethodPost, "/api/lessons/Smana/maku/99/actions", "bob", map[string]any{"action": "stop"}},
		{"not_relevant without room", http.MethodPost, "/api/lessons/Smana/maku/1/actions", "alice", map[string]any{"action": "not_relevant"}},
		{"unknown action", http.MethodPost, "/api/lessons/Smana/maku/1/actions", "bob", map[string]any{"action": "teleport"}},
		{"unknown room", http.MethodGet, "/api/rooms/missing1/lessons", "alice", nil},
		{"edit missing version", http.MethodPatch, "/api/lessons/Smana/maku/1", "bob", map[string]any{"text": "New text."}},
		{"edit empty update", http.MethodPatch, "/api/lessons/Smana/maku/1", "bob", map[string]any{"version": 1}},
		{"codify without token", http.MethodPost, "/api/lessons/Smana/maku/1/actions", "bob", map[string]any{"action": "codify"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var code int
			var body string
			if tc.method == http.MethodGet {
				code, body = get(t, e, tc.path, as(tc.user, false))
			} else {
				code, body = sendJSON(t, e, tc.method, tc.path, as(tc.user, false), tc.body)
			}
			var out lessonError
			if code < 400 || json.Unmarshal([]byte(body), &out) != nil || out.Code == "" || !strings.HasSuffix(out.Message, ".") {
				t.Fatalf("error = %d %s (want {code, message} sentence ending with '.')", code, body)
			}
		})
	}

	// Store outage returns 503 with sentence error.
	st.err = errors.New("db down")
	code, body := get(t, e, "/api/lessons?repo=Smana/maku", as("bob", false))
	var out lessonError
	if code != http.StatusServiceUnavailable || json.Unmarshal([]byte(body), &out) != nil || out.Code == "" || !strings.HasSuffix(out.Message, ".") {
		t.Fatalf("store down = %d %s", code, body)
	}
}

type fakeLessonCodifier struct {
	calls []struct {
		token, repo, class, lessonID, text string
		meta                               []codify.Meta
	}
	res codify.Result
	err error
}

func (f *fakeLessonCodifier) CodifyLesson(_ context.Context, token, repo, class, lessonID, text string, meta ...codify.Meta) (codify.Result, error) {
	f.calls = append(f.calls, struct {
		token, repo, class, lessonID, text string
		meta                               []codify.Meta
	}{token: token, repo: repo, class: class, lessonID: lessonID, text: text, meta: meta})
	if f.err != nil {
		return codify.Result{}, f.err
	}
	if f.res.Number == 0 {
		return codify.Result{Number: 42, URL: "https://github.com/Smana/maku/pull/42", Created: true}, nil
	}
	return f.res, nil
}

func asToken(user, tok string) http.Header {
	h := as(user, false)
	h.Set("X-Test-Token", tok)
	return h
}

func TestEditWritesNewVersionAndConflicts(t *testing.T) {
	st := newMemLessonStore()
	e := lessonsSetup(t, st, true)
	_, _ = st.TeachLesson(t.Context(), store.LessonInput{
		Repository: "Smana/maku", Text: "Old rule.", Class: "docs", DataClass: "public", Origin: "taught", Author: "bob",
	})

	// Reader cannot edit -> 403.
	code, _ := sendJSON(t, e, http.MethodPatch, "/api/lessons/Smana/maku/1", as("alice", false), map[string]any{
		"version": 1, "text": "Edited.",
	})
	if code != http.StatusForbidden {
		t.Fatalf("reader edit = %d, want 403", code)
	}

	// Secret in text is refused with 422 text_has_secret.
	code, body := sendJSON(t, e, http.MethodPatch, "/api/lessons/Smana/maku/1", as("bob", false), map[string]any{
		"version": 1, "text": "Use ghp_A9bC3dE7fG1hI5jK9lM2nO4pQ6rS8tU0vW2x",
	})
	var errOut lessonError
	if code != http.StatusUnprocessableEntity || json.Unmarshal([]byte(body), &errOut) != nil || errOut.Code != string(lessons.TextHasSecret) {
		t.Fatalf("secret edit = %d %s, want 422 text_has_secret", code, body)
	}

	// Valid writer edit advances to version 2.
	code, body = sendJSON(t, e, http.MethodPatch, "/api/lessons/Smana/maku/1", as("bob", false), map[string]any{
		"version": 1,
		"text":    "New rule.",
		"class":   "helm",
		"paths":   []string{"charts/**"},
	})
	if code != http.StatusOK {
		t.Fatalf("writer edit = %d %s, want 200", code, body)
	}
	var edited struct {
		Lesson lessonView `json:"lesson"`
	}
	if err := json.Unmarshal([]byte(body), &edited); err != nil {
		t.Fatal(err)
	}
	if edited.Lesson.Version != 2 || edited.Lesson.Text != "New rule." || edited.Lesson.Class != "helm" || len(edited.Lesson.Paths) != 1 || edited.Lesson.Paths[0] != "charts/**" {
		t.Fatalf("edited = %+v", edited.Lesson)
	}

	// Stale version 1 -> 409 version_conflict with exact sentence.
	code, body = sendJSON(t, e, http.MethodPatch, "/api/lessons/Smana/maku/1", as("bob", false), map[string]any{
		"version": 1, "text": "Concurrent edit.",
	})
	if code != http.StatusConflict || json.Unmarshal([]byte(body), &errOut) != nil ||
		errOut.Code != "version_conflict" || errOut.Message != "L-1 changed since you opened it; reload." {
		t.Fatalf("conflict edit = %d %s", code, body)
	}
}

func TestVotesAreWriterOnlyAndAttentionShowsSuspended(t *testing.T) {
	st := newMemLessonStore()
	e := lessonsSetup(t, st, true)
	_, _ = st.TeachLesson(t.Context(), store.LessonInput{
		Repository: "Smana/maku", Text: "Rule 1.", DataClass: "public", Origin: "taught", Author: "bob",
	})
	for _, voter := range []string{"u1", "u2", "u3"} {
		_, _, err := st.ActOnLessonOnce(t.Context(), "Smana/maku", 1, store.LessonActorAction{
			Action: lessons.NotRelevant, Actor: voter, RoomID: roomID,
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// Reader (alice) must NOT receive votes, but sees attention.
	code, body := get(t, e, "/api/lessons?repo=Smana/maku", as("alice", false))
	if code != http.StatusOK {
		t.Fatalf("reader list = %d %s", code, body)
	}
	if strings.Contains(body, `"votes"`) {
		t.Fatalf("reader response leaked votes:\n%s", body)
	}
	var readerOut struct {
		Lessons []lessonView `json:"lessons"`
	}
	if err := json.Unmarshal([]byte(body), &readerOut); err != nil || len(readerOut.Lessons) != 1 {
		t.Fatalf("reader decode: %v %s", err, body)
	}
	if readerOut.Lessons[0].State != "suspended" || readerOut.Lessons[0].Attention != "suspended_by_votes" || len(readerOut.Lessons[0].Votes) != 0 {
		t.Fatalf("reader lesson = %+v", readerOut.Lessons[0])
	}

	// Writer (bob) sees all 3 votes with actor, roomID, and at.
	code, body = get(t, e, "/api/lessons?repo=Smana/maku", as("bob", false))
	if code != http.StatusOK {
		t.Fatalf("writer list = %d %s", code, body)
	}
	var writerOut struct {
		Lessons []lessonView `json:"lessons"`
	}
	if err := json.Unmarshal([]byte(body), &writerOut); err != nil || len(writerOut.Lessons) != 1 {
		t.Fatalf("writer decode: %v %s", err, body)
	}
	if len(writerOut.Lessons[0].Votes) != 3 || writerOut.Lessons[0].Votes[0].Actor != "u1" || writerOut.Lessons[0].Votes[0].RoomID != roomID {
		t.Fatalf("writer votes = %+v", writerOut.Lessons[0].Votes)
	}
}

func TestOmittedLastRunAndReadyToCodify(t *testing.T) {
	st := newMemLessonStore()
	e := lessonsSetup(t, st, true)
	now := time.Now().UTC()
	e.srv.Now = func() time.Time { return now }

	old := now.Add(-22 * 24 * time.Hour)
	tooYoung := now.Add(-20 * 24 * time.Hour)
	st.mu.Lock()
	st.omitted["smana/maku"] = 3
	st.lessons["smana/maku"] = []store.Lesson{
		{
			Repository: "smana/maku", Number: 1, Version: 1, State: lessons.Active,
			Text: "Ready rule.", Class: "docs", RecallCount: 10, FirstRecalledAt: &old, NotRelevantCount: 0,
			CreatedAt: old, UpdatedAt: old,
		},
		{
			Repository: "smana/maku", Number: 2, Version: 1, State: lessons.Active,
			Text: "Too few uses.", Class: "docs", RecallCount: 9, FirstRecalledAt: &old, NotRelevantCount: 0,
			CreatedAt: old, UpdatedAt: old,
		},
		{
			Repository: "smana/maku", Number: 3, Version: 1, State: lessons.Active,
			Text: "Has vote.", Class: "docs", RecallCount: 15, FirstRecalledAt: &old, NotRelevantCount: 1,
			CreatedAt: old, UpdatedAt: old,
		},
		{
			Repository: "smana/maku", Number: 4, Version: 1, State: lessons.Active,
			Text: "Too young.", Class: "docs", RecallCount: 12, FirstRecalledAt: &tooYoung, NotRelevantCount: 0,
			CreatedAt: tooYoung, UpdatedAt: tooYoung,
		},
	}
	st.mu.Unlock()

	code, body := get(t, e, "/api/lessons?repo=Smana/maku", as("alice", false))
	if code != http.StatusOK {
		t.Fatalf("GET /api/lessons = %d %s", code, body)
	}
	var out struct {
		OmittedLastRun int          `json:"omittedLastRun"`
		Lessons        []lessonView `json:"lessons"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if out.OmittedLastRun != 3 {
		t.Fatalf("omittedLastRun = %d, want 3", out.OmittedLastRun)
	}
	if len(out.Lessons) != 4 || !out.Lessons[0].ReadyToCodify || out.Lessons[1].ReadyToCodify || out.Lessons[2].ReadyToCodify || out.Lessons[3].ReadyToCodify {
		t.Fatalf("readyToCodify flags = [%v %v %v %v], want [true false false false]",
			out.Lessons[0].ReadyToCodify, out.Lessons[1].ReadyToCodify, out.Lessons[2].ReadyToCodify, out.Lessons[3].ReadyToCodify)
	}
}

func TestCodifyActionAndRefusals(t *testing.T) {
	st := newMemLessonStore()
	fc := &fakeLessonCodifier{}
	e := lessonsSetup(t, st, true)
	e.srv.Codify = fc
	_, _ = st.TeachLesson(t.Context(), store.LessonInput{
		Repository: "Smana/maku", Text: "Run task check.", Class: "docs", DataClass: "public", Origin: "taught", Author: "bob",
	})
	_, _ = st.TeachLesson(t.Context(), store.LessonInput{
		Repository: "Smana/maku", Text: "No class lesson.", Class: "", DataClass: "public", Origin: "taught", Author: "bob",
	})

	// Reader -> 403.
	code, body := sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", asToken("alice", "tok-alice"), map[string]any{
		"action": "codify",
	})
	if code != http.StatusForbidden {
		t.Fatalf("reader codify = %d %s, want 403", code, body)
	}

	// Writer without class -> 422 codify_no_class.
	code, body = sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/2/actions", asToken("bob", "tok-bob"), map[string]any{
		"action": "codify",
	})
	var errOut lessonError
	if code != http.StatusUnprocessableEntity || json.Unmarshal([]byte(body), &errOut) != nil || errOut.Code != "codify_no_class" {
		t.Fatalf("no-class codify = %d %s, want 422 codify_no_class", code, body)
	}

	// Writer with token -> 200 with lesson.codifyPR and pullRequest.
	code, body = sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", asToken("bob", "tok-bob"), map[string]any{
		"action": "codify",
	})
	if code != http.StatusOK {
		t.Fatalf("writer codify = %d %s, want 200", code, body)
	}
	var out struct {
		Lesson      lessonView `json:"lesson"`
		PullRequest struct {
			Number  int    `json:"number"`
			URL     string `json:"url"`
			Created bool   `json:"created"`
		} `json:"pullRequest"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if out.PullRequest.Number != 42 || out.PullRequest.URL != "https://github.com/Smana/maku/pull/42" || !out.PullRequest.Created ||
		out.Lesson.CodifyPR == nil || *out.Lesson.CodifyPR != 42 {
		t.Fatalf("codify out = %+v", out)
	}
	if len(fc.calls) != 1 || fc.calls[0].token != "tok-bob" || fc.calls[0].lessonID != "L-1" {
		t.Fatalf("codifier calls = %+v", fc.calls)
	}

	// Refusal mapping for direct codify errors and runrequest.ErrCodifyRefused.
	for _, tc := range []struct {
		name     string
		err      error
		wantCode int
		wantErr  string
	}{
		{"too large", codify.ErrTooLarge{Current: 1990, Resulting: 2071}, http.StatusUnprocessableEntity, "codify_too_large"},
		{"invalid note", codify.ErrInvalidNote, http.StatusUnprocessableEntity, "codify_invalid_note"},
		{"no connection", codify.ErrNoConnection, http.StatusServiceUnavailable, "codify_no_connection"},
		{"factory refused", runrequest.ErrCodifyRefused{Status: http.StatusUnprocessableEntity, Reason: "codify_too_large", Message: "The docs steering note would be 2071 bytes, over its 2048-byte limit."}, http.StatusUnprocessableEntity, "codify_too_large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fc.err = tc.err
			defer func() { fc.err = nil }()
			code, body := sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", asToken("bob", "tok-bob"), map[string]any{
				"action": "codify",
			})
			var errOut lessonError
			if code != tc.wantCode || json.Unmarshal([]byte(body), &errOut) != nil || errOut.Code != tc.wantErr || !strings.HasSuffix(errOut.Message, ".") {
				t.Fatalf("got %d %s, want %d %s sentence", code, body, tc.wantCode, tc.wantErr)
			}
		})
	}
}

func TestNotRelevantRepeatVoteDoesNotDoubleCountMetric(t *testing.T) {
	st := newMemLessonStore()
	e := lessonsSetup(t, st, true)
	_, _ = st.TeachLesson(t.Context(), store.LessonInput{
		Repository: "Smana/maku", Text: "Rule 1.", DataClass: "public", Origin: "taught", Author: "bob",
	})

	// Same actor voting twice stays idempotent in both store count and Prometheus metric.
	for i := range 2 {
		code, body := sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", as("alice", false), map[string]any{
			"action": "not_relevant",
			"roomID": roomID,
		})
		if code != http.StatusOK {
			t.Fatalf("alice vote %d = %d %s, want 200", i, code, body)
		}
		var out struct {
			Lesson lessonView `json:"lesson"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		if out.Lesson.NotRelevantCount != 1 {
			t.Fatalf("alice vote %d notRelevantCount = %d, want 1", i, out.Lesson.NotRelevantCount)
		}
	}
	metricsOut := scrape(t, e)
	if want := `maku_learning_actions_total{action="not_relevant",repository="smana/maku"} 1`; !strings.Contains(metricsOut, want) {
		t.Fatalf("after duplicate vote, want %s in:\n%s", want, metricsOut)
	}

	// A second distinct actor increments both the count and the metric.
	code, body := sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", as("bob", false), map[string]any{
		"action": "not_relevant",
		"roomID": roomID,
	})
	if code != http.StatusOK {
		t.Fatalf("bob vote = %d %s, want 200", code, body)
	}
	metricsOut = scrape(t, e)
	if want := `maku_learning_actions_total{action="not_relevant",repository="smana/maku"} 2`; !strings.Contains(metricsOut, want) {
		t.Fatalf("after second distinct voter, want %s in:\n%s", want, metricsOut)
	}

	// After stop + resume (new vote epoch), alice can vote again and the metric increments.
	if code, body := sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", as("bob", false), map[string]any{"action": "stop"}); code != http.StatusOK {
		t.Fatalf("stop = %d %s", code, body)
	}
	if code, body := sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", as("bob", false), map[string]any{"action": "resume"}); code != http.StatusOK {
		t.Fatalf("resume = %d %s", code, body)
	}
	if code, body := sendJSON(t, e, http.MethodPost, "/api/lessons/Smana/maku/1/actions", as("alice", false), map[string]any{
		"action": "not_relevant",
		"roomID": roomID,
	}); code != http.StatusOK {
		t.Fatalf("alice vote in new epoch = %d %s", code, body)
	}
	metricsOut = scrape(t, e)
	if want := `maku_learning_actions_total{action="not_relevant",repository="smana/maku"} 3`; !strings.Contains(metricsOut, want) {
		t.Fatalf("after new epoch vote, want %s in:\n%s", want, metricsOut)
	}
}
