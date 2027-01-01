// SPDX-License-Identifier: Apache-2.0

package forgetest

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
)

// versions is what a repository's releases are read with: the GitHub adapter and the fake must never drift apart.
type versions interface {
	Tags(ctx context.Context) ([]forge.Tag, error)
	TagChecks(ctx context.Context, tag, sha string) (forge.TagChecks, error)
	IsAncestor(ctx context.Context, ancestor, sha string) (bool, error)
}

var (
	_ versions = (*Fake)(nil)
	_ versions = (*forge.GitHub)(nil)
)

func TestFakeTags(t *testing.T) {
	ctx := t.Context()
	f := NewFake()
	f.SetTags(forge.Tag{Name: "v2", Commit: "c2"}, forge.Tag{Name: "v1", Commit: "c1"})
	f.SetTagChecks("v2", forge.TagChecks{State: "FAILURE", Check: "cli"})
	if tags, err := f.Tags(ctx); err != nil || len(tags) != 2 || tags[0].Name != "v2" {
		t.Fatalf("Tags = %+v, %v", tags, err)
	}
	if c, err := f.TagChecks(ctx, "v2", "c2"); err != nil || c != (forge.TagChecks{State: "FAILURE", Check: "cli"}) {
		t.Fatalf("TagChecks = %+v, %v", c, err)
	}
	if c, err := f.TagChecks(ctx, "v1", "c1"); err != nil || c != (forge.TagChecks{State: "SUCCESS"}) {
		t.Fatalf("a tag without a check = %+v, %v", c, err)
	}
	if want := []string{"tags", "tag-checks v2 c2", "tag-checks v1 c1"}; !slices.Equal(f.Calls(), want) {
		t.Fatalf("Calls = %q, want %q", f.Calls(), want)
	}
	down := errors.New("github is down")
	f.FailTags(down)
	f.FailTagChecks(down)
	if _, err := f.Tags(ctx); !errors.Is(err, down) {
		t.Fatalf("Tags err = %v", err)
	}
	if _, err := f.TagChecks(ctx, "v2", "c2"); !errors.Is(err, down) {
		t.Fatalf("TagChecks err = %v", err)
	}
}
