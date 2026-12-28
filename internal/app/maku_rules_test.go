// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/internal/maku"
)

func TestTeachAndLearningTeachProposeARule(t *testing.T) {
	var got map[string]string
	status := http.StatusOK
	respBody := `{"status":"proposed","number":57,"url":"https://github.com/o/n/pull/57","message":"Proposed in #57."}`
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "POST /api/rules" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		got = nil
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(respBody))
	}))
	defer srv.Close()
	dir := t.TempDir()
	if err := errors.Join(
		maku.SaveJSON(filepath.Join(dir, "config.json"), &maku.Config{URL: srv.URL, HumanMode: maku.HumanModeLocal}),
		maku.SaveJSON(filepath.Join(dir, "token.json"), &oauth2.Token{AccessToken: "tok", Expiry: time.Now().Add(time.Hour)})); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	m := Maku{Dir: dir, HC: srv.Client(), Stream: srv.Client(), Out: &out, Err: &out}

	for _, prefix := range [][]string{{"teach"}, {"learning", "teach"}} {
		out.Reset()
		args := append(append([]string{}, prefix...), "--repo", "o/n", "Run", "task check.")
		if err := m.Run(t.Context(), args); err != nil {
			t.Fatalf("%v: %v", prefix, err)
		}
		if out.String() != "Proposed in #57.\nhttps://github.com/o/n/pull/57\n" || got["repository"] != "o/n" || got["text"] != "Run task check." {
			t.Fatalf("%v: out %q, sent %v", prefix, out.String(), got)
		}
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"teach", "--repo", "o/n", "--json", "Run task check."}); err != nil {
		t.Fatalf("teach --json: %v", err)
	}
	if strings.TrimSpace(out.String()) != respBody {
		t.Fatalf("teach --json = %q, want %q", out.String(), respBody)
	}

	status = http.StatusForbidden
	respBody = `{"code":"not_permitted","message":"You need write access to o/n to propose a rule."}`
	err := m.Run(t.Context(), []string{"teach", "--repo", "o/n", "x"})
	if err == nil || !strings.Contains(err.Error(), "You need write access to o/n to propose a rule.") {
		t.Fatalf("a refusal must print the broker's sentence: %v", err)
	}
	for _, args := range [][]string{
		{"teach", "--repo", "o/n"},
		{"teach", "--class", "docs", "x"},
		{"teach", "--paths", "docs/**", "x"},
		{"learning", "teach", "--class", "docs", "x"},
		{"learning", "teach", "--paths", "docs/**", "x"},
	} {
		var exit *maku.ExitError
		if err := m.Run(t.Context(), args); !errors.As(err, &exit) || exit.Code != 2 {
			t.Errorf("%v: %v, want exit 2", args, err)
		}
	}
}

func TestTopLevelSkillsAndOfflineSkillInstall(t *testing.T) {
	var paths []string
	var bodies []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r.Body)
		paths = append(paths, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		bodies = append(bodies, buf.String())
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/skills":
			_, _ = w.Write([]byte(`{"enabled":true,"skills":[]}`))
		case strings.HasSuffix(r.URL.Path, "/actions"):
			_, _ = w.Write([]byte(`{"skill":{"name":"chart-check","state":"stopped"}}`))
		case strings.HasPrefix(r.URL.Path, "/api/skills/"):
			_, _ = w.Write([]byte(`{"enabled":true,"skill":{"name":"chart-check","description":"Check charts.","state":"offered","offered":1,"loaded":0},"text":"Run it.","links":{"file":"https://github.com/o/n/blob/main/.agents/skills/chart-check/SKILL.md"}}`))
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	if err := errors.Join(
		maku.SaveJSON(filepath.Join(dir, "config.json"), &maku.Config{URL: srv.URL, HumanMode: maku.HumanModeLocal}),
		maku.SaveJSON(filepath.Join(dir, "token.json"), &oauth2.Token{AccessToken: "tok", Expiry: time.Now().Add(time.Hour)})); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	m := Maku{Dir: dir, HC: srv.Client(), Stream: srv.Client(), Out: &out, Err: &out}
	for _, args := range [][]string{
		{"skills", "--repo", "o/n"},
		{"learning", "skills", "--repo", "o/n"},
		{"skill", "chart-check", "--repo", "o/n"},
		{"learning", "skill", "chart-check", "--repo", "o/n"},
		{"skill", "chart-check", "stop", "--reason", "stale", "--repo", "o/n"},
	} {
		if err := m.Run(t.Context(), args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	wantPaths := []string{
		"GET /api/skills?repo=o%2Fn",
		"GET /api/skills?repo=o%2Fn",
		"GET /api/skills/o/n/chart-check?",
		"GET /api/skills/o/n/chart-check?",
		"POST /api/skills/o/n/chart-check/actions?",
	}
	if len(paths) != len(wantPaths) {
		t.Fatalf("paths = %v, want %v", paths, wantPaths)
	}
	for i := range wantPaths {
		if paths[i] != wantPaths[i] {
			t.Fatalf("paths[%d] = %q, want %q", i, paths[i], wantPaths[i])
		}
	}
	if !strings.Contains(bodies[4], `"reason":"stale"`) {
		t.Fatalf("stop body = %q", bodies[4])
	}

	offline := Maku{Dir: t.TempDir(), Out: &out, Err: &out}
	if err := offline.Run(t.Context(), []string{"skill", "install", "--dir", t.TempDir()}); err != nil {
		t.Fatalf("skill install offline: %v", err)
	}
	// Authenticated skill commands require config, unlike `skill install`.
	if err := offline.Run(t.Context(), []string{"skill", "chart-check", "--repo", "o/n"}); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("unconfigured skill show = %v, want not configured", err)
	}
}

func TestHelpTeachAndSkills(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"help", "teach"}, "  teach <text>"},
		{[]string{"help", "skills"}, "  skills [--repo"},
		{[]string{"help", "skill"}, "  skill <name>"},
	} {
		out, err := runHelp(t, tc.args...)
		if err != nil || !strings.Contains(out, tc.want) {
			t.Errorf("%v: err=%v\n%s", tc.args, err, out)
		}
	}
}
