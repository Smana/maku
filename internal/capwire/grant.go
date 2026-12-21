// SPDX-License-Identifier: Apache-2.0

package capwire

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Grant is an eligible, bounded capability authorization resolved by the factory before
// persistence in the broker ledger.
type Grant struct {
	Scope          Scope             `json:"scope"`
	Requester      Subject           `json:"requester"`
	Inputs         map[string]string `json:"inputs,omitempty"`
	ScopeDigest    string            `json:"scopeDigest"`
	InputDigest    string            `json:"inputDigest"`
	Approval       string            `json:"approval"`
	ReviewGroups   []string          `json:"reviewGroups,omitempty"`
	Output         string            `json:"output"`
	MaxDuration    time.Duration     `json:"maxDuration"`
	MaxCalls       int               `json:"maxCalls"`
	MaxConcurrent  int               `json:"maxConcurrent"`
	MaxResultBytes int               `json:"maxResultBytes"`
	ExpiresAt      time.Time         `json:"expiresAt"`
}

// InputDigest hashes the canonical scope and sorted key-value inputs with SHA-256.
func InputDigest(s Scope, inputs map[string]string) string {
	type kv struct {
		K string `json:"k"`
		V string `json:"v"`
	}
	keys := make([]string, 0, len(inputs))
	for k := range inputs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	pairs := make([]kv, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, kv{K: k, V: inputs[k]})
	}
	norm := s
	norm.Repository = strings.ToLower(s.Repository)
	payload := struct {
		Scope  Scope `json:"scope"`
		Inputs []kv  `json:"inputs"`
	}{
		Scope:  norm,
		Inputs: pairs,
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}
