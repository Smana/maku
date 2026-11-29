// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/ledger"
)

// Chat v5 §2.4: a request whose onBehalfOf resolves to a GitHub login is admitted only if its
// ceiling fits both the linked human's day (while per-person caps are on) and the principal's; a
// request without onBehalfOf, or with per-person caps off, reads the principal's day alone.
func TestCreateTaskAdmitsALinkedRequestOnBothDays(t *testing.T) {
	perPerson := func(c *config.Config) { c.Budgets.PerPerson = config.PerPerson{Enabled: true, DailyUSD: 3} }
	for name, c := range map[string]struct {
		body             string
		edit             func(*config.Config)
		human, principal int64
		status           int
		reason           string
	}{
		"both fit":                       {draft, perPerson, 1_000_000, 0, http.StatusCreated, ""},
		"the human's day is spent":       {draft, perPerson, 1_500_000, 0, http.StatusTooManyRequests, "person_budget_exhausted"},
		"the principal's day is spent":   {draft, perPerson, 0, 9_000_000, http.StatusTooManyRequests, "principal_budget_exhausted"},
		"per-person caps off":            {draft, nil, 1_500_000, 0, http.StatusCreated, ""},
		"no onBehalfOf, the human spent": {strings.Replace(draft, `"onBehalfOf":"slack:T01ABC/U02DEF",`, ``, 1), perPerson, 1_500_000, 0, http.StatusCreated, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, f := newTaskServer(t, slack, 0)
			if c.edit != nil {
				c.edit(s.Cfg.Current())
			}
			key := types.NamespacedName{Namespace: "agent-system", Name: ledger.Prefix + now.UTC().Format(ledger.DayLayout)}
			var cm corev1.ConfigMap
			if err := s.Rooms.Get(t.Context(), key, &cm); err != nil {
				t.Fatal(err)
			}
			if err := ledger.SetSpentColumn(&cm, map[string]int64{"github:smana": c.human, "system:slack-app": c.principal}); err != nil {
				t.Fatal(err)
			}
			if err := s.Rooms.Update(t.Context(), &cm); err != nil {
				t.Fatal(err)
			}
			rec := postTask(s, c.body, "k")
			if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.reason) {
				t.Fatalf("%d %s, want %d %s", rec.Code, rec.Body, c.status, c.reason)
			}
			if created := c.status == http.StatusCreated; created != (len(f.got) == 1) {
				t.Fatalf("issues %d", len(f.got))
			}
		})
	}
}
