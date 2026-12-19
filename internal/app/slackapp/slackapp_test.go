// SPDX-License-Identifier: Apache-2.0

package slackapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Smana/maku/internal/chat/slack"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/humanapi"
	"github.com/Smana/maku/internal/webhook"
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
	run, err := startSlackApp(ctx, slackLog(), []string{"--config", cfg}, os.Getenv, slackHooks{})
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
	a, feed := newSlackApp(cfg, nil, slackLog())
	if a.TeamID != slackTeam || a.RoomsURL != cfg.RoomsURL || len(a.Channels) != 1 {
		t.Fatalf("%+v", a)
	}
	if a.Slack == nil || a.Broker == nil || a.Threads == nil || a.WebhookKeys == nil || a.Transport != "events" ||
		a.Repos == nil || a.Home == nil {
		t.Fatalf("unwired: %+v", a)
	}
	if id := a.BotUserID; id != "U0BOT" {
		t.Fatalf("bot user %q", id)
	}
	if keys, err := a.WebhookKeys(); err != nil || len(keys) != 1 {
		t.Fatalf("%v %v", keys, err)
	}
	if feed == nil || feed.Poster == nil || feed.Threads == nil || feed.Facts == nil || feed.Workspace != slackTeam {
		t.Fatalf("the DM feed is unwired: %+v", feed)
	}
}

// AC6 through the binary's own wiring: a DM-filed room's lifecycle event, delivered signed to
// /webhooks, is told in its DM thread and posted once in dmFeedChannel, with no DM text, and the feed
// message is recorded on the room's binding.
func TestRunSlackApp_DMFeedIsWired(t *testing.T) {
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"tok","token_type":"Bearer","expires_in":3600}`)
	}))
	defer issuer.Close()
	var (
		mu      sync.Mutex
		patches []string
	)
	broker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/chat/threads/aaaaaaaa":
			_, _ = io.WriteString(w, `{"thread":{"channel":"D0123ABC","thread":"1729.0001","room":"aaaaaaaa","repository":"Smana/ai-native-ref",`+
				`"author":"U02DEF","isDM":true}}`)
		case r.Method == http.MethodPatch && r.URL.Path == "/api/chat/threads/aaaaaaaa":
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			patches = append(patches, string(b))
			mu.Unlock()
			_, _ = io.WriteString(w, `{"result":"ok"}`)
		default: // the task read: refused, so the feed line is the restricted one
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer broker.Close()
	var posts []map[string]any
	slackAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		posts = append(posts, m)
		n := len(posts)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"ok":true,"ts":"1800.%04d"}`, n)
	}))
	defer slackAPI.Close()
	cfg := slackFiles(t, slackChannels+"dmFeedChannel: C0FEED01\napiBaseURL: "+slackAPI.URL+"/\n")
	sub(t, filepath.Dir(cfg), "https://issuer.example", issuer.URL)
	sub(t, filepath.Dir(cfg), "https://room-broker.agents.svc.cluster.local", broker.URL)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run, err := startSlackApp(ctx, slackLog(), []string{"--config", cfg}, os.Getenv, slackHooks{})
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"room.task_triaged","room":"aaaaaaaa"}`)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+run.Webhooks.String()+"/webhooks", bytes.NewReader(body))
	for k, v := range webhook.Sign([][]byte{make([]byte, 32)}, "msg_1", time.Now(), body) {
		req.Header[k] = v
	}
	resp, err := httpx.New(10*time.Second, nil).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delivery: %d", resp.StatusCode)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(posts) != 2 || posts[0]["channel"] != "D0123ABC" || posts[1]["channel"] != "C0FEED01" {
		t.Fatalf("posts %v", posts)
	}
	if line, _ := posts[1]["text"].(string); line != "filed · https://rooms.example/r/aaaaaaaa" {
		t.Fatalf("feed line %q", line)
	}
	if len(patches) != 1 || !strings.Contains(patches[0], `"feedChannel":"C0FEED01"`) || !strings.Contains(patches[0], `"feedMessage":"1800.0002"`) {
		t.Fatalf("patches %v", patches)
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
	if _, err := startSlackApp(t.Context(), slackLog(), nil, func(string) string { return "" }, slackHooks{}); err == nil {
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
			_, err := startSlackApp(t.Context(), slackLog(), []string{"--config", cfg}, os.Getenv, slackHooks{})
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "SUPERSECRET") {
				t.Fatalf("want a refusal naming %s: %v", tc.want, err)
			}
		})
	}
}

// Socket Mode, the default, starts with no kubeconfig and no service account: the thread map is the
// broker's. It serves no Slack door, only /webhooks and the ops listener; it opens the connection with
// the app-level token, ACKs an envelope once the App's pool takes it, reports the connection as
// maku_slack_socket_state, and drains cleanly when the context ends.
func TestRunSlackApp_SocketModeStartsWithoutKubeconfig(t *testing.T) {
	t.Setenv("KUBECONFIG", "")
	_ = os.Unsetenv("KUBECONFIG")
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	_ = os.Unsetenv("KUBERNETES_SERVICE_HOST")
	acked := make(chan string, 1)
	slackAPI := fakeSocketSlack(t, func(ctx context.Context, c *websocket.Conn) {
		write(ctx, t, c, `{"type":"hello"}`)
		write(ctx, t, c, `{"type":"events_api","envelope_id":"env-1","payload":{"type":"event_callback","team_id":"`+slackTeam+
			`","event_id":"Ev1","event":{"type":"reaction_added","user":"U02DEF","reaction":"eyes","item":{"type":"message","channel":"C03","ts":"1.0"}}}}`)
		_, raw, err := c.Read(ctx)
		if err != nil {
			t.Errorf("read ack: %v", err)
			return
		}
		acked <- string(raw)
	})
	cfg := slackFiles(t, slackChannels)
	sub(t, filepath.Dir(cfg), "transport: events", "transport: socket\napiBaseURL: "+slackAPI.URL+"/api/")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run, err := startSlackApp(ctx, slackLog(), []string{"--config", cfg}, os.Getenv, slackHooks{socketHC: slackAPI.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if run.Events != nil {
		t.Fatalf("Socket Mode opened the events listener on %v", run.Events)
	}
	select {
	case got := <-acked:
		if got != `{"envelope_id":"env-1"}` {
			t.Fatalf("ack %s", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no ack")
	}
	if st, body := httpDo(t, http.MethodGet, run.Ops, "/readyz"); st != http.StatusOK {
		t.Fatalf("/readyz: %d %s", st, body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, body := httpDo(t, http.MethodGet, run.Ops, "/metrics")
		if strings.Contains(body, "maku_slack_socket_state 1") &&
			strings.Contains(body, `maku_slack_app_requests_total{outcome="ignored",route="events"} 1`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("metrics: %s", body)
		}
		select {
		case <-time.After(20 * time.Millisecond):
		case <-t.Context().Done():
		}
	}
	if st, _ := httpDo(t, http.MethodPost, run.Webhooks, "/slack/events"); st != http.StatusNotFound {
		t.Fatalf("the webhooks listener serves the Slack door: %d", st)
	}
	cancel()
	done := make(chan error, 1)
	go func() { done <- run.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("wait: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Wait did not return")
	}
}

// The Events API door holds no signing secret: an event is handed to the broker's /api/chat/verify
// with its raw bytes and Slack's two headers, and acted on only once the broker says it is Slack's.
// Both of Slack's request URLs, events and interactivity, reach the one door.
func TestRunSlackApp_EventsModeServesEdgeWithoutSigningSecret(t *testing.T) {
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"tok","token_type":"Bearer","expires_in":3600}`)
	}))
	defer issuer.Close()
	type asked struct{ body, sig, ts, auth string }
	verified := make(chan asked, 4)
	broker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat/verify" {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		verified <- asked{string(b), r.Header.Get("X-Slack-Signature"), r.Header.Get("X-Slack-Request-Timestamp"), r.Header.Get("Authorization")}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"result":"invalid_signature"}`)
	}))
	defer broker.Close()
	cfg := slackFiles(t, slackChannels)
	sub(t, filepath.Dir(cfg), "https://issuer.example", issuer.URL)
	sub(t, filepath.Dir(cfg), "https://room-broker.agents.svc.cluster.local", broker.URL)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run, err := startSlackApp(ctx, slackLog(), []string{"--config", cfg}, os.Getenv, slackHooks{})
	if err != nil {
		t.Fatal(err)
	}
	event := `{"type":"event_callback","team_id":"` + slackTeam + `","event_id":"Ev1","event":{"type":"app_mention","channel":"C03","user":"U02DEF","ts":"1.0","text":"hi"}}`
	for _, path := range []string{"/slack/events", "/slack/interactions"} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+run.Events.String()+path, strings.NewReader(event))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Slack-Signature", "v0=forged")
		req.Header.Set("X-Slack-Request-Timestamp", "1700000000")
		resp, err := httpx.New(5*time.Second, nil).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s: a forged event answered %d, want 401", path, resp.StatusCode)
		}
		select {
		case got := <-verified:
			if got.body != event || got.sig != "v0=forged" || got.ts != "1700000000" || got.auth != "Bearer tok" {
				t.Fatalf("%s: the broker was not sent the raw request as the App's principal: %+v", path, got)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the broker was never asked", path)
		}
	}
	// A button press comes form-encoded to the same /slack/events URL (Slack's Interactivity request
	// URL is set to it): the door tells it by its content type, and a non-write click is verified too.
	click := url.Values{"payload": {`{"type":"block_actions","team":{"id":"` + slackTeam + `"},"user":{"id":"U02DEF"},"channel":{"id":"C03"},` +
		`"actions":[{"action_id":"factory_proposal_cancel","value":"v1|proposal|x|1","action_ts":"1.2"}],"container":{"message_ts":"1.1"},"message":{"ts":"1.1"}}`}}.Encode()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+run.Events.String()+"/slack/events", strings.NewReader(click))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Slack-Signature", "v0=forged")
	req.Header.Set("X-Slack-Request-Timestamp", "1700000000")
	resp, err := httpx.New(5*time.Second, nil).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a forged button press on /slack/events answered %d, want 401", resp.StatusCode)
	}
	select {
	case got := <-verified:
		if got.body != click {
			t.Fatalf("the press's raw body did not reach the broker: %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the press was never verified")
	}
	cancel()
	_ = run.Wait()
}

// fakeSocketSlack is Slack's apps.connections.open and its WebSocket in one TLS server; script runs on
// the one connection it accepts, then the server reads until the client goes.
func fakeSocketSlack(t *testing.T, script func(ctx context.Context, c *websocket.Conn)) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/apps.connections.open", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer xapp-1" {
			t.Errorf("apps.connections.open with %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"url":"wss://`+r.Host+`/link"}`)
	})
	var once sync.Once
	mux.HandleFunc("GET /link", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		once.Do(func() { script(ctx, c) })
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func write(ctx context.Context, t *testing.T, c *websocket.Conn, frame string) {
	t.Helper()
	if err := c.Write(ctx, websocket.MessageText, []byte(frame)); err != nil {
		t.Errorf("server write: %v", err)
	}
}

// An http issuer is for a test on loopback only.
func TestStartSlackAppAllowsALoopbackHTTPIssuer(t *testing.T) {
	cfg := slackFiles(t, slackChannels)
	sub(t, filepath.Dir(cfg), "https://issuer.example", "http://127.0.0.1:9")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run, err := startSlackApp(ctx, slackLog(), []string{"--config", cfg}, os.Getenv, slackHooks{})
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

// Final review I1 / Bug #10: broker HTTP calls (including intake_plan and POST /api/chat/tasks)
// use slackBrokerTimeout (30 s) matching the broker's 25 s MCP / 30 s route timeouts, while the
// Slack Web API client keeps slackTimeout (15 s) and amend keeps slackAmendTimeout (> 27 s).
func TestSlackAppAmendClientOutlastsTheAmendBudget(t *testing.T) {
	cfg, err := slack.LoadConfig(slackFiles(t, slackChannels))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := newSlackApp(cfg, nil, slackLog())
	b, ok := a.Broker.(slack.Broker)
	if !ok {
		t.Fatalf("broker is %T", a.Broker)
	}
	if b.AmendHC == nil || b.AmendHC.Timeout <= humanapi.DefaultChatAmendBudget {
		t.Fatalf("amend client %+v, want a timeout above %s", b.AmendHC, humanapi.DefaultChatAmendBudget)
	}
	if b.HC.Timeout != slackBrokerTimeout {
		t.Fatalf("broker calls' timeout = %s, want %s", b.HC.Timeout, slackBrokerTimeout)
	}
	sc, ok := a.Slack.(*slack.Client)
	if !ok {
		t.Fatalf("slack client is %T", a.Slack)
	}
	if sc.HC.Timeout != slackTimeout {
		t.Fatalf("slack API client timeout = %s, want %s", sc.HC.Timeout, slackTimeout)
	}
}

// D7: legacy intents and collectReplies keys log a structured deprecation warning at startup and
// do not block startup.
func TestStartSlackApp_LogsDeprecationForLegacyIntents(t *testing.T) {
	cfgPath := slackFiles(t, "channels:\n  C03:\n    repositories: [Smana/ai-native-ref]\n    maxCostUSD: 2\n    intents: shadow\n    collectReplies: true\n")
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	ctx, cancel := context.WithCancel(t.Context())
	run, err := startSlackApp(ctx, log, []string{"--config", cfgPath}, func(string) string { return "" }, slackHooks{})
	if err != nil {
		cancel()
		t.Fatalf("startSlackApp failed with legacy keys: %v", err)
	}
	cancel()
	_ = run.Wait()
	got := logs.String()
	for _, want := range []string{`"key":"intents"`, `"key":"collectReplies"`, `"channel":"C03"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("startup logs %q missing %s", got, want)
		}
	}
}
