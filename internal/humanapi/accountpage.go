// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"cmp"
	"html/template"
	"net/http"
	"strings"
	"time"
)

// What the broker's own account pages (/link/github, /link/chat/{provider} and /link/slack) share.
// They run no script and read no storage, so what the app knows reaches them by one cookie.

// themeCookie holds the theme chosen in the app, one of light, dark and system. web/src/theme.ts
// writes it, for /link only.
const themeCookie = "maku-theme"

// pageTheme is the theme r's reader chose in the app: "light", "dark", or "" to follow the system,
// which is also the answer to any other value.
func pageTheme(r *http.Request) string {
	c, err := r.Cookie(themeCookie)
	if err != nil {
		return ""
	}
	switch c.Value {
	case "light":
		return "light"
	case "dark":
		return "dark"
	default:
		return ""
	}
}

// pageDate is at in the app's form (web/src/format.ts, utcTime): the year only when it is not now's.
func pageDate(at, now time.Time) string {
	at, now = at.UTC(), now.UTC()
	if at.Year() == now.Year() {
		return at.Format("2 Jan, 15:04 UTC")
	}
	return at.Format("2 Jan 2006, 15:04 UTC")
}

// pageFrame is what every account page needs beside its own content.
type pageFrame struct {
	Theme string
	Now   time.Time
}

func (s *Server) pageFrame(r *http.Request) pageFrame {
	return pageFrame{Theme: pageTheme(r), Now: s.now()}
}

// Date is at as the page writes it.
func (f pageFrame) Date(at time.Time) string { return pageDate(at, f.Now) }

// pageOpenHTML opens an account page, up to its title.
const pageOpenHTML = `<!doctype html>
<html lang="en"{{with .Theme}} data-theme="{{.}}"{{end}}><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
{{if eq .Theme "light"}}<meta name="theme-color" content="#f5f6fc">
{{else if eq .Theme "dark"}}<meta name="theme-color" content="#0d1330">
{{else}}<meta name="theme-color" content="#f5f6fc" media="(prefers-color-scheme: light)">
<meta name="theme-color" content="#0d1330" media="(prefers-color-scheme: dark)">
{{end}}<link rel="icon" type="image/svg+xml" href="/assets/favicon/favicon.svg">
`

// The codes a finished post leaves in its page's address, ?done=: a closed list. The page words them
// from the stored link; any other value says nothing.
const (
	doneLinked   = "linked"
	doneRelinked = "relinked"
	doneUnlinked = "unlinked"
	doneNothing  = "nothing"
)

// seeDone answers a finished post with a 303 to page, so a reload repeats the page and not the post.
// page is one of this broker's own paths and done one of the codes above, never a value from the
// request.
func seeDone(w http.ResponseWriter, r *http.Request, page, done string) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, page+"?done="+done, http.StatusSeeOther)
}

// nextStep is the button a refusal offers. Href is one of this broker's own paths, never a value from
// the request.
type nextStep struct{ Href, Label string }

// refusalHTML is a refusal and its next step, on every account page.
const refusalHTML = `<div class="refusal" role="alert"><p>{{.Refusal}}</p><div class="actions"><a class="btn btn-primary" href="{{.Next.Href}}">{{.Next.Label}}</a></div></div>`

// refusalPage is the page for a request refused before its own page could be drawn.
type refusalPage struct {
	pageFrame
	Heading, Refusal string
	Style            string // the stylesheet's path: the chat page's is served only where chat is linked
	Next             nextStep
}

var refusalTemplate = template.Must(template.New("refusal").Parse(pageOpenHTML + `<title>{{.Heading}} · Maku</title><link rel="stylesheet" href="{{.Style}}"></head>
<body>` + linkHeaderHTML + `<main id="main">
<h1>{{.Heading}}</h1>
` + refusalHTML + `
</main></body></html>
`))

// toRooms is the step for a refusal the page itself cannot help with.
var toRooms = nextStep{"/", "Open the rooms"}

// refusalWords are what a refusal says and offers, by the plain text a check answered with. A text
// that is not here gets its status's words. An empty Href is the page the reader was on.
var refusalWords = map[string]struct {
	words string
	next  nextStep
}{
	"Unauthorized":           {"You are signed out.", nextStep{"", "Sign in"}},
	reasonUserInactive:       {"Your account is no longer active. Ask an admin of your install.", toRooms},
	"not in an agents group": {"Your account is in no group that may use Maku. Ask an admin of your install to add you.", toRooms},
	webSessionRequired:       {"Only the web UI may link an account, and this request did not come from it. Nothing was changed.", toRooms},
	reasonAccessUnverified:   {"Maku could not check your GitHub account just now. Nothing was changed.", nextStep{"", "Try again"}},
	githubLinkUnconfigured:   {"The GitHub link is not set up on this install. Ask the person who runs it.", toRooms},
}

func refusalFor(status int, text string) (string, nextStep) {
	if w, ok := refusalWords[text]; ok {
		return w.words, w.next
	}
	switch status {
	case http.StatusTooManyRequests:
		return "Too many attempts. Nothing was linked. Wait a minute first.", nextStep{"", "Start again"}
	case http.StatusNotFound:
		return "This install links no chat of that name.", toRooms
	case http.StatusBadRequest, http.StatusForbidden:
		return "Maku did not accept this request. Nothing was changed.", nextStep{"", "Start again"}
	default:
		return "Maku could not do that just now. Wait a minute first.", nextStep{"", "Try again"}
	}
}

// fullRefusals turns a plain-text refusal of h into a whole page: the same status and headers, words a
// reader understands and one button for the next step. The checks stay as they are and know nothing of
// it. base is the page's own path.
func (s *Server) fullRefusals(h http.Handler, heading string, base func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		held := &heldRefusal{ResponseWriter: w}
		h.ServeHTTP(held, r)
		if held.status == 0 {
			return
		}
		page := refusalPage{pageFrame: s.pageFrame(r), Heading: heading, Style: "/link/chat.css"}
		if strings.HasPrefix(r.URL.Path, GitHubLinkPath) {
			page.Style = "/link/github.css"
		}
		page.Refusal, page.Next = refusalFor(held.status, strings.TrimSpace(held.text.String()))
		page.Next.Href = cmp.Or(page.Next.Href, base(r))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(held.status)
		if err := refusalTemplate.Execute(w, page); err != nil {
			s.log().Warn("refusal page", "err", err)
		}
	})
}

// heldRefusal passes every answer through but a plain-text error (http.Error's), which it holds: its
// status and its text.
type heldRefusal struct {
	http.ResponseWriter
	status int
	text   bytes.Buffer
}

func (h *heldRefusal) WriteHeader(status int) {
	if status >= http.StatusBadRequest && strings.HasPrefix(h.Header().Get("Content-Type"), "text/plain") {
		h.status = status
		return
	}
	h.ResponseWriter.WriteHeader(status)
}

func (h *heldRefusal) Write(b []byte) (int, error) {
	if h.status != 0 {
		return h.text.Write(b)
	}
	return h.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the connection.
func (h *heldRefusal) Unwrap() http.ResponseWriter { return h.ResponseWriter }
