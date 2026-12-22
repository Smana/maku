// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/maku"
)

// migration runs repo migrate against a repository whose .github/ holds files ("path" to
// contents) and returns its output, the bodies it posted by path, and the pull request's body.
func migration(t *testing.T, files map[string]string, extra map[string]ghReply) (out string, posted map[string]map[string]any, prBody string, err error) {
	t.Helper()
	const repo = "repos/acme/my-service"
	var tree []string
	for i, p := range slices.Sorted(func(yield func(string) bool) {
		for p := range files {
			if !yield(p) {
				return
			}
		}
	}) {
		tree = append(tree, fmt.Sprintf(`{"path":%q,"mode":"100644","type":"blob","sha":"blob%d"}`, strings.TrimPrefix(p, ".github/"), i))
	}
	gh := func(_ context.Context, path string) (int, []byte, error) {
		if a, ok := extra[path]; ok {
			return a.status, []byte(a.body), nil
		}
		switch path {
		case repo:
			return 200, []byte(`{"default_branch":"main"}`), nil
		case repo + "/branches/main":
			return 200, []byte(`{"commit":{"sha":"tip","commit":{"tree":{"sha":"root"}}}}`), nil
		case repo + "/git/trees/root":
			return 200, []byte(`{"tree":[{"path":".github","mode":"040000","type":"tree","sha":"dotgithub"},{"path":"README.md","mode":"100644","type":"blob","sha":"r"}]}`), nil
		case repo + "/git/trees/dotgithub?recursive=1":
			return 200, []byte(`{"tree":[` + strings.Join(append(tree, `{"path":"workflows","mode":"040000","type":"tree","sha":"w"}`), ",") + `]}`), nil
		}
		if p, ok := strings.CutPrefix(path, repo+"/contents/"); ok {
			if text, ok := files[strings.TrimSuffix(p, "?ref=main")]; ok {
				return 200, []byte(`{"encoding":"base64","content":"` + b64(text) + `"}`), nil
			}
		}
		return 404, []byte(`{"message":"Not Found"}`), nil
	}
	posted = map[string]map[string]any{}
	var buf bytes.Buffer
	r := Maku{Dir: t.TempDir(), Out: &buf, Err: &buf, GH: gh, Capture: func(_ context.Context, argv []string) (string, error) {
		if argv[1] == "pr" {
			prBody = argv[slices.Index(argv, "--body")+1]
			return "https://github.com/acme/my-service/pull/7\n", nil
		}
		raw, rerr := os.ReadFile(argv[slices.Index(argv, "--input")+1])
		if rerr != nil {
			return "", rerr
		}
		var body map[string]any
		if jerr := json.Unmarshal(raw, &body); jerr != nil {
			return "", jerr
		}
		posted[strings.TrimPrefix(argv[4], repo+"/")] = body
		return `{"sha":"made-` + argv[4][strings.LastIndex(argv[4], "/")+1:] + `"}`, nil
	}}
	err = r.Run(t.Context(), []string{"repo", "migrate", "acme/my-service"})
	return buf.String(), posted, prBody, err
}

// N3: one commit on the branch's tip that moves the file and the directory, the same blobs, and a
// pull request a person merges.
func TestRepoMigrateMovesTheSameBlobsInOneCommit(t *testing.T) {
	out, posted, body, err := migration(t, map[string]string{
		".github/agent-factory.yaml":             "factory: prod\n",
		".github/agent-factory/steering/docs.md": "## Verify\n- x\n",
		".github/agent-checks.yaml":              "steps: []\n",
	}, nil)
	if err != nil || strings.TrimSpace(out) != "https://github.com/acme/my-service/pull/7" {
		t.Fatalf("%v\n%s", err, out)
	}
	want := `{"base_tree":"root","tree":[` +
		`{"mode":"100644","path":".github/maku.yaml","sha":"blob1","type":"blob"},{"mode":"100644","path":".github/agent-factory.yaml","sha":null,"type":"blob"},` +
		`{"mode":"100644","path":".github/maku/steering/docs.md","sha":"blob2","type":"blob"},{"mode":"100644","path":".github/agent-factory/steering/docs.md","sha":null,"type":"blob"}]}`
	if got, _ := json.Marshal(posted["git/trees"]); string(got) != want {
		t.Fatalf("tree\n got %s\nwant %s", got, want)
	}
	if got, _ := json.Marshal(posted["git/commits"]); string(got) != `{"message":"chore: move Maku's configuration to .github/maku.yaml","parents":["tip"],"tree":"made-trees"}` {
		t.Fatalf("commit %s", got)
	}
	if got, _ := json.Marshal(posted["git/refs"]); string(got) != `{"ref":"refs/heads/maku/move-config","sha":"made-commits"}` {
		t.Fatalf("ref %s", got)
	}
	if !strings.Contains(body, "`.github/agent-factory.yaml` to `.github/maku.yaml`") || strings.Contains(body, "- [ ]") {
		t.Fatalf("body\n%s", body)
	}
}

// A move takes the file out from under the rules that name it: each such line is shown and listed
// in the pull request. An unreadable one is said, never taken for clean.
func TestRepoMigrateShowsWhatStopsProtecting(t *testing.T) {
	out, _, body, err := migration(t, map[string]string{
		".github/agent-factory.yaml": "factory: prod\nhardening:\n  protectedPaths:\n    - {path: '.github/agent-factory/**', on: blocked}\n",
		".github/CODEOWNERS":         "* @acme/dev\n/.github/agent-factory.yaml @acme/platform\n",
		".policy.yml":                "paths: ['^\\.github/agent-factory\\.yaml$']\n",
	}, map[string]ghReply{"repos/acme/my-service/contents/docs/CODEOWNERS?ref=main": {500, `{"message":"boom"}`}})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{".github/agent-factory.yaml:4 names", ".github/CODEOWNERS:2 names", ".policy.yml:1 names", "docs/CODEOWNERS was not read"} {
		if !strings.Contains(out, "WARN  "+w) || !strings.Contains(body, "- [ ] "+w) {
			t.Errorf("%q is not shown and listed\n%s\n%s", w, out, body)
		}
	}
}

func TestRepoMigrateRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		extra map[string]ghReply
		says  string // in the error, or in the output when there is none
		fails bool
	}{
		"already moved":  {files: map[string]string{".github/maku.yaml": "factory: prod\n"}, says: "nothing to move"},
		"not onboarded":  {says: "nothing to move"},
		"both files":     {files: map[string]string{".github/maku.yaml": "factory: a\n", ".github/agent-factory.yaml": "factory: a\n"}, says: "the same file under two names", fails: true},
		"one note twice": {files: map[string]string{".github/agent-factory.yaml": "factory: a\n", ".github/maku/steering/x.md": "a", ".github/agent-factory/steering/x.md": "b"}, says: "steering/x.md", fails: true},
		"a cut listing":  {extra: map[string]ghReply{"repos/acme/my-service/git/trees/root": {200, `{"truncated":true,"tree":[]}`}}, says: "git mv", fails: true},
		"a mixed layout": {files: map[string]string{".github/maku.yaml": "factory: a\n", ".github/agent-factory/steering/x.md": "b"}, says: "pull/7"},
	} {
		t.Run(name, func(t *testing.T) {
			out, posted, _, err := migration(t, c.files, c.extra)
			if (err != nil) != c.fails || !strings.Contains(out+fmt.Sprint(err), c.says) {
				t.Fatalf("%v\n%s", err, out)
			}
			var ee *maku.ExitError
			if c.fails && (len(posted) != 0 || (errors.As(err, &ee) && ee.Code != 1)) {
				t.Fatalf("posted %v before refusing: %v", posted, err)
			}
		})
	}
}
