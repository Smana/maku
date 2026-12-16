// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// codexToolTimeoutSec outlives start, answer and cancel forms in Codex, matching OpenCode's 900 s.
const codexToolTimeoutSec = 900

// errConfigSymlink is returned when a Codex config file is a symlink: setup never writes through it.
var errConfigSymlink = errors.New("refusing to edit a symlinked config")

// setCodexTimeout sets tool_timeout_sec = 900 inside the [mcp_servers.maku] table of path, leaving
// every other byte untouched. It returns changed=true when the file was updated, changed=false and
// nil when the table already had that value or was not found in that form, and errConfigSymlink
// when path is a symlink.
func setCodexTimeout(path string) (changed bool, found bool, err error) {
	clean := filepath.Clean(path)
	fi, err := os.Lstat(clean)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, false, nil
		}
		return false, false, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return false, false, errConfigSymlink
	}
	b, err := os.ReadFile(clean)
	if err != nil {
		return false, false, err
	}
	out, changed, found := editCodexTimeoutTOML(string(b))
	if !found || !changed {
		return false, found, nil
	}
	if err := os.WriteFile(clean, []byte(out), fi.Mode().Perm()); err != nil { //nolint:gosec // config file the developer owns
		return false, true, err
	}
	return true, true, nil
}

// editCodexTimeoutTOML edits [mcp_servers.maku] in a TOML document to set tool_timeout_sec = 900,
// preserving line endings and every byte outside that single line.
func editCodexTimeoutTOML(src string) (out string, changed, found bool) {
	lines := strings.SplitAfter(src, "\n")
	headerIdx := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "[mcp_servers.maku]" {
			headerIdx = i
			break
		}
	}
	if headerIdx < 0 {
		return src, false, false
	}
	eol := "\n"
	if strings.HasSuffix(lines[headerIdx], "\r\n") {
		eol = "\r\n"
	}
	wantLine := fmt.Sprintf("tool_timeout_sec = %d%s", codexToolTimeoutSec, eol)
	for i := headerIdx + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "[") {
			break
		}
		if isTOMLKey(trimmed, "tool_timeout_sec") {
			if trimmed == fmt.Sprintf("tool_timeout_sec = %d", codexToolTimeoutSec) {
				return src, false, true
			}
			// Preserve whether the last line had a trailing newline.
			if !strings.HasSuffix(lines[i], "\n") {
				lines[i] = fmt.Sprintf("tool_timeout_sec = %d", codexToolTimeoutSec)
			} else {
				lines[i] = wantLine
			}
			return strings.Join(lines, ""), true, true
		}
	}
	// Insert right after the [mcp_servers.maku] header line.
	if !strings.HasSuffix(lines[headerIdx], "\n") {
		lines[headerIdx] += eol
	}
	res := make([]string, 0, len(lines)+1)
	res = append(res, lines[:headerIdx+1]...)
	res = append(res, wantLine)
	res = append(res, lines[headerIdx+1:]...)
	return strings.Join(res, ""), true, true
}

// isTOMLKey reports whether a trimmed TOML line assigns key.
func isTOMLKey(trimmed, key string) bool {
	rest, ok := strings.CutPrefix(trimmed, key)
	if !ok {
		return false
	}
	rest = strings.TrimLeft(rest, " \t")
	return strings.HasPrefix(rest, "=")
}

// codexTimeout sets tool_timeout_sec = 900 in Codex's config.toml after `codex mcp add`, or prints
// the line to add when the table is missing or the file is a symlink.
func (s Setup) codexTimeout(resolvedPath, displayPath string) error {
	if s.Agent.Name != "codex" {
		return nil
	}
	changed, found, err := setCodexTimeout(resolvedPath)
	if err != nil {
		if errors.Is(err, errConfigSymlink) {
			_, werr := fmt.Fprintf(s.Out, "add to [mcp_servers.maku] in %s: tool_timeout_sec = %d\n", displayPath, codexToolTimeoutSec)
			return werr
		}
		return err
	}
	if !found {
		_, err = fmt.Fprintf(s.Out, "add to [mcp_servers.maku] in %s: tool_timeout_sec = %d\n", displayPath, codexToolTimeoutSec)
		return err
	}
	if changed {
		_, err = fmt.Fprintf(s.Out, "set tool_timeout_sec = %d in [mcp_servers.maku] in %s\n", codexToolTimeoutSec, displayPath)
		return err
	}
	return nil
}

// codexXDG returns XDGConfigHome when it is a non-empty absolute path.
func (s Setup) codexXDG() string {
	if s.XDGConfigHome != "" && filepath.IsAbs(s.XDGConfigHome) {
		return s.XDGConfigHome
	}
	return ""
}
