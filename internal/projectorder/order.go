// SPDX-License-Identifier: Apache-2.0

// Package projectorder is the order of a project's issues: the step each one is in, and what its links say holds
// it back. It is pure and reads the Project's members only, whoever looks, so the web page, `maku project`, the
// MCP tool and the factory tell one story. What a viewer may read of it is internal/projectview's.
package projectorder

import (
	"fmt"
	"slices"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectwire"
)

// Place is where one issue stands.
type Place struct {
	// Step is one more than the highest step among the issues it comes after, 1 for one that comes after none.
	// Finished ones count, so a step keeps its number. Issues that wait for each other share theirs.
	Step int
	// Why is what holds it back: projectwire.ReasonCircle, ReasonHidden or ReasonBlocked, the first that holds.
	// Empty when nothing does, and for an issue that is finished.
	Why string
	// By are the issues to name: for a circle those on it, this one included, in the members' order; for
	// ReasonBlocked those that are not done, in the links' order.
	By []v1alpha1.ProjectBlocker
	// Holds are the members it holds back, by index: those that come right after it.
	Holds []int
}

// Order is each member's place, by index.
func Order(members []v1alpha1.ProjectMember) []Place {
	at := map[string]int{}
	for i, m := range members {
		at[name(m.Repository, m.Issue)] = i
	}
	out := make([]Place, len(members))
	links, waits := make([][]int, len(members)), make([][]int, len(members)) // all of them, and those not done yet
	for i, m := range members {
		finished := m.Work == v1alpha1.WorkDone || m.Work == v1alpha1.WorkDropped
		for _, b := range m.BlockedBy {
			j, member := at[name(b.Repository, b.Issue)]
			holds := !finished && b.Work != v1alpha1.WorkDone
			if member {
				links[i] = append(links[i], j)
			}
			if member && holds {
				waits[i], out[j].Holds = append(waits[i], j), append(out[j].Holds, i)
			}
			if holds {
				out[i].Why, out[i].By = projectwire.ReasonBlocked, append(out[i].By, b)
			}
		}
		if !finished && m.HiddenBlockers > 0 {
			out[i].Why, out[i].By = projectwire.ReasonHidden, nil
		}
	}

	after := reach(links)
	var step func(i int) int
	step = func(i int) int {
		if out[i].Step == 0 {
			out[i].Step = 1
			for j := range members {
				if after[i][j] && !after[j][i] { // not on a circle with it: this ends
					out[i].Step = max(out[i].Step, step(j)+1)
				}
			}
		}
		return out[i].Step
	}
	behind := reach(waits)
	for i := range members {
		step(i)
		if !behind[i][i] {
			continue
		}
		out[i].Why, out[i].By = projectwire.ReasonCircle, nil
		for j, m := range members {
			if behind[i][j] && behind[j][i] {
				out[i].By = append(out[i].By, v1alpha1.ProjectBlocker{Repository: m.Repository, Issue: m.Issue, Work: m.Work})
			}
		}
	}
	return out
}

// reach is, for each i, every j its links lead to, directly or through others: itself only on a circle.
func reach(links [][]int) [][]bool {
	out := make([][]bool, len(links))
	for i := range links {
		out[i] = make([]bool, len(links))
		for next := slices.Clone(links[i]); len(next) > 0; {
			j := next[len(next)-1]
			next = next[:len(next)-1]
			if !out[i][j] {
				out[i][j] = true
				next = append(next, links[j]...)
			}
		}
	}
	return out
}

// name is an issue across repositories; GitHub compares their names without case.
func name(repository string, issue int32) string {
	return fmt.Sprintf("%s#%d", strings.ToLower(repository), issue)
}
