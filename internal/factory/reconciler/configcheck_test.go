// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/redact"
)

const (
	ccBaseSHA = "1111111111111111111111111111111111111111"
	ccHeadSHA = "2222222222222222222222222222222222222222"
	ccHead2   = "3333333333333333333333333333333333333333"
)

type configCheckCounter struct {
	mu     sync.Mutex
	counts map[string]int
}

func (c *configCheckCounter) ConfigCheck(_ context.Context, outcome string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counts == nil {
		c.counts = map[string]int{}
	}
	c.counts[outcome]++
}

func (c *configCheckCounter) get(outcome string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[outcome]
}

func testConfigCheckStore(mode string) config.Source {
	cfg := &config.Config{
		FactoryLogin: "maku-factory[bot]",
		Repositories: []config.Repository{
			{
				Name: "acme/app",
				Merge: config.Merge{
					ConfigCheck: mode,
				},
			},
		},
	}
	return config.NewLive(cfg)
}

func newTestConfigChecker(f *forgetest.Fake, mode string, owned bool, red *redact.Redactor) (*ConfigChecker, *configCheckCounter) {
	cnt := &configCheckCounter{}
	cc := &ConfigChecker{
		Clients: func(repo string) (ConfigCheckForge, ConfigCheckStatus, bool) {
			if repo == "acme/app" {
				return f, f, true
			}
			return nil, nil, false
		},
		Owned:   func(string) bool { return owned },
		Cfg:     testConfigCheckStore(mode),
		Metrics: cnt,
		Redact:  red,
	}
	return cc, cnt
}

func TestConfigCheckAdvisorySkipsNonFactoryPR(t *testing.T) {
	f := forgetest.NewFake()
	f.SetOpenPRs(forge.PRSummary{Number: 12, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHeadSHA})
	f.SetCompareFiles(ccBaseSHA, ccHeadSHA, forge.FilePatch{Path: "README.md", Status: "modified"})

	cc, cnt := newTestConfigChecker(f, "", true, nil)
	cc.Pass(t.Context())
	cc.Pass(t.Context()) // cached

	if got := f.Statuses(ccHeadSHA); len(got) != 0 {
		t.Fatalf("advisory non-factory PR posted statuses: %+v", got)
	}
	if got := f.Comments(12); len(got) != 0 {
		t.Fatalf("advisory non-factory PR posted comments: %+v", got)
	}
	if cnt.get("success") != 0 || cnt.get("failure") != 0 || cnt.get("error") != 0 {
		t.Fatalf("unexpected metrics: %+v", cnt.counts)
	}
}

func TestConfigCheckRequiredPostsNoChangeOnNonFactoryPR(t *testing.T) {
	f := forgetest.NewFake()
	f.SetOpenPRs(forge.PRSummary{Number: 14, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHeadSHA})
	f.SetCompareFiles(ccBaseSHA, ccHeadSHA, forge.FilePatch{Path: "pkg/foo.go", Status: "modified"})

	cc, cnt := newTestConfigChecker(f, config.ConfigCheckRequired, true, nil)
	cc.Pass(t.Context())
	cc.Pass(t.Context()) // cached, no second post

	sts := f.Statuses(ccHeadSHA)
	if len(sts) != 1 {
		t.Fatalf("statuses = %+v, want 1", sts)
	}
	if sts[0].Context != ConfigCheckContext || sts[0].State != "success" || sts[0].Description != configCheckNoChange {
		t.Fatalf("status = %+v, want success/%q", sts[0], configCheckNoChange)
	}
	if got := f.Comments(14); len(got) != 0 {
		t.Fatalf("unexpected comments: %+v", got)
	}
	if cnt.get("success") != 1 {
		t.Fatalf("success metric = %d, want 1", cnt.get("success"))
	}
}

func TestConfigCheckValidFactoryFilePostsSuccessWithBaseDiff(t *testing.T) {
	f := forgetest.NewFake()
	f.SetOpenPRs(forge.PRSummary{Number: 20, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHeadSHA})
	f.SetCompareFiles(ccBaseSHA, ccHeadSHA, forge.FilePatch{Path: ".github/agent-factory.yaml", Status: "modified"})
	f.SetFileContentAt(ccBaseSHA, forge.FileContent{
		Path:  ".github/agent-factory.yaml",
		Bytes: []byte("factory: gcp-0\n"),
	})
	f.SetFileContentAt(ccHeadSHA, forge.FileContent{
		Path:  ".github/agent-factory.yaml",
		Bytes: []byte("factory: gcp-1\n"),
	})

	cc, cnt := newTestConfigChecker(f, config.ConfigCheckAdvisory, true, nil)
	cc.Pass(t.Context())

	sts := f.Statuses(ccHeadSHA)
	if len(sts) != 1 {
		t.Fatalf("statuses = %+v, want 1", sts)
	}
	if sts[0].State != "success" || !strings.Contains(sts[0].Description, "ownership moved") {
		t.Fatalf("status = %+v, want success mentioning ownership moved", sts[0])
	}
	if got := f.Comments(20); len(got) != 0 {
		t.Fatalf("valid PR should not post error comments: %+v", got)
	}
	if cnt.get("success") != 1 {
		t.Fatalf("success metric = %d, want 1", cnt.get("success"))
	}
}

func TestConfigCheckSaysWhatReleasesChanges(t *testing.T) {
	f := forgetest.NewFake()
	f.SetOpenPRs(forge.PRSummary{Number: 21, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHeadSHA})
	f.SetCompareFiles(ccBaseSHA, ccHeadSHA, forge.FilePatch{Path: ".github/maku.yaml", Status: "modified"})
	f.SetFileContentAt(ccBaseSHA, forge.FileContent{
		Path:  ".github/maku.yaml",
		Bytes: []byte("factory: aws-0\n"),
	})
	f.SetFileContentAt(ccHeadSHA, forge.FileContent{
		Path:  ".github/maku.yaml",
		Bytes: []byte("factory: aws-0\nreleases: v*\n"),
	})

	cc, cnt := newTestConfigChecker(f, config.ConfigCheckAdvisory, true, nil)
	cc.Pass(t.Context())

	sts := f.Statuses(ccHeadSHA)
	if len(sts) != 1 || sts[0].State != "success" || !strings.Contains(sts[0].Description, `valid: publishes releases: the tags that match "v*"`) {
		t.Fatalf("status = %+v, want success naming releases", sts)
	}
	if cnt.get("success") != 1 {
		t.Fatalf("success metric = %d, want 1", cnt.get("success"))
	}
}

func TestConfigCheckInvalidFactoryFilePostsFailureAndSingleComment(t *testing.T) {
	f := forgetest.NewFake()
	f.SetOpenPRs(forge.PRSummary{Number: 33, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHeadSHA})
	f.SetCompareFiles(ccBaseSHA, ccHeadSHA,
		forge.FilePatch{Path: ".github/agent-factory.yaml", Status: "modified"},
		forge.FilePatch{Path: ".github/agent-checks.yaml", Status: "added"},
	)
	f.SetFileContentAt(ccBaseSHA, forge.FileContent{
		Path:  ".github/agent-factory.yaml",
		Bytes: []byte("factory: gcp-0\n"),
	})
	f.SetFileContentAt(ccHeadSHA, forge.FileContent{
		Path:  ".github/agent-factory.yaml",
		Bytes: []byte("factory: gcp-0\nclasses: {docs: {}}\n"),
	})
	f.SetFileContentAt(ccHeadSHA, forge.FileContent{
		Path:  ".github/agent-checks.yaml",
		Bytes: []byte("version: 99\nsteps: []\n"),
	})

	cc, cnt := newTestConfigChecker(f, config.ConfigCheckAdvisory, true, nil)
	cc.Pass(t.Context())

	sts := f.Statuses(ccHeadSHA)
	if len(sts) != 1 {
		t.Fatalf("statuses = %+v, want 1", sts)
	}
	if sts[0].Context != ConfigCheckContext || sts[0].State != "failure" {
		t.Fatalf("status = %+v, want failure on %s", sts[0], ConfigCheckContext)
	}
	if n := len([]rune(sts[0].Description)); n == 0 || n > statusDescriptionMax {
		t.Fatalf("description rune len = %d, want 1..%d (%q)", n, statusDescriptionMax, sts[0].Description)
	}

	comments := f.Comments(33)
	if len(comments) != 1 {
		t.Fatalf("comments = %d, want 1: %+v", len(comments), comments)
	}
	for _, want := range []string{".github/agent-checks.yaml", ".github/agent-factory.yaml", "classes_removed", "maku repo lint"} {
		if !strings.Contains(comments[0], want) {
			t.Errorf("comment missing %q:\n%s", want, comments[0])
		}
	}
	if cnt.get("failure") != 1 {
		t.Fatalf("failure metric = %d, want 1", cnt.get("failure"))
	}

	// Simulate a restart with an empty in-memory cache: existing CommitStatus prevents re-posting.
	cc2, cnt2 := newTestConfigChecker(f, config.ConfigCheckAdvisory, true, nil)
	cc2.Pass(t.Context())
	if got := len(f.Statuses(ccHeadSHA)); got != 1 {
		t.Fatalf("after restart, statuses = %d, want 1", got)
	}
	if got := len(f.Comments(33)); got != 1 {
		t.Fatalf("after restart, comments = %d, want 1", got)
	}
	if cnt2.get("failure") != 0 {
		t.Fatalf("after restart, failure metric = %d, want 0", cnt2.get("failure"))
	}
}

func TestConfigCheckRedactsSecretsInStatusAndComment(t *testing.T) {
	red, err := redact.New()
	if err != nil {
		t.Fatalf("redact.New: %v", err)
	}
	secret := "ghp_aB9cD2eF7gH4iJ1kL8mN5oP3qR6sT0uV9wX2"
	f := forgetest.NewFake()
	f.SetOpenPRs(forge.PRSummary{Number: 40, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHeadSHA})
	f.SetCompareFiles(ccBaseSHA, ccHeadSHA, forge.FilePatch{Path: ".github/agent-factory.yaml", Status: "modified"})
	f.SetFileContentAt(ccHeadSHA, forge.FileContent{
		Path:  ".github/agent-factory.yaml",
		Bytes: []byte("factory: " + secret + "\n"),
	})

	cc, _ := newTestConfigChecker(f, config.ConfigCheckAdvisory, true, red)
	cc.Pass(t.Context())

	sts := f.Statuses(ccHeadSHA)
	if len(sts) != 1 || sts[0].State != "failure" {
		t.Fatalf("statuses = %+v, want 1 failure", sts)
	}
	if strings.Contains(sts[0].Description, secret) {
		t.Fatalf("status description leaked secret: %q", sts[0].Description)
	}
	comments := f.Comments(40)
	if len(comments) != 1 {
		t.Fatalf("comments = %d, want 1", len(comments))
	}
	if strings.Contains(comments[0], secret) {
		t.Fatalf("comment leaked secret:\n%s", comments[0])
	}
}

func TestConfigCheckRetriesAfterStatusError(t *testing.T) {
	f := forgetest.NewFake()
	f.SetOpenPRs(forge.PRSummary{Number: 55, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHead2})
	f.SetCompareFiles(ccBaseSHA, ccHead2, forge.FilePatch{Path: "main.go", Status: "modified"})
	f.SetStatusError(errors.New("502 bad gateway"))

	cc, cnt := newTestConfigChecker(f, config.ConfigCheckRequired, true, nil)
	cc.Pass(t.Context())
	if cnt.get("error") != 1 || cnt.get("success") != 0 {
		t.Fatalf("after error: counts = %+v, want error=1", cnt.counts)
	}

	f.SetStatusError(nil)
	cc.Pass(t.Context())
	if cnt.get("success") != 1 {
		t.Fatalf("after recovery: counts = %+v, want success=1", cnt.counts)
	}
	if got := f.Statuses(ccHead2); len(got) != 1 || got[0].State != "success" {
		t.Fatalf("statuses after recovery = %+v, want 1 success", got)
	}
}

func TestConfigCheckSkipsUnownedRepository(t *testing.T) {
	f := forgetest.NewFake()
	f.SetOpenPRs(forge.PRSummary{Number: 70, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHeadSHA})
	f.SetCompareFiles(ccBaseSHA, ccHeadSHA, forge.FilePatch{Path: ".github/agent-factory.yaml", Status: "modified"})

	cc, cnt := newTestConfigChecker(f, config.ConfigCheckRequired, false, nil)
	cc.Pass(t.Context())
	if got := f.Statuses(ccHeadSHA); len(got) != 0 {
		t.Fatalf("unowned repo posted statuses: %+v", got)
	}
	if cnt.get("success") != 0 || cnt.get("failure") != 0 || cnt.get("error") != 0 {
		t.Fatalf("unowned repo recorded metrics: %+v", cnt.counts)
	}
}

func TestConfigCheckStartRunsAndStopsOnCancel(t *testing.T) {
	f := forgetest.NewFake()
	f.SetOpenPRs(forge.PRSummary{Number: 80, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHeadSHA})
	f.SetCompareFiles(ccBaseSHA, ccHeadSHA, forge.FilePatch{Path: "README.md", Status: "modified"})

	cc, _ := newTestConfigChecker(f, config.ConfigCheckRequired, true, nil)
	cc.Every = 10 * time.Millisecond
	if !cc.NeedLeaderElection() {
		t.Fatal("NeedLeaderElection = false, want true")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := cc.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
}

// What a repository's own file does to its workflow is said on the pull request, with what a task may then spend (WS3).
func TestConfigCheckSaysWhatAChoiceOfWorkflowChanges(t *testing.T) {
	const names = "careful, quick, standard"
	for name, tc := range map[string]struct {
		now, head string
		contract  string // the platform's merge.contractCheck
		budget    string // and its workflow.budget
		path      string // .github/maku.yaml when empty
		want      string
		refused   bool

		factoryOnly bool // refused for what only the factory knows
	}{
		"careful": {head: "factory: aws-0\nworkflow: {default: careful}\n",
			want: "valid: Default workflow: standard to careful. A task may now spend up to $13.60 instead of $5.10."},
		"careful, under the file's old name": {head: "factory: aws-0\nworkflow: {default: careful}\n", path: repopath.OldFile,
			want: "valid: Default workflow: standard to careful. A task may now spend up to $13.60 instead of $5.10."},
		"back to the platform's": {now: "careful", head: "factory: aws-0\n",
			want: "valid: Default workflow: careful to standard. A task may now spend up to $5.10 instead of $13.60."},
		"another at the same price": {head: "factory: aws-0\nworkflow: {default: quick}\n", want: "valid: Default workflow: standard to quick."},
		"tests first and no approval": {head: "factory: aws-0\nworkflow: {testFirst: true, planGate: auto}\n", contract: "Test contract",
			want: "valid: Public tasks now write their tests first. A Plan first task no longer waits for your approval."},
		"everything at once": {head: "factory: aws-0\nworkflow: {default: careful, testFirst: true, planGate: auto}\n", contract: "Test contract",
			want: "valid: Default workflow: standard to careful. A task may now spend up to $13.60 instead of $5.10. Public tasks now write their tests first.…"},
		"careful, under the platform's budget": {head: "factory: aws-0\nworkflow: {default: careful}\n", budget: "standard",
			want: "valid: Default workflow: standard to careful."},
		"the choice it has already": {now: "careful", head: "factory: aws-0\nworkflow: {default: careful}\n", want: configCheckValid},
		"beside another change": {head: "factory: aws-0\ncapabilities: [grafana-v1]\nworkflow: {default: quick}\n",
			want: "valid: Default workflow: standard to quick."},
		"a file that names another factory": {head: "factory: gcp-0\nworkflow: {default: thorough}\n", want: `valid: ownership moved from "aws-0" to "gcp-0"`},
		"an unknown workflow": {head: "factory: aws-0\nworkflow: {default: thorough}\n", refused: true, factoryOnly: true,
			want: `.github/maku.yaml: workflow.default "thorough" is not one of this factory's workflows: ` + names},
		"tests first without the contract check": {head: "factory: aws-0\nworkflow: {testFirst: true}\n", refused: true, factoryOnly: true,
			want: ".github/maku.yaml: workflow.testFirst needs merge.contractCheck, which only the platform sets"},
		"the platform's budget": {head: "factory: aws-0\nworkflow: {budget: light}\n", refused: true,
			want: ".github/maku.yaml: workflow.budget is the platform's"},
	} {
		t.Run(name, func(t *testing.T) {
			path := cmp.Or(tc.path, repopath.File)
			f := forgetest.NewFake()
			f.SetOpenPRs(forge.PRSummary{Number: 20, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHeadSHA})
			f.SetCompareFiles(ccBaseSHA, ccHeadSHA, forge.FilePatch{Path: path, Status: "modified"})
			f.SetFileContentAt(ccBaseSHA, forge.FileContent{Path: path, Bytes: []byte("factory: aws-0\n")})
			f.SetFileContentAt(ccHeadSHA, forge.FileContent{Path: path, Bytes: []byte(tc.head)})
			cc, _ := newTestConfigChecker(f, config.ConfigCheckAdvisory, true, nil)
			profiles, _, _ := config.ShippedWorkflows()
			cfg := &config.Config{Factory: "aws-0", FactoryLogin: "maku-factory[bot]", HarnessProfiles: profiles,
				Tiers:        map[string]config.Tier{"standard": {TaskUSD: 5.1}, "frontier": {TaskUSD: 13.6}},
				Repositories: []config.Repository{{Name: "acme/app", Merge: config.Merge{ContractCheck: tc.contract}}}}
			cfg.Repositories[0].Workflow.Budget = tc.budget
			cfg.SetWorkflowSource(func(string) (config.WorkflowChoice, bool) {
				return config.WorkflowChoice{Default: tc.now}, tc.now != ""
			})
			cc.Cfg = config.NewLive(cfg)
			cc.Pass(t.Context())

			sts := f.Statuses(ccHeadSHA)
			if len(sts) != 1 || (sts[0].State == "failure") != tc.refused || !strings.HasPrefix(sts[0].Description, tc.want) {
				t.Fatalf("status %+v, want %q, refused %v", sts, tc.want, tc.refused)
			}
			if !tc.refused && sts[0].Description != tc.want {
				t.Fatalf("status %q, want %q", sts[0].Description, tc.want)
			}
			got := f.Comments(20)
			if (len(got) == 1 && strings.Contains(got[0], "workflow_invalid")) != tc.refused {
				t.Fatalf("comments %q", got)
			}
			// maku repo lint runs offline: it passes a workflow that only the factory knows it does not have.
			if tc.refused && strings.Contains(got[0], "Run `maku repo lint`") == tc.factoryOnly {
				t.Fatalf("what to run next: %q", got[0])
			}
		})
	}
}
