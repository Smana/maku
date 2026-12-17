# Projects, phase 0: GitHub probe and Rooms list refactor: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Answer the five things GitHub's documentation leaves open about sub-issues, on a real installation and in a way that can be asked again, and give the later project pages the two pieces of the Rooms page they reuse (the table and the page shell) without changing what the Rooms page renders.

**Architecture:** Two independent slices, one PR each. Slice A is one bash script, `hack/subissues-probe.sh`, that mints installation tokens of the factory App with the factory's own permissions, opens a small tree of issues in two scratch repositories, and prints one line per answer; its fake-`curl` test joins the `scripts` gate, and its real answers are written into the spec. Slice B moves the rooms table's data and cells out of `web/src/view.ts` into `web/src/rooms-table.ts` (re-exported, so no import changes), adds `renderRoomsTable` and `web/src/shell.ts` (`mountShell`), and makes `listRooms` call both.

**Tech Stack:** bash, `curl`, `jq`, `openssl`, `shellcheck` (slice A); vanilla TypeScript 5.9, vitest 5 with jsdom, esbuild 0.28 (slice B).

**Spec:** [`docs/superpowers/specs/2026-12-16-projects-design.md`](../specs/2026-12-16-projects-design.md), its [Phases](../specs/2026-12-16-projects-design.md#phases) section and decision 10. This plan is phase 0 only.

## Global Constraints

- TDD: the failing test first, then the least code that passes it.
- Web tests are vitest with jsdom and a hand-written fake `fetch`, as `web/test/settings-link.test.ts` writes them. No framework, no client router, no new runtime dependency (`web/package.json` keeps `markdown-it` as its only one).
- No `innerHTML`, `outerHTML` or `insertAdjacentHTML`, in `web/src` or in the new tests: build nodes with `document.createElement` and `textContent`. No `setAttribute("href" | "src" | "on…")` from a string (`web/test/controls.test.ts:725-734`).
- Every new `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`; every new shell script carries it on line 2, after the shebang.
- User-visible strings pass `web/test/vocabulary.test.ts`: never "profile", never "tier <name>".
- **No behaviour change in slice B.** The Rooms page's DOM, class names, aria labels, tab title and request order stay what they are; every existing test passes unmodified.
- The committed bundle `internal/humanapi/ui/dist/` is rebuilt and committed in every commit that changes `web/src` (`web/test/assets.test.ts:42-50` compares `dist/assets/app.css` with a fresh build; `task ui:check` compares the rest).
- `task ui:test` and `task ui:check` pass; `task check` exits 0 before each PR (Docker running: the store tests use testcontainers).
- Run one suite at a time. Never two `vitest`, `tsc` or `go test` runs in parallel: this machine runs out of memory.
- No secret on argv: a token or key reaches a process through a file or the environment, never a flag or an argument (`/proc/<pid>/cmdline` is world-readable).
- Never run a command with `HOME=...` or `env -i`.
- One branch and one PR per slice. Conventional Commits. PR titles and bodies in English. **No `Co-Authored-By` trailer and no "Generated with" line.**

---

## Verified before planning (read at `2f82a2a1`)

| Question | Answer |
|---|---|
| What `listRooms` owns | `web/src/view.ts:316-688`, one closure: the first fetch `:348-358`, the header `:363-376`, the filters and forms `:378-481`, the closed hint `:483-498`, the table and its sortable header `:500-563`, `fill` `:567-599`, URL sync `:603-617`, `refetch` `:620-633`, the listeners `:636-666`, `main` and the mount `:668-672`. |
| What moves, and what it needs | `view.ts:44-211` (`RoomRow`, `familyLine`, `RowStatus`, `lastMs`, `rowNeedType`, `needsFirst`, `byId`, the sort types and constants, `STATUS_SEVERITY`, `statusRank`, `isDefaultSort`, `nextSort`, `readSort`, `storeSort`, `sortValue`, `sortRooms`, `matchesQuery`, `rowCells`) and `:235-310` (`cell`, `statusCell`, `roomRow`). They import only `timeEl` (`./duration`), `statusIcon` (`./icons`), `needType` and `needTypeRank` (`./needs`), `ago` (`./summary`): `view.ts:6,7,9,10`, used at `:77,90,208,261,301` and nowhere else in the file. |
| What `listRooms` still uses of the moved names | `RoomRow` `:320,327,568,569`; `readSort` `:506`; `SortKey` `:508`; `SORT_COLUMNS` `:510`; `cell` `:512,528,592`; `nextSort` `:524`; `storeSort` `:525`; `rowNeedType` `:576,581`; `sortRooms` and `matchesQuery` `:578`; `rowCells` `:581`; `roomRow` `:587`. `rowNeedType`, `cell`, `statusCell` and `roomRow` are private today. |
| Who imports `view.ts` | `web/src/main.ts:11` (`listRooms`), `web/src/roomview.ts:10` (`RoomLog`), `web/src/fork.ts:12` (`roomId`), `web/preview/list.ts:9` (`listRooms`, `RoomRow`), and seven tests: `view`, `rooms-sort`, `settings-link`, `api`, `controls`, `fork`, `cli-setup`. Re-exporting from `view.ts` leaves all of them as they are. |
| The header, built four ways | `view.ts:363-376`, `web/src/settings.ts:246-255` (`settingsFrame`), `web/src/lessons.ts:112-121`, `web/src/room.ts:37-44`. The first three are the same statements: `ensureSkipLink("main")`, `header.page-header`, `mountBrand`, `h1.page-title`, `div.header-actions` holding `mountPrimaryNav`, `mountSystemLink(…, "/system", current)` and `mountThemeButton` when a theme is given. |
| The pieces the shell calls | `ensureSkipLink` `web/src/settingslink.ts:13-20` (prepends to `document.body`, once); `mountSystemLink` `:36-46`; `mountPrimaryNav` `:70-93` (probes `GET /api/install` once per `fetch`); `NavSection` `:10`; `mountBrand` `web/src/brand.ts:23-34`; `ThemeController` `web/src/theme.ts:67-70`; `mountThemeButton` `:95-104`. |
| The breadcrumb that exists | `breadcrumb(items: [label, href?][])` `web/src/settings.ts:164-182`: `nav.breadcrumb[aria-label="Breadcrumb"]`, a `span.breadcrumb-sep` between items, a link per item with an `href`, a `span[aria-current="page"]` for one without. CSS `web/src/app.css:1289-1294`. Its callers put it in `main` (`policy-page.ts:80`, `settings.ts:832,1065`, `skills.ts:151`). `settings.ts` does not reach `view.ts` through its imports, so `shell.ts` may import it. |
| The header's layout | `.page-header` is a three-column grid, `auto minmax(0, 1fr) auto`, gap `4px 16px` (`app.css:244-249`); below 640 px it is static and `.header-actions` takes a row of its own (`app.css:334-341`). A fourth child needs `grid-column: 1 / -1` or it takes the brand's cell. |
| Tests that pin the Rooms DOM | The brand is the header's first child and the tab is "Maku rooms" (`web/test/view.test.ts:94-101`); header, nav, toolbar and skeleton exist before `/api/rooms` answers, and the requests are `/api/rooms?closed_count=1` then `/api/install` (`:231-251`); `main#main.rooms-main` ends with `.cli-setup` and the skip link is on `document.body` (`:277-286`); the `h1` is `.page-title` right after the brand (`:338-342`); sortable headers, `aria-sort`, the arrow and the stored order (`web/test/rooms-sort.test.ts:96-115`); the nav links in the header (`web/test/settings-link.test.ts:54-62`); a refresh that changes nothing leaves the rows, and a rebuilt row keeps the focus (`view.test.ts:496-511`). |
| Tests that read the sources | No `innerHTML` and friends in `web/src` (`web/test/render.test.ts:141`, `web/test/controls.test.ts:725-734`); the vocabulary (`web/test/vocabulary.test.ts:47-66`); the header's grid (`web/test/brand-style.test.ts:92-103`). None reads `view.ts`. |
| The UI gates | `ui:test`: `npm ci`, `tsc --noEmit`, `vitest run` (`taskfile.yaml:383-388`); `ui:build` (`:359-363`); `ui:check`: build, then no diff and no untracked file under `internal/humanapi/ui/dist` (`:390-396`). `tsconfig.json` includes `preview`, so `tsc` type-checks `web/preview/list.ts`. |
| The preview bundle | Only `web/preview/list.js` is tracked; the other four outputs are in `.gitignore:2-5`. It was last committed in `613ba9d7` (2026-11-13), holds none of `maku:rooms-sort`, `room-search`, `primary-nav`, and no gate reads it. Earlier plans rebuild it to look and then restore it (`docs/superpowers/plans/2026-11-10-ui-review-rail.md:53`). |
| SPDX in `web/` | Every `web/src/*.ts` but `duration.ts` opens with the line; the newest tests do (`rooms-sort.test.ts:1`, `settings-link.test.ts:1`). |
| How the factory acts as its App | An RS256 App JWT, then `GET /repos/{owner}/{repo}/installation` and `POST /app/installations/{id}/access_tokens` (`internal/factory/forge/app.go:195-279`). Each connection's token names **one** repository (`app.go:126`) with `contents: read, issues: write, pull_requests: write, metadata: read` (`app.go:40-42`). `forge.Mint` (`app.go:153-166`) takes several repository names of one owner. The id and key are files: `github.appIDFile`, `github.privateKeyFile` (`internal/factory/config/config.go:334-335`), from the chart's Secret `apps.factory.existingSecret`, keys `app_id` and `private_key` (`charts/maku-factory/values.yaml:10-21`). |
| What the factory does with sub-issues today | One call, same repository: `AddSubIssue` → `POST …/issues/{n}/sub_issues` (`internal/factory/forge/github.go:695-699`). The only conditional read is `Labeled` (`github.go:184-239`). |
| An operator tool that acts as the App | None. `maku repo check` asks the factory's `/preflight` (`internal/app/maku_repo_check.go:36-40`); `gh` cannot sign as an App. The probe therefore mints its own tokens. |
| The pattern for operator scripts | bash with `jq`, the network tool swappable by an environment variable (`gh="${GH:-gh}"`, `scripts/shadow-merge-tally.sh:69`), a `_test.sh` beside it that fakes the tool in a temporary directory (`scripts/shadow-merge-tally_test.sh`, `hack/ci-changes_test.sh`), listed by hand in the `scripts` task (`taskfile.yaml:64-73`), which already runs `shellcheck`. A probe of someone else's behaviour has a precedent: `hack/oidc-probe/probe.sh` (`PASS`/`FAIL`/`NOTE` lines, not a test of maku). |
| GitHub's sub-issue requests | `POST /repos/{o}/{r}/issues/{n}/sub_issues` with `{"sub_issue_id": <REST id>}`; `GET …/sub_issues`; GraphQL `Issue.subIssues`, `Issue.subIssuesSummary { total completed percentCompleted }`, `rateLimit { cost nodeCount }` (GitHub's REST and GraphQL references, read through Context7 on 2026-12-16). `Issue.parent` and `Issue.closedByPullRequestsReferences` are from memory: the probe asks each field in its own query, so a wrong name shows as that row's error. |
| Where the spec is | `docs/superpowers/specs/2026-12-16-projects-design.md` is untracked on `docs/finish-line-batch-spec-and-plan`. Task 3 edits it, so it must be on the slice's branch first. |

## Spec deviations (whole plan)

1. **The table and the shell are extracted; data and filters stay in `listRooms`.** Decision 10 says the list "is split into data, filters and a reusable table". Phase 0 takes out only what the project pages reuse; the fetch, the filters, the search and the URL sync stay one closure, which the spec's own table of web changes describes ("data, filters and URL sync only").
2. **The breadcrumb is the header's first child**, a full-width row above "maku | Title", built by the existing `breadcrumb()` with its existing class. Existing pages put theirs in `main`; the shell cannot, because it returns `main` empty and the page replaces its children. This needs one CSS rule, the only CSS of the slice; nothing renders a breadcrumb through the shell until phase 2, so the Rooms page is unchanged.
3. **The skip link is `document.body`'s first child**, where `ensureSkipLink` puts it today, not a child of `app`. `mountShell` calls `ensureSkipLink("main")`; `app` holds exactly the header and `main`.
4. **`mountShell` does not set the tab title.** The Rooms list sets it on every fill (`(2) Maku rooms`); a project page sets its own.
5. **`renderRoomsTable` does not sort.** It shows rows in the order given and marks the header from `sort`; the caller orders them with `sortRooms`. A second call for the same host updates the first call's table in place, which is what keeps a header button focused through a sort.
6. **`web/preview/list.js` is not rebuilt into the PR.** It is a stale tracked build output outside every gate; committing a rebuild would add a month of unrelated drift to a PR that changes no behaviour. The preview is proved by `tsc` and by building it, then the file is restored.
7. **The probe mints its tokens** from the App's id and key file instead of taking one token: question 2 needs three tokens of different coverage and no operator tool makes them. `PROBE_TOKEN` is still accepted for a single-token run.
8. **The probe asks three things beyond the five questions**: the same-repository baseline (so a refusal is read against a call known to work), whether a parent-only token lists children of another repository (phase 1's walk depends on it), and whether an unchanged list answers 304.

## File structure

| File | Slice | Responsibility |
|---|---|---|
| `hack/subissues-probe.sh` (new) | A | The probe: tokens, issues, one answer per line, cleanup |
| `hack/subissues-probe_test.sh` (new) | A | The probe against a fake `curl`: the table, no credential on argv, cleanup, input checks |
| `taskfile.yaml` | A | `scripts` runs the test and `shellcheck` on both files |
| `docs/superpowers/specs/2026-12-16-projects-design.md` | A | "Probe results", and the one-owner sentence |
| `web/src/rooms-table.ts` (new) | B | A room row as data, its order and search, its cells, and `renderRoomsTable` |
| `web/src/shell.ts` (new) | B | `mountShell`: skip link, header, optional breadcrumb, empty `main` |
| `web/src/view.ts` | B | `RoomLog`, `listRooms` (fetch, filters, search, URL sync, empty states), the forms and the CLI setup; re-exports the moved names |
| `web/src/app.css` | B | One rule: the breadcrumb's row in the header |
| `web/test/rooms-table.test.ts`, `web/test/shell.test.ts` (new) | B | Unit tests of the two modules, and the proof that the Rooms header is the shell's |
| `internal/humanapi/ui/dist/**` | B | Rebuilt |

---

# Slice A: the live GitHub probe

Branch `chore/subissues-probe`, from `main`.

What the probe asks, in the order it prints:

| Row | Request | What the answer means |
|---|---|---|
| `Q0 repositories` | `GET /repos/{parent}`, `GET /repos/{child}` | Whether each is private (a public repository makes "can the token see it" meaningless) and whether the owners differ. |
| `Q0 add a sub-issue of the same repository` | `POST /repos/{parent}/issues/{umbrella}/sub_issues` `{"sub_issue_id": <id>}`, token covering the parent | `201`: the App can link at all, the call the splitter makes today. Anything else stops the probe: the later answers would mean nothing. |
| `Q2 add a sub-issue of the other repository, token covers …` | The same `POST` with an issue of `{child}`, once per token: the parent only, the child only, both (same owner only) | `201` names a coverage that suffices. A `404`, `403` or `422` is recorded with GitHub's message. |
| `Q1 a sub-issue of another owner` | Derived from the Q2 rows when the owners differ | `yes` when one was `201`; `no:` with each status otherwise; `not tested` when the owners are the same. |
| `Q2 the parent-only token lists …` | `GET /repos/{parent}/issues/{umbrella}/sub_issues?per_page=100`, parent-only token | How many of the linked children of `{child}` the list shows: whether phase 1's walk can discover members with the umbrella's token alone. |
| `Q5 sub-issues list with no preview header` | The same `GET`: only `Accept: application/vnd.github+json` and `X-GitHub-Api-Version: 2022-11-28` are sent; the reply's `x-github-enterprise-version` names a server | On a GitHub Enterprise Server, `200` means no preview header is needed. On github.com the row says so. |
| `Q3 the unchanged list, asked with If-None-Match` | The same `GET` with the ETag just read | `304`: an unchanged node costs a conditional request. The two `x-ratelimit-remaining` values are printed; a live factory shares the installation's budget, so read them as a bound. |
| `Q3 ETag after a pull request is linked to a child` | `POST /repos/{parent}/pulls` from `PROBE_PR_HEAD` with the body `Fixes #<child>`, then the list | `moved` or `same`; `not tested` without the branch. |
| `Q3 ETag after a grandchild closes` | `PATCH /repos/{parent}/issues/{grandchild}` `{"state":"closed"}`, then the umbrella's list | `moved`: a parent's list follows two levels. `same`: only the grandchild's own parent's list does. |
| `Q3 ETag after a child closes` | The same `PATCH` on the child, then the list | `moved` is what conditional polling needs. |
| `Q4 GraphQL …` | `POST /graphql`, one field per query: `subIssues`, `parent`, `subIssuesSummary`, `closedByPullRequestsReferences`, a tree of 2 levels of 100 and one of 3 levels of 50, each with `rateLimit { cost nodeCount }` | `ok, cost N, nodes M`, or the status with GitHub's error type and message. `subIssues` is asked again with `GraphQL-Features: sub_issues` when it is refused. |

## Task 1: The probe script and its fake-based test

**Files:**
- Create: `hack/subissues-probe_test.sh`
- Create: `hack/subissues-probe.sh`
- Modify: `taskfile.yaml:64-73` (the `scripts` task)

**Interfaces:**
- Produces: `hack/subissues-probe.sh`, configured by the environment only: `PROBE_PARENT`, `PROBE_CHILD` (`owner/name`, required, different), then either `PROBE_APP_ID` with `PROBE_APP_KEY_FILE` or `PROBE_TOKEN`; optional `PROBE_PR_HEAD`, `PROBE_API`, `PROBE_GRAPHQL`, `PROBE_WAIT`, `PROBE_RUN`, `PROBE_KEEP`, `CURL`. Output: one line per answer, `printf '%-3s %-72s %s\n' <Qn> <question> <answer>`, then `subissues-probe: run <run> done on <api>`. Exit 0 when it ran to its end.

- [ ] **Step 1: Write the failing test** `hack/subissues-probe_test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# hack/subissues-probe.sh against a fake curl: the table it prints for a GitHub that links a
# sub-issue of another repository only for a token covering both, moves the list's ETag when a
# child closes or a pull request is linked but not when a grandchild closes, and refuses one
# GraphQL field. No credential reaches a command line, and every issue opened is closed.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/state"
echo 0 >"$tmp/state/issues"; echo 0 >"$tmp/state/etag"; : >"$tmp/state/links"; : >"$tmp/argv"; : >"$tmp/calls"
openssl genrsa -out "$tmp/key.pem" 2048 2>/dev/null

cat >"$tmp/curl" <<'FAKE'
#!/usr/bin/env bash
# A GitHub in files: $FAKE/state holds the issue counter, the list's ETag version and the links.
set -euo pipefail
echo "$*" >>"$FAKE/argv"
out="" head="" method=GET auth="" data="" url="" inm="" features=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -D) head="$2"; shift 2 ;;
    -X) method="$2"; shift 2 ;;
    -w) shift 2 ;;
    --data) data=$(cat "${2#@}"); shift 2 ;;
    -H) case "$2" in
          @*) auth=$(cat "${2#@}") ;;
          "If-None-Match: "*) inm="${2#If-None-Match: }" ;;
          "GraphQL-Features: "*) features="${2#GraphQL-Features: }" ;;
        esac; shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
s="$FAKE/state"
path="${url#https://api.github.test}"
echo "$method $path" >>"$FAKE/calls"
covers="${auth#Authorization: Bearer tok:}" # the repositories a minted token names, +-joined
answer() { printf '%s\n' "${3:-}" >"$head"; printf '%s' "$2" >"$out"; printf '%s' "$1"; exit 0; }
bump() { echo $(($(cat "$s/etag") + 1)) >"$s/etag"; }
case "$method $path" in
  "GET /repos/"*"/installation") case "$auth" in "Authorization: Bearer "*.*.*) answer 200 '{"id":7}' ;; *) answer 401 '{"message":"Bad credentials"}' ;; esac ;;
  "POST /app/installations/7/access_tokens") answer 201 "$(jq -c '{token: ("tok:" + (.repositories | join("+")))}' <<<"$data")" ;;
  "GET /repos/acme/a"|"GET /repos/acme/b") answer 200 '{"private":true,"default_branch":"main"}' ;;
  "POST /repos/acme/"*"/issues")
    n=$(($(cat "$s/issues") + 1)); echo "$n" >"$s/issues"
    repo="${path#/repos/acme/}"; echo "${repo%%/*}" >"$s/repo.$((1000 + n))"
    answer 201 "{\"number\":$n,\"id\":$((1000 + n))}" ;;
  "POST /repos/acme/a/issues/"*"/sub_issues")
    kid=$(jq -r .sub_issue_id <<<"$data"); from=$(cat "$s/repo.$kid")
    case "+$covers+" in *"+a+"*) ;; *) answer 404 '{"message":"Not Found"}' ;; esac
    case "+$covers+" in *"+$from+"*) ;; *) answer 422 '{"message":"The sub-issue is not accessible"}' ;; esac
    up="${path#/repos/acme/a/issues/}"; echo "${up%%/*} $((kid - 1000)) $from" >>"$s/links"; bump
    answer 201 '{}' ;;
  "GET /repos/acme/a/issues/1/sub_issues?per_page=100")
    tag="W/\"v$(cat "$s/etag")\""
    [ "$inm" != "$tag" ] || answer 304 '' "ETag: $tag"$'\r\n'"X-RateLimit-Remaining: 4990"$'\r'
    answer 200 "$(awk '$1 == 1 { printf "%s{\"number\":%s,\"repository_url\":\"https://api.github.test/repos/acme/%s\"}", sep, $2, $3; sep = "," } BEGIN { printf "[" } END { printf "]" }' "$s/links")" \
      "ETag: $tag"$'\r\n'"X-RateLimit-Remaining: 4990"$'\r' ;;
  "PATCH /repos/acme/"*"/issues/"*)
    n="${path##*/}"; repo="${path#/repos/acme/}"; echo "closed ${repo%%/*}#$n" >>"$s/closed"
    # Only a direct child of the umbrella moves the umbrella's list.
    if [ "${repo%%/*}" = a ] && grep -q "^1 $n a\$" "$s/links"; then bump; fi
    answer 200 '{}' ;;
  "POST /repos/acme/a/pulls") bump; answer 201 '{"number":50}' ;;
  "PATCH /repos/acme/a/pulls/50") echo "closed pull 50" >>"$s/closed"; answer 200 '{}' ;;
  "POST /graphql")
    q=$(jq -r .query <<<"$data")
    case "$q" in
      *closedByPullRequestsReferences*) answer 200 '{"data":{"repository":{"issue":null}},"errors":[{"type":"FORBIDDEN","message":"Resource not accessible by integration"}]}' ;;
      *"subIssues(first:50){nodes"*) answer 200 '{"data":{"repository":{"issue":{}},"rateLimit":{"cost":26,"nodeCount":127550}}}' ;;
      *) answer 200 '{"data":{"repository":{"issue":{}},"rateLimit":{"cost":1,"nodeCount":50}}}' ;;
    esac ;;
esac
answer 500 "{\"message\":\"the fake has no answer for $method $path ($features)\"}"
FAKE
chmod +x "$tmp/curl"

probe() {
  FAKE="$tmp" CURL="$tmp/curl" PROBE_API=https://api.github.test PROBE_WAIT=0 PROBE_RUN=test \
    PROBE_PARENT=acme/a PROBE_CHILD=acme/b "$@" bash "$here/subissues-probe.sh"
}
out=$(probe env PROBE_APP_ID=42 PROBE_APP_KEY_FILE="$tmp/key.pem" PROBE_PR_HEAD=probe/linked)
want='Q0  repositories                                                             parent private, child private, owners same
Q0  add a sub-issue of the same repository                                   201
Q0  add a grandchild of the same repository                                  201
Q2  add a sub-issue of the other repository, token covers the parent only    422 The sub-issue is not accessible
Q2  add a sub-issue of the other repository, token covers the child only     404 Not Found
Q2  add a sub-issue of the other repository, token covers both               201
Q1  a sub-issue of another owner                                             not tested: PROBE_PARENT and PROBE_CHILD share an owner
Q2  the parent-only token lists the other repository'"'"'s children              200: 1 of 1 linked
Q5  sub-issues list with no preview header                                   not tested: https://api.github.test is not a GitHub Enterprise Server (200 here)
Q3  the unchanged list, asked with If-None-Match                             304, rate limit remaining 4990 then 4990
Q3  ETag after a pull request is linked to a child                           moved
Q3  ETag after a grandchild closes                                           same
Q3  ETag after a child closes                                                moved
Q4  GraphQL subIssues                                                        ok, cost 1, nodes 50
Q4  GraphQL parent                                                           ok, cost 1, nodes 50
Q4  GraphQL subIssuesSummary                                                 ok, cost 1, nodes 50
Q4  GraphQL closedByPullRequestsReferences                                   200 FORBIDDEN: Resource not accessible by integration
Q4  GraphQL tree, 2 levels of 100                                            ok, cost 1, nodes 50
Q4  GraphQL tree, 3 levels of 50                                             ok, cost 26, nodes 127550
subissues-probe: run test done on https://api.github.test'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi

# No credential on a command line: neither a minted token nor the App's JWT.
if grep -qE 'tok:|Bearer' "$tmp/argv"; then echo "FAIL: a credential reached curl's arguments" >&2; exit 1; fi
# Everything opened is closed again: three issues in each repository, and the pull request.
for c in "closed a#1" "closed a#2" "closed a#3" "closed b#4" "closed b#5" "closed b#6" "closed pull 50"; do
  grep -qxF "$c" "$tmp/state/closed" || { echo "FAIL: not closed at the end: $c" >&2; exit 1; }
done

# One token for every call: question 2 has one row, and no token is minted.
echo 0 >"$tmp/state/issues"; echo 0 >"$tmp/state/etag"; : >"$tmp/state/links"; : >"$tmp/calls"
out=$(probe env PROBE_TOKEN=tok:a+b)
grep -qF 'token covers what PROBE_TOKEN covers 201' <<<"$out" || { printf 'FAIL: the PROBE_TOKEN row:\n%s\n' "$out" >&2; exit 1; }
grep -qF 'not tested: PROBE_PR_HEAD is unset' <<<"$out" || { echo "FAIL: no pull request without PROBE_PR_HEAD" >&2; exit 1; }
if grep -q access_tokens "$tmp/calls"; then echo "FAIL: PROBE_TOKEN still minted a token" >&2; exit 1; fi

# It refuses to start without its repositories or a credential, before any call.
: >"$tmp/calls"
if FAKE="$tmp" CURL="$tmp/curl" bash "$here/subissues-probe.sh" 2>/dev/null; then echo "FAIL: ran with no repository" >&2; exit 1; fi
if FAKE="$tmp" CURL="$tmp/curl" PROBE_PARENT=acme/a PROBE_CHILD=acme/b bash "$here/subissues-probe.sh" 2>/dev/null; then echo "FAIL: ran with no credential" >&2; exit 1; fi
[ ! -s "$tmp/calls" ] || { echo "FAIL: called GitHub before checking its inputs" >&2; exit 1; }
echo "subissues-probe: ok"
```

- [ ] **Step 2: Run it to see it fail**

Run: `bash hack/subissues-probe_test.sh`
Expected: FAIL, `bash: …/hack/subissues-probe.sh: No such file or directory`, exit 127.

- [ ] **Step 3: Write the probe** `hack/subissues-probe.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# hack/subissues-probe.sh: what GitHub's sub-issues do for a GitHub App's installation token, asked
# of a real installation (the projects design, phase 0). It records GitHub's behaviour and tests
# nothing of maku: run it again when GitHub changes sub-issues, or against a GitHub Enterprise Server.
#
#   PROBE_PARENT=owner/scratch-a PROBE_CHILD=owner/scratch-b \
#   PROBE_APP_ID=123456 PROBE_APP_KEY_FILE=/path/to/private-key.pem bash hack/subissues-probe.sh
#
# PROBE_PARENT and PROBE_CHILD are two scratch repositories the App is installed on, private so
# that "can this token see it" has an answer. Give them two owners to ask question 1. The probe
# opens issues titled "subissues-probe <run>" in both and closes them when it ends (PROBE_KEEP=1
# leaves them open). It mints its own installation tokens from the App's id and private key file,
# each with the factory App's permissions (internal/factory/forge/app.go, permissions()) and
# scoped to the repositories a step names. No token is printed or passed on a command line: every
# credential travels in a header file under a private temporary directory.
#
#   PROBE_TOKEN        one installation token for every call, instead of the App's id and key: the
#                      token's coverage is then whatever it is, and question 2 has one row
#   PROBE_PR_HEAD      a branch of PROBE_PARENT ahead of its default branch: the probe opens a
#                      pull request from it that closes a child, and closes it again
#   PROBE_API          the REST root (default https://api.github.com; a server's is https://HOST/api/v3)
#   PROBE_GRAPHQL      the GraphQL endpoint, when it is not derived from PROBE_API
#   PROBE_WAIT         seconds to wait after a change before reading an ETag (default 3)
#   PROBE_RUN          the run's name in issue titles (default: the UTC time)
#
# Each line is "Q<n>  <what was asked>  <what GitHub answered>". Q0 lines are the baseline the
# other answers rest on. The exit status is 0 when the probe ran to its end, whatever the answers.
# Needs curl 7.55 or later (a header read from a file), jq and openssl. CURL names another curl,
# which is how the test fakes GitHub.
set -euo pipefail
umask 077

curl="${CURL:-curl}"
api="${PROBE_API:-https://api.github.com}"
api="${api%/}"
if [ -n "${PROBE_GRAPHQL:-}" ]; then graphql="$PROBE_GRAPHQL"
elif [ "$api" = "https://api.github.com" ]; then graphql="https://api.github.com/graphql"
else graphql="${api%/v3}/graphql"; fi
parent="${PROBE_PARENT:-}" child="${PROBE_CHILD:-}"
wait_s="${PROBE_WAIT:-3}" run="${PROBE_RUN:-$(date -u +%Y%m%dT%H%M%SZ)}"

die() { echo "subissues-probe: $*" >&2; exit 1; }
name='^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$'
[[ "$parent" =~ $name && "$child" =~ $name ]] || die "set PROBE_PARENT and PROBE_CHILD to two repositories, each owner/name"
[ "$parent" != "$child" ] || die "PROBE_PARENT and PROBE_CHILD must be two repositories"
if [ -z "${PROBE_TOKEN:-}" ]; then
  [ -n "${PROBE_APP_ID:-}" ] && [ -r "${PROBE_APP_KEY_FILE:-}" ] ||
    die "set PROBE_APP_ID and PROBE_APP_KEY_FILE (a readable private key), or PROBE_TOKEN"
fi
po="${parent%%/*}" pn="${parent#*/}" co="${child%%/*}" cn="${child#*/}"

work="$(mktemp -d)"
made=() # "<auth file> <owner/name> <issue number>" of every issue opened, for the end
pull=""
# shellcheck disable=SC2329 # the EXIT trap calls it
finish() {
  local m auth repo num
  if [ -z "${PROBE_KEEP:-}" ]; then
    [ -z "$pull" ] || call "$work/auth.p" PATCH "$api/repos/$parent/pulls/$pull" '{"state":"closed"}' >/dev/null || true
    for m in "${made[@]}"; do
      read -r auth repo num <<<"$m"
      call "$auth" PATCH "$api/repos/$repo/issues/$num" '{"state":"closed"}' >/dev/null || true
    done
  fi
  rm -rf "$work"
}
trap finish EXIT

row() { printf '%-3s %-72s %s\n' "$1" "$2" "$3"; }

# call AUTH METHOD URL JSON [curl argument...]: the status on stdout, the reply's body in
# $work/body and its headers in $work/head. AUTH is a header file: the credential never reaches argv.
call() {
  local auth="$1" method="$2" url="$3" data="$4"
  shift 4
  local args=(-sS -o "$work/body" -D "$work/head" -w '%{http_code}' -X "$method"
    -H "@$auth" -H 'Accept: application/vnd.github+json' -H 'X-GitHub-Api-Version: 2022-11-28')
  if [ -n "$data" ]; then
    printf '%s' "$data" >"$work/data"
    args+=(-H 'Content-Type: application/json' --data "@$work/data")
  fi
  : >"$work/body"
  "$curl" "${args[@]}" "$@" "$url" || echo 000
}
# hdr NAME: a header of the last reply, lower-case name.
hdr() { tr -d '\r' <"$work/head" | awk -F': ' -v k="$1" 'tolower($1) == k { v = $2 } END { print v }'; }
# said: the last reply's error message, short.
said() { jq -r '.message // empty' "$work/body" 2>/dev/null | head -c 120; }

b64url() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }
# app_jwt writes the App's JWT (RS256, nine minutes) as $work/auth.app.
app_jwt() {
  local now h p s
  now=$(date +%s)
  h=$(printf '{"alg":"RS256","typ":"JWT"}' | b64url)
  p=$(printf '{"iat":%d,"exp":%d,"iss":"%s"}' "$((now - 60))" "$((now + 540))" "$PROBE_APP_ID" | b64url)
  s=$(printf '%s.%s' "$h" "$p" | openssl dgst -sha256 -sign "$PROBE_APP_KEY_FILE" -binary | b64url)
  printf 'Authorization: Bearer %s.%s.%s\n' "$h" "$p" "$s" >"$work/auth.app"
}
# mint NAME OWNER REPO...: an installation token of OWNER's installation scoped to the named
# repositories, with the factory App's permissions, as the header file $work/auth.NAME. It
# returns 1, saying why on stderr, when GitHub refuses.
mint() {
  local key="$1" owner="$2" st id repos
  shift 2
  if [ -n "${PROBE_TOKEN:-}" ]; then
    printf 'Authorization: Bearer %s\n' "$PROBE_TOKEN" >"$work/auth.$key"
    return 0
  fi
  st=$(call "$work/auth.app" GET "$api/repos/$owner/$1/installation" "")
  [ "$st" = 200 ] || { echo "subissues-probe: no installation of the App on $owner/$1: $st $(said)" >&2; return 1; }
  id=$(jq -r .id "$work/body")
  repos=$(printf '%s\n' "$@" | jq -R . | jq -sc .)
  st=$(call "$work/auth.app" POST "$api/app/installations/$id/access_tokens" \
    "{\"repositories\":$repos,\"permissions\":{\"contents\":\"read\",\"issues\":\"write\",\"pull_requests\":\"write\",\"metadata\":\"read\"}}")
  [ "$st" = 201 ] || { echo "subissues-probe: no token for $owner ($*): $st $(said)" >&2; return 1; }
  jq -r '"Authorization: Bearer " + .token' "$work/body" >"$work/auth.$key"
}

# issue AUTH REPO TITLE opens an issue and sets num and id to its number and its REST id.
num="" id=""
issue() {
  local st
  st=$(call "$1" POST "$api/repos/$2/issues" \
    "$(jq -nc --arg t "subissues-probe $run: $3" '{title: $t, body: "Opened by hack/subissues-probe.sh. Safe to close."}')")
  [ "$st" = 201 ] || die "open an issue in $2: $st $(said)"
  num=$(jq -r .number "$work/body")
  id=$(jq -r .id "$work/body")
  made+=("$1 $2 $num")
}
# add AUTH PARENT_NUMBER CHILD_ID: the status of adding a sub-issue under an issue of PROBE_PARENT,
# with GitHub's message when it refuses.
add() {
  local st
  st=$(call "$1" POST "$api/repos/$parent/issues/$2/sub_issues" "{\"sub_issue_id\":$3}")
  if [ "$st" = 201 ]; then echo 201; else echo "$st $(said)"; fi
}
close_issue() { call "$work/auth.p" PATCH "$api/repos/$parent/issues/$1" '{"state":"closed"}' >/dev/null; }
# etag reads the umbrella's sub-issues list again and prints its ETag.
etag() {
  call "$work/auth.p" GET "$api/repos/$parent/issues/$umbrella/sub_issues?per_page=100" "" >/dev/null
  hdr etag
}
moved() { if [ "$1" = "$2" ]; then echo same; else echo moved; fi; }
settle() { [ "$wait_s" = 0 ] || sleep "$wait_s"; }

# --- Tokens and the baseline -------------------------------------------------------------------
[ -n "${PROBE_TOKEN:-}" ] || app_jwt
mint p "$po" "$pn" || die "no token for $parent"
mint c "$co" "$cn" || die "no token for $child"
owners=different
[ "$po" != "$co" ] || owners=same

st=$(call "$work/auth.p" GET "$api/repos/$parent" "")
[ "$st" = 200 ] || die "read $parent: $st $(said)"
ghes=$(hdr x-github-enterprise-version)
base=$(jq -r .default_branch "$work/body")
pvis=$(jq -r 'if .private then "private" else "public" end' "$work/body")
st=$(call "$work/auth.c" GET "$api/repos/$child" "")
[ "$st" = 200 ] || die "read $child: $st $(said)"
cvis=$(jq -r 'if .private then "private" else "public" end' "$work/body")
row Q0 "repositories" "parent $pvis, child $cvis, owners $owners"

issue "$work/auth.p" "$parent" "umbrella"
umbrella="$num"
issue "$work/auth.p" "$parent" "child, same repository"
kid="$num" kid_id="$id"
issue "$work/auth.p" "$parent" "grandchild, same repository"
grandkid="$num" grandkid_id="$id"
got=$(add "$work/auth.p" "$umbrella" "$kid_id")
row Q0 "add a sub-issue of the same repository" "$got"
[ "$got" = 201 ] || die "the baseline failed: the App needs Issues: write on $parent, and sub-issues on"
row Q0 "add a grandchild of the same repository" "$(add "$work/auth.p" "$kid" "$grandkid_id")"

# --- Q1 and Q2: a sub-issue of another repository, by what the token covers ---------------------
linked=0 answers=""
cross() { # LABEL AUTH
  issue "$work/auth.c" "$child" "child, other repository ($1)"
  got=$(add "$2" "$umbrella" "$id")
  row Q2 "add a sub-issue of the other repository, token covers $1" "$got"
  answers="$answers $1=${got%% *}"
  [ "$got" != 201 ] || linked=$((linked + 1))
}
if [ -n "${PROBE_TOKEN:-}" ]; then
  cross "what PROBE_TOKEN covers" "$work/auth.p"
else
  cross "the parent only" "$work/auth.p"
  cross "the child only" "$work/auth.c"
  if [ "$owners" = same ] && mint both "$po" "$pn" "$cn"; then cross "both" "$work/auth.both"
  else row Q2 "add a sub-issue of the other repository, token covers both" "not tested: one token cannot span two installations"; fi
fi
if [ "$owners" = same ]; then row Q1 "a sub-issue of another owner" "not tested: PROBE_PARENT and PROBE_CHILD share an owner"
elif [ "$linked" -gt 0 ]; then row Q1 "a sub-issue of another owner" "yes"
else row Q1 "a sub-issue of another owner" "no:$answers"; fi

st=$(call "$work/auth.p" GET "$api/repos/$parent/issues/$umbrella/sub_issues?per_page=100" "")
seen=$(jq --arg r "/repos/$child" '[.[] | select(.repository_url | endswith($r))] | length' "$work/body" 2>/dev/null || echo "?")
row Q2 "the parent-only token lists the other repository's children" "$st: $seen of $linked linked"
if [ -n "$ghes" ]; then row Q5 "sub-issues list with no preview header, server $ghes" "$st"
else row Q5 "sub-issues list with no preview header" "not tested: $api is not a GitHub Enterprise Server ($st here)"; fi

# --- Q3: what moves the list's ETag ---------------------------------------------------------------
e0=$(hdr etag)
r0=$(hdr x-ratelimit-remaining)
st=$(call "$work/auth.p" GET "$api/repos/$parent/issues/$umbrella/sub_issues?per_page=100" "" -H "If-None-Match: $e0")
row Q3 "the unchanged list, asked with If-None-Match" "$st, rate limit remaining $r0 then $(hdr x-ratelimit-remaining)"
if [ -n "${PROBE_PR_HEAD:-}" ]; then
  st=$(call "$work/auth.p" POST "$api/repos/$parent/pulls" \
    "$(jq -nc --arg t "subissues-probe $run" --arg h "$PROBE_PR_HEAD" --arg b "$base" --arg k "Fixes #$kid" '{title: $t, head: $h, base: $b, body: $k}')")
  if [ "$st" = 201 ]; then
    pull=$(jq -r .number "$work/body")
    settle
    e1=$(etag)
    row Q3 "ETag after a pull request is linked to a child" "$(moved "$e0" "$e1")"
    e0="$e1"
  else
    row Q3 "ETag after a pull request is linked to a child" "not tested: the pull request was refused: $st $(said)"
  fi
else
  row Q3 "ETag after a pull request is linked to a child" "not tested: PROBE_PR_HEAD is unset"
fi
close_issue "$grandkid"
settle
e1=$(etag)
row Q3 "ETag after a grandchild closes" "$(moved "$e0" "$e1")"
close_issue "$kid"
settle
e2=$(etag)
row Q3 "ETag after a child closes" "$(moved "$e1" "$e2")"

# --- Q4: GraphQL, one field per query so that one refusal hides nothing ----------------------------
# gql LABEL ISSUE FIELDS [curl argument...]: one row; returns 1 when GitHub answered an error.
gql() {
  local label="$1" issue_no="$2" fields="$3" st q
  shift 3
  q="query(\$o:String!,\$n:String!,\$i:Int!){repository(owner:\$o,name:\$n){issue(number:\$i){$fields}} rateLimit{cost nodeCount}}"
  st=$(call "$work/auth.p" POST "$graphql" \
    "$(jq -nc --arg q "$q" --arg o "$po" --arg n "$pn" --argjson i "$issue_no" '{query: $q, variables: {o: $o, n: $n, i: $i}}')" "$@")
  if [ "$st" = 200 ] && jq -e '.data and (.errors | not)' "$work/body" >/dev/null 2>&1; then
    row Q4 "$label" "ok, cost $(jq -r .data.rateLimit.cost "$work/body"), nodes $(jq -r .data.rateLimit.nodeCount "$work/body")"
    return 0
  fi
  row Q4 "$label" "$st $(jq -r '(.errors[0] | "\(.type // "error"): \(.message)") // .message // empty' "$work/body" 2>/dev/null | head -c 160)"
  return 1
}
kids='number title state stateReason url repository{nameWithOwner}'
gql "GraphQL subIssues" "$umbrella" "subIssues(first:50){totalCount nodes{$kids}}" ||
  gql "GraphQL subIssues, with GraphQL-Features: sub_issues" "$umbrella" "subIssues(first:50){totalCount nodes{$kids}}" -H 'GraphQL-Features: sub_issues' || true
gql "GraphQL parent" "$kid" "parent{number repository{nameWithOwner}}" || true
gql "GraphQL subIssuesSummary" "$umbrella" "subIssuesSummary{total completed percentCompleted}" || true
gql "GraphQL closedByPullRequestsReferences" "$kid" \
  "closedByPullRequestsReferences(first:5,includeClosedPrs:true){nodes{number state url repository{nameWithOwner}}}" || true
gql "GraphQL tree, 2 levels of 100" "$umbrella" "subIssues(first:100){nodes{$kids subIssues(first:100){nodes{$kids}}}}" || true
gql "GraphQL tree, 3 levels of 50" "$umbrella" \
  "subIssues(first:50){nodes{$kids subIssues(first:50){nodes{$kids subIssues(first:50){nodes{$kids}}}}}}" || true

echo "subissues-probe: run $run done on $api"
```

- [ ] **Step 4: Run the test and the linter**

Run: `bash hack/subissues-probe_test.sh && shellcheck -x hack/subissues-probe.sh hack/subissues-probe_test.sh`
Expected: `subissues-probe: ok`, and nothing from `shellcheck`.

- [ ] **Step 5: Join the `scripts` gate.** In `taskfile.yaml`, the `scripts` task (`:64-73`), change the description and add two commands after `bash hack/values-contract_test.sh`:

```yaml
  scripts:
    desc: The operator scripts under scripts/, hack/ci-changes.sh, hack/prerelease-publish.sh, hack/values-contract.sh and hack/subissues-probe.sh, against fakes.
    cmds:
      - bash scripts/shadow-merge-tally_test.sh
      - bash scripts/stall-steps_test.sh
      - bash hack/ci-changes_test.sh
      - bash hack/prerelease-publish_test.sh
      - bash hack/values-contract_test.sh
      - shellcheck -x hack/subissues-probe.sh hack/subissues-probe_test.sh
      - bash hack/subissues-probe_test.sh
      - shellcheck -x hack/install-e2e/*.sh
      - bash hack/install-e2e/lib_test.sh
```

Run: `task scripts`
Expected: exit 0, with `subissues-probe: ok` among the lines.

- [ ] **Step 6: Commit and open the PR as a draft**

```bash
git add hack/subissues-probe.sh hack/subissues-probe_test.sh taskfile.yaml
git commit -m "chore(hack): add the GitHub sub-issues probe"
git push -u origin chore/subissues-probe
gh pr create --draft --title "chore: probe GitHub sub-issues for the projects design" --body "hack/subissues-probe.sh asks a real installation the five things GitHub's documentation leaves open about sub-issues (another owner, token coverage, what moves a list's ETag, GraphQL fields and cost, a server's preview header) and prints one line per answer. Its fake-curl test joins the scripts gate. The answers are recorded in docs/superpowers/specs/2026-12-16-projects-design.md by a later commit of this PR. Slice A of docs/superpowers/plans/2026-12-16-projects-phase0-plan.md."
```

## Task 2: Run the probe against a real installation

**Files:** none in the repository. The output is two tables kept for Task 3.

**Interfaces:**
- Consumes: `hack/subissues-probe.sh` (Task 1).
- Produces: `same-owner.txt` (always) and `two-owners.txt` (when a second owner exists), each the probe's whole output.

> **STOP if you cannot run this.** The probe needs the factory App's id and private key, two scratch repositories and the right to install the App on them. An agent without them does not guess: post the block of Step 1 to Step 3 to the owner, say that Task 3 waits on the two files, and end the task there. Do not write an answer from documentation, from the fake's output or from memory, and do not edit the spec.

- [ ] **Step 1: Make the scratch repositories (owner, once).** Two private repositories under the owner the factory App is installed on, the App installed on both (add them when the installation is limited to selected repositories), and one branch ahead of the default branch for the linked pull request:

```bash
owner=<the owner the factory App is installed on>
gh repo create "$owner/maku-probe-a" --private --add-readme
gh repo create "$owner/maku-probe-b" --private --add-readme
base=$(gh api "repos/$owner/maku-probe-a" --jq .default_branch)
sha=$(gh api "repos/$owner/maku-probe-a/git/ref/heads/$base" --jq .object.sha)
gh api -X POST "repos/$owner/maku-probe-a/git/refs" -f ref=refs/heads/probe/linked -f sha="$sha"
gh api -X PUT "repos/$owner/maku-probe-a/contents/probe.txt" -f message="probe: one commit ahead" -f content="$(printf probe | base64)" -f branch=probe/linked
```

For question 1, a third private repository `maku-probe-c` under a **second** owner (another organisation, or a personal account) with the same App installed there. Without a second owner, question 1 is recorded as not tested.

- [ ] **Step 2: Run it for one owner.** The key goes from the cluster's Secret to a private file and is removed afterwards; nothing secret is on a command line.

```bash
umask 077
dir=$(mktemp -d)
ns=<the factory's namespace>
secret=agent-factory-github # the factory chart's apps.factory.existingSecret
kubectl -n "$ns" get secret "$secret" -o jsonpath='{.data.private_key}' | base64 -d >"$dir/key.pem"
export PROBE_APP_ID="$(kubectl -n "$ns" get secret "$secret" -o jsonpath='{.data.app_id}' | base64 -d)"
export PROBE_APP_KEY_FILE="$dir/key.pem"
PROBE_PARENT="$owner/maku-probe-a" PROBE_CHILD="$owner/maku-probe-b" PROBE_PR_HEAD=probe/linked \
  bash hack/subissues-probe.sh | tee "$dir/same-owner.txt"
```

Expected: about twenty lines, the first `Q0  repositories … parent private, child private, owners same`, the last `subissues-probe: run <time> done on https://api.github.com`. If it stops with `the baseline failed`, the App lacks Issues: write on the scratch repository or sub-issues are off for the owner: fix that and run again; a baseline failure is not an answer.

- [ ] **Step 3: Run it for two owners, when there are two.**

```bash
PROBE_PARENT="$owner/maku-probe-a" PROBE_CHILD="<second owner>/maku-probe-c" \
  bash hack/subissues-probe.sh | tee "$dir/two-owners.txt"
rm -f "$dir/key.pem"
unset PROBE_APP_ID PROBE_APP_KEY_FILE
```

- [ ] **Step 4: Check that the probe cleaned up.** Every issue it opened is titled `subissues-probe <run>: …` and is closed; the pull request is closed:

```bash
gh issue list -R "$owner/maku-probe-a" --state open --search "subissues-probe in:title"
gh pr list -R "$owner/maku-probe-a" --state open
```

Expected: both lists empty. Keep `same-owner.txt` and `two-owners.txt` for Task 3; they hold no credential.

## Task 3: Record the probe's answers in the spec

**Files:**
- Modify: `docs/superpowers/specs/2026-12-16-projects-design.md:325-326` (the one-owner paragraph), and a new `### Probe results` after it, before `## Risks`

**Interfaces:**
- Consumes: `same-owner.txt` and, when it exists, `two-owners.txt` (Task 2).
- Produces: the spec's `#probe-results` anchor, which the phase 1 to 3 plans cite.

> **STOP without the tables.** With no `same-owner.txt` from a real run, this task is not started. With the spec not yet on the branch (`git ls-files docs/superpowers/specs/2026-12-16-projects-design.md` prints nothing), ask the owner which branch carries it and rebase onto that: do not add the spec yourself.

- [ ] **Step 1: Add the results.** Insert this section after the paragraph that ends "written against that limit." and before `## Risks`. Every `<…>` is copied from the tables: a status, a word the probe printed, or a number. Nothing else is written in an answer cell.

```markdown
### Probe results

`hack/subissues-probe.sh`, run on <YYYY-MM-DD> against <github.com | GitHub Enterprise Server x.y> as the
factory App, on two private scratch repositories of one owner and, for row 1, <on a third of a second
owner | with no second owner available>. The probe's output is in the pull request that added this
section.

| # | Question | Answer | For the phases |
|---|---|---|---|
| 1 | Can a sub-issue have another owner than its parent? | <yes \| no: the statuses \| not tested: no second owner> | <from the rules> |
| 2 | Which repositories must a token cover to add a sub-issue of another repository? | Parent only: <status>. Child only: <status>. Both: <status>. The parent-only token lists <n> of <m> such children. | <from the rules> |
| 3 | What moves the ETag of a sub-issues list? | Unchanged, with `If-None-Match`: <304 \| 200>. A child closing: <moved \| same>. A grandchild closing: <moved \| same>. A pull request linked to a child: <moved \| same \| not tested>. | <from the rules> |
| 4 | What can an installation token read by GraphQL, and at what cost? | `subIssues`: <answer>. `parent`: <answer>. `subIssuesSummary`: <answer>. `closedByPullRequestsReferences`: <answer>. A tree of 2 levels of 100: cost <n>. Of 3 levels of 50: cost <n>. | <from the rules> |
| 5 | Does GitHub Enterprise Server 3.18 need a preview header? | <200 with none, on x.y \| not tested: no GHES available> | <from the rules> |
```

The last column is one sentence per rule that applies, taken from this table and joined in its order. An answer no rule covers gets "Owner decision needed before phase 1." and nothing invented.

| Row | The probe printed | Write |
|---|---|---|
| 1 | `yes` | "A project may span owners on GitHub. Owner decision: whether the phase 1 to 3 plans lift the one-owner limit." |
| 1 | `no:` or `not tested` | "None: one owner per project, as planned." |
| 2 | parent only `201` | "Phase 3 links with the umbrella repository's own token, as the splitter does." |
| 2 | parent only refused, both `201` | "Phase 3 mints one token naming both repositories (`forge.Mint`) to link." |
| 2 | no token `201` | "The App cannot link across repositories: phase 3 links only an issue filed in the umbrella's repository and reports `project_link_failed` otherwise. Owner decision needed before phase 3." |
| 2 | lists `n of n`, n above 0 | "Phase 1 walks with the umbrella repository's token." |
| 2 | lists fewer than were linked | "A one-repository token hides children of other repositories: phase 1 lists with a token naming every served repository of the owner. Owner decision needed before phase 1." |
| 2 | `0 of 0` | "What a parent-only token lists was not observed: nothing was linked." |
| 3 | `304` | "An unchanged node costs one conditional request." |
| 3 | `200` to `If-None-Match` | "A conditional request is answered in full: the walk costs one list per node per period. Owner decision needed before phase 1." |
| 3 | child `moved` | "A parent's list follows its children's state." |
| 3 | child `same` | "A list's ETag does not follow a child's state: phase 1 cannot poll conditionally. Owner decision needed before phase 1." |
| 3 | grandchild `same` | "A grandchild shows only in its own parent's list: the walk reads every node that has sub-issues, as designed." |
| 3 | grandchild `moved` | "A parent's list also moves when a grandchild closes; the walk still reads every node that has sub-issues." |
| 3 | pull request `moved` | "A linked pull request moves the list: the 10-minute read is a fallback." |
| 3 | pull request `same` or `not tested` | "The 10-minute read stays the only way to see a linked pull request." |
| 4 | all four fields `ok` | "GraphQL can read the tree and linked pull requests as the factory App. Phase 1 keeps REST for the walk, which is free when unchanged, and reads linked pull requests with `closedByPullRequestsReferences`." |
| 4 | `closedByPullRequestsReferences` refused | "The App cannot read linked pull requests by GraphQL: phase 1 shows pull requests only for members that have a task. Owner decision needed before phase 1." |
| 4 | `subIssues` answered only with the header | "GraphQL needs `GraphQL-Features: sub_issues`." |
| 4 | another field refused | "Phase 1 uses REST for that field." |
| 5 | `not tested` | "None. Ask again before an install on GitHub Enterprise Server is supported." |
| 5 | `200` on a server | "No preview header on that version." |

- [ ] **Step 2: Amend the one-owner paragraph** (`:325-326`, "Until the probe says otherwise, the documented limit is that an umbrella and its members share one GitHub owner, and phases 1 to 3 are written against that limit."). Replace it whole with the sentence for row 1's answer:

| Row 1 | The paragraph becomes |
|---|---|
| `yes` | "The probe showed that a sub-issue may have another owner than its parent ([Probe results](#probe-results), row 1). Phases 1 to 3 were planned against one owner per project; the results' last column names what each plan changes before it is executed." |
| `no:` | "The probe confirmed the documented limit ([Probe results](#probe-results), row 1): an umbrella and its members share one GitHub owner, and phases 1 to 3 are written against that limit." |
| `not tested` | "The probe could not ask about two owners ([Probe results](#probe-results), row 1), so the documented limit stands: an umbrella and its members share one GitHub owner, and phases 1 to 3 are written against that limit." |

- [ ] **Step 3: Check the page and the gate**

Run: `sed -n '/^### Probe results/,/^## Risks/p' docs/superpowers/specs/2026-12-16-projects-design.md | grep -n '<'`
Expected: no output: no `<…>` of the template is left in the new section.

Run: `task check`
Expected: exit 0.

- [ ] **Step 4: Commit, paste the tables, and mark the PR ready**

```bash
git add docs/superpowers/specs/2026-12-16-projects-design.md
git commit -m "docs(superpowers): record the sub-issues probe results in the projects design"
git push
{
  echo "The probe's output, one owner:"; echo
  sed 's/^/    /' same-owner.txt; echo
  echo "Two owners:"; echo
  if [ -f two-owners.txt ]; then sed 's/^/    /' two-owners.txt; else echo "    not run: no second owner"; fi
} | gh pr comment --body-file -
gh pr ready
```

Any row that says "Owner decision needed" is repeated in the PR's description, one line each, so the owner sees it without opening the spec.

---

# Slice B: the rooms table and the shared shell, with no behaviour change

Branch `refactor/rooms-table-and-shell`, from `main`. Independent of slice A.

**Before the first task:** `git diff --quiet 2f82a2a1 HEAD -- web/src/view.ts && echo unchanged`. This plan's line numbers are `view.ts` at `2f82a2a1`. If the file changed since, find each range by the anchors the steps give (the first and last line of each block) instead of by number. Then `npm --prefix web ci --no-audit --no-fund` once; the later steps reuse `node_modules`. Every command below runs from the repository's root.

## Task 4: Move the rooms table's rows and cells to `rooms-table.ts`

**Files:**
- Create: `web/src/rooms-table.ts` (from `web/src/view.ts:44-211` and `:235-310`)
- Modify: `web/src/view.ts:3-13` (imports), delete `:44-212` and `:235-311`
- Test: `web/test/rooms-table.test.ts` (create)
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Produces, from `web/src/rooms-table.ts`, moved with byte-identical bodies: `interface RowStatus { kind: string; icon: string; text: string }`, `interface RoomRow`, `type SortKey`, `type SortDir`, `interface RoomSort { key: SortKey; dir: SortDir }`, `SORT_COLUMNS`, `DEFAULT_SORT`, `SORT_STORAGE_KEY`, `STATUS_SEVERITY`, `isDefaultSort(s)`, `nextSort(cur, key)`, `readSort(store?)`, `storeSort(s, store?)`, `sortRooms(rows, sort?)`, `matchesQuery(row, query)`, `rowCells(row, now)`; and four that were private: `rowNeedType(row: RoomRow): string`, `cell(tag: "td" | "th", ...kids: (Node | string)[]): HTMLElement`, `statusCell(st: RowStatus | undefined, phase: string): HTMLElement`, `roomRow(row: RoomRow, now: Date): HTMLTableRowElement`.
- `web/src/view.ts` re-exports every name it exported before, so no other file's import changes.

- [ ] **Step 1: Write the failing test** `web/test/rooms-table.test.ts`:

```ts
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import * as table from "../src/rooms-table";
import { roomRow, rowCells, sortRooms, statusCell, type RoomRow } from "../src/rooms-table";
import * as view from "../src/view";

const base = { owner: "", driver: "", dataClass: "internal", lastSeq: 1, phase: "Active" };
const rows: RoomRow[] = [
  { ...base, id: "aaaaaaaa", repository: "o/zeta", issue: 579, pr: 580, title: "Fix the install link", lastEventAt: "2026-11-26T09:00:00Z",
    status: { kind: "running", icon: "●", text: "Running — implementer, 20 s" } },
  { ...base, id: "bbbbbbbb", repository: "o/alpha", issue: 12, title: "Rooms sorting", needsYou: 1, need: { kind: "question", id: "n", what: "q" } },
];
const now = new Date("2026-11-26T10:00:00Z");

describe("rooms-table.ts", () => {
  it("holds the rows' order, search and cells, and view.ts still exports the same values", () => {
    for (const name of ["DEFAULT_SORT", "isDefaultSort", "matchesQuery", "nextSort", "readSort", "rowCells", "SORT_COLUMNS",
      "SORT_STORAGE_KEY", "sortRooms", "STATUS_SEVERITY", "storeSort"] as const) {
      expect(table[name], name).toBeDefined();
      expect(view[name], name).toBe(table[name]);
    }
    expect(sortRooms(rows).map((r) => r.id)).toEqual(["bbbbbbbb", "aaaaaaaa"]);
    expect(rowCells(rows[0], now)).toMatchObject({ needs: "", task: "#579 Fix the install link", repo: "o/zeta", phase: "Active", pr: "#580", id: "aaaaaaaa" });
  });
});

describe("statusCell and roomRow", () => {
  it("shows the status words with the raw phase as the tooltip, and the phase chip without a status", () => {
    const td = statusCell({ kind: "running", icon: "●", text: "Running — implementer, 20 s" }, "Implementing");
    expect(td.className).toBe("status");
    expect(td.title).toBe("Implementing");
    expect(td.querySelector(".row-status")?.getAttribute("data-kind")).toBe("running");
    expect(td.querySelector(".row-status-words")?.textContent).toBe("Running — implementer");
    const chip = statusCell(undefined, "Open");
    expect(chip.querySelector("span.chip.chip-phase")?.textContent).toBe("Open");
    expect(chip.title).toBe("");
  });
  it("builds a room's row: the needs pill, the task link, the repository, the status, the PR, the last activity and the id", () => {
    const tr = roomRow(rows[1], now);
    expect(tr.className).toBe("room-row");
    expect([...tr.cells].map((c) => c.className)).toEqual(["", "", "repo", "status", "", "", "room-id"]);
    expect(tr.querySelector(".needs-pill")?.textContent).toBe("question");
    const link = tr.querySelector("a.task-link")!;
    expect([link.textContent, link.getAttribute("href")]).toEqual(["#12 Rooms sorting", "/r/bbbbbbbb"]);
    expect(tr.cells[5].textContent).toBe("—");
    expect(tr.cells[6].textContent).toBe("bbbbbbbb");
  });
});
```

- [ ] **Step 2: Run it to see it fail**

Run: `(cd web && npx vitest run test/rooms-table.test.ts)`
Expected: FAIL, `Failed to resolve import "../src/rooms-table"`.

- [ ] **Step 3: Create `web/src/rooms-table.ts` by cutting the two ranges.** The bodies are not retyped: they are copied by line number, then four functions gain the `export` keyword.

```bash
{
cat <<'EOF'
// SPDX-License-Identifier: Apache-2.0

// The rooms table: one row of GET /api/rooms as data, its order and search, and its cells. The
// Rooms list (view.ts) renders it, and view.ts re-exports the names it exported before the move.

import { timeEl } from "./duration";
import { statusIcon } from "./icons";
import { needType, needTypeRank } from "./needs";
import { ago } from "./summary";

EOF
git show HEAD:web/src/view.ts | sed -n '44,211p'
echo
git show HEAD:web/src/view.ts | sed -n '235,310p'
} >web/src/rooms-table.ts
sed -i -e 's/^function rowNeedType(/export function rowNeedType(/' -e 's/^function cell(/export function cell(/' \
  -e 's/^function statusCell(/export function statusCell(/' -e 's/^function roomRow(/export function roomRow(/' web/src/rooms-table.ts
```

The first range starts at the comment `// One row of GET /api/rooms (docs/reference/api.md).` and ends at the `}` that closes `rowCells`. The second starts at `function cell(tag: "td" | "th", ...` and ends at the `}` that closes `roomRow`.

Three of the newly exported functions have no comment. Add one line above each, by hand:

```ts
// rowNeedType is the inbox type of what a room waits on, the broker's or else read from the need's
// kind; "" when it waits on nothing.
export function rowNeedType(row: RoomRow): string {
```

```ts
// cell is a table cell holding kids; a th is a column header.
export function cell(tag: "td" | "th", ...kids: (Node | string)[]): HTMLElement {
```

```ts
// roomRow is one room's row: the needs pill, the task link, the repository, the status, the PR, the
// last activity and the room id.
export function roomRow(row: RoomRow, now: Date): HTMLTableRowElement {
```

- [ ] **Step 4: Cut the same ranges out of `web/src/view.ts` and re-export.** Each range goes with the blank line that follows it:

```bash
sed -i '44,212d;235,311d' web/src/view.ts
```

Then replace the import block (`view.ts:3-13`, from `import { api, nav, SignInRequired } from "./api";` to `import { addTaskRepositories, …  } from "./newtask";`) with:

```ts
import { api, nav, SignInRequired } from "./api";
import { type AutoRefreshOptions, mountAutoRefresh } from "./autorefresh";
import { mountBrand } from "./brand";
import { maxRows } from "./limits";
import { NEED_TYPES } from "./needs";
import {
  cell, matchesQuery, nextSort, readSort, roomRow, rowCells, rowNeedType, SORT_COLUMNS, sortRooms, storeSort,
  type RoomRow, type SortKey,
} from "./rooms-table";
import { mountThemeButton, type ThemeController } from "./theme";
import { ensureSkipLink, mountPrimaryNav, mountSystemLink } from "./settingslink";
import { addTaskRepositories, newTaskForm, offerServedRepositories } from "./newtask";

// The rooms table's rows, order and cells live in rooms-table.ts. They stay importable from here.
export {
  DEFAULT_SORT, isDefaultSort, matchesQuery, nextSort, readSort, rowCells, SORT_COLUMNS, SORT_STORAGE_KEY, sortRooms, STATUS_SEVERITY,
  storeSort, type RoomRow, type RoomSort, type RowStatus, type SortDir, type SortKey,
} from "./rooms-table";
```

The imports of `timeEl`, `statusIcon`, `needType`, `needTypeRank` and `ago` are gone from `view.ts`: only the moved code used them. After this step `view.ts` reads: imports, `RoomLog`, `RoomFilters` with `closedDays` and `roomsURL`, then `listRooms` and everything after it, untouched.

- [ ] **Step 5: Prove the move lost nothing**

```bash
d=$(mktemp -d)
git show HEAD:web/src/view.ts | sed -n '44,211p;235,310p' | sed -E 's/^export //' | sort >"$d/before"
sed -E 's/^export //' web/src/rooms-table.ts | sort >"$d/after"
comm -23 "$d/before" "$d/after"
```

Expected: no output: every moved line is in the new file, `export` aside.

- [ ] **Step 6: Run the type check and the whole web suite**

Run: `npm --prefix web run typecheck && npm --prefix web test`
Expected: `tsc` prints nothing; every test file passes, `rooms-table.test.ts` included, and no existing test file was edited (`git status --short web/test` lists only `?? web/test/rooms-table.test.ts`).

- [ ] **Step 7: Rebuild the bundle and commit**

```bash
npm --prefix web run build
git add web/src/rooms-table.ts web/src/view.ts web/test/rooms-table.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): move the rooms table's rows and cells to rooms-table.ts"
```

## Task 5: `renderRoomsTable`, and `listRooms` renders through it

**Files:**
- Modify: `web/src/rooms-table.ts` (append)
- Modify: `web/src/view.ts`: the rooms-table import, the table block (`:500-563` at `2f82a2a1`), `fill` (`:569-599`), the end of the mount (`:668-670`)
- Test: `web/test/rooms-table.test.ts`
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `cell`, `roomRow`, `nextSort`, `SORT_COLUMNS`, `RoomRow`, `RoomSort`, `SortKey` (Task 4).
- Produces:
  - `interface RoomsTableOptions { rows: RoomRow[]; sort: RoomSort; now: Date; onSort(next: RoomSort): void; label: string }`
  - `function renderRoomsTable(host: HTMLElement, opts: RoomsTableOptions): HTMLTableElement`. The first call for a host builds `table.rooms[aria-label=<label>]` (a `thead` of seven `th[scope=col]`, five holding `button.sort[data-sort]`; a `tbody` of one `tr.room-row` per row) and appends it to `host`. A later call for the same host updates that same table: the label, the header marks, the rows. **Rows are shown in the order given**; `sort` only marks the header (`aria-sort`, the arrow). A header click calls `onSort(nextSort(<the sort last rendered>, <the column>))` and changes nothing itself. A room link that had the focus is focused again after the rows are rebuilt.

- [ ] **Step 1: Write the failing tests.** In `web/test/rooms-table.test.ts`, replace the first three import lines with:

```ts
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import * as table from "../src/rooms-table";
import { DEFAULT_SORT, renderRoomsTable, roomRow, rowCells, sortRooms, statusCell, type RoomRow, type RoomSort } from "../src/rooms-table";
```

and append:

```ts
describe("renderRoomsTable", () => {
  afterEach(() => document.body.replaceChildren());
  const quiet = { now, label: "Rooms", onSort: () => {} };
  const sortButton = (t: HTMLElement, key: string) => t.querySelector<HTMLButtonElement>(`button.sort[data-sort="${key}"]`)!;

  it("builds table.rooms with its label, seven column headers and a button in each sortable one", () => {
    const host = document.createElement("div");
    const t = renderRoomsTable(host, { ...quiet, rows, sort: DEFAULT_SORT });
    expect(host.firstElementChild).toBe(t);
    expect(t.className).toBe("rooms");
    expect(t.getAttribute("aria-label")).toBe("Rooms");
    const ths = [...t.querySelectorAll("thead th")];
    expect(ths.map((th) => th.textContent)).toEqual(["Needs you", "Task", "Repository", "Status", "PR", "Last activity↓", "Room"]);
    expect(ths.every((th) => th.getAttribute("scope") === "col")).toBe(true);
    expect([...t.querySelectorAll<HTMLElement>("th button.sort")].map((b) => b.dataset.sort)).toEqual(["task", "repo", "status", "pr", "last"]);
    expect(t.querySelectorAll("th[aria-sort]")).toHaveLength(1);
    expect(sortButton(t, "last").closest("th")?.getAttribute("aria-sort")).toBe("descending");
    expect(t.querySelector(".sort-arrow")?.getAttribute("aria-hidden")).toBe("true");
  });

  it("renders one row per room, in the order given", () => {
    const t = renderRoomsTable(document.createElement("div"), { ...quiet, rows: [rows[1], rows[0]], sort: { key: "repo", dir: "asc" } });
    const trs = [...t.tBodies[0].rows];
    expect(trs.map((tr) => tr.className)).toEqual(["room-row", "room-row"]);
    expect(trs.map((tr) => tr.querySelector("a.task-link")?.getAttribute("href"))).toEqual(["/r/bbbbbbbb", "/r/aaaaaaaa"]);
    expect(trs.map((tr) => tr.querySelector("td.room-id")?.textContent)).toEqual(["bbbbbbbb", "aaaaaaaa"]);
    expect(trs[0].cells.length).toBe(7);
    expect(sortButton(t, "repo").closest("th")?.getAttribute("aria-sort")).toBe("ascending");
    expect(sortButton(t, "repo").textContent).toBe("Repository↑");
  });

  it("asks for the next order on a header click, and sorts nothing itself", () => {
    const asked: RoomSort[] = [];
    const host = document.createElement("div");
    const opts = { rows, now, label: "Rooms", onSort: (next: RoomSort) => { asked.push(next); } };
    const t = renderRoomsTable(host, { ...opts, sort: DEFAULT_SORT });
    sortButton(t, "last").click();
    sortButton(t, "pr").click();
    expect(asked).toEqual([{ key: "last", dir: "asc" }, { key: "pr", dir: "desc" }]);
    expect(t.querySelector("th[aria-sort]")?.textContent).toBe("Last activity↓");
    expect([...t.tBodies[0].rows].map((tr) => tr.querySelector("td.room-id")?.textContent)).toEqual(["aaaaaaaa", "bbbbbbbb"]);
    renderRoomsTable(host, { ...opts, sort: { key: "pr", dir: "desc" } });
    sortButton(t, "pr").click();
    expect(asked[2]).toEqual({ key: "pr", dir: "asc" });
  });

  it("updates the same table on a second call for the same host, and a header button keeps the focus", () => {
    const host = document.createElement("div");
    document.body.append(host);
    const t = renderRoomsTable(host, { ...quiet, rows, sort: DEFAULT_SORT });
    const button = sortButton(t, "repo");
    button.focus();
    const again = renderRoomsTable(host, { ...quiet, rows: [rows[0]], sort: { key: "repo", dir: "asc" }, label: "Rooms of one repository" });
    expect(again).toBe(t);
    expect(host.querySelectorAll("table")).toHaveLength(1);
    expect(document.activeElement).toBe(button);
    expect(t.tBodies[0].rows.length).toBe(1);
    expect(t.getAttribute("aria-label")).toBe("Rooms of one repository");
    expect(t.querySelectorAll("th[aria-sort]")).toHaveLength(1);
    expect(button.closest("th")?.getAttribute("aria-sort")).toBe("ascending");
  });

  it("focuses the same room's link again after its row is rebuilt", () => {
    const host = document.createElement("div");
    document.body.append(host);
    const t = renderRoomsTable(host, { ...quiet, rows, sort: DEFAULT_SORT });
    const link = t.querySelector<HTMLAnchorElement>('a[href="/r/aaaaaaaa"]')!;
    link.focus();
    renderRoomsTable(host, { ...quiet, rows: [rows[1], rows[0]], sort: DEFAULT_SORT });
    expect(document.activeElement).not.toBe(link);
    expect(document.activeElement?.getAttribute("href")).toBe("/r/aaaaaaaa");
  });

  it("puts its table back in a host that was emptied", () => {
    const host = document.createElement("div");
    const t = renderRoomsTable(host, { ...quiet, rows, sort: DEFAULT_SORT });
    host.replaceChildren();
    expect(renderRoomsTable(host, { ...quiet, rows: [], sort: DEFAULT_SORT })).toBe(t);
    expect(host.firstElementChild).toBe(t);
    expect(t.tBodies[0].rows.length).toBe(0);
  });

  it("is the table the Rooms list renders: view.ts builds none of its own", () => {
    const src = readFileSync(join(__dirname, "../src/view.ts"), "utf8");
    expect(src).toMatch(/renderRoomsTable\(main, /);
    expect(src).not.toMatch(/createElement\("(table|thead|tbody)"\)/);
  });
});
```

- [ ] **Step 2: Run them to see them fail**

Run: `(cd web && npx vitest run test/rooms-table.test.ts)`
Expected: FAIL: `renderRoomsTable is not a function` in six tests, and the last one because `view.ts` still creates its own `table`. The Task 4 tests pass.

- [ ] **Step 3: Write `renderRoomsTable`.** Append to `web/src/rooms-table.ts`:

```ts
// What renderRoomsTable shows: the rows in the order to show them, the order the header marks, the
// clock the "ago" cells read, what a click on a sortable header asks for, and the table's name.
export interface RoomsTableOptions { rows: RoomRow[]; sort: RoomSort; now: Date; onSort(next: RoomSort): void; label: string }

// The table's column headers, in order. One that SORT_COLUMNS names holds a sort button.
const COLUMNS = ["Needs you", "Task", "Repository", "Status", "PR", "Last activity", "Room"];

interface Mounted {
  table: HTMLTableElement;
  tbody: HTMLTableSectionElement;
  heads: Map<SortKey, { th: HTMLElement; arrow: HTMLElement }>;
  opts: RoomsTableOptions;
}

// One table per host, so that a second call updates the first call's table. Weak: a host that
// leaves the page takes its entry with it.
const mounted = new WeakMap<HTMLElement, Mounted>();

function build(opts: RoomsTableOptions): Mounted {
  const table = document.createElement("table");
  table.className = "rooms";
  const m: Mounted = { table, tbody: document.createElement("tbody"), heads: new Map(), opts };
  const head = document.createElement("tr");
  for (const h of COLUMNS) {
    const col = SORT_COLUMNS.find((c) => c.label === h);
    if (!col) {
      head.append(cell("th", h));
      continue;
    }
    const b = document.createElement("button");
    b.type = "button";
    b.className = "sort";
    b.dataset.sort = col.key;
    const arrow = document.createElement("span");
    arrow.className = "sort-arrow";
    arrow.setAttribute("aria-hidden", "true");
    b.append(h, arrow);
    // m.opts is the last render's: the click reads the order the table shows now.
    b.onclick = () => m.opts.onSort(nextSort(m.opts.sort, col.key));
    const th = cell("th", b);
    m.heads.set(col.key, { th, arrow });
    head.append(th);
  }
  const thead = document.createElement("thead");
  thead.append(head);
  table.append(thead, m.tbody);
  return m;
}

// renderRoomsTable builds the <table class="rooms"> with its sortable header and one row per room.
// The rows are shown in the order given: the caller orders them (sortRooms), and opts.sort only
// marks the header. The first call for a host appends the table to it; a later call for the same
// host updates that table in place, so a header button keeps its focus through a sort, and a room
// link that had the focus is focused again once its row is rebuilt. A click on a sortable header
// calls opts.onSort with the next order and changes nothing: the caller renders again.
export function renderRoomsTable(host: HTMLElement, opts: RoomsTableOptions): HTMLTableElement {
  let m = mounted.get(host);
  if (!m) {
    m = build(opts);
    mounted.set(host, m);
  }
  m.opts = opts;
  m.table.setAttribute("aria-label", opts.label);
  for (const [key, { th, arrow }] of m.heads) {
    const on = key === opts.sort.key;
    if (on) th.setAttribute("aria-sort", opts.sort.dir === "asc" ? "ascending" : "descending");
    else th.removeAttribute("aria-sort");
    arrow.textContent = on ? (opts.sort.dir === "asc" ? "↑" : "↓") : "";
  }
  const focused = document.activeElement instanceof HTMLAnchorElement && m.tbody.contains(document.activeElement)
    ? document.activeElement.getAttribute("href") : null;
  m.tbody.replaceChildren(...opts.rows.map((r) => roomRow(r, opts.now)));
  if (focused) [...m.tbody.querySelectorAll("a")].find((l) => l.getAttribute("href") === focused)?.focus();
  if (m.table.parentElement !== host) host.append(m.table);
  return m.table;
}
```

- [ ] **Step 4: Make `listRooms` render through it.** Four edits in `web/src/view.ts`.

(a) The rooms-table import becomes:

```ts
import {
  cell, matchesQuery, readSort, renderRoomsTable, rowCells, rowNeedType, sortRooms, storeSort,
  type RoomRow, type RoomSort,
} from "./rooms-table";
```

(b) Replace the table block, from `const table = document.createElement("table");` through `table.append(thead, tbody);` (`:500-563` at `2f82a2a1`), with the block below. The skeleton's body is the old one but for its `colspan`.

```ts
  // The table is rooms-table.ts's, rendered into main. A click on a sortable header sorts by it, a
  // second reverses, and the order is remembered in this browser (the auto-refresh's store, for tests).
  const store = refresh.store;
  let sort = readSort(store);
  const onSort = (next: RoomSort) => {
    sort = next;
    storeSort(sort, store);
    fill(latestRows);
  };
  const main = document.createElement("main");
  main.id = "main";
  main.className = "rooms-main";
  const table = renderRoomsTable(main, { rows: [], sort, now: new Date(), onSort, label: "Rooms" });
  const tbody = table.tBodies[0];
  const columns = table.tHead!.rows[0].cells.length;
  const renderSkeletonRows = () => {
    const tr = document.createElement("tr");
    tr.className = "skeleton-row";
    const td = document.createElement("td");
    td.setAttribute("colspan", String(columns));
    const wrap = document.createElement("div");
    wrap.className = "skeleton";
    wrap.setAttribute("role", "status");
    wrap.setAttribute("aria-label", "Loading rooms");
    for (let i = 0; i < 3; i++) {
      const line = document.createElement("div");
      line.className = "sk-msg";
      wrap.append(line);
    }
    td.append(wrap);
    tr.append(td);
    tbody.replaceChildren(tr);
  };
  renderSkeletonRows();
```

(c) Replace `fill`, from `const fill = (rows: RoomRow[]) => {` through its closing `};` (`:569-599`). Three things change: `showSort()` and the focus bookkeeping go (the table does both), the rows go through `renderRoomsTable`, and the empty row's `colspan` reads `columns`. The comment above `fill` and the two `let` lines stay.

```ts
  const fill = (rows: RoomRow[]) => {
    latestRows = rows;
    showHint();
    const needing = rows.filter((r) => (r.needsYou ?? 0) > 0).length;
    document.title = needing > 0 ? `(${needing}) Maku rooms` : "Maku rooms";
    const now = new Date();
    const chosenType = !needTypeFilter.hidden ? needTypeFilter.value : "";
    const visible = chosenType ? rows.filter((r) => rowNeedType(r) === chosenType) : rows;
    const query = search.value.trim();
    const sorted = sortRooms(visible.filter((r) => matchesQuery(r, query)), sort);
    const filtered = mine.input.checked || needsMe.input.checked || !!chosenType || !!repo.value;
    const key = JSON.stringify([filtered, closed.input.checked, chosenType, closedN, query, sort, sorted.map((r) => [rowCells(r, now), r.status, rowNeedType(r)])]);
    if (key === shown) return;
    shown = key;
    // The table marks the header, rebuilds the rows and puts the focus back on the same room's link.
    renderRoomsTable(main, { rows: sorted, sort, now, onSort, label: "Rooms" });
    if (sorted.length > 0) return;
    // An empty table says why: a filter that leaves nothing, or no room at all.
    const td = cell("td", visible.length > 0 && query ? `No rooms match "${query}"`
      : closed.input.checked ? `No room closed in the last ${closedDays} days`
      : filtered ? "No rooms match" : closedN > 0 ? `No open rooms: ${ended(closedN)}, on the closed view` : "No rooms you can read yet");
    td.setAttribute("colspan", String(columns));
    const tr = document.createElement("tr");
    tr.append(td);
    tbody.replaceChildren(tr);
  };
```

`showSort()` could go because `sort` is part of `key`: the header can only be stale when the key changed, and then the table is rendered.

(d) At the end of the mount, delete the three lines that created `main` (`const main = document.createElement("main");`, `main.id = "main";`, `main.className = "rooms-main";`, `:668-670`). The two lines after them stay as they are:

```ts
  main.append(tools, taskForm, form, hint, table, cliSetup(get));
  app.replaceChildren(header, main);
```

`table` is already `main`'s child by then; `append` moves it, so `main` holds the same six children in the same order as before.

- [ ] **Step 5: Run the type check and the whole web suite**

Run: `npm --prefix web run typecheck && npm --prefix web test`
Expected: all pass, and `git status --short web/test` shows only `rooms-table.test.ts`. `view.test.ts`, `rooms-sort.test.ts` and `settings-link.test.ts` are the proof that the page did not change: they are not edited.

- [ ] **Step 6: Rebuild the bundle and commit**

```bash
npm --prefix web run build
git add web/src/rooms-table.ts web/src/view.ts web/test/rooms-table.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): render the rooms table through renderRoomsTable"
```

## Task 6: `shell.ts`, the shared page shell

**Files:**
- Create: `web/src/shell.ts`
- Modify: `web/src/app.css` (one rule after `:1294`, `.breadcrumb a:hover { text-decoration: underline; }`)
- Test: `web/test/shell.test.ts` (create)
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `mountBrand` (`./brand`), `breadcrumb` (`./settings`), `ensureSkipLink`, `mountPrimaryNav`, `mountSystemLink`, `NavSection` (`./settingslink`), `mountThemeButton`, `ThemeController` (`./theme`). None of them changes.
- Produces:
  - `interface Crumb { label: string; href?: string }`
  - `interface ShellOptions { section: NavSection; title: string; crumbs?: Crumb[]; get?: typeof fetch; theme?: ThemeController }`
  - `interface Shell { header: HTMLElement; main: HTMLElement }`
  - `function mountShell(app: HTMLElement, opts: ShellOptions): Shell`. After it, `app`'s children are exactly `header.page-header` and an empty `main#main` with no class. The header's children are, in order: `nav.breadcrumb[aria-label="Breadcrumb"]` only when `crumbs` has an entry, `a.brand`, `h1.page-title`, `div.header-actions` (`nav.primary-nav`, `a.system-link`, `button.theme-toggle` when a theme is given). The skip link is on `document.body`. The tab title is not touched.

- [ ] **Step 1: Write the failing tests** `web/test/shell.test.ts`. The last describe compares the Rooms list's header with the shell's, element for element: it is green before `listRooms` uses the shell, which is the proof that the shell rebuilds today's header, and it stays green after.

```ts
// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { mountShell } from "../src/shell";
import { listRooms } from "../src/view";

const theme = { mode: "light" as const, cycle: () => "light" as const };
// A broker that answers GET /api/install with these capabilities, and every other read with [].
const broker = (capabilities: Record<string, boolean>, requested?: string[]) =>
  ((url: string) => {
    requested?.push(String(url));
    return Promise.resolve(new Response(String(url).startsWith("/api/install") ? JSON.stringify({ unsafe: [], capabilities }) : "[]", { status: 200 }));
  }) as unknown as typeof fetch;

afterEach(() => {
  document.querySelector(".skip-link")?.remove();
});

describe("mountShell", () => {
  it("replaces the app's children with the header and an empty main, and returns both", () => {
    const app = document.createElement("div");
    app.append(document.createElement("p"));
    const { header, main } = mountShell(app, { section: "rooms", title: "Rooms", get: broker({}) });
    expect(app.children).toHaveLength(2);
    expect(app.firstElementChild).toBe(header);
    expect(app.lastElementChild).toBe(main);
    expect([header.tagName, header.className]).toEqual(["HEADER", "page-header"]);
    expect([main.tagName, main.id, main.className]).toEqual(["MAIN", "main", ""]);
    expect(main.childNodes).toHaveLength(0);
  });

  it("builds the header in order: the brand, the title, then the primary nav, the System link and the theme button", () => {
    const { header } = mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}), theme });
    expect([...header.children].map((c) => c.className)).toEqual(["brand", "page-title", "header-actions"]);
    expect(header.querySelectorAll("h1")).toHaveLength(1);
    expect(header.querySelector("h1")?.textContent).toBe("Rooms");
    const actions = header.querySelector(".header-actions")!;
    expect([...actions.children].map((c) => c.className)).toEqual(["primary-nav", "system-link", "theme-toggle"]);
    expect(actions.querySelector("a.system-link")?.getAttribute("href")).toBe("/system");
    expect(actions.querySelector(".theme-toggle")?.textContent).toBe("theme: light");
    expect(header.querySelector("nav.breadcrumb")).toBeNull();
  });

  it("leaves the theme button out without a theme", () => {
    const { header } = mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}) });
    expect([...header.querySelector(".header-actions")!.children].map((c) => c.className)).toEqual(["primary-nav", "system-link"]);
  });

  it("marks the current section, visible before the install probe answers, with one probe", () => {
    const requested: string[] = [];
    const { header } = mountShell(document.createElement("div"), { section: "routines", title: "Routines", get: broker({ routines: true }, requested) });
    const current = header.querySelectorAll<HTMLAnchorElement>('nav.primary-nav [aria-current="page"]');
    expect(current).toHaveLength(1);
    expect(current[0].className).toBe("routines-link");
    expect(current[0].hidden).toBe(false);
    expect(header.querySelector("a.system-link")?.getAttribute("aria-current")).toBeNull();
    expect(requested).toEqual(["/api/install"]);
  });

  it("marks the System link, and no primary link, on the system section", () => {
    const { header } = mountShell(document.createElement("div"), { section: "system", title: "System", get: broker({}) });
    expect(header.querySelector('nav.primary-nav [aria-current="page"]')).toBeNull();
    expect(header.querySelector("a.system-link")?.getAttribute("aria-current")).toBe("page");
  });

  it("puts the breadcrumb first in the header, above the title, its last crumb the current page", () => {
    const { header, main } = mountShell(document.createElement("div"), { section: "rooms", title: "Tenant sign-in", get: broker({}),
      crumbs: [{ label: "Rooms", href: "/" }, { label: "Tenant sign-in" }] });
    expect([...header.children].map((c) => c.className)).toEqual(["breadcrumb", "brand", "page-title", "header-actions"]);
    const crumb = header.firstElementChild!;
    expect(crumb.matches('nav.breadcrumb[aria-label="Breadcrumb"]')).toBe(true);
    const link = crumb.querySelector("a")!;
    expect([link.textContent, link.getAttribute("href")]).toEqual(["Rooms", "/"]);
    expect(crumb.querySelector(".breadcrumb-sep")?.getAttribute("aria-hidden")).toBe("true");
    const here = crumb.querySelector('[aria-current="page"]')!;
    expect([here.tagName, here.textContent]).toEqual(["SPAN", "Tenant sign-in"]);
    expect(main.childNodes).toHaveLength(0);
  });

  it("renders no breadcrumb for an empty list of crumbs", () => {
    const { header } = mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}), crumbs: [] });
    expect(header.querySelector("nav.breadcrumb")).toBeNull();
    expect(header.firstElementChild?.className).toBe("brand");
  });

  it("makes sure the page has one skip link to main, however often it mounts", () => {
    mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}) });
    mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}) });
    const links = document.body.querySelectorAll<HTMLAnchorElement>("a.skip-link");
    expect(links).toHaveLength(1);
    expect(document.body.firstElementChild).toBe(links[0]);
    expect(links[0].getAttribute("href")).toBe("#main");
  });

  it("leaves the tab's title to the page", () => {
    document.title = "Maku rooms";
    mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}) });
    expect(document.title).toBe("Maku rooms");
  });
});

describe("the shell's breadcrumb in the header", () => {
  it("takes a row of its own across the header's three columns", () => {
    const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
    const rule = css.match(/\n\.page-header > \.breadcrumb\s*{([^}]*)}/)?.[1] ?? "";
    expect(rule).toMatch(/grid-column:\s*1 \/ -1/);
    expect(rule).toMatch(/margin-bottom:\s*0/);
  });
});

// shape is an element's tree as plain data: its tag, its attributes in order, then its children.
const shape = (el: Element): unknown => [el.tagName, [...el.attributes].map((a) => [a.name, a.value]),
  [...el.childNodes].map((n) => (n instanceof Element ? shape(n) : n.textContent))];

describe("the Rooms list's chrome", () => {
  it("is the shell's: the same header, element for element, beside main#main.rooms-main", async () => {
    const caps = { routines: true, policies: true };
    const listed = document.createElement("div");
    await listRooms(listed, broker(caps), {}, theme, { clock: { now: () => 0, set: () => 0, clear: () => {} } });
    const shelled = document.createElement("div");
    mountShell(shelled, { section: "rooms", title: "Rooms", get: broker(caps), theme });
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(listed.children).toHaveLength(2);
    expect(shape(listed.firstElementChild!)).toEqual(shape(shelled.firstElementChild!));
    expect(listed.lastElementChild?.matches("main#main.rooms-main")).toBe(true);
  });
});
```

- [ ] **Step 2: Run them to see them fail**

Run: `(cd web && npx vitest run test/shell.test.ts)`
Expected: FAIL, `Failed to resolve import "../src/shell"`.

- [ ] **Step 3: Write `web/src/shell.ts`**

```ts
// SPDX-License-Identifier: Apache-2.0

// The page shell the Rooms list and the project pages share: the skip link, the header (brand,
// title, primary navigation, System link, theme button), an optional breadcrumb and an empty main.
// Routines, Policies, Learning, System and the room page build their own headers.

import { mountBrand } from "./brand";
import { breadcrumb } from "./settings";
import { ensureSkipLink, mountPrimaryNav, mountSystemLink, type NavSection } from "./settingslink";
import { mountThemeButton, type ThemeController } from "./theme";

// One step of the breadcrumb: a link, or the current page when it has no href.
export interface Crumb { label: string; href?: string }

export interface ShellOptions {
  section: NavSection;        // which primary link is current
  title: string;              // the page's h1 text
  crumbs?: Crumb[];           // breadcrumb above the title; the last crumb has no href
  get?: typeof fetch;         // passed to mountPrimaryNav
  theme?: ThemeController;
}

// What a page fills in: main is empty and the page's own, to class and to fill.
export interface Shell { header: HTMLElement; main: HTMLElement }

// mountShell replaces app's children with the page header (the breadcrumb when crumbs are given,
// the brand, the h1, the primary nav, the System link, the theme button) and an empty main
// element, makes sure the page has its skip link to main, and returns both. The breadcrumb is the
// header's first child, so that it reads above the title and survives whatever the page does to
// main. The tab's title is the page's to set.
export function mountShell(app: HTMLElement, opts: ShellOptions): Shell {
  ensureSkipLink("main");
  const header = document.createElement("header");
  header.className = "page-header";
  if (opts.crumbs?.length) header.append(breadcrumb(opts.crumbs.map((c): [string, string?] => [c.label, c.href])));
  mountBrand(header);
  const h1 = document.createElement("h1");
  h1.className = "page-title";
  h1.textContent = opts.title;
  header.append(h1);
  const headerActions = document.createElement("div");
  headerActions.className = "header-actions";
  mountPrimaryNav(headerActions, opts.section, opts.get);
  mountSystemLink(headerActions, "/system", opts.section === "system");
  if (opts.theme) mountThemeButton(headerActions, opts.theme);
  header.append(headerActions);
  const main = document.createElement("main");
  main.id = "main";
  app.replaceChildren(header, main);
  return { header, main };
}
```

`breadcrumb` comes from `settings.ts` so that there is one builder and one DOM shape; `settings.ts` itself is not edited.

- [ ] **Step 4: Give the breadcrumb its row.** In `web/src/app.css`, after the line `.breadcrumb a:hover { text-decoration: underline; }` (`:1294`), add:

```css
/* The shared shell's breadcrumb (shell.ts) is the header's first child: a row of its own across the
   three columns, above "maku | Title". Without this it would take the brand's cell. */
.page-header > .breadcrumb { grid-column: 1 / -1; margin-bottom: 0; }
```

No page renders a breadcrumb through the shell in this phase, so the rule matches nothing yet.

- [ ] **Step 5: Rebuild, then run the type check and the whole web suite.** The build comes first: `web/test/assets.test.ts` compares `dist/assets/app.css` with a fresh build of `src/app.css`.

Run: `npm --prefix web run build && npm --prefix web run typecheck && npm --prefix web test`
Expected: all pass, the nine `mountShell` tests, the CSS test and "the Rooms list's chrome" included.

- [ ] **Step 6: Commit**

```bash
git add web/src/shell.ts web/src/app.css web/test/shell.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): add the shared page shell"
```

## Task 7: `listRooms` mounts through the shell

**Files:**
- Modify: `web/src/view.ts`: the imports, the header block (`:363-376` at `2f82a2a1`), the three `main` lines Task 5 added, the last line of the mount (`:672`)
- Test: `web/test/shell.test.ts`
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `mountShell(app, { section, title, get, theme }): { header, main }` (Task 6); `renderRoomsTable(main, …)` (Task 5).
- Produces: nothing new. `listRooms(app, get?, filters?, theme?, refresh?)` keeps its signature and its DOM.

- [ ] **Step 1: Write the failing test.** Append inside `describe("the Rooms list's chrome", …)` in `web/test/shell.test.ts`:

```ts
  it("comes from mountShell: view.ts builds no header of its own", () => {
    const src = readFileSync(join(__dirname, "../src/view.ts"), "utf8");
    expect(src).toMatch(/mountShell\(app, \{ section: "rooms", title: "Rooms", get, theme \}\)/);
    expect(src).not.toMatch(/mountBrand|mountPrimaryNav|mountSystemLink|mountThemeButton|ensureSkipLink|createElement\("(header|main)"\)/);
  });
```

- [ ] **Step 2: Run it to see it fail**

Run: `(cd web && npx vitest run test/shell.test.ts)`
Expected: FAIL in the new test only: `view.ts` does not call `mountShell`. The element-for-element test above it passes: it is the reference the next step must keep green.

- [ ] **Step 3: Use the shell.** Four edits in `web/src/view.ts`.

(a) Imports: delete `import { mountBrand } from "./brand";` and `import { ensureSkipLink, mountPrimaryNav, mountSystemLink } from "./settingslink";`, and replace `import { mountThemeButton, type ThemeController } from "./theme";` with:

```ts
import { mountShell } from "./shell";
import type { ThemeController } from "./theme";
```

(b) Replace the header block, from `ensureSkipLink("main");` through `header.append(headerActions);` (`:363-376` at `2f82a2a1`, fourteen lines), with:

```ts
  const { main } = mountShell(app, { section: "rooms", title: "Rooms", get, theme });
  main.className = "rooms-main";
```

It stays where it is: after `firstPromise` is created and the `let closedN = 0;` line, so `/api/rooms` is still asked before `/api/install`.

(c) In the table block, delete the three lines Task 5 put there: `const main = document.createElement("main");`, `main.id = "main";`, `main.className = "rooms-main";`.

(d) At the end of the mount, delete `app.replaceChildren(header, main);`. The line before it stays:

```ts
  main.append(tools, taskForm, form, hint, table, cliSetup(get));
```

The shell attached the header and `main` to `app` at (b); between there and this line nothing awaits, so the page is assembled in the same task as before and nothing is painted in between.

- [ ] **Step 4: Run the type check and the whole web suite**

Run: `npm --prefix web run typecheck && npm --prefix web test`
Expected: all pass; `git status --short web/test` shows only `rooms-table.test.ts` and `shell.test.ts`.

- [ ] **Step 5: Rebuild the bundle and commit**

```bash
npm --prefix web run build
git add web/src/view.ts web/test/shell.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): mount the Rooms list through the shared shell"
```

## Task 8: The gates, the preview, and the PR

**Files:**
- Verify only: `internal/humanapi/ui/dist/**`, `web/preview/list.ts`

**Interfaces:**
- Consumes: Tasks 4 to 7, committed.

- [ ] **Step 1: The two UI gates, one after the other**

Run: `task ui:test`
Expected: exit 0.

Run: `task ui:check`
Expected: exit 0: the build changes nothing under `internal/humanapi/ui/dist` and leaves no untracked file there. If it fails, the last commit forgot the rebuild: `git add internal/humanapi/ui/dist && git commit -m "build(web): rebuild the UI bundle"`.

- [ ] **Step 2: The preview still builds, and its tracked output is left alone.** `web/preview/list.ts` imports `listRooms` and `RoomRow` from `../src/view`; `tsc` already type-checked it in Step 1. Build it once to see it bundle, then restore the stale tracked file:

```bash
(cd web && npm run preview:build)
git checkout -- web/preview/list.js
git status --short web/preview
```

Expected: esbuild lists five outputs and no error; `git status` prints nothing.

- [ ] **Step 3: Look at the page.** `(cd web && npm run preview)`, open `http://127.0.0.1:4180/preview/list.html` (`web/preview/serve.mjs:16`), and compare with the same page of the running broker, or of `main` built in a second worktree: the header, the filters row, the table, a sort click on Repository and back, `/` focusing the search, `?closed`, `?theme=dark`. Stop the server, then `git checkout -- web/preview/list.js` again. Anything that differs is a bug in this slice, not a new design.

- [ ] **Step 4: The whole gate**

Run: `task check`
Expected: exit 0.

- [ ] **Step 5: Push and open the PR**

```bash
git push -u origin refactor/rooms-table-and-shell
gh pr create --title "refactor(web): extract the rooms table and a shared page shell" --body "No behaviour change: the Rooms page renders the same DOM, and its existing tests pass unmodified. web/src/rooms-table.ts now holds a room row's data, order, search and cells (re-exported from view.ts) and renderRoomsTable; web/src/shell.ts holds mountShell (skip link, header, optional breadcrumb, empty main). listRooms calls both. One CSS rule gives the shell's breadcrumb its row in the header; no page renders one yet. The bundle under internal/humanapi/ui/dist is rebuilt. Slice B of docs/superpowers/plans/2026-12-16-projects-phase0-plan.md, phase 0 of docs/superpowers/specs/2026-12-16-projects-design.md."
```

---

## What the later phases can rely on

- `mountShell(app, { section, title, crumbs?, get?, theme? })` returns `{ header, main }`; `main` is `main#main`, empty, with no class. The breadcrumb, when given, is `header.firstElementChild`, a `nav.breadcrumb[aria-label="Breadcrumb"]`. The page sets `document.title` and `main.className`.
- `NavSection` is unchanged here: phase 2 adds `"projects"` in `web/src/settingslink.ts`.
- `renderRoomsTable(host, { rows, sort, now, onSort, label })` appends one `table.rooms` to `host` on the first call and updates it on the next. It does not sort and does not fetch: order with `sortRooms(rows, sort)`, and render again from `onSort`.
- `statusCell(st, phase)` and `roomRow(row, now)` are exported for a page that builds its own rows.
- An empty table's message and a loading skeleton are the caller's: `listRooms` writes both into `table.tBodies[0]`.
- `web/DESIGN.md` is not touched: the navigation section changes with the fifth link, in phase 2, and that is where the header breadcrumb is described and first looked at on a real page.

## Self-review

**Spec coverage.**

| Spec item | Task |
|---|---|
| Phase 0, "a live probe of GitHub's unknowns" (the five questions) | 1 (the tool), 2 (the run) |
| Phase 0, "recorded in this spec"; the one-owner paragraph | 3 |
| Decision 10, the reusable table; the web table's `rooms-table.ts` row | 4, 5 |
| Decision 10, "one shared page shell with a breadcrumb serves Rooms"; the web table's `shell.ts` row | 6, 7 |
| "No behaviour change" | 4 step 5 and 6, 5 step 5, 6 step 1 (the element-for-element test), 7 step 4, 8 |
| Decision 10, "Routines, Policies, Learning, System and the room page keep their headers" | No task edits `settings.ts`, `lessons.ts`, `routines.ts` or `room.ts` |

**Placeholder scan.** No TBD. The `<…>` marks are of two kinds, both deliberate: operator inputs only the owner knows (the App's owner, the factory's namespace, a second owner) in Task 2, and the answer cells of Task 3's template, each filled from the probe's output by a rule the task lists. Task 3 step 3 fails while one is left in the spec.

**Type consistency.** `RoomsTableOptions` (`rows`, `sort`, `now`, `onSort`, `label`) is written in Task 5 and called with those five in `listRooms` twice. `Mounted.opts` is what the header buttons read. `ShellOptions` (`section`, `title`, `crumbs`, `get`, `theme`) and `Shell` (`header`, `main`) are written in Task 6 and consumed in Task 7 with `{ section: "rooms", title: "Rooms", get, theme }`. `cell`, `rowNeedType`, `roomRow`, `statusCell` are exported in Task 4 and imported by name in Tasks 4, 5 and the tests. The probe's row format, `'%-3s %-72s %s\n'`, is the one its test's expected table uses.

**Not verified by running.** The TypeScript of Tasks 4 to 7 was written against the sources as read and was not compiled or run: planning ran no `tsc` and no `vitest`. Task 4's cut recipe (the `sed` ranges and the four `export` edits) was not replayed either; only its boundary lines were read (`view.ts:44`, `:211`, `:235`, `:310`). Task 4 step 5 and step 6 are where a slip shows. The probe and its test were run against the fake `curl` in a scratch directory (`subissues-probe: ok`, `shellcheck` clean); the probe has never called GitHub, so the JWT, the token request and the GraphQL field names `parent` and `closedByPullRequestsReferences` meet a real server first in Task 2.
