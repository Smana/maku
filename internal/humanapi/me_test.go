// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// GET /api/me is the caller's own account and GitHub link, and nobody else's.
func TestMeSaysWhoIsSignedInAndTheirGitHubLink(t *testing.T) {
	e, m, gh, _, _ := ghEnv(t)
	if code, body := get(t, e, "/api/me", header("dana")); code != http.StatusOK || strings.TrimSpace(body) != `{"principal":"human:dana","github":{"state":"none"}}` {
		t.Fatalf("unlinked: %d %s", code, body)
	}
	f := ghStart(t, e, "dana")
	ghCallback(t, e, gh.authorize(f.challenge, 4242), f.state, f.cookie)
	ghPost(t, e, "/link/github/confirm", "dana", f.cookie, url.Values{"state": {f.state}})
	if code, body := get(t, e, "/api/me", header("dana")); code != http.StatusOK ||
		strings.TrimSpace(body) != `{"principal":"human:dana","github":{"state":"linked","login":"gh","linkedAt":"2026-11-13T12:00:00Z"}}` {
		t.Fatalf("linked: %d %s", code, body)
	}
	if _, body := get(t, e, "/api/me?sub=dana", header("eve")); strings.Contains(body, "dana") || strings.Contains(body, "gh\"") {
		t.Fatalf("eve reads dana's account: %s", body)
	}
	if code, _ := get(t, e, "/api/me", http.Header{}); code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", code)
	}
	m.down = true
	if code, body := get(t, e, "/api/me", header("dana")); code != http.StatusOK || !strings.Contains(body, `"github":{"state":"unknown"}`) {
		t.Fatalf("an unreadable link: %d %s", code, body)
	}
}

// Without the self-serve link there is no link to report, and none is claimed missing.
func TestMeWithoutTheGitHubLink(t *testing.T) {
	e := setup(t)
	if code, body := get(t, e, "/api/me", header("dana")); code != http.StatusOK || strings.TrimSpace(body) != `{"principal":"human:dana","github":{"state":"off"}}` {
		t.Fatalf("off: %d %s", code, body)
	}
}
