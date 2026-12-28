// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"crypto/sha1" //nolint:gosec // Git blob/commit object IDs are 40-hex SHA-1 hashes.
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type repoFile struct {
	Content []byte
	SHA     string
}

// PullRequest is the stub's pull request snapshot.
type PullRequest struct {
	ID             int64
	NodeID         string
	Number         int
	Title          string
	Body           string
	State          string // OPEN, CLOSED, MERGED
	Draft          bool
	Author         string
	BaseRef        string
	HeadRef        string
	HeadSHA        string
	MergeCommitSHA string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	MergedAt       *time.Time
	ClosedAt       *time.Time
	ChangedFiles   []string
}

// RepoStore is the concurrency-safe in-memory Git branches, contents, and pull requests for the stub.
type RepoStore struct {
	mu       sync.RWMutex
	branches map[string]string
	files    map[string]map[string]repoFile
	pulls    map[int]*PullRequest
	nextPR   int
	ticks    int64
}

// NewRepoStore initializes a store with main pointing at fullCommit.
func NewRepoStore() *RepoStore {
	return &RepoStore{
		branches: map[string]string{"refs/heads/main": fullCommit},
		files:    map[string]map[string]repoFile{"refs/heads/main": {}},
		pulls:    map[int]*PullRequest{},
		nextPR:   1,
	}
}

func (s *RepoStore) nowLocked() time.Time {
	s.ticks++
	return time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC).Add(time.Duration(s.ticks) * time.Second)
}

func gitBlobSHA(content []byte) string {
	h := sha1.New() //nolint:gosec // Git blob SHA-1 format for stub optimistic locking.
	_, _ = fmt.Fprintf(h, "blob %d\x00", len(content))
	_, _ = h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}

func gitCommitSHA(seed string) string {
	sum := sha1.Sum([]byte(seed)) //nolint:gosec // 40-hex commit SHA for stub GitHub API responses.
	return hex.EncodeToString(sum[:])
}

func fullBranchRef(branch string) string {
	if strings.HasPrefix(branch, "refs/") {
		return branch
	}
	return "refs/heads/" + branch
}

func clonePullRequest(pr *PullRequest) PullRequest {
	cp := *pr
	cp.ChangedFiles = slices.Clone(pr.ChangedFiles)
	if pr.MergedAt != nil {
		t := *pr.MergedAt
		cp.MergedAt = &t
	}
	if pr.ClosedAt != nil {
		t := *pr.ClosedAt
		cp.ClosedAt = &t
	}
	return cp
}

// Branch returns the commit SHA for branch (without refs/heads/).
func (s *RepoStore) Branch(branch string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sha, ok := s.branches[fullBranchRef(branch)]
	return sha, ok
}

// CreateRef creates ref pointing at sha, cloning files from any branch currently at sha.
func (s *RepoStore) CreateRef(ref, sha string) (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !strings.HasPrefix(ref, "refs/heads/") || sha == "" {
		return false, "invalid ref or sha"
	}
	if _, exists := s.branches[ref]; exists {
		return false, "Reference already exists"
	}
	s.branches[ref] = sha
	cloned := map[string]repoFile{}
	for bRef, bSHA := range s.branches {
		if bRef != ref && bSHA == sha {
			for p, f := range s.files[bRef] {
				cloned[p] = repoFile{Content: slices.Clone(f.Content), SHA: f.SHA}
			}
			break
		}
	}
	s.files[ref] = cloned
	return true, ""
}

// File reads path on ref (branch name or refs/heads/...).
func (s *RepoStore) File(path, ref string) (repoFile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if ref == "" {
		ref = "main"
	}
	byPath, ok := s.files[fullBranchRef(ref)]
	if !ok {
		return repoFile{}, false
	}
	f, ok := byPath[path]
	if !ok {
		return repoFile{}, false
	}
	return repoFile{Content: slices.Clone(f.Content), SHA: f.SHA}, true
}

// PutFile creates or updates path on branch, enforcing optimistic blob SHA when supplied.
func (s *RepoStore) PutFile(path, branch string, content []byte, expectedSHA string) (repoFile, string, bool, int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if branch == "" {
		branch = "main"
	}
	ref := fullBranchRef(branch)
	if _, ok := s.branches[ref]; !ok {
		return repoFile{}, "", false, http.StatusNotFound, "Branch not found"
	}
	byPath := s.files[ref]
	if byPath == nil {
		byPath = map[string]repoFile{}
		s.files[ref] = byPath
	}
	cur, existed := byPath[path]
	if expectedSHA != "" {
		if !existed || cur.SHA != expectedSHA {
			return repoFile{}, "", false, http.StatusConflict, "blob sha mismatch"
		}
	} else if existed {
		return repoFile{}, "", false, http.StatusUnprocessableEntity, `Invalid request. "sha" wasn't supplied.`
	}
	blobSHA := gitBlobSHA(content)
	f := repoFile{Content: slices.Clone(content), SHA: blobSHA}
	byPath[path] = f
	s.ticks++
	commitSHA := gitCommitSHA(fmt.Sprintf("%s:%s:%s:%d", ref, path, blobSHA, s.ticks))
	s.branches[ref] = commitSHA
	return repoFile{Content: slices.Clone(content), SHA: blobSHA}, commitSHA, !existed, http.StatusOK, ""
}

// ListPullRequests lists PRs matching state, head (owner:branch or branch), and base, newest first.
func (s *RepoStore) ListPullRequests(state, head, base string) []PullRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if state == "" {
		state = "open"
	}
	headBranch := head
	if owner, br, ok := strings.Cut(head, ":"); ok {
		if owner != "owner" {
			return nil
		}
		headBranch = br
	}
	var out []PullRequest
	for n := s.nextPR - 1; n >= 1; n-- {
		pr := s.pulls[n]
		if pr == nil {
			continue
		}
		switch state {
		case "open":
			if pr.State != "OPEN" {
				continue
			}
		case "closed":
			if pr.State == "OPEN" {
				continue
			}
		case "all":
		default:
			continue
		}
		if headBranch != "" && pr.HeadRef != headBranch {
			continue
		}
		if base != "" && pr.BaseRef != base {
			continue
		}
		out = append(out, clonePullRequest(pr))
	}
	return out
}

// CreatePullRequest opens a pull request from head into base.
func (s *RepoStore) CreatePullRequest(base, head, title, body, author string, draft bool) (PullRequest, int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(title) == "" || strings.TrimSpace(base) == "" || strings.TrimSpace(head) == "" {
		return PullRequest{}, http.StatusBadRequest, "title, base, and head are required"
	}
	baseSHA, ok := s.branches[fullBranchRef(base)]
	if !ok {
		return PullRequest{}, http.StatusUnprocessableEntity, "base branch does not exist"
	}
	_ = baseSHA
	headSHA, ok := s.branches[fullBranchRef(head)]
	if !ok {
		return PullRequest{}, http.StatusUnprocessableEntity, "head branch does not exist"
	}
	for _, existing := range s.pulls {
		if existing.State == "OPEN" && existing.HeadRef == head && existing.BaseRef == base {
			return PullRequest{}, http.StatusUnprocessableEntity, "A pull request already exists for owner:" + head
		}
	}
	if author == "" {
		author = factoryLogin
	}
	changed := s.diffPathsLocked(base, head)
	now := s.nowLocked()
	number := s.nextPR
	s.nextPR++
	pr := &PullRequest{
		ID:           int64(10000 + number),
		NodeID:       fmt.Sprintf("PR_stub_%d", number),
		Number:       number,
		Title:        title,
		Body:         body,
		State:        "OPEN",
		Draft:        draft,
		Author:       author,
		BaseRef:      base,
		HeadRef:      head,
		HeadSHA:      headSHA,
		CreatedAt:    now,
		UpdatedAt:    now,
		ChangedFiles: changed,
	}
	s.pulls[number] = pr
	return clonePullRequest(pr), http.StatusCreated, ""
}

func (s *RepoStore) diffPathsLocked(base, head string) []string {
	baseFiles := s.files[fullBranchRef(base)]
	headFiles := s.files[fullBranchRef(head)]
	seen := map[string]bool{}
	var changed []string
	for p, hf := range headFiles {
		seen[p] = true
		if bf, ok := baseFiles[p]; !ok || bf.SHA != hf.SHA {
			changed = append(changed, p)
		}
	}
	for p := range baseFiles {
		if !seen[p] {
			changed = append(changed, p)
		}
	}
	slices.Sort(changed)
	return changed
}

// PullRequest returns a copy of PR number.
func (s *RepoStore) PullRequest(number int) (PullRequest, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	pr, ok := s.pulls[number]
	if !ok {
		return PullRequest{}, false
	}
	return clonePullRequest(pr), true
}

// MergePullRequest marks PR number MERGED and applies its changed files onto its base branch.
func (s *RepoStore) MergePullRequest(number int) (PullRequest, int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pr, ok := s.pulls[number]
	if !ok {
		return PullRequest{}, http.StatusNotFound, "Not Found"
	}
	if pr.State == "CLOSED" {
		return PullRequest{}, http.StatusMethodNotAllowed, "Pull Request is not mergeable"
	}
	if pr.State == "MERGED" {
		return clonePullRequest(pr), http.StatusOK, ""
	}
	now := s.nowLocked()
	mergeSHA := gitCommitSHA(fmt.Sprintf("merge:%d:%s:%d", pr.Number, pr.HeadSHA, s.ticks))
	pr.State = "MERGED"
	pr.MergedAt = &now
	pr.UpdatedAt = now
	pr.MergeCommitSHA = mergeSHA

	baseRef := fullBranchRef(pr.BaseRef)
	headRef := fullBranchRef(pr.HeadRef)
	if s.files[baseRef] == nil {
		s.files[baseRef] = map[string]repoFile{}
	}
	for _, p := range pr.ChangedFiles {
		if f, ok := s.files[headRef][p]; ok {
			s.files[baseRef][p] = repoFile{Content: slices.Clone(f.Content), SHA: f.SHA}
		} else {
			delete(s.files[baseRef], p)
		}
	}
	s.branches[baseRef] = mergeSHA
	return clonePullRequest(pr), http.StatusOK, ""
}

// ClosePullRequest marks an open PR CLOSED without merging.
func (s *RepoStore) ClosePullRequest(number int) (PullRequest, int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pr, ok := s.pulls[number]
	if !ok {
		return PullRequest{}, http.StatusNotFound, "Not Found"
	}
	if pr.State == "MERGED" {
		return PullRequest{}, http.StatusUnprocessableEntity, "Pull Request is already merged"
	}
	if pr.State == "OPEN" {
		now := s.nowLocked()
		pr.State = "CLOSED"
		pr.ClosedAt = &now
		pr.UpdatedAt = now
	}
	return clonePullRequest(pr), http.StatusOK, ""
}

func (s *Stub) registerRepoRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /repos/owner/repo/branches/{branch...}", s.getBranch)
	mux.HandleFunc("GET /repos/owner/repo/git/ref/{ref...}", s.getGitRef)
	mux.HandleFunc("POST /repos/owner/repo/git/refs", s.createGitRef)
	mux.HandleFunc("GET /repos/owner/repo/contents/{path...}", s.getContent)
	mux.HandleFunc("PUT /repos/owner/repo/contents/{path...}", s.putContent)
	mux.HandleFunc("POST /repos/owner/repo/pulls", s.createPullRequest)
	mux.HandleFunc("GET /repos/owner/repo/pulls/{number}", s.getPullRequest)
	mux.HandleFunc("PATCH /repos/owner/repo/pulls/{number}", s.patchPullRequest)
	mux.HandleFunc("GET /repos/owner/repo/pulls/{number}/files", s.listPullRequestFiles)
	mux.HandleFunc("PUT /repos/owner/repo/pulls/{number}/merge", s.mergePullRequest)
	mux.HandleFunc("POST /_stub/pulls/{number}/merge", s.mergePullRequest)
	mux.HandleFunc("POST /_stub/pulls/{number}/close", s.closePullRequest)
	mux.HandleFunc("GET /_stub/pulls", s.stubListPullRequests)
}

func writeGitHubError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"message": msg})
}

func gitHubPR(pr PullRequest) map[string]any {
	restState := "open"
	if pr.State == "CLOSED" || pr.State == "MERGED" {
		restState = "closed"
	}
	return map[string]any{
		"id":         pr.ID,
		"node_id":    pr.NodeID,
		"number":     pr.Number,
		"title":      pr.Title,
		"body":       pr.Body,
		"state":      restState,
		"merged":     pr.State == "MERGED",
		"draft":      pr.Draft,
		"html_url":   fmt.Sprintf("https://github.com/owner/repo/pull/%d", pr.Number),
		"user":       map[string]any{"login": pr.Author},
		"base":       map[string]any{"ref": pr.BaseRef, "repo": map[string]any{"full_name": "owner/repo"}},
		"head":       map[string]any{"ref": pr.HeadRef, "sha": pr.HeadSHA, "repo": map[string]any{"full_name": "owner/repo"}},
		"created_at": pr.CreatedAt,
		"updated_at": pr.UpdatedAt,
		"merged_at":  pr.MergedAt,
		"closed_at":  pr.ClosedAt,
	}
}

func (s *Stub) getBranch(w http.ResponseWriter, r *http.Request) {
	branch := strings.TrimPrefix(r.PathValue("branch"), "/")
	sha, ok := s.repo.Branch(branch)
	if !ok {
		writeGitHubError(w, http.StatusNotFound, "Branch not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":   branch,
		"commit": map[string]any{"sha": sha},
	})
}

func (s *Stub) getGitRef(w http.ResponseWriter, r *http.Request) {
	ref := "refs/" + strings.TrimPrefix(r.PathValue("ref"), "/")
	s.repo.mu.RLock()
	sha, ok := s.repo.branches[ref]
	s.repo.mu.RUnlock()
	if !ok {
		writeGitHubError(w, http.StatusNotFound, "Not Found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ref":    ref,
		"object": map[string]any{"type": "commit", "sha": sha},
	})
}

func (s *Stub) createGitRef(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	ok, msg := s.repo.CreateRef(body.Ref, body.SHA)
	if !ok {
		writeGitHubError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ref":    body.Ref,
		"object": map[string]any{"type": "commit", "sha": body.SHA},
	})
}

func (s *Stub) getContent(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.PathValue("path"), "/")
	ref := cmp.Or(r.URL.Query().Get("ref"), "main")
	f, ok := s.repo.File(p, ref)
	if !ok {
		writeGitHubError(w, http.StatusNotFound, "Not Found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"type":     "file",
		"name":     pathpkg.Base(p),
		"path":     p,
		"sha":      f.SHA,
		"size":     len(f.Content),
		"encoding": "base64",
		"content":  base64.StdEncoding.EncodeToString(f.Content),
	})
}

func (s *Stub) putContent(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.PathValue("path"), "/")
	var body struct {
		Message string  `json:"message"`
		Content string  `json:"content"`
		SHA     *string `json:"sha"`
		Branch  string  `json:"branch"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.SHA != nil && *body.SHA == "" {
		writeGitHubError(w, http.StatusUnprocessableEntity, `Invalid request: empty "sha" supplied`)
		return
	}
	sha := ""
	if body.SHA != nil {
		sha = *body.SHA
	}
	decoded, err := base64.StdEncoding.DecodeString(body.Content)
	if err != nil {
		writeGitHubError(w, http.StatusBadRequest, "invalid base64 content")
		return
	}
	f, commitSHA, created, status, msg := s.repo.PutFile(p, body.Branch, decoded, sha)
	if msg != "" {
		writeGitHubError(w, status, msg)
		return
	}
	replyStatus := http.StatusOK
	if created {
		replyStatus = http.StatusCreated
	}
	writeJSON(w, replyStatus, map[string]any{
		"content": map[string]any{
			"name": pathpkg.Base(p),
			"path": p,
			"sha":  f.SHA,
		},
		"commit": map[string]any{
			"sha":     commitSHA,
			"message": body.Message,
		},
	})
}

func (s *Stub) createPullRequest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
		Body  string `json:"body"`
		Head  string `json:"head"`
		Base  string `json:"base"`
		Draft bool   `json:"draft"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	pr, status, msg := s.repo.CreatePullRequest(body.Base, body.Head, body.Title, body.Body, "", body.Draft)
	if msg != "" {
		if status == http.StatusUnprocessableEntity && strings.HasPrefix(msg, "A pull request already exists") {
			writeJSON(w, status, map[string]any{
				"message": "Validation Failed",
				"errors":  []map[string]any{{"resource": "PullRequest", "code": "custom", "message": msg}},
			})
			return
		}
		writeGitHubError(w, status, msg)
		return
	}
	writeJSON(w, status, gitHubPR(pr))
}

func (s *Stub) getPullRequest(w http.ResponseWriter, r *http.Request) {
	number, ok := issueNumber(w, r)
	if !ok {
		return
	}
	pr, ok := s.repo.PullRequest(number)
	if !ok {
		writeGitHubError(w, http.StatusNotFound, "Not Found")
		return
	}
	writeJSON(w, http.StatusOK, gitHubPR(pr))
}

func (s *Stub) patchPullRequest(w http.ResponseWriter, r *http.Request) {
	number, ok := issueNumber(w, r)
	if !ok {
		return
	}
	var body struct {
		State string `json:"state"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if strings.EqualFold(body.State, "closed") {
		pr, status, msg := s.repo.ClosePullRequest(number)
		if msg != "" {
			writeGitHubError(w, status, msg)
			return
		}
		writeJSON(w, http.StatusOK, gitHubPR(pr))
		return
	}
	writeGitHubError(w, http.StatusBadRequest, "unsupported pull request patch")
}

func (s *Stub) listPullRequestFiles(w http.ResponseWriter, r *http.Request) {
	number, ok := issueNumber(w, r)
	if !ok {
		return
	}
	pr, ok := s.repo.PullRequest(number)
	if !ok {
		writeGitHubError(w, http.StatusNotFound, "Not Found")
		return
	}
	out := make([]map[string]any, 0, len(pr.ChangedFiles))
	for _, f := range pr.ChangedFiles {
		out = append(out, map[string]any{"filename": f, "status": "modified"})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Stub) mergePullRequest(w http.ResponseWriter, r *http.Request) {
	number, ok := issueNumber(w, r)
	if !ok {
		return
	}
	pr, status, msg := s.repo.MergePullRequest(number)
	if msg != "" {
		writeGitHubError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sha":     pr.MergeCommitSHA,
		"merged":  true,
		"message": "Pull Request successfully merged",
	})
}

func (s *Stub) closePullRequest(w http.ResponseWriter, r *http.Request) {
	number, ok := issueNumber(w, r)
	if !ok {
		return
	}
	pr, status, msg := s.repo.ClosePullRequest(number)
	if msg != "" {
		writeGitHubError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, gitHubPR(pr))
}

func (s *Stub) stubListPullRequests(w http.ResponseWriter, _ *http.Request) {
	prs := s.repo.ListPullRequests("all", "", "")
	out := make([]map[string]any, 0, len(prs))
	for _, pr := range prs {
		out = append(out, gitHubPR(pr))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Stub) listPullRequests(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	for key := range query {
		if key != "state" && key != "head" && key != "base" && key != "per_page" && key != "page" {
			http.Error(w, "unsupported pull request query", http.StatusBadRequest)
			return
		}
	}
	state := cmp.Or(query.Get("state"), "open")
	if state != "open" && state != "closed" && state != "all" {
		http.Error(w, "unsupported pull request query", http.StatusBadRequest)
		return
	}
	if pp := query.Get("per_page"); pp != "" {
		v, err := strconv.Atoi(pp)
		if err != nil || v < 1 || v > 100 {
			http.Error(w, "unsupported pull request query", http.StatusBadRequest)
			return
		}
	}
	prs := s.repo.ListPullRequests(state, query.Get("head"), query.Get("base"))
	out := make([]map[string]any, 0, len(prs))
	for _, pr := range prs {
		out = append(out, gitHubPR(pr))
	}
	writeJSON(w, http.StatusOK, out)
}

const pullRequestSelection = "repository(owner:$owner,name:$name){pullRequest(number:$number){" +
	"id,number,url,title,body,lastEditedAt,state,isDraft,additions,deletions,changedFiles,baseRefName,headRefName,headRefOid,isCrossRepository," +
	"author{__typename,login},mergedBy{__typename,login},mergedAt,closedAt,mergeCommit{oid}," +
	"autoMergeRequest{enabledAt}," +
	"labels(first:30){pageInfo{hasNextPage},nodes{name}}," +
	"reviews(last:20){pageInfo{hasPreviousPage},nodes{databaseId,state,body,submittedAt,author{__typename,login},authorAssociation,commit{oid},comments(first:30){nodes{path,line,body}}}}," +
	"comments(last:30){nodes{databaseId,body,createdAt,lastEditedAt,author{__typename,login}}}," +
	"commits(last:1){nodes{commit{message,committedDate}}}}}}"

func (s *Stub) graphQLPullRequest(w http.ResponseWriter, owner, name string, number int) {
	if owner != "owner" || name != "repo" || number < 1 {
		http.Error(w, "unsupported GraphQL repository or pull request", http.StatusBadRequest)
		return
	}
	pr, ok := s.repo.PullRequest(number)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"errors": []map[string]any{{"message": fmt.Sprintf("Could not resolve to a PullRequest with the number of %d.", number)}},
		})
		return
	}
	typename, login := "User", pr.Author
	if strings.HasSuffix(login, "[bot]") {
		typename, login = "Bot", strings.TrimSuffix(login, "[bot]")
	}
	var mergedBy any
	var mergeCommit any
	if pr.State == "MERGED" {
		mergedBy = map[string]any{"__typename": "User", "login": "dev"}
		if pr.MergeCommitSHA != "" {
			mergeCommit = map[string]any{"oid": pr.MergeCommitSHA}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"repository": map[string]any{"pullRequest": map[string]any{
		"id":                pr.NodeID,
		"number":            pr.Number,
		"url":               fmt.Sprintf("https://github.com/owner/repo/pull/%d", pr.Number),
		"title":             pr.Title,
		"body":              pr.Body,
		"lastEditedAt":      nil,
		"state":             pr.State,
		"isDraft":           pr.Draft,
		"additions":         0,
		"deletions":         0,
		"changedFiles":      0,
		"baseRefName":       pr.BaseRef,
		"headRefName":       pr.HeadRef,
		"headRefOid":        pr.HeadSHA,
		"isCrossRepository": false,
		"author":            map[string]any{"__typename": typename, "login": login},
		"mergedBy":          mergedBy,
		"mergedAt":          pr.MergedAt,
		"closedAt":          pr.ClosedAt,
		"mergeCommit":       mergeCommit,
		"autoMergeRequest":  nil,
		"labels":            map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{}},
		"reviews":           map[string]any{"pageInfo": map[string]any{"hasPreviousPage": false}, "nodes": []any{}},
		"comments":          map[string]any{"nodes": []any{}},
		"commits":           map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{"message": pr.Title, "committedDate": pr.CreatedAt}}}},
	}}}})
}
