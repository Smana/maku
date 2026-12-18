// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
)

const (
	formSteer        = "steer"
	steerDraftTTL    = 10 * time.Minute
	maxSteerDrafts   = maxLimiterEntries
	steerDescription = "Draft a link to the room page's composer with a steering note filled in. " +
		"Writes nothing: the developer opens the link and presses Steer now in the browser."
)

var steerSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["task","text"],"properties":{"task":{"type":"string","minLength":1,"description":"the room's id, #<issue>, PR #<n>, a bare number or a fragment of its title"},"text":{"type":"string","minLength":1,"maxLength":1024}}}`)

type steerToolArgs struct {
	Task string `json:"task"`
	Text string `json:"text"`
}

type steerDraft struct {
	id        string
	roomID    string
	principal string
	text      string
	createdAt time.Time
	expiresAt time.Time
}

type steerDraftStatus int

const (
	steerDraftNotFound steerDraftStatus = iota
	steerDraftOK
	steerDraftExpired
)

// steerDraftStore holds short-lived MCP steer link drafts in memory, per replica (Steer D5).
// Drafts expire after steerDraftTTL and are readable only by the principal that drafted them.
type steerDraftStore struct {
	mu     sync.Mutex
	drafts map[string]steerDraft
}

func (st *steerDraftStore) put(roomID, principal, text string, now time.Time) (id string, expiresAt time.Time, expired int, ok bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.drafts == nil {
		st.drafts = map[string]steerDraft{}
	}
	for k, d := range st.drafts {
		if !now.Before(d.expiresAt) {
			delete(st.drafts, k)
			expired++
		}
	}
	if len(st.drafts) >= maxSteerDrafts {
		var oldestKey string
		var oldestAt time.Time
		for k, d := range st.drafts {
			if oldestKey == "" || d.createdAt.Before(oldestAt) {
				oldestKey = k
				oldestAt = d.createdAt
			}
		}
		if oldestKey != "" {
			delete(st.drafts, oldestKey)
		}
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, expired, false
	}
	id = hex.EncodeToString(raw[:])
	expiresAt = now.Add(steerDraftTTL)
	st.drafts[id] = steerDraft{
		id:        id,
		roomID:    roomID,
		principal: principal,
		text:      text,
		createdAt: now,
		expiresAt: expiresAt,
	}
	return id, expiresAt, expired, true
}

func (st *steerDraftStore) get(id, roomID, principal string, now time.Time) (steerDraft, steerDraftStatus) {
	st.mu.Lock()
	defer st.mu.Unlock()
	d, ok := st.drafts[id]
	if !ok || d.roomID != roomID || d.principal != principal {
		return steerDraft{}, steerDraftNotFound
	}
	if !now.Before(d.expiresAt) {
		delete(st.drafts, id)
		return steerDraft{}, steerDraftExpired
	}
	return d, steerDraftOK
}

func (st *steerDraftStore) consume(id, roomID, principal string, now time.Time) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	d, ok := st.drafts[id]
	if !ok || d.roomID != roomID || d.principal != principal || !now.Before(d.expiresAt) {
		return false
	}
	delete(st.drafts, id)
	return true
}

func (s *Server) steerToolEntry() mcpTool {
	return mcpTool{
		name:        mcpwire.Steer,
		title:       "Draft a steer link",
		call:        s.steerTool,
		description: steerDescription,
		schema:      steerSchema,
		annotations: &mcpwire.ToolAnnotations{
			ReadOnlyHint:    mcpwire.BoolPtr(false),
			DestructiveHint: mcpwire.BoolPtr(false),
			OpenWorldHint:   mcpwire.BoolPtr(false),
		},
	}
}

func (s *Server) steerRoomURL(roomID, draftID string) string {
	base := strings.TrimSuffix(s.PublicURL, "/") + "/r/" + roomID
	if draftID == "" {
		return base
	}
	return base + "?steer=" + draftID
}

func (s *Server) countSteerLink(ctx context.Context, outcome string) {
	if s.Metrics != nil {
		s.Metrics.SteerLink(ctx, outcome)
	}
}

func (s *Server) createSteerDraft(ctx context.Context, roomID string, p authn.Principal, text string) (string, time.Time, error) {
	id, expiresAt, expired, ok := s.steerDrafts.put(roomID, p.ID, text, s.now())
	for range expired {
		s.countSteerLink(ctx, "expired")
	}
	if !ok {
		return "", time.Time{}, errors.New("humanapi: steer draft id unavailable")
	}
	s.countSteerLink(ctx, "drafted")
	return id, expiresAt, nil
}

// steerTool serves the MCP steer tool (Steer D5, P18): it writes nothing to the room and never
// steers directly. It stores a short-lived draft readable only by the caller's principal and
// returns the room page's composer URL (?steer=<draft>), using URL-mode elicitation when declared.
func (s *Server) steerTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a steerToolArgs
	if mcpwire.DecodeArgs(args, &a) != nil {
		return nil, toolError("invalid_arguments: task is a task id, and text is non-empty, at most 1024 bytes")
	}
	if strings.TrimSpace(a.Text) == "" || len(a.Text) > intent.MaxSteerText {
		return nil, toolError("invalid_arguments: text must be non-empty and at most 1024 bytes")
	}
	id, err := s.resolveTaskRef(ctx, p, a.Task)
	if err != nil {
		return nil, err
	}
	if !envelope.ValidID(id) {
		return nil, toolError("invalid_arguments: task is a task id, and text is non-empty, at most 1024 bytes")
	}
	if _, _, _, err := s.readRoom(ctx, id, p); err != nil {
		return nil, err
	}
	c := mcpClientFrom(ctx)
	if c.stateless && c.urls {
		if ans, answered := c.form(formSteer); answered {
			link := s.steerRoomURL(id, c.state)
			action := formAction(ans.Action)
			lines := []string{"No steer was sent. Open the room page to steer when ready."}
			if action == "accept" {
				lines = []string{"Opened the room page with your steer draft. Press Steer now in the browser to send it."}
			}
			block := roomview.Block(roomview.BlockIn{
				State:   roomview.BlockUnchanged,
				Outcome: "steer_link",
				Lines:   lines,
				PageURL: link,
			})
			return blockResult{
				state: roomview.BlockUnchanged,
				block: block,
				data: map[string]any{
					"state":  string(roomview.BlockUnchanged),
					"task":   id,
					"draft":  c.state,
					"url":    link,
					"action": action,
				},
			}, nil
		}
		draftID, _, err := s.createSteerDraft(ctx, id, p, a.Text)
		if err != nil {
			return nil, err
		}
		link := s.steerRoomURL(id, draftID)
		msg := "Open the room page to review your steer draft and press Steer now. " +
			"Steering makes you a prompter of this run, so you will not be able to approve its push."
		return inputRequired{
			requests: map[string]any{formSteer: urlRequest(msg, link)},
			state:    draftID,
		}, nil
	}
	draftID, expiresAt, err := s.createSteerDraft(ctx, id, p, a.Text)
	if err != nil {
		return nil, err
	}
	link := s.steerRoomURL(id, draftID)
	block := roomview.Block(roomview.BlockIn{
		State:   roomview.BlockUnchanged,
		Outcome: "steer_drafted",
		Lines: []string{
			"Open the room page to review and press Steer now (expires in 10 minutes).",
			"Steering makes you a prompter of this run, so you will not be able to approve its push.",
		},
		PageURL: link,
	})
	return blockResult{
		state: roomview.BlockUnchanged,
		block: block,
		data: map[string]any{
			"state":     string(roomview.BlockUnchanged),
			"task":      id,
			"draft":     draftID,
			"url":       link,
			"expiresAt": expiresAt.UTC().Format(time.RFC3339),
		},
	}, nil
}

// steerDraftGet serves GET /api/rooms/{id}/steer-drafts/{draft}: returns the draft text only to
// the principal that created it, for the same room, before steerDraftTTL expires.
func (s *Server) steerDraftGet(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	roomID := r.PathValue("id")
	draftID := r.PathValue("draft")
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	if _, _, _, err := s.readRoom(ctx, roomID, p); err != nil {
		http.Error(w, err.Error(), roomStatus(err))
		return
	}
	d, status := s.steerDrafts.get(draftID, roomID, p.ID, s.now())
	switch status {
	case steerDraftNotFound:
		http.Error(w, "not_found", http.StatusNotFound)
	case steerDraftExpired:
		s.countSteerLink(ctx, "expired")
		http.Error(w, "expired", http.StatusGone)
	case steerDraftOK:
		s.countSteerLink(ctx, "opened")
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{
			"draft":     d.id,
			"room":      d.roomID,
			"text":      d.text,
			"expiresAt": d.expiresAt.UTC().Format(time.RFC3339),
		})
	}
}

// steerDraftSent serves DELETE /api/rooms/{id}/steer-drafts/{draft}: marks a steer draft sent
// once the web composer's steer_now act is acknowledged. Refused to MCP clients.
func (s *Server) steerDraftSent(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	if s.isMCPClient(p) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.steerDrafts.consume(r.PathValue("draft"), r.PathValue("id"), p.ID, s.now()) {
		s.countSteerLink(r.Context(), "sent")
	}
	w.WriteHeader(http.StatusNoContent)
}
