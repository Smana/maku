// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/sponsored"
	"github.com/Smana/maku/internal/store"
)

// The Slack self-serve link (docs/superpowers/specs/2026-10-28-slack-self-serve-link-design.md):
// the Slack App mints a one-time code for the Slack user who asked, and a signed-in human confirms
// it on /link/slack, which links that Slack user to their ZITADEL account. The factory resolves
// the account's GitHub login at each use; nothing here grants a thing by itself.

// SlackLinkTTL is how long a code may be confirmed.
const SlackLinkTTL = 10 * time.Minute

// SlackLinkStore is the part of the store the link reads and writes; *store.Store has it.
type SlackLinkStore interface {
	MintChatCode(ctx context.Context, codeSHA256 []byte, c store.ChatCode, now time.Time) error
	ChatCode(ctx context.Context, codeSHA256 []byte, now time.Time) (store.ChatCode, error)
	LinkChat(ctx context.Context, codeSHA256 []byte, provider, workspace, sub string, now time.Time) (store.ChatCode, error)
	ChatLinksOf(ctx context.Context, sub string) ([]store.ChatLink, error)
	UnlinkChat(ctx context.Context, provider, workspace, user, sub string) (bool, error)
}

// SlackLinker is human.slackLink: who may mint codes (the chat App's sponsored principal,
// system:<name>), for which workspace, and the repository whose installation names a login.
// TeamID is the Slack workspace; Workspaces names the workspace of each other provider that
// links (a provider absent from it has no link page), so provider "slack" is TeamID alone.
type SlackLinker struct {
	Store      SlackLinkStore
	Principal  string
	TeamID     string
	Workspaces map[string]string
	Repository string
	Rand       io.Reader // nil: crypto/rand
}

// workspace is the one workspace provider links serve, "" when the provider is not enabled.
func (l *SlackLinker) workspace(provider string) string {
	if provider == "slack" {
		return l.TeamID
	}
	return l.Workspaces[provider]
}

// providerLabel is how the page names a provider.
func providerLabel(provider string) string {
	switch provider {
	case "slack":
		return "Slack"
	case "teams":
		return "Microsoft Teams"
	case "matrix":
		return "Matrix"
	}
	return provider
}

// The link's outcomes, rooms_slack_links_total{outcome}: a closed list.
const (
	linkMinted       = "link_code"
	linkLinked       = "linked"
	linkUnlinked     = "unlinked"
	linkCodeInvalid  = "code_invalid"
	linkNoGitHub     = "not_linked_github"
	linkWrongTeam    = "wrong_team"
	linkTooMany      = "too_many_links"
	linkAlready      = "already_linked"
	linkNotWeb       = "not_web"
	linkTooManyCodes = "too_many_codes"
	linkBadOrigin    = "bad_origin"
	linkError        = "error"
)

var (
	slackTeamRE = regexp.MustCompile(`^T[A-Z0-9]{2,20}$`)
	slackUserRE = regexp.MustCompile(`^[UW][A-Z0-9]{2,20}$`)
	// linkCodeRE is a code as minted: 16 random bytes in lowercase base32, unpadded.
	linkCodeRE = regexp.MustCompile(`^[a-z2-7]{26}$`)
	linkCode   = base32.StdEncoding.WithPadding(base32.NoPadding)
)

const maxSlackName = 80

func codeSHA256(code string) []byte {
	sum := sha256.Sum256([]byte(code))
	return sum[:]
}

// slackName is a Slack display name as the page may show it: printable, one line, at most 80
// runes. It is display only: html/template escapes it, and nothing is decided on it.
func slackName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > maxSlackName {
		s = string(r[:maxSlackName])
	}
	return s
}

func (s *Server) linkCounted(ctx context.Context, outcome string) {
	if s.Metrics != nil && s.Metrics.SlackLinks != nil {
		s.Metrics.SlackLinks.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
	}
}

// mintsLinks is whether p is the Slack App's principal, the one that may mint and unlink.
func (s *Server) mintsLinks(p authn.Principal) bool {
	return s.SlackLink != nil && p.Sponsored && p.ID == s.SlackLink.Principal
}

// slackLinkTools are the chat App's link tools, listed to it alone: chat_link_code and chat_unlink
// for any provider, slack_link_code and slack_unlink as their Slack-only aliases.
func (s *Server) slackLinkTools() []mcpTool {
	chatProps := `"provider":{"type":"string","enum":["slack","teams","matrix"]},"workspace":{"type":"string","minLength":1,"maxLength":128},"user":{"type":"string","minLength":1,"maxLength":128}`
	return []mcpTool{
		{name: "chat_link_code", call: s.chatLinkCode,
			description: "Mint a one-time link for a chat user to link their chat user to their rooms account. Post the url to that user only.",
			schema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["provider","workspace","user"],"properties":{` + chatProps + `,` +
				`"handle":{"type":"string","maxLength":256},"name":{"type":"string","maxLength":256}}}`)},
		{name: "chat_unlink", call: s.chatUnlink,
			description: "Remove a chat user's link, at that chat user's own request.",
			schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"required":["provider","workspace","user"],"properties":{` + chatProps + `}}`)},
		{name: "slack_link_code", call: s.slackLinkCode,
			description: "Mint a one-time link for a Slack user to link their Slack user to their rooms account. Post the url to that user only.",
			schema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["team","user"],"properties":{` +
				`"team":{"type":"string","pattern":"^T[A-Z0-9]{2,20}$"},"user":{"type":"string","pattern":"^[UW][A-Z0-9]{2,20}$"},` +
				`"handle":{"type":"string","maxLength":256},"name":{"type":"string","maxLength":256}}}`)},
		{name: "slack_unlink", call: s.slackUnlink,
			description: "Remove a Slack user's link, at that Slack user's own request.",
			schema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["team","user"],"properties":{` +
				`"team":{"type":"string","pattern":"^T[A-Z0-9]{2,20}$"},"user":{"type":"string","pattern":"^[UW][A-Z0-9]{2,20}$"}}}`)},
	}
}

type chatUserArgs struct {
	Provider, Workspace, User string
	Handle, Name              string
}

// chatArgs reads chat_link_code's and chat_unlink's arguments: a valid identity of a provider
// this broker links, in its one workspace.
func (s *Server) chatArgs(args json.RawMessage) (chatUserArgs, error) {
	var a struct {
		Provider  string `json:"provider"`
		Workspace string `json:"workspace"`
		User      string `json:"user"`
		Handle    string `json:"handle"`
		Name      string `json:"name"`
	}
	if mcpwire.DecodeArgs(args, &a) != nil || !sponsored.ValidChatParts(a.Provider, a.Workspace, a.User) {
		return chatUserArgs{}, toolError("invalid_arguments: provider is slack, teams or matrix; workspace and user are that provider's ids")
	}
	out := chatUserArgs{Provider: a.Provider, Workspace: a.Workspace, User: a.User, Handle: a.Handle, Name: a.Name}
	if want := s.SlackLink.workspace(a.Provider); want == "" || a.Workspace != want {
		return out, toolError(linkWrongTeam + ": this workspace is not the one the factory serves")
	}
	return out, nil
}

// slackUserArgs is chatArgs for the Slack aliases: team and user, provider slack.
func (s *Server) slackUserArgs(args json.RawMessage) (chatUserArgs, error) {
	var a struct {
		Team   string `json:"team"`
		User   string `json:"user"`
		Handle string `json:"handle"`
		Name   string `json:"name"`
	}
	if mcpwire.DecodeArgs(args, &a) != nil || !sponsored.ValidChatParts("slack", a.Team, a.User) {
		return chatUserArgs{}, toolError("invalid_arguments: team is T…, user is U… or W…")
	}
	out := chatUserArgs{Provider: "slack", Workspace: a.Team, User: a.User, Handle: a.Handle, Name: a.Name}
	if a.Team != s.SlackLink.TeamID {
		return out, toolError(linkWrongTeam + ": this workspace is not the one the factory serves")
	}
	return out, nil
}

// slackLinkCode is slack_link_code: chat_link_code for provider slack.
func (s *Server) slackLinkCode(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	return s.mintCode(ctx, p, "slack_link_code", args, s.slackUserArgs)
}

// chatLinkCode is chat_link_code: a fresh code for the chat user, replacing their earlier one.
func (s *Server) chatLinkCode(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	return s.mintCode(ctx, p, "chat_link_code", args, s.chatArgs)
}

func (s *Server) mintCode(ctx context.Context, p authn.Principal, tool string, args json.RawMessage, parse func(json.RawMessage) (chatUserArgs, error)) (any, error) {
	if !s.mintsLinks(p) {
		return nil, toolError("unknown tool: " + tool)
	}
	a, err := parse(args)
	if err != nil {
		s.linkCounted(ctx, linkWrongTeam)
		return nil, err
	}
	raw := make([]byte, 16)
	rd := s.SlackLink.Rand
	if rd == nil {
		rd = rand.Reader
	}
	if _, err := io.ReadFull(rd, raw); err != nil {
		return nil, err
	}
	code := strings.ToLower(linkCode.EncodeToString(raw))
	now := s.now()
	exp := now.Add(SlackLinkTTL)
	err = s.SlackLink.Store.MintChatCode(ctx, codeSHA256(code), store.ChatCode{Provider: a.Provider, Workspace: a.Workspace, User: a.User, Handle: slackName(a.Handle), Name: slackName(a.Name), Expires: exp}, now)
	if errors.Is(err, store.ErrTooManyCodes) {
		s.linkCounted(ctx, linkTooManyCodes)
		return nil, toolError(linkTooManyCodes + ": too many links are waiting; try again in a few minutes")
	}
	if err != nil {
		s.linkCounted(ctx, linkError)
		return nil, err
	}
	s.linkCounted(ctx, linkMinted)
	path := "/link/chat/" + a.Provider
	if tool == "slack_link_code" {
		path = "/link/slack" // the alias the Slack App has always posted
	}
	return map[string]any{"url": strings.TrimSuffix(s.PublicURL, "/") + path + "?code=" + code,
		"expiresAt": exp.UTC().Format(time.RFC3339)}, nil
}

// slackUnlink is slack_unlink: chat_unlink for provider slack.
func (s *Server) slackUnlink(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	return s.unlinkChat(ctx, p, "slack_unlink", args, s.slackUserArgs)
}

// chatUnlink is chat_unlink: the chat user's link goes, whoever's account it was to.
func (s *Server) chatUnlink(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	return s.unlinkChat(ctx, p, "chat_unlink", args, s.chatArgs)
}

func (s *Server) unlinkChat(ctx context.Context, p authn.Principal, tool string, args json.RawMessage, parse func(json.RawMessage) (chatUserArgs, error)) (any, error) {
	if !s.mintsLinks(p) {
		return nil, toolError("unknown tool: " + tool)
	}
	a, err := parse(args)
	if err != nil {
		return nil, err
	}
	gone, err := s.SlackLink.Store.UnlinkChat(ctx, a.Provider, a.Workspace, a.User, "")
	if err != nil {
		s.linkCounted(ctx, linkError)
		return nil, err
	}
	if gone {
		s.linkCounted(ctx, linkUnlinked)
	}
	return map[string]any{"unlinked": gone}, nil
}

// linkPage is what /link/chat/{provider} (and its /link/slack alias) renders.
type linkPage struct {
	Notice, Refusal string
	Confirm         *linkConfirm
	Links           []store.ChatLink
	Login           string
	Provider, Label string // the provider and how the page names it
	Base            string // the page's own path, where its forms post
}

type linkConfirm struct {
	Code, Workspace, User, Handle, Name string
}

// The link page: no script, the room UI's CSP, and forms that post to this origin only.
var linkTemplate = template.Must(template.New("link").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Link {{.Label}}</title><link rel="stylesheet" href="/link/chat.css"></head>
<body><main>
<h1>Link {{.Label}} to your account</h1>
{{if .Notice}}<p class="notice" role="status">{{.Notice}}</p>{{end}}
{{if .Refusal}}<p class="refusal" role="alert">{{.Refusal}}</p>{{end}}
{{with .Confirm}}
<section class="confirm">
<p>Link {{$.Label}} user <strong>{{if .Handle}}@{{.Handle}} {{end}}({{.User}})</strong> in workspace {{.Workspace}} to your account (GitHub: <strong>@{{$.Login}}</strong>)?</p>
{{if .Name}}<p>Display name, set by that user: {{.Name}}</p>{{end}}
<p class="warn">Never confirm a link someone sent you. Confirm only if you posted <code>@factory link</code> yourself and this {{$.Label}} user is you:
once linked, its check marks in {{$.Label}} file factory tasks sponsored by @{{$.Login}}. Linking grants nothing else: you must still maintain the repository.</p>
<form method="post" action="{{$.Base}}"><input type="hidden" name="code" value="{{.Code}}"><button type="submit">Link</button></form>
</section>
{{end}}
<h2>Your {{.Label}} links</h2>
{{if .Links}}<ul>{{range .Links}}
<li>{{if .Handle}}@{{.Handle}} {{end}}({{.User}}){{if .Name}}, display name {{.Name}}{{end}}, workspace {{.Workspace}}, since {{.LinkedAt.Format "2006-01-02"}}
<form method="post" action="{{$.Base}}/unlink"><input type="hidden" name="workspace" value="{{.Workspace}}"><input type="hidden" name="user" value="{{.User}}"><button type="submit">Unlink</button></form></li>
{{end}}</ul>{{else}}<p>None. Mention <code>@factory link</code> in {{.Label}} to make one.</p>{{end}}
</main></body></html>
`))

const linkCSS = `body{font:16px/1.5 system-ui,sans-serif;margin:0;padding:16px;background:#fff;color:#1b1b1b}
main{max-width:40rem;margin:0 auto}.notice{color:#0b5d1e}.refusal{color:#a4000f}.warn{color:#6b4e00}
form{display:inline;margin-left:.5rem}button{font:inherit;padding:.3rem .9rem;cursor:pointer}
@media (prefers-color-scheme:dark){body{background:#101418;color:#e6e6e6}.notice{color:#7ad48f}.refusal{color:#ff8a8a}.warn{color:#e0c060}}
`

// slackLinkRoutes adds /link/chat/{provider}'s routes and the /link/slack alias of
// /link/chat/slack.
func (s *Server) slackLinkRoutes(mux *http.ServeMux) {
	for _, base := range []string{"/link/chat/{provider}", "/link/slack"} {
		mux.Handle("GET "+base, withCSP(sameOriginReferrer(http.HandlerFunc(s.linkGet))))
		mux.Handle("POST "+base, withCSP(sameOriginReferrer(http.HandlerFunc(s.linkConfirm))))
		mux.Handle("POST "+base+"/unlink", withCSP(sameOriginReferrer(http.HandlerFunc(s.linkUnlink))))
	}
	css := withCSP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = io.WriteString(w, linkCSS)
	}))
	mux.Handle("GET /link/chat.css", css)
	mux.Handle("GET /link/slack.css", css) // the page's earlier stylesheet path
}

// linkProvider is the provider a link route serves: "slack" on the /link/slack alias, else the
// path's, which must be one this broker links. A refusal is written when it is not.
func (s *Server) linkProvider(w http.ResponseWriter, r *http.Request) (provider, base string, ok bool) {
	provider = r.PathValue("provider")
	if provider == "" {
		return "slack", "/link/slack", true
	}
	if s.SlackLink.workspace(provider) == "" || !sponsored.IsChatProvider(provider) {
		http.NotFound(w, r)
		return "", "", false
	}
	return provider, "/link/chat/" + provider, true
}

// page is a linkPage for provider with its labels set.
func newLinkPage(provider, base string, p linkPage) linkPage {
	p.Provider, p.Label, p.Base = provider, providerLabel(provider), base
	return p
}

// linkHuman is the signed-in human behind a link page, or the refusal written. Only a web UI
// session links or unlinks (ruling P18): a maku or MCP bearer can set any Origin, so a local
// agent on the developer's token must never confirm a link in their name.
func (s *Server) linkHuman(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
	return s.webHuman(w, r, func(ctx context.Context) { s.linkCounted(ctx, linkNotWeb) })
}

// webHuman is the signed-in human behind a request only a web UI session may make, or the refusal
// written; notWeb counts a principal that is not one.
func (s *Server) webHuman(w http.ResponseWriter, r *http.Request, notWeb func(context.Context)) (authn.Principal, bool) {
	p, ok := s.principal(w, r)
	if !ok {
		return p, false
	}
	if p.Kind != envelope.ActorHuman || p.Sub == "" || s.WebClient == nil || p.ClientID == "" || p.ClientID != s.WebClient() {
		notWeb(r.Context())
		http.Error(w, "the rooms web UI's session is required", http.StatusForbidden)
		return p, false
	}
	return p, true
}

// sameOriginReferrer overrides the server-wide `Referrer-Policy: no-referrer` on the link routes.
// By the Fetch spec a browser serialises a request's Origin as "null" when its referrer policy is
// no-referrer, so the page's form POST would carry `Origin: null` and sameOrigin would refuse it.
// With same-origin the browser sends the real Origin, and the code (in the page's URL) is never
// sent as a Referer to another site. sameOrigin stays strict: "null" is still refused.
func sameOriginReferrer(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "same-origin")
		h.ServeHTTP(w, r)
	})
}

// origin is u's scheme://host[:port], the default port dropped, as a browser sends Origin.
func origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host += ":" + port
	}
	return strings.ToLower(u.Scheme) + "://" + host
}

// sameOrigin is a state-changing POST's CSRF check, on top of oauth2-proxy's SameSite=Strict
// cookie: the Origin must be present and the broker's own (a browser sends it on every POST).
func (s *Server) sameOrigin(w http.ResponseWriter, r *http.Request) bool {
	if want, o := origin(s.PublicURL), r.Header.Get("Origin"); want != "" && o != "" && origin(o) == want {
		return true
	}
	s.linkCounted(r.Context(), linkBadOrigin)
	http.Error(w, "forbidden: cross-origin", http.StatusForbidden)
	return false
}

func (s *Server) renderLink(w http.ResponseWriter, r *http.Request, p authn.Principal, provider, base string, page linkPage) {
	page = newLinkPage(provider, base, page)
	links, err := s.SlackLink.Store.ChatLinksOf(r.Context(), p.Sub)
	if err != nil {
		s.log().Warn("slack links unreadable", "err", err)
		http.Error(w, "unavailable: try again", http.StatusServiceUnavailable)
		return
	}
	for _, l := range links {
		if l.Provider == provider {
			page.Links = append(page.Links, l)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // a code rides the URL and the form
	if err := linkTemplate.Execute(w, page); err != nil {
		s.log().Warn("link page", "err", err)
	}
}

// githubLogin is the account's current GitHub login, "" when it has none; ok is false when the
// refusal was written.
func (s *Server) githubLogin(w http.ResponseWriter, r *http.Request, p authn.Principal) (string, bool) {
	if s.Identity == nil {
		return "", true
	}
	ctx, cancel := context.WithTimeout(r.Context(), accessWait)
	defer cancel()
	login, err := s.Identity.Login(ctx, p.Sub, s.SlackLink.Repository)
	if err != nil {
		s.log().Warn("github link unverified", "err", err)
		s.linkCounted(r.Context(), linkError)
		http.Error(w, reasonAccessUnverified, http.StatusServiceUnavailable)
		return "", false
	}
	return login, true
}

// linkCode checks a code for p: live, of the App's workspace, and p's account linked to GitHub.
// It answers the page's refusal, or "" with the code and login.
func (s *Server) linkCode(w http.ResponseWriter, r *http.Request, p authn.Principal, provider, code string) (store.ChatCode, string, string, bool) {
	ctx := r.Context()
	if !linkCodeRE.MatchString(code) {
		s.linkCounted(ctx, linkCodeInvalid)
		return store.ChatCode{}, "", refusalCodeInvalid, true
	}
	c, err := s.SlackLink.Store.ChatCode(ctx, codeSHA256(code), s.now())
	switch {
	case errors.Is(err, store.ErrCodeInvalid):
		s.linkCounted(ctx, linkCodeInvalid)
		return c, "", refusalCodeInvalid, true
	case err != nil:
		s.log().Warn("slack link code unreadable", "err", err)
		s.linkCounted(ctx, linkError)
		http.Error(w, "unavailable: try again", http.StatusServiceUnavailable)
		return c, "", "", false
	case c.Provider != provider || c.Workspace != s.SlackLink.workspace(provider):
		s.linkCounted(ctx, linkWrongTeam)
		return c, "", "This link is for another " + providerLabel(provider) + " workspace than the one the factory serves.", true
	}
	login, ok := s.githubLogin(w, r, p)
	if !ok {
		return c, "", "", false
	}
	if login == "" {
		s.linkCounted(ctx, linkNoGitHub)
		if s.GitHubLink != nil {
			return c, "", refusalNoGitHubLink, true
		}
		return c, "", "Your account has no GitHub link: link GitHub in your ZITADEL profile, then open this link again.", true
	}
	return c, login, "", true
}

// refusalNoGitHubLink sends a human with no GitHub account link to /link/github (v4 D8).
const refusalNoGitHubLink = "Your account has no GitHub link: link your GitHub account on /link/github, then open this link again."

const refusalCodeInvalid = "This link expired or was already used: mention @factory link in chat for a new one."

// linkGet is GET /link/slack: with a code, the confirmation; always, the account's links.
func (s *Server) linkGet(w http.ResponseWriter, r *http.Request) {
	provider, base, ok := s.linkProvider(w, r)
	if !ok {
		return
	}
	p, ok := s.linkHuman(w, r)
	if !ok {
		return
	}
	page := linkPage{}
	if code := r.URL.Query().Get("code"); code != "" {
		c, login, refusal, ok := s.linkCode(w, r, p, provider, code)
		if !ok {
			return
		}
		page.Refusal, page.Login = refusal, login
		if refusal == "" {
			page.Confirm = &linkConfirm{Code: code, Workspace: c.Workspace, User: c.User, Handle: c.Handle, Name: c.Name}
		}
	}
	s.renderLink(w, r, p, provider, base, page)
}

// postForm parses a small urlencoded form.
func postForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") || r.ParseForm() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

// linkConfirm is POST /link/slack: the code is used once and its Slack user linked to p.
func (s *Server) linkConfirm(w http.ResponseWriter, r *http.Request) {
	provider, base, ok := s.linkProvider(w, r)
	if !ok || !s.sameOrigin(w, r) {
		return
	}
	p, ok := s.linkHuman(w, r)
	if !ok || !postForm(w, r) {
		return
	}
	ctx := r.Context()
	code := r.PostForm.Get("code")
	_, login, refusal, ok := s.linkCode(w, r, p, provider, code)
	if !ok {
		return
	}
	if refusal != "" {
		s.renderLink(w, r, p, provider, base, linkPage{Refusal: refusal})
		return
	}
	c, err := s.SlackLink.Store.LinkChat(ctx, codeSHA256(code), provider, s.SlackLink.workspace(provider), p.Sub, s.now())
	switch {
	case errors.Is(err, store.ErrCodeInvalid): // used by a racing confirm
		s.linkCounted(ctx, linkCodeInvalid)
		s.renderLink(w, r, p, provider, base, linkPage{Refusal: refusalCodeInvalid})
		return
	case errors.Is(err, store.ErrAlreadyLinked):
		s.linkCounted(ctx, linkAlready)
		s.renderLink(w, r, p, provider, base, linkPage{Refusal: "This " + providerLabel(provider) + " user is linked to another account: it must mention @factory unlink first, then ask for a new link."})
		return
	case errors.Is(err, store.ErrTooManyLinks):
		s.linkCounted(ctx, linkTooMany)
		s.renderLink(w, r, p, provider, base, linkPage{Refusal: "Your account holds the most " + providerLabel(provider) + " users it may: unlink one below, then open the link again."})
		return
	case err != nil:
		s.log().Warn("slack link failed", "err", err)
		s.linkCounted(ctx, linkError)
		http.Error(w, "unavailable: try again", http.StatusServiceUnavailable)
		return
	}
	s.linkCounted(ctx, linkLinked)
	who := c.User
	if c.Handle != "" {
		who = "@" + c.Handle + " (" + c.User + ")"
	}
	s.renderLink(w, r, p, provider, base, linkPage{Notice: "Linked: " + providerLabel(provider) + " user " + who + " now files tasks sponsored by @" + login +
		", on the repositories @" + login + " maintains."})
}

// linkUnlink is POST /link/slack/unlink: one of p's own links goes.
func (s *Server) linkUnlink(w http.ResponseWriter, r *http.Request) {
	provider, base, ok := s.linkProvider(w, r)
	if !ok || !s.sameOrigin(w, r) {
		return
	}
	p, ok := s.linkHuman(w, r)
	if !ok || !postForm(w, r) {
		return
	}
	workspace, user := r.PostForm.Get("workspace"), r.PostForm.Get("user")
	if workspace == "" { // the Slack page's earlier form field
		workspace = r.PostForm.Get("team")
	}
	if !sponsored.ValidChatParts(provider, workspace, user) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	gone, err := s.SlackLink.Store.UnlinkChat(r.Context(), provider, workspace, user, p.Sub)
	if err != nil {
		s.log().Warn("slack unlink failed", "err", err)
		s.linkCounted(r.Context(), linkError)
		http.Error(w, "unavailable: try again", http.StatusServiceUnavailable)
		return
	}
	page := linkPage{Notice: "Nothing to unlink: that " + providerLabel(provider) + " user is not linked to your account."}
	if gone {
		s.linkCounted(r.Context(), linkUnlinked)
		page.Notice = "Unlinked: " + providerLabel(provider) + " user " + user + " no longer files as you."
	}
	s.renderLink(w, r, p, provider, base, page)
}
