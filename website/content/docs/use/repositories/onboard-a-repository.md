---
title: "Onboard a repository"
weight: 10
description: "Add a GitHub repository to a running Maku install, verify every seam with maku repo check, and run your first task on it."
diataxis: how-to
aliases:
  - /docs/onboard-a-repository/
  - /docs/use/onboard-a-repository/
---

Add a GitHub repository to a running Maku install, verify every seam with `maku repo check`, and run your first task on it. If you do not have a cluster install yet, start with [Install on your cluster]({{< relref "/docs/install/_index.md" >}}) or try the local loop in [Quickstart]({{< relref "/docs/get-started/quickstart.md" >}}).

![Onboard A Repository. Maintainer; maku CLI; GitHub repository; Cluster (Factory); Maintainer to maku CLI: maku repo add acme/my-service --out ./onboard ...; maku CLI to GitHub repository: Read default branch, visibility & required checks via gh; maku CLI to Maintainer: Write repo/, factory/, github/ & README.md; and 10 more](/images/diagrams/docs-use-repositories-onboard-a-repository-onboard-a-repository.svg)

## Before you start

You need a running Maku install ([Install on your cluster]({{< relref "/docs/install/_index.md" >}})), `kubectl` pointed at the factory's cluster, and the GitHub CLI (`gh`) signed in with an account that can read the repository and administer its branch rulesets. The repository's default branch must already require at least one CI status check in a branch ruleset or classic branch protection: the merge gate refuses to auto-merge on a branch with no required check, and `maku repo add` reads those required checks from GitHub so you do not copy them by hand.

Maku merges a repository's pull requests only when both of these hold, and `maku repo add` refuses one
that lacks either:

| Needs | Because |
|---|---|
| A default branch named `main` | The merge gate merges into `main` only |
| Required checks posted by GitHub Actions | A check from another CI (CircleCI, Jenkins) or a commit status never counts, so a pull request would wait for it, then go to a person |

Run `maku repo add` with the repository's `owner/name`, an output directory, and the slugs of your install's two GitHub Apps:

```bash
maku repo add acme/my-service \
  --out ./onboard-my-service \
  --factory-app acme-factory \
  --agents-app acme-agents
```

If your Apps are private, add `--factory-app-id ID` with the factory App's ID from its settings page: GitHub answers a private App's public lookup with 404, so `repo add` then looks neither App up and builds the install URLs from the slugs.

If a third App merges (`mergerLogin` names it), add `--merger-app SLUG`, and `--merger-app-id ID` when it is private: the ruleset must trust that App's ID.

`maku repo add` inspects the repository through `gh` (default branch, visibility, required status checks, and your GitHub login as the initial maintainer) and writes five files under `--out` without touching the cluster or opening a pull request:

- `repo/.github/maku.yaml` — the ownership fence for the repository's default branch.
- `factory/repository-my-service.yaml` — the `Repository` custom resource for your GitOps repository.
- `github/ruleset-merge-gate.json` and `github/apply-ruleset.sh` — the default-branch ruleset requiring `maku/merge-gate` and the `gh api` script that creates or updates it.
- `README.md` — the exact commands and App installation URLs for this repository.

Pass `--maintainer LOGIN` (repeatable) to list additional maintainers, `--check NAME` (repeatable) if your account cannot read classic branch protection, `--leak-scan-check NAME` to pick which required check scans for leaked secrets (default: the first required check), and `--factory NAME` or `--namespace NS` if your `Factory` object is not `agent-factory` in namespace `maku`.

## The two Apps

Install both the factory App and the agents App on the repository using the two installation URLs `maku repo add` prints (and records in `README.md`):

```text
https://github.com/apps/acme-factory/installations/new
https://github.com/apps/acme-agents/installations/new
```

Select the target repository on each page and grant the requested permissions. The factory App reads issues, pull requests, rulesets and commit statuses, posts `maku/merge-gate`, and merges pull requests when the gate arms; the agents App is the identity from which per-run installation tokens are minted so agent pushes never share the merger's credentials ([GitHub Apps]({{< relref "/docs/install/github-apps.md" >}})). Installing `policy-bot` is optional and only needed when you delegate approval-rule evaluation to an external status check ([policy-bot]({{< relref "/docs/install/github-apps.md#policy-bot-an-optional-fourth-app" >}})).

## The fence file

Copy `repo/.github/maku.yaml` into the repository and commit it to the default branch:

```yaml
factory: agent-factory
```

The fence file names the single `Factory` allowed to act on the repository ([The ownership fence]({{< relref "/docs/reference/config.md#the-ownership-fence" >}})). Maku also reads its former name, `.github/agent-factory.yaml`, until v0.80 ([the rename]({{< relref "/docs/operate/upgrading.md#the-chart-and-file-rename" >}})). Before taking intake, running schedules, admitting API runs, or merging a pull request, the factory reads `.github/maku.yaml` from the default branch and verifies that `factory` matches its own name. If a second cluster or a stale staging install can see the same repository, the fence keeps it inert. Wait until the commit is on the default branch before running `maku repo check`.

## The Repository object

Commit `factory/repository-my-service.yaml` to the GitOps path that reconciles your factory namespace (or apply it with `kubectl apply -f` while testing). Because `maku install --print` writes shared merge settings (`mergerLogin`, `verifyFor`, `revertWindow`, `breaker`, `approveToMerge`) once on the `Factory`'s `spec.mergeDefaults` ([Write the install]({{< relref "/docs/install/_index.md#write-the-install-maku-install---print" >}})), the generated `Repository` stays twelve lines:

```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: Repository
metadata: {name: my-service, namespace: maku}
spec:
  factoryRef: agent-factory
  repository: acme/my-service
  maintainers: [alice]
  triggerLabel: factory/ready
  merge:
    requiredChecks: [ci]
    verifyChecks: [ci]
    leakScanCheck: ci
```

If your `Factory` does not set `spec.mergeDefaults`, pass `--merge-defaults=false` to `maku repo add` so those five keys are written directly into `spec.merge` ([Factory resources]({{< relref "/docs/reference/merge-policies.md#factory-resources" >}})). Without explicit policy bindings, every catalog policy is evaluated in `shadow` mode on every agent pull request: the gate posts its decision record on the pull request without auto-merging.

If the repository is private or internal, `maku repo add` requires `--acknowledge-private-code` and writes `spec.privateCode.acknowledged: true` into the `Repository`. That field records the repository owner's agreement that repository contents are sent to the configured model providers ([Private code]({{< relref "/docs/install/_index.md#private-code" >}})). Without it, the factory refuses new tasks on private repositories.

For a web application or a documentation site, add `spec.screenshots` so the implementer and tester can check their changes in a headless browser, and humans see the screenshots in the room ([Browser verification]({{< relref "/docs/use/repositories/browser-verification.md" >}})).

## The merge gate ruleset

Review `github/ruleset-merge-gate.json` and `github/apply-ruleset.sh`, then apply the ruleset with a GitHub token that has admin access to the repository:

```bash
bash ./onboard-my-service/github/apply-ruleset.sh
```

The script is idempotent: it creates (or updates) a default-branch ruleset named `default branch: the merge gate, for agent pull requests`. Its one rule requires the `maku/merge-gate` status check, pinned to your factory App's `integration_id`. The factory App and the repository's maintain, write and admin roles may bypass it on a pull request, so people still merge their own work. It does not block force-pushes or branch deletion: keep your own ruleset for those ([Branch protection for the merge gate]({{< relref "/docs/concepts/factory.md#branch-protection-for-the-merge-gate" >}})).

**Private repository on GitHub Free:** GitHub has no rulesets there, and the script fails with `HTTP 403: Upgrade to GitHub Pro`. Make the repository public or upgrade the plan, then run it again. Until then nothing on GitHub requires `maku/merge-gate`.

## CI workflows are yours to write {#workflows}

Commit the repository's first `.github/workflows/` file yourself, before the first task. GitHub refuses an agent's push that adds or changes one, so a run cannot change the CI that judges it ([GitHub Apps]({{< relref "/docs/install/github-apps.md" >}})).

## The first task

Once the `Repository` resource has reconciled and the factory has run a fence pass, verify every onboarding seam with `maku repo check`:

```bash
maku repo check acme/my-service --namespace maku
```

`maku repo check` reads `.github/maku.yaml` and the readiness files (`.github/agent-checks.yaml`, `mise.toml`, `AGENTS.md`, and an acceptance-check issue template under `.github/ISSUE_TEMPLATE/` — [Make a repository ready]({{< relref "/docs/use/repositories/make-a-repository-ready.md" >}})) on the default branch via `gh`, checks that Maku can merge there (`merge-target`), checks the `Repository`'s `Accepted` and `BindingsValid` conditions in the cluster, and queries the factory pod's `/preflight?repository=acme/my-service` endpoint for the repository's `apps`, `merge-gate`, and `private-code` checks. In `.github/agent-checks.yaml`, individual steps may declare optional `paths` regular expressions so only diff-relevant steps run, and step scripts may exit `77` to report `skip` with their last non-empty output line as the reason:

```text
PASS  fence          .github/maku.yaml names agent-factory
PASS  readiness      .github/agent-checks.yaml, mise.toml and AGENTS.md are on the default branch (with an acceptance check issue template)
PASS  merge-target   main, on GitHub Actions checks
PASS  repository     Accepted
PASS  apps           all served repositories have both App installations
PASS  merge-gate     maku/merge-gate is required on every served default branch
PASS  private-code   every served repository is public or acknowledged
```

If any line prints `FAIL` or `WARN`, `maku repo check` exits `1` and prints a `Fix:` line naming the file or command to run.

When every check passes, create the `factory/ready` label in `acme/my-service` (and, if you want to pin workflows from GitHub, `workflow:quick`, `workflow:standard`, and `workflow:careful`). Open a small issue with the three headings a run needs, for example:

```markdown
## What is wrong
README.md says the service listens on 8080. It listens on 9090 since v2.

## What it should be
README.md names port 9090.

## Acceptance check
- `grep -n 8080 README.md` finds nothing.
```

Without `## Acceptance check`, the task comes back to you with a question ([Write an issue]({{< relref "/docs/use/workflow/writing-a-good-task.md#write-an-issue" >}})). Apply `factory/ready` from a maintainer account listed in `spec.maintainers` ([Triggers]({{< relref "/docs/concepts/factory.md#triggers" >}})). Within one poll interval, the factory creates a `Task` and a `Room`, posts the room link on the issue, runs the agent in its sandbox, and opens a pull request with a shadow merge-gate decision record.
