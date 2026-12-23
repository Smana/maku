// SPDX-License-Identifier: Apache-2.0

package meaning_test

import (
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/meaning"
)

// CS2: a live binding of a policy nothing checks, and that is not prose, is served in shadow with
// the reason its status shows. Everything else is served as written.
func TestServe(t *testing.T) {
	live := func(files ...string) config.Class { return config.Class{Live: true, AllowedFiles: files} }
	with := func(cl config.Class, f func(*config.Class)) config.Class { f(&cl); return cl }
	for name, tc := range map[string]struct {
		policy string
		cl     config.Class
		held   bool
	}{
		"prose":                {"docs", live(`^docs/.+\.md$`), false},
		"prose by the binding": {"docs", with(live(`^docs/`), func(c *config.Class) { c.NarrowedFiles = []string{`^docs/.+\.mdx?$`} }), false},
		"code":                 {"alert-rules", live(`^observability/.+\.ya?ml$`), true},
		"prose and code":       {"docs", live(`\.md$`, `\.go$`), true},
		"no files named":       {"anything", live(), true},
		"a diff shape":         {"links", with(live(), func(c *config.Class) { c.DiffShape = "links-only" }), false},
		"a built-in shape":     {"docs-links", live(), false},
		"a plan and tests":     {"feature", with(live(`\.go$`), func(c *config.Class) { c.Requires = []string{"plan", "tests"} }), false},
		"a plan and tests no adopted pull request runs": {"feature", with(live(`\.go$`), func(c *config.Class) {
			c.Requires, c.Author = []string{"plan", "tests"}, &config.Author{Adopt: &config.Adopt{Logins: []string{"x[bot]"}}}
		}), true},
		// A rendered proof strengthens a semver shape, which stays the signal: the meaning is checked.
		"a semver patch with a rendered proof": {"deps", with(live(`\.ya?ml$`), func(c *config.Class) {
			c.DiffShape, c.Proof = "semver-patch", &config.Proof{Kind: config.ProofRendered}
		}), false},
		"a semver minor with a rendered proof": {"deps", with(live(`\.ya?ml$`), func(c *config.Class) {
			c.DiffShape, c.Proof = "semver-minor", &config.Proof{Kind: config.ProofRendered}
		}), false},
		"already in shadow":         {"alert-rules", config.Class{Shadow: true, AllowedFiles: []string{`\.yaml$`}}, false},
		"the factory's own reverts": {"revert", live(), false},
	} {
		t.Run(name, func(t *testing.T) {
			got, held := meaning.Serve(tc.policy, tc.cl)
			if tc.cl.Proof != nil && meaning.Unchecked(tc.policy, tc.cl) {
				t.Fatal("a rendered proof checks the meaning")
			}
			if (held != nil) != tc.held || got.Live != (tc.cl.Live && !tc.held) || got.Shadow != (tc.cl.Shadow || tc.held) {
				t.Fatalf("%+v %+v", got, held)
			}
			if s := meaning.Of(tc.policy, tc.cl); (s == meaning.None) != (meaning.Unchecked(tc.policy, tc.cl) || tc.policy == "revert") {
				t.Fatalf("the signal says %s", s)
			}
			if held != nil && strings.Contains(held.Message, "plan and tests") == tc.cl.Adopted() {
				t.Fatalf("a way out it has not, or none: %s", held.Message)
			}
			if s := meaning.Build(meaning.Input{Name: tc.policy, Class: tc.cl, Mode: config.ModeLive}); held != nil && strings.Contains(s.Text, "plan and tests") == tc.cl.Adopted() {
				t.Fatalf("a way out it has not, or none: %s", s.Text)
			}
			if held != nil && held.Reason != config.ReasonUnchecked {
				t.Fatalf("%+v", held)
			}
		})
	}
}

func TestProsePath(t *testing.T) {
	for p, want := range map[string]bool{"docs/a.md": true, "a.mdx": true, "a.rst": true, "a.adoc": true, "requirements.txt": false, "CMakeLists.txt": false,
		"docs/conf.py": false, "Makefile": false, "a.md.go": false, "docs/a.MD": false} {
		if got := meaning.ProsePath(p); got != want {
			t.Errorf("%s: %v", p, got)
		}
	}
}
