// SPDX-License-Identifier: Apache-2.0

// Package skill holds the maku-handoff Agent Skill, embedded in every binary that hands it out: maku
// installs it on disk, and the broker serves the same files over MCP. Both stamp their own version,
// so the skill a developer's agent reads always matches the side that will run its tools.
package skill

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"
)

// all: keeps references/ and any dotfile the skill grows.
//
//go:embed all:maku-handoff
var files embed.FS

// Name is the skill's name: its directory, its front matter's name, and the authority of its
// skill:// URIs.
const Name = "maku-handoff"

// File is one file of the skill as it is installed or served. Path is relative to the skill's
// directory and slash-separated: "SKILL.md", "references/issue-template.md".
type File struct {
	Path string
	Data []byte
}

// stamp is the file p as it is handed out: SKILL.md with version in place of its placeholder, any
// other file as it is embedded.
func stamp(p string, b []byte, version string) []byte {
	if p != Name+"/SKILL.md" {
		return b
	}
	return []byte(strings.ReplaceAll(string(b), "{{VERSION}}", version))
}

// Files is the skill's files with version stamped into SKILL.md, the bytes Install writes: SKILL.md
// first, then the others in path order.
func Files(version string) ([]File, error) {
	var out []File
	err := fs.WalkDir(files, Name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		out = append(out, File{Path: strings.TrimPrefix(p, Name+"/"), Data: stamp(p, b, version)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b File) int {
		if (a.Path == "SKILL.md") != (b.Path == "SKILL.md") {
			if a.Path == "SKILL.md" {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out, nil
}

// FrontMatter is a SKILL.md's YAML front matter as a JSON object, every field as its author wrote it.
func FrontMatter(skillMD []byte) (map[string]any, error) {
	parts := strings.SplitN(strings.ReplaceAll(string(skillMD), "\r\n", "\n"), "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		return nil, errors.New("SKILL.md has no front matter")
	}
	fm := map[string]any{}
	if err := yaml.Unmarshal([]byte(parts[1]), &fm); err != nil {
		return nil, fmt.Errorf("SKILL.md front matter is not YAML: %w", err)
	}
	return fm, nil
}

// makuCommand is the /maku slash command, one markdown file that Claude Code and OpenCode both
// read from their commands directory.
//
//go:embed commands/maku.md
var makuCommand []byte

// CommandFile is the command's file name.
const CommandFile = "maku.md"

// InstallCommand writes the /maku command into dir and returns maku.md's path. It refuses a
// symlink, as Install does.
func InstallCommand(dir string) (string, error) {
	dst := filepath.Join(dir, CommandFile)
	if fi, err := os.Lstat(dst); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%s is a symlink: refusing to write through it", dst)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // a repo file, not a secret
		return "", err
	}
	if err := os.WriteFile(dst, makuCommand, 0o644); err != nil { //nolint:gosec // same
		return "", err
	}
	return dst, nil
}

// Install writes the skill under dir/maku-handoff, stamping version into SKILL.md, and returns the
// paths written. It overwrites existing files, and refuses a symlink anywhere in the skill tree:
// dir is user input and a write must never leave it.
func Install(dir, version string) ([]string, error) {
	var written []string
	err := fs.WalkDir(files, Name, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.FromSlash(p))
		if fi, err := os.Lstat(dst); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink: refusing to write through it", dst)
		}
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755) //nolint:gosec // committed to the repo and read by other users: not a secret
		}
		b, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dst, stamp(p, b, version), 0o644); err != nil { //nolint:gosec // same: a repo file, not a secret
			return err
		}
		written = append(written, dst)
		return nil
	})
	return written, err
}

// Version is the metadata.maku-version of dir/maku-handoff/SKILL.md, or the older version key
// when that is all it has. It reports false when the file is absent, and an error when front
// matter is missing or invalid.
func Version(dir string) (string, bool, error) {
	return readVersion(filepath.Join(dir, Name, "SKILL.md"))
}

func readVersion(p string) (string, bool, error) {
	b, err := os.ReadFile(p) //nolint:gosec // dir is an agent skill directory resolved by setup, not request input
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	parts := strings.SplitN(strings.ReplaceAll(string(b), "\r\n", "\n"), "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		return "", false, fmt.Errorf("%s has no front matter", p)
	}
	var fm struct {
		Metadata map[string]any `json:"metadata"`
	}
	if err := yaml.Unmarshal([]byte(parts[1]), &fm); err != nil {
		return "", false, fmt.Errorf("%s: front matter is not YAML: %w", p, err)
	}
	v, _ := fm.Metadata["maku-version"].(string)
	if v == "" {
		v, _ = fm.Metadata["roomctl-version"].(string)
	}
	if v == "" {
		return "", false, fmt.Errorf("%s has no metadata.maku-version: run maku setup <client> to rewrite it", p)
	}
	return v, true, nil
}
