// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
)

// The error codes MCP 2026-07-28 reserves for a request's envelope.
const (
	HeaderMismatch             = -32020
	UnsupportedProtocolVersion = -32022
)

// The headers a per-request request mirrors its body into.
const (
	headerVersion = "MCP-Protocol-Version"
	headerMethod  = "Mcp-Method"
	headerName    = "Mcp-Name"
)

// maxEchoedVersion bounds the requested version an error echoes back.
const maxEchoedVersion = 32

// Envelope is one request's protocol envelope, as Classify read it.
type Envelope struct {
	Generation Generation
	// Version is the revision the request runs under: _meta's on a Modern request, the header's
	// (or "" before initialize answered) on a Legacy one.
	Version string
	Meta    Meta
}

// Supported is every version a server serves, newest first: modern, then legacy from its newest.
// legacy is given oldest first.
func Supported(legacy, modern []string) []string {
	out := slices.Clone(modern)
	for i := len(legacy) - 1; i >= 0; i-- {
		out = append(out, legacy[i])
	}
	return out
}

// Classify decides req's generation, per request, and checks its envelope. A request is Modern
// when its _meta names a protocol version, or when its MCP-Protocol-Version header is not one of
// the legacy revisions; otherwise it is Legacy and nothing more is asked of it. A Modern request
// must name a served version, mirror it in MCP-Protocol-Version, carry clientCapabilities, and
// mirror its method in Mcp-Method and, on tools/call, prompts/get and resources/read, its name or
// uri in Mcp-Name. A refusal comes with its HTTP status (400) and its error: HeaderMismatch,
// UnsupportedProtocolVersion with the supported list and the requested version, or InvalidParams
// for a missing _meta member. legacy is oldest first.
func Classify(h http.Header, req Request, legacy, modern []string) (Envelope, int, *Error) {
	meta := ReadMeta(req)
	hdr := strings.TrimSpace(h.Get(headerVersion))
	if meta.ProtocolVersion == "" && (hdr == "" || slices.Contains(legacy, hdr)) {
		return Envelope{Generation: Legacy, Version: hdr, Meta: meta}, http.StatusOK, nil
	}
	env := Envelope{Generation: Modern, Version: meta.ProtocolVersion, Meta: meta}
	refuse := func(code int, msg string, data any) (Envelope, int, *Error) {
		return env, http.StatusBadRequest, &Error{Code: code, Message: msg, Data: data}
	}
	unsupported := func(v string) (Envelope, int, *Error) {
		if len(v) > maxEchoedVersion {
			v = v[:maxEchoedVersion]
		}
		return refuse(UnsupportedProtocolVersion, "Unsupported protocol version",
			map[string]any{"supported": Supported(legacy, modern), "requested": v})
	}
	switch {
	case meta.ProtocolVersion == "" && !slices.Contains(modern, hdr):
		return unsupported(hdr)
	case meta.ProtocolVersion == "":
		return refuse(InvalidParams, "params._meta lacks "+MetaProtocolVersion, nil)
	case hdr != meta.ProtocolVersion:
		return refuse(HeaderMismatch, "Header mismatch: "+headerVersion+" does not match "+MetaProtocolVersion, nil)
	case !slices.Contains(modern, meta.ProtocolVersion):
		return unsupported(meta.ProtocolVersion)
	case !meta.Capabilities:
		return refuse(InvalidParams, "params._meta lacks "+MetaClientCapabilities, nil)
	case strings.TrimSpace(h.Get(headerMethod)) != req.Method:
		return refuse(HeaderMismatch, "Header mismatch: "+headerMethod+" does not match the request's method", nil)
	}
	if want, mirrored := mirroredName(req); mirrored {
		if got, ok := headerValue(h.Get(headerName)); !ok || got != want {
			return refuse(HeaderMismatch, "Header mismatch: "+headerName+" does not match the request's name", nil)
		}
	}
	return env, http.StatusOK, nil
}

// mirroredName is the body value Mcp-Name mirrors, for the three methods that have one.
func mirroredName(req Request) (string, bool) {
	var p struct {
		Name string `json:"name"`
		URI  string `json:"uri"`
	}
	switch req.Method {
	case "tools/call", "prompts/get":
		_ = json.Unmarshal(req.Params, &p)
		return p.Name, true
	case "resources/read":
		_ = json.Unmarshal(req.Params, &p)
		return p.URI, true
	}
	return "", false
}

// headerValue is a mirrored header's value as the body spells it: surrounding whitespace dropped,
// and the =?base64?…?= form decoded. false: the encoded form does not decode to UTF-8.
func headerValue(v string) (string, bool) {
	v = strings.TrimSpace(v)
	enc, ok := strings.CutPrefix(v, "=?base64?")
	if !ok {
		return v, true
	}
	if enc, ok = strings.CutSuffix(enc, "?="); !ok {
		return v, true
	}
	b, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || !utf8.Valid(b) {
		return "", false
	}
	return string(b), true
}
