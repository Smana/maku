// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/lessons"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

const maxLessonBody = 16 << 10

// LessonStore is the store's repository-lesson operations used by the factory system API;
// *store.Store implements it.
type LessonStore interface {
	TeachLessonOnce(ctx context.Context, in store.LessonInput) (store.Lesson, bool, error)
	ActOnLesson(ctx context.Context, repository string, number int, a store.LessonActorAction) (store.Lesson, error)
	RecallLessons(ctx context.Context, req store.LessonRecall) (store.LessonRecallResult, error)
	CodifyingLessons(ctx context.Context) ([]store.Lesson, error)
	FinishCodify(ctx context.Context, repository string, number int, merged bool) (store.Lesson, error)
	GetLesson(ctx context.Context, repository string, number int) (store.Lesson, error)
	SetCodifyPR(ctx context.Context, repository string, number, pr int) error
}

var _ LessonStore = (*store.Store)(nil)

type bridgeLesson struct {
	Repository string   `json:"repository,omitempty"`
	ID         string   `json:"id"`
	Number     int      `json:"number"`
	Version    int      `json:"version"`
	Text       string   `json:"text"`
	Class      string   `json:"class,omitempty"`
	Paths      []string `json:"paths,omitempty"`
	State      string   `json:"state"`
	CodifyPR   *int     `json:"codifyPR,omitempty"`
	DataClass  string   `json:"dataClass,omitempty"`
}

func toBridgeLesson(l store.Lesson) bridgeLesson {
	paths := l.Paths
	if paths == nil {
		paths = []string{}
	}
	return bridgeLesson{
		Repository: l.Repository,
		ID:         lessons.ID(l.Number),
		Number:     l.Number,
		Version:    l.Version,
		Text:       l.Text,
		Class:      l.Class,
		Paths:      paths,
		State:      string(l.State),
		CodifyPR:   l.CodifyPR,
		DataClass:  l.DataClass,
	}
}

type lessonRefusedBody struct {
	Error  string `json:"error"`
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

func (s *Server) lessonCaller(w http.ResponseWriter, r *http.Request) (release func(), ok bool) {
	p, ok := s.systemAuth(w, r)
	if !ok {
		return nil, false
	}
	if s.OutputClient == "" || p.ID != s.OutputClient {
		fail(w, http.StatusForbidden, wire.ReasonNotPermitted)
		return nil, false
	}
	release, ok = s.admit(w, p.ID)
	if !ok {
		return nil, false
	}
	if s.Lessons == nil {
		release()
		fail(w, http.StatusNotFound, wire.ReasonLearningDisabled)
		return nil, false
	}
	return release, true
}

func decodeLessonBody(w http.ResponseWriter, r *http.Request, v any) bool {
	err := decodeStrict(r.Body, v)
	if err == nil {
		return true
	}
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		fail(w, http.StatusRequestEntityTooLarge, wire.ReasonBadMessage)
		return false
	}
	fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
	return false
}

func validLessonRepo(repo string) bool {
	return len(repo) <= 140 && handoffRepositoryRE.MatchString(repo)
}

func validLessonPaths(paths []string) bool {
	if len(paths) > 32 {
		return false
	}
	for _, p := range paths {
		if p == "" || len(p) > 256 || strings.ContainsFunc(p, envelope.Control) {
			return false
		}
	}
	return true
}

func validLessonClass(c string) bool {
	return len(c) <= 64 && !strings.ContainsFunc(c, func(r rune) bool { return envelope.Control(r) || r == ' ' || r == '\t' || r == '\n' })
}

func (s *Server) writeLessonRefusal(w http.ResponseWriter, ref *lessons.RefusedError) {
	reply(w, http.StatusUnprocessableEntity, lessonRefusedBody{
		Error:  wire.ReasonLessonRefused,
		Code:   string(ref.Code),
		Detail: ref.Detail,
	})
}

// teachLesson: POST /v1/lessons, OutputClient only.
func (s *Server) teachLesson(w http.ResponseWriter, r *http.Request) {
	release, ok := s.lessonCaller(w, r)
	if !ok {
		return
	}
	defer release()

	var in struct {
		Repository string   `json:"repository"`
		Text       string   `json:"text"`
		Class      string   `json:"class"`
		Paths      []string `json:"paths"`
		DataClass  string   `json:"dataClass"`
		Author     string   `json:"author"`
		SourceURL  string   `json:"sourceURL"`
	}
	if !decodeLessonBody(w, r, &in) {
		return
	}
	dataClass := in.DataClass
	if dataClass == "" {
		dataClass = "public"
	}
	if !validLessonRepo(in.Repository) || !validLessonClass(in.Class) || !validLessonPaths(in.Paths) ||
		(dataClass != "public" && dataClass != "internal") ||
		strings.TrimSpace(in.Author) == "" || len(in.Author) > 128 || len(in.SourceURL) > 512 {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	red, _ := s.Redactor.(*redact.Redactor)
	cleanText, err := lessons.CleanText(in.Text, red)
	if err != nil {
		var ref *lessons.RefusedError
		if errors.As(err, &ref) {
			s.writeLessonRefusal(w, ref)
			return
		}
		s.logFailure(w, err, "clean lesson text", "repository", in.Repository)
		return
	}
	l, created, err := s.Lessons.TeachLessonOnce(r.Context(), store.LessonInput{
		Repository: in.Repository,
		Text:       cleanText,
		Class:      in.Class,
		DataClass:  dataClass,
		Origin:     "taught",
		Author:     in.Author,
		SourceURL:  in.SourceURL,
		Paths:      in.Paths,
	})
	if err != nil {
		var ref *lessons.RefusedError
		if errors.As(err, &ref) {
			s.writeLessonRefusal(w, ref)
			return
		}
		s.logFailure(w, err, "teach lesson", "repository", in.Repository)
		return
	}
	if created && s.Metrics != nil {
		s.Metrics.LearningAction(r.Context(), l.Repository, string(lessons.Teach))
	}
	reply(w, http.StatusCreated, map[string]any{"lesson": toBridgeLesson(l)})
}

// actOnLesson: POST /v1/lessons/{owner}/{name}/{number}/actions, OutputClient only.
func (s *Server) actOnLesson(w http.ResponseWriter, r *http.Request) {
	release, ok := s.lessonCaller(w, r)
	if !ok {
		return
	}
	defer release()

	repo := r.PathValue("owner") + "/" + r.PathValue("name")
	num, err := strconv.Atoi(r.PathValue("number"))
	if !validLessonRepo(repo) || err != nil || num < 1 {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	var in struct {
		Action string `json:"action"`
		Actor  string `json:"actor"`
	}
	if !decodeLessonBody(w, r, &in) {
		return
	}
	if in.Action != string(lessons.Stop) || strings.TrimSpace(in.Actor) == "" || len(in.Actor) > 128 {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	l, err := s.Lessons.ActOnLesson(r.Context(), repo, num, store.LessonActorAction{
		Action: lessons.Stop,
		Actor:  in.Actor,
	})
	if err != nil {
		var ref *lessons.RefusedError
		switch {
		case errors.Is(err, store.ErrNoLesson):
			fail(w, http.StatusNotFound, wire.ReasonNoLesson)
		case errors.As(err, &ref):
			s.writeLessonRefusal(w, ref)
		default:
			s.logFailure(w, err, "stop lesson", "repository", repo, "number", num)
		}
		return
	}
	if s.Metrics != nil {
		s.Metrics.LearningAction(r.Context(), l.Repository, in.Action)
	}
	reply(w, http.StatusOK, map[string]any{"lesson": toBridgeLesson(l)})
}

// recallLessons: POST /v1/lessons/recall, OutputClient only.
func (s *Server) recallLessons(w http.ResponseWriter, r *http.Request) {
	release, ok := s.lessonCaller(w, r)
	if !ok {
		return
	}
	defer release()

	var in struct {
		Repository string `json:"repository"`
		DataClass  string `json:"dataClass"`
		Class      string `json:"class"`
		RoomID     string `json:"roomID"`
		RunID      string `json:"runID"`
		Skip       bool   `json:"skip"`
	}
	if !decodeLessonBody(w, r, &in) {
		return
	}
	dataClass := in.DataClass
	if dataClass == "" {
		dataClass = "public"
	}
	if !validLessonRepo(in.Repository) || (dataClass != "public" && dataClass != "internal") ||
		!validLessonClass(in.Class) || !envelope.ValidID(in.RoomID) || !envelope.ValidID(in.RunID) {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	res, err := s.Lessons.RecallLessons(r.Context(), store.LessonRecall{
		Repository: in.Repository,
		DataClass:  dataClass,
		Class:      in.Class,
		RoomID:     in.RoomID,
		RunID:      in.RunID,
		Skip:       in.Skip,
	})
	if err != nil {
		s.logFailure(w, err, "recall lessons", "repository", in.Repository, "room", in.RoomID, "run", in.RunID)
		return
	}
	if s.Metrics != nil {
		s.Metrics.LearningRecall(r.Context(), in.Repository, res.Outcome, res.Omitted)
	}
	out := make([]bridgeLesson, 0, len(res.Lessons))
	for _, l := range res.Lessons {
		out = append(out, toBridgeLesson(l))
	}
	reply(w, http.StatusOK, struct {
		Outcome string         `json:"outcome"`
		Lessons []bridgeLesson `json:"lessons"`
		Omitted int            `json:"omitted"`
	}{
		Outcome: res.Outcome,
		Lessons: out,
		Omitted: res.Omitted,
	})
}

// codifyingLessons: GET /v1/lessons/codifying, OutputClient only.
func (s *Server) codifyingLessons(w http.ResponseWriter, r *http.Request) {
	release, ok := s.lessonCaller(w, r)
	if !ok {
		return
	}
	defer release()

	ls, err := s.Lessons.CodifyingLessons(r.Context())
	if err != nil {
		s.logFailure(w, err, "list codifying lessons")
		return
	}
	out := make([]bridgeLesson, 0, len(ls))
	for _, l := range ls {
		out = append(out, toBridgeLesson(l))
	}
	reply(w, http.StatusOK, map[string]any{"lessons": out})
}

// finishCodify: POST /v1/lessons/{owner}/{name}/{number}/codified, OutputClient only.
func (s *Server) finishCodify(w http.ResponseWriter, r *http.Request) {
	release, ok := s.lessonCaller(w, r)
	if !ok {
		return
	}
	defer release()

	repo := r.PathValue("owner") + "/" + r.PathValue("name")
	num, err := strconv.Atoi(r.PathValue("number"))
	if !validLessonRepo(repo) || err != nil || num < 1 {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	var in struct {
		Merged bool `json:"merged"`
	}
	if !decodeLessonBody(w, r, &in) {
		return
	}
	l, err := s.Lessons.FinishCodify(r.Context(), repo, num, in.Merged)
	if err != nil {
		var ref *lessons.RefusedError
		switch {
		case errors.Is(err, store.ErrNoLesson):
			fail(w, http.StatusNotFound, wire.ReasonNoLesson)
		case errors.As(err, &ref):
			s.writeLessonRefusal(w, ref)
		default:
			s.logFailure(w, err, "finish codify lesson", "repository", repo, "number", num)
		}
		return
	}
	if in.Merged && s.Metrics != nil {
		s.Metrics.LearningAction(r.Context(), l.Repository, string(lessons.Codify))
	}
	reply(w, http.StatusOK, map[string]any{"lesson": toBridgeLesson(l)})
}

// lessonPath reads {owner}/{name}/{number}; false has answered 400.
func lessonPath(w http.ResponseWriter, r *http.Request) (repo string, num int, ok bool) {
	repo = r.PathValue("owner") + "/" + r.PathValue("name")
	num, err := strconv.Atoi(r.PathValue("number"))
	if !validLessonRepo(repo) || err != nil || num < 1 {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return "", 0, false
	}
	return repo, num, true
}

// getLesson: GET /v1/lessons/{owner}/{name}/{number}, OutputClient only. A skill request reads the
// lessons it codifies (skills design D11); the factory checks state, data class and an existing
// codify pull request itself.
func (s *Server) getLesson(w http.ResponseWriter, r *http.Request) {
	release, ok := s.lessonCaller(w, r)
	if !ok {
		return
	}
	defer release()
	repo, num, ok := lessonPath(w, r)
	if !ok {
		return
	}
	l, err := s.Lessons.GetLesson(r.Context(), repo, num)
	switch {
	case errors.Is(err, store.ErrNoLesson):
		fail(w, http.StatusNotFound, wire.ReasonNoLesson)
		return
	case err != nil:
		s.logFailure(w, err, "get lesson", "repository", repo, "number", num)
		return
	}
	reply(w, http.StatusOK, map[string]any{"lesson": toBridgeLesson(l)})
}

// markCodifying: POST /v1/lessons/{owner}/{name}/{number}/codifying, OutputClient only. The lesson
// is codified by pull request pr, a skill's (D11): the codify watcher finishes it on merge. A lesson
// another pull request already codifies, a steering one say, is refused rather than taken over
// (ruling R9): overwriting it would leave that pull request's merge unrecorded. The read and the
// write are two calls; the factory's own check (T6) narrows the window that leaves.
func (s *Server) markCodifying(w http.ResponseWriter, r *http.Request) {
	release, ok := s.lessonCaller(w, r)
	if !ok {
		return
	}
	defer release()
	repo, num, ok := lessonPath(w, r)
	if !ok {
		return
	}
	var in struct {
		PR int `json:"pr"`
	}
	if !decodeLessonBody(w, r, &in) {
		return
	}
	if in.PR < 1 {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	err := s.codifyOnce(r.Context(), repo, num, in.PR)
	var ref *lessons.RefusedError
	switch {
	case err == nil:
		reply(w, http.StatusOK, map[string]any{"ok": true})
	case errors.Is(err, store.ErrNoLesson):
		fail(w, http.StatusNotFound, wire.ReasonNoLesson)
	case errors.As(err, &ref):
		s.writeLessonRefusal(w, ref)
	default:
		s.logFailure(w, err, "mark lesson codifying", "repository", repo, "number", num)
	}
}

// codifyOnce sets pr as lesson num's codify pull request unless another one already holds it.
func (s *Server) codifyOnce(ctx context.Context, repo string, num, pr int) error {
	l, err := s.Lessons.GetLesson(ctx, repo, num)
	if err != nil {
		return err
	}
	if l.CodifyPR != nil && *l.CodifyPR != pr {
		return &lessons.RefusedError{
			Code:   lessons.BadTransition,
			Detail: "already being codified by #" + strconv.Itoa(*l.CodifyPR),
		}
	}
	return s.Lessons.SetCodifyPR(ctx, repo, num, pr)
}
