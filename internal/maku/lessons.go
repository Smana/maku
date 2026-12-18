// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/httpx"
)

// LessonViewer describes the caller's permissions on a repository's lessons.
type LessonViewer struct {
	CanTeach  bool `json:"canTeach"`
	CanStop   bool `json:"canStop"`
	CanResume bool `json:"canResume"`
	CanEdit   bool `json:"canEdit"`
	CanCodify bool `json:"canCodify"`
}

// LessonVote is one "not relevant here" vote on a lesson.
type LessonVote struct {
	Actor  string    `json:"actor"`
	RoomID string    `json:"roomID"`
	At     time.Time `json:"at"`
}

// Lesson is one repository lesson as served by /api/lessons.
type Lesson struct {
	ID               string       `json:"id"`
	Number           int          `json:"number"`
	Version          int          `json:"version"`
	State            string       `json:"state"`
	Text             string       `json:"text"`
	Class            string       `json:"class"`
	Paths            []string     `json:"paths"`
	TaughtBy         string       `json:"taughtBy"`
	Source           string       `json:"source"`
	RecallCount      int          `json:"recallCount"`
	LastRecalledAt   *time.Time   `json:"lastRecalledAt"`
	NotRelevantCount int          `json:"notRelevantCount"`
	Votes            []LessonVote `json:"votes,omitempty"`
	Attention        string       `json:"attention,omitempty"`
	ReadyToCodify    bool         `json:"readyToCodify"`
	CodifyPR         *int         `json:"codifyPR,omitempty"`
	CreatedAt        time.Time    `json:"createdAt"`
	UpdatedAt        time.Time    `json:"updatedAt"`
}

// LessonList is GET /api/lessons's answer, retaining the raw broker JSON for --json.
type LessonList struct {
	Enabled        bool         `json:"enabled"`
	Repository     string       `json:"repository"`
	Viewer         LessonViewer `json:"viewer"`
	Lessons        []Lesson     `json:"lessons"`
	OmittedLastRun int          `json:"omittedLastRun"`
	raw            json.RawMessage
}

// Raw returns the broker's JSON response unchanged for --json output.
func (l LessonList) Raw() json.RawMessage { return l.raw }

// LessonResult is POST /api/lessons or POST /api/lessons/.../actions's answer, retaining raw JSON.
type LessonResult struct {
	Lesson Lesson `json:"lesson"`
	raw    json.RawMessage
}

// Raw returns the broker's JSON response unchanged for --json output.
func (r LessonResult) Raw() json.RawMessage { return r.raw }

// TeachLessonRequest is the request body for POST /api/lessons.
type TeachLessonRequest struct {
	Repository string   `json:"repository"`
	Text       string   `json:"text"`
	Class      string   `json:"class,omitempty"`
	Paths      []string `json:"paths,omitempty"`
	DataClass  string   `json:"dataClass,omitempty"`
}

// EditLessonRequest is the request body for PATCH /api/lessons/{owner}/{name}/{number}.
type EditLessonRequest struct {
	Version int       `json:"version"`
	Text    *string   `json:"text,omitempty"`
	Class   *string   `json:"class,omitempty"`
	Paths   *[]string `json:"paths,omitempty"`
}

// CodifyPullRequest describes the steering-note pull request opened or reused for a lesson.
type CodifyPullRequest struct {
	Number  int    `json:"number"`
	URL     string `json:"url"`
	Created bool   `json:"created"`
}

// CodifyLessonResult is POST /api/lessons/{owner}/{name}/{number}/actions's answer for codify,
// retaining raw JSON.
type CodifyLessonResult struct {
	Lesson      Lesson            `json:"lesson"`
	PullRequest CodifyPullRequest `json:"pullRequest"`
	raw         json.RawMessage
}

// Raw returns the broker's JSON response unchanged for --json output.
func (r CodifyLessonResult) Raw() json.RawMessage { return r.raw }

// LessonError is a structured {code, message} refusal returned by the broker's lesson routes.
type LessonError struct {
	Status  int
	Code    string
	Message string
}

// Error implements error, returning the broker's sentence sanitized through SafeText.
func (e *LessonError) Error() string {
	if msg := SafeText(strings.TrimSpace(e.Message)); msg != "" {
		return msg
	}
	if e.Code != "" {
		return fmt.Sprintf("learning: %s (%d)", SafeText(e.Code), e.Status)
	}
	return fmt.Sprintf("learning: HTTP %d", e.Status)
}

func readLessonError(op string, resp *http.Response) error {
	raw, err := httpx.ReadBody(resp.Body, 16<<10)
	if err != nil {
		return fmt.Errorf("%s: HTTP %d", op, resp.StatusCode)
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &body) == nil && (body.Code != "" || body.Message != "") {
		return &LessonError{Status: resp.StatusCode, Code: body.Code, Message: body.Message}
	}
	return &LessonError{Status: resp.StatusCode, Message: OneLine(string(raw))}
}

// repositoryRE matches owner/name for a repository.
var repositoryRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// RepositoryFromRemote extracts owner/name from a git remote URL, or "" if it is not one.
func RepositoryFromRemote(remote string) string {
	return repositoryOf(strings.TrimSpace(remote))
}

// repositoryOf is owner/name from a remote URL: https://host/owner/name(.git), ssh://user@host/owner/name
// or user@host:owner/name; "" for a local path or anything else.
func repositoryOf(remote string) string {
	var path string
	switch {
	case strings.Contains(remote, "://"):
		_, rest, _ := strings.Cut(remote, "://")
		_, path, _ = strings.Cut(rest, "/")
	case strings.Contains(remote, ":") && !strings.HasPrefix(remote, "/"):
		_, path, _ = strings.Cut(remote, ":")
	default:
		return ""
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return ""
	}
	repo := parts[len(parts)-2] + "/" + parts[len(parts)-1]
	if !repositoryRE.MatchString(repo) {
		return ""
	}
	return repo
}

// ListLessons reads GET /api/lessons?repo=<repo>[&state=<state>] from the broker.
func (c Client) ListLessons(ctx context.Context, repo, state string) (LessonList, error) {
	var out LessonList
	if !ValidRepository(repo) {
		return out, fmt.Errorf("learning list: invalid repository %q (expected owner/name)", SafeText(repo))
	}
	h, err := c.header(ctx)
	if err != nil {
		return out, err
	}
	q := url.Values{}
	q.Set("repo", repo)
	if state != "" {
		q.Set("state", state)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/api/lessons?"+q.Encode(), nil)
	if err != nil {
		return out, fmt.Errorf("learning list: %w", err)
	}
	req.Header = h
	resp, err := c.HC.Do(req)
	if err != nil {
		return out, fmt.Errorf("learning list: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return out, readLessonError("learning list", resp)
	}
	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return out, fmt.Errorf("learning list: %w", err)
	}
	out.raw = bytes.TrimSpace(raw)
	if err := json.Unmarshal(raw, &out); err != nil {
		return LessonList{}, fmt.Errorf("learning list: %w", err)
	}
	return out, nil
}

// TeachLesson posts POST /api/lessons to create an active repository lesson.
func (c Client) TeachLesson(ctx context.Context, in TeachLessonRequest) (LessonResult, error) {
	var out LessonResult
	if !ValidRepository(in.Repository) {
		return out, fmt.Errorf("learning teach: invalid repository %q (expected owner/name)", SafeText(in.Repository))
	}
	h, err := c.header(ctx)
	if err != nil {
		return out, err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return out, fmt.Errorf("learning teach: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/api/lessons", bytes.NewReader(body))
	if err != nil {
		return out, fmt.Errorf("learning teach: %w", err)
	}
	req.Header = h
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HC.Do(req)
	if err != nil {
		return out, fmt.Errorf("learning teach: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return out, readLessonError("learning teach", resp)
	}
	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return out, fmt.Errorf("learning teach: %w", err)
	}
	out.raw = bytes.TrimSpace(raw)
	if err := json.Unmarshal(raw, &out); err != nil {
		return LessonResult{}, fmt.Errorf("learning teach: %w", err)
	}
	return out, nil
}

// ActOnLesson posts POST /api/lessons/{owner}/{name}/{number}/actions with action ("stop" or "resume").
func (c Client) ActOnLesson(ctx context.Context, repo string, number int, action string) (LessonResult, error) {
	var out LessonResult
	if !ValidRepository(repo) {
		return out, fmt.Errorf("learning %s: invalid repository %q (expected owner/name)", action, SafeText(repo))
	}
	if number < 1 {
		return out, fmt.Errorf("learning %s: invalid lesson number %d", action, number)
	}
	owner, name, _ := strings.Cut(repo, "/")
	path := "/api/lessons/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + strconv.Itoa(number) + "/actions"
	h, err := c.header(ctx)
	if err != nil {
		return out, err
	}
	body, err := json.Marshal(struct {
		Action string `json:"action"`
	}{Action: action})
	if err != nil {
		return out, fmt.Errorf("learning %s: %w", action, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+path, bytes.NewReader(body))
	if err != nil {
		return out, fmt.Errorf("learning %s: %w", action, err)
	}
	req.Header = h
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HC.Do(req)
	if err != nil {
		return out, fmt.Errorf("learning %s: %w", action, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return out, readLessonError("learning "+action, resp)
	}
	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return out, fmt.Errorf("learning %s: %w", action, err)
	}
	out.raw = bytes.TrimSpace(raw)
	if err := json.Unmarshal(raw, &out); err != nil {
		return LessonResult{}, fmt.Errorf("learning %s: %w", action, err)
	}
	return out, nil
}

// EditLesson patches PATCH /api/lessons/{owner}/{name}/{number} with optimistic version concurrency.
func (c Client) EditLesson(ctx context.Context, repo string, number int, in EditLessonRequest) (LessonResult, error) {
	var out LessonResult
	if !ValidRepository(repo) {
		return out, fmt.Errorf("learning edit: invalid repository %q (expected owner/name)", SafeText(repo))
	}
	if number < 1 {
		return out, fmt.Errorf("learning edit: invalid lesson number %d", number)
	}
	owner, name, _ := strings.Cut(repo, "/")
	path := "/api/lessons/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + strconv.Itoa(number)
	h, err := c.header(ctx)
	if err != nil {
		return out, err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return out, fmt.Errorf("learning edit: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, c.URL+path, bytes.NewReader(body))
	if err != nil {
		return out, fmt.Errorf("learning edit: %w", err)
	}
	req.Header = h
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HC.Do(req)
	if err != nil {
		return out, fmt.Errorf("learning edit: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return out, readLessonError("learning edit", resp)
	}
	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return out, fmt.Errorf("learning edit: %w", err)
	}
	out.raw = bytes.TrimSpace(raw)
	if err := json.Unmarshal(raw, &out); err != nil {
		return LessonResult{}, fmt.Errorf("learning edit: %w", err)
	}
	return out, nil
}

// CodifyLesson posts POST /api/lessons/{owner}/{name}/{number}/actions with action "codify".
func (c Client) CodifyLesson(ctx context.Context, repo string, number int) (CodifyLessonResult, error) {
	var out CodifyLessonResult
	if !ValidRepository(repo) {
		return out, fmt.Errorf("learning codify: invalid repository %q (expected owner/name)", SafeText(repo))
	}
	if number < 1 {
		return out, fmt.Errorf("learning codify: invalid lesson number %d", number)
	}
	owner, name, _ := strings.Cut(repo, "/")
	path := "/api/lessons/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + strconv.Itoa(number) + "/actions"
	h, err := c.header(ctx)
	if err != nil {
		return out, err
	}
	body := []byte(`{"action":"codify"}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+path, bytes.NewReader(body))
	if err != nil {
		return out, fmt.Errorf("learning codify: %w", err)
	}
	req.Header = h
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HC.Do(req)
	if err != nil {
		return out, fmt.Errorf("learning codify: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return out, readLessonError("learning codify", resp)
	}
	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return out, fmt.Errorf("learning codify: %w", err)
	}
	out.raw = bytes.TrimSpace(raw)
	if err := json.Unmarshal(raw, &out); err != nil {
		return CodifyLessonResult{}, fmt.Errorf("learning codify: %w", err)
	}
	return out, nil
}
