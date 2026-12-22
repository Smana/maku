# Headline and Compare page: design

**Status:** design; carries decisions A2 to A4, A6 to A9, A13 and A15 of the
[adoption programme](2026-12-22-adoption-programme-design.md). **Scope:** the README's first screen, the homepage hero,
the site and repository descriptions, a new Compare page, the renamed Alternatives page, analytics. **Depends on:** the
first version of the [public record](2026-12-22-maku-on-maku-design.md) page. **Supersedes** the headline chosen in
[`2026-10-18-adoption-story-design.md`](2026-10-18-adoption-story-design.md).

Facts are as of `0249a9b3`, 2026-12-22.

## C1. The words

| Place | Text |
|---|---|
| Headline | The open-source software factory for Kubernetes, where agents earn the right to merge. |
| Second line | Hand Maku an issue. Agents work in sandboxes on your cluster, on a dollar budget, and open a reviewed pull request. Each type of change starts in shadow: Maku records what it would have merged while you merge. You promote the types it gets right, in Git. |
| Short description (GitHub, page metadata) | The open-source software factory for Kubernetes, where agents earn the right to merge |

**Why this survives a rival reading it.** None of the READMEs of Optio, Kelos, Kora and Hive uses "GitOps" or talks about
earning a merge. Hive raises autonomy per repository; Maku does it per type of change.

**One name to watch.** GitHub ships "Agent Merge" for Copilot. It fixes failing checks, conflicts and review comments; its
documentation says that enabling it "does not enable auto-merge" and does not replace review. So the claim holds, but a
reader may confuse the two, and the hosted table says what each one does.

**Sentences the site may not contain:**

| Never | Because |
|---|---|
| "Bad merges are reverted automatically" | Maku opens the revert. A maintainer merges it, unless the repository sets `merge.autoRevert`, which is off by default |
| "The only auditable factory" | Hive documents an append-only, hash-chained log |
| "The AI Act requires this" | No source found that classes coding agents as high-risk |
| "Zero vendor lock-in", "black-box SaaS", "zero seat tax" | Slogans a reader cannot check. Say what they can swap instead |
| "Dark factory" | It invites the criticism Maku is built to answer |

A check in `task docs` keeps all five out of the README, the homepage and the docs. Decision records and the upgrade guide
are history and are exempt.

## C2. One thing to do

The hero has one main button, **Try it on your laptop**, and one quiet link, **See a recorded run**. The pilot button
leaves the hero and the README's first screen; the pilot page stays, linked from Get started and Install. The README's
"Pilot Maku with your team" section becomes "Use Maku in your project": public repositories welcome, Discussions for
help, the pilot guide for private code.

Below the hero, the homepage keeps its sections. It gains a two-line strip under the hero with the current month's
record and a link to Compare.

## C3. The Compare page

`website/content/docs/concepts/compare.md`, title "Maku compared with other factories", `diataxis: explanation`.

**Order:** what Maku is for in two sentences; the main table; "Choose another one if"; the hosted table; how this was
checked.

**Main table, eleven rows.** Maku first, then Optio, Kelos, Kora, Hive.

| Row | Maku | Optio | Kelos | Kora | Hive | Who does best |
|---|---|---|---|---|---|---|
| Who merges | You, until you promote that type of change | Auto-merge when configured | A person; no auto-merge found | A person | Auto-merge at its top autonomy level, set per repository | Maku |
| After a bad merge | Opens the revert; pauses that type after too many | Not found in their docs | Not found | Not found | A person reverts, by its guide | Maku |
| Spending limit | Dollars per run, stopped at the gateway | Blocks the next attempt, not the current one | Daily; does not stop a running task | Dollars per run, stopped at its gateway | Seven-day token budget | Maku and Kora |
| Isolation of a run | gVisor or a microVM by default | Runtime class, off by default | Runtime class, optional | Pod with Landlock, separate shell pod | Opt-in: Kata, OpenShell, Substrate | Maku |
| Record of what happened | Append-only log the broker cannot rewrite | Action log, kept for set days | Kubernetes objects; no run log described | Ordered events, 30 days by default | Append-only, hash-chained; must be enabled | Maku and Hive |
| Coding agents | OpenCode, OpenHands | Eight, with Claude Code and Codex | Six, with Claude Code | Claude Code, Codex, OpenCode | Claude Code, Copilot, Codex and others | **Optio** |
| Git hosts | GitHub | GitHub, GitLab, CodeCommit | GitHub | GitHub, GitLab | GitHub; others not production-ready | **Optio and Kora** |
| Steering a live run | Yes | Yes | Yes | Yes | Yes, for contributor runs | Even |
| To install | Cluster with sandbox nodes, model gateway, OIDC, PostgreSQL, two GitHub Apps | Helm chart, setup script | One command, cert-manager | Operator with Istio, SPIRE, Postgres, Redis | Manifests | **Kelos** |
| Maintainers and backing | One person | No maintainers file found | No maintainers file found | Four maintainers, one company | CNCF Sandbox, with adopters listed | **Hive** |
| Licence | Apache-2.0 | MIT | Apache-2.0 | Apache-2.0 | Apache-2.0 | Even |

Bold marks the rows Maku loses. Every cell was read again at the source on 22 December, at the commits the plan pins. The
"Who does best" column is for this spec: the page does not print it.

**"Choose another one if", one line each:**

- **Optio** if you want Claude Code today, on GitHub, GitLab or CodeCommit, and auto-merge for a whole repository is enough.
- **Kelos** if you want agents as plain Kubernetes objects and will build the workflow yourself.
- **Kora** if you want a hard dollar cap with Claude Code or Codex, on GitHub or GitLab, and a person merges everything.
- **Hive** if you maintain open-source projects and want community backing and repository-wide autonomy levels.
- **GitHub Copilot or Agentic Workflows** if you are happy on GitHub's runners and do not want to run a cluster.

**Hosted table, four questions:** where the agent runs, who holds the model key, who merges, how spending is capped. A
sentence under it says which of them is open source. **Columns:** GitHub (Copilot agent and Agentic Workflows), Cursor / Grok Build, Devin, Factory, Warp.

## C4. Rules for a cell

1. Every claim about another project links to that project's own page or file. A file link is pinned to a commit.
2. Page data lives in `website/data/compare.json`: value, source link, date checked. The table is rendered from it.
3. The page prints the date of the oldest check in the table.
4. Unknown is written "not found in their docs". It never becomes "no".
5. The site build fails when a cell about another project has no source, or an unpinned GitHub file link, so `task check`
   does too. A second check, run monthly in CI and never blocking a pull request, reports entries older than 45 days.
6. The page says "Wrong or out of date? Tell us", linking to the issue template. A correction from the project concerned is
   applied first and discussed after.
7. No star counts: they change daily and prove nothing about fit.
8. The page says plainly that the other projects were read, not run.

## C5. The Alternatives page

It becomes "Design choices by layer", at `/docs/concepts/design-choices/`, with an alias from `/docs/concepts/alternatives/`.
Every anchor stays: decision records link to them. Its first paragraph points to Compare. Links in the README, the
decision records and the site change to the new address. No other content changes.

Compare gets an entry in the top menu, between Demo and Status.

## C6. Analytics

**Decision:** GoatCounter: open source, no cookies, and unique visits told apart by a hash it describes as
non-identifiable. Its authors say no GDPR notice is needed; that is their reading, not legal advice to us. The free hosted
service, on a code the owner creates, since running another service to count visits would be excessive.

- Counts pages and referrers. Not `/demo/` replays, whose addresses can carry a room id, and never a query string: its
  script would send one by default.
- Off unless `params.analytics.goatCounter.code` is set, the theme's own setting, so forks and local builds send nothing.
- The script is served from maku.build, not from a third-party host. The counts go to GoatCounter.
- The site footer says what is counted.

## Acceptance

1. `task docs` and the site build pass; every old Alternatives link still resolves, anchors included.
2. The Compare page renders from data, and removing one source makes the check fail.
3. On a 360 px wide screen the main table scrolls sideways and its first column stays visible.
4. The README's first screen has one call to action and no pilot link.
5. No page contains a sentence from C1's list.
6. The headline ships in the same release as the record page, or later. Never before.

## Out of scope

A visual redesign, translated pages, comparison pages per rival, and running the rivals.
