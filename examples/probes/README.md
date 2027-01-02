# Reference `actions-findings` Probe Workflows

Turnkey GitHub Actions workflows for Maku's `actions-findings` catalog routines. Each probe runs on your repository's default branch (`main`) on a schedule (or on a maintainer's `workflow_dispatch`), runs a deterministic static or CI check with read-only permissions, and uploads a `v: 1` `findings.json` artifact that `maku-factory` validates before starting a routine run. When `items` is empty, the factory spends zero model tokens.

## Reference probes

Copy the workflow you want into `.github/workflows/` on `main`, adjust its top-level environment variables for your stack, and bind the matching catalog `Routine` under `Repository.spec.routines[]`:

| Probe file (`examples/probes/`) | Catalog `Routine` | What it detects | Finding `id` shape | Catalog gate (`requireConsecutive` / `maxFindings`) | Recommended `mode` |
|---|---|---|---|---|---|
| `deadcode-go.yaml` | `dead-code` | Statically unreachable Go functions reported by `golang.org/x/tools/cmd/deadcode` | `deadcode:<file>:<symbol>` | `2` consecutive runs / `1` finding | `draft` or `pr` |
| `flaky-tests-junit.yaml` | `flaky-tests` | Tests that fail intermittently or pass only on retry across JUnit XML reports | `flaky:<file>:<test>` | `2` consecutive runs / `1` finding | `draft` or `pr` |
| `coverage-gaps.yaml` | `tests-coverage-gaps` | Uncovered or low-coverage functions in recently changed files without touching production code | `cov:<file>:<symbol>` | `2` consecutive runs / `1` finding | `draft` or `pr` |
| `ci-audit.yaml` | `ci-optimize` | Missing timeouts, missing PR concurrency groups, unpinned actions, or slow uncached jobs | `ci:<file>:<rule>` | `2` consecutive runs / `1` finding | `propose` |
| `codegen-drift.yaml` | `codegen-drift` | Tracked or untracked files left dirty after running deterministic code or manifest generators | `codegen:<file>` | `1` run / up to `5` findings | `pr` or `draft` |
| `vuln-triage.yaml` | `vuln-triage` | Call-graph-reachable vulnerabilities reported by `govulncheck -json` (ignores uncalled imports) | `vuln:<osv-id>` | `1` run / `1` finding | `draft` or `pr` |

## `findings.json` v1 contract

`maku-factory` inspects the newest `requireConsecutive` qualifying runs of `probeWorkflow` on `main` (runs triggered by `schedule` or by a maintainer's `workflow_dispatch`, all with `conclusion: success`), downloads `probeArtifact` (default `findings`) and `probeFile` (default `findings.json`), and strictly validates the payload:

- **Strict UTF-8 JSON, at most `1 MiB` (`1048576` bytes):** unknown fields, trailing tokens, missing `items`, or any out-of-bounds entry refuse the entire artifact.
- **Consecutive-run agreement and filtering:** when `requireConsecutive > 1`, only finding `id` values present in every inspected run are eligible; matches against `protectedPaths` and 30-day closed/reverted rejection memory are dropped before batching up to `maxFindings` items into the `FINDINGS-DATA` fence.
- **Exit status:** emit `{"v": 1, "items": []}` and exit `0` when the repository is clean, and emit populated `items` and exit `0` when findings exist so the run concludes `success`. Fail the job (non-zero exit) only when the underlying scanner or generator itself crashes, so a broken tool never masquerades as zero findings.

```json
{
  "v": 1,
  "items": [
    {
      "id": "vuln:GO-2026-0001",
      "file": "internal/httpx/client.go",
      "line": 42,
      "symbol": "internal/httpx.Client.Do",
      "summary": "GO-2026-0001 in golang.org/x/net@v0.22.0, fixed in v0.23.0: HTTP/2 CONTINUATION flood",
      "evidence": "Reachable call stack: internal/httpx.Client.Do (internal/httpx/client.go:42) -> golang.org/x/net/http2.Transport.RoundTrip",
      "fixHint": "Run `go get golang.org/x/net@v0.23.0 && go mod tidy`, then verify `go test ./...` and `govulncheck ./...` pass."
    }
  ]
}
```

| Field | Required | Constraint |
|---|---|---|
| `v` | yes | Integer `1`. |
| `items` | yes | JSON array (`[]` when clean, never `null`). |
| `items[].id` | yes | Stable identifier matching `^[A-Za-z0-9._:/-]{1,160}$`; drives consecutive-run agreement and 30-day rejection deduplication. |
| `items[].file` | yes | Clean repository-relative POSIX path (`1..512` bytes, no leading `/`, no `\`, no `..`, no control characters); checked against `protectedPaths`. |
| `items[].line` | no | Non-negative line number (`>= 0`; omit when unknown). |
| `items[].symbol` | no | Function, method, test, or job name (`<= 256` UTF-8 bytes). |
| `items[].summary` | yes | Non-empty human-readable description (`1..400` UTF-8 bytes). |
| `items[].evidence` | no | Supporting call stack, diff summary, or timing metric (`<= 512` UTF-8 bytes). |
| `items[].fixHint` | no | Suggested deterministic command or remediation hint (`<= 400` UTF-8 bytes). |

## Binding probes on a `Repository`

All six catalog routines ship inert (`maku.ogenki.io/catalog: "true"`) and default `probeArtifact` to `findings` and `probeFile` to `findings.json`, so each binding only needs `name`, `mode`, `cron`, and `probeWorkflow`:

```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: Repository
metadata:
  name: my-service
  namespace: maku
spec:
  factoryRef: default
  repository: acme/my-service
  maintainers:
    - alice
  checks:
    egress:
      - golang
  routines:
    - name: dead-code
      mode: draft
      cron: "0 4 * * 1,4"
      probeWorkflow: deadcode-go.yaml

    - name: flaky-tests
      mode: draft
      cron: "20 4 * * 1,4"
      probeWorkflow: flaky-tests-junit.yaml

    - name: tests-coverage-gaps
      mode: draft
      cron: "40 4 * * 2"
      probeWorkflow: coverage-gaps.yaml

    - name: ci-optimize
      mode: propose
      cron: "0 5 * * 1"
      probeWorkflow: ci-audit.yaml

    - name: codegen-drift
      mode: pr
      cron: "30 3 * * *"
      probeWorkflow: codegen-drift.yaml

    - name: vuln-triage
      mode: draft
      cron: "45 3 * * *"
      probeWorkflow: vuln-triage.yaml
      # Add `egress: [golang]` (subset of `spec.checks.egress`) when the agent run must fetch
      # updated modules from the Go module proxy during remediation:
      egress:
        - golang
```

If multiple probes share a single GitHub Actions workflow file, give each upload step a distinct artifact name and set `probeArtifact` on the corresponding binding.

## Least-privilege checklist for custom probes

- Set `permissions: {contents: read}` at workflow scope and pass `persist-credentials: false` to `actions/checkout`.
- Pin every third-party GitHub Action to a full 40-character commit SHA (`actions/checkout`, `actions/upload-artifact`).
- Bound runtime with `timeout-minutes: 15` and avoid cross-branch writable caches on probe jobs.
- Trigger at least one qualifying run on `main` (via `workflow_dispatch` from a listed maintainer or waiting for the first `schedule` tick) before testing with `maku routine run`.
