// SPDX-License-Identifier: Apache-2.0

package skillsource

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/skills"
)

// Import refusal sentinels.
var (
	// ErrUntrusted reports a source repository or path outside the factory's configured skills.trustedSources.
	ErrUntrusted = errors.New("skillsource: untrusted skill source")
	// ErrNotPublic reports a configured source whose repository is private or internal (I4).
	ErrNotPublic = errors.New("skillsource: source repository is not public")
	// ErrRefUnresolved reports a ref that could not be resolved to a 40-hex commit SHA.
	ErrRefUnresolved = errors.New("skillsource: ref did not resolve to a commit")
	// ErrNotFound reports a skill directory absent at the pinned commit.
	ErrNotFound = errors.New("skillsource: skill directory not found")
	// ErrNotSupported reports a Resolver whose Reader cannot read a skill's full directory tree.
	ErrNotSupported = errors.New("skillsource: directory reader not wired")
)

// InvalidError reports a skill directory that violates internal/skills limits or schema.
// Refusal is one of skills.Refusals (or skills.RefusedFrontmatter when SKILL.md is absent).
type InvalidError struct {
	Refusal string
}

// Error implements error.
func (e *InvalidError) Error() string { return "skillsource: invalid skill: " + e.Refusal }

// TreeFile is one entry in a skill directory's recursive git tree at a pinned commit.
type TreeFile struct {
	Path string
	Type string
	Mode string
	Size int64
	SHA  string
}

// DirReader extends Reader with recursive tree and blob reads for verbatim skill imports.
type DirReader interface {
	Reader
	// SkillTree returns every entry recursively under dir at commit sha. found is false when dir
	// does not exist or is not a directory.
	SkillTree(ctx context.Context, repo, sha, dir string) (entries []TreeFile, found, truncated bool, err error)
	// Blob returns the raw bytes of git blob sha in repo.
	Blob(ctx context.Context, repo, sha string) ([]byte, error)
}

// ImportedFile is one validated file of an imported skill, relative to the skill directory.
type ImportedFile struct {
	Path       string
	Content    []byte
	Executable bool
}

// ImportedSkill is a validated, commit-pinned skill fetched verbatim from a trusted source, with
// maku-roles and source provenance stamped into SKILL.md's frontmatter.
type ImportedSkill struct {
	Repo        string
	Path        string
	Ref         string
	Commit      string
	Name        string
	Description string
	Roles       []string
	Files       []ImportedFile
}

// MatchTrusted checks whether (repo, skillPath) is permitted by srcs: repo must match a configured
// TrustedSource (case-insensitively), skillPath must be a clean relative path, and when the trusted
// source restricts Path, skillPath must be directly under that Path (or nested cleanly beneath it).
func MatchTrusted(srcs []config.TrustedSource, repo, skillPath string) (config.TrustedSource, bool) {
	clean := path.Clean(skillPath)
	if repo == "" || skillPath == "" || strings.HasPrefix(skillPath, "/") || clean == "." || clean == ".." ||
		strings.HasPrefix(clean, "../") || clean != skillPath {
		return config.TrustedSource{}, false
	}
	for _, s := range srcs[:min(len(srcs), MaxSources)] {
		if !strings.EqualFold(s.Repo, repo) {
			continue
		}
		if s.Path == "" {
			return s, true
		}
		if strings.HasPrefix(skillPath, s.Path+"/") && len(skillPath) > len(s.Path)+1 {
			return s, true
		}
	}
	return config.TrustedSource{}, false
}

// FetchSkill verifies (repo, skillPath) against srcs, confirms the repository is public, resolves
// ref (or the trusted source's configured ref / default branch) to an exact 40-hex commit SHA,
// fetches every file of the skill directory at that commit, validates it against internal/skills
// limits and schema, and stamps maku-roles plus source pin metadata into SKILL.md's frontmatter.
// All non-SKILL.md files and SKILL.md's Markdown body are preserved verbatim.
func (r *Resolver) FetchSkill(ctx context.Context, srcs []config.TrustedSource, repo, skillPath, ref string, roles []string) (ImportedSkill, error) {
	ts, ok := MatchTrusted(srcs, repo, skillPath)
	if !ok {
		return ImportedSkill{}, ErrUntrusted
	}
	name := path.Base(skillPath)
	if !skills.ValidName(name) {
		return ImportedSkill{}, &InvalidError{Refusal: skills.RefusedFrontmatter}
	}
	cleanRoles, ok := normalizeRoles(roles)
	if !ok {
		return ImportedSkill{}, &InvalidError{Refusal: skills.RefusedRoles}
	}
	if r == nil || r.Public == nil || r.Reader == nil {
		return ImportedSkill{}, ErrNotSupported
	}
	dr, ok := r.Reader.(DirReader)
	if !ok {
		return ImportedSkill{}, ErrNotSupported
	}
	pub, err := r.Public.Public(ctx, ts.Repo)
	if err != nil {
		return ImportedSkill{}, err
	}
	if !pub {
		return ImportedSkill{}, ErrNotPublic
	}
	wantRef := ref
	if wantRef == "" {
		wantRef = ts.Ref
	}
	if wantRef != "" && !skills.ValidRef(wantRef) {
		return ImportedSkill{}, ErrRefUnresolved
	}
	sha, err := r.Reader.ResolveRef(ctx, ts.Repo, wantRef)
	if err != nil {
		if errors.Is(err, ErrPermanent) {
			return ImportedSkill{}, fmt.Errorf("%w: %w", ErrRefUnresolved, err)
		}
		return ImportedSkill{}, err
	}
	if !skills.ValidCommit(sha) {
		return ImportedSkill{}, ErrRefUnresolved
	}
	entries, found, truncated, err := dr.SkillTree(ctx, ts.Repo, sha, skillPath)
	if err != nil {
		if errors.Is(err, ErrPermanent) {
			return ImportedSkill{}, fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return ImportedSkill{}, err
	}
	if !found {
		return ImportedSkill{}, ErrNotFound
	}
	if refusal := validateTreeShape(entries, truncated); refusal != "" {
		return ImportedSkill{}, &InvalidError{Refusal: refusal}
	}
	blobs := make([]TreeFile, 0, len(entries))
	for _, e := range entries {
		if e.Type == "blob" {
			blobs = append(blobs, e)
		}
	}
	slices.SortFunc(blobs, func(a, b TreeFile) int { return cmp.Compare(a.Path, b.Path) })
	var (
		files  = make([]ImportedFile, 0, len(blobs))
		total  int64
		desc   string
		hasDoc bool
	)
	for _, b := range blobs {
		raw, err := dr.Blob(ctx, ts.Repo, b.SHA)
		if err != nil {
			return ImportedSkill{}, err
		}
		if refusal := skills.CheckText(raw); refusal != "" {
			return ImportedSkill{}, &InvalidError{Refusal: refusal}
		}
		if b.Path == skills.SkillFile {
			if len(raw) > skills.MaxSkillMD {
				return ImportedSkill{}, &InvalidError{Refusal: skills.RefusedSkillMD}
			}
			fm, perr := skills.Parse(string(raw))
			if perr != nil && !errors.Is(perr, skills.ErrRoles) {
				return ImportedSkill{}, &InvalidError{Refusal: skills.RefusedFrontmatter}
			}
			if fm.Name != name {
				return ImportedSkill{}, &InvalidError{Refusal: skills.RefusedFrontmatter}
			}
			stamped, err := stampSkillMD(raw, cleanRoles, ts.Repo, skillPath, wantRef, sha)
			if err != nil {
				return ImportedSkill{}, err
			}
			if len(stamped) > skills.MaxSkillMD {
				return ImportedSkill{}, &InvalidError{Refusal: skills.RefusedSkillMD}
			}
			if refusal := skills.CheckText(stamped); refusal != "" {
				return ImportedSkill{}, &InvalidError{Refusal: refusal}
			}
			checkFM, err := skills.Parse(string(stamped))
			if err != nil || checkFM.Name != name || len(checkFM.Roles) == 0 {
				return ImportedSkill{}, &InvalidError{Refusal: skills.RefusedFrontmatter}
			}
			raw = stamped
			desc = checkFM.Description
			hasDoc = true
		} else if int64(len(raw)) > skills.MaxFileBytes {
			return ImportedSkill{}, &InvalidError{Refusal: skills.RefusedFile}
		}
		total += int64(len(raw))
		if total > skills.MaxSkillBytes {
			return ImportedSkill{}, &InvalidError{Refusal: skills.RefusedSize}
		}
		files = append(files, ImportedFile{
			Path:       b.Path,
			Content:    raw,
			Executable: b.Mode == "100755",
		})
	}
	if !hasDoc {
		return ImportedSkill{}, &InvalidError{Refusal: skills.RefusedFrontmatter}
	}
	return ImportedSkill{
		Repo:        ts.Repo,
		Path:        skillPath,
		Ref:         wantRef,
		Commit:      sha,
		Name:        name,
		Description: desc,
		Roles:       cleanRoles,
		Files:       files,
	}, nil
}

func normalizeRoles(roles []string) ([]string, bool) {
	var out []string
	for _, r := range roles {
		if !slices.Contains(skills.RunRoles, r) {
			return nil, false
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out, len(out) > 0
}

// validateTreeShape enforces internal/skills limits from tree metadata before downloading blobs.
func validateTreeShape(entries []TreeFile, truncated bool) string {
	if truncated {
		return skills.RefusedFiles
	}
	var (
		n      int
		total  int64
		hasDoc bool
	)
	for _, e := range entries {
		if e.Type == "tree" {
			continue
		}
		if e.Type != "blob" || e.Mode == "120000" {
			return skills.RefusedNotAFile
		}
		n++
		if n > skills.MaxFiles {
			return skills.RefusedFiles
		}
		if e.Path == skills.SkillFile {
			hasDoc = true
			if e.Size > skills.MaxSkillMD {
				return skills.RefusedSkillMD
			}
		} else {
			if e.Size > skills.MaxFileBytes {
				return skills.RefusedFile
			}
			if skills.RefusedName(e.Path) || !skills.CleanPath(e.Path) {
				return skills.RefusedType
			}
		}
		total += e.Size
	}
	if !hasDoc {
		return skills.RefusedFrontmatter
	}
	if total > skills.MaxSkillBytes {
		return skills.RefusedSize
	}
	return ""
}

// stampSkillMD sets metadata.maku-roles and github-* provenance pins in SKILL.md's YAML frontmatter
// while preserving all other frontmatter keys and the Markdown body verbatim.
func stampSkillMD(raw []byte, roles []string, repo, skillPath, ref, commit string) ([]byte, error) {
	norm := strings.ReplaceAll(string(raw), "\r\n", "\n")
	rest, ok := strings.CutPrefix(norm, "---\n")
	if !ok {
		return nil, &InvalidError{Refusal: skills.RefusedFrontmatter}
	}
	var head, tail string
	if h, after, found := strings.Cut(rest, "\n---\n"); found {
		head, tail = h, "---\n"+after
	} else if h, found := strings.CutSuffix(rest, "\n---"); found {
		head, tail = h, "---\n"
	} else {
		return nil, &InvalidError{Refusal: skills.RefusedFrontmatter}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(head), &doc); err != nil || doc.Kind != yaml.DocumentNode ||
		len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, &InvalidError{Refusal: skills.RefusedFrontmatter}
	}
	root := doc.Content[0]
	meta := findOrCreateMapping(root, "metadata")
	if meta == nil {
		return nil, &InvalidError{Refusal: skills.RefusedFrontmatter}
	}
	setMappingScalar(meta, skills.RolesKey, strings.Join(roles, ", "))
	setMappingScalar(meta, "github-repo", repo)
	setMappingScalar(meta, "github-path", skillPath)
	setMappingScalar(meta, "github-pinned", commit)
	setMappingScalar(meta, "github-tree-sha", commit)
	if ref != "" {
		setMappingScalar(meta, "github-ref", ref)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, &InvalidError{Refusal: skills.RefusedFrontmatter}
	}
	if err := enc.Close(); err != nil {
		return nil, &InvalidError{Refusal: skills.RefusedFrontmatter}
	}
	out := "---\n" + buf.String() + tail
	return []byte(out), nil
}

func findOrCreateMapping(parent *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if parent.Content[i].Value == key {
			if parent.Content[i+1].Kind == yaml.MappingNode {
				return parent.Content[i+1]
			}
			if parent.Content[i+1].Kind == yaml.ScalarNode && parent.Content[i+1].Tag == "!!null" {
				m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				parent.Content[i+1] = m
				return m
			}
			return nil
		}
	}
	k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	parent.Content = append(parent.Content, k, m)
	return m
}

func setMappingScalar(m *yaml.Node, key, value string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
			return
		}
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value},
	)
}
