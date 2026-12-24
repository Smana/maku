// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The account pages take the theme the app wrote in its cookie, and only one of its three words:
// anything else follows the system, and never reaches the page.
func TestAccountPagesTakeTheAppsTheme(t *testing.T) {
	e, _, _, _, _ := ghEnv(t)
	const (
		lightMeta = `<meta name="theme-color" content="#f5f6fc">`
		darkMeta  = `<meta name="theme-color" content="#0d1330">`
	)
	for _, c := range []struct {
		name, cookie, html, meta string
	}{
		{"light", "light", `<html lang="en" data-theme="light">`, lightMeta},
		{"dark", "dark", `<html lang="en" data-theme="dark">`, darkMeta},
		{"system", "system", `<html lang="en">`, `media="(prefers-color-scheme: dark)"`},
		{"no cookie", "", `<html lang="en">`, `media="(prefers-color-scheme: dark)"`},
		{"another word", "sepia", `<html lang="en">`, `media="(prefers-color-scheme: dark)"`},
		{"markup", `dark><b>x`, `<html lang="en">`, `media="(prefers-color-scheme: dark)"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := header("dana")
			if c.cookie != "" {
				h.Set("Cookie", "maku-theme="+c.cookie)
			}
			_, page, _ := ghReq(t, e, http.MethodGet, "/link/github", h, nil)
			if !strings.Contains(page, c.html) || !strings.Contains(page, c.meta) || strings.Contains(page, "<b>x") || strings.Contains(page, "sepia") {
				t.Fatalf("want %s and %s:\n%s", c.html, c.meta, page)
			}
		})
	}
}

// A date on an account page has the app's form. The server does not know the reader's zone, so it
// writes UTC and says so.
func TestAccountPagesWriteDatesAsTheAppDoes(t *testing.T) {
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	for at, want := range map[time.Time]string{
		time.Date(2026, 11, 13, 8, 5, 0, 0, time.UTC):                    "13 Nov, 08:05 UTC",
		time.Date(2025, 11, 3, 23, 59, 0, 0, time.UTC):                   "3 Nov 2025, 23:59 UTC",
		time.Date(2026, 1, 1, 0, 30, 0, 0, time.FixedZone("CET", 60*60)): "31 Dec 2025, 23:30 UTC",
	} {
		if got := pageDate(at, now); got != want {
			t.Fatalf("pageDate(%s) = %q, want %q", at, got, want)
		}
	}
	e, _, gh, _, _ := ghEnv(t)
	f := ghStart(t, e, "dana")
	ghCallback(t, e, gh.authorize(f.challenge, 4242), f.state, f.cookie)
	ghPost(t, e, "/link/github/confirm", "dana", f.cookie, url.Values{"state": {f.state}})
	_, page, _ := ghReq(t, e, http.MethodGet, "/link/github", header("dana"), nil)
	if !strings.Contains(page, `since <time datetime="2026-11-13T12:00:00Z">13 Nov, 12:00 UTC</time>`) {
		t.Fatalf("the link's date:\n%s", page)
	}
}
