// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/rulebook"
)

const (
	// AdviceFixesRoute is the factory route for anonymous stage-2 recurring-pain repository fixes (R11).
	AdviceFixesRoute = "POST /v1/advice/fixes"
	maxAdviceFixBody = 16 << 10
	maxFixRoomIDs    = 20
	maxReplaceFirst  = 20
)

// RulePriorityService is an optional extension of RuleService supporting R12 replacement priority
// for rules flagged as not helping; *rulebook.Service implements it.
type RulePriorityService interface {
	ProposeWith(ctx context.Context, repository string, rule rulebook.Rule, opts rulebook.ProposeOptions) (rulebook.Result, error)
}

var _ RulePriorityService = (*rulebook.Service)(nil)

type adviceFixResponse struct {
	URL    string `json:"url"`
	Kind   string `json:"kind"`
	Number int    `json:"number,omitempty"`
	Status string `json:"status,omitempty"`
}

// sendAdviceFix handles POST /v1/advice/fixes: Maku's App opens an anonymous rules pull request or
// an anonymous GitHub issue (without factory/ready and without a "filed by" line) for a recurring
// pain on a repository (R11). Task links are derived strictly from RoomsURL and validated room IDs.
func (s *Server) sendAdviceFix(w http.ResponseWriter, r *http.Request) {
	p, err := s.Auth.Authenticate(r)
	switch {
	case errors.Is(err, authn.ErrForbidden):
		refuse(w, http.StatusForbidden, "not_permitted")
		return
	case err != nil:
		refuse(w, http.StatusUnauthorized, "unauthenticated")
		return
	case brokerRead(p):
	case p.Kind != envelope.ActorHuman || p.Sponsored || p.Internal || p.Sub == "":
		refuse(w, http.StatusForbidden, "human_only")
		return
	}

	var in struct {
		Repository   string   `json:"repository"`
		FixID        string   `json:"fixId"`
		TaskCount    int      `json:"taskCount"`
		RoomIDs      []string `json:"roomIds"`
		ReplaceFirst []string `json:"replaceFirst,omitempty"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAdviceFixBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		refuse(w, http.StatusBadRequest, "bad_json")
		return
	}
	if strings.TrimSpace(in.Repository) == "" {
		refuse(w, http.StatusBadRequest, "repository_required")
		return
	}
	fix, ok := advice.FixByID(in.FixID)
	if !ok {
		refuse(w, http.StatusBadRequest, "unknown_fix")
		return
	}
	if !advice.IsRecurring(in.TaskCount) || len(in.RoomIDs) < advice.FixThreshold || len(in.RoomIDs) > maxFixRoomIDs || len(in.ReplaceFirst) > maxReplaceFirst {
		refuse(w, http.StatusBadRequest, "threshold_not_met")
		return
	}
	seenRooms := make(map[string]bool, len(in.RoomIDs))
	roomIDs := make([]string, 0, len(in.RoomIDs))
	for _, id := range in.RoomIDs {
		if !envelope.ValidID(id) {
			refuse(w, http.StatusBadRequest, "bad_json")
			return
		}
		if !seenRooms[id] {
			seenRooms[id] = true
			roomIDs = append(roomIDs, id)
		}
	}
	if len(roomIDs) < advice.FixThreshold {
		refuse(w, http.StatusBadRequest, "threshold_not_met")
		return
	}

	cfg := s.Cfg.Current()
	var repo string
	if brokerRead(p) {
		if repo = s.configured(cfg, in.Repository); repo == "" {
			refuse(w, http.StatusNotFound, "not_found")
			return
		}
		if s.Owned == nil || !s.Owned(repo) {
			refuse(w, http.StatusNotFound, "not_found")
			return
		}
		if !slices.ContainsFunc(cfg.API.SystemRepositories[BrokerPrincipal], func(allowed string) bool {
			return strings.EqualFold(allowed, repo)
		}) {
			refuse(w, http.StatusForbidden, "not_permitted")
			return
		}
	} else {
		repo = s.readable(cfg, w, r, p, in.Repository)
		if repo == "" {
			return
		}
		if s.Owned == nil || !s.Owned(repo) {
			refuse(w, http.StatusNotFound, "not_found")
			return
		}
	}

	var taskURLs []string
	if base := strings.TrimSuffix(cfg.RoomsURL, "/"); base != "" {
		taskURLs = make([]string, 0, len(roomIDs))
		for _, id := range roomIDs {
			taskURLs = append(taskURLs, base+"/r/"+id)
		}
	}

	switch fix.Kind {
	case advice.FixKindRule:
		if s.Rules == nil {
			reply(w, http.StatusServiceUnavailable, ruleRefusal{Error: "rules_unavailable", Message: "Rule proposals are unavailable right now."})
			return
		}
		rule := rulebook.Rule{
			Text:     fix.RuleText,
			Evidence: advice.FormatRuleFixEvidence(fix, in.TaskCount, taskURLs),
		}
		var (
			res rulebook.Result
			err error
		)
		if prio, ok := s.Rules.(RulePriorityService); ok {
			res, err = prio.ProposeWith(r.Context(), repo, rule, rulebook.ProposeOptions{ReplaceFirst: in.ReplaceFirst})
		} else {
			res, err = s.Rules.Propose(r.Context(), repo, rule)
		}
		if err != nil {
			code, message, known := rulebook.Explain(err)
			status := http.StatusUnprocessableEntity
			if !known {
				if s.Log != nil {
					s.Log.ErrorContext(r.Context(), "advice fix rule failed", "repository", repo, "fixId", fix.ID, "err", err)
				}
				status = http.StatusServiceUnavailable
			}
			if errors.Is(err, rulebook.ErrBusy) || errors.Is(err, rulebook.ErrNoConnection) {
				status = http.StatusServiceUnavailable
			}
			reply(w, status, ruleRefusal{Error: code, Message: message})
			return
		}
		reply(w, http.StatusOK, adviceFixResponse{
			URL:    res.URL,
			Kind:   advice.FixKindRule,
			Number: res.Number,
			Status: res.Status,
		})

	case advice.FixKindIssue:
		var filer IssueFiler
		if s.Forges != nil {
			filer = s.Forges(repo)
		}
		if filer == nil {
			reply(w, http.StatusServiceUnavailable, ruleRefusal{Error: "no_connection", Message: "Maku's GitHub App cannot write to this repository."})
			return
		}
		title, body := advice.BuildFixIssue(fix, in.TaskCount, taskURLs)
		// Anonymous issue with NO labels (specifically never factory/ready) and no "filed by" line (R11).
		iss, err := filer.CreateIssue(r.Context(), title, body, nil)
		if err != nil {
			if s.Log != nil {
				s.Log.ErrorContext(r.Context(), "advice fix issue failed", "repository", repo, "fixId", fix.ID, "err", err)
			}
			reply(w, http.StatusServiceUnavailable, ruleRefusal{Error: "issue_unavailable", Message: "The fix issue could not be opened right now. Try again in a moment."})
			return
		}
		reply(w, http.StatusOK, adviceFixResponse{
			URL:    iss.URL,
			Kind:   advice.FixKindIssue,
			Number: iss.Number,
			Status: "opened",
		})
	}
}
