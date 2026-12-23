// SPDX-License-Identifier: Apache-2.0

package statuswriter

import (
	"fmt"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/configsource"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/resources"
)

// bindingsWorld is the spec's worked case, "A shared policy invalid for one repository only":
// dead-links at generation 4 breaks ai-native-ref's binding (it keeps generation 3) and serves
// cloud-native-ref; docs-links' generation 4 is refused, its consumers on 3.
func bindingsWorld() (Inputs, []v1alpha1.Repository, []v1alpha1.MergePolicy) {
	const anr, cnr = "Smana/ai-native-ref", "Smana/cloud-native-ref"
	c := cfg(
		config.Repository{Name: anr, Classes: map[string]config.Class{"docs-links": {Shadow: true}, "dead-links": {Shadow: true}},
			Merge: config.Merge{MaxPerDay: 2, RequiredChecks: []string{"lint"}, VerifyChecks: []string{"lint"}}, MergeDefaulted: []string{"maxPerDay"},
			Bound: []string{"docs-links", "dead-links"}},
		config.Repository{Name: cnr, Classes: map[string]config.Class{"docs-links": {Live: true}, "dead-links": {Shadow: true}},
			Bound: []string{"docs-links", "dead-links"}},
	)

	anrDead := resources.BindingOutcome{Repository: "ai-native-ref", Name: "dead-links", Mode: "shadow", PolicyGeneration: 3, Served: true,
		Reason: config.ReasonMissingParameter, Message: "monitor.flux needs Repository.spec.merge.fluxSource"}
	cnrDead := resources.BindingOutcome{Repository: "cloud-native-ref", Name: "dead-links", Mode: "shadow", PolicyGeneration: 4, Accepted: true, Served: true}
	anrDocs := resources.BindingOutcome{Repository: "ai-native-ref", Name: "docs-links", Mode: "shadow", PolicyGeneration: 3, Accepted: true, Served: true}
	cnrDocs := resources.BindingOutcome{Repository: "cloud-native-ref", Name: "docs-links", Mode: "live", PolicyGeneration: 3, Accepted: true, Served: true}
	in := Inputs{Config: c, GitHubUp: true, Outcomes: []configsource.Outcome{
		{Kind: resources.KindRepository, Name: "ai-native-ref", Repository: anr, ObservedGeneration: 2, ServedGeneration: 2, Accepted: true,
			Bindings: []resources.BindingOutcome{anrDocs, anrDead}},
		{Kind: resources.KindRepository, Name: "cloud-native-ref", Repository: cnr, ObservedGeneration: 1, ServedGeneration: 1, Accepted: true,
			Bindings: []resources.BindingOutcome{cnrDocs, cnrDead}},
		{Kind: resources.KindMergePolicy, Name: "dead-links", ObservedGeneration: 4, ServedGeneration: 4, Accepted: true,
			Consumers: []resources.BindingOutcome{anrDead, cnrDead}},
		{Kind: resources.KindMergePolicy, Name: "docs-links", ObservedGeneration: 4, ServedGeneration: 3, Reason: v1alpha1.ReasonInvalid,
			Message: "class docs-links: mode is the binding's", Consumers: []resources.BindingOutcome{anrDocs, cnrDocs}},
	}}
	in.Snapshot = func(string) (mergepolicy.Snapshot, bool) { return mergepolicy.Snapshot{HasClasses: true}, true }
	in.Decisions = func(r string) map[string]decision.Last {
		if r == cnr {
			return map[string]decision.Last{"dead-links": {Verdict: "shadow", Reason: "clean", At: now.Time}}
		}
		return nil
	}
	bound := func(name, repository string, gen int64) v1alpha1.Repository {
		r := repoObj(name, repository, gen)
		r.Spec.MergePolicies = []config.Binding{{Name: "docs-links", Mode: "shadow"}, {Name: "dead-links", Mode: "shadow"}}
		return r
	}
	repos := []v1alpha1.Repository{bound("ai-native-ref", anr, 2), bound("cloud-native-ref", cnr, 1)}
	return in, repos, []v1alpha1.MergePolicy{policyObj("dead-links", 4), policyObj("docs-links", 4)}
}

func binding(t *testing.T, st v1alpha1.RepositoryStatus, name string) v1alpha1.BindingStatus {
	t.Helper()
	for _, b := range st.Classes {
		if b.Name == name {
			return b
		}
	}
	t.Fatalf("no class %s in %+v", name, st.Classes)
	return v1alpha1.BindingStatus{}
}

// B10, Q8: the per-binding status on the Repository and the consumers on the MergePolicy.
func TestDesiredBindings(t *testing.T) {
	in, repos, policies := bindingsWorld()
	out := Desired(in, nil, repos, policies, nil, now)

	anr := out.Repositories["ai-native-ref"]
	if b := binding(t, anr, "dead-links"); b.Accepted || b.Reason != config.ReasonMissingParameter || b.PolicyGeneration != 3 || b.Mode != "shadow" || b.Message == "" {
		t.Fatalf("ai-native-ref dead-links %+v", b)
	}
	c := want(t, anr.Conditions, v1alpha1.ConditionBindingsValid, metav1.ConditionFalse, "BindingsRefused")
	if c.Message != "refused: dead-links (MissingParameter)" || c.ObservedGeneration != 2 {
		t.Fatalf("BindingsValid %+v", c)
	}
	if anr.Authority != config.ClassAuthorityCentral || anr.ClassCount != 2 || anr.LiveCount != 0 {
		t.Fatalf("ai-native-ref %+v", anr)
	}
	if anr.Merge == nil || anr.Merge.MaxPerDay != 2 || strings.Join(anr.MergeDefaulted, ",") != "maxPerDay" {
		t.Fatalf("merge %+v, defaulted %v", anr.Merge, anr.MergeDefaulted)
	}
	want(t, anr.Conditions, ConditionRepositoryFileValid, metav1.ConditionTrue, "Valid")
	want(t, anr.Conditions, ConditionInSync, metav1.ConditionTrue, "InSync")

	cnr := out.Repositories["cloud-native-ref"]
	if b := binding(t, cnr, "dead-links"); !b.Accepted || b.PolicyGeneration != 4 || b.LastDecision != "shadow:clean" || b.LastDecisionAt == nil {
		t.Fatalf("cloud-native-ref dead-links %+v", b)
	}
	want(t, cnr.Conditions, v1alpha1.ConditionBindingsValid, metav1.ConditionTrue, "BindingsValid")
	if cnr.LiveCount != 1 || cnr.ClassCount != 2 {
		t.Fatalf("cloud-native-ref counts %d %d", cnr.ClassCount, cnr.LiveCount)
	}

	dead := out.MergePolicies["dead-links"]
	if dead.ConsumerCount != 2 || dead.CurrentCount != 1 || dead.LiveCount != 0 || len(dead.Consumers) != 2 {
		t.Fatalf("dead-links %+v", dead)
	}
	if cs := dead.Consumers[0]; cs.Repository != "ai-native-ref" || cs.Accepted || cs.Reason != config.ReasonMissingParameter || cs.ServedGeneration != 3 {
		t.Fatalf("ai-native-ref consumer %+v", cs)
	}
	want(t, dead.Conditions, v1alpha1.ConditionAccepted, metav1.ConditionTrue, "Served")
	for _, c := range dead.Conditions {
		if c.Type == ConditionRepositoryFileValid || c.Type == ConditionInSync {
			t.Fatalf("a policy has no repository file: %+v", c)
		}
	}

	docs := out.MergePolicies["docs-links"]
	c = want(t, docs.Conditions, v1alpha1.ConditionAccepted, metav1.ConditionFalse, v1alpha1.ReasonInvalid)
	if !strings.HasPrefix(c.Message, "serving generation 3; generation 4 refused") {
		t.Fatalf("docs-links Accepted %q", c.Message)
	}
	if docs.ConsumerCount != 2 || docs.CurrentCount != 0 || docs.LiveCount != 1 || docs.Consumers[1].ServedGeneration != 3 {
		t.Fatalf("docs-links %+v", docs)
	}
}

// A long binding message is cut to the schema's 1024 characters.
func TestDesiredBindingMessageBounded(t *testing.T) {
	in, repos, policies := bindingsWorld()
	in.Outcomes[0].Bindings[1].Message = strings.Repeat("x", 2000)
	out := Desired(in, nil, repos, policies, nil, metav1.NewTime(time.Now()))
	if n := len(binding(t, out.Repositories["ai-native-ref"], "dead-links").Message); n != 1024 {
		t.Fatalf("message of %d characters", n)
	}
}

// consumers[] holds at most the CRD's 64 entries, or Status().Update is refused and the status
// freezes; the counts are over every consumer.
func TestDesiredConsumersBounded(t *testing.T) {
	in, repos, policies := bindingsWorld()
	var consumers []resources.BindingOutcome
	for i := range 65 {
		consumers = append(consumers, resources.BindingOutcome{Repository: fmt.Sprintf("r%02d", i), Name: "dead-links", Mode: "live",
			PolicyGeneration: 4, Accepted: true, Served: true})
	}
	in.Outcomes[2].Consumers = consumers
	p := Desired(in, nil, repos, policies, nil, now).MergePolicies["dead-links"]
	if len(p.Consumers) != maxConsumers || p.ConsumerCount != 65 || p.CurrentCount != 65 || p.LiveCount != 65 {
		t.Fatalf("%d consumers listed, counts %d %d %d", len(p.Consumers), p.ConsumerCount, p.CurrentCount, p.LiveCount)
	}
}

// A live binding that serves nothing merges nothing: the policy's liveCount, like the Repository's,
// counts only served live consumers.
func TestDesiredPolicyLiveCountNeedsServed(t *testing.T) {
	in, repos, policies := bindingsWorld()
	in.Outcomes[2].Consumers = []resources.BindingOutcome{
		{Repository: "a", Name: "dead-links", Mode: "live", Reason: config.ReasonMissingParameter},
		{Repository: "b", Name: "dead-links", Mode: "live", PolicyGeneration: 4, Accepted: true, Served: true},
	}
	if p := Desired(in, nil, repos, policies, nil, now).MergePolicies["dead-links"]; p.LiveCount != 1 {
		t.Fatalf("liveCount %d, want 1", p.LiveCount)
	}
}

// D10: a cut-over repository's demoted live class is written to Repository.status.classes[] with
// servedMode=shadow, reason=relaxed and demotedHash so restarts keep the demotion.
func TestDesiredPersistsDemotedClass(t *testing.T) {
	const repo = "Smana/cloud-native-ref"
	c := cfg(config.Repository{
		Name:           repo,
		ClassAuthority: config.ClassAuthorityRepository,
		Classes:        map[string]config.Class{"docs-links": {Shadow: true}},
	})
	c.PolicyManagement = config.PolicyManagement{Stage: config.StageManage}
	in := Inputs{
		Config:   c,
		GitHubUp: true,
		Outcomes: []configsource.Outcome{
			{Kind: resources.KindRepository, Name: "cloud-native-ref", Repository: repo, ObservedGeneration: 1, ServedGeneration: 1, Accepted: true},
		},
		Demoted: func(r string) map[string]mergepolicy.Demotion {
			if r != repo {
				return nil
			}
			return map[string]mergepolicy.Demotion{
				"docs-links": {Hash: "abc123", Why: []string{"maxModifiedLines raised or removed"}},
			}
		},
	}
	r := repoObj("cloud-native-ref", repo, 1)
	r.Spec.ClassAuthority = config.ClassAuthorityRepository
	out := Desired(in, nil, []v1alpha1.Repository{r}, nil, nil, now)
	st := out.Repositories["cloud-native-ref"]
	b := binding(t, st, "docs-links")
	if b.Mode != config.ModeLive || b.ServedMode != config.ModeShadow || b.Reason != "relaxed" ||
		b.DemotedHash != "abc123" || !b.Accepted || !strings.Contains(b.Message, "maxModifiedLines") {
		t.Fatalf("unexpected demoted BindingStatus: %+v", b)
	}
}

// A repository's own file has a row per policy too, and each row keeps the version last served
// live, a demoted one's included: what the next start compares the file with.
func TestDesiredKeepsTheVersionLastServedLive(t *testing.T) {
	const repo = "Smana/cloud-native-ref"
	docs, links, small := config.Class{Live: true, MaxModifiedLines: 10}, config.Class{Live: true, MaxModifiedLines: 5}, config.Class{Shadow: true}
	held := links
	held.Live, held.Shadow, held.MaxModifiedLines = false, true, 50
	c := cfg(config.Repository{Name: repo, ClassAuthority: config.ClassAuthorityRepository,
		Classes: map[string]config.Class{"docs": docs, "links": held, "small": small}})
	c.PolicyManagement = config.PolicyManagement{Stage: config.StageManage}
	in := Inputs{
		Config: c, GitHubUp: true,
		Outcomes: []configsource.Outcome{{Kind: resources.KindRepository, Name: "cloud-native-ref", Repository: repo, ObservedGeneration: 1, ServedGeneration: 1, Accepted: true}},
		Demoted: func(string) map[string]mergepolicy.Demotion {
			return map[string]mergepolicy.Demotion{"links": {Hash: "abc123"}}
		},
		LastLive: func(string) map[string]config.Class { return map[string]config.Class{"docs": docs, "links": links} },
	}
	st := Desired(in, nil, []v1alpha1.Repository{repoObj("cloud-native-ref", repo, 1)}, nil, nil, now).Repositories["cloud-native-ref"]
	for name, want := range map[string]struct {
		mode, served string
		live         *config.Class
	}{
		"docs":  {config.ModeLive, config.ModeLive, &docs},
		"links": {config.ModeLive, config.ModeShadow, &links},
		"small": {config.ModeShadow, config.ModeShadow, nil},
	} {
		b := binding(t, st, name)
		if b.Mode != want.mode || b.ServedMode != want.served || (b.LiveClass != "") != (want.live != nil) {
			t.Fatalf("%s: %+v", name, b)
		}
		if want.live == nil {
			continue
		}
		if got, err := mergepolicy.ParseClass(b.LiveClass); err != nil || got.MaxModifiedLines != want.live.MaxModifiedLines || !got.Live {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
	}
	if len(st.Classes) != 3 || st.ClassCount != 3 || st.LiveCount != 1 {
		t.Fatalf("%d rows, counts %d %d", len(st.Classes), st.ClassCount, st.LiveCount)
	}
	// A pass before the file's first read keeps what the last process served live.
	c.Repositories[0].Classes, in.Demoted = nil, nil
	st = Desired(in, nil, []v1alpha1.Repository{repoObj("cloud-native-ref", repo, 1)}, nil, nil, now).Repositories["cloud-native-ref"]
	if b := binding(t, st, "docs"); b.LiveClass == "" || b.ServedMode != config.ModeDisabled || len(st.Classes) != 2 {
		t.Fatalf("%+v", st.Classes)
	}
}
