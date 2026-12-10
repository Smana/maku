# Web access for agent runs: research

**Status:** research brief, 2026-12-10, from a grilling session (16 decisions, section 3), then the
trace analysis (section 4) and the fix and feature that follow (section 6). **Trigger:** the assumption
that default-deny egress leaves runs unable to read docs, GitHub issues or references, so they guess
APIs or stall. Section 4 tests it. **Scope:** how a run reaches the web without dropping default deny; who approves what, where.
**Not here:** an implementation plan; write-side exfiltration controls (named in section 2 only).

## Conclusion

- **Measured first: the egress pain in factory runs is toolchains, not docs.** In 155 factory pull
  requests:
  - 20% say a check could not run because a tool or a host was out of reach: terraform, Helm chart
    hosts, cdn.jsdelivr.net, Go modules.
  - None shows a run that guessed wrong for lack of docs.
  - Only 4 of 165 issues link an outside reference.

  So the fix comes first, and it is not a web tool (section 6).
- **Web research is still worth building, as a scoped feature**, for planners and attended rooms. The
  rest of this conclusion is its design.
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
- **Search runs on a commercial index, Brave first and Exa second; the quality bake-off picks the
  default.** Self-hosted metasearch fails silently and breaches upstream terms. Hosted search tools put
  a model between maku and the query, and Google's and Bing's terms forbid this use. A private repo
  opts in only under a zero-data-retention contract (section 5).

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
| D9 | Private repos opt in (`.github/agent-factory.yaml` or class config), and only under a backend with a zero-data-retention contract (section 5). Every query is redacted, capped and logged. | Queries leave the cluster, gitleaks does not catch proprietary names, and Brave keeps queries 90 days while Exa trains on them, both by default. |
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

## 4. Trace analysis

**Source: GitHub only.** The VPN was down on 2026-12-10, so the room logs and the egress-proxy refusals
(question 1 below) were out of reach.

**Data:**

- 165 factory task issues, 2026-10-27 to 2026-12-08: ai-native-ref 115,
  terraform-aws-tailscale-subnet-router 15, cloud-native-ref 13, maku-demo-try 9, maku 6, five others 7.
- Their 155 linked pull requests, with bodies, comments, reviews and review lines.
- Found by the factory status comment.

**The pain these runs report is not docs. It is the toolchain and build hosts their checks need.**

| Question | Finding |
|---|---|
| 1. Proxy `not_allowed` refusals, by host | **pending**: needs the cluster. In cilium mode (the default), refusals show in Hubble only. |
| 2. Runs that guessed or failed for lack of docs | **0 of 155** PRs carry a reviewer or verdict line flagging a wrong API, field, flag, version or schema. No agent wrote that it could not look something up. |
| 3. Issues that link external references | **4 of 165** link a genuine outside reference: api.mistral.ai (2), maku.build (2), raw.githubusercontent.com, web.archive.org. The other hits are local or placeholder hosts: 127.0.0.1:1313, example.com, 169.254.169.254. Two issues link another GitHub repository. |
| 4. Triage signals (D11) | 15 issues carry an external-looking URL, mostly the placeholders above; 5 quote an error string; none says upgrade, bump or migrate. On this sample, a research step would almost never trigger. |
| The pain that is there | **31 of 155 PRs (20%)** say a check did not run because a tool or a host was out of reach. |

The 31 PRs break down as follows:

| Cause | PRs | Example |
|---|---|---|
| `terraform` (and `terraform-docs`) not installed | 10, all of terraform-aws-tailscale-subnet-router | #81: "terraform is not installed in the sandbox"; formatting "matched by hand" |
| Helm chart hosts beyond the egress (`task validate`, `task gates`) | 9, ai-native-ref and cloud-native-ref | #712: "renders ~20 chart hosts beyond the egress" |
| `cdn.jsdelivr.net` beyond the egress (`task docs`, the Hextra build) | 8 | #616: the agent stubbed the CDN assets to build offline |
| `hugo` or `mise` missing | 4, earlier runs | #431, #158 |
| A Go toolchain or module registry, `cosign`, `helm` through mise | 3 | runlore-kb #218, cloud-native-ref #3030 |
| No Docker daemon under gVisor | every ai-native-ref run that lists CI-only checks | by design |

The causes overlap within a PR.

**Caveats, which cut both ways:**

- **Prior censoring.** Issues are written by people who know the agent cannot browse, so tasks that
  need research may never be filed.
- **Agents don't confess.** An agent that guesses an API from memory does not say so, and a wrong
  guess that still passed review leaves no trace.
- **The sample.** The tasks are small and well specified, and mostly on the owner's own repositories.
- **Attended rooms are missing.** Interactive and Slack rooms, where D6 and D10 give web access, leave
  no GitHub trace.

**What this changes** (section 6):

- **The toolchain gap is the measured problem**, and it is a fix to the install window and the egress
  profiles, not a web tool.
- **Web research stays a feature for planners and attended rooms**, whose demand is still unmeasured.
  Build it after the fix, and measure first.

## 5. Search backend comparison

Desk comparison, vendor pages read 2026-12-10. The quality bake-off, 20 real questions from section 4
scored blind, is still to run. **[U]** marks a claim from a secondary source or marketing copy.

**Recommendation: Brave Search API as the first backend and Exa as the second.** Both sit behind
D13's interface, and the bake-off decides which one is the default. Tavily, SearXNG and the hosted
search tools are out, for the reasons below. **A private repo's opt-in (D9) requires a backend under a
zero-data-retention contract**: Brave Enterprise or Exa Growth. Without one, private repos stay off.

### What each candidate is

D7 needs a plain query-to-URL service: maku sends the redacted query itself and gets back URLs to
record for provenance.

| | Brave Search API | Exa | Tavily | Perplexity Search | SearXNG (self-hosted) | Provider-hosted (Anthropic, OpenAI, Vertex, Bing) |
|---|---|---|---|---|---|---|
| Plain query in, URLs out | yes | yes | yes | yes | yes | **no**: a model chooses and rewrites the query |
| Index | own, "no fallback" | own (neural + keyword) | hybrid; may forward queries to third parties such as Google | not checked | other engines, scraped | Anthropic uses Brave; others not stated |
| Price per 1,000 | $5 | $4 (`lite`) to $7 (`auto`); contents +$1 | $8 basic, $16 advanced | $5, or $1 `fast` | infrastructure only | $10 to $14, plus result tokens |
| Free allowance | $5 credit a month (~1,000 queries); free tier dropped Feb 2026 | $10 credit a month | 1,000 credits a month | not checked | n/a | Vertex: 5,000 a month |
| Query retention | 90 days; ZDR on Enterprise only | ZDR on Growth and Enterprise, covering subprocessors | open-ended; ZDR not in primary docs | ZDR by written agreement | upstream engines log our egress IP; no contract | varies; Bing queries leave Azure's compliance boundary |
| Training on queries | not stated; the ToS gives a broad licence over query data | **yes by default**, unless ZDR | **yes by default** ("may use… to improve") | **no** for API content | unknown per engine | n/a |
| Domain filters (for D16) | none on the API **[U]** | include/exclude, 1,200 entries, wildcards and paths | include 300, exclude 150 | not checked | per engine | allow or block lists; Vertex none |
| Company and terms | US, California law; DPA excludes query data | US; SOC 2 Type II; EU residency through sales | US; SOC 2; owned by Nebius since 2026-02 | US | none | Google's and Bing's terms forbid this use (below) |

### Why each is in or out

- **Provider-hosted search: out.**
  - **Google Vertex grounding:** the terms forbid using results "to identify destination pages for crawling or scraping", which is what D3's fetch does. It is also Gemini-only.
  - **Grounding with Bing:** returns no raw results, works only inside the approved Azure app, and is Azure OpenAI-only.
  - **Anthropic and OpenAI `web_search`:** both return URLs, but only around a model call, so the query maku redacted is not necessarily the query that gets searched. Both tie search to one model provider, against D7.
  - **Google Custom Search JSON API:** closed to new customers, and existing ones must leave by 2027-01-01.
- **SearXNG: out.**
  - **Upstream blocking:** Google and DuckDuckGo block or CAPTCHA datacenter IPs (searxng #4435, #2515, #2750). An engine that trips this is suspended for an hour, and the agent cannot tell a blocked engine from an empty result. That is the silent half-blind failure D5 exists to prevent.
  - **Terms:** scraping Google breaches its terms, and Google sued SerpApi over bypassing its protections in Dec 2025.
  - **What stays useful:** its GitHub, Stack Overflow and MDN engines, which are not general docs search.
- **Tavily: out.** Queries train its models by default, may be forwarded to Google, have no stated retention period, and run in the US with no ZDR in primary docs. Ownership changed in 2026-02.
- **Brave: first.**
  - **Fit:** its own index, the cheapest clean $5 per 1,000, and an exact-match query that suits error strings and flags. It is also the index behind Anthropic's own search tool.
  - **Costs:** 90-day query retention unless Enterprise ZDR, and no domain filter, so D16's baseline narrows the fetches, not the search.
  - **Terms to read:** §3(b)(i) bans storing results beyond "short-lived" storage the app needs. D7 records result URLs in the room log as provenance and keeps them for the room's lifetime. Read §3(b)(i) before relying on it. The fallback is to keep provenance URLs in the web service, for the run's lifetime only, and log only the fetched URLs to the room.
- **Exa: second.**
  - **Fit:** clean ZDR on Growth, domain filters large enough to scope searches to D16's baseline, and a code-context product for coding agents.
  - **Costs:** training on queries by default unless ZDR, US processing, and an API surface that churns (search types made legacy, `/research` retired 2026-10). Its semantic ranking may miss exact error strings **[U]**; the bake-off tests this.
- **Perplexity: a reserve.** It doesn't train on API content and costs $1 per 1,000 in `fast` mode, but its index and filters were not checked. Add it to the bake-off if Brave or Exa fails it.

### Cost

Cost is searches per research step × steps per day × price. **Illustrative only**: 15 searches per
step and 50 steps a day come to about 22,500 a month. That is about $115 on Brave or $90 to $160 on
Exa, before the quarantined reader's tokens. Those tokens will dominate. Section 4 replaces both inputs.

### Still to check

- **Brave §3(b)(i):** storing result URLs as provenance (above).
- **Commercial terms on passing results to another vendor's model:** the quarantined reader may run on a different provider than the one that served the search.
- **ZDR pricing:** what Brave Enterprise and Exa Growth cost.
- **Bake-off:** the 20 questions, scored for exact-match error strings, library versions and GitHub issues.

## 6. What to build: the fix, then the feature

### The fix: toolchain egress for checks (its own spec)

These are checks that CI runs but the sandbox can't, measured in section 4. It is a separate change to
existing mechanisms, all of them static and decided at create. None needs a mediated tool or an approval.

| Gap | Candidate fix | Mechanism already there |
|---|---|---|
| terraform, terraform-docs, hugo, cosign not installed | The repository declares its tools in `mise.toml`, and the install window reaches each tool's release host: `releases.hashicorp.com` for terraform, GitHub release assets for the others. | install set, `installProfileHosts` (`internal/runctl/config.go`); the window closes before the agent starts |
| Helm chart hosts for `task validate` / `task gates` | A pull-through mirror for charts (OCI) inside the cluster, so a run reaches one internal host instead of about 20 public ones. Alternatively, a per-repository chart-host list in the default branch's config, opened during the install only, if the render can run there. | egress profiles; the run's allow-list |
| `cdn.jsdelivr.net` for the docs build | Vendor the theme's assets into the repository, or let the docs build use local assets (#616 already did this by hand). No egress change. | the repository |
| No Docker daemon under gVisor | It stays CI-only, by design. | `ciOnly` in `.github/agent-checks.yaml` |

**Success measure:** fewer than 5% of factory PRs list a check as not run for a missing tool or
host, `ciOnly` entries aside. Today the figure is 20%.

**Spec:** [toolchain egress for checks](2026-12-10-toolchain-egress-for-checks-design.md). It puts
the hosts in operator-defined, install-only profiles, because RC7 says the platform names a run's
egress, never the repository's own file. It adds `prefetch` commands that run from the default
branch inside the install window.

### The feature: mediated web research (this spec)

Sections 1 to 3 and 5 stand, delivered in three phases so that demand is measured before it grows.

1. **Instrument first.** Before any web tool exists, record a reason code when a planner or an
   implementer says it needs outside information. Bring section 4's question 1 back once the VPN
   is up.
2. **Planner and attended rooms.**
   - D7's MCP service, with search on D13's first backend.
   - D3's provenance and D8's reader.
   - D6's per-run grant and D14's two surfaces.
   - The D16 baseline and denylist.
   - Public repositories only.
3. **The rest.**
   - The research step at triage (D11), once phase 1 shows a signal worth acting on.
   - Promotions as PRs (D15).
   - Private repositories under a ZDR contract (D9).

## 7. Open questions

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
