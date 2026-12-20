// SPDX-License-Identifier: Apache-2.0

package runs

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/Smana/maku/internal/runwatch"
)

func spec() Spec {
	return Spec{RunID: "7f3cq2xz", TaskID: "3buqdlot", Role: "implementer", Repository: "Smana/cloud-native-ref",
		BaseRef: "main", Branch: "agent/3buqdlot", TaskText: "brief", Principal: PrincipalFactory, DataClass: "public",
		Model: "agent-default", RoomRef: "3buqdlot", MaxTokens: 1_500_000, MaxMinutes: 45}
}

func split(p string) []string { return strings.Split(p, ".") }

func TestBuildIsTheSP1Claim(t *testing.T) {
	u := Build(runwatch.DefaultKind, spec())
	if u.GetName() != "run-7f3cq2xz" || u.GetNamespace() != "agents" || u.GetLabels()[LabelTask] != "3buqdlot" ||
		u.GetLabels()[LabelPrincipal] != "system.factory" {
		t.Fatalf("identity %s/%s %v", u.GetNamespace(), u.GetName(), u.GetLabels())
	}
	for path, want := range map[string]any{
		"spec.role": "implementer", "spec.branch": "agent/3buqdlot", "spec.principal": "system:factory",
		"spec.dataClass": "public", "spec.roomRef": "3buqdlot", "spec.task.text": "brief",
		"spec.budget.maxTokens": int64(1_500_000), "spec.budget.maxMinutes": int64(45), "spec.size": "small",
	} {
		got, _, _ := unstructured.NestedFieldNoCopy(u.Object, split(path)...)
		if got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	r := spec()
	r.Role, r.TaskText, r.TaskURL = "reviewer", "", "https://github.com/Smana/cloud-native-ref/pull/12"
	u = Build(runwatch.DefaultKind, r)
	if _, found, _ := unstructured.NestedString(u.Object, "spec", "task", "text"); found {
		t.Error("a reviewer with no brief writes no task.text")
	}
}

// HR4: a reviewer's claim carries the factory's brief beside the pull request's URL; every other
// role keeps exactly one of the two (the CRD's CEL), the URL winning.
func TestBuildKeepsBothTaskFieldsForAReviewerOnly(t *testing.T) {
	const pr = "https://github.com/Smana/cloud-native-ref/pull/12"
	for role, wantText := range map[string]bool{"reviewer": true, "implementer": false, "tester": false, "triager": false} {
		s := spec()
		s.Role, s.TaskText, s.TaskURL = role, "You are the reviewer", pr
		u := Build(runwatch.DefaultKind, s)
		text, found, _ := unstructured.NestedString(u.Object, "spec", "task", "text")
		url, _, _ := unstructured.NestedString(u.Object, "spec", "task", "url")
		if url != pr || found != wantText || (wantText && text != "You are the reviewer") {
			t.Errorf("%s: task.url %q, task.text %q (written %v), want text written %v", role, url, text, found, wantText)
		}
	}
}

// v2 suspend: spec.suspendable is immutable once set, so it is written only when true.
func TestBuildWritesSuspendableOnlyWhenSet(t *testing.T) {
	if _, found, _ := unstructured.NestedFieldNoCopy(Build(runwatch.DefaultKind, spec()).Object, "spec", "suspendable"); found {
		t.Error("today's claim carries no suspendable")
	}
	s := spec()
	s.Suspendable = true
	if v, found, _ := unstructured.NestedBool(Build(runwatch.DefaultKind, s).Object, "spec", "suspendable"); !found || !v {
		t.Errorf("suspendable = %v, %v", v, found)
	}
}

// D16 (v4 step 8): Kueue is dropped, so no claim names a queue; egress is written only when set.
func TestBuildWritesNoQueueAndEgressOnlyWhenSet(t *testing.T) {
	s := spec()
	s.EgressProfiles = []string{"github", "docs"}
	u := Build(runwatch.DefaultKind, s)
	for _, k := range []runwatch.Kind{runwatch.DefaultKind, {Group: "maku.ogenki.io", Namespace: "agents", NamePrefix: "run-"}} {
		if _, found, _ := unstructured.NestedFieldNoCopy(Build(k, s).Object, "spec", "queueName"); found {
			t.Errorf("%s: the claim names a Kueue queue", k.Group)
		}
	}
	if p, _, _ := unstructured.NestedStringSlice(u.Object, "spec", "egress", "profiles"); strings.Join(p, ",") != "github,docs" {
		t.Errorf("egress.profiles = %v", p)
	}
	if _, found, _ := unstructured.NestedFieldNoCopy(Build(runwatch.DefaultKind, spec()).Object, "spec", "egress"); found {
		t.Error("no profiles, no egress block")
	}
}

// R46, R47: the task's trace and the run's tier ride on the claim, and only when there is one.
func TestBuildCarriesTraceparentAndTier(t *testing.T) {
	s := spec()
	s.Traceparent, s.Tier = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", "standard"
	u := Build(runwatch.DefaultKind, s)
	if u.GetAnnotations()[AnnTraceparent] != s.Traceparent || u.GetLabels()[LabelTier] != "standard" {
		t.Fatalf("%v %v", u.GetAnnotations(), u.GetLabels())
	}
	// A reviewer's acceptance rides beside its head for room_verdict (paired trial 2026-11-26), clipped
	// on a rune boundary, and the broker reads both back.
	s.ReviewChecks = strings.Repeat("é", runwatch.MaxReviewChecks)
	u = Build(runwatch.DefaultKind, s)
	if c := u.GetAnnotations()[AnnReviewChecks]; len(c) != runwatch.MaxReviewChecks || !utf8.ValidString(c) {
		t.Fatalf("checks clipped to %d bytes, valid %v", len(c), utf8.ValidString(c))
	}
	if br, ok := runwatch.DefaultKind.FromUnstructured(u); !ok || br.Head != s.Head || br.ReviewChecks != u.GetAnnotations()[AnnReviewChecks] {
		t.Fatalf("the broker reads back head %q checks %d bytes", br.Head, len(br.ReviewChecks))
	}
	u = Build(runwatch.DefaultKind, spec())
	if _, ok := u.GetAnnotations()[AnnTraceparent]; ok {
		t.Error("no task trace, no annotation: the harness starts its own")
	}
	if _, ok := u.GetLabels()[LabelTier]; ok {
		t.Error("no tier, no label")
	}
}

// Ruling SF: the harness footer writes `Agent-Task: <URL>` from TASK_URL, which the composition
// takes from spec.task.url, else from this CREATE-time annotation. A text task gets it too.
func TestBuildCarriesTheTaskURLAnnotation(t *testing.T) {
	s := spec()
	s.Traceparent, s.SourceURL = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", "https://github.com/Smana/cloud-native-ref/issues/2112"
	u := Build(runwatch.DefaultKind, s)
	if u.GetAnnotations()[AnnTaskURL] != s.SourceURL || u.GetAnnotations()[AnnTraceparent] != s.Traceparent {
		t.Fatalf("both annotations ride together: %v", u.GetAnnotations())
	}
	if text, _, _ := unstructured.NestedString(u.Object, "spec", "task", "text"); text != "brief" {
		t.Errorf("the annotation leaves task.text alone: %q", text)
	}
	if _, ok := Build(runwatch.DefaultKind, spec()).GetAnnotations()[AnnTaskURL]; ok {
		t.Error("no source URL, no annotation")
	}
}

// R48: the room's lastSeq at the run's creation and a verifier's head ride the claim, so a
// replay that finds it records what the run was given, never what it would give one now. A
// start seq of 0 — an empty room — is the absent annotation's own value.
func TestBuildCarriesTheStartSeqAndHead(t *testing.T) {
	s := spec()
	s.StartSeq, s.Head = 1202, "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"
	u := Build(runwatch.DefaultKind, s)
	if u.GetAnnotations()[AnnStartSeq] != "1202" || u.GetAnnotations()[AnnHead] != s.Head {
		t.Fatalf("%v", u.GetAnnotations())
	}
	r, ok := FromUnstructured(runwatch.DefaultKind, u)
	// The brief reads back too: a resumed run is briefed with its lost run's (disruption design §4).
	if !ok || r.StartSeq != 1202 || r.Head != s.Head || r.TaskText == "" || r.TaskText != s.TaskText {
		t.Fatalf("read back: %+v", r)
	}
	u = Build(runwatch.DefaultKind, spec())
	if _, ok := u.GetAnnotations()[AnnStartSeq]; ok {
		t.Error("an empty room's lastSeq is 0, the absent annotation's own value")
	}
	r, _ = FromUnstructured(runwatch.DefaultKind, u)
	if r.StartSeq != 0 || r.Head != "" {
		t.Fatalf("an absent annotation reads back as zero values: %+v", r)
	}
}

// Review I4: the task URL becomes the harness footer's `Agent-Task: <URL>`, so a newline in it
// would forge trailers, Agent-Run included. Create refuses every value it cannot vouch for, at
// CREATE, before the claim exists; so do the other CREATE-only values.
func TestCreateRefusesWhatItCannotVouchFor(t *testing.T) {
	const issue = "https://github.com/Smana/cloud-native-ref/issues/2112"
	for name, edit := range map[string]func(*Spec){
		"http":                func(s *Spec) { s.SourceURL = "http://github.com/Smana/cloud-native-ref/issues/2112" },
		"a foreign host":      func(s *Spec) { s.SourceURL = "https://github.com.evil.example/Smana/cloud-native-ref/issues/2112" },
		"a host lookalike":    func(s *Spec) { s.SourceURL = "https://gist.github.com/Smana/cloud-native-ref/issues/2112" },
		"a port":              func(s *Spec) { s.SourceURL = "https://github.com:443/Smana/cloud-native-ref/issues/2112" },
		"userinfo":            func(s *Spec) { s.SourceURL = "https://x@github.com/Smana/cloud-native-ref/issues/2112" },
		"a newline trailer":   func(s *Spec) { s.SourceURL = issue + "\nAgent-Run: aaaaaaaa" },
		"a CR":                func(s *Spec) { s.SourceURL = issue + "\r" },
		"a tab":               func(s *Spec) { s.SourceURL = issue + "\t" },
		"a C1 control":        func(s *Spec) { s.SourceURL = issue + "\u0085" },
		"an encoded newline":  func(s *Spec) { s.SourceURL = issue + "%0AAgent-Run:%20aaaaaaaa" },
		"a query":             func(s *Spec) { s.SourceURL = issue + "?x=1" },
		"a fragment":          func(s *Spec) { s.SourceURL = issue + "#issuecomment-1" },
		"a trailing slash":    func(s *Spec) { s.SourceURL = issue + "/" },
		"another repository":  func(s *Spec) { s.SourceURL = "https://github.com/Smana/maku/issues/2112" },
		"not an issue or PR":  func(s *Spec) { s.SourceURL = "https://github.com/Smana/cloud-native-ref/commit/2112" },
		"no number":           func(s *Spec) { s.SourceURL = "https://github.com/Smana/cloud-native-ref/issues/" },
		"number zero":         func(s *Spec) { s.SourceURL = "https://github.com/Smana/cloud-native-ref/issues/0" },
		"a dot-dot path":      func(s *Spec) { s.SourceURL = "https://github.com/Smana/cloud-native-ref/../x/issues/1" },
		"a leading space":     func(s *Spec) { s.SourceURL = " " + issue },
		"task URL not https":  func(s *Spec) { s.TaskText, s.TaskURL = "", "http://github.com/Smana/cloud-native-ref/pull/12" },
		"task URL newline":    func(s *Spec) { s.TaskText, s.TaskURL = "", "https://github.com/Smana/cloud-native-ref/pull/12\nx" },
		"traceparent not W3C": func(s *Spec) { s.Traceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01\nx" },
		"traceparent version": func(s *Spec) { s.Traceparent = "ff-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" },
		"traceparent upper":   func(s *Spec) { s.Traceparent = "00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01" },
		"traceparent flags":   func(s *Spec) { s.Traceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-0g" },
		// W3C marks an all-zero trace id or parent id invalid: the harness would parent on nothing.
		"traceparent zero trace":  func(s *Spec) { s.Traceparent = "00-00000000000000000000000000000000-00f067aa0ba902b7-01" },
		"traceparent zero parent": func(s *Spec) { s.Traceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01" },
		"traceparent short id":    func(s *Spec) { s.Traceparent = "00-4bf92f3577b34da6a3ce929d0e0e473-00f067aa0ba902b7-01" },
		"tier unknown":            func(s *Spec) { s.Tier = "medium" },
		"run id empty":            func(s *Spec) { s.RunID = "" },
		"run id not C2":           func(s *Spec) { s.RunID = "NOTANID1" },
	} {
		t.Run(name, func(t *testing.T) {
			c := newClient()
			s := spec()
			edit(&s)
			if err := c.Create(t.Context(), s); err == nil {
				t.Fatal("created")
			}
			if all, _ := c.List(t.Context()); len(all) != 0 {
				t.Fatalf("a claim exists: %v", all)
			}
		})
	}
}

// R48: the API's idempotent retry re-Creates after its first attempt may have landed. An
// AlreadyExists whose claim carries the same CREATE-only values is that same run: nil, so the
// caller keeps its 201 and its reservation. Different values name a different run under this id:
// a wrapped error, and the live claim untouched.
func TestCreateReplaysItsOwnClaim(t *testing.T) {
	c := newClient()
	s := spec()
	s.StartSeq, s.Head = 1202, "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"
	if err := c.Create(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if err := c.Create(t.Context(), s); err != nil {
		t.Fatalf("the retry of a landed creation is its success: %v", err)
	}
	if err := c.Create(t.Context(), func() Spec { x := s; x.StartSeq = 99; return x }()); err == nil {
		t.Fatal("a different start seq is a different run")
	}
	if err := c.Create(t.Context(), func() Spec { x := s; x.Head = "deadbeef"; return x }()); err == nil {
		t.Fatal("a different head is a different run")
	}
}

// v4 D10: the minter applies a run's first token right after its claim exists, on a create and on
// a replay that finds the claim, and never for a refused one.
func TestCreatedHook(t *testing.T) {
	c := newClient()
	var got []string
	c.Created = func(_ context.Context, claim *unstructured.Unstructured) {
		got = append(got, claim.GetName()+" "+string(claim.GetUID()))
	}
	s := spec()
	s.StartSeq = 7
	if err := c.Create(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if err := c.Create(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if err := c.Create(t.Context(), func() Spec { x := s; x.StartSeq = 99; return x }()); err == nil {
		t.Fatal("a different start seq is a different run")
	}
	name := runwatch.DefaultKind.ClaimName(s.RunID)
	if len(got) != 2 || got[0] != got[1] || !strings.HasPrefix(got[0], name+" ") {
		t.Fatalf("Created calls %q, want two for %s, one per create and one per replay", got, name)
	}
}

func TestCreateReplaysAClaimWithNoCreateOnlyValues(t *testing.T) {
	c := newClient()
	if err := c.Create(t.Context(), spec()); err != nil {
		t.Fatal(err)
	}
	// A claim built with neither start seq nor head replays as absent annotations equal zero
	// values: still the same run.
	if err := c.Create(t.Context(), spec()); err != nil {
		t.Fatalf("an equal replay of a bare claim: %v", err)
	}
}

func TestCreateAcceptsTheURLsGitHubWrites(t *testing.T) {
	for name, edit := range map[string]func(*Spec){
		"an issue":          func(s *Spec) { s.SourceURL = "https://github.com/Smana/cloud-native-ref/issues/2112" },
		"a pull request":    func(s *Spec) { s.SourceURL = "https://github.com/Smana/cloud-native-ref/pull/12" },
		"owner in any case": func(s *Spec) { s.SourceURL = "https://github.com/smana/Cloud-Native-Ref/issues/1" },
		"a task URL":        func(s *Spec) { s.TaskText, s.TaskURL = "", "https://github.com/Smana/cloud-native-ref/pull/12" },
		"a sampled trace":   func(s *Spec) { s.Traceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" },
		"an unsampled one":  func(s *Spec) { s.Traceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00" },
		// W3C Trace Context level 2 adds the random-trace-id flag (0x02).
		"a random trace id": func(s *Spec) { s.Traceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-03" },
		"tier light":        func(s *Spec) { s.Tier = "light" },
		"tier standard":     func(s *Spec) { s.Tier = "standard" },
		"tier frontier":     func(s *Spec) { s.Tier = "frontier" },
	} {
		t.Run(name, func(t *testing.T) {
			s := spec()
			edit(&s)
			if err := newClient().Create(t.Context(), s); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The CREATE-only annotations never change afterwards, whatever the phase-5 patch limit admits.
func TestAnnotateRefusesTheCreateOnlyKeys(t *testing.T) {
	c := newClient()
	s := spec()
	s.SourceURL = "https://github.com/Smana/cloud-native-ref/issues/2112"
	if err := c.Create(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{AnnTaskURL, AnnTraceparent, AnnStartSeq, AnnHead, AnnRequestHash, AnnChargedTo, AnnChargedSponsor, AnnMaxMicroUSD, AnnCohort, AnnProfile, AnnPersona, AnnReviewChecks, AnnLessons} {
		if err := c.Annotate(t.Context(), s.RunID, map[string]string{key: "https://github.com/Smana/cloud-native-ref/issues/1"}); err == nil {
			t.Errorf("%s was patched", key)
		}
	}
	r := Build(runwatch.DefaultKind, s)
	if err := c.C.Get(t.Context(), client.ObjectKeyFromObject(r), r); err != nil || r.GetAnnotations()[AnnTaskURL] != s.SourceURL {
		t.Fatalf("%v %v", r.GetAnnotations(), err)
	}
}

// An id that is not a C2 id names no run: nothing is read, patched or deleted under it, even
// when a claim with that name exists.
func TestClientRefusesAnIDThatIsNotARun(t *testing.T) {
	c := newClient()
	for _, id := range []string{"notanid1", "7f3cq2x"} {
		u := Build(runwatch.DefaultKind, spec())
		u.SetName(runwatch.DefaultKind.ClaimName(id))
		if err := c.C.Create(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"", "NOTANID1", "notanid1", "7f3cq2x", "7f3cq2xz/.."} {
		if _, found, err := c.Get(t.Context(), id); err == nil || found {
			t.Errorf("Get(%q) = %v %v", id, found, err)
		}
		if err := c.Annotate(t.Context(), id, map[string]string{AnnUsage: "1"}); err == nil {
			t.Errorf("Annotate(%q)", id)
		}
		if err := c.Delete(t.Context(), id); err == nil {
			t.Errorf("Delete(%q)", id)
		}
	}
}

func TestFromUnstructuredReadsFinishedAt(t *testing.T) {
	u := Build(runwatch.DefaultKind, spec())
	if err := unstructured.SetNestedField(u.Object, "2026-09-30T10:20:00Z", "status", "finishedAt"); err != nil {
		t.Fatal(err)
	}
	r, ok := FromUnstructured(runwatch.DefaultKind, u)
	if want := time.Date(2026, 9, 30, 10, 20, 0, 0, time.UTC); !ok || !r.Finished.Equal(want) {
		t.Fatalf("%v %v", r.Finished, ok)
	}
}

// #55: a claim deleted while live keeps its phase while its finalizers run; Deleting says it
// is going, so its reservation is released then, not at a terminal phase it never reaches.
func TestFromUnstructuredReadsDeleting(t *testing.T) {
	u := Build(runwatch.DefaultKind, spec())
	if r, _ := FromUnstructured(runwatch.DefaultKind, u); r.Deleting {
		t.Fatal("a claim without a deletion timestamp is not deleting")
	}
	ts := metav1.NewTime(time.Date(2026, 9, 30, 10, 20, 0, 0, time.UTC))
	u.SetDeletionTimestamp(&ts)
	if r, ok := FromUnstructured(runwatch.DefaultKind, u); !ok || !r.Deleting {
		t.Fatalf("%+v %v", r, ok)
	}
}

func newClient() Client {
	s := runtime.NewScheme()
	Scheme(s, runwatch.DefaultKind)
	return Client{C: fake.NewClientBuilder().WithScheme(s).Build(), Kind: runwatch.DefaultKind}
}

func TestFromUnstructuredSkipsWhatIsNotARun(t *testing.T) {
	for name, edit := range map[string]func(*unstructured.Unstructured){
		"not run-":           func(u *unstructured.Unstructured) { u.SetName("other-7f3cq2xz") },
		"not a C2 id":        func(u *unstructured.Unstructured) { u.SetName("run-NOTANID") },
		"outside the agents": func(u *unstructured.Unstructured) { u.SetNamespace("default") },
	} {
		t.Run(name, func(t *testing.T) {
			u := Build(runwatch.DefaultKind, spec())
			edit(u)
			if _, ok := FromUnstructured(runwatch.DefaultKind, u); ok {
				t.Error("read as a run")
			}
		})
	}
}

func TestClientRoundTrip(t *testing.T) {
	s := runtime.NewScheme()
	Scheme(s, runwatch.DefaultKind)
	c := Client{C: fake.NewClientBuilder().WithScheme(s).Build(), Kind: runwatch.DefaultKind}
	ctx := t.Context()
	sp := spec()
	sp.Tier = "standard" // the meter prices a run by its tier and model
	if err := c.Create(ctx, sp); err != nil {
		t.Fatal(err)
	}
	if err := c.Annotate(ctx, "7f3cq2xz", map[string]string{AnnUsage: "1200", AnnRevoked: "budget-run"}); err != nil {
		t.Fatal(err)
	}
	r, found, err := c.Get(ctx, "7f3cq2xz")
	if err != nil || !found || r.Tokens != 1200 || r.Revoked != "budget-run" || r.TaskID != "3buqdlot" || r.MaxTokens != 1_500_000 ||
		r.Model != "agent-default" || r.Tier != "standard" {
		t.Fatalf("%+v %v %v", r, found, err)
	}
	all, err := c.List(ctx)
	if err != nil || len(all) != 1 {
		t.Fatalf("%v %v", all, err)
	}
	if err := c.Delete(ctx, "7f3cq2xz"); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := c.Get(ctx, "7f3cq2xz"); found {
		t.Fatal("deleted")
	}
	if err := c.Delete(ctx, "7f3cq2xz"); err != nil {
		t.Fatal("deleting a gone run is not an error")
	}
}

// v2 per-person caps D2: the person a run is charged to rides its claim from CREATE, so the meter
// that settles it reads the same key admission reserved.
func TestChargedToRoundTrips(t *testing.T) {
	s := spec()
	s.ChargedTo = "github:alice"
	r, ok := FromUnstructured(runwatch.DefaultKind, Build(runwatch.DefaultKind, s))
	if !ok || r.ChargedTo != "github:alice" {
		t.Fatalf("%+v", r)
	}
	if r, _ := FromUnstructured(runwatch.DefaultKind, Build(runwatch.DefaultKind, spec())); r.ChargedTo != "" || Build(runwatch.DefaultKind, spec()).GetAnnotations()[AnnChargedTo] != "" {
		t.Fatal("no person, no annotation")
	}
}

// Chat v5 §2.4: the chat principal a linked human's run is also charged to rides its claim from
// CREATE beside the person, so the meter settles all three keys reservation charged.
func TestChargedSponsorRoundTrips(t *testing.T) {
	s := spec()
	s.ChargedTo, s.ChargedSponsor = "github:alice", "system:slack-intake"
	r, ok := FromUnstructured(runwatch.DefaultKind, Build(runwatch.DefaultKind, s))
	if !ok || r.ChargedTo != "github:alice" || r.ChargedSponsor != "system:slack-intake" {
		t.Fatalf("%+v", r)
	}
	if _, ok := Build(runwatch.DefaultKind, spec()).GetAnnotations()[AnnChargedSponsor]; ok {
		t.Fatal("no sponsor, no annotation")
	}
}

// R34: the task's cohort and profile ride the claim from CREATE, so the meter labels the run's cost
// with what the task ran under; a task without a profile writes neither.
func TestCohortAndProfileRoundTrip(t *testing.T) {
	s := spec()
	s.Cohort, s.Profile = "treatment", "review-search"
	r, ok := FromUnstructured(runwatch.DefaultKind, Build(runwatch.DefaultKind, s))
	if !ok || r.Cohort != "treatment" || r.Profile != "review-search" {
		t.Fatalf("%+v", r)
	}
	ann := Build(runwatch.DefaultKind, spec()).GetAnnotations()
	if r, _ := FromUnstructured(runwatch.DefaultKind, Build(runwatch.DefaultKind, spec())); r.Cohort != "" || r.Profile != "" || ann[AnnCohort] != "" || ann[AnnProfile] != "" {
		t.Fatal("no profile, no annotation")
	}
}

// Loop policy part 2: spec.loop is written only when set, judgeModel only when the task names a judge.
func TestBuildWritesTheLoopOnlyWhenSet(t *testing.T) {
	base := Spec{RunID: "7f3cq2xz", Role: "implementer", Repository: "Smana/cloud-native-ref"}
	if _, found, _ := unstructured.NestedMap(Build(runwatch.DefaultKind, base).Object, "spec", "loop"); found {
		t.Fatal("no loop: no spec.loop (D4)")
	}
	for _, c := range []struct {
		loop Loop
		want map[string]any
	}{
		{Loop{StallSteps: 80, Continuations: 2, JudgeModel: "tier-light"}, map[string]any{"stallSteps": int64(80), "continuations": int64(2), "judgeModel": "tier-light"}},
		{Loop{StallSteps: 40, Continuations: 0}, map[string]any{"stallSteps": int64(40), "continuations": int64(0)}},
	} {
		s := base
		s.Loop = &c.loop
		got, _, err := unstructured.NestedMap(Build(runwatch.DefaultKind, s).Object, "spec", "loop")
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Fatalf("spec.loop = %v (%v), want %v", got, err, c.want)
		}
	}
}

func TestBuildWritesEffortOnlyWhenSet(t *testing.T) {
	base := Spec{RunID: "7f3cq2xz", Role: "reviewer", Repository: "Smana/cloud-native-ref"}
	if _, found, _ := unstructured.NestedString(Build(runwatch.DefaultKind, base).Object, "spec", "effort"); found {
		t.Fatal("no effort: spec.effort is absent")
	}
	base.Effort = "medium"
	got, found, err := unstructured.NestedString(Build(runwatch.DefaultKind, base).Object, "spec", "effort")
	if err != nil || !found || got != "medium" {
		t.Fatalf("spec.effort = %q, found %v, err %v", got, found, err)
	}
	base.Effort = "max"
	if err := base.Validate(); err == nil || !strings.Contains(err.Error(), "effort") {
		t.Fatalf("an unknown effort was accepted: %v", err)
	}
}

// Claims carrying a newer spec field are created under Strict field validation: an old schema
// must refuse them, never prune the field and run with defaults.
func TestCreateIsStrictOnlyForANewerSpecClaim(t *testing.T) {
	for _, c := range []struct {
		name   string
		loop   *Loop
		search bool
		effort string
		want   string
	}{
		{"no newer field", nil, false, "", ""},
		{"a loop", &Loop{StallSteps: 80, Continuations: 2}, false, "", "Strict"},
		{"search", nil, true, "", "Strict"},
		{"effort", nil, false, "medium", "Strict"},
		{"screenshots", nil, false, "", "Strict"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got string
			s := runtime.NewScheme()
			Scheme(s, runwatch.DefaultKind)
			cl := fake.NewClientBuilder().WithScheme(s).WithInterceptorFuncs(interceptor.Funcs{
				Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
					co := &client.CreateOptions{}
					co.ApplyOptions(opts)
					got = co.FieldValidation
					return cl.Create(ctx, obj, opts...)
				}}).Build()
			sp := spec()
			sp.Loop, sp.Search, sp.Effort = c.loop, c.search, c.effort
			if c.name == "screenshots" {
				sp.Role, sp.Screenshots = "implementer", 10
			}
			if err := (Client{C: cl, Kind: runwatch.DefaultKind}).Create(t.Context(), sp); err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("fieldValidation %q, want %q", got, c.want)
			}
		})
	}
}

// v5 Q16: spec.screenshots is written only for a run that gets the browser, and read back.
func TestBuildWritesScreenshotsOnlyWhenOn(t *testing.T) {
	off := Build(runwatch.DefaultKind, spec())
	if _, found, _ := unstructured.NestedMap(off.Object, "spec", "screenshots"); found {
		t.Fatal("spec.screenshots written for a run without the browser")
	}
	if _, found := off.GetAnnotations()[AnnScreenshots]; found {
		t.Fatal("screenshots annotation written for a run without the browser")
	}
	s := spec()
	s.Screenshots = 10
	u := Build(runwatch.DefaultKind, s)
	got, _, _ := unstructured.NestedMap(u.Object, "spec", "screenshots")
	if !reflect.DeepEqual(got, map[string]any{"enabled": true, "maxScreenshots": int64(10)}) {
		t.Fatalf("spec.screenshots %v", got)
	}
	if a := u.GetAnnotations()[AnnScreenshots]; a != "10" {
		t.Fatalf("annotation %s = %q, want 10", AnnScreenshots, a)
	}
	if r, ok := FromUnstructured(runwatch.DefaultKind, u); !ok || r.Screenshots != 10 {
		t.Fatalf("read back: %+v", r)
	}
	s.Screenshots = 26
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "screenshots") {
		t.Fatalf("a cap above 25 was accepted: %v", err)
	}
}

// v3 feature 3: spec.loop.checks is written only when on, so every other claim is today's.
func TestBuildWritesLoopChecksOnlyWhenOn(t *testing.T) {
	if _, found, _ := unstructured.NestedMap(Build(runwatch.DefaultKind, spec()).Object, "spec", "loop"); found {
		t.Fatal("spec.loop written for a run without checks")
	}
	s := spec()
	s.Checks, s.EgressProfiles = true, []string{"golang", "pypi"}
	u := Build(runwatch.DefaultKind, s)
	if on, _, _ := unstructured.NestedBool(u.Object, "spec", "loop", "checks"); !on {
		t.Fatalf("spec.loop.checks not set: %v", u.Object["spec"])
	}
	if p, _, _ := unstructured.NestedStringSlice(u.Object, "spec", "egress", "profiles"); !slices.Equal(p, []string{"golang", "pypi"}) {
		t.Fatalf("egress %v", p)
	}
}

// v3 feature 5: spec.loop.search is written only when on, as spec.loop's only key (Create's Strict
// validation for it is TestCreateIsStrictOnlyForALoopClaim).
func TestBuildWritesLoopSearchOnlyWhenOn(t *testing.T) {
	if _, found, _ := unstructured.NestedMap(Build(runwatch.DefaultKind, spec()).Object, "spec", "loop"); found {
		t.Fatal("spec.loop written for a run without search")
	}
	s := spec()
	s.Search = true
	if loop, _, _ := unstructured.NestedMap(Build(runwatch.DefaultKind, s).Object, "spec", "loop"); !reflect.DeepEqual(loop, map[string]any{"search": true}) {
		t.Fatalf("spec.loop %v, want {search: true}", loop)
	}
}

// The loop's keys, checks and search share the one spec.loop.
func TestBuildJoinsChecksSearchAndTheLoop(t *testing.T) {
	s := spec()
	s.Checks, s.Search = true, true
	if loop, _, _ := unstructured.NestedMap(Build(runwatch.DefaultKind, s).Object, "spec", "loop"); !reflect.DeepEqual(loop, map[string]any{"checks": true, "search": true}) {
		t.Fatalf("checks+search: spec.loop %v", loop)
	}
	s.Loop = &Loop{StallSteps: 40, Continuations: 2}
	want := map[string]any{"stallSteps": int64(40), "continuations": int64(2), "checks": true, "search": true}
	if loop, _, _ := unstructured.NestedMap(Build(runwatch.DefaultKind, s).Object, "spec", "loop"); !reflect.DeepEqual(loop, want) {
		t.Fatalf("loop+checks+search: spec.loop %v, want %v", loop, want)
	}
}

// F4, C-1: an api task's run carries its own USD cap from CREATE, so the meter holds the run to it
// (AgentRun's spec.budget has maxTokens only); a run of any other task carries none.
func TestMaxMicroUSDRoundTrips(t *testing.T) {
	s := spec()
	s.MaxMicroUSD = 666_666
	u := Build(runwatch.DefaultKind, s)
	if r, ok := FromUnstructured(runwatch.DefaultKind, u); !ok || r.MaxMicroUSD != 666_666 || u.GetAnnotations()[AnnMaxMicroUSD] != "666666" {
		t.Fatalf("%+v %v", r, u.GetAnnotations())
	}
	if r, _ := FromUnstructured(runwatch.DefaultKind, Build(runwatch.DefaultKind, spec())); r.MaxMicroUSD != 0 || Build(runwatch.DefaultKind, spec()).GetAnnotations()[AnnMaxMicroUSD] != "" {
		t.Fatal("no cap, no annotation")
	}
}

// N-1: a cap annotation that is present but unreadable or not positive reads back as -1, never as
// an absent cap (0): the meter revokes the first and the second alike.
func TestAnUnreadableMaxMicroUSDIsNotAnAbsentOne(t *testing.T) {
	for v, want := range map[string]int64{"666666": 666_666, "": 0, "abc": -1, "0": -1, "-5": -1} {
		u := Build(runwatch.DefaultKind, spec())
		if v != "" {
			ann := u.GetAnnotations()
			ann[AnnMaxMicroUSD] = v
			u.SetAnnotations(ann)
		}
		if r, _ := FromUnstructured(runwatch.DefaultKind, u); r.MaxMicroUSD != want {
			t.Errorf("%q: %d, want %d", v, r.MaxMicroUSD, want)
		}
	}
}

// v3 F15, F4: the one choke point every claim passes. An internal run never names a provider
// alias, as its model or its judge's; a public one may.
func TestProviderAliasesArePublicRunsOnly(t *testing.T) {
	for name, c := range map[string]struct {
		dataClass, model, judge string
		refused                 bool
	}{
		"public on kimi-frontier":         {"public", "kimi-frontier", "", false},
		"public, a mistral-light judge":   {"public", "agent-default", "mistral-light", false},
		"internal on kimi-frontier":       {"internal", "kimi-frontier", "", true},
		"internal on mistral-standard":    {"internal", "mistral-standard", "", true},
		"internal, a mistral-light judge": {"internal", "tier-frontier", "mistral-light", true},
		"internal on its tier":            {"internal", "tier-frontier", "tier-light", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := spec()
			s.DataClass, s.Model = c.dataClass, c.model
			if c.judge != "" {
				s.Loop = &Loop{StallSteps: 80, Continuations: 2, JudgeModel: c.judge}
			}
			err := s.Validate()
			if (err != nil) != c.refused || (err != nil && !strings.Contains(err.Error(), "public runs only")) {
				t.Fatalf("err = %v, want refused %v", err, c.refused)
			}
		})
	}
}

func TestPRDraftAndRoutineProvenance(t *testing.T) {
	s := spec()
	s.PRDraft = true
	s.Routine = "dead-code"
	s.RoutinePromptSHA = "0123456789ab"
	if err := s.Validate(); err != nil {
		t.Fatalf("valid draft routine spec refused: %v", err)
	}
	u := Build(runwatch.DefaultKind, s)
	if v, ok, _ := unstructured.NestedBool(u.Object, "spec", "prDraft"); !ok || !v {
		t.Fatalf("spec.prDraft = %v, %v", v, ok)
	}
	ann := u.GetAnnotations()
	if ann[AnnRoutine] != "dead-code" || ann[AnnRoutinePromptSHA] != "0123456789ab" {
		t.Fatalf("annotations = %v", ann)
	}
	r, ok := FromUnstructured(runwatch.DefaultKind, u)
	if !ok || !r.PRDraft || r.Routine != "dead-code" || r.RoutinePromptSHA != "0123456789ab" {
		t.Fatalf("FromUnstructured = %+v, ok=%v", r, ok)
	}

	plain := Build(runwatch.DefaultKind, spec())
	if _, found, _ := unstructured.NestedFieldNoCopy(plain.Object, "spec", "prDraft"); found {
		t.Fatal("prDraft written when false")
	}
	if plain.GetAnnotations()[AnnRoutine] != "" || plain.GetAnnotations()[AnnRoutinePromptSHA] != "" {
		t.Fatalf("routine annotations written when empty: %v", plain.GetAnnotations())
	}

	for name, mut := range map[string]func(*Spec){
		"bad routine": func(sp *Spec) { sp.Routine = "bad\nRoutine" },
		"bad sha len": func(sp *Spec) { sp.RoutinePromptSHA = "abc" },
		"bad sha hex": func(sp *Spec) { sp.RoutinePromptSHA = "zzzzzzzzzzzz" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := spec()
			mut(&bad)
			if err := bad.Validate(); err == nil {
				t.Fatal("expected validation failure")
			}
		})
	}

	var gotStrict bool
	sch := runtime.NewScheme()
	cl := fake.NewClientBuilder().WithScheme(sch).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(_ context.Context, _ client.WithWatch, _ client.Object, opts ...client.CreateOption) error {
			for _, o := range opts {
				if o == client.FieldValidation("Strict") {
					gotStrict = true
				}
			}
			return nil
		},
	}).Build()
	c := Client{C: cl, Kind: runwatch.DefaultKind}
	if err := c.Create(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if !gotStrict {
		t.Fatal("Client.Create did not request FieldValidation(Strict) when PRDraft=true")
	}
	for _, key := range []string{AnnRoutine, AnnRoutinePromptSHA} {
		if err := c.Annotate(t.Context(), s.RunID, map[string]string{key: "x"}); err == nil {
			t.Fatalf("Annotate allowed CREATE-only key %s", key)
		}
	}
}

// Developer review gap 2: the repository's runtime size and image reach the claim; none is small
// and the harness image.
func TestBuildWritesTheRuntime(t *testing.T) {
	s := spec()
	u := Build(runwatch.DefaultKind, s)
	if got, _, _ := unstructured.NestedString(u.Object, "spec", "size"); got != "small" {
		t.Errorf("default size %q", got)
	}
	if _, found, _ := unstructured.NestedString(u.Object, "spec", "image"); found {
		t.Error("no image is written by default")
	}
	s.Size, s.Image = "medium", "ghcr.io/acme/h@sha256:"+strings.Repeat("c", 64)
	u = Build(runwatch.DefaultKind, s)
	if got, _, _ := unstructured.NestedString(u.Object, "spec", "size"); got != "medium" {
		t.Errorf("size %q", got)
	}
	if got, _, _ := unstructured.NestedString(u.Object, "spec", "image"); got != s.Image {
		t.Errorf("image %q", got)
	}
	s.Services = []string{"postgres"}
	u = Build(runwatch.DefaultKind, s)
	if got, _, _ := unstructured.NestedStringSlice(u.Object, "spec", "services"); len(got) != 1 || got[0] != "postgres" {
		t.Errorf("services %v", got)
	}
	s.Services = []string{"mysql"}
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "service") {
		t.Errorf("an unknown service: %v", err)
	}
	s.Services = nil
	s.Size = "huge"
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "size") {
		t.Errorf("a size the claim refuses: %v", err)
	}
}

func TestLessonsProvenanceRoundTripAndValidation(t *testing.T) {
	s := spec()
	s.Lessons = []string{"L-12", "L-15"}
	if err := s.Validate(); err != nil {
		t.Fatalf("valid lessons refused: %v", err)
	}
	u := Build(runwatch.DefaultKind, s)
	if got := u.GetAnnotations()[AnnLessons]; got != "L-12,L-15" {
		t.Fatalf("AnnLessons = %q, want L-12,L-15", got)
	}
	r, ok := FromUnstructured(runwatch.DefaultKind, u)
	if !ok || !slices.Equal(r.Lessons, []string{"L-12", "L-15"}) {
		t.Fatalf("FromUnstructured Lessons = %+v (ok=%v), want [L-12 L-15]", r.Lessons, ok)
	}

	plain := Build(runwatch.DefaultKind, spec())
	if _, found := plain.GetAnnotations()[AnnLessons]; found {
		t.Fatalf("empty Lessons wrote AnnLessons: %v", plain.GetAnnotations())
	}
	if rPlain, _ := FromUnstructured(runwatch.DefaultKind, plain); len(rPlain.Lessons) != 0 {
		t.Fatalf("plain run Lessons = %v, want empty", rPlain.Lessons)
	}

	for _, badID := range []string{"", "L-0", "L-12\nAgent-Run: forged", "12", "L-12,L-15"} {
		bad := spec()
		bad.Lessons = []string{badID}
		if err := bad.Validate(); err == nil {
			t.Errorf("Validate accepted invalid lesson id %q", badID)
		}
	}

	c := newClient()
	if err := c.Create(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if err := c.Annotate(t.Context(), s.RunID, map[string]string{AnnLessons: "L-99"}); err == nil {
		t.Fatal("Annotate allowed mutating CREATE-only AnnLessons")
	}
}

// Skills for task runs: the commit a run's skills were pinned at is written at CREATE when set, and
// never patched afterwards.
func TestBuildWritesSkillsOnlyWhenPinned(t *testing.T) {
	s := spec()
	s.SkillsCommit = strings.Repeat("a", 40)
	if got := Build(runwatch.DefaultKind, s).GetAnnotations()[AnnSkills]; got != s.SkillsCommit {
		t.Fatalf("AnnSkills = %q, want %q", got, s.SkillsCommit)
	}
	if _, found := Build(runwatch.DefaultKind, spec()).GetAnnotations()[AnnSkills]; found {
		t.Fatal("a run with no pin carries AnnSkills")
	}
	c := newClient()
	if err := c.Create(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if err := c.Annotate(t.Context(), s.RunID, map[string]string{AnnSkills: strings.Repeat("b", 40)}); err == nil {
		t.Fatal("Annotate allowed mutating CREATE-only AnnSkills")
	}
}

// D35: a skill-request run's claim asks for .agents/skills/ in its checkout, at CREATE only.
func TestSkillsCheckoutIsWrittenAtCreateOnly(t *testing.T) {
	for name, c := range map[string]struct {
		on        bool
		want      string
		wantFound bool
	}{
		"a skill-request run keeps the skills": {on: true, want: "1", wantFound: true},
		"any other run writes nothing":         {on: false},
	} {
		t.Run(name, func(t *testing.T) {
			s := spec()
			s.SkillsCheckout = c.on
			got, found := Build(runwatch.DefaultKind, s).GetAnnotations()[AnnSkillsCheckout]
			if found != c.wantFound || got != c.want {
				t.Fatalf("%s = %q (found %v), want %q (found %v)", AnnSkillsCheckout, got, found, c.want, c.wantFound)
			}
		})
	}
	c := newClient()
	s := spec()
	if err := c.Create(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if err := c.Annotate(t.Context(), s.RunID, map[string]string{AnnSkillsCheckout: "1"}); err == nil {
		t.Fatal("skills-checkout was patched after CREATE")
	}
}

func TestSubstrateSourceTagAndStatusFields(t *testing.T) {
	// Empty SourceTag is omitted from spec.
	plain := Build(runwatch.DefaultKind, spec())
	if _, found, _ := unstructured.NestedString(plain.Object, "spec", "sourceTag"); found {
		t.Fatal("empty SourceTag wrote spec.sourceTag")
	}

	// Non-empty SourceTag is validated and written.
	s := spec()
	s.SourceTag = "tag-prev1234"
	if err := s.Validate(); err != nil {
		t.Fatalf("valid SourceTag rejected: %v", err)
	}
	u := Build(runwatch.DefaultKind, s)
	if got, found, _ := unstructured.NestedString(u.Object, "spec", "sourceTag"); !found || got != "tag-prev1234" {
		t.Fatalf("spec.sourceTag = %q (found %v), want tag-prev1234", got, found)
	}

	// Invalid SourceTag is rejected by Validate.
	for _, bad := range []string{"UPPER", "../bad", strings.Repeat("a", 64)} {
		bs := spec()
		bs.SourceTag = bad
		if err := bs.Validate(); err == nil {
			t.Errorf("Validate accepted invalid SourceTag %q", bad)
		}
	}

	// Status Substrate fields decode cleanly.
	u.Object["status"] = map[string]any{
		"phase":        "Succeeded",
		"actorUID":     "uid-abc",
		"atespace":     "maku-internal",
		"sandboxClass": "microvm",
		"snapshotTag":  "tag-next5678",
	}
	r, ok := FromUnstructured(runwatch.DefaultKind, u)
	if !ok {
		t.Fatal("FromUnstructured returned !ok")
	}
	if r.ActorUID != "uid-abc" || r.Atespace != "maku-internal" || r.SandboxClass != "microvm" || r.SnapshotTag != "tag-next5678" {
		t.Fatalf("decoded substrate status = {uid:%q atespace:%q sandbox:%q tag:%q}", r.ActorUID, r.Atespace, r.SandboxClass, r.SnapshotTag)
	}
}
