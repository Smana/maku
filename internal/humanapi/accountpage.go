// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"net/http"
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
