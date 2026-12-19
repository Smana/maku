// SPDX-License-Identifier: Apache-2.0

package app

import (
	"errors"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/promote"
	"github.com/Smana/maku/internal/factory/skillremove"
)

func TestSkillRemoveGit(t *testing.T) {
	factoryGH, mergerGH := &forge.GitHub{}, &forge.GitHub{}
	c := &repoConns{by: map[string]repoConn{
		"o/separate": {gh: factoryGH, merger: mergerGH},
		"o/factory":  {gh: factoryGH, merger: forge.Absent{}},
		"o/empty":    {gh: nil, merger: forge.Absent{}},
	}}
	for _, tc := range []struct {
		name, repo string
		want       skillremove.Git
	}{
		{"the merger when connected", "o/separate", mergerGH},
		{"the factory App without a merger", "o/factory", factoryGH},
		{"no connection with no App", "o/empty", nil},
		{"an unlisted repository has no connection", "o/unknown", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := c.skillRemoveGit(tc.repo)
			if ok != (tc.want != nil) || got != tc.want {
				t.Fatalf("got (%v, %v), want %v", got, ok, tc.want)
			}
		})
	}
}

func TestSkillRemoverRefusesAnUnlistedRepository(t *testing.T) {
	r := skillRemover{conns: &repoConns{by: map[string]repoConn{}}}
	_, err := r.RemoveSkill(t.Context(), "o/unknown", "idle", 7, "")
	if !errors.Is(err, skillremove.ErrOff) {
		t.Fatalf("err %v, want ErrOff", err)
	}
}

// RP2.4: a promotion writes as writeGit's choice and names its login: the merger App when
// connected, else the factory App; none without a write connection or a login.
func TestRepoConnsPromotionWriterNamesItsLogin(t *testing.T) {
	factoryGH, mergerGH := &forge.GitHub{}, &forge.GitHub{}
	var typedNilGH *forge.GitHub
	c := &repoConns{by: map[string]repoConn{
		"o/separate": {gh: factoryGH, merger: mergerGH},
		"o/nologin":  {gh: factoryGH, merger: mergerGH},
		"o/absent":   {gh: factoryGH, merger: forge.Absent{}},
		"o/typednil": {gh: factoryGH, merger: typedNilGH},
		"o/empty":    {gh: nil, merger: forge.Absent{}},
	}}
	cfg := &config.Config{FactoryLogin: "factory[bot]", Repositories: []config.Repository{
		{Name: "o/separate", Merge: config.Merge{MergerLogin: "merger[bot]"}}, {Name: "o/nologin"}, {Name: "o/absent"},
		{Name: "o/typednil"}, {Name: "o/empty"}}}
	w := c.promotionWriter(cfg)
	for _, tc := range []struct {
		name, repo string
		want       promote.RepoGit
		login      string
	}{
		{"the merger App with its login when connected, whatever the case", "O/Separate", mergerGH, "merger[bot]"},
		{"the factory App without a merger", "o/absent", factoryGH, "factory[bot]"},
		{"the factory App when the merger is a typed-nil connection", "o/typednil", factoryGH, "factory[bot]"},
		{"none when the connected merger names no login", "o/nologin", nil, ""},
		{"none with no App", "o/empty", nil, ""},
		{"none for an unlisted repository", "o/unknown", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, login, ok := w(tc.repo)
			if ok != (tc.want != nil) || g != tc.want || login != tc.login {
				t.Fatalf("got (%v, %q, %v), want (%v, %q)", g, login, ok, tc.want, tc.login)
			}
		})
	}
	cfg.FactoryLogin = ""
	if _, _, ok := w("o/absent"); ok {
		t.Fatal("the factory App wrote with no factoryLogin")
	}
}
