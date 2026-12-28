# maku: contributor and agent guide

The Go services behind SP2 collaboration rooms: `maku-broker` (the log of record, its API and
the `Room` controller) and `maku-bridge` (the sidecar that mirrors a run's harness into its
room); and SP3's `maku-factory` (the `Task` reconciler that turns an issue label into a
narrated run, the issue poller and the run meter). Architecture and ports: [README](README.md) and [docs/architecture.md](https://maku.build/docs/concepts/architecture/). Prerequisites, commits, migrations and
releases: `CONTRIBUTING.md`.

## Quality gate: run before every commit

```bash
task check      # exit 0, or it is not done
```

| Step | Runs | Fails on |
|---|---|---|
| `spdx` | `hack/spdx.sh` | a `.go` file, tracked or new, whose first line is not `// SPDX-License-Identifier: Apache-2.0` |
| `tidy` | `go mod tidy -diff` | `go.mod` or `go.sum` drift |
| `lint` | `hack/lint.sh` | any golangci-lint issue under [`.golangci.yaml`](.golangci.yaml), gofmt and goimports included |
| `vuln` | `go run …/govulncheck@v1.8.0 ./...` | a known vulnerability reachable from our code, stdlib included |
| `test` | `go test -race -count=1 ./...`, envtest's API server from `setup-envtest` 1.36.x | a failing test or a data race; never cached |
| `crd:check` | `crd:gen`, then `git diff --exit-code -- config/crd api charts` | a committed CRD, deepcopy or the chart's CRD copy that differs from what the types generate |
| `chart:check` | `helm lint --strict` and `tests/render.sh` for `charts/maku-factory` and `charts/maku-core` | either chart losing a property the platform relies on, or the maku chart rendering a config its component's loader refuses |
| `quickstart:check` | `hack/quickstart/check.sh`, offline: `bash -n`, shellcheck, `lib_test.sh` | the quickstart scripts, their manifests and the maku chart disagreeing on a name they share |
| `migrations` | `atlas migrate validate --dir file://internal/store/migrations`, offline | an `atlas.sum` that no longer matches the migrations: re-hash with `atlas migrate hash` |
| `docs` | `hack/docs_test.sh`, `hack/docs.sh`, `hack/vocabulary_test.sh`, `hack/vocabulary.sh`, `hack/claims_test.sh`, `hack/claims.sh` | a reader page with a per-row status tag, a dead relative link or anchor, or "harness profile", "capability profile", "egress profile" or "trio" in prose, or a claim `hack/claims.sh` lists as false or uncheckable |
| `names` | `hack/names_test.sh`, `hack/names.sh` | an artifact, API group or metric name from before the maku rebrand, or a removed feature's name, outside the historical docs |
| `scripts` | `scripts/*_test.sh` | an operator script, such as `public-record.py`, no longer reading GitHub's shapes as its test fakes them; the harness image's lock behind `upstream-constraints.txt`: recompile it with `task lock` |
| `ui:test` | `npm ci`, `tsc --noEmit`, `vitest run` in `web/` | a type error or a failing UI test |
| `ui:check` | `web/`'s build into `internal/humanapi/ui/dist/` | a committed bundle that differs from what `web/` builds, or a built file not committed |

CI's required `check` job joins the same steps, run as `task check:static` and three `task test:shard` slices, with `mcp-conformance` (`task mcp:conformance`: the official MCP conformance suite against `/mcp`, which needs npm's registry and so stays out of `task check`); `analyze` (CodeQL) and `harness-test` are the other required checks.
Store tests use testcontainers, so `task test` needs a running Docker daemon.

**Lint through `task lint`, never a bare `golangci-lint run`.** A v1 binary often sits earlier
on PATH (`go install …/golangci-lint` drops one into `$GOPATH/bin`), and v1 cannot read a v2
config. `hack/lint.sh` takes `$GOLANGCI_LINT`, else `mise which golangci-lint` (the pin in
`mise.toml`), else PATH, and refuses anything that is not v2 with the fix in the message. It
also pins `GOTOOLCHAIN` to `go.mod`: under a newer Go, golangci-lint's bundled staticcheck
panics and aborts the whole run. Never answer that with `--disable=staticcheck`. `vuln` goes
through `go run` for a sibling reason: a `govulncheck` built by an older Go fails to load
packages that need a newer one.

## Conventions

### Shape

- **Packages by domain or pipeline stage, never by layer.** No `service/`, `repository/`,
  `handler/`, `models/`, `utils/`, `pkg/`. A package's `// Package …` comment is its contract;
  read it before changing the package.
- **`cmd/<bin>/main.go` stays thin.** It builds the root context and logger and calls
  `app.Run<Bin>(ctx, args, stdout) error`; constructing the store, manager and servers lives in
  `internal/app`, one file per binary or subcommand, where tests can call it. `main` alone calls
  `os.Exit`. A binary that must not link the others' Kubernetes clients gets its own wiring package
  under `internal/app/`: `maku-slack` calls `slackapp.RunSlackApp` (`internal/app/slackapp`), and
  `hack/slackdeps.sh` holds it to zero `k8s.io` and controller-runtime packages.
- **Interfaces belong to the consumer and stay minimal.** `roomctrl` declares the two store
  methods it calls, not `*store.Store`. Often unexported; duplicating a one-method interface in
  two packages is fine. Constructors return concrete types.
- **Plain constructor injection.** No package-level state beyond `version.Version`, no `init()`
  doing work.
- **Exported symbols carry doc comments** (enforced by `revive`): the comment states the
  contract, and a non-obvious *why* sits next to the code rather than in a separate log.

### Idioms

- **`ctx context.Context` first** on every function that does I/O or blocks. Never store it in
  a struct. `context.Background()` appears in `main` and in the shutdown drain only.
- **Errors wrap with `%w`** (`fmt.Errorf("append event: %w", err)`) and compare with
  `errors.Is` / `errors.As` only, `http.ErrServerClosed` included (`errorlint`).
- **Typed errors for what callers branch on:** sentinels (`store.ErrNoRoom`,
  `store.ErrSealed`), or a struct with `Unwrap()` when the caller needs a field, such as
  retryable against permanent in the bridge's uploader. Each API maps them to status codes in
  one place.
- **`log/slog` only, injected.** Constructors take a `*slog.Logger`; library code never calls
  `slog.Default()`. JSON in the cluster, text locally, format and level overridable by env.
  `forbidigo` bans `fmt.Print*`, `log.Print|Fatal|Panic*` and the process-default logger (the
  `slog.*` package functions) outside `cmd/` and tests.
- **Strict config.** One `Load(path)`: decode rejecting unknown fields
  (`yaml.Decoder.KnownFields(true)` / `json.Decoder.DisallowUnknownFields`), then the one
  `ApplyDefaults`, then `Validate()`. A typo fails startup. Secrets are referenced by env-var
  name or mounted-file path (`ROOM_TOKEN_FILE`, `ClientIDFile`) and read at use, so a rotation
  needs no restart.
- **Every `http.Server` sets its bounds:** `ReadHeaderTimeout`, `ReadTimeout`, `IdleTimeout`,
  `MaxHeaderBytes` and `WriteTimeout`. A listener that streams (SSE on `:8443`, WebSocket on
  `:8080`) sets `WriteTimeout: 0` and bounds each non-streaming route with
  `http.TimeoutHandler` or `http.ResponseController` deadlines instead. Shutdown:
  `signal.NotifyContext(SIGINT, SIGTERM)`, then a separate drain context bounded under the pod's
  `terminationGracePeriodSeconds`.
- **One audited egress client**, `internal/httpx`: timeout, redirect cap, credential headers
  stripped on a cross-host redirect, cloud metadata addresses refused. `forbidigo` bans
  `http.DefaultClient` and `http.Get|Head|Post|PostForm` everywhere else, tests included (use
  `httptest.Server.Client()`); review catches a hand-rolled `&http.Client{}`.
- **Injectable clock.** Time-dependent code takes `now func() time.Time` or a small clock
  interface. `forbidigo` bans `time.Sleep` outside tests: wait on `select` over `ctx.Done()` and
  a timer.
- **Bounded concurrency.** A fixed worker count or a semaphore, never a goroutine per event.
  Every goroutine has an owner that waits for it (`sync.WaitGroup`, `errgroup`) and a context
  that stops it. Every buffer has a cap (the bridge's `MaxBuffer`).

### Tests

- **TDD.** The failing test first, then the least code that passes it.
- **Table-driven** `t.Run` by default; case names state the behaviour.
- **stdlib `testing` only.** No testify, gomock or mockery. Hand-written `fake…` structs
  implement the consumer's interface; assert on behaviour, not on call sequences.
- **Doubles by boundary:** `httptest` for HTTP, controller-runtime's fake client for the
  reconciler, and **testcontainers-go Postgres for `internal/store` only**: grants, RLS and
  constraints need the real server. Every other package fakes the store interface.
- **Goldens only for rendered artifacts** (a rendered page, a generated manifest), in
  `testdata/` beside the package, rewritten only by an explicit flag such as
  `go test ./internal/x -update-golden`. Never golden a value you can assert on.
- **`-race` always.** `task test` has it; do not drop it to make a flake pass.

### Observability

- **Metrics:** the OpenTelemetry metric API with the Prometheus exporter on `:9090`. Scrapes carry
  `maku_rooms_*` (the SP2 §9 set, e.g. `maku_rooms_events_appended_total`; the bridge's
  `maku_rooms_bridge_*` counters are served by the broker, the bridge serves none), and
  `maku_factory_*` in the factory (SP3 §7, `internal/factory/fmetrics`); counters end `_total`,
  durations `_seconds`. The two MCP servers share `maku_mcp_*` (`mcp_*` in Go,
  `internal/metrics/mcp.go`), counted through `internal/mcpobs`. Instruments are still created as
  `rooms_*` and `agent_factory_*` in Go: the
  exporter renames every family on scrape (`metrics.MakuName`), so a new instrument takes the old
  prefix and is served under `maku_`; `hack/names.sh` refuses the old names outside Go. Buckets per
  histogram family sit on real thresholds (SC-12: fan-out p95 under 0.5 s). Instruments hang off an
  injected set that works with a no-op provider in tests. Label values are bounded: never a payload
  field; `room` only on the per-Active-room gauge and on per-live-run series such as
  `maku_factory_run_charge_info`, whose `run` label already makes one series per run.
- **`maku_rooms_build_info{version}` = 1** from the first metric; `maku_factory_build_info{version}`
  in the factory.
- **Traces: the factory and the broker's MCP servers have them.** The factory emits one root span
  per task, and its spans reach the trace router with no allowlist (O-1 M3): ids, tier, phase and
  a reason code only, never issue text; `internal/factory/tracing` and the rooms client pin it.
  The rooms client adds a client span per broker call (`broker <method> <route>`, the room id,
  the status) on the same exporter, and sends W3C `traceparent` to the broker.
  The broker gives each request on `/mcp` and `:8090` a server span, `mcp <method> <tool>`
  (`internal/mcpobs`), that continues `traceparent` from the request's `_meta`, else from the HTTP
  header: the tool, the outcome, the client, the generation and the room id, on the provider
  `tracing.otlpEndpoint` configures (`internal/app/tracing.go`). The bridge, `:8443` and the store
  have no span yet. Spans carry ids, event types and codes, never payload text or an error message
  that could echo it.

## Package map

Every package and its contract, factory included, is in
[Code layout](website/content/docs/reference/components.md#code-layout); list a new one there. The broker, by stage:

```mermaid
flowchart LR
  harness[harness] --> bridge[bridge] -->|":8443 TLS"| bridgeapi[bridgeapi]
  bridgeapi --> redact[redact] --> store[("store")]
  runwatch[runwatch] --> roomctrl[roomctrl] --> store
  store --> fanout[fanout] --> humanapi["humanapi :8080"]
  store --> mcp["mcp :8090"]
```

## Seams

The core carries no platform-specific constants — no cluster names, domains, OpenBao paths,
Crossplane kinds, ZITADEL ids or other cloud specifics — in `internal/envelope`,
`internal/redact`, `internal/store`, `internal/httpx` or `internal/wire`. Platform facts enter
through config, or through a consumer-side interface defined where they're used (see
Idioms above).

Packages that do touch the platform name their seam:

| Package | Seam |
|---|---|
| `internal/authn` | issuers, subject patterns and the system allowlist are config; the audiences `room-broker` and `rooms-system` are constants in `internal/authn/jwt.go` |
| `internal/runwatch` | the run kind (`runwatch.Kind`: group, namespace, claim-name prefix) is config, the broker's and the factory's `runs:`, built in `internal/app` and passed to each consumer; unset, `runwatch.DefaultKind`, the run-controller's `maku.ogenki.io`, `agents`, `run-`; no other group is accepted. The `agents.ogenki.io/revoked` annotation and the three suspend annotations are constants; a `RunSource` interface would replace them in a spin-out |
| `internal/runrequest` | the rendered claim reuses runwatch's seam plus the claim's spec fields; the factory is SP3's `POST /v1/runs`, at the configured `factoryURL` |
| `internal/runctl` | the `maku.ogenki.io` `AgentRun` CRD (typed, `api/v1alpha1`), Cilium's `CiliumNetworkPolicy` and the run pod's layout (the bridge as a native sidecar, the broker CA at `/etc/room-broker-ca`); the runs namespace, name prefix, RuntimeClass, images, Secrets, broker URL, labels and CA Secret, the cluster tools gateway (URL, audience prefix, roles, classes, pod selector, read-only tool names) are config, and the egress profiles have built-in defaults (github, pypi, npm, golang, crates, maven, node) |
| `internal/roomctrl` | the `Room` CRD group |
| `internal/bridgeapi` | principal allowlists come from config |
| `internal/bridge` | `HarnessAPI` interface with OpenHands (`Harness`) and OpenCode (`OpenCodeHarness`) loopback adapters selected by `AGENT_HARNESS`, mapping both harnesses onto the same room event envelope and control verbs |
| `internal/factory/runs` | the `AgentRun` claim SP1's XRD accepts: its run kind (runwatch's `Kind`, from the factory's `runs:` config), the `agents.ogenki.io/*` labels and annotations (among them `agents.ogenki.io/charged-sponsor`, the chat principal a linked human's run is also charged to, which cloud-native-ref's XRD must accept), the principal `system:factory` and the Kueue queues `factory` and `interactive`; the reconciler reaches it through its `RunClient` interface only |
| `internal/factory/config` | every deployment fact is config: repository, maintainers, the App logins, the rooms UI and broker URLs, the broker CA and token paths, the meter's URL and query, tiers and the trace collector. The vocabularies it checks against are constants: SP1's roles, C5's logical model names, the tiers and the Task CRD's template enum |
| `internal/chat`, `internal/chat/slack`, `internal/humanapi` (`ProofVerifier`) | `internal/chat` defines the provider-agnostic `Provider` interface, write-grammar action ids, pure Confirm rules and broker HTTP/thread client (zero provider SDK, zero Kubernetes); `internal/chat/slack` implements Slack Socket Mode / Events API and Block Kit; `internal/humanapi/chatproof.go` registers per-provider `ProofVerifier` implementations (`VerifyEdge`, `VerifyAction`), `chat_replay_fence` keying and `maku_text` display binding so future Teams and Matrix adapters plug in without broker schema or route rewrites |
| `internal/github` | GitHub's REST API and App auth; the API URL and the App's key directory are the caller's, the token scope (`pull_requests: write`, one repository; GitHub adds `metadata: read`, which the viewer reads use) is a constant |

Why: the project may go platform-agnostic after the phase-7 UX sign-off, decided if 2 of 4 hold
— daily use, AHP 1.0 still leaving identity and audit out, a second harness or runtime needed,
outside demand. Keeping the seams clean now makes that decision cheap.

## Security rules

- **Nothing unredacted leaves the request.** `redact` runs on every payload before it is
  appended, logged, traced, counted or put in an error. Log and trace ids, seq and event type,
  never a payload or a header value.
- **SQL only in `internal/store`, parameterised** (`$1`, `$2`). Never build SQL from a value;
  identifiers are constants.
- **The broker's role is append-only by design.** `rooms_broker` holds `SELECT, INSERT` on
  `events`, and row-level security is on; only `rooms_retention` deletes, and only expired rooms.
  A migration never widens a grant, disables RLS or gives `rooms_broker` `UPDATE` or `DELETE` on
  `events`. The store tests prove it (SC-10); a change that breaks them is a design change, not
  a test fix.
- **No secret on argv.** Tokens, keys and DSNs come from mounted files or the environment,
  never flags or a child process's arguments: `/proc/<pid>/cmdline` is world-readable.
- **TLS on `:8443`.** The broker serves it with a reloading `GetCertificate` (`internal/tlsreload`);
  the bridge verifies against `BROKER_CA_FILE` and refuses a non-`https://` `BROKER_URL`. The
  factory's `:8082` serves the same loader when `api.tls` is set, and the broker refuses an
  `http://` `factoryURL` unless `factoryInsecure: true`. Never `InsecureSkipVerify`, tests
  included (use `httptest.NewTLSServer`'s client, or `tlsreloadtest.WritePair` and a root pool).
- **Broker-only chat signing secrets and zero-Kubernetes adapters.** A chat adapter (`maku-slack`)
  never mounts or reads a provider signing secret (`signingSecretFile` is refused by its config
  loader) and never accesses Kubernetes (`hack/slackdeps.sh` enforces zero `k8s.io` /
  `controller-runtime` imports; pods set `automountServiceAccountToken: false` with no `Role`,
  `RoleBinding` or apiserver egress; thread state lives in broker Postgres `chat_threads`). Under
  signed transports (`transport: events`), `maku-broker` alone holds `signing-secret`, verifies raw
  payloads, enforces `chat_replay_fence`, and checks `textHash` + `maku_text` display binding; under
  unsigned transports (`transport: socket`), `forge.push` fails closed unless
  `allowUnsignedDecisions: true` (surfacing `chat_unsigned_deputy`).
