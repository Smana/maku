// SPDX-License-Identifier: Apache-2.0

package mcpwire

import "encoding/json"

// The _meta keys a request may carry: the per-request ones of MCP 2026-07-28, and the W3C trace
// context keys MCP reserves for OpenTelemetry propagation.
const (
	MetaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	MetaClientInfo         = "io.modelcontextprotocol/clientInfo"
	MetaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	MetaServerInfo         = "io.modelcontextprotocol/serverInfo"
	MetaTraceparent        = "traceparent"
	MetaTracestate         = "tracestate"
)

// Generation is how a request declares its protocol, decided per request: Legacy for the
// initialize-based revisions, which carry no version of their own, and Modern for a request that
// names its version in _meta (2026-07-28 and later).
type Generation string

// The two generations, in the specification's own terms.
const (
	Legacy Generation = "legacy"
	Modern Generation = "modern"
)

// traceparentLen is a version-00 W3C traceparent; maxTracestate is the least a vendor must keep.
const (
	traceparentLen = 55
	maxTracestate  = 512
)

// Meta is what one request says about itself. Every field is the caller's own text: map it before
// it reaches a label, a span or a log.
type Meta struct {
	// ProtocolVersion is _meta's per-request version; "" on a legacy request.
	ProtocolVersion string
	// ClientName is _meta's clientInfo.name, else initialize's params.clientInfo.name.
	ClientName string
	// Capabilities reports that _meta carries clientCapabilities as an object, which every
	// per-request request must.
	Capabilities bool
	// Traceparent and Tracestate are _meta's W3C trace context; a malformed pair is dropped.
	Traceparent, Tracestate string
}

// Generation is Modern when the request named its protocol version, else Legacy.
func (m Meta) Generation() Generation {
	if m.ProtocolVersion != "" {
		return Modern
	}
	return Legacy
}

// ReadMeta reads req's params._meta, and initialize's clientInfo. Params that are absent, null or
// no object read as the zero Meta: the method's own handler refuses them, not this.
func ReadMeta(req Request) Meta {
	var p struct {
		Meta       map[string]json.RawMessage `json:"_meta"`
		ClientInfo struct {
			Name string `json:"name"`
		} `json:"clientInfo"`
	}
	if len(req.Params) == 0 || json.Unmarshal(req.Params, &p) != nil {
		return Meta{}
	}
	str := func(key string) string {
		var s string
		_ = json.Unmarshal(p.Meta[key], &s) // absent or no string: ""
		return s
	}
	var m Meta
	if req.Method == "initialize" {
		m.ClientName = p.ClientInfo.Name
	}
	var ci struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(p.Meta[MetaClientInfo], &ci) == nil && ci.Name != "" {
		m.ClientName = ci.Name
	}
	var caps map[string]json.RawMessage
	m.Capabilities = json.Unmarshal(p.Meta[MetaClientCapabilities], &caps) == nil && caps != nil
	m.ProtocolVersion = str(MetaProtocolVersion)
	if tp := str(MetaTraceparent); len(tp) == traceparentLen {
		m.Traceparent = tp
		if ts := str(MetaTracestate); len(ts) <= maxTracestate {
			m.Tracestate = ts
		}
	}
	return m
}
