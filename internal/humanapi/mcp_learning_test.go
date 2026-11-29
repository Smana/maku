// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/store"
)

func TestHumanMCPLearningToolsParityAndConfirmation(t *testing.T) {
	backend := &fakeLearningBackend{
		claims: map[string]store.LearningClaim{
			"les_1": {ID: "les_1", Repository: "Smana/maku", ScopeType: "repository", Status: "active", Lesson: "Run task chart:check"},
		},
	}
	access := fakeLearningAccess{
		readers:     map[string]bool{"oidc:reader": true},
		maintainers: map[string]bool{"oidc:maint": true},
	}
	s := &Server{
		Groups:         policy.Groups{Admin: "admins", Member: "members"},
		Learning:       backend,
		LearningAccess: access,
	}

	human := authn.Principal{Kind: envelope.ActorHuman, ID: "oidc:maint", Groups: []string{"members"}}
	tools := map[string]mcpTool{}
	for _, tl := range s.mcpTools(human) {
		tools[tl.name] = tl
	}
	for _, want := range []string{"learning_list", "learning_explain", "learning_dispute", "learning_rollback"} {
		if _, ok := tools[want]; !ok {
			t.Fatalf("missing MCP learning tool %s", want)
		}
	}

	// Explain returns exact same lesson ID.
	got, err := tools["learning_explain"].call(t.Context(), human, json.RawMessage(`{"repo":"Smana/maku","lesson_id":"les_1"}`))
	if err != nil {
		t.Fatalf("learning_explain: %v", err)
	}
	exp, ok := got.(LearningExplainResponse)
	if !ok || exp.Claim.ID != "les_1" {
		t.Fatalf("learning_explain = %+v", got)
	}

	// Unconfirmed rollback is refused.
	if _, err := tools["learning_rollback"].call(t.Context(), human, json.RawMessage(`{"repo":"Smana/maku","scope_key":"Smana/maku|charts|implementer","confirmed":false}`)); err == nil {
		t.Fatal("unconfirmed learning_rollback must fail")
	}

	// Confirmed rollback by maintainer succeeds with identical DisputeID.
	rb, err := tools["learning_rollback"].call(t.Context(), human, json.RawMessage(`{"repo":"Smana/maku","scope_key":"Smana/maku|charts|implementer","confirmed":true}`))
	if err != nil {
		t.Fatalf("confirmed learning_rollback: %v", err)
	}
	actResp, ok := rb.(LearningActionResponse)
	if !ok || actResp.DisputeID != "disp_new" {
		t.Fatalf("rollback response = %+v", rb)
	}
}
