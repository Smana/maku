// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/entrydiff"
	"github.com/Smana/maku/internal/factory/filefence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/semverdiff"
)

// Condition is one condition a class declares in its config (merge gate classes MC1): Declared
// reads whether the class names it; Check is "" when it holds on the decision's inputs, else the
// reason it refuses with. A condition on the diff holds until the diff is read (in.DiffRead):
// awaitingCI reads it once a policy is judged at all, then decides again.
type Condition struct {
	Key      string
	Declared func(cl config.Class) bool
	Check    func(cl config.Class, in ArmInputs) (reason string, wait bool)
}

// Conditions are the declared conditions, in the order the gate checks them.
func Conditions() []Condition {
	return []Condition{
		{"allowedFiles", func(cl config.Class) bool { return len(cl.AllowedFiles) > 0 }, allowedFiles},
		{"protectedFiles", func(cl config.Class) bool { return len(cl.ProtectedFiles) > 0 }, protectedFiles},
		{"modifyOnly", func(cl config.Class) bool { return cl.ModifyOnly }, modifyOnly},
		{"maxPatchFiles", func(cl config.Class) bool { return cl.MaxPatchFiles > 0 }, maxPatchFiles},
		{"maxModifiedLines", func(cl config.Class) bool { return cl.MaxModifiedLines > 0 }, maxModifiedLines},
		{"diffShape", func(cl config.Class) bool { return cl.DiffShape != "" }, diffShape},
		{"releaseAgeCheck", func(cl config.Class) bool { return cl.ReleaseAgeCheck != "" }, releaseAge},
		{"holdoutChecks", func(cl config.Class) bool { return len(cl.HoldoutChecks) > 0 }, holdoutChecks},
		{"oracle", func(cl config.Class) bool { return cl.Oracle != nil }, oracle},
		{"proof", func(cl config.Class) bool { return cl.Proof != nil }, proof},
	}
}

// compile and matchesAny are filefence's, shared with the adopt poller.
func compile(pats []string, anchored bool) []*regexp.Regexp { return filefence.Compile(pats, anchored) }

func matchesAny(res []*regexp.Regexp, path string) bool { return filefence.MatchesAny(res, path) }

// The file conditions are filefence's: the poller binds a pull request to a class by the
// same functions.
func allowedFiles(cl config.Class, in ArmInputs) (string, bool) {
	return filefence.AllowedFiles(cl, in.Stats), false
}

func protectedFiles(cl config.Class, in ArmInputs) (string, bool) {
	return filefence.ProtectedFiles(cl, in.Stats), false
}

func modifyOnly(_ config.Class, in ArmInputs) (string, bool) {
	return filefence.ModifyOnly(in.Stats), false
}

func maxPatchFiles(cl config.Class, in ArmInputs) (string, bool) {
	return filefence.MaxPatchFiles(cl, in.Stats), false
}

func maxModifiedLines(cl config.Class, in ArmInputs) (string, bool) {
	return filefence.MaxModifiedLines(cl, in.Stats), false
}

// diffShape checks the declared shape against the diff. All shapes read the diff: declared holds
// this row until it is read, so an empty first-pass input cannot pass vacuously.
func diffShape(cl config.Class, in ArmInputs) (string, bool) {
	switch cl.DiffShape {
	case "links-only":
		if in.linkMoves().Violation != "" {
			return "class_mismatch", false
		}
	case "semver-patch":
		if ok, _ := semverdiff.Patch(in.Files.Base, in.Files.Head); !ok {
			return "class_mismatch", false
		}
	case "semver-minor":
		if ok, _ := semverdiff.Minor(in.Files.Base, in.Files.Head); !ok {
			return "class_mismatch", false
		}
	case "added-entry":
		if ok, _ := entrydiff.Added(cl, forge.Diff{Base: in.Files.Base, Head: in.Files.Head, Files: in.Stats}); !ok {
			return "class_mismatch", false
		}
	}
	return "", false
}

// releaseAge (MC11): the release age is a commit status an adopted login posts (Renovate's
// renovate/stability-days). Not posted yet, or pending, waits; posted by anyone else, or anything
// but success, refuses. An unreadable age is a refusal: the status is read from the rollup, which
// reports "" for a status it does not hold, and a truncated rollup may hold it unseen.
func releaseAge(cl config.Class, in ArmInputs) (string, bool) {
	state, creator := in.Checks.StatusOf(cl.ReleaseAgeCheck)
	if state != "" && !slices.ContainsFunc(cl.Author.Adopt.Logins, func(l string) bool { return forge.SameLogin(creator, l) }) {
		return "release_age_red", false
	}
	switch state {
	case "SUCCESS":
		return "", false
	case "", "PENDING":
		if in.Checks.Truncated && state == "" {
			return "release_age_red", false // a rollup read in part may hold it unseen
		}
		return "release_age_pending", true
	}
	return "release_age_red", false
}

// holdoutChecks (loops L7): each named check passed on the head, posted by GitHub Actions, and
// every run of that name did: the raw conclusion must be SUCCESS, since a skipped or neutral job
// (an if: or paths filter) reads State SUCCESS and checked nothing. Not reported yet, or still
// running, waits; any run failed, cancelled, skipped or posted by another App refuses, and so does
// a rollup read in part (Checks.Truncated): a run of the name may be unseen.
func holdoutChecks(cl config.Class, in ArmInputs) (string, bool) {
	switch red, wait := checksPassed(cl.HoldoutChecks, in.Checks); {
	case red:
		return "holdout_red", false
	case wait:
		return "holdout_pending", true
	}
	return "", false
}

// checksPassed is the rule a holdout and a rendered proof share: red when a run of one of names
// did not succeed, or may be unseen; wait when one is still running or not reported.
func checksPassed(names []string, checks forge.Checks) (red, wait bool) {
	if checks.Truncated { // fail closed: a run of the name may sit past the page read
		return true, false
	}
	for _, name := range names {
		seen := false
		for _, run := range checks.Runs {
			if run.Name != name {
				continue
			}
			seen = true
			switch {
			case run.State == "PENDING":
				wait = true
			case run.App != forge.ActionsApp || run.State != "SUCCESS" || run.Conclusion != "SUCCESS":
				return true, false
			}
		}
		wait = wait || !seen
	}
	return false, wait
}

// shadowWaitMax is how long a shadow policy's pending check may hold a task, from the moment the
// required checks are green (MS6): the policy merges nothing, so its evidence is not worth a longer
// delay of the hand-off. A live policy's check keeps merge.awaitingCIFor.
const shadowWaitMax = 30 * time.Minute

// greenAt is when the last of the required checks went green, on GitHub's clock: zero when none is
// required, or when GitHub did not say for one.
func greenAt(c forge.Checks, required []string) time.Time {
	var last time.Time
	for _, run := range c.Runs {
		if run.App != forge.ActionsApp || !slices.Contains(required, run.Name) {
			continue
		}
		if run.CompletedAt.IsZero() {
			return time.Time{}
		}
		if run.CompletedAt.After(last) {
			last = run.CompletedAt
		}
	}
	return last
}

// shadowWaited is how long a shadow policy's check has held t, against shadowWaitMax: since the required
// checks went green, or since t began to wait when GitHub did not say when one of them did, which may end
// the wait early, with a maintainer and no evidence. No policy is judged before they are green.
func (r *Reconciler) shadowWaited(cfg *config.Config, t *v1alpha1.Task, c forge.Checks) time.Duration {
	since := greenAt(c, requiredFor(r.repo(cfg, t), t))
	if since.IsZero() {
		if t.Status.PhaseSince == nil {
			return 0
		}
		since = t.Status.PhaseSince.Time
	}
	return r.Now().Sub(since)
}

// unreported are the checks not reported as completed, which a wait verdict still waits on (a
// PENDING one counts: it has not finished): the required checks not yet SUCCESS,
// then the class's holdouts with no run of the name, or with one that has not succeeded, in config
// order, and its proof's check, each once.
func unreported(in ArmInputs, cl config.Class) []string {
	var out []string
	add := func(n string) {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	for _, n := range requiredFor(in.Cfg.RepositoryFor(in.Task.Spec.Repository), in.Task) {
		seen, ok := false, true
		for _, c := range in.Checks.Runs {
			if c.Name != n || c.App != forge.ActionsApp {
				continue
			}
			seen = true
			if c.State != "SUCCESS" {
				ok = false
				break
			}
		}
		if !seen || !ok {
			add(n)
		}
	}
	if cl.ReleaseAgeCheck != "" {
		if state, _ := in.Checks.StatusOf(cl.ReleaseAgeCheck); state != "SUCCESS" {
			add(cl.ReleaseAgeCheck)
		}
	}
	for _, n := range cl.HoldoutChecks {
		named := func(c forge.Check) bool { return c.Name == n }
		open := func(c forge.Check) bool { return named(c) && (c.State != "SUCCESS" || c.Conclusion != "SUCCESS") }
		if !slices.ContainsFunc(in.Checks.Runs, named) || slices.ContainsFunc(in.Checks.Runs, open) {
			add(n)
		}
	}
	if cl.Proof != nil {
		if _, wait := checksPassed([]string{cl.Proof.Check}, in.Proof.own(in.Checks)); wait {
			add(cl.Proof.Check)
		}
	}
	return out
}

// oracle (MC5, MC6): every finding was a link target in its file on the base and is none on the
// head, and every target the head moved is a finding's, moved to exactly the snapshot that
// finding gave: no same-host move, no other snapshot. A finding with no snapshot has no move.
// diffShape links-only (Validate) has already held the rest of the text and the targets' count.
// Only the head's files are walked here: a deleted file is refused by that shape's count check
// (mdlinks.Judge walks the base's paths too), so that check is not redundant. A diff Judge refuses
// gives no targets, so every finding reads open.
func oracle(_ config.Class, in ArmInputs) (string, bool) {
	fs := in.Task.Spec.Findings
	if len(fs) == 0 {
		return "oracle_finding_open", false // a task of an oracle class is its findings: none is no proof
	}
	moves := in.linkMoves()
	for _, f := range fs {
		if !slices.Contains(moves.Base[f.File], f.URL) || slices.Contains(moves.Head[f.File], f.URL) {
			return "oracle_finding_open", false
		}
	}
	for _, p := range slices.Sorted(maps.Keys(in.Files.Head)) {
		tb, th := moves.Base[p], moves.Head[p]
		if len(tb) != len(th) {
			return "oracle_unrequested", false
		}
		for i := range tb {
			if tb[i] == th[i] {
				continue
			}
			j := slices.IndexFunc(fs, func(f v1alpha1.Finding) bool { return f.File == p && f.URL == tb[i] })
			if j < 0 || fs[j].Archive == "" || th[i] != fs[j].Archive {
				return "oracle_unrequested", false
			}
		}
	}
	return "", false
}

// onDiff are the conditions that read the diff, which hold until it is read.
var onDiff = []string{"allowedFiles", "protectedFiles", "modifyOnly", "maxPatchFiles", "maxModifiedLines", "oracle", "proof"}

// onDiffFor is whether the condition reads the diff for this class (L8). Every diffShape does:
// links-only refuses an empty file list, just as the other shapes do.
func onDiffFor(c Condition, _ config.Class) bool {
	return slices.Contains(onDiff, c.Key) || c.Key == "diffShape" || c.Key == "holdoutChecks"
}

// rowOf names the decision record's string row a condition fills (AM8); the file conditions
// read the counts DecideArm records.
var rowOf = map[string]func(*decision.Rows) *string{
	"diffShape":       func(r *decision.Rows) *string { return &r.Shape },
	"releaseAgeCheck": func(r *decision.Rows) *string { return &r.Age },
	"holdoutChecks":   func(r *decision.Rows) *string { return &r.Holdout },
	"oracle":          func(r *decision.Rows) *string { return &r.Oracle },
	"proof":           func(r *decision.Rows) *string { return &r.Proof },
}

// declared checks the class's declared conditions in order: the first refusal, or "". It fills
// rows with what it read (AM8): "n/a" for a row the class does not declare, "ok" for one that
// held, the reason for the one that refused ("pending" for a release age still waiting), and ""
// for a declared row it did not reach or a diff row while the diff is unread.
func declared(cl config.Class, in ArmInputs, rows decision.Rows) (decision.Rows, string, bool) {
	for _, c := range Conditions() {
		if row, ok := rowOf[c.Key]; ok && !c.Declared(cl) && c.Key != "proof" { // proof= prints only when declared
			*row(&rows) = "n/a"
		}
	}
	for _, c := range Conditions() {
		if !c.Declared(cl) || (!in.DiffRead && onDiffFor(c, cl) && !(c.Key == "proof" && proofAwaited(cl, in))) {
			continue
		}
		reason, wait := c.Check(cl, in)
		if row, ok := rowOf[c.Key]; ok {
			*row(&rows) = cmp.Or(reason, "ok")
			if wait && c.Key == "releaseAgeCheck" {
				*row(&rows) = "pending"
			}
		}
		if c.Key == "proof" {
			rows.ProofDetail = proofDetail(cl, in)
		}
		if reason != "" {
			return rows, reason, wait
		}
	}
	return rows, "", false
}
