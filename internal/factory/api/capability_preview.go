// SPDX-License-Identifier: Apache-2.0

package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/Smana/maku/internal/capwire"
)

const (
	previewVersion = "cap-preview/v1"
	previewTTL     = 5 * time.Minute
)

type previewPayload struct {
	Version     string `json:"v"`
	Kind        string `json:"kind"`
	Issuer      string `json:"issuer"`
	Sub         string `json:"sub"`
	RequestID   string `json:"requestID"`
	Repository  string `json:"repository"`
	Task        string `json:"task"`
	TaskUID     string `json:"taskUID"`
	Room        string `json:"room"`
	RoomUID     string `json:"roomUID"`
	BindingID   string `json:"bindingID"`
	GrantID     string `json:"grantID"`
	GrantVer    int    `json:"grantVersion"`
	ScopeDigest string `json:"scopeDigest"`
	InputDigest string `json:"inputDigest"`
	Audience    string `json:"audience"`
	ExpiresAt   int64  `json:"expiresAt"`
}

func newPreviewRequestID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "req_" + hex.EncodeToString(b[:]), nil
}

// signCapabilityPreview creates a versioned HMAC-SHA256 signature binding one human web action to
// its exact actor, single-use request ID, task/room UIDs, grant ID/version, digests, and expiry.
func signCapabilityPreview(key []byte, a capwire.Action, issuer, sub string, scope capwire.Scope, scopeDigest, inputDigest string) string {
	p := previewPayload{
		Version:     previewVersion,
		Kind:        a.Kind,
		Issuer:      issuer,
		Sub:         sub,
		RequestID:   a.RequestID,
		Repository:  scope.Repository,
		Task:        scope.Task,
		TaskUID:     scope.TaskUID,
		Room:        scope.Room,
		RoomUID:     scope.RoomUID,
		BindingID:   scope.BindingID,
		GrantID:     a.GrantID,
		GrantVer:    a.Version,
		ScopeDigest: scopeDigest,
		InputDigest: inputDigest,
		Audience:    scope.Audience,
		ExpiresAt:   a.ExpiresAt.UTC().Unix(),
	}
	raw, _ := json.Marshal(p)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyCapabilityPreview(key []byte, a capwire.Action, issuer, sub string, scope capwire.Scope, scopeDigest, inputDigest string, now time.Time) bool {
	if len(key) == 0 || a.Proof == "" || a.RequestID == "" {
		return false
	}
	if a.ExpiresAt.IsZero() || !a.ExpiresAt.After(now.UTC()) {
		return false
	}
	want := signCapabilityPreview(key, a, issuer, sub, scope, scopeDigest, inputDigest)
	gotBytes, err := hex.DecodeString(a.Proof)
	if err != nil {
		return false
	}
	wantBytes, _ := hex.DecodeString(want)
	return hmac.Equal(gotBytes, wantBytes)
}
