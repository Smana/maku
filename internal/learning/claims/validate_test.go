// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"errors"
	"testing"

	"github.com/Smana/maku/internal/store"
)

func baseDraft() Draft {
	return Draft{
		ID:           "les_chart_schema",
		Repository:   "Smana/maku",
		ScopeType:    ScopeRepository,
		DataClass:    "public",
		Stage:        "verify",
		Role:         "implementer",
		Kind:         KindImplementerPrevention,
		Paths:        []string{"charts/maku/values.schema.json", "internal/install/schema/maku.json"},
		TaskClass:    "charts",
		Friction:     "Helm chart schema updated without syncing install schema copy",
		Lesson:       "Run task install:schemas and task chart:check after values.schema.json edits.",
		Verification: "task chart:check",
	}
}

func TestValidateDraftKindsNamespacesAndContentHash(t *testing.T) {
	t.Run("canonical hash ignores path ordering", func(t *testing.T) {
		a := baseDraft()
		b := baseDraft()
		b.Paths = []string{"internal/install/schema/maku.json", "charts/maku/values.schema.json"}
		if ContentHash(a) != ContentHash(b) {
			t.Fatalf("hash mismatch for reordered paths: %s != %s", ContentHash(a), ContentHash(b))
		}
	})

	t.Run("all 8 closed kinds validate with matching scope and role", func(t *testing.T) {
		for _, kind := range AllKinds() {
			d := baseDraft()
			d.Kind = kind
			switch kind {
			case KindReviewerPrecision:
				d.Role = "reviewer"
			case KindPersonalPreference:
				d.ScopeType = ScopePersonal
				d.OwnerSubject = "oidc:sub-alice"
			}
			if err := ValidateDraft(d); err != nil {
				t.Errorf("kind %s failed: %v", kind, err)
			}
		}
	})

	t.Run("rejected reviewer finding may create reviewer_precision only", func(t *testing.T) {
		bad := baseDraft()
		bad.SourceEventType = "reviewer_finding_rejected"
		bad.Kind = KindImplementerPrevention
		if err := ValidateDraft(bad); !errors.Is(err, ErrReviewerNamespace) {
			t.Fatalf("want ErrReviewerNamespace, got %v", err)
		}

		good := baseDraft()
		good.SourceEventType = "reviewer_finding_rejected"
		good.Kind = KindReviewerPrecision
		good.Role = "reviewer"
		good.Stage = "review"
		if err := ValidateDraft(good); err != nil {
			t.Fatalf("valid reviewer_precision rejected: %v", err)
		}
		if NamespaceForKind(good.Kind) == NamespaceForKind(KindImplementerPrevention) {
			t.Fatal("reviewer_precision and implementer_prevention must live in separate namespaces")
		}
	})

	t.Run("reviewer_precision cannot target implementer role", func(t *testing.T) {
		d := baseDraft()
		d.Kind = KindReviewerPrecision
		d.Role = "implementer"
		if err := ValidateDraft(d); !errors.Is(err, ErrNamespaceRoleClash) {
			t.Fatalf("want ErrNamespaceRoleClash, got %v", err)
		}
	})

	t.Run("personal_preference requires personal scope and ownerSubject", func(t *testing.T) {
		d := baseDraft()
		d.Kind = KindPersonalPreference
		if err := ValidateDraft(d); err == nil {
			t.Fatal("personal_preference with repository scope must fail")
		}
		d.ScopeType = ScopePersonal
		if err := ValidateDraft(d); err == nil {
			t.Fatal("personal scope without ownerSubject must fail")
		}
		d.OwnerSubject = "oidc:sub-alice"
		if err := ValidateDraft(d); err != nil {
			t.Fatalf("valid personal_preference failed: %v", err)
		}
	})
}

func TestValidateTransitionMatrix(t *testing.T) {
	cases := []struct {
		name    string
		from    string
		to      string
		evalID  string
		role    store.Role
		wantErr error
	}{
		{"quarantined to evaluating allowed", StatusQuarantined, StatusEvaluating, "", store.RoleLearningReflect, nil},
		{"direct quarantined to active forbidden", StatusQuarantined, StatusActive, "eval_1", store.RoleLearningPromote, ErrIllegalTransition},
		{"reflect cannot activate even from evaluating", StatusEvaluating, StatusActive, "eval_1", store.RoleLearningReflect, ErrIllegalTransition},
		{"evaluating to active requires evaluation id", StatusEvaluating, StatusActive, "", store.RoleLearningPromote, ErrEvaluationRequired},
		{"evaluating to active with eval id succeeds", StatusEvaluating, StatusActive, "eval_1", store.RoleLearningPromote, nil},
		{"active to codified allowed for promote", StatusActive, StatusCodified, "eval_1", store.RoleLearningPromote, nil},
		{"active to disputed allowed for api", StatusActive, StatusDisputed, "", store.RoleLearningAPI, nil},
		{"dormant cannot jump directly to active", StatusDormant, StatusActive, "eval_2", store.RoleLearningPromote, ErrIllegalTransition},
		{"retired is terminal", StatusRetired, StatusQuarantined, "", store.RoleLearningReflect, ErrIllegalTransition},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateTransition(tc.from, tc.to, tc.evalID, tc.role)
			if tc.wantErr == nil && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
		})
	}
}
