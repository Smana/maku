// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/codify"
	promotepkg "github.com/Smana/maku/internal/factory/promote"
	"github.com/Smana/maku/internal/factory/steering"
	"github.com/Smana/maku/internal/lessons"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

const (
	maxLessonBody          = 16 << 10
	readyToCodifyMinRecall = 10
	readyToCodifyMinAge    = 21 * 24 * time.Hour
)

// LessonStore is the store's repository-lesson operations as the human API reads and mutates them;
// *store.Store implements it.
type LessonStore interface {
	TeachLesson(ctx context.Context, in store.LessonInput) (store.Lesson, error)
	GetLesson(ctx context.Context, repository string, number int) (store.Lesson, error)
	ListLessons(ctx context.Context, repository string, states []lessons.State) ([]store.Lesson, error)
	EditLesson(ctx context.Context, repository string, number, expectedVersion int, in store.LessonEdit) (store.Lesson, error)
	ActOnLessonOnce(ctx context.Context, repository string, number int, a store.LessonActorAction) (store.Lesson, bool, error)
	RoomLessons(ctx context.Context, roomID string) ([]store.LessonRecallRun, error)
	LatestOmittedRecallRun(ctx context.Context, repository string) (int, error)
	SetCodifyPR(ctx context.Context, repository string, number, pr int) error
}

var _ LessonStore = (*store.Store)(nil)

// LessonCodifier opens or reuses a steering-note pull request for a lesson through the factory;
// runrequest.Factory implements it.
type LessonCodifier interface {
	CodifyLesson(ctx context.Context, accessToken, repository, class, lessonID, text string, meta ...codify.Meta) (codify.Result, error)
}

var _ LessonCodifier = runrequest.Factory{}

type lessonError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeLessonError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(lessonError{Code: code, Message: message})
}

type lessonViewer struct {
	CanTeach  bool `json:"canTeach"`
	CanStop   bool `json:"canStop"`
	CanResume bool `json:"canResume"`
	CanEdit   bool `json:"canEdit"`
	CanCodify bool `json:"canCodify"`
}

type lessonVoteView struct {
	Actor  string    `json:"actor"`
	RoomID string    `json:"roomID"`
	At     time.Time `json:"at"`
}

type lessonView struct {
	ID               string           `json:"id"`
	Number           int              `json:"number"`
	Version          int              `json:"version"`
	State            string           `json:"state"`
	Text             string           `json:"text"`
	Class            string           `json:"class"`
	Paths            []string         `json:"paths"`
	TaughtBy         string           `json:"taughtBy"`
	Source           string           `json:"source"`
	RecallCount      int              `json:"recallCount"`
	LastRecalledAt   *time.Time       `json:"lastRecalledAt"`
	NotRelevantCount int              `json:"notRelevantCount"`
	Votes            []lessonVoteView `json:"votes,omitempty"`
	Attention        string           `json:"attention,omitempty"`
	ReadyToCodify    bool             `json:"readyToCodify"`
	CodifyPR         *int             `json:"codifyPR,omitempty"`
	CreatedAt        time.Time        `json:"createdAt"`
	UpdatedAt        time.Time        `json:"updatedAt"`
}

func lessonReadyToCodify(l store.Lesson, now time.Time) bool {
	return l.State == lessons.Active &&
		l.RecallCount >= readyToCodifyMinRecall &&
		l.NotRelevantCount == 0 &&
		l.FirstRecalledAt != nil &&
		now.Sub(*l.FirstRecalledAt) >= readyToCodifyMinAge
}

func lessonViewFor(l store.Lesson, isWriter bool, now time.Time) lessonView {
	paths := l.Paths
	if paths == nil {
		paths = []string{}
	}
	var votes []lessonVoteView
	if isWriter && len(l.Votes) > 0 {
		votes = make([]lessonVoteView, len(l.Votes))
		for i, v := range l.Votes {
			votes[i] = lessonVoteView{
				Actor:  v.Actor,
				RoomID: v.RoomID,
				At:     v.At,
			}
		}
	}
	attention := ""
	if l.State == lessons.Suspended {
		attention = "suspended_by_votes"
	}
	return lessonView{
		ID:               lessons.ID(l.Number),
		Number:           l.Number,
		Version:          l.Version,
		State:            string(l.State),
		Text:             l.Text,
		Class:            l.Class,
		Paths:            paths,
		TaughtBy:         l.TaughtBy,
		Source:           l.SourceURL,
		RecallCount:      l.RecallCount,
		LastRecalledAt:   l.LastRecalledAt,
		NotRelevantCount: l.NotRelevantCount,
		Votes:            votes,
		Attention:        attention,
		ReadyToCodify:    lessonReadyToCodify(l, now),
		CodifyPR:         l.CodifyPR,
		CreatedAt:        l.CreatedAt,
		UpdatedAt:        l.UpdatedAt,
	}
}

func (s *Server) lessonRateLimit(w http.ResponseWriter, r *http.Request, p authn.Principal) bool {
	if s.take(&s.readLimits, p.ID) {
		return true
	}
	s.rejected(r.Context(), rejectRateLimited)
	writeLessonError(w, http.StatusTooManyRequests, "rate_limited", "You are sending requests too quickly; wait a moment and try again.")
	return false
}

func (s *Server) lessonsEnabled() bool {
	return s.LearningEnabled && s.Lessons != nil
}

func (s *Server) lessonRedactor() *redact.Redactor {
	if s.LessonRedactor != nil {
		return s.LessonRedactor
	}
	if s.Actor != nil {
		if r, ok := s.Actor.Redactor.(*redact.Redactor); ok {
			return r
		}
	}
	return nil
}

func decodeLessonJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLessonBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil && dec.More() {
		err = errors.New("trailing JSON tokens")
	}
	if err == nil {
		return true
	}
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		writeLessonError(w, http.StatusRequestEntityTooLarge, "body_too_large", "The request body is over 16 KiB; shorten the lesson and try again.")
		return false
	}
	writeLessonError(w, http.StatusBadRequest, "bad_request", "Send a valid JSON body with the expected fields.")
	return false
}

func validLessonClass(c string) bool {
	return len(c) <= 64 && !strings.ContainsFunc(c, func(r rune) bool { return envelope.Control(r) || r == ' ' || r == '\t' || r == '\n' })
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

func mapLessonRefusal(w http.ResponseWriter, ref *lessons.RefusedError, repo string, number int, action string) {
	switch ref.Code {
	case lessons.TextEmpty:
		writeLessonError(w, http.StatusUnprocessableEntity, string(ref.Code), "Write the lesson text before saving it.")
	case lessons.TextTooLong:
		writeLessonError(w, http.StatusUnprocessableEntity, string(ref.Code), fmt.Sprintf("The lesson is %s; shorten it to at most %d bytes.", ref.Detail, lessons.MaxTextBytes))
	case lessons.TextHasSecret:
		writeLessonError(w, http.StatusUnprocessableEntity, string(ref.Code), "The lesson looks like it contains a secret; remove the secret and try again.")
	case lessons.TextHasMarkup:
		writeLessonError(w, http.StatusUnprocessableEntity, string(ref.Code), "Write the lesson as one plain paragraph without headings, HTML comments, or code fences.")
	case lessons.LimitReached:
		writeLessonError(w, http.StatusUnprocessableEntity, string(ref.Code), fmt.Sprintf("%s already has %d open lessons; stop or codify some before teaching another.", repo, lessons.MaxOpenPerRepository))
	case lessons.BadTransition:
		writeLessonError(w, http.StatusConflict, string(ref.Code), fmt.Sprintf("Lesson %s cannot %s from its current state; reload the page to see its status.", lessons.ID(number), action))
	default:
		writeLessonError(w, http.StatusUnprocessableEntity, string(ref.Code), "The lesson request was refused; adjust the input and try again.")
	}
}

// listLessons: GET /api/lessons?repo=owner/name&state=
func (s *Server) listLessons(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.lessonsEnabled() {
		writeJSON(w, map[string]any{"enabled": false})
		return
	}
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	if len(repo) > 140 || !repositoryRE.MatchString(repo) {
		writeLessonError(w, http.StatusBadRequest, "bad_repository", "Pass ?repo=owner/name to view a repository's lessons.")
		return
	}
	var filterStates []lessons.State
	if rawState := strings.TrimSpace(r.URL.Query().Get("state")); rawState != "" && rawState != "all" {
		validStates := lessons.States()
		for part := range strings.SplitSeq(rawState, ",") {
			st := lessons.State(strings.TrimSpace(part))
			if !slices.Contains(validStates, st) {
				writeLessonError(w, http.StatusBadRequest, "bad_state", "Choose a valid lesson state such as active, stopped, or suspended.")
				return
			}
			filterStates = append(filterStates, st)
		}
	}
	read, write, _, err := s.repoStanding(r.Context(), p, repo)
	switch {
	case err != nil:
		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return
	case !read:
		writeLessonError(w, http.StatusForbidden, string(lessons.NotPermitted), fmt.Sprintf("You need read access to %s to view its lessons.", repo))
		return
	}
	ls, err := s.Lessons.ListLessons(r.Context(), repo, filterStates)
	if err != nil {
		s.log().Warn("list lessons failed", "repository", repo, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "lessons_unavailable", "Lessons could not be loaded right now; retry in a moment.")
		return
	}
	omittedLastRun, err := s.Lessons.LatestOmittedRecallRun(r.Context(), repo)
	if err != nil {
		s.log().Warn("latest omitted recall run failed", "repository", repo, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "lessons_unavailable", "Lessons could not be loaded right now; retry in a moment.")
		return
	}
	now := s.now()
	views := make([]lessonView, 0, len(ls))
	for _, l := range ls {
		views = append(views, lessonViewFor(l, write, now))
	}
	writeJSON(w, struct {
		Enabled        bool         `json:"enabled"`
		Repository     string       `json:"repository"`
		Viewer         lessonViewer `json:"viewer"`
		Lessons        []lessonView `json:"lessons"`
		OmittedLastRun int          `json:"omittedLastRun"`
	}{
		Enabled:    true,
		Repository: strings.ToLower(repo),
		Viewer: lessonViewer{
			CanTeach:  write,
			CanStop:   write,
			CanResume: write,
			CanEdit:   write,
			CanCodify: write,
		},
		Lessons:        views,
		OmittedLastRun: omittedLastRun,
	})
}

// teachLesson: POST /api/lessons
func (s *Server) teachLesson(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.lessonsEnabled() {
		writeLessonError(w, http.StatusNotFound, "learning_disabled", "Learning is off for this Maku install; ask an operator to enable learning.enabled.")
		return
	}
	var in struct {
		Repository string   `json:"repository"`
		Text       string   `json:"text"`
		Class      string   `json:"class"`
		Paths      []string `json:"paths"`
		DataClass  string   `json:"dataClass"`
		RoomID     string   `json:"roomID"`
		Seq        int64    `json:"seq"`
	}
	if !decodeLessonJSON(w, r, &in) {
		return
	}
	if len(in.Repository) > 140 || !repositoryRE.MatchString(in.Repository) {
		writeLessonError(w, http.StatusBadRequest, "bad_repository", "Specify a repository in owner/name form.")
		return
	}
	if !validLessonClass(in.Class) || !validLessonPaths(in.Paths) {
		writeLessonError(w, http.StatusBadRequest, "bad_scope", "Specify a valid task class and at most 32 path patterns.")
		return
	}
	_, write, login, err := s.repoStanding(r.Context(), p, in.Repository)
	switch {
	case err != nil:
		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return
	case !write:
		writeLessonError(w, http.StatusForbidden, string(lessons.NotPermitted), fmt.Sprintf("You need write access to %s to teach a lesson.", in.Repository))
		return
	}
	dataClass := in.DataClass
	sourceURL := ""
	if in.RoomID != "" {
		if in.DataClass != "" {
			writeLessonError(w, http.StatusBadRequest, "bad_data_class", "Omit dataClass when teaching from a room because it comes from the room.")
			return
		}
		if in.Seq < 0 {
			writeLessonError(w, http.StatusBadRequest, "bad_seq", "Provide a non-negative message seq when teaching from a room.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
		room, _, _, err := s.readRoom(ctx, in.RoomID, p)
		cancel()
		if err != nil {
			if errors.Is(err, errNoSuchRoom) {
				writeLessonError(w, http.StatusNotFound, "no_room", "Open a room you can access and try again.")
				return
			}
			writeLessonError(w, http.StatusServiceUnavailable, "room_unavailable", "The room could not be verified right now; retry in a moment.")
			return
		}
		if room.Spec.Repository != "" && !strings.EqualFold(room.Spec.Repository, in.Repository) {
			writeLessonError(w, http.StatusBadRequest, "room_repository_mismatch", "Teach the lesson on the room's own repository.")
			return
		}
		dataClass = room.Spec.DataClass
		if dataClass != "public" {
			dataClass = "internal"
		}
		if in.Seq > 0 {
			sourceURL = fmt.Sprintf("/r/%s#%d", in.RoomID, in.Seq)
		} else {
			sourceURL = "/r/" + in.RoomID
		}
	} else {
		if dataClass == "" {
			dataClass = "public"
		}
		if dataClass != "public" && dataClass != "internal" {
			writeLessonError(w, http.StatusBadRequest, "bad_data_class", "Set dataClass to public or internal.")
			return
		}
	}
	cleanText, err := lessons.CleanText(in.Text, s.lessonRedactor())
	if err != nil {
		var ref *lessons.RefusedError
		if errors.As(err, &ref) {
			mapLessonRefusal(w, ref, in.Repository, 0, "teach")
			return
		}
		writeLessonError(w, http.StatusServiceUnavailable, "lessons_unavailable", "The lesson could not be validated right now; retry in a moment.")
		return
	}
	author := login
	if author == "" {
		author = p.ID
	}
	l, err := s.Lessons.TeachLesson(r.Context(), store.LessonInput{
		Repository: in.Repository,
		Text:       cleanText,
		Class:      in.Class,
		DataClass:  dataClass,
		Origin:     "taught",
		Author:     author,
		SourceURL:  sourceURL,
		Paths:      in.Paths,
	})
	if err != nil {
		var ref *lessons.RefusedError
		if errors.As(err, &ref) {
			mapLessonRefusal(w, ref, in.Repository, 0, "teach")
			return
		}
		s.log().Warn("teach lesson failed", "repository", in.Repository, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "lessons_unavailable", "The lesson could not be saved right now; retry in a moment.")
		return
	}
	if s.Metrics != nil {
		s.Metrics.LearningAction(r.Context(), l.Repository, string(lessons.Teach))
	}
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, map[string]any{"lesson": lessonViewFor(l, true, s.now())})
}

// editLesson: PATCH /api/lessons/{owner}/{name}/{number}
func (s *Server) editLesson(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.lessonsEnabled() {
		writeLessonError(w, http.StatusNotFound, "learning_disabled", "Learning is off for this Maku install; ask an operator to enable learning.enabled.")
		return
	}
	repo := r.PathValue("owner") + "/" + r.PathValue("name")
	number, err := strconv.Atoi(r.PathValue("number"))
	if len(repo) > 140 || !repositoryRE.MatchString(repo) || err != nil || number < 1 {
		writeLessonError(w, http.StatusBadRequest, "bad_lesson", "Specify a valid repository and lesson number.")
		return
	}
	var in struct {
		Version *int      `json:"version"`
		Text    *string   `json:"text"`
		Class   *string   `json:"class"`
		Paths   *[]string `json:"paths"`
	}
	if !decodeLessonJSON(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		writeLessonError(w, http.StatusBadRequest, "bad_version", "Specify the current lesson version before saving an edit.")
		return
	}
	if in.Text == nil && in.Class == nil && in.Paths == nil {
		writeLessonError(w, http.StatusBadRequest, "bad_edit", "Provide text, class, or paths to update the lesson.")
		return
	}
	if in.Class != nil && !validLessonClass(*in.Class) {
		writeLessonError(w, http.StatusBadRequest, "bad_scope", "Specify a valid task class.")
		return
	}
	if in.Paths != nil && !validLessonPaths(*in.Paths) {
		writeLessonError(w, http.StatusBadRequest, "bad_scope", "Specify at most 32 valid path patterns.")
		return
	}
	_, write, login, err := s.repoStanding(r.Context(), p, repo)
	switch {
	case err != nil:
		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return
	case !write:
		writeLessonError(w, http.StatusForbidden, string(lessons.NotPermitted), fmt.Sprintf("You need write access to %s to edit a lesson.", repo))
		return
	}
	if in.Text != nil {
		cleanText, cerr := lessons.CleanText(*in.Text, s.lessonRedactor())
		if cerr != nil {
			var ref *lessons.RefusedError
			if errors.As(cerr, &ref) {
				mapLessonRefusal(w, ref, repo, number, "edit")
				return
			}
			writeLessonError(w, http.StatusServiceUnavailable, "lessons_unavailable", "The lesson could not be validated right now; retry in a moment.")
			return
		}
		in.Text = &cleanText
	}
	author := login
	if author == "" {
		author = p.ID
	}
	l, err := s.Lessons.EditLesson(r.Context(), repo, number, *in.Version, store.LessonEdit{
		Text:   in.Text,
		Class:  in.Class,
		Paths:  in.Paths,
		Author: author,
	})
	if err != nil {
		var ref *lessons.RefusedError
		switch {
		case errors.Is(err, store.ErrNoLesson):
			writeLessonError(w, http.StatusNotFound, string(lessons.NoSuchLesson), fmt.Sprintf("Lesson %s was not found in %s; check the lesson number and try again.", lessons.ID(number), repo))
		case errors.Is(err, store.ErrLessonVersionConflict):
			writeLessonError(w, http.StatusConflict, "version_conflict", fmt.Sprintf("%s changed since you opened it; reload.", lessons.ID(number)))
		case errors.As(err, &ref):
			mapLessonRefusal(w, ref, repo, number, "edit")
		default:
			s.log().Warn("edit lesson failed", "repository", repo, "number", number, "err", err)
			writeLessonError(w, http.StatusServiceUnavailable, "lessons_unavailable", "The lesson could not be saved right now; retry in a moment.")
		}
		return
	}
	if s.Metrics != nil {
		s.Metrics.LearningAction(r.Context(), l.Repository, string(lessons.Edit))
	}
	writeJSON(w, map[string]any{"lesson": lessonViewFor(l, true, s.now())})
}

func mapCodifyError(w http.ResponseWriter, err error, class string) {
	var ref runrequest.ErrCodifyRefused
	var tooLarge codify.ErrTooLarge
	var reqRef runrequest.ErrRefused
	switch {
	case errors.Is(err, codify.ErrNoClass):
		writeLessonError(w, http.StatusUnprocessableEntity, "codify_no_class", "Assign a task class to the lesson before codifying it.")
	case errors.As(err, &tooLarge):
		writeLessonError(w, http.StatusUnprocessableEntity, "codify_too_large", fmt.Sprintf("The %s steering note would be %d bytes, over its %d-byte limit.", class, tooLarge.Resulting, steering.MaxBytes))
	case errors.Is(err, codify.ErrInvalidNote):
		writeLessonError(w, http.StatusUnprocessableEntity, "codify_invalid_note", fmt.Sprintf("The %s steering note failed validation; fix the steering file before codifying.", class))
	case errors.Is(err, codify.ErrNoConnection), errors.Is(err, promotepkg.ErrNoConnection):
		writeLessonError(w, http.StatusServiceUnavailable, "codify_no_connection", "The repository has no GitHub App connection; retry in a moment.")
	case errors.As(err, &ref):
		status := ref.Status
		if status < 400 {
			status = http.StatusServiceUnavailable
		}
		code := ref.Reason
		if code == "" || code == "refused" {
			code = "codify_refused"
		}
		msg := strings.TrimSpace(ref.Message)
		if msg == "" {
			switch code {
			case "codify_no_class":
				msg = "Assign a task class to the lesson before codifying it."
			case "codify_too_large":
				msg = fmt.Sprintf("The %s steering note would be %d bytes, over its %d-byte limit.", class, ref.Resulting, steering.MaxBytes)
			case "codify_invalid_note":
				msg = fmt.Sprintf("The %s steering note failed validation; fix the steering file before codifying.", class)
			case "codify_no_connection":
				msg = "The repository has no GitHub App connection; retry in a moment."
			case "not_a_maintainer":
				msg = "You need write access to this repository on GitHub to codify a lesson."
			case "human_only":
				msg = "Sign in as a human maintainer to codify a lesson."
			default:
				msg = "Could not open the codify pull request right now; retry in a moment."
			}
		} else if !strings.HasSuffix(msg, ".") {
			msg += "."
		}
		writeLessonError(w, status, code, msg)
	case errors.Is(err, runrequest.ErrForbidden):
		writeLessonError(w, http.StatusForbidden, "human_only", "Sign in as a human maintainer to codify a lesson.")
	case errors.As(err, &reqRef):
		status := reqRef.Status
		if status < 400 {
			status = http.StatusServiceUnavailable
		}
		writeLessonError(w, status, cmp.Or(reqRef.Reason, "codify_refused"), "Could not open the codify pull request right now; retry in a moment.")
	default:
		writeLessonError(w, http.StatusServiceUnavailable, "codify_unavailable", "Could not open the codify pull request right now; retry in a moment.")
	}
}

// actOnLesson: POST /api/lessons/{owner}/{name}/{number}/actions
func (s *Server) actOnLesson(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.lessonsEnabled() {
		writeLessonError(w, http.StatusNotFound, "learning_disabled", "Learning is off for this Maku install; ask an operator to enable learning.enabled.")
		return
	}
	repo := r.PathValue("owner") + "/" + r.PathValue("name")
	number, err := strconv.Atoi(r.PathValue("number"))
	if len(repo) > 140 || !repositoryRE.MatchString(repo) || err != nil || number < 1 {
		writeLessonError(w, http.StatusBadRequest, "bad_lesson", "Specify a valid repository and lesson number.")
		return
	}
	var in struct {
		Action string `json:"action"`
		RoomID string `json:"roomID"`
		RunID  string `json:"runID"`
	}
	if !decodeLessonJSON(w, r, &in) {
		return
	}
	var actor string
	isWriter := false
	switch lessons.Action(in.Action) {
	case lessons.Codify:
		_, write, _, err := s.repoStanding(r.Context(), p, repo)
		switch {
		case err != nil:
			writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
			return
		case !write:
			writeLessonError(w, http.StatusForbidden, string(lessons.NotPermitted), fmt.Sprintf("You need write access to %s to codify a lesson.", repo))
			return
		}
		if p.Kind != envelope.ActorHuman || p.Sponsored || p.AccessToken == "" {
			writeLessonError(w, http.StatusForbidden, "human_only", "Sign in as a human maintainer to codify a lesson.")
			return
		}
		if s.Codify == nil {
			writeLessonError(w, http.StatusServiceUnavailable, "codify_unavailable", "Codifying lessons is not configured for this Maku install; ask an operator to check the factory URL.")
			return
		}
		l, err := s.Lessons.GetLesson(r.Context(), repo, number)
		if err != nil {
			if errors.Is(err, store.ErrNoLesson) {
				writeLessonError(w, http.StatusNotFound, string(lessons.NoSuchLesson), fmt.Sprintf("Lesson %s was not found in %s; check the lesson number and try again.", lessons.ID(number), repo))
				return
			}
			s.log().Warn("get lesson for codify failed", "repository", repo, "number", number, "err", err)
			writeLessonError(w, http.StatusServiceUnavailable, "lessons_unavailable", "The lesson could not be loaded right now; retry in a moment.")
			return
		}
		if l.State != lessons.Active {
			writeLessonError(w, http.StatusConflict, string(lessons.BadTransition), fmt.Sprintf("Lesson %s cannot codify from its current state; reload the page to see its status.", lessons.ID(number)))
			return
		}
		if l.Class == "" {
			writeLessonError(w, http.StatusUnprocessableEntity, "codify_no_class", "Assign a task class to the lesson before codifying it.")
			return
		}
		res, err := s.Codify.CodifyLesson(r.Context(), p.AccessToken, cmp.Or(l.Repository, repo), l.Class, lessons.ID(l.Number), l.Text, codify.Meta{
			Source:      l.SourceURL,
			RecallCount: l.RecallCount,
		})
		if err != nil {
			mapCodifyError(w, err, l.Class)
			return
		}
		if err := s.Lessons.SetCodifyPR(r.Context(), repo, number, res.Number); err != nil {
			var ref *lessons.RefusedError
			switch {
			case errors.Is(err, store.ErrNoLesson):
				writeLessonError(w, http.StatusNotFound, string(lessons.NoSuchLesson), fmt.Sprintf("Lesson %s was not found in %s; check the lesson number and try again.", lessons.ID(number), repo))
			case errors.As(err, &ref):
				mapLessonRefusal(w, ref, repo, number, in.Action)
			default:
				s.log().Warn("set codify pr failed", "repository", repo, "number", number, "pr", res.Number, "err", err)
				writeLessonError(w, http.StatusServiceUnavailable, "lessons_unavailable", "The codify pull request was opened, but the lesson could not be updated right now; retry in a moment.")
			}
			return
		}
		updated, err := s.Lessons.GetLesson(r.Context(), repo, number)
		if err != nil {
			pr := res.Number
			l.CodifyPR = &pr
			updated = l
		}
		writeJSON(w, map[string]any{
			"lesson": lessonViewFor(updated, true, s.now()),
			"pullRequest": map[string]any{
				"number":  res.Number,
				"url":     res.URL,
				"created": res.Created,
			},
		})
		return
	case lessons.Stop, lessons.Resume:
		_, write, login, err := s.repoStanding(r.Context(), p, repo)
		switch {
		case err != nil:
			writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
			return
		case !write:
			writeLessonError(w, http.StatusForbidden, string(lessons.NotPermitted), fmt.Sprintf("You need write access to %s to %s a lesson.", repo, in.Action))
			return
		}
		isWriter = true
		actor = login
		if actor == "" {
			actor = p.ID
		}
	case lessons.NotRelevant:
		if in.RoomID == "" {
			writeLessonError(w, http.StatusBadRequest, "room_required", "Provide the roomID where this lesson was recalled to mark it not relevant.")
			return
		}
		if in.RunID != "" && !envelope.ValidID(in.RunID) {
			writeLessonError(w, http.StatusBadRequest, "bad_run", "Provide an 8-character runID or omit it.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
		room, _, _, err := s.readRoom(ctx, in.RoomID, p)
		cancel()
		if err != nil {
			if errors.Is(err, errNoSuchRoom) {
				writeLessonError(w, http.StatusNotFound, "no_room", "Open a room you can read before voting on its lessons.")
				return
			}
			writeLessonError(w, http.StatusServiceUnavailable, "room_unavailable", "The room could not be verified right now; retry in a moment.")
			return
		}
		if room.Spec.Repository != "" && !strings.EqualFold(room.Spec.Repository, repo) {
			writeLessonError(w, http.StatusBadRequest, "room_repository_mismatch", "Vote on a lesson from a room of the same repository.")
			return
		}
		if s.Identity != nil && !p.Sponsored {
			lctx, lcancel := context.WithTimeout(r.Context(), accessWait)
			login, _ := s.Identity.Login(lctx, p.Sub, repo)
			lcancel()
			actor = login
		}
		if actor == "" {
			actor = p.ID
		}
	default:
		writeLessonError(w, http.StatusBadRequest, "bad_action", "Choose stop, resume, not_relevant, or codify as the lesson action.")
		return
	}

	l, recorded, err := s.Lessons.ActOnLessonOnce(r.Context(), repo, number, store.LessonActorAction{
		Action: lessons.Action(in.Action),
		Actor:  actor,
		RoomID: in.RoomID,
		RunID:  in.RunID,
	})
	if err != nil {
		var ref *lessons.RefusedError
		switch {
		case errors.Is(err, store.ErrNoLesson):
			writeLessonError(w, http.StatusNotFound, string(lessons.NoSuchLesson), fmt.Sprintf("Lesson %s was not found in %s; check the lesson number and try again.", lessons.ID(number), repo))
		case errors.As(err, &ref):
			mapLessonRefusal(w, ref, repo, number, in.Action)
		default:
			s.log().Warn("lesson action failed", "repository", repo, "number", number, "action", in.Action, "err", err)
			writeLessonError(w, http.StatusServiceUnavailable, "lessons_unavailable", "The lesson action could not be saved right now; retry in a moment.")
		}
		return
	}
	if recorded && s.Metrics != nil {
		s.Metrics.LearningAction(r.Context(), l.Repository, in.Action)
	}
	writeJSON(w, map[string]any{"lesson": lessonViewFor(l, isWriter, s.now())})
}

type roomLessonRunView struct {
	RunID   string       `json:"runID"`
	Role    string       `json:"role"`
	Outcome string       `json:"outcome"`
	Omitted int          `json:"omitted,omitempty"`
	Lessons []lessonView `json:"lessons"`
	At      time.Time    `json:"at"`
}

// roomLessons: GET /api/rooms/{id}/lessons
func (s *Server) roomLessons(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.lessonsEnabled() {
		writeJSON(w, map[string]any{"enabled": false})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	id := r.PathValue("id")
	room, row, _, err := s.readRoom(ctx, id, p)
	if err != nil {
		if errors.Is(err, errNoSuchRoom) {
			writeLessonError(w, http.StatusNotFound, "no_room", "Check the room ID and make sure you have read access to this room.")
			return
		}
		writeLessonError(w, http.StatusServiceUnavailable, "room_unavailable", "The room could not be loaded right now; retry in a moment.")
		return
	}
	recorded, err := s.Lessons.RoomLessons(ctx, id)
	if err != nil {
		s.log().Warn("room lessons read failed", "room", id, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "lessons_unavailable", "Room lessons could not be loaded right now; retry in a moment.")
		return
	}
	fold, err := s.foldOf(ctx, room, row)
	if err != nil {
		writeLessonError(w, http.StatusServiceUnavailable, "log_unavailable", "The room log could not be read right now; retry in a moment.")
		return
	}

	var viewer lessonViewer
	if room.Spec.Repository != "" {
		if _, write, _, err := s.repoStanding(ctx, p, room.Spec.Repository); err == nil {
			viewer = lessonViewer{CanTeach: write, CanStop: write, CanResume: write, CanEdit: write, CanCodify: write}
		}
	}

	now := s.now()
	byRun := make(map[string]store.LessonRecallRun, len(recorded))
	for _, rec := range recorded {
		byRun[rec.RunID] = rec
	}
	seen := make(map[string]bool, len(recorded))
	var runs []roomLessonRunView
	if fold.Facts != nil {
		for _, rf := range fold.Facts.Runs {
			rec, found := byRun[rf.ID]
			if found {
				seen[rf.ID] = true
				views := make([]lessonView, 0, len(rec.Lessons))
				for _, l := range rec.Lessons {
					views = append(views, lessonViewFor(l, viewer.CanStop, now))
				}
				runs = append(runs, roomLessonRunView{
					RunID:   rf.ID,
					Role:    rf.Role,
					Outcome: rec.Outcome,
					Omitted: rec.Omitted,
					Lessons: views,
					At:      rec.At,
				})
				continue
			}
			if rf.Role == "implementer" || rf.Role == "reviewer" {
				runs = append(runs, roomLessonRunView{
					RunID:   rf.ID,
					Role:    rf.Role,
					Outcome: "unavailable",
					Lessons: []lessonView{},
					At:      rf.StartedAt,
				})
			}
		}
	}
	for _, rec := range recorded {
		if seen[rec.RunID] {
			continue
		}
		views := make([]lessonView, 0, len(rec.Lessons))
		for _, l := range rec.Lessons {
			views = append(views, lessonViewFor(l, viewer.CanStop, now))
		}
		runs = append(runs, roomLessonRunView{
			RunID:   rec.RunID,
			Outcome: rec.Outcome,
			Omitted: rec.Omitted,
			Lessons: views,
			At:      rec.At,
		})
	}
	if runs == nil {
		runs = []roomLessonRunView{}
	}

	writeJSON(w, struct {
		Enabled    bool                `json:"enabled"`
		Repository string              `json:"repository,omitempty"`
		Viewer     lessonViewer        `json:"viewer"`
		Runs       []roomLessonRunView `json:"runs"`
	}{
		Enabled:    true,
		Repository: strings.ToLower(room.Spec.Repository),
		Viewer:     viewer,
		Runs:       runs,
	})
}
