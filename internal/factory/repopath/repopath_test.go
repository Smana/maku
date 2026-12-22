// SPDX-License-Identifier: Apache-2.0

package repopath

import (
	"errors"
	"strings"
	"testing"
)

func TestTheTwoNames(t *testing.T) {
	for _, c := range []struct {
		p, current, old string
		file, steering  bool
	}{
		{p: ".github/maku.yaml", current: ".github/maku.yaml", old: ".github/agent-factory.yaml", file: true},
		{p: ".github/agent-factory.yaml", current: ".github/maku.yaml", old: ".github/agent-factory.yaml", file: true},
		{p: ".github/maku/steering/docs.md", current: ".github/maku/steering/docs.md", old: ".github/agent-factory/steering/docs.md", steering: true},
		{p: ".github/agent-factory/steering/docs.md", current: ".github/maku/steering/docs.md", old: ".github/agent-factory/steering/docs.md", steering: true},
		{p: ".github/agent-factory/upkeep/x.md", current: ".github/maku/upkeep/x.md", old: ".github/agent-factory/upkeep/x.md"},
		{p: ".github/maku/steering", current: ".github/maku/steering", old: ".github/agent-factory/steering", steering: true},
		{p: ".github/agent-checks.yaml", current: ".github/agent-checks.yaml"},
		{p: ".github/maku.yaml/x", current: ".github/maku.yaml/x", file: true},
		{p: ".github/maku.yml", current: ".github/maku.yml"},
		{p: "docs/.github/maku.yaml", current: "docs/.github/maku.yaml"},
		{p: ".github/maku-notes/steering/docs.md", current: ".github/maku-notes/steering/docs.md"},
	} {
		if got := Current(c.p); got != c.current {
			t.Errorf("Current(%s) = %s, want %s", c.p, got, c.current)
		}
		if got := Old(c.p); got != c.old {
			t.Errorf("Old(%s) = %q, want %q", c.p, got, c.old)
		}
		if got := IsFile(c.p); got != c.file {
			t.Errorf("IsFile(%s) = %v", c.p, got)
		}
		if got := Under(c.p, "steering/"); got != c.steering {
			t.Errorf("Under(%s, steering/) = %v", c.p, got)
		}
	}
	for _, p := range []string{".github/maku", ".github/agent-factory", ".github/maku/x", ".github/agent-factory/x"} {
		if !Under(p, "") {
			t.Errorf("Under(%s, \"\") = false", p)
		}
	}
	if Under(File, "") || Under(OldFile, "") {
		t.Error("the ownership file is not under the directory")
	}
}

func TestReadUsesTheOneNamePresent(t *testing.T) {
	boom := errors.New("boom")
	for name, c := range map[string]struct {
		files map[string]string // "!" fails the read
		ask   string
		used  string
		text  string
		found bool
		err   error
	}{
		"only the new name":        {files: map[string]string{File: "new"}, ask: File, used: File, text: "new", found: true},
		"only the old name":        {files: map[string]string{OldFile: "old"}, ask: File, used: OldFile, text: "old", found: true},
		"asked by the old name":    {files: map[string]string{File: "new"}, ask: OldFile, used: File, text: "new", found: true},
		"neither":                  {ask: File, used: File},
		"both, even when equal":    {files: map[string]string{File: "x", OldFile: "x"}, ask: File, used: File, err: ErrBoth},
		"the old read fails":       {files: map[string]string{OldFile: "!", File: "new"}, ask: File, used: OldFile, err: boom},
		"the new read fails":       {files: map[string]string{OldFile: "old", File: "!"}, ask: File, used: File, err: boom},
		"a path with one name":     {files: map[string]string{"AGENTS.md": "a"}, ask: "AGENTS.md", used: "AGENTS.md", text: "a", found: true},
		"a note, by its directory": {files: map[string]string{OldDir + "steering/docs.md": "n"}, ask: Dir + "steering/docs.md", used: OldDir + "steering/docs.md", text: "n", found: true},
	} {
		t.Run(name, func(t *testing.T) {
			used, text, found, err := Read(c.ask, func(p string) (string, bool, error) {
				s, ok := c.files[p]
				if s == "!" {
					return "", false, boom
				}
				return s, ok, nil
			})
			if used != c.used || text != c.text || found != c.found || !errors.Is(err, c.err) {
				t.Fatalf("Read = %q %q %v %v", used, text, found, err)
			}
			if c.err == ErrBoth && (!strings.Contains(err.Error(), File) || !strings.Contains(err.Error(), OldFile)) { //nolint:errorlint // the table's own sentinel
				t.Fatalf("the reason does not name both files: %v", err)
			}
		})
	}
}

// A move that lands between Read's two reads reads as both, never as neither: neither disowns a
// repository or drops a note, both falls back.
func TestReadNeverTakesAMoveForNeither(t *testing.T) {
	files := map[string]string{OldFile: "x"}
	_, _, _, err := Read(File, func(p string) (string, bool, error) {
		s, ok := files[p]
		files = map[string]string{File: "x"} // the move merges right after the first read
		return s, ok, nil
	})
	if !errors.Is(err, ErrBoth) {
		t.Fatalf("err = %v, want ErrBoth", err)
	}
}
