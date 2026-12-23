// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/repopath"
)

// movedRig is a held rig whose watcher hears the repository through the fence, as the factory
// wires it: at sets the name and the content the default branch has, and reads them.
func movedRig(t *testing.T) (r *heldRig, at func(path, body string)) {
	t.Helper()
	r = newHeldRig(t)
	var path, body string
	f := &fence.Fence{Name: "aws-0", Repositories: func() []string { return []string{heldRepo} }, Stale: time.Hour,
		Now: func() time.Time { return heldNow }, OnFile: r.watch.Observe,
		Read: func(context.Context, string) (string, []byte, bool, error) { return path, []byte(body), true, nil }}
	return r, func(p, b string) {
		t.Helper()
		if path, body = p, b; f.Refresh(t.Context()) != nil || !f.Owned(heldRepo) {
			t.Fatalf("%s is not read or not owned", p)
		}
	}
}

// Acceptance 3: git mv changes nothing, and nothing but git mv is spared. A live class stays live
// and undemoted when its file moves unchanged; a move that also raises a class is the raise it
// would be without the move.
func TestAMoveNeitherDemotesNorPromotes(t *testing.T) {
	for name, c := range map[string]struct {
		before, after string
		live          bool
		demoted       []string
	}{
		"a live class moved unchanged stays live":        {before: liveFile, after: liveFile, live: true},
		"a shadow class moved unchanged stays shadow":    {before: heldFile, after: heldFile},
		"a move that raises a class is an unasked raise": {before: heldFile, after: liveFile, demoted: []string{"docs-links"}},
		"a move that relaxes a live class demotes it":    {before: liveFile, after: looserFile, demoted: []string{"docs-links"}},
	} {
		t.Run(name, func(t *testing.T) {
			r, at := movedRig(t)
			if c.before == liveFile {
				r.serve(t, liveFile)
			}
			at(repopath.OldFile, c.before)
			at(repopath.File, c.after)
			classes, ok := r.watch.Classes(heldRepo)
			if !ok || classes["docs-links"].Live != c.live {
				t.Fatalf("live %v, want %v", classes["docs-links"].Live, c.live)
			}
			var got []string
			for class := range r.watch.Demotions(heldRepo) {
				got = append(got, class)
			}
			if !slices.Equal(got, c.demoted) {
				t.Fatalf("demoted %q, want %q", got, c.demoted)
			}
		})
	}
}

// A promotion opened before the move and merged after it is recognised: by content, at the merge
// commit, under the name the file has there.
func TestAPromotionIsRecognisedAcrossTheMove(t *testing.T) {
	for name, read := range map[string][]string{
		"this replica demoted the raise":       {heldFile, liveFile},
		"this replica started after the merge": {liveFile},
	} {
		t.Run(name, func(t *testing.T) {
			r, at := movedRig(t)
			at(repopath.OldFile, heldFile)
			if len(read) == 1 { // its first read is the merged file
				r, at = movedRig(t)
			}
			r.intend(t)
			for _, body := range read {
				at(repopath.File, body)
			}
			f := &fakePRForge{pr: mergedPR(), name: repopath.File, files: map[string]string{mergeSHA: liveFile}}
			if err := r.recognizer(f).RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || in.LiftedHash != hashOf(liveFile) {
				t.Fatalf("intent %+v", in)
			}
			if d := r.watch.Demotions(heldRepo); len(d) != 0 {
				t.Fatalf("still demoted: %+v", d)
			}
		})
	}
}

// A move alone never settles an open promotion: the class is not served as proposed.
func TestAMoveForgesNoPromotion(t *testing.T) {
	r, at := movedRig(t)
	at(repopath.OldFile, heldFile)
	r.intend(t)
	at(repopath.File, heldFile)
	pr := mergedPR()
	pr.State, pr.MergeCommitSHA, pr.MergedBy, pr.MergedAt = "OPEN", "", "", time.Time{}
	if err := r.recognizer(&fakePRForge{pr: pr, name: repopath.File}).RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	classes, _ := r.watch.Classes(heldRepo)
	if in, _ := r.intent(); in.State != factoryv1.PromotionOpen || classes["docs-links"].Live {
		t.Fatalf("intent %+v, live %v", in, classes["docs-links"].Live)
	}
}

// A promotion edits the file under the name the repository has.
func TestAPromotionIsOpenedOnTheNewName(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.git.name, r.report.FilePath = repopath.File, repopath.File
	r.report.EvidenceFileHash = hashOf(heldFile)
	got, err := r.open(t)
	if err != nil || got.Proposal.Path != repopath.File {
		t.Fatalf("%+v %v", got, err)
	}
	if !slices.Contains(*r.steps, "commit "+repopath.File) || !strings.Contains(r.git.body, "Only `"+repopath.File+"` line 4 changes") {
		t.Fatalf("steps %q body:\n%s", *r.steps, r.git.body)
	}
}
