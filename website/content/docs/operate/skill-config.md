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
| `maxConcurrent` | scans in flight, 1 to 4; default 2 |
| `timeout` | one scan, 30 s to 10 min; default 180 s |
| `maxInputBytes` | the skill input a scan reads, up to 8 MiB; default 4 MiB |
| `isolation` | `cilium` (default) or `networkpolicy` |

There is no model key: the scan is static only. The merger App needs `statuses: write`, and a ruleset
must require `maku/skill-scan` from it.

**`skills.trustedSources`** (the factory) lists up to 8 public repositories a skill draft may adapt:

```yaml
skills:
  trustedSources:
    - repo: owner/skills
      ref: main        # optional: a branch or tag; default branch if empty
      path: skills     # optional: the directory holding one directory per skill
```

Each is read pinned to a commit when the draft starts, names and descriptions only. Public
repositories only: a private one is never read. Visibility is cached for 10 minutes, so a source made
private is still read until the cache expires.
