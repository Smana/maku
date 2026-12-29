// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
)

const (
	defaultAdviceDigestDays = 7
	maxAdviceDigestDays     = 90
)

type adviceDigestAnswer struct {
	Repository    string         `json:"repository"`
	Days          int            `json:"days"`
	Answers       map[string]int `json:"answers"`
	TipsOffered   int            `json:"tipsOffered"`
	TipsUsed      int            `json:"tipsUsed"`
	TipsKept      int            `json:"tipsKept"`
	TipsDismissed int            `json:"tipsDismissed"`
	FixesSent     int            `json:"fixesSent"`
}

// adviceDigest serves GET /api/advice/digest?repository=<owner/name>&days=7: maintainer-only
// aggregate counts for one repository over the trailing window (answers by pain kind, tips
// offered/used/kept/dismissed, fixes sent). It never names or lists any individual.
func (s *Server) adviceDigest(w http.ResponseWriter, r *http.Request) {
	repo := strings.TrimSpace(r.URL.Query().Get("repository"))
	if repo == "" || len(repo) > 140 || !repositoryRE.MatchString(repo) {
		http.Error(w, "repository must be owner/name", http.StatusBadRequest)
		return
	}
	days := defaultAdviceDigestDays
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxAdviceDigestDays {
			http.Error(w, "days must be between 1 and 90", http.StatusBadRequest)
			return
		}
		days = n
	}

	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()

	if p, ok := s.sponsoredPrincipal(r); ok {
		if p.Internal || !s.readAllowed(w, r, p) {
			if p.Internal {
				http.Error(w, "not permitted", http.StatusForbidden)
			}
			return
		}
		if !s.sponsoredRepoAllowed(p.ID, repo) {
			http.Error(w, "not permitted", http.StatusForbidden)
			return
		}
	} else {
		p, ok := s.principal(w, r)
		if !ok || !s.readAllowed(w, r, p) {
			return
		}
		if p.Sponsored || p.Kind != envelope.ActorHuman || !memberPrincipal.MatchString(p.ID) {
			http.Error(w, "not permitted", http.StatusForbidden)
			return
		}
		_, write, _, err := s.skillRepoStanding(ctx, p, repo)
		switch {
		case err != nil:
			s.adviceDown(w, r, err)
			return
		case !write:
			http.Error(w, "not permitted", http.StatusForbidden)
			return
		}
	}

	roomIDs, err := s.adviceRepoRooms(ctx, repo)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	since := s.now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	got, err := s.Advice.AdviceDigest(ctx, strings.ToLower(repo), roomIDs, since)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	answers := got.Answers
	if answers == nil {
		answers = map[string]int{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, adviceDigestAnswer{
		Repository:    strings.ToLower(repo),
		Days:          days,
		Answers:       answers,
		TipsOffered:   got.TipsOffered,
		TipsUsed:      got.TipsUsed,
		TipsKept:      got.TipsKept,
		TipsDismissed: got.TipsDismissed,
		FixesSent:     got.FixesSent,
	})
}

func (s *Server) adviceRepoRooms(ctx context.Context, repo string) ([]string, error) {
	if s.Rooms == nil {
		return nil, nil
	}
	var list v1alpha1.RoomList
	if err := s.Rooms.List(ctx, &list, client.InNamespace(s.Namespace)); err != nil {
		return nil, err
	}
	var ids []string
	for i := range list.Items {
		if strings.EqualFold(list.Items[i].Spec.Repository, repo) {
			ids = append(ids, list.Items[i].Name)
		}
	}
	return ids, nil
}
