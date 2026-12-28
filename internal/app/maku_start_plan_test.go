// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/internal/maku"
)

// maku start --plan <id> skips planning (POST /api/handoffs) and checks/confirms the stored plan
// directly via POST /api/handoffs/<id>/check, then files after the developer confirms.
func TestMakuStartWithPlanSkipsPlanning(t *testing.T) {
	var planned, checked, filed bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/handoffs":
			planned = true
			http.Error(w, "should not plan again", http.StatusInternalServerError)
		case r.Method == http.MethodPost && r.URL.Path == "/api/handoffs/p_8f3a/check":
			checked = true
			_, _ = w.Write([]byte(`{"repository":"acme/api","title":"Add retry","body":"Add retry to uploader","hash":"h1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	out := &strings.Builder{}
	r := Maku{
		Dir: dir,
		HC:  srv.Client(),
		Out: out,
		Err: &strings.Builder{},
		Ask: func(prompt string) (bool, error) {
			if !strings.Contains(prompt, "File and start?") {
				t.Errorf("unexpected prompt %q", prompt)
			}
			return true, nil
		},
		FileIssue: func(_ context.Context, repo, title, _ string) (string, error) {
			filed = true
			if repo != "acme/api" || title != "Add retry" {
				t.Errorf("filed %s %q", repo, title)
			}
			return "https://github.com/acme/api/issues/412", nil
		},
		LabelIssue: func(context.Context, string, int, string) error { return nil },
	}
	if err := r.Run(t.Context(), []string{"configure", "--url", srv.URL, "--issuer", srv.URL, "--client-id", "cli", "--project-id", "1"}); err != nil {
		t.Fatal(err)
	}
	if err := maku.SaveToken(filepath.Join(dir, "token.json"), &oauth2.Token{
		AccessToken: "tok-test",
		TokenType:   "Bearer",
		Expiry:      time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(t.Context(), []string{"start", "--plan", "p_8f3a"}); err != nil {
		t.Fatalf("start --plan failed: %v\n%s", err, out)
	}
	if planned || !checked || !filed {
		t.Fatalf("planned=%v checked=%v filed=%v", planned, checked, filed)
	}
	if strings.Contains(out.String(), "Last time this") {
		t.Fatalf("unexpected tip line without a tip:\n%s", out)
	}
}

func TestMakuStartPrintsTipWhenPresent(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/api/handoffs/p_8f3a/check" {
			_, _ = w.Write([]byte(`{"repository":"acme/api","title":"Add retry","body":"Add retry to uploader","hash":"h1","tip":{"pain":"off_course","line":"Next time, say what to leave alone: a path or a feature."}}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	out := &strings.Builder{}
	r := Maku{
		Dir: dir,
		HC:  srv.Client(),
		Out: out,
		Err: &strings.Builder{},
		Ask: func(string) (bool, error) { return false, nil },
	}
	if err := r.Run(t.Context(), []string{"configure", "--url", srv.URL, "--issuer", srv.URL, "--client-id", "cli", "--project-id", "1"}); err != nil {
		t.Fatal(err)
	}
	if err := maku.SaveToken(filepath.Join(dir, "token.json"), &oauth2.Token{
		AccessToken: "tok-test",
		TokenType:   "Bearer",
		Expiry:      time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(t.Context(), []string{"start", "--plan", "p_8f3a"}); err != nil {
		t.Fatalf("start --plan failed: %v\n%s", err, out)
	}
	if want := "Last time this went off course. Next time, say what to leave alone: a path or a feature."; !strings.Contains(out.String(), want) {
		t.Fatalf("missing tip line %q in:\n%s", want, out)
	}
}
