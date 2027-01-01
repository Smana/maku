// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"strings"
	"sync"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/repofiles"
)

// ownChoices holds what each repository says for itself in its file on the default branch: its own say in its
// workflow (WS3), and the versions it publishes. Every replica reads the files, so each holds its own, and every
// published config reads the workflows (config.SetWorkflowSource).
type ownChoices struct {
	cfg *config.Live

	mu sync.RWMutex
	by map[string]ownChoice // lowercased repository -> the last good value of each block
}

type ownChoice struct {
	workflow config.WorkflowChoice
	releases *config.Releases // nil while it is not known
}

func (o *ownChoices) of(repository string) ownChoice {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.by[strings.ToLower(repository)]
}

// workflow is repository's choice; false leaves every setting to the platform.
func (o *ownChoices) workflow(repository string) (config.WorkflowChoice, bool) {
	c := o.of(repository).workflow
	return c, c != (config.WorkflowChoice{})
}

// releases is the pattern of the tags repository publishes as versions: "" for none. It is not known before the
// file's first read, nor while the key has a fault and no pattern came before it: such a key says that the
// repository publishes versions, and not which.
func (o *ownChoices) releases(repository string) (pattern config.Releases, known bool) {
	if r := o.of(repository).releases; r != nil {
		return *r, true
	}
	return "", false
}

// blockRead is how the read of one block of a repository's file went.
type blockRead struct {
	file string // the name its faults are recorded under
	err  error  // its fault, which leaves its last good value
	kept bool   // whether it had one
}

// read takes each block of repository's file, whose name is path. A fault in one is no fault of the other.
func (o *ownChoices) read(repository, path string, file []byte) []blockRead {
	choice, workflowErr := config.ReadWorkflowChoice(file)
	if workflowErr == nil && choice != (config.WorkflowChoice{}) {
		_, workflowErr = o.cfg.Current().WithWorkflowChoice(repository, choice)
		choice.File = path
	}
	releases, releasesErr := config.ReadReleases(file)

	o.mu.Lock()
	defer o.mu.Unlock()
	was := o.by[strings.ToLower(repository)]
	now := was
	if workflowErr == nil {
		now.workflow = choice
	}
	hadPattern := was.releases != nil && *was.releases != ""
	if releasesErr == nil {
		now.releases = &releases
	} else if !hadPattern {
		now.releases = nil
	}
	if o.by == nil {
		o.by = map[string]ownChoice{}
	}
	o.by[strings.ToLower(repository)] = now
	return []blockRead{
		{repofiles.FileWorkflow, workflowErr, was.workflow != (config.WorkflowChoice{})},
		{repofiles.FileReleases, releasesErr, hadPattern},
	}
}

// drop forgets what repository says for itself.
func (o *ownChoices) drop(repository string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.by, strings.ToLower(repository))
}

// followOwnFile has f's reads of each repository's file recorded in files, and what it says for itself in choices.
func followOwnFile(f *fence.Fence, files *repofiles.Tracker, choices *ownChoices) {
	f.OnValid = func(ctx context.Context, repo string, body []byte) {
		path, sha := f.File(repo), repofiles.BlobSHA(body)
		for _, b := range choices.read(repo, path, body) {
			if b.err == nil {
				files.RecordValid(ctx, repo, b.file, path, "", "")
				continue
			}
			files.RecordInvalid(ctx, repo, b.file, path, b.err.Error(), b.kept)
			if _, had := files.LastValid(repo, path); b.kept || had {
				sha = "" // a restart reads the last file whose blocks were all good, so that one stays recorded
			}
		}
		files.RecordValid(ctx, repo, repofiles.FileFence, path, sha, "")
	}
	f.OnInvalid = func(ctx context.Context, repo string, _ []byte, err error, fallback bool) {
		files.RecordInvalid(ctx, repo, repofiles.FileFence, f.File(repo), err.Error(), fallback)
	}
	f.OnDisowned = func(ctx context.Context, repo string) {
		choices.drop(repo)
		files.RecordAbsent(ctx, repo, repofiles.FileWorkflow, f.File(repo))
		files.RecordAbsent(ctx, repo, repofiles.FileReleases, f.File(repo))
		files.RecordAbsent(ctx, repo, repofiles.FileFence, f.File(repo))
	}
}
