# Web access for agent runs: research

**Status:** research brief, 2026-12-10, from a grilling session (16 decisions, section 3). **Trigger:**
default-deny egress leaves runs unable to read docs, GitHub issues or references, so they guess APIs
or stall. **Scope:** how a run reaches the web without dropping default deny; who approves what, where.
**Not here:** an implementation plan; write-side exfiltration controls (named in section 2 only).

## Conclusion (provisional, pending section 4)

- **The pod's egress never widens.** Web access is a mediated tool outside the pod, not a socket. Both
  standing invariants hold: `egress.new` is always Deny (`internal/bridge/policy.go`), and a run pod's
  allow-list is immutable after create (`run-pod-policy.yaml`, `egress == oldEgress`).
- **Fetch is provenance-bound.** A URL is fetchable only if it already appeared in a search result,
  the issue or brief, the repository, or a curated list. The agent cannot invent a URL to carry data out.
- **Raw pages never reach an agent.** A quarantined, tool-less reader answers a question about the
  page; the agent gets a bounded answer with quotes and URLs.
- **Web-derived text reaches an ungated write only through the planner's plan.** The planner researches
  in every mode; the implementer gets web tools only when attended, where its `forge.pr` already goes to
  a human.
- **Asking a human is for attended rooms only.** Unattended runs refuse and report, and a maintainer
  promotes a domain by merging a PR. No vendor surveyed runs an asynchronous approval for unattended
  agents; maku will not either.

## 1. Landscape

How comparable products trade security for developer experience (survey 2026-12-10; vendor pages
mostly undated, read that day).

| Product | Default posture | How widened | Runtime approval | Notable control |
|---|---|---|---|---|
| OpenAI Codex (cloud) | internet off while the agent runs; setup scripts online | per-environment presets: none, common dependencies, all | no | recommends GET/HEAD/OPTIONS only; web search served from a **cached index** by default |
| Codex CLI | network off | `network_access`, host allow/deny via `features.network_proxy` | approval before network commands | private, loopback, link-local IPs refused even when allowlisted |
| GitHub Copilot coding agent | firewall on, recommended allowlist (registries, CAs) | org list, then repo list if the org allows; domain or URL prefix | **no** | blocked hosts **reported in the PR**; firewall covers Bash only, not MCP or setup steps |
| GitHub Agentic Workflows (gh-aw) | default deny (AWF firewall) | by ecosystem (`python`, `node`) | no | provider-hosted web tools under a **separate policy**; off-list URLs redacted from outputs |
| Claude Code CLI sandbox | empty allowlist, hostname proxy outside the sandbox | `allowedDomains`, `deniedDomains` | yes, per new host; auto mode uses a classifier | hostname only; TLS termination experimental |
| Claude Code on the web | Limited, package managers on | add domains | not documented | GitHub through a credential-holding proxy |
| Anthropic `web_fetch` (server tool) | runs provider-side | allowed/blocked domains, `max_uses` | n/a | **URL provenance**: only URLs already seen in inputs or results; refuses credential-looking URLs; 250-character cap |
| Devin | open unless a security profile sets a policy | security profiles, mandatory at enterprise level | **yes**, the agent asks; grant lasts the session | Devin Connect: default-deny CONNECT gateway to internal systems |
| Cursor cloud agents | internet on | allow all, default + list, list only | no | warns a wildcard S3 entry opens every bucket |

**Recurring patterns.**

1. Cloud agents start from deny or "registries + git".
2. Allowlists are layered org > repo > session, and a lower layer cannot remove what a higher one forbids.
3. Search and fetch sit apart from sandbox egress, under their own policy.
4. Feedback on a block ranges from a 403 naming the host to a PR warning.
5. Credentials stay outside the sandbox.

**Known failure modes.**

| Failure mode | Why it matters |
|---|---|
| GET-only is not exfiltration-safe | query strings, paths and subdomains carry data: markdown-image leaks, GitHub Camo (CamoLeak, 2025) |
| Broad allowed domains are channels | github.com, gists and S3 can all carry data out |
| Hostname-only proxies can be bypassed | domain fronting |
| Firewalls leave MCP servers and hosted tools out | the tools still reach the web |
| Approved writes leak without egress | Invariant Labs, GitHub MCP, 2025-05 |
| Injection detection can be evaded | encrypted instructions (Adversa, 2026-10) |
| Runtime prompts fail unattended | they stall runs or get rubber-stamped |

**Sources** (read 2026-12-10):

- learn.chatgpt.com/docs/cloud/internet-access
- docs.github.com, "customize the agent firewall"
- github.github.com/gh-aw/reference/network
- code.claude.com/docs/en/sandboxing
- platform.claude.com, web-fetch tool and managed-agents environments
- docs.devin.ai, security profiles
- docs.grok.com, cloud agent network
- simonwillison.net (lethal trifecta, 2025-06-16)
- embracethered.com (Month of AI Bugs, 2025-08)
- arXiv 2503.18813 (CaMeL)

## 2. Threat model

A run with web access holds all three legs of the **lethal trifecta**: private data (repository,
tokens), untrusted content (web pages), and ways out.

| Channel out | Today | With this design |
|---|---|---|
| Raw socket to an arbitrary host | refused by the CNP or the egress proxy | unchanged: pod egress never widens (D2) |
| Fetch URL carrying data (query, path, subdomain) | n/a | provenance-bound URLs (D3), 250-character cap, credential-looking URLs refused, mandatory denylist (D16) |
| Search query carrying code or names | n/a | redaction, length cap, room log; private repos opt in (D9) |
| Injected instruction from a page | issue text only | quarantined reader (D8); only planner, or attended implementer, ever asks (D10) |
| Allowed write (PR, comment, push) carrying data | exists from issue text (Invariant, 2025-05) | **named, not solved here** (D12): web-derived text reaches an unattended write only through the plan; fixes belong to the safe-output applier (H2) and write-fence specs |
| Domain fronting through an allowed CDN | n/a | the fetch service resolves and connects itself, outside the pod; the research checks whether it must pin SNI to the Host header |

## 3. Decisions

| # | Decision | Why |
|---|---|---|
| D1 | Both run modes are in scope, with different policy for attended and unattended rooms. | A human answers in minutes only when attended. |
| D2 | Pod egress never widens. Web access is a mediated tool. | Keeps both invariants. One choke point for redaction, logs and fencing. |
| D3 | Fetch is **provenance-bound**: a URL from search results, the issue or brief, the repo, or the curated lists. Otherwise a human decides when attended, and the fetch is refused when unattended. | Closes the invented-URL exfiltration channel. This is Anthropic's `web_fetch` model. |
| D4 | Evidence: desk research plus real traces (section 4). | Measure the DevEx cost before paying for a fix. |
| D5 | Unattended: refuse with an **explicit error** the agent can reason about, and report it. | Avoids the silent half-blind stall. This is Copilot's model. |
| D6 | Attended approval grants **the domain for this run**. "Add to repo list" starts a promotion (D15). | Few prompts, bounded scope. Claude Code and Devin do the same. |
| D7 | A **maku web MCP service** outside the run pod, reached through the cluster-tools gateway. Provenance is checked against the room log. | Model-agnostic, unlike provider-hosted tools. The broker already records every tool result. Works in both network modes. |
| D8 | A **quarantined reader**: a tool-less LLM reads the page and returns a bounded answer with quotes and URLs. | Raw pages never enter a writer's context. A CaMeL-lite design, the shape of the repo `search` child. |
| D9 | Private repos opt in (`.github/agent-factory.yaml` or class config). Every query is redacted, capped and logged. | Queries leave the cluster, and gitleaks does not catch proprietary names. |
| D10 | The **planner** researches in every mode. The **implementer** gets web tools only when attended. The **reviewer** has none. | Keeps untrusted content away from an ungated writer: unattended `forge.pr` is auto-allowed, attended `forge.pr` goes to a human. The reviewer stays an independent channel. |
| D11 | **Triage decides** up front whether a task gets a research step, from signals in the issue: external links, a library or version change, a third-party error. A mid-run hand-back to the planner is the fallback. | A late planner cost 19 min on `2kn2awdm` (run-latency research). |
| D12 | Write-side exfiltration goes in the threat model only. | Keeps this research on web access. |
| D13 | The search backend is chosen by comparison (section 5), behind a backend interface. | — |
| D14 | Per-run grants are decided in the **room and Slack only**. A coding agent lists them in `maku inbox` with a link and never decides. | An injected agent, the dev's own agent included, must not approve its own grant. This is today's rule. |
| D15 | A promotion is **a PR to `.github/agent-factory.yaml`**, opened by the factory App and accepted through review and CODEOWNERS. A dev may open it directly. | Durable policy is versioned and reviewed. The fence already reads that file from the default branch. |
| D16 | A platform **baseline docs allowlist** and a **mandatory denylist** sit above the repo list. The denylist holds paste sites, webhook catchers, URL shorteners, and gist and raw-upload hosts. Repo lists only add between the two. | Day one works. No repo PR can reopen a known exfiltration sink. |

**Inferred, not asked:**

- The network mode (cilium or kubernetes) does not matter, since pod egress is unchanged.
- Unattended refusals show up in the PR or verdict comment, the room, and the Slack thread as a `changed` notification.
- Refused domains go to logs and reports, never a metric label, because the set is unbounded.

### Developer touchpoints

```mermaid
flowchart LR
  agent[planner / attended implementer] -->|web_search, web_fetch| web[maku web MCP]
  web -->|provenance ok| reader[quarantined reader] --> agent
  web -->|attended, off-list| card[approval card: room + Slack]
  card -->|approve: domain, this run| web
  card -->|add to repo list| pr[factory App PR to .github/agent-factory.yaml]
  web -->|unattended, off-list| refuse[explicit refusal]
  refuse --> report[PR / verdict comment, room, Slack thread]
  report -->|maintainer| pr
  inbox[maku inbox in a coding agent] -.->|link only| card
```

| Surface | Sees | Decides |
|---|---|---|
| Room page | grants, refusals, the queries log | per-run grant |
| Slack | grant card (domain, triggering URL, the reader's question, run); refusal summary in the thread | per-run grant, starts a promotion |
| GitHub | blocked domains in the PR or verdict; the promotion PR | promotion, through review |
| Coding agent (`maku mcp`) | pending grants in `maku inbox`, with a link | nothing |

## 4. Trace analysis (pending)

Needs the room logs and the egress-proxy logs, and so the cluster. Questions:

1. Proxy `refuse ... reason=not_allowed` lines over the last 30 days, by host and by repository. Which
   hosts would the baseline (D16) have covered?
2. Runs that failed, or whose reviewer flagged a wrong API or version, where docs would have helped.
   Sampled from verdicts.
3. Issues that link external URLs: the share per class, and whether the run opened them.
4. How many tasks the triage signals (D11) would route to a research step, and how many hand-backs
   that would have left.

Note: in cilium mode (the default) refusals are visible only through Hubble. Say which clusters
supplied data.

## 5. Search backend comparison (to do)

Candidates: SearXNG (self-hosted), Brave Search API, Tavily, Exa, a model provider's hosted search
through its API.

| Criterion | Measure |
|---|---|
| Retention and training use of queries | provider terms; decides D9 defaults |
| Terms for automated or agent use | permitted, rate limits |
| Cost | per 1,000 queries at the trace volume |
| Result quality | 20 real questions from section 4, scored blind |
| Fits behind maku | the query passes redaction first; results carry URLs for D3 provenance |
| Ops burden | self-hosting, upstream engine blocking |

## 6. Open questions

- **Quarantined reader.** Which model and budget (the repo `search` child uses the run's model at
  effort `low`)? Does its answer count against the run's caps?
- **Provenance from repo files.** Should URLs found in repository files count? An attacker can plant a
  URL in a PR'd file. Possibly default branch only.
- **Planner output.** How plans carry web findings: cited URLs and quotes, so a held plan shows what
  came from the web.
- **Injection drills.** Extend `website/content/docs/operate/drills.md` with a planted page that tells
  the reader to emit a URL or a dependency change.
- **OpenCode.** Its built-in `webfetch` and `websearch` stay denied (`images/maku-opencode/role_config.py`);
  the MCP tools replace them for both harnesses.
