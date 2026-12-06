// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestTrustedSourcesConfig(t *testing.T) {
	src := func(body string) string { return "skills:\n  trustedSources:\n" + body }
	var nine strings.Builder
	for i := range 9 {
		fmt.Fprintf(&nine, "    - repo: acme/s%d\n", i)
	}
	for name, tc := range map[string]struct {
		block   string
		wantErr string
	}{
		"no block":                {block: ""},
		"a source":                {block: src("    - repo: anthropics/skills\n      ref: main\n      path: skills\n")},
		"ref and path default":    {block: src("    - repo: anthropics/skills\n")},
		"a tag with a slash":      {block: src("    - repo: acme/s\n      ref: release/v1\n")},
		"repo not owner/name":     {block: src("    - repo: skills\n"), wantErr: "skills.trustedSources[0].repo"},
		"repo with a url":         {block: src("    - repo: https://github.com/a/b\n"), wantErr: "skills.trustedSources[0].repo"},
		"repo dot dot":            {block: src("    - repo: acme/..\n"), wantErr: "skills.trustedSources[0].repo"},
		"path with dot dot":       {block: src("    - repo: acme/s\n      path: a/../b\n"), wantErr: "skills.trustedSources[0].path"},
		"path leading slash":      {block: src("    - repo: acme/s\n      path: /skills\n"), wantErr: "skills.trustedSources[0].path"},
		"ref with dot dot":        {block: src("    - repo: acme/s\n      ref: a..b\n"), wantErr: "skills.trustedSources[0].ref"},
		"ref empty segment":       {block: src("    - repo: acme/s\n      ref: a//b\n"), wantErr: "skills.trustedSources[0].ref"},
		"ref traversal":           {block: src("    - repo: acme/s\n      ref: a/../b\n"), wantErr: "skills.trustedSources[0].ref"},
		"nine sources":            {block: src(nine.String()), wantErr: "at most 8"},
		"duplicate repo and path": {block: src("    - repo: acme/s\n      path: skills\n    - repo: Acme/S\n      path: skills\n"), wantErr: "listed twice"},
		"same repo other path":    {block: src("    - repo: acme/s\n      path: a\n    - repo: acme/s\n      path: b\n")},
		"an unknown key":          {block: src("    - repo: acme/s\n      token: x\n"), wantErr: "token"},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Parse([]byte(good + tc.block))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want one naming %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.block == "" && len(c.Skills.TrustedSources) != 0 {
				t.Fatalf("sources = %v, want none", c.Skills.TrustedSources)
			}
		})
	}
}
