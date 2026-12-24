// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/summary"
)

// CapabilityClient forwards verified human web capability actions and pending-review queries
// to the factory over TLS. runrequest.Factory satisfies it.
type CapabilityClient interface {
	Capability(ctx context.Context, accessToken, task string, a capwire.Action) (capwire.View, error)
	PendingCapabilities(ctx context.Context, accessToken string) ([]capwire.PendingReview, error)
}

const (
	maxRoomCapabilityBody   = 32 << 10
	pendingCapabilityWait   = 3 * time.Second
	capabilityNeedActionLbl = "Review in room"
)

// roomCapabilityRoute is POST /api/rooms/{id}/capabilities: the broker's same-origin human-web
// entry point for isolated cloud capability actions. CLI, MCP, and sponsored callers are refused
// before any request is forwarded to the factory, and the task/room identifier is resolved from
// the authenticated Room object rather than from client input.
func (s *Server) roomCapabilityRoute(w http.ResponseWriter, r *http.Request) {
	if s.Capabilities == nil {
		http.NotFound(w, r)
		return
	}
	p, ok := s.principal(w, r)
	if !ok {
		return
	}
	if p.Kind != envelope.ActorHuman || p.Sponsored || s.WebClient == nil || p.ClientID == "" || p.ClientID != s.WebClient() {
		refuseJSON(w, http.StatusForbidden, "web_only")
		return
	}
	if want, o := origin(s.PublicURL), r.Header.Get("Origin"); want == "" || o == "" || origin(o) != want {
		refuseJSON(w, http.StatusForbidden, "cross_origin")
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		refuseJSON(w, http.StatusUnsupportedMediaType, "unsupported_media_type")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	id := r.PathValue("id")
	room, _, _, err := s.readRoom(ctx, id, p)
	if err != nil {
		http.Error(w, err.Error(), roomStatus(err))
		return
	}
	if _, restricted := s.chatStubOf(p, room); restricted {
		refuseJSON(w, http.StatusForbidden, "web_only")
		return
	}

	var in capwire.Action
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRoomCapabilityBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		refuseJSON(w, http.StatusBadRequest, "bad_json")
		return
	}
	// Always bind room to the server-resolved room ID.
	in.Room = room.Name

	callCtx := ctx
	if in.Kind == capwire.ActionRequest || in.Kind == capwire.ActionApprove {
		const capabilityExecTimeout = 6 * time.Minute
		var execCancel context.CancelFunc
		callCtx, execCancel = context.WithTimeout(r.Context(), capabilityExecTimeout)
		defer execCancel()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(capabilityExecTimeout))
	}

	out, err := s.Capabilities.Capability(callCtx, p.AccessToken, room.Name, in)
	if err != nil {
		var apiErr *runrequest.CapabilityAPIError
		if errors.As(err, &apiErr) {
			reason := apiErr.Reason
			if reason == "" {
				reason = "capability_refused"
			}
			refuseJSON(w, apiErr.Status, reason)
			return
		}
		if errors.Is(err, runrequest.ErrForbidden) {
			refuseJSON(w, http.StatusForbidden, "not_permitted")
			return
		}
		s.log().Warn("capability action failed", "room", room.Name, "err", err)
		refuseJSON(w, http.StatusBadGateway, "capabilities_unavailable")
		return
	}
	writeJSON(w, out)
}

// pendingCapabilityNeeds fetches pending capability reviews eligible for caller p from the
// factory, keyed by room ID. Errors degrade gracefully to an empty map so a capability outage
// never breaks normal Needs you or room summary reads.
func (s *Server) pendingCapabilityNeeds(ctx context.Context, p authn.Principal) map[string][]summary.Need {
	if s.Capabilities == nil || p.Kind != envelope.ActorHuman || p.Sponsored || p.AccessToken == "" {
		return nil
	}
	pctx, cancel := context.WithTimeout(ctx, pendingCapabilityWait)
	defer cancel()
	reviews, err := s.Capabilities.PendingCapabilities(pctx, p.AccessToken)
	if err != nil {
		s.log().Debug("pending capabilities unavailable", "err", err)
		return nil
	}
	if len(reviews) == 0 {
		return nil
	}
	base := strings.TrimRight(s.PublicURL, "/")
	byRoom := make(map[string][]summary.Need, len(reviews))
	for _, pr := range reviews {
		if pr.Room == "" || pr.GrantID == "" {
			continue
		}
		u := base + "/r/" + pr.Room + "#capability-" + pr.GrantID
		byRoom[pr.Room] = append(byRoom[pr.Room], summary.Need{
			Kind:     summary.NeedCapabilityApproval,
			Type:     summary.TypeBlocked,
			ID:       pr.GrantID,
			Room:     pr.Room,
			What:     pr.What,
			Why:      pr.Why,
			Deadline: pr.ExpiresAt,
			At:       pr.CreatedAt,
			URL:      u,
			Action: summary.NeedAction{
				Kind:  "decide",
				Label: capabilityNeedActionLbl,
				URL:   u,
			},
			Source: summary.NeedSource{Kind: "approval", Reason: "capability_approval"},
		})
	}
	return byRoom
}
