// SPDX-License-Identifier: Apache-2.0

package capwire

import (
	"strings"
	"testing"
)

func TestDecodeFindingV2Schemas(t *testing.T) {
	t.Run("log-summary-v1", func(t *testing.T) {
		f, err := DecodeFinding(SchemaLogSummaryV1, []byte(`{"status":"errors_detected","matchCount":42}`), 512)
		if err != nil {
			t.Fatal(err)
		}
		if f.Status != StatusErrorsDetected || f.MatchCount != 42 {
			t.Fatalf("got %+v", f)
		}
		if s := f.Sentence("payments-prod"); !strings.Contains(s, "42 matching entries") {
			t.Fatalf("sentence = %q", s)
		}
		if _, err := DecodeFinding(SchemaLogSummaryV1, []byte(`{"status":"errors_detected","raw":"secret"}`), 512); err == nil {
			t.Fatal("expected extra field refusal")
		}
	})

	t.Run("plan-summary-v1", func(t *testing.T) {
		f, err := DecodeFinding(SchemaPlanSummaryV1, []byte(`{"status":"changes_planned","add":2,"change":1,"destroy":1}`), 512)
		if err != nil {
			t.Fatal(err)
		}
		if !f.Destructive || f.Add != 2 || f.Change != 1 || f.Destroy != 1 {
			t.Fatalf("got %+v", f)
		}
		if s := f.Sentence("payments-prod"); !strings.Contains(s, "+2 ~1 -1") || !strings.Contains(s, "destructive") {
			t.Fatalf("sentence = %q", s)
		}
		if _, err := DecodeFinding(SchemaPlanSummaryV1, []byte(`{"status":"changes_planned","destroy":-1}`), 512); err == nil {
			t.Fatal("expected negative count refusal")
		}
	})

	t.Run("test-summary-v1", func(t *testing.T) {
		f, err := DecodeFinding(SchemaTestSummaryV1, []byte(`{"status":"passed","passed":18,"failed":0,"skipped":2}`), 512)
		if err != nil {
			t.Fatal(err)
		}
		if f.Passed != 18 || f.Skipped != 2 {
			t.Fatalf("got %+v", f)
		}
		if s := f.Sentence("payments-staging"); !strings.Contains(s, "18 passed, 2 skipped") {
			t.Fatalf("sentence = %q", s)
		}
	})
}
