---
title: "8. When things go wrong"
linkTitle: "8. When things go wrong"
weight: 80
diataxis: how-to
description: "Fix a set-up problem with maku doctor, a Slack user that is not linked, a stuck room, a failed run, stopping one task or all of them, and the questions people ask."
aliases:
  - /docs/guide/when-things-go-wrong/
---

By the end of this chapter you will fix the common set-up problems yourself, unstick a task, and know how the factory recovers on its own.

## Start with `maku doctor` {#doctor}

`maku doctor` checks your set-up in the order things fail, and prints the fix for each. Run it first, whatever is wrong:

```text
ok   dns: rooms.example resolves
ok   tls: the certificate chain is trusted
ok   login: the token is valid
ok   github: your GitHub identity is linked
ok   skill: /home/you/.claude/skills/maku-handoff is vX.Y.Z
```

A failing check reads `FAIL <check>: …` with its fix, and a `warn` line flags something to look at without failing the run.

| Symptom | Cause | Fix |
|---|---|---|
| `maku: command not found` | Not installed | Download it from a [Maku release](https://github.com/Smana/maku/releases), check it against `maku.sha256` |
| `not configured` | No config yet | Copy the `maku configure …` line from the room list's **Use maku from your terminal** fold |
| `FAIL dns`, or `no such host` on the rooms address | Off the private network (for private-exposure installs) | Connect to your organisation's VPN or private gateway, then run `maku doctor` again |
| `FAIL tls`, or `x509: certificate signed by unknown authority` | Internal CA certificate is not trusted | Add the CA certificate your platform team gave you to your trust store ([chapter 2]({{< relref "/docs/use/workflow/before-your-first-task.md#five-things" >}})) |
| `FAIL login`, `not_logged_in`, or your agent says you are signed out | Your session ended | Follow your agent's [sign-in prompt]({{< relref "/docs/use/interfaces/cli.md#login-expires" >}}), or run `maku login` |
| `FAIL github`; `maku rooms` lists nothing | Your GitHub account is not linked to your sign-in | Open `/link/github` on the room pages and press **Link GitHub** ([GitHub link]({{< relref "/docs/install/github-link.md" >}})) |
| A `403` on the room list | You are not in the configured rooms member group | Ask an administrator to add you |
| `FAIL skill` | A `maku-handoff` skill from another `maku` release | Run `maku setup <client>` again, or delete the stale copy |
| Your coding agent has no factory tools | The client was running before `maku setup` | Restart it; for OpenCode, `maku doctor` says whether its background service needs a restart |

## Slack says no {#slack}

| You see | Fix |
|---|---|
| `Not proposed: … is not linked to a GitHub account here` | Mention `@factory link`, open the page it sends you, press **Link** |
| `Not filed: … is not a maintainer of …` | Ask a maintainer of the repository to press **Confirm** |
| `Not proposed: the planner reads public repositories only` | The work is in a private repository: hand it off from your coding agent or GitHub instead |
| `Proposal not posted: this plan covers N issues and Slack files one` | One mention per issue, or use your coding agent |
| No answer at all | The app is not in the channel, or the channel is not served: invite `@factory`, ask your platform team |

Full Slack behaviour and flows live in [Use › Slack]({{< relref "/docs/use/interfaces/slack.md" >}}).

## A task looks stuck {#stuck}

1. **Open the room and read the status line and NEXT.** A task waiting for you says so, and names the move. Check **Needs you** ([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md" >}})). From a terminal, `maku why <task>` says in one line why it stopped, then what to do next.
2. **Read NOW.** An agent still calling tools is working; long runs are normal up to their deadline.
3. **Queued, with no run?** Another task may hold the factory's run slots, or you hold the room's driver token ([hold]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#hold" >}})).
4. **Nothing moves, nothing needs you?** Label the issue `factory/stop`, then [continue it](#continue) or start over with `factory/ready`.

The factory answers a `factory/ready` it will not act on with a comment, and removes the label:

| Reason | Fix |
|---|---|
| `unauthorised_labeller` | The label was not a maintainer's: ask one to apply it |
| `edited_after_label` | The issue changed after the label: re-apply it |
| `skill_request_invalid` | The issue's `skill:` line breaks the grammar: fix it and re-apply the label |
| `skill_request_not_maintainer` | A skill request needs a maintainer's label |
| `skill_request_unsupported` | Only `skill: generate` and `skill: remove` are acted on |
| `skill_not_found` | `skill: remove` named a skill not on the default branch: check the Skills tab and re-file |
| `skill_removal_branch_exists` | Branch `maku/skill-remove-<name>` remains from a closed removal PR: delete the branch and re-file |
| `skill_removal_off` | Skill removal is not wired on this factory: connect the merger App or factory App with `contents: write` |
| `skill_path` | On a PR: changes files under `.agents/skills/`: a maintainer reviews it and merges it by hand; an approval does not merge it |
| `changes_requested` | On a PR: approve the current head again once the agent revised it, or to merge it as it stands |
| `deadline` | The run hit its time limit: split the issue, or use a workflow with a longer run |
| `skill_security` | On a PR: the skill security scan reported a high/critical finding or could not run; push a fix or comment `/factory skill-override <40-hex-sha> <why>` ([security scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}})) |
| `task_active` | A task for this issue is still running: wait, or stop it first |
| `project_umbrella` | Project umbrella: groups sub-issues and never becomes a task. Label a sub-issue instead |
| `unsanitisable` | The text could not be made safe for an agent: simplify its markup |

## The machine went away {#lost-machine}

Agents often run on spot or preemptible nodes that the cloud provider can reclaim. When that happens, the factory notes it on the issue and restarts the run on the same branch and room.

The agent commits its unfinished work on exit so the new run resumes where it stopped (at most twice per task; no action needed).

## A run failed {#run-failed}

A run that fails on its own is not restarted; the issue explains why and waits for `/factory retry`.

A model-provider refusal (rate limit, quota, billing, or auth) holds the task and retries after 1, 2, 4, 8, 16, and 30 minutes for any role (including the reviewer), escalating after six in a row. `maku approve` still works while a review is held.

## Out of time or money {#caps}

Every run and task has a deadline and spending cap ([chapter 5]({{< relref "/docs/use/workflow/following-and-steering.md#budgets" >}}), [Reference › Budgets]({{< relref "/docs/reference/budgets.md" >}})). At 80 % of its budget, the agent is told once to commit, push, and open the pull request. At the cap — or 20 steps after an 80-step no-commit warning — the run saves its branch and stops. `/factory retry` continues from that branch; after a second budget stop, split the issue. Past the daily limit, labelled issues are refused with a comment.

If a run stops at its budget, stalls, or misses its acceptance check with an open pull request, it still goes to the reviewer when every commit and push is the factory's own; foreign commits or pushes keep it with a maintainer.

## Stop everything {#stop-everything}

To stop one task, label its issue `factory/stop` ([chapter 5]({{< relref "/docs/use/workflow/following-and-steering.md#stop" >}})).

To stop every task at once, label the factory's pinned control issue `factory/stop`. The factory stops taking new issues and ends every run. Your platform team has an emergency switch of its own ([Operate › Factory]({{< relref "/docs/operate/factory.md" >}})).

## Continue a stopped task {#continue}

A stopped task stays stopped. Its branch keeps everything the agents pushed, and a new run can carry on from there. Ask your platform team to start it, or follow the terminal workflow in [the `maku` CLI]({{< relref "/docs/reference/cli.md#acting-on-a-task-from-the-terminal" >}}).

## Undo an automatic merge {#revert}

Label the merged pull request `factory/revert` within 7 days ([chapter 7]({{< relref "/docs/use/workflow/merging.md#revert" >}})).

## Questions people ask {#frequently-asked-questions}

**Can an agent push to `main`?** No. Agents may push only to their own `agent/` branches. The merge bot merges, and only what you approved or one of the few low-risk kinds of change.

**Can my coding agent approve or start work on its own?** No. `maku` and the factory's tools never approve, label, or merge. Starting a task is your answer to a form, or your own label.

**Can it read our secrets?** It holds no long-lived credential: each run's GitHub token covers one repository and ends with the run.

**Can it reach the internet?** Only GitHub, the model gateway, and, when needed, package registries on the egress allow-list.

**Does a comment on the issue reach the agents?** No. The factory reads the issue's title and body when it is labelled, and comments that start with `/factory`. Edit the issue and re-apply `factory/ready`, or queue a note in the room.

**What if it goes in circles?** Its deadline or spending cap ends it, and you can stop it any time.

**Next:** keep the [cheat sheet]({{< relref "/docs/use/cheat-sheet.md" >}}) at hand for every label, comment, tool, and command on one page. Repository maintainers can configure automatic merging in [Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}).
