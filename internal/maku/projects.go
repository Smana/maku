// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/roomview"
)

// ErrNoProject is a project that does not exist or that the caller may not read.
var ErrNoProject = errors.New("no such project")

// ProjectsFilter is how `maku projects` asks and prints.
type ProjectsFilter struct {
	Closed bool            // the closed projects too
	Format roomview.Format // how the index is written; callers set it
	JSON   bool            // print the broker's rows unchanged
}

// ProjectDetailFilter is how `maku project` prints one project's view.
type ProjectDetailFilter struct {
	Format roomview.Format // how the detail view is written; callers set it
	JSON   bool            // print the broker's project/v1 body unchanged
}

func (c Client) projectsBody(ctx context.Context, closed bool) (body []byte, access string, err error) {
	h, err := c.header(ctx)
	if err != nil {
		return nil, "", err
	}
	q := ""
	if closed {
		q = "closed=1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/api/projects"+withQuery(q), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header = h
	resp, err := c.HC.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("projects: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, "", errors.New("projects: the broker serves no /api/projects: human.projects.enabled is off, or the broker predates projects")
	default:
		return nil, "", c.refused("projects", resp)
	}
	body, err = httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return nil, "", fmt.Errorf("projects: %w", err)
	}
	return body, resp.Header.Get("X-Rooms-Access"), nil
}

// ProjectRows reads GET /api/projects (with closed=1 when closed is true) and returns the decoded
// project rows and the broker's X-Rooms-Access header.
func (c Client) ProjectRows(ctx context.Context, closed bool) ([]projectwire.Row, string, error) {
	body, access, err := c.projectsBody(ctx, closed)
	if err != nil {
		return nil, "", err
	}
	var rows []projectwire.Row
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, "", fmt.Errorf("projects: %w", err)
	}
	return rows, access, nil
}

// Projects prints GET /api/projects: the projects the developer may see, as roomview.Projects
// writes them, or with f.JSON the broker's rows as sent. A broker with the Projects view off
// answers 404, which is said in words.
func (c Client) Projects(ctx context.Context, out io.Writer, f ProjectsFilter) error {
	body, access, err := c.projectsBody(ctx, f.Closed)
	if err != nil {
		return err
	}
	var rows []projectwire.Row
	if err := json.Unmarshal(body, &rows); err != nil { // before --json prints it: a garbled body is an error
		return fmt.Errorf("projects: %w", err)
	}
	if f.JSON {
		_, err = fmt.Fprintln(out, string(body))
	} else {
		err = roomview.Projects(out, rows, roomview.Options{Format: f.Format, Now: time.Now(), Rooms: c.URL})
	}
	if err != nil {
		return err
	}
	c.hint(access)
	return nil
}

// ResolveProjectID resolves a project selector (an 8-character id, owner/name#N, or an umbrella
// issue URL) to its 8-character project id. An 8-character id returns immediately without a
// network call; the other two spellings match against GET /api/projects?closed=1.
func (c Client) ResolveProjectID(ctx context.Context, selector string) (string, error) {
	sel, err := projectwire.ParseSelector(selector)
	if err != nil {
		return "", fmt.Errorf("project: %w", err)
	}
	if sel.ID != "" {
		return sel.ID, nil
	}
	rows, access, err := c.ProjectRows(ctx, true)
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if sel.Matches(r.ID, r.Repository, r.Issue) {
			return r.ID, nil
		}
	}
	c.hint(access)
	return "", fmt.Errorf("project: %w (or you cannot read it)", ErrNoProject)
}

func (c Client) projectBody(ctx context.Context, selector string) (body []byte, access string, err error) {
	id, err := c.ResolveProjectID(ctx, selector)
	if err != nil {
		return nil, "", err
	}
	h, err := c.header(ctx)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/api/projects/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header = h
	resp, err := c.HC.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("project: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		msg, _ := httpx.ReadBody(resp.Body, 1<<10)
		if strings.Contains(string(msg), "no such project") {
			return nil, "", fmt.Errorf("project: %w (or you cannot read it)", ErrNoProject)
		}
		return nil, "", fmt.Errorf("project: %w, or the broker serves no /api/projects (human.projects.enabled)", ErrNoProject)
	case http.StatusServiceUnavailable:
		msg, _ := httpx.ReadBody(resp.Body, 1<<10)
		if strings.Contains(string(msg), "access_unverified") {
			return nil, "", errors.New("project: project access cannot be verified right now")
		}
		return nil, "", errors.New("project: projects unavailable")
	default:
		return nil, "", c.refused("project", resp)
	}
	body, err = httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return nil, "", fmt.Errorf("project: %w", err)
	}
	return body, resp.Header.Get("X-Rooms-Access"), nil
}

// Project reads GET /api/projects/{id} for selector (an 8-character id, owner/name#N, or umbrella
// issue URL) and returns its project/v1 view.
func (c Client) Project(ctx context.Context, selector string) (projectwire.View, error) {
	body, access, err := c.projectBody(ctx, selector)
	if err != nil {
		return projectwire.View{}, err
	}
	var view projectwire.View
	if err := json.Unmarshal(body, &view); err != nil {
		return projectwire.View{}, fmt.Errorf("project: %w", err)
	}
	c.hint(access)
	return view, nil
}

// ProjectDetail prints GET /api/projects/{id} rendered by roomview.ProjectDetail, or with f.JSON
// prints the broker's project/v1 body unchanged.
func (c Client) ProjectDetail(ctx context.Context, out io.Writer, selector string, f ProjectDetailFilter) error {
	body, access, err := c.projectBody(ctx, selector)
	if err != nil {
		return err
	}
	var view projectwire.View
	if err := json.Unmarshal(body, &view); err != nil { // before --json prints it: a garbled body is an error
		return fmt.Errorf("project: %w", err)
	}
	if f.JSON {
		_, err = fmt.Fprintln(out, string(body))
	} else {
		err = roomview.ProjectDetail(out, view, roomview.Options{Format: f.Format, Now: time.Now(), Rooms: c.URL})
	}
	if err != nil {
		return err
	}
	c.hint(access)
	return nil
}

// HandoffLink is POST /api/handoffs/{id}/links: show issues, filed by the developer's gh on the
// handoff's repository, under the handoff's project.
func (c Client) HandoffLink(ctx context.Context, id string, issues []int) (HandoffLinks, error) {
	var out HandoffLinks
	err := c.postHandoff(ctx, "start", "/api/handoffs/"+url.PathEscape(id)+"/links", struct {
		Issues []int `json:"issues"`
	}{issues}, &out)
	return out, err
}
