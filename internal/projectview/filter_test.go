// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectwire"
)

func mem(repo string, issue int32, state string, tasks ...v1alpha1.ProjectTask) v1alpha1.ProjectMember {
	n := strconv.Itoa(int(issue))
	return v1alpha1.ProjectMember{Repository: repo, Issue: issue, Title: "issue " + n,
		URL: "https://github.com/" + repo + "/issues/" + n, State: state, Tasks: tasks}
}

func task(name string, cost int64) v1alpha1.ProjectTask {
	return v1alpha1.ProjectTask{Name: name, CostMicroUSD: cost}
}

// feature is an umbrella on acme/platform with members in three repositories, written in the
// order GitHub listed them.
func feature() v1alpha1.Project {
	at := metav1.NewTime(time.Date(2026, 12, 16, 10, 2, 11, 0, time.UTC))
	oidc := mem("acme/platform", 413, "open", task("h2k9x4mb", 2_310_000), task("a2k9x4ma", 100_000))
	oidc.PullRequests = []v1alpha1.ProjectPullRequest{{Repository: "acme/platform", Number: 420, State: "open",
		URL: "https://github.com/acme/platform/pull/420"}}
	return v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: "k3f7a2qz", Namespace: ns},
		Spec: v1alpha1.ProjectSpec{Repository: "acme/platform", Issue: 412},
		Status: v1alpha1.ProjectStatus{Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
			State: v1alpha1.ProjectOpen, ObservedAt: &at, Unserved: 1, Truncated: 2,
			Members: []v1alpha1.ProjectMember{
				mem("acme/web", 9, "closed", task("w2k9x4mc", 1_000_000)),
				oidc,
				mem("acme/infra", 3, "open"),
			}}}
}

func readsOnly(repos ...string) Viewer {
	return Viewer{CanRead: func(r string) bool { return slices.Contains(repos, r) }}
}

// shape is what the filter rule decides, as one comparable value. Cost is -1 when withheld.
type shape struct {
	Groups                            []string
	Done, Total, NeedsYou, Restricted int
	Cost                              int64
}

func shapeOf(v projectwire.View) shape {
	s := shape{Done: v.Progress.Done, Total: v.Progress.Total, NeedsYou: v.NeedsYou, Restricted: v.Restricted, Cost: -1}
	if v.CostMicroUSD != nil {
		s.Cost = *v.CostMicroUSD
	}
	for _, g := range v.Groups {
		line := g.Repository + ":"
		for _, m := range g.Members {
			line += " #" + strconv.Itoa(m.Issue)
		}
		s.Groups = append(s.Groups, line)
	}
	return s
}

func TestFilterAppliesTheViewersReads(t *testing.T) {
	waiting := map[string]Live{"h2k9x4mb": {NeedsYou: true}}
	for _, tc := range []struct {
		name   string
		viewer Viewer
		live   map[string]Live
		ok     bool
		want   shape
	}{
		{name: "an admin sees every member and the cost", viewer: Viewer{Admin: true}, ok: true,
			want: shape{Groups: []string{"acme/platform: #413", "acme/infra: #3", "acme/web: #9"}, Done: 1, Total: 3, Cost: 3_410_000}},
		{name: "an unreadable member is counted, and the cost withheld", viewer: readsOnly("acme/platform", "acme/web"), ok: true,
			want: shape{Groups: []string{"acme/platform: #413", "acme/web: #9"}, Done: 1, Total: 2, Restricted: 1, Cost: -1}},
		{name: "progress and needs-you cover the visible members only", viewer: readsOnly("acme/platform"), live: waiting, ok: true,
			want: shape{Groups: []string{"acme/platform: #413"}, Total: 1, NeedsYou: 1, Restricted: 2, Cost: -1}},
		{name: "no read on the umbrella's repository: no project", viewer: readsOnly("acme/web", "acme/infra")},
		{name: "a viewer with no check reads nothing", viewer: Viewer{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view, ok := Filter(feature(), tc.viewer, tc.live)
			if ok != tc.ok {
				t.Fatalf("visible = %v, want %v", ok, tc.ok)
			}
			if !ok {
				if !reflect.DeepEqual(view, projectwire.View{}) {
					t.Fatalf("an invisible project leaked %+v", view)
				}
				return
			}
			if got := shapeOf(view); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestFilterCopiesTheUmbrellaAndItsMembers(t *testing.T) {
	p := feature()
	p.Status.Members[2].Project = "n5h7c4sb" // acme/infra#3 is itself an umbrella
	status := &projectwire.Status{Kind: "running", Icon: "●", Text: "Implementing"}
	view, ok := Filter(p, Viewer{Admin: true}, map[string]Live{
		"h2k9x4mb": {Status: status, Author: "alice"},
		"a2k9x4ma": {NeedsYou: true, Status: &projectwire.Status{Kind: "waiting-you", Icon: "◷", Text: "Waiting for you"}, Author: "bob"},
	})
	if !ok {
		t.Fatal("an admin must see the project")
	}
	at := time.Date(2026, 12, 16, 10, 2, 11, 0, time.UTC)
	if view.Schema != projectwire.Schema || view.ID != "k3f7a2qz" || view.Title != "SSO for tenants" ||
		view.URL != "https://github.com/acme/platform/issues/412" || view.Repository != "acme/platform" || view.Issue != 412 ||
		view.State != "open" || view.ClosedAt != nil || view.ObservedAt == nil || !view.ObservedAt.Equal(at) ||
		view.Unserved != 1 || view.Truncated != 2 {
		t.Fatalf("umbrella: %+v", view)
	}
	oidc := view.Groups[0].Members[0]
	want := projectwire.Member{Repository: "acme/platform", Reason: projectwire.ReasonNeedsYou, Issue: 413, Title: "issue 413", URL: "https://github.com/acme/platform/issues/413", State: "open",
		Room: "h2k9x4mb", Author: "alice", Status: status, NeedsYou: true, CostMicroUSD: 2_410_000,
		PullRequests: []projectwire.PullRequest{{Repository: "acme/platform", Number: 420, State: "open", URL: "https://github.com/acme/platform/pull/420"}}}
	if !reflect.DeepEqual(oidc, want) {
		t.Fatalf("member\n got %+v\nwant %+v", oidc, want)
	}
	infra := view.Groups[1].Members[0]
	if infra.Room != "" || infra.Reason != projectwire.ReasonNested || infra.NeedsYou || infra.Project != "n5h7c4sb" {
		t.Fatalf("a member without a task: %+v", infra)
	}
}

func TestFilterDefaultsBeforeTheFirstSync(t *testing.T) {
	p := v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: "k3f7a2qz"}, Spec: v1alpha1.ProjectSpec{Repository: "acme/platform", Issue: 412}}
	view, ok := Filter(p, Viewer{Admin: true}, nil)
	if !ok || view.Title != "acme/platform#412" || view.State != "open" || view.ObservedAt != nil ||
		view.Steps == nil || len(view.Steps) != 0 || view.Groups == nil || len(view.Groups) != 0 || view.CostMicroUSD == nil || *view.CostMicroUSD != 0 {
		t.Fatalf("%+v", view)
	}
}

func TestRowOf(t *testing.T) {
	view, _ := Filter(feature(), readsOnly("acme/platform", "acme/web"), map[string]Live{"h2k9x4mb": {NeedsYou: true}})
	view.Following = true
	got := RowOf(view)
	want := projectwire.Row{ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
		Repository: "acme/platform", Issue: 412, State: "open", Repositories: 2,
		Progress: projectwire.Progress{Done: 1, Total: 2}, NeedsYou: 1, Open: 1, Following: true}
	if got != want {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestRefFor(t *testing.T) {
	open := feature()
	closed := feature()
	closed.Name, closed.Status.State, closed.Status.Title = "a2aaaaaa", v1alpha1.ProjectClosed, "An older feature"
	sso := projectwire.Ref{ID: "k3f7a2qz", Title: "SSO for tenants"}
	for _, tc := range []struct {
		name   string
		viewer Viewer
		want   map[string]projectwire.Ref
	}{
		{"an admin: every task of every member, the open project first", Viewer{Admin: true},
			map[string]projectwire.Ref{"h2k9x4mb": sso, "a2k9x4ma": sso, "w2k9x4mc": sso}},
		{"a member's rooms only where its repository is readable", readsOnly("acme/platform"),
			map[string]projectwire.Ref{"h2k9x4mb": sso, "a2k9x4ma": sso}},
		{"no read on the umbrella: no reference at all", readsOnly("acme/web"), map[string]projectwire.Ref{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// closed sorts first by name: the open project must still win a shared room.
			if got := RefFor([]v1alpha1.Project{closed, open}, tc.viewer); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %v\nwant %v", got, tc.want)
			}
		})
	}
}
