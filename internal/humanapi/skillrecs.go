// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/lessons"
	"github.com/Smana/maku/internal/skillrec"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

// RecommendationStore is what the Recommended section reads and writes; *store.Store implements it.
type RecommendationStore interface {
	ListLessons(ctx context.Context, repository string, states []lessons.State) ([]store.Lesson, error)
	TaskEvidenceCounts(ctx context.Context, repository, kind string, since time.Time, limit int) ([]store.EvidenceCount, error)
	SkillRoomUses(ctx context.Context, repository string, since time.Time) ([]store.RoomUseRow, error)
	SkillWindowUsage(ctx context.Context, repository string, since time.Time) (map[string]store.SkillUsage, error)
	RecDismissals(ctx context.Context, repository string) ([]store.RecDismissal, error)
	DismissRecommendation(ctx context.Context, d store.RecDismissal) error
	LatestRecCards(ctx context.Context, repository string, since time.Time) ([]store.RecCard, error)
}

var _ RecommendationStore = (*store.Store)(nil)

const (
	// maxRecLessons bounds the active lessons the rules read.
	maxRecLessons = 200
	// maxRecCIChecks bounds the failing checks the ci_check rule reads.
	maxRecCIChecks = 50
	// recModelWindow is how old a stored model card may be and still show.
	recModelWindow = 30 * 24 * time.Hour
	// maxRecEvidence is the schema's bound on a dismissal's evidence ids.
	maxRecEvidence = 64
)

// recKeyRE and recEvidenceRE are skill_rec_dismissals' CHECKs, refused here first with a sentence.
var (
	recKeyRE      = regexp.MustCompile(`^[a-z_]{1,20}:[A-Za-z0-9:._-]{1,80}$`)
	recEvidenceRE = regexp.MustCompile(`^(L-[1-9][0-9]{0,8}|room:[a-z2-7]{8}|skill:[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?|pass:[0-9]{1,18}:[1-5])$`)
)

type evidenceView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Href  string `json:"href,omitempty"`
}

// cardView is one card as the page reads it. Suggestion, Why and an evidence Label (a CI check's
// name) are data: the page escapes them.
type cardView struct {
	Key        string          `json:"key"`
	Rule       string          `json:"rule"`
	Suggestion string          `json:"suggestion"`
	Why        string          `json:"why,omitempty"`
	Skill      string          `json:"skill,omitempty"`
	Model      bool            `json:"model"`
	Removal    bool            `json:"removal"`
	At         *time.Time      `json:"at,omitempty"`
	Evidence   []evidenceView  `json:"evidence"`
	IDs        []string        `json:"ids"` // Card.Evidence(): what Dismiss sends back, so a dismissal matches
	Draft      *skillrec.Issue `json:"draft,omitempty"`
	Prompt     string          `json:"prompt,omitempty"`
}

// recommendations: GET /api/skills/recommendations?repo=owner/name
func (s *Server) recommendations(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() || s.Recommendations == nil {
		writeJSON(w, map[string]any{"enabled": false})
		return
	}
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	// A maintainer is who may stop a skill (write on GitHub, or the local operator under
	// human.mode local): the same standing drafts a card and dismisses it.
	viewer, ok := s.skillStanding(w, r, p, repo)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	cards, ok := s.cardsFor(ctx, w, p, repo)
	if !ok {
		return
	}
	maint := viewer.CanStop
	views := make([]cardView, 0, len(cards))
	for _, c := range cards {
		views = append(views, s.cardViewOf(c, repo, maint))
	}
	writeJSON(w, map[string]any{"enabled": true, "repository": repo, "viewer": map[string]bool{"maintainer": maint},
		"findMore": s.findMoreState(ctx, repo), "cards": views})
}

// findMoreState is the Find more button's state; until plan 4 Task 19 it is not configured.
func (s *Server) findMoreState(context.Context, string) map[string]any {
	return map[string]any{"configured": false}
}

// cardsFor reads the inputs and runs the rules; on a read failure it writes 503 and returns false.
func (s *Server) cardsFor(ctx context.Context, w http.ResponseWriter, p authn.Principal, repo string) ([]skillrec.Card, bool) {
	now := s.now()
	fail := func(what string, err error) ([]skillrec.Card, bool) {
		s.log().Warn("recommendations: read failed", "repository", repo, "what", what, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "recommendations_unavailable", "The recommendations could not be read right now; retry in a moment.")
		return nil, false
	}
	ls, err := s.Recommendations.ListLessons(ctx, repo, []lessons.State{lessons.Active})
	if err != nil {
		return fail("lessons", err)
	}
	in := skillrec.Inputs{Now: now, Lessons: s.eligibleLessons(ctx, repo, ls)}
	ci, err := s.Recommendations.TaskEvidenceCounts(ctx, repo, store.EvidenceCIFailure, now.Add(-skillrec.CIWindow), maxRecCIChecks)
	if err != nil {
		return fail("ci", err)
	}
	for _, c := range ci {
		in.CIFailures = append(in.CIFailures, skillrec.CIFailure{Check: c.Item, Count: c.Count, Rooms: c.Rooms})
	}
	if in.Skills, err = s.skillStates(ctx, p, repo, now); err != nil {
		return fail("skills", err)
	}
	rcs, err := s.Recommendations.LatestRecCards(ctx, repo, now.Add(-recModelWindow))
	if err != nil {
		return fail("model cards", err)
	}
	in.Model = modelCards(rcs, in.Lessons)
	rds, err := s.Recommendations.RecDismissals(ctx, repo)
	if err != nil {
		return fail("dismissals", err)
	}
	ds := make([]skillrec.Dismissal, 0, len(rds))
	for _, d := range rds {
		ds = append(ds, skillrec.Dismissal{Key: d.Key, Evidence: d.Evidence})
	}
	return skillrec.Visible(skillrec.Recommend(in), ds), true
}

// eligibleLessons is ls as the rules may read them: active, uncodified, at most maxRecLessons. An
// internal lesson stays only when the repository reads as non-public, marked Internal so its text
// is never quoted; an unreadable visibility counts as public (fail closed), as plan 3's skill
// request does (reconciler/skillrequest.go).
func (s *Server) eligibleLessons(ctx context.Context, repo string, ls []store.Lesson) []skillrec.Lesson {
	keepInternal := false
	if s.Visibility != nil {
		if public, err := s.Visibility.Public(ctx, repo); err == nil && !public {
			keepInternal = true
		}
	}
	var out []skillrec.Lesson
	for _, l := range ls {
		internal := l.DataClass == "internal"
		if l.State != lessons.Active || l.CodifyPR != nil || (internal && !keepInternal) {
			continue
		}
		if len(out) >= maxRecLessons {
			break
		}
		out = append(out, skillrec.Lesson{Number: l.Number, Class: l.Class, Paths: l.Paths, RecallCount: l.RecallCount,
			Internal: internal, Text: l.Text})
	}
	return out
}

// modelCards turns stored model cards into Cards: each lesson id resolved against eligible (so a
// card shows its lesson's text, and an id no longer eligible, or internal on a public repository, is
// dropped), room ids kept; a card left with no evidence is dropped.
func modelCards(rcs []store.RecCard, eligible []skillrec.Lesson) []skillrec.Card {
	byNum := map[int]skillrec.Lesson{}
	for _, l := range eligible {
		byNum[l.Number] = l
	}
	var out []skillrec.Card
	for _, rc := range rcs {
		c := skillrec.Card{Key: fmt.Sprintf("pass:%d:%d", rc.Pass, rc.Ordinal), Rule: skillrec.RuleModel, Suggestion: rc.Suggestion,
			Why: rc.Why, Pass: rc.Pass, Ordinal: rc.Ordinal, At: rc.At}
		for _, id := range rc.Evidence {
			if n, ok := strings.CutPrefix(id, "L-"); ok {
				num, err := strconv.Atoi(n)
				if l, found := byNum[num]; err == nil && found {
					c.Lessons = append(c.Lessons, l)
					c.ModelIDs = append(c.ModelIDs, id)
				}
			} else if room, ok := strings.CutPrefix(id, "room:"); ok && envelope.ValidID(room) {
				c.Rooms = append(c.Rooms, room)
				c.ModelIDs = append(c.ModelIDs, id)
			}
		}
		if len(c.ModelIDs) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// roomUses folds the store's rows; facts that do not decode count as not ended.
func roomUses(rows []store.RoomUseRow) []skillrec.RoomUse {
	out := make([]skillrec.RoomUse, 0, len(rows))
	for _, r := range rows {
		u := skillrec.RoomUse{Room: r.Room, Skill: r.Skill, Loaded: r.Loaded}
		var f envelope.TaskFacts
		if len(r.Facts) > 0 && json.Unmarshal(r.Facts, &f) == nil {
			u.Task = skillrec.FoldTask(f)
		}
		out = append(out, u)
	}
	return out
}

// usesBySkill is rows folded and grouped by skill name.
func usesBySkill(rows []store.RoomUseRow) map[string][]skillrec.RoomUse {
	by := map[string][]skillrec.RoomUse{}
	for _, u := range roomUses(rows) {
		by[u.Skill] = append(by[u.Skill], u)
	}
	return by
}

// skillStates joins the default branch's skills, their stops and their 60-day use for the removal
// rules. A listing the factory cannot give leaves no removal card, never an error: removal
// recommendations need the branch, the rest do not. Only valid skill names make a state, so a
// removal card's key and evidence carry a valid name only.
func (s *Server) skillStates(ctx context.Context, p authn.Principal, repo string, now time.Time) ([]skillrec.SkillState, error) {
	since := now.Add(-skillrec.RemovalWindow)
	win, err := s.Recommendations.SkillWindowUsage(ctx, repo, since)
	if err != nil {
		return nil, err
	}
	all, err := s.Skills.SkillUsage(ctx, repo)
	if err != nil {
		return nil, err
	}
	stops, err := s.Skills.StoppedSkills(ctx, repo)
	if err != nil {
		return nil, err
	}
	rows, err := s.Recommendations.SkillRoomUses(ctx, repo, since)
	if err != nil {
		return nil, err
	}
	tok, _, err := s.skillTokenFor(p)
	if err != nil {
		s.log().Warn("recommendations: no token to read the skills; no removal card", "repository", repo)
		return nil, nil
	}
	list, err := s.SkillCatalogue.Skills(ctx, tok, repo)
	if err != nil {
		s.log().Warn("recommendations: the skills listing is unread; no removal card", "repository", repo, "err", err)
		return nil, nil
	}
	by := usesBySkill(rows)
	var out []skillrec.SkillState
	for _, e := range list.Skills {
		if !skills.ValidName(e.Name) {
			continue
		}
		_, stopped := stops[e.Name]
		out = append(out, skillrec.SkillState{Name: e.Name, OnBranch: true, Stopped: stopped,
			Offers: win[e.Name].Offered, Loads: win[e.Name].Loaded, FirstOffer: all[e.Name].FirstOffered,
			Outcome: skillrec.OutcomeOf(by[e.Name])})
	}
	return out, nil
}

// skillLinkFor is web/src/skills.ts's skillLink: one skill's detail on the Skills tab.
func skillLinkFor(repo, name string) string {
	return "/learning?repo=" + url.QueryEscape(repo) + "&tab=skills&skill=" + url.QueryEscape(name)
}

// cardViewOf renders c for the page: evidence as ids, labels and links; the draft for maintainers
// only; the prompt for every reader.
func (s *Server) cardViewOf(c skillrec.Card, repo string, maintainer bool) cardView {
	v := cardView{Key: c.Key, Rule: string(c.Rule), Suggestion: c.Suggestion, Why: c.Why, Skill: c.Skill,
		Model: c.Rule == skillrec.RuleModel, Removal: c.Removal(), Evidence: []evidenceView{}, IDs: c.Evidence(),
		Prompt: skillrec.Prompt(c, repo)}
	if v.IDs == nil {
		v.IDs = []string{}
	}
	if !c.At.IsZero() {
		at := c.At
		v.At = &at
	}
	for _, l := range c.Lessons {
		id := fmt.Sprintf("L-%d", l.Number)
		v.Evidence = append(v.Evidence, evidenceView{ID: id, Label: id, Href: "/learning?repo=" + url.QueryEscape(repo) + "#" + id})
	}
	for _, r := range c.Rooms {
		v.Evidence = append(v.Evidence, evidenceView{ID: "room:" + r, Label: "Task " + r, Href: "/r/" + r})
	}
	if c.Check != "" {
		v.Evidence = append(v.Evidence, evidenceView{ID: "check", Label: "Check: " + c.Check})
	}
	if c.Skill != "" {
		v.Evidence = append(v.Evidence, evidenceView{ID: "skill:" + c.Skill, Label: c.Skill, Href: skillLinkFor(repo, c.Skill)})
	}
	if c.Outcome != nil {
		v.Evidence = append(v.Evidence, evidenceView{ID: "outcome", Label: c.Outcome.Line()})
	}
	if maintainer {
		if is, err := skillrec.Draft(c, s.PublicURL); err == nil {
			v.Draft = &is
		} else {
			// The rule only: a draft's refusal can echo the card's untrusted text.
			s.log().Warn("recommendations: draft refused", "repository", repo, "rule", string(c.Rule))
		}
	}
	return v
}

// dismissRecommendation: POST /api/skills/recommendations/dismiss {"repo","key","evidence"}
func (s *Server) dismissRecommendation(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() || s.Recommendations == nil {
		writeLessonError(w, http.StatusNotFound, "recommendations_disabled", "Recommendations need the factory; ask an operator to set the broker's factoryURL.")
		return
	}
	var in struct {
		Repo     string   `json:"repo"`
		Key      string   `json:"key"`
		Evidence []string `json:"evidence"`
	}
	if !decodeLessonJSON(w, r, &in) {
		return
	}
	if !validDismissal(in.Key, in.Evidence) {
		writeLessonError(w, http.StatusBadRequest, "bad_recommendation", "Dismiss a card as the page shows it.")
		return
	}
	if len(in.Repo) > 140 || !repositoryRE.MatchString(in.Repo) {
		writeLessonError(w, http.StatusBadRequest, "bad_repository", "Specify the repository as owner/name.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	// Stop's standing (write on GitHub, or the local operator under human.mode local).
	_, write, login, err := s.skillRepoStanding(ctx, p, in.Repo)
	switch {
	case err != nil:
		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return
	case !write:
		writeLessonError(w, http.StatusForbidden, "not_maintainer", "You need write access to this repository to dismiss its recommendations.")
		return
	}
	actor := login
	if actor == "" {
		actor = p.ID
	}
	if !validSkillActor(actor) {
		writeLessonError(w, http.StatusForbidden, "bad_actor", "Your account name cannot be recorded as the dismissal's actor; link a GitHub account and try again.")
		return
	}
	if err := s.Recommendations.DismissRecommendation(ctx, store.RecDismissal{Repository: in.Repo, Key: in.Key, Actor: actor, Evidence: in.Evidence}); err != nil {
		s.log().Warn("recommendations: dismissal failed", "repository", in.Repo)
		writeLessonError(w, http.StatusServiceUnavailable, "recommendations_unavailable", "The dismissal could not be saved right now; retry in a moment.")
		return
	}
	if s.Metrics != nil {
		s.Metrics.RecommendationDismissal(ctx, dismissalRule(in.Key))
	}
	writeJSON(w, map[string]bool{"dismissed": true})
}

// validDismissal is the key and evidence in the forms the schema accepts.
func validDismissal(key string, evidence []string) bool {
	if !recKeyRE.MatchString(key) || len(evidence) == 0 || len(evidence) > maxRecEvidence {
		return false
	}
	for _, id := range evidence {
		if !recEvidenceRE.MatchString(id) {
			return false
		}
	}
	return true
}

// dismissalRule is a key's rule: its prefix, a model card's pass:<id>:<n> counted as model. The
// metric closes the set.
func dismissalRule(key string) string {
	rule, _, _ := strings.Cut(key, ":")
	if rule == "pass" {
		return string(skillrec.RuleModel)
	}
	return rule
}
