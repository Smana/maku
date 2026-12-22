---
title: "Team evaluation"
weight: 30
description: "Offer the scoper approved workflows on the quickstart demo, compare apply and observe modes, and run a cohort trial that changes only the model or the harness."
diataxis: how-to
aliases:
  - /docs/team-evaluation/
---

The factory can offer the [scoper]({{< relref "/docs/concepts/glossary.md#glossary" >}}) approved workflows and record which one each task used. This
walkthrough adds a default workflow and a frontier one to the [quickstart demo]({{< relref "/docs/get-started/quickstart.md" >}}). It changes no model or App secret.

![Team Evaluation. Scoper recommends, review-frontier; evaluation.mode; Task runs review-frontier, source: scoper · cohort: treatment; Task runs review-floor, recommended: review-frontier; maku_factory_profile_recommendations_total, maku_factory_task_outcomes_total; evaluation.mode to Task runs review-frontier, source: scoper · cohort: treatment: apply; and 1 more](/images/diagrams/docs-get-started-team-evaluation-team-evaluation.svg)

Create `.demo/evaluation.yaml`, replacing the repository, maintainer and App login placeholders and
keeping the repository's existing values if you changed them. Helm replaces the repository list whole,
so the overlay must restate the complete entry:

```yaml
maku-factory:
  config:
    workflows:
      review-floor:
        description: Default implement-and-review loop.
        escalation: {outOfBudget: review-frontier, notConverged: review-frontier}
      review-frontier:
        tier: frontier
        description: For broad or multi-file documentation tasks that need a larger budget.
    evaluation:
      mode: apply
      controlPercent: 0
    repositories:
      - name: owner/repo
        maintainers: [owner]
        triggerLabel: factory/ready
        workflow: {default: review-floor}
        classes:
          docs-links: {shadow: true, allowedFiles: ['^.+\.(md|mdx|adoc|rst)$']}
          revert: {shadow: true, allowedFiles: ['^.+$']}
        merge:
          requiredChecks: [ci]
          verifyChecks: [ci]
          leakScanCheck: ci
          gateStatus: true
          policyBot: false
          approveToMerge: true
          mergerLogin: your-app[bot]
          maxPerDay: 5
          fixRuns: 2
          checkReruns: 1
          verifyFor: 30m
          revertWindow: 168h
          breaker: {window: 10, maxReverts: 1}
```

Upgrade the CRD chart, which carries the Task CRD, then apply both files on top of `values-demo.yaml`.

```bash
helm --kubeconfig .demo/kubeconfig upgrade af-crds charts/agent-factory-crds -n maku
helm --kubeconfig .demo/kubeconfig upgrade af charts/agent-factory -n maku \
  -f charts/agent-factory/values-demo.yaml -f .demo/values.yaml -f .demo/evaluation.yaml --timeout 5m
kubectl --kubeconfig .demo/kubeconfig rollout status -n maku deploy/agent-factory --timeout=240s
```

Create a bounded issue that touches two documentation files, label it `documentation` and
`factory/ready`, then inspect its workflow and the run's annotations:

```bash
kubectl --kubeconfig .demo/kubeconfig -n maku get tasks \
  -o custom-columns=NAME:.metadata.name,ISSUE:.spec.issue,PHASE:.status.phase,PROFILE:.status.profile.name,COHORT:.status.profile.cohort,RESOLVED:.status.profile.resolved
kubectl --kubeconfig .demo/kubeconfig -n maku get task <task-id> -o jsonpath='{.status.profile}{"\n"}'
kubectl --kubeconfig .demo/kubeconfig -n agents get agentrun <run-name> \
  -o jsonpath='{.metadata.annotations}{"\n"}'
```

Under `mode: apply`, a scoper recommendation of `review-frontier` resolves the task to that workflow
with `source: scoper` and `cohort: treatment`. Set `evaluation.mode: observe` in
`.demo/evaluation.yaml`, upgrade with the same two files, and submit another task. The same
recommendation now records `recommended: review-frontier` and `reason: observe` while `name` remains
`review-floor` and `source` remains `repository`.

Read the recommendation and outcome counters with a temporary port-forward in one shell:

```bash
kubectl --kubeconfig .demo/kubeconfig -n maku port-forward deploy/agent-factory 19090:9090 \
  >/tmp/maku-metrics.log 2>&1 &
pf=$!
trap 'kill "$pf" 2>/dev/null || true' EXIT
curl -fsS http://127.0.0.1:19090/metrics | \
  grep -E '^maku_factory_(profile_recommendations_total|task_outcomes_total)'
```

A scoper may legitimately keep the floor. That yields `reason: none` with no recommendation and is a
valid negative result, not proof that apply or observe mode is broken. Recommendations are model
outputs, so repeat a bounded task whose workflow fit is clear rather than changing the expected status.

## Trial one variable: the model or the harness {#cohort-trials}

To measure a single change, keep the workflow and put a share of tasks in a treatment cohort that
differs in one thing only:

```yaml
maku-factory:
  config:
    evaluation:
      mode: apply
      controlPercent: 50              # half the tasks stay on the control
      treatmentModel: tier-frontier   # a gateway alias; or treatmentHarness: opencode, or codex
      treatmentRoles: [implementer]   # the default; up to four roles
```

`treatmentModel` moves only the listed roles to another gateway alias (a provider alias applies to
public tasks only); `treatmentHarness` runs the treatment on another harness, OpenCode or
[Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}). The
factory refuses `treatmentModel` beside `treatmentHarness` or a treatment workflow, so a model
trial answers one question. Compare the two cohorts with `maku_factory_task_outcomes_total` and `maku stages
--by model`.
