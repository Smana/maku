// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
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
				{"30 s, the nameservers, a public address and cloud metadata", reflect.DeepEqual(ic.Args, []string{"30", "/etc/resolv.conf:53", "1.1.1.1:443", "169.254.169.254:80"})},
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

// listen is a loopback listener that accepts and closes every connection until the test ends.
func listen(t *testing.T, addr string) net.Listener {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", addr)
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
	return l
}

// refused is a loopback port held by a socket that never listens: a connection is refused, and no
// other test can take the port.
func refused(t *testing.T) string {
	t.Helper()
	_, a := bound(t)
	return a
}

func open(t *testing.T) string { return listen(t, "127.0.0.1:0").Addr().String() }

// udpOpen is a loopback UDP responder (simulating a live UDP-only DNS resolver) with TCP closed.
func udpOpen(t *testing.T) string {
	t.Helper()
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			// Echo back a minimal DNS reply header so recv() sees a live UDP resolver.
			if n >= 2 {
				_, _ = pc.WriteTo([]byte{buf[0], buf[1], 0x81, 0x80, 0, 0, 0, 0, 0, 0, 0, 0}, addr)
			}
		}
	}()
	return pc.LocalAddr().String()
}

// openFor accepts for d, then refuses: a deny policy enforced late.
func openFor(d time.Duration) func(*testing.T) string {
	return func(t *testing.T) string {
		l := listen(t, "127.0.0.1:0")
		time.AfterFunc(d, func() { _ = l.Close() })
		return l.Addr().String()
	}
}

// refusedFor refuses for d, then accepts: one blocked round must not be enough. The socket is
// bound from the start and only starts listening after d, so no other test can take its port;
// connections complete into its backlog, unaccepted.
func refusedFor(d time.Duration) func(*testing.T) string {
	return func(t *testing.T) string {
		fd, a := bound(t)
		lit := make(chan error, 1)
		time.AfterFunc(d, func() { lit <- syscall.Listen(fd, 16) })
		t.Cleanup(func() {
			if err := <-lit; err != nil {
				t.Errorf("listen on %s: %v", a, err)
			}
		})
		return a
	}
}

// bound is a TCP socket bound to a loopback port and not listening: a connection is refused.
func bound(t *testing.T) (int, string) {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	if err := syscall.Bind(fd, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatal(err)
	}
	sa, err := syscall.Getsockname(fd)
	if err != nil {
		t.Fatal(err)
	}
	return fd, net.JoinHostPort("127.0.0.1", strconv.Itoa(sa.(*syscall.SockaddrInet4).Port))
}

// dropped is a listener whose accept queue is full (backlog 0, one connection held): Linux drops
// a new SYN, so a connection times out, as under Cilium's deny.
func dropped(t *testing.T) string {
	t.Helper()
	fd, a := bound(t)
	if err := syscall.Listen(fd, 0); err != nil {
		t.Fatal(err)
	}
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", a)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return a
}

// The probe itself, run by the host's python3: it exits 0 only after two consecutive rounds that
// saw every target blocked, and non-zero when that does not come by its deadline or the API
// server's address is unknown.
func TestEgressProbe(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 on PATH")
	}
	type addr = func(*testing.T) string
	cases := map[string]struct {
		api, public addr
		resolv      string // the resolv.conf body; "-" for no file
		ns          addr   // the nameserver's address, its port the probe's DNS port
		noAPI       bool
		seconds     string
		code        int
		stderr      string
		atLeast     time.Duration
	}{
		"every target refused twice: 0": {api: refused, public: refused, seconds: "10", code: 0, atLeast: 2 * time.Second},
		"open throughout: 1, after the last round that starts in time": {api: open, public: refused, seconds: "3", code: 1,
			stderr: "egress still open", atLeast: 2 * time.Second},
		"a public address open: 1": {api: refused, public: open, seconds: "3", code: 1, stderr: "egress still open"},
		"open, then refused for two rounds: 0": {api: openFor(time.Second), public: refused, seconds: "10", code: 0,
			atLeast: 3500 * time.Millisecond},
		"one blocked round, then open: keeps waiting, 1": {api: refusedFor(time.Second), public: refused, seconds: "5",
			code: 1, stderr: "egress still open", atLeast: 4 * time.Second},
		"a dropped connection counts as blocked: 0": {api: dropped, public: dropped, seconds: "15", code: 0,
			atLeast: 5 * time.Second},
		// An invalid scope id fails in getaddrinfo's numeric parse, with no resolver lookup.
		"an error that is no refusal is not blocked: 1": {api: refused, public: func(*testing.T) string { return "[::1%maku-no-such-if]:443" },
			seconds: "3", code: 1, stderr: "egress still open to ::1%maku-no-such-if:443"},
		"the nameserver open: 1": {api: refused, public: refused, ns: open, resolv: "# x\nsearch a.svc\nnameserver 127.0.0.1\n",
			seconds: "3", code: 1, stderr: "egress still open to 127.0.0.1:"},
		"the nameserver open on UDP only: 1": {api: refused, public: refused, ns: udpOpen, resolv: "nameserver 127.0.0.1\n",
			seconds: "3", code: 1, stderr: "egress still open to 127.0.0.1:"},
		"second nameserver open (TCP): 1": {api: refused, public: refused, ns: open, resolv: "nameserver 127.0.0.2\nnameserver 127.0.0.1\n",
			seconds: "3", code: 1, stderr: "egress still open to 127.0.0.1:"},
		"second nameserver open (UDP): 1": {api: refused, public: refused, ns: udpOpen, resolv: "nameserver 127.0.0.2\nnameserver 127.0.0.1\n",
			seconds: "3", code: 1, stderr: "egress still open to 127.0.0.1:"},
		"multiple nameservers all refused: 0": {api: refused, public: refused, ns: refused, resolv: "nameserver 127.0.0.2\nnameserver 127.0.0.1\n",
			seconds: "10", code: 0},
		"the nameserver refused: 0": {api: refused, public: refused, ns: refused, resolv: "nameserver 127.0.0.1\n",
			seconds: "10", code: 0},
		"no nameserver line: skipped, 0": {api: refused, public: refused, resolv: "search a.svc\n", seconds: "10", code: 0},
		"no resolv.conf: skipped, 0":     {api: refused, public: refused, resolv: "-", seconds: "10", code: 0},
		"no API server address: 2": {api: refused, public: refused, noAPI: true, seconds: "3", code: 2,
			stderr: "KUBERNETES_SERVICE_HOST"},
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
			resolv, dnsPort := filepath.Join(t.TempDir(), "resolv.conf"), "53"
			if tc.ns != nil {
				_, dnsPort, _ = net.SplitHostPort(tc.ns(t))
			}
			if tc.resolv != "-" {
				if err := os.WriteFile(resolv, []byte(tc.resolv), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, py, "-I", "-c", egressProbe, tc.seconds, resolv+":"+dnsPort, tc.public(t))
			cmd.Env = env
			var stderr strings.Builder
			cmd.Stderr = &stderr
			start := time.Now()
			err = cmd.Run()
			took := time.Since(start)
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
			if took < tc.atLeast {
				t.Errorf("exited after %s, want at least %s", took, tc.atLeast)
			}
			if s, _ := strconv.ParseFloat(tc.seconds, 64); took > time.Duration(s*float64(time.Second))+4*time.Second {
				t.Errorf("exited after %s, past its %ss deadline plus one round", took, tc.seconds)
			}
		})
	}
}
