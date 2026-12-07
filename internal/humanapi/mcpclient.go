// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/authn"
)

const (
	mcpStateless           = "2026-07-28"
	metaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	metaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	extTasks               = "io.modelcontextprotocol/tasks"
)

type mcpClient struct {
	stateless bool
	tasks     bool
	forms     bool
	urls      bool
	responses map[string]json.RawMessage
	state     string
}

func readMCPClient(params json.RawMessage) mcpClient {
	var p struct {
		Meta           map[string]json.RawMessage `json:"_meta"`
		InputResponses map[string]json.RawMessage `json:"inputResponses"`
		RequestState   string                     `json:"requestState"`
	}
	if json.Unmarshal(params, &p) != nil {
		return mcpClient{}
	}
	var version string
	if json.Unmarshal(p.Meta[metaProtocolVersion], &version) != nil || version != mcpStateless {
		return mcpClient{}
	}
	c := mcpClient{stateless: true, responses: p.InputResponses, state: p.RequestState}
	var caps struct {
		Elicitation json.RawMessage            `json:"elicitation"`
		Extensions  map[string]json.RawMessage `json:"extensions"`
	}
	_ = json.Unmarshal(p.Meta[metaClientCapabilities], &caps)
	_, c.tasks = caps.Extensions[extTasks]
	c.forms, c.urls = readElicitationModes(caps.Elicitation)
	return c
}

func readElicitationModes(raw json.RawMessage) (forms, urls bool) {
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return false, false
	}
	var modes map[string]json.RawMessage
	if json.Unmarshal(raw, &modes) != nil {
		return false, false
	}
	_, forms = modes["form"]
	_, urls = modes["url"]
	return forms || !urls, urls
}

type mcpClientKey struct{}

func withMCPClient(ctx context.Context, c mcpClient) context.Context {
	return context.WithValue(ctx, mcpClientKey{}, c)
}

func mcpClientFrom(ctx context.Context) mcpClient {
	c, _ := ctx.Value(mcpClientKey{}).(mcpClient)
	return c
}

type inputRequired struct {
	requests map[string]any
	state    string
}

type taskHandle map[string]any

func formRequest(message string, required []string, props map[string]any) map[string]any {
	return map[string]any{"method": "elicitation/create", "params": map[string]any{"mode": "form", "message": message,
		"requestedSchema": map[string]any{"type": "object", "required": required, "properties": props}}}
}

func urlRequest(message, link string) map[string]any {
	return map[string]any{"method": "elicitation/create", "params": map[string]any{"mode": "url", "message": message, "url": link}}
}

type formAnswer struct {
	Action  string                     `json:"action"`
	Content map[string]json.RawMessage `json:"content"`
}

func (c mcpClient) form(key string) (formAnswer, bool) {
	raw, ok := c.responses[key]
	var a formAnswer
	if !ok || json.Unmarshal(raw, &a) != nil {
		return formAnswer{}, false
	}
	return a, true
}

func formAction(a string) string {
	switch a {
	case "accept", "decline", "cancel":
		return a
	}
	return "invalid"
}

func formBool(raw json.RawMessage) (v, ok bool) {
	var b bool
	if len(raw) > 0 && string(raw) != "null" && json.Unmarshal(raw, &b) == nil {
		return b, true
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		switch strings.ToLower(strings.TrimSpace(str)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func formString(raw json.RawMessage) string {
	var str string
	if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, &str) != nil {
		return ""
	}
	return strings.TrimSpace(str)
}

const (
	formAbandonAfter = 60 * time.Second
	formForget       = 10 * time.Minute
)

type formLedger struct {
	mu     sync.Mutex
	issued map[string]formEntry
}

type formEntry struct {
	at        time.Time
	abandoned bool
}

func formKey(p authn.Principal, tool, id string) string { return p.ID + "\x00" + tool + "\x00" + id }

func (s *Server) offerForm(c mcpClient, key string) (show, abandoned bool) {
	if !c.stateless || !c.forms {
		return false, false
	}
	return s.forms.offer(key, s.now())
}

func (s *Server) settleForm(key string) {
	s.forms.mu.Lock()
	delete(s.forms.issued, key)
	s.forms.mu.Unlock()
}

func (l *formLedger) offer(key string, now time.Time) (show, abandoned bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.issued == nil {
		l.issued = map[string]formEntry{}
	}
	e, ok := l.issued[key]
	if ok && now.Sub(e.at) >= formForget {
		ok = false
	}
	switch {
	case !ok:
		if len(l.issued) >= maxLimiterEntries {
			for k, v := range l.issued {
				if now.Sub(v.at) >= formForget {
					delete(l.issued, k)
				}
			}
		}
		if len(l.issued) >= maxLimiterEntries {
			return false, false
		}
		l.issued[key] = formEntry{at: now}
		return true, false
	case e.abandoned:
		return false, false
	case now.Sub(e.at) >= formAbandonAfter:
		e.abandoned = true
		l.issued[key] = e
		return false, true
	}
	return true, false
}
