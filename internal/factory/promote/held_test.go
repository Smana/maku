// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/factory/statuswriter"
)

const (
	heldRepo  = "Smana/ai-native-ref"
	baseSHA   = "ba5e000000000000000000000000000000000000"
	testHead  = "c0ffee0000000000000000000000000000000000"
	otherHead = "deadbeef00000000000000000000000000000000"
	heldFile  = `factory: aws-0
mergePolicies:
  - name: docs-links
    mode: shadow
    maxModifiedLines: 10
  - name: revert
    mode: shadow
`
)

var (
	heldNow  = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	liveFile = strings.Replace(heldFile, "    mode: shadow\n    maxModifiedLines: 10", "    mode: live\n    maxModifiedLines: 10", 1)
)

type nopWatchMetrics struct{}

func (nopWatchMetrics) PolicyLoadError(context.Context, string, string)      {}
func (nopWatchMetrics) PolicyDivergence(context.Context, string, int)        {}
func (nopWatchMetrics) ForgetPolicyDivergence(string)                        {}
func (nopWatchMetrics) PolicyChange(context.Context, string, string, string) {}
func (nopWatchMetrics) PolicyDemoted(context.Context, string, string, bool)  {}

// fakeRepoGit is the writer App's connection; steps records the writes in order, shared with
// fakeIntents, so a test reads the order of commit, intent and pull request (RP12).
type fakeRepoGit struct {
	steps      *[]string
	file, blob string
	head       string
	branchErr  error
	committed  []byte
	commitBlob string
	base, body string
	name       string // the policy file's name on the repository, the old one unless set
	pr         forge.PR
	created    int
	// refs serves the policy file at commits other than head: CommitFile adds the one it writes.
	refs map[string]string
	// createErr fails CreatePR; existing is the open pull request PullRequestForBranchInto finds.
	createErr error
	existing  int
	// onCreate runs inside CreatePR: what a concurrent request or the recognizer does meanwhile.
	onCreate func()
}

func (f *fakeRepoGit) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
	return forge.RepositoryInfo{FullName: heldRepo, DefaultBranch: "main"}, nil
}
func (f *fakeRepoGit) DefaultBranchHead(context.Context) (string, error) { return f.head, nil }
func (f *fakeRepoGit) BranchFile(_ context.Context, path, ref string) (string, string, bool, error) {
	if path != cmp.Or(f.name, repopath.OldFile) {
		return "", "", false, nil
	}
	if ref == f.head {
		return f.file, f.blob, true, nil
	}
	if c, ok := f.refs[ref]; ok {
		return c, "blob-" + short(ref), true, nil
	}
	return "", "", false, nil
}
func (f *fakeRepoGit) CreateBranchAt(_ context.Context, branch, sha string) error {
	if f.branchErr != nil {
		return f.branchErr
	}
	*f.steps = append(*f.steps, "branch "+branch+"@"+sha[:7])
	return nil
}
func (f *fakeRepoGit) CommitFile(_ context.Context, path, _, _ string, content []byte, blob string) (string, error) {
	f.committed, f.commitBlob = content, blob
	if f.refs == nil {
		f.refs = map[string]string{}
	}
	f.refs[testHead] = string(content)
	*f.steps = append(*f.steps, "commit "+path)
	return testHead, nil
}
func (f *fakeRepoGit) CreatePR(_ context.Context, base, head, _, body string, _ bool) (forge.PR, error) {
	if f.onCreate != nil {
		f.onCreate()
	}
	if f.createErr != nil {
		f.body = body
		return forge.PR{}, f.createErr
	}
	f.created++
	f.base, f.body = base, body
	*f.steps = append(*f.steps, "pr "+head)
	return forge.PR{Number: 93, URL: "https://github.com/Smana/ai-native-ref/pull/93", State: "OPEN", HeadSHA: testHead}, nil
}
func (f *fakeRepoGit) PullRequestForBranchInto(context.Context, string, string) (int, error) {
	return f.existing, nil
}
func (f *fakeRepoGit) PullRequest(_ context.Context, n int) (forge.PR, error) {
	pr := f.pr
	pr.Number = n
	return pr, nil
}

type fakeIntents struct {
	steps *[]string
	none  bool // no Repository object names the repository
	// putErr fails every PutPromotionIf: the Repository object vanished between read and write.
	putErr error
	// readErr fails every Promotions: the status read is unavailable.
	readErr error
	// beforePut runs inside a put before its predicate: another writer, between promote's read and
	// the write's re-read.
	beforePut func(p factoryv1.PromotionIntent)
	// putErrFor fails the puts it answers an error for: an object that vanished before that write.
	putErrFor func(p factoryv1.PromotionIntent) error
	// beforeDrop runs inside a drop before its predicate: another writer, between the recognizer's
	// read and the drop's re-read.
	beforeDrop func()
	by         map[string][]factoryv1.PromotionIntent
}

func (f *fakeIntents) Promotions(_ context.Context, repo string) ([]factoryv1.PromotionIntent, bool, error) {
	if f.readErr != nil {
		return nil, false, f.readErr
	}
	if f.none {
		return nil, false, nil
	}
	return slices.Clone(f.by[strings.ToLower(repo)]), true, nil
}
func (f *fakeIntents) AllPromotions(context.Context) (map[string][]factoryv1.PromotionIntent, error) {
	out := map[string][]factoryv1.PromotionIntent{}
	for k, v := range f.by {
		out[k] = slices.Clone(v)
	}
	return out, nil
}

// PutPromotionIf is statuswriter's compare-and-set: ok decides on the intent as the write reads it.
func (f *fakeIntents) PutPromotionIf(_ context.Context, repo string, p factoryv1.PromotionIntent, ok func(*factoryv1.PromotionIntent) bool) (bool, error) {
	if f.putErr != nil {
		return false, f.putErr
	}
	if f.putErrFor != nil {
		if err := f.putErrFor(p); err != nil {
			return false, err
		}
	}
	if f.beforePut != nil {
		f.beforePut(p)
	}
	key := strings.ToLower(repo)
	ps := f.by[key]
	i := slices.IndexFunc(ps, func(x factoryv1.PromotionIntent) bool { return x.Class == p.Class })
	var old *factoryv1.PromotionIntent
	if i >= 0 {
		stored := ps[i]
		old = &stored
	}
	if !ok(old) {
		return false, nil
	}
	*f.steps = append(*f.steps, fmt.Sprintf("intent %s pr=%d", p.State, p.PullRequest))
	if i >= 0 {
		ps[i] = p
	} else {
		ps = append(ps, p)
	}
	f.by[key] = ps
	return true, nil
}

// DropPromotionIf is statuswriter's conditional drop: ok decides on the intent as the drop reads it.
func (f *fakeIntents) DropPromotionIf(_ context.Context, repo, class string, ok func(*factoryv1.PromotionIntent) bool) (bool, error) {
	if f.beforeDrop != nil {
		f.beforeDrop()
	}
	key := strings.ToLower(repo)
	i := slices.IndexFunc(f.by[key], func(x factoryv1.PromotionIntent) bool { return x.Class == class })
	if i < 0 {
		return false, nil
	}
	stored := f.by[key][i]
	if !ok(&stored) {
		return false, nil
	}
	f.by[key] = slices.Delete(f.by[key], i, i+1)
	return true, nil
}

type fakeOutcomes struct{ got []string }

func (f *fakeOutcomes) PolicyPromotion(_ context.Context, _, class, outcome string) {
	f.got = append(f.got, class+":"+outcome)
}

func heldConfig() *config.Config {
	return &config.Config{FactoryLogin: "ogenki-agent-factory[bot]",
		HarnessProfiles:  map[string]config.HarnessProfile{"plain": {}},
		Policies:         map[string]config.ServedPolicy{"docs-links": {Generation: 1}, "revert": {Generation: 1}},
		PolicyManagement: config.PolicyManagement{Stage: config.StageManage},
		Repositories: []config.Repository{{Name: heldRepo, Maintainers: []string{"Smana"}, ClassAuthority: config.ClassAuthorityRepository,
			Merge: config.Merge{PolicyBot: new(true), MergerLogin: "ogenki-agent-merger[bot]"}}}}
}

// heldRig is a repository under classAuthority: repository, its watcher having read files in
// order, an eligible shadow docs-links, and the merger App as writer.
type heldRig struct {
	s       *Service
	git     *fakeRepoGit
	intents *fakeIntents
	watch   *mergepolicy.Watch
	metrics *fakeOutcomes
	steps   *[]string
	report  *evidence.Report
}

func newHeldRig(t *testing.T, files ...string) *heldRig {
	t.Helper()
	cfg := heldConfig()
	w := &mergepolicy.Watch{Cfg: cfg, Metrics: nopWatchMetrics{}, Now: func() time.Time { return heldNow }, Stale: 15 * time.Minute}
	cfg.SetClassSource(w.Classes)
	for _, f := range files {
		w.Observe(t.Context(), heldRepo, []byte(f))
	}
	steps := &[]string{}
	at := heldNow
	r := &heldRig{watch: w, steps: steps, metrics: &fakeOutcomes{},
		git:     &fakeRepoGit{steps: steps, file: heldFile, blob: "blob1", head: baseSHA},
		intents: &fakeIntents{steps: steps, by: map[string][]factoryv1.PromotionIntent{}},
		report: &evidence.Report{Repository: heldRepo, FilePath: repopath.OldFile, DefaultBranch: "main", Minimum: 20, EvidenceAt: &at, Classes: []evidence.ClassReport{{
			Class: "docs-links", Source: "repository", Mode: config.ModeShadow,
			Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: evidence.DrillPassed},
			Proposal: &evidence.Proposal{Path: repopath.OldFile, Line: 4}}}}}
	r.s = &Service{Cfg: cfg, Watch: w, Intents: r.intents, Metrics: r.metrics, Now: func() time.Time { return heldNow },
		Reports: reportFunc(func(context.Context, string) (evidence.Report, error) { return *r.report, nil }),
		Writer:  func(string) (RepoGit, string, bool) { return r.git, "ogenki-agent-merger[bot]", true }}
	if len(files) > 0 {
		r.report.EvidenceFileHash = hashOf(files[len(files)-1]) // the evidence read the watcher's last file
	}
	return r
}

// serve makes file, the watcher's next read, served live as it is: the version Repository.status
// says was served live before this process started.
func (r *heldRig) serve(t *testing.T, file string) {
	t.Helper()
	want, err := r.watch.DigestOf(heldRepo, []byte(file), "docs-links")
	if err != nil {
		t.Fatal(err)
	}
	r.watch.SeedLive(heldRepo, nil, map[string]string{"docs-links": want})
	r.watch.Observe(t.Context(), heldRepo, []byte(file))
	r.report.EvidenceFileHash = hashOf(file)
	if classes, _ := r.watch.Classes(heldRepo); !classes["docs-links"].Live {
		t.Fatalf("not served live: %+v", r.watch.Demotions(heldRepo))
	}
}

// intend records an open raise of docs-links as Open would have: pull request 93, the head the
// factory wrote, and liveFile's docs-links as want.
func (r *heldRig) intend(t *testing.T) factoryv1.PromotionIntent {
	t.Helper()
	want, err := r.watch.DigestOf(heldRepo, []byte(liveFile), "docs-links")
	if err != nil {
		t.Fatal(err)
	}
	in := factoryv1.PromotionIntent{Class: "docs-links", Kind: factoryv1.PromotionKindRaise, PullRequest: 93,
		Branch: "factory/promote-docs-links-ba5e000", Head: testHead, Want: want, OpenedBy: "ogenki-agent-merger[bot]",
		Threshold: 20, OpenedAt: metav1.NewTime(heldNow.Add(-2 * time.Hour)), State: factoryv1.PromotionOpen}
	r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
	return in
}

func (r *heldRig) intent() (factoryv1.PromotionIntent, bool) {
	ps := r.intents.by[strings.ToLower(heldRepo)]
	if len(ps) == 0 {
		return factoryv1.PromotionIntent{}, false
	}
	return ps[0], true
}

func TestOpenOnRepositoryHeldClass(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(t *testing.T, r *heldRig)
		want   error
		check  func(t *testing.T, r *heldRig, got Result)
	}{
		"opens a one-line PR on the default branch as the writer App, the intent before the PR": {
			check: func(t *testing.T, r *heldRig, got Result) {
				steps := []string{"branch factory/promote-docs-links-ba5e000@ba5e000", "commit .github/agent-factory.yaml",
					"intent open pr=0", "pr factory/promote-docs-links-ba5e000", "intent open pr=93"}
				if !slices.Equal(*r.steps, steps) {
					t.Fatalf("steps %q, want %q", *r.steps, steps)
				}
				if got.PullRequest != 93 || got.Command != "" || got.Kind != factoryv1.PromotionKindRaise || got.Head != testHead || r.git.base != "main" {
					t.Fatalf("%+v", got)
				}
				if string(r.git.committed) != liveFile || r.git.commitBlob != "blob1" {
					t.Fatalf("committed %q", r.git.committed)
				}
				in, _ := r.intent()
				want, _ := r.watch.DigestOf(heldRepo, []byte(liveFile), "docs-links")
				if in.Head != testHead || in.Want != want || in.OpenedBy != "ogenki-agent-merger[bot]" || in.RequestedBy != "human:291" ||
					in.Threshold != 20 || in.Kind != factoryv1.PromotionKindRaise || !in.OpenedAt.Time.Equal(heldNow) {
					t.Fatalf("intent %+v", in)
				}
				for _, w := range []string{"Merge this pull request unchanged. Maku recognises the commit `c0ffee0`",
					"Only `.github/agent-factory.yaml` line 4 changes, from `mode: shadow` to `mode: live`.", "never merges it"} {
					if !strings.Contains(r.git.body, w) {
						t.Errorf("body lacks %q:\n%s", w, r.git.body)
					}
				}
				if !slices.Equal(r.metrics.got, []string{"docs-links:opened"}) {
					t.Fatalf("outcomes %q", r.metrics.got)
				}
			},
		},
		"refuses an ineligible class": {
			mutate: func(_ *testing.T, r *heldRig) { r.report.Classes[0].Evidence.Clean = 12 }, want: ErrNotEligible},
		"refuses a class that is not in shadow": {
			mutate: func(_ *testing.T, r *heldRig) { r.report.Classes[0].Mode = config.ModeLive }, want: ErrNotPromotable},
		"refuses policy_moving when the read file is not the watcher's snapshot": {
			mutate: func(_ *testing.T, r *heldRig) {
				r.git.file = strings.Replace(heldFile, "name: revert\n", "name: revert   # edited\n", 1)
			}, want: ErrPolicyMoving},
		"refuses policy_moving when the evidence was read against an older file": {
			mutate: func(_ *testing.T, r *heldRig) { r.report.EvidenceFileHash = hashOf(liveFile) }, want: ErrPolicyMoving},
		"refuses policy_moving before the evidence's first read": {
			mutate: func(_ *testing.T, r *heldRig) { r.report.EvidenceFileHash = "" }, want: ErrPolicyMoving},
		"refuses no_write_connection and prints no command": {
			mutate: func(_ *testing.T, r *heldRig) {
				r.s.Writer = func(string) (RepoGit, string, bool) { return nil, "", false }
			},
			want: ErrNoWriteConnection},
		"refuses without a Repository object to record the intent": {
			mutate: func(_ *testing.T, r *heldRig) { r.intents.none = true }, want: ErrNoRepositoryObject},
		"refuses no_repository_object when the object vanishes before the intent is written": {
			mutate: func(_ *testing.T, r *heldRig) {
				r.intents.putErr = fmt.Errorf("update status: %w", statuswriter.ErrNoRepositoryObject)
			}, want: ErrNoRepositoryObject},
		"refuses a leftover branch": {
			mutate: func(_ *testing.T, r *heldRig) { r.git.branchErr = forge.ErrBranchExists }, want: ErrPromotionBranch},
		"returns the open PR while its head matches": {
			mutate: func(t *testing.T, r *heldRig) {
				r.intend(t)
				r.git.pr = forge.PR{State: "OPEN", HeadSHA: testHead, URL: "https://github.com/Smana/ai-native-ref/pull/93"}
			},
			check: func(t *testing.T, r *heldRig, got Result) {
				if got.PullRequest != 93 || got.PullRequestURL == "" || got.Head != testHead || r.git.created != 0 || len(*r.steps) != 0 {
					t.Fatalf("%+v steps %q", got, *r.steps)
				}
			},
		},
		"refuses a resume as superseded while the recorded PR's head moved": {
			mutate: func(t *testing.T, r *heldRig) {
				r.intend(t)
				r.git.pr = forge.PR{State: "OPEN", HeadSHA: otherHead}
			}, want: ErrPromotionSuperseded},
		"refuses a resume as superseded once the recorded PR is closed": {
			mutate: func(t *testing.T, r *heldRig) {
				r.intend(t)
				r.git.pr = forge.PR{State: "CLOSED", HeadSHA: testHead}
			}, want: ErrPromotionSuperseded},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			if tc.mutate != nil {
				tc.mutate(t, r)
			}
			got, err := r.s.OpenFor(t.Context(), Request{Repository: heldRepo, Class: "docs-links", RequestedBy: "human:291"})
			if tc.want != nil {
				if !errors.Is(err, tc.want) || got.Command != "" || r.git.created != 0 {
					t.Fatalf("err %v (want %v), result %+v, PRs %d", err, tc.want, got, r.git.created)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, r, got)
		})
	}
}

func (r *heldRig) open(t *testing.T) (Result, error) {
	t.Helper()
	return r.s.OpenFor(t.Context(), Request{Repository: heldRepo, Class: "docs-links", RequestedBy: "human:291"})
}

// pending is intend's intent before its pull request: a call cut short between intent and PR.
func (r *heldRig) pending(t *testing.T) {
	t.Helper()
	in := r.intend(t)
	in.PullRequest = 0
	r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
	r.git.refs = map[string]string{testHead: liveFile}
}

// The RP12 recovery paths: each leaves the class in shadow until one pull request, whose head is
// the commit the factory wrote, is recorded on the intent and counted once.
func TestOpenRecoversOnRepositoryHeldClass(t *testing.T) {
	recorded := func(t *testing.T, r *heldRig, pr int, state string) {
		t.Helper()
		if in, ok := r.intent(); !ok || in.PullRequest != pr || in.State != state || in.Head != testHead {
			t.Fatalf("intent %+v (want pr=%d state=%s)", in, pr, state)
		}
	}
	for name, tc := range map[string]struct {
		setup func(t *testing.T, r *heldRig)
		check func(t *testing.T, r *heldRig, got Result, err error)
	}{
		"reads back a pull request an earlier call opened, while its head is the intent's": {
			setup: func(_ *testing.T, r *heldRig) {
				r.git.createErr, r.git.existing = forge.ErrPRExists, 93
				r.git.pr = forge.PR{State: "OPEN", HeadSHA: testHead, URL: "https://github.com/Smana/ai-native-ref/pull/93"}
			},
			check: func(t *testing.T, r *heldRig, got Result, err error) {
				if err != nil || got.PullRequest != 93 || got.Head != testHead {
					t.Fatalf("%+v %v", got, err)
				}
				recorded(t, r, 93, factoryv1.PromotionOpen)
				if !slices.Equal(r.metrics.got, []string{"docs-links:opened"}) {
					t.Fatalf("outcomes %q", r.metrics.got)
				}
			},
		},
		"refuses a pull request read back whose head moved as superseded, recording and counting nothing": {
			setup: func(_ *testing.T, r *heldRig) {
				r.git.createErr, r.git.existing = forge.ErrPRExists, 93
				r.git.pr = forge.PR{State: "OPEN", HeadSHA: otherHead} // a push to factory/promote-*
			},
			check: func(t *testing.T, r *heldRig, got Result, err error) {
				if !errors.Is(err, ErrPromotionSuperseded) || got.PullRequest != 0 || len(r.metrics.got) != 0 {
					t.Fatalf("%+v %v outcomes %q", got, err, r.metrics.got)
				}
				recorded(t, r, 0, factoryv1.PromotionOpen)
			},
		},
		"refuses a pull request read back that is closed as superseded": {
			setup: func(_ *testing.T, r *heldRig) {
				r.git.createErr, r.git.existing = forge.ErrPRExists, 93
				r.git.pr = forge.PR{State: "CLOSED", HeadSHA: testHead}
			},
			check: func(t *testing.T, r *heldRig, _ Result, err error) {
				if !errors.Is(err, ErrPromotionSuperseded) || len(r.metrics.got) != 0 {
					t.Fatalf("%v outcomes %q", err, r.metrics.got)
				}
				recorded(t, r, 0, factoryv1.PromotionOpen)
			},
		},
		"resumes an intent with no pull request, citing the committed file's line": {
			setup: func(t *testing.T, r *heldRig) {
				r.pending(t)
				r.report.Classes[0].Proposal.Line = 9 // the report's line is not the commit's
			},
			check: func(t *testing.T, r *heldRig, got Result, err error) {
				if err != nil || got.PullRequest != 93 || got.Proposal.Line != 4 || r.git.created != 1 {
					t.Fatalf("%+v %v", got, err)
				}
				if !strings.Contains(r.git.body, "Only `.github/agent-factory.yaml` line 4 changes") {
					t.Fatalf("body:\n%s", r.git.body)
				}
				recorded(t, r, 93, factoryv1.PromotionOpen)
				if !slices.Equal(r.metrics.got, []string{"docs-links:opened"}) {
					t.Fatalf("outcomes %q", r.metrics.got)
				}
			},
		},
		"resumes without a line when the committed file cannot be read, never line 0": {
			setup: func(t *testing.T, r *heldRig) {
				r.pending(t)
				r.git.refs = nil
				r.report.Classes[0].Proposal = nil
			},
			check: func(t *testing.T, r *heldRig, got Result, err error) {
				if err != nil || got.PullRequest != 93 {
					t.Fatalf("%+v %v", got, err)
				}
				if strings.Contains(r.git.body, "line 0") || !strings.Contains(r.git.body, "Only `.github/agent-factory.yaml` changes") {
					t.Fatalf("body:\n%s", r.git.body)
				}
			},
		},
		"a stale resume never reopens an intent the recognizer moved on": {
			setup: func(t *testing.T, r *heldRig) {
				r.pending(t)
				r.git.onCreate = func() { r.intents.by[strings.ToLower(heldRepo)][0].State = factoryv1.PromotionChanged }
			},
			check: func(t *testing.T, r *heldRig, _ Result, err error) {
				if !errors.Is(err, ErrPromotionSuperseded) || len(r.metrics.got) != 0 {
					t.Fatalf("%v outcomes %q", err, r.metrics.got)
				}
				recorded(t, r, 0, factoryv1.PromotionChanged)
			},
		},
		"the recognizer moving the intent on inside the write is never overwritten": {
			setup: func(t *testing.T, r *heldRig) {
				r.pending(t)
				r.intents.beforePut = func(p factoryv1.PromotionIntent) {
					if p.PullRequest != 0 { // after promote read the intent open, before the write re-reads it
						r.intents.by[strings.ToLower(heldRepo)][0].State = factoryv1.PromotionChanged
					}
				}
			},
			check: func(t *testing.T, r *heldRig, _ Result, err error) {
				if !errors.Is(err, ErrPromotionSuperseded) || len(r.metrics.got) != 0 {
					t.Fatalf("%v outcomes %q", err, r.metrics.got)
				}
				recorded(t, r, 0, factoryv1.PromotionChanged)
			},
		},
		"refuses no_repository_object when the object vanishes before the pull request is recorded": {
			setup: func(_ *testing.T, r *heldRig) {
				r.intents.putErrFor = func(p factoryv1.PromotionIntent) error {
					if p.PullRequest == 0 {
						return nil
					}
					return fmt.Errorf("update status: %w", statuswriter.ErrNoRepositoryObject)
				}
			},
			check: func(t *testing.T, r *heldRig, _ Result, err error) {
				if !errors.Is(err, ErrNoRepositoryObject) || len(r.metrics.got) != 0 {
					t.Fatalf("%v outcomes %q", err, r.metrics.got)
				}
				recorded(t, r, 0, factoryv1.PromotionOpen)
			},
		},
		"a concurrent open that records its intent first wins, and this one is refused as superseded": {
			setup: func(_ *testing.T, r *heldRig) {
				r.intents.beforePut = func(p factoryv1.PromotionIntent) {
					if p.PullRequest == 0 && len(r.intents.by[strings.ToLower(heldRepo)]) == 0 { // between the read and this write
						r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{{Class: "docs-links",
							Kind: factoryv1.PromotionKindRaise, Branch: "factory/promote-docs-links-0000000", Head: otherHead,
							OpenedBy: "ogenki-agent-merger[bot]", State: factoryv1.PromotionOpen}}
					}
				}
			},
			check: func(t *testing.T, r *heldRig, _ Result, err error) {
				if !errors.Is(err, ErrPromotionSuperseded) || r.git.created != 0 || len(r.metrics.got) != 0 {
					t.Fatalf("%v PRs %d outcomes %q", err, r.git.created, r.metrics.got)
				}
				if in, _ := r.intent(); in.Head != otherHead || in.State != factoryv1.PromotionOpen || len(r.intents.by[strings.ToLower(heldRepo)]) != 1 {
					t.Fatalf("the other open intent was not kept: %+v", r.intents.by)
				}
			},
		},
		"an earlier intent that is no longer open is replaced by a fresh open": {
			setup: func(t *testing.T, r *heldRig) {
				in := r.intend(t)
				in.State, in.Head = factoryv1.PromotionChanged, otherHead
				r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
			},
			check: func(t *testing.T, r *heldRig, got Result, err error) {
				if err != nil || got.PullRequest != 93 {
					t.Fatalf("%+v %v", got, err)
				}
				recorded(t, r, 93, factoryv1.PromotionOpen)
			},
		},
		"two concurrent resumes count opened once": {
			setup: func(t *testing.T, r *heldRig) {
				r.pending(t)
				// the other resume records the same pull request while this one opens it
				r.git.onCreate = func() { r.intents.by[strings.ToLower(heldRepo)][0].PullRequest = 93 }
			},
			check: func(t *testing.T, r *heldRig, got Result, err error) {
				if err != nil || got.PullRequest != 93 || len(r.metrics.got) != 0 {
					t.Fatalf("%+v %v outcomes %q", got, err, r.metrics.got)
				}
				recorded(t, r, 93, factoryv1.PromotionOpen)
			},
		},
		"a failed CreatePR leaves the intent without a pull request, and the next request opens it": {
			setup: func(t *testing.T, r *heldRig) {
				r.git.createErr = errors.New("github: 502")
				if _, err := r.open(t); err == nil {
					t.Fatal("a failed CreatePR answered no error")
				}
				recorded(t, r, 0, factoryv1.PromotionOpen)
				r.git.createErr = nil
			},
			check: func(t *testing.T, r *heldRig, got Result, err error) {
				if err != nil || got.PullRequest != 93 || got.Proposal.Line != 4 || r.git.created != 1 {
					t.Fatalf("%+v %v", got, err)
				}
				recorded(t, r, 93, factoryv1.PromotionOpen)
				if !slices.Equal(r.metrics.got, []string{"docs-links:opened"}) {
					t.Fatalf("outcomes %q", r.metrics.got)
				}
			},
		},
		"a failed intent read refuses before any write": {
			setup: func(_ *testing.T, r *heldRig) { r.intents.readErr = errors.New("apiserver: timeout") },
			check: func(t *testing.T, r *heldRig, _ Result, err error) {
				if err == nil || errors.Is(err, ErrNoRepositoryObject) || len(*r.steps) != 0 || len(r.metrics.got) != 0 {
					t.Fatalf("%v steps %q", err, *r.steps)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			tc.setup(t, r)
			got, err := r.open(t)
			tc.check(t, r, got, err)
		})
	}
}

// An ineligible class is refused with its blockers, as the broker names them, and the refusal is
// still ErrNotEligible; an over-long requester is refused, never cut.
func TestOpenRefusalsCarryTheirReasons(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate   func(r *heldRig)
		blockers []string
	}{
		"below the minimum": {mutate: func(r *heldRig) { r.report.Classes[0].Evidence.Clean = 12 }, blockers: []string{evidence.BlockBelowMinimum}},
		"a restarted count and no drill": {
			mutate: func(r *heldRig) {
				r.report.Classes[0].Evidence.Clean, r.report.Classes[0].Evidence.Drill = 0, evidence.DrillNone
			},
			blockers: []string{evidence.BlockBelowMinimum, evidence.BlockNoDrill},
		},
		"a history that may hide a wrong call": {mutate: func(r *heldRig) { r.report.Classes[0].Evidence.Unread = []int{9} }, blockers: []string{evidence.BlockUnread}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			tc.mutate(r)
			_, err := r.open(t)
			var ne *NotEligibleError
			if !errors.Is(err, ErrNotEligible) || !errors.As(err, &ne) || !slices.Equal(ne.Blockers, tc.blockers) || len(*r.steps) != 0 {
				t.Fatalf("%v %+v steps %q", err, ne, *r.steps)
			}
		})
	}
	// The CRD's maxLength counts characters, not bytes.
	for name, tc := range map[string]struct {
		by   string
		want error
	}{
		"64 characters of 2 bytes each are kept": {by: strings.Repeat("é", 64)},
		"65 ASCII characters are refused":        {by: strings.Repeat("h", 65), want: ErrRequesterTooLong},
		"65 characters of 2 bytes are refused":   {by: strings.Repeat("é", 65), want: ErrRequesterTooLong},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			_, err := r.s.OpenFor(t.Context(), Request{Repository: heldRepo, Class: "docs-links", RequestedBy: tc.by})
			if tc.want != nil {
				if !errors.Is(err, tc.want) || len(*r.steps) != 0 {
					t.Fatalf("%v steps %q", err, *r.steps)
				}
				return
			}
			if in, _ := r.intent(); err != nil || in.RequestedBy != tc.by {
				t.Fatalf("%v intent %+v", err, in)
			}
		})
	}
}

// RP9: a central repository writes no intent and never asks for the repository's writer.
func TestOpenCentralPathUnchanged(t *testing.T) {
	s, git := promotionRig("shadow")
	steps := &[]string{}
	s.Intents = &fakeIntents{steps: steps, by: map[string][]factoryv1.PromotionIntent{}}
	s.Writer = func(string) (RepoGit, string, bool) {
		t.Error("the central path asked for the repository's writer")
		return nil, "", false
	}
	if _, err := s.Open(t.Context(), "Smana/ai-native-ref", "docs", 0); err != nil {
		t.Fatal(err)
	}
	if len(*steps) != 0 || !strings.Contains(string(git.updated), "name: docs\n      mode: live") {
		t.Fatalf("steps %q manifest %s", *steps, git.updated)
	}
}

// Status of a repository-held promotion reads the pull request and the intent's state, and the
// mode the watcher serves: a merged raise reads shadow until its demotion is lifted.
func TestStatusOnRepositoryHeldClass(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.intend(t)
	r.git.pr = forge.PR{State: "MERGED", HeadSHA: testHead}
	if got, err := r.s.Status(t.Context(), heldRepo, "docs-links", 93); err != nil || got.PullRequestState != "MERGED" ||
		got.ServedMode != config.ModeShadow || got.Intent != factoryv1.PromotionOpen {
		t.Fatalf("%+v %v", got, err)
	}
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile)) // the merged raise, demoted on read
	if got, _ := r.s.Status(t.Context(), heldRepo, "docs-links", 93); got.ServedMode != config.ModeShadow {
		t.Fatalf("a demoted class reads %+v", got)
	}
	live := newHeldRig(t)
	live.serve(t, liveFile)
	live.git.pr = forge.PR{State: "MERGED"}
	if got, _ := live.s.Status(t.Context(), heldRepo, "docs-links", 93); got.ServedMode != config.ModeLive || got.Intent != "" {
		t.Fatalf("%+v", got)
	}
}

// RP7: a demoted class's promotion annotates only its mode line, names the relaxation it serves
// live, and its want is the served class: a comment changes nothing the gate reads.
func TestOpenLiftsADemotedClass(t *testing.T) {
	r := newHeldRig(t, liveFile, looserFile) // the meant relaxation, demoted on read
	d, ok := r.watch.Demotions(heldRepo)["docs-links"]
	if !ok {
		t.Fatal("not demoted")
	}
	r.git.file = looserFile
	r.report.Classes[0].Reason = "relaxed"
	got, err := r.s.OpenFor(t.Context(), Request{Repository: heldRepo, Class: "docs-links", RequestedBy: "human:291"})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(looserFile, "    mode: live\n", "    mode: live  # maku: live over relaxation "+d.Hash[:12]+"\n", 1)
	if string(r.git.committed) != want || got.Kind != factoryv1.PromotionKindLift {
		t.Fatalf("%+v\n%s", got, r.git.committed)
	}
	in, _ := r.intent()
	digest, _ := r.watch.DigestOf(heldRepo, []byte(looserFile), "docs-links")
	if in.Kind != factoryv1.PromotionKindLift || in.Want != digest || in.DemotedHash != d.Hash {
		t.Fatalf("%+v", in)
	}
	for _, w := range []string{strings.Join(d.Why, "; "), "Merge this pull request unchanged", "line 4"} {
		if !strings.Contains(r.git.body, w) {
			t.Errorf("body lacks %q:\n%s", w, r.git.body)
		}
	}
	if strings.Contains(r.git.body, "from `mode: shadow` to `mode: live`") {
		t.Errorf("a lift's body says it raises:\n%s", r.git.body)
	}
}

// A refusal on evidence read against an older file asks for one fresh read, so a retry soon after
// is decided on it; no reader is fine, and a refusal for another reason or an open asks none.
func TestOpenOnStaleEvidenceAsksForARead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(r *heldRig)
		want   error
		reads  int
	}{
		{name: "evidence read against an older file asks for one read", want: ErrPolicyMoving, reads: 1,
			mutate: func(r *heldRig) { r.report.EvidenceFileHash = hashOf(liveFile) }},
		{name: "a file the watcher has not read asks for none", want: ErrPolicyMoving,
			mutate: func(r *heldRig) { r.git.file = liveFile }},
		{name: "an open asks for none", mutate: func(*heldRig) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			reads := &fakeEvidenceReads{}
			r.s.Evidence = reads
			tc.mutate(r)
			if _, err := r.open(t); !errors.Is(err, tc.want) && (tc.want != nil || err != nil) {
				t.Fatalf("err %v (want %v)", err, tc.want)
			}
			if len(reads.since) != tc.reads || (tc.reads > 0 && !reads.since[0].Equal(heldNow)) {
				t.Fatalf("reads %v, want %d at %s", reads.since, tc.reads, heldNow)
			}
		})
	}
}

// stickyDemotions is a watcher that still holds demotions a read has since lifted: the report and
// the watcher one read apart.
type stickyDemotions struct {
	PolicyWatch
	held map[string]mergepolicy.Demotion
}

func (w stickyDemotions) Demotions(string) map[string]mergepolicy.Demotion { return w.held }

// A lift keeps every guard a raise has: the watcher must hold the demotion the report names and the
// evidence must be read against the file decided on (policy_moving otherwise), a line ProposeLift
// refuses is not promotable, and a lift resumed after a cut-short call still reads as a lift, naming
// the relaxation only while the demotion it was opened against still holds.
func TestOpenLiftGuards(t *testing.T) {
	annotate := func(t *testing.T, r *heldRig) string {
		t.Helper()
		d := r.watch.Demotions(heldRepo)["docs-links"]
		out, _, err := evidence.ProposeLift([]byte(looserFile), "docs-links", d.Hash)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	// resumable records a lift cut short before its pull request, opened against demoted.
	resumable := func(t *testing.T, r *heldRig, demoted string) {
		t.Helper()
		r.git.file = looserFile
		annotated := annotate(t, r)
		in := r.intend(t)
		in.Kind, in.PullRequest, in.DemotedHash = factoryv1.PromotionKindLift, 0, demoted
		r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
		r.git.refs = map[string]string{testHead: annotated}
	}
	for _, tc := range []struct {
		name  string
		read  []string
		setup func(t *testing.T, r *heldRig)
		want  error
		check func(t *testing.T, r *heldRig, got Result)
	}{
		{
			name: "refuses policy_moving when the watcher holds no demotion of the class",
			setup: func(t *testing.T, r *heldRig) {
				r.serve(t, looserFile)
				r.git.file = looserFile
			},
			want: ErrPolicyMoving,
		},
		{
			name: "refuses policy_moving when the evidence was read against the file before the relaxation",
			read: []string{liveFile, looserFile},
			setup: func(_ *testing.T, r *heldRig) {
				r.git.file = looserFile
				r.report.EvidenceFileHash = hashOf(liveFile)
			},
			want: ErrPolicyMoving,
		},
		{
			name: "refuses a line already annotated as not promotable",
			read: []string{liveFile, looserFile},
			setup: func(t *testing.T, r *heldRig) {
				annotated := annotate(t, r)
				r.watch.Observe(t.Context(), heldRepo, []byte(annotated))
				if _, ok := r.watch.Demotions(heldRepo)["docs-links"]; !ok {
					t.Fatal("the annotation lifted the demotion")
				}
				r.git.file, r.report.EvidenceFileHash = annotated, hashOf(annotated)
			},
			want: ErrNotPromotable,
		},
		{
			name: "refuses a line that reads shadow again while the demotion still holds as not promotable",
			read: []string{liveFile, looserFile},
			setup: func(t *testing.T, r *heldRig) {
				held := r.watch.Demotions(heldRepo)
				r.watch.Observe(t.Context(), heldRepo, []byte(heldFile))
				r.s.Watch = stickyDemotions{PolicyWatch: r.watch, held: held}
				r.git.file, r.report.EvidenceFileHash = heldFile, hashOf(heldFile)
			},
			want: ErrNotPromotable,
		},
		{
			name:  "resumes a lift with no pull request as a lift",
			read:  []string{liveFile, looserFile},
			setup: func(t *testing.T, r *heldRig) { resumable(t, r, hashOf(looserFile)) },
			check: func(t *testing.T, r *heldRig, got Result) {
				d := r.watch.Demotions(heldRepo)["docs-links"]
				if got.PullRequest != 93 || got.Kind != factoryv1.PromotionKindLift || got.Proposal.Line != 4 {
					t.Fatalf("%+v", got)
				}
				if !strings.Contains(r.git.body, "Only the comment of `.github/agent-factory.yaml` line 4 changes") ||
					!strings.Contains(r.git.body, strings.Join(d.Why, "; ")) {
					t.Fatalf("body:\n%s", r.git.body)
				}
				if in, _ := r.intent(); in.Kind != factoryv1.PromotionKindLift || in.PullRequest != 93 || in.DemotedHash != hashOf(looserFile) {
					t.Fatalf("intent %+v", in)
				}
			},
		},
		{
			name:  "resumes a lift whose demotion moved on without naming the newer relaxation",
			read:  []string{liveFile, looserFile},
			setup: func(t *testing.T, r *heldRig) { resumable(t, r, hashOf(liveFile)) },
			check: func(t *testing.T, r *heldRig, got Result) {
				d := r.watch.Demotions(heldRepo)["docs-links"]
				if got.PullRequest != 93 || got.Kind != factoryv1.PromotionKindLift {
					t.Fatalf("%+v", got)
				}
				if !strings.Contains(r.git.body, "Only the comment of `.github/agent-factory.yaml` line 4 changes") ||
					strings.Contains(r.git.body, strings.Join(d.Why, "; ")) {
					t.Fatalf("body:\n%s", r.git.body)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHeldRig(t, tc.read...)
			r.report.Classes[0].Reason = "relaxed"
			tc.setup(t, r)
			got, err := r.open(t)
			if tc.want != nil {
				if !errors.Is(err, tc.want) || r.git.created != 0 || len(*r.steps) != 0 {
					t.Fatalf("err %v (want %v), steps %q", err, tc.want, *r.steps)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, r, got)
		})
	}
}
