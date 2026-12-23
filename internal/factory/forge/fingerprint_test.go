// SPDX-License-Identifier: Apache-2.0

package forge

import "testing"

// CS4: a rebase or an "Update branch" moves lines and their context, and changes nothing; anything
// else in the diff is a change.
func TestAFingerprintNamesTheChange(t *testing.T) {
	file := func(patch string) FilePatch { return FilePatch{Path: "a.md", Status: "modified", Patch: patch} }
	base := []FilePatch{file("@@ -1,3 +1,3 @@ Title\n one\n-old\n+new\n two"), {Path: "b.md", Previous: "c.md", Status: "renamed"}}
	want := Fingerprint(base)
	if want == "" {
		t.Fatal("no fingerprint")
	}
	for name, c := range map[string]struct {
		files []FilePatch
		same  bool
	}{
		"moved, with another context":      {[]FilePatch{file("@@ -9,3 +12,3 @@ Other\n ONE\n-old\n+new\n TWO"), base[1]}, true},
		"files listed in another order":    {[]FilePatch{base[1], base[0]}, true},
		"another added line":               {[]FilePatch{file("@@ -1,3 +1,3 @@\n one\n-old\n+newer\n two"), base[1]}, false},
		"another removed line":             {[]FilePatch{file("@@ -1,3 +1,3 @@\n one\n-older\n+new\n two"), base[1]}, false},
		"the lines in another order":       {[]FilePatch{file("@@ -1,3 +1,3 @@\n+new\n one\n-old\n two"), base[1]}, false},
		"its last newline taken off":       {[]FilePatch{file("@@ -1,3 +1,3 @@\n one\n-old\n+new\n\\ No newline at end of file"), base[1]}, false},
		"the context's last newline":       {[]FilePatch{file("@@ -1,3 +1,3 @@\n one\n-old\n+new\n two\n\\ No newline at end of file"), base[1]}, true},
		"a line that looks like a header":  {[]FilePatch{file("@@ -1,3 +1,3 @@\n one\n-old\n+new\n+@@ -1 +1 @@\n two"), base[1]}, false},
		"another path":                     {[]FilePatch{{Path: "d.md", Status: "modified", Patch: base[0].Patch}, base[1]}, false},
		"another previous path":            {[]FilePatch{base[0], {Path: "b.md", Previous: "d.md", Status: "renamed"}}, false},
		"another status":                   {[]FilePatch{{Path: "a.md", Status: "added", Patch: base[0].Patch}, base[1]}, false},
		"one file more":                    {[]FilePatch{base[0], base[1], {Path: "e.md", Status: "added"}}, false},
		"the same lines in the other file": {[]FilePatch{{Path: "a.md", Status: "modified"}, {Path: "b.md", Previous: "c.md", Status: "renamed", Patch: base[0].Patch}}, false},
	} {
		if got := Fingerprint(c.files); (got == want) != c.same || got == "" {
			t.Errorf("%s: same=%v (%q), want %v", name, got == want, got, c.same)
		}
	}
	for name, files := range map[string][]FilePatch{
		"a patch GitHub omitted": {base[0], {Path: "e.png", Status: "modified", PatchMissing: true}},
		"no file":                nil,
	} {
		if got := Fingerprint(files); got != "" {
			t.Errorf("%s: %q, want none", name, got)
		}
	}
}
