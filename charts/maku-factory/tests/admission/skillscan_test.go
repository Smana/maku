// SPDX-License-Identifier: Apache-2.0

package admission

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/Smana/maku/internal/factory/skillscan"
)

const (
	scanNS    = "scans"
	scanSA    = "maku-skill-scan"
	scanImage = "ghcr.io/smana/maku-skillspector@sha256:0000000000000000000000000000000000000000000000000000000000000000"
)

// renderSkillScan renders the chart's skill-scan Role, RoleBinding and admission policy.
func renderSkillScan(t *testing.T) []client.Object {
	t.Helper()
	helm, err := exec.LookPath("helm")
	if err != nil {
		t.Fatal("helm is not on PATH: mise install")
	}
	args := []string{"template", "agent-factory", filepath.Join("..", ".."), "-n", release,
		"--set", "image.tag=v0.0.0@sha256:0000", "--set", "config.repository=Smana/demo",
		"--set", "config.skillScan.enabled=true", "--set", "config.skillScan.image=" + scanImage,
		"--set", "config.skillScan.namespace=" + scanNS, "--set", "config.skillScan.serviceAccount=" + scanSA,
		"--show-only", "templates/rbac.yaml", "--show-only", "templates/skill-scan-policy.yaml"}
	out, err := exec.CommandContext(t.Context(), helm, args...).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			t.Fatalf("helm template: %v: %s", err, ee.Stderr)
		}
		t.Fatal(err)
	}
	dec := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader(out), 4096)
	var objs []client.Object
	for {
		u := &unstructured.Unstructured{}
		if err := dec.Decode(&u.Object); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		switch {
		case len(u.Object) == 0:
		case u.GetNamespace() == scanNS, strings.HasPrefix(u.GetKind(), "ValidatingAdmissionPolicy"):
			objs = append(objs, u)
		}
	}
	if len(objs) != 4 {
		t.Fatalf("want the scan Role, its binding, the policy and its binding; rendered %d", len(objs))
	}
	return objs
}

func scanJob(t *testing.T, head string, mut ...func(*batchv1.Job)) *batchv1.Job {
	t.Helper()
	objs, err := skillscan.Build(skillscan.Input{
		Repo: "Smana/demo", Number: 7, Head: head,
		Files: map[string][]byte{"alpha/SKILL.md": []byte("# alpha\n")},
	}, skillscan.JobSpec{
		Namespace: scanNS, Image: scanImage, ServiceAccount: scanSA,
		Timeout: 60 * time.Second, MaxInputBytes: 1 << 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mut {
		m(objs.Job)
	}
	return objs.Job
}

func TestSkillScanJobPolicy(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Skip("KUBEBUILDER_ASSETS unset: run `task test`, which sets it")
	}
	objs := renderSkillScan(t)
	ctrl.SetLogger(logr.Discard())
	e := &envtest.Environment{}
	cfg, err := e.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Stop() })
	admin, err := client.New(cfg, client.Options{})
	if err != nil {
		t.Fatal(err)
	}
	u, err := e.AddUser(envtest.User{Name: factoryUser}, nil)
	if err != nil {
		t.Fatal(err)
	}
	factory, err := client.New(u.Config(), client.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, o := range []client.Object{
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: release}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: scanNS}},
		&batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{Name: "other-workload", Namespace: scanNS},
			Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever,
				Containers:    []corev1.Container{{Name: "c", Image: scanImage}},
			}}},
		},
	} {
		if err := admin.Create(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	for _, o := range objs {
		if err := admin.Create(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	// Wait for the ValidatingAdmissionPolicy to be enforced by the API server.
	for deadline := time.Now().Add(30 * time.Second); ; {
		err := factory.Create(ctx, scanJob(t, "probe", func(j *batchv1.Job) { j.Name = "arbitrary-job" }))
		if denied(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the skill-scan policy was not enforced within 30 s (last: %v)", err)
		}
		time.Sleep(200 * time.Millisecond)
	}

	valid := scanJob(t, "0123456789abcdef0123456789abcdef01234567")
	if err := factory.Create(ctx, valid); err != nil {
		t.Fatalf("the factory's valid scan Job was refused: %v", err)
	}

	ptrBool := func(b bool) *bool { return &b }
	for _, tc := range []struct {
		name string
		do   func() error
	}{
		{"wrong Job name", func() error {
			return factory.Create(ctx, scanJob(t, "h1", func(j *batchv1.Job) { j.Name = "evil-job" }))
		}},
		{"missing Job label", func() error {
			return factory.Create(ctx, scanJob(t, "h2", func(j *batchv1.Job) {
				// Non-empty labels prevent SetDefaults_Job from copying template labels onto the Job.
				j.Labels = map[string]string{"other": "1"}
			}))
		}},
		{"wrong Job label value", func() error {
			return factory.Create(ctx, scanJob(t, "h2b", func(j *batchv1.Job) {
				j.Labels[skillscan.LabelKey] = "other"
			}))
		}},
		{"missing pod template label", func() error {
			return factory.Create(ctx, scanJob(t, "h3", func(j *batchv1.Job) { delete(j.Spec.Template.Labels, skillscan.LabelKey) }))
		}},
		{"wrong serviceAccountName", func() error {
			return factory.Create(ctx, scanJob(t, "h4", func(j *batchv1.Job) { j.Spec.Template.Spec.ServiceAccountName = "agent-factory" }))
		}},
		{"automountServiceAccountToken true", func() error {
			return factory.Create(ctx, scanJob(t, "h5", func(j *batchv1.Job) { j.Spec.Template.Spec.AutomountServiceAccountToken = ptrBool(true) }))
		}},
		{"unpinned container image", func() error {
			return factory.Create(ctx, scanJob(t, "h6", func(j *batchv1.Job) { j.Spec.Template.Spec.Containers[0].Image = "alpine:latest" }))
		}},
		{"unpinned initContainer image", func() error {
			return factory.Create(ctx, scanJob(t, "h7", func(j *batchv1.Job) { j.Spec.Template.Spec.InitContainers[0].Image = "alpine:latest" }))
		}},
		{"runAsNonRoot false", func() error {
			return factory.Create(ctx, scanJob(t, "h8", func(j *batchv1.Job) { j.Spec.Template.Spec.Containers[0].SecurityContext.RunAsNonRoot = ptrBool(false) }))
		}},
		{"allowPrivilegeEscalation true", func() error {
			return factory.Create(ctx, scanJob(t, "h9", func(j *batchv1.Job) {
				j.Spec.Template.Spec.Containers[0].SecurityContext.AllowPrivilegeEscalation = ptrBool(true)
			}))
		}},
		{"readOnlyRootFilesystem false", func() error {
			return factory.Create(ctx, scanJob(t, "h10", func(j *batchv1.Job) {
				j.Spec.Template.Spec.Containers[0].SecurityContext.ReadOnlyRootFilesystem = ptrBool(false)
			}))
		}},
		{"secret volume", func() error {
			return factory.Create(ctx, scanJob(t, "h11", func(j *batchv1.Job) {
				j.Spec.Template.Spec.Volumes = append(j.Spec.Template.Spec.Volumes, corev1.Volume{
					Name: "steal", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "agent-factory-github"}},
				})
			}))
		}},
		{"hostPath volume", func() error {
			return factory.Create(ctx, scanJob(t, "h12", func(j *batchv1.Job) {
				j.Spec.Template.Spec.Volumes = append(j.Spec.Template.Spec.Volumes, corev1.Volume{
					Name: "host", VolumeSource: corev1.VolumeSource{HostPath: &corev1.HostPathVolumeSource{Path: "/etc"}},
				})
			}))
		}},
		{"projected secret volume", func() error {
			return factory.Create(ctx, scanJob(t, "h13", func(j *batchv1.Job) {
				j.Spec.Template.Spec.Volumes = append(j.Spec.Template.Spec.Volumes, corev1.Volume{
					Name: "proj-sec", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
						Sources: []corev1.VolumeProjection{{Secret: &corev1.SecretProjection{LocalObjectReference: corev1.LocalObjectReference{Name: "agent-factory-github"}}}},
					}},
				})
			}))
		}},
		{"delete of a non-scan Job", func() error {
			return factory.Delete(ctx, &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "other-workload", Namespace: scanNS}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.do(); !denied(err) {
				t.Fatalf("want the policy's refusal, got %v", err)
			}
		})
	}

	if err := factory.Delete(ctx, valid); err != nil {
		t.Fatalf("the factory deletes its scan Job: %v", err)
	}
}
