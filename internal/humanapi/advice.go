// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/store"
)

// AdviceStore keeps recommendations answers, tips, switches and stage-2 repository fixes.
// *store.Store implements it.
type AdviceStore interface {
	AskAdvice(ctx context.Context, principal, room string) (bool, error)
	ClaimAdviceDM(ctx context.Context, principal, room string, now time.Time) (bool, error)
	AdviceAnswer(ctx context.Context, principal, room string) (store.AdviceAnswer, bool, error)
	AnswerAdvice(ctx context.Context, principal, room, answer string) error
	RecordAdviceRepository(ctx context.Context, principal, room, repository string) error
	OfferTip(ctx context.Context, t store.Tip) (bool, error)
	Tips(ctx context.Context, principal string) ([]store.Tip, error)
	ActOnTip(ctx context.Context, principal, repository, entry, act string) (bool, error)
	MarkTipsSeen(ctx context.Context, principal string) error
	AdvicePrefs(ctx context.Context, principal string) (store.AdvicePrefs, error)
	SetAdvicePrefs(ctx context.Context, principal string, ask, start *bool) error
	AdviceDigest(ctx context.Context, repository string, roomIDs []string, since time.Time) (store.AdviceDigest, error)
	RecurringPains(ctx context.Context, principal, repository string, since time.Time, threshold int) ([]store.RecurringPain, error)
	AdviceFixes(ctx context.Context, repositories []string) ([]store.AdviceFix, error)
	AdviceFixByKey(ctx context.Context, repository, fixID string) (store.AdviceFix, bool, error)
	RecordAdviceFixSent(ctx context.Context, fix store.AdviceFix, now time.Time) error
	DismissAdviceFix(ctx context.Context, repository, fixID, pain, kind string, now time.Time) error
	SettleAdviceFix(ctx context.Context, repository, fixID, state string, at time.Time) (bool, error)
	RecordAdviceFixAfter(ctx context.Context, repository, fixID string, after store.PainCounts) error
	PainWindowCounts(ctx context.Context, w store.PainWindow) (store.PainCounts, error)
}

// answerClosed is the answer of someone who closed the question.
const answerClosed = "closed"

type adviceTip struct {
	Repository string    `json:"repository"`
	Entry      string    `json:"entry"`
	Pain       string    `json:"pain"`
	Line       string    `json:"line"`
	StartLine  string    `json:"startLine"` // the same advice, as the next start says it
	Insert     string    `json:"insert"`
	Source     string    `json:"source"`
	Room       string    `json:"room,omitempty"`
	State      string    `json:"state"`
	Kept       bool      `json:"kept"`
	New        bool      `json:"new"`
	AtStart    bool      `json:"atStart"` // the next start on the repository shows it
	At         time.Time `json:"at"`
}

type roomAdvice struct {
	Ask    bool       `json:"ask"`
	Why    string     `json:"why,omitempty"` // the signal behind the question
	Answer string     `json:"answer,omitempty"`
	Tip    *adviceTip `json:"tip,omitempty"`
}

// adviceCaller is a person the routes may answer, with the read rate limit applied.
func (s *Server) adviceCaller(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return p, false
	}
	if p.Sponsored || p.Kind != envelope.ActorHuman || !memberPrincipal.MatchString(p.ID) {
		http.Error(w, "not permitted", http.StatusForbidden)
		return p, false
	}
	return p, true
}

// adviceActor resolves the person for room advice, tip actions and the switches: either a signed-in human calling
// directly, or a configured chat provider's sponsored principal acting for a linked, active chat
// user passed as ?user=<chatUser>. Arbitrary sponsored callers (or unlinked/inactive chat users)
// are refused with 403.
func (s *Server) adviceActor(w http.ResponseWriter, r *http.Request) (person authn.Principal, chatCfg *ProviderConfig, sponsoredID string, ok bool) {
	if p, isSponsored := s.sponsoredPrincipal(r); isSponsored {
		if !s.readAllowed(w, r, p) {
			return authn.Principal{}, nil, "", false
		}
		if s.ChatProof == nil || s.ChatLinks == nil {
			http.Error(w, "not permitted", http.StatusForbidden)
			return authn.Principal{}, nil, "", false
		}
		cfg, _, foundCfg := s.ChatProof.provider(p.ID)
		if !foundCfg {
			http.Error(w, "not permitted", http.StatusForbidden)
			return authn.Principal{}, nil, "", false
		}
		user := r.URL.Query().Get("user")
		if !chatUserShaped(cfg.Name, user) {
			http.Error(w, "not permitted", http.StatusForbidden)
			return authn.Principal{}, nil, "", false
		}
		ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
		defer cancel()
		sub, found, err := s.ChatLinks.ChatLink(ctx, cfg.Name, cfg.WorkspaceID, user)
		if err != nil {
			s.adviceDown(w, r, err)
			return authn.Principal{}, nil, "", false
		}
		if !found || sub == "" {
			http.Error(w, "not permitted", http.StatusForbidden)
			return authn.Principal{}, nil, "", false
		}
		person = authn.Principal{Kind: envelope.ActorHuman, ID: "human:" + sub, Sub: sub}
		if s.Groups.Member != "" {
			person.Groups = []string{s.Groups.Member}
		}
		if err := s.active(ctx, person); err != nil {
			if errors.Is(err, ghidentity.ErrInactive) {
				http.Error(w, "not permitted", http.StatusForbidden)
				return authn.Principal{}, nil, "", false
			}
			s.adviceDown(w, r, err)
			return authn.Principal{}, nil, "", false
		}
		return person, &cfg, p.ID, true
	}
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return authn.Principal{}, nil, "", false
	}
	return p, nil, "", true
}

// startedBy reports whether p is the one person a task is asked about: its room's owner when that is a
// person, else who added the label, else the issue's author. An App is nobody.
func (s *Server) startedBy(ctx context.Context, room *v1alpha1.Room, f *envelope.TaskFacts, p authn.Principal) bool {
	if strings.HasPrefix(room.Spec.Owner, "human:") {
		return room.Spec.Owner == p.ID
	}
	if f.Issue == nil {
		return false
	}
	who := f.Issue.LabelledBy
	if !validHumanGitHubLogin(who) {
		who = f.Issue.Author
	}
	return validHumanGitHubLogin(who) && strings.EqualFold(who, s.actorAuthorLogin(ctx, room, p))
}

// judged is the task of room id as the rules read it, and whether p is who they are about.
func (s *Server) judged(ctx context.Context, id string, p authn.Principal) (*v1alpha1.Room, advice.Task, bool, error) {
	room, row, _, err := s.readRoom(ctx, id, p)
	if err != nil {
		return nil, advice.Task{}, false, err
	}
	fold, err := s.foldOf(ctx, room, row)
	if err != nil || fold.Facts == nil || room.Spec.Repository == "" {
		return room, advice.Task{}, false, err
	}
	t := advice.Task{Facts: *fold.Facts, Steered: fold.MostSteered()}
	return room, t, s.startedBy(ctx, room, fold.Facts, p), nil
}

// adviceOf is what p sees under room's outcome: the question, or the one tip the task brought.
func (s *Server) adviceOf(ctx context.Context, room *v1alpha1.Room, t advice.Task, p authn.Principal) (roomAdvice, error) {
	verdict := advice.Judge(t)
	if verdict == advice.Nothing {
		return roomAdvice{}, nil
	}
	said, asked, err := s.Advice.AdviceAnswer(ctx, p.ID, room.Name)
	if err != nil {
		return roomAdvice{}, err
	}
	prefs, err := s.Advice.AdvicePrefs(ctx, p.ID)
	if err != nil {
		return roomAdvice{}, err
	}
	var out roomAdvice
	switch {
	case verdict == advice.Known:
		if !prefs.Ask {
			return out, nil
		}
		// Maku knows the answer, and keeps it so that a repository's repeated problems count this task: a
		// retried GET writes the same row. RecordAdviceRepository runs even when AnswerAdvice already
		// succeeded so a transient error recording the repository is retried on the next read. The tip is
		// computed on read; POST /api/advice/tips persists it once the user keeps or dismisses it.
		if said.Answer != advice.Stopped {
			if err := s.Advice.AnswerAdvice(ctx, p.ID, room.Name, advice.Stopped); err != nil {
				return out, err
			}
		}
		if err := s.Advice.RecordAdviceRepository(ctx, p.ID, room.Name, room.Spec.Repository); err != nil {
			return out, err
		}
		out.Answer = advice.Stopped
	case said.Answer == "":
		if !prefs.Ask {
			return out, nil
		}
		if !asked {
			first, err := s.Advice.AskAdvice(ctx, p.ID, room.Name) // ON CONFLICT DO NOTHING
			if err != nil {
				return out, err
			}
			if err := s.Advice.RecordAdviceRepository(ctx, p.ID, room.Name, room.Spec.Repository); err != nil {
				return out, err
			}
			if first {
				s.Metrics.AdviceAsked(ctx)
			}
		}
		out.Ask, out.Why = true, advice.Why(t)
		return out, nil
	default:
		out.Answer = said.Answer
	}
	if out.Answer == answerClosed || out.Answer == advice.Other || out.Answer == advice.Fine {
		return out, nil
	}
	tips, err := s.Advice.Tips(ctx, p.ID)
	if err != nil {
		return roomAdvice{}, err
	}
	repository := strings.ToLower(room.Spec.Repository)
	if said.Entry != "" { // one tip per task: this one, until the person uses or dismisses it
		for _, tip := range tips {
			if tip.Repository == repository && tip.Entry == said.Entry && tip.State == "open" {
				out.Tip = s.tipView(tip)
			}
		}
		return out, nil
	}
	var dismissed []string
	for _, tip := range tips {
		if tip.Repository == repository && tip.State == "dismissed" {
			dismissed = append(dismissed, tip.Entry)
		}
	}
	entry, ok := advice.Choose(s.AdviceEntries, out.Answer, t, dismissed)
	if !ok {
		return out, nil
	}
	if verdict == advice.Known {
		for _, existing := range tips {
			if existing.Repository == repository && existing.Entry == entry.ID && existing.RoomID == room.Name {
				if existing.State == "open" {
					out.Tip = s.tipView(existing)
				}
				return out, nil
			}
		}
		out.Tip = s.tipView(store.Tip{Principal: p.ID, Repository: repository, Entry: entry.ID, Pain: advice.Stopped, RoomID: room.Name, State: "open", Fresh: true, UpdatedAt: s.now()})
		return out, nil
	}
	tip := store.Tip{Principal: p.ID, Repository: repository, Entry: entry.ID, Pain: out.Answer, RoomID: room.Name, State: "open", Fresh: true, UpdatedAt: s.now()}
	changed, err := s.Advice.OfferTip(ctx, tip)
	if err != nil {
		return out, err
	}
	if changed {
		s.Metrics.AdviceTip(ctx, entry.ID, "offered")
	}
	out.Tip = s.tipView(tip)
	return out, nil
}

// tipView is tip with its entry's words; nil for an entry the install no longer offers.
func (s *Server) tipView(t store.Tip) *adviceTip {
	i := slices.IndexFunc(s.AdviceEntries, func(e advice.Entry) bool { return e.ID == t.Entry })
	if i < 0 {
		return nil
	}
	e := s.AdviceEntries[i]
	return &adviceTip{Repository: t.Repository, Entry: t.Entry, Pain: t.Pain, Line: e.Line, StartLine: startLine(t.Pain, e.Line), Insert: e.Insert, Source: e.Source,
		Room: t.RoomID, State: t.State, Kept: t.Kept, New: t.State == "open" && !t.Seen, At: t.UpdatedAt}
}

// chatShows reports whether a chat app may show room to the person it acts for: it serves the repository,
// and Lock 3 lets it name a private one.
func (s *Server) chatShows(cfg *ProviderConfig, sponsoredID string, room *v1alpha1.Room) bool {
	return s.sponsoredRepoAllowed(sponsoredID, room.Spec.Repository) && (room.Spec.DataClass == "public" || cfg.AllowPrivateRepos)
}

// adviceDM serves POST /api/rooms/{id}/advice/dm?user=<chat user>: whether the chat app sends the person this
// task's question as a private message now. Yes at most once a day for a person and once for a task, and not
// when they already met the question on the task's page.
func (s *Server) adviceDM(w http.ResponseWriter, r *http.Request) {
	p, chatCfg, sponsoredID, ok := s.adviceActor(w, r)
	if !ok {
		return
	}
	if chatCfg == nil {
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	room, t, mine, err := s.judged(ctx, r.PathValue("id"), p)
	if err != nil {
		http.Error(w, err.Error(), roomStatus(err))
		return
	}
	var out roomAdvice
	if mine && advice.Judge(t) == advice.Ask && s.chatShows(chatCfg, sponsoredID, room) {
		if out.Ask, err = s.Advice.ClaimAdviceDM(ctx, p.ID, room.Name, s.now()); err != nil {
			s.adviceDown(w, r, err)
			return
		}
	}
	if out.Ask {
		out.Why = advice.Why(t)
		s.Metrics.AdviceAsked(ctx)
	}
	writeJSON(w, out)
}

// roomAdviceRoute serves GET and POST /api/rooms/{id}/advice.
func (s *Server) roomAdviceRoute(w http.ResponseWriter, r *http.Request) {
	p, chatCfg, sponsoredID, ok := s.adviceActor(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	room, t, mine, err := s.judged(ctx, r.PathValue("id"), p)
	if err != nil {
		http.Error(w, err.Error(), roomStatus(err))
		return
	}
	if chatCfg != nil && !s.chatShows(chatCfg, sponsoredID, room) {
		if r.Method == http.MethodPost {
			http.Error(w, "not permitted", http.StatusForbidden)
			return
		}
		writeJSON(w, roomAdvice{})
		return
	}
	if r.Method == http.MethodPost {
		var in struct {
			Answer string `json:"answer"`
		}
		if !adviceBody(w, r, &in) {
			return
		}
		switch {
		case !mine || advice.Judge(t) != advice.Ask:
			http.Error(w, "not permitted", http.StatusForbidden)
			return
		case in.Answer != answerClosed && !slices.Contains(advice.Answers(), in.Answer):
			http.Error(w, "answer is off_course, not_done, hard_to_review, other, fine or closed", http.StatusBadRequest)
			return
		}
		if err := s.Advice.AnswerAdvice(ctx, p.ID, room.Name, in.Answer); err != nil {
			s.adviceDown(w, r, err)
			return
		}
		if err := s.Advice.RecordAdviceRepository(ctx, p.ID, room.Name, room.Spec.Repository); err != nil {
			s.adviceDown(w, r, err)
			return
		}
		s.Metrics.AdviceAnswered(ctx, in.Answer)
	}
	if !mine {
		writeJSON(w, roomAdvice{})
		return
	}
	out, err := s.adviceOf(ctx, room, t, p)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	writeJSON(w, out)
}

// adviceList serves GET /api/advice: the bell.
func (s *Server) adviceList(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	tips, err := s.Advice.Tips(ctx, p.ID)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	prefs, err := s.Advice.AdvicePrefs(ctx, p.ID)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	repeated, err := s.repeatedLines(ctx, p, tips)
	if err != nil { // the line is a pointer to a page: without it, the tips are still theirs
		s.log().WarnContext(ctx, "repeated problems unread", errAttr(err))
	}
	out := struct {
		Tips     []*adviceTip   `json:"tips"`
		Repeated []repeatedLine `json:"repeated"`
		Ask      bool           `json:"ask"`
		Start    bool           `json:"start"`
	}{Tips: []*adviceTip{}, Repeated: repeated, Ask: prefs.Ask, Start: prefs.Start}
	for _, t := range tips {
		if v := s.tipView(t); v != nil {
			v.AtStart = prefs.Start && t.AtStart()
			out.Tips = append(out.Tips, v)
		}
	}
	writeJSON(w, out)
}

// repeatedLine says in a person's bell that a problem their own tasks had repeats on a repository. What
// can be done about it is on that repository's Suggestions tab.
type repeatedLine struct {
	Repository string `json:"repository"`
	Entry      string `json:"entry"` // what POST /api/advice/tips hides
	Pain       string `json:"pain"`
	Count      int    `json:"count"`
	New        bool   `json:"new"`
}

// maxRepeatedLines keeps the bell short; a hidden line gives its place to the next.
const maxRepeatedLines = 3

// repeatedLines are p's, the most tasks first: the problems nobody sent, fixed or dismissed on a repository
// p still reads. A line is stored beside p's tips when it first shows, so that it is new once. It is
// never nil.
func (s *Server) repeatedLines(ctx context.Context, p authn.Principal, tips []store.Tip) ([]repeatedLine, error) {
	out := []repeatedLine{}
	pains, err := s.Advice.RecurringPains(ctx, p.ID, "", s.now().Add(-advice.FixWindow), advice.FixThreshold)
	if err != nil || len(pains) == 0 {
		return out, err
	}
	slices.SortStableFunc(pains, func(a, b store.RecurringPain) int { return b.Count - a.Count })
	repos := make([]string, 0, len(pains))
	for _, r := range pains {
		if !slices.Contains(repos, r.Repository) {
			repos = append(repos, r.Repository)
		}
	}
	fixes, err := s.Advice.AdviceFixes(ctx, repos)
	if err != nil {
		return out, err
	}
	for _, r := range pains {
		if len(out) == maxRepeatedLines {
			break
		}
		if slices.ContainsFunc(fixes, func(f store.AdviceFix) bool {
			return f.Repository == r.Repository && f.Pain == r.Pain && f.State != "open"
		}) {
			continue
		}
		line := store.Tip{Principal: p.ID, Repository: r.Repository, Entry: advice.RepeatedEntry(r.Pain), Pain: r.Pain}
		i := slices.IndexFunc(tips, func(t store.Tip) bool { return t.Repository == line.Repository && t.Entry == line.Entry })
		if i >= 0 && tips[i].State != "open" {
			continue
		}
		if read, _, _, err := s.skillRepoStanding(ctx, p, r.Repository); err != nil || !read {
			continue
		}
		if i < 0 {
			if _, err := s.Advice.OfferTip(ctx, line); err != nil {
				return out, err
			}
		}
		out = append(out, repeatedLine{Repository: r.Repository, Entry: line.Entry, Pain: r.Pain, Count: r.Count, New: i < 0 || !tips[i].Seen})
	}
	return out, nil
}

// adviceAct serves POST /api/advice/tips.
func (s *Server) adviceAct(w http.ResponseWriter, r *http.Request) {
	p, chatCfg, sponsoredID, ok := s.adviceActor(w, r)
	if !ok {
		return
	}
	var in struct {
		Repository string `json:"repository"`
		Entry      string `json:"entry"`
		Act        string `json:"act"`
		Room       string `json:"room,omitempty"`
	}
	if !adviceBody(w, r, &in) {
		return
	}
	if !slices.Contains([]string{"shown", "kept", "used", "dismissed"}, in.Act) || len(in.Repository) > 140 || len(in.Entry) > 40 || len(in.Room) > 8 {
		http.Error(w, "act is shown, kept, used or dismissed", http.StatusBadRequest)
		return
	}
	if advice.IsRepeatedEntry(in.Entry) && in.Act != "dismissed" {
		http.Error(w, "a repeated problem can only be dismissed", http.StatusBadRequest)
		return
	}
	if chatCfg != nil && !s.sponsoredRepoAllowed(sponsoredID, in.Repository) {
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	// The room comes first: a second stopped task moves the tip to itself, or its page would offer again
	// what the person just kept.
	var done bool
	var err error
	if !advice.IsRepeatedEntry(in.Entry) && in.Room != "" && (in.Act == "kept" || in.Act == "dismissed") {
		done, err = s.persistStoppedAct(ctx, p, in.Room, in.Repository, in.Entry, in.Act)
	}
	if err == nil && !done {
		done, err = s.Advice.ActOnTip(ctx, p.ID, in.Repository, in.Entry, in.Act)
	}
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	if !done {
		http.Error(w, "no such tip", http.StatusNotFound)
		return
	}
	s.Metrics.AdviceTip(ctx, in.Entry, in.Act)
	w.WriteHeader(http.StatusNoContent)
}

// persistStoppedAct materializes a read-only stopped tip when the user explicitly keeps or dismisses it.
func (s *Server) persistStoppedAct(ctx context.Context, p authn.Principal, roomID, repository, entryID, act string) (bool, error) {
	room, t, mine, err := s.judged(ctx, roomID, p)
	if err != nil || !mine || advice.Judge(t) != advice.Known || !strings.EqualFold(room.Spec.Repository, repository) {
		return false, nil
	}
	repo := strings.ToLower(room.Spec.Repository)
	tips, err := s.Advice.Tips(ctx, p.ID)
	if err != nil {
		return false, err
	}
	var dismissed []string
	for _, tip := range tips {
		if tip.Repository == repo && tip.State == "dismissed" {
			dismissed = append(dismissed, tip.Entry)
		}
	}
	chosen, ok := advice.Choose(s.AdviceEntries, advice.Stopped, t, dismissed)
	if !ok || chosen.ID != entryID {
		return false, nil
	}
	if err := s.Advice.AnswerAdvice(ctx, p.ID, room.Name, advice.Stopped); err != nil {
		return false, err
	}
	if err := s.Advice.RecordAdviceRepository(ctx, p.ID, room.Name, repo); err != nil {
		return false, err
	}
	changed, err := s.Advice.OfferTip(ctx, store.Tip{Principal: p.ID, Repository: repo, Entry: chosen.ID, Pain: advice.Stopped, RoomID: room.Name})
	if err != nil {
		return false, err
	}
	if changed {
		s.Metrics.AdviceTip(ctx, chosen.ID, "offered")
	}
	return s.Advice.ActOnTip(ctx, p.ID, repo, chosen.ID, act)
}

// adviceSeen serves POST /api/advice/seen: opening the bell clears the unread dot without changing updated_at.
func (s *Server) adviceSeen(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	if err := s.Advice.MarkTipsSeen(r.Context(), p.ID); err != nil {
		s.adviceDown(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adviceSwitches serves PUT /api/advice/switches {"ask"?, "start"?}: one left out stays as it is. A chat app
// turns the question off this way for the person who pressed Stop asking.
func (s *Server) adviceSwitches(w http.ResponseWriter, r *http.Request) {
	p, _, _, ok := s.adviceActor(w, r)
	if !ok {
		return
	}
	var in struct {
		Ask   *bool `json:"ask"`
		Start *bool `json:"start"`
	}
	if !adviceBody(w, r, &in) {
		return
	}
	if in.Ask == nil && in.Start == nil {
		http.Error(w, "ask or start is true or false", http.StatusBadRequest)
		return
	}
	if err := s.Advice.SetAdvicePrefs(r.Context(), p.ID, in.Ask, in.Start); err != nil {
		s.adviceDown(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func adviceBody(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	dec.DisallowUnknownFields()
	var extra struct{}
	if err := dec.Decode(into); err != nil || !errors.Is(dec.Decode(&extra), io.EOF) {
		http.Error(w, "the body is not what this route takes", http.StatusBadRequest)
		return false
	}
	return true
}

// adviceDown logs no answer and no person: only that the store failed.
func (s *Server) adviceDown(w http.ResponseWriter, r *http.Request, err error) {
	s.log().WarnContext(r.Context(), "recommendations unavailable", errAttr(err))
	http.Error(w, "recommendations unavailable", http.StatusServiceUnavailable)
}

// startTip is the tip p sees when they start on repository, counted as shown; nil when there is none. A
// failure costs the tip, never the start.
func (s *Server) startTip(ctx context.Context, p authn.Principal, repository string) *adviceTip {
	if s.Advice == nil || p.Sponsored || p.Kind != envelope.ActorHuman {
		return nil
	}
	prefs, err := s.Advice.AdvicePrefs(ctx, p.ID)
	if err != nil || !prefs.Start {
		return nil
	}
	tips, err := s.Advice.Tips(ctx, p.ID)
	if err != nil {
		return nil
	}
	repository = strings.ToLower(repository)
	slices.SortStableFunc(tips, func(a, b store.Tip) int { // the one they kept comes first
		switch {
		case a.Kept == b.Kept:
			return 0
		case a.Kept:
			return -1
		}
		return 1
	})
	for _, t := range tips {
		view := s.tipView(t)
		if t.Repository != repository || !t.AtStart() || view == nil {
			continue
		}
		if ok, err := s.Advice.ActOnTip(ctx, p.ID, repository, t.Entry, "shown"); err != nil || !ok {
			return nil
		}
		s.Metrics.AdviceTip(ctx, t.Entry, "shown")
		return view
	}
	return nil
}

var painWords = map[string]string{
	advice.OffCourse:    "went off course",
	advice.NotDone:      "was not really done",
	advice.HardToReview: "was hard to review",
	advice.Stopped:      "stopped before the end",
}

// startLine is an entry's line at the next start: that is now, so "Next time, " goes.
func startLine(pain, line string) string {
	if rest, ok := strings.CutPrefix(line, "Next time, "); ok && rest != "" {
		line = strings.ToUpper(rest[:1]) + rest[1:]
	}
	return "Last time this " + painWords[pain] + ". " + line
}

// startTipLine formats a tip for the MCP start form message, or "" without one.
func startTipLine(t *adviceTip) string {
	if t == nil {
		return ""
	}
	return "\n\n" + t.StartLine
}
