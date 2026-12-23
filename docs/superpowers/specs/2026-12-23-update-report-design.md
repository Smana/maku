# A report on your own updates: testing demand with five maintainers

Status: approved by the owner, 2026-12-23 (grilling, 14 questions). Not built.
Scope: one throwaway script. No change to Maku, its chart or its documentation.
Plan: [2026-12-23-update-report-plan.md](../plans/2026-12-23-update-report-plan.md).
Needs: the comparison script and the judge of the [rendered-update proof](2026-12-23-rendered-update-proof-design.md).

## Conclusion first

On 22 December the owner decided to show a shadow report to five people who maintain repositories with Renovate, and to package the merge gate alone only if **three of the five ask to run it**.

This is that report. It tells a maintainer something about their own repository that Renovate does not:

> Of your last 50 updates, 31 changed only versions once rendered, 6 changed permissions, and Renovate merged 4 of those alone.

The script exists to get five answers. It is not a product, and it is deleted or rewritten after them.

## What it does

```mermaid
flowchart LR
  A["A public repository"] --> B["Its last 50 merged<br/>Renovate updates"]
  B --> C["For each: the Flux and Helm<br/>objects the update touched"]
  C --> D["Render them<br/>before and after"]
  D --> E["Judge with the<br/>proof's own code"]
  E --> F["One Markdown page"]
```

| Rule | Detail |
|---|---|
| Input | `owner/name`, a public repository, and a number of updates (50 by default, 50 at most). Only updates that touch a Kubernetes manifest count; the page says how many others it skipped |
| Reads | A clone of the repository, and the merged pull requests' public data through `gh` |
| Renders | Only the `HelmRelease`s an update touched, with the values written in them, through `helm template`. Not the whole repository, so an unusual layout matters little |
| Other manifests | Compared directly, without a render |
| Judges | With the proof's Go code. The report and the gate cannot disagree |
| Output | One Markdown file on the owner's machine |
| Never | Writes to GitHub, opens an issue, contacts anyone, or needs a Maku installation |

## What the page says

| Line | Meaning |
|---|---|
| Changed only versions | The gate would have allowed it |
| Changed permissions | A `Role`, `ClusterRole` or one of their bindings changed, beyond version labels |
| Changed something else | Named by kind, with the pull request's link |
| Cannot be seen | Only a Git source's version moved |
| **Could not be rendered** | Counted and listed with the reason. Never folded into another line |
| Merged by Renovate alone | How many of each line above |

The page opens with the sentence at the top of this spec, filled with the repository's numbers. A figure of zero is printed as zero: if no update changed a permission, the report says so.

**Honesty rule.** If more than a third of the updates could not be rendered, the page starts with that, and the opening sentence is left out. A confident sentence over partial data would lose the one reader it is meant for.

## Who does what

| Step | Who |
|---|---|
| Choose the five maintainers | The owner |
| Run the script on each repository | The owner, or an agent on request |
| Read each page before it is sent | The owner |
| Contact them | The owner, in person. No tool sends anything |
| Record the answers | The owner: asked to run it, interested, not interested, no answer |

The first run is on cloud-native-ref, where the right answer is known (7 of the 21 updates of the proof's spec are versions only). A page for someone else is made only after that one is right.

## Failure cases

| Case | Behaviour |
|---|---|
| A private repository | Refused |
| Fewer than 10 merged Renovate updates | The page says that there are too few to say anything |
| A value comes from a `ConfigMap` or `Secret` in a cluster | The render uses what the repository holds, and the page counts these updates as "rendered without cluster values" |
| `${VARIABLE}` left by Flux substitution | The update counts as "cannot be judged" (amended 2026-12-23: a value the script does not know can hide a change) |
| A chart that no longer exists | Could not be rendered |
| A chart from a registry that needs a login | Could not be rendered. The script never logs in |

## Acceptance

1. On cloud-native-ref, the 21 known updates fall in the same groups as in the proof's spec, or the page lists them as not rendered.
2. One run of 50 updates needs no attention while it runs, and a second run on the same repository reuses the charts already downloaded.
3. No line of the page contains a value from a `Secret`.
4. `git grep` finds no reference to the script from Maku's own code, chart or website.

**Amendment, 2026-12-23: a fifth group, "cannot be judged".** An update whose inputs the script does not fully know never counts as "versions only". On cloud-native-ref, 14 of the 21 known updates are in the expected group, 4 have left the last 50, and 3 (#2809, #2816, #2823) moved to this new group.

## Out of scope

- A hosted version, a GitHub Action, an installable command.
- Packaging the merge gate alone. That is the decision this report informs.
- Repositories without Flux or Helm.

## Decision

Owner decision of 2026-12-23 (Q12): show a **rendered report on their own updates**. Rejected: replaying Maku's version check on their history (it says what Renovate already said); publishing the owner's own findings first as an article (it measures interest, not whether they would run it); leaving the question open until March.
