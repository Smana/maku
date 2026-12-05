// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"context"
	"errors"
	"log/slog"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/internal/factory/config"
)

// cleanupTimeout bounds the detached deletion of a scan's objects.
const cleanupTimeout = 10 * time.Second

// LogReader reads at most limit bytes of a Job's pod log.
type LogReader interface {
	JobLog(ctx context.Context, namespace, job string, limit int64) ([]byte, error)
}

// Runner runs one scan Job per head. Slots bounds the Jobs running at once; Now is the clock the
// wait's deadline reads; Poll is the wait between Job reads (0: 1 ms).
type Runner struct {
	Client client.Client
	Logs   LogReader
	Spec   JobSpec
	Slots  chan struct{}
	Now    func() time.Time
	Poll   time.Duration
	Log    *slog.Logger
}

// Scan runs SkillSpector on in in its own Job and returns its report, or the failure that stands in
// for one (S1: a failure holds). It waits for one of r.Slots, so at most cap(r.Slots) Jobs run;
// it starts nothing unless the configured deny policy exists (R15), and it deletes the Job and its
// ConfigMaps, whatever the outcome, with a detached context bounded at 10 s. A Job already under
// Name is read only when its annotations match in's head; another is deleted and the scan fails.
//
// FailNotRun is the one code that says nothing about the head: the scan could not be started or
// followed (the Kubernetes API, the deny policy, a slot), so the caller retries it. A report that
// does not cover every input directory is FailJobFailed.
func (r *Runner) Scan(ctx context.Context, in Input) (Report, *Failure) {
	objs, err := Build(in, r.Spec)
	switch {
	case errors.Is(err, ErrInputTooLarge):
		return Report{}, r.fail(in, "", FailInputTooLarge)
	case errors.Is(err, ErrInvalidPath):
		return Report{}, r.fail(in, "", FailInputUnreadable)
	case err != nil:
		return Report{}, r.notRun(in, "", "build")
	}
	name := objs.Job.Name
	select {
	case r.Slots <- struct{}{}:
		defer func() { <-r.Slots }()
	case <-ctx.Done():
		return Report{}, r.notRun(in, name, "slot_wait_cancelled")
	}
	if !r.isolated(ctx) { // no pod starts unless the deny policy already selects it
		return Report{}, r.notRun(in, name, "deny_policy_absent")
	}

	job, code := r.start(ctx, in, objs)
	if job != nil {
		defer r.cleanup(ctx, objs)
	}
	if code == FailNotRun {
		return Report{}, r.notRun(in, name, "kubernetes_api")
	}
	if code != "" {
		return Report{}, r.fail(in, name, code)
	}
	if code = r.wait(ctx, job, r.Now().Add(r.Spec.Timeout+30*time.Second)); code == FailNotRun {
		return Report{}, r.notRun(in, name, "wait")
	} else if code != "" {
		return Report{}, r.fail(in, name, code)
	}
	b, err := r.Logs.JobLog(ctx, job.Namespace, job.Name, MaxReport+1)
	if err != nil {
		return Report{}, r.fail(in, name, FailLogUnreadable)
	}
	rep, err := Decode(b)
	switch {
	case errors.Is(err, ErrSkillsOmitted):
		return Report{}, r.fail(in, name, FailInputTooLarge)
	case err != nil:
		return Report{}, r.fail(in, name, FailLogUnreadable)
	}
	if !rep.Covers(in.Files) { // a directory the scanner skipped has no verdict
		return Report{}, r.fail(in, name, FailJobFailed)
	}
	return rep, nil
}

// notRun is fail for FailNotRun, with the closed cause an operator needs: build,
// slot_wait_cancelled, deny_policy_absent, kubernetes_api or wait.
func (r *Runner) notRun(in Input, job, cause string) *Failure {
	r.Log.Warn("skill scan not run", "job", job, "number", in.Number, "code", FailNotRun, "cause", cause)
	return &Failure{Code: FailNotRun}
}

// fail logs a failure by ids and code only and returns it.
func (r *Runner) fail(in Input, job, code string) *Failure {
	r.Log.Warn("skill scan failed", "job", job, "number", in.Number, "code", code)
	return &Failure{Code: code}
}

// isolated is whether the configured deny policy exists in the scan namespace. Any error, a
// missing CRD included, reads as absent.
func (r *Runner) isolated(ctx context.Context) bool {
	key := client.ObjectKey{Namespace: r.Spec.Namespace, Name: DenyPolicyName}
	switch r.Spec.Isolation {
	case "", config.SkillScanIsolationCilium:
		u := &unstructured.Unstructured{}
		u.SetAPIVersion("cilium.io/v2")
		u.SetKind("CiliumNetworkPolicy")
		return r.Client.Get(ctx, key, u) == nil
	case config.SkillScanIsolationNetworkPolicy:
		return r.Client.Get(ctx, key, &networkingv1.NetworkPolicy{}) == nil
	}
	return false
}

// start returns the scan's Job, created or found, with its ConfigMaps created and owned by it, or a
// failure code. A non-nil Job is one cleanup must delete, also when a code comes with it.
func (r *Runner) start(ctx context.Context, in Input, objs Objects) (*batchv1.Job, string) {
	job := objs.Job.DeepCopy()
	err := r.Client.Create(ctx, job)
	if apierrors.IsAlreadyExists(err) { // a restart: read the one there, if it is this head's
		job = &batchv1.Job{}
		if err = r.Client.Get(ctx, client.ObjectKeyFromObject(objs.Job), job); err != nil {
			return nil, FailNotRun
		}
		if !Matches(job, in.Repo, in.Number, in.Head) {
			return job, FailJobFailed
		}
	} else if err != nil {
		return nil, FailNotRun
	}
	owner := metav1.OwnerReference{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID,
		BlockOwnerDeletion: ptrTo(false)}
	for _, cm := range objs.ConfigMaps {
		cm = cm.DeepCopy()
		cm.OwnerReferences = []metav1.OwnerReference{owner}
		if err := r.Client.Create(ctx, cm); err != nil && !apierrors.IsAlreadyExists(err) {
			return job, FailNotRun
		}
	}
	return job, ""
}

// wait reads job every Poll until it completes, fails or deadline passes, and returns the failure
// code, or "" for a complete Job. A deadline that passes on a read the API server refused is
// FailNotRun, not a timeout: the Job was not seen to run out of time.
func (r *Runner) wait(ctx context.Context, job *batchv1.Job, deadline time.Time) string {
	poll := r.Poll
	if poll <= 0 {
		poll = time.Millisecond
	}
	key := client.ObjectKeyFromObject(job)
	for {
		var j batchv1.Job
		err := r.Client.Get(ctx, key, &j)
		switch {
		case apierrors.IsNotFound(err):
			return FailJobFailed
		case err == nil:
			for _, c := range j.Status.Conditions {
				if c.Status != corev1.ConditionTrue {
					continue
				}
				switch c.Type {
				case batchv1.JobComplete:
					return ""
				case batchv1.JobFailed, batchv1.JobFailureTarget:
					if c.Reason == batchv1.JobReasonDeadlineExceeded {
						return FailTimeout
					}
					return FailJobFailed
				}
			}
		}
		if !r.Now().Before(deadline) {
			if err != nil {
				return FailNotRun
			}
			return FailTimeout
		}
		t := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			t.Stop()
			return FailNotRun
		case <-t.C:
		}
	}
}

// cleanup deletes the Job, its pod with it, and its ConfigMaps, which its owner references would
// also take, on a context detached from ctx's cancellation and bounded at cleanupTimeout.
func (r *Runner) cleanup(ctx context.Context, objs Objects) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := r.Client.Delete(ctx, objs.Job.DeepCopy(), client.PropagationPolicy(metav1.DeletePropagationBackground)); err != nil &&
		!apierrors.IsNotFound(err) {
		r.Log.Warn("skill scan cleanup", "job", objs.Job.Name, "kind", "Job")
	}
	for _, cm := range objs.ConfigMaps {
		if err := r.Client.Delete(ctx, cm.DeepCopy()); err != nil && !apierrors.IsNotFound(err) {
			r.Log.Warn("skill scan cleanup", "job", objs.Job.Name, "kind", "ConfigMap")
		}
	}
}
