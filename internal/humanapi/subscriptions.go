// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/projectview"
	"github.com/Smana/maku/internal/store"
)

// SubscriptionStore persists per-principal follow and mute choices on rooms and projects.
// *store.Store implements it.
type SubscriptionStore interface {
	UpsertSubscription(ctx context.Context, sub store.Subscription) (store.Subscription, error)
	DeleteSubscription(ctx context.Context, principal, targetKind, targetID string) (bool, error)
	SubscriptionsFor(ctx context.Context, principal string) ([]store.Subscription, error)
}

var errSubscriptionsUnavailable = errors.New("subscriptions unavailable")

type subscriptionResponse struct {
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	Mode      string    `json:"mode"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// subscriptionSet indexes one principal's room and project subscriptions for one request.
type subscriptionSet struct {
	roomMode    map[string]string
	projectMode map[string]string
}

func (s subscriptionSet) hasFollowedProjects() bool {
	for _, mode := range s.projectMode {
		if mode == store.SubFollow {
			return true
		}
	}
	return false
}

func (s subscriptionSet) followsProject(projectID string) bool {
	return s.projectMode[projectID] == store.SubFollow
}

// followsRoom reports whether the principal follows roomID: an explicit room follow wins, an
// explicit room mute overrides a followed project, and otherwise membership in a followed project
// follows the room.
func (s subscriptionSet) followsRoom(roomID string, inFollowedProject bool) bool {
	switch s.roomMode[roomID] {
	case store.SubFollow:
		return true
	case store.SubMute:
		return false
	}
	return inFollowedProject
}

// loadSubscriptions reads p's subscriptions once for a request. Sponsored principals and installs
// without a SubscriptionStore have none.
func (s *Server) loadSubscriptions(ctx context.Context, p authn.Principal) (subscriptionSet, error) {
	if s.Subscriptions == nil || p.Sponsored || p.Kind != envelope.ActorHuman {
		return subscriptionSet{}, nil
	}
	rows, err := s.Subscriptions.SubscriptionsFor(ctx, p.ID)
	if err != nil {
		s.log().WarnContext(ctx, "subscriptions unreadable", errAttr(err))
		return subscriptionSet{}, errSubscriptionsUnavailable
	}
	set := subscriptionSet{
		roomMode:    make(map[string]string),
		projectMode: make(map[string]string),
	}
	for _, r := range rows {
		switch r.TargetKind {
		case store.TargetRoom:
			set.roomMode[r.TargetID] = r.Mode
		case store.TargetProject:
			set.projectMode[r.TargetID] = r.Mode
		}
	}
	return set, nil
}

// followedProjectRooms returns the rooms belonging to visible projects that p explicitly follows.
// Only projects the caller can read (umbrella and member repositories) contribute rooms.
func (s *Server) followedProjectRooms(ctx context.Context, p authn.Principal, subs subscriptionSet, known map[string]bool) map[string]bool {
	if s.Projects == nil || !subs.hasFollowedProjects() {
		return nil
	}
	all, err := s.projects(ctx)
	if err != nil {
		return nil
	}
	var followed []factoryv1.Project
	for i := range all {
		if subs.followsProject(all[i].Name) {
			followed = append(followed, all[i])
		}
	}
	if len(followed) == 0 {
		return nil
	}
	viewer, _, _ := s.projectViewer(ctx, p, projectRepos(followed), known)
	refs := projectview.RefFor(followed, viewer)
	out := make(map[string]bool, len(refs))
	for roomID := range refs {
		out[roomID] = true
	}
	return out
}

// putSubscription serves PUT /api/subscriptions/{kind}/{id}: sets the caller's follow or mute
// preference on a room or project after verifying they may read it.
func (s *Server) putSubscription(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	if p.Sponsored || p.Kind != envelope.ActorHuman || !memberPrincipal.MatchString(p.ID) {
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}
	kind, id := r.PathValue("kind"), r.PathValue("id")
	if !validSubscriptionTarget(kind, id) {
		http.Error(w, "kind must be room or project and id must be a valid id", http.StatusBadRequest)
		return
	}
	var in struct {
		Mode string `json:"mode"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		http.Error(w, "mode must be follow or mute", http.StatusBadRequest)
		return
	}
	var extra struct{}
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		http.Error(w, "mode must be follow or mute", http.StatusBadRequest)
		return
	}
	if in.Mode != store.SubFollow && in.Mode != store.SubMute {
		http.Error(w, "mode must be follow or mute", http.StatusBadRequest)
		return
	}
	if s.Subscriptions == nil {
		http.Error(w, errSubscriptionsUnavailable.Error(), http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	if status, msg := s.verifySubscriptionTarget(ctx, p, kind, id); status != 0 {
		http.Error(w, msg, status)
		return
	}
	sub, err := s.Subscriptions.UpsertSubscription(ctx, store.Subscription{
		Principal:  p.ID,
		TargetKind: kind,
		TargetID:   id,
		Mode:       in.Mode,
	})
	if err != nil {
		s.log().WarnContext(ctx, "subscription upsert failed", "kind", kind, errAttr(err))
		http.Error(w, errSubscriptionsUnavailable.Error(), http.StatusServiceUnavailable)
		return
	}
	if s.Metrics != nil {
		s.Metrics.Subscription(ctx, kind, in.Mode)
	}
	writeJSON(w, subscriptionResponse{
		Kind:      sub.TargetKind,
		ID:        sub.TargetID,
		Mode:      sub.Mode,
		UpdatedAt: sub.UpdatedAt,
	})
}

// deleteSubscription serves DELETE /api/subscriptions/{kind}/{id}: removes the caller's explicit
// subscription on a room or project after verifying they may read it.
func (s *Server) deleteSubscription(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	if p.Sponsored || p.Kind != envelope.ActorHuman || !memberPrincipal.MatchString(p.ID) {
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}
	kind, id := r.PathValue("kind"), r.PathValue("id")
	if !validSubscriptionTarget(kind, id) {
		http.Error(w, "kind must be room or project and id must be a valid id", http.StatusBadRequest)
		return
	}
	if s.Subscriptions == nil {
		http.Error(w, errSubscriptionsUnavailable.Error(), http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	if status, msg := s.verifySubscriptionTarget(ctx, p, kind, id); status != 0 {
		http.Error(w, msg, status)
		return
	}
	if _, err := s.Subscriptions.DeleteSubscription(ctx, p.ID, kind, id); err != nil {
		s.log().WarnContext(ctx, "subscription delete failed", "kind", kind, errAttr(err))
		http.Error(w, errSubscriptionsUnavailable.Error(), http.StatusServiceUnavailable)
		return
	}
	if s.Metrics != nil {
		s.Metrics.Subscription(ctx, kind, "delete")
	}
	w.WriteHeader(http.StatusNoContent)
}

func validSubscriptionTarget(kind, id string) bool {
	return (kind == store.TargetRoom || kind == store.TargetProject) && envelope.ValidID(id)
}

// verifySubscriptionTarget checks that p may read (kind, id), returning (0, "") on success or an
// HTTP status and message that never distinguishes a missing target from an unreadable one.
func (s *Server) verifySubscriptionTarget(ctx context.Context, p authn.Principal, kind, id string) (int, string) {
	switch kind {
	case store.TargetRoom:
		if _, _, _, err := s.readRoom(ctx, id, p); err != nil {
			return roomStatus(err), err.Error()
		}
		return 0, ""
	case store.TargetProject:
		if s.Projects == nil {
			return http.StatusNotFound, errNoSuchProject.Error()
		}
		project, err := s.Projects.Get(ctx, id)
		switch {
		case errors.Is(err, projectview.ErrNoProject):
			return http.StatusNotFound, errNoSuchProject.Error()
		case err != nil:
			s.log().WarnContext(ctx, "project unreadable", "project", id, errAttr(err))
			return http.StatusServiceUnavailable, errProjectsUnavailable.Error()
		}
		viewer, _, unverified := s.projectViewer(ctx, p, []string{project.Spec.Repository}, nil)
		if _, ok := projectview.Filter(project, viewer, nil); ok {
			return 0, ""
		}
		if unverified[project.Spec.Repository] {
			return http.StatusServiceUnavailable, errAccessUnverified.Error()
		}
		return http.StatusNotFound, errNoSuchProject.Error()
	default:
		return http.StatusBadRequest, "kind must be room or project"
	}
}

// roomAuthorFor returns the clean GitHub login of who started a room: Task.LabelledBy, falling
// back to Task.IssueAuthor, then the room owner's cached linked login for ad-hoc rooms (zero I/O).
func (s *Server) roomAuthorFor(room *v1alpha1.Room) string {
	if room == nil {
		return ""
	}
	if a := roomAuthor(room.Status.Task); a != "" {
		return a
	}
	if s.Identity == nil || !strings.HasPrefix(room.Spec.Owner, "human:") {
		return ""
	}
	sub := strings.TrimPrefix(room.Spec.Owner, "human:")
	if login, ok := s.Identity.CachedLogin(sub); ok && envelope.ValidLogin(login) {
		return login
	}
	return ""
}

// roomFollowing reports whether p follows roomID (directly or through a followed project) and
// whether that follow is inherited from a followed project (no explicit room subscription row).
// Store errors degrade to (false, false) so a room WebSocket snapshot stays open.
func (s *Server) roomFollowing(ctx context.Context, roomID string, p authn.Principal) (following, inherited bool) {
	subs, err := s.loadSubscriptions(ctx, p)
	if err != nil {
		return false, false
	}
	if mode, ok := subs.roomMode[roomID]; ok {
		return mode == store.SubFollow, false
	}
	if !subs.hasFollowedProjects() {
		return false, false
	}
	if s.followedProjectRooms(ctx, p, subs, nil)[roomID] {
		return true, true
	}
	return false, false
}

// roomAuthor returns the clean GitHub login of who started a room's task (LabelledBy, falling back
// to IssueAuthor). Any value that does not match envelope.ValidLogin is omitted so hostile input
// stays inert.
func roomAuthor(t *v1alpha1.TaskStatus) string {
	if t == nil {
		return ""
	}
	if a := strings.TrimSpace(t.LabelledBy); envelope.ValidLogin(a) {
		return a
	}
	if a := strings.TrimSpace(t.IssueAuthor); envelope.ValidLogin(a) {
		return a
	}
	return ""
}

// issueFactAuthor is roomAuthor for a sealed room's IssueFact.
func issueFactAuthor(f *envelope.IssueFact) string {
	if f == nil {
		return ""
	}
	if a := strings.TrimSpace(f.LabelledBy); envelope.ValidLogin(a) {
		return a
	}
	if a := strings.TrimSpace(f.Author); envelope.ValidLogin(a) {
		return a
	}
	return ""
}
