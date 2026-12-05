// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/Smana/maku/internal/factory/config"
)

// The scan container starts only after an init container, the same image with the same hardening,
// has seen egress refused: a CNI that enforces the deny policy seconds after the pod starts never
// gives the scanner those seconds (T4-1). Build adds it whatever the isolation mode.
func TestBuildEgressProbe(t *testing.T) {
	for _, mode := range []string{"", config.SkillScanIsolationCilium, config.SkillScanIsolationNetworkPolicy} {
		t.Run("isolation "+mode, func(t *testing.T) {
			s := spec()
			s.Isolation = mode
			o, err := Build(Input{Repo: "smana/x", Number: 7, Head: "h", Files: map[string][]byte{"a/SKILL.md": []byte("x")}}, s)
			if err != nil {
				t.Fatal(err)
			}
			ps := o.Job.Spec.Template.Spec
			if len(ps.InitContainers) != 1 {
				t.Fatalf("init containers = %d, want the egress probe alone", len(ps.InitContainers))
			}
			ic, c := ps.InitContainers[0], ps.Containers[0]
			checks := []struct {
				name string
				ok   bool
			}{
				{"named", ic.Name == ProbeContainer},
				{"the scan's pinned image", ic.Image == s.Image && strings.Contains(ic.Image, "@sha256:")},
				{"isolated python, the embedded probe", reflect.DeepEqual(ic.Command, []string{"python3", "-I", "-c", egressProbe})},
				{"30 s, a public address", reflect.DeepEqual(ic.Args, []string{"30", "1.1.1.1:443"})},
				{"no env, no credential", len(ic.Env) == 0 && len(ic.EnvFrom) == 0},
				{"no volume", len(ic.VolumeMounts) == 0 && len(ic.VolumeDevices) == 0},
				{"the scan's security context", reflect.DeepEqual(ic.SecurityContext, c.SecurityContext)},
				{"requests", ic.Resources.Requests.Cpu().Cmp(resource.MustParse("10m")) == 0 &&
					ic.Resources.Requests.Memory().Cmp(resource.MustParse("32Mi")) == 0},
				{"limits", ic.Resources.Limits.Cpu().Cmp(resource.MustParse("100m")) == 0 &&
					ic.Resources.Limits.Memory().Cmp(resource.MustParse("64Mi")) == 0},
				{"no token in the pod", ps.AutomountServiceAccountToken != nil && !*ps.AutomountServiceAccountToken},
			}
			for _, ch := range checks {
				if !ch.ok {
					t.Errorf("%s", ch.name)
				}
			}
		})
	}
}

// The probe itself, run by the host's python3: it exits 0 only once every target refuses, and
// non-zero when one still accepts at its deadline or the API server's address is unknown.
func TestEgressProbe(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 on PATH")
	}
	open := func(t *testing.T) string {
		t.Helper()
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_ = c.Close()
			}
		}()
		return l.Addr().String()
	}
	closed := func(t *testing.T) string {
		t.Helper()
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		a := l.Addr().String()
		_ = l.Close()
		return a
	}
	cases := map[string]struct {
		api, public func(*testing.T) string
		noAPI       bool
		code        int
		stderr      string
	}{
		"both refused: exits 0":                  {api: closed, public: closed, code: 0},
		"the API server reachable: fails closed": {api: open, public: closed, code: 1, stderr: "egress still open"},
		"a public address reachable: fails":      {api: closed, public: open, code: 1, stderr: "egress still open"},
		"no API server address: fails":           {api: closed, public: closed, noAPI: true, code: 2, stderr: "KUBERNETES_SERVICE_HOST"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host, port, err := net.SplitHostPort(tc.api(t))
			if err != nil {
				t.Fatal(err)
			}
			env := []string{"PATH=" + os.Getenv("PATH"), "KUBERNETES_SERVICE_PORT=" + port}
			if !tc.noAPI {
				env = append(env, "KUBERNETES_SERVICE_HOST="+host)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, py, "-I", "-c", egressProbe, "2", tc.public(t))
			cmd.Env = env
			var stderr strings.Builder
			cmd.Stderr = &stderr
			start := time.Now()
			err = cmd.Run()
			code := 0
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if code != tc.code {
				t.Fatalf("exit %d, want %d; stderr: %s", code, tc.code, stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.stderr) {
				t.Errorf("stderr %q lacks %q", stderr.String(), tc.stderr)
			}
			if tc.code == 1 && time.Since(start) < 2*time.Second {
				t.Errorf("gave up after %s, before its %s deadline", time.Since(start), "2s")
			}
		})
	}
}
