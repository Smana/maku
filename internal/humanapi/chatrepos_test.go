// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intake"
)

// chatLinkTable is chat_links: provider/workspace/user → sub.
type chatLinkTable map[string]string

func (c chatLinkTable) ChatLink(_ context.Context, provider, workspace, user string) (string, bool, error) {
	sub, ok := c[provider+"/"+workspace+"/"+user]
	return sub, ok, nil
}

// starterCatalogue is the factory as the chat repos route reads it: the served list, and per
// repository and onBehalfOf whether that person may start a task there.
type starterCatalogue struct {
	mu       sync.Mutex
	repos    []string
	starters map[string]bool // repository|onBehalfOf
	asked    []string
}

func (f *starterCatalogue) Catalogue(_ context.Context, _, repository, onBehalfOf string) (catalogue.Catalogue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, repository+"|"+onBehalfOf)
	return catalogue.Catalogue{Repository: repository, Starter: f.starters[repository+"|"+onBehalfOf], DefaultWorkflow: "standard",
		Profiles:  map[string]catalogue.Profile{"standard": {CeilingUSD: 3}},
		Principal: &catalogue.PrincipalCaps{MaxCostUSD: 2, DailyUSD: 20}}, nil
}

func (f *starterCatalogue) Repositories(context.Context, string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.repos), nil
}

const alice = "chat:slack:" + slackTeam + "/U02"

// chatReposOn serves /api/chat/repos for system:slack-app on T01ABC over the catalogue, the link
// table and the planner's visibility read (public lists the public repositories); internal and
// allowPrivate are Locks 2 and 3. The served list is the factory's, already held to the principal's
// repositories.
func chatReposOn(cat *starterCatalogue, links chatLinkTable, public publicRepos, internal, allowPrivate bool) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.ChatProof = &ChatProof{Providers: []ProviderConfig{{Name: "slack", Principal: "system:slack-app", WorkspaceID: slackTeam,
			Transport: config.ChatTransportSocket, AllowPrivateRepos: allowPrivate}}, Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}}}
		s.ChatLinks = links
		s.Catalogue = NewCatalogueCache(cat, nil, nil)
		s.Intake = &Intake{Public: public}
		if internal {
			s.Intake.InternalModel = &intake.Model{}
		}
	}
}

func reposOf(t *testing.T, out map[string]any) map[string]map[string]any {
	t.Helper()
	list, ok := out["repositories"].([]any)
	if !ok {
		t.Fatalf("no repositories in %v", out)
	}
	got := map[string]map[string]any{}
	for _, r := range list {
		m := r.(map[string]any)
		got[m["repository"].(string)] = m
	}
	return got
}

func TestChatRepos_ResolvesLinkedUserEligibleRepos(t *testing.T) {
	served := []string{"smana/pub", "smana/priv", "smana/noaccess"}
	starters := map[string]bool{"smana/pub|" + alice: true, "smana/priv|" + alice: true}
	links := chatLinkTable{"slack/" + slackTeam + "/U02": "own"}
	public := publicRepos{"smana/pub": true, "smana/noaccess": true}

	for name, c := range map[string]struct {
		internal, allowPrivate bool
		eligible               bool
		reason                 string
	}{
		"all three locks hold":     {internal: true, allowPrivate: true, eligible: true},
		"no internal planner":      {allowPrivate: true, reason: "private_planner_unavailable"},
		"provider keeps it closed": {internal: true, reason: "chat_private_repos_disabled"},
	} {
		t.Run(name, func(t *testing.T) {
			cat := &starterCatalogue{repos: served, starters: starters}
			e := setup(t, withSponsored(sponsoredP), chatReposOn(cat, links, public, c.internal, c.allowPrivate),
				func(s *Server, _ *fanout.Hub, _ *hubView) { // the broker's own list is no bound here (no wildcard either)
					s.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"*": true}}
				})
			got, out := chatDo(t, e, http.MethodGet, "/api/chat/repos?user=U02", "slack-app", "")
			if got != http.StatusOK || out["linked"] != true {
				t.Fatalf("%d %v", got, out)
			}
			repos := reposOf(t, out)
			// noaccess: alice may not start there.
			if len(repos) != 2 || repos["smana/pub"] == nil || repos["smana/priv"] == nil {
				t.Fatalf("repositories = %v", out["repositories"])
			}
			pub := repos["smana/pub"]
			if pub["private"] != false || pub["eligible"] != true || pub["defaultWorkflow"] != "standard" ||
				pub["maxCostUSD"] != 2.0 || pub["dailyUSD"] != 20.0 { // the lower of the workflow's 3 and the principal's 2
				t.Fatalf("public repo: %v", pub)
			}
			priv := repos["smana/priv"]
			reason, _ := priv["reason"].(string)
			if priv["private"] != true || priv["eligible"] != c.eligible || priv["allowChatPrivate"] != c.eligible || reason != c.reason {
				t.Fatalf("private repo: %v, want eligible %v reason %q", priv, c.eligible, c.reason)
			}
			// Standing is asked for the linked person, in the canonical chat form.
			for _, a := range cat.asked {
				if !strings.HasSuffix(a, "|"+alice) {
					t.Fatalf("catalogue asked for %q", a)
				}
			}
		})
	}

	t.Run("unlinked user", func(t *testing.T) {
		cat := &starterCatalogue{repos: served, starters: starters}
		e := setup(t, withSponsored(sponsoredP), chatReposOn(cat, links, public, true, true))
		got, out := chatDo(t, e, http.MethodGet, "/api/chat/repos?user=U99", "slack-app", "")
		if got != http.StatusOK || out["linked"] != false || len(out["repositories"].([]any)) != 0 {
			t.Fatalf("%d %v", got, out)
		}
		if len(cat.asked) != 0 {
			t.Fatalf("an unlinked user cost catalogue reads: %v", cat.asked)
		}
	})

	t.Run("caller's scope only", func(t *testing.T) {
		cat := &starterCatalogue{repos: served, starters: starters}
		e := setup(t, withSponsored(sponsoredP, otherBot), chatReposOn(cat, links, public, true, true))
		if got, out := chatDo(t, e, http.MethodGet, "/api/chat/repos?user=U02&workspace=T09PEER", "slack-app", ""); got != http.StatusForbidden || out["result"] != "not_permitted" {
			t.Fatalf("another workspace: %d, want 403", got)
		}
		if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/repos?user=U02&provider=teams", "slack-app", ""); got != http.StatusForbidden {
			t.Fatalf("another provider: %d, want 403", got)
		}
		if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/repos?user=bob", "slack-app", ""); got != http.StatusBadRequest {
			t.Fatalf("a malformed user: %d, want 400", got)
		}
		if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/repos?user=U02", "other-bot", ""); got != http.StatusForbidden {
			t.Fatalf("not a chat provider's principal: %d, want 403", got)
		}
	})
}

// The answer names the linked person's GitHub login (ruling R11), so App Home can show the handle
// it is linked as; it is display only, so an identity that cannot be read leaves it out and still
// answers the repositories. An unlinked chat user, or a person with no GitHub link, has none.
func TestChatRepos_NamesTheLinkedLogin(t *testing.T) {
	served := []string{"smana/pub"}
	starters := map[string]bool{"smana/pub|" + alice: true}
	links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
	public := publicRepos{"smana/pub": true}
	for name, c := range map[string]struct {
		w     *gitHubWorld
		user  string
		login any
	}{
		"linked":                {w: w0(), user: "U02", login: "dev1"},
		"no GitHub link":        {w: world(nil, "dev1"), user: "U02", login: nil},
		"identity unreadable":   {w: func() *gitHubWorld { w := w0(); w.down = true; return w }(), user: "U02", login: nil},
		"unlinked chat account": {w: w0(), user: "U99", login: nil},
	} {
		t.Run(name, func(t *testing.T) {
			cat := &starterCatalogue{repos: served, starters: starters}
			e := setup(t, withSponsored(sponsoredP), chatReposOn(cat, links, public, true, true), c.w.option())
			got, out := chatDo(t, e, http.MethodGet, "/api/chat/repos?user="+c.user, "slack-app", "")
			if got != http.StatusOK || out["login"] != c.login {
				t.Fatalf("%d %v, want login %v", got, out, c.login)
			}
			if c.user == "U02" && len(reposOf(t, out)) != 1 {
				t.Fatalf("repositories = %v", out["repositories"])
			}
		})
	}
}

func TestChatPrivateEligibility_FirstFailingLockNamesTheReason(t *testing.T) {
	for _, c := range []struct {
		locks  ChatPrivateLocks
		ok     bool
		reason string
	}{
		{ChatPrivateLocks{true, true, true}, true, ""},
		{ChatPrivateLocks{false, true, true}, false, "private_code_unacknowledged"},
		{ChatPrivateLocks{false, false, false}, false, "private_code_unacknowledged"},
		{ChatPrivateLocks{true, false, true}, false, "private_planner_unavailable"},
		{ChatPrivateLocks{true, false, false}, false, "private_planner_unavailable"},
		{ChatPrivateLocks{true, true, false}, false, "chat_private_repos_disabled"},
	} {
		if ok, reason := c.locks.Eligible(); ok != c.ok || reason != c.reason {
			t.Errorf("%+v: %v %q, want %v %q", c.locks, ok, reason, c.ok, c.reason)
		}
	}
}
