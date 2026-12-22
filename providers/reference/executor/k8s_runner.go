// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// K8sJobRunner implements Runner by launching a single-attempt hardened batch/v1 Job in an
// isolated Kubernetes namespace with zero room/broker/factory credentials.
type K8sJobRunner struct {
	Client       kubernetes.Interface
	Namespace    string
	RunnerImage  string
	PollInterval time.Duration
	// ReadSummary optionally extracts the bounded summary JSON and raw evidence from a finished
	// Job (e.g. from pod termination message or pod logs). When nil, defaults to the first pod's
	// container termination message.
	ReadSummary func(ctx context.Context, namespace, jobName string) (summary []byte, rawEvidence []byte, err error)
}

// BuildK8sJob translates a validated JobSpec into a hardened single-attempt Kubernetes Job.
func BuildK8sJob(spec JobSpec, namespace, image string) *batchv1.Job {
	backoff := int32(0)
	ttl := int32(300)
	runAsNonRoot := spec.RunAsNonRoot
	readOnlyRoot := spec.ReadOnlyRootFilesystem
	allowPrivEsc := spec.AllowPrivilegeEscalation
	automount := spec.AutomountServiceAccountToken
	deadline := spec.ActiveDeadlineSeconds

	name := "maku-cap-" + sanitizeDNSLabel(spec.OperationID)
	labels := map[string]string{
		"app.kubernetes.io/managed-by": "maku-capability-provider",
		"maku.ogenki.io/operation-id":  sanitizeDNSLabel(spec.OperationID),
		"maku.ogenki.io/grant-id":      sanitizeDNSLabel(spec.GrantID),
	}

	var dropCaps []corev1.Capability
	if spec.DropAllCapabilities {
		dropCaps = []corev1.Capability{"ALL"}
	}

	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Labels:    labels,
		},
		Spec: batchv1.JobSpec{
			BackoffLimit:            &backoff,
			ActiveDeadlineSeconds:   &deadline,
			TTLSecondsAfterFinished: &ttl,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
				},
				Spec: corev1.PodSpec{
					RestartPolicy:                corev1.RestartPolicyNever,
					AutomountServiceAccountToken: &automount,
					SecurityContext: &corev1.PodSecurityContext{
						RunAsNonRoot: &runAsNonRoot,
						SeccompProfile: &corev1.SeccompProfile{
							Type: corev1.SeccompProfileTypeRuntimeDefault,
						},
					},
					Containers: []corev1.Container{
						{
							Name:  "validator",
							Image: image,
							Env: []corev1.EnvVar{
								{Name: "MAKU_CAP_OPERATION", Value: spec.Operation},
								{Name: "MAKU_CAP_REPOSITORY", Value: spec.Repository},
								{Name: "MAKU_CAP_COMMIT_SHA", Value: spec.CommitSHA},
								{Name: "MAKU_CAP_TARGET", Value: spec.Target},
								{Name: "MAKU_CAP_ENVIRONMENT", Value: spec.Environment},
								{Name: "MAKU_CAP_GRANT_ID", Value: spec.GrantID},
								{Name: "MAKU_CAP_OPERATION_ID", Value: spec.OperationID},
							},
							SecurityContext: &corev1.SecurityContext{
								RunAsNonRoot:             &runAsNonRoot,
								ReadOnlyRootFilesystem:   &readOnlyRoot,
								AllowPrivilegeEscalation: &allowPrivEsc,
								Capabilities:             &corev1.Capabilities{Drop: dropCaps},
							},
						},
					},
				},
			},
		},
	}
}

// RunJob creates the isolated Job, waits for completion or lease cancellation, and extracts its
// bounded summary output. On context cancellation (lease expiry / revocation), it deletes the Job.
func (r *K8sJobRunner) RunJob(ctx context.Context, spec JobSpec) (JobOutput, error) {
	if r.Client == nil || r.Namespace == "" || r.RunnerImage == "" {
		return JobOutput{}, errors.New("k8s runner: client, namespace, and runnerImage are required")
	}
	job := BuildK8sJob(spec, r.Namespace, r.RunnerImage)
	created, err := r.Client.BatchV1().Jobs(r.Namespace).Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return JobOutput{}, fmt.Errorf("k8s runner: create job: %w", err)
	}

	poll := r.PollInterval
	if poll <= 0 {
		poll = 2 * time.Second
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()

	for {
		cur, err := r.Client.BatchV1().Jobs(r.Namespace).Get(ctx, created.Name, metav1.GetOptions{})
		if err != nil {
			return JobOutput{}, fmt.Errorf("k8s runner: get job: %w", err)
		}
		if cur.Status.Succeeded > 0 || cur.Status.Failed > 0 {
			summary, rawEv, rerr := r.readSummary(ctx, r.Namespace, created.Name)
			if rerr != nil {
				return JobOutput{}, rerr
			}
			return JobOutput{
				SummaryJSON:   summary,
				CorrelationID: string(cur.UID),
				RawEvidence:   rawEv,
			}, nil
		}
		select {
		case <-ctx.Done():
			bg := metav1.DeletePropagationBackground
			cleanCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = r.Client.BatchV1().Jobs(r.Namespace).Delete(cleanCtx, created.Name, metav1.DeleteOptions{PropagationPolicy: &bg})
			cancel()
			return JobOutput{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (r *K8sJobRunner) readSummary(ctx context.Context, namespace, jobName string) ([]byte, []byte, error) {
	if r.ReadSummary != nil {
		return r.ReadSummary(ctx, namespace, jobName)
	}
	pods, err := r.Client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: "job-name=" + jobName,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("k8s runner: list pods: %w", err)
	}
	for _, pod := range pods.Items {
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.State.Terminated != nil && cs.State.Terminated.Message != "" {
				msg := []byte(strings.TrimSpace(cs.State.Terminated.Message))
				return msg, msg, nil
			}
		}
	}
	return nil, nil, errors.New("k8s runner: finished job produced no termination summary")
}

func sanitizeDNSLabel(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
		if b.Len() >= 48 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "op"
	}
	return out
}
