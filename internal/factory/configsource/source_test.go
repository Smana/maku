// SPDX-License-Identifier: Apache-2.0

package configsource

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	toolscache "k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/resources"
	"github.com/Smana/maku/internal/factory/upkeep"
)

const ns = "agent-system"

func file(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/file.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func scheme() *runtime.Scheme {
	s := runtime.NewScheme()
	_ = v1alpha1.AddToScheme(s)
	_ = corev1.AddToScheme(s)
	return s
}

func repoObj(name, repository string, gen int64) *v1alpha1.Repository {
	return &v1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Generation: gen},
		Spec:       v1alpha1.RepositorySpec{FactoryRef: "aws-0", Repository: repository, Maintainers: []string{"Smana"}, TriggerLabel: "factory/ready"},
	}
}

// fileMerge is the file's merge settings, Smana/cloud-native-ref's.
func fileMerge(t *testing.T) config.Merge {
	t.Helper()
	c, err := config.Parse(file(t))
	if err != nil {
		t.Fatal(err)
	}
	return c.RepositoryFor("Smana/cloud-native-ref").Merge
}

// servedObjs are a Repository at gen, with the file's merge, bound to docs-links, revert and docs
// (the classes Parse needs, OD-8, and one more), and those three policies at policyGen.
func servedObjs(t *testing.T, name, repository string, gen, policyGen int64) []client.Object {
	t.Helper()
	merge := fileMerge(t)
	r := repoObj(name, repository, gen)
	r.Spec.Merge = &merge
	r.Spec.MergePolicies = []config.Binding{
		{Name: "docs-links", Mode: config.ModeShadow, HoldoutChecks: []string{"validate"}},
		{Name: "revert", Mode: config.ModeShadow, HoldoutChecks: []string{"validate"}},
		{Name: "docs", Mode: config.ModeDisabled},
	}
	holdout := config.PolicySpec{}
	return []client.Object{r, classPolicyObj("docs-links", policyGen, holdout), classPolicyObj("revert", policyGen, holdout),
		classPolicyObj("docs", policyGen, config.PolicySpec{})}
}

// breakRepository makes a Repository Parse refuses: a schedule of a class it does not bind.
func breakRepository(r *v1alpha1.Repository) {
	r.Spec.Schedules = []config.Schedule{{Name: "s", Cron: "0 6 * * 1", Class: "nothing-binds-this", Text: "a schedule"}}
}

func source(t *testing.T, objs ...client.Object) (*Source, client.Client) {
	t.Helper()
	c := fake.NewClientBuilder().WithScheme(scheme()).WithObjects(objs...).Build()
	return &Source{Reader: c, Namespace: ns, File: file(t), Log: slog.New(slog.DiscardHandler)}, c
}

func outcome(t *testing.T, s *Source, k resources.Kind, name string) Outcome {
	t.Helper()
	for _, o := range outs(s) {
		if o.Kind == k && o.Name == name {
			return o
		}
	}
	t.Fatalf("no outcome for %s/%s in %+v", k, name, outs(s))
	return Outcome{}
}

func TestSyncServesTheFileAloneWithNoObjects(t *testing.T) {
	s, _ := source(t)
	if err := s.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg := s.Live.Current()
	if len(cfg.Repos()) != 1 {
		t.Fatalf("repos: %+v", cfg.Repos())
	}
	if cfg.Generations.Repos != nil || cfg.Generations.Factory != 0 {
		t.Fatalf("generations must be zero with the file alone: %+v", cfg.Generations)
	}
	if len(outs(s)) != 0 {
		t.Fatalf("outcomes: %+v", outs(s))
	}
}

func TestSyncAddsARepository(t *testing.T) {
	s, _ := source(t, servedObjs(t, "other", "Smana/Other", 3, 5)...)
	if err := s.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg := s.Live.Current()
	if len(cfg.Repos()) != 2 {
		t.Fatalf("repos: %+v", cfg.Repos())
	}
	if f, r := cfg.GenerationsFor("smana/other"); f != 0 || r != 3 {
		t.Fatalf("generations: %d %d", f, r)
	}
	if p, r, bound := cfg.ClassGenerations("smana/other", "docs-links"); p != 5 || r != 3 || !bound {
		t.Fatalf("docs-links generations: %d %d %v", p, r, bound)
	}
	if g := cfg.Generations.Repos["smana/other"]; g.RepositoryName != "other" || g.Classes["docs-links"].PolicyName != "docs-links" {
		t.Fatalf("names: %+v", g)
	}
	if o := outcome(t, s, resources.KindRepository, "other"); !o.Accepted || o.ServedGeneration != 3 || o.ObservedGeneration != 3 {
		t.Fatalf("outcome: %+v", o)
	}
	all := outs(s)
	if all[0].Kind != resources.KindMergePolicy || all[len(all)-1].Kind != resources.KindRepository {
		t.Fatalf("outcomes must sort by kind: %+v", all)
	}
}

// A repository added past the limit is refused, and every one that was served stays.
func TestSyncPastTheLimitKeepsWhatIsServed(t *testing.T) {
	first := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	objs := servedObjs(t, "m00", "Smana/m00", 1, 1)
	objs[0].SetCreationTimestamp(metav1.NewTime(first))
	for i := range config.MaxRepositories - 2 { // the file holds one, and m00 is there
		r := servedObjs(t, fmt.Sprintf("m%02d", i+1), fmt.Sprintf("Smana/m%02d", i+1), 1, 1)[0]
		r.SetCreationTimestamp(metav1.NewTime(first))
		objs = append(objs, r)
	}
	s, c := source(t, objs...)
	if err := s.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	served := s.Live.Current().Repos()
	if len(served) != config.MaxRepositories {
		t.Fatalf("%d repositories are served, want %d", len(served), config.MaxRepositories)
	}
	added := servedObjs(t, "z-new", "Smana/z-new", 1, 1)[0]
	added.SetCreationTimestamp(metav1.NewTime(first.AddDate(0, 0, 9)))
	if err := c.Create(t.Context(), added); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
		if o := outcome(t, s, resources.KindRepository, "z-new"); o.Accepted || !strings.Contains(o.Message, "its limit") {
			t.Fatalf("the new repository: %+v", o)
		}
		if got := s.Live.Current().Repos(); len(got) != len(served) || s.Live.Current().RepositoryFor("Smana/m00") == nil {
			t.Fatalf("%d repositories are served after the new one, want the %d of before", len(got), len(served))
		}
	}
}

func TestSyncKeepsTheLastGoodVersion(t *testing.T) {
	ctx := t.Context()
	s, c := source(t, servedObjs(t, "other", "Smana/Other", 1, 1)...)
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	var r v1alpha1.Repository
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: "other"}, &r); err != nil {
		t.Fatal(err)
	}
	r.Generation = 2
	r.Spec.MergePolicies = r.Spec.MergePolicies[:2] // docs unbound
	breakRepository(&r)
	if err := c.Update(ctx, &r); err != nil {
		t.Fatal(err)
	}
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := s.Live.Current()
	if _, ok := cfg.RepositoryFor("Smana/Other").Classes["docs-links"]; !ok {
		t.Fatalf("generation 1's classes must still be served: %+v", cfg.RepositoryFor("Smana/Other").Classes)
	}
	if _, rg := cfg.GenerationsFor("Smana/Other"); rg != 1 {
		t.Fatalf("generation: %d", rg)
	}
	o := outcome(t, s, resources.KindRepository, "other")
	if o.Accepted || o.ServedGeneration != 1 || o.ObservedGeneration != 2 || o.Reason != v1alpha1.ReasonInvalid || o.Message == "" {
		t.Fatalf("outcome: %+v", o)
	}
	if p := outcome(t, s, resources.KindMergePolicy, "docs"); !p.Accepted {
		t.Fatalf("the policy is still served: %+v", p)
	}
}

func TestSyncDropsADeletedObject(t *testing.T) {
	ctx := t.Context()
	objs := servedObjs(t, "other", "Smana/Other", 1, 1)
	s, c := source(t, objs...)
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if len(s.Live.Current().Repos()) != 2 {
		t.Fatal("repository not served")
	}
	for _, o := range objs {
		if err := c.Delete(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(s.Live.Current().Repos()); n != 1 {
		t.Fatalf("a deleted object is meant to go: %d repos", n)
	}
	if s.Live.Current().Generations.Repos != nil {
		t.Fatalf("generations: %+v", s.Live.Current().Generations)
	}
	if len(outs(s)) != 0 || len(s.lastGood) != 0 {
		t.Fatalf("outcomes %+v lastGood %+v", outs(s), s.lastGood)
	}
}

func TestSyncAtStartupWithNothingServableFails(t *testing.T) {
	manifests, residual, err := resources.Migrate(file(t), ns)
	if err != nil {
		t.Fatal(err)
	}
	objs, err := resources.Decode(manifests)
	if err != nil {
		t.Fatal(err)
	}
	var cs []client.Object
	for _, o := range objs {
		switch o.Kind {
		case resources.KindFactory:
			o.Spec["caps"] = map[string]any{"activeTasks": -1}
			var f v1alpha1.Factory
			f.Name, f.Namespace, f.Generation = o.Name, ns, 1
			if err := specInto(o.Spec, &f.Spec); err != nil {
				t.Fatal(err)
			}
			cs = append(cs, &f)
		case resources.KindRepository:
			var r v1alpha1.Repository
			r.Name, r.Namespace, r.Generation = o.Name, ns, 1
			if err := specInto(o.Spec, &r.Spec); err != nil {
				t.Fatal(err)
			}
			cs = append(cs, &r)
		case resources.KindMergePolicy:
			var p v1alpha1.MergePolicy
			p.Name, p.Namespace, p.Generation = o.Name, ns, 1
			if err := specInto(o.Spec, &p.Spec); err != nil {
				t.Fatal(err)
			}
			cs = append(cs, &p)
		}
	}
	s, _ := source(t, cs...)
	s.File = residual
	if err := s.Sync(t.Context()); err == nil {
		t.Fatal("Sync must fail when nothing can be served at startup")
	}
	if s.Live != nil {
		t.Fatal("Live must stay nil")
	}
	var found bool
	for _, o := range outs(s) {
		if o.Kind == resources.KindFactory && !o.Accepted && o.Reason == v1alpha1.ReasonInvalid {
			found = true
		}
	}
	if !found {
		t.Fatalf("the refusals are still reported: %+v", outs(s))
	}
}

func TestSyncKeepsTheCurrentConfigWhenLaterNothingIsServable(t *testing.T) {
	ctx := t.Context()
	s, c := source(t)
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	prev := s.Live.Current()
	// A broken file makes Assemble fail while a config is already published.
	s.File = []byte("factory: [")
	if err := s.Sync(ctx); err != nil {
		t.Fatalf("after startup an error keeps the current config: %v", err)
	}
	if s.Live.Current() != prev {
		t.Fatal("the config must be kept")
	}
	_ = c
}

func specInto(spec map[string]any, into any) error {
	b, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, into)
}

type noCRDs struct{ client.Reader }

func (noCRDs) List(context.Context, client.ObjectList, ...client.ListOption) error {
	return &meta.NoKindMatchError{GroupKind: schema.GroupKind{Group: "maku.ogenki.io", Kind: "Factory"}}
}

func TestSyncWithoutCRDsRunsFromTheFile(t *testing.T) {
	var sb strings.Builder
	s := &Source{Reader: noCRDs{}, Namespace: ns, File: file(t), Log: slog.New(slog.NewTextHandler(&sb, nil))}
	for range 2 {
		if err := s.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.Live.Current().Repos()) != 1 {
		t.Fatal("the file alone must serve")
	}
	if n := strings.Count(sb.String(), "CRDs"); n != 1 {
		t.Fatalf("must log once, logged %d times:\n%s", n, sb.String())
	}
}

func TestKickCoalesces(t *testing.T) {
	s, _ := source(t)
	s.Kick()
	s.Kick()
	s.Kick()
	if len(s.kickCh()) != 1 {
		t.Fatal("kicks must coalesce")
	}
}

// A first-pass refusal whose last good version was not served in the end is not accepted, even
// at generation 0, where an unserved object's zero ServedGeneration equals its own.
func TestARefusedObjectNotServedIsNotAcceptedAtGenerationZero(t *testing.T) {
	listed := []resources.Object{{Kind: resources.KindRepository, Name: "a", Generation: 0}}
	first := map[key]resources.Refusal{{resources.KindRepository, "a"}: {Kind: resources.KindRepository, Name: "a",
		Reason: v1alpha1.ReasonInvalid, Message: "bad"}}
	out := outcomes(listed, resources.Result{}, first, nil)
	if len(out) != 1 || out[0].Accepted || out[0].Reason != v1alpha1.ReasonInvalid || out[0].Message != "bad" {
		t.Fatalf("outcome %+v, want refused with its first-pass reason", out)
	}
}

// A MergePolicy or Routine no served Repository binds records no generations, under "" or anywhere.
func TestGenerationsIgnoreAnUnboundPolicy(t *testing.T) {
	g := generations([]resources.Object{
		{Kind: resources.KindMergePolicy, Name: "p", Generation: 3, Spec: map[string]any{}},
		{Kind: resources.KindRoutine, Name: "r", Generation: 2, Spec: map[string]any{}},
	}, nil, nil)
	if len(g.Repos) != 0 {
		t.Fatalf("generations %+v, want none for an unbound policy or routine", g.Repos)
	}
}

// outs are s's outcomes, without the Sync's completion.
func outs(s *Source) []Outcome {
	o, _ := s.Outcomes()
	return o
}

// toggleCRDs lists as a cluster without the CRDs until they are installed.
type toggleCRDs struct {
	client.Reader
	installed bool
}

func (r *toggleCRDs) List(ctx context.Context, l client.ObjectList, o ...client.ListOption) error {
	if !r.installed {
		return noCRDs{}.List(ctx, l)
	}
	return r.Reader.List(ctx, l, o...)
}

// CRDsAbsent is the last Sync's finding: it turns false once the CRDs are installed.
func TestCRDsAbsentFollowsTheLastSync(t *testing.T) {
	base, _ := source(t)
	r := &toggleCRDs{Reader: base.Reader}
	s := &Source{Reader: r, Namespace: ns, File: file(t)}
	if err := s.Sync(t.Context()); err != nil || !s.CRDsAbsent() {
		t.Fatalf("err %v, CRDsAbsent %v: want absent", err, s.CRDsAbsent())
	}
	r.installed = true
	if err := s.Sync(t.Context()); err != nil || s.CRDsAbsent() {
		t.Fatalf("err %v, CRDsAbsent %v: want present", err, s.CRDsAbsent())
	}
}

// #448: a refused generation is logged once, at WARN, with the kind, name, generation and the
// first error; a resync that finds it refused again says nothing more.
func TestSyncLogsARefusedGenerationOnce(t *testing.T) {
	ctx := t.Context()
	s, c := source(t, servedObjs(t, "other", "Smana/Other", 1, 1)...)
	var logs strings.Builder
	s.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	var r v1alpha1.Repository
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: "other"}, &r); err != nil {
		t.Fatal(err)
	}
	r.Generation = 2
	breakRepository(&r)
	if err := c.Update(ctx, &r); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	out := logs.String()
	if n := strings.Count(out, "generation refused"); n != 1 {
		t.Fatalf("%d refusal lines, want 1:\n%s", n, out)
	}
	for _, w := range []string{"level=WARN", "kind=Repository", "name=other", "generation=2", "serving=1", "nothing-binds-this"} {
		if !strings.Contains(out, w) {
			t.Fatalf("log lacks %q:\n%s", w, out)
		}
	}
}

func TestHandlerConfigMapResourceVersionAndFilter(t *testing.T) {
	s, _ := source(t)
	h := s.handler()
	drainKick := func() bool {
		select {
		case <-s.kickCh():
			return true
		default:
			return false
		}
	}

	bindingsCM := func(rv string) *corev1.ConfigMap {
		return &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:            upkeep.BindingsConfigMap,
				Namespace:       ns,
				Generation:      0,
				ResourceVersion: rv,
			},
		}
	}
	otherCM := func(name, rv string) *corev1.ConfigMap {
		return &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:            name,
				Namespace:       ns,
				Generation:      0,
				ResourceVersion: rv,
			},
		}
	}

	// Unrelated ConfigMaps never kick.
	h.AddFunc(otherCM("agent-factory-stop", "1"))
	h.UpdateFunc(otherCM("agent-factory-stop", "1"), otherCM("agent-factory-stop", "2"))
	h.DeleteFunc(otherCM("agent-factory-stop", "2"))
	if drainKick() {
		t.Fatal("unrelated ConfigMap events must not kick")
	}

	// BindingsConfigMap Add kicks.
	h.AddFunc(bindingsCM("1"))
	if !drainKick() {
		t.Fatal("BindingsConfigMap Add must kick")
	}

	// BindingsConfigMap Update with unchanged ResourceVersion does not kick.
	h.UpdateFunc(bindingsCM("1"), bindingsCM("1"))
	if drainKick() {
		t.Fatal("BindingsConfigMap Update with same ResourceVersion must not kick")
	}

	// BindingsConfigMap Update with changed ResourceVersion (Generation=0) kicks.
	h.UpdateFunc(bindingsCM("1"), bindingsCM("2"))
	if !drainKick() {
		t.Fatal("BindingsConfigMap Update with new ResourceVersion must kick even when Generation=0")
	}

	// BindingsConfigMap Delete tombstone kicks.
	h.DeleteFunc(toolscache.DeletedFinalStateUnknown{Obj: bindingsCM("2")})
	if !drainKick() {
		t.Fatal("BindingsConfigMap Delete tombstone must kick")
	}
}

func TestSyncMergesUIBindingsWhenUIWriteEnabled(t *testing.T) {
	objs := servedObjs(t, "other", "Smana/Other", 1, 1)
	rt := &v1alpha1.Routine{
		ObjectMeta: metav1.ObjectMeta{Name: "doc-drift", Namespace: ns, Generation: 1, Labels: map[string]string{v1alpha1.LabelCatalog: "true"}},
		Spec: v1alpha1.RoutineSpec{
			RoutineSpec: config.RoutineSpec{
				DefaultPrompt: "Check docs drift.",
				Probe:         config.ProbeSpec{Kind: config.ProbeNone},
			},
		},
	}
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: upkeep.BindingsConfigMap, Namespace: ns},
		Data: map[string]string{
			"smana__other.json": `{"repository":"Smana/Other","routines":[{"name":"doc-drift","mode":"propose","cron":"0 4 * * 1"}]}`,
		},
	}
	objs = append(objs, rt, cm)

	// With uiWrite omitted/false, ConfigMap bindings are ignored.
	sOff, _ := source(t, objs...)
	if err := sOff.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rc := sOff.Live.Current().RepositoryFor("Smana/Other"); rc == nil || len(rc.ResolvedRoutines) != 0 {
		t.Fatalf("uiWrite false must ignore ConfigMap bindings: %+v", rc)
	}

	// With uiWrite: true in base config, ConfigMap bindings are merged.
	sOn, _ := source(t, objs...)
	sOn.File = append(slices.Clone(file(t)), []byte("\nroutines:\n  uiWrite: true\n")...)
	if err := sOn.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	rc := sOn.Live.Current().RepositoryFor("Smana/Other")
	if rc == nil || len(rc.ResolvedRoutines) != 1 || rc.ResolvedRoutines["doc-drift"].Mode != config.RoutineModePropose || !rc.UIRoutines["doc-drift"] {
		t.Fatalf("uiWrite true did not merge ConfigMap bindings: %+v", rc)
	}
}

// A Factory edit that adds a tester takes away a Repository nobody touched: the log and the Repository's condition
// name the repository and the workflow, and the others stay served.
func TestAFactoryEditSaysWhichRepositoryItDrops(t *testing.T) {
	ctx := t.Context()
	manifests, _, err := resources.Migrate(file(t), ns)
	if err != nil {
		t.Fatal(err)
	}
	objs, err := resources.Decode(manifests)
	if err != nil {
		t.Fatal(err)
	}
	f := &v1alpha1.Factory{}
	for _, o := range objs {
		if o.Kind == resources.KindFactory {
			f.Name, f.Namespace, f.Generation = o.Name, ns, 1
			if err := specInto(o.Spec, &f.Spec); err != nil {
				t.Fatal(err)
			}
		}
	}
	workflow := func(stages ...config.StageDef) {
		f.Spec.Workflows = map[string]config.HarnessProfile{"ours": {Budget: "standard", Stages: append(stages, config.StageDef{Role: "implementer"})}}
	}
	workflow()
	served := servedObjs(t, "other", "Smana/Other", 1, 1)
	served[0].(*v1alpha1.Repository).Spec.Workflow = config.RepositoryWorkflow{Default: "ours"}
	s, c := source(t, append(served, f)...)
	var logs strings.Builder
	s.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if s.Live.Current().RepositoryFor("Smana/Other") == nil {
		t.Fatal("setup: Smana/Other is not served")
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(f), f); err != nil {
		t.Fatal(err)
	}
	f.Generation = 2
	workflow(config.StageDef{Role: "tester"})
	if err := c.Update(ctx, f); err != nil {
		t.Fatal(err)
	}
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	o := outcome(t, s, resources.KindRepository, "other")
	if o.Accepted || o.Reason != v1alpha1.ReasonInvalid {
		t.Fatalf("outcome %+v", o)
	}
	if s.Live.Current().RepositoryFor("Smana/cloud-native-ref") == nil || !outcome(t, s, resources.KindFactory, "aws-0").Accepted {
		t.Fatalf("the edit took more than the repository away: %+v", outs(s))
	}
	for where, said := range map[string]string{"condition": o.Message, "log": logs.String()} {
		for _, w := range []string{"Smana/Other", "workflow ours always runs the tester", "merge.contractCheck"} {
			if !strings.Contains(said, w) {
				t.Errorf("the %s lacks %q:\n%s", where, w, said)
			}
		}
	}
}
