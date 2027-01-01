// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

func TestParseDependsOn(t *testing.T) {
	for name, tc := range map[string]struct {
		body      string
		self      int
		want      []int32
		elsewhere string
	}{
		"none": {
			body: "plain issue body",
			self: 10,
			want: nil,
		},
		"single": {
			body: "Waits for #12\n\n<!-- maku depends-on: #12 -->",
			self: 13,
			want: []int32{12},
		},
		"multiple dedup and self excluded": {
			body: "<!-- maku depends-on: #12, #13, #12, #15 -->",
			self: 15,
			want: []int32{12, 13},
		},
		"capped at four": {
			body: "<!-- maku depends-on: #1, #2, #3, #4, #5, #6 -->",
			self: 99,
			want: []int32{1, 2, 3, 4},
		},
		"case insensitive spacing": {
			body: "<!--   MAKU depends-on:   #7, #8  -->",
			self: 9,
			want: []int32{7, 8},
		},
		"this repository, by its name": {
			body: "<!-- maku depends-on: smana/Cloud-Native-Ref#12, #13 -->",
			self: 14,
			want: []int32{12, 13},
		},
		"another repository": {
			body:      "<!-- maku depends-on: #11, acme/lib#12 -->",
			self:      13,
			want:      []int32{11},
			elsewhere: "acme/lib#12",
		},
		"another repository, with no owner": {
			body:      "<!-- maku depends-on: lib#12 -->",
			self:      13,
			elsewhere: "lib#12",
		},
		"another repository, after four": {
			body:      "<!-- maku depends-on: #1, #2, #3, #4, acme/lib#5 -->",
			self:      99,
			want:      []int32{1, 2, 3, 4},
			elsewhere: "acme/lib#5",
		},
		"another repository, bounded issue digits": {
			body:      "<!-- maku depends-on: acme/lib#" + strings.Repeat("9", 500) + " -->",
			self:      13,
			elsewhere: "acme/lib#999999999",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, elsewhere := ParseDependsOn(tc.body, "Smana/cloud-native-ref", tc.self)
			if !slices.Equal(got, tc.want) || elsewhere != tc.elsewhere {
				t.Fatalf("ParseDependsOn() = %v, %q, want %v, %q", got, elsewhere, tc.want, tc.elsewhere)
			}
		})
	}
}

// F6: acme/lib#12 is no issue of this repository. The label is refused once, in words that say what to do,
// and the same issue without that line starts.
func TestAnIssueOfAnotherRepositoryIsNotWaitedFor(t *testing.T) {
	f := forgetest.NewFake()
	labelled(f, 7, "Smana")
	f.SetIssue(forge.Issue{Number: 7, Title: "Use the new parser", Body: "docs/a.md is parsed twice.\n\n<!-- maku depends-on: acme/lib#12 -->"})
	p, c := poller(t, f)
	for range 2 {
		if err := p.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.SetLabeled("factory/ready", forge.Item{Number: 7})
	}
	said := f.Comments(7)
	if len(tasks(t, c)) != 0 || len(f.Removed(7)) != 2 || len(said) != 1 ||
		!strings.Contains(said[0], "Maku can't wait for `acme/lib#12` yet. Start this issue once that work is done, without that line.") {
		t.Fatalf("%d tasks, removed %q, said %q", len(tasks(t, c)), f.Removed(7), said)
	}
	f.SetIssue(forge.Issue{Number: 7, Title: "Use the new parser", Body: "docs/a.md is parsed twice."})
	if err := p.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := tasks(t, c); len(got) != 1 || len(got[0].Spec.DependsOn) != 0 {
		t.Fatalf("%+v", got)
	}
}
