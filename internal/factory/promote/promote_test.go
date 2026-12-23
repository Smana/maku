// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/meaning"
)

type fakeGit struct {
	raw, blob     string
	onBranch      string // the manifest a promotion branch left behind holds; none exists when empty
	branches      []string
	updated       []byte
	updateBlob    string
	open          []forge.PRSummary
	pr            forge.PR
	createBase    string
	createHead    string
	createTitle   string
	createBody    string
	draft         bool
	labels        []string
	revertOf      forge.RevertOf
	fileCallCount int
}

// baseCommit is the GitOps branch's head in every case.
const baseCommit = "0123456789abcdef0123456789abcdef01234567"

func (f *fakeGit) ResolveRef(context.Context, string) (string, error) { return baseCommit, nil }
func (f *fakeGit) BranchFile(_ context.Context, _, ref string) (string, string, bool, error) {
	f.fileCallCount++
	if ref != baseCommit {
		return f.onBranch, "blob-branch", true, nil
	}
	return f.raw, f.blob, true, nil
}
func (f *fakeGit) CreateBranchAt(_ context.Context, branch, sha string) error {
	if f.onBranch != "" {
		return forge.ErrBranchExists
	}
	f.branches = append(f.branches, branch+"@"+sha)
	return nil
}
func (f *fakeGit) UpdateFile(_ context.Context, _, _, _ string, content []byte, blob string) error {
	f.updated, f.updateBlob = content, blob
	return nil
}
func (f *fakeGit) CreatePR(_ context.Context, base, head, title, body string, draft bool) (forge.PR, error) {
	f.createBase, f.createHead, f.createTitle, f.createBody, f.draft = base, head, title, body, draft
	return forge.PR{Number: 91, URL: "https://github.com/Smana/ai-native-ref/pull/91"}, nil
}
func (f *fakeGit) CreateBranch(context.Context, string, string) error          { return nil }
func (f *fakeGit) PullRequestForBranch(context.Context, string) (int, error)   { return 0, nil }
func (f *fakeGit) OpenPullRequests(context.Context) ([]forge.PRSummary, error) { return f.open, nil }
func (f *fakeGit) PullRequest(_ context.Context, _ int) (forge.PR, error) {
	if f.pr.URL == "" {
		f.pr.URL = "https://github.com/Smana/ai-native-ref/pull/91"
	}
	return f.pr, nil
}
func (f *fakeGit) RevertPR(_ context.Context, of forge.RevertOf) (forge.Revert, error) {
	f.revertOf = of
	return forge.Revert{Number: 92, URL: "https://github.com/Smana/ai-native-ref/pull/92"}, nil
}
func (f *fakeGit) LabelHistory(context.Context, int, string) ([]forge.LabelEvent, error) {
	return nil, nil
}

func (f *fakeGit) RemoveLabel(context.Context, int, string) error { return nil }

func (f *fakeGit) AddLabels(_ context.Context, _ int, labels ...string) error {
	f.labels = append(f.labels, labels...)
	return nil
}

type reportFunc func(context.Context, string) (evidence.Report, error)

func (f reportFunc) Report(ctx context.Context, repository string) (evidence.Report, error) {
	return f(ctx, repository)
}

const manifest = `apiVersion: maku.ogenki.io/v1alpha1
kind: Repository
metadata:
  name: ai-native-ref
spec:
  repository: Smana/ai-native-ref
  mergePolicies:
    - name: docs
      mode: shadow
`

func promotionRig(mode string) (*Service, *fakeGit) {
	at := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	cfg := &config.Config{GitOps: json.RawMessage(`{"repository":"Smana/ai-native-ref","path":"factory/repository-ai-native-ref.yaml"}`),
		Repositories: []config.Repository{{Name: "Smana/ai-native-ref", Merge: config.Merge{MergerLogin: "ogenki-agent-merger[bot]"},
			Classes: map[string]config.Class{"docs": {Shadow: true, AllowedFiles: []string{`^.+\.md$`}, MaxPatchFiles: 5}}}}}
	git := &fakeGit{raw: manifest, blob: "blob1"}
	return &Service{Cfg: config.NewLive(cfg), Git: func(string) (PolicyGit, bool) { return git, true },
		Merger: func(string) (Reverter, bool) { return git, true }, Reports: reportFunc(func(context.Context, string) (evidence.Report, error) {
			return evidence.Report{Repository: "Smana/ai-native-ref", EvidenceAt: &at, Classes: []evidence.ClassReport{{
				Class: "docs", Mode: mode, Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: evidence.DrillPassed,
					Counted: []int{42, 43}, Wrong: &evidence.WrongCall{PullRequest: 12, Kind: evidence.WrongReverted}},
				Proposal: &evidence.Proposal{Path: "factory/repository-ai-native-ref.yaml", Line: 8, File: manifest},
			}}}, nil
		})}, git
}

func TestOpenPromotesOneLineWithItsEvidence(t *testing.T) {
	s, git := promotionRig("shadow")
	got, err := s.Open(t.Context(), "Smana/ai-native-ref", "docs", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.PullRequest != 91 || got.Branch != "factory/promote-Smana-ai-native-ref-docs-0123456" ||
		!slices.Equal(git.branches, []string{got.Branch + "@" + baseCommit}) || git.updateBlob != "blob1" {
		t.Fatalf("%+v %+v", got, git)
	}
	if strings.Contains(string(git.updated), "repository: Smana/ai-native-ref\n  mergePolicies:\n    - name: docs\n      mode: shadow") ||
		!strings.Contains(string(git.updated), "name: docs\n      mode: live") || git.createBase != "main" || git.draft {
		t.Fatalf("unexpected manifest or PR: %s %+v", git.updated, git)
	}
	// Correctness signals CS7: the body says what the policy will merge and what checks it, and
	// names the judge of every count.
	// W1: the sentence is meaning.Build's, for the binding the pull request turns live.
	in, _ := meaning.For(s.Cfg.Current().RepositoryFor("Smana/ai-native-ref"), "docs", meaning.InForce)
	in.Mode = config.ModeLive
	for _, want := range []string{"Once merged: " + meaning.Build(in).Text, "**Meaning checked by** nothing: this is prose", "20 agreed decisions (minimum 20) since the wrong call on #12 (its merge was reverted)",
		"rollback drill done", "Agreed decisions:", "/pull/42", "/pull/43", "never merges it"} {
		if !strings.Contains(git.createBody, want) {
			t.Errorf("body lacks %q:\n%s", want, git.createBody)
		}
	}
	for _, old := range []string{"clean", "bad outcome"} {
		if strings.Contains(git.createBody, old) {
			t.Errorf("body says %q:\n%s", old, git.createBody)
		}
	}
}

// Only an open pull request is answered again: one a maintainer closed is over, and the next request
// opens another, on the branch it left behind when the base has not moved since.
func TestOpenReusesAnOpenPromotionOnly(t *testing.T) {
	live := strings.Replace(manifest, "mode: shadow", "mode: live", 1)
	const branch = "factory/promote-Smana-ai-native-ref-docs"
	for _, tc := range []struct {
		name     string
		open     forge.PRSummary
		onBranch string
		opens    bool
		blob     string // the blob the write replaced; none is written when empty
	}{
		{name: "open on this base", open: forge.PRSummary{Number: 91, HeadRef: branch + "-0123456", BaseRef: "main"}},
		{name: "open on an older base", open: forge.PRSummary{Number: 91, HeadRef: branch + "-fedcba9", BaseRef: "main"}},
		{name: "opened before branches carried the base", open: forge.PRSummary{Number: 91, HeadRef: branch, BaseRef: "main"}},
		{name: "another policy's is open", open: forge.PRSummary{Number: 7, HeadRef: branch + "-links-0123456", BaseRef: "main"}, opens: true, blob: "blob1"},
		{name: "open into another branch", open: forge.PRSummary{Number: 7, HeadRef: branch + "-0123456", BaseRef: "release"}, opens: true, blob: "blob1"},
		{name: "a fork's is open", open: forge.PRSummary{Number: 7, HeadRef: branch + "-0123456", BaseRef: "main", CrossRepository: true}, opens: true, blob: "blob1"},
		{name: "closed, the branch kept", onBranch: live, opens: true},
		{name: "closed, the branch kept without the change", onBranch: manifest, opens: true, blob: "blob-branch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, git := promotionRig("shadow")
			git.open, git.onBranch = []forge.PRSummary{tc.open}, tc.onBranch
			got, err := s.Open(t.Context(), "Smana/ai-native-ref", "docs", 0)
			if err != nil || got.PullRequest != 91 || (git.createTitle != "") != tc.opens || git.updateBlob != tc.blob {
				t.Fatalf("%+v %v: opened %q, wrote over %q", got, err, git.createTitle, git.updateBlob)
			}
			if tc.opens && git.createHead != branch+"-0123456" {
				t.Fatalf("opened from %q", git.createHead)
			}
		})
	}
}

// The command is pasted in a shell, and the body holds backticks and a person's words.
func TestOpenWithoutGitOpsPrintsAShellSafeCommand(t *testing.T) {
	s, _ := promotionRig("shadow")
	s.Cfg = config.NewLive(&config.Config{})
	got, err := s.Open(t.Context(), "Smana/ai-native-ref", "docs", 0)
	if err != nil {
		t.Fatal(err)
	}
	// gh is a function that prints its arguments: nothing leaves this machine.
	out, err := exec.CommandContext(t.Context(), "bash", "-c", "gh() { printf '%s\\n' \"$@\"; }; "+got.Command).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, want := range []string{"pr\ncreate\n", "\nfactory/promote-Smana-ai-native-ref-docs\n", "`mode: shadow`", "20 agreed decisions"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("pasted in bash, the command loses %q:\n%s", want, out)
		}
	}
}

func TestStatusReadsThePRAndServedMode(t *testing.T) {
	s, git := promotionRig("live")
	s.Reports = reportFunc(func(context.Context, string) (evidence.Report, error) {
		return evidence.Report{Repository: "Smana/ai-native-ref", Classes: []evidence.ClassReport{{Class: "docs", Mode: "live"}}}, nil
	})
	git.pr.State = "CLOSED"
	got, err := s.Status(t.Context(), "Smana/ai-native-ref", "docs", 91)
	if err != nil || got.PullRequestState != "CLOSED" || got.ServedMode != "live" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestDrillOpensAndLabelsARevert(t *testing.T) {
	s, git := promotionRig("live")
	git.pr = forge.PR{Number: 42, NodeID: "PR_42", State: "MERGED", Title: "docs: change"}
	got, err := s.Drill(t.Context(), "Smana/ai-native-ref", 42)
	if err != nil || got.Number != 92 || git.revertOf.Number != 42 || len(git.labels) != 1 || git.labels[0] != "factory/drill" {
		t.Fatalf("%+v %+v %+v", got, git, err)
	}
}

// factoryApp is the factory App's connection when the merger is a separate App: it reads pull
// requests, and GitHub refuses it a revert, which needs contents: write.
type factoryApp struct{ fakeGit }

func (*factoryApp) RevertPR(context.Context, forge.RevertOf) (forge.Revert, error) {
	return forge.Revert{}, errors.New("open a revert: Resource not accessible by integration")
}

// The gcp-0 drill: a pull request a maintainer merged, on a repository without merge.autoRevert,
// with a separate merger App. The factory App reads it; the merger opens and labels the revert. The
// drill once opened the revert with the factory App, which GitHub refuses, and answered a bare 503.
func TestDrillOfAMaintainersMergeRevertsThroughTheMerger(t *testing.T) {
	s, _ := promotionRig("shadow")
	app := &factoryApp{fakeGit{pr: forge.PR{Number: 505, NodeID: "PR_505", State: "MERGED", Title: "docs: link", MergedBy: "Smana"}}}
	merger := &fakeGit{}
	s.Git = func(string) (PolicyGit, bool) { return app, true }
	s.Merger = func(string) (Reverter, bool) { return merger, true }
	got, err := s.Drill(t.Context(), "Smana/ai-native-ref", 505)
	if err != nil || got.Number != 92 || merger.revertOf.Number != 505 || merger.revertOf.NodeID != "PR_505" ||
		!slices.Equal(merger.labels, []string{"factory/drill"}) || merger.revertOf.By != "ogenki-agent-merger[bot]" {
		t.Fatalf("%+v %v merger=%+v", got, err, merger)
	}
}

// maintainersWord is the factory App's connection as a wrong call's reason is posted, and the merger's
// as it labels: log is their writes in order, and fail names the one that is refused.
type maintainersWord struct {
	*fakeGit
	bodies, log []string
	fail        string
	history     []forge.LabelEvent
}

func (w *maintainersWord) LabelHistory(context.Context, int, string) ([]forge.LabelEvent, error) {
	if w.fail == "history" {
		return nil, errors.New("502")
	}
	return w.history, nil
}

func (w *maintainersWord) RemoveLabel(_ context.Context, _ int, label string) error {
	w.log = append(w.log, "unlabel "+label)
	return nil
}

func (w *maintainersWord) RecentComments(context.Context, int) ([]forge.Comment, error) {
	var out []forge.Comment
	for _, b := range w.bodies {
		out = append(out, forge.Comment{Author: "ogenki-agent-factory[bot]", Body: b})
	}
	return out, nil
}

func (w *maintainersWord) Comment(_ context.Context, _ int, body string) error {
	if w.fail == "comment" {
		return errors.New("502")
	}
	w.bodies, w.log = append(w.bodies, body), append(w.log, "comment")
	return nil
}

func (w *maintainersWord) AddLabels(_ context.Context, _ int, labels ...string) error {
	if w.fail == "label" {
		return errors.New("502")
	}
	w.log = append(w.log, "label "+strings.Join(labels, ","))
	return nil
}

func wrongRig(pr forge.PR) (*Service, *maintainersWord) {
	s, git := promotionRig("live")
	s.Cfg.Current().FactoryLogin = "ogenki-agent-factory[bot]"
	git.pr = pr
	word := &maintainersWord{fakeGit: git}
	s.Now = time.Now
	s.Cfg.Current().Repositories[0].Maintainers = []string{"smana", "bob"}
	s.CanWrite = func(_ context.Context, _, login string) (bool, error) {
		if word.fail == "write check" {
			return false, errors.New("502")
		}
		return login != "bob", nil // bob has lost write access
	}
	s.Comments = func(string) (Commenter, bool) { return word, true }
	s.Merger = func(string) (Reverter, bool) { return word, true }
	return s, word
}

// CS6: the merger adds factory/wrong, then the factory App says the reason, also on an audit that was
// closed. An open pull request, and a closed one Maku never asked about, are refused.
func TestWrongLabelsTheMergeThenSaysTheReason(t *testing.T) {
	for name, tc := range map[string]struct {
		pr   forge.PR
		want error
	}{
		"a merge":                   {forge.PR{Number: 41, State: "MERGED", Labels: []string{"factory/auto-merged:docs"}}, nil},
		"a closed audit":            {forge.PR{Number: 41, State: "CLOSED", Labels: []string{"factory/audit:docs"}}, nil},
		"an open audit":             {forge.PR{Number: 41, State: "OPEN", Labels: []string{"factory/audit:docs"}}, ErrNotMerged},
		"closed, not asked":         {forge.PR{Number: 41, State: "CLOSED"}, ErrNotMerged},
		"a label spelled otherwise": {forge.PR{Number: 41, State: "CLOSED", Labels: []string{"Factory/audit:Docs"}}, nil},
		"a forged audit":            {forge.PR{Number: 41, State: "CLOSED", Labels: []string{"factory/audit:nope"}}, ErrNotMerged},
	} {
		t.Run(name, func(t *testing.T) {
			s, word := wrongRig(tc.pr)
			if _, err := s.Wrong(t.Context(), "Smana/ai-native-ref", 41, "It names the wrong flag."); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				if len(word.log) != 0 {
					t.Fatalf("a refusal wrote %q", word.log)
				}
				return
			}
			if !slices.Equal(word.log, []string{"label factory/wrong", "comment"}) || !strings.Contains(word.bodies[0], "Reason: It names the wrong flag.") ||
				!strings.Contains(word.bodies[0], "scope=pr-41 event=wrong-reason-41-") {
				t.Fatalf("%q %q", word.log, word.bodies)
			}
		})
	}
	s, _ := promotionRig("live")
	if _, err := s.Wrong(t.Context(), "Smana/ai-native-ref", 41, "x"); !errors.Is(err, ErrNoConnection) {
		t.Fatalf("no factory App: %v", err)
	}
}

// CS6: no reason without its label, and a retry after either refusal says the reason once.
func TestARetriedWrongCallSaysTheReasonOnce(t *testing.T) {
	for _, refused := range []string{"label", "comment"} {
		s, word := wrongRig(forge.PR{Number: 41, State: "MERGED"})
		word.fail = refused
		if _, err := s.Wrong(t.Context(), "Smana/ai-native-ref", 41, "r"); err == nil || len(word.bodies) != 0 {
			t.Fatalf("%s refused: %v %q", refused, err, word.bodies)
		}
		word.fail = ""
		for range 2 {
			if _, err := s.Wrong(t.Context(), "Smana/ai-native-ref", 41, "r"); err != nil {
				t.Fatal(err)
			}
		}
		if len(word.bodies) != 1 {
			t.Fatalf("after a refused %s: %q", refused, word.bodies)
		}
	}
}

func TestDrillRefusalsAreNamed(t *testing.T) {
	s, git := promotionRig("shadow")
	git.pr = forge.PR{Number: 7, State: "OPEN"}
	if _, err := s.Drill(t.Context(), "Smana/ai-native-ref", 7); !errors.Is(err, ErrNotMerged) {
		t.Fatalf("open PR: %v", err)
	}
	if _, err := s.Drill(t.Context(), "Smana/other", 7); !errors.Is(err, ErrUnknownRepository) {
		t.Fatalf("unknown repository: %v", err)
	}
	s.Merger = func(string) (Reverter, bool) { return nil, false }
	if _, err := s.Drill(t.Context(), "Smana/ai-native-ref", 7); !errors.Is(err, ErrNoMerger) {
		t.Fatalf("no merger: %v", err)
	}
}

func TestOpenRefusesBelowTheThreshold(t *testing.T) {
	for _, minimum := range []int{21, -1} {
		s, git := promotionRig("shadow")
		if _, err := s.Open(t.Context(), "Smana/ai-native-ref", "docs", minimum); err == nil || git.updated != nil || git.createTitle != "" {
			t.Fatalf("minimum %d bypassed eligibility: %v %+v", minimum, err, git)
		}
	}
}

// A binding the factory would refuse live opens no promotion, whatever its counts.
func TestOpenRefusesABindingRefusedLive(t *testing.T) {
	s, git := promotionRig("shadow")
	read := s.Reports
	s.Reports = reportFunc(func(ctx context.Context, repository string) (evidence.Report, error) {
		rep, err := read.Report(ctx, repository)
		rep.Classes[0].Evidence.Refusal = "class docs: a live semver-patch policy needs a rendered proof"
		return rep, err
	})
	_, err := s.Open(t.Context(), "Smana/ai-native-ref", "docs", 0)
	var ne *NotEligibleError
	if !errors.As(err, &ne) || !slices.Equal(ne.Blockers, []string{evidence.BlockLiveRefused}) || !strings.Contains(err.Error(), "needs a rendered proof") || len(git.branches) != 0 {
		t.Fatalf("%v %v %v", err, ne, git.branches)
	}
}

// CS6: success means the call counts: a label that does not stand is taken off and put again, a
// standing one is left alone, and what cannot be read writes nothing.
func TestAWrongCallThatSucceedsCounts(t *testing.T) {
	at := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	added := func(actor string) []forge.LabelEvent {
		return []forge.LabelEvent{{Actor: actor, Label: "factory/wrong", At: at}}
	}
	again := []string{"unlabel factory/wrong", "label factory/wrong", "comment"}
	for name, tc := range map[string]struct {
		history []forge.LabelEvent
		fail    string
		log     []string
	}{
		"a stranger's label":        {added("mallory"), "", again},
		"its author lost access":    {added("bob"), "", again},
		"a standing call":           {added("smana"), "", []string{"label factory/wrong", "comment"}},
		"an unreadable history":     {nil, "history", nil},
		"an unreadable write check": {added("smana"), "write check", nil},
	} {
		t.Run(name, func(t *testing.T) {
			s, word := wrongRig(forge.PR{Number: 41, State: "MERGED", Labels: []string{"factory/wrong"}})
			word.history, word.fail = tc.history, tc.fail
			_, err := s.Wrong(t.Context(), "Smana/ai-native-ref", 41, "r")
			if (err != nil) != (tc.log == nil) || !slices.Equal(word.log, tc.log) {
				t.Fatal(err, word.log)
			}
		})
	}
}

// CS6: a call whose reason was not posted says so, and a later reason is said too.
func TestAWrongCallsReason(t *testing.T) {
	s, word := wrongRig(forge.PR{Number: 41, State: "MERGED"})
	word.fail = "comment"
	if _, err := s.Wrong(t.Context(), "Smana/ai-native-ref", 41, "first"); !errors.Is(err, ErrReasonNotPosted) {
		t.Fatal(err)
	}
	word.fail = ""
	for _, reason := range []string{"first", "first", "second"} {
		if _, err := s.Wrong(t.Context(), "Smana/ai-native-ref", 41, reason); err != nil {
			t.Fatal(err)
		}
	}
	if len(word.bodies) != 2 || !strings.Contains(word.bodies[1], "Reason: second") {
		t.Fatalf("%q", word.bodies)
	}
}
