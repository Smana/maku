// SPDX-License-Identifier: Apache-2.0

package fence

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/repopath"
)

// N3's table: the file is read under the one name a repository has, a move between the names
// changes nothing, and a file under both disowns the repository at once, saying which two files,
// with no fallback to the last valid owner and no "not onboarded".
func TestTheFileMovesAndNeverDoubles(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	const repo, body = "acme/app", "factory: aws-0\nmergePolicies: []\n"
	fs := &files{by: map[string]file{repo: {body, true, nil}}, paths: map[string]string{}}
	var heard []string
	f := &Fence{Name: "aws-0", Read: fs.read, Repositories: listed(repo), Stale: 15 * time.Minute, Now: func() time.Time { return now },
		OnFile:     func(_ context.Context, _ string, b []byte) { heard = append(heard, "file "+string(b)) },
		OnDisowned: func(context.Context, string) { heard = append(heard, "disowned") },
		OnAbsent:   func(context.Context, string) { heard = append(heard, "absent") },
		OnInvalid: func(_ context.Context, _ string, _ []byte, err error, fallback bool) {
			if fallback {
				t.Error("a fallback owner while both names are present")
			}
			heard = append(heard, "invalid "+err.Error())
		}}
	step := func(name, path string, v file, owned bool, want ...string) {
		t.Helper()
		heard = nil
		fs.paths[repo] = path
		fs.set(repo, v)
		now = now.Add(5 * time.Minute)
		if err := f.Refresh(t.Context()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if f.Owned(repo) != owned || f.File(repo) != path || f.FenceMissing(repo) || strings.Join(heard, "|") != strings.Join(want, "|") {
			t.Fatalf("%s: owned %v, file %s, missing %v, heard %q", name, f.Owned(repo), f.File(repo), f.FenceMissing(repo), heard)
		}
	}
	step("the old name", repopath.OldFile, file{body, true, nil}, true, "file "+body)
	step("moved", repopath.File, file{body, true, nil}, true, "file "+body)
	both := repopath.Both(repopath.File)
	step("both", repopath.File, file{"", false, both}, false, "disowned", "invalid "+both.Error())
	if s := both.Error(); !strings.Contains(s, repopath.File) || !strings.Contains(s, repopath.OldFile) {
		t.Fatalf("the reason does not name both files: %s", s)
	}
	step("one kept", repopath.File, file{body, true, nil}, true, "file "+body)

	// Neither name is one absence; a failed read is none, and says nothing.
	heard = nil
	fs.set(repo, file{err: errors.New("github down")})
	if err := f.Refresh(t.Context()); err == nil || len(heard) != 0 || !f.Owned(repo) {
		t.Fatalf("a failed read: %v, heard %q, owned %v", err, heard, f.Owned(repo))
	}
	fs.set(repo, file{})
	if err := f.Refresh(t.Context()); err != nil || strings.Join(heard, "|") != "disowned|absent" || !f.FenceMissing(repo) {
		t.Fatalf("under neither name: %v, heard %q", err, heard)
	}
}
