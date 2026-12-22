# Public trust: design

**Status:** design; carries decisions A1 and A15 of the
[adoption programme](2026-12-22-adoption-programme-design.md). **Scope:** the OpenSSF Scorecard result,
release signing for the CLI, the community files, Discussions and topics, and a monthly stable release.
**Not here:** analytics and page copy ([positioning](2026-12-22-positioning-and-compare-design.md)).

Facts are as of `0249a9b3`, 2026-12-22.

## Conclusion first

The public score is 6.1 on a project that sells control. Two of the zeros are real defects with cheap
fixes, one expires by itself on 28 December, and two cannot be fixed honestly by one maintainer. Fixing
what is fixable gives about 8.2.

| Check | Today | Cause | After |
|---|---|---|---|
| Vulnerabilities | 0 | A stale Python lock (below) | 7: `orjson` has no fixed release |
| Signed-Releases | 0 | The CLI binaries carry a checksum file, no signature. Images and charts are signed | 10, once five releases carry provenance |
| Maintained | 0 | Repository under 90 days old, until 28 December | 10 |
| CII-Best-Practices | 0 | No badge requested | 5 (passing) |
| Code-Review | 0 | One maintainer: no human reviews the changes | unchanged until a second maintainer |
| Branch-Protection | 3 | Same cause: required approvals would block the only maintainer | unchanged |

The estimate uses Scorecard's published weights (critical 10, high 7.5, medium 5, low 2.5); the same
arithmetic reproduces today's 6.1.

## T1. The lock and its constraints may never disagree

**Finding.** `images/maku-harness/requirements.txt` holds almost all of the known vulnerabilities. It was last
compiled on 13 November. Dependabot has since raised `dnspython`, `filelock`, `joserfc` and `soupsieve`
in `upstream-constraints.txt`, whose header says to recompile the lock after any edit "(Dependabot bumps this
file alone, and the image installs only the lock)". Nobody did, and nothing failed. So the merged security
updates never reached the image.

**Decision.** Recompile now, and add an offline check to `task check` that fails when a package pinned in
both files differs. The check reads the two files only: no resolver, no network. A real recompile stays a
manual command, `task lock`, named in the failure message.

**`uv` is pinned with it.** The version first on the maintainer's PATH was 0.3.5, from 2024: it took 52 seconds on
today's files and passed 13 GB of memory on a small change, which took the machine down. `uv` 0.14.0 resolves the same
files in 3 seconds with 0.4 GB, to the same versions. `mise.toml` pins it and `task lock` uses that pin.

Checked in a scratch clone: recompiling moves those four packages and adds one line that only macOS installs.

## T2. What recompiling does not clear

| Package | Advisories | Action |
|---|---|---|
| `docutils` 0.22.2 | 2, fixed in 0.23.1 | Raise to 0.23.2 (Dependabot #1091 proposes it), recompile. Checked: it resolves |
| `opentelemetry-api` 1.39.1 | 2, fixed in 1.45.2 | Cannot be raised: `openhands-sdk` 1.56.0 needs `lmnr`, which pins it, and the newest SDK still does. Both are about parsing trace headers; the harness reads its one header with its own fixed pattern. Ignore, with that reason |
| `litellm` 1.100.4 | 1, fixed in 1.101.0 | The cap can go: the upstream bug behind it was fixed in OpenHands 1.50.0 and the image runs 1.56.0, whose code has the guard. Resolves to 1.103.7 |
| `parse5` 8.0.1 (`web/`, development only) | 1, fixed in 8.1.1 | Raise |
| `orjson` (harness and skillspector) | 3, each under two ids; the newest release, 3.13.0, is affected too | No fix exists. One, a write past the end of a buffer, is in the function the harness's tracing library calls on run data. **It stays listed**; nothing is ignored for this package |
| `pillow` 13.0.0 | 1, no fixed version, already the newest | In `ImageMath`, which none of the harness's main packages call. Ignore, with that reason |

**Decision.** Ignores live in an `osv-scanner.toml` beside the lock file they are about
(here `images/maku-harness/`), which is where Scorecard's documentation says it reads them. Every entry
carries `effectiveUntil`, at most 90 days ahead, and a `reason` that says why the code is not reachable
**or that this is unknown**. "No fix available" alone is not a reason. An ignore that cannot be justified is
not added, and the score stays lower.

## T3. Sign the CLI

**Decision.** The release job attaches SLSA provenance for the four `maku-*` binaries and `maku.sha256`, made
with GitHub's `actions/attest-build-provenance`, uploaded as `maku.intoto.jsonl`. Signing stays keyless, with the
same identity as the images and charts (`release.yaml` on a tag).

- `checksums` keep their name and format: `hack/install-e2e/upgrade.sh`, `hack/quickstart/lib.sh` and the
  demo read them.
- The install docs gain one command that verifies a binary with `gh attestation verify`.
- Past releases are not re-signed. Scorecard reads the last five, so the check recovers as releases ship.

## T4. Community files

| File | Content |
|---|---|
| `CODE_OF_CONDUCT.md` | Contributor Covenant 2.1, adopted by reference; the contact is the private channel `SECURITY.md` already names |
| `GOVERNANCE.md` | One maintainer today, said plainly. How decisions are made (issue, then a decision record), how someone becomes a maintainer, who can release, what happens if the maintainer stops |
| `MAINTAINERS.md` | The maintainer, and "we are looking for a second one" with what the work is |
| `ADOPTERS.md` | How to add yourself, and an empty list. The owner's own clusters are named as such, not counted as adopters |
| `.github/ISSUE_TEMPLATE/` | Bug, feature, "I tried the demo" (the measure in A1), "comparison page is wrong" (A8); blank issues allowed |
| `.github/PULL_REQUEST_TEMPLATE.md` | What, why, how it was checked. Short enough that agents and people both fill it in |

**Rule for becoming a maintainer:** five merged pull requests, one review cycle on someone else's change, and
the current maintainers' agreement. Two maintainers from different employers are the aim, because the CNCF
asks about it.

Discussions and the topics are repository settings, so the owner applies them:

- **Discussions** on, with Q&A, Ideas and Show and tell.
- **Topics:** remove `factory-ai`, a competitor's name. Use `kubernetes`, `software-factory`, `gitops`, `coding-agents`,
  `ai-agents`, `platform-engineering`, `cloud-native`, `agentic-ai`.

## T5. A monthly stable release

Releases ship several times a week, which reads as unstable. **Decision:** the pace stays, and one release a
month is named stable.

- `website/data/stable.json` holds the version, its date, the release it upgrades from and the test run that proved
  it. The install page prints "Stable: v0.x.y" from it, and the README links there.
- **A release becomes stable** when it has run on the reference platform for seven days with no fix released for
  it, and the existing upgrade test (`hack/install-e2e/upgrade.sh`) passes from the previous stable to it.
- **What it promises:** a tested upgrade path from one stable to the next. **What it does not:** backports. A
  security fix is a new release, which becomes the next stable at once.
- The first one is chosen in January 2027.

## Acceptance

1. `task check` fails when `filelock` differs between the lock and the constraints, and passes on `main`.
2. The OSV database lists nothing for any lock file in the repository but the ignored entries and `orjson`.
3. A release carries `maku.intoto.jsonl`, and `gh attestation verify` accepts a downloaded binary.
4. GitHub's community profile shows every item present.
5. The next Scorecard run after five signed releases reads 8 or more.

## Out of scope

Required human approvals, signing past releases, a bug bounty, a security audit.
