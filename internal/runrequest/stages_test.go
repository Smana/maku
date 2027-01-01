// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/catalogue/offer"
	"github.com/Smana/maku/internal/factory/stages"
)

// Every workflow, with its stages and its results, can be more than the 64 KiB that the other answers have.
func TestWorkflowsClientReadsOver64KiB(t *testing.T) {
	want := slices.Repeat([]catalogue.Workflow{{Name: "careful", Description: strings.Repeat("d", 400)}}, 200)
	body, err := json.Marshal(map[string]any{"workflows": want})
	if err != nil || len(body) <= maxResponse {
		t.Fatalf("an answer of %d bytes, %v", len(body), err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	if got, err := (Factory{URL: srv.URL, HC: srv.Client()}).Workflows(t.Context(), "tok"); err != nil || !reflect.DeepEqual(got.Workflows, want) {
		t.Fatalf("%d workflows of %d, %v", len(got.Workflows), len(want), err)
	}
}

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
			`"results":{"tasks":113,"merged":69,"steppedUp":50,"typicalUSD":0.62,"typicalMinutes":40,"lastChange":{"from":"shipped",` +
			`"firstUsed":"2027-01-03T09:12:44Z","before":{"tasks":93,"merged":57},"since":{"tasks":20,"merged":12}}},` +
			`"stages":[{"role":"implementer","model":"tier-standard","effort":"high","tier":"standard","privateModel":"tier-light",` +
			`"checks":true,"stallSteps":80,"from":{"model":"budget"}}]}],"choices":{"models":["tier-light"],"judges":[]}}`))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}

	want := catalogue.WorkflowList{Workflows: []catalogue.Workflow{{Name: "careful", Description: "Riskier work", CeilingUSD: 5.1, StepUp: "mine", StepUpCeilingUSD: 13.6,
		Escalation: &catalogue.Escalation{NotConverged: "mine"}, DefaultIn: []string{"acme/api"}, From: map[string]string{"budget": "yours"},
		Results: &offer.Results{Figures: offer.Figures{Tasks: 113, Merged: 69, SteppedUp: 50, TypicalUSD: 0.62, TypicalMinutes: 40},
			LastChange: &offer.LastChange{From: offer.FromShipped, FirstUsed: time.Date(2027, 1, 3, 9, 12, 44, 0, time.UTC),
				Before: offer.Figures{Tasks: 93, Merged: 57}, Since: offer.Figures{Tasks: 20, Merged: 12}}},
		Stages: []catalogue.WorkflowStage{{Stage: catalogue.Stage{Role: "implementer", Model: "tier-standard", Effort: "high"}, Tier: "standard",
			PrivateModel: "tier-light", Checks: true, StallSteps: 80, From: map[string]string{"model": "budget"}}}}},
		Choices: &catalogue.Choices{Models: []string{"tier-light"}, Judges: []string{}}}
	if got, err := f.Workflows(t.Context(), "tok"); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("workflows = %+v, %v", got, err)
	}
	var ref ErrRefused
	if _, err := f.Workflows(t.Context(), "another"); !errors.As(err, &ref) || ref.Status != http.StatusNotFound || ref.Reason != "not_found" {
		t.Fatalf("err = %v, want the factory's 404", err)
	}
}

// A refusal is a code, except for a definition that the factory's loader refuses: its words come too, for the person who
// wrote it. They are bounded, with no control character but a line break.
func TestARefusedDefinitionKeepsItsWords(t *testing.T) {
	for name, tc := range map[string]struct{ body, reason, detail string }{
		"one line each": {`{"error":"invalid_definition","detail":"workflows.x.effort.reviewer \"top\" is low, medium or high\nworkflows.x: stages is empty"}`,
			"invalid_definition", "workflows.x.effort.reviewer \"top\" is low, medium or high\nworkflows.x: stages is empty"},
		"an escape sequence": {`{"error":"invalid_definition","detail":"a\u001b[31m b\r\n\u202ec"}`, "invalid_definition", "a[31m b\nc"},
		"too long":           {`{"error":"invalid_definition","detail":"a` + strings.Repeat("é", 1500) + `"}`, "invalid_definition", "a" + strings.Repeat("é", 1023) + "…"},
		"another refusal":    {`{"error":"not_found","detail":"acme/secret is private"}`, "not_found", ""},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			_, err := Factory{URL: srv.URL, HC: srv.Client()}.WorkflowDryRun(t.Context(), "tok", stages.DryRunRequest{Workflow: "x"})
			var ref ErrRefused
			if !errors.As(err, &ref) || ref.Reason != tc.reason || ref.Detail != tc.detail {
				t.Fatalf("%#v, want %s %q", err, tc.reason, tc.detail)
			}
		})
	}
}
