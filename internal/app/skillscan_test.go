// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/skillscan"
)

const scanDigest = "ghcr.io/smana/maku-skillspector@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestSkillScanWatcher(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	idFile := filepath.Join(t.TempDir(), "merger-app-id")
	if err := os.WriteFile(idFile, []byte("42\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		scan       config.SkillScan
		wantNil    bool
		wantNS     string
		wantSA     string
		wantIso    string
		wantSlots  int
		wantTime   time.Duration
		wantRTC    string
		wantMaxIn  int64
		wantMerger bool // whether Required answers true for maku/skill-scan from App 42
	}{
		"disabled builds nothing": {scan: config.SkillScan{Image: scanDigest}, wantNil: true},
		"defaults take the factory's namespace": {
			scan:   config.SkillScan{Enabled: true, Image: scanDigest},
			wantNS: "factory-ns", wantSA: "maku-skill-scan", wantIso: config.SkillScanIsolationCilium,
			wantSlots: 2, wantTime: 180 * time.Second, wantMaxIn: 4 << 20, wantMerger: true,
		},
		"every key carried": {
			scan: config.SkillScan{Enabled: true, Image: scanDigest, Namespace: "scans", ServiceAccount: "scanner",
				RuntimeClassName: "gvisor", MaxConcurrent: 4, Timeout: config.Duration{Duration: time.Minute},
				MaxInputBytes: 1 << 20, Isolation: config.SkillScanIsolationNetworkPolicy},
			wantNS: "scans", wantSA: "scanner", wantIso: config.SkillScanIsolationNetworkPolicy, wantRTC: "gvisor",
			wantSlots: 4, wantTime: time.Minute, wantMaxIn: 1 << 20, wantMerger: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := &config.Config{FactoryLogin: "factory[bot]", SkillScan: tc.scan}
			cfg.GitHub.MergerAppIDFile = idFile
			live := func() *config.Config { return cfg }
			w := skillScanWatcher(cfg, live, "factory-ns", nil, fake.NewClientset(), nil, nil, log)
			if tc.wantNil {
				if w != nil {
					t.Fatalf("watcher = %+v, want nil", w)
				}
				return
			}
			r, ok := w.Runner.(*skillscan.Runner)
			if !ok {
				t.Fatalf("runner = %T, want *skillscan.Runner", w.Runner)
			}
			want := skillscan.JobSpec{Namespace: tc.wantNS, Image: scanDigest, ServiceAccount: tc.wantSA,
				RuntimeClass: tc.wantRTC, Timeout: tc.wantTime, MaxInputBytes: tc.wantMaxIn, Isolation: tc.wantIso}
			if r.Spec != want {
				t.Fatalf("spec = %+v, want %+v", r.Spec, want)
			}
			if cap(r.Slots) != tc.wantSlots {
				t.Fatalf("cap(Slots) = %d, want %d", cap(r.Slots), tc.wantSlots)
			}
			if r.Now == nil || r.Log == nil || r.Logs == nil || r.Poll < time.Second {
				t.Fatalf("runner unwired: Now %v, Log %v, Logs %v, Poll %s", r.Now != nil, r.Log != nil, r.Logs != nil, r.Poll)
			}
			if w.Now == nil || w.Log == nil || w.Repos == nil || w.Every != skillscan.DefaultEvery {
				t.Fatalf("watcher unwired: Now %v, Log %v, Repos %v, Every %s", w.Now != nil, w.Log != nil, w.Repos != nil, w.Every)
			}
			if got := w.FactoryLogin(); got != "factory[bot]" {
				t.Fatalf("FactoryLogin = %q", got)
			}
			got, err := w.Required([]forge.RequiredStatus{{Context: skillscan.StatusContext, IntegrationID: 42}})
			if err != nil || got != tc.wantMerger {
				t.Fatalf("Required = %v, %v; want %v", got, err, tc.wantMerger)
			}
			if got, err := w.Required([]forge.RequiredStatus{{Context: skillscan.StatusContext, IntegrationID: 7}}); err != nil || got {
				t.Fatalf("Required from another App = %v, %v; want false", got, err)
			}
			cfg.GitHub.MergerAppIDFile = filepath.Join(t.TempDir(), "absent")
			if _, err := w.Required(nil); err == nil {
				t.Fatal("Required with an unreadable App id: want an error")
			}
		})
	}
}

func TestSkillScanClients(t *testing.T) {
	gh := &forge.GitHub{}
	conns := map[string]repoConn{
		"o/full":      {gh: gh, merger: gh},
		"o/no-merger": {gh: gh},
		"o/no-gh":     {merger: gh},
	}
	clients := skillScanClients(func(name string) (repoConn, bool) { c, ok := conns[name]; return c, ok })
	for name, tc := range map[string]struct {
		repo       string
		wantOK     bool
		wantAbsent bool
	}{
		"a wired repository":             {repo: "o/full", wantOK: true},
		"no merger reads as Absent":      {repo: "o/no-merger", wantOK: true, wantAbsent: true},
		"no factory App connection":      {repo: "o/no-gh"},
		"a repository the factory lacks": {repo: "o/other"},
	} {
		t.Run(name, func(t *testing.T) {
			f, m, ok := clients(tc.repo)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if f == nil {
				t.Fatal("forge is nil")
			}
			if _, absent := m.(forge.Absent); absent != tc.wantAbsent {
				t.Fatalf("merger = %T, want Absent %v", m, tc.wantAbsent)
			}
		})
	}
}

func TestSkillScanJobLogs(t *testing.T) {
	pod := func(name, job string, phase corev1.PodPhase) *corev1.Pod {
		return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "scans", Labels: map[string]string{"job-name": job}},
			Status: corev1.PodStatus{Phase: phase}}
	}
	for name, tc := range map[string]struct {
		pods    []runtime.Object
		body    string
		limit   int64
		want    string
		wantErr bool
	}{
		"the job's succeeded pod": {pods: []runtime.Object{pod("a", "skill-scan-x", corev1.PodSucceeded), pod("b", "other", corev1.PodSucceeded)},
			body: `{"ok":true}`, limit: 64, want: `{"ok":true}`},
		"cut at the limit":     {pods: []runtime.Object{pod("a", "skill-scan-x", corev1.PodSucceeded)}, body: "0123456789", limit: 4, want: "0123"},
		"no pod is an error":   {pods: []runtime.Object{pod("b", "other", corev1.PodSucceeded)}, limit: 64, wantErr: true},
		"a failed pod is none": {pods: []runtime.Object{pod("a", "skill-scan-x", corev1.PodFailed)}, limit: 64, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			cs := fake.NewClientset(tc.pods...)
			var opts *corev1.PodLogOptions
			var read string
			cs.PrependReactor("get", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
				g, ok := a.(k8stesting.GenericAction)
				if !ok || a.GetSubresource() != "log" {
					return false, nil, nil
				}
				opts, _ = g.GetValue().(*corev1.PodLogOptions)
				read = a.GetNamespace()
				return true, &runtime.Unknown{Raw: []byte(tc.body)}, nil
			})
			b, err := jobLogs{cs: cs}.JobLog(context.Background(), "scans", "skill-scan-x", tc.limit)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("log = %q, want an error", b)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tc.want {
				t.Fatalf("log = %q, want %q", b, tc.want)
			}
			if opts == nil || opts.LimitBytes == nil || *opts.LimitBytes != tc.limit || opts.Container != "skillspector" || read != "scans" {
				t.Fatalf("log options = %+v in %q", opts, read)
			}
		})
	}
}

// The smoke test runs the image with the Job's own command: a wrapper changed in one place only
// would pass the smoke test while the Job runs another.
func TestSkillScanSmokeRunsTheJobsWrapper(t *testing.T) {
	objs, err := skillscan.Build(skillscan.Input{Repo: "o/r", Number: 1, Head: "abc", Files: map[string][]byte{"s/SKILL.md": []byte("x")}},
		skillscan.JobSpec{Namespace: "n", Image: scanDigest, ServiceAccount: "sa", Timeout: time.Minute, MaxInputBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	wrapper := objs.Job.Spec.Template.Spec.Containers[0].Args[0]
	smoke, err := os.ReadFile(filepath.Join("..", "..", "images", "maku-skillspector", "tests", "smoke.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(smoke), "wrapper='"+wrapper+"'") {
		t.Fatalf("smoke.sh does not carry the Job's wrapper verbatim:\n%s", wrapper)
	}
}

// maku/skill-scan is the merger App's status: its token asks statuses: write once the scan is on,
// as it does for maku/merge-gate alone.
func TestMergerPostsStatusUnderSkillScan(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg  config.Config
		want bool
	}{
		"neither": {},
		"a repository with the gate status off": {cfg: config.Config{Repositories: []config.Repository{
			{Name: "o/r", Merge: config.Merge{GateStatus: new(false)}}}}},
		"the gate status only": {cfg: config.Config{Repositories: []config.Repository{{Name: "o/r"}}}, want: true},
		"the skill scan":       {cfg: config.Config{SkillScan: config.SkillScan{Enabled: true, Image: scanDigest}}, want: true},
		"the skill scan, the gate status off": {cfg: config.Config{SkillScan: config.SkillScan{Enabled: true, Image: scanDigest},
			Repositories: []config.Repository{{Name: "o/r", Merge: config.Merge{GateStatus: new(false)}}}}, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := mergerScopeFor(&tc.cfg, "o/r").status; got != tc.want {
				t.Fatalf("merger scope status = %v, want %v", got, tc.want)
			}
		})
	}
}
