// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

// memLinks is the store's link tables, kept to the store's rules (store/chatlinks_test.go proves
// those against PostgreSQL).
type memLinks struct {
	mu    sync.Mutex
	codes map[string]*memCode
	links map[string]store.ChatLink // provider/workspace/user
	subs  map[string]string         // provider/workspace/user -> sub
}

type memCode struct {
	store.ChatCode
	used bool
}

func newMemLinks() *memLinks {
	return &memLinks{codes: map[string]*memCode{}, links: map[string]store.ChatLink{}, subs: map[string]string{}}
}

func chatKey(provider, workspace, user string) string { return provider + "/" + workspace + "/" + user }

func (m *memLinks) MintChatCode(_ context.Context, h []byte, c store.ChatCode, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, old := range m.codes {
		if old.Provider == c.Provider && old.Workspace == c.Workspace && old.User == c.User {
			delete(m.codes, k)
		}
	}
	m.codes[hex.EncodeToString(h)] = &memCode{ChatCode: c}
	return nil
}

func (m *memLinks) ChatCode(_ context.Context, h []byte, now time.Time) (store.ChatCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.codes[hex.EncodeToString(h)]
	if !ok || c.used || !c.Expires.After(now) {
		return store.ChatCode{}, store.ErrCodeInvalid
	}
	return c.ChatCode, nil
}

func (m *memLinks) LinkChat(_ context.Context, h []byte, provider, workspace, sub string, now time.Time) (store.ChatCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.codes[hex.EncodeToString(h)]
	if !ok || c.used || !c.Expires.After(now) || c.Provider != provider || c.Workspace != workspace {
		return store.ChatCode{}, store.ErrCodeInvalid
	}
	key := chatKey(c.Provider, c.Workspace, c.User)
	if held, ok := m.subs[key]; ok && held != sub {
		return store.ChatCode{}, store.ErrAlreadyLinked
	}
	c.used = true
	m.links[key], m.subs[key] = store.ChatLink{Provider: c.Provider, Workspace: c.Workspace, User: c.User, Handle: c.Handle, Name: c.Name, LinkedAt: now}, sub
	return c.ChatCode, nil
}

func (m *memLinks) ChatLinksOf(_ context.Context, sub string) ([]store.ChatLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []store.ChatLink
	for k, s := range m.subs {
		if s == sub {
			out = append(out, m.links[k])
		}
	}
	return out, nil
}

func (m *memLinks) UnlinkChat(_ context.Context, provider, workspace, user, sub string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := chatKey(provider, workspace, user)
	if s, ok := m.subs[key]; !ok || (sub != "" && s != sub) {
		return false, nil
	}
	delete(m.subs, key)
	delete(m.links, key)
	return true, nil
}

func (m *memLinks) linkedTo(team, user string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.subs[chatKey("slack", team, user)]
}

const linkOrigin = "https://rooms.example.test"

var otherBot = authn.Principal{Kind: envelope.ActorSystem, ID: "system:other-bot", Sponsored: true, AccessToken: "t",
	Expiry: time.Now().Add(24 * time.Hour)}

// slackLinkOn turns the link on with links as the store, the Slack App as its principal.
func slackLinkOn(links *memLinks) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.PublicURL = linkOrigin
		s.SlackLink = &SlackLinker{Store: links, Principal: "system:slack-app", TeamID: "T01ABC", Repository: "Smana/ai-native-ref"}
	}
}

// mint asks slack_link_code as the Slack App and returns the code from its url; the user's handle
// is "h-<name>".
func mint(t *testing.T, e env, user, name string) string {
	t.Helper()
	got := call(t, e, bearer("slack-app"), "slack_link_code", map[string]any{"team": "T01ABC", "user": user, "handle": "h-" + name, "name": name})
	var out struct{ URL, ExpiresAt string }
	if got.isError || json.Unmarshal(got.structured, &out) != nil {
		t.Fatalf("mint: %+v", got)
	}
	code, ok := strings.CutPrefix(out.URL, linkOrigin+"/link/slack?code=")
	if !ok || !linkCodeRE.MatchString(code) {
		t.Fatalf("the url is not the page with a code: %q", out.URL)
	}
	return code
}

func linkReq(t *testing.T, e env, method, path string, h http.Header, form url.Values) (int, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(t.Context(), method, e.ts.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = h.Clone()
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	r, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

// Only the Slack App's principal sees and may call the two link tools; another sponsored
// principal and a human do not.
func TestSlackLinkToolsAreTheAppsOnly(t *testing.T) {
	links := newMemLinks()
	e := setup(t, mcpOn, withSponsored(sponsoredP, otherBot), slackLinkOn(links))
	if got := toolNames(t, e, bearer("slack-app")); !strings.HasSuffix(got, ",slack_link_code,slack_unlink") {
		t.Fatalf("the App's tools: %s", got)
	}
	if got := toolNames(t, e, bearer("other-bot")); strings.Contains(got, "slack_") {
		t.Fatalf("another sponsored principal sees the link tools: %s", got)
	}
	if got := toolNames(t, e, viaRoomctl("dev")); strings.Contains(got, "slack_") {
		t.Fatalf("a human sees the link tools: %s", got)
	}
	_, out := rpc(t, e, bearer("other-bot"), "tools/call", map[string]any{"name": "slack_link_code",
		"arguments": map[string]any{"team": "T01ABC", "user": "U02DEF"}})
	if rpcCode(out) == 0 {
		t.Fatalf("another principal minted a code: %v", out)
	}
	if got := call(t, e, bearer("slack-app"), "slack_link_code", map[string]any{"team": "T09OTHER", "user": "U02DEF"}); !got.isError ||
		!strings.HasPrefix(got.text, "wrong_team") {
		t.Fatalf("another workspace: %+v", got)
	}
}

// The whole flow: a code shows the Slack user and the account's GitHub login, a POST from this
// origin links them once, a replay is refused, and the account unlinks its own link only.
func TestSlackLinkConfirmAndUnlink(t *testing.T) {
	links := newMemLinks()
	e := setup(t, mcpOn, withSponsored(sponsoredP), slackLinkOn(links))
	code := mint(t, e, "U02DEF", "dana\u202e<b>")
	status, page := linkReq(t, e, http.MethodGet, "/link/slack?code="+code, header("dana"), nil)
	if status != http.StatusOK || !strings.Contains(page, "Link Slack user <strong>@h-dana&lt;b&gt; (U02DEF)</strong> in workspace T01ABC") ||
		!strings.Contains(page, "Display name, set by that user: dana&lt;b&gt;") ||
		!strings.Contains(page, "(GitHub: <strong>@dana</strong>)") || !strings.Contains(page, "Never confirm a link someone sent you") {
		t.Fatalf("the confirmation (name inert, no bidi control): %d\n%s", status, page)
	}
	if links.linkedTo("T01ABC", "U02DEF") != "" {
		t.Fatal("a GET linked")
	}
	form := url.Values{"code": {code}}
	for name, h := range map[string]http.Header{
		"no Origin":      header("dana"),
		"another Origin": header("dana", "Origin", "https://evil.example"),
		// A browser under Referrer-Policy: no-referrer sends this; it must stay refused.
		"a null Origin": header("dana", "Origin", "null"),
		// P18: maku's bearer (a local agent's) can forge any Origin, so it never links.
		"a maku token": header("dana", "Origin", linkOrigin, "X-Test-Client", "maku"),
	} {
		if status, _ := linkReq(t, e, http.MethodPost, "/link/slack", h, form); status != http.StatusForbidden {
			t.Fatalf("%s: %d", name, status)
		}
	}
	if links.linkedTo("T01ABC", "U02DEF") != "" {
		t.Fatal("a refused POST linked")
	}
	h := header("dana", "Origin", linkOrigin+":443") // a default port is the same origin
	status, page = linkReq(t, e, http.MethodPost, "/link/slack", h, form)
	if status != http.StatusOK || !strings.Contains(page, "Linked: Slack user @h-dana&lt;b&gt; (U02DEF) now files tasks sponsored by your GitHub account") ||
		links.linkedTo("T01ABC", "U02DEF") != "dana" {
		t.Fatalf("confirm: %d %q\n%s", status, links.linkedTo("T01ABC", "U02DEF"), page)
	}
	if _, page := linkReq(t, e, http.MethodPost, "/link/slack", h, form); !strings.Contains(page, "expired or was already used") {
		t.Fatalf("a replay: %s", page)
	}
	// A link is never moved to another account: unlink first.
	moved := mint(t, e, "U02DEF", "dana")
	if _, page := linkReq(t, e, http.MethodPost, "/link/slack", header("eve", "Origin", linkOrigin), url.Values{"code": {moved}}); !strings.Contains(page, "linked to another account") ||
		links.linkedTo("T01ABC", "U02DEF") != "dana" {
		t.Fatalf("a link moved: %s", page)
	}
	// Someone else cannot unlink it, nor a maku token; its own web session can.
	unlink := url.Values{"team": {"T01ABC"}, "user": {"U02DEF"}}
	if status, _ := linkReq(t, e, http.MethodPost, "/link/slack/unlink", header("dana", "Origin", linkOrigin, "X-Test-Client", "maku"), unlink); status != http.StatusForbidden {
		t.Fatalf("a maku unlink: %d", status)
	}
	if _, page := linkReq(t, e, http.MethodPost, "/link/slack/unlink", header("eve", "Origin", linkOrigin), unlink); !strings.Contains(page, "Nothing to unlink") ||
		links.linkedTo("T01ABC", "U02DEF") != "dana" {
		t.Fatalf("another account unlinked: %s", page)
	}
	if _, page := linkReq(t, e, http.MethodPost, "/link/slack/unlink", h, unlink); !strings.Contains(page, "Unlinked") ||
		links.linkedTo("T01ABC", "U02DEF") != "" {
		t.Fatalf("unlink: %s", page)
	}
}

// The page's refusals: an unknown or expired code, a code of another workspace, an account with
// no GitHub link, and the App's own unlink.
func TestSlackLinkRefusals(t *testing.T) {
	links := newMemLinks()
	w := world(nil, "nogh")
	e := setup(t, mcpOn, withSponsored(sponsoredP), slackLinkOn(links), w.option())
	if _, page := linkReq(t, e, http.MethodGet, "/link/slack?code=aaaaaaaaaaaaaaaaaaaaaaaaaa", header("dana"), nil); !strings.Contains(page, "expired or was already used") {
		t.Fatalf("an unknown code: %s", page)
	}
	if _, page := linkReq(t, e, http.MethodGet, "/link/slack?code=../x", header("dana"), nil); !strings.Contains(page, "expired or was already used") {
		t.Fatalf("a malformed code: %s", page)
	}
	code := mint(t, e, "U02DEF", "")
	if _, page := linkReq(t, e, http.MethodGet, "/link/slack?code="+code, header("nogh"), nil); !strings.Contains(page, "no GitHub link") ||
		strings.Contains(page, `name="code"`) {
		t.Fatalf("an account without GitHub: %s", page)
	}
	if _, page := linkReq(t, e, http.MethodPost, "/link/slack", header("nogh", "Origin", linkOrigin), url.Values{"code": {code}}); !strings.Contains(page, "no GitHub link") ||
		links.linkedTo("T01ABC", "U02DEF") != "" {
		t.Fatalf("an account without GitHub linked: %s", page)
	}
	e.srv.Now = func() time.Time { return time.Now().Add(SlackLinkTTL + time.Second) }
	if _, page := linkReq(t, e, http.MethodGet, "/link/slack?code="+code, header("dana"), nil); !strings.Contains(page, "expired") {
		t.Fatalf("an expired code: %s", page)
	}
	e.srv.Now = nil
	// A code the store holds for another workspace (minted before a teamID change).
	other := "bbbbbbbbbbbbbbbbbbbbbbbbbb"
	_ = links.MintChatCode(t.Context(), codeSHA256(other), store.ChatCode{Provider: "slack", Workspace: "T09OTHER", User: "U02DEF", Expires: time.Now().Add(time.Minute)}, time.Now())
	if _, page := linkReq(t, e, http.MethodGet, "/link/slack?code="+other, header("dana"), nil); !strings.Contains(page, "another Slack workspace") {
		t.Fatalf("another workspace's code: %s", page)
	}
	// The App unlinks at the Slack user's request, whoever's account it was.
	code = mint(t, e, "U02DEF", "")
	if status, _ := linkReq(t, e, http.MethodPost, "/link/slack", header("dana", "Origin", linkOrigin), url.Values{"code": {code}}); status != http.StatusOK {
		t.Fatal(status)
	}
	got := call(t, e, bearer("slack-app"), "slack_unlink", map[string]any{"team": "T01ABC", "user": "U02DEF"})
	if got.isError || !bytes.Contains(got.structured, []byte(`"unlinked":true`)) || links.linkedTo("T01ABC", "U02DEF") != "" {
		t.Fatalf("the App's unlink: %+v", got)
	}
}

// Off, the page is the SPA's 404 and the tools are not listed.
func TestSlackLinkOff(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	if status, _ := linkReq(t, e, http.MethodGet, "/link/slack", header("dana"), nil); status != http.StatusNotFound {
		t.Fatalf("off: %d", status)
	}
	if got := toolNames(t, e, bearer("slack-app")); regexp.MustCompile(`slack_`).MatchString(got) {
		t.Fatalf("off, tools: %s", got)
	}
}

// The link routes override the server-wide no-referrer: under it a browser's form POST carries
// `Origin: null` (Fetch spec) and the page's own Link button would be refused.
func TestLinkPageReferrerPolicy(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP), slackLinkOn(newMemLinks()))
	for _, path := range []string{"/link/slack", "/link/slack?code=x"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header = header("dana")
		r, err := e.ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		if got := r.Header.Get("Referrer-Policy"); got != "same-origin" {
			t.Fatalf("%s: Referrer-Policy %q", path, got)
		}
	}
}

// With the GitHub account link on, the no-GitHub refusal sends the human to /link/github, not to an
// IdP profile.
func TestSlackLinkSendsTheUnlinkedToTheGitHubLink(t *testing.T) {
	links := newMemLinks()
	w := world(nil, "nogh")
	e := setup(t, mcpOn, withSponsored(sponsoredP), slackLinkOn(links), w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.GitHubLink = &GitHubLinker{Store: newMemGitHub(), OAuth: newFakeGitHub(), WebOrigin: "https://github.example.test"}
	})
	code := mint(t, e, "U02DEF", "")
	if _, page := linkReq(t, e, http.MethodGet, "/link/slack?code="+code, header("nogh"), nil); !strings.Contains(page, `href="/link/github">Link GitHub</a>`) ||
		strings.Contains(page, "ZITADEL") {
		t.Fatalf("the notice: %s", page)
	}
}

// chatLinkOn is slackLinkOn with Teams enabled in workspace tenant-1.
func chatLinkOn(links *memLinks) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.PublicURL = linkOrigin
		s.SlackLink = &SlackLinker{Store: links, Principal: "system:slack-app", TeamID: "T01ABC",
			Workspaces: map[string]string{"teams": "tenant-1"}, Repository: "Smana/ai-native-ref"}
	}
}

func mintChat(t *testing.T, e env, tool, prefix string, args map[string]any) string {
	t.Helper()
	got := call(t, e, bearer("slack-app"), tool, args)
	var out struct{ URL string }
	if got.isError || json.Unmarshal(got.structured, &out) != nil {
		t.Fatalf("%s: %+v", tool, got)
	}
	code, ok := strings.CutPrefix(out.URL, linkOrigin+prefix+"?code=")
	if !ok || !linkCodeRE.MatchString(code) {
		t.Fatalf("%s: the url is not %s with a code: %q", tool, prefix, out.URL)
	}
	return code
}

// TestChatLinkRoutesAndTools: /link/chat/slack and the /link/slack alias, chat_link_code and
// slack_link_code all land in the same chat_links records; Teams links in its own workspace; an
// unknown or unconfigured provider is a 404 and a refused tool call.
func TestChatLinkRoutesAndTools(t *testing.T) {
	links := newMemLinks()
	e := setup(t, mcpOn, withSponsored(sponsoredP), chatLinkOn(links))
	h := header("dana", "Origin", linkOrigin)

	// chat_link_code for slack, confirmed on /link/chat/slack.
	code := mintChat(t, e, "chat_link_code", "/link/chat/slack", map[string]any{"provider": "slack", "workspace": "T01ABC", "user": "U02DEF"})
	if status, page := linkReq(t, e, http.MethodGet, "/link/chat/slack?code="+code, header("dana"), nil); status != http.StatusOK ||
		!strings.Contains(page, "Link Slack user") || !strings.Contains(page, `action="/link/chat/slack"`) {
		t.Fatalf("the canonical page: %d\n%s", status, page)
	}
	if status, _ := linkReq(t, e, http.MethodPost, "/link/chat/slack", h, url.Values{"code": {code}}); status != http.StatusOK ||
		links.linkedTo("T01ABC", "U02DEF") != "dana" {
		t.Fatalf("confirm on /link/chat/slack: %d %q", status, links.linkedTo("T01ABC", "U02DEF"))
	}

	// slack_link_code, confirmed on the /link/slack alias, is the same table.
	code = mint(t, e, "U03GHI", "eve")
	if status, _ := linkReq(t, e, http.MethodPost, "/link/slack", header("dana", "Origin", linkOrigin), url.Values{"code": {code}}); status != http.StatusOK ||
		links.linkedTo("T01ABC", "U03GHI") != "dana" {
		t.Fatalf("confirm on the alias: %d", status)
	}
	// A code for one provider is not confirmable on another's page.
	code = mintChat(t, e, "chat_link_code", "/link/chat/teams", map[string]any{"provider": "teams", "workspace": "tenant-1", "user": "oid-2"})
	if _, page := linkReq(t, e, http.MethodPost, "/link/slack", h, url.Values{"code": {code}}); !strings.Contains(page, "another Slack workspace") {
		t.Fatalf("a Teams code on the Slack page: %s", page)
	}
	if status, page := linkReq(t, e, http.MethodPost, "/link/chat/teams", h, url.Values{"code": {code}}); status != http.StatusOK ||
		!strings.Contains(page, "Linked: Microsoft Teams user") || links.subs[chatKey("teams", "tenant-1", "oid-2")] != "dana" {
		t.Fatalf("teams confirm: %d\n%s", status, page)
	}
	if got := call(t, e, bearer("slack-app"), "chat_unlink", map[string]any{"provider": "teams", "workspace": "tenant-1", "user": "oid-2"}); got.isError ||
		links.subs[chatKey("teams", "tenant-1", "oid-2")] != "" {
		t.Fatalf("chat_unlink: %+v", got)
	}
	if got := call(t, e, bearer("slack-app"), "slack_unlink", map[string]any{"team": "T01ABC", "user": "U03GHI"}); got.isError || links.linkedTo("T01ABC", "U03GHI") != "" {
		t.Fatalf("slack_unlink: %+v", got)
	}

	for name, path := range map[string]string{"matrix has no workspace": "/link/chat/matrix", "unknown provider": "/link/chat/discord"} {
		if status, _ := linkReq(t, e, http.MethodGet, path, header("dana"), nil); status != http.StatusNotFound {
			t.Fatalf("%s: %d", name, status)
		}
	}
	for name, args := range map[string]map[string]any{
		"unknown provider": {"provider": "discord", "workspace": "g", "user": "u"},
		"matrix disabled":  {"provider": "matrix", "workspace": "matrix.org", "user": "alice"},
		"wrong workspace":  {"provider": "teams", "workspace": "tenant-9", "user": "oid-2"},
		"traversal":        {"provider": "teams", "workspace": "tenant-1", "user": ".."},
	} {
		if got := call(t, e, bearer("slack-app"), "chat_link_code", args); !got.isError {
			t.Fatalf("%s minted a code: %+v", name, got)
		}
	}
}

// TestLinkPageMarkupAndDesignTokens checks the Ogenki Night & Day stylesheet, accessible chrome,
// folded existing links during confirmation, and zero-JS two-step Unlink without scripts or inline styles.
func TestLinkPageMarkupAndDesignTokens(t *testing.T) {
	links := newMemLinks()
	e := setup(t, mcpOn, withSponsored(sponsoredP), slackLinkOn(links))

	for _, cssPath := range []string{"/link/chat.css", "/link/slack.css"} {
		status, css := linkReq(t, e, http.MethodGet, cssPath, header("dana"), nil)
		if status != http.StatusOK {
			t.Fatalf("%s: %d", cssPath, status)
		}
		for _, want := range []string{
			"color-scheme:light dark",
			"--bg:#f5f6fc", "--card:#fdfdff", "--raised:#eceef8", "--border:#b9bfdc",
			"--ink:#12163a", "--muted:#545b85", "--primary:#1d63b0", "--primary-fg:#fdfdff",
			"--success:#11795a", "--warn-border:#965800", "--warn-fg:#6b3f00", "--danger:#c2306f", "--ring:#1d63b0",
			"@media (prefers-color-scheme:dark)",
			"--bg:#0d1330", "--card:#161c42", "--raised:#1f2754", "--border:#3a4478",
			"--ink:#eef0fa", "--muted:#a9b1d6", "--primary:#5aa9f0", "--primary-fg:#0d1330",
			"--success:#3ddc97", "--warn-border:#ffb547", "--warn-fg:#ffcf85", "--danger:#ff6fb5", "--ring:#5aa9f0",
			"-webkit-font-smoothing:antialiased",
			"text-wrap:balance",
			"text-wrap:pretty",
			":focus-visible{outline:2px solid var(--ring);outline-offset:2px}",
			"font-size:32px;line-height:40px",
			"font-size:22px;line-height:30px",
			"min-height:44px",
		} {
			if !strings.Contains(css, want) {
				t.Fatalf("%s missing %q", cssPath, want)
			}
		}
		for _, bad := range []string{"#1b1b1b", "#101418", "margin-left:.5rem", "border-left:"} {
			if strings.Contains(css, bad) {
				t.Fatalf("%s still contains %q", cssPath, bad)
			}
		}
	}

	// Confirm view: existing links fold into <details class="existing-links">; confirm card has Cancel.
	code := mint(t, e, "U02DEF", "dana")
	status, confirmPage := linkReq(t, e, http.MethodGet, "/link/slack?code="+code, header("dana"), nil)
	if status != http.StatusOK {
		t.Fatalf("confirm page: %d", status)
	}
	for _, want := range []string{
		`<meta name="theme-color" content="#f5f6fc" media="(prefers-color-scheme: light)">`,
		`<meta name="theme-color" content="#0d1330" media="(prefers-color-scheme: dark)">`,
		`<a class="skip-link" href="#main">Skip to main content</a>`,
		`<header class="page-header">`,
		`fill="#8B5CF6"`,
		`stroke="currentColor"`,
		`<span class="brand-wordmark">maku</span>`,
		`<a class="back-link" href="/">← Rooms</a>`,
		`<main id="main">`,
		`<section class="confirm card"`,
		`<button type="submit" class="btn btn-primary">Confirm link</button>`,
		`<a class="btn" href="/">Cancel</a>`,
		`<details class="existing-links"><summary>Your current Slack links</summary>`,
	} {
		if !strings.Contains(confirmPage, want) {
			t.Fatalf("confirm page missing %q:\n%s", want, confirmPage)
		}
	}
	if strings.Contains(confirmPage, "<script") || strings.Contains(confirmPage, " style=") {
		t.Fatalf("confirm page violates no-script/no-inline-style CSP:\n%s", confirmPage)
	}

	// After confirming, GET /link/slack shows existing links open with a two-step Unlink disclosure.
	if status, _ := linkReq(t, e, http.MethodPost, "/link/slack", header("dana", "Origin", linkOrigin), url.Values{"code": {code}}); status != http.StatusOK {
		t.Fatalf("confirm post: %d", status)
	}
	status, listPage := linkReq(t, e, http.MethodGet, "/link/slack", header("dana"), nil)
	if status != http.StatusOK {
		t.Fatalf("list page: %d", status)
	}
	for _, want := range []string{
		`<section class="links-section"`,
		`<details class="confirm-unlink"><summary class="btn btn-destructive">Unlink</summary>`,
		`<p>Remove this link immediately?</p>`,
		`action="/link/slack/unlink"`,
		`<input type="hidden" name="workspace" value="T01ABC">`,
		`<input type="hidden" name="user" value="U02DEF">`,
		`<button type="submit" class="btn btn-destructive">Confirm unlink</button>`,
	} {
		if !strings.Contains(listPage, want) {
			t.Fatalf("list page missing %q:\n%s", want, listPage)
		}
	}
	if strings.Contains(listPage, `<details class="existing-links">`) || strings.Contains(listPage, "<script") || strings.Contains(listPage, " style=") {
		t.Fatalf("list page unexpected fold or CSP violation:\n%s", listPage)
	}
}
