// SPDX-License-Identifier: Apache-2.0

package slackapp

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/chat/slack"
	"github.com/Smana/maku/internal/httpx"
)

const slackTeam = "T01ABC"

// slackFiles writes the files a valid config names and the config itself, listeners on :0.
func slackFiles(t *testing.T, channels string) string {
	t.Helper()
	dir := t.TempDir()
	for name, v := range map[string]string{"uid": "U0BOT", "tok": "xoxb-1", "app": "xapp-1", "cid": "id", "csec": "secret", "pid": "123",
		"key": base64.StdEncoding.EncodeToString(make([]byte, 32))} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(v+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := fmt.Sprintf(`teamID: %s
botUserIDFile: %[2]s/uid
botTokenFile: %[2]s/tok
transport: events
appTokenFile: %[2]s/app
webhookKeyFile: %[2]s/key
clientIDFile: %[2]s/cid
clientSecretFile: %[2]s/csec
projectIDFile: %[2]s/pid
issuerURL: https://issuer.example
brokerURL: https://room-broker.agents.svc.cluster.local
roomsURL: https://rooms.example
namespace: agents
eventsAddr: 127.0.0.1:0
webhooksAddr: 127.0.0.1:0
opsAddr: 127.0.0.1:0
%s`, slackTeam, dir, channels)
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const slackChannels = "channels:\n  C03:\n    repositories: [Smana/ai-native-ref]\n    maxCostUSD: 2\n"

func slackLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func httpDo(t *testing.T, method string, addr net.Addr, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, "http://"+addr.String()+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := httpx.New(5*time.Second, nil).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// The three listeners bind, the probes answer, the events door reads nothing it cannot parse (it
// holds no secret: the broker verifies), and cancelling the context drains to a nil Wait.
func TestStartSlackApp(t *testing.T) {
	cfg := slackFiles(t, slackChannels)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run, err := startSlackApp(ctx, slackLog(), []string{"--config", cfg}, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []net.Addr{run.Events, run.Webhooks, run.Ops} {
		if a == nil || strings.HasSuffix(a.String(), ":0") {
			t.Fatalf("not bound: %v", a)
		}
	}
	for _, p := range []string{"/healthz", "/readyz"} {
		if st, body := httpDo(t, http.MethodGet, run.Ops, p); st != http.StatusOK {
			t.Fatalf("%s: %d %s", p, st, body)
		}
	}
	if st, _ := httpDo(t, http.MethodPost, run.Events, "/slack/events"); st != http.StatusBadRequest {
		t.Fatalf("an empty event: %d", st)
	}
	if _, body := httpDo(t, http.MethodGet, run.Ops, "/metrics"); !strings.Contains(body, `maku_slack_app_requests_total{outcome="bad_request",route="events"} 1`) ||
		strings.Contains(body, "factory_slack_") {
		t.Fatalf("metrics: %s", body)
	} else if strings.Contains(body, "maku_rooms_") || strings.Contains(body, "maku_intake_") {
		// The App's recorder holds its own two proposal families, not a metrics.Set: the broker's room
		// gauges are not the App's to serve (CD7's scrape carries maku_slack_* alone).
		t.Fatalf("the App serves the broker's series: %s", body)
	}
	cancel()
	done := make(chan error, 1)
	go func() { done <- run.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("wait: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Wait did not return")
	}
}

// An empty TeamID drops every event, so the wiring sets it from the config.
func TestSlackAppIsWiredWithTheConfigsTeam(t *testing.T) {
	cfg, err := slack.LoadConfig(slackFiles(t, slackChannels))
	if err != nil {
		t.Fatal(err)
	}
	a := newSlackApp(cfg, nil, slackLog())
	if a.TeamID != slackTeam || a.RoomsURL != cfg.RoomsURL || len(a.Channels) != 1 {
		t.Fatalf("%+v", a)
	}
	if a.Slack == nil || a.Broker == nil || a.Threads == nil || a.WebhookKeys == nil || a.Transport != "events" {
		t.Fatalf("unwired: %+v", a)
	}
	if id := a.BotUserID; id != "U0BOT" {
		t.Fatalf("bot user %q", id)
	}
	if keys, err := a.WebhookKeys(); err != nil || len(keys) != 1 {
		t.Fatalf("%v %v", keys, err)
	}
}

// A config the loader refuses never starts (a DM-only config, with no channel, is a valid one).
func TestRunSlackAppRefusesABadConfig(t *testing.T) {
	cfg := slackFiles(t, "channels:\n  not-a-channel: {}\n")
	err := RunSlackApp(t.Context(), slackLog(), []string{"--config", cfg}, os.Getenv)
	if err == nil || !strings.Contains(err.Error(), "config:") {
		t.Fatalf("%v", err)
	}
}

func TestStartSlackAppNeedsAConfigFlag(t *testing.T) {
	if _, err := startSlackApp(t.Context(), slackLog(), nil, func(string) string { return "" }); err == nil {
		t.Fatal("no --config and no env must fail")
	}
}

// Every file the App reads is checked at start: a missing or empty one, a webhook key that does
// not parse and a bad issuer are refused, naming the field and never the content.
func TestStartSlackAppRefusesAnUnusableInput(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(t *testing.T, dir string) // dir holds the files; the config is dir/config.yaml
		want   string
	}{
		"app token missing under socket": {func(t *testing.T, d string) { sub(t, d, "transport: events", "transport: socket"); rm(t, d, "app") }, "appTokenFile"},
		"app token empty under socket": {func(t *testing.T, d string) {
			sub(t, d, "transport: events", "transport: socket")
			put(t, d, "app", " \n")
		}, "appTokenFile"},
		"bot token empty":        {func(t *testing.T, d string) { put(t, d, "tok", "") }, "botTokenFile"},
		"webhook key missing":    {func(t *testing.T, d string) { rm(t, d, "key") }, "webhookKeyFile"},
		"webhook key unparsable": {func(t *testing.T, d string) { put(t, d, "key", "SUPERSECRETNOTBASE64!!\n") }, "webhookKeyFile"},
		"webhook key too short":  {func(t *testing.T, d string) { put(t, d, "key", base64.StdEncoding.EncodeToString([]byte("short"))) }, "webhookKeyFile"},
		"client id empty":        {func(t *testing.T, d string) { put(t, d, "cid", "") }, "clientIDFile"},
		"client secret missing":  {func(t *testing.T, d string) { rm(t, d, "csec") }, "clientSecretFile"},
		"project id empty":       {func(t *testing.T, d string) { put(t, d, "pid", "") }, "projectIDFile"},
		"bot user id empty":      {func(t *testing.T, d string) { put(t, d, "uid", "") }, "botUserIDFile"},
		"issuer http":            {func(t *testing.T, d string) { sub(t, d, "https://issuer.example", "http://issuer.example") }, "issuerURL"},
		"issuer relative":        {func(t *testing.T, d string) { sub(t, d, "https://issuer.example", "issuer.example") }, "issuerURL"},
		"issuer no scheme host":  {func(t *testing.T, d string) { sub(t, d, "https://issuer.example", "https://") }, "issuerURL"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := slackFiles(t, slackChannels)
			tc.mutate(t, filepath.Dir(cfg))
			_, err := startSlackApp(t.Context(), slackLog(), []string{"--config", cfg}, os.Getenv)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "SUPERSECRET") {
				t.Fatalf("want a refusal naming %s: %v", tc.want, err)
			}
		})
	}
}

// Under Socket Mode nothing public answers on the events listener: the door is the Events API's.
func TestStartSlackAppServesNoEventsDoorUnderSocket(t *testing.T) {
	cfg := slackFiles(t, slackChannels)
	sub(t, filepath.Dir(cfg), "transport: events", "transport: socket")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run, err := startSlackApp(ctx, slackLog(), []string{"--config", cfg}, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := httpDo(t, http.MethodPost, run.Events, "/slack/events"); st != http.StatusNotFound {
		t.Fatalf("the events door under socket: %d, want 404", st)
	}
	cancel()
	_ = run.Wait()
}

// An http issuer is for a test on loopback only.
func TestStartSlackAppAllowsALoopbackHTTPIssuer(t *testing.T) {
	cfg := slackFiles(t, slackChannels)
	sub(t, filepath.Dir(cfg), "https://issuer.example", "http://127.0.0.1:9")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run, err := startSlackApp(ctx, slackLog(), []string{"--config", cfg}, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	_ = run.Wait()
}

// The webhook handler runs up to 30s: the listener must not cut its answer off first.
func TestSlackServerWritesOutlastTheWebhookHandler(t *testing.T) {
	if wt := slackServer(http.NotFoundHandler(), slackLog()).WriteTimeout; wt <= 30*time.Second {
		t.Fatalf("WriteTimeout %v", wt)
	}
}

func rm(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, dir, name, v string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(v), 0o600); err != nil {
		t.Fatal(err)
	}
}

func sub(t *testing.T, dir, from, to string) {
	t.Helper()
	p := filepath.Join(dir, "config.yaml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, "config.yaml", strings.Replace(string(b), from, to, 1))
}

// The binary links no Kubernetes (AC7) and not internal/app, whose other binaries do: the wiring is
// this package alone. hack/slackdeps.sh says the same in the gate, naming the first package.
func TestMakuSlackLinksNoKubernetes(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go toolchain on PATH")
	}
	out, err := exec.CommandContext(t.Context(), gobin, "list", "-deps", "github.com/Smana/maku/cmd/maku-slack").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for p := range strings.Lines(string(out)) {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, "k8s.io/") || strings.Contains(p, "controller-runtime") || p == "github.com/Smana/maku/internal/app" {
			t.Fatalf("cmd/maku-slack links %s", p)
		}
	}
}
