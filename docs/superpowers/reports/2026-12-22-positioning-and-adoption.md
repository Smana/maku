# Maku needs visitors and a narrower claim, not more features

**Date:** 22 December 2026. **Read at:** `origin/main` `0249a9b3` (v0.65.0). **Notes:** kept locally, not committed. Builds on the 9 December (not committed) and 16 December feature comparisons and does not repeat them.


## Conclusion

1. **The tagline is taken.** "The open-source software factory for Kubernetes" describes at least four Apache-2.0 or MIT projects. [Kora](https://github.com/runkora/kora) says "Run a software factory on your own Kubernetes cluster". Five vendors also put "software factory" on their homepages.
2. **"Auditable" and "self-hosted" are taken too.** [Hive Commons](https://github.com/hivecommons/hive), a CNCF Sandbox project, documents a policy-gated merge and a [hash-chained audit log](https://github.com/hivecommons/hive/blob/v6/src/docs/audit-log.md).
3. **One claim is still open: autonomy earned per type of change.** Maku records what it would have merged, promotes a class only on that record, and pauses the class after too many reverts. I found no other project that does this.
4. **Adoption is blocked at the top of the funnel.** No outsider has ever opened an issue or a pull request. More features cannot fix that.
5. **Once people arrive, three things will turn them away:** no Claude Code or Codex harness, an install with about 14 prerequisites, and a single maintainer.

**First move:** submit a talk to Cloud Native Rejekts, whose call closes on **3 January 2027**.

## Where Maku stands

| Signal, 22 December 2026 | Value |
|---|---|
| Age, releases | 12 weeks, about 65 minor versions |
| Stars, forks | 3, 0 |
| Outside issues, outside pull requests | 0 of 95, 0 of 997 (76 are Dependabot's) |
| Outside confirmation of the 15-minute quickstart | none; the status page lists it as still to do |
| Analytics on maku.build | none found |

This is early, not abnormal. Kora got its first outside issue or pull request on day 84. K9s and k3sup had outsiders within 1 to 8 days, and neither needs a model key or a GitHub App.

## Who Maku is really compared with

### Direct open-source rivals

| | Stars | Stronger than Maku on | Weaker than Maku on |
|---|---|---|---|
| [Optio](https://github.com/jonwiggins/optio) (MIT) | 1,163 | Reach: 8 agent runtimes, GitHub, GitLab and CodeCommit, 15 triggers. Its Show HN got 88 points | Budgets only block the next attempt; sandboxing and egress limits are off by default |
| [Kelos](https://github.com/kelos-dev/kelos) (Apache-2.0) | 373 | Simple CRDs, one-command install, 6 agent CLIs, Jira and Linear | No merge gate found; the daily budget does not stop a running task |
| [Kora](https://github.com/runkora/kora) (Apache-2.0) | 170 | Identity and credential injection; Claude Code, Codex and OpenCode; hard per-run dollar cap | No merge gate; events deleted after 30 days by default |
| [Hive Commons](https://github.com/hivecommons/hive) (Apache-2.0) | 107 | CNCF Sandbox, 5 maintainers, 7 listed adopters, published outcome data | No per-run dollar cap found; reverts are manual; sandbox is opt-in; no CRDs or Helm chart found |

Maku's alternatives page compares layers (runtime, gateway, harness). It does not mention Optio, Kelos, Kora or Hive, which are the first names an evaluator will bring up.

### The products you named, and the most used ones

| Product | Status today | What it means for Maku |
|---|---|---|
| **Cursor** | Renamed [Grok Build](https://grok.com/product/build) on 30 November, owned by SpaceX. "Build your AI software factory" | Owns the phrase through sheer reach. Self-hosted workers still leave the agent loop in its cloud |
| **Amp** | "The Agent for Companies of the Future". [Free self-hosted runners](https://ampcode.com/pricing) on every plan | Running on your own machines is no longer a paid extra |
| **StrongDM** | [Part of Delinea](https://delinea.com/strongdm) since March. Its factory was an internal lab; [Attractor](https://github.com/strongdm/attractor) is three specification files and no code | A source of ideas, not a competitor. Its "no human review" rule drew the criticism that Maku's gate answers |
| **GitHub** | Copilot agent, plus the MIT-licensed [Agentic Workflows](https://github.com/github/gh-aw) (5,876 stars) with a per-run credit cap and a merge output | The default for a GitHub team. Maku must justify a cluster against a workflow file |
| **Warp, Factory, Devin, Ona** | Warp and Factory lead on "software factory". Ona belongs to OpenAI | Mostly vendor-hosted control planes. Factory sells a fully self-hosted build, through sales only |
| **Claude Code, Codex** | Most used at work: [Claude Code 39%, Copilot 21%, Codex 16%, OpenCode 7%](https://blog.jetbrains.com/research/2026/08/ai-coding-agent-adoption-2026/) | These are harnesses. Maku should run them, not compete with them |

The category is still open: in a [vendor-run survey](https://www.sonarsource.com/company/press-releases/sonar-releases-2027-developer-survey-report/), 5% use a software factory now and 34% expect to within a year.

## Recommended positioning

**Audience:** maintainers and platform teams who already run Kubernetes, GitOps and GitHub, and whose review queue is the bottleneck.

**Pain to lead with:** review capacity, then cost. A [study of 655 firms](https://www.beri.net/article/harvard-jellyfish-study-ai-coding-agents-code-review-bottleneck-output-employment-engineering-org-design) (not peer reviewed, read through secondary coverage) found 35.7% more pull requests and 56.1% longer waits for approval after adopting agents. Self-hosting and lock-in are widely argued but are the least measured complaints, so they belong in the supporting lines.

**Proposed first screen:**

> # Let coding agents merge only what they have earned
>
> Maku is an open-source software factory for Kubernetes. It turns issues into reviewed pull requests in sandboxes on your cluster, with a dollar cap on every run.
>
> Every type of change starts in shadow: Maku records what it would have merged while you merge. Promote the types it gets right. If main goes red, it opens the revert and can pause that type of change.

| Claim | Is it safe? |
|---|---|
| "Software factory" | Keep it in the description for search. Not as the headline |
| "Earned per type of change, from its shadow record" | Yes, dated. Hive raises autonomy per repository; its shadow modes, and Cromford's, are internal rollout switches |
| "A log even the broker cannot rewrite" | Yes, as a supporting line. "The only auditable factory" is false |
| "Reverts bad merges automatically" | **No.** Maku opens the revert; it merges on its own only if the `revert` class is live |
| "The AI Act requires this" | **No.** The logging duty covers high-risk systems, and I found no source that classes coding agents as such |

**The weak point is proof.** The 41-PR case study used no live merge policy, and every live result comes from your own clusters. The headline becomes credible once you publish shadow agreement, reverts and cost per merged pull request. Hive already publishes its numbers, including the bad ones.

## What to do, in order

Size is scope, not time: **S** is settings or docs, **M** is one component, **L** is a new subsystem.

| # | Action | Why | Size |
|---|---|---|---|
| 1 | **Submit talks:** [Rejekts](https://sessionize.com/cloud-native-rejekts-eu-2027/) by **3 January** (Barcelona, 13–14 March) and [Cloud Native Days France](https://www.cloudnativedays.fr/) by **21 January** (Paris, 3 June). Topic: what 41 agent-written pull requests cost, including the 36% of spend that never merged | KubeCon EU's main call is closed. Comparable projects grew through repeated talks and posts, not one launch | S |
| 2 | **Fix what a security reviewer checks first.** The [public Scorecard](https://scorecard.dev/viewer/?uri=github.com/Smana/maku) shows 6.1, with zeros for vulnerabilities (45 known) and signed releases (the CLI binaries are unsigned; images and charts are signed) | It contradicts a security-first pitch | S–M |
| 3 | **Make the repository findable and open:** replace the `factory-ai` topic (a competitor's name) with `kubernetes`, `software-factory`, `gitops`, `coding-agents`, `claude-code`; turn on Discussions; add issue templates, code of conduct, MAINTAINERS, GOVERNANCE, Artifact Hub, and analytics on maku.build | Cheap, and CNCF requires several of them | S |
| 4 | **Replace the first screen, and write "Maku compared with Optio, Kora, Kelos, Hive and Copilot"**, dated, including where each one wins | The evaluator's question has no page today | S |
| 5 | **Finish the rename now.** Charts, the fence file and labels still say `agent-factory` or `factory/`. Also do the trademark check that `naming.md` leaves open | Breaking changes are free while nobody depends on them, and talks fix the name in public | M |
| 6 | **Add Codex and Claude Code as harnesses.** Codex first: its CLI is Apache-2.0, so it fits the open-source rule in ADR-0041. Claude Code as an opt-in needs that decision amended. Test first that each sends its model calls through `maku-gateway`, or the dollar cap does not hold | The clearest product gap: all four direct rivals run Claude Code | M each |
| 7 | **Put a dollar cap in `task demo`** | The demo has no sandbox and no caps, so it hides what the pitch promises | M |
| 8 | **Recruit three open-source projects before a company.** Start with people around Flux, Crossplane, Headlamp and your cloud-native-ref users (107 stars). Offer public repositories and pod mode | First adopters elsewhere were mostly nearby open-source projects. Hive's first took 68 days. A private-code pilot asks a stranger for far more trust | S |
| 9 | **Find a second maintainer,** and publish who can release and what happens if you stop | CNCF postponed [Isola](https://github.com/cncf/sandbox/issues/503) citing one maintainer and no adopters; it accepted Hive, which had reported 54 stars two weeks earlier | – |
| 10 | **Offer a monthly stable release** beside the current pace | Five minor versions a week reads as unstable | S |

### One bet to test before building: the gate without the agents

Maku can already adopt Renovate's pull requests and judge them [with no agent run](https://maku.build/docs/concepts/factory/#adopted-classes). Packaged alone, that would need no sandbox and no model key, and it would show the headline claim on pull requests people already have. Later it could judge pull requests from Copilot, Codex or Devin.

```mermaid
flowchart LR
  replay["Recorded room<br/>no install"] --> gate["Gate only (proposed)<br/>shadow verdicts on Renovate PRs"]
  gate --> demo["Laptop demo<br/>with a dollar cap"]
  demo --> oss["Open-source project<br/>public repositories"]
  oss --> pilot["Company pilot<br/>private repositories"]
```

It is a bet because merge policy was not among the top requests in the rivals' issue trackers I read, Renovate has its own automerge, and today the gate ships only inside the full install. **Test:** show the shadow report to five maintainers who use Renovate. Build it only if three ask to run it.

## What not to do

- **No new capability areas for now.** The 93 commits my checkout was behind include cloud diagnostics, multiplayer rooms and team comments. None of them brings a visitor.
- **No GitLab or Forgejo adapter until an adopter asks.** If you build one first, choose GitLab: 31% use it at work, against 56% for GitHub (vendor survey, read only as a search extract). Your roadmap lists Forgejo first.
- **Do not count on Hacker News.** Kubernetes agent projects mostly got 1 to 9 points; Optio is the exception. Wait until the demo needs less setup. r/opensource now bans AI projects.
- **Do not chase Jules users,** although it closes on 31 December. They used a hosted agent; Maku needs a cluster.
- **Do not say "dark factory".** It draws the accountability criticism that Maku is built to answer.

## Targets to 29 March 2027

That is the first day the repository is old enough for a CNCF Sandbox application.

| Measure | Today | Target |
|---|---|---|
| People outside the project who finished the quickstart | 0 known | 10 |
| Outside issues or pull requests | 0 | 10 |
| Projects running Maku, listed in ADOPTERS | 0 | 3 |
| Active maintainers | 1 | 2 |
| Published shadow agreement, reverts and cost per merged pull request | case study only | monthly |

The targets are my judgement; no benchmark for this niche exists. If fewer than three outsiders finish the quickstart by the end of February despite a talk or article, the problem is the product's entry cost, and the gate-only bet moves to first place.

## Confidence and limits

- **Well supported:** the taglines, star counts, event dates and rival documentation, read at the source on 22 December.
- **"I found no other project that does this"** rests on documentation and code search in six repositories, not on running them. Hive and Kora release almost daily, so recheck before publishing.
- **Not measured by anyone I found:** demand for self-hosted coding agents, or the size of the Kubernetes niche.
- **Weak sources:** most cost and governance surveys come from vendors selling the remedy.
- **Not covered:** Reddit reception, rivals' funding, and hands-on trials of Optio, Kora, Kelos or Hive. Trying Optio and Kora yourself would be the best next check.
