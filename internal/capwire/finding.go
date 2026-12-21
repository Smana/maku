// SPDX-License-Identifier: Apache-2.0

package capwire

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// Finding is a validated, bounded, secret-free finding returned by a capability provider.
type Finding struct {
	Schema      string `json:"schema"`
	Status      string `json:"status"`
	MatchCount  int    `json:"matchCount,omitempty"`
	Add         int    `json:"add,omitempty"`
	Change      int    `json:"change,omitempty"`
	Destroy     int    `json:"destroy,omitempty"`
	Destructive bool   `json:"destructive,omitempty"`
	Passed      int    `json:"passed,omitempty"`
	Failed      int    `json:"failed,omitempty"`
	Skipped     int    `json:"skipped,omitempty"`
	RawBytes    []byte `json:"rawBytes,omitempty"`
	Digest      string `json:"digest"`
}

// FindingDigest returns the lowercase sha256:<hex> digest over the exact raw UTF-8 bytes.
func FindingDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// DecodeFinding validates raw against schema and limit BEFORE parsing, refusing invalid UTF-8,
// oversized payloads, duplicate keys, extra fields, trailing JSON values, and unknown enum values.
// RawBytes preserves raw verbatim so the factory forwards identical bytes to the broker.
func DecodeFinding(schema string, raw []byte, limit int) (Finding, error) {
	if limit <= 0 || limit > CeilingMaxResultBytes {
		return Finding{}, fmt.Errorf("capwire: invalid result byte limit %d", limit)
	}
	if len(raw) == 0 {
		return Finding{}, errors.New("capwire: finding is empty")
	}
	if len(raw) > limit {
		return Finding{}, fmt.Errorf("capwire: finding is %d bytes, limit is %d", len(raw), limit)
	}
	if !utf8.Valid(raw) {
		return Finding{}, errors.New("capwire: finding is not valid UTF-8")
	}

	fields, err := decodeStrictFlatObject(raw)
	if err != nil {
		return Finding{}, err
	}
	cp := bytes.Clone(raw)
	out := Finding{
		Schema:   schema,
		RawBytes: cp,
		Digest:   FindingDigest(cp),
	}

	switch schema {
	case SchemaHealthStatusV1:
		if len(fields) != 1 {
			return Finding{}, errors.New("capwire: health-status-v1 must contain only status")
		}
		status, ok := fields["status"].(string)
		if !ok {
			return Finding{}, errors.New("capwire: health-status-v1 status must be a string")
		}
		switch status {
		case StatusNormal, StatusAboveThreshold, StatusNoData:
			out.Status = status
		default:
			return Finding{}, fmt.Errorf("capwire: invalid %s status %q", schema, status)
		}

	case SchemaLogSummaryV1:
		for k := range fields {
			if k != "status" && k != "matchCount" {
				return Finding{}, fmt.Errorf("capwire: unexpected %s field %q", schema, k)
			}
		}
		status, ok := fields["status"].(string)
		if !ok {
			return Finding{}, errors.New("capwire: log-summary-v1 status must be a string")
		}
		switch status {
		case StatusNormal, StatusErrorsDetected, StatusNoData:
			out.Status = status
		default:
			return Finding{}, fmt.Errorf("capwire: invalid %s status %q", schema, status)
		}
		if v, exists := fields["matchCount"]; exists {
			n, ok := nonNegInt(v)
			if !ok {
				return Finding{}, errors.New("capwire: log-summary-v1 matchCount must be a non-negative integer")
			}
			out.MatchCount = n
		}

	case SchemaPlanSummaryV1:
		for k := range fields {
			if k != "status" && k != "add" && k != "change" && k != "destroy" && k != "destructive" {
				return Finding{}, fmt.Errorf("capwire: unexpected %s field %q", schema, k)
			}
		}
		status, ok := fields["status"].(string)
		if !ok {
			return Finding{}, errors.New("capwire: plan-summary-v1 status must be a string")
		}
		switch status {
		case StatusNoChanges, StatusChangesPlanned, StatusError:
			out.Status = status
		default:
			return Finding{}, fmt.Errorf("capwire: invalid %s status %q", schema, status)
		}
		for _, pair := range []struct {
			key string
			dst *int
		}{{"add", &out.Add}, {"change", &out.Change}, {"destroy", &out.Destroy}} {
			if v, exists := fields[pair.key]; exists {
				n, ok := nonNegInt(v)
				if !ok {
					return Finding{}, fmt.Errorf("capwire: plan-summary-v1 %s must be a non-negative integer", pair.key)
				}
				*pair.dst = n
			}
		}
		if v, exists := fields["destructive"]; exists {
			b, ok := v.(bool)
			if !ok {
				return Finding{}, errors.New("capwire: plan-summary-v1 destructive must be a boolean")
			}
			out.Destructive = b
		}
		if out.Destroy > 0 {
			out.Destructive = true
		}

	case SchemaTestSummaryV1:
		for k := range fields {
			if k != "status" && k != "passed" && k != "failed" && k != "skipped" {
				return Finding{}, fmt.Errorf("capwire: unexpected %s field %q", schema, k)
			}
		}
		status, ok := fields["status"].(string)
		if !ok {
			return Finding{}, errors.New("capwire: test-summary-v1 status must be a string")
		}
		switch status {
		case StatusPassed, StatusFailed, StatusErrored:
			out.Status = status
		default:
			return Finding{}, fmt.Errorf("capwire: invalid %s status %q", schema, status)
		}
		for _, pair := range []struct {
			key string
			dst *int
		}{{"passed", &out.Passed}, {"failed", &out.Failed}, {"skipped", &out.Skipped}} {
			if v, exists := fields[pair.key]; exists {
				n, ok := nonNegInt(v)
				if !ok {
					return Finding{}, fmt.Errorf("capwire: test-summary-v1 %s must be a non-negative integer", pair.key)
				}
				*pair.dst = n
			}
		}

	default:
		return Finding{}, fmt.Errorf("capwire: unknown finding schema %q", schema)
	}

	return out, nil
}

func nonNegInt(v any) (int, bool) {
	num, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	n, err := num.Int64()
	if err != nil || n < 0 || n > 1_000_000 {
		return 0, false
	}
	return int(n), true
}

// decodeStrictFlatObject reads one flat JSON object with scalar values (string, number, bool),
// rejecting duplicate keys, nested objects/arrays, null values, and trailing JSON tokens.
func decodeStrictFlatObject(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("capwire: invalid JSON finding: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, errors.New("capwire: finding must be a JSON object")
	}

	out := map[string]any{}
	for dec.More() {
		ktok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("capwire: invalid JSON key: %w", err)
		}
		key, ok := ktok.(string)
		if !ok {
			return nil, errors.New("capwire: expected string key")
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("capwire: duplicate field %q in finding", key)
		}
		vtok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("capwire: invalid value for %q: %w", key, err)
		}
		switch vtok.(type) {
		case string, json.Number, bool:
			out[key] = vtok
		default:
			return nil, fmt.Errorf("capwire: field %q must be a scalar value", key)
		}
	}

	end, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("capwire: unterminated finding object: %w", err)
	}
	if d, ok := end.(json.Delim); !ok || d != '}' {
		return nil, errors.New("capwire: expected closing brace")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("capwire: trailing JSON after finding object")
	}
	return out, nil
}

// Sentence renders the fixed, secret-free human sentence published to the room for a validated
// finding on targetLabel.
func (f Finding) Sentence(targetLabel string) string {
	switch f.Schema {
	case SchemaHealthStatusV1:
		switch f.Status {
		case StatusNormal:
			return fmt.Sprintf("%s: database connections are within the configured threshold.", targetLabel)
		case StatusAboveThreshold:
			return fmt.Sprintf("%s: database connections are above the configured threshold.", targetLabel)
		case StatusNoData:
			return fmt.Sprintf("%s: no complete database connection metric was available for the latest minute.", targetLabel)
		}
	case SchemaLogSummaryV1:
		switch f.Status {
		case StatusNormal:
			return fmt.Sprintf("%s: no error spike detected in application logs.", targetLabel)
		case StatusErrorsDetected:
			return fmt.Sprintf("%s: application log errors detected (%d matching entries).", targetLabel, f.MatchCount)
		case StatusNoData:
			return fmt.Sprintf("%s: no application log entries were available for the window.", targetLabel)
		}
	case SchemaPlanSummaryV1:
		switch f.Status {
		case StatusNoChanges:
			return fmt.Sprintf("%s: infrastructure plan shows no changes.", targetLabel)
		case StatusChangesPlanned:
			if f.Destructive {
				return fmt.Sprintf("%s: infrastructure plan proposes +%d ~%d -%d (includes destructive changes).", targetLabel, f.Add, f.Change, f.Destroy)
			}
			return fmt.Sprintf("%s: infrastructure plan proposes +%d ~%d -%d.", targetLabel, f.Add, f.Change, f.Destroy)
		case StatusError:
			return fmt.Sprintf("%s: infrastructure plan failed to complete.", targetLabel)
		}
	case SchemaTestSummaryV1:
		switch f.Status {
		case StatusPassed:
			return fmt.Sprintf("%s: integration tests passed (%d passed, %d skipped).", targetLabel, f.Passed, f.Skipped)
		case StatusFailed:
			return fmt.Sprintf("%s: integration tests failed (%d passed, %d failed, %d skipped).", targetLabel, f.Passed, f.Failed, f.Skipped)
		case StatusErrored:
			return fmt.Sprintf("%s: integration tests errored before completion.", targetLabel)
		}
	}
	return fmt.Sprintf("%s: capability check completed with status %s.", targetLabel, f.Status)
}
