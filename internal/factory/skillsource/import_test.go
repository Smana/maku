// SPDX-License-Identifier: Apache-2.0

package skillsource

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/skills"
)

const importCommit = "0123456789abcdef0123456789abcdef01234567"

type fakeDirReader struct {
	shas      map[string]string
	trees     map[string][]TreeFile // key: repo@sha:dir
	truncated map[string]bool
	blobs     map[string][]byte
	refErr    error
	treeErr   error
}

func (f *fakeDirReader) ResolveRef(_ context.Context, repo, ref string) (string, error) {
	if f.refErr != nil {
		return "", f.refErr
	}
	if sha, ok := f.shas[repo+"@"+ref]; ok {
		return sha, nil
	}
	return "", fmt.Errorf("not found: %w", ErrPermanent)
}

func (f *fakeDirReader) Tree(context.Context, string, string, string) ([]string, error) {
	return nil, nil
}

func (f *fakeDirReader) File(context.Context, string, string, string) ([]byte, bool, error) {
	return nil, false, nil
}

func (f *fakeDirReader) SkillTree(_ context.Context, repo, sha, dir string) ([]TreeFile, bool, bool, error) {
	if f.treeErr != nil {
		return nil, false, false, f.treeErr
	}
	k := repo + "@" + sha + ":" + dir
	es, ok := f.trees[k]
	return es, ok, f.truncated[k], nil
}

func (f *fakeDirReader) Blob(_ context.Context, _, sha string) ([]byte, error) {
	b, ok := f.blobs[sha]
	if !ok {
		return nil, fmt.Errorf("blob %s missing", sha)
	}
	return b, nil
}

func TestMatchTrusted(t *testing.T) {
	srcs := []config.TrustedSource{
		{Repo: "anthropics/skills", Path: "skills", Ref: "main"},
		{Repo: "acme/root-skills"},
	}
	for name, tc := range map[string]struct {
		repo, path string
		want       bool
	}{
		"exact repo under configured path":           {"anthropics/skills", "skills/pdf", true},
		"case-insensitive repo match":                {"Anthropics/Skills", "skills/pdf", true},
		"outside configured path is untrusted":       {"anthropics/skills", "other/pdf", false},
		"path equal to root dir only is untrusted":   {"anthropics/skills", "skills", false},
		"unconstrained source allows clean rel path": {"acme/root-skills", "terraform", true},
		"unlisted repo is untrusted":                 {"evil/skills", "skills/pdf", false},
		"parent traversal is rejected":               {"acme/root-skills", "../evil", false},
		"absolute path is rejected":                  {"acme/root-skills", "/skills/pdf", false},
	} {
		t.Run(name, func(t *testing.T) {
			_, ok := MatchTrusted(srcs, tc.repo, tc.path)
			if ok != tc.want {
				t.Fatalf("MatchTrusted(%q, %q) = %v, want %v", tc.repo, tc.path, ok, tc.want)
			}
		})
	}
}

func TestFetchSkillHappyPathPinnedToCommit(t *testing.T) {
	doc := "---\nname: terraform-lint\ndescription: Run tflint cleanly on modules.\nlicense: Apache-2.0\n---\n\n# Terraform lint\n\nKeep modules clean.\n"
	script := "#!/usr/bin/env bash\ntflint --recursive\n"
	rd := &fakeDirReader{
		shas: map[string]string{"anthropics/skills@v1.2": importCommit},
		trees: map[string][]TreeFile{
			"anthropics/skills@" + importCommit + ":skills/terraform-lint": {
				{Path: "SKILL.md", Type: "blob", Mode: "100644", Size: int64(len(doc)), SHA: "b1"},
				{Path: "scripts", Type: "tree", Mode: "040000"},
				{Path: "scripts/check.sh", Type: "blob", Mode: "100755", Size: int64(len(script)), SHA: "b2"},
			},
		},
		blobs: map[string][]byte{"b1": []byte(doc), "b2": []byte(script)},
	}
	res := &Resolver{Reader: rd, Public: fakePublic{public: map[string]bool{"anthropics/skills": true}}}
	srcs := []config.TrustedSource{{Repo: "anthropics/skills", Path: "skills", Ref: "main"}}
	got, err := res.FetchSkill(t.Context(), srcs, "anthropics/skills", "skills/terraform-lint", "v1.2", []string{"implementer", "reviewer"})
	if err != nil {
		t.Fatalf("FetchSkill: %v", err)
	}
	if got.Commit != importCommit || got.Name != "terraform-lint" || got.Repo != "anthropics/skills" || got.Path != "skills/terraform-lint" {
		t.Fatalf("unexpected metadata: %+v", got)
	}
	if !reflect.DeepEqual(got.Roles, []string{"implementer", "reviewer"}) {
		t.Fatalf("Roles = %v", got.Roles)
	}
	if len(got.Files) != 2 {
		t.Fatalf("Files = %d, want 2", len(got.Files))
	}
	var skillMD, helper ImportedFile
	for _, f := range got.Files {
		switch f.Path {
		case "SKILL.md":
			skillMD = f
		case "scripts/check.sh":
			helper = f
		}
	}
	if string(helper.Content) != script || !helper.Executable {
		t.Fatalf("helper file mutated: %q exec=%v", helper.Content, helper.Executable)
	}
	fm, err := skills.Parse(string(skillMD.Content))
	if err != nil {
		t.Fatalf("stamped SKILL.md failed Parse: %v\n%s", err, skillMD.Content)
	}
	if !reflect.DeepEqual(fm.Roles, []string{"implementer", "reviewer"}) {
		t.Fatalf("stamped roles = %v", fm.Roles)
	}
	if fm.Source["github-repo"] != "anthropics/skills" || fm.Source["github-path"] != "skills/terraform-lint" ||
		fm.Source["github-pinned"] != importCommit || fm.Source["github-tree-sha"] != importCommit || fm.Source["github-ref"] != "v1.2" {
		t.Fatalf("stamped source metadata = %+v", fm.Source)
	}
	if !strings.Contains(string(skillMD.Content), "\n# Terraform lint\n\nKeep modules clean.\n") {
		t.Fatalf("body was not preserved verbatim:\n%s", skillMD.Content)
	}
}

func TestFetchSkillRefusals(t *testing.T) {
	validDoc := "---\nname: pdf\ndescription: Read PDFs cleanly.\n---\nBody\n"
	srcs := []config.TrustedSource{{Repo: "anthropics/skills", Path: "skills"}}

	t.Run("untrusted repository refused", func(t *testing.T) {
		res := &Resolver{Reader: &fakeDirReader{}, Public: fakePublic{public: map[string]bool{"evil/skills": true}}}
		_, err := res.FetchSkill(t.Context(), srcs, "evil/skills", "skills/pdf", "", []string{"implementer"})
		if !errors.Is(err, ErrUntrusted) {
			t.Fatalf("err = %v, want ErrUntrusted", err)
		}
	})
	t.Run("private source refused", func(t *testing.T) {
		res := &Resolver{Reader: &fakeDirReader{}, Public: fakePublic{public: map[string]bool{"anthropics/skills": false}}}
		_, err := res.FetchSkill(t.Context(), srcs, "anthropics/skills", "skills/pdf", "", []string{"implementer"})
		if !errors.Is(err, ErrNotPublic) {
			t.Fatalf("err = %v, want ErrNotPublic", err)
		}
	})
	t.Run("unresolved ref refused", func(t *testing.T) {
		res := &Resolver{Reader: &fakeDirReader{}, Public: fakePublic{public: map[string]bool{"anthropics/skills": true}}}
		_, err := res.FetchSkill(t.Context(), srcs, "anthropics/skills", "skills/pdf", "v99", []string{"implementer"})
		if !errors.Is(err, ErrRefUnresolved) {
			t.Fatalf("err = %v, want ErrRefUnresolved", err)
		}
	})
	t.Run("missing directory refused", func(t *testing.T) {
		rd := &fakeDirReader{shas: map[string]string{"anthropics/skills@": importCommit}}
		res := &Resolver{Reader: rd, Public: fakePublic{public: map[string]bool{"anthropics/skills": true}}}
		_, err := res.FetchSkill(t.Context(), srcs, "anthropics/skills", "skills/pdf", "", []string{"implementer"})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})
	for name, tc := range map[string]struct {
		tree    []TreeFile
		blobs   map[string][]byte
		wantRef string
	}{
		"symlink refused": {
			tree:    []TreeFile{{Path: "SKILL.md", Type: "blob", Mode: "100644", SHA: "b1"}, {Path: "link", Type: "blob", Mode: "120000", SHA: "b2"}},
			blobs:   map[string][]byte{"b1": []byte(validDoc)},
			wantRef: skills.RefusedNotAFile,
		},
		"binary extension refused": {
			tree:    []TreeFile{{Path: "SKILL.md", Type: "blob", Mode: "100644", SHA: "b1"}, {Path: "bin.exe", Type: "blob", Mode: "100644", SHA: "b2"}},
			blobs:   map[string][]byte{"b1": []byte(validDoc)},
			wantRef: skills.RefusedType,
		},
		"frontmatter name mismatch refused": {
			tree:    []TreeFile{{Path: "SKILL.md", Type: "blob", Mode: "100644", SHA: "b1"}},
			blobs:   map[string][]byte{"b1": []byte("---\nname: other\ndescription: Wrong name.\n---\nBody\n")},
			wantRef: skills.RefusedFrontmatter,
		},
		"invisible character refused": {
			tree:    []TreeFile{{Path: "SKILL.md", Type: "blob", Mode: "100644", SHA: "b1"}},
			blobs:   map[string][]byte{"b1": []byte(validDoc + "\u202e")},
			wantRef: skills.RefusedInvisible,
		},
		"missing SKILL.md refused": {
			tree:    []TreeFile{{Path: "README.md", Type: "blob", Mode: "100644", SHA: "b1"}},
			blobs:   map[string][]byte{"b1": []byte("hi")},
			wantRef: skills.RefusedFrontmatter,
		},
	} {
		t.Run(name, func(t *testing.T) {
			rd := &fakeDirReader{
				shas:  map[string]string{"anthropics/skills@": importCommit},
				trees: map[string][]TreeFile{"anthropics/skills@" + importCommit + ":skills/pdf": tc.tree},
				blobs: tc.blobs,
			}
			res := &Resolver{Reader: rd, Public: fakePublic{public: map[string]bool{"anthropics/skills": true}}}
			_, err := res.FetchSkill(t.Context(), srcs, "anthropics/skills", "skills/pdf", "", []string{"implementer"})
			var inv *InvalidError
			if !errors.As(err, &inv) || inv.Refusal != tc.wantRef {
				t.Fatalf("err = %v, want InvalidError{%s}", err, tc.wantRef)
			}
		})
	}
}
