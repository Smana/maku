// SPDX-License-Identifier: Apache-2.0

package app

import (
	"errors"
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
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
