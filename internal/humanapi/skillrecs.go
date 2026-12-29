// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/skillrec"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

// RecommendationStore is what the Recommended section reads and writes; *store.Store implements it.
type RecommendationStore interface {
	TaskEvidenceCounts(ctx context.Context, repository, kind string, since time.Time, limit int) ([]store.EvidenceCount, error)
	TaskEvidenceRooms(ctx context.Context, repository, kind string, items []string, since time.Time, perItem int) ([]store.EvidenceRoom, error)
	SkillOutcomes(ctx context.Context, repository string, since time.Time) (map[string]store.SkillOutcome, error)
	SkillWindowUsage(ctx context.Context, repository string, since time.Time) (map[string]store.SkillUsage, error)
	RecDismissals(ctx context.Context, repository string, since time.Time) ([]string, error)
	DismissRecommendation(ctx context.Context, d store.RecDismissal) error
	LatestRecCards(ctx context.Context, repository string, since time.Time) ([]store.RecCard, error)
}

var _ RecommendationStore = (*store.Store)(nil)

// TrustedSkillCatalogue reads the skills of the factory's skills.trustedSources (recommendations R14);
// runrequest.Factory implements it.
type TrustedSkillCatalogue interface {
	TrustedSkills(ctx context.Context, accessToken, repository string) (skills.TrustedListing, error)
}

var _ TrustedSkillCatalogue = runrequest.Factory{}

const (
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

// cardView is one card as the page reads it: Suggestion its title, Detail its second line. They,
// Why and an evidence Label (a CI check's name) are data: the page escapes them.
type cardView struct {
	Key        string               `json:"key"`
	Rule       string               `json:"rule"`
	Suggestion string               `json:"suggestion"`
	Detail     string               `json:"detail,omitempty"`
	Why        string               `json:"why,omitempty"`
	Skill      string               `json:"skill,omitempty"`
	Source     *skills.TrustedEntry `json:"source,omitempty"`
	Model      bool                 `json:"model"`
	Removal    bool                 `json:"removal"`
	At         *time.Time           `json:"at,omitempty"`
	Evidence   []evidenceView       `json:"evidence"`
	IDs        []string             `json:"ids"` // Card.Evidence(): what Dismiss sends back, for the record
	Draft      *skillrec.Issue      `json:"draft,omitempty"`
	Prompt     string               `json:"prompt,omitempty"`
}

// recommendations: GET /api/skills/recommendations?repo=owner/name
func (s *Server) recommendations(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.repoRateLimit(w, r, p) {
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
	shown := s.repoSpelling(ctx, p, repo)
	for _, c := range cards {
		views = append(views, s.cardViewOf(c, repo, shown, maint))
	}
	writeJSON(w, map[string]any{"enabled": true, "repository": repo, "viewer": map[string]bool{"maintainer": maint},
		"findMore": s.findMoreState(ctx, repo), "cards": views})
}

// findMoreState is the Find more button's state: whether it is configured, and when the
// repository's next pass may run while the last one is within the hour.
func (s *Server) findMoreState(ctx context.Context, repo string) map[string]any {
	out := map[string]any{"configured": s.findMoreOn()}
	if !s.findMoreOn() {
		return out
	}
	at, ok, err := s.RecPasses.LastRecPass(ctx, repo)
	if err != nil {
		s.log().Warn("recommendations: last pass unread", "repository", logSafe(repo), errAttr(err))
		return out
	}
	if next := at.Add(time.Hour); ok && next.After(s.now()) {
		out["nextAt"] = next.UTC()
	}
	return out
}

// cardsFor reads the inputs and runs the rules; on a read failure it writes 503 and returns false.
func (s *Server) cardsFor(ctx context.Context, w http.ResponseWriter, p authn.Principal, repo string) ([]skillrec.Card, bool) {
	cards, what, err := s.cardsForRepo(ctx, p, repo)
	if err != nil {
		s.log().Warn("recommendations: read failed", "repository", logSafe(repo), "what", what, errAttr(err))
		writeRepoError(w, http.StatusServiceUnavailable, "recommendations_unavailable", "The recommendations could not be read right now; retry in a moment.")
		return nil, false
	}
	return cards, true
}

// cardsForRepo reads repo's inputs and runs skillrec's rules without writing an HTTP response, so
// both /api/skills/recommendations and /api/advice/skills share the exact same evaluation.
func (s *Server) cardsForRepo(ctx context.Context, p authn.Principal, repo string) ([]skillrec.Card, string, error) {
	now := s.now()
	in := skillrec.Inputs{Now: now}
	ci, err := s.Recommendations.TaskEvidenceCounts(ctx, repo, store.EvidenceCIFailure, now.Add(-skillrec.CIWindow), maxRecCIChecks)
	if err != nil {
		return nil, "ci", err
	}
	runs := s.ciRuns(ctx, repo, ci, now)
	for _, c := range ci {
		in.CIFailures = append(in.CIFailures, skillrec.CIFailure{Check: c.Item, Count: c.Count, Rooms: c.Rooms, Runs: runs[c.Item]})
	}
	if in.Skills, err = s.skillStates(ctx, p, repo, now); err != nil {
		return nil, "skills", err
	}
	if in.Skills != nil { // unread, a trusted source could offer a skill the repository has
		in.Trusted = s.trustedSkills(ctx, p, repo, in.CIFailures)
	}
	rcs, err := s.Recommendations.LatestRecCards(ctx, repo, now.Add(-recModelWindow))
	if err != nil {
		return nil, "model cards", err
	}
	in.Model = modelCards(rcs)
	dismissed, err := s.Recommendations.RecDismissals(ctx, repo, now.Add(-advice.DismissedFor))
	if err != nil {
		return nil, "dismissals", err
	}
	return skillrec.Visible(skillrec.Recommend(in), dismissed), "", nil
}

// ciRuns is what the rooms recorded of each check in ci that can make a card: pull request,
// summary and changed directories (redacted again), newest first. A failed read leaves the cards without
// it, never an error: the counts alone still make them.
func (s *Server) ciRuns(ctx context.Context, repo string, ci []store.EvidenceCount, now time.Time) map[string][]skillrec.CIRun {
	var items []string
	for _, c := range ci {
		if c.Count >= skillrec.MinCIFailureRooms {
			items = append(items, c.Item)
		}
	}
	if len(items) == 0 {
		return nil
	}
	rows, err := s.Recommendations.TaskEvidenceRooms(ctx, repo, store.EvidenceCIFailure, items, now.Add(-skillrec.CIWindow), skillrec.MaxEvidenceRooms)
	if err != nil {
		s.log().Warn("recommendations: the failures' rooms are unread; cards keep their counts", "repository", logSafe(repo), errAttr(err))
		return nil
	}
	// The route dropped a flagged summary or path; a detector updated since may flag one it
	// stored: a summary is redacted, a path it changes is dropped.
	red := s.redactor()
	out := map[string][]skillrec.CIRun{}
	for _, r := range rows {
		paths := r.Paths
		if red != nil {
			if r.Detail != "" {
				r.Detail, _ = red.String(r.Detail)
			}
			paths = nil
			for _, p := range r.Paths {
				if q, _ := red.String(p); q == p {
					paths = append(paths, p)
				}
			}
		}
		out[r.Item] = append(out[r.Item], skillrec.CIRun{Room: r.Room, PR: r.PR, Summary: r.Detail, Paths: paths})
	}
	return out
}

// trustedSkills is the skills of the maintainers' trusted sources, asked for only when a check keeps
// failing. A failed read leaves the import cards out, never an error.
func (s *Server) trustedSkills(ctx context.Context, p authn.Principal, repo string, fs []skillrec.CIFailure) []skills.TrustedEntry {
	keeps := func(f skillrec.CIFailure) bool { return f.Count >= skillrec.MinCIFailureRooms }
	if s.TrustedSkills == nil || !slices.ContainsFunc(fs, keeps) {
		return nil
	}
	tok, _, err := s.skillTokenFor(p)
	if err == nil {
		var list skills.TrustedListing
		if list, err = s.TrustedSkills.TrustedSkills(ctx, tok, repo); err == nil {
			return list.Entries
		}
	}
	s.log().Warn("recommendations: the trusted skills are unread; no import card", "repository", logSafe(repo), errAttr(err))
	return nil
}

// repoSpelling is repo as the deployment spells it (the factory's served list, else intake's
// allow list): the store and the picker lower-case it, a prompt names it as its owner does. repo
// itself when neither names it.
func (s *Server) repoSpelling(ctx context.Context, p authn.Principal, repo string) string {
	if n, ok := s.repoSpellings(ctx, p)[strings.ToLower(repo)]; ok {
		return n
	}
	return repo
}

// repoSpellings maps each lower-cased repository the deployment names to its configured spelling.
func (s *Server) repoSpellings(ctx context.Context, p authn.Principal) map[string]string {
	var names []string
	if s.Catalogue != nil {
		if served, err := s.Catalogue.Repositories(ctx, p); err == nil {
			names = served
		}
	}
	if s.Intake != nil {
		for r, on := range s.Intake.Allow {
			if on {
				names = append(names, r)
			}
		}
	}
	out := make(map[string]string, len(names))
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			if _, ok := out[strings.ToLower(n)]; !ok {
				out[strings.ToLower(n)] = n
			}
		}
	}
	return out
}

// modelCards turns stored model cards into Cards: room ids kept; a card left with no evidence is
// dropped.
func modelCards(rcs []store.RecCard) []skillrec.Card {
	var out []skillrec.Card
	for _, rc := range rcs {
		c := skillrec.Card{Key: fmt.Sprintf("pass:%d:%d", rc.Pass, rc.Ordinal), Rule: skillrec.RuleModel, Suggestion: rc.Suggestion,
			Why: rc.Why, Pass: rc.Pass, Ordinal: rc.Ordinal, At: rc.At}
		for _, id := range rc.Evidence {
			if room, ok := strings.CutPrefix(id, "room:"); ok && envelope.ValidID(room) {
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

// outcomeOf is the store's counts as the rules and the outcome line read them.
func outcomeOf(o store.SkillOutcome) skillrec.Outcome {
	return skillrec.Outcome{Loaded: skillrec.Group(o.Loaded), NotLoaded: skillrec.Group(o.NotLoaded)}
}

// skillStates joins the default branch's skills, their stops and their 60-day use for the removal
// rules. A listing the factory cannot give leaves no removal card, never an error: removal
// recommendations need the branch, the rest do not: nil then, and never when it was read. Only valid
// skill names make a state, so a removal card's key and evidence carry a valid name only.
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
	outcomes, err := s.Recommendations.SkillOutcomes(ctx, repo, since)
	if err != nil {
		return nil, err
	}
	tok, _, err := s.skillTokenFor(p)
	if err != nil {
		s.log().Warn("recommendations: no token to read the skills; no removal card", "repository", logSafe(repo))
		return nil, nil
	}
	list, err := s.SkillCatalogue.Skills(ctx, tok, repo)
	if err != nil {
		s.log().Warn("recommendations: the skills listing is unread; no removal card", "repository", logSafe(repo), errAttr(err))
		return nil, nil
	}
	out := make([]skillrec.SkillState, 0, len(list.Skills))
	for _, e := range list.Skills {
		if !skills.ValidName(e.Name) {
			continue
		}
		_, stopped := stops[e.Name]
		out = append(out, skillrec.SkillState{Name: e.Name, OnBranch: true, Stopped: stopped,
			Offers: win[e.Name].Offered, Loads: win[e.Name].Loaded, FirstOffer: all[e.Name].FirstOffered,
			Outcome: outcomeOf(outcomes[e.Name])})
	}
	return out, nil
}

// skillLinkFor is web/src/skills.ts's skillLink: one skill's detail on the Skills tab.
func skillLinkFor(repo, name string) string {
	return "/policies/" + repo + "?tab=skills&skill=" + url.QueryEscape(name)
}

// cardViewOf renders c for the page: evidence as ids, labels and links; the draft for maintainers
// only; the prompt for every reader. The prompt and the draft name the repository as shown.
func (s *Server) cardViewOf(c skillrec.Card, repo, shown string, maintainer bool) cardView {
	v := cardView{Key: c.Key, Rule: string(c.Rule), Suggestion: c.Suggestion, Detail: c.Detail, Why: c.Why, Skill: c.Skill,
		Source: c.Source, Model: c.Rule == skillrec.RuleModel, Removal: c.Removal(), Evidence: []evidenceView{}, IDs: c.Evidence(),
		Prompt: skillrec.Prompt(c, shown, s.PublicURL)}
	if v.IDs == nil {
		v.IDs = []string{}
	}
	if !c.At.IsZero() {
		at := c.At
		v.At = &at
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
		v.Evidence = append(v.Evidence, evidenceView{ID: "outcome", Label: c.Outcome.Line(skillrec.RemovalWindow)})
	}
	if maintainer {
		if is, err := skillrec.Draft(c, shown, s.PublicURL); err == nil {
			v.Draft = &is
		} else {
			// The rule only: a draft's refusal can echo the card's untrusted text.
			s.log().Warn("recommendations: draft refused", "repository", logSafe(repo), "rule", string(c.Rule))
		}
	}
	return v
}

// dismissRecommendation: POST /api/skills/recommendations/dismiss {"repo","key","evidence"}
func (s *Server) dismissRecommendation(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.repoRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() || s.Recommendations == nil {
		writeRepoError(w, http.StatusNotFound, "recommendations_disabled", "Recommendations need the factory; ask an operator to set the broker's factoryURL.")
		return
	}
	var in struct {
		Repo     string   `json:"repo"`
		Key      string   `json:"key"`
		Evidence []string `json:"evidence"`
	}
	if !decodeRepoJSON(w, r, &in) {
		return
	}
	if !validDismissal(in.Key, in.Evidence) {
		writeRepoError(w, http.StatusBadRequest, "bad_recommendation", "Dismiss a card as the page shows it.")
		return
	}
	if len(in.Repo) > 140 || !repositoryRE.MatchString(in.Repo) {
		writeRepoError(w, http.StatusBadRequest, "bad_repository", "Specify the repository as owner/name.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	// Stop's standing (write on GitHub, or the local operator under human.mode local).
	_, write, login, err := s.skillRepoStanding(ctx, p, in.Repo)
	switch {
	case err != nil:
		writeRepoError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return
	case !write:
		writeRepoError(w, http.StatusForbidden, "not_maintainer", "You need write access to this repository to dismiss its recommendations.")
		return
	}
	actor := login
	if actor == "" {
		actor = p.ID
	}
	if !validSkillActor(actor) {
		writeRepoError(w, http.StatusForbidden, "bad_actor", "Your account name cannot be recorded as the dismissal's actor; link a GitHub account and try again.")
		return
	}
	if err := s.Recommendations.DismissRecommendation(ctx, store.RecDismissal{Repository: in.Repo, Key: in.Key, Actor: actor, Evidence: in.Evidence}); err != nil {
		s.log().Warn("recommendations: dismissal failed", "repository", logSafe(in.Repo), errAttr(err))
		writeRepoError(w, http.StatusServiceUnavailable, "recommendations_unavailable", "The dismissal could not be saved right now; retry in a moment.")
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

// FindMore is Find more's model routes (D40): Model for public repositories, Internal (nil:
// refused) for the rest, and the daily cap over every repository. Visibility is the server's own
// read (Server.Visibility).
type FindMore struct {
	Model    *skillrec.Model
	Internal *skillrec.Model
	Daily    int
}

// RecPasses is Find more's store: passes, their results, and the verdicts it reads.
type RecPasses interface {
	BeginRecPass(ctx context.Context, repository, actor string, daily int, now time.Time) (int64, time.Time, error)
	FinishRecPass(ctx context.Context, passID int64, outcome string, promptTokens, completionTokens int, cards []store.RecCard) error
	LastRecPass(ctx context.Context, repository string) (time.Time, bool, error)
	RecentVerdicts(ctx context.Context, repository string, since time.Time, limit int) ([]store.VerdictRow, error)
}

var _ RecPasses = (*store.Store)(nil)

const (
	// findMoreDeadline bounds the whole request: the model's 30 s and the reads around it.
	findMoreDeadline = 30*time.Second + routeTimeout
	// findMoreFinishTimeout bounds recording a pass's result once the request's context is gone.
	findMoreFinishTimeout = 5 * time.Second
	// findMoreWindow is how far back a pass reads.
	findMoreWindow = 90 * 24 * time.Hour
	// Find more's read bounds: verdicts, failing checks, changed directories.
	maxFindMoreVerdicts = 50
	maxFindMoreChecks   = 50
	maxFindMorePaths    = 100
)

// findMoreOn reports whether every part Find more needs is set, the redactor included: nothing is
// sent to a model unredacted.
func (s *Server) findMoreOn() bool {
	return s.skillsEnabled() && s.Recommendations != nil && s.FindMore != nil && s.FindMore.Model != nil &&
		s.RecPasses != nil && s.redactor() != nil
}

// writeStatusJSON writes v as a JSON body with status.
func writeStatusJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// findMore: POST /api/skills/recommendations/find-more {"repo":"owner/name"}. A maintainer (Stop's
// standing, as Dismiss) runs one bounded model pass over the repository's recent work, at most one
// per repository per hour and FindMore.Daily over every repository a UTC day; a repository with no
// recent evidence answers empty without consuming the global daily quota or calling the model.
// The model's text is stored and answered as data only: never logged, counted or put in an error.
func (s *Server) findMore(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.repoRateLimit(w, r, p) {
		return
	}
	if !s.findMoreOn() {
		writeRepoError(w, http.StatusNotFound, "find_more_off", "Find more needs human.skillRecommendations in the broker's config.")
		return
	}
	var in struct {
		Repo string `json:"repo"`
	}
	if !decodeRepoJSON(w, r, &in) {
		return
	}
	if len(in.Repo) > 140 || !repositoryRE.MatchString(in.Repo) {
		writeRepoError(w, http.StatusBadRequest, "bad_repository", "Specify the repository as owner/name.")
		return
	}
	// The model's deadline and the reads around it outlast the server's per-route write deadline.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(findMoreDeadline))
	ctx, cancel := context.WithTimeout(r.Context(), findMoreDeadline)
	defer cancel()
	_, write, login, err := s.skillRepoStanding(ctx, p, in.Repo)
	switch {
	case err != nil:
		writeRepoError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return
	case !write:
		writeRepoError(w, http.StatusForbidden, "not_maintainer", "Only a maintainer of this repository may run Find more.")
		return
	}
	actor := login
	if actor == "" {
		actor = p.ID
	}
	if !validSkillActor(actor) {
		writeRepoError(w, http.StatusForbidden, "bad_actor", "Your account name cannot be recorded as the pass's actor; link a GitHub account and try again.")
		return
	}
	model := s.FindMore.Model
	public := false // no visibility read: treat as non-public (fail closed)
	if s.Visibility != nil {
		v, err := s.Visibility.Public(ctx, in.Repo)
		if err != nil {
			writeRepoError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "The repository's visibility could not be read; retry in a moment.")
			return
		}
		public = v
	}
	if !public {
		if model = s.FindMore.Internal; model == nil {
			s.countPass(ctx, "private")
			writeStatusJSON(w, http.StatusForbidden, map[string]any{"outcome": "private",
				"message": "Find more needs the internal model route for a private repository."})
			return
		}
	}
	red := s.redactString
	// Read evidence before reserving a pass so an empty or unserved repository cannot exhaust the
	// deployment-wide daily pass quota for other repositories.
	mi, empty, err := s.findMoreEvidence(ctx, in.Repo, red)
	switch {
	case err != nil:
		s.log().Warn("find more: read failed", "repository", logSafe(in.Repo), errAttr(err))
		s.countPass(ctx, "unavailable")
		writeStatusJSON(w, http.StatusServiceUnavailable, map[string]any{"outcome": "unavailable", "cards": []cardView{}})
		return
	case empty:
		s.countPass(ctx, "empty")
		s.log().Info("find more", "repository", logSafe(in.Repo), "outcome", "empty")
		writeStatusJSON(w, http.StatusOK, map[string]any{"outcome": "empty", "cards": []cardView{}})
		return
	}
	passID, next, err := s.RecPasses.BeginRecPass(ctx, in.Repo, actor, s.FindMore.Daily, s.now())
	switch {
	case errors.Is(err, store.ErrRecPassRate):
		s.countPass(ctx, "rate_limited")
		writeStatusJSON(w, http.StatusTooManyRequests, map[string]any{"outcome": "rate_limited", "nextAt": next.UTC(),
			"message": "One pass per repository per hour, and a daily cap over all of them; the next is possible at " +
				next.UTC().Format("15:04") + " UTC."})
		return
	case err != nil:
		s.log().Warn("find more: begin failed", "repository", logSafe(in.Repo), errAttr(err))
		writeRepoError(w, http.StatusServiceUnavailable, "recommendations_unavailable", "Find more could not start right now; retry in a moment.")
		return
	}
	mi.Skills = s.findMoreSkills(ctx, p, in.Repo, red)
	body, ids := skillrec.BuildInput(mi)
	cards, use, err := model.Suggest(ctx, body, ids, red)
	outcome := passOutcome(err, len(cards))
	stored := make([]store.RecCard, 0, len(cards))
	at := s.now()
	for _, c := range cards {
		stored = append(stored, store.RecCard{Pass: passID, Ordinal: c.Ordinal, Suggestion: c.Suggestion, Why: c.Why, Evidence: c.ModelIDs, At: at})
	}
	// The pass's record outlives a caller who left, within its own bound.
	fctx, fcancel := context.WithTimeout(context.WithoutCancel(ctx), findMoreFinishTimeout)
	defer fcancel()
	if ferr := s.RecPasses.FinishRecPass(fctx, passID, outcome, use.PromptTokens, use.CompletionTokens, stored); ferr != nil {
		s.log().Warn("find more: finish failed", "repository", logSafe(in.Repo), "pass", passID, errAttr(ferr))
	}
	s.countPass(ctx, outcome)
	if s.Metrics != nil {
		s.Metrics.RecommendationTokens(ctx, use.PromptTokens, use.CompletionTokens)
	}
	s.log().Info("find more", "repository", logSafe(in.Repo), "pass", passID, "outcome", outcome,
		"prompt_tokens", use.PromptTokens, "completion_tokens", use.CompletionTokens)
	status := map[string]int{"ok": http.StatusOK, "empty": http.StatusOK, "timeout": http.StatusGatewayTimeout,
		"invalid": http.StatusBadGateway, "unavailable": http.StatusServiceUnavailable}[outcome]
	views := []cardView{}
	for _, c := range modelCards(stored) { // the same evidence the next GET shows
		views = append(views, s.cardViewOf(c, in.Repo, s.repoSpelling(ctx, p, in.Repo), true))
	}
	writeStatusJSON(w, status, map[string]any{"outcome": outcome, "cards": views})
}

// redactString is x through the broker's redactor; findMoreOn holds it set.
func (s *Server) redactString(x string) string {
	y, _ := s.redactor().String(x)
	return y
}

func (s *Server) countPass(ctx context.Context, outcome string) {
	if s.Metrics != nil {
		s.Metrics.RecommendationPass(ctx, outcome)
	}
}

// passOutcome maps Suggest's result to the stored outcome.
func passOutcome(err error, n int) string {
	switch {
	case errors.Is(err, skillrec.ErrModelTimeout):
		return "timeout"
	case errors.Is(err, skillrec.ErrModelInvalid):
		return "invalid"
	case err != nil:
		return "unavailable"
	case n == 0:
		return "empty"
	}
	return "ok"
}

// findMoreEvidence reads repo's last 90 days for a pass: the reviewers' verdicts, the failing
// checks and the changed directories. Every string goes through red; empty is no verdict, check or
// directory to read.
func (s *Server) findMoreEvidence(ctx context.Context, repo string, red func(string) string) (
	in skillrec.ModelInput, empty bool, err error) {
	since := s.now().Add(-findMoreWindow)
	vs, err := s.RecPasses.RecentVerdicts(ctx, repo, since, maxFindMoreVerdicts)
	if err != nil {
		return skillrec.ModelInput{}, false, fmt.Errorf("verdicts: %w", err)
	}
	for _, v := range vs {
		in.Verdicts = append(in.Verdicts, skillrec.ModelVerdict{Room: v.Room, Verdict: red(v.Verdict), Text: red(v.Text)})
	}
	counts := func(kind string, limit int) ([]skillrec.ModelCount, error) {
		cs, err := s.Recommendations.TaskEvidenceCounts(ctx, repo, kind, since, limit)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", kind, err)
		}
		out := make([]skillrec.ModelCount, 0, len(cs))
		for _, c := range cs {
			out = append(out, skillrec.ModelCount{Item: red(c.Item), Count: c.Count, Rooms: c.Rooms})
		}
		return out, nil
	}
	if in.Checks, err = counts(store.EvidenceCIFailure, maxFindMoreChecks); err != nil {
		return skillrec.ModelInput{}, false, err
	}
	if in.Paths, err = counts(store.EvidenceChangedPath, maxFindMorePaths); err != nil {
		return skillrec.ModelInput{}, false, err
	}
	if len(in.Verdicts) == 0 && len(in.Checks) == 0 && len(in.Paths) == 0 {
		return skillrec.ModelInput{}, true, nil
	}
	return in, false, nil
}

// findMoreSkills is the default branch's skills, names and descriptions, so a pass suggests none
// twice; unreadable, none.
func (s *Server) findMoreSkills(ctx context.Context, p authn.Principal, repo string, red func(string) string) []skillrec.ModelSkill {
	tok, _, err := s.skillTokenFor(p)
	if err != nil {
		s.log().Warn("find more: no token to read the skills; none sent", "repository", logSafe(repo))
		return nil
	}
	list, err := s.SkillCatalogue.Skills(ctx, tok, repo)
	if err != nil {
		s.log().Warn("find more: the skills listing is unread; none sent", "repository", logSafe(repo), errAttr(err))
		return nil
	}
	var out []skillrec.ModelSkill
	for _, e := range list.Skills {
		if skills.ValidName(e.Name) {
			out = append(out, skillrec.ModelSkill{Name: e.Name, Description: red(e.Description)})
		}
	}
	return out
}
