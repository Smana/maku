// SPDX-License-Identifier: Apache-2.0

package triage

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/intake"
)

// ClassForge is the part of the forge triage reads: an issue's or a reviewed pull request's labels,
// and who applied them.
// (The forge package exports no interface; each consumer declares its own.)
type ClassForge interface {
	Issue(ctx context.Context, number int) (forge.Issue, error)
	PullRequest(ctx context.Context, number int) (forge.PR, error)
	LabelEvents(ctx context.Context, number int, label string) ([]forge.LabelEvent, error)
}

// Matrix is §2's table: the predicted class and the tier choose the team, never trio (WF2).
func Matrix(class, source, tier string) string {
	switch {
	case source == "review":
		return "review"
	case source == "runlore":
		return "investigate"
	case class == "docs-links" && tier != "frontier":
		return "solo"
	}
	return "pair" // trio left the shipped templates (WF2): a frontier task runs pair
}

// Investigates is whether t takes the investigate template, forced by its source and never by its
// body: a RunLore finding, or an api task of a declared internal principal (RunLore agent-to-agent
// RA4). A sponsored principal's task, and an api task of a principal the config no longer declares,
// are not forced.
func Investigates(cfg *config.Config, t *v1alpha1.Task) bool {
	switch t.Spec.Source.Kind {
	case "runlore":
		return true
	case "api":
		return cfg.InternalBy(t.Spec.Source.RequestedBy) != nil
	case v1alpha1.SourceKindRoutine:
		return t.Spec.Routine != nil && t.Spec.Routine.Mode == config.RoutineModePropose
	}
	return false
}

// Control puts percent % of tasks in the OD-14 control group, deterministically by task id.
func Control(taskID string, percent int) bool {
	h := fnv.New32a()
	_, _ = h.Write([]byte(taskID))
	return int64(h.Sum32()%100) < int64(percent) // widened, never narrowed (gosec G115)
}

// Cohort puts percent % of tasks in the evaluation's control cohort, hashed apart from Control so
// the two groups are independent.
func Cohort(taskID string, percent int) bool {
	return Control("evaluation/"+taskID, percent)
}

// Classify is the one triage per task (§2): deterministic rules plus one C7 call.
type Classify struct {
	C     Classifier
	Forge ClassForge
	// Clients is v2 D8: the factory App on a repository. Set, a task's labels are read on its
	// own repository, and one it has no connection for reads none; nil, Forge reads them.
	Clients func(repository string) (ClassForge, bool)
}

// forge is the connection that reads t's issue; nil when its repository has none.
func (c Classify) forge(t *v1alpha1.Task) ClassForge {
	if c.Clients == nil {
		return c.Forge
	}
	f, ok := c.Clients(t.Spec.Repository)
	if !ok {
		return nil
	}
	return f
}

// Triage fixes the class, then asks C7 for the tier: one call per task, whose failure falls
// back to static/standard rather than blocking the task (§2, C7).
func (c Classify) Triage(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (Decision, error) {
	dataClass := t.Spec.DataClass
	if dataClass == "" {
		dataClass = cfg.Defaults.DataClass
	}
	outcome, outcomeNote := ResolveOutcome(cfg, t)
	if t.Spec.Source.Kind == "review" {
		outcome, outcomeNote = config.OutcomeReview, ""
	}
	internalInvestigate := Investigates(cfg, t)
	if internalInvestigate && t.Spec.Source.Kind != v1alpha1.SourceKindRoutine {
		dataClass = "internal" // RunLore and internal API sources force internal (§2, RA4)
	}
	class, declared := c.predictClass(cfg, t)
	if outcome == config.OutcomeReport || outcome == config.OutcomeReview {
		class, declared = "review", false
	}
	pin, harnessPin, modelLabels, legacy, err := c.pin(ctx, cfg, t, outcome)
	if err != nil {
		return Decision{}, err
	}
	var notes []string
	if legacy {
		notes = append(notes, LegacyLabelNote)
	}
	if outcomeNote != "" {
		notes = append(notes, outcomeNote)
	}
	modelPin := ResolveModelPin(cfg, t.Spec.Repository, modelLabels, dataClass)
	// Declared is no pin (P8): only an honoured workflow, harness or model pin is labeled, so a
	// pinned model never joins an evaluation cohort.
	cohort := CohortOf(t.Name, pin.Honoured() || harnessPin.Honoured() || modelPin.Honoured(), cfg.Evaluation.ControlPercent)
	sizeVerdict := func(cl *v1alpha1.Classification) {
		rc := cfg.RepositoryFor(t.Spec.Repository)
		mode := rc.SmallMode()
		if mode == config.SmallModeOff {
			return
		}
		probe := *t
		if probe.Spec.PredictedClass == "" {
			probe.Spec.PredictedClass = class
		}
		if probe.Spec.Outcome == "" {
			probe.Spec.Outcome = outcome
		}
		v := SizeRule(cfg, rc, &probe, pin)
		cl.Size = &v1alpha1.SizeVerdict{
			Mode:   mode,
			Small:  v.Small,
			Reason: v.Reason,
		}
	}
	if t.Spec.SkillRequest != nil { // D15: one implementer writes one skill; no classifier call
		cl := v1alpha1.Classification{Tier: "standard", Classifier: "static", Fallback: "none"}
		sizeVerdict(&cl)
		return Decision{Template: "solo", PredictedClass: SkillClass, DataClass: dataClass, Outcome: config.OutcomeChange,
			Budget:         BudgetFor(cfg, "standard"),
			Classification: cl, Declared: true,
			HarnessPin: harnessPin, ModelPin: modelPin, Cohort: cohort, Notes: notes}, nil
	}
	if outcome == config.OutcomeReview {
		cl := v1alpha1.Classification{Tier: "standard", Classifier: "static", Fallback: "none"}
		sizeVerdict(&cl)
		return Decision{Template: "review", PredictedClass: "review", DataClass: dataClass, Outcome: config.OutcomeReview,
			Budget:         BudgetFor(cfg, "standard"),
			Classification: cl,
			HarnessPin:     harnessPin, ModelPin: modelPin, Cohort: cohort, Notes: notes}, nil
	}
	if !internalInvestigate && outcome != config.OutcomeReport && oracle(cfg, t, class) {
		// MC6: the findings are the task and the oracle its verifier: one implementer at tier light,
		// no classifier call, so no control group either (OD-14 measures the classifier).
		cl := v1alpha1.Classification{Tier: "light", Classifier: "static", Fallback: "none"}
		sizeVerdict(&cl)
		return Decision{Template: "solo", PredictedClass: class, DataClass: dataClass, Outcome: outcome, Budget: BudgetFor(cfg, "light"),
			Classification: cl, Declared: declared,
			Pinned: pin.Honoured(), Pin: pin, HarnessPin: harnessPin, ModelPin: modelPin, Cohort: cohort, Notes: notes}, nil
	}
	res, err := C7Response{}, errors.New("no classifier") // no C7 service, no call (WF9)
	if c.C != nil {
		res, err = c.C.Classify(ctx, C7Request{Text: t.Spec.Text, Ref: t.Name, DataClass: dataClass})
	}
	if err != nil || (res.Tier != "light" && res.Tier != "standard" && res.Tier != "frontier") {
		res = C7Response{Tier: "standard", Classifier: "static", Fallback: "static"} // never blocks (C7)
	}
	cl := v1alpha1.Classification{Tier: res.Tier, Classifier: res.Classifier, Fallback: res.Fallback}
	if res.Confidence > 0 {
		cl.Confidence = fmt.Sprintf("%.2f", res.Confidence)
	}
	for _, s := range res.Shadow {
		cl.Shadow = append(cl.Shadow, v1alpha1.ShadowVerdict{Classifier: s.Classifier, Tier: s.Tier, Confidence: fmt.Sprintf("%.2f", s.Confidence)})
	}
	tier := res.Tier
	if Control(t.Name, cfg.Triage.ControlPercent) {
		cl.Control, tier = true, "frontier"
	}
	sizeVerdict(&cl)
	source := t.Spec.Source.Kind
	if internalInvestigate || outcome == config.OutcomeReport {
		source = "runlore" // Matrix keys on the source kind: investigate template ([triager])
	}
	return Decision{Template: Matrix(class, source, tier), PredictedClass: class, DataClass: dataClass, Outcome: outcome,
		Budget: BudgetFor(cfg, tier), Classification: cl, Declared: declared, Pinned: pin.Honoured(), Pin: pin, HarnessPin: harnessPin,
		ModelPin: modelPin, Cohort: cohort, Notes: notes}, nil
}

// profileName is a harness profile's name as config and the Task's CRD spell it.
var profileName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// SkillClass is the built-in class of a skill request (skills design D15). The merge gate holds its
// pull request for a human through skill_path (D22), like any agent change to .agents/skills/.
const SkillClass = "skill"

// LegacyLabelNote is triage's note on a task whose issue carries a class: or a profile: label,
// which nothing reads since the workflow left the class (WF4, WF13).
const LegacyLabelNote = "the `class:` and `profile:` labels are no longer read; use `workflow:<name>`."

// pin is t's pinned workflow and harness as ResolvePin / ResolveHarnessPin judge them (P5, P6):
// workflow:<name> and harness:<name> labels on its issue with each one's last applier, and the
// intake's profile/harness with the sponsor login the factory resolved. modelLabels are its
// model:<alias> labels, which ResolveModelPin judges against the task's data class. A review's labels
// are its pull request's, and neither a review nor a report has a workflow to pin.
func (c Classify) pin(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, outcome string) (pin, harnessPin Pin, modelLabels []LabelPin, legacy bool, err error) {
	if Investigates(cfg, t) || t.Spec.Source.Kind == "schedule" || t.Spec.Source.Kind == v1alpha1.SourceKindRoutine {
		return Pin{}, Pin{}, nil, false, nil
	}
	var wfLabels, harnessLabels []LabelPin
	number := t.Spec.Issue
	if outcome == config.OutcomeReview {
		number = ReviewPR(t)
	}
	if gh := c.forge(t); number > 0 && gh != nil {
		labels, err := labelsOf(ctx, gh, number, outcome == config.OutcomeReview)
		if err != nil {
			return Pin{}, Pin{}, nil, false, err
		}
		for _, l := range labels {
			if strings.HasPrefix(l, "class:") || strings.HasPrefix(l, "profile:") {
				legacy = true
				continue
			}
			if name, ok := strings.CutPrefix(l, "workflow:"); ok && profileName.MatchString(name) {
				evs, err := gh.LabelEvents(ctx, number, l)
				if err != nil {
					return Pin{}, Pin{}, nil, false, err
				}
				actor := ""
				if len(evs) > 0 {
					actor = evs[len(evs)-1].Actor
				}
				wfLabels = append(wfLabels, LabelPin{Name: name, Actor: actor})
				continue
			}
			if name, ok := strings.CutPrefix(l, "harness:"); ok && profileName.MatchString(name) {
				evs, err := gh.LabelEvents(ctx, number, l)
				if err != nil {
					return Pin{}, Pin{}, nil, false, err
				}
				actor := ""
				if len(evs) > 0 {
					actor = evs[len(evs)-1].Actor
				}
				harnessLabels = append(harnessLabels, LabelPin{Name: name, Actor: actor})
				continue
			}
			if name, ok := strings.CutPrefix(l, "model:"); ok && profileName.MatchString(name) {
				evs, err := gh.LabelEvents(ctx, number, l)
				if err != nil {
					return Pin{}, Pin{}, nil, false, err
				}
				actor := ""
				if len(evs) > 0 {
					actor = evs[len(evs)-1].Actor
				}
				modelLabels = append(modelLabels, LabelPin{Name: name, Actor: actor})
			}
		}
	}
	var field, harnessField, login string
	if in := t.Spec.Intake; in != nil {
		field, harnessField, login = in.Profile, in.Harness, in.Login
	}
	if outcome == config.OutcomeReport || outcome == config.OutcomeReview { // one run, no workflow to pin (#797)
		return Pin{}, ResolveHarnessPin(cfg, t.Spec.Repository, harnessLabels, harnessField, login), modelLabels, false, nil
	}
	return ResolvePin(cfg, t.Spec.Repository, wfLabels, field, login),
		ResolveHarnessPin(cfg, t.Spec.Repository, harnessLabels, harnessField, login),
		modelLabels, legacy, nil
}

// labelsOf are the labels of issue number, or of pull request number when pull is set: GitHub answers
// neither's read with the other.
func labelsOf(ctx context.Context, gh ClassForge, number int, pull bool) ([]string, error) {
	if pull {
		pr, err := gh.PullRequest(ctx, number)
		return pr.Labels, err
	}
	iss, err := gh.Issue(ctx, number)
	return iss.Labels, err
}

// ReviewPR is the pull request number a review task targets: first from source.ref (owner/name#<n>),
// else from the first GitHub pull request URL in spec.text; 0 when neither names one.
func ReviewPR(t *v1alpha1.Task) int {
	if i := strings.LastIndex(t.Spec.Source.Ref, "#"); i >= 0 {
		if n, err := strconv.Atoi(t.Spec.Source.Ref[i+1:]); err == nil && n > 0 {
			return n
		}
	}
	return intake.ReviewPRNumber(t.Spec.Text)
}

// PinnedRoles are the roles a model:<alias> label moves on a task of outcome: the one run a review or
// a report has, else the implementer and the reviewer.
func PinnedRoles(outcome string) []string {
	switch outcome {
	case config.OutcomeReview:
		return []string{"reviewer"}
	case config.OutcomeReport:
		return []string{"triager"}
	}
	return []string{"implementer", "reviewer"}
}

// oracle reports whether class is an oracle class of t's repository; none when it is not served.
func oracle(cfg *config.Config, t *v1alpha1.Task, class string) bool {
	cl, _ := cfg.RepositoryFor(t.Spec.Repository).Class(class)
	return cl.Oracle != nil
}

// predictClass: the schedule's class; else a maintainer's intake class (P7); else the class an
// origin task was inferred under; else review. RunLore tasks are always review. A class: label is
// read by nothing since the workflow left the class (WF4): a class names an oracle policy on a
// schedule, and the gate reads the diff. declared is a class the schedule or a maintainer named,
// never one inferred.
func (c Classify) predictClass(cfg *config.Config, t *v1alpha1.Task) (class string, declared bool) {
	if Investigates(cfg, t) {
		return "review", false
	}
	if t.Spec.Source.Kind == "schedule" || t.Spec.Source.Kind == v1alpha1.SourceKindRoutine {
		rc := cfg.RepositoryFor(t.Spec.Repository)
		candidate := t.Spec.PredictedClass
		if candidate == "" && t.Spec.Source.Kind == v1alpha1.SourceKindRoutine && rc != nil {
			name := t.Spec.Source.Ref
			if t.Spec.Routine != nil && t.Spec.Routine.Name != "" {
				name = t.Spec.Routine.Name
			}
			if rr, ok := rc.ResolvedRoutines[name]; ok {
				candidate = rr.OracleClass
			}
		}
		if _, ok := rc.Class(candidate); candidate != "" && ok {
			return candidate, true
		}
		return "review", false
	}
	if class, ok := intakeClass(cfg, t); ok {
		return class, true
	}
	return c.inferred(cfg, t), false
}

// intakeClass is the class a planned task's intake carried (P7), when the sponsor login the factory
// resolved still maintains the repository and the repository declares the class; revert is never
// one.
func intakeClass(cfg *config.Config, t *v1alpha1.Task) (string, bool) {
	in := t.Spec.Intake
	if in == nil || in.Class == "" || in.Class == "revert" {
		return "", false
	}
	rc := cfg.RepositoryFor(t.Spec.Repository)
	if _, ok := rc.Class(in.Class); !ok || !rc.IsMaintainer(in.Login) {
		return "", false
	}
	return in.Class, true
}

// inferred: K5, the factory's own record, never a label it applied. An origin task keeps the class
// inferred at publish when its repository declares it and it is not revert; else review.
func (c Classify) inferred(cfg *config.Config, t *v1alpha1.Task) string {
	if t.Spec.Origin == "" || t.Spec.PredictedClass == "revert" {
		return "review"
	}
	if _, ok := cfg.RepositoryFor(t.Spec.Repository).Class(t.Spec.PredictedClass); ok {
		return t.Spec.PredictedClass
	}
	return "review"
}
