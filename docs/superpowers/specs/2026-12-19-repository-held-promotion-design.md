# Promotion for repository-held merge policies: design

**Date:** 2026-12-19 · **Status:** approved by the owner on 2026-12-19 (maku opens the pull request, a maintainer merges it, the factory recognises the merge); both open points settled, see the end · **Builds on:** [reusable merge policies](2026-11-12-reusable-merge-policies-design.md) (B5), [trust and usability](2026-11-24-merge-policies-trust-and-usability-design.md) (MT4), [correctness signals](2026-11-26-merge-policy-correctness-signals-design.md) (CS7), [local policy check](2026-11-29-local-policy-check-design.md), [approval moment and policy legibility](2026-12-09-approval-moment-and-policy-legibility-design.md) (D10, D11) · **Scope:** `internal/factory/promote` (`Open` on a repository-held class, a new `Recognizer`), `internal/factory/mergepolicy` (`LiftDemotion` guard), `internal/factory/evidence` (`ProposeLift`, the report's proposal), `api/factory/v1alpha1` (`RepositoryStatus.promotions`), `internal/factory/statuswriter` (keeps them), `internal/factory/fmetrics`, `internal/humanapi` (promotion status), `internal/app/maku_policy_online.go`, `web/src/class-card.ts`, and the merge-policy reader pages. **Not here:** the central path (RP9), new evidence rules, removing repository authority (the 11-24 spec's open v5 question).

File and line references are as of `78ef836a`.

## Conclusion first

Under `classAuthority: repository` (`cfg.RepositoryAuthoritative`), no class can reach live today. Raising
`mode: shadow` to `mode: live` reads as a relaxation (`"mode raised"`, `mergepolicy/structural.go:131`),
so the watcher demotes the class on its next read (`watch.go:439`). `LiftDemotion` (`watch.go:395`) has
no caller outside tests. `promote.Service.Open` (`promote/promote.go:104`) only edits the central GitOps
manifest. The card also tells the maintainer to do the exact edit that demotes the class
(`web/src/class-card.ts:260`).

After this design, maku opens a pull request of one line on the repository itself, as the writer App,
and records the commit it wrote as an **intent** on `Repository.status`. A maintainer merges the pull
request. The watcher still demotes the class when it reads the file, so its fail-safe path is unchanged.
A recognizer then checks the merge on GitHub against the intent and lifts the demotion
through `LiftDemotion`. The same mechanism serves a class that is already demoted: maku's pull request
annotates the `mode: live` line, and the verified merge lifts the demotion. An agent cannot promote:
it cannot write an intent, author as the writer App, push to the pinned head, or merge.

| Moment | Today | After |
|---|---|---|
| Promote a shadow class held in `.github/agent-factory.yaml` | The card says "set mode: live … and merge"; doing so demotes the class at once | **Promote to live** opens `factory/promote-<class>-<base7>` on the repository; a maintainer merges it; the class serves live within one fence read |
| A demoted class whose relaxation was meant | Cannot be served live (`merge-policies.md` operate §demotions) | **Promote to live** opens a one-line annotation of its `mode: live` line; the verified merge lifts the demotion |
| A maintainer hand-edits `mode: live` | Demoted | Demoted, unchanged: the card and the PR body say so before it happens |
| A push to maku's promotion pull request | n/a | The head no longer matches the intent: maku comments that merging will not promote, and the merge demotes |
| Central authority | GitOps manifest pull request | Unchanged |

```mermaid
sequenceDiagram
  participant M as Maintainer
  participant B as Broker
  participant F as Factory API
  participant GH as GitHub (the repository)
  participant W as Watch (fence read)
  participant R as Recognizer (every replica; GitHub reads and writes by the leader)
  M->>B: Promote docs (web, maku policy promote)
  B->>B: maintainer? eligible? record in policy_promotions
  B->>F: POST /v1/policy/promote
  F->>F: re-check eligibility; file read = watcher's snapshot
  F->>GH: branch + one-line commit, as the writer App
  F->>F: intent on Repository.status: class, head, want digest
  F->>GH: open the pull request (never merged by maku)
  M->>GH: review and merge, unchanged
  W->>W: next read: "mode raised", class demoted (as today)
  W-->>R: OnDemotionChange kick
  R->>GH: PR merged? head = intent? author = writer App? merged_by a maintainer?
  R->>F: re-check vetoes (bad_outcome, drill)
  R->>W: LiftDemotion(class, want): served class = want, so lifted
  R->>R: intent state recognized; count recognized
  B->>F: promotion status: served live, record closed merged
```

## Decisions

| # | Decision | Why |
|---|---|---|
| RP1 | **Recognition is a recorded intent plus a forge check, and it never suppresses a demotion: it only lifts one.** The watcher's `demote` (`watch.go:419`) is not touched: a merged `shadow → live` still demotes on the next read. A `promote.Recognizer` lifts that demotion when, and only when, every fact in RP2 holds. **Replicas:** the recognizer runs on every factory replica. Only the leader reads GitHub, writes the intent's state, posts comments and counts. Every replica lifts its own demotion of the exact file the leader recognised, recorded as `liftedHash` on the intent, because each replica's watcher demotes on its own read. **Bounded in time:** the leader's write of `recognized` (or any other final state) stamps `decidedAt`, and a replica lifts only a demotion it first read no later than `decidedAt` + 15 minutes (`liftSettle`, the window in which a follower reads the merged file after the leader decides). A demotion first read after that window stays demoted: a file the default branch later returns to byte for byte (a maintainer tightens it, then someone reverts) is a new hand edit, which the old decision does not cover. A seeded demotion counts as first read at its seed time; an intent with no `decidedAt` lifts nothing. Each replica also lifts at most once per decision (in memory, keyed on repository, class and `decidedAt`, pruned to the recognised intents on status), so a restore inside the window stays demoted on every replica that has already lifted. | Nothing new sits in the fail-safe path, and every failure leaves the class in shadow, as today. Either order (the watcher reads first, or the recognizer runs first and waits for the read) converges on one result |
| RP2 | **The facts the recognizer requires**, all read from GitHub with the factory App and compared with the intent: (1) an intent for `(repository, class)` exists in `Repository.status.promotions`, written by `Open`; (2) the pull request is `MERGED`, `!CrossRepository`, its base is the default branch; (3) `HeadSHA` equals `intent.head`, the commit the factory wrote; (4) `Author` equals `intent.openedBy`, the writer App's login (the merger, or the factory App when no merger is connected, `factory_repos.go:233`); (5) `MergedBy` is one of the repository's `maintainers`, which config already holds to human logins (`config.go:2608`); (6) the class as the watcher now serves it from the file hashes to `intent.want`. Nothing is read from the PR's title, body, branch name, labels or trailers | Each fact is one GitHub sets or the factory holds. Branch names and file markers are free text that anyone who can edit them can forge (rejected alternatives) |
| RP3 | **Agents are excluded at every step, not only one.** The intent is written only by `Open`, behind the broker's maintainer check and `noMCPApproval` (`humanapi/policy.go:111`); no MCP tool reaches it. The agents App is never the writer (`agentsLogin` ≠ `factoryLogin` and `merge.mergerLogin` ≠ `agentsLogin`, case-insensitive, are enforced at load, and the merger is the arming actor, `config.go:803`). A push by anyone to the promotion branch moves the head (RP2.3). The gate never merges a change to `.github/agent-factory.yaml` (a gate path, `by_hand`). A maintainer merging an agent's PR that makes the same one-line change promotes nothing: it has no intent, and its author is the agents App | Each defence alone has a known gap (an agent with contents: write can push to an unprotected branch; a maintainer can merge anything). Together they leave no path |
| RP4 | **The intent is keyed by the commit and the served class, not by the file's hash.** `want` is the SHA-256 of the resolved class JSON (the form `resolvedChange` compares, `structural.go:101`) as proposed. A file hash would refuse a legitimate promotion whenever another policy's edit lands on the base between open and merge. It would also say nothing about who merged | The class is what is promoted, and the commit is what was reviewed |
| RP5 | **The gate at open: every criterion, as today.** The broker (`humanapi/policy.go:428`) and the factory (`promote.go:118`) both require agreed decisions ≥ the threshold (the minimum, or an approved exception's), no bad outcome, and a passed drill. For a repository-held class, `Open` also requires: the class is served `shadow` from the file (a **raise**) or demoted (a **lift**); the file it reads through the writer connection hashes to the watcher's current snapshot (otherwise `policy_moving`: the fence has not read the latest file; try again after the next read); and no open intent exists for the class | The factory decides the change on the same file the gate serves |
| RP6 | **The gate at merge: the vetoes again, not the count.** The recognizer re-runs `evidence.Evaluate` and refuses on `bad_outcome` or `no_drill`. It does not re-check `below_minimum` against the threshold recorded in the intent | A wrong call that lands between open and merge must still stop the promotion. The agreed count only falls when the 180-day lookback slides, and a reviewed merge should not fail on that drift. An unreadable evidence read retries on the next pass and never lifts |
| RP7 | **Exactly one class per pull request.** A raise changes one token (`Propose`, `evidence/promote.go:28`). A lift (`ProposeLift`, new) changes only the trailing comment on the class's `mode: live` line, to `# maku: live over relaxation <demotedHash[:12]>`. `ProposeLift` then checks that every class reads `unchanged` against the current file (`StructuralResolved`). Any other change merged in the same window is judged class by class, on its own, as today. Two classes need two pull requests | Scope stays legible in review, and a lift never smuggles a change in with it |
| RP8 | **When the merged content differs from the proposal, the class stays in shadow and the reason is said once.** If the head moved while the PR was open, the recognizer marks the intent `changed` and posts one comment on the PR: "This pull request changed after maku opened it at `<sha7>`. Merging it will not promote `<class>`: the policy will run in shadow. Close it and promote again." If the class changed on the base (digest ≠ `want`), the state is `class_changed`. If the PR merged as proposed but the served class has since been relaxed again, the guard in RP10 keeps it demoted. If the PR closed unmerged, the intent is dropped. The broker's record closes `abandoned` when the PR closed unmerged or merged in any state other than recognised (`changed`, `class_changed`, `vetoed`). A merged record whose intent is gone from `Repository.status.promotions`, or names another pull request because a newer request replaced it, also closes `abandoned`, unless the class is served live; the broker decides this from the Repository's status in the factory's report, never from the pull request | The factory never rebases or edits a maintainer-visible pull request it has handed over. A fresh request is one click |
| RP9 | **The central path is unchanged.** `Open` branches on `cfg.RepositoryAuthoritative(rc)` first. The central branch keeps today's code, and today's `promote_test.go` cases pass untouched. The recognizer reads only `Repository` objects whose `status.authority` is `repository` and that have intents. A central repository never gets an intent, and the GitOps flow never touches the served repository | The owner asked for it, and MT4's flow is proven live |
| RP10 | **`LiftDemotion` gains a guard and its first caller.** The signature becomes `LiftDemotion(ctx, repository, class, want string) bool`. It lifts only when the class is demoted and the current snapshot's resolved class hashes to `want`. That covers a demotion seeded from status after a restart (`relaxed == nil`), where it compares against `state`. It returns false when nothing was lifted, and it is a no-op when nothing is demoted. The tightening lift (`watch.go:446-452`) and the "no longer live" lift (`:172`) are unchanged. Every path ends in the same `delete`, and whichever comes first wins | Today's unconditional lift would also clear a later, unrelated relaxation of the same class |
| RP11 | **The intent lives on `Repository.status.promotions`**, `+listType=map`, `+listMapKey=class`, `MaxItems=32`, one entry per class, replaced by the next request. `Open` writes it with the status writer's `update` (re-get, retry on conflict, `statuswriter/writer.go:192`) before it creates the pull request, then adds the PR number. `desired` copies `promotions` from the stored object, so the writer never clobbers them. The recognizer alone moves an entry's state | It lives on the factory's own object, behind its ServiceAccount, which no run pod can reach, and it survives a restart, as D10's demotion does. A broker record would make the factory trust the broker for a merge decision |
| RP12 | **Failure order fails toward shadow.** Commit, then intent, then the PR. Two outcomes are possible at worst. An intent with no PR is dropped after one hour. A PR with no intent is a hand edit: its merge demotes, and the card says so. With no write connection, `Open` refuses `no_write_connection` and prints **no** `gh pr create` command for a repository-held class, since a PR a person opens would never be recognised | No partial state can promote |
| RP13 | **Branch per request:** `factory/promote-<class>-<base sha7>` on the repository. A leftover branch of that name is refused, as `skillremove` refuses one. `Open` returns an existing open PR only while its head equals the intent's head | A branch name is never trusted, only kept distinct |

### Assumed, not put to the owner

| # | Assumption | Why |
|---|---|---|
| A1 | A lift counts the class's evidence as `ShadowUnder` does today: decisions recorded under a policy at least as tight as the relaxed one count | It matches the central path, where a relaxed live binding goes live as soon as its GitOps merge lands, with no fresh evidence. Confirmed by the owner (decision 1) |
| A2 | No promotion TTL. RP6's merge-time veto check covers a PR left open for a long time | It is one fewer timer, and evidence only grows stale through vetoes |
| A3 | The recognizer runs on every replica every fence period (5 min) and is kicked by `OnDemotionChange`; the leader alone reads GitHub, and only for PRs with an `open` or `merged`-but-unrecognised intent | GitHub reads stay bounded by the open promotions, a handful per repository |
| A4 | `maku/config` (`reconciler/configcheck.go`) is unchanged on the promotion PR. It lints the file and does not judge structure | Nothing in it would mislead the maintainer |

## Shapes

```go
// api/factory/v1alpha1: RepositoryStatus gains
// +listType=map
// +listMapKey=class
// +kubebuilder:validation:MaxItems=32
Promotions []PromotionIntent `json:"promotions,omitempty"`

// PromotionIntent is a promotion pull request the factory opened on the repository's own policy
// file: the one change it recognises as this class's step to live (RP1, RP2).
type PromotionIntent struct {
	Class       string      `json:"class"`              // MaxLength=63
	Kind        string      `json:"kind"`               // Enum=raise;lift
	PullRequest int         `json:"pullRequest,omitempty"`
	Branch      string      `json:"branch"`
	Head        string      `json:"head"`               // 40 hex: the factory's commit
	Want        string      `json:"want"`               // 64 hex: sha256 of the resolved class as proposed
	OpenedBy    string      `json:"openedBy"`           // the writer App's login
	RequestedBy string      `json:"requestedBy"`        // the maintainer, from the broker
	Threshold   int         `json:"threshold"`
	OpenedAt    metav1.Time `json:"openedAt"`
	// State: open, changed, class_changed, vetoed, recognized. Reason is a blocker code when vetoed, or `merged_by_other` when someone who is not a maintainer merged it.
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	// DemotedHash is a lift's: the relaxed file's hash it was opened against, recorded as LiftedHash
	// when the leader holds no demotion of its own.
	DemotedHash string `json:"demotedHash,omitempty"`
	// LiftedHash is the file hash every replica lifts once the leader recognised it.
	LiftedHash string `json:"liftedHash,omitempty"`
	// DecidedAt is when the leader moved the intent out of open: a replica lifts only a demotion it
	// first read within liftSettle (15 min) of it (RP1).
	DecidedAt *metav1.Time `json:"decidedAt,omitempty"`
}
```

| Piece | Change |
|---|---|
| `promote.Service.Open` | `if cfg.RepositoryAuthoritative(rc) { return s.openInRepository(...) }` before today's body. `Service` gains `Watch` (the snapshot and the `want` digest), `Intents` (status write) and `Logins` (the writer's login) |
| `promote.Service.Status` | For a repository-held class, it reads the PR on the repository and returns `ServedMode` plus the intent's `State`. The broker closes the record `merged` when the class is served live, as today |
| `promote.Recognizer` | Runs on every replica (the leader reads GitHub and writes state; all replicas lift by `liftedHash`), RP1/RP2/RP6/RP8, calling `Watch.LiftDemotion` |
| `evidence` | `ProposeLift(file, class, demotedHash)`. The report's switch (`evidence/service.go:647-670`) proposes a lift for a demoted class instead of `Unproposed: relaxed`, and drops `EditURL` for repository-held classes: editing the file by hand demotes. The `Proposal` comment "Maku never opens the pull request (MP1)" (`:58`) is corrected |
| `bodyFor` | For a repository-held class, it adds: "Merge this pull request unchanged. Maku recognises the commit `<sha7>`; a push to it, or editing `mode` by hand, runs the policy in shadow." The lift body names the relaxation it serves live (the `why` from status) |

## UX

| Surface | Repository-held shadow class | Demoted class | Open promotion |
|---|---|---|---|
| Web card (`class-card.ts:258`) | Replaces "To promote, set mode: live…" with "Promotion opens a one-line pull request on this repository; merge it to take the policy live. Editing mode by hand runs it in shadow." The **Promote to live** button keeps its gating | "Demoted: a merged edit relaxed this live policy (`<why>`). Promote to serve it live as written, or tighten it in the file." **Promote to live** when eligible. The `relaxed` unproposed words go | "Pull request #N open: merge it unchanged." `changed`: "#N changed after maku opened it: merging it will not promote. Close it and promote again." `vetoed`: the blocker line. `recognized`: "Live since #N" |
| `maku policy explain o/n <p>` | Same sentence as the card, plus `Promote: maku policy promote <p> --repository o/n` | `demotedWords` (`maku_policy_online.go:302`) gains the promote line; blockers print again for a demoted class | One line per state, as on the card, with the URL |
| `maku policy promote` | Prints the PR URL. `--output json` adds `kind` and `head` | Same, `kind: lift` | Refusals in words: `policy_moving`, `no_write_connection`, `promotion_open`, `promotion_superseded` (another request or the recognizer moved the intent on, or the branch's pull request is not open on its head, while this request opened it), `promotion_branch_exists`, `no_repository_object`, `requester_too_long` (the principal exceeds the intent's 64 characters), `evidence_pending` (the class's evidence or proposal is not read yet: the factory's `ErrEvidencePending`, `409`, forwarded by the broker) |
| Reader pages | `reference/merge-policies.md` §Promotion: a repository-authority row and the recognition rules. `operate/merge-policies.md` §demotions: the "promotion pull request → still demoted" row becomes "lifted when maku opened it and it merged unchanged", and the closing paragraph (`:79-82`) is replaced. Troubleshooting (`reference :1131-1133`) is reversed. The state diagram's `demoted --> live` edge gains "or maku's promotion merged" | | |

## Observability

| Series (served as `maku_factory_*`) | Labels | Where |
|---|---|---|
| `agent_factory_policy_promotions_total` | `repository`, `class`, `outcome`: `opened`, `recognized`, `changed`, `class_changed`, `vetoed`, `merged_by_other`, `closed`, `unreadable` | `promote.Service.Open` (`opened`), `Recognizer` (the rest) |

Labels are config-bounded, as `agent_factory_policy_demoted{repository,class}` already is. The
existing series read the rest. `maku_factory_policy_demoted` flips to 1 and back within one recognizer
pass, well under `MakuFactoryPolicyDemoted`'s `for: 15m`. A merged promotion that never lifts therefore
fires that alert, and its runbook gains the row "a merged promotion not recognised: read
`status.promotions[].state`". `maku_factory_policy_changes_total{change="relaxation"}` still counts the
read of a promotion merge, and the operate page's expectation ("only with a pull request you meant") already
covers it. The broker's `maku_rooms_policy_changes_total{change=~"promotion_.*"}` is unchanged. Logs
carry `repository merge policy promotion recognized` (repository, class, PR, head, merged by) or `…
not recognized` with the outcome; never PR text. A verified merge still undecided more than an hour after GitHub merged it logs `repository merge policy promotion merged but undecided` at warn on each pass, with a reason code. The factory API logs a promotion refusal at warn with its code only, and `promotion_unavailable` at error, also code only, beside a bounded `cause` (`github_5xx`, `github_4xx`, `timeout`, `kube_conflict`, `kube_other`, `other`) read from the error's type. There is no span: the recognizer is not a task. There is
no new alert.

## Tests

Table-driven, with the fake forge and controller-runtime's fake client. Case names state the behaviour.

| Package | Test | Cases |
|---|---|---|
| `promote` | `TestOpenOnRepositoryHeldClass` | opens a one-line PR on the repository's default branch as the merger App; records the intent before the PR, with head and want; refuses an ineligible class with its blockers; refuses `policy_moving` when the read file is not the watcher's snapshot; refuses `no_write_connection` and prints no command; refuses a leftover branch; returns the open PR only while its head matches; a lift changes only the mode line's comment |
| `promote` | `TestOpenCentralPathUnchanged` | a central repository writes no intent and edits only the GitOps manifest (today's cases kept as they are) |
| `promote` | `TestRecognize` | merged unchanged by a maintainer lifts the demotion; recognises before the watcher's read, then lifts on it; head moved keeps it demoted and comments once; author not the recorded App keeps it; merged by a non-maintainer keeps it; an agent-authored PR with the same diff keeps it; a hand edit `shadow → live` keeps it; a class changed on the base keeps it; another class relaxed in the same merge is demoted while this one lifts; a bad outcome after open keeps it, `vetoed`; unreadable evidence retries and never lifts; closed unmerged drops the intent; a restart with a seeded demotion and a persisted intent lifts after the first read; a relaxation after the promotion merge stays demoted; a lift of a demoted class lifts it; a recognised file restored byte for byte after `liftSettle` stays demoted, on the leader and on a follower, while a follower that reads the merged file within the window lifts |
| `mergepolicy` | `TestLiftDemotionGuard` | lifts when the served class equals want; keeps it when want differs; a seeded demotion compares against the current snapshot; no demotion is a no-op; the tightening lift still lifts as before |
| `evidence` | `TestProposeLift`, report cases | only the comment changes; refuses when any class reads other than unchanged; a demoted class gets a lift proposal; a repository-held proposal has no `EditURL` |
| `statuswriter` | `TestKeepsPromotions` | a desired status keeps the stored `promotions` |
| `humanapi` | promotion cases | the route still refuses an MCP bearer; a repository-held response carries the PR URL, no command |
| `internal/app` | explain/promote | the card's sentences in the terminal; promote prints the URL; `demotedWords` carries the promote line |
| `web/` (vitest) | class card | no "set mode: live"; each intent state's line; Promote on a demoted, eligible class |

**Live check on gcp-0.** Use a test repository with `classAuthority: repository`, a shadow class that is eligible (or under an approved exception), and the merger App connected.
1. Promote from the web. The PR is one line, authored by the merger App.
2. Merge as a maintainer. Within one fence period, `kubectl get repository <r> -o jsonpath='{.status.classes}'` shows the class `servedMode: live` with no `demotedHash`, `status.promotions[0].state` reads `recognized`, and `maku_factory_policy_promotions_total{outcome="recognized"}` is 1.
3. Negative: push a commit to a second promotion PR and merge it. The class stays `relaxed`, and the PR gets the `changed` comment.
4. The hand edit you already observed stays demoted.
5. Lift: relax the live class by hand (it is demoted), promote it, merge. It serves live again.

## Rejected alternatives

| Alternative | Why not |
|---|---|
| A marker in the file (`promotedBy: maku`, or a magic comment) as the recognizer | Anyone who can edit the file can write it, an agent's PR included. It is not forge-verifiable. RP7's lift comment is a human-readable trace and is never read as proof |
| Branch name plus merge commit plus author App, with no recorded intent | Branch names are free. The writer App opens other PRs (reverts, codify, skill removal), and proving that none of them can ever carry this diff would make security rest on an invariant across modules. The intent states that the gate held |
| An intent keyed by the merged file's hash | It refuses on any base drift and does not identify the PR (RP4) |
| Treat `mode raised` as neutral, or exempt `shadow → live` from relaxation | It reopens what D10 closed: any hand edit, or any agent PR a maintainer merges, goes live without evidence |
| Let the watcher suppress the demotion when an intent matches | It puts a forge read and a new trust input on the fail-safe path. Lifting after a verified fact gives the same result with no new way to fail open |
| Record the intent in the broker's `policy_promotions` | The factory would trust a broker row for a gate decision. `Repository.status` keeps trust inside the factory (RP11) |
| Require the class to move to central authority to promote | It defeats repository authority. The 11-24 spec left its removal to a v5 major |
| Auto-merge the promotion PR, or promote at the threshold | It is MT4's anti-goal: the maintainer's merge is the audit event |
| Have maku rebase a promotion PR whose base changed the class | The factory would be editing a pull request it handed over. A fresh request costs one click |

## Rollout (each a mergeable PR)

1. `PromotionIntent` and the status writer keeping it; the `LiftDemotion` guard and its tests. S.
2. `Open` on a repository-held class (raise), `bodyFor`, `Status`, metric `opened`. M.
3. `Recognizer`, the outcomes and their metric, PR comments. M.
4. `ProposeLift` and the report's lift proposal. S.
5. The card, `explain`, `promote` and the reader pages, the optional `factory/promote-*` ruleset among them; the live check on gcp-0. S.

## Decisions on the open points

Settled by the owner on 2026-12-19:

1. **A lift counts evidence as A1 states.** Agreed decisions recorded under a policy at least as tight as the relaxed one count, the same rule as the central path. No evidence-design change.
2. **The ruleset is recommended, not required.** The merge-policy operate page describes an optional ruleset that lets only the writer App push `factory/promote-*`. Recognition never relies on it (RP2.3), and `Open` does not check for it.
