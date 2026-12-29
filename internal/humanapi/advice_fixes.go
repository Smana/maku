// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

// AdviceFixSender sends an anonymous recurring-pain fix through the factory, and reads what became of
// one on GitHub (R11, R12); runrequest.Factory implements it.
type AdviceFixSender interface {
	SendAdviceFix(ctx context.Context, accessToken string, in runrequest.AdviceFixRequest) (runrequest.AdviceFixResult, error)
	AdviceFixState(ctx context.Context, accessToken, repository, kind string, number int) (runrequest.AdviceFixState, error)
}

var _ AdviceFixSender = runrequest.Factory{}

// settleWait bounds the reads of what became of the sent fixes: a slow GitHub costs that news, not the list.
const settleWait = 5 * time.Second

type adviceFixView struct {
	Repository string     `json:"repository"`
	FixID      string     `json:"fixId"`
	Pain       string     `json:"pain"`
	Kind       string     `json:"kind"`
	Title      string     `json:"title"`
	Summary    string     `json:"summary"`
	Text       string     `json:"text"` // the rule, or the issue's advice, as Send words it
	Source     string     `json:"source"`
	State      string     `json:"state"` // open, sent or merged
	TaskCount  int        `json:"taskCount,omitempty"`
	CanDismiss bool       `json:"canDismiss,omitempty"`
	URL        string     `json:"url,omitempty"`
	SentAt     *time.Time `json:"sentAt,omitempty"`
	MergedAt   *time.Time `json:"mergedAt,omitempty"`
	Outcome    string     `json:"outcome,omitempty"`
}

// adviceRepository reports whether p maintains repo, once they are known to read it. It writes the
// refusal and returns ok=false otherwise.
func (s *Server) adviceRepository(ctx context.Context, w http.ResponseWriter, r *http.Request, p authn.Principal, repo string) (maintainer, ok bool) {
	if len(repo) > 140 || !repositoryRE.MatchString(repo) {
		http.Error(w, "repository is owner/name", http.StatusBadRequest)
		return false, false
	}
	read, write, _, err := s.skillRepoStanding(ctx, p, repo)
	switch {
	case err != nil:
		s.adviceDown(w, r, err)
	case !read:
		http.Error(w, "not permitted", http.StatusForbidden)
	default:
		return write, true
	}
	return false, false
}

// adviceFixList serves GET /api/advice/fixes?repository=owner/name, in the catalogue's order. A fix not
// sent yet is listed for the people whose tasks brought it, and nobody else; a sent or merged one for
// every reader of the repository, as on GitHub. It never tells who was asked, answered or pressed Send.
func (s *Server) adviceFixList(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	repo := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("repository")))
	maintainer, ok := s.adviceRepository(ctx, w, r, p, repo)
	if !ok {
		return
	}
	now := s.now()
	mine, err := s.Advice.RecurringPains(ctx, p.ID, repo, now.Add(-advice.FixWindow), advice.FixThreshold)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	stored, err := s.Advice.AdviceFixes(ctx, []string{repo})
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	s.settleFixes(ctx, p, stored)
	out := []adviceFixView{}
	for _, fix := range advice.FixCatalogue() {
		f := store.AdviceFix{State: "open"}
		if i := slices.IndexFunc(stored, func(f store.AdviceFix) bool { return f.FixID == fix.ID }); i >= 0 {
			f = stored[i]
		}
		v := adviceFixView{Repository: repo, FixID: fix.ID, Pain: fix.Pain, Kind: fix.Kind, Title: fix.Title, Summary: fix.Summary,
			Text: fix.Text(), Source: fix.Source, State: f.State, URL: f.URL, SentAt: f.SentAt, MergedAt: f.MergedAt}
		switch f.State {
		case "open":
			i := slices.IndexFunc(mine, func(m store.RecurringPain) bool { return m.Pain == fix.Pain })
			if i < 0 {
				continue
			}
			v.TaskCount, v.CanDismiss = mine[i].Count, maintainer
		case "sent":
		case "merged":
			if f.MergedAt == nil || !now.Before(f.MergedAt.Add(advice.FixKept)) {
				continue
			}
			v.Outcome = s.fixOutcome(ctx, f, now)
		default: // dismissed
			continue
		}
		out = append(out, v)
	}
	writeJSON(w, map[string]any{"fixes": out})
}

// settleFixes records what became of the sent ones among fixes, and updates them. One that cannot be read
// stays sent: the next visit asks again.
func (s *Server) settleFixes(ctx context.Context, p authn.Principal, fixes []store.AdviceFix) {
	tok, _, err := s.skillTokenFor(p)
	if err != nil || tok == "" || s.AdviceFixes == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, settleWait)
	defer cancel()
	var g errgroup.Group // at most one per fix of the catalogue
	for i := range fixes {
		f := &fixes[i]
		number, err := strconv.Atoi(f.URL[strings.LastIndexByte(f.URL, '/')+1:])
		if f.State != "sent" || err != nil {
			continue
		}
		g.Go(func() error {
			if err := s.settleFix(ctx, tok, f, number); err != nil {
				s.log().WarnContext(ctx, "advice fix state unread", "repository", logSafe(f.Repository), "fix", f.FixID, errAttr(err))
			}
			return nil
		})
	}
	_ = g.Wait()
}

func (s *Server) settleFix(ctx context.Context, tok string, f *store.AdviceFix, number int) error {
	got, err := s.AdviceFixes.AdviceFixState(ctx, tok, f.Repository, f.Kind, number)
	if err != nil {
		return err
	}
	state, result := "merged", "merged"
	switch got.State {
	case runrequest.AdviceFixDone:
	case runrequest.AdviceFixClosed: // refused: hidden, and suggested again after 90 days
		state, result = "dismissed", "closed"
	default:
		return nil
	}
	if got.At.IsZero() {
		got.At = s.now()
	}
	first, err := s.Advice.SettleAdviceFix(ctx, f.Repository, f.FixID, state, got.At)
	if err != nil {
		return err
	}
	if first {
		s.Metrics.AdviceFix(ctx, f.Kind, result)
	}
	f.State, f.MergedAt = state, &got.At
	return nil
}

// fixOutcome compares the finished tasks before a merged fix with those after it, "" until the days after
// it are over.
func (s *Server) fixOutcome(ctx context.Context, f store.AdviceFix, now time.Time) string {
	if !advice.ImpactDue(*f.MergedAt, now) {
		return ""
	}
	after := store.PainCounts{Pain: f.AfterPain, Total: f.AfterTotal}
	if after.Total == 0 {
		var err error
		if after, err = s.painCounts(ctx, f.Repository, f.Pain, *f.MergedAt); err == nil {
			err = s.Advice.RecordAdviceFixAfter(ctx, f.Repository, f.FixID, after)
		}
		if err != nil {
			s.log().WarnContext(ctx, "advice fix not counted", "repository", logSafe(f.Repository), "fix", f.FixID, errAttr(err))
			return ""
		}
	}
	return advice.ImpactLine(f.Pain, advice.Counts{Pain: f.BeforePain, Total: f.BeforeTotal}, advice.Counts(after))
}

// painCounts counts repo's finished tasks in the days from start, and those with pain.
func (s *Server) painCounts(ctx context.Context, repo, pain string, start time.Time) (store.PainCounts, error) {
	phases, notSources := advice.Countable()
	return s.Advice.PainWindowCounts(ctx, store.PainWindow{Repository: repo, Pain: pain,
		Start: start, End: start.Add(advice.ImpactWindow), Ended: phases, Nobody: notSources})
}

// adviceFixAct serves POST /api/advice/fixes: {"repository", "fixId", "act": "send" | "dismiss"}. Both
// take one of the tasks that brought the fix; dismissing hides it from everyone, so it takes a maintainer.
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
	fix, known := advice.FixByID(in.FixID)
	if !known || (in.Act != "send" && in.Act != "dismiss") {
		http.Error(w, "fixId is a known fix, and act is send or dismiss", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	repo := strings.ToLower(in.Repository)
	maintainer, ok := s.adviceRepository(ctx, w, r, p, repo)
	if !ok {
		return
	}
	now := s.now()
	mine, err := s.Advice.RecurringPains(ctx, p.ID, repo, now.Add(-advice.FixWindow), advice.FixThreshold)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	i := slices.IndexFunc(mine, func(m store.RecurringPain) bool { return m.Pain == fix.Pain })
	if i < 0 || (in.Act == "dismiss" && !maintainer) {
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
	switch {
	case err != nil:
		s.adviceDown(w, r, err)
	case found && existing.State == "dismissed":
		http.Error(w, "The maintainers of this repository have dismissed this suggestion.", http.StatusConflict)
	case found && existing.URL != "":
		writeJSON(w, adviceFixSent{Status: "sent", Kind: fix.Kind, URL: existing.URL})
	default:
		s.sendFix(ctx, w, r, p, fix, mine[i], now)
	}
}

// adviceFixSent is what Send did: sent, with the pull request or issue; or already, when the repository
// had the rule and nothing was sent.
type adviceFixSent struct {
	Status string `json:"status"`
	Kind   string `json:"kind"`
	URL    string `json:"url,omitempty"`
}

func (s *Server) sendFix(ctx context.Context, w http.ResponseWriter, r *http.Request, p authn.Principal, fix advice.Fix, pain store.RecurringPain, now time.Time) {
	tok, _, err := s.skillTokenFor(p)
	switch {
	case s.AdviceFixes == nil:
		http.Error(w, "recommendations unavailable", http.StatusServiceUnavailable)
		return
	case err != nil:
		s.adviceDown(w, r, err)
		return
	case tok == "":
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}
	// The counts come first: once the fix is on GitHub, only its record is left to write.
	before, err := s.painCounts(ctx, pain.Repository, fix.Pain, now.Add(-advice.ImpactWindow))
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	rooms := pain.RoomIDs[:min(len(pain.RoomIDs), advice.MaxFixTasks)]
	res, err := s.AdviceFixes.SendAdviceFix(ctx, tok, runrequest.AdviceFixRequest{
		Repository: pain.Repository, FixID: fix.ID, TaskCount: pain.Count, RoomIDs: rooms})
	if err != nil {
		s.Metrics.AdviceFix(ctx, fix.Kind, "error")
		var refused *runrequest.RuleRefusedError
		if errors.As(err, &refused) && refused.Message != "" {
			http.Error(w, refused.Message, refused.Status)
			return
		}
		s.adviceDown(w, r, err)
		return
	}
	out := adviceFixSent{Status: "sent", Kind: fix.Kind, URL: res.URL}
	if res.URL == "" {
		out.Status = "already"
		err = s.Advice.DismissAdviceFix(ctx, pain.Repository, fix.ID, fix.Pain, fix.Kind, now)
	} else {
		err = s.Advice.RecordAdviceFixSent(ctx, store.AdviceFix{Repository: pain.Repository, FixID: fix.ID, Pain: fix.Pain, Kind: fix.Kind,
			URL: res.URL, TaskRooms: rooms, BeforePain: before.Pain, BeforeTotal: before.Total}, now)
	}
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	s.Metrics.AdviceFix(ctx, fix.Kind, out.Status)
	writeJSON(w, out)
}
