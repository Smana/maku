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
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/roomview"
)

// ProjectsFilter is how `maku projects` asks and prints.
type ProjectsFilter struct {
	Closed bool            // the closed projects too
	Format roomview.Format // how the index is written; callers set it
	JSON   bool            // print the broker's rows unchanged
}

// Projects prints GET /api/projects: the projects the developer may see, as roomview.Projects
// writes them, or with f.JSON the broker's rows as sent. A broker with the Projects view off
// answers 404, which is said in words.
func (c Client) Projects(ctx context.Context, out io.Writer, f ProjectsFilter) error {
	h, err := c.header(ctx)
	if err != nil {
		return err
	}
	q := ""
	if f.Closed {
		q = "closed=1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/api/projects"+withQuery(q), nil)
	if err != nil {
		return err
	}
	req.Header = h
	resp, err := c.HC.Do(req)
	if err != nil {
		return fmt.Errorf("projects: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return errors.New("projects: the broker serves no /api/projects: human.projects.enabled is off, or the broker predates projects")
	default:
		return c.refused("projects", resp)
	}
	body, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return fmt.Errorf("projects: %w", err)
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
	c.hint(resp.Header.Get("X-Rooms-Access"))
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
