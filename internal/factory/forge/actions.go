// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"unicode/utf8"

	"github.com/google/go-github/v92/github"

	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/httpx"
)

// ErrArtifact is an artifact that no retry will read: its job or run is gone, the run holds none
// of the name (or it expired) or lists more than are read, it is over maxArtifactBytes, it is not
// a zip, it holds no such file, or it is a proof's with more than that file. JobRun also answers it
// for a job no runner ran and for another repository's run.
var ErrArtifact = errors.New("forge: no readable artifact")

// ErrForkRun is the ErrArtifact of a job whose run is a fork's, which JobRun answers only when GitHub
// names both repositories and they differ. Anyone can start such a run on a commit of this
// repository, so its caller may leave it out: it proves nothing, and says nothing against the commit.
var ErrForkRun = fmt.Errorf("%w: the run is a fork's", ErrArtifact)

// ProofArtifact is the rendered proof's artifact, which holds its one file and nothing else: a
// second entry, even of the same name, leaves open which one is the report. A detector's artifact
// may hold more.
const ProofArtifact = "maku-proof"

// maxArtifactPages bounds the pages of 100 artifacts read of one run.
const maxArtifactPages = 10

// maxArtifactBytes bounds an artifact's zip and the file read out of it.
const maxArtifactBytes = 4 << 20

// WorkflowRuns are the newest completed runs of workflow, a file under .github/workflows, on
// main: one page of 20, newest first. The dead-links probe reads the newest two a schedule or a
// maintainer started. It needs actions: read, which the merger App holds (runbook 12).
func (g *GitHub) WorkflowRuns(ctx context.Context, workflow string) ([]WorkflowRun, error) {
	res, _, err := g.rest.Actions.ListWorkflowRunsByFileName(ctx, g.owner, g.name, workflow, &github.ListWorkflowRunsOptions{
		Branch: "main", Status: "completed", ExcludePullRequests: true, ListOptions: github.ListOptions{PerPage: 20}})
	g.mark(err)
	if err != nil {
		return nil, wrap("list workflow runs", err)
	}
	out := make([]WorkflowRun, 0, len(res.WorkflowRuns))
	for _, r := range res.WorkflowRuns {
		out = append(out, WorkflowRun{ID: r.GetID(), RunAttempt: r.GetRunAttempt(), Event: r.GetEvent(), Branch: r.GetHeadBranch(),
			Actor: r.GetTriggeringActor().GetLogin(), Conclusion: r.GetConclusion(), Created: r.GetCreatedAt().Time})
	}
	slices.SortStableFunc(out, func(a, b WorkflowRun) int { return cmp.Compare(b.Created.UnixNano(), a.Created.UnixNano()) })
	return out, nil
}

// JobRun implements the Merger's JobRun: the job names its run, and the run names its workflow
// file and the event that started it.
//
// A job no runner ran is refused: a check run created through the API with a workflow's token
// answers as a job too, of an unrelated run, with no step and no runner. So is a run whose head is
// another repository's (a fork's, or one GitHub no longer names): its workflow file is as that
// repository wrote it. A fork's is ErrForkRun, when a runner ran the job, or when none did
// because it was skipped, as an if: on forks does, or has not completed. A fork's job cancelled
// before a runner took it is refused as any other: that can hold an update until its next push, and
// never passes one.
func (g *GitHub) JobRun(ctx context.Context, jobID int64) (WorkflowRun, error) {
	job, resp, err := g.rest.Actions.GetWorkflowJobByID(ctx, g.owner, g.name, jobID)
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		return WorkflowRun{}, fmt.Errorf("%w: job %d is gone", ErrArtifact, jobID)
	}
	g.mark(err)
	if err != nil {
		return WorkflowRun{}, wrap("read an Actions job", err)
	}
	ran := len(job.Steps) > 0 && job.GetRunnerID() != 0
	status := job.GetStatus()
	idle := job.GetConclusion() == "skipped" || status != "" && status != "completed"
	if !ran && !idle {
		return WorkflowRun{}, fmt.Errorf("%w: no runner ran job %d", ErrArtifact, jobID)
	}
	r, resp, err := g.rest.Actions.GetWorkflowRunByID(ctx, g.owner, g.name, job.GetRunID())
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		return WorkflowRun{}, fmt.Errorf("%w: run %d is gone", ErrArtifact, job.GetRunID())
	}
	g.mark(err)
	if err != nil {
		return WorkflowRun{}, wrap("read a workflow run", err)
	}
	repo, head := r.GetRepository().GetID(), r.GetHeadRepository().GetID()
	if repo != 0 && head != 0 && head != repo {
		return WorkflowRun{}, fmt.Errorf("%w: run %d", ErrForkRun, job.GetRunID())
	}
	if !ran {
		return WorkflowRun{}, fmt.Errorf("%w: no runner ran job %d", ErrArtifact, jobID)
	}
	if repo == 0 || head == 0 {
		return WorkflowRun{}, fmt.Errorf("%w: run %d is not of a branch of this repository", ErrArtifact, job.GetRunID())
	}
	return WorkflowRun{ID: r.GetID(), RunAttempt: r.GetRunAttempt(), Event: r.GetEvent(), Branch: r.GetHeadBranch(),
		Actor: r.GetTriggeringActor().GetLogin(), Conclusion: r.GetConclusion(), Created: r.GetCreatedAt().Time, Path: r.GetPath()}, nil
}

// RunArtifact is file inside run runID's unexpired artifact name. GitHub's API answers the
// download with a redirect to its storage (productionresultssa*.blob.core.windows.net); the zip is
// fetched there through the plain egress client, without the installation token, and read whole
// within maxArtifactBytes. ErrArtifact is an answer no retry changes.
func (g *GitHub) RunArtifact(ctx context.Context, runID int64, name, file string) ([]byte, error) {
	found, err := g.newestArtifact(ctx, runID, name)
	if err != nil {
		return nil, err
	}
	u, apiResp, err := g.rest.Actions.DownloadArtifact(ctx, g.owner, g.name, found.GetID(), 0)
	if apiResp != nil && apiResp.Response != nil && gone(apiResp.StatusCode) {
		return nil, fmt.Errorf("%w: %q is gone", ErrArtifact, name)
	}
	g.mark(err)
	if err != nil {
		return nil, wrap("download an artifact", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("forge: artifact %q: %w", name, err)
	}
	resp, err := g.plain.Do(req)
	if err != nil {
		return nil, fmt.Errorf("forge: fetch artifact %q: %w", name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if gone(resp.StatusCode) {
		return nil, fmt.Errorf("%w: %q is gone from storage", ErrArtifact, name)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("forge: fetch artifact %q: %s", name, resp.Status)
	}
	zipped, err := httpx.ReadBody(resp.Body, maxArtifactBytes)
	if errors.Is(err, httpx.ErrBodyTooLarge) {
		return nil, fmt.Errorf("%w: %q: %w", ErrArtifact, name, err)
	}
	if err != nil {
		return nil, fmt.Errorf("forge: fetch artifact %q: %w", name, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a zip: %w", ErrArtifact, name, err)
	}
	if name == ProofArtifact && len(zr.File) != 1 {
		return nil, fmt.Errorf("%w: %q holds %d files, not %s alone", ErrArtifact, name, len(zr.File), file)
	}
	i := slices.IndexFunc(zr.File, func(f *zip.File) bool { return f.Name == file })
	if i < 0 {
		return nil, fmt.Errorf("%w: %q holds no %s", ErrArtifact, name, file)
	}
	rc, err := zr.File[i].Open()
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %w", ErrArtifact, name, err)
	}
	defer func() { _ = rc.Close() }()
	b, err := httpx.ReadBody(rc, maxArtifactBytes)
	if err != nil { // the zip is in memory: nothing here is worth a retry
		return nil, fmt.Errorf("%w: %q: %w", ErrArtifact, name, err)
	}
	return b, nil
}

// newestArtifact is run runID's newest unexpired artifact name, over every page of the listing up
// to maxArtifactPages. A re-run uploads a new artifact of the same name: the newest is the verdict.
func (g *GitHub) newestArtifact(ctx context.Context, runID int64, name string) (*github.Artifact, error) {
	var found *github.Artifact
	opt := &github.ListOptions{PerPage: 100}
	for page := 1; ; page++ {
		list, resp, err := g.rest.Actions.ListWorkflowRunArtifacts(ctx, g.owner, g.name, runID, opt)
		g.mark(err)
		if err != nil {
			return nil, wrap("list run artifacts", err)
		}
		for _, a := range list.Artifacts {
			if a.GetName() == name && !a.GetExpired() && (found == nil || a.GetCreatedAt().After(found.GetCreatedAt().Time)) {
				found = a
			}
		}
		if resp.NextPage == 0 {
			break
		}
		if page == maxArtifactPages {
			return nil, fmt.Errorf("%w: run %d lists more than %d artifacts, too many to find the newest %q",
				ErrArtifact, runID, maxArtifactPages*opt.PerPage, name)
		}
		opt.Page = resp.NextPage
	}
	if found == nil {
		return nil, fmt.Errorf("%w: run %d holds no %q", ErrArtifact, runID, name)
	}
	return found, nil
}

// gone is a status that says what was asked for no longer exists.
func gone(status int) bool { return status == http.StatusNotFound || status == http.StatusGone }

// maxJobLog bounds what FailedJobLog returns, the log's tail; maxJobLogStream bounds what it reads
// to find that tail.
const (
	maxJobLog       = 64 << 10
	maxJobLogStream = 32 << 20
)

// FailedJobLog is the tail of GitHub Actions job jobID's log, at most maxJobLog bytes, sanitised
// (forge_read, HR35): the failure is at the end. GitHub answers with a redirect to its storage,
// fetched through the plain egress client without the installation token, as RunArtifact does.
// It needs actions: read.
func (g *GitHub) FailedJobLog(ctx context.Context, jobID int64) (string, error) {
	u, _, err := g.rest.Actions.GetWorkflowJobLogs(ctx, g.owner, g.name, jobID, 0)
	g.mark(err)
	if err != nil {
		return "", wrap("read a job's log", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", fmt.Errorf("forge: job %d log: %w", jobID, err)
	}
	resp, err := g.plain.Do(req)
	if err != nil {
		return "", fmt.Errorf("forge: fetch job %d log: %w", jobID, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("forge: fetch job %d log: %s", jobID, resp.Status)
	}
	tail, err := readTail(io.LimitReader(resp.Body, maxJobLogStream), maxJobLog)
	if err != nil {
		return "", fmt.Errorf("forge: fetch job %d log: %w", jobID, err)
	}
	for len(tail) > 0 && !utf8.RuneStart(tail[0]) {
		tail = tail[1:] // the cut may split a character
	}
	text, _ := sanitize.Text(string(tail))
	return text, nil
}

// readTail reads r to its end and keeps its last n bytes.
func readTail(r io.Reader, n int) ([]byte, error) {
	buf := make([]byte, 0, 2*n)
	chunk := make([]byte, 32<<10)
	for {
		k, err := r.Read(chunk)
		buf = append(buf, chunk[:k]...)
		if len(buf) > n {
			buf = append(buf[:0], buf[len(buf)-n:]...)
		}
		if errors.Is(err, io.EOF) {
			return buf, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// FileAt is path's content at ref, "" when absent there: the dead-links probe reads a finding's
// file on main.
func (g *GitHub) FileAt(ctx context.Context, path, ref string) (string, error) {
	return g.fileAt(ctx, path, ref)
}
