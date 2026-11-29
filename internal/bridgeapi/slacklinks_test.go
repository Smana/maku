// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/Smana/maku/internal/wire"
)

type linkTable map[string]string

func (l linkTable) SlackLink(_ context.Context, team, user string) (string, bool, error) {
	if team == "T0DOWN" {
		return "", false, errors.New("database down")
	}
	sub, ok := l[team+"/"+user]
	return sub, ok, nil
}

// The factory alone reads a Slack user's link, as a ZITADEL sub; any other system principal is
// not permitted, an unlinked user is a 404, a malformed id a 400, a store failure a 503.
func TestSlackLinkIsTheFactorysToRead(t *testing.T) {
	s, _, _ := newServer(t)
	s.SlackLinks, s.LinkReader = linkTable{"T01ABC/U02DEF": "zsub1"}, factory
	h := s.Routes()
	rec := call(t, h, http.MethodGet, "/v1/links/slack?team=T01ABC&user=U02DEF", "sys:"+factory, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"sub\":\"zsub1\"}\n" {
		t.Fatalf("the factory's read: %d %s", rec.Code, rec.Body)
	}
	for name, c := range map[string]struct {
		path, token string
		code        int
		reason      string
	}{
		"another system principal": {"/v1/links/slack?team=T01ABC&user=U02DEF", "sys:system:runlore", http.StatusForbidden, wire.ReasonNotPermitted},
		"no token":                 {"/v1/links/slack?team=T01ABC&user=U02DEF", "", http.StatusUnauthorized, wire.ReasonUnauthenticated},
		"not linked":               {"/v1/links/slack?team=T01ABC&user=U09NONE", "sys:" + factory, http.StatusNotFound, wire.ReasonNotLinked},
		"a malformed user":         {"/v1/links/slack?team=T01ABC&user=x", "sys:" + factory, http.StatusBadRequest, wire.ReasonBadSlackUser},
		"the store down":           {"/v1/links/slack?team=T0DOWN&user=U02DEF", "sys:" + factory, http.StatusServiceUnavailable, wire.ReasonLogUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			rec := call(t, h, http.MethodGet, c.path, c.token, nil)
			if rec.Code != c.code || reason(t, rec) != c.reason {
				t.Fatalf("%d %s, want %d %s", rec.Code, reason(t, rec), c.code, c.reason)
			}
		})
	}
	s.LinkReader = ""
	if rec := call(t, s.Routes(), http.MethodGet, "/v1/links/slack?team=T01ABC&user=U02DEF", "sys:"+factory, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("off: %d", rec.Code)
	}
}

type chatLinkTable map[string]string

func (l chatLinkTable) ChatLink(_ context.Context, provider, workspace, user string) (string, bool, error) {
	sub, ok := l[provider+"/"+workspace+"/"+user]
	return sub, ok, nil
}

// TestChatLinkReadsAnyProvider: the canonical identity, the slack: alias and the three-part form
// reach the same record; an unknown provider is a 400; only the link reader reads.
func TestChatLinkReadsAnyProvider(t *testing.T) {
	s, _, _ := newServer(t)
	s.ChatLinks, s.LinkReader = chatLinkTable{"slack/T01ABC/U02DEF": "zsub1", "teams/tenant-1/oid-2": "zsub2"}, factory
	h := s.Routes()
	for name, c := range map[string]struct {
		path, token string
		code        int
		body        string
	}{
		"canonical":         {"/v1/links/chat?identity=chat:slack:T01ABC/U02DEF", "sys:" + factory, 200, "zsub1"},
		"alias":             {"/v1/links/chat?identity=slack:T01ABC/U02DEF", "sys:" + factory, 200, "zsub1"},
		"parts":             {"/v1/links/chat?provider=teams&workspace=tenant-1&user=oid-2", "sys:" + factory, 200, "zsub2"},
		"not linked":        {"/v1/links/chat?identity=chat:matrix:matrix.org/alice", "sys:" + factory, 404, ""},
		"unknown provider":  {"/v1/links/chat?provider=discord&workspace=g&user=u", "sys:" + factory, 400, ""},
		"another principal": {"/v1/links/chat?identity=chat:slack:T01ABC/U02DEF", "sys:system:runlore", 403, ""},
	} {
		t.Run(name, func(t *testing.T) {
			rec := call(t, h, http.MethodGet, c.path, c.token, nil)
			if rec.Code != c.code || (c.body != "" && rec.Body.String() != "{\"sub\":\""+c.body+"\"}\n") {
				t.Fatalf("%d %s, want %d %s", rec.Code, rec.Body, c.code, c.body)
			}
		})
	}
}
