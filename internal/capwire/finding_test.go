// SPDX-License-Identifier: Apache-2.0

package capwire

import (
	"bytes"
	"strings"
	"testing"
)

func TestFindingBytes(t *testing.T) {
	t.Run("accepts valid enum with preserved whitespace", func(t *testing.T) {
		for _, status := range []string{StatusNormal, StatusAboveThreshold, StatusNoData} {
			raw := []byte("  { \"status\" : \"" + status + "\" }\n")
			got, err := DecodeFinding(SchemaHealthStatusV1, raw, 256)
			if err != nil {
				t.Fatalf("DecodeFinding(%q) error = %v", status, err)
			}
			if got.Status != status {
				t.Fatalf("Status = %q, want %q", got.Status, status)
			}
			if !bytes.Equal(got.RawBytes, raw) {
				t.Fatalf("RawBytes mutated: got %q, want %q", got.RawBytes, raw)
			}
			if got.Digest != FindingDigest(raw) {
				t.Fatalf("Digest = %q, want %q", got.Digest, FindingDigest(raw))
			}
		}
	})

	cases := map[string]struct {
		schema string
		raw    []byte
		limit  int
	}{
		"empty":                    {SchemaHealthStatusV1, nil, 256},
		"invalid utf8":             {SchemaHealthStatusV1, []byte{0xff, 0xfe}, 256},
		"duplicate status key":     {SchemaHealthStatusV1, []byte(`{"status":"normal","status":"above_threshold"}`), 256},
		"extra field":              {SchemaHealthStatusV1, []byte(`{"status":"normal","connections":99}`), 256},
		"wrong case key":           {SchemaHealthStatusV1, []byte(`{"Status":"normal"}`), 256},
		"non-string status":        {SchemaHealthStatusV1, []byte(`{"status":123}`), 256},
		"unknown status enum":      {SchemaHealthStatusV1, []byte(`{"status":"critical"}`), 256},
		"trailing json value":      {SchemaHealthStatusV1, []byte(`{"status":"normal"}{"status":"normal"}`), 256},
		"array instead of object":  {SchemaHealthStatusV1, []byte(`["normal"]`), 256},
		"missing status field":     {SchemaHealthStatusV1, []byte(`{}`), 256},
		"unknown schema":           {"custom-v1", []byte(`{"status":"normal"}`), 256},
		"padded 257 bytes refused": {SchemaHealthStatusV1, []byte(`{"status":"normal"}` + strings.Repeat(" ", 238)), 256},
		"zero limit":               {SchemaHealthStatusV1, []byte(`{"status":"normal"}`), 0},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeFinding(tc.schema, tc.raw, tc.limit); err == nil {
				t.Fatalf("DecodeFinding(%q) succeeded, want error", string(tc.raw))
			}
		})
	}
}

func TestFindingSentence(t *testing.T) {
	f, err := DecodeFinding(SchemaHealthStatusV1, []byte(`{"status":"above_threshold"}`), 256)
	if err != nil {
		t.Fatal(err)
	}
	got := f.Sentence("payments-prod")
	if !strings.Contains(got, "payments-prod") || !strings.Contains(got, "above the configured threshold") {
		t.Fatalf("Sentence = %q", got)
	}
}
