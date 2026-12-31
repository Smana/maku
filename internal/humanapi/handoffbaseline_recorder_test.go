// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/fanout"
)

// The two setups: everything maku setup gives, or the MCP server without the skill.
const (
	setupFull = "full"
	setupMCP  = "mcp"
)

// hiddenExtension replaces skillsExtension in setupMCP request bodies so the broker does not
// advertise skills on legacy initialize.
const hiddenExtension = "io.modelcontextprotocol/hidden"

type hideSkillsKey struct{}

// recorder stands in front of the broker's real /mcp: the agent reads the real instructions, tools
// and skill, while every tools/call is recorded and answered here. No call reaches the broker.
type recorder struct {
	next   http.Handler
	client *http.Client
	mu     sync.Mutex
	runs   map[string]*recording
}

// recording is what one run sent.
type recording struct {
	setup     string
	calls     []baselineCall
	connected bool
	skillRead bool
	first     chan struct{} // closed at the first tools/call
}

// newRecorder serves the real /mcp of a test broker behind a recorder; it returns its base URL.
func newRecorder(t *testing.T) (*recorder, string) {
	t.Helper()
	// Each reading of the clock is 200 ms later, so /mcp's rate limit never refuses an agent
	// (TestMCPConformance does the same).
	start := time.Now()
	var reads atomic.Int64
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Humans = openAuth{}
		s.Now = func() time.Time { return start.Add(time.Duration(reads.Add(1)) * 200 * time.Millisecond) }
	})
	u, err := url.Parse(e.ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{runs: map[string]*recording{}, next: &httputil.ReverseProxy{
		FlushInterval:  -1,
		Rewrite:        func(p *httputil.ProxyRequest) { p.SetURL(u); p.Out.URL.Path = "/mcp" },
		ModifyResponse: stripMCPCapabilities,
	}}
	ts := httptest.NewServer(r)
	r.client = ts.Client()
	t.Cleanup(ts.Close)
	return r, ts.URL
}

// stripMCPCapabilities removes skills and resources capabilities from JSON responses in setupMCP
// (covering both initialize and 2026-07-28 server/discover, independent of chunk boundaries).
func stripMCPCapabilities(res *http.Response) error {
	if hide, _ := res.Request.Context().Value(hideSkillsKey{}).(bool); !hide {
		return nil
	}
	if !strings.Contains(res.Header.Get("Content-Type"), "application/json") {
		return nil
	}
	raw, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		return err
	}
	out := raw
	var doc map[string]any
	if json.Unmarshal(raw, &doc) == nil {
		if result, ok := doc["result"].(map[string]any); ok {
			if caps, ok := result["capabilities"].(map[string]any); ok {
				delete(caps, "resources")
				if ext, ok := caps["extensions"].(map[string]any); ok {
					delete(ext, skillsExtension)
					delete(ext, hiddenExtension)
					if len(ext) == 0 {
						delete(caps, "extensions")
					}
				}
				if b, err := json.Marshal(doc); err == nil {
					out = b
				}
			}
		}
	}
	res.Body = io.NopCloser(bytes.NewReader(out))
	res.ContentLength = int64(len(out))
	res.Header.Set("Content-Length", strconv.Itoa(len(out)))
	return nil
}

// open starts a recording; its endpoint is <base>/run/<id>/mcp.
func (r *recorder) open(id, setup string) *recording {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs[id] = &recording{setup: setup, first: make(chan struct{})}
	return r.runs[id]
}

// snapshot is id's recording so far.
func (r *recorder) snapshot(id string) (calls []baselineCall, connected, skillRead bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.runs[id]
	if v == nil {
		return nil, false, false
	}
	return append([]baselineCall(nil), v.calls...), v.connected, v.skillRead
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	id, ok := strings.CutPrefix(strings.TrimSuffix(req.URL.Path, "/mcp"), "/run/")
	r.mu.Lock()
	run := r.runs[id]
	r.mu.Unlock()
	if !ok || run == nil || !strings.HasSuffix(req.URL.Path, "/mcp") {
		http.NotFound(w, req)
		return
	}
	if req.Method != http.MethodPost {
		r.next.ServeHTTP(w, req)
		return
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, 1<<20))
	if err != nil {
		http.Error(w, "unreadable", http.StatusBadRequest)
		return
	}
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name      string          `json:"name"`
			URI       string          `json:"uri"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      struct {
				ProtocolVersion string `json:"io.modelcontextprotocol/protocolVersion"`
			} `json:"_meta"`
		} `json:"params"`
	}
	_ = json.Unmarshal(body, &m)
	modern := req.Header.Get("MCP-Protocol-Version") == "2026-07-28" || m.Params.Meta.ProtocolVersion == "2026-07-28"
	hidden := run.setup == setupMCP && (strings.HasPrefix(m.Method, "skills/") || strings.HasPrefix(m.Method, "resources/"))
	firstCall := false
	r.mu.Lock()
	switch {
	case m.Method == "tools/list":
		run.connected = true
	case m.Method == "resources/read" && !hidden && strings.HasPrefix(m.Params.URI, "skill://"):
		run.skillRead = true
	case m.Method == "tools/call":
		run.calls = append(run.calls, baselineCall{Tool: m.Params.Name, Args: m.Params.Arguments})
		firstCall = len(run.calls) == 1
	}
	r.mu.Unlock()
	switch {
	case m.Method == "tools/call":
		res := `"result":{"content":[{"type":"text","text":"Recorded. Stop here."}]}`
		if modern {
			res = `"result":{"resultType":"complete","content":[{"type":"text","text":"Recorded. Stop here."}]}`
		}
		answer(w, http.StatusOK, m.ID, res)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if firstCall {
			close(run.first)
		}
		return
	case hidden:
		status := http.StatusOK
		if modern {
			status = http.StatusNotFound
		}
		answer(w, status, m.ID, `"error":{"code":-32601,"message":"method not found"}`)
		return
	}
	if run.setup == setupMCP {
		// The client no longer says it reads skills, and the answer no longer offers them.
		body = bytes.ReplaceAll(body, []byte(skillsExtension), []byte(hiddenExtension))
		req = req.WithContext(context.WithValue(req.Context(), hideSkillsKey{}, true))
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.Header.Del("Accept-Encoding")
	r.next.ServeHTTP(w, req)
}

func answer(w http.ResponseWriter, status int, id json.RawMessage, member string) {
	if len(bytes.TrimSpace(id)) == 0 {
		id = json.RawMessage("null")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":`+string(id)+`,`+member+`}`)
}
