// SPDX-License-Identifier: Apache-2.0

package promote

import (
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
	pr         forge.PR
	created    int
}

func (f *fakeRepoGit) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
	return forge.RepositoryInfo{FullName: heldRepo, DefaultBranch: "main"}, nil
}
func (f *fakeRepoGit) DefaultBranchHead(context.Context) (string, error) { return f.head, nil }
func (f *fakeRepoGit) BranchFile(_ context.Context, path, ref string) (string, string, bool, error) {
	if path != evidence.PolicyPath || ref != f.head {
		return "", "", false, nil
	}
	return f.file, f.blob, true, nil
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
	*f.steps = append(*f.steps, "commit "+path)
	return testHead, nil
}
func (f *fakeRepoGit) CreatePR(_ context.Context, base, head, _, body string, _ bool) (forge.PR, error) {
	f.created++
	f.base, f.body = base, body
	*f.steps = append(*f.steps, "pr "+head)
	return forge.PR{Number: 93, URL: "https://github.com/Smana/ai-native-ref/pull/93", State: "OPEN", HeadSHA: testHead}, nil
}
func (f *fakeRepoGit) PullRequestForBranchInto(context.Context, string, string) (int, error) {
	return 0, nil
}
func (f *fakeRepoGit) PullRequest(_ context.Context, n int) (forge.PR, error) {
	pr := f.pr
	pr.Number = n
	return pr, nil
}

type fakeIntents struct {
	steps *[]string
	none  bool // no Repository object names the repository
	// putErr fails every PutPromotion: the Repository object vanished between read and write.
	putErr error
	by     map[string][]factoryv1.PromotionIntent
}

func (f *fakeIntents) Promotions(_ context.Context, repo string) ([]factoryv1.PromotionIntent, bool, error) {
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
func (f *fakeIntents) PutPromotion(_ context.Context, repo string, p factoryv1.PromotionIntent) error {
	if f.putErr != nil {
		return f.putErr
	}
	key := strings.ToLower(repo)
	*f.steps = append(*f.steps, fmt.Sprintf("intent %s pr=%d", p.State, p.PullRequest))
	ps := f.by[key]
	if i := slices.IndexFunc(ps, func(x factoryv1.PromotionIntent) bool { return x.Class == p.Class }); i >= 0 {
		ps[i] = p
	} else {
		ps = append(ps, p)
	}
	f.by[key] = ps
	return nil
}
func (f *fakeIntents) DropPromotion(_ context.Context, repo, class string) error {
	key := strings.ToLower(repo)
	f.by[key] = slices.DeleteFunc(f.by[key], func(x factoryv1.PromotionIntent) bool { return x.Class == class })
	return nil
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
		report: &evidence.Report{Repository: heldRepo, DefaultBranch: "main", Minimum: 20, EvidenceAt: &at, Classes: []evidence.ClassReport{{
			Class: "docs-links", Source: "repository", Mode: config.ModeShadow,
			Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: evidence.DrillPassed},
			Proposal: &evidence.Proposal{Path: evidence.PolicyPath, Line: 4}}}}}
	r.s = &Service{Cfg: cfg, Watch: w, Intents: r.intents, Metrics: r.metrics, Now: func() time.Time { return heldNow },
		Reports: reportFunc(func(context.Context, string) (evidence.Report, error) { return *r.report, nil }),
		Writer:  func(string) (RepoGit, string, bool) { return r.git, "ogenki-agent-merger[bot]", true }}
	return r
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
		"refuses while the open PR's head moved": {
			mutate: func(t *testing.T, r *heldRig) {
				r.intend(t)
				r.git.pr = forge.PR{State: "OPEN", HeadSHA: otherHead}
			}, want: ErrPromotionOpen},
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
	live := newHeldRig(t, liveFile) // a first read compares with nothing: served live
	live.git.pr = forge.PR{State: "MERGED"}
	if got, _ := live.s.Status(t.Context(), heldRepo, "docs-links", 93); got.ServedMode != config.ModeLive || got.Intent != "" {
		t.Fatalf("%+v", got)
	}
}
