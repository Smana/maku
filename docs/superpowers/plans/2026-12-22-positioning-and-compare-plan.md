# Headline and Compare page: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A visitor reads in one sentence what sets Maku apart, finds one thing to do, and gets an honest, sourced answer to "why this and not Optio, Kelos, Kora, Hive or Copilot?".

**Architecture:** The comparison is data (`website/data/compare.json`), rendered by a Hugo shortcode that fails the build when a claim has no source. Two small lints join the gate: one for sentences the site may not contain, one build test for the data. A monthly workflow opens an issue when the readings get old.

**Tech Stack:** Hugo 0.168 with the Hextra theme, bash with shellcheck, jq, yq, GitHub Actions, GoatCounter's script (ISC).

**Spec:** [`docs/superpowers/specs/2026-12-22-positioning-and-compare-design.md`](../specs/2026-12-22-positioning-and-compare-design.md). Decisions C1 to C6 are fixed there. Reader pages never cite them.

## Global Constraints

- **Needs two other plans merged first:** the [public record](2026-12-22-maku-on-maku-plan.md) (Tasks 1 and 2: the partial `record-headline.html`, the CSS class `maku-table`, `hack/site-data_test.sh`) and the [public trust](2026-12-22-public-trust-plan.md) plan (Task 4: `MAINTAINERS.md` and the issue form `comparison.yaml`, which the page links to). Discussions must be on. **The headline never ships before the record page.**
- One branch, `docs/compare`, and one PR for Tasks 1 to 3; a second PR for Task 4 and a third for Task 5. Conventional Commits, in English, squash-merged. **No `Co-Authored-By` trailer and no "Generated with" line.**
- The headline, word for word: "The open-source software factory for Kubernetes, where agents earn the right to merge."
- A claim about another project links to that project's own page or file; a GitHub file link names a commit. Unknown is "Not found in their docs", never "no". No star counts.
- The page says that the other projects were read, not run.
- Reader pages: internal links through `{{< relref >}}`, no design ids, no cluster names. An explanation holds 4,000 words at most.
- Never run a command with `HOME=...` or `env -i`. `task check` exits 0 before each PR.

## Verified before planning

Everything below was built as four commits in a scratch clone, on top of the two plans it depends on. The diffs are those commits.

| Question | Answer |
|---|---|
| Does the site build? | Yes, in about a second. `task docs`, `hack/site-check.sh`, `hack/site-data_test.sh`, `hack/claims.sh` and `hack/site-stale_test.sh` pass on the result |
| Do old links survive? | `/docs/concepts/alternatives/` redirects to `design-choices/`; every anchor is unchanged |
| Does it read on a phone? | Checked in Chromium at 360 px and 1280 px: no page overflow, the table scrolls in its own box, its first column does not move, the button is visible without scrolling |
| Does the claims lint bite? | It names five lines on today's pages: `website/content/_index.md:3`, `website/hugo.yaml:77`, `website/layouts/home.html:12`, `:39` and `:83` |
| When were the others read? | 22 December 2026, at the commits in `compare.json`. **Read again any product that is over 45 days old when this merges** (Task 5's script lists them) |
| Is the workflow valid? | `actionlint` 1.7.12 passes. It has not run on GitHub |
| **Not run** | `task check` as a whole; GoatCounter with a real code; any of the other products |

## Spec deviations

| Spec | Here | Why |
|---|---|---|
| C6: `params.analytics.goatcounter`, and an exception in `hack/site-check.sh` | The theme's own setting, `params.analytics.goatCounter.code`, with its partial overridden. No exception | Hextra already has the hook, for production builds only. `site-check.sh` forbids outside fonts and styles, not this |
| C4, rule 5: a separate check | The site build itself refuses a bad cell, and `hack/site-data_test.sh` proves that it does | One place for the rule |
| C1: a test for the first four sentences | All five are refused. Decision records and the upgrade guide are skipped: they are history | A slogan is as easy to catch as a false claim |
| Not in the spec | The homepage strip said "Any LLM & harness"; it now says "Any LLM, with OpenCode or OpenHands" | The Compare page would contradict it |

---

### Task 1: Compare page, from sourced data

**Files:**
- Create: `website/data/compare.json`, `website/layouts/_shortcodes/compare.html`, `website/content/docs/concepts/compare.md`
- Rename: `website/content/docs/concepts/alternatives.md` to `design-choices.md`
- Modify: `website/content/docs/concepts/_index.md`, `website/content/docs/status.md:36`, `website/content/docs/decisions/0041-agent-sandbox-gvisor-al2023.md:11`, `website/content/docs/decisions/0062-agent-runtime-remains-agent-sandbox.md:11`, `website/assets/css/custom.css`
- Test: `hack/site-data_test.sh`

**Interfaces:**
- Consumes: the CSS class `maku-table` and `hack/site-data_test.sh` from the public record plan.
- Produces: `{{< compare "open" "label" >}}` and `{{< compare "hosted" "label" >}}`; `compare.json` as `{open: {products, rows}, hosted: {products, rows}}`, where a product is `{key, name, repo, commit, checked}` and a cell is `{text, doc}`, `{text, file, line}`, `{text, url}` or `{none: true}`.

- [ ] **Step 1: Extend the failing test**

```diff
--- a/hack/site-data_test.sh
+++ b/hack/site-data_test.sh
@@ -1,7 +1,7 @@
 #!/usr/bin/env bash
 # SPDX-License-Identifier: Apache-2.0
-# The Record page is rendered from website/data/record.json: a figure nobody could read is printed as
-# "not measured", never 0, and an earlier month stays on the page. It builds a copy of website/ with the
-# data changed.
+# The Compare and Record pages are rendered from website/data: a claim about another project without a
+# source, an unpinned GitHub link or a missing cell fails the site build, and a figure nobody could read
+# is printed as "not measured", never 0. Each case builds a copy of website/ with one thing changed.
 set -euo pipefail
 repo=$(cd "$(dirname "$0")/.." && pwd)
@@ -16,4 +16,23 @@ data="$tmp/website/data"
 
 build() { (cd "$tmp/website" && HUGO_ENABLEGITINFO=false hugo --destination "$tmp/site") > "$tmp/log" 2>&1; }
+# refuses NAME JQ WANT: compare.json changed by JQ must fail the build with WANT in its message.
+refuses() {
+  jq "$2" "$repo/website/data/compare.json" > "$data/compare.json"
+  if build; then echo "FAIL: the build passed with $1" >&2; exit 1; fi
+  grep -qF -- "$3" "$tmp/log" || { echo "FAIL: $1: want \"$3\" in:" >&2; cat "$tmp/log" >&2; exit 1; }
+}
+
+build || { cat "$tmp/log" >&2; exit 1; }
+page="$tmp/site/docs/concepts/compare/index.html"
+grep -q 'Not found in their docs' "$page" || { echo "FAIL: an unknown cell is not named as such" >&2; exit 1; }
+grep -q 'blob/a0ce671851d1eff684378c517592a795327a2cfd/docs/merge-confirmation.md#L8' "$page" ||
+  { echo "FAIL: a file link is not pinned to its commit" >&2; exit 1; }
+[ -f "$tmp/site/docs/concepts/alternatives/index.html" ] || { echo "FAIL: the old Alternatives address is gone" >&2; exit 1; }
+
+refuses "a claim without a source" 'del(.open.rows[0].cells.optio.file)' 'a claim needs its source'
+refuses "a missing cell" 'del(.open.rows[0].cells.kora)' 'has no cell for'
+refuses "an unpinned GitHub link" \
+  '.open.rows[0].cells.hive = {text: "x", url: "https://github.com/hivecommons/hive/blob/v6/README.md"}' 'pin the GitHub link'
+cp "$repo/website/data/compare.json" "$data/compare.json"
 
 jq '.months[0].cost.median_finished_usd = null | .months += [.months[0] | .month = "2026-11"]' \
```

- [ ] **Step 2: Run it to see it fail**

Run: `bash hack/site-data_test.sh`
Expected: FAIL, `grep: …/docs/concepts/compare/index.html: No such file or directory`, then `an unknown cell is not named as such`

- [ ] **Step 3: Write the shortcode**, `website/layouts/_shortcodes/compare.html`:

```html
{{- /* Renders one table of data/compare.json: {{< compare "open" >}} or {{< compare "hosted" >}}.
A cell is {text, doc} for a page of this site, {text, file, line} for a file at the product's pinned
commit, {text, url} for any other page, or {none: true}. Anything else fails the build, and so does a
GitHub file link that names no commit (Maku's own files excepted). */ -}}
{{- $name := .Get 0 -}}
{{- $t := index hugo.Data.compare $name -}}
{{- if not $t }}{{ errorf "compare: no table %q in data/compare.json (%s)" $name .Position }}{{ end -}}
{{- $page := .Page -}}
{{- $oldest := "9999-99-99" -}}
{{- range $t.products }}{{ with .checked }}{{ if lt . $oldest }}{{ $oldest = . }}{{ end }}{{ end }}{{ end -}}
<div class="maku-table" role="region" aria-label="{{ .Get 1 }}" tabindex="0">
<table>
<thead><tr><th scope="col"><span class="maku-sr-only">Question</span></th>
{{- range $t.products }}<th scope="col">{{ with .repo }}<a href="{{ . }}">{{ end }}{{ .name }}{{ if .repo }}</a>{{ end }}</th>{{ end -}}
</tr></thead>
<tbody>
{{- range $row := $t.rows }}
<tr><th scope="row">{{ $row.label }}</th>
{{- range $p := $t.products -}}
  {{- $c := index $row.cells $p.key -}}
  {{- $href := "" -}}
  {{- if not $c -}}
    {{- errorf "compare: %s has no cell for %q" $p.name $row.label -}}
  {{- else if $c.none -}}
  {{- else if not $c.text -}}
    {{- errorf "compare: %s, %q: a cell needs text, or none" $p.name $row.label -}}
  {{- else if $c.doc -}}
    {{- $href = relref $page $c.doc -}}
  {{- else if and $c.file $c.line $p.commit -}}
    {{- $href = printf "%s/blob/%s/%s#L%v" $p.repo $p.commit $c.file $c.line -}}
  {{- else if $c.url -}}
    {{- $href = $c.url -}}
    {{- if and (findRE `github\.com/[^/]+/[^/]+/(blob|tree)/` $href) (not (findRE `github\.com/([^/]+/[^/]+/(blob|tree)/[0-9a-f]{40}/|Smana/maku/)` $href)) -}}
      {{- errorf "compare: %s, %q: pin the GitHub link to a commit: %s" $p.name $row.label $href -}}
    {{- end -}}
  {{- else -}}
    {{- errorf "compare: %s, %q: a claim needs its source" $p.name $row.label -}}
  {{- end -}}
<td>{{ if $href }}<a href="{{ $href }}">{{ $c.text }}</a>{{ else }}<span class="maku-table-none">Not found in their docs</span>{{ end }}</td>
{{- end -}}
</tr>
{{- end }}
</tbody>
</table>
</div>
<p class="maku-table-note">Read on {{ $oldest | time.Format ":date_long" }}. Each cell links to what it was read from.</p>
```

- [ ] **Step 4: Write the data**, `website/data/compare.json`:

```json
{
  "open": {
    "products": [
      {
        "key": "maku",
        "name": "Maku"
      },
      {
        "key": "optio",
        "name": "Optio",
        "repo": "https://github.com/jonwiggins/optio",
        "commit": "a0ce671851d1eff684378c517592a795327a2cfd",
        "checked": "2026-12-22"
      },
      {
        "key": "kelos",
        "name": "Kelos",
        "repo": "https://github.com/kelos-dev/kelos",
        "commit": "e53c31a6534efdec051e54de31274dd19ca22293",
        "checked": "2026-12-22"
      },
      {
        "key": "kora",
        "name": "Kora",
        "repo": "https://github.com/runkora/kora",
        "commit": "d94a966aae0b5fccbf18ef9d841b6d9293ac39d3",
        "checked": "2026-12-22"
      },
      {
        "key": "hive",
        "name": "Hive",
        "repo": "https://github.com/hivecommons/hive",
        "commit": "246142951c80271dfbd095f281f08a80dc9e95fa",
        "checked": "2026-12-22"
      }
    ],
    "rows": [
      {
        "label": "Who merges",
        "cells": {
          "maku": {
            "text": "You, until you promote that type of change",
            "doc": "/docs/use/automation/merge-policies.md"
          },
          "optio": {
            "text": "You, or auto-merge once CI passes, switched on per repository or task",
            "file": "docs/merge-confirmation.md",
            "line": 8
          },
          "kelos": {
            "text": "A person, through GitHub's branch protection",
            "file": "docs/integration.md",
            "line": 124
          },
          "kora": {
            "text": "A person",
            "file": "README.md",
            "line": 16
          },
          "hive": {
            "text": "The agents, on green CI, at the highest autonomy level; a person below it",
            "file": "src/docs/acmm-policy-matrix.md",
            "line": 75
          }
        }
      },
      {
        "label": "After a bad merge",
        "cells": {
          "maku": {
            "text": "Opens the revert, and pauses that type of change after repeated reverts",
            "doc": "/docs/concepts/factory.md"
          },
          "optio": {
            "none": true
          },
          "kelos": {
            "none": true
          },
          "kora": {
            "none": true
          },
          "hive": {
            "text": "A person stops the agents and reverts, following its guide",
            "file": "src/docs/running-at-level-6.md",
            "line": 5
          }
        }
      },
      {
        "label": "Spending limit",
        "cells": {
          "maku": {
            "text": "Dollars per run, task, person and day; the gateway refuses the next call",
            "doc": "/docs/reference/budgets.md"
          },
          "optio": {
            "text": "New work waits once a budget is reached; running work may finish",
            "file": "docs/usage.md",
            "line": 92
          },
          "kelos": {
            "text": "A daily dollar budget holds new tasks; it does not stop a running one",
            "file": "examples/14-task-budget/README.md",
            "line": 44
          },
          "kora": {
            "text": "Dollars per run, person or team; its gateway refuses the call and the run stops",
            "file": "docs/guides/set-budgets.md",
            "line": 28
          },
          "hive": {
            "text": "A seven-day token budget that holds back tasks",
            "file": "src/docs/security-model.md",
            "line": 730
          }
        }
      },
      {
        "label": "Isolation of a run",
        "cells": {
          "maku": {
            "text": "gVisor for public repositories, a microVM for internal ones, by default",
            "doc": "/docs/concepts/sandboxing.md"
          },
          "optio": {
            "text": "Pods; a sandbox runtime such as gVisor is an option, off by default",
            "file": "docs/agent-policy.md",
            "line": 7
          },
          "kelos": {
            "text": "A pod per task; a sandbox runtime is an option",
            "file": "docs/reference.md",
            "line": 39
          },
          "kora": {
            "text": "The agent is confined with Landlock; its commands run in a separate sandbox",
            "file": "docs/architecture/agent-execution.md",
            "line": 21
          },
          "hive": {
            "text": "Agents share one container by default; one container per task is an option",
            "file": "src/docs/security-self-assessment.md",
            "line": 189
          }
        }
      },
      {
        "label": "Record of what happened",
        "cells": {
          "maku": {
            "text": "An append-only log that the broker cannot rewrite",
            "doc": "/docs/concepts/architecture.md"
          },
          "optio": {
            "text": "An action log, kept for a set number of days",
            "file": "docs/audit.md",
            "line": 7
          },
          "kelos": {
            "text": "Task records with their cost, as Kubernetes objects",
            "file": "examples/14-task-budget/README.md",
            "line": 40
          },
          "kora": {
            "text": "Ordered events, deleted after 30 days by default",
            "file": "docs/concepts/events.md",
            "line": 29
          },
          "hive": {
            "text": "An append-only log whose rows are chained by hash",
            "file": "src/docs/audit-log.md",
            "line": 64
          }
        }
      },
      {
        "label": "Agents that do the work",
        "cells": {
          "maku": {
            "text": "OpenCode, OpenHands",
            "doc": "/docs/reference/config.md"
          },
          "optio": {
            "text": "Claude Code, Codex, Copilot, Gemini, Cursor, OpenCode, Pi, OpenClaw",
            "file": "README.md",
            "line": 19
          },
          "kelos": {
            "text": "Claude Code, Codex, Gemini, OpenCode, Cursor, Copilot",
            "file": "README.md",
            "line": 39
          },
          "kora": {
            "text": "Claude Code, Codex, OpenCode",
            "file": "README.md",
            "line": 19
          },
          "hive": {
            "text": "Claude Code, Copilot, Codex, Antigravity, Goose, Bob",
            "file": "src/docs/security-self-assessment.md",
            "line": 155
          }
        }
      },
      {
        "label": "Where your code lives",
        "cells": {
          "maku": {
            "text": "GitHub",
            "doc": "/docs/install/github-apps.md"
          },
          "optio": {
            "text": "GitHub, GitLab, AWS CodeCommit",
            "file": "README.md",
            "line": 34
          },
          "kelos": {
            "text": "GitHub",
            "file": "README.md",
            "line": 93
          },
          "kora": {
            "text": "GitHub, GitLab",
            "file": "docs/guides/integrations.md",
            "line": 3
          },
          "hive": {
            "text": "GitHub; its GitLab and Gitea adapters are not production-ready",
            "file": "src/docs/security-self-assessment.md",
            "line": 155
          }
        }
      },
      {
        "label": "Talk to a run while it works",
        "cells": {
          "maku": {
            "text": "Yes: web, command line or Slack",
            "doc": "/docs/use/workflow/following-and-steering.md"
          },
          "optio": {
            "text": "Yes, between turns",
            "file": "docs/tasks.md",
            "line": 37
          },
          "kelos": {
            "text": "Yes, in a session, from a terminal or the web",
            "file": "README.md",
            "line": 92
          },
          "kora": {
            "text": "Yes: send a message or interrupt",
            "file": "docs/concepts/runs-and-sessions.md",
            "line": 56
          },
          "hive": {
            "text": "Yes, for runs a contributor hosts",
            "file": "CONTRIBUTING.md",
            "line": 84
          }
        }
      },
      {
        "label": "What you install",
        "cells": {
          "maku": {
            "text": "Sandbox nodes, a model gateway, an OIDC issuer, PostgreSQL and GitHub Apps",
            "doc": "/docs/install/_index.md"
          },
          "optio": {
            "text": "A Helm chart, or a script for a local cluster",
            "file": "README.md",
            "line": 132
          },
          "kelos": {
            "text": "One command, once cert-manager is there",
            "file": "README.md",
            "line": 122
          },
          "kora": {
            "text": "Istio, SPIRE, PostgreSQL and Redis, then its operator",
            "file": "docs/guides/prepare-your-cluster.md",
            "line": 3
          },
          "hive": {
            "text": "Kubernetes manifests",
            "file": "src/docs/kubernetes-deployment.md",
            "line": 31
          }
        }
      },
      {
        "label": "Who maintains it",
        "cells": {
          "maku": {
            "text": "One person",
            "url": "https://github.com/Smana/maku/blob/main/MAINTAINERS.md"
          },
          "optio": {
            "none": true
          },
          "kelos": {
            "none": true
          },
          "kora": {
            "text": "Four maintainers, one company",
            "file": "MAINTAINERS.md",
            "line": 5
          },
          "hive": {
            "text": "A CNCF Sandbox project, with adopters listed",
            "file": "README.md",
            "line": 159
          }
        }
      },
      {
        "label": "Licence",
        "cells": {
          "maku": {
            "text": "Apache-2.0",
            "url": "https://github.com/Smana/maku/blob/main/LICENSE"
          },
          "optio": {
            "text": "MIT",
            "file": "LICENSE",
            "line": 1
          },
          "kelos": {
            "text": "Apache-2.0",
            "file": "LICENSE",
            "line": 1
          },
          "kora": {
            "text": "Apache-2.0",
            "file": "LICENSE",
            "line": 1
          },
          "hive": {
            "text": "Apache-2.0",
            "file": "LICENSE",
            "line": 1
          }
        }
      }
    ]
  },
  "hosted": {
    "products": [
      {
        "key": "copilot",
        "name": "GitHub Copilot",
        "checked": "2026-12-22"
      },
      {
        "key": "ghaw",
        "name": "GitHub Agentic Workflows",
        "repo": "https://github.com/github/gh-aw",
        "commit": "a3eaac6c29196f420eb4e52e731e67927c5bae26",
        "checked": "2026-12-22"
      },
      {
        "key": "grok",
        "name": "Grok Build (Cursor)",
        "checked": "2026-12-22"
      },
      {
        "key": "devin",
        "name": "Devin",
        "checked": "2026-12-22"
      },
      {
        "key": "factory",
        "name": "Factory",
        "checked": "2026-12-22"
      },
      {
        "key": "warp",
        "name": "Warp Factories",
        "checked": "2026-12-22"
      }
    ],
    "rows": [
      {
        "label": "Where the agent runs",
        "cells": {
          "copilot": {
            "text": "GitHub's cloud, or GitHub Actions, where the runners can be yours",
            "url": "https://docs.github.com/en/copilot/concepts/agents/coding-agent/about-coding-agent"
          },
          "ghaw": {
            "text": "GitHub Actions",
            "file": "docs/src/content/docs/reference/cost-management.md",
            "line": 231
          },
          "grok": {
            "text": "Their cloud; file edits and commands can move to your machines",
            "url": "https://cursor.com/docs/cloud-agent/self-hosted"
          },
          "devin": {
            "text": "Their cloud; the workspace can move to yours, the agent itself cannot",
            "url": "https://docs.devin.ai/enterprise/deployment/overview"
          },
          "factory": {
            "text": "Their cloud, or sandboxes in yours; they host the control plane by default",
            "url": "https://docs.factory.com/enterprise/network-and-deployment"
          },
          "warp": {
            "text": "Their cloud, or your infrastructure on an Enterprise plan",
            "url": "https://docs.warp.dev/factories/self-hosting/"
          }
        }
      },
      {
        "label": "Who holds the model key",
        "cells": {
          "copilot": {
            "text": "GitHub; an enterprise can add its own keys for chat, the CLI and editors",
            "url": "https://docs.github.com/en/copilot/how-tos/administer-copilot/manage-for-enterprise/use-your-own-api-keys"
          },
          "ghaw": {
            "text": "You, as a repository secret, or GitHub through Copilot",
            "file": "docs/src/content/docs/reference/auth.mdx",
            "line": 23
          },
          "grok": {
            "text": "They do; you can add your own provider keys",
            "url": "https://docs.grok.com/build/agents-window/help/models-and-usage/api-keys"
          },
          "devin": {
            "none": true
          },
          "factory": {
            "text": "They do, or you: your own keys stay on your machine",
            "url": "https://docs.factory.com/model-independence/byok"
          },
          "warp": {
            "text": "They do, or you, through a secret they store",
            "url": "https://docs.warp.dev/factories/harnesses/authentication/"
          }
        }
      },
      {
        "label": "Who merges",
        "cells": {
          "copilot": {
            "text": "You. Agent Merge fixes what blocks a pull request; it does not turn on auto-merge",
            "url": "https://docs.github.com/en/copilot/how-tos/copilot-on-github/use-copilot-agents/watch-and-fix-pull-requests"
          },
          "ghaw": {
            "text": "You; an experimental step can merge into branches you declare",
            "file": "docs/src/content/docs/reference/safe-outputs-pull-requests.md",
            "line": 398
          },
          "grok": {
            "none": true
          },
          "devin": {
            "none": true
          },
          "factory": {
            "text": "You, from its app",
            "url": "https://docs.factory.com/factory-app/code-review"
          },
          "warp": {
            "text": "You",
            "url": "https://docs.warp.dev/factories/"
          }
        }
      },
      {
        "label": "How spending is capped",
        "cells": {
          "copilot": {
            "text": "A budget for AI credits that can stop usage",
            "url": "https://docs.github.com/en/billing/concepts/budgets-and-alerts"
          },
          "ghaw": {
            "text": "A hard limit per run, 1,000 AI credits by default",
            "file": "docs/src/content/docs/reference/cost-management.md",
            "line": 231
          },
          "grok": {
            "text": "A monthly limit for the team and for each member",
            "url": "https://cursor.com/docs/account/teams/pricing"
          },
          "devin": {
            "text": "A monthly limit for each member",
            "url": "https://docs.devin.ai/admin/billing/user-limits"
          },
          "factory": {
            "text": "A monthly credit cap for each person, on Enterprise",
            "url": "https://docs.factory.com/enterprise/shared-usage-limits"
          },
          "warp": {
            "text": "A shared balance; runs can be blocked when it is empty",
            "url": "https://docs.warp.dev/support-and-community/plans-and-billing/factory-billing/"
          }
        }
      }
    ]
  }
}
```

- [ ] **Step 5: Write the page**, `website/content/docs/concepts/compare.md`:

```markdown
---
title: Maku compared with other factories
linkTitle: Compare
weight: 85
diataxis: explanation
description: "Maku next to Optio, Kelos, Kora and Hive, and next to hosted products from GitHub, Cursor, Devin, Factory and Warp: who merges, how spending is capped, how runs are isolated, and when to choose another one."
---

Maku is for teams that want coding agents on their own Kubernetes cluster and want to decide, one type of change at a time, what those agents may merge. If that is not your problem, one of the projects below probably fits better, and this page says which.

## Open-source factories you run yourself

All five run coding agents on Kubernetes. We read the other four projects' documentation and code; **we did not run them**.

{{< compare "open" "Maku, Optio, Kelos, Kora and Hive compared" >}}

## Choose another one if

- **[Optio](https://github.com/jonwiggins/optio)**: you want Claude Code doing the work today, on GitHub, GitLab or CodeCommit, and one auto-merge switch per repository is enough.
- **[Kelos](https://github.com/kelos-dev/kelos)**: you want agents as plain Kubernetes objects and will build the workflow around them yourself. It is also the quickest of the five to install.
- **[Kora](https://github.com/runkora/kora)**: you want a hard dollar cap with Claude Code or Codex, on GitHub or GitLab, and a person merges everything.
- **[Hive](https://github.com/hivecommons/hive)**: you maintain open-source projects and want a foundation behind the tool, and autonomy that rises for a whole repository at a time.
- **GitHub Copilot or Agentic Workflows**: you are happy on GitHub's runners and do not want to operate a cluster.

Choose Maku when the merge is the part you worry about: it records what it would have merged while you still merge, you promote the types of change it gets right, and [the public record]({{< relref "/docs/concepts/record.md" >}}) shows how that is going, bad months included.

## Hosted products

These run the service for you. Several let the work happen on your machines, but the part that decides stays with the vendor unless you negotiate otherwise.

{{< compare "hosted" "Hosted products compared" >}}

GitHub Agentic Workflows is [open source under MIT](https://github.com/github/gh-aw/blob/a3eaac6c29196f420eb4e52e731e67927c5bae26/LICENSE); it runs on GitHub Actions.

GitHub's **Agent Merge** has a similar name and a different job. It fixes failing checks, conflicts and review comments so that a pull request can be merged. It does not decide which types of change may merge without you.

## How this page is checked

- Every claim links to the project's own documentation or code, at a fixed commit where there is one.
- "Not found in their docs" means just that. It is not a "no".
- Each project is read again at least every 45 days.
- **Wrong or out of date?** [Tell us](https://github.com/Smana/maku/issues/new?template=comparison.yaml). A correction from the project concerned is applied first and discussed after.

For why Maku itself is built from the parts it uses, see [Design choices by layer]({{< relref "/docs/concepts/design-choices.md" >}}).
```

- [ ] **Step 6: Rename the Alternatives page and follow its links**

```bash
git mv website/content/docs/concepts/alternatives.md website/content/docs/concepts/design-choices.md
```

```diff
--- a/website/assets/css/custom.css
+++ b/website/assets/css/custom.css
@@ -2106,4 +2106,7 @@ dialog.maku-diagram-zoom::backdrop {
   vertical-align: top;
 }
+.content .maku-table table:not(.maku-record) td:nth-child(2) {
+  background-color: var(--surface-100);
+}
 .content .maku-table td a {
   color: var(--foreground);
@@ -2119,2 +2122,9 @@ dialog.maku-diagram-zoom::backdrop {
   text-align: right;
 }
+.content .maku-table-none,
+.content .maku-table-note {
+  color: var(--muted-foreground);
+}
+.content .maku-table-note {
+  font-size: 0.875rem;
+}
--- a/website/content/docs/concepts/_index.md
+++ b/website/content/docs/concepts/_index.md
@@ -19,5 +19,6 @@ description: "Vocabulary, service architecture, trust boundaries, factory lifecy
   {{< card link="providers/" title="Model providers" subtitle="Data-class separation, per-role provider overrides, and hosted vs self-hosted models." >}}
   {{< card link="routing-and-cost/" title="Model routing & cost" subtitle="Static per-run routing, step-ups, provider aliases, prompt caching economics, metering, and dollar caps." >}}
+  {{< card link="compare/" title="Compare" subtitle="Maku next to Optio, Kelos, Kora, Hive and the hosted products, and when to choose another one." >}}
   {{< card link="record/" title="The public record" subtitle="What agents wrote, what merged without a person, what was reverted and what it cost, month by month." >}}
-  {{< card link="alternatives/" title="Alternatives considered" subtitle="Why each layer's choice won and concrete triggers to reconsider." >}}
+  {{< card link="design-choices/" title="Design choices by layer" subtitle="Why each layer's choice won and concrete triggers to reconsider." >}}
 {{< /cards >}}
--- a/website/content/docs/decisions/0041-agent-sandbox-gvisor-al2023.md
+++ b/website/content/docs/decisions/0041-agent-sandbox-gvisor-al2023.md
@@ -9,5 +9,5 @@ lastVerified: 2026-11-11
 **Status**: Accepted; reaffirmed by [ADR-0062]({{< relref "/docs/decisions/0062-agent-runtime-remains-agent-sandbox.md" >}}); partly superseded\
 **Partly superseded** (2026-11-14): the agent-sandbox `Sandbox`. Since R3, Maku's run-controller runs each run as its own pod. gVisor, the dedicated spot pool per cloud and the OpenHands harness stand.\
-**Partly superseded** (2026-12-20): direct **Agent Substrate** (`v1.1.0+`) is now the default sandboxing runtime (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`), with `pod` mode (`gvisor`) retained as fallback; see [Alternatives considered]({{< relref "/docs/concepts/alternatives.md#agent-substrate" >}}). OpenHands remains the default harness.\
+**Partly superseded** (2026-12-20): direct **Agent Substrate** (`v1.1.0+`) is now the default sandboxing runtime (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`), with `pod` mode (`gvisor`) retained as fallback; see [Alternatives considered]({{< relref "/docs/concepts/design-choices.md#agent-substrate" >}}). OpenHands remains the default harness.\
 **Date**: 2026-09-26\
 **Deciders**: Smana (Platform Owner)\
--- a/website/content/docs/decisions/0062-agent-runtime-remains-agent-sandbox.md
+++ b/website/content/docs/decisions/0062-agent-runtime-remains-agent-sandbox.md
@@ -9,5 +9,5 @@ lastVerified: 2026-11-11
 **Status**: Accepted; partly superseded\
 **Partly superseded** (2026-11-14): agent-sandbox as the runtime. Since R3, Maku's run-controller runs each run as its own gVisor pod. Deferring kagent and Agent Substrate stands.\
-**Partly superseded** (2026-12-20): direct upstream **Agent Substrate** (`v1.1.0+`) closed the reconsideration triggers and is now Maku's default sandboxing runtime (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`), with `pod` mode retained as fallback; see [Alternatives considered]({{< relref "/docs/concepts/alternatives.md#agent-substrate" >}}). Dropping `kagent` stands.\
+**Partly superseded** (2026-12-20): direct upstream **Agent Substrate** (`v1.1.0+`) closed the reconsideration triggers and is now Maku's default sandboxing runtime (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`), with `pod` mode retained as fallback; see [Alternatives considered]({{< relref "/docs/concepts/design-choices.md#agent-substrate" >}}). Dropping `kagent` stands.\
 **Date**: 2026-11-11\
 **Deciders**: Smana (Platform Owner)\
--- a/website/content/docs/status.md
+++ b/website/content/docs/status.md
@@ -34,5 +34,5 @@ Maku is a standalone, Apache-2.0 software factory for Kubernetes. **Proven live*
 {{< status-row title="Agent Substrate sandboxing runtime (gVisor & microVM)" state="live" tag="v0.65.0 · default" >}}
 Direct upstream Agent Substrate (`v1.1.0+`) is the default sandbox runtime — gVisor for `public` repositories and Kata/Cloud Hypervisor microVMs for `internal` — with zero-secret egress credential injection, CNI-agnostic DNS and L7 egress, and an external `maku-bridge` over `atenet-router` mTLS. `pod` mode (`gvisor`) stays available as fallback.
-{{< status-refs >}}[Sandbox nodes]({{< relref "/docs/install/sandbox-nodes.md" >}}) · [Alternatives]({{< relref "/docs/concepts/alternatives.md#agent-substrate" >}}){{< /status-refs >}}
+{{< status-refs >}}[Sandbox nodes]({{< relref "/docs/install/sandbox-nodes.md" >}}) · [Alternatives]({{< relref "/docs/concepts/design-choices.md#agent-substrate" >}}){{< /status-refs >}}
 {{< /status-row >}}
 
```

In `design-choices.md`, change the front matter and add the pointer; nothing else:

```diff
--- a/website/content/docs/concepts/alternatives.md
+++ b/website/content/docs/concepts/design-choices.md
@@ -1,4 +1,6 @@
 ---
-title: Alternatives considered
+title: Design choices by layer
+aliases:
+  - /docs/concepts/alternatives/
 weight: 90
 diataxis: explanation
@@ -10,4 +12,6 @@ description: "The alternatives considered for each layer of Maku, why the curren
 {{< /callout >}}
 
+Comparing Maku with another factory? Start with [Compare]({{< relref "/docs/concepts/compare.md" >}}). This page is for people reviewing the architecture.
+
 What alternatives did we consider for each layer of Maku, and why did the current choices win? A new candidate gets a row in [the table](#decisions-at-a-glance). If it could replace a whole layer, it also gets a detailed evaluation linked under [Projects evaluated in detail](#projects-evaluated-in-detail).
 
```

Then `grep -rn 'concepts/alternatives' website README.md`: only the alias and the README's evaluating row may remain (Task 2 changes the row).

- [ ] **Step 7: Run the checks**

```bash
bash hack/site-data_test.sh && shellcheck hack/site-data_test.sh && task docs && task site:check
```

Expected: `==> site-data_test: ok`, then exit 0.

- [ ] **Step 8: Read six cells at their source**, two for each of three rivals, by clicking them on the built page. A cell that says more than its source is reworded.

- [ ] **Step 9: Commit**

```bash
git add hack website
git commit -m "docs: compare Maku with other factories, every claim sourced and dated"
```

---

### Task 2: The words, and one thing to do

**Files:**
- Create: `hack/claims.sh`, `hack/claims_test.sh`
- Modify: `README.md`, `website/layouts/home.html`, `website/layouts/_partials/custom/footer.html`, `website/hugo.yaml`, `website/content/_index.md`, `website/assets/css/custom.css`, `taskfile.yaml` (`docs`), `AGENTS.md` (the gate table's `docs` row)

**Interfaces:**
- Consumes: the partial `record-headline.html`.
- Produces: `hack/claims.sh [ROOT]`, exit 1 with `file:line:` for each sentence the site may not contain.

- [ ] **Step 1: Write the failing test**, `hack/claims_test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# hack/claims.sh refuses each banned sentence, names its line, and passes the true wording, code spans
# and the decision records.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/website/content/docs/decisions" "$tmp/website/layouts"
# shellcheck disable=SC2016 # the backticks are markdown
printf 'Maku opens the revert; a maintainer merges it. Set `dark factory` in code.\n' > "$tmp/README.md"
printf 'The dark factory turns issues into pull requests.\n' > "$tmp/website/content/docs/decisions/0048.md"
bash "$here/claims.sh" "$tmp"
n=0
for claim in 'Bad merges are reverted automatically.' 'Maku reverts bad merges by itself.' 'The only auditable factory.' \
  'The EU AI Act requires this.' 'zero vendor lock-in' 'a black-box SaaS' 'Zero seat tax' 'Our dark factory'; do
  n=$((n + 1))
  printf 'line one\n%s\n' "$claim" > "$tmp/website/content/docs/bad$n.md"
done
printf '<span>zero seat tax</span>\n' > "$tmp/website/layouts/home.html"
if out=$(bash "$here/claims.sh" "$tmp" 2>&1); then echo "claims.sh passed a banned claim: $out"; exit 1; fi
for i in $(seq 1 "$n"); do
  grep -q "^website/content/docs/bad$i.md:2:" <<<"$out" || { echo "claims.sh missed bad$i.md: $out"; exit 1; }
done
grep -q '^website/layouts/home.html:1:' <<<"$out" || { echo "claims.sh missed the layout: $out"; exit 1; }
if grep -qE 'README\.md|0048\.md' <<<"$out"; then echo "unexpected match: $out"; exit 1; fi
echo "==> claims_test: ok"
```

Run: `bash hack/claims_test.sh`
Expected: FAIL, `hack/claims.sh: No such file or directory`

- [ ] **Step 2: Write the lint**, `hack/claims.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Sentences the public pages may not contain, because they are false or because a reader cannot check
# them: a revert is a maintainer's merge unless merge.autoRevert is set, other projects keep audit logs
# too, no source classes coding agents under the AI Act, and the slogans say nothing. Decision records
# and the upgrade guide are history and are skipped. Text in backticks is code and passes.
set -euo pipefail
cd "${1:-$(dirname "$0")/..}"

banned='bad merges? (are|is|gets?) (automatically )?reverted|reverts? bad merges? (automatically|by itself|on its own)'
banned+='|only (auditable|audited) (software )?factory|(required|mandated) by the (eu )?ai act|(eu )?ai act (requires|mandates)'
banned+='|zero vendor lock-in|black-box saas|zero seat tax|dark factory'
files=()
while IFS= read -r f; do files+=("$f"); done < <(
  find README.md CONTRIBUTING.md website/hugo.yaml website/content website/layouts -type f \
    \( -name '*.md' -o -name '*.html' -o -name '*.yaml' \) \
    -not -path 'website/content/docs/decisions/*' -not -path 'website/content/docs/operate/upgrading.md' 2>/dev/null | sort)
hits=$(for f in "${files[@]}"; do
  # shellcheck disable=SC2016 # the backticks are markdown
  sed 's/`[^`]*`//g' "$f" | grep -niE -- "$banned" | sed "s#^#$f:#" || true
done)
if [ -n "$hits" ]; then
  printf '%s\n' "$hits" >&2
  echo "FAIL: a claim readers cannot check, or that is not true (above): say what Maku does instead" >&2
  exit 1
fi
echo "==> claims: no sentence we cannot stand behind"
```

Run: `bash hack/claims_test.sh && bash hack/claims.sh`
Expected: `==> claims_test: ok`, then FAIL on five lines of today's pages.

- [ ] **Step 3: Change the words**

```diff
--- a/README.md
+++ b/README.md
@@ -6,12 +6,14 @@
 </picture>
 
-**The open-source software factory for Kubernetes (Apache-2.0).**
+**The open-source software factory for Kubernetes, where agents earn the right to merge.**
 
-Hand Maku an issue, from your coding agent, Slack, the web UI or a GitHub label. It runs agents in
-sandboxed pods on your cluster, opens a reviewed pull request, and merges it only when your policy
-says so. Every control sits outside the sandbox: a run cannot raise its own budget, widen its
-egress, touch another repository's token, or approve its own merge, however it is prompted.
+Hand Maku an issue. Agents work in sandboxes on your cluster, on a dollar budget, and open a
+reviewed pull request. Each type of change starts in shadow: Maku records what it would have merged
+while you merge. You promote the types it gets right, in Git.
 
-**[Documentation → maku.build](https://maku.build/docs/)** · **[Try it on your laptop (15 min)](https://maku.build/docs/get-started/quickstart/)** · **[Drive a recorded room](https://maku.build/demo/)** · **[Run a Tier-1 Pilot](https://maku.build/docs/get-started/pilot/)**
+Every control sits outside the sandbox: a run cannot raise its own budget, widen its egress, touch
+another repository's token, or approve its own merge, however it is prompted.
+
+**[Try it on your laptop](https://maku.build/docs/get-started/quickstart/)** · [See a recorded run](https://maku.build/demo/) · [Compare](https://maku.build/docs/concepts/compare/) · [Public record](https://maku.build/docs/concepts/record/) · [Documentation](https://maku.build/docs/)
 
 <a href="https://maku.build/demo/">
@@ -55,9 +57,9 @@ maku setup claude      # or codex, opencode, gemini, cursor, copilot
 | You are | Start with |
 |---|---|
-| Evaluating | [Quickstart](https://maku.build/docs/get-started/quickstart/) · [Room replay](https://maku.build/demo/) · [Alternatives](https://maku.build/docs/concepts/alternatives/) |
+| Evaluating | [Quickstart](https://maku.build/docs/get-started/quickstart/) · [Room replay](https://maku.build/demo/) · [Compare](https://maku.build/docs/concepts/compare/) |
 | A developer on a team that runs Maku | [Developer quickstart](https://maku.build/docs/get-started/developer-quickstart/) · [Use Maku](https://maku.build/docs/use/) |
 | Installing it | [Tier-1 Pilot](https://maku.build/docs/get-started/pilot/) · [Install on your cluster](https://maku.build/docs/install/) |
 | Running it | [Operate](https://maku.build/docs/operate/) · [Upgrading](https://maku.build/docs/operate/upgrading/) |
-| Reviewing the design | [Architecture](https://maku.build/docs/concepts/architecture/) · [Security](https://maku.build/docs/concepts/security/) · [Decisions](https://maku.build/docs/decisions/) |
+| Reviewing the design | [Architecture](https://maku.build/docs/concepts/architecture/) · [Security](https://maku.build/docs/concepts/security/) · [Design choices](https://maku.build/docs/concepts/design-choices/) · [Decisions](https://maku.build/docs/decisions/) |
 
 What is proven live and what comes next: [Status & roadmap](https://maku.build/docs/status/) and the
@@ -65,10 +67,10 @@ What is proven live and what comes next: [Status & roadmap](https://maku.build/d
 [stable release](https://maku.build/docs/install/#stable-release). CRDs are `v1alpha1`.
 
-## Pilot Maku with your team
+## Use Maku in your project
 
-Maku runs on any Kubernetes cluster with GitHub (Cloud or Enterprise Server). I am looking for a
-partner team to run a Tier-1 Pilot on real private repositories: you own the cluster and the model
-keys, I help bootstrap it and build against your stack.
-**[Read the pilot guide](https://maku.build/docs/get-started/pilot/)** · **[Get in touch](https://blog.ogenki.io/about/)**
+Maku is early, and I am looking for the first three open-source projects to run it. A public
+repository is welcome as it is: you keep your cluster and your model keys, and I help you install it
+and fix what gets in your way. Ask in [Discussions](https://github.com/Smana/maku/discussions).
+For private code, start with the [pilot guide](https://maku.build/docs/get-started/pilot/).
 
 ## Contributing
--- a/website/assets/css/custom.css
+++ b/website/assets/css/custom.css
@@ -2066,4 +2066,19 @@ dialog.maku-diagram-zoom::backdrop {
 }
 
+/* The record in one sentence, under the hero. */
+.maku-record-line {
+  grid-column: 1 / -1;
+  margin-top: 1rem;
+  color: var(--muted-foreground);
+}
+.maku-record-line strong {
+  color: var(--foreground);
+}
+.maku-record-line a {
+  display: inline-block;
+  margin-right: 1rem;
+  color: var(--blue);
+}
+
 /* Wide tables scroll in their own box, and the first column stays in view. */
 .content .maku-table {
--- a/website/content/_index.md
+++ b/website/content/_index.md
@@ -1,4 +1,4 @@
 ---
-title: "Maku — The open-source software factory for Kubernetes"
-description: "Own the entire issue-to-PR pipeline on Kubernetes using open-source cloud-native tools: any model, any harness, zero vendor lock-in, hard USD budgets, auditable rooms, and GitOps merge gates."
+title: "Maku: the open-source software factory for Kubernetes"
+description: "The open-source software factory for Kubernetes, where agents earn the right to merge."
 ---
--- a/website/hugo.yaml
+++ b/website/hugo.yaml
@@ -57,17 +57,20 @@ menu:
       url: "/demo/"
       weight: 3
+    - name: Compare
+      pageRef: /docs/concepts/compare
+      weight: 4
     - name: Status
       pageRef: /docs/status
-      weight: 4
-    - name: Search
       weight: 5
+    - name: Search
+      weight: 6
       params:
         type: search
     - name: Theme
-      weight: 6
+      weight: 7
       params:
         type: theme-toggle
     - name: GitHub
-      weight: 7
+      weight: 8
       url: "https://github.com/Smana/maku"
       params:
@@ -75,5 +78,5 @@ menu:
 
 params:
-  description: "The open-source software factory for Kubernetes (Apache-2.0): composed from cloud-native tools with zero vendor lock-in—any LLM, pluggable harnesses, gateway USD budgets, auditable rooms, and GitOps merge gates."
+  description: "The open-source software factory for Kubernetes, where agents earn the right to merge."
   images:
     - images/social/github-social-preview.png
@@ -106,11 +109,11 @@ params:
     displayToggle: false
   pilot:
-    title: "Pilot Maku with your engineering team"
-    message: "Maku is Apache-2.0 open source and runs on any Kubernetes cluster with GitHub (Cloud or Enterprise Server). I'm looking for a **partner team** to run a Tier-1 Pilot on real private repositories — you own your cluster and model keys, and I help bootstrap and co-build against your stack."
+    title: "Use Maku in your project"
+    message: "Maku is early, and I am looking for the **first three open-source projects** to run it. You keep your cluster and your model keys; I help you install it and fix what gets in your way. For private code, start with the pilot guide."
     links:
-      - name: "Read the Tier-1 Pilot guide"
+      - name: "Ask in Discussions"
+        url: "https://github.com/Smana/maku/discussions"
+      - name: "Read the pilot guide"
         url: "/docs/get-started/pilot/"
-      - name: "Get in touch"
-        url: "https://blog.ogenki.io/about/"
       - name: "GitHub"
         url: "https://github.com/Smana/maku"
--- a/website/layouts/_partials/custom/footer.html
+++ b/website/layouts/_partials/custom/footer.html
@@ -15,4 +15,6 @@
       <li><a href="{{ "docs/use/" | relURL }}">Use Maku</a></li>
       <li><a href="{{ "docs/concepts/architecture/" | relURL }}">Architecture &amp; trust model</a></li>
+      <li><a href="{{ "docs/concepts/compare/" | relURL }}">Compare</a></li>
+      <li><a href="{{ "docs/concepts/record/" | relURL }}">Public record</a></li>
       <li><a href="{{ "docs/decisions/" | relURL }}">Architecture decisions</a></li>
       <li><a href="{{ "docs/status/" | relURL }}">Status &amp; roadmap</a></li>
--- a/website/layouts/home.html
+++ b/website/layouts/home.html
@@ -7,16 +7,16 @@
         <div class="maku-hero-copy">
           <h1 id="hero-title" class="maku-hero-title">
-            The open-source software factory <span class="maku-hero-accent">for Kubernetes.</span>
+            The open-source software factory for Kubernetes, <span class="maku-hero-accent">where agents earn the right to merge.</span>
           </h1>
           <p class="maku-hero-lead">
-            Own the entire issue-to-PR pipeline instead of renting a black-box SaaS. Composed from open-source cloud-native tools, <strong>Maku</strong> lets you bring your own cluster, models, coding harness, and OIDC—with hard USD budgets, auditable rooms, and GitOps merge gates built in.
+            Hand Maku an issue. Agents work in sandboxes on your cluster, on a dollar budget, and open a reviewed pull request. Each type of change starts in shadow: Maku records what it would have merged while you merge. You promote the types it gets right, in Git.
           </p>
           <div class="maku-cta-row">
             <a class="maku-btn maku-btn-primary" href="{{ "docs/get-started/quickstart/" | relURL }}">
-              Try on your laptop (15 min)
+              Try it on your laptop
               <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 10h12"/><path d="M11 5l5 5-5 5"/></svg>
             </a>
-            <a class="maku-btn maku-btn-ghost" href="{{ "docs/get-started/pilot/" | relURL }}">
-              Run a Tier-1 Pilot →
+            <a class="maku-btn maku-btn-ghost" href="{{ "demo/" | relURL }}">
+              See a recorded run →
             </a>
           </div>
@@ -37,9 +37,14 @@
         </div>
         <ul class="maku-fact-strip" aria-label="Key capabilities">
-          <li><span class="maku-live-dot" aria-hidden="true"></span><strong>Apache-2.0</strong><span>zero seat tax</span></li>
-          <li><strong>Any LLM &amp; harness</strong><span>OpenCode, OpenHands</span></li>
+          <li><span class="maku-live-dot" aria-hidden="true"></span><strong>Apache-2.0</strong><span>on your cluster</span></li>
+          <li><strong>Any LLM</strong><span>with OpenCode or OpenHands</span></li>
           <li><strong>Agent Substrate + gateway</strong><span>hard USD caps</span></li>
           <li><strong>GitOps merge gates</strong><span>shadow → live</span></li>
         </ul>
+        <p class="maku-record-line">
+          {{ partial "record-headline.html" . }}
+          <a href="{{ "docs/concepts/record/" | relURL }}">Read the record →</a>
+          <a href="{{ "docs/concepts/compare/" | relURL }}">Compare Maku with other factories →</a>
+        </p>
       </div>
     </section>
@@ -81,5 +86,5 @@
             <svg class="maku-ledger-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3l7 4v5c0 5-3.5 8-7 9-3.5-1-7-4-7-9V7l7-4z"/><path d="M9 12l2 2 4-4"/></svg>
             <div>
-              <h3>Open cloud-native stack, zero vendor lock-in</h3>
+              <h3>Open cloud-native stack, every layer replaceable</h3>
               <p>Bring your own Kubernetes cluster, OIDC identity provider (Okta, Entra ID, Keycloak, ZITADEL), OpenAI-, Anthropic-, or Gemini / Vertex AI model providers (SaaS or self-hosted), and GitOps controller. Data-class routing keeps private repositories strictly on authorized providers, backed by PostgreSQL 16+ RLS and immutable audit triggers.</p>
               <a href="{{ "docs/concepts/security/" | relURL }}">Threat model &amp; guarantees →</a>
```

- [ ] **Step 4: Add the lint to the gate**

```diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -24,5 +24,5 @@ task check      # exit 0, or it is not done
 | `quickstart:check` | `hack/quickstart/check.sh`, offline: `bash -n`, shellcheck, `lib_test.sh` | the quickstart scripts, their manifests and the maku chart disagreeing on a name they share |
 | `migrations` | `atlas migrate validate --dir file://internal/store/migrations`, offline | an `atlas.sum` that no longer matches the migrations: re-hash with `atlas migrate hash` |
-| `docs` | `hack/docs_test.sh`, `hack/docs.sh`, `hack/vocabulary_test.sh`, `hack/vocabulary.sh` | a reader page with a per-row status tag, a dead relative link or anchor, or "harness profile", "capability profile", "egress profile" or "trio" in prose |
+| `docs` | `hack/docs_test.sh`, `hack/docs.sh`, `hack/vocabulary_test.sh`, `hack/vocabulary.sh`, `hack/claims_test.sh`, `hack/claims.sh` | a reader page with a per-row status tag, a dead relative link or anchor, or "harness profile", "capability profile", "egress profile" or "trio" in prose, or a claim `hack/claims.sh` lists as false or uncheckable |
 | `names` | `hack/names_test.sh`, `hack/names.sh` | an artifact, API group or metric name from before the maku rebrand outside the historical docs |
 | `scripts` | `scripts/*_test.sh` | an operator script, such as `shadow-merge-tally.sh`, no longer reading GitHub's shapes as its test fakes them; the harness image's lock behind `upstream-constraints.txt`: recompile it with `task lock` |
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -50,5 +50,5 @@ tasks:
 
   docs:
-    desc: Reader pages carry no per-row status tags, say workflow, and every relative link and anchor resolves.
+    desc: Reader pages carry no per-row status tags, say workflow, make no claim we cannot back, and every relative link and anchor resolves.
     cmds:
       - bash hack/docs_test.sh
@@ -56,4 +56,6 @@ tasks:
       - bash hack/vocabulary_test.sh
       - bash hack/vocabulary.sh
+      - bash hack/claims_test.sh
+      - bash hack/claims.sh
 
   names:
```

- [ ] **Step 5: Run the checks**

Run: `task docs && task site:check`
Expected: exit 0, with `==> claims: no sentence we cannot stand behind`

- [ ] **Step 6: Look at it** with `cd website && hugo server`, at 360 px and 1280 px, light and dark: one main button, visible without scrolling; the record line under the strip; Compare in the menu between Demo and Status.

- [ ] **Step 7: Commit**

```bash
chmod +x hack/claims.sh hack/claims_test.sh
git add AGENTS.md README.md hack taskfile.yaml website
git commit -m "docs: say what sets Maku apart, and back it with the record"
```

---

### Task 3: Open the PR, then change the repository's description

- [ ] **Step 1:** `task check`, then a PR titled `docs: say what sets Maku apart, and compare it with other factories`. Its body lists the products and the date they were read.

- [ ] **Step 2: After the merge** (the owner):

```bash
gh repo edit Smana/maku --description "The open-source software factory for Kubernetes, where agents earn the right to merge"
```

- [ ] **Step 3: Check the live site**

```bash
curl -sI https://maku.build/docs/concepts/alternatives/ | head -1
curl -s https://maku.build/ | grep -c 'earn the right to merge'
```

Expected: `200` (the alias is a page that redirects), and at least `1`.

---

### Task 4: Page counts, without cookies

**Files:**
- Create: `website/layouts/_partials/components/analytics/goat-counter.html`, `website/static/js/count.js`
- Modify: `website/hugo.yaml` (a commented setting), `website/layouts/_partials/custom/footer.html`
- Test: `hack/site-data_test.sh`

**Interfaces:**
- Produces: nothing is sent until `params.analytics.goatCounter.code` is set.

- [ ] **Step 1: Extend the failing test**

```diff
--- a/hack/site-data_test.sh
+++ b/hack/site-data_test.sh
@@ -3,5 +3,6 @@
 # The Compare and Record pages are rendered from website/data: a claim about another project without a
 # source, an unpinned GitHub link or a missing cell fails the site build, and a figure nobody could read
-# is printed as "not measured", never 0. Each case builds a copy of website/ with one thing changed.
+# is printed as "not measured", never 0. Page counts are off without a code, and with one they load our
+# own copy of the script, which sends no query string. Each case builds a copy of website/ with one thing changed.
 set -euo pipefail
 repo=$(cd "$(dirname "$0")/.." && pwd)
@@ -42,3 +43,11 @@ page="$tmp/site/docs/concepts/record/index.html"
 grep -q 'Median cost of a finished task: <strong>not measured' "$page" || { echo "FAIL: an unread figure is not shown as not measured" >&2; exit 1; }
 grep -q '<li>2026-11: ' "$page" || { echo "FAIL: an earlier month left the page" >&2; exit 1; }
+home="$tmp/site/index.html"
+if grep -q goatcounter "$home"; then echo "FAIL: page counts are on without a code" >&2; exit 1; fi
+yq -i '.params.analytics.goatCounter.code = "test-code"' "$tmp/website/hugo.yaml"
+build || { cat "$tmp/log" >&2; exit 1; }
+grep -q 'https://test-code.goatcounter.com/count' "$home" || { echo "FAIL: a code does not turn page counts on" >&2; exit 1; }
+if grep -q 'gc\.zgo\.at' "$home"; then echo "FAIL: the counting script comes from another host" >&2; exit 1; fi
+if grep -q 'q: location\.search' "$repo/website/static/js/count.js"; then echo "FAIL: count.js sends the query string" >&2; exit 1; fi
+grep -q 'This site counts page views' "$home" || { echo "FAIL: the footer does not say what is counted" >&2; exit 1; }
 echo "==> site-data_test: ok"
```

Run: `bash hack/site-data_test.sh`
Expected: FAIL, `the counting script comes from another host` (the theme's own partial loads it from GoatCounter)

- [ ] **Step 2: Override the theme's partial**, `website/layouts/_partials/components/analytics/goat-counter.html`:

```html
{{- /* Overrides the theme's partial, which loads the script from GoatCounter's host: ours is
static/js/count.js, with the query string removed. The theme calls this in production builds only. */ -}}
{{- with site.Params.analytics.goatCounter.code }}
<script data-goatcounter="https://{{ . }}.goatcounter.com/count" src="{{ "js/count.js" | relURL }}" async></script>
{{- end }}
```

- [ ] **Step 3: Serve the script ourselves**, `website/static/js/count.js`. It is GoatCounter's, with one line changed: `q` is always empty, so no query string leaves the page:

```javascript
// GoatCounter: https://www.goatcounter.com
// This file is released under the ISC license: https://opensource.org/licenses/ISC
;(function() {
	'use strict';

	window.goatcounter = window.goatcounter || {}

	// Load settings from data-goatcounter-settings.
	var s = document.querySelector('script[data-goatcounter]')
	if (s && s.dataset.goatcounterSettings) {
		try         { var set = JSON.parse(s.dataset.goatcounterSettings) }
		catch (err) { console.error('invalid JSON in data-goatcounter-settings: ' + err) }
		for (var k in set)
			if (['no_onload', 'no_events', 'allow_local', 'allow_frame', 'path', 'title', 'referrer', 'event'].indexOf(k) > -1)
				window.goatcounter[k] = set[k]
	}

	var enc = encodeURIComponent

	// Get all data we're going to send off to the counter endpoint.
	window.goatcounter.get_data = function(vars) {
		vars = vars || {}
		var data = {
			p: (vars.path     === undefined ? goatcounter.path     : vars.path),
			r: (vars.referrer === undefined ? goatcounter.referrer : vars.referrer),
			t: (vars.title    === undefined ? goatcounter.title    : vars.title),
			e: !!(vars.event || goatcounter.event),
			s: window.screen.width,
			b: is_bot(),
			q: '', // changed for maku.build: upstream sends the query string
		}

		var rcb, pcb, tcb  // Save callbacks to apply later.
		if (typeof(data.r) === 'function') rcb = data.r
		if (typeof(data.t) === 'function') tcb = data.t
		if (typeof(data.p) === 'function') pcb = data.p

		if (is_empty(data.r)) data.r = document.referrer
		if (is_empty(data.t)) data.t = document.title
		if (is_empty(data.p)) data.p = get_path()
		if (vars.no_session) data.ns = (typeof(vars.no_session) === 'function' ? vars.no_session(false) : vars.no_session)

		if (rcb) data.r = rcb(data.r)
		if (tcb) data.t = tcb(data.t)
		if (pcb) data.p = pcb(data.p)
		return data
	}

	// Check if a value is "empty" for the purpose of get_data().
	var is_empty = function(v) { return v === null || v === undefined || typeof(v) === 'function' }

	// See if this looks like a bot; there is some additional filtering on the
	// backend, but these properties can't be fetched from there.
	var is_bot = function() {
		// Headless browsers are probably a bot.
		var w = window, d = document
		if (w.callPhantom || w._phantom || w.phantom)
			return 150
		if (w.__nightmare)
			return 151
		if (d.__selenium_unwrapped || d.__webdriver_evaluate || d.__driver_evaluate)
			return 152
		if (navigator.webdriver)
			return 153
		return 0
	}

	// Object to urlencoded string, starting with a ?.
	var urlencode = function(obj) {
		var p = []
		for (var k in obj)
			if (obj[k] !== '' && obj[k] !== null && obj[k] !== undefined && obj[k] !== false)
				p.push(enc(k) + '=' + enc(obj[k]))
		return '?' + p.join('&')
	}

	// Show a warning in the console.
	var warn = function(msg) {
		if (console && 'warn' in console)
			console.warn('goatcounter: ' + msg)
	}

	// Get the endpoint to send requests to.
	var get_endpoint = function() {
		var s = document.querySelector('script[data-goatcounter]')
		return (s && s.dataset.goatcounter) ? s.dataset.goatcounter : goatcounter.endpoint
	}

	// Get current path.
	var get_path = function() {
		var loc = location,
			c = document.querySelector('link[rel="canonical"][href]')
		if (c) {  // May be relative or point to different domain.
			var a = document.createElement('a')
			a.href = c.href
			if (a.hostname.replace(/^www\./, '') === location.hostname.replace(/^www\./, ''))
				loc = a
		}
		return (loc.pathname + loc.search) || '/'
	}

	// Run function after DOM is loaded.
	var on_load = function(f) {
		if (document.body === null)
			document.addEventListener('DOMContentLoaded', function() { f() }, false)
		else
			f()
	}

	// Filter some requests that we (probably) don't want to count.
	window.goatcounter.filter = function() {
		if ('visibilityState' in document && document.visibilityState === 'prerender')
			return 'visibilityState'
		if (!goatcounter.allow_frame && location !== parent.location)
			return 'frame'
		if (!goatcounter.allow_local && location.hostname.match(/(localhost$|^127\.|^10\.|^172\.(1[6-9]|2[0-9]|3[0-1])\.|^192\.168\.|^0\.0\.0\.0$)/))
			return 'localhost'
		if (!goatcounter.allow_local && location.protocol === 'file:')
			return 'localfile'
		if (localStorage && localStorage.getItem('skipgc') === 't')
			return 'disabled with #toggle-goatcounter'
		return false
	}

	// Get URL to send to GoatCounter.
	window.goatcounter.url = function(vars) {
		var data = window.goatcounter.get_data(vars || {})
		if (data.p === null)  // null from user callback.
			return
		data.rnd = Math.random().toString(36).substr(2, 5)  // Browsers don't always listen to Cache-Control.

		var endpoint = get_endpoint()
		if (!endpoint)
			return warn('no endpoint found')

		return endpoint + urlencode(data)
	}

	// Count a hit.
	window.goatcounter.count = function(vars) {
		var f = goatcounter.filter()
		if (f)
			return warn('not counting because of: ' + f)
		var url = goatcounter.url(vars)
		if (!url)
			return warn('not counting because path callback returned null')

		if (!navigator || !navigator.sendBeacon || !navigator.sendBeacon(url)) {
			// This mostly fails due to being blocked by CSP; try again with an
			// image-based fallback.
			var img = document.createElement('img')
			img.src = url
			img.style.position = 'absolute'  // Affect layout less.
			img.style.bottom = '0px'
			img.style.width = '1px'
			img.style.height = '1px'
			img.loading = 'eager'
			img.setAttribute('alt', '')
			img.setAttribute('aria-hidden', 'true')

			var rm = function() { if (img && img.parentNode) img.parentNode.removeChild(img) }
			img.addEventListener('load', rm, false)
			document.body.appendChild(img)
		}
	}

	// Get a query parameter.
	window.goatcounter.get_query = function(name) {
		var s = location.search.substr(1).split('&')
		for (var i = 0; i < s.length; i++)
			if (s[i].toLowerCase().indexOf(name.toLowerCase() + '=') === 0)
				return s[i].substr(name.length + 1)
	}

	// Track click events.
	window.goatcounter.bind_events = function() {
		if (!document.querySelectorAll)  // Just in case someone uses an ancient browser.
			return

		var send = function(elem) {
			return function() {
				goatcounter.count({
					event:      true,
					path:       (elem.dataset.goatcounterClick || elem.name || elem.id || ''),
					title:      (elem.dataset.goatcounterTitle || elem.title || (elem.innerHTML || '').substr(0, 200) || ''),
					referrer:   (elem.dataset.goatcounterReferrer || elem.dataset.goatcounterReferral || ''),
					no_session: ['1', 't', 'true'].indexOf((elem.dataset.goatcounterNoSession || '').toLowerCase()) !== -1,
				})
			}
		}

		Array.prototype.slice.call(document.querySelectorAll("*[data-goatcounter-click]")).forEach(function(elem) {
			if (elem.dataset.goatcounterBound)
				return
			var f = send(elem)
			elem.addEventListener('click', f, false)
			elem.addEventListener('auxclick', f, false)  // Middle click.
			elem.dataset.goatcounterBound = 'true'
		})
	}

	// Add a "visitor counter" frame or image.
	window.goatcounter.visit_count = function(opt) {
		on_load(function() {
			opt        = opt        || {}
			opt.type   = opt.type   || 'html'
			opt.append = opt.append || 'body'
			opt.path   = opt.path   || get_path()
			opt.attr   = opt.attr   || {width: '200', height: (opt.no_branding ? '60' : '80')}

			opt.attr['src'] = get_endpoint() + 'er/' + enc(opt.path) + '.' + enc(opt.type) + '?'
			if (opt.no_branding) opt.attr['src'] += '&no_branding=1'
			if (opt.style)       opt.attr['src'] += '&style=' + enc(opt.style)
			if (opt.start)       opt.attr['src'] += '&start=' + enc(opt.start)
			if (opt.end)         opt.attr['src'] += '&end='   + enc(opt.end)

			var tag = {png: 'img', svg: 'img', html: 'iframe'}[opt.type]
			if (!tag)
				return warn('visit_count: unknown type: ' + opt.type)

			if (opt.type === 'html') {
				opt.attr['frameborder'] = '0'
				opt.attr['scrolling']   = 'no'
			}

			var d = document.createElement(tag)
			for (var k in opt.attr)
				d.setAttribute(k, opt.attr[k])

			var p = document.querySelector(opt.append)
			if (!p)
				return warn('visit_count: element to append to not found: ' + opt.append)
			p.appendChild(d)
		})
	}

	// Make it easy to skip your own views.
	if (location.hash === '#toggle-goatcounter') {
		if (localStorage.getItem('skipgc') === 't') {
			localStorage.removeItem('skipgc', 't')
			alert('GoatCounter tracking is now ENABLED in this browser.')
		}
		else {
			localStorage.setItem('skipgc', 't')
			alert('GoatCounter tracking is now DISABLED in this browser until ' + location + ' is loaded again.')
		}
	}

	if (!goatcounter.no_onload)
		on_load(function() {
			// 1. Page is visible, count request.
			// 2. Page is not yet visible; wait until it switches to 'visible' and count.
			// See #487
			if (!('visibilityState' in document) || document.visibilityState === 'visible')
				goatcounter.count()
			else {
				var f = function(e) {
					if (document.visibilityState !== 'visible')
						return
					document.removeEventListener('visibilitychange', f)
					goatcounter.count()
				}
				document.addEventListener('visibilitychange', f)
			}

			if (!goatcounter.no_events)
				goatcounter.bind_events()
		})
})();
```

- [ ] **Step 4: The setting and the footer**

```diff
--- a/website/hugo.yaml
+++ b/website/hugo.yaml
@@ -79,4 +79,8 @@ menu:
 params:
   description: "The open-source software factory for Kubernetes, where agents earn the right to merge."
+  # Page counts (layouts/_partials/components/analytics/goat-counter.html). Without a code nothing is sent:
+  # analytics:
+  #   goatCounter:
+  #     code: <the code created at goatcounter.com>
   images:
     - images/social/github-social-preview.png
--- a/website/layouts/_partials/custom/footer.html
+++ b/website/layouts/_partials/custom/footer.html
@@ -34,4 +34,7 @@
   </div>
 </nav>
+{{- with site.Params.analytics.goatCounter -}}
+  <p class="maku-sponsor-line">This site counts page views and referrers with <a href="https://www.goatcounter.com/" rel="noopener">GoatCounter</a>: no cookies, and nothing about you beyond the page, the site you came from, your browser, screen size and country.</p>
+{{- end -}}
 {{- with site.Params.sponsor -}}
   {{- $html := $page.RenderString (printf "%s\n\n[sponsor]: %s" .message .url) -}}
```

- [ ] **Step 5: Run the test and commit**

```bash
bash hack/site-data_test.sh && task site:check
git add hack/site-data_test.sh website
git commit -m "feat(site): count page views without cookies, once a code is set"
```

- [ ] **Step 6: Turn it on** (the owner): create a site at <https://www.goatcounter.com/>, read its terms, then uncomment the setting with the code in a PR. After the deploy, open a page with `?test=1` and check in GoatCounter that the path has no query string. `/demo/` is not a Hugo page, so it is not counted.

---

### Task 5: Ask for a new reading when the data gets old

**Files:**
- Create: `hack/site-stale.sh`, `hack/site-stale_test.sh`, `.github/workflows/site-stale.yaml`
- Modify: `taskfile.yaml` (`site:check` runs the test, never the check itself)

**Interfaces:**
- Consumes: `checked` in `compare.json`; `months[0].month` in `record.json`.
- Produces: `hack/site-stale.sh`, exit 1 with one Markdown line per old reading; `TODAY` and `DATA` override the clock and the directory.

- [ ] **Step 1: Write the failing test**, `hack/site-stale_test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# hack/site-stale.sh names a product read more than 45 days ago and a record without the current month.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
echo '{"open": {"products": [{"name": "Maku"}, {"name": "Old", "checked": "2026-12-01"}]},
  "hosted": {"products": [{"name": "Edge", "checked": "2026-12-02"}]}}' > "$tmp/compare.json"
echo '{"months": [{"month": "2027-01"}, {"month": "2026-12"}]}' > "$tmp/record.json"
run() { DATA="$tmp" TODAY=$1 bash hack/site-stale.sh; }
expect() { [ "$1" = "$2" ] || { printf 'FAIL: got:\n%s\nwant:\n%s\n' "$1" "$2" >&2; exit 1; }; }
expect "$(run 2027-01-15)" '==> site-stale: every reading is recent'
if out=$(run 2027-01-16); then echo "FAIL: an old reading passed" >&2; exit 1; fi
expect "$out" '- Compare: Old was read 46 days ago (2026-12-01)'
if out=$(run 2027-02-01); then echo "FAIL: a missing month passed" >&2; exit 1; fi
expect "$out" '- Compare: Old was read 62 days ago (2026-12-01)
- Compare: Edge was read 61 days ago (2026-12-02)
- Public record: the newest month is 2027-01'
echo "==> site-stale_test: ok"
```

Run: `bash hack/site-stale_test.sh`
Expected: FAIL with an empty `got:`, because `hack/site-stale.sh` does not exist

- [ ] **Step 2: Write the script**, `hack/site-stale.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Which pages rest on old readings: a product on the Compare page read more than 45 days ago, or a public
# record without the current month. It prints one line each and exits 1. It reads website/data only, and
# never runs in the gate: a pull request does not fail because time passed. TODAY (YYYY-MM-DD) overrides
# the clock, DATA the directory.
set -euo pipefail
cd "$(dirname "$0")/.."
data=${DATA:-website/data} today=${TODAY:-$(date -u +%F)}

stale=$(jq -r --arg today "$today" '
  def days: (($today + "T00:00:00Z" | fromdate) - (. + "T00:00:00Z" | fromdate)) / 86400 | floor;
  [.open.products[], .hosted.products[]][] | select(.checked and (.checked | days) > 45)
  | "- Compare: \(.name) was read \(.checked | days) days ago (\(.checked))"' "$data/compare.json")
month=$(jq -r '.months[0].month' "$data/record.json")
if [ "$month" != "${today%-*}" ]; then
  stale+="${stale:+$'\n'}- Public record: the newest month is $month"
fi
[ -z "$stale" ] || { printf '%s\n' "$stale"; exit 1; }
echo "==> site-stale: every reading is recent"
```

Run: `bash hack/site-stale_test.sh && bash hack/site-stale.sh`
Expected: `==> site-stale_test: ok`, then either `every reading is recent` or the list of what to read again.

- [ ] **Step 3: Write the workflow**, `.github/workflows/site-stale.yaml`:

```yaml
# Once a month: an issue when the Compare page or the public record rests on old readings. It never runs on a
# pull request and changes no page: a person reads the projects again.
name: site-stale
on:
  schedule:
    - cron: "17 6 3 * *"
  workflow_dispatch:
permissions: {}

jobs:
  stale:
    runs-on: ubuntu-latest
    timeout-minutes: 5
    permissions:
      contents: read
      issues: write # the reminder
    steps:
      - uses: actions/checkout@fbc6f3992d24b796d5a048ff273f7fcc4a7b6c09 # v5.1.0
        with:
          persist-credentials: false
      - env:
          GH_TOKEN: ${{ github.token }}
          TITLE: "docs: refresh the Compare page and the public record"
        run: |
          set -euo pipefail
          if out=$(bash hack/site-stale.sh); then echo "$out"; exit 0; fi
          open=$(gh issue list -R "$GITHUB_REPOSITORY" --state open --limit 200 --json number,title \
            --jq '[.[] | select(.title == env.TITLE) | .number][0] // empty')
          if [ -n "$open" ]; then echo "already asked in #$open"; exit 0; fi
          printf '%s\n\nHow: `website/data/compare.json` (read the project again, then change its `commit` and `checked`), and `scripts/public-record.py` for the record.\n' "$out" |
            gh issue create -R "$GITHUB_REPOSITORY" --title "$TITLE" --label documentation --body-file -
```

```diff
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -414,4 +414,5 @@ tasks:
       - bash hack/site-check.sh
       - bash hack/site-data_test.sh
+      - bash hack/site-stale_test.sh
       - cd website && hugo --gc --minify
 
```

- [ ] **Step 4: Check and commit**

```bash
mise install aqua:rhysd/actionlint@1.7.12; "$(mise where aqua:rhysd/actionlint@1.7.12)/actionlint" .github/workflows/site-stale.yaml
shellcheck hack/site-stale.sh hack/site-stale_test.sh && task site:check
chmod +x hack/site-stale.sh hack/site-stale_test.sh
git add .github/workflows/site-stale.yaml hack taskfile.yaml
git commit -m "ci(site): ask for a new reading when a comparison or the record is old"
```

- [ ] **Step 5: After the merge, run it once by hand**

Run: `gh workflow run site-stale.yaml -R Smana/maku`, then `gh run list -R Smana/maku --workflow site-stale.yaml --limit 1`
Expected: success. While everything is recent, no issue is opened.

---

## Acceptance

| Spec | Proved by |
|---|---|
| 1. The build passes and the old links resolve | Task 1, Step 7 (the test looks for the redirect); Task 3, Step 3 |
| 2. A missing source fails the check | `hack/site-data_test.sh`, three cases |
| 3. The table on a 360 px screen | Task 2, Step 6 |
| 4. One call to action, no pilot link on the first screen | Task 2, Step 6 |
| 5. None of the banned sentences | `hack/claims.sh`, in `task docs` |
| 6. The headline ships with the record or after it | Global Constraints: `home.html` does not build without the record's partial |
