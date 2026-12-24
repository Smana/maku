// SPDX-License-Identifier: Apache-2.0

package policyview

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/reconciler"
)

// fakeReports answers every repository with one report.
type fakeReports struct{ report evidence.Report }

func (f fakeReports) Report(context.Context, string) (evidence.Report, error) { return f.report, nil }

// approvalSource answers one pull request and its diff, recording what was compared.
type approvalSource struct {
	fakeBacktestSource
	merge string
	err   error
	base  *string
}

func (s approvalSource) PullRequest(context.Context, int) (forge.PR, error) {
	return forge.PR{BaseRef: "main", MergeCommitSHA: s.merge}, nil
}

func (s approvalSource) Diff(_ context.Context, base, _ string) (forge.Diff, error) {
	*s.base = base
	return forge.Diff{Files: []forge.FileStat{{Path: "docs/a.md"}, {Path: "docs/new.md", Previous: "docs/security/old.md"},
		{Path: "docs/security/b.md"}}}, s.err
}

// A rule starts from the decision: its timeline names the policy's hash and the files that waited.
func TestTheTimelineNamesTheFilesAnApprovalWaitedOn(t *testing.T) {
	const repo = "Smana/cloud-native-ref"
	approval := []config.ApprovalLeaf{{ChangedFiles: []string{`^docs/security/`}}}
	rig := func(t *testing.T) (*config.Config, string) {
		cfg := boundRig(t)
		cfg.FactoryLogin = "ogenki-agent-factory[bot]"
		cl := cfg.Repositories[0].Classes["docs"]
		cl.RequiresApproval = approval
		cfg.Repositories[0].Classes["docs"] = cl
		return cfg, config.ShortHash(config.ResolvedHash(cl))
	}
	timeline := func(t *testing.T, s *Service, reason, hash string) Timeline {
		t.Helper()
		body := func(reason string) string {
			return "<!-- agent-factory-decision head=a1 class=docs decision=human:" + reason + " files=3/5 lines=2/20 resolved=" + hash + " -->"
		}
		s.Comments = func(string) (CommentReader, bool) {
			return func(context.Context, int) ([]Comment, error) {
				return []Comment{comment(1, "ogenki-agent-factory[bot]", "2026-11-26T00:00:00Z", body("ci_pending")),
					comment(2, "ogenki-agent-factory[bot]", "2026-11-26T01:00:00Z", body(reason))}, nil
			}, true
		}
		tl, err := s.Timeline(t.Context(), repo, 12)
		if err != nil {
			t.Fatal(err)
		}
		return tl
	}
	want := []string{"docs/security/old.md", "docs/security/b.md"}

	for name, tc := range map[string]struct {
		source     approvalSource
		hash, base string
		reason     string
		want       []string
	}{
		"an open pull request, against its base":    {reason: "approval_required", base: "main", want: want},
		"a merged one, against what it merged on":   {source: approvalSource{merge: "m1"}, reason: "approval_required", base: "m1^1", want: want},
		"a diff nobody could read":                  {source: approvalSource{err: errors.New("503")}, reason: "approval_required", base: "main"},
		"a policy that changed since":               {hash: "000000000000", reason: "approval_required"},
		"a decision that waited for another reason": {reason: "file_protected"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, hash := rig(t)
			if tc.hash != "" {
				hash = tc.hash
			}
			var base string
			tc.source.base = &base
			s := &Service{Cfg: cfg, BacktestReader: func(string) (BacktestSource, bool) { return tc.source, true }}
			tl := timeline(t, s, tc.reason, hash)
			if tl.Decisions[0].ApprovalFiles != nil || tl.Decisions[0].Resolved != hash {
				t.Fatalf("%+v", tl.Decisions[0])
			}
			if got := tl.Decisions[1].ApprovalFiles; !slices.Equal(got, tc.want) || base != tc.base {
				t.Fatalf("files %v against %q, want %v against %q", got, base, tc.want, tc.base)
			}
		})
	}

	t.Run("a repository's own policy file, when it decides", func(t *testing.T) {
		cfg := boundRig(t)
		cfg.FactoryLogin = "ogenki-agent-factory[bot]"
		cfg.PolicyManagement.Stage = "manage"
		rc := &cfg.Repositories[0]
		rc.ClassAuthority, rc.Classes, rc.Bindings, rc.Bound = config.ClassAuthorityRepository, nil, nil, nil
		file, err := mergepolicy.Parse([]byte("factory: aws-0\nmergePolicies: [{name: docs, mode: live, requiresApproval: [{changedFiles: ['^docs/security/']}]}]\n"))
		if err != nil {
			t.Fatal(err)
		}
		checked, err := mergepolicy.ValidateFile(file, rc, cfg)
		if err != nil {
			t.Fatal(err)
		}
		var base string
		s := &Service{Cfg: cfg, Reports: fakeReports{evidence.Report{Policy: file}},
			BacktestReader: func(string) (BacktestSource, bool) { return approvalSource{base: &base}, true }}
		tl := timeline(t, s, "approval_required", config.ShortHash(reconciler.SnapshotHash(checked.Classes["docs"])))
		if got := tl.Decisions[1].ApprovalFiles; !slices.Equal(got, want) {
			t.Fatal(got)
		}
	})
}
