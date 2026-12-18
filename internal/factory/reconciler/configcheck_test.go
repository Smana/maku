// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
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
