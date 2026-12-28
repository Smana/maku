// SPDX-License-Identifier: Apache-2.0

package main

import (
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/rulebook"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/redact"
)

func TestRepoBranchesContentsAndPullRequests(t *testing.T) {
	_, ts := newStubServer(t)

	// Fence file still routes to fenceFile rather than generic contents handler.
	status, raw := request(t, ts, http.MethodGet, "/repos/owner/repo/contents/.github/agent-factory.yaml", nil)
	if status != http.StatusOK {
		t.Fatalf("fence file status = %d, body = %s", status, raw)
	}

	// Missing steering note on main -> 404.
	status, _ = request(t, ts, http.MethodGet, "/repos/owner/repo/contents/.github/agent-factory/steering/docs.md?ref=main", nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing content status = %d, want 404", status)
	}

	// Main branch + git ref lookup.
	status, raw = request(t, ts, http.MethodGet, "/repos/owner/repo/branches/main", nil)
	if status != http.StatusOK {
		t.Fatalf("get main branch status = %d, body = %s", status, raw)
	}
	br := decodeResponse[struct {
		Name   string `json:"name"`
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}](t, raw)
	if br.Name != "main" || br.Commit.SHA != fullCommit {
		t.Fatalf("branch = %+v, want main/%s", br, fullCommit)
	}
	status, raw = request(t, ts, http.MethodGet, "/repos/owner/repo/git/ref/heads/main", nil)
	if status != http.StatusOK {
		t.Fatalf("get git ref status = %d, body = %s", status, raw)
	}

	// Create branch ref; duplicate returns 422.
	status, raw = request(t, ts, http.MethodPost, "/repos/owner/repo/git/refs",
		[]byte(fmt.Sprintf(`{"ref":"refs/heads/maku/codify-docs-L-1","sha":%q}`, fullCommit)))
	if status != http.StatusCreated {
		t.Fatalf("create ref status = %d, body = %s", status, raw)
	}
	status, _ = request(t, ts, http.MethodPost, "/repos/owner/repo/git/refs",
		[]byte(fmt.Sprintf(`{"ref":"refs/heads/maku/codify-docs-L-1","sha":%q}`, fullCommit)))
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate ref status = %d, want 422", status)
	}

	// Put steering file onto branch.
	note := "# Steering: docs\n\n## Verify\n- Run task docs (codified from L-1)\n"
	b64 := base64.StdEncoding.EncodeToString([]byte(note))
	status, raw = request(t, ts, http.MethodPut, "/repos/owner/repo/contents/.github/agent-factory/steering/docs.md",
		[]byte(fmt.Sprintf(`{"message":"steering(docs): codify lesson L-1","content":%q,"branch":"maku/codify-docs-L-1"}`, b64)))
	if status != http.StatusCreated {
		t.Fatalf("put content status = %d, body = %s", status, raw)
	}

	// Stale blob SHA fails with 409.
	status, _ = request(t, ts, http.MethodPut, "/repos/owner/repo/contents/.github/agent-factory/steering/docs.md",
		[]byte(fmt.Sprintf(`{"message":"update","content":%q,"sha":"deadbeef","branch":"maku/codify-docs-L-1"}`, b64)))
	if status != http.StatusConflict {
		t.Fatalf("stale sha put status = %d, want 409", status)
	}

	// Open PR, verify list, get, files, and duplicate refusal.
	status, raw = request(t, ts, http.MethodPost, "/repos/owner/repo/pulls",
		[]byte(`{"title":"steering(docs): codify lesson L-1","body":"Codify L-1","head":"maku/codify-docs-L-1","base":"main","draft":false}`))
	if status != http.StatusCreated {
		t.Fatalf("create PR status = %d, body = %s", status, raw)
	}
	pr := decodeResponse[struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		Merged bool   `json:"merged"`
	}](t, raw)
	if pr.Number != 1 || pr.State != "open" || pr.Merged {
		t.Fatalf("created PR = %+v", pr)
	}

	status, _ = request(t, ts, http.MethodPost, "/repos/owner/repo/pulls",
		[]byte(`{"title":"dup","body":"dup","head":"maku/codify-docs-L-1","base":"main"}`))
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate open PR status = %d, want 422", status)
	}

	status, raw = request(t, ts, http.MethodGet, "/repos/owner/repo/pulls?head=owner%3Amaku%2Fcodify-docs-L-1&base=main&state=all&per_page=10", nil)
	if status != http.StatusOK {
		t.Fatalf("list PRs status = %d, body = %s", status, raw)
	}
	listed := decodeResponse[[]struct {
		Number int `json:"number"`
	}](t, raw)
	if len(listed) != 1 || listed[0].Number != 1 {
		t.Fatalf("listed PRs = %+v", listed)
	}

	status, raw = request(t, ts, http.MethodGet, "/repos/owner/repo/pulls/1/files", nil)
	if status != http.StatusOK {
		t.Fatalf("PR files status = %d, body = %s", status, raw)
	}
	files := decodeResponse[[]struct {
		Filename string `json:"filename"`
	}](t, raw)
	if len(files) != 1 || files[0].Filename != ".github/agent-factory/steering/docs.md" {
		t.Fatalf("PR files = %+v", files)
	}

	// Merge via /_stub/pulls/{number}/merge and confirm GET /pulls/1 + main file.
	status, raw = request(t, ts, http.MethodPost, "/_stub/pulls/1/merge", nil)
	if status != http.StatusOK {
		t.Fatalf("stub merge status = %d, body = %s", status, raw)
	}
	status, raw = request(t, ts, http.MethodGet, "/repos/owner/repo/pulls/1", nil)
	if status != http.StatusOK {
		t.Fatalf("get PR after merge status = %d, body = %s", status, raw)
	}
	mergedPR := decodeResponse[struct {
		State  string `json:"state"`
		Merged bool   `json:"merged"`
	}](t, raw)
	if mergedPR.State != "closed" || !mergedPR.Merged {
		t.Fatalf("merged PR = %+v, want closed+merged", mergedPR)
	}
	status, _ = request(t, ts, http.MethodGet, "/repos/owner/repo/contents/.github/agent-factory/steering/docs.md?ref=main", nil)
	if status != http.StatusOK {
		t.Fatalf("steering note on main after merge status = %d, want 200", status)
	}

	// REST merge on a second PR and stub close on a third PR.
	_, _ = request(t, ts, http.MethodPost, "/repos/owner/repo/git/refs",
		[]byte(fmt.Sprintf(`{"ref":"refs/heads/maku/codify-docs-L-2","sha":%q}`, fullCommit)))
	status, _ = request(t, ts, http.MethodPost, "/repos/owner/repo/pulls",
		[]byte(`{"title":"PR 2","body":"body","head":"maku/codify-docs-L-2","base":"main"}`))
	if status != http.StatusCreated {
		t.Fatalf("create PR 2 status = %d", status)
	}
	status, raw = request(t, ts, http.MethodPut, "/repos/owner/repo/pulls/2/merge", nil)
	if status != http.StatusOK {
		t.Fatalf("REST merge PR 2 status = %d, body = %s", status, raw)
	}
	_, _ = request(t, ts, http.MethodPost, "/repos/owner/repo/git/refs",
		[]byte(fmt.Sprintf(`{"ref":"refs/heads/maku/codify-docs-L-3","sha":%q}`, fullCommit)))
	status, _ = request(t, ts, http.MethodPost, "/repos/owner/repo/pulls",
		[]byte(`{"title":"PR 3","body":"body","head":"maku/codify-docs-L-3","base":"main"}`))
	if status != http.StatusCreated {
		t.Fatalf("create PR 3 status = %d", status)
	}
	status, raw = request(t, ts, http.MethodPost, "/_stub/pulls/3/close", nil)
	if status != http.StatusOK {
		t.Fatalf("stub close PR 3 status = %d, body = %s", status, raw)
	}
	closedPR := decodeResponse[struct {
		State  string `json:"state"`
		Merged bool   `json:"merged"`
	}](t, raw)
	if closedPR.State != "closed" || closedPR.Merged {
		t.Fatalf("closed PR = %+v, want closed+!merged", closedPR)
	}
}

func TestForgeRulebookServiceAgainstStub(t *testing.T) {
	_, ts := newStubServer(t)
	roots := x509.NewCertPool()
	roots.AddCert(ts.Certificate())
	g, err := forge.ConnectTokens(t.Context(), forge.Options{
		Repository: "owner/repo",
		APIURL:     ts.URL + "/",
		UserAgent:  "agent-factory/test",
		HTTP:       httpx.New(5*time.Second, roots),
		Now:        time.Now,
	}, staticToken("t"))
	if err != nil {
		t.Fatal(err)
	}

	// The ownership file is read as the factory reads it: both names, at the head commit.
	if name, body, found, err := g.FenceFile(t.Context()); err != nil || !found || name != ".github/agent-factory.yaml" || string(body) != "factory: demo\n" {
		t.Fatalf("FenceFile = %q %q %v %v", name, body, found, err)
	}

	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	svc := &rulebook.Service{
		Git: func(repo string) (rulebook.Git, bool) {
			if repo == "owner/repo" {
				return g, true
			}
			return nil, false
		},
		Redact: red,
	}

	res, err := svc.Propose(t.Context(), "owner/repo", rulebook.Rule{Text: "Run `task docs` before handoff."})
	if err != nil {
		t.Fatalf("rulebook.Propose: %v", err)
	}
	if res.Status != rulebook.Proposed || res.Number != 1 || res.File != "AGENTS.md" {
		t.Fatalf("first Propose = %+v, want status=%q number=1 file=AGENTS.md", res, rulebook.Proposed)
	}

	// Second call with the same rule reports already_proposed without opening a duplicate PR.
	again, err := svc.Propose(t.Context(), "owner/repo", rulebook.Rule{Text: "Run `task docs` before handoff."})
	if err != nil {
		t.Fatalf("second rulebook.Propose: %v", err)
	}
	if again.Status != rulebook.AlreadyProposed || again.Number != 1 {
		t.Fatalf("second Propose = %+v, want status=%q number=1", again, rulebook.AlreadyProposed)
	}

	// GraphQL PullRequest reports OPEN before merge and MERGED after stub merge.
	pr, err := g.PullRequest(t.Context(), 1)
	if err != nil {
		t.Fatalf("PullRequest before merge: %v", err)
	}
	if pr.State != "OPEN" || pr.HeadRef != rulebook.Branch {
		t.Fatalf("PR before merge = %+v", pr)
	}

	status, raw := request(t, ts, http.MethodPost, "/_stub/pulls/1/merge", nil)
	if status != http.StatusOK {
		t.Fatalf("merge status = %d, body = %s", status, raw)
	}

	prAfter, err := g.PullRequest(t.Context(), 1)
	if err != nil {
		t.Fatalf("PullRequest after merge: %v", err)
	}
	if prAfter.State != "MERGED" {
		t.Fatalf("PR state after merge = %q, want MERGED", prAfter.State)
	}

	text, _, found, err := g.BranchFile(t.Context(), "AGENTS.md", "main")
	if err != nil || !found {
		t.Fatalf("BranchFile after merge: found=%v err=%v", found, err)
	}
	if text != "## Rules taught in Maku\n\n- Run `task docs` before handoff.\n" {
		t.Fatalf("main AGENTS.md = %q", text)
	}
}

func TestPutContentRejectsEmptySHA(t *testing.T) {
	_, ts := newStubServer(t)

	status, _ := request(t, ts, http.MethodPost, "/repos/owner/repo/git/refs",
		[]byte(fmt.Sprintf(`{"ref":"refs/heads/maku/empty-sha","sha":%q}`, fullCommit)))
	if status != http.StatusCreated {
		t.Fatalf("create ref status = %d, want 201", status)
	}

	b64 := base64.StdEncoding.EncodeToString([]byte("# Steering: docs\n"))
	status, raw := request(t, ts, http.MethodPut, "/repos/owner/repo/contents/.github/agent-factory/steering/docs.md",
		[]byte(fmt.Sprintf(`{"message":"create","content":%q,"sha":"","branch":"maku/empty-sha"}`, b64)))
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("empty sha status = %d, body = %s, want 422", status, raw)
	}
}
