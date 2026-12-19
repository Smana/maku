// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/bridgeapi"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/humanapi"
	"github.com/Smana/maku/internal/store"
)

// memChatLinks is the link tables: codes minted, and one linked chat user.
type memChatLinks struct {
	mu     sync.Mutex
	minted []store.ChatCode
	links  map[string]string // provider/workspace/user -> sub
}

func (m *memChatLinks) MintChatCode(_ context.Context, _ []byte, c store.ChatCode, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.minted = append(m.minted, c)
	return nil
}

func (m *memChatLinks) ChatCode(context.Context, []byte, time.Time) (store.ChatCode, error) {
	return store.ChatCode{}, errors.New("unused")
}

func (m *memChatLinks) LinkChat(context.Context, []byte, string, string, string, time.Time) (store.ChatCode, error) {
	return store.ChatCode{}, errors.New("unused")
}

func (m *memChatLinks) ChatLinksOf(context.Context, string) ([]store.ChatLink, error) {
	return nil, nil
}

func (m *memChatLinks) UnlinkChat(context.Context, string, string, string, string) (bool, error) {
	return false, nil
}

func (m *memChatLinks) ChatLink(_ context.Context, provider, workspace, user string) (string, bool, error) {
	sub, ok := m.links[provider+"/"+workspace+"/"+user]
	return sub, ok, nil
}

func (m *memChatLinks) SlackLink(ctx context.Context, team, user string) (string, bool, error) {
	return m.ChatLink(ctx, "slack", team, user)
}

func (m *memChatLinks) InsertIntentSample(context.Context, store.IntentSample, int) (int64, error) {
	return 0, nil
}

// bearerAs authenticates a bearer as the one principal it names, on either listener.
type bearerAs map[string]authn.Principal

func (b bearerAs) Authenticate(_ context.Context, raw string) (authn.Principal, error) {
	if p, ok := b[raw]; ok {
		return p, nil
	}
	return authn.Principal{}, authn.ErrUnauthenticated
}

// systems is bearerAs on the system API, which reads the request.
type systems bearerAs

func (s systems) Authenticate(r *http.Request) (authn.Principal, error) {
	raw, err := authn.Bearer(r)
	if err != nil {
		return authn.Principal{}, err
	}
	return bearerAs(s).Authenticate(r.Context(), raw)
}

// serve answers method path with body as bearer on h: the status and the body.
func serve(t *testing.T, h http.Handler, method, path, bearer, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// nativeChat is a file with only human.chat: no human.slack* block at all.
func nativeChat(intents *config.ChatIntentsConfig) config.Config {
	cfg := config.Config{Human: config.HumanConfig{Chat: config.ChatConfig{Intents: intents,
		Providers: config.ChatProviders{Slack: &config.ChatSlackConfig{Enabled: true, Principal: "slack-app", WorkspaceID: "T01ABC",
			Transport: config.ChatTransportSocket, LinkRepository: "Smana/links"}}}}}
	cfg.ApplyDefaults()
	return cfg
}

// Final review I1 + D7: a native human.chat install serves the self-serve link from its provider
// (with linkRepository), so a linked user's onBehalfOf resolves on /v1/tasks and the act routes
// instead of answering not_linked. Legacy human.chat.intents / human.slackIntents remain accepted
// in config for one release cycle, emit a structured startup deprecation warning, leave
// humans.Intents nil, and never list intent_classify on /mcp.
func TestBroker_NativeHumanChatServesLinksAndRetiresClassifier(t *testing.T) {
	t.Run("what a native file serves", func(t *testing.T) {
		cfg := nativeChat(&config.ChatIntentsConfig{URL: "http://gw/v1", APIKeyFile: "/k", PerUserPerHour: 7})
		st := &memChatLinks{links: map[string]string{"slack/T01ABC/U02": "sub-dana"}}
		app := authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true, AccessToken: "t", Expiry: time.Now().Add(time.Hour)}
		factory := authn.Principal{Kind: envelope.ActorSystem, ID: "system:factory"}
		humans := &humanapi.Server{MCP: true, Sponsored: bearerAs{"app": app}, PublicURL: "https://rooms.test"}
		api := &bridgeapi.Server{Systems: systems{"factory": factory}}
		var logBuf bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&logBuf, nil))
		wireChatLink(cfg, humans, api, st)
		wireChatIntents(cfg, humans, log)

		// The App lists and calls the link tools, and never lists retired intent_classify.
		h := humans.Routes()
		code, body := serve(t, h, http.MethodPost, "/mcp", "app", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		if code != http.StatusOK || !strings.Contains(body, `"slack_link_code"`) || strings.Contains(body, `"intent_classify"`) {
			t.Fatalf("tools/list: %d %s", code, body)
		}
		code, body = serve(t, h, http.MethodPost, "/mcp", "app",
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"slack_link_code","arguments":{"team":"T01ABC","user":"U07"}}}`)
		if code != http.StatusOK || !strings.Contains(body, "https://rooms.test/link/slack?code=") || len(st.minted) != 1 {
			t.Fatalf("slack_link_code: %d %s %+v", code, body, st.minted)
		}
		// The link page reads the account's login on linkRepository; Intents stays nil and warned.
		if humans.SlackLink.Repository != "Smana/links" || humans.Intents != nil {
			t.Fatalf("link %+v, classifier %+v (want nil)", humans.SlackLink, humans.Intents)
		}
		if !strings.Contains(logBuf.String(), "human.chat.intents") || !strings.Contains(logBuf.String(), "deprecated") {
			t.Fatalf("expected structured deprecation warning for human.chat.intents, got %q", logBuf.String())
		}

		// The factory resolves a linked user's onBehalfOf (/v1/tasks and the act routes) on the system API.
		code, body = serve(t, api.Routes(), http.MethodGet, "/v1/links/chat?identity=chat:slack:T01ABC/U02", "factory", "")
		var out struct{ Sub string }
		if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || out.Sub != "sub-dana" {
			t.Fatalf("link lookup: %d %s", code, body)
		}
		if code, _ := serve(t, api.Routes(), http.MethodGet, "/v1/links/chat?identity=chat:slack:T01ABC/U99", "factory", ""); code != http.StatusNotFound {
			t.Fatalf("an unlinked user: %d, want 404 not_linked", code)
		}
	})

	t.Run("the link", func(t *testing.T) {
		l, ok := chatLink(nativeChat(nil))
		if !ok || l.principal != "slack-app" || l.team != "T01ABC" || l.repository != "Smana/links" {
			t.Fatalf("native link = %+v %v", l, ok)
		}
		legacy := config.Config{Human: config.HumanConfig{SlackLink: &config.SlackLinkConfig{Principal: "app", TeamID: "T02XYZ", Repository: "Smana/a"}}}
		legacy.ApplyDefaults()
		if l, ok := chatLink(legacy); !ok || l.principal != "app" || l.team != "T02XYZ" || l.repository != "Smana/a" {
			t.Fatalf("legacy link = %+v %v", l, ok)
		}
		stopOnly := config.Config{Human: config.HumanConfig{SlackStop: &config.SlackDecideConfig{Principal: "app", TeamID: "T02XYZ"}}}
		stopOnly.ApplyDefaults()
		if l, ok := chatLink(stopOnly); ok {
			t.Fatalf("a synthesized provider granted a link: %+v", l)
		}
		off := nativeChat(nil)
		off.Human.Chat.Providers.Slack.Enabled = false
		if _, ok := chatLink(off); ok {
			t.Fatal("a disabled provider serves a link")
		}
	})

	t.Run("retired classifier emits deprecation warning and stays no-op", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			cfg     config.Config
			wantKey string
		}{
			{
				name:    "native human.chat.intents",
				cfg:     nativeChat(&config.ChatIntentsConfig{URL: "http://gw/v1", APIKeyFile: "/k", Mode: config.ChatIntentsOn}),
				wantKey: "human.chat.intents",
			},
			{
				name: "legacy human.slackIntents",
				cfg: func() config.Config {
					c := config.Config{Human: config.HumanConfig{SlackIntents: &config.SlackIntentsConfig{
						Principal: "app", TeamID: "T02XYZ", URL: "http://gw/v1", APIKeyFile: "/k",
					}}}
					c.ApplyDefaults()
					return c
				}(),
				wantKey: "human.slackIntents",
			},
			{
				name:    "absent intents emits no warning",
				cfg:     nativeChat(nil),
				wantKey: "",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var buf bytes.Buffer
				humans := &humanapi.Server{}
				wireChatIntents(tc.cfg, humans, slog.New(slog.NewJSONHandler(&buf, nil)))
				if humans.Intents != nil {
					t.Fatalf("humans.Intents = %+v, want nil", humans.Intents)
				}
				if tc.wantKey == "" {
					if buf.Len() != 0 {
						t.Fatalf("unexpected log warning: %s", buf.String())
					}
					return
				}
				if !strings.Contains(buf.String(), tc.wantKey) || !strings.Contains(buf.String(), "deprecated") {
					t.Fatalf("log = %q, want key %q and deprecated", buf.String(), tc.wantKey)
				}
			})
		}
	})
}
