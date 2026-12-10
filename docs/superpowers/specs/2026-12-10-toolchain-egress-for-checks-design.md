# Toolchain egress for checks: run in the sandbox what CI runs

**Status:** design, 2026-12-10. Nothing here is built. **Source:** the web-access research's trace
analysis ([section 4](2026-12-10-agent-web-access-design.md#4-trace-analysis), PR #933). In 155
factory pull requests, 31 (20%) say a check did not run because a tool or a host was out of reach;
none shows a run that failed for lack of docs. **Builds on:**
[GitHub egress tightening](2026-11-26-github-egress-tightening-design.md) (the install window, option B).
**Scope:** maku (runctl, the AgentRun CRD, agent-checks, the factory config) and the three
repositories in the traces. **Not here:** the Docker suites (no Docker daemon under gVisor; they stay
`ciOnly`) and web research.

**Outcome.** A check that CI runs, and that needs only a pinned tool or an artefact named on the
default branch, runs in the sandbox too. The run's egress after the agent starts is unchanged. Every
new host is reachable only during the install window, before the agent starts.

## The gap, measured

| Cause | PRs | Repositories | Why it is out of reach today |
|---|---|---|---|
| `terraform` / `terraform-docs` not installed | 10 | terraform-aws-tailscale-subnet-router | The repository declares no checks: it has no `.github/agent-checks.yaml` and no `mise.toml`, so `agent-checks` exits 2 (`Undeclared`) and nothing installs. Even if declared, mise's terraform comes from `releases.hashicorp.com`, which no host set holds, and `terraform validate` needs providers from the registry. |
| Helm chart hosts (`task validate`, `task gates`, `task ci:validate`) | 9 | ai-native-ref, cloud-native-ref | Rendering every HelmRelease pulls charts from about 20 chart repositories: `ciOnly`, "about 20 chart hosts beyond the egress". |
| `cdn.jsdelivr.net` (`task docs`) | 8 | ai-native-ref | Hextra loads medium-zoom, flexsearch and mermaid from the CDN at build (`ciOnly`). #616's agent stubbed the assets by hand to build. |
| `hugo` or `mise` missing | 4 | ai-native-ref | Older runs, from before the install phase. Already fixed; no action. |
| Go archive, Go modules, `cosign`, OpenTofu providers, tflint plugins | 3 | runlore-kb, cloud-native-ref | cloud-native-ref's Hugo build: "Go's archive is on dl.google.com, beyond this repository's egress". Its terraform hooks: "OpenTofu provider and tflint plugin downloads beyond the egress". |

The causes overlap within a PR. **Target:** under 5% of factory PRs report a check as not run for a
missing tool or host, `ciOnly` Docker entries aside. Today the figure is 20%.

## Constraints

These are standing rules, and the design keeps all of them.

| Rule | Where | Consequence here |
|---|---|---|
| The platform names a run's egress, never the repository's own file (RC7) | `internal/factory/config/config.go`, `Checks.Egress` | A new host is added in the factory config, by an operator, not by `.github/agent-checks.yaml`. |
| The declaration is read from the default branch, never the agent's branch (RC2) | `agent_checks.py`, `refs/remotes/origin/HEAD` | So are the new prefetch commands, and they **run** from the default branch's tree (D3). |
| The pod's allow-list is immutable after create | `run-pod-policy.yaml` | Hosts are decided at create; nothing opens mid-run. |
| Install hosts close before the agent starts; no reopen | egress proxy, `POST /v1/close-install` | Every new host is install-only. The agent never reaches it. |
| Profiles are a closed enum, at most 4 per run | `AgentRunEgressProfile` (CRD), the XRD in cloud-native-ref, `checks.egress` validation | D1 changes this. |

## Options

| Option | Closes | Cost | Verdict |
|---|---|---|---|
| A. Add the hosts to run profiles (open for the whole run) | all | Every chart host, the CDN and HashiCorp stay reachable by the agent, so each is an exfiltration and payload channel. | rejected |
| B. **Install-only profiles, and prefetch commands in the install window** | tools, providers, charts named on the default branch, Hugo's remote assets | A profile kind; a `prefetch` list in the declaration; a default-branch worktree in the install phase. A chart or provider the agent's diff changes is still unfetchable, as with pins today. | **chosen** |
| C. In-cluster pull-through mirror (OCI and Helm charts, provider registry, a CDN cache) | all, including versions the diff changes | A new stateful service per artefact kind. Classic Helm repositories need an HTTP cache, not OCI. The mirror itself needs wide egress. | deferred: revisit if B leaves too many "changed by the diff" misses (M6 measures this) |
| D. Repository-side workarounds (vendor the CDN assets, commit providers' lock and cache) | the CDN; part of terraform | Per repository, and drifts from upstream | kept for the CDN as a fallback (D5) |

## Decisions

Recommendations, for the owner to confirm.

| # | Decision | Why |
|---|---|---|
| D1 | **Operator-defined install-only profiles.** runctl's `egressProfiles` entries gain a kind: `run` (today's) or `install`. An `install` profile's hosts go to `maku.ogenki.io/egress-install`, never to `maku.ogenki.io/egress`. The AgentRun enum becomes a name pattern, and runctl refuses a name its config does not define. The factory's `checks.egress` accepts the names the platform defines, and the 4-profile cap counts `run` profiles only. | RC7 holds: the platform names the hosts. The install window bounds them. Chart hosts are per repository, so a fixed enum cannot list them. |
| D2 | **Built-in install profiles:** `terraform` (`releases.hashicorp.com`, `registry.terraform.io`), `opentofu` (`registry.opentofu.org`; its providers redirect to GitHub release assets, already in the install set), `jsdelivr` (`cdn.jsdelivr.net`). Chart hosts get an operator-defined profile per repository, such as `anr-charts`. | Covers the 31 PRs' hosts. Chart sets are each repository's own. |
| D3 | **`prefetch:` in `.github/agent-checks.yaml`**: commands run in the install phase after `mise install`, bounded by the install ceiling, from a **worktree of the default branch's commit**, with the tool cache directories (`TOOLCHAIN`) shared with the later steps. Examples: `tofu init -backend=false` with `TF_PLUGIN_CACHE_DIR`, a chart pull into the render's cache, `hugo --quiet` to fill Hugo's `getresource` cache, `go mod download`. | The window is open only while repository code runs. Running it from the default branch means a run cannot plant a prefetch script that a later run of the same task executes with the window open. The declaration is already read from there (RC2). |
| D4 | **Changed by the diff:** an artefact the agent's diff adds or bumps is not in the cache. The step reports `artefact not prefetched: <name> (changed by this branch; CI checks it)`, as `agent-checks` reports a pin changed after the install. It is not retried. | Same rule as pins. No egress opens mid-run. |
| D5 | **The CDN:** prefetch through Hugo's cache (D3) if M1 shows Hextra's assets come through `resources.GetRemote` and Hugo keeps them under its cache directory. Otherwise ai-native-ref vendors the three assets (option D), and no host is added. | Hugo's remote-resource caching is unverified for Hextra's assets. |
| D6 | **`cilium` mode does not open install profiles.** A CNP cannot narrow itself on the harness's signal (see the [cilium-through-proxy spec](2026-11-26-cilium-egress-through-proxy-design.md)), so an install profile would stay open for the whole run. In `cilium` mode, runctl leaves install profiles out, the prefetch reports "install hosts not available in cilium mode", and those parts stay `ciOnly` until that spec ships. | Opening chart hosts and the CDN to the agent in `cilium` mode is option A by accident. |
| D7 | **Undeclared repositories are told, not silently skipped.** When `agent-checks` exits 2, the run's sandbox note in the PR says the repository declares no checks, and links the onboarding page. | terraform-aws-tailscale-subnet-router's 10 PRs each said "terraform is not installed", and nobody was told that the fix was a file in the repository. |
| D8 | **Measure skipped checks.** `agent-checks` records each part it could not run, with a closed reason: `tool_missing`, `host_unreachable`, `changed_by_branch`, `undeclared`, `ci_only`. The factory counts them per run and outcome. | Replaces section 4's text search with a number, and tracks the 5% target. |

The web-access research left one question open: whether a repository's tool hosts belong in its own
file or in the platform's profiles. D1 settles it with the platform's profiles, under RC7.

## Flow

```mermaid
sequenceDiagram
  participant RC as run-controller
  participant H as harness (agent-checks)
  participant P as egress proxy
  RC->>RC: egress = run profiles; egress-install = GitHub release hosts + install profiles (D1)
  H->>P: mise install (pinned tools)
  H->>H: git worktree add <default-branch commit> (D3)
  H->>P: prefetch: tofu init / chart pull / hugo cache (install hosts open)
  H->>P: POST /v1/close-install
  H->>P: self-check CONNECT → 403 install_closed
  H->>H: start the agent; steps read the caches; a changed artefact → changed_by_branch (D4)
```

## What this does not close

- **A chart, provider or Hugo asset the diff changes** still runs only in CI (D4). Option C is the
  answer if M6 finds this common.
- **The Docker suites** stay `ciOnly`.
- **`cilium` mode** gains nothing until the cilium-through-proxy spec ships (D6).
- **Supply chain.** Prefetched charts and providers are whatever the default branch pins. Providers
  are checked against `.terraform.lock.hcl` when one is committed; charts carry no checksum unless
  they are OCI with a digest. This is unchanged from CI, which fetches the same artefacts.

## Plan

Each task is one pull request with its tests. M tasks are in maku; R tasks are in the repositories.

| # | Task | Done when |
|---|---|---|
| M1 | **Measure.** Hosts per phase for the three repositories' CI-only parts, from a run with the proxy in `kubernetes` mode and a permissive drill config; whether Hextra's assets land in Hugo's cache (D5) | a host table per repository; D5 settled |
| M2 | **Install profiles (D1, D2).** `egressProfiles` entries with a kind; `Egress()` and the install annotation split by kind; the AgentRun enum becomes a pattern plus a runctl check; `checks.egress` validation reads the platform's names; the XRD in cloud-native-ref follows | config, golden and envtest cases: an install profile never in `egress`; unknown names refused; the cap counts `run` profiles |
| M3 | **The cilium-mode exclusion (D6)** | a runctl test: cilium mode, install profile requested → left out, with a note |
| M4 | **`prefetch:` (D3, D4).** Declaration schema; the default-branch worktree; runs after `mise install`, before close; shared caches; `changed_by_branch` reporting | `test_agent_checks.py`: runs from the default-branch tree, not the work tree; bounded; a failure does not start the agent with the window open |
| M5 | **Reasons and the undeclared note (D7, D8).** Skipped-check records; the sandbox note for exit 2; the factory's count | reconciler and narrate tests; `sandboxnote_test.go` gains the undeclared case |
| M6 | **Docs.** The egress page, the onboarding page (`agent-checks.yaml`, `mise.toml`, `prefetch`), `docs/upgrading.md` for the enum change | `task docs` passes |
| R1 | **terraform-aws-tailscale-subnet-router:** add `mise.toml` (terraform, terraform-docs), `.github/agent-checks.yaml` (fmt, validate, docs) with `prefetch: terraform init -backend=false`; the factory config gives it the `terraform` profile | a factory run reports fmt and validate as run |
| R2 | **ai-native-ref:** a chart profile and a `prefetch` render; `jsdelivr` or vendored assets per D5; remove the matching `ciOnly` entries | its next three factory PRs list no chart or CDN skip |
| R3 | **cloud-native-ref:** the `golang` profile for the Hugo build; `opentofu` and the tflint plugin host for its terraform hooks; a chart profile; remove the matching `ciOnly` entries | as R2 |

**Latency.** Prefetch adds to the install phase, which the agent waits for. M1 times it. If the p50
grows by more than about 60 s, the follow-up is the toolchain cache shared across runs that the
egress-tightening spec already names (keyed by `mise.toml` and the prefetch inputs).
