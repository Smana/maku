// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// GH files with the developer's gh: each value joined to its flag, the body on stdin, no label.
func TestGHFilesWithoutALabel(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + filepath.Join(dir, "args") + "\ncat > " + filepath.Join(dir, "stdin") +
		"\necho https://github.com/Smana/a/issues/7\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	url, err := GH(t.Context(), "Smana/a", "docs: a dead link", "## What is wrong\nx")
	if err != nil || url != "https://github.com/Smana/a/issues/7" {
		t.Fatalf("%q %v", url, err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	stdin, _ := os.ReadFile(filepath.Join(dir, "stdin"))
	if string(args) != "issue\ncreate\n--repo=Smana/a\n--title=docs: a dead link\n--body-file=-\n" || string(stdin) != "## What is wrong\nx" {
		t.Fatalf("args %q stdin %q", args, stdin)
	}
}

// An issue is started once it has had factory/ready: the factory takes the label off when it takes the issue.
func TestGHIssueStarted(t *testing.T) {
	for _, tc := range []struct {
		name, prints string
		want         bool
	}{
		{"never labelled", "false\n", false},
		{"labelled, and the label is gone", "true\n", true},
		{"labelled on the second page of events", "false\ntrue\n", true},
		{"no event at all", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + filepath.Join(dir, "args") + "\nprintf '" + strings.ReplaceAll(tc.prints, "\n", "\\n") + "'\n"
			if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			got, err := GHIssueStarted(t.Context(), "Smana/a", 7)
			if err != nil || got != tc.want {
				t.Fatalf("started = %v %v, want %v", got, err, tc.want)
			}
			args, _ := os.ReadFile(filepath.Join(dir, "args"))
			if want := "api\n--paginate\nrepos/Smana/a/issues/7/events?per_page=100\n--jq\nany(.[]; .event == \"labeled\" and .label.name == \"factory/ready\")\n"; string(args) != want {
				t.Fatalf("gh ran with %q, want %q", args, want)
			}
		})
	}
}

func TestGHLabelArgs(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + filepath.Join(dir, "args") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := GHLabel(t.Context(), "Smana/a", 7, "factory/ready"); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if string(args) != "issue\nedit\n7\n--repo=Smana/a\n--add-label=factory/ready\n" {
		t.Fatalf("%q", args)
	}
}

func TestIssueNumber(t *testing.T) {
	for url, want := range map[string]int{
		"https://github.com/Smana/a/issues/7":   7,
		"https://github.com/Smana/b/issues/7":   0,
		"https://github.com/Smana/a/pull/7":     0,
		"https://github.com/Smana/a/issues/7/x": 0,
		"https://github.com/Smana/a/issues/0":   0,
		"http://github.com/Smana/a/issues/7":    0,
		"":                                      0,
		"https://github.com/smana/A/issues/7":   7, // gh prints the canonical case
	} {
		n, err := issueNumber(url, "Smana/a")
		if (err == nil) != (want != 0) || n != want {
			t.Errorf("%q: %d %v", url, n, err)
		}
	}
}

func TestGHCallsTimeOut(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	old := ghTimeout
	ghTimeout = 100 * time.Millisecond
	t.Cleanup(func() { ghTimeout = old })
	start := time.Now()
	if err := GHLabel(t.Context(), "Smana/a", 7, "factory/ready"); err == nil {
		t.Fatal("label")
	}
	if _, err := GH(t.Context(), "Smana/a", "t", "b"); err == nil {
		t.Fatal("file")
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("gh was not cut off")
	}
}

func TestLabelArgsNeverAShell(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + filepath.Join(dir, "args") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := GHAddLabel(t.Context(), "Smana/a", 7, "class:docs-links; rm -rf /"); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if string(args) != "api\n-X\nPOST\nrepos/Smana/a/issues/7/labels\n-f\nlabels[]=class:docs-links; rm -rf /\n" {
		t.Fatalf("%q", args)
	}
}

// D10: the approval is the developer's own, of the exact head they were shown, each value its own
// argument: no token on argv, no shell.
func TestGHApproveArgs(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + filepath.Join(dir, "args") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	head := "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"
	if err := GHApprove(t.Context(), "Smana/a", 12, head); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if want := "api\n-X\nPOST\nrepos/Smana/a/pulls/12/reviews\n-f\ncommit_id=" + head + "\n-f\nevent=APPROVE\n"; string(args) != want {
		t.Fatalf("%q, want %q", args, want)
	}
}
