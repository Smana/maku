// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

func TestReadReleases(t *testing.T) {
	const wanted, glob = `releases: write the pattern of the tags that are versions, such as "v*"`, "is not a tag pattern"
	for name, tc := range map[string]struct {
		file string
		want Releases
		err  string
	}{
		"no key":                           {"factory: aws-0\n", "", ""},
		"a pattern":                        {"factory: aws-0\nreleases: \"v*\"\n", "v*", ""},
		"digits only":                      {"factory: aws-0\nreleases: v[0-9]*\n", "v[0-9]*", ""},
		"a folder of tags":                 {"factory: aws-0\nreleases: charts/maku/v?.*\n", "charts/maku/v?.*", ""},
		"nothing there":                    {"factory: aws-0\nreleases:\n", "", wanted},
		"an empty one":                     {"factory: aws-0\nreleases: \"\"\n", "", wanted},
		"a yes":                            {"factory: aws-0\nreleases: true\n", "", wanted},
		"a list":                           {"factory: aws-0\nreleases: [\"v*\"]\n", "", wanted},
		"a regular expression":             {"factory: aws-0\nreleases: ^v.*$\n", "", `releases: "^v.*$" ` + glob},
		"a filter of GitHub Actions":       {"factory: aws-0\nreleases: v[0-9]+.[0-9]+\n", "", `releases: "v[0-9]+.[0-9]+" ` + glob},
		"an open bracket":                  {"factory: aws-0\nreleases: \"v[0-9\"\n", "", glob},
		"a space":                          {"factory: aws-0\nreleases: v* w*\n", "", glob},
		"over 100 characters":              {"factory: aws-0\nreleases: " + strings.Repeat("v", 101) + "\n", "", glob},
		"a fault in the block beside it":   {"factory: aws-0\nreleases: \"v*\"\nworkflow: [careful]\n", "v*", ""},
		"a key written twice, not its own": {"factory: aws-0\nreleases: \"v*\"\nworkflow: {default: quick, default: careful}\n", "v*", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ReadReleases([]byte(tc.file))
			if got != tc.want || (err == nil) != (tc.err == "") || (err != nil && !strings.Contains(err.Error(), tc.err)) {
				t.Fatalf("read %q, %v, want %q and %q", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestReleasesHas(t *testing.T) {
	for _, tc := range []struct {
		pattern Releases
		tag     string
		want    bool
	}{
		{"v*", "v0.68.0", true},
		{"v*", "v0.68.0-rc.1", true}, // a release candidate counts (PJ3)
		{"v*", "0.68.0", false},
		{"v*", "charts/v1.0.0", false},
		{"v[0-9]*", "v1.0.0", true},
		{"v[0-9]*", "vnext", false},
		{"charts/maku/v*", "charts/maku/v1.0.0", true},
		{"charts/maku/v*", "v1.0.0", false},
		{"", "v0.68.0", false},
		{"", "", false},
	} {
		if got := tc.pattern.Has(tc.tag); got != tc.want {
			t.Errorf("%q has %q: %v, want %v", tc.pattern, tc.tag, got, tc.want)
		}
	}
}
