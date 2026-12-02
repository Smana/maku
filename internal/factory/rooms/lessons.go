// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/wire"
)

const (
	lessonsRoute          = "/v1/lessons"
	lessonActionsRoute    = "/v1/lessons/{owner}/{name}/{number}/actions"
	lessonsRecallRoute    = "/v1/lessons/recall"
	lessonsCodifyingRoute = "/v1/lessons/codifying"
	lessonCodifiedRoute   = "/v1/lessons/{owner}/{name}/{number}/codified"
	maxLessonReply        = 64 << 10
	maxCodifyingReply     = 512 << 10
)

var (
	// ErrLearningDisabled is 404 learning_disabled: learning.enabled is false on the broker.
	ErrLearningDisabled = errors.New("rooms: learning is disabled on the broker")
	// ErrNoLesson is 404 no_lesson: the repository holds no lesson with that number.
	ErrNoLesson = errors.New("rooms: no such lesson")
)

// LessonRefusedError reports why the broker refused a lesson mutation (HTTP 422 lesson_refused).
type LessonRefusedError struct {
	Code   string
	Detail string
	err    error
}

// Error implements error.
func (e *LessonRefusedError) Error() string {
	if e.Detail != "" {
		return e.Code + ": " + e.Detail
	}
	return e.Code
}

// Unwrap returns the underlying *APIError.
func (e *LessonRefusedError) Unwrap() error { return e.err }

// Lesson is one repository lesson returned by the broker's system API.
type Lesson struct {
	Repository string   `json:"repository,omitempty"`
	ID         string   `json:"id"`
	Number     int      `json:"number"`
	Version    int      `json:"version"`
	Text       string   `json:"text"`
	Class      string   `json:"class,omitempty"`
	Paths      []string `json:"paths,omitempty"`
	State      string   `json:"state"`
	CodifyPR   *int     `json:"codifyPR,omitempty"`
}

// TeachRequest is the payload sent to POST /v1/lessons.
type TeachRequest struct {
	Repository string   `json:"repository"`
	Text       string   `json:"text"`
	Class      string   `json:"class,omitempty"`
	Paths      []string `json:"paths,omitempty"`
	DataClass  string   `json:"dataClass,omitempty"`
	Author     string   `json:"author"`
	SourceURL  string   `json:"sourceURL,omitempty"`
}

// RecallRequest is the payload sent to POST /v1/lessons/recall.
type RecallRequest struct {
	Repository string `json:"repository"`
	DataClass  string `json:"dataClass"`
	Class      string `json:"class,omitempty"`
	RoomID     string `json:"roomID"`
	RunID      string `json:"runID"`
	Skip       bool   `json:"skip,omitempty"`
}

// Recall is the broker's response from POST /v1/lessons/recall.
type Recall struct {
	Outcome string   `json:"outcome"`
	Lessons []Lesson `json:"lessons"`
	Omitted int      `json:"omitted"`
}

func mapLessonError(err error) error {
	var api *APIError
	if errors.As(err, &api) && api.Reason == wire.ReasonLessonRefused {
		return &LessonRefusedError{Code: api.Code, Detail: api.Detail, err: api}
	}
	return err
}

func splitRepo(repository string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(repository, "/")
	if !ok || owner == "" || name == "" || strings.ContainsAny(repository, "?&#% ") || len(repository) > 140 {
		return "", "", fmt.Errorf("rooms: %q is not a repository", repository)
	}
	return owner, name, nil
}

// Teach creates an active repository lesson on the broker.
func (c *Client) Teach(ctx context.Context, in TeachRequest) (Lesson, error) {
	if _, _, err := splitRepo(in.Repository); err != nil {
		return Lesson{}, err
	}
	if strings.TrimSpace(in.Author) == "" {
		return Lesson{}, errors.New("rooms: lesson author is required")
	}
	var out struct {
		Lesson Lesson `json:"lesson"`
	}
	if err := c.call(ctx, http.MethodPost, lessonsRoute, lessonsRoute, "", "", in, maxLessonReply, &out); err != nil {
		return Lesson{}, mapLessonError(err)
	}
	return out.Lesson, nil
}

// StopLesson stops lesson number in repository on behalf of actor.
func (c *Client) StopLesson(ctx context.Context, repository string, number int, actor string) (Lesson, error) {
	owner, name, err := splitRepo(repository)
	if err != nil {
		return Lesson{}, err
	}
	if number < 1 {
		return Lesson{}, fmt.Errorf("rooms: lesson number %d must be positive", number)
	}
	if strings.TrimSpace(actor) == "" {
		return Lesson{}, errors.New("rooms: lesson actor is required")
	}
	path := "/v1/lessons/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + strconv.Itoa(number) + "/actions"
	in := struct {
		Action string `json:"action"`
		Actor  string `json:"actor"`
	}{Action: "stop", Actor: actor}
	var out struct {
		Lesson Lesson `json:"lesson"`
	}
	if err := c.call(ctx, http.MethodPost, lessonActionsRoute, path, "", "", in, maxLessonReply, &out); err != nil {
		return Lesson{}, mapLessonError(err)
	}
	return out.Lesson, nil
}

// Recall fetches and records active repository lessons for a run.
func (c *Client) Recall(ctx context.Context, in RecallRequest) (Recall, error) {
	if _, _, err := splitRepo(in.Repository); err != nil {
		return Recall{}, err
	}
	if !envelope.ValidID(in.RoomID) {
		return Recall{}, fmt.Errorf("rooms: %q is not a C2 room id", in.RoomID)
	}
	if !envelope.ValidID(in.RunID) {
		return Recall{}, fmt.Errorf("rooms: %q is not a C2 run id", in.RunID)
	}
	var out Recall
	if err := c.call(ctx, http.MethodPost, lessonsRecallRoute, lessonsRecallRoute, in.RoomID, "", in, maxLessonReply, &out); err != nil {
		return Recall{}, mapLessonError(err)
	}
	return out, nil
}

// CodifyingLessons lists all active lessons with an open codify pull request across all
// repositories.
func (c *Client) CodifyingLessons(ctx context.Context) ([]Lesson, error) {
	var out struct {
		Lessons []Lesson `json:"lessons"`
	}
	if err := c.call(ctx, http.MethodGet, lessonsCodifyingRoute, lessonsCodifyingRoute, "", "", nil, maxCodifyingReply, &out); err != nil {
		return nil, mapLessonError(err)
	}
	return out.Lessons, nil
}

// FinishCodify completes a codify pull request on the broker: when merged is true, the lesson
// transitions to codified; when false, its codify PR reference is cleared.
func (c *Client) FinishCodify(ctx context.Context, repository string, number int, merged bool) (Lesson, error) {
	owner, name, err := splitRepo(repository)
	if err != nil {
		return Lesson{}, err
	}
	if number < 1 {
		return Lesson{}, fmt.Errorf("rooms: lesson number %d must be positive", number)
	}
	path := "/v1/lessons/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + strconv.Itoa(number) + "/codified"
	in := struct {
		Merged bool `json:"merged"`
	}{Merged: merged}
	var out struct {
		Lesson Lesson `json:"lesson"`
	}
	if err := c.call(ctx, http.MethodPost, lessonCodifiedRoute, path, "", "", in, maxLessonReply, &out); err != nil {
		return Lesson{}, mapLessonError(err)
	}
	return out.Lesson, nil
}
