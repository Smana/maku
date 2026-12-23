// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/intake"
	"github.com/Smana/maku/internal/factory/narrate"
)

// reasonRequiredStageMissing hands off a pull request when a stage required by its MergePolicy
// class could not run (e.g. tests without tests.paths or merge.contractCheck; WR6, E7).
const reasonRequiredStageMissing = "required_stage_missing"

func hasClassRequires(rc *config.Repository) bool {
	if rc == nil {
		return false
	}
	for _, cl := range rc.Classes {
		if len(cl.Requires) > 0 {
			return true
		}
	}
	return false
}

func appendUnique(dst []string, items ...string) []string {
	for _, item := range items {
		if item != "" && !slices.Contains(dst, item) {
			dst = append(dst, item)
		}
	}
	return dst
}

func matchesAnyRE(patterns []string, path string) bool {
	for _, pat := range patterns {
		re, err := regexp.Compile(pat)
		if err == nil && re.MatchString(path) {
			return true
		}
	}
	return false
}

type matchedRequireClass struct {
	Class string
	Path  string
}

// matchingRequireClassPaths returns sorted classes in rc that declare Requires and match at least
// one path in paths (by AllowedFiles/NarrowedFiles and not ProtectedFiles), paired with the first
// matched path for narration.
func matchingRequireClassPaths(rc *config.Repository, paths []string) []matchedRequireClass {
	if rc == nil || len(paths) == 0 {
		return nil
	}
	var out []matchedRequireClass
	for _, name := range slices.Sorted(maps.Keys(rc.Classes)) {
		cl := rc.Classes[name]
		if len(cl.Requires) == 0 || cl.Adopted() || cl.Oracle != nil || len(cl.AllowedFiles) == 0 {
			continue
		}
		for _, p := range paths {
			if !matchesAnyRE(cl.AllowedFiles, p) {
				continue
			}
			if len(cl.NarrowedFiles) > 0 && !matchesAnyRE(cl.NarrowedFiles, p) {
				continue
			}
			if len(cl.ProtectedFiles) > 0 && matchesAnyRE(cl.ProtectedFiles, p) {
				continue
			}
			out = append(out, matchedRequireClass{Class: name, Path: p})
			break
		}
	}
	return out
}

// matchingRequireClasses returns sorted class names in rc that declare Requires and match at least
// one path in paths (by AllowedFiles/NarrowedFiles and not ProtectedFiles).
func matchingRequireClasses(rc *config.Repository, paths []string) []string {
	ms := matchingRequireClassPaths(rc, paths)
	if len(ms) == 0 {
		return nil
	}
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.Class
	}
	return out
}

func ensureRequires(p *v1alpha1.ProfileStatus) *v1alpha1.ClassRequiresStatus {
	if p == nil {
		return nil
	}
	if p.Requires == nil {
		p.Requires = &v1alpha1.ClassRequiresStatus{}
	}
	return p.Requires
}

// applyClassRequires adds stages required by class to t's spec and profile at triage, never
// removing a stage the workflow already enables (WR6, E7), and returns the stages newly added.
func (r *Reconciler) applyClassRequires(ctx context.Context, cfg *config.Config, t *v1alpha1.Task,
	profile *v1alpha1.ProfileStatus, class string) ([]string, error) {
	rc := r.repo(cfg, t)
	if rc == nil || class == "" || cfg.Investigates(t.Spec.Template) || cfg.ReviewsOnly(t.Spec.Template) {
		return nil, nil
	}
	reqs := cfg.RequiredStagesFor(rc, class)
	if len(reqs) == 0 {
		return nil, nil
	}
	if req := ensureRequires(profile); req != nil {
		if req.By == "" {
			req.By = class
		}
		req.Stages = appendUnique(req.Stages, reqs...)
	}
	var added []string
	for _, req := range reqs {
		switch req {
		case "plan":
			if t.Spec.ScopeMode != string(config.ScopeScoper) || t.Spec.Outcome != config.OutcomePlanFirst {
				added = append(added, "plan")
			}
			t.Spec.ScopeMode = string(config.ScopeScoper)
			t.Spec.Outcome = config.OutcomePlanFirst
		case "review":
			if !slices.Contains(cfg.Templates[t.Spec.Template].Roles, "reviewer") {
				t.Spec.Template = "pair"
				added = append(added, "review")
			}
		case "judge":
			if t.Spec.Loop == nil {
				t.Spec.Loop = &v1alpha1.Loop{
					StallSteps:    config.DefaultStallSteps,
					Continuations: config.DefaultContinuations,
					JudgeModel:    config.DefaultJudge,
				}
				added = append(added, "judge")
			} else if t.Spec.Loop.JudgeModel == "" {
				t.Spec.Loop.JudgeModel = config.DefaultJudge
				added = append(added, "judge")
			}
		case "tests":
			if t.Spec.DataClass != "public" {
				continue
			}
			var hasPaths bool
			if rc.Merge.ContractCheck != "" {
				paths, err := r.testPaths(ctx, t)
				if err != nil {
					return nil, err
				}
				hasPaths = len(paths) > 0
			}
			if hasPaths {
				if profile != nil && !profile.TestFirst {
					profile.TestFirst = true
					added = append(added, "tests")
				}
			} else {
				if cr := ensureRequires(profile); cr != nil {
					cr.Unmet = appendUnique(cr.Unmet, "tests")
				}
				narrateLater(t, narrate.Event{
					Key:   fmt.Sprintf("required-stage-unmet-%s-tests", class),
					Class: narrate.ClassChanged,
					Body: fmt.Sprintf("Maku task `%s`: class `%s` requires `tests`, but this repository has no `tests.paths` or `merge.contractCheck`; the merge gate will hand off to a maintainer (`%s`).",
						t.Name, class, reasonRequiredStageMissing),
				})
			}
		}
	}
	return added, nil
}

// applyFilesRequires applies every requires class matched by the paths in the issue's Files
// section at triage, skipping predictedClass (already applied) and narrating any added stages.
func (r *Reconciler) applyFilesRequires(ctx context.Context, cfg *config.Config, t *v1alpha1.Task,
	profile *v1alpha1.ProfileStatus, predictedClass string) error {
	rc := r.repo(cfg, t)
	if !hasClassRequires(rc) || cfg.Investigates(t.Spec.Template) || cfg.ReviewsOnly(t.Spec.Template) {
		return nil
	}
	matches := matchingRequireClassPaths(rc, intake.ProposalPaths(t.Spec.Text))
	if len(matches) == 0 {
		return nil
	}
	var clauses []string
	planAdded := false
	for _, m := range matches {
		if m.Class == predictedClass {
			continue
		}
		added, err := r.applyClassRequires(ctx, cfg, t, profile, m.Class)
		if err != nil {
			return err
		}
		if len(added) > 0 {
			clauses = append(clauses, fmt.Sprintf("class `%s` requires %s for `%s`", m.Class, strings.Join(added, ", "), m.Path))
			planAdded = planAdded || slices.Contains(added, "plan")
		}
	}
	if len(clauses) == 0 {
		return nil
	}
	body := fmt.Sprintf("Maku task `%s`: %s, named in the issue's Files section.", t.Name, strings.Join(clauses, "; "))
	if planAdded {
		body = fmt.Sprintf("Maku task `%s`: %s, named in the issue's Files section; the plan runs first.", t.Name, strings.Join(clauses, "; "))
	}
	narrateLater(t, narrate.Event{
		Key:   "files-requires",
		Class: narrate.ClassChanged,
		Body:  body,
	})
	return nil
}

// applyLatePlanRequires checks class requirements against the paths the scoper's plan touches
// (Task E1/E7), adding any newly required stage before the implementer starts.
func (r *Reconciler) applyLatePlanRequires(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, touches []string) error {
	rc := r.repo(cfg, t)
	if !hasClassRequires(rc) || len(touches) == 0 || cfg.Investigates(t.Spec.Template) || cfg.ReviewsOnly(t.Spec.Template) {
		return nil
	}
	classes := matchingRequireClasses(rc, touches)
	if len(classes) == 0 {
		return nil
	}
	specChanged := false
	type roomNote struct {
		key, msg string
	}
	var notes []roomNote
	for _, class := range classes {
		reqs := cfg.RequiredStagesFor(rc, class)
		var added []string
		for _, req := range reqs {
			switch req {
			case "review":
				if !slices.Contains(cfg.Templates[t.Spec.Template].Roles, "reviewer") {
					t.Spec.Template = "pair"
					specChanged = true
					added = append(added, "review")
				}
			case "judge":
				if t.Spec.Loop == nil {
					t.Spec.Loop = &v1alpha1.Loop{
						StallSteps:    config.DefaultStallSteps,
						Continuations: config.DefaultContinuations,
						JudgeModel:    config.DefaultJudge,
					}
					specChanged = true
					added = append(added, "judge")
				} else if t.Spec.Loop.JudgeModel == "" {
					t.Spec.Loop.JudgeModel = config.DefaultJudge
					specChanged = true
					added = append(added, "judge")
				}
			case "tests":
				if t.Spec.DataClass != "public" || ranTester(t) || t.Status.Contract != nil {
					continue
				}
				if t.Status.Profile != nil && t.Status.Profile.TestFirst {
					continue
				}
				var hasPaths bool
				if rc.Merge.ContractCheck != "" {
					paths, err := r.testPaths(ctx, t)
					if err != nil {
						return err
					}
					hasPaths = len(paths) > 0
				}
				if hasPaths {
					if t.Status.Profile != nil {
						t.Status.Profile.TestFirst = true
					}
					added = append(added, "tests")
				} else {
					if cr := ensureRequires(t.Status.Profile); cr != nil {
						cr.Unmet = appendUnique(cr.Unmet, "tests")
					}
					narrateLater(t, narrate.Event{
						Key:   fmt.Sprintf("required-stage-unmet-%s-tests", class),
						Class: narrate.ClassChanged,
						Body: fmt.Sprintf("Maku task `%s`: class `%s` requires `tests`, but this repository has no `tests.paths` or `merge.contractCheck`; the merge gate will hand off to a maintainer (`%s`).",
							t.Name, class, reasonRequiredStageMissing),
					})
				}
			}
		}
		if len(added) > 0 {
			if cr := ensureRequires(t.Status.Profile); cr != nil {
				if cr.By == "" {
					cr.By = class
				}
				cr.Stages = appendUnique(cr.Stages, added...)
			}
			notes = append(notes, roomNote{
				key: "late-requires-plan-" + class,
				msg: fmt.Sprintf("Maku: class `%s` requires %s for paths in the plan; running %s.",
					class, strings.Join(added, ", "), strings.Join(added, ", ")),
			})
		}
	}
	if specChanged {
		status := t.Status
		if err := r.Client.Update(ctx, t); err != nil {
			return err
		}
		t.Status = status
	}
	for _, n := range notes {
		if err := narrate.Room(ctx, r.Rooms, t, n.key, n.msg,
			func(ctx context.Context) error { return r.Client.Status().Update(ctx, t) }); err != nil {
			r.log().Warn("late requires room note not posted", "task.id", t.Name, "err", err)
		}
	}
	return nil
}

// applyLateDiffRequires evaluates class requirements against the PR diff after the first push
// (Task E1/E7). A review, which follows implementation, is added in place. The stages that precede it (plan,
// tests) or run inside it (judge) are recorded unmet without requeueing, so the merge gate hands off to a
// maintainer.
func (r *Reconciler) applyLateDiffRequires(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	rc := r.repo(cfg, t)
	if !hasClassRequires(rc) || t.Status.PullRequest == nil || cfg.Investigates(t.Spec.Template) || cfg.ReviewsOnly(t.Spec.Template) {
		return nil
	}
	if t.Status.Profile != nil && t.Status.Profile.Requires != nil && t.Status.Profile.Requires.DiffChecked {
		return nil
	}
	// The merger App is the repository's, bound on ctx (v2 D8): r.Merger is unset in the factory.
	m := r.merger(ctx)
	if m == nil {
		return nil
	}
	head := t.Status.PullRequest.HeadSHA
	if head == "" {
		pr, err := r.readPR(ctx, t)
		if err != nil {
			return err
		}
		head = pr.HeadSHA
	}
	if head == "" {
		return nil
	}
	diff, err := m.Diff(ctx, "main", head)
	if errors.Is(err, forge.ErrNoMerger) { // no merger App key: nothing reads the diff
		return nil
	}
	if err != nil {
		return err
	}
	if cr := ensureRequires(t.Status.Profile); cr != nil {
		cr.DiffChecked = true
	}
	var paths []string
	for _, f := range diff.Files {
		if f.Path != "" {
			paths = append(paths, f.Path)
		}
		if f.Previous != "" {
			paths = append(paths, f.Previous)
		}
	}
	classes := matchingRequireClasses(rc, paths)
	var triageClasses []string
	triageClasses = appendUnique(triageClasses, t.Spec.PredictedClass)
	triageClasses = appendUnique(triageClasses, matchingRequireClasses(rc, intake.ProposalPaths(t.Spec.Text))...)
	if res, ok := requiresAgreement(requiredStagesForClasses(cfg, rc, triageClasses), requiredStagesForClasses(cfg, rc, classes)); ok {
		record(ctx, func(ctx context.Context) { r.Metrics.ClassRequiresAgreement(ctx, res) })
	}
	if len(classes) == 0 {
		return nil
	}
	specChanged := false
	type roomNote struct {
		key, msg string
	}
	var notes []roomNote
	unmet := func(class, stage, why string) {
		if cr := ensureRequires(t.Status.Profile); cr != nil {
			if cr.By == "" {
				cr.By = class
			}
			cr.Unmet = appendUnique(cr.Unmet, stage)
		}
		key := fmt.Sprintf("required-stage-unmet-%s-%s", class, stage)
		body := fmt.Sprintf("Maku task `%s`: class `%s` requires `%s` for files changed in the diff; %s (`%s`).",
			t.Name, class, stage, why, reasonRequiredStageMissing)
		narrateLater(t, narrate.Event{Key: key, Class: narrate.ClassChanged, Body: body})
		notes = append(notes, roomNote{key: key, msg: body})
	}
	for _, class := range classes {
		reqs := cfg.RequiredStagesFor(rc, class)
		var added []string
		for _, req := range reqs {
			switch req {
			case "plan":
				if stageRecord(t, "plan").Result != ResultPassed {
					unmet(class, req, "`plan` precedes implementation so it will not run retroactively, and the merge gate will hand off to a maintainer")
				}
			case "review":
				if !slices.Contains(cfg.Templates[t.Spec.Template].Roles, "reviewer") {
					t.Spec.Template = "pair"
					specChanged = true
					added = append(added, "review")
				}
			case "judge":
				if t.Spec.Loop == nil || t.Spec.Loop.JudgeModel == "" {
					unmet(class, req, "`judge` runs inside the implementer's run, so it will not run now, and a maintainer decides")
				}
			case "tests":
				if t.Spec.DataClass != "public" || ranTester(t) || t.Status.Contract != nil {
					continue
				}
				unmet(class, req, "`tests` precedes implementation so it will not run retroactively, and the merge gate will hand off to a maintainer")
			}
		}
		if len(added) > 0 {
			if cr := ensureRequires(t.Status.Profile); cr != nil {
				if cr.By == "" {
					cr.By = class
				}
				cr.Stages = appendUnique(cr.Stages, added...)
			}
			notes = append(notes, roomNote{
				key: "late-requires-diff-" + class,
				msg: fmt.Sprintf("Maku: class `%s` requires %s for files changed in the diff; running %s.",
					class, strings.Join(added, ", "), strings.Join(added, ", ")),
			})
		}
	}
	if specChanged {
		status := t.Status
		if err := r.Client.Update(ctx, t); err != nil {
			return err
		}
		t.Status = status
	}
	for _, n := range notes {
		if err := narrate.Room(ctx, r.Rooms, t, n.key, n.msg,
			func(ctx context.Context) error { return r.Client.Status().Update(ctx, t) }); err != nil {
			r.log().Warn("late requires room note not posted", "task.id", t.Name, "err", err)
		}
	}
	return nil
}

func requiredStagesForClasses(cfg *config.Config, rc *config.Repository, classes []string) []string {
	var out []string
	for _, class := range classes {
		out = appendUnique(out, cfg.RequiredStagesFor(rc, class)...)
	}
	return out
}

// requiresAgreement compares the stages triage required against those the first diff requires (D4).
// When neither side required a stage, ok is false. When the diff requires any stage triage did not,
// diff_only wins over text_only.
func requiresAgreement(triageStages, diffStages []string) (result string, ok bool) {
	if len(triageStages) == 0 && len(diffStages) == 0 {
		return "", false
	}
	for _, st := range diffStages {
		if !slices.Contains(triageStages, st) {
			return "diff_only", true
		}
	}
	for _, st := range triageStages {
		if !slices.Contains(diffStages, st) {
			return "text_only", true
		}
	}
	return "agree", true
}

// missingRequiredStage reports reasonRequiredStageMissing when a stage cl.Requires has no passing record on the
// head, or a stage was recorded unmet (WR6, E7). It reads status.stages and nothing else: a scope, a configured
// judge or a contract says that a stage was set up, not how it ended.
func missingRequiredStage(in ArmInputs, _ *config.Config, cl config.Class) string {
	if in.Task == nil || len(missingStages(in.Task, cl.Requires, in.PR.HeadSHA)) == 0 {
		return ""
	}
	return reasonRequiredStageMissing
}

// missingStages says what is recorded for each stage of requires that does not count on head, and for each stage
// recorded unmet.
func missingStages(t *v1alpha1.Task, requires []string, head string) []string {
	var unmet, out []string
	if p := t.Status.Profile; p != nil && p.Requires != nil {
		unmet = p.Requires.Unmet
	}
	for _, stage := range appendUnique(slices.Clone(requires), unmet...) {
		rec := stageRecord(t, stage)
		// A plan has no head, and the contract's own gate row checks its commit against the head.
		bound := stage == "judge" || stage == "review"
		switch {
		case rec.Result == ResultFailed:
			out = append(out, "`"+stage+"` failed")
		case rec.Result == ResultSkipped:
			out = append(out, "`"+stage+"` was skipped")
		case slices.Contains(unmet, stage):
			out = append(out, "`"+stage+"` did not run")
		case rec.Result == "" || bound && rec.Commit == "":
			out = append(out, "`"+stage+"` has no recorded result")
		case bound && rec.Commit != head:
			out = append(out, fmt.Sprintf("`%s` passed on `%.7s`, not on this commit", stage, rec.Commit))
		}
	}
	return out
}

// missingStagesOf is missingStages for every policy that decision d refused for its stages, "" when none was.
func missingStagesOf(t *v1alpha1.Task, d ArmDecision, class string, classes map[string]config.Class, head string) string {
	var requires []string
	refused := d.Reason == reasonRequiredStageMissing
	if refused {
		requires = appendUnique(requires, classes[class].Requires...)
	}
	for _, c := range strings.Split(d.Rows.Considered, ",") {
		if name, reason, _ := strings.Cut(c, ":"); reason == reasonRequiredStageMissing {
			refused, requires = true, appendUnique(requires, classes[name].Requires...)
		}
	}
	if !refused {
		return ""
	}
	return "Required stages: " + strings.Join(missingStages(t, requires, head), ", ")
}
