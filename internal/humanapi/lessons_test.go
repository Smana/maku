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
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/lessons"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/store"
)

type memLessonStore struct {
	mu      sync.Mutex
	lessons map[string][]store.Lesson
	recalls map[string][]store.LessonRecallRun
	taught  []store.LessonInput
	actions []store.LessonActorAction
	err     error
}

func newMemLessonStore() *memLessonStore {
	return &memLessonStore{
		lessons: map[string][]store.Lesson{},
		recalls: map[string][]store.LessonRecallRun{},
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

func (m *memLessonStore) ActOnLesson(_ context.Context, repository string, number int, a store.LessonActorAction) (store.Lesson, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return store.Lesson{}, m.err
	}
	m.actions = append(m.actions, a)
	repo := strings.ToLower(repository)
	for i := range m.lessons[repo] {
		l := &m.lessons[repo][i]
		if l.Number != number {
			continue
		}
		if a.Action == lessons.NotRelevant {
			l.NotRelevantCount++
			return *l, nil
		}
		next, err := lessons.Transition(l.State, a.Action)
		if err != nil {
			return store.Lesson{}, &lessons.RefusedError{
				Code:   lessons.BadTransition,
				Detail: "cannot " + string(a.Action) + " a " + string(l.State) + " lesson",
			}
		}
		l.State = next
		l.UpdatedAt = time.Now().UTC()
		return *l, nil
	}
	return store.Lesson{}, store.ErrNoLesson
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
