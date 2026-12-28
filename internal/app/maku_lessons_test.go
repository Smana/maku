// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/internal/maku"
)

func TestRepoDefaultsToOrigin(t *testing.T) {
	var queries []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"enabled":true,"repository":"o/n","skills":[]}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	if err := maku.SaveJSON(filepath.Join(dir, "config.json"), &maku.Config{URL: srv.URL, HumanMode: maku.HumanModeLocal}); err != nil {
		t.Fatal(err)
	}
	if err := maku.SaveJSON(filepath.Join(dir, "token.json"), &oauth2.Token{AccessToken: "tok", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	m := Maku{Dir: dir, HC: srv.Client(), Stream: srv.Client(), Out: &out, Err: &errOut}

	repoDir := t.TempDir()
	for _, argv := range [][]string{
		{"git", "-C", repoDir, "init"},
		{"git", "-C", repoDir, "remote", "add", "origin", "git@github.com:o/n.git"},
	} {
		if cmdOut, err := exec.CommandContext(t.Context(), argv[0], argv[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", argv, err, cmdOut)
		}
	}
	m.Cwd = repoDir
	if err := m.Run(t.Context(), []string{"skills"}); err != nil {
		t.Fatalf("skills in git repo: %v", err)
	}
	if len(queries) != 1 || queries[0] != "repo=o%2Fn" {
		t.Fatalf("queries = %+v, want repo=o%%2Fn", queries)
	}

	// Outside a git repo without --repo -> exit 2 and "pass --repo owner/name".
	m.Cwd = t.TempDir()
	err := m.Run(t.Context(), []string{"skills"})
	var ee *maku.ExitError
	if !errors.As(err, &ee) || ee.Code != 2 || !strings.Contains(err.Error(), "pass --repo owner/name") {
		t.Fatalf("outside repo error = %v (want exit 2 and 'pass --repo owner/name')", err)
	}
}

func TestHelpLearning(t *testing.T) {
	var out bytes.Buffer
	err := (Maku{Dir: t.TempDir(), Out: &out, Err: &out}).Run(t.Context(), []string{"help", "learning"})
	if err != nil {
		t.Fatalf("help learning: %v", err)
	}
	for _, want := range []string{"learning skills", "learning skill"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help learning missing %q:\n%s", want, out.String())
		}
	}
	for _, gone := range []string{"learning list", "learning show", "learning edit", "learning stop", "learning resume", "learning codify"} {
		if strings.Contains(out.String(), gone) {
			t.Errorf("help learning still shows %q:\n%s", gone, out.String())
		}
	}
}

func TestLearningRemovedSubcommandsFail(t *testing.T) {
	dir := t.TempDir()
	if err := maku.SaveJSON(filepath.Join(dir, "config.json"), &maku.Config{URL: "http://127.0.0.1:1", HumanMode: maku.HumanModeLocal}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	m := Maku{Dir: dir, Out: &out, Err: &out}
	for _, sub := range []string{"list", "show", "edit", "stop", "resume", "codify"} {
		err := m.Run(t.Context(), []string{"learning", sub})
		var ee *maku.ExitError
		if !errors.As(err, &ee) || ee.Code != 2 {
			t.Errorf("learning %s = %v, want exit 2", sub, err)
		}
	}
}
