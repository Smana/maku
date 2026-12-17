// SPDX-License-Identifier: Apache-2.0

package projectwire

import (
	"errors"
	"strings"
	"testing"
)

func TestParseSelector(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want Selector
		bad  bool
	}{
		{"an id", "zrhrt6hq", Selector{ID: "zrhrt6hq"}, false},
		{"an id with spaces around it", "  zrhrt6hq\n", Selector{ID: "zrhrt6hq"}, false},
		{"owner/name#N", "acme/platform#412", Selector{Repository: "acme/platform", Issue: 412}, false},
		{"owner/name#N keeps the case it was typed in", "Acme/Platform#412", Selector{Repository: "Acme/Platform", Issue: 412}, false},
		{"the umbrella's URL", "https://github.com/acme/platform/issues/412", Selector{Repository: "acme/platform", Issue: 412}, false},
		{"a URL on another host", "https://ghe.example.com/acme/platform/issues/412", Selector{Repository: "acme/platform", Issue: 412}, false},
		{"a URL with a fragment and a trailing slash", "https://github.com/acme/platform/issues/412/#issuecomment-1", Selector{Repository: "acme/platform", Issue: 412}, false},
		{"empty", "", Selector{}, true},
		{"an id of the wrong alphabet", "ZRHRT6HQ", Selector{}, true},
		{"an id that is too long", "zrhrt6hqq", Selector{}, true},
		{"issue zero", "acme/platform#0", Selector{}, true},
		{"no number", "acme/platform#", Selector{}, true},
		{"a bare repository", "acme/platform", Selector{}, true},
		{"a pull request URL", "https://github.com/acme/platform/pull/412", Selector{}, true},
		{"http", "http://github.com/acme/platform/issues/412", Selector{}, true},
		{"a URL with credentials", "https://user:pw@github.com/acme/platform/issues/412", Selector{}, true},
		{"a URL with a longer path", "https://github.com/acme/platform/issues/412/events", Selector{}, true},
		{"a title", "SSO for tenants", Selector{}, true},
		{"over the bound", "acme/" + strings.Repeat("a", MaxSelector) + "#1", Selector{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseSelector(tc.in)
			if tc.bad {
				if !errors.Is(err, ErrSelector) {
					t.Fatalf("ParseSelector(%q) = %+v, %v, want ErrSelector", tc.in, got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("ParseSelector(%q) = %+v, %v, want %+v", tc.in, got, err, tc.want)
			}
		})
	}
}

func TestSelectorMatches(t *testing.T) {
	for _, tc := range []struct {
		name string
		sel  Selector
		want bool
	}{
		{"its id", Selector{ID: "zrhrt6hq"}, true},
		{"another id", Selector{ID: "aaaaaaaa"}, false},
		{"its umbrella", Selector{Repository: "acme/platform", Issue: 412}, true},
		{"its umbrella in another case", Selector{Repository: "ACME/Platform", Issue: 412}, true},
		{"another issue of the repository", Selector{Repository: "acme/platform", Issue: 413}, false},
		{"another repository", Selector{Repository: "acme/web", Issue: 412}, false},
		{"the zero selector names nothing", Selector{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.sel.Matches("zrhrt6hq", "acme/platform", 412); got != tc.want {
				t.Fatalf("%+v: got %v, want %v", tc.sel, got, tc.want)
			}
		})
	}
}

func TestSameOwner(t *testing.T) {
	for _, tc := range []struct {
		name             string
		umbrella, member string
		want             bool
	}{
		{"one repository", "acme/platform", "acme/platform", true},
		{"two repositories of one owner", "acme/platform", "acme/web", true},
		{"the owner compares as GitHub does", "Acme/platform", "acme/web", true},
		{"another owner", "acme/platform", "other/web", false},
		{"a longer owner with the same prefix", "acme/platform", "acme-labs/web", false},
		{"no slash", "acme", "acme/web", false},
		{"empty", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SameOwner(tc.umbrella, tc.member); got != tc.want {
				t.Fatalf("SameOwner(%q, %q) = %v, want %v", tc.umbrella, tc.member, got, tc.want)
			}
		})
	}
}
