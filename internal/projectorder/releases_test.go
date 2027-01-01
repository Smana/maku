// SPDX-License-Identifier: Apache-2.0

package projectorder

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// project reads one issue a line: "ref#812 dropped after maku#1 maku#2:failed:v1". What an issue comes after is done
// when its own line says so, or when it has no line; with a colon it has to be released, and this is how far that is.
func project(t *testing.T, lines string) []v1alpha1.ProjectMember {
	t.Helper()
	issue := func(s string) (string, int32) {
		repo, n, _ := strings.Cut(s, "#")
		i, err := strconv.Atoi(n)
		if err != nil {
			t.Fatal(err)
		}
		return "acme/" + repo, int32(i) //nolint:gosec // a test's small number
	}
	var out []v1alpha1.ProjectMember
	work := map[string]string{}
	rows := strings.Split(strings.TrimSpace(lines), "\n")
	for _, row := range rows {
		f := strings.Fields(row)
		work[f[0]] = ""
		if len(f) > 1 && f[1] != "after" {
			work[f[0]] = f[1]
		}
	}
	for _, row := range rows {
		head, after, _ := strings.Cut(row, "after")
		it := strings.Fields(head)[0]
		m := v1alpha1.ProjectMember{Work: work[it]}
		m.Repository, m.Issue = issue(it)
		for _, by := range strings.Fields(after) {
			f := strings.Split(by, ":")
			b := v1alpha1.ProjectBlocker{Work: v1alpha1.WorkDone}
			if w, member := work[f[0]]; member {
				b.Work = w
			}
			b.Repository, b.Issue = issue(f[0])
			if len(f) > 1 {
				b.Release = &v1alpha1.ProjectRelease{State: f[1]}
			}
			if len(f) > 2 {
				b.Release.Version = f[2]
			}
			m.BlockedBy = append(m.BlockedBy, b)
		}
		out = append(out, m)
	}
	return out
}

// path is the project from top to bottom: each release before the step it comes before, what it gathers and who
// waits for it, then the step's issues, with what holds them back.
func path(members []v1alpha1.ProjectMember) string {
	places, releases := Order(members), Releases(members)
	name := func(repository string, n int32) string {
		return fmt.Sprintf("%s#%d", strings.TrimPrefix(repository, "acme/"), n)
	}
	var out []string
	for step := 1; step <= len(members); step++ {
		for _, r := range releases {
			if r.Step != step {
				continue
			}
			line := "release " + strings.TrimPrefix(r.Repository, "acme/") + " with"
			for _, b := range r.Gathers {
				line += fmt.Sprintf(" #%d %s", b.Issue, b.Release.State)
			}
			for i, j := range r.Holds {
				line += []string{" for ", " "}[min(i, 1)] + name(members[j].Repository, members[j].Issue)
			}
			out = append(out, line)
		}
		var at []string
		for i, p := range places {
			if p.Step != step {
				continue
			}
			m := name(members[i].Repository, members[i].Issue)
			if p.Why != "" {
				m += " (" + p.Why + ")"
			}
			if p.Shared {
				m += "*"
			}
			at = append(at, m)
		}
		if len(at) > 0 {
			out = append(out, fmt.Sprintf("%d: %s", step, strings.Join(at, ", ")))
		}
	}
	return strings.Join(out, "\n")
}

func TestReleases(t *testing.T) {
	for name, tc := range map[string]struct{ project, want string }{
		"the design's picture": {`
			maku#1231 done
			maku#1232 after maku#1231
			maku#1233 after maku#1231
			maku#1234 after maku#1232 maku#1233
			ref#812 after maku#1232:waiting
			ref#813 after maku#1233:waiting
			cnr#3160 after ref#812:waiting ref#813:waiting`, `
			1: maku#1231
			2: maku#1232, maku#1233
			3: maku#1234 (blocked)
			release maku with #1232 waiting #1233 waiting for ref#812 ref#813
			4: ref#812 (release)*, ref#813 (release)*
			release ref with #812 waiting #813 waiting for cnr#3160
			5: cnr#3160 (release)`},
		"a repository that publishes nothing makes no release": {`
			maku#1 done
			ref#2 after maku#1`, `
			1: maku#1
			2: ref#2`},
		"merged, and not released yet": {`
			maku#1 done
			ref#2 after maku#1:running:v1`, `
			1: maku#1
			release maku with #1 running for ref#2
			2: ref#2 (release)`},
		"once it is out it keeps its place and holds nothing back": {`
			maku#1 done
			ref#2 after maku#1:done:v1`, `
			1: maku#1
			release maku with #1 done
			2: ref#2`},
		"one version has one issue, and the next the other": {`
			maku#1 done
			maku#2
			ref#3 after maku#1:done:v1
			ref#4 after maku#2:waiting`, `
			1: maku#1, maku#2
			release maku with #1 done #2 waiting for ref#4
			2: ref#3, ref#4 (release)`},
		"a repository releases twice when what it gathers comes in two places": {`
			maku#1
			ref#2 after maku#1:waiting
			maku#3 after ref#2:waiting
			ref#4 after maku#3:waiting
			ref#5 after maku#1:waiting ref#4`, `
			1: maku#1
			release maku with #1 waiting for ref#2 ref#5
			2: ref#2 (release)
			release ref with #2 waiting for maku#3
			3: maku#3 (release)
			release maku with #3 waiting for ref#4
			4: ref#4 (release)
			5: ref#5 (blocked)`},
		"an issue that waits for two of one repository waits for the release that has both": {`
			maku#1
			maku#2 after maku#1
			ref#3 after maku#1:waiting
			ref#4 after maku#1:waiting maku#2:waiting`, `
			1: maku#1
			2: maku#2 (blocked)
			release maku with #1 waiting for ref#3
			3: ref#3 (release)
			release maku with #1 waiting #2 waiting for ref#4
			4: ref#4 (release)`},
		"an issue that waits for a release and for an issue is blocked": {`
			maku#1 done
			ref#2
			ref#3 after maku#1:waiting ref#2`, `
			1: maku#1, ref#2
			release maku with #1 waiting for ref#3
			2: ref#3 (blocked)`},
		"two repositories, one step": {`
			maku#1 done
			lib#2 done
			ref#3 after maku#1:waiting lib#2:failed:v2`, `
			1: maku#1, lib#2
			release lib with #2 failed for ref#3
			release maku with #1 waiting for ref#3
			2: ref#3 (release)`},
		"of an issue outside the project: it comes after what comes after nothing": {`
			ref#1
			ref#2 after maku#90:waiting`, `
			1: ref#1
			release maku with #90 waiting for ref#2
			2: ref#2 (release)`},
		"and it is the first thing to do when nothing else is": {`
			ref#2 after maku#90:waiting`, `
			release maku with #90 waiting for ref#2
			1: ref#2 (release)`},
		"what is done waits for no release": {`
			maku#1 done
			ref#2 done after maku#1:waiting
			ref#3 dropped after maku#1:waiting`, `
			1: maku#1
			release maku with #1 waiting
			2: ref#2, ref#3`},
		"a version that counts for one counts for all": {`
			maku#1 done
			ref#2 after maku#1:waiting
			ref#3 after maku#1:done:v1`, `
			1: maku#1
			release maku with #1 done for ref#2
			2: ref#2 (release), ref#3`},
		"two releases before one step: the one that can be made first, first": {`
			maku#1
			lib#2 after maku#1
			lib#5 after lib#2
			ref#3 after lib#2:waiting
			ref#4 after maku#1:waiting lib#5`, `
			1: maku#1
			2: lib#2 (blocked)
			3: lib#5 (blocked)
			release maku with #1 waiting for ref#4
			release lib with #2 waiting for ref#3
			4: ref#3 (release), ref#4 (blocked)`},
		"names compare without case, and what a release gathers goes by number": {`
			ref#3 after maku#2:waiting Maku#1:waiting`, `
			release maku with #1 waiting #2 waiting for ref#3
			1: ref#3 (release)`},
		"work that was reverted or dropped is not on its way to a release": {`
			maku#1 reverted
			maku#2 dropped
			ref#3 after maku#1:waiting
			ref#4 after maku#2:waiting`, `
			1: maku#1, maku#2
			release maku with #1 waiting #2 waiting for ref#3 ref#4
			2: ref#3 (blocked)*, ref#4 (blocked)*`},
		"two that wait for each other's release": {`
			maku#1 after ref#2:waiting
			ref#2 after maku#1:waiting`, `
			release maku with #1 waiting for ref#2
			release ref with #2 waiting for maku#1
			1: maku#1 (circle), ref#2 (circle)`},
	} {
		t.Run(name, func(t *testing.T) {
			want := strings.ReplaceAll(strings.TrimSpace(tc.want), "\t", "")
			if got := path(project(t, tc.project)); got != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}
