// SPDX-License-Identifier: Apache-2.0

package app

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"strconv"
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

// checksRefusal reads what CI posted on main's head under each of checks. why names those the merge
// gate would never count: a check run of another App and none of Actions, or a commit status alone; ""
// when there is none. unseen are the checks main's head does not show: not refused, since they may run
// on pull requests only. A read that fails takes back no refusal: why then says what was not read. err
// is a failed read when nothing is refused.
func (r Maku) checksRefusal(ctx context.Context, repo string, checks []string) (why string, unseen []string, err error) {
	head := "repos/" + repo + "/commits/" + mergeBranch
	var foreign, noRun, refused []string
	var unread error // the first read that failed
	for _, name := range checks {
		var runs struct {
			CheckRuns []struct {
				App struct {
					Slug string `json:"slug"`
				} `json:"app"`
			} `json:"check_runs"`
		}
		// By name: a head can hold more runs than one page.
		q := url.Values{"check_name": {name}, "per_page": {strconv.Itoa(ghPage)}}
		if err := r.ghJSON(ctx, head+"/check-runs?"+q.Encode(), &runs); err != nil {
			unread = cmp.Or(unread, err)
			continue
		}
		actions := false
		for _, c := range runs.CheckRuns {
			actions = actions || c.App.Slug == actionsSlug
		}
		switch {
		case len(runs.CheckRuns) == 0:
			noRun = append(noRun, name)
		case !actions:
			foreign = append(foreign, name)
		}
	}
	if len(foreign) > 0 {
		refused = append(refused, strings.Join(foreign, ", ")+" is not posted by GitHub Actions")
	}
	if len(noRun) > 0 {
		statuses, err := r.commitStatuses(ctx, head)
		unread = cmp.Or(unread, err)
		for _, name := range noRun {
			if statuses[name] {
				refused = append(refused, fmt.Sprintf("on main's head, `%s` is a commit status", name))
			} else {
				unseen = append(unseen, name)
			}
		}
	}
	if len(refused) == 0 {
		if unread != nil {
			return "", nil, unread
		}
		return "", unseen, nil
	}
	why = strings.Join(refused, "; ") + ": Maku merges on GitHub Actions checks only"
	if unread != nil {
		why += fmt.Sprintf(" (not read: %v)", unread)
	}
	return why, unseen, nil
}

// ghPage is the size of a GitHub page, the largest it serves.
const ghPage = 100

// commitStatuses are the contexts of the commit statuses on head, every page read. With an
// error, those of the pages read before it.
func (r Maku) commitStatuses(ctx context.Context, head string) (map[string]bool, error) {
	contexts := map[string]bool{}
	for page := 1; ; page++ {
		var status struct {
			Statuses []struct {
				Context string `json:"context"`
			} `json:"statuses"`
		}
		if err := r.ghJSON(ctx, fmt.Sprintf("%s/status?per_page=%d&page=%d", head, ghPage, page), &status); err != nil {
			return contexts, err
		}
		for _, s := range status.Statuses {
			contexts[s.Context] = true
		}
		if len(status.Statuses) < ghPage {
			return contexts, nil
		}
	}
}

// mergeTargetLine is repo check's line for the two limits repo add refuses on. The checks are the
// Repository's as the factory resolved them, the Factory's mergeDefaults applied; before it did, only
// the branch is read, and the line warns.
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
	if obj == nil || obj.Status.Merge == nil {
		return line(preflight.Warn, "merge_checks_unread", "main; its required checks were not read: no Repository status names them yet")
	}
	why, unseen, err := r.checksRefusal(ctx, repo, obj.Status.Merge.RequiredChecks)
	switch {
	case err != nil:
		return line(preflight.Warn, "merge_target_unread", "cannot read what posted the checks on main: "+err.Error())
	case why != "":
		return line(preflight.Fail, "checks_not_actions", why)
	case len(unseen) > 0:
		return line(preflight.Pass, "", "main; not seen on main's head: "+strings.Join(unseen, ", ")+" (a check may run on pull requests only)")
	}
	return line(preflight.Pass, "", "main, on GitHub Actions checks")
}
