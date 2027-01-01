// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"errors"
	"net/http"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/runrequest"
)

// startedProject is an open project on Smana/a: #413 was started with $10 and waits for the amount, Smana/b#7 was
// added since.
func startedProject() factoryv1.Project {
	at := metav1.NewTime(time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC))
	p := testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen, testMember("Smana/a", 413, "open"), testMember("Smana/b", 7, "open"))
	p.Status.Members[0].CeilingMicroUSD, p.Status.Members[1].CeilingMicroUSD = 5_100_000, 5_100_000
	p.Status.Members[0].Tasks = []factoryv1.ProjectTask{{Name: roomID, Start: &at, Waiting: true, Reason: factoryv1.WaitingProjectAmount}}
	p.Status.Record = &factoryv1.ProjectRecord{Starts: []factoryv1.ProjectStart{{By: "dev1", At: at, AmountMicroUSD: 10_000_000,
		Issues: []factoryv1.ProjectStartIssue{{Repository: "Smana/a", Issue: 413}}}}}
	p.Status.SpentMicroUSD, p.Status.HeldMicroUSD = 9_000_000, 9_000_000
	return p
}

// starters serves startedProject: dev1 and dev2 write Smana/a, dev1 writes Smana/b too, and the factory names dev1 a
// maintainer.
func starters(t *testing.T, src *fakeCatalogue, opts ...option) (env, *gitHubWorld) {
	t.Helper()
	e, w := ssoEnv(t, &fakeProjects{items: []factoryv1.Project{startedProject()}},
		append([]option{func(s *Server, _ *fanout.Hub, _ *hubView) { s.Catalogue = NewCatalogueCache(src, nil, nil) }}, opts...)...)
	w.set(func() {
		w.reads = nil
		w.writes = map[string][]string{"Smana/a": {"dev1", "dev2"}, "Smana/b": {"dev1"}}
	})
	return e, w
}

func TestTheProjectPageOffersWhatTheViewerMayStart(t *testing.T) {
	for name, tc := range map[string]struct {
		user     string
		err      error // the factory's answer
		controls bool
		start    int // the issues their Start would cover
		others   int // the repositories where somebody else may
		needs    int
	}{
		"a maintainer who writes both repositories": {user: "dev1", controls: true, start: 1, needs: 1},
		"someone who writes, and is no starter":     {user: "dev2", others: 1},
		"someone who reads":                         {user: "dev3", others: 1},
		"the factory serves neither repository":     {user: "dev1", err: runrequest.ErrRefused{Status: http.StatusNotFound, Reason: "not_found"}, others: 1},
		"the factory does not answer":               {user: "dev1", err: errors.New("down"), others: 1}, // fails closed so knowsAmounts never leaks private spend on transient errors
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := starters(t, &fakeCatalogue{err: tc.err, byUser: map[string]bool{"tok-dev1": true}})
			h := header(tc.user, "X-Test-Token", "tok-"+tc.user)
			view, _, code := projectPage(t, e, projectSSO, h)
			if code != http.StatusOK || view.Start == nil {
				t.Fatalf("%d %+v", code, view)
			}
			if view.MayControl != tc.controls || len(view.Start.Issues) != tc.start || len(view.Start.Others) != tc.others || view.NeedsYou != tc.needs {
				t.Errorf("controls %v, start %+v, needs you %d", view.MayControl, view.Start, view.NeedsYou)
			}
			if want := (projectwire.Amount{ApprovedMicroUSD: 10_000_000, SpentMicroUSD: 9_000_000, LeftMicroUSD: 1_000_000, MoreMicroUSD: 5_100_000}); view.Amount == nil || *view.Amount != want {
				t.Errorf("amount %+v, want %+v", view.Amount, want)
			}
			if rows := projectRows(t, e, "", h); len(rows) != 1 || rows[0].NeedsYou != tc.needs {
				t.Errorf("the index says %+v, want %d needs", rows, tc.needs)
			}
		})
	}

	t.Run("a writer who cannot read a private member does not learn the amount when the factory is down", func(t *testing.T) {
		e, w := starters(t, &fakeCatalogue{err: errors.New("down")})
		w.set(func() {
			w.reads = map[string][]string{}
			w.writes = map[string][]string{"Smana/a": {"dev2"}}
		})
		h := header("dev2", "X-Test-Token", "tok-dev2")
		view, _, code := projectPage(t, e, projectSSO, h)
		if code != http.StatusOK {
			t.Fatalf("status = %d", code)
		}
		if view.Restricted != 1 || view.MayControl || view.Amount != nil {
			t.Errorf("restricted=%d mayControl=%v amount=%+v; want restricted=1 mayControl=false amount=nil", view.Restricted, view.MayControl, view.Amount)
		}
	})
}
