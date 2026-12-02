// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-github/v92/github"

	"github.com/Smana/maku/internal/httpx"
)

func TestUpdateFileOmitsSHAWhenCreatingNewFile(t *testing.T) {
	_, pemKey := newKey(t)
	clk := &clock{t: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}

	var bodies []map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/Smana/demo/installation", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":42,"permissions":{"contents":"write","pull_requests":"write"}}`)
	})
	mux.HandleFunc("POST /app/installations/42/access_tokens", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"token":"inst-tok","expires_at":"2026-12-01T11:00:00Z"}`)
	})
	mux.HandleFunc("PUT /repos/Smana/demo/contents/{path...}", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, payload)
		// GitHub's REST Contents API rejects `"sha": ""` when creating a new file.
		if sha, hasSHA := payload["sha"]; hasSHA && sha == "" {
			http.Error(w, `{"message":"Invalid request.\n\n\"sha\" wasn't supplied."}`, http.StatusUnprocessableEntity)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"content":{"sha":"newblob"}}`)
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	idFile, keyFile := filepath.Join(dir, "app_id"), filepath.Join(dir, "private_key")
	if err := os.WriteFile(idFile, []byte("12345\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pemKey, 0o600); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	g, err := Connect(t.Context(), Options{
		Repository:     "Smana/demo",
		AppIDFile:      idFile,
		PrivateKeyFile: keyFile,
		APIURL:         srv.URL + "/",
		UserAgent:      "agent-factory/test",
		HTTP:           httpx.New(5*time.Second, roots),
		Now:            clk.now,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := g.UpdateFile(t.Context(), ".github/agent-factory/steering/docs.md", "maku/codify-docs-L-1", "codify", []byte("# Steering: docs\n"), ""); err != nil {
		t.Fatalf("create new file via UpdateFile failed: %v", err)
	}
	if _, hasSHA := bodies[0]["sha"]; hasSHA {
		t.Fatalf("create request unexpectedly included sha=%v", bodies[0]["sha"])
	}

	if err := g.UpdateFile(t.Context(), ".github/agent-factory/steering/docs.md", "maku/codify-docs-L-1", "codify", []byte("# Steering: docs\n"), "abc123"); err != nil {
		t.Fatalf("update existing file via UpdateFile failed: %v", err)
	}
	if got := bodies[1]["sha"]; got != "abc123" {
		t.Fatalf("update request sha = %v, want abc123", got)
	}
}

func TestCreateBranch422(t *testing.T) {
	tests := []struct {
		name            string
		message         string
		wantBranchExist bool
	}{
		{
			name:            "reference already exists",
			message:         "Reference already exists",
			wantBranchExist: true,
		},
		{
			name:            "repository rule violations",
			message:         "Repository rule violations found\n\nCannot create ref due to ruleset.",
			wantBranchExist: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, pemKey := newKey(t)
			clk := &clock{t: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}

			mux := http.NewServeMux()
			mux.HandleFunc("GET /repos/Smana/demo/installation", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"id":42,"permissions":{"contents":"write","pull_requests":"write"}}`)
			})
			mux.HandleFunc("POST /app/installations/42/access_tokens", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"token":"inst-tok","expires_at":"2026-12-01T11:00:00Z"}`)
			})
			mux.HandleFunc("GET /repos/Smana/demo/branches/main", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"name":"main","commit":{"sha":"deadbeef"}}`)
			})
			mux.HandleFunc("POST /repos/Smana/demo/git/refs", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(map[string]string{"message": tc.message})
			})
			srv := httptest.NewTLSServer(mux)
			t.Cleanup(srv.Close)

			dir := t.TempDir()
			idFile, keyFile := filepath.Join(dir, "app_id"), filepath.Join(dir, "private_key")
			if err := os.WriteFile(idFile, []byte("12345\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(keyFile, pemKey, 0o600); err != nil {
				t.Fatal(err)
			}
			roots := x509.NewCertPool()
			roots.AddCert(srv.Certificate())
			g, err := Connect(t.Context(), Options{
				Repository:     "Smana/demo",
				AppIDFile:      idFile,
				PrivateKeyFile: keyFile,
				APIURL:         srv.URL + "/",
				UserAgent:      "agent-factory/test",
				HTTP:           httpx.New(5*time.Second, roots),
				Now:            clk.now,
			})
			if err != nil {
				t.Fatal(err)
			}

			err = g.CreateBranch(t.Context(), "maku/codify-docs-L-1", "main")
			if tc.wantBranchExist {
				if !errors.Is(err, ErrBranchExists) {
					t.Fatalf("CreateBranch() = %v, want ErrBranchExists", err)
				}
				return
			}
			if err == nil {
				t.Fatal("CreateBranch() = nil, want 422 error")
			}
			if errors.Is(err, ErrBranchExists) {
				t.Fatalf("CreateBranch() masked ruleset 422 as ErrBranchExists: %v", err)
			}
			var ge *github.ErrorResponse
			if !errors.As(err, &ge) || ge.Response == nil || ge.Response.StatusCode != http.StatusUnprocessableEntity {
				t.Fatalf("CreateBranch() = %v, want wrapped 422 *github.ErrorResponse", err)
			}
			if !strings.Contains(ge.Message, "Repository rule violations found") {
				t.Fatalf("github error message = %q, want ruleset violation", ge.Message)
			}
		})
	}
}
