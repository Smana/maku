# Agent Substrate runtime, phase 1: identity and credentials: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Stand up the zero-credential identity and GitHub token plane for Agent Substrate across `maku-factory`, `maku-broker`, `internal/factory/meter`, and `charts/maku-gateway`, while keeping existing `pod`-mode clusters completely unchanged.

**Architecture:** Three independent, additive seams:
1. **Embedded mTLS gRPC `CredentialProvider` inside `maku-factory` (`:8083`, all replicas):** implements `substrate.credprovider.v1.CredentialProvider` using vendored Apache-2.0 proto stubs (`internal/substrateproto/credproviderv1`, zero `go.ate.dev/substrate` module dependency). Authenticates `atenet-egress` by SPIFFE client cert, binds `actor_spiffe_id` to `uri` (`ate-secret://maku-github/<runID>/(bearer|git-basic)`), validates live `AgentRun`, Atespace/dataClass match, `bound()` (Task or held API reservation), and `AnnForgeAPI`, mints via existing `minter.Minter` (`TableHR12`), caches in memory, and revokes on run end/revocation.
2. **Substrate `ActorJwt` identity in `runwatch`, `meter`, `authn`, and `maku-broker:8090`:** `runwatch.Kind` gains `SubjectMode` (`serviceaccount` | `substrate`) and `Atespaces{Public, Internal}` so `Kind.RunSubject()` extracts `<runID>` from `actor/<atespace>/<prefix><runID>` for both `meter` (`vm.go`, `vl.go`) and `mcp`. `config.IssuerConfig` gains optional `caFile` (for `ate-idp-server`'s cluster CA), `roomTools.auth` gains `"jwks"` (offline JWKS verification on `:8090` with audience `"room-tools"`), and `authn` enforces `actor/` prefix (refusing `worker-for-actor/`).
3. **Dual-identity listeners in `charts/maku-gateway`:** `runIdentity` lets `public` and `internal` listeners verify `ate-idp-server` JWKS (via `AgentgatewayBackend` + CA ConfigMap, `url`, or `inline`) with Atespace-pinned CEL (`^actor/<publicAtespace>/<prefix>[a-z2-7]{8}$` and `^actor/<internalAtespace>/<prefix>[a-z2-7]{8}$`), while the `clients` listener continues verifying Kubernetes ServiceAccount tokens for `maku-broker`.

**Tech Stack:** Go 1.27.5 (stdlib `testing`, `crypto/tls`, `google.golang.org/grpc`, `google.golang.org/protobuf v1.36.12`, controller-runtime v0.25.3 fake client), `protoc` (`protoc-gen-go`, `protoc-gen-go-grpc`), OpenTelemetry Prometheus metrics (`internal/factory/fmetrics`), Helm charts (`charts/maku-factory`, `charts/maku-gateway`, `charts/agent-factory`).

**Spec:** [`docs/superpowers/specs/2026-12-20-agent-substrate-runtime-design.md`](../specs/2026-12-20-agent-substrate-runtime-design.md), Phase 1 (Decisions 4, 7, 8; Design §3 and §4). Phases 2–4 consume the exact contract in [Cross-plan contract](#cross-plan-contract-fixed-phases-24-consume-these-names) below.

## Global Constraints

- TDD: failing test first, then the least code that passes it. Always run `go test -race -count=1`.
- stdlib `testing` only: no testify, gomock, or mockery; hand-written fakes; table-driven `t.Run`.
- `task check` must exit 0 before each PR (Docker running for store tests). Lint through `task lint`, never a bare `golangci-lint run`. Run one Go package test suite at a time on this laptop to avoid OOM.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- `log/slog` injected only; `ctx context.Context` first; errors wrapped with `%w`; injectable clock (`Now func() time.Time`); no `time.Sleep` outside tests.
- Never import `go.ate.dev/substrate` in `go.mod`: vendor only the Apache-2.0 `.proto` contract file and generate minimal Go protobuf/gRPC stubs so `maku` takes zero cloud SDK or Envoy transitive dependencies.
- `maku-factory` must never import `ateapi` or `internal/substrate` (only `internal/substrateproto/credproviderv1`).
- Metrics are created as `agent_factory_*` in Go (`internal/factory/fmetrics`) and served as `maku_factory_*` (`metrics.MakuName`); label values are closed sets (never `runID`, repository, or URI).
- Neither secret material (`opaque_bytes`, GitHub tokens) nor raw JWTs ever appear in logs, error messages, or metric labels.
- One branch and one PR per slice, in order. PR titles/descriptions and commit messages in English; Conventional Commits; **no `Co-Authored-By` trailer and no "Generated with" line**.
- Never run commands with `HOME=...` or `env -i`.

### PR slices

| PR | Branch | Tasks | Title |
|---|---|---|---|
| 1 | `feat/substrate-credprovider` | 1, 2, 3, 4 | `feat(factory): add embedded mTLS gRPC CredentialProvider for Substrate` |
| 2 | `feat/substrate-identity-and-mcp` | 5, 6, 7 | `feat(authn): support Substrate ActorJwt identity in runwatch, meter and room tools` |
| 3 | `feat/substrate-gateway-identity` | 8 | `feat(gateway): authenticate run listeners with Substrate ate-idp-server JWKS` |

All three PRs are independent on `main` (PR 2 and PR 3 have no compile-time dependency on PR 1) and preserve 100% backward compatibility when `subjectMode` and `credProvider` are unset. Each task ends in a commit; each PR ends with `task check` exit 0.

### Cross-plan contract (fixed: Phases 2–4 consume these names)

```go
// internal/substrateproto/credproviderv1 (generated from third_party/substrate/proto/credprovider/v1/credprovider.proto)
// Service: substrate.credprovider.v1.CredentialProvider
// RPC: FetchSecret(FetchSecretRequest{Uri, ActorSpiffeId}) (*FetchSecretResponse{OpaqueBytes}, error)

// internal/factory/credprovider
const (
	DefaultProviderName     = "maku-github"
	DefaultActorTrustDomain = "substrate-actor.local"
	FormatBearer            = "bearer"
	FormatGitBasic          = "git-basic"
)
// URI shape: "ate-secret://<providerName>/<runID>/<format>"
// SPIFFE ID shape: "spiffe://<actorTrustDomain>/ateom-for-actor/<atespace>/<namePrefix><runID>"

// internal/runwatch/kind.go
const (
	SubjectModeServiceAccount = "serviceaccount" // default while pod mode exists; removed in Phase 4
	SubjectModeSubstrate      = "substrate"
)
type Atespaces struct {
	Public   string `json:"public,omitempty"`   // default "maku-public"
	Internal string `json:"internal,omitempty"` // default "maku-internal"
}
// Kind gains: SubjectMode string; Atespaces Atespaces
// Kind.AtespaceFor(dataClass string) (string, bool)
// Kind.RunSubject() -> "^actor/(?:<public>|<internal>)/<namePrefix>([a-z2-7]{8})$" when SubjectMode == SubjectModeSubstrate

// internal/config/config.go
// IssuerConfig gains: CAFile string `json:"caFile,omitempty"`
// RoomToolsAuthJWKS = "jwks" (verifies Bearer ActorJwt with aud "room-tools" against runIssuers of mode "jwks")

// internal/factory/config
type CredProvider struct {
	Listen           string   `json:"listen,omitempty"`           // e.g. ":8083"; empty disables listener
	TLS              TLSFiles `json:"tls,omitzero"`               // server cert + key (reloaded via tlsreload)
	ClientCAFile     string   `json:"clientCAFile,omitempty"`     // Substrate CA for mTLS client verification
	AllowedSPIFFEIDs []string `json:"allowedSPIFFEIDs,omitempty"` // exact SAN URI allowlist (atenet-egress)
	ProviderName     string   `json:"providerName,omitempty"`     // default "maku-github"
	ActorTrustDomain string   `json:"actorTrustDomain,omitempty"` // default "substrate-actor.local"
}

// internal/factory/fmetrics
// Counter: agent_factory_cred_provider_requests_total (served as maku_factory_cred_provider_requests_total)
// Labels: format (bearer|git_basic), role (implementer|reviewer|tester|triager|unknown), result (ok|denied|not_live|scope_mismatch|error)
```

---

## Verified before planning (read at `caade330`)

| Question | Answer |
|---|---|
| `credprovider.proto` contract | `agent-substrate/substrate@v1.1.0` `api/credprovider/v1/credprovider.proto`: proto3, zero external imports; `service CredentialProvider { rpc FetchSecret(FetchSecretRequest) returns (FetchSecretResponse) {} }`; fields `string uri = 1`, `string actor_spiffe_id = 2`, `bytes opaque_bytes = 1 [debug_redact = true]`. |
| `go.mod` gRPC & protobuf state | `go.mod:38` pins `google.golang.org/protobuf v1.36.12`; `google.golang.org/grpc` is already an indirect dependency via `otlptracegrpc`. Promoting it to direct adds zero new external modules. |
| `minter.Minter` & `bound()` | `internal/factory/minter/minter.go:65-95` (`Minter.Mint(ctx, repo, role, enforced)`), `:178-190` (`Minter.Revoke(ctx, token)`), `roles.go:68-84` (`TableHR12`), `runs.go:308-334` (`RunTokens.bound` checks live Task or held ledger reservation and refuses `publisher`). |
| Factory server wiring & all-replica runnables | `internal/app/factory.go:847-980` collects `manager.Runnable`s; `apiSrv` runs on every replica (`NeedLeaderElection() bool { return false }`) with `tlsreload` (`internal/factory/api/server.go:342-355`). `mgr.GetCache()` caches `AgentRun` and `Task`; `ledgers` (`internal/app/factory.go:450`) is the uncached `client.Client` for `ledger.Held`. |
| Factory metrics registration | `internal/factory/fmetrics/fmetrics.go`: fields on `Set`, registered in `New`, nil-safe method using `oneOf` closed-label guard, tested via `rig(t, c, leader)` in `fmetrics_test.go`. |
| `runwatch.Kind` & `meter` | `internal/runwatch/kind.go:89-92` (`Kind.RunSubject()`). Consumers: `internal/factory/meter/vm.go:53` (`kind.RunSubject()`), `internal/factory/meter/vl.go:50` (`v.Kind.RunSubject()`). |
| `internal/authn` JWKS & algorithms | `internal/authn/jwt.go:64-67` already allows `RS256` and `ES256`; `:219-271` checks single exact `aud`. `internal/authn/jwks.go:75-87` uses `o.client` (default `httpx.New(jwksTimeout, nil)`), so custom root CA works via `authn.WithHTTPClient(httpx.New(jwksTimeout, roots))`. |
| `maku-broker:8090` MCP auth | `internal/app/jwks.go:118-136` builds `a.roomTokens` and `a.roomPatterns`; `internal/app/mcp.go:79-103` wires `s.Tokens = a.roomTokens` and `s.SubPatterns`; `internal/mcp/server.go:229-243` verifies `Bearer` token against `s.Tokens.Verify(ctx, raw, authn.AudienceRoomTools)` and extracts `runID` via `s.SubPatterns`. |
| `charts/maku-gateway` listeners & JWKS | `charts/maku-gateway/templates/policies-identity.yaml:6-90`: three listeners (`public`, `internal`, `clients`), `jwtAuthentication.mode: Strict`, `remote.backendRef` to `AgentgatewayBackend` `{{ $v.name }}-jwks` (when `source: apiserver`) or `remote.url` or `inline`, CEL `jwt.sub.matches(...)` and `jwt.aud.exists(...)`. |
| `charts/maku-factory` TLS & ports | `charts/maku-factory/templates/deployment.yaml:59,86,143`, `service.yaml:10`, `certificate.yaml:1-3`, `configmap.yaml:21-24`, `values.schema.json`, `tests/render.sh`. |

---

## File structure

| File | Responsibility |
|---|---|
| `third_party/substrate/proto/credprovider/v1/credprovider.proto` (create) | Vendored Apache-2.0 Substrate `v1.1.0` `CredentialProvider` contract |
| `internal/substrateproto/credproviderv1/credprovider.pb.go`, `credprovider_grpc.pb.go`, `doc.go` (create/generate) | Generated protobuf/gRPC stubs; SPDX header preserved |
| `hack/substrate-proto.sh` (create) | Reproducible stub generation & drift check |
| `internal/factory/credprovider/doc.go`, `parse.go`, `cache.go`, `server.go`, `tls.go` (create) | URI + SPIFFE parser, live-run & `bound()` verifier, token cache & revoker, mTLS gRPC server (`manager.Runnable`, all replicas) |
| `internal/factory/credprovider/*_test.go` (create) | Unit + real mTLS gRPC loopback tests (valid, cross-run theft, wrong Atespace, revoked, terminal, `AnnForgeAPI`, wrong client SPIFFE ID, cache hit & revoke) |
| `internal/factory/fmetrics/credprovider.go` (create), `fmetrics.go` (modify) | `agent_factory_cred_provider_requests_total` counter & tests |
| `internal/factory/config/credprovider.go` (create), `config.go` (modify) | `CredProvider` config struct, defaults, strict validation |
| `internal/app/factory_credprovider.go` (create), `factory.go` (modify) | Wire `credprovider.Server` into `runFactory` on every replica when `cfg.CredProvider.Listen != ""` |
| `charts/maku-factory/values.yaml`, `values.schema.json`, `templates/{configmap,deployment,service,certificate,networkpolicy}.yaml`, `tests/render.sh` (modify/create) | Expose `:8083` mTLS gRPC listener, cert/client-CA mounts, schema & render tests |
| `internal/runwatch/kind.go`, `kind_test.go` (modify) | `SubjectMode`, `Atespaces`, `AtespaceFor`, Substrate `RunSubject()` |
| `internal/factory/meter/vm_test.go`, `vl_test.go` (modify) | Verify `ar_agent` / `log.x_ar_agent` extraction with `actor/maku-(public|internal)/run-<id>` |
| `internal/authn/runs.go`, `authn_test.go` (modify) | Reject `worker-for-actor/` subjects explicitly; test ES256 Substrate `ActorJwt` verification |
| `internal/config/config.go`, `config_test.go` (modify) | `IssuerConfig.CAFile`, `RoomToolsAuthJWKS = "jwks"`, validation |
| `internal/app/jwks.go`, `mcp.go`, `jwks_test.go`, `mcp_test.go` (modify) | Load custom CA pool for `IssuerConfig.CAFile`; wire offline JWKS `roomTokens` for `roomTools.auth: jwks` |
| `charts/maku-gateway/values.yaml`, `values.schema.json`, `templates/{_helpers.tpl,policies-identity.yaml,backends-jwks.yaml}`, `tests/render.sh` (modify) | Add `runIdentity` for `public`/`internal` listeners with Atespace-pinned CEL & CA-backed `AgentgatewayBackend` |

---

## Task 1: Vendor `credprovider.proto` and generate `internal/substrateproto/credproviderv1` (PR 1)

**Files:**
- Create: `third_party/substrate/proto/credprovider/v1/credprovider.proto`
- Create: `internal/substrateproto/credproviderv1/doc.go`
- Generate: `internal/substrateproto/credproviderv1/credprovider.pb.go`, `internal/substrateproto/credproviderv1/credprovider_grpc.pb.go`
- Create: `hack/substrate-proto.sh`
- Modify: `go.mod`, `go.sum` (promote `google.golang.org/grpc` to direct)

- [ ] **Step 1: Vendor the upstream Apache-2.0 proto contract**

Copy `api/credprovider/v1/credprovider.proto` verbatim from `agent-substrate/substrate@v1.1.0` into `third_party/substrate/proto/credprovider/v1/credprovider.proto`, with a header comment noting upstream tag `v1.1.0`.

- [ ] **Step 2: Create `hack/substrate-proto.sh` and generate Go stubs**

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

protoc \
  -I third_party/substrate/proto \
  --go_out=. --go_opt=paths=source_relative \
  --go_opt=Mcredprovider/v1/credprovider.proto=github.com/Smana/maku/internal/substrateproto/credproviderv1 \
  --go-grpc_out=. --go-grpc_opt=paths=source_relative \
  --go-grpc_opt=Mcredprovider/v1/credprovider.proto=github.com/Smana/maku/internal/substrateproto/credproviderv1 \
  third_party/substrate/proto/credprovider/v1/credprovider.proto
```

Move generated files into `internal/substrateproto/credproviderv1/` (or set `--go_out=internal/substrateproto --go_opt=module=github.com/Smana/maku/internal/substrateproto`), prepend `// SPDX-License-Identifier: Apache-2.0` if missing so `task spdx` passes, and add `internal/substrateproto/credproviderv1/doc.go` documenting the package contract and upstream version.

- [ ] **Step 3: Write a compile & wire-name pinning test**

Create `internal/substrateproto/credproviderv1/proto_test.go` asserting that `CredentialProvider_ServiceDesc.ServiceName == "substrate.credprovider.v1.CredentialProvider"` and method `"FetchSecret"` exists — pinning wire compatibility with upstream `atenet-egress`.

- [ ] **Step 4: Run `go mod tidy`, tests, and SPDX check**

Run:
```bash
go mod tidy
go test -race -count=1 ./internal/substrateproto/...
./hack/spdx.sh
```
Expected: PASS; `go.mod` diff shows only `google.golang.org/grpc` promoted from indirect to direct (zero new third-party modules).

- [ ] **Step 5: Commit**

```bash
git add third_party/substrate/proto/credprovider/v1/credprovider.proto internal/substrateproto/credproviderv1 hack/substrate-proto.sh go.mod go.sum
git commit -m "feat(substrate): generate credprovider v1 gRPC stubs"
```

---

## Task 2: Build `internal/factory/credprovider` core logic & mTLS gRPC server (PR 1)

**Files:**
- Create: `internal/factory/credprovider/doc.go`
- Create: `internal/factory/credprovider/parse.go`
- Create: `internal/factory/credprovider/cache.go`
- Create: `internal/factory/credprovider/tls.go`
- Create: `internal/factory/credprovider/server.go`
- Create: `internal/factory/credprovider/parse_test.go`
- Create: `internal/factory/credprovider/server_test.go`

- [ ] **Step 1: Write failing parser tests (`parse_test.go`)**

Table-driven tests covering:
- Valid `ate-secret://maku-github/abcdefgh/bearer` + `spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh` → `{RunID: "abcdefgh", Format: "bearer", Atespace: "maku-public"}`.
- Valid `git-basic` format on `maku-internal`.
- Refusals: wrong scheme, wrong provider name, unknown format (`token`), non-base32 `runID`, extra path segments, wrong SPIFFE trust domain, `worker-for-actor` instead of `ateom-for-actor`, wrong `namePrefix`, and **cross-run mismatch** (`uri` asks for `bbbbbbbb`, `actor_spiffe_id` is `run-aaaaaaaa`).

- [ ] **Step 2: Implement `parse.go`**

```go
// SPDX-License-Identifier: Apache-2.0

package credprovider

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/envelope"
)

const (
	DefaultProviderName     = "maku-github"
	DefaultActorTrustDomain = "substrate-actor.local"
	FormatBearer            = "bearer"
	FormatGitBasic          = "git-basic"
)

var (
	ErrInvalidURI      = errors.New("invalid credential URI")
	ErrInvalidSPIFFEID = errors.New("invalid actor SPIFFE ID")
	ErrRunMismatch     = errors.New("actor SPIFFE ID does not match credential URI run ID")
)

type parsedRequest struct {
	RunID    string
	Format   string
	Atespace string
}

func parseRequest(uri, spiffeID, providerName, trustDomain, namePrefix string) (parsedRequest, error) {
	if providerName == "" {
		providerName = DefaultProviderName
	}
	if trustDomain == "" {
		trustDomain = DefaultActorTrustDomain
	}
	rest, ok := strings.CutPrefix(uri, "ate-secret://"+providerName+"/")
	if !ok {
		return parsedRequest{}, ErrInvalidURI
	}
	uriRunID, format, ok := strings.Cut(rest, "/")
	if !ok || strings.Contains(format, "/") || !envelope.ValidID(uriRunID) {
		return parsedRequest{}, ErrInvalidURI
	}
	if format != FormatBearer && format != FormatGitBasic {
		return parsedRequest{}, ErrInvalidURI
	}
	actorRest, ok := strings.CutPrefix(spiffeID, "spiffe://"+trustDomain+"/ateom-for-actor/")
	if !ok {
		return parsedRequest{}, ErrInvalidSPIFFEID
	}
	atespace, actorName, ok := strings.Cut(actorRest, "/")
	if !ok || atespace == "" || strings.Contains(actorName, "/") {
		return parsedRequest{}, ErrInvalidSPIFFEID
	}
	spiffeRunID, ok := strings.CutPrefix(actorName, namePrefix)
	if !ok || !envelope.ValidID(spiffeRunID) {
		return parsedRequest{}, ErrInvalidSPIFFEID
	}
	if spiffeRunID != uriRunID {
		return parsedRequest{}, fmt.Errorf("%w", ErrRunMismatch)
	}
	return parsedRequest{RunID: uriRunID, Format: format, Atespace: atespace}, nil
}
```

Run `go test -race -count=1 ./internal/factory/credprovider/...` and verify `parse_test.go` passes.

- [ ] **Step 3: Write failing server & mTLS tests (`server_test.go`)**

Define minimal consumer interfaces in `server.go`:
- `TokenMinter`: `Mint(ctx context.Context, repository, role string, enforced []hardening.OutputType) (minter.Token, error)` and `Revoke(ctx context.Context, token string) error`.
- `Metrics`: `CredProviderRequest(ctx context.Context, format, role, result string)`.

Write table-driven tests using a real in-process TLS CA (`crypto/ecdsa` + `x509.CreateCertificate`) with SPIFFE URI SANs on client certs, controller-runtime fake client for `AgentRun` and `Task`, and a hand-written `fakeMinter`:
1. `bearer` for live public implementer returns raw token bytes; second call within TTL hits in-memory cache (1 `Mint` call total).
2. `git-basic` returns `base64.StdEncoding.EncodeToString([]byte("x-access-token:" + tok))` (reusing the same cached token minted for `bearer`, or minting once).
3. Cross-run theft (`uri` runID != `actor_spiffe_id` runID) returns `codes.PermissionDenied`, records `scope_mismatch`.
4. Atespace mismatch (`maku-public` actor asking for an `internal` `AgentRun`, or vice versa) returns `codes.PermissionDenied`.
5. Terminal (`Succeeded`/`Failed`) or missing `AgentRun` returns `codes.PermissionDenied`, records `not_live`.
6. Revoked `AgentRun` (`AnnRevoked != ""`) returns `codes.PermissionDenied`, evicts cached token, and calls `Revoke`.
7. `AnnForgeAPI == "deny"` refuses `format == "bearer"` with `codes.PermissionDenied` while still allowing `format == "git-basic"` (git clone/push over HTTPS).
8. `role == "publisher"` or unbound Task/ledger reservation returns `codes.PermissionDenied` (mirroring `minter/runs.go:308-334`).
9. Client cert without an allowlisted SPIFFE URI SAN is rejected at TLS handshake / gRPC interceptor (`codes.PermissionDenied` or TLS handshake error).
10. Token near expiry (`< 10m` remaining) re-mints transparently; `Sweep(ctx)` evicts and revokes tokens whose `AgentRun` became terminal or disappeared.
11. `NeedLeaderElection()` returns `false` (all replicas serve `:8083`).

- [ ] **Step 4: Implement `cache.go`, `tls.go`, and `server.go`**

Key implementation rules:
- `tls.go`: uses `tlsreload.Config` (TLS 1.3 minimum, live cert reload on cert-manager rotation) plus `tls.RequireAndVerifyClientCert` against `ClientCAFile` (reloaded or loaded at start), and `VerifyPeerCertificate` checking that at least one URI SAN (`cert.URIs[i].String()`) is in `AllowedSPIFFEIDs`.
- `cache.go`: mutex-protected `map[string]cachedToken` keyed by `runID` (`token`, `expiresAt`, `repo`, `role`), `singleflight`-like per-run mint lock or bounded map so concurrent `git-basic` + `bearer` calls don't double-mint; `RevokeRun(ctx, runID)` removes entry and calls `Minter.Revoke`.
- `server.go`: implements `credproviderv1.CredentialProviderServer` and `manager.Runnable` (`NeedLeaderElection() bool { return false }`). Runs `grpc.Server` on `Listen` and a background 30 s revocation sweep on `select { case <-ctx.Done(): ... case <-tick: ... }`. Never logs `token` or `OpaqueBytes`. On shutdown (`ctx.Done()`), calls `GracefulStop` bounded by a 5 s timer before `Stop()`.

- [ ] **Step 5: Run tests**

Run:
```bash
go test -race -count=1 ./internal/factory/credprovider/...
```
Expected: PASS (all 11 cases green, zero races).

- [ ] **Step 6: Commit**

```bash
git add internal/factory/credprovider
git commit -m "feat(credprovider): implement mTLS gRPC CredentialProvider for GitHub tokens"
```

---

## Task 3: Add `fmetrics`, factory config, and `internal/app` wiring for `credprovider` (PR 1)

**Files:**
- Create: `internal/factory/fmetrics/credprovider.go`
- Create: `internal/factory/fmetrics/credprovider_test.go`
- Modify: `internal/factory/fmetrics/fmetrics.go`
- Create: `internal/factory/config/credprovider.go`
- Create: `internal/factory/config/credprovider_test.go`
- Modify: `internal/factory/config/config.go`
- Create: `internal/app/factory_credprovider.go`
- Modify: `internal/app/factory.go`

- [ ] **Step 1: Write failing metric test (`fmetrics/credprovider_test.go`)**

Using `rig(t, c, leader)`, call `m.CredProviderRequest(ctx, "bearer", "implementer", "ok")` and an out-of-set value `("bogus", "weird", "other")`, scrape Prometheus output, and assert `maku_factory_cred_provider_requests_total` records closed labels (`format`, `role`, `result`) with unknown inputs collapsed to `"other"` / `"unknown"`.

- [ ] **Step 2: Register `agent_factory_cred_provider_requests_total` in `fmetrics`**

Add field `credProviderRequests metric.Int64Counter` to `fmetrics.Set`, register it in `New`, and add nil-safe method `CredProviderRequest(ctx, format, role, result string)` in `internal/factory/fmetrics/credprovider.go` normalizing `git-basic` → `git_basic` and clamping all three labels via `oneOf`.

- [ ] **Step 3: Write failing config tests (`internal/factory/config/credprovider_test.go`)**

Test:
- Empty `credProvider` block is valid (disabled, zero change for existing configs).
- `credProvider.listen: ":8083"` without `tls.certFile`, `tls.keyFile`, `clientCAFile`, or `allowedSPIFFEIDs` fails `Validate()` with clear messages.
- Non-SPIFFE entry in `allowedSPIFFEIDs` (not starting with `spiffe://`) fails `Validate()`.
- Valid config defaults `providerName` to `"maku-github"` and `actorTrustDomain` to `"substrate-actor.local"`.

- [ ] **Step 4: Implement `internal/factory/config/credprovider.go` and hook into `config.go`**

Add `CredProvider CredProvider json:"credProvider,omitzero"` to `config.Config`, call `ApplyDefaults` and `Validate`.

- [ ] **Step 5: Wire `credprovider.Server` in `internal/app/factory_credprovider.go` and `factory.go`**

In `runFactory`, when `cfg.CredProvider.Listen != ""`:
- Build `*credprovider.Server` reusing `agentsMinter(cfg, m, log)` (fail startup clearly if `RunTokenApp()` is not configured when `credProvider.listen` is set), `mgr.GetClient()` (cached `AgentRun` + `Task`), `ledgers` (`ledger.Held` reservation lookup), `live` (`config.Source`), `cfg.Runs.Kind`, `ns`, `m`, `log`.
- Append it to `runnables` (since `NeedLeaderElection()` is `false`, controller-runtime runs it on **all** `maku-factory` replicas).

- [ ] **Step 6: Run tests**

Run:
```bash
go test -race -count=1 ./internal/factory/fmetrics/...
go test -race -count=1 ./internal/factory/config/...
go test -race -count=1 ./internal/app/... -run TestFactory
```
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add internal/factory/fmetrics internal/factory/config internal/app
git commit -m "feat(factory): wire CredentialProvider config, metrics and all-replica listener"
```

---

## Task 4: Expose `:8083` mTLS `CredentialProvider` in `charts/maku-factory` (PR 1)

**Files:**
- Modify: `charts/maku-factory/values.yaml`
- Modify: `charts/maku-factory/values.schema.json`
- Modify: `charts/maku-factory/templates/configmap.yaml`
- Modify: `charts/maku-factory/templates/deployment.yaml`
- Modify: `charts/maku-factory/templates/service.yaml`
- Modify: `charts/maku-factory/templates/certificate.yaml` (or add `credprovider-certificate.yaml`)
- Create: `charts/maku-factory/templates/credprovider-networkpolicy.yaml`
- Modify: `charts/maku-factory/tests/render.sh`
- Run: `task install:schemas` (updates `internal/install/schema/` if checked by `chart:check`)

- [ ] **Step 1: Add failing assertions to `charts/maku-factory/tests/render.sh`**

Assert:
- Default render (with `credProvider.enabled: false`) emits **no** port `8083`, no `credProvider` block in ConfigMap, no extra Secret mount (zero diff on existing umbrella goldens).
- Render with `credProvider.enabled=true`, `credProvider.tls.secretName=factory-cred-tls`, `credProvider.clientCA.configMapName=substrate-ca`, `credProvider.allowedSPIFFEIDs[0]=spiffe://cluster.local/ns/ate-system/sa/atenet-egress` emits:
  - containerPort `8083` (`credprovider`) and Service port `8083`
  - read-only mounts for TLS pair + client CA
  - `credProvider` block in factory ConfigMap passing `maku-factory`'s strict config loader
  - NetworkPolicy allowing ingress to `:8083` only from `credProvider.egressSelector` (`namespace: ate-system`, `atenet-egress` pods)
- Enabling `credProvider.enabled=true` without `clientCA` or `allowedSPIFFEIDs` fails template render.

- [ ] **Step 2: Implement chart values, schema, and templates**

Add `credProvider` block to `charts/maku-factory/values.yaml` (disabled by default) and `values.schema.json`, mirror `api.tls` pattern in `templates/configmap.yaml`, `deployment.yaml`, `service.yaml`, `credprovider-certificate.yaml`, and `credprovider-networkpolicy.yaml`.

- [ ] **Step 3: Sync schemas and run full PR 1 verification**

Run:
```bash
task install:schemas
task chart:check
task check
```
Expected: `task check` exits 0.

- [ ] **Step 4: Commit & open PR 1**

```bash
git add charts/maku-factory internal/install/schema
git commit -m "feat(chart): expose maku-factory mTLS CredentialProvider port"
```

---

## Task 5: Add Substrate subject mode to `runwatch.Kind` and verify `meter` (PR 2)

**Files:**
- Modify: `internal/runwatch/kind.go`
- Modify: `internal/runwatch/kind_test.go`
- Modify: `internal/factory/meter/vm_test.go`
- Modify: `internal/factory/meter/vl_test.go`
- Modify: `internal/factory/config/config.go` (if `Runs` embeds `runwatch.Kind`, verify validation)

- [ ] **Step 1: Write failing tests in `internal/runwatch/kind_test.go`**

Test cases:
- Default `Kind` (`SubjectMode == ""`) behaves identically to `serviceaccount`: matches `system:serviceaccount:agents:run-abcdefgh`, rejects `actor/maku-public/run-abcdefgh`.
- `SubjectMode: "substrate"` defaults `Atespaces` to `{Public: "maku-public", Internal: "maku-internal"}`.
- `Kind.AtespaceFor("public") == ("maku-public", true)`, `("internal") == ("maku-internal", true)`, `("other") == ("", false)`.
- `Kind.RunSubject()` in `substrate` mode:
  - captures `"abcdefgh"` from `"actor/maku-public/run-abcdefgh"` and `"actor/maku-internal/run-abcdefgh"`
  - rejects `"worker-for-actor/maku-public/run-abcdefgh"` (explicit security invariant from `docs/guides/actor-jwts.md`)
  - rejects `"actor/other-space/run-abcdefgh"`
  - rejects `"system:serviceaccount:agents:run-abcdefgh"`
  - rejects trailing characters or non-base32 IDs
- `Kind.Validate()` refuses unknown `SubjectMode`, invalid Atespace DNS labels, or identical `Public == Internal` Atespace names (public and internal must remain distinct Atespaces).

- [ ] **Step 2: Implement `SubjectMode` and `Atespaces` in `internal/runwatch/kind.go`**

```go
const (
	SubjectModeServiceAccount = "serviceaccount"
	SubjectModeSubstrate      = "substrate"
	DefaultPublicAtespace     = "maku-public"
	DefaultInternalAtespace   = "maku-internal"
)

type Atespaces struct {
	Public   string `json:"public,omitempty"`
	Internal string `json:"internal,omitempty"`
}

type Kind struct {
	Group       string    `json:"group,omitempty"`
	Namespace   string    `json:"namespace,omitempty"`
	NamePrefix  string    `json:"namePrefix,omitempty"`
	SubjectMode string    `json:"subjectMode,omitempty"`
	Atespaces   Atespaces `json:"atespaces,omitzero"`
}
```

Update `WithDefaults()`, `Validate()`, add `AtespaceFor(dataClass string) (string, bool)`, and update `RunSubject()` to branch on `k.EffectiveSubjectMode() == SubjectModeSubstrate`.

- [ ] **Step 3: Add Substrate `ar_agent` / `x_ar_agent` tests in `internal/factory/meter/`**

Add test cases in `vm_test.go` (`parseSeries` with `ar_agent="actor/maku-public/run-abcdefgh"` and `ar_agent="actor/maku-internal/run-bbbbbbbb"`, plus rejection of `"worker-for-actor/maku-public/run-abcdefgh"`) and `vl_test.go` (`log.x_ar_agent="actor/maku-internal/run-abcdefgh"`).

- [ ] **Step 4: Run tests**

Run:
```bash
go test -race -count=1 ./internal/runwatch/...
go test -race -count=1 ./internal/factory/meter/...
```
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/runwatch internal/factory/meter
git commit -m "feat(runwatch): add Substrate ActorJwt subject mode and Atespace mapping"
```

---

## Task 6: Add `authn` `worker-for-actor/` guard & `IssuerConfig.CAFile` (PR 2)

**Files:**
- Modify: `internal/authn/runs.go`
- Modify: `internal/authn/authn_test.go`
- Modify: `internal/config/config.go`
- Modify: `internal/config/config_test.go`

- [ ] **Step 1: Write failing tests in `internal/authn/authn_test.go`**

Test:
- ES256-signed `ActorJwt` (`iss: "https://idp.ate-system.svc"`, `sub: "actor/maku-public/run-abcdefgh"`, `aud: ["room-tools"]`) verifies against `Verifier.Verify(ctx, tok, authn.AudienceRoomTools)` and extracts `RunID: "abcdefgh"`.
- A valid ES256 JWT with `sub: "worker-for-actor/maku-public/run-abcdefgh"` is **rejected** even if a misconfigured `SubPattern` is overly broad (defense-in-depth inside `authn`).
- Multi-audience JWT containing `"room-tools"` plus another audience is rejected (preserves exact single-audience rule in `jwt.go:258`).

- [ ] **Step 2: Add `worker-for-actor/` defense-in-depth refusal in `internal/authn`**

Reject any subject with prefix `"worker-for-actor/"` in `authn` run verification (`runs.go`) with `ErrUnauthenticated` (never logging the subject or token).

- [ ] **Step 3: Add `CAFile` to `config.IssuerConfig` and `RoomToolsAuthJWKS` to `config.go`**

In `internal/config/config.go`:
- Add `CAFile string json:"caFile,omitempty"` to `IssuerConfig`; validate it is only set when `EffectiveMode() == IssuerModeJWKS` and is an absolute path (consistent with other mounted CA paths).
- Add `RoomToolsAuthJWKS = "jwks"` beside `RoomToolsAuthKey` and `RoomToolsAuthTokenReview`.
- Update `Config.Validate()` so `roomTools.auth: jwks` requires at least one `runIssuers` entry with `EffectiveMode() == IssuerModeJWKS` (just as `tokenreview` requires one of mode `tokenreview`).

- [ ] **Step 4: Write config validation tests in `internal/config/config_test.go`**

Test `caFile` on `jwks` issuer (accepted), `caFile` on `tokenreview` issuer (refused), `roomTools.auth: jwks` with a `jwks` run issuer (accepted), and `roomTools.auth: jwks` with only `tokenreview` run issuers (refused).

- [ ] **Step 5: Run tests**

Run:
```bash
go test -race -count=1 ./internal/authn/...
go test -race -count=1 ./internal/config/...
```
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/authn internal/config
git commit -m "feat(authn): support IssuerConfig.caFile, roomTools.auth jwks and reject worker-for-actor"
```

---

## Task 7: Wire offline `ate-idp-server` JWKS verification for `maku-broker:8090` (PR 2)

**Files:**
- Modify: `internal/app/jwks.go`
- Modify: `internal/app/mcp.go`
- Modify: `internal/mcp/server.go` (only if multi-issuer `RunVerifier` wrapper is needed — check `a.roomTokens`)
- Create/Modify: `internal/app/jwks_test.go`, `internal/app/mcp_test.go`

- [ ] **Step 1: Write failing tests in `internal/app/jwks_test.go` and `internal/app/mcp_test.go`**

Test:
1. `authenticators` with a `runIssuers` entry carrying `caFile` (pointing at a temp PEM for an `httptest.NewTLSServer` serving an ES256 JWKS) fetches the JWKS over TLS using that CA (and fails without `caFile`).
2. When `cfg.RoomToolsAuth() == config.RoomToolsAuthJWKS`, `authenticators` populates `a.roomTokens` with the `jwks`-mode run issuer verifier(s) and `a.roomPatterns` with their compiled `SubPattern`s, and `roomToolsServer` wires `s.Tokens = a.roomTokens` without reading `ROOMS_MCP_KEY`.
3. End-to-end HTTP test against `roomToolsServer`:
   - ES256 `ActorJwt` (`sub: "actor/maku-public/run-abcdefgh"`, `aud: ["room-tools"]`) succeeds on `tools/list` for a live `AgentRun` `abcdefgh`.
   - `ActorJwt` with `aud: ["maku.public.tier-mid"]` (model gateway audience) is refused with `401`.
   - `ActorJwt` with `sub: "worker-for-actor/maku-public/run-abcdefgh"` is refused with `403`/`401`.

- [ ] **Step 2: Implement CA loading and `RoomToolsAuthJWKS` wiring**

- In `internal/app/jwks.go`:
  - Key `byKey` on `[3]string{issuer, jwksURL, caFile}`.
  - When `caFile != ""`, load roots via `x509.NewCertPool()` (`AppendCertsFromPEM`) and construct the verifier with `authn.WithHTTPClient(httpx.New(jwksTimeout, roots))`.
  - When `cfg.RoomToolsAuth() == config.RoomToolsAuthJWKS`, wire `a.roomTokens` using a small multi-verifier adapter (`multiRunVerifier` matching `authn.RunVerifier` over all `jwks`-mode `runIssuers`, reusing the same refreshed `*authn.Verifier` instances so JWKS refresh and `rooms_jwks_last_refresh_seconds` work automatically) and collect `a.roomPatterns`.
- In `internal/app/mcp.go`:
  - Treat both `config.RoomToolsAuthTokenReview` and `config.RoomToolsAuthJWKS` as token-authenticated (`s.Tokens = a.roomTokens`, `ROOMS_MCP_KEY` not read), logging clearly which mode is active.

- [ ] **Step 3: Run tests and full PR 2 gate**

Run:
```bash
go test -race -count=1 ./internal/app/... ./internal/mcp/...
task check
```
Expected: `task check` exits 0.

- [ ] **Step 4: Commit & open PR 2**

```bash
git add internal/app internal/mcp
git commit -m "feat(mcp): verify Substrate ActorJwts offline via JWKS on room tools listener"
```

---

## Task 8: Add Substrate `runIdentity` to `charts/maku-gateway` (PR 3)

**Files:**
- Modify: `charts/maku-gateway/values.yaml`
- Modify: `charts/maku-gateway/values.schema.json`
- Modify: `charts/maku-gateway/templates/_helpers.tpl`
- Modify: `charts/maku-gateway/templates/policies-identity.yaml`
- Modify: `charts/maku-gateway/templates/backends-jwks.yaml` (or existing JWKS backend template)
- Modify: `charts/maku-gateway/tests/render.sh`

- [ ] **Step 1: Inspect existing JWKS backend template and `tests/render.sh`**

Read `charts/maku-gateway/templates/` and `charts/maku-gateway/tests/render.sh` to match the exact `AgentgatewayBackend` and `BackendTLSPolicy` / TLS CA shape already used for `source: apiserver`.

- [ ] **Step 2: Add failing assertions in `charts/maku-gateway/tests/render.sh`**

Assert:
1. Default render (`runIdentity.mode` unset / `serviceaccount`) produces byte-for-byte identical manifests to before.
2. Render with `runIdentity.mode=substrate`, `runIdentity.issuer=https://idp.ate-system.svc`, `runIdentity.jwks.source=backend`, `runIdentity.jwks.service.name=idp`, `runIdentity.jwks.service.namespace=ate-system`, `runIdentity.jwks.caConfigMap=substrate-ca`, `runIdentity.atespaces.public=maku-public`, `runIdentity.atespaces.internal=maku-internal`:
   - `listener-public` uses issuer `https://idp.ate-system.svc`, `AgentgatewayBackend` `{{ name }}-run-jwks`, and CEL `jwt.sub.matches("^actor/maku-public/run-[a-z2-7]{8}$")`
   - `listener-internal` uses issuer `https://idp.ate-system.svc`, `AgentgatewayBackend` `{{ name }}-run-jwks`, and CEL `jwt.sub.matches("^actor/maku-internal/run-[a-z2-7]{8}$")`
   - `listener-clients` **still** uses `identity.issuer` (K8s SA issuer) and `jwt.sub == "system:serviceaccount:..."` (never Substrate)
   - `x-ar-agent` transformation stays `jwt.sub` (consumed by `meter`)
   - `{{ name }}-run-jwks` `AgentgatewayBackend` mounts/references `caConfigMap` over TLS
3. Setting `runIdentity.atespaces.public == runIdentity.atespaces.internal` fails render.
4. Setting `runIdentity.mode=substrate` without `runIdentity.issuer` fails render.

- [ ] **Step 3: Implement `runIdentity` in `charts/maku-gateway`**

- Add `runIdentity` to `values.yaml` (default `mode: ""`, preserving legacy behavior) and `values.schema.json`.
- Add helper `mgw.runSubPatternFor` in `_helpers.tpl` taking `(root, class)`: returns `^actor/<atespace>/<namePrefix>[a-z2-7]{8}$` when `runIdentity.mode == "substrate"`, else `mgw.runSubPattern`.
- Update `policies-identity.yaml` so `public` and `internal` listeners select `runIdentity` when `runIdentity.mode == "substrate"`, while `clients` always uses `identity`.
- Render `{{ $v.name }}-run-jwks` `AgentgatewayBackend` (with TLS CA ConfigMap) when `runIdentity.mode == "substrate"` and `runIdentity.jwks.source == "backend"`.

- [ ] **Step 4: Run gateway render tests and full `task check`**

Run:
```bash
bash charts/maku-gateway/tests/render.sh
task chart:check
task check
```
Expected: `task check` exits 0.

- [ ] **Step 5: Commit & open PR 3**

```bash
git add charts/maku-gateway
git commit -m "feat(gateway): authenticate run listeners with Substrate ate-idp-server JWKS"
```

---

## Phase 1 exit checklist

- [ ] `maku-factory` serves mTLS gRPC `CredentialProvider` on `:8083` on all replicas, verified against SPIFFE client certs, live `AgentRun`s, Atespaces, `bound()`, and `AnnForgeAPI`, with token caching and revocation.
- [ ] `runwatch.Kind`, `meter`, `authn`, and `maku-broker:8090` verify Substrate `ActorJwt`s (`actor/<atespace>/<prefix><runID>`) offline against `ate-idp-server` JWKS and reject `worker-for-actor/`.
- [ ] `charts/maku-gateway` separates `public`/`internal` (Substrate `ate-idp-server` JWKS, Atespace-pinned CEL) from `clients` (K8s SA JWKS).
- [ ] `task check` passes with zero regressions on existing `pod`-mode clusters.
