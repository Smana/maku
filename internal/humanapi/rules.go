// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/rulebook"
	"github.com/Smana/maku/internal/runrequest"
)

// localRulesMessage tells an operator how to enable proposing rules under human.mode local.
const localRulesMessage = "Teaching rules under human.mode local needs the broker's factory token: set the maku chart's " +
	"broker.hardening.forgeRead.audience to agent-factory, the factory's api.systemIssuerMode: tokenreview " +
	"(or api.systemIssuer and api.systemJWKS) with the broker's ServiceAccount mapped to system:broker in " +
	"api.systemPrincipals, and list the repository under api.systemRepositories.system:broker."

// RuleProposer proposes a rule on a repository's AGENTS.md through the factory, with the person's own
// token (or the broker's under human.mode local); runrequest.Factory implements it.
type RuleProposer interface {
	ProposeRule(ctx context.Context, accessToken string, in runrequest.RuleRequest) (rulebook.Result, error)
}

var _ RuleProposer = runrequest.Factory{}

// ruleAnswer is POST /api/rules's answer: where the rule is, and the sentence every surface shows.
type ruleAnswer struct {
	rulebook.Result
	Message string `json:"message"`
}

// ruleRoom reads the room of a rules request, answering w itself when it cannot.
func (s *Server) ruleRoom(w http.ResponseWriter, err error) {
	if errors.Is(err, errNoSuchRoom) {
		writeLessonError(w, http.StatusNotFound, "no_room", "Open a room you can read and try again.")
		return
	}
	writeLessonError(w, http.StatusServiceUnavailable, "room_unavailable", "The room could not be read right now; retry in a moment.")
}

// roomRules: GET /api/rooms/{id}/rules, whether the viewer may teach a rule from this room, and on
// which repository. An access check that fails says no.
func (s *Server) roomRules(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if !envelope.ValidID(id) {
		s.ruleRoom(w, errNoSuchRoom)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	room, _, _, err := s.readRoom(ctx, id, p)
	if err != nil {
		s.ruleRoom(w, err)
		return
	}
	out := struct {
		Repository string `json:"repository"`
		CanTeach   bool   `json:"canTeach"`
	}{Repository: room.Spec.Repository}
	if s.Rules != nil && out.Repository != "" {
		if s.localSystemRead(p) {
			out.CanTeach = s.LocalSkills.TokenFile != ""
		} else if p.AccessToken != "" {
			if _, write, _, err := s.repoStanding(ctx, p, out.Repository); err == nil {
				out.CanTeach = write
			}
		}
	}
	writeJSON(w, out)
}

// teachRule: POST /api/rules, from a room or the CLI. The factory checks write access (or
// api.systemRepositories[system:broker] for a local-mode broker) and the text again.
func (s *Server) teachRule(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if s.Rules == nil {
		writeLessonError(w, http.StatusNotFound, "no_factory", "This Maku install has no factory to open the pull request.")
		return
	}
	var in struct {
		Repository string `json:"repository"`
		Text       string `json:"text"`
		RoomID     string `json:"roomID"`
		Seq        int64  `json:"seq"`
	}
	if !decodeLessonJSON(w, r, &in) {
		return
	}
	if len(in.Repository) > 140 || !repositoryRE.MatchString(in.Repository) || in.Seq < 0 {
		writeLessonError(w, http.StatusBadRequest, "bad_repository", "Specify a repository in owner/name form.")
		return
	}
	switch _, write, _, err := s.skillRepoStanding(r.Context(), p, in.Repository); {
	case err != nil:
		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return
	case !write:
		writeLessonError(w, http.StatusForbidden, "not_permitted", fmt.Sprintf("You need write access to %s to propose a rule.", in.Repository))
		return
	}
	tok, system, err := s.skillTokenFor(p)
	switch {
	case errors.Is(err, errLocalTokenUnconfigured):
		writeLessonError(w, http.StatusServiceUnavailable, "rules_unconfigured", localRulesMessage)
		return
	case err != nil:
		s.log().Warn("rules: the broker's factory token is unreadable", errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "rules_unavailable", "The broker's factory token could not be read right now; retry in a moment.")
		return
	case !system && tok == "":
		writeLessonError(w, http.StatusForbidden, "not_permitted", fmt.Sprintf("You need write access to %s to propose a rule.", in.Repository))
		return
	}
	req := runrequest.RuleRequest{Repository: in.Repository, Text: in.Text}
	if in.RoomID != "" {
		if !envelope.ValidID(in.RoomID) {
			s.ruleRoom(w, errNoSuchRoom)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
		room, _, _, err := s.readRoom(ctx, in.RoomID, p)
		cancel()
		if err != nil {
			s.ruleRoom(w, err)
			return
		}
		if !strings.EqualFold(room.Spec.Repository, in.Repository) {
			writeLessonError(w, http.StatusBadRequest, "room_repository_mismatch", "Propose the rule on the room's own repository.")
			return
		}
		req.RoomID, req.Seq = in.RoomID, in.Seq
		if t := room.Status.Task; t != nil {
			req.Ref = int(t.Issue)
		}
	}
	res, err := s.Rules.ProposeRule(r.Context(), tok, req)
	if err != nil {
		var refused *runrequest.RuleRefusedError
		if system && errors.As(err, &refused) && refused.Status == http.StatusUnauthorized {
			writeLessonError(w, http.StatusServiceUnavailable, "rules_unavailable", "The factory did not accept the broker's token; "+
				"check the factory's api.systemIssuerMode and api.systemPrincipals, and that it can reach the Kubernetes API.")
			return
		}
		if system && errors.As(err, &refused) && refused.Status == http.StatusForbidden {
			writeLessonError(w, http.StatusServiceUnavailable, "rules_unconfigured", localRulesMessage)
			return
		}
		if errors.As(err, &refused) && refused.Message != "" {
			writeLessonError(w, refused.Status, refused.Reason, refused.Message)
			return
		}
		s.log().Warn("propose rule failed", "repository", logSafe(in.Repository), errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "rules_unavailable", "The rule could not be proposed right now; retry in a moment.")
		return
	}
	writeJSON(w, ruleAnswer{Result: res, Message: res.Sentence()})
}
