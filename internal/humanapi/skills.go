// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/skillrec"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

const (
	// maxSkillLoadRuns bounds the runs the detail view lists (SkillLoadRuns passes it to LIMIT).
	maxSkillLoadRuns = 50
	// maxSkillReason and maxSkillActor are the store's CHECKs on skill_stop_actions, refused here
	// first with a sentence.
	maxSkillReason = 500
	maxSkillActor  = 128
)

// validSkillActor is the store's actor CHECK: 1 to 128 characters.
func validSkillActor(actor string) bool {
	n := utf8.RuneCountInString(actor)
	return n >= 1 && n <= maxSkillActor
}

// SkillStore is the store's run-skill stop and bookkeeping as the human API reads and writes them;
// *store.Store implements it.
type SkillStore interface {
	ActOnSkill(ctx context.Context, a store.SkillStopAction) (store.SkillStop, error)
	StoppedSkills(ctx context.Context, repository string) (map[string]store.SkillStop, error)
	SkillStopHistory(ctx context.Context, repository, name string) ([]store.SkillStopHistoryEntry, error)
	SkillUsage(ctx context.Context, repository string) (map[string]store.SkillUsage, error)
	SkillLoadRuns(ctx context.Context, repository, name string, limit int) ([]store.SkillLoadRun, error)
	RoomSkills(ctx context.Context, roomID string) ([]store.RoomSkillRun, error)
}

var _ SkillStore = (*store.Store)(nil)

// SkillCatalogue reads a repository's marked run skills on its default branch through the factory,
// with the caller's own token, or the broker's under human.mode local (D33); runrequest.Factory
// implements it.
type SkillCatalogue interface {
	Skills(ctx context.Context, accessToken, repository string) (skills.Listing, error)
	Skill(ctx context.Context, accessToken, repository, name string) (skills.ListedSkill, error)
}

var _ SkillCatalogue = runrequest.Factory{}

type skillViewer struct {
	CanStop   bool `json:"canStop"`
	CanResume bool `json:"canResume"`
}

type skillFileView struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type skillView struct {
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Roles           []string          `json:"roles"`
	State           string            `json:"state"`
	Refusal         string            `json:"refusal,omitempty"`
	OverLimit       []string          `json:"overLimit,omitempty"`
	StoppedBy       string            `json:"stoppedBy,omitempty"`
	StoppedAt       *time.Time        `json:"stoppedAt,omitempty"`
	StopReason      string            `json:"stopReason,omitempty"`
	Source          map[string]string `json:"source,omitempty"`
	OnDefaultBranch bool              `json:"onDefaultBranch"`
	SkillMDSize     int64             `json:"skillMDSize"`
	FileCount       int               `json:"fileCount"`
	Files           []skillFileView   `json:"files"`
	Offered         int               `json:"offered"`
	Loaded          int               `json:"loaded"`
	LastLoad        *time.Time        `json:"lastLoad"`
	NeverLoaded     bool              `json:"neverLoaded"`
	// Outcome is skillrec's 30-day outcome line, counts only (D41); empty without a recommendation
	// store, for a skill off the default branch, or when the uses could not be read.
	Outcome string `json:"outcome,omitempty"`
}

func (s *Server) skillsEnabled() bool { return s.Skills != nil && s.SkillCatalogue != nil }

// skillViewFor joins one skill of the default branch (or, onBranch false, a stopped name no longer
// there) with its stop and its bookkeeping. A refusal is the branch's validation, else the
// broker's at the last pin (secret_found).
func skillViewFor(e skills.Listed, onBranch bool, stop *store.SkillStop, u store.SkillUsage, now time.Time) skillView {
	roles := e.Roles
	if roles == nil {
		roles = []string{}
	}
	v := skillView{Name: e.Name, Description: e.Description, Roles: roles, State: "offered", OverLimit: e.OverLimit,
		Source: e.Source, OnDefaultBranch: onBranch, SkillMDSize: e.SkillMDSize, Files: []skillFileView{},
		Offered: u.Offered, Loaded: u.Loaded, LastLoad: u.LastLoad, NeverLoaded: store.NeverLoaded(u, now)}
	if onBranch {
		v.FileCount = len(e.Files) + 1
	}
	for _, f := range e.Files {
		v.Files = append(v.Files, skillFileView{Path: f.Path, Size: f.Size})
	}
	switch {
	case e.Refusal != "":
		v.State, v.Refusal = "refused", e.Refusal
	case u.LastRefusal != "":
		v.State, v.Refusal = "refused", u.LastRefusal
	}
	if stop != nil {
		at := stop.UpdatedAt
		v.State, v.StoppedBy, v.StoppedAt, v.StopReason = "stopped", stop.By, &at, stop.Reason
	}
	return v
}

func stopFor(stops map[string]store.SkillStop, name string) *store.SkillStop {
	if st, ok := stops[name]; ok {
		return &st
	}
	return nil
}

// notOnFactory reports the factory's 404: a repository it does not serve, or a skill not on the
// default branch.
func notOnFactory(err error) bool {
	var ref runrequest.ErrRefused
	return errors.As(err, &ref) && ref.Status == http.StatusNotFound
}

// notHumanToFactory reports the factory refusing the caller's token: none to forward (a session
// without one), or a principal its skills routes do not serve (human_only, not_permitted).
func notHumanToFactory(err error) bool {
	var ref runrequest.ErrRefused
	return errors.Is(err, runrequest.ErrForbidden) ||
		(errors.As(err, &ref) && (ref.Status == http.StatusUnauthorized || ref.Status == http.StatusForbidden))
}

const notHumanMessage = "Sign in to the rooms UI as yourself to read a repository's skills."

// localSkillsMessage is D33's refusal: a local-mode broker reads the catalogue with its factory
// token, which either side has not been configured for.
const localSkillsMessage = "Skills under human.mode local need the broker's factory token: set the maku chart's " +
	"broker.hardening.forgeRead.audience to agent-factory, and the factory's `api.systemIssuerMode: tokenreview` " +
	"(or `api.systemIssuer` and `api.systemJWKS`) with the broker's ServiceAccount mapped to system:broker in api.systemPrincipals."

// LocalSkillReads is how a local-mode broker reads the skills catalogue and the served repository
// list (D33): with its own system
// token for the factory's audience, the file forge_read posts with (roomTools.forgeReadTokenFile),
// re-read at each call so the kubelet's rotation reaches it. An empty TokenFile is none configured.
type LocalSkillReads struct {
	TokenFile string
}

// errLocalTokenUnconfigured is a local-mode broker with no factory token configured (D33).
var errLocalTokenUnconfigured = errors.New("no broker factory token configured")

// localOperator reports p is the one unsponsored local human under human.mode local (D33): local
// sign-in refuses remote browsers, so it is the cluster's operator.
func (s *Server) localOperator(p authn.Principal) bool {
	return s.LocalSkills != nil && p.ID == authn.LocalPrincipal && p.Kind == envelope.ActorHuman && !p.Sponsored
}

// localSystemRead reports whether p's factory reads use the broker's system token (D33): the local
// operator, carrying no token of its own.
func (s *Server) localSystemRead(p authn.Principal) bool {
	return s.localOperator(p) && p.AccessToken == ""
}

// skillRepoStanding is repoStanding for the Skills tab: the local operator under human.mode local
// reads, stops and resumes every repository's skills without a GitHub account link (D33); every
// other caller is held to GitHub, as everywhere else. Only the skills routes widen it.
func (s *Server) skillRepoStanding(ctx context.Context, p authn.Principal, repository string) (read, write bool, login string, err error) {
	if s.localOperator(p) {
		return true, true, "", nil
	}
	return s.repoStanding(ctx, p, repository)
}

// localSystemToken is the broker's factory token, re-read from LocalSkills.TokenFile at each call:
// errLocalTokenUnconfigured when none is configured, another error when it cannot be read.
func (s *Server) localSystemToken() (string, error) {
	if s.LocalSkills.TokenFile == "" {
		return "", errLocalTokenUnconfigured
	}
	b, err := os.ReadFile(filepath.Clean(s.LocalSkills.TokenFile))
	if err != nil {
		return "", fmt.Errorf("read the broker's factory token: %w", err)
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", errors.New("the broker's factory token is empty")
	}
	return tok, nil
}

// skillTokenFor is the token the factory's skills routes are read with: the caller's own, or, for
// the local human under human.mode local, the broker's system token. system reports the latter. An
// error is errLocalTokenUnconfigured, or the system token being unreadable.
func (s *Server) skillTokenFor(p authn.Principal) (tok string, system bool, err error) {
	if !s.localSystemRead(p) {
		return p.AccessToken, false, nil
	}
	tok, err = s.localSystemToken()
	return tok, true, err
}

// skillToken is skillTokenFor that writes the refusal and returns ok=false when there is no token
// to read with.
func (s *Server) skillToken(w http.ResponseWriter, p authn.Principal) (tok string, system, ok bool) {
	tok, system, err := s.skillTokenFor(p)
	switch {
	case errors.Is(err, errLocalTokenUnconfigured):
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unconfigured", localSkillsMessage)
		return "", system, false
	case err != nil:
		s.log().Warn("skills: the broker's factory token is unreadable", errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The broker's factory token could not be read right now; retry in a moment.")
		return "", system, false
	}
	return tok, system, true
}

// writeNotHuman is the factory refusing the token: the human's, who must sign in as themselves, or
// the broker's, whose system path is not configured (D33).
func writeNotHuman(w http.ResponseWriter, system bool, err error) {
	var ref runrequest.ErrRefused
	if system && errors.As(err, &ref) && ref.Status == http.StatusUnauthorized {
		// The factory could not vouch for the token at all (its issuer mode, or its Kubernetes API).
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The factory did not accept the broker's token; "+
			"check the factory's api.systemIssuerMode and api.systemPrincipals, and that it can reach the Kubernetes API.")
		return
	}
	if system {
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unconfigured", localSkillsMessage)
		return
	}
	writeLessonError(w, http.StatusForbidden, "human_only", notHumanMessage)
}

// skillStanding checks repo's shape and that the caller reads it, and says whether they may stop.
// It writes the refusal and returns ok=false when they may not read it.
func (s *Server) skillStanding(w http.ResponseWriter, r *http.Request, p authn.Principal, repo string) (skillViewer, bool) {
	if len(repo) > 140 || !repositoryRE.MatchString(repo) {
		writeLessonError(w, http.StatusBadRequest, "bad_repository", "Specify the repository as owner/name.")
		return skillViewer{}, false
	}
	read, write, _, err := s.skillRepoStanding(r.Context(), p, repo)
	switch {
	case err != nil:
		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return skillViewer{}, false
	case !read:
		writeLessonError(w, http.StatusForbidden, "not_permitted", fmt.Sprintf("You need read access to %s to see its skills.", repo))
		return skillViewer{}, false
	}
	return skillViewer{CanStop: write, CanResume: write}, true
}

// skillBookkeeping is repo's stops and usage, or a written refusal and ok=false.
func (s *Server) skillBookkeeping(ctx context.Context, w http.ResponseWriter, repo string) (map[string]store.SkillStop, map[string]store.SkillUsage, bool) {
	stops, err := s.Skills.StoppedSkills(ctx, repo)
	if err != nil {
		s.log().Warn("stopped skills failed", "repository", logSafe(repo), errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skills' state could not be read right now; retry in a moment.")
		return nil, nil, false
	}
	usage, err := s.Skills.SkillUsage(ctx, repo)
	if err != nil {
		s.log().Warn("skill usage failed", "repository", logSafe(repo), errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skills' use could not be read right now; retry in a moment.")
		return nil, nil, false
	}
	return stops, usage, true
}

// outcomeUses is repo's outcome counts over skillrec.OutcomeWindow, by skill, for the outcome
// line; ok=false without a recommendation store or when they cannot be read, which leaves the lines
// out and the page whole.
func (s *Server) outcomeUses(ctx context.Context, repo string, now time.Time) (map[string]store.SkillOutcome, bool) {
	if s.Recommendations == nil {
		return nil, false
	}
	outcomes, err := s.Recommendations.SkillOutcomes(ctx, repo, now.Add(-skillrec.OutcomeWindow))
	if err != nil {
		s.log().Warn("skill outcomes unread; no outcome line", "repository", logSafe(repo), errAttr(err))
		return nil, false
	}
	return outcomes, true
}

// listSkills: GET /api/skills?repo=owner/name
func (s *Server) listSkills(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() {
		writeJSON(w, map[string]any{"enabled": false})
		return
	}
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	viewer, ok := s.skillStanding(w, r, p, repo)
	if !ok {
		return
	}
	tok, system, ok := s.skillToken(w, p)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	list, err := s.SkillCatalogue.Skills(ctx, tok, repo)
	switch {
	case notOnFactory(err):
		writeLessonError(w, http.StatusNotFound, "not_served", fmt.Sprintf("The factory does not serve %s; choose a repository it serves.", repo))
		return
	case notHumanToFactory(err):
		writeNotHuman(w, system, err)
		return
	case err != nil:
		s.log().Warn("skill listing failed", "repository", logSafe(repo), errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The repository's skills could not be read from GitHub right now; retry in a moment.")
		return
	}
	stops, usage, ok := s.skillBookkeeping(ctx, w, repo)
	if !ok {
		return
	}
	now := s.now()
	views := make([]skillView, 0, len(list.Skills)+len(stops))
	onBranch := map[string]bool{}
	for _, e := range list.Skills {
		onBranch[e.Name] = true
		views = append(views, skillViewFor(e, true, stopFor(stops, e.Name), usage[e.Name], now))
	}
	// A stop holds by name (spec, The stop): a stopped skill gone from the branch stays listed, to resume.
	for name := range stops {
		if !onBranch[name] {
			views = append(views, skillViewFor(skills.Listed{Name: name}, false, stopFor(stops, name), usage[name], now))
		}
	}
	if by, ok := s.outcomeUses(ctx, repo, now); ok {
		for i := range views {
			if views[i].OnDefaultBranch {
				views[i].Outcome = outcomeOf(by[views[i].Name]).Line(skillrec.OutcomeWindow)
			}
		}
	}
	slices.SortFunc(views, func(a, b skillView) int { return strings.Compare(a.Name, b.Name) })
	writeJSON(w, map[string]any{"enabled": true, "repository": repo, "commit": list.Commit, "viewer": viewer, "skills": views})
}

// skillDetail: GET /api/skills/{owner}/{name}/{skill}
func (s *Server) skillDetail(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() {
		writeLessonError(w, http.StatusNotFound, "skills_disabled", "Skills need the factory; ask an operator to set the broker's factoryURL.")
		return
	}
	repo, name := r.PathValue("owner")+"/"+r.PathValue("name"), r.PathValue("skill")
	if !skills.ValidName(name) {
		writeLessonError(w, http.StatusBadRequest, "bad_skill", "Specify a skill by its directory name.")
		return
	}
	viewer, ok := s.skillStanding(w, r, p, repo)
	if !ok {
		return
	}
	tok, system, ok := s.skillToken(w, p)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	one, err := s.SkillCatalogue.Skill(ctx, tok, repo, name)
	onBranch := err == nil
	if notHumanToFactory(err) {
		writeNotHuman(w, system, err)
		return
	}
	if err != nil && !notOnFactory(err) {
		s.log().Warn("skill read failed", "repository", logSafe(repo), "skill", logSafe(name), errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skill could not be read from GitHub right now; retry in a moment.")
		return
	}
	stops, usage, ok := s.skillBookkeeping(ctx, w, repo)
	if !ok {
		return
	}
	stop := stopFor(stops, name)
	if !onBranch && stop == nil {
		writeLessonError(w, http.StatusNotFound, "no_skill", fmt.Sprintf("%s has no run skill named %s on its default branch; open one from the Skills list.", repo, name))
		return
	}
	if !onBranch {
		one = skills.ListedSkill{Skill: skills.Listed{Name: name}}
	}
	runs, err := s.Skills.SkillLoadRuns(ctx, repo, name, maxSkillLoadRuns)
	if err != nil {
		s.log().Warn("skill load runs failed", "repository", logSafe(repo), "skill", logSafe(name), errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skill's runs could not be read right now; retry in a moment.")
		return
	}
	hist, err := s.Skills.SkillStopHistory(ctx, repo, name)
	if err != nil {
		s.log().Warn("skill stop history failed", "repository", logSafe(repo), "skill", logSafe(name), errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skill's stop history could not be read right now; retry in a moment.")
		return
	}
	type runView struct {
		RunID  string    `json:"runID"`
		RoomID string    `json:"roomID"`
		Role   string    `json:"role"`
		Commit string    `json:"commit"`
		At     time.Time `json:"at"`
	}
	type histView struct {
		Action string    `json:"action"`
		Actor  string    `json:"actor"`
		Reason string    `json:"reason"`
		At     time.Time `json:"at"`
	}
	rv := make([]runView, 0, len(runs))
	for _, x := range runs {
		rv = append(rv, runView{x.RunID, x.RoomID, x.Role, x.Commit, x.At})
	}
	hv := make([]histView, 0, len(hist))
	for _, x := range hist {
		hv = append(hv, histView{x.Action, x.Actor, x.Reason, x.At})
	}
	base := "https://github.com/" + repo
	links := map[string]string{"history": base + "/commits/HEAD/.agents/skills/" + name}
	if onBranch {
		links["file"] = base + "/blob/" + one.Commit + "/.agents/skills/" + name + "/SKILL.md"
	}
	now := s.now()
	view := skillViewFor(one.Skill, onBranch, stop, usage[name], now)
	if by, ok := s.outcomeUses(ctx, repo, now); ok && onBranch {
		view.Outcome = outcomeOf(by[name]).Line(skillrec.OutcomeWindow)
	}
	writeJSON(w, map[string]any{
		"enabled": true, "repository": repo, "commit": one.Commit, "viewer": viewer,
		"skill": view, "text": one.Text,
		"runs": rv, "history": hv, "links": links,
	})
}

// actOnSkill: POST /api/skills/{owner}/{name}/{skill}/actions {"action":"stop"|"resume","reason":"…"}
func (s *Server) actOnSkill(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() {
		writeLessonError(w, http.StatusNotFound, "skills_disabled", "Skills need the factory; ask an operator to set the broker's factoryURL.")
		return
	}
	repo, name := r.PathValue("owner")+"/"+r.PathValue("name"), r.PathValue("skill")
	if len(repo) > 140 || !repositoryRE.MatchString(repo) || !skills.ValidName(name) {
		writeLessonError(w, http.StatusBadRequest, "bad_skill", "Specify a valid repository and skill name.")
		return
	}
	var in struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if !decodeLessonJSON(w, r, &in) {
		return
	}
	_, write, login, err := s.skillRepoStanding(r.Context(), p, repo)
	switch {
	case err != nil:
		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return
	case !write:
		writeLessonError(w, http.StatusForbidden, "not_permitted", "You need write access to this repository to stop or resume its skills.")
		return
	}
	if in.Action != "stop" && in.Action != "resume" {
		writeLessonError(w, http.StatusBadRequest, "bad_action", "Choose stop or resume as the skill action.")
		return
	}
	in.Reason = strings.Join(strings.Fields(in.Reason), " ") // one line on every surface; also trims
	if in.Action == "stop" && in.Reason == "" {
		writeLessonError(w, http.StatusBadRequest, "reason_required", "Give a reason for stopping the skill; it is shown to everyone who sees it stopped.")
		return
	}
	reason := in.Reason
	if red := s.lessonRedactor(); red != nil {
		reason, _ = red.String(reason) // a reason is free text: redact it before it is stored and shown
	}
	if len(reason) > maxSkillReason { // the redacted text is what is stored
		writeLessonError(w, http.StatusBadRequest, "reason_too_long", "Keep the reason to 500 bytes or fewer.")
		return
	}
	actor := login
	if actor == "" {
		actor = p.ID
	}
	if !validSkillActor(actor) {
		writeLessonError(w, http.StatusForbidden, "bad_actor", "Your account name cannot be recorded as the skill's actor; link a GitHub account and try again.")
		return
	}
	st, err := s.Skills.ActOnSkill(r.Context(), store.SkillStopAction{Repository: repo, Name: name, Action: in.Action, Actor: actor, Reason: reason})
	switch {
	case errors.Is(err, store.ErrSkillBadTransition):
		state := map[string]string{"stop": "already stopped", "resume": "not stopped"}[in.Action]
		writeLessonError(w, http.StatusConflict, "bad_transition", fmt.Sprintf("The skill %s is %s; reload the page to see its state.", name, state))
		return
	case errors.Is(err, store.ErrSkillReasonRequired):
		writeLessonError(w, http.StatusBadRequest, "reason_required", "Give a reason for stopping the skill; it is shown to everyone who sees it stopped.")
		return
	case err != nil:
		s.log().Warn("skill action failed", "repository", logSafe(repo), "skill", logSafe(name), "action", logSafe(in.Action), errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skill action could not be saved right now; retry in a moment.")
		return
	}
	if s.Metrics != nil {
		s.Metrics.SkillStopAction(r.Context(), in.Action)
	}
	writeJSON(w, map[string]any{"skill": map[string]any{
		"name": st.Name, "state": st.State, "by": st.By, "reason": st.Reason, "updatedAt": st.UpdatedAt,
	}})
}

// roomSkills: GET /api/rooms/{id}/skills
func (s *Server) roomSkills(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() {
		writeJSON(w, map[string]any{"enabled": false})
		return
	}
	id := r.PathValue("id")
	if !envelope.ValidID(id) {
		writeLessonError(w, http.StatusNotFound, "no_room", "Open a room you can read to see its skills.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	room, _, _, err := s.readRoom(ctx, id, p)
	if err != nil {
		if errors.Is(err, errNoSuchRoom) {
			writeLessonError(w, http.StatusNotFound, "no_room", "Open a room you can read to see its skills.")
			return
		}
		s.log().Warn("room read failed", "room", logSafe(id), errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "room_unavailable", "The room could not be read right now; retry in a moment.")
		return
	}
	runs, err := s.Skills.RoomSkills(ctx, id)
	if err != nil {
		s.log().Warn("room skills failed", "room", logSafe(id), errAttr(err))
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The room's skills could not be read right now; retry in a moment.")
		return
	}
	viewer, stopped := skillViewer{}, []string{}
	if repo := room.Spec.Repository; repo != "" {
		if _, write, _, err := s.skillRepoStanding(ctx, p, repo); err != nil {
			s.log().Warn("skill viewer standing failed", "room", logSafe(id), "repository", logSafe(repo), errAttr(err)) // fail closed: no stop or resume
		} else {
			viewer = skillViewer{CanStop: write, CanResume: write}
		}
		stops, err := s.Skills.StoppedSkills(ctx, repo)
		if err != nil {
			s.log().Warn("stopped skills failed", "repository", logSafe(repo), errAttr(err))
			writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The room's skills could not be read right now; retry in a moment.")
			return
		}
		for n := range stops {
			stopped = append(stopped, n)
		}
		slices.Sort(stopped)
	}
	type runView struct {
		RunID            string            `json:"runID"`
		Role             string            `json:"role"`
		Commit           string            `json:"commit"`
		Outcome          string            `json:"outcome"`
		Offered          []string          `json:"offered"`
		Refused          map[string]string `json:"refused"`
		Loaded           []string          `json:"loaded"`
		StoppedAfterLoad []string          `json:"stoppedAfterLoad"`
		At               time.Time         `json:"at"`
	}
	out := make([]runView, 0, len(runs))
	for _, x := range runs {
		refused := x.Refused
		if refused == nil {
			refused = map[string]string{}
		}
		out = append(out, runView{x.RunID, x.Role, x.Commit, x.Outcome, orEmpty(x.Offered), refused, orEmpty(x.Loaded), orEmpty(x.StoppedAfterLoad), x.At})
	}
	writeJSON(w, map[string]any{"enabled": true, "repository": room.Spec.Repository, "viewer": viewer, "stopped": stopped, "runs": out})
}

// orEmpty is v, or an empty list where v is nil, so the room panel reads [] rather than null.
func orEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
