// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const delBase = "1111111111111111111111111111111111111111"

func TestDeleteFilesMakesOneCommitAndMovesNoRef(t *testing.T) {
	mux := http.NewServeMux()
	var tree map[string]any
	var refMoved bool
	mux.HandleFunc("GET /repos/owner/repo/git/commits/"+delBase, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"sha":"`+delBase+`","tree":{"sha":"2222222222222222222222222222222222222222"}}`)
	})
	mux.HandleFunc("POST /repos/owner/repo/git/trees", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&tree)
		_, _ = io.WriteString(w, `{"sha":"3333333333333333333333333333333333333333"}`)
	})
	mux.HandleFunc("POST /repos/owner/repo/git/commits", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), delBase) || !strings.Contains(string(b), "3333333333333333333333333333333333333333") {
			t.Errorf("commit body %s", b)
		}
		_, _ = io.WriteString(w, `{"sha":"4444444444444444444444444444444444444444"}`)
	})
	mux.HandleFunc("PATCH /repos/owner/repo/git/refs/", func(http.ResponseWriter, *http.Request) { refMoved = true })
	g := connectToMux(t, mux)
	sha, err := g.DeleteFiles(t.Context(), delBase, []string{".agents/skills/idle/SKILL.md", ".agents/skills/idle/run.sh"}, "Remove the skill idle")
	if err != nil || sha != "4444444444444444444444444444444444444444" {
		t.Fatalf("sha %q err %v", sha, err)
	}
	entries, _ := tree["tree"].([]any)
	if tree["base_tree"] != "2222222222222222222222222222222222222222" || len(entries) != 2 {
		t.Fatalf("tree %v", tree)
	}
	for _, e := range entries {
		m := e.(map[string]any)
		if v, ok := m["sha"]; !ok || v != nil {
			t.Fatalf("entry %v is not a deletion (sha: null)", m)
		}
		if m["mode"] != "100644" || m["type"] != "blob" || m["path"] == nil {
			t.Fatalf("entry %v lacks path, mode or type", m)
		}
	}
	if refMoved {
		t.Fatal("DeleteFiles moved a ref")
	}
	if _, err := g.DeleteFiles(t.Context(), "main", []string{".agents/skills/idle/SKILL.md"}, "m"); err == nil {
		t.Fatal("a base that is not a 40-hex commit was used")
	}
}

// The skill name is untrusted: a path outside .agents/skills/<valid-name>/, a traversal, a mix of
// two skills, or more files than the cap is refused before any request.
func TestDeleteFilesRefusesPathsOutsideOneSkillDir(t *testing.T) {
	many := make([]string, maxSkillDeleteFiles+1)
	for i := range many {
		many[i] = fmt.Sprintf(".agents/skills/idle/f%d", i)
	}
	tests := []struct {
		name  string
		paths []string
	}{
		{"empty", nil},
		{"traversal", []string{".agents/skills/idle/../../../etc/passwd"}},
		{"traversal name", []string{".agents/skills/../SKILL.md"}},
		{"upper-case name", []string{".agents/skills/Idle/SKILL.md"}},
		{"outside", []string{"README.md"}},
		{"the skills root", []string{".agents/skills/SKILL.md"}},
		{"leading slash", []string{"/.agents/skills/idle/SKILL.md"}},
		{"unclean", []string{".agents/skills/idle//SKILL.md"}},
		{"two skills", []string{".agents/skills/idle/a", ".agents/skills/other/b"}},
		{"over the cap", many},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/", func(_ http.ResponseWriter, r *http.Request) { t.Errorf("request %s %s", r.Method, r.URL) })
			g := connectToMux(t, mux)
			if _, err := g.DeleteFiles(t.Context(), delBase, tt.paths, "m"); err == nil {
				t.Fatal("DeleteFiles accepted it")
			}
		})
	}
}

func TestCreateBranchAt(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	mux.HandleFunc("POST /repos/owner/repo/git/refs", func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 2 {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"message":"Reference already exists"}`)
			return
		}
		_, _ = io.WriteString(w, `{"ref":"refs/heads/maku/skill-remove-idle"}`)
	})
	g := connectToMux(t, mux)
	if err := g.CreateBranchAt(t.Context(), "maku/skill-remove-idle", "4444444444444444444444444444444444444444"); err != nil {
		t.Fatal(err)
	}
	if err := g.CreateBranchAt(t.Context(), "maku/skill-remove-idle", "4444444444444444444444444444444444444444"); !errors.Is(err, ErrBranchExists) {
		t.Fatalf("err %v, want ErrBranchExists", err)
	}
}
