// SPDX-License-Identifier: Apache-2.0

// Package repopath names the files Maku reads from a repository it serves, under the names they
// have now (.github/maku.yaml, .github/maku/) and the names they had before the rename
// (.github/agent-factory.yaml, .github/agent-factory/), which are read until v0.80. Every reader
// goes through Read, so one rule says which name a repository uses; every guard goes through
// IsFile and Under, so both names are protected alike. It imports the standard library alone:
// maku-slack links it.
package repopath

import (
	"errors"
	"fmt"
	"strings"
)

// The ownership file and the directory of steering notes and upkeep prompts, now and before.
const (
	File    = ".github/maku.yaml"
	OldFile = ".github/agent-factory.yaml"
	Dir     = ".github/maku/"
	OldDir  = ".github/agent-factory/"
)

// ErrBoth is a file present under both names. It is refused as if neither existed: with a
// precedence rule, adding a second file would change who owns a repository or which policy is live
// without touching the file a reviewer knows.
var ErrBoth = errors.New("the same file under two names")

// IsFile reports whether p is the ownership file, under either name, or lies in a directory put in
// its place.
func IsFile(p string) bool {
	return p == File || p == OldFile || strings.HasPrefix(p, File+"/") || strings.HasPrefix(p, OldFile+"/")
}

// Under reports whether p lies in sub ("steering/", "upkeep/", or "" for the whole directory) of
// Maku's directory under either name, or is that directory itself (a symlink or a file put in its
// place).
func Under(p, sub string) bool {
	for _, d := range [...]string{Dir + sub, OldDir + sub} {
		if p == strings.TrimSuffix(d, "/") || strings.HasPrefix(p, d) {
			return true
		}
	}
	return false
}

// Current is p under its current name: a path under an old name moves, any other is p.
func Current(p string) string {
	if p == OldFile {
		return File
	}
	if rest, ok := strings.CutPrefix(p, OldDir); ok {
		return Dir + rest
	}
	return p
}

// Old is p under its old name, "" for a path that never had one.
func Old(p string) string {
	p = Current(p)
	if p == File {
		return OldFile
	}
	if rest, ok := strings.CutPrefix(p, Dir); ok {
		return OldDir + rest
	}
	return ""
}

// Read reads one of Maku's files through read, under the one name the repository uses: used is
// that name, or the current one when the file is under neither. p may be either name. Under both,
// the error is ErrBoth, naming both paths, and found is false.
//
// The old name is read first, so a move that lands between the two reads is seen as both, which a
// caller retries or falls back from, and never as neither. A caller whose answer must not flicker
// at all reads both names at one commit.
func Read[T any](p string, read func(path string) (T, bool, error)) (used string, v T, found bool, err error) {
	var zero T
	cur, old := Current(p), Old(p)
	if old == "" {
		v, found, err = read(cur)
		return cur, v, found, err
	}
	ov, oldFound, err := read(old)
	if err != nil {
		return old, zero, false, err
	}
	v, found, err = read(cur)
	switch {
	case err != nil:
		return cur, zero, false, err
	case found && oldFound:
		return cur, zero, false, Both(cur)
	case oldFound:
		return old, ov, true, nil
	}
	return cur, v, found, nil
}

// Both is ErrBoth for the file p, in the words a reader is shown.
func Both(p string) error {
	return fmt.Errorf("%s and %s: %w, so neither is read: keep one", Current(p), Old(p), ErrBoth)
}
