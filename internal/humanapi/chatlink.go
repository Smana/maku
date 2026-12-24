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
	"slices"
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
	pageFrame
	Notice, Refusal string
	Next            nextStep // what to do about the refusal
	Confirm         *linkConfirm
	Links           []store.ChatLink
	Login           string
	Provider, Label string // the provider and how the page names it
	Base            string // the page's own path, where its forms post
	done            string // the address's ?done=, worded by chatNotice
}

// chatNotice is what done says about an account's links to a provider named label. A link is the
// newest one stored; with none, "linked" says nothing.
func chatNotice(done, label string, links []store.ChatLink) string {
	switch {
	case done == doneLinked && len(links) > 0:
		l := slices.MaxFunc(links, func(a, b store.ChatLink) int { return a.LinkedAt.Compare(b.LinkedAt) })
		who := l.User
		if l.Handle != "" {
			who = "@" + l.Handle + " (" + l.User + ")"
		}
		return "Linked: " + label + " user " + who + " now files tasks sponsored by your GitHub account, on the repositories it maintains."
	case done == doneUnlinked:
		return "Unlinked: that " + label + " user no longer files as you."
	case done == doneNothing:
		return "Nothing to unlink: that " + label + " user is not linked to your account."
	default:
		return ""
	}
}

type linkConfirm struct {
	Code, Workspace, User, Handle, Name string
}

// linkHeaderHTML is the skip link and Maku brand header shared by /link/chat/{provider},
// /link/slack and /link/github. The inline SVG reproduces web/src/assets/svg/maku-mark-*.svg
// with currentColor so it follows Day and Night without script.
const linkHeaderHTML = `<a class="skip-link" href="#main">Skip to main content</a>
<header class="page-header"><div class="header-inner">
<a class="brand" href="/"><svg class="brand-mark" viewBox="0 0 64 64" width="32" height="32" aria-hidden="true" focusable="false"><circle cx="32" cy="32" r="27" fill="none" stroke="currentColor" stroke-width="4" stroke-linecap="round" stroke-dasharray="130 40" transform="rotate(-3 32 32)"/><circle cx="51" cy="13" r="4" fill="#8B5CF6"/><path d="M32 15 L36 32 L32 49 L28 32 Z" fill="#8B5CF6"/><path d="M32 15 L17 23 L17 41 L32 49 L27.5 32 Z" fill="currentColor"/><path d="M32 15 L47 23 L47 41 L32 49 L36.5 32 Z" fill="currentColor"/></svg><span class="brand-wordmark">maku</span></a>
<a class="back-link" href="/">← Rooms</a>
</div></header>
`

// The link page: no script, the room UI's CSP, and forms that post to this origin only.
var linkTemplate = template.Must(template.New("link").Parse(pageOpenHTML + `<title>Link {{.Label}} · Maku</title><link rel="stylesheet" href="/link/chat.css"></head>
<body>` + linkHeaderHTML + `<main id="main">
<h1>Link {{.Label}} to your account</h1>
{{if .Notice}}<p class="notice" role="status">{{.Notice}}</p>{{end}}
{{if .Refusal}}` + refusalHTML + `{{end}}
{{with .Confirm}}
<section class="confirm card" aria-labelledby="confirm-heading">
<h2 id="confirm-heading">Confirm this link</h2>
<p>Link {{$.Label}} user <strong>{{if .Handle}}@{{.Handle}} {{end}}({{.User}})</strong> in workspace {{.Workspace}} to your account (GitHub: <strong>@{{$.Login}}</strong>)?</p>
{{if .Name}}<p class="display-name">Display name, set by that user: {{.Name}}</p>{{end}}
<p class="warn">Never confirm a link someone sent you. Confirm only if you posted <code>@factory link</code> yourself and this {{$.Label}} user is you:
once linked, its check marks in {{$.Label}} file factory tasks sponsored by @{{$.Login}}. Linking grants nothing else: you must still maintain the repository.</p>
<div class="actions">
<form method="post" action="{{$.Base}}"><input type="hidden" name="code" value="{{.Code}}"><button type="submit" class="btn btn-primary">Confirm link</button></form>
<a class="btn" href="/">Cancel</a>
</div>
</section>
{{end}}
{{if .Confirm}}<details class="existing-links"><summary>Your current {{.Label}} links</summary><div class="existing-links-body">{{else}}<section class="links-section" aria-labelledby="links-heading"><h2 id="links-heading">Your {{.Label}} links</h2>{{end}}
{{if .Links}}<ul class="link-list">{{range .Links}}
<li class="card link-item">
<p class="link-identity"><strong>{{if .Handle}}@{{.Handle}} {{end}}({{.User}})</strong></p>
<p class="link-details">{{if .Name}}Display name: {{.Name}} · {{end}}Workspace <code>{{.Workspace}}</code> · since <time datetime="{{.LinkedAt.UTC.Format "2006-01-02T15:04:05Z07:00"}}">{{$.Date .LinkedAt}}</time></p>
<div class="actions">
<details class="confirm-unlink"><summary class="btn btn-destructive">Unlink</summary><div class="confirm-unlink-box"><p>Remove this link immediately?</p><form method="post" action="{{$.Base}}/unlink"><input type="hidden" name="workspace" value="{{.Workspace}}"><input type="hidden" name="user" value="{{.User}}"><button type="submit" class="btn btn-destructive">Confirm unlink</button></form></div></details>
</div>
</li>
{{end}}</ul>{{else}}<div class="card empty-state"><p>None. Mention <code>@factory link</code> in {{.Label}} to make one.</p></div>{{end}}
{{if .Confirm}}</div></details>{{else}}</section>{{end}}
</main></body></html>
`))

// linkDarkCSS is Night, for a reader whose system or whose choice in the app is dark.
const linkDarkCSS = `--bg:#0d1330;
--card:#161c42;
--raised:#1f2754;
--border:#3a4478;
--ink:#eef0fa;
--muted:#a9b1d6;
--primary:#5aa9f0;
--primary-fg:#0d1330;
--success:#3ddc97;
--warn-border:#ffb547;
--warn-fg:#ffcf85;
--danger:#ff6fb5;
--ring:#5aa9f0;`

const linkCSS = `@font-face{font-family:"Space Grotesk";src:url("/assets/fonts/SpaceGrotesk-Variable.woff2") format("woff2");font-weight:300 700;font-style:normal;font-display:swap}
@font-face{font-family:"Inter";src:url("/assets/fonts/Inter-Variable.woff2") format("woff2");font-weight:100 900;font-style:normal;font-display:swap}
@font-face{font-family:"JetBrains Mono";src:url("/assets/fonts/JetBrainsMono-Variable.woff2") format("woff2");font-weight:100 800;font-style:normal;font-display:swap}
:root{
  color-scheme:light dark;
  --font-display:"Space Grotesk",Arial,sans-serif;
  --font-sans:Inter,Arial,sans-serif;
  --font-mono:"JetBrains Mono","Courier New",monospace;
  --bg:#f5f6fc;
  --card:#fdfdff;
  --raised:#eceef8;
  --border:#b9bfdc;
  --ink:#12163a;
  --muted:#545b85;
  --primary:#1d63b0;
  --primary-fg:#fdfdff;
  --success:#11795a;
  --warn-border:#965800;
  --warn-fg:#6b3f00;
  --danger:#c2306f;
  --ring:#1d63b0;
}
/* The theme chosen in the app wins over the system's: data-theme on <html>. */
:root[data-theme=light]{color-scheme:light}
@media (prefers-color-scheme:dark){:root:not([data-theme=light]){` + linkDarkCSS + `}}
:root[data-theme=dark]{color-scheme:dark;` + linkDarkCSS + `}
*,*::before,*::after{box-sizing:border-box}
html{-webkit-font-smoothing:antialiased;-moz-osx-font-smoothing:grayscale;accent-color:var(--primary)}
::selection{background:color-mix(in srgb,var(--primary) 25%,transparent)}
body{margin:0;background:var(--bg);color:var(--ink);font:400 16px/26px var(--font-sans)}
a{color:var(--primary);text-underline-offset:2px}
:focus-visible{outline:2px solid var(--ring);outline-offset:2px}
.skip-link{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip-path:inset(50%);white-space:nowrap;border:0}
.skip-link:focus,.skip-link:focus-visible{position:fixed;top:12px;left:12px;z-index:100;width:auto;height:auto;margin:0;overflow:visible;clip-path:none;white-space:normal;display:inline-flex;align-items:center;min-height:44px;padding:0 16px;border-radius:6px;background:var(--primary);color:var(--primary-fg);font:700 14px/20px var(--font-sans);text-decoration:none}
.page-header{background:var(--card);border-bottom:1px solid var(--border)}
.header-inner{max-width:44rem;margin:0 auto;padding:12px 16px;display:flex;align-items:center;justify-content:space-between;gap:16px}
.brand{display:inline-flex;align-items:center;gap:12px;min-height:44px;color:var(--ink);text-decoration:none;border-radius:6px}
.brand-mark{width:32px;height:32px;flex:none}
.brand-wordmark{font:700 22px/30px var(--font-display);letter-spacing:-0.03em}
.back-link{display:inline-flex;align-items:center;min-height:44px;padding:0 12px;border-radius:6px;color:var(--muted);text-decoration:none;font:500 14px/20px var(--font-sans)}
.back-link:hover{color:var(--ink);background:var(--raised)}
main{max-width:44rem;margin:0 auto;padding:32px 16px 48px}
h1,h2{font-family:var(--font-display);font-weight:700;text-wrap:balance}
h1{margin:0 0 24px;font-size:32px;line-height:40px;letter-spacing:-0.02em}
h2{margin:32px 0 12px;font-size:22px;line-height:30px;letter-spacing:-0.01em}
.card>h2:first-child{margin-top:0}
p,li{text-wrap:pretty}
p{margin:0 0 12px}
p:last-child{margin-bottom:0}
code,time{font:400 14px/20px var(--font-mono);font-variant-numeric:tabular-nums}
code{background:var(--raised);padding:2px 6px;border-radius:6px}
.notice,.refusal{border:1px solid var(--border);border-radius:12px;padding:12px 16px;margin:0 0 24px;font:500 16px/26px var(--font-sans)}
.notice{border-color:var(--success);background:color-mix(in srgb,var(--success) 5%,var(--card));color:var(--success)}
.refusal{border-color:var(--danger);background:color-mix(in srgb,var(--danger) 5%,var(--card));color:var(--danger)}
.refusal .actions{margin-top:12px}
.card{background:var(--card);border:1px solid var(--border);border-radius:16px;padding:24px;margin:0 0 24px}
.warn{border:1px solid var(--warn-border);border-radius:8px;padding:12px 16px;margin:16px 0;background:color-mix(in srgb,var(--warn-border) 12%,var(--card));color:var(--warn-fg);font:400 14px/20px var(--font-sans)}
.warn code{background:color-mix(in srgb,var(--warn-border) 18%,transparent);color:inherit}
form{margin:0}
.actions{display:flex;flex-wrap:wrap;align-items:flex-start;gap:12px;margin-top:16px}
.btn,button{display:inline-flex;align-items:center;justify-content:center;gap:8px;min-height:44px;padding:0 16px;border-radius:6px;border:1px solid var(--border);background:var(--card);color:var(--ink);font:600 14px/20px var(--font-sans);text-decoration:none;cursor:pointer}
.btn:hover,button:hover{background:var(--raised)}
.btn-primary{background:var(--primary);border-color:var(--primary);color:var(--primary-fg);font-weight:700}
.btn-primary:hover{background:color-mix(in srgb,var(--primary) 88%,var(--ink));border-color:color-mix(in srgb,var(--primary) 88%,var(--ink))}
.btn-destructive{border-color:var(--danger);color:var(--danger);background:var(--card)}
.btn-destructive:hover{background:color-mix(in srgb,var(--danger) 10%,var(--card))}
summary.btn{list-style:none}
summary.btn::-webkit-details-marker{display:none}
.link-list{list-style:none;margin:0;padding:0;display:grid;gap:12px}
.link-item{margin:0}
.link-summary,.link-identity{margin:0 0 4px}
.link-details,.display-name{color:var(--muted);font:400 14px/20px var(--font-sans)}
.link-details{margin:0}
.empty-state p{color:var(--muted)}
.confirm-unlink{display:inline-block;max-width:100%}
.confirm-unlink[open]{flex-basis:100%}
.confirm-unlink-box{margin-top:12px;padding:12px 16px;border-radius:8px;border:1px solid var(--danger);background:color-mix(in srgb,var(--danger) 6%,var(--card));display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:12px}
.confirm-unlink-box p{margin:0;color:var(--ink);font:400 14px/20px var(--font-sans)}
.existing-links{margin-top:32px;border-top:1px solid var(--border);padding-top:16px}
.existing-links>summary{cursor:pointer;padding:12px 4px;border-radius:6px;color:var(--muted);font:600 14px/20px var(--font-sans)}
.existing-links>summary:hover{color:var(--ink)}
.existing-links-body{margin-top:16px}
@media (prefers-reduced-motion:no-preference){
  .btn,button,.back-link,.existing-links>summary{transition:border-color 150ms ease-out,background-color 150ms ease-out,color 150ms ease-out}
}
@media (max-width:640px){
  main{padding:24px 16px 40px}
  h1{font-size:22px;line-height:30px}
  .card{padding:16px}
}
`

// slackLinkRoutes adds /link/chat/{provider}'s routes and the /link/slack alias of
// /link/chat/slack.
func (s *Server) slackLinkRoutes(mux *http.ServeMux) {
	page := func(h http.HandlerFunc) http.Handler {
		return withCSP(sameOriginReferrer(s.fullRefusals(h, "Link your chat account", chatLinkBase)))
	}
	for _, base := range []string{"/link/chat/{provider}", "/link/slack"} {
		mux.Handle("GET "+base, page(s.linkGet))
		mux.Handle("POST "+base, page(s.linkConfirm))
		mux.Handle("POST "+base+"/unlink", page(s.linkUnlink))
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

// chatLinkBase is the path of the link page r is on, for a provider this broker knows; "/" for any
// other, so no part of an unknown path is repeated.
func chatLinkBase(r *http.Request) string {
	switch p := r.PathValue("provider"); {
	case p == "":
		return "/link/slack"
	case sponsored.IsChatProvider(p):
		return "/link/chat/" + p
	default:
		return "/"
	}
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

// webSessionRequired refuses a principal that is not the web UI's session.
const webSessionRequired = "the rooms web UI's session is required"

// webHuman is the signed-in human behind a request only a web UI session may make, or the refusal
// written; notWeb counts a principal that is not one.
func (s *Server) webHuman(w http.ResponseWriter, r *http.Request, notWeb func(context.Context)) (authn.Principal, bool) {
	p, ok := s.principal(w, r)
	if !ok {
		return p, false
	}
	if p.Kind != envelope.ActorHuman || p.Sub == "" || s.WebClient == nil || p.ClientID == "" || p.ClientID != s.WebClient() {
		notWeb(r.Context())
		http.Error(w, webSessionRequired, http.StatusForbidden)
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
	page.pageFrame = s.pageFrame(r)
	switch page.Refusal {
	case "":
	case refusalNoGitHubLink:
		page.Next = nextStep{GitHubLinkPath, "Link GitHub"}
	default:
		page.Next = nextStep{base, "See your " + page.Label + " links"}
	}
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
	page.Notice = chatNotice(page.done, page.Label, page.Links)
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
const refusalNoGitHubLink = "Your account has no GitHub link: link your GitHub account, then open this link again."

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
	page := linkPage{done: r.URL.Query().Get("done")}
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
	_, _, refusal, ok := s.linkCode(w, r, p, provider, code)
	if !ok {
		return
	}
	if refusal != "" {
		s.renderLink(w, r, p, provider, base, linkPage{Refusal: refusal})
		return
	}
	_, err := s.SlackLink.Store.LinkChat(ctx, codeSHA256(code), provider, s.SlackLink.workspace(provider), p.Sub, s.now())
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
	seeDone(w, r, base, doneLinked)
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
	done := doneNothing
	if gone {
		s.linkCounted(r.Context(), linkUnlinked)
		done = doneUnlinked
	}
	seeDone(w, r, base, done)
}
