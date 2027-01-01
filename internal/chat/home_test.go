// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/Smana/maku/internal/summary"
)

// Home reads /api/chat/home for one chat user of the workspace: the needs with their repository and
// thread, the open projects, the open rooms, a restricted one as its stub.
func TestBrokerClient_Home(t *testing.T) {
	rs := newRouteServer(t, `{"linked":true,"login":"dana","needs":[{"kind":"merge","id":"2239","what":"merge PR #2239",`+
		`"url":"https://github.com/Smana/a/pull/2239","room":"3kq7x2ma","pr":2239,"issue":41,`+
		`"action":{"kind":"merge","label":"approve the head on the pull request","url":"https://github.com/Smana/a/pull/2239"},`+
		`"approve":true,"repository":"Smana/a","channel":"C0DOCS","thread":"1700000000.000100"}],`+
		`"needsMore":3,"projects":[{"id":"k3f7a2qz","title":"Auth rollout","repository":"Smana/a","done":2,"total":5,`+
		`"needsYou":1,"spentMicroUSD":2500000,"approvedMicroUSD":10000000,"url":"https://rooms.test/projects/k3f7a2qz"},`+
		`{"id":"m4g7b3ra","url":"https://rooms.test/projects/m4g7b3ra","restricted":true}],`+
		`"rooms":[{"room":"3kq7x2ma","repository":"Smana/a","title":"Fix the docs links","phase":"AwaitingHuman",`+
		`"url":"https://rooms.test/r/3kq7x2ma"},{"room":"5kq7x2mc","restricted":true,"url":"https://rooms.test/r/5kq7x2mc"}],"restrictedCount":2}`)
	b := rs.broker(t)
	got, err := b.Home(context.Background(), "T01ABC", "U02DEF")
	want := Home{Linked: true, Login: "dana", NeedsMore: 3, RestrictedCount: 2,
		Needs: []HomeNeed{{Need: summary.Need{Kind: "merge", ID: "2239", What: "merge PR #2239", URL: "https://github.com/Smana/a/pull/2239",
			Room: "3kq7x2ma", PR: 2239, Issue: 41, Approve: true,
			Action: summary.NeedAction{Kind: "merge", Label: "approve the head on the pull request", URL: "https://github.com/Smana/a/pull/2239"}},
			Repository: "Smana/a", Channel: "C0DOCS", Thread: "1700000000.000100"}},
		Projects: []HomeProject{
			{ID: "k3f7a2qz", Title: "Auth rollout", Repository: "Smana/a", Done: 2, Total: 5, NeedsYou: 1,
				SpentMicroUSD: 2_500_000, ApprovedMicroUSD: 10_000_000, URL: "https://rooms.test/projects/k3f7a2qz"},
			{ID: "m4g7b3ra", URL: "https://rooms.test/projects/m4g7b3ra", Restricted: true},
		},
		Rooms: []HomeRoom{
			{Room: "3kq7x2ma", Repository: "Smana/a", Title: "Fix the docs links", Phase: "AwaitingHuman", URL: "https://rooms.test/r/3kq7x2ma"},
			{Room: "5kq7x2mc", Restricted: true, URL: "https://rooms.test/r/5kq7x2mc"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("\ngot  %+v\nwant %+v\nerr  %v", got, want, err)
	}
	if path, _ := rs.last(); path != "/api/chat/home?user=U02DEF&workspace=T01ABC" {
		t.Fatalf("path %s", path)
	}

	rs.set(http.StatusOK, `{"linked":false,"needs":[],"rooms":[]}`)
	if got, err := b.Home(context.Background(), "", "U02DEF"); err != nil || got.Linked || len(got.Needs) != 0 || len(got.Rooms) != 0 {
		t.Fatalf("unlinked: %+v %v", got, err)
	}
	if path, _ := rs.last(); path != "/api/chat/home?user=U02DEF" {
		t.Fatalf("no team, no workspace: %s", path)
	}

	rs.set(http.StatusForbidden, `{"result":"not_permitted"}`)
	var re *RouteError
	if _, err := b.Home(context.Background(), "T09PEER", "U02DEF"); !errors.As(err, &re) || re.Code != "not_permitted" || re.Status != 403 {
		t.Fatalf("refusal: %v", err)
	}
	rs.set(http.StatusOK, `{not json`)
	if _, err := b.Home(context.Background(), "T01ABC", "U02DEF"); err == nil {
		t.Fatal("a malformed answer decoded")
	}
}
