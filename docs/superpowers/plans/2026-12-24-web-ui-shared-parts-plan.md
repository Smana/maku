# Web UI Shared Parts Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

> **Rebased.** These 26 tasks were put on top of plan 1 on 24 December, one commit per task in the same order, and grouped in three branches: `shared-words` (Tasks 1 to 9), `shared-frame` (Tasks 10 to 20) and `shared-account` (Tasks 21 to 26). Each branch rebuilds the bundle once, in its last commit. The diffs below are the ones made before that rebase, on `d79f82c6`: where they differ, the branches are right. The three branches replace the eight pull requests listed below.

**Goal:** One thing looks, reads and behaves the same on every page, and the account pages belong to the app.

**Architecture:** Each shared form gets one small file in `web/src` (dates and money, people, copy, links, badges, codes, states, filters, the confirm box, keeping the reader's place). The pages call it instead of their own copy, and `web/test/one-form.test.ts` refuses a new copy. In Go, `internal/humanapi/accountpage.go` gives `/link/github`, `/link/slack` and `/link/chat/{provider}` the app's theme, full-page refusals and a redirect after a post. `GET /api/me` says who is signed in.

**Tech Stack:** TypeScript with no framework, one CSS file, esbuild, vitest with jsdom; Go (`html/template`, stdlib `testing`).

**Spec:** [Web UI 2: shared parts](../specs/2026-12-24-web-ui-shared-parts-design.md), of the [web UI improvements](../specs/2026-12-24-web-ui-improvements-design.md) programme.

## Global Constraints

- No framework and no new runtime dependency.
- Text from the broker, GitHub or an agent enters the page as text, never as HTML.
- The broker checks every act again. What the page hides is a courtesy.
- **Identity linking:** no Origin, web session, state, nonce or account check changes, nor its order, status or counter. The theme cookie is compared with three fixed words. No redirect or button takes its address from the request.
- Colours, sizes and spaces come from the tokens in `app.css`. `web/DESIGN.md` is the authority; a task that changes one of its rules edits it.
- `web/src/reasons.ts` is generated: change `hack/gen-reasons.go`, never the file.
- Every commit that changes `web/src` also commits the built bundle: run `npm run build` in `web/`, then `git add internal/humanapi/ui/dist`. The diffs below leave the bundle out.
- Only one web pull request merges at a time, because each one rebuilds the bundle. After a rebase, build again.
- `task check` passes before every pull request.
- Commits and pull requests are in English, with no co-author and no "Generated with" line.

## Verified before planning

Built as one commit per task on `d79f82c6`, in a scratch clone. The diffs below come from those commits. Apply them in order.

| Checked | Result |
|---|---|
| `npx vitest run`, before | 2203 passed, 9 skipped |
| `npx vitest run`, after Task 26 | 2332 passed, 9 skipped, 109 files; `npx tsc --noEmit` clean |
| Each task's tests on the code before it | Fail, as each Step 2 shows |
| Each task's tests on its own commit | Pass, as each Step 4 shows |
| `go test` on `internal/{summary,roomview,maku,humanapi}` and `internal/factory/reasons`, after Task 26 | Pass |
| `bash hack/docs.sh` then `git status --short`, at Task 8 and at Task 26 | Exit 0, no change left: the generator writes `reasonText` |
| `hack/{names,vocabulary,claims,spdx}.sh` | Pass |
| Policies, a repository, a policy, System, Rooms and a room in Chromium at 390, 1024 and 1440 px, offline fixtures | No sideways scroll; breadcrumb, title and sentence right on each |
| Target heights at 1440 and 390 px | Settings, Rooms, Evidence, Approval memory and System: 40 px and 44 px or more. A room's step lines: 32 to 38 px at 1440, 44 or more at 390 |
| First paint, with the main script delayed | The dark class and the night background are there before the main script runs; no security policy error |
| The theme cookie in the browser | Sent to `/link/*` only, `Lax`, `Secure` |
| Account pages, 390 px light on a dark system and 1024 px dark on a light one: refused, confirm, linked, signed out | The app's theme wins; no sideways scroll; every control 44 px or more |
| System's sentence at 390 and 1024 px | Fits, linked and not linked |
| **Not run** | `task check`, `hack/lint.sh`, govulncheck, envtest, the reconciler suite, the store's Postgres tests, the Hugo build, the MCP conformance suite, a real GitHub or Slack link, any cluster, a screen reader, Safari and Firefox |

`runview.test.ts` ("stops at the cap") can time out at 5 s on a busy machine. It is not related to these changes: run it with `--testTimeout=30000`.

## Needs from plan 1

These commits were built without plan 1. They stood on a small `busy.ts` with plan 1's signature, `busy<T>(b, label, fn)`. Do not add that file: plan 1's is better, and Task 14 uses it as it is.

Plan 1 changes the same files, so expect conflicts on the first rebase. A trial merge of both branches gave 37 conflicts in 17 files, the bundle left out:

| File | Conflicts | Keep |
|---|---|---|
| `settings.ts` | 8 | Plan 1's Retry and steady loading, inside this plan's shell, `loadingSkeleton` and `renderFetchError` |
| `controls.ts` | 4 | Plan 1's `tone` and `busy`; this plan's `copyButton`, words and button case |
| `app.css`, `approval-memory.ts` | 3 each | Both sides |
| `lessons.ts`, `policy-page.ts`, `room.ts`, `shell.ts`, `skill-recs.ts`, `view.ts` | 2 each | Plan 1's behaviour, this plan's helpers |
| `chat.ts`, `class-card.ts`, `decisions.ts`, `fork.ts`, two tests | 1 each | Both sides |
| `busy.ts` | 1 | Plan 1's file |

After the rebase, run `npx vitest run test/one-form.test.ts test/polish.test.ts` first. They name each hand-made date, count, link or radius that plan 1 added.

## Pull requests

| PR | Branch | Title | Tasks | Needs |
|---|---|---|---|---|
| 1 | `feat/web-one-form` | `refactor(web): give every date, amount and count one form` | 1 to 3 | Plan 1 |
| 2 | `feat/web-people-links` | `refactor(web): name a person, copy text and link out one way` | 4 to 6 | PR 1 |
| 3 | `feat/web-words` | `feat(web): say every state and code in words` | 7 to 9 | PR 2 |
| 4 | `feat/web-page-frame` | `feat(web): give every page the same frame and address` | 10 to 13 | PR 3 |
| 5 | `feat/web-confirm-box` | `feat(web): say what an act does before doing it` | 14 to 16 | PR 4 |
| 6 | `feat/web-steady-reach` | `feat(web): keep the reader's place and make every control reachable` | 17 to 20 | PR 5 |
| 7 | `feat/web-first-paint` | `feat(web): set the theme before the first paint and fold the install warnings` | 21 to 22 | PR 6 |
| 8 | `feat/account-pages` | `feat(humanapi): make the account pages part of the app` | 23 to 26 | PR 7 |

Each pull request starts from `main` once the one before it has merged: the diffs are cumulative.

## Requirements and tasks

| Requirement | Task | Requirement | Task |
|---|---|---|---|
| S1 dates | 1, 2 | S11 loading, empty, failed | 10 |
| S2 money | 3 | S12 unknown room | 13 |
| S3 person | 4 | S13 refresh keeps the place | 16, 17 |
| S4 state and mode | 7 | S14 targets | 18 |
| S5 codes | 8 | S15 announcements and names | 19 |
| S6 confirmation | 14, 15, 16 | S16 text, labels, corners | 3, 20 |
| S7 copy | 5 | S17 theme, install warnings | 21, 22 |
| S8 address | 12 | S18 words, one sentence | 9, 11 |
| S9 page frame | 11 | S19 account pages | 21, 23, 24, 25 |
| S10 links | 6 | S20 who you are | 26 |

## Where the spec and the code differ

| The spec or a finding says | The code says | This plan |
|---|---|---|
| S6: a "Use this template" button | No button has that name. Starting points are "Use <policy>" and "Guide me" | The box asks there, over typed edits only (Task 14) |
| S6: every coordination act asks | The factory refuses `revise_plan` and `increase_budget` through this route | A sentence instead of a button that cannot work (Task 16) |
| S14: step lines at 40 px | DESIGN keeps a tool row dense | 44 px on a phone, 32 to 38 px on a wide window (Task 18) |
| S19: the app's date form | A server page does not know the reader's time zone | The same form in UTC, marked "UTC" (Task 23) |
| S20: who you are signed in as | The broker keeps no name or e-mail address | The GitHub login when linked, else a short id (Task 26) |
| Many raw codes reach the needs list | Only `resumes_exhausted` did | The whole table is covered by a test (Task 8) |

## Left to other plans

The files that plans 3 to 6 rewrite get only their helper calls and the fixes that survive.

| Plan | What stays theirs |
|---|---|
| 1 | The header below 960 px, Retry on failed reads, New task's draft |
| 3, room | Height of the breadcrumb and title links (28 to 30 px), the needs pill (38 px), Follow and the keys buttons (42 px on a phone); decision cards; the message box; a live room's two-press Stop |
| 4, rooms list | The menu, New task's labels, the Needs me filter in the address, the reason beside a greyed "Mine" |
| 5, policies | The index with Evidence merged in, the jump to a hash, the approval memory list's redraw, its "Revoke: POST …" line, the guide's steps |
| 6, routines, learning, projects | The read-only line of a routine, a lesson's edit form lost on a refresh, the time a project was read, `formatUSD`, a skill's title |

Plan 3's stand-in for `reasonText` words an unknown code differently. The real one says "Something this page does not know (code)".

---

## PR 1: give every date, amount and count one form

### Task 1: One form for every date

**Requirement:** S1. Dates came in several forms: ISO, `toLocaleString`, `toLocaleTimeString`, and relative with no exact time. One file now writes them all. `one-form.test.ts` reads the sources and refuses a second copy; later tasks add a rule each.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/approval-help.ts`
- Modify: `web/src/approval-memory.ts`
- Modify: `web/src/autorefresh.ts`
- Modify: `web/src/chat.ts`
- Modify: `web/src/controls.ts`
- Modify: `web/src/cron-preview.ts`
- Modify: `web/src/duration.ts`
- Modify: `web/src/flow.ts`
- Create: `web/src/format.ts`
- Modify: `web/src/lessons.ts`
- Modify: `web/src/rail.ts`
- Modify: `web/src/render.ts`
- Modify: `web/src/room-capabilities.ts`
- Modify: `web/src/room-lessons.ts`
- Modify: `web/src/rooms-table.ts`
- Modify: `web/src/routine-editor.ts`
- Modify: `web/src/routines.ts`
- Modify: `web/src/settings-api.ts`
- Modify: `web/src/settings.ts`
- Modify: `web/src/skill-recs.ts`
- Modify: `web/src/skills.ts`
- Modify: `web/src/strip.ts`
- Modify: `web/src/summary.ts`
- Modify: `web/src/team-panel.ts`
- Test: `web/test/approval-help.test.ts`
- Test: `web/test/approval-memory.test.ts`
- Test: `web/test/class-card.test.ts`
- Test: `web/test/cron-preview.test.ts`
- Test: `web/test/duration.test.ts`
- Create: `web/test/format.test.ts`
- Test: `web/test/needs.test.ts`
- Create: `web/test/one-form.test.ts`
- Test: `web/test/rail.test.ts`
- Test: `web/test/settings-api.test.ts`

**Interfaces:**

- Consumes: `duration.ts` `ago`, `span`.
- Produces: `format.ts`: `timeText(iso, now?)`, `absoluteTime(iso, now?)`, and the additions `clockTime`, `dayText`, `utcTime`, `clockEl`, `timeEl`. `settings-api.ts` still re-exports `timeText`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/approval-help.test.ts b/web/test/approval-help.test.ts
index bce185d7..ddb0632a 100644
--- a/web/test/approval-help.test.ts
+++ b/web/test/approval-help.test.ts
@@ -27,7 +27,7 @@ describe("deadlineText", () => {
     expect(deadlineText(new Date(now + 20_000).toISOString(), now)).toContain("(in 20 s)");
   });
   it("shows the date of another day's deadline", () => {
-    expect(deadlineText(at(9, 5, 29).toISOString(), now)).toContain("Decide by 2026-10-29 09:05 (in 23 h 5 min)");
+    expect(deadlineText(at(9, 5, 29).toISOString(), now)).toContain("Decide by 29 Oct, 09:05 (in 23 h 5 min)");
   });
   it("says when it has passed, and when there is none", () => {
     expect(deadlineText(at(9, 50).toISOString(), now)).toBe(`The deadline has passed (09:50); ${EXPIRY}.`);
diff --git a/web/test/approval-memory.test.ts b/web/test/approval-memory.test.ts
index ee7526c1..0ca4f2bc 100644
--- a/web/test/approval-memory.test.ts
+++ b/web/test/approval-memory.test.ts
@@ -1,6 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { afterEach, describe, expect, it, vi } from "vitest";
+import { absoluteTime } from "../src/format";
 import { actionsFor, fetchGrants, type Grant, history, mountApprovalMemory, moveGrant, predicate, type Proposal,
   proposalView, ruleFromQuery } from "../src/approval-memory";
 
@@ -162,7 +163,7 @@ describe("approval memory", () => {
       revoke: "POST /api/approval-memory/grants/<id>/revoke, once saved", mergeOnce: "approve the pull request's head on GitHub" };
     const view = proposalView(p);
     const t = view.textContent!;
-    const expectedDate = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" }).format(new Date("2027-02-06T00:00:00Z"));
+    const expectedDate = absoluteTime("2027-02-06T00:00:00Z");
     expect(view.querySelector("time")?.getAttribute("datetime")).toBe("2027-02-06T00:00:00Z");
     for (const want of ["every caught file matches docs/a\\.md", "Future pull requests it would match", "a future pull request of smana/x",
       "the breaker and the daily caps", `Expires ${expectedDate}`, "/revoke, once saved", "Merge once instead: approve"]) expect(t).toContain(want);
diff --git a/web/test/class-card.test.ts b/web/test/class-card.test.ts
index a4df79f5..51dd3a3b 100644
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -3,6 +3,7 @@
 import { blockerLine } from "../src/promote-blockers";
 import { describe, expect, it, vi } from "vitest";
 import { classCard, evidenceBar, READING, showProposal } from "../src/class-card";
+import { absoluteTime } from "../src/format";
 import { boundPage } from "./bound-fixture";
 import type { Evidence, RepositoryPage } from "../src/settings";
 
@@ -153,7 +154,7 @@ describe("a class card", () => {
     expect(c.querySelector(".class-promotions time")?.getAttribute("datetime")).toBe("2026-11-09");
     const until = c.querySelector(".class-exceptions time")!;
     expect(c.querySelector(".class-exceptions")?.textContent).toContain(` until ${until.textContent}.`);
-    expect(until.textContent).toBe(new Date("2026-12-08T09:00:00Z").toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" }));
+    expect(until.textContent).toBe(absoluteTime("2026-12-08T09:00:00Z"));
     expect(classCard(p.report.classes[0], { ...ctx(p), now: () => Date.parse("2027-01-01T00:00:00Z") }).querySelector(".class-exceptions")?.textContent)
       .toContain(", expired 23 d ago.");
     p.promotions[0] = { ...p.promotions[0], threshold: 12, exceptionId: "e1" };
@@ -404,7 +405,7 @@ describe("a class card", () => {
     const last = classCard(p.report.classes[0], { ...ctx(p), now }).querySelector(".class-last")!;
     expect(last.textContent).toBe("Last decision: would merge (clean), 3 h ago");
     expect(last.querySelector("time")?.getAttribute("datetime")).toBe("2026-11-10T00:00:00Z");
-    expect(last.querySelector("time")?.title).toBe(new Date("2026-11-10T00:00:00Z").toLocaleString());
+    expect(last.querySelector("time")?.title).toBe(absoluteTime("2026-11-10T00:00:00Z"));
     for (const [at, words] of [["2026-11-10T02:59:30Z", "just now"], ["2026-11-10T02:15:00Z", "45 min ago"], ["2026-11-09T03:00:00Z", "1 d ago"], ["2026-11-01T00:00:00Z", "9 d ago"], ["not a time", "not a time"]]) {
       p.report.repositoryStatus.status.classes![0].lastDecisionAt = at;
       expect(classCard(p.report.classes[0], { ...ctx(p), now }).querySelector(".class-last time")?.textContent).toBe(words);
diff --git a/web/test/cron-preview.test.ts b/web/test/cron-preview.test.ts
index 02bd7931..ab0dc5d6 100644
--- a/web/test/cron-preview.test.ts
+++ b/web/test/cron-preview.test.ts
@@ -3,8 +3,6 @@
 import { describe, expect, it } from "vitest";
 import {
   CRON_PRESETS,
-  formatLocalDateTimeDate,
-  formatUTCDateTime,
   nextRuns,
   parseCron,
   presetForCron,
@@ -111,10 +109,4 @@ describe("nextRuns", () => {
     ]);
     expect(() => nextRuns("0 0 31 2 *", new Date("2026-11-27T00:00:00Z"), 3)).toThrow();
   });
-
-  it("formats UTC and local date times non-empty", () => {
-    const d = new Date("2026-11-30T03:00:00.000Z");
-    expect(formatUTCDateTime(d)).toContain("UTC");
-    expect(formatLocalDateTimeDate(d).length).toBeGreaterThan(4);
-  });
 });
diff --git a/web/test/duration.test.ts b/web/test/duration.test.ts
index 94eae763..ef93d0a1 100644
--- a/web/test/duration.test.ts
+++ b/web/test/duration.test.ts
@@ -2,7 +2,8 @@ import { describe, expect, it } from "vitest";
 import table from "../../internal/roomview/testdata/durations.json";
 import { readFileSync } from "node:fs";
 import { join } from "node:path";
-import { ago, span, timeEl } from "../src/duration";
+import { ago, span } from "../src/duration";
+import { timeEl } from "../src/format";
 
 describe("duration", () => {
   it.each(table)("$ms ms", ({ ms, span: s, ago: a }) => {
diff --git a/web/test/format.test.ts b/web/test/format.test.ts
new file mode 100644
index 00000000..fee061f9
--- /dev/null
+++ b/web/test/format.test.ts
@@ -0,0 +1,42 @@
+import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import { absoluteTime, clockEl, clockTime, dayText, timeText, utcTime } from "../src/format";
+
+const now = Date.parse("2026-12-24T12:00:00Z");
+
+describe.each([["UTC", "25 Dec, 07:15", "25 Dec"], ["Europe/Paris", "25 Dec, 08:15", "25 Dec"], ["Pacific/Auckland", "25 Dec, 20:15", "25 Dec"]])("a reader in %s", (zone, want, day) => {
+  beforeEach(() => { vi.stubEnv("TZ", zone); });
+  afterEach(() => { vi.unstubAllEnvs(); });
+  it("reads one instant in their own zone, one way", () => {
+    expect(absoluteTime("2026-12-25T07:15:00Z", now)).toBe(want);
+    expect(dayText("2026-12-25T07:15:00Z", now)).toBe(day);
+    expect(want.endsWith(clockTime("2026-12-25T07:15:00Z"))).toBe(true);
+    expect(utcTime("2026-12-25T07:15:00Z", now)).toBe("25 Dec, 07:15 UTC");
+  });
+});
+
+describe("absoluteTime", () => {
+  it("adds the year only when it is not this one", () => {
+    expect(absoluteTime("2025-06-03T12:00:00Z", now)).toMatch(/^3 Jun 2025, \d\d:\d\d$/);
+    expect(absoluteTime("2026-06-03T12:00:00Z", now)).toMatch(/^3 Jun, \d\d:\d\d$/);
+  });
+  it("shows what is not a date as sent", () => {
+    for (const f of [absoluteTime, dayText, utcTime]) expect(f("soon", now)).toBe("soon");
+    expect(clockTime("soon")).toBe("soon");
+  });
+});
+
+describe("timeText", () => {
+  it.each([
+    ["2026-12-24T11:59:30Z", "just now"], ["2026-12-24T09:00:00Z", "3 h ago"], ["2026-12-15T12:00:00Z", "9 d ago"], ["soon", "soon"],
+  ])("%s reads %s", (iso, want) => {
+    const t = timeText(iso, now);
+    expect([t.tagName, t.dateTime, t.textContent, t.title]).toEqual(["TIME", iso, want, iso === "soon" ? "" : absoluteTime(iso, now)]);
+  });
+  it("is absolute for a future instant", () => expect(timeText("2026-12-25T07:15:00Z", now).textContent).toBe(absoluteTime("2026-12-25T07:15:00Z", now)));
+});
+
+it("a message's clock carries its day for hover and assistive technology", () => {
+  const t = clockEl("2026-12-23T07:15:00Z", now);
+  expect(t.textContent).toMatch(/^\d\d:15$/);
+  expect([t.title, t.getAttribute("aria-label")]).toEqual(Array(2).fill(absoluteTime("2026-12-23T07:15:00Z", now)));
+});
diff --git a/web/test/needs.test.ts b/web/test/needs.test.ts
index 102f7e10..8054d7f7 100644
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -368,8 +368,8 @@ describe("approval cards", () => {
         .querySelector(".approval-meta")!.textContent;
       const today = new Date(2026, 9, 1, 10, 30);
       const tomorrow = new Date(2026, 9, 2, 10, 30);
-      expect(meta(today)).toBe(`forge.pr · expires ${today.toLocaleTimeString()}`);
-      expect(meta(tomorrow)).toBe(`forge.pr · expires ${tomorrow.toLocaleString()}`);
+      expect(meta(today)).toBe(`forge.pr · expires 10:30`);
+      expect(meta(tomorrow)).toBe(`forge.pr · expires 2 Oct, 10:30`);
     } finally {
       vi.useRealTimers();
     }
@@ -447,7 +447,7 @@ describe("the approval card's guidance", () => {
     try {
       vi.setSystemTime(new Date(2026, 10, 5, 23, 57, 0));
       const soon = new Date(2026, 10, 6, 0, 2, 5).toISOString();
-      expect(mk("forge.pr", you, { expiresAt: soon }).root.querySelector(".approval-deadline")?.textContent).toMatch(/^Decide by 2026-11-06 00:02 \(in 5 min\); if nobody decides: the request expires/);
+      expect(mk("forge.pr", you, { expiresAt: soon }).root.querySelector(".approval-deadline")?.textContent).toMatch(/^Decide by 6 Nov, 00:02 \(in 5 min\); if nobody decides: the request expires/);
     } finally {
       vi.useRealTimers();
     }
diff --git a/web/test/one-form.test.ts b/web/test/one-form.test.ts
new file mode 100644
index 00000000..81fc86e4
--- /dev/null
+++ b/web/test/one-form.test.ts
@@ -0,0 +1,18 @@
+import { readdirSync, readFileSync } from "node:fs";
+import { join } from "node:path";
+import { describe, expect, it } from "vitest";
+
+const src = join(__dirname, "../src");
+const files = readdirSync(src).filter((f) => f.endsWith(".ts"));
+
+// Each shared part has one file. A second copy is how one date came to read five ways.
+const rules: [what: string, pattern: RegExp, home: string[]][] = [
+  ["a date formatted by hand", /toLocale(Date|Time)String\(|toLocaleString\(\)|Intl\.DateTimeFormat/, ["format.ts"]],
+];
+
+describe("one form for one thing", () => {
+  it.each(rules)("%s", (_, pattern, home) => {
+    const found = files.filter((f) => !home.includes(f) && pattern.test(readFileSync(join(src, f), "utf8")));
+    expect(found).toEqual([]);
+  });
+});
diff --git a/web/test/rail.test.ts b/web/test/rail.test.ts
index fcded608..ca2210dd 100644
--- a/web/test/rail.test.ts
+++ b/web/test/rail.test.ts
@@ -2,6 +2,7 @@ import { readFileSync } from "node:fs";
 import { join } from "node:path";
 import { describe, expect, it, vi } from "vitest";
 import type { RoomEvent } from "../src/conn";
+import { absoluteTime } from "../src/format";
 import { mountRail } from "../src/rail";
 import type { Flow, FlowNode } from "../src/summary";
 
@@ -305,7 +306,7 @@ describe("rail", () => {
     expect(c.textContent).toBe(hovered);
     expect(b.getAttribute("aria-describedby")).toBe(c.id);
     const text = c.textContent!;
-    expect(text).toContain("2026-11-03");
+    expect(text).toContain(`start ${absoluteTime("2026-11-03T10:00:00Z")}`);
     expect(text).toContain("5 ok · 2 failed");
     expect(text).toContain("tests red");
     expect(text).toContain("fixed the parser");
@@ -330,7 +331,7 @@ describe("rail", () => {
     expect(nodeOf(rail, "a").querySelector(".rail-detail")!.textContent).toBe("6 min · $0.23");
     const t = nodeOf(rail, "a").querySelector<HTMLTimeElement>(".rail-detail time")!;
     expect(t.dateTime).toBe("2026-11-03T10:00:00.000Z");
-    expect(t.title).toBe(new Date("2026-11-03T10:00:00Z").toLocaleString());
+    expect(t.title).toBe(absoluteTime("2026-11-03T10:00:00Z"));
     expect(models("a")).toEqual({ served: ["glm-5.3"], asked: "agent-default" });
     expect(models("b")).toEqual({ served: ["glm-5.3"], asked: undefined });
     expect(models("c")).toEqual({ served: ["glm-5.3", "claude-haiku-4.5"], asked: "agent-default" });
diff --git a/web/test/settings-api.test.ts b/web/test/settings-api.test.ts
index a80f116e..2d5b7052 100644
--- a/web/test/settings-api.test.ts
+++ b/web/test/settings-api.test.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { describe, expect, it } from "vitest";
-import { conditionWords, differences, explain, explainRefusal, fileLine, moveLine, policyState, Refusal, timeText } from "../src/settings-api";
+import { conditionWords, differences, explain, explainRefusal, fileLine, moveLine, policyState, Refusal } from "../src/settings-api";
 import type { Condition, Report } from "../src/settings";
 
 const report = (over: Partial<Report> = {}, conds?: Condition[], authority = "central"): Report => ({
@@ -91,19 +91,6 @@ describe("differences", () => {
   for (const [m, n] of cases) it(`${m} -> ${n}`, () => expect(differences(m)).toBe(n));
 });
 
-describe("timeText", () => {
-  const now = Date.parse("2026-11-10T12:00:00Z");
-  const cases: [string, string][] = [
-    ["2026-11-10T11:59:30Z", "just now"], ["2026-11-10T11:15:00Z", "45 min ago"], ["2026-11-10T09:00:00Z", "3 h ago"],
-    ["2026-11-09T12:00:00Z", "1 d ago"], ["2026-11-01T12:00:00Z", "9 d ago"], ["soon", "soon"],
-    ["2026-12-08T09:00:00Z", new Date("2026-12-08T09:00:00Z").toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" })],
-  ];
-  for (const [iso, want] of cases) it(`${iso} reads ${want}`, () => {
-    const t = timeText(iso, now);
-    expect([t.tagName, t.dateTime, t.textContent]).toEqual(["TIME", iso, want]);
-  });
-});
-
 describe("a refusal in words", () => {
   it("says what an unchecked refusal needs", () => {
     expect(explainRefusal(new Refusal("not_eligible", ["Unchecked"]))).toContain("Add a signal");
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/approval-help.test.ts test/approval-memory.test.ts test/class-card.test.ts test/cron-preview.test.ts test/duration.test.ts test/format.test.ts test/needs.test.ts test/one-form.test.ts test/rail.test.ts test/settings-api.test.ts)
```

Expected:

```text
FAIL  test/approval-help.test.ts > deadlineText > shows the date of another day's deadline
FAIL  test/approval-memory.test.ts  (its new import does not exist yet)
FAIL  test/class-card.test.ts  (its new import does not exist yet)
FAIL  test/duration.test.ts  (its new import does not exist yet)
FAIL  test/format.test.ts  (its new import does not exist yet)
... and 4 more
Tests 4 failed | 125 passed (129)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index da8d4b38..76c48dc7 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -516,14 +516,19 @@ an agent runs, and the newest room event is younger than `QUIET_AFTER_MS` (2 min
 Under `prefers-reduced-motion: reduce` none of these move: the dot is static and only the ages
 tick.
 
-### Durations
-One rule, one helper per language: `web/src/duration.ts` (`span`, `ago`, `timeEl`) and
+### Dates and durations
+A date has one absolute form, in the reader's zone: `25 Dec, 08:15`, with the year when it is not this
+one (`absoluteTime`, `web/src/format.ts`). `timeText` is what a page shows: a past instant is relative
+with the absolute form on hover, a future one absolute. No other file formats a date
+(`web/test/one-form.test.ts`).
+
+Durations have one helper per language: `web/src/duration.ts` (`span`, `ago`) and
 `internal/summary/duration.go` (`Span`, `Ago`, which `internal/roomview` wraps), both tested
 against `internal/roomview/testdata/durations.json`.
 A span is the two largest units, a zero second unit left out: `40 s`, `12 min`, `5 h 47 min`,
 `37 d 17 h`. A past instant is its largest unit plus `ago` (`12 min ago`, `37 d ago`), and
-`just now` under a minute. On the web the words sit in a `<time datetime>` with the exact local
-time on hover. Never a third formatter. A span under a second is left out, not "0 s": a step's
+`just now` under a minute. On the web the words sit in a `<time datetime>` with the absolute
+form on hover (`timeEl`). Never a third formatter. A span under a second is left out, not "0 s": a step's
 line, the live tail's age and a sandbox check's time (`evidence.ts`) say none.
 
 ## Do's and Don'ts
diff --git a/web/src/approval-help.ts b/web/src/approval-help.ts
index 2c44f105..a495c237 100644
--- a/web/src/approval-help.ts
+++ b/web/src/approval-help.ts
@@ -6,6 +6,7 @@
 // is ever the reason. An unknown code reads as the generic rule.
 
 import { span } from "./duration";
+import { absoluteTime, clockTime as clock } from "./format";
 
 export interface Rule { intent: string; why: string; approve: string; deny: string }
 
@@ -59,9 +60,6 @@ const GENERIC: Rule = {
 
 export const ruleFor = (cls: string): Rule => (Object.hasOwn(RULES, cls) ? RULES[cls] : GENERIC);
 
-const pad = (n: number) => String(n).padStart(2, "0");
-const clock = (d: Date) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;
-
 export const EXPIRY = "the request expires and the agent is told no";
 
 // deadlineText: "decide by HH:MM (in N min); if nobody decides: …". Another day's deadline
@@ -71,8 +69,8 @@ export function deadlineText(expiresAt: string, now: number = Date.now()): strin
   if (!expiresAt || isNaN(due.getTime()) || due.getFullYear() < 2000) return "No deadline.";
   const left = due.getTime() - now;
   if (left <= 0) return `The deadline has passed (${clock(due)}); ${EXPIRY}.`;
-  const day = due.toDateString() === new Date(now).toDateString() ? "" : `${due.getFullYear()}-${pad(due.getMonth() + 1)}-${pad(due.getDate())} `;
-  return `Decide by ${day}${clock(due)} (in ${span(left)}); if nobody decides: ${EXPIRY}.`;
+  const at = due.toDateString() === new Date(now).toDateString() ? clock(due) : absoluteTime(expiresAt, now);
+  return `Decide by ${at} (in ${span(left)}); if nobody decides: ${EXPIRY}.`;
 }
 
 // expiredAt: the deadline's local HH:MM once `now` is at or past it; undefined before, or with no
diff --git a/web/src/approval-memory.ts b/web/src/approval-memory.ts
index b9147344..1d7c2cd9 100644
--- a/web/src/approval-memory.ts
+++ b/web/src/approval-memory.ts
@@ -8,6 +8,7 @@
 
 import { api } from "./api";
 import { button, el } from "./controls";
+import { timeText } from "./format";
 
 // Grant is one grant as GET /api/approval-memory/grants lists it.
 export interface Grant {
@@ -177,32 +178,12 @@ export function ruleFromQuery(search: string): Partial<RuleRequest> {
     pullRequest: Number.isInteger(pr) && pr > 0 ? pr : 0, caughtFiles: q.getAll("file") };
 }
 
-const dateFmt = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" });
-const dateTimeFmt = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
-
-function day(iso?: string): string {
-  if (!iso) return "never";
-  const ms = Date.parse(iso);
-  return isNaN(ms) ? iso.slice(0, 10) : dateFmt.format(new Date(ms));
-}
-
-function dateNode(iso?: string): string | HTMLTimeElement {
-  if (!iso) return "never";
-  const t = el("time", { dateTime: iso, textContent: day(iso) });
-  const ms = Date.parse(iso);
-  if (!isNaN(ms)) t.title = new Date(ms).toLocaleString();
-  return t;
-}
-
 function eventLine(e: GrantEvent): HTMLLIElement {
   const on = e.pr ? ` on #${e.pr}` : "";
   const head = e.head ? ` at ${e.head.slice(0, 7)}` : "";
   const why = e.reason ? `: ${e.reason}` : "";
   const li = el("li");
-  const ms = Date.parse(e.at);
-  const when = el("time", { dateTime: e.at, textContent: isNaN(ms) ? e.at.slice(0, 16).replace("T", " ") : dateTimeFmt.format(new Date(ms)) });
-  if (!isNaN(ms)) when.title = new Date(ms).toLocaleString();
-  li.append(when, ` ${e.event} (v${e.version}) by ${e.actor}${on}${head}${why}`);
+  li.append(timeText(e.at), ` ${e.event} (v${e.version}) by ${e.actor}${on}${head}${why}`);
   return li;
 }
 
@@ -255,7 +236,7 @@ function row(g: Grant, act: (g: Grant, action: string) => Promise<void>, get: ty
   head.append(title, " ", pill, " ", idCode);
 
   const facts = el("div", { className: "grant-facts" });
-  facts.append(`from #${g.originPR} by ${g.createdBy} \u00b7 expires `, dateNode(g.expiresAt), " \u00b7 last used ", dateNode(g.lastUsedAt));
+  facts.append(`from #${g.originPR} by ${g.createdBy} \u00b7 expires `, timeText(g.expiresAt), " \u00b7 last used ", g.lastUsedAt ? timeText(g.lastUsedAt) : "never");
   if (g.lastUsedPR) facts.append(` on #${g.lastUsedPR}`);
 
   const actions = el("div", { className: "grant-actions" });
@@ -349,7 +330,7 @@ export function proposalView(p: Proposal): HTMLElement {
   outside.append(...p.outside.map((o) => el("li", { textContent: o })));
   const pred = p.predicate;
   const expiry = el("p");
-  expiry.append("Expires ", dateNode(p.expiresAt), `. Revoke: ${p.revoke}.`);
+  expiry.append("Expires ", timeText(p.expiresAt), `. Revoke: ${p.revoke}.`);
   box.append(el("h3", { textContent: p.grant ? `Rule saved: ${p.grant.id.slice(0, 8)}` : "The rule, before it is saved" }),
     el("p", { className: "grant-predicate", textContent:
       `${pred.repository} · ${pred.class} · every caught file matches ${pred.files.join(" | ")}${pred.diffShape ? `, diff shape ${pred.diffShape}` : ""} · policy ${pred.policyHash}` }),
diff --git a/web/src/autorefresh.ts b/web/src/autorefresh.ts
index 36dcc7a2..3c70c6ea 100644
--- a/web/src/autorefresh.ts
+++ b/web/src/autorefresh.ts
@@ -6,6 +6,7 @@
 // A background tab slows to HIDDEN_SECONDS rather than stopping, so its title's needs-you count
 // still moves; shown again, an overdue refresh runs at once.
 
+import { clockTime } from "./format";
 import { icon } from "./icons";
 
 export const REFRESH_STORAGE_KEY = "maku:list-refresh";
@@ -58,7 +59,7 @@ export function mountAutoRefresh(host: HTMLElement, refresh: () => Promise<boole
   const clock = o.clock ?? realClock;
   const doc = o.doc ?? document;
   const store = o.store ?? localStorage;
-  const time = o.time ?? ((ms: number) => new Date(ms).toLocaleTimeString());
+  const time = o.time ?? clockTime;
 
   const box = document.createElement("span");
   box.className = "refresh";
diff --git a/web/src/chat.ts b/web/src/chat.ts
index 96f2e9d2..cf101f8e 100644
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -17,6 +17,7 @@ import { glyph, glyphFor, type GlyphName } from "./glyphs";
 import { icon, type IconName } from "./icons";
 import { maxRows } from "./limits";
 import { span } from "./duration";
+import { clockEl } from "./format";
 import type { Pulse } from "./liveness";
 import type { Latest } from "./room-state";
 import { screenshotCard, shotFromPayload, type Shot } from "./shots";
@@ -154,12 +155,6 @@ export function rememberAction(ev: RoomEvent, roomID: string, ctx?: RememberCont
 // A class name from a payload value: letters, digits, _ and - only.
 const cls = (v: unknown) => String(v ?? "").replace(/[^A-Za-z0-9_-]/g, "");
 
-function time(ts: string): HTMLElement {
-  const t = el("time", "t-time", new Date(ts).toLocaleTimeString());
-  t.setAttribute("datetime", ts);
-  return t;
-}
-
 function redacted(ev: RoomEvent): HTMLElement | null {
   return ev.redactions?.length ? el("div", "redacted", `redacted: ${ev.redactions.join(", ")}`) : null;
 }
@@ -240,7 +235,7 @@ function bubble(ev: RoomEvent, clips: Clips, you?: string): HTMLElement {
   if (p.kind === "review_verdict" && p.verdict) {
     head.append(el("span", `chip verdict-${cls(p.verdict)}`, `verdict: ${p.verdict}`));
   }
-  head.append(time(ev.ts));
+  head.append(clockEl(ev.ts));
   const body = el("div", "bubble");
   const text = markdown(String(p.text ?? ""));
   body.append(text);
@@ -335,7 +330,7 @@ function toolRow(c: Call): HTMLElement {
   // person made, earns a badge.
   for (const dec of c.decisions) if (by || dec.payload?.decision !== "allow") sum.append(polBadge(dec));
   if (by) sum.append(el("span", "pol pol-by", `decided by ${cls(by)}`));
-  sum.append(time((c.result ?? c.call ?? c.decisions[0])!.ts));
+  sum.append(clockEl((c.result ?? c.call ?? c.decisions[0])!.ts));
 
   const body = el("div", "t-body");
   if (command !== undefined) body.append(el("pre", "t-command", command));
@@ -437,7 +432,7 @@ function marker(ev: RoomEvent): HTMLElement {
     default:
       text = [kind, ...Object.entries(p).filter(([k]) => k !== "kind").map(([k, v]) => `${k}=${typeof v === "object" ? JSON.stringify(v) : v}`)].join(" · ");
   }
-  row.append(el("span", "dot"), el("span", "mark-text", text), time(ev.ts));
+  row.append(el("span", "dot"), el("span", "mark-text", text), clockEl(ev.ts));
   return row;
 }
 
@@ -465,7 +460,7 @@ function sysline(ev: RoomEvent): HTMLElement {
   }
   const row = el("div", "sys", text);
   row.dataset.seq = String(ev.seq);
-  row.append(time(ev.ts));
+  row.append(clockEl(ev.ts));
   return row;
 }
 
@@ -493,7 +488,7 @@ export function skillLine(p: any): string {
 function skillNote(ev: RoomEvent): HTMLElement {
   const row = el("div", `sys sys-skill mk-${cls(ev.payload?.kind)}`, skillLine(ev.payload));
   row.dataset.seq = String(ev.seq);
-  row.append(time(ev.ts));
+  row.append(clockEl(ev.ts));
   return row;
 }
 
@@ -504,7 +499,7 @@ function handoff(ev: RoomEvent): HTMLElement {
   const box = el("div", "handoff");
   box.dataset.seq = String(ev.seq);
   const line = el("div", "sys", `${handoffHead(p)}${p.branch ? " · " + p.branch : ""}`);
-  line.append(time(ev.ts));
+  line.append(clockEl(ev.ts));
   box.append(line, markdown(String(p.summary ?? "")));
   return box;
 }
diff --git a/web/src/controls.ts b/web/src/controls.ts
index 21f8a98d..f1a2a9ef 100644
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -1,6 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import type { Frame, RoomEvent, Snapshot } from "./conn";
+import { absoluteTime, clockTime } from "./format";
 import { icon } from "./icons";
 import type { RoomState } from "./room-state";
 import type { Summary } from "./summary";
@@ -152,7 +153,7 @@ export function approvalCard(a: { class: string; runId?: string; callId: string;
   const li = el(tag, { className: "approval" });
   const due = new Date(a.expiresAt);
   // Today's deadline shows its time; another day's, its date too (R11).
-  const when = isNaN(due.getTime()) ? "?" : due.toDateString() === new Date().toDateString() ? due.toLocaleTimeString() : due.toLocaleString();
+  const when = isNaN(due.getTime()) ? "?" : due.toDateString() === new Date().toDateString() ? clockTime(due) : absoluteTime(a.expiresAt);
   const command = (a.action as { command?: unknown } | null)?.command;
   const json = el("details", { className: "approval-json" });
   json.append(el("summary", { textContent: "action" }), el("pre", { textContent: JSON.stringify(a.action ?? null, null, 2) }));
diff --git a/web/src/cron-preview.ts b/web/src/cron-preview.ts
index 94edfe6e..0153bd20 100644
--- a/web/src/cron-preview.ts
+++ b/web/src/cron-preview.ts
@@ -174,11 +174,3 @@ export function nextRuns(expr: string, now: Date = new Date(), count = 3): Date[
   }
   return out;
 }
-
-export function formatUTCDateTime(d: Date): string {
-  return `${new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short", timeZone: "UTC" }).format(d)} UTC`;
-}
-
-export function formatLocalDateTimeDate(d: Date): string {
-  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(d);
-}
diff --git a/web/src/duration.ts b/web/src/duration.ts
index 6fea0724..34858a6f 100644
--- a/web/src/duration.ts
+++ b/web/src/duration.ts
@@ -26,17 +26,3 @@ export function ago(ms: number): string {
   const [a, au] = parts(ms);
   return `${a} ${au} ago`;
 }
-
-// timeEl is a duration as a <time>: its words ("span" or "ago"), the instant it counts from as
-// datetime and, on hover, as the locale's date and time. An unreadable instant is left off.
-export function timeEl(ms: number, at: string, form: "span" | "ago"): HTMLTimeElement {
-  const t = document.createElement("time");
-  t.className = "dur"; // one line: app.css keeps "37 d ago" whole
-  t.textContent = form === "span" ? span(ms) : ago(ms);
-  const d = new Date(at);
-  if (!isNaN(d.getTime())) {
-    t.dateTime = d.toISOString();
-    t.title = d.toLocaleString();
-  }
-  return t;
-}
diff --git a/web/src/flow.ts b/web/src/flow.ts
index 3603609f..8109b956 100644
--- a/web/src/flow.ts
+++ b/web/src/flow.ts
@@ -4,7 +4,8 @@
 // the plan steps still to come. Role, persona, outcome and model are the log's text: each is
 // matched against a fixed table with a fallback, never rendered into a class name.
 
-import { span, timeEl } from "./duration";
+import { span } from "./duration";
+import { timeEl } from "./format";
 import type { Flow, FlowNode, PartRun, SplitPart } from "./summary";
 
 export type Tone = "judge" | "writer";
diff --git a/web/src/format.ts b/web/src/format.ts
new file mode 100644
index 00000000..4f53f191
--- /dev/null
+++ b/web/src/format.ts
@@ -0,0 +1,74 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The one form of a date, of money and of a count. Every page goes through here, so one instant or
+// amount never reads two ways (web/test/one-form.test.ts refuses a second copy).
+//   absoluteTime  "25 Dec, 08:15" in the reader's zone; "25 Dec 2025, 08:15" in another year
+//   timeText      "3 h ago" with the absolute form on hover; a future instant is absolute at once
+// A value that is not a date is shown as it was sent.
+
+import { ago, span } from "./duration";
+
+const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
+const pad = (n: number) => String(n).padStart(2, "0");
+
+// clockTime is the reader's "08:15".
+export function clockTime(at: Date | number | string): string {
+  const d = new Date(at);
+  return isNaN(d.getTime()) ? String(at) : `${pad(d.getHours())}:${pad(d.getMinutes())}`;
+}
+
+// dayText is the reader's "25 Dec", with the year when it is not now's.
+export function dayText(iso: string, now: number = Date.now()): string {
+  const d = new Date(iso);
+  if (isNaN(d.getTime())) return iso;
+  const year = d.getFullYear() === new Date(now).getFullYear() ? "" : ` ${d.getFullYear()}`;
+  return `${d.getDate()} ${MONTHS[d.getMonth()]}${year}`;
+}
+
+export function absoluteTime(iso: string, now: number = Date.now()): string {
+  return isNaN(Date.parse(iso)) ? iso : `${dayText(iso, now)}, ${clockTime(iso)}`;
+}
+
+// utcTime is absoluteTime in UTC, marked so: what a schedule written in UTC means.
+export function utcTime(iso: string, now: number = Date.now()): string {
+  const d = new Date(iso);
+  if (isNaN(d.getTime())) return iso;
+  const year = d.getUTCFullYear() === new Date(now).getUTCFullYear() ? "" : ` ${d.getUTCFullYear()}`;
+  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]}${year}, ${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())} UTC`;
+}
+
+function timeNode(iso: string, words: string, now: number): HTMLTimeElement {
+  const t = document.createElement("time");
+  t.dateTime = iso;
+  t.textContent = words;
+  if (!isNaN(Date.parse(iso))) t.title = absoluteTime(iso, now);
+  return t;
+}
+
+export function timeText(iso: string, now: number = Date.now()): HTMLTimeElement {
+  const at = Date.parse(iso);
+  return timeNode(iso, isNaN(at) || at > now + 60_000 ? absoluteTime(iso, now) : ago(now - at), now);
+}
+
+// clockEl is a message's "08:15", the day on hover and for assistive technology: the log's day
+// separators carry the date for everyone else.
+export function clockEl(iso: string, now: number = Date.now()): HTMLTimeElement {
+  const t = timeNode(iso, clockTime(iso), now);
+  t.className = "t-time";
+  if (t.title) t.setAttribute("aria-label", t.title);
+  return t;
+}
+
+// timeEl is a duration as a <time>: its words ("span" or "ago"), the instant it counts from as
+// datetime and, on hover, in the absolute form. An unreadable instant is left off.
+export function timeEl(ms: number, at: string, form: "span" | "ago"): HTMLTimeElement {
+  const t = document.createElement("time");
+  t.className = "dur"; // one line: app.css keeps "37 d ago" whole
+  t.textContent = form === "span" ? span(ms) : ago(ms);
+  const d = new Date(at);
+  if (!isNaN(d.getTime())) {
+    t.dateTime = d.toISOString();
+    t.title = absoluteTime(at);
+  }
+  return t;
+}
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index 09356200..3e1c33c1 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -17,22 +17,15 @@ import {
   type Lesson,
   type LessonsResponse,
 } from "./lessons-api";
+import { timeText } from "./format";
 import { cachedCapabilities, fetchInstall } from "./install-banner";
 import { ensureSkipLink, mountPrimaryNav, mountSystemLink } from "./settingslink";
 import { learningErrorCard, renderSkillsTab } from "./skills";
-import { when } from "./summary";
 import { mountThemeButton, type ThemeController } from "./theme";
 import { canonicalRepository, uniqueRepositories } from "./repository";
 
 const LESSON_STATES = ["all", "active", "stopped", "suspended", "dormant", "codified", "dismissed"];
 
-function timeNode(iso: string): HTMLTimeElement {
-  const t = document.createElement("time");
-  t.setAttribute("datetime", iso);
-  t.textContent = when(iso);
-  return t;
-}
-
 function safeSourceNode(source: string): Node {
   if (!source) return document.createTextNode("Web UI or CLI");
   if (source.startsWith("/r/")) {
@@ -458,10 +451,10 @@ export async function mountLessonsPage(
       metaItem("Taught by", lesson.taughtBy),
       metaItem("Source", safeSourceNode(lesson.source)),
       metaItem("Times used", String(lesson.recallCount)),
-      metaItem("Last used", lesson.lastRecalledAt ? timeNode(lesson.lastRecalledAt) : "Never"),
+      metaItem("Last used", lesson.lastRecalledAt ? timeText(lesson.lastRecalledAt) : "Never"),
       metaItem("Not relevant votes", String(lesson.notRelevantCount)),
-      metaItem("Taught", timeNode(lesson.createdAt)),
-      metaItem("Updated", timeNode(lesson.updatedAt)),
+      metaItem("Taught", timeText(lesson.createdAt)),
+      metaItem("Updated", timeText(lesson.updatedAt)),
     );
 
     card.append(head, body, meta);
diff --git a/web/src/rail.ts b/web/src/rail.ts
index fac2e9b3..00f26929 100644
--- a/web/src/rail.ts
+++ b/web/src/rail.ts
@@ -9,7 +9,7 @@ import { actorName, idTail } from "./chat";
 import { el } from "./controls";
 import { chip, fillDetail, isLive, modelsOf, partRunChip, parts, personaLabel, railSteps, rows, tone, type Row } from "./flow";
 import { glyph, glyphFor } from "./glyphs";
-import { timeEl } from "./duration";
+import { absoluteTime, timeEl } from "./format";
 import type { Flow, FlowNode } from "./summary";
 
 // The merge step's chip: policy.ts mergeMode's mode (the colour key) and label (the words).
@@ -101,16 +101,6 @@ function edge(from: string, to: string, label: string | undefined, ghost: boolea
   return li;
 }
 
-const stampFmt = new Intl.DateTimeFormat("en-CA", {
-  timeZone: "UTC",
-  year: "numeric",
-  month: "2-digit",
-  day: "2-digit",
-  hour: "2-digit",
-  minute: "2-digit",
-  hourCycle: "h23",
-});
-
 const usdFmt = new Intl.NumberFormat("en-US", {
   style: "currency",
   currency: "USD",
@@ -118,13 +108,6 @@ const usdFmt = new Intl.NumberFormat("en-US", {
   maximumFractionDigits: 2,
 });
 
-function stamp(iso: string | undefined): string {
-  const t = iso ? Date.parse(iso) : NaN;
-  if (Number.isNaN(t)) return "";
-  const p = Object.fromEntries(stampFmt.formatToParts(t).map((x) => [x.type, x.value]));
-  return `${p.year}-${p.month}-${p.day} ${p.hour}:${p.minute} UTC`;
-}
-
 function roundMark(n: FlowNode): string {
   const c = chip(n);
   if (c.kind === "ok") return "✓";
@@ -180,8 +163,8 @@ export function mountRail(h: RailHandlers): Rail {
   function fillCard(n: FlowNode): void {
     const t = toolsOf(n);
     const lines: HTMLElement[] = [
-      el("p", { textContent: `start ${stamp(n.startedAt) || "unknown"}` }),
-      el("p", { textContent: n.endedAt ? `end ${stamp(n.endedAt)}` : isLive(n) ? "still running" : "end unknown" }),
+      el("p", { textContent: `start ${n.startedAt ? absoluteTime(n.startedAt) : "unknown"}` }),
+      el("p", { textContent: n.endedAt ? `end ${absoluteTime(n.endedAt)}` : isLive(n) ? "still running" : "end unknown" }),
       el("p", { textContent: `tool calls ${t.ok} ok · ${t.failed} failed` }),
     ];
     const names = [...(n.model ? [`${n.model} (asked)`] : []), ...(n.models ?? []).filter((m) => m !== n.model)];
diff --git a/web/src/render.ts b/web/src/render.ts
index 707253bd..9dabced8 100644
--- a/web/src/render.ts
+++ b/web/src/render.ts
@@ -3,6 +3,7 @@
 import MarkdownIt, { type Token } from "markdown-it";
 import type { RoomEvent } from "./conn";
 import { approvalCard } from "./controls";
+import { absoluteTime } from "./format";
 
 // T10: room text is untrusted. It is parsed once, HTML off, and its tokens become DOM
 // nodes whose text is set as text: no HTML string is built from it, so nothing is
@@ -142,7 +143,7 @@ export function renderEvent(ev: RoomEvent): HTMLElement {
   const row = el("article", `ev ev-${cls(ev.type)}`);
   row.dataset.seq = String(ev.seq);
   const head = el("header", "ev-head",
-    `#${ev.seq} · ${ev.actor.id}${ev.actor.role ? " (" + ev.actor.role + ")" : ""} · ${new Date(ev.ts).toLocaleTimeString()} `);
+    `#${ev.seq} · ${ev.actor.id}${ev.actor.role ? " (" + ev.actor.role + ")" : ""} · ${absoluteTime(ev.ts)} `);
   row.append(head);
   const p = ev.payload ?? {};
   switch (ev.type) {
diff --git a/web/src/room-capabilities.ts b/web/src/room-capabilities.ts
index 5dea252e..117c75f9 100644
--- a/web/src/room-capabilities.ts
+++ b/web/src/room-capabilities.ts
@@ -7,6 +7,7 @@
 
 import { capability, type CapabilityAction, type CapabilityActionItem, type CapabilityGrantView, type CapabilityView } from "./api";
 import { button, el } from "./controls";
+import { timeText } from "./format";
 import type { CapabilityFinding } from "./summary";
 
 export interface CapabilitiesController {
@@ -163,13 +164,15 @@ export function mountCapabilities(
     const details = el("details", { className: "cap-details" });
     details.append(el("summary", { textContent: "Details" }));
     const meta = el("dl", { className: "cap-meta" });
-    const addMeta = (k: string, v: string) => {
-      meta.append(el("dt", { textContent: k }), el("dd", { textContent: v }));
+    const addMeta = (k: string, v: string | Node) => {
+      const dd = el("dd");
+      dd.append(v);
+      meta.append(el("dt", { textContent: k }), dd);
     };
     addMeta("Binding", g.bindingID);
     addMeta("Audience", g.audience);
     addMeta("Scope digest", g.scopeDigest.slice(0, 16));
-    addMeta("Expires", g.expiresAt);
+    addMeta("Expires", timeText(g.expiresAt));
     details.append(meta);
 
     li.append(head, desc);
diff --git a/web/src/room-lessons.ts b/web/src/room-lessons.ts
index 40ba5e4c..62276966 100644
--- a/web/src/room-lessons.ts
+++ b/web/src/room-lessons.ts
@@ -6,8 +6,8 @@
 
 import { SignInRequired } from "./api";
 import { button, el } from "./controls";
+import { timeText } from "./format";
 import { actOnLesson, fetchRoomLessons, type Lesson, type RoomLessonRun, type RoomLessonsResponse } from "./lessons-api";
-import { when } from "./summary";
 
 function safeSourceLink(source: string): Node | null {
   if (!source) return null;
@@ -123,10 +123,7 @@ export function mountRoomLessons(
         meta.append(" · ", src);
       }
       if (lesson.createdAt) {
-        const t = document.createElement("time");
-        t.setAttribute("datetime", lesson.createdAt);
-        t.textContent = when(lesson.createdAt);
-        meta.append(" · ", t);
+        meta.append(" · ", timeText(lesson.createdAt));
       }
 
       const actions = el("div", { className: "room-lesson-actions" });
diff --git a/web/src/rooms-table.ts b/web/src/rooms-table.ts
index f7b99f1d..cd00cdb2 100644
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -3,7 +3,7 @@
 // The rooms table: one row of GET /api/rooms as data, its order and search, and its cells. The
 // Rooms list (view.ts) renders it, and view.ts re-exports the names it exported before the move.
 
-import { timeEl } from "./duration";
+import { timeEl } from "./format";
 import { statusIcon } from "./icons";
 import { needType, needTypeRank } from "./needs";
 import { ago } from "./summary";
diff --git a/web/src/routine-editor.ts b/web/src/routine-editor.ts
index e424f875..3e9e731f 100644
--- a/web/src/routine-editor.ts
+++ b/web/src/routine-editor.ts
@@ -3,12 +3,11 @@
 import { api, SignInRequired } from "./api";
 import {
   CRON_PRESETS,
-  formatLocalDateTimeDate,
-  formatUTCDateTime,
   nextRuns,
   presetForCron,
   validateCron,
 } from "./cron-preview";
+import { absoluteTime, utcTime } from "./format";
 import { fileActions } from "./policy-editor";
 import {
   fetchRoutineCatalog,
@@ -507,7 +506,7 @@ export async function mountRoutineEditor(
         nextList.replaceChildren(
           ...runs.map((d) => {
             const li = el("li");
-            li.append(el("span", formatLocalDateTimeDate(d), "cron-run-local"), el("code", formatUTCDateTime(d), "cron-run-utc"));
+            li.append(el("span", absoluteTime(d.toISOString()), "cron-run-local"), el("code", utcTime(d.toISOString()), "cron-run-utc"));
             return li;
           }),
         );
diff --git a/web/src/routines.ts b/web/src/routines.ts
index 06c35fab..09ae2d7f 100644
--- a/web/src/routines.ts
+++ b/web/src/routines.ts
@@ -3,6 +3,7 @@
 import { api, SignInRequired } from "./api";
 import { renderFetchError } from "./controls";
 import { span } from "./duration";
+import { timeText } from "./format";
 import { mountRoutineCatalog, type CatalogRoutine, type RoutineBreaker } from "./routine-catalog";
 import { mountRoutineDetail } from "./routine-detail";
 import { mountRoutineEditor } from "./routine-editor";
@@ -449,18 +450,9 @@ export function formatStateLabel(state: string): string {
   return state;
 }
 
-export function formatLocalDateTime(iso: string): string {
-  const ms = Date.parse(iso);
-  if (Number.isNaN(ms)) return iso;
-  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(new Date(ms));
-}
-
 export function timeElement(iso: string | null | undefined): HTMLElement | string {
   if (!iso) return "—";
-  const t = el("time", formatLocalDateTime(iso));
-  t.dateTime = iso;
-  t.title = iso;
-  return t;
+  return timeText(iso);
 }
 
 export function formatMergeRate(r: RoutineOverview): string {
diff --git a/web/src/settings-api.ts b/web/src/settings-api.ts
index c4a783b9..774d3ce0 100644
--- a/web/src/settings-api.ts
+++ b/web/src/settings-api.ts
@@ -5,10 +5,12 @@
 // importing the page that draws it.
 
 import { api } from "./api";
-import { ago } from "./duration";
 import { blockerLine } from "./promote-blockers";
 import type { Condition, Evidence, Rate, Report } from "./settings";
 
+// Moved to format.ts; the policy pages still import it from here.
+export { timeText } from "./format";
+
 // Refusal is a refused call: its message is the broker's bounded code, else the status, and
 // blockers are a not_eligible's blocker codes, each bounded the same way.
 export class Refusal extends Error {
@@ -245,17 +247,3 @@ export function fileLine(r: Report): { text: string; prominent: boolean } {
   const why = sync?.reason && Object.hasOwn(unknownWhy, sync.reason) ? unknownWhy[sync.reason] : `${who} has no status yet`;
   return { text: `${F} has not been compared with ${who} yet (${why}).`, prominent: false };
 }
-
-// timeText is iso as a <time>: how long ago in words for a past time, the locale's date for a
-// future one, the locale's date and time on hover; an unreadable value is shown as sent.
-export function timeText(iso: string, now: number = Date.now()): HTMLTimeElement {
-  const t = document.createElement("time");
-  t.dateTime = iso;
-  const at = Date.parse(iso);
-  if (isNaN(at)) { t.textContent = iso; return t; }
-  const d = new Date(at);
-  t.title = d.toLocaleString();
-  if (at > now + 60000) { t.textContent = d.toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" }); return t; }
-  t.textContent = ago(now - at);
-  return t;
-}
diff --git a/web/src/settings.ts b/web/src/settings.ts
index 8ca01e28..95385265 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -1041,17 +1041,6 @@ function pending(r: Report): boolean {
   return pendingCount(r) > 0;
 }
 
-const timelineTimeFmt = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
-
-function formattedDateTime(iso: string): HTMLTimeElement {
-  const t = el("time");
-  t.dateTime = iso;
-  const ms = Date.parse(iso);
-  t.textContent = isNaN(ms) ? iso : timelineTimeFmt.format(new Date(ms));
-  if (!isNaN(ms)) t.title = new Date(ms).toLocaleString();
-  return t;
-}
-
 function verdictSummary(d: Decision): { label: string; tone: StateTone; reason: string } {
   let label: string;
   let tone: StateTone;
@@ -1110,7 +1099,7 @@ async function timelinePage(app: HTMLElement, repository: string, pr: number, ge
       h2.append(
         statePill(v.label, v.tone),
         ` ${d.class}${v.reason ? ` \u2014 ${v.reason}` : ""} \u00b7 `,
-        formattedDateTime(d.at),
+        timeText(d.at),
         " \u00b7 ",
         headCode,
       );
diff --git a/web/src/skill-recs.ts b/web/src/skill-recs.ts
index 83a3b380..f557c2a7 100644
--- a/web/src/skill-recs.ts
+++ b/web/src/skill-recs.ts
@@ -8,6 +8,7 @@
 
 import { api, SignInRequired } from "./api";
 import { el } from "./controls";
+import { clockTime, dayText } from "./format";
 import { dismissRecommendation, findMore, FIND_MORE_OUTCOMES, type RecCard, type RecsResponse } from "./skills-api";
 
 export type { RecCard, RecEvidence, RecsResponse } from "./skills-api";
@@ -129,7 +130,7 @@ function findMoreControl(repo: string, data: RecsResponse, get: typeof fetch, se
   if (next) {
     btn.disabled = true;
     const hint = el("p", { className: "rec-next", id: "rec-next",
-      textContent: `One pass per repository per hour: the next pass is possible at ${new Date(next).toLocaleTimeString()}.` });
+      textContent: `One pass per repository per hour: the next pass is possible at ${clockTime(next)}.` });
     btn.setAttribute("aria-describedby", hint.id);
     box.append(btn, hint);
   } else box.append(btn);
@@ -164,7 +165,7 @@ function cardView(repo: string, c: RecCard, i: number, maint: boolean, get: type
     el("p", { className: "rec-suggestion", id: sid, textContent: c.suggestion }));
   if (c.detail) row.append(el("p", { className: "rec-detail", textContent: c.detail }));
   if (c.model) {
-    const when = c.at ? new Date(c.at).toLocaleDateString() : "";
+    const when = c.at ? dayText(c.at) : "";
     row.append(el("p", { className: "rec-model", textContent: `Suggested by a model from summaries${when ? ` on ${when}` : ""}${c.why ? `: ${c.why}` : "."}` }));
   } else if (c.why) row.append(el("p", { className: "rec-why", textContent: c.why }));
   const ev = el("ul", { className: "rec-evidence" });
diff --git a/web/src/skills.ts b/web/src/skills.ts
index 836e3db1..dc23f753 100644
--- a/web/src/skills.ts
+++ b/web/src/skills.ts
@@ -7,7 +7,7 @@
 
 import { SignInRequired } from "./api";
 import { el, labelled, renderFetchError } from "./controls";
-import { timeEl } from "./duration";
+import { absoluteTime as fmtTime, timeEl } from "./format";
 import { icon } from "./icons";
 import { markdown } from "./render";
 import { breadcrumb } from "./settings";
@@ -36,7 +36,6 @@ export const REFUSALS: Record<string, string> = {
 // History actions as human-readable past-tense verbs.
 const HISTORY_ACTIONS: Record<string, string> = { stop: "Stopped", resume: "Resumed" };
 
-const fmtTime = (iso: string) => new Date(iso).toLocaleString();
 const errText = (err: unknown) => (err instanceof Error ? err.message : String(err));
 
 // A skill's state as a word plus a colour (DESIGN.md › The Word-and-Colour Rule); the sentence
diff --git a/web/src/strip.ts b/web/src/strip.ts
index 8a53ca4f..faa6aebf 100644
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -12,13 +12,14 @@
 
 import type { Snapshot, Viewer } from "./conn";
 import { el, shortPrincipal } from "./controls";
-import { span, timeEl } from "./duration";
+import { span } from "./duration";
+import { absoluteTime, timeEl } from "./format";
 import { statusIcon } from "./icons";
 import type { Pulse } from "./liveness";
 import { mergeMode } from "./policy";
 import type { Latest } from "./room-state";
 import { type RunStatus, statusLine } from "./run-status";
-import { ago, safeLink, spendWords, summaryRepository, type Summary, usd, when } from "./summary";
+import { ago, safeLink, spendWords, summaryRepository, type Summary, usd } from "./summary";
 
 export { shortPrincipal };
 
@@ -346,7 +347,7 @@ function ownStep(s?: Summary): Summary["step"] {
 function sealedText(i: StripInput): string {
   if (i.sealedBy) {
     const who = i.sealedBy.who === i.snap?.you.principal ? "you" : shortPrincipal(i.sealedBy.who);
-    return `Closed ${when(i.sealedBy.at)} by ${who}`;
+    return `Closed ${absoluteTime(i.sealedBy.at)} by ${who}`;
   }
   const phase = i.summary?.status.phase;
   return phase === "Closed" || phase === "Sealed" ? phase : i.phase === "Closed" ? "Closed" : "Sealed";
diff --git a/web/src/summary.ts b/web/src/summary.ts
index 006caf3d..99f8be34 100644
--- a/web/src/summary.ts
+++ b/web/src/summary.ts
@@ -218,11 +218,6 @@ export function safeLink(text: string, url: string): Node {
   return document.createTextNode(`${text} (${url})`);
 }
 
-export function when(iso: string): string {
-  const d = new Date(iso);
-  return isNaN(d.getTime()) ? iso : d.toLocaleString();
-}
-
 const GITHUB_REPO_RE = /^https:\/\/github\.com\/([A-Za-z0-9-]+\/[A-Za-z0-9._-]+)\/(?:issues|pull)\/[0-9]+(?:[/?#].*)?$/;
 
 // summaryRepository returns "owner/name" from status.repository or the PR/issue GitHub URL.
diff --git a/web/src/team-panel.ts b/web/src/team-panel.ts
index 35d5cf1f..b4d8d038 100644
--- a/web/src/team-panel.ts
+++ b/web/src/team-panel.ts
@@ -9,6 +9,7 @@ import { fetchParticipants } from "./api";
 import { actorName, idTail } from "./chat";
 import type { Frame, RoomEvent, Snapshot } from "./conn";
 import { act, button, el, maxMessageBytes, messageSize, named, type Sender } from "./controls";
+import { clockEl } from "./format";
 import { markdown } from "./render";
 import type { RoomState } from "./room-state";
 import { safeLink, type Summary } from "./summary";
@@ -251,9 +252,7 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
     head.append(authorWrap);
     const via = viaLabel(p.via);
     if (via) head.append(el("span", { className: `chip team-via ${via.cls}`, textContent: via.text }));
-    const ts = el("time", { className: "t-time", textContent: new Date(ev.ts).toLocaleTimeString() });
-    ts.setAttribute("datetime", ev.ts);
-    head.append(ts);
+    head.append(clockEl(ev.ts));
 
     const body = el("div", { className: "team-msg-body" });
     const md = markdown(plainText);
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/approval-help.test.ts test/approval-memory.test.ts test/class-card.test.ts test/cron-preview.test.ts test/duration.test.ts test/format.test.ts test/needs.test.ts test/one-form.test.ts test/rail.test.ts test/settings-api.test.ts)
```

Expected:

```text
Tests 276 passed (276)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/approval-help.ts web/src/approval-memory.ts web/src/autorefresh.ts web/src/chat.ts web/src/controls.ts web/src/cron-preview.ts web/src/duration.ts web/src/flow.ts web/src/format.ts web/src/lessons.ts web/src/rail.ts web/src/render.ts web/src/room-capabilities.ts web/src/room-lessons.ts web/src/rooms-table.ts web/src/routine-editor.ts web/src/routines.ts web/src/settings-api.ts web/src/settings.ts web/src/skill-recs.ts web/src/skills.ts web/src/strip.ts web/src/summary.ts web/src/team-panel.ts web/test/approval-help.test.ts web/test/approval-memory.test.ts web/test/class-card.test.ts web/test/cron-preview.test.ts web/test/duration.test.ts web/test/format.test.ts web/test/needs.test.ts web/test/one-form.test.ts web/test/rail.test.ts web/test/settings-api.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): give every date one form"
```

### Task 2: The day in a log, your own time in a schedule

**Requirement:** S1. A room's log showed only hours, so a run over two days read as one. A schedule read "03:00 UTC" with no local time.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/chat.ts`
- Modify: `web/src/format.ts`
- Modify: `web/src/routine-detail.ts`
- Modify: `web/src/team-panel.ts`
- Test: `web/test/chat.test.ts`
- Test: `web/test/format.test.ts`
- Test: `web/test/routines.test.ts`

**Interfaces:**

- Consumes: `dayText`, `clockTime`, `utcTime` (Task 1).
- Produces: `format.ts` `setDay(msg, iso, before, now?)`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/chat.test.ts b/web/test/chat.test.ts
index 23c51336..faa27abe 100644
--- a/web/test/chat.test.ts
+++ b/web/test/chat.test.ts
@@ -877,3 +877,20 @@ describe("liveTail", () => {
     expect(tail.el.querySelector("img")).toBeNull();
   });
 });
+
+describe("day separators", () => {
+  const on = (seq: number, day: number, type = "message"): RoomEvent =>
+    ({ ...ev(seq, type, type === "message" ? { kind: "chat", text: `m${seq}`, delivery: "none" } : { callId: `c${seq}`, tool: "terminal", args: {} }), ts: `2024-10-0${day}T12:00:00Z` });
+  const days = (el: HTMLElement) => [...el.querySelectorAll(".day-sep")].map((d) => [d.textContent, d.closest<HTMLElement>("[data-seq]")!.dataset.seq]);
+  it("opens each day once, over the tool rows between two messages", () => {
+    const { el } = view([on(1, 4), on(2, 4), on(3, 4, "tool_call"), on(4, 5), on(5, 5)]);
+    expect(days(el)).toEqual([["4 Oct 2024", "1"], ["5 Oct 2024", "4"]]);
+  });
+  it("moves when an earlier message arrives late, or the log's head is dropped", () => {
+    const { el, v } = view([on(3, 5), on(4, 5)]);
+    v.apply(on(2, 5));
+    expect(days(el)).toEqual([["5 Oct 2024", "2"]]);
+    const capped = view([on(1, 4), on(2, 4), on(3, 5)], 2);
+    expect(days(capped.el)).toEqual([["4 Oct 2024", "2"], ["5 Oct 2024", "3"]]);
+  });
+});
diff --git a/web/test/format.test.ts b/web/test/format.test.ts
index fee061f9..9097cd19 100644
--- a/web/test/format.test.ts
+++ b/web/test/format.test.ts
@@ -1,5 +1,5 @@
 import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
-import { absoluteTime, clockEl, clockTime, dayText, timeText, utcTime } from "../src/format";
+import { absoluteTime, clockEl, clockTime, dayText, setDay, timeText, utcTime } from "../src/format";
 
 const now = Date.parse("2026-12-24T12:00:00Z");
 
@@ -40,3 +40,23 @@ it("a message's clock carries its day for hover and assistive technology", () =>
   expect(t.textContent).toMatch(/^\d\d:15$/);
   expect([t.title, t.getAttribute("aria-label")]).toEqual(Array(2).fill(absoluteTime("2026-12-23T07:15:00Z", now)));
 });
+
+describe("setDay", () => {
+  const msg = () => document.createElement("article");
+  const sep = (iso: string, before?: string) => { const m = msg(); setDay(m, iso, before, now); return m.querySelector(".day-sep")?.textContent; };
+  it("names a day the message before it was not on", () => {
+    expect(sep("2026-12-24T09:00:00Z", "2026-12-23T09:00:00Z")).toBe("24 Dec");
+    expect(sep("2026-12-24T09:00:00Z", "2026-12-24T08:00:00Z")).toBeUndefined();
+  });
+  it("names the day a log opens on, unless it is today", () => {
+    expect(sep("2026-12-22T09:00:00Z")).toBe("22 Dec");
+    expect(sep("2026-12-24T09:00:00Z")).toBeUndefined();
+  });
+  it("takes back a day that is no longer due, and never writes it twice", () => {
+    const m = msg();
+    for (let i = 0; i < 2; i++) setDay(m, "2026-12-24T09:00:00Z", "2026-12-23T09:00:00Z", now);
+    expect(m.querySelectorAll(".day-sep")).toHaveLength(1);
+    setDay(m, "2026-12-24T09:00:00Z", "2026-12-24T08:00:00Z", now);
+    expect(m.querySelector(".day-sep")).toBeNull();
+  });
+});
diff --git a/web/test/routines.test.ts b/web/test/routines.test.ts
index a6e719ff..eaa5d02c 100644
--- a/web/test/routines.test.ts
+++ b/web/test/routines.test.ts
@@ -1,6 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
-import { describe, expect, it } from "vitest";
+import { describe, expect, it, vi } from "vitest";
 import {
   formatCooldown,
   isRoutines,
@@ -162,10 +162,23 @@ describe("routine routes", () => {
     expect(formatCooldown("1h30m0s")).toBe("1 h 30 min");
     expect(formatCooldown("30m0s")).toBe("30 min");
 
+    vi.stubEnv("TZ", "UTC");
     expect(formatCronFact("0 7 * * *")).toBe("Daily at 07:00 UTC (0 7 * * *)");
     expect(formatCronFact("0 */6 * * *")).toBe("Every 6 hours (0 */6 * * *)");
     expect(formatCronFact("0 9 * * 1")).toBe("Mondays at 09:00 UTC (0 9 * * 1)");
     expect(formatCronFact("0 3 * * 1,4")).toBe("Mon & Thu at 03:00 UTC (0 3 * * 1,4)");
+    vi.unstubAllEnvs();
+  });
+
+  it.each([
+    ["Asia/Kolkata", "15 7 * * *", "Daily at 07:15 UTC · 12:45 your time (15 7 * * *)"],
+    ["Asia/Kolkata", "0 23 * * 1", "Mondays at 23:00 UTC · 04:30 your time, the next day (0 23 * * 1)"],
+    ["America/Phoenix", "0 3 * * *", "Daily at 03:00 UTC · 20:00 your time, the day before (0 3 * * *)"],
+    ["Asia/Kolkata", "0 */6 * * *", "Every 6 hours (0 */6 * * *)"],
+    ["UTC", "15 7 * * *", "Daily at 07:15 UTC (15 7 * * *)"],
+  ])("a schedule says the reader's own time too: %s %s", (zone, cron, want) => {
+    vi.stubEnv("TZ", zone);
+    try { expect(formatCronFact(cron)).toBe(want); } finally { vi.unstubAllEnvs(); }
   });
 
   it("renders a safe error message on malformed percent-encoded detail URLs", async () => {
@@ -463,7 +476,7 @@ describe("routine detail and security", () => {
     expect(app.querySelector(".prompt-changed-note")).toBeNull();
 
     // Humanized schedule, mono Room/PR links, cleaned principals.
-    expect(app.querySelector(".routine-detail-facts")?.textContent).toContain("Daily at 07:00 UTC (0 7 * * *)");
+    expect(app.querySelector(".routine-detail-facts")?.textContent).toContain(`schedule: ${formatCronFact("0 7 * * *")}`);
     expect(app.querySelector('a.routine-mono[href="/r/3kq7x2ma"]')).not.toBeNull();
     expect(app.querySelector('a.routine-mono[href="https://github.com/Smana/cloud-native-ref/pull/42"]')).not.toBeNull();
     expect(app.querySelector('span[title="github:Smana"]')?.textContent).toBe("Smana");
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/chat.test.ts test/format.test.ts test/routines.test.ts)
```

Expected:

```text
FAIL  test/chat.test.ts > day separators > moves when an earlier message arrives late, or the log's head is dropped
FAIL  test/chat.test.ts > day separators > opens each day once, over the tool rows between two messages
FAIL  test/format.test.ts > setDay > names a day the message before it was not on
FAIL  test/format.test.ts > setDay > names the day a log opens on, unless it is today
FAIL  test/format.test.ts > setDay > takes back a day that is no longer due, and never writes it twice
... and 3 more
Tests 8 failed | 134 passed (142)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 76c48dc7..84c4f40c 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -519,7 +519,9 @@ tick.
 ### Dates and durations
 A date has one absolute form, in the reader's zone: `25 Dec, 08:15`, with the year when it is not this
 one (`absoluteTime`, `web/src/format.ts`). `timeText` is what a page shows: a past instant is relative
-with the absolute form on hover, a future one absolute. No other file formats a date
+with the absolute form on hover, a future one absolute. A message shows its clock time, and the first
+message of a day names that day above it (`setDay`). A schedule written in UTC also says the reader's
+time. No other file formats a date
 (`web/test/one-form.test.ts`).
 
 Durations have one helper per language: `web/src/duration.ts` (`span`, `ago`) and
diff --git a/web/src/app.css b/web/src/app.css
index acf026d1..1f893ae5 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -617,6 +617,7 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
 /* Chat view */
 .msg { margin: 14px 0; max-width: var(--log-w); }
 .msg-head { color: var(--muted-foreground); font-size: var(--text-small); display: flex; gap: 8px; align-items: baseline; margin-bottom: 3px; }
+.day-sep { margin: 0 0 12px; padding-top: 12px; border-top: 1px solid var(--border); color: var(--muted-foreground); font-size: var(--text-small); font-weight: 700; }
 .msg-head time, .t-time { margin-left: auto; color: var(--placeholder); white-space: nowrap; }
 /* --bubble-bg is the bubble's own surface: a long message's fade (below) ends in it. */
 .bubble {
diff --git a/web/src/chat.ts b/web/src/chat.ts
index cf101f8e..d0af5325 100644
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -17,7 +17,7 @@ import { glyph, glyphFor, type GlyphName } from "./glyphs";
 import { icon, type IconName } from "./icons";
 import { maxRows } from "./limits";
 import { span } from "./duration";
-import { clockEl } from "./format";
+import { clockEl, setDay } from "./format";
 import type { Pulse } from "./liveness";
 import type { Latest } from "./room-state";
 import { screenshotCard, shotFromPayload, type Shot } from "./shots";
@@ -225,6 +225,7 @@ export function briefPurpose(text: string): string {
 function bubble(ev: RoomEvent, clips: Clips, you?: string): HTMLElement {
   const p = ev.payload ?? {};
   const row = el("article", `msg from-${cls(ev.actor.kind)}`);
+  row.dataset.at = ev.ts;
   row.dataset.seq = String(ev.seq);
   const head = el("header", "msg-head");
   head.append(...who(ev, you));
@@ -813,12 +814,29 @@ export class ChatView {
     if (cont) row.dataset.cont = "1";
     else delete row.dataset.cont;
   }
-  // heads re-reads the head at i and at the first message from i on that it could change.
+  // day names the message's day at i when the message before it was on another one. Only a message
+  // carries data-at, so tool rows and plumbing never open a day.
+  private message(i: number): HTMLElement | null {
+    const row = this.rows.get(this.seqs[i])!;
+    return row.dataset.at ? row : row.querySelector<HTMLElement>(":scope > .msg[data-at]");
+  }
+  private day(i: number) {
+    const msg = i < this.seqs.length ? this.message(i) : null;
+    if (!msg) return;
+    let j = i - 1;
+    while (j >= 0 && !this.message(j)) j--;
+    setDay(msg, msg.dataset.at!, j >= 0 ? this.message(j)!.dataset.at : undefined);
+  }
+  // heads re-reads the head and the day at i and at the first message from i on that it could change.
   private heads(i: number) {
     this.head(i);
     let j = i + 1;
     while (j < this.seqs.length && this.passes(j)) j++;
     if (j < this.seqs.length) this.head(j);
+    this.day(i);
+    let k = i + 1;
+    while (k < this.seqs.length && !this.message(k)) k++;
+    this.day(k);
   }
 
   // The fold around a row, if any.
diff --git a/web/src/format.ts b/web/src/format.ts
index 4f53f191..c532fa5c 100644
--- a/web/src/format.ts
+++ b/web/src/format.ts
@@ -59,6 +59,20 @@ export function clockEl(iso: string, now: number = Date.now()): HTMLTimeElement
   return t;
 }
 
+// setDay puts the day's name first in a message when the message before it was on another day, or when
+// it opens the log on a day that is not today; it takes a name that is no longer due away.
+export function setDay(msg: HTMLElement, iso: string, before: string | undefined, now: number = Date.now()): void {
+  const day = dayText(iso, now);
+  const due = day !== (before === undefined ? dayText(new Date(now).toISOString(), now) : dayText(before, now));
+  const have = msg.querySelector<HTMLElement>(":scope > .day-sep");
+  if (!due) { have?.remove(); return; }
+  if (have) { have.textContent = day; return; }
+  const p = document.createElement("p");
+  p.className = "day-sep";
+  p.textContent = day;
+  msg.prepend(p);
+}
+
 // timeEl is a duration as a <time>: its words ("span" or "ago"), the instant it counts from as
 // datetime and, on hover, in the absolute form. An unreadable instant is left off.
 export function timeEl(ms: number, at: string, form: "span" | "ago"): HTMLTimeElement {
diff --git a/web/src/routine-detail.ts b/web/src/routine-detail.ts
index 50a64f35..b2b0068b 100644
--- a/web/src/routine-detail.ts
+++ b/web/src/routine-detail.ts
@@ -1,7 +1,8 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { SignInRequired } from "./api";
-import { CRON_PRESETS, presetForCron } from "./cron-preview";
+import { CRON_PRESETS, nextRuns, presetForCron } from "./cron-preview";
+import { clockTime } from "./format";
 import {
   el,
   explainRoutineError,
@@ -154,13 +155,26 @@ function describeCron(norm: string): string | null {
   return null;
 }
 
+// localClock is a schedule's time of day on the reader's clock, at its next run: " · 08:15 your time",
+// with "the day before" or "the next day" when the zone moves it. Empty for a schedule with no time
+// of day, and for a reader in UTC.
+function localClock(words: string, norm: string): string {
+  if (!/\d\d:\d\d UTC$/.test(words)) return "";
+  try {
+    const [d] = nextRuns(norm, new Date(), 1);
+    if (d.getTimezoneOffset() === 0) return "";
+    const shift = Math.sign(Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) - Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate()));
+    return ` · ${clockTime(d)} your time${shift < 0 ? ", the day before" : shift > 0 ? ", the next day" : ""}`;
+  } catch { return ""; }
+}
+
 export function formatCronFact(expr: string): string {
   const norm = expr.trim().replace(/\s+/g, " ");
   const desc = describeCron(norm);
-  if (desc) return `${desc} (${norm})`;
+  if (desc) return `${desc}${localClock(desc, norm)} (${norm})`;
   const id = presetForCron(norm);
   const preset = CRON_PRESETS.find((p) => p.id === id && p.cron !== "");
-  return preset ? `${preset.label} (${norm})` : expr;
+  return preset ? `${preset.label}${localClock(preset.label, norm)} (${norm})` : expr;
 }
 
 function formatPrincipal(raw?: string): HTMLElement | string {
diff --git a/web/src/team-panel.ts b/web/src/team-panel.ts
index b4d8d038..693ce15f 100644
--- a/web/src/team-panel.ts
+++ b/web/src/team-panel.ts
@@ -9,7 +9,7 @@ import { fetchParticipants } from "./api";
 import { actorName, idTail } from "./chat";
 import type { Frame, RoomEvent, Snapshot } from "./conn";
 import { act, button, el, maxMessageBytes, messageSize, named, type Sender } from "./controls";
-import { clockEl } from "./format";
+import { clockEl, setDay } from "./format";
 import { markdown } from "./render";
 import type { RoomState } from "./room-state";
 import { safeLink, type Summary } from "./summary";
@@ -244,6 +244,7 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
     const plainText = String(p.text ?? "");
     const li = el("li", { className: "team-msg" });
     li.dataset.seq = String(ev.seq);
+    li.dataset.at = ev.ts;
 
     const head = el("header", { className: "team-msg-head" });
     const author = resolveAuthor(ev);
@@ -279,6 +280,7 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
     if (prev) {
       prev.item.replaceWith(entry.item);
       comments.set(seq, entry);
+      markDays(entry.item);
       return;
     }
     comments.set(seq, entry);
@@ -296,9 +298,17 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
       }
       if (!inserted) list.append(entry.item);
     }
+    markDays(entry.item);
     empty.hidden = comments.size > 0;
   };
 
+  // A comment that lands can open a day, or take that from the one after it.
+  const markDays = (item: HTMLElement) => {
+    for (const li of [item, item.nextElementSibling as HTMLElement | null]) {
+      if (li) setDay(li, li.dataset.at!, (li.previousElementSibling as HTMLElement | null)?.dataset.at);
+    }
+  };
+
   const syncSend = () => {
     const busy = sent.seq !== 0;
     sendBtn.disabled = !live || busy || over !== "";
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/chat.test.ts test/format.test.ts test/routines.test.ts)
```

Expected:

```text
Tests 142 passed (142)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/chat.ts web/src/format.ts web/src/routine-detail.ts web/src/team-panel.ts web/test/chat.test.ts web/test/format.test.ts web/test/routines.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): name the day in a room's log and the reader's time in a schedule"
```

### Task 3: One form for money and counts

**Requirement:** S2, and the "counts agree" part of S16. Amounts had no thousands separators, and a cost under a cent read `$0.00`.

The wire sends micro-dollars and some routes send dollars: multiply those by 1e6 at the call.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/class-card.ts`
- Modify: `web/src/coordination.ts`
- Modify: `web/src/evidence.ts`
- Modify: `web/src/filter.ts`
- Modify: `web/src/flow.ts`
- Modify: `web/src/format.ts`
- Modify: `web/src/needs.ts`
- Modify: `web/src/newtask.ts`
- Modify: `web/src/policy-page.ts`
- Modify: `web/src/profile.ts`
- Modify: `web/src/projects.ts`
- Modify: `web/src/promote-blockers.ts`
- Modify: `web/src/rail.ts`
- Modify: `web/src/room-lessons.ts`
- Modify: `web/src/rooms-table.ts`
- Modify: `web/src/routines.ts`
- Modify: `web/src/runview.ts`
- Modify: `web/src/settings-api.ts`
- Modify: `web/src/settings.ts`
- Modify: `web/src/skill-recs.ts`
- Modify: `web/src/skills.ts`
- Modify: `web/src/step.ts`
- Modify: `web/src/strip.ts`
- Modify: `web/src/summary.ts`
- Modify: `web/src/view.ts`
- Test: `web/test/format.test.ts`
- Test: `web/test/one-form.test.ts`
- Test: `web/test/projects.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: `format.ts`: `usd(microUSD)`, `plural(n, one, many?)`, and the addition `grouped(n)`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/format.test.ts b/web/test/format.test.ts
index 9097cd19..bcacaf09 100644
--- a/web/test/format.test.ts
+++ b/web/test/format.test.ts
@@ -1,5 +1,5 @@
 import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
-import { absoluteTime, clockEl, clockTime, dayText, setDay, timeText, utcTime } from "../src/format";
+import { absoluteTime, clockEl, clockTime, dayText, plural, setDay, timeText, usd, utcTime } from "../src/format";
 
 const now = Date.parse("2026-12-24T12:00:00Z");
 
@@ -60,3 +60,11 @@ describe("setDay", () => {
     expect(m.querySelector(".day-sep")).toBeNull();
   });
 });
+
+it.each([[8_420_000, "$8.42"], [1_234_567_890, "$1,234.57"], [0, "$0.00"], [4_000, "under $0.01"], [1, "under $0.01"], [9_999, "under $0.01"], [10_000, "$0.01"], [5_000_000, "$5.00"]])(
+  "%d micro-dollars reads %s", (n, want) => expect(usd(n)).toBe(want));
+
+it("a count agrees with its noun, and groups its thousands", () => {
+  expect([plural(1, "file"), plural(0, "file"), plural(17976, "file"), plural(1, "needs you", "need you"), plural(2, "needs you", "need you")])
+    .toEqual(["1 file", "0 files", "17,976 files", "1 needs you", "2 need you"]);
+});
diff --git a/web/test/one-form.test.ts b/web/test/one-form.test.ts
index 81fc86e4..9c951fcd 100644
--- a/web/test/one-form.test.ts
+++ b/web/test/one-form.test.ts
@@ -7,7 +7,9 @@ const files = readdirSync(src).filter((f) => f.endsWith(".ts"));
 
 // Each shared part has one file. A second copy is how one date came to read five ways.
 const rules: [what: string, pattern: RegExp, home: string[]][] = [
-  ["a date formatted by hand", /toLocale(Date|Time)String\(|toLocaleString\(\)|Intl\.DateTimeFormat/, ["format.ts"]],
+  ["a date formatted by hand", /toLocale(Date|Time)?String\(|Intl\.DateTimeFormat/, ["format.ts"]],
+  ["an amount formatted by hand", /Intl\.NumberFormat|1e6\)\.toFixed/, ["format.ts"]],
+  ["a count that agrees by hand", /=== 1 \? ""|(const|function) plural\b/, ["format.ts"]],
 ];
 
 describe("one form for one thing", () => {
diff --git a/web/test/projects.test.ts b/web/test/projects.test.ts
index 5da845db..71cd52a0 100644
--- a/web/test/projects.test.ts
+++ b/web/test/projects.test.ts
@@ -2,7 +2,6 @@
 
 import { afterEach, describe, expect, it, vi } from "vitest";
 import { mountProject, mountProjects, progressWords, projectRoute, staleWords, type ProjectRow, type ProjectView } from "../src/projects";
-import { usd } from "../src/summary";
 
 const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
 
@@ -63,9 +62,8 @@ afterEach(() => {
   document.querySelector(".skip-link")?.remove();
 });
 
-describe("usd and progressWords", () => {
-  it("say dollars and cents, and done of total", () => {
-    expect([usd(8420000), usd(0), usd(5000)]).toEqual(["$8.42", "$0.00", "$0.01"]);
+describe("progressWords", () => {
+  it("says done of total", () => {
     expect(progressWords({ done: 4, total: 6 })).toBe("4 of 6");
   });
 });
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/format.test.ts test/one-form.test.ts test/projects.test.ts)
```

Expected:

```text
FAIL  test/format.test.ts > 0 micro-dollars reads $0.00
FAIL  test/format.test.ts > 10000 micro-dollars reads $0.01
FAIL  test/format.test.ts > 1234567890 micro-dollars reads $1,234.57
FAIL  test/format.test.ts > 1 micro-dollars reads under $0.01
FAIL  test/format.test.ts > 4000 micro-dollars reads under $0.01
... and 7 more
Tests 12 failed | 38 passed (50)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 84c4f40c..982d54bb 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -522,7 +522,8 @@ one (`absoluteTime`, `web/src/format.ts`). `timeText` is what a page shows: a pa
 with the absolute form on hover, a future one absolute. A message shows its clock time, and the first
 message of a day names that day above it (`setDay`). A schedule written in UTC also says the reader's
 time. No other file formats a date
-(`web/test/one-form.test.ts`).
+(`web/test/one-form.test.ts`). Money is `usd(microUSD)`: `$1,234.57`, and `under $0.01` for a smaller
+amount that is not zero. A count and its noun go through `plural`: `1 file`, `17,976 files`.
 
 Durations have one helper per language: `web/src/duration.ts` (`span`, `ago`) and
 `internal/summary/duration.go` (`Span`, `Ago`, which `internal/roomview` wraps), both tested
diff --git a/web/src/class-card.ts b/web/src/class-card.ts
index 0252c84a..b9063c72 100644
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -7,6 +7,7 @@
 // imports this module.
 
 import { bindingAnchor } from "./binding-editor";
+import { plural, usd } from "./format";
 import { modeMeaning } from "./policy-describe";
 import { patternDetails } from "./policy-words";
 import { meaningNode } from "./sentence";
@@ -123,13 +124,6 @@ function rolesOf(p: CatalogueProfile): string[] {
   return p.roles ?? [];
 }
 
-const usdFmt = new Intl.NumberFormat("en-US", {
-  style: "currency",
-  currency: "USD",
-  minimumFractionDigits: 2,
-  maximumFractionDigits: 2,
-});
-
 // profileLine is one workflow in words: its roles, description, ceiling and tests-first flag (no tier).
 // The text is set as text, never as markup: a description is a maintainer's.
 function profileLine(cat: Catalogue, name: string): string {
@@ -138,7 +132,7 @@ function profileLine(cat: Catalogue, name: string): string {
   const roles = rolesOf(p);
   const parts = [p.offered && roles.length ? `roles ${roles.join(" \u2192 ")}` : "roles chosen at triage"];
   if (p.description) parts.push(p.description);
-  if (p.ceilingUSD && p.ceilingUSD > 0) parts.push(`up to ${usdFmt.format(p.ceilingUSD)}`);
+  if (p.ceilingUSD && p.ceilingUSD > 0) parts.push(`up to ${usd(p.ceilingUSD * 1e6)}`);
   if (p.testFirst) parts.push("tests first");
   return `${name}: ${parts.join(" \u00b7 ")}`;
 }
@@ -170,7 +164,6 @@ export function profilesRow(cat: Catalogue | null | undefined, cls: string): HTM
   return row;
 }
 
-const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
 const drillWords = (d: string) => d === "passed" ? "done" : !d || d === "none" ? "not done" : d.replaceAll("_", " ");
 
 // progressWords is a policy's progress, each number with its judge (correctness signals CS7): in
diff --git a/web/src/coordination.ts b/web/src/coordination.ts
index ff239d3f..e1afc172 100644
--- a/web/src/coordination.ts
+++ b/web/src/coordination.ts
@@ -5,6 +5,7 @@
 // labels and tones but none of the splitter's part vocabulary: a family is not a split. Every
 // string goes in as text; only a C2 room id or a GitHub issue/PR URL becomes a link.
 
+import { plural } from "./format";
 import { el } from "./controls";
 import { personaLabel, tone } from "./flow";
 import { glyph, glyphFor } from "./glyphs";
@@ -130,7 +131,7 @@ export function mountCoordinationPanel(root: HTMLElement, controls?: Coordinatio
       if (f.edges.length) section.append(edges);
       if (f.restrictedChildren > 0) {
         const n = f.restrictedChildren;
-        section.append(el("p", { className: "rail-coordination-restricted", textContent: `${n} ${n === 1 ? "child" : "children"} you cannot read` }));
+        section.append(el("p", { className: "rail-coordination-restricted", textContent: `${plural(n, "child", "children")} you cannot read` }));
       }
       return section;
     },
diff --git a/web/src/evidence.ts b/web/src/evidence.ts
index 42014542..966b86db 100644
--- a/web/src/evidence.ts
+++ b/web/src/evidence.ts
@@ -4,6 +4,7 @@
 // pull request's head, rendered from summary/v1's status.evidence above Merge policy. Every string
 // goes in as text; external links use safeLink (https only).
 
+import { plural } from "./format";
 import { el } from "./controls";
 import { span } from "./duration";
 import { safeLink, type Evidence, type Summary } from "./summary";
@@ -47,7 +48,7 @@ function headline(ev: Evidence): string {
   const checks = checksSummaryLine(ev);
   if (checks) parts.push(checks);
   const totalShots = (ev.shots ?? []).reduce((acc, s) => acc + s.count, 0);
-  if (totalShots > 0) parts.push(`${totalShots} ${totalShots === 1 ? "screenshot" : "screenshots"}`);
+  if (totalShots > 0) parts.push(plural(totalShots, "screenshot"));
   return parts.join(" · ");
 }
 
diff --git a/web/src/filter.ts b/web/src/filter.ts
index cc46f379..c8e6c2f7 100644
--- a/web/src/filter.ts
+++ b/web/src/filter.ts
@@ -3,6 +3,8 @@
 // A filter field over a list the page already drew: a table's rows, a page's class cards. The query
 // lives in `?q=` so a filtered page can be shared and survives a reload.
 
+import { plural } from "./format";
+
 const MIN_ITEMS = 4; // fewer than that is nothing to filter
 
 // filterField wires a search input over items: each item's text (from text(item)) is matched,
@@ -49,7 +51,7 @@ export function filterField<T extends HTMLElement>(opts: {
       it.hidden = !words.every((w) => t.includes(w));
       if (!it.hidden) shown++;
     }
-    count.textContent = `${shown} of ${items.length} ${items.length === 1 ? opts.noun[0] : opts.noun[1]}`;
+    count.textContent = `${shown} of ${plural(items.length, ...opts.noun)}`;
     empty.replaceChildren();
     empty.hidden = shown > 0;
     if (shown === 0) {
diff --git a/web/src/flow.ts b/web/src/flow.ts
index 8109b956..a95f6468 100644
--- a/web/src/flow.ts
+++ b/web/src/flow.ts
@@ -5,7 +5,7 @@
 // matched against a fixed table with a fallback, never rendered into a class name.
 
 import { span } from "./duration";
-import { timeEl } from "./format";
+import { timeEl, usd } from "./format";
 import type { Flow, FlowNode, PartRun, SplitPart } from "./summary";
 
 export type Tone = "judge" | "writer";
@@ -51,7 +51,7 @@ export function detailParts(n: FlowNode, now: number): { ms?: number; at?: strin
     const end = n.endedAt ? Date.parse(n.endedAt) : now;
     if (!Number.isNaN(end)) { out.ms = end - start; out.at = n.startedAt; }
   }
-  if (n.microUSD) out.cost = `$${(n.microUSD / 1e6).toFixed(2)}`;
+  if (n.microUSD) out.cost = usd(n.microUSD);
   return out;
 }
 
@@ -228,7 +228,7 @@ export function parts(split: NonNullable<Flow["split"]>): PartLane[] {
     const { state, label } = partStateOf(p);
     const lane: PartLane = { index, issue: p.issue, room: p.room, state };
     if (label) lane.label = label;
-    if (p.costMicroUSD && p.costMicroUSD > 0) lane.cost = `$${(p.costMicroUSD / 1e6).toFixed(2)}`;
+    if (p.costMicroUSD && p.costMicroUSD > 0) lane.cost = usd(p.costMicroUSD);
     if (p.strip) lane.strip = p.strip;
     if (p.runs?.length) lane.runs = p.runs;
     out.push(lane);
diff --git a/web/src/format.ts b/web/src/format.ts
index c532fa5c..bbd3dd64 100644
--- a/web/src/format.ts
+++ b/web/src/format.ts
@@ -5,6 +5,8 @@
 //   absoluteTime  "25 Dec, 08:15" in the reader's zone; "25 Dec 2025, 08:15" in another year
 //   timeText      "3 h ago" with the absolute form on hover; a future instant is absolute at once
 // A value that is not a date is shown as it was sent.
+//   usd           "$1,234.57", "under $0.01" for a smaller amount that is not zero; micro-dollars in
+//   plural        "1 file", "17,976 files"
 
 import { ago, span } from "./duration";
 
@@ -86,3 +88,17 @@ export function timeEl(ms: number, at: string, form: "span" | "ago"): HTMLTimeEl
   }
   return t;
 }
+
+const dollars = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });
+const digits = new Intl.NumberFormat("en-US");
+
+// usd is micro-dollars, the wire's unit for money; a caller that holds dollars multiplies by 1e6.
+export function usd(microUSD: number): string {
+  return microUSD > 0 && microUSD < 10_000 ? "under $0.01" : dollars.format(microUSD / 1e6);
+}
+
+export const grouped = (n: number): string => digits.format(n);
+
+export function plural(n: number, one: string, many = `${one}s`): string {
+  return `${grouped(n)} ${n === 1 ? one : many}`;
+}
diff --git a/web/src/needs.ts b/web/src/needs.ts
index 79b11c0e..026e91c2 100644
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -9,6 +9,7 @@
 // lost the race (already_decided) leaves no dead button. Every string here may be agent-written: all
 // of it enters the DOM as text.
 
+import { usd } from "./format";
 import { nav, startGitHubApprove, type NeedItem, type NeedsPage } from "./api";
 import { decideStatus, deadlineText, expiredAt, expiredText, ruleFor } from "./approval-help";
 import { focusRow } from "./chat";
@@ -136,7 +137,6 @@ const isHttps = (url?: string) => { try { return !!url && new URL(url).protocol
 const isGitHubUrl = (url?: string) => { try { const u = url ? new URL(url) : null; return !!u && u.protocol === "https:" && u.hostname === "github.com"; } catch { return false; } };
 const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
 const primary = (b: HTMLButtonElement) => { b.classList.add("primary"); return b; };
-const usdFmt = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 2 });
 
 // outLink is the action done elsewhere (GitHub): a button-shaped link, marked as opening a new tab.
 // Not https: the label and the URL as text, as every link on this page.
@@ -285,7 +285,7 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
       if (!n.retryHeld) bar.append(confirmButton("Retry", "need-retry", () => ctx.hands.retry!(false)));
       if (n.deeper?.workflow) {
         const ceil = n.deeper.ceilingMicroUSD && n.deeper.ceilingMicroUSD > 0
-          ? `, up to ${usdFmt.format(n.deeper.ceilingMicroUSD / 1e6)}`
+          ? `, up to ${usd(n.deeper.ceilingMicroUSD)}`
           : "";
         bar.append(confirmButton(`Run again deeper (${n.deeper.workflow}${ceil})`, "need-retry-deeper", () => ctx.hands.retry!(true)));
       }
diff --git a/web/src/newtask.ts b/web/src/newtask.ts
index 8312fed8..28481cf8 100644
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -6,6 +6,7 @@
 // viewer through their GitHub link; an unlinked viewer sees "Link your GitHub account" and no
 // Start button. Every string from the broker enters the DOM as text (T10).
 
+import { usd } from "./format";
 import { api, SignInRequired } from "./api";
 import { button, el, labelled, named } from "./controls";
 import { fetchLessons } from "./lessons-api";
@@ -112,17 +113,6 @@ interface RefusalBody {
   message?: string;
 }
 
-const usdFmt = new Intl.NumberFormat("en-US", {
-  style: "currency",
-  currency: "USD",
-  minimumFractionDigits: 2,
-  maximumFractionDigits: 2,
-});
-
-function fmtUSD(usd: number): string {
-  return usdFmt.format(usd);
-}
-
 function outcomeWords(outcome?: string): string {
   switch (outcome) {
     case "plan-first":
@@ -149,7 +139,7 @@ function choiceLabel(c: WorkflowChoice, isDefault: boolean): string {
   const parts: string[] = [];
   if (isDefault) parts.push("default");
   if (c.description) parts.push(c.description);
-  if (c.ceilingUSD && c.ceilingUSD > 0) parts.push(`up to ${fmtUSD(c.ceilingUSD)}`);
+  if (c.ceilingUSD && c.ceilingUSD > 0) parts.push(`up to ${usd(c.ceilingUSD * 1e6)}`);
   return parts.length > 0 ? `${c.name} (${parts.join(", ")})` : c.name;
 }
 
@@ -189,8 +179,8 @@ function renderPlanCard(checked: HandoffCheckResponse): HTMLElement {
   const ceiling = checked.plan?.budget?.ceilingUSD || choice?.ceilingUSD || 0;
   const stepUp = checked.plan?.budget?.stepUpCeilingUSD || choice?.stepUpCeilingUSD || 0;
   if (ceiling > 0) {
-    let cost = `up to ${fmtUSD(ceiling)}`;
-    if (stepUp > ceiling) cost += ` \u00b7 up to ${fmtUSD(stepUp)} if it steps up`;
+    let cost = `up to ${usd(ceiling * 1e6)}`;
+    if (stepUp > ceiling) cost += ` \u00b7 up to ${usd(stepUp * 1e6)} if it steps up`;
     head.append(cardRow("Cost", cost));
   }
   if (issue?.outcomeNote) {
diff --git a/web/src/policy-page.ts b/web/src/policy-page.ts
index 4624121f..78935aea 100644
--- a/web/src/policy-page.ts
+++ b/web/src/policy-page.ts
@@ -2,6 +2,7 @@
 
 // A reusable policy, the repositories that bind it, and an editor built from presets and valid fields.
 // The factory validates every preview; committing the resulting manifest remains a maintainer's job.
+import { plural } from "./format";
 import { explain, post, read } from "./settings-api";
 import { fileActions, toYAML } from "./policy-editor";
 import { backtestView, type Backtest } from "./backtest";
@@ -64,7 +65,6 @@ function table(head: string[], rows: (string | Node)[][], cls: string): HTMLTabl
   return t;
 }
 
-const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
 export const countsWords = (p: PolicyReport) => plural(p.status.consumerCount, "repository", "repositories");
 
 export function policiesTable(ps: PolicyReport[]): HTMLTableElement {
diff --git a/web/src/profile.ts b/web/src/profile.ts
index dfaa21b7..9964ad02 100644
--- a/web/src/profile.ts
+++ b/web/src/profile.ts
@@ -3,6 +3,7 @@
 // The room's Workflow card (WR3): open by default with Workflow, Will run, and Cost rows built
 // from structured facts only, plus a collapsed "How it was chosen" fold holding the raw fields.
 
+import { usd } from "./format";
 import { el } from "./controls";
 import { routineHref, type Flow, type FlowNode, type Summary } from "./summary";
 
@@ -41,10 +42,6 @@ function shownRefusal(code: string): string {
   return SHOWN_REFUSALS[code] ?? code;
 }
 
-function fmtDollars(microUSD: number): string {
-  return `$${(microUSD / 1e6).toFixed(2)}`;
-}
-
 function reasonOf(p: ProfileInput): string {
   let base: string;
   if (p.source === "label") {
@@ -127,16 +124,16 @@ export function costWords(p: ProfileInput, ceiling: number): string {
   if (ceiling <= 0) return "";
   const confirmed = p.confirmedMicroUSD ?? 0;
   const capped = confirmed > 0 && ceiling <= confirmed;
-  let cost = `up to ${fmtDollars(ceiling)}`;
+  let cost = `up to ${usd(ceiling)}`;
   if (capped && (p.workflowCeilingMicroUSD ?? 0) > ceiling) {
-    cost = `capped at your confirmed ${fmtDollars(confirmed)} (${p.name}'s ceiling is ${fmtDollars(p.workflowCeilingMicroUSD!)})`;
+    cost = `capped at your confirmed ${usd(confirmed)} (${p.name}'s ceiling is ${usd(p.workflowCeilingMicroUSD!)})`;
   }
   const stepUp = p.stepUpCeilingMicroUSD ?? 0;
   if (stepUp > 0 && capped && stepUp > confirmed) {
-    cost += ` \u00b7 a step-up${p.stepUpTo ? ` to ${p.stepUpTo}` : ""} (${fmtDollars(stepUp)}) is offered, not run`;
-  } else if (stepUp > ceiling && capped) cost += ` \u00b7 up to ${fmtDollars(stepUp)} if it steps up, within your ${fmtDollars(confirmed)}`;
-  else if (stepUp > 0 && capped) cost += ` \u00b7 a step-up stays within your ${fmtDollars(confirmed)}`;
-  else if (stepUp > ceiling) cost += ` \u00b7 up to ${fmtDollars(stepUp)} if it steps up`;
+    cost += ` \u00b7 a step-up${p.stepUpTo ? ` to ${p.stepUpTo}` : ""} (${usd(stepUp)}) is offered, not run`;
+  } else if (stepUp > ceiling && capped) cost += ` \u00b7 up to ${usd(stepUp)} if it steps up, within your ${usd(confirmed)}`;
+  else if (stepUp > 0 && capped) cost += ` \u00b7 a step-up stays within your ${usd(confirmed)}`;
+  else if (stepUp > ceiling) cost += ` \u00b7 up to ${usd(stepUp)} if it steps up`;
   return cost;
 }
 
diff --git a/web/src/projects.ts b/web/src/projects.ts
index ce3475ea..a4abe16b 100644
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -5,13 +5,14 @@
 // and its sub-issues as the broker filtered them for this viewer: the pages group and report, and
 // start nothing. Titles come from GitHub and are set as text, never as markup.
 
+import { plural, usd } from "./format";
 import { api, SignInRequired } from "./api";
 import { mountAutoRefresh, type AutoRefreshOptions } from "./autorefresh";
 import { el, renderFetchError } from "./controls";
 import { authorChip, cell, statusCell, type RowStatus } from "./rooms-table";
 import { mountShell } from "./shell";
 import { mountFollowButton } from "./subscription";
-import { ago, safeLink, usd } from "./summary";
+import { ago, safeLink } from "./summary";
 import type { ThemeController } from "./theme";
 
 export interface ProjectProgress { done: number; total: number }
@@ -76,7 +77,7 @@ function indexRow(row: ProjectRow): HTMLTableRowElement {
   if (row.state === "closed") name.append(" ", el("span", { className: "chip chip-phase", textContent: "Closed" }));
   name.append(" ", el("span", { className: "project-issue", textContent: `${row.repository}#${row.issue}` }));
   const needs = cell("td");
-  if (row.needsYou > 0) needs.append(el("span", { className: "needs-pill", textContent: String(row.needsYou), title: `${row.needsYou} need you` }));
+  if (row.needsYou > 0) needs.append(el("span", { className: "needs-pill", textContent: String(row.needsYou), title: plural(row.needsYou, "needs you", "need you") }));
   const tr = el("tr", { className: "room-row" });
   tr.append(name, cell("td", String(row.repositories)), cell("td", progressWords(row.progress)), needs, cell("td", String(row.open)));
   return tr;
@@ -163,15 +164,13 @@ export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch,
   await refetch();
 }
 
-const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
-
 // footerWords is the line below the groups: the members the viewer cannot see, those outside this
 // factory and those beyond the cap. Empty when all three are zero.
 function footerWords(v: ProjectView): string {
   const parts: string[] = [];
-  if (v.restricted > 0) parts.push(`${count(v.restricted, "member", "members")} you cannot see (the cost total is withheld)`);
-  if (v.unserved > 0) parts.push(count(v.unserved, "member in a repository this factory does not serve", "members in repositories this factory does not serve"));
-  if (v.truncated > 0) parts.push(`${count(v.truncated, "member", "members")} beyond the 100 shown`);
+  if (v.restricted > 0) parts.push(`${plural(v.restricted, "member", "members")} you cannot see (the cost total is withheld)`);
+  if (v.unserved > 0) parts.push(plural(v.unserved, "member in a repository this factory does not serve", "members in repositories this factory does not serve"));
+  if (v.truncated > 0) parts.push(`${plural(v.truncated, "member", "members")} beyond the 100 shown`);
   return parts.join(" · ");
 }
 
@@ -227,7 +226,7 @@ function groupSection(g: ProjectGroup): HTMLElement {
 function projectBody(v: ProjectView, nowMs: number): Node[] {
   const summary = el("p", { className: "project-summary" });
   summary.append(el("span", { className: "project-progress", textContent: `${progressWords(v.progress)} done` }));
-  if (v.needsYou > 0) summary.append(el("span", { className: "needs-pill", textContent: count(v.needsYou, "needs you", "need you") }));
+  if (v.needsYou > 0) summary.append(el("span", { className: "needs-pill", textContent: plural(v.needsYou, "needs you", "need you") }));
   if (v.costMicroUSD !== undefined) {
     const cost = el("span", { className: "project-cost" });
     cost.append(el("span", { className: "fact-label", textContent: "Cost" }), ` ${usd(v.costMicroUSD)}`);
diff --git a/web/src/promote-blockers.ts b/web/src/promote-blockers.ts
index 1569731f..cb63b0da 100644
--- a/web/src/promote-blockers.ts
+++ b/web/src/promote-blockers.ts
@@ -3,6 +3,7 @@
 // Why a policy cannot be promoted yet, one line per blocker the evidence names, each with its next
 // step (correctness signals W6). The words are internal/factory/meaning's Blocker, said the same way.
 
+import { plural } from "./format";
 import type { Evidence } from "./settings";
 
 // unknown marks a code these words do not know: says is then the code with spaces.
@@ -11,7 +12,6 @@ export interface BlockerLine { code: string; says: string; next?: string; unknow
 // The rules of the second plan the words may name: off until the factory enforces them.
 export interface BlockerRules { uncheckedStaysShadow?: boolean; wrongLabel?: boolean; adopted?: boolean }
 
-const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
 
 // sinceWords is the count toward the minimum, and the wrong call that restarted it.
 export function sinceWords(e: Pick<Evidence, "clean" | "minimum" | "wrong">): string {
diff --git a/web/src/rail.ts b/web/src/rail.ts
index 00f26929..e8c1563d 100644
--- a/web/src/rail.ts
+++ b/web/src/rail.ts
@@ -9,7 +9,7 @@ import { actorName, idTail } from "./chat";
 import { el } from "./controls";
 import { chip, fillDetail, isLive, modelsOf, partRunChip, parts, personaLabel, railSteps, rows, tone, type Row } from "./flow";
 import { glyph, glyphFor } from "./glyphs";
-import { absoluteTime, timeEl } from "./format";
+import { absoluteTime, plural, timeEl, usd } from "./format";
 import type { Flow, FlowNode } from "./summary";
 
 // The merge step's chip: policy.ts mergeMode's mode (the colour key) and label (the words).
@@ -101,13 +101,6 @@ function edge(from: string, to: string, label: string | undefined, ghost: boolea
   return li;
 }
 
-const usdFmt = new Intl.NumberFormat("en-US", {
-  style: "currency",
-  currency: "USD",
-  minimumFractionDigits: 2,
-  maximumFractionDigits: 2,
-});
-
 function roundMark(n: FlowNode): string {
   const c = chip(n);
   if (c.kind === "ok") return "✓";
@@ -280,7 +273,7 @@ export function mountRail(h: RailHandlers): Rail {
     const line = el("span", { className: "rail-line" });
     line.append(glyph(glyphFor(n.persona, n.role)), persona, chipEl);
     if (n.judge?.count) {
-      const verdictLabel = `${n.judge.count} judge verdict${n.judge.count === 1 ? "" : "s"}`;
+      const verdictLabel = plural(n.judge.count, "judge verdict");
       const judge = el("span", { className: "rail-judge", title: verdictLabel });
       const sym = el("span", { textContent: `◇×${n.judge.count}` });
       sym.setAttribute("aria-hidden", "true");
@@ -332,12 +325,12 @@ export function mountRail(h: RailHandlers): Rail {
     if (n.chat) {
       const c = el("span", { className: "rail-chat" });
       c.setAttribute("role", "img");
-      c.setAttribute("aria-label", `${n.chat} chat message${n.chat === 1 ? "" : "s"} during this run`);
+      c.setAttribute("aria-label", `${plural(n.chat, "chat message")} during this run`);
       c.append(glyph("chat"), String(n.chat));
       row.append(c);
     }
     if (n.screenshots) {
-      row.append(el("span", { className: "rail-shots", textContent: `${n.screenshots} screenshot${n.screenshots === 1 ? "" : "s"}` }));
+      row.append(el("span", { className: "rail-shots", textContent: plural(n.screenshots, "screenshot") }));
     }
     return row;
   }
@@ -494,7 +487,7 @@ export function mountRail(h: RailHandlers): Rail {
             const chipEl = el("span", { className: "rail-chip", textContent: c.text });
             chipEl.dataset.kind = c.kind;
             rli.append(glyph(glyphFor(r.persona || r.role, r.role)), el("span", { className: "rail-part-persona", textContent: name }), chipEl);
-            if (r.microUSD) rli.append(el("span", { className: "rail-part-run-cost", textContent: usdFmt.format(r.microUSD / 1e6) }));
+            if (r.microUSD) rli.append(el("span", { className: "rail-part-run-cost", textContent: usd(r.microUSD) }));
             runsOl.append(rli);
           }
           li.append(runsOl);
diff --git a/web/src/room-lessons.ts b/web/src/room-lessons.ts
index 62276966..5a6e4d4c 100644
--- a/web/src/room-lessons.ts
+++ b/web/src/room-lessons.ts
@@ -6,7 +6,7 @@
 
 import { SignInRequired } from "./api";
 import { button, el } from "./controls";
-import { timeText } from "./format";
+import { plural, timeText } from "./format";
 import { actOnLesson, fetchRoomLessons, type Lesson, type RoomLessonRun, type RoomLessonsResponse } from "./lessons-api";
 
 function safeSourceLink(source: string): Node | null {
@@ -155,7 +155,7 @@ export function mountRoomLessons(
       } else if (run.outcome === "unavailable") {
         runBox.append(el("p", { className: "room-lessons-status", textContent: `${rolePrefix}Lessons unavailable when this run started` }));
       } else {
-        const countWord = `${run.lessons.length} ${run.lessons.length === 1 ? "lesson" : "lessons"}`;
+        const countWord = plural(run.lessons.length, "lesson");
         const details = el("details", { className: "room-lessons-details", open: true });
         const sum = el("summary", { textContent: `${rolePrefix}${countWord}` });
         if (run.omitted && run.omitted > 0) {
diff --git a/web/src/rooms-table.ts b/web/src/rooms-table.ts
index cd00cdb2..de7b2302 100644
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -3,7 +3,7 @@
 // The rooms table: one row of GET /api/rooms as data, its order and search, and its cells. The
 // Rooms list (view.ts) renders it, and view.ts re-exports the names it exported before the move.
 
-import { timeEl } from "./format";
+import { plural, timeEl } from "./format";
 import { statusIcon } from "./icons";
 import { needType, needTypeRank } from "./needs";
 import { ago } from "./summary";
@@ -246,10 +246,10 @@ export function roomRow(row: RoomRow, now: Date): HTMLTableRowElement {
     if (t) {
       pill.dataset.type = t;
       pill.textContent = t;
-      pill.title = `${t} · ${c.needs} need you`;
+      pill.title = `${t} · ${plural(row.needsYou!, "needs you", "need you")}`;
     } else {
       pill.textContent = c.needs;
-      pill.title = `${c.needs} need you`;
+      pill.title = plural(row.needsYou!, "needs you", "need you");
     }
     needs.append(pill);
   }
diff --git a/web/src/routines.ts b/web/src/routines.ts
index 09ae2d7f..2767c82b 100644
--- a/web/src/routines.ts
+++ b/web/src/routines.ts
@@ -3,7 +3,7 @@
 import { api, SignInRequired } from "./api";
 import { renderFetchError } from "./controls";
 import { span } from "./duration";
-import { timeText } from "./format";
+import { plural, timeText, usd } from "./format";
 import { mountRoutineCatalog, type CatalogRoutine, type RoutineBreaker } from "./routine-catalog";
 import { mountRoutineDetail } from "./routine-detail";
 import { mountRoutineEditor } from "./routine-editor";
@@ -108,15 +108,8 @@ export interface RoutineRunCreated {
 
 export type SparklineOutcome = "escalated" | "closed" | "merged" | "no-op" | "empty";
 
-const usdFormatter = new Intl.NumberFormat("en-US", {
-  style: "currency",
-  currency: "USD",
-  minimumFractionDigits: 2,
-  maximumFractionDigits: 2,
-});
-
 export function formatUSD(amount: number): string {
-  return usdFormatter.format(amount);
+  return usd(amount * 1e6);
 }
 
 function parseGoDurationMs(raw: string): number | null {
@@ -954,7 +947,7 @@ async function mountOverview(app: HTMLElement, get: typeof fetch, theme?: ThemeC
         c.hidden = !show;
         if (show) visible++;
       }
-      countEl.textContent = `${visible} of ${cards.length} ${cards.length === 1 ? "routine" : "routines"}`;
+      countEl.textContent = `${visible} of ${plural(cards.length, "routine")}`;
       emptyMsg.hidden = visible > 0;
       if (pushURL) {
         syncOverviewQuery({ repo: selectedRepo, state: selectedState, mode: selectedMode, q: searchQuery.trim() });
diff --git a/web/src/runview.ts b/web/src/runview.ts
index 7e5e77f9..3ff10cb8 100644
--- a/web/src/runview.ts
+++ b/web/src/runview.ts
@@ -3,6 +3,7 @@
 // One run's events in a view of their own, and the scroll index that marks the rail for the rows
 // on screen. A separate mountViews leaves the room's conversation and its trim untouched.
 
+import { grouped } from "./format";
 import type { RoomEvent } from "./conn";
 import type { Views } from "./roomview";
 import { mountGallery, shotFromPayload, type Shot } from "./shots";
@@ -99,7 +100,7 @@ export function mountRunView(roomMain: HTMLElement, o: {
     }
     count++;
     through = Math.max(through, e.seq);
-    if (capped()) say(`Showing the first ${max.toLocaleString("en-US")} events of this run`);
+    if (capped()) say(`Showing the first ${grouped(max)} events of this run`);
   };
   // The live feed follows the run's seq range, whoever wrote the event, and ends at its toSeq.
   const feed = (n: FlowNode, e: RoomEvent) => {
diff --git a/web/src/settings-api.ts b/web/src/settings-api.ts
index 774d3ce0..1747ada8 100644
--- a/web/src/settings-api.ts
+++ b/web/src/settings-api.ts
@@ -5,6 +5,7 @@
 // importing the page that draws it.
 
 import { api } from "./api";
+import { plural } from "./format";
 import { blockerLine } from "./promote-blockers";
 import type { Condition, Evidence, Rate, Report } from "./settings";
 
@@ -84,8 +85,6 @@ export async function read<T>(path: string, get: typeof fetch): Promise<T> {
 // class, so a page says it once rather than on every row.
 export const LADDER_LEGEND = "29 / 46 / 61 quiet merges in a row prove a wrong-call rate under ~10 % / 6.5 % / 5 % at 95 % confidence; shown, never acted on.";
 
-const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
-
 // cleanCount is the agreed decisions (the wire's clean: shadow decisions merged unchanged, by a
 // maintainer or after one approved that exact commit) against the minimum: "3 of 5" below it, and
 // past it the count with what was needed, since "9 of 5" reads as a fraction (#629). short is the
@@ -189,7 +188,7 @@ export function conditionWords(st?: { status: { conditions?: Condition[] } }): {
         if (c.status === "False") {
           if (c.reason === "FileInvalid") return { word: "Not in sync: file invalid", tone: "bad" as Tone, message };
           const n = differences(c.message);
-          return { word: n ? `Not in sync: ${n} difference${n > 1 ? "s" : ""}` : "Not in sync", tone: "warn" as Tone, message };
+          return { word: n ? `Not in sync: ${plural(n, "difference")}` : "Not in sync", tone: "warn" as Tone, message };
         }
         if (c.status === "Unknown" && c.reason === "PolicyReadOff") return { word: "File not read", tone: "unknown" as Tone, message };
         if (c.status === "Unknown" && c.reason && Object.hasOwn(unknownWhy, c.reason)) return { word: "Not compared yet", tone: "unknown" as Tone, message };
@@ -242,7 +241,7 @@ export function fileLine(r: Report): { text: string; prominent: boolean } {
   if (sync?.status === "True") return { text: `${F} matches ${who}.`, prominent: false };
   if (sync?.status === "False") {
     const n = differences(sync.message);
-    return { text: `${F} differs from ${who}${n ? ` in ${n} place${n > 1 ? "s" : ""}` : ""}; ${who} wins.`, prominent: false };
+    return { text: `${F} differs from ${who}${n ? ` in ${plural(n, "place")}` : ""}; ${who} wins.`, prominent: false };
   }
   const why = sync?.reason && Object.hasOwn(unknownWhy, sync.reason) ? unknownWhy[sync.reason] : `${who} has no status yet`;
   return { text: `${F} has not been compared with ${who} yet (${why}).`, prominent: false };
diff --git a/web/src/settings.ts b/web/src/settings.ts
index 95385265..ad8c9648 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -13,6 +13,7 @@ import { policyPage, policiesTable, type PolicyReport } from "./policy-page";
 import { bindingEditor } from "./binding-editor";
 import type { PolicyFile } from "./policy-editor";
 import { describeGuardrails, modeMeaning } from "./policy-describe";
+import { grouped, plural } from "./format";
 import { filterField } from "./filter";
 import { decisionCounts, recentDecisions, type Recent } from "./decisions";
 import { REASONS } from "./reasons";
@@ -393,8 +394,6 @@ async function eachLimited(n: number, limit: number, fn: (i: number) => Promise<
   await Promise.all(Array.from({ length: Math.min(limit, n) }, worker));
 }
 
-const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
-
 function accountCard(href: string, title: string, purpose: string): HTMLAnchorElement {
   const a = link(href, "");
   a.className = "settings-card";
@@ -632,7 +631,7 @@ async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
       const p: RepositoryPage = { report, promotions: [], exceptions: [], you: { login: "", maintainer: false, operator: false } };
       await readRecent(p, repo, get);
       const counts = p.recent ? decisionCounts(p.recent) : undefined;
-      [counts?.automatic, counts?.wouldMerge, counts?.waited].forEach((n, j) => { cells[j + 1].replaceChildren(n === undefined ? "-" : String(n)); });
+      [counts?.automatic, counts?.wouldMerge, counts?.waited].forEach((n, j) => { cells[j + 1].replaceChildren(n === undefined ? "-" : grouped(n)); });
     });
   } catch (e) { failed(main, e); }
 }
diff --git a/web/src/skill-recs.ts b/web/src/skill-recs.ts
index f557c2a7..cba53da6 100644
--- a/web/src/skill-recs.ts
+++ b/web/src/skill-recs.ts
@@ -8,7 +8,7 @@
 
 import { api, SignInRequired } from "./api";
 import { el } from "./controls";
-import { clockTime, dayText } from "./format";
+import { clockTime, dayText, plural } from "./format";
 import { dismissRecommendation, findMore, FIND_MORE_OUTCOMES, type RecCard, type RecsResponse } from "./skills-api";
 
 export type { RecCard, RecEvidence, RecsResponse } from "./skills-api";
@@ -141,7 +141,7 @@ function findMoreControl(repo: string, data: RecsResponse, get: typeof fetch, se
     try {
       const out = await findMore(repo, get);
       if (!isCurrent()) return;
-      setNotice(out.cards.length ? `Find more added ${out.cards.length} ${out.cards.length === 1 ? "suggestion" : "suggestions"}.`
+      setNotice(out.cards.length ? `Find more added ${plural(out.cards.length, "suggestion")}.`
         : FIND_MORE_OUTCOMES[out.outcome] ?? FIND_MORE_OUTCOMES.empty, "ok");
       reload();
     } catch (err) {
diff --git a/web/src/skills.ts b/web/src/skills.ts
index dc23f753..9219ca82 100644
--- a/web/src/skills.ts
+++ b/web/src/skills.ts
@@ -7,7 +7,7 @@
 
 import { SignInRequired } from "./api";
 import { el, labelled, renderFetchError } from "./controls";
-import { absoluteTime as fmtTime, timeEl } from "./format";
+import { absoluteTime as fmtTime, plural, timeEl } from "./format";
 import { icon } from "./icons";
 import { markdown } from "./render";
 import { breadcrumb } from "./settings";
@@ -78,7 +78,7 @@ function stateLine(s: SkillView): HTMLElement {
 }
 
 function counts(s: SkillView): HTMLElement {
-  const size = s.onDefaultBranch && s.skillMDSize > 0 ? ` · ${bytes(s.skillMDSize)}, ${s.fileCount} ${s.fileCount === 1 ? "file" : "files"}` : "";
+  const size = s.onDefaultBranch && s.skillMDSize > 0 ? ` · ${bytes(s.skillMDSize)}, ${plural(s.fileCount, "file")}` : "";
   return el("p", { className: "skill-counts", textContent:
     `Offered ${s.offered} · Loaded ${s.loaded} · Last load ${s.lastLoad ? fmtTime(s.lastLoad) : "never"}${size}` });
 }
@@ -177,7 +177,7 @@ function skillDetail(repo: string, d: SkillDetailResponse, get: typeof fetch, se
   for (const r of s.roles) roles.append(el("span", { className: "chip", textContent: r }));
   const meta: [string, string | Node][] = [["Name", s.name], ["Roles", s.roles.length ? roles : "none"]];
   if (d.commit) meta.push(["Pinned at", d.commit.slice(0, 7)]);
-  if (s.onDefaultBranch && s.skillMDSize > 0) meta.push(["Size", `${bytes(s.skillMDSize)} · ${s.fileCount} ${s.fileCount === 1 ? "file" : "files"}`]);
+  if (s.onDefaultBranch && s.skillMDSize > 0) meta.push(["Size", `${bytes(s.skillMDSize)} · ${plural(s.fileCount, "file")}`]);
   doc.append(facts("skill-meta", meta));
   if (d.text) doc.append(skillBody(splitFrontMatter(d.text).body));
   else if (!s.onDefaultBranch) doc.append(el("p", { className: "skill-state", textContent: "SKILL.md is not on the default branch any more." }));
diff --git a/web/src/step.ts b/web/src/step.ts
index ba600477..8399d26b 100644
--- a/web/src/step.ts
+++ b/web/src/step.ts
@@ -6,6 +6,7 @@
 // each row in as it lands and out as it leaves, so a step of thousands of calls costs
 // constant time per event (a rescan per event made a 5,000-event replay take a minute).
 
+import { plural } from "./format";
 import { span } from "./duration";
 
 export interface StepCall {
@@ -65,7 +66,7 @@ export interface StepLine {
 }
 
 export function stepLine(t: StepTally): StepLine {
-  if (t.calls === 0) return { head: `${t.quiet} ${t.quiet === 1 ? "change" : "changes"}`, exceptions: "", duration: "" };
+  if (t.calls === 0) return { head: plural(t.quiet, "change"), exceptions: "", duration: "" };
   const one = t.calls === 1;
   const noun = t.tools === 0 ? (one ? "command" : "commands") : (one ? "tool call" : "tool calls");
   const exceptions = [[t.rejected, "rejected"], [t.failed, "failed"]].filter(([k]) => (k as number) > 0)
diff --git a/web/src/strip.ts b/web/src/strip.ts
index faa6aebf..b974edd4 100644
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -13,13 +13,13 @@
 import type { Snapshot, Viewer } from "./conn";
 import { el, shortPrincipal } from "./controls";
 import { span } from "./duration";
-import { absoluteTime, timeEl } from "./format";
+import { absoluteTime, timeEl, usd } from "./format";
 import { statusIcon } from "./icons";
 import type { Pulse } from "./liveness";
 import { mergeMode } from "./policy";
 import type { Latest } from "./room-state";
 import { type RunStatus, statusLine } from "./run-status";
-import { ago, safeLink, spendWords, summaryRepository, type Summary, usd } from "./summary";
+import { ago, safeLink, spendWords, summaryRepository, type Summary } from "./summary";
 
 export { shortPrincipal };
 
diff --git a/web/src/summary.ts b/web/src/summary.ts
index 99f8be34..347fb9ac 100644
--- a/web/src/summary.ts
+++ b/web/src/summary.ts
@@ -10,6 +10,7 @@ import { api, type NeedItem } from "./api";
 import type { RoomEvent } from "./conn";
 import { approvalAnchor, el } from "./controls";
 import { ago as durationAgo } from "./duration";
+import { usd } from "./format";
 
 export interface RunModel { run: string; model?: string; effort?: string }
 export interface RunSkills { run: string; role?: string; commit?: string; loaded: string[]; offered: number; stoppedAfterLoad?: string[] }
@@ -280,11 +281,6 @@ export function focusApproval(id: string): boolean {
   return true;
 }
 
-// usd is micro-dollars as dollars and cents: "$8.42".
-export function usd(micro: number): string {
-  return `$${(micro / 1e6).toFixed(2)}`;
-}
-
 // spendWords is what the room says about its dollars (CD23): the figure while the task runs and once
 // the factory has claimed it final, "spend settling" while a finished task's figure may still move,
 // and "spend unpriced" when the meter priced none of its runs — the case where no final figure is ever
diff --git a/web/src/view.ts b/web/src/view.ts
index 79bdb321..4b553dac 100644
--- a/web/src/view.ts
+++ b/web/src/view.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { plural } from "./format";
 import { api, nav, SignInRequired } from "./api";
 import { type AutoRefreshOptions, mountAutoRefresh } from "./autorefresh";
 import { icon } from "./icons";
@@ -269,7 +270,7 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
   showClosed.textContent = "show closed";
   showClosed.onclick = () => closed.input.click();
   hint.append(hintText, " — ", showClosed);
-  const ended = (n: number) => `${n} ${n === 1 ? "room" : "rooms"} ended in the last ${closedDays} days`;
+  const ended = (n: number) => `${plural(n, "room")} ended in the last ${closedDays} days`;
   const showHint = () => {
     hint.hidden = closed.input.checked || closedN <= 0;
     hintText.textContent = ended(closedN);
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/format.test.ts test/one-form.test.ts test/projects.test.ts)
```

Expected:

```text
Tests 50 passed (50)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/class-card.ts web/src/coordination.ts web/src/evidence.ts web/src/filter.ts web/src/flow.ts web/src/format.ts web/src/needs.ts web/src/newtask.ts web/src/policy-page.ts web/src/profile.ts web/src/projects.ts web/src/promote-blockers.ts web/src/rail.ts web/src/room-lessons.ts web/src/rooms-table.ts web/src/routines.ts web/src/runview.ts web/src/settings-api.ts web/src/settings.ts web/src/skill-recs.ts web/src/skills.ts web/src/step.ts web/src/strip.ts web/src/summary.ts web/src/view.ts web/test/format.test.ts web/test/one-form.test.ts web/test/projects.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): give money and counts one form"
```

---

## PR 2: name a person, copy text and link out one way

### Task 4: One name for a person

**Requirement:** S3. A person read as `human:2918…`, a bare login or `@login`.

`personName` never takes an id for a GitHub login. A cut id has its full form on hover and for a screen reader.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/approval-memory.ts`
- Modify: `web/src/chat.ts`
- Modify: `web/src/class-card.ts`
- Modify: `web/src/controls.ts`
- Modify: `web/src/lessons.ts`
- Create: `web/src/person.ts`
- Modify: `web/src/rail.ts`
- Modify: `web/src/room-lessons.ts`
- Modify: `web/src/room-state.ts`
- Modify: `web/src/room.ts`
- Modify: `web/src/roomview.ts`
- Modify: `web/src/routine-detail.ts`
- Modify: `web/src/run-setup.ts`
- Modify: `web/src/skills.ts`
- Modify: `web/src/strip.ts`
- Modify: `web/src/team-panel.ts`
- Test: `web/test/chat.test.ts`
- Test: `web/test/class-card.test.ts`
- Test: `web/test/composer.test.ts`
- Test: `web/test/controls.test.ts`
- Test: `web/test/one-form.test.ts`
- Create: `web/test/person.test.ts`
- Test: `web/test/rail.test.ts`
- Test: `web/test/room.test.ts`
- Test: `web/test/routines.test.ts`
- Test: `web/test/run-setup.test.ts`
- Test: `web/test/skills.test.ts`
- Test: `web/test/strip.test.ts`
- Test: `web/test/team-panel.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: `person.ts`: `personName(p, you?)`, and the additions `personOf`, `personEl`, `personNodes`, `namePeople`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/chat.test.ts b/web/test/chat.test.ts
index faa27abe..0486e26c 100644
--- a/web/test/chat.test.ts
+++ b/web/test/chat.test.ts
@@ -180,7 +180,7 @@ describe("ChatView markers and system lines", () => {
   it("renders a participant change as a subtle system line", () => {
     const { el } = view([ev(1, "participant", { principal: "agent:ikely2yk", change: "left", role: "implementer" }, { kind: "system", id: "system:room-broker" })]);
     const s = el.querySelector(".sys")!;
-    expect(s.textContent).toContain("agent:ikely2yk");
+    expect(s.textContent).toContain("ikely2yk");
     expect(s.textContent).toContain("left");
   });
   it("keeps an unknown type visible behind a toggle", () => {
@@ -878,6 +878,15 @@ describe("liveTail", () => {
   });
 });
 
+it("names a person by the login the room knows", () => {
+  const el = document.createElement("div");
+  const v = new ChatView(el, undefined, undefined, undefined, undefined, (p) => (p === "human:291847362183" ? "lea" : undefined));
+  v.apply(ev(1, "message", { kind: "chat", text: "hi", delivery: "none" }, { kind: "human", id: "human:291847362183" }));
+  v.apply(ev(2, "driver", { from: "system:factory", to: "human:291847362183" }, { kind: "system", id: "system:room-broker" }));
+  expect(el.querySelector(".who")?.textContent).toBe("@lea");
+  expect(el.querySelector(".sys")?.textContent).toContain("driver: the factory → @lea");
+});
+
 describe("day separators", () => {
   const on = (seq: number, day: number, type = "message"): RoomEvent =>
     ({ ...ev(seq, type, type === "message" ? { kind: "chat", text: `m${seq}`, delivery: "none" } : { callId: `c${seq}`, tool: "terminal", args: {} }), ts: `2024-10-0${day}T12:00:00Z` });
diff --git a/web/test/class-card.test.ts b/web/test/class-card.test.ts
index 51dd3a3b..aecbf357 100644
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -150,7 +150,7 @@ describe("a class card", () => {
     p.exceptions[0].expiresAt = "2026-12-08T09:00:00Z";
     const now = () => Date.parse("2026-11-10T00:00:00Z");
     const c = classCard(p.report.classes[0], { ...ctx(p), now });
-    expect(c.textContent).toContain("Promotion requested by me 1 d ago: pull request opened #7 (threshold 20)");
+    expect(c.textContent).toContain("Promotion requested by @me 1 d ago: pull request opened #7 (threshold 20)");
     expect(c.querySelector(".class-promotions time")?.getAttribute("datetime")).toBe("2026-11-09");
     const until = c.querySelector(".class-exceptions time")!;
     expect(c.querySelector(".class-exceptions")?.textContent).toContain(` until ${until.textContent}.`);
diff --git a/web/test/composer.test.ts b/web/test/composer.test.ts
index 340a9696..b9f5144a 100644
--- a/web/test/composer.test.ts
+++ b/web/test/composer.test.ts
@@ -258,7 +258,7 @@ describe("the steer cue and the driver request", () => {
 
   it("asks a human holder at once and names them in the inline steer cue", () => {
     const c = both("human:a");
-    expect(c.q(".steer-cue").textContent).toBe("human:a drives this room — your note queues for them to steer, or waits for the next run. Request the driver token under Session › Driver.");
+    expect(c.q(".steer-cue").textContent).toBe("a drives this room — your note queues for them to steer, or waits for the next run. Request the driver token under Session › Driver.");
     c.request.click();
     expect(c.acts()).toEqual([{ kind: "driver_request" }]);
     expect(c.root.querySelector(".confirm-note")).toBeNull();
@@ -308,7 +308,7 @@ describe("Now (next step) under a system holder", () => {
   it.each([
     [{ result: "delivered", runId: "r1", ref: 8 }, "ok", "Your steer is on its way: the agent reads it at its next step."],
     [{ result: "queued", reason: "steer_cap", ref: 8 }, "queued", "Steer limit reached for this run (10): your note is queued for the next run instead."],
-    [{ result: "queued", holder: "human:291847362183", ref: 8 }, "queued", "human:2918… drives this room now: your note is queued; they can steer it, or it waits for the next run."],
+    [{ result: "queued", holder: "human:291847362183", ref: 8 }, "queued", "2918… drives this room now: your note is queued; they can steer it, or it waits for the next run."],
     [{ result: "queued", ref: 8 }, "queued", "The agent could not be steered just now: your note is queued for the next run."],
   ])("says what became of it in the one receipt: %o", (result, tone, words) => {
     const c = steerable();
diff --git a/web/test/controls.test.ts b/web/test/controls.test.ts
index 6de6fece..32a7fc94 100644
--- a/web/test/controls.test.ts
+++ b/web/test/controls.test.ts
@@ -151,7 +151,7 @@ describe("mountControls", () => {
     expect([...c.dock.querySelectorAll<HTMLInputElement>('input[name="delivery"]')].every((r) => !r.disabled)).toBe(true);
     const cue = c.dock.querySelector<HTMLElement>(".steer-cue")!;
     expect(cue.hidden).toBe(false);
-    expect(cue.textContent).toContain("human:a");
+    expect(cue.textContent).toMatch(/^a drives this room/);
     c.field<HTMLTextAreaElement>("text").value = "queue for holder";
     c.btn("message")!.click();
     expect(c.acts()).toEqual([{ kind: "steer_now", text: "queue for holder" }]);
@@ -173,9 +173,9 @@ describe("mountControls", () => {
     c.controls.refresh();
     expect(shown(c.radio("now"))).toBe(false);
     expect(cue.hidden).toBe(false);
-    expect(cue.textContent).toContain("human:c");
+    expect(cue.textContent).toMatch(/^c drives this room/);
     expect(c.field<HTMLTextAreaElement>("text").value).toBe("steer this");
-    expect(c.deliveryNotice()).toContain("human:c");
+    expect(c.deliveryNotice()).toContain("your note for c.");
     expect(c.notices).toEqual([]);
   });
 
@@ -353,7 +353,7 @@ describe("mountControls", () => {
     const cue = c.dock.querySelector<HTMLElement>(".steer-cue")!;
     expect(shown(c.radio("now"))).toBe(false);
     expect(cue.hidden).toBe(false);
-    expect(cue.textContent).toContain("human:a");
+    expect(cue.textContent).toMatch(/^a drives this room/);
     expect(cue.textContent).toContain("Session › Driver");
     // Once viewer becomes driver, the inline cue hides and Now (next step) appears.
     c.state.apply({ ...queued(1, "human:a", ""), type: "driver", payload: { from: "human:a", to: "human:b", epoch: 5, reason: "given" } });
@@ -499,13 +499,13 @@ describe("the control groups", () => {
     c.state.apply({ ...queued(2, "system:room-broker", ""), type: "participant", payload: { principal: "human:999999999999", change: "joined", role: "watcher" } });
     c.controls.refresh();
     const holder = c.root.querySelector(".driver-holder")!;
-    expect(holder.textContent).toBe("driver: human:2918…");
+    expect(holder.textContent).toBe("driver: 2918…");
     expect(holder.querySelector("[title]")?.getAttribute("title")).toBe("human:291847362183");
     const member = c.root.querySelector(".members li")!;
-    expect(member.textContent).toBe("human:9999… · watcher");
+    expect(member.textContent).toBe("9999… · watcher");
     expect(member.querySelector("[title]")?.getAttribute("title")).toBe("human:999999999999");
     const item = c.root.querySelector(".queue li")!;
-    expect(item.textContent).toMatch(/^#1 human:2918…: go/);
+    expect(item.textContent).toMatch(/^#1 2918…: go/);
     expect(item.querySelector("[title]")?.getAttribute("title")).toBe("human:291847362183");
     const mine = setup(you("human:a", "owner"));
     expect(mine.root.querySelector(".driver-holder")!.textContent).toBe("driver: you");
@@ -549,7 +549,7 @@ describe("the control groups", () => {
     const o = mountOwner();
     o.state.apply(ev(2, "participant", { principal: hostile, change: "joined", role: "collaborator", approver: true }));
     o.controls.refresh();
-    expect(o.root.querySelector("ul.members")?.textContent).toBe("human:<img… · collaborator · approver");
+    expect(o.root.querySelector("ul.members")?.textContent).toBe("<img… · collaborator · approver");
     expect(o.root.querySelector("ul.members [title]")?.getAttribute("title")).toBe(hostile); // the full id, as text
     expect(o.root.querySelector("img")).toBeNull();
     const c = setup(you("human:c", "collaborator"));
@@ -748,7 +748,7 @@ describe("mountComposer", () => {
     expect(shown(c.radio("now"))).toBe(false);
     expect(fourEyes().hidden).toBe(true);
     expect(c.dock.querySelector<HTMLElement>(".steer-cue")!.hidden).toBe(false);
-    expect(c.dock.querySelector<HTMLElement>(".steer-cue")!.textContent).toContain("human:a");
+    expect(c.dock.querySelector<HTMLElement>(".steer-cue")!.textContent).toMatch(/^a drives this room/);
     text.value = "for driver";
     send.click();
     expect(c.acts().at(-1)).toEqual({ kind: "steer_now", text: "for driver" });
diff --git a/web/test/one-form.test.ts b/web/test/one-form.test.ts
index 9c951fcd..996118b9 100644
--- a/web/test/one-form.test.ts
+++ b/web/test/one-form.test.ts
@@ -9,6 +9,7 @@ const files = readdirSync(src).filter((f) => f.endsWith(".ts"));
 const rules: [what: string, pattern: RegExp, home: string[]][] = [
   ["a date formatted by hand", /toLocale(Date|Time)?String\(|Intl\.DateTimeFormat/, ["format.ts"]],
   ["an amount formatted by hand", /Intl\.NumberFormat|1e6\)\.toFixed/, ["format.ts"]],
+  ["a principal cut by hand", /shortPrincipal|idTail|replace\("human:"/, ["person.ts"]],
   ["a count that agrees by hand", /=== 1 \? ""|(const|function) plural\b/, ["format.ts"]],
 ];
 
diff --git a/web/test/person.test.ts b/web/test/person.test.ts
new file mode 100644
index 00000000..87c806f2
--- /dev/null
+++ b/web/test/person.test.ts
@@ -0,0 +1,37 @@
+import { describe, expect, it } from "vitest";
+import { namePeople, personEl, personName, personOf } from "../src/person";
+
+describe("personName", () => {
+  it.each([
+    ["the viewer", { principal: "human:291847362183", login: "lea" }, "you"],
+    ["a login the page knows", { principal: "human:999999999999", login: "lea" }, "@lea"],
+    ["a login that already has its @", { principal: "human:999999999999", login: "@lea" }, "@lea"],
+    ["a login alone", { login: "lea" }, "@lea"],
+    ["a GitHub principal", { principal: "github:lea" }, "@lea"],
+    ["a long id with no login", { principal: "human:999999999999" }, "9999…"],
+    ["a short id", { principal: "human:alice" }, "alice"],
+    ["a run", { principal: "agent:ikely2yk" }, "ikely2yk"],
+    ["the factory", { principal: "system:factory" }, "the factory"],
+    ["a system the page has no name for", { principal: "system:other" }, "other"],
+    ["nobody named", {}, "someone"],
+  ])("%s", (_, p, want) => {
+    expect(personName(p, "human:291847362183")).toBe(want);
+    expect(want).not.toContain("human:");
+  });
+});
+
+it("renames a person once their login is known, and keeps the whole id on hover", () => {
+  const root = document.createElement("div");
+  root.append(personEl("human:999999999999"));
+  expect(root.textContent).toBe("9999…");
+  namePeople(root, (p) => (p === "human:999999999999" ? "lea" : undefined));
+  expect([root.textContent, root.querySelector("span")!.title]).toEqual(["@lea", "human:999999999999"]);
+});
+
+it("a hostile login stays text", () => {
+  const s = personEl("human:1", { login: "<img src=x onerror=alert(1)>" });
+  expect(s.querySelector("img")).toBeNull();
+});
+
+it("reads a principal and a bare login alike", () =>
+  expect([personOf("github:lea"), personOf("lea"), personOf("system:scheduler")]).toEqual(["@lea", "@lea", "the scheduler"]));
diff --git a/web/test/rail.test.ts b/web/test/rail.test.ts
index ca2210dd..7c81e0b0 100644
--- a/web/test/rail.test.ts
+++ b/web/test/rail.test.ts
@@ -265,7 +265,7 @@ describe("rail", () => {
     const { rail } = mount();
     rail.set({ nodes: [node({ startedBy: "github:ana" })] }, "Implementing", now);
     rail.el.querySelector<HTMLButtonElement>("li.rail-node button")!.focus();
-    expect(card(rail).textContent).toContain("started by ana");
+    expect(card(rail).textContent).toContain("started by @ana");
   });
 
   describe("the models line", () => {
diff --git a/web/test/room.test.ts b/web/test/room.test.ts
index 1d15f041..fa5d239e 100644
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -527,7 +527,7 @@ describe("the room page", () => {
     p.app.querySelector<HTMLButtonElement>('[data-act="driver_give"]')!.click();
     const give = p.last().sent.at(-1) as { clientSeq: number };
     p.last().recv(event(1, "driver", { from: "human:a", to: "human:c", epoch: 2, reason: "given" }));
-    const handed = "You no longer hold the driver token: sending now queues your note for human:c.";
+    const handed = "You no longer hold the driver token: sending now queues your note for c.";
     expect(beside()).toBe(handed);
     p.last().recv({ type: "ack", clientSeq: give.clientSeq, seq: 1 });
     expect(beside()).toBe(handed);
@@ -573,7 +573,7 @@ describe("the room page", () => {
     const text = p.app.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!;
     const send = p.app.querySelector<HTMLButtonElement>('[data-act="message"]')!;
     p.last().recv(event(1, "driver", { from: "human:a", to: "human:c", epoch: 2, reason: "taken" }));
-    const handed = "You no longer hold the driver token: sending now queues your note for human:c.";
+    const handed = "You no longer hold the driver token: sending now queues your note for c.";
     expect(notice()).toBe(handed);
     text.value = "for the driver, then";
     send.click();
@@ -649,7 +649,7 @@ describe("the room page", () => {
     expect(panel().querySelector("h2")?.textContent).toBe("Waiting for an approver");
     expect(p.app.querySelector("h1")?.textContent).toBe("Room 3kq7x2ma");
     expect(p.phase()).toBe("Open");
-    expect(p.app.querySelector(".rail .setup-driver .workflow-value")?.textContent).toBe("human:a");
+    expect(p.app.querySelector(".rail .setup-driver .workflow-value")?.textContent).toBe("a");
     expect(p.app.querySelector(".summary-error")?.textContent).toMatch(/unavailable/);
     p.last().recv(event(1, "message", { kind: "chat", text: "still flowing", delivery: "none" }));
     expect(p.app.querySelector(".view-chat")!.textContent).toContain("still flowing");
@@ -742,8 +742,8 @@ describe("the room page", () => {
     expect(text.value).toBe("turn left");
     expect(now.closest("label")!.hidden).toBe(true);
     expect(now.getAttribute("aria-describedby")).toBe("delivery-notice delivery-hint");
-    expect(dock.querySelector("#delivery-notice")?.textContent).toContain("human:c");
-    expect(dock.querySelector<HTMLElement>(".steer-cue")?.textContent).toContain("human:c");
+    expect(dock.querySelector("#delivery-notice")?.textContent).toContain("your note for c.");
+    expect(dock.querySelector<HTMLElement>(".steer-cue")?.textContent).toMatch(/^c drives this room/);
     expect((dock.querySelector('button[data-act="message"]') as HTMLButtonElement).disabled).toBe(false);
   });
 
@@ -1319,7 +1319,7 @@ describe("the room page", () => {
     p.last().recv({ type: "transient", presence: [{ principal: "human:alice", login: "alice" }] });
     expect(p.app.querySelector(".chip-presence")).toBeNull();
 
-    // Another teammate joins: renders Watching now: @alice, @bob.
+    // Another teammate joins: renders Watching now: you, @bob.
     p.last().recv({
       type: "transient",
       presence: [
@@ -1327,7 +1327,7 @@ describe("the room page", () => {
         { principal: "human:bob", login: "bob" },
       ],
     });
-    expect(p.app.querySelector(".page-header .chip-presence")?.textContent).toBe("Watching now: @alice, @bob");
+    expect(p.app.querySelector(".page-header .chip-presence")?.textContent).toBe("Watching now: you, @bob");
 
     // Untrusted login and unlinked principal fallback are rendered safely via textContent.
     p.last().recv({
@@ -1338,7 +1338,7 @@ describe("the room page", () => {
         { principal: "human:291847362183" },
       ],
     });
-    expect(p.app.querySelector(".page-header .chip-presence")?.textContent).toBe("Watching now: @alice, @<img src=x onerror=alert(1)>, human:2918…");
+    expect(p.app.querySelector(".page-header .chip-presence")?.textContent).toBe("Watching now: you, @<img src=x onerror=alert(1)>, 2918…");
     expect(p.app.querySelector(".strip img")).toBeNull();
 
     // Teammates leave: back to only `you`, strip hides.
diff --git a/web/test/routines.test.ts b/web/test/routines.test.ts
index eaa5d02c..8c1f97a5 100644
--- a/web/test/routines.test.ts
+++ b/web/test/routines.test.ts
@@ -479,8 +479,8 @@ describe("routine detail and security", () => {
     expect(app.querySelector(".routine-detail-facts")?.textContent).toContain(`schedule: ${formatCronFact("0 7 * * *")}`);
     expect(app.querySelector('a.routine-mono[href="/r/3kq7x2ma"]')).not.toBeNull();
     expect(app.querySelector('a.routine-mono[href="https://github.com/Smana/cloud-native-ref/pull/42"]')).not.toBeNull();
-    expect(app.querySelector('span[title="github:Smana"]')?.textContent).toBe("Smana");
-    expect(app.querySelector('span[title="system:scheduler"]')?.textContent).toBe("Scheduler");
+    expect(app.querySelector('span[title="github:Smana"]')?.textContent).toBe("@Smana");
+    expect(app.querySelector('span[title="system:scheduler"]')?.textContent).toBe("the scheduler");
 
     // Skip diagnostics.
     expect(app.textContent).toContain("open_cap");
diff --git a/web/test/run-setup.test.ts b/web/test/run-setup.test.ts
index 75893b2b..629da85f 100644
--- a/web/test/run-setup.test.ts
+++ b/web/test/run-setup.test.ts
@@ -71,14 +71,14 @@ describe("run setup", () => {
     expect(rowText(mount(), "setup-data")).toBe("internal — the runs use self-hosted models only, with no egress");
     expect(rowText(mount(input({ snap: { ...snap, dataClass: "public" } })), "setup-data")).toBe("public — the runs may use external model providers");
   });
-  // Run setup is the fact's one home: the whole id, in mono, never only in a tooltip.
-  it("names the driver: you, the factory, or the whole id", () => {
+  // A cut id has the whole one beside it for assistive technology, never only in a tooltip.
+  it("names the driver: you, the factory, a login, or a short id", () => {
     expect(rowText(mount(), "setup-driver")).toBe("you");
     expect(rowText(mount(input({ driver: "system:factory" })), "setup-driver")).toBe("the factory");
     const other = mount(input({ driver: "human:999999999999" }));
-    expect(rowText(other, "setup-driver")).toBe("human:999999999999");
-    expect(other.el.querySelector(".setup-driver .workflow-value code")?.textContent).toBe("human:999999999999");
-    expect(other.el.querySelector(".setup-driver [title]")).toBeNull();
+    expect(other.el.querySelector(".setup-driver .principal")?.textContent).toBe("9999…");
+    expect(other.el.querySelector(".setup-driver .sr-only")?.textContent).toBe("human:999999999999");
+    expect(rowText(mount(input({ driver: "human:999999999999", driverLogin: "lea" })), "setup-driver")).toBe("@lea");
   });
   it("puts agent-written facts in as text", () => {
     const evil = "<img src=x onerror=alert(1)>";
diff --git a/web/test/skills.test.ts b/web/test/skills.test.ts
index 3211c805..f28174da 100644
--- a/web/test/skills.test.ts
+++ b/web/test/skills.test.ts
@@ -87,7 +87,7 @@ describe("Skills tab", () => {
 
     expect(app.textContent).toContain("Not offered: SKILL.md is over 32 KiB");
     expect(app.textContent).toContain("Not offered: its SKILL.md or description looks like it holds a secret");
-    expect(app.textContent).toContain("Stopped by bob");
+    expect(app.textContent).toContain("Stopped by @bob");
     expect(app.querySelector("b")).toBeNull(); // the reason is text, not HTML
     expect(app.textContent).toContain("<b>wrong</b> target");
     expect(app.textContent).toContain("No longer on the default branch");
@@ -101,7 +101,7 @@ describe("Skills tab", () => {
     const app = document.createElement("div");
     await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
     const line = app.querySelector(".skill-state")?.textContent ?? "";
-    expect(line).toMatch(/^Stopped by bob\.$/);
+    expect(line).toMatch(/^Stopped by @bob\.$/);
   });
 
   it("asks for a reason, posts the stop and reloads", async () => {
@@ -345,8 +345,8 @@ describe("Skills tab", () => {
       { action: "resume", actor: "alice", reason: "", at: "2026-12-22T09:00:00Z" },
     ]));
     const items = [...app.querySelectorAll(".skill-history li")].map((li) => li.textContent);
-    expect(items[0]).toMatch(/^Stopped by bob on .*: wrong target$/);
-    expect(items[1]).toMatch(/^Resumed by alice on /);
+    expect(items[0]).toMatch(/^Stopped by @bob on .*: wrong target$/);
+    expect(items[1]).toMatch(/^Resumed by @alice on /);
   });
 });
 
diff --git a/web/test/strip.test.ts b/web/test/strip.test.ts
index 0f829da7..0720309a 100644
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -1,7 +1,7 @@
 import { readdirSync, readFileSync } from "node:fs";
 import { join } from "node:path";
 import { afterEach, describe, expect, it, vi } from "vitest";
-import { budgetMeter, firstSentence, fmtTokens, mountStrip, plainText, shortPrincipal, type StripInput } from "../src/strip";
+import { budgetMeter, firstSentence, fmtTokens, mountStrip, plainText, type StripInput } from "../src/strip";
 import type { Summary } from "../src/summary";
 
 const summary = (over: Partial<Summary["status"]> = {}): Summary => ({
@@ -625,10 +625,6 @@ describe("formatting", () => {
     expect(h.querySelector(".chip-budget .meter-bar")).toBeNull();
     expect(h.querySelector<HTMLElement>(".chip-budget")!.title).toBe("");
   });
-  it("shortens a principal and keeps a short one", () => {
-    expect(shortPrincipal("human:291847362183")).toBe("human:2918…");
-    expect(shortPrincipal("system:factory")).toBe("system:factory");
-  });
 });
 
 
diff --git a/web/test/team-panel.test.ts b/web/test/team-panel.test.ts
index aca3e4f7..1d857939 100644
--- a/web/test/team-panel.test.ts
+++ b/web/test/team-panel.test.ts
@@ -102,7 +102,7 @@ describe("TeamPanel rendering", () => {
     expect(msgs[1].querySelector("img")).toBeNull();
     expect(msgs[1].textContent).toContain("<img src=x onerror=alert(1)>");
 
-    expect(msgs[2].querySelector(".team-author")?.textContent).toBe("@carol");
+    expect(msgs[2].querySelector(".team-author")?.textContent).toBe("carol");
     expect(msgs[2].querySelector(".team-via")?.textContent).toBe("via CLI");
     expect(t.counts.at(-1)).toBe(3);
 
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/chat.test.ts test/class-card.test.ts test/composer.test.ts test/controls.test.ts test/one-form.test.ts test/person.test.ts test/rail.test.ts test/room.test.ts test/routines.test.ts test/run-setup.test.ts test/skills.test.ts test/strip.test.ts test/team-panel.test.ts)
```

Expected:

```text
FAIL  test/chat.test.ts > names a person by the login the room knows
FAIL  test/class-card.test.ts > a class card > lists the class's own promotion and exception inside it
FAIL  test/composer.test.ts > Now (next step) under a system holder > says what became of it in the one receipt: { result: 'queued', …(2) }
FAIL  test/composer.test.ts > the steer cue and the driver request > asks a human holder at once and names them in the inline steer cue
FAIL  test/controls.test.ts > mountComposer > unifies Now (next step) and Next run behind one Send button under system:factory with four-eyes notice
... and 18 more
Tests 22 failed | 528 passed (550)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 982d54bb..eb08d122 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -432,7 +432,7 @@ bottom:
   a run starts or ends. It holds the Workflow card (name, Will run, cost ceiling, How it was
   chosen), the merge policy fold, then the run (`Run` or `Last run`: its id in mono, model,
   effort), the data class in words ("public — the runs may use external model providers"), who
-  drives ("you", "the factory", or the whole principal in mono), the skills each run loaded (ids
+  drives (Names, below), the skills each run loaded (ids
   in mono, their `Stop offering <skill>` buttons, secondary) and the lessons recalled; a run that
   recalled none says nothing, and none at all renders no lessons block.
 - **Links** (`section.rail-links`, fixed): the issue, the PR, a routine without a Workflow card,
@@ -516,6 +516,11 @@ an agent runs, and the newest room event is younger than `QUIET_AFTER_MS` (2 min
 Under `prefers-reduced-motion: reduce` none of these move: the dot is static and only the ages
 tick.
 
+### Names
+A person is `personName` (`web/src/person.ts`): "you", else `@login`, else the first four characters of the
+id. The kind a principal starts with (`human:`) is never shown; the whole id is the title, and sits beside
+a cut one for assistive technology. A login can arrive after the row: `namePeople` renames what is drawn.
+
 ### Dates and durations
 A date has one absolute form, in the reader's zone: `25 Dec, 08:15`, with the year when it is not this
 one (`absoluteTime`, `web/src/format.ts`). `timeText` is what a page shows: a past instant is relative
diff --git a/web/src/approval-memory.ts b/web/src/approval-memory.ts
index 1d7c2cd9..11983ffa 100644
--- a/web/src/approval-memory.ts
+++ b/web/src/approval-memory.ts
@@ -9,6 +9,7 @@
 import { api } from "./api";
 import { button, el } from "./controls";
 import { timeText } from "./format";
+import { personOf } from "./person";
 
 // Grant is one grant as GET /api/approval-memory/grants lists it.
 export interface Grant {
@@ -236,7 +237,7 @@ function row(g: Grant, act: (g: Grant, action: string) => Promise<void>, get: ty
   head.append(title, " ", pill, " ", idCode);
 
   const facts = el("div", { className: "grant-facts" });
-  facts.append(`from #${g.originPR} by ${g.createdBy} \u00b7 expires `, timeText(g.expiresAt), " \u00b7 last used ", g.lastUsedAt ? timeText(g.lastUsedAt) : "never");
+  facts.append(`from #${g.originPR} by ${personOf(g.createdBy)} \u00b7 expires `, timeText(g.expiresAt), " \u00b7 last used ", g.lastUsedAt ? timeText(g.lastUsedAt) : "never");
   if (g.lastUsedPR) facts.append(` on #${g.lastUsedPR}`);
 
   const actions = el("div", { className: "grant-actions" });
diff --git a/web/src/chat.ts b/web/src/chat.ts
index d0af5325..1067834c 100644
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -18,6 +18,7 @@ import { icon, type IconName } from "./icons";
 import { maxRows } from "./limits";
 import { span } from "./duration";
 import { clockEl, setDay } from "./format";
+import { personName, personNodes } from "./person";
 import type { Pulse } from "./liveness";
 import type { Latest } from "./room-state";
 import { screenshotCard, shotFromPayload, type Shot } from "./shots";
@@ -159,13 +160,6 @@ function redacted(ev: RoomEvent): HTMLElement | null {
   return ev.redactions?.length ? el("div", "redacted", `redacted: ${ev.redactions.join(", ")}`) : null;
 }
 
-// idTail is a principal without its kind; a long human id keeps its first four characters.
-export function idTail(id: string): string {
-  const i = id.indexOf(":");
-  const tail = id.slice(i + 1);
-  return id.startsWith("human:") && tail.length > 8 ? `${tail.slice(0, 4)}…` : tail;
-}
-
 // actorGlyph is an actor's mark beside its name: its role's glyph, the rail's own (glyphs.ts), a
 // person for a human and the pipeline's branch for a system actor (the factory, the broker). A mark
 // in ink, not a colour: on this page colour means state (DESIGN.md).
@@ -177,26 +171,28 @@ export function actorGlyph(actor: RoomEvent["actor"]): GlyphName {
 
 // actorName is how the conversation names an actor: "you" for the viewer, else its room role
 // and short id. The rail's steer card names a steerer the same way.
-export function actorName(actor: RoomEvent["actor"], you?: string): string {
-  return actor.id === you ? "you" : actor.role ? `${actor.role} · ${idTail(actor.id)}` : idTail(actor.id);
+export function actorName(actor: RoomEvent["actor"], you?: string, login?: string): string {
+  const name = personName({ principal: actor.id, login }, you);
+  return actor.role && name !== "you" ? `${actor.role} · ${name}` : name;
 }
 
 // who names the actor with actorName, the full id as the title, after its role's glyph. A name that
 // cuts the id (a long human id, "alic…") has the whole id beside it for assistive tech: never in
 // a tooltip only.
-function who(ev: RoomEvent, you?: string): (HTMLElement | SVGSVGElement)[] {
+function who(ev: RoomEvent, you?: string, login?: string): (HTMLElement | SVGSVGElement)[] {
   const id = ev.actor.id;
-  const name = actorName(ev.actor, you);
-  const w = el("span", "who", name);
-  w.title = id;
+  const name = actorName(ev.actor, you, login);
   const mark = glyph(actorGlyph(ev.actor));
   mark.classList.add("actor-glyph");
-  return name.includes("…") ? [mark, w, el("span", "sr-only who-id", id)] : [mark, w];
+  if (!ev.actor.role) return [mark, ...personNodes(id, { you, login, cls: "who" })];
+  const w = el("span", "who", name);
+  w.title = id;
+  return [mark, w];
 }
 
 // whoText is who as one string, for a summary line.
 function whoText(ev: RoomEvent): string {
-  return ev.actor.role ? `${ev.actor.role} · ${idTail(ev.actor.id)}` : ev.actor.id;
+  return actorName(ev.actor);
 }
 
 // A brief shorter than this reads whole: only the long boilerplate folds.
@@ -222,13 +218,13 @@ export function briefPurpose(text: string): string {
 }
 
 // bubble renders a message as the agent's or human's prose, folded when long (clip.ts).
-function bubble(ev: RoomEvent, clips: Clips, you?: string): HTMLElement {
+function bubble(ev: RoomEvent, clips: Clips, you?: string, login?: string): HTMLElement {
   const p = ev.payload ?? {};
   const row = el("article", `msg from-${cls(ev.actor.kind)}`);
   row.dataset.at = ev.ts;
   row.dataset.seq = String(ev.seq);
   const head = el("header", "msg-head");
-  head.append(...who(ev, you));
+  head.append(...who(ev, you, login));
   const delivery = deliveryChip(p);
   if (delivery) head.append(delivery);
   const change = kindChip(ev);
@@ -446,15 +442,16 @@ function usedNotes(refs: unknown, by: string): string {
 }
 
 // sysline renders membership and coordination as a subtle single line.
-function sysline(ev: RoomEvent): HTMLElement {
+function sysline(ev: RoomEvent, name: (principal: string) => string): HTMLElement {
   const p = ev.payload ?? {};
+  const named = (v: unknown) => (typeof v === "string" && v ? name(v) : "?");
   let text: string;
   switch (ev.type) {
     case "participant":
-      text = `${p.principal ?? "?"} ${p.change ?? "?"}${p.role && p.change !== "left" ? " as " + p.role : ""}${p.approver ? " (approver)" : ""}`;
+      text = `${named(p.principal)} ${p.change ?? "?"}${p.role && p.change !== "left" ? " as " + p.role : ""}${p.approver ? " (approver)" : ""}`;
       break;
     case "driver":
-      text = `driver: ${p.from ?? "?"} → ${p.to ?? "?"}${p.reason ? " · " + p.reason : ""}`;
+      text = `driver: ${named(p.from)} → ${named(p.to)}${p.reason ? " · " + p.reason : ""}`;
       break;
     default:
       text = `${ev.type}: ${JSON.stringify(p)}`;
@@ -659,7 +656,8 @@ export class ChatView {
   // the viewer's own rows "you". overflows measures a message's body for its fold
   // (clip.ts): the browser's layout, unless a test passes its own.
   constructor(private el: HTMLElement, private cap = maxRows, private fork?: (seq: number) => void,
-    private you?: string | (() => string | undefined), overflows?: (body: HTMLElement) => boolean) {
+    private you?: string | (() => string | undefined), overflows?: (body: HTMLElement) => boolean,
+    private login?: (principal: string) => string | undefined) {
     this.clips = new Clips(overflows);
   }
 
@@ -674,6 +672,7 @@ export class ChatView {
   apply(ev: RoomEvent) {
     const p = ev.payload ?? {};
     const you = this.viewer();
+    const name = (principal: string) => personName({ principal, login: this.login?.(principal) }, you);
     const put = (row: HTMLElement) => {
       const quiet = plumbing(ev, you);
       if (quiet) row.dataset.plumbing = "1";
@@ -689,7 +688,7 @@ export class ChatView {
           break;
         }
         // An agent's message opens a step; anyone else's closes the one open.
-        const row = this.tools(bubble(ev, this.clips, you), ev.seq);
+        const row = this.tools(bubble(ev, this.clips, you, this.login?.(ev.actor.id)), ev.seq);
         if (boring(ev)) row.dataset.boring = "1";
         else row.dataset.speaker = `${ev.actor.id}|${ev.runId ?? ""}`;
         this.put(ev.seq, row, ev.actor.kind === "agent" ? "owner" : "break");
@@ -721,11 +720,11 @@ export class ChatView {
         put(marker(ev));
         break;
       case "participant":
-        put(sysline(ev));
+        put(sysline(ev, name));
         break;
       case "driver": {
         // Never a breaker, even naming the viewer (which stays unfolded, as no plumbing).
-        const row = sysline(ev);
+        const row = sysline(ev, name);
         if (plumbing(ev, you)) row.dataset.plumbing = "1";
         this.put(ev.seq, row, "member");
         break;
diff --git a/web/src/class-card.ts b/web/src/class-card.ts
index b9063c72..2df97935 100644
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -8,6 +8,7 @@
 
 import { bindingAnchor } from "./binding-editor";
 import { plural, usd } from "./format";
+import { personOf } from "./person";
 import { modeMeaning } from "./policy-describe";
 import { patternDetails } from "./policy-words";
 import { meaningNode } from "./sentence";
@@ -390,7 +391,7 @@ function promotionsOf(cls: string, ctx: CardContext): HTMLElement | undefined {
   const ps = ctx.page.promotions.filter((p) => p.class === cls);
   if (ps.length === 0) return undefined;
   for (const p of ps) {
-    const line = el("p", `Promotion requested by ${p.requestedBy} `);
+    const line = el("p", `Promotion requested by ${personOf(p.requestedBy)} `);
     line.append(timeText(p.requestedAt, (ctx.now ?? Date.now)()), `: ${p.state === "pr_opened" ? "pull request opened" : p.state.replaceAll("_", " ")}`);
     if (p.pullRequest) {
       const a = el("a", ` #${p.pullRequest}`);
diff --git a/web/src/controls.ts b/web/src/controls.ts
index f1a2a9ef..cd7672eb 100644
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -3,6 +3,7 @@
 import type { Frame, RoomEvent, Snapshot } from "./conn";
 import { absoluteTime, clockTime } from "./format";
 import { icon } from "./icons";
+import { personEl, personName } from "./person";
 import type { RoomState } from "./room-state";
 import type { Summary } from "./summary";
 
@@ -78,21 +79,6 @@ export function button(label: string, act: string, onClick: () => void): HTMLBut
   return b;
 }
 
-// shortPrincipal keeps the kind and the first four characters of a long id; show the full
-// id as the element's title beside it (principalSpan).
-export function shortPrincipal(p: string): string {
-  const i = p.indexOf(":");
-  const id = p.slice(i + 1);
-  return id.length > 8 ? `${p.slice(0, i + 1)}${id.slice(0, 4)}…` : p;
-}
-
-// principalSpan is a principal as the page shows one: short, the full id as its title.
-export function principalSpan(p: string, cls = "principal"): HTMLSpanElement {
-  const s = el("span", { className: cls, textContent: shortPrincipal(p) });
-  if (s.textContent !== p) s.title = p;
-  return s;
-}
-
 // named gives a field its accessible name: a placeholder is not one (R10).
 export function named<T extends HTMLElement>(e: T, label: string): T {
   e.setAttribute("aria-label", label);
@@ -439,7 +425,7 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
   driver.append(holder, giveLabel, give, interrupt, request, takeLabel, take);
   drv.append(driver);
   const renderDriver = () => {
-    holder.replaceChildren("driver: ", isDriver() ? "you" : principalSpan(state.driver));
+    holder.replaceChildren("driver: ", personEl(state.driver, { login: state.login(state.driver), you: you.principal }));
     for (const e of [giveLabel, give, interrupt]) e.hidden = !isDriver();
     request.hidden = isDriver();
     if (!state.driver.startsWith("system:")) request.disarm(); // the token left the factory: ask anew
@@ -459,7 +445,7 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
     const promote = !state.sealed && isDriver();
     return { key: String(q.ref), sig: `${edit} ${remove} ${promote}`, build: () => {
       const li = el("li");
-      li.append(`#${q.ref} `, principalSpan(q.author), el("span", { textContent: `: ${q.text}` }));
+      li.append(`#${q.ref} `, personEl(q.author, { login: state.login(q.author), you: you.principal }), el("span", { textContent: `: ${q.text}` }));
       if (edit) {
         const editBtn = button("Edit", "edit_queued", () => {
           if (li.querySelector("form.queue-edit")) return;
@@ -546,7 +532,7 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
         const rest = ` · ${m.role}${m.approver ? " · approver" : ""}`;
         return { key: m.principal, sig: rest, build: () => {
           const li = el("li");
-          li.append(principalSpan(m.principal), rest);
+          li.append(personEl(m.principal, { login: state.login(m.principal), you: you.principal }), rest);
           return li;
         } };
       }));
@@ -608,7 +594,7 @@ const tooLong = {
 // driver_request; the factory's waiting_human_driver hold; internal/store/driver.go's lapse). While a
 // run is on, it points to Now (next step) first, which reaches the agent and moves no token.
 export function takeoverNote(holder: string, running = false): string {
-  const who = holder === "system:factory" ? "the factory" : shortPrincipal(holder);
+  const who = personName({ principal: holder });
   const Who = who.charAt(0).toUpperCase() + who.slice(1);
   return (running ? "Now (next step) reaches the agent without the token: take it only to interrupt or drive the room. " : "") +
     `${Who} hands you the driver token at once, and its next run waits until you give the token back. ` +
@@ -617,8 +603,8 @@ export function takeoverNote(holder: string, running = false): string {
 
 // humanDriverCue explains what happens when another human holds the driver token while a run is live:
 // sending queues via steer_now for the holder to promote or for the next run (D4).
-function humanDriverCue(holder: string): string {
-  return `${shortPrincipal(holder)} drives this room — your note queues for them to steer, or waits for the next run. ` +
+function humanDriverCue(who: string): string {
+  return `${who} drives this room — your note queues for them to steer, or waits for the next run. ` +
     "Request the driver token under Session › Driver.";
 }
 
@@ -632,11 +618,11 @@ function undelivered(code: unknown): string {
 // steerNowOutcome is a steer_now ack's result in words (internal/humanapi/acts.go steerNow):
 // delivered means recorded for the running agent, whose bridge answers later (delivered or
 // undeliverable); queued says why it waits for the next run.
-function steerNowOutcome(r: { result?: string; reason?: string; holder?: string }): ["ok" | "queued", string] | undefined {
+function steerNowOutcome(r: { result?: string; reason?: string; holder?: string }, name: (principal: string) => string): ["ok" | "queued", string] | undefined {
   if (r.result === "delivered") return ["ok", "Your steer is on its way: the agent reads it at its next step."];
   if (r.result !== "queued") return undefined;
   if (r.reason === "steer_cap") return ["queued", "Steer limit reached for this run (10): your note is queued for the next run instead."];
-  if (r.holder) return ["queued", `${shortPrincipal(r.holder)} drives this room now: your note is queued; they can steer it, or it waits for the next run.`];
+  if (r.holder) return ["queued", `${name(r.holder)} drives this room now: your note is queued; they can steer it, or it waits for the next run.`];
   return ["queued", "The agent could not be steered just now: your note is queued for the next run."];
 }
 
@@ -652,6 +638,7 @@ const draftKey = (room: string) => `maku.draft.${room}`;
 // inserts a new line.
 export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomState, you: Snapshot["you"],
   o: { roomId?: string; storage?: Storage } = {}) {
+  const nameOf = (principal: string) => personName({ principal, login: state.login(principal) }, you.principal);
   const isDriver = () => state.driver === you.principal;
   const isSystemDriver = () => state.driver.startsWith("system:");
   const otherHumanDriver = () => state.running() && !isDriver() && !isSystemDriver() && state.driver !== "";
@@ -834,9 +821,9 @@ export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomS
         nowLabel.hidden = true;
         group.hidden = true;
         cue.hidden = false;
-        cue.textContent = humanDriverCue(state.driver);
+        cue.textContent = humanDriverCue(nameOf(state.driver));
         if (wasViewerDriver && prevNowChecked) {
-          notice.textContent = `You no longer hold the driver token: sending now queues your note for ${shortPrincipal(state.driver)}.`;
+          notice.textContent = `You no longer hold the driver token: sending now queues your note for ${nameOf(state.driver)}.`;
         }
       } else {
         group.hidden = false;
@@ -871,7 +858,7 @@ export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomS
           onDraftSent = undefined;
           cb();
         }
-        const outcome = sent.steerNow && f.result && typeof f.result === "object" ? steerNowOutcome(f.result as Record<string, string>) : undefined;
+        const outcome = sent.steerNow && f.result && typeof f.result === "object" ? steerNowOutcome(f.result as Record<string, string>, nameOf) : undefined;
         if (outcome) say(...outcome);
       }
       sent = { seq: 0, text: "", steerNow: false };
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index 3e1c33c1..32ae9d3f 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -18,6 +18,7 @@ import {
   type LessonsResponse,
 } from "./lessons-api";
 import { timeText } from "./format";
+import { personOf } from "./person";
 import { cachedCapabilities, fetchInstall } from "./install-banner";
 import { ensureSkipLink, mountPrimaryNav, mountSystemLink } from "./settingslink";
 import { learningErrorCard, renderSkillsTab } from "./skills";
@@ -448,7 +449,7 @@ export async function mountLessonsPage(
     if (lesson.paths?.length) scopeParts.push(`paths: ${lesson.paths.join(", ")}`);
     meta.append(
       metaItem("Scope", scopeParts.join(" · ")),
-      metaItem("Taught by", lesson.taughtBy),
+      metaItem("Taught by", personOf(lesson.taughtBy)),
       metaItem("Source", safeSourceNode(lesson.source)),
       metaItem("Times used", String(lesson.recallCount)),
       metaItem("Last used", lesson.lastRecalledAt ? timeText(lesson.lastRecalledAt) : "Never"),
diff --git a/web/src/person.ts b/web/src/person.ts
new file mode 100644
index 00000000..21007a98
--- /dev/null
+++ b/web/src/person.ts
@@ -0,0 +1,52 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The one name of a person or a system on every page: "you", else "@login", else a short id. The kind
+// a principal starts with ("human:") is never shown.
+
+const SYSTEMS: Record<string, string> = {
+  "system:factory": "the factory", "system:scheduler": "the scheduler", "system:room-broker": "the broker",
+};
+
+export function personName(p: { principal?: string; login?: string }, you?: string): string {
+  const id = p.principal ?? "";
+  if (id && id === you) return "you";
+  const login = p.login?.trim().replace(/^@/, "") || (id.startsWith("github:") ? id.slice("github:".length) : "");
+  if (login) return `@${login}`;
+  if (Object.hasOwn(SYSTEMS, id)) return SYSTEMS[id];
+  const tail = id.slice(id.indexOf(":") + 1);
+  if (!tail) return "someone";
+  return id.startsWith("human:") && tail.length > 8 ? `${tail.slice(0, 4)}…` : tail;
+}
+
+// personOf names a value the broker sends as a principal ("github:lea") or as a bare login ("lea").
+export const personOf = (raw: string, you?: string): string => personName(raw.includes(":") ? { principal: raw } : { login: raw }, you);
+
+// personEl is personName as an element: the whole id on hover, and data-principal, by which namePeople
+// renames it once a login is known.
+export function personEl(principal: string, o: { login?: string; you?: string; cls?: string } = {}): HTMLSpanElement {
+  const s = document.createElement("span");
+  s.className = o.cls ?? "principal";
+  s.dataset.principal = principal;
+  s.textContent = personName({ principal, login: o.login }, o.you);
+  s.title = principal;
+  return s;
+}
+
+// personNodes is personEl, and beside a cut id the whole one for assistive technology: never in a
+// tooltip only.
+export function personNodes(principal: string, o: { login?: string; you?: string; cls?: string } = {}): HTMLElement[] {
+  const s = personEl(principal, o);
+  if (!s.textContent!.includes("…")) return [s];
+  const whole = document.createElement("span");
+  whole.className = "sr-only who-id";
+  whole.textContent = principal;
+  return [s, whole];
+}
+
+// namePeople renames every person drawn under root: a login can arrive after the row that needs it.
+export function namePeople(root: ParentNode, login: (principal: string) => string | undefined, you?: string): void {
+  for (const s of root.querySelectorAll<HTMLElement>("[data-principal]")) {
+    const name = personName({ principal: s.dataset.principal, login: login(s.dataset.principal!) }, you);
+    if (s.textContent !== name) s.textContent = name;
+  }
+}
diff --git a/web/src/rail.ts b/web/src/rail.ts
index e8c1563d..d1a7fb1e 100644
--- a/web/src/rail.ts
+++ b/web/src/rail.ts
@@ -5,10 +5,11 @@
 // path keyed by data-run, so a later set can tell new nodes from old.
 
 import type { RoomEvent } from "./conn";
-import { actorName, idTail } from "./chat";
+import { actorName } from "./chat";
 import { el } from "./controls";
 import { chip, fillDetail, isLive, modelsOf, partRunChip, parts, personaLabel, railSteps, rows, tone, type Row } from "./flow";
 import { glyph, glyphFor } from "./glyphs";
+import { personName } from "./person";
 import { absoluteTime, plural, timeEl, usd } from "./format";
 import type { Flow, FlowNode } from "./summary";
 
@@ -164,7 +165,7 @@ export function mountRail(h: RailHandlers): Rail {
     if (n.effort) names.push(`effort ${n.effort}`);
     if (names.length) lines.push(el("p", { textContent: `Models: ${names.join(" · ")}` }));
     if (n.reason) lines.push(el("p", { textContent: n.reason }));
-    if (n.startedBy) lines.push(el("p", { textContent: `started by ${idTail(n.startedBy)}` }));
+    if (n.startedBy) lines.push(el("p", { textContent: `started by ${personName({ principal: n.startedBy })}` }));
     if (n.steered) lines.push(...steerLines(n, n.steered));
     const first = n.handoff?.split("\n")[0].trim();
     if (first) {
diff --git a/web/src/room-lessons.ts b/web/src/room-lessons.ts
index 5a6e4d4c..16f960b6 100644
--- a/web/src/room-lessons.ts
+++ b/web/src/room-lessons.ts
@@ -7,6 +7,7 @@
 import { SignInRequired } from "./api";
 import { button, el } from "./controls";
 import { plural, timeText } from "./format";
+import { personOf } from "./person";
 import { actOnLesson, fetchRoomLessons, type Lesson, type RoomLessonRun, type RoomLessonsResponse } from "./lessons-api";
 
 function safeSourceLink(source: string): Node | null {
@@ -117,7 +118,7 @@ export function mountRoomLessons(
       const text = el("p", { className: "room-lesson-text", textContent: lesson.text });
 
       const meta = el("div", { className: "room-lesson-meta" });
-      meta.append(el("span", { textContent: `Taught by ${lesson.taughtBy}` }));
+      meta.append(el("span", { textContent: `Taught by ${personOf(lesson.taughtBy)}` }));
       const src = safeSourceLink(lesson.source);
       if (src) {
         meta.append(" · ", src);
diff --git a/web/src/room-state.ts b/web/src/room-state.ts
index 0bdbdc10..7feb1620 100644
--- a/web/src/room-state.ts
+++ b/web/src/room-state.ts
@@ -34,6 +34,7 @@ export class RoomState {
   private calls = new Map<string, { l: Latest; owner: string }>();
   private members_ = new Map<string, Member>();
   private presence_: Viewer[] = [];
+  private logins = new Map<string, string>(); // every login presence named, kept once its viewer leaves
   // The agents present now (Q2): agent principals that joined and have not left. A
   // role change neither starts nor ends a run. ran_ says one ever was, in what the page saw.
   private agents = new Set<string>();
@@ -196,8 +197,12 @@ export class RoomState {
     this.presence_ = viewers
       .filter((v): v is Viewer => !!v && typeof v.principal === "string" && v.principal !== "")
       .map((v) => (typeof v.login === "string" && v.login ? { principal: v.principal, login: v.login } : { principal: v.principal }));
+    for (const v of this.presence_) if (v.login) this.logins.set(v.principal, v.login);
   }
 
+  // login is a principal's GitHub login, once presence named it.
+  login(principal: string): string | undefined { return this.logins.get(principal); }
+
   presence(): Viewer[] { return this.presence_.map((v) => ({ ...v })); }
 
   queue(): Queued[] { return [...this.queued.values()].sort((a, b) => a.ref - b.ref); }
diff --git a/web/src/room.ts b/web/src/room.ts
index c6479e43..f41df9f5 100644
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -9,9 +9,10 @@ import { api, confirmCoordination, fetchEvents, fetchNeeds, fetchSteerDraft, mar
 import { mountBrand } from "./brand";
 import { focusRow, lastVisibleSeq, liveTail, rememberAction } from "./chat";
 import { RoomConnection, type Options, type RoomEvent, type Snapshot } from "./conn";
-import { hasControls, mountControls, mountGuideComposer, mountStop, rejection, shortPrincipal } from "./controls";
+import { hasControls, mountControls, mountGuideComposer, mountStop, rejection } from "./controls";
 import { mountFollow } from "./follow";
 import { mountFork } from "./fork";
+import { namePeople, personName } from "./person";
 import { mountNeeds } from "./needs";
 import { renderEvidence } from "./evidence";
 import { pulse } from "./liveness";
@@ -94,7 +95,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   session.append(sessionLine, section);
   const showSession = () => {
     session.hidden = !you || !hasControls(you);
-    const holder = !state.driver ? "nobody" : state.driver === you?.principal ? "you" : shortPrincipal(state.driver);
+    const holder = state.driver ? personName({ principal: state.driver, login: state.login(state.driver) }, you?.principal) : "nobody";
     sessionLine.textContent = `Session · driver: ${holder} · ${state.running() ? "a run is on" : "no run"}`;
   };
   const forkPanel = document.createElement("section");
@@ -203,7 +204,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     ro.observe(footer);
     size();
   }
-  const views = mountViews(main, (seq) => fork.open(seq), () => snap?.you.principal);
+  const views = mountViews(main, (seq) => fork.open(seq), () => snap?.you.principal, (p) => state.login(p));
   // The live tail: the transcript's last line while an agent runs (chat.ts liveTail).
   const tail = liveTail();
   const chatView = main.querySelector<HTMLElement>(".view-chat")!;
@@ -235,7 +236,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   ensureSkipTo("message-box", "Skip to the message box", () => composerEl.querySelector<HTMLTextAreaElement>("textarea:not(:disabled)"));
   const runView = mountRunView(main, {
     load: (after, limit) => fetchEvents(id, after, limit, o.get),
-    views: (el) => mountViews(el, (seq) => fork.open(seq), () => snap?.you.principal),
+    views: (el) => mountViews(el, (seq) => fork.open(seq), () => snap?.you.principal, (p) => state.login(p)),
     chosen: (run) => rail.chosen(run),
     shots: { room: id, load: async (run) => (await fetchShots(id, o.get)).filter((s) => s.run === run) },
   });
@@ -363,7 +364,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       sealedBy: state.closed, sealed: state.sealed, summary: sum, needs: needsPanelView.count(), approvals: needsPanelView.approvalCounts(),
       now: latest, running: state.running(), ran: state.ran(), cardActs: ["plan"].filter((a) => needsPanelView.offers(a)), pulse: beat,
       presence: state.presence() });
-    setup.update({ roomId: id, summary: sum, snap, driver: state.driver, dashboards, running: state.running() });
+    setup.update({ roomId: id, summary: sum, snap, driver: state.driver, driverLogin: state.login(state.driver), dashboards, running: state.running() });
     pane.sync();
     tail.update({ latest, running: state.running(), pulse: beat, now: t, lastSeq: () => lastVisibleSeq(chatView) });
     follow.running(state.running());
@@ -609,6 +610,8 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     },
     onPresence: (viewers) => {
       state.setPresence(viewers);
+      namePeople(app, (p) => state.login(p), snap?.you.principal);
+      showSession();
       team.refresh();
       refreshStrip();
     },
diff --git a/web/src/roomview.ts b/web/src/roomview.ts
index 0c741e1c..709b4360 100644
--- a/web/src/roomview.ts
+++ b/web/src/roomview.ts
@@ -17,8 +17,10 @@ export interface Views {
 }
 
 // mountViews fills main with the chat and the collapsed raw log. fork, when set,
-// puts "fork here" on chat messages and handoffs; you is the viewer's principal, once known.
-export function mountViews(main: HTMLElement, fork?: (seq: number) => void, you?: () => string | undefined): Views {
+// puts "fork here" on chat messages and handoffs; you is the viewer's principal, once known,
+// and login a principal's GitHub login, once the room's presence named it.
+export function mountViews(main: HTMLElement, fork?: (seq: number) => void, you?: () => string | undefined,
+  login?: (principal: string) => string | undefined): Views {
   const chatEl = document.createElement("div");
   chatEl.className = "view-chat";
   const rawEl = document.createElement("div");
@@ -30,7 +32,7 @@ export function mountViews(main: HTMLElement, fork?: (seq: number) => void, you?
   details.append(title, rawEl);
   main.replaceChildren(chatEl, details);
 
-  const chat = new ChatView(chatEl, undefined, fork, you);
+  const chat = new ChatView(chatEl, undefined, fork, you, undefined, login);
   const raw = new RoomLog(rawEl);
 
   return {
diff --git a/web/src/routine-detail.ts b/web/src/routine-detail.ts
index b2b0068b..38cac9d1 100644
--- a/web/src/routine-detail.ts
+++ b/web/src/routine-detail.ts
@@ -3,6 +3,7 @@
 import { SignInRequired } from "./api";
 import { CRON_PRESETS, nextRuns, presetForCron } from "./cron-preview";
 import { clockTime } from "./format";
+import { personOf } from "./person";
 import {
   el,
   explainRoutineError,
@@ -177,20 +178,11 @@ export function formatCronFact(expr: string): string {
   return preset ? `${preset.label}${localClock(preset.label, norm)} (${norm})` : expr;
 }
 
-function formatPrincipal(raw?: string): HTMLElement | string {
+function person(raw?: string): HTMLElement | string {
   if (!raw) return "—";
-  let display = raw;
-  if (raw === "system:scheduler") {
-    display = "Scheduler";
-  } else if (raw.startsWith("github:") && raw.length > "github:".length) {
-    display = raw.slice("github:".length);
-  }
-  if (display !== raw) {
-    const span = el("span", display);
-    span.title = raw;
-    return span;
-  }
-  return raw;
+  const span = el("span", personOf(raw));
+  span.title = raw;
+  return span;
 }
 
 function renderRunRow(run: RoutineTaskRun, prevRun: RoutineTaskRun | undefined): HTMLElement {
@@ -236,7 +228,7 @@ function renderRunRow(run: RoutineTaskRun, prevRun: RoutineTaskRun | undefined):
   }
   addMeta("Prompt SHA", promptCell);
 
-  addMeta("Requested by", formatPrincipal(run.requestedBy));
+  addMeta("Requested by", person(run.requestedBy));
   addMeta("Cost", formatUSD(run.costUSD));
 
   row.append(meta);
@@ -321,7 +313,7 @@ export async function mountRoutineDetail(
     if (d.skill) facts.append(el("span", `skill: ${d.skill}`, "routine-fact"));
     if (d.paused && d.pausedBy) {
       const pauseSpan = el("span", undefined, "routine-fact");
-      pauseSpan.append("paused by ", formatPrincipal(d.pausedBy));
+      pauseSpan.append("paused by ", person(d.pausedBy));
       if (d.pausedAt) pauseSpan.append(" · ", timeElement(d.pausedAt));
       facts.append(pauseSpan);
     }
diff --git a/web/src/run-setup.ts b/web/src/run-setup.ts
index 43d9693b..d91aca8a 100644
--- a/web/src/run-setup.ts
+++ b/web/src/run-setup.ts
@@ -10,13 +10,14 @@
 // is fixed: the issue, the PR, the operator's dashboards, a routine without a workflow card. Every
 // string here may be agent- or human-written: all of it enters the DOM as text.
 
+import { personNodes } from "./person";
 import type { Snapshot } from "./conn";
 import { el } from "./controls";
 import { type Dashboard, expandDashboards } from "./dashboards";
 import { routineHref, safeLink, type Summary } from "./summary";
 
 export interface SetupIn {
-  roomId: string; summary?: Summary; snap?: Snapshot; driver: string;
+  roomId: string; summary?: Summary; snap?: Snapshot; driver: string; driverLogin?: string;
   dashboards?: Dashboard[]; // the operator's link templates (GET /api/roomctl); none, no dashboards line
   running: boolean; // a run is on: the disclosure's default is closed
 }
@@ -64,12 +65,6 @@ export function runParts(st: Summary["status"]): { id: string; model?: string; e
   return m?.run ? { id: m.run, model: m.model, effort: m.effort, last: true } : undefined;
 }
 
-// driverName says who drives: "you", "the factory", or the whole principal, in mono: Run setup is
-// the fact's one home, so it is never cut to a short id with the rest in a tooltip.
-export function driverName(driver: string, you?: string): string | HTMLElement {
-  return driver === you ? "you" : driver === "system:factory" ? "the factory" : el("code", { className: "run-id", textContent: driver });
-}
-
 function row(label: string, cls: string, ...value: (string | Node)[]): HTMLElement {
   const r = el("div", { className: `workflow-row ${cls}` });
   const v = el("span", { className: "workflow-value" });
@@ -93,7 +88,7 @@ function facts(i: SetupIn): HTMLElement[] {
     out.push(row("Data", "setup-data", i.snap.dataClass, ...(words ? [el("span", { className: "setup-gloss", textContent: ` — ${words}` })] : [])));
   }
   if (i.driver) {
-    out.push(row("Driven by", "setup-driver", driverName(i.driver, i.snap?.you.principal)));
+    out.push(row("Driven by", "setup-driver", ...personNodes(i.driver, { login: i.driverLogin, you: i.snap?.you.principal })));
   }
   return out;
 }
diff --git a/web/src/skills.ts b/web/src/skills.ts
index 9219ca82..44bcec7c 100644
--- a/web/src/skills.ts
+++ b/web/src/skills.ts
@@ -9,6 +9,7 @@ import { SignInRequired } from "./api";
 import { el, labelled, renderFetchError } from "./controls";
 import { absoluteTime as fmtTime, plural, timeEl } from "./format";
 import { icon } from "./icons";
+import { personOf } from "./person";
 import { markdown } from "./render";
 import { breadcrumb } from "./settings";
 import { renderRecommended } from "./skill-recs";
@@ -71,7 +72,7 @@ function stateLine(s: SkillView): HTMLElement {
   if (s.state === "refused") return el("p", { className: "skill-state", textContent: `Not offered: ${REFUSALS[s.refusal ?? ""] ?? s.refusal ?? "refused"}.` });
   if (s.state === "stopped") {
     const gone = s.onDefaultBranch ? "" : " No longer on the default branch.";
-    return el("p", { className: "skill-state", textContent: `Stopped by ${s.stoppedBy ?? "a maintainer"}${s.stoppedAt ? ` on ${fmtTime(s.stoppedAt)}` : ""}${s.stopReason ? `: ${s.stopReason}` : "."}${gone}` });
+    return el("p", { className: "skill-state", textContent: `Stopped by ${s.stoppedBy ? personOf(s.stoppedBy) : "a maintainer"}${s.stoppedAt ? ` on ${fmtTime(s.stoppedAt)}` : ""}${s.stopReason ? `: ${s.stopReason}` : "."}${gone}` });
   }
   const over = s.overLimit?.length ? ` Not offered to ${s.overLimit.join(", ")}: over the 20-skill limit.` : "";
   return el("p", { className: "skill-state", textContent: `Offered to ${s.roles.join(", ")}.${over}` });
@@ -210,7 +211,7 @@ function skillDetail(repo: string, d: SkillDetailResponse, get: typeof fetch, se
     const history = el("ul", { className: "skill-history" });
     for (const h of d.history) {
       const verb = HISTORY_ACTIONS[h.action] ?? h.action;
-      history.append(el("li", { textContent: `${verb} by ${h.actor} on ${fmtTime(h.at)}${h.reason ? `: ${h.reason}` : ""}` }));
+      history.append(el("li", { textContent: `${verb} by ${personOf(h.actor)} on ${fmtTime(h.at)}${h.reason ? `: ${h.reason}` : ""}` }));
     }
     more.append(sideHeading("Stops and resumes"), history);
   }
diff --git a/web/src/strip.ts b/web/src/strip.ts
index b974edd4..c376fbe4 100644
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -11,17 +11,17 @@
 // be agent- or human-written: all of it enters the DOM as text.
 
 import type { Snapshot, Viewer } from "./conn";
-import { el, shortPrincipal } from "./controls";
+import { el } from "./controls";
 import { span } from "./duration";
 import { absoluteTime, timeEl, usd } from "./format";
 import { statusIcon } from "./icons";
 import type { Pulse } from "./liveness";
+import { personName } from "./person";
 import { mergeMode } from "./policy";
 import type { Latest } from "./room-state";
 import { type RunStatus, statusLine } from "./run-status";
 import { ago, safeLink, spendWords, summaryRepository, type Summary } from "./summary";
 
-export { shortPrincipal };
 
 // A step's link is the broker's own, but it still goes in only when it is https on github.com.
 function isGitHubUrl(url?: string): boolean {
@@ -290,10 +290,7 @@ function presenceChip(i: StripInput): HTMLElement | undefined {
   const you = i.snap?.you.principal;
   const hasOther = you ? viewers.some((v) => v.principal !== you) : viewers.length >= 2;
   if (!hasOther) return undefined;
-  const names = viewers.map((v) => {
-    const login = v.login?.trim().replace(/^@/, "");
-    return login ? `@${login}` : shortPrincipal(v.principal);
-  });
+  const names = viewers.map((v) => personName(v, you));
   return chip("chip-presence", label("Watching now"), ": ", el("span", { className: "presence-names", textContent: names.join(", ") }));
 }
 
@@ -346,7 +343,7 @@ function ownStep(s?: Summary): Summary["step"] {
 // sealedText is the closed line: who closed the room and when, else what sealed it.
 function sealedText(i: StripInput): string {
   if (i.sealedBy) {
-    const who = i.sealedBy.who === i.snap?.you.principal ? "you" : shortPrincipal(i.sealedBy.who);
+    const who = personName({ principal: i.sealedBy.who, login: i.presence?.find((v) => v.principal === i.sealedBy!.who)?.login }, i.snap?.you.principal);
     return `Closed ${absoluteTime(i.sealedBy.at)} by ${who}`;
   }
   const phase = i.summary?.status.phase;
diff --git a/web/src/team-panel.ts b/web/src/team-panel.ts
index 693ce15f..9fa09e6f 100644
--- a/web/src/team-panel.ts
+++ b/web/src/team-panel.ts
@@ -6,10 +6,10 @@
 // agent bar. Every untrusted string enters the DOM via text nodes only (T10).
 
 import { fetchParticipants } from "./api";
-import { actorName, idTail } from "./chat";
 import type { Frame, RoomEvent, Snapshot } from "./conn";
 import { act, button, el, maxMessageBytes, messageSize, named, type Sender } from "./controls";
 import { clockEl, setDay } from "./format";
+import { personNodes } from "./person";
 import { markdown } from "./render";
 import type { RoomState } from "./room-state";
 import { safeLink, type Summary } from "./summary";
@@ -37,8 +37,6 @@ export interface TeamPanel {
   focusInput(): void;
 }
 
-const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
-const GITHUB_ALPHA_LOGIN = /^[A-Za-z](?:[A-Za-z0-9]|-(?=[A-Za-z0-9])){0,38}$/;
 const MENTION_LOGIN_RE = /^[A-Za-z0-9](?:[A-Za-z0-9]|-(?=[A-Za-z0-9])){0,38}$/;
 const MENTION_TOKEN_RE = /@([A-Za-z0-9-]+)/g;
 const ACTIVE_MENTION_RE = /(?:^|[\s([{"'])@([A-Za-z0-9-]*)$/;
@@ -166,7 +164,6 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
   root.append(heading, header, empty, list, composer);
 
   // Known principal -> GitHub login cache gathered from live presence frames.
-  const knownLogins = new Map<string, string>();
   interface CommentEntry {
     ev: RoomEvent;
     item: HTMLLIElement;
@@ -192,51 +189,10 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
   };
   const canComment = () => !!o.you() && !o.state.sealed;
 
-  const absorbPresence = () => {
-    for (const v of o.state.presence()) {
-      if (v.principal && v.login) knownLogins.set(v.principal, v.login.toLowerCase());
-    }
-  };
-
   const resolveAuthor = (ev: RoomEvent): { key: string; nodes: HTMLElement[] } => {
-    const viewer = o.you()?.principal;
     const id = ev.actor.id;
-    if (viewer && id === viewer) {
-      const span = el("span", { className: "team-author", textContent: "you" });
-      span.title = id;
-      return { key: "you", nodes: [span] };
-    }
-    const cached = knownLogins.get(id);
-    if (cached) {
-      const span = el("span", { className: "team-author", textContent: `@${cached}` });
-      span.title = id;
-      return { key: `login:${cached}`, nodes: [span] };
-    }
-    if (id.startsWith("github:")) {
-      const login = id.slice("github:".length);
-      const span = el("span", { className: "team-author", textContent: `@${login}` });
-      span.title = id;
-      return { key: `gh:${login}`, nodes: [span] };
-    }
-    if (id.startsWith("human:")) {
-      const tail = id.slice("human:".length);
-      if (GITHUB_ALPHA_LOGIN.test(tail) && !UUID_RE.test(tail)) {
-        const span = el("span", { className: "team-author", textContent: `@${tail}` });
-        span.title = id;
-        return { key: `alpha:${tail}`, nodes: [span] };
-      }
-      const short = idTail(id);
-      const span = el("span", { className: "team-author", textContent: short });
-      span.title = id;
-      return {
-        key: `short:${id}`,
-        nodes: short.includes("…") ? [span, el("span", { className: "sr-only", textContent: id })] : [span],
-      };
-    }
-    const name = actorName(ev.actor, viewer);
-    const span = el("span", { className: "team-author", textContent: name });
-    span.title = id;
-    return { key: `actor:${name}`, nodes: [span] };
+    const nodes = personNodes(id, { login: o.state.login(id), you: o.you()?.principal, cls: "team-author" });
+    return { key: nodes[0].textContent!, nodes };
   };
 
   const buildEntry = (ev: RoomEvent): CommentEntry => {
@@ -481,7 +437,6 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
   };
 
   const refresh = () => {
-    absorbPresence();
     updateSyncHeader();
     composer.hidden = !canComment();
     if (composer.hidden) closeMentions();
@@ -502,8 +457,7 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
     el: root,
     apply(ev: RoomEvent): boolean {
       if (ev.type !== "message" || ev.payload?.kind !== "team_comment") return false;
-      absorbPresence();
-      const prevCount = comments.size;
+        const prevCount = comments.size;
       upsertEntry(buildEntry(ev));
       if (comments.size !== prevCount) o.onCountChange?.(comments.size);
       return true;
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/chat.test.ts test/class-card.test.ts test/composer.test.ts test/controls.test.ts test/one-form.test.ts test/person.test.ts test/rail.test.ts test/room.test.ts test/routines.test.ts test/run-setup.test.ts test/skills.test.ts test/strip.test.ts test/team-panel.test.ts)
```

Expected:

```text
Tests 564 passed (564)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/approval-memory.ts web/src/chat.ts web/src/class-card.ts web/src/controls.ts web/src/lessons.ts web/src/person.ts web/src/rail.ts web/src/room-lessons.ts web/src/room-state.ts web/src/room.ts web/src/roomview.ts web/src/routine-detail.ts web/src/run-setup.ts web/src/skills.ts web/src/strip.ts web/src/team-panel.ts web/test/chat.test.ts web/test/class-card.test.ts web/test/composer.test.ts web/test/controls.test.ts web/test/one-form.test.ts web/test/person.test.ts web/test/rail.test.ts web/test/room.test.ts web/test/routines.test.ts web/test/run-setup.test.ts web/test/skills.test.ts web/test/strip.test.ts web/test/team-panel.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): name a person one way"
```

### Task 5: One copy button

**Requirement:** S7. Eight copies of the clipboard code said "Copied" before the clipboard had answered, or said nothing.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/class-card.ts`
- Modify: `web/src/controls.ts`
- Create: `web/src/copy.ts`
- Modify: `web/src/lessons.ts`
- Modify: `web/src/policy-editor.ts`
- Modify: `web/src/routine-editor.ts`
- Modify: `web/src/skill-recs.ts`
- Modify: `web/src/strip.ts`
- Modify: `web/src/view.ts`
- Test: `web/test/class-card.test.ts`
- Test: `web/test/cli-setup.test.ts`
- Test: `web/test/controls.test.ts`
- Create: `web/test/copy.test.ts`
- Test: `web/test/one-form.test.ts`
- Test: `web/test/skill-recs.test.ts`
- Test: `web/test/strip.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: `copy.ts`: `copyButton(label, text, onResult?)` (the third parameter is an optional addition) and `copyText(text)`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/class-card.test.ts b/web/test/class-card.test.ts
index aecbf357..fb093772 100644
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -503,7 +503,7 @@ describe("a class card", () => {
     expect(asks(classCard(p.report.classes[0], ctx(p)))).toBe(true);
   });
 
-  it("gives Copy visible feedback with live status, names exception inputs, and shows Requesting… in flight", async () => {
+  it("copies the proposed file, names exception inputs, and shows Requesting… in flight", async () => {
     vi.useFakeTimers();
     const writeText = vi.fn().mockResolvedValue(undefined);
     Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
@@ -512,12 +512,9 @@ describe("a class card", () => {
       showProposal(main, { path: ".github/maku.yaml", line: 6, file: "mode: live\n", editURL: "" });
       const copy = [...main.querySelectorAll("button")].find((b) => b.textContent === "Copy the file")!;
       copy.click();
-      await Promise.resolve();
+      await vi.advanceTimersByTimeAsync(0);
       expect(writeText).toHaveBeenCalledWith("mode: live\n");
       expect(copy.textContent).toBe("Copied");
-      expect(main.querySelector('.copy-status[role="status"]')?.textContent).toBe("Copied to clipboard.");
-      vi.advanceTimersByTime(2000);
-      expect(copy.textContent).toBe("Copy the file");
     } finally {
       vi.useRealTimers();
     }
diff --git a/web/test/cli-setup.test.ts b/web/test/cli-setup.test.ts
index d48a8fe9..ba1b2a92 100644
--- a/web/test/cli-setup.test.ts
+++ b/web/test/cli-setup.test.ts
@@ -106,52 +106,12 @@ describe("the CLI setup fold", () => {
   });
 });
 
-describe("a step's Copy button", () => {
-  it("writes the exact text, says Copied for 1.5 s and announces it, then reverts", async () => {
-    const writeText = vi.fn((_: string) => Promise.resolve());
-    stubClipboard(writeText);
-    const { d, steps } = await open(oidc);
-    vi.useFakeTimers();
-    const b = steps[1].querySelector<HTMLButtonElement>("button.cli-copy")!;
-    const live = d.querySelector<HTMLElement>(".cli-live")!;
-    expect(live.getAttribute("aria-live")).toBe("polite");
-    expect(b.textContent).toBe("Copy");
-    b.click();
-    expect(writeText).toHaveBeenCalledWith(steps[1].querySelector("pre")!.textContent);
-    await vi.advanceTimersByTimeAsync(0);
-    expect(b.textContent).toBe("Copied ✓");
-    expect(live.textContent).toBe("Copied: Point it at this broker");
-    await vi.advanceTimersByTimeAsync(1499);
-    expect(b.textContent).toBe("Copied ✓");
-    await vi.advanceTimersByTimeAsync(1);
-    expect(b.textContent).toBe("Copy");
-    expect(live.textContent).toBe("");
-  });
-
-  it("restarts its 1.5 s on a second click rather than reverting early", async () => {
-    stubClipboard(() => Promise.resolve());
-    const { steps } = await open(oidc);
-    vi.useFakeTimers();
-    const b = steps[0].querySelector<HTMLButtonElement>("button.cli-copy")!;
-    b.click();
-    await vi.advanceTimersByTimeAsync(1000);
-    b.click();
-    await vi.advanceTimersByTimeAsync(1000);
-    expect(b.textContent).toBe("Copied ✓");
-    await vi.advanceTimersByTimeAsync(500);
-    expect(b.textContent).toBe("Copy");
-  });
-
-  it("falls back silently with no clipboard or a refused write", async () => {
-    const { steps } = await open(oidc);
-    vi.useFakeTimers();
-    const b = steps[2].querySelector<HTMLButtonElement>("button.cli-copy")!;
-    b.click(); // no navigator.clipboard (an insecure origin)
-    await vi.advanceTimersByTimeAsync(0);
-    expect(b.textContent).toBe("Copy");
-    stubClipboard(() => Promise.reject(new Error("denied")));
-    b.click();
-    await vi.advanceTimersByTimeAsync(0);
-    expect(b.textContent).toBe("Copy");
-  });
+it("a step's Copy button writes the exact text and names its step", async () => {
+  const writeText = vi.fn((_: string) => Promise.resolve());
+  stubClipboard(writeText);
+  const { steps } = await open(oidc);
+  const b = steps[1].querySelector<HTMLButtonElement>("button.cli-copy")!;
+  b.click();
+  expect(writeText).toHaveBeenCalledWith(steps[1].querySelector("pre")!.textContent);
+  expect(steps[1].querySelector(`#${b.getAttribute("aria-describedby")}`)?.textContent).toBe("Point it at this broker");
 });
diff --git a/web/test/controls.test.ts b/web/test/controls.test.ts
index 32a7fc94..74767725 100644
--- a/web/test/controls.test.ts
+++ b/web/test/controls.test.ts
@@ -301,7 +301,7 @@ describe("mountControls", () => {
     expect(o.root.querySelector<HTMLElement>(".group-run")!.hidden).toBe(true);
   });
 
-  it("shows the claim as a command to copy, copies only the command, announces Copied and resets after 2s", async () => {
+  it("shows the claim as a command to copy, copies only the command", async () => {
     vi.useFakeTimers();
     const writeText = vi.fn(() => Promise.resolve());
     Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
@@ -320,18 +320,13 @@ describe("mountControls", () => {
       expect(pre.textContent!.split("\n").filter((l) => l === "EOF")).toHaveLength(1);
       expect(c.root.querySelector("script")).toBeNull();
       const copyBtn = c.root.querySelector<HTMLButtonElement>(".manifest button")!;
-      const copyLive = c.root.querySelector<HTMLElement>(".manifest .copy-live")!;
-      expect(copyLive.getAttribute("role")).toBe("status");
-      expect(copyLive.getAttribute("aria-live")).toBe("polite");
       expect(copyBtn.textContent).toBe("Copy");
       copyBtn.click();
       expect(writeText).toHaveBeenCalledWith(pre.textContent);
       await vi.advanceTimersByTimeAsync(0);
       expect(copyBtn.textContent).toBe("Copied");
-      expect(copyLive.textContent).toBe("Copied command");
       await vi.advanceTimersByTimeAsync(2000);
       expect(copyBtn.textContent).toBe("Copy");
-      expect(copyLive.textContent).toBe("");
       c.controls.showResult(undefined); // a factory run returns no claim
       expect(pre.textContent).toMatch(/kubectl create/);
       expect(box.hidden).toBe(false);
diff --git a/web/test/copy.test.ts b/web/test/copy.test.ts
new file mode 100644
index 00000000..5ff51f10
--- /dev/null
+++ b/web/test/copy.test.ts
@@ -0,0 +1,49 @@
+import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import { copyButton } from "../src/copy";
+
+const clipboard = (writeText?: (t: string) => Promise<void>) =>
+  Object.defineProperty(navigator, "clipboard", { configurable: true, value: writeText ? { writeText } : undefined });
+const live = () => document.getElementById("copy-live")?.textContent;
+
+describe("copyButton", () => {
+  beforeEach(() => { vi.useFakeTimers(); });
+  afterEach(() => { vi.useRealTimers(); Reflect.deleteProperty(navigator, "clipboard"); document.body.replaceChildren(); });
+
+  it("says Copied only once the clipboard took the text, for 2 s", async () => {
+    let took = () => {};
+    const writeText = vi.fn((_: string) => new Promise<void>((r) => { took = r; }));
+    clipboard(writeText);
+    let now = "first";
+    const b = copyButton("Copy the file", () => now);
+    now = "as it is at the press";
+    b.click();
+    await vi.advanceTimersByTimeAsync(0);
+    expect(writeText).toHaveBeenCalledWith("as it is at the press");
+    expect(b.textContent).toBe("Copy the file");
+    took();
+    await vi.advanceTimersByTimeAsync(1999);
+    expect([b.textContent, live()]).toEqual(["Copied", "Copied"]);
+    await vi.advanceTimersByTimeAsync(1);
+    expect([b.textContent, live()]).toEqual(["Copy the file", ""]);
+  });
+
+  it("restarts its 2 s on a second press", async () => {
+    clipboard(() => Promise.resolve());
+    const b = copyButton("Copy", "x");
+    b.click();
+    await vi.advanceTimersByTimeAsync(1500);
+    b.click();
+    await vi.advanceTimersByTimeAsync(1500);
+    expect(b.textContent).toBe("Copied");
+  });
+
+  it.each([["no clipboard", undefined], ["a refused write", () => Promise.reject(new Error("denied"))]])("says so on %s", async (_, write) => {
+    clipboard(write);
+    const told: boolean[] = [];
+    const b = copyButton("Copy", "x", (ok) => told.push(ok));
+    b.click();
+    await vi.advanceTimersByTimeAsync(0);
+    expect(b.textContent).toBe("Copy failed: select the text");
+    expect(told).toEqual([false]);
+  });
+});
diff --git a/web/test/one-form.test.ts b/web/test/one-form.test.ts
index 996118b9..2b1d0f22 100644
--- a/web/test/one-form.test.ts
+++ b/web/test/one-form.test.ts
@@ -10,6 +10,7 @@ const rules: [what: string, pattern: RegExp, home: string[]][] = [
   ["a date formatted by hand", /toLocale(Date|Time)?String\(|Intl\.DateTimeFormat/, ["format.ts"]],
   ["an amount formatted by hand", /Intl\.NumberFormat|1e6\)\.toFixed/, ["format.ts"]],
   ["a principal cut by hand", /shortPrincipal|idTail|replace\("human:"/, ["person.ts"]],
+  ["a clipboard write", /clipboard\??\.writeText/, ["copy.ts"]],
   ["a count that agrees by hand", /=== 1 \? ""|(const|function) plural\b/, ["format.ts"]],
 ];
 
diff --git a/web/test/skill-recs.test.ts b/web/test/skill-recs.test.ts
index bd473d55..61d59a03 100644
--- a/web/test/skill-recs.test.ts
+++ b/web/test/skill-recs.test.ts
@@ -267,7 +267,7 @@ describe("fix round 1", () => {
       await Promise.resolve();
       expect(btn.textContent).toBe("Copied");
       expect(notes.at(-1)).toBe("Prompt copied.");
-      vi.advanceTimersByTime(1800);
+      vi.advanceTimersByTime(2000);
       expect(btn.textContent).toBe("Copy prompt");
     } finally {
       if (orig) Object.defineProperty(navigator, "clipboard", orig);
diff --git a/web/test/strip.test.ts b/web/test/strip.test.ts
index 0720309a..e385d26e 100644
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -307,7 +307,7 @@ describe("the title strip", () => {
       expect(h.querySelector(".next-label")).toBeNull();
     });
   });
-  it("sets a backticked command as code with a copy button that announces and resets after 2s, and the rest as text", async () => {
+  it("sets a backticked command as code with a copy button, and the rest as text", async () => {
     vi.useFakeTimers();
     const { h, strip } = mount();
     let copied = "";
@@ -319,20 +319,11 @@ describe("the title strip", () => {
       expect([...line.querySelectorAll("code")].map((c) => c.textContent)).toEqual(["/factory retry", "<img src=x>"]);
       expect(line.querySelector("img")).toBeNull();
       const copy = line.querySelector<HTMLButtonElement>("button.copy-code")!;
-      const live = line.querySelector<HTMLElement>(".copy-live")!;
-      expect(live.getAttribute("role")).toBe("status");
-      expect(live.getAttribute("aria-live")).toBe("polite");
       expect(copy.getAttribute("aria-label")).toBe("Copy /factory retry");
       copy.click();
       await vi.advanceTimersByTimeAsync(0);
       expect(copied).toBe("/factory retry");
       expect(copy.textContent).toBe("Copied");
-      expect(live.textContent).toBe("Copied /factory retry");
-      await vi.advanceTimersByTimeAsync(1999);
-      expect(copy.textContent).toBe("Copied");
-      await vi.advanceTimersByTimeAsync(1);
-      expect(copy.textContent).toBe("Copy");
-      expect(live.textContent).toBe("");
     } finally {
       Reflect.deleteProperty(navigator, "clipboard");
       vi.useRealTimers();
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/class-card.test.ts test/cli-setup.test.ts test/controls.test.ts test/copy.test.ts test/one-form.test.ts test/skill-recs.test.ts test/strip.test.ts)
```

Expected:

```text
FAIL  test/copy.test.ts  (its new import does not exist yet)
FAIL  test/one-form.test.ts > one form for one thing > a clipboard write
Tests 1 failed | 247 passed (248)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index eb08d122..fa1bf4bc 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -516,6 +516,10 @@ an agent runs, and the newest room event is younger than `QUIET_AFTER_MS` (2 min
 Under `prefers-reduced-motion: reduce` none of these move: the dot is static and only the ages
 tick.
 
+### Copy
+`copyButton` (`web/src/copy.ts`): "Copied" for 2 s, only once the clipboard took the text, else "Copy
+failed: select the text". One polite live region says the same.
+
 ### Names
 A person is `personName` (`web/src/person.ts`): "you", else `@login`, else the first four characters of the
 id. The kind a principal starts with (`human:`) is never shown; the whole id is the title, and sits beside
diff --git a/web/src/class-card.ts b/web/src/class-card.ts
index 2df97935..91049da4 100644
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -7,6 +7,7 @@
 // imports this module.
 
 import { bindingAnchor } from "./binding-editor";
+import { copyButton } from "./copy";
 import { plural, usd } from "./format";
 import { personOf } from "./person";
 import { modeMeaning } from "./policy-describe";
@@ -449,28 +450,7 @@ export function showProposal(main: HTMLElement, p: Proposal, command = "", held
   } else lead.append(" to the repository Flux applies it from.");
   box.append(lead, el("pre", p.file, "proposal-file"));
   if (command) box.append(el("pre", command, "proposal-command"));
-  const copy = el("button", "Copy the file");
-  copy.type = "button";
-  const copyStatus = el("span", "", "copy-status");
-  copyStatus.setAttribute("role", "status");
-  copyStatus.setAttribute("aria-live", "polite");
-  let reset: ReturnType<typeof setTimeout> | undefined;
-  copy.onclick = async () => {
-    try {
-      await navigator.clipboard.writeText(p.file);
-      copy.textContent = "Copied";
-      copyStatus.textContent = "Copied to clipboard.";
-    } catch {
-      copy.textContent = "Copy failed";
-      copyStatus.textContent = "Copy failed: select the text above.";
-    }
-    clearTimeout(reset);
-    reset = setTimeout(() => {
-      copy.textContent = "Copy the file";
-      copyStatus.textContent = "";
-    }, 2000);
-  };
-  box.append(copy, copyStatus);
+  box.append(copyButton("Copy the file", p.file));
   main.prepend(box);
 }
 
diff --git a/web/src/controls.ts b/web/src/controls.ts
index cd7672eb..a02ba948 100644
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -1,6 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import type { Frame, RoomEvent, Snapshot } from "./conn";
+import { copyButton } from "./copy";
 import { absoluteTime, clockTime } from "./format";
 import { icon } from "./icons";
 import { personEl, personName } from "./person";
@@ -373,22 +374,8 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
   };
   const manifest = el("div", { className: "manifest", hidden: true });
   const claim = el("pre");
-  const copyLive = el("span", { className: "sr-only cli-live copy-live" });
-  copyLive.setAttribute("role", "status");
-  copyLive.setAttribute("aria-live", "polite");
-  let copyTimer: ReturnType<typeof setTimeout> | undefined;
-  const copyBtn = button("Copy", "copy", () => {
-    void navigator.clipboard?.writeText(claim.textContent ?? "").then(() => {
-      clearTimeout(copyTimer);
-      copyBtn.textContent = "Copied";
-      copyLive.textContent = "Copied command";
-      copyTimer = setTimeout(() => {
-        copyBtn.textContent = "Copy";
-        if (copyLive.textContent === "Copied command") copyLive.textContent = "";
-      }, 2000);
-    }, () => {});
-  });
-  manifest.append(claim, copyBtn, copyLive);
+  const copyBtn = copyButton("Copy", () => claim.textContent ?? "");
+  manifest.append(claim, copyBtn);
   run.append(hand, manifest);
 
   // Driver: the fields stay mounted and toggle hidden: a refresh never takes the
diff --git a/web/src/copy.ts b/web/src/copy.ts
new file mode 100644
index 00000000..be587024
--- /dev/null
+++ b/web/src/copy.ts
@@ -0,0 +1,53 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The one Copy button. It says Copied only after the clipboard took the text, for 2 s, and one polite
+// live region at the end of the page says the same. A clipboard that is absent (an insecure origin) or
+// refuses is said too: the text is on the page to select.
+
+const COPIED_MS = 2000;
+
+// The region is there before the first press: one that arrives with its words is often not read.
+function region(): HTMLElement {
+  let live = document.getElementById("copy-live");
+  if (!live) {
+    live = document.createElement("span");
+    live.id = "copy-live";
+    live.className = "sr-only";
+    live.setAttribute("role", "status");
+    document.body.append(live);
+  }
+  return live;
+}
+const announce = (text: string) => { region().textContent = text; };
+
+// copyText puts text on the clipboard and resolves whether it went.
+export async function copyText(text: string): Promise<boolean> {
+  try {
+    await navigator.clipboard.writeText(text);
+    return true;
+  } catch { return false; }
+}
+
+// copyButton copies text, read at the press. onResult is told whether it went.
+export function copyButton(label: string, text: string | (() => string), onResult?: (copied: boolean) => void): HTMLButtonElement {
+  const b = document.createElement("button");
+  b.type = "button";
+  b.className = "copy";
+  b.dataset.act = "copy";
+  b.textContent = label;
+  region();
+  let back: ReturnType<typeof setTimeout> | undefined;
+  b.onclick = async () => {
+    const copied = await copyText(typeof text === "string" ? text : text());
+    const words = copied ? "Copied" : "Copy failed: select the text";
+    b.textContent = words;
+    announce(words);
+    clearTimeout(back);
+    back = setTimeout(() => {
+      b.textContent = label;
+      announce("");
+    }, COPIED_MS);
+    onResult?.(copied);
+  };
+  return b;
+}
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index 32ae9d3f..d3635cd9 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -17,6 +17,7 @@ import {
   type Lesson,
   type LessonsResponse,
 } from "./lessons-api";
+import { copyButton } from "./copy";
 import { timeText } from "./format";
 import { personOf } from "./person";
 import { cachedCapabilities, fetchInstall } from "./install-banner";
@@ -53,14 +54,13 @@ function metaItem(label: string, value: Node | string): HTMLElement {
   return wrap;
 }
 
-function copyableExample(title: string, text: string, onCopied: (msg: string) => void): HTMLElement {
+function copyableExample(title: string, text: string): HTMLElement {
   const box = el("div", { className: "lesson-example" });
   const head = el("div", { className: "lesson-example-head" });
   head.append(el("strong", { textContent: title }));
-  const copyBtn = button("Copy", "copy-example", () => {
-    void navigator.clipboard?.writeText(text).catch(() => {});
-    onCopied(`Copied example: ${title}`);
-  });
+  const copyBtn = copyButton("Copy", text);
+  copyBtn.dataset.act = "copy-example";
+  copyBtn.setAttribute("aria-label", `Copy the example: ${title}`);
   head.append(copyBtn);
   const code = el("pre", { className: "lesson-example-code" });
   code.append(el("code", { textContent: text }));
@@ -599,17 +599,14 @@ export async function mountLessonsPage(
           copyableExample(
             "Pull request or issue comment",
             "/factory remember Run `task chart:check` before handoff when a chart changes.",
-            (msg) => setNotice(msg, "ok"),
           ),
           copyableExample(
             "Room steering message",
             'Click "Remember this" on any human steering message in a room.',
-            (msg) => setNotice(msg, "ok"),
           ),
           copyableExample(
             "CLI",
             `maku learning teach --repo ${repo} "Run task chart:check before handoff when a chart changes."`,
-            (msg) => setNotice(msg, "ok"),
           ),
         );
       }
diff --git a/web/src/policy-editor.ts b/web/src/policy-editor.ts
index c9e69508..2b225c71 100644
--- a/web/src/policy-editor.ts
+++ b/web/src/policy-editor.ts
@@ -4,6 +4,7 @@
 // copy and download of a text. A repository's file is read only for its bindings (B15); its
 // classes are a policy's, edited on the policy's page.
 
+import { copyButton } from "./copy";
 import type { Binding } from "./settings";
 
 // PolicyFile is a repository's .github/maku.yaml: its factory and its bindings (B15),
@@ -49,35 +50,14 @@ function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?:
   return e;
 }
 
-// fileActions copies text or downloads it as the file at path. The label says it was copied:
-// the change of word, not a motion, is the signal.
+// fileActions copies text or downloads it as the file at path.
 export function fileActions(text: () => string, path: string, label = "Copy"): HTMLElement[] {
-  const copy = el("button", label, "copy");
-  copy.type = "button";
-  const status = el("span", "", "copy-status");
-  status.setAttribute("role", "status");
-  status.setAttribute("aria-live", "polite");
+  const copy = copyButton(label, text);
   const filename = path.split("/").at(-1)!;
-  let reset: ReturnType<typeof setTimeout> | undefined;
-  copy.onclick = async () => {
-    try {
-      await navigator.clipboard.writeText(text());
-      copy.textContent = "Copied";
-      status.textContent = `Copied ${filename}.`;
-    } catch {
-      copy.textContent = "Copy failed: select the text";
-      status.textContent = "Copy failed: select the text.";
-    }
-    clearTimeout(reset);
-    reset = setTimeout(() => {
-      copy.textContent = label;
-      status.textContent = "";
-    }, 1500);
-  };
   const download = el("a", "Download", "download");
   download.setAttribute("download", filename);
   download.href = "#";
   // The href is set at the click, so the download is the text as it is then.
   download.onclick = () => { download.href = `data:application/yaml;charset=utf-8,${encodeURIComponent(text())}`; };
-  return [copy, download, status];
+  return [copy, download];
 }
diff --git a/web/src/routine-editor.ts b/web/src/routine-editor.ts
index 3e9e731f..105c2407 100644
--- a/web/src/routine-editor.ts
+++ b/web/src/routine-editor.ts
@@ -1,6 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { api, SignInRequired } from "./api";
+import { copyButton } from "./copy";
 import {
   CRON_PRESETS,
   nextRuns,
@@ -821,22 +822,8 @@ export async function mountRoutineEditor(
     const rightHead = el("div", undefined, "routine-prompt-pane-head");
     rightHead.append(el("h3", `Repo prompt draft (${promptPath} · saved on GitHub)`));
     const rightActions = el("div", undefined, "routine-prompt-pane-actions");
-    const copyPromptBtn = el("button", "Copy prompt");
-    copyPromptBtn.type = "button";
+    const copyPromptBtn = copyButton("Copy prompt", () => promptTextarea.value);
     copyPromptBtn.dataset.act = "copy-prompt";
-    let copyTimer: ReturnType<typeof setTimeout> | undefined;
-    copyPromptBtn.onclick = async () => {
-      try {
-        await navigator.clipboard.writeText(promptTextarea.value);
-        copyPromptBtn.textContent = "Copied";
-      } catch {
-        copyPromptBtn.textContent = "Copy failed";
-      }
-      clearTimeout(copyTimer);
-      copyTimer = setTimeout(() => {
-        copyPromptBtn.textContent = "Copy prompt";
-      }, 1500);
-    };
     rightActions.append(copyPromptBtn);
     if (ghLink) rightActions.append(ghLink);
     rightHead.append(rightActions);
diff --git a/web/src/skill-recs.ts b/web/src/skill-recs.ts
index cba53da6..efe5e438 100644
--- a/web/src/skill-recs.ts
+++ b/web/src/skill-recs.ts
@@ -8,6 +8,7 @@
 
 import { api, SignInRequired } from "./api";
 import { el } from "./controls";
+import { copyButton } from "./copy";
 import { clockTime, dayText, plural } from "./format";
 import { dismissRecommendation, findMore, FIND_MORE_OUTCOMES, type RecCard, type RecsResponse } from "./skills-api";
 
@@ -89,19 +90,13 @@ export async function fileDraft(repo: string, draft: { title: string; body: stri
   return { issue: Number(started.issue), url: String(started.url ?? "") };
 }
 
-async function copyText(text: string, host: HTMLElement, label: string): Promise<boolean> {
-  try {
-    await navigator.clipboard.writeText(text);
-    return true;
-  } catch {
-    // No clipboard (an insecure origin, a refused permission): show the prompt, selected.
-    host.querySelector(".rec-prompt")?.remove();
-    const box = el("textarea", { className: "rec-prompt", readOnly: true, value: text, rows: 8 });
-    box.setAttribute("aria-label", label);
-    host.append(box);
-    box.select();
-    return false;
-  }
+// promptBox shows the prompt, selected, for a page with no clipboard (an insecure origin, a refused permission).
+function promptBox(text: string, host: HTMLElement, label: string): void {
+  host.querySelector(".rec-prompt")?.remove();
+  const box = el("textarea", { className: "rec-prompt", readOnly: true, value: text, rows: 8 });
+  box.setAttribute("aria-label", label);
+  host.append(box);
+  box.select();
 }
 
 const errText = (err: unknown) => (err instanceof Error ? err.message : String(err));
@@ -212,18 +207,13 @@ function cardView(repo: string, c: RecCard, i: number, maint: boolean, get: type
   }
   if (c.prompt) {
     const prompt = c.prompt;
-    const b = actButton("Copy prompt", "rec-copy", sid);
-    let copyTimer: ReturnType<typeof setTimeout> | undefined;
-    b.addEventListener("click", async () => {
-      const copied = await copyText(prompt, row, `Prompt for: ${c.suggestion}`);
+    const b = copyButton("Copy prompt", prompt, (copied) => {
       if (!isCurrent()) return;
-      if (copied) {
-        clearTimeout(copyTimer);
-        b.textContent = "Copied";
-        copyTimer = setTimeout(() => { b.textContent = "Copy prompt"; }, 1800);
-      }
+      if (!copied) promptBox(prompt, row, `Prompt for: ${c.suggestion}`);
       setNotice(copied ? "Prompt copied." : "Copy the prompt from the box below the card.", "ok");
     });
+    b.dataset.act = "rec-copy";
+    b.setAttribute("aria-describedby", sid);
     acts.append(b);
   }
   if (maint) {
diff --git a/web/src/strip.ts b/web/src/strip.ts
index c376fbe4..2a435dd9 100644
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -12,6 +12,7 @@
 
 import type { Snapshot, Viewer } from "./conn";
 import { el } from "./controls";
+import { copyButton } from "./copy";
 import { span } from "./duration";
 import { absoluteTime, timeEl, usd } from "./format";
 import { statusIcon } from "./icons";
@@ -170,36 +171,16 @@ function statusOf(i: StripInput, t: number, timed = true): RunStatus {
   });
 }
 
-const COPY_RESET_MS = 2000;
-
 // withCode sets a line of text with its backticked spans as code, each with a copy button.
 // Every part goes in as text: the line may be agent- or factory-written.
 export function withCode(text: string): Node[] {
-  let live: HTMLSpanElement | undefined;
-  const nodes = text.split(/`([^`]+)`/).flatMap<Node>((part, n) => {
+  return text.split(/`([^`]+)`/).flatMap<Node>((part, n) => {
     if (n % 2 === 0) return part ? [document.createTextNode(part)] : [];
-    const copy = el("button", { type: "button", className: "copy-code", textContent: "Copy" });
+    const copy = copyButton("Copy", part);
+    copy.classList.add("copy-code");
     copy.setAttribute("aria-label", `Copy ${part}`);
-    if (!live) {
-      live = el("span", { className: "sr-only cli-live copy-live" });
-      live.setAttribute("role", "status");
-      live.setAttribute("aria-live", "polite");
-    }
-    const status = live;
-    let revert: ReturnType<typeof setTimeout> | undefined;
-    copy.onclick = () => void navigator.clipboard?.writeText(part).then(() => {
-      clearTimeout(revert);
-      copy.textContent = "Copied";
-      status.textContent = `Copied ${part}`;
-      revert = setTimeout(() => {
-        copy.textContent = "Copy";
-        if (status.textContent === `Copied ${part}`) status.textContent = "";
-      }, COPY_RESET_MS);
-    }, () => {});
     return [el("code", { textContent: part }), copy];
   });
-  if (live) nodes.push(live);
-  return nodes;
 }
 
 const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
diff --git a/web/src/view.ts b/web/src/view.ts
index 4b553dac..e4e91d77 100644
--- a/web/src/view.ts
+++ b/web/src/view.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { copyButton } from "./copy";
 import { plural } from "./format";
 import { api, nav, SignInRequired } from "./api";
 import { type AutoRefreshOptions, mountAutoRefresh } from "./autorefresh";
@@ -553,9 +554,6 @@ function setupSteps(c: { url?: string; issuer?: string; clientID?: string; proje
       after: ["Then: ", { code: "maku status" }, " · ", { code: "maku mcp" }, " for your agent's tools"] }];
 }
 
-// copiedFor is how long a Copy button says Copied before it reverts.
-const copiedFor = 1500;
-
 function note(parts: (string | { code: string })[]): HTMLElement {
   const p = document.createElement("p");
   p.className = "cli-note";
@@ -569,9 +567,8 @@ function note(parts: (string | { code: string })[]): HTMLElement {
 }
 
 // stepItem renders one step: the command in its block, with a Copy button that writes the
-// block's exact text. The label says Copied only once the clipboard took it; with no
-// clipboard (an insecure origin) or a refused write it stays Copy, and the reader selects.
-function stepItem(step: SetupStep, n: number, live: HTMLElement): HTMLLIElement {
+// block's exact text.
+function stepItem(step: SetupStep, n: number): HTMLLIElement {
   const li = document.createElement("li");
   li.className = "cli-step";
   const title = document.createElement("h3");
@@ -580,24 +577,9 @@ function stepItem(step: SetupStep, n: number, live: HTMLElement): HTMLLIElement
   title.textContent = step.title;
   const pre = document.createElement("pre");
   pre.textContent = step.code;
-  const copy = document.createElement("button");
-  copy.type = "button";
-  copy.className = "cli-copy";
-  copy.textContent = "Copy";
+  const copy = copyButton("Copy", step.code);
+  copy.classList.add("cli-copy");
   copy.setAttribute("aria-describedby", title.id);
-  let revert: ReturnType<typeof setTimeout> | undefined;
-  copy.onclick = () => {
-    const write = navigator.clipboard?.writeText(step.code);
-    write?.then(() => {
-      clearTimeout(revert);
-      copy.textContent = "Copied ✓";
-      live.textContent = `Copied: ${step.title}`;
-      revert = setTimeout(() => {
-        copy.textContent = "Copy";
-        if (live.textContent === `Copied: ${step.title}`) live.textContent = "";
-      }, copiedFor);
-    }, () => {});
-  };
   const block = document.createElement("div");
   block.className = "cli-code";
   block.append(copy, pre); // the button floats top-right: the command's lines flow past it
@@ -618,11 +600,7 @@ export function cliSetup(get: typeof fetch = fetch): HTMLDetailsElement {
   summary.textContent = "Use maku from your terminal";
   const card = document.createElement("div");
   card.className = "cli-card";
-  const live = document.createElement("span");
-  live.className = "cli-live";
-  live.setAttribute("role", "status");
-  live.setAttribute("aria-live", "polite");
-  d.append(summary, card, live);
+  d.append(summary, card);
   const say = (msg: string) => {
     const p = document.createElement("p");
     p.className = "cli-message";
@@ -640,7 +618,7 @@ export function cliSetup(get: typeof fetch = fetch): HTMLDetailsElement {
       if (!steps) return say("maku is not set up on this broker: it has no maku client.");
       const ol = document.createElement("ol");
       ol.className = "cli-steps";
-      ol.append(...steps.map((s, i) => stepItem(s, i + 1, live)));
+      ol.append(...steps.map((s, i) => stepItem(s, i + 1)));
       card.replaceChildren(ol);
     } catch (err) {
       asked = false;
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/class-card.test.ts test/cli-setup.test.ts test/controls.test.ts test/copy.test.ts test/one-form.test.ts test/skill-recs.test.ts test/strip.test.ts)
```

Expected:

```text
Tests 252 passed (252)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/class-card.ts web/src/controls.ts web/src/copy.ts web/src/lessons.ts web/src/policy-editor.ts web/src/routine-editor.ts web/src/skill-recs.ts web/src/strip.ts web/src/view.ts web/test/class-card.test.ts web/test/cli-setup.test.ts web/test/controls.test.ts web/test/copy.test.ts web/test/one-form.test.ts web/test/skill-recs.test.ts web/test/strip.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): copy text one way"
```

### Task 6: One external link

**Requirement:** S10. Some links out of the app opened in the same tab and few said where they lead.

An address that is not `https:` stays text. GitHub's titles enter as text.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/class-card.ts`
- Modify: `web/src/coordination.ts`
- Modify: `web/src/decisions.ts`
- Modify: `web/src/evidence.ts`
- Modify: `web/src/lessons.ts`
- Create: `web/src/links.ts`
- Modify: `web/src/needs.ts`
- Modify: `web/src/newtask.ts`
- Modify: `web/src/projects.ts`
- Modify: `web/src/room-lessons.ts`
- Modify: `web/src/routine-detail.ts`
- Modify: `web/src/routine-editor.ts`
- Modify: `web/src/routines.ts`
- Modify: `web/src/run-setup.ts`
- Modify: `web/src/skill-recs.ts`
- Modify: `web/src/skills.ts`
- Modify: `web/src/strip.ts`
- Modify: `web/src/summary.ts`
- Modify: `web/src/team-panel.ts`
- Test: `web/test/class-card.test.ts`
- Test: `web/test/lessons.test.ts`
- Create: `web/test/links.test.ts`
- Test: `web/test/newtask.test.ts`
- Test: `web/test/one-form.test.ts`
- Test: `web/test/projects.test.ts`
- Test: `web/test/room.test.ts`
- Test: `web/test/run-setup.test.ts`
- Test: `web/test/settings.test.ts`
- Test: `web/test/skills.test.ts`
- Test: `web/test/strip.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: `links.ts`: `outLink(label, url, cls?)` (the third parameter is an optional addition) and `isHttps(url)`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/class-card.test.ts b/web/test/class-card.test.ts
index fb093772..9d4c740b 100644
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -150,7 +150,7 @@ describe("a class card", () => {
     p.exceptions[0].expiresAt = "2026-12-08T09:00:00Z";
     const now = () => Date.parse("2026-11-10T00:00:00Z");
     const c = classCard(p.report.classes[0], { ...ctx(p), now });
-    expect(c.textContent).toContain("Promotion requested by @me 1 d ago: pull request opened #7 (threshold 20)");
+    expect(c.textContent).toContain("Promotion requested by @me 1 d ago: pull request opened #7 ↗ (threshold 20)");
     expect(c.querySelector(".class-promotions time")?.getAttribute("datetime")).toBe("2026-11-09");
     const until = c.querySelector(".class-exceptions time")!;
     expect(c.querySelector(".class-exceptions")?.textContent).toContain(` until ${until.textContent}.`);
@@ -158,7 +158,7 @@ describe("a class card", () => {
     expect(classCard(p.report.classes[0], { ...ctx(p), now: () => Date.parse("2027-01-01T00:00:00Z") }).querySelector(".class-exceptions")?.textContent)
       .toContain(", expired 23 d ago.");
     p.promotions[0] = { ...p.promotions[0], threshold: 12, exceptionId: "e1" };
-    expect(classCard(p.report.classes[0], ctx(p)).textContent).toContain("pull request opened #7 (under exception e1, threshold 12)");
+    expect(classCard(p.report.classes[0], ctx(p)).textContent).toContain("pull request opened #7 ↗ (under exception e1, threshold 12)");
     expect(c.querySelector('a[href="https://github.com/o/r/pull/7"]')).not.toBeNull();
     expect(c.textContent).toContain("Exception: 12 agreed decisions instead of 20, approved");
   });
@@ -286,7 +286,7 @@ describe("a class card", () => {
     const c = classCard(p.report.classes[0], ctx(p));
     expect(c.querySelector(".class-demoted")?.textContent).toBe(
       "Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). It runs in shadow until maku's promotion pull request is merged unchanged.");
-    expect(c.querySelector(".promotion-intent")?.textContent).toBe("Pull request #94 open: merge it unchanged.");
+    expect(c.querySelector(".promotion-intent")?.textContent).toBe("Pull request #94 open: merge it unchanged. ↗");
     expect(c.querySelector("button.primary")).toBeNull();
   });
   it("says a repository-held promotion opens a pull request, never to set mode: live by hand", () => {
@@ -328,7 +328,7 @@ describe("a class card", () => {
       { class: "docs", kind: "raise", pullRequest: 93, branch: "factory/promote-docs-ba5e000", head: "c".repeat(40), want: "d".repeat(64),
         openedBy: "merger[bot]", openedAt: "2026-12-19T12:00:00Z", state, ...(reason ? { reason } : {}) }] } };
     const line = classCard(p.report.classes[0], ctx(p)).querySelector(".promotion-intent");
-    expect(line?.textContent).toBe(words);
+    expect(line?.textContent).toBe(`${words} ↗`);
     expect(line?.querySelector("a")?.getAttribute("href")).toBe("https://github.com/o/r/pull/93");
   });
   it("shows no intent line before the pull request exists, nor for an unknown state, and never the branch", () => {
@@ -353,7 +353,7 @@ describe("a class card", () => {
       { class: "docs", kind: "raise", pullRequest: 93, branch: "b", head: "c".repeat(40), want: "d".repeat(64), openedBy: "m[bot]",
         openedAt: "2026-12-19T12:00:00Z", state: "vetoed", reason: "below_minimum" }] } };
     expect(classCard(p.report.classes[0], ctx(p)).querySelector(".promotion-intent")?.textContent)
-      .toBe("#93 merged but did not promote. Needs more decisions you agree with.");
+      .toBe("#93 merged but did not promote. Needs more decisions you agree with. ↗");
   });
   it.each<[string, string | undefined, string | undefined]>([
     ["a repository-held class", "repository", undefined],
@@ -456,7 +456,7 @@ describe("a class card", () => {
     const c = classCard(p.report.classes[0], ctx(p));
     expect(c.querySelector(".evidence-progress")?.textContent)
       .toBe("2 of 5 agreed since the wrong call on #412: in all, you merged or approved 14 unchanged, changed 1, closed 2. 1 wrong call. Rollback drill: done.");
-    expect(c.querySelector(".evidence-wrong")?.textContent).toBe("Last wrong call: #412, a maintainer requested changes on the commit it would have merged.");
+    expect(c.querySelector(".evidence-wrong")?.textContent).toBe("Last wrong call: #412 ↗, a maintainer requested changes on the commit it would have merged.");
     expect(c.querySelector(".evidence-wrong a")?.getAttribute("href")).toBe("https://github.com/o/r/pull/412");
     expect(c.querySelector(".promote-blockers li")?.textContent)
       .toBe("Needs 3 more decisions you agree with: 2 of 5 agreed since the wrong call on #412. Merge unchanged the pull requests it would have merged.");
@@ -469,7 +469,7 @@ describe("a class card", () => {
       shadow: { ...ev().shadow, mergedUnchanged: 13, reported: 1 } });
     const c = classCard(p.report.classes[0], ctx(p));
     expect(c.querySelector(".evidence-progress")?.textContent).toContain("you merged or approved 14 unchanged");
-    expect(c.querySelector(".evidence-wrong")?.textContent).toBe("Last wrong call: #7, a maintainer reported it as wrong.");
+    expect(c.querySelector(".evidence-wrong")?.textContent).toBe("Last wrong call: #7 ↗, a maintainer reported it as wrong.");
   });
 
   // CS2: a held policy's file already says live, so the card says what to add instead.
diff --git a/web/test/lessons.test.ts b/web/test/lessons.test.ts
index d2af8651..913cca6e 100644
--- a/web/test/lessons.test.ts
+++ b/web/test/lessons.test.ts
@@ -573,7 +573,7 @@ describe("mountLessonsPage", () => {
     codifyBtn.click();
 
     await vi.waitFor(() => expect(app.querySelector(".lesson-pr-link")?.getAttribute("href")).toBe("https://github.com/Smana/maku/pull/42"));
-    expect(app.querySelector(".lesson-pr-link")?.textContent).toBe("PR #42");
+    expect(app.querySelector(".lesson-pr-link")?.textContent).toBe("PR #42 ↗");
   });
 
   it("shows a loading skeleton immediately and fetches repositories and lessons in parallel when ?repo= is set", async () => {
diff --git a/web/test/links.test.ts b/web/test/links.test.ts
new file mode 100644
index 00000000..229ef7d0
--- /dev/null
+++ b/web/test/links.test.ts
@@ -0,0 +1,16 @@
+import { describe, expect, it } from "vitest";
+import { outLink } from "../src/links";
+
+describe("outLink", () => {
+  it("opens a new tab, and says so to the eye and to assistive technology", () => {
+    const a = outLink("PR #7", "https://github.com/o/r/pull/7", "chip") as HTMLAnchorElement;
+    expect([a.textContent, a.getAttribute("aria-label"), a.target, a.rel, a.className])
+      .toEqual(["PR #7 ↗", "PR #7 (opens in a new tab)", "_blank", "noopener noreferrer", "chip"]);
+  });
+  it.each(["javascript:alert(1)", "http://example.com/", "/r/3kq7x2ma", "not a url"])("keeps %s as text", (url) => {
+    const n = outLink("open", url);
+    expect([n.nodeType, n.textContent]).toEqual([Node.TEXT_NODE, `open (${url})`]);
+  });
+  it("sets a hostile label as text", () =>
+    expect((outLink("<img src=x>", "https://example.com/") as HTMLElement).querySelector("img")).toBeNull());
+});
diff --git a/web/test/newtask.test.ts b/web/test/newtask.test.ts
index 09e4bc57..8bc0d947 100644
--- a/web/test/newtask.test.ts
+++ b/web/test/newtask.test.ts
@@ -487,7 +487,7 @@ describe("New task into a project", () => {
     (root.querySelector('button[data-act="start-task"]') as HTMLButtonElement).click();
     await vi.waitFor(() => expect(root.querySelector(".new-task-filed")?.textContent).toContain("#42"));
     const note = root.querySelector(".new-task-filed-project") as HTMLElement;
-    expect(note.textContent).toBe("Filed under the project <b>SSO</b> for tenants.");
+    expect(note.textContent).toBe("Filed under the project <b>SSO</b> for tenants ↗.");
     expect(note.querySelector("a")?.getAttribute("href")).toBe("https://github.com/acme/platform/issues/412");
     expect(note.querySelector("b")).toBeNull();
   });
@@ -512,7 +512,7 @@ describe("New task into a project", () => {
     (root.querySelector('button[data-act="start-task"]') as HTMLButtonElement).click();
     await vi.waitFor(() => expect(root.querySelector(".new-task-filed-project")).not.toBeNull());
     const note = root.querySelector(".new-task-filed-project") as HTMLElement;
-    expect(note.textContent).toBe("Not linked under the project: #43. Add it as a sub-issue of <b>SSO</b> for tenants on GitHub.");
+    expect(note.textContent).toBe("Not linked under the project: #43 ↗. Add it as a sub-issue of <b>SSO</b> for tenants ↗ on GitHub.");
     expect([...note.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([
       "https://github.com/acme/web/issues/43", "https://github.com/acme/platform/issues/412"]);
   });
diff --git a/web/test/one-form.test.ts b/web/test/one-form.test.ts
index 2b1d0f22..e76415e7 100644
--- a/web/test/one-form.test.ts
+++ b/web/test/one-form.test.ts
@@ -11,6 +11,7 @@ const rules: [what: string, pattern: RegExp, home: string[]][] = [
   ["an amount formatted by hand", /Intl\.NumberFormat|1e6\)\.toFixed/, ["format.ts"]],
   ["a principal cut by hand", /shortPrincipal|idTail|replace\("human:"/, ["person.ts"]],
   ["a clipboard write", /clipboard\??\.writeText/, ["copy.ts"]],
+  ["a link out of the app", /target(: | = )"_blank"/, ["links.ts", "render.ts"]],
   ["a count that agrees by hand", /=== 1 \? ""|(const|function) plural\b/, ["format.ts"]],
 ];
 
diff --git a/web/test/projects.test.ts b/web/test/projects.test.ts
index 71cd52a0..d833a1d4 100644
--- a/web/test/projects.test.ts
+++ b/web/test/projects.test.ts
@@ -189,7 +189,7 @@ describe("mountProject", () => {
     expect(line.querySelector(".needs-pill")?.textContent).toBe("1 needs you");
     expect(line.querySelector(".project-cost")?.textContent).toBe("Cost $8.42");
     const umbrella = line.querySelector<HTMLAnchorElement>(".project-umbrella a")!;
-    expect([umbrella.textContent, umbrella.getAttribute("href")]).toEqual(["acme/platform#412", "https://github.com/acme/platform/issues/412"]);
+    expect([umbrella.textContent, umbrella.getAttribute("href")]).toEqual(["acme/platform#412 ↗", "https://github.com/acme/platform/issues/412"]);
     expect(app.querySelector(".project-stale")).toBeNull();
     const two = await page(view({ needsYou: 2, costMicroUSD: undefined, state: "closed" }));
     expect(two.querySelector(".project-summary .needs-pill")?.textContent).toBe("2 need you");
@@ -217,8 +217,8 @@ describe("mountProject", () => {
     expect(tr.querySelector(".row-status-words")?.textContent).toBe("Implementing");
     const prs = [...tr.querySelectorAll(".pr-link")];
     expect(prs.map((p) => [p.querySelector("a")?.textContent, p.querySelector("a")?.getAttribute("href"), p.querySelector(".pr-state")?.textContent])).toEqual([
-      ["#420", "https://github.com/acme/platform/pull/420", "open"],
-      ["acme/web#77", "https://github.com/acme/web/pull/77", "merged"],
+      ["#420 ↗", "https://github.com/acme/platform/pull/420", "open"],
+      ["acme/web#77 ↗", "https://github.com/acme/web/pull/77", "merged"],
     ]);
     // A pull request link is not the row's stretched link: it stays clickable above it.
     expect(prs[0].querySelector("a")?.classList.contains("task-link")).toBe(false);
@@ -230,7 +230,7 @@ describe("mountProject", () => {
     const tr = app.querySelectorAll("table.project-members tbody tr")[1];
     expect(tr.className).toBe("");
     const link = tr.querySelector<HTMLAnchorElement>("a")!;
-    expect([link.getAttribute("href"), link.textContent, link.target]).toEqual(["https://github.com/acme/platform/issues/414", "#414 <b>Docs</b>", "_blank"]);
+    expect([link.getAttribute("href"), link.textContent, link.target]).toEqual(["https://github.com/acme/platform/issues/414", "#414 <b>Docs</b> ↗", "_blank"]);
     expect(app.querySelector("b")).toBeNull();
     expect(tr.querySelector(".chip-phase")?.textContent).toBe("Closed");
     expect(tr.lastElementChild?.textContent).toBe("—");
diff --git a/web/test/room.test.ts b/web/test/room.test.ts
index fa5d239e..a5e7a842 100644
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -914,7 +914,7 @@ describe("the room page", () => {
       const p = page((async () => ok(want)) as unknown as typeof fetch);
       await vi.advanceTimersByTimeAsync(0);
       expect(p.app.querySelector(".page-header")?.textContent).toContain("#42");
-      expect(p.app.querySelector(".rail .link-pr")?.textContent).toBe("PR #2239");
+      expect(p.app.querySelector(".rail .link-pr")?.textContent).toBe("PR #2239 ↗");
       expect(p.app.querySelector<HTMLElement>(".summary-error")!.hidden).toBe(true);
     });
 
diff --git a/web/test/run-setup.test.ts b/web/test/run-setup.test.ts
index 629da85f..1d214420 100644
--- a/web/test/run-setup.test.ts
+++ b/web/test/run-setup.test.ts
@@ -98,7 +98,7 @@ describe("rail links", () => {
     expect(box.hidden).toBe(false);
     expect(box.querySelector("h2")?.textContent).toBe("Links");
     expect(box.getAttribute("aria-labelledby")).toBe(box.querySelector("h2")!.id);
-    expect(linkTexts(s)).toEqual(["Issue #74", "PR #77", "Dashboards: Room · Run · Task · Life"]);
+    expect(linkTexts(s)).toEqual(["Issue #74 ↗", "PR #77 ↗", "Dashboards: Room ↗ · Run ↗ · Task ↗ · Life ↗"]);
     const hrefs = [...box.querySelectorAll("a")].map((a) => [a.getAttribute("href"), a.target, a.rel]);
     expect(hrefs).toEqual([
       ["https://github.com/o/r/issues/74", "_blank", "noopener noreferrer"], ["https://github.com/o/r/pull/77", "_blank", "noopener noreferrer"],
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
index e5ae77cd..09160e33 100644
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -142,7 +142,7 @@ describe("the repository page", () => {
     expect(calls).toContain(`POST /api/policy/promotions {"repository":"Smana/cloud-native-ref","class":"docs-links"}`);
     const pre = app.querySelector("pre.proposal-file");
     expect(pre?.textContent).toBe(proposal.file);
-    const edit = [...app.querySelectorAll("a")].find((a) => a.textContent === "edit the file on GitHub");
+    const edit = [...app.querySelectorAll("a")].find((a) => a.textContent === "edit the file on GitHub ↗");
     expect(edit?.getAttribute("href")).toBe(proposal.editURL);
     expect(app.querySelector("pre.proposal-command")?.textContent).toBe("gh pr create --repo Smana/cloud-native-ref");
   });
@@ -157,7 +157,7 @@ describe("the repository page", () => {
     }));
     [...app.querySelectorAll("button")].find((b) => b.textContent === "Promote to live")!.click();
     await settle();
-    const opened = [...app.querySelectorAll("a")].find((a) => a.textContent === "Open the promotion pull request");
+    const opened = [...app.querySelectorAll("a")].find((a) => a.textContent === "Open the promotion pull request ↗");
     expect(opened?.getAttribute("href")).toBe(url);
     expect(app.querySelector("pre.proposal-file")).toBeNull();
     expect([...app.querySelectorAll("button")].map((b) => b.textContent)).not.toContain("Merged");
diff --git a/web/test/skills.test.ts b/web/test/skills.test.ts
index f28174da..0ffdc44d 100644
--- a/web/test/skills.test.ts
+++ b/web/test/skills.test.ts
@@ -310,7 +310,7 @@ describe("Skills tab", () => {
     expect(app.querySelector(".skill-run-meta")?.textContent).toContain("implementer");
     expect(app.querySelector('.skill-summary button[data-act="stop-skill"]')).not.toBeNull();
     expect(app.querySelector('nav.breadcrumb a')?.textContent).toBe("All skills");
-    expect(app.querySelector('a[data-act="edit-on-github"]')?.getAttribute("href")).toContain("/blob/0123456/");
+    expect(app.querySelector('a.skill-edit')?.getAttribute("href")).toContain("/blob/0123456/");
     expect(app.querySelector("textarea.skill-editor")).toBeNull(); // no in-browser editing (D17)
     expect(app.querySelector(".skill-stats")?.textContent).toContain("Offered12");
   });
diff --git a/web/test/strip.test.ts b/web/test/strip.test.ts
index e385d26e..ebc4fa65 100644
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -85,7 +85,7 @@ describe("the run status line", () => {
       step: { kind: "pr" as const, label: "review and merge or close PR #42", url: "https://github.com/o/r/pull/42" } };
     strip.update(input({ summary: sum }));
     const a = h.querySelector(".run-status a") as HTMLAnchorElement;
-    expect(a.textContent).toBe("Waiting — review and merge PR #42");
+    expect(a.textContent).toBe("Waiting — review and merge PR #42 ↗");
     expect(a.href).toBe("https://github.com/o/r/pull/42");
     strip.update(input({ summary: { ...sum, step: { ...sum.step, url: "https://evil.example/x" } } }));
     expect(h.querySelector(".run-status a")).toBeNull();
@@ -198,7 +198,7 @@ describe("the title strip", () => {
   it("heads the page with the issue title and sets the tab title", () => {
     const { h, strip } = mount();
     strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: summary(), needs: 0 });
-    expect(h.querySelector("h1")?.textContent).toBe("#74 Chat view: pair tool calls");
+    expect(h.querySelector("h1")?.textContent).toBe("#74 Chat view: pair tool calls ↗");
     expect(document.title).toBe("#74 Chat view: pair tool calls · Implementing · Maku");
   });
   it("keeps the product name when there is no phase", () => {
@@ -286,7 +286,7 @@ describe("the title strip", () => {
       const { h, strip } = mount();
       const step = { kind: "pr" as const, label: "review and merge or close PR #77", url: "https://github.com/o/r/pull/77" };
       strip.update(input({ summary: { ...summary(), step } }));
-      expect(yourMove(h)).toEqual(["An approver decidesWhy: the policy needs a maintainer's approval", "Your move: review and merge or close PR #77"]);
+      expect(yourMove(h)).toEqual(["An approver decidesWhy: the policy needs a maintainer's approval", "Your move: review and merge or close PR #77 ↗"]);
       const merge = { kind: "merge" as const, id: "77", what: "merge it", url: step.url };
       // Still drops a step already listed in summary.needsYou even when needs is 0.
       strip.update(input({ needs: 0, summary: { ...summary(), step, needsYou: [merge] } }));
@@ -334,7 +334,7 @@ describe("the title strip", () => {
     const step = { kind: "pr" as const, label: "review and merge or close PR #77", url: "https://github.com/o/r/pull/77" };
     strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: { ...summary(), step }, needs: 0 });
     const line = [...h.querySelectorAll(".waiting")].find((d) => d.textContent?.startsWith("Your move"))!;
-    expect(line.textContent).toBe("Your move: review and merge or close PR #77");
+    expect(line.textContent).toBe("Your move: review and merge or close PR #77 ↗");
     expect(line.querySelector("a")?.getAttribute("href")).toBe(step.url);
     // An off-GitHub URL is not linked, only said.
     strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, needs: 0,
@@ -394,10 +394,10 @@ describe("the title strip", () => {
     strip.update(input());
     const a = h.querySelector("h1 a")!;
     expect(a.getAttribute("href")).toBe("https://github.com/o/r/issues/74");
-    expect(a.textContent).toBe("#74 Chat view: pair tool calls");
+    expect(a.textContent).toBe("#74 Chat view: pair tool calls ↗");
     strip.update(input({ summary: summary({ issue: { number: 3, url: "https://github.com/o/r/issues/3" } }) }));
     expect(h.querySelector("h1")?.textContent).toBe("Room 3kq7x2ma");
-    expect(h.querySelector<HTMLAnchorElement>(".strip-crumbs a[href='https://github.com/o/r/issues/3']")?.textContent).toBe("#3");
+    expect(h.querySelector<HTMLAnchorElement>(".strip-crumbs a[href='https://github.com/o/r/issues/3']")?.textContent).toBe("#3 ↗");
   });
   it("renders untrusted text as text, never as markup", () => {
     const { h, strip } = mount();
@@ -405,7 +405,7 @@ describe("the title strip", () => {
     strip.update(input({ summary: summary({ reason: evil, next: evil, issue: { number: 1, url: "https://x.example/1", title: evil },
       run: { id: evil, role: evil } }) }));
     expect(h.querySelector("img")).toBeNull();
-    expect(h.querySelector("h1")?.textContent).toBe(`#1 ${evil}`);
+    expect(h.querySelector("h1")?.textContent).toBe(`#1 ${evil} ↗`);
   });
   it("links only https URLs", () => {
     const { h, strip } = mount();
@@ -701,14 +701,14 @@ describe("the strip's breadcrumb", () => {
     const nav = h.querySelector<HTMLElement>("nav.strip-crumbs")!;
     expect(nav.getAttribute("aria-label")).toBe("Breadcrumb");
     expect(nav.hidden).toBe(false);
-    expect(crumbs(h)).toEqual([["<b>SSO</b>", "/projects/k3f7a2qz"], ["Smana/maku", "https://github.com/Smana/maku"], ["#74", "https://github.com/o/r/issues/74"]]);
+    expect(crumbs(h)).toEqual([["<b>SSO</b>", "/projects/k3f7a2qz"], ["Smana/maku ↗", "https://github.com/Smana/maku"], ["#74 ↗", "https://github.com/o/r/issues/74"]]);
     expect(h.querySelector("b")).toBeNull();
     expect(h.querySelector(".chip-project")).toBeNull(); // the chip is gone: the trail says it
   });
   it("leaves the project out without one, and the repository unlinked off GitHub", () => {
     const { h, strip } = mount();
     strip.update(input({ summary: summary() }));
-    expect(crumbs(h)).toEqual([["o/r", "https://github.com/o/r"], ["#74", "https://github.com/o/r/issues/74"]]);
+    expect(crumbs(h)).toEqual([["o/r ↗", "https://github.com/o/r"], ["#74 ↗", "https://github.com/o/r/issues/74"]]);
     strip.update(input({ summary: summary({ repository: "acme/tool", pr: null, issue: { number: 3, url: "http://git.example/3" } }) }));
     expect(crumbs(h)).toEqual([["acme/tool", ""], ["#3", ""]]);
   });
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/class-card.test.ts test/lessons.test.ts test/links.test.ts test/newtask.test.ts test/one-form.test.ts test/projects.test.ts test/room.test.ts test/run-setup.test.ts test/settings.test.ts test/skills.test.ts test/strip.test.ts)
```

Expected:

```text
FAIL  test/class-card.test.ts > a class card > lists the class's own promotion and exception inside it
FAIL  test/class-card.test.ts > a class card > names and links the wrong call that restarted the count
FAIL  test/class-card.test.ts > a class card > says a demoted class with maku's promotion open runs in shadow until it merges, and offers no second one
FAIL  test/class-card.test.ts > a class card > says a maintainer reported the merge
FAIL  test/class-card.test.ts > a class card > says a vetoed blocker without the class's evidence in words that need no count
... and 21 more
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index fa1bf4bc..a3ee693d 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -520,6 +520,10 @@ tick.
 `copyButton` (`web/src/copy.ts`): "Copied" for 2 s, only once the clipboard took the text, else "Copy
 failed: select the text". One polite live region says the same.
 
+### Links out
+`outLink` (`web/src/links.ts`): a new tab, `↗` after the label, "(opens in a new tab)" in its name. A URL
+that is not https stays text.
+
 ### Names
 A person is `personName` (`web/src/person.ts`): "you", else `@login`, else the first four characters of the
 id. The kind a principal starts with (`human:`) is never shown; the whole id is the title, and sits beside
diff --git a/web/src/app.css b/web/src/app.css
index 1f893ae5..0306a9a6 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -644,6 +644,8 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
   color: var(--link); font-size: var(--text-small); font-weight: 700;
 }
 .clip-toggle:hover { box-shadow: none; text-decoration: underline; }
+/* A link in agent prose leaves the app too: the mark for the eye, its words for assistive technology. */
+.md a[target="_blank"]::after { content: " \2197"; content: " \2197" / " (opens in a new tab)"; }
 .bubble .md > :first-child { margin-top: 0; } .bubble .md > :last-child { margin-bottom: 0; }
 /* A brief (chat.ts's briefKind): folded to its kind and first line on the bubble's own surface,
    the full text under it in the DOM, so copy and find-in-page still reach it. */
diff --git a/web/src/class-card.ts b/web/src/class-card.ts
index 91049da4..021b0d73 100644
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -9,6 +9,7 @@
 import { bindingAnchor } from "./binding-editor";
 import { copyButton } from "./copy";
 import { plural, usd } from "./format";
+import { outLink } from "./links";
 import { personOf } from "./person";
 import { modeMeaning } from "./policy-describe";
 import { patternDetails } from "./policy-words";
@@ -208,9 +209,7 @@ const wrongKinds: Record<string, string> = {
 // wrongLine is the wrong call that restarted the count, linked.
 function wrongLine(w: WrongCall, repository: string): HTMLElement {
   const p = el("p", undefined, "evidence-wrong");
-  const a = el("a", `#${w.pullRequest}`);
-  a.href = `https://github.com/${repository}/pull/${w.pullRequest}`;
-  p.append("Last wrong call: ", a, `, ${wrongKinds[w.kind] ?? w.kind.replaceAll("_", " ")}.`);
+  p.append("Last wrong call: ", outLink(`#${w.pullRequest}`, `https://github.com/${repository}/pull/${w.pullRequest}`), `, ${wrongKinds[w.kind] ?? w.kind.replaceAll("_", " ")}.`);
   return p;
 }
 
@@ -381,9 +380,7 @@ export function intentLine(i: PromotionIntent | undefined, c: ClassReport, repos
   }
   const p = el("p", undefined, "promotion-intent");
   p.dataset.state = i.state;
-  const a = el("a", words);
-  a.href = `https://github.com/${repository}/pull/${i.pullRequest}`;
-  p.append(a);
+  p.append(outLink(words, `https://github.com/${repository}/pull/${i.pullRequest}`));
   return p;
 }
 
@@ -395,9 +392,7 @@ function promotionsOf(cls: string, ctx: CardContext): HTMLElement | undefined {
     const line = el("p", `Promotion requested by ${personOf(p.requestedBy)} `);
     line.append(timeText(p.requestedAt, (ctx.now ?? Date.now)()), `: ${p.state === "pr_opened" ? "pull request opened" : p.state.replaceAll("_", " ")}`);
     if (p.pullRequest) {
-      const a = el("a", ` #${p.pullRequest}`);
-      a.href = p.pullRequestURL || `https://github.com/${p.repository}/pull/${p.pullRequest}`;
-      line.append(a);
+      line.append(" ", outLink(`#${p.pullRequest}`, p.pullRequestURL || `https://github.com/${p.repository}/pull/${p.pullRequest}`));
     }
     line.append(` (${p.exceptionId ? `under exception ${p.exceptionId}, ` : ""}threshold ${p.threshold})`);
     box.append(line);
@@ -443,11 +438,8 @@ export function showProposal(main: HTMLElement, p: Proposal, command = "", held
     return;
   }
   const lead = el("p", `Change line ${p.line} of ${p.path} from mode: shadow to mode: live, as below, then propose it as a pull request`);
-  if (p.editURL) {
-    const a = el("a", "edit the file on GitHub");
-    a.href = p.editURL;
-    lead.append(": ", a);
-  } else lead.append(" to the repository Flux applies it from.");
+  if (p.editURL) lead.append(": ", outLink("edit the file on GitHub", p.editURL));
+  else lead.append(" to the repository Flux applies it from.");
   box.append(lead, el("pre", p.file, "proposal-file"));
   if (command) box.append(el("pre", command, "proposal-command"));
   box.append(copyButton("Copy the file", p.file));
@@ -458,9 +450,7 @@ function showPromotionPR(main: HTMLElement, url: string) {
   const box = el("section", undefined, "proposal");
   box.append(el("h2", "Your promotion pull request"));
   const lead = el("p");
-  const a = el("a", "Open the promotion pull request");
-  a.href = url;
-  lead.append(a, ". The factory opened it with the one-line mode change and its supporting decisions. A maintainer still merges it.");
+  lead.append(outLink("Open the promotion pull request", url), ". The factory opened it with the one-line mode change and its supporting decisions. A maintainer still merges it.");
   box.append(lead);
   main.prepend(box);
 }
diff --git a/web/src/coordination.ts b/web/src/coordination.ts
index e1afc172..d9daf662 100644
--- a/web/src/coordination.ts
+++ b/web/src/coordination.ts
@@ -6,6 +6,7 @@
 // string goes in as text; only a C2 room id or a GitHub issue/PR URL becomes a link.
 
 import { plural } from "./format";
+import { outLink } from "./links";
 import { el } from "./controls";
 import { personaLabel, tone } from "./flow";
 import { glyph, glyphFor } from "./glyphs";
@@ -46,8 +47,8 @@ export function renderCoordinationNode(n: CoordinationNode): HTMLLIElement {
   li.append(meta);
   const links = el("div", { className: "rail-coordination-links" });
   if (n.room) links.append(link("room", `/r/${n.room}`, roomId.test(n.room)));
-  if (n.issueURL) links.append(link("issue", n.issueURL, githubURL.test(n.issueURL)));
-  if (n.prURL) links.append(link("PR", n.prURL, githubURL.test(n.prURL)));
+  if (n.issueURL) links.append(githubURL.test(n.issueURL) ? outLink("issue", n.issueURL) : link("issue", "", false));
+  if (n.prURL) links.append(githubURL.test(n.prURL) ? outLink("PR", n.prURL) : link("PR", "", false));
   if (links.childElementCount) li.append(links);
   return li;
 }
diff --git a/web/src/decisions.ts b/web/src/decisions.ts
index 3684fcd5..d995a189 100644
--- a/web/src/decisions.ts
+++ b/web/src/decisions.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { outLink } from "./links";
 import { REASONS } from "./reasons";
 import { timeText } from "./settings-api";
 import { approvalRuleHref, repoPath } from "./summary";
@@ -63,8 +64,7 @@ export function recentDecisions(recent: Recent, now: number = Date.now()): HTMLT
   table.tHead!.append(head);
   for (const d of recent.decisions) {
     const row = el("tr");
-    const link = el("a", `#${d.pullRequest}`);
-    link.href = d.commentURL;
+    const link = outLink(`#${d.pullRequest}`, d.commentURL);
     let policyCell: string | Node = d.policy;
     if (d.policy && recent.repository) {
       const pLink = el("a", d.policy);
diff --git a/web/src/evidence.ts b/web/src/evidence.ts
index 966b86db..9783959d 100644
--- a/web/src/evidence.ts
+++ b/web/src/evidence.ts
@@ -4,10 +4,11 @@
 // pull request's head, rendered from summary/v1's status.evidence above Merge policy. Every string
 // goes in as text; external links use safeLink (https only).
 
+import { outLink } from "./links";
 import { plural } from "./format";
 import { el } from "./controls";
 import { span } from "./duration";
-import { safeLink, type Evidence, type Summary } from "./summary";
+import { type Evidence, type Summary } from "./summary";
 
 function shortHead(head?: string): string {
   if (!head) return "";
@@ -134,7 +135,7 @@ export function renderEvidence(root: HTMLElement, s: Summary, onSelectShots?: (r
 
   if (ev.comment) {
     const p = el("p", { className: "evidence-comment" });
-    p.append(safeLink("PR evidence comment", ev.comment));
+    p.append(outLink("PR evidence comment", ev.comment));
     d.append(p);
   }
 
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index d3635cd9..52c08897 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -19,6 +19,7 @@ import {
 } from "./lessons-api";
 import { copyButton } from "./copy";
 import { timeText } from "./format";
+import { outLink } from "./links";
 import { personOf } from "./person";
 import { cachedCapabilities, fetchInstall } from "./install-banner";
 import { ensureSkipLink, mountPrimaryNav, mountSystemLink } from "./settingslink";
@@ -35,9 +36,7 @@ function safeSourceNode(source: string): Node {
   }
   try {
     const u = new URL(source);
-    if (u.protocol === "https:" || u.protocol === "http:") {
-      return el("a", { href: u.href, textContent: source, rel: "noopener noreferrer", target: "_blank" });
-    }
+    if (u.protocol === "https:") return outLink(source, u.href);
   } catch {
     // Fall back to plain text.
   }
@@ -73,7 +72,7 @@ function sortAttentionFirst(items: Lesson[]): Lesson[] {
   return [...items].sort((a, b) => attention(a.state) - attention(b.state));
 }
 
-function safePullRequestLink(repo: string, prNumber: number, explicitURL?: string): HTMLAnchorElement | null {
+function safePullRequestLink(repo: string, prNumber: number, explicitURL?: string): Node | null {
   let href = "";
   if (explicitURL) {
     try {
@@ -88,13 +87,7 @@ function safePullRequestLink(repo: string, prNumber: number, explicitURL?: strin
     href = `https://github.com/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/pull/${prNumber}`;
   }
   if (!href) return null;
-  return el("a", {
-    className: "lesson-pr-link",
-    href,
-    textContent: `PR #${prNumber}`,
-    rel: "noopener noreferrer",
-    target: "_blank",
-  });
+  return outLink(`PR #${prNumber}`, href, "lesson-pr-link");
 }
 
 export async function mountLessonsPage(
diff --git a/web/src/links.ts b/web/src/links.ts
new file mode 100644
index 00000000..421579ff
--- /dev/null
+++ b/web/src/links.ts
@@ -0,0 +1,18 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The one link out of the app: a new tab, marked "↗" for the eye and "(opens in a new tab)" for assistive
+// technology. A URL that is not https stays text, with the URL beside its label: many are agent-written.
+
+export const isHttps = (url?: string): boolean => { try { return !!url && new URL(url).protocol === "https:"; } catch { return false; } };
+
+export function outLink(label: string, url: string, cls = ""): Node {
+  if (!isHttps(url)) return document.createTextNode(url ? `${label} (${url})` : label);
+  const a = document.createElement("a");
+  a.href = url;
+  a.target = "_blank";
+  a.rel = "noopener noreferrer";
+  if (cls) a.className = cls;
+  a.textContent = `${label} ↗`;
+  a.setAttribute("aria-label", `${label} (opens in a new tab)`);
+  return a;
+}
diff --git a/web/src/needs.ts b/web/src/needs.ts
index 026e91c2..71eb394e 100644
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -10,6 +10,7 @@
 // of it enters the DOM as text.
 
 import { usd } from "./format";
+import { isHttps, outLink } from "./links";
 import { nav, startGitHubApprove, type NeedItem, type NeedsPage } from "./api";
 import { decideStatus, deadlineText, expiredAt, expiredText, ruleFor } from "./approval-help";
 import { focusRow } from "./chat";
@@ -133,19 +134,12 @@ export function recoveryTitle(n: NeedItem): string {
   return n.deeper?.workflow ? "Retry the task, or run it again deeper" : "Retry the task";
 }
 
-const isHttps = (url?: string) => { try { return !!url && new URL(url).protocol === "https:"; } catch { return false; } };
 const isGitHubUrl = (url?: string) => { try { const u = url ? new URL(url) : null; return !!u && u.protocol === "https:" && u.hostname === "github.com"; } catch { return false; } };
 const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
 const primary = (b: HTMLButtonElement) => { b.classList.add("primary"); return b; };
 
-// outLink is the action done elsewhere (GitHub): a button-shaped link, marked as opening a new tab.
-// Not https: the label and the URL as text, as every link on this page.
-function outLink(label: string, url: string): Node {
-  if (!isHttps(url)) return document.createTextNode(`${cap(label)} (${url})`);
-  const a = el("a", { className: "need-go", href: url, rel: "noopener noreferrer", target: "_blank", textContent: `${cap(label)} ↗` });
-  a.setAttribute("aria-label", `${cap(label)} (opens in a new tab)`);
-  return a;
-}
+// goLink is the action done elsewhere (GitHub): a button-shaped link out.
+const goLink = (label: string, url: string): Node => outLink(cap(label), url, "need-go");
 
 // needCard is one item the route lists, as a card that always ends in its one action: the control
 // on this page when the room has one (an enabled room act, hand the driver back, close the room,
@@ -291,7 +285,7 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
       }
       if (ctx.hands.openSession) bar.append(button("Close the room…", "need-close", () => ctx.hands.openSession!("close")));
     } else if (ctx.roomActs && !ctx.roomActs.has("retry") && isGitHubUrl(n.url)) {
-      bar.append(outLink(label, n.url!), where(githubLine(n)));
+      bar.append(goLink(label, n.url!), where(githubLine(n)));
     } else if (ctx.hands.openSession) {
       bar.append(button("Close the room…", "need-close", () => ctx.hands.openSession!("close")));
     } else {
@@ -319,11 +313,11 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
     }
     bar.append(btn);
     const url = a?.url || n.url;
-    if (url) bar.append(outLink("Open PR", url));
+    if (url) bar.append(goLink("Open PR", url));
     if (ga.blocked) bar.append(where("Wait for the current run to finish before approving."));
   } else {
     const url = a?.url || n.url;
-    bar.append(url ? outLink(label, url) : where(cap(label)));
+    bar.append(url ? goLink(label, url) : where(cap(label)));
     if (url && isHttps(url)) bar.append(where(githubLine(n)));
   }
   li.append(bar, status);
diff --git a/web/src/newtask.ts b/web/src/newtask.ts
index 28481cf8..37a77b48 100644
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -6,12 +6,12 @@
 // viewer through their GitHub link; an unlinked viewer sees "Link your GitHub account" and no
 // Start button. Every string from the broker enters the DOM as text (T10).
 
+import { outLink } from "./links";
 import { usd } from "./format";
 import { api, SignInRequired } from "./api";
 import { button, el, labelled, named } from "./controls";
 import { fetchLessons } from "./lessons-api";
 import { uniqueRepositories } from "./repository";
-import { safeLink } from "./summary";
 
 interface HandoffQuestion {
   text: string;
@@ -593,11 +593,11 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
         done.append("Filed and started ");
         started.issues.forEach((it, idx) => {
           if (idx > 0) done.append(", ");
-          done.append(safeLink(`#${it.issue}`, it.url));
+          done.append(outLink(`#${it.issue}`, it.url));
         });
         done.append(` on ${started.repository}.`);
       } else {
-        done.append("Filed and started ", safeLink(`#${started.issue}`, started.url), ` on ${started.repository}.`);
+        done.append("Filed and started ", outLink(`#${started.issue}`, started.url), ` on ${started.repository}.`);
       }
       const shown: HTMLElement[] = [done];
       if (started.project) {
@@ -606,15 +606,15 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
         const failed = all.filter((it) => it.link !== "linked");
         const note = el("p", { className: "new-task-filed-project" });
         if (failed.length === 0) {
-          note.append("Filed under the project ", safeLink(name, started.project.url), ".");
+          note.append("Filed under the project ", outLink(name, started.project.url), ".");
         } else {
           // The issues are filed: only their link under the umbrella issue is missing.
           note.append("Not linked under the project: ");
           failed.forEach((it, idx) => {
             if (idx > 0) note.append(", ");
-            note.append(safeLink(`#${it.issue}`, it.url));
+            note.append(outLink(`#${it.issue}`, it.url));
           });
-          note.append(`. Add ${failed.length > 1 ? "them" : "it"} as a sub-issue of `, safeLink(name, started.project.url), " on GitHub.");
+          note.append(`. Add ${failed.length > 1 ? "them" : "it"} as a sub-issue of `, outLink(name, started.project.url), " on GitHub.");
         }
         shown.push(note);
       }
diff --git a/web/src/projects.ts b/web/src/projects.ts
index a4abe16b..2c16025f 100644
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -5,6 +5,7 @@
 // and its sub-issues as the broker filtered them for this viewer: the pages group and report, and
 // start nothing. Titles come from GitHub and are set as text, never as markup.
 
+import { outLink } from "./links";
 import { plural, usd } from "./format";
 import { api, SignInRequired } from "./api";
 import { mountAutoRefresh, type AutoRefreshOptions } from "./autorefresh";
@@ -12,7 +13,7 @@ import { el, renderFetchError } from "./controls";
 import { authorChip, cell, statusCell, type RowStatus } from "./rooms-table";
 import { mountShell } from "./shell";
 import { mountFollowButton } from "./subscription";
-import { ago, safeLink } from "./summary";
+import { ago } from "./summary";
 import type { ThemeController } from "./theme";
 
 export interface ProjectProgress { done: number; total: number }
@@ -187,7 +188,7 @@ function memberRow(m: ProjectMember, repository: string): HTMLTableRowElement {
     tr.className = "room-row";
     name.append(el("a", { className: "task-link", href: inside, textContent: text }));
   } else {
-    name.append(safeLink(text, m.url));
+    name.append(outLink(text, m.url));
   }
   if (m.needsYou) name.append(" ", el("span", { className: "needs-pill", textContent: "Needs you" }));
   const by = authorChip(m.author);
@@ -196,7 +197,7 @@ function memberRow(m: ProjectMember, repository: string): HTMLTableRowElement {
   const links = el("span", { className: "pr-links" });
   for (const pr of m.pullRequests ?? []) {
     const one = el("span", { className: "pr-link" });
-    one.append(safeLink(pr.repository === repository ? `#${pr.number}` : `${pr.repository}#${pr.number}`, pr.url), " ",
+    one.append(outLink(pr.repository === repository ? `#${pr.number}` : `${pr.repository}#${pr.number}`, pr.url), " ",
       el("span", { className: "pr-state", textContent: pr.state }));
     links.append(one);
   }
@@ -234,7 +235,7 @@ function projectBody(v: ProjectView, nowMs: number): Node[] {
   }
   if (v.state === "closed") summary.append(el("span", { className: "chip", textContent: "Closed" }));
   const umbrella = el("span", { className: "project-umbrella" });
-  umbrella.append(safeLink(`${v.repository}#${v.issue}`, v.url));
+  umbrella.append(outLink(`${v.repository}#${v.issue}`, v.url));
   summary.append(umbrella);
   const out: Node[] = [summary];
   const stale = staleWords(v.observedAt, nowMs);
diff --git a/web/src/room-lessons.ts b/web/src/room-lessons.ts
index 16f960b6..aa365c4d 100644
--- a/web/src/room-lessons.ts
+++ b/web/src/room-lessons.ts
@@ -7,6 +7,7 @@
 import { SignInRequired } from "./api";
 import { button, el } from "./controls";
 import { plural, timeText } from "./format";
+import { outLink } from "./links";
 import { personOf } from "./person";
 import { actOnLesson, fetchRoomLessons, type Lesson, type RoomLessonRun, type RoomLessonsResponse } from "./lessons-api";
 
@@ -17,9 +18,7 @@ function safeSourceLink(source: string): Node | null {
   }
   try {
     const u = new URL(source);
-    if (u.protocol === "https:" || u.protocol === "http:") {
-      return el("a", { href: u.href, textContent: source, rel: "noopener noreferrer", target: "_blank" });
-    }
+    if (u.protocol === "https:") return outLink(source, u.href);
   } catch {
     // Plain text fallback.
   }
diff --git a/web/src/routine-detail.ts b/web/src/routine-detail.ts
index 38cac9d1..dd177ac3 100644
--- a/web/src/routine-detail.ts
+++ b/web/src/routine-detail.ts
@@ -342,7 +342,7 @@ export async function mountRoutineDetail(
 
     const editPromptLink = externalLink(
       d.promptEditURL,
-      "Edit prompt on GitHub ↗",
+      "Edit prompt on GitHub",
       "routine-github-prompt-link",
       `Edit prompt for ${d.repository} ${d.routine} on GitHub`,
     );
diff --git a/web/src/routine-editor.ts b/web/src/routine-editor.ts
index 105c2407..22a51664 100644
--- a/web/src/routine-editor.ts
+++ b/web/src/routine-editor.ts
@@ -235,14 +235,14 @@ function githubPromptURL(
     const withValue = draftValue ? `${base}&value=${encodeURIComponent(draftValue)}` : base;
     return {
       url: withValue.length <= 4000 ? withValue : base,
-      label: "Create on GitHub ↗",
+      label: "Create on GitHub",
       isNew: true,
     };
   }
   const fallback = `https://github.com/${encOwner}/${encName}/edit/${encodeURIComponent(branch)}/${promptPath.split("/").map(encodeURIComponent).join("/")}`;
   return {
     url: safeHTTPSURL(promptEditURL) ?? fallback,
-    label: "Edit on GitHub ↗",
+    label: "Edit on GitHub",
     isNew: false,
   };
 }
diff --git a/web/src/routines.ts b/web/src/routines.ts
index 2767c82b..5c16020a 100644
--- a/web/src/routines.ts
+++ b/web/src/routines.ts
@@ -4,6 +4,7 @@ import { api, SignInRequired } from "./api";
 import { renderFetchError } from "./controls";
 import { span } from "./duration";
 import { plural, timeText, usd } from "./format";
+import { outLink } from "./links";
 import { mountRoutineCatalog, type CatalogRoutine, type RoutineBreaker } from "./routine-catalog";
 import { mountRoutineDetail } from "./routine-detail";
 import { mountRoutineEditor } from "./routine-editor";
@@ -178,17 +179,8 @@ export function safeHTTPSURL(raw?: string): string | undefined {
 export function externalLink(rawURL: string | undefined, text: string, cls?: string, ariaLabel?: string): HTMLAnchorElement | undefined {
   const safe = safeHTTPSURL(rawURL);
   if (!safe) return undefined;
-  const a = el("a", undefined, cls);
-  a.href = safe;
-  a.target = "_blank";
-  a.rel = "noopener noreferrer";
-  if (text.endsWith(" ↗")) {
-    a.append(text.slice(0, -2), " ", el("span", "↗", "routine-arrow"));
-    a.lastElementChild!.setAttribute("aria-hidden", "true");
-  } else {
-    a.textContent = text;
-  }
-  if (ariaLabel) a.setAttribute("aria-label", ariaLabel);
+  const a = outLink(text, safe, cls) as HTMLAnchorElement;
+  if (ariaLabel) a.setAttribute("aria-label", `${ariaLabel} (opens in a new tab)`);
   return a;
 }
 
@@ -715,7 +707,7 @@ export function renderRoutineActions(
   cfgLink.setAttribute("aria-label", `Configure ${idLabel}`);
   bar.append(cfgLink);
   if (opts.showGitHubLink) {
-    const edit = externalLink(r.promptEditURL, "Edit prompt on GitHub ↗", "routine-edit-link", `Edit prompt for ${idLabel} on GitHub`);
+    const edit = externalLink(r.promptEditURL, "Edit prompt on GitHub", "routine-edit-link", `Edit prompt for ${idLabel} on GitHub`);
     if (edit) bar.append(edit);
   }
   container.append(bar, confirmHost);
diff --git a/web/src/run-setup.ts b/web/src/run-setup.ts
index d91aca8a..c64551e6 100644
--- a/web/src/run-setup.ts
+++ b/web/src/run-setup.ts
@@ -10,11 +10,12 @@
 // is fixed: the issue, the PR, the operator's dashboards, a routine without a workflow card. Every
 // string here may be agent- or human-written: all of it enters the DOM as text.
 
+import { outLink } from "./links";
 import { personNodes } from "./person";
 import type { Snapshot } from "./conn";
 import { el } from "./controls";
 import { type Dashboard, expandDashboards } from "./dashboards";
-import { routineHref, safeLink, type Summary } from "./summary";
+import { routineHref, type Summary } from "./summary";
 
 export interface SetupIn {
   roomId: string; summary?: Summary; snap?: Snapshot; driver: string; driverLogin?: string;
@@ -94,7 +95,7 @@ function facts(i: SetupIn): HTMLElement[] {
 }
 
 // links are the Links block's items: the issue, the PR, a routine the workflow card does not hold,
-// the dashboards. Agent-written URLs link only when https (safeLink).
+// the dashboards. Agent-written URLs link only when https (outLink).
 function links(i: SetupIn): HTMLElement[] {
   const st = i.summary?.status;
   const out: HTMLElement[] = [];
@@ -103,14 +104,14 @@ function links(i: SetupIn): HTMLElement[] {
     li.append(...body);
     out.push(li);
   };
-  if (st?.issue) item("link-issue", safeLink(`Issue #${st.issue.number}`, st.issue.url));
-  if (st?.pr) item("link-pr", safeLink(`PR #${st.pr.number}`, st.pr.url));
+  if (st?.issue) item("link-issue", outLink(`Issue #${st.issue.number}`, st.issue.url));
+  if (st?.pr) item("link-pr", outLink(`PR #${st.pr.number}`, st.pr.url));
   const routine = i.summary && !st?.profile ? routineHref(i.summary) : undefined;
   if (routine) item("link-routine", "Routine: ", el("a", { href: routine.href, textContent: routine.label }));
   const dash = dashboardLinks(i);
   if (dash.length) {
     const body: (string | Node)[] = ["Dashboards: "];
-    dash.forEach((l, n) => body.push(...(n ? [" · "] : []), safeLink(l.label, l.url)));
+    dash.forEach((l, n) => body.push(...(n ? [" · "] : []), outLink(l.label, l.url)));
     item("link-dashboards", ...body);
   }
   return out;
diff --git a/web/src/skill-recs.ts b/web/src/skill-recs.ts
index efe5e438..a6495671 100644
--- a/web/src/skill-recs.ts
+++ b/web/src/skill-recs.ts
@@ -10,6 +10,7 @@ import { api, SignInRequired } from "./api";
 import { el } from "./controls";
 import { copyButton } from "./copy";
 import { clockTime, dayText, plural } from "./format";
+import { outLink } from "./links";
 import { dismissRecommendation, findMore, FIND_MORE_OUTCOMES, type RecCard, type RecsResponse } from "./skills-api";
 
 export type { RecCard, RecEvidence, RecsResponse } from "./skills-api";
@@ -195,9 +196,7 @@ function cardView(repo: string, c: RecCard, i: number, maint: boolean, get: type
         if (err instanceof DraftOnGitHub) {
           // A pop-up opened after an await may be blocked: the link stays beside the button.
           acts.querySelector(".rec-github")?.remove();
-          const link = el("a", { className: "rec-github", href: err.url, target: "_blank", rel: "noopener noreferrer",
-            textContent: "Open the drafted issue on GitHub" });
-          acts.append(link);
+          acts.append(outLink("Open the drafted issue on GitHub", err.url, "rec-github"));
           window.open(err.url, "_blank", "noopener,noreferrer");
           setNotice("This sign-in cannot start a task: file the drafted issue on GitHub, then label it factory/ready.", "ok");
         } else if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad");
diff --git a/web/src/skills.ts b/web/src/skills.ts
index 44bcec7c..d82fa3cf 100644
--- a/web/src/skills.ts
+++ b/web/src/skills.ts
@@ -9,6 +9,7 @@ import { SignInRequired } from "./api";
 import { el, labelled, renderFetchError } from "./controls";
 import { absoluteTime as fmtTime, plural, timeEl } from "./format";
 import { icon } from "./icons";
+import { outLink } from "./links";
 import { personOf } from "./person";
 import { markdown } from "./render";
 import { breadcrumb } from "./settings";
@@ -164,11 +165,9 @@ function skillDetail(repo: string, d: SkillDetailResponse, get: typeof fetch, se
   if (ctl) summary.append(ctl);
   const links = el("p", { className: "skill-links" });
   if (d.links.file) {
-    const edit = el("a", { href: d.links.file, textContent: "Edit on GitHub", rel: "noopener noreferrer", target: "_blank" });
-    edit.dataset.act = "edit-on-github";
-    links.append(edit);
+    links.append(outLink("Edit on GitHub", d.links.file, "skill-edit"));
   }
-  links.append(el("a", { href: d.links.history, textContent: "History on GitHub", rel: "noopener noreferrer", target: "_blank" }));
+  links.append(outLink("History on GitHub", d.links.history));
   summary.append(links);
 
   // The instructions: what the front matter said as a fact panel, then the body.
diff --git a/web/src/strip.ts b/web/src/strip.ts
index 2a435dd9..0fb9c12f 100644
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -10,6 +10,7 @@
 // summary arrives, so a summary that cannot be fetched leaves a working strip. Every string here may
 // be agent- or human-written: all of it enters the DOM as text.
 
+import { outLink } from "./links";
 import type { Snapshot, Viewer } from "./conn";
 import { el } from "./controls";
 import { copyButton } from "./copy";
@@ -21,7 +22,7 @@ import { personName } from "./person";
 import { mergeMode } from "./policy";
 import type { Latest } from "./room-state";
 import { type RunStatus, statusLine } from "./run-status";
-import { ago, safeLink, spendWords, summaryRepository, type Summary } from "./summary";
+import { ago, spendWords, summaryRepository, type Summary } from "./summary";
 
 
 // A step's link is the broker's own, but it still goes in only when it is https on github.com.
@@ -298,10 +299,10 @@ function crumbs(s: Summary | undefined): Node[] {
   const repo = summaryRepository(s);
   // The repository links GitHub only when the issue or the PR is on github.com: the name alone says nothing of where it lives.
   const onGitHub = [st.issue?.url, st.pr?.url].some((u) => !!u && u.startsWith("https://github.com/"));
-  if (repo) items.push(onGitHub ? safeLink(repo, `https://github.com/${repo}`) : document.createTextNode(repo));
+  if (repo) items.push(onGitHub ? outLink(repo, `https://github.com/${repo}`) : document.createTextNode(repo));
   if (st.issue) {
     const href = httpsUrl(st.issue.url);
-    items.push(href ? safeLink(`#${st.issue.number}`, href) : document.createTextNode(`#${st.issue.number}`));
+    items.push(href ? outLink(`#${st.issue.number}`, href) : document.createTextNode(`#${st.issue.number}`));
   }
   return items.map((n) => {
     const li = el("li");
@@ -397,7 +398,7 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
       // The title links its issue, when that is https: the issue chip it replaces said no more.
       const href = st?.issue?.title && /^https:\/\//.test(st.issue.url) ? st.issue.url : "";
       if (title.textContent !== text || (title.querySelector("a")?.getAttribute("href") ?? "") !== href) {
-        title.replaceChildren(href ? safeLink(text, href) : document.createTextNode(text));
+        title.replaceChildren(href ? outLink(text, href) : document.createTextNode(text));
         title.title = text; // one line, cut with an ellipsis (two on a phone): the whole of it on hover
       }
       const crumbsKey = JSON.stringify([st?.project, st?.repository, st?.issue, st?.pr?.url]);
@@ -463,7 +464,7 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
           words = el("a", { className: "run-status-words", href: "#needs-title", textContent: status.words });
           words.onclick = (e) => { e.preventDefault(); onApprovals(); };
         } else if (prUrl) {
-          words = el("a", { className: "run-status-words", href: prUrl, textContent: status.words, rel: "noopener noreferrer", target: "_blank" });
+          words = outLink(status.words, prUrl, "run-status-words") as HTMLElement;
         } else words = el("span", { className: "run-status-words", textContent: shownWords });
         statusRow.replaceChildren(...(status.kind ? [icon, " "] : []), words); // the space keeps the copied text readable; the flex row ignores it
         shown.status = statusKey;
@@ -524,7 +525,7 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
           // cards hold (an approval, a merge, a question), the pill takes you to.
           if (own) {
             const line = el("div", { className: "waiting", textContent: "Your move: " });
-            line.append(isGitHubUrl(own.url) ? safeLink(own.label, own.url!) : document.createTextNode(own.label));
+            line.append(isGitHubUrl(own.url) ? outLink(own.label, own.url!) : document.createTextNode(own.label));
             lines.push(line);
           }
         }
diff --git a/web/src/summary.ts b/web/src/summary.ts
index 347fb9ac..ec4c95ef 100644
--- a/web/src/summary.ts
+++ b/web/src/summary.ts
@@ -211,14 +211,6 @@ export function changesSummary(e: RoomEvent): boolean {
   return false;
 }
 
-// Agent-written URLs become a link only when https; anything else stays text.
-export function safeLink(text: string, url: string): Node {
-  try {
-    if (new URL(url).protocol === "https:") return el("a", { href: url, textContent: text, rel: "noopener noreferrer", target: "_blank" });
-  } catch { /* not a URL: text */ }
-  return document.createTextNode(`${text} (${url})`);
-}
-
 const GITHUB_REPO_RE = /^https:\/\/github\.com\/([A-Za-z0-9-]+\/[A-Za-z0-9._-]+)\/(?:issues|pull)\/[0-9]+(?:[/?#].*)?$/;
 
 // summaryRepository returns "owner/name" from status.repository or the PR/issue GitHub URL.
diff --git a/web/src/team-panel.ts b/web/src/team-panel.ts
index 9fa09e6f..3926517b 100644
--- a/web/src/team-panel.ts
+++ b/web/src/team-panel.ts
@@ -5,6 +5,7 @@
 // autocomplete, and offers Collaborator+ a manual "Use as agent note" promotion into the Guide
 // agent bar. Every untrusted string enters the DOM via text nodes only (T10).
 
+import { outLink } from "./links";
 import { fetchParticipants } from "./api";
 import type { Frame, RoomEvent, Snapshot } from "./conn";
 import { act, button, el, maxMessageBytes, messageSize, named, type Sender } from "./controls";
@@ -12,7 +13,7 @@ import { clockEl, setDay } from "./format";
 import { personNodes } from "./person";
 import { markdown } from "./render";
 import type { RoomState } from "./room-state";
-import { safeLink, type Summary } from "./summary";
+import { type Summary } from "./summary";
 
 export interface TeamPanelOptions {
   roomId: string;
@@ -425,7 +426,7 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
     if (slack) {
       syncLine.replaceChildren();
       if (slack.url) {
-        syncLine.append("Synced with ", safeLink(slack.channel ? `#${slack.channel}` : "Slack thread", slack.url));
+        syncLine.append("Synced with ", outLink(slack.channel ? `#${slack.channel}` : "Slack thread", slack.url));
       } else {
         syncLine.textContent = slack.channel ? `Synced with #${slack.channel}` : "Synced with Slack thread";
       }
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/class-card.test.ts test/lessons.test.ts test/links.test.ts test/newtask.test.ts test/one-form.test.ts test/projects.test.ts test/room.test.ts test/run-setup.test.ts test/settings.test.ts test/skills.test.ts test/strip.test.ts)
```

Expected:

```text
Tests 412 passed (412)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/class-card.ts web/src/coordination.ts web/src/decisions.ts web/src/evidence.ts web/src/lessons.ts web/src/links.ts web/src/needs.ts web/src/newtask.ts web/src/projects.ts web/src/room-lessons.ts web/src/routine-detail.ts web/src/routine-editor.ts web/src/routines.ts web/src/run-setup.ts web/src/skill-recs.ts web/src/skills.ts web/src/strip.ts web/src/summary.ts web/src/team-panel.ts web/test/class-card.test.ts web/test/lessons.test.ts web/test/links.test.ts web/test/newtask.test.ts web/test/one-form.test.ts web/test/projects.test.ts web/test/room.test.ts web/test/run-setup.test.ts web/test/settings.test.ts web/test/skills.test.ts web/test/strip.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): mark every link out of the app the same way"
```

---

## PR 3: say every state and code in words

### Task 7: One pill for a state, one badge for a mode

**Requirement:** S4. One state had several markups and letter cases.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/approval-memory.ts`
- Create: `web/src/badges.ts`
- Modify: `web/src/class-card.ts`
- Modify: `web/src/evidence.ts`
- Modify: `web/src/lessons.ts`
- Modify: `web/src/policy-page.ts`
- Modify: `web/src/room-capabilities.ts`
- Modify: `web/src/room-lessons.ts`
- Modify: `web/src/routine-detail.ts`
- Modify: `web/src/routines.ts`
- Modify: `web/src/settings.ts`
- Modify: `web/src/skills.ts`
- Create: `web/test/badges.test.ts`
- Test: `web/test/evidence.test.ts`
- Test: `web/test/one-form.test.ts`
- Test: `web/test/room-lessons.test.ts`
- Test: `web/test/routines.test.ts`
- Test: `web/test/settings.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: `badges.ts`: `statePill(text, tone, title?)`, `modeBadge(mode)`, the type `StateTone`, and the addition `toneOf(state)`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/badges.test.ts b/web/test/badges.test.ts
new file mode 100644
index 00000000..ac40d98d
--- /dev/null
+++ b/web/test/badges.test.ts
@@ -0,0 +1,23 @@
+import { describe, expect, it } from "vitest";
+import { modeBadge, statePill, toneOf } from "../src/badges";
+
+describe("statePill", () => {
+  it.each([["passed", "Passed"], ["half_open", "Half open"], ["Would merge (shadow)", "Would merge (shadow)"]])("reads %s as %s", (text, words) =>
+    expect(statePill(text, "ok").textContent).toBe(words));
+  it("carries its tone, and sets a hostile word as text", () => {
+    const p = statePill("<img src=x>", "bad", "why");
+    expect([p.dataset.tone, p.title, p.querySelector("img")]).toEqual(["bad", "why", null]);
+  });
+});
+
+describe("modeBadge", () => {
+  it.each([["live", "Live"], ["shadow", "Shadow"], ["off", "Off"], ["propose", "Propose"], ["draft", "Draft PR"], ["pr", "Pull request"],
+    ["disabled", "Disabled"], ["brand_new", "Brand new"], ["constructor", "Constructor"]])("reads %s as %s", (mode, words) => {
+    const b = modeBadge(mode);
+    expect([b.textContent, b.dataset.mode]).toEqual([words, mode]);
+    expect(b.title).not.toBe("");
+  });
+});
+
+it("gives a state word one tone, and an unknown one none", () =>
+  expect(["active", "Suspended", "failed", "constructor"].map(toneOf)).toEqual(["ok", "warn", "bad", "muted"]));
diff --git a/web/test/evidence.test.ts b/web/test/evidence.test.ts
index 82f81876..ecb17fba 100644
--- a/web/test/evidence.test.ts
+++ b/web/test/evidence.test.ts
@@ -60,10 +60,10 @@ describe("the Evidence fold", () => {
     const rows = [...root.querySelectorAll(".evidence-steps tbody tr")];
     expect(rows).toHaveLength(2);
     expect([...rows[0].querySelectorAll("td")].map((td) => td.textContent)).toEqual([
-      "kustomize-build", "pass", "41 s", "validate / kustomize",
+      "kustomize-build", "Pass", "41 s", "validate / kustomize",
     ]);
     expect([...rows[1].querySelectorAll("td")].map((td) => td.textContent)).toEqual([
-      "docs-links", "skip", "", "validate / docs (not selected)",
+      "docs-links", "Skip", "", "validate / docs (not selected)",
     ]);
 
     const shotLink = root.querySelector<HTMLAnchorElement>(".evidence-shots a")!;
diff --git a/web/test/one-form.test.ts b/web/test/one-form.test.ts
index e76415e7..bb1053b2 100644
--- a/web/test/one-form.test.ts
+++ b/web/test/one-form.test.ts
@@ -12,6 +12,7 @@ const rules: [what: string, pattern: RegExp, home: string[]][] = [
   ["a principal cut by hand", /shortPrincipal|idTail|replace\("human:"/, ["person.ts"]],
   ["a clipboard write", /clipboard\??\.writeText/, ["copy.ts"]],
   ["a link out of the app", /target(: | = )"_blank"/, ["links.ts", "render.ts"]],
+  ["a hand-made state or mode pill", /"(state-pill|mode-badge)"/, ["badges.ts", "class-card.ts", "settings.ts"]],
   ["a count that agrees by hand", /=== 1 \? ""|(const|function) plural\b/, ["format.ts"]],
 ];
 
diff --git a/web/test/room-lessons.test.ts b/web/test/room-lessons.test.ts
index e8f048cf..f7a084a9 100644
--- a/web/test/room-lessons.test.ts
+++ b/web/test/room-lessons.test.ts
@@ -208,7 +208,7 @@ describe("mountRoomLessons", () => {
 
     host.querySelector<HTMLButtonElement>('button[data-act="not-relevant"]')!.click();
 
-    await vi.waitFor(() => expect(host.querySelector(".lesson-state")?.textContent).toBe("suspended"));
+    await vi.waitFor(() => expect(host.querySelector(".state-pill")?.textContent).toBe("Suspended"));
     expect(host.textContent).toContain("Suspended: 3 people marked it not relevant");
     expect(host.querySelector('button[data-act="not-relevant"]')).toBeNull();
   });
diff --git a/web/test/routines.test.ts b/web/test/routines.test.ts
index 8c1f97a5..10e3590e 100644
--- a/web/test/routines.test.ts
+++ b/web/test/routines.test.ts
@@ -247,7 +247,7 @@ describe("routines overview", () => {
     expect(deadCard.textContent).toContain("$1.50");
     expect(deadCard.textContent).toContain("0/1");
     expect(deadCard.querySelector("time")?.getAttribute("datetime")).toBe("2026-11-27T07:00:00Z");
-    expect(deadCard.querySelector(".routine-breaker")?.textContent).toContain("ok");
+    expect([...deadCard.querySelectorAll(".routine-badges > span")].map((b) => b.textContent)).not.toContain("Breaker: ok"); // closed: nothing to say
 
     // Non-maintainer / disabled controls.
     expect(docCard.querySelector<HTMLButtonElement>('button[data-act="run-now"]')?.disabled).toBe(true);
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
index 09160e33..d337197a 100644
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -541,9 +541,9 @@ describe("the decision timeline", () => {
     expect(h2.querySelector("time")?.getAttribute("datetime")).toBe("2026-10-01T00:00:00Z");
     expect(h2.querySelector("code")?.textContent).toBe("head a24bcde");
     expect(app.querySelectorAll("tr.timeline-row-fail")).toHaveLength(1);
-    expect(app.querySelector('tr.timeline-row-fail .state-pill[data-tone="bad"]')?.textContent).toBe("refused");
-    expect(app.querySelector('section.timeline .state-pill[data-tone="ok"]')?.textContent).toBe("passed");
-    expect(app.querySelector('section.timeline .state-pill[data-tone="muted"]')?.textContent).toBe("recorded");
+    expect(app.querySelector('tr.timeline-row-fail .state-pill[data-tone="bad"]')?.textContent).toBe("Refused");
+    expect(app.querySelector('section.timeline .state-pill[data-tone="ok"]')?.textContent).toBe("Passed");
+    expect(app.querySelector('section.timeline .state-pill[data-tone="muted"]')?.textContent).toBe("Recorded");
     expect(app.textContent).toContain("sha256 0123456789ab");
     expect(app.querySelector('a[href="https://github.com/Smana/cloud-native-ref/pull/24#issuecomment-1"]')).not.toBeNull();
     const rule = app.querySelector<HTMLAnchorElement>("a.decision-rule-link")!;
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/badges.test.ts test/evidence.test.ts test/one-form.test.ts test/room-lessons.test.ts test/routines.test.ts test/settings.test.ts)
```

Expected:

```text
FAIL  test/badges.test.ts  (its new import does not exist yet)
FAIL  test/evidence.test.ts > the Evidence fold > renders checks counts, steps table, screenshots links, comment link, and disclaimer
FAIL  test/one-form.test.ts > one form for one thing > a hand-made state or mode pill
FAIL  test/room-lessons.test.ts > mountRoomLessons > shows suspended state and message after the third vote refreshes the list
FAIL  test/settings.test.ts > the decision timeline > renders each decision's rows, revisions and links
Tests 4 failed | 97 passed (101)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index a3ee693d..271431d0 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -314,8 +314,8 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
   instead of fading.
 
 ### Chips
-- **Style:** a pill with a hairline border and muted small text (`.chip`). A mode badge (live,
-  shadow, off) takes its state's border and text colour.
+- **Style:** a pill with a hairline border and muted small text (`.chip`). A state is `statePill` and a
+  mode is `modeBadge` (`web/src/badges.ts`): sentence case, the border and text in the tone of the state.
 - **Needs you pill:** solid amber with ink-on-accent text, the count in bold.
 
 ### Cards / Containers
diff --git a/web/src/app.css b/web/src/app.css
index 0306a9a6..76da9bc4 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1037,10 +1037,6 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .evidence-steps { width: 100%; border-collapse: collapse; margin: 6px 0 0; font-variant-numeric: tabular-nums; }
 .evidence-steps th, .evidence-steps td { text-align: left; padding: 3px 8px 3px 0; border-bottom: 1px solid var(--border); }
 .evidence-steps th { color: var(--muted-foreground); font-weight: 500; }
-.evidence-result { font-weight: 500; }
-.evidence-result-pass { color: var(--success-text); }
-.evidence-result-fail, .evidence-result-timeout { color: var(--destructive-text); }
-.evidence-result-skip { color: var(--muted-foreground); }
 .evidence-stale { color: var(--warning-foreground); }
 .raw-events { margin-top: 8px; }
 .raw-events > summary { cursor: pointer; padding: 4px 0; }
@@ -2024,21 +2020,9 @@ a.mode-badge:hover { text-decoration: underline; }
 .routine-title:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; border-radius: var(--radius-control); }
 .routine-repo { color: var(--muted-foreground); font-size: var(--text-small); }
 .routine-badges { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
-.routine-state, .routine-breaker, .routine-outcome, .prompt-changed-note {
+.prompt-changed-note {
   padding: 2px 10px; border-radius: var(--radius-pill); font-size: var(--text-small); border: 1px solid var(--border); color: var(--muted-foreground);
 }
-.routine-state[data-state="active"], .routine-outcome[data-outcome="accepted"], .routine-outcome[data-outcome="merged_human"] {
-  border-color: var(--success); color: var(--success-text);
-}
-.routine-breaker[data-breaker="ok"] {
-  border-color: var(--border); color: var(--muted-foreground);
-}
-.routine-state[data-state="paused"], .routine-state[data-state="half_open"], .routine-breaker[data-breaker="half_open"], .routine-outcome[data-outcome="closed"] {
-  border-color: var(--warning-border); color: var(--warning-foreground); background: color-mix(in srgb, var(--warning) 12%, var(--card));
-}
-.routine-breaker[data-breaker="paused"], .routine-breaker[data-breaker="tripped"], .routine-outcome[data-outcome="failed"], .routine-outcome[data-outcome="stopped"], .routine-outcome[data-outcome="rejected"], .routine-outcome[data-outcome="reverted"], .routine-outcome[data-outcome="Escalated"], .routine-outcome[data-outcome="escalated"] {
-  border-color: var(--destructive); color: var(--destructive-text);
-}
 .routine-paused-reason { font-size: var(--text-small); color: var(--warning-foreground); }
 .routine-desc { margin: 0; color: var(--card-foreground); max-width: 72ch; }
 .routine-spark-legend {
@@ -2290,11 +2274,10 @@ a.mode-badge:hover { text-decoration: underline; }
 .lesson-card[data-attention="suspended"], .lesson-card[data-attention="proposed"] { border-color: var(--warning-border); }
 .lesson-card-head, .lesson-example-head, .room-lesson-head { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; }
 .lesson-id { font-family: var(--font-mono); font-size: var(--text-small); font-weight: 700; }
-.lesson-state, .lesson-attention, .lesson-ready {
+.lesson-attention, .lesson-ready {
   padding: 2px 10px; border-radius: var(--radius-pill); font-size: var(--text-small);
   border: 1px solid var(--border); color: var(--muted-foreground);
 }
-.lesson-state { font-variant-numeric: tabular-nums; }
 .lesson-attention { border-color: var(--warning-border); color: var(--warning-foreground); }
 .lesson-ready { border-color: var(--primary); color: var(--link); }
 .lessons-cap-notice {
diff --git a/web/src/approval-memory.ts b/web/src/approval-memory.ts
index 11983ffa..462f371c 100644
--- a/web/src/approval-memory.ts
+++ b/web/src/approval-memory.ts
@@ -6,6 +6,7 @@
 // broker decides who may do what (MP17): a refused action comes back as its bounded code, shown
 // as is. Every string is a maintainer's or the broker's, so all of it enters the DOM as text.
 
+import { type StateTone, statePill } from "./badges";
 import { api } from "./api";
 import { button, el } from "./controls";
 import { timeText } from "./format";
@@ -231,8 +232,7 @@ function row(g: Grant, act: (g: Grant, action: string) => Promise<void>, get: ty
   li.dataset.status = g.status;
   const head = el("div", { className: "grant-head" });
   const title = el("strong", { className: "grant-title", textContent: `${g.repository} \u00b7 ${g.class}` });
-  const pill = el("span", { className: "state-pill", textContent: statusLabel(g.status) });
-  pill.dataset.tone = statusTone(g.status);
+  const pill = statePill(statusLabel(g.status), statusTone(g.status));
   const idCode = el("code", { className: "grant-id", textContent: g.id.slice(0, 8), title: `${g.id} version ${g.version}` });
   head.append(title, " ", pill, " ", idCode);
 
diff --git a/web/src/badges.ts b/web/src/badges.ts
new file mode 100644
index 00000000..77759257
--- /dev/null
+++ b/web/src/badges.ts
@@ -0,0 +1,50 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// A state is a word in a coloured pill, never a colour alone, in sentence case whatever the wire's case.
+
+import { modeMeaning } from "./policy-describe";
+
+export type StateTone = "ok" | "warn" | "bad" | "muted" | "info";
+
+const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1).replaceAll("_", " ");
+
+export function statePill(text: string, tone: StateTone, title?: string): HTMLSpanElement {
+  const s = document.createElement("span");
+  s.className = "state-pill";
+  s.textContent = sentence(text);
+  s.dataset.tone = tone;
+  if (title) s.title = title;
+  return s;
+}
+
+// A routine's modes; a policy's are modeMeaning's.
+const routineModes: Record<string, { label: string; meaning: string }> = {
+  propose: { label: "Propose", meaning: "files an issue for a maintainer to start" },
+  draft: { label: "Draft PR", meaning: "opens a draft pull request" },
+  pr: { label: "Pull request", meaning: "opens a pull request for review" },
+  disabled: { label: "Disabled", meaning: "does not run" },
+};
+
+// modeBadge is a policy's or a routine's mode: the word, with what it means as its title.
+export function modeBadge(mode: string): HTMLElement {
+  const m = Object.hasOwn(routineModes, mode) ? routineModes[mode] : modeMeaning(mode);
+  const b = document.createElement("span");
+  b.className = "mode-badge";
+  b.textContent = sentence(m.label);
+  b.dataset.mode = mode;
+  b.title = m.meaning;
+  return b;
+}
+
+const TONES: Record<string, StateTone> = {
+  active: "ok", offered: "ok", accepted: "ok", merged_human: "ok", pass: "ok", passed: "ok", ok: "ok", approved: "ok",
+  proposed: "warn", suspended: "warn", paused: "warn", half_open: "warn", closed: "warn", pending: "warn", expired: "warn",
+  tripped: "bad", failed: "bad", fail: "bad", timeout: "bad", stopped: "bad", rejected: "bad", reverted: "bad",
+  refused: "bad", blocked: "bad", error: "bad", denied: "bad", revoked: "bad", escalated: "bad",
+};
+
+// toneOf is the tone of a state word the wire sends; one it does not know is muted.
+export const toneOf = (state: string): StateTone => {
+  const s = state.toLowerCase();
+  return Object.hasOwn(TONES, s) ? TONES[s] : "muted";
+};
diff --git a/web/src/class-card.ts b/web/src/class-card.ts
index 021b0d73..97bf5ba8 100644
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -7,6 +7,7 @@
 // imports this module.
 
 import { bindingAnchor } from "./binding-editor";
+import { modeBadge } from "./badges";
 import { copyButton } from "./copy";
 import { plural, usd } from "./format";
 import { outLink } from "./links";
@@ -223,7 +224,7 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
   const r = ctx.page.report;
   // A class bound in the page's Bindings editor: its pill is the way to change its mode there.
   const editable = policyState(r) === "central" && !!r.bindings?.some((x) => x.name === c.class);
-  const badge = editable ? el("a", m.label, "mode-badge") : el("span", m.label, "mode-badge");
+  const badge = editable ? el("a", m.label, "mode-badge") : modeBadge(c.mode);
   if (badge instanceof HTMLAnchorElement) {
     badge.href = `#${bindingAnchor(c.class)}`;
     badge.setAttribute("aria-label", `${m.label}: change ${c.class}'s mode in the Bindings editor`);
diff --git a/web/src/evidence.ts b/web/src/evidence.ts
index 9783959d..48e8e680 100644
--- a/web/src/evidence.ts
+++ b/web/src/evidence.ts
@@ -4,6 +4,7 @@
 // pull request's head, rendered from summary/v1's status.evidence above Merge policy. Every string
 // goes in as text; external links use safeLink (https only).
 
+import { statePill, toneOf } from "./badges";
 import { outLink } from "./links";
 import { plural } from "./format";
 import { el } from "./controls";
@@ -99,7 +100,7 @@ export function renderEvidence(root: HTMLElement, s: Summary, onSelectShots?: (r
           const tr = el("tr");
           tr.append(el("td", { textContent: step.name }));
           const resTd = el("td");
-          const badge = el("span", { className: `evidence-result evidence-result-${step.result}`, textContent: step.result });
+          const badge = statePill(step.result, toneOf(step.result));
           resTd.append(badge);
           tr.append(resTd);
           tr.append(el("td", { textContent: step.result === "skip" ? "" : seconds(step.seconds) }));
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index 52c08897..60b37ee0 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -17,6 +17,7 @@ import {
   type Lesson,
   type LessonsResponse,
 } from "./lessons-api";
+import { statePill, toneOf } from "./badges";
 import { copyButton } from "./copy";
 import { timeText } from "./format";
 import { outLink } from "./links";
@@ -417,7 +418,7 @@ export async function mountLessonsPage(
     const head = el("div", { className: "lesson-card-head" });
     head.append(
       el("span", { className: "lesson-id", textContent: lesson.id }),
-      el("span", { className: "lesson-state", textContent: lesson.state }),
+      statePill(lesson.state, toneOf(lesson.state)),
     );
     if (lesson.state === "suspended") {
       const count = lesson.notRelevantCount > 0 ? lesson.notRelevantCount : 3;
diff --git a/web/src/policy-page.ts b/web/src/policy-page.ts
index 78935aea..a24696be 100644
--- a/web/src/policy-page.ts
+++ b/web/src/policy-page.ts
@@ -12,7 +12,8 @@ import { FIELD_HELP, READ_ONLY, readOnlyWords } from "./policy-help";
 import { checkedByLine, meaningNode, sentenceNode, type Sentence } from "./sentence";
 import { policyExplainer } from "./policy-explainer";
 import { policyGuide } from "./policy-guide";
-import { breadcrumb, settingsFrame, statePill } from "./settings";
+import { modeBadge, statePill } from "./badges";
+import { breadcrumb, settingsFrame } from "./settings";
 import type { ThemeController } from "./theme";
 
 export interface ConsumerStatus { repository: string; mode?: string; servedGeneration?: number; accepted: boolean; reason?: string }
@@ -209,15 +210,6 @@ function repoLinkNode(repo: string, knownRepositories: string[]): string | Node
   return a;
 }
 
-function modeBadge(mode: string): string | Node {
-  if (!mode) return "";
-  const m = modeMeaning(mode);
-  const b = el("span", m.label, "mode-badge");
-  b.dataset.mode = mode;
-  b.title = m.meaning;
-  return b;
-}
-
 // repositoriesTable merges a policy's bindings and consumer statuses into one table, omitting empty
 // optional columns so every repository appears once with its status and effective scope.
 function repositoriesTable(bindings: BindingMeaning[], consumers: ConsumerStatus[], knownRepositories: string[]): HTMLTableElement | undefined {
@@ -273,7 +265,7 @@ function repositoriesTable(bindings: BindingMeaning[], consumers: ConsumerStatus
   if (hasProtected) head.push("Added protected paths");
 
   const rows = merged.map((r) => {
-    const cells: (string | Node)[] = [repoLinkNode(r.repository, knownRepositories), modeBadge(r.mode)];
+    const cells: (string | Node)[] = [repoLinkNode(r.repository, knownRepositories), r.mode ? modeBadge(r.mode) : ""];
     if (hasStatus) cells.push(r.accepted === undefined ? "" : statePill(r.accepted ? "Accepted" : "Refused", r.accepted ? "ok" : "bad"));
     if (hasWhy) cells.push(r.reason);
     if (hasWhen) cells.push(r.when ? sentenceNode(r.when, "binding-when", "span") : "");
diff --git a/web/src/room-capabilities.ts b/web/src/room-capabilities.ts
index 117c75f9..73a8c661 100644
--- a/web/src/room-capabilities.ts
+++ b/web/src/room-capabilities.ts
@@ -5,6 +5,7 @@
 // nothing is available for this viewer, and aborts/drops stale previews on handoff or identity
 // change so no prior viewer's signed preview can linger.
 
+import { statePill, toneOf } from "./badges";
 import { capability, type CapabilityAction, type CapabilityActionItem, type CapabilityGrantView, type CapabilityView } from "./api";
 import { button, el } from "./controls";
 import { timeText } from "./format";
@@ -124,7 +125,7 @@ export function mountCapabilities(
     head.append(
       el("strong", { className: "cap-target", textContent: g.target }),
       el("span", { className: "chip cap-env", textContent: g.environment }),
-      el("span", { className: "chip cap-state", textContent: g.state }),
+      statePill(g.state, toneOf(g.state)),
     );
 
     const desc = el("p", {
diff --git a/web/src/room-lessons.ts b/web/src/room-lessons.ts
index aa365c4d..6f92ec6e 100644
--- a/web/src/room-lessons.ts
+++ b/web/src/room-lessons.ts
@@ -5,6 +5,7 @@
 // an active lesson in one click. Every untrusted string enters the DOM as text.
 
 import { SignInRequired } from "./api";
+import { statePill, toneOf } from "./badges";
 import { button, el } from "./controls";
 import { plural, timeText } from "./format";
 import { outLink } from "./links";
@@ -98,7 +99,7 @@ export function mountRoomLessons(
       const head = el("div", { className: "room-lesson-head" });
       head.append(
         el("span", { className: "lesson-id", textContent: lesson.id }),
-        el("span", { className: "lesson-state", textContent: lesson.state }),
+        statePill(lesson.state, toneOf(lesson.state)),
       );
       if (lesson.state === "suspended") {
         const count = lesson.notRelevantCount > 0 ? lesson.notRelevantCount : 3;
diff --git a/web/src/routine-detail.ts b/web/src/routine-detail.ts
index dd177ac3..059ebcdc 100644
--- a/web/src/routine-detail.ts
+++ b/web/src/routine-detail.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { statePill, toneOf } from "./badges";
 import { SignInRequired } from "./api";
 import { CRON_PRESETS, nextRuns, presetForCron } from "./cron-preview";
 import { clockTime } from "./format";
@@ -189,8 +190,7 @@ function renderRunRow(run: RoutineTaskRun, prevRun: RoutineTaskRun | undefined):
   const row = el("article", undefined, "routine-run-row");
   const head = el("div", undefined, "routine-run-head");
   const outcomeCode = run.outcome || run.phase;
-  const badge = el("span", outcomeLabels[outcomeCode] ?? outcomeCode, "routine-outcome");
-  badge.dataset.outcome = outcomeCode;
+  const badge = statePill(outcomeLabels[outcomeCode] ?? outcomeCode, toneOf(outcomeCode));
   head.append(el("span", run.name, "routine-run-name"), badge);
   if (run.reason) {
     head.append(el("span", run.reason, "routine-run-reason"));
diff --git a/web/src/routines.ts b/web/src/routines.ts
index 5c16020a..b92bf213 100644
--- a/web/src/routines.ts
+++ b/web/src/routines.ts
@@ -4,6 +4,7 @@ import { api, SignInRequired } from "./api";
 import { renderFetchError } from "./controls";
 import { span } from "./duration";
 import { plural, timeText, usd } from "./format";
+import { modeBadge, statePill, toneOf } from "./badges";
 import { outLink } from "./links";
 import { mountRoutineCatalog, type CatalogRoutine, type RoutineBreaker } from "./routine-catalog";
 import { mountRoutineDetail } from "./routine-detail";
@@ -467,16 +468,12 @@ export function renderRoutineMetrics(r: RoutineOverview): HTMLElement {
 
 export function renderRoutineBadges(r: RoutineOverview): HTMLElement {
   const wrap = el("div", undefined, "routine-badges");
-  const mode = el("span", r.mode, "mode-badge");
-  mode.dataset.mode = r.mode;
   const st = routineState(r);
-  const state = el("span", formatStateLabel(st), "routine-state");
-  state.dataset.state = st;
-  const breakerVal = r.breakerState || "ok";
-  const breakerLabel = breakerVal === "paused" ? "breaker: paused" : `breaker: ${formatStateLabel(breakerVal)}`;
-  const breaker = el("span", breakerLabel, "routine-breaker");
-  breaker.dataset.breaker = breakerVal;
-  wrap.append(mode, state, breaker);
+  const breaker = r.breakerState || "ok";
+  // A breaker is one of the routine's states; one that is closed is not worth a pill.
+  wrap.append(modeBadge(r.mode));
+  if (st !== "disabled") wrap.append(statePill(formatStateLabel(st), toneOf(st)));
+  if (breaker !== "ok") wrap.append(statePill(`Breaker: ${formatStateLabel(breaker)}`, breaker === "half_open" ? "warn" : "bad"));
   if (r.paused && r.pausedReason) {
     const trimmed = r.pausedReason.trim();
     if (st === "paused") {
diff --git a/web/src/settings.ts b/web/src/settings.ts
index ad8c9648..59dd9541 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -17,6 +17,7 @@ import { grouped, plural } from "./format";
 import { filterField } from "./filter";
 import { decisionCounts, recentDecisions, type Recent } from "./decisions";
 import { REASONS } from "./reasons";
+import { modeBadge, type StateTone, statePill, toneOf } from "./badges";
 import { mountBrand } from "./brand";
 import { fetchInstall, type InstallBrokerEnv, type InstallFactoryEnv, type InstallInfo } from "./install-banner";
 import { ensureSkipLink, mountPrimaryNav, mountSystemLink, type NavSection } from "./settingslink";
@@ -172,16 +173,6 @@ function link(href: string, text: string): HTMLAnchorElement {
   return a;
 }
 
-export type StateTone = "ok" | "warn" | "bad" | "muted" | "info";
-
-// statePill renders a Word-and-Colour state badge (.state-pill[data-tone=...]).
-export function statePill(text: string, tone: StateTone, title?: string): HTMLSpanElement {
-  const s = el("span", text, "state-pill");
-  s.dataset.tone = tone;
-  if (title) s.title = title;
-  return s;
-}
-
 // breadcrumb renders a shared <nav class="breadcrumb" aria-label="Breadcrumb"> trail.
 export function breadcrumb(items: [label: string, href?: string][]): HTMLElement {
   const nav = el("nav", undefined, "breadcrumb");
@@ -643,14 +634,6 @@ function loadingCell(): HTMLElement {
   return s;
 }
 
-function modeBadge(mode: string): HTMLElement {
-  const m = modeMeaning(mode);
-  const b = el("span", m.label, "mode-badge");
-  b.dataset.mode = mode;
-  b.title = m.meaning;
-  return b;
-}
-
 function refusedBinding(r: Report, cls: string): { detail: string } | undefined {
   const b = r.bindings?.find((x) => x.name === cls);
   const st = r.repositoryStatus?.status.classes?.find((x) => x.name === cls);
@@ -1028,9 +1011,7 @@ function modeLegend(): HTMLElement {
   const ul = el("ul", undefined, "mode-legend");
   for (const m of ["live", "shadow", "off"]) {
     const li = el("li");
-    const b = el("span", modeMeaning(m).label, "mode-badge");
-    b.dataset.mode = m;
-    li.append(b, ` ${modeMeaning(m).meaning}`);
+    li.append(modeBadge(m), ` ${modeMeaning(m).meaning}`);
     ul.append(li);
   }
   return ul;
@@ -1065,13 +1046,6 @@ function verdictSummary(d: Decision): { label: string; tone: StateTone; reason:
   return { label, tone, reason };
 }
 
-function stepTone(status: string): "ok" | "bad" | "muted" {
-  const s = status.toLowerCase();
-  if (s === "pass" || s === "passed" || s === "ok") return "ok";
-  if (s === "fail" || s === "failed" || s === "refused" || s === "blocked" || s === "error" || s === "denied") return "bad";
-  return "muted";
-}
-
 async function timelinePage(app: HTMLElement, repository: string, pr: number, get: typeof fetch, theme?: ThemeController) {
   const main = settingsFrame(app, `${repository} #${pr}: decisions`, "/policies", theme, get);
   const crumb = breadcrumb([
@@ -1112,15 +1086,15 @@ async function timelinePage(app: HTMLElement, repository: string, pr: number, ge
       }
       const stepsTable = table(
         ["Row", "Status", "Detail"],
-        d.steps.map((s) => [s.row, statePill(s.status, stepTone(s.status)), s.detail ?? ""]),
+        d.steps.map((s) => [s.row, statePill(s.status, toneOf(s.status)), s.detail ?? ""]),
         "",
-        (idx) => stepTone(d.steps[idx].status) === "bad" ? "timeline-row-fail" : undefined,
+        (idx) => toneOf(d.steps[idx].status) === "bad" ? "timeline-row-fail" : undefined,
       );
       const revTable = table(
         ["Input", "Status", "Revision"],
-        d.revisions.map((s) => [s.row, statePill(s.status, stepTone(s.status)), s.detail ?? ""]),
+        d.revisions.map((s) => [s.row, statePill(s.status, toneOf(s.status)), s.detail ?? ""]),
         "",
-        (idx) => stepTone(d.revisions[idx].status) === "bad" ? "timeline-row-fail" : undefined,
+        (idx) => toneOf(d.revisions[idx].status) === "bad" ? "timeline-row-fail" : undefined,
       );
       sec.append(links, stepsTable, el("h3", "Bound to"), revTable);
       main.append(sec);
diff --git a/web/src/skills.ts b/web/src/skills.ts
index d82fa3cf..97c21758 100644
--- a/web/src/skills.ts
+++ b/web/src/skills.ts
@@ -9,6 +9,7 @@ import { SignInRequired } from "./api";
 import { el, labelled, renderFetchError } from "./controls";
 import { absoluteTime as fmtTime, plural, timeEl } from "./format";
 import { icon } from "./icons";
+import { statePill } from "./badges";
 import { outLink } from "./links";
 import { personOf } from "./person";
 import { markdown } from "./render";
@@ -48,16 +49,12 @@ const PILLS: Record<SkillView["state"], [string, "ok" | "bad" | "warn"]> = {
   refused: ["Not offered", "warn"],
 };
 
-function statePill(s: SkillView): HTMLElement {
-  const [word, tone] = PILLS[s.state] ?? [s.state, "muted"];
-  const pill = el("span", { className: "state-pill skill-pill", textContent: word });
-  pill.dataset.tone = tone;
-  return pill;
-}
-
 function skillHead(heading: HTMLElement, s: SkillView): HTMLElement {
   const head = el("div", { className: "skill-head" });
-  head.append(heading, statePill(s));
+  const [word, tone] = PILLS[s.state] ?? [s.state, "muted"];
+  const pill = statePill(word, tone);
+  pill.classList.add("skill-pill");
+  head.append(heading, pill);
   return head;
 }
 
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/badges.test.ts test/evidence.test.ts test/one-form.test.ts test/room-lessons.test.ts test/routines.test.ts test/settings.test.ts)
```

Expected:

```text
Tests 115 passed (115)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/approval-memory.ts web/src/badges.ts web/src/class-card.ts web/src/evidence.ts web/src/lessons.ts web/src/policy-page.ts web/src/room-capabilities.ts web/src/room-lessons.ts web/src/routine-detail.ts web/src/routines.ts web/src/settings.ts web/src/skills.ts web/test/badges.test.ts web/test/evidence.test.ts web/test/one-form.test.ts web/test/room-lessons.test.ts web/test/routines.test.ts web/test/settings.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): show a state and a mode with one pill each"
```

### Task 8: Every code has words

**Requirement:** S5. The page printed raw codes when it had no words. A Go test now reads every reason the broker can send. A web test does the same for the refusals. A provider's error gets a sentence, with its raw text folded.

**`web/src/reasons.ts` is a generated file.** `hack/gen-reasons.go` writes it and `hack/docs.sh` runs that generator. So the generator emits `reasonText` too, and the import path is the contract's: `import { reasonText } from "./reasons"`. Never edit the file by hand. The refusals are hand-written, in `refusals.ts`.

Plan 1 also changes `internal/summary/needs.go` (its Task 7). This task changes `whyOf` only.

**Files:**

- Modify: `hack/gen-reasons.go`
- Modify: `internal/summary/needs.go`
- Test: `internal/summary/needs_test.go`
- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/approval-memory.ts`
- Modify: `web/src/backtest.ts`
- Modify: `web/src/chat.ts`
- Modify: `web/src/class-card.ts`
- Modify: `web/src/controls.ts`
- Modify: `web/src/coordination.ts`
- Modify: `web/src/decisions.ts`
- Modify: `web/src/profile.ts`
- Modify: `web/src/promote-blockers.ts`
- Modify: `web/src/reasons.ts`
- Create: `web/src/refusals.ts`
- Modify: `web/src/rooms-table.ts`
- Modify: `web/src/routine-detail.ts`
- Modify: `web/src/routines.ts`
- Modify: `web/src/settings-api.ts`
- Modify: `web/src/settings.ts`
- Test: `web/test/chat.test.ts`
- Test: `web/test/class-card.test.ts`
- Test: `web/test/controls.test.ts`
- Test: `web/test/coordination.test.ts`
- Test: `web/test/profile.test.ts`
- Test: `web/test/promote-blockers.test.ts`
- Create: `web/test/refusals.test.ts`
- Test: `web/test/routines.test.ts`
- Test: `web/test/settings.test.ts`
- Test: `web/test/view.test.ts`

**Interfaces:**

- Consumes: `internal/factory/reasons` `Longs`.
- Produces: `reasonText(code)` from `web/src/reasons.ts`. `refusals.ts`: `REFUSALS`, `providerText(code)`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/summary/needs_test.go b/internal/summary/needs_test.go
index 0744ead7..a08c18b4 100644
--- a/internal/summary/needs_test.go
+++ b/internal/summary/needs_test.go
@@ -11,6 +11,7 @@ import (
 	"time"
 
 	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/reasons"
 	"github.com/Smana/maku/internal/summary"
 )
 
@@ -442,6 +443,24 @@ func TestAPlanToReviewIsANeed(t *testing.T) {
 	}
 }
 
+// A need says why in words for every code the factory has words for, not only the ones a wait shows.
+func TestANeedSaysWhyInWords(t *testing.T) {
+	seen := 0
+	for _, code := range reasons.Codes() {
+		in := summary.NeedsIn{Room: "p1a2b3c4", Repository: "Smana/maku", FactsRead: true, Caller: summary.Caller{CanClose: true},
+			Facts: &envelope.TaskFacts{Phase: "Escalated", Reason: code, Issue: &envelope.IssueFact{Number: 55, URL: "https://github.com/Smana/maku/issues/55"}}}
+		for _, n := range summary.Items(in) {
+			seen++
+			if n.Why == code || n.Why == "" {
+				t.Errorf("%s: a %s need says why as %q", code, n.Kind, n.Why)
+			}
+		}
+	}
+	if seen == 0 {
+		t.Fatal("no reason yielded a need")
+	}
+}
+
 // A step-up offered above the cost confirmed for the task would be refused deeper_over_cap: the
 // recovery need offers no Run again deeper for it; one within the confirmed cost keeps it (Maku #720).
 func TestARecoveryOffersNoDeeperRunAboveTheConfirmedCost(t *testing.T) {
diff --git a/web/test/chat.test.ts b/web/test/chat.test.ts
index 0486e26c..a3b60768 100644
--- a/web/test/chat.test.ts
+++ b/web/test/chat.test.ts
@@ -249,7 +249,8 @@ describe("ChatView noise rules (U7)", () => {
     view.apply(ev(1, "turn", { turnId: "t1", phase: "started" })); // a clamped resume resends seq 1
     expect([...el.children].map((r) => r.className.split(" ")[0])).toEqual(["mark", "mark"]);
     expect(el.querySelectorAll('[data-seq="1"]').length).toBe(1);
-    expect(el.querySelector(".mk-harness_error")?.textContent).toContain("harness error E1: boom");
+    expect(el.querySelector(".mk-harness_error")?.textContent).toContain("The agent's harness reported an error");
+    expect(el.querySelector(".mk-harness_error .mark-raw code")?.textContent).toBe("E1: boom");
   });
   it("hides the policy chip on an allowed call and the chat chip on a room message", () => {
     const { el, view } = mount();
diff --git a/web/test/class-card.test.ts b/web/test/class-card.test.ts
index 9d4c740b..7dd0c15a 100644
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -403,7 +403,7 @@ describe("a class card", () => {
     p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { classes: [{ name: "docs", mode: "shadow", accepted: true, lastDecision: "would_merge:clean", lastDecisionAt: "2026-11-10T00:00:00Z" }] } };
     const now = () => Date.parse("2026-11-10T03:00:00Z");
     const last = classCard(p.report.classes[0], { ...ctx(p), now }).querySelector(".class-last")!;
-    expect(last.textContent).toBe("Last decision: would merge (clean), 3 h ago");
+    expect(last.textContent).toBe("Last decision: would merge (nothing held it), 3 h ago");
     expect(last.querySelector("time")?.getAttribute("datetime")).toBe("2026-11-10T00:00:00Z");
     expect(last.querySelector("time")?.title).toBe(absoluteTime("2026-11-10T00:00:00Z"));
     for (const [at, words] of [["2026-11-10T02:59:30Z", "just now"], ["2026-11-10T02:15:00Z", "45 min ago"], ["2026-11-09T03:00:00Z", "1 d ago"], ["2026-11-01T00:00:00Z", "9 d ago"], ["not a time", "not a time"]]) {
diff --git a/web/test/controls.test.ts b/web/test/controls.test.ts
index 74767725..0eb4bcaf 100644
--- a/web/test/controls.test.ts
+++ b/web/test/controls.test.ts
@@ -630,7 +630,7 @@ describe("the control groups", () => {
     expect(stopBtn()).toBeNull();
 
     expect(rejection("not_maintainer")).toContain("owner or a maintainer");
-    expect(rejection("act_not_enabled")).not.toBe("Refused: act_not_enabled");
+    expect(rejection("act_not_enabled")).not.toContain("does not know");
   });
 });
 
@@ -870,8 +870,8 @@ describe("rejection", () => {
     const table = api.slice(api.indexOf("\n", head) + 1);
     const reasons = [...table.slice(0, table.indexOf("\n\n")).matchAll(/^\| `([a-z_]+)` \|/gm)].map((m) => m[1]);
     expect(reasons.length).toBeGreaterThanOrEqual(15);
-    for (const r of reasons) expect(rejection(r), r).not.toBe(`Refused: ${r}`);
-    expect(rejection("something_new")).toBe("Refused: something_new");
+    for (const r of reasons) expect(rejection(r), r).not.toContain("does not know");
+    expect(rejection("something_new")).toBe("Something this page does not know (something_new)");
   });
 
   // The broker answers bad_action to a message over 16 KiB of UTF-8, or empty: not a give's copy.
diff --git a/web/test/coordination.test.ts b/web/test/coordination.test.ts
index 447c9259..41a768b4 100644
--- a/web/test/coordination.test.ts
+++ b/web/test/coordination.test.ts
@@ -136,7 +136,7 @@ describe("coordination controls", () => {
     panel.set(planned, view());
     root.querySelector<HTMLButtonElement>('button[data-act="coordination-confirm"]')!.click();
     await Promise.resolve(); await Promise.resolve();
-    expect(root.querySelector(".rail-coordination-status")?.textContent).toContain("stale_plan");
+    expect(root.querySelector(".rail-coordination-status")?.textContent).toBe("Not recorded. The plan changed since you read it. Read the new version, then confirm.");
     expect(refreshed).toBe(1);
   });
 });
@@ -160,7 +160,7 @@ describe("coordination recovery", () => {
     const panel = mountCoordinationPanel(root, { confirm: () => Promise.resolve(), recover: (r) => { sent.push(r); return Promise.resolve(); }, refresh: () => {} });
     panel.set(filed, view);
     const b = root.querySelector<HTMLButtonElement>('button[data-act="coordination-recover"]')!;
-    expect(b.textContent).toBe("Recover: retry_integration");
+    expect(b.textContent).toBe("Try the tests together again");
     b.click();
     expect(sent).toEqual([{ code: "retry_integration", planVersion: 3 }]);
   });
diff --git a/web/test/profile.test.ts b/web/test/profile.test.ts
index 3eca72f3..1236a689 100644
--- a/web/test/profile.test.ts
+++ b/web/test/profile.test.ts
@@ -29,7 +29,7 @@ test("a refused pin is named on the card, not only in the details", () => {
     refused: "profile_conflict",
   }, { nodes: [] });
   expect(card.querySelector(":scope > .workflow-head")!.textContent).toContain("quick was not applied");
-  expect(card.querySelector(":scope > .workflow-head")!.textContent).toContain("workflow_conflict");
+  expect(card.querySelector(":scope > .workflow-head")!.textContent).toContain("Two labels ask for different workflows. Keep one.");
   expect(card.querySelector("details.workflow-details")?.textContent).not.toContain("Cohort:");
 });
 
diff --git a/web/test/promote-blockers.test.ts b/web/test/promote-blockers.test.ts
index e42bf524..f8026d1f 100644
--- a/web/test/promote-blockers.test.ts
+++ b/web/test/promote-blockers.test.ts
@@ -15,10 +15,10 @@ describe("why Promote is disabled (correctness signals W6)", () => {
     expect(blockerLine("drill_not_passed", e).says).toBe("No rollback drill on this repository yet.");
   });
   it("names the second plan's blockers only under the rules that emit them", () => {
-    expect(blockerLine("Unchecked", e)).toEqual({ code: "Unchecked", says: "Unchecked.", unknown: true });
+    expect(blockerLine("Unchecked", e)).toEqual({ code: "Unchecked", says: "Something this page does not know (Unchecked).", unknown: true });
     expect(blockerLine("Unchecked", e, { uncheckedStaysShadow: true }).says).toBe("Nothing checks what these changes mean, so this policy cannot merge alone.");
     expect(blockerLine("candidates_open", e, { wrongLabel: true }).says).toContain("Answer them first.");
-    expect(blockerLine("x_y", e)).toEqual({ code: "x_y", says: "x y.", unknown: true });
+    expect(blockerLine("x_y", e)).toEqual({ code: "x_y", says: "Something this page does not know (x_y).", unknown: true });
   });
   it("says why the factory would refuse the binding live, in the factory's words", () => {
     const why = "class x: add proof to MergePolicy x, or set mode: shadow";
diff --git a/web/test/refusals.test.ts b/web/test/refusals.test.ts
new file mode 100644
index 00000000..90cb2b75
--- /dev/null
+++ b/web/test/refusals.test.ts
@@ -0,0 +1,35 @@
+import { readdirSync, readFileSync } from "node:fs";
+import { join } from "node:path";
+import { describe, expect, it } from "vitest";
+import { reasonText } from "../src/reasons";
+import { providerText } from "../src/refusals";
+
+const go = (path: string) => readFileSync(join(__dirname, "../../internal", path), "utf8");
+const all = (text: string, re: RegExp) => [...text.matchAll(re)].map((m) => m[1]);
+// block is the Go list that starts at head: up to its closing brace.
+const block = (text: string, head: string) => { const at = text.indexOf(head); expect(at, head).toBeGreaterThan(-1); return text.slice(at, text.indexOf("}\n", at)); };
+const quoted = /"([a-z]+(?:_[a-z]+)*)"/g;
+
+// Each list is read from the Go that sends it: a new code there with no words here fails.
+const SENT: [string, () => string[]][] = [
+  ["a refused API call", () => readdirSync(join(__dirname, "../../internal/humanapi")).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go"))
+    .flatMap((f) => all(go(`humanapi/${f}`), /refuseJSON\(\w+, [^,]+, "(\w+)"/g))],
+  ["a refused room act", () => all(go("humanapi/acts.go"), /reject\w+\s*=\s*"(\w+)"/g)],
+  ["a refused workflow", () => all(block(go("envelope/policy.go"), "var ProfileRefusalCodes"), quoted)],
+  ["a refused coordination", () => all(block(go("factory/fmetrics/coordination.go"), "func CoordinationReasons"), quoted)],
+  ["a coordination's next step", () => all(go("factory/coordination/recovery.go"), /Recovery\w+\s*=\s*"(\w+)"/g)],
+];
+
+describe("a code always has words", () => {
+  it.each(SENT)("%s", (_, codes) => {
+    const cs = codes();
+    expect(cs.length).toBeGreaterThan(5);
+    expect(cs.filter((c) => reasonText(c).includes("does not know"))).toEqual([]);
+  });
+  it("says it does not know an unknown one, prototype names included", () => {
+    for (const c of ["brand_new", "constructor"]) expect(reasonText(c)).toBe(`Something this page does not know (${c})`);
+  });
+});
+
+it.each([["litellm.RateLimitError", "too many requests"], ["AuthenticationError", "refused the key"], ["E1", "harness reported an error"]])(
+  "says a provider's %s as a sentence", (code, words) => expect(providerText(code)).toContain(words));
diff --git a/web/test/routines.test.ts b/web/test/routines.test.ts
index 10e3590e..3564e832 100644
--- a/web/test/routines.test.ts
+++ b/web/test/routines.test.ts
@@ -335,7 +335,7 @@ describe("routines overview", () => {
     app.querySelector<HTMLButtonElement>('button[data-act="run-now"]')!.click();
     app.querySelector<HTMLButtonElement>('button[data-act="confirm-run"]')!.click();
     await settle();
-    expect(app.querySelector(".routine-notice")?.textContent).toMatch(/mode_requires_phase2/i);
+    expect(app.querySelector(".routine-notice")?.textContent).toContain("Selected mode is not enabled on this factory.");
 
     // Pause -> inline reason input -> sends reason JSON.
     routes["/api/routines"] = { routines: [overview({ canWrite: true, paused: true, pausedReason: "release freeze" })] };
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
index d337197a..32fe7a94 100644
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -104,7 +104,9 @@ describe("evidence", () => {
   });
   it("explains a refusal by its code, and names an unknown one", () => {
     expect(explain("not_eligible")).toMatch(/minimum/);
-    expect(explain("brand_new")).toBe("Refused: brand_new");
+    expect(explain("brand_new")).toBe("Something this page does not know (brand_new)");
+    expect(explain("HTTP 500")).toBe("The broker did not answer as expected (HTTP 500). Retry.");
+    expect(explain("Failed to fetch")).toBe("Failed to fetch");
   });
   it.each<[string, RegExp]>([
     ["not_eligible", /minimum.*lines under the policy/],
@@ -629,8 +631,8 @@ describe("pending evidence", () => {
     const text = (xs: (string | Node)[]) => { const p = document.createElement("p"); p.append(...xs); return p.textContent; };
     const now = Date.parse("2026-11-08T02:00:00Z");
     expect(text(evidenceAge({ ...r, evidenceAt: "2026-11-08T00:00:00Z", evidenceError: "rate_limited" }, now)))
-      .toBe("Evidence read 2 h ago (the newest read failed: rate limited).");
-    expect(text(evidenceAge({ ...r, evidenceAt: undefined, evidenceError: "deadline_exceeded" }, now))).toBe(`${READING} (the last read failed: deadline exceeded)`);
+      .toBe("Evidence read 2 h ago (the newest read failed: GitHub refused more reads for now).");
+    expect(text(evidenceAge({ ...r, evidenceAt: undefined, evidenceError: "deadline_exceeded" }, now))).toBe(`${READING} (the last read failed: GitHub took too long to answer)`);
   });
 
   it("writes a pending class on the evidence page", async () => {
@@ -696,7 +698,7 @@ describe("the evidence page polls", () => {
     const app = document.createElement("div");
     await mountSettings(app, "/settings/evidence", fakeFetch({ "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] },
       "/api/policy/repositories/Smana/cloud-native-ref": p }));
-    expect(app.querySelector(".evidence-error")?.textContent).toBe("Smana/cloud-native-ref: the last evidence read failed: rate limited.");
+    expect(app.querySelector(".evidence-error")?.textContent).toBe("Smana/cloud-native-ref: the last evidence read failed: GitHub refused more reads for now");
   });
 
   it("writes agreed decisions past the minimum as a count, not N of M", () => {
diff --git a/web/test/view.test.ts b/web/test/view.test.ts
index 2fcd9cc4..cbcf5455 100644
--- a/web/test/view.test.ts
+++ b/web/test/view.test.ts
@@ -645,7 +645,7 @@ describe("a coordination parent's row", () => {
     const row: RoomRow = { id: "pppppppp", phase: "Active", owner: "o", driver: "d", dataClass: "public", lastSeq: 1, task: "Coordinating",
       coordination: { planVersion: 2, restrictedChildren: 1, recoveryCode: "retry_child",
         children: [{ id: "contract", phase: "Merged", dependsOn: [] }, { id: "consumer", phase: "Running", dependsOn: ["contract"] }] } };
-    expect(rowCells(row, new Date()).phase).toBe("Coordinating · family v2: contract Merged, consumer Running (+1 restricted), recovery retry_child");
+    expect(rowCells(row, new Date()).phase).toBe("Coordinating · family v2: contract Merged, consumer Running (+1 restricted). Next: Run the failed task again.");
   });
 });
 
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/chat.test.ts test/class-card.test.ts test/controls.test.ts test/coordination.test.ts test/profile.test.ts test/promote-blockers.test.ts test/refusals.test.ts test/routines.test.ts test/settings.test.ts test/view.test.ts)
go test ./internal/summary/ -count=1
```

Expected:

```text
FAIL  test/chat.test.ts > ChatView noise rules (U7) > never folds a harness error or a seal, and keeps a replaced seq in place (review focus 4)
FAIL  test/class-card.test.ts > a class card > shows a class's last decision from the Repository's status
FAIL  test/controls.test.ts > rejection > has human copy for every rejection the actor can return
FAIL  test/coordination.test.ts > coordination controls > says a refusal and asks for a fresh summary
FAIL  test/coordination.test.ts > coordination recovery > offers the one proposed recovery, bound to its code and version
... and 9 more
Tests 12 failed | 344 passed (356)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/hack/gen-reasons.go b/hack/gen-reasons.go
index 22533ab2..c96b3898 100644
--- a/hack/gen-reasons.go
+++ b/hack/gen-reasons.go
@@ -34,15 +34,22 @@ func main() {
 	writeUIReasons()
 }
 
+// reasonText is the one way the UI reads a code: here, then the refusals', else it says it does not know.
+const reasonText = `export function reasonText(code: string): string {
+  if (Object.hasOwn(REASONS, code)) return REASONS[code].long;
+  return Object.hasOwn(REFUSALS, code) ? REFUSALS[code] : ` + "`Something this page does not know (${code})`" + `;
+}
+`
+
 func writeUIReasons() {
 	var out bytes.Buffer
-	out.WriteString("// SPDX-License-Identifier: Apache-2.0\n\n// Generated by hack/gen-reasons.go from internal/factory/reasons; do not edit.\n\n")
+	out.WriteString("// SPDX-License-Identifier: Apache-2.0\n\n// Generated by hack/gen-reasons.go from internal/factory/reasons; do not edit.\n\nimport { REFUSALS } from \"./refusals\";\n\n")
 	out.WriteString("export const REASONS: Record<string, { short: string; long: string; next: string }> = {\n")
 	for _, code := range reasons.Codes() {
 		w := reasons.For(code)
 		fmt.Fprintf(&out, "  %s: { short: %s, long: %s, next: %s },\n", strconv.Quote(code), strconv.Quote(w.Short), strconv.Quote(w.Long), strconv.Quote(w.Next))
 	}
-	out.WriteString("};\n")
+	out.WriteString("};\n\n" + reasonText)
 	if err := os.WriteFile("web/src/reasons.ts", out.Bytes(), 0o644); err != nil { //nolint:gosec // a generated source file
 		fail(err)
 	}
diff --git a/internal/summary/needs.go b/internal/summary/needs.go
index dec0d172..71ff3a30 100644
--- a/internal/summary/needs.go
+++ b/internal/summary/needs.go
@@ -10,6 +10,7 @@ import (
 	"time"
 
 	"github.com/Smana/maku/internal/envelope"
+	reasonwords "github.com/Smana/maku/internal/factory/reasons"
 )
 
 // The needs/v1 kinds. Each kind folds into one of the five closed inbox types below via NeedType.
@@ -511,9 +512,9 @@ func stamp(n Need, in NeedsIn, src NeedSource) Need {
 }
 
 // whyOf is a reason's prose, as the status line says it: the factory's own words, never an agent's, and
-// the raw code for a reason the summary has no prose for.
+// the raw code for one the factory has no words for.
 func whyOf(reason string) string {
-	if s := reasons()[reason]; s != "" {
+	if s := reasonwords.Longs(reason)[reason]; s != "" {
 		return s
 	}
 	if r := []rune(reason); len(r) > maxReason {
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 271431d0..c481bee7 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -520,6 +520,12 @@ tick.
 `copyButton` (`web/src/copy.ts`): "Copied" for 2 s, only once the clipboard took the text, else "Copy
 failed: select the text". One polite live region says the same.
 
+### Reasons and refusals
+A code never reaches the reader alone: `reasonText` (`web/src/reasons.ts`, generated) says it, from the
+factory's table or from `refusals.ts`; one it has no words for reads "Something this page does not know
+(code)". `test/refusals.test.ts` reads the Go that sends the codes and fails on one without words. A model
+provider's error is a sentence, with its own text folded under "What it said".
+
 ### Links out
 `outLink` (`web/src/links.ts`): a new tab, `↗` after the label, "(opens in a new tab)" in its name. A URL
 that is not https stays text.
diff --git a/web/src/app.css b/web/src/app.css
index 76da9bc4..34814d24 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -742,6 +742,10 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
 .mark, .sys { color: var(--muted-foreground); font-size: var(--text-small); margin: 6px 0; display: flex; gap: 8px; align-items: baseline; }
 .mark .dot { width: 6px; height: 6px; border-radius: 50%; background: var(--placeholder); align-self: center; flex: none; }
 .mark-text { overflow-wrap: anywhere; }
+.mark-raw { min-width: 0; }
+.mark-raw[open] { flex-basis: 100%; }
+.mark-raw code { display: block; white-space: pre-wrap; overflow-wrap: anywhere; }
+.mark:has(> .mark-raw) { flex-wrap: wrap; }
 .sys { font-style: italic; }
 .sys::before { content: "·"; }
 .mk-harness_error .mark-text, .mk-limit .mark-text { color: var(--destructive); }
diff --git a/web/src/approval-memory.ts b/web/src/approval-memory.ts
index 462f371c..7d315b8b 100644
--- a/web/src/approval-memory.ts
+++ b/web/src/approval-memory.ts
@@ -6,6 +6,7 @@
 // broker decides who may do what (MP17): a refused action comes back as its bounded code, shown
 // as is. Every string is a maintainer's or the broker's, so all of it enters the DOM as text.
 
+import { explain } from "./settings-api";
 import { type StateTone, statePill } from "./badges";
 import { api } from "./api";
 import { button, el } from "./controls";
@@ -67,7 +68,7 @@ const grantErrorMessages: Record<string, string> = {
 
 // explainGrantError maps bounded broker refusal codes to plain English.
 export function explainGrantError(code: string): string {
-  return grantErrorMessages[code] ?? code;
+  return grantErrorMessages[code] ?? explain(code);
 }
 
 const codeRE = /^[a-z][a-z_]{0,47}$/;
diff --git a/web/src/backtest.ts b/web/src/backtest.ts
index 4e654309..cfbb7463 100644
--- a/web/src/backtest.ts
+++ b/web/src/backtest.ts
@@ -1,6 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
-import { REASONS } from "./reasons";
+import { REASONS, reasonText } from "./reasons";
 
 export interface BacktestOutcome { verdict: string; reason?: string }
 export interface BacktestRow { pullRequest: number; url: string; policy: string; before: BacktestOutcome; after: BacktestOutcome; change: string }
@@ -18,7 +18,7 @@ function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?:
 }
 
 export function backtestOutcome(o: BacktestOutcome): string {
-  const reason = REASONS[o.reason ?? ""]?.short ?? (o.reason ?? "").replaceAll("_", " ");
+  const reason = o.reason ? REASONS[o.reason]?.short ?? reasonText(o.reason) : "";
   return `${o.verdict.replaceAll("_", " ")}${reason ? `: ${reason}` : ""}`;
 }
 
diff --git a/web/src/chat.ts b/web/src/chat.ts
index 1067834c..5d60fb65 100644
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -9,6 +9,8 @@
 // turn named when the run holds one), open on click.
 // The same untrusted-text rules as render.ts hold: DOM nodes and textContent only.
 
+import { reasonText } from "./reasons";
+import { providerText } from "./refusals";
 import type { RoomEvent } from "./conn";
 import { Clips } from "./clip";
 import { teachLesson } from "./lessons-api";
@@ -379,6 +381,7 @@ function marker(ev: RoomEvent): HTMLElement {
   const row = el("div", `mark mk-${cls(kind)}`);
   row.dataset.seq = String(ev.seq);
   if (ev.type === "turn" && p.turnId) row.dataset.turn = String(p.turnId); // names its fold
+  let raw = ""; // a provider's own text: folded, never the sentence
   let text: string;
   switch (ev.type === "turn" ? "turn" : p.kind) {
     case "turn":
@@ -388,7 +391,7 @@ function marker(ev: RoomEvent): HTMLElement {
       text = `harness ${p.previous ? p.previous + " → " : ""}${p.status ?? "?"}`;
       break;
     case "run_phase":
-      text = `run ${String(p.phase ?? "?").toLowerCase()}${p.reason ? ": " + p.reason : ""}`;
+      text = `run ${String(p.phase ?? "?").toLowerCase()}${p.reason ? ": " + reasonText(String(p.reason)) : ""}`;
       break;
     case "room_phase":
       text = `room ${String(p.phase ?? "?").toLowerCase()}${p.reason ? ": " + p.reason : ""}`;
@@ -412,7 +415,8 @@ function marker(ev: RoomEvent): HTMLElement {
       text = `room sealed${p.events ? `: ${p.events} events` : p.reason ? ": " + p.reason : ""}`;
       break;
     case "harness_error":
-      text = `harness error ${p.code ?? ""}${p.detail ? ": " + p.detail : ""}`;
+      text = providerText(String(p.code ?? ""));
+      raw = [p.code, p.detail].filter(Boolean).join(": ");
       break;
     case "delivered":
     case "undeliverable":
@@ -429,7 +433,13 @@ function marker(ev: RoomEvent): HTMLElement {
     default:
       text = [kind, ...Object.entries(p).filter(([k]) => k !== "kind").map(([k, v]) => `${k}=${typeof v === "object" ? JSON.stringify(v) : v}`)].join(" · ");
   }
-  row.append(el("span", "dot"), el("span", "mark-text", text), clockEl(ev.ts));
+  row.append(el("span", "dot"), el("span", "mark-text", text));
+  if (raw) {
+    const d = el("details", "mark-raw");
+    d.append(el("summary", "", "What it said"), el("code", "", raw));
+    row.append(d);
+  }
+  row.append(clockEl(ev.ts));
   return row;
 }
 
diff --git a/web/src/class-card.ts b/web/src/class-card.ts
index 97bf5ba8..12ad7b0d 100644
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -6,6 +6,7 @@
 // Runtime values come from settings-api.ts; settings.ts is imported for its types only, as it
 // imports this module.
 
+import { reasonText } from "./reasons";
 import { bindingAnchor } from "./binding-editor";
 import { modeBadge } from "./badges";
 import { copyButton } from "./copy";
@@ -114,10 +115,10 @@ const ladder = (e: Evidence) => {
   return ol;
 };
 
-// lastDecisionWords reads the factory's "shadow:shadow_would_arm" as "shadow (shadow would arm)".
+// lastDecisionWords reads the factory's "shadow:shadow_would_arm": the outcome, and the reason in words.
 function lastDecisionWords(code: string): string {
   const [what, why] = code.split(":", 2);
-  return `${what.replaceAll("_", " ")}${why ? ` (${why.replaceAll("_", " ")})` : ""}`;
+  return `${what.replaceAll("_", " ")}${why ? ` (${reasonText(why)})` : ""}`;
 }
 
 // rolesOf is the roles a workflow runs, in run order: its resolved path (a scoper, a tester, custom
@@ -273,7 +274,7 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
   };
   const words = (code: string) => code === "unchecked" && c.meaning?.adopted
     ? "nothing checks what its changes mean: add a shape, or keep every path to .md, .mdx, .adoc or .rst"
-    : unproposedWords[code] ?? code.replaceAll("_", " ");
+    : unproposedWords[code] ?? reasonText(code);
   const notPromotable = () => {
     if (c.mode !== "shadow" || !c.unproposed) return;
     act.textContent = `Not promotable here: ${words(c.unproposed === "lift_refused" && neverLive ? "lift_refused_never_live" : c.unproposed)}.`;
diff --git a/web/src/controls.ts b/web/src/controls.ts
index a02ba948..053d3458 100644
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -3,43 +3,13 @@
 import type { Frame, RoomEvent, Snapshot } from "./conn";
 import { copyButton } from "./copy";
 import { absoluteTime, clockTime } from "./format";
+import { reasonText } from "./reasons";
 import { icon } from "./icons";
 import { personEl, personName } from "./person";
 import type { RoomState } from "./room-state";
 import type { Summary } from "./summary";
 
 // Human copy for an ack's rejected reason (docs/reference/api.md, Actions).
-const rejections: Record<string, string> = {
-  not_permitted: "Not allowed: your role in this room, or this client, does not permit it; or the factory refused you a run.",
-  stale_epoch: "Someone else holds the driver token now. The page shows the new holder; try again if it still applies.",
-  rate_limited: "Too many actions at once (10 a second), or forks (3, then one a minute). Wait and retry.",
-  no_running_run: "No run is running, so there is nothing to steer or interrupt. Queue it for the next run instead.",
-  room_busy: "A run is already running here, or one was just requested and has not joined yet.",
-  reviewer_needs_pr: "A reviewer needs a pull request: give its URL, since no agent handoff or verdict names one.",
-  over_budget: "The factory refused the run: you are over your budget.",
-  factory_unavailable: "The run could not be requested right now. Retry.",
-  bad_action: "The broker refused the request as malformed. Check its fields, then retry.",
-  not_queued: "That message was already delivered or removed.",
-  sealed: "This room is sealed: it takes no more actions, and only its owner or an admin may fork it.",
-  conflict: "The room changed at the same moment. Retry.",
-  log_unavailable: "The room's log is unavailable right now. Retry.",
-  already_decided: "Another approver decided first.",
-  approval_expired: "The request expired before your decision reached the broker. The agent was told no.",
-  four_eyes: "This room needs an approver who did not prompt the turn.",
-  access_unverified: "GitHub could not confirm you write to this room's repository, which a protected-path push needs. Retry.",
-  too_large: "Forking here copies over 5,000 events or 32 MiB. Fork from an earlier message.",
-  not_maintainer: "Only the task's owner or a maintainer of its repository, with write on it, cancels it.",
-  not_linked: "Your account is not linked to GitHub: link it, then retry.",
-  not_running: "The task has already ended.",
-  not_escalated: "The task is not waiting for a retry.",
-  no_deeper_workflow: "This task has no deeper workflow to step up to.",
-  deeper_over_cap: "This task's cap leaves no room for the deeper workflow. To run it, start a new task with it (New task, or maku start --workflow <name>), which shows its cost before you confirm.",
-  task_cap_holds: "The task's cap leaves less than a whole run, so a retry would only stop again: raise the cap on a new task.",
-  unknown_task: "The factory has no task for this room.",
-  act_not_enabled: "This action is not enabled on this broker.",
-  steer_cap: "You have reached the steer limit for this run (10). Your note was queued for the next run instead.",
-  unsigned_steer_disabled: "Live steering from chat requires a signed transport.",
-};
 
 // The element id of an approval's card in the needs-you panel: the broker's
 // <room>#<approvalId> link lands here.
@@ -61,7 +31,7 @@ const actRejections: Record<string, string> = {
 
 // rejection is a refused act's copy; kind, the act's own (PendingActs.ack), picks its narrower words.
 export function rejection(reason: string, kind = ""): string {
-  return actRejections[`${kind}:${reason}`] ?? rejections[reason] ?? `Refused: ${reason}`;
+  return actRejections[`${kind}:${reason}`] ?? reasonText(reason);
 }
 
 // The part of a RoomConnection the controls use.
diff --git a/web/src/coordination.ts b/web/src/coordination.ts
index d9daf662..0b175681 100644
--- a/web/src/coordination.ts
+++ b/web/src/coordination.ts
@@ -5,6 +5,8 @@
 // labels and tones but none of the splitter's part vocabulary: a family is not a split. Every
 // string goes in as text; only a C2 room id or a GitHub issue/PR URL becomes a link.
 
+import { reasonText } from "./reasons";
+import { explain } from "./settings-api";
 import { plural } from "./format";
 import { outLink } from "./links";
 import { el } from "./controls";
@@ -42,7 +44,7 @@ export function renderCoordinationNode(n: CoordinationNode): HTMLLIElement {
   li.append(b);
   const meta = el("div", { className: "rail-coordination-meta" });
   if (n.repository) meta.append(el("span", { className: "rail-coordination-repo", textContent: n.repository }));
-  meta.append(el("span", { className: "rail-coordination-state", textContent: [state(n), n.reason].filter(Boolean).join(" · ") }));
+  meta.append(el("span", { className: "rail-coordination-state", textContent: [state(n), n.reason && reasonText(n.reason)].filter(Boolean).join(" · ") }));
   meta.append(el("span", { className: "rail-coordination-roles", textContent: n.roles.map(personaLabel).join(" → ") }));
   li.append(meta);
   const links = el("div", { className: "rail-coordination-links" });
@@ -99,7 +101,7 @@ export function mountCoordinationPanel(root: HTMLElement, controls?: Coordinatio
         b.onclick = () => {
           b.disabled = true;
           status.textContent = "";
-          run().catch((e: unknown) => { status.textContent = `Not recorded: ${e instanceof Error ? e.message : String(e)}`; })
+          run().catch((e: unknown) => { status.textContent = `Not recorded. ${explain(e instanceof Error ? e.message : String(e))}`; })
             .finally(() => decide!.refresh());
         };
         return b;
@@ -126,7 +128,7 @@ export function mountCoordinationPanel(root: HTMLElement, controls?: Coordinatio
       const rec = v?.recovery;
       if (decide?.recover && rec && /^[a-z][a-z_]{0,47}$/.test(rec.code)) {
         const r = { code: rec.code, planVersion: rec.planVersion };
-        section.append(press(`Recover: ${rec.code}`, "coordination-recover", () => decide.recover!(r)));
+        section.append(press(reasonText(rec.code).replace(/\.$/, ""), "coordination-recover", () => decide.recover!(r)));
       }
       section.append(nodes, status);
       if (f.edges.length) section.append(edges);
diff --git a/web/src/decisions.ts b/web/src/decisions.ts
index d995a189..93cd8041 100644
--- a/web/src/decisions.ts
+++ b/web/src/decisions.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { outLink } from "./links";
-import { REASONS } from "./reasons";
+import { reasonText } from "./reasons";
 import { timeText } from "./settings-api";
 import { approvalRuleHref, repoPath } from "./summary";
 
@@ -23,10 +23,6 @@ function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?:
   return e;
 }
 
-function reasonWords(code: string): string {
-  return REASONS[code]?.long ?? code.replaceAll("_", " ");
-}
-
 export function outcomeWords(d: RecentDecision): string {
   if (["arm", "auto", "merge", "merged"].includes(d.outcome)) return "Merged automatically";
   if (d.outcome === "shadow" && d.reason === "shadow_would_arm") return "Would merge";
@@ -45,12 +41,12 @@ function measurement(d: RecentDecision, limits: boolean): string[] {
 
 export function decisionCriterion(d: RecentDecision): string {
   const measured = measurement(d, d.reason === "patch_too_large");
-  const words = d.reason === "clean" || d.reason === "armed" ? "" : reasonWords(d.reason);
+  const words = d.reason === "clean" || d.reason === "armed" ? "" : reasonText(d.reason);
   const main = d.reason === "patch_too_large" && measured.length ? measured.join("; ") : [...measured, words].filter(Boolean).join("; ");
   if (d.reason !== "no_policy_matched" || !d.considered) return main;
   const considered = d.considered.split(",").filter(Boolean).map((entry) => {
     const [policy, reason] = entry.split(":", 2);
-    return `${policy}: ${reasonWords(reason ?? "")}`;
+    return `${policy}: ${reasonText(reason ?? "")}`;
   });
   return [main, ...considered].join("; ");
 }
diff --git a/web/src/profile.ts b/web/src/profile.ts
index 9964ad02..91ea5bca 100644
--- a/web/src/profile.ts
+++ b/web/src/profile.ts
@@ -3,6 +3,7 @@
 // The room's Workflow card (WR3): open by default with Workflow, Will run, and Cost rows built
 // from structured facts only, plus a collapsed "How it was chosen" fold holding the raw fields.
 
+import { reasonText } from "./reasons";
 import { usd } from "./format";
 import { el } from "./controls";
 import { routineHref, type Flow, type FlowNode, type Summary } from "./summary";
@@ -31,17 +32,6 @@ const TRIGGER_WORDS: Record<string, string> = {
   ci_red: "a red check",
 };
 
-const SHOWN_REFUSALS: Record<string, string> = {
-  profile_unknown: "workflow_unknown",
-  profile_conflict: "workflow_conflict",
-  profile_no_tests_paths: "workflow_no_tests_paths",
-  profile_not_offered: "workflow_not_offered",
-};
-
-function shownRefusal(code: string): string {
-  return SHOWN_REFUSALS[code] ?? code;
-}
-
 function reasonOf(p: ProfileInput): string {
   let base: string;
   if (p.source === "label") {
@@ -168,7 +158,7 @@ export function workflowCard(
   if (profile.requested && profile.refused) {
     head.append(el("p", {
       className: "workflow-refused",
-      textContent: `${profile.requested} was not applied (${shownRefusal(profile.refused)})`,
+      textContent: `${profile.requested} was not applied. ${reasonText(profile.refused)}`,
     }));
   }
   section.append(head);
@@ -182,7 +172,7 @@ export function workflowCard(
     d.append(el("p", { className: "profile-cohort", textContent: `Cohort: ${profile.cohort}` }));
   }
   if (profile.requested) d.append(el("p", { className: "profile-requested", textContent: `Requested: ${profile.requested}` }));
-  if (profile.refused) d.append(el("p", { className: "profile-refused", textContent: `Refused: ${shownRefusal(profile.refused)}` }));
+  if (profile.refused) d.append(el("p", { className: "profile-refused", textContent: `Refused: ${reasonText(profile.refused)}` }));
   if (profile.recommended) d.append(el("p", { className: "profile-recommended", textContent: `Recommended: ${profile.recommended}` }));
   if (profile.reason) d.append(el("p", { className: "profile-reason", textContent: `Reason: ${profile.reason}` }));
   if (profile.why) d.append(el("p", { className: "profile-why", textContent: `Why: ${profile.why}` }));
diff --git a/web/src/promote-blockers.ts b/web/src/promote-blockers.ts
index cb63b0da..929237d5 100644
--- a/web/src/promote-blockers.ts
+++ b/web/src/promote-blockers.ts
@@ -3,6 +3,7 @@
 // Why a policy cannot be promoted yet, one line per blocker the evidence names, each with its next
 // step (correctness signals W6). The words are internal/factory/meaning's Blocker, said the same way.
 
+import { reasonText } from "./reasons";
 import { plural } from "./format";
 import type { Evidence } from "./settings";
 
@@ -46,7 +47,7 @@ export function blockerLine(code: string, e: Pick<Evidence, "clean" | "minimum"
       if (rules.wrongLabel) return { code, says: "Later fixes may have corrected a merge of this policy. Answer them first.", next: "Answer each candidate." };
       break;
   }
-  return { code, says: `${code.replaceAll("_", " ")}.`, unknown: true };
+  return { code, says: `${reasonText(code)}.`, unknown: true };
 }
 
 export function blockerLines(e: Evidence, rules: BlockerRules = {}): BlockerLine[] {
diff --git a/web/src/reasons.ts b/web/src/reasons.ts
index a1bcd3b0..b7e9c3c5 100644
--- a/web/src/reasons.ts
+++ b/web/src/reasons.ts
@@ -2,6 +2,8 @@
 
 // Generated by hack/gen-reasons.go from internal/factory/reasons; do not edit.
 
+import { REFUSALS } from "./refusals";
+
 export const REASONS: Record<string, { short: string; long: string; next: string }> = {
   "Disrupted": { short: "the sandbox's node was reclaimed or dra…", long: "the sandbox's node was reclaimed or drained", next: "a maintainer reviews the task and chooses the next step" },
   "PodFailed": { short: "the sandbox failed on its own", long: "the sandbox failed on its own", next: "a maintainer reviews the task and chooses the next step" },
@@ -228,3 +230,8 @@ export const REASONS: Record<string, { short: string; long: string; next: string
   "waiting_run_slot": { short: "waiting for a run slot", long: "the factory runs its tasks one at a time and another one has the slot", next: "a maintainer reviews the task and chooses the next step" },
   "waiting_upkeep_review_wip": { short: "waiting for an upkeep review slot", long: "upkeep pull requests are at their limit in review", next: "nothing to do: it starts once an open upkeep pull request closes" },
 };
+
+export function reasonText(code: string): string {
+  if (Object.hasOwn(REASONS, code)) return REASONS[code].long;
+  return Object.hasOwn(REFUSALS, code) ? REFUSALS[code] : `Something this page does not know (${code})`;
+}
diff --git a/web/src/refusals.ts b/web/src/refusals.ts
new file mode 100644
index 00000000..7e4d06ed
--- /dev/null
+++ b/web/src/refusals.ts
@@ -0,0 +1,180 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// What the broker and the factory refuse with, in words: every bounded code an API answer or an act's
+// ack can carry. The task and policy reasons are reasons.ts's, generated from the factory's own table.
+// test/refusals.test.ts reads the Go that sends them and fails on a code with no words here.
+
+export const REFUSALS: Record<string, string> = {
+  // A room's acts.
+  not_permitted: "Not allowed: your role in this room, or this client, does not permit it; or the factory refused you a run.",
+  stale_epoch: "Someone else holds the driver token now. The page shows the new holder; try again if it still applies.",
+  rate_limited: "Too many actions at once (10 a second), or forks (3, then one a minute). Wait and retry.",
+  no_running_run: "No run is running, so there is nothing to steer or interrupt. Queue it for the next run instead.",
+  room_busy: "A run is already running here, or one was just requested and has not joined yet.",
+  reviewer_needs_pr: "A reviewer needs a pull request: give its URL, since no agent handoff or verdict names one.",
+  over_budget: "The factory refused the run: you are over your budget.",
+  factory_unavailable: "The run could not be requested right now. Retry.",
+  bad_action: "The broker refused the request as malformed. Check its fields, then retry.",
+  not_queued: "That message was already delivered or removed.",
+  sealed: "This room is sealed: it takes no more actions, and only its owner or an admin may fork it.",
+  conflict: "The room changed at the same moment. Retry.",
+  log_unavailable: "The room's log is unavailable right now. Retry.",
+  already_decided: "Another approver decided first.",
+  approval_expired: "The request expired before your decision reached the broker. The agent was told no.",
+  four_eyes: "This room needs an approver who did not prompt the turn.",
+  access_unverified: "GitHub could not confirm you write to this room's repository, which a protected-path push needs. Retry.",
+  too_large: "Forking here copies over 5,000 events or 32 MiB. Fork from an earlier message.",
+  not_maintainer: "Only the task's owner or a maintainer of its repository, with write on it, cancels it.",
+  not_linked: "Your account is not linked to GitHub: link it, then retry.",
+  not_running: "The task has already ended.",
+  not_escalated: "The task is not waiting for a retry.",
+  no_deeper_workflow: "This task has no deeper workflow to step up to.",
+  deeper_over_cap: "This task's cap leaves no room for the deeper workflow. To run it, start a new task with it (New task, or maku start --workflow <name>), which shows its cost before you confirm.",
+  task_cap_holds: "The task's cap leaves less than a whole run, so a retry would only stop again: raise the cap on a new task.",
+  unknown_task: "The factory has no task for this room.",
+  act_not_enabled: "This action is not enabled on this broker.",
+  steer_cap: "You have reached the steer limit for this run (10). Your note was queued for the next run instead.",
+  unsigned_steer_disabled: "Live steering from chat requires a signed transport.",
+
+  // Policies, promotions and exceptions.
+  not_a_maintainer: "Only a maintainer of the repository (write on GitHub) may do this.",
+  not_an_operator: "Only a platform operator may decide an exception.",
+  not_eligible: "Fewer agreed decisions than the minimum since the last wrong call, or no passed drill: the lines under the policy say what to do next.",
+  not_promotable: "The class is neither a shadow class nor a demoted one of the repository's own policy file, or is not served from a Repository.",
+  promotion_open: "The policy already has an open promotion. Merge or close it first.",
+  // The factory's promotion refusals the broker forwards (RP5, RP12, RP13), as the reference's refusal table says them.
+  policy_moving: "The factory has not read the latest policy file yet. Try again after its next read, within five minutes.",
+  no_write_connection: "The factory has no connection that can write to this repository, so it cannot open the promotion pull request. Connect a merger App and set its login (merge.mergerLogin), or connect the factory App.",
+  promotion_superseded: "Another request or the factory moved this promotion on while it was opening, or its pull request was closed or pushed to. Read the policy's promotion with maku policy explain, then promote again once none is open.",
+  promotion_branch_exists: "A promotion branch for this policy is left on the repository. Delete it, then promote again.",
+  no_repository_object: "This repository has no Repository object to record the promotion on. Serve the repository from a Repository.",
+  requester_too_long: "Your principal is longer than the 64 characters a promotion records. Promote from an account with a shorter principal.",
+  promotion_unavailable: "The factory could not be reached, or refused for a reason that is not about the promotion. Retry later; if it persists, check the factory's logs and its connection to the broker.",
+  exception_unusable: "The exception is not an approved, unexpired one of this class.",
+  minimum_not_below: "An exception's minimum is below the configured one, and at least 1.",
+  justification_length: "A justification is 20 to 2,000 characters.",
+  already_moved: "That record has already moved.",
+  evidence_unavailable: "The evidence could not be read from GitHub. Retry.",
+  evidence_pending: "The evidence is still being read from GitHub. Wait for it, then retry.",
+  not_found: "Not found, or not readable with your GitHub access.",
+  bad_decision: "An exception is approved or refused, nothing else.",
+  bad_state: "Unknown status filter.",
+  kind_unknown: "Say whether it was wrong or fine.",
+  no_such_class: "This repository has no policy of that name.",
+  pr_and_reason_required: "Give the pull request and why.",
+  pr_required: "Give the pull request.",
+  records_unavailable: "The promotions and exceptions cannot be read right now. Retry.",
+  snapshot: "The policies cannot be read right now. Retry.",
+  self_approval: "Someone else must decide an exception you asked for.",
+
+  // Any write from this page.
+  bad_json: "The broker could not read the request. Reload the page, then retry.",
+  cross_origin: "The request did not come from this site. Reload the page, then retry.",
+  human_only: "Only a person signed in here may do this.",
+  unsupported_media_type: "The broker could not read the request. Reload the page, then retry.",
+  web_only: "This is done from this site only.",
+  link_unverified: "Your GitHub link could not be checked right now. Retry.",
+  on_behalf_of_is_sponsored_only: "Only a chat app acts for someone else.",
+
+  // A policy's last decision, when nothing held it.
+  armed: "nothing held it",
+  clean: "nothing held it",
+
+  // Approval rules, cluster access, stages and routines.
+  bad_predicate: "A field of the rule is not valid. Check them, then retry.",
+  bad_status: "Unknown status filter.",
+  export_failed: "The export could not be written. Retry.",
+  grant_state: "The rule changed. Reload, then retry.",
+  grants_unavailable: "Approval rules cannot be read right now. Retry.",
+  no_grant: "No such rule, or you may not read it.",
+  capabilities_unavailable: "Cluster access cannot be read right now. Retry.",
+  bad_last: "Give how many pull requests to try, as a number.",
+  dry_run_unavailable: "The trial cannot run right now. Retry.",
+  repository_required: "Choose a repository.",
+  stages_unavailable: "The workflows cannot be read right now. Retry.",
+  workflow_required: "Choose a workflow.",
+  bad_repository: "That is not a repository name.",
+  bad_routine: "That is not a routine name.",
+  bad_window: "The digest covers 1 to 30 days.",
+  routines_unavailable: "Routines cannot be read right now. Retry.",
+
+  // Why a workflow asked for was not applied.
+  catalogue_unavailable: "The list of workflows could not be read.",
+  class_no_profiles: "The policy it ran under took no workflow.",
+  class_profile_fixed: "The policy it ran under fixed the workflow.",
+  profile_conflict: "Two labels ask for different workflows. Keep one.",
+  profile_internal: "The factory keeps that workflow for its own use.",
+  profile_no_tests_paths: "That workflow needs to know where the repository's tests are.",
+  profile_not_allowed: "The policy it ran under did not allow that workflow.",
+  profile_not_offered: "This repository does not offer that workflow.",
+  profile_unknown: "The factory has no workflow of that name.",
+
+  // A coordination: the repository checks, the plan, the parent.
+  repository_not_allowed: "This factory does not work in that repository.",
+  repository_not_owned: "This factory does not work in that repository.",
+  repository_permission: "You need write access to the repository.",
+  private_repository_unsupported: "A family cannot hold a private repository.",
+  app_unavailable: "The factory's GitHub App cannot reach the repository. Check its installation.",
+  class_not_allowed: "The repository no longer has the policy the plan names. Revise the plan.",
+  policy_changed: "The repository's policy changed since the plan was made. Revise the plan.",
+  coordination_off: "This factory does not run coordinations.",
+  coordination_unavailable: "The factory could not be reached. Retry.",
+  coordination_parent_conflict: "Another plan is already filed for this task.",
+  coordination_not_found: "The factory has no plan for this task.",
+  coordination_parent_terminal: "This task has ended.",
+  coordination_prerequisites: "A task this one waits for has not finished.",
+  coordination_not_executing: "The plan is not running.",
+  planning_budget_exhausted: "The budget for planning is spent.",
+  artifact_unverified: "What an earlier task produced could not be checked.",
+  recovery_not_proposed: "The next step changed. The page shows the new one.",
+  plan_revision_required: "This needs a new version of the plan, and your confirmation of it.",
+  integration_stale: "A pull request moved since it was tested with the others. Test them again.",
+  integration_manifest_invalid: "The list of pull requests to test together is not valid.",
+  invalid_plan: "The plan is not valid. Revise it.",
+  invalid_dependency: "A task of the plan depends on one that is not in it.",
+  incomplete_plan: "The plan misses something. Revise it.",
+  policy_unresolved: "The policy a task runs under could not be read. Retry.",
+  unknown_class: "The plan names a policy the repository does not have.",
+  policy_mismatch: "The plan was made under another policy. Revise it.",
+  roles_mismatch: "The plan asks for agents its policy does not use. Revise it.",
+  allocation_below_run: "A task's budget does not cover one run. Raise it.",
+  allocation_above_ceiling: "A task's budget is above what the policy allows.",
+  allocation_below_spend: "A task has already spent more than its new budget.",
+  budget_overflow: "The budgets of the plan add up to more than can be counted.",
+  budget_exceeded: "The tasks' budgets add up to more than the plan's.",
+  stale_plan: "The plan changed since you read it. Read the new version, then confirm.",
+  plan_version: "The plan changed since you read it. Read the new version, then confirm.",
+  primary_requires_new_parent: "Changing the main repository needs a new task.",
+  invalid_confirmation: "What you confirmed does not match the plan. Reload, then confirm again.",
+  planning_cost_unverified: "What planning cost could not be checked. Retry.",
+  integration_runs_exhausted: "The tests of the pull requests together ran as often as the plan allows.",
+  cross_repository_lineage: "A task of the family works in another repository than planned.",
+  coordination_lineage: "A task does not belong to this plan.",
+  coordination_parent_missing: "The task that holds the plan is gone.",
+  coordination_scope_changed: "A task's scope changed since you confirmed it.",
+
+  // A coordination's one proposed next step.
+  authorize_child: "Give the task its access back.",
+  increase_budget: "Raise the budget in a new version of the plan.",
+  rerun_integration: "Test the pull requests together again.",
+  resume_child: "Let the task go on.",
+  retry_child: "Run the failed task again.",
+  retry_dependent: "Run the task that waited again.",
+  retry_integration: "Try the tests together again.",
+  retry_producer: "Run the task the others wait for again.",
+  revise_plan: "Write a new version of the plan.",
+};
+
+// The model provider's errors, by the exception the harness names. The raw text folds beside it.
+const PROVIDER: [RegExp, string][] = [
+  [/RateLimit/, "The model provider refused a call: too many requests"],
+  [/Authentication|PermissionDenied/, "The model provider refused the key"],
+  [/ContextWindow/, "The conversation outgrew what the model can read"],
+  [/ContentPolicy/, "The model provider refused the content"],
+  [/Timeout/, "The model provider did not answer in time"],
+  [/ServiceUnavailable|InternalServer|APIConnection|APIError|BadGateway/, "The model provider failed"],
+  [/BadRequest|NotFound|UnprocessableEntity/, "The model provider could not use the request"],
+];
+
+export const providerText = (code: string): string =>
+  PROVIDER.find(([re]) => re.test(code))?.[1] ?? "The agent's harness reported an error";
diff --git a/web/src/rooms-table.ts b/web/src/rooms-table.ts
index de7b2302..40b6569d 100644
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -3,6 +3,7 @@
 // The rooms table: one row of GET /api/rooms as data, its order and search, and its cells. The
 // Rooms list (view.ts) renders it, and view.ts re-exports the names it exported before the move.
 
+import { reasonText } from "./reasons";
 import { plural, timeEl } from "./format";
 import { statusIcon } from "./icons";
 import { needType, needTypeRank } from "./needs";
@@ -30,7 +31,7 @@ export interface RoomRow {
 function familyLine(c: NonNullable<RoomRow["coordination"]>): string {
   let s = `family v${c.planVersion}: ${c.children.map((ch) => [ch.id, ch.phase].filter(Boolean).join(" ")).join(", ")}`;
   if (c.restrictedChildren > 0) s += ` (+${c.restrictedChildren} restricted)`;
-  if (c.recoveryCode) s += `, recovery ${c.recoveryCode}`;
+  if (c.recoveryCode) s += `. Next: ${reasonText(c.recoveryCode)}`;
   return s;
 }
 
diff --git a/web/src/routine-detail.ts b/web/src/routine-detail.ts
index 059ebcdc..37f7fdb0 100644
--- a/web/src/routine-detail.ts
+++ b/web/src/routine-detail.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { reasonText } from "./reasons";
 import { statePill, toneOf } from "./badges";
 import { SignInRequired } from "./api";
 import { CRON_PRESETS, nextRuns, presetForCron } from "./cron-preview";
@@ -193,7 +194,7 @@ function renderRunRow(run: RoutineTaskRun, prevRun: RoutineTaskRun | undefined):
   const badge = statePill(outcomeLabels[outcomeCode] ?? outcomeCode, toneOf(outcomeCode));
   head.append(el("span", run.name, "routine-run-name"), badge);
   if (run.reason) {
-    head.append(el("span", run.reason, "routine-run-reason"));
+    head.append(el("span", reasonText(run.reason), "routine-run-reason"));
   }
   row.append(head);
 
diff --git a/web/src/routines.ts b/web/src/routines.ts
index b92bf213..5b66e5e6 100644
--- a/web/src/routines.ts
+++ b/web/src/routines.ts
@@ -228,7 +228,7 @@ export async function refusalCode(r: Response): Promise<string> {
 }
 
 const routineReasons: Record<string, string> = {
-  mode_requires_phase2: "Selected mode is not enabled on this factory (mode_requires_phase2).",
+  mode_requires_phase2: "Selected mode is not enabled on this factory.",
   mode_widening: "Requested mode cannot widen the routine's configured mode.",
   invalid_mode: "Invalid run mode.",
   bad_idempotency_key: "Invalid idempotency key.",
diff --git a/web/src/settings-api.ts b/web/src/settings-api.ts
index 1747ada8..e645e2cc 100644
--- a/web/src/settings-api.ts
+++ b/web/src/settings-api.ts
@@ -4,6 +4,7 @@
 // a class's evidence in one line. Kept apart from settings.ts so a card can use them without
 // importing the page that draws it.
 
+import { reasonText } from "./reasons";
 import { api } from "./api";
 import { plural } from "./format";
 import { blockerLine } from "./promote-blockers";
@@ -32,31 +33,10 @@ async function refusal(r: Response): Promise<Refusal> {
   return new Refusal(`HTTP ${r.status}`);
 }
 
-const reasons: Record<string, string> = {
-  not_a_maintainer: "Only a maintainer of the repository (write on GitHub) may do this.",
-  not_an_operator: "Only a platform operator may decide an exception.",
-  not_eligible: "Fewer agreed decisions than the minimum since the last wrong call, or no passed drill: the lines under the policy say what to do next.",
-  not_promotable: "The class is neither a shadow class nor a demoted one of the repository's own policy file, or is not served from a Repository.",
-  promotion_open: "The policy already has an open promotion. Merge or close it first.",
-  // The factory's promotion refusals the broker forwards (RP5, RP12, RP13), as the reference's refusal table says them.
-  policy_moving: "The factory has not read the latest policy file yet. Try again after its next read, within five minutes.",
-  no_write_connection: "The factory has no connection that can write to this repository, so it cannot open the promotion pull request. Connect a merger App and set its login (merge.mergerLogin), or connect the factory App.",
-  promotion_superseded: "Another request or the factory moved this promotion on while it was opening, or its pull request was closed or pushed to. Read the policy's promotion with maku policy explain, then promote again once none is open.",
-  promotion_branch_exists: "A promotion branch for this policy is left on the repository. Delete it, then promote again.",
-  no_repository_object: "This repository has no Repository object to record the promotion on. Serve the repository from a Repository.",
-  requester_too_long: "Your principal is longer than the 64 characters a promotion records. Promote from an account with a shorter principal.",
-  promotion_unavailable: "The factory could not be reached, or refused for a reason that is not about the promotion. Retry later; if it persists, check the factory's logs and its connection to the broker.",
-  exception_unusable: "The exception is not an approved, unexpired one of this class.",
-  minimum_not_below: "An exception's minimum is below the configured one, and at least 1.",
-  justification_length: "A justification is 20 to 2,000 characters.",
-  already_moved: "That record has already moved.",
-  evidence_unavailable: "The evidence could not be read from GitHub. Retry.",
-  evidence_pending: "The evidence is still being read from GitHub. Wait for it, then retry.",
-  not_found: "Not found, or not readable with your GitHub access.",
-};
-
+// explain is a refused read or act in words. A status with no code says so, and what to do.
 export function explain(code: string): string {
-  return reasons[code] ?? `Refused: ${code}`;
+  if (/^HTTP \d+$/.test(code)) return `The broker did not answer as expected (${code}). Retry.`;
+  return /^[A-Za-z][\w-]*$/.test(code) ? reasonText(code) : code; // a sentence already: a failed fetch's
 }
 
 // explainRefusal is a refused call in words: a not_eligible that names its blockers says each one
diff --git a/web/src/settings.ts b/web/src/settings.ts
index 59dd9541..f34beff9 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -16,7 +16,7 @@ import { describeGuardrails, modeMeaning } from "./policy-describe";
 import { grouped, plural } from "./format";
 import { filterField } from "./filter";
 import { decisionCounts, recentDecisions, type Recent } from "./decisions";
-import { REASONS } from "./reasons";
+import { reasonText } from "./reasons";
 import { modeBadge, type StateTone, statePill, toneOf } from "./badges";
 import { mountBrand } from "./brand";
 import { fetchInstall, type InstallBrokerEnv, type InstallFactoryEnv, type InstallInfo } from "./install-banner";
@@ -312,8 +312,8 @@ export { READING } from "./class-card";
 // evidenceAge is when the shown evidence was read, as a sentence, and why it is older when the
 // newest read failed.
 export function evidenceAge(r: Report, now: number = Date.now()): (string | Node)[] {
-  if (!r.evidenceAt) return [r.evidenceError ? `${READING} (the last read failed: ${r.evidenceError.replaceAll("_", " ")})` : READING];
-  return ["Evidence read ", timeText(r.evidenceAt, now), (r.evidenceError ? ` (the newest read failed: ${r.evidenceError.replaceAll("_", " ")})` : "") + "."];
+  if (!r.evidenceAt) return [r.evidenceError ? `${READING} (the last read failed: ${evidenceErrorText(r.evidenceError)})` : READING];
+  return ["Evidence read ", timeText(r.evidenceAt, now), (r.evidenceError ? ` (the newest read failed: ${evidenceErrorText(r.evidenceError)})` : "") + "."];
 }
 
 // poll is how often, and how many times, a page with pending evidence asks again; a test shortens it.
@@ -430,8 +430,17 @@ const INSTALL_NOTICE_LABELS: Record<string, string> = {
   substrate_s3_shared_snapshot_role: "Substrate S3 shared snapshot role",
 };
 
+// Why GitHub's evidence could not be read, as internal/factory/evidence names it.
+const EVIDENCE_ERRORS: Record<string, string> = {
+  rate_limited: "GitHub refused more reads for now",
+  deadline_exceeded: "GitHub took too long to answer",
+  cancelled: "the read was stopped",
+  unreadable: "GitHub's answer could not be read",
+};
+const evidenceErrorText = (code: string): string => EVIDENCE_ERRORS[code] ?? reasonText(code);
+
 function installNoticeLabel(code: string): string {
-  return INSTALL_NOTICE_LABELS[code] ?? code.replaceAll("_", " ");
+  return INSTALL_NOTICE_LABELS[code] ?? reasonText(code);
 }
 
 function authModeText(mode: string): string {
@@ -760,7 +769,7 @@ async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
         meta.push({ mode: "error", eligible: false, search: r });
         continue;
       }
-      if (page.report.evidenceError) errors.push(el("p", `${r}: the last evidence read failed: ${page.report.evidenceError.replaceAll("_", " ")}.`, "evidence-error"));
+      if (page.report.evidenceError) errors.push(el("p", `${r}: the last evidence read failed: ${evidenceErrorText(page.report.evidenceError)}`, "evidence-error"));
       for (const c of page.report.classes) {
         const e = c.evidence;
         const refused = refusedBinding(page.report, c.class);
@@ -1041,7 +1050,7 @@ function verdictSummary(d: Decision): { label: string; tone: StateTone; reason:
     tone = "muted";
   }
   const reason = d.reason && d.reason !== "clean" && d.reason !== "armed"
-    ? (REASONS[d.reason]?.long ?? d.reason.replaceAll("_", " "))
+    ? reasonText(d.reason)
     : "";
   return { label, tone, reason };
 }
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
bash hack/docs.sh && git status --short web/src/reasons.ts
(cd web && npx vitest run test/chat.test.ts test/class-card.test.ts test/controls.test.ts test/coordination.test.ts test/profile.test.ts test/promote-blockers.test.ts test/refusals.test.ts test/routines.test.ts test/settings.test.ts test/view.test.ts)
go test ./internal/summary/ -count=1
```

Expected:

```text
Tests 365 passed (365)
ok github.com/Smana/maku/internal/summary
```

`hack/docs.sh` runs the generator. `git status` must show no change to `reasons.ts` beyond this task's own: commit, run it again, and the tree stays clean.

- [ ] **Step 5: Commit**

```bash
git add hack/gen-reasons.go internal/summary/needs.go internal/summary/needs_test.go web/DESIGN.md web/src/app.css web/src/approval-memory.ts web/src/backtest.ts web/src/chat.ts web/src/class-card.ts web/src/controls.ts web/src/coordination.ts web/src/decisions.ts web/src/profile.ts web/src/promote-blockers.ts web/src/reasons.ts web/src/refusals.ts web/src/rooms-table.ts web/src/routine-detail.ts web/src/routines.ts web/src/settings-api.ts web/src/settings.ts web/test/chat.test.ts web/test/class-card.test.ts web/test/controls.test.ts web/test/coordination.test.ts web/test/profile.test.ts web/test/promote-blockers.test.ts web/test/refusals.test.ts web/test/routines.test.ts web/test/settings.test.ts web/test/view.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): give every code words, and say so when one has none"
```

### Task 9: One word for one thing

**Requirement:** S18. The same thing was a "class" and a "policy", a "grant" and a "rule". "Pause" stopped a routine on one page and a refresh on another.

Wire names, URLs and CSS classes keep their names. Only what a reader sees changes.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/approval-memory.ts`
- Modify: `web/src/autorefresh.ts`
- Modify: `web/src/chat.ts`
- Modify: `web/src/class-card.ts`
- Modify: `web/src/policy-describe.ts`
- Modify: `web/src/refusals.ts`
- Modify: `web/src/routine-editor.ts`
- Modify: `web/src/settings.ts`
- Test: `web/test/approval-memory.test.ts`
- Test: `web/test/autorefresh.test.ts`
- Test: `web/test/class-card.test.ts`
- Test: `web/test/policy-describe.test.ts`
- Test: `web/test/settings.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: The glossary in `web/DESIGN.md`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/approval-memory.test.ts b/web/test/approval-memory.test.ts
index 0ca4f2bc..0db2bb19 100644
--- a/web/test/approval-memory.test.ts
+++ b/web/test/approval-memory.test.ts
@@ -65,7 +65,7 @@ describe("approval memory", () => {
     await flush();
     expect(root.querySelector("h1")).toBeNull();
     const search = root.querySelector<HTMLInputElement>('input[name="q"]')!;
-    expect(search.getAttribute("aria-label")).toBe("Search grants");
+    expect(search.getAttribute("aria-label")).toBe("Search rules");
     expect(search.spellcheck).toBe(false);
     expect(search.autocomplete).toBe("off");
     expect(root.querySelector('select[name="status"]')?.getAttribute("aria-label")).toBe("Filter by status");
@@ -114,7 +114,7 @@ describe("approval memory", () => {
     const down = document.createElement("div");
     mountApprovalMemory(down, fake({ "/api/approval-memory/grants": { status: 503, body: {} } }));
     await flush();
-    expect(down.querySelector(".grants-note")!.textContent).toBe("The grants are unavailable: 503.");
+    expect(down.querySelector(".grants-note")!.textContent).toBe("The rules are unavailable: 503.");
   });
   it("splits a grant's audit into its usage and its outcome", () => {
     const box = history({ grant, outside: [], events: [
diff --git a/web/test/autorefresh.test.ts b/web/test/autorefresh.test.ts
index 9fdcc899..73b3c853 100644
--- a/web/test/autorefresh.test.ts
+++ b/web/test/autorefresh.test.ts
@@ -122,18 +122,17 @@ describe("mountAutoRefresh", () => {
   });
   it("pauses and resumes, saying so on the button and in the status", async () => {
     const s = setup();
-    expect(s.pause.textContent).toBe("Pause");
+    expect(s.pause.textContent).toBe("Pause updates");
     expect(s.pause.querySelector("svg.icon-pause")).not.toBeNull();
     expect(s.pause.textContent).not.toMatch(/[▶⏸]/);
     s.pause.click();
-    expect(s.pause.getAttribute("aria-pressed")).toBe("true");
-    expect(s.pause.textContent).toBe("Resume");
+    expect(s.pause.hasAttribute("aria-pressed")).toBe(false); // the label changes: a pressed state would say it twice
+    expect(s.pause.textContent).toBe("Resume updates");
     expect(s.pause.querySelector("svg.icon-play")).not.toBeNull();
     expect(s.status.textContent).toMatch(/^Paused/);
     await s.advance(60_000);
     expect(s.calls()).toBe(0);
     s.pause.click(); // overdue: refreshes at once
-    expect(s.pause.getAttribute("aria-pressed")).toBe("false");
     expect(s.pause.querySelector("svg.icon-pause")).not.toBeNull();
     await s.advance(0);
     expect(s.calls()).toBe(1);
diff --git a/web/test/class-card.test.ts b/web/test/class-card.test.ts
index 7dd0c15a..c456e15c 100644
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -132,7 +132,7 @@ describe("a class card", () => {
     p.report.evidenceAt = "2026-11-10T00:00:00Z";
     delete p.report.classes[0].evidence;
     const c = classCard(p.report.classes[0], ctx(p));
-    expect(c.querySelector(".evidence-reading")?.textContent).toBe("Evidence for this class is still being read.");
+    expect(c.querySelector(".evidence-reading")?.textContent).toBe("Evidence for this policy is still being read.");
     expect([...c.querySelectorAll("button")].some((b) => b.textContent === "Promote to live")).toBe(false);
   });
   it("says nothing of promotions or exceptions the class does not have", () => {
@@ -222,7 +222,7 @@ describe("a class card", () => {
     const p = page();
     p.report.classes[0] = { class: "docs", source: "central", mode: "shadow", unproposed: "not_in_repository_policy", evidence: ev() };
     expect(classCard(p.report.classes[0], ctx(p)).querySelector(".class-actions")?.textContent)
-      .toBe("Not promotable here: the class is not declared in the repository's policy file.");
+      .toBe("Not promotable here: the policy is not declared in the repository's policy file.");
   });
   it("says a demoted class runs in shadow because an edit relaxed it, and offers its promotion when eligible", () => {
     const p = page();
diff --git a/web/test/policy-describe.test.ts b/web/test/policy-describe.test.ts
index 8d19b0e0..32687c85 100644
--- a/web/test/policy-describe.test.ts
+++ b/web/test/policy-describe.test.ts
@@ -6,9 +6,9 @@ import { describeGuardrails, joinOr, modeMeaning } from "../src/policy-describe"
 describe("the guardrails and modes", () => {
   it("writes the guardrails as sentences, never as JSON", () => {
     expect(describeGuardrails({ protectedFiles: ["^\\.github/"], mandatoryChecks: ["lint"], maxPatchFiles: 20, maxModifiedLines: 400, maxPerDay: 5 })).toEqual([
-      "Every class refuses a pull request that touches ^\\.github/.",
-      "Every class also needs the check “lint”.",
-      "No class may allow more than 20 files, 400 lines or 5 merges a day.",
+      "Every policy refuses a pull request that touches ^\\.github/.",
+      "Every policy also needs the check “lint”.",
+      "No policy may allow more than 20 files, 400 lines or 5 merges a day.",
     ]);
     expect(describeGuardrails({})).toEqual(["The factory sets no guardrail beyond its base checks."]);
   });
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
index 32fe7a94..0193a322 100644
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -110,7 +110,7 @@ describe("evidence", () => {
   });
   it.each<[string, RegExp]>([
     ["not_eligible", /minimum.*lines under the policy/],
-    ["not_promotable", /neither a shadow class nor a demoted one/],
+    ["not_promotable", /neither in shadow nor a demoted one/],
     ["policy_moving", /within five minutes/],
     ["no_write_connection", /merge\.mergerLogin.*factory App/],
     ["promotion_open", /open promotion.*Merge or close it/],
@@ -427,7 +427,7 @@ describe("the system, index and evidence pages", () => {
     await mountSettings(app, "/settings/evidence", two());
     const t = app.querySelector("table.evidence-table")!;
     expect([...t.querySelectorAll("tbody tr")[0].children].map((td) => td.getAttribute("data-label")))
-      .toEqual(["Repository", "Class", "Mode", "Track record", "Blocks promotion"]);
+      .toEqual(["Repository", "Policy", "Mode", "Track record", "Blocks promotion"]);
     const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
     const phone = css.slice(css.indexOf("@media (max-width: 720px) {\n  .settings .editor-field"));
     expect(phone).toMatch(/\.settings \.evidence-table td\[data-label\]::before/);
@@ -491,7 +491,7 @@ describe("the system, index and evidence pages", () => {
     expect([...app.querySelectorAll("table.evidence-table .mode-badge")].map((b) => b.textContent)).toEqual(["Shadow", "Live"]);
     expect(app.querySelector("details.ladder-legend summary")?.textContent).toBe("How confidence is calculated");
     expect(app.textContent).toContain(LADDER_LEGEND);
-    expect([...app.querySelectorAll("thead th")].map((h) => h.textContent)).toEqual(["Repository", "Class", "Mode", "Track record", "Blocks promotion"]);
+    expect([...app.querySelectorAll("thead th")].map((h) => h.textContent)).toEqual(["Repository", "Policy", "Mode", "Track record", "Blocks promotion"]);
     expect(app.textContent).not.toMatch(/Widening|Eligibility|immature|bound /);
     expect(app.querySelectorAll(".ladder-legend")).toHaveLength(1);
 
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/approval-memory.test.ts test/autorefresh.test.ts test/class-card.test.ts test/policy-describe.test.ts test/settings.test.ts)
```

Expected:

```text
FAIL  test/approval-memory.test.ts > approval memory > renders each grant as text, with its actions, and revokes on inline two-step confirmation
FAIL  test/approval-memory.test.ts > approval memory > says a list may be short when access could not be verified, and says a refusal
FAIL  test/autorefresh.test.ts > mountAutoRefresh > pauses and resumes, saying so on the button and in the status
FAIL  test/class-card.test.ts > a class card > says a class added since the last read is still being read
FAIL  test/class-card.test.ts > a class card > says why a shadow class of a repository file cannot be proposed, in words
... and 4 more
Tests 9 failed | 134 passed (143)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index c481bee7..1924cde2 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -530,6 +530,18 @@ provider's error is a sentence, with its own text folded under "What it said".
 `outLink` (`web/src/links.ts`): a new tab, `↗` after the label, "(opens in a new tab)" in its name. A URL
 that is not https stays text.
 
+### Words
+One word for one thing, whatever the wire calls it:
+
+| Say | For | Not |
+|---|---|---|
+| policy | a repository's merge policy (`class` on the wire) | class |
+| rule | an approval saved for the same files (`grant`) | grant |
+| Pause updates | stopping a page's own refresh | Pause |
+| Pause | stopping a routine | |
+| workflow | the agents a task runs (`profile`) | profile |
+| maintainer | who may write to the repository on GitHub | admin |
+
 ### Names
 A person is `personName` (`web/src/person.ts`): "you", else `@login`, else the first four characters of the
 id. The kind a principal starts with (`human:`) is never shown; the whole id is the title, and sits beside
diff --git a/web/src/approval-memory.ts b/web/src/approval-memory.ts
index 7d315b8b..638110e9 100644
--- a/web/src/approval-memory.ts
+++ b/web/src/approval-memory.ts
@@ -53,14 +53,14 @@ export function actionsFor(status: string): string[] {
 
 const grantErrorMessages: Record<string, string> = {
   repository_permission: "Only a maintainer with write access to this repository may do this.",
-  grant_state: "This grant has changed or its current status does not allow that action. Reload and try again.",
-  not_found: "Grant not found, or not readable with your GitHub access.",
-  no_grant: "Grant not found, or not readable with your GitHub access.",
-  bad_predicate: "Check the rule fields: repository, class, pull request, policy hash, caught files, and lifetime (1\u2013365 days) must be valid.",
+  grant_state: "This rule has changed or its current status does not allow that action. Reload and try again.",
+  not_found: "Rule not found, or not readable with your GitHub access.",
+  no_grant: "Rule not found, or not readable with your GitHub access.",
+  bad_predicate: "Check the rule fields: repository, policy, pull request, policy hash, caught files, and lifetime (1\u2013365 days) must be valid.",
   bad_json: "The request could not be read. Check the form fields and try again.",
   bad_status: "Unknown status filter.",
   access_unverified: "GitHub could not verify your repository access right now. Retry.",
-  grants_unavailable: "Approval grants are unavailable right now. Retry.",
+  grants_unavailable: "Approval rules are unavailable right now. Retry.",
   web_only: "This action is only allowed from a signed-in web session.",
   cross_origin: "Request origin did not match this server.",
   no_action: "That action is not supported.",
@@ -80,7 +80,7 @@ export async function fetchGrants(q: string, status: string, get: typeof fetch =
   if (status) p.set("status", status);
   const qs = p.toString();
   const r = await api(`/api/approval-memory/grants${qs ? `?${qs}` : ""}`, {}, get);
-  if (!r.ok) throw new Error(`The grants are unavailable: ${r.status}.`);
+  if (!r.ok) throw new Error(`The rules are unavailable: ${r.status}.`);
   const body = (await r.json()) as GrantList;
   return { grants: Array.isArray(body.grants) ? body.grants : [], unverified: body.unverified === true };
 }
@@ -151,7 +151,7 @@ export const outcomeEvents = ["suspended", "reconfirmed", "renewed", "expired",
 // fetchGrant reads one grant with its audit.
 export async function fetchGrant(id: string, get: typeof fetch = fetch): Promise<GrantDetail> {
   const r = await api(`/api/approval-memory/grants/${encodeURIComponent(id)}`, {}, get);
-  if (!r.ok) throw new Error(`The grant's history is unavailable: ${r.status}.`);
+  if (!r.ok) throw new Error(`The rule's history is unavailable: ${r.status}.`);
   const d = (await r.json()) as GrantDetail;
   return { grant: d.grant, events: Array.isArray(d.events) ? d.events : [], outside: Array.isArray(d.outside) ? d.outside : [] };
 }
@@ -395,20 +395,20 @@ function mountRule(root: HTMLElement, get: typeof fetch, saved: () => Promise<vo
     preview.click();
   };
   const fields = el("div", { className: "rule-form" });
-  fields.append(field("Repository", repository), field("Class", klass), field("Pull request", pr), field("Policy", policy),
+  fields.append(field("Repository", repository), field("Policy name", klass), field("Pull request", pr), field("Policy", policy),
     field("Caught files", files), field("Diff shape", shape), field("Lifetime (days)", days));
   const actions = el("div", { className: "grant-actions" });
   actions.append(preview, create);
   form.append(fields, actions);
   root.append(el("h2", { textContent: "Merge and create rule" }),
-    el("p", { textContent: "For a pull request a live class sent to approval: save its approval as a rule for the same files. Each file becomes an exact pattern; preview it before saving." }),
+    el("p", { textContent: "For a pull request a live policy sent to approval: save its approval as a rule for the same files. Each file becomes an exact pattern; preview it before saving." }),
     form, out);
 }
 
 // mountApprovalMemory renders the page into root and reads the list once; every action reads it again.
 export function mountApprovalMemory(root: HTMLElement, get: typeof fetch = fetch): { refresh(): Promise<void> } {
-  const search = el("input", { type: "search", placeholder: "Search grants", name: "q", spellcheck: false, autocomplete: "off" });
-  search.setAttribute("aria-label", "Search grants");
+  const search = el("input", { type: "search", placeholder: "Search rules", name: "q", spellcheck: false, autocomplete: "off" });
+  search.setAttribute("aria-label", "Search rules");
   const status = el("select", { name: "status" });
   status.setAttribute("aria-label", "Filter by status");
   status.append(el("option", { value: "", textContent: "any status" }), ...statuses.map((s) => el("option", { value: s, textContent: s })));
@@ -420,7 +420,7 @@ export function mountApprovalMemory(root: HTMLElement, get: typeof fetch = fetch
   const rule = el("section", { className: "rule" });
   root.classList.add("approval-memory");
   root.replaceChildren(
-    el("p", { textContent: "Saved grants let a live class merge inside its approval subset. Each matches its exact predicate only; the base gate, the class's conditions, its deny rules, the breaker and the caps still apply." }),
+    el("p", { textContent: "Saved rules let a live policy merge inside its approval subset. Each matches its exact predicate only; the base gate, the policy's conditions, its deny rules, the breaker and the caps still apply." }),
     el("div", { className: "grants-filter" }), note, list, rule);
   root.querySelector(".grants-filter")!.append(search, status, exportLink);
 
@@ -445,8 +445,8 @@ export function mountApprovalMemory(root: HTMLElement, get: typeof fetch = fetch
       if (reqSeq !== seq) return;
       list.replaceChildren(...l.grants.map((g) => row(g, act, get)));
       note.textContent = l.unverified
-        ? "Some repositories' access could not be verified: their grants are not listed. Retry."
-        : l.grants.length ? "" : "No grant matches.";
+        ? "Some repositories' access could not be verified: their rules are not listed. Retry."
+        : l.grants.length ? "" : "No rule matches.";
     } catch (e) {
       if (reqSeq !== seq) return;
       note.textContent = explainGrantError((e as Error).message);
diff --git a/web/src/autorefresh.ts b/web/src/autorefresh.ts
index 3c70c6ea..28c24562 100644
--- a/web/src/autorefresh.ts
+++ b/web/src/autorefresh.ts
@@ -94,10 +94,9 @@ export function mountAutoRefresh(host: HTMLElement, refresh: () => Promise<boole
     if (lastPaused !== paused) {
       lastPaused = paused;
       const label = document.createElement("span");
-      label.textContent = paused ? "Resume" : "Pause";
+      label.textContent = paused ? "Resume updates" : "Pause updates";
       pause.replaceChildren(icon(paused ? "play" : "pause"), label);
     }
-    pause.setAttribute("aria-pressed", String(paused));
     const at = updated ? time(updated) : "";
     const lead = paused ? "Paused" : failed ? "Refresh failed" : "";
     status.textContent = lead && at ? `${lead} · updated ${at}` : lead || (at ? `Updated ${at}` : "");
diff --git a/web/src/chat.ts b/web/src/chat.ts
index 5d60fb65..43fc7362 100644
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -78,7 +78,7 @@ export function rememberAction(ev: RoomEvent, roomID: string, ctx?: RememberCont
     textLabel.append(textInput);
 
     const classLabel = el("label", "remember-field");
-    classLabel.append(el("span", "", "Class"));
+    classLabel.append(el("span", "", "Policy"));
     const classInput = document.createElement("input");
     classInput.type = "text";
     classInput.name = "class";
@@ -360,7 +360,7 @@ function toolRow(c: Call): HTMLElement {
     body.append(el("div", "t-sec", "waiting for the result…"));
   }
   const meta = [`callId ${c.callId}`];
-  if (c.call?.payload?.class) meta.push(`class ${c.call.payload.class}`);
+  if (c.call?.payload?.class) meta.push(`policy ${c.call.payload.class}`);
   if (c.call?.payload?.risk) meta.push(`risk ${c.call.payload.risk}`);
   body.append(el("div", "t-meta", meta.join(" · ")));
   for (const e of [c.call, c.result, ...c.decisions]) {
diff --git a/web/src/class-card.ts b/web/src/class-card.ts
index 12ad7b0d..66a8c0a9 100644
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -34,9 +34,9 @@ function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?:
 
 // The factory's unproposed codes, in words; an unknown code is shown with spaces.
 const unproposedWords: Record<string, string> = {
-  not_shadow: "the class is not in shadow",
+  not_shadow: "the policy is not in shadow",
   unchecked: "nothing checks what its changes mean: require a plan and tests, or a diffShape, or keep every path to .md, .mdx, .adoc or .rst",
-  not_in_repository_policy: "the class is not declared in the repository's policy file",
+  not_in_repository_policy: "the policy is not declared in the repository's policy file",
   lift_refused: "maku cannot annotate this policy's mode line safely; restore the version last served live in the file instead",
   // The factory's lift_refused, on a policy with no version to restore: neverLive below.
   lift_refused_never_live: "maku cannot annotate this policy's mode line safely; set it back to mode: shadow in the file, then promote it",
@@ -280,7 +280,7 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
     act.textContent = `Not promotable here: ${words(c.unproposed === "lift_refused" && neverLive ? "lift_refused_never_live" : c.unproposed)}.`;
   };
   if (!e) {
-    if (r.evidenceAt) card.append(el("p", "Evidence for this class is still being read.", "evidence-reading"));
+    if (r.evidenceAt) card.append(el("p", "Evidence for this policy is still being read.", "evidence-reading"));
     notPromotable();
   } else if (c.mode === "live") {
     card.append(el("p", progressWords(c), "evidence-live"), certainty(e));
diff --git a/web/src/policy-describe.ts b/web/src/policy-describe.ts
index b83c2dbf..89f8988b 100644
--- a/web/src/policy-describe.ts
+++ b/web/src/policy-describe.ts
@@ -14,11 +14,11 @@ const pos = (v: unknown): v is number => typeof v === "number" && Number.isFinit
 export function describeGuardrails(g: Record<string, unknown>): string[] {
   const out: string[] = [];
   const list = (k: string) => (Array.isArray(g[k]) ? (g[k] as string[]) : []);
-  if (list("protectedFiles").length) out.push(`Every class refuses a pull request that touches ${joinOr(list("protectedFiles"))}.`);
-  if (list("mandatoryChecks").length) out.push(`Every class also needs the check${list("mandatoryChecks").length > 1 ? "s" : ""} ${joinOr(quoted(list("mandatoryChecks")), "and")}.`);
+  if (list("protectedFiles").length) out.push(`Every policy refuses a pull request that touches ${joinOr(list("protectedFiles"))}.`);
+  if (list("mandatoryChecks").length) out.push(`Every policy also needs the check${list("mandatoryChecks").length > 1 ? "s" : ""} ${joinOr(quoted(list("mandatoryChecks")), "and")}.`);
   const caps = ([["maxPatchFiles", "files"], ["maxModifiedLines", "lines"], ["maxPerDay", "merges a day"]] as const)
     .filter(([k]) => pos(g[k])).map(([k, unit]) => `${g[k]} ${unit}`);
-  if (caps.length) out.push(`No class may allow more than ${joinOr(caps)}.`);
+  if (caps.length) out.push(`No policy may allow more than ${joinOr(caps)}.`);
   return out.length ? out : ["The factory sets no guardrail beyond its base checks."];
 }
 
diff --git a/web/src/refusals.ts b/web/src/refusals.ts
index 7e4d06ed..c549f0cd 100644
--- a/web/src/refusals.ts
+++ b/web/src/refusals.ts
@@ -40,7 +40,7 @@ export const REFUSALS: Record<string, string> = {
   not_a_maintainer: "Only a maintainer of the repository (write on GitHub) may do this.",
   not_an_operator: "Only a platform operator may decide an exception.",
   not_eligible: "Fewer agreed decisions than the minimum since the last wrong call, or no passed drill: the lines under the policy say what to do next.",
-  not_promotable: "The class is neither a shadow class nor a demoted one of the repository's own policy file, or is not served from a Repository.",
+  not_promotable: "The policy is neither in shadow nor a demoted one of the repository's own policy file, or is not served from a Repository.",
   promotion_open: "The policy already has an open promotion. Merge or close it first.",
   // The factory's promotion refusals the broker forwards (RP5, RP12, RP13), as the reference's refusal table says them.
   policy_moving: "The factory has not read the latest policy file yet. Try again after its next read, within five minutes.",
@@ -50,7 +50,7 @@ export const REFUSALS: Record<string, string> = {
   no_repository_object: "This repository has no Repository object to record the promotion on. Serve the repository from a Repository.",
   requester_too_long: "Your principal is longer than the 64 characters a promotion records. Promote from an account with a shorter principal.",
   promotion_unavailable: "The factory could not be reached, or refused for a reason that is not about the promotion. Retry later; if it persists, check the factory's logs and its connection to the broker.",
-  exception_unusable: "The exception is not an approved, unexpired one of this class.",
+  exception_unusable: "The exception is not an approved, unexpired one of this policy.",
   minimum_not_below: "An exception's minimum is below the configured one, and at least 1.",
   justification_length: "A justification is 20 to 2,000 characters.",
   already_moved: "That record has already moved.",
diff --git a/web/src/routine-editor.ts b/web/src/routine-editor.ts
index 22a51664..789571b8 100644
--- a/web/src/routine-editor.ts
+++ b/web/src/routine-editor.ts
@@ -183,7 +183,7 @@ const FILL_ONCE_LABELS: Record<FillOnceKey, { label: string; placeholder: string
   probeArtifact: { label: "Probe artifact", placeholder: "findings…" },
   probeFile: { label: "Probe findings file", placeholder: "findings.json…" },
   probeAuthor: { label: "Probe PR author", placeholder: "renovate[bot]…" },
-  oracleClass: { label: "Oracle merge policy class", placeholder: "docs-links…" },
+  oracleClass: { label: "Oracle merge policy", placeholder: "docs-links…" },
 };
 
 // The issues probe reads probeAuthor as an issue's author, not a pull request's.
diff --git a/web/src/settings.ts b/web/src/settings.ts
index f34beff9..7aea4b0e 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -639,7 +639,7 @@ async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
 // loadingCell is what a cell of a row whose evidence the factory is still reading holds.
 function loadingCell(): HTMLElement {
   const s = el("span", "reading GitHub\u2026", "reading");
-  s.title = "The factory is reading this class's pull requests from GitHub; the row fills in on its own.";
+  s.title = "The factory is reading this policy's pull requests from GitHub; the row fills in on its own.";
   return s;
 }
 
@@ -674,7 +674,7 @@ async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
   search.type = "search";
   search.id = `filter-ev-${Math.random().toString(36).slice(2, 8)}`;
   search.name = "q";
-  search.placeholder = "Filter by repository or class\u2026";
+  search.placeholder = "Filter by repository or policy\u2026";
   search.spellcheck = false;
   search.autocomplete = "off";
   const searchLabel = el("label", "Filter evidence");
@@ -734,7 +734,7 @@ async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
         applyFilter();
         search.focus();
       };
-      filterEmpty.append("No class matches the current filter. ", clear);
+      filterEmpty.append("No policy matches the current filter. ", clear);
     }
   };
 
@@ -813,7 +813,7 @@ async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
     }
     const legend = el("details", undefined, "ladder-legend");
     legend.append(el("summary", "How confidence is calculated"), el("p", LADDER_LEGEND));
-    const evTable = table(["Repository", "Class", "Mode", "Track record", "Blocks promotion"], rows, "evidence-table");
+    const evTable = table(["Repository", "Policy", "Mode", "Track record", "Blocks promotion"], rows, "evidence-table");
     [...evTable.tBodies[0].rows].forEach((tr, idx) => {
       tr.dataset.mode = meta[idx].mode;
       tr.dataset.eligible = String(meta[idx].eligible);
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/approval-memory.test.ts test/autorefresh.test.ts test/class-card.test.ts test/policy-describe.test.ts test/settings.test.ts)
```

Expected:

```text
Tests 143 passed (143)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/approval-memory.ts web/src/autorefresh.ts web/src/chat.ts web/src/class-card.ts web/src/policy-describe.ts web/src/refusals.ts web/src/routine-editor.ts web/src/settings.ts web/test/approval-memory.test.ts web/test/autorefresh.test.ts web/test/class-card.test.ts web/test/policy-describe.test.ts web/test/settings.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): use one word for one thing"
```

---

## PR 4: give every page the same frame and address

### Task 10: Loading, empty and failed, one way

**Requirement:** S11. A loading page was blank, and an unknown project showed no page.

`renderFetchError` moves here from `settings.ts`. Keep plan 1's words and focus handling in it.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/controls.ts`
- Modify: `web/src/lessons.ts`
- Modify: `web/src/policy-page.ts`
- Modify: `web/src/projects.ts`
- Modify: `web/src/routine-catalog.ts`
- Modify: `web/src/routine-detail.ts`
- Modify: `web/src/routine-editor.ts`
- Modify: `web/src/routines.ts`
- Modify: `web/src/settings.ts`
- Modify: `web/src/skills.ts`
- Create: `web/src/states.ts`
- Test: `web/test/one-form.test.ts`
- Test: `web/test/projects.test.ts`
- Create: `web/test/states.test.ts`

**Interfaces:**

- Consumes: Plan 1's Retry buttons.
- Produces: `states.ts`: `loadingSkeleton(label, rows?)` (`rows` is an optional addition), `renderFetchError(message, onRetry)`, `emptyState({ title, body, action? })`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/one-form.test.ts b/web/test/one-form.test.ts
index bb1053b2..56d90c65 100644
--- a/web/test/one-form.test.ts
+++ b/web/test/one-form.test.ts
@@ -13,6 +13,7 @@ const rules: [what: string, pattern: RegExp, home: string[]][] = [
   ["a clipboard write", /clipboard\??\.writeText/, ["copy.ts"]],
   ["a link out of the app", /target(: | = )"_blank"/, ["links.ts", "render.ts"]],
   ["a hand-made state or mode pill", /"(state-pill|mode-badge)"/, ["badges.ts", "class-card.ts", "settings.ts"]],
+  ["a hand-made skeleton", /"sk-msg"/, ["states.ts", "room.ts", "view.ts"]],
   ["a count that agrees by hand", /=== 1 \? ""|(const|function) plural\b/, ["format.ts"]],
 ];
 
diff --git a/web/test/projects.test.ts b/web/test/projects.test.ts
index d833a1d4..c63eba7a 100644
--- a/web/test/projects.test.ts
+++ b/web/test/projects.test.ts
@@ -265,15 +265,29 @@ describe("mountProject", () => {
     expect(empty.querySelector("table")).toBeNull();
   });
 
+  it("draws the page's shell before the project is read", async () => {
+    let answer = (_: Response) => {};
+    const get = ((url: string) => String(url).startsWith("/api/projects") ? new Promise<Response>((r) => { answer = r; })
+      : Promise.resolve(new Response("{}", { status: 200 }))) as unknown as typeof fetch;
+    const app = document.createElement("div");
+    const mounted = mountProject(app, "k3f7a2qz", get);
+    expect(app.querySelector(".breadcrumb a")?.getAttribute("href")).toBe("/projects");
+    expect(app.querySelector('main .skeleton[aria-label="Loading the project"]')).not.toBeNull();
+    answer(new Response(JSON.stringify(view()), { status: 200 }));
+    await mounted;
+    expect(app.querySelector("main .skeleton")).toBeNull();
+    expect(app.querySelector("h1")?.textContent).toBe("SSO for tenants");
+  });
+
   it("says a missing project, and asks nothing for an id that is none", async () => {
     const app = await page(() => new Response("no such project\n", { status: 404 }));
     expect(app.querySelector("h1")?.textContent).toBe("Project");
-    expect(app.querySelector(".project-empty")?.textContent).toMatch(/^No such project, or one you cannot read/);
-    expect(app.querySelector(".project-empty a")?.getAttribute("href")).toBe("/projects");
+    expect(app.querySelector(".empty-state h2")?.textContent).toBe("No such project");
+    expect(app.querySelector(".empty-state a")?.getAttribute("href")).toBe("/projects");
     const seen: string[] = [];
     const bad = document.createElement("div");
     await mountProject(bad, "NOPE", fake({}, seen));
-    expect(bad.querySelector(".project-empty")).not.toBeNull();
+    expect(bad.querySelector(".empty-state")).not.toBeNull();
     expect(seen.filter((u) => u.startsWith("/api/projects"))).toEqual([]);
   });
 
diff --git a/web/test/states.test.ts b/web/test/states.test.ts
new file mode 100644
index 00000000..b063a9c7
--- /dev/null
+++ b/web/test/states.test.ts
@@ -0,0 +1,23 @@
+import { expect, it, vi } from "vitest";
+import { emptyState, loadingSkeleton, renderFetchError } from "../src/states";
+
+it("names what is loading", () => {
+  const s = loadingSkeleton("Loading policies", 2);
+  expect([s.getAttribute("role"), s.getAttribute("aria-label"), s.children.length]).toEqual(["status", "Loading policies", 2]);
+});
+
+it("offers a real Retry button beside a failed read's message", () => {
+  const retry = vi.fn();
+  const e = renderFetchError("<b>no</b>", retry);
+  expect(e.querySelector('[role="alert"]')?.textContent).toBe("<b>no</b>");
+  e.querySelector<HTMLButtonElement>('button[data-act="retry"]')!.click();
+  expect(retry).toHaveBeenCalledOnce();
+});
+
+it("says what is missing and how to get one", () => {
+  const a = document.createElement("a");
+  a.textContent = "All projects";
+  const e = emptyState({ title: "No such project", body: "It does not exist, or you cannot read it.", action: a });
+  expect([...e.children].map((c) => c.textContent)).toEqual(["No such project", "It does not exist, or you cannot read it.", "All projects"]);
+  expect(emptyState({ title: "t", body: "b" }).children).toHaveLength(2);
+});
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/one-form.test.ts test/projects.test.ts test/states.test.ts)
```

Expected:

```text
FAIL  test/one-form.test.ts > one form for one thing > a hand-made skeleton
FAIL  test/projects.test.ts > mountProject > draws the page's shell before the project is read
FAIL  test/projects.test.ts > mountProject > says a missing project, and asks nothing for an id that is none
FAIL  test/states.test.ts  (its new import does not exist yet)
Tests 3 failed | 30 passed (33)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 1924cde2..986c256d 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -520,6 +520,10 @@ tick.
 `copyButton` (`web/src/copy.ts`): "Copied" for 2 s, only once the clipboard took the text, else "Copy
 failed: select the text". One polite live region says the same.
 
+### Loading, empty, failed
+The shell stays around each (`web/src/states.ts`): `loadingSkeleton` says what is loading; `emptyState`
+says what the thing is and how to get one; `renderFetchError` is the message beside a real Retry button.
+
 ### Reasons and refusals
 A code never reaches the reader alone: `reasonText` (`web/src/reasons.ts`, generated) says it, from the
 factory's table or from `refusals.ts`; one it has no words for reads "Something this page does not know
diff --git a/web/src/app.css b/web/src/app.css
index 34814d24..f78ee906 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2083,6 +2083,9 @@ a.mode-badge:hover { text-decoration: underline; }
 .routine-notice:empty { display: none; }
 .routine-notice[data-tone="bad"] { color: var(--destructive-text); }
 .routine-notice[data-tone="ok"] { color: var(--success-text); }
+.empty-state { display: grid; gap: 8px; justify-items: start; max-width: 64ch; padding: var(--space-4); border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card); }
+.empty-state > :is(h2, p) { margin: 0; }
+.empty-state > a { display: inline-flex; align-items: center; min-height: var(--hit); }
 .fetch-error { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; }
 .fetch-error .notice { margin: 0; color: var(--destructive-text); }
 .fetch-error button { min-height: var(--hit); }
diff --git a/web/src/controls.ts b/web/src/controls.ts
index 053d3458..0d111184 100644
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -136,15 +136,8 @@ export function labelled(text: string, field: HTMLElement, cls = "field"): HTMLL
   return l;
 }
 
-// renderFetchError is a failed load's message beside Retry: the one error idiom of the settings,
-// Routines and Learning pages. The message is the caller's, set as text.
-export function renderFetchError(message: string, onRetry: () => void): HTMLElement {
-  const box = el("div", { className: "fetch-error" });
-  const p = el("p", { className: "notice", textContent: message });
-  p.setAttribute("role", "alert");
-  box.append(p, button("Retry", "retry", onRetry));
-  return box;
-}
+// renderFetchError lives in states.ts; re-exported until its last importer moves.
+export { renderFetchError } from "./states";
 
 // A confirm button's span, with disarm: whoever hides it puts the ask back.
 export type Confirm = HTMLSpanElement & { disarm(): void };
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index 60b37ee0..19a70119 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -24,6 +24,7 @@ import { outLink } from "./links";
 import { personOf } from "./person";
 import { cachedCapabilities, fetchInstall } from "./install-banner";
 import { ensureSkipLink, mountPrimaryNav, mountSystemLink } from "./settingslink";
+import { loadingSkeleton } from "./states";
 import { learningErrorCard, renderSkillsTab } from "./skills";
 import { mountThemeButton, type ThemeController } from "./theme";
 import { canonicalRepository, uniqueRepositories } from "./repository";
@@ -619,14 +620,6 @@ export async function mountLessonsPage(
     content.replaceChildren(...nodes);
   };
 
-  const renderLessonsSkeleton = (rows = 3): HTMLElement => {
-    const wrap = el("div", { className: "skeleton" });
-    wrap.setAttribute("role", "status");
-    wrap.setAttribute("aria-label", "Loading lessons");
-    for (let i = 0; i < rows; i++) wrap.append(el("div", { className: "sk-msg" }));
-    return wrap;
-  };
-
   const showTab = (tab: "lessons" | "skills") => {
     currentTab = tab;
     stateField.hidden = tab === "skills";
@@ -685,7 +678,7 @@ export async function mountLessonsPage(
         content.replaceChildren(pickRepoCard("skills"));
         return;
       }
-      content.replaceChildren(renderLessonsSkeleton(3));
+      content.replaceChildren(loadingSkeleton("Loading lessons", 3));
       const ok = await renderSkillsTab(content, currentRepo, get, setNotice, currentSkill || undefined, () => seq === loadSeq,
         () => void load());
       if (seq !== loadSeq) return;
@@ -698,7 +691,7 @@ export async function mountLessonsPage(
       return;
     }
     // Clear previous repository state immediately on reload/switch so stale data or actions never linger.
-    content.replaceChildren(renderLessonsSkeleton(3));
+    content.replaceChildren(loadingSkeleton("Loading lessons", 3));
     try {
       const data = await fetchLessons(currentRepo, currentState, get);
       if (seq !== loadSeq) return;
@@ -736,7 +729,7 @@ export async function mountLessonsPage(
     await load();
     return;
   }
-  content.replaceChildren(renderLessonsSkeleton(3));
+  content.replaceChildren(loadingSkeleton("Loading lessons", 3));
   if (currentRepo) {
     const seq = ++loadSeq;
     const [discovered, lessonsResult] = await Promise.all([
diff --git a/web/src/policy-page.ts b/web/src/policy-page.ts
index a24696be..7049d341 100644
--- a/web/src/policy-page.ts
+++ b/web/src/policy-page.ts
@@ -12,6 +12,7 @@ import { FIELD_HELP, READ_ONLY, readOnlyWords } from "./policy-help";
 import { checkedByLine, meaningNode, sentenceNode, type Sentence } from "./sentence";
 import { policyExplainer } from "./policy-explainer";
 import { policyGuide } from "./policy-guide";
+import { loadingSkeleton } from "./states";
 import { modeBadge, statePill } from "./badges";
 import { breadcrumb, settingsFrame } from "./settings";
 import type { ThemeController } from "./theme";
@@ -79,11 +80,7 @@ export function policiesTable(ps: PolicyReport[]): HTMLTableElement {
 export async function policyPage(app: HTMLElement, name: string, get: typeof fetch, theme?: ThemeController) {
   const main = settingsFrame(app, name, "/policies", theme, get);
   const crumb = breadcrumb([["Policies", "/policies"], [`Policy: ${name}`]]);
-  const skeleton = el("div", undefined, "skeleton");
-  skeleton.setAttribute("role", "status");
-  skeleton.setAttribute("aria-label", "Loading policy");
-  for (let i = 0; i < 3; i++) skeleton.append(el("div", undefined, "sk-msg"));
-  main.replaceChildren(crumb, skeleton);
+  main.replaceChildren(crumb, loadingSkeleton("Loading the policy"));
   let p: PolicyReport;
   let catalog: PolicyReport[];
   let repositories: string[];
diff --git a/web/src/projects.ts b/web/src/projects.ts
index 2c16025f..d200b9d1 100644
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -9,7 +9,8 @@ import { outLink } from "./links";
 import { plural, usd } from "./format";
 import { api, SignInRequired } from "./api";
 import { mountAutoRefresh, type AutoRefreshOptions } from "./autorefresh";
-import { el, renderFetchError } from "./controls";
+import { el } from "./controls";
+import { emptyState, loadingSkeleton, renderFetchError } from "./states";
 import { authorChip, cell, statusCell, type RowStatus } from "./rooms-table";
 import { mountShell } from "./shell";
 import { mountFollowButton } from "./subscription";
@@ -272,14 +273,16 @@ export async function mountProject(app: HTMLElement, id: string, get: typeof fet
       return { error: e instanceof SignInRequired ? "signing in again…" : `This project is unavailable: ${e instanceof Error ? e.message : String(e)}` };
     }
   };
-  const first = await read();
-  const title = "view" in first ? first.view.title : "Project";
-  const shell = mountShell(app, { section: "projects", title, crumbs: [{ label: "Projects", href: "/projects" }, { label: title }], get, theme });
+  // The shell first: the header and the way back are there while the project is read.
+  const shell = mountShell(app, { section: "projects", title: "Project", crumbs: [{ label: "Projects", href: "/projects" }, { label: "Project" }], get, theme });
   document.title = "Maku projects";
+  shell.main.append(loadingSkeleton("Loading the project"));
+  const first = await read();
+  if (!shell.main.isConnected && app.isConnected) return; // another page took its place
+  shell.main.replaceChildren();
   if ("missing" in first) {
-    const p = el("p", { className: "project-empty", textContent: "No such project, or one you cannot read. " });
-    p.append(el("a", { href: "/projects", textContent: "All projects" }));
-    shell.main.append(p);
+    shell.main.append(emptyState({ title: "No such project", body: "It does not exist, or you cannot read its repository.",
+      action: el("a", { href: "/projects", textContent: "All projects" }) }));
     return;
   }
   if ("error" in first) {
diff --git a/web/src/routine-catalog.ts b/web/src/routine-catalog.ts
index 54c0703b..d346c48e 100644
--- a/web/src/routine-catalog.ts
+++ b/web/src/routine-catalog.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { loadingSkeleton, renderFetchError } from "./states";
 import { api, SignInRequired } from "./api";
 import {
   el,
@@ -8,8 +9,6 @@ import {
   formatUSD,
   refusalCode,
   renderBreadcrumb,
-  renderFetchError,
-  renderSkeleton,
 } from "./routines";
 import { settingsFrame } from "./settings";
 import type { ThemeController } from "./theme";
@@ -271,7 +270,7 @@ export async function mountRoutineCatalog(
   main.append(crumbs, notice, body);
 
   const load = async () => {
-    body.replaceChildren(renderSkeleton(3));
+    body.replaceChildren(loadingSkeleton("Loading the catalog"));
     let resp: RoutineCatalogResponse;
     try {
       resp = await fetchRoutineCatalog(get);
diff --git a/web/src/routine-detail.ts b/web/src/routine-detail.ts
index 37f7fdb0..b6a2b12f 100644
--- a/web/src/routine-detail.ts
+++ b/web/src/routine-detail.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { loadingSkeleton, renderFetchError } from "./states";
 import { reasonText } from "./reasons";
 import { statePill, toneOf } from "./badges";
 import { SignInRequired } from "./api";
@@ -15,11 +16,9 @@ import {
   formatUSD,
   link,
   renderBreadcrumb,
-  renderFetchError,
   renderRoutineActions,
   renderRoutineBadges,
   renderRoutineMetrics,
-  renderSkeleton,
   renderSparkline,
   renderSparklineLegend,
   sparklineSummaryText,
@@ -275,7 +274,7 @@ export async function mountRoutineDetail(
   main.append(crumbs, notice, body);
 
   const load = async () => {
-    body.replaceChildren(renderSkeleton(3));
+    body.replaceChildren(loadingSkeleton("Loading the routine"));
     let d: RoutineDetail;
     try {
       d = await fetchRoutineDetail(owner, name, routine, get);
diff --git a/web/src/routine-editor.ts b/web/src/routine-editor.ts
index 789571b8..97eb4609 100644
--- a/web/src/routine-editor.ts
+++ b/web/src/routine-editor.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { loadingSkeleton, renderFetchError } from "./states";
 import { api, SignInRequired } from "./api";
 import { copyButton } from "./copy";
 import {
@@ -27,8 +28,6 @@ import {
   link,
   refusalCode,
   renderBreadcrumb,
-  renderFetchError,
-  renderSkeleton,
   safeHTTPSURL,
   type RoutineDetail,
 } from "./routines";
@@ -320,7 +319,7 @@ export async function mountRoutineEditor(
   main.append(crumbs, notice, body);
 
   const load = async () => {
-    body.replaceChildren(renderSkeleton(4));
+    body.replaceChildren(loadingSkeleton("Loading the routine", 4));
     const [detailRes, catalogRes] = await Promise.allSettled([
       fetchRoutineDetail(owner, name, routine, get),
       fetchRoutineCatalog(get),
diff --git a/web/src/routines.ts b/web/src/routines.ts
index 5b66e5e6..dfa56828 100644
--- a/web/src/routines.ts
+++ b/web/src/routines.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { api, SignInRequired } from "./api";
-import { renderFetchError } from "./controls";
+import { loadingSkeleton, renderFetchError } from "./states";
 import { span } from "./duration";
 import { plural, timeText, usd } from "./format";
 import { modeBadge, statePill, toneOf } from "./badges";
@@ -185,19 +185,6 @@ export function externalLink(rawURL: string | undefined, text: string, cls?: str
   return a;
 }
 
-export function renderSkeleton(rows = 3): HTMLElement {
-  const wrap = el("div", undefined, "skeleton");
-  wrap.setAttribute("aria-busy", "true");
-  wrap.setAttribute("aria-label", "Loading…");
-  for (let i = 0; i < rows; i++) {
-    wrap.append(el("div", undefined, "sk-msg"));
-  }
-  return wrap;
-}
-
-// renderFetchError lives in controls.ts, shared with Learning; re-exported for the routine pages.
-export { renderFetchError };
-
 export function renderBreadcrumb(crumbs: { label: string; href?: string }[]): HTMLElement {
   const nav = el("nav", undefined, "routine-breadcrumb");
   nav.setAttribute("aria-label", "Breadcrumb");
@@ -809,7 +796,7 @@ async function mountOverview(app: HTMLElement, get: typeof fetch, theme?: ThemeC
   let focusKey = "";
 
   const load = async () => {
-    body.replaceChildren(renderSkeleton(3));
+    body.replaceChildren(loadingSkeleton("Loading routines"));
     let routines: RoutineOverview[];
     try {
       routines = await fetchRoutines(undefined, get);
diff --git a/web/src/settings.ts b/web/src/settings.ts
index 7aea4b0e..8bca04ad 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -17,6 +17,7 @@ import { grouped, plural } from "./format";
 import { filterField } from "./filter";
 import { decisionCounts, recentDecisions, type Recent } from "./decisions";
 import { reasonText } from "./reasons";
+import { loadingSkeleton } from "./states";
 import { modeBadge, type StateTone, statePill, toneOf } from "./badges";
 import { mountBrand } from "./brand";
 import { fetchInstall, type InstallBrokerEnv, type InstallFactoryEnv, type InstallInfo } from "./install-banner";
@@ -323,14 +324,6 @@ function failed(main: HTMLElement, e: unknown) {
   main.replaceChildren(el("p", e instanceof SignInRequired ? "signing in again…" : explain(e instanceof Error ? e.message : String(e)), "notice"));
 }
 
-function loadingSkeleton(label: string, rows = 3): HTMLElement {
-  const wrap = el("div", undefined, "skeleton");
-  wrap.setAttribute("role", "status");
-  wrap.setAttribute("aria-label", label);
-  for (let i = 0; i < rows; i++) wrap.append(el("div", undefined, "sk-msg"));
-  return wrap;
-}
-
 // mountSettings renders the Policies or System page at path (resolving legacy /settings* paths).
 export async function mountSettings(app: HTMLElement, path: string, get: typeof fetch = fetch, theme?: ThemeController) {
   const redirected = canonicalPath(path);
diff --git a/web/src/skills.ts b/web/src/skills.ts
index 97c21758..9e337a97 100644
--- a/web/src/skills.ts
+++ b/web/src/skills.ts
@@ -6,7 +6,8 @@
 // rate; and no editor (D37). Every untrusted string enters the DOM as text.
 
 import { SignInRequired } from "./api";
-import { el, labelled, renderFetchError } from "./controls";
+import { el, labelled } from "./controls";
+import { renderFetchError } from "./states";
 import { absoluteTime as fmtTime, plural, timeEl } from "./format";
 import { icon } from "./icons";
 import { statePill } from "./badges";
diff --git a/web/src/states.ts b/web/src/states.ts
new file mode 100644
index 00000000..41ecbe09
--- /dev/null
+++ b/web/src/states.ts
@@ -0,0 +1,40 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// What a part of a page shows before it has data, when it could not be read, and when there is none.
+// The page's shell stays around each of them.
+
+function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, text = ""): HTMLElementTagNameMap[K] {
+  const e = document.createElement(tag);
+  e.className = cls;
+  e.textContent = text;
+  return e;
+}
+
+export function loadingSkeleton(label: string, rows = 3): HTMLElement {
+  const wrap = el("div", "skeleton");
+  wrap.setAttribute("role", "status");
+  wrap.setAttribute("aria-label", label);
+  for (let i = 0; i < rows; i++) wrap.append(el("div", "sk-msg"));
+  return wrap;
+}
+
+// renderFetchError is a failed read's message beside a real Retry button.
+export function renderFetchError(message: string, onRetry: () => void): HTMLElement {
+  const box = el("div", "fetch-error");
+  const p = el("p", "notice", message);
+  p.setAttribute("role", "alert");
+  const retry = el("button", "", "Retry");
+  retry.type = "button";
+  retry.dataset.act = "retry";
+  retry.onclick = onRetry;
+  box.append(p, retry);
+  return box;
+}
+
+// emptyState says what the thing is and how to get one; action is the way, a button or a link.
+export function emptyState(o: { title: string; body: string; action?: Node }): HTMLElement {
+  const box = el("section", "empty-state");
+  box.append(el("h2", "", o.title), el("p", "", o.body));
+  if (o.action) box.append(o.action);
+  return box;
+}
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/one-form.test.ts test/projects.test.ts test/states.test.ts)
```

Expected:

```text
Tests 36 passed (36)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/controls.ts web/src/lessons.ts web/src/policy-page.ts web/src/projects.ts web/src/routine-catalog.ts web/src/routine-detail.ts web/src/routine-editor.ts web/src/routines.ts web/src/settings.ts web/src/skills.ts web/src/states.ts web/test/one-form.test.ts web/test/projects.test.ts web/test/states.test.ts internal/humanapi/ui/dist
git commit -m "refactor(web): show loading, empty and failed parts one way"
```

### Task 11: The same shell, title and sentence on every page

**Requirement:** S9 and S18. Breadcrumbs sat in the page on some routes and nowhere on others. Tab titles followed four patterns.

Two docs pages quote the old tab title, so they change here.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/index.html`
- Create: `web/src/intros.ts`
- Modify: `web/src/lessons.ts`
- Modify: `web/src/policy-page.ts`
- Modify: `web/src/projects.ts`
- Modify: `web/src/routine-catalog.ts`
- Modify: `web/src/routine-detail.ts`
- Modify: `web/src/routine-editor.ts`
- Modify: `web/src/routines.ts`
- Modify: `web/src/settings.ts`
- Modify: `web/src/shell.ts`
- Modify: `web/src/skills.ts`
- Modify: `web/src/strip.ts`
- Modify: `web/src/view.ts`
- Test: `web/test/assets.test.ts`
- Test: `web/test/brand-style.test.ts`
- Test: `web/test/projects.test.ts`
- Test: `web/test/routine-editor.test.ts`
- Test: `web/test/routines.test.ts`
- Test: `web/test/shell.test.ts`
- Test: `web/test/strip.test.ts`
- Test: `web/test/view.test.ts`
- Modify: `website/content/docs/use/interfaces/web-ui.md`
- Modify: `website/content/docs/use/workflow/following-and-steering.md`

**Interfaces:**

- Consumes: nothing new.
- Produces: `shell.ts`: `mountShell`'s crumbs, `tabTitle(page, needs?)`. `intros.ts`: `INTROS`, `Intro`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/assets.test.ts b/web/test/assets.test.ts
index 5048d477..11ed9a5b 100644
--- a/web/test/assets.test.ts
+++ b/web/test/assets.test.ts
@@ -49,7 +49,7 @@ describe("static assets", () => {
   });
 
   const entries: { file: string; base: string; title: string; css: string }[] = [
-    { file: "src/index.html", base: "/assets/", title: "Maku rooms", css: "/assets/app.css" },
+    { file: "src/index.html", base: "/assets/", title: "Maku", css: "/assets/app.css" },
     { file: "preview/preview.html", base: "/assets/", title: "Maku: room log preview (offline fixture)", css: "/src/app.css" },
     { file: "preview/full.html", base: "/assets/", title: "Maku: room page preview (offline fixture)", css: "/src/app.css" },
     { file: "preview/list.html", base: "/assets/", title: "Maku: room list preview (offline fixture)", css: "/src/app.css" },
diff --git a/web/test/brand-style.test.ts b/web/test/brand-style.test.ts
index d25b3b4d..4926cfbe 100644
--- a/web/test/brand-style.test.ts
+++ b/web/test/brand-style.test.ts
@@ -117,7 +117,7 @@ describe("Maku brand header", () => {
   });
 
   it("links favicons and preloads the three fonts, same origin", () => {
-    expect(html).toContain("<title>Maku rooms</title>");
+    expect(html).toContain("<title>Maku</title>");
     expect(html).toContain('href="/assets/favicon/favicon.svg"');
     expect(html).toContain('href="/assets/favicon/favicon-16.png"');
     expect(html).toContain('href="/assets/favicon/favicon-32.png"');
diff --git a/web/test/projects.test.ts b/web/test/projects.test.ts
index c63eba7a..23240150 100644
--- a/web/test/projects.test.ts
+++ b/web/test/projects.test.ts
@@ -77,7 +77,7 @@ describe("mountProjects", () => {
     await mountProjects(app, fake({ "/api/projects": () => json(rows) }, seen));
     expect(app.querySelector("h1")?.textContent).toBe("Projects");
     expect(app.querySelector('nav.primary-nav a[aria-current="page"]')?.textContent).toBe("Projects");
-    expect(document.title).toBe("Maku projects");
+    expect(document.title).toBe("Projects · Maku");
     const table = app.querySelector("table.project-index")!;
     expect(table.getAttribute("aria-label")).toBe("Projects");
     expect([...table.querySelectorAll("thead th")].map((th) => th.textContent)).toEqual(["Project", "Repositories", "Progress", "Needs you", "Open"]);
@@ -179,7 +179,7 @@ describe("mountProject", () => {
     const crumb = app.querySelector(".page-header > .breadcrumb")!;
     expect(crumb.querySelector("a")?.getAttribute("href")).toBe("/projects");
     expect(crumb.querySelector('[aria-current="page"]')?.textContent).toBe("SSO for tenants");
-    expect(document.title).toBe("SSO for tenants · Maku projects");
+    expect(document.title).toBe("SSO for tenants · Maku");
   });
 
   it("heads the page with progress, what needs you, the cost and the umbrella issue", async () => {
diff --git a/web/test/routine-editor.test.ts b/web/test/routine-editor.test.ts
index e6149a63..de329cfe 100644
--- a/web/test/routine-editor.test.ts
+++ b/web/test/routine-editor.test.ts
@@ -511,11 +511,11 @@ describe("routine editor (/routines/<owner>/<name>/<routine>/edit)", () => {
     expect(app.textContent).toContain("live merge policy");
     expect(app.textContent).not.toContain("live MergePolicy");
 
-    // Breadcrumb separators carry a non-breaking space so "/" never orphans on mobile.
-    const seps = [...app.querySelectorAll(".routine-breadcrumb-sep")];
+    // A step and its "/" are one box, so the slash never orphans on a phone.
+    const seps = [...app.querySelectorAll(".page-header .breadcrumb-sep")];
     expect(seps.length).toBeGreaterThan(0);
     for (const sep of seps) {
-      expect(sep.textContent).toBe("\u00A0/");
+      expect(sep.previousElementSibling?.tagName).toBe("A");
     }
 
     // Sticky actions bar has Cancel link to detail and hidden dirty indicator initially.
diff --git a/web/test/routines.test.ts b/web/test/routines.test.ts
index 3564e832..82f444dd 100644
--- a/web/test/routines.test.ts
+++ b/web/test/routines.test.ts
@@ -184,7 +184,7 @@ describe("routine routes", () => {
   it("renders a safe error message on malformed percent-encoded detail URLs", async () => {
     const app = document.createElement("div");
     await expect(mountRoutines(app, "/routines/o/r/%ZZ", fakeFetch({}))).resolves.toBeUndefined();
-    expect(app.querySelector(".notice")?.textContent).toContain("Invalid routine URL");
+    expect(app.querySelector(".empty-state h2")?.textContent).toBe("No such routine");
     expect(app.querySelector('a[href="/routines"]')).not.toBeNull();
   });
 });
diff --git a/web/test/shell.test.ts b/web/test/shell.test.ts
index 6fb45c47..5b4a8bf4 100644
--- a/web/test/shell.test.ts
+++ b/web/test/shell.test.ts
@@ -1,9 +1,10 @@
 // SPDX-License-Identifier: Apache-2.0
 
-import { readFileSync } from "node:fs";
+import { existsSync, readFileSync } from "node:fs";
 import { join } from "node:path";
 import { afterEach, describe, expect, it } from "vitest";
-import { mountShell } from "../src/shell";
+import { INTROS } from "../src/intros";
+import { mountShell, tabTitle } from "../src/shell";
 import { listRooms } from "../src/view";
 
 const theme = { mode: "light" as const, cycle: () => "light" as const };
@@ -94,10 +95,27 @@ describe("mountShell", () => {
     expect(links[0].getAttribute("href")).toBe("#main");
   });
 
-  it("leaves the tab's title to the page", () => {
-    document.title = "Maku rooms";
+  it("titles the tab with the page, then Maku", () => {
     mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}) });
-    expect(document.title).toBe("Maku rooms");
+    expect(document.title).toBe("Rooms · Maku");
+    expect(tabTitle("Rooms", 2)).toBe("(2) Rooms · Maku");
+  });
+
+  it("puts the section's tabs, then one sentence with its docs link, between the header and main", () => {
+    const app = document.createElement("div");
+    const tabs = document.createElement("nav");
+    const { header, main } = mountShell(app, { section: "routines", title: "Routines", get: broker({}), tabs, intro: INTROS.routines });
+    const intro = app.querySelector("p.page-intro")!;
+    expect([...app.children]).toEqual([header, tabs, intro, main]);
+    expect(intro.querySelector("a")?.getAttribute("href")).toBe(INTROS.routines.docs);
+  });
+
+  it("gives every page one sentence, and a docs page that exists", () => {
+    for (const [page, { text, docs }] of Object.entries(INTROS)) {
+      expect(text, page).toMatch(/^[A-Z].*\.$/);
+      const path = join(__dirname, "../../website/content/docs", docs.replace("https://maku.build/docs/", ""));
+      expect(existsSync(`${path.replace(/\/$/, "")}.md`) || existsSync(join(path, "_index.md")), docs).toBe(true);
+    }
   });
 });
 
@@ -120,16 +138,17 @@ describe("the Rooms list's chrome", () => {
     const listed = document.createElement("div");
     await listRooms(listed, broker(caps), {}, theme, { clock: { now: () => 0, set: () => 0, clear: () => {} } });
     const shelled = document.createElement("div");
-    mountShell(shelled, { section: "rooms", title: "Rooms", get: broker(caps), theme });
+    mountShell(shelled, { section: "rooms", title: "Rooms", intro: INTROS.rooms, get: broker(caps), theme });
     await new Promise((resolve) => setTimeout(resolve, 0));
-    expect(listed.children).toHaveLength(2);
+    expect(listed.children).toHaveLength(3);
+    expect(shape(listed.children[1])).toEqual(shape(shelled.children[1]));
     expect(shape(listed.firstElementChild!)).toEqual(shape(shelled.firstElementChild!));
     expect(listed.lastElementChild?.matches("main#main.rooms-main")).toBe(true);
   });
 
-  it("comes from mountShell: view.ts builds no header of its own", () => {
-    const src = readFileSync(join(__dirname, "../src/view.ts"), "utf8");
-    expect(src).toMatch(/mountShell\(app, \{ section: "rooms", title: "Rooms", get, theme \}\)/);
-    expect(src).not.toMatch(/mountBrand|mountPrimaryNav|mountSystemLink|mountThemeButton|ensureSkipLink|createElement\("(header|main)"\)/);
-  });
+  it.each(["view", "projects", "lessons", "settings", "policy-page", "routines", "routine-catalog", "routine-detail", "routine-editor", "approval-memory"])(
+    "%s.ts builds no header of its own", (page) => {
+      const src = readFileSync(join(__dirname, `../src/${page}.ts`), "utf8");
+      expect(src).not.toMatch(/mountBrand|mountPrimaryNav|mountSystemLink|mountThemeButton|ensureSkipLink|document\.title = [`"]|"page-header"/);
+    });
 });
diff --git a/web/test/strip.test.ts b/web/test/strip.test.ts
index ebc4fa65..5c3a849e 100644
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -199,7 +199,11 @@ describe("the title strip", () => {
     const { h, strip } = mount();
     strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: summary(), needs: 0 });
     expect(h.querySelector("h1")?.textContent).toBe("#74 Chat view: pair tool calls ↗");
-    expect(document.title).toBe("#74 Chat view: pair tool calls · Implementing · Maku");
+    expect(document.title).toMatch(/^#74 Chat view: pair tool calls · .+ · Maku$/);
+    const said = h.querySelector(".run-status-words")!.textContent!;
+    expect(document.title).toBe(`#74 Chat view: pair tool calls · ${said} · Maku`);
+    strip.update(input({ needs: 1 }));
+    expect(document.title).toMatch(/^\(1\) #74 /);
   });
   it("keeps the product name when there is no phase", () => {
     const { strip } = mount();
diff --git a/web/test/view.test.ts b/web/test/view.test.ts
index cbcf5455..44a34ad1 100644
--- a/web/test/view.test.ts
+++ b/web/test/view.test.ts
@@ -188,7 +188,7 @@ describe("the room table", () => {
     expect(root.querySelectorAll(".brand")).toHaveLength(1);
     expect(root.querySelector("header.page-header")?.firstElementChild?.classList.contains("brand")).toBe(true);
     expect(root.querySelector("h1")?.textContent).toBe("Rooms");
-    expect(document.title).toBe("Maku rooms");
+    expect(document.title).toBe("Rooms · Maku");
   });
   it("renders one row per room with the task first and a needs pill", async () => {
     const get = vi.fn(async (url: string) => new Response(JSON.stringify(url.includes("needs_me=1") ? [rows[1]] : rows), { status: 200 }));
@@ -633,10 +633,10 @@ describe("the room list's auto-refresh", () => {
   });
   it("counts the rooms that need you in the tab title, and drops the count at none", async () => {
     const { roomCalls, fire } = await mount([[a, { ...b, needsYou: 3 }], [b]]);
-    expect(document.title).toBe("(2) Maku rooms");
+    expect(document.title).toBe("(2) Rooms · Maku");
     fire();
     await vi.waitFor(() => expect(roomCalls).toHaveLength(2));
-    await vi.waitFor(() => expect(document.title).toBe("Maku rooms"));
+    await vi.waitFor(() => expect(document.title).toBe("Rooms · Maku"));
   });
 });
 
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/assets.test.ts test/brand-style.test.ts test/projects.test.ts test/routine-editor.test.ts test/routines.test.ts test/shell.test.ts test/strip.test.ts test/view.test.ts)
```

Expected:

```text
FAIL  test/assets.test.ts > static assets > builds into dist/assets: index.html alone at the root, static assets byte-identical and app.css minified
FAIL  test/assets.test.ts > static assets > references local favicon and font paths in every HTML entry
FAIL  test/brand-style.test.ts > Maku brand header > links favicons and preloads the three fonts, same origin
FAIL  test/projects.test.ts > mountProject > mounts on the shell with a breadcrumb back to the index
FAIL  test/projects.test.ts > mountProjects > lists each project with its repositories, progress, needs-you and open count
... and 6 more
Tests 10 failed | 229 passed (239)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 986c256d..06ce283d 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -520,6 +520,11 @@ tick.
 `copyButton` (`web/src/copy.ts`): "Copied" for 2 s, only once the clipboard took the text, else "Copy
 failed: select the text". One polite live region says the same.
 
+### Page shell
+Every page but the room is `mountShell` (`web/src/shell.ts`): the breadcrumb in the header, the title, the
+section's tabs, one sentence with a docs link (`intros.ts`), then main. The tab reads "Page · Maku", with
+"(2) " first when something needs you; a room's says its status in words.
+
 ### Loading, empty, failed
 The shell stays around each (`web/src/states.ts`): `loadingSkeleton` says what is loading; `emptyState`
 says what the thing is and how to get one; `renderFetchError` is the message beside a real Retry button.
diff --git a/web/src/app.css b/web/src/app.css
index f78ee906..759f02ad 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1676,11 +1676,15 @@ main.settings.approval-memory > p { max-width: 56ch; }
   display: flex; flex-wrap: wrap; gap: 4px 8px; align-items: center; margin-bottom: 8px;
   font-size: var(--text-small); color: var(--muted-foreground);
 }
+.breadcrumb-step { display: inline-flex; gap: 8px; align-items: center; }
 .breadcrumb a { display: inline-flex; align-items: center; min-height: var(--hit); color: var(--link); text-decoration: none; }
 .breadcrumb a:hover { text-decoration: underline; }
 /* The shared shell's breadcrumb (shell.ts) is the header's first child: a row of its own across the
    three columns, above "maku | Title". Without this it would take the brand's cell. */
 .page-header > .breadcrumb { grid-column: 1 / -1; margin-bottom: 0; }
+.page-intro { margin: 12px 16px; max-width: 72ch; color: var(--muted-foreground); font-size: var(--text-small); }
+.page-intro a { color: var(--link); }
+.section-nav + .page-intro { margin-top: 0; }
 .state-pill {
   display: inline-flex; align-items: center; gap: 4px; padding: 2px 10px;
   border-radius: var(--radius-pill); font-size: var(--text-small); font-weight: 500; white-space: nowrap;
@@ -1991,13 +1995,6 @@ a.mode-badge:hover { text-decoration: underline; }
 .routines-filters select:focus-visible, .routines-filters input:focus-visible, .routine-actions select:focus-visible, .routine-back:focus-visible {
   outline: 2px solid var(--ring); outline-offset: 2px;
 }
-.routine-breadcrumb {
-  display: flex; flex-wrap: wrap; gap: 4px 8px; align-items: center; margin-bottom: 8px;
-  font-size: var(--text-small); color: var(--muted-foreground);
-}
-.routine-breadcrumb a { display: inline-flex; align-items: center; min-height: var(--hit); color: var(--link); text-decoration: none; }
-.routine-breadcrumb a:hover { text-decoration: underline; }
-.routine-breadcrumb-sep { color: var(--muted-foreground); }
 .routines-empty-card {
   display: grid; gap: 8px; max-width: 64ch; padding: var(--space-4);
   border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card);
diff --git a/web/src/index.html b/web/src/index.html
index 27c27b82..bed50720 100644
--- a/web/src/index.html
+++ b/web/src/index.html
@@ -4,7 +4,7 @@
   <meta charset="utf-8">
   <meta name="viewport" content="width=device-width, initial-scale=1">
   <meta name="theme-color" content="#f5f6fc">
-  <title>Maku rooms</title>
+  <title>Maku</title>
   <link rel="icon" type="image/svg+xml" href="/assets/favicon/favicon.svg">
   <link rel="icon" type="image/png" sizes="32x32" href="/assets/favicon/favicon-32.png">
   <link rel="icon" type="image/png" sizes="16x16" href="/assets/favicon/favicon-16.png">
diff --git a/web/src/intros.ts b/web/src/intros.ts
new file mode 100644
index 00000000..0f47d10d
--- /dev/null
+++ b/web/src/intros.ts
@@ -0,0 +1,24 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The one sentence under each page's title, and the page of the docs that says the rest.
+
+const DOCS = "https://maku.build/docs/";
+
+export interface Intro { text: string; docs: string }
+
+export const INTROS = {
+  rooms: { text: "Each room is one task: what the agent does, what it cost, and what it needs from you.", docs: `${DOCS}use/interfaces/web-ui/` },
+  projects: { text: "A project follows one umbrella issue and the tasks under it.", docs: `${DOCS}use/repositories/projects/` },
+  policies: { text: "A policy says which pull requests Maku may merge on its own, and which wait for you.", docs: `${DOCS}use/automation/policies-pages/` },
+  evidence: { text: "What each policy has decided so far, and what still stops it from going live.", docs: `${DOCS}use/automation/policies-pages/` },
+  approvalMemory: { text: "A rule lets Maku merge a change like one you already approved.", docs: `${DOCS}use/automation/policies-pages/` },
+  repository: { text: "How this repository's pull requests are merged, and what Maku decided lately.", docs: `${DOCS}use/automation/policies-pages/` },
+  policy: { text: "What this policy lets through, and the repositories that use it.", docs: `${DOCS}use/automation/merge-policies/` },
+  decisions: { text: "Every decision Maku recorded on this pull request, with what it read.", docs: `${DOCS}use/automation/merge-policies/` },
+  routines: { text: "A routine looks for one kind of upkeep on a schedule and opens the pull request that does it.", docs: `${DOCS}use/automation/routines-web-ui/` },
+  catalog: { text: "The routines this install offers. Set one up on a repository to start it.", docs: `${DOCS}use/automation/routines-web-ui/` },
+  routine: { text: "When this routine runs, what it did, and what it cost.", docs: `${DOCS}use/automation/routines-web-ui/` },
+  routineEditor: { text: "When this routine runs, what it may do and how much it may spend.", docs: `${DOCS}use/automation/routines-web-ui/` },
+  learning: { text: "What agents remember of your repositories: lessons you taught, and skills they load.", docs: `${DOCS}use/learning/` },
+  system: { text: "How this install is set up, and who you are on it.", docs: `${DOCS}install/` },
+} satisfies Record<string, Intro>;
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index 19a70119..699c96a0 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -5,7 +5,6 @@
 // Every untrusted string enters the DOM via textContent only.
 
 import { SignInRequired } from "./api";
-import { mountBrand } from "./brand";
 import { button, el, labelled, named } from "./controls";
 import {
   actOnLesson,
@@ -23,10 +22,11 @@ import { timeText } from "./format";
 import { outLink } from "./links";
 import { personOf } from "./person";
 import { cachedCapabilities, fetchInstall } from "./install-banner";
-import { ensureSkipLink, mountPrimaryNav, mountSystemLink } from "./settingslink";
+import { INTROS } from "./intros";
+import { mountShell } from "./shell";
 import { loadingSkeleton } from "./states";
 import { learningErrorCard, renderSkillsTab } from "./skills";
-import { mountThemeButton, type ThemeController } from "./theme";
+import type { ThemeController } from "./theme";
 import { canonicalRepository, uniqueRepositories } from "./repository";
 
 const LESSON_STATES = ["all", "active", "stopped", "suspended", "dormant", "codified", "dismissed"];
@@ -98,20 +98,6 @@ export async function mountLessonsPage(
   search: string = location.search,
   theme?: ThemeController,
 ): Promise<void> {
-  document.title = "Learning · Maku";
-  ensureSkipLink("main");
-
-  const header = el("header", { className: "page-header" });
-  mountBrand(header);
-  header.append(el("h1", { className: "page-title", textContent: "Learning" }));
-  const headerActions = el("div", { className: "header-actions" });
-  mountPrimaryNav(headerActions, "learning", get);
-  mountSystemLink(headerActions, "/system", false);
-  if (theme) mountThemeButton(headerActions, theme);
-  header.append(headerActions);
-
-  const main = el("main", { className: "settings lessons-page", id: "main" });
-
   const params = new URLSearchParams(search);
   let currentRepo = canonicalRepository(params.get("repo"));
   let currentState = (params.get("state") ?? "all").trim() || "all";
@@ -156,8 +142,9 @@ export async function mountLessonsPage(
   notice.setAttribute("role", "status");
 
   const content = el("div", { className: "lessons-content" });
+  const { main } = mountShell(app, { section: "learning", title: "Learning", intro: INTROS.learning, tabs, get, theme });
+  main.className = "settings lessons-page";
   main.append(controls, notice, content);
-  app.replaceChildren(header, tabs, main);
 
   let inFlight = false;
   let loadSeq = 0;
diff --git a/web/src/policy-page.ts b/web/src/policy-page.ts
index 7049d341..58664650 100644
--- a/web/src/policy-page.ts
+++ b/web/src/policy-page.ts
@@ -12,9 +12,10 @@ import { FIELD_HELP, READ_ONLY, readOnlyWords } from "./policy-help";
 import { checkedByLine, meaningNode, sentenceNode, type Sentence } from "./sentence";
 import { policyExplainer } from "./policy-explainer";
 import { policyGuide } from "./policy-guide";
+import { INTROS } from "./intros";
 import { loadingSkeleton } from "./states";
 import { modeBadge, statePill } from "./badges";
-import { breadcrumb, settingsFrame } from "./settings";
+import { settingsFrame } from "./settings";
 import type { ThemeController } from "./theme";
 
 export interface ConsumerStatus { repository: string; mode?: string; servedGeneration?: number; accepted: boolean; reason?: string }
@@ -78,9 +79,9 @@ export function policiesTable(ps: PolicyReport[]): HTMLTableElement {
 }
 
 export async function policyPage(app: HTMLElement, name: string, get: typeof fetch, theme?: ThemeController) {
-  const main = settingsFrame(app, name, "/policies", theme, get);
-  const crumb = breadcrumb([["Policies", "/policies"], [`Policy: ${name}`]]);
-  main.replaceChildren(crumb, loadingSkeleton("Loading the policy"));
+  const main = settingsFrame(app, name, "/policies", theme, get,
+    { crumbs: [{ label: "Policies", href: "/policies" }, { label: `Policy: ${name}` }], intro: INTROS.policy });
+  main.replaceChildren(loadingSkeleton("Loading the policy"));
   let p: PolicyReport;
   let catalog: PolicyReport[];
   let repositories: string[];
@@ -93,8 +94,8 @@ export async function policyPage(app: HTMLElement, name: string, get: typeof fet
     p = policyRes;
     catalog = catalogRes ?? [p];
     repositories = reposRes;
-  } catch (e) { main.replaceChildren(crumb, el("p", explain(e instanceof Error ? e.message : String(e)), "notice")); return; }
-  main.replaceChildren(crumb);
+  } catch (e) { main.replaceChildren(el("p", explain(e instanceof Error ? e.message : String(e)), "notice")); return; }
+  main.replaceChildren();
   // The sentence the factory built, what checks the meaning, and the fields the form cannot edit.
   main.append(meaningNode(p.meaning));
   const checked = checkedByLine(p.meaning);
diff --git a/web/src/projects.ts b/web/src/projects.ts
index d200b9d1..76bbad3b 100644
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -10,9 +10,10 @@ import { plural, usd } from "./format";
 import { api, SignInRequired } from "./api";
 import { mountAutoRefresh, type AutoRefreshOptions } from "./autorefresh";
 import { el } from "./controls";
+import { INTROS } from "./intros";
 import { emptyState, loadingSkeleton, renderFetchError } from "./states";
 import { authorChip, cell, statusCell, type RowStatus } from "./rooms-table";
-import { mountShell } from "./shell";
+import { mountShell, tabTitle } from "./shell";
 import { mountFollowButton } from "./subscription";
 import { ago } from "./summary";
 import type { ThemeController } from "./theme";
@@ -91,8 +92,7 @@ function indexRow(row: ProjectRow): HTMLTableRowElement {
 // cannot be read says why beside the toggle and keeps the last rows.
 export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch, theme?: ThemeController,
   refresh: AutoRefreshOptions = {}): Promise<void> {
-  const shell = mountShell(app, { section: "projects", title: "Projects", get, theme });
-  document.title = "Maku projects";
+  const shell = mountShell(app, { section: "projects", title: "Projects", intro: INTROS.projects, get, theme });
   const closed = el("input", { type: "checkbox", name: "closed", checked: new URLSearchParams(location.search).get("closed") === "1" });
   const closedLabel = el("label");
   closedLabel.append(closed, " Closed");
@@ -274,8 +274,7 @@ export async function mountProject(app: HTMLElement, id: string, get: typeof fet
     }
   };
   // The shell first: the header and the way back are there while the project is read.
-  const shell = mountShell(app, { section: "projects", title: "Project", crumbs: [{ label: "Projects", href: "/projects" }, { label: "Project" }], get, theme });
-  document.title = "Maku projects";
+  const shell = mountShell(app, { section: "projects", title: "Project", crumbs: [{ label: "Projects", href: "/projects" }, { label: "Project" }], intro: INTROS.projects, get, theme });
   shell.main.append(loadingSkeleton("Loading the project"));
   const first = await read();
   if (!shell.main.isConnected && app.isConnected) return; // another page took its place
@@ -312,7 +311,7 @@ export async function mountProject(app: HTMLElement, id: string, get: typeof fet
   // paint leaves the DOM, and so the focus, alone when a refresh changes nothing.
   let shown = "";
   const paint = (v: ProjectView, followEpoch?: number) => {
-    document.title = `${v.title} · Maku projects`;
+    document.title = tabTitle(v.title);
     if (h1) h1.textContent = v.title;
     if (crumb) crumb.textContent = v.title;
     newTask.hidden = v.state !== "open"; // a closed project takes no new work
diff --git a/web/src/routine-catalog.ts b/web/src/routine-catalog.ts
index d346c48e..0f132c12 100644
--- a/web/src/routine-catalog.ts
+++ b/web/src/routine-catalog.ts
@@ -8,7 +8,6 @@ import {
   formatCooldown,
   formatUSD,
   refusalCode,
-  renderBreadcrumb,
 } from "./routines";
 import { settingsFrame } from "./settings";
 import type { ThemeController } from "./theme";
@@ -257,17 +256,11 @@ export async function mountRoutineCatalog(
   theme?: ThemeController,
 ): Promise<void> {
   const main = settingsFrame(app, "Routine catalog", "/routines/catalog", theme, get);
-  document.title = "Maku · Routine catalog";
-
-  const crumbs = renderBreadcrumb([
-    { label: "Routines", href: "/routines" },
-    { label: "Catalog" },
-  ]);
   const notice = el("p", "", "routine-notice");
   notice.setAttribute("role", "status");
   notice.setAttribute("aria-live", "polite");
   const body = el("div", undefined, "routine-catalog-body");
-  main.append(crumbs, notice, body);
+  main.append(notice, body);
 
   const load = async () => {
     body.replaceChildren(loadingSkeleton("Loading the catalog"));
diff --git a/web/src/routine-detail.ts b/web/src/routine-detail.ts
index b6a2b12f..af2a3dba 100644
--- a/web/src/routine-detail.ts
+++ b/web/src/routine-detail.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { INTROS } from "./intros";
 import { loadingSkeleton, renderFetchError } from "./states";
 import { reasonText } from "./reasons";
 import { statePill, toneOf } from "./badges";
@@ -15,7 +16,6 @@ import {
   formatCooldown,
   formatUSD,
   link,
-  renderBreadcrumb,
   renderRoutineActions,
   renderRoutineBadges,
   renderRoutineMetrics,
@@ -259,19 +259,14 @@ export async function mountRoutineDetail(
   theme?: ThemeController,
 ): Promise<void> {
   const repo = `${owner}/${name}`;
-  const main = settingsFrame(app, `${repo} · ${routine}`, "/routines", theme, get);
-  document.title = `Maku · ${repo} · ${routine}`;
-
-  const crumbs = renderBreadcrumb([
-    { label: "Routines", href: "/routines" },
-    { label: `${repo} · ${routine}` },
-  ]);
+  const main = settingsFrame(app, `${repo} · ${routine}`, "/routines", theme, get,
+    { crumbs: [{ label: "Routines", href: "/routines" }, { label: `${repo} · ${routine}` }], intro: INTROS.routine });
   const notice = el("p", "", "routine-notice");
   notice.setAttribute("role", "status");
   notice.setAttribute("aria-live", "polite");
   notice.tabIndex = -1;
   const body = el("div", undefined, "routine-detail-body");
-  main.append(crumbs, notice, body);
+  main.append(notice, body);
 
   const load = async () => {
     body.replaceChildren(loadingSkeleton("Loading the routine"));
diff --git a/web/src/routine-editor.ts b/web/src/routine-editor.ts
index 97eb4609..5f286bec 100644
--- a/web/src/routine-editor.ts
+++ b/web/src/routine-editor.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { INTROS } from "./intros";
 import { loadingSkeleton, renderFetchError } from "./states";
 import { api, SignInRequired } from "./api";
 import { copyButton } from "./copy";
@@ -27,7 +28,6 @@ import {
   formatUSD,
   link,
   refusalCode,
-  renderBreadcrumb,
   safeHTTPSURL,
   type RoutineDetail,
 } from "./routines";
@@ -294,29 +294,19 @@ export async function mountRoutineEditor(
 ): Promise<void> {
   const repo = `${owner}/${name}`;
   const fromCatalog = new URLSearchParams(search).get("from") === "catalog";
-  const main = settingsFrame(app, `Configure · ${repo} · ${routine}`, fromCatalog ? "/routines/catalog" : "/routines", theme, get);
-  document.title = `Maku · Configure ${repo} · ${routine}`;
-
+  const here = `${repo} · ${routine}`;
   const crumbs = fromCatalog
-    ? renderBreadcrumb([
-        { label: "Routines", href: "/routines" },
-        { label: "Catalog", href: "/routines/catalog" },
-        { label: `${repo} · ${routine}` },
-      ])
-    : renderBreadcrumb([
-        { label: "Routines", href: "/routines" },
-        {
-          label: `${repo} · ${routine}`,
-          href: `/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/${encodeURIComponent(routine)}`,
-        },
-        { label: "Configure" },
-      ]);
+    ? [{ label: "Routines", href: "/routines" }, { label: "Catalog", href: "/routines/catalog" }, { label: here }]
+    : [{ label: "Routines", href: "/routines" },
+        { label: here, href: `/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/${encodeURIComponent(routine)}` },
+        { label: "Configure" }];
+  const main = settingsFrame(app, `Configure · ${here}`, fromCatalog ? "/routines/catalog" : "/routines", theme, get, { crumbs, intro: INTROS.routineEditor });
 
   const notice = el("p", "", "routine-notice");
   notice.setAttribute("role", "status");
   notice.setAttribute("aria-live", "polite");
   const body = el("div", undefined, "routine-editor-body");
-  main.append(crumbs, notice, body);
+  main.append(notice, body);
 
   const load = async () => {
     body.replaceChildren(loadingSkeleton("Loading the routine", 4));
diff --git a/web/src/routines.ts b/web/src/routines.ts
index dfa56828..d60f4c4c 100644
--- a/web/src/routines.ts
+++ b/web/src/routines.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { api, SignInRequired } from "./api";
-import { loadingSkeleton, renderFetchError } from "./states";
+import { emptyState, loadingSkeleton, renderFetchError } from "./states";
 import { span } from "./duration";
 import { plural, timeText, usd } from "./format";
 import { modeBadge, statePill, toneOf } from "./badges";
@@ -185,27 +185,6 @@ export function externalLink(rawURL: string | undefined, text: string, cls?: str
   return a;
 }
 
-export function renderBreadcrumb(crumbs: { label: string; href?: string }[]): HTMLElement {
-  const nav = el("nav", undefined, "routine-breadcrumb");
-  nav.setAttribute("aria-label", "Breadcrumb");
-  crumbs.forEach((c, idx) => {
-    const node = c.href ? link(c.href, c.label) : el("span", c.label);
-    if (!c.href) {
-      node.setAttribute("aria-current", "page");
-    }
-    if (idx < crumbs.length - 1) {
-      const item = el("span", undefined, "routine-breadcrumb-item");
-      const sep = el("span", "\u00A0/", "routine-breadcrumb-sep");
-      sep.setAttribute("aria-hidden", "true");
-      item.append(node, sep);
-      nav.append(item);
-    } else {
-      nav.append(node);
-    }
-  });
-  return nav;
-}
-
 export async function refusalCode(r: Response): Promise<string> {
   try {
     const body = (await r.json()) as { error?: unknown };
@@ -776,9 +755,13 @@ function syncOverviewQuery(params: { repo: string; state: string; mode: string;
   } catch { /* non-URL environment */ }
 }
 
+function noRoutine(app: HTMLElement, get: typeof fetch, theme?: ThemeController): void {
+  settingsFrame(app, "Routine not found", "/routines", theme, get, { crumbs: [{ label: "Routines", href: "/routines" }, { label: "Not found" }] })
+    .append(emptyState({ title: "No such routine", body: "The address names no routine." }));
+}
+
 async function mountOverview(app: HTMLElement, get: typeof fetch, theme?: ThemeController, search = ""): Promise<void> {
   const main = settingsFrame(app, "Routines", "/routines", theme, get);
-  document.title = "Maku routines";
   const notice = el("p", "", "routine-notice");
   notice.setAttribute("role", "status");
   notice.setAttribute("aria-live", "polite");
@@ -998,13 +981,7 @@ export async function mountRoutines(
       name = decodeURIComponent(editMatch[2]);
       routine = decodeURIComponent(editMatch[3]);
     } catch {
-      const main = settingsFrame(app, "Routines", "/routines", theme, get);
-      document.title = "Maku · Routine not found";
-      main.append(
-        renderBreadcrumb([{ label: "Routines", href: "/routines" }, { label: "Not found" }]),
-        el("p", "Invalid routine URL.", "notice"),
-      );
-      return;
+      return noRoutine(app, get, theme);
     }
     return mountRoutineEditor(app, owner, name, routine, get, theme, search);
   }
@@ -1018,13 +995,7 @@ export async function mountRoutines(
       name = decodeURIComponent(m[2]);
       routine = decodeURIComponent(m[3]);
     } catch {
-      const main = settingsFrame(app, "Routines", "/routines", theme, get);
-      document.title = "Maku · Routine not found";
-      main.append(
-        renderBreadcrumb([{ label: "Routines", href: "/routines" }, { label: "Not found" }]),
-        el("p", "Invalid routine URL.", "notice"),
-      );
-      return;
+      return noRoutine(app, get, theme);
     }
     return mountRoutineDetail(app, owner, name, routine, get, theme);
   }
diff --git a/web/src/settings.ts b/web/src/settings.ts
index 8bca04ad..cdcdb90e 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -17,13 +17,14 @@ import { grouped, plural } from "./format";
 import { filterField } from "./filter";
 import { decisionCounts, recentDecisions, type Recent } from "./decisions";
 import { reasonText } from "./reasons";
+import { INTROS, type Intro } from "./intros";
+import { type Crumb, mountShell } from "./shell";
 import { loadingSkeleton } from "./states";
 import { modeBadge, type StateTone, statePill, toneOf } from "./badges";
-import { mountBrand } from "./brand";
 import { fetchInstall, type InstallBrokerEnv, type InstallFactoryEnv, type InstallInfo } from "./install-banner";
-import { ensureSkipLink, mountPrimaryNav, mountSystemLink, type NavSection } from "./settingslink";
+import type { NavSection } from "./settingslink";
 import { approvalRuleHref, repoPath } from "./summary";
-import { mountThemeButton, type ThemeController } from "./theme";
+import type { ThemeController } from "./theme";
 
 export type { InstallBrokerEnv, InstallFactoryEnv, InstallInfo };
 
@@ -174,27 +175,6 @@ function link(href: string, text: string): HTMLAnchorElement {
   return a;
 }
 
-// breadcrumb renders a shared <nav class="breadcrumb" aria-label="Breadcrumb"> trail.
-export function breadcrumb(items: [label: string, href?: string][]): HTMLElement {
-  const nav = el("nav", undefined, "breadcrumb");
-  nav.setAttribute("aria-label", "Breadcrumb");
-  items.forEach(([label, href], i) => {
-    if (i > 0) {
-      const sep = el("span", "/", "breadcrumb-sep");
-      sep.setAttribute("aria-hidden", "true");
-      nav.append(sep);
-    }
-    if (href) {
-      nav.append(link(href, label));
-    } else {
-      const cur = el("span", label);
-      cur.setAttribute("aria-current", "page");
-      nav.append(cur);
-    }
-  });
-  return nav;
-}
-
 // Sub-section tabs shared across Policies and Routines pages.
 const POLICY_TABS: [href: string, label: string][] = [
   ["/policies", "Repositories"],
@@ -253,31 +233,26 @@ export function sectionNav(current: Section, get: typeof fetch = fetch): HTMLEle
   return nav;
 }
 
-// settingsFrame is a section page's chrome (Policies, Routines, System): the header (brand, title,
-// primary nav, System gear icon, theme button), the section sub-tabs when applicable, then main.
-export function settingsFrame(app: HTMLElement, title: string, section: Section, theme?: ThemeController, get: typeof fetch = fetch): HTMLElement {
-  document.title = `${title} \u00b7 Maku`;
-  ensureSkipLink("main");
-  const primary = primarySectionOf(section);
-  const header = el("header", undefined, "page-header");
-  mountBrand(header);
-  header.append(el("h1", title, "page-title"));
-  const headerActions = el("div", undefined, "header-actions");
-  mountPrimaryNav(headerActions, primary, get);
-  mountSystemLink(headerActions, "/system", primary === "system");
-  if (theme) mountThemeButton(headerActions, theme);
-  header.append(headerActions);
-  const main = el("main", undefined, "settings");
-  main.id = "main";
+// The sentence of each section's first page; a page below it names its own.
+const SECTION_INTROS: Record<Section, Intro> = {
+  "/policies": INTROS.policies,
+  "/policies/evidence": INTROS.evidence,
+  "/policies/approval-memory": INTROS.approvalMemory,
+  "/routines": INTROS.routines,
+  "/routines/catalog": INTROS.catalog,
+  "/system": INTROS.system,
+};
+
+// settingsFrame is a section page's shell (Policies, Routines, System) with the section's tabs. crumbs
+// lead to a page below the section's first; it returns the empty main.
+export function settingsFrame(app: HTMLElement, title: string, section: Section, theme?: ThemeController, get: typeof fetch = fetch,
+  opts: { crumbs?: Crumb[]; intro?: Intro } = {}): HTMLElement {
   const nav = sectionNav(section, get);
-  if (!nav) {
-    app.replaceChildren(header, main);
-    return main;
-  }
-  app.replaceChildren(header, nav, main);
+  const { main } = mountShell(app, { section: primarySectionOf(section), title, theme, get, crumbs: opts.crumbs, intro: opts.intro ?? SECTION_INTROS[section], tabs: nav ?? undefined });
+  main.className = "settings";
   // A phone's row scrolls sideways: the current tab starts in view, never past the edge.
-  const cur = nav.querySelector<HTMLElement>('[aria-current="page"]');
-  if (cur && cur.offsetLeft + cur.offsetWidth > nav.clientWidth) nav.scrollLeft = cur.offsetLeft + cur.offsetWidth - nav.clientWidth + 24; // clear of the fade
+  const cur = nav?.querySelector<HTMLElement>('[aria-current="page"]');
+  if (nav && cur && cur.offsetLeft + cur.offsetWidth > nav.clientWidth) nav.scrollLeft = cur.offsetLeft + cur.offsetWidth - nav.clientWidth + 24; // clear of the fade
   return main;
 }
 
@@ -834,9 +809,9 @@ async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
 }
 
 async function repositoryPage(app: HTMLElement, repository: string, get: typeof fetch, theme?: ThemeController) {
-  const main = settingsFrame(app, repository, "/policies", theme, get);
-  const crumb = breadcrumb([["Policies", "/policies"], [repository]]);
-  main.replaceChildren(crumb, loadingSkeleton("Loading repository policies"));
+  const main = settingsFrame(app, repository, "/policies", theme, get,
+    { crumbs: [{ label: "Policies", href: "/policies" }, { label: repository }], intro: INTROS.repository });
+  main.replaceChildren(loadingSkeleton("Loading repository policies"));
   let page: RepositoryPage;
   try {
     const [pages, policySpecs] = await Promise.all([
@@ -847,7 +822,7 @@ async function repositoryPage(app: HTMLElement, repository: string, get: typeof
     if (pages[0] instanceof Error) throw pages[0];
     page = pages[0];
     page.policySpecs = policySpecs;
-  } catch (e) { failed(main, e); main.prepend(crumb); return; }
+  } catch (e) { failed(main, e); return; }
   // The recent decisions, a GitHub search of seconds, fill their section once the page is drawn.
   const recent = readRecent(page, repository, get);
   const reload = () => void repositoryPage(app, repository, get, theme);
@@ -856,7 +831,7 @@ async function repositoryPage(app: HTMLElement, repository: string, get: typeof
   say.setAttribute("aria-live", "polite");
   const r = page.report;
   const state = policyState(r);
-  main.replaceChildren(crumb, policyHeader(r), modeLegend(), say);
+  main.replaceChildren(policyHeader(r), modeLegend(), say);
   const file = fileLine(r);
   const headerShowsDrift = state === "central" && !file.prominent && file.text.includes("differs from")
     && conditionWords(servingStatus(r)).some((c) => c.word.startsWith("Not in sync") && c.tone === "warn");
@@ -1049,16 +1024,12 @@ function verdictSummary(d: Decision): { label: string; tone: StateTone; reason:
 }
 
 async function timelinePage(app: HTMLElement, repository: string, pr: number, get: typeof fetch, theme?: ThemeController) {
-  const main = settingsFrame(app, `${repository} #${pr}: decisions`, "/policies", theme, get);
-  const crumb = breadcrumb([
-    ["Policies", "/policies"],
-    [repository, `/policies/${repoPath(repository)}`],
-    [`PR #${pr}`],
-  ]);
-  main.replaceChildren(crumb, loadingSkeleton("Loading decision timeline", 2));
+  const main = settingsFrame(app, `${repository} #${pr}: decisions`, "/policies", theme, get, { intro: INTROS.decisions,
+    crumbs: [{ label: "Policies", href: "/policies" }, { label: repository, href: `/policies/${repoPath(repository)}` }, { label: `PR #${pr}` }] });
+  main.replaceChildren(loadingSkeleton("Loading decision timeline", 2));
   try {
     const t = await read<Timeline>(`/api/policy/repositories/${repository}/decisions/${pr}`, get);
-    main.replaceChildren(crumb);
+    main.replaceChildren();
     for (const url of t.unread ?? []) {
       const note = el("p", "Somebody edited a comment of the factory, and what the factory wrote cannot be read. A decision may be missing here: ");
       note.append(link(url, "the comment"));
@@ -1101,5 +1072,5 @@ async function timelinePage(app: HTMLElement, repository: string, pr: number, ge
       sec.append(links, stepsTable, el("h3", "Bound to"), revTable);
       main.append(sec);
     }
-  } catch (e) { failed(main, e); main.prepend(crumb); }
+  } catch (e) { failed(main, e); }
 }
diff --git a/web/src/shell.ts b/web/src/shell.ts
index b6c39bd1..da5b7636 100644
--- a/web/src/shell.ts
+++ b/web/src/shell.ts
@@ -1,11 +1,12 @@
 // SPDX-License-Identifier: Apache-2.0
 
-// The page shell the Rooms list and the project pages share: the skip link, the header (brand,
-// title, primary navigation, System link, theme button), an optional breadcrumb and an empty main.
-// Routines, Policies, Learning, System and the room page build their own headers.
+// The page shell every page but the room has: the skip link, the header (brand, title, primary
+// navigation, System link, theme button), an optional breadcrumb, a section's tabs, the page's one
+// sentence with its docs link, and an empty main.
 
 import { mountBrand } from "./brand";
-import { breadcrumb } from "./settings";
+import type { Intro } from "./intros";
+import { outLink } from "./links";
 import { ensureSkipLink, mountPrimaryNav, mountSystemLink, type NavSection } from "./settingslink";
 import { mountThemeButton, type ThemeController } from "./theme";
 
@@ -18,8 +19,37 @@ export interface ShellOptions {
   crumbs?: Crumb[];           // breadcrumb above the title; the last crumb has no href
   get?: typeof fetch;         // passed to mountPrimaryNav
   theme?: ThemeController;
+  tabs?: HTMLElement;         // the section's tabs, on the header band
+  intro?: Intro;              // the sentence under the title, and its docs link
 }
 
+// breadcrumb is the trail above a title; its last step is the current page.
+export function breadcrumb(items: [label: string, href?: string][]): HTMLElement {
+  const nav = document.createElement("nav");
+  nav.className = "breadcrumb";
+  nav.setAttribute("aria-label", "Breadcrumb");
+  items.forEach(([label, href], i) => {
+    const step = document.createElement(href ? "a" : "span");
+    step.textContent = label;
+    if (step instanceof HTMLAnchorElement) step.href = href!;
+    else step.setAttribute("aria-current", "page");
+    if (i === items.length - 1) { nav.append(step); return; }
+    // A step and its slash wrap together: no line ends or starts with a lone "/".
+    const pair = document.createElement("span");
+    pair.className = "breadcrumb-step";
+    const sep = document.createElement("span");
+    sep.className = "breadcrumb-sep";
+    sep.textContent = "/";
+    sep.setAttribute("aria-hidden", "true");
+    pair.append(step, sep);
+    nav.append(pair);
+  });
+  return nav;
+}
+
+// tabTitle is a page's browser tab: the page, then Maku, and first how many things need you.
+export const tabTitle = (page: string, needs = 0): string => `${needs > 0 ? `(${needs}) ` : ""}${page} \u00b7 Maku`;
+
 // What a page fills in: main is empty and the page's own, to class and to fill.
 export interface Shell { header: HTMLElement; main: HTMLElement }
 
@@ -27,8 +57,9 @@ export interface Shell { header: HTMLElement; main: HTMLElement }
 // the brand, the h1, the primary nav, the System link, the theme button) and an empty main
 // element, makes sure the page has its skip link to main, and returns both. The breadcrumb is the
 // header's first child, so that it reads above the title and survives whatever the page does to
-// main. The tab's title is the page's to set.
+// main. The tab's title is the page's; a page that counts what needs you sets it again (tabTitle).
 export function mountShell(app: HTMLElement, opts: ShellOptions): Shell {
+  document.title = tabTitle(opts.title);
   ensureSkipLink("main");
   const header = document.createElement("header");
   header.className = "page-header";
@@ -46,6 +77,13 @@ export function mountShell(app: HTMLElement, opts: ShellOptions): Shell {
   header.append(headerActions);
   const main = document.createElement("main");
   main.id = "main";
-  app.replaceChildren(header, main);
+  const above: HTMLElement[] = opts.tabs ? [header, opts.tabs] : [header];
+  if (opts.intro) {
+    const p = document.createElement("p");
+    p.className = "page-intro";
+    p.append(`${opts.intro.text} `, outLink("Docs", opts.intro.docs));
+    above.push(p);
+  }
+  app.replaceChildren(...above, main);
   return { header, main };
 }
diff --git a/web/src/skills.ts b/web/src/skills.ts
index 9e337a97..02021b03 100644
--- a/web/src/skills.ts
+++ b/web/src/skills.ts
@@ -7,6 +7,7 @@
 
 import { SignInRequired } from "./api";
 import { el, labelled } from "./controls";
+import { breadcrumb } from "./shell";
 import { renderFetchError } from "./states";
 import { absoluteTime as fmtTime, plural, timeEl } from "./format";
 import { icon } from "./icons";
@@ -14,7 +15,6 @@ import { statePill } from "./badges";
 import { outLink } from "./links";
 import { personOf } from "./person";
 import { markdown } from "./render";
-import { breadcrumb } from "./settings";
 import { renderRecommended } from "./skill-recs";
 import { actOnSkill, fetchRecommendations, fetchSkill, fetchSkills, type SkillDetailResponse, type SkillView, type SkillViewer } from "./skills-api";
 
diff --git a/web/src/strip.ts b/web/src/strip.ts
index 0fb9c12f..7ee55f90 100644
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -11,6 +11,7 @@
 // be agent- or human-written: all of it enters the DOM as text.
 
 import { outLink } from "./links";
+import { tabTitle } from "./shell";
 import type { Snapshot, Viewer } from "./conn";
 import { el } from "./controls";
 import { copyButton } from "./copy";
@@ -407,9 +408,10 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
         trail.hidden = trailList.childElementCount === 0;
         shown.crumbs = crumbsKey;
       }
-      document.title = phase ? `${text} · ${phase} · Maku` : `${text} · Maku`;
       const { now: latest, sealedBy, needs, approvals: _pend, pulse: beat, ...rest } = i;
       const status = statusOf(i, t);
+      const tabWords = status.words || phase;
+      document.title = tabTitle(tabWords ? `${text} · ${tabWords}` : text, i.needs);
       const headKey = JSON.stringify([rest.summary?.status.spend, rest.summary?.status.spendFinal, rest.summary?.status.budget,
         rest.summary?.status.state, rest.summary?.status.phase, rest.summary?.status.policy, rest.summary?.status.issue?.labelledBy,
         rest.summary?.status.issue?.author, rest.snap?.you, rest.snap?.author, rest.presence]);
diff --git a/web/src/view.ts b/web/src/view.ts
index e4e91d77..2073e5a3 100644
--- a/web/src/view.ts
+++ b/web/src/view.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { INTROS } from "./intros";
 import { copyButton } from "./copy";
 import { plural } from "./format";
 import { api, nav, SignInRequired } from "./api";
@@ -11,7 +12,7 @@ import {
   cell, matchesQuery, readSort, renderRoomsTable, rowCells, rowNeedType, sortRooms, storeSort,
   type RoomRow, type RoomSort,
 } from "./rooms-table";
-import { mountShell } from "./shell";
+import { mountShell, tabTitle } from "./shell";
 import type { ThemeController } from "./theme";
 import { canonicalRepository, uniqueRepositories } from "./repository";
 import { addTaskRepositories, newTaskForm, offerServedRepositories, prefillTaskProject } from "./newtask";
@@ -128,7 +129,7 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
   // list reads live Room objects, and the factory deletes a task's Room once it ends.
   let closedN = 0;
 
-  const { main } = mountShell(app, { section: "rooms", title: "Rooms", get, theme });
+  const { main } = mountShell(app, { section: "rooms", title: "Rooms", intro: INTROS.rooms, get, theme });
   main.className = "rooms-main";
 
   const check = (name: string, label: string, on?: boolean) => {
@@ -319,7 +320,7 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
     showProject(rows);
     showHint();
     const needing = rows.filter((r) => (r.needsYou ?? 0) > 0).length;
-    document.title = needing > 0 ? `(${needing}) Maku rooms` : "Maku rooms";
+    document.title = tabTitle("Rooms", needing);
     const now = new Date();
     const chosenType = !needTypeFilter.hidden ? needTypeFilter.value : "";
     const visible = chosenType ? rows.filter((r) => rowNeedType(r) === chosenType) : rows;
diff --git a/website/content/docs/use/interfaces/web-ui.md b/website/content/docs/use/interfaces/web-ui.md
index 651b43d7..e4f181e6 100644
--- a/website/content/docs/use/interfaces/web-ui.md
+++ b/website/content/docs/use/interfaces/web-ui.md
@@ -56,7 +56,7 @@ to sort, or type in **Search rooms** (issue, title, repository or room id).
 
 A room in a project shows its project chip, and `/?project=<id>` keeps one project's rooms. The
 list refreshes every 10 seconds (slower in a background tab), and the tab title counts the rooms
-that need you: `(2) Maku rooms`. An install with an unsafe setting shows a banner above the list
+that need you: `(2) Rooms · Maku`. An install with an unsafe setting shows a banner above the list
 ([codes]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}})).
 
 ### New task and Investigate with an agent {#new-task-and-investigate-with-an-agent}
diff --git a/website/content/docs/use/workflow/following-and-steering.md b/website/content/docs/use/workflow/following-and-steering.md
index 969cff3c..35d8d423 100644
--- a/website/content/docs/use/workflow/following-and-steering.md
+++ b/website/content/docs/use/workflow/following-and-steering.md
@@ -20,7 +20,7 @@ You do not have to watch. Each place you started from tells you when a task need
 | Slack | A few lines in the thread: started, needs you, pull request opened, and one end line edited in place | Reply `status`, `needs me`, `what changed`, `the pull request` |
 | Your coding agent | `wait`, in the background, speaks up when the task needs you, opens a pull request or ends | `/maku task`, `/maku inbox` |
 | The web UI or GitHub | Comments on the issue, and GitHub's own notifications | The room link in the first comment |
-| Anywhere | The room list's tab title counts the rooms that need you: `(2) Maku rooms` | `maku needs` in a terminal |
+| Anywhere | The room list's tab title counts the rooms that need you: `(2) Rooms · Maku` | `maku needs` in a terminal |
 
 ## The room list {#the-room-list}
 
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/assets.test.ts test/brand-style.test.ts test/projects.test.ts test/routine-editor.test.ts test/routines.test.ts test/shell.test.ts test/strip.test.ts test/view.test.ts)
```

Expected:

```text
Tests 262 passed (262)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/index.html web/src/intros.ts web/src/lessons.ts web/src/policy-page.ts web/src/projects.ts web/src/routine-catalog.ts web/src/routine-detail.ts web/src/routine-editor.ts web/src/routines.ts web/src/settings.ts web/src/shell.ts web/src/skills.ts web/src/strip.ts web/src/view.ts web/test/assets.test.ts web/test/brand-style.test.ts web/test/projects.test.ts web/test/routine-editor.test.ts web/test/routines.test.ts web/test/shell.test.ts web/test/strip.test.ts web/test/view.test.ts website/content/docs/use/interfaces/web-ui.md website/content/docs/use/workflow/following-and-steering.md internal/humanapi/ui/dist
git commit -m "refactor(web): give every page the same shell, title and one sentence"
```

### Task 12: Every filter in the address

**Requirement:** S8. A filter was lost on reload on most lists.

The room's Team tab is not a filter: it stays out of the address.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/approval-memory.ts`
- Modify: `web/src/filter.ts`
- Modify: `web/src/lessons.ts`
- Modify: `web/src/projects.ts`
- Create: `web/src/query.ts`
- Modify: `web/src/routine-catalog.ts`
- Modify: `web/src/routines.ts`
- Modify: `web/src/settings.ts`
- Modify: `web/src/view.ts`
- Test: `web/test/one-form.test.ts`
- Create: `web/test/query.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: `query.ts`: `readQuery(key)`, `syncQuery(values)`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/one-form.test.ts b/web/test/one-form.test.ts
index 56d90c65..c201012b 100644
--- a/web/test/one-form.test.ts
+++ b/web/test/one-form.test.ts
@@ -14,6 +14,7 @@ const rules: [what: string, pattern: RegExp, home: string[]][] = [
   ["a link out of the app", /target(: | = )"_blank"/, ["links.ts", "render.ts"]],
   ["a hand-made state or mode pill", /"(state-pill|mode-badge)"/, ["badges.ts", "class-card.ts", "settings.ts"]],
   ["a hand-made skeleton", /"sk-msg"/, ["states.ts", "room.ts", "view.ts"]],
+  ["a filter written into the address by hand", /searchParams\.(set|delete)|new URLSearchParams\(location\.search\)/, ["query.ts", "room.ts", "view.ts", "main.ts"]],
   ["a count that agrees by hand", /=== 1 \? ""|(const|function) plural\b/, ["format.ts"]],
 ];
 
diff --git a/web/test/query.test.ts b/web/test/query.test.ts
new file mode 100644
index 00000000..563fb248
--- /dev/null
+++ b/web/test/query.test.ts
@@ -0,0 +1,72 @@
+import { afterEach, describe, expect, it } from "vitest";
+import { mountApprovalMemory } from "../src/approval-memory";
+import { mountLessonsPage } from "../src/lessons";
+import { readQuery, syncQuery } from "../src/query";
+import { mountRoutineCatalog } from "../src/routine-catalog";
+import { mountSettings } from "../src/settings";
+
+afterEach(() => history.replaceState(null, "", "/"));
+
+describe("syncQuery", () => {
+  it("sets, removes the empty, keeps what it does not name, the hash and the history state", () => {
+    history.replaceState({ back: 1 }, "", "/policies?theme=dark&q=old#run=x");
+    syncQuery({ q: "a b", status: "", state: undefined });
+    expect(location.pathname + location.search + location.hash).toBe("/policies?theme=dark&q=a+b#run=x");
+    expect(history.state).toEqual({ back: 1 });
+    expect([readQuery("q"), readQuery("status")]).toEqual(["a b", ""]);
+    syncQuery({ q: "" });
+    expect(location.search).toBe("?theme=dark");
+  });
+});
+
+const answers = (byPath: Record<string, unknown>) => ((url: string) => {
+  const hit = Object.keys(byPath).find((k) => String(url).startsWith(k));
+  return Promise.resolve(new Response(JSON.stringify(hit ? byPath[hit] : {}), { status: 200 }));
+}) as unknown as typeof fetch;
+
+describe("a page's filters come back with its address", () => {
+  it("approval memory", async () => {
+    history.replaceState(null, "", "/policies/approval-memory?q=docs&status=active");
+    const seen: string[] = [];
+    const get = ((url: string) => { seen.push(String(url)); return Promise.resolve(new Response('{"grants":[]}', { status: 200 })); }) as unknown as typeof fetch;
+    const root = document.createElement("main");
+    mountApprovalMemory(root, get);
+    expect(seen[0]).toBe("/api/approval-memory/grants?q=docs&status=active");
+    const status = root.querySelector<HTMLSelectElement>('select[name="status"]')!;
+    status.value = "";
+    status.dispatchEvent(new Event("change"));
+    expect(location.search).toBe("?q=docs");
+  });
+
+  it("the routine catalog", async () => {
+    history.replaceState(null, "", "/routines/catalog?repo=acme%2Fweb&q=links");
+    const app = document.createElement("div");
+    const routine = (name: string) => ({ name, description: "", catalog: true, requires: [], egress: [], consumers: [], consumerCount: 0, breaker: {} });
+    await mountRoutineCatalog(app, answers({ "/api/routines/catalog": { repositories: ["acme/api", "acme/web"], capabilities: [],
+      routines: [routine("dead-links"), routine("renovate-red")], upkeepDailyUSD: 1, uiWrite: false } }));
+    expect(app.querySelector<HTMLSelectElement>('select[name="targetRepository"]')?.value).toBe("acme/web");
+    expect([...app.querySelectorAll<HTMLElement>(".routine-catalog-grid > *")].map((c) => c.hidden)).toEqual([false, true]);
+    expect(location.search).toBe("?repo=acme%2Fweb&q=links");
+  });
+
+  it("evidence", async () => {
+    history.replaceState(null, "", "/policies/evidence?status=live&q=docs");
+    const app = document.createElement("div");
+    await mountSettings(app, "/policies/evidence", answers({ "/api/policy/repositories": { repositories: [] } }));
+    expect(app.querySelector<HTMLInputElement>('input[name="q"]')?.value).toBe("docs");
+    expect(app.querySelector('button[data-status="live"]')?.getAttribute("aria-pressed")).toBe("true");
+    app.querySelector<HTMLButtonElement>('button[data-status="all"]')!.click();
+    expect(location.search).toBe("?q=docs");
+  });
+
+  it("learning", async () => {
+    history.replaceState(null, "", "/learning?repo=acme/web&state=suspended");
+    const app = document.createElement("div");
+    await mountLessonsPage(app, answers({ "/api/lessons": { enabled: true, lessons: [], viewer: {} }, "/api/handoffs/repositories": { repositories: ["acme/web"] } }));
+    const state = app.querySelector<HTMLSelectElement>('select[name="state"]')!;
+    expect(state.value).toBe("suspended");
+    state.value = "all";
+    state.dispatchEvent(new Event("change"));
+    expect(location.search).toBe("?repo=acme%2Fweb");
+  });
+});
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/one-form.test.ts test/query.test.ts)
```

Expected:

```text
FAIL  test/one-form.test.ts > one form for one thing > a filter written into the address by hand
FAIL  test/query.test.ts  (its new import does not exist yet)
Tests 1 failed | 8 passed (9)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 06ce283d..cc6d2acb 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -529,6 +529,10 @@ section's tabs, one sentence with a docs link (`intros.ts`), then main. The tab
 The shell stays around each (`web/src/states.ts`): `loadingSkeleton` says what is loading; `emptyState`
 says what the thing is and how to get one; `renderFetchError` is the message beside a real Retry button.
 
+### Filters
+A filter lives in the address: `readQuery` and `syncQuery` (`web/src/query.ts`), so a reload, Back and a
+shared link keep it.
+
 ### Reasons and refusals
 A code never reaches the reader alone: `reasonText` (`web/src/reasons.ts`, generated) says it, from the
 factory's table or from `refusals.ts`; one it has no words for reads "Something this page does not know
diff --git a/web/src/app.css b/web/src/app.css
index 759f02ad..28943c19 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1100,7 +1100,7 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .more-items [role="menuitem"] { display: block; width: 100%; text-align: left; border: 0; background: transparent; font-weight: 400; padding: 0 10px; }
 .more-items [role="menuitem"]:hover, .more-items [role="menuitem"]:focus-visible { background: color-mix(in srgb, var(--primary) 8%, var(--card)); }
 /* The search box filters the loaded rows; it gives way on a phone. */
-.list-tools .room-search { min-height: var(--hit); box-sizing: border-box; flex: 1 1 22em; max-width: 28em; min-width: 10em; }
+.list-tools .room-search { min-height: var(--hit); box-sizing: border-box; flex: 1 1 14em; max-width: 28em; min-width: 10em; }
 /* The auto-refresh: when it last read the list, the interval and the pause, before More. */
 .list-tools .refresh { display: inline-flex; gap: 8px; align-items: center; margin-left: auto; }
 .list-tools .refresh + .more-menu { margin-left: 0; }
@@ -1113,7 +1113,7 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .rooms th .sort-arrow { display: inline-block; min-width: 1ch; }
 .refresh-status { color: var(--muted-foreground); font-size: var(--text-small); font-variant-numeric: tabular-nums; }
 .refresh-status[data-failed] { color: var(--destructive-text); }
-.refresh-pause { padding: 0 10px; }
+.refresh-pause { display: inline-flex; gap: 6px; align-items: center; padding: 0 10px; white-space: nowrap; }
 table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collapse; background: var(--card); border: 1px solid var(--border); border-radius: var(--radius-md); overflow: hidden; }
 .rooms th, .rooms td { text-align: left; padding: 8px 12px; border-bottom: 1px solid var(--border); vertical-align: baseline; font-variant-numeric: tabular-nums; }
 .rooms tbody tr:last-child td { border-bottom: 0; }
@@ -1685,6 +1685,7 @@ main.settings.approval-memory > p { max-width: 56ch; }
 .page-intro { margin: 12px 16px; max-width: 72ch; color: var(--muted-foreground); font-size: var(--text-small); }
 .page-intro a { color: var(--link); }
 .section-nav + .page-intro { margin-top: 0; }
+.page-intro { padding: 0 16px; } /* on main's own inset */
 .state-pill {
   display: inline-flex; align-items: center; gap: 4px; padding: 2px 10px;
   border-radius: var(--radius-pill); font-size: var(--text-small); font-weight: 500; white-space: nowrap;
diff --git a/web/src/approval-memory.ts b/web/src/approval-memory.ts
index 638110e9..4bc890ce 100644
--- a/web/src/approval-memory.ts
+++ b/web/src/approval-memory.ts
@@ -6,6 +6,7 @@
 // broker decides who may do what (MP17): a refused action comes back as its bounded code, shown
 // as is. Every string is a maintainer's or the broker's, so all of it enters the DOM as text.
 
+import { readQuery, syncQuery } from "./query";
 import { explain } from "./settings-api";
 import { type StateTone, statePill } from "./badges";
 import { api } from "./api";
@@ -411,7 +412,9 @@ export function mountApprovalMemory(root: HTMLElement, get: typeof fetch = fetch
   search.setAttribute("aria-label", "Search rules");
   const status = el("select", { name: "status" });
   status.setAttribute("aria-label", "Filter by status");
+  search.value = readQuery("q");
   status.append(el("option", { value: "", textContent: "any status" }), ...statuses.map((s) => el("option", { value: s, textContent: s })));
+  status.value = statuses.includes(readQuery("status")) ? readQuery("status") : "";
   const exportLink = el("a", { href: "/api/approval-memory/export", textContent: "Export as YAML" });
   const note = el("p", { className: "grants-note" });
   note.setAttribute("role", "status");
@@ -440,6 +443,7 @@ export function mountApprovalMemory(root: HTMLElement, get: typeof fetch = fetch
     clearTimeout(searchTimer);
     searchTimer = undefined;
     const reqSeq = ++seq;
+    syncQuery({ q: search.value.trim(), status: status.value });
     try {
       const l = await fetchGrants(search.value.trim(), status.value, get);
       if (reqSeq !== seq) return;
diff --git a/web/src/filter.ts b/web/src/filter.ts
index c8e6c2f7..969a6464 100644
--- a/web/src/filter.ts
+++ b/web/src/filter.ts
@@ -3,6 +3,7 @@
 // A filter field over a list the page already drew: a table's rows, a page's class cards. The query
 // lives in `?q=` so a filtered page can be shared and survives a reload.
 
+import { readQuery, syncQuery } from "./query";
 import { plural } from "./format";
 
 const MIN_ITEMS = 4; // fewer than that is nothing to filter
@@ -21,8 +22,7 @@ export function filterField<T extends HTMLElement>(opts: {
   box.className = "filter";
   if (opts.items().length < MIN_ITEMS) {
     // No field to show it: a query carried over from a longer list would only mislead a shared link.
-    const u = new URL(location.href);
-    if (u.searchParams.has("q")) { u.searchParams.delete("q"); history.replaceState(history.state, "", u); }
+    syncQuery({ q: "" });
     return { box, apply: () => {} };
   }
 
@@ -30,7 +30,7 @@ export function filterField<T extends HTMLElement>(opts: {
   input.type = "search";
   input.id = `filter-${Math.random().toString(36).slice(2, 8)}`;
   input.autocomplete = "off";
-  input.value = new URLSearchParams(location.search).get("q") ?? "";
+  input.value = readQuery("q");
   const label = document.createElement("label");
   label.htmlFor = input.id;
   label.textContent = opts.label;
@@ -61,9 +61,7 @@ export function filterField<T extends HTMLElement>(opts: {
       clear.onclick = () => { input.value = ""; apply(); input.focus(); };
       empty.append(`No ${opts.noun[0]} matches "${input.value.trim()}". `, clear);
     }
-    const u = new URL(location.href);
-    if (input.value) u.searchParams.set("q", input.value); else u.searchParams.delete("q");
-    history.replaceState(history.state, "", u);
+    syncQuery({ q: input.value });
   };
 
   input.addEventListener("input", apply);
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index 699c96a0..8c36327a 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -4,6 +4,7 @@
 // and resume lessons, and explains how to enable learning when it is off.
 // Every untrusted string enters the DOM via textContent only.
 
+import { syncQuery } from "./query";
 import { SignInRequired } from "./api";
 import { button, el, labelled, named } from "./controls";
 import {
@@ -689,14 +690,16 @@ export async function mountLessonsPage(
     }
   };
 
+  const sync = () => syncQuery({ repo: currentRepo, state: currentState === "all" ? "" : currentState, skill: currentSkill });
   repoSelect.onchange = () => {
     currentRepo = repoSelect.value;
     codifyPRUrls.clear();
-    currentSkill = ""; renderTabs();
+    currentSkill = ""; sync(); renderTabs();
     void load();
   };
   stateSelect.onchange = () => {
     currentState = stateSelect.value;
+    sync();
     void load();
   };
   manualForm.onsubmit = (ev) => {
@@ -706,7 +709,7 @@ export async function mountLessonsPage(
     currentRepo = val;
     codifyPRUrls.clear();
     manualInput.value = "";
-    currentSkill = ""; renderTabs();
+    currentSkill = ""; sync(); renderTabs();
     void load();
   };
 
diff --git a/web/src/projects.ts b/web/src/projects.ts
index 76bbad3b..4f6e8c18 100644
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -5,6 +5,7 @@
 // and its sub-issues as the broker filtered them for this viewer: the pages group and report, and
 // start nothing. Titles come from GitHub and are set as text, never as markup.
 
+import { readQuery, syncQuery } from "./query";
 import { outLink } from "./links";
 import { plural, usd } from "./format";
 import { api, SignInRequired } from "./api";
@@ -93,7 +94,7 @@ function indexRow(row: ProjectRow): HTMLTableRowElement {
 export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch, theme?: ThemeController,
   refresh: AutoRefreshOptions = {}): Promise<void> {
   const shell = mountShell(app, { section: "projects", title: "Projects", intro: INTROS.projects, get, theme });
-  const closed = el("input", { type: "checkbox", name: "closed", checked: new URLSearchParams(location.search).get("closed") === "1" });
+  const closed = el("input", { type: "checkbox", name: "closed", checked: readQuery("closed") === "1" });
   const closedLabel = el("label");
   closedLabel.append(closed, " Closed");
   const notice = el("span", { className: "notice" });
@@ -155,11 +156,7 @@ export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch,
   };
   // click, not change: a checkbox's change event needs a connected element; click fires either way.
   closed.addEventListener("click", () => {
-    const p = new URLSearchParams(location.search);
-    if (closed.checked) p.set("closed", "1");
-    else p.delete("closed");
-    const qs = p.toString();
-    try { history.replaceState(null, "", qs ? `${location.pathname}?${qs}` : location.pathname); } catch { /* restricted origin */ }
+    syncQuery({ closed: closed.checked ? "1" : "" });
     void refetch();
   });
   mountAutoRefresh(tools, refetch, refresh);
diff --git a/web/src/query.ts b/web/src/query.ts
new file mode 100644
index 00000000..618c9940
--- /dev/null
+++ b/web/src/query.ts
@@ -0,0 +1,19 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// A page's filters live in its address: a reload, Back and a shared link all keep them.
+
+export function readQuery(key: string): string {
+  return new URLSearchParams(location.search).get(key)?.trim() ?? "";
+}
+
+// syncQuery writes values in place, no new history entry; an empty one goes, and a key it does not
+// name stays. It touches nothing when the address already says so.
+export function syncQuery(values: Record<string, string | undefined>): void {
+  const u = new URL(location.href);
+  for (const [k, v] of Object.entries(values)) {
+    if (v) u.searchParams.set(k, v);
+    else u.searchParams.delete(k);
+  }
+  if (u.href === location.href) return;
+  try { history.replaceState(history.state, "", u); } catch { /* an origin that forbids it */ }
+}
diff --git a/web/src/routine-catalog.ts b/web/src/routine-catalog.ts
index 0f132c12..d5084eba 100644
--- a/web/src/routine-catalog.ts
+++ b/web/src/routine-catalog.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { readQuery, syncQuery } from "./query";
 import { loadingSkeleton, renderFetchError } from "./states";
 import { api, SignInRequired } from "./api";
 import {
@@ -301,6 +302,7 @@ export async function mountRoutineCatalog(
         repoSelect.append(opt);
       }
     }
+    if (resp.repositories.includes(readQuery("repo"))) repoSelect.value = readQuery("repo");
     pickerLabel.append(repoSelect);
 
     const searchInput = el("input", undefined, "routine-catalog-search");
@@ -310,6 +312,7 @@ export async function mountRoutineCatalog(
     searchInput.placeholder = "Filter catalog routines…";
     searchInput.setAttribute("aria-label", "Filter catalog routines");
 
+    searchInput.value = readQuery("q");
     pickerRow.append(pickerLabel, searchInput);
 
     const metaBar = el("div", undefined, "routine-catalog-meta");
@@ -363,6 +366,7 @@ export async function mountRoutineCatalog(
     emptyMsg.hidden = true;
 
     const applySearch = () => {
+      syncQuery({ q: searchInput.value.trim() });
       const words = searchInput.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
       let visible = 0;
       for (const c of cards) {
@@ -400,10 +404,12 @@ export async function mountRoutineCatalog(
     document.addEventListener("keydown", slashHandler);
 
     repoSelect.onchange = () => {
+      syncQuery({ repo: repoSelect.value });
       updateRepoStatus();
       for (const c of cards) c.syncRepo();
     };
     updateRepoStatus();
+    applySearch();
 
     body.replaceChildren(controls, grid, emptyMsg);
   };
diff --git a/web/src/routines.ts b/web/src/routines.ts
index d60f4c4c..2b2e2eb8 100644
--- a/web/src/routines.ts
+++ b/web/src/routines.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { syncQuery } from "./query";
 import { api, SignInRequired } from "./api";
 import { emptyState, loadingSkeleton, renderFetchError } from "./states";
 import { span } from "./duration";
@@ -743,18 +744,6 @@ function renderOverviewCard(
   return card;
 }
 
-function syncOverviewQuery(params: { repo: string; state: string; mode: string; q: string }): void {
-  if (typeof location === "undefined" || typeof history === "undefined") return;
-  try {
-    const u = new URL(location.href);
-    for (const [k, v] of Object.entries(params)) {
-      if (v) u.searchParams.set(k, v);
-      else u.searchParams.delete(k);
-    }
-    history.replaceState(history.state, "", u);
-  } catch { /* non-URL environment */ }
-}
-
 function noRoutine(app: HTMLElement, get: typeof fetch, theme?: ThemeController): void {
   settingsFrame(app, "Routine not found", "/routines", theme, get, { crumbs: [{ label: "Routines", href: "/routines" }, { label: "Not found" }] })
     .append(emptyState({ title: "No such routine", body: "The address names no routine." }));
@@ -909,7 +898,7 @@ async function mountOverview(app: HTMLElement, get: typeof fetch, theme?: ThemeC
       countEl.textContent = `${visible} of ${plural(cards.length, "routine")}`;
       emptyMsg.hidden = visible > 0;
       if (pushURL) {
-        syncOverviewQuery({ repo: selectedRepo, state: selectedState, mode: selectedMode, q: searchQuery.trim() });
+        syncQuery({ repo: selectedRepo, state: selectedState, mode: selectedMode, q: searchQuery.trim() });
       }
     };
 
diff --git a/web/src/settings.ts b/web/src/settings.ts
index cdcdb90e..88207c10 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -5,6 +5,7 @@
 // exceptions. The broker decides every write (MP17): this page shows what it answers, and a
 // button it hides is only a convenience. Every value is written as text.
 
+import { readQuery, syncQuery } from "./query";
 import { SignInRequired } from "./api";
 import { classCard, READING } from "./class-card";
 import type { Sentence } from "./sentence";
@@ -636,12 +637,14 @@ async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
     pages = await readAll(repositories, get);
   } catch (e) { failed(main, e); return; }
 
-  let statusFilter: EvidenceFilter = "all";
+  const asked = readQuery("status") as EvidenceFilter;
+  let statusFilter: EvidenceFilter = ["eligible", "shadow", "live"].includes(asked) ? asked : "all";
   const filterBar = el("div", undefined, "filter evidence-filter");
   const search = el("input");
   search.type = "search";
   search.id = `filter-ev-${Math.random().toString(36).slice(2, 8)}`;
   search.name = "q";
+  search.value = readQuery("q");
   search.placeholder = "Filter by repository or policy\u2026";
   search.spellcheck = false;
   search.autocomplete = "off";
@@ -675,6 +678,7 @@ async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
   main.replaceChildren(filterBar, box);
 
   const applyFilter = () => {
+    syncQuery({ q: search.value.trim(), status: statusFilter === "all" ? "" : statusFilter });
     const rows = [...box.querySelectorAll<HTMLTableRowElement>("table.evidence-table tbody tr")];
     filterBar.hidden = rows.length === 0;
     const words = search.value.toLowerCase().split(/\s+/).filter(Boolean);
@@ -689,7 +693,7 @@ async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
       tr.hidden = !(matchText && matchStatus);
       if (!tr.hidden) shown++;
     }
-    filterCount.textContent = `${shown} of ${plural(rows.length, "class", "classes")}`;
+    filterCount.textContent = `${shown} of ${plural(rows.length, "policy", "policies")}`;
     filterEmpty.replaceChildren();
     filterEmpty.hidden = rows.length === 0 || shown > 0;
     if (rows.length > 0 && shown === 0) {
diff --git a/web/src/view.ts b/web/src/view.ts
index 2073e5a3..b71ab985 100644
--- a/web/src/view.ts
+++ b/web/src/view.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { syncQuery } from "./query";
 import { INTROS } from "./intros";
 import { copyButton } from "./copy";
 import { plural } from "./format";
@@ -347,21 +348,10 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
   let seq = 0; // a slow answer to an older filter never overwrites a newer one
   let countFor = resolved.repo ?? ""; // the repository filter closedN counts for
   const syncURL = () => {
-    if (typeof history === "undefined" || typeof location === "undefined") return;
-    const p = new URLSearchParams();
-    if (closed.input.checked) p.set("closed", "1");
-    else {
-      if (mine.input.checked) p.set("mine", "1");
-      if (needsMe.input.checked) p.set("needs_me", "1");
-    }
-    if (following.input.checked) p.set("following", "1");
-    if (repo.value) p.set("repo", repo.value);
-    if (project) p.set("project", project);
-    const qv = search.value.trim();
-    if (qv) p.set("q", qv);
-    const qs = p.toString();
-    const next = qs ? `${location.pathname}?${qs}${location.hash}` : `${location.pathname}${location.hash}`;
-    try { history.replaceState(null, "", next); } catch { /* non-browser or restricted origin */ }
+    const on = (yes: boolean) => (yes ? "1" : "");
+    syncQuery({ closed: on(closed.input.checked), mine: on(!closed.input.checked && mine.input.checked),
+      needs_me: on(!closed.input.checked && needsMe.input.checked), following: on(following.input.checked),
+      repo: repo.value, project, q: search.value.trim(), new: "", into: "" });
   };
   // refetch reads the list under the filters the page shows; it resolves whether it read one. The
   // closed view's own rows are its count; the default view asks for one only on a new repository.
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/one-form.test.ts test/query.test.ts)
```

Expected:

```text
Tests 14 passed (14)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/approval-memory.ts web/src/filter.ts web/src/lessons.ts web/src/projects.ts web/src/query.ts web/src/routine-catalog.ts web/src/routines.ts web/src/settings.ts web/src/view.ts web/test/one-form.test.ts web/test/query.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): keep every filter in the address"
```

### Task 13: A room that is not there says so once

**Requirement:** S12. An unknown room drew an empty room, then two errors.

A room just created can answer 404 for a moment, so the page asks again after 1 s and 2 s. The first answer is handed to the page: nothing is read twice.

**Files:**

- Modify: `web/src/app.css`
- Modify: `web/src/main.ts`
- Create: `web/src/open-room.ts`
- Modify: `web/src/room.ts`
- Create: `web/test/open-room.test.ts`
- Test: `web/test/room.test.ts`

**Interfaces:**

- Consumes: `emptyState` (Task 10), `mountShell`.
- Produces: `open-room.ts`: `openRoom(app, id, theme, mount, get?, wait?)`, `noRoom(app, theme?, get?)`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/open-room.test.ts b/web/test/open-room.test.ts
new file mode 100644
index 00000000..ee61719e
--- /dev/null
+++ b/web/test/open-room.test.ts
@@ -0,0 +1,51 @@
+import { describe, expect, it, vi } from "vitest";
+import { openRoom } from "../src/open-room";
+
+const theme = { mode: "light" as const, cycle: () => "light" as const };
+// A broker whose summary route answers these statuses in turn, the last one for good.
+const broker = (...statuses: number[]) => vi.fn((url: string) => Promise.resolve(String(url).endsWith("/summary")
+  ? new Response(JSON.stringify({ apiVersion: "summary/v1" }), { status: statuses.length > 1 ? statuses.shift() : statuses[0] })
+  : new Response("{}", { status: 200 })));
+const asked = (get: ReturnType<typeof broker>) => get.mock.calls.filter(([u]) => String(u).endsWith("/summary")).length;
+const open = async (get: ReturnType<typeof broker>, mount: (g: typeof fetch) => void = () => {}) => {
+  const app = document.createElement("div");
+  const waits: number[] = [];
+  await openRoom(app, "3kq7x2ma", theme, mount, get as unknown as typeof fetch, (ms) => { waits.push(ms); return Promise.resolve(); });
+  return { app, waits };
+};
+
+describe("openRoom", () => {
+  it("says a missing room once, inside the shell, and draws no room", async () => {
+    const mount = vi.fn();
+    const get = broker(404);
+    const { app, waits } = await open(get, mount);
+    expect(mount).not.toHaveBeenCalled();
+    expect([asked(get), waits]).toEqual([3, [1000, 2000]]);
+    expect(app.querySelector("header.page-header nav.primary-nav")).not.toBeNull();
+    expect([...app.querySelectorAll("main .empty-state > *")].map((e) => e.textContent))
+      .toEqual(["No such room", "It does not exist, or you cannot read it.", "See the rooms you can read"]);
+    expect(document.title).toBe("No such room · Maku");
+  });
+
+  it("opens a room just created once its log row lands", async () => {
+    const mount = vi.fn();
+    await open(broker(404, 200), mount);
+    expect(mount).toHaveBeenCalledOnce();
+  });
+
+  it("hands the summary it read to the page: one request, not two", async () => {
+    const get = broker(200);
+    let page!: typeof fetch;
+    await open(get, (g) => { page = g; });
+    const first = await page("/api/rooms/3kq7x2ma/summary");
+    expect([await first.json(), asked(get)]).toEqual([{ apiVersion: "summary/v1" }, 1]);
+    await page("/api/rooms/3kq7x2ma/summary");
+    expect(asked(get)).toBe(2);
+  });
+
+  it.each([500, 503])("opens the room when the broker cannot say (%d): the page says why and retries", async (status) => {
+    const mount = vi.fn();
+    await open(broker(status), mount);
+    expect(mount).toHaveBeenCalledOnce();
+  });
+});
diff --git a/web/test/room.test.ts b/web/test/room.test.ts
index a5e7a842..20de4c17 100644
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -463,7 +463,7 @@ describe("the room page", () => {
     return { get, calls };
   };
   const flush = async () => { for (let i = 0; i < 10; i++) await Promise.resolve(); };
-  const gone = "No such room, or you cannot read it. See the rooms you can read.";
+  const gone = "No such roomIt does not exist, or you cannot read it.See the rooms you can read";
 
   it("stops on a room the list misses three refusals in a row, with one answer for both cases", async () => {
     const l = lists([], ["3kq7x2ma"], [], [], []);
@@ -480,8 +480,8 @@ describe("the room page", () => {
     }
     p.last().drop(1006); // the third absent answer in a row
     await flush();
-    expect(p.app.textContent).toBe(gone);
-    expect(p.app.querySelector("a")?.getAttribute("href")).toBe("/");
+    expect(p.app.querySelector("main")?.textContent).toBe(gone);
+    expect(p.app.querySelector("main a")?.getAttribute("href")).toBe("/");
     vi.advanceTimersByTime(60_000);
     expect(p.sockets).toHaveLength(5);
     expect(l.calls).toHaveLength(5);
@@ -511,7 +511,7 @@ describe("the room page", () => {
     await flush();
     expect(p.sockets[3].closed).toBe(true);
     expect(asked).toBe(3);
-    expect(p.app.textContent).toBe(gone);
+    expect(p.app.querySelector("main")?.textContent).toBe(gone);
     vi.advanceTimersByTime(60_000);
     expect(p.sockets).toHaveLength(4);
   });
@@ -560,7 +560,7 @@ describe("the room page", () => {
     expect(p.sockets).toHaveLength(6);
     p.last().drop(1006); // the third in a row since the open
     await flush();
-    expect(p.app.textContent).toBe(gone);
+    expect(p.app.querySelector("main")?.textContent).toBe(gone);
     expect(l.calls).toHaveLength(5);
   });
 
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/open-room.test.ts test/room.test.ts)
```

Expected:

```text
FAIL  test/open-room.test.ts  (its new import does not exist yet)
FAIL  test/room.test.ts > the room page > restarts the count of absent answers after a state frame
FAIL  test/room.test.ts > the room page > stops a re-dial already under way
FAIL  test/room.test.ts > the room page > stops on a room the list misses three refusals in a row, with one answer for both cases
Tests 3 failed | 80 passed (83)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/src/app.css b/web/src/app.css
index 28943c19..bbbe99bc 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1024,7 +1024,6 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
   .cli-copy { margin: 0 0 2px 6px; }
 }
 .new-room .hint { flex-basis: 100%; color: var(--muted-foreground); font-size: var(--text-small); }
-.gone { padding: 16px; }
 
 /* Room page lead: the summary's error line alone (the run's setup is the rail's). Wraps at phone
    width, never scrolls sideways. */
@@ -2081,6 +2080,7 @@ a.mode-badge:hover { text-decoration: underline; }
 .routine-notice:empty { display: none; }
 .routine-notice[data-tone="bad"] { color: var(--destructive-text); }
 .routine-notice[data-tone="ok"] { color: var(--success-text); }
+main:not(.settings) > .empty-state { margin: 16px 0; }
 .empty-state { display: grid; gap: 8px; justify-items: start; max-width: 64ch; padding: var(--space-4); border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card); }
 .empty-state > :is(h2, p) { margin: 0; }
 .empty-state > a { display: inline-flex; align-items: center; min-height: var(--hit); }
diff --git a/web/src/main.ts b/web/src/main.ts
index cd5c25e5..51a3e368 100644
--- a/web/src/main.ts
+++ b/web/src/main.ts
@@ -5,6 +5,7 @@ import { fetchRoomctl } from "./dashboards";
 import { mountInstallBanner } from "./install-banner";
 import { mountLessonsPage } from "./lessons";
 import { mountProject, mountProjects, projectRoute } from "./projects";
+import { openRoom } from "./open-room";
 import { mountRoom } from "./room";
 import { isRoutines, mountRoutines } from "./routines";
 import { canonicalPath, isSettings, mountSettings, settingsFrame } from "./settings";
@@ -33,11 +34,12 @@ const project = projectRoute(pathname);
 if (!m) void mountInstallBanner(app, fetch);
 if (m) {
   const setup = fetchRoomctl(fetch);
-  mountRoom(app, m[1], theme, {
+  void openRoom(app, m[1], theme, (get) => mountRoom(app, m[1], theme, {
+    get,
     dashboards: () => setup.then((s) => s.dashboards),
     roomActs: () => setup.then((s) => s.roomActs),
     githubApprove: () => setup.then((s) => s.githubApprove),
-  });
+  }));
 }
 // Approval memory is a Policies tab: the same header and tabs, its own page in main.
 else if (pathname === "/policies/approval-memory") mountApprovalMemory(settingsFrame(app, "Approval memory", "/policies/approval-memory", theme, fetch), fetch);
diff --git a/web/src/open-room.ts b/web/src/open-room.ts
new file mode 100644
index 00000000..5299173f
--- /dev/null
+++ b/web/src/open-room.ts
@@ -0,0 +1,49 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Opening /r/<id>: the summary is asked first, so a room that is not there is said once, in the page's
+// shell, and no half of a room page is ever drawn for it.
+
+import { api, SignInRequired } from "./api";
+import { el } from "./controls";
+import { mountShell } from "./shell";
+import { emptyState, loadingSkeleton } from "./states";
+import type { ThemeController } from "./theme";
+
+const shell = (app: HTMLElement, title: string, theme?: ThemeController, get?: typeof fetch) =>
+  mountShell(app, { section: "rooms", title, crumbs: [{ label: "Rooms", href: "/" }, { label: title }], theme, get }).main;
+
+// noRoom is the page of a room that does not exist or that this caller cannot read: the broker answers
+// the same for both, and so does the page.
+export function noRoom(app: HTMLElement, theme?: ThemeController, get?: typeof fetch): void {
+  shell(app, "No such room", theme, get).append(emptyState({ title: "No such room", body: "It does not exist, or you cannot read it.",
+    action: el("a", { href: "/", textContent: "See the rooms you can read" }) }));
+}
+
+// WAITS are the pauses before a missing room is asked for again: one just created is answered 404 until
+// the controller has written its first log row.
+const WAITS = [1000, 2000];
+
+// openRoom calls mount once the room is known to be there, or when the broker cannot say (mount then
+// shows why and retries). mount's fetch answers the page's first summary read from the one made here.
+export async function openRoom(app: HTMLElement, id: string, theme: ThemeController, mount: (get: typeof fetch) => void,
+  get: typeof fetch = fetch, wait: (ms: number) => Promise<void> = (ms) => new Promise((r) => setTimeout(r, ms))): Promise<void> {
+  const path = `/api/rooms/${encodeURIComponent(id)}/summary`;
+  shell(app, `Room ${id}`, theme, get).append(loadingSkeleton("Opening the room"));
+  for (let n = 0; ; n++) {
+    let first: Response | undefined;
+    try { first = await api(path, {}, get); }
+    catch (e) { if (e instanceof SignInRequired) return; } // the page is on its way to the sign-in
+    if (first?.status !== 404) {
+      mount(((input, init) => {
+        const kept = first;
+        if (!kept || input !== path) return get(input, init);
+        first = undefined;
+        return Promise.resolve(kept);
+      }) as typeof fetch);
+      return;
+    }
+    if (n === WAITS.length) break;
+    await wait(WAITS[n]);
+  }
+  noRoom(app, theme, get);
+}
diff --git a/web/src/room.ts b/web/src/room.ts
index f41df9f5..f0adc0b9 100644
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -4,6 +4,7 @@
 // views with the rail beside them (the run's path, then its setup and links), and the dock (the
 // session's controls behind a toggle, the composer, the connection), all fed by one RoomConnection.
 
+import { noRoom } from "./open-room";
 import { transcriptLog } from "./announce";
 import { api, confirmCoordination, fetchEvents, fetchNeeds, fetchSteerDraft, markMentionsRead, markSteerDraftSent, recoverCoordination } from "./api";
 import { mountBrand } from "./brand";
@@ -649,13 +650,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       follow.dispose();
       shortcuts.dispose();
       roomCapabilities.dispose();
-      const back = document.createElement("a");
-      back.href = "/";
-      back.textContent = "See the rooms you can read";
-      const gone = document.createElement("p");
-      gone.className = "gone";
-      gone.append("No such room, or you cannot read it. ", back, ".");
-      app.replaceChildren(gone);
+      noRoom(app, theme, o.get);
     }).catch(() => {}),
     onCounters: (c) => {
       events = c.last;
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/open-room.test.ts test/room.test.ts)
```

Expected:

```text
Tests 88 passed (88)
```

- [ ] **Step 5: Commit**

```bash
git add web/src/app.css web/src/main.ts web/src/open-room.ts web/src/room.ts web/test/open-room.test.ts web/test/room.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): say once, in the page's shell, that a room is not there"
```

---

## PR 5: say what an act does before doing it

### Task 14: One box that asks

**Requirement:** S6. A two-press button that times out cannot say what will happen. This adds the box and its first users: the policy exception, the operator's Approve and Refuse, and a starting point that would replace typed edits.

No button is called "Use this template". The spec means the starting points of the policy page ("Use <policy>", "Guide me"). They ask only when typed edits would be lost.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/class-card.ts`
- Create: `web/src/confirm-box.ts`
- Modify: `web/src/policy-page.ts`
- Create: `web/test/confirm-box.test.ts`
- Test: `web/test/policy-page.test.ts`
- Test: `web/test/settings.test.ts`

**Interfaces:**

- Consumes: `busy` (plan 1).
- Produces: `confirm-box.ts`: `confirmBox(o)` as in the contract, the type `ConfirmBox`, and the addition `askInPlace(b, o)`, which opens the box where the button was.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/confirm-box.test.ts b/web/test/confirm-box.test.ts
new file mode 100644
index 00000000..d5a1025e
--- /dev/null
+++ b/web/test/confirm-box.test.ts
@@ -0,0 +1,58 @@
+import { afterEach, describe, expect, it, vi } from "vitest";
+import { askInPlace, confirmBox } from "../src/confirm-box";
+
+afterEach(() => { document.body.replaceChildren(); vi.useRealTimers(); });
+
+const opts = { title: "Stop L-1?", consequence: "The next runs no longer read it.", confirmLabel: "Stop" };
+const press = (root: ParentNode, act: "confirm" | "cancel") => root.querySelector<HTMLButtonElement>(`[data-act="confirm-box-${act}"]`)!;
+const place = () => {
+  const b = document.createElement("button");
+  document.body.append(b);
+  return b;
+};
+
+describe("confirmBox", () => {
+  it("says what will happen and what it may cost, and is named and described by them", () => {
+    const box = confirmBox({ ...opts, cost: "Costs nothing.", onConfirm: () => Promise.resolve() });
+    document.body.append(box);
+    expect(document.getElementById(box.getAttribute("aria-labelledby")!)?.textContent).toBe("Stop L-1?");
+    expect(document.getElementById(box.getAttribute("aria-describedby")!)?.textContent).toBe("The next runs no longer read it.Costs nothing.");
+    expect([...box.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Stop", "Cancel"]);
+  });
+
+  it.each([[undefined, "primary"], ["destructive", "destructive"]] as const)("tone %s is the %s button", (tone, cls) => {
+    expect(press(confirmBox({ ...opts, tone, onConfirm: () => Promise.resolve() }), "confirm").className).toBe(cls);
+  });
+
+  it("stays open and says why when the act is refused, and can be tried again", async () => {
+    const onConfirm = vi.fn().mockRejectedValueOnce(new Error("The plan changed.")).mockResolvedValue(undefined);
+    const b = place();
+    askInPlace(b, { ...opts, onConfirm });
+    press(document, "confirm").click();
+    press(document, "confirm").click(); // a second press while the first runs does nothing
+    await vi.waitFor(() => expect(document.querySelector('[role="alert"]')?.textContent).toBe("The plan changed."));
+    expect(onConfirm).toHaveBeenCalledOnce();
+    press(document, "confirm").click();
+    await vi.waitFor(() => expect(document.body.contains(b)).toBe(true));
+    expect(document.querySelector(".confirm-box")).toBeNull();
+  });
+
+  it("does not time out", () => {
+    vi.useFakeTimers();
+    askInPlace(place(), { ...opts, onConfirm: () => Promise.resolve() });
+    vi.advanceTimersByTime(600_000);
+    expect(document.querySelector(".confirm-box")).not.toBeNull();
+  });
+
+  it.each(["Cancel", "Escape"])("%s puts the button back, focused, and does nothing", (how) => {
+    const onConfirm = vi.fn();
+    const b = place();
+    askInPlace(b, { ...opts, onConfirm });
+    const box = document.querySelector<HTMLElement>(".confirm-box")!;
+    expect(document.activeElement).toBe(box); // not Confirm: a held Enter confirms nothing
+    if (how === "Cancel") { press(box, "cancel").focus(); press(box, "cancel").click(); }
+    else box.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
+    expect(document.activeElement).toBe(b);
+    expect(onConfirm).not.toHaveBeenCalled();
+  });
+});
diff --git a/web/test/policy-page.test.ts b/web/test/policy-page.test.ts
index e592fe4f..852457ab 100644
--- a/web/test/policy-page.test.ts
+++ b/web/test/policy-page.test.ts
@@ -1,6 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
-import { describe, expect, it } from "vitest";
+import { describe, expect, it, vi } from "vitest";
 import { mountSettings } from "../src/settings";
 
 const deadLinks = {
@@ -84,6 +84,27 @@ describe("a policy's page", () => {
     expect(app.querySelector('[data-key="harness"]')).toBeNull();
   });
 
+  it("asks before a starting point replaces edited fields, and not before", async () => {
+    const app = document.createElement("div");
+    document.body.replaceChildren(app);
+    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": deadLinks, "/api/policy/policies": { policies: [deadLinks] } }));
+    const use = () => [...app.querySelectorAll<HTMLButtonElement>(".policy-presets button")].find((b) => b.textContent === "Use dead-links")!;
+    const lines = () => app.querySelector<HTMLInputElement>('input[data-field="maxModifiedLines"]')!;
+    const saved = lines().value;
+    use().click();
+    expect(app.querySelector(".confirm-box")).toBeNull(); // nothing typed: nothing to lose
+    lines().value = "99";
+    lines().dispatchEvent(new Event("input"));
+    use().click();
+    expect(app.querySelector(".confirm-box strong")?.textContent).toBe("Replace your changes?");
+    app.querySelector<HTMLButtonElement>('[data-act="confirm-box-cancel"]')!.click();
+    expect(lines().value).toBe("99");
+    use().click();
+    app.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!.click();
+    await vi.waitFor(() => expect(lines().value).toBe(saved));
+    app.remove(); // its unsaved-changes guard goes with it
+  });
+
   it("previews an edit: the manifest to submit, and each repository's change, live first", async () => {
     const calls: string[] = [];
     const app = document.createElement("div");
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
index 0193a322..6fbc152d 100644
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -270,6 +270,9 @@ describe("the repository page", () => {
     expect([...card.querySelectorAll("button")].some((b) => b.textContent === "Ask an operator for an exception")).toBe(true);
     const approve = [...card.querySelectorAll("button")].find((b) => b.textContent === "Approve")!;
     approve.click();
+    expect(calls.some((c) => c.startsWith("POST"))).toBe(false); // it asks first
+    expect(card.querySelector(".confirm-box")?.textContent).toContain("docs-links may go live on 10 agreed decisions instead of 20.");
+    card.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!.click();
     await settle();
     expect(calls).toContain(`POST /api/policy/exceptions/cccccccc {"decision":"approved"}`);
   });
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/confirm-box.test.ts test/policy-page.test.ts test/settings.test.ts)
```

Expected:

```text
FAIL  test/confirm-box.test.ts  (its new import does not exist yet)
FAIL  test/policy-page.test.ts > a policy's page > asks before a starting point replaces edited fields, and not before
FAIL  test/policy-page.test.ts > a policy's page > guards against accidental navigation when the policy editor has unsaved edits
FAIL  test/settings.test.ts > the repository page > offers a maintainer an exception below the minimum, and an operator its decision
Tests 3 failed | 74 passed (77)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index cc6d2acb..35215cc7 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -520,6 +520,12 @@ tick.
 `copyButton` (`web/src/copy.ts`): "Copied" for 2 s, only once the clipboard took the text, else "Copy
 failed: select the text". One polite live region says the same.
 
+### Confirmations
+An act that is hard to take back, or that spends, asks in the page: `askInPlace` (`web/src/confirm-box.ts`)
+puts a box where the button was. It says what will happen and what it may cost, then Confirm and Cancel. It
+never times out; Escape cancels; a refusal is said in the box, which stays open. Focus goes to its first
+field, else to the box, never to Confirm. A stop in a live room keeps its two presses: it must be quick.
+
 ### Page shell
 Every page but the room is `mountShell` (`web/src/shell.ts`): the breadcrumb in the header, the title, the
 section's tabs, one sentence with a docs link (`intros.ts`), then main. The tab reads "Page · Maku", with
diff --git a/web/src/app.css b/web/src/app.css
index bbbe99bc..61ad377c 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -889,6 +889,19 @@ pre { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 24em; overflow
 .confirm { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 6px; }
 /* What an armed confirm will do, after the button and its cancel; it wraps under them when the row is narrow. */
 .confirm-note { flex-basis: 100%; max-width: 72ch; font-size: var(--text-small); color: var(--muted-foreground); text-wrap: pretty; }
+/* The one confirmation (confirm-box.ts), in place of the button that asked. */
+.confirm-box { flex: 1 1 100%; display: grid; gap: 12px; justify-items: start; box-sizing: border-box; max-width: 72ch; padding: var(--space-4);
+  border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card); color: var(--card-foreground); }
+.confirm-box:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; }
+.confirm-box p { margin: 0; text-wrap: pretty; }
+.confirm-box-what { display: grid; gap: 4px; }
+.confirm-box-cost { color: var(--muted-foreground); font-size: var(--text-small); }
+.confirm-box-error:empty { display: none; }
+.confirm-box-fields { display: grid; gap: 12px; width: 100%; }
+.confirm-box-fields .field { display: grid; gap: 8px; }
+.confirm-box-fields textarea { width: 100%; box-sizing: border-box; }
+.confirm-box-actions { display: flex; flex-wrap: wrap; gap: 8px; }
+.confirm-box-actions button { min-height: var(--hit); }
 .header-actions { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 8px; }
 .stop-discard { display: inline-flex; align-items: center; gap: 4px; font-size: var(--text-small); color: var(--brand-header-foreground); }
 button.destructive { color: var(--destructive-text); border-color: color-mix(in srgb, var(--destructive) 45%, var(--border)); }
diff --git a/web/src/class-card.ts b/web/src/class-card.ts
index 66a8c0a9..427c9566 100644
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -6,6 +6,9 @@
 // Runtime values come from settings-api.ts; settings.ts is imported for its types only, as it
 // imports this module.
 
+import { SignInRequired } from "./api";
+import { labelled } from "./controls";
+import { askInPlace } from "./confirm-box";
 import { reasonText } from "./reasons";
 import { bindingAnchor } from "./binding-editor";
 import { modeBadge } from "./badges";
@@ -342,7 +345,7 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
       if (!e.blockers?.includes("Unchecked")) { // an exception lowers the minimum, never this
         const b = el("button", "Ask an operator for an exception");
         b.type = "button";
-        b.onclick = () => exceptionForm(act, r.repository, c.class, e.minimum, ctx);
+        b.onclick = () => askException(b, r.repository, c.class, e.minimum, ctx);
         act.append(b);
       }
     } else notPromotable();
@@ -417,9 +420,15 @@ function exceptionsOf(cls: string, ctx: CardContext): HTMLElement | undefined {
       for (const d of ["approved", "refused"]) {
         const b = el("button", d === "approved" ? "Approve" : "Refuse");
         b.type = "button";
-        b.onclick = async () => {
-          try { await post(`/api/policy/exceptions/${x.id}`, { decision: d }, ctx.get); ctx.reload(); } catch (err) { ctx.say.textContent = explain(err instanceof Error ? err.message : String(err)); }
-        };
+        b.onclick = () => askInPlace(b, {
+          title: d === "approved" ? "Approve this exception?" : "Refuse this exception?",
+          consequence: d === "approved"
+            ? `${cls} may go live on ${plural(x.minimum, "agreed decision")} instead of ${ctx.page.report.minimum}. Going live still takes a pull request.`
+            : `${cls} still needs ${plural(ctx.page.report.minimum, "agreed decision")} before it can go live.`,
+          confirmLabel: d === "approved" ? "Approve" : "Refuse",
+          tone: d === "approved" ? "primary" : "destructive",
+          onConfirm: () => sayWhy(async () => { await post(`/api/policy/exceptions/${x.id}`, { decision: d }, ctx.get); ctx.reload(); }),
+        });
         act.append(b);
       }
       box.append(act);
@@ -457,31 +466,34 @@ function showPromotionPR(main: HTMLElement, url: string) {
   main.prepend(box);
 }
 
-function exceptionForm(at: HTMLElement, repository: string, cls: string, minimum: number, ctx: CardContext) {
+// sayWhy gives a refusal the box shows its words: the broker answers with a code.
+async function sayWhy(run: () => Promise<void>): Promise<void> {
+  try { await run(); } catch (err) {
+    if (err instanceof SignInRequired) throw err;
+    throw new Error(explain(err instanceof Error ? err.message : String(err)));
+  }
+}
+
+function askException(b: HTMLElement, repository: string, cls: string, minimum: number, ctx: CardContext) {
   const min = el("input");
   min.type = "number";
   min.name = "minimum";
   min.min = "1";
   min.max = String(minimum - 1);
-  min.setAttribute("aria-label", "minimum agreed decisions");
   const why = el("textarea");
   why.name = "justification";
   why.maxLength = 2000;
-  why.setAttribute("aria-label", "justification");
-  why.placeholder = "Why this policy may go live on fewer agreed decisions (20 to 2,000 characters)";
-  const b = el("button", "Ask");
-  b.type = "button";
-  b.onclick = async () => {
-    b.disabled = true;
-    b.textContent = "Requesting\u2026";
-    try {
+  why.rows = 3;
+  const fields = el("div", undefined, "confirm-box-fields");
+  fields.append(labelled(`Agreed decisions to ask for (fewer than ${minimum})`, min), labelled("Why fewer are enough (20 to 2,000 characters)", why));
+  askInPlace(b, {
+    title: `Ask for an exception for ${cls}?`,
+    consequence: "An operator decides. Nothing changes until they approve it.",
+    confirmLabel: "Ask",
+    fields,
+    onConfirm: () => sayWhy(async () => {
       await post("/api/policy/exceptions", { repository, class: cls, minimum: Number(min.value), justification: why.value }, ctx.get);
       ctx.reload();
-    } catch (err) {
-      ctx.say.textContent = explain(err instanceof Error ? err.message : String(err));
-      b.disabled = false;
-      b.textContent = "Ask";
-    }
-  };
-  at.replaceChildren(min, why, b);
+    }),
+  });
 }
diff --git a/web/src/confirm-box.ts b/web/src/confirm-box.ts
new file mode 100644
index 00000000..de580bce
--- /dev/null
+++ b/web/src/confirm-box.ts
@@ -0,0 +1,72 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The one confirmation: a box in the page that says what will happen and what it may cost, with Confirm
+// and Cancel. It never times out, and it stays open with the reason when the act is refused.
+
+import { SignInRequired } from "./api";
+import { busy } from "./busy";
+import { button, el } from "./controls";
+
+export interface ConfirmBox {
+  title: string;
+  consequence: string;
+  cost?: string;
+  confirmLabel: string;
+  tone?: "primary" | "destructive";
+  fields?: HTMLElement;
+  onConfirm: () => Promise<void>;
+  onCancel?: () => void;
+}
+
+let ids = 0;
+
+export function confirmBox(o: ConfirmBox): HTMLElement {
+  const id = `confirm-box-${++ids}`;
+  const box = el("div", { className: "confirm-box", tabIndex: -1 });
+  box.setAttribute("role", "group");
+  box.setAttribute("aria-labelledby", id);
+  box.setAttribute("aria-describedby", `${id}-what`);
+  const what = el("div", { id: `${id}-what`, className: "confirm-box-what" });
+  what.append(el("p", { textContent: o.consequence }));
+  if (o.cost) what.append(el("p", { className: "confirm-box-cost", textContent: o.cost }));
+  const refused = el("p", { className: "notice confirm-box-error" });
+  refused.setAttribute("role", "alert");
+  let running = false;
+  const yes = button(o.confirmLabel, "confirm-box-confirm", () => {
+    if (running) return;
+    running = true;
+    refused.textContent = "";
+    no.disabled = true;
+    busy(yes, `${o.confirmLabel}\u2026`, o.onConfirm)
+      .catch((e: unknown) => { if (!(e instanceof SignInRequired)) refused.textContent = e instanceof Error ? e.message : String(e); })
+      .finally(() => { running = false; no.disabled = false; });
+  });
+  yes.classList.add(o.tone === "destructive" ? "destructive" : "primary");
+  const no = button("Cancel", "confirm-box-cancel", () => o.onCancel?.());
+  box.addEventListener("keydown", (e) => {
+    if (e.key !== "Escape" || running) return;
+    e.preventDefault();
+    e.stopPropagation(); // the page's own Escape is not for this
+    o.onCancel?.();
+  });
+  const actions = el("div", { className: "confirm-box-actions" });
+  actions.append(yes, no);
+  box.append(el("strong", { id, textContent: o.title }), what, ...(o.fields ? [o.fields] : []), refused, actions);
+  return box;
+}
+
+// askInPlace puts the box where b is, and b back when it is cancelled or done. The keyboard goes to the
+// box's first field, else to the box, which reads its title and what will happen; never to Confirm, so
+// a held Enter confirms nothing.
+export function askInPlace(b: HTMLElement, o: Omit<ConfirmBox, "onCancel">): void {
+  let box: HTMLElement;
+  const back = () => {
+    if (!box.isConnected) return; // the page redrew the block meanwhile
+    const had = box.contains(document.activeElement);
+    box.replaceWith(b);
+    if (had) b.focus();
+  };
+  box = confirmBox({ ...o, onConfirm: async () => { await o.onConfirm(); back(); }, onCancel: back });
+  b.replaceWith(box);
+  (box.querySelector<HTMLElement>("input, textarea, select") ?? box).focus();
+}
diff --git a/web/src/policy-page.ts b/web/src/policy-page.ts
index 58664650..ae6814f7 100644
--- a/web/src/policy-page.ts
+++ b/web/src/policy-page.ts
@@ -2,6 +2,7 @@
 
 // A reusable policy, the repositories that bind it, and an editor built from presets and valid fields.
 // The factory validates every preview; committing the resulting manifest remains a maintainer's job.
+import { askInPlace } from "./confirm-box";
 import { plural } from "./format";
 import { explain, post, read } from "./settings-api";
 import { fileActions, toYAML } from "./policy-editor";
@@ -274,12 +275,22 @@ function repositoriesTable(bindings: BindingMeaning[], consumers: ConsumerStatus
   return table(head, rows, "consumers");
 }
 
-function presets(catalog: PolicyReport[], use: (p: PolicyReport) => void): HTMLElement {
+// presets offers the shipped policies as starting points. Over unsaved edits, edited() true, taking one
+// asks first: it replaces every field.
+function presets(catalog: PolicyReport[], edited: () => boolean, use: (p: PolicyReport) => void): HTMLElement {
+  const take = (b: HTMLElement, p: PolicyReport) => {
+    if (!edited()) { use(p); return; }
+    askInPlace(b, { title: "Replace your changes?", consequence: "Every field you edited here is replaced. Nothing is saved yet either way.",
+      confirmLabel: "Replace", tone: "destructive", onConfirm: () => { use(p); return Promise.resolve(); } });
+  };
   const box = el("section", undefined, "policy-presets");
   // The guided flow first (guidance surface 2): it ends here, in the editor, pre-filled.
   const guide = el("button", "Guide me: what kind of change?");
   guide.type = "button";
-  guide.onclick = () => guide.replaceWith(policyGuide(catalog, (spec) => use({ name: "", spec, meaning: undefined } as unknown as PolicyReport)));
+  guide.onclick = () => {
+    const steps = policyGuide(catalog, (spec) => take(steps, { name: "", spec, meaning: undefined } as unknown as PolicyReport));
+    guide.replaceWith(steps);
+  };
   box.append(guide, el("h3", "Start from a shipped policy"));
   for (const p of catalog) {
     const item = el("details", undefined, "policy-preset");
@@ -288,7 +299,7 @@ function presets(catalog: PolicyReport[], use: (p: PolicyReport) => void): HTMLE
     yaml.append(el("summary", "Show the YAML"), el("pre", toYAML(p.spec)));
     const button = el("button", `Use ${p.name}`);
     button.type = "button";
-    button.onclick = () => use(p);
+    button.onclick = () => take(button, p);
     item.append(yaml, button);
     box.append(item);
   }
@@ -302,7 +313,8 @@ export function policyEditor(p: PolicyReport, get: typeof fetch, catalog: Policy
   const out = el("div", undefined, "policy-preview");
   out.setAttribute("role", "status");
   out.setAttribute("aria-live", "polite");
-  let isDirty = false;
+  let isDirty = false; // unsaved: leaving the page asks
+  let typed = false; // edited by hand since the last starting point: taking another asks
   const beforeUnload = (ev: BeforeUnloadEvent) => {
     if (!box.isConnected) {
       window.removeEventListener("beforeunload", beforeUnload);
@@ -320,6 +332,7 @@ export function policyEditor(p: PolicyReport, get: typeof fetch, catalog: Policy
     sentence.replaceChildren(...(shown ? [meaningNode(shown, "editor-sentence")] : []), el("p", "Check the change to see the sentence of the edited policy.", "editor-meta"));
     const changed = () => {
       isDirty = true;
+      typed = true;
       out.replaceChildren();
     };
     const form = el("div", undefined, "policy-fields");
@@ -388,7 +401,7 @@ export function policyEditor(p: PolicyReport, get: typeof fetch, catalog: Policy
       actions.append(label, backtest);
     }
     box.replaceChildren(el("p", "Choose a preset or edit the fields. Repository modes and parameters stay on each repository's page.", "editor-meta"),
-      presets(catalog, (next) => { spec = structuredClone(next.spec); shown = next.meaning; isDirty = true; out.replaceChildren(); draw(); }),
+      presets(catalog, () => typed, (next) => { typed = false; spec = structuredClone(next.spec); shown = next.meaning; isDirty = true; out.replaceChildren(); draw(); }),
       sentence, form, actions, out);
   };
   draw();
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/confirm-box.test.ts test/policy-page.test.ts test/settings.test.ts)
```

Expected:

```text
Tests 84 passed (84)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/class-card.ts web/src/confirm-box.ts web/src/policy-page.ts web/test/confirm-box.test.ts web/test/policy-page.test.ts web/test/settings.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): ask in one box, that says what will happen, for policy exceptions and starting points"
```

### Task 15: Codify and Stop say what they do first

**Requirement:** S6. "Codify" opens an issue that can start a run, and nothing said so.

**Files:**

- Modify: `web/src/confirm-box.ts`
- Modify: `web/src/lessons.ts`
- Modify: `web/src/room-lessons.ts`
- Test: `web/test/lessons.test.ts`
- Test: `web/test/room-lessons.test.ts`

**Interfaces:**

- Consumes: `askInPlace` (Task 14).
- Produces: `confirm-box.ts` `stopLessonAsk(id)`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/lessons.test.ts b/web/test/lessons.test.ts
index 913cca6e..001681c9 100644
--- a/web/test/lessons.test.ts
+++ b/web/test/lessons.test.ts
@@ -322,7 +322,10 @@ describe("mountLessonsPage", () => {
 
     const stopBtn = app.querySelector<HTMLButtonElement>('button[data-act="stop-lesson"]')!;
     stopBtn.click();
-    expect(stopBtn.disabled).toBe(true);
+    expect(app.querySelector(".confirm-box")?.textContent).toContain("Stop L-1?The next runs no longer read this lesson.");
+    const yes = app.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!;
+    yes.click();
+    expect(yes.disabled).toBe(true);
 
     resolveStop(jsonResp({
       lesson: {
@@ -571,6 +574,8 @@ describe("mountLessonsPage", () => {
     const codifyBtn = cards[1].querySelector<HTMLButtonElement>('button[data-act="codify-lesson"]')!;
     expect(codifyBtn).not.toBeNull();
     codifyBtn.click();
+    expect(app.querySelector(".confirm-box-what")?.textContent).toMatch(/^Opens a pull request in Smana\/maku .* A person merges it\.Costs nothing: no agent runs\.$/i);
+    app.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!.click();
 
     await vi.waitFor(() => expect(app.querySelector(".lesson-pr-link")?.getAttribute("href")).toBe("https://github.com/Smana/maku/pull/42"));
     expect(app.querySelector(".lesson-pr-link")?.textContent).toBe("PR #42 ↗");
diff --git a/web/test/room-lessons.test.ts b/web/test/room-lessons.test.ts
index f7a084a9..9d14fbf8 100644
--- a/web/test/room-lessons.test.ts
+++ b/web/test/room-lessons.test.ts
@@ -121,6 +121,8 @@ describe("mountRoomLessons", () => {
     const stopBtn = host.querySelector<HTMLButtonElement>('button[data-act="stop-lesson"]')!;
     expect(stopBtn).not.toBeNull();
     stopBtn.click();
+    expect(posts).toHaveLength(0); // it asks first
+    host.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!.click();
 
     await vi.waitFor(() => expect(posts).toHaveLength(1));
     expect(posts[0]).toEqual({
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/lessons.test.ts test/room-lessons.test.ts)
```

Expected:

```text
FAIL  test/lessons.test.ts > mountLessonsPage > disables action buttons while in flight and refetches after stopping
FAIL  test/lessons.test.ts > mountLessonsPage > lists suspended lessons first with vote details, cap report, ready-to-codify badge, and Codify PR link
FAIL  test/room-lessons.test.ts > mountRoomLessons > shows Stop only for writers and refetches after stopping
Tests 3 failed | 24 passed (27)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/src/confirm-box.ts b/web/src/confirm-box.ts
index de580bce..e41bb817 100644
--- a/web/src/confirm-box.ts
+++ b/web/src/confirm-box.ts
@@ -55,6 +55,14 @@ export function confirmBox(o: ConfirmBox): HTMLElement {
   return box;
 }
 
+// stopLessonAsk is the question both the Learning page and a room ask before a lesson is stopped.
+export const stopLessonAsk = (id: string) => ({
+  title: `Stop ${id}?`,
+  consequence: "The next runs no longer read this lesson. You can resume it on the Learning page.",
+  confirmLabel: "Stop the lesson",
+  tone: "destructive" as const,
+});
+
 // askInPlace puts the box where b is, and b back when it is cancelled or done. The keyboard goes to the
 // box's first field, else to the box, which reads its title and what will happen; never to Confirm, so
 // a held Enter confirms nothing.
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index 8c36327a..f5698321 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -4,6 +4,7 @@
 // and resume lessons, and explains how to enable learning when it is off.
 // Every untrusted string enters the DOM via textContent only.
 
+import { askInPlace, stopLessonAsk } from "./confirm-box";
 import { syncQuery } from "./query";
 import { SignInRequired } from "./api";
 import { button, el, labelled, named } from "./controls";
@@ -390,6 +391,14 @@ export async function mountLessonsPage(
     return form;
   };
 
+  // runAsked runs an act its box confirmed, one at a time on the page; the box says a refusal.
+  const runAsked = async (act: () => Promise<void>): Promise<void> => {
+    if (inFlight) throw new Error("Another change is still being saved. Try again in a moment.");
+    inFlight = true;
+    setNotice("");
+    try { await act(); } finally { inFlight = false; }
+  };
+
   const renderLessonCard = (
     repo: string,
     lesson: Lesson,
@@ -474,25 +483,10 @@ export async function mountLessonsPage(
       actions.append(editBtn);
     }
     if (canStop && lesson.state === "active") {
-      const stopBtn = button("Stop", "stop-lesson", () => {
-        if (inFlight) return;
-        inFlight = true;
-        setActionButtonsDisabled(true);
-        setNotice("");
-        void actOnLesson(repo, lesson.number, { action: "stop" }, get)
-          .then(async () => {
-            await load();
-          })
-          .catch((err) => {
-            if (!(err instanceof SignInRequired)) {
-              setNotice(err instanceof Error ? err.message : String(err), "bad");
-            }
-          })
-          .finally(() => {
-            inFlight = false;
-            setActionButtonsDisabled(false);
-          });
-      });
+      const stopBtn = button("Stop", "stop-lesson", () => askInPlace(stopBtn, {
+        ...stopLessonAsk(lesson.id),
+        onConfirm: () => runAsked(async () => { await actOnLesson(repo, lesson.number, { action: "stop" }, get); await load(); }),
+      }));
       actions.append(stopBtn);
     }
     if (canResume && (lesson.state === "stopped" || lesson.state === "suspended" || lesson.state === "dormant")) {
@@ -522,31 +516,17 @@ export async function mountLessonsPage(
       if (prLink) actions.append(prLink);
       else actions.append(el("span", { className: "lesson-pr-link", textContent: `PR #${lesson.codifyPR}` }));
     } else if (canCodify && lesson.state === "active") {
-      const codifyBtn = button("Codify", "codify-lesson", () => {
-        if (inFlight) return;
-        inFlight = true;
-        setActionButtonsDisabled(true);
-        setNotice("");
-        void codifyLesson(repo, lesson.number, get)
-          .then(async (res) => {
-            if (res.pullRequest?.url) {
-              codifyPRUrls.set(lesson.number, res.pullRequest.url);
-            }
-            const msg = res.pullRequest?.created
-              ? `Opened pull request #${res.pullRequest.number}.`
-              : `Pull request #${res.pullRequest.number} is already open.`;
-            await load({ msg, tone: "ok" });
-          })
-          .catch((err) => {
-            if (!(err instanceof SignInRequired)) {
-              setNotice(err instanceof Error ? err.message : String(err), "bad");
-            }
-          })
-          .finally(() => {
-            inFlight = false;
-            setActionButtonsDisabled(false);
-          });
-      });
+      const codifyBtn = button("Codify", "codify-lesson", () => askInPlace(codifyBtn, {
+        title: `Codify ${lesson.id}?`,
+        consequence: `Opens a pull request in ${repo} that adds this lesson to the steering note of ${lesson.class || "its task class"}. A person merges it.`,
+        cost: "Costs nothing: no agent runs.",
+        confirmLabel: "Open the pull request",
+        onConfirm: () => runAsked(async () => {
+          const { pullRequest } = await codifyLesson(repo, lesson.number, get);
+          if (pullRequest.url) codifyPRUrls.set(lesson.number, pullRequest.url);
+          await load({ msg: pullRequest.created ? `Opened pull request #${pullRequest.number}.` : `Pull request #${pullRequest.number} is already open.`, tone: "ok" });
+        }),
+      }));
       actions.append(codifyBtn);
     }
     if (actions.childElementCount > 0) card.append(actions);
diff --git a/web/src/room-lessons.ts b/web/src/room-lessons.ts
index 6f92ec6e..7a266620 100644
--- a/web/src/room-lessons.ts
+++ b/web/src/room-lessons.ts
@@ -4,6 +4,7 @@
 // lets any room reader mark one "Not relevant here", and lets repository writers stop
 // an active lesson in one click. Every untrusted string enters the DOM as text.
 
+import { askInPlace, stopLessonAsk } from "./confirm-box";
 import { SignInRequired } from "./api";
 import { statePill, toneOf } from "./badges";
 import { button, el } from "./controls";
@@ -136,9 +137,10 @@ export function mountRoomLessons(
         });
         actions.append(voteBtn);
         if (canStop) {
-          const stopBtn = button("Stop", "stop-lesson", () => {
-            runAction(() => actOnLesson(repo, lesson.number, { action: "stop" }, get));
-          });
+          const stopBtn = button("Stop", "stop-lesson", () => askInPlace(stopBtn, {
+            ...stopLessonAsk(lesson.id),
+            onConfirm: async () => { await actOnLesson(repo, lesson.number, { action: "stop" }, get); await refresh(); },
+          }));
           actions.append(stopBtn);
         }
       }
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/lessons.test.ts test/room-lessons.test.ts)
```

Expected:

```text
Tests 27 passed (27)
```

- [ ] **Step 5: Commit**

```bash
git add web/src/confirm-box.ts web/src/lessons.ts web/src/room-lessons.ts web/test/lessons.test.ts web/test/room-lessons.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): say what codifying or stopping a lesson does before doing it"
```

### Task 16: A plan's cost before it is confirmed

**Requirement:** S6. A coordination plan was confirmed with no cost shown. A new summary also closed the open box.

`revise_plan` and `increase_budget` become a sentence: the factory refuses both through this route, so their buttons never worked. The box stays open while the act's bound payload is the same, and closes when it changes: a stale plan is never confirmed.

**Files:**

- Modify: `web/src/app.css`
- Modify: `web/src/coordination.ts`
- Test: `web/test/coordination.test.ts`
- Test: `web/test/room.test.ts`

**Interfaces:**

- Consumes: `confirmBox`, `askInPlace`, `usd`.
- Produces: Nothing new.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/coordination.test.ts b/web/test/coordination.test.ts
index 41a768b4..5c856386 100644
--- a/web/test/coordination.test.ts
+++ b/web/test/coordination.test.ts
@@ -1,6 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
-import { describe, expect, it } from "vitest";
+import { describe, expect, it, vi } from "vitest";
 import { mountCoordinationPanel, renderCoordinationNode } from "../src/coordination";
 import type { CoordinationConfirmation, CoordinationFlow, CoordinationNode, CoordinationView } from "../src/summary";
 
@@ -48,7 +48,7 @@ describe("coordination panel", () => {
     panel.set(planned);
     const nodes = [...root.querySelectorAll<HTMLElement>(".rail-coordination-node")];
     expect(nodes.map((n) => n.dataset.node)).toEqual(["contract", "consumer", "integration:beforeDependentMerge", "integration:final"]);
-    for (const n of nodes) expect(n.querySelector("button")?.disabled).toBe(true);
+    for (const n of nodes) expect([n.querySelector("button"), n.querySelector("[data-waiting]") !== null]).toEqual([null, true]); // a name, not a button that does nothing
     expect(root.textContent).toContain("contract/consumer-v1-schema");
     expect(root.textContent).toContain("awaiting parent confirmation");
     expect(root.querySelector("a")).toBeNull();
@@ -92,7 +92,8 @@ describe("coordination panel", () => {
 describe("coordination controls", () => {
   const view = (restricted = 0): CoordinationView => ({
     parentTask: "pppppppp", phase: "Planned", planHash: "0123456789abcdef", restrictedChildren: restricted,
-    plan: { id: "pppppppp", version: 2, title: "t", children: [{ id: "contract", repository: "acme/api" }] },
+    plan: { id: "pppppppp", version: 2, title: "t", children: [{ id: "contract", repository: "acme/api", budgetMicroUSD: 5_000_000 }],
+      budget: { planningMicroUSD: 0, totalMicroUSD: 12_000_000 } },
     children: [{ id: "contract", repository: "acme/api", fingerprint: "fp-contract" }],
     budget: { planningReservedMicroUSD: 7, planningSettledMicroUSD: 3 },
   });
@@ -105,6 +106,10 @@ describe("coordination controls", () => {
     const b = root.querySelector<HTMLButtonElement>('button[data-act="coordination-confirm"]')!;
     expect(b.textContent).toBe("Confirm plan v2");
     b.click();
+    expect(sent).toHaveLength(0);
+    expect(root.querySelector(".confirm-box-what")?.textContent).toBe(
+      "The plan becomes work: 1 child, each with its own pull request, once its repository's maintainer authorizes it.Costs up to $12.00.");
+    yes(root).click();
     expect(sent).toHaveLength(1);
     expect(sent[0].planHash).toBe("0123456789abcdef");
     expect(sent[0].plan.version).toBe(2);
@@ -118,6 +123,8 @@ describe("coordination controls", () => {
     const { root, panel } = mountWith((c) => { sent.push(c); return Promise.resolve(); });
     panel.set(childFlow, view());
     root.querySelector<HTMLButtonElement>('[data-node="contract"] button[data-act="coordination-authorize"]')!.click();
+    expect(root.querySelector(".confirm-box-cost")?.textContent).toBe("Costs up to $5.00.");
+    yes(root).click();
     expect(sent[0].child).toEqual({ childID: "contract", childFingerprint: "fp-contract", planVersion: 2 });
     expect(sent[0].parent).toBeUndefined();
   });
@@ -135,12 +142,30 @@ describe("coordination controls", () => {
     const { root, panel } = mountWith(() => Promise.reject(new Error("stale_plan")), () => { refreshed++; });
     panel.set(planned, view());
     root.querySelector<HTMLButtonElement>('button[data-act="coordination-confirm"]')!.click();
-    await Promise.resolve(); await Promise.resolve();
-    expect(root.querySelector(".rail-coordination-status")?.textContent).toBe("Not recorded. The plan changed since you read it. Read the new version, then confirm.");
+    yes(root).click();
+    await vi.waitFor(() => expect(root.querySelector('[role="alert"]')?.textContent).not.toBe(""));
+    expect(root.querySelector('[role="alert"]')?.textContent).toBe("Not recorded. The plan changed since you read it. Read the new version, then confirm.");
     expect(refreshed).toBe(1);
   });
+
+  it("keeps an open box and its focus while its plan is the same, and closes it when the plan moves", () => {
+    const { root, panel } = mountWith(() => Promise.resolve());
+    panel.set(planned, view());
+    root.querySelector<HTMLButtonElement>('button[data-act="coordination-confirm"]')!.click();
+    const box = root.querySelector<HTMLElement>(".confirm-box")!;
+    yes(root).focus();
+    const focused = document.activeElement;
+    panel.set(planned, { ...view(), phase: "Coordinating" }); // another field moved: the panel redraws around it
+    expect(root.querySelector(".confirm-box")).toBe(box);
+    expect(document.activeElement).toBe(focused);
+    panel.set({ ...planned, planHash: "fedcba9876543210" }, { ...view(), planHash: "fedcba9876543210" });
+    expect(root.querySelector(".confirm-box")).toBeNull();
+    expect(root.querySelector('button[data-act="coordination-confirm"]')).not.toBeNull();
+  });
 });
 
+const yes = (root: HTMLElement) => root.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!;
+
 function mountWith(confirm: (c: CoordinationConfirmation) => Promise<void>, refresh: () => void = () => {}) {
   const root = document.createElement("div");
   document.body.replaceChildren(root);
@@ -162,8 +187,16 @@ describe("coordination recovery", () => {
     const b = root.querySelector<HTMLButtonElement>('button[data-act="coordination-recover"]')!;
     expect(b.textContent).toBe("Try the tests together again");
     b.click();
+    yes(root).click();
     expect(sent).toEqual([{ code: "retry_integration", planVersion: 3 }]);
   });
+  it.each(["revise_plan", "increase_budget"])("says %s takes a new plan, with no button the factory would refuse", (code) => {
+    const root = document.createElement("div");
+    const panel = mountCoordinationPanel(root, { confirm: () => Promise.resolve(), recover: () => Promise.resolve(), refresh: () => {} });
+    panel.set(filed, { ...view, recovery: { code, planVersion: 3 } });
+    expect(root.querySelector('button[data-act="coordination-recover"]')).toBeNull();
+    expect(root.querySelector(".rail-coordination-next")?.textContent).toMatch(/^Next: .*\. That takes a new version of the plan\.$/);
+  });
   it("offers none without a proposal or with a child withheld", () => {
     const root = document.createElement("div");
     const panel = mountCoordinationPanel(root, { confirm: () => Promise.resolve(), recover: () => Promise.resolve(), refresh: () => {} });
diff --git a/web/test/room.test.ts b/web/test/room.test.ts
index 20de4c17..a1effeb8 100644
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -996,7 +996,7 @@ describe("the room page", () => {
       const { p } = await withFlow({ nodes: [], coordination });
       const panel = p.app.querySelector<HTMLElement>(".room-body .rail-coordination")!;
       expect(panel.hidden).toBe(false);
-      expect(panel.querySelector('[data-node="contract"] button')!.hasAttribute("disabled")).toBe(true);
+      expect(panel.querySelector('[data-node="contract"] [data-waiting]')).not.toBeNull();
       expect(p.app.querySelector(".rail-part, .rail-parent")).toBeNull();
     });
 
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/coordination.test.ts test/room.test.ts)
```

Expected:

```text
FAIL  test/coordination.test.ts > coordination controls > binds a child authorization to its fingerprint and version
FAIL  test/coordination.test.ts > coordination controls > binds the parent confirmation to the exact plan and hash
FAIL  test/coordination.test.ts > coordination controls > keeps an open box and its focus while its plan is the same, and closes it when the plan moves
FAIL  test/coordination.test.ts > coordination controls > says a refusal and asks for a fresh summary
FAIL  test/coordination.test.ts > coordination panel > draws a distinct plan and live coordination diagram
... and 4 more
Tests 9 failed | 87 passed (96)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/src/app.css b/web/src/app.css
index 61ad377c..4f6f16fa 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1640,13 +1640,12 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rail-coordination-node { --lane: var(--flow-writer); border-left: 3px solid var(--lane); padding-left: 8px; }
 .rail-coordination-node[data-tone="judge"] { --lane: var(--flow-judge); }
 .rail-coordination-head { display: flex; gap: 6px; align-items: center; background: none; border: 0; padding: 0; font: inherit; color: inherit; }
-.rail-coordination-head:disabled { color: var(--muted-foreground); opacity: 0.7; }
+.rail-coordination-head[data-waiting] { color: var(--muted-foreground); }
 .rail-coordination-meta, .rail-coordination-links { display: flex; flex-wrap: wrap; gap: 8px; color: var(--muted-foreground); font-size: var(--text-small); }
 .rail-coordination-edge { color: var(--muted-foreground); font-size: var(--text-small); }
 .rail-coordination-edge[data-state="pending"] { opacity: 0.7; }
 .rail-coordination-restricted { margin: 0; color: var(--muted-foreground); font-style: italic; }
 .rail-coordination-act { justify-self: start; }
-.rail-coordination-status:empty { display: none; }
 
 /* Unified section sub-tabs (Policies and Routines): on the header's own surface so they read as its
    lower edge; the hairline under them ends the chrome. The current one (aria-current) takes the full
diff --git a/web/src/coordination.ts b/web/src/coordination.ts
index 0b175681..f251030c 100644
--- a/web/src/coordination.ts
+++ b/web/src/coordination.ts
@@ -7,9 +7,11 @@
 
 import { reasonText } from "./reasons";
 import { explain } from "./settings-api";
-import { plural } from "./format";
+import { plural, usd } from "./format";
 import { outLink } from "./links";
-import { el } from "./controls";
+import { SignInRequired } from "./api";
+import { askInPlace, type ConfirmBox } from "./confirm-box";
+import { button, el } from "./controls";
 import { personaLabel, tone } from "./flow";
 import { glyph, glyphFor } from "./glyphs";
 import type { CoordinationConfirmation, CoordinationEdge, CoordinationFlow, CoordinationNode, CoordinationView } from "./summary";
@@ -31,17 +33,18 @@ function state(n: CoordinationNode): string {
   return n.kind === "integration" ? "not started" : "planned";
 }
 
-// renderCoordinationNode is one child or integration. A node that cannot start yet is a disabled
-// button; a filed child links to its own room and its GitHub issue or PR.
+// renderCoordinationNode is one child or integration: its name, its state, and links to its own room and
+// its GitHub issue or PR once filed. One that cannot start yet is drawn muted, and its state says why.
 export function renderCoordinationNode(n: CoordinationNode): HTMLLIElement {
   const li = el("li", { className: "rail-coordination-node" });
   li.dataset.node = n.id;
   li.dataset.kind = n.kind;
   const role = n.roles[0] ?? "";
   li.dataset.tone = tone(role);
-  const b = el("button", { type: "button", disabled: n.disabled, className: "rail-coordination-head" });
-  b.append(glyph(glyphFor(role, role)), el("span", { className: "rail-coordination-name", textContent: label(n) }));
-  li.append(b);
+  const head = el("div", { className: "rail-coordination-head" });
+  if (n.disabled) head.dataset.waiting = "";
+  head.append(glyph(glyphFor(role, role)), el("span", { className: "rail-coordination-name", textContent: label(n) }));
+  li.append(head);
   const meta = el("div", { className: "rail-coordination-meta" });
   if (n.repository) meta.append(el("span", { className: "rail-coordination-repo", textContent: n.repository }));
   meta.append(el("span", { className: "rail-coordination-state", textContent: [state(n), n.reason && reasonText(n.reason)].filter(Boolean).join(" · ") }));
@@ -80,6 +83,11 @@ function confirmation(v: CoordinationView, part: Pick<CoordinationConfirmation,
     reservedMicroUSD: v.budget.planningReservedMicroUSD ?? 0, settledMicroUSD: v.budget.planningSettledMicroUSD ?? 0 } };
 }
 
+// A plan's own figures, as the factory's plan carries them; anything else is not a number to show.
+const upTo = (micro: unknown) => (typeof micro === "number" && micro > 0 ? `Costs up to ${usd(micro)}.` : undefined);
+const childBudget = (v: CoordinationView, id: string) =>
+  (v.plan.children as { id?: string; budgetMicroUSD?: unknown }[] | undefined)?.find((c) => c.id === id)?.budgetMicroUSD;
+
 // mountCoordinationPanel appends a hidden panel to root; set draws a family, or hides the panel
 // when the room is not a coordination parent. With controls and a fully readable view, a node that
 // waits for a confirmation offers it, bound to the exact plan, hash and fingerprint shown.
@@ -87,34 +95,49 @@ export function mountCoordinationPanel(root: HTMLElement, controls?: Coordinatio
   const section = el("section", { className: "rail-coordination", hidden: true });
   section.setAttribute("aria-label", "Coordination");
   root.append(section);
+  let drawn = ""; // what the panel shows, to skip a summary that moved something else
+  let acts = new Map<string, HTMLElement>(); // the acts on show, by what each is bound to
   return {
     el: section,
     set(f, v) {
       section.hidden = !f;
-      if (!f) { section.replaceChildren(); return section; }
-      const status = el("p", { className: "rail-coordination-status" });
-      status.setAttribute("role", "status");
+      if (!f) { section.replaceChildren(); acts = new Map(); drawn = ""; return section; }
+      const now = JSON.stringify([f, v]);
+      if (now === drawn) return section; // nothing moved: the reader's focus and open box stay
+      drawn = now;
+      const had = section.contains(document.activeElement) ? document.activeElement as HTMLElement : null;
+      const kept = new Map<string, HTMLElement>();
       const decide = controls && v && v.restrictedChildren === 0 && f.restrictedChildren === 0 && v.planHash === f.planHash ? controls : undefined;
-      const press = (label: string, name: string, run: () => Promise<void>): HTMLButtonElement => {
-        const b = el("button", { type: "button", textContent: label, className: "rail-coordination-act" });
-        b.dataset.act = name;
-        b.onclick = () => {
-          b.disabled = true;
-          status.textContent = "";
-          run().catch((e: unknown) => { status.textContent = `Not recorded. ${explain(e instanceof Error ? e.message : String(e))}`; })
-            .finally(() => decide!.refresh());
-        };
-        return b;
+      // An act keeps its place across summaries while what it is bound to is the same: a box the reader
+      // opened stays open, and one whose plan, hash or fingerprint moved goes with its button.
+      const press = (ask: Omit<ConfirmBox, "onCancel">, label: string, name: string, bound: unknown): HTMLElement => {
+        const key = `${name} ${JSON.stringify(bound)}`;
+        let host = acts.get(key);
+        if (!host) {
+          host = el("div", { className: "rail-coordination-act" });
+          const b = button(label, name, () => askInPlace(b, ask));
+          host.append(b);
+        }
+        kept.set(key, host);
+        return host;
+      };
+      const say = (run: () => Promise<void>) => async () => {
+        try { await run(); } catch (e) {
+          if (e instanceof SignInRequired) throw e;
+          throw new Error(`Not recorded. ${explain(e instanceof Error ? e.message : String(e))}`);
+        } finally { decide!.refresh(); }
       };
-      const act = (label: string, name: string, c: CoordinationConfirmation) => press(label, name, () => decide!.confirm(c));
       const head = el("h2", { className: "rail-coordination-title", textContent: `Coordination · plan v${f.planVersion} ${f.planHash.slice(0, 7)}` });
       const nodes = el("ol", { className: "rail-coordination-nodes" });
       nodes.append(...f.nodes.map((n) => {
         const li = renderCoordinationNode(n);
         const fp = v?.children.find((c) => c.id === n.childID)?.fingerprint;
         if (decide && v && n.requiredConfirmation === "child" && n.childID && fp) {
-          li.append(act(`Authorize ${n.childID}`, "coordination-authorize",
-            confirmation(v, { child: { childID: n.childID, childFingerprint: fp, planVersion: v.plan.version } })));
+          const c = confirmation(v, { child: { childID: n.childID, childFingerprint: fp, planVersion: v.plan.version } });
+          li.append(press({ title: `Authorize ${n.childID}?`,
+            consequence: `Maku may open an issue in ${n.repository ?? "its repository"} and run agents there for this part of the plan.`,
+            cost: upTo(childBudget(v, n.childID)), confirmLabel: "Authorize", onConfirm: say(() => decide.confirm(c)) },
+          `Authorize ${n.childID}`, "coordination-authorize", c));
         }
         return li;
       }));
@@ -123,19 +146,31 @@ export function mountCoordinationPanel(root: HTMLElement, controls?: Coordinatio
       edges.append(...f.edges.map((e) => renderEdge(e, names)));
       section.replaceChildren(head);
       if (decide && v && f.nodes.some((n) => n.requiredConfirmation === "parent")) {
-        section.append(act(`Confirm plan v${v.plan.version}`, "coordination-confirm", confirmation(v, { parent: { planHash: v.planHash } })));
+        const c = confirmation(v, { parent: { planHash: v.planHash } });
+        section.append(press({ title: `Confirm plan v${v.plan.version}?`,
+          consequence: `The plan becomes work: ${plural(v.children.length, "child", "children")}, each with its own pull request, once its repository's maintainer authorizes it.`,
+          cost: upTo((v.plan.budget as { totalMicroUSD?: unknown } | undefined)?.totalMicroUSD), confirmLabel: "Confirm the plan",
+          onConfirm: say(() => decide.confirm(c)) }, `Confirm plan v${v.plan.version}`, "coordination-confirm", c));
       }
       const rec = v?.recovery;
       if (decide?.recover && rec && /^[a-z][a-z_]{0,47}$/.test(rec.code)) {
         const r = { code: rec.code, planVersion: rec.planVersion };
-        section.append(press(reasonText(rec.code).replace(/\.$/, ""), "coordination-recover", () => decide.recover!(r)));
+        const what = reasonText(rec.code).replace(/\.$/, "");
+        // The factory refuses these two here: they are a new version of the plan, and its confirmations.
+        if (rec.code === "revise_plan" || rec.code === "increase_budget") {
+          section.append(el("p", { className: "rail-coordination-next", textContent: `Next: ${reasonText(rec.code)} That takes a new version of the plan.` }));
+        } else section.append(press({ title: `${what}?`, consequence: "Maku takes this one step on the plan shown here, and nothing else.",
+          cost: "It may start another agent run, within the plan's budget.", confirmLabel: "Go ahead",
+          onConfirm: say(() => decide.recover!(r)) }, what, "coordination-recover", r));
       }
-      section.append(nodes, status);
+      section.append(nodes);
       if (f.edges.length) section.append(edges);
       if (f.restrictedChildren > 0) {
         const n = f.restrictedChildren;
         section.append(el("p", { className: "rail-coordination-restricted", textContent: `${plural(n, "child", "children")} you cannot read` }));
       }
+      acts = kept;
+      if (had?.isConnected) had.focus();
       return section;
     },
   };
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/coordination.test.ts test/room.test.ts)
```

Expected:

```text
Tests 96 passed (96)
```

- [ ] **Step 5: Commit**

```bash
git add web/src/app.css web/src/coordination.ts web/test/coordination.test.ts web/test/room.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): ask before a plan is confirmed, with what it may cost, and keep the box across summaries"
```

---

## PR 6: keep the reader's place and make every control reachable

### Task 17: A refresh keeps your place

**Requirement:** S13. Each refresh rebuilt its block: open folds closed and focus went back to the top of the page.

A block under an open question is not redrawn.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/chat.ts`
- Create: `web/src/keep.ts`
- Modify: `web/src/room-capabilities.ts`
- Modify: `web/src/room-lessons.ts`
- Modify: `web/src/rooms-table.ts`
- Test: `web/test/chat.test.ts`
- Create: `web/test/keep.test.ts`
- Test: `web/test/room-capabilities.test.ts`
- Test: `web/test/room-lessons.test.ts`
- Test: `web/test/room.test.ts`
- Test: `web/test/rooms-table.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: `keep.ts` `keepPlace(host, redraw)`; a kept part carries `data-keep`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/chat.test.ts b/web/test/chat.test.ts
index a3b60768..fc2e4ab2 100644
--- a/web/test/chat.test.ts
+++ b/web/test/chat.test.ts
@@ -37,6 +37,21 @@ function view(events: RoomEvent[], cap = 5000, you?: string): { el: HTMLElement;
   return { el, v };
 }
 
+describe("ChatView refresh", () => {
+  it("keeps a command the reader opened open, and focused, when its result lands", () => {
+    const { el, v } = view([ev(1, "tool_call", { callId: "c", tool: "terminal", args: { command: "make" } })]);
+    document.body.replaceChildren(el);
+    const row = () => el.querySelector<HTMLDetailsElement>("details.tool")!;
+    const before = row();
+    before.open = true;
+    before.querySelector<HTMLElement>(":scope > summary")!.focus();
+    v.apply(ev(2, "tool_result", { callId: "c", status: "ok", output: "done", truncated: false, bytes: 4 }));
+    expect(row()).not.toBe(before);
+    expect(row().open).toBe(true);
+    expect(document.activeElement).toBe(row().querySelector(":scope > summary"));
+  });
+});
+
 describe("ChatView messages", () => {
   it("renders a chat message as a bubble with the actor and its markdown", () => {
     const { el } = view([ev(1, "message", { kind: "chat", text: "two **words**", delivery: "none" })]);
diff --git a/web/test/keep.test.ts b/web/test/keep.test.ts
new file mode 100644
index 00000000..0cacc2a9
--- /dev/null
+++ b/web/test/keep.test.ts
@@ -0,0 +1,33 @@
+import { afterEach, describe, expect, it } from "vitest";
+import { keepPlace } from "../src/keep";
+
+afterEach(() => document.body.replaceChildren());
+
+const row = (id: string) => `<li data-keep="${id}"><details open><summary>${id}</summary></details><a href="/p">project</a><button data-act="stop">Stop</button></li>`;
+
+describe("keepPlace", () => {
+  it("keeps each row's fold and the focus, when rows move and arrive", () => {
+    const host = document.createElement("ul");
+    document.body.append(host);
+    host.innerHTML = row("a") + row("b");
+    const at = (id: string) => host.querySelector<HTMLElement>(`[data-keep="${id}"]`)!;
+    at("b").querySelector("details")!.open = false;
+    at("b").querySelector("a")!.focus();
+    keepPlace(host, () => { host.innerHTML = row("new") + row("b") + row("a"); });
+    expect(["new", "b", "a"].map((id) => at(id).querySelector("details")!.open)).toEqual([true, false, true]);
+    expect(document.activeElement).toBe(at("b").querySelector("a")); // not the first link to the same page
+  });
+
+  it("leaves the focus alone when it was elsewhere, or when its row is gone", () => {
+    const host = document.createElement("ul");
+    const outside = document.createElement("button");
+    document.body.append(host, outside);
+    host.innerHTML = row("a");
+    outside.focus();
+    keepPlace(host, () => { host.innerHTML = row("a"); });
+    expect(document.activeElement).toBe(outside);
+    host.querySelector("a")!.focus();
+    keepPlace(host, () => { host.innerHTML = row("b"); });
+    expect(document.activeElement).toBe(document.body);
+  });
+});
diff --git a/web/test/room-capabilities.test.ts b/web/test/room-capabilities.test.ts
index 49a404a6..ebe52cc0 100644
--- a/web/test/room-capabilities.test.ts
+++ b/web/test/room-capabilities.test.ts
@@ -229,4 +229,20 @@ describe("room capabilities panel", () => {
     ctrl.setFindings([], false);
     expect(host.querySelector<HTMLElement>('[data-binding="infra-plan-v1"] button')?.hasAttribute("disabled")).toBe(false);
   });
+
+  it("keeps an open Details open, and the focus, across a refresh", async () => {
+    const host = document.createElement("section");
+    document.body.replaceChildren(host);
+    let calls = 0;
+    const get = vi.fn(async () => jsonResp({ actions: [], grants: [{ grantID: "g1", bindingID: "b", operation: "database.health", target: "db", environment: "prod",
+      state: "active", audience: "a", scopeDigest: "0123456789abcdef0", expiresAt: "2026-12-21T15:00:00Z", callsSpent: ++calls, maxCalls: 5, canStop: true }] }));
+    const ctrl = mountCapabilities(host, "r1234567", { get: get as unknown as typeof fetch });
+    await ctrl.refresh();
+    host.querySelector("details")!.open = true;
+    host.querySelector<HTMLElement>('[data-act="cap-stop"]')!.focus();
+    await ctrl.refresh();
+    expect(host.textContent).toContain("2/5 calls used");
+    expect(host.querySelector("details")!.open).toBe(true);
+    expect(document.activeElement).toBe(host.querySelector('[data-act="cap-stop"]'));
+  });
 });
diff --git a/web/test/room-lessons.test.ts b/web/test/room-lessons.test.ts
index 9d14fbf8..ed0bf144 100644
--- a/web/test/room-lessons.test.ts
+++ b/web/test/room-lessons.test.ts
@@ -248,4 +248,29 @@ describe("mountRoomLessons", () => {
     expect(omitted.textContent).toBe("2 omitted by cap");
     expect(omitted.getAttribute("href")).toBe("/learning?repo=Smana%2Fmaku");
   });
+
+  it("leaves its folds, focus and open box alone when a summary changes nothing here", async () => {
+    let recalls = 1;
+    const get = vi.fn(async () => jsonResp({ enabled: true, repository: "smana/maku", viewer: { canTeach: false, canStop: true, canResume: false },
+      runs: ["r1aaaaaa", "r2aaaaaa"].map((runID) => ({ runID, role: "implementer", outcome: "served", at: "2026-12-01T10:00:00Z", lessons: [{ ...makeLesson(1), recallCount: recalls }] })) }));
+    const host = document.createElement("div");
+    document.body.replaceChildren(host);
+    const ctrl = mountRoomLessons(host, "3kq7x2ma", get as unknown as typeof fetch);
+    await ctrl.refresh();
+    const folds = () => [...host.querySelectorAll<HTMLDetailsElement>("details")];
+    const first = folds()[0];
+    first.open = false;
+    await ctrl.refresh();
+    expect(folds()[0]).toBe(first); // unchanged: not rebuilt
+    folds()[1].querySelector("summary")!.focus();
+    recalls = 2;
+    await ctrl.refresh();
+    expect(folds()[0]).not.toBe(first);
+    expect(folds().map((d) => d.open)).toEqual([false, true]);
+    expect(document.activeElement).toBe(folds()[1].querySelector("summary"));
+    host.querySelector<HTMLButtonElement>('[data-act="stop-lesson"]')!.click();
+    recalls = 3;
+    await ctrl.refresh();
+    expect(host.querySelector(".confirm-box")).not.toBeNull();
+  });
 });
diff --git a/web/test/room.test.ts b/web/test/room.test.ts
index a1effeb8..a4a0f207 100644
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -928,7 +928,8 @@ describe("the room page", () => {
         if (++reads === 2) throw new Error("render failed");
         return status;
       } });
-      const p = page((async () => ({ ok: true, status: 200, json: async () => body })) as unknown as typeof fetch);
+      // Only the summary fails: the rail's other blocks read their own answers.
+      const p = page((async (url: string) => ({ ok: true, status: 200, json: async () => (String(url).endsWith("/summary") ? body : {}) })) as unknown as typeof fetch);
       await vi.advanceTimersByTimeAsync(0);
       expect(p.app.querySelector('[data-block="policy"]')).toBeNull();
       expect(p.phase()).toBeUndefined();
diff --git a/web/test/rooms-table.test.ts b/web/test/rooms-table.test.ts
index f003a643..12c124e2 100644
--- a/web/test/rooms-table.test.ts
+++ b/web/test/rooms-table.test.ts
@@ -123,6 +123,17 @@ describe("renderRoomsTable", () => {
     expect(document.activeElement?.getAttribute("href")).toBe("/r/aaaaaaaa");
   });
 
+  it("keeps the focus on the same room's project link, not the first link to that project", () => {
+    const host = document.createElement("div");
+    document.body.append(host);
+    const two = ["aaaaaaaa", "bbbbbbbb"].map((id) => ({ ...rows[0], id, project: { id: "k3f7a2qz", title: "Two rooms", number: 7 } }) as unknown as RoomRow);
+    const t = renderRoomsTable(host, { ...quiet, rows: two, sort: DEFAULT_SORT });
+    const link = (row: number) => [...t.tBodies[0].rows[row].querySelectorAll("a")].find((a) => a.getAttribute("href")!.startsWith("/projects"))!;
+    link(1).focus();
+    renderRoomsTable(host, { ...quiet, rows: two, sort: DEFAULT_SORT });
+    expect(document.activeElement).toBe(link(1));
+  });
+
   it("puts its table back in a host that was emptied", () => {
     const host = document.createElement("div");
     const t = renderRoomsTable(host, { ...quiet, rows, sort: DEFAULT_SORT });
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/chat.test.ts test/keep.test.ts test/room-capabilities.test.ts test/room-lessons.test.ts test/room.test.ts test/rooms-table.test.ts)
```

Expected:

```text
FAIL  test/chat.test.ts > ChatView refresh > keeps a command the reader opened open, and focused, when its result lands
FAIL  test/keep.test.ts  (its new import does not exist yet)
FAIL  test/room-capabilities.test.ts > room capabilities panel > keeps an open Details open, and the focus, across a refresh
FAIL  test/room-lessons.test.ts > mountRoomLessons > leaves its folds, focus and open box alone when a summary changes nothing here
FAIL  test/rooms-table.test.ts > renderRoomsTable > keeps the focus on the same room's project link, not the first link to that project
Tests 4 failed | 221 passed (225)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 35215cc7..f90c70fe 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -535,6 +535,11 @@ section's tabs, one sentence with a docs link (`intros.ts`), then main. The tab
 The shell stays around each (`web/src/states.ts`): `loadingSkeleton` says what is loading; `emptyState`
 says what the thing is and how to get one; `renderFetchError` is the message beside a real Retry button.
 
+### Refresh
+A refresh leaves an unchanged block alone, and redraws a changed one through `keepPlace` (`web/src/keep.ts`),
+which keeps its folds and its focus; a row that can move carries `data-keep`. A block with an open
+confirmation, form or typed text is not redrawn under the reader.
+
 ### Filters
 A filter lives in the address: `readQuery` and `syncQuery` (`web/src/query.ts`), so a reload, Back and a
 shared link keep it.
diff --git a/web/src/chat.ts b/web/src/chat.ts
index 43fc7362..5f17a41a 100644
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -997,7 +997,12 @@ export class ChatView {
     const old = this.rows.get(seq);
     if (old && old.dataset.plumbing === row.dataset.plumbing && old.dataset.flow === flow) {
       const step = this.stepOf(old);
+      // A command the reader opened stays open when its result lands, and keeps the focus.
+      if (old instanceof HTMLDetailsElement && row instanceof HTMLDetailsElement) row.open ||= old.open;
+      const summary = old.querySelector(":scope > summary");
+      const had = summary !== null && summary === document.activeElement;
       old.replaceWith(row); // inside its fold or step, if in one: a resend never doubles a line
+      if (had) row.querySelector<HTMLElement>(":scope > summary")?.focus({ preventScroll: true });
       this.rows.set(seq, row);
       this.heads(this.seqs.indexOf(seq));
       if (step) {
diff --git a/web/src/keep.ts b/web/src/keep.ts
new file mode 100644
index 00000000..cbc95c30
--- /dev/null
+++ b/web/src/keep.ts
@@ -0,0 +1,31 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// A block redrawn from fresher data keeps the reader's place in it: each fold as they left it, and the
+// focus on the same control. A row that may move carries data-keep, its own name; what is inside is found
+// again by its row, its kind and its rank there.
+
+const controls = "a, button, input, select, textarea, summary";
+
+function names(host: HTMLElement, selector: string): Map<string, HTMLElement> {
+  const out = new Map<string, HTMLElement>();
+  const seen = new Map<string, number>();
+  for (const e of host.querySelectorAll<HTMLElement>(selector)) {
+    const kind = `${e.closest<HTMLElement>("[data-keep]")?.dataset.keep ?? ""} ${e.localName} ${e.dataset.act ?? ""}`;
+    const n = seen.get(kind) ?? 0;
+    seen.set(kind, n + 1);
+    out.set(`${kind} ${n}`, e);
+  }
+  return out;
+}
+
+export function keepPlace(host: HTMLElement, redraw: () => void): void {
+  const folds = [...names(host, "details")].map(([name, d]) => [name, (d as HTMLDetailsElement).open] as const);
+  const focused = [...names(host, controls)].find(([, e]) => e === document.activeElement)?.[0];
+  redraw();
+  const now = names(host, "details");
+  for (const [name, open] of folds) {
+    const d = now.get(name) as HTMLDetailsElement | undefined;
+    if (d) d.open = open;
+  }
+  if (focused) names(host, controls).get(focused)?.focus({ preventScroll: true });
+}
diff --git a/web/src/room-capabilities.ts b/web/src/room-capabilities.ts
index 73a8c661..7907a3d9 100644
--- a/web/src/room-capabilities.ts
+++ b/web/src/room-capabilities.ts
@@ -5,6 +5,7 @@
 // nothing is available for this viewer, and aborts/drops stale previews on handoff or identity
 // change so no prior viewer's signed preview can linger.
 
+import { keepPlace } from "./keep";
 import { statePill, toneOf } from "./badges";
 import { capability, type CapabilityAction, type CapabilityActionItem, type CapabilityGrantView, type CapabilityView } from "./api";
 import { button, el } from "./controls";
@@ -77,7 +78,7 @@ export function mountCapabilities(
 
   const renderActionItem = (item: CapabilityActionItem): HTMLLIElement => {
     const li = el("li", { className: "cap-card cap-action-card" });
-    li.dataset.binding = item.bindingID;
+    li.dataset.binding = li.dataset.keep = item.bindingID;
     const head = el("div", { className: "cap-card-head" });
     head.append(
       el("strong", { className: "cap-target", textContent: item.target }),
@@ -118,7 +119,7 @@ export function mountCapabilities(
   const renderGrant = (g: CapabilityGrantView): HTMLLIElement => {
     const li = el("li", { className: "cap-card cap-grant-card" });
     li.id = `capability-${g.grantID}`;
-    li.dataset.grant = g.grantID;
+    li.dataset.grant = li.dataset.keep = g.grantID;
     li.dataset.state = g.state;
 
     const head = el("div", { className: "cap-card-head" });
@@ -204,9 +205,11 @@ export function mountCapabilities(
       host.replaceChildren();
       return;
     }
-    actionList.replaceChildren(...view.actions.map(renderActionItem));
-    grantList.replaceChildren(...visibleGrants.map(renderGrant));
-    findingList.replaceChildren(...findings.map(renderFinding));
+    keepPlace(host, () => {
+      actionList.replaceChildren(...view.actions.map(renderActionItem));
+      grantList.replaceChildren(...visibleGrants.map(renderGrant));
+      findingList.replaceChildren(...findings.map(renderFinding));
+    });
     actionList.hidden = view.actions.length === 0;
     grantList.hidden = visibleGrants.length === 0;
     findingList.hidden = findings.length === 0;
diff --git a/web/src/room-lessons.ts b/web/src/room-lessons.ts
index 7a266620..61622e79 100644
--- a/web/src/room-lessons.ts
+++ b/web/src/room-lessons.ts
@@ -4,6 +4,7 @@
 // lets any room reader mark one "Not relevant here", and lets repository writers stop
 // an active lesson in one click. Every untrusted string enters the DOM as text.
 
+import { keepPlace } from "./keep";
 import { askInPlace, stopLessonAsk } from "./confirm-box";
 import { SignInRequired } from "./api";
 import { statePill, toneOf } from "./badges";
@@ -35,6 +36,7 @@ export function mountRoomLessons(
 ): { refresh(): Promise<void> } {
   let reqSeq = 0;
   let busy = false;
+  let drawn = "";
 
   const setDisabled = (disabled: boolean) => {
     for (const b of host.querySelectorAll<HTMLButtonElement>("button")) {
@@ -42,7 +44,12 @@ export function mountRoomLessons(
     }
   };
 
-  const render = (data: RoomLessonsResponse) => {
+  const render = (data: RoomLessonsResponse, acted: boolean) => {
+    // A summary that moved something else leaves the block, its folds and its focus alone; an open box
+    // is not redrawn under the reader. The next refresh after it closes catches up.
+    const key = JSON.stringify(data);
+    if (!acted && (key === drawn || host.querySelector(".confirm-box"))) return;
+    drawn = key;
     if (!data.enabled) {
       host.replaceChildren();
       return;
@@ -81,7 +88,7 @@ export function mountRoomLessons(
       void fn()
         .then(async () => {
           busy = false;
-          await refresh();
+          await load(true);
         })
         .catch((err) => {
           busy = false;
@@ -139,7 +146,7 @@ export function mountRoomLessons(
         if (canStop) {
           const stopBtn = button("Stop", "stop-lesson", () => askInPlace(stopBtn, {
             ...stopLessonAsk(lesson.id),
-            onConfirm: async () => { await actOnLesson(repo, lesson.number, { action: "stop" }, get); await refresh(); },
+            onConfirm: async () => { await actOnLesson(repo, lesson.number, { action: "stop" }, get); await load(true); },
           }));
           actions.append(stopBtn);
         }
@@ -152,6 +159,7 @@ export function mountRoomLessons(
 
     for (const run of runs) {
       const runBox = el("div", { className: "room-lessons-run" });
+      runBox.dataset.keep = run.runID;
       const rolePrefix = run.role ? `${run.role} · ` : "";
       if (run.outcome === "skipped") {
         runBox.append(el("p", { className: "room-lessons-status", textContent: `${rolePrefix}Lessons skipped for this task` }));
@@ -184,21 +192,23 @@ export function mountRoomLessons(
       section.append(runBox);
     }
 
-    host.replaceChildren(section);
+    keepPlace(host, () => host.replaceChildren(section));
   };
 
-  const refresh = async (): Promise<void> => {
+  // load draws the lessons again; acted is after the viewer's own act, which always redraws.
+  const load = async (acted: boolean): Promise<void> => {
     const seq = ++reqSeq;
     try {
       const data = await fetchRoomLessons(roomID, get);
       if (seq !== reqSeq) return;
       onLoaded?.(data);
-      render(data);
+      render(data, acted);
     } catch {
       if (seq !== reqSeq) return;
+      drawn = "";
       host.replaceChildren();
     }
   };
 
-  return { refresh };
+  return { refresh: () => load(false) };
 }
diff --git a/web/src/rooms-table.ts b/web/src/rooms-table.ts
index 40b6569d..1b627805 100644
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -3,6 +3,7 @@
 // The rooms table: one row of GET /api/rooms as data, its order and search, and its cells. The
 // Rooms list (view.ts) renders it, and view.ts re-exports the names it exported before the move.
 
+import { keepPlace } from "./keep";
 import { reasonText } from "./reasons";
 import { plural, timeEl } from "./format";
 import { statusIcon } from "./icons";
@@ -356,10 +357,12 @@ export function renderRoomsTable(host: HTMLElement, opts: RoomsTableOptions): HT
     else th.removeAttribute("aria-sort");
     arrow.textContent = on ? (opts.sort.dir === "asc" ? "↑" : "↓") : "";
   }
-  const focused = document.activeElement instanceof HTMLAnchorElement && m.tbody.contains(document.activeElement)
-    ? document.activeElement.getAttribute("href") : null;
-  m.tbody.replaceChildren(...opts.rows.map((r) => roomRow(r, opts.now)));
-  if (focused) [...m.tbody.querySelectorAll("a")].find((l) => l.getAttribute("href") === focused)?.focus();
+  const { tbody } = m;
+  keepPlace(tbody, () => tbody.replaceChildren(...opts.rows.map((r) => {
+    const tr = roomRow(r, opts.now);
+    tr.dataset.keep = r.id;
+    return tr;
+  })));
   if (m.table.parentElement !== host) host.append(m.table);
   return m.table;
 }
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/chat.test.ts test/keep.test.ts test/room-capabilities.test.ts test/room-lessons.test.ts test/room.test.ts test/rooms-table.test.ts)
```

Expected:

```text
Tests 227 passed (227)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/chat.ts web/src/keep.ts web/src/room-capabilities.ts web/src/room-lessons.ts web/src/rooms-table.ts web/test/chat.test.ts web/test/keep.test.ts web/test/room-capabilities.test.ts web/test/room-lessons.test.ts web/test/room.test.ts web/test/rooms-table.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): keep the reader's place when a block refreshes"
```

### Task 18: Every target can be hit

**Requirement:** S14. Table links, folds and some form buttons were shorter than 40 px.

The step lines of a room's log grow to 44 px on a phone only. On a wide window they stay dense, as DESIGN says of a tool row.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Test: `web/test/polish.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: CSS only.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/polish.test.ts b/web/test/polish.test.ts
index d43af1ea..01cd4d11 100644
--- a/web/test/polish.test.ts
+++ b/web/test/polish.test.ts
@@ -99,7 +99,7 @@ describe("hit areas", () => {
   it("extends the small standalone controls with a centred pseudo-element of --hit", () => {
     const small = ".theme-toggle, .fork-here, .clip-toggle, .t-more, .cli-setup > summary";
     expect(decl(outside, small)).toMatch(/position:\s*relative/);
-    const after = decl(outside, small.split(", ").map((s) => `${s}::after`).join(", "));
+    const after = decl(outside, `${small}, a.mode-badge, a.state-pill`.split(", ").map((s) => `${s}::after`).join(", "));
     expect(after).toMatch(/content:\s*""/);
     expect(after).toMatch(/position:\s*absolute/);
     expect(after).toMatch(/inset:\s*min\(0px,\s*\(100% - var\(--hit\)\) \/ 2\)/);
@@ -123,11 +123,19 @@ describe("hit areas", () => {
   it("sizes the room list's filters to the target", () => {
     expect(decl(outside, ".list-tools label, .list-tools select, .list-tools button")).toMatch(/min-height:\s*var\(--hit\)/);
   });
-  it("gives every form control on a phone a 44 px target", () => {
-    const sel = ".controls button, .controls select, .controls input:not([type=\"checkbox\"]), .needs button, .approval-decide input, .fork button, .fork input, .new-room button, .new-room input";
-    expect(decl(phone, sel)).toMatch(/min-height:\s*var\(--hit\)/);
-    expect(decl(phone, sel)).toMatch(/box-sizing:\s*border-box/);
-    expect(decl(outside, ".composer button, .needs button")).toMatch(/min-height:\s*var\(--hit\)/);
+  // jsdom has no layout: these hold the rules; the heights are read in a browser on the preview pages.
+  it("gives every form control and every fold a full target, at every width", () => {
+    const controls = ':is(.settings, .controls, .needs, .composer, .fork, .new-room) :is(button, select, textarea, input:not([type="checkbox"], [type="radio"]))';
+    expect(decl(outside, controls)).toMatch(/min-height:\s*var\(--hit\);\s*box-sizing:\s*border-box/);
+    expect(css).toContain("\nsummary { padding-block: max(0px, (var(--hit) - 1lh) / 2); }\n");
+  });
+  it("gives a link alone in a cell a full target", () => {
+    expect(css).toMatch(/\n\.settings td > a:only-child,[^{]*{\s*display: inline-flex; align-items: center; min-height: var\(--hit\);/);
+  });
+  it("grows the lines of a room's log on a phone, and only there", () => {
+    expect(decl(phone, ".tool summary")).toMatch(/min-height:\s*var\(--hit\)/);
+    expect(decl(phone, "details:is(.fold, .tool-result, .raw-events, .step-calls) > summary")).toMatch(/padding-block:\s*max\(4px/);
+    expect(decl(outside, ".tool summary")).not.toMatch(/min-height/);
   });
 });
 
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/polish.test.ts)
```

Expected:

```text
FAIL  test/polish.test.ts > hit areas > extends the small standalone controls with a centred pseudo-element of --hit
FAIL  test/polish.test.ts > hit areas > gives a link alone in a cell a full target
FAIL  test/polish.test.ts > hit areas > gives every form control and every fold a full target, at every width
FAIL  test/polish.test.ts > hit areas > grows the lines of a room's log on a phone, and only there
Tests 4 failed | 59 passed (63)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index f90c70fe..1ffd6d5d 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -250,7 +250,9 @@ names. Page
 gutters are 16 px at every width; the settings pages inset their content 16 px more. Group tightly, separate generously.
 
 Every interactive target reaches `--hit`: 40 px on a dense desktop, 44 px at 640 px and below. A
-control drawn smaller extends with a pseudo-element, never over a neighbour's.
+control drawn smaller extends with a pseudo-element, never over a neighbour's. That holds for a fold's
+`summary`, a form's controls and a link alone in a cell or a row. Two exceptions: a link inside a
+sentence, and the lines of a room's log above 640 px, which stay dense.
 
 ## Elevation & Depth
 
diff --git a/web/src/app.css b/web/src/app.css
index 4f6f16fa..d7a70e1c 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -222,6 +222,9 @@ summary::before {
   border: solid var(--placeholder); border-width: 0 1.5px 1.5px 0; rotate: -45deg;
 }
 details[open] > summary::before { rotate: 45deg; }
+/* Every fold is a full target. The lines of a room's log stay dense above a phone (their own padding). */
+summary { padding-block: max(0px, (var(--hit) - 1lh) / 2); }
+:is(.fold, .tool-result, .raw-events) > summary { padding-block: 4px; }
 :is(.brief-summary, .tool summary, .step-calls > summary, .run-setup > summary)::before { margin: 0 0 0 2px; align-self: center; }
 [id], section.needs, .class-card, .binding-card, .approval, [tabindex="-1"] {
   scroll-margin-top: calc(var(--header-h, 72px) + 16px);
@@ -384,8 +387,9 @@ button.send[aria-busy="true"] .icon { display: none; }
   .page-dock .status { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
   .composer-row .keys { display: none; }
   .seg input { inset: -8px 0; }
-  /* Touch: every form control is a full target, not only the dock's. */
-  .controls button, .controls select, .controls input:not([type="checkbox"]), .needs button, .approval-decide input, .fork button, .fork input, .new-room button, .new-room input { min-height: var(--hit); box-sizing: border-box; }
+  /* Touch: a line of the log is a full target too. */
+  .tool summary { min-height: var(--hit); box-sizing: border-box; }
+  details:is(.fold, .tool-result, .raw-events, .step-calls) > summary { padding-block: max(4px, (var(--hit) - 1lh) / 2); }
 }
 /* Not live: under the strip, why and when the page retries. The unsandboxed banner sits above the strip. */
 .banner, .banner-unsandboxed { background: color-mix(in srgb, var(--warning) 18%, var(--card)); color: var(--warning-foreground); padding: 6px 16px; }
@@ -419,13 +423,18 @@ button:hover { box-shadow: var(--shadow-border-hover); }
   summary::before { transition: rotate 150ms ease-out; }
 }
 button:disabled { opacity: .55; cursor: not-allowed; }
-/* The acts a reader comes to do get a full target: Send, approve, deny. */
-.composer button, .needs button { min-height: var(--hit); }
+/* Every form control is a full target; the header's and the log's small ones extend theirs below. */
+:is(.settings, .controls, .needs, .composer, .fork, .new-room) :is(button, select, textarea, input:not([type="checkbox"], [type="radio"])) { min-height: var(--hit); box-sizing: border-box; }
+/* So is a link that stands alone, in a cell or a row; one inside a sentence is as tall as its line. */
+.settings td > a:only-child, .settings td > div > a:first-child, .settings p > a:only-child, .room-lessons-manage, .rail-links li > a, .approval > a.approval-call, .grants-filter > a {
+  display: inline-flex; align-items: center; min-height: var(--hit); }
 .icon { width: 14px; height: 14px; flex: none; vertical-align: -2px; }
+a.mode-badge, a.state-pill { position: relative; }
+.invite label:has(input[type="checkbox"]) { display: inline-flex; gap: 6px; align-items: center; min-height: var(--hit); }
 /* The small standalone controls reach --hit through a centred ::after: it only grows, never
    shrinks a control already larger. Each has 8 px or more of inert space around it. */
 .theme-toggle, .fork-here, .clip-toggle, .t-more, .cli-setup > summary { position: relative; }
-.theme-toggle::after, .fork-here::after, .clip-toggle::after, .t-more::after, .cli-setup > summary::after {
+.theme-toggle::after, .fork-here::after, .clip-toggle::after, .t-more::after, .cli-setup > summary::after, a.mode-badge::after, a.state-pill::after {
   content: ""; position: absolute; inset: min(0px, (100% - var(--hit)) / 2);
 }
 /* The muted fold toggles darken on hover: a colour, the cheapest cue for a frequent act. */
@@ -901,7 +910,6 @@ pre { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 24em; overflow
 .confirm-box-fields .field { display: grid; gap: 8px; }
 .confirm-box-fields textarea { width: 100%; box-sizing: border-box; }
 .confirm-box-actions { display: flex; flex-wrap: wrap; gap: 8px; }
-.confirm-box-actions button { min-height: var(--hit); }
 .header-actions { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 8px; }
 .stop-discard { display: inline-flex; align-items: center; gap: 4px; font-size: var(--text-small); color: var(--brand-header-foreground); }
 button.destructive { color: var(--destructive-text); border-color: color-mix(in srgb, var(--destructive) 45%, var(--border)); }
@@ -1055,7 +1063,7 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .evidence-steps th { color: var(--muted-foreground); font-weight: 500; }
 .evidence-stale { color: var(--warning-foreground); }
 .raw-events { margin-top: 8px; }
-.raw-events > summary { cursor: pointer; padding: 4px 0; }
+.raw-events > summary { cursor: pointer; }
 /* Until the first frame (P9): three message shapes, pulsing where motion is welcome. */
 .skeleton { padding: 8px 16px; display: grid; gap: 12px; max-width: var(--log-w); }
 .sk-msg { height: 56px; border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card); }
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/polish.test.ts)
```

Expected:

```text
Tests 63 passed (63)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/test/polish.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): make every fold, form control and lone link a full target"
```

### Task 19: Announce only the news

**Requirement:** S15. A screen reader heard each refresh time, and every lesson's button was called "Stop".

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/autorefresh.ts`
- Modify: `web/src/lessons.ts`
- Modify: `web/src/room-lessons.ts`
- Modify: `web/src/room.ts`
- Modify: `web/src/rooms-table.ts`
- Test: `web/test/autorefresh.test.ts`
- Test: `web/test/room-lessons.test.ts`
- Test: `web/test/room.test.ts`
- Test: `web/test/view.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: `room.ts` `write` (private): text is written only when it changes.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/autorefresh.test.ts b/web/test/autorefresh.test.ts
index 73b3c853..91f60937 100644
--- a/web/test/autorefresh.test.ts
+++ b/web/test/autorefresh.test.ts
@@ -180,6 +180,20 @@ describe("mountAutoRefresh", () => {
   it("labels its controls for assistive tech", () => {
     const s = setup();
     expect(s.select.getAttribute("aria-label")).toBe("Auto-refresh interval");
-    expect(s.status.getAttribute("role")).toBe("status");
+  });
+  it("announces a failed refresh once, and never a time", async () => {
+    let answer = true;
+    const s = setup({ result: () => Promise.resolve(answer) });
+    const live = s.status.querySelector<HTMLElement>('[role="status"]')!;
+    expect(s.status.getAttribute("role")).toBeNull();
+    let writes = 0;
+    new MutationObserver((m) => { writes += m.length; }).observe(live, { childList: true, characterData: true, subtree: true });
+    await s.advance(10_000);
+    expect(s.status.textContent).toBe("Updated T10");
+    expect([live.textContent, writes]).toEqual(["", 0]);
+    answer = false;
+    await s.advance(10_000);
+    await s.advance(10_000); // fails again: nothing new to say
+    expect([live.textContent, writes]).toEqual(["Refresh failed", 1]);
   });
 });
diff --git a/web/test/room-lessons.test.ts b/web/test/room-lessons.test.ts
index ed0bf144..8482ad7d 100644
--- a/web/test/room-lessons.test.ts
+++ b/web/test/room-lessons.test.ts
@@ -245,7 +245,7 @@ describe("mountRoomLessons", () => {
 
     const omitted = host.querySelector<HTMLAnchorElement>("a.room-lessons-omitted")!;
     expect(omitted).not.toBeNull();
-    expect(omitted.textContent).toBe("2 omitted by cap");
+    expect(omitted.textContent).toBe("2 more did not fit");
     expect(omitted.getAttribute("href")).toBe("/learning?repo=Smana%2Fmaku");
   });
 
diff --git a/web/test/room.test.ts b/web/test/room.test.ts
index a4a0f207..00f982fb 100644
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -46,6 +46,9 @@ describe("the room page", () => {
     expect(banner.hidden).toBe(false);
     expect(banner.getAttribute("role")).toBe("alert");
     expect(banner.textContent).toContain("Not sandboxed: run ikely2yk runs without gVisor (ALLOW_UNSANDBOXED=1)");
+    const words = banner.firstChild;
+    p.last().recv(agent(1, "message", { kind: "chat", text: "hello", delivery: "none" }));
+    expect(banner.firstChild).toBe(words); // an alert written again is read aloud again
     const q = page();
     q.join(snapshot(), 0);
     expect(q.app.querySelector<HTMLElement>(".banner-unsandboxed")!.hidden).toBe(true);
diff --git a/web/test/view.test.ts b/web/test/view.test.ts
index 44a34ad1..f80567de 100644
--- a/web/test/view.test.ts
+++ b/web/test/view.test.ts
@@ -61,7 +61,7 @@ describe("listRooms", () => {
     ];
     await listRooms(el, (() => Promise.resolve(new Response(JSON.stringify(rows)))) as typeof fetch);
     const [first, second] = [...el.querySelectorAll("tbody tr")].map((tr) => [...tr.querySelectorAll("td")].map((td) => td.textContent));
-    expect(first).toEqual(["2", "#2266 <img src=x onerror=alert(1)>", "Smana/a", "Reviewing", "#2267", "—", "yacoriey"]);
+    expect(first).toEqual(["2 need you", "#2266 <img src=x onerror=alert(1)>", "Smana/a", "Reviewing", "#2267", "—", "yacoriey"]);
     expect(el.querySelector("tbody img")).toBeNull();
     expect(second).toEqual(["", "Room d66mo4b4", "", "Idle", "", "—", "d66mo4b4"]);
     expect(el.querySelectorAll("th[scope=col]").length).toBe(7);
@@ -195,7 +195,7 @@ describe("the room table", () => {
     const root = app();
     await listRooms(root, get as unknown as typeof fetch);
     const cells = [...root.querySelectorAll("tbody tr")].map((tr) => [...tr.querySelectorAll("td")].map((td) => td.textContent));
-    expect(cells[0][0]).toBe("2");
+    expect(cells[0][0]).toBe("2 need you"); // the words are for a screen reader; the pill shows the number
     expect(cells[0][1]).toBe("#74 Chat view");
     expect(cells[0][2]).toBe("o/b");
     expect(cells[2][1]).toBe("Room d66mo4b4");
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/autorefresh.test.ts test/room-lessons.test.ts test/room.test.ts test/view.test.ts)
```

Expected:

```text
FAIL  test/autorefresh.test.ts > mountAutoRefresh > announces a failed refresh once, and never a time
FAIL  test/room-lessons.test.ts > mountRoomLessons > deep-links Manage lessons and the omitted-count badge to /learning?repo=...
FAIL  test/room.test.ts > the room page > says above everything that a run is not sandboxed
FAIL  test/view.test.ts > listRooms > names the issue, title, task phase, PR and what needs you
FAIL  test/view.test.ts > the room table > renders one row per room with the task first and a needs pill
Tests 5 failed | 151 passed (156)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 1ffd6d5d..8cf93fc5 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -568,6 +568,11 @@ One word for one thing, whatever the wire calls it:
 | workflow | the agents a task runs (`profile`) | profile |
 | maintainer | who may write to the repository on GitHub | admin |
 
+### What is announced
+A live region is written only when its words change, and holds only news: a failed refresh, never the time
+of one. A greyed control says why in visible text beside it. A control's name starts with its visible
+label; one that repeats in a list adds which one ("Stop L-12").
+
 ### Names
 A person is `personName` (`web/src/person.ts`): "you", else `@login`, else the first four characters of the
 id. The kind a principal starts with (`human:`) is never shown; the whole id is the title, and sits beside
diff --git a/web/src/autorefresh.ts b/web/src/autorefresh.ts
index 28c24562..3d0fed9e 100644
--- a/web/src/autorefresh.ts
+++ b/web/src/autorefresh.ts
@@ -77,7 +77,11 @@ export function mountAutoRefresh(host: HTMLElement, refresh: () => Promise<boole
   pause.className = "refresh-pause";
   const status = document.createElement("span");
   status.className = "refresh-status";
-  status.setAttribute("role", "status");
+  // Only what went wrong is a live region: a time read aloud every ten seconds is noise.
+  const lead = document.createElement("span");
+  lead.setAttribute("role", "status");
+  const when = document.createElement("span");
+  status.append(lead, when);
   box.append(status, select, pause);
   host.append(box);
 
@@ -98,8 +102,9 @@ export function mountAutoRefresh(host: HTMLElement, refresh: () => Promise<boole
       pause.replaceChildren(icon(paused ? "play" : "pause"), label);
     }
     const at = updated ? time(updated) : "";
-    const lead = paused ? "Paused" : failed ? "Refresh failed" : "";
-    status.textContent = lead && at ? `${lead} · updated ${at}` : lead || (at ? `Updated ${at}` : "");
+    const said = paused ? "Paused" : failed ? "Refresh failed" : "";
+    if (lead.textContent !== said) lead.textContent = said;
+    when.textContent = !at ? "" : said ? ` · updated ${at}` : `Updated ${at}`;
     if (failed) status.dataset.failed = "true"; else delete status.dataset.failed;
   };
   const schedule = () => {
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index f5698321..c15d31b5 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -234,24 +234,18 @@ export async function mountLessonsPage(
     form.dataset.act = "teach-lesson";
     form.append(el("h2", { textContent: "Teach a lesson" }));
 
-    const textField = named(
-      el("textarea", {
-        name: "text",
-        rows: 2,
-        maxLength: 500,
-        required: true,
-        placeholder: "Run task chart:check before handoff when a chart changes.",
-      }),
-      "Lesson rule",
-    );
+    const textField = el("textarea", {
+      name: "text",
+      rows: 2,
+      maxLength: 500,
+      required: true,
+      placeholder: "Run task chart:check before handoff when a chart changes.",
+    });
     const classField = named(
       el("input", { type: "text", name: "class", placeholder: "All tasks (optional)" }),
       "Task class",
     );
-    const pathsField = named(
-      el("input", { type: "text", name: "paths", placeholder: "charts/**, docs/** (optional)" }),
-      "Path globs",
-    );
+    const pathsField = el("input", { type: "text", name: "paths", placeholder: "charts/**, docs/** (optional)" });
     const dataClassField = named(el("select", { name: "dataClass" }), "Data class");
     dataClassField.append(
       el("option", { value: "public", textContent: "public" }),
@@ -313,29 +307,23 @@ export async function mountLessonsPage(
     const form = el("form", { className: "lesson-edit-form" });
     form.dataset.act = "edit-lesson-form";
 
-    const textField = named(
-      el("textarea", {
-        name: "text",
-        rows: 2,
-        maxLength: 500,
-        required: true,
-        value: lesson.text,
-      }),
-      "Lesson rule",
-    );
+    const textField = el("textarea", {
+      name: "text",
+      rows: 2,
+      maxLength: 500,
+      required: true,
+      value: lesson.text,
+    });
     const classField = named(
       el("input", { type: "text", name: "class", value: lesson.class, placeholder: "All tasks (optional)" }),
       "Task class",
     );
-    const pathsField = named(
-      el("input", {
-        type: "text",
-        name: "paths",
-        value: (lesson.paths ?? []).join(", "),
-        placeholder: "charts/**, docs/** (optional)",
-      }),
-      "Path globs",
-    );
+    const pathsField = el("input", {
+      type: "text",
+      name: "paths",
+      value: (lesson.paths ?? []).join(", "),
+      placeholder: "charts/**, docs/** (optional)",
+    });
     const fields = el("div", { className: "lessons-teach-grid" });
     fields.append(
       labelled("Rule", textField),
@@ -480,14 +468,14 @@ export async function mountLessonsPage(
           }),
         );
       });
-      actions.append(editBtn);
+      actions.append(named(editBtn, `Edit ${lesson.id}`));
     }
     if (canStop && lesson.state === "active") {
       const stopBtn = button("Stop", "stop-lesson", () => askInPlace(stopBtn, {
         ...stopLessonAsk(lesson.id),
         onConfirm: () => runAsked(async () => { await actOnLesson(repo, lesson.number, { action: "stop" }, get); await load(); }),
       }));
-      actions.append(stopBtn);
+      actions.append(named(stopBtn, `Stop ${lesson.id}`));
     }
     if (canResume && (lesson.state === "stopped" || lesson.state === "suspended" || lesson.state === "dormant")) {
       const resumeBtn = button("Resume", "resume-lesson", () => {
@@ -509,7 +497,7 @@ export async function mountLessonsPage(
             setActionButtonsDisabled(false);
           });
       });
-      actions.append(resumeBtn);
+      actions.append(named(resumeBtn, `Resume ${lesson.id}`));
     }
     if (lesson.codifyPR) {
       const prLink = safePullRequestLink(repo, lesson.codifyPR, codifyPRUrls.get(lesson.number));
@@ -527,7 +515,7 @@ export async function mountLessonsPage(
           await load({ msg: pullRequest.created ? `Opened pull request #${pullRequest.number}.` : `Pull request #${pullRequest.number} is already open.`, tone: "ok" });
         }),
       }));
-      actions.append(codifyBtn);
+      actions.append(named(codifyBtn, `Codify ${lesson.id}`));
     }
     if (actions.childElementCount > 0) card.append(actions);
     return card;
diff --git a/web/src/room-lessons.ts b/web/src/room-lessons.ts
index 61622e79..2d7ee29c 100644
--- a/web/src/room-lessons.ts
+++ b/web/src/room-lessons.ts
@@ -8,7 +8,7 @@ import { keepPlace } from "./keep";
 import { askInPlace, stopLessonAsk } from "./confirm-box";
 import { SignInRequired } from "./api";
 import { statePill, toneOf } from "./badges";
-import { button, el } from "./controls";
+import { button, el, named } from "./controls";
 import { plural, timeText } from "./format";
 import { outLink } from "./links";
 import { personOf } from "./person";
@@ -142,13 +142,13 @@ export function mountRoomLessons(
             actOnLesson(repo, lesson.number, { action: "not_relevant", roomID, runID: run.runID }, get),
           );
         });
-        actions.append(voteBtn);
+        actions.append(named(voteBtn, `Not relevant here: ${lesson.id}`));
         if (canStop) {
           const stopBtn = button("Stop", "stop-lesson", () => askInPlace(stopBtn, {
             ...stopLessonAsk(lesson.id),
             onConfirm: async () => { await actOnLesson(repo, lesson.number, { action: "stop" }, get); await load(true); },
           }));
-          actions.append(stopBtn);
+          actions.append(named(stopBtn, `Stop ${lesson.id}`));
         }
       }
 
@@ -174,12 +174,12 @@ export function mountRoomLessons(
             const omittedLink = el("a", {
               className: "room-lessons-omitted",
               href: learningHref,
-              textContent: `${run.omitted} omitted by cap`,
+              textContent: `${run.omitted} more did not fit`,
             });
             omittedLink.onclick = (ev) => ev.stopPropagation();
             sum.append(" · ", omittedLink);
           } else {
-            sum.append(` · ${run.omitted} omitted by cap`);
+            sum.append(` · ${run.omitted} more did not fit`);
           }
         }
         const list = el("ul", { className: "room-lessons-list" });
diff --git a/web/src/room.ts b/web/src/room.ts
index f0adc0b9..08d597e0 100644
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -334,15 +334,17 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // page says it is checking the room rather than reconnecting.
   let absent = 0;
   let checking = false;
+  // write changes a live region only when its words do: each change is read aloud again.
+  const write = (region: HTMLElement, text: string) => { if (region.textContent !== text) region.textContent = text; };
   const showSandbox = () => {
     const ids = state.unsandboxed();
     sandbox.hidden = ids.length === 0;
-    sandbox.textContent = sandbox.hidden ? "" : `Not sandboxed: run ${ids.join(", ")} runs without gVisor (ALLOW_UNSANDBOXED=1). ` +
-      "Its code runs as a plain container that holds your model key and GitHub token.";
+    write(sandbox, sandbox.hidden ? "" : `Not sandboxed: run ${ids.join(", ")} runs without gVisor (ALLOW_UNSANDBOXED=1). ` +
+      "Its code runs as a plain container that holds your model key and GitHub token.");
   };
   const showBanner = () => {
     banner.hidden = connection === "live" && !checking;
-    banner.textContent = banner.hidden ? "" : checking ? "Checking the room…" : connection.charAt(0).toUpperCase() + connection.slice(1);
+    write(banner, banner.hidden ? "" : checking ? "Checking the room…" : connection.charAt(0).toUpperCase() + connection.slice(1));
   };
   let mark = 0; // the latest state frame's throughSeq
   // The first state frame's throughSeq: what the page loaded as history. A steer's receipt
diff --git a/web/src/rooms-table.ts b/web/src/rooms-table.ts
index 1b627805..63f5a447 100644
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -236,6 +236,14 @@ export function authorChip(author?: string): HTMLSpanElement | undefined {
   return chip;
 }
 
+// srText is what a pill's tooltip adds, for a reader who has no pointer.
+function srText(text: string): HTMLSpanElement {
+  const s = document.createElement("span");
+  s.className = "sr-only";
+  s.textContent = text;
+  return s;
+}
+
 // roomRow is one room's row: the needs pill, the task link, the repository, the status, the PR, the
 // last activity and the room id.
 export function roomRow(row: RoomRow, now: Date): HTMLTableRowElement {
@@ -249,9 +257,11 @@ export function roomRow(row: RoomRow, now: Date): HTMLTableRowElement {
       pill.dataset.type = t;
       pill.textContent = t;
       pill.title = `${t} · ${plural(row.needsYou!, "needs you", "need you")}`;
+      if (row.needsYou! > 1) pill.append(srText(`, ${plural(row.needsYou!, "needs you", "need you")}`));
     } else {
       pill.textContent = c.needs;
       pill.title = plural(row.needsYou!, "needs you", "need you");
+      pill.append(srText(row.needsYou === 1 ? " needs you" : " need you"));
     }
     needs.append(pill);
   }
@@ -279,7 +289,7 @@ export function roomRow(row: RoomRow, now: Date): HTMLTableRowElement {
     chip.className = "chip chip-project";
     chip.href = `/projects/${encodeURIComponent(row.project.id)}`;
     chip.textContent = row.project.title;
-    chip.title = "Project";
+    chip.title = `Project: ${row.project.title}`;
     task.append(" ", chip);
   }
   const by = authorChip(row.author);
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/autorefresh.test.ts test/room-lessons.test.ts test/room.test.ts test/view.test.ts)
```

Expected:

```text
Tests 156 passed (156)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/autorefresh.ts web/src/lessons.ts web/src/room-lessons.ts web/src/room.ts web/src/rooms-table.ts web/test/autorefresh.test.ts web/test/room-lessons.test.ts web/test/room.test.ts web/test/view.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): announce news only, and name each repeated control"
```

### Task 20: Labels, case and corners

**Requirement:** S16. Placeholders stood in for labels, buttons were in lower case, and radii were typed by hand. `polish.test.ts` now refuses a radius that is not a token.

Search the tests for the old button words if plan 1 added some.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/chat.ts`
- Modify: `web/src/controls.ts`
- Modify: `web/src/fork.ts`
- Modify: `web/src/needs.ts`
- Modify: `web/src/rooms-table.ts`
- Modify: `web/src/strip.ts`
- Modify: `web/src/view.ts`
- Test: `web/test/chat.test.ts`
- Test: `web/test/composer.test.ts`
- Test: `web/test/controls.test.ts`
- Test: `web/test/needs.test.ts`
- Test: `web/test/polish.test.ts`
- Test: `web/test/strip.test.ts`
- Test: `web/test/view.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: CSS and words only.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/chat.test.ts b/web/test/chat.test.ts
index fc2e4ab2..a14b6d3a 100644
--- a/web/test/chat.test.ts
+++ b/web/test/chat.test.ts
@@ -286,7 +286,7 @@ describe("ChatView noise rules (U7)", () => {
     const buttons = [...el.querySelectorAll("button.fork-here")];
     expect(buttons.length).toBe(1);
     expect(buttons[0].closest("summary")).toBeNull();
-    expect(buttons[0].getAttribute("aria-label")).toBe("fork here, at #1");
+    expect(buttons[0].getAttribute("aria-label")).toBe("Fork here, at #1");
     (buttons[0] as HTMLButtonElement).click();
     expect(forks).toEqual([1]);
   });
@@ -607,12 +607,12 @@ describe("ChatView call lines (P3)", () => {
     expect(out.classList.contains("capped")).toBe(true);
     more.click();
     expect(out.classList.contains("capped")).toBe(false);
-    expect(more.textContent).toBe("show less");
+    expect(more.textContent).toBe("Show less");
   });
   it("caps a long output with few newlines", () => {
     const { el } = view([call({ command: "x" }), done("ok", "x".repeat(3000))]);
     expect(el.querySelector(".t-out")!.classList.contains("capped")).toBe(true);
-    expect(el.querySelector(".t-more")?.textContent).toBe("show all");
+    expect(el.querySelector(".t-more")?.textContent).toBe("Show all");
   });
   it("ignores a single trailing newline when counting lines", () => {
     const { el } = view([call({ command: "x" }), done("ok", Array.from({ length: 20 }, (_, i) => i).join("\n") + "\n")]);
diff --git a/web/test/composer.test.ts b/web/test/composer.test.ts
index b9f5144a..bae4033c 100644
--- a/web/test/composer.test.ts
+++ b/web/test/composer.test.ts
@@ -242,7 +242,7 @@ describe("the steer cue and the driver request", () => {
     expect(c.q(".steer-cue").hidden).toBe(true);
     c.request.click();
     expect(c.acts()).toEqual([]); // the first press asks
-    expect(c.request.textContent).toBe("confirm: take the token now");
+    expect(c.request.textContent).toBe("Confirm: take the token now");
     const note = c.root.querySelector<HTMLElement>(".confirm-note")!;
     expect(shown(note)).toBe(true);
     expect(note.textContent).toBe("Now (next step) reaches the agent without the token: take it only to interrupt or drive the room. " +
diff --git a/web/test/controls.test.ts b/web/test/controls.test.ts
index 0eb4bcaf..82e3e475 100644
--- a/web/test/controls.test.ts
+++ b/web/test/controls.test.ts
@@ -273,7 +273,7 @@ describe("mountControls", () => {
     expect(c.btn("driver_request")).not.toBeNull(); // asking first is still open to an owner
     c.btn("driver_take")!.click(); // no reason given: it asks for one before it arms
     expect(c.notices.at(-1)).toBe("Say why you take the driver token.");
-    expect(c.btn("driver_take")!.textContent).toBe("take");
+    expect(c.btn("driver_take")!.textContent).toBe("Take");
     expect(c.sent).toHaveLength(0);
     c.field<HTMLInputElement>("takeReason").value = "the driver is away";
     c.btn("driver_take")!.click();
@@ -314,7 +314,7 @@ describe("mountControls", () => {
       c.controls.onAck({ type: "ack", clientSeq: 1, seq: 12, result: claim });
       expect(box.hidden).toBe(false);
       const pre = c.root.querySelector(".manifest pre")!;
-      expect(pre.textContent).toMatch(/^# Before SP3 the owner creates the run \(C3\):\nkubectl create -f - <<'EOF'\n\{/);
+      expect(pre.textContent).toMatch(/^# Apply this manifest to start the run:\nkubectl create -f - <<'EOF'\n\{/);
       expect(pre.textContent).toMatch(/\n\}\nEOF$/);
       // A line that is exactly EOF would end the heredoc early: JSON escapes the newline.
       expect(pre.textContent!.split("\n").filter((l) => l === "EOF")).toHaveLength(1);
@@ -371,9 +371,9 @@ describe("the control groups", () => {
     const { root, sent } = mountOwner();
     const close = root.querySelector('button[data-act="close"]') as HTMLButtonElement;
     close.click();
-    expect(root.querySelector('button[data-act="close"]')?.textContent).toBe("confirm: close room");
+    expect(root.querySelector('button[data-act="close"]')?.textContent).toBe("Confirm: close room");
     (root.querySelector('button[data-act="close-cancel"]') as HTMLButtonElement).click();
-    expect(root.querySelector('button[data-act="close"]')?.textContent).toBe("close room");
+    expect(root.querySelector('button[data-act="close"]')?.textContent).toBe("Close room");
     expect(sent).toEqual([]);
     close.click(); (root.querySelector('button[data-act="close"]') as HTMLButtonElement).click();
     expect(sent.at(-1)).toMatchObject({ action: { kind: "close" } });
@@ -387,14 +387,14 @@ describe("the control groups", () => {
   it("puts the confirm back after 10 s, and the cancel returns the focus to the button", () => {
     vi.useFakeTimers();
     let done = 0;
-    const span = confirmButton("interrupt", "interrupt", () => done++);
+    const span = confirmButton("Interrupt", "interrupt", () => done++);
     document.body.append(span);
     const b = span.querySelector<HTMLButtonElement>('button[data-act="interrupt"]')!;
     b.click();
-    expect(span.textContent).toBe("confirm: interruptcancel");
+    expect(span.textContent).toBe("Confirm: interruptCancel");
     expect(span.getAttribute("aria-live")).toBe("polite"); // the confirm is announced
     vi.advanceTimersByTime(10_000);
-    expect(b.textContent).toBe("interrupt");
+    expect(b.textContent).toBe("Interrupt");
     expect(span.querySelector('[data-act="interrupt-cancel"]')).toBeNull();
     b.click();
     span.querySelector<HTMLButtonElement>('[data-act="interrupt-cancel"]')!.focus();
@@ -404,14 +404,14 @@ describe("the control groups", () => {
     b.click(); b.click();
     expect(done).toBe(1);
     vi.advanceTimersByTime(10_000); // the timer of a confirmed click is gone: nothing resets twice
-    expect(b.textContent).toBe("interrupt");
+    expect(b.textContent).toBe("Interrupt");
     span.remove();
   });
 
   // A focused cancel that the timeout removes hands the focus to its button, not the page.
   it("keeps the focus on the confirm when the cancel goes at the timeout", () => {
     vi.useFakeTimers();
-    const span = confirmButton("interrupt", "interrupt", () => {});
+    const span = confirmButton("Interrupt", "interrupt", () => {});
     document.body.append(span);
     try {
       const b = span.querySelector<HTMLButtonElement>('button[data-act="interrupt"]')!;
@@ -430,13 +430,13 @@ describe("the control groups", () => {
     owner.controls.refresh();
     const arm = (act: string) => owner.root.querySelector<HTMLButtonElement>(`button[data-act="${act}"]`)!;
     for (const act of ["interrupt", "promote_queued", "close"]) arm(act).click();
-    expect(arm("interrupt").textContent).toBe("confirm: interrupt");
+    expect(arm("interrupt").textContent).toBe("Confirm: interrupt");
     // The token moves away: interrupt hides, take shows; a watcher role hides the queue.
     owner.state.apply({ ...queued(3, "human:a", ""), type: "driver", payload: { from: "human:a", to: "human:z", epoch: 9, reason: "given" } });
     owner.controls.refresh();
     owner.state.apply({ ...queued(4, "human:z", ""), type: "driver", payload: { from: "human:z", to: "human:a", epoch: 10, reason: "given" } });
     owner.controls.refresh();
-    expect(arm("interrupt").textContent).toBe("interrupt");
+    expect(arm("interrupt").textContent).toBe("Interrupt");
     expect(owner.root.querySelector('[data-act="interrupt-cancel"]')).toBeNull();
     // Room's toggle closed hides close.
     const room = owner.root.querySelector<HTMLDetailsElement>("details.group-room")!;
@@ -444,14 +444,14 @@ describe("the control groups", () => {
     arm("close").click();
     room.open = false;
     room.dispatchEvent(new Event("toggle"));
-    expect(arm("close").textContent).toBe("close room");
+    expect(arm("close").textContent).toBe("Close room");
     // A seal hides the driver group: take disarms with it.
     const t = setup(you("human:o", "owner"));
     t.field<HTMLInputElement>("takeReason").value = "away";
     t.root.querySelector<HTMLButtonElement>('button[data-act="driver_take"]')!.click();
     t.state.apply({ ...queued(5, "system:room-broker", ""), type: "state_changed", payload: { kind: "room_phase", phase: "Closed" } });
     t.controls.refresh();
-    expect(t.root.querySelector('button[data-act="driver_take"]')!.textContent).toBe("take");
+    expect(t.root.querySelector('button[data-act="driver_take"]')!.textContent).toBe("Take");
     // The queue hides for a watcher: its steer now disarms.
     const w = { ...you("human:a", "owner") };
     const q = setup(w);
@@ -462,7 +462,7 @@ describe("the control groups", () => {
     q.controls.refresh();
     w.role = "owner";
     q.controls.refresh();
-    expect(q.root.querySelector('button[data-act="promote_queued"]')!.textContent).toBe("steer now");
+    expect(q.root.querySelector('button[data-act="promote_queued"]')!.textContent).toBe("Steer now");
   });
 
   // WCAG 2.5.3: a field's accessible name holds the label a sighted human reads.
@@ -512,7 +512,7 @@ describe("the control groups", () => {
     expect((root.querySelector('input[name="prUrl"]') as HTMLInputElement).hidden).toBe(true);
     role.value = "reviewer"; role.dispatchEvent(new Event("change"));
     expect((root.querySelector('input[name="prUrl"]') as HTMLInputElement).hidden).toBe(false);
-    expect(root.querySelector('input[name="egress"]')?.closest("details")?.querySelector("summary")?.textContent).toBe("advanced");
+    expect(root.querySelector('input[name="egress"]')?.closest("details")?.querySelector("summary")?.textContent).toBe("Advanced");
   });
 
   it("labels its fields with visible text, not placeholders", () => {
@@ -577,7 +577,7 @@ describe("the control groups", () => {
     // First click arms confirm and reveals the discard checkbox inside the confirm.
     stopBtn()!.click();
     expect(sent).toHaveLength(0);
-    expect(stopBtn()!.textContent).toBe("confirm: Stop");
+    expect(stopBtn()!.textContent).toBe("Confirm: stop");
     const discard = host.querySelector<HTMLInputElement>('input[name="stopDiscard"]')!;
     expect(discard).not.toBeNull();
     expect(discard.checked).toBe(false);
diff --git a/web/test/needs.test.ts b/web/test/needs.test.ts
index 8054d7f7..8225db2a 100644
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -422,7 +422,7 @@ describe("the approval card's guidance", () => {
     const evil = `<img src=x onerror=alert(1)>`;
     const { root } = mk("forge.other", you, { action: { command: evil } });
     const details = root.querySelector("details.approval-details")!;
-    expect(details.querySelector("summary")?.textContent).toBe("details");
+    expect(details.querySelector("summary")?.textContent).toBe("Details");
     expect(details.querySelector(".approval-command")?.textContent).toBe(evil);
     // What each answer does reads on demand: the card leads with what, why, by when and who.
     expect(details.firstElementChild?.tagName).toBe("SUMMARY");
@@ -545,7 +545,7 @@ describe("a need's one action", () => {
     const deeperBtn = li.querySelector<HTMLButtonElement>('button[data-act="need-retry-deeper"]')!;
     deeperBtn.click(); // first click asks to confirm
     expect(retries).toEqual([]);
-    expect(deeperBtn.textContent).toContain("confirm:");
+    expect(deeperBtn.textContent).toContain("Confirm:");
     deeperBtn.click(); // second click sends the deeper retry
     expect(retries).toEqual([true]);
 
diff --git a/web/test/polish.test.ts b/web/test/polish.test.ts
index 01cd4d11..cf7238b0 100644
--- a/web/test/polish.test.ts
+++ b/web/test/polish.test.ts
@@ -1,5 +1,5 @@
 // SPDX-License-Identifier: Apache-2.0
-import { readFileSync } from "node:fs";
+import { readdirSync, readFileSync } from "node:fs";
 import { join } from "node:path";
 import { describe, expect, it } from "vitest";
 
@@ -139,6 +139,28 @@ describe("hit areas", () => {
   });
 });
 
+describe("fields and corners", () => {
+  it("takes every corner from the radius tokens; a hairline's 2 and 3 px ends stay", () => {
+    const literal = [...css.matchAll(/border-radius:\s*(\d+)px\s*;/g)].map((m) => Number(m[1])).filter((n) => n > 3);
+    expect(literal).toEqual([]);
+  });
+  it("puts 8 px between a field's label and its control", () => {
+    expect(decl(outside, "label.field")).toMatch(/gap:\s*8px/);
+  });
+  it("draws a fieldset as a hairline box, never the browser's groove", () => {
+    expect(decl(outside, "fieldset")).toMatch(/border:\s*1px solid var\(--border\)/);
+  });
+});
+
+describe("words on buttons", () => {
+  it("start with a capital", () => {
+    const src = readdirSync(join(__dirname, "../src")).filter((f) => f.endsWith(".ts"));
+    const lower = src.flatMap((f) => [...readFileSync(join(__dirname, "../src", f), "utf8")
+      .matchAll(/(?:\b(?:button|confirmButton)\(|el\("(?:button|summary)", \{[^}]*textContent: )"([a-z][^"]*)"/g)].map((m) => `${f}: ${m[1]}`));
+    expect(lower).toEqual([]);
+  });
+});
+
 describe("steady numbers", () => {
   it("sets the strip's counters, the list's cells and the fold counts in tabular numerals", () => {
     for (const sel of [".strip-now", ".rooms th, .rooms td"]) {
diff --git a/web/test/strip.test.ts b/web/test/strip.test.ts
index 5c3a849e..1b294c1d 100644
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -447,7 +447,7 @@ describe("the title strip", () => {
     expect(line.querySelector(".next-why")?.textContent).toBe("Why: waiting on plan approval");
     const fold = line.querySelector<HTMLDetailsElement>("details.next-commands")!;
     expect(fold.open).toBe(false);
-    expect(fold.querySelector("summary")?.textContent).toBe("or comment on the issue");
+    expect(fold.querySelector("summary")?.textContent).toBe("Or comment on the issue");
     expect([...fold.querySelectorAll("code")].map((c) => c.textContent)).toEqual(["/factory plan approve", "/factory plan revise <comment>", "/factory plan split"]);
     // Without the card's controls (a watcher, the act off), the commands are the way forward.
     strip.update(input({ summary: st({}), cardActs: [] }));
diff --git a/web/test/view.test.ts b/web/test/view.test.ts
index f80567de..2e990da3 100644
--- a/web/test/view.test.ts
+++ b/web/test/view.test.ts
@@ -257,7 +257,7 @@ describe("the room table", () => {
       const root = app();
       await listRooms(root, get as unknown as typeof fetch);
       expect(hint(root).hidden).toBe(false);
-      expect(hint(root).textContent).toBe("3 rooms ended in the last 30 days — show closed");
+      expect(hint(root).textContent).toBe("3 rooms ended in the last 30 days — Show closed");
       (root.querySelector('button[data-act="show-closed"]') as HTMLButtonElement).click();
       await vi.waitFor(() => expect(root.querySelectorAll("tbody tr").length).toBe(1));
       expect((root.querySelector('input[name="closed"]') as HTMLInputElement).checked).toBe(true);
@@ -267,7 +267,7 @@ describe("the room table", () => {
     it("says one room in the singular", async () => {
       const root = app();
       await listRooms(root, answer(rows, [], "1") as unknown as typeof fetch);
-      expect(hint(root).textContent).toBe("1 room ended in the last 30 days — show closed");
+      expect(hint(root).textContent).toBe("1 room ended in the last 30 days — Show closed");
     });
     it("is hidden when none ended, or the broker sent no count", async () => {
       for (const count of ["0", undefined]) {
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/chat.test.ts test/composer.test.ts test/controls.test.ts test/needs.test.ts test/polish.test.ts test/strip.test.ts test/view.test.ts)
```

Expected:

```text
FAIL  test/chat.test.ts > ChatView call lines (P3) > caps a long output behind show all, and lifts the cap on click
FAIL  test/chat.test.ts > ChatView call lines (P3) > caps a long output with few newlines
FAIL  test/chat.test.ts > ChatView noise rules (U7) > puts one fork action beside a message, none on a tool row or a marker, outside the summary
FAIL  test/composer.test.ts > the steer cue and the driver request > asks before taking the token from the factory, and points to Now (next step) first
FAIL  test/controls.test.ts > mountControls > lets an owner take the token, with a reason
... and 15 more
Tests 20 failed | 468 passed (488)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 8cf93fc5..aad001af 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -291,10 +291,9 @@ composer, the YAML editor) 8 px (`--radius-row`), a control 6 px (`--radius-cont
 summary is `calc(var(--radius-md) - 1px)`). `--radius-card` (12 px) survives on bubbles and
 the brief, their tail corner `--radius-control`; new work uses `--radius-md`. Inline code, a copy
 button and a coordination lane take `--radius-control`. The radii off the scale that stay are a
-focus ring's (2 px, 4 px), a sub-control track's (the budget meter's 3 px, the approval bar's end,
+focus ring's (2 px), a sub-control track's (the budget meter's 3 px, the approval bar's end,
 the section nav's 2 px underline) and a sparkline day's 3 px: each draws a mark smaller than a
-control. Literal 6 px and 999px radii remain in older rules; they
-equal `--radius-control` and `--radius-pill`.
+control. Every other corner is a token; `polish.test.ts` refuses a literal.
 
 Borders are 1 px, with the side stripes listed under Don't as the only exceptions.
 
@@ -335,6 +334,9 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
 - **Internal Padding:** 16 px (`--space-4`). A tool row keeps its dense 6 px / 10 px summary.
 
 ### Inputs / Fields
+- **Label:** always visible, 8 px from its control (`labelled`, `label.field`). A placeholder is an
+  example, never the label. A group of fields is a hairline box, never the browser's groove.
+- **Buttons and folds** use sentence case: "Close room", "Show all".
 - **Style:** card fill, 1 px `--input` edge (3:1), 6 px radius, placeholder in muted ink.
 - **Focus:** the ring below.
 - **Error:** the field's message in `--destructive-text`; the YAML gutter marks the line in bold
diff --git a/web/src/app.css b/web/src/app.css
index d7a70e1c..61fd37d0 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -209,6 +209,8 @@ time, .t-time, .step-dur, .replay-progress, .t-prompt {
 }
 /* A duration (duration.ts's timeEl) is one word to the reader: "37 d ago" never breaks inside. */
 .dur { white-space: nowrap; }
+/* No fieldset wears the browser's groove: a group is a hairline box, or draws its own. */
+fieldset { margin: 0; padding: var(--space-4); border: 1px solid var(--border); border-radius: var(--radius-md); }
 p, li, figcaption { text-wrap: pretty; }
 button, a, select, input, summary { touch-action: manipulation; }
 /* Folds (DESIGN.md): every <details> on every page opens from one marker, a chevron drawn in the
@@ -284,7 +286,7 @@ a:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; border-ra
 .dark .brand-mark-dark { display: block; }
 .dark .brand-mark-light { display: none; }
 .brand-wordmark { font: 700 var(--text-heading)/var(--leading-heading) var(--font-display); letter-spacing: -0.03em; }
-.brand:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; border-radius: 4px; }
+.brand:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; border-radius: var(--radius-control); }
 /* The dock: the composer on the left (the text over its row: deliver to, the notice, send),
    the act notice, the theme button and the connection on the right; one column on a phone. */
 /* Sticky, not fixed: it sits in the flow at the page's end, so once scrolled there it
@@ -328,7 +330,7 @@ button.send .icon { stroke-width: 2.5; }
 .composer-row .keys { margin-left: auto; }
 /* Where a message goes (P5): a segmented radio group. The radios stay real inputs, for
    the keyboard and assistive tech; the checked one's label is the raised segment. */
-fieldset.delivery, fieldset.view-toggle { display: inline-flex; gap: 2px; margin: 0; padding: 2px; border: 0; border-radius: 8px; background: var(--muted); min-width: 0; }
+fieldset.delivery, fieldset.view-toggle { display: inline-flex; gap: 2px; margin: 0; padding: 2px; border: 0; border-radius: var(--radius-row); background: var(--muted); min-width: 0; }
 fieldset.delivery > legend, fieldset.view-toggle > legend, .view-live { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
 .seg { position: relative; display: flex; }
 /* The radio is the target: 6 px taller than its pill on each side (8 px on a phone), inside
@@ -336,7 +338,7 @@ fieldset.delivery > legend, fieldset.view-toggle > legend, .view-live { position
 .seg input { position: absolute; inset: -6px 0; margin: 0; opacity: 0; cursor: pointer; }
 .seg span {
   /* A clear 1 px border inside the 4 px by 12 px padding: the disabled segment dashes it. */
-  padding: 3px 11px; border: 1px solid transparent; border-radius: 6px; font-size: var(--text-small); color: var(--muted-foreground);
+  padding: 3px 11px; border: 1px solid transparent; border-radius: var(--radius-control); font-size: var(--text-small); color: var(--muted-foreground);
   transition-property: background-color, color, box-shadow; transition-duration: 150ms; transition-timing-function: ease-out;
 }
 .seg input:not(:checked, :disabled):hover + span { color: var(--foreground); }
@@ -403,7 +405,7 @@ button.send[aria-busy="true"] .icon { display: none; }
 .demo-tab-meta { font-family: var(--font-mono); font-size: var(--text-small); opacity: 0.85; }
 .replay-bar { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; font-size: var(--text-small); }
 .replay-bar button, .replay-bar select { min-height: 40px; }
-.replay-bar select { font: inherit; background: var(--card); color: var(--card-foreground); border: 1px solid var(--input); border-radius: 6px; padding: 0 8px; }
+.replay-bar select { font: inherit; background: var(--card); color: var(--card-foreground); border: 1px solid var(--input); border-radius: var(--radius-control); padding: 0 8px; }
 .replay-progress { color: var(--muted-foreground); }
 main { padding: 8px 16px 16px; max-width: 100%; }
 
@@ -597,7 +599,7 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
 .strip-band[data-run="off"] .now-text { font: 400 var(--text-small)/var(--leading-small) var(--font-sans); }
 .page-header .needs-pill {
   min-height: 32px; background: var(--warning); color: var(--warning-solid-foreground);
-  border: 0; border-radius: 999px; padding: 2px 10px; font-weight: 700; font-size: var(--text-small);
+  border: 0; border-radius: var(--radius-pill); padding: 2px 10px; font-weight: 700; font-size: var(--text-small);
 }
 .theme-toggle { font-size: var(--text-small); }
 /* On a phone the strip stays short, so the conversation starts on the first screen: the title,
@@ -713,7 +715,7 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
 .t-body { border-top: 1px solid var(--border); padding: 6px 10px; }
 .t-sec { color: var(--placeholder); margin: 6px 0 2px; }
 .t-meta { color: var(--placeholder); font-size: var(--text-small); margin-top: 6px; overflow-wrap: anywhere; }
-.t-body pre, .other pre { background: var(--muted); border-radius: 6px; padding: 6px 8px; }
+.t-body pre, .other pre { background: var(--muted); border-radius: var(--radius-control); padding: 6px 8px; }
 .t-command { margin: 2px 0 6px; }
 .t-out { max-height: none; }
 .t-out.capped { max-height: 16em; }
@@ -722,7 +724,7 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
 
 /* Chips and badges: a tinted pill, the status token for its text. */
 .chip, .pol {
-  font-size: var(--text-small); line-height: var(--leading-small); padding: 0 8px; border-radius: 999px; white-space: nowrap;
+  font-size: var(--text-small); line-height: var(--leading-small); padding: 0 8px; border-radius: var(--radius-pill); white-space: nowrap;
   border: 1px solid var(--border); color: var(--muted-foreground);
 }
 .chip-delivery {
@@ -865,7 +867,7 @@ pre { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 24em; overflow
 .md h1 { font-size: var(--text-heading); line-height: var(--leading-heading); font-weight: 700; margin: .9em 0 .3em; }
 .md :is(h2, h3, h4, h5, h6) { font-size: var(--text-body); line-height: 1.4; font-weight: 700; margin: .9em 0 .3em; }
 .md :not(pre) > code { font-size: var(--text-small); padding: .1em .35em; border-radius: var(--radius-control); background: color-mix(in srgb, var(--foreground) 7%, transparent); }
-.md pre { padding: 8px 10px; border-radius: 6px; background: color-mix(in srgb, var(--foreground) 5%, transparent); }
+.md pre { padding: 8px 10px; border-radius: var(--radius-control); background: color-mix(in srgb, var(--foreground) 5%, transparent); }
 .status-error, .status-rejected { color: var(--destructive); }
 /* An audit note, not an alarm: the warning foreground reads on both schemes. */
 .redacted { color: var(--warning-foreground); font-size: var(--text-small); }
@@ -884,9 +886,9 @@ pre { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 24em; overflow
 .controls .group-room > summary { cursor: pointer; margin: 0; }
 .controls .group-room[open] > summary { margin-bottom: 6px; }
 .controls .group-room > * + * { margin-top: 6px; }
-.controls label.field { display: inline-flex; flex-wrap: wrap; gap: 4px 6px; align-items: center; flex: 1 1 12em; min-width: 0; }
+.controls label.field { display: inline-flex; flex-wrap: wrap; gap: 8px; align-items: center; flex: 1 1 12em; min-width: 0; }
 .controls label.field > span { color: var(--muted-foreground); font-size: var(--text-small); }
-.composer-row label.field { display: inline-flex; gap: 6px; align-items: center; min-width: 0; }
+.composer-row label.field { display: inline-flex; gap: 8px; align-items: center; min-width: 0; }
 .composer-row label.field > span { color: var(--muted-foreground); font-size: var(--text-small); }
 .composer-row select { max-width: 100%; }
 .controls .advanced { flex: 1 1 100%; }
@@ -895,6 +897,8 @@ pre { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 24em; overflow
 .members { margin: 0; padding-left: 18px; } .members li { overflow-wrap: anywhere; }
 .stop { margin: 0; }
 .task-cancel .hint { margin: 4px 0 0; color: var(--muted-foreground); font-size: var(--text-small); }
+/* A field: its label, then 8 px, then its control. A form that lays its own out in a row keeps the gap. */
+label.field { display: grid; gap: 8px; }
 .confirm { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 6px; }
 /* What an armed confirm will do, after the button and its cancel; it wraps under them when the row is narrow. */
 .confirm-note { flex-basis: 100%; max-width: 72ch; font-size: var(--text-small); color: var(--muted-foreground); text-wrap: pretty; }
@@ -907,7 +911,6 @@ pre { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 24em; overflow
 .confirm-box-cost { color: var(--muted-foreground); font-size: var(--text-small); }
 .confirm-box-error:empty { display: none; }
 .confirm-box-fields { display: grid; gap: 12px; width: 100%; }
-.confirm-box-fields .field { display: grid; gap: 8px; }
 .confirm-box-fields textarea { width: 100%; box-sizing: border-box; }
 .confirm-box-actions { display: flex; flex-wrap: wrap; gap: 8px; }
 .header-actions { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 8px; }
@@ -917,10 +920,11 @@ button.destructive { color: var(--destructive-text); border-color: color-mix(in
 input, select, textarea {
   font: inherit;
   background: var(--card); color: var(--card-foreground);
-  border: 1px solid var(--input); border-radius: 6px; padding: 2px 6px;
+  border: 1px solid var(--input); border-radius: var(--radius-control); padding: 2px 6px;
 }
 input::placeholder, textarea::placeholder { color: var(--placeholder); }
-.queue { margin: 0; padding-left: 18px; } .queue li span { overflow-wrap: anywhere; margin-right: 6px; }
+.queue { margin: 0; padding-left: 18px; } .queue li { margin-block: 8px; } .queue li :is(button, .confirm) { margin-right: 8px; }
+ .queue li span { overflow-wrap: anywhere; margin-right: 6px; }
 /* The needs-you panel, under the strip: approval cards lead with their command, the JSON
    behind a toggle; approve is the primary button, deny the destructive outline. */
 .needs { padding: 8px 16px; display: grid; gap: 6px; max-width: 100%; }
@@ -938,7 +942,7 @@ input::placeholder, textarea::placeholder { color: var(--placeholder); }
 .approval-command { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
 .approval-meta { color: var(--muted-foreground); font-size: var(--text-small); overflow-wrap: anywhere; }
 .approval-json > summary { cursor: pointer; color: var(--muted-foreground); font-size: var(--text-small); }
-.approval-json pre { margin: 4px 0 0; background: var(--muted); padding: 6px; overflow-x: auto; max-height: 16em; border-radius: 6px; }
+.approval-json pre { margin: 4px 0 0; background: var(--muted); padding: 6px; overflow-x: auto; max-height: 16em; border-radius: var(--radius-control); }
 .approval-decide { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
 .approval-decide input { flex: 1 1 12em; min-width: 0; }
 /* A need decided elsewhere or by another control (needs.ts's needCard): the approval card's surface
@@ -990,7 +994,7 @@ button.primary { background: var(--primary); color: var(--primary-foreground); b
 /* Deny is a ghost: the destructive word, no outline; hover tints it. */
 button.deny { color: var(--destructive-text); border-color: transparent; background: transparent; }
 button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, transparent); box-shadow: none; }
-.manifest pre { background: var(--muted); padding: 8px; border-radius: 6px; }
+.manifest pre { background: var(--muted); padding: 8px; border-radius: var(--radius-control); }
 .new-room { padding: 8px 16px; } .new-room .notice { color: var(--destructive); }
 .fork-here { font-size: var(--text-small); padding: 0 6px; }
 /* U7: fork here sits in a toolbar beside a message or a handoff, shown on hover and focus. */
@@ -1008,9 +1012,10 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
   .row-tools .fork-here::after { inset: -12px -8px; }
 }
 .fork { padding: 8px 16px; border-top: 1px solid var(--border); background: var(--background); }
-.fork form { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
-.fork input { flex: 1 1 12em; min-width: 0; }
-.fork pre { background: var(--muted); padding: 8px; border-radius: 6px; white-space: pre-wrap; overflow-wrap: anywhere; }
+.fork form { display: flex; flex-wrap: wrap; gap: 12px; align-items: end; }
+.fork label.field { flex: 1 1 12em; min-width: 0; }
+.fork .fork-at { flex-basis: 100%; }
+.fork pre { background: var(--muted); padding: 8px; border-radius: var(--radius-control); white-space: pre-wrap; overflow-wrap: anywhere; }
 .cli-setup { margin-top: 16px; padding: 0 16px 16px; }
 .cli-setup > summary { cursor: pointer; font-size: var(--text-small); color: var(--muted-foreground); width: fit-content; }
 .cli-setup[open] > summary { margin-bottom: 8px; }
@@ -1024,7 +1029,7 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .cli-step { counter-increment: cli-step; display: grid; grid-template-columns: 24px minmax(0, 1fr); column-gap: 12px; row-gap: 6px; }
 .cli-step > * { grid-column: 2; min-width: 0; }
 .cli-step::before {
-  content: counter(cli-step); grid-column: 1; grid-row: 1; width: 24px; height: 24px; border-radius: 999px;
+  content: counter(cli-step); grid-column: 1; grid-row: 1; width: 24px; height: 24px; border-radius: var(--radius-pill);
   display: grid; place-items: center; font-size: var(--text-small); font-weight: 700; font-variant-numeric: tabular-nums;
   background: color-mix(in srgb, var(--primary) 12%, var(--card)); color: var(--primary);
 }
@@ -1033,7 +1038,7 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .cli-note code { color: var(--card-foreground); }
 .cli-code { background: var(--muted); border-radius: var(--radius-row); padding: 4px; }
 .cli-code pre { margin: 0; padding: 8px 8px 8px 10px; white-space: pre-wrap; overflow-wrap: break-word; max-height: none; overflow: visible; color: var(--foreground); }
-.cli-copy { float: right; min-height: var(--hit); min-width: 84px; margin: 0 0 4px 8px; padding: 0 12px; font-size: var(--text-small); border-radius: 6px; }
+.cli-copy { float: right; min-height: var(--hit); min-width: 84px; margin: 0 0 4px 8px; padding: 0 12px; font-size: var(--text-small); border-radius: var(--radius-control); }
 .sr-only, .cli-live, .run-status-live { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
 @media (max-width: 640px) {
   .cli-card { padding: 12px; }
@@ -1041,7 +1046,7 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
   .cli-step::before { display: none; }
   .cli-step-title::before { content: counter(cli-step) ". "; color: var(--primary); }
   .cli-step > * { grid-column: 1; }
-  .cli-code { border-radius: 8px; padding: 2px; }
+  .cli-code { border-radius: var(--radius-row); padding: 2px; }
   .cli-copy { margin: 0 0 2px 6px; }
 }
 .new-room .hint { flex-basis: 100%; color: var(--muted-foreground); font-size: var(--text-small); }
@@ -1104,7 +1109,7 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .list-tools .notice:empty { display: none; }
 /* The project filter (view.ts): a chip whose button removes it. */
 .list-tools .chip-filter { display: inline-flex; align-items: center; gap: 4px; padding-right: 0; color: var(--foreground); }
-.list-tools .chip-filter button { min-width: var(--hit); padding: 0; border: 0; border-radius: 999px; background: transparent; color: inherit; display: inline-flex; align-items: center; justify-content: center; }
+.list-tools .chip-filter button { min-width: var(--hit); padding: 0; border: 0; border-radius: var(--radius-pill); background: transparent; color: inherit; display: inline-flex; align-items: center; justify-content: center; }
 .list-tools .chip-filter button:hover { box-shadow: none; color: var(--link); }
 .list-tools .chip-filter button:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; }
 /* The closed hint (view.ts): the rooms that ended are on the closed view, one click away. */
@@ -1139,7 +1144,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rooms tbody tr:last-child td { border-bottom: 0; }
 .rooms th { color: var(--muted-foreground); white-space: nowrap; }
 .rooms th:first-child, .rooms .room-row td:first-child { width: 1%; white-space: nowrap; }
-.rooms .needs-pill { background: var(--warning); color: var(--warning-solid-foreground); border-radius: 999px; padding: 2px 10px; font-weight: 700; font-size: var(--text-small); }
+.rooms .needs-pill { background: var(--warning); color: var(--warning-solid-foreground); border-radius: var(--radius-pill); padding: 2px 10px; font-weight: 700; font-size: var(--text-small); }
 /* A row opens its room: the task link's ::after covers the row (the stretched-link pattern),
    so there is one link per row and no click handler; any other link or button sits above it. */
 .rooms tr.room-row { position: relative; }
@@ -1218,7 +1223,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .project { padding-bottom: var(--space-8); }
 .project-summary { display: flex; flex-wrap: wrap; gap: 4px 16px; align-items: center; margin: 0; padding: 0 16px; font-variant-numeric: tabular-nums; }
 .project-summary .project-progress { font-weight: 700; }
-.project-summary .needs-pill { background: var(--warning); color: var(--warning-solid-foreground); border-radius: 999px; padding: 2px 10px; font-weight: 700; font-size: var(--text-small); }
+.project-summary .needs-pill { background: var(--warning); color: var(--warning-solid-foreground); border-radius: var(--radius-pill); padding: 2px 10px; font-weight: 700; font-size: var(--text-small); }
 .project-summary .fact-label { color: var(--muted-foreground); }
 .project-stale { margin: 0; padding: 8px 16px 0; color: var(--warning-foreground); font-size: var(--text-small); }
 .project-group h2 { margin: var(--space-6) 16px var(--space-2); font-size: var(--text-body); line-height: var(--leading-body); font-weight: 700; }
@@ -1299,7 +1304,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rail-button {
   display: grid; gap: 2px; width: 100%; min-height: var(--hit); padding: 6px 8px; text-align: left;
   font: inherit; color: var(--foreground); background: var(--card); cursor: pointer;
-  border: 1px solid var(--border); border-left: 3px solid var(--lane); border-radius: 6px;
+  border: 1px solid var(--border); border-left: 3px solid var(--lane); border-radius: var(--radius-control);
 }
 .rail-node[data-state="live"] > .rail-button { position: relative; }
 .rail-button:hover { box-shadow: var(--shadow-border-hover); }
@@ -1327,7 +1332,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rail-chat .glyph path { vector-effect: non-scaling-stroke; }
 /* The notes waiting for the next run: on the next ghost, or in the gap after the live node. */
 .rail-queued {
-  display: block; width: fit-content; margin: 4px 0 0 12px; padding: 0 8px; border: 1px dashed var(--border); border-radius: 999px;
+  display: block; width: fit-content; margin: 4px 0 0 12px; padding: 0 8px; border: 1px dashed var(--border); border-radius: var(--radius-pill);
   color: var(--muted-foreground); font-variant-numeric: tabular-nums;
 }
 /* Every served model, then the alias asked for, dimmer, when no served model is it. */
@@ -1345,7 +1350,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rail-edge-label { color: var(--muted-foreground); }
 .rail-round > button {
   width: 100%; min-height: var(--hit); padding: 6px 8px; text-align: left; font: inherit;
-  color: var(--muted-foreground); background: transparent; border: 1px dashed var(--border); border-radius: 6px; cursor: pointer;
+  color: var(--muted-foreground); background: transparent; border: 1px dashed var(--border); border-radius: var(--radius-control); cursor: pointer;
 }
 .rail-parts { list-style: none; margin: 6px 0 0; padding: 0 0 0 12px; display: grid; gap: 6px; font-size: var(--text-small); }
 .rail-part, .rail-parent { color: var(--muted-foreground); }
@@ -1429,7 +1434,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .team-mention {
   color: var(--link); font-weight: 700;
   background: color-mix(in srgb, var(--primary) 10%, var(--card));
-  border-radius: 4px; padding: 0 3px;
+  border-radius: var(--radius-control); padding: 0 3px;
 }
 .team-msg-foot { display: flex; justify-content: flex-end; }
 .team-msg-foot[hidden], .team-promote[hidden] { display: none; }
@@ -1463,7 +1468,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 }
 .team-mentions[hidden] { display: none; }
 .team-mention-option {
-  padding: 6px 8px; border-radius: 4px; cursor: pointer; font-size: var(--text-small); color: var(--card-foreground);
+  padding: 6px 8px; border-radius: var(--radius-control); cursor: pointer; font-size: var(--text-small); color: var(--card-foreground);
 }
 .team-mention-option[aria-selected="true"], .team-mention-option:hover {
   background: color-mix(in srgb, var(--primary) 10%, var(--card));
@@ -1497,7 +1502,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rail-card {
   position: fixed; z-index: 5; box-sizing: border-box; padding: 8px; display: grid; gap: 2px; align-content: start;
   overflow-y: auto; overscroll-behavior: contain; overflow-wrap: anywhere;
-  background: var(--surface-raised); color: var(--foreground); box-shadow: var(--shadow-border), var(--shadow-dock); border-radius: 6px;
+  background: var(--surface-raised); color: var(--foreground); box-shadow: var(--shadow-border), var(--shadow-dock); border-radius: var(--radius-control);
 }
 .rail-card[hidden] { display: none; }
 .rail-card p { margin: 0; }
@@ -1544,7 +1549,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rail-dots {
   box-sizing: border-box; max-width: calc(100% - 32px); margin: 8px 16px 0; padding: 6px 8px; min-height: var(--hit);
   text-align: left; font: inherit; font-size: var(--text-small); line-height: var(--leading-small); overflow-wrap: anywhere;
-  color: var(--foreground); background: var(--card); border: 1px solid var(--border); border-radius: 6px; cursor: pointer;
+  color: var(--foreground); background: var(--card); border: 1px solid var(--border); border-radius: var(--radius-control); cursor: pointer;
 }
 .rail-dot-glyph { color: var(--flow-writer); }
 .rail-dot[data-tone="judge"] .rail-dot-glyph { color: var(--flow-judge); }
@@ -1613,9 +1618,8 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 }
 .shot-thumb::after {
   content: ""; position: absolute; inset: 0; border-radius: inherit; pointer-events: none;
-  box-shadow: inset 0 0 0 1px oklch(0 0 0 / 0.1);
+  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--foreground) 10%, transparent);
 }
-.dark .shot-thumb::after { box-shadow: inset 0 0 0 1px oklch(1 0 0 / 0.1); }
 .shot-thumb img { display: block; width: 240px; max-width: 100%; height: auto; }
 .shot-caption { margin: 0; color: var(--muted-foreground); font-size: var(--text-small); font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
 .shot-blind { margin: 0; color: var(--foreground); font-size: var(--text-small); font-weight: 700; }
@@ -1642,7 +1646,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rail-shots { white-space: nowrap; }
 
 /* The coordination panel: a parent's family, apart from the run rail and its split parts. */
-.rail-coordination { display: grid; gap: 8px; margin: 12px 0; padding: 12px; border: 1px solid var(--border); border-radius: 8px; }
+.rail-coordination { display: grid; gap: 8px; margin: 12px 0; padding: 12px; border: 1px solid var(--border); border-radius: var(--radius-row); }
 .rail-coordination-title { margin: 0; font-size: var(--text-body); }
 .rail-coordination-nodes, .rail-coordination-edges { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; }
 .rail-coordination-node { --lane: var(--flow-writer); border-left: 3px solid var(--lane); padding-left: 8px; }
@@ -1773,7 +1777,7 @@ main.settings.approval-memory > p { max-width: 56ch; }
   .policy-header dl { grid-template-columns: max-content minmax(0, 24em) max-content minmax(0, 1fr); column-gap: 16px; }
 }
 .policy-header .policy-conditions { display: flex; flex-wrap: wrap; gap: 6px; list-style: none; margin: 12px 0 0; padding: 0; }
-.policy-condition { padding: 2px 10px; border-radius: 999px; font-size: var(--text-small); border: 1px solid var(--border); color: var(--muted-foreground); }
+.policy-condition { padding: 2px 10px; border-radius: var(--radius-pill); font-size: var(--text-small); border: 1px solid var(--border); color: var(--muted-foreground); }
 .policy-condition[title] { cursor: help; }
 .policy-condition[data-tone="ok"] { border-color: var(--success); color: var(--success-text); }
 .policy-condition[data-tone="warn"] { border-color: var(--warning-border); color: var(--warning-foreground); background: color-mix(in srgb, var(--warning) 12%, var(--card)); }
@@ -1800,11 +1804,11 @@ main.settings.approval-memory > p { max-width: 56ch; }
 .class-card { border: 1px solid var(--border); border-radius: var(--radius-md); padding: var(--space-4); background: var(--card); }
 .class-card:target { border-color: var(--primary); }
 .class-card-head { display: flex; flex-wrap: wrap; gap: 8px; align-items: baseline; justify-content: space-between; }
-.mode-badge { padding: 2px 10px; border-radius: 999px; font-size: var(--text-small); border: 1px solid var(--border); }
+.mode-badge { padding: 2px 10px; border-radius: var(--radius-pill); font-size: var(--text-small); border: 1px solid var(--border); }
 /* A bound class's pill links to its row in the Bindings editor: it reads as the pill, underlined on hover. */
 a.mode-badge { text-decoration: none; color: inherit; }
 a.mode-badge:hover { text-decoration: underline; }
-.binding-form:target { outline: 2px solid var(--ring); outline-offset: 4px; border-radius: 4px; }
+.binding-form:target { outline: 2px solid var(--ring); outline-offset: 4px; border-radius: var(--radius-control); }
 .mode-badge[data-mode="live"], .mode-badge[data-mode="pr"] { border-color: var(--success); color: var(--success-text); }
 .mode-badge[data-mode="shadow"], .mode-badge[data-mode="draft"] { border-color: var(--primary); color: var(--link); }
 .mode-badge[data-mode="propose"] { border-color: var(--warning-border); color: var(--warning-foreground); background: color-mix(in srgb, var(--warning) 12%, var(--card)); }
@@ -1830,7 +1834,7 @@ a.mode-badge:hover { text-decoration: underline; }
 .class-profile-list { margin: 0 0 4px; padding-left: 20px; }
 .class-escalation { margin: 0; font-size: var(--text-small); color: var(--muted-foreground); }
 .evidence-bar { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; margin: 8px 0 4px; }
-.evidence-track { flex: 1 1 8em; min-width: 8em; max-width: 320px; height: 6px; border-radius: 999px; background: var(--muted); overflow: hidden; }
+.evidence-track { flex: 1 1 8em; min-width: 8em; max-width: 320px; height: 6px; border-radius: var(--radius-pill); background: var(--muted); overflow: hidden; }
 /* Solid, not the aurora: the repository page draws one bar per class, and a screen gets one gradient. */
 .evidence-fill { display: block; height: 100%; background: var(--primary); }
 /* A blocked class is not about to promote: its fill is muted, never the accent of progress. */
@@ -2285,7 +2289,7 @@ main:not(.settings) > .empty-state { margin: 16px 0; }
 .lessons-controls :is(select, input) { max-width: 100%; min-width: 0; }
 .lessons-repo-manual { display: inline-flex; flex-wrap: wrap; gap: 6px; align-items: center; }
 /* The picker's labels sit beside their fields in muted small ink, as .controls' do. */
-.lessons-controls label.field { display: inline-flex; flex-wrap: wrap; gap: 4px 6px; align-items: center; }
+.lessons-controls label.field { display: inline-flex; flex-wrap: wrap; gap: 8px; align-items: center; }
 .lessons-controls label.field > span { color: var(--muted-foreground); font-size: var(--text-small); }
 .lessons-notice, .room-lessons-notice, .room-skills-notice { margin: 8px 0; font-size: var(--text-small); color: var(--muted-foreground); }
 .lessons-notice[data-tone="bad"], .room-skills-notice[data-tone="bad"], .room-lessons-notice { color: var(--destructive-text); }
@@ -2391,7 +2395,7 @@ button.secondary:hover { color: var(--foreground); }
   margin: 0; font-size: var(--text-small); line-height: var(--leading-small);
   color: var(--muted-foreground); font-variant-numeric: tabular-nums; overflow-wrap: anywhere;
 }
-.skill-flag { justify-self: start; display: inline-block; font-size: var(--text-small); padding: 2px 8px; border: 1px solid currentColor; border-radius: 999px; }
+.skill-flag { justify-self: start; display: inline-block; font-size: var(--text-small); padding: 2px 8px; border: 1px solid currentColor; border-radius: var(--radius-pill); }
 .settings .skills-intro { margin: -4px 0 16px; font-size: var(--text-small); line-height: var(--leading-small); color: var(--muted-foreground); }
 .skills-intro code, .skill-files code { font-family: var(--font-mono); font-size: var(--text-small); }
 /* A skill's page: the state card, the instructions, then files and runs. From 900 px the
@@ -2458,7 +2462,7 @@ button.secondary:hover { color: var(--foreground); }
 .skill-doc .md th, .skill-doc .md td { text-align: left; padding: 8px 12px; border: 1px solid var(--border); vertical-align: top; }
 .skill-doc .md th { background: var(--surface-raised); font-weight: 700; color: var(--foreground); }
 .skill-stop-form { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
-.skill-stop-form label.field { display: grid; gap: 4px; flex: 1 1 100%; }
+.skill-stop-form label.field { display: grid; gap: 8px; flex: 1 1 100%; }
 .skill-stop-form label.field > span { font-size: var(--text-small); color: var(--muted-foreground); }
 .skill-stop-form textarea { display: block; width: 100%; max-width: 40rem; box-sizing: border-box; }
 /* The room page's run skills: the recalled lessons' header row and run boxes. */
diff --git a/web/src/chat.ts b/web/src/chat.ts
index 5f17a41a..5922df3a 100644
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -348,11 +348,11 @@ function toolRow(c: Call): HTMLElement {
     body.append(out);
     if (output.replace(/\n$/, "").split("\n").length > capLines || output.length > capChars) {
       out.classList.add("capped");
-      const more = el("button", "t-more", "show all") as HTMLButtonElement;
+      const more = el("button", "t-more", "Show all") as HTMLButtonElement;
       more.type = "button";
       more.onclick = () => {
         const capped = out.classList.toggle("capped");
-        more.textContent = capped ? "show all" : "show less";
+        more.textContent = capped ? "Show all" : "Show less";
       };
       body.append(more);
     }
@@ -786,11 +786,11 @@ export class ChatView {
   private tools(row: HTMLElement, seq: number): HTMLElement {
     const fork = this.fork;
     if (!fork) return row;
-    const b = el("button", "fork-here", "fork here") as HTMLButtonElement;
+    const b = el("button", "fork-here", "Fork here") as HTMLButtonElement;
     b.type = "button";
     b.dataset.act = "fork";
     b.title = "Branch a room of your own from the log up to here";
-    b.setAttribute("aria-label", `fork here, at #${seq}`);
+    b.setAttribute("aria-label", `Fork here, at #${seq}`);
     b.onclick = () => fork(seq);
     const bar = el("div", "row-tools");
     bar.append(b);
@@ -1158,7 +1158,7 @@ export function liveTail(): { el: HTMLElement; update(i: TailIn): void } {
         const glyph = el("span", "live-tail-icon");
         glyph.append(icon(quiet ? "circle" : "spinner"));
         const body: Node[] = [glyph, el("span", "live-tail-who", who)];
-        if (runs) body.push(document.createTextNode(" · running "), el("code", "live-tail-call", call!.text));
+        if (runs) body.push(document.createTextNode(" · running "), Object.assign(el("code", "live-tail-call", call!.text), { title: call!.text }));
         else if (!quiet) body.push(document.createTextNode(" · working"));
         body.push(age);
         root.replaceChildren(...body);
diff --git a/web/src/controls.ts b/web/src/controls.ts
index 0d111184..910cc0ec 100644
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -94,10 +94,10 @@ export function act(conn: Sender, state: RoomState, action: Record<string, unkno
   return conn.send({ type: "act", clientSeq: seq, driverEpoch: state.driverEpoch, action }) ? seq : 0;
 }
 
-// claimText is a run's rendered AgentRun as the owner applies it, before SP3 (ruling P14).
+// claimText is a run's rendered AgentRun as the owner applies it, where no factory starts runs.
 // JSON escapes every newline in a string, so no line of it can be a bare EOF.
 export function claimText(result: unknown): string {
-  return `# Before SP3 the owner creates the run (C3):\nkubectl create -f - <<'EOF'\n${JSON.stringify(result, null, 2)}\nEOF`;
+  return `# Apply this manifest to start the run:\nkubectl create -f - <<'EOF'\n${JSON.stringify(result, null, 2)}\nEOF`;
 }
 
 // approvalCard shows one approval, read-only: the command it would run first (the
@@ -113,7 +113,7 @@ export function approvalCard(a: { class: string; runId?: string; callId: string;
   const when = isNaN(due.getTime()) ? "?" : due.toDateString() === new Date().toDateString() ? clockTime(due) : absoluteTime(a.expiresAt);
   const command = (a.action as { command?: unknown } | null)?.command;
   const json = el("details", { className: "approval-json" });
-  json.append(el("summary", { textContent: "action" }), el("pre", { textContent: JSON.stringify(a.action ?? null, null, 2) }));
+  json.append(el("summary", { textContent: "Action" }), el("pre", { textContent: JSON.stringify(a.action ?? null, null, 2) }));
   li.append(
     el("pre", { className: "approval-command", textContent: typeof command === "string" && command ? command : a.class }),
     el("div", { className: "approval-meta", textContent: `${a.class}${a.runId ? " · run " + a.runId : ""}${withCall ? " · call " + a.callId : ""} · expires ${when}` }),
@@ -146,7 +146,7 @@ export type Confirm = HTMLSpanElement & { disarm(): void };
 export interface ConfirmOptions {
   // ask false runs the act on the first press, unasked (default: every press asks first).
   ask?: () => boolean;
-  // asking is the armed button's text (default "confirm: <label>"): the act it will do.
+  // asking is the armed button's text (default "Confirm: <label>"): the act it will do.
   asking?: string;
   // note says what the act will do, beside the armed button and as its description.
   note?: () => string;
@@ -155,7 +155,7 @@ export interface ConfirmOptions {
 }
 let noteIds = 0;
 
-// confirmButton is a destructive act's button: the first click asks ("confirm: label")
+// confirmButton is a destructive act's button: the first click asks ("Confirm: label")
 // beside a cancel, the second does it. The ask goes back after 10 s, on cancel, or on
 // disarm (the control was hidden), so a stale confirm never fires on a stray click. ready,
 // when given, is checked before the ask: false keeps the button unarmed. The span is a
@@ -164,7 +164,7 @@ export function confirmButton(label: string, act: string, onConfirm: () => void,
   o: ConfirmOptions = {}): Confirm {
   const span = el("span", { className: "confirm" });
   span.setAttribute("aria-live", "polite");
-  const cancel = button("cancel", `${act}-cancel`, () => { reset(); main.focus(); });
+  const cancel = button("Cancel", `${act}-cancel`, () => { reset(); main.focus(); });
   const note = el("span", { className: "confirm-note", id: `confirm-note-${++noteIds}` });
   let timer: ReturnType<typeof setTimeout> | undefined;
   const reset = () => {
@@ -181,7 +181,7 @@ export function confirmButton(label: string, act: string, onConfirm: () => void,
     if (timer === undefined) {
       if (!ready()) return;
       if (o.ask && !o.ask()) { onConfirm(); return; }
-      main.textContent = o.asking ?? `confirm: ${label}`;
+      main.textContent = o.asking ?? `Confirm: ${label.charAt(0).toLowerCase()}${label.slice(1)}`;
       main.after(cancel);
       if (o.note) {
         note.textContent = o.note();
@@ -237,7 +237,7 @@ export function mountStop(root: HTMLElement, conn: Sender, state: RoomState, you
     "Discard PR, branch and issue (closes pull request, deletes agent branch and closes issue as not planned)");
   const discardLabel = el("label", { className: "stop-discard" });
   discardLabel.append(discard, " Discard PR, branch and issue");
-  const cancel = button("cancel", "stop_task-cancel", () => { reset(); main.focus(); });
+  const cancel = button("Cancel", "stop_task-cancel", () => { reset(); main.focus(); });
   let timer: ReturnType<typeof setTimeout> | undefined;
   let taskLive = false;
   const reset = () => {
@@ -252,7 +252,7 @@ export function mountStop(root: HTMLElement, conn: Sender, state: RoomState, you
   };
   const main = button("Stop", "stop_task", () => {
     if (timer === undefined) {
-      main.textContent = "confirm: Stop";
+      main.textContent = "Confirm: stop";
       main.after(discardLabel, cancel);
       timer = setTimeout(reset, confirmFor);
       return;
@@ -322,7 +322,7 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
   const prLabel = labelled("Pull request URL", prUrl);
   const egress = named(el("input", { name: "egress", spellcheck: false, autocomplete: "off" }), "Egress allow-lists (comma-separated)");
   const advanced = el("details", { className: "advanced" });
-  advanced.append(el("summary", { textContent: "advanced" }), labelled("Egress allow-lists (comma-separated)", egress));
+  advanced.append(el("summary", { textContent: "Advanced" }), labelled("Egress allow-lists (comma-separated)", egress));
   const showPr = () => { prUrl.hidden = prLabel.hidden = role.value !== "reviewer"; };
   role.onchange = showPr;
   showPr();
@@ -351,19 +351,19 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
     const to = giveTo.value.trim();
     if (to && send({ kind: "driver_give", to })) giveTo.value = "";
   });
-  const interrupt = confirmButton("interrupt", "interrupt", () => send({ kind: "interrupt" }));
+  const interrupt = confirmButton("Interrupt", "interrupt", () => send({ kind: "interrupt" }));
   // A system holder (the factory) yields at once (internal/humanapi/acts.go driver_request), and its
   // task's next run waits while a human drives: that press asks first. A human holder is only asked.
   const request = confirmButton("Request driver token", "driver_request", () => send({ kind: "driver_request" }), undefined, {
     ask: () => state.driver.startsWith("system:"),
-    asking: "confirm: take the token now",
+    asking: "Confirm: take the token now",
     note: () => takeoverNote(state.driver, state.running()),
     plain: true,
   });
   const takeReason = named(el("input", { name: "takeReason", maxLength: 256 }), "Why take it (the driver token)");
   const takeLabel = labelled("Why take it", takeReason);
   // The reason is checked before the ask: a confirm with nothing to send is no confirm.
-  const take = confirmButton("take", "driver_take", () => {
+  const take = confirmButton("Take", "driver_take", () => {
     const reason = takeReason.value.trim();
     if (reason && send({ kind: "driver_take", reason })) takeReason.value = "";
   }, () => {
@@ -424,7 +424,7 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
         li.append(editBtn);
       }
       if (remove) li.append(button("Remove", "remove_queued", () => send({ kind: "remove_queued", ref: q.ref })));
-      if (promote) li.append(confirmButton("steer now", "promote_queued", () => send({ kind: "promote_queued", ref: q.ref })));
+      if (promote) li.append(confirmButton("Steer now", "promote_queued", () => send({ kind: "promote_queued", ref: q.ref })));
       return li;
     } };
   }));
@@ -454,7 +454,7 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
   inviteForm.append(labelled("Invite @github-login", invitee), labelled("as", memberRole), approverLabel, button("Invite", "invite", invite), inviteHint);
   inviteForm.onsubmit = (e) => { e.preventDefault(); invite(); };
   // Closing seals the room for good: it asks first.
-  const closer = confirmButton("close room", "close", () => send({ kind: "close" }));
+  const closer = confirmButton("Close room", "close", () => send({ kind: "close" }));
   room.append(memberList, inviteForm, closer);
   room.addEventListener("toggle", () => { if (!room.open) closer.disarm(); }); // folded away is hidden too
 
diff --git a/web/src/fork.ts b/web/src/fork.ts
index 9c84bb2c..1648f660 100644
--- a/web/src/fork.ts
+++ b/web/src/fork.ts
@@ -7,7 +7,7 @@
 
 import { nav } from "./api";
 import type { Frame } from "./conn";
-import { act, claimText, el, named, rejection, runRoles, select, type Sender } from "./controls";
+import { act, claimText, el, labelled, rejection, runRoles, select, type Sender } from "./controls";
 import type { RoomState } from "./room-state";
 import { roomId } from "./view";
 
@@ -17,14 +17,15 @@ export function mountFork(root: HTMLElement, conn: Sender, state: RoomState) {
   let at = 0;
   let sent = 0; // the clientSeq of the fork awaiting its ack
   const title = el("span", { className: "fork-at" });
-  const note = named(el("input", { name: "note", maxLength: 1024, placeholder: "why fork (optional)" }), "why fork");
-  const role = select("forkRole", "role of the fork's first run", [["", "no run"], ...runRoles.map((r): [string, string] => [r, r])]);
-  const prUrl = named(el("input", { name: "forkPrUrl", type: "url", placeholder: "PR URL (reviewer only)" }), "pull request URL, reviewer only");
-  const egress = named(el("input", { name: "forkEgress", placeholder: "egress allow-lists: pypi, npm" }), "egress allow-lists");
-  const cancel = el("button", { type: "button", textContent: "cancel" });
+  const note = el("input", { name: "note", maxLength: 1024 });
+  const role = select("forkRole", "First run", [["", "no run"], ...runRoles.map((r): [string, string] => [r, r])]);
+  const prUrl = el("input", { name: "forkPrUrl", type: "url" });
+  const egress = el("input", { name: "forkEgress", placeholder: "pypi, npm" });
+  const cancel = el("button", { type: "button", textContent: "Cancel" });
   cancel.onclick = () => { root.hidden = true; };
   const form = el("form");
-  form.append(title, note, role, prUrl, egress, el("button", { type: "submit", textContent: "fork" }), cancel);
+  form.append(title, labelled("Why (optional)", note), labelled("First run", role), labelled("Pull request (for a reviewer)", prUrl),
+    labelled("Allowed downloads (optional)", egress), el("button", { type: "submit", textContent: "Fork" }), cancel);
   const out = el("div", { className: "fork-result" });
   root.replaceChildren(form, out);
 
diff --git a/web/src/needs.ts b/web/src/needs.ts
index 71eb394e..9e7e2664 100644
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -468,7 +468,7 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
     status.dataset.can = String(st.can);
     const details = el("details", { className: "approval-details" });
     // What each answer does folds too: the card leads with what, why, by when and who may.
-    details.append(el("summary", { textContent: "details" }), outcomes, ...Array.from(li.children));
+    details.append(el("summary", { textContent: "Details" }), outcomes, ...Array.from(li.children));
     li.replaceChildren(intent, why, deadline, status, details);
     // A same-page link to the call's row, shown while the chat holds that row; refresh
     // names it by the row's seq, which also tells two cards' links apart.
diff --git a/web/src/rooms-table.ts b/web/src/rooms-table.ts
index 63f5a447..f8c2c0dc 100644
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -232,7 +232,7 @@ export function authorChip(author?: string): HTMLSpanElement | undefined {
   if (!login) return undefined;
   const chip = document.createElement("span");
   chip.className = "chip chip-author";
-  chip.textContent = `by @${login}`;
+  chip.textContent = chip.title = `by @${login}`;
   return chip;
 }
 
diff --git a/web/src/strip.ts b/web/src/strip.ts
index 7ee55f90..ad7f0683 100644
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -110,8 +110,8 @@ function setNow(b: HTMLElement, n: Latest, t: number, present: boolean): void {
   if (b.textContent === want) return;
   const id = b.dataset.nowId ?? String(++nowIds);
   b.dataset.nowId = id;
-  const text = el("span", { className: `now-text${!present || n.status === "message" ? "" : " now-text-call"}`, textContent: p.text, id: `now-text-${id}` });
-  const call = p.call ? el("code", { className: "now-call", textContent: p.call, id: `now-call-${id}` }) : undefined;
+  const text = el("span", { className: `now-text${!present || n.status === "message" ? "" : " now-text-call"}`, textContent: p.text, title: p.text, id: `now-text-${id}` });
+  const call = p.call ? el("code", { className: "now-call", textContent: p.call, title: p.call, id: `now-call-${id}` }) : undefined;
   const m = el("span", { className: "now-meta", textContent: p.status ? ` · ${p.status}` : "", id: `now-meta-${id}` });
   if (p.age) m.append(" · ", timeEl(t - Date.parse(p.ts), p.ts, "ago"));
   b.setAttribute("aria-describedby", [text, call, m].filter((x) => !!x).map((x) => x!.id).join(" "));
@@ -518,7 +518,7 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
               const fold = el("details", { className: "next-commands" });
               const cmds = el("p");
               cmds.append(...withCode(cap(st.next!)));
-              fold.append(el("summary", { textContent: "or comment on the issue" }), cmds);
+              fold.append(el("summary", { textContent: "Or comment on the issue" }), cmds);
               line.append(fold);
             }
             lines.push(line);
diff --git a/web/src/view.ts b/web/src/view.ts
index b71ab985..96bf8606 100644
--- a/web/src/view.ts
+++ b/web/src/view.ts
@@ -270,7 +270,7 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
   const showClosed = document.createElement("button");
   showClosed.type = "button";
   showClosed.dataset.act = "show-closed";
-  showClosed.textContent = "show closed";
+  showClosed.textContent = "Show closed";
   showClosed.onclick = () => closed.input.click();
   hint.append(hintText, " — ", showClosed);
   const ended = (n: number) => `${plural(n, "room")} ended in the last ${closedDays} days`;
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/chat.test.ts test/composer.test.ts test/controls.test.ts test/needs.test.ts test/polish.test.ts test/strip.test.ts test/view.test.ts)
```

Expected:

```text
Tests 488 passed (488)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/chat.ts web/src/controls.ts web/src/fork.ts web/src/needs.ts web/src/rooms-table.ts web/src/strip.ts web/src/view.ts web/test/chat.test.ts web/test/composer.test.ts web/test/controls.test.ts web/test/needs.test.ts web/test/polish.test.ts web/test/strip.test.ts web/test/view.test.ts internal/humanapi/ui/dist
git commit -m "style(web): label every field, use sentence case, and take corners from the tokens"
```

---

## PR 7: set the theme before the first paint and fold the install warnings

### Task 21: The theme before the first paint

**Requirement:** S17. A dark page flashed white. The content security policy allows no inline script, so a small file of the same origin sets the theme.

The cookie holds one of three words and nothing about the reader. It is sent to the account pages only.

**Files:**

- Modify: `internal/humanapi/ui/embed.go`
- Test: `internal/humanapi/ws_test.go`
- Modify: `web/DESIGN.md`
- Modify: `web/package.json`
- Modify: `web/src/index.html`
- Create: `web/src/theme-boot.ts`
- Modify: `web/src/theme.ts`
- Test: `web/test/assets.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: `theme.js` (from `theme-boot.ts`). `theme.ts` `tellServer(mode)`: the cookie `maku-theme`, `Path=/link`, `SameSite=Lax`, `Secure`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/humanapi/ws_test.go b/internal/humanapi/ws_test.go
index ba497bbc..f78381f3 100644
--- a/internal/humanapi/ws_test.go
+++ b/internal/humanapi/ws_test.go
@@ -1205,7 +1205,7 @@ func TestTheBuiltUI(t *testing.T) {
 		prefix string // the body starts with it; empty: any non-empty body
 	}{
 		{"/", []string{"text/html"}, ""}, {"/r/" + roomID, []string{"text/html"}, ""},
-		{"/assets/app.js", []string{"text/javascript"}, ""}, {"/assets/app.css", []string{"text/css"}, ""},
+		{"/assets/app.js", []string{"text/javascript"}, ""}, {"/assets/theme.js", []string{"text/javascript"}, ""}, {"/assets/app.css", []string{"text/css"}, ""},
 		{"/assets/svg/maku-mark-light.svg", []string{"image/svg+xml"}, "<svg"},
 		{"/assets/svg/maku-mark-dark.svg", []string{"image/svg+xml"}, "<svg"},
 		{"/assets/favicon/favicon.svg", []string{"image/svg+xml"}, "<svg"},
@@ -1235,8 +1235,9 @@ func TestTheBuiltUI(t *testing.T) {
 		}
 	}
 	_, _, index := get("/")
-	if strings.Count(index, "<script") != 1 || !strings.Contains(index, `<script type="module" src="/assets/app.js"></script>`) {
-		t.Fatalf("index.html must load only /assets/app.js, no inline script:\n%s", index)
+	if strings.Count(index, "<script") != 2 || !strings.Contains(index, `<script src="/assets/theme.js"></script>`) ||
+		!strings.Contains(index, `<script type="module" src="/assets/app.js"></script>`) {
+		t.Fatalf("index.html must load only /assets/theme.js and /assets/app.js, no inline script:\n%s", index)
 	}
 	if !strings.Contains(index, `href="/assets/favicon/favicon.svg"`) {
 		t.Fatalf("index.html lacks the favicon:\n%s", index)
diff --git a/web/test/assets.test.ts b/web/test/assets.test.ts
index 11ed9a5b..460e2a84 100644
--- a/web/test/assets.test.ts
+++ b/web/test/assets.test.ts
@@ -41,13 +41,32 @@ describe("static assets", () => {
 
   it("builds into dist/assets: index.html alone at the root, static assets byte-identical and app.css minified", () => {
     expect(readdirSync(dist).sort()).toEqual(["assets", "index.html"]);
-    expect(files(join(dist, "assets"))).toEqual(["app.css", "app.js", ...brand, ...fonts].sort());
+    expect(files(join(dist, "assets"))).toEqual(["app.css", "app.js", "theme.js", ...brand, ...fonts].sort());
     for (const f of [...brand, ...fonts]) expect(read(dist, "assets", f).equals(read(src, f)), f).toBe(true);
     const builtCSS = buildSync({ entryPoints: [join(web, "src", "app.css")], minify: true, write: false }).outputFiles[0].contents;
     expect(read(dist, "assets", "app.css").equals(Buffer.from(builtCSS))).toBe(true);
     expect(read(dist, "index.html").equals(read(web, "src", "index.html"))).toBe(true);
   });
 
+  it("sets the theme before the first paint: a small script of this origin, ahead of the stylesheet", () => {
+    const html = read(web, "src", "index.html").toString();
+    expect(html.indexOf('<script src="/assets/theme.js"></script>')).toBeGreaterThan(0);
+    expect(html.indexOf('<script src="/assets/theme.js"></script>')).toBeLessThan(html.indexOf('rel="stylesheet"'));
+    expect(html).not.toMatch(/<script(?![^>]*\bsrc=)/); // the CSP allows no inline script
+    const js = read(dist, "assets", "theme.js").toString();
+    expect(js.length).toBeLessThan(2048); // it blocks the first paint
+    const run = (stored: string | null) => {
+      const on = new Set<string>();
+      const cookies: string[] = [];
+      const doc = { documentElement: { classList: { toggle: (c: string, yes: boolean) => { if (yes) on.add(c); } } }, querySelector: () => null, head: null,
+        set cookie(v: string) { cookies.push(v); } };
+      new Function("document", "localStorage", "matchMedia", js)(doc, { getItem: () => stored }, () => ({ matches: false }));
+      return [on.has("dark"), cookies];
+    };
+    expect(run("dark")).toEqual([true, ["maku-theme=dark; Path=/link; Max-Age=31536000; SameSite=Lax; Secure"]]);
+    expect(run("dark; Domain=evil")).toEqual([false, ["maku-theme=system; Path=/link; Max-Age=31536000; SameSite=Lax; Secure"]]);
+  });
+
   const entries: { file: string; base: string; title: string; css: string }[] = [
     { file: "src/index.html", base: "/assets/", title: "Maku", css: "/assets/app.css" },
     { file: "preview/preview.html", base: "/assets/", title: "Maku: room log preview (offline fixture)", css: "/src/app.css" },
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/assets.test.ts)
go test ./internal/humanapi/ -count=1
```

Expected:

```text
FAIL  test/assets.test.ts > static assets > builds into dist/assets: index.html alone at the root, static assets byte-identical and app.css minified
FAIL  test/assets.test.ts > static assets > sets the theme before the first paint: a small script of this origin, ahead of the stylesheet
Tests 2 failed | 3 passed (5)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/internal/humanapi/ui/embed.go b/internal/humanapi/ui/embed.go
index ea4a31a2..d5f5cabd 100644
--- a/internal/humanapi/ui/embed.go
+++ b/internal/humanapi/ui/embed.go
@@ -13,7 +13,7 @@ import (
 var dist embed.FS
 
 // FS is the UI rooted at dist/: index.html alone at its root, and under assets/ the
-// bundle (app.js, app.css) with the svg/, favicon/ and fonts/ copied from web/src/assets.
+// bundle (app.js, app.css, and theme.js, which sets the theme before the first paint) with the svg/, favicon/ and fonts/ copied from web/src/assets.
 // humanapi.Server.UI serves it: / and /r/{id} get index.html, /assets/{file...} a file
 // under assets/.
 var FS, _ = fs.Sub(dist, "dist")
diff --git a/web/DESIGN.md b/web/DESIGN.md
index aad001af..a8eb4ba4 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -535,6 +535,10 @@ Every page but the room is `mountShell` (`web/src/shell.ts`): the breadcrumb in
 section's tabs, one sentence with a docs link (`intros.ts`), then main. The tab reads "Page · Maku", with
 "(2) " first when something needs you; a room's says its status in words.
 
+### Theme
+`/assets/theme.js` (`web/src/theme-boot.ts`) sets the theme before the stylesheet, so no page flashes. The
+choice is also a cookie, `maku-theme`, sent to the account pages only; they accept its three values.
+
 ### Loading, empty, failed
 The shell stays around each (`web/src/states.ts`): `loadingSkeleton` says what is loading; `emptyState`
 says what the thing is and how to get one; `renderFetchError` is the message beside a real Retry button.
diff --git a/web/package.json b/web/package.json
index c18ca3ee..52f543e5 100644
--- a/web/package.json
+++ b/web/package.json
@@ -6,7 +6,7 @@
   "description": "The broker's room UI, embedded from internal/humanapi/ui/dist",
   "license": "Apache-2.0",
   "scripts": {
-    "build": "rm -rf ../internal/humanapi/ui/dist && mkdir -p ../internal/humanapi/ui/dist/assets && esbuild src/main.ts --bundle --minify --format=esm --target=es2022 --outfile=../internal/humanapi/ui/dist/assets/app.js && esbuild src/app.css --minify --outfile=../internal/humanapi/ui/dist/assets/app.css && cp src/index.html ../internal/humanapi/ui/dist/ && cp -R src/assets/. ../internal/humanapi/ui/dist/assets/",
+    "build": "rm -rf ../internal/humanapi/ui/dist && mkdir -p ../internal/humanapi/ui/dist/assets && esbuild src/main.ts --bundle --minify --format=esm --target=es2022 --outfile=../internal/humanapi/ui/dist/assets/app.js && esbuild src/theme-boot.ts --bundle --minify --format=iife --target=es2022 --outfile=../internal/humanapi/ui/dist/assets/theme.js && esbuild src/app.css --minify --outfile=../internal/humanapi/ui/dist/assets/app.css && cp src/index.html ../internal/humanapi/ui/dist/ && cp -R src/assets/. ../internal/humanapi/ui/dist/assets/",
     "test": "vitest run",
     "typecheck": "tsc --noEmit",
     "preview:build": "esbuild preview/preview.ts preview/full.ts preview/demo.ts preview/list.ts preview/settings.ts --bundle --format=esm --target=es2022 --outdir=preview",
diff --git a/web/src/index.html b/web/src/index.html
index bed50720..5756b814 100644
--- a/web/src/index.html
+++ b/web/src/index.html
@@ -12,6 +12,7 @@
   <link rel="preload" href="/assets/fonts/SpaceGrotesk-Variable.woff2" as="font" type="font/woff2" crossorigin>
   <link rel="preload" href="/assets/fonts/Inter-Variable.woff2" as="font" type="font/woff2" crossorigin>
   <link rel="preload" href="/assets/fonts/JetBrainsMono-Variable.woff2" as="font" type="font/woff2" crossorigin>
+  <script src="/assets/theme.js"></script>
   <link rel="stylesheet" href="/assets/app.css">
 </head>
 <body>
diff --git a/web/src/theme-boot.ts b/web/src/theme-boot.ts
new file mode 100644
index 00000000..a24bdc49
--- /dev/null
+++ b/web/src/theme-boot.ts
@@ -0,0 +1,11 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// /assets/theme.js: a small script of this origin (the CSP allows no inline one) that index.html loads
+// before the stylesheet, so the first paint is already in the reader's theme. It also gives the account
+// pages a choice made before they read one.
+
+import { applyTheme, readStoredMode, tellServer } from "./theme";
+
+const mode = readStoredMode();
+applyTheme(mode);
+tellServer(mode);
diff --git a/web/src/theme.ts b/web/src/theme.ts
index 6d4e0a0e..6de81265 100644
--- a/web/src/theme.ts
+++ b/web/src/theme.ts
@@ -32,7 +32,14 @@ export function readStoredMode(store: Storage = localStorage): ThemeMode {
   }
 }
 
+// tellServer leaves the mode where the broker's own pages (/link/*) can read it: a cookie sent to them
+// only, that holds one of the three words and nothing about the reader.
+export function tellServer(mode: ThemeMode): void {
+  document.cookie = `maku-theme=${mode}; Path=/link; Max-Age=31536000; SameSite=Lax; Secure`;
+}
+
 export function storeMode(mode: ThemeMode, store: Storage = localStorage): void {
+  tellServer(mode);
   try {
     store.setItem(THEME_STORAGE_KEY, mode);
   } catch {
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/assets.test.ts)
go test ./internal/humanapi/ -count=1
```

Expected:

```text
Tests 5 passed (5)
ok github.com/Smana/maku/internal/humanapi
```

`internal/humanapi` reads the committed bundle: `TestTheBuiltUI` passes only once `npm run build` has written `theme.js`.

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi/ui/embed.go internal/humanapi/ws_test.go web/DESIGN.md web/package.json web/src/index.html web/src/theme-boot.ts web/src/theme.ts web/test/assets.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): set the theme before the first paint"
```

### Task 22: Install warnings on one line

**Requirement:** S17. The warnings were a block above every page, announced as an alert each time.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/install-banner.ts`
- Test: `web/test/install-banner.test.ts`

**Interfaces:**

- Consumes: nothing new.
- Produces: Nothing new.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/web/test/install-banner.test.ts b/web/test/install-banner.test.ts
index f5485b25..fd2876a3 100644
--- a/web/test/install-banner.test.ts
+++ b/web/test/install-banner.test.ts
@@ -6,66 +6,74 @@ const answer = (status: number, body: unknown) => (async (path: string) => {
   return new Response(JSON.stringify(body), { status });
 }) as unknown as typeof fetch;
 
+const line = (b: Element) => b.querySelector("summary")!.textContent;
+const each = (b: Element) => [...b.querySelectorAll("li")].map((li) => li.textContent);
+
 describe("the install banner", () => {
+  it("is one folded line", () => {
+    const b = renderInstallBanner(["db_single_replica"])!;
+    expect(b.querySelector("details")!.open).toBe(false);
+    expect(line(b)).toBe("1 install warning");
+  });
   it("renders nothing for an empty list", () => {
     expect(renderInstallBanner([])).toBeNull();
     expect(renderInstallBanner(["not_a_code"])).toBeNull();
   });
   it("says the runs are not sandboxed under unsafeAllowRunc", () => {
     const b = renderInstallBanner(["unsafe_allow_runc"])!;
-    expect(b.getAttribute("role")).toBe("alert");
-    expect(b.textContent).toBe("Runs are not sandboxed: sandbox.unsafeAllowRunc is set. Use this install for demos only.");
+    expect(b.getAttribute("role")).toBe("status");
+    expect(line(b)).toBe("1 install warning: use this install for demos only");
+    expect(each(b)).toEqual(["Runs are not sandboxed: sandbox.unsafeAllowRunc is set."]);
   });
   it("names each unsafe setting once", () => {
     const b = renderInstallBanner(["unsafe_allow_runc", "network_policy_none", "shared_git_token"])!;
     expect(b.textContent).toContain("sandbox.unsafeAllowRunc");
     expect(b.textContent).toContain("network policies are off");
     expect(b.textContent).toContain("runController.gitSecret");
-    expect(b.textContent!.endsWith("Use this install for demos only.")).toBe(true);
+    expect(line(b)).toMatch(/^\d install warnings: use this install for demos only$/);
   });
   it("says the provider key sits in the sandbox under model.mode secret (v4 step 8, R4)", () => {
     const b = renderInstallBanner(["model_key_in_sandbox"])!;
-    expect(b.textContent).toBe("The model provider's key sits in every run's sandbox: runController.model.mode is secret. " +
-      "Use this install for demos only.");
+    expect(each(b)).toEqual(["The model provider's key sits in every run's sandbox: runController.model.mode is secret."]);
   });
   it("says private code is served without its acknowledgement (D3), not demos only", () => {
     const b = renderInstallBanner(["private_code_unacknowledged"])!;
-    expect(b.getAttribute("role")).toBe("alert");
-    expect(b.textContent).toBe("A private repository is served without spec.privateCode.acknowledged: true. " +
+    expect(b.getAttribute("role")).toBe("status");
+    expect(each(b).join()).toBe("A private repository is served without spec.privateCode.acknowledged: true. " +
       "That field states the code is sent to the configured models, which are usually SaaS. " +
       "Set it on the Repository: the next release refuses private code without it.");
   });
   it("keeps demos only for an isolation setting beside private code", () => {
     const b = renderInstallBanner(["private_code_unacknowledged", "unsafe_allow_runc"])!;
     expect(b.textContent).toContain("spec.privateCode.acknowledged");
-    expect(b.textContent!.endsWith("Use this install for demos only.")).toBe(true);
+    expect(line(b)).toMatch(/^\d install warnings: use this install for demos only$/);
   });
   it("shows Tier-1 bundled database notices without marking the install demo-only (v5 DB2, DB4)", () => {
     const b = renderInstallBanner(["db_single_replica", "db_backups_off"])!;
-    expect(b.getAttribute("role")).toBe("alert");
+    expect(b.getAttribute("role")).toBe("status");
     expect(b.textContent).toContain("single bundled replica (Tier-1 Pilot)");
     expect(b.textContent).toContain("Scheduled backups are off");
-    expect(b.textContent).not.toContain("Use this install for demos only.");
+    expect(b.textContent).not.toContain("demos only");
   });
   it("warns about unsigned chat approvals without marking the install demo-only (chat_unsigned_deputy)", () => {
     const b = renderInstallBanner(["chat_unsigned_deputy"])!;
-    expect(b.getAttribute("role")).toBe("alert");
-    expect(b.textContent).toBe("Chat push approvals run over an unsigned transport (allowUnsignedDecisions is set): " +
+    expect(b.getAttribute("role")).toBe("status");
+    expect(each(b).join()).toBe("Chat push approvals run over an unsigned transport (allowUnsignedDecisions is set): " +
       "a compromised chat adapter could forge forge.push decisions. Switch to Events API mode or approve pushes in the Room UI.");
-    expect(b.textContent).not.toContain("Use this install for demos only.");
+    expect(b.textContent).not.toContain("demos only");
   });
   it("warns about Substrate S3 shared snapshot role without marking the install demo-only (substrate_s3_shared_snapshot_role)", () => {
     const b = renderInstallBanner(["substrate_s3_shared_snapshot_role"])!;
-    expect(b.getAttribute("role")).toBe("alert");
+    expect(b.getAttribute("role")).toBe("status");
     expect(b.textContent).toContain("Substrate S3/RustFS snapshots use the worker's shared role");
-    expect(b.textContent).not.toContain("Use this install for demos only.");
+    expect(b.textContent).not.toContain("demos only");
   });
   it("is mounted above the page from GET /api/install", async () => {
     document.body.innerHTML = `<div id="app"></div>`;
     const app = document.getElementById("app")!;
     await mountInstallBanner(app, answer(200, { unsafe: ["unsafe_allow_runc"] }));
     const b = document.body.firstElementChild!;
-    expect(b.getAttribute("role")).toBe("alert");
+    expect(b.getAttribute("role")).toBe("status");
     expect(b.nextElementSibling).toBe(app);
   });
   it("renders nothing when the list is empty or the fetch fails", async () => {
@@ -73,7 +81,7 @@ describe("the install banner", () => {
       (async () => { throw new Error("offline"); }) as unknown as typeof fetch]) {
       document.body.innerHTML = `<div id="app"></div>`;
       await mountInstallBanner(document.getElementById("app")!, get);
-      expect(document.querySelector("[role=alert]")).toBeNull();
+      expect(document.querySelector(".banner-install")).toBeNull();
     }
   });
   it("coalesces concurrent fetchInstall probes sharing one fetch function", async () => {
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/install-banner.test.ts)
```

Expected:

```text
FAIL  test/install-banner.test.ts > the install banner > is mounted above the page from GET /api/install
FAIL  test/install-banner.test.ts > the install banner > is one folded line
FAIL  test/install-banner.test.ts > the install banner > keeps demos only for an isolation setting beside private code
FAIL  test/install-banner.test.ts > the install banner > names each unsafe setting once
FAIL  test/install-banner.test.ts > the install banner > says private code is served without its acknowledgement (D3), not demos only
... and 5 more
Tests 10 failed | 4 passed (14)
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index a8eb4ba4..43f3b9e1 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -539,6 +539,9 @@ section's tabs, one sentence with a docs link (`intros.ts`), then main. The tab
 `/assets/theme.js` (`web/src/theme-boot.ts`) sets the theme before the stylesheet, so no page flashes. The
 choice is also a cookie, `maku-theme`, sent to the account pages only; they accept its three values.
 
+### Install warnings
+One line above every page but the room, `role="status"`, that opens on each warning.
+
 ### Loading, empty, failed
 The shell stays around each (`web/src/states.ts`): `loadingSkeleton` says what is loading; `emptyState`
 says what the thing is and how to get one; `renderFetchError` is the message beside a real Retry button.
diff --git a/web/src/app.css b/web/src/app.css
index 61fd37d0..ee5050a3 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -395,6 +395,9 @@ button.send[aria-busy="true"] .icon { display: none; }
 }
 /* Not live: under the strip, why and when the page retries. The unsandboxed banner sits above the strip. */
 .banner, .banner-unsandboxed { background: color-mix(in srgb, var(--warning) 18%, var(--card)); color: var(--warning-foreground); padding: 6px 16px; }
+/* The install's warnings: one line, each of them under it. */
+.banner-install { padding-block: 0; }
+.banner-install ul { margin: 0 0 8px; padding-left: 28px; max-width: 72ch; }
 /* The live demo (web/preview/demo.ts): its banner, room switcher, and the replay bar as the dock's first row. */
 .demo-banner { display: flex; flex-direction: column; gap: 6px; }
 .demo-banner a { color: inherit; text-decoration: underline; }
diff --git a/web/src/install-banner.ts b/web/src/install-banner.ts
index f569adf7..ab7691e2 100644
--- a/web/src/install-banner.ts
+++ b/web/src/install-banner.ts
@@ -5,6 +5,8 @@
 // lists any unsafe code. The codes are bounded; an unknown one is ignored. A failed read shows
 // nothing: the page works without it, and its own reads sign in again.
 
+import { plural } from "./format";
+
 export interface InstallCapabilities {
   projects?: boolean; // the Projects view: /projects and the project a room names
   routines?: boolean;
@@ -136,16 +138,25 @@ const SAYS: Record<string, string> = {
 // demos only. Private code is a choice to acknowledge, not an isolation setting.
 const DEMOS_ONLY = new Set(["unsafe_allow_runc", "network_policy_none", "shared_git_token", "model_key_in_sandbox"]);
 
-// renderInstallBanner is the banner for these codes, or null when none is known.
+// renderInstallBanner is one line that opens on each warning, or null when no code is known. It is a
+// status, not an alert: it says the same thing on every page.
 export function renderInstallBanner(unsafe: string[]): HTMLElement | null {
   const codes = [...new Set(unsafe)].filter((c) => SAYS[c] !== undefined);
   if (codes.length === 0) return null;
-  const lines = codes.map((c) => SAYS[c] ?? "");
-  if (codes.some((c) => DEMOS_ONLY.has(c))) lines.push("Use this install for demos only.");
   const b = document.createElement("div");
   b.className = "banner banner-install";
-  b.setAttribute("role", "alert");
-  b.textContent = lines.join(" ");
+  b.setAttribute("role", "status");
+  const fold = document.createElement("details");
+  const line = document.createElement("summary");
+  line.textContent = plural(codes.length, "install warning") + (codes.some((c) => DEMOS_ONLY.has(c)) ? ": use this install for demos only" : "");
+  const list = document.createElement("ul");
+  for (const c of codes) {
+    const li = document.createElement("li");
+    li.textContent = SAYS[c];
+    list.append(li);
+  }
+  fold.append(line, list);
+  b.append(fold);
   return b;
 }
 
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/install-banner.test.ts)
```

Expected:

```text
Tests 14 passed (14)
```

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/install-banner.ts web/test/install-banner.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): fold the install warnings into one line"
```

---

## PR 8: make the account pages part of the app

### Task 23: The account pages take the app's theme and dates

**Requirement:** S19. `/link/github` and `/link/slack` followed the system's theme whatever the app was set to, and wrote ISO dates.

`pageTheme` accepts `light` and `dark` only. `system` and any other value follow the system, and the value itself is never written to the page. The server does not know the reader's time zone, so it writes UTC and says so.

**Files:**

- Create: `internal/humanapi/accountpage.go`
- Create: `internal/humanapi/accountpage_test.go`
- Modify: `internal/humanapi/chatlink.go`
- Modify: `internal/humanapi/githublink.go`

**Interfaces:**

- Consumes: The cookie of Task 21.
- Produces: `accountpage.go`: `pageTheme(r)`, `pageDate(at, now)`, `pageFrame`, `pageOpenHTML`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/humanapi/accountpage_test.go b/internal/humanapi/accountpage_test.go
new file mode 100644
index 00000000..485cf3f5
--- /dev/null
+++ b/internal/humanapi/accountpage_test.go
@@ -0,0 +1,65 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"net/http"
+	"net/url"
+	"strings"
+	"testing"
+	"time"
+)
+
+// The account pages take the theme the app wrote in its cookie, and only one of its three words:
+// anything else follows the system, and never reaches the page.
+func TestAccountPagesTakeTheAppsTheme(t *testing.T) {
+	e, _, _, _, _ := ghEnv(t)
+	const (
+		lightMeta = `<meta name="theme-color" content="#f5f6fc">`
+		darkMeta  = `<meta name="theme-color" content="#0d1330">`
+	)
+	for _, c := range []struct {
+		name, cookie, html, meta string
+	}{
+		{"light", "light", `<html lang="en" data-theme="light">`, lightMeta},
+		{"dark", "dark", `<html lang="en" data-theme="dark">`, darkMeta},
+		{"system", "system", `<html lang="en">`, `media="(prefers-color-scheme: dark)"`},
+		{"no cookie", "", `<html lang="en">`, `media="(prefers-color-scheme: dark)"`},
+		{"another word", "sepia", `<html lang="en">`, `media="(prefers-color-scheme: dark)"`},
+		{"markup", `dark><b>x`, `<html lang="en">`, `media="(prefers-color-scheme: dark)"`},
+	} {
+		t.Run(c.name, func(t *testing.T) {
+			h := header("dana")
+			if c.cookie != "" {
+				h.Set("Cookie", "maku-theme="+c.cookie)
+			}
+			_, page, _ := ghReq(t, e, http.MethodGet, "/link/github", h, nil)
+			if !strings.Contains(page, c.html) || !strings.Contains(page, c.meta) || strings.Contains(page, "<b>x") || strings.Contains(page, "sepia") {
+				t.Fatalf("want %s and %s:\n%s", c.html, c.meta, page)
+			}
+		})
+	}
+}
+
+// A date on an account page has the app's form. The server does not know the reader's zone, so it
+// writes UTC and says so.
+func TestAccountPagesWriteDatesAsTheAppDoes(t *testing.T) {
+	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
+	for at, want := range map[time.Time]string{
+		time.Date(2026, 11, 13, 8, 5, 0, 0, time.UTC):                    "13 Nov, 08:05 UTC",
+		time.Date(2025, 11, 3, 23, 59, 0, 0, time.UTC):                   "3 Nov 2025, 23:59 UTC",
+		time.Date(2026, 1, 1, 0, 30, 0, 0, time.FixedZone("CET", 60*60)): "31 Dec 2025, 23:30 UTC",
+	} {
+		if got := pageDate(at, now); got != want {
+			t.Fatalf("pageDate(%s) = %q, want %q", at, got, want)
+		}
+	}
+	e, _, gh, _, _ := ghEnv(t)
+	f := ghStart(t, e, "dana")
+	ghCallback(t, e, gh.authorize(f.challenge, 4242), f.state, f.cookie)
+	ghPost(t, e, "/link/github/confirm", "dana", f.cookie, url.Values{"state": {f.state}})
+	_, page, _ := ghReq(t, e, http.MethodGet, "/link/github", header("dana"), nil)
+	if !strings.Contains(page, `since <time datetime="2026-11-13T12:00:00Z">13 Nov, 12:00 UTC</time>`) {
+		t.Fatalf("the link's date:\n%s", page)
+	}
+}
````

- [ ] **Step 2: Run them and see them fail**

```bash
go test ./internal/humanapi/ -count=1
```

Expected:

```text
internal/humanapi/accountpage_test.go:53:13: undefined: pageDate
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/internal/humanapi/accountpage.go b/internal/humanapi/accountpage.go
new file mode 100644
index 00000000..d801fa24
--- /dev/null
+++ b/internal/humanapi/accountpage.go
@@ -0,0 +1,64 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"net/http"
+	"time"
+)
+
+// What the broker's own account pages (/link/github, /link/chat/{provider} and /link/slack) share.
+// They run no script and read no storage, so what the app knows reaches them by one cookie.
+
+// themeCookie holds the theme chosen in the app, one of light, dark and system. web/src/theme.ts
+// writes it, for /link only.
+const themeCookie = "maku-theme"
+
+// pageTheme is the theme r's reader chose in the app: "light", "dark", or "" to follow the system,
+// which is also the answer to any other value.
+func pageTheme(r *http.Request) string {
+	c, err := r.Cookie(themeCookie)
+	if err != nil {
+		return ""
+	}
+	switch c.Value {
+	case "light":
+		return "light"
+	case "dark":
+		return "dark"
+	default:
+		return ""
+	}
+}
+
+// pageDate is at in the app's form (web/src/format.ts, utcTime): the year only when it is not now's.
+func pageDate(at, now time.Time) string {
+	at, now = at.UTC(), now.UTC()
+	if at.Year() == now.Year() {
+		return at.Format("2 Jan, 15:04 UTC")
+	}
+	return at.Format("2 Jan 2006, 15:04 UTC")
+}
+
+// pageFrame is what every account page needs beside its own content.
+type pageFrame struct {
+	Theme string
+	Now   time.Time
+}
+
+func (s *Server) pageFrame(r *http.Request) pageFrame {
+	return pageFrame{Theme: pageTheme(r), Now: s.now()}
+}
+
+// Date is at as the page writes it.
+func (f pageFrame) Date(at time.Time) string { return pageDate(at, f.Now) }
+
+// pageOpenHTML opens an account page, up to its title.
+const pageOpenHTML = `<!doctype html>
+<html lang="en"{{with .Theme}} data-theme="{{.}}"{{end}}><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
+{{if eq .Theme "light"}}<meta name="theme-color" content="#f5f6fc">
+{{else if eq .Theme "dark"}}<meta name="theme-color" content="#0d1330">
+{{else}}<meta name="theme-color" content="#f5f6fc" media="(prefers-color-scheme: light)">
+<meta name="theme-color" content="#0d1330" media="(prefers-color-scheme: dark)">
+{{end}}<link rel="icon" type="image/svg+xml" href="/assets/favicon/favicon.svg">
+`
diff --git a/internal/humanapi/chatlink.go b/internal/humanapi/chatlink.go
index d265f7f3..4978f638 100644
--- a/internal/humanapi/chatlink.go
+++ b/internal/humanapi/chatlink.go
@@ -282,6 +282,7 @@ func (s *Server) unlinkChat(ctx context.Context, p authn.Principal, tool string,
 
 // linkPage is what /link/chat/{provider} (and its /link/slack alias) renders.
 type linkPage struct {
+	pageFrame
 	Notice, Refusal string
 	Confirm         *linkConfirm
 	Links           []store.ChatLink
@@ -305,12 +306,7 @@ const linkHeaderHTML = `<a class="skip-link" href="#main">Skip to main content</
 `
 
 // The link page: no script, the room UI's CSP, and forms that post to this origin only.
-var linkTemplate = template.Must(template.New("link").Parse(`<!doctype html>
-<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
-<meta name="theme-color" content="#f5f6fc" media="(prefers-color-scheme: light)">
-<meta name="theme-color" content="#0d1330" media="(prefers-color-scheme: dark)">
-<link rel="icon" type="image/svg+xml" href="/assets/favicon/favicon.svg">
-<title>Link {{.Label}} · Maku</title><link rel="stylesheet" href="/link/chat.css"></head>
+var linkTemplate = template.Must(template.New("link").Parse(pageOpenHTML + `<title>Link {{.Label}} · Maku</title><link rel="stylesheet" href="/link/chat.css"></head>
 <body>` + linkHeaderHTML + `<main id="main">
 <h1>Link {{.Label}} to your account</h1>
 {{if .Notice}}<p class="notice" role="status">{{.Notice}}</p>{{end}}
@@ -332,7 +328,7 @@ once linked, its check marks in {{$.Label}} file factory tasks sponsored by @{{$
 {{if .Links}}<ul class="link-list">{{range .Links}}
 <li class="card link-item">
 <p class="link-identity"><strong>{{if .Handle}}@{{.Handle}} {{end}}({{.User}})</strong></p>
-<p class="link-details">{{if .Name}}Display name: {{.Name}} · {{end}}Workspace <code>{{.Workspace}}</code> · since <time datetime="{{.LinkedAt.Format "2006-01-02"}}">{{.LinkedAt.Format "2006-01-02"}}</time></p>
+<p class="link-details">{{if .Name}}Display name: {{.Name}} · {{end}}Workspace <code>{{.Workspace}}</code> · since <time datetime="{{.LinkedAt.UTC.Format "2006-01-02T15:04:05Z07:00"}}">{{$.Date .LinkedAt}}</time></p>
 <div class="actions">
 <details class="confirm-unlink"><summary class="btn btn-destructive">Unlink</summary><div class="confirm-unlink-box"><p>Remove this link immediately?</p><form method="post" action="{{$.Base}}/unlink"><input type="hidden" name="workspace" value="{{.Workspace}}"><input type="hidden" name="user" value="{{.User}}"><button type="submit" class="btn btn-destructive">Confirm unlink</button></form></div></details>
 </div>
@@ -342,6 +338,21 @@ once linked, its check marks in {{$.Label}} file factory tasks sponsored by @{{$
 </main></body></html>
 `))
 
+// linkDarkCSS is Night, for a reader whose system or whose choice in the app is dark.
+const linkDarkCSS = `--bg:#0d1330;
+--card:#161c42;
+--raised:#1f2754;
+--border:#3a4478;
+--ink:#eef0fa;
+--muted:#a9b1d6;
+--primary:#5aa9f0;
+--primary-fg:#0d1330;
+--success:#3ddc97;
+--warn-border:#ffb547;
+--warn-fg:#ffcf85;
+--danger:#ff6fb5;
+--ring:#5aa9f0;`
+
 const linkCSS = `@font-face{font-family:"Space Grotesk";src:url("/assets/fonts/SpaceGrotesk-Variable.woff2") format("woff2");font-weight:300 700;font-style:normal;font-display:swap}
 @font-face{font-family:"Inter";src:url("/assets/fonts/Inter-Variable.woff2") format("woff2");font-weight:100 900;font-style:normal;font-display:swap}
 @font-face{font-family:"JetBrains Mono";src:url("/assets/fonts/JetBrainsMono-Variable.woff2") format("woff2");font-weight:100 800;font-style:normal;font-display:swap}
@@ -364,23 +375,10 @@ const linkCSS = `@font-face{font-family:"Space Grotesk";src:url("/assets/fonts/S
   --danger:#c2306f;
   --ring:#1d63b0;
 }
-@media (prefers-color-scheme:dark){
-  :root{
-    --bg:#0d1330;
-    --card:#161c42;
-    --raised:#1f2754;
-    --border:#3a4478;
-    --ink:#eef0fa;
-    --muted:#a9b1d6;
-    --primary:#5aa9f0;
-    --primary-fg:#0d1330;
-    --success:#3ddc97;
-    --warn-border:#ffb547;
-    --warn-fg:#ffcf85;
-    --danger:#ff6fb5;
-    --ring:#5aa9f0;
-  }
-}
+/* The theme chosen in the app wins over the system's: data-theme on <html>. */
+:root[data-theme=light]{color-scheme:light}
+@media (prefers-color-scheme:dark){:root:not([data-theme=light]){` + linkDarkCSS + `}}
+:root[data-theme=dark]{color-scheme:dark;` + linkDarkCSS + `}
 *,*::before,*::after{box-sizing:border-box}
 html{-webkit-font-smoothing:antialiased;-moz-osx-font-smoothing:grayscale;accent-color:var(--primary)}
 ::selection{background:color-mix(in srgb,var(--primary) 25%,transparent)}
@@ -545,6 +543,7 @@ func (s *Server) sameOrigin(w http.ResponseWriter, r *http.Request) bool {
 
 func (s *Server) renderLink(w http.ResponseWriter, r *http.Request, p authn.Principal, provider, base string, page linkPage) {
 	page = newLinkPage(provider, base, page)
+	page.pageFrame = s.pageFrame(r)
 	links, err := s.SlackLink.Store.ChatLinksOf(r.Context(), p.Sub)
 	if err != nil {
 		s.log().Warn("slack links unreadable", "err", err)
diff --git a/internal/humanapi/githublink.go b/internal/humanapi/githublink.go
index a38c4463..150815e8 100644
--- a/internal/humanapi/githublink.go
+++ b/internal/humanapi/githublink.go
@@ -129,6 +129,7 @@ func (s *Server) ghCounted(ctx context.Context, outcome string) {
 
 // githubPage is what /link/github renders.
 type githubPage struct {
+	pageFrame
 	Notice, Refusal string
 	Confirm         *githubConfirm
 	Link            *store.GitHubLink
@@ -142,12 +143,7 @@ type githubConfirm struct {
 
 // The page: no script, the room UI's CSP but for form-action, which also allows GitHub's site (the
 // start's 303 goes there), and forms that post to this origin only.
-var githubTemplate = template.Must(template.New("github").Parse(`<!doctype html>
-<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
-<meta name="theme-color" content="#f5f6fc" media="(prefers-color-scheme: light)">
-<meta name="theme-color" content="#0d1330" media="(prefers-color-scheme: dark)">
-<link rel="icon" type="image/svg+xml" href="/assets/favicon/favicon.svg">
-<title>Link GitHub · Maku</title><link rel="stylesheet" href="/link/github.css"></head>
+var githubTemplate = template.Must(template.New("github").Parse(pageOpenHTML + `<title>Link GitHub · Maku</title><link rel="stylesheet" href="/link/github.css"></head>
 <body>` + linkHeaderHTML + `<main id="main">
 <h1>Link your GitHub account</h1>
 {{if .Notice}}<p class="notice" role="status">{{.Notice}}</p>{{end}}
@@ -166,7 +162,7 @@ var githubTemplate = template.Must(template.New("github").Parse(`<!doctype html>
 {{if .SignedIn}}
 {{if .Confirm}}<details class="existing-links"><summary>Your current GitHub link</summary><div class="existing-links-body">{{else}}<section class="links-section" aria-labelledby="links-heading"><h2 id="links-heading">Your GitHub link</h2>{{end}}
 {{with .Link}}<div class="card link-item">
-<p class="link-summary">Linked to @{{.Login}} (id {{.GitHubID}}) since <time datetime="{{.LinkedAt.Format "2006-01-02"}}">{{.LinkedAt.Format "2006-01-02"}}</time>.</p>
+<p class="link-summary">Linked to @{{.Login}} (id {{.GitHubID}}) since <time datetime="{{.LinkedAt.UTC.Format "2006-01-02T15:04:05Z07:00"}}">{{$.Date .LinkedAt}}</time>.</p>
 <div class="actions">
 <form method="post" action="/link/github/start"><button type="submit" class="btn">Link another GitHub account</button></form>
 <details class="confirm-unlink"><summary class="btn btn-destructive">Unlink</summary><div class="confirm-unlink-box"><p>Remove this link immediately?</p><form method="post" action="/link/github/unlink"><button type="submit" class="btn btn-destructive">Confirm unlink</button></form></div></details>
@@ -226,6 +222,7 @@ func (s *Server) ghSameOrigin(w http.ResponseWriter, r *http.Request) bool {
 }
 
 func (s *Server) renderGitHub(w http.ResponseWriter, r *http.Request, sub string, page githubPage) {
+	page.pageFrame = s.pageFrame(r)
 	if sub != "" {
 		l, found, err := s.GitHubLink.Store.GitHubLinkOf(r.Context(), sub)
 		if err != nil {
````

- [ ] **Step 4: Build, and run the tests again**

```bash
go test ./internal/humanapi/ -count=1
```

Expected:

```text
ok github.com/Smana/maku/internal/humanapi
```

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi/accountpage.go internal/humanapi/accountpage_test.go internal/humanapi/chatlink.go internal/humanapi/githublink.go
git commit -m "feat(humanapi): give the account pages the app's theme and date form"
```

### Task 24: Every account refusal is a page with a next step

**Requirement:** S19. A refusal was a line of plain text, or told the reader to type an address.

**No check changes.** The Origin, web session, state, nonce and account checks, their order, their status codes and their counters stay as they are. A wrapper catches the plain-text answer they already write and draws the page. The button's address is one of the broker's own paths, never a value from the request. `DELETE /api/links/github/{sub}` is an API and stays plain.

**Files:**

- Modify: `internal/humanapi/accountpage.go`
- Test: `internal/humanapi/accountpage_test.go`
- Modify: `internal/humanapi/chatlink.go`
- Test: `internal/humanapi/chatlink_test.go`
- Modify: `internal/humanapi/githublink.go`

**Interfaces:**

- Consumes: `pageFrame` (Task 23).
- Produces: `accountpage.go`: `fullRefusals(h, heading, base)`, `nextStep`, `refusalHTML`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/humanapi/accountpage_test.go b/internal/humanapi/accountpage_test.go
index 485cf3f5..1772cb75 100644
--- a/internal/humanapi/accountpage_test.go
+++ b/internal/humanapi/accountpage_test.go
@@ -8,6 +8,8 @@ import (
 	"strings"
 	"testing"
 	"time"
+
+	"github.com/Smana/maku/internal/fanout"
 )
 
 // The account pages take the theme the app wrote in its cookie, and only one of its three words:
@@ -63,3 +65,105 @@ func TestAccountPagesWriteDatesAsTheAppDoes(t *testing.T) {
 		t.Fatalf("the link's date:\n%s", page)
 	}
 }
+
+// nextButton is the button an account page offers for the next step.
+func nextButton(href, label string) string {
+	return `<a class="btn btn-primary" href="` + href + `">` + label + `</a>`
+}
+
+// Every refusal a browser can meet on /link/github is a whole page, with the status it always had and
+// one button for what to do next: never a line of plain text, never an address to type.
+func TestGitHubLinkRefusalsAreFullPages(t *testing.T) {
+	check := func(t *testing.T, name string, status, want int, page string, h http.Header, words, next string) {
+		t.Helper()
+		if status != want || !strings.HasPrefix(h.Get("Content-Type"), "text/html") || !strings.Contains(page, `<header class="page-header">`) ||
+			!strings.Contains(page, `role="alert"`) || !strings.Contains(page, words) || !strings.Contains(page, next) ||
+			strings.Contains(page, "<script") || h.Get("Cache-Control") != "no-store" || h.Get("Content-Security-Policy") == "" {
+			t.Fatalf("%s: %d %v, want %d, %q and %s\n%s", name, status, h, want, words, next, page)
+		}
+	}
+	startAgain := nextButton("/link/github", "Start again")
+	e, _, gh, _, now := ghEnv(t)
+
+	// The failures that used to be plain text.
+	status, page, h := ghReq(t, e, http.MethodGet, "/link/github", http.Header{}, nil)
+	check(t, "signed out", status, http.StatusUnauthorized, page, h, "You are signed out", nextButton("/link/github", "Sign in"))
+	status, page, h = ghReq(t, e, http.MethodGet, "/link/github", header("dana", "X-Test-Client", "roomctl"), nil)
+	check(t, "a CLI token", status, http.StatusForbidden, page, h, "web UI", nextButton("/", "Open the rooms"))
+	status, page, h = ghReq(t, e, http.MethodPost, "/link/github/unlink", header("dana", "Origin", "https://evil.example.test"), url.Values{})
+	check(t, "another origin", status, http.StatusForbidden, page, h, "Nothing was changed", startAgain)
+	status, page, h = ghReq(t, e, http.MethodPost, "/link/github/unlink", header("dana", "Origin", linkOrigin, "Content-Type", "text/plain"), nil)
+	check(t, "not a form", status, http.StatusBadRequest, page, h, "Nothing was changed", startAgain)
+
+	// The refusals the page words itself.
+	callback := func(code, state, cookie string) (int, string, http.Header) {
+		h := http.Header{}
+		if cookie != "" {
+			h.Set("Cookie", githubCookie+"="+cookie)
+		}
+		return ghReq(t, e, http.MethodGet, "/link/github/callback?"+url.Values{"code": {code}, "state": {state}}.Encode(), h, nil)
+	}
+	f := ghStart(t, e, "dana")
+	status, page, h = callback("x", strings.Repeat("A", 43), f.cookie)
+	check(t, "an unknown state", status, http.StatusOK, page, h, refusalStateInvalid, startAgain)
+	status, page, h = callback("x", f.state, "")
+	check(t, "another browser", status, http.StatusOK, page, h, refusalCookie, startAgain)
+	gh.fail = true
+	status, page, h = callback(gh.authorize(f.challenge, 4242), f.state, f.cookie)
+	check(t, "GitHub refused", status, http.StatusOK, page, h, refusalGitHub, startAgain)
+	gh.fail = false
+	callback(gh.authorize(f.challenge, 4242), f.state, f.cookie)
+	status, page, h = ghPost(t, e, "/link/github/confirm", "eve", f.cookie, url.Values{"state": {f.state}})
+	check(t, "another account", status, http.StatusOK, page, h, "started by another rooms account", startAgain)
+
+	// The unauthenticated callback's rate limit: a page too, and nothing of the request in it.
+	*now = now.Add(time.Hour)
+	for range 40 {
+		if status, page, h = callback("<b>code", "<b>state", ""); status == http.StatusTooManyRequests {
+			break
+		}
+	}
+	check(t, "too many", status, http.StatusTooManyRequests, page, h, "Too many attempts", startAgain)
+	if strings.Contains(page, "<b>") || strings.Contains(page, "&lt;b&gt;") {
+		t.Fatalf("the page repeats the request:\n%s", page)
+	}
+	// The admin's DELETE is an API: its refusals stay plain.
+	status, page, h = ghReq(t, e, http.MethodDelete, "/api/links/github/eve", header("dana", "Origin", linkOrigin), nil)
+	if status != http.StatusForbidden || strings.Contains(page, "<html") || !strings.HasPrefix(h.Get("Content-Type"), "text/plain") {
+		t.Fatalf("the API's refusal: %d %v %s", status, h, page)
+	}
+}
+
+// The chat page's refusals are whole pages too, and send the reader to the page they were on: its own
+// path, never one the request names.
+func TestChatLinkRefusalsAreFullPages(t *testing.T) {
+	links := newMemLinks()
+	w := world(nil, "nogh")
+	e := setup(t, mcpOn, withSponsored(sponsoredP), chatLinkOn(links), w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
+		s.GitHubLink = &GitHubLinker{Store: newMemGitHub(), OAuth: newFakeGitHub(), WebOrigin: "https://github.example.test"}
+	})
+	code := mint(t, e, "U02DEF", "")
+	for _, c := range []struct {
+		name, method, path string
+		h                  http.Header
+		form               url.Values
+		status             int
+		words, next        string
+	}{
+		{"signed out", http.MethodGet, "/link/slack", http.Header{}, nil, 401, "You are signed out", nextButton("/link/slack", "Sign in")},
+		{"a CLI token", http.MethodGet, "/link/slack", header("dana", "X-Test-Client", "maku"), nil, 403, "web UI", nextButton("/", "Open the rooms")},
+		{"another origin", http.MethodPost, "/link/chat/slack", header("dana", "Origin", "https://evil.example"), url.Values{}, 403, "Nothing was changed", nextButton("/link/chat/slack", "Start again")},
+		{"a malformed user", http.MethodPost, "/link/slack/unlink", header("dana", "Origin", linkOrigin), url.Values{"user": {"<b>"}}, 400, "Nothing was changed", nextButton("/link/slack", "Start again")},
+		{"no such chat", http.MethodGet, "/link/chat/discord", header("dana"), nil, 404, "links no chat of that name", nextButton("/", "Open the rooms")},
+		{"a dead code", http.MethodGet, "/link/slack?code=aaaaaaaaaaaaaaaaaaaaaaaaaa", header("dana"), nil, 200, refusalCodeInvalid, nextButton("/link/slack", "See your Slack links")},
+		{"no GitHub link", http.MethodGet, "/link/slack?code=" + code, header("nogh"), nil, 200, refusalNoGitHubLink, nextButton("/link/github", "Link GitHub")},
+	} {
+		t.Run(c.name, func(t *testing.T) {
+			status, page := linkReq(t, e, c.method, c.path, c.h, c.form)
+			if status != c.status || !strings.Contains(page, `<header class="page-header">`) || !strings.Contains(page, `role="alert"`) ||
+				!strings.Contains(page, c.words) || !strings.Contains(page, c.next) || strings.Contains(page, "<b>") {
+				t.Fatalf("%d, want %d, %q and %s\n%s", status, c.status, c.words, c.next, page)
+			}
+		})
+	}
+}
diff --git a/internal/humanapi/chatlink_test.go b/internal/humanapi/chatlink_test.go
index c573ce19..7ebd0e0a 100644
--- a/internal/humanapi/chatlink_test.go
+++ b/internal/humanapi/chatlink_test.go
@@ -332,7 +332,7 @@ func TestSlackLinkSendsTheUnlinkedToTheGitHubLink(t *testing.T) {
 		s.GitHubLink = &GitHubLinker{Store: newMemGitHub(), OAuth: newFakeGitHub(), WebOrigin: "https://github.example.test"}
 	})
 	code := mint(t, e, "U02DEF", "")
-	if _, page := linkReq(t, e, http.MethodGet, "/link/slack?code="+code, header("nogh"), nil); !strings.Contains(page, "link your GitHub account on /link/github") ||
+	if _, page := linkReq(t, e, http.MethodGet, "/link/slack?code="+code, header("nogh"), nil); !strings.Contains(page, `href="/link/github">Link GitHub</a>`) ||
 		strings.Contains(page, "ZITADEL") {
 		t.Fatalf("the notice: %s", page)
 	}
````

- [ ] **Step 2: Run them and see them fail**

```bash
go test ./internal/humanapi/ -count=1
```

Expected:

```text
--- FAIL: TestGitHubLinkRefusalsAreFullPages
--- FAIL: TestChatLinkRefusalsAreFullPages
--- FAIL: TestChatLinkRefusalsAreFullPages/signed_out
--- FAIL: TestChatLinkRefusalsAreFullPages/a_CLI_token
--- FAIL: TestChatLinkRefusalsAreFullPages/another_origin
... and 5 more
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/internal/humanapi/accountpage.go b/internal/humanapi/accountpage.go
index d801fa24..09ed35e7 100644
--- a/internal/humanapi/accountpage.go
+++ b/internal/humanapi/accountpage.go
@@ -3,7 +3,11 @@
 package humanapi
 
 import (
+	"bytes"
+	"cmp"
+	"html/template"
 	"net/http"
+	"strings"
 	"time"
 )
 
@@ -62,3 +66,105 @@ const pageOpenHTML = `<!doctype html>
 <meta name="theme-color" content="#0d1330" media="(prefers-color-scheme: dark)">
 {{end}}<link rel="icon" type="image/svg+xml" href="/assets/favicon/favicon.svg">
 `
+
+// nextStep is the button a refusal offers. Href is one of this broker's own paths, never a value from
+// the request.
+type nextStep struct{ Href, Label string }
+
+// refusalHTML is a refusal and its next step, on every account page.
+const refusalHTML = `<div class="refusal" role="alert"><p>{{.Refusal}}</p><div class="actions"><a class="btn btn-primary" href="{{.Next.Href}}">{{.Next.Label}}</a></div></div>`
+
+// refusalPage is the page for a request refused before its own page could be drawn.
+type refusalPage struct {
+	pageFrame
+	Heading, Refusal string
+	Next             nextStep
+}
+
+var refusalTemplate = template.Must(template.New("refusal").Parse(pageOpenHTML + `<title>{{.Heading}} · Maku</title><link rel="stylesheet" href="/link/chat.css"></head>
+<body>` + linkHeaderHTML + `<main id="main">
+<h1>{{.Heading}}</h1>
+` + refusalHTML + `
+</main></body></html>
+`))
+
+// toRooms is the step for a refusal the page itself cannot help with.
+var toRooms = nextStep{"/", "Open the rooms"}
+
+// refusalWords are what a refusal says and offers, by the plain text a check answered with. A text
+// that is not here gets its status's words. An empty Href is the page the reader was on.
+var refusalWords = map[string]struct {
+	words string
+	next  nextStep
+}{
+	"Unauthorized":           {"You are signed out.", nextStep{"", "Sign in"}},
+	reasonUserInactive:       {"Your account is no longer active. Ask an admin of your install.", toRooms},
+	"not in an agents group": {"Your account is in no group that may use Maku. Ask an admin of your install to add you.", toRooms},
+	webSessionRequired:       {"Only the web UI may link an account, and this request did not come from it. Nothing was changed.", toRooms},
+	reasonAccessUnverified:   {"Maku could not check your GitHub account just now. Nothing was changed.", nextStep{"", "Try again"}},
+	githubLinkUnconfigured:   {"The GitHub link is not set up on this install. Ask the person who runs it.", toRooms},
+}
+
+func refusalFor(status int, text string) (string, nextStep) {
+	if w, ok := refusalWords[text]; ok {
+		return w.words, w.next
+	}
+	switch status {
+	case http.StatusTooManyRequests:
+		return "Too many attempts. Nothing was linked. Wait a minute first.", nextStep{"", "Start again"}
+	case http.StatusNotFound:
+		return "This install links no chat of that name.", toRooms
+	case http.StatusBadRequest, http.StatusForbidden:
+		return "Maku did not accept this request. Nothing was changed.", nextStep{"", "Start again"}
+	default:
+		return "Maku could not do that just now. Wait a minute first.", nextStep{"", "Try again"}
+	}
+}
+
+// fullRefusals turns a plain-text refusal of h into a whole page: the same status and headers, words a
+// reader understands and one button for the next step. The checks stay as they are and know nothing of
+// it. base is the page's own path.
+func (s *Server) fullRefusals(h http.Handler, heading string, base func(*http.Request) string) http.Handler {
+	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+		held := &heldRefusal{ResponseWriter: w}
+		h.ServeHTTP(held, r)
+		if held.status == 0 {
+			return
+		}
+		page := refusalPage{pageFrame: s.pageFrame(r), Heading: heading}
+		page.Refusal, page.Next = refusalFor(held.status, strings.TrimSpace(held.text.String()))
+		page.Next.Href = cmp.Or(page.Next.Href, base(r))
+		w.Header().Set("Content-Type", "text/html; charset=utf-8")
+		w.Header().Set("Cache-Control", "no-store")
+		w.WriteHeader(held.status)
+		if err := refusalTemplate.Execute(w, page); err != nil {
+			s.log().Warn("refusal page", "err", err)
+		}
+	})
+}
+
+// heldRefusal passes every answer through but a plain-text error (http.Error's), which it holds: its
+// status and its text.
+type heldRefusal struct {
+	http.ResponseWriter
+	status int
+	text   bytes.Buffer
+}
+
+func (h *heldRefusal) WriteHeader(status int) {
+	if status >= http.StatusBadRequest && strings.HasPrefix(h.Header().Get("Content-Type"), "text/plain") {
+		h.status = status
+		return
+	}
+	h.ResponseWriter.WriteHeader(status)
+}
+
+func (h *heldRefusal) Write(b []byte) (int, error) {
+	if h.status != 0 {
+		return h.text.Write(b)
+	}
+	return h.ResponseWriter.Write(b)
+}
+
+// Unwrap lets http.ResponseController reach the connection.
+func (h *heldRefusal) Unwrap() http.ResponseWriter { return h.ResponseWriter }
diff --git a/internal/humanapi/chatlink.go b/internal/humanapi/chatlink.go
index 4978f638..30e295b0 100644
--- a/internal/humanapi/chatlink.go
+++ b/internal/humanapi/chatlink.go
@@ -284,6 +284,7 @@ func (s *Server) unlinkChat(ctx context.Context, p authn.Principal, tool string,
 type linkPage struct {
 	pageFrame
 	Notice, Refusal string
+	Next            nextStep // what to do about the refusal
 	Confirm         *linkConfirm
 	Links           []store.ChatLink
 	Login           string
@@ -310,7 +311,7 @@ var linkTemplate = template.Must(template.New("link").Parse(pageOpenHTML + `<tit
 <body>` + linkHeaderHTML + `<main id="main">
 <h1>Link {{.Label}} to your account</h1>
 {{if .Notice}}<p class="notice" role="status">{{.Notice}}</p>{{end}}
-{{if .Refusal}}<p class="refusal" role="alert">{{.Refusal}}</p>{{end}}
+{{if .Refusal}}` + refusalHTML + `{{end}}
 {{with .Confirm}}
 <section class="confirm card" aria-labelledby="confirm-heading">
 <h2 id="confirm-heading">Confirm this link</h2>
@@ -407,6 +408,7 @@ code{background:var(--raised);padding:2px 6px;border-radius:6px}
 .notice,.refusal{border:1px solid var(--border);border-radius:12px;padding:12px 16px;margin:0 0 24px;font:500 16px/26px var(--font-sans)}
 .notice{border-color:var(--success);background:color-mix(in srgb,var(--success) 5%,var(--card));color:var(--success)}
 .refusal{border-color:var(--danger);background:color-mix(in srgb,var(--danger) 5%,var(--card));color:var(--danger)}
+.refusal .actions{margin-top:12px}
 .card{background:var(--card);border:1px solid var(--border);border-radius:16px;padding:24px;margin:0 0 24px}
 .warn{border:1px solid var(--warn-border);border-radius:8px;padding:12px 16px;margin:16px 0;background:color-mix(in srgb,var(--warn-border) 12%,var(--card));color:var(--warn-fg);font:400 14px/20px var(--font-sans)}
 .warn code{background:color-mix(in srgb,var(--warn-border) 18%,transparent);color:inherit}
@@ -447,10 +449,13 @@ summary.btn::-webkit-details-marker{display:none}
 // slackLinkRoutes adds /link/chat/{provider}'s routes and the /link/slack alias of
 // /link/chat/slack.
 func (s *Server) slackLinkRoutes(mux *http.ServeMux) {
+	page := func(h http.HandlerFunc) http.Handler {
+		return withCSP(sameOriginReferrer(s.fullRefusals(h, "Link your chat account", chatLinkBase)))
+	}
 	for _, base := range []string{"/link/chat/{provider}", "/link/slack"} {
-		mux.Handle("GET "+base, withCSP(sameOriginReferrer(http.HandlerFunc(s.linkGet))))
-		mux.Handle("POST "+base, withCSP(sameOriginReferrer(http.HandlerFunc(s.linkConfirm))))
-		mux.Handle("POST "+base+"/unlink", withCSP(sameOriginReferrer(http.HandlerFunc(s.linkUnlink))))
+		mux.Handle("GET "+base, page(s.linkGet))
+		mux.Handle("POST "+base, page(s.linkConfirm))
+		mux.Handle("POST "+base+"/unlink", page(s.linkUnlink))
 	}
 	css := withCSP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
 		w.Header().Set("Content-Type", "text/css; charset=utf-8")
@@ -474,6 +479,19 @@ func (s *Server) linkProvider(w http.ResponseWriter, r *http.Request) (provider,
 	return provider, "/link/chat/" + provider, true
 }
 
+// chatLinkBase is the path of the link page r is on, for a provider this broker knows; "/" for any
+// other, so no part of an unknown path is repeated.
+func chatLinkBase(r *http.Request) string {
+	switch p := r.PathValue("provider"); {
+	case p == "":
+		return "/link/slack"
+	case sponsored.IsChatProvider(p):
+		return "/link/chat/" + p
+	default:
+		return "/"
+	}
+}
+
 // page is a linkPage for provider with its labels set.
 func newLinkPage(provider, base string, p linkPage) linkPage {
 	p.Provider, p.Label, p.Base = provider, providerLabel(provider), base
@@ -487,6 +505,9 @@ func (s *Server) linkHuman(w http.ResponseWriter, r *http.Request) (authn.Princi
 	return s.webHuman(w, r, func(ctx context.Context) { s.linkCounted(ctx, linkNotWeb) })
 }
 
+// webSessionRequired refuses a principal that is not the web UI's session.
+const webSessionRequired = "the rooms web UI's session is required"
+
 // webHuman is the signed-in human behind a request only a web UI session may make, or the refusal
 // written; notWeb counts a principal that is not one.
 func (s *Server) webHuman(w http.ResponseWriter, r *http.Request, notWeb func(context.Context)) (authn.Principal, bool) {
@@ -496,7 +517,7 @@ func (s *Server) webHuman(w http.ResponseWriter, r *http.Request, notWeb func(co
 	}
 	if p.Kind != envelope.ActorHuman || p.Sub == "" || s.WebClient == nil || p.ClientID == "" || p.ClientID != s.WebClient() {
 		notWeb(r.Context())
-		http.Error(w, "the rooms web UI's session is required", http.StatusForbidden)
+		http.Error(w, webSessionRequired, http.StatusForbidden)
 		return p, false
 	}
 	return p, true
@@ -544,6 +565,13 @@ func (s *Server) sameOrigin(w http.ResponseWriter, r *http.Request) bool {
 func (s *Server) renderLink(w http.ResponseWriter, r *http.Request, p authn.Principal, provider, base string, page linkPage) {
 	page = newLinkPage(provider, base, page)
 	page.pageFrame = s.pageFrame(r)
+	switch page.Refusal {
+	case "":
+	case refusalNoGitHubLink:
+		page.Next = nextStep{GitHubLinkPath, "Link GitHub"}
+	default:
+		page.Next = nextStep{base, "See your " + page.Label + " links"}
+	}
 	links, err := s.SlackLink.Store.ChatLinksOf(r.Context(), p.Sub)
 	if err != nil {
 		s.log().Warn("slack links unreadable", "err", err)
@@ -617,7 +645,7 @@ func (s *Server) linkCode(w http.ResponseWriter, r *http.Request, p authn.Princi
 }
 
 // refusalNoGitHubLink sends a human with no GitHub account link to /link/github (v4 D8).
-const refusalNoGitHubLink = "Your account has no GitHub link: link your GitHub account on /link/github, then open this link again."
+const refusalNoGitHubLink = "Your account has no GitHub link: link your GitHub account, then open this link again."
 
 const refusalCodeInvalid = "This link expired or was already used: mention @factory link in chat for a new one."
 
diff --git a/internal/humanapi/githublink.go b/internal/humanapi/githublink.go
index 150815e8..349826d7 100644
--- a/internal/humanapi/githublink.go
+++ b/internal/humanapi/githublink.go
@@ -131,6 +131,7 @@ func (s *Server) ghCounted(ctx context.Context, outcome string) {
 type githubPage struct {
 	pageFrame
 	Notice, Refusal string
+	Next            nextStep // what to do about the refusal
 	Confirm         *githubConfirm
 	Link            *store.GitHubLink
 	SignedIn        bool
@@ -147,7 +148,7 @@ var githubTemplate = template.Must(template.New("github").Parse(pageOpenHTML + `
 <body>` + linkHeaderHTML + `<main id="main">
 <h1>Link your GitHub account</h1>
 {{if .Notice}}<p class="notice" role="status">{{.Notice}}</p>{{end}}
-{{if .Refusal}}<p class="refusal" role="alert">{{.Refusal}}</p>{{end}}
+{{if .Refusal}}` + refusalHTML + `{{end}}
 {{with .Confirm}}
 <section class="confirm card" aria-labelledby="confirm-heading">
 <h2 id="confirm-heading">Confirm this link</h2>
@@ -188,7 +189,7 @@ func (s *Server) githubHeaders(h http.Handler) http.Handler {
 		w.Header().Set("Content-Security-Policy", s.githubCSP())
 		w.Header().Set("Referrer-Policy", "same-origin") // a form POST then carries the real Origin
 		w.Header().Set("Cache-Control", "no-store")      // a state rides the page and the URL
-		h.ServeHTTP(w, r)
+		s.fullRefusals(h, "Link your GitHub account", func(*http.Request) string { return GitHubLinkPath }).ServeHTTP(w, r)
 	})
 }
 
@@ -223,6 +224,9 @@ func (s *Server) ghSameOrigin(w http.ResponseWriter, r *http.Request) bool {
 
 func (s *Server) renderGitHub(w http.ResponseWriter, r *http.Request, sub string, page githubPage) {
 	page.pageFrame = s.pageFrame(r)
+	if page.Refusal != "" {
+		page.Next = nextStep{GitHubLinkPath, "Start again"}
+	}
 	if sub != "" {
 		l, found, err := s.GitHubLink.Store.GitHubLinkOf(r.Context(), sub)
 		if err != nil {
@@ -282,7 +286,7 @@ func (s *Server) githubStart(w http.ResponseWriter, r *http.Request) {
 	if err != nil {
 		s.log().Warn("github link client unreadable", "err", err)
 		s.ghCounted(ctx, ghError)
-		http.Error(w, "unavailable: the GitHub link is not configured", http.StatusServiceUnavailable)
+		http.Error(w, githubLinkUnconfigured, http.StatusServiceUnavailable)
 		return
 	}
 	state, err := s.random()
@@ -319,10 +323,13 @@ func nonceMatches(r *http.Request, st store.GitHubState) (string, bool) {
 	return c.Value, subtle.ConstantTimeCompare(sha(c.Value), st.NonceSHA256) == 1
 }
 
+// githubLinkUnconfigured refuses a start whose OAuth client cannot be read.
+const githubLinkUnconfigured = "unavailable: the GitHub link is not configured"
+
 const (
-	refusalStateInvalid = "This GitHub link expired or was already used: start again from /link/github."
-	refusalCookie       = "This GitHub link was not started in this browser: start again from /link/github, in the browser you sign in to the rooms with."
-	refusalGitHub       = "GitHub did not complete the link: start again from /link/github."
+	refusalStateInvalid = "This GitHub link expired or was already used."
+	refusalCookie       = "This GitHub link was not started in this browser. Start again in the browser you sign in to the rooms with."
+	refusalGitHub       = "GitHub did not complete the link."
 )
 
 // githubCallback is GET /link/github/callback, the one route of the flow without a session. It
````

- [ ] **Step 4: Build, and run the tests again**

```bash
go test ./internal/humanapi/ -count=1
```

Expected:

```text
ok github.com/Smana/maku/internal/humanapi
```

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi/accountpage.go internal/humanapi/accountpage_test.go internal/humanapi/chatlink.go internal/humanapi/chatlink_test.go internal/humanapi/githublink.go
git commit -m "feat(humanapi): answer every account-link refusal with a page and its next step"
```

### Task 25: A reload repeats no post

**Requirement:** S19. The page answered the post itself, so a reload sent it again.

The page words the code from the stored link. For GitHub, a code that disagrees with the stored link says nothing. Slack's notice no longer names the login: it says "your GitHub account", so the page needs no second GitHub read.

**Files:**

- Modify: `internal/humanapi/accountpage.go`
- Test: `internal/humanapi/accountpage_test.go`
- Modify: `internal/humanapi/chatlink.go`
- Test: `internal/humanapi/chatlink_test.go`
- Modify: `internal/humanapi/githublink.go`
- Test: `internal/humanapi/githublink_test.go`
- Modify: `website/content/docs/reference/api.md`

**Interfaces:**

- Consumes: `refusalHTML` (Task 24).
- Produces: `accountpage.go` `seeDone(w, r, page, done)`: 303 to a fixed path with `?done=` and one of four codes.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/humanapi/accountpage_test.go b/internal/humanapi/accountpage_test.go
index 1772cb75..ee8a9e68 100644
--- a/internal/humanapi/accountpage_test.go
+++ b/internal/humanapi/accountpage_test.go
@@ -167,3 +167,69 @@ func TestChatLinkRefusalsAreFullPages(t *testing.T) {
 		})
 	}
 }
+
+// A post that changed a link answers 303 to the broker's own page, so a reload repeats nothing. What
+// the page then says comes from the stored link and a closed list of codes, never from the address.
+func TestAccountPostsRedirectToTheirOwnPage(t *testing.T) {
+	e, _, gh, _, _ := ghEnv(t)
+	get := func(path string) string {
+		_, page, _ := ghReq(t, e, http.MethodGet, path, header("dana"), nil)
+		return page
+	}
+	post := func(path, cookie string, form url.Values, want string) {
+		t.Helper()
+		status, page, h := ghPost(t, e, path, "dana", cookie, form)
+		if status != http.StatusSeeOther || h.Get("Location") != want {
+			t.Fatalf("%s: %d to %q, want 303 to %q\n%s", path, status, h.Get("Location"), want, page)
+		}
+	}
+	link := func(id int64, want string) {
+		t.Helper()
+		f := ghStart(t, e, "dana")
+		ghCallback(t, e, gh.authorize(f.challenge, id), f.state, f.cookie)
+		// Nothing the request holds chooses where the answer goes.
+		post("/link/github/confirm?next=https://evil.example.test", f.cookie, url.Values{"state": {f.state}, "next": {"//evil.example.test"}}, want)
+	}
+	const linked, unlinked = "Linked: rooms and the factory now know you as @gh.", "Unlinked: rooms and the factory no longer know you on GitHub."
+	link(4242, "/link/github?done=linked")
+	if page := get("/link/github?done=linked"); !strings.Contains(page, linked) {
+		t.Fatalf("linked:\n%s", page)
+	}
+	link(7777, "/link/github?done=relinked")
+	if page := get("/link/github?done=relinked"); !strings.Contains(page, "Relinked: rooms and the factory now know you as @ghx.") {
+		t.Fatalf("relinked:\n%s", page)
+	}
+	// An address someone else made says nothing that is not so.
+	for _, q := range []string{"unlinked", "nothing", "<b>hi", "Linked"} {
+		if page := get("/link/github?" + url.Values{"done": {q}}.Encode()); strings.Contains(page, `class="notice"`) || strings.Contains(page, "b&gt;hi") {
+			t.Fatalf("done=%s on a linked account:\n%s", q, page)
+		}
+	}
+	post("/link/github/unlink", "", url.Values{}, "/link/github?done=unlinked")
+	if page := get("/link/github?done=unlinked"); !strings.Contains(page, unlinked) {
+		t.Fatalf("unlinked:\n%s", page)
+	}
+	if page := get("/link/github?done=linked"); strings.Contains(page, `class="notice"`) {
+		t.Fatalf("done=linked with no link:\n%s", page)
+	}
+	post("/link/github/unlink", "", url.Values{}, "/link/github?done=nothing")
+
+	links := newMemLinks()
+	e = setup(t, mcpOn, withSponsored(sponsoredP), chatLinkOn(links))
+	for _, base := range []string{"/link/slack", "/link/chat/slack"} {
+		code := mint(t, e, "U02DEF", "dana")
+		post(base, "", url.Values{"code": {code}}, base+"?done=linked")
+		if page := get(base + "?done=linked"); !strings.Contains(page, "Linked: Slack user @h-dana (U02DEF) now files tasks sponsored by your GitHub account") {
+			t.Fatalf("%s linked:\n%s", base, page)
+		}
+		user := url.Values{"workspace": {"T01ABC"}, "user": {"U02DEF"}}
+		post(base+"/unlink", "", user, base+"?done=unlinked")
+		if page := get(base + "?done=unlinked"); !strings.Contains(page, "Unlinked: that Slack user no longer files as you.") {
+			t.Fatalf("%s unlinked:\n%s", base, page)
+		}
+		post(base+"/unlink", "", user, base+"?done=nothing")
+		if page := get(base + "?done=linked"); strings.Contains(page, `class="notice"`) {
+			t.Fatalf("%s done=linked with no link:\n%s", base, page)
+		}
+	}
+}
diff --git a/internal/humanapi/chatlink_test.go b/internal/humanapi/chatlink_test.go
index 7ebd0e0a..4e52f2d2 100644
--- a/internal/humanapi/chatlink_test.go
+++ b/internal/humanapi/chatlink_test.go
@@ -220,7 +220,7 @@ func TestSlackLinkConfirmAndUnlink(t *testing.T) {
 	}
 	h := header("dana", "Origin", linkOrigin+":443") // a default port is the same origin
 	status, page = linkReq(t, e, http.MethodPost, "/link/slack", h, form)
-	if status != http.StatusOK || !strings.Contains(page, "Linked: Slack user @h-dana&lt;b&gt; (U02DEF) now files tasks sponsored by @dana") ||
+	if status != http.StatusOK || !strings.Contains(page, "Linked: Slack user @h-dana&lt;b&gt; (U02DEF) now files tasks sponsored by your GitHub account") ||
 		links.linkedTo("T01ABC", "U02DEF") != "dana" {
 		t.Fatalf("confirm: %d %q\n%s", status, links.linkedTo("T01ABC", "U02DEF"), page)
 	}
diff --git a/internal/humanapi/githublink_test.go b/internal/humanapi/githublink_test.go
index a810e609..df5e9d99 100644
--- a/internal/humanapi/githublink_test.go
+++ b/internal/humanapi/githublink_test.go
@@ -258,6 +258,16 @@ func ghPost(t *testing.T, e env, path, user, cookie string, form url.Values) (in
 	return ghReq(t, e, http.MethodPost, path, h, form)
 }
 
+// ghDone is ghPost for a post that changes the link: the page its 303 leads to, as a browser reads it.
+func ghDone(t *testing.T, e env, path, user, cookie string, form url.Values) (int, string, http.Header) {
+	t.Helper()
+	status, page, h := ghPost(t, e, path, user, cookie, form)
+	if status != http.StatusSeeOther {
+		t.Fatalf("%s: %d, want 303\n%s", path, status, page)
+	}
+	return ghReq(t, e, http.MethodGet, h.Get("Location"), header(user), nil)
+}
+
 // started is a started flow: the state and challenge GitHub was sent, the browser's cookie.
 type started struct{ state, challenge, cookie string }
 
@@ -330,7 +340,7 @@ func TestGitHubLinkFlow(t *testing.T) {
 	if _, ok := m.linked("dana"); ok {
 		t.Fatal("the callback linked")
 	}
-	status, page, _ = ghPost(t, e, "/link/github/confirm", "dana", f.cookie, url.Values{"state": {f.state}})
+	status, page, _ = ghDone(t, e, "/link/github/confirm", "dana", f.cookie, url.Values{"state": {f.state}})
 	if l, ok := m.linked("dana"); status != http.StatusOK || !ok || l.GitHubID != 4242 || !strings.Contains(page, "Linked: rooms and the factory now know you as @gh.") ||
 		!strings.Contains(page, "Linked to @gh (id 4242)") {
 		t.Fatalf("confirm: %d %+v\n%s", status, l, page)
@@ -345,7 +355,7 @@ func TestGitHubLinkFlow(t *testing.T) {
 	// A second flow relinks.
 	f2 := ghStart(t, e, "dana")
 	ghCallback(t, e, gh.authorize(f2.challenge, 7777), f2.state, f2.cookie)
-	if _, page, _ := ghPost(t, e, "/link/github/confirm", "dana", f2.cookie, url.Values{"state": {f2.state}}); !strings.Contains(page, "Relinked") {
+	if _, page, _ := ghDone(t, e, "/link/github/confirm", "dana", f2.cookie, url.Values{"state": {f2.state}}); !strings.Contains(page, "Relinked") {
 		t.Fatalf("relink:\n%s", page)
 	}
 	if got := strings.Join(m.events, ","); got != "dana:linked,dana:relinked" {
@@ -447,7 +457,7 @@ func TestGitHubUnlinkAndAdminUnlink(t *testing.T) {
 		ghCallback(t, e, gh.authorize(f.challenge, int64(100+i)), f.state, f.cookie)
 		ghPost(t, e, "/link/github/confirm", who, f.cookie, url.Values{"state": {f.state}})
 	}
-	if _, page, _ := ghPost(t, e, "/link/github/unlink", "dana", "", url.Values{}); !strings.Contains(page, "Unlinked") {
+	if _, page, _ := ghDone(t, e, "/link/github/unlink", "dana", "", url.Values{}); !strings.Contains(page, "Unlinked") {
 		t.Fatalf("unlink:\n%s", page)
 	}
 	del := func(h http.Header) (int, string) {
@@ -543,7 +553,7 @@ func TestGitHubLinkPageMarkupAndTwoStepUnlink(t *testing.T) {
 	}
 
 	// Linked view: open existing link section with zero-JS two-step Unlink disclosure.
-	status, linkedPage, _ := ghPost(t, e, "/link/github/confirm", "dana", f.cookie, url.Values{"state": {f.state}})
+	status, linkedPage, _ := ghDone(t, e, "/link/github/confirm", "dana", f.cookie, url.Values{"state": {f.state}})
 	if status != http.StatusOK {
 		t.Fatalf("confirm: %d", status)
 	}
````

- [ ] **Step 2: Run them and see them fail**

```bash
go test ./internal/humanapi/ -count=1
```

Expected:

```text
--- FAIL: TestAccountPostsRedirectToTheirOwnPage
--- FAIL: TestSlackLinkConfirmAndUnlink
--- FAIL: TestGitHubLinkFlow
--- FAIL: TestGitHubUnlinkAndAdminUnlink
--- FAIL: TestGitHubLinkPageMarkupAndTwoStepUnlink
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/internal/humanapi/accountpage.go b/internal/humanapi/accountpage.go
index 09ed35e7..793fbd07 100644
--- a/internal/humanapi/accountpage.go
+++ b/internal/humanapi/accountpage.go
@@ -67,6 +67,23 @@ const pageOpenHTML = `<!doctype html>
 {{end}}<link rel="icon" type="image/svg+xml" href="/assets/favicon/favicon.svg">
 `
 
+// The codes a finished post leaves in its page's address, ?done=: a closed list. The page words them
+// from the stored link; any other value says nothing.
+const (
+	doneLinked   = "linked"
+	doneRelinked = "relinked"
+	doneUnlinked = "unlinked"
+	doneNothing  = "nothing"
+)
+
+// seeDone answers a finished post with a 303 to page, so a reload repeats the page and not the post.
+// page is one of this broker's own paths and done one of the codes above, never a value from the
+// request.
+func seeDone(w http.ResponseWriter, r *http.Request, page, done string) {
+	w.Header().Set("Cache-Control", "no-store")
+	http.Redirect(w, r, page+"?done="+done, http.StatusSeeOther)
+}
+
 // nextStep is the button a refusal offers. Href is one of this broker's own paths, never a value from
 // the request.
 type nextStep struct{ Href, Label string }
diff --git a/internal/humanapi/chatlink.go b/internal/humanapi/chatlink.go
index 30e295b0..5c942d68 100644
--- a/internal/humanapi/chatlink.go
+++ b/internal/humanapi/chatlink.go
@@ -14,6 +14,7 @@ import (
 	"net/http"
 	"net/url"
 	"regexp"
+	"slices"
 	"strings"
 	"time"
 	"unicode"
@@ -290,6 +291,27 @@ type linkPage struct {
 	Login           string
 	Provider, Label string // the provider and how the page names it
 	Base            string // the page's own path, where its forms post
+	done            string // the address's ?done=, worded by chatNotice
+}
+
+// chatNotice is what done says about an account's links to a provider named label. A link is the
+// newest one stored; with none, "linked" says nothing.
+func chatNotice(done, label string, links []store.ChatLink) string {
+	switch {
+	case done == doneLinked && len(links) > 0:
+		l := slices.MaxFunc(links, func(a, b store.ChatLink) int { return a.LinkedAt.Compare(b.LinkedAt) })
+		who := l.User
+		if l.Handle != "" {
+			who = "@" + l.Handle + " (" + l.User + ")"
+		}
+		return "Linked: " + label + " user " + who + " now files tasks sponsored by your GitHub account, on the repositories it maintains."
+	case done == doneUnlinked:
+		return "Unlinked: that " + label + " user no longer files as you."
+	case done == doneNothing:
+		return "Nothing to unlink: that " + label + " user is not linked to your account."
+	default:
+		return ""
+	}
 }
 
 type linkConfirm struct {
@@ -583,6 +605,7 @@ func (s *Server) renderLink(w http.ResponseWriter, r *http.Request, p authn.Prin
 			page.Links = append(page.Links, l)
 		}
 	}
+	page.Notice = chatNotice(page.done, page.Label, page.Links)
 	w.Header().Set("Content-Type", "text/html; charset=utf-8")
 	w.Header().Set("Cache-Control", "no-store") // a code rides the URL and the form
 	if err := linkTemplate.Execute(w, page); err != nil {
@@ -659,7 +682,7 @@ func (s *Server) linkGet(w http.ResponseWriter, r *http.Request) {
 	if !ok {
 		return
 	}
-	page := linkPage{}
+	page := linkPage{done: r.URL.Query().Get("done")}
 	if code := r.URL.Query().Get("code"); code != "" {
 		c, login, refusal, ok := s.linkCode(w, r, p, provider, code)
 		if !ok {
@@ -695,7 +718,7 @@ func (s *Server) linkConfirm(w http.ResponseWriter, r *http.Request) {
 	}
 	ctx := r.Context()
 	code := r.PostForm.Get("code")
-	_, login, refusal, ok := s.linkCode(w, r, p, provider, code)
+	_, _, refusal, ok := s.linkCode(w, r, p, provider, code)
 	if !ok {
 		return
 	}
@@ -703,7 +726,7 @@ func (s *Server) linkConfirm(w http.ResponseWriter, r *http.Request) {
 		s.renderLink(w, r, p, provider, base, linkPage{Refusal: refusal})
 		return
 	}
-	c, err := s.SlackLink.Store.LinkChat(ctx, codeSHA256(code), provider, s.SlackLink.workspace(provider), p.Sub, s.now())
+	_, err := s.SlackLink.Store.LinkChat(ctx, codeSHA256(code), provider, s.SlackLink.workspace(provider), p.Sub, s.now())
 	switch {
 	case errors.Is(err, store.ErrCodeInvalid): // used by a racing confirm
 		s.linkCounted(ctx, linkCodeInvalid)
@@ -724,12 +747,7 @@ func (s *Server) linkConfirm(w http.ResponseWriter, r *http.Request) {
 		return
 	}
 	s.linkCounted(ctx, linkLinked)
-	who := c.User
-	if c.Handle != "" {
-		who = "@" + c.Handle + " (" + c.User + ")"
-	}
-	s.renderLink(w, r, p, provider, base, linkPage{Notice: "Linked: " + providerLabel(provider) + " user " + who + " now files tasks sponsored by @" + login +
-		", on the repositories @" + login + " maintains."})
+	seeDone(w, r, base, doneLinked)
 }
 
 // linkUnlink is POST /link/slack/unlink: one of p's own links goes.
@@ -757,10 +775,10 @@ func (s *Server) linkUnlink(w http.ResponseWriter, r *http.Request) {
 		http.Error(w, "unavailable: try again", http.StatusServiceUnavailable)
 		return
 	}
-	page := linkPage{Notice: "Nothing to unlink: that " + providerLabel(provider) + " user is not linked to your account."}
+	done := doneNothing
 	if gone {
 		s.linkCounted(r.Context(), linkUnlinked)
-		page.Notice = "Unlinked: " + providerLabel(provider) + " user " + user + " no longer files as you."
+		done = doneUnlinked
 	}
-	s.renderLink(w, r, p, provider, base, page)
+	seeDone(w, r, base, done)
 }
diff --git a/internal/humanapi/githublink.go b/internal/humanapi/githublink.go
index 349826d7..31f22db9 100644
--- a/internal/humanapi/githublink.go
+++ b/internal/humanapi/githublink.go
@@ -135,6 +135,24 @@ type githubPage struct {
 	Confirm         *githubConfirm
 	Link            *store.GitHubLink
 	SignedIn        bool
+	done            string // the address's ?done=, worded by githubNotice
+}
+
+// githubNotice is what done says about an account whose stored link is l: nothing when the two
+// disagree, so an address cannot claim a link that is not there.
+func githubNotice(done string, l *store.GitHubLink) string {
+	switch {
+	case done == doneLinked && l != nil:
+		return "Linked: rooms and the factory now know you as @" + l.Login + "."
+	case done == doneRelinked && l != nil:
+		return "Relinked: rooms and the factory now know you as @" + l.Login + "."
+	case done == doneUnlinked && l == nil:
+		return "Unlinked: rooms and the factory no longer know you on GitHub."
+	case done == doneNothing && l == nil:
+		return "Nothing to unlink: your account has no GitHub link."
+	default:
+		return ""
+	}
 }
 
 type githubConfirm struct {
@@ -239,6 +257,7 @@ func (s *Server) renderGitHub(w http.ResponseWriter, r *http.Request, sub string
 		if found {
 			page.Link = &l
 		}
+		page.Notice = githubNotice(page.done, page.Link)
 	}
 	w.Header().Set("Content-Type", "text/html; charset=utf-8")
 	if err := githubTemplate.Execute(w, page); err != nil {
@@ -252,7 +271,7 @@ func (s *Server) githubGet(w http.ResponseWriter, r *http.Request) {
 	if !ok {
 		return
 	}
-	s.renderGitHub(w, r, p.Sub, githubPage{})
+	s.renderGitHub(w, r, p.Sub, githubPage{done: r.URL.Query().Get("done")})
 }
 
 func (s *Server) random() (string, error) {
@@ -474,12 +493,12 @@ func (s *Server) githubConfirm(w http.ResponseWriter, r *http.Request) {
 	}
 	http.SetCookie(w, &http.Cookie{Name: githubCookie, Value: "", Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
 	s.githubChanged(p.Sub)
-	outcome, notice := ghLinked, "Linked: rooms and the factory now know you as @"+st.Login+"."
+	outcome, done := ghLinked, doneLinked
 	if act == store.GitHubRelinked {
-		outcome, notice = ghRelinked, "Relinked: rooms and the factory now know you as @"+st.Login+"."
+		outcome, done = ghRelinked, doneRelinked
 	}
 	s.ghCounted(ctx, outcome)
-	s.renderGitHub(w, r, p.Sub, githubPage{Notice: notice})
+	seeDone(w, r, GitHubLinkPath, done)
 }
 
 func (s *Server) githubChanged(sub string) {
@@ -504,13 +523,13 @@ func (s *Server) githubUnlink(w http.ResponseWriter, r *http.Request) {
 		http.Error(w, "unavailable: try again", http.StatusServiceUnavailable)
 		return
 	}
-	page := githubPage{Notice: "Nothing to unlink: your account has no GitHub link."}
+	done := doneNothing
 	if gone {
 		s.githubChanged(p.Sub)
 		s.ghCounted(r.Context(), ghUnlinked)
-		page.Notice = "Unlinked: rooms and the factory no longer know you on GitHub."
+		done = doneUnlinked
 	}
-	s.renderGitHub(w, r, p.Sub, page)
+	seeDone(w, r, GitHubLinkPath, done)
 }
 
 // githubAdminUnlink is DELETE /api/links/github/{sub}: an admin's web session removes another
diff --git a/website/content/docs/reference/api.md b/website/content/docs/reference/api.md
index d5f3ae04..5ffe6b93 100644
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -574,10 +574,10 @@ Errors before a WebSocket upgrade are plain-text HTTP errors.
 | `POST /api/chat/tasks` | Files a confirmed `handoff` plan (`confirm:task`) from the broker's stored plan and binds its room threads; required on `transport: events` ([`/api/chat/tasks`](#post-apichattasks)) |
 | `POST /api/chat/decisions`, `/stops`, `/retries`, `/answers` | Proof-verified `forge.push` approval decisions (`decide:approve`/`deny`; fail closed on `socket` unless `allowUnsignedDecisions: true`), stops, retries (`confirm:retry`, `confirm:retry_deeper`) and scoper question answers ([`/api/chat/decisions`, `/stops`, `/retries` and `/answers`](#post-apichatdecisions-stops-retries-and-answers)) |
 | `POST /api/chat/plans`, `/splits`, `/steers`, `/amends` | Conversational loop routes for `plan_review`, `split_proposed`, queued next-run `steer` notes and `task_amended` spec amendments ([`/api/chat/plans`, `/splits`, `/steers` and `/amends`](#post-apichatplans-splits-steers-and-amends)) |
-| `GET` / `POST /link/chat/{provider}`, `POST /link/chat/{provider}/unlink` | Self-serve OIDC browser linking page (with `/link/slack` preserved as an alias for `provider = "slack"`), web UI session and same-origin POST only |
+| `GET` / `POST /link/chat/{provider}`, `POST /link/chat/{provider}/unlink` | Self-serve OIDC browser linking page (with `/link/slack` preserved as an alias for `provider = "slack"`), web UI session and same-origin POST only. A post that changed a link answers `303` to the page; a refusal is a page, with its status |
 | `POST /api/slack/decisions` | **Legacy (one-release window, removed in the next minor):** served only when `human.slackDecide` is set (never on a native `human.chat` config, where `/api/slack/*` returns `404`). Unproofed `{team, user, channel, messageTS, approvalId, branch, decision}` → `{"result": "<code>"}` for the previous release's `maku-slack` ([legacy `/api/slack/decisions`](#post-apislackdecisions)) |
 | `POST /api/slack/stops`, `POST /api/slack/retries`, `POST /api/slack/answers` | **Legacy (one-release window, removed in the next minor):** served only when `human.slackStop` / `human.slackRetry` / `human.slackAnswer` is set (never on a native `human.chat` config). Unproofed stop, retry and answer routes for the previous release's `maku-slack` ([legacy `/api/slack/stops`, `/retries` and `/answers`](#post-apislackstops-post-apislackretries-and-post-apislackanswers)) |
-| `GET /link/github`, `POST /link/github/{start,confirm,unlink}`, `GET /link/github/callback` | The [GitHub account link]({{< relref "/docs/install/github-link.md" >}}), when `human.githubLink`; else `404`. The page and its POSTs take the web UI's session and the broker's own `Origin`; the callback takes no session (the front door lets `GET=^/link/github/callback$` through) and links nothing |
+| `GET /link/github`, `POST /link/github/{start,confirm,unlink}`, `GET /link/github/callback` | The [GitHub account link]({{< relref "/docs/install/github-link.md" >}}), when `human.githubLink`; else `404`. The page and its POSTs take the web UI's session and the broker's own `Origin`; the callback takes no session (the front door lets `GET=^/link/github/callback$` through) and links nothing. A confirm or an unlink answers `303` to `/link/github`; a refusal is a page, with its status |
 | `DELETE /api/links/github/{sub}` | An admin's web session removes another account's GitHub link: `{"unlinked": bool}`; `403` for a member or a CLI bearer |
 | `GET /policies/approval-memory` (legacy `/settings/approval-memory`), `/api/approval-memory/…` | Approval memory (merge policy stage 5), when `human.approvalMemory`; else `404`. `GET grants?repository=&class=&status=&q=` lists the grants of the repositories the caller may read (an admin reads all), `unverified` when an access check failed; `GET grants/{id}` adds its audit and the conditions that stay outside it; `GET export?repository=` is the same list as YAML. `POST preview` and `POST grants` take `{repository, class, caughtFiles (exact paths) or files (patterns), diffShape?, policyHash, pullRequest, lifetimeDays?}` ("merge and create rule", GitHub write on the repository): the preview saves nothing and answers the exact predicate, the future pull requests it would match, what stays outside it, its expiry, its revoke path and what "merge once" does instead; the create saves it and answers the same with the grant; `POST grants/{id}/{revoke,renew,reconfirm}` `{version?, reason?, lifetimeDays?}` moves one: revoking takes write or an admin, the others write, and a reconfirmation rebinds to the policy its suspension was found under. Writes take the web UI's session from the broker's own `Origin` (`web_only`, `cross_origin`), a body of 16 KiB at most; `409 grant_state` for a move its status refuses |
 | `POST /api/rooms` | `{"dataClass": "public", "repository": "Smana/cloud-native-ref"}` → `201 {"id": "…"}`: a new room owned and driven by the caller, any agents member, on a `repository` they can read (room access). `400` for another data class, a missing or malformed repository, an unknown field or a principal the Room CRD would refuse, `404` for a repository the caller cannot read or the factory App cannot see (missing, or the App not installed), `409` when a Room of the generated id exists, `429` past the caller's action budget (10/s, burst 20, shared with acts), `500` when the Room is refused for any other reason, such as the broker lacking `create` on rooms (logged at WARN), `503` when the API server is unreachable, overloaded or times out, or `access_unverified` when the caller's access cannot be checked. The `SameSite=Strict` cookie and the `Origin` check stop a cross-site post |
````

- [ ] **Step 4: Build, and run the tests again**

```bash
go test ./internal/humanapi/ -count=1
```

Expected:

```text
ok github.com/Smana/maku/internal/humanapi
```

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi/accountpage.go internal/humanapi/accountpage_test.go internal/humanapi/chatlink.go internal/humanapi/chatlink_test.go internal/humanapi/githublink.go internal/humanapi/githublink_test.go website/content/docs/reference/api.md
git commit -m "feat(humanapi): redirect after an account link changes, so a reload is safe"
```

### Task 26: System says who you are

**Requirement:** S20. Nothing said which account you were signed in with.

The broker knows a principal and a GitHub login. It keeps no name or e-mail address, so an unlinked reader sees a short id. The route takes no parameter, so nobody can read another account.

**Files:**

- Test: `internal/humanapi/githublink_test.go`
- Create: `internal/humanapi/me.go`
- Create: `internal/humanapi/me_test.go`
- Modify: `internal/humanapi/server.go`
- Modify: `web/DESIGN.md`
- Modify: `web/src/settings.ts`
- Test: `web/test/settings.test.ts`
- Modify: `website/content/docs/reference/api.md`
- Modify: `website/content/docs/reference/web-ui-settings.md`

**Interfaces:**

- Consumes: `personNodes` (Task 4), `absoluteTime` (Task 1).
- Produces: `GET /api/me`: `{ principal, github: { state, login?, linkedAt? } }`, `state` one of `linked`, `none`, `off`, `unknown`.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/humanapi/githublink_test.go b/internal/humanapi/githublink_test.go
index df5e9d99..ffe463f4 100644
--- a/internal/humanapi/githublink_test.go
+++ b/internal/humanapi/githublink_test.go
@@ -28,6 +28,7 @@ type memGitHub struct {
 	states map[string]*store.GitHubState
 	links  map[string]store.GitHubLink
 	events []string
+	down   bool // GitHubLinkOf fails
 }
 
 func newMemGitHub() *memGitHub {
@@ -102,6 +103,9 @@ func (m *memGitHub) ConfirmGitHubLink(_ context.Context, st []byte, sub string,
 func (m *memGitHub) GitHubLinkOf(_ context.Context, sub string) (store.GitHubLink, bool, error) {
 	m.mu.Lock()
 	defer m.mu.Unlock()
+	if m.down {
+		return store.GitHubLink{}, false, errors.New("the store is down")
+	}
 	l, ok := m.links[sub]
 	return l, ok, nil
 }
diff --git a/internal/humanapi/me_test.go b/internal/humanapi/me_test.go
new file mode 100644
index 00000000..77af50e8
--- /dev/null
+++ b/internal/humanapi/me_test.go
@@ -0,0 +1,43 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"net/http"
+	"net/url"
+	"strings"
+	"testing"
+)
+
+// GET /api/me is the caller's own account and GitHub link, and nobody else's.
+func TestMeSaysWhoIsSignedInAndTheirGitHubLink(t *testing.T) {
+	e, m, gh, _, _ := ghEnv(t)
+	if code, body := get(t, e, "/api/me", header("dana")); code != http.StatusOK || strings.TrimSpace(body) != `{"principal":"human:dana","github":{"state":"none"}}` {
+		t.Fatalf("unlinked: %d %s", code, body)
+	}
+	f := ghStart(t, e, "dana")
+	ghCallback(t, e, gh.authorize(f.challenge, 4242), f.state, f.cookie)
+	ghPost(t, e, "/link/github/confirm", "dana", f.cookie, url.Values{"state": {f.state}})
+	if code, body := get(t, e, "/api/me", header("dana")); code != http.StatusOK ||
+		strings.TrimSpace(body) != `{"principal":"human:dana","github":{"state":"linked","login":"gh","linkedAt":"2026-11-13T12:00:00Z"}}` {
+		t.Fatalf("linked: %d %s", code, body)
+	}
+	if _, body := get(t, e, "/api/me?sub=dana", header("eve")); strings.Contains(body, "dana") || strings.Contains(body, "gh\"") {
+		t.Fatalf("eve reads dana's account: %s", body)
+	}
+	if code, _ := get(t, e, "/api/me", http.Header{}); code != http.StatusUnauthorized {
+		t.Fatalf("signed out: %d", code)
+	}
+	m.down = true
+	if code, body := get(t, e, "/api/me", header("dana")); code != http.StatusOK || !strings.Contains(body, `"github":{"state":"unknown"}`) {
+		t.Fatalf("an unreadable link: %d %s", code, body)
+	}
+}
+
+// Without the self-serve link there is no link to report, and none is claimed missing.
+func TestMeWithoutTheGitHubLink(t *testing.T) {
+	e := setup(t)
+	if code, body := get(t, e, "/api/me", header("dana")); code != http.StatusOK || strings.TrimSpace(body) != `{"principal":"human:dana","github":{"state":"off"}}` {
+		t.Fatalf("off: %d %s", code, body)
+	}
+}
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
index 6fbc152d..01e99054 100644
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -373,6 +373,23 @@ describe("the system, index and evidence pages", () => {
     expect([...legacy.querySelectorAll("section.settings-accounts a")].map((a) => a.getAttribute("href"))).toEqual(["/link/github", "/link/slack"]);
   });
 
+  it("says who is signed in, and whether GitHub is linked", async () => {
+    const said = async (me: unknown) => {
+      const app = document.createElement("div");
+      await mountSettings(app, "/system", fakeFetch({ "/api/install": { unsafe: [] }, ...(me ? { "/api/me": me } : {}) }));
+      return app.querySelector(".settings-accounts .signed-in")?.textContent;
+    };
+    const principal = "human:310275418225414";
+    expect(await said({ principal, github: { state: "linked", login: "lea", linkedAt: "2025-11-13T12:00:00Z" } }))
+      .toMatch(/^You are signed in as @lea\. Your GitHub account has been linked since 13 Nov 2025, \d\d:\d\d\.$/);
+    expect(await said({ principal, github: { state: "none" } }))
+      .toBe("You are signed in as 3102…human:310275418225414. Your GitHub account is not linked: Maku cannot tell what you may see or approve.");
+    expect(await said({ principal: "human:lea", github: { state: "off" } })).toBe("You are signed in as lea.");
+    expect(await said({ principal: "human:lea", github: { state: "unknown" } })).toBe("You are signed in as lea. Maku could not check your GitHub link just now.");
+    expect(await said(new Response("no", { status: 503 }))).toBe("Maku could not check who you are signed in as.");
+    expect(await said(undefined)).toBeUndefined(); // an older broker has no such route
+  });
+
   it("lists each repository's decisions and closest policy to going live", async () => {
     const app = document.createElement("div");
     await mountSettings(app, "/policies", two());
````

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/settings.test.ts)
go test ./internal/humanapi/ -count=1
```

Expected:

```text
FAIL  test/settings.test.ts > the system, index and evidence pages > says who is signed in, and whether GitHub is linked
Tests 1 failed | 62 passed (63)
--- FAIL: TestMeSaysWhoIsSignedInAndTheirGitHubLink
--- FAIL: TestMeWithoutTheGitHubLink
```

- [ ] **Step 3: Write the code**

````diff
diff --git a/internal/humanapi/me.go b/internal/humanapi/me.go
new file mode 100644
index 00000000..c6d70d1c
--- /dev/null
+++ b/internal/humanapi/me.go
@@ -0,0 +1,50 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"net/http"
+	"time"
+)
+
+// The states of the caller's GitHub link on GET /api/me: a closed list.
+const (
+	meGitHubOff     = "off"  // the broker serves no /link/github
+	meGitHubNone    = "none" // no link
+	meGitHubLinked  = "linked"
+	meGitHubUnknown = "unknown" // the store did not answer
+)
+
+type meResponse struct {
+	Principal string   `json:"principal"`
+	GitHub    meGitHub `json:"github"`
+}
+
+type meGitHub struct {
+	State    string     `json:"state"`
+	Login    string     `json:"login,omitempty"`
+	LinkedAt *time.Time `json:"linkedAt,omitempty"`
+}
+
+// me is GET /api/me: the caller's own principal and GitHub link. It takes no parameter, so nobody
+// reads another account's.
+func (s *Server) me(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.principal(w, r)
+	if !ok {
+		return
+	}
+	out := meResponse{Principal: p.ID, GitHub: meGitHub{State: meGitHubOff}}
+	if s.GitHubLink != nil {
+		switch l, found, err := s.GitHubLink.Store.GitHubLinkOf(r.Context(), p.Sub); {
+		case err != nil:
+			s.log().Warn("github link unreadable", "err", err)
+			out.GitHub.State = meGitHubUnknown
+		case found:
+			out.GitHub = meGitHub{State: meGitHubLinked, Login: l.Login, LinkedAt: &l.LinkedAt}
+		default:
+			out.GitHub.State = meGitHubNone
+		}
+	}
+	w.Header().Set("Cache-Control", "no-store")
+	writeJSON(w, out)
+}
diff --git a/internal/humanapi/server.go b/internal/humanapi/server.go
index f0ff5f52..7c7d0573 100644
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -483,6 +483,7 @@ func (s *Server) Routes() http.Handler {
 	}
 	mux.HandleFunc("GET /api/roomctl", s.roomctlSetup)
 	mux.HandleFunc("GET /api/install", s.install)
+	mux.HandleFunc("GET /api/me", s.me)
 	mux.HandleFunc("GET /.well-known/maku", s.publicSetup)
 	mux.HandleFunc("GET /v1/ws", s.ws)
 	if s.Policy != nil {
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 43f3b9e1..43450292 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -358,7 +358,8 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
   `Skills`), small 500 text in
   muted ink; the current page in full ink with a 2 px blue bar under it. Below 640 px it is a single
   row that scrolls sideways under a fade. `/system` has no sub-tabs and renders the Environment panel
-  and Accounts links (`/link/github`, `/link/slack`).
+  and Accounts: one sentence for who is signed in and whether GitHub is linked, then the links
+  (`/link/github`, `/link/slack`).
 - **Theme button:** in the header or the dock, cycles `theme: light` (Day), `theme: dark`
   (Night) and `theme: system` (follows the OS). `web/src/theme.ts` owns the `.dark` class on
   `<html>`; no `prefers-color-scheme` block replaces it.
diff --git a/web/src/settings.ts b/web/src/settings.ts
index 88207c10..48440ec2 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -6,7 +6,7 @@
 // button it hides is only a convenience. Every value is written as text.
 
 import { readQuery, syncQuery } from "./query";
-import { SignInRequired } from "./api";
+import { api, SignInRequired } from "./api";
 import { classCard, READING } from "./class-card";
 import type { Sentence } from "./sentence";
 import { cleanCount, conditionWords, blockerActions, explain, fileLine, moveLine, policyFile, LADDER_LEGEND, policyState, post, read, servingStatus, timeText, trackRecord } from "./settings-api";
@@ -14,7 +14,8 @@ import { policyPage, policiesTable, type PolicyReport } from "./policy-page";
 import { bindingEditor } from "./binding-editor";
 import type { PolicyFile } from "./policy-editor";
 import { describeGuardrails, modeMeaning } from "./policy-describe";
-import { grouped, plural } from "./format";
+import { absoluteTime, grouped, plural } from "./format";
+import { personNodes } from "./person";
 import { filterField } from "./filter";
 import { decisionCounts, recentDecisions, type Recent } from "./decisions";
 import { reasonText } from "./reasons";
@@ -365,8 +366,32 @@ function accountCard(href: string, title: string, purpose: string): HTMLAnchorEl
   return a;
 }
 
-// accountsSection links the self-serve account pages (/link/github and /link/slack) from /system.
-export function accountsSection(): HTMLElement {
+// Me is GET /api/me: the reader's own account and GitHub link.
+interface Me { principal: string; github: { state: string; login?: string; linkedAt?: string } }
+
+// signedIn is the sentence for who is reading; an older broker, which has no such route, gets none.
+async function signedIn(get: typeof fetch): Promise<HTMLElement | undefined> {
+  const p = el("p", undefined, "signed-in");
+  try {
+    const r = await api("/api/me", {}, get);
+    if (r.status === 404) return undefined;
+    if (!r.ok) throw new Error(String(r.status));
+    const me = (await r.json()) as Me;
+    p.append("You are signed in as ", ...personNodes(me.principal, { login: me.github.login }), ".");
+    const { state, linkedAt } = me.github;
+    if (state === "linked") p.append(` Your GitHub account has been linked${linkedAt ? ` since ${absoluteTime(linkedAt)}` : ""}.`);
+    if (state === "none") p.append(" Your GitHub account is not linked: Maku cannot tell what you may see or approve.");
+    if (state === "unknown") p.append(" Maku could not check your GitHub link just now.");
+  } catch (e) {
+    if (e instanceof SignInRequired) return undefined;
+    p.textContent = "Maku could not check who you are signed in as.";
+  }
+  return p;
+}
+
+// accountsSection says who is signed in and links the self-serve account pages (/link/github and
+// /link/slack) from /system.
+export function accountsSection(who?: HTMLElement): HTMLElement {
   const sec = el("section", undefined, "settings-accounts");
   sec.setAttribute("aria-labelledby", "settings-accounts-heading");
   const h2 = el("h2", "Accounts");
@@ -376,7 +401,7 @@ export function accountsSection(): HTMLElement {
     accountCard("/link/github", "GitHub account", "Link your GitHub account so Maku can verify repository permissions and attribute actions."),
     accountCard("/link/slack", "Slack account", "Link your Slack account to start tasks, receive updates, and approve runs from Slack."),
   );
-  sec.append(h2, cards);
+  sec.append(h2, ...(who ? [who] : []), cards);
   return sec;
 }
 
@@ -493,11 +518,11 @@ export function environmentSection(info: InstallInfo): HTMLElement | undefined {
 async function systemPage(app: HTMLElement, get: typeof fetch, theme?: ThemeController) {
   const main = settingsFrame(app, "System", "/system", theme, get);
   main.replaceChildren(loadingSkeleton("Loading system information", 2));
-  const install = await fetchInstall(get);
+  const [install, who] = await Promise.all([fetchInstall(get), signedIn(get)]);
   const nodes: HTMLElement[] = [];
   const envSec = install ? environmentSection(install) : undefined;
   if (envSec) nodes.push(envSec);
-  nodes.push(accountsSection());
+  nodes.push(accountsSection(who));
   main.replaceChildren(...nodes);
 }
 
diff --git a/website/content/docs/reference/api.md b/website/content/docs/reference/api.md
index 5ffe6b93..5ec606e4 100644
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -582,6 +582,7 @@ Errors before a WebSocket upgrade are plain-text HTTP errors.
 | `GET /policies/approval-memory` (legacy `/settings/approval-memory`), `/api/approval-memory/…` | Approval memory (merge policy stage 5), when `human.approvalMemory`; else `404`. `GET grants?repository=&class=&status=&q=` lists the grants of the repositories the caller may read (an admin reads all), `unverified` when an access check failed; `GET grants/{id}` adds its audit and the conditions that stay outside it; `GET export?repository=` is the same list as YAML. `POST preview` and `POST grants` take `{repository, class, caughtFiles (exact paths) or files (patterns), diffShape?, policyHash, pullRequest, lifetimeDays?}` ("merge and create rule", GitHub write on the repository): the preview saves nothing and answers the exact predicate, the future pull requests it would match, what stays outside it, its expiry, its revoke path and what "merge once" does instead; the create saves it and answers the same with the grant; `POST grants/{id}/{revoke,renew,reconfirm}` `{version?, reason?, lifetimeDays?}` moves one: revoking takes write or an admin, the others write, and a reconfirmation rebinds to the policy its suspension was found under. Writes take the web UI's session from the broker's own `Origin` (`web_only`, `cross_origin`), a body of 16 KiB at most; `409 grant_state` for a move its status refuses |
 | `POST /api/rooms` | `{"dataClass": "public", "repository": "Smana/cloud-native-ref"}` → `201 {"id": "…"}`: a new room owned and driven by the caller, any agents member, on a `repository` they can read (room access). `400` for another data class, a missing or malformed repository, an unknown field or a principal the Room CRD would refuse, `404` for a repository the caller cannot read or the factory App cannot see (missing, or the App not installed), `409` when a Room of the generated id exists, `429` past the caller's action budget (10/s, burst 20, shared with acts), `500` when the Room is refused for any other reason, such as the broker lacking `create` on rooms (logged at WARN), `503` when the API server is unreachable, overloaded or times out, or `access_unverified` when the caller's access cannot be checked. The `SameSite=Strict` cookie and the `Origin` check stop a cross-site post |
 | `GET /.well-known/maku` | The same `{url, issuer, clientID, projectID, version, humanMode}` with no sign-in, for `maku configure --url`; none of it is a secret. `humanMode` is `oidc` or `local` (`local`: no IdP, no token, and the `maku` values are empty). The proxy in front must let this path through unauthenticated |
+| `GET /api/me` | The caller's own account: `{"principal": "human:<sub>", "github": {"state", "login"?, "linkedAt"?}}`. `state` is `linked`, `none`, `off` (no `human.githubLink`) or `unknown` (the link could not be read) |
 | `GET /api/install` | `{"unsafe": [...], "version": "...", "environment": {"broker": {version, namespace?, authMode}, "factory"?: {reachable, version?, name?, namespace?, defaultHarness?, policyStage?, hardening?, routinesUIWrite?, demo?}}, "capabilities": {projects, routines, policies, approvalMemory, learning, skills}}` for any signed-in human: the install's unsafe settings as bounded codes (`unsafe_allow_runc`, `network_policy_none`, `shared_git_token`, `model_key_in_sandbox`, `private_code_unacknowledged`, `db_single_replica`, `db_backups_off`; `[]` when none), bounded non-sensitive version and environment metadata (never repository names or secrets), and enabled UI capability booleans driving the top-level nav (`Projects`, `Routines`, `Policies`, `Learning`; `projects` is `true` while `human.projects.enabled` is on; `skills` is `true` whenever a skill store and `factoryURL` are wired, regardless of `learning.enabled`). The factory portion is read from `GET /v1/install` with the caller's token and cached for 2 minutes (`reachable: false` when unreadable). The web UI shows a banner on the room list and every section page while `unsafe` is non-empty, and renders the Environment panel on `/system` ([web UI]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}})) |
 | `GET /api/skills`, `GET /api/skills/{owner}/{name}/{skill}`, `POST /api/skills/{owner}/{name}/{skill}/actions`, `GET /api/rooms/{id}/skills` | Run skills list, single-skill detail, maintainer `stop`/`resume` actions, and per-room offered/loaded skill runs ([run skill and recommendation routes](#run-skill-and-recommendation-routes)) |
 | `GET /api/skills/recommendations`, `POST /api/skills/recommendations/dismiss`, `POST /api/skills/recommendations/find-more` | Skill recommendation cards, maintainer dismissals, and **Find more** model passes ([run skill and recommendation routes](#run-skill-and-recommendation-routes)) |
diff --git a/website/content/docs/reference/web-ui-settings.md b/website/content/docs/reference/web-ui-settings.md
index 83fd5ccd..e9397fa7 100644
--- a/website/content/docs/reference/web-ui-settings.md
+++ b/website/content/docs/reference/web-ui-settings.md
@@ -65,7 +65,7 @@ bookmarks redirect client-side to `/system` and `/policies*`.
 
 | Page | Shows |
 |---|---|
-| `/system` | The **Environment** panel printing broker and factory Maku versions (flagging version skew), factory name, namespace, sign-in mode, default harness, merge policy stage, hardening mode, routines UI write setting, and install notices from `GET /api/install` ([light](/images/web-ui/settings-env-1280-light.png), [dark](/images/web-ui/settings-env-1280-dark.png)), followed by **Accounts** links to `/link/github` and `/link/slack` |
+| `/system` | The **Environment** panel printing broker and factory Maku versions (flagging version skew), factory name, namespace, sign-in mode, default harness, merge policy stage, hardening mode, routines UI write setting, and install notices from `GET /api/install` ([light](/images/web-ui/settings-env-1280-light.png), [dark](/images/web-ui/settings-env-1280-dark.png)), followed by **Accounts**: who you are signed in as, whether your GitHub account is linked, and links to `/link/github` and `/link/slack` |
 | `/policies` | One row per repository under the **Repositories** tab: pull requests merged automatically, shadow decisions that would have merged, decisions that waited in the last seven days, and the policy closest to going live. The table draws first; the three decision counts show `…` until each repository's decisions are read, then fill in. A health note appears only for a refused binding. The policy catalog below links each reusable policy by what it allows and how many repositories use it |
 | `/policies/<owner>/<name>` | **Policies** first, then **Recent decisions**, filled in once read (`Reading recent decisions…` until then): pull request, outcome, policy (linked to its class card), deciding criterion with measured files and lines (plus **Create approval rule** on human-held decisions), and age. A refused binding gets one note with its field and fix; a repository with nothing refused has no status chips. Policy cards say what the policy allows in plain words, with raw patterns behind **Show raw file patterns** and detailed statistics under **How sure is this?**. The bindings editor uses an **Off / Shadow / Live** radio group (Off writes `disabled`), opens essential fields, and folds valid optional fields into **Shape and checks** and **Expert**. **Backtest the last 30 days** links each changed or unknown pull request with before and after. Under repository authority the file holds the bindings and no Repository editor appears ([light](/images/web-ui/policy-repository-1280-light.png), [dark](/images/web-ui/policy-repository-1280-dark.png)) |
 | `/policies/<owner>/<name>/decisions/<pr>` | The pull request's decision timeline, with **Create approval rule** links for human-held decisions |
````

- [ ] **Step 4: Build, and run the tests again**

```bash
(cd web && npx tsc --noEmit && npm run build)
(cd web && npx vitest run test/settings.test.ts)
go test ./internal/humanapi/ -count=1
```

Expected:

```text
Tests 63 passed (63)
ok github.com/Smana/maku/internal/humanapi
```

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi/githublink_test.go internal/humanapi/me.go internal/humanapi/me_test.go internal/humanapi/server.go web/DESIGN.md web/src/settings.ts web/test/settings.test.ts website/content/docs/reference/api.md website/content/docs/reference/web-ui-settings.md internal/humanapi/ui/dist
git commit -m "feat(web): say who is signed in, and whether GitHub is linked"
```
