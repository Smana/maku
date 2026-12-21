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
	Schema   string `json:"schema"`
	Status   string `json:"status"`
	RawBytes []byte `json:"rawBytes,omitempty"`
	Digest   string `json:"digest"`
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
	if schema != SchemaHealthStatusV1 {
		return Finding{}, fmt.Errorf("capwire: unknown finding schema %q", schema)
	}

	status, err := decodeSingleStatusObject(raw)
	if err != nil {
		return Finding{}, err
	}
	switch status {
	case StatusNormal, StatusAboveThreshold, StatusNoData:
	default:
		return Finding{}, fmt.Errorf("capwire: invalid %s status %q", schema, status)
	}

	cp := bytes.Clone(raw)
	return Finding{
		Schema:   schema,
		Status:   status,
		RawBytes: cp,
		Digest:   FindingDigest(cp),
	}, nil
}

// decodeSingleStatusObject reads a strict JSON object with exactly one "status" string field,
// rejecting duplicate keys, extra keys, non-string values, and any trailing JSON tokens.
func decodeSingleStatusObject(raw []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return "", fmt.Errorf("capwire: invalid JSON finding: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return "", errors.New("capwire: finding must be a JSON object")
	}

	seenStatus := false
	var status string
	for dec.More() {
		ktok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("capwire: invalid JSON key: %w", err)
		}
		key, ok := ktok.(string)
		if !ok {
			return "", errors.New("capwire: expected string key")
		}
		if key != "status" {
			return "", fmt.Errorf("capwire: unexpected finding field %q", key)
		}
		if seenStatus {
			return "", errors.New("capwire: duplicate status field in finding")
		}
		seenStatus = true
		vtok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("capwire: invalid status value: %w", err)
		}
		val, ok := vtok.(string)
		if !ok {
			return "", errors.New("capwire: status value must be a string")
		}
		status = val
	}

	end, err := dec.Token()
	if err != nil {
		return "", fmt.Errorf("capwire: unterminated finding object: %w", err)
	}
	if d, ok := end.(json.Delim); !ok || d != '}' {
		return "", errors.New("capwire: expected closing brace")
	}
	if !seenStatus {
		return "", errors.New("capwire: missing status field")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return "", errors.New("capwire: trailing JSON after finding object")
	}
	return status, nil
}

// Sentence renders the fixed, secret-free human sentence published to the room for a validated
// finding on targetLabel.
func (f Finding) Sentence(targetLabel string) string {
	if f.Schema == SchemaHealthStatusV1 {
		switch f.Status {
		case StatusNormal:
			return fmt.Sprintf("%s: database connections are within the configured threshold.", targetLabel)
		case StatusAboveThreshold:
			return fmt.Sprintf("%s: database connections are above the configured threshold.", targetLabel)
		case StatusNoData:
			return fmt.Sprintf("%s: no complete database connection metric was available for the latest minute.", targetLabel)
		}
	}
	return fmt.Sprintf("%s: capability check completed with status %s.", targetLabel, f.Status)
}
