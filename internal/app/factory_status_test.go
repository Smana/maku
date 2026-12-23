// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/runwatch"
)

type health struct{ checked, healthy bool }

func (h health) Checked() bool          { return h.checked }
func (h health) Healthy(time.Time) bool { return h.healthy }

// A connection no call has tried yet is NotChecked, never an outage: neither its Connected nor
// the Factory's GitHubUp says it is down.
func TestNeverCheckedIsNoOutage(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		h      health
		status metav1.ConditionStatus
	}{{health{}, metav1.ConditionUnknown}, {health{checked: true}, metav1.ConditionFalse}, {health{checked: true, healthy: true}, metav1.ConditionTrue}} {
		if got, _ := connection(tc.h, now); got != tc.status {
			t.Errorf("%+v: Connected %s, want %s", tc.h, got, tc.status)
		}
	}
	if !githubUp([]ghHealth{health{}, health{checked: true, healthy: true}}, now) {
		t.Error("a never-checked connection counted as down")
	}
	if githubUp([]ghHealth{health{}, health{checked: true}}, now) {
		t.Error("a checked, unhealthy connection is down")
	}
}

// A repository listed without its factory connection (gh nil) is not connected, and no outage
// of GitHub's.
func TestStatusWithoutAFactoryConnection(t *testing.T) {
	conns := &repoConns{order: []string{"acme/app"}, by: map[string]repoConn{"acme/app": {}}}
	if got, msg := conns.connection("acme/app", time.Now()); got != metav1.ConditionFalse || msg != "no GitHub connection" {
		t.Errorf("Connected %s %q", got, msg)
	}
	if got, _ := conns.connection("acme/other", time.Now()); got != metav1.ConditionFalse {
		t.Errorf("an unlisted repository: Connected %s", got)
	}
	if !conns.githubUp(time.Now()) {
		t.Error("no connection is no outage")
	}
}

// quietRecorder is a mergepolicy.Recorder that keeps nothing.
type quietRecorder struct{}

func (quietRecorder) PolicyLoadError(context.Context, string, string)      {}
func (quietRecorder) PolicyDivergence(context.Context, string, int)        {}
func (quietRecorder) ForgetPolicyDivergence(string)                        {}
func (quietRecorder) PolicyChange(context.Context, string, string, string) {}
func (quietRecorder) PolicyDemoted(context.Context, string, string, bool)  {}

// A starting factory serves a repository's live line only when Repository.status says that version,
// or a looser one, was served live, or records the promotion that took it live.
func TestAStartReadsWhatWasServedLive(t *testing.T) {
	const file = "factory: aws-0\nmergePolicies: [{name: docs-links, mode: live, maxModifiedLines: 10}]\n"
	c := &config.Config{Factory: "aws-0", PolicyManagement: config.PolicyManagement{Stage: config.StageManage},
		Policies:     map[string]config.ServedPolicy{"docs-links": {Spec: config.PolicySpec{MergeClass: config.MergeClass{MaxModifiedLines: 10}}, Generation: 1}},
		Repositories: []config.Repository{{Name: "o/r", ClassAuthority: config.ClassAuthorityRepository}}}
	probe := &mergepolicy.Watch{Cfg: c, Metrics: quietRecorder{}}
	probe.Observe(t.Context(), "o/r", []byte(file))
	snap, _ := probe.Snapshot("o/r")
	served := snap.Classes["docs-links"].Class
	want, err := probe.DigestOf("o/r", []byte(file), "docs-links")
	if err != nil || !served.Live {
		t.Fatalf("setup: %v %+v", err, snap)
	}
	tighter := served
	tighter.MaxModifiedLines = 5
	recognized := []factoryv1.PromotionIntent{{Class: "docs-links", State: factoryv1.PromotionRecognized, Want: want}}
	row := func(b factoryv1.BindingStatus) []factoryv1.BindingStatus {
		b.Name = "docs-links"
		return []factoryv1.BindingStatus{b}
	}
	sch, err := factoryScheme(runwatch.DefaultKind)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		classes    []factoryv1.BindingStatus
		promotions []factoryv1.PromotionIntent
		live       bool
	}{
		"no status":                         {nil, nil, false},
		"served live as it is":              {row(factoryv1.BindingStatus{ServedMode: "live", LiveClass: mergepolicy.ClassJSON(served)}), nil, true},
		"served live, tighter":              {row(factoryv1.BindingStatus{ServedMode: "live", LiveClass: mergepolicy.ClassJSON(tighter)}), nil, false},
		"a version that does not parse":     {row(factoryv1.BindingStatus{ServedMode: "live", LiveClass: "{"}), nil, false},
		"a promotion, no row yet":           {nil, recognized, true},
		"a promotion, since back to shadow": {row(factoryv1.BindingStatus{Mode: "shadow", ServedMode: "shadow"}), recognized, false},
		"a promotion, since bound no more":  {row(factoryv1.BindingStatus{Mode: "disabled", ServedMode: "disabled"}), recognized, false},
		"a promotion, since demoted":        {row(factoryv1.BindingStatus{Mode: "live", ServedMode: "shadow", DemotedHash: "abc"}), recognized, false},
		"a promotion, since tightened":      {row(factoryv1.BindingStatus{Mode: "live", ServedMode: "live", LiveClass: mergepolicy.ClassJSON(tighter)}), recognized, false},
		"a promotion, live, no version":     {row(factoryv1.BindingStatus{Mode: "live", ServedMode: "live"}), recognized, true},
		"a promotion still open":            {nil, []factoryv1.PromotionIntent{{Class: "docs-links", State: factoryv1.PromotionOpen, Want: want}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &factoryv1.Repository{ObjectMeta: metav1.ObjectMeta{Name: "r", Namespace: "ns"}, Spec: factoryv1.RepositorySpec{Repository: "O/r"},
				Status: factoryv1.RepositoryStatus{Classes: tc.classes, Promotions: tc.promotions}}
			w := &mergepolicy.Watch{Cfg: c, Metrics: quietRecorder{}}
			if err := seedPolicyWatch(t.Context(), fake.NewClientBuilder().WithScheme(sch).WithObjects(repo).Build(), "ns", w, time.Millisecond, slog.New(slog.DiscardHandler)); err != nil {
				t.Fatal(err)
			}
			w.Observe(t.Context(), "o/r", []byte(file))
			if s, err := w.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live != tc.live {
				t.Fatalf("%v %+v, want live %v", err, s.Classes["docs-links"], tc.live)
			}
		})
	}
}

// Two Repository objects for one repository: the status read is that of the object the config serves, the first
// one's when it serves neither, and the log names both.
func TestAStartReadsTheRepositoryObjectTheConfigServes(t *testing.T) {
	const file = "factory: aws-0\nmergePolicies: [{name: docs-links, mode: live, maxModifiedLines: 10}]\n"
	c := &config.Config{Factory: "aws-0", PolicyManagement: config.PolicyManagement{Stage: config.StageManage},
		Policies:     map[string]config.ServedPolicy{"docs-links": {Spec: config.PolicySpec{MergeClass: config.MergeClass{MaxModifiedLines: 10}}, Generation: 1}},
		Repositories: []config.Repository{{Name: "o/r", ClassAuthority: config.ClassAuthorityRepository}}}
	probe := &mergepolicy.Watch{Cfg: c, Metrics: quietRecorder{}}
	want, err := probe.DigestOf("o/r", []byte(file), "docs-links")
	if err != nil {
		t.Fatal(err)
	}
	sch, err := factoryScheme(runwatch.DefaultKind)
	if err != nil {
		t.Fatal(err)
	}
	object := func(name, repository string, promotions ...factoryv1.PromotionIntent) *factoryv1.Repository {
		return &factoryv1.Repository{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns"}, Spec: factoryv1.RepositorySpec{Repository: repository},
			Status: factoryv1.RepositoryStatus{Promotions: promotions}}
	}
	recognized := factoryv1.PromotionIntent{Class: "docs-links", State: factoryv1.PromotionRecognized, Want: want}
	for name, tc := range map[string]struct {
		first, second *factoryv1.Repository
		serves        string // the object the config is built from
		live          bool
		logs          string
	}{
		"neither served, the first holds the promotion":  {object("a", "o/r", recognized), object("b", "O/r"), "", true, `served="" read=a ignored=b`},
		"neither served, the second holds the promotion": {object("a", "o/r"), object("b", "O/r", recognized), "", false, `served="" read=a ignored=b`},
		"the first served":                      {object("a", "o/r", recognized), object("b", "O/r"), "a", true, "served=a read=a ignored=b"},
		"the second served, and promoted":       {object("a", "o/r"), object("b", "O/r", recognized), "b", true, "served=b read=b ignored=a"},
		"the second served, the first promoted": {object("a", "o/r", recognized), object("b", "O/r"), "b", false, "served=b read=b ignored=a"},
		"the served one is gone":                {object("a", "o/r", recognized), object("b", "O/r"), "c", true, "served=c read=a ignored=b"},
	} {
		t.Run(name, func(t *testing.T) {
			var logged strings.Builder
			c := *c
			c.Generations.Repos = map[string]config.RepoGenerations{"o/r": {RepositoryName: tc.serves}}
			w := &mergepolicy.Watch{Cfg: &c, Metrics: quietRecorder{}}
			kube := fake.NewClientBuilder().WithScheme(sch).WithObjects(tc.first, tc.second).Build()
			if err := seedPolicyWatch(t.Context(), kube, "ns", w, time.Millisecond, slog.New(slog.NewTextHandler(&logged, nil))); err != nil {
				t.Fatal(err)
			}
			w.Observe(t.Context(), "o/r", []byte(file))
			if s, err := w.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live != tc.live {
				t.Errorf("%v %+v, want live %v", err, s.Classes["docs-links"], tc.live)
			}
			if !strings.Contains(logged.String(), tc.logs) {
				t.Errorf("the log does not say what was read:\n%s", logged.String())
			}
		})
	}
}
