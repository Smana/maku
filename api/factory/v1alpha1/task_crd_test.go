// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"
)

// The generated CRD carries the rules §4 relies on. Tasks are runtime objects, so this CRD
// ships in the chart, not in cloud-native-ref's validation catalog.
func TestTaskCRDCarriesTheDesignRules(t *testing.T) {
	raw, err := os.ReadFile("../../../config/crd/maku.ogenki.io_tasks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	crd := string(raw)
	for _, want := range []string{
		"kind: Task",
		"scope: Namespaced",
		`self.metadata.name.matches('^[a-z2-7]{8}$')`,
		"- issue",
		"- runlore",
		"- schedule",
		"- untrusted",
		"- AwaitingHuman",
		"- Verifying",
		"- Stopped",
		"- Split",
		"spec.parent is fixed at creation",
		"spec.project is fixed at creation",
		"spec.scope never changes once set",
		"spec.intake is fixed at creation",
		"^[a-z0-9][a-z0-9-]{0,62}$",
		"a part's index is at most its count",
		"- resume",
		"resumes:",
		"maxLength: 65536",
		"maximum: 5000000",
		"subresources:",
	} {
		if !strings.Contains(crd, want) {
			t.Errorf("CRD lacks %q", want)
		}
	}
}

// Review I3: etcd stores the object and CEL costs every rule against the declared bounds, so
// every free-form string in spec and status has a maxLength and every list a maxItems.
func TestTaskCRDBoundsEveryStringAndList(t *testing.T) {
	raw, err := os.ReadFile("../../../config/crd/maku.ogenki.io_tasks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.UnmarshalStrict(raw, &crd); err != nil {
		t.Fatal(err)
	}
	root := crd.Spec.Versions[0].Schema.OpenAPIV3Schema
	for _, top := range []string{"spec", "status"} {
		s := root.Properties[top]
		bounded(t, top, &s)
	}
	status := root.Properties["status"].Properties
	for list, want := range map[string]int64{"narrated": 512, "handled": 512, "outbox": 16} {
		if got := status[list].MaxItems; got == nil || *got != want {
			t.Errorf("status.%s maxItems = %v, want %d", list, got, want)
		}
	}
	// Ruling SK: roomSeq is the task_state clientSeq ledger, never trimmed, never lowered.
	seq := status["roomSeq"]
	if seq.Type != "integer" || seq.Minimum == nil || *seq.Minimum != 0 ||
		len(seq.XValidations) != 1 || seq.XValidations[0].Rule != "self >= oldSelf" {
		t.Errorf("status.roomSeq = %+v", seq)
	}
}

// bounded fails for a string without maxLength, other than an enum or a timestamp, and for a
// list without maxItems, anywhere under s.
func bounded(t *testing.T, path string, s *apiextensionsv1.JSONSchemaProps) {
	t.Helper()
	switch s.Type {
	case "string":
		if len(s.Enum) == 0 && s.Format != "date-time" && s.MaxLength == nil {
			t.Errorf("%s: a string without maxLength", path)
		}
	case "array":
		if s.MaxItems == nil {
			t.Errorf("%s: a list without maxItems", path)
		}
		bounded(t, path+"[]", s.Items.Schema)
	case "object":
		for name, p := range s.Properties {
			bounded(t, path+"."+name, &p)
		}
		if ap := s.AdditionalProperties; ap != nil && ap.Schema != nil {
			if s.MaxProperties == nil {
				t.Errorf("%s: a map without maxProperties", path)
			}
			bounded(t, path+"{}", ap.Schema)
		}
	}
}

// messages is every CEL rule message anywhere under s.
func messages(s *apiextensionsv1.JSONSchemaProps, into map[string]bool) map[string]bool {
	for _, v := range s.XValidations {
		into[v.Message] = true
	}
	for _, p := range s.Properties {
		messages(&p, into)
	}
	if s.Items != nil && s.Items.Schema != nil {
		messages(s.Items.Schema, into)
	}
	return into
}

// Stage 3: a pin's fields carry the spec's bounds: the intake's profile is a profile's name, the
// status's requested at most 63 and refused at most 32.
func TestTaskCRDPinFields(t *testing.T) {
	raw, err := os.ReadFile("../../../config/crd/maku.ogenki.io_tasks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.UnmarshalStrict(raw, &crd); err != nil {
		t.Fatal(err)
	}
	root := crd.Spec.Versions[0].Schema.OpenAPIV3Schema
	in := root.Properties["spec"].Properties["intake"].Properties["profile"]
	if in.MaxLength == nil || *in.MaxLength != 63 || in.Pattern != "^[a-z0-9][a-z0-9-]{0,62}$" {
		t.Errorf("spec.intake.profile = %+v", in)
	}
	profile := root.Properties["status"].Properties["profile"].Properties
	for field, want := range map[string]int64{"requested": 63, "refused": 32} {
		if got := profile[field].MaxLength; got == nil || *got != want {
			t.Errorf("status.profile.%s maxLength = %v, want %d", field, got, want)
		}
	}
}

func TestPhaseSets(t *testing.T) {
	for _, p := range []string{PhaseRejected, PhaseNoOp, PhaseDone, PhaseReverted, PhaseClosed, PhaseStopped} {
		if !TerminalPhase(p) || ActivePhase(p) {
			t.Errorf("%s is terminal and never active", p)
		}
	}
	for _, p := range []string{PhaseImplementing, PhaseReviewing, PhaseAwaitingCI, PhaseAutoMerging, PhaseVerifying} {
		if !ActivePhase(p) || TerminalPhase(p) {
			t.Errorf("%s is active", p)
		}
	}
	// Escalated and AwaitingHuman wait for a human: neither terminal nor active.
	for _, p := range []string{PhaseEscalated, PhaseAwaitingHuman, PhaseQueued} {
		if ActivePhase(p) || TerminalPhase(p) {
			t.Errorf("%s waits", p)
		}
	}
}

// Ruling SD: the kinds register through the builder, not an init().
func TestAddToSchemeRegistersTaskKinds(t *testing.T) {
	s := runtime.NewScheme()
	if err := AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"Task", "TaskList"} {
		if !s.Recognizes(GroupVersion.WithKind(kind)) {
			t.Errorf("%s is not registered", kind)
		}
	}
}

// R46: the task's root span ids are W3C-valid, bounded, and never change once minted.
func TestTaskCRDKeepsTheTraceIds(t *testing.T) {
	raw, err := os.ReadFile("../../../config/crd/maku.ogenki.io_tasks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.UnmarshalStrict(raw, &crd); err != nil {
		t.Fatal(err)
	}
	tr := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["status"].Properties["trace"]
	rules := map[string]bool{}
	for _, v := range tr.XValidations {
		rules[v.Rule] = true
	}
	if !rules["self.traceID == oldSelf.traceID && self.spanID == oldSelf.spanID"] || !rules["!has(oldSelf.exported) || !oldSelf.exported || (has(self.exported) && self.exported)"] {
		t.Errorf("status.trace rules %v", tr.XValidations)
	}
	status := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["status"]
	statusRules := map[string]bool{}
	for _, v := range status.XValidations {
		statusRules[v.Rule] = true
	}
	if len(status.XValidations) != 3 || !statusRules["!has(oldSelf.trace) || has(self.trace)"] {
		t.Errorf("status rules %v: a trace is never removed (review M3)", status.XValidations)
	}
	if !statusRules["!has(oldSelf.overlap) || has(self.overlap)"] {
		t.Errorf("status rules %v: an overlap record is never removed", status.XValidations)
	}
	// R49: settled usage stays settled. The omitempty bool needs the has() guards: absent in the
	// old object is not false, and absent in the new one is not true.
	if !statusRules["!has(oldSelf.usageSettled) || !oldSelf.usageSettled || (has(self.usageSettled) && self.usageSettled)"] {
		t.Errorf("status rules %v: settled usage stays settled", status.XValidations)
	}
	for field, want := range map[string]string{"traceID": `^[0-9a-f]{32}$`, "spanID": `^[0-9a-f]{16}$`} {
		p := tr.Properties[field]
		if p.Pattern != want || len(p.XValidations) != 1 || !strings.HasPrefix(p.XValidations[0].Rule, "self != '0000") {
			t.Errorf("status.trace.%s = %+v", field, p)
		}
	}
}

// Splitter design SL8: the child-of label round-trips, and nothing else parses as one.
func TestChildOfLabel(t *testing.T) {
	if l := ChildOfLabel(2112); l != "factory/child-of:#2112" {
		t.Fatal(l)
	}
	for l, want := range map[string]int{"factory/child-of:#2112": 2112, "factory/child-of:#0": 0, "factory/child-of:#07": 0,
		"factory/child-of:2112": 0, "class:docs": 0, "factory/child-of:#12x": 0} {
		if n, ok := ParseChildOf(l); n != want || ok != (want > 0) {
			t.Errorf("%q: %d %v", l, n, ok)
		}
	}
}

// RA9, R9: spec.origin is a C2 id, fixed at creation, so a task never gains, loses or changes an
// origin after it exists; status.published records what the factory filed, bounded.
func TestTaskCRDOrigin(t *testing.T) {
	raw, err := os.ReadFile("../../../config/crd/maku.ogenki.io_tasks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.UnmarshalStrict(raw, &crd); err != nil {
		t.Fatal(err)
	}
	root := crd.Spec.Versions[0].Schema.OpenAPIV3Schema
	spec := root.Properties["spec"]
	origin := spec.Properties["origin"]
	if origin.Pattern != `^[a-z2-7]{8}$` || origin.MaxLength == nil || *origin.MaxLength != 8 {
		t.Errorf("spec.origin is not a C2 id: %+v", origin)
	}
	if len(origin.XValidations) != 1 || origin.XValidations[0].Rule != "self == oldSelf" || origin.XValidations[0].Message != "origin never changes" {
		t.Errorf("spec.origin rules %v: a change is refused", origin.XValidations)
	}
	specRules := map[string]string{}
	for _, v := range spec.XValidations {
		specRules[v.Rule] = v.Message
	}
	// An optional field's own transition rule runs only when both objects hold it: the object's rule
	// is what refuses an origin added to, or dropped from, an existing task.
	if specRules["has(self.origin) == has(oldSelf.origin)"] != "spec.origin is fixed at creation" {
		t.Errorf("spec rules %v: an origin is neither added nor removed after creation", spec.XValidations)
	}
	pub := root.Properties["status"].Properties["published"]
	if pub.Type != "object" || pub.Properties["issue"].Type != "integer" || len(pub.Required) != 3 {
		t.Errorf("status.published = %+v", pub)
	}
	if ev := pub.Properties["evidence"]; ev.MaxLength == nil || *ev.MaxLength != 16384 {
		t.Errorf("status.published.evidence = %+v", ev)
	}
}

// D44: a skill removal opens its pull request with no model, so it spends no daily task slot, Done
// or not; a generated skill runs, so it does.
func TestSkillRemovalSpendsNoDailySlot(t *testing.T) {
	day := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		kind  string
		phase string
		want  bool
	}{
		{"a done removal", SkillRequestRemove, PhaseDone, false},
		{"a removal in flight", SkillRequestRemove, PhaseImplementing, false},
		{"a done import", SkillRequestImport, PhaseDone, false},
		{"an import in flight", SkillRequestImport, PhaseImplementing, false},
		{"a done generation", SkillRequestGenerate, PhaseDone, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := &Task{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(day)},
				Spec:   TaskSpec{SkillRequest: &TaskSkillRequest{Kind: tc.kind}},
				Status: TaskStatus{Phase: tc.phase}}
			if got := SpendsDailyCap(task, day); got != tc.want {
				t.Errorf("SpendsDailyCap = %v, want %v", got, tc.want)
			}
		})
	}
}

// PJ10: a project's task may wait for days. It spends a slot of the day it starts, and none while it waits.
func TestAProjectsTaskSpendsTheDayItStarts(t *testing.T) {
	day := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	began := func(at time.Time) []RunRecord {
		return []RunRecord{{Started: new(metav1.NewTime(at))}, {Started: new(metav1.NewTime(day))}}
	}
	for name, tc := range map[string]struct {
		phase string
		runs  []RunRecord
		want  bool
	}{
		"it waits":                       {PhaseTriaged, nil, false},
		"it may start":                   {PhaseQueued, nil, true},
		"it started today":               {PhaseReviewing, began(day.Add(-time.Hour)), true},
		"it started today and is done":   {PhaseDone, began(day.Add(-time.Hour)), true},
		"it started before, and goes on": {PhaseQueued, began(day.Add(-24 * time.Hour)), false},
		"it was stopped while it waited": {PhaseStopped, nil, false},
		"a run whose start is not known": {PhaseImplementing, []RunRecord{{}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			task := &Task{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(day)},
				Spec: TaskSpec{Project: &TaskProject{Name: "zrhrt6hq"}}, Status: TaskStatus{Phase: tc.phase, Runs: tc.runs}}
			if got := SpendsDailyCap(task, day); got != tc.want {
				t.Errorf("SpendsDailyCap = %v, want %v", got, tc.want)
			}
		})
	}
}

// A wait that the CRD does not take makes the API server refuse the whole status, and the task with it.
func TestTaskCRDTakesEveryWait(t *testing.T) {
	raw, err := os.ReadFile("../../../config/crd/maku.ogenki.io_tasks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.UnmarshalStrict(raw, &crd); err != nil {
		t.Fatal(err)
	}
	why := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["status"].Properties["waitsFor"].Properties["why"]
	for _, w := range []string{WaitOpen, WaitReverted, WaitDropped, WaitMissing, WaitCircle, WaitHidden, WaitRelease} {
		if !slices.ContainsFunc(why.Enum, func(j apiextensionsv1.JSON) bool { return string(j.Raw) == strconv.Quote(w) }) {
			t.Errorf("status.waitsFor.why does not take %q", w)
		}
	}
}
