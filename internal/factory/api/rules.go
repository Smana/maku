// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/rulebook"
)

const maxRuleBody = 16 << 10

// RuleService proposes a rule on a repository's guidance file; *rulebook.Service implements it.
type RuleService interface {
	Propose(ctx context.Context, repository string, rule rulebook.Rule) (rulebook.Result, error)
}

type ruleRefusal struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

// proposeRule handles POST /v1/rules: a person with write access, or the broker's system:broker
// principal for a local-mode operator when api.systemRepositories permits that repository, proposes
// one rule for the repository's AGENTS.md. The link to the room is built here, so a caller cannot
// put its own in the pull request.
func (s *Server) proposeRule(w http.ResponseWriter, r *http.Request) {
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
		Repository string `json:"repository"`
		Text       string `json:"text"`
		RoomID     string `json:"roomID,omitempty"`
		Seq        int64  `json:"seq,omitempty"`
		Ref        int    `json:"ref,omitempty"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRuleBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() || in.Seq < 0 || in.Ref < 0 || (in.RoomID != "" && !envelope.ValidID(in.RoomID)) {
		refuse(w, http.StatusBadRequest, "bad_json")
		return
	}
	if strings.TrimSpace(in.Repository) == "" {
		refuse(w, http.StatusBadRequest, "repository_required")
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
	} else if repo = s.policyMaintainer(w, r, p, in.Repository); repo == "" {
		return
	}
	rule := rulebook.Rule{Text: in.Text, Ref: in.Ref}
	if base := strings.TrimSuffix(s.Cfg.Current().RoomsURL, "/"); base != "" && in.RoomID != "" {
		rule.Source = base + "/r/" + in.RoomID
		if in.Seq > 0 {
			rule.Source += fmt.Sprintf("#%d", in.Seq)
		}
	}
	res, err := s.Rules.Propose(r.Context(), repo, rule)
	if err == nil {
		reply(w, http.StatusOK, res)
		return
	}
	code, message, known := rulebook.Explain(err)
	status := http.StatusUnprocessableEntity
	if !known {
		if s.Log != nil {
			s.Log.ErrorContext(r.Context(), "propose rule failed", "repository", repo, "err", err)
		}
		status = http.StatusServiceUnavailable
	}
	if errors.Is(err, rulebook.ErrBusy) || errors.Is(err, rulebook.ErrNoConnection) {
		status = http.StatusServiceUnavailable
	}
	reply(w, status, ruleRefusal{Error: code, Message: message})
}
