// SPDX-License-Identifier: Apache-2.0

package meaning_test

import (
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/meaning"
)

// CS2: a pattern is prose only when every path it can match, anchored as the gate anchors it, ends
// in a prose suffix. What cannot be proven prose is not prose.
func TestProseReadsEveryWayAPatternMatches(t *testing.T) {
	for p, want := range map[string]bool{
		`\.md$`:                      true,
		`^docs/.+\.md$`:              true,
		`^docs/.+\.mdx?$`:            true,
		`^.+\.(md|mdx|adoc|rst)$`:    true,
		`^.+\.(?:md|(?:r(?:st)))$`:   true,
		`^docs/.+\.[m]d[x]?$`:        true,
		`^(docs|website)/.+\.md$`:    true,
		`^docs/.+\.md`:               true, // the gate anchors the end
		`^README\.md$|^docs/.+\.md$`: true,

		`^charts/.*|^docs/.+\.md$`:   false,
		`^docs/.+\.md$|^charts/.*`:   false,
		`^docs/.+(\.md)?$`:           false,
		`^docs/.+\.(md|yaml)$`:       false,
		`^docs/.+\.((md|rst)|sh)$`:   false,
		`^docs/.+\.md.*$`:            false,
		`^docs/.+\.[a-z]+$`:          false,
		`^docs/.+\.[mM]d$`:           false,
		`(?i)^docs/.+\.md$`:          false, // admits .MD, which the gate does not count as prose
		`^docs/.+(?i:\.md)$`:         false,
		`^docs/.+.md$`:               false, // an unescaped dot admits "xmd"
		`^docs/.+\.md$\.sh$`:         false,
		`^docs/.+\.txt$`:             false,
		`^docs/.+\.md(\.gotmpl)*$`:   false,
		`^docs/.+\.mdx{0,2}$`:        false,
		`^docs/.+$`:                  false,
		`^docs/.+\.md$)|(^charts/.*`: false, // unbalanced: the gate's wrapper would change its meaning
		`(`:                          false,
		``:                           false,
	} {
		if got := meaning.Prose(config.Class{AllowedFiles: []string{p}}); got != want {
			t.Errorf("Prose(%q) = %v, want %v", p, got, want)
		}
	}
}

// Companion files are admitted beside the allowed ones (filefence.AllowedFiles), so they count too.
func TestProseCountsCompanionFiles(t *testing.T) {
	md := []string{`^docs/.+\.md$`}
	for name, tc := range map[string]struct {
		cl   config.Class
		want bool
	}{
		"prose companions":       {config.Class{AllowedFiles: md, CompanionFiles: []string{`^index\.md$`}}, true},
		"a yaml companion":       {config.Class{AllowedFiles: md, CompanionFiles: []string{`^index\.md$`, `^mkdocs\.yml$`}}, false},
		"narrowed, yaml beside":  {config.Class{AllowedFiles: []string{`^docs/`}, NarrowedFiles: md, CompanionFiles: []string{`^nav\.yaml$`}}, false},
		"only companions, prose": {config.Class{CompanionFiles: []string{`^index\.md$`}}, false},
	} {
		if got := meaning.Prose(tc.cl); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// config.Unchecked is Of's None, for every way a class can carry a signal.
func TestUncheckedIsNoSignal(t *testing.T) {
	for _, name := range []string{"docs-links", "docs"} {
		for _, cl := range []config.Class{{}, {DiffShape: "links-only"}, {DiffShape: "semver-patch"}, {DiffShape: "semver-minor"}, {DiffShape: "added-entry"},
			{Oracle: &config.Oracle{}}, {Requires: []string{"plan"}}, {Requires: []string{"tests"}}, {Requires: []string{"plan", "tests"}}} {
			if got := meaning.Unchecked(name, cl); got != (meaning.Of(name, cl) == meaning.None) {
				t.Errorf("%s %+v: %v", name, cl, got)
			}
		}
	}
}
