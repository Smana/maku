// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/Smana/maku/internal/factory/config"
)

type fakeLogs struct {
	b     []byte
	err   error
	calls atomic.Int32
}

func (f *fakeLogs) JobLog(_ context.Context, _, _ string, limit int64) ([]byte, error) {
	f.calls.Add(1)
	if limit != MaxReport+1 {
		return nil, errors.New("limit")
	}
	return f.b, f.err
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func omitted(t *testing.T) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(fixture(t, "clean.json"), &m); err != nil {
		t.Fatal(err)
	}
	m["skills_omitted"] = 1
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func scanInput() Input {
	return Input{Repo: "o/r", Number: 7, Head: "abc123", Files: map[string][]byte{"clean-skill/SKILL.md": []byte("# lint\n")}}
}

func ciliumDeny(ns string) *unstructured.Unstructured {
	return ciliumPolicy(ns, map[string]any{
		"endpointSelector": map[string]any{
			"matchExpressions": []any{
				map[string]any{"key": LabelKey, "operator": "Exists"},
			},
		},
		"ingressDeny": []any{
			map[string]any{"fromEntities": []any{"all"}},
		},
		"egressDeny": []any{
			map[string]any{"toEntities": []any{"all"}},
		},
	})
}

func ciliumPolicy(ns string, spec map[string]any) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion("cilium.io/v2")
	u.SetKind("CiliumNetworkPolicy")
	u.SetName(DenyPolicyName)
	u.SetNamespace(ns)
	if spec != nil {
		u.Object["spec"] = spec
	}
	return u
}

func netpolDeny(ns string) *networkingv1.NetworkPolicy {
	return &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: DenyPolicyName, Namespace: ns},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{
				MatchExpressions: []metav1.LabelSelectorRequirement{{Key: LabelKey, Operator: metav1.LabelSelectorOpExists}},
			},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress},
		},
	}
}

func scheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{batchv1.AddToScheme, corev1.AddToScheme, networkingv1.AddToScheme} {
		if err := add(s); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// record is what the fake API server saw.
type record struct {
	mu      sync.Mutex
	creates []string // kinds, in order
	live    int      // Jobs created and not yet deleted
	maxLive int
}

func (r *record) created(kind string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.creates = append(r.creates, kind)
	if kind == "Job" {
		r.live++
		r.maxLive = max(r.maxLive, r.live)
	}
}

func (r *record) deleted() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.live--
}

func (r *record) kinds() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.creates...)
}

// newClient is a fake API server whose created Jobs carry cond (none: they stay active).
func newClient(t *testing.T, rec *record, cond batchv1.JobConditionType, reason string, objs ...client.Object) client.Client {
	t.Helper()
	return fake.NewClientBuilder().WithScheme(scheme(t)).WithObjects(objs...).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			switch o := o.(type) {
			case *batchv1.Job:
				if cond != "" {
					o.Status.Conditions = []batchv1.JobCondition{{Type: cond, Status: corev1.ConditionTrue, Reason: reason}}
				}
				if err := c.Create(ctx, o, opts...); err != nil {
					return err
				}
				rec.created("Job")
				return nil
			case *corev1.ConfigMap:
				if err := c.Create(ctx, o, opts...); err != nil {
					return err
				}
				rec.created("ConfigMap")
				return nil
			}
			return c.Create(ctx, o, opts...)
		},
		Delete: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.DeleteOption) error {
			err := c.Delete(ctx, o, opts...)
			if _, ok := o.(*batchv1.Job); ok && err == nil {
				rec.deleted()
			}
			return err
		},
	}).Build()
}

// stepClock advances by step on every read, so a wait reaches its deadline in a few polls.
func stepClock(step time.Duration) func() time.Time {
	var mu sync.Mutex
	t := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		t = t.Add(step)
		return t
	}
}

func newRunner(c client.Client, logs LogReader, sp JobSpec, slots int) *Runner {
	return &Runner{Client: c, Logs: logs, Spec: sp, Slots: make(chan struct{}, slots), Now: stepClock(time.Second),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func countKind(t *testing.T, c client.Client, list client.ObjectList) int {
	t.Helper()
	if err := c.List(context.Background(), list, client.InNamespace(spec().Namespace)); err != nil {
		t.Fatal(err)
	}
	switch l := list.(type) {
	case *batchv1.JobList:
		return len(l.Items)
	case *corev1.ConfigMapList:
		return len(l.Items)
	}
	t.Fatalf("list %T", list)
	return 0
}

func TestRunnerScan(t *testing.T) {
	ns := spec().Namespace
	npSpec := spec()
	npSpec.Isolation = config.SkillScanIsolationNetworkPolicy
	big := scanInput()
	big.Files["clean-skill/big.bin"] = bytes.Repeat([]byte{0xff}, int(spec().MaxInputBytes))
	two := scanInput()
	two.Files["other/SKILL.md"] = []byte("# other\n")
	bad := scanInput()
	bad.Files["../escape"] = []byte("x")

	for name, tc := range map[string]struct {
		spec      JobSpec
		in        Input
		policy    []client.Object
		cond      batchv1.JobConditionType
		reason    string
		logs      *fakeLogs
		clock     func() time.Time
		want      Outcome
		code      string
		created   bool
		readsLogs bool
	}{
		"a clean scan": {policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobComplete,
			logs: &fakeLogs{b: fixture(t, "clean.json")}, want: OutcomeClean, created: true, readsLogs: true},
		"a high finding": {policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobComplete,
			logs: &fakeLogs{b: fixture(t, "high.json")}, want: OutcomeHigh, created: true, readsLogs: true},
		"networkpolicy isolation finds its deny policy": {spec: npSpec, policy: []client.Object{netpolDeny(ns)},
			cond: batchv1.JobComplete, logs: &fakeLogs{b: fixture(t, "clean.json")}, want: OutcomeClean, created: true, readsLogs: true},
		"no cilium deny policy fails closed": {cond: batchv1.JobComplete, logs: &fakeLogs{b: fixture(t, "clean.json")},
			code: FailNotRun},
		"a networkpolicy deny does not stand in for cilium's": {policy: []client.Object{netpolDeny(ns)},
			cond: batchv1.JobComplete, logs: &fakeLogs{}, code: FailNotRun},
		"no networkpolicy deny fails closed": {spec: npSpec, policy: []client.Object{ciliumDeny(ns)},
			cond: batchv1.JobComplete, logs: &fakeLogs{}, code: FailNotRun},
		"the job failed": {policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobFailed, reason: "BackoffLimitExceeded",
			logs: &fakeLogs{}, code: FailJobFailed, created: true},
		"the job's own deadline passed": {policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobFailed, reason: "DeadlineExceeded",
			logs: &fakeLogs{}, code: FailTimeout, created: true},
		"the deadline passed": {policy: []client.Object{ciliumDeny(ns)}, logs: &fakeLogs{}, clock: stepClock(time.Minute),
			code: FailTimeout, created: true},
		"the log does not read": {policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobComplete,
			logs: &fakeLogs{err: errors.New("boom")}, code: FailLogUnreadable, created: true, readsLogs: true},
		"a truncated report": {policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobComplete,
			logs: &fakeLogs{b: fixture(t, "clean.json")[:40]}, code: FailLogUnreadable, created: true, readsLogs: true},
		"an empty log": {policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobComplete,
			logs: &fakeLogs{b: nil}, code: FailLogUnreadable, created: true, readsLogs: true},
		"skills omitted by the scanner": {policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobComplete,
			logs: &fakeLogs{b: omitted(t)}, code: FailInputTooLarge, created: true, readsLogs: true},
		"a report that leaves an input directory out": {in: two, policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobComplete,
			logs: &fakeLogs{b: fixture(t, "clean.json")}, code: FailJobFailed, created: true, readsLogs: true},
		"input too large": {in: big, policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobComplete,
			logs: &fakeLogs{}, code: FailInputTooLarge},
		"an invalid path": {in: bad, policy: []client.Object{ciliumDeny(ns)}, cond: batchv1.JobComplete,
			logs: &fakeLogs{}, code: FailInputUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			sp := tc.spec
			if sp.Namespace == "" {
				sp = spec()
			}
			in := tc.in
			if in.Files == nil {
				in = scanInput()
			}
			rec := &record{}
			c := newClient(t, rec, tc.cond, tc.reason, tc.policy...)
			r := newRunner(c, tc.logs, sp, 1)
			if tc.clock != nil {
				r.Now = tc.clock
			}
			rep, f := r.Scan(context.Background(), in)
			switch {
			case tc.code != "":
				if f == nil || f.Code != tc.code {
					t.Fatalf("failure = %+v, want %q", f, tc.code)
				}
			case f != nil || rep.Outcome() != tc.want:
				t.Fatalf("Scan = %q, %+v; want %q", rep.Outcome(), f, tc.want)
			}
			kinds := rec.kinds()
			if !tc.created && len(kinds) != 0 {
				t.Fatalf("created %v, want nothing", kinds)
			}
			if tc.created && (len(kinds) < 2 || kinds[0] != "Job" || kinds[1] != "ConfigMap") {
				t.Fatalf("created %v, want the Job then its ConfigMaps", kinds)
			}
			if (tc.logs.calls.Load() > 0) != tc.readsLogs {
				t.Fatalf("log read %d times, want read %v", tc.logs.calls.Load(), tc.readsLogs)
			}
			if n := countKind(t, c, &batchv1.JobList{}) + countKind(t, c, &corev1.ConfigMapList{}); n != 0 {
				t.Fatalf("%d objects left, want all deleted", n)
			}
		})
	}
}

// TestRunnerConfigMapsOwned pins that the input ConfigMaps are owned by the Job, so a crash after
// their creation leaks nothing: the Job's deletion (or its TTL) takes them.
func TestRunnerConfigMapsOwned(t *testing.T) {
	ns := spec().Namespace
	var owned atomic.Bool
	c := fake.NewClientBuilder().WithScheme(scheme(t)).WithObjects(ciliumDeny(ns)).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			if j, ok := o.(*batchv1.Job); ok {
				j.UID = types.UID("job-uid")
				j.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			}
			if cm, ok := o.(*corev1.ConfigMap); ok {
				refs := cm.OwnerReferences
				owned.Store(len(refs) == 1 && refs[0].Kind == "Job" && refs[0].Name == Name("o/r", 7, "abc123") &&
					refs[0].UID != "" && refs[0].BlockOwnerDeletion != nil && !*refs[0].BlockOwnerDeletion)
			}
			return c.Create(ctx, o, opts...)
		},
	}).Build()
	r := newRunner(c, &fakeLogs{b: fixture(t, "clean.json")}, spec(), 1)
	if _, f := r.Scan(context.Background(), scanInput()); f != nil {
		t.Fatalf("failure %+v", f)
	}
	if !owned.Load() {
		t.Fatal("ConfigMap not owned by its Job")
	}
}

func TestRunnerExistingJob(t *testing.T) {
	ns := spec().Namespace
	in := scanInput()
	objs, err := Build(in, spec())
	if err != nil {
		t.Fatal(err)
	}
	complete := func(j *batchv1.Job) *batchv1.Job {
		j.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
		return j
	}
	mine := complete(objs.Job.DeepCopy())
	other := complete(objs.Job.DeepCopy())
	other.Annotations[AnnotationHead] = "another-head"

	for name, tc := range map[string]struct {
		job       *batchv1.Job
		code      string
		readsLogs bool
	}{
		"its own complete job is read, not created again": {job: mine, readsLogs: true},
		"another head's job is deleted, never read":       {job: other, code: FailJobFailed},
	} {
		t.Run(name, func(t *testing.T) {
			rec := &record{}
			c := newClient(t, rec, "", "", ciliumDeny(ns), tc.job)
			logs := &fakeLogs{b: fixture(t, "clean.json")}
			r := newRunner(c, logs, spec(), 1)
			rep, f := r.Scan(context.Background(), in)
			if tc.code != "" {
				if f == nil || f.Code != tc.code {
					t.Fatalf("failure = %+v, want %q", f, tc.code)
				}
			} else if f != nil || rep.Outcome() != OutcomeClean {
				t.Fatalf("Scan = %q, %+v", rep.Outcome(), f)
			}
			for _, k := range rec.kinds() {
				if k == "Job" {
					t.Fatal("a second Job was created")
				}
			}
			if (logs.calls.Load() > 0) != tc.readsLogs {
				t.Fatalf("log read %d times, want read %v", logs.calls.Load(), tc.readsLogs)
			}
			var j batchv1.Job
			if err := c.Get(context.Background(), client.ObjectKeyFromObject(tc.job), &j); !apierrors.IsNotFound(err) {
				t.Fatalf("job still there: %v", err)
			}
		})
	}
}

func TestRunnerSlots(t *testing.T) {
	ns := spec().Namespace
	rec := &record{}
	firstCreated := make(chan struct{})
	var once sync.Once
	c := fake.NewClientBuilder().WithScheme(scheme(t)).WithObjects(ciliumDeny(ns)).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			j, ok := o.(*batchv1.Job)
			if !ok {
				return c.Create(ctx, o, opts...)
			}
			if j.Annotations[AnnotationHead] == "second" { // the first stays active
				j.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			}
			if err := c.Create(ctx, o, opts...); err != nil {
				return err
			}
			rec.created("Job")
			once.Do(func() { close(firstCreated) })
			return nil
		},
		Delete: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.DeleteOption) error {
			err := c.Delete(ctx, o, opts...)
			if _, ok := o.(*batchv1.Job); ok && err == nil {
				rec.deleted()
			}
			return err
		},
	}).Build()
	r := newRunner(c, &fakeLogs{b: fixture(t, "clean.json")}, spec(), 1)
	r.Now = func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) } // the first never times out

	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	second := scanInput()
	second.Head = "second"
	var wg sync.WaitGroup
	var f1, f2 *Failure
	wg.Go(func() { _, f1 = r.Scan(ctx1, scanInput()) })
	<-firstCreated
	wg.Go(func() { _, f2 = r.Scan(context.Background(), second) })
	time.Sleep(20 * time.Millisecond) // the second waits on the slot meanwhile
	if live := func() int { rec.mu.Lock(); defer rec.mu.Unlock(); return rec.live }(); live != 1 {
		t.Fatalf("%d Jobs live while the first holds the slot, want 1", live)
	}
	cancel1()
	wg.Wait()
	if f1 == nil || f1.Code != FailNotRun {
		t.Fatalf("first = %+v, want not_run", f1)
	}
	if f2 != nil {
		t.Fatalf("second = %+v", f2)
	}
	if rec.maxLive != 1 {
		t.Fatalf("%d Jobs live at once, want 1", rec.maxLive)
	}
}

func TestRunnerContextEndsWaitingForSlot(t *testing.T) {
	rec := &record{}
	c := newClient(t, rec, batchv1.JobComplete, "", ciliumDeny(spec().Namespace))
	r := newRunner(c, &fakeLogs{}, spec(), 1)
	r.Slots <- struct{}{} // taken
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, f := r.Scan(ctx, scanInput()); f == nil || f.Code != FailNotRun {
		t.Fatalf("failure = %+v, want not_run", f)
	}
	if k := rec.kinds(); len(k) != 0 {
		t.Fatalf("created %v", k)
	}
}

// A Job the API server stops answering for was not shown to fail: the scan did not run to an
// answer, which the watcher retries, where a timeout would hold the head for good.
func TestRunnerAnAPIErrorWhileWaitingIsNotRun(t *testing.T) {
	ns := spec().Namespace
	c := fake.NewClientBuilder().WithScheme(scheme(t)).WithObjects(ciliumDeny(ns)).WithInterceptorFuncs(interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, o client.Object, opts ...client.GetOption) error {
			if _, ok := o.(*batchv1.Job); ok {
				return errors.New("boom")
			}
			return c.Get(ctx, key, o, opts...)
		},
	}).Build()
	r := newRunner(c, &fakeLogs{}, spec(), 1)
	r.Now = stepClock(time.Minute)
	if _, f := r.Scan(context.Background(), scanInput()); f == nil || f.Code != FailNotRun {
		t.Fatalf("failure = %+v, want %q", f, FailNotRun)
	}
}

// Security M2: isolated() verifies not only that maku-skill-scan-deny exists, but that its
// selector selects the scan pod via LabelKey and that it denies all egress.
func TestRunnerIsolatedRejectsMisconfiguredPolicies(t *testing.T) {
	ns := spec().Namespace
	npSpec := spec()
	npSpec.Isolation = config.SkillScanIsolationNetworkPolicy
	validSel := map[string]any{"matchExpressions": []any{map[string]any{"key": LabelKey, "operator": "Exists"}}}
	validEgressDeny := []any{map[string]any{"toEntities": []any{"all"}}}
	validNPSel := metav1.LabelSelector{
		MatchExpressions: []metav1.LabelSelectorRequirement{{Key: LabelKey, Operator: metav1.LabelSelectorOpExists}},
	}

	for name, tc := range map[string]struct {
		spec   JobSpec
		policy client.Object
	}{
		"cilium empty spec": {
			policy: ciliumPolicy(ns, nil),
		},
		"cilium empty endpointSelector": {
			policy: ciliumPolicy(ns, map[string]any{"endpointSelector": map[string]any{}, "egressDeny": validEgressDeny}),
		},
		"cilium wrong endpointSelector": {
			policy: ciliumPolicy(ns, map[string]any{
				"endpointSelector": map[string]any{"matchLabels": map[string]any{"app": "other"}},
				"egressDeny":       validEgressDeny,
			}),
		},
		"cilium DoesNotExist endpointSelector": {
			policy: ciliumPolicy(ns, map[string]any{
				"endpointSelector": map[string]any{"matchExpressions": []any{map[string]any{"key": LabelKey, "operator": "DoesNotExist"}}},
				"egressDeny":       validEgressDeny,
			}),
		},
		"cilium extra unmatched label in selector": {
			policy: ciliumPolicy(ns, map[string]any{
				"endpointSelector": map[string]any{
					"matchExpressions": []any{map[string]any{"key": LabelKey, "operator": "Exists"}},
					"matchLabels":      map[string]any{"extra": "missing"},
				},
				"egressDeny": validEgressDeny,
			}),
		},
		"cilium missing egressDeny": {
			policy: ciliumPolicy(ns, map[string]any{"endpointSelector": validSel}),
		},
		"cilium egressDeny without all": {
			policy: ciliumPolicy(ns, map[string]any{
				"endpointSelector": validSel,
				"egressDeny":       []any{map[string]any{"toEntities": []any{"world"}}},
			}),
		},
		"cilium egressDeny narrowed by toPorts": {
			policy: ciliumPolicy(ns, map[string]any{
				"endpointSelector": validSel,
				"egressDeny": []any{map[string]any{
					"toEntities": []any{"all"},
					"toPorts":    []any{map[string]any{"ports": []any{map[string]any{"port": "80", "protocol": "TCP"}}}},
				}},
			}),
		},
		"netpol empty spec": {
			spec:   npSpec,
			policy: &networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: DenyPolicyName, Namespace: ns}},
		},
		"netpol empty podSelector": {
			spec: npSpec,
			policy: &networkingv1.NetworkPolicy{
				ObjectMeta: metav1.ObjectMeta{Name: DenyPolicyName, Namespace: ns},
				Spec:       networkingv1.NetworkPolicySpec{PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeEgress}},
			},
		},
		"netpol wrong podSelector": {
			spec: npSpec,
			policy: &networkingv1.NetworkPolicy{
				ObjectMeta: metav1.ObjectMeta{Name: DenyPolicyName, Namespace: ns},
				Spec: networkingv1.NetworkPolicySpec{
					PodSelector: metav1.LabelSelector{MatchLabels: map[string]string{"app": "other"}},
					PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeEgress},
				},
			},
		},
		"netpol DoesNotExist podSelector": {
			spec: npSpec,
			policy: &networkingv1.NetworkPolicy{
				ObjectMeta: metav1.ObjectMeta{Name: DenyPolicyName, Namespace: ns},
				Spec: networkingv1.NetworkPolicySpec{
					PodSelector: metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{{Key: LabelKey, Operator: metav1.LabelSelectorOpDoesNotExist}}},
					PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeEgress},
				},
			},
		},
		"netpol missing Egress policyType": {
			spec: npSpec,
			policy: &networkingv1.NetworkPolicy{
				ObjectMeta: metav1.ObjectMeta{Name: DenyPolicyName, Namespace: ns},
				Spec: networkingv1.NetworkPolicySpec{
					PodSelector: validNPSel,
					PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
				},
			},
		},
		"netpol non-empty egress allows traffic": {
			spec: npSpec,
			policy: &networkingv1.NetworkPolicy{
				ObjectMeta: metav1.ObjectMeta{Name: DenyPolicyName, Namespace: ns},
				Spec: networkingv1.NetworkPolicySpec{
					PodSelector: validNPSel,
					PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeEgress},
					Egress:      []networkingv1.NetworkPolicyEgressRule{{}},
				},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			sp := tc.spec
			if sp.Namespace == "" {
				sp = spec()
			}
			rec := &record{}
			c := newClient(t, rec, batchv1.JobComplete, "", tc.policy)
			r := newRunner(c, &fakeLogs{b: fixture(t, "clean.json")}, sp, 1)
			if _, f := r.Scan(context.Background(), scanInput()); f == nil || f.Code != FailNotRun {
				t.Fatalf("failure = %+v, want %q", f, FailNotRun)
			}
			if len(rec.kinds()) != 0 {
				t.Fatalf("created %v on a misconfigured deny policy, want nothing", rec.kinds())
			}
		})
	}
}
