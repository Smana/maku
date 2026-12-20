// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/mcp"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/runrequest"
)

const (
	mcpAddr = ":8090"
	// mcpCallTimeout bounds one tool call, the store read or append and the
	// redaction included; its context ends with it.
	mcpCallTimeout = 15 * time.Second
	mcpDrain       = 10 * time.Second
)

// mcpKey is the key the MCPRoute injects (ruling P13). Unset, :8090 refuses
// every call rather than admit one that sends no key.
func mcpKey(getenv func(string) string) string {
	return strings.TrimSpace(getenv("ROOMS_MCP_KEY"))
}

// subPatterns are every run issuer's subject pattern: the router verified the
// run's token, and any issuer's run may call its tools (review M2).
func subPatterns(issuers []config.IssuerConfig) []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, len(issuers))
	for _, is := range issuers {
		out = append(out, regexp.MustCompile(is.SubPattern)) // config.Validate compiled it
	}
	return out
}

// roomMCP is the :8090 room tools server over the broker's parts (§3): the run
// comes from the router's verified subject, matched by a run issuer's pattern.
func roomMCP(key string, patterns []*regexp.Regexp, roomLog mcp.Log, red mcp.Redactor, runs mcp.Runs,
	m *metrics.Set, log *slog.Logger,
) *mcp.Server {
	return &mcp.Server{Key: func() string { return key }, Runs: runs, SubPatterns: patterns,
		Tools: roomTools(roomLog, red, nil),
		OnReject: func(ctx context.Context, reason string) {
			m.Rejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
		},
		Logger: log, Now: time.Now}
}

// roomTools are :8090's tools: the room tools, then the safe-output tools, gated per run (HR14),
// so a run whose claim names no enforced type lists exactly the room tools. The store keeps push
// bundles and reads output answers (HR22, HR27); output_push is served only to a repository
// roomTools.pushRepositories names (stage H3), and only to a run whose claim names push.
func roomTools(roomLog mcp.Log, red mcp.Redactor, push []string) []mcp.Tool {
	out := mcp.OutputConfig{PushRepositories: push}
	if b, ok := roomLog.(mcp.BundleStore); ok {
		out.Bundles = b
	}
	if a, ok := roomLog.(mcp.OutputAnswers); ok {
		out.Answers = a
	}
	tools := append(mcp.RoomTools(roomLog, red, time.Now), mcp.OutputTools(roomLog, red, time.Now, out)...)
	if im, ok := roomLog.(mcp.RequestImages); ok { // the request's images (v5 Q16 B3)
		tools = append(tools, mcp.ImageTools(im)...)
	}
	return tools
}

// roomToolsServer is :8090's handler under roomTools.auth. key (the default) is the router's injected
// ROOMS_MCP_KEY and verified subject over every run issuer's pattern, as every deployment has it.
// tokenreview and jwks never read the key: the run's own bearer token for the room tools audience
// names the subject, matched by the matching run issuers' patterns alone.
func roomToolsServer(cfg config.Config, a auth, getenv func(string) string, roomLog mcp.Log, red mcp.Redactor, runs mcp.Runs,
	m *metrics.Set, log *slog.Logger,
) *mcp.Server {
	var s *mcp.Server
	switch cfg.RoomToolsAuth() {
	case config.RoomToolsAuthTokenReview:
		log.Info(":8090 verifies each run's own token (roomTools.auth tokenreview): ROOMS_MCP_KEY is not read")
		s = roomMCP("", a.roomPatterns, roomLog, red, runs, m, log)
		s.Tokens = a.roomTokens
	case config.RoomToolsAuthJWKS:
		log.Info(":8090 verifies each run's own token offline via JWKS (roomTools.auth jwks): ROOMS_MCP_KEY is not read")
		s = roomMCP("", a.roomPatterns, roomLog, red, runs, m, log)
		s.Tokens = a.roomTokens
	default:
		key := mcpKey(getenv)
		if key == "" {
			log.Warn("ROOMS_MCP_KEY is not set: :8090 refuses every room tool call")
		}
		s = roomMCP(key, subPatterns(cfg.RunIssuers), roomLog, red, runs, m, log)
	}
	if push := cfg.PushRepositories(); len(push) > 0 { // the broker's own gate on output_push
		s.Tools = roomTools(roomLog, red, push)
	}
	s.Tools = append(s.Tools, forgeReadTools(cfg, roomLog)...)
	s.Tools = append(s.Tools, knowledgeTools(cfg, m)...)
	if st, ok := roomLog.(mcp.SkillStore); ok { // run skills: served to a run the factory pinned skills for
		s.Tools = append(s.Tools, mcp.SkillTools(st, roomLog, time.Now, m.SkillLoad, log)...)
	}
	return s
}

// knowledgeTools are kb_search and kb_get forwarded to roomTools.knowledge.url (EX11), counted on
// rooms_knowledge_calls_total; none while it is unset.
func knowledgeTools(cfg config.Config, m *metrics.Set) []mcp.Tool {
	k := cfg.Knowledge()
	if k.URL == "" {
		return nil
	}
	return mcp.KnowledgeTools(mcp.KnowledgeConfig{URL: k.URL, Tools: k.Tools, Roles: k.Roles, Timeout: k.Timeout.Duration, MaxBytes: k.MaxBytes},
		httpx.New(k.Timeout.Duration, nil), m.KnowledgeCall)
}

// forgeReadTools is forge_read while roomTools.forgeReadTokenFile is set (hardening H4, HR35): read
// and filtered by the factory, posted with the broker's projected token; none otherwise.
func forgeReadTools(cfg config.Config, roomLog mcp.Log) []mcp.Tool {
	tok := cfg.ForgeReadTokenFile()
	if tok == "" {
		return nil
	}
	f := runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}
	return []mcp.Tool{mcp.ForgeReadTool(mcp.ForgeClient{FactoryURL: cfg.FactoryURL, TokenFile: tok, HTTP: f.HTTPClient}, roomLog, time.Now)}
}

// mcpServer bounds :8090. Nothing on it streams, so WriteTimeout is set, and
// each call's context ends at callTimeout (mcpCallTimeout in the broker).
func mcpServer(h http.Handler, callTimeout time.Duration, log *slog.Logger) *http.Server {
	timed := http.TimeoutHandler(h, callTimeout, `{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"timed out"}}`)
	mux := http.NewServeMux()
	mux.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// TimeoutHandler writes its 503 on w as is: this is its Content-Type (review M3).
		w.Header().Set("Content-Type", "application/json")
		timed.ServeHTTP(w, r)
	}))
	return &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: callTimeout + 5*time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn)}
}
