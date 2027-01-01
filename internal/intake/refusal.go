// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Smana/maku/internal/factory/sanitize"
)

// The closed refusal list: the reasons the v3.x conversational intake design names, plus the ones it
// leaves to the builder, and nothing else. Each is a constant here with one sentence in sentences,
// so no call site invents vocabulary: a reason a metric labels, an audit line records and a person
// reads has exactly one spelling.
const (
	// ReasonPrivateRepository refused before any model call: the planner's route is public-only.
	ReasonPrivateRepository = "private_repository_unsupported"
	// ReasonRepositoryNotAllowed: no repository the allowlist serves and the requester may write in
	// matched the request. The one sentence never names a repository.
	ReasonRepositoryNotAllowed = "repository_not_allowed"
	// ReasonNoWrite: the requester cannot write to the one repository they named.
	ReasonNoWrite = "no_write"
	// ReasonInvalidDraft is `sanitize.CheckDraft`'s own message, verbatim.
	ReasonInvalidDraft = "invalid_draft"
	// ReasonUnresolvedMarker: a final plan still has a ranked gap or a live clarification marker.
	ReasonUnresolvedMarker = "unresolved_marker"
	// ReasonInvalidDecisions: a final issue's Decisions section does not hold the closed grammar.
	ReasonInvalidDecisions = "invalid_decisions"
	// ReasonPlannerInvalid: the reply, or the plan, is not the shape the contract asks for.
	ReasonPlannerInvalid = "planner_invalid"
	// ReasonPlannerUnavailable: the plan service is down or over budget.
	ReasonPlannerUnavailable = "planner_unavailable"
	// ReasonPlannerTimeout: the one call outlived its deadline.
	ReasonPlannerTimeout = "planner_timeout"
	// ReasonPlanChanged: the plan was superseded; the newer one is the one to confirm.
	ReasonPlanChanged = "plan_changed"
	// ReasonRepositoryUnverified: GitHub could not say whether the repository is public.
	ReasonRepositoryUnverified = "repository_unverified"
	// ReasonRepositoryNotInCandidates: the plan names a repository outside the candidate set. The
	// outsider is never echoed: naming it back would confirm a repository the requester may not know
	// exists (CD5, §security).
	ReasonRepositoryNotInCandidates = "repository_not_in_candidates"
	// ReasonRepositoryNotServedHere: the request names a repository that is not in the candidate set.
	// Unlike repository_not_in_candidates it names that repository and the candidates, because the
	// requester typed the name: the plan is never made for a different one (#469).
	ReasonRepositoryNotServedHere = "repository_not_served_here"
	// ReasonRepositoryServedElsewhere: the request names, with no anchor here, a repository the
	// factory serves but that is not among this session's candidates. Like repository_not_served_here
	// it names the repository and the candidates and makes no plan (#469), but the fix is the
	// requester's: hand it off from that repository, or name it as the target.
	ReasonRepositoryServedElsewhere = "repository_served_elsewhere"
	// ReasonInvalidClass: the class is not one this broker's config defines.
	ReasonInvalidClass = "invalid_class"
	// ReasonNotLinked: the requester's account is not linked to GitHub, so write access is unknown.
	ReasonNotLinked = "not_linked"
	// ReasonDailyPlansReached: the requester has used their day's plans.
	ReasonDailyPlansReached = "daily_plans_reached"
	// ReasonPlanTooLarge: a field is longer, or holds more items, than the contract's bound.
	ReasonPlanTooLarge = "plan_too_large"
)

// sentences is the closed list's one sentence each: what happened and what the reader can do, with
// no repository, no class the broker did not define and no plan text in it. `%s` is where a
// diagnostic — the field and the bound — goes, so it reads beside the diagnosis rather than after
// the remedy; a sentence without one takes no diagnostic, and refuse() enforces that.
var sentences = map[string]string{
	ReasonPrivateRepository:         "the planner's internal route is not configured, and this repository is not public; configure human.intake.plan.internal to plan private repositories, or file the issue on GitHub",
	ReasonRepositoryNotAllowed:      "no repository the allowlist serves and you may write in matches this request; name one of the repositories listed",
	ReasonNoWrite:                   "you cannot write to this repository; ask for one you may write in, or show the draft to someone who can file it",
	ReasonInvalidDraft:              "the draft is not the issue template `<area>: <what is wrong>`, then the three headings in order",
	ReasonUnresolvedMarker:          "the plan still has a clarification to answer; resolve every gap and remove every marker before filing",
	ReasonInvalidDecisions:          "the Decisions section is not valid; use ascending, unique single-line D/A records with positive gap references",
	ReasonPlannerInvalid:            "the plan is not the shape the contract asks for (%s); ask again",
	ReasonPlannerUnavailable:        "the plan service is unavailable; try again later",
	ReasonPlannerTimeout:            "the plan service did not answer inside its deadline; try again",
	ReasonPlanChanged:               "the plan was superseded; the newer one is the one to confirm",
	ReasonRepositoryUnverified:      "GitHub could not confirm this repository, so the planner will not guess; try again later",
	ReasonRepositoryNotInCandidates: "the plan names a repository outside the ones this request may use; name one of them",
	ReasonRepositoryNotServedHere:   "%s; ask your platform team to serve it: they run maku repo add with its owner/name",
	ReasonRepositoryServedElsewhere: "%s; hand it off from that repository, or name it as the target",
	ReasonInvalidClass:              "the class is not one this broker's config defines (%s); name one of the classes it serves",
	ReasonNotLinked:                 "your account is not linked to GitHub, so the broker cannot tell what you may write; link it first",
	ReasonDailyPlansReached:         "you have used today's plans; the cap resets at 00:00 UTC",
	ReasonPlanTooLarge:              "the plan is longer than a bound the contract sets (%s); nothing was truncated",
}

// MaxIssues is the most issues a plan holds.
const MaxIssues = 20

// The contract's other bounds. A draft's title and body are `sanitize.CheckDraft`'s bounds, and they
// are refused with its own sentence. maxPlanned is the most issues the model may plan in one reply.
const (
	maxPlanned       = 5
	maxEvidence      = 5
	maxEvidenceRunes = 280
)

// Refusal is why a plan was not made or not filed, whole. It is the answer a caller maps to one line,
// and it implements error so a tool's writer finds it with errors.As and shows Sentence rather than a
// failure's text.
type Refusal struct {
	// Reason is one of the closed list's constants: the metric label and the audit field.
	Reason string `json:"reason"`
	// Sentence is one line for the person: what happened and what they can do.
	Sentence string `json:"sentence"`
}

// Error is `reason: sentence`, except where the sentence already starts with it — a
// `sanitize.CheckDraft` message is refused verbatim, and the reader sees it once.
func (r Refusal) Error() string {
	if strings.HasPrefix(r.Sentence, r.Reason+":") {
		return r.Sentence
	}
	return r.Reason + ": " + r.Sentence
}

// refuse is a refusal of reason, with the diagnostic that names the field and the bound placed where
// its one sentence puts it. detail must never carry a repository name or plan text.
func refuse(reason, detail string) *Refusal {
	s, ok := sentences[reason]
	if !ok {
		// The list is closed: a reason without a sentence is a programming error, and inventing one
		// at a call site is what this table exists to prevent.
		panic("intake: refusal reason outside the closed list: " + reason)
	}
	switch scope := strings.Contains(s, "%s"); {
	case detail == "" && scope:
		// The sentence names its diagnostic's place, so it is never emitted unfilled: "(%s)" in a
		// person's line is the same defect as a reason nobody can label.
		panic("intake: refusal " + reason + " takes a diagnostic")
	case detail != "" && !scope:
		panic("intake: refusal " + reason + " takes no diagnostic")
	case detail != "":
		// detail is the format's argument, never its format.
		s = fmt.Sprintf(s, detail)
	}
	return &Refusal{Reason: reason, Sentence: s}
}

// invalidClass is the one sentence a class outside the config's table is refused with, wherever it is
// found: Compose refuses it before a plan exists, and Check refuses it on a plan read back.
func invalidClass(index int, class string) *Refusal {
	return refuse(ReasonInvalidClass,
		fmt.Sprintf("issue %d: class %s is not in the class table", index, strconv.Quote(class)))
}

// ReasonRefusal is reason's refusal, in the closed list's one sentence: for the reasons a caller
// decides itself rather than receives from a call — a Slack user the link tables do not know
// (`not_linked`), a spent daily cap (`daily_plans_reached`), a check that could not be made
// (`repository_unverified`) — so that no call site writes the sentence a person reads. A reason
// outside the list, or one whose sentence names a diagnostic, panics as refuse does: this is for the
// sentences that stand alone.
func ReasonRefusal(reason string) *Refusal { return refuse(reason, "") }

// PlannerInvalid is ReasonPlannerInvalid with its field-and-bound diagnostic, for callers outside
// this package that validate a plan's shape. detail must never carry a repository name or plan text.
func PlannerInvalid(detail string) *Refusal { return refuse(ReasonPlannerInvalid, detail) }

// RefusalOf is the closed refusal err spells, when err is one of the model call's sentinels:
// ErrInvalid is `planner_invalid` with the field and the bound the error names, ErrTimeout is
// `planner_timeout` and ErrUnavailable is `planner_unavailable`, each in the closed list's sentence
// rather than the vendor's text. ok is false for an error that is none of the three, and a caller
// then answers its own rather than passing a transport failure off as a refusal.
func RefusalOf(err error) (*Refusal, bool) {
	switch {
	case errors.Is(err, ErrInvalid):
		return refuse(ReasonPlannerInvalid, diagnostic(err)), true
	case errors.Is(err, ErrTimeout):
		return refuse(ReasonPlannerTimeout, ""), true
	case errors.Is(err, ErrUnavailable):
		return refuse(ReasonPlannerUnavailable, ""), true
	}
	return nil, false
}

// diagnostic is err's words after its sentinel's own reason: the field and the bound model.go named,
// which is what the `planner_invalid` sentence has a place for. It never carries plan text, since
// model.go's details name fields and bounds alone.
func diagnostic(err error) string {
	if _, rest, ok := strings.Cut(err.Error(), ": "); ok {
		return rest
	}
	return err.Error()
}

// Check holds a plan to the contract's closed rules before anything is filed, in this order: the
// version, the issue count, the numbering and the dependency order, each draft through
// `sanitize.CheckDraft`, the repository and every alternative against the candidate set, each class
// against the config's table, the evidence bounds and the one question.
// It returns nil when the plan holds. It is the re-validation every consumer runs — `issue_file` and
// `run_create` alike — so a plan that changed after it was shown is refused here and nowhere else.
//
// The issues' indices are the contract's numbering, not a label a plan carries: they are 1..n in
// array order, and a dependency names an earlier issue only. `Compose` writes them that way, so the
// rule is a no-op on a fresh plan and the whole of what a read-back plan can get wrong — a duplicate
// index filed twice, a gap, a dependency on work a filing pass has not reached.
//
// A repository outside candidates — the plan's own, or one named as an alternative — is refused whole
// and never named (Review Focus 1): the plan may be guessing at repositories the requester does not
// know exist, and an alternative is shown to the person as "also fits". Diagnostics name the field and
// the bound; a draft's message is `CheckDraft`'s own, verbatim.
func Check(p Plan, candidates []string, classes map[string]Class) *Refusal {
	if p.APIVersion != APIVersion {
		return refuse(ReasonPlannerInvalid, "apiVersion "+strconv.Quote(p.APIVersion)+", the contract's is "+APIVersion)
	}
	if n := len(p.Issues); n < 1 || n > MaxIssues {
		return refuse(ReasonPlannerInvalid, fmt.Sprintf("issues: %d, the contract asks for 1 to %d", n, MaxIssues))
	}
	for i, is := range p.Issues {
		if is.Index != i+1 {
			return refuse(ReasonPlannerInvalid,
				fmt.Sprintf("issue %d: index %d, the contract numbers its issues from 1 in order", i+1, is.Index))
		}
		for _, dep := range is.DependsOn {
			if dep < 1 || dep >= is.Index {
				return refuse(ReasonPlannerInvalid,
					fmt.Sprintf("issue %d: dependsOn %d, which is not an earlier issue", is.Index, dep))
			}
		}
	}
	for _, is := range p.Issues {
		if _, err := sanitize.CheckDraft(is.Title, is.Body); err != nil {
			return &Refusal{Reason: ReasonInvalidDraft, Sentence: err.Error()}
		}
	}
	for _, r := range p.Repositories() {
		if !isCandidate(candidates, r) {
			return refuse(ReasonRepositoryNotInCandidates, "")
		}
	}
	for _, a := range p.Alternatives {
		// An alternative is display, and display is shown: naming an outsider as "also fits" would
		// tell the requester a repository exists that this request never allowed (CD5, §security).
		if !isCandidate(candidates, a.Repository) {
			return refuse(ReasonRepositoryNotInCandidates, "")
		}
	}
	for _, is := range p.Issues {
		if _, ok := classes[classKey(is.Repository, is.Class)]; !ok {
			return invalidClass(is.Index, is.Class)
		}
		if is.Profile != "" && !profileNameRE.MatchString(is.Profile) {
			// Whether a pin holds is the catalogue's to say (CheckPin, at the door that reads one);
			// here it is only held to the shape a profile's name has, since it lands in a body and a label.
			return refuse(ReasonPlannerInvalid, fmt.Sprintf("issue %d: profile is a workflow's name", is.Index))
		}
		if is.Outcome != "" && !ValidOutcome(is.Outcome) {
			return refuse(ReasonPlannerInvalid, fmt.Sprintf("issue %d: outcome %s is not one of change, plan-first, review, report", is.Index, strconv.Quote(is.Outcome)))
		}
		if s := is.Suggestion; s != nil {
			if n := utf8.RuneCountInString(s.Why); n > MaxWhyRunes {
				return refuse(ReasonPlanTooLarge,
					fmt.Sprintf("issues[%d].suggestion.why: %d characters, the bound is %d", is.Index-1, n, MaxWhyRunes))
			}
		}
		markers, err := sanitize.ClarificationMarkers(is.Body)
		if err != nil {
			return refuse(ReasonPlannerInvalid, fmt.Sprintf("issue %d: malformed clarification marker", is.Index))
		}
		if decAt, ok := revisionDecisionOffset(is.Body); ok {
			for _, m := range markers {
				if m.End > decAt {
					return refuse(ReasonPlannerInvalid, fmt.Sprintf("issue %d: clarification markers must appear before ## Decisions", is.Index))
				}
			}
		}
		if _, err := sanitize.DecisionRecords(is.Body); err != nil {
			return refuse(ReasonInvalidDecisions, "")
		}
	}
	if n := len(p.RepositoryEvidence); n > maxEvidence {
		return refuse(ReasonPlanTooLarge, fmt.Sprintf("repositoryEvidence: %d items, the bound is %d", n, maxEvidence))
	}
	for i, e := range p.RepositoryEvidence {
		if n := utf8.RuneCountInString(e.Text); n > maxEvidenceRunes {
			return refuse(ReasonPlanTooLarge,
				fmt.Sprintf("repositoryEvidence[%d].text: %d characters, the bound is %d", i, n, maxEvidenceRunes))
		}
	}
	if q := p.Question; q != nil && (strings.TrimSpace(q.Text) == "" || strings.TrimSpace(q.Recommended.Answer) == "") {
		// At most one question is the shape's (Question is one value); a question with nothing to
		// answer is the one way a plan can carry two halves of a question and neither of them.
		return refuse(ReasonPlannerInvalid, "question: it carries text and a recommended answer, or it is absent")
	}
	return nil
}

// CheckFinal is Check plus the external filing rules. Intermediate plans may carry ranked gaps and
// their body markers; a final plan may carry neither, and every issue's optional Decisions section
// must hold the shared grammar. The two new refusals use the closed list's fixed sentences rather
// than echoing draft text.
func CheckFinal(p Plan, candidates []string, classes map[string]Class) *Refusal {
	if r := Check(p, candidates, classes); r != nil {
		return r
	}
	if len(p.Gaps) > 0 {
		return refuse(ReasonUnresolvedMarker, "")
	}
	for _, is := range p.Issues {
		if is.Profile != "" && !PinRecorded(is.Body, is.Profile) {
			// A pin is made by a revision, which writes its Decision: one without it was not.
			return refuse(ReasonPlannerInvalid, fmt.Sprintf("issue %d: profile without the Decision record that pinned it", is.Index))
		}
	}
	for _, is := range p.Issues {
		if _, err := sanitize.CheckFinalDraft(is.Title, is.Body); err != nil {
			switch {
			case strings.HasPrefix(err.Error(), "unresolved_marker:"):
				return refuse(ReasonUnresolvedMarker, "")
			case strings.HasPrefix(err.Error(), "invalid_decisions:"):
				return refuse(ReasonInvalidDecisions, "")
			default:
				// Check already ran the same template validation, so this is defensive only.
				return &Refusal{Reason: ReasonInvalidDraft, Sentence: err.Error()}
			}
		}
	}
	return nil
}

// isCandidate is whether repository is one of candidates, as GitHub reads a name: without regard to
// case. It is the whole of the plan's repository rule, applied to the plan's own repository and to
// every alternative, so an outsider cannot enter a plan through the display fields.
func isCandidate(candidates []string, repository string) bool {
	return slices.ContainsFunc(candidates, func(c string) bool { return strings.EqualFold(c, repository) })
}

// The closed list of profile refusals (P12): why a pinned harness profile was not applied, shared by
// intake (CheckPin) and triage (ResolvePin), so a metric labels one spelling and a reader gets one
// sentence. A pin refused at triage is never a task failure: the task runs as if unpinned.
//
// The class refusals (class_no_profiles, class_profile_fixed, profile_not_allowed) and
// profile_internal went with the workflow's leaving the class (WF4, WF7): every class runs every
// workflow, and the tester runs public careful tasks only, refusing no pin.
const (
	ProfileUnknown       = "profile_unknown"
	ProfileNotOffered    = "profile_not_offered" // intake only
	NotMaintainer        = "not_maintainer"
	ProfileConflict      = "profile_conflict"       // triage only
	ProfileNoTestsPaths  = "profile_no_tests_paths" // triage only
	CatalogueUnavailable = "catalogue_unavailable"  // intake only
)

// The refusals of a model:<alias> label pin (Gemini plan A7), triage only: an alias the factory does
// not know, and a provider alias on a task that is not public. Like a profile refusal, the task then
// runs as if unpinned, on its tier's model.
const (
	ModelUnknown    = "model_unknown"
	ModelPublicOnly = "model_public_only"
)

// ProfileRefusals is the closed list, in the spec's order.
var ProfileRefusals = []string{ProfileUnknown, ProfileNotOffered, NotMaintainer, ProfileConflict, ProfileNoTestsPaths, CatalogueUnavailable}

// ProfileRefusal is one refused pin with the fields its sentence names. It is kept apart from
// refuse()'s single-diagnostic rule because these sentences take several fields. Every field is a
// config name the reader may see in the catalogue: none is a repository.
type ProfileRefusal struct {
	Code, Class, Profile string
}

// Sentence is the code's one sentence. The switch is closed: a code outside the list panics, the
// same programming error refuse() panics on.
func (r ProfileRefusal) Sentence() string {
	switch r.Code {
	case ProfileUnknown:
		return fmt.Sprintf("`%s` is not a workflow of this factory.", r.Profile)
	case ProfileNotOffered:
		return fmt.Sprintf("`%s` names no roles, so they are chosen at triage; it runs only as the factory's choice.", r.Profile)
	case NotMaintainer:
		return "Only a maintainer of this repository can choose the workflow; the factory will choose it."
	case ProfileConflict:
		return "The issue names more than one workflow; none was applied."
	case ProfileNoTestsPaths:
		return fmt.Sprintf("`%s` writes tests first, and this repository declares no tests paths.", r.Profile)
	case CatalogueUnavailable:
		return "The factory's list of classes could not be read; try again in a minute."
	}
	panic("intake: profile refusal outside the closed list: " + r.Code)
}

// Refusal is r as a plan_check refusal: its code and its one sentence.
func (r ProfileRefusal) Refusal() *Refusal { return &Refusal{Reason: r.Code, Sentence: r.Sentence()} }

// Shown translates an API/metric profile_* refusal code into the workflow_* spelling shown to a
// person (WR-O4); any other code is returned unchanged.
func Shown(code string) string {
	switch code {
	case ProfileUnknown:
		return "workflow_unknown"
	case ProfileConflict:
		return "workflow_conflict"
	case ProfileNoTestsPaths:
		return "workflow_no_tests_paths"
	case ProfileNotOffered:
		return "workflow_not_offered"
	}
	return code
}

// Accepted translates a shown workflow_* code back into the API's profile_* constant so callers
// may send either spelling.
func Accepted(code string) string {
	switch code {
	case "workflow_unknown":
		return ProfileUnknown
	case "workflow_conflict":
		return ProfileConflict
	case "workflow_no_tests_paths":
		return ProfileNoTestsPaths
	case "workflow_not_offered":
		return ProfileNotOffered
	}
	return code
}
