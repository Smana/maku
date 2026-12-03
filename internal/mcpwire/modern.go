// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/json"
	"maps"
	"net/http"
)

// ListTTLMs is how long a client may keep a list result, in milliseconds: a caller's list changes
// only with the broker's configuration or the caller's standing.
const ListTTLMs = 60000

// modernWriter marks a response as a per-request (2026-07-28) request's: Write stamps its results.
type modernWriter struct{ http.ResponseWriter }

// Unwrap lets an http.ResponseController reach the writer underneath.
func (m modernWriter) Unwrap() http.ResponseWriter { return m.ResponseWriter }

// ModernWriter wraps w for a request Classify found Modern: every result Write sends through it
// carries resultType, and a list WriteList sends carries its caching hints. The handler that answers
// writes as it always did.
func ModernWriter(w http.ResponseWriter) http.ResponseWriter { return modernWriter{w} }

// IsModern reports whether w was wrapped by ModernWriter.
func IsModern(w http.ResponseWriter) bool {
	_, ok := w.(modernWriter)
	return ok
}

// complete is result with resultType "complete", for a JSON object that names none; anything
// else (an array, a value that does not marshal) is returned as it is.
func complete(result any) any {
	b, err := json.Marshal(result)
	if err != nil {
		return result
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(b, &obj) != nil || obj == nil {
		return result
	}
	if _, named := obj["resultType"]; !named {
		obj["resultType"] = json.RawMessage(`"complete"`)
	}
	return obj
}

// WriteList is Write for a cacheable result (server/discover and the list methods): through a
// Modern writer it carries ttlMs and cacheScope "private", since a list depends on the caller.
func WriteList(w http.ResponseWriter, id json.RawMessage, result map[string]any) {
	if IsModern(w) {
		result = maps.Clone(result)
		result["ttlMs"] = ListTTLMs
		result["cacheScope"] = "private"
	}
	Write(w, id, result, nil)
}
