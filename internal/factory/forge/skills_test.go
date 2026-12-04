// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Run skills: the skills directory's tree at one commit, its subtrees and its blobs.
func TestSkillsTreeReads(t *testing.T) {
	commit := strings.Repeat("c", 40)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/contents/.agents", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ref") != commit {
			http.Error(w, "ref", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `[{"name":"skills","path":".agents/skills","type":"dir","sha":"`+strings.Repeat("d", 40)+`"},{"name":"plugins","path":".agents/plugins","type":"dir","sha":"`+strings.Repeat("e", 40)+`"}]`)
	})
	mux.HandleFunc("GET /repos/owner/repo/git/trees/{sha}", func(w http.ResponseWriter, r *http.Request) {
		recursive := r.URL.Query().Get("recursive") != ""
		_, _ = io.WriteString(w, `{"sha":"`+r.PathValue("sha")+`","truncated":`+map[bool]string{true: "true", false: "false"}[recursive]+`,"tree":[`+
			`{"path":"db-migration","mode":"040000","type":"tree","sha":"`+strings.Repeat("1", 40)+`"},`+
			`{"path":"README.md","mode":"100644","type":"blob","size":12,"sha":"`+strings.Repeat("2", 40)+`"}]}`)
	})
	mux.HandleFunc("GET /repos/owner/repo/git/blobs/{sha}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/vnd.github.v3.raw" {
			http.Error(w, "accept", http.StatusBadRequest)
			return
		}
		if r.PathValue("sha") == strings.Repeat("9", 40) {
			_, _ = w.Write(make([]byte, maxBlobBytes+1))
			return
		}
		_, _ = io.WriteString(w, "raw bytes")
	})
	g := connectToMux(t, mux)

	sha, found, err := g.SubtreeSHA(t.Context(), commit, ".agents/skills")
	if err != nil || !found || sha != strings.Repeat("d", 40) {
		t.Fatalf("SubtreeSHA = %q %v %v", sha, found, err)
	}
	if _, found, err := g.SubtreeSHA(t.Context(), commit, ".agents/missing"); err != nil || found {
		t.Fatalf("absent: %v %v", found, err)
	}
	if _, _, err := g.SubtreeSHA(t.Context(), "main", ".agents/skills"); err == nil {
		t.Fatal("a branch name read as a commit")
	}
	entries, truncated, err := g.Tree(t.Context(), sha, false)
	if err != nil || truncated || len(entries) != 2 ||
		entries[0] != (TreeEntry{Path: "db-migration", Mode: "040000", Type: "tree", SHA: strings.Repeat("1", 40)}) ||
		entries[1] != (TreeEntry{Path: "README.md", Mode: "100644", Type: "blob", SHA: strings.Repeat("2", 40), Size: 12}) {
		t.Fatalf("Tree = %+v %v %v", entries, truncated, err)
	}
	if _, truncated, _ := g.Tree(t.Context(), sha, true); !truncated {
		t.Fatal("a truncated recursive tree read as whole")
	}
	b, err := g.Blob(t.Context(), strings.Repeat("2", 40))
	if err != nil || string(b) != "raw bytes" {
		t.Fatalf("Blob = %q %v", b, err)
	}
	if b, err := g.Blob(t.Context(), strings.Repeat("9", 40)); err == nil || b != nil || !errors.Is(err, errBlobTooLarge) {
		t.Fatalf("an oversized blob: %d bytes, %v", len(b), err)
	}
}
