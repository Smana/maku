// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/preflight"
)

// mergeBranch is the one branch the merge gate merges into.
const mergeBranch = "main"

// actionsSlug is GitHub Actions' App slug: the gate counts a check only when that App posted it.
const actionsSlug = "github-actions"

// branchRefusal says why Maku cannot merge into branch; "" when it can.
func branchRefusal(branch string) string {
	if branch == mergeBranch {
		return ""
	}
	return fmt.Sprintf("its default branch is %s: Maku merges into main only", branch)
}

// checksRefusal says which of checks the merge gate would never count, from what CI posted on main's
// head: a check run of another App, or a commit status. "" when none is. A check main's head does not
// show is not refused: it may run on pull requests only. err is a head that cannot be read.
func (r Maku) checksRefusal(ctx context.Context, repo string, checks []string) (string, error) {
	head := "repos/" + repo + "/commits/" + mergeBranch
	var runs struct {
		CheckRuns []struct {
			Name string `json:"name"`
			App  struct {
				Slug string `json:"slug"`
			} `json:"app"`
		} `json:"check_runs"`
	}
	if err := r.ghJSON(ctx, head+"/check-runs?per_page=100", &runs); err != nil {
		return "", err
	}
	var status struct {
		Statuses []struct {
			Context string `json:"context"`
		} `json:"statuses"`
	}
	if err := r.ghJSON(ctx, head+"/status?per_page=100", &status); err != nil {
		return "", err
	}
	actions, other := map[string]bool{}, map[string]bool{}
	for _, c := range runs.CheckRuns {
		if c.App.Slug == actionsSlug {
			actions[c.Name] = true
		} else {
			other[c.Name] = true
		}
	}
	for _, s := range status.Statuses {
		other[s.Context] = true
	}
	foreign := slices.DeleteFunc(slices.Clone(checks), func(c string) bool { return actions[c] || !other[c] })
	if len(foreign) == 0 {
		return "", nil
	}
	return strings.Join(foreign, ", ") + " is not posted by GitHub Actions: Maku merges on GitHub Actions checks only", nil
}

// mergeTargetLine is repo check's line for the two limits repo add refuses on. The checks are the
// Repository's own; without a Repository only the branch is read.
func (r Maku) mergeTargetLine(ctx context.Context, repo string, obj *factoryv1.Repository) repoLine {
	line := func(o preflight.Outcome, code, msg string) repoLine {
		return repoLine{check: "merge-target", outcome: o, code: code, message: msg}
	}
	g, err := r.readRepo(ctx, repo)
	if err != nil {
		return line(preflight.Warn, "merge_target_unread", err.Error())
	}
	if why := branchRefusal(g.DefaultBranch); why != "" {
		return line(preflight.Fail, "branch_not_main", why)
	}
	if obj == nil || obj.Spec.Merge == nil || len(obj.Spec.Merge.RequiredChecks) == 0 {
		return line(preflight.Pass, "", "main")
	}
	why, err := r.checksRefusal(ctx, repo, obj.Spec.Merge.RequiredChecks)
	switch {
	case err != nil:
		return line(preflight.Warn, "merge_target_unread", "cannot read what posted the checks on main: "+err.Error())
	case why != "":
		return line(preflight.Fail, "checks_not_actions", why)
	}
	return line(preflight.Pass, "", "main, on GitHub Actions checks")
}
