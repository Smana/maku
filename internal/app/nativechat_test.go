// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"errors"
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

// Final review I1: a native human.chat install serves the self-serve link from its provider (with
// linkRepository), so a linked user's onBehalfOf resolves on /v1/tasks and the act routes instead of
// answering not_linked, and intent_classify from human.chat.intents with its caps and mode. A
// legacy file keeps its blocks' wiring, and a provider the legacy shim synthesized grants no link
// the file did not have.
func TestBroker_NativeHumanChatServesLinksAndClassifier(t *testing.T) {
	t.Run("what a native file serves", func(t *testing.T) {
		cfg := nativeChat(&config.ChatIntentsConfig{URL: "http://gw/v1", APIKeyFile: "/k", PerUserPerHour: 7})
		st := &memChatLinks{links: map[string]string{"slack/T01ABC/U02": "sub-dana"}}
		app := authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true, AccessToken: "t", Expiry: time.Now().Add(time.Hour)}
		factory := authn.Principal{Kind: envelope.ActorSystem, ID: "system:factory"}
		humans := &humanapi.Server{MCP: true, Sponsored: bearerAs{"app": app}, PublicURL: "https://rooms.test"}
		api := &bridgeapi.Server{Systems: systems{"factory": factory}}
		wireChatLink(cfg, humans, api, st)
		wireChatIntents(cfg, humans, st, nil)

		// The App lists and calls the link tools, and intent_classify with the native caps.
		h := humans.Routes()
		code, body := serve(t, h, http.MethodPost, "/mcp", "app", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		if code != http.StatusOK || !strings.Contains(body, `"slack_link_code"`) || !strings.Contains(body, `"intent_classify"`) {
			t.Fatalf("tools/list: %d %s", code, body)
		}
		code, body = serve(t, h, http.MethodPost, "/mcp", "app",
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"slack_link_code","arguments":{"team":"T01ABC","user":"U07"}}}`)
		if code != http.StatusOK || !strings.Contains(body, "https://rooms.test/link/slack?code=") || len(st.minted) != 1 {
			t.Fatalf("slack_link_code: %d %s %+v", code, body, st.minted)
		}
		// The link page reads the account's login on linkRepository.
		if humans.SlackLink.Repository != "Smana/links" || humans.Intents.PerUserPerHour != 7 {
			t.Fatalf("link %+v, classifier %+v", humans.SlackLink, humans.Intents)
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

	t.Run("the classifier", func(t *testing.T) {
		in := &config.ChatIntentsConfig{URL: "http://gw/v1", APIKeyFile: "/k", InternalURL: "http://internal-gw/v1",
			InternalAPIKeyFile: "/ik", Mode: config.ChatIntentsShadow, MinConfidence: 0.8, ConfirmTTL: config.Duration{Duration: 5 * time.Minute},
			MaxInputChars: 1000, DailyCalls: 100, PerUserPerHour: 7, RetentionDays: 9}
		ci, ok := chatIntents(nativeChat(in))
		if !ok {
			t.Fatal("native human.chat.intents reads as off")
		}
		c := ci.classifier(nil, nil)
		if c.Principal != "system:slack-app" || c.TeamID != "T01ABC" || c.Alias != config.ClassifyModel || c.Mode != config.ChatIntentsShadow ||
			c.MinConfidence != 0.8 || c.ConfirmTTL != 5*time.Minute || c.MaxInputChars != 1000 || c.DailyCalls != 100 ||
			c.PerUserPerHour != 7 || c.RetentionDays != 9 || c.Internal == nil {
			t.Fatalf("%+v", c)
		}
		in.Mode = config.ChatIntentsOff
		if _, ok := chatIntents(nativeChat(in)); ok {
			t.Fatal("mode off still lists intent_classify")
		}
		if _, ok := chatIntents(nativeChat(nil)); ok {
			t.Fatal("no human.chat.intents lists intent_classify")
		}
		legacy := config.Config{Human: config.HumanConfig{SlackIntents: &config.SlackIntentsConfig{Principal: "app", TeamID: "T02XYZ",
			URL: "http://gw/v1", APIKeyFile: "/k", PerUserPerHour: 3}}}
		legacy.ApplyDefaults()
		ci, ok = chatIntents(legacy)
		if c := ci.classifier(nil, nil); !ok || c.Principal != "system:app" || c.PerUserPerHour != 3 || c.Mode != config.ChatIntentsOn || c.Internal != nil {
			t.Fatalf("legacy = %+v %v", c, ok)
		}
	})
}
