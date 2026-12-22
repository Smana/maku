// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestBuildK8sJob_EnforcesHardenedSingleAttemptSpec(t *testing.T) {
	t.Parallel()
	spec := JobSpec{
		OperationID:                  "op-0123",
		GrantID:                      "gr-0456",
		Operation:                    "infra.plan",
		Repository:                   "acme/infra",
		CommitSHA:                    strings.Repeat("a", 40),
		Target:                       "infra-staging",
		Environment:                  "staging",
		ActiveDeadlineSeconds:        300,
		RunAsNonRoot:                 true,
		ReadOnlyRootFilesystem:       true,
		AllowPrivilegeEscalation:     false,
		DropAllCapabilities:          true,
		AutomountServiceAccountToken: false,
	}
	job := BuildK8sJob(spec, "maku-validation", "ghcr.io/smana/maku-validator:v1")
	if job.Namespace != "maku-validation" {
		t.Fatalf("namespace = %q", job.Namespace)
	}
	if job.Spec.BackoffLimit == nil || *job.Spec.BackoffLimit != 0 {
		t.Fatalf("expected BackoffLimit=0, got %v", job.Spec.BackoffLimit)
	}
	if job.Spec.Template.Spec.AutomountServiceAccountToken == nil || *job.Spec.Template.Spec.AutomountServiceAccountToken {
		t.Fatal("expected AutomountServiceAccountToken=false")
	}
	c := job.Spec.Template.Spec.Containers[0]
	if c.SecurityContext == nil || !*c.SecurityContext.RunAsNonRoot || !*c.SecurityContext.ReadOnlyRootFilesystem || *c.SecurityContext.AllowPrivilegeEscalation {
		t.Fatalf("container security context not hardened: %+v", c.SecurityContext)
	}
	if len(c.SecurityContext.Capabilities.Drop) != 1 || c.SecurityContext.Capabilities.Drop[0] != "ALL" {
		t.Fatalf("expected Drop ALL capabilities, got %+v", c.SecurityContext.Capabilities)
	}
}

func TestK8sJobRunner_CompletesAndReadsTerminationSummary(t *testing.T) {
	t.Parallel()
	cs := fake.NewClientset()
	runner := &K8sJobRunner{
		Client:       cs,
		Namespace:    "maku-validation",
		RunnerImage:  "ghcr.io/smana/maku-validator:v1",
		PollInterval: 5 * time.Millisecond,
	}

	spec := JobSpec{
		OperationID:           "op-ok",
		GrantID:               "gr-ok",
		Operation:             "infra.plan",
		Repository:            "acme/infra",
		CommitSHA:             strings.Repeat("b", 40),
		Target:                "infra-staging",
		Environment:           "staging",
		ActiveDeadlineSeconds: 120,
		RunAsNonRoot:          true,
	}

	// Simulate controller completing the Job and pod writing bounded plan-summary-v1 JSON.
	go func() {
		jobName := "maku-cap-op-ok"
		for range 50 {
			j, err := cs.BatchV1().Jobs("maku-validation").Get(context.Background(), jobName, metav1.GetOptions{})
			if err == nil {
				_, _ = cs.CoreV1().Pods("maku-validation").Create(context.Background(), &corev1.Pod{
					ObjectMeta: metav1.ObjectMeta{
						Name:      jobName + "-pod",
						Namespace: "maku-validation",
						Labels:    map[string]string{"job-name": jobName},
					},
					Status: corev1.PodStatus{
						ContainerStatuses: []corev1.ContainerStatus{
							{
								Name: "validator",
								State: corev1.ContainerState{
									Terminated: &corev1.ContainerStateTerminated{
										Message: `{"status":"changes_planned","add":2,"change":1,"destroy":0}`,
									},
								},
							},
						},
					},
				}, metav1.CreateOptions{})
				j.Status = batchv1.JobStatus{Succeeded: 1}
				_, _ = cs.BatchV1().Jobs("maku-validation").UpdateStatus(context.Background(), j, metav1.UpdateOptions{})
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()

	out, err := runner.RunJob(t.Context(), spec)
	if err != nil {
		t.Fatalf("RunJob: %v", err)
	}
	if !strings.Contains(string(out.SummaryJSON), `"changes_planned"`) {
		t.Fatalf("unexpected summary: %s", out.SummaryJSON)
	}
}

func TestK8sJobRunner_DeletesJobOnCancel(t *testing.T) {
	t.Parallel()
	cs := fake.NewClientset()
	runner := &K8sJobRunner{
		Client:       cs,
		Namespace:    "maku-validation",
		RunnerImage:  "ghcr.io/smana/maku-validator:v1",
		PollInterval: 10 * time.Millisecond,
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()

	_, err := runner.RunJob(ctx, JobSpec{
		OperationID:           "op-cancel",
		GrantID:               "gr-cancel",
		Operation:             "infra.plan",
		Repository:            "acme/infra",
		CommitSHA:             strings.Repeat("c", 40),
		Target:                "infra-staging",
		Environment:           "staging",
		ActiveDeadlineSeconds: 120,
	})
	if err == nil {
		t.Fatal("expected context deadline error")
	}
	jobs, err := cs.BatchV1().Jobs("maku-validation").List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 0 {
		t.Fatalf("expected cancelled job to be deleted, found %d", len(jobs.Items))
	}
}
