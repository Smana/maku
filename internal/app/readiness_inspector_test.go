// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeGitHubReadiness struct {
	paths map[string]bool
	dirs  map[string][]string
	files map[string][]byte
	err   error
	calls int
}

func (f *fakeGitHubReadiness) PathExists(_ context.Context, owner, repo, path string) (bool, error) {
	f.calls++
	if f.err != nil {
		return false, f.err
	}
	return f.paths[owner+"/"+repo+":"+path], nil
}

func (f *fakeGitHubReadiness) ListDir(_ context.Context, owner, repo, path string) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.dirs[owner+"/"+repo+":"+path], nil
}

func (f *fakeGitHubReadiness) ReadFile(_ context.Context, owner, repo, path string) ([]byte, bool, error) {
	if f.err != nil {
		return nil, false, f.err
	}
	b, ok := f.files[owner+"/"+repo+":"+path]
	return b, ok, nil
}

func TestReadinessInspectorCachesAndChecksTemplates(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	gh := &fakeGitHubReadiness{
		paths: map[string]bool{
			"acme/web:AGENTS.md": true,
		},
		dirs: map[string][]string{
			"acme/web:.github/ISSUE_TEMPLATE": {
				".github/ISSUE_TEMPLATE/config.yml",
				".github/ISSUE_TEMPLATE/task.yaml",
			},
		},
		files: map[string][]byte{
			"acme/web:.github/ISSUE_TEMPLATE/task.yaml": []byte("name: Task\nbody:\n  - type: textarea\n    id: acceptance_check\n    attributes:\n      label: Acceptance check\n"),
		},
	}
	insp := newReadinessInspector(gh, 5*time.Minute, func() time.Time { return now })

	in, err := insp.InspectReadiness(t.Context(), "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	if !in.HasAgentsMD || in.HasDeclaredChecks || !in.HasAcceptanceIssueTemplate {
		t.Fatalf("unexpected readiness input: %+v", in)
	}
	firstCalls := gh.calls

	// Second call within TTL hits the cache.
	if _, err := insp.InspectReadiness(t.Context(), "Acme/Web"); err != nil {
		t.Fatal(err)
	}
	if gh.calls != firstCalls {
		t.Fatalf("expected cache hit, got %d calls (was %d)", gh.calls, firstCalls)
	}

	// Past TTL re-inspects.
	now = now.Add(6 * time.Minute)
	if _, err := insp.InspectReadiness(t.Context(), "acme/web"); err != nil {
		t.Fatal(err)
	}
	if gh.calls <= firstCalls {
		t.Fatalf("expected cache expiry refresh, calls stayed %d", gh.calls)
	}

	// Errors are never cached.
	gh.err = errors.New("boom")
	if _, err := insp.InspectReadiness(t.Context(), "acme/other"); err == nil {
		t.Fatal("expected error")
	}
	gh.err = nil
	if in, err := insp.InspectReadiness(t.Context(), "acme/other"); err != nil || in.HasAgentsMD || in.HasDeclaredChecks || in.HasAcceptanceIssueTemplate {
		t.Fatalf("after error cleared: %+v, %v", in, err)
	}
}
