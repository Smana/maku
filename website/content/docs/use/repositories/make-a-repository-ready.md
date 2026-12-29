---
title: "Make a repository ready"
weight: 20
description: "Configure the three default-branch files so task agents run your repository's own build and test checks inside the sandbox before opening a pull request."
diataxis: how-to
aliases:
  - /docs/make-a-repository-ready/
  - /docs/use/make-a-repository-ready/
---

A task's agent works in a sandbox. Before it pushes, it runs your repository's own checks there, so the
pull request you read has already been built and tested. Three files on the default branch make that
possible. Without them, a run still opens a pull request, but nothing in the sandbox tested it.

`maku repo check owner/name` warns when any of the three — or an acceptance-check issue template under
`.github/ISSUE_TEMPLATE/` (the readiness checks shared with the repository's **Suggestions** tab) — is missing.

## What the sandbox gives a run

| It has | It does not have |
|---|---|
| One platform image with `git`, `bash`, `mise` and Python (or a per-repository runtime image when configured) | Docker, or a service your platform team has not added ([below](#services)) |
| GitHub, and the package registries the platform grants the repository: PyPI, npm, the Go proxy, crates.io, Maven Central and Gradle (`maven`), Node's downloads (`node`) | A private feed, or any other host |
| 2 CPU and 4 GiB by default (4 or 8 CPU and 8 or 16 GiB when configured), 10 GiB of scratch | More than 15 minutes for checks |
| 8 minutes of checks by default, 15 at most | Your CI's secrets |

The platform team grants the registries on the repository's `Repository` object
([`checks`]({{< relref "/docs/reference/config.md" >}})); your files never name a host. GitHub's
release downloads, Sigstore's root of trust (`tuf-repo-cdn.sigstore.dev`, which verifies a tool
whose release is attested) and any install-only allow-lists (`terraform`, `opentofu`, `jsdelivr`, or
operator-defined chart host sets) are open only while the sandbox installs your pinned tools and runs
`prefetch`, before the agent starts (with `maven`, so is `mise-java.jdx.dev`, where mise looks up
Java versions): a tool or artefact the agent tries to download later is refused, so pin tools in
`mise.toml` and warm caches in `prefetch`. Install-only allow-lists require `kubernetes` network
mode; in `cilium` mode they are omitted and `prefetch` notes that install hosts are unavailable.

### A bigger pod, or your own image {#runtime}

When the default image or pod is too small, the platform team sets the repository's `runtime` on
its `Repository` object: `size: small` (the default), `medium` or `large`, and an `image` of your
own, built `FROM` the harness image and pinned by digest (`registry/name@sha256:…`). The run's
network stays what the registries above allow. Prefer `mise.toml` for tools: an image is for what
`mise` cannot install.

### Services your tests need {#services}

The platform team can add a loopback Postgres or Redis service (`runtime.services`) to a
repository's runs. It listens on `127.0.0.1` only, starts empty for each run, and your checks reach
it through `DATABASE_URL` (`postgres://maku@127.0.0.1:5432/maku`) or `REDIS_URL`. Create your
schema in the test setup.

## The three files

### `mise.toml`: the tools

The sandbox installs exactly the versions pinned here before it runs a step. Pin every tool a check runs:

```toml
[tools]
go = "1.27.4"
golangci-lint = "2.14.0"
```

### `.github/agent-checks.yaml`: what the sandbox runs when an implementer finishes {#agent-checks}

The fast subset of your CI. The sandbox reads it from the default branch only, so a branch cannot change
what it is held to. Every workflow (`quick`, `standard`, `careful`) runs the steps the diff selects once
per implementer head, hands a failure back once in the same pod, publishes the result to the room and the
pull request's Evidence comment, and quotes it in the reviewer's brief.

```yaml
version: 1
timeoutMinutes: 12            # the whole run, 15 at most
tools: [go, golangci-lint]    # each pinned in mise.toml
definedBy: [mise.toml, go.mod, .golangci.yaml]
steps:
  - {name: build, run: go build ./..., ci: test, stopOnFailure: true}
  - {name: unit, run: go test -short ./..., ci: test}
  - {name: lint, run: golangci-lint run, ci: lint}
  - {name: docs, run: ./scripts/check-docs.sh, ci: docs, paths: ['\.md$']}
ciOnly:
  - {check: test, part: "container image build", why: "it needs Docker"}
```

| Key | Means |
|---|---|
| `steps` | Up to 32 steps, each run with `bash -c` in the repository's root. `ci` names the CI check the step stands for. `stopOnFailure` skips the later steps when this one fails. Optional `paths` is a list of RE2 regular expressions matched against paths changed since the merge-base (plus uncommitted tracked changes): when set, the step runs only if at least one pattern matches; when omitted, the step always runs. Pass `agent-checks --all` to run every step regardless of `paths` |
| `tools` | The `mise.toml` tools the steps need |
| `prefetch` | Optional list of up to 16 commands run during the install phase after `mise install`, from a detached worktree of the default branch, while install-only hosts are open (for example `terraform init -backend=false` or `go mod download`). Shared caches (`TF_PLUGIN_CACHE_DIR`, `HELM_CACHE_HOME`, `HUGO_CACHEDIR`, `GOPATH`, `XDG_CACHE_HOME`) live under `/workspace/.toolchain`. An artefact changed by the branch is reported as `changed_by_branch` and verified by CI |
| `definedBy` | Files that change how the checks behave. Touching one disables `paths` selection so every step runs, and marks the result unverified until CI runs |
| `ciOnly` | What the sandbox cannot run, and why. Each entry has exactly `check`, `part` and `why` |
| `tests` | Where a tester may write tests first (`paths`, `runner`); optional |

**Skipping a step at run time:** a step script that exits `77` is reported as `skip` rather than `fail`, with
its last non-empty output line (up to 200 characters) recorded as the reason. A `skip` does not fail the run,
does not trigger `stopOnFailure`, and never starts a fix round. For example:
`command -v docker >/dev/null || { echo 'needs Docker'; exit 77; }`.

**What belongs in `ciOnly`:** anything that needs Docker, a service your runs do not get, a secret, a host
outside the registries above, or a long time. List it rather than leave it out: the first comment of every
task names these steps, and says that CI is the judge of a merge.

A test that needs a service should skip, not fail, when the service is absent (for example, skip when
`DATABASE_URL` is unset). The sandbox removes `CI` from a step's environment so such tests skip.

### `AGENTS.md`: how to work in this repository {#agents-md}

A few lines: how to build, test and lint, where things live, and what a change must come with.

Every run gets this file in its rules, whichever coding agent it uses, as it is **merged on the default branch**:
a change to it applies once it is merged, and a pull request never changes the rules of its own review. Maku
passes the first 32 KiB. With no `AGENTS.md`, it passes `CLAUDE.md` instead.

An `AGENTS.md` in a subfolder is listed to the agent, which reads it before it works there. A run ignores a
coding agent's own settings in the repository, such as `opencode.json`.

## Worked files

One ready repository per stack, under [`examples/agent-ready/`](https://github.com/Smana/maku/tree/main/examples/agent-ready):

| Stack | Steps | `ciOnly` | Registry the platform grants |
|---|---|---|---|
| [Go](https://github.com/Smana/maku/tree/main/examples/agent-ready/go) | build, unit, lint | integration tests on Postgres | `golang` |
| [Node](https://github.com/Smana/maku/tree/main/examples/agent-ready/node) | `npm ci`, `tsc`, Vitest, ESLint | Playwright | `npm`, `node` |
| [Python](https://github.com/Smana/maku/tree/main/examples/agent-ready/python) | `uv sync`, pytest, ruff | warehouse tests (DuckDB fixtures run instead) | `pypi` |
| [JVM](https://github.com/Smana/maku/tree/main/examples/agent-ready/jvm) | `./mvnw` resolve, unit tests offline | Testcontainers | `maven` |

## Check it {#check-it}

Lint the factory's files in your checkout before you push them, offline:

```bash
maku repo lint                 # .github/maku.yaml, .github/agent-checks.yaml, steering notes, upkeep prompts
maku repo lint --base main     # also says what the change does to the factory's behaviour
```

It exits `0` when clean, `1` on findings (file, line and fix), `2` on a usage error; `--json` for CI.
Your editor can check the same files as you type: start each with its JSON Schema.

```yaml
# yaml-language-server: $schema=https://maku.build/schemas/v1alpha1/agent-checks.schema.json
version: 1
```

| File | Schema |
|---|---|
| `.github/maku.yaml` | `https://maku.build/schemas/v1alpha1/agent-factory.schema.json` |
| `.github/agent-checks.yaml` | `https://maku.build/schemas/v1alpha1/agent-checks.schema.json` |

A pull request that changes one of these files also gets a `maku/config` status: red, with a
comment naming the file and line, when a file no longer parses. Your platform can make it run on
every head, so a ruleset can require it.

Once merged, ask your platform team to run `maku repo check acme/my-service`:

```text
PASS  readiness      .github/agent-checks.yaml, mise.toml and AGENTS.md are on the default branch (with an acceptance check issue template)
```

A missing file prints `WARN  readiness      missing on the default branch: …` and the fix for the first one.
For a repository's cluster access from a run, see [Cluster tools]({{< relref "/docs/install/cluster-tools.md" >}}).
