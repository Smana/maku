# Finish the rename: design

**Status:** design; carries decision A14 of the [adoption programme](2026-12-22-adoption-programme-design.md).
**Scope:** the names of three charts, the repository file and its directory. **Order:** after the
[headline change](2026-12-22-positioning-and-compare-design.md), before outsiders are invited.

Facts are as of `0249a9b3`, 2026-12-22.

## Conclusion first

A newcomer installs `agent-factory` to get Maku, then commits `.github/agent-factory.yaml`. Both become `maku`. The chart
rename has one trap: **`charts/maku` already exists, is published, and is something else** (the broker and the run
controller). The reference platform pins it. Reusing the name silently would hand that install a different product.

| Today | After | Old name |
|---|---|---|
| chart `agent-factory` (the whole product) | `maku` | Published as an alias until v0.80 |
| chart `agent-factory-crds` | `maku-crds` | Same |
| chart `maku` (broker and run controller) | `maku-core` | Its content moves; the name is taken over, with a guard |
| `.github/agent-factory.yaml` | `.github/maku.yaml` | Read until v0.80 |
| `.github/agent-factory/` (steering, upkeep) | `.github/maku/` | Read until v0.80 |
| `.github/agent-checks.yaml` | unchanged | It does not carry the old product name |
| Labels `factory/ready`, comments `/factory retry` | unchanged | They read well beside "software factory" |

## N1. Chart names

- **Values keys do not move.** The umbrella depends on `maku-core` with `alias: maku`, so `maku:` stays the key in every values file.
  `maku-factory`, `maku-gateway` and `slack` are untouched.
- **Objects in the cluster do not move.** ServiceAccount, Deployment, lease, audience, metric and label names stay, `agent-factory`
  included: they are identities, and changing them breaks trust relations and running installs for no reader's benefit.
- **The guard.** The new `maku` chart is refused, by its values schema and again by its templates, when it is given the old `maku` chart's top-level keys (`broker`, `runController`),
  with: "charts/maku is now the whole product. For the broker and run controller alone, use charts/maku-core."
- **Aliases render the same objects.** The release job packages the charts once under the new names and once under the old ones, changing only
  `name` and a deprecation line in the chart's notes. `helm upgrade` keeps working under either name: Helm tracks the release name, not
  the chart name.

## N2. The version that switches

The `maku` name changes meaning in one release, v0.70.0 or the next minor after this lands. The release notes lead with it. Before
that release, the reference platform moves its `maku` pin to `maku-core`, published one release earlier under both names:

```mermaid
flowchart LR
  r1["Release N<br/>publishes maku-core<br/>beside today's maku"] --> move["Reference platform<br/>pins maku-core"]
  move --> r2["Release N+1<br/>maku becomes the whole product<br/>agent-factory stays as an alias"]
  r2 --> r3["v0.80<br/>old names stop"]
```

## N3. The repository file

**Where it is read.** The ownership check, the merge policies, promotion, capabilities, the web editor and `maku repo add` all use the path,
some through a constant and some spelled out. All go through one function that says which path a repository uses.

| On the default branch | Result |
|---|---|
| Only the new path | Used |
| Only the old path | Used; `maku repo check` and the Policies page suggest the move |
| Both | **Refused**, as if neither existed, with a reason that names both files |
| Neither | Not served, as today |

Refusing both is the safe choice: with a precedence rule, adding a second file would change who owns a repository or which policy is live
without touching the file a reviewer knows.

**What must hold during the move:**

1. **Both paths are protected everywhere the old one is:** run rules, guarded paths, approval reuse. The merge gate has no rule of its own for
   this file today, only the policies' `protectedFiles`; it gains one, for both names, that no policy or approval overrides. A pull request
   that changes the file is held for a person. This lands before the new path is read.
2. **A pure move changes nothing.** `git mv` with identical content must not demote a live policy, lose its promotion or drop an approved
   capability. Code that reads the file's history follows it across the move.
3. **A move with an edit is an edit,** judged by today's rules.

`maku repo add` writes the new path. `maku repo migrate owner/name` opens the pull request that moves the file and the directory, in one commit,
content unchanged. A person merges it.

## N4. The words

Reader pages, chart READMEs, command output and the web UI use the new names. The old ones stay in decision records, release notes and one table on the
upgrade page. `hack/names.sh` then refuses the old chart names, file and directory outside that history, except for identities.

## N5. The name itself

The owner checks "Maku" with a trademark search before 7 April (Devoxx): EUIPO, INPI and USPTO, classes 9 and 42, plus the existing product at maku.net
that [`naming.md`](../naming.md) records. A native Japanese speaker also reads the name and the tagline. If the result is a real obstacle, stop and
decide before N2's second release: that is the last cheap moment to choose another name.

## Acceptance

1. An install from v0.65.0 upgrades to the new `maku` chart with its values file unchanged; the rendered objects are the same.
2. The old `maku` chart's values fail on the new chart with the message above.
3. A repository with a live policy moves its file by `git mv`: the policy is still live after the factory's next read, and its evidence is intact.
4. With both files present, the repository is refused and the reason names both.
5. An agent's pull request that adds `.github/maku.yaml` is held for a person, before and after the switch.
6. `task check` passes with the old names refused.

## Out of scope

The Go module and repository names (already `maku`), CRD group, metric names, labels, `/factory` comments, ServiceAccount and Deployment names.
