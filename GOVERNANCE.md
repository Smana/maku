# Governance

Maku has one maintainer today, listed in [MAINTAINERS.md](MAINTAINERS.md). They decide, in public, and are
looking for a second. This page says how that works now and what changes when others join.

## How a decision is made

1. **An issue** says what is wrong or missing, before the code.
2. **A change with lasting consequences gets a decision record** in
   [the decisions](https://maku.build/docs/decisions/): the question, the options, the choice and why.
3. **Anyone may object** in the issue or the pull request. The maintainers answer the objection in writing before
   merging. With two maintainers or more, a disagreement they cannot settle is decided by a majority; a
   tie keeps things as they are.

## Becoming a maintainer

- Five merged pull requests, of any kind: code, documentation, tests, triage scripts.
- One review of somebody else's change, followed through to its merge.
- The agreement of the current maintainers, asked for in an issue.

The project wants maintainers from different employers, so that no company can decide alone. A maintainer who
has been away for six months moves to a list of former maintainers, and comes back by asking.

## What a maintainer may do

Review and merge, release (a tag; [CONTRIBUTING.md](CONTRIBUTING.md) has the steps), triage, and change this page
through a pull request that stays open for a week.

Changes to the merge gate, token handling, budgets and the release workflow are written or approved by a person. An
agent's pull request never merges by itself there.

## If the maintainer stops

The code is Apache-2.0: anyone may fork it and carry on. If the maintainer steps back or goes silent for an
extended period, the README will say so if the maintainer can still write it, and any regular contributor may
ask for the repository in an issue. A second maintainer is what makes this section unnecessary.
