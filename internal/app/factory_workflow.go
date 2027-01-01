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

// workflowChoices holds each repository's own say in its workflow (WS3), as its file on the default branch gives
// it. Every replica reads the files, so each holds its own, and every published config reads it
// (config.SetWorkflowSource).
type workflowChoices struct {
	cfg *config.Live

	mu sync.RWMutex
	by map[string]config.WorkflowChoice // lowercased repository -> its last good block
}

// of is repository's choice; false leaves every setting to the platform.
func (w *workflowChoices) of(repository string) (config.WorkflowChoice, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	c, ok := w.by[strings.ToLower(repository)]
	return c, ok
}

// read takes the workflow block of repository's file, whose name is path. A block with a fault is the error, and
// the last good one stays.
func (w *workflowChoices) read(repository, path string, file []byte) error {
	choice, err := config.ReadWorkflowChoice(file)
	if err != nil {
		return err
	}
	if choice == (config.WorkflowChoice{}) {
		w.drop(repository)
		return nil
	}
	if _, err := w.cfg.Current().WithWorkflowChoice(repository, choice); err != nil {
		return err
	}
	choice.File = path
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.by == nil {
		w.by = map[string]config.WorkflowChoice{}
	}
	w.by[strings.ToLower(repository)] = choice
	return nil
}

// drop leaves repository's workflow to the platform.
func (w *workflowChoices) drop(repository string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.by, strings.ToLower(repository))
}

// followOwnFile has f's reads of each repository's file recorded in files, and its workflow block in choices.
func followOwnFile(f *fence.Fence, files *repofiles.Tracker, choices *workflowChoices) {
	f.OnValid = func(ctx context.Context, repo string, body []byte) {
		path, sha := f.File(repo), repofiles.BlobSHA(body)
		if err := choices.read(repo, path, body); err != nil {
			_, kept := choices.of(repo)
			files.RecordInvalid(ctx, repo, repofiles.FileWorkflow, path, err.Error(), kept)
			if _, had := files.LastValid(repo, path); kept || had {
				sha = "" // a restart reads the last file whose block was good, so that one stays recorded
			}
		} else {
			files.RecordValid(ctx, repo, repofiles.FileWorkflow, path, "", "")
		}
		files.RecordValid(ctx, repo, repofiles.FileFence, path, sha, "")
	}
	f.OnInvalid = func(ctx context.Context, repo string, _ []byte, err error, fallback bool) {
		files.RecordInvalid(ctx, repo, repofiles.FileFence, f.File(repo), err.Error(), fallback)
	}
	f.OnDisowned = func(ctx context.Context, repo string) {
		choices.drop(repo)
		files.RecordAbsent(ctx, repo, repofiles.FileWorkflow, f.File(repo))
		files.RecordAbsent(ctx, repo, repofiles.FileFence, f.File(repo))
	}
}
