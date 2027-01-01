// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/Smana/maku/internal/factory/catalogue"
)

// The workflows are read with the caller's own token, and every setting reaches the page under the name the factory
// gives it; a refusal keeps its reason.
func TestWorkflowsClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization") != "GET /v1/workflows Bearer tok" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))
			return
		}
		_, _ = w.Write([]byte(`{"workflows":[{"name":"careful","description":"Riskier work","ceilingUSD":5.1,"stepUp":"mine","stepUpCeilingUSD":13.6,` +
			`"escalation":{"notConverged":"mine"},"defaultIn":["acme/api"],"from":{"budget":"yours"},` +
			`"stages":[{"role":"implementer","model":"tier-standard","effort":"high","tier":"standard","privateModel":"tier-light",` +
			`"checks":true,"stallSteps":80,"from":{"model":"budget"}}]}]}`))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}

	want := []catalogue.Workflow{{Name: "careful", Description: "Riskier work", CeilingUSD: 5.1, StepUp: "mine", StepUpCeilingUSD: 13.6,
		Escalation: &catalogue.Escalation{NotConverged: "mine"}, DefaultIn: []string{"acme/api"}, From: map[string]string{"budget": "yours"},
		Stages: []catalogue.WorkflowStage{{Stage: catalogue.Stage{Role: "implementer", Model: "tier-standard", Effort: "high"}, Tier: "standard",
			PrivateModel: "tier-light", Checks: true, StallSteps: 80, From: map[string]string{"model": "budget"}}}}}
	if got, err := f.Workflows(t.Context(), "tok"); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("workflows = %+v, %v", got, err)
	}
	var ref ErrRefused
	if _, err := f.Workflows(t.Context(), "another"); !errors.As(err, &ref) || ref.Status != http.StatusNotFound || ref.Reason != "not_found" {
		t.Fatalf("err = %v, want the factory's 404", err)
	}
}
