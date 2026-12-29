// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	fconfig "github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/httpx"
)

const maxRoutinesResponse = 1 << 20

var (
	routineCode   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
	routineRepoRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
)

func validRoutineRepo(owner, name string) bool {
	if owner == "" || owner == "." || owner == ".." || name == "" || name == "." || name == ".." {
		return false
	}
	return routineRepoRE.MatchString(owner + "/" + name)
}

func validRoutineRepoString(repo string) bool {
	owner, name, ok := strings.Cut(repo, "/")
	return ok && !strings.Contains(name, "/") && validRoutineRepo(owner, name)
}

func validRoutineTarget(owner, name, routine string) bool {
	return validRoutineRepo(owner, name) && fconfig.ValidRoutineName(routine)
}

func validDigestWindow(window string) bool {
	if !strings.HasSuffix(window, "d") {
		return false
	}
	numStr := strings.TrimSuffix(window, "d")
	n, err := strconv.Atoi(numStr)
	return err == nil && n >= 1 && n <= 30 && strconv.Itoa(n)+"d" == window
}

// RoutineDigest forwards GET /v1/routines/digest with optional repositories and window filters.
func (f Factory) RoutineDigest(ctx context.Context, accessToken string, repos []string, window string) (json.RawMessage, error) {
	if accessToken == "" {
		return nil, ErrForbidden
	}
	q := url.Values{}
	if window != "" {
		if !validDigestWindow(window) {
			return nil, fmt.Errorf("runrequest: invalid window %q", window)
		}
		q.Set("window", window)
	}
	if len(repos) > 0 {
		for _, repo := range repos {
			if !validRoutineRepoString(repo) {
				return nil, fmt.Errorf("runrequest: invalid repository %q", repo)
			}
		}
		q.Set("repositories", strings.Join(repos, ","))
	}
	path := "/v1/routines/digest"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	_, raw, err := f.callRoutines(ctx, http.MethodGet, accessToken, path, "", nil)
	return raw, err
}

// ListRoutines forwards GET /v1/routines[?repository=owner/name] with the caller's token.
func (f Factory) ListRoutines(ctx context.Context, accessToken, repo string) (json.RawMessage, error) {
	if accessToken == "" {
		return nil, ErrForbidden
	}
	path := "/v1/routines"
	if repo != "" {
		if !validRoutineRepoString(repo) {
			return nil, fmt.Errorf("runrequest: invalid repository %q", repo)
		}
		path += "?repository=" + url.QueryEscape(repo)
	}
	_, raw, err := f.callRoutines(ctx, http.MethodGet, accessToken, path, "", nil)
	return raw, err
}

// GetRoutine forwards GET /v1/routines/{owner}/{name}/{routine} with the caller's token.
func (f Factory) GetRoutine(ctx context.Context, accessToken, owner, name, routine string) (json.RawMessage, error) {
	if accessToken == "" {
		return nil, ErrForbidden
	}
	if !validRoutineTarget(owner, name, routine) {
		return nil, fmt.Errorf("runrequest: invalid routine target")
	}
	path := "/v1/routines/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + url.PathEscape(routine)
	_, raw, err := f.callRoutines(ctx, http.MethodGet, accessToken, path, "", nil)
	return raw, err
}

// RunRoutine forwards POST /v1/routines/{owner}/{name}/{routine}/runs with the caller's token.
func (f Factory) RunRoutine(ctx context.Context, accessToken, owner, name, routine, idempotencyKey string, body json.RawMessage) (int, json.RawMessage, error) {
	if accessToken == "" {
		return 0, nil, ErrForbidden
	}
	if !validRoutineTarget(owner, name, routine) {
		return 0, nil, fmt.Errorf("runrequest: invalid routine target")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		body = json.RawMessage("{}")
	}
	path := "/v1/routines/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + url.PathEscape(routine) + "/runs"
	return f.callRoutines(ctx, http.MethodPost, accessToken, path, idempotencyKey, body)
}

// PauseRoutine forwards POST /v1/routines/{owner}/{name}/{routine}/pause with the caller's token.
func (f Factory) PauseRoutine(ctx context.Context, accessToken, owner, name, routine string, body json.RawMessage) (json.RawMessage, error) {
	if accessToken == "" {
		return nil, ErrForbidden
	}
	if !validRoutineTarget(owner, name, routine) {
		return nil, fmt.Errorf("runrequest: invalid routine target")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		body = json.RawMessage("{}")
	}
	path := "/v1/routines/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + url.PathEscape(routine) + "/pause"
	_, raw, err := f.callRoutines(ctx, http.MethodPost, accessToken, path, "", body)
	return raw, err
}

// ResumeRoutine forwards POST /v1/routines/{owner}/{name}/{routine}/resume with the caller's token.
func (f Factory) ResumeRoutine(ctx context.Context, accessToken, owner, name, routine string, body json.RawMessage) (json.RawMessage, error) {
	if accessToken == "" {
		return nil, ErrForbidden
	}
	if !validRoutineTarget(owner, name, routine) {
		return nil, fmt.Errorf("runrequest: invalid routine target")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		body = json.RawMessage("{}")
	}
	path := "/v1/routines/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + url.PathEscape(routine) + "/resume"
	_, raw, err := f.callRoutines(ctx, http.MethodPost, accessToken, path, "", body)
	return raw, err
}

// CatalogRoutines forwards GET /v1/routines/catalog with the caller's token.
func (f Factory) CatalogRoutines(ctx context.Context, accessToken string) (json.RawMessage, error) {
	if accessToken == "" {
		return nil, ErrForbidden
	}
	_, raw, err := f.callRoutines(ctx, http.MethodGet, accessToken, "/v1/routines/catalog", "", nil)
	return raw, err
}

// RoutineSuggestions forwards GET /v1/routines/suggestions[?repository=owner/name] with the caller's token,
// for repository, or for every repository of theirs when it is empty.
func (f Factory) RoutineSuggestions(ctx context.Context, accessToken, repository string) (json.RawMessage, error) {
	if accessToken == "" {
		return nil, ErrForbidden
	}
	path := "/v1/routines/suggestions"
	if repository != "" {
		if len(repository) > 140 || !validRoutineRepoString(repository) {
			return nil, fmt.Errorf("runrequest: invalid repository %q", repository)
		}
		path += "?repository=" + url.QueryEscape(repository)
	}
	_, raw, err := f.callRoutines(ctx, http.MethodGet, accessToken, path, "", nil)
	return raw, err
}

// DismissRoutineSuggestion forwards POST /v1/routines/{owner}/{name}/{routine}/suggestion/dismiss.
func (f Factory) DismissRoutineSuggestion(ctx context.Context, accessToken, owner, name, routine string) (json.RawMessage, error) {
	if !validRoutineTarget(owner, name, routine) {
		return nil, fmt.Errorf("runrequest: invalid routine target")
	}
	path := "/v1/routines/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + url.PathEscape(routine) + "/suggestion/dismiss"
	_, raw, err := f.callRoutines(ctx, http.MethodPost, accessToken, path, "", json.RawMessage("{}"))
	return raw, err
}

// PreviewRoutine forwards POST /v1/routines/{owner}/{name}/preview with the caller's token.
func (f Factory) PreviewRoutine(ctx context.Context, accessToken, owner, name string, body json.RawMessage) (json.RawMessage, error) {
	if accessToken == "" {
		return nil, ErrForbidden
	}
	if !validRoutineRepo(owner, name) {
		return nil, fmt.Errorf("runrequest: invalid routine repository")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		body = json.RawMessage("{}")
	}
	path := "/v1/routines/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/preview"
	_, raw, err := f.callRoutines(ctx, http.MethodPost, accessToken, path, "", body)
	return raw, err
}

// PutRoutine forwards PUT /v1/routines/{owner}/{name}/{routine} with the caller's token.
func (f Factory) PutRoutine(ctx context.Context, accessToken, owner, name, routine string, body json.RawMessage) (json.RawMessage, error) {
	if accessToken == "" {
		return nil, ErrForbidden
	}
	if !validRoutineTarget(owner, name, routine) {
		return nil, fmt.Errorf("runrequest: invalid routine target")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		body = json.RawMessage("{}")
	}
	path := "/v1/routines/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + url.PathEscape(routine)
	_, raw, err := f.callRoutines(ctx, http.MethodPut, accessToken, path, "", body)
	return raw, err
}

func (f Factory) callRoutines(ctx context.Context, method, accessToken, path, idempotencyKey string, body json.RawMessage) (int, json.RawMessage, error) {
	if accessToken == "" {
		return 0, nil, ErrForbidden
	}
	var reqBody io.Reader = http.NoBody
	if body != nil {
		reqBody = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, f.URL+path, reqBody)
	if err != nil {
		return 0, nil, fmt.Errorf("runrequest: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	hc, err := f.client()
	if err != nil {
		return 0, nil, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("runrequest: factory: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxRoutinesResponse)
	if err != nil {
		return 0, nil, fmt.Errorf("runrequest: factory: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
		trimmed := bytes.TrimSpace(raw)
		if !json.Valid(trimmed) {
			return 0, nil, fmt.Errorf("runrequest: factory routines answer: invalid json")
		}
		return resp.StatusCode, trimmed, nil
	case http.StatusNoContent:
		return http.StatusNoContent, nil, nil
	}
	var refusal struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &refusal)
	reason := "refused"
	if routineCode.MatchString(refusal.Error) {
		reason = refusal.Error
	}
	return 0, nil, ErrRefused{Status: resp.StatusCode, Reason: reason}
}
