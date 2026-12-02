// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	roomv1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
)

// #879: who may decide a task room's approvals from Slack: the repository's maintainers and the
// task's sponsor, by GitHub login, within the Room CRD's twenty members.
func TestRoomApprovers(t *testing.T) {
	approver := func(login string) roomv1.Member {
		return roomv1.Member{Principal: "github:" + login, Role: "watcher", Approver: true}
	}
	many := make([]string, 25)
	for i := range many {
		many[i] = "m" + string(rune('a'+i))
	}
	for name, c := range map[string]struct {
		maintainers []string
		repo        string
		sponsor     string
		watchers    int
		want        []roomv1.Member
	}{
		"the maintainers":                   {[]string{"Smana", "dana"}, "Smana/a", "", 0, []roomv1.Member{approver("Smana"), approver("dana")}},
		"a sponsor who is not a maintainer": {[]string{"Smana"}, "Smana/a", "github:writer", 1, []roomv1.Member{approver("Smana"), approver("writer")}},
		"a sponsor who is one":              {[]string{"Smana"}, "Smana/a", "github:smana", 1, []roomv1.Member{approver("Smana")}},
		"a repository the config left":      {[]string{"Smana"}, "Smana/gone", "", 0, nil},
		"more than the room holds": {many, "Smana/a", "", 1, func() []roomv1.Member {
			var out []roomv1.Member
			for _, l := range many[:19] {
				out = append(out, approver(l))
			}
			return out
		}()},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := &config.Config{Repositories: []config.Repository{{Name: "Smana/a", Maintainers: c.maintainers}}}
			tk := &v1alpha1.Task{Spec: v1alpha1.TaskSpec{Repository: c.repo, Source: v1alpha1.Source{Sponsor: c.sponsor}}}
			if got := roomApprovers(cfg, tk, c.watchers); !slices.Equal(got, c.want) {
				t.Fatalf("roomApprovers = %+v, want %+v", got, c.want)
			}
		})
	}
}
