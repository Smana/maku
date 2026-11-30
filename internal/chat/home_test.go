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

// Home reads /api/chat/home for one chat user of the workspace: the needs with their thread, the
// open rooms, a restricted one as its stub.
func TestBrokerClient_Home(t *testing.T) {
	rs := newRouteServer(t, `{"linked":true,"login":"dana","needs":[{"kind":"merge","id":"2239","what":"merge PR #2239",`+
		`"url":"https://github.com/Smana/a/pull/2239","room":"3kq7x2ma","pr":2239,"channel":"C0DOCS","thread":"1700000000.000100"}],`+
		`"needsMore":3,"rooms":[{"room":"3kq7x2ma","repository":"Smana/a","title":"Fix the docs links","phase":"AwaitingHuman",`+
		`"url":"https://rooms.test/r/3kq7x2ma"},{"room":"5kq7x2mc","restricted":true,"url":"https://rooms.test/r/5kq7x2mc"}],"restrictedCount":2}`)
	b := rs.broker(t)
	got, err := b.Home(context.Background(), "T01ABC", "U02DEF")
	want := Home{Linked: true, Login: "dana", NeedsMore: 3, RestrictedCount: 2,
		Needs: []HomeNeed{{Need: summary.Need{Kind: "merge", ID: "2239", What: "merge PR #2239", URL: "https://github.com/Smana/a/pull/2239",
			Room: "3kq7x2ma", PR: 2239}, Channel: "C0DOCS", Thread: "1700000000.000100"}},
		Rooms: []HomeRoom{
			{Room: "3kq7x2ma", Repository: "Smana/a", Title: "Fix the docs links", Phase: "AwaitingHuman", URL: "https://rooms.test/r/3kq7x2ma"},
			{Room: "5kq7x2mc", Restricted: true, URL: "https://rooms.test/r/5kq7x2mc"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v", got, err)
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
