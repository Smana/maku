// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/internal/maku"
)

type lessonBrokerCall struct {
	Method string
	Path   string
	Query  string
	Body   string
}

type fakeLessonBroker struct {
	srv       *httptest.Server
	mu        sync.Mutex
	calls     []lessonBrokerCall
	listBody  string
	listCode  int
	postCode  int
	postBody  string
	patchCode int
	patchBody string
	actCode   int
	actBody   string
	codifyOut string
}

func newFakeLessonBroker(t *testing.T) *fakeLessonBroker {
	t.Helper()
	b := &fakeLessonBroker{
		listCode:  http.StatusOK,
		listBody:  `{"enabled":true,"repository":"o/n","viewer":{"canTeach":true,"canStop":true,"canResume":true},"lessons":[{"id":"L-1","number":1,"version":1,"state":"active","text":"Run task check.","class":"docs","paths":["docs/**"],"taughtBy":"bob","source":"https://github.com/o/n/issues/1","recallCount":4,"lastRecalledAt":"2026-12-01T10:00:00Z","notRelevantCount":0,"createdAt":"2026-11-30T08:00:00Z","updatedAt":"2026-12-01T10:00:00Z"}]}`,
		postCode:  http.StatusCreated,
		postBody:  `{"lesson":{"id":"L-2","number":2,"version":1,"state":"active","text":"Check charts.","class":"docs","paths":["charts/**"],"taughtBy":"bob","source":"","recallCount":0,"lastRecalledAt":null,"notRelevantCount":0,"createdAt":"2026-12-01T11:00:00Z","updatedAt":"2026-12-01T11:00:00Z"}}`,
		patchCode: http.StatusOK,
		patchBody: `{"lesson":{"id":"L-1","number":1,"version":2,"state":"active","text":"Updated task check.","class":"helm","paths":["charts/**"],"taughtBy":"bob","source":"https://github.com/o/n/issues/1","recallCount":4,"lastRecalledAt":"2026-12-01T10:00:00Z","notRelevantCount":0,"createdAt":"2026-11-30T08:00:00Z","updatedAt":"2026-12-01T11:10:00Z"}}`,
		actCode:   http.StatusOK,
		actBody:   `{"lesson":{"id":"L-1","number":1,"version":1,"state":"stopped","text":"Run task check.","class":"docs","paths":["docs/**"],"taughtBy":"bob","source":"","recallCount":4,"lastRecalledAt":"2026-12-01T10:00:00Z","notRelevantCount":0,"createdAt":"2026-11-30T08:00:00Z","updatedAt":"2026-12-01T11:05:00Z"}}`,
		codifyOut: `{"lesson":{"id":"L-1","number":1,"version":1,"state":"active","text":"Run task check.","class":"docs","paths":["docs/**"],"taughtBy":"bob","source":"","recallCount":10,"lastRecalledAt":"2026-12-01T10:00:00Z","notRelevantCount":0,"readyToCodify":true,"codifyPR":42,"createdAt":"2026-11-01T08:00:00Z","updatedAt":"2026-12-01T11:15:00Z"},"pullRequest":{"number":42,"url":"https://github.com/o/n/pull/42","created":true}}`,
	}
	b.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		b.mu.Lock()
		b.calls = append(b.calls, lessonBrokerCall{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.RawQuery,
			Body:   string(raw),
		})
		listCode, listBody := b.listCode, b.listBody
		postCode, postBody := b.postCode, b.postBody
		patchCode, patchBody := b.patchCode, b.patchBody
		actCode, actBody := b.actCode, b.actBody
		codifyOut := b.codifyOut
		b.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/lessons":
			w.WriteHeader(listCode)
			_, _ = w.Write([]byte(listBody))
		case r.Method == http.MethodPost && r.URL.Path == "/api/lessons":
			w.WriteHeader(postCode)
			_, _ = w.Write([]byte(postBody))
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/api/lessons/"):
			w.WriteHeader(patchCode)
			_, _ = w.Write([]byte(patchBody))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/lessons/") && strings.HasSuffix(r.URL.Path, "/actions"):
			if strings.Contains(string(raw), `"codify"`) && actCode == http.StatusOK {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(codifyOut))
				return
			}
			w.WriteHeader(actCode)
			_, _ = w.Write([]byte(actBody))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"not_found","message":"Not found."}`))
		}
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func lessonApp(t *testing.T, b *fakeLessonBroker) (Maku, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	if err := maku.SaveJSON(filepath.Join(dir, "config.json"), &maku.Config{URL: b.srv.URL, HumanMode: maku.HumanModeLocal}); err != nil {
		t.Fatal(err)
	}
	if err := maku.SaveJSON(filepath.Join(dir, "token.json"), &oauth2.Token{AccessToken: "tok", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	return Maku{Dir: dir, HC: b.srv.Client(), Stream: b.srv.Client(), Out: &out, Err: &errOut}, &out, &errOut
}

func TestLearningIsDispatched(t *testing.T) {
	b := newFakeLessonBroker(t)
	m, out, _ := lessonApp(t, b)

	if err := m.Run(t.Context(), []string{"learning", "list", "--repo", "o/n"}); err != nil {
		t.Fatalf("learning list: %v", err)
	}
	if len(b.calls) != 1 || b.calls[0].Path != "/api/lessons" || b.calls[0].Query != "repo=o%2Fn" {
		t.Fatalf("calls = %+v", b.calls)
	}
	if !strings.Contains(out.String(), "L-1") {
		t.Fatalf("output missing L-1:\n%s", out.String())
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "teach", "--repo", "o/n", "--class", "docs", "--paths", "charts/**", "Check charts."}); err != nil {
		t.Fatalf("learning teach: %v", err)
	}
	if !strings.Contains(out.String(), "L-2") {
		t.Fatalf("teach output missing L-2:\n%s", out.String())
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "show", "--repo", "o/n", "L-1"}); err != nil {
		t.Fatalf("learning show: %v", err)
	}
	if !strings.Contains(out.String(), "Run task check.") {
		t.Fatalf("show output missing text:\n%s", out.String())
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "stop", "--repo", "o/n", "L-1"}); err != nil {
		t.Fatalf("learning stop: %v", err)
	}
	if !strings.Contains(out.String(), "stopped") {
		t.Fatalf("stop output:\n%s", out.String())
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "resume", "--repo", "o/n", "L-1"}); err != nil {
		t.Fatalf("learning resume: %v", err)
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "edit", "--repo", "o/n", "L-1", "--text", "Updated task check.", "--class", "helm", "--paths", "charts/**"}); err != nil {
		t.Fatalf("learning edit: %v", err)
	}
	if !strings.Contains(out.String(), "L-1 (v2): Updated task check.") {
		t.Fatalf("edit output:\n%s", out.String())
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "codify", "--repo", "o/n", "L-1"}); err != nil {
		t.Fatalf("learning codify: %v", err)
	}
	if strings.TrimSpace(out.String()) != "https://github.com/o/n/pull/42" {
		t.Fatalf("codify output = %q, want PR URL", out.String())
	}
}

func TestRepoDefaultsToOrigin(t *testing.T) {
	b := newFakeLessonBroker(t)
	m, _, _ := lessonApp(t, b)

	repoDir := t.TempDir()
	for _, argv := range [][]string{
		{"git", "-C", repoDir, "init"},
		{"git", "-C", repoDir, "remote", "add", "origin", "git@github.com:o/n.git"},
	} {
		if out, err := exec.CommandContext(t.Context(), argv[0], argv[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", argv, err, out)
		}
	}
	m.Cwd = repoDir
	if err := m.Run(t.Context(), []string{"learning", "list"}); err != nil {
		t.Fatalf("learning list in git repo: %v", err)
	}
	if len(b.calls) != 1 || b.calls[0].Query != "repo=o%2Fn" {
		t.Fatalf("calls = %+v, want repo=o%%2Fn", b.calls)
	}

	// Outside a git repo without --repo -> exit 2 and "pass --repo owner/name".
	nonGit := t.TempDir()
	m.Cwd = nonGit
	err := m.Run(t.Context(), []string{"learning", "list"})
	var ee *maku.ExitError
	if !errors.As(err, &ee) || ee.Code != 2 || !strings.Contains(err.Error(), "pass --repo owner/name") {
		t.Fatalf("outside repo error = %v (want exit 2 and 'pass --repo owner/name')", err)
	}
}

func TestListPrintsAScannableTable(t *testing.T) {
	b := newFakeLessonBroker(t)
	m, out, _ := lessonApp(t, b)

	if err := m.Run(t.Context(), []string{"learning", "list", "--repo", "o/n"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, col := range []string{"ID", "STATE", "CLASS", "USED", "LAST USED", "TEXT"} {
		if !strings.Contains(got, col) {
			t.Errorf("table missing column %q:\n%s", col, got)
		}
	}
	if !strings.Contains(got, "L-1") || !strings.Contains(got, "Run task check.") {
		t.Errorf("table missing row:\n%s", got)
	}

	// Empty list prints exact message.
	b.mu.Lock()
	b.listBody = `{"enabled":true,"repository":"o/n","viewer":{"canTeach":true,"canStop":true,"canResume":true},"lessons":[]}`
	b.mu.Unlock()
	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "list", "--repo", "o/n"}); err != nil {
		t.Fatal(err)
	}
	wantEmpty := `No lessons in o/n. Teach one: maku learning teach "…"`
	if !strings.Contains(out.String(), wantEmpty) {
		t.Fatalf("empty output = %q, want %q", out.String(), wantEmpty)
	}
}

func TestBrokerTextIsSafe(t *testing.T) {
	b := newFakeLessonBroker(t)
	b.listBody = `{"enabled":true,"repository":"o/n","viewer":{"canTeach":true,"canStop":true,"canResume":true},"lessons":[{"id":"L-1","number":1,"version":1,"state":"active","text":"Bad \u001b[31mtext","class":"docs","paths":[],"taughtBy":"bob","source":"","recallCount":1,"lastRecalledAt":null,"notRelevantCount":0,"createdAt":"2026-11-30T08:00:00Z","updatedAt":"2026-12-01T10:00:00Z"}]}`
	m, out, _ := lessonApp(t, b)

	if err := m.Run(t.Context(), []string{"learning", "list", "--repo", "o/n"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\x1b") {
		t.Fatalf("output contains escape byte:\n%q", out.String())
	}
	if !strings.Contains(out.String(), "Bad [31mtext") {
		t.Fatalf("output missing sanitized text:\n%q", out.String())
	}
}

func TestRefusalIsASentence(t *testing.T) {
	b := newFakeLessonBroker(t)
	b.postCode = http.StatusForbidden
	b.postBody = `{"code":"not_permitted","message":"You need write access to o/n to teach a lesson."}`
	m, _, _ := lessonApp(t, b)

	err := m.Run(t.Context(), []string{"learning", "teach", "--repo", "o/n", "Run checks."})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var ee *maku.ExitError
	if errors.As(err, &ee) && ee.Code != 1 {
		t.Fatalf("exit code = %d, want 1", ee.Code)
	}
	if !strings.Contains(err.Error(), "You need write access to o/n to teach a lesson.") {
		t.Fatalf("error = %q, want server sentence", err.Error())
	}
}

func TestHelpLearning(t *testing.T) {
	var out bytes.Buffer
	err := (Maku{Dir: t.TempDir(), Out: &out, Err: &out}).Run(t.Context(), []string{"help", "learning"})
	if err != nil {
		t.Fatalf("help learning: %v", err)
	}
	for _, want := range []string{"learning teach", "learning list", "learning show", "learning edit", "learning stop", "learning resume", "learning codify"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help learning missing %q:\n%s", want, out.String())
		}
	}
}

func TestStartWithoutLessons(t *testing.T) {
	b := newMakuBroker(t)
	var seenPaths []string
	var startBody map[string]any
	b.handoff = func(path string, raw []byte) (int, string) {
		seenPaths = append(seenPaths, path)
		switch path {
		case "/api/handoffs":
			return http.StatusOK, `{"apiVersion":"handoff/v1","id":"h-nolessons","text":"Handoff h-nolessons","ready":true,"workflow":"standard","budget":3.0,"repository":"Smana/maku","title":"fix: bug","body":"## What is wrong\nBug."}`
		case "/api/handoffs/h-nolessons/check":
			return http.StatusOK, `{"id":"h-nolessons","hash":"sha256:` + strings.Repeat("d", 64) + `","canStart":true,"linked":true,"workflow":"standard","repository":"Smana/maku","title":"fix: bug","body":"## What is wrong\nBug.","plan":{"repository":"Smana/maku","budget":{"ceilingUSD":3.0},"issues":[{"index":1,"title":"fix: bug","body":"## What is wrong\nBug."}]}}`
		case "/api/handoffs/h-nolessons/start":
			_ = json.Unmarshal(raw, &startBody)
			return http.StatusCreated, `{"repository":"Smana/maku","issue":55,"url":"https://github.com/Smana/maku/issues/55","labels":["factory/ready"],"viewer":"bob"}`
		default:
			return http.StatusNotFound, `{"error":"not_found"}`
		}
	}

	r, out := configured(t, b)
	r.Ask = func(_ string) (bool, error) {
		return true, nil
	}
	ghCalled := false
	r.FileIssue = func(context.Context, string, string, string) (string, error) {
		ghCalled = true
		return "", nil
	}
	// Ensure Cwd does not matter when passing --repository.
	t.Setenv("NO_COLOR", "1")

	if err := r.Run(t.Context(), []string{"start", "--repository", "Smana/maku", "--without-lessons", "fix bug"}); err != nil {
		t.Fatalf("maku start --without-lessons: %v", err)
	}
	if ghCalled {
		t.Fatal("FileIssue should not be called when --without-lessons uses broker start")
	}
	if startBody == nil || startBody["withoutLessons"] != true {
		t.Fatalf("start body = %+v, want withoutLessons: true", startBody)
	}
	if !strings.Contains(out.String(), "https://github.com/Smana/maku/issues/55") {
		t.Fatalf("output missing issue URL:\n%s", out.String())
	}
}

func TestLearningJSONOutput(t *testing.T) {
	b := newFakeLessonBroker(t)
	m, out, _ := lessonApp(t, b)

	if err := m.Run(t.Context(), []string{"learning", "list", "--repo", "o/n", "--json"}); err != nil {
		t.Fatalf("learning list --json: %v", err)
	}
	if strings.TrimSpace(out.String()) != b.listBody {
		t.Fatalf("list --json = %s, want %s", out.String(), b.listBody)
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "teach", "--repo", "o/n", "--json", "Check charts."}); err != nil {
		t.Fatalf("learning teach --json: %v", err)
	}
	if strings.TrimSpace(out.String()) != b.postBody {
		t.Fatalf("teach --json = %s, want %s", out.String(), b.postBody)
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "stop", "--repo", "o/n", "--json", "L-1"}); err != nil {
		t.Fatalf("learning stop --json: %v", err)
	}
	if strings.TrimSpace(out.String()) != b.actBody {
		t.Fatalf("stop --json = %s, want %s", out.String(), b.actBody)
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "show", "--repo", "o/n", "--json", "L-1"}); err != nil {
		t.Fatalf("learning show --json: %v", err)
	}
	var shown maku.Lesson
	if err := json.Unmarshal(out.Bytes(), &shown); err != nil || shown.ID != "L-1" {
		t.Fatalf("show --json = %s (err=%v)", out.String(), err)
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "edit", "--repo", "o/n", "--json", "L-1", "--text", "Updated task check."}); err != nil {
		t.Fatalf("learning edit --json: %v", err)
	}
	if strings.TrimSpace(out.String()) != b.patchBody {
		t.Fatalf("edit --json = %s, want %s", out.String(), b.patchBody)
	}

	out.Reset()
	if err := m.Run(t.Context(), []string{"learning", "codify", "--repo", "o/n", "--json", "L-1"}); err != nil {
		t.Fatalf("learning codify --json: %v", err)
	}
	if strings.TrimSpace(out.String()) != b.codifyOut {
		t.Fatalf("codify --json = %s, want %s", out.String(), b.codifyOut)
	}
}
