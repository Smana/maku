// SPDX-License-Identifier: Apache-2.0

package skill

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"
)

// What maku setup installed before the skill and the command were renamed: the factory-handoff
// skill and the /factory command. Each is known by its fixed name and proven by its front matter.
const (
	legacySkill              = "factory-handoff"
	legacyCommandFile        = "factory.md"
	legacyCommandDescription = "The agent factory: /factory "
)

// legacySkillFiles are the files that skill shipped, relative to its directory.
var legacySkillFiles = []string{"SKILL.md", filepath.Join("references", "issue-template.md")}

// FindLegacy is RemoveLegacy without the removal: ours are the files it would remove, kept the
// paths it would leave. An empty commandDir (an agent with no slash commands) is not looked at.
func FindLegacy(skillDir, commandDir string) (ours, kept []string, err error) {
	if ours, kept, err = findLegacySkill(skillDir); err != nil {
		return nil, nil, err
	}
	if commandDir == "" {
		return ours, kept, nil
	}
	fi, err := os.Stat(commandDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ours, kept, nil
	case err != nil:
		return nil, nil, err
	case !fi.IsDir():
		return ours, kept, nil
	}
	cmd := filepath.Join(commandDir, legacyCommandFile)
	switch b, state, err := readOwn("", cmd); {
	case err != nil:
		return nil, nil, err
	case state == fileLink:
		kept = append(kept, cmd)
	case state == fileThere:
		fm, ok := parseFrontMatter(b)
		if d, _ := fm["description"].(string); ok && strings.HasPrefix(d, legacyCommandDescription) {
			ours = append(ours, cmd)
		} else {
			kept = append(kept, cmd)
		}
	}
	return ours, kept, nil
}

// RemoveLegacy removes what maku setup installed before the rename, from one agent's skill and
// command directories: the factory-handoff skill whose SKILL.md names itself factory-handoff and
// carries maku's version key, and the factory.md command whose description is maku's. It removes
// only the files maku shipped, then the directories they leave empty. Anything else is left and
// returned in kept: a file that fails its marker, any other file in the skill's tree, and a symlink
// anywhere on the way, which is never followed or removed.
func RemoveLegacy(skillDir, commandDir string) (removed, kept []string, err error) {
	ours, kept, err := FindLegacy(skillDir, commandDir)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range ours {
		if err := os.Remove(p); err != nil {
			return removed, kept, err
		}
		removed = append(removed, p)
	}
	root := filepath.Join(skillDir, legacySkill)
	if len(removed) > 0 {
		// Each directory goes only when it is a real, empty directory: never remove a symlink or an
		// unrelated directory that held no Maku files.
		if fi, lerr := os.Lstat(root); lerr == nil && fi.IsDir() {
			ref := filepath.Join(root, "references")
			if rfi, rerr := os.Lstat(ref); rerr == nil && rfi.IsDir() {
				_ = os.Remove(ref)
			}
			_ = os.Remove(root)
		}
	}
	return removed, kept, nil
}

// findLegacySkill is FindLegacy for the skill's directory.
func findLegacySkill(skillDir string) (ours, kept []string, err error) {
	root := filepath.Join(skillDir, legacySkill)
	md := filepath.Join(root, "SKILL.md")
	switch fi, lerr := os.Lstat(root); {
	case errors.Is(lerr, fs.ErrNotExist):
		return nil, nil, nil
	case lerr != nil:
		return nil, nil, lerr
	case !fi.IsDir(): // a symlink, or a file of that name
		return nil, []string{root}, nil
	}
	b, state, err := readOwn(skillDir, md)
	switch {
	case err != nil:
		return nil, nil, err
	case state == fileAbsent: // a directory of that name with no SKILL.md is someone else's
		return nil, []string{root}, nil
	case state == fileLink:
		return nil, []string{md}, nil
	}
	fm, ok := parseFrontMatter(b)
	meta, _ := fm["metadata"].(map[string]any)
	_, current := meta["maku-version"]
	_, older := meta["roomctl-version"]
	if !ok || fm["name"] != legacySkill || (!current && !older) {
		return nil, []string{md}, nil
	}
	shipped := map[string]bool{}
	for _, f := range legacySkillFiles {
		shipped[filepath.Join(root, f)] = true
	}
	// WalkDir never follows a symlink: one in the tree is an entry that is not a regular file.
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		switch {
		case werr != nil:
			return werr
		case d.IsDir():
		case shipped[p] && d.Type().IsRegular():
			ours = append(ours, p)
		default:
			kept = append(kept, p)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return ours, kept, nil
}

// The states of a file maku may have written.
const (
	fileAbsent = iota
	fileThere  // a regular file, read
	fileLink   // a symlink, or its directory is one: never read
)

// readOwn reads the regular file p. A symlink at p, or at dir when non-empty, is fileLink and is
// not read; a file that is not there is fileAbsent.
func readOwn(dir, p string) ([]byte, int, error) {
	if dir != "" {
		if fi, err := os.Lstat(dir); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return nil, fileLink, nil
		}
	}
	fi, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fileAbsent, nil
	case err != nil:
		return nil, fileAbsent, err
	case !fi.Mode().IsRegular():
		return nil, fileLink, nil
	}
	b, err := os.ReadFile(p) //nolint:gosec // an agent's skill or command directory resolved by setup, not request input
	if err != nil {
		return nil, fileAbsent, err
	}
	return b, fileThere, nil
}

// parseFrontMatter is a Markdown file's YAML front matter; false when it has none or it is not YAML.
func parseFrontMatter(b []byte) (map[string]any, bool) {
	parts := strings.SplitN(strings.ReplaceAll(string(b), "\r\n", "\n"), "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		return nil, false
	}
	fm := map[string]any{}
	if yaml.Unmarshal([]byte(parts[1]), &fm) != nil {
		return nil, false
	}
	return fm, true
}
