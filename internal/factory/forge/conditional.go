// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// The bounds of what one connection keeps. A larger answer is read whole each time; past keptTotal
// everything kept is dropped, and the next reads are whole ones.
const (
	keptAnswer = 1 << 20
	keptTotal  = 4 << 20
)

// conditional makes a repeated REST read free. It keeps an answer with the tag GitHub gave it, sends the
// tag with the next read, and gives the kept answer when GitHub says 304 Not Modified, which does not
// count against the App's hourly allowance.
type conditional struct {
	base http.RoundTripper
	host string // the API's

	mu    sync.Mutex
	kept  map[string]keptRead // by media type and URL
	total int                 // bytes of kept's bodies
}

type keptRead struct {
	tag, mime string
	body      []byte
}

// RoundTrip implements http.RoundTripper.
func (c *conditional) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || !strings.EqualFold(req.URL.Host, c.host) {
		return c.base.RoundTrip(req)
	}
	key := req.Header.Get("Accept") + " " + req.URL.String()
	last, had := c.take(key)
	if had {
		req = req.Clone(req.Context())
		req.Header.Set("If-None-Match", last.tag)
	}
	resp, err := c.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if had && resp.StatusCode == http.StatusNotModified {
		_ = resp.Body.Close()
		c.keep(key, last)
		resp.StatusCode, resp.Status = http.StatusOK, "200 OK"
		resp.Header.Set("Content-Type", last.mime)
		resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(last.body)), int64(len(last.body))
		return resp, nil
	}
	tag := resp.Header.Get("ETag")
	if resp.StatusCode != http.StatusOK || tag == "" || resp.ContentLength > keptAnswer {
		return resp, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, keptAnswer+1))
	if err != nil {
		_ = resp.Body.Close()
		return nil, err
	}
	if len(body) <= keptAnswer && whole(req, resp, body) {
		c.keep(key, keptRead{tag: tag, mime: resp.Header.Get("Content-Type"), body: body})
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(body), resp.Body), resp.Body}
	return resp, nil
}

// take gives what is kept for key and forgets it: a read that fails leaves nothing behind.
func (c *conditional) take(key string) (keptRead, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.kept[key]
	if ok {
		delete(c.kept, key)
		c.total -= len(r.body)
	}
	return r, ok
}

func (c *conditional) keep(key string, r keptRead) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.kept[key]; ok { // another reader of the same URL was faster
		c.total -= len(old.body)
	}
	if c.kept == nil || c.total+len(r.body) > keptTotal {
		c.kept, c.total = map[string]keptRead{}, 0
	}
	c.kept[key] = r
	c.total += len(r.body)
}

// whole is whether body is all of the list that req names. GitHub's tag covers the body alone, and its 304
// leaves the Link header out: when a full page gets a next one, or a list a new last page, the tag stays
// and nothing says so. Such a page is never kept.
func whole(req *http.Request, resp *http.Response, body []byte) bool {
	if resp.Header.Get("Link") != "" {
		return false
	}
	page := 30 // GitHub's own, when the URL names none
	if n, err := strconv.Atoi(req.URL.Query().Get("per_page")); err == nil && n > 0 {
		page = n
	}
	var items []json.RawMessage
	if json.Unmarshal(body, &items) == nil {
		return len(items) < page
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(body, &obj) != nil {
		return true // no list
	}
	// Object-wrapped paginated REST endpoints (such as CommitChecks' check_runs, workflow_runs,
	// and artifacts) return {"total_count": N, "<items>": [...]}. Treat a full page as not whole
	// so it is never cached with an ETag.
	if raw, ok := obj["total_count"]; ok {
		var total int
		if json.Unmarshal(raw, &total) == nil && total >= page {
			return false
		}
	}
	for _, raw := range obj {
		var slice []json.RawMessage
		if json.Unmarshal(raw, &slice) == nil && len(slice) >= page {
			return false
		}
	}
	return true
}
