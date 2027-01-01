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

The App's refusals say what to do: link your account (`@maku link`), ask a maintainer to press
**Confirm**, or hand off from your coding agent instead. Each one, with its fix:
[Slack App › When Slack says no]({{< relref "/docs/use/interfaces/slack.md#slack-says-no" >}}).

## A task looks stuck {#stuck}

1. **Open the room and read the status line and NEXT.** A task waiting for you says so, and names the move. Check **Needs you** ([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md" >}})). From a terminal, `maku why <task>` says in one line why it stopped, then what to do next.
2. **Read NOW.** An agent still calling tools is working; long runs are normal up to their deadline.
3. **Queued, with no run?** Another task may hold the factory's run slots, or you hold the room's driver token ([hold]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#hold" >}})).
4. **Nothing moves, nothing needs you?** Label the issue `factory/stop`, then [continue it](#continue) or start over with `factory/ready`.

The factory answers a `factory/ready` it will not act on with a comment, and removes the label:

| Reason | Fix |
|---|---|
| `unauthorised_labeller` | The label was not a maintainer's: ask one to apply it |
| `edited_after_label`, `edited_after_start` | The issue changed after the label, or its project's Start: read it, then label or start it again |
| `task_active` | A task for this issue is still running: wait, or stop it first |
| `project_umbrella` | The issue is a project's umbrella, which never becomes a task: label a sub-issue instead |
| Can't wait for `acme/lib#12` | [Another repository's issue]({{< relref "/docs/use/workflow/plans-and-splits.md#whole-plans" >}}) |
| `model_unknown`, `model_public_only` | The `model:` label names no gateway alias, or an outside model for internal work: fix the label |
| `unsanitisable` | The text could not be made safe for an agent: simplify its markup |
| `skill_request_…`, `skill_source_untrusted`, `skill_import_invalid` | A `skill:` request broke the grammar, came from a non-maintainer, named an untrusted source, or broke skill limits: see [Skill requests]({{< relref "/docs/use/learning/skill-authoring.md" >}}) |

A task can also end without a pull request on purpose:

| Ending | Means |
|---|---|
| `no_change` | The default branch already does what the issue asks; the agent's last message says why. Nothing to merge |
| `issue_closed` | Someone closed the issue before a pull request existed. With a pull request open, the task goes on |
| `cancelled` | Its owner or a maintainer stopped it (`factory/stop`, **Stop**, `maku cancel`) |

## The machine went away {#lost-machine}

Agents often run on spot or preemptible nodes that the cloud provider can reclaim. When that happens, the factory notes it on the issue and restarts the run on the same branch and room.

The agent commits its unfinished work on exit so the new run resumes where it stopped (at most twice per task; no action needed).

## A run failed {#run-failed}

A run that fails on its own is not restarted; the issue explains why and waits for `/factory retry`. On a red CI check, a CI fix run reads the failed GitHub Actions job logs through `forge_read` without direct access to GitHub's log storage.

A model-provider refusal (rate limit, quota, billing, or auth) holds the task and retries after 1, 2, 4, 8, 16, and 30 minutes for any role (including the reviewer), escalating after six in a row. `maku approve` still works while a review is held.

## Out of time or money {#caps}

Every run and task has a deadline and spending cap ([chapter 5]({{< relref "/docs/use/workflow/following-and-steering.md#budgets" >}}), [Reference › Budgets]({{< relref "/docs/reference/budgets.md" >}})). At 80 % of its budget, the agent is told once to commit, push, and open the pull request. At the cap (or 20 steps after a warning that it has gone 80 steps without a commit), the run saves its work on its branch and stops. Past the factory's daily limit, labelled issues are refused with a comment.

| The run ended | Do |
|---|---|
| `budget-run` or `stalled` | `/factory retry`: the next run continues from the saved branch instead of starting over. After a second stop at the budget, split the issue |
| `budget-task` | The task cannot afford another run: approve its open pull request (`maku approve`), or split the issue |
| `deadline` | Split the issue, or use a workflow with a longer run |
| `not_met` | Sharpen the acceptance check, or `/factory retry deeper` |

A stopped run's open pull request still goes to the reviewer when every commit and push on it is the factory's own; otherwise it waits for a maintainer.

When a finished task had to be redone or stopped on a cap, the room page also offers one optional tip for your next task on that repository ([Recommendations]({{< relref "/docs/use/recommendations.md" >}})).

## Stop everything {#stop-everything}

To stop one task, label its issue `factory/stop` ([chapter 5]({{< relref "/docs/use/workflow/following-and-steering.md#stop" >}})).

To stop every task at once, label the factory's pinned control issue `factory/stop`. The factory stops taking new issues and ends every run. Your platform team has an emergency switch of its own ([Operate › Factory]({{< relref "/docs/operate/factory.md" >}})).

## Continue a stopped task {#continue}

An escalated task waits for you; its branch keeps everything the agents pushed. Comment `/factory retry` on the issue, press **Retry** in the room or the Slack thread, or run `maku retry <task>`: a run that stopped at its budget or stalled continues from its saved branch. `/factory retry deeper` (or **Run again deeper**, `maku retry <task> --deeper`) runs it one workflow up ([step-ups]({{< relref "/docs/use/workflow/plans-and-splits.md#step-up" >}})). A cancelled task stays cancelled: label the issue `factory/ready` again to start over.

## Undo an automatic merge {#revert}

Label the merged pull request `factory/revert` within 7 days ([chapter 7]({{< relref "/docs/use/workflow/merging.md#revert" >}})).

## Questions people ask {#frequently-asked-questions}

**Can an agent push to `main`?** No. Agents may push only to their own `agent/` branches. The merge bot merges, and only what you approved or one of the few low-risk kinds of change.

**Can my coding agent approve or start work on its own?** No. Its Maku tools never approve, merge or steer. Starting a task is your answer to a form, or your own label.

**Can it read our secrets?** It holds no long-lived credential: each run's GitHub token covers one repository and ends with the run.

**Can it reach the internet?** Only GitHub, the model gateway, and, when needed, package registries on the egress allow-list.

**Does a comment on the issue reach the agents?** No. The factory reads the issue's title and body when it is labelled, and comments that start with `/factory`. Edit the issue and re-apply `factory/ready`, or queue a note in the room.

**What if it goes in circles?** Its deadline or spending cap ends it, and you can stop it any time.

**Next:** keep the [cheat sheet]({{< relref "/docs/use/cheat-sheet.md" >}}) at hand for every label, comment, tool, and command on one page. Repository maintainers can configure automatic merging in [Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}).
