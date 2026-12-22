// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// moveRepo is a repository's history, oldest first: commit i+1 is the child of commit i, and
// files is the tree's policy files at each. The pull request of commit prOf carries prHead's tree.
type moveRepo struct {
	trees   []map[string]string
	prOf    int // the commit whose merged, approved pull request is served; 0 is none
	prFiles map[string]string
}

func moveSHA(i int) string { return fmt.Sprintf("%040d", i) }

func (m moveRepo) serve(w http.ResponseWriter, r *http.Request) {
	const api = "/repos/acme/payments-api"
	head := len(m.trees)
	out := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	parents := func(i int) []map[string]any {
		if i == 1 {
			return nil
		}
		return []map[string]any{{"sha": moveSHA(i - 1)}}
	}
	switch p := strings.TrimPrefix(r.URL.Path, api); {
	case p == "":
		out(map[string]any{"default_branch": "main"})
	case p == "/branches/main":
		out(map[string]any{"protected": true, "commit": map[string]any{"sha": moveSHA(head)}})
	case strings.HasPrefix(p, "/contents/"):
		path, ref := strings.TrimPrefix(p, "/contents/"), r.URL.Query().Get("ref")
		tree := m.prFiles
		if ref != moveSHA(900) {
			for i := range m.trees {
				if ref == moveSHA(i+1) {
					tree = m.trees[i]
				}
			}
		}
		text, ok := tree[path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		out(map[string]any{"type": "file", "path": path, "encoding": "base64", "sha": "b", "content": b64(text)})
	case p == "/commits": // GitHub's: the commits up to sha that change path, newest first, no rename followed
		path, from := r.URL.Query().Get("path"), head
		for i := range m.trees {
			if r.URL.Query().Get("sha") == moveSHA(i+1) {
				from = i + 1
			}
		}
		list := []map[string]any{}
		for i := from; i >= 1; i-- {
			var before string
			var had bool
			if i > 1 {
				before, had = m.trees[i-2][path]
			}
			now, has := m.trees[i-1][path]
			if has != had || now != before {
				list = append(list, map[string]any{"sha": moveSHA(i), "parents": parents(i)})
			}
		}
		out(list)
	case p == "/commits/HEAD":
		_, _ = w.Write([]byte(moveSHA(head)))
	case strings.HasSuffix(p, "/pulls"):
		if m.prOf == 0 || p != "/commits/"+moveSHA(m.prOf)+"/pulls" {
			out([]any{})
			return
		}
		out([]map[string]any{{"number": 42, "state": "closed", "merged_at": "2026-12-21T10:00:00Z", "merge_commit_sha": moveSHA(m.prOf),
			"user": map[string]any{"login": "alice", "type": "User"}, "base": map[string]any{"ref": "main"},
			"head": map[string]any{"sha": moveSHA(900)}}})
	case p == "/pulls/42/reviews":
		out([]map[string]any{{"state": "APPROVED", "commit_id": moveSHA(900), "submitted_at": "2026-12-21T09:55:00Z",
			"user": map[string]any{"login": "carol", "type": "User"}}})
	default:
		http.NotFound(w, r)
	}
}

// The rename must neither drop an approved capability nor approve one: a commit that only moves
// the file keeps the approval of the commit that introduced the IDs, and a move that changes them
// needs its own reviewed pull request.
func TestReviewedCapabilitiesAcrossTheMove(t *testing.T) {
	const was, is = ".github/agent-factory.yaml", ".github/maku.yaml"
	plain := "factory: production\n"
	opted := plain + "capabilities:\n  - payments-health-v1\n"
	more := plain + "capabilities:\n  - payments-health-v1\n  - payments-refund-v1\n"
	policy := opted + "mergePolicies:\n  - name: docs-links\n    mode: shadow\n"
	for name, c := range map[string]struct {
		repo  moveRepo
		merge string // the commit whose review counts; "" is refused
		ids   int
	}{
		"a pure move keeps the approval":     {moveRepo{trees: []map[string]string{{was: plain}, {was: opted}, {is: opted}}, prOf: 2, prFiles: map[string]string{was: opted}}, moveSHA(2), 1},
		"an edit, then a move, then an edit": {moveRepo{trees: []map[string]string{{was: plain}, {was: opted}, {was: policy}, {is: policy}, {is: opted}}, prOf: 2, prFiles: map[string]string{was: opted}}, moveSHA(2), 1},
		"a move that adds an ID, unreviewed": {moveRepo{trees: []map[string]string{{was: plain}, {was: opted}, {is: more}}, prOf: 2, prFiles: map[string]string{was: opted}}, "", 0},
		"a move that adds an ID, reviewed":   {moveRepo{trees: []map[string]string{{was: plain}, {was: opted}, {is: more}}, prOf: 3, prFiles: map[string]string{is: more}}, moveSHA(3), 2},
		"introduced under the new name":      {moveRepo{trees: []map[string]string{{is: plain}, {is: opted}}, prOf: 2, prFiles: map[string]string{is: opted}}, moveSHA(2), 1},
		"never approved, then moved":         {moveRepo{trees: []map[string]string{{was: plain}, {was: opted}, {is: opted}}}, "", 0},
		"both names at the head":             {moveRepo{trees: []map[string]string{{was: opted}, {was: opted, is: opted}}, prOf: 1, prFiles: map[string]string{was: opted}}, "", 0},
		"copied, then the old one removed":   {moveRepo{trees: []map[string]string{{was: opted}, {was: opted, is: opted}, {is: opted}}, prOf: 1, prFiles: map[string]string{was: opted}}, moveSHA(1), 1},
		"moved back to the old name":         {moveRepo{trees: []map[string]string{{is: plain}, {is: opted}, {was: opted}}, prOf: 2, prFiles: map[string]string{is: opted}}, moveSHA(2), 1},
	} {
		t.Run(name, func(t *testing.T) {
			proof, err := testCapGitHub(t, c.repo.serve).ReviewedCapabilities(t.Context(), []string{"alice", "carol"})
			if c.merge == "" {
				if !errors.Is(err, ErrCapabilityUnreviewed) {
					t.Fatalf("proof %+v err %v, want ErrCapabilityUnreviewed", proof, err)
				}
				return
			}
			if err != nil || proof.Merge != c.merge || len(proof.IDs) != c.ids {
				t.Fatalf("proof %+v err %v, want merge %s and %d ids", proof, err, c.merge, c.ids)
			}
		})
	}
}
