// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/skills"
)

func TestWriteFilesMakesOneCommitAndMovesNoRef(t *testing.T) {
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
		_, _ = io.WriteString(w, `{"sha":"5555555555555555555555555555555555555555"}`)
	})
	mux.HandleFunc("PATCH /repos/owner/repo/git/refs/", func(http.ResponseWriter, *http.Request) { refMoved = true })
	g := connectToMux(t, mux)
	files := []SkillFile{
		{Path: ".agents/skills/pdf/SKILL.md", Content: []byte("---\nname: pdf\ndescription: d\n---\n")},
		{Path: ".agents/skills/pdf/scripts/run.sh", Content: []byte("#!/bin/sh\necho hi\n"), Executable: true},
	}
	sha, err := g.WriteFiles(t.Context(), delBase, files, "skills: import pdf")
	if err != nil || sha != "5555555555555555555555555555555555555555" {
		t.Fatalf("sha %q err %v", sha, err)
	}
	entries, _ := tree["tree"].([]any)
	if tree["base_tree"] != "2222222222222222222222222222222222222222" || len(entries) != 2 {
		t.Fatalf("tree %v", tree)
	}
	modes := map[string]any{}
	for _, e := range entries {
		m := e.(map[string]any)
		modes[m["path"].(string)] = m["mode"]
		if m["content"] == nil || m["type"] != "blob" {
			t.Fatalf("entry %v lacks content or blob type", m)
		}
	}
	if modes[".agents/skills/pdf/SKILL.md"] != "100644" || modes[".agents/skills/pdf/scripts/run.sh"] != "100755" {
		t.Fatalf("modes = %v", modes)
	}
	if refMoved {
		t.Fatal("WriteFiles moved a ref")
	}
	if _, err := g.WriteFiles(t.Context(), "main", files, "m"); err == nil {
		t.Fatal("a base that is not a 40-hex commit was accepted")
	}
}

func TestWriteFilesRefusesUnsafeInputs(t *testing.T) {
	many := make([]SkillFile, skills.MaxFiles+1)
	for i := range many {
		many[i] = SkillFile{Path: fmt.Sprintf(".agents/skills/pdf/f%d.md", i), Content: []byte("ok")}
	}
	for name, files := range map[string][]SkillFile{
		"empty":          nil,
		"outside skills": {{Path: "README.md", Content: []byte("x")}},
		"traversal":      {{Path: ".agents/skills/pdf/../../evil", Content: []byte("x")}},
		"two skills":     {{Path: ".agents/skills/a/SKILL.md", Content: []byte("x")}, {Path: ".agents/skills/b/SKILL.md", Content: []byte("x")}},
		"duplicate path": {{Path: ".agents/skills/a/SKILL.md", Content: []byte("x")}, {Path: ".agents/skills/a/SKILL.md", Content: []byte("y")}},
		"refused ext":    {{Path: ".agents/skills/a/bad.zip", Content: []byte("x")}},
		"invisible char": {{Path: ".agents/skills/a/SKILL.md", Content: []byte("ok\u202e")}},
		"over file cap":  many,
	} {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/", func(_ http.ResponseWriter, r *http.Request) { t.Errorf("request %s %s", r.Method, r.URL) })
			g := connectToMux(t, mux)
			if _, err := g.WriteFiles(t.Context(), delBase, files, "m"); err == nil {
				t.Fatal("WriteFiles accepted it")
			}
		})
	}
}
