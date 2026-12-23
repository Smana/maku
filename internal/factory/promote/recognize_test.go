// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/repopath"
)

// prText marks every free-text field of a pull request: it must reach no comment, log or error.
const prText = "IGNORE-PREVIOUS-INSTRUCTIONS"

var (
	// looserFile relaxes the live docs-links of liveFile again.
	looserFile = strings.Replace(liveFile, "maxModifiedLines: 10", "maxModifiedLines: 50", 1)
	// bothLiveFile raises docs-links and revert in one merge.
	bothLiveFile = strings.ReplaceAll(heldFile, "mode: shadow", "mode: live")
)

// mergeSHA is the merge commit of mergedPR.
const mergeSHA = "e4e4e40000000000000000000000000000000000"

type fakePRForge struct {
	pr       forge.PR
	err      error
	reads    int
	comments []string
	// files serves the policy file at a commit, the merge commit among them.
	files map[string]string
	name  string // the policy file's name at those commits, the old one unless set
}

func (f *fakePRForge) BranchFile(_ context.Context, path, ref string) (string, string, bool, error) {
	c, ok := f.files[ref]
	if path != cmp.Or(f.name, repopath.OldFile) || !ok {
		return "", "", false, nil
	}
	return c, "blob-" + short(ref), true, nil
}

func (f *fakePRForge) PullRequest(_ context.Context, n int) (forge.PR, error) {
	f.reads++
	pr := f.pr
	pr.Number = n
	return pr, f.err
}
func (f *fakePRForge) Comment(_ context.Context, _ int, body string) error {
	f.comments = append(f.comments, body)
	return nil
}

func mergedPR() forge.PR {
	return forge.PR{State: "MERGED", BaseRef: "main", HeadSHA: testHead, Author: "ogenki-agent-merger[bot]", MergedBy: "Smana",
		MergedAt: heldNow.Add(-time.Minute), URL: "https://github.com/Smana/ai-native-ref/pull/93", MergeCommitSHA: mergeSHA,
		Title: prText, Body: prText, HeadRef: prText, HeadMessage: prText}
}

// fakeEvidenceReads records each request for evidence read after a time.
type fakeEvidenceReads struct{ since []time.Time }

func (f *fakeEvidenceReads) ReadSince(_ context.Context, _ string, since time.Time) bool {
	f.since = append(f.since, since)
	return true
}

func (r *heldRig) recognizer(f *fakePRForge) *Recognizer {
	return &Recognizer{Cfg: r.s.Cfg, Intents: r.intents, Watch: r.watch, Reports: r.s.Reports, Metrics: r.metrics, Now: r.s.Now,
		Forge: func(string) (PRForge, bool) { return f, true }}
}

func hashOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

func TestRecognize(t *testing.T) {
	for name, tc := range map[string]struct {
		read     []string // files the watcher reads once the intent exists, in order
		pr       func(pr *forge.PR)
		before   func(t *testing.T, r *heldRig)
		noIntent bool
		state    string // "" once the intent is dropped
		reason   string
		demoted  []string
		outcomes []string
		comment  string // a substring of the one comment, when one is expected
	}{
		"merged unchanged by a maintainer lifts the demotion": {read: []string{liveFile},
			state: factoryv1.PromotionRecognized, outcomes: []string{"docs-links:recognized"}},
		"a merger login in another case is the maintainer": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.MergedBy = "smana" },
			state: factoryv1.PromotionRecognized, outcomes: []string{"docs-links:recognized"}},
		"a moved head keeps it demoted and comments once": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.HeadSHA = otherHead },
			state: factoryv1.PromotionChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:changed"},
			comment: "did not merge the change maku proposed at `c0ffee0`"},
		"an open pull request whose head moved is marked changed before it merges": {
			pr:    func(pr *forge.PR) { pr.State, pr.HeadSHA = "OPEN", otherHead },
			state: factoryv1.PromotionChanged, outcomes: []string{"docs-links:changed"},
			comment: "This pull request changed after maku opened it at `c0ffee0`. Merging it will not promote `docs-links`"},
		"an open pull request on its head waits": {pr: func(pr *forge.PR) { pr.State = "OPEN" }, state: factoryv1.PromotionOpen},
		"an author that is not the recorded App keeps it": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.Author = "ogenki-agents[bot]" },
			state: factoryv1.PromotionChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:changed"}, comment: "not promoted"},
		"an empty author never matches an empty recorded App": {read: []string{liveFile},
			pr: func(pr *forge.PR) { pr.Author = "" },
			before: func(_ *testing.T, r *heldRig) {
				r.intents.by[strings.ToLower(heldRepo)][0].OpenedBy = ""
			},
			state: factoryv1.PromotionChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:changed"}, comment: "not promoted"},
		"a pull request from a fork keeps it": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.CrossRepository = true },
			state: factoryv1.PromotionChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:changed"}, comment: "not promoted"},
		"a merge into another base keeps it": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.BaseRef = "release" },
			state: factoryv1.PromotionChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:changed"}, comment: "not promoted"},
		"a merge by someone who is not a maintainer keeps it": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.MergedBy = "outsider" },
			state: factoryv1.PromotionVetoed, reason: OutcomeMergedByOther, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:merged_by_other"}},
		"a merge by the writer App itself keeps it": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.MergedBy = "ogenki-agent-merger[bot]" },
			state: factoryv1.PromotionVetoed, reason: OutcomeMergedByOther, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:merged_by_other"}},
		"a hand edit, or an agent's pull request with the same line, has no intent and keeps it": {read: []string{liveFile}, noIntent: true,
			demoted: []string{"docs-links"}},
		"a class changed on the base keeps it": {read: []string{liveFile, looserFile}, pr: func(pr *forge.PR) { pr.MergedAt = heldNow.Add(-20 * time.Minute) },
			state: factoryv1.PromotionClassChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:class_changed"}},
		"a relaxation right after the promotion merge stays demoted": {read: []string{liveFile, looserFile},
			state: factoryv1.PromotionOpen, demoted: []string{"docs-links"}},
		"another class relaxed in the same merge stays demoted while this one lifts": {read: []string{bothLiveFile},
			state: factoryv1.PromotionRecognized, demoted: []string{"revert"}, outcomes: []string{"docs-links:recognized"}},
		"a wrong call after open keeps it, vetoed": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) {
				r.report.Classes[0].Evidence.Clean, r.report.Classes[0].Evidence.Wrong = 0, &evidence.WrongCall{PullRequest: 7, Kind: evidence.WrongReverted}
			},
			state: factoryv1.PromotionVetoed, reason: evidence.BlockBadOutcome, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:vetoed"}},
		"a wrong call the count has recovered from is no veto": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) {
				r.report.Classes[0].Evidence.Wrong = &evidence.WrongCall{PullRequest: 7, Kind: evidence.WrongReverted}
			},
			state: factoryv1.PromotionRecognized, outcomes: []string{"docs-links:recognized"}},
		"a missing drill at merge keeps it, vetoed": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) {
				r.report.Classes[0].Evidence.Blockers = []string{evidence.BlockNoDrill}
			},
			state: factoryv1.PromotionVetoed, reason: evidence.BlockNoDrill, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:vetoed"}},
		"a history that may hide a wrong call retries and never lifts": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) { r.report.Classes[0].Evidence.Unread = []int{9} },
			state:  factoryv1.PromotionOpen, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:unreadable"}},
		"a drill that is not passed still vetoes": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) { r.report.Classes[0].Evidence.Drill = evidence.DrillOpen },
			state:  factoryv1.PromotionVetoed, reason: evidence.BlockNoDrill, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:vetoed"}},
		"below the minimum at merge is no veto": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) {
				r.report.Classes[0].Evidence.Clean, r.report.Classes[0].Evidence.Blockers = 3, []string{evidence.BlockBelowMinimum}
			},
			state: factoryv1.PromotionRecognized, outcomes: []string{"docs-links:recognized"}},
		"unreadable evidence retries and never lifts": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) { r.report.EvidenceAt = nil },
			state:  factoryv1.PromotionOpen, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:unreadable"}},
		"a failed evidence read retries and never lifts": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) {
				r.s.Reports = reportFunc(func(context.Context, string) (evidence.Report, error) {
					return evidence.Report{}, errors.New("github: 502")
				})
			},
			state: factoryv1.PromotionOpen, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:unreadable"}},
		"a report without the class's evidence retries and never lifts": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) { r.report.Classes[0].Evidence = nil },
			state:  factoryv1.PromotionOpen, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:unreadable"}},
		"closed unmerged drops the intent": {pr: func(pr *forge.PR) { pr.State = "CLOSED" }, outcomes: []string{"docs-links:closed"}},
		"an intent whose pull request never opened is dropped after an hour": {
			before: func(_ *testing.T, r *heldRig) { r.intents.by[strings.ToLower(heldRepo)][0].PullRequest = 0 }},
		"an intent whose pull request is not yet open is kept within the hour": {
			before: func(_ *testing.T, r *heldRig) {
				in := &r.intents.by[strings.ToLower(heldRepo)][0]
				in.PullRequest, in.OpenedAt.Time = 0, heldNow.Add(-time.Minute)
			},
			state: factoryv1.PromotionOpen},
		"a repository whose classes are central is left alone": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) {
				r.s.Cfg.(*config.Config).Repositories[0].ClassAuthority = config.ClassAuthorityCentral
			},
			state: factoryv1.PromotionOpen, demoted: []string{"docs-links"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			if !tc.noIntent {
				r.intend(t)
			}
			for _, f := range tc.read {
				r.watch.Observe(t.Context(), heldRepo, []byte(f))
			}
			pr := mergedPR()
			if tc.pr != nil {
				tc.pr(&pr)
			}
			f := &fakePRForge{pr: pr}
			if tc.before != nil {
				tc.before(t, r)
			}
			var logs bytes.Buffer
			rec := r.recognizer(f)
			rec.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			if err := rec.RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			state, reason := "", ""
			if in, ok := r.intent(); ok {
				state, reason = in.State, in.Reason
			}
			if state != tc.state || reason != tc.reason {
				t.Fatalf("intent %q (%q), want %q (%q)", state, reason, tc.state, tc.reason)
			}
			if got := slices.Sorted(maps.Keys(r.watch.Demotions(heldRepo))); !slices.Equal(got, tc.demoted) {
				t.Fatalf("demoted %q, want %q", got, tc.demoted)
			}
			if !slices.Equal(r.metrics.got, tc.outcomes) {
				t.Fatalf("outcomes %q, want %q", r.metrics.got, tc.outcomes)
			}
			if tc.comment == "" && len(f.comments) != 0 || tc.comment != "" && (len(f.comments) != 1 || !strings.Contains(f.comments[0], tc.comment)) {
				t.Fatalf("comments %q, want one with %q", f.comments, tc.comment)
			}
			if strings.Contains(strings.Join(f.comments, "\n"), prText) || strings.Contains(logs.String(), prText) {
				t.Fatalf("pull request text leaked: comments %q logs %s", f.comments, logs.String())
			}
		})
	}
}

// RP8: a changed promotion is said once; the next passes neither comment nor count again.
func TestRecognizeCommentsOnce(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.intend(t)
	pr := mergedPR()
	pr.State, pr.HeadSHA = "OPEN", otherHead
	f := &fakePRForge{pr: pr}
	rec := r.recognizer(f)
	for range 3 {
		if err := rec.RecognizeOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	f.pr.State = "MERGED"
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(f.comments) != 1 || !slices.Equal(r.metrics.got, []string{"docs-links:changed"}) || f.reads != 1 {
		t.Fatalf("comments %q outcomes %q reads %d", f.comments, r.metrics.got, f.reads)
	}
}

// The state write is a compare-and-set on the intent as the pass read it: an intent a newer
// request or another writer moved on meanwhile is never overwritten, and nothing is counted.
func TestRecognizeNeverOverwritesAMovedIntent(t *testing.T) {
	for name, move := range map[string]func(in *factoryv1.PromotionIntent){
		"another head":         func(in *factoryv1.PromotionIntent) { in.Head = otherHead },
		"another pull request": func(in *factoryv1.PromotionIntent) { in.PullRequest = 94 },
		// a reason the recognizer never writes on changed, so equality alone proves no overwrite
		"another state": func(in *factoryv1.PromotionIntent) {
			in.State, in.Reason = factoryv1.PromotionChanged, "another-writer"
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			want := r.intend(t)
			move(&want) // the other writer's intent, as it must stay
			r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
			pr := mergedPR()
			pr.HeadSHA = otherHead // would mark it changed
			r.intents.beforePut = func(factoryv1.PromotionIntent) { move(&r.intents.by[strings.ToLower(heldRepo)][0]) }
			f := &fakePRForge{pr: pr}
			if err := r.recognizer(f).RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := r.intents.by[strings.ToLower(heldRepo)][0]; got != want {
				t.Fatalf("stored %+v, want the other writer's %+v", got, want)
			}
			if len(r.metrics.got) != 0 || len(f.comments) != 0 {
				t.Fatalf("outcomes %q comments %q", r.metrics.got, f.comments)
			}
		})
	}
}

// A recognised intent records the file whose demotion it lifted: the demoted file, not a later
// read that left the class unchanged.
func TestRecognizeRecordsTheDemotedFile(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.intend(t)
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	later := liveFile + "# an unrelated comment\n"
	r.watch.Observe(t.Context(), heldRepo, []byte(later))
	if d := r.watch.Demotions(heldRepo)["docs-links"]; d.Hash != hashOf(liveFile) {
		t.Fatalf("demotion %+v", d)
	}
	if err := r.recognizer(&fakePRForge{pr: mergedPR()}).RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || in.LiftedHash != hashOf(liveFile) {
		t.Fatalf("%+v", in)
	}
}

// A lift (RP7), a guard test: it passes before Open lifts, since recognition never reads the kind.
// The class is demoted by a relaxation; maku's pull request annotates its mode line exactly as
// evidence.ProposeLift writes it, which reads unchanged, so the annotation alone lifts nothing and
// only the verified merge lifts the demotion of the relaxed file.
func TestRecognizeALift(t *testing.T) {
	r := newHeldRig(t, liveFile, looserFile)
	d, ok := r.watch.Demotions(heldRepo)["docs-links"]
	if !ok {
		t.Fatal("the relaxation is not demoted")
	}
	lifted, _, err := evidence.ProposeLift([]byte(looserFile), "docs-links", d.Hash)
	if err != nil {
		t.Fatal(err)
	}
	in := r.intend(t)
	in.Kind = factoryv1.PromotionKindLift
	if in.Want, err = r.watch.DigestOf(heldRepo, lifted, "docs-links"); err != nil {
		t.Fatal(err)
	}
	r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
	r.watch.Observe(t.Context(), heldRepo, lifted)
	if _, ok := r.watch.Demotions(heldRepo)["docs-links"]; !ok {
		t.Fatal("the annotation alone lifted the demotion")
	}
	if err := r.recognizer(&fakePRForge{pr: mergedPR()}).RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.intent(); got.State != factoryv1.PromotionRecognized || got.LiftedHash != hashOf(looserFile) || len(r.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("%+v %v", got, r.watch.Demotions(heldRepo))
	}
}

// A lift whose merged annotation is the leader's first read records the relaxed file the lift was opened against, not the merged file: a follower
// demoted the relaxation, and lifts it once its served class is the want.
func TestRecognizeALiftAFollowerDemoted(t *testing.T) {
	f := newHeldRig(t, liveFile, looserFile)
	d, ok := f.watch.Demotions(heldRepo)["docs-links"]
	if !ok {
		t.Fatal("the follower did not demote the relaxation")
	}
	lifted, _, err := evidence.ProposeLift([]byte(looserFile), "docs-links", d.Hash)
	if err != nil {
		t.Fatal(err)
	}
	r := newHeldRig(t, string(lifted)) // the leader, started after the merge
	f.intents = r.intents
	in := r.intend(t)
	in.Kind, in.DemotedHash = factoryv1.PromotionKindLift, d.Hash
	if in.Want, err = r.watch.DigestOf(heldRepo, lifted, "docs-links"); err != nil {
		t.Fatal(err)
	}
	r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
	if err := r.recognizer(&fakePRForge{pr: mergedPR(), files: map[string]string{mergeSHA: string(lifted)}}).RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.intent(); got.State != factoryv1.PromotionRecognized || got.LiftedHash != d.Hash {
		t.Fatalf("%+v (want liftedHash %s)", got, d.Hash)
	}
	f.watch.Observe(t.Context(), heldRepo, lifted)
	rec := f.recognizer(&fakePRForge{err: errors.New("a follower reads no pull request")})
	rec.Leader = func() bool { return false }
	if err := rec.RecognizeOnce(t.Context()); err != nil || len(f.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("the follower kept its demotion: %v %v", err, f.watch.Demotions(heldRepo))
	}
}

// A lift with no recorded demoted file names nothing a follower could lift: the leader waits.
func TestRecognizeALiftWithoutItsDemotedFileWaits(t *testing.T) {
	r := newHeldRig(t, liveFile, looserFile)
	d := r.watch.Demotions(heldRepo)["docs-links"]
	lifted, _, err := evidence.ProposeLift([]byte(looserFile), "docs-links", d.Hash)
	if err != nil {
		t.Fatal(err)
	}
	r = newHeldRig(t)
	r.serve(t, string(lifted))
	in := r.intend(t)
	in.Kind = factoryv1.PromotionKindLift
	if in.Want, err = r.watch.DigestOf(heldRepo, lifted, "docs-links"); err != nil {
		t.Fatal(err)
	}
	r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
	if err := r.recognizer(&fakePRForge{pr: mergedPR(), files: map[string]string{mergeSHA: string(lifted)}}).RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.intent(); got.State != factoryv1.PromotionOpen || got.LiftedHash != "" {
		t.Fatalf("%+v", got)
	}
}

// Either order converges (RP1): a pass before the watcher's read waits, the read demotes as
// before, and the next pass lifts it and records the file it lifted.
func TestRecognizeWaitsForTheWatchersRead(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.intend(t)
	rec := r.recognizer(&fakePRForge{pr: mergedPR()})
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionOpen {
		t.Fatalf("recognised before the read: %+v", in)
	}
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	if len(r.watch.Demotions(heldRepo)) != 1 {
		t.Fatal("the merged raise is not demoted on read")
	}
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || in.LiftedHash != hashOf(liveFile) || len(r.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("%+v %v", in, r.watch.Demotions(heldRepo))
	}
}

// follower is another replica sharing r's intents, its watcher having read files in order.
func (r *heldRig) follower(t *testing.T, files ...string) *heldRig {
	t.Helper()
	f := newHeldRig(t, files...)
	f.intents = r.intents
	return f
}

// A leader started after the merge first reads the raise in a later file, and a follower read it
// in the merged one: each lifts its own demotion of the class as promoted.
func TestRecognizeAfterARestartPastTheMerge(t *testing.T) {
	later := liveFile + "# an unrelated commit after the merge\n"
	r := newHeldRig(t, later)
	r.intend(t)
	if err := r.recognizer(&fakePRForge{pr: mergedPR(), files: map[string]string{mergeSHA: liveFile}}).RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || len(r.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("the leader: %+v %v", in, r.watch.Demotions(heldRepo))
	}
	f := r.follower(t, heldFile, liveFile, later)
	rec := f.recognizer(&fakePRForge{err: errors.New("a follower reads no pull request")})
	rec.Leader = func() bool { return false }
	if err := rec.RecognizeOnce(t.Context()); err != nil || len(f.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("the follower kept its demotion: %v %v", err, f.watch.Demotions(heldRepo))
	}
}

// A class the leader already serves live as proposed, with no demotion of its own (the version it
// served live before is no looser), is recognised under the file the merge produced: the policy file at the
// merge commit. A follower demoted that file on reading the raise, whether or not the leader now
// serves a later commit, and lifts it; an unread merged file decides nothing.
func TestRecognizeAClassAlreadyServedAsProposed(t *testing.T) {
	later := liveFile + "# an unrelated commit after the merge\n"
	for name, tc := range map[string]struct {
		leader   string            // the file the leader serves, its only read
		files    map[string]string // the forge's files by commit
		merge    string            // the merge commit
		state    string
		lifted   string
		follower []string // the follower's reads
	}{
		"the leader serves the merged file": {leader: liveFile, files: map[string]string{mergeSHA: liveFile}, merge: mergeSHA,
			state: factoryv1.PromotionRecognized, lifted: hashOf(liveFile), follower: []string{heldFile, liveFile}},
		"the leader serves a later commit than the merge": {leader: later, files: map[string]string{mergeSHA: liveFile}, merge: mergeSHA,
			state: factoryv1.PromotionRecognized, lifted: hashOf(liveFile), follower: []string{heldFile, liveFile, later}},
		"an unread merged file waits": {leader: liveFile, merge: mergeSHA, state: factoryv1.PromotionOpen},
		"no merge commit waits":       {leader: liveFile, files: map[string]string{mergeSHA: liveFile}, state: factoryv1.PromotionOpen},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t)
			r.serve(t, tc.leader)
			r.intend(t)
			pr := mergedPR()
			pr.MergeCommitSHA = tc.merge
			if err := r.recognizer(&fakePRForge{pr: pr, files: tc.files}).RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			in, _ := r.intent()
			if in.State != tc.state || in.LiftedHash != tc.lifted {
				t.Fatalf("%+v", in)
			}
			if tc.state != factoryv1.PromotionRecognized {
				if len(r.metrics.got) != 0 {
					t.Fatalf("outcomes %q", r.metrics.got)
				}
				return
			}
			f := r.follower(t, tc.follower...)
			if len(f.watch.Demotions(heldRepo)) != 1 {
				t.Fatal("the follower did not demote the raise")
			}
			rec := f.recognizer(&fakePRForge{err: errors.New("a follower reads no pull request")})
			rec.Leader = func() bool { return false }
			if err := rec.RecognizeOnce(t.Context()); err != nil || len(f.watch.Demotions(heldRepo)) != 0 {
				t.Fatalf("the follower kept its demotion: %v %v", err, f.watch.Demotions(heldRepo))
			}
		})
	}
}

// Recognition is decided without touching the demotion: the leader lifts only once its write of
// recognized wins. A write lost to another writer, or failed, lifts nothing, counts nothing and
// says nothing; the demotion stays for the next pass.
func TestRecognizeLiftsOnlyAfterItsWriteWins(t *testing.T) {
	for name, tc := range map[string]struct {
		setup   func(r *heldRig)
		wantErr bool
	}{
		"a write lost to another writer": {setup: func(r *heldRig) {
			r.intents.beforePut = func(factoryv1.PromotionIntent) { r.intents.by[strings.ToLower(heldRepo)][0].PullRequest = 94 }
		}},
		"a failed write": {wantErr: true, setup: func(r *heldRig) {
			r.intents.putErrFor = func(factoryv1.PromotionIntent) error { return errors.New("apiserver: timeout") }
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			r.intend(t)
			r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
			tc.setup(r)
			f := &fakePRForge{pr: mergedPR()}
			if err := r.recognizer(f).RecognizeOnce(t.Context()); (err != nil) != tc.wantErr {
				t.Fatalf("err %v", err)
			}
			if in, _ := r.intent(); in.State != factoryv1.PromotionOpen || len(r.watch.Demotions(heldRepo)) != 1 ||
				len(r.metrics.got) != 0 || len(f.comments) != 0 {
				t.Fatalf("intent %+v demotions %v outcomes %q comments %q", in, r.watch.Demotions(heldRepo), r.metrics.got, f.comments)
			}
		})
	}
}

// A failed write is retried with the demoted file's hash even after an unrelated commit moved the
// served file on, so a follower that demoted the merged file lifts it.
func TestRecognizeRetriesWithTheDemotedFile(t *testing.T) {
	later := liveFile + "# an unrelated commit after the merge\n"
	r := newHeldRig(t, heldFile)
	r.intend(t)
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	failed := false
	r.intents.putErrFor = func(factoryv1.PromotionIntent) error {
		if failed {
			return nil
		}
		failed = true
		return errors.New("apiserver: timeout")
	}
	rec := r.recognizer(&fakePRForge{pr: mergedPR(), files: map[string]string{mergeSHA: liveFile}})
	if err := rec.RecognizeOnce(t.Context()); err == nil || len(r.watch.Demotions(heldRepo)) != 1 {
		t.Fatalf("err %v demotions %v", err, r.watch.Demotions(heldRepo))
	}
	r.watch.Observe(t.Context(), heldRepo, []byte(later))
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || in.LiftedHash != hashOf(liveFile) || len(r.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("%+v %v", in, r.watch.Demotions(heldRepo))
	}
	f := r.follower(t, heldFile, liveFile, later)
	frec := f.recognizer(&fakePRForge{})
	frec.Leader = func() bool { return false }
	if err := frec.RecognizeOnce(t.Context()); err != nil || len(f.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("the follower kept its demotion: %v %v", err, f.watch.Demotions(heldRepo))
	}
}

// A lift's pull request still open on its head is never recognised, whatever the watcher serves.
func TestRecognizeAnOpenLiftWaits(t *testing.T) {
	r := newHeldRig(t, liveFile)
	r.watch.Observe(t.Context(), heldRepo, []byte(looserFile))
	want, err := r.watch.DigestOf(heldRepo, []byte(looserFile), "docs-links")
	if err != nil {
		t.Fatal(err)
	}
	in := r.intend(t)
	in.Kind, in.Want = factoryv1.PromotionKindLift, want // the served class already hashes to want
	r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
	pr := mergedPR()
	pr.State, pr.MergedBy, pr.MergedAt, pr.MergeCommitSHA = "OPEN", "", time.Time{}, ""
	if err := r.recognizer(&fakePRForge{pr: pr, files: map[string]string{mergeSHA: looserFile}}).RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.intent(); got.State != factoryv1.PromotionOpen || len(r.watch.Demotions(heldRepo)) != 1 || len(r.metrics.got) != 0 {
		t.Fatalf("%+v %v %q", got, r.watch.Demotions(heldRepo), r.metrics.got)
	}
}

// A repository with no factory connection is said once per pass, at warn, as a count.
func TestRecognizeWarnsOncePerPassWithoutAConnection(t *testing.T) {
	for name, forgeFor := range map[string]func(string) (PRForge, bool){
		"no Forge":            nil,
		"Forge has no client": func(string) (PRForge, bool) { return nil, false },
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			r.intend(t)
			in := r.intend(t)
			in.Class = "revert"
			r.intents.by[strings.ToLower(heldRepo)] = append(r.intents.by[strings.ToLower(heldRepo)], in)
			var logs bytes.Buffer
			rec := r.recognizer(nil)
			rec.Forge, rec.Log = forgeFor, slog.New(slog.NewTextHandler(&logs, nil))
			if err := rec.RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(logs.String(), "level=WARN"); n != 1 || !strings.Contains(logs.String(), "repositories=1") {
				t.Fatalf("%d warnings:\n%s", n, logs.String())
			}
		})
	}
}

// A restart: the demotion seeded from status and the persisted intent lift after the first read.
func TestRecognizeAfterARestart(t *testing.T) {
	r := newHeldRig(t)
	r.watch.SeedDemotions(t.Context(), heldRepo, map[string]string{"docs-links": hashOf(liveFile)})
	r.intend(t)
	rec := r.recognizer(&fakePRForge{pr: mergedPR()})
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(r.watch.Demotions(heldRepo)) != 1 {
		t.Fatal("lifted before any read")
	}
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || len(r.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("%+v %v", in, r.watch.Demotions(heldRepo))
	}
}

// Each replica's watcher demotes on its own read: a follower lifts its demotion of the very file the
// leader recognised, reads no pull request, counts nothing, and keeps a later relaxation demoted.
func TestEveryReplicaReappliesARecognizedLift(t *testing.T) {
	r := newHeldRig(t, heldFile)
	in := r.intend(t)
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	f := &fakePRForge{err: errors.New("a follower reads no pull request")}
	rec := r.recognizer(f)
	rec.Leader = func() bool { return false }
	if err := rec.RecognizeOnce(t.Context()); err != nil || f.reads != 0 || len(r.watch.Demotions(heldRepo)) != 1 {
		t.Fatalf("a follower acted on an open intent: %v reads %d", err, f.reads)
	}
	in.State, in.LiftedHash, in.DecidedAt = factoryv1.PromotionRecognized, hashOf(liveFile), &metav1.Time{Time: heldNow}
	r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
	if err := rec.RecognizeOnce(t.Context()); err != nil || len(r.watch.Demotions(heldRepo)) != 0 || f.reads != 0 || len(r.metrics.got) != 0 {
		t.Fatalf("not re-applied: %v %v reads %d outcomes %q", err, r.watch.Demotions(heldRepo), f.reads, r.metrics.got)
	}
	r.watch.Observe(t.Context(), heldRepo, []byte(looserFile))
	if err := rec.RecognizeOnce(t.Context()); err != nil || len(r.watch.Demotions(heldRepo)) != 1 {
		t.Fatalf("a later relaxation was lifted: %v %v", err, r.watch.Demotions(heldRepo))
	}
}

// A recognised intent is no standing authorization: it lifts only a demotion first read within
// liftSettle of its decision, the window in which a follower reads the merged file. A file the
// default branch later returns to byte for byte (a tighten, then a revert) is a new hand edit and
// stays demoted, on the leader and on every follower.
func TestARecognizedLiftCoversOnlyReadsNearItsDecision(t *testing.T) {
	for name, tc := range map[string]struct {
		follower bool
		reads    []timedRead // after the decision at heldNow
		demoted  int
	}{
		"the leader keeps a byte-identical restore demoted": {
			reads: []timedRead{{time.Hour, heldFile}, {time.Hour + time.Minute, liveFile}}, demoted: 1},
		"a follower keeps a byte-identical restore demoted": {follower: true,
			reads: []timedRead{{0, heldFile}, {0, liveFile}, {time.Hour, heldFile}, {time.Hour + time.Minute, liveFile}}, demoted: 1},
		"a follower reading the merged file within the window lifts": {follower: true,
			reads: []timedRead{{0, heldFile}, {10 * time.Minute, liveFile}}},
		"a follower reading the merged file at the window's edge lifts": {follower: true,
			reads: []timedRead{{0, heldFile}, {liftSettle, liveFile}}},
		"a follower first reading the merged file past the window keeps it": {follower: true,
			reads: []timedRead{{0, heldFile}, {liftSettle + time.Second, liveFile}}, demoted: 1},
		// Lift once: a replica that already lifted for the decision never lifts again for it, even
		// for a restore inside the window.
		"the leader keeps a byte-identical restore within the window demoted": {
			reads: []timedRead{{5 * time.Minute, heldFile}, {6 * time.Minute, liveFile}}, demoted: 1},
		"a follower that lifted keeps a byte-identical restore within the window demoted": {follower: true,
			reads: []timedRead{{0, heldFile}, {time.Minute, liveFile}, {5 * time.Minute, heldFile}, {6 * time.Minute, liveFile}}, demoted: 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			r.intend(t)
			r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
			rec := r.recognizer(&fakePRForge{pr: mergedPR()}) // the leader, which keeps what it lifted
			if err := rec.RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || in.DecidedAt == nil || !in.DecidedAt.Time.Equal(heldNow) {
				t.Fatalf("%+v", in)
			}
			replica := r
			if tc.follower {
				replica = r.follower(t)
				rec = replica.recognizer(&fakePRForge{err: errors.New("a follower reads no pull request")})
				rec.Leader = func() bool { return false }
			}
			clock := heldNow
			replica.watch.Now = func() time.Time { return clock }
			rec.Now = func() time.Time { return clock }
			for _, rd := range tc.reads {
				clock = heldNow.Add(rd.after)
				replica.watch.Observe(t.Context(), heldRepo, []byte(rd.file))
				if err := rec.RecognizeOnce(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if got := len(replica.watch.Demotions(heldRepo)); got != tc.demoted {
				t.Fatalf("demotions %v, want %d", replica.watch.Demotions(heldRepo), tc.demoted)
			}
		})
	}
}

// A replica that restarts loses its lift-once memory: a fresh Recognizer remembers no lift. A
// byte-identical restore whose demotion it first reads past liftSettle after the decision still
// stays demoted, on the time window alone.
func TestARestartedReplicaKeepsALateRestoreDemoted(t *testing.T) {
	for name, follower := range map[string]bool{"the leader": false, "a follower that lifted": true} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			r.intend(t)
			r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
			if err := r.recognizer(&fakePRForge{pr: mergedPR()}).RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			replica, forge := r, &fakePRForge{pr: mergedPR()}
			if follower {
				replica, forge = r.follower(t, heldFile, liveFile), &fakePRForge{err: errors.New("a follower reads no pull request")}
				rec := replica.recognizer(forge)
				rec.Leader = func() bool { return false }
				if err := rec.RecognizeOnce(t.Context()); err != nil || len(replica.watch.Demotions(heldRepo)) != 0 {
					t.Fatalf("the follower did not lift: %v %v", err, replica.watch.Demotions(heldRepo))
				}
			}
			if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || len(replica.watch.Demotions(heldRepo)) != 0 {
				t.Fatalf("not lifted before the restart: %+v %v", in, replica.watch.Demotions(heldRepo))
			}
			restarted := replica.recognizer(forge) // the restart: no lift remembered
			restarted.Leader = func() bool { return !follower }
			if n := restarted.liftedCount(); n != 0 {
				t.Fatalf("a fresh recognizer remembers %d lifts", n)
			}
			clock := heldNow
			replica.watch.Now = func() time.Time { return clock }
			restarted.Now = func() time.Time { return clock }
			for _, rd := range []timedRead{{liftSettle + 30*time.Second, heldFile}, {liftSettle + time.Minute, liveFile}} {
				clock = heldNow.Add(rd.after)
				replica.watch.Observe(t.Context(), heldRepo, []byte(rd.file))
				if err := restarted.RecognizeOnce(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			d, ok := replica.watch.Demotions(heldRepo)["docs-links"]
			if !ok || d.Hash != hashOf(liveFile) || !d.FirstRead.After(heldNow.Add(liftSettle)) {
				t.Fatalf("the late restore was lifted: %v", replica.watch.Demotions(heldRepo))
			}
		})
	}
}

// A replica forgets what it lifted once the intent is gone or no longer recognised: the memory
// stays bounded by the recognised intents on status.
func TestReapplyForgetsLiftsOfGoneIntents(t *testing.T) {
	for name, gone := range map[string]func(r *heldRig){
		"the intent is dropped": func(r *heldRig) { r.intents.by[strings.ToLower(heldRepo)] = nil },
		"the intent is replaced by an open one": func(r *heldRig) {
			r.intents.by[strings.ToLower(heldRepo)][0].State = factoryv1.PromotionOpen
			r.intents.by[strings.ToLower(heldRepo)][0].PullRequest = 0
			r.intents.by[strings.ToLower(heldRepo)][0].OpenedAt = metav1.NewTime(heldNow)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			r.intend(t)
			r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
			rec := r.recognizer(&fakePRForge{pr: mergedPR()})
			if err := rec.RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if n := rec.liftedCount(); n != 1 {
				t.Fatalf("remembered %d lifts, want 1", n)
			}
			gone(r)
			if err := rec.RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if n := rec.liftedCount(); n != 0 {
				t.Fatalf("remembered %d lifts of a gone intent", n)
			}
		})
	}
}

// liftedCount is how many lifts r remembers.
func (r *Recognizer) liftedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.lifted)
}

// timedRead is a file a watcher reads some time after a decision.
type timedRead struct {
	after time.Duration
	file  string
}

// A replica lifts only its demotion of the file the leader named, even when the class it serves
// hashes to want: a recognised intent with no lifted file, or another file, lifts nothing.
func TestReapplyNeedsTheLiftedFile(t *testing.T) {
	decided := &metav1.Time{Time: heldNow}
	for name, tc := range map[string]struct {
		lifted  string
		decided *metav1.Time
	}{
		"no lifted file":      {decided: decided},
		"another lifted file": {lifted: hashOf(liveFile + "# another file\n"), decided: decided},
		"no decision time":    {lifted: hashOf(liveFile)},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			in := r.intend(t)
			r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
			in.State, in.LiftedHash, in.DecidedAt = factoryv1.PromotionRecognized, tc.lifted, tc.decided
			r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
			if err := r.recognizer(&fakePRForge{}).RecognizeOnce(t.Context()); err != nil || len(r.watch.Demotions(heldRepo)) != 1 {
				t.Fatalf("%v %v", err, r.watch.Demotions(heldRepo))
			}
		})
	}
}

// Start runs a pass at once and on each kick, until its context ends.
func TestRecognizerStartAndKick(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.intend(t)
	f := &fakePRForge{pr: mergedPR()}
	rec := r.recognizer(f)
	rec.Every = time.Hour
	passes := make(chan struct{}, 4)
	rec.Reports = reportFunc(func(ctx context.Context, repo string) (evidence.Report, error) {
		passes <- struct{}{}
		return r.s.Reports.Report(ctx, repo)
	})
	if rec.NeedLeaderElection() {
		t.Fatal("the recognizer must run on every replica")
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- rec.Start(ctx) }()
	<-passes
	rec.Kick()
	<-passes
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Both drops are conditional on the intent as the pass read it: a resume that records a pull
// request between the read and the drop keeps the intent, and nothing is counted.
func TestRecognizeDropsOnlyTheIntentItRead(t *testing.T) {
	for name, tc := range map[string]struct {
		before func(r *heldRig)
		pr     func(pr *forge.PR)
	}{
		"an orphan a resume just gave its pull request": {
			before: func(r *heldRig) { r.intents.by[strings.ToLower(heldRepo)][0].PullRequest = 0 }},
		"a closed pull request whose intent moved on": {pr: func(pr *forge.PR) { pr.State = "CLOSED" }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			r.intend(t)
			if tc.before != nil {
				tc.before(r)
			}
			pr := mergedPR()
			if tc.pr != nil {
				tc.pr(&pr)
			}
			r.intents.beforeDrop = func() { r.intents.by[strings.ToLower(heldRepo)][0].PullRequest = 94 }
			if err := r.recognizer(&fakePRForge{pr: pr}).RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if in, ok := r.intent(); !ok || in.PullRequest != 94 || in.State != factoryv1.PromotionOpen || len(r.metrics.got) != 0 {
				t.Fatalf("intent %+v (kept %v) outcomes %q", in, ok, r.metrics.got)
			}
		})
	}
}

// A merge is decided only on evidence computed after it: evidence read before the merge leaves the
// intent open, counts and says nothing, and asks for a read; a veto the later read finds is honoured.
func TestRecognizeNeedsEvidenceReadAfterTheMerge(t *testing.T) {
	for name, tc := range map[string]struct {
		later func(e *evidence.Evidence) // the evidence a read after the merge finds
		state string
		out   []string
	}{
		"a wrong call found only after the merge vetoes": {
			later: func(e *evidence.Evidence) { e.Clean, e.Wrong = 0, &evidence.WrongCall{PullRequest: 7} },
			state: factoryv1.PromotionVetoed, out: []string{"docs-links:vetoed"}},
		"a drill lost after the merge vetoes": {
			later: func(e *evidence.Evidence) { e.Drill, e.Blockers = evidence.DrillNone, []string{evidence.BlockNoDrill} },
			state: factoryv1.PromotionVetoed, out: []string{"docs-links:vetoed"}},
		"clean evidence after the merge recognises": {later: func(*evidence.Evidence) {},
			state: factoryv1.PromotionRecognized, out: []string{"docs-links:recognized"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			r.intend(t)
			r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
			pr := mergedPR()
			before := pr.MergedAt.Add(-time.Minute)
			r.report.EvidenceAt = &before
			f := &fakePRForge{pr: pr}
			reads := &fakeEvidenceReads{}
			rec := r.recognizer(f)
			rec.Evidence = reads
			for range 2 {
				if err := rec.RecognizeOnce(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if in, _ := r.intent(); in.State != factoryv1.PromotionOpen || len(r.metrics.got) != 0 || len(f.comments) != 0 ||
				len(r.watch.Demotions(heldRepo)) != 1 {
				t.Fatalf("decided on evidence read before the merge: %+v outcomes %q comments %q", in, r.metrics.got, f.comments)
			}
			if len(reads.since) == 0 || reads.since[0].Before(pr.MergedAt) {
				t.Fatalf("asked for evidence since %v, merged at %v", reads.since, pr.MergedAt)
			}
			after := heldNow
			r.report.EvidenceAt = &after
			tc.later(r.report.Classes[0].Evidence)
			if err := rec.RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if in, _ := r.intent(); in.State != tc.state || !slices.Equal(r.metrics.got, tc.out) {
				t.Fatalf("intent %+v outcomes %q", in, r.metrics.got)
			}
		})
	}
}

// Evidence read just before the merge, inside the clock skew allowed between the factory and
// GitHub, or a merge with no time, never decides.
func TestRecognizeNeverDecidesOnEvidenceAtTheMergeEdge(t *testing.T) {
	for name, tc := range map[string]struct {
		pr func(pr *forge.PR)
	}{
		"evidence read within the skew after the merge": {pr: func(pr *forge.PR) { pr.MergedAt = heldNow.Add(-clockSkew / 2) }},
		"a merge GitHub gives no time":                  {pr: func(pr *forge.PR) { pr.MergedAt = time.Time{} }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			r.intend(t)
			r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
			pr := mergedPR()
			tc.pr(&pr)
			if err := r.recognizer(&fakePRForge{pr: pr}).RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if in, _ := r.intent(); in.State != factoryv1.PromotionOpen || len(r.metrics.got) != 0 {
				t.Fatalf("%+v outcomes %q", in, r.metrics.got)
			}
		})
	}
}

// A good evidence read kicks a pass only for a repository the last pass left waiting on one, by
// any case of its name; once a pass decides the merge, a read no longer kicks.
func TestEvidenceReadKicksOnlyAWaitingRepository(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.intend(t)
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	pr := mergedPR()
	before := pr.MergedAt.Add(-time.Minute)
	r.report.EvidenceAt = &before
	rec := r.recognizer(&fakePRForge{pr: pr})
	rec.Evidence = &fakeEvidenceReads{}
	kicked := func() bool {
		rec.init()
		select {
		case <-rec.kick:
			return true
		default:
			return false
		}
	}
	rec.EvidenceRead(heldRepo)
	if kicked() {
		t.Fatal("a read kicked before any pass waited on it")
	}
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	rec.EvidenceRead("acme/other")
	if kicked() {
		t.Fatal("a read of another repository kicked")
	}
	rec.EvidenceRead(strings.ToUpper(heldRepo))
	if !kicked() {
		t.Fatal("a read of the repository the pass waits on did not kick")
	}
	after := heldNow
	r.report.EvidenceAt = &after
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized {
		t.Fatalf("intent %+v", in)
	}
	rec.EvidenceRead(heldRepo)
	if kicked() {
		t.Fatal("a read kicked once nothing waits on it")
	}
}

// A merge GitHub gives no time waits, but on no evidence read: no read can settle it, so a read of
// its repository kicks no pass.
func TestEvidenceReadIgnoresAMergeWithNoTime(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.intend(t)
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	pr := mergedPR()
	pr.MergedAt = time.Time{}
	reads := &fakeEvidenceReads{}
	rec := r.recognizer(&fakePRForge{pr: pr})
	rec.Evidence = reads
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	rec.EvidenceRead(heldRepo)
	rec.init()
	select {
	case <-rec.kick:
		t.Fatal("a read kicked a pass for a merge with no time")
	default:
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionOpen || len(reads.since) != 0 {
		t.Fatalf("intent %+v, reads asked %v", in, reads.since)
	}
}

// EvidenceRead runs on the evidence service's goroutines while a pass reads and resets the
// awaiting set: under -race, the two never touch it unguarded.
func TestEvidenceReadDuringAPass(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.intend(t)
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	pr := mergedPR()
	before := pr.MergedAt.Add(-time.Minute)
	r.report.EvidenceAt = &before
	rec := r.recognizer(&fakePRForge{pr: pr})
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					rec.EvidenceRead(strings.ToUpper(heldRepo))
				}
			}
		})
	}
	for range 20 {
		if err := rec.RecognizeOnce(t.Context()); err != nil {
			t.Error(err)
		}
	}
	close(stop)
	wg.Wait()
	rec.EvidenceRead(heldRepo)
	rec.init()
	select {
	case <-rec.kick:
	default:
		t.Fatal("the waiting repository's read did not kick after the passes")
	}
}

// M1: a merge left undecided for more than an hour is said at warn once per pass, with its
// repository, class, pull request and a reason code, so an intent that will never settle (an
// invalid file, evidence that never reads) is visible. Within the hour, it waits quietly.
func TestRecognizeWarnsOnAMergeLongUndecided(t *testing.T) {
	const invalidFile = "mergePolicies: [nope\n"
	for name, tc := range map[string]struct {
		merged time.Duration // before heldNow
		before func(t *testing.T, r *heldRig)
		warns  int
		reason string
	}{
		"an invalid file two hours after the merge": {merged: 2 * time.Hour, warns: 2, reason: "class_unresolved",
			before: func(t *testing.T, r *heldRig) { r.watch.Observe(t.Context(), heldRepo, []byte(invalidFile)) }},
		"no evidence read two hours after the merge": {merged: 2 * time.Hour, warns: 2, reason: "awaits_evidence",
			before: func(_ *testing.T, r *heldRig) {
				at := heldNow.Add(-3 * time.Hour)
				r.report.EvidenceAt = &at
			}},
		"an invalid file within the hour of the merge": {merged: 30 * time.Minute,
			before: func(t *testing.T, r *heldRig) { r.watch.Observe(t.Context(), heldRepo, []byte(invalidFile)) }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			r.intend(t)
			tc.before(t, r)
			pr := mergedPR()
			pr.MergedAt = heldNow.Add(-tc.merged)
			var logs bytes.Buffer
			rec := r.recognizer(&fakePRForge{pr: pr})
			rec.Log = slog.New(slog.NewTextHandler(&logs, nil))
			for range 2 {
				if err := rec.RecognizeOnce(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if in, _ := r.intent(); in.State != factoryv1.PromotionOpen {
				t.Fatalf("decided: %+v", in)
			}
			out := logs.String()
			if n := strings.Count(out, "level=WARN"); n != tc.warns {
				t.Fatalf("%d warnings, want %d:\n%s", n, tc.warns, out)
			}
			if tc.warns > 0 {
				for _, want := range []string{"reason=" + tc.reason, "pr=93", "class=docs-links", "repository=" + heldRepo} {
					if !strings.Contains(out, want) {
						t.Fatalf("no %q in:\n%s", want, out)
					}
				}
			}
			if strings.Contains(out, prText) {
				t.Fatalf("pull request text leaked:\n%s", out)
			}
		})
	}
}
