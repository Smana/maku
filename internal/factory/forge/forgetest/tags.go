// SPDX-License-Identifier: Apache-2.0

package forgetest

import (
	"cmp"
	"context"
	"slices"

	"github.com/Smana/maku/internal/factory/forge"
)

// tagged is what Tags and TagChecks answer.
type tagged struct {
	tags              []forge.Tag
	checks            map[string]forge.TagChecks // by tag
	tagsErr, checkErr error
}

// SetTags sets what Tags returns, the newest commit first.
func (f *Fake) SetTags(tags ...forge.Tag) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tagged.tags = slices.Clone(tags)
}

// Tags implements the forge's Tags, recorded in Calls as "tags": what SetTags stored, or FailTags' error.
func (f *Fake) Tags(context.Context) ([]forge.Tag, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "tags")
	return slices.Clone(f.tagged.tags), f.tagged.tagsErr
}

// FailTags makes every Tags fail with err; nil heals it.
func (f *Fake) FailTags(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tagged.tagsErr = err
}

// SetTagChecks sets what TagChecks returns for tag.
func (f *Fake) SetTagChecks(tag string, c forge.TagChecks) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tagged.checks == nil {
		f.tagged.checks = map[string]forge.TagChecks{}
	}
	f.tagged.checks[tag] = c
}

// TagChecks implements the forge's TagChecks, recorded in Calls as "tag-checks <tag> <sha>": what SetTagChecks
// stored, SUCCESS for a tag it was never given, or FailTagChecks' error.
func (f *Fake) TagChecks(_ context.Context, tag, sha string) (forge.TagChecks, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "tag-checks "+tag+" "+sha)
	if f.tagged.checkErr != nil {
		return forge.TagChecks{}, f.tagged.checkErr
	}
	c := f.tagged.checks[tag]
	c.State = cmp.Or(c.State, "SUCCESS")
	return c, nil
}

// FailTagChecks makes every TagChecks fail with err; nil heals it.
func (f *Fake) FailTagChecks(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tagged.checkErr = err
}
