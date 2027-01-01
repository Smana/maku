// SPDX-License-Identifier: Apache-2.0

package forgetest

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
)

// A link that is there is never added again, and a failure keeps what was added before it: the second
// call finishes the first.
func TestLinksAddsOnlyWhatIsMissing(t *testing.T) {
	platform, web := NewFake(), NewFake()
	platform.SetIssue(forge.Issue{Number: 412, ID: 9412})
	platform.SetIssue(forge.Issue{Number: 413, ID: 9413})
	web.SetIssue(forge.Issue{Number: 7, ID: 9007})
	web.SetIssue(forge.Issue{Number: 8, ID: 9008})
	umbrella, claim := forge.IssueRef{Repository: "acme/platform", Number: 412}, forge.IssueRef{Repository: "acme/platform", Number: 413}
	login, logout := forge.IssueRef{Repository: "acme/web", Number: 7}, forge.IssueRef{Repository: "Acme/Web", Number: 8}
	link := func() error {
		l := forge.NewLinks(map[string]forge.LinkRepo{"acme/platform": platform, "acme/web": web})
		if err := l.SubIssues(t.Context(), umbrella, []forge.IssueRef{claim, login, logout}); err != nil {
			return err
		}
		return l.BlockedBy(t.Context(), logout, []forge.IssueRef{claim, login})
	}
	added := func(f *Fake, prefix string) []string {
		return slices.DeleteFunc(f.Calls(), func(c string) bool { return !strings.HasPrefix(c, prefix) })
	}

	platform.SetSubIssues(412, forge.SubIssue{ID: 9413, Repository: "acme/platform", Number: 413})
	down := errors.New("github is down")
	web.FailBlockedBy(down)
	if err := link(); !errors.Is(err, down) {
		t.Fatalf("err = %v, want GitHub's", err)
	}
	if got, want := added(platform, "sub-issue "), []string{"sub-issue 412 9007", "sub-issue 412 9008"}; !slices.Equal(got, want) {
		t.Fatalf("sub-issues added %q, want %q: 413 was there", got, want)
	}

	web.FailBlockedBy(nil)
	for range 2 {
		if err := link(); err != nil {
			t.Fatal(err)
		}
	}
	if got := added(platform, "sub-issue "); len(got) != 2 {
		t.Fatalf("sub-issues added %q: a second call adds none", got)
	}
	if got, want := added(web, "add-blocked-by "), []string{"add-blocked-by 8 9413", "add-blocked-by 8 9413", "add-blocked-by 8 9007"}; !slices.Equal(got, want) {
		t.Fatalf("blockers added %q, want %q: the first one failed", got, want)
	}

	l := forge.NewLinks(map[string]forge.LinkRepo{"acme/platform": platform})
	if err := l.BlockedBy(t.Context(), login, []forge.IssueRef{claim}); !errors.Is(err, forge.ErrNoConnection) {
		t.Fatalf("an issue of a repository without a connection: %v", err)
	}
}
