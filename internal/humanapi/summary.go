// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"net/http"
	"strconv"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/coordinationview"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

// roomSummary is GET /api/rooms/{id}/summary?after=N: the summary/v1 fold of the room's log. It
// is a room read like the WebSocket, so it takes the same D7 gate and Read check before it
// touches the log, and an unreadable room is as missing as one that does not exist.
func (s *Server) roomSummary(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	var after int64
	if v := r.URL.Query().Get("after"); v != "" {
		var err error
		if after, err = strconv.ParseInt(v, 10, 64); err != nil || after < 0 {
			http.Error(w, "after is a sequence number", http.StatusBadRequest)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	view, err := s.summaryOf(ctx, r.PathValue("id"), p, after)
	if err != nil {
		http.Error(w, err.Error(), roomStatus(err))
		return
	}
	writeJSON(w, view)
}

// summaryOf is the room's summary/v1 as p sees it, notes after after: readRoom's refusals, or
// errLogUnreadable. The fold comes from foldOf, which the brief reads the room's facts through too, so the
// two cannot disagree about what a room's task waits on.
func (s *Server) summaryOf(ctx context.Context, id string, p authn.Principal, after int64) (summary.Summary, error) {
	room, row, sub, err := s.readRoom(ctx, id, p)
	if err != nil {
		return summary.Summary{}, err
	}
	if stub, ok := s.chatStubOf(p, room); ok {
		return summary.Summary{}, restrictedRoom{stub}
	}
	fold, err := s.foldOf(ctx, room, row)
	if err != nil {
		return summary.Summary{}, err
	}
	// The standing only the server can resolve is resolved once, here, and handed to View (CD26, B1): the
	// rows' resolver is this one too, so room_summary and the row list cannot disagree about a merge, a
	// review or an answer. A caller with no GitHub link gets the zero standing, and keeps what the policy
	// grants.
	view := summary.View(fold, id, s.PublicURL+"/r/"+id, sub, s.standing(ctx, room, p), after, s.now())
	if view.Status.Repository == "" {
		view.Status.Repository = room.Spec.Repository
	}
	if ref, ok := s.projectRefFor(ctx, id, p); ok {
		view.Status.Project = &ref
	}
	if fold.Sealed == "" { // a sealed room takes no next run
		if q, err := s.Log.Queue(ctx, id); err != nil {
			s.log().Warn("summary: queue unreadable", "room", id, "err", err)
		} else if len(q) > 0 {
			view.Queued.Untrusted = true
			for _, n := range q {
				view.Queued.Items = append(view.Queued.Items, summary.QueuedNote{Ref: n.Ref, Author: n.Author, Text: n.Text})
			}
		}
	}
	s.warnNoRepository(view, fold.Facts, id, sub)
	// The fold's task phase is fresher than the Room's projection; a sealed log is a closed room.
	task, phase := "", room.Status.Phase
	if fold.Facts != nil {
		task = fold.Facts.Phase
	}
	if fold.Sealed != "" {
		phase = "Closed"
	}
	view.Status.State = summary.Coarse(task, phase, s.nextRun(id))
	if fold.Sealed == "" { // nothing in a sealed room can be decided
		web := sub
		web.WebUI = true // deciding happens in the web UI, as needsYou judges it
		view.Status.Approvals = fold.CountApprovals(web, room.Spec.Approvals.FourEyes, s.now())
		if roomCaps := s.pendingCapabilityNeeds(ctx, p)[id]; len(roomCaps) > 0 {
			view.NeedsYou = summary.Ordered(append(view.NeedsYou, roomCaps...))
		}
	}
	if v, ok := s.coordinationFor(ctx, id, p); ok {
		coordinationview.Attach(&view, v)
		if fold.Sealed == "" { // the parent's own items, by the one derivation and the one order (CD21)
			in := summary.NeedsIn{Room: id, URL: s.PublicURL + "/r/" + id, FactsRead: true, Now: s.now(),
				GitHub: s.standing(ctx, room, p), Caller: summary.Caller{WebUI: true},
				Coordination: coordinationview.NeedsOf(v), CoordinationStanding: s.childStanding(ctx, v, p)}
			view.NeedsYou = summary.Ordered(append(view.NeedsYou, summary.Items(in)...))
		}
	}
	return view, nil
}

// foldOf is the room's summary fold, going on from the cached one of this Room, id and UID (audit S-9):
// the log is append-only, so only the events past the cached seq are read, and none when the row's last seq
// is not past it.
func (s *Server) foldOf(ctx context.Context, room *v1alpha1.Room, row store.RoomState) (summary.State, error) {
	id, uid := room.Name, string(room.UID)
	fold, _ := s.folds.get(id, uid)
	if fold.LastSeq >= row.LastSeq {
		return fold, nil
	}
	// Each page is folded, then dropped: the read holds one page, whatever the log's length.
	for last := fold.LastSeq; ; {
		page, err := s.Log.Range(ctx, id, last, pageSize)
		if err != nil {
			s.log().Warn("summary: log unreadable", "room", id, "err", err)
			return summary.State{}, errLogUnreadable
		}
		fold.Add(page)
		if len(page) < pageSize {
			break
		}
		last = page[len(page)-1].Seq
	}
	s.folds.put(id, uid, fold)
	return fold, nil
}

// warnNoRepository logs what the pure fold no longer does: the task facts name no repository, so
// the stop action is withheld (when the viewer may close the task) or the merge need falls back
// to the bypass-only text.
func (s *Server) warnNoRepository(v summary.Summary, f *envelope.TaskFacts, room string, sub policy.Subject) {
	if summary.Repo(f) != "" {
		return
	}
	merge := false
	for _, n := range v.NeedsYou {
		merge = merge || n.Kind == "merge"
	}
	if (f != nil && f.Issue != nil && policy.Allowed(sub, policy.Close)) || merge {
		s.log().Warn("summary: task facts name no repository", "room", room)
	}
}
