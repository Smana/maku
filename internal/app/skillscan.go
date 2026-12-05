// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/skillscan"
)

// skillScanPoll is the wait between two reads of a scan Job: a scan takes seconds, and the
// runner's own default (1 ms) is for tests.
const skillScanPoll = 2 * time.Second

// skillScanContainer is the scan pod's container whose log is the report; its init container,
// skillscan.ProbeContainer, logs only the egress probe's line.
const skillScanContainer = "skillspector"

// skillScanWatcher is the skill scan's leader-only runnable, or nil when skillScan is off (the
// factory then does nothing new). The Job settings are the startup config's: a change to them
// takes a restart. ns is the factory's namespace, the scan's when skillScan.namespace is unset. c
// must be an uncached client: the runner reads Jobs and the deny policy by name, and a cached one
// would watch every Job and policy the Role does not let it list. Required reads the merger App's
// id at each call, so a rotated id file needs no restart.
func skillScanWatcher(cfg *config.Config, live func() *config.Config, ns string, c client.Client, cs kubernetes.Interface,
	clients func(repo string) (skillscan.Forge, skillscan.Merger, bool), m skillscan.Counter, log *slog.Logger) *skillscan.Watcher {
	s := cfg.SkillScan.Effective()
	if !s.Enabled {
		return nil
	}
	if s.Namespace == "" {
		s.Namespace = ns
	}
	runner := &skillscan.Runner{Client: c, Logs: jobLogs{cs: cs}, Slots: make(chan struct{}, s.MaxConcurrent),
		Now: time.Now, Poll: skillScanPoll, Log: log,
		Spec: skillscan.JobSpec{Namespace: s.Namespace, Image: s.Image, ServiceAccount: s.ServiceAccount,
			RuntimeClass: s.RuntimeClassName, Timeout: s.Timeout.Duration, MaxInputBytes: s.MaxInputBytes, Isolation: s.Isolation}}
	return &skillscan.Watcher{Clients: clients, Runner: runner, Every: skillscan.DefaultEvery, Metrics: m, Now: time.Now, Log: log,
		Repos:        func() []config.Repository { return live().Repos() },
		FactoryLogin: func() string { return live().FactoryLogin },
		Required: func(rules []forge.RequiredStatus) (bool, error) {
			id, err := readAppID(live().GitHub.MergerAppIDFile)
			if err != nil {
				return false, fmt.Errorf("merger App id: %w", err)
			}
			return GateRequired(rules, skillscan.StatusContext, id), nil
		}}
}

// skillScanClients narrows a repository's connections to the watcher's two: the factory App's,
// and the merger App's, forge.Absent when it is not connected (the watcher reports it unwired). A
// repository without a factory App connection is one the watcher skips.
func skillScanClients(get func(repo string) (repoConn, bool)) func(repo string) (skillscan.Forge, skillscan.Merger, bool) {
	return func(repo string) (skillscan.Forge, skillscan.Merger, bool) {
		rc, ok := get(repo)
		if !ok || rc.gh == nil {
			return nil, nil, false
		}
		m, ok := rc.merger.(skillscan.Merger)
		if gh, isGH := rc.merger.(*forge.GitHub); !ok || (isGH && gh == nil) {
			m = forge.Absent{}
		}
		return rc.gh, m, true
	}
}

// jobLogs is skillscan.LogReader over the API server: the log of a Job's succeeded pod, found by
// the job-name label the Job controller sets.
type jobLogs struct{ cs kubernetes.Interface }

// JobLog reads at most limit bytes of the log of job's succeeded pod. No such pod is an error.
func (l jobLogs) JobLog(ctx context.Context, namespace, job string, limit int64) ([]byte, error) {
	pods, err := l.cs.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labels.Set{"job-name": job}.String()})
	if err != nil {
		return nil, fmt.Errorf("list scan pods: %w", err)
	}
	name := ""
	for _, p := range pods.Items {
		if p.Status.Phase == corev1.PodSucceeded {
			name = p.Name
			break
		}
	}
	if name == "" {
		return nil, errors.New("no succeeded scan pod")
	}
	rc, err := l.cs.CoreV1().Pods(namespace).GetLogs(name, &corev1.PodLogOptions{Container: skillScanContainer, LimitBytes: &limit}).Stream(ctx)
	if err != nil {
		return nil, fmt.Errorf("scan pod log: %w", err)
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(io.LimitReader(rc, limit))
	if err != nil {
		return nil, fmt.Errorf("scan pod log: %w", err)
	}
	return b, nil
}
