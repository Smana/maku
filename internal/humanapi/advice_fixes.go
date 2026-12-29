// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

// AdviceFixSender sends an anonymous recurring-pain fix through the factory (R11);
// runrequest.Factory implements it.
type AdviceFixSender interface {
	SendAdviceFix(ctx context.Context, accessToken string, in runrequest.AdviceFixRequest) (runrequest.AdviceFixResult, error)
}

var _ AdviceFixSender = runrequest.Factory{}

type adviceFixImpact struct {
	BeforePain  int    `json:"beforePain"`
	BeforeTotal int    `json:"beforeTotal"`
	AfterPain   int    `json:"afterPain"`
	AfterTotal  int    `json:"afterTotal"`
	Helped      bool   `json:"helped"`
	Summary     string `json:"summary"`
}

type adviceFixView struct {
	Repository string           `json:"repository"`
	FixID      string           `json:"fixId"`
	Pain       string           `json:"pain"`
	Kind       string           `json:"kind"`
	Title      string           `json:"title"`
	Summary    string           `json:"summary"`
	Source     string           `json:"source"`
	State      string           `json:"state"`
	TaskCount  int              `json:"taskCount,omitempty"`
	URL        string           `json:"url,omitempty"`
	SentAt     *time.Time       `json:"sentAt,omitempty"`
	MergedAt   *time.Time       `json:"mergedAt,omitempty"`
	Impact     *adviceFixImpact `json:"impact,omitempty"`
}

// adviceFixList serves GET /api/advice/fixes: the caller's eligible recurring-pain repository fixes
// (repositories where the caller had at least one of the >=3 tasks with the same pain in 30 days)
// plus 30-day before/after impacts for merged fixes on repositories the caller maintains (R11, R12).
// Never exposes who was asked, who answered, or who clicked Send.
func (s *Server) adviceFixList(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	now := s.now()

	recurring, err := s.Advice.RecurringPains(ctx, p.ID, now.Add(-advice.FixWindow), advice.FixThreshold)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	merged, err := s.Advice.MergedAdviceFixes(ctx)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}

	type key struct{ repo, fixID string }
	recByKey := make(map[key]store.RecurringPain, len(recurring))
	repoSet := make(map[string]bool, len(recurring))
	for _, rec := range recurring {
		fix, ok := advice.FixForPain(rec.Pain)
		if !ok {
			continue
		}
		repo := strings.ToLower(rec.Repository)
		recByKey[key{repo, fix.ID}] = rec
		repoSet[repo] = true
	}

	// Maintainers see 30-day before/after impacts for merged fixes on repositories they maintain.
	maintainerCache := make(map[string]bool)
	mergedForCaller := make([]store.AdviceFix, 0, len(merged))
	for _, m := range merged {
		repo := strings.ToLower(m.Repository)
		if repoSet[repo] {
			mergedForCaller = append(mergedForCaller, m)
			continue
		}
		write, checked := maintainerCache[repo]
		if !checked {
			_, wPerm, _, err := s.skillRepoStanding(ctx, p, repo)
			write = err == nil && wPerm
			maintainerCache[repo] = write
		}
		if write {
			repoSet[repo] = true
			mergedForCaller = append(mergedForCaller, m)
		}
	}

	repos := make([]string, 0, len(repoSet))
	for repo := range repoSet {
		repos = append(repos, repo)
	}
	stored, err := s.Advice.AdviceFixes(ctx, repos)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	storedByKey := make(map[key]store.AdviceFix, len(stored))
	for _, f := range stored {
		storedByKey[key{strings.ToLower(f.Repository), f.FixID}] = f
	}

	seen := make(map[key]bool)
	out := make([]adviceFixView, 0, len(recByKey)+len(mergedForCaller))

	addItem := func(repo, fixID string, rec *store.RecurringPain, st *store.AdviceFix) {
		k := key{repo, fixID}
		if seen[k] {
			return
		}
		fix, ok := advice.FixByID(fixID)
		if !ok {
			return
		}
		state := "open"
		if st != nil && st.State != "" {
			state = st.State
		}
		if state == "dismissed" {
			return
		}
		seen[k] = true
		v := adviceFixView{
			Repository: repo,
			FixID:      fix.ID,
			Pain:       fix.Pain,
			Kind:       fix.Kind,
			Title:      fix.Title,
			Summary:    fix.Summary,
			Source:     fix.Source,
			State:      state,
		}
		if rec != nil {
			v.TaskCount = rec.Count
		}
		if st != nil {
			v.URL = st.URL
			v.SentAt = st.SentAt
			v.MergedAt = st.MergedAt
			if st.State == "merged" && st.MergedAt != nil && advice.ImpactReady(*st.MergedAt, now) {
				imp := s.resolveImpact(ctx, repo, fix.Pain, *st)
				v.Impact = &adviceFixImpact{
					BeforePain:  imp.BeforePain,
					BeforeTotal: imp.BeforeTotal,
					AfterPain:   imp.AfterPain,
					AfterTotal:  imp.AfterTotal,
					Helped:      imp.Helped,
					Summary:     imp.Summary,
				}
			}
		}
		out = append(out, v)
	}

	for k, rec := range recByKey {
		recCopy := rec
		var stPtr *store.AdviceFix
		if st, ok := storedByKey[k]; ok {
			stCopy := st
			stPtr = &stCopy
		}
		addItem(k.repo, k.fixID, &recCopy, stPtr)
	}
	for _, m := range mergedForCaller {
		mCopy := m
		k := key{strings.ToLower(m.Repository), m.FixID}
		var recPtr *store.RecurringPain
		if rec, ok := recByKey[k]; ok {
			recCopy := rec
			recPtr = &recCopy
		}
		addItem(k.repo, k.fixID, recPtr, &mCopy)
	}

	slices.SortFunc(out, func(a, b adviceFixView) int {
		if c := cmp.Compare(a.Repository, b.Repository); c != 0 {
			return c
		}
		return cmp.Compare(a.FixID, b.FixID)
	})
	writeJSON(w, struct {
		Fixes []adviceFixView `json:"fixes"`
	}{Fixes: out})
}

func (s *Server) resolveImpact(ctx context.Context, repo, pain string, st store.AdviceFix) advice.Impact {
	bp, bt, ap, at := st.BeforePain, st.BeforeTotal, st.AfterPain, st.AfterTotal
	if bt == 0 && at == 0 && st.MergedAt != nil {
		before, errB := s.Advice.PainWindowCounts(ctx, repo, pain, st.MergedAt.Add(-advice.ImpactWindow), *st.MergedAt)
		after, errA := s.Advice.PainWindowCounts(ctx, repo, pain, *st.MergedAt, st.MergedAt.Add(advice.ImpactWindow))
		if errB == nil && errA == nil {
			bp, bt, ap, at = before.Pain, before.Total, after.Pain, after.Total
		}
	}
	return advice.MeasureImpact(pain, bp, bt, ap, at)
}

// unhelpfulRuleTexts collects the rule texts of merged rule fixes on repo whose 30-day impact
// showed no improvement, so rulebook replaces them first when AGENTS.md is full (R12).
func (s *Server) unhelpfulRuleTexts(ctx context.Context, repo string, now time.Time) []string {
	fixes, err := s.Advice.AdviceFixes(ctx, []string{repo})
	if err != nil {
		return nil
	}
	var out []string
	for _, f := range fixes {
		if f.Kind != advice.FixKindRule || f.State != "merged" || f.MergedAt == nil || !advice.ImpactReady(*f.MergedAt, now) {
			continue
		}
		imp := s.resolveImpact(ctx, repo, f.Pain, f)
		if imp.Helped {
			continue
		}
		if cat, ok := advice.FixByID(f.FixID); ok && cat.RuleText != "" {
			out = append(out, cat.RuleText)
		}
	}
	return out
}

// adviceFixAct serves POST /api/advice/fixes: {"repository", "fixId", "act": "send" | "dismiss"}.
// Only a caller whose task was one of the >=3 recurring tasks in the last 30 days may act.
func (s *Server) adviceFixAct(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	var in struct {
		Repository string `json:"repository"`
		FixID      string `json:"fixId"`
		Act        string `json:"act"`
	}
	if !adviceBody(w, r, &in) {
		return
	}
	if (in.Act != "send" && in.Act != "dismiss") || len(in.Repository) > 140 || !repositoryRE.MatchString(in.Repository) {
		http.Error(w, "repository and act (send or dismiss) are required", http.StatusBadRequest)
		return
	}
	fix, ok := advice.FixByID(in.FixID)
	if !ok {
		http.Error(w, "unknown fixId", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	now := s.now()
	repo := strings.ToLower(in.Repository)

	recurring, err := s.Advice.RecurringPains(ctx, p.ID, now.Add(-advice.FixWindow), advice.FixThreshold)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	var match *store.RecurringPain
	for i := range recurring {
		if strings.EqualFold(recurring[i].Repository, repo) && recurring[i].Pain == fix.Pain {
			match = &recurring[i]
			break
		}
	}
	if match == nil {
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}

	if in.Act == "dismiss" {
		if err := s.Advice.DismissAdviceFix(ctx, repo, fix.ID, fix.Pain, fix.Kind, now); err != nil {
			s.adviceDown(w, r, err)
			return
		}
		s.Metrics.AdviceFix(ctx, fix.Kind, "dismissed")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	existing, found, err := s.Advice.AdviceFixByKey(ctx, repo, fix.ID)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	if found && (existing.State == "sent" || existing.State == "merged") && existing.URL != "" {
		writeJSON(w, struct {
			URL  string `json:"url"`
			Kind string `json:"kind"`
		}{URL: existing.URL, Kind: fix.Kind})
		return
	}

	if s.AdviceFixes == nil {
		http.Error(w, "recommendations unavailable", http.StatusServiceUnavailable)
		return
	}
	tok, system, err := s.skillTokenFor(p)
	switch {
	case err != nil:
		s.adviceDown(w, r, err)
		return
	case !system && tok == "":
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}

	req := runrequest.AdviceFixRequest{
		Repository: in.Repository,
		FixID:      fix.ID,
		TaskCount:  match.Count,
		RoomIDs:    match.RoomIDs,
	}
	if fix.Kind == advice.FixKindRule {
		req.ReplaceFirst = s.unhelpfulRuleTexts(ctx, repo, now)
	}
	res, err := s.AdviceFixes.SendAdviceFix(ctx, tok, req)
	if err != nil {
		s.Metrics.AdviceFix(ctx, fix.Kind, "error")
		var refused *runrequest.RuleRefusedError
		if errors.As(err, &refused) {
			msg := refused.Message
			if msg == "" {
				msg = "the fix could not be sent"
			}
			http.Error(w, msg, refused.Status)
			return
		}
		s.adviceDown(w, r, err)
		return
	}
	if err := s.Advice.RecordAdviceFixSent(ctx, store.AdviceFix{
		Repository: repo,
		FixID:      fix.ID,
		Pain:       fix.Pain,
		Kind:       fix.Kind,
		URL:        res.URL,
		TaskRooms:  match.RoomIDs,
	}, now); err != nil {
		s.adviceDown(w, r, err)
		return
	}
	s.Metrics.AdviceFix(ctx, fix.Kind, "sent")
	writeJSON(w, struct {
		URL  string `json:"url"`
		Kind string `json:"kind"`
	}{URL: res.URL, Kind: fix.Kind})
}
