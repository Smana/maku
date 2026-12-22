// SPDX-License-Identifier: Apache-2.0

package repofiles

import (
	"slices"
	"strings"
	"testing"
)

const (
	oldFence, newFence = ".github/agent-factory.yaml", ".github/maku.yaml"
	oldNote, newNote   = ".github/agent-factory/steering/docs.md", ".github/maku/steering/docs.md"
	oldAsk, newAsk     = ".github/agent-factory/upkeep/x.md", ".github/maku/upkeep/x.md"
	fenceBody          = "factory: prod\ncapabilities:\n  - payments-health-v1\n"
	noteBody           = "## Verify\n- x\n"
)

func tree(pairs ...string) map[string][]byte {
	out := map[string][]byte{}
	for i := 0; i < len(pairs); i += 2 {
		out[pairs[i]] = []byte(pairs[i+1])
	}
	return out
}

// Every factory file is one, and validated, under either name, and a file under both is a finding
// that names the two.
func TestBothNamesAreFactoryFiles(t *testing.T) {
	for _, p := range []string{oldFence, newFence, oldNote, newNote, oldAsk, newAsk, ChecksPath} {
		if !IsFactoryPath(p) {
			t.Errorf("IsFactoryPath(%s) = false", p)
		}
		if p != ChecksPath && len(Lint(tree(p, "\x01"), nil)) == 0 {
			t.Errorf("%s is not validated", p)
		}
	}
	for name, c := range map[string]struct {
		files map[string][]byte
		both  []string // the paths of the both_names findings
	}{
		"the old names":             {files: tree(oldFence, fenceBody, oldNote, noteBody, oldAsk, noteBody)},
		"the new names":             {files: tree(newFence, fenceBody, newNote, noteBody, newAsk, noteBody)},
		"a file moved, a note not":  {files: tree(newFence, fenceBody, oldNote, noteBody)},
		"the file under both":       {files: tree(oldFence, fenceBody, newFence, fenceBody), both: []string{newFence}},
		"a note and a prompt twice": {files: tree(oldNote, noteBody, newNote, noteBody, oldAsk, noteBody, newAsk, noteBody), both: []string{newNote, newAsk}},
	} {
		t.Run(name, func(t *testing.T) {
			var both []string
			for _, f := range Lint(c.files, nil) {
				if f.Code != CodeBothNames {
					t.Errorf("finding %+v", f)
				}
				if !strings.Contains(f.Message, newFence[:len(".github/maku")]) || !strings.Contains(f.Message, ".github/agent-factory") {
					t.Errorf("the message does not name both files: %s", f.Message)
				}
				both = append(both, f.Path)
			}
			if !slices.Equal(both, c.both) {
				t.Fatalf("both_names %q, want %q", both, c.both)
			}
		})
	}
}

// git mv is no change; move and edit is the edit; adding the second name is losing the file.
func TestDiffAcrossTheMove(t *testing.T) {
	was := tree(oldFence, fenceBody, oldNote, noteBody, oldAsk, noteBody)
	for name, c := range map[string]struct {
		head map[string][]byte
		want []ChangeKind
	}{
		"moved unchanged":        {tree(newFence, fenceBody, newNote, noteBody, newAsk, noteBody), nil},
		"moved to another owner": {tree(newFence, strings.Replace(fenceBody, "prod", "other", 1), newNote, noteBody), []ChangeKind{ChangeOwnershipMoved}},
		"moved without a note":   {tree(newFence, fenceBody), []ChangeKind{ChangeSteeringRemoved}},
		"both names":             {tree(oldFence, fenceBody, newFence, fenceBody, oldNote, noteBody), []ChangeKind{ChangeOwnershipLost, ChangeCapabilityRemoved}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []ChangeKind
			for _, ch := range Diff(was, c.head) {
				got = append(got, ch.Kind)
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("changes %v, want %v", got, c.want)
			}
		})
	}
}

// What was last valid under the old name is still the fallback after the move, and one file never
// takes two of the 64 entries.
func TestTheTrackerFollowsAMove(t *testing.T) {
	tr := &Tracker{}
	ctx := t.Context()
	tr.Seed("acme/app", []LastValid{{Path: oldNote, BlobSHA: "b1"}})
	if lv, ok := tr.LastValid("acme/app", newNote); !ok || lv.BlobSHA != "b1" {
		t.Fatalf("after a restart on the old name: %+v %v", lv, ok)
	}
	tr.RecordInvalid(ctx, "acme/app", FileSteering, oldNote, "bad", true)
	tr.RecordValid(ctx, "acme/app", FileSteering, newNote, "b1", "")
	if got := tr.LastValidList("acme/app"); len(got) != 1 || got[0].Path != newNote {
		t.Fatalf("lastValid %+v", got)
	}
	if got := tr.Invalid("acme/app"); len(got) != 0 {
		t.Fatalf("the old name's finding lingers: %+v", got)
	}
	tr.RecordValid(ctx, "acme/app", FileFence, oldFence, "f1", "")
	tr.RecordAbsent(ctx, "acme/app", FileFence, newFence)
	if _, ok := tr.LastValid("acme/app", oldFence); ok {
		t.Fatal("a removed fence keeps its last valid owner across a restart")
	}
}
