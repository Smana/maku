// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/skills"
)

func TestPublicSkillsLink(t *testing.T) {
	for name, tc := range map[string]struct {
		stacks    []string
		wantNil   bool
		wantLabel string
		wantQ     string
		wantList  []string
	}{
		"single known stack": {
			stacks:    []string{"terraform"},
			wantLabel: "Browse public Terraform skills on GitHub",
			wantQ:     "SKILL.md terraform",
			wantList:  []string{"terraform"},
		},
		"two known stacks": {
			stacks:    []string{"go", "kubernetes"},
			wantLabel: "Browse public Go and Kubernetes skills on GitHub",
			wantQ:     "SKILL.md go kubernetes",
			wantList:  []string{"go", "kubernetes"},
		},
		"three stacks with oxford-free conjunction": {
			stacks:    []string{"go", "kubernetes", "helm"},
			wantLabel: "Browse public Go, Kubernetes and Helm skills on GitHub",
			wantQ:     "SKILL.md go kubernetes helm",
			wantList:  []string{"go", "kubernetes", "helm"},
		},
		"bounded to three stacks and deduplicated case-insensitively": {
			stacks:    []string{"Go", "go", "kubernetes", "helm", "terraform", "rust"},
			wantLabel: "Browse public Go, Kubernetes and Helm skills on GitHub",
			wantQ:     "SKILL.md go kubernetes helm",
			wantList:  []string{"go", "kubernetes", "helm"},
		},
		"custom clean slug is title-cased": {
			stacks:    []string{"elixir"},
			wantLabel: "Browse public Elixir skills on GitHub",
			wantQ:     "SKILL.md elixir",
			wantList:  []string{"elixir"},
		},
		"empty input returns nil": {
			stacks:  nil,
			wantNil: true,
		},
		"query injection attempts are dropped": {
			stacks: []string{
				"terraform org:evil",
				`foo" OR repo:bar/baz`,
				"../etc/passwd",
				"AND",
				"or",
				"not",
				"a\nb",
				strings.Repeat("a", 40),
				"kubernetes",
			},
			wantLabel: "Browse public Kubernetes skills on GitHub",
			wantQ:     "SKILL.md kubernetes",
			wantList:  []string{"kubernetes"},
		},
		"all unsafe inputs return nil": {
			stacks:  []string{"repo:evil/skills", "a b", "OR", "", "foo?bar=1"},
			wantNil: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := PublicSkillsLink(tc.stacks)
			if tc.wantNil {
				if got != nil {
					t.Fatalf("PublicSkillsLink = %+v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatal("PublicSkillsLink = nil, want non-nil")
			}
			if got.Label != tc.wantLabel {
				t.Errorf("Label = %q, want %q", got.Label, tc.wantLabel)
			}
			if !reflect.DeepEqual(got.Stacks, tc.wantList) {
				t.Errorf("Stacks = %v, want %v", got.Stacks, tc.wantList)
			}
			u, err := url.Parse(got.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", got.URL, err)
			}
			if u.Scheme != "https" || u.Host != "github.com" || u.Path != "/search" {
				t.Errorf("URL = %q, want https://github.com/search", got.URL)
			}
			if u.Query().Get("type") != "repositories" {
				t.Errorf("type = %q, want repositories", u.Query().Get("type"))
			}
			if q := u.Query().Get("q"); q != tc.wantQ {
				t.Errorf("q = %q, want %q", q, tc.wantQ)
			}
		})
	}
}

func TestInferStacks(t *testing.T) {
	got := InferStacks([]string{"tflint", "golangci-lint"}, []string{"charts/app", "web/src"})
	want := []string{"terraform", "go", "helm"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("InferStacks = %v, want %v", got, want)
	}
}

func TestMatchTrustedSkills(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	entries := []skills.TrustedEntry{
		{Repo: "acme/skills", Commit: sha, Path: "skills/terraform-lint", Name: "terraform-lint", Description: "Fix tflint and Terraform module issues"},
		{Repo: "acme/skills", Commit: sha, Path: "skills/go-tests", Name: "go-tests", Description: "Write idiomatic Go table-driven tests"},
		{Repo: "acme/skills", Commit: sha, Path: "skills/installed-one", Name: "installed-one", Description: "Already installed terraform skill"},
		{Repo: "acme/skills", Commit: "not-a-sha", Path: "skills/bad-sha", Name: "bad-sha", Description: "Terraform with unpinned ref"},
		{Repo: "acme/skills", Commit: sha, Path: "skills/unrelated", Name: "unrelated", Description: "Cooking recipes"},
	}
	got := MatchTrustedSkills(entries, []string{"terraform", "go"}, []string{"tflint"}, []string{"installed-one"})
	if len(got) != 2 {
		t.Fatalf("got %d candidates: %+v", len(got), got)
	}
	if got[0].Name != "terraform-lint" || got[0].MatchedOn != "Matches recurring check: tflint" {
		t.Errorf("got[0] = %+v", got[0])
	}
	if got[1].Name != "go-tests" || got[1].MatchedOn != "Matches stack: Go" {
		t.Errorf("got[1] = %+v", got[1])
	}
}
