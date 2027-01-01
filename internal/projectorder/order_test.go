// SPDX-License-Identifier: Apache-2.0

package projectorder

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

const home = "acme/platform"

// issue is a member of the project; its links take their work from the member they name, as a mirror's do.
func issue(n int32, work string, after ...v1alpha1.ProjectBlocker) v1alpha1.ProjectMember {
	return v1alpha1.ProjectMember{Repository: home, Issue: n, State: v1alpha1.ProjectOpen, Work: work, BlockedBy: after}
}

func on(n int32) v1alpha1.ProjectBlocker { return v1alpha1.ProjectBlocker{Repository: home, Issue: n} }

func outside(n int32, work string) v1alpha1.ProjectBlocker {
	return v1alpha1.ProjectBlocker{Repository: "acme/web", Issue: n, Work: work}
}

func hidden(m v1alpha1.ProjectMember, n int32) v1alpha1.ProjectMember {
	m.HiddenBlockers = n
	return m
}

// told is every member's place: "3 in step 2 blocked by 1, 2", with "holds 4" when others wait for it.
func told(members []v1alpha1.ProjectMember) string {
	work := map[int32]string{}
	for _, m := range members {
		work[m.Issue] = m.Work
	}
	for i := range members {
		for j, b := range members[i].BlockedBy {
			if b.Repository != "acme/web" {
				members[i].BlockedBy[j].Work = work[b.Issue]
			}
		}
	}
	var out []string
	for i, p := range Order(members) {
		line := fmt.Sprintf("%d in step %d", members[i].Issue, p.Step)
		if p.Why != "" {
			line += " " + p.Why
		}
		by := make([]string, 0, len(p.By))
		for _, b := range p.By {
			by = append(by, fmt.Sprintf("%d%s", b.Issue, strings.TrimSuffix(" "+b.Work, " ")))
		}
		if len(by) > 0 {
			line += " by " + strings.Join(by, ", ")
		}
		holds := make([]string, 0, len(p.Holds))
		for _, j := range p.Holds {
			holds = append(holds, strconv.Itoa(int(members[j].Issue)))
		}
		if len(holds) > 0 {
			line += " holds " + strings.Join(holds, ", ")
		}
		out = append(out, line)
	}
	return strings.Join(out, "; ")
}

func TestOrder(t *testing.T) {
	const done, dropped, reverted = v1alpha1.WorkDone, v1alpha1.WorkDropped, v1alpha1.WorkReverted
	elsewhere := on(1)
	elsewhere.Repository = "Acme/Platform"
	for name, tc := range map[string]struct {
		members []v1alpha1.ProjectMember
		want    string
	}{
		"no issue": {nil, ""},
		"no link, as in a mirror from before links": {
			[]v1alpha1.ProjectMember{issue(1, ""), issue(2, done)},
			"1 in step 1; 2 in step 1",
		},
		"one more than the highest step among its blockers": {
			[]v1alpha1.ProjectMember{issue(4, "", on(1), on(3)), issue(3, "", on(2)), issue(2, "", on(1)), issue(1, "")},
			"4 in step 4 blocked by 1, 3; 3 in step 3 blocked by 2 holds 4; 2 in step 2 blocked by 1 holds 3; 1 in step 1 holds 4, 2",
		},
		"a blocker that is done keeps its step and holds nothing back": {
			[]v1alpha1.ProjectMember{issue(1, done), issue(2, "", on(1)), issue(3, "", on(1), on(2))},
			"1 in step 1; 2 in step 2 holds 3; 3 in step 3 blocked by 2",
		},
		"a dropped and a reverted blocker hold": {
			[]v1alpha1.ProjectMember{issue(1, dropped), issue(2, reverted), issue(3, "", on(1), on(2))},
			"1 in step 1 holds 3; 2 in step 1 holds 3; 3 in step 2 blocked by 1 dropped, 2 reverted",
		},
		"nothing holds back an issue that is done, or dropped": {
			[]v1alpha1.ProjectMember{issue(1, ""), issue(2, done, on(1)), hidden(issue(3, dropped, on(1)), 1)},
			"1 in step 1; 2 in step 2; 3 in step 2",
		},
		"a blocker outside the project makes no step": {
			[]v1alpha1.ProjectMember{issue(1, "", outside(90, "")), issue(2, "", outside(91, done))},
			"1 in step 1 blocked by 90; 2 in step 1",
		},
		"a blocker Maku cannot see comes before those it waits for": {
			[]v1alpha1.ProjectMember{issue(1, ""), hidden(issue(2, "", on(1)), 2)},
			"1 in step 1 holds 2; 2 in step 2 hidden",
		},
		"two issues that wait for each other share a step, and the next waits for them": {
			[]v1alpha1.ProjectMember{issue(1, ""), issue(2, "", on(1), on(3)), issue(3, "", on(2)), issue(4, "", on(3))},
			"1 in step 1 holds 2; 2 in step 2 circle by 2, 3 holds 3; 3 in step 2 circle by 2, 3 holds 2, 4; 4 in step 3 blocked by 3",
		},
		"an issue that waits for itself": {
			[]v1alpha1.ProjectMember{issue(1, "", on(1))},
			"1 in step 1 circle by 1 holds 1",
		},
		"a circle comes before a blocker Maku cannot see": {
			[]v1alpha1.ProjectMember{hidden(issue(1, "", on(2)), 1), issue(2, "", on(1))},
			"1 in step 1 circle by 1, 2 holds 2; 2 in step 1 circle by 1, 2 holds 1",
		},
		"a circle ends once one of its issues is done": {
			[]v1alpha1.ProjectMember{issue(1, done, on(2)), issue(2, "", on(1))},
			"1 in step 1; 2 in step 1",
		},
		"an issue that was dropped waits for nothing, so it makes no circle": {
			[]v1alpha1.ProjectMember{issue(1, dropped, on(2)), issue(2, "", on(1))},
			"1 in step 1 holds 2; 2 in step 1 blocked by 1 dropped",
		},
		"GitHub compares repository names without case": {
			[]v1alpha1.ProjectMember{issue(1, ""), {Repository: "acme/web", Issue: 7, BlockedBy: []v1alpha1.ProjectBlocker{elsewhere}}},
			"1 in step 1 holds 7; 7 in step 2 blocked by 1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := told(tc.members); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

// A project holds a hundred issues: in one line, the last is in step 100; all waiting for each other, they
// share one step.
func TestOrderAtTheProjectsBound(t *testing.T) {
	line, ring := make([]v1alpha1.ProjectMember, 100), make([]v1alpha1.ProjectMember, 100)
	for i := range line {
		n := int32(i + 1)
		line[i], ring[i] = issue(n, ""), issue(n, "", on(n%100+1))
		if i > 0 {
			line[i].BlockedBy = []v1alpha1.ProjectBlocker{on(n - 1)}
		}
	}
	if p := Order(line)[99]; p.Step != 100 || len(p.By) != 1 {
		t.Errorf("the last of the line = %+v", p)
	}
	for _, p := range Order(ring) {
		if p.Step != 1 || len(p.By) != 100 {
			t.Fatalf("one of the ring = step %d, with %d", p.Step, len(p.By))
		}
	}
}
