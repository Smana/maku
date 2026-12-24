// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/fanout"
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

// nextButton is the button an account page offers for the next step.
func nextButton(href, label string) string {
	return `<a class="btn btn-primary" href="` + href + `">` + label + `</a>`
}

// Every refusal a browser can meet on /link/github is a whole page, with the status it always had and
// one button for what to do next: never a line of plain text, never an address to type.
func TestGitHubLinkRefusalsAreFullPages(t *testing.T) {
	check := func(t *testing.T, name string, status, want int, page string, h http.Header, words, next string) {
		t.Helper()
		if status != want || !strings.HasPrefix(h.Get("Content-Type"), "text/html") || !strings.Contains(page, `<header class="page-header">`) ||
			!strings.Contains(page, `role="alert"`) || !strings.Contains(page, words) || !strings.Contains(page, next) ||
			strings.Contains(page, "<script") || h.Get("Cache-Control") != "no-store" || h.Get("Content-Security-Policy") == "" {
			t.Fatalf("%s: %d %v, want %d, %q and %s\n%s", name, status, h, want, words, next, page)
		}
	}
	startAgain := nextButton("/link/github", "Start again")
	e, _, gh, _, now := ghEnv(t)

	// This broker links GitHub and no chat: the refusal's stylesheet must be one it serves.
	_, bare, _ := ghReq(t, e, http.MethodGet, "/link/github", http.Header{}, nil)
	_, rest, _ := strings.Cut(bare, `<link rel="stylesheet" href="`)
	sheet, _, _ := strings.Cut(rest, `"`)
	if status, _, h := ghReq(t, e, http.MethodGet, sheet, http.Header{}, nil); sheet == "" || status != http.StatusOK || !strings.HasPrefix(h.Get("Content-Type"), "text/css") {
		t.Fatalf("the refusal's stylesheet %q: %d %v", sheet, status, h)
	}

	// The failures that used to be plain text.
	status, page, h := ghReq(t, e, http.MethodGet, "/link/github", http.Header{}, nil)
	check(t, "signed out", status, http.StatusUnauthorized, page, h, "You are signed out", nextButton("/link/github", "Sign in"))
	status, page, h = ghReq(t, e, http.MethodGet, "/link/github", header("dana", "X-Test-Client", "roomctl"), nil)
	check(t, "a CLI token", status, http.StatusForbidden, page, h, "web UI", nextButton("/", "Open the rooms"))
	status, page, h = ghReq(t, e, http.MethodPost, "/link/github/unlink", header("dana", "Origin", "https://evil.example.test"), url.Values{})
	check(t, "another origin", status, http.StatusForbidden, page, h, "Nothing was changed", startAgain)
	status, page, h = ghReq(t, e, http.MethodPost, "/link/github/unlink", header("dana", "Origin", linkOrigin, "Content-Type", "text/plain"), nil)
	check(t, "not a form", status, http.StatusBadRequest, page, h, "Nothing was changed", startAgain)

	// The refusals the page words itself.
	callback := func(code, state, cookie string) (int, string, http.Header) {
		h := http.Header{}
		if cookie != "" {
			h.Set("Cookie", githubCookie+"="+cookie)
		}
		return ghReq(t, e, http.MethodGet, "/link/github/callback?"+url.Values{"code": {code}, "state": {state}}.Encode(), h, nil)
	}
	f := ghStart(t, e, "dana")
	status, page, h = callback("x", strings.Repeat("A", 43), f.cookie)
	check(t, "an unknown state", status, http.StatusOK, page, h, refusalStateInvalid, startAgain)
	status, page, h = callback("x", f.state, "")
	check(t, "another browser", status, http.StatusOK, page, h, refusalCookie, startAgain)
	gh.fail = true
	status, page, h = callback(gh.authorize(f.challenge, 4242), f.state, f.cookie)
	check(t, "GitHub refused", status, http.StatusOK, page, h, refusalGitHub, startAgain)
	gh.fail = false
	callback(gh.authorize(f.challenge, 4242), f.state, f.cookie)
	status, page, h = ghPost(t, e, "/link/github/confirm", "eve", f.cookie, url.Values{"state": {f.state}})
	check(t, "another account", status, http.StatusOK, page, h, "started by another rooms account", startAgain)

	// The unauthenticated callback's rate limit: a page too, and nothing of the request in it.
	*now = now.Add(time.Hour)
	for range 40 {
		if status, page, h = callback("<b>code", "<b>state", ""); status == http.StatusTooManyRequests {
			break
		}
	}
	check(t, "too many", status, http.StatusTooManyRequests, page, h, "Too many attempts", startAgain)
	if strings.Contains(page, "<b>") || strings.Contains(page, "&lt;b&gt;") {
		t.Fatalf("the page repeats the request:\n%s", page)
	}
	// The admin's DELETE is an API: its refusals stay plain.
	status, page, h = ghReq(t, e, http.MethodDelete, "/api/links/github/eve", header("dana", "Origin", linkOrigin), nil)
	if status != http.StatusForbidden || strings.Contains(page, "<html") || !strings.HasPrefix(h.Get("Content-Type"), "text/plain") {
		t.Fatalf("the API's refusal: %d %v %s", status, h, page)
	}
}

// The chat page's refusals are whole pages too, and send the reader to the page they were on: its own
// path, never one the request names.
func TestChatLinkRefusalsAreFullPages(t *testing.T) {
	links := newMemLinks()
	w := world(nil, "nogh")
	e := setup(t, mcpOn, withSponsored(sponsoredP), chatLinkOn(links), w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.GitHubLink = &GitHubLinker{Store: newMemGitHub(), OAuth: newFakeGitHub(), WebOrigin: "https://github.example.test"}
	})
	code := mint(t, e, "U02DEF", "")
	for _, c := range []struct {
		name, method, path string
		h                  http.Header
		form               url.Values
		status             int
		words, next        string
	}{
		{"signed out", http.MethodGet, "/link/slack", http.Header{}, nil, 401, "You are signed out", nextButton("/link/slack", "Sign in")},
		{"a CLI token", http.MethodGet, "/link/slack", header("dana", "X-Test-Client", "maku"), nil, 403, "web UI", nextButton("/", "Open the rooms")},
		{"another origin", http.MethodPost, "/link/chat/slack", header("dana", "Origin", "https://evil.example"), url.Values{}, 403, "Nothing was changed", nextButton("/link/chat/slack", "Start again")},
		{"a malformed user", http.MethodPost, "/link/slack/unlink", header("dana", "Origin", linkOrigin), url.Values{"user": {"<b>"}}, 400, "Nothing was changed", nextButton("/link/slack", "Start again")},
		{"no such chat", http.MethodGet, "/link/chat/discord", header("dana"), nil, 404, "links no chat of that name", nextButton("/", "Open the rooms")},
		{"a dead code", http.MethodGet, "/link/slack?code=aaaaaaaaaaaaaaaaaaaaaaaaaa", header("dana"), nil, 200, refusalCodeInvalid, nextButton("/link/slack", "See your Slack links")},
		{"no GitHub link", http.MethodGet, "/link/slack?code=" + code, header("nogh"), nil, 200, refusalNoGitHubLink, nextButton("/link/github", "Link GitHub")},
	} {
		t.Run(c.name, func(t *testing.T) {
			status, page := linkReq(t, e, c.method, c.path, c.h, c.form)
			if status != c.status || !strings.Contains(page, `<header class="page-header">`) || !strings.Contains(page, `role="alert"`) ||
				!strings.Contains(page, c.words) || !strings.Contains(page, c.next) || strings.Contains(page, "<b>") {
				t.Fatalf("%d, want %d, %q and %s\n%s", status, c.status, c.words, c.next, page)
			}
		})
	}
}

// A post that changed a link answers 303 to the broker's own page, so a reload repeats nothing. What
// the page then says comes from the stored link and a closed list of codes, never from the address.
func TestAccountPostsRedirectToTheirOwnPage(t *testing.T) {
	e, _, gh, _, _ := ghEnv(t)
	get := func(path string) string {
		_, page, _ := ghReq(t, e, http.MethodGet, path, header("dana"), nil)
		return page
	}
	post := func(path, cookie string, form url.Values, want string) {
		t.Helper()
		status, page, h := ghPost(t, e, path, "dana", cookie, form)
		if status != http.StatusSeeOther || h.Get("Location") != want {
			t.Fatalf("%s: %d to %q, want 303 to %q\n%s", path, status, h.Get("Location"), want, page)
		}
	}
	link := func(id int64, want string) {
		t.Helper()
		f := ghStart(t, e, "dana")
		ghCallback(t, e, gh.authorize(f.challenge, id), f.state, f.cookie)
		// Nothing the request holds chooses where the answer goes.
		post("/link/github/confirm?next=https://evil.example.test", f.cookie, url.Values{"state": {f.state}, "next": {"//evil.example.test"}}, want)
	}
	const linked, unlinked = "Linked: rooms and the factory now know you as @gh.", "Unlinked: rooms and the factory no longer know you on GitHub."
	link(4242, "/link/github?done=linked")
	if page := get("/link/github?done=linked"); !strings.Contains(page, linked) {
		t.Fatalf("linked:\n%s", page)
	}
	link(7777, "/link/github?done=relinked")
	if page := get("/link/github?done=relinked"); !strings.Contains(page, "Relinked: rooms and the factory now know you as @ghx.") {
		t.Fatalf("relinked:\n%s", page)
	}
	// An address someone else made says nothing that is not so.
	for _, q := range []string{"unlinked", "nothing", "<b>hi", "Linked"} {
		if page := get("/link/github?" + url.Values{"done": {q}}.Encode()); strings.Contains(page, `class="notice"`) || strings.Contains(page, "b&gt;hi") {
			t.Fatalf("done=%s on a linked account:\n%s", q, page)
		}
	}
	post("/link/github/unlink", "", url.Values{}, "/link/github?done=unlinked")
	if page := get("/link/github?done=unlinked"); !strings.Contains(page, unlinked) {
		t.Fatalf("unlinked:\n%s", page)
	}
	if page := get("/link/github?done=linked"); strings.Contains(page, `class="notice"`) {
		t.Fatalf("done=linked with no link:\n%s", page)
	}
	post("/link/github/unlink", "", url.Values{}, "/link/github?done=nothing")

	links := newMemLinks()
	e = setup(t, mcpOn, withSponsored(sponsoredP), chatLinkOn(links))
	for _, base := range []string{"/link/slack", "/link/chat/slack"} {
		code := mint(t, e, "U02DEF", "dana")
		post(base, "", url.Values{"code": {code}}, base+"?done=linked")
		if page := get(base + "?done=linked"); !strings.Contains(page, "Linked: Slack user @h-dana (U02DEF) now files tasks sponsored by your GitHub account") {
			t.Fatalf("%s linked:\n%s", base, page)
		}
		user := url.Values{"workspace": {"T01ABC"}, "user": {"U02DEF"}}
		post(base+"/unlink", "", user, base+"?done=unlinked")
		if page := get(base + "?done=unlinked"); !strings.Contains(page, "Unlinked: that Slack user no longer files as you.") {
			t.Fatalf("%s unlinked:\n%s", base, page)
		}
		post(base+"/unlink", "", user, base+"?done=nothing")
		if page := get(base + "?done=linked"); strings.Contains(page, `class="notice"`) {
			t.Fatalf("%s done=linked with no link:\n%s", base, page)
		}
	}
}
