// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/rulebook"
)

const (
	// AdviceFixesRoute is the factory route for anonymous stage-2 recurring-pain repository fixes (R11).
	AdviceFixesRoute = "POST /v1/advice/fixes"
	// AdviceFixStateRoute answers what became of a sent fix on GitHub (R12).
	AdviceFixStateRoute = "GET /v1/advice/fixes/state"
	maxAdviceFixBody    = 16 << 10
)

// What became of a sent fix. An issue closed as completed is done, like a merged pull request.
const (
	fixOpen   = "open"
	fixDone   = "done"
	fixClosed = "closed"
)

// fixForge is what a repository fix needs of GitHub; *forge.GitHub implements it.
type fixForge interface {
	IssueFiler
	IssuesByAuthorSince(ctx context.Context, login string, since time.Time) ([]forge.Issue, error)
	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
	PullRequest(ctx context.Context, number int) (forge.PR, error)
}

var _ fixForge = (*forge.GitHub)(nil)

type adviceFixResponse struct {
	URL    string `json:"url"`
	Kind   string `json:"kind"`
	Number int    `json:"number,omitempty"`
	Status string `json:"status,omitempty"`
}

type adviceFixStateResponse struct {
	State string    `json:"state"`
	At    time.Time `json:"at,omitzero"`
}

// adviceFixCaller is a person, or the broker for its local human; to read, also a chat app. It writes the
// refusal otherwise.
func (s *Server) adviceFixCaller(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
	p, err := s.Auth.Authenticate(r)
	switch {
	case errors.Is(err, authn.ErrForbidden):
		refuse(w, http.StatusForbidden, "not_permitted")
	case err != nil:
		refuse(w, http.StatusUnauthorized, "unauthenticated")
	case brokerRead(p), p.Sponsored && !p.Internal && r.Method == http.MethodGet:
		return p, true
	case p.Kind != envelope.ActorHuman || p.Sponsored || p.Internal || p.Sub == "":
		refuse(w, http.StatusForbidden, "human_only")
	default:
		return p, true
	}
	return p, false
}

// adviceFixRepository is the repository asked for, as the config spells it: one this factory owns, and that
// a person reads on GitHub, or the config lists for a caller that is no person. It writes the refusal and
// returns "" otherwise.
func (s *Server) adviceFixRepository(cfg *config.Config, w http.ResponseWriter, r *http.Request, p authn.Principal, asked string) string {
	person := !p.Sponsored && p.Kind == envelope.ActorHuman
	repo := s.configured(cfg, asked)
	if person {
		if repo = s.readable(cfg, w, r, p, asked); repo == "" {
			return ""
		}
	}
	if repo == "" || s.Owned == nil || !s.Owned(repo) {
		refuse(w, http.StatusNotFound, "not_found")
		return ""
	}
	var listed []string
	if p.Sponsored {
		if sp := cfg.SponsoredBy(p.ID); sp != nil {
			listed = sp.Repositories
		}
	} else {
		listed = cfg.API.SystemRepositories[p.ID]
	}
	if !person && !slices.ContainsFunc(listed, func(allowed string) bool { return strings.EqualFold(allowed, repo) }) {
		refuse(w, http.StatusForbidden, "not_permitted")
		return ""
	}
	return repo
}

// fixForgeOf is repo's connection for fixes, nil when it has none that can write.
func (s *Server) fixForgeOf(repo string) fixForge {
	if s.Forges == nil {
		return nil
	}
	f, _ := s.Forges(repo).(fixForge)
	return f
}

// sendAdviceFix handles POST /v1/advice/fixes: Maku's App opens an anonymous rules pull request or
// an anonymous GitHub issue (without factory/ready and without a "filed by" line) for a recurring
// pain on a repository (R11). Task links are derived strictly from RoomsURL and validated room IDs.
func (s *Server) sendAdviceFix(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceFixCaller(w, r)
	if !ok {
		return
	}
	var in struct {
		Repository string   `json:"repository"`
		FixID      string   `json:"fixId"`
		TaskCount  int      `json:"taskCount"`
		RoomIDs    []string `json:"roomIds"`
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
	if !advice.IsRecurring(in.TaskCount) || len(in.RoomIDs) < advice.FixThreshold || len(in.RoomIDs) > advice.MaxFixTasks {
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
	if len(roomIDs) < advice.FixThreshold || in.TaskCount < len(roomIDs) {
		refuse(w, http.StatusBadRequest, "threshold_not_met")
		return
	}

	cfg := s.Cfg.Current()
	repo := s.adviceFixRepository(cfg, w, r, p, in.Repository)
	if repo == "" {
		return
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
		res, err := s.Rules.Propose(r.Context(), repo, rule)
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
		filer := s.fixForgeOf(repo)
		if filer == nil {
			reply(w, http.StatusServiceUnavailable, ruleRefusal{Error: "no_connection", Message: "Maku's GitHub App cannot write to this repository."})
			return
		}
		title, body := advice.BuildFixIssue(fix, in.TaskCount, taskURLs)
		iss, err := s.fileFixOnce(r.Context(), filer, cfg.FactoryLogin, fix.ID, title, body)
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

// fileFixOnce is the fix's issue: the one an earlier press filed when the broker lost the answer, else a
// new one, with no label (never factory/ready) and no "filed by" line (R11). Any lookup failure,
// including ErrIssuesTruncated, fails closed and files nothing so duplicate issues are never opened.
func (s *Server) fileFixOnce(ctx context.Context, f fixForge, login, fixID, title, body string) (forge.Issue, error) {
	s.fixMu.Lock()
	defer s.fixMu.Unlock()
	filed, err := f.IssuesByAuthorSince(ctx, login, s.Now().Add(-advice.FixWindow))
	if err != nil {
		return forge.Issue{}, err
	}
	for _, i := range filed {
		if forge.SameLogin(i.Author, login) && strings.Contains(i.Body, advice.FixMarker(fixID)) {
			return i, nil
		}
	}
	return f.CreateIssue(ctx, title, body, nil)
}

// adviceFixState handles GET /v1/advice/fixes/state?repository=&kind=&number=: whether a sent fix is
// still open, done or closed, and since when.
func (s *Server) adviceFixState(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceFixCaller(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	number, err := strconv.Atoi(q.Get("number"))
	kind := q.Get("kind")
	if err != nil || number < 1 || (kind != advice.FixKindRule && kind != advice.FixKindIssue) || strings.TrimSpace(q.Get("repository")) == "" {
		refuse(w, http.StatusBadRequest, "bad_query")
		return
	}
	repo := s.adviceFixRepository(s.Cfg.Current(), w, r, p, q.Get("repository"))
	if repo == "" {
		return
	}
	f := s.fixForgeOf(repo)
	if f == nil {
		reply(w, http.StatusServiceUnavailable, ruleRefusal{Error: "no_connection", Message: "Maku's GitHub App cannot read this repository."})
		return
	}
	out, err := fixState(r.Context(), f, kind, number)
	if err != nil {
		if s.Log != nil {
			s.Log.WarnContext(r.Context(), "advice fix state unread", "repository", repo, "number", number, "err", err)
		}
		reply(w, http.StatusServiceUnavailable, ruleRefusal{Error: "state_unavailable", Message: "GitHub could not be read right now. Try again in a moment."})
		return
	}
	reply(w, http.StatusOK, out)
}

func fixState(ctx context.Context, f fixForge, kind string, number int) (adviceFixStateResponse, error) {
	if kind == advice.FixKindRule {
		pr, err := f.PullRequest(ctx, number)
		switch {
		case err != nil:
			return adviceFixStateResponse{}, err
		case pr.State == "MERGED":
			return adviceFixStateResponse{State: fixDone, At: pr.MergedAt}, nil
		case pr.State == "CLOSED":
			return adviceFixStateResponse{State: fixClosed, At: pr.ClosedAt}, nil
		}
		return adviceFixStateResponse{State: fixOpen}, nil
	}
	i, err := f.IssueState(ctx, number)
	switch {
	case err != nil:
		return adviceFixStateResponse{}, err
	case i.Closed && i.Reason == "completed":
		return adviceFixStateResponse{State: fixDone, At: i.ClosedAt}, nil
	case i.Closed || i.Gone:
		return adviceFixStateResponse{State: fixClosed, At: i.ClosedAt}, nil
	}
	return adviceFixStateResponse{State: fixOpen}, nil
}
