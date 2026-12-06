// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/runrequest"
)

// D33, extended: under human.mode local the served repository list is read with the broker's own
// system token, as the skills catalogue is; an OIDC human keeps their own token, local mode or not.
func TestPlanRepositoriesLocalModeReadsWithTheBrokerToken(t *testing.T) {
	local := authn.Principal{Kind: envelope.ActorHuman, ID: authn.LocalPrincipal}
	for name, tc := range map[string]struct {
		local bool
		p     authn.Principal
		want  string
	}{
		"the local human, the broker's token": {true, local, "sys-token|*repos*"},
		"an OIDC human, their own token":      {false, human("dev"), "tok-dev|*repos*"},
		"a token-bearing human in local mode": {true, human("dev"), "tok-dev|*repos*"},
		"a sponsored look-alike, no token":    {true, authn.Principal{Kind: envelope.ActorHuman, ID: authn.LocalPrincipal, Sponsored: true}, "|*repos*"},
		"a system look-alike, no token":       {true, authn.Principal{Kind: envelope.ActorSystem, ID: authn.LocalPrincipal}, "|*repos*"},
	} {
		t.Run(name, func(t *testing.T) {
			src := factoryServing("acme/b", "acme/a")
			s := &Server{Catalogue: NewCatalogueCache(src, nil, nil)}
			if tc.local {
				s.LocalSkills = &LocalSkillReads{TokenFile: tokenFile(t, "sys-token\n")}
			}
			got, err := s.planRepositories(t.Context(), tc.p)
			if err != nil || !slices.Equal(got, []string{"acme/a", "acme/b"}) {
				t.Fatalf("planRepositories = %v, %v", got, err)
			}
			if !slices.Equal(src.calls, []string{tc.want}) {
				t.Fatalf("factory reads = %q, want %q", src.calls, tc.want)
			}
		})
	}
}

// D33's mapping, for the served list: no token configured, or a factory that refuses the broker
// (403), is unconfigured; an unreadable token or a factory that cannot vouch for it (401) is only
// unavailable. Both leave the list unread.
func TestPlanRepositoriesLocalModeRefusals(t *testing.T) {
	local := authn.Principal{Kind: envelope.ActorHuman, ID: authn.LocalPrincipal}
	for name, tc := range map[string]struct {
		file         func(t *testing.T) string
		factory      error
		unconfigured bool
		calls        int
	}{
		"no factory token configured": {func(*testing.T) string { return "" }, nil, true, 0},
		"the token file is missing":   {func(t *testing.T) string { return filepath.Join(t.TempDir(), "none") }, nil, false, 0},
		"the token file is empty":     {func(t *testing.T) string { return tokenFile(t, " \n") }, nil, false, 0},
		"the factory cannot vouch for the token": {func(t *testing.T) string { return tokenFile(t, "sys-token") },
			runrequest.ErrRefused{Status: http.StatusUnauthorized, Reason: "unauthenticated"}, false, 1},
		"the factory does not admit the broker": {func(t *testing.T) string { return tokenFile(t, "sys-token") },
			runrequest.ErrRefused{Status: http.StatusForbidden, Reason: "human_only"}, true, 1},
	} {
		t.Run(name, func(t *testing.T) {
			src := &fakeCatalogue{reposErr: tc.factory}
			s := &Server{Catalogue: NewCatalogueCache(src, nil, nil), LocalSkills: &LocalSkillReads{TokenFile: tc.file(t)}}
			_, err := s.planRepositories(t.Context(), local)
			if !errors.Is(err, errCatalogueUnavailable) {
				t.Fatalf("err = %v, want catalogue unavailable", err)
			}
			if got := errors.Is(err, errCatalogueUnconfigured); got != tc.unconfigured {
				t.Fatalf("unconfigured = %v (%v), want %v", got, err, tc.unconfigured)
			}
			if len(src.calls) != tc.calls {
				t.Fatalf("factory reads = %d, want %d", len(src.calls), tc.calls)
			}
		})
	}
}
