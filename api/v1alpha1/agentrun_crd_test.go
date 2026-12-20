// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/yaml"
)

// The native CRD keeps the XRD's contract (crossplane-configuration v0.9.15,
// apis/agentrun/definition.yaml): one run manifest suits both runtimes (3a R2).
func TestAgentRunCRDKeepsTheXRDContract(t *testing.T) {
	raw, err := os.ReadFile("../../config/crd/maku.ogenki.io_agentruns.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.UnmarshalStrict(raw, &crd); err != nil {
		t.Fatal(err)
	}
	if crd.Spec.Group != "maku.ogenki.io" || crd.Spec.Names.Kind != "AgentRun" || crd.Spec.Scope != apiextensionsv1.NamespaceScoped {
		t.Fatalf("group %q kind %q scope %q", crd.Spec.Group, crd.Spec.Names.Kind, crd.Spec.Scope)
	}
	v := crd.Spec.Versions[0]
	if v.Name != "v1alpha1" || v.Subresources == nil || v.Subresources.Status == nil {
		t.Fatal("want v1alpha1 with the status subresource")
	}
	spec := v.Schema.OpenAPIV3Schema.Properties["spec"]
	for _, f := range []string{"role", "repository", "principal", "dataClass", "task"} {
		if !slices.Contains(spec.Required, f) {
			t.Errorf("spec.%s must be required", f)
		}
	}
	// rule -> message, for every spec-level rule the XRD carries.
	got := map[string]string{}
	for _, r := range spec.XValidations {
		got[r.Rule] = r.Message
	}
	for rule, msg := range map[string]string{
		"self.role != 'reviewer' || (has(self.task.url) && self.task.url.matches('^https://github\\\\.com/[^/]+/[^/]+/pull/[0-9]+$'))":                                                                        "a reviewer run needs a pull request URL as its task",
		"!has(self.task.url) || self.task.url.startsWith('https://github.com/' + self.repository + '/')":                                                                                                      "task.url must point into spec.repository",
		"self.role == 'reviewer' || !has(self.task.text) || !has(self.task.url)":                                                                                                                              "only a reviewer run carries both task.text and task.url",
		"self.dataClass != 'internal' || !has(self.egress) || !has(self.egress.profiles) || size(self.egress.profiles) == 0":                                                                                  "an internal run takes no egress profiles",
		"has(self.branch) == has(oldSelf.branch) && (!has(self.branch) || self.branch == oldSelf.branch)":                                                                                                     "branch is immutable and cannot be added or removed after creation",
		"has(self.roomRef) == has(oldSelf.roomRef) && (!has(self.roomRef) || self.roomRef == oldSelf.roomRef)":                                                                                                "roomRef is immutable and cannot be added or removed after creation",
		"has(self.queueName) == has(oldSelf.queueName) && (!has(self.queueName) || self.queueName == oldSelf.queueName)":                                                                                      "queueName is immutable and cannot be added or removed after creation",
		"has(self.suspendable) == has(oldSelf.suspendable) && (!has(self.suspendable) || self.suspendable == oldSelf.suspendable)":                                                                            "suspendable is immutable and cannot be added or removed after creation",
		"has(self.prDraft) == has(oldSelf.prDraft) && (!has(self.prDraft) || self.prDraft == oldSelf.prDraft)":                                                                                                "prDraft is immutable and cannot be added or removed after creation",
		"has(self.meteredBy) == has(oldSelf.meteredBy) && (!has(self.meteredBy) || self.meteredBy == oldSelf.meteredBy)":                                                                                      "meteredBy is immutable and cannot be added or removed after creation",
		"has(self.sourceTag) == has(oldSelf.sourceTag) && (!has(self.sourceTag) || self.sourceTag == oldSelf.sourceTag)":                                                                                      "sourceTag is immutable and cannot be added or removed after creation",
		"self.dataClass != 'internal' || !has(self.__loop__) || !has(self.__loop__.checks) || !self.__loop__.checks":                                                                                          "an internal run runs no repository checks",
		"self.dataClass == 'public' || !has(self.model) || !(self.model in ['kimi-frontier', 'mistral-standard', 'mistral-light', 'gemini-standard', 'gemini-light', 'deepseek-standard', 'deepseek-light'])": "an internal run never names a provider alias",
		"has(self.__loop__) == has(oldSelf.__loop__) && (!has(self.__loop__) || (has(self.__loop__.checks) == has(oldSelf.__loop__.checks) && (!has(self.__loop__.checks) || self.__loop__.checks == oldSelf.__loop__.checks) && has(self.__loop__.search) == has(oldSelf.__loop__.search) && (!has(self.__loop__.search) || self.__loop__.search == oldSelf.__loop__.search)))": "loop is immutable and cannot be added or removed after creation",
	} {
		if m, ok := got[rule]; !ok || m != msg {
			t.Errorf("spec rule %q: message %q, want %q", rule, m, msg)
		}
	}
	if len(spec.XValidations) != 14 {
		t.Errorf("spec has %d rules, want 14", len(spec.XValidations))
	}
	// review #518: a run the factory meters by its gateway identity says so, and only "gateway".
	if mb := spec.Properties["meteredBy"]; len(mb.Enum) != 1 || string(mb.Enum[0].Raw) != `"gateway"` || slices.Contains(spec.Required, "meteredBy") {
		t.Errorf("spec.meteredBy: enum %v, want the optional [gateway]", mb.Enum)
	}
	// HR4: a reviewer carries its brief beside the pull request, so the task needs one of the two, not
	// exactly one; the spec-level rule above keeps exactly one for every other role.
	task := map[string]string{}
	for _, r := range spec.Properties["task"].XValidations {
		task[r.Rule] = r.Message
	}
	if m := task["has(self.text) || has(self.url)"]; m != "set task.text, task.url, or both for a reviewer" {
		t.Errorf("task rule: message %q", m)
	}
	immutable := func(name string, p apiextensionsv1.JSONSchemaProps) {
		for _, r := range p.XValidations {
			if r.Rule == "self == oldSelf" && r.Message == name+" is immutable" {
				return
			}
		}
		t.Errorf("%s lacks its immutability rule", name)
	}
	for _, f := range []string{"role", "repository", "baseRef", "principal", "model", "effort", "dataClass", "harness", "size", "egress", "task"} {
		immutable(f, spec.Properties[f])
	}
	// v5 Q16: a run's screenshot cap is 1 to 25, and the opt-in is fixed at creation.
	immutable("screenshots", spec.Properties["screenshots"])
	shots := spec.Properties["screenshots"].Properties["maxScreenshots"]
	if shots.Minimum == nil || *shots.Minimum != 1 || shots.Maximum == nil || *shots.Maximum != 25 {
		t.Errorf("screenshots.maxScreenshots bounds %v..%v, want 1..25", shots.Minimum, shots.Maximum)
	}
	immutable("budget.maxMinutes", spec.Properties["budget"].Properties["maxMinutes"])
	if m := spec.Properties["egress"].Properties["profiles"].MaxItems; m == nil || *m != 8 {
		t.Errorf("egress.profiles maxItems %v, want 8", m)
	}
	if p := spec.Properties["roomRef"].Pattern; p != "^[a-z2-7]{8}$" {
		t.Errorf("roomRef pattern %q", p)
	}
	if p := spec.Properties["task"].Properties["url"].Pattern; p != `^https://github\.com/[A-Za-z0-9-]+/[A-Za-z0-9._-]+/(issues|pull)/[0-9]+$` {
		t.Errorf("task.url pattern %q", p)
	}
	enum := func(p apiextensionsv1.JSONSchemaProps) []string {
		out := []string{}
		for _, e := range p.Enum {
			out = append(out, string(e.Raw))
		}
		return out
	}
	if got := enum(spec.Properties["role"]); !slices.Equal(got, []string{`"implementer"`, `"reviewer"`, `"tester"`, `"triager"`}) {
		t.Errorf("role enum %v", got)
	}
	if got := enum(spec.Properties["effort"]); !slices.Equal(got, []string{`"low"`, `"medium"`, `"high"`}) {
		t.Errorf("effort enum %v, want low, medium, high", got)
	}
	if p := spec.Properties["egress"].Properties["profiles"].Items.Schema.Pattern; p != `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$` {
		t.Errorf("egress.profiles pattern %q", p)
	}
	if got := enum(v.Schema.OpenAPIV3Schema.Properties["status"].Properties["phase"]); len(got) != 7 {
		t.Errorf("status.phase enum %v", got)
	}
	// Substrate fields: bounded and validated.
	st := spec.Properties["sourceTag"]
	if st.MaxLength == nil || *st.MaxLength != 63 || st.Pattern != `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$` || slices.Contains(spec.Required, "sourceTag") {
		t.Errorf("spec.sourceTag = %+v", st)
	}
	statusProps := v.Schema.OpenAPIV3Schema.Properties["status"].Properties
	for name, wantMax := range map[string]int64{"actorUID": 128, "atespace": 63, "snapshotTag": 63} {
		p := statusProps[name]
		if p.MaxLength == nil || *p.MaxLength != wantMax {
			t.Errorf("status.%s maxLength = %v, want %d", name, p.MaxLength, wantMax)
		}
	}
	if got := enum(statusProps["sandboxClass"]); !slices.Equal(got, []string{`"gvisor"`, `"microvm"`}) {
		t.Errorf("status.sandboxClass enum %v, want gvisor, microvm", got)
	}
}

func TestAgentRunSubstrateAdmission(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Skip("KUBEBUILDER_ASSETS unset: run `task test`, which sets it")
	}
	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd")},
		ErrorIfCRDPathMissing: true,
	}
	restCfg, err := env.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.Stop() })
	scheme := runtime.NewScheme()
	if err := AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c, err := client.New(restCfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()

	baseRun := func(name, sourceTag string) *AgentRun {
		return &AgentRun{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec: AgentRunSpec{
				Role:       "implementer",
				Repository: "org/repo",
				Principal:  "system:factory",
				DataClass:  "public",
				Task:       AgentRunTask{Text: "implement feature"},
				SourceTag:  sourceTag,
			},
		}
	}

	t.Run("valid sourceTag accepted and status writable", func(t *testing.T) {
		r := baseRun("run-abcdefgh", "tag-abcdefgh")
		if err := c.Create(ctx, r); err != nil {
			t.Fatalf("create: %v", err)
		}
		r.Status.ActorUID = "uid-1234"
		r.Status.Atespace = "maku-public"
		r.Status.SandboxClass = "gvisor"
		r.Status.SnapshotTag = "tag-abcdefgh"
		if err := c.Status().Update(ctx, r); err != nil {
			t.Fatalf("status update: %v", err)
		}

		// Invalid sandboxClass is rejected.
		r.Status.SandboxClass = "runc"
		if err := c.Status().Update(ctx, r); err == nil {
			t.Error("expected error for invalid status.sandboxClass")
		}
	})

	t.Run("sourceTag is immutable on update", func(t *testing.T) {
		r := baseRun("run-abcdefgi", "tag-initial1")
		if err := c.Create(ctx, r); err != nil {
			t.Fatalf("create: %v", err)
		}
		// Mutating sourceTag fails.
		r.Spec.SourceTag = "tag-changed1"
		if err := c.Update(ctx, r); err == nil || !strings.Contains(err.Error(), "sourceTag is immutable") {
			t.Errorf("mutate sourceTag: err = %v, want immutability rejection", err)
		}
		// Removing sourceTag fails.
		r.Spec.SourceTag = ""
		if err := c.Update(ctx, r); err == nil || !strings.Contains(err.Error(), "sourceTag is immutable") {
			t.Errorf("remove sourceTag: err = %v, want immutability rejection", err)
		}

		// Adding sourceTag after creation fails.
		r2 := baseRun("run-abcdefgj", "")
		if err := c.Create(ctx, r2); err != nil {
			t.Fatalf("create without sourceTag: %v", err)
		}
		r2.Spec.SourceTag = "tag-added123"
		if err := c.Update(ctx, r2); err == nil || !strings.Contains(err.Error(), "sourceTag is immutable") {
			t.Errorf("add sourceTag: err = %v, want immutability rejection", err)
		}
	})

	t.Run("invalid sourceTag rejected", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			tag  string
		}{
			{"uppercase", "UPPER"},
			{"path traversal", "../bad"},
			{"over 63 chars", strings.Repeat("a", 64)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := baseRun("run-abcdefgk", tc.tag)
				if err := c.Create(ctx, r); err == nil {
					t.Errorf("expected error for invalid sourceTag %q", tc.tag)
				}
			})
		}
	})
}
