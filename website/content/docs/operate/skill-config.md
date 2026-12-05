---
title: "Skill recommendations, the scan and trusted sources"
weight: 45
description: "The broker's human.skillRecommendations and the factory's skillScan and skills.trustedSources blocks: keys, defaults and limits."
diataxis: operations
---

# Skill recommendations, the scan and trusted sources

Three optional blocks, all off until set.

**`human.skillRecommendations`** (the broker) turns on **Find more** on the Skills tab. Without it the
rule cards still show.

Find more also needs the factory App: it reads each repository's visibility through the App to
pick the public or the internal route. Without the App every repository reads as private, and Find
more answers 403. With `human.skillRecommendations` set, the maku chart mounts
`broker.factoryApp.existingSecret` (`agent-factory-github` by default) in mode `local` too, so
`task demo` needs no extra values. The chart names the mount in `ROOMS_VISIBILITY_GITHUB_APP_DIR`,
which arms read-only uses alone (visibility, and the planner's file-existence check with
`human.intake.plan` on): the access reads, the web start's issue filing and the verdict
poster stay off unless `ROOMS_GITHUB_APP_DIR` is set. A values file whose `broker.extraEnv` already
sets either variable keeps its own mount.

The visibility read calls `api.github.com` on 443. In `networkPolicies.mode: cilium` the chart opens
that host alone. In mode `kubernetes` a NetworkPolicy cannot name a host, so the chart opens nothing:
set `broker.factoryApp.publicEgress: true`, which opens every public address on 443, or use mode
`cilium`, or give `broker.networkPolicy.extraEgress` GitHub's address ranges.

| Key | Meaning |
|---|---|
| `url` | the model gateway's chat/completions route |
| `apiKeyFile` | the client's bearer, read at use |
| `model` | `tier-light`, `tier-standard` or `tier-frontier`; default `tier-standard` |
| `dailyPasses` | passes over all repositories per UTC day; default 20 |
| `internal` | the governed route for a non-public repository; without it such a repository is refused before any call |

**`skillScan`** (the factory) scans skill pull requests; see [Security scan](../use/skill-security-scan.md).

| Key | Meaning |
|---|---|
| `enabled` | turns the scan on; then `image` is required |
| `image` | the scanner, pinned by digest: `name@sha256:<64 hex>` |
| `namespace`, `serviceAccount`, `runtimeClassName` | where and as whom the Jobs run; the factory's namespace and `maku-skill-scan` by default |
| `maxConcurrent` | the cap on scan Jobs in flight, 1 to 4; default 2. Scans run one at a time today, so a value above 1 has no effect yet |
| `timeout` | one scan, 30 s to 10 min; default 180 s |
| `maxInputBytes` | the skill input a scan reads, up to 8 MiB; default 4 MiB |
| `isolation` | `cilium` (default) or `networkpolicy` |

There is no model key: the scan is static only. The merger App needs `statuses: write`, and a ruleset
must require `maku/skill-scan` from it. With the scan on, the factory asks the merger App for
`statuses: write`, so an App not granted it fails every merger call. Every repository needs
`merge.mergerLogin`.

Set the block under the `maku-factory` chart's `config:` value. The image is
`ghcr.io/smana/maku-skillspector`, pinned by digest:

```yaml
config:
  skillScan:
    enabled: true
    image: ghcr.io/smana/maku-skillspector@sha256:<digest>
    namespace: maku-skill-scan   # recommended: a namespace for the scans only
    isolation: cilium   # or networkpolicy
```

Give the scans their own `namespace`. The factory's Role there lists pods and reads pod logs, and
Kubernetes cannot narrow either rule to the scan's pods: in the factory's own namespace it would
read every pod's logs. The chart does not create the namespace.

With `enabled: true`, the chart renders these objects in the scan namespace:

| Object | Name | Purpose |
|---|---|---|
| ServiceAccount | `maku-skill-scan`, or `serviceAccount` | the Jobs' account: no binding, no token mounted |
| Role and RoleBinding | `agent-factory-skill-scan` | lets the factory create, get and delete Jobs, list pods, read pod logs and get the deny policy by name; in a dedicated `namespace`, also create and delete ConfigMaps, the scans' input (in the factory's namespace its own Role already covers them) |
| `CiliumNetworkPolicy` (`cilium`) or `NetworkPolicy` (`networkpolicy`) | `maku-skill-scan-deny` | denies scan pods all ingress and egress |

The factory starts no scan unless the deny policy exists. A scan that cannot start (no deny policy,
a Kubernetes API error) posts no verdict: `maku/skill-scan` stays pending, which blocks the merge
where the check is required, and the factory retries after a backoff of one minute, doubling to an
hour. Each such try is logged with `code=not_run` and counted in
`maku_factory_skill_scans_total{outcome="not_run"}`. Use `networkpolicy` on a cluster without Cilium: it denies traffic only where the CNI
enforces Kubernetes NetworkPolicy.

**`skills.trustedSources`** (the factory) lists up to 8 public repositories a skill draft may adapt.
Like `skillScan`, it sits under the chart's `config:` value:

```yaml
config:
  skills:
    trustedSources:
      - repo: owner/skills
        ref: main        # optional: a branch or tag; default branch if empty
        path: skills     # optional: the directory holding one directory per skill
```

Each is read pinned to a commit when the draft starts, names and descriptions only. Public
repositories only: a private one is never read. Visibility is cached for 10 minutes, so a source made
private is still read until the cache expires.

A read that fails with a transient error (a GitHub 5xx or a network error) is tried again, three
tries in all, with a backoff of 1 s and then 2 s, all within the draft's 20 s bound. A source is
pinned only once it is read completely, its listing and every `SKILL.md`. A source still failing is
not pinned: the brief names it on one line, `Trusted sources: unavailable this run (<repo>: <code>)`,
and the task records the same text in its `maku.ogenki.io/skill-sources-unavailable` annotation. When
no other source lists a skill, the run writes the skill fresh and says so in its pull request. The
next draft of the task reads every source not yet pinned again; a pinned one stays at its commit. A
source GitHub refuses (not found, private, a ref that names nothing, a renamed repository) or rate
limits is not tried again within the draft: the brief names it unavailable.
