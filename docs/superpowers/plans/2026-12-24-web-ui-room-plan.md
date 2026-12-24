# Web UI 3: The Room Page Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Within one screen, a reader of a room knows what happened, what waits on them, and what each answer starts and costs.

**Architecture:** The page keeps its one log and its one text field. Small modules decide what shows: `dock.ts` rests the composer, `ended.ts` picks the outcome or the log, `place.ts` keeps the reader's row. Everything shown comes from `summary/v1` and the room's events. Two optional wire fields are added: who merged, and a cloud check's name.

**Tech Stack:** TypeScript with no framework, one stylesheet (`web/src/app.css`), vitest with jsdom, esbuild; Go with stdlib `testing`.

**Spec:** [the room page](../specs/2026-12-24-web-ui-room-design.md), M1 to M29. Decisions U1 and U2 are in the [programme](../specs/2026-12-24-web-ui-improvements-design.md).

## Global Constraints

- No new dependency and no framework. Text from the broker or an agent enters the page with `textContent`, or through `markdown()`, never as HTML.
- Every new wire field is optional. An old log, an old broker and an old factory stay readable.
- No change to who may stop, approve, run or merge. Cloud checks keep the web-only rule and the signed, single-use previews.
- Font sizes only through the `--text-*` tokens. Pink only for an act that destroys something.
- A press target is 40 px, 44 px on touch. No page scrolls sideways at 390 px.
- `web/DESIGN.md` changes in the task that changes the rule.
- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Only one pull request that touches `web/` merges at a time. After a rebase, run `npm ci && npm run build` in `web/` and commit `internal/humanapi/ui/dist`. Never merge the bundle by hand.
- `task check` passes before every pull request.
- Commits and pull requests in English, with no co-author and no "Generated with" line.

## Verified before planning

Built as one commit per task in a scratch clone. The diffs below come from those commits. Tasks 1 and 2 were built on `d79f82c6`. Plan 1's two layout commits ("keep the title readable and the page in view under 960 px" and "keep keyboard focus clear of the header and the message box") came next, and tasks 3 to 15 on them. `3f52d5b0` (#1151) was then merged, and tasks 16 and 17 were built on it. Line numbers can differ by a few lines.

| Checked | Result |
|---|---|
| Every web task: its own test files, on the code before it and after it | Fails before, passes after. The counts are in each task |
| `web/`: whole vitest suite at the end | 2359 passed, 9 skipped |
| `web/`: `npx tsc --noEmit`, `npm run build` | Clean |
| `internal/envelope`, `capwire`, `summary`, `roomview`, `humanapi`, `factory/api` | Pass |
| `internal/maku` | Pass, after Task 16's change; not run again since |
| `internal/factory/reconciler` | Only `-run Facts`: pass |
| `hack/docs.sh`, `vocabulary.sh`, `claims.sh`, `names.sh`, `spdx.sh`; `hack/slackdeps.sh` | Pass |
| Composer in Chromium, offline preview | At rest 56 px at 1440 and 900, 60 px at 390. Open 166 to 248 px on desktop, 298 to 324 px on a phone. With follow on, the page stays at its end. A press elsewhere lands, then the dock folds |
| Ended room at 1440, 900 and 390 | Opens at the top on its outcome, the log 0 px high. The log opens and folds without a jump. `#run=` and `#screenshots-<run>` open the run |
| Stop while a run is live, page at the top, middle and end | Pressable at 320, 390, 640, 768 and 959 px, and at 720x450 and 1440x450. The row is one line of 57 px, under the unsandboxed banner where that is pinned. From 960x900 up the whole header stays, as plan 1 has it |
| The same, with the header 400 px taller during the run | The row does not move. Jumps to a card, a row or a button, and Shift+Tab through the page, land below it |
| Stop being confirmed | One line from 640 px up. It wraps to 135 px at 390 and 167 px at 320 until the reader confirms or cancels, or the time runs out |
| Reload, live room at 390, 768 and 1440, ended room at 390 | Returns to the same row. A fresh visit starts on the outcome |
| Back from another page, at 1440 and 390 | Returns to the same row |
| Touch at 390 | One 44 px "⋯" per message, no "fork here" in view, no keyboard hint |
| Cloud checks at 1440, 900 and 390 | Same left edge as the decision cards. One closed line at rest: 42 px at 1440, 70 px (two lines of text) at 390. Focus stays on the pressed button through a refusal |
| Sideways scroll | 0 px in every state above |

**Not run:** `task check`, `hack/lint.sh`, envtest, the full reconciler suite, the MCP conformance suite, a real broker, a screen reader, Safari and Firefox. `test/runview.test.ts > stops at the cap` timed out now and then on a loaded machine before any of these changes.

**The findings behind these requirements** were checked against the code first. All are still there, except the panel's missing times, order and finished requests, which #1151 fixed. For M9, the band already hides its "Next" line when a decision card exists, so no task changes the band.

## Pull requests

| PR | Branch | Title | Tasks | Needs |
|---|---|---|---|---|
| 1 | `feat/room-composer` | `feat(web): rest the room's message box on one line` | 1, 2 | Nothing |
| 2 | `feat/room-decisions` | `feat(web): ask one question per decision card` | 3, 4, 5 | PR 1; **plan 1's layout pull request** (`pinned.ts`) and plan 2 |
| 3 | `feat/room-outcome` | `feat(web): open an ended room on its outcome` | 6 to 10 | PR 2 |
| 4 | `feat/room-reading` | `feat(web): keep the reader's place in a room` | 11 to 15 | PR 3 |
| 5 | `feat/room-checks` | `feat(web): give each cloud check one row` | 16, 17 | PR 2; plan 2; `3f52d5b0` |

Pull request 2 must reach every release that has pull request 1: until Task 5, a phone's resting composer hides the session while the header, and Stop with it, scrolls away.

Pull request 1 and plan 1's layout pull request can merge in either order. The second one meets two small conflicts. In `app.css`, keep the new dock rules and drop the phone's `.header-actions` rule. In `room.ts`, keep `untrack()` and `dock.dispose()`.

Pull request 3 carries Task 6, which is Go. It can go first on its own if the review is long.

## Needs from plans 1 and 2

| From | Name | Used by |
|---|---|---|
| Plan 1 | `pinned.ts` `trackPinned`, the static header under 960 px, `scroll-padding-block` on the root | 5, 11 |
| Plan 1 | `busy.ts` `busy(b, label, fn)` | 3 |
| Plan 1 | `controls.ts` `ConfirmOptions.tone` | 3, 4 |
| Plan 1 | T8, in `internal/summary/needs.go`: every other escalated task gives a need | 3: with no need there is no card |
| Plan 2 | `format.ts` `timeText`, `absoluteTime`, `usd`, `plural` | 3, 8, 9, 17 |
| Plan 2 | `person.ts` `personName` | 3, 7, 8, 17 |
| Plan 2 | `links.ts` `outLink` | 8, 13 |
| Plan 2 | `reasons.ts` `reasonText` | 8, 17 |
| Plan 2 | `states.ts` `renderFetchError(message, onRetry)` | 17 |

`web/src/reasons.ts` is generated by `hack/gen-reasons.go`, and `hack/docs.sh` writes it again. A `reasonText` added by hand is lost. Plan 2 must have the generator write it, or put it in another file.

The appendix holds the stand-ins these tasks were tested with.

## Requirements and tasks

| Requirement | Task | Requirement | Task | Requirement | Task |
|---|---|---|---|---|---|
| M1 | 2 | M11 | 4 | M21 | 14 |
| M2 | 2 | M12 | 8 | M22 | 15 |
| M3 | 2 | M13 | 6, 8 | M23 | 17 |
| M4 | 1 | M14 | 9 | M24 | 17 |
| M5 | 2 | M15 | 10 | M25 | 17 |
| M6 | 2, 5 | M16 | 10 | M26 | 16, 17 |
| M7 | 3 | M17 | 11 | M27 | 17 |
| M8 | 3 | M18 | 12 | M28 | 17 |
| M9 | 3 | M19 | 13 | M29 | 17 |
| M10 | 4 | M20 | 7, 14 | | |

## How the view is chosen

```mermaid
stateDiagram-v2
  [*] --> wait: page opens
  wait --> log: a run is on
  wait --> outcome: ended, and state, history and summary are in
  wait --> log: the summary failed, or 5 s passed
  outcome --> both: "Show the whole log", or a link to an event
  both --> outcome: "Hide the log"
  log --> both: the run ends while someone reads
  both --> log: a new run starts
```

- Until the choice is made the page shows the status band, the decision cards and three grey shapes. The log is filled but hidden, so nothing jumps when the choice comes. A live room does not wait for the history.
- "Ended" means that no run is on, and that the task is over or that a person must act next. Between two runs, on CI and in the queue, the room stays on the log.
- After the choice, only the reader folds the log. The page never folds what someone is reading.
- Links keep working: `#run=` and `#screenshots` open the run view; `#approval-`, `#capability-`, `#approve` and `#team` go to a card or a panel that is outside the folded part; a link to an event, `n` or a rail link opens the log.

## Who merged

| `mergedBy` | `mergedHow` | The page says |
|---|---|---|
| an App, `…[bot]` | `class` | "Merged by Maku, under its policy" |
| an App, `…[bot]` | `approved` | "Merged by Maku, after a maintainer's approval" |
| an App, `…[bot]` | absent | its name: "Merged by renovate" |
| a person's login | absent | "Merged by @login" |
| absent (merged earlier) | any | "Merged" |

- `mergedHow` was checked in the factory. `merge.go` sets it when the factory's own merger merges, and clears it when the head moves or when anybody else turns out to have merged. So with `mergedBy` present it means Maku's own merge.
- The time is the first milestone that says merged. It is when the factory saw the merge, not GitHub's own time.
- Upgrade the broker and the factory together, the broker first. Task 6 says so on the upgrade page. An older broker refuses the facts that carry the new field. The factory logs that and the task goes on, but the room misses those facts.

## Known limits

- The page holds the last 500 events, so "the whole log" is those. A message from before them is not between the run rows; a line says that older messages are in each run's own log.
- While Stop asks to be confirmed on a phone, its row takes two or three lines.
- The ceiling under Retry is what the task has left. One run may cost less.
- Stop is hidden on an escalated task, because nothing runs. The API still accepts it there. "Close room" and the GitHub stop label remain.
- Landing on a row from a run's view leaves one extra history entry.

## Pull request 1: the composer

### Task 1: The composer says what a message will do on its own line

M4. The label and the hint share one line. "Next run" is hidden when it is the only choice, and the session summary says who drives.

**Files:**
- Modify: `web/preview/demo.ts`
- Modify: `web/preview/full.ts`
- Modify: `web/preview/page.ts`
- Modify: `web/src/app.css`
- Modify: `web/src/controls.ts`
- Modify: `web/src/room.ts`
- Modify: `web/test/composer.test.ts`
- Modify: `web/test/controls.test.ts`
- Modify: `web/test/room.test.ts`

**Interfaces:**
- Consumes: nothing new
- Produces: `controls.ts` `drives(driver: string, you?: string): string`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/composer.test.ts
--- a/web/test/composer.test.ts
+++ b/web/test/composer.test.ts
@@ -378,3 +378,27 @@ describe("Now (next step) under a system holder", () => {
     expect(receipt.textContent).toMatch(/expired after 10 minutes/);
   });
 });
+
+describe("the composer's one line of words", () => {
+  it("puts the label, what the message will do and the key above the field, on one line", () => {
+    const c = setup();
+    const head = c.q(".composer-field > .composer-head");
+    expect([...head.children].map((e) => e.className)).toEqual(["composer-label", "hint", "hint keys"]);
+    expect(head.nextElementSibling).toBe(c.text);
+    expect(c.dock.querySelector(".composer-row .hint:not(.steer-cue, .four-eyes-notice)")).toBeNull();
+  });
+
+  it("offers where to deliver only when there is a choice", () => {
+    const c = setup();
+    expect(shown(c.q("fieldset.delivery"))).toBe(false); // no run: Next run is the only one
+    c.state.apply(event(1, "participant", "system:room-broker", { principal: "agent:r1", change: "joined" }));
+    c.composer.refresh();
+    expect(shown(c.q("fieldset.delivery"))).toBe(true);
+    c.state.apply(event(2, "participant", "system:room-broker", { principal: "agent:r1", change: "left" }));
+    c.composer.refresh();
+    expect(shown(c.q("fieldset.delivery"))).toBe(false);
+    c.type("for the next run");
+    c.send.click();
+    expect(c.sent[0].action).toMatchObject({ kind: "message", delivery: "queued" });
+  });
+});
```

```diff
# web/test/controls.test.ts
--- a/web/test/controls.test.ts
+++ b/web/test/controls.test.ts
@@ -186,9 +186,9 @@ describe("mountControls", () => {
     expect(c.dock.querySelector('input[name="delivery"][value="steering"]')).toBeNull();
     const choices = [...c.dock.querySelectorAll<HTMLInputElement>('input[name="delivery"]')];
     expect(choices.map((r) => [r.value, r.closest("label")!.textContent])).toEqual([["now", "Now (next step)"], ["queued", "Next run"]]);
-    // Idle: only Next run is visible and active; no disabled radio.
+    // Idle: Next run is the only choice, so none is offered; no disabled radio.
     expect(shown(c.radio("now"))).toBe(false);
-    expect(shown(c.radio("queued"))).toBe(true);
+    expect(shown(c.radio("queued"))).toBe(false);
     expect(c.delivery()).toBe("queued");
     expect(choices.every((r) => !r.disabled)).toBe(true);
     const hint = () => c.dock.querySelector("#delivery-hint")!.textContent;
@@ -476,7 +476,7 @@ describe("the control groups", () => {
     const labels = [...wrap.querySelectorAll("label")];
     expect(labels.length).toBeGreaterThan(5);
     for (const l of labels) {
-      const field = l.querySelector<HTMLElement>("input, select, textarea")!;
+      const field = l.control!;
       const visible = [...l.childNodes].filter((n) => n !== field).map((n) => n.textContent).join("").trim().toLowerCase();
       const name = field.getAttribute("aria-label")?.toLowerCase() ?? visible;
       expect(name.startsWith(visible), `${visible} → ${name}`).toBe(true);
@@ -484,11 +484,11 @@ describe("the control groups", () => {
   });
 
   // Spec: the delivery notice sits beside the group it is about.
-  it("puts the delivery notice right after the Deliver to group and its hint", () => {
+  it("puts the delivery notice right after the Deliver to group, the hint over the field", () => {
     const { dock } = mountOwner();
     const group = dock.querySelector("fieldset.delivery")!;
-    expect(group.nextElementSibling?.id).toBe("delivery-hint");
-    expect(group.nextElementSibling!.nextElementSibling?.id).toBe("delivery-notice");
+    expect(group.nextElementSibling?.id).toBe("delivery-notice");
+    expect(dock.querySelector(".composer-head > #delivery-hint")).not.toBeNull();
     for (const r of dock.querySelectorAll('input[name="delivery"]')) expect(r.getAttribute("aria-describedby")).toBe("delivery-notice delivery-hint");
   });
 
@@ -680,12 +680,12 @@ describe("mountComposer", () => {
     expect(send.querySelector("svg")?.getAttribute("aria-hidden")).toBe("true");
     // Idle: visible label and aria-label read "Add instruction for next run".
     expect(text.getAttribute("aria-label")).toBe("Add instruction for next run");
-    expect(text.closest("label")?.querySelector(".composer-label")?.textContent).toBe("Add instruction for next run");
+    expect(text.labels?.[0].textContent).toBe("Add instruction for next run");
     // Running: switches to "Guide the agent".
     c.state.apply({ ...queued(0, "system:room-broker", ""), type: "participant", payload: { principal: "agent:r1", change: "joined" } });
     c.controls.refresh();
     expect(text.getAttribute("aria-label")).toBe("Guide the agent");
-    expect(text.closest("label")?.querySelector(".composer-label")?.textContent).toBe("Guide the agent");
+    expect(text.labels?.[0].textContent).toBe("Guide the agent");
   });
 
   it("unifies Now (next step) and Next run behind one Send button under system:factory with four-eyes notice", () => {
@@ -695,7 +695,7 @@ describe("mountComposer", () => {
     expect(c.dock.querySelector('button[data-act="steer_now"]')).toBeNull();
     // Idle: only Next run is active; four-eyes notice stays hidden.
     expect(shown(c.radio("now"))).toBe(false);
-    expect(shown(c.radio("queued"))).toBe(true);
+    expect(shown(c.radio("queued"))).toBe(false);
     expect(c.delivery()).toBe("queued");
     expect(fourEyes().hidden).toBe(true);
 
```

```diff
# web/test/room.test.ts
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -681,9 +681,9 @@ describe("the room page", () => {
     expect(session.hidden).toBe(false);
     expect(session.querySelector("section.controls .group-run")).not.toBeNull();
     expect(session.querySelector("section.controls .group-driver")).not.toBeNull();
-    expect(session.querySelector("summary")!.textContent).toBe("Session · driver: you · no run");
+    expect(session.querySelector("summary")!.textContent).toBe("Session · you drive · no run");
     p.last().recv(event(1, "participant", { principal: "agent:ikely2yk", change: "joined", role: "implementer" }));
-    expect(session.querySelector("summary")!.textContent).toBe("Session · driver: you · a run is on");
+    expect(session.querySelector("summary")!.textContent).toBe("Session · you drive · a run is on");
     expect(session.nextElementSibling?.classList.contains("composer")).toBe(true);
   });
 
@@ -717,11 +717,12 @@ describe("the room page", () => {
     expect(p.app.querySelector(".banner")!.previousElementSibling).toBe(p.app.querySelector("header.page-header"));
   });
 
-  it("reads live with its event count in the dock, and the protocol counters on the raw log", () => {
+  it("reads live in the dock, its event count on hover, and the protocol counters on the raw log", () => {
     const p = page();
     expect(p.app.querySelector("footer .status")?.textContent).toBe("connecting…");
     p.join(snapshot(), 0, event(1, "message", { kind: "chat", text: "a", delivery: "none" }), event(2, "message", { kind: "chat", text: "b", delivery: "none" }));
-    expect(p.app.querySelector("footer .status")?.textContent).toBe("live · 2 events");
+    expect(p.app.querySelector("footer .status")?.textContent).toBe("live");
+    expect(p.app.querySelector<HTMLElement>("footer .status")?.title).toBe("2 events");
     expect(p.app.querySelector("details.raw-events > summary")?.textContent).toBe("Raw events · seq 2 · gaps 0 · dups 0");
     expect(p.app.querySelector("header .header-actions nav.primary-nav")).not.toBeNull();
     expect(p.app.querySelector("header .header-actions .theme-toggle")).not.toBeNull(); // unified chrome in header
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/composer.test.ts test/controls.test.ts test/room.test.ts`
Expected: FAIL. 7 failed, 149 passed.

- [ ] **Step 3: Write the code**

```diff
# web/preview/demo.ts
--- a/web/preview/demo.ts
+++ b/web/preview/demo.ts
@@ -79,7 +79,7 @@ async function run() {
       count: 0,
       nothingSent: "Room Replay: nothing is sent.",
       sessionOpen: false,
-      sessionLabel: "Session · driver: the factory",
+      sessionLabel: "Session · the factory drives",
       assetBase: "assets",
       homeHref: "./",
       theme,
```

```diff
# web/preview/full.ts
--- a/web/preview/full.ts
+++ b/web/preview/full.ts
@@ -137,7 +137,7 @@ async function run() {
         text: `You are the implementer for agent factory task gmmrmund in Smana/cloud-native-ref. Source: GitHub issue #2759.\nAs you work, call room_progress with one line at each milestone. ${fence}${task}` }));
   }
   for (const e of events) page.apply(e);
-  page.setStatus(`live · ${events.length} events (offline fixture)`);
+  page.setStatus("live", `${events.length} events (offline fixture)`);
   page.settle();
   if (params.has("atdock")) setTimeout(() => {
     const c = document.getElementById("approval-01M4A")!;
```

```diff
# web/preview/page.ts
--- a/web/preview/page.ts
+++ b/web/preview/page.ts
@@ -38,7 +38,7 @@ export interface PreviewPage {
   settle(): void; // refresh needs, controls, composer, strip and the rail's run setup
   setSummary(s: Summary): void; // the summary the next settle() shows
   say(text: string): void; // the dock's act notice
-  setStatus(text: string): void;
+  setStatus(text: string, title?: string): void;
   dispose(): void;
   header: HTMLElement;
   footer: HTMLElement;
@@ -82,7 +82,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   const session = document.createElement("details");
   session.className = "session";
   session.open = o.sessionOpen;
-  session.append(Object.assign(document.createElement("summary"), { textContent: o.sessionLabel ?? "Session · driver: you · a run is on" }), section);
+  session.append(Object.assign(document.createElement("summary"), { textContent: o.sessionLabel ?? "Session · you drive · a run is on" }), section);
   const forkPanel = document.createElement("section");
   const footer = document.createElement("footer");
   footer.className = "page-dock";
@@ -243,7 +243,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
     },
     setSummary(s) { summary = s; },
     say,
-    setStatus(text) { status.textContent = text; },
+    setStatus(text, title = "") { status.textContent = text; status.title = title; },
     dispose() {
       clearInterval(ticker);
       ro?.disconnect();
```

```diff
# web/src/app.css
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -321,8 +321,11 @@ button.send { display: inline-flex; gap: 6px; align-items: center; justify-conte
    padding is the text side's less 2 px, so the pair reads centred. */
 button.send .icon { stroke-width: 2.5; }
 .composer-row, .dock-meta { display: flex; flex-wrap: wrap; gap: 6px 12px; align-items: center; min-width: 0; }
-.composer-row .hint { color: var(--muted-foreground); font-size: var(--text-small); }
-.composer-row .keys { margin-left: auto; }
+.composer-head { display: flex; flex-wrap: wrap; gap: 2px 12px; align-items: baseline; }
+.composer-head .keys { margin-left: auto; }
+:is(.composer-head, .composer-row) .hint { color: var(--muted-foreground); font-size: var(--text-small); }
+/* Nothing to choose and nothing to say: the row takes no line. */
+.composer-row:not(:has(> :not([hidden], :empty))) { display: none; }
 /* Where a message goes (P5): a segmented radio group. The radios stay real inputs, for
    the keyboard and assistive tech; the checked one's label is the raised segment. */
 fieldset.delivery, fieldset.view-toggle { display: inline-flex; gap: 2px; margin: 0; padding: 2px; border: 0; border-radius: 8px; background: var(--muted); min-width: 0; }
@@ -349,7 +352,6 @@ button.send[aria-busy="true"]:disabled { opacity: 1; cursor: progress; }
 button.send[aria-busy="true"] .icon { display: none; }
 /* The size, only near the cap; over it, in the notice's colour and weight. */
 .composer-count { margin-left: auto; font-size: var(--text-small); color: var(--muted-foreground); font-variant-numeric: tabular-nums; }
-.composer-count:not([hidden]) + .keys { margin-left: 0; }
 .composer-count[data-over="true"] { color: var(--destructive-text); font-weight: 700; }
 /* What became of the viewer's last steer: quiet on its way or delivered, full ink when queued
    instead, the notice's colour when not delivered. */
@@ -382,7 +384,7 @@ button.send[aria-busy="true"] .icon { display: none; }
   .dock-meta { flex-wrap: nowrap; justify-content: space-between; }
   .dock-meta .theme-toggle { flex: none; white-space: nowrap; }
   .page-dock .status { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
-  .composer-row .keys { display: none; }
+  .composer-head .keys { display: none; }
   .seg input { inset: -8px 0; }
   /* Touch: every form control is a full target, not only the dock's. */
   .controls button, .controls select, .controls input:not([type="checkbox"]), .needs button, .approval-decide input, .fork button, .fork input, .new-room button, .new-room input { min-height: var(--hit); box-sizing: border-box; }
```

```diff
# web/src/controls.ts
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -85,6 +85,13 @@ export function shortPrincipal(p: string): string {
   return id.length > 8 ? `${p.slice(0, i + 1)}${id.slice(0, 4)}…` : p;
 }
 
+// drives is who holds the driver token, in the dock's session line.
+export function drives(driver: string, you?: string): string {
+  if (!driver) return "nobody drives";
+  if (driver === you) return "you drive";
+  return driver.startsWith("system:") ? "the factory drives" : `${shortPrincipal(driver)} drives`;
+}
+
 // principalSpan is a principal as the page shows one: short, the full id as its title.
 export function principalSpan(p: string, cls = "principal"): HTMLSpanElement {
   const s = el("span", { className: cls, textContent: shortPrincipal(p) });
@@ -658,14 +665,13 @@ export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomS
 
   const idleLabel = "Add instruction for next run";
   const runningLabel = "Guide the agent";
-  const fieldLabel = el("span", { className: "composer-label", textContent: idleLabel });
+  const fieldLabel = el("label", { className: "composer-label", htmlFor: "message-box", textContent: idleLabel });
   // The hard cap is generous: a paste is never cut short in silence, and Send, not the field,
   // refuses a message over the broker's bytes (a UTF-16 maxLength let 48 KiB of CJK through).
   const text = named(el("textarea", { name: "text", maxLength: 4 * maxMessageBytes, rows: 2, placeholder: `${idleLabel}…` }), idleLabel);
   text.setAttribute("aria-keyshortcuts", "/");
   text.id = "message-box"; // the skip link's target (room.ts)
-  const textField = el("label", { className: "composer-field" });
-  textField.append(fieldLabel, text);
+  const textField = el("div", { className: "composer-field" });
 
   const group = el("fieldset", { className: "delivery" });
   group.append(el("legend", { textContent: "Deliver to" }));
@@ -685,6 +691,10 @@ export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomS
   const usingSteerNow = () => state.running() && (otherHumanDriver() || (isSystemDriver() && chosen() === "now"));
 
   const hint = el("span", { id: "delivery-hint", className: "hint" });
+  // One line over the field: what it is for, what the message will do, the key that sends it.
+  const head = el("div", { className: "composer-head" });
+  head.append(fieldLabel, hint, el("span", { className: "hint keys", textContent: "Ctrl+Enter to send" }));
+  textField.append(head, text);
   const showHint = () => {
     if (otherHumanDriver()) {
       hint.textContent = "";
@@ -797,7 +807,7 @@ export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomS
   const write = el("div", { className: "composer-write" });
   write.append(textField, sendBtn);
   const row = el("div", { className: "composer-row" });
-  row.append(group, hint, notice, cue, fourEyes, receipt, count, el("span", { className: "hint keys", textContent: "Ctrl+Enter to send" }));
+  row.append(group, notice, cue, fourEyes, receipt, count);
   root.replaceChildren(write, row);
   if (store && o.roomId && !text.value) {
     try { text.value = store.getItem(draftKey(o.roomId)) ?? ""; } catch { /* no draft */ }
@@ -838,7 +848,7 @@ export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomS
           notice.textContent = `You no longer hold the driver token: sending now queues your note for ${shortPrincipal(state.driver)}.`;
         }
       } else {
-        group.hidden = false;
+        group.hidden = true; // Next run is the only choice, and the hint says it
         nowLabel.hidden = true;
         cue.hidden = true;
         cue.textContent = "";
```

```diff
# web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -9,7 +9,7 @@ import { api, confirmCoordination, fetchEvents, fetchNeeds, fetchSteerDraft, mar
 import { mountBrand } from "./brand";
 import { focusRow, lastVisibleSeq, liveTail, rememberAction } from "./chat";
 import { RoomConnection, type Options, type RoomEvent, type Snapshot } from "./conn";
-import { hasControls, mountControls, mountGuideComposer, mountStop, rejection, shortPrincipal } from "./controls";
+import { hasControls, mountControls, mountGuideComposer, mountStop, drives, rejection } from "./controls";
 import { mountFollow } from "./follow";
 import { mountFork } from "./fork";
 import { mountNeeds } from "./needs";
@@ -94,8 +94,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   session.append(sessionLine, section);
   const showSession = () => {
     session.hidden = !you || !hasControls(you);
-    const holder = !state.driver ? "nobody" : state.driver === you?.principal ? "you" : shortPrincipal(state.driver);
-    sessionLine.textContent = `Session · driver: ${holder} · ${state.running() ? "a run is on" : "no run"}`;
+    sessionLine.textContent = `Session · ${drives(state.driver, you?.principal)} · ${state.running() ? "a run is on" : "no run"}`;
   };
   const forkPanel = document.createElement("section");
   // The dock: the session, the composer (mounted with the first state frame), then the
@@ -348,9 +347,12 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   let loadedThrough: number | undefined;
   let dashboards: Dashboard[] = [];
   let connection = "connecting…";
-  let events = 0; // the counters' last seq, for the dock's "live · N events"
+  let events = 0; // the counters' last seq, for the dock's connection, on hover
   let lastEventAt: number | undefined; // the newest event's time: the pulse's evidence of life
-  const showStatus = () => { status.textContent = connection === "live" ? `live · ${events} events` : connection; };
+  const showStatus = () => {
+    status.textContent = connection;
+    status.title = connection === "live" ? `${events} events` : "";
+  };
   // The strip renders from the state frame alone until a summary arrives: a summary
   // that cannot be fetched leaves the room's id, phase, driver and you in place.
   // The pulse (liveness.ts) gates every working animation: the band's, the tail's and the rail's
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/composer.test.ts test/controls.test.ts test/room.test.ts && npx tsc --noEmit`
Expected: PASS. 156 passed.

- [ ] **Step 5: Commit**

```bash
git add web/preview/demo.ts web/preview/full.ts web/preview/page.ts web/src/app.css web/src/controls.ts web/src/room.ts web/test/composer.test.ts web/test/controls.test.ts web/test/room.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): say what a message will do on the composer's own line"
```

### Task 2: The message box rests on one line

M1, M2, M3, M5, M6. `dock.ts` owns the resting state as `data-rest` on the dock. The same text field stays in the page: nothing is mounted twice. A press elsewhere folds the dock only after that press has landed, so the button under the pointer does not move away.

**Files:**
- Modify: `web/DESIGN.md`
- Modify: `web/preview/page.ts`
- Modify: `web/src/app.css`
- Modify: `web/src/controls.ts`
- Create: `web/src/dock.ts`
- Modify: `web/src/room.ts`
- Modify: `web/test/composer.test.ts`
- Create: `web/test/dock.test.ts`
- Modify: `web/test/polish.test.ts`
- Modify: `web/test/room.test.ts`
- Modify: `website/content/docs/use/interfaces/room-page.md`

**Interfaces:**
- Consumes: `drives` (Task 1)
- Produces: `dock.ts` `mountDock(dock: HTMLElement, composer: HTMLElement, onResize: () => void): Dock`, with `sync()` and `dispose()`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/composer.test.ts
--- a/web/test/composer.test.ts
+++ b/web/test/composer.test.ts
@@ -382,9 +382,9 @@ describe("Now (next step) under a system holder", () => {
 describe("the composer's one line of words", () => {
   it("puts the label, what the message will do and the key above the field, on one line", () => {
     const c = setup();
-    const head = c.q(".composer-field > .composer-head");
+    const head = c.q("footer > .composer-head");
     expect([...head.children].map((e) => e.className)).toEqual(["composer-label", "hint", "hint keys"]);
-    expect(head.nextElementSibling).toBe(c.text);
+    expect(head.nextElementSibling!.contains(c.text)).toBe(true);
     expect(c.dock.querySelector(".composer-row .hint:not(.steer-cue, .four-eyes-notice)")).toBeNull();
   });
 
```

```diff
# web/test/dock.test.ts
new file mode 100644
--- /dev/null
+++ b/web/test/dock.test.ts
@@ -0,0 +1,117 @@
+// SPDX-License-Identifier: Apache-2.0
+import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import { mountDock } from "../src/dock";
+
+// A dock as room.ts builds it, with a stand-in composer: its field, a radio, Send and a receipt.
+function page(draft = "") {
+  document.body.innerHTML = `<main><button id="elsewhere">Retry</button></main>
+    <footer class="page-dock"><div class="composer">
+      <div class="composer-field"><textarea></textarea></div><button class="send">Send</button>
+      <div class="composer-row"><span class="notice"></span><span class="steer-receipt" hidden></span><span class="composer-count" hidden></span></div>
+    </div></footer>`;
+  const dock = document.querySelector<HTMLElement>(".page-dock")!;
+  const composer = dock.querySelector<HTMLElement>(".composer")!;
+  const text = dock.querySelector("textarea")!;
+  text.value = draft;
+  const resized = vi.fn();
+  const d = mountDock(dock, composer, resized);
+  const elsewhere = document.querySelector<HTMLButtonElement>("#elsewhere")!;
+  const press = (e: Element, type: string) => e.dispatchEvent(new MouseEvent(type, { bubbles: true }));
+  return { dock, composer, text, d, resized, elsewhere, press, rest: () => dock.hasAttribute("data-rest"),
+    type(v: string) { text.value = v; text.dispatchEvent(new Event("input", { bubbles: true })); } };
+}
+const settle = () => vi.advanceTimersByTimeAsync(1);
+
+describe("the dock at rest", () => {
+  beforeEach(() => { vi.useFakeTimers(); });
+  afterEach(() => { vi.useRealTimers(); document.body.replaceChildren(); });
+
+  it("rests while the composer is empty, and opens on focus: always the same field", async () => {
+    const p = page();
+    expect(p.rest()).toBe(true);
+    expect(p.dock.querySelector(".composer-field > kbd")?.textContent).toBe("/");
+    p.text.focus();
+    expect(p.rest()).toBe(false);
+    expect(document.activeElement).toBe(p.text);
+    expect(p.dock.querySelector("textarea")).toBe(p.text);
+    p.text.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
+    await settle();
+    expect(p.rest()).toBe(true);
+    expect(p.dock.querySelector("textarea")).toBe(p.text);
+  });
+
+  it("opens on a restored draft, and on text put in it by the page", async () => {
+    expect(page("half a thought").rest()).toBe(false);
+    const p = page();
+    p.text.value = "use as agent note"; // prefillGuide: no input event, then the focus
+    p.d.sync();
+    expect(p.rest()).toBe(false);
+  });
+
+  it.each([
+    ["text", (p: ReturnType<typeof page>) => p.type("a draft")],
+    ["a send in progress", (p: ReturnType<typeof page>) => p.composer.querySelector(".send")!.setAttribute("aria-busy", "true")],
+    ["an error", (p: ReturnType<typeof page>) => { p.composer.querySelector(".notice")!.textContent = "Too long to send."; }],
+    ["a receipt", (p: ReturnType<typeof page>) => {
+      const r = p.composer.querySelector<HTMLElement>(".steer-receipt")!;
+      r.textContent = "Your steer is on its way.";
+      r.hidden = false;
+    }],
+  ])("stays open while it holds %s, whatever is pressed", async (_, hold) => {
+    const p = page();
+    p.text.focus();
+    hold(p);
+    await settle();
+    p.text.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
+    p.text.blur();
+    await settle();
+    expect(p.rest()).toBe(false);
+  });
+
+  it("folds only once a press elsewhere has landed, so nothing moves under the pointer", async () => {
+    const p = page();
+    p.text.focus();
+    p.press(p.elsewhere, "pointerdown");
+    p.text.blur();
+    await settle();
+    expect(p.rest()).toBe(false); // the button is still where it was pressed
+    p.press(p.elsewhere, "pointerup");
+    p.press(p.elsewhere, "click");
+    expect(p.rest()).toBe(false);
+    await settle();
+    expect(p.rest()).toBe(true);
+  });
+
+  it("folds after a press that never clicks: a drag, or a scroll that takes the touch", async () => {
+    const p = page();
+    p.text.focus();
+    p.press(p.elsewhere, "pointerdown");
+    p.text.blur();
+    p.press(p.elsewhere, "pointercancel");
+    await settle();
+    expect(p.rest()).toBe(true);
+  });
+
+  it("tells the page each time its height changes, and nothing when it does not", async () => {
+    const p = page();
+    p.resized.mockClear();
+    p.d.sync();
+    expect(p.resized).not.toHaveBeenCalled();
+    p.text.focus();
+    expect(p.resized).toHaveBeenCalledTimes(1);
+  });
+
+  it("never rests a dock whose composer is hidden: a watcher's, a sealed room's", () => {
+    const p = page();
+    p.composer.hidden = true;
+    p.d.sync();
+    expect(p.rest()).toBe(false);
+  });
+
+  it("stops listening once disposed", async () => {
+    const p = page();
+    p.d.dispose();
+    p.text.focus();
+    expect(p.rest()).toBe(true);
+  });
+});
```

```diff
# web/test/polish.test.ts
--- a/web/test/polish.test.ts
+++ b/web/test/polish.test.ts
@@ -304,6 +304,14 @@ describe("layout", () => {
     expect(room).toMatch(/--header-h",\s*`\$\{banner \+ header\.offsetHeight\}px`/);
     expect(room).toMatch(/ro\.observe\(sandbox\)/);
   });
+  it("rests the dock on one 40 px line: no words, no choice, no Send", () => {
+    expect(decl(outside, ".page-dock[data-rest] :is(.composer-head, .composer-row, button.send)")).toMatch(/display:\s*none/);
+    const field = decl(outside, ".page-dock[data-rest] .composer-write textarea");
+    expect(field).toMatch(/min-height:\s*var\(--hit\)/);
+    expect(field).toMatch(/max-height:\s*var\(--hit\)/);
+    // A phone's resting dock hides the closed session; one a card opened stays.
+    expect(decl(phone, ".page-dock[data-rest] > .session:not([open])")).toMatch(/display:\s*none/);
+  });
   it("shares the conversation's grid with the composer on a wide screen", () => {
     const d = decl(wide, ".page-dock");
     // The composer is the transcript's text width (the measure less main's 2 x 16 px of padding)...
```

```diff
# web/test/room.test.ts
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -193,6 +193,14 @@ describe("the room page", () => {
       expect(document.activeElement).toBe(row);
     });
 
+    it("rests the dock until the reader writes, and opens it on /", () => {
+      const p = mounted();
+      const dock = p.app.querySelector("footer.page-dock")!;
+      expect(dock.hasAttribute("data-rest")).toBe(true);
+      press(document.body, "/");
+      expect(dock.hasAttribute("data-rest")).toBe(false);
+    });
+
     it("f toggles Follow, / focuses the message box, ? opens the list", () => {
       const p = mounted();
       const follow = p.app.querySelector<HTMLButtonElement>(".follow-toggle")!;
@@ -687,6 +695,14 @@ describe("the room page", () => {
     expect(session.nextElementSibling?.classList.contains("composer")).toBe(true);
   });
 
+  it("opens on the draft this tab kept", () => {
+    sessionStorage.setItem("maku.draft.3kq7x2ma", "half a thought");
+    const p = page();
+    p.join(snapshot({ role: "collaborator" }), 0);
+    expect(p.app.querySelector("footer.page-dock")!.hasAttribute("data-rest")).toBe(false);
+    sessionStorage.clear();
+  });
+
   it("hides the Session toggle from a watcher, who has no controls", () => {
     const p = page();
     p.join(snapshot({ role: "watcher" }), 0);
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/composer.test.ts test/dock.test.ts test/polish.test.ts test/room.test.ts`
Expected: FAIL. `Failed to resolve import "../src/dock"`; 3 failed, 174 passed in the other files.

- [ ] **Step 3: Write the code**

```diff
# web/DESIGN.md
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -235,7 +235,12 @@ page's right margin, never 2000 px cards or a rail at the far edge. The transcri
 composer start at the header strip's left edge (`--strip-x`, measured by `room.ts`), so the title,
 the Now band and the conversation share one left edge, and the title and the band end where the
 rail does (the nav alone stays at the window's right); the composer takes the transcript's text
-width, the dock's notice and connection the rail's column. Below 1100 px the rail folds into a
+width, the session line and the connection the rail's column. **At rest the dock is one 40 px line**
+(`data-rest`, `dock.ts`): the field and the connection. It opens on focus, `/`, a draft or a note put
+in the field, stays open while it holds text, a send in progress, an error or a receipt, and folds on
+Escape or on a press elsewhere once that press has landed. It is the same field in both, and a page
+that follows its tail returns to its end when the dock's height changes. On a phone the resting dock
+drops the session line: Stop stays in the Now band, and Interrupt comes back with the open composer. Below 1100 px the rail folds into a
 labelled strip (each run's persona and its state glyph, or "Run setup" when no path is drawn) that
 opens it as a drawer, Run setup and Links with it. Phone breakpoints sit at 640 px (header and dock reflow, the settings nav becomes a
 scrolling row) and 720 px (settings forms, repository, decision and backtest tables stack into
@@ -301,7 +306,7 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
 ### Buttons
 - **Shape:** gently rounded (6 px), 1 px hairline, card fill.
 - **Primary:** Signal Blue fill with ink-on-accent text (approve, Send, Open the pull request).
-  Send keeps the composer field's resting height (two lines) and sits at its bottom edge: a field
+  Send keeps the open composer field's height (two lines) and sits at its bottom edge: a field
   that grows with its text never stretches it. Steer now, the secondary button beside it, matches.
 - **Ghost (deny):** the destructive word, no border until hovered, then a 10 % pink tint.
 - **Secondary** (`button.secondary`): an act beside a fact, small muted text, no fill and no
```

```diff
# web/preview/page.ts
--- a/web/preview/page.ts
+++ b/web/preview/page.ts
@@ -10,6 +10,7 @@ import type { RoomEvent, Snapshot } from "../src/conn";
 import { focusRow, lastVisibleSeq, liveTail } from "../src/chat";
 import { mountComposer, mountControls, mountStop } from "../src/controls";
 import type { Dashboard } from "../src/dashboards";
+import { mountDock } from "../src/dock";
 import { mountFollow } from "../src/follow";
 import { mountFork } from "../src/fork";
 import type { NeedsPage } from "../src/api";
@@ -73,6 +74,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   headerActions.className = "header-actions";
   header.append(headerActions);
   mountPrimaryNav(headerActions, "rooms", (() => Promise.resolve(new Response("{}", { status: 404 }))) as typeof fetch);
+  mountThemeButton(headerActions, o.theme);
   const needsPanel = document.createElement("section");
   const setup = mountRunSetup();
   const main = document.createElement("main");
@@ -96,7 +98,6 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   const status = document.createElement("span");
   status.className = "status";
   meta.append(notice);
-  mountThemeButton(meta, o.theme);
   meta.append(status);
   footer.append(session, composerEl, meta);
   const transcriptHead = document.createElement("div");
@@ -147,6 +148,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   const follow = mountFollow(main.querySelector<HTMLElement>(".view-chat")!);
   viewToggle.el.append(follow.button);
   forkPanel.after(follow.chip);
+  const dock = mountDock(footer, composerEl, () => follow.changed());
   // The Now line takes the reader to its row, as room.ts does.
   strip.onNowClick((seq) => {
     runView.leave();
@@ -229,6 +231,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       controls.setSummary(summary);
       controls.refresh();
       composer.refresh();
+      dock.sync();
       renderEvidence(setup.evidence, summary, (run) => { void runView.select(run, true); });
       renderPolicy(setup.policy, summary);
       renderProfile(setup.profile, summary);
@@ -253,6 +256,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       viewToggle.dispose();
       announcer.dispose();
       follow.dispose();
+      dock.dispose();
       shortcuts.dispose();
     },
     header,
```

```diff
# web/src/app.css
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -297,18 +297,37 @@ a:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; border-ra
 /* The session: Run, Driver, the queue and Room, behind a toggle across the dock (P7).
    Open, it scrolls inside a bound, so the dock never takes the whole screen. */
 .page-dock > .session { grid-column: 1 / -1; min-width: 0; }
+/* Closed, the session line shares the connection's row, so it never takes one of its own. A notice
+   needs the width: the row it is on goes under the composer. --dock-row: the demo's replay bar is first. */
+.page-dock > .composer { grid-column: 1; }
+.page-dock > .dock-meta { grid-column: 2; }
+.page-dock:has(> .replay-bar) { --dock-row: 2; }
+.page-dock > .replay-bar { grid-row: 1; }
+.page-dock > .session:not([open]) { grid-column: 2; grid-row: var(--dock-row, 1); justify-self: start; margin-right: 7.5rem; } /* the connection's width */
+.page-dock > .session:not([open]) > summary { margin-top: 0; white-space: nowrap; }
+.page-dock > .session:not([open]) ~ .composer { grid-row: var(--dock-row, 1); }
+.page-dock > .session:not([open]) ~ .dock-meta { grid-row: var(--dock-row, 1); min-height: 38px; }
+.page-dock > .session:not([open]) ~ .dock-meta:has(> .act-notice:not(:empty)) { grid-column: 1 / -1; grid-row: calc(var(--dock-row, 1) + 1); }
+/* At rest (dock.ts) the dock is one 40 px line: the field and the connection. The words, the choice
+   and Send wait for the reader to write. */
+.page-dock[data-rest] { align-items: center; padding-top: 8px; padding-bottom: calc(8px + env(safe-area-inset-bottom)); }
+.page-dock[data-rest] :is(.composer-head, .composer-row, button.send) { display: none; }
+.page-dock[data-rest] .composer-write textarea { min-height: var(--hit); max-height: var(--hit); padding: 6px 10px; resize: none; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
+.composer-field { position: relative; }
+.composer-slash { display: none; }
+.page-dock[data-rest] .composer-slash { display: inline-flex; position: absolute; right: 8px; top: 50%; translate: 0 -50%; pointer-events: none; }
 /* 32 px tall, the top 6 px taken back from the dock's padding; the ::after reaches 40 px,
    half the dock's 8 px gap below, so it never covers the composer. */
 .session > summary { cursor: pointer; font-size: var(--text-small); color: var(--muted-foreground); width: fit-content; position: relative; padding-block: 6px; margin-top: -6px; }
 .session > summary::after { content: ""; position: absolute; inset: -4px -8px; }
 .session[open] > section.controls { max-height: 40vh; overflow: auto; overscroll-behavior: contain; margin-top: 6px; }
 .page-dock .controls { padding: 0; background: transparent; }
-.page-dock .composer { display: grid; gap: 8px; min-width: 0; }
+.page-dock .composer { display: grid; gap: 6px; min-width: 0; }
 /* The composer (P4): the text and Send side by side. Send keeps the field's resting height (two
    lines, the textarea's min-height) and sits at its bottom edge, beside the last line typed: a
    field grown to eight lines no longer stretches Send into a slab. */
 .composer-write { display: flex; gap: 8px; align-items: flex-end; min-width: 0; }
-.composer-field { flex: 1 1 auto; display: grid; gap: 4px; min-width: 0; }
+.composer-field { flex: 1 1 auto; display: grid; min-width: 0; }
 .composer-label { font-size: var(--text-small); font-weight: 500; color: var(--muted-foreground); }
 .composer-write textarea {
   flex: 1 1 auto; width: 100%; min-width: 0; box-sizing: border-box; font: inherit;
@@ -380,7 +399,15 @@ button.send[aria-busy="true"] .icon { display: none; }
   .brand img { width: 28px; height: 28px; }
   .page-header .strip { grid-column: 1 / -1; }
   .page-header .header-actions { grid-column: 1 / -1; justify-content: flex-start; }
-  .page-dock { grid-template-columns: minmax(0, 1fr); }
+  /* Rest: the field, then the connection. Open: the composer's full width, the session and the
+     connection on the line under it. Stop is in the Now band, so the resting dock needs no session. */
+  .page-dock { grid-template-columns: minmax(0, 1fr) auto; }
+  .page-dock:not([data-rest]) > .composer { grid-column: 1 / -1; }
+  .page-dock:not([data-rest]) > .session:not([open]) { grid-column: 1; margin-right: 0; grid-row: calc(var(--dock-row, 1) + 1); }
+  .page-dock:not([data-rest]) > .session:not([open]) ~ .dock-meta { grid-row: calc(var(--dock-row, 1) + 1); }
+  .page-dock:not([data-rest]) > .session:not([open]) ~ .dock-meta:has(> .act-notice:not(:empty)) { grid-row: calc(var(--dock-row, 1) + 2); }
+  .page-dock[data-rest] > .session:not([open]) { display: none; }
+  .page-dock[data-rest] .composer-slash { display: none; }
   .dock-meta { flex-wrap: nowrap; justify-content: space-between; }
   .dock-meta .theme-toggle { flex: none; white-space: nowrap; }
   .page-dock .status { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
```

```diff
# web/src/controls.ts
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -691,10 +691,10 @@ export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomS
   const usingSteerNow = () => state.running() && (otherHumanDriver() || (isSystemDriver() && chosen() === "now"));
 
   const hint = el("span", { id: "delivery-hint", className: "hint" });
-  // One line over the field: what it is for, what the message will do, the key that sends it.
+  // One line over the field and Send: what it is for, what the message will do, the key that sends it.
   const head = el("div", { className: "composer-head" });
   head.append(fieldLabel, hint, el("span", { className: "hint keys", textContent: "Ctrl+Enter to send" }));
-  textField.append(head, text);
+  textField.append(text);
   const showHint = () => {
     if (otherHumanDriver()) {
       hint.textContent = "";
@@ -808,7 +808,7 @@ export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomS
   write.append(textField, sendBtn);
   const row = el("div", { className: "composer-row" });
   row.append(group, notice, cue, fourEyes, receipt, count);
-  root.replaceChildren(write, row);
+  root.replaceChildren(head, write, row);
   if (store && o.roomId && !text.value) {
     try { text.value = store.getItem(draftKey(o.roomId)) ?? ""; } catch { /* no draft */ }
   }
```

```diff
# web/src/dock.ts
new file mode 100644
--- /dev/null
+++ b/web/src/dock.ts
@@ -0,0 +1,69 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The dock's two heights (DESIGN.md, Dock). At rest it is one line: the composer's field and the
+// connection. It opens where the reader goes to write (focus, "/", a draft, a note the page puts in
+// the field) and stays open while the composer holds something to read or to send. The field is the
+// same element in both: only the attribute data-rest changes, and app.css hides the rest.
+
+import { el } from "./controls";
+
+export interface Dock {
+  sync(): void; // the composer changed without an event of its own: a prefilled note, a role change
+  dispose(): void;
+}
+
+// onResize is called when the dock's height changes: the page that follows its tail returns to it.
+export function mountDock(dock: HTMLElement, composer: HTMLElement, onResize: () => void): Dock {
+  const text = () => composer.querySelector<HTMLTextAreaElement>("textarea");
+  const holds = () => !!text()?.value || composer.querySelector('[aria-busy="true"]') !== null ||
+    [...composer.querySelectorAll<HTMLElement>(".notice, .steer-receipt, .composer-count")].some((e) => !e.hidden && !!e.textContent);
+  const sync = () => {
+    const field = composer.querySelector(".composer-field");
+    if (field && !field.querySelector("kbd")) {
+      const key = el("kbd", { className: "view-key composer-slash", textContent: "/" });
+      key.setAttribute("aria-hidden", "true"); // the field's aria-keyshortcuts says it
+      field.append(key);
+    }
+    const rest = !!field && !composer.hidden && !composer.contains(document.activeElement) && !holds();
+    if (rest === dock.hasAttribute("data-rest")) return;
+    dock.toggleAttribute("data-rest", rest);
+    onResize();
+  };
+  // A press elsewhere takes the focus before it lands. Folding then would move the page under the
+  // pointer, and the click would miss: the dock waits for the press to end.
+  let pressed = false;
+  const later = () => { setTimeout(() => { if (!pressed) sync(); }, 0); };
+  const down = (e: Event) => { pressed = !composer.contains(e.target as Node); };
+  const up = () => { pressed = false; later(); };
+  const escape = (e: KeyboardEvent) => {
+    if (e.key === "Escape" && !holds()) (document.activeElement as HTMLElement | null)?.blur();
+  };
+  addEventListener("pointerdown", down, true);
+  addEventListener("pointerup", up, true);
+  addEventListener("pointercancel", up, true);
+  composer.addEventListener("focusin", sync);
+  composer.addEventListener("focusout", later);
+  composer.addEventListener("input", sync);
+  composer.addEventListener("keydown", escape);
+  // The composer says things on its own time (an ack, a receipt, a refusal): each is a change to read.
+  const seen = new MutationObserver(later);
+  seen.observe(composer, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ["hidden", "aria-busy"] });
+  // The field grows with its text, and the session opens: heights no attribute here tells of.
+  const ro = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(onResize);
+  ro?.observe(dock);
+  sync();
+  return {
+    sync,
+    dispose() {
+      removeEventListener("pointerdown", down, true);
+      removeEventListener("pointerup", up, true);
+      removeEventListener("pointercancel", up, true);
+      composer.removeEventListener("focusin", sync);
+      composer.removeEventListener("focusout", later);
+      composer.removeEventListener("input", sync);
+      composer.removeEventListener("keydown", escape);
+      seen.disconnect();
+      ro?.disconnect();
+    },
+  };
+}
```

```diff
# web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -10,6 +10,7 @@ import { mountBrand } from "./brand";
 import { focusRow, lastVisibleSeq, liveTail, rememberAction } from "./chat";
 import { RoomConnection, type Options, type RoomEvent, type Snapshot } from "./conn";
 import { hasControls, mountControls, mountGuideComposer, mountStop, drives, rejection } from "./controls";
+import { mountDock } from "./dock";
 import { mountFollow } from "./follow";
 import { mountFork } from "./fork";
 import { mountNeeds } from "./needs";
@@ -215,6 +216,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   const follow = mountFollow(chatView);
   viewToggle.el.append(follow.button);
   forkPanel.after(follow.chip);
+  const dock = mountDock(footer, composerEl, () => follow.changed());
   // The room's keys (shortcuts.ts); e is the view toggle's own. Each answers whether it acted.
   const shortcuts = mountShortcuts({
     n: () => { const now = header.querySelector<HTMLButtonElement>(".now-link"); now?.click(); return !!now; },
@@ -350,8 +352,9 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   let events = 0; // the counters' last seq, for the dock's connection, on hover
   let lastEventAt: number | undefined; // the newest event's time: the pulse's evidence of life
   const showStatus = () => {
-    status.textContent = connection;
-    status.title = connection === "live" ? `${events} events` : "";
+    // Why, and when the page retries, is the banner's: the dock keeps one word.
+    status.textContent = connection.replace(/^(\w+) in .*$/, "$1…");
+    status.title = connection === "live" ? `${events} events` : connection;
   };
   // The strip renders from the state frame alone until a summary arrives: a summary
   // that cannot be fetched leaves the room's id, phase, driver and you in place.
@@ -393,7 +396,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // mounted page, rewriting them in place every second. It stops with the page, and on
   // its own once the page has left app (a re-mount or the "no such room" page replaced it).
   const ticker = setInterval(() => {
-    if (!app.contains(header)) { clearInterval(ticker); ro?.disconnect(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
+    if (!app.contains(header)) { clearInterval(ticker); ro?.disconnect(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); dock.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
     else { needsPanelView.refresh(); refreshStrip(); rail.tick(Date.now()); }
   }, 1000);
   // The summary loads on mount, then at most once a second while events it folds arrive
@@ -547,6 +550,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
         }
       }
       composer.refresh();
+      dock.sync(); // before the first paint: a restored draft opens it, an empty field rests
       team.refresh();
       stopControl.refresh();
       showSession();
```

```diff
# website/content/docs/use/interfaces/room-page.md
--- a/website/content/docs/use/interfaces/room-page.md
+++ b/website/content/docs/use/interfaces/room-page.md
@@ -105,7 +105,8 @@ The first three `Tab` stops are skip links: to the main content, the transcript
 ## Guide agent {#composer}
 
 Docked at the foot of an open room for collaborators and owners (hidden for watchers and on sealed
-rooms), the **Guide agent** bar has one **Send** button (`Ctrl`/`Cmd`+`Enter`) and keeps your draft
+rooms), the **Guide agent** bar rests on one line and opens when you press it or `/`. It folds again on
+`Esc` or a press elsewhere, once it is empty. It has one **Send** button (`Ctrl`/`Cmd`+`Enter`) and keeps your draft
 across reloads:
 
 | Mode | Reaches | When |
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/composer.test.ts test/dock.test.ts test/polish.test.ts test/room.test.ts && npx tsc --noEmit`
Expected: PASS. 188 passed.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/preview/page.ts web/src/app.css web/src/controls.ts web/src/dock.ts web/src/room.ts web/test/composer.test.ts web/test/dock.test.ts web/test/polish.test.ts web/test/room.test.ts website/content/docs/use/interfaces/room-page.md internal/humanapi/ui/dist
git commit -m "feat(web): rest the room's message box on one line"
```

## Pull request 2: decision cards and controls

### Task 3: One question per card

M7, M8, M9. A card asks its question, has one primary, and says under each act that starts a run what starts and its ceiling. The GitHub comment folds under "Do it from GitHub". The band already hides its Next line when a card exists, so nothing changes there.

**Files:**
- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/approval-help.ts`
- Modify: `web/src/needs.ts`
- Modify: `web/test/approval-help.test.ts`
- Modify: `web/test/needs.test.ts`
- Modify: `web/test/summary.test.ts`

**Interfaces:**
- Consumes: `busy`, `format.ts` `usd`, `person.ts` `personName` (Needs)
- Produces: `needs.ts` `taskLeft(s: Summary): number | undefined`; `needCard` takes an optional `left`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/approval-help.test.ts
--- a/web/test/approval-help.test.ts
+++ b/web/test/approval-help.test.ts
@@ -12,7 +12,7 @@ describe("rule prose", () => {
     for (const c of ["", "made.up", "__proto__", "<img src=x>"]) {
       const r = ruleFor(c);
       expect(JSON.stringify(r)).not.toContain(c || "\u0000");
-      expect(r.intent).toBe("Take an action the room's policy gates.");
+      expect(r.intent).toBe("Take an action the room's policy gates?");
     }
   });
 });
```

```diff
# web/test/needs.test.ts
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -5,7 +5,7 @@ import { nav, type NeedItem, type NeedsPage } from "../src/api";
 import type { Snapshot } from "../src/conn";
 import { RULES } from "../src/approval-help";
 import { approvalCard, rejection } from "../src/controls";
-import { mountNeeds, needCard, notSentText, settledFor, stallAfter, stalledText, unansweredText, type NeedHands } from "../src/needs";
+import { mountNeeds, needCard, notSentText, settledFor, stallAfter, stalledText, taskLeft, unansweredText, type NeedHands } from "../src/needs";
 import { NEED_FIXTURES } from "../preview/needs-fixtures";
 import { RoomState } from "../src/room-state";
 import type { Summary } from "../src/summary";
@@ -53,7 +53,7 @@ describe("the needs-you panel", () => {
     const { root, needs } = mount();
     needs.setSummary(sum([{ kind: "merge", id: "77", what: "a maintainer with admin merges PR #77", url: "https://github.com/o/r/pull/77" },
       { kind: "hold", id: "waiting_human_driver", what: "hand the driver back", url: "u" }]));
-    expect([...root.querySelectorAll("li.need .need-title")].map((l) => l.textContent)).toEqual(["Merge the pull request", "The task is on hold"]);
+    expect([...root.querySelectorAll("li.need .need-title")].map((l) => l.textContent)).toEqual(["Merge the pull request?", "Let the task go on?"]);
     expect(root.querySelector("li.need a.need-go")?.textContent).toBe("Open the pull request ↗");
     expect(needs.count()).toBe(2);
     needs.setSummary(sum([])); needs.refresh();
@@ -135,7 +135,7 @@ describe("the needs-you panel", () => {
       expect(b.textContent?.trim()).toBeTruthy();
       expect(root.querySelector(`#${b.getAttribute("aria-describedby")}`)).toBe(root.querySelector(".approval-command"));
     }
-    expect(root.querySelector('button[data-act="deny"]')?.classList.contains("deny")).toBe(true);
+    expect(root.querySelector('button[data-act="deny"]')?.className).toBe(""); // a refusal destroys nothing: no pink
   });
 });
 
@@ -537,10 +537,9 @@ describe("a need's one action", () => {
         deeper: { workflow: "careful", ceilingMicroUSD: 13_600_000 } },
       { hands: { retry: (deeper) => retries.push(deeper) } },
     );
-    expect(li.querySelector(".need-title")?.textContent).toBe("Retry the task, or run it again deeper");
+    expect(li.querySelector(".need-title")?.textContent).toBe("Run this task again?");
     const labels = [...li.querySelectorAll("button")].map((b) => b.textContent);
-    expect(labels).toContain("Retry");
-    expect(labels).toContain("Run again deeper (careful, up to $13.60)");
+    expect(labels).toEqual(["Retry", "Run again deeper"]);
     expect(li.querySelector("a.need-go")).toBeNull();
     const deeperBtn = li.querySelector<HTMLButtonElement>('button[data-act="need-retry-deeper"]')!;
     deeperBtn.click(); // first click asks to confirm
@@ -560,17 +559,75 @@ describe("a need's one action", () => {
     const retries: boolean[] = [];
     const hands = { retry: (deeper: boolean) => retries.push(deeper), openSession: () => {} };
     const plain = needCard({ kind: "recovery", id: "resume_budget", what: "w", issue: 12 }, { hands });
-    expect(plain.querySelector(".need-title")?.textContent).toBe("Retry the task");
+    expect(plain.querySelector(".need-title")?.textContent).toBe("Run this task again?");
     const held = needCard({ kind: "recovery", id: "budget-task", what: "w", issue: 12, retryHeld: true }, { hands });
-    expect(held.querySelector(".need-title")?.textContent).toBe("The task's cap leaves no room for another run");
+    expect(held.querySelector(".need-title")?.textContent).toBe("Close this room?");
     expect(held.querySelector('button[data-act="need-retry"]')).toBeNull();
     expect(held.querySelector('button[data-act="need-close"]')).not.toBeNull();
     expect(held.querySelector(".need-where")?.textContent).toContain("new task");
+    expect(held.querySelector("button.primary")?.textContent).toBe("Close the room…"); // the one act left
     const deeper = needCard({ kind: "recovery", id: "budget-task", what: "w", issue: 12, retryHeld: true,
       deeper: { workflow: "careful" } }, { hands });
-    expect(deeper.querySelector(".need-title")?.textContent).toBe("Run it again deeper");
+    expect(deeper.querySelector(".need-title")?.textContent).toBe("Run this task again, deeper?");
     expect(deeper.querySelector('button[data-act="need-retry"]')).toBeNull();
-    expect(deeper.querySelector('button[data-act="need-retry-deeper"]')?.textContent).toBe("Run again deeper (careful)");
+    expect(deeper.querySelector('button[data-act="need-retry-deeper"]')?.textContent).toBe("Run again deeper");
+  });
+
+  // One card, one question, one blue answer; pink is for an act that loses something.
+  it("asks a question, with one primary answer and no pink one, on every kind it can answer here", async () => {
+    const hands: NeedHands = { openSession() {}, focusCoordination() {}, focusCapability() {}, openTeam() {}, retry() {}, answer() {}, split() {}, plan() {} };
+    const items = [...NEED_FIXTURES, { kind: "recovery", id: "r", what: "w", deeper: { workflow: "careful" } }, { kind: "question", act: "answer", id: "q", what: "w" },
+      { kind: "plan_confirmation", act: "split", id: "s", what: "w" }, { kind: "plan_review", act: "plan", id: "p", what: "w" }, { kind: "mention", id: "m", what: "w" },
+      { kind: "capability_approval", id: "c", what: "w" }];
+    for (const n of items) {
+      const li = needCard(n as NeedItem, { hands, release: () => {} });
+      expect(li.querySelector(".need-title")?.textContent, n.kind).toMatch(/\?$/);
+      expect(li.querySelectorAll("button.primary").length, n.kind).toBeLessThanOrEqual(1);
+      if (li.querySelector(".need-act button")) expect(li.querySelectorAll("button.primary").length, n.kind).toBe(1);
+      expect(li.querySelector("button.destructive"), n.kind).toBeNull();
+    }
+  });
+
+  it("says under each act that starts a run what starts and what it may cost", () => {
+    const hands: NeedHands = { openSession() {}, retry() {}, split() {}, plan() {}, answer() {} };
+    const lines = (n: Partial<NeedItem>, left?: number) => [...needCard({ id: "x", what: "w", ...n } as NeedItem, { hands, left }).querySelectorAll(".need-starts")].map((e) => e.textContent);
+    const recovery = { kind: "recovery", deeper: { workflow: "careful", ceilingMicroUSD: 13_600_000 } };
+    expect(lines(recovery, 2_460_000)).toEqual([
+      "A new run, same workflow. Up to $2.46, what this task has left.",
+      "A new run under the careful workflow. Up to $13.60 for the task.",
+      "Nothing runs again.",
+    ]);
+    // Never nothing: a ceiling the broker does not know is said as such.
+    expect(lines({ kind: "recovery", deeper: { workflow: "careful" } })).toEqual([
+      "A new run, same workflow. Cost not known.",
+      "A new run under the careful workflow. Cost not known.",
+      "Nothing runs again.",
+    ]);
+    expect(lines({ kind: "plan_review", act: "plan" }, 1_000_000)[0]).toBe("The implementer starts. Up to $1.00, what this task has left.");
+    expect(lines({ kind: "plan_confirmation", act: "split" })[0]).toBe("Each part is its own task, opened one at a time, on your daily budget. Cost not known.");
+    expect(lines({ kind: "question", act: "answer" })).toEqual(["The scoper starts again with your answer. Cost not known."]);
+  });
+
+  it("folds the GitHub comment a button here performs, and keeps it in the open where no button does", () => {
+    const n = { kind: "recovery", id: "r", issue: 12, url: "https://github.com/o/r/issues/12", what: "a maintainer comments `/factory retry` on issue #12 to run it again, or closes the room" } as NeedItem;
+    const li = needCard(n, { hands: { retry() {} } });
+    expect(li.querySelector(":scope > .need-what")).toBeNull();
+    const fold = li.querySelector<HTMLDetailsElement>("details.need-github")!;
+    expect(fold.open).toBe(false);
+    expect(fold.querySelector("summary")?.textContent).toBe("Do it from GitHub");
+    expect(fold.querySelector("code")?.textContent).toBe("/factory retry");
+    expect(fold.querySelector("a")?.getAttribute("href")).toBe("https://github.com/o/r/issues/12");
+    const away = needCard(n, { hands: {}, roomActs: new Set() });
+    expect(away.querySelector(":scope > .need-what")?.textContent).toContain("/factory retry");
+    expect(away.querySelector("details.need-github")).toBeNull();
+  });
+
+  it("reads what the task has left from the summary, and only a settled spend", () => {
+    const left = (status: Record<string, unknown>) => taskLeft({ status } as never);
+    expect(left({ spend: { usedMicroUSD: 2_640_000, limitMicroUSD: 5_100_000 }, spendFinal: true })).toBe(2_460_000);
+    expect(left({ spend: { usedMicroUSD: 6_000_000, limitMicroUSD: 5_100_000 }, spendFinal: true })).toBeUndefined();
+    expect(left({ spend: { usedMicroUSD: 1, limitMicroUSD: 0 } })).toBeUndefined();
+    expect(left({})).toBeUndefined();
   });
   it("never links a need back to the room page it sits on", async () => {
     const { root } = await draw({ hands: { openSession: () => {}, focusCoordination: () => {} } });
@@ -637,7 +694,7 @@ describe("room cards acting on the page (phase G2)", () => {
     const decline = card.querySelector<HTMLButtonElement>('button[data-act="need-split-decline"]')!;
     expect(accept.textContent).toBe("Accept the split");
     expect(decline.textContent).toBe("Run it whole");
-    expect(card.querySelector(".need-where")?.textContent).toMatch(/daily budget/i);
+    expect(card.querySelector(".need-starts")?.textContent).toMatch(/daily budget/i);
     accept.click();
     refuse();
     decline.click();
@@ -690,7 +747,8 @@ describe("room cards acting on the page (phase G2)", () => {
     const retry = card.querySelector<HTMLButtonElement>('button[data-act="need-retry"]')!;
     const deeper = card.querySelector<HTMLButtonElement>('button[data-act="need-retry-deeper"]')!;
     expect(retry.textContent).toBe("Retry");
-    expect(deeper.textContent).toBe("Run again deeper (careful, up to $13.60)");
+    expect(deeper.textContent).toBe("Run again deeper");
+    expect(card.textContent).toContain("Up to $13.60 for the task.");
     retry.click(); retry.click();
     refuse();
     deeper.click(); deeper.click();
```

```diff
# web/test/summary.test.ts
--- a/web/test/summary.test.ts
+++ b/web/test/summary.test.ts
@@ -35,7 +35,7 @@ describe("needsItems", () => {
     const s = base();
     s.needsYou = [{ kind: "hold", id: "waiting_human_driver", what: "hand the driver back", url: "https://rooms.example/r/3kq7x2ma" }];
     const block = needs(s);
-    expect(block.textContent).toContain("The task is on hold");
+    expect(block.textContent).toContain("Let the task go on?");
     expect(block.textContent).toContain("hand the driver back");
     expect(block.textContent).not.toMatch(/Approval|Review and decide/);
     expect(block.querySelector("a")).toBeNull();
@@ -46,7 +46,7 @@ describe("needsItems", () => {
     const s = base();
     s.needsYou = [{ kind: "merge", id: "7", what: "merge PR #7: tick bypass", url: "https://github.com/o/r/pull/7" }];
     const block = needs(s);
-    expect(block.querySelector(".need-title")?.textContent).toBe("Merge the pull request");
+    expect(block.querySelector(".need-title")?.textContent).toBe("Merge the pull request?");
     expect(block.textContent).toContain("merge PR #7: tick bypass");
     expect(block.querySelector("a")?.getAttribute("href")).toBe("https://github.com/o/r/pull/7");
     expect(block.textContent).not.toMatch(/Review and decide/);
@@ -71,7 +71,7 @@ describe("needsItems", () => {
       what: "@alice answers the scoper's question by editing issue #3, then a maintainer re-applies `factory/ready`; or a maintainer comments `/factory retry` to proceed on its assumption" }];
     const items = [...needs(s).children];
     expect(items).toHaveLength(1);
-    expect(items[0].querySelector(".need-title")?.textContent).toBe("Answer the scoper's question");
+    expect(items[0].querySelector(".need-title")?.textContent).toBe("Can you answer the scoper?");
     expect(items[0].querySelector(".need-what")?.textContent).toMatch(/^@alice answers the scoper's question by editing issue #3/);
     expect(items[0].querySelector("a")?.getAttribute("href")).toBe("https://github.com/o/r/issues/3");
     expect(items[0].querySelector("a")?.textContent).toBe("Answer on the issue ↗");
@@ -87,7 +87,7 @@ describe("needsItems", () => {
     const s = base();
     s.needsYou = [approveToMerge];
     const block = needs(s);
-    expect(block.querySelector(".need-title")?.textContent).toBe("Approve the pull request");
+    expect(block.querySelector(".need-title")?.textContent).toBe("Approve the pull request?");
     expect(block.querySelector("a.need-go")?.textContent).toBe("Approve the head on the pull request ↗");
     expect(block.textContent).toContain("the merge gate reads the approval there");
     expect(block.textContent).not.toContain("Merge the pull request");
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/approval-help.test.ts test/needs.test.ts test/summary.test.ts`
Expected: FAIL. 15 failed, 122 passed.

- [ ] **Step 3: Write the code**

```diff
# web/DESIGN.md
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -313,7 +313,13 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
 - **Primary:** Signal Blue fill with ink-on-accent text (approve, Send, Open the pull request).
   Send keeps the open composer field's height (two lines) and sits at its bottom edge: a field
   that grows with its text never stretches it. Steer now, the secondary button beside it, matches.
-- **Ghost (deny):** the destructive word, no border until hovered, then a 10 % pink tint.
+- **One question, one blue answer.** A card in Needs you is headed by the question it asks; one
+  answer is Primary, the others secondary. Under each answer that starts a run: what starts and its
+  ceiling, or "Cost not known." when the broker holds none.
+- **Destructive (pink)** is for an act that destroys or stops something (Stop, interrupt, close the
+  room). An act that only spends (Retry) or refuses (Deny) is never pink.
+- **Ghost (deny):** the destructive word, no border until hovered, then a 10 % pink tint: `Stop now`
+  on a skill.
 - **Secondary** (`button.secondary`): an act beside a fact, small muted text, no fill and no
   border until the hover ring. The rail's `Stop offering <skill>` wears it: it stops offering a
   skill, so it must never look like the band's destructive Stop, which stops the task.
```

```diff
# web/src/app.css
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -433,6 +433,7 @@ button.send[aria-busy="true"] .icon { display: none; }
   .dock-meta .theme-toggle { flex: none; white-space: nowrap; }
   .page-dock .status { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
   .composer-head .keys { display: none; }
+  .need-choice { flex-basis: 100%; max-width: none; justify-items: stretch; }
   .seg input { inset: -8px 0; }
   /* Touch: every form control is a full target, not only the dock's. */
   .controls button, .controls select, .controls input:not([type="checkbox"]), .needs button, .approval-decide input, .fork button, .fork input, .new-room button, .new-room input { min-height: var(--hit); box-sizing: border-box; }
@@ -993,7 +994,17 @@ input::placeholder, textarea::placeholder { color: var(--placeholder); }
 .need-plan p { margin: 4px 0 0; }
 .need-plan .need-plan-head { color: var(--muted-foreground); }
 .need-plan ol, .need-plan ul { margin: 2px 0 0; padding-left: 20px; overflow-wrap: anywhere; }
-.need-act { display: flex; flex-wrap: wrap; gap: 6px 12px; align-items: center; margin-top: 4px; }
+.need-act { display: flex; flex-wrap: wrap; gap: 12px 16px; align-items: center; margin-top: 4px; }
+/* An answer that starts something: its button, and under it what starts and what it may cost. */
+.need-act:has(> .need-choice) { align-items: flex-start; }
+.need-choice { display: grid; gap: 4px; justify-items: start; flex: 0 1 auto; max-width: 18rem; min-width: 0; }
+.need-choice > .confirm { display: flex; flex-wrap: wrap; gap: 6px; }
+.need-starts { margin: 0; font-size: var(--text-small); color: var(--muted-foreground); text-wrap: pretty; }
+.need-with-field { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
+.need-act input[name="answer"] { max-width: 32rem; }
+.need-github { font-size: var(--text-small); }
+.need-github > summary { cursor: pointer; color: var(--muted-foreground); }
+.need-github > p { margin: 4px 0 0; }
 .need-act button { font-weight: 700; padding: 0 14px; }
 .need-act input[type="text"] { flex: 1 1 200px; min-width: 140px; }
 /* The link out reads as the card's button: the primary fill, a full target; its arrow says it leaves. */
@@ -1002,6 +1013,8 @@ a.need-go {
   border-radius: var(--radius-control); background: var(--primary); color: var(--primary-foreground); font-weight: 700; text-decoration: none;
   transition-property: box-shadow, scale; transition-duration: 150ms; transition-timing-function: ease-out;
 }
+/* One blue answer per card: beside a button that is it, and in the GitHub fold, the link steps back. */
+.need-act:has(button.primary) a.need-go, .need-github a.need-go { background: transparent; color: var(--link); border: 1px solid var(--border); font-weight: 500; }
 a.need-go:hover { box-shadow: var(--shadow-border-hover); text-decoration: underline; }
 @media (prefers-reduced-motion: no-preference) { a.need-go:active { scale: .96; } }
 .need-where { color: var(--muted-foreground); font-size: var(--text-small); }
@@ -1269,7 +1282,7 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 }
 
 /* Approval card: the plain-words block leads, the raw command folds under details. */
-.approval-intent { margin: 0; font-weight: 500; }
+.approval-intent { margin: 0; font-weight: 700; }
 .approval-why, .approval-deadline, .approval-status { margin: 0; font-size: var(--text-small); overflow-wrap: anywhere; }
 .approval-outcomes { display: grid; gap: 2px; font-size: var(--text-small); }
 .approval-outcomes p { margin: 0; }
```

```diff
# web/src/approval-help.ts
--- a/web/src/approval-help.ts
+++ b/web/src/approval-help.ts
@@ -7,43 +7,44 @@
 
 import { span } from "./duration";
 
+// intent is the card's heading: the question the viewer answers.
 export interface Rule { intent: string; why: string; approve: string; deny: string }
 
 const DENIED = "the agent is told no and none of it runs; it may try another way.";
 
 export const RULES: Record<string, Rule> = {
   "forge.push": {
-    intent: "Push commits to the forge.",
+    intent: "Push commits to the forge?",
     why: "The room's policy asks a person before any push to the forge.",
     approve: "the push goes out and the run continues.",
     deny: `nothing is pushed; ${DENIED}`,
   },
   "forge.pr": {
-    intent: "Open or change a pull request.",
+    intent: "Open or change a pull request?",
     why: "The room's policy asks a person before a pull request is opened or changed.",
     approve: "the pull request action goes ahead.",
     deny: `no pull request is touched; ${DENIED}`,
   },
   "forge.other": {
-    intent: "Run a command that may write to the forge.",
+    intent: "Run a command that may write to the forge?",
     why: "The command is outside the shapes the broker can read as safe (an allowlist): a forge write, an alias or an expansion it cannot see through.",
     approve: "the command runs as written, with the run's forge access.",
     deny: `the command does not run; ${DENIED}`,
   },
   "mcp.write": {
-    intent: "Call an MCP tool that can write.",
+    intent: "Call an MCP tool that can write?",
     why: "The tool is not on the run's read-only list, so it may change something outside the room.",
     approve: "the tool call goes ahead.",
     deny: `the tool is not called; ${DENIED}`,
   },
   "shell.high": {
-    intent: "Run a command its own harness flagged as high risk.",
+    intent: "Run a command its own harness flagged as high risk?",
     why: "The harness labelled the command high risk and no other rule matched it.",
     approve: "the command runs as written.",
     deny: `the command does not run; ${DENIED}`,
   },
   "egress.new": {
-    intent: "Reach a network destination outside the run's egress allow-lists.",
+    intent: "Reach a network destination outside the run's egress allow-lists?",
     why: "The destination is not on the run's egress allow-lists.",
     approve: "the connection is allowed for this call.",
     deny: `no connection is made; ${DENIED}`,
@@ -51,7 +52,7 @@ export const RULES: Record<string, Rule> = {
 };
 
 const GENERIC: Rule = {
-  intent: "Take an action the room's policy gates.",
+  intent: "Take an action the room's policy gates?",
   why: "The room's policy asks a person before this kind of action.",
   approve: "the action goes ahead.",
   deny: `the action does not run; ${DENIED}`,
```

```diff
# web/src/needs.ts
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -15,7 +15,8 @@ import { focusRow } from "./chat";
 import type { Frame, Snapshot } from "./conn";
 import { act, approvalAnchor, approvalCard, button, confirmButton, el, keyed, named, rejection, type Sender } from "./controls";
 import type { RoomState } from "./room-state";
-import { inlineCode, needsItems, type ProposedPlan, type Summary } from "./summary";
+import { usd } from "./format";
+import { inlineCode, needsItems, spendWords, type ProposedPlan, type Summary } from "./summary";
 
 // routeEvery is how often the panel asks the route. refresh runs on every frame the page draws — the
 // ticker's one a second, and each event a replay delivers — and one read is a scan of every room the
@@ -112,31 +113,48 @@ export interface NeedHands {
   plan?(decision: "approve" | "revise" | "split", note?: string): void;
 }
 
-// What each kind asks, in a heading's words; the item's own sentence follows it.
+// What each kind asks, as the question its buttons answer; the item's own sentence follows it.
 const NEED_TITLE: Record<string, string> = {
-  plan_confirmation: "Confirm the proposed plan",
-  plan_review: "Review the proposed plan",
-  question: "Answer the scoper's question",
-  mention: "Mentioned in Team",
-  merge: "Merge the pull request",
-  review: "Review the pull request",
-  failed_check: "A check needs a re-run",
-  capability_approval: "Review capability request",
-  hold: "The task is on hold",
+  plan_confirmation: "Split this task into parts?",
+  plan_review: "Is this plan right?",
+  question: "Can you answer the scoper?",
+  mention: "Can you answer in Team?",
+  merge: "Merge the pull request?",
+  review: "Review the pull request?",
+  failed_check: "Run the failed check again?",
+  capability_approval: "Run this cloud check?",
+  hold: "Let the task go on?",
 };
 
 // recoveryTitle names only what the card offers: Retry unless the task cap holds (F-4), and Run
 // again deeper only when a deeper workflow is offered.
 export function recoveryTitle(n: NeedItem): string {
-  if (n.retryHeld) return n.deeper?.workflow ? "Run it again deeper" : "The task's cap leaves no room for another run";
-  return n.deeper?.workflow ? "Retry the task, or run it again deeper" : "Retry the task";
+  if (n.retryHeld) return n.deeper?.workflow ? "Run this task again, deeper?" : "Close this room?";
+  return "Run this task again?";
+}
+
+// taskLeft is what the task may still spend: its limit less what it spent, the most any new run of it
+// can cost. undefined while the broker does not know it (no limit, no price, a figure that may move).
+export function taskLeft(s: Summary): number | undefined {
+  const { usedMicroUSD: used = 0, limitMicroUSD: limit = 0 } = s.status.spend ?? {};
+  if (used <= 0 || limit <= used || spendWords(s.status) === "spend settling") return undefined;
+  return limit - used;
+}
+
+const costNotKnown = "Cost not known.";
+const leftWords = (left?: number) => (left ? `Up to ${usd(left)}, what this task has left.` : costNotKnown);
+
+// choice is one answer: its control, and under it what pressing it starts and may cost.
+function choice(control: Node, line: string): HTMLElement {
+  const c = el("div", { className: "need-choice" });
+  c.append(control, el("p", { className: "need-starts", textContent: line }));
+  return c;
 }
 
 const isHttps = (url?: string) => { try { return !!url && new URL(url).protocol === "https:"; } catch { return false; } };
 const isGitHubUrl = (url?: string) => { try { const u = url ? new URL(url) : null; return !!u && u.protocol === "https:" && u.hostname === "github.com"; } catch { return false; } };
 const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
 const primary = (b: HTMLButtonElement) => { b.classList.add("primary"); return b; };
-const usdFmt = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 2 });
 
 // outLink is the action done elsewhere (GitHub): a button-shaped link, marked as opening a new tab.
 // Not https: the label and the URL as text, as every link on this page.
@@ -205,16 +223,17 @@ export interface GitHubApproveCtx {
   get?: typeof fetch;
 }
 
-export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => void; roomActs?: ReadonlySet<string>; plan?: ProposedPlan; githubApprove?: GitHubApproveCtx }): HTMLLIElement {
+export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => void; roomActs?: ReadonlySet<string>; plan?: ProposedPlan; githubApprove?: GitHubApproveCtx; left?: number }): HTMLLIElement {
   const li = el("li", { className: "need" });
   li.dataset.kind = n.kind;
   const type = n.type || needType(n.kind);
   if (type) li.dataset.type = type;
-  const title = n.kind === "merge" && n.approve ? "Approve the pull request" : n.kind === "recovery" ? recoveryTitle(n)
+  const title = n.kind === "merge" && n.approve ? "Approve the pull request?" : n.kind === "recovery" ? recoveryTitle(n)
     : NEED_TITLE[n.kind] ?? cap(n.kind.replace(/_/g, " "));
   const what = el("p", { className: "need-what" });
   what.append(...inlineCode(n.what));
   li.append(el("p", { className: "need-title", textContent: title }), what);
+  let performed = false; // a button here does what the item's GitHub comment would
   if (n.why) li.append(el("p", { className: "need-why", textContent: `Why: ${n.why}` }));
   if (n.kind === "plan_review" && ctx.plan?.task) li.append(planFold(ctx.plan));
   const bar = el("div", { className: "need-act" });
@@ -240,8 +259,8 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
   } else if (a?.kind === "release") {
     // A hold the driver releases: one press here, when the viewer drives; else the Driver group.
     if (/wait for the other run/.test(label)) bar.append(where("Nothing to do here: the task starts when the other run in the room ends."));
-    else if (ctx.release) bar.append(primary(button("Hand the driver back to the factory", "need-release", ctx.release)));
-    else if (ctx.hands.openSession) bar.append(button("Open Session › Driver", "need-driver", () => ctx.hands.openSession!("driver")), where(cap(label) + ", from the Driver group."));
+    else if (ctx.release) bar.append(choice(primary(button("Hand the driver back to the factory", "need-release", ctx.release)), `The factory starts the task's next run. ${leftWords(ctx.left)}`));
+    else if (ctx.hands.openSession) bar.append(primary(button("Open Session › Driver", "need-driver", () => ctx.hands.openSession!("driver"))), where(cap(label) + ", from the Driver group."));
     else bar.append(where(cap(label) + ", under Session › Driver."));
   } else if (a?.kind === "decide" && a.url?.endsWith("#coordination")) {
     const go = cap(label.replace(/ in the parent room$/, ""));
@@ -254,12 +273,13 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
       ctx.hands.answer!(text);
     };
     input.onkeydown = (e) => { if (e.key === "Enter") { e.preventDefault(); submit(); } };
-    bar.append(input, primary(button("Answer", "need-answer", submit)));
+    performed = true;
+    bar.append(input, choice(primary(button("Answer", "need-answer", submit)), `The scoper starts again with your answer. ${leftWords(ctx.left)}`));
   } else if (actKind === "split" && ctx.hands.split && actEnabled("split")) {
+    performed = true;
     bar.append(
-      primary(button("Accept the split", "need-split-accept", () => ctx.hands.split!("accept"))),
-      button("Run it whole", "need-split-decline", () => ctx.hands.split!("decline")),
-      where("Accepting opens the parts one at a time and charges your daily budget."),
+      choice(primary(button("Accept the split", "need-split-accept", () => ctx.hands.split!("accept"))), `Each part is its own task, opened one at a time, on your daily budget. ${costNotKnown}`),
+      choice(button("Run it whole", "need-split-decline", () => ctx.hands.split!("decline")), `The implementer starts on the whole task. ${leftWords(ctx.left)}`),
     );
   } else if (actKind === "plan" && ctx.hands.plan && actEnabled("plan")) {
     const note = named(el("input", { type: "text", name: "planNote", maxLength: 1024, placeholder: "One-line revision note…" }), "Revision note for the plan");
@@ -270,30 +290,33 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
     };
     note.onkeydown = (e) => { if (e.key === "Enter") { e.preventDefault(); revise(); } };
     li.dataset.offers = "plan";
+    performed = true;
+    const revision = el("div", { className: "need-with-field" });
+    revision.append(note, button("Revise", "need-plan-revise", revise));
     bar.append(
-      primary(button("Approve", "need-plan-approve", () => ctx.hands.plan!("approve"))),
-      note,
-      button("Revise", "need-plan-revise", revise),
-      button("Split", "need-plan-split", () => ctx.hands.plan!("split")),
+      choice(primary(button("Approve", "need-plan-approve", () => ctx.hands.plan!("approve"))), `The implementer starts. ${leftWords(ctx.left)}`),
+      choice(revision, `The scoper plans again with your note. ${leftWords(ctx.left)}`),
+      choice(button("Split", "need-plan-split", () => ctx.hands.plan!("split")), `The scoper splits the plan into parts. ${costNotKnown}`),
     );
   } else if (n.kind === "recovery") {
     if (n.retryHeld && !n.deeper?.workflow) {
       // F-4: the factory refuses a plain retry; the cap is part of the task's spec.
-      if (ctx.hands.openSession) bar.append(button("Close the room…", "need-close", () => ctx.hands.openSession!("close")));
+      if (ctx.hands.openSession) bar.append(primary(button("Close the room…", "need-close", () => ctx.hands.openSession!("close"))));
       bar.append(where("Raise the cap on a new task: a retry here would stop at the same cap."));
     } else if (ctx.hands.retry && actEnabled("retry")) {
-      if (!n.retryHeld) bar.append(confirmButton("Retry", "need-retry", () => ctx.hands.retry!(false)));
+      performed = true;
+      if (!n.retryHeld) bar.append(choice(confirmButton("Retry", "need-retry", () => ctx.hands.retry!(false), undefined, { tone: "primary" }),
+        `A new run, same workflow. ${leftWords(ctx.left)}`));
       if (n.deeper?.workflow) {
-        const ceil = n.deeper.ceilingMicroUSD && n.deeper.ceilingMicroUSD > 0
-          ? `, up to ${usdFmt.format(n.deeper.ceilingMicroUSD / 1e6)}`
-          : "";
-        bar.append(confirmButton(`Run again deeper (${n.deeper.workflow}${ceil})`, "need-retry-deeper", () => ctx.hands.retry!(true)));
+        const ceil = n.deeper.ceilingMicroUSD ?? 0;
+        bar.append(choice(confirmButton("Run again deeper", "need-retry-deeper", () => ctx.hands.retry!(true), undefined, { tone: n.retryHeld ? "primary" : "plain" }),
+          `A new run under the ${n.deeper.workflow} workflow. ${ceil > 0 ? `Up to ${usd(ceil)} for the task.` : costNotKnown}`));
       }
-      if (ctx.hands.openSession) bar.append(button("Close the room…", "need-close", () => ctx.hands.openSession!("close")));
+      if (ctx.hands.openSession) bar.append(choice(button("Close the room…", "need-close", () => ctx.hands.openSession!("close")), "Nothing runs again."));
     } else if (ctx.roomActs && !ctx.roomActs.has("retry") && isGitHubUrl(n.url)) {
       bar.append(outLink(label, n.url!), where(githubLine(n)));
     } else if (ctx.hands.openSession) {
-      bar.append(button("Close the room…", "need-close", () => ctx.hands.openSession!("close")));
+      bar.append(choice(primary(button("Close the room…", "need-close", () => ctx.hands.openSession!("close"))), "Nothing runs again."));
     } else {
       bar.append(where("Only a maintainer can retry this task."));
     }
@@ -327,6 +350,16 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
     if (url && isHttps(url)) bar.append(where(githubLine(n)));
   }
   li.append(bar, status);
+  // The comment that does the same on GitHub is one way of two: folded where a button here does it.
+  if (performed && n.what.includes("`/factory")) {
+    const fold = el("details", { className: "need-github" });
+    const p = el("p");
+    p.append(...what.childNodes);
+    what.remove();
+    if (isGitHubUrl(n.url)) p.append(". ", outLink("Open the issue", n.url!));
+    fold.append(el("summary", { textContent: "Do it from GitHub" }), p);
+    li.append(fold);
+  }
   return li;
 }
 
@@ -446,12 +479,14 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
       roomActs: enabledActs,
       plan: proposedPlan,
       githubApprove,
+      left,
     };
   };
   // The confirmations of accepted acts whose card left, each until its time (settledFor).
   let settled: { text: string; until: number }[] = [];
   let listedItems: NeedItem[] | undefined;
   let proposedPlan: ProposedPlan | undefined;
+  let left: number | undefined; // what the task may still spend
   let summarisedItems: NeedItem[] = [];
   const cards = new Map<string, HTMLLIElement>();
 
@@ -498,7 +533,6 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
     const approve = button("Approve", "approve", send("approved"));
     approve.classList.add("primary");
     const deny = button("Deny", "deny", send("denied"));
-    deny.classList.add("deny");
     // Each button names what it decides: "approve" alone repeats on every card.
     for (const e of [reason, approve, deny]) e.setAttribute("aria-describedby", command.id);
     const bar = el("div", { className: "approval-decide" });
@@ -539,7 +573,7 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
     const c = ctx();
     const actSig = [...enabledActs].sort().join(",");
     const items = (listedItems ?? summarisedItems).map((n) => {
-      const key = JSON.stringify([n, !!c.release, !!c.hands.answer, !!c.hands.split, !!c.hands.plan, !!c.hands.retry, !!c.hands.openTeam, actSig,
+      const key = JSON.stringify([n, !!c.release, !!c.hands.answer, !!c.hands.split, !!c.hands.plan, !!c.hands.retry, !!c.hands.openTeam, actSig, c.left ?? 0,
         n.kind === "plan_review" ? c.plan ?? null : null,
         n.kind === "merge" ? [!!c.githubApprove, c.githubApprove?.head ?? "", !!c.githubApprove?.blocked] : null]);
       let li = cards.get(key);
@@ -636,6 +670,7 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
     setSummary(s: Summary): void {
       summarisedItems = needsItems(s);
       proposedPlan = s.status.proposedPlan;
+      left = taskLeft(s);
       prHead = s.status.pr?.head;
       prApprovable = s.status.pr?.approvable;
       render();
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/approval-help.test.ts test/needs.test.ts test/summary.test.ts && npx tsc --noEmit`
Expected: PASS. 137 passed.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/approval-help.ts web/src/needs.ts web/test/approval-help.test.ts web/test/needs.test.ts web/test/summary.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): ask one question per card, and say what each answer starts and costs"
```

### Task 4: Take over, Stop and Send say what they can do

M10, M11. "Take over" says what stops and how to give it back. Stop shows only while something can be stopped. Send is secondary while no run is on.

**Files:**
- Modify: `web/DESIGN.md`
- Modify: `web/src/controls.ts`
- Modify: `web/src/room.ts`
- Modify: `web/src/settingslink.ts`
- Modify: `web/test/composer.test.ts`
- Modify: `web/test/controls.test.ts`
- Modify: `web/test/room.test.ts`
- Modify: `website/content/docs/use/interfaces/room-page.md`
- Modify: `website/content/docs/use/workflow/following-and-steering.md`

**Interfaces:**
- Consumes: `ConfirmOptions.tone` (Needs)
- Produces: `controls.ts` `takeNote(holder: string): string`; `settingslink.ts` `ensureSkipTo` takes an optional `after`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/composer.test.ts
--- a/web/test/composer.test.ts
+++ b/web/test/composer.test.ts
@@ -379,6 +379,19 @@ describe("Now (next step) under a system holder", () => {
   });
 });
 
+describe("Send's rank", () => {
+  it("is primary only while a run is on: a note for a later run is not the page's one act", () => {
+    const c = setup();
+    expect(c.send.classList.contains("primary")).toBe(false);
+    c.state.apply(event(1, "participant", "system:room-broker", { principal: "agent:r1", change: "joined" }));
+    c.composer.refresh();
+    expect(c.send.classList.contains("primary")).toBe(true);
+    c.state.apply(event(2, "participant", "system:room-broker", { principal: "agent:r1", change: "left" }));
+    c.composer.refresh();
+    expect(c.send.classList.contains("primary")).toBe(false);
+  });
+});
+
 describe("the composer's one line of words", () => {
   it("puts the label, what the message will do and the key above the field, on one line", () => {
     const c = setup();
```

```diff
# web/test/controls.test.ts
--- a/web/test/controls.test.ts
+++ b/web/test/controls.test.ts
@@ -2,7 +2,7 @@ import { readdirSync, readFileSync } from "node:fs";
 import { join } from "node:path";
 import { afterEach, describe, expect, it, vi } from "vitest";
 import type { Frame, Snapshot } from "../src/conn";
-import { confirmButton, hasControls, mountComposer, mountControls, mountGuideComposer, mountStop, rejection } from "../src/controls";
+import { confirmButton, hasControls, mountComposer, mountControls, mountGuideComposer, mountStop, rejection, takeNote } from "../src/controls";
 import { RoomState } from "../src/room-state";
 import { newRoomForm } from "../src/view";
 
@@ -272,8 +272,10 @@ describe("mountControls", () => {
     const c = setup(you("human:o", "owner"));
     expect(c.btn("driver_request")).not.toBeNull(); // asking first is still open to an owner
     c.btn("driver_take")!.click(); // no reason given: it asks for one before it arms
-    expect(c.notices.at(-1)).toBe("Say why you take the driver token.");
-    expect(c.btn("driver_take")!.textContent).toBe("take");
+    expect(c.notices.at(-1)).toBe("Say why you take over.");
+    expect(c.btn("driver_take")!.textContent).toBe("Take over");
+    expect(takeNote("system:factory")).toBe("The factory starts no new run of this task until you give the driver token back, here under Driver.");
+    expect(takeNote("human:b")).toBe("human:b stops driving this room; give the driver token back here, under Driver.");
     expect(c.sent).toHaveLength(0);
     c.field<HTMLInputElement>("takeReason").value = "the driver is away";
     c.btn("driver_take")!.click();
@@ -383,10 +385,10 @@ describe("the control groups", () => {
     close.click(); (root.querySelector('button[data-act="close"]') as HTMLButtonElement).click();
     expect(sent.at(-1)).toMatchObject({ action: { kind: "close" } });
     expect(root.querySelector('button[data-act="interrupt"]')?.classList.contains("destructive")).toBe(true);
-    for (const a of ["driver_take", "promote_queued"]) {
-      const b = root.querySelector<HTMLElement>(`[data-act="${a}"]`);
-      expect(b === null || b.classList.contains("destructive"), a).toBe(true);
-    }
+    const promote = root.querySelector<HTMLElement>('[data-act="promote_queued"]');
+    expect(promote === null || promote.classList.contains("destructive")).toBe(true);
+    // Taking over stops nobody's work for good: not pink, and its note says how to undo it.
+    expect(root.querySelector('[data-act="driver_take"]')?.classList.contains("destructive")).toBe(false);
   });
 
   it("puts the confirm back after 10 s, and the cancel returns the focus to the button", () => {
@@ -456,7 +458,7 @@ describe("the control groups", () => {
     t.root.querySelector<HTMLButtonElement>('button[data-act="driver_take"]')!.click();
     t.state.apply({ ...queued(5, "system:room-broker", ""), type: "state_changed", payload: { kind: "room_phase", phase: "Closed" } });
     t.controls.refresh();
-    expect(t.root.querySelector('button[data-act="driver_take"]')!.textContent).toBe("take");
+    expect(t.root.querySelector('button[data-act="driver_take"]')!.textContent).toBe("Take over");
     // The queue hides for a watcher: its steer now disarms.
     const w = { ...you("human:a", "owner") };
     const q = setup(w);
@@ -575,6 +577,9 @@ describe("the control groups", () => {
     const stop = mountStop(host, { send: (f) => { sent.push(f); return true; } }, state, () => viewer, () => stopEnabled);
     const stopBtn = () => [...host.querySelectorAll<HTMLButtonElement>('button[data-act="stop_task"]')].find(shown) ?? null;
     expect(stopBtn()).toBeNull(); // no summary yet
+    // An escalated task runs nothing: its card closes the room or runs it again.
+    stop.setSummary({ status: { phase: "Escalated", issue: null } } as never);
+    expect(stopBtn()).toBeNull();
     stop.setSummary({ status: { phase: "Implementing", issue: null } } as never);
     expect(stopBtn()!.textContent).toBe("Stop");
     expect(host.querySelector('input[name="stopDiscard"]')).toBeNull();
```

```diff
# web/test/room.test.ts
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -142,7 +142,7 @@ describe("the room page", () => {
     document.body.append(p.app);
     try {
       p.join(live(), 0);
-      const links = [...document.body.querySelectorAll<HTMLAnchorElement>(":scope > a.skip-link")];
+      const links = [...document.body.querySelectorAll<HTMLAnchorElement>(":scope > a.skip-link:not([hidden])")];
       expect(links.map((a) => a.textContent)).toEqual(["Skip to main content", "Skip to the transcript", "Skip to the message box"]);
       expect(document.body.firstElementChild).toBe(links[0]);
       const before = location.hash;
@@ -154,7 +154,7 @@ describe("the room page", () => {
       expect(location.hash).toBe(before);
       // A page mounted again keeps one of each.
       page().join(live(), 0);
-      expect(document.body.querySelectorAll(":scope > a.skip-link")).toHaveLength(3);
+      expect(document.body.querySelectorAll(":scope > a.skip-link:not([hidden])")).toHaveLength(3);
     } finally { p.app.remove(); document.body.querySelectorAll(".skip-link").forEach((a) => a.remove()); }
   });
 
@@ -703,6 +703,25 @@ describe("the room page", () => {
     sessionStorage.clear();
   });
 
+  it("offers a skip link to what needs the reader only while a card does", () => {
+    const p = page();
+    document.body.append(p.app);
+    try {
+      const skip = () => document.body.querySelector<HTMLAnchorElement>('a.skip-link[href="#needs-title"]')!;
+      const appr = { approvalId: "A1", callId: "c1", class: "forge.push", action: { command: "git push" }, expiresAt: "2099-01-01T00:00:00Z", seq: 1 };
+      p.join(snapshot({ principal: "human:a", role: "owner", approver: true }), 0);
+      expect(skip().hidden).toBe(true);
+      p.last().recv(event(1, "approval_requested", appr));
+      expect(skip().hidden).toBe(false);
+      expect(skip().textContent).toBe("Skip to what needs you");
+      expect(skip().previousElementSibling?.getAttribute("href")).toBe("#main"); // the first after main's
+      skip().click();
+      expect(document.activeElement).toBe(p.app.querySelector("section.needs"));
+      p.last().recv(event(2, "approval_decided", { approvalId: "A1", decision: "approved", by: "human:a" }));
+      expect(skip().hidden).toBe(true);
+    } finally { p.app.remove(); document.body.querySelectorAll(".skip-link").forEach((a) => a.remove()); }
+  });
+
   it("hides the Session toggle from a watcher, who has no controls", () => {
     const p = page();
     p.join(snapshot({ role: "watcher" }), 0);
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/composer.test.ts test/controls.test.ts test/room.test.ts`
Expected: FAIL. 6 failed, 154 passed.

- [ ] **Step 3: Write the code**

```diff
# web/DESIGN.md
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -310,7 +310,8 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
 
 ### Buttons
 - **Shape:** gently rounded (6 px), 1 px hairline, card fill.
-- **Primary:** Signal Blue fill with ink-on-accent text (approve, Send, Open the pull request).
+- **Primary:** Signal Blue fill with ink-on-accent text (approve, Open the pull request, and Send
+  while a run is on: with none on, Send is secondary, since a note for a later run is not the page's act).
   Send keeps the open composer field's height (two lines) and sits at its bottom edge: a field
   that grows with its text never stretches it. Steer now, the secondary button beside it, matches.
 - **One question, one blue answer.** A card in Needs you is headed by the question it asks; one
```

```diff
# web/src/controls.ts
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -262,9 +262,10 @@ function hiddenWithin(e: HTMLElement, root: HTMLElement): boolean {
 }
 const confirmFor = 10_000;
 
-// endedPhases are the task phases a cancel answers not_running for (internal/factory/api), and a
-// room's own Closed and Sealed.
-const endedPhases = new Set(["Done", "NoOp", "Rejected", "Reverted", "Stopped", "Closed", "Sealed", "Merged"]);
+// endedPhases are the phases with nothing to stop: those a cancel answers not_running for
+// (internal/factory/api), a room's own Closed and Sealed, and Escalated, where no run is left and the
+// card in Needs you runs the task again or closes the room.
+const endedPhases = new Set(["Escalated", "Done", "NoOp", "Rejected", "Reverted", "Stopped", "Closed", "Sealed", "Merged"]);
 
 // runRoles are the roles a human starts a run as: the broker's runRoles
 // (internal/humanapi/startrun.go), which roles.test.ts reads to keep the two equal. The tester
@@ -432,14 +433,14 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
   const takeReason = named(el("input", { name: "takeReason", maxLength: 256 }), "Why take it (the driver token)");
   const takeLabel = labelled("Why take it", takeReason);
   // The reason is checked before the ask: a confirm with nothing to send is no confirm.
-  const take = confirmButton("take", "driver_take", () => {
+  const take = confirmButton("Take over", "driver_take", () => {
     const reason = takeReason.value.trim();
     if (reason && send({ kind: "driver_take", reason })) takeReason.value = "";
   }, () => {
     if (takeReason.value.trim()) return true;
-    say("Say why you take the driver token.");
+    say("Say why you take over.");
     return false;
-  }, { tone: "destructive" });
+  }, { note: () => takeNote(state.driver) });
   const driver = el("div", { className: "driver" });
   driver.append(holder, giveLabel, give, interrupt, request, takeLabel, take);
   drv.append(driver);
@@ -620,6 +621,13 @@ export function takeoverNote(holder: string, running = false): string {
     `It returns to ${who} if you are disconnected for 2 min or do not act for 15 min.`;
 }
 
+// takeNote is what an owner's Take over does, in one sentence: what stops, and how to give it back.
+export function takeNote(holder: string): string {
+  return holder.startsWith("system:")
+    ? "The factory starts no new run of this task until you give the driver token back, here under Driver."
+    : `${holder ? shortPrincipal(holder) : "Nobody"} stops driving this room; give the driver token back here, under Driver.`;
+}
+
 // humanDriverCue explains what happens when another human holds the driver token while a run is live:
 // sending queues via steer_now for the holder to promote or for the next run (D4).
 function humanDriverCue(holder: string): string {
@@ -794,7 +802,7 @@ export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomS
     return { kind: "message", text: text.value, delivery };
   }));
   sendBtn.replaceChildren(label, icon("send"));
-  sendBtn.classList.add("primary", "send");
+  sendBtn.classList.add("send"); // primary only while a run is on: refresh
   text.oninput = () => { keep(text.value); measure(); };
   text.onkeydown = (e) => {
     if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
@@ -827,6 +835,7 @@ export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomS
 
       const labelWords = running ? runningLabel : idleLabel;
       fieldLabel.textContent = labelWords;
+      sendBtn.classList.toggle("primary", running);
       text.setAttribute("aria-label", labelWords);
       text.placeholder = `${labelWords}…`;
 
```

```diff
# web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -220,6 +220,9 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   viewToggle.el.append(shortcuts.button);
   // Past the skip to main: the transcript's heading and the message box, each one Tab from the top.
   ensureSkipTo(viewToggle.heading.id, "Skip to the transcript", () => viewToggle.heading);
+  const toNeeds = () => { needsPanel.scrollIntoView?.({ block: "start" }); needsPanel.tabIndex = -1; return needsPanel; };
+  const skipToNeeds = ensureSkipTo("needs-title", "Skip to what needs you", toNeeds, "main");
+  skipToNeeds.hidden = true; // until a card is there: refreshStrip
   ensureSkipTo("message-box", "Skip to the message box", () => composerEl.querySelector<HTMLTextAreaElement>("textarea:not(:disabled)"));
   const runView = mountRunView(main, {
     load: (after, limit) => fetchEvents(id, after, limit, o.get),
@@ -357,6 +360,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       presence: state.presence() });
     setup.update({ roomId: id, summary: sum, snap, driver: state.driver, dashboards, running: state.running() });
     pane.sync();
+    skipToNeeds.hidden = needsPanelView.count() === 0;
     tail.update({ latest, running: state.running(), pulse: beat, now: t, lastSeq: () => lastVisibleSeq(chatView) });
     follow.running(state.running());
     const on = beat.on ? "on" : "off";
@@ -364,11 +368,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   };
   void o.dashboards?.().then((d) => { dashboards = d; refreshStrip(); }).catch(() => { /* no links */ });
   // The pill takes the reader, and the keyboard focus, to the panel.
-  strip.onNeedsClick(() => {
-    needsPanel.scrollIntoView?.({ block: "start" });
-    needsPanel.tabIndex = -1;
-    needsPanel.focus({ preventScroll: true });
-  });
+  strip.onNeedsClick(() => { toNeeds().focus({ preventScroll: true }); });
   // The Now line's row: the chat's, else the raw log's (the chat folds a result into its
   // call's row, which carries the call's seq). A row gone at the cap finds nothing. The
   // row opens, and so does every fold or raw log around it; the focus moves to it. A run view
```

```diff
# web/src/settingslink.ts
--- a/web/src/settingslink.ts
+++ b/web/src/settingslink.ts
@@ -20,16 +20,17 @@ export function ensureSkipLink(targetId = "main"): void {
 }
 
 // ensureSkipTo adds a skip link after the page's skip links, once per id: "Skip to the transcript".
-// Its click focuses what target returns, when there is one, and leaves the URL alone (the room page
+// after names the link it follows instead of the last one. Its click focuses what target returns, when there is one, and leaves the URL alone (the room page
 // reads its hash); a page mounted again takes the link over with its own target.
-export function ensureSkipTo(id: string, text: string, target: () => HTMLElement | null | undefined): HTMLAnchorElement {
+export function ensureSkipTo(id: string, text: string, target: () => HTMLElement | null | undefined, after?: string): HTMLAnchorElement {
   const links = [...document.body.querySelectorAll<HTMLAnchorElement>(":scope > a.skip-link")];
   let a = links.find((l) => l.getAttribute("href") === `#${id}`);
   if (!a) {
     a = document.createElement("a");
     a.className = "skip-link";
     a.href = `#${id}`;
-    if (links.length) links[links.length - 1].after(a);
+    const prev = links.find((l) => l.getAttribute("href") === `#${after}`) ?? links.at(-1);
+    if (prev) prev.after(a);
     else document.body.prepend(a);
   }
   a.textContent = text;
```

```diff
# website/content/docs/use/interfaces/room-page.md
--- a/website/content/docs/use/interfaces/room-page.md
+++ b/website/content/docs/use/interfaces/room-page.md
@@ -100,7 +100,8 @@ Single keys, never while you type in a field. Press `?` for the list.
 | `/` | Write a message |
 | `?` | Show the shortcuts |
 
-The first three `Tab` stops are skip links: to the main content, the transcript and the message box.
+The first `Tab` stops are skip links: to the main content, what needs you (while a card waits), the
+transcript and the message box.
 
 ## Guide agent {#composer}
 
```

```diff
# website/content/docs/use/workflow/following-and-steering.md
--- a/website/content/docs/use/workflow/following-and-steering.md
+++ b/website/content/docs/use/workflow/following-and-steering.md
@@ -101,7 +101,7 @@ room with the **Guide agent** bar filled in, and you press **Send**
 To **interrupt** the current step or drive the room yourself, take the driver token:
 
 1. Open **Session › Driver**, then **Request driver token** (from the factory it moves at once,
-   after you confirm), or, as owner, **take** it with a reason.
+   after you confirm), or, as owner, **Take over** with a reason.
 2. Send in **Now (next step)** mode to steer directly, or press **interrupt** to stop the current
    step first.
 3. **Give** the token back when done. While you hold it, the task waits on a *hold*
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/composer.test.ts test/controls.test.ts test/room.test.ts && npx tsc --noEmit`
Expected: PASS. 160 passed.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/controls.ts web/src/room.ts web/src/settingslink.ts web/test/composer.test.ts web/test/controls.test.ts web/test/room.test.ts website/content/docs/use/interfaces/room-page.md website/content/docs/use/workflow/following-and-steering.md internal/humanapi/ui/dist
git commit -m "feat(web): name what Take over stops, and offer Stop and Send for what they can do"
```

### Task 5: Stop stays on screen while a run is live

M6, U2. Plan 1 lets the header scroll away under 960 px of width and under 600 px of height. Stop would go with it, and the resting composer hides the session. `pin.ts` keeps the band's one row with Stop and Needs you at the top. It is the same row, taken out of the flow by CSS, and its slot keeps its place, so nothing moves and Stop keeps the focus. `pinned.ts` counts the row in `--header-h`, so jumps and the keyboard's focus land below it. With no run on, nothing stays.

**Files:**
- Modify: `web/DESIGN.md`
- Modify: `web/preview/page.ts`
- Modify: `web/src/app.css`
- Create: `web/src/pin.ts`
- Modify: `web/src/pinned.ts`
- Modify: `web/src/room.ts`
- Modify: `web/src/strip.ts`
- Create: `web/test/pin.test.ts`
- Modify: `web/test/polish.test.ts`
- Modify: `web/test/strip.test.ts`

**Interfaces:**
- Consumes: `pinned.ts` `trackPinned` (plan 1); `strip.stopSlot`
- Produces: `pin.ts` `mountPin(header: HTMLElement, slot: HTMLElement, live: () => boolean): Pin`, with `refresh()` and `dispose()`; `pinned.ts` `keepRow(height: number): void`; `strip.pinSlot`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/pin.test.ts
new file mode 100644
--- /dev/null
+++ b/web/test/pin.test.ts
@@ -0,0 +1,93 @@
+// SPDX-License-Identifier: Apache-2.0
+
+import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import { mountPin, type Pin } from "../src/pin";
+import { trackPinned } from "../src/pinned";
+import { mountStrip } from "../src/strip";
+
+const headerH = () => document.documentElement.style.getPropertyValue("--header-h");
+
+describe("the row that keeps Stop on screen", () => {
+  let position = "static", top = 300, live = true;
+  let pin: Pin | undefined;
+  let untrack = () => {};
+  beforeEach(() => {
+    position = "static"; top = 300; live = true;
+    vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
+  });
+  afterEach(() => { pin?.dispose(); pin = undefined; untrack(); vi.unstubAllGlobals(); document.documentElement.removeAttribute("style"); document.body.replaceChildren(); });
+
+  function mount() {
+    const header = document.createElement("header");
+    header.style.position = position;
+    Object.defineProperty(header, "offsetHeight", { value: 200 });
+    const strip = mountStrip(header);
+    const stop = Object.assign(document.createElement("button"), { textContent: "Stop" });
+    const control = Object.assign(document.createElement("span"), { className: "stop-control" });
+    control.append(stop);
+    strip.stopSlot.append(control);
+    document.body.replaceChildren(header);
+    const slot = header.querySelector<HTMLElement>(".band-pin")!;
+    const acts = slot.querySelector<HTMLElement>(".band-acts")!;
+    slot.getBoundingClientRect = () => ({ top, width: 180, height: 44 }) as DOMRect;
+    untrack = trackPinned({ header });
+    pin = mountPin(header, slot, () => live);
+    const scroll = (to: number) => { top = to; dispatchEvent(new Event("scroll")); };
+    return { slot, acts, stop, control, scroll, pinned: () => acts.hasAttribute("data-pinned") };
+  }
+
+  it("holds the row at the top once it would scroll away, its place kept, and gives it back", () => {
+    const p = mount();
+    expect([p.pinned(), headerH()]).toEqual([false, "57px"]); // a jump down the page meets the row
+    p.scroll(-900);
+    expect([p.pinned(), p.slot.style.height, p.slot.style.width]).toEqual([true, "44px", "180px"]);
+    p.scroll(300);
+    expect([p.pinned(), p.slot.style.height, p.slot.style.width]).toEqual([false, "", ""]);
+  });
+  it("moves the one Stop, which keeps the focus", () => {
+    const p = mount();
+    p.stop.focus();
+    p.scroll(-900);
+    expect(document.querySelectorAll(".stop-control")).toHaveLength(1);
+    expect(document.activeElement).toBe(p.stop);
+  });
+  it("lets go when the run ends, and holds again when one starts", () => {
+    const p = mount();
+    p.scroll(-900);
+    live = false;
+    pin!.refresh();
+    expect([p.pinned(), headerH()]).toEqual([false, "0px"]);
+    live = true;
+    pin!.refresh();
+    expect(p.pinned()).toBe(true);
+  });
+  it("follows the Stop control: hidden, there is nothing to hold", async () => {
+    const p = mount();
+    p.scroll(-900);
+    p.control.hidden = true;
+    await vi.waitFor(() => expect(p.pinned()).toBe(false));
+    p.control.hidden = false;
+    await vi.waitFor(() => expect(p.pinned()).toBe(true));
+  });
+  it("does nothing where the whole header stays", () => {
+    position = "sticky";
+    const p = mount();
+    p.scroll(-900);
+    expect([p.pinned(), headerH()]).toEqual([false, "200px"]);
+  });
+  it("counts the height of a Stop being confirmed, and stays under the unsandboxed banner", () => {
+    const p = mount();
+    document.documentElement.style.setProperty("--banner-h", "30px");
+    Object.defineProperty(p.acts, "offsetHeight", { value: 120 });
+    p.scroll(40);
+    expect(p.pinned()).toBe(false);
+    p.scroll(35);
+    expect([p.pinned(), headerH()]).toEqual([true, "120px"]);
+  });
+  it("leaves nothing behind when the page goes", () => {
+    const p = mount();
+    p.scroll(-900);
+    pin!.dispose();
+    expect([p.pinned(), headerH()]).toEqual([false, "0px"]);
+  });
+});
```

```diff
# web/test/polish.test.ts
--- a/web/test/polish.test.ts
+++ b/web/test/polish.test.ts
@@ -222,6 +222,15 @@ describe("layout", () => {
   it("lets the header scroll away on a phone, so the chrome never pins two thirds of the screen", () => {
     expect(decl(media("(max-width: 959.98px)"), ".page-header")).toMatch(/position:\s*static/);
   });
+  // While a run is live, Stop never leaves the screen: where the header scrolls away, its row stays (pin.ts).
+  it("keeps only the row that holds Stop, one line high, under the banner", () => {
+    const row = decl(outside, ".band-acts[data-pinned]");
+    expect(row).toMatch(/position:\s*fixed;\s*top:\s*var\(--banner-h/);
+    expect(row).toMatch(/min-height:\s*57px/);
+    expect(row).toMatch(/safe-area-inset-top/);
+    expect(decl(outside, ".band-acts[data-pinned] > :not(.needs-pill, .band-stop, :focus)")).toMatch(/display:\s*none/);
+    expect(readFileSync(join(__dirname, "../DESIGN.md"), "utf8")).toContain("**Stop when the header scrolls away**");
+  });
   it("keeps Send beside the text on a phone rather than a full-width row under it", () => {
     expect(phone).not.toMatch(/\.composer-write\s*{[^}]*flex-direction:\s*column/);
   });
```

```diff
# web/test/strip.test.ts
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -594,7 +594,7 @@ describe("the strip on a phone", () => {
   it("ends the band's facts row with Needs you and Stop, wrapping the row only on a phone", () => {
     expect(decl(desktop, ".band-facts")).toMatch(/flex-wrap:\s*nowrap/);
     expect(decl(desktop, ".band-info")).toMatch(/flex-wrap:\s*wrap;[^}]*min-width:\s*0;[^}]*flex:\s*1 1 auto/);
-    expect(decl(desktop, ".band-acts")).toMatch(/margin-left:\s*auto;\s*flex:\s*none/);
+    expect(decl(desktop, ".band-pin")).toMatch(/margin-left:\s*auto;\s*flex:\s*none/);
     expect(decl(phone, ".page-header .band-facts")).toMatch(/flex-wrap:\s*wrap/);
   });
   // The band spans the header under the nav, whatever it holds: the strip is a subgrid of the
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/pin.test.ts test/polish.test.ts test/strip.test.ts`
Expected: FAIL. `Failed to resolve import "../src/pin"`; 2 failed, 174 passed in the other files.

- [ ] **Step 3: Write the code**

```diff
# web/DESIGN.md
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -240,7 +240,7 @@ width, the session line and the connection the rail's column. **At rest the dock
 in the field, stays open while it holds text, a send in progress, an error or a receipt, and folds on
 Escape or on a press elsewhere once that press has landed. It is the same field in both, and a page
 that follows its tail returns to its end when the dock's height changes. On a phone the resting dock
-drops the session line: Stop stays in the Now band, and Interrupt comes back with the open composer. Below 1100 px the rail folds into a
+drops the session line: Stop stays on screen in the band's pinned row (Now band), and Interrupt comes back with the open composer. Below 1100 px the rail folds into a
 labelled strip (each run's persona and its state glyph, or "Run setup" when no path is drawn) that
 opens it as a drawer, Run setup and Links with it. The header is pinned from 960 px up, the
 title keeping at least 200 px beside the navigation. Under 960 px the navigation takes a row of its
@@ -428,6 +428,11 @@ change during a run or decide an intervention:
   a watcher who cannot act, and the room's Stop (its two-press confirm), always the row's end, at its right: the budget and the merge mode
   wrap inside their own box first, and the row itself wraps only at 640 px and below.
 At 640 px and below the Now line, Next and its why each clamp at two lines.
+- **Stop when the header scrolls away** (`pin.ts`): under 960 px of width or 600 px of height, while a
+  run is live and Stop is offered, the row that holds Stop stays at the top of the screen:
+  `Needs you · N` at the left, Stop at the right, one line of 57 px, nothing else. It is the band's own
+  row, never a second Stop. A Stop being confirmed may take more lines. With no run on, nothing stays.
+  `pinned.ts` counts the row in `--header-h`, so a jump and the keyboard's focus land below it.
 
 ### Rail: path, Run setup, Links
 The rail (`rail.ts`, `run-setup.ts`) is the home of the run's shape and configuration, top to
```

```diff
# web/preview/page.ts
--- a/web/preview/page.ts
+++ b/web/preview/page.ts
@@ -15,6 +15,7 @@ import { mountFollow } from "../src/follow";
 import { mountFork } from "../src/fork";
 import type { NeedsPage } from "../src/api";
 import { pulse } from "../src/liveness";
+import { mountPin } from "../src/pin";
 import { mountNeeds } from "../src/needs";
 import { renderEvidence } from "../src/evidence";
 import { mergeMode, renderPolicy } from "../src/policy";
@@ -178,6 +179,8 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   const fork = mountFork(forkPanel, sender, state);
   const stop = mountStop(strip.stopSlot, sender, state, () => snap.you);
 
+  const pin = mountPin(header, strip.pinSlot, () => state.running());
+
   let applied = 0;
   let lastEventAt: number | undefined;
   // The header and the tail, as room.ts refreshes them: the preview's socket is always live.
@@ -190,6 +193,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
     tail.update({ latest, running: state.running(), pulse: beat, now: t, lastSeq: () => lastVisibleSeq(main.querySelector<HTMLElement>(".view-chat")!) });
     pane.body.dataset.pulse = beat.on ? "on" : "off";
     follow.running(state.running());
+    pin.refresh();
     setup.update({ roomId: summary.room, summary, snap, driver: state.driver, dashboards: o.dashboards, running: state.running() });
     pane.sync();
   };
@@ -237,6 +241,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       scrollIndex.disconnect();
       rail.dispose();
       strip.dispose();
+      pin.dispose();
       viewToggle.dispose();
       announcer.dispose();
       follow.dispose();
```

```diff
# web/src/app.css
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -612,7 +612,16 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
 .page-header .band-info .chip { white-space: normal; }
 .band-info:empty { display: none; }
 .band-acts, .band-stop { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; }
-.band-acts { margin-left: auto; flex: none; }
+/* Where the header scrolls away, the row that holds Stop stays while a run is live (pin.ts): one line,
+   Needs you at the left and Stop at the right. A Stop being confirmed may take more lines. */
+.band-acts[data-pinned] {
+  position: fixed; top: var(--banner-h, 0px); left: 0; right: 0; z-index: 4; box-sizing: border-box; min-height: 57px;
+  padding: calc(6px + env(safe-area-inset-top)) max(16px, env(safe-area-inset-right)) 6px max(16px, env(safe-area-inset-left));
+  background: var(--brand-header); color: var(--brand-header-foreground); border-bottom: 1px solid var(--border);
+}
+.band-acts[data-pinned] > :not(.needs-pill, .band-stop, :focus) { display: none; }
+.band-acts[data-pinned] > .band-stop { margin-left: auto; }
+.band-pin { margin-left: auto; flex: none; max-width: 100%; box-sizing: border-box; }
 /* The merge mode: a mode badge in its state's border and colour (Chips), the gloss after it. */
 .page-header .chip-merge .merge-mode {
   padding: 0 8px; border: 1px solid currentColor; border-radius: var(--radius-pill); font-weight: 500;
```

```diff
# web/src/pin.ts
new file mode 100644
--- /dev/null
+++ b/web/src/pin.ts
@@ -0,0 +1,53 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Where the header scrolls away (app.css: a narrow or a short window), Stop would go with it, and the
+// resting dock hides the session. While a run is live, the band's row that holds Stop and Needs you
+// then stays at the top of the screen (DESIGN.md, Now band). It is the same row and the same Stop,
+// taken out of the flow by app.css; slot keeps its place, so nothing under it moves.
+
+import { keepRow } from "./pinned";
+
+const EDGE = 6; // the pinned row's own padding: it pins where it would start to be cut
+const LINE = 57; // its height at rest, its border counted
+
+export interface Pin {
+  refresh(): void; // a run started or ended
+  dispose(): void;
+}
+
+// slot holds the row, its only child; live is whether a run is on. The row's height is published while
+// it may be pinned, not only once it is: a jump down the page meets it.
+export function mountPin(header: HTMLElement, slot: HTMLElement, live: () => boolean): Pin {
+  const row = slot.firstElementChild as HTMLElement;
+  const offered = () => slot.querySelector(".stop-control:not([hidden])") !== null;
+  let height = 0;
+  const set = (may: boolean) => {
+    const box = slot.getBoundingClientRect();
+    const above = parseFloat(document.documentElement.style.getPropertyValue("--banner-h")) || 0;
+    const on = may && box.top < above + EDGE;
+    if (on !== row.hasAttribute("data-pinned")) {
+      slot.style.width = on ? `${box.width}px` : "";
+      slot.style.height = on ? `${box.height}px` : "";
+      row.toggleAttribute("data-pinned", on);
+    }
+    const now = !may ? 0 : on ? row.offsetHeight || LINE : LINE;
+    if (now === height) return;
+    height = now;
+    keepRow(height);
+  };
+  const refresh = () => set(live() && offered() && getComputedStyle(header).position !== "sticky");
+  addEventListener("scroll", refresh, { passive: true });
+  addEventListener("resize", refresh);
+  const stop = new MutationObserver(refresh); // Stop comes, goes, or asks to be confirmed
+  stop.observe(slot, { subtree: true, childList: true, attributes: true, attributeFilter: ["hidden"] });
+  refresh();
+  return {
+    refresh,
+    dispose() {
+      removeEventListener("scroll", refresh);
+      removeEventListener("resize", refresh);
+      stop.disconnect();
+      set(false);
+    },
+  };
+}
```

```diff
# web/src/pinned.ts
--- a/web/src/pinned.ts
+++ b/web/src/pinned.ts
@@ -3,7 +3,8 @@
 // What the page pins, measured: the header (with the unsandboxed banner over it) at the top, the
 // dock at the foot. app.css decides what is pinned at which size; this publishes the heights on the
 // root element as --banner-h, --header-h and --dock-h, zero for a part that scrolls away, so scroll
-// targets, keyboard focus and the rail clear exactly what covers the page.
+// targets, keyboard focus and the rail clear exactly what covers the page. A header that scrolls away
+// may leave one row behind (pin.ts): the row's height is then the header's.
 
 export interface PinnedParts {
   header: HTMLElement;
@@ -14,19 +15,28 @@ export interface PinnedParts {
 }
 
 let current: (() => void) | undefined;
+let again: (() => void) | undefined;
+let row = 0;
+
+// keepRow says how high the row is that stays when the page's header scrolls away (pin.ts); 0, none.
+export function keepRow(height: number): void {
+  row = height;
+  again?.();
+}
 
 // trackPinned measures the parts now and whenever one, or the window, changes size. One page is up at
 // a time, so a second call replaces the first. It returns what stops it.
 export function trackPinned(p: PinnedParts): () => void {
   current?.();
-  current = undefined;
+  current = again = undefined;
+  row = 0;
   if (typeof ResizeObserver === "undefined") return () => {};
   const height = (e?: HTMLElement) => (e && !e.hidden && getComputedStyle(e).position === "sticky" ? e.offsetHeight : 0);
   const size = () => {
     const root = document.documentElement.style;
     const banner = height(p.banner);
     root.setProperty("--banner-h", `${banner}px`);
-    root.setProperty("--header-h", `${banner + height(p.header)}px`);
+    root.setProperty("--header-h", `${banner + (height(p.header) || row)}px`);
     root.setProperty("--dock-h", `${height(p.dock)}px`);
     p.onSize?.();
   };
@@ -34,7 +44,9 @@ export function trackPinned(p: PinnedParts): () => void {
   for (const e of [p.header, p.banner, p.dock, ...(p.also ?? [])]) if (e) ro.observe(e);
   addEventListener("resize", size); // a window's height alone can unpin a part without resizing it
   size();
+  again = size;
   const stop = () => {
+    if (again === size) again = undefined;
     ro.disconnect();
     removeEventListener("resize", size);
   };
```

```diff
# web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -21,6 +21,7 @@ import { renderProfile } from "./profile";
 import { changesSummary, fetchSummary, focusApproval, type Summary } from "./summary";
 import { PendingActs } from "./pending";
 import { trackPinned } from "./pinned";
+import { mountPin } from "./pin";
 import { RoomState } from "./room-state";
 import { mountViews } from "./roomview";
 import type { Dashboard } from "./dashboards";
@@ -245,6 +246,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       stopControl.refresh();
     });
   }
+  const pin = mountPin(header, strip.pinSlot, () => state.running());
   const needsPanelView = mountNeeds(needsPanel, sender, state, () => snap?.you, { rowFor: views.rowFor, reveal: () => runView.leave() }, () => snap?.fourEyes,
     // The panel's list is this room's from the route the CLI and the tools read (CD21), through the
     // page's own fetch so a test drives it as it drives the summary.
@@ -363,6 +365,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     skipToNeeds.hidden = needsPanelView.count() === 0;
     tail.update({ latest, running: state.running(), pulse: beat, now: t, lastSeq: () => lastVisibleSeq(chatView) });
     follow.running(state.running());
+    pin.refresh();
     const on = beat.on ? "on" : "off";
     if (roomBody.dataset.pulse !== on) roomBody.dataset.pulse = on;
   };
@@ -383,7 +386,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // mounted page, rewriting them in place every second. It stops with the page, and on
   // its own once the page has left app (a re-mount or the "no such room" page replaced it).
   const ticker = setInterval(() => {
-    if (!app.contains(header)) { clearInterval(ticker); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); dock.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
+    if (!app.contains(header)) { clearInterval(ticker); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); pin.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); dock.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
     else { needsPanelView.refresh(); refreshStrip(); rail.tick(Date.now()); }
   }, 1000);
   // The summary loads on mount, then at most once a second while events it folds arrive
@@ -634,6 +637,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       scrollIndex.disconnect();
       rail.dispose();
       strip.dispose();
+      pin.dispose();
       viewToggle.dispose();
       announcer.dispose();
       follow.dispose();
```

```diff
# web/src/strip.ts
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -385,7 +385,9 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
   const acts = el("div", { className: "band-acts" });
   const stopSlot = el("div", { className: "band-stop" });
   acts.append(stopSlot);
-  facts.append(factsInfo, acts);
+  const pinSlot = el("div", { className: "band-pin" }); // keeps the row's place while a phone pins it (pin.ts)
+  pinSlot.append(acts);
+  facts.append(factsInfo, pinSlot);
   // What comes next (the waiting or closed line) lives in the band: one home per fact.
   const tail = el("div", { className: "strip-tail" });
   band.append(bandMain, tail, facts);
@@ -405,6 +407,7 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
   const shown = { head: "", now: "", tail: "", status: "", crumbs: "" };
   return {
     stopSlot,
+    pinSlot,
     mountFollow(btn: HTMLElement): void {
       followEl?.remove();
       followEl = btn;
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/pin.test.ts test/polish.test.ts test/strip.test.ts && npx tsc --noEmit`
Expected: PASS. 183 passed.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/preview/page.ts web/src/app.css web/src/pin.ts web/src/pinned.ts web/src/room.ts web/src/strip.ts web/test/pin.test.ts web/test/polish.test.ts web/test/strip.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): keep Stop on screen while a run is live, where the header scrolls away"
```

## Pull request 3: ended rooms

### Task 6: The task facts name who merged

M13. The factory already keeps the merger in `t.Status.PullRequest.MergedBy`. It joins the facts the factory posts to the room (`envelope.PRFact`). `internal/summary` serves the facts as they are, so it needs no change. A login the envelope would refuse is left out, so the room keeps its other facts. The upgrade page says to upgrade the broker first.

**Files:**
- Modify: `internal/envelope/payloads.go`
- Modify: `internal/envelope/payloads_test.go`
- Modify: `internal/factory/reconciler/facts.go`
- Modify: `internal/factory/reconciler/facts_test.go`
- Modify: `web/src/summary.ts`
- Modify: `website/content/docs/operate/upgrading.md`
- Modify: `website/content/docs/reference/event-envelope.md`

**Interfaces:**
- Consumes: nothing new
- Produces: `envelope.PRFact.MergedBy string` (`json:"mergedBy,omitempty"`); `mergedBy?: string` on the page's `status.pr`

- [ ] **Step 1: Write the failing test**

```diff
# internal/envelope/payloads_test.go
--- a/internal/envelope/payloads_test.go
+++ b/internal/envelope/payloads_test.go
@@ -51,6 +51,7 @@ func TestTaskFactsValidate(t *testing.T) {
 		"commit without approver":  {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, ApprovedCommit: "abc"}}, "approvedBy"},
 		"stale without approver":   {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, ApprovalStale: ApprovalOlderCommit}}, "approvedBy"},
 		"stale cause unknown":      {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, ApprovedBy: "smana", ApprovalStale: "yes"}}, "approvalStale"},
+		"merged by no login":       {TaskFacts{Phase: "Done", PR: &PRFact{Number: 1, URL: prURL, MergedBy: "not a login"}}, "mergedBy"},
 		"evidence comment bad url": {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, EvidenceComment: "https://evil.example/pull/1#issuecomment-1"}}, "evidenceComment"},
 		"negative used":            {TaskFacts{Phase: "Queued", Spend: &SpendFact{UsedMicroUSD: -1}}, "usedMicroUSD"},
 		"negative limit":           {TaskFacts{Phase: "Queued", Spend: &SpendFact{LimitMicroUSD: -1}}, "limitMicroUSD"},
@@ -259,6 +260,29 @@ func TestOldTaskFactsStillDecodeAndValidate(t *testing.T) {
 	}
 }
 
+// Facts posted before mergedBy existed still read, and those that carry it round-trip.
+func TestTaskFactsCarryWhoMerged(t *testing.T) {
+	old := `{"phase":"Done","pr":{"number":7,"url":"https://github.com/o/r/pull/7"}}`
+	for raw, want := range map[string]string{
+		old: "",
+		`{"phase":"Done","pr":{"number":7,"url":"https://github.com/o/r/pull/7","mergedBy":"lea"}}`:           "lea",
+		`{"phase":"Done","pr":{"number":7,"url":"https://github.com/o/r/pull/7","mergedBy":"maku-bot[bot]"}}`: "maku-bot[bot]",
+	} {
+		dec := json.NewDecoder(strings.NewReader(raw))
+		dec.DisallowUnknownFields()
+		var f TaskFacts
+		if err := dec.Decode(&f); err != nil {
+			t.Fatal(err)
+		}
+		if err := f.Validate(); err != nil || f.PR.MergedBy != want {
+			t.Fatalf("%s: mergedBy %q, %v", raw, f.PR.MergedBy, err)
+		}
+		if out, _ := json.Marshal(f.PR); want == "" && strings.Contains(string(out), "mergedBy") {
+			t.Fatalf("an unknown merger is left out, got %s", out)
+		}
+	}
+}
+
 // The facts never refuse an author: GitHub has logins outside the view's rule, and refusing them
 // would leave the room with no facts at all. ValidLogin is the view's check.
 func TestIssueAuthorIsNeverRefused(t *testing.T) {
```

```diff
# internal/factory/reconciler/facts_test.go
--- a/internal/factory/reconciler/facts_test.go
+++ b/internal/factory/reconciler/facts_test.go
@@ -74,6 +74,23 @@ func TestFactsCarryTheIssueTitle(t *testing.T) {
 	}
 }
 
+// The facts name who merged as GitHub does; a login the envelope would refuse is left out, so the
+// room keeps the rest of its facts.
+func TestFactsCarryWhoMerged(t *testing.T) {
+	for login, want := range map[string]string{"": "", "lea": "lea", "maku-merger[bot]": "maku-merger[bot]", "name_shortcode": ""} {
+		tk := &v1alpha1.Task{}
+		tk.Status.Phase = v1alpha1.PhaseDone
+		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 7, URL: "https://github.com/o/r/pull/7", MergedBy: login}
+		f := factsOf(tk)
+		if f.PR == nil || f.PR.MergedBy != want {
+			t.Fatalf("merged by %q: facts %+v, want %q", login, f.PR, want)
+		}
+		if err := f.Validate(); err != nil {
+			t.Fatal(err)
+		}
+	}
+}
+
 // A task with no run, no cap, no issue and no PR has a phase alone; a RunLore task was labelled by
 // nobody.
 func TestFactsOfABareTask(t *testing.T) {
```

- [ ] **Step 2: Run it, and see it fail**

Run: `go test ./internal/envelope/ ./internal/factory/reconciler/ -run 'Fact' -count=1`
Expected: FAIL. `f.PR.MergedBy undefined (type *PRFact has no field or method MergedBy)`.

- [ ] **Step 3: Write the code**

```diff
# internal/envelope/payloads.go
--- a/internal/envelope/payloads.go
+++ b/internal/envelope/payloads.go
@@ -906,6 +906,9 @@ type PRFact struct {
 	ApprovalStale  string `json:"approvalStale,omitempty"`
 	// EvidenceComment is the factory's per-head Evidence PR comment URL, when posted.
 	EvidenceComment string `json:"evidenceComment,omitempty"`
+	// MergedBy is who merged it, a GitHub login; the factory's own merger is "<slug>[bot]", and the
+	// policy facts' mergedHow says on what ground it merged. Empty: not merged, or not known.
+	MergedBy string `json:"mergedBy,omitempty"`
 }
 
 // Why a shown approval is stale (PRFact.ApprovalStale): it is of an older commit than the head, or
@@ -1005,6 +1008,8 @@ func (f TaskFacts) Validate() error {
 		return errors.New("task facts: the PR's approvedCommit is a commit id")
 	case f.PR != nil && f.PR.ApprovalStale != "" && f.PR.ApprovalStale != ApprovalOlderCommit && f.PR.ApprovalStale != ApprovalBeforeRunsEnded:
 		return errors.New("task facts: the PR's approvalStale is older_commit or before_runs_ended")
+	case f.PR != nil && f.PR.MergedBy != "" && !ValidLogin(f.PR.MergedBy):
+		return errors.New("task facts: the PR's mergedBy is a GitHub login")
 	case f.PR != nil && f.PR.EvidenceComment != "" && !GitHubPRCommentURL(f.PR.EvidenceComment):
 		return errors.New("task facts: the PR's evidenceComment is a github.com pull request comment")
 	case f.Origin != "" && !ValidID(f.Origin):
```

```diff
# internal/factory/reconciler/facts.go
--- a/internal/factory/reconciler/facts.go
+++ b/internal/factory/reconciler/facts.go
@@ -111,6 +111,9 @@ func factsOf(t *v1alpha1.Task) envelope.TaskFacts {
 		if pr.HeadSHA != "" && envelope.ValidCommit(pr.HeadSHA) {
 			f.PR.Head = pr.HeadSHA
 		}
+		if envelope.ValidLogin(pr.MergedBy) { // a login the envelope refuses would cost the room its facts
+			f.PR.MergedBy = pr.MergedBy
+		}
 		runActive := f.Run != nil && f.Run.Outcome == ""
 		f.PR.Approvable = f.PR.Head != "" && !runActive &&
 			(t.Status.Phase == v1alpha1.PhaseAwaitingHuman || t.Status.Phase == v1alpha1.PhaseAwaitingCI)
```

```diff
# web/src/summary.ts
--- a/web/src/summary.ts
+++ b/web/src/summary.ts
@@ -124,7 +124,7 @@ export interface Summary {
     // without it.
     spend?: { usedMicroUSD: number; limitMicroUSD?: number };
     spendFinal?: boolean;
-    pr: { number: number; url: string; head?: string; approvable?: boolean; author?: string; reviewers?: string[] } | null;
+    pr: { number: number; url: string; head?: string; approvable?: boolean; author?: string; reviewers?: string[]; mergedBy?: string } | null;
     issue: { number: number; url: string; title?: string; author?: string; labelledBy?: string } | null;
     lastVerdict: { by: string; verdict: string; at: string } | null;
     reason?: string; // why the task waits (#59)
```

```diff
# website/content/docs/operate/upgrading.md
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -23,7 +23,7 @@ otherwise:
 |---|---|---|
 | CRDs | `helm upgrade` of `agent-factory-crds`. Additive fields only within a minor; an older CRD refuses objects the new factory writes | `kubectl get crd tasks.maku.ogenki.io -o yaml` carries the new field |
 | Broker | The `migrate` init container applies the schema as the owner role before the broker serves; migrations are additive | The broker pod is `Running`; the init container's log lists the applied files |
-| Factory | Reads the CRDs and the broker's new routes; an older broker refuses only the new posts, logged, never the task | `maku_factory_build_info{version}` |
+| Factory | Reads the CRDs and the broker's new routes; an older broker refuses only the new posts, logged, never the task. Upgrade both together, the broker first: until it is upgraded, a room misses the facts the new factory writes, such as who merged its pull request | `maku_factory_build_info{version}` |
 | Runs and adapters | Harness images, the run-controller, the gateway and the Slack App follow; a newer harness against an older broker logs the refusal and carries on | A new task's room shows the run's events |
 | Verify | **System** (`/system`, the gear) shows the broker's and the factory's versions and flags skew; the preflight (`helm test`, or `maku preflight`) checks Secrets, CRDs and exposure | Zero skew, preflight green |
 
```

```diff
# website/content/docs/reference/event-envelope.md
--- a/website/content/docs/reference/event-envelope.md
+++ b/website/content/docs/reference/event-envelope.md
@@ -148,7 +148,7 @@ see [the room log]({{< relref "/docs/reference/room-log.md#output-events" >}}).
 | `queued_consumed` | `runId`, `refs`: the queued messages a factory run's brief quoted, moved to `consumed` by that run in the same transaction, oldest first; never recorded for a call that moved none | Broker, on the factory's `POST /v1/rooms/{id}/queue/consume` |
 | `run_requested` | `role`, `runId`, `via: manifest \| factory`, `baseRef`, `taskUrl` (a reviewer's PR), `consumed`: the refs of the queued messages its brief quoted, moved to `consumed` in the same transaction | Broker, on a human's `start_run` |
 | `policy_decision`, `decision_applied` | `callId`, `class`, `decision` (`allow` or `deny`, the bridge's local verdict; a `human` class shows as `approval_requested` instead); or `ref`, `runId`: an approver's decision the bridge answered the harness with | Bridge |
-| `task` | `phase`, `reason?`, `run?{id, role, persona?, trigger?, startedAt?, endedAt?, outcome?, verdict?, microUSD?, provenance?{factoryVersion?, compositionRevision?, harnessImage?, servedModels?}}`, `runs?[]` (`persona` is what the run is for, a lowercase name of 1 to 32 characters `[a-z][a-z0-9-]`, set by the factory alone; the run history, oldest first, at most 20, each shaped like `run`; `outcome` is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`, empty while the run goes on; `verdict` at most 32 bytes; `microUSD` the run's dollars), `budget?{usedTokens, limitTokens}`, `profile?{name, source, cohort, recommended?, reason?, why?}` (the active workflow and evaluation cohort from the Task's status; `source` is `label`, `floor`, `control`, `treatment`, `scoper` or `escalation`, `cohort` is `labeled`, `control` or `treatment`; `recommended` and `why` record the scoper's choice even when observe mode keeps the floor; omitted for older tasks), `spend?{usedMicroUSD, limitMicroUSD?}` (the task's dollars), `spendFinal?` (`true` when the factory claims that `spend` is the task's last figure: its runs priced again, after the settle window, and the figure left unbucketed by the factory's facts key; absent while the dollars may still move and for a task whose runs the meter could not price, so a surface that prints dollars reads it first and says `spend settling` or `spend unpriced` in place of a figure), `issue?{number, url, author?, labelledBy?}` (`author` as GitHub reports it; a view names it only when it is a GitHub login, 1 to 39 letters and digits with single inner hyphens, or an App's `<slug>[bot]`, and otherwise says "the issue's author"), `pr?{number, url, author?, reviewers?, approvedBy?, approvedCommit?, approvalStale?}` (the maintainer's approval an `AwaitingHuman` agents pull request shows with `merge.approveToMerge` off, beside its reason, which stands: `approvedBy` a GitHub login, `approvedCommit` up to 64 lowercase hex characters, `approvalStale` empty while current, else `older_commit` (newer commits landed) or `before_runs_ended` (an approval of the head submitted before the task's last pushing run ended); neither of the last two without `approvedBy`), `origin?` (the room id of the investigate task whose published issue started this task; the webhook tracker repeats it on every event of the room), `plan?` (the personas the task expects to run, in order, each a persona name, at most 8), `split?{of, parts?[]}` (a split parent's parts: `of` 2 to 5, at most `of` parts, each `{index, issue, room, outcome?}` with `index` 1 to `of`, `room` a room id, `outcome` `landed`, `dropped` or `reverted`, empty while open), `parent?{room, issue, index, of}` (on a part's room: the task it was split from, `room` a room id, `of` 2 to 5, `index` 1 to `of`), `monitor?` (the post-merge monitor's verdict, `healthy`, `regression` or `inconclusive`, only for a task with an `origin`; final once set, so the webhook tracker sends `room.monitor_verdict` once), `mergeByApproval?` (an `AwaitingHuman` pull request a maintainer's approval returns to the gate, as the hand-off comment says: `merge.approveToMerge` on, an agents class, a reason no human must fix on the PR), `retryHeld?` (an `Escalated` `budget-task` task whose enforced task cap still leaves less than a whole run: a plain retry is refused `task_cap_holds`, so no view offers one), `chatAct?{kind, proof}` (the last chat action the factory recorded on the task: `kind` in `stop | retry | answer | plan | split`, `proof` in `signed | unsigned`), `policy?{class?, mode, gateOff?, approveToMerge?, adopted?, conditions?{allowedFiles?, protectedFiles?, modifyOnly?, maxPatchFiles?, maxModifiedLines?, diffShape?, holdoutChecks?, maxPerDay?, adoptLogins?, requiredLabel?, oracle?}, classes?[]{name, mode, adopted?}, mergedHow?, name?, decision?, signal?, truncated?}` (the merge policy that governs the task, from the factory's config: `mode` `live`, `shadow` or `unarmed`; `signal` is what checks the meaning of the policy named by `name` (`links-only`, `semver-patch`, `semver-minor`, `oracle`, `contract` or `none`, see [merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})); at most 16 classes, each list at most 8 entries of at most 120 characters, class names `[a-z0-9-]`, `mergedHow` `class` or `approved`; the room's own repository only, so it is as visible as the room): the factory's facts about the room's task, which the room summary and the Room's `status.task` read. The latest by `seq` wins; a fork reads only its own, after `forked_from` | The factory, through the system route `POST /v1/rooms/{id}/task`: no bridge, room tool or human can write it |
+| `task` | `phase`, `reason?`, `run?{id, role, persona?, trigger?, startedAt?, endedAt?, outcome?, verdict?, microUSD?, provenance?{factoryVersion?, compositionRevision?, harnessImage?, servedModels?}}`, `runs?[]` (`persona` is what the run is for, a lowercase name of 1 to 32 characters `[a-z][a-z0-9-]`, set by the factory alone; the run history, oldest first, at most 20, each shaped like `run`; `outcome` is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`, empty while the run goes on; `verdict` at most 32 bytes; `microUSD` the run's dollars), `budget?{usedTokens, limitTokens}`, `profile?{name, source, cohort, recommended?, reason?, why?}` (the active workflow and evaluation cohort from the Task's status; `source` is `label`, `floor`, `control`, `treatment`, `scoper` or `escalation`, `cohort` is `labeled`, `control` or `treatment`; `recommended` and `why` record the scoper's choice even when observe mode keeps the floor; omitted for older tasks), `spend?{usedMicroUSD, limitMicroUSD?}` (the task's dollars), `spendFinal?` (`true` when the factory claims that `spend` is the task's last figure: its runs priced again, after the settle window, and the figure left unbucketed by the factory's facts key; absent while the dollars may still move and for a task whose runs the meter could not price, so a surface that prints dollars reads it first and says `spend settling` or `spend unpriced` in place of a figure), `issue?{number, url, author?, labelledBy?}` (`author` as GitHub reports it; a view names it only when it is a GitHub login, 1 to 39 letters and digits with single inner hyphens, or an App's `<slug>[bot]`, and otherwise says "the issue's author"), `pr?{number, url, author?, reviewers?, approvedBy?, approvedCommit?, approvalStale?, mergedBy?}` (the maintainer's approval an `AwaitingHuman` agents pull request shows with `merge.approveToMerge` off, beside its reason, which stands: `approvedBy` a GitHub login, `approvedCommit` up to 64 lowercase hex characters, `approvalStale` empty while current, else `older_commit` (newer commits landed) or `before_runs_ended` (an approval of the head submitted before the task's last pushing run ended); neither of the last two without `approvedBy`), `origin?` (the room id of the investigate task whose published issue started this task; the webhook tracker repeats it on every event of the room), `plan?` (the personas the task expects to run, in order, each a persona name, at most 8), `split?{of, parts?[]}` (a split parent's parts: `of` 2 to 5, at most `of` parts, each `{index, issue, room, outcome?}` with `index` 1 to `of`, `room` a room id, `outcome` `landed`, `dropped` or `reverted`, empty while open), `parent?{room, issue, index, of}` (on a part's room: the task it was split from, `room` a room id, `of` 2 to 5, `index` 1 to `of`), `monitor?` (the post-merge monitor's verdict, `healthy`, `regression` or `inconclusive`, only for a task with an `origin`; final once set, so the webhook tracker sends `room.monitor_verdict` once), `mergeByApproval?` (an `AwaitingHuman` pull request a maintainer's approval returns to the gate, as the hand-off comment says: `merge.approveToMerge` on, an agents class, a reason no human must fix on the PR), `retryHeld?` (an `Escalated` `budget-task` task whose enforced task cap still leaves less than a whole run: a plain retry is refused `task_cap_holds`, so no view offers one), `chatAct?{kind, proof}` (the last chat action the factory recorded on the task: `kind` in `stop | retry | answer | plan | split`, `proof` in `signed | unsigned`), `policy?{class?, mode, gateOff?, approveToMerge?, adopted?, conditions?{allowedFiles?, protectedFiles?, modifyOnly?, maxPatchFiles?, maxModifiedLines?, diffShape?, holdoutChecks?, maxPerDay?, adoptLogins?, requiredLabel?, oracle?}, classes?[]{name, mode, adopted?}, mergedHow?, name?, decision?, signal?, truncated?}` (the merge policy that governs the task, from the factory's config: `mode` `live`, `shadow` or `unarmed`; `signal` is what checks the meaning of the policy named by `name` (`links-only`, `semver-patch`, `semver-minor`, `oracle`, `contract` or `none`, see [merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})); at most 16 classes, each list at most 8 entries of at most 120 characters, class names `[a-z0-9-]`, `mergedHow` `class` or `approved`; the room's own repository only, so it is as visible as the room): the factory's facts about the room's task, which the room summary and the Room's `status.task` read. The latest by `seq` wins; a fork reads only its own, after `forked_from` | The factory, through the system route `POST /v1/rooms/{id}/task`: no bridge, room tool or human can write it |
 | `forked_from` | `room`, `seq`, `commit?` (the latest agent commit at or before `seq`: the fork's first `baseRef`, and its PRs' `Forked-from: agent/<room>@<commit>`), `note?` (redacted) | The forker, a human |
 | `commit` | — (no writer sets it yet) | — |
 
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `go test ./internal/envelope/ ./internal/factory/reconciler/ -run 'Fact' -count=1`
Expected: PASS. `ok` for both packages.

- [ ] **Step 5: Commit**

```bash
git add internal/envelope/payloads.go internal/envelope/payloads_test.go internal/factory/reconciler/facts.go internal/factory/reconciler/facts_test.go web/src/summary.ts website/content/docs/operate/upgrading.md website/content/docs/reference/event-envelope.md internal/humanapi/ui/dist
git commit -m "feat(rooms): record who merged the pull request in a task's facts"
```

### Task 7: Decisions read as sentences

M20, first half. The transcript and the run list of Task 9 use the same two functions.

**Files:**
- Modify: `web/src/app.css`
- Modify: `web/src/approval-help.ts`
- Modify: `web/src/chat.ts`
- Create: `web/src/decision.ts`
- Create: `web/test/decision.test.ts`

**Interfaces:**
- Consumes: `personName` (Needs)
- Produces: `decision.ts` `askedText(asked: RoomEvent): string`, `decisionText(d: RoomEvent, asked: RoomEvent | undefined, you?: string): string`; `approval-help.ts` `Rule.noun`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/decision.test.ts
new file mode 100644
--- /dev/null
+++ b/web/test/decision.test.ts
@@ -0,0 +1,56 @@
+// SPDX-License-Identifier: Apache-2.0
+// @vitest-environment jsdom
+import { describe, expect, it } from "vitest";
+import { ChatView } from "../src/chat";
+import type { RoomEvent } from "../src/conn";
+import { askedText, decisionText } from "../src/decision";
+
+const ev = (seq: number, type: string, payload: unknown, id = "agent:r1", role = "implementer"): RoomEvent => ({
+  v: 1, id: String(seq), seq, roomId: "3kq7x2ma", runId: "r1", type, origin: "broker", ts: "2026-10-04T10:42:00Z", redactions: [],
+  actor: { kind: id.split(":")[0], id, ...(role ? { role } : {}) }, payload });
+const asked = (cls?: string) => ev(1, "approval_requested", { approvalId: "a1", callId: "c1", ...(cls ? { class: cls } : {}) });
+const decided = (decision: string, id = "github:lea", reason?: string) => ev(2, "approval_decided", { approvalId: "a1", decision, reason }, id, "");
+
+describe("a decision's sentence", () => {
+  it.each([
+    [decided("approved"), "forge.push", "@lea approved a push"],
+    [decided("denied"), "forge.pr", "@lea denied a pull request action"],
+    [decided("denied", "github:lea", "wrong branch"), "forge.push", "@lea denied a push: wrong branch"],
+    [decided("approved", "human:me"), "forge.push", "You approved a push"],
+    [decided("expired", "system:room-broker"), "mcp.write", "Nobody decided in time: a tool call that can write"],
+    [decided("superseded", "system:room-broker"), "forge.push", "No longer needed: a push"],
+    [decided("later"), "forge.push", "@lea decided a push: later"],
+  ])("%#: names who, what and how", (d, cls, want) => {
+    expect(decisionText(d, asked(cls), "human:me")).toBe(want);
+  });
+  it("says an action when the request is not on the page, or its class is unknown", () => {
+    expect(decisionText(decided("approved"), undefined)).toBe("@lea approved an action");
+    expect(decisionText(decided("approved"), asked("cloud.delete"))).toBe("@lea approved an action");
+    expect(decisionText(decided("approved"), asked("constructor"))).toBe("@lea approved an action");
+  });
+  it("says who asks for what", () => {
+    expect(askedText(asked("forge.push"))).toBe("The implementer asked for a push");
+    expect(askedText(ev(1, "approval_requested", { class: "forge.push" }, "agent:r1", ""))).toBe("The agent asked for a push");
+  });
+});
+
+describe("a decision in the transcript", () => {
+  it("reads as a sentence, the event behind it, for a request and its answer", () => {
+    const el = document.createElement("div");
+    const v = new ChatView(el, 100);
+    v.apply(asked("forge.push"));
+    v.apply(decided("approved"));
+    const rows = [...el.querySelectorAll<HTMLDetailsElement>("details.decision")];
+    expect(rows.map((r) => r.querySelector(".decision-text")!.textContent)).toEqual(["The implementer asked for a push", "@lea approved a push"]);
+    expect(rows[1].querySelector("summary time")?.getAttribute("datetime")).toBe("2026-10-04T10:42:00Z");
+    expect(rows[1].open).toBe(false);
+    expect(rows[1].querySelector("pre")!.textContent).toContain('"approvalId": "a1"');
+    expect(rows.map((r) => r.dataset.seq)).toEqual(["1", "2"]);
+  });
+  it("sets a reason as text", () => {
+    const el = document.createElement("div");
+    new ChatView(el, 100).apply(decided("denied", "github:lea", "<img src=x>"));
+    expect(el.querySelector("img")).toBeNull();
+    expect(el.querySelector(".decision-text")!.textContent).toBe("@lea denied an action: <img src=x>");
+  });
+});
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/decision.test.ts`
Expected: FAIL. `Failed to resolve import "../src/decision"`.

- [ ] **Step 3: Write the code**

```diff
# web/src/app.css
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -906,6 +906,7 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
 .actor-glyph path { vector-effect: non-scaling-stroke; stroke-width: 1.5px; }
 .other { max-width: var(--log-w); color: var(--muted-foreground); }
 .other summary { cursor: pointer; }
+.decision-text { overflow-wrap: anywhere; }
 
 /* Raw view */
 .ev { border-bottom: 1px solid var(--border); padding: 6px 0; }
```

```diff
# web/src/approval-help.ts
--- a/web/src/approval-help.ts
+++ b/web/src/approval-help.ts
@@ -7,44 +7,51 @@
 
 import { span } from "./duration";
 
-// intent is the card's heading: the question the viewer answers.
-export interface Rule { intent: string; why: string; approve: string; deny: string }
+// intent is the card's heading: the question the viewer answers. noun is what was asked for, in a
+// decision's sentence (decision.ts).
+export interface Rule { intent: string; noun: string; why: string; approve: string; deny: string }
 
 const DENIED = "the agent is told no and none of it runs; it may try another way.";
 
 export const RULES: Record<string, Rule> = {
   "forge.push": {
     intent: "Push commits to the forge?",
+    noun: "a push",
     why: "The room's policy asks a person before any push to the forge.",
     approve: "the push goes out and the run continues.",
     deny: `nothing is pushed; ${DENIED}`,
   },
   "forge.pr": {
     intent: "Open or change a pull request?",
+    noun: "a pull request action",
     why: "The room's policy asks a person before a pull request is opened or changed.",
     approve: "the pull request action goes ahead.",
     deny: `no pull request is touched; ${DENIED}`,
   },
   "forge.other": {
     intent: "Run a command that may write to the forge?",
+    noun: "a command that may write to the forge",
     why: "The command is outside the shapes the broker can read as safe (an allowlist): a forge write, an alias or an expansion it cannot see through.",
     approve: "the command runs as written, with the run's forge access.",
     deny: `the command does not run; ${DENIED}`,
   },
   "mcp.write": {
     intent: "Call an MCP tool that can write?",
+    noun: "a tool call that can write",
     why: "The tool is not on the run's read-only list, so it may change something outside the room.",
     approve: "the tool call goes ahead.",
     deny: `the tool is not called; ${DENIED}`,
   },
   "shell.high": {
     intent: "Run a command its own harness flagged as high risk?",
+    noun: "a command flagged as high risk",
     why: "The harness labelled the command high risk and no other rule matched it.",
     approve: "the command runs as written.",
     deny: `the command does not run; ${DENIED}`,
   },
   "egress.new": {
     intent: "Reach a network destination outside the run's egress allow-lists?",
+    noun: "a new network destination",
     why: "The destination is not on the run's egress allow-lists.",
     approve: "the connection is allowed for this call.",
     deny: `no connection is made; ${DENIED}`,
@@ -53,6 +60,7 @@ export const RULES: Record<string, Rule> = {
 
 const GENERIC: Rule = {
   intent: "Take an action the room's policy gates?",
+  noun: "an action",
   why: "The room's policy asks a person before this kind of action.",
   approve: "the action goes ahead.",
   deny: `the action does not run; ${DENIED}`,
```

```diff
# web/src/chat.ts
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -11,6 +11,7 @@
 
 import type { RoomEvent } from "./conn";
 import { Clips } from "./clip";
+import { askedText, decisionText } from "./decision";
 import { teachLesson } from "./lessons-api";
 import { deliveryChip, handoffHead, kindChip, markdown, stateHead } from "./render";
 import { glyph, glyphFor, type GlyphName } from "./glyphs";
@@ -517,6 +518,14 @@ function fallback(ev: RoomEvent): HTMLElement {
   return d;
 }
 
+// decisionRow is an approval's request or its answer as one sentence, the event behind it.
+function decisionRow(ev: RoomEvent, text: string): HTMLElement {
+  const d = fallback(ev);
+  d.classList.add("decision");
+  d.querySelector("summary")!.replaceChildren(el("span", "decision-text", text), " ", time(ev.ts));
+  return d;
+}
+
 // The harness's note as a run starts (images/maku-harness/agent_run.py ProgressNotes): it repeats
 // what the rail's live node and the Now band already say.
 const harnessStart = /^(?:\(resumed\) )?Harness \([^)]*\): the agent started working\.$/;
@@ -654,6 +663,8 @@ export class ChatView {
   // A decision whose call the page never saw (the tail started between them)
   // renders as a marker; if the call still arrives, the marker folds into it.
   private pending = new Map<string, RoomEvent[]>();
+  // Each approval's request, for its answer's sentence: what was asked for.
+  private asked = new Map<string, RoomEvent>();
   // Each run's screenshots the chat has shown, for the viewer's previous and next.
   private shots = new Map<string, Shot[]>();
   private clips: Clips;
@@ -734,10 +745,13 @@ export class ChatView {
         this.put(ev.seq, row, "member");
         break;
       }
+      // An approval is part of the step's work, not a turn of the conversation.
       case "approval_requested":
+        this.asked.set(String(p.approvalId), ev);
+        this.put(ev.seq, decisionRow(ev, askedText(ev)), "member");
+        break;
       case "approval_decided":
-        // An approval is part of the step's work, not a turn of the conversation.
-        this.put(ev.seq, fallback(ev), "member");
+        this.put(ev.seq, decisionRow(ev, decisionText(ev, this.asked.get(String(p.approvalId)), you)), "member");
         break;
       case "handoff":
         this.put(ev.seq, this.tools(handoff(ev), ev.seq), "break");
```

```diff
# web/src/decision.ts
new file mode 100644
--- /dev/null
+++ b/web/src/decision.ts
@@ -0,0 +1,30 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// An approval's request and its answer as sentences: "The implementer asked for a push",
+// "@lea approved a push". The transcript and the ended room's list of runs say them the same way.
+// The one text a person wrote, a denial's reason, is returned as text for textContent.
+
+import { ruleFor } from "./approval-help";
+import type { RoomEvent } from "./conn";
+import { personName } from "./person";
+
+const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
+const what = (asked?: RoomEvent) => ruleFor(String(asked?.payload?.class ?? "")).noun;
+
+export function askedText(asked: RoomEvent): string {
+  return `The ${asked.actor.role || "agent"} asked for ${what(asked)}`;
+}
+
+// decisionText reads d with the request it answers, when the page holds it; without it, "an action".
+export function decisionText(d: RoomEvent, asked: RoomEvent | undefined, you?: string): string {
+  const p = d.payload ?? {};
+  const who = cap(personName({ principal: d.actor.id }, you));
+  const reason = typeof p.reason === "string" && p.reason.trim() ? `: ${p.reason.trim()}` : "";
+  switch (p.decision) {
+    case "approved": return `${who} approved ${what(asked)}${reason}`;
+    case "denied": return `${who} denied ${what(asked)}${reason}`;
+    case "expired": return `Nobody decided in time: ${what(asked)}`;
+    case "superseded": return `No longer needed: ${what(asked)}`;
+  }
+  return `${who} decided ${what(asked)}: ${String(p.decision ?? "no answer recorded")}`;
+}
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/decision.test.ts && npx tsc --noEmit`
Expected: PASS. 11 passed.

- [ ] **Step 5: Commit**

```bash
git add web/src/app.css web/src/approval-help.ts web/src/chat.ts web/src/decision.ts web/test/decision.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): read approvals and their answers as sentences"
```

### Task 8: The Outcome block

M12, M13. Every line comes from a fact in the summary; a missing fact is left out. "Merged by Maku" needs `mergedHow`, which the factory sets for its own merges alone. Its styles come with Task 10, which first mounts it.

**Files:**
- Create: `web/src/outcome.ts`
- Create: `web/test/outcome.test.ts`

**Interfaces:**
- Consumes: `format.ts`, `personName`, `outLink`, `reasonText` (Needs); `mergedBy` (Task 6)
- Produces: `outcome.ts` `isEnded(s: Summary): boolean`, `renderOutcome(root: HTMLElement, s: Summary): void`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/outcome.test.ts
new file mode 100644
--- /dev/null
+++ b/web/test/outcome.test.ts
@@ -0,0 +1,118 @@
+// SPDX-License-Identifier: Apache-2.0
+// @vitest-environment jsdom
+import { describe, expect, it } from "vitest";
+import { isEnded, renderOutcome } from "../src/outcome";
+import type { FlowNode, Summary } from "../src/summary";
+
+const node = (o: Partial<FlowNode> = {}): FlowNode => ({ run: "r1", persona: "implementer", role: "implementer", round: 1,
+  startedAt: "2026-10-04T10:00:00Z", endedAt: "2026-10-04T10:29:00Z", fromSeq: 2, toSeq: 90, outcome: "succeeded", tools: { ok: 40, failed: 3 }, ...o });
+const pr = { number: 41, url: "https://github.com/acme/shop/pull/41" };
+const sum = (status: Partial<Summary["status"]>, flow?: Partial<NonNullable<Summary["flow"]>>): Summary => ({
+  apiVersion: "summary/v1", room: "3kq7x2ma", url: "", needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:90",
+  status: { phase: "Done", run: null, budget: null, pr: null, issue: null, lastVerdict: null, ...status },
+  ...(flow ? { flow: { nodes: [node()], ...flow } } : {}) });
+const facts = (s: Summary) => {
+  const root = document.createElement("div");
+  renderOutcome(root, s);
+  return Object.fromEntries([...root.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling!.textContent]));
+};
+const done = [{ phase: "Done", at: "2026-10-04T10:42:00Z", seq: 88 }];
+
+describe("the Outcome block", () => {
+  it("says a merge's time and who merged it", () => {
+    const got = facts(sum({ pr: { ...pr, mergedBy: "lea" }, spend: { usedMicroUSD: 2_640_000, limitMicroUSD: 5_100_000 }, spendFinal: true,
+      evidence: { head: "abc1234def", checks: { round: 1, seconds: 60, steps: [
+        { name: "a", result: "pass", seconds: 1, ci: "a" }, { name: "b", result: "pass", seconds: 1, ci: "b" }, { name: "c", result: "timeout", seconds: 1, ci: "c" }] } } },
+    { milestones: done }));
+    expect(got.Result).toMatch(/^Merged by @lea · /);
+    expect(got["Pull request"]).toBe("#41 ↗");
+    expect(got.Checks).toBe("2 passed, 1 timed out, on abc1234");
+    expect(got.Cost).toBe("$2.64 of $5.10 (52 %) · 1 run, 29 min");
+    expect(got).not.toHaveProperty("Why it stopped");
+  });
+  // The factory sets mergedHow for its own merges alone: without it, an App is named, never taken for Maku.
+  it.each([
+    ["acme-merger[bot]", "class", "Merged by Maku, under its policy"],
+    ["acme-merger[bot]", "approved", "Merged by Maku, after a maintainer's approval"],
+    ["renovate[bot]", undefined, "Merged by renovate"],
+    ["github-merge-queue[bot]", undefined, "Merged by github-merge-queue"],
+  ])("names who merged: %s, %s", (mergedBy, mergedHow, want) => {
+    const s = sum({ pr: { ...pr, mergedBy }, policy: { mode: "live", how: "x", ...(mergedHow ? { mergedHow: mergedHow as "class" } : {}) } }, {});
+    expect(facts(s).Result).toBe(want);
+  });
+  it("says merged alone in a room whose log names nobody", () => {
+    expect(facts(sum({ pr }, {})).Result).toBe("Merged");
+  });
+  it.each<[string, Partial<Summary["status"]>, Partial<NonNullable<Summary["flow"]>> | undefined, string]>([
+    ["escalated with no pull request", { phase: "Escalated" }, {}, "Stopped before opening a pull request"],
+    ["escalated with one", { phase: "Escalated", pr }, {}, "Stopped after opening its pull request"],
+    ["stopped", { phase: "Stopped", state: "stopped" }, {}, "Stopped before opening a pull request"],
+    ["stopped in Closed form", { phase: "Closed", reasonCode: "cancelled" }, {}, "Cancelled before opening a pull request"],
+    ["closed with no run", { phase: "Closed" }, undefined, "Closed before any run started"],
+    ["rejected", { phase: "Rejected" }, {}, "Rejected"],
+    ["reverted", { phase: "Reverted", pr }, {}, "Merged, then reverted"],
+    ["nothing to change", { phase: "NoOp" }, {}, "Finished: nothing to change"],
+    ["waiting on a review", { phase: "AwaitingHuman", state: "waiting_for_human", pr }, {}, "Pull request ready for a maintainer"],
+    ["a room with no task", { phase: "Idle", state: "waiting_for_human" }, {}, "The last run finished"],
+    ["a room whose run failed", { phase: "Idle" }, { nodes: [node({ outcome: "failed" })] }, "The last run failed"],
+  ])("names the result: %s", (_, status, flow, want) => {
+    expect(facts(sum(status, flow)).Result).toBe(want);
+  });
+  // A sealed room's phase is the room's own: what its task came to is in the milestones.
+  it("reads a sealed room's result from its task's last milestone", () => {
+    const at = "2026-10-04T10:42:00Z";
+    expect(facts(sum({ phase: "Sealed", pr: { ...pr, mergedBy: "lea" } }, { milestones: [...done, { phase: "Closed", at, seq: 90 }] })).Result).toMatch(/^Merged by @lea/);
+    expect(facts(sum({ phase: "Closed" }, { milestones: [{ phase: "NoOp", at, seq: 80 }] })).Result).toBe("Finished: nothing to change");
+  });
+  it("says why it stopped, with the figures when a budget did it", () => {
+    expect(facts(sum({ phase: "Escalated", reason: "too little task budget left for a run", reasonCode: "budget-task", budget: { usedTokens: 8_400_000, limitTokens: 3_000_000 } }, {}))["Why it stopped"])
+      .toBe("Too little task budget left for a run: 8.4 M tokens used, limit 3 M");
+    expect(facts(sum({ phase: "Escalated", reason: "the agent stopped on an error", budget: { usedTokens: 1, limitTokens: 2 } }, {}))["Why it stopped"]).toBe("The agent stopped on an error");
+    expect(facts(sum({ phase: "Escalated", reasonCode: "never_heard_of" }, {}))["Why it stopped"]).toBe("Never heard of");
+  });
+  it("leaves out what the broker does not hold", () => {
+    expect(facts(sum({ phase: "Closed" }))).toEqual({ Result: "Closed before any run started" });
+  });
+  it("labels the agent's own words, and sets them as text", () => {
+    const root = document.createElement("div");
+    renderOutcome(root, sum({ pr }, { nodes: [node({ handoff: "Fixed <b>it</b> in `sort.ts`" }), node({ run: "r2", role: "reviewer", persona: "reviewer", verdict: "approve" })] }));
+    const last = [...root.querySelectorAll("dt")].at(-1)!;
+    expect(last.textContent).toBe("The implementer reports");
+    expect(last.nextElementSibling!.textContent).toBe("Fixed <b>it</b> in sort.ts");
+    expect(root.querySelector("b")).toBeNull();
+    expect(last.nextElementSibling!.querySelector("code")?.textContent).toBe("sort.ts");
+  });
+  it("is a region named by its heading, its pull request a link", () => {
+    const root = document.createElement("section");
+    renderOutcome(root, sum({ pr }, {}));
+    const h = root.querySelector("h2")!;
+    expect(h.textContent).toBe("Outcome");
+    expect(root.getAttribute("aria-labelledby")).toBe(h.id);
+    expect(root.querySelector<HTMLAnchorElement>("dd a")!.href).toBe(pr.url);
+  });
+  it("keeps its nodes when nothing changed, so a focused link stays focused", () => {
+    const root = document.createElement("section");
+    renderOutcome(root, sum({ pr }, {}));
+    const a = root.querySelector("a");
+    renderOutcome(root, sum({ pr }, {}));
+    expect(root.querySelector("a")).toBe(a);
+  });
+});
+
+describe("whether a room has ended", () => {
+  it.each<[string, Partial<Summary["status"]>, Partial<NonNullable<Summary["flow"]>> | undefined, boolean]>([
+    ["merged", { phase: "Done", state: "done" }, {}, true],
+    ["escalated", { phase: "Escalated", state: "waiting_for_human" }, {}, true],
+    ["stopped", { phase: "Stopped", state: "stopped" }, {}, true],
+    ["closed, no run", { phase: "Closed" }, undefined, true],
+    ["waiting on a maintainer after a run", { phase: "AwaitingHuman", state: "waiting_for_human" }, {}, true],
+    ["waiting on a plan, no run yet", { phase: "AwaitingHuman", state: "waiting_for_human" }, { nodes: [] }, false],
+    ["a run on", { phase: "Implementing", state: "running" }, { nodes: [node({ endedAt: undefined, outcome: undefined })] }, false],
+    ["between two runs", { phase: "Reviewing", state: "running" }, {}, false],
+    ["waiting on CI", { phase: "AwaitingCI", state: "running" }, {}, false],
+    ["queued", { phase: "Queued", state: "queued" }, { nodes: [] }, false],
+    ["a new room", { phase: "Open" }, undefined, false],
+  ])("%s: %#", (_, status, flow, want) => {
+    expect(isEnded(sum(status, flow))).toBe(want);
+  });
+});
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/outcome.test.ts`
Expected: FAIL. `Failed to resolve import "../src/outcome"`.

- [ ] **Step 3: Write the code**

```diff
# web/src/outcome.ts
new file mode 100644
--- /dev/null
+++ b/web/src/outcome.ts
@@ -0,0 +1,128 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// What came of a room whose run has ended: the result, why it stopped, the pull request, its checks
+// and the cost, from summary/v1 alone. A fact the broker does not hold is left out, never guessed.
+// The one text an agent wrote, its hand-off, is labelled as its own report and set as text.
+
+import { el } from "./controls";
+import { span } from "./duration";
+import { isLive, personaLabel, terminal } from "./flow";
+import { plural, timeText } from "./format";
+import { outLink } from "./links";
+import { personName } from "./person";
+import { reasonText } from "./reasons";
+import { fmtTokens } from "./strip";
+import { inlineCode, spendWords, type Evidence, type FlowNode, type Summary } from "./summary";
+
+const nodesOf = (s: Summary): FlowNode[] => s.flow?.nodes ?? [];
+
+// isEnded: no run is on, and nothing more comes until a person acts. Between two runs, on CI or in
+// the queue the factory still works. A room that waits before its first run has no outcome yet.
+export function isEnded(s: Summary): boolean {
+  const st = s.status;
+  if ((st.run && !st.run.endedAt) || nodesOf(s).some(isLive)) return false;
+  if (terminal.has(st.phase)) return true;
+  return nodesOf(s).length > 0 && st.state !== "running" && st.state !== "queued";
+}
+
+const mergedPhase = (p: string) => p === "Merged" || p === "Verifying" || p === "Done";
+
+// mergeWords says Maku merged only on mergedHow, which the factory sets for its own merges alone. Any
+// other App ("<slug>[bot]": Renovate, a merge queue) goes by its name, a person by their login.
+function mergeWords(st: Summary["status"]): string {
+  const by = st.pr?.mergedBy;
+  if (!by) return "Merged";
+  const how = st.policy?.mergedHow;
+  if (how) return how === "approved" ? "Merged by Maku, after a maintainer's approval" : "Merged by Maku, under its policy";
+  return `Merged by ${by.endsWith("[bot]") ? by.slice(0, -"[bot]".length) : personName({ login: by })}`;
+}
+
+// taskPhase is the phase the task ended in. A closed or sealed room's own phase hides it; the last
+// milestone that ended the task still says it.
+function taskPhase(s: Summary): string {
+  const p = s.status.phase;
+  if (p !== "Closed" && p !== "Sealed") return p;
+  return s.flow?.milestones?.filter((m) => terminal.has(m.phase) && m.phase !== "Closed" && m.phase !== "Sealed").at(-1)?.phase ?? p;
+}
+
+function result(s: Summary): (string | Node)[] {
+  const st = s.status;
+  const runs = nodesOf(s);
+  const phase = taskPhase(s);
+  switch (phase) {
+    case "Done": case "Merged": {
+      if (!st.pr) return ["Finished"];
+      const at = s.flow?.milestones?.find((m) => mergedPhase(m.phase))?.at;
+      return at ? [`${mergeWords(st)} · `, timeText(at)] : [mergeWords(st)];
+    }
+    case "Reverted": return ["Merged, then reverted"];
+    case "NoOp": return ["Finished: nothing to change"];
+    case "Rejected": return ["Rejected"];
+    case "Escalated": case "Stopped": case "Closed": case "Sealed": {
+      const verb = st.reasonCode === "cancelled" ? "Cancelled" : phase === "Closed" || phase === "Sealed" ? "Closed" : "Stopped";
+      return [!runs.length ? `${verb} before any run started` : st.pr ? `${verb} after opening its pull request` : `${verb} before opening a pull request`];
+    }
+  }
+  if (st.pr) return ["Pull request ready for a maintainer"];
+  const last = runs[runs.length - 1]?.outcome;
+  return [last === "succeeded" ? "The last run finished" : last === "failed" || last === "lost" ? "The last run failed" : last ? "The last run was stopped" : "The last run ended"];
+}
+
+const cap = (t: string) => t.charAt(0).toUpperCase() + t.slice(1);
+
+function why(st: Summary["status"]): string {
+  if (!["Escalated", "Stopped", "Rejected", "Reverted", "Closed"].includes(st.phase)) return "";
+  const text = st.reason || (st.reasonCode && st.reasonCode !== "cancelled" ? reasonText(st.reasonCode) : "");
+  if (!text) return "";
+  const b = st.budget;
+  const over = b && b.limitTokens > 0 && b.usedTokens > b.limitTokens;
+  return cap(text) + (over ? `: ${fmtTokens(b.usedTokens)} tokens used, limit ${fmtTokens(b.limitTokens)}` : "");
+}
+
+const RESULTS: [string, string][] = [["pass", "passed"], ["fail", "failed"], ["timeout", "timed out"], ["skip", "skipped"]];
+
+function checks(ev?: Evidence): string {
+  const head = ev?.head ? `, on ${ev.head.slice(0, 7)}` : "";
+  if (!ev?.checks) return ev?.stale ? "None for the latest commit" : "";
+  if (ev.checks.skipped) return `Skipped: ${ev.checks.skipped}${head}`;
+  const parts = RESULTS.map(([k, words]) => [ev.checks!.steps?.filter((x) => x.result === k).length ?? 0, words] as const)
+    .filter(([n]) => n > 0).map(([n, words]) => `${n} ${words}`);
+  return parts.length ? parts.join(", ") + head : "";
+}
+
+function cost(s: Summary): string {
+  const runs = nodesOf(s);
+  const ms = runs.reduce((t, n) => t + Math.max(0, Date.parse(n.endedAt ?? "") - Date.parse(n.startedAt ?? "") || 0), 0);
+  const work = runs.length ? `${plural(runs.length, "run")}${ms > 0 ? `, ${span(ms)}` : ""}` : "";
+  return [cap(spendWords(s.status)), work].filter(Boolean).join(" · ");
+}
+
+let ids = 0;
+
+// renderOutcome fills root, a region named by its heading. It rebuilds only when a fact changed: a
+// rebuild would drop the focus from its link.
+export function renderOutcome(root: HTMLElement, s: Summary): void {
+  const st = s.status;
+  const report = [...nodesOf(s)].reverse().find((n) => n.handoff);
+  const key = JSON.stringify([st.phase, st.reason, st.reasonCode, st.pr, st.policy?.mergedHow, st.evidence, st.budget, st.spend, st.spendFinal, st.state,
+    s.flow?.milestones, nodesOf(s)]);
+  if (root.dataset.key === key) return;
+  root.dataset.key = key;
+  root.classList.add("outcome");
+  const title = el("h2", { id: root.getAttribute("aria-labelledby") || `outcome-title-${++ids}`, textContent: "Outcome" });
+  root.setAttribute("aria-labelledby", title.id);
+  const dl = el("dl");
+  const fact = (name: string, value: (string | Node)[]) => {
+    if (!value.some((v) => typeof v !== "string" || v)) return;
+    const dd = el("dd");
+    dd.append(...value);
+    dl.append(el("dt", { textContent: name }), dd);
+  };
+  fact("Result", result(s));
+  fact("Why it stopped", [why(st)]);
+  if (st.pr) fact("Pull request", [outLink(`#${st.pr.number}`, st.pr.url)]);
+  fact("Checks", [checks(st.evidence)]);
+  fact("Cost", [cost(s)]);
+  if (report) fact(`The ${personaLabel(report.persona || report.role)} reports`, inlineCode(report.handoff!));
+  root.replaceChildren(title, dl);
+}
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/outcome.test.ts && npx tsc --noEmit`
Expected: PASS. 34 passed.

- [ ] **Step 5: Commit**

```bash
git add web/src/outcome.ts web/test/outcome.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): say what came of an ended room from the broker's facts"
```

### Task 9: One closed row per run

M14. A row opens the existing run view through `select`. People's messages and decisions stand between the rows, in time order. Do not build a second transcript.

**Files:**
- Create: `web/src/run-list.ts`
- Create: `web/test/run-list.test.ts`

**Interfaces:**
- Consumes: `askedText`, `decisionText` (Task 7); `format.ts` (Needs)
- Produces: `run-list.ts` `mountRunList(o: { select: (run: string) => void; show: (seq: number) => void; you: () => string | undefined }): RunList`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/run-list.test.ts
new file mode 100644
--- /dev/null
+++ b/web/test/run-list.test.ts
@@ -0,0 +1,84 @@
+// SPDX-License-Identifier: Apache-2.0
+// @vitest-environment jsdom
+import { describe, expect, it, vi } from "vitest";
+import type { RoomEvent } from "../src/conn";
+import { mountRunList } from "../src/run-list";
+import type { FlowNode } from "../src/summary";
+
+const node = (o: Partial<FlowNode>): FlowNode => ({ run: "r1", persona: "implementer", role: "implementer", round: 1, startedAt: "2026-10-04T10:00:00Z",
+  endedAt: "2026-10-04T10:29:00Z", fromSeq: 2, toSeq: 90, outcome: "succeeded", tools: { ok: 409, failed: 3 }, microUSD: 2_640_000, ...o });
+const ev = (seq: number, at: string, type: string, payload: unknown, id = "github:lea", kind = "human"): RoomEvent => ({
+  v: 1, id: String(seq), seq, roomId: "3kq7x2ma", type, origin: "web", ts: `2026-10-04T${at}:00Z`, redactions: [], actor: { kind, id }, payload });
+const mount = () => {
+  const select = vi.fn(), show = vi.fn();
+  const list = mountRunList({ select, show, you: () => "human:me" });
+  document.body.replaceChildren(list.el);
+  return { list, select, show, rows: () => [...list.el.querySelectorAll("li")].map((l) => l.textContent) };
+};
+
+describe("the list of runs", () => {
+  it("gives each run one closed row: role, how it ended, duration, tool calls, failures, cost", () => {
+    const { list, select } = mount();
+    list.set([node({}), node({ run: "r2", persona: "reviewer", role: "reviewer", round: 2, verdict: "approve", startedAt: "2026-10-04T10:30:00Z", endedAt: "2026-10-04T10:34:00Z",
+      tools: { ok: 1, failed: 0 }, microUSD: 80_000, fromSeq: 91, toSeq: 120 })]);
+    const [a, b] = [...list.el.querySelectorAll<HTMLButtonElement>("button.run-row")];
+    expect(a.querySelector(".run-name")!.textContent).toBe("implementer");
+    expect(a.querySelector(".rail-chip")!.textContent).toBe("✓ finished");
+    expect(a.querySelector(".run-facts")!.textContent).toBe("29 min · 412 tool calls · 3 failed · $2.64");
+    expect(b.querySelector(".run-name")!.textContent).toBe("reviewer · round 2");
+    expect(b.querySelector(".rail-chip")!.textContent).toBe("✓ approve");
+    expect(b.querySelector(".run-facts")!.textContent).toBe("4 min · 1 tool call · $0.08");
+    b.click();
+    expect(select).toHaveBeenCalledWith("r2");
+  });
+  it("leaves out what a run's record lacks", () => {
+    const { list } = mount();
+    list.set([node({ startedAt: undefined, endedAt: undefined, microUSD: undefined, tools: { ok: 0, failed: 0 }, outcome: "failed" })]);
+    expect(list.el.querySelector(".run-facts")!.textContent).toBe("");
+    expect(list.el.querySelector(".rail-chip")!.textContent).toBe("failed");
+  });
+  it("puts people's messages and decisions between the runs, in time order", () => {
+    const { list, show, rows } = mount();
+    list.apply(ev(1, "09:59", "message", { text: "Sort by status" }));
+    list.apply(ev(40, "10:10", "message", { text: "working" }, "agent:r1", "agent"));
+    list.apply(ev(41, "10:12", "message", { text: "@maku ping", kind: "team_comment" }));
+    list.apply(ev(50, "10:20", "approval_requested", { approvalId: "a", class: "forge.push" }, "agent:r1", "agent"));
+    list.apply(ev(51, "10:21", "approval_decided", { approvalId: "a", decision: "approved" }));
+    list.apply(ev(95, "10:31", "message", { text: "Check\nthe tests" }, "human:me"));
+    list.set([node({}), node({ run: "r2", persona: "reviewer", role: "reviewer", startedAt: "2026-10-04T10:30:00Z", endedAt: "2026-10-04T10:34:00Z", fromSeq: 91 })]);
+    expect(rows().map((t) => t!.replace(/ \d+ Oct.*$/, ""))).toEqual([
+      "@lea Sort by status", "implementer✓ finished29 min · 412 tool calls · 3 failed · $2.64", "@lea approved a push",
+      "reviewer✓ finished4 min · 412 tool calls · 3 failed · $2.64", "You Check the tests"]);
+    list.el.querySelectorAll<HTMLButtonElement>("button.run-said")[1].click();
+    expect(show).toHaveBeenCalledWith(51);
+  });
+  it("takes an event that comes after the list is drawn, once", () => {
+    const { list, rows } = mount();
+    list.set([node({})]);
+    const e = ev(92, "10:40", "message", { text: "Thanks" });
+    list.apply(e);
+    list.apply(e);
+    expect(rows()).toHaveLength(2);
+  });
+  it("sets a message as text, and says where the ones it lacks are", () => {
+    const { list } = mount();
+    list.apply(ev(700, "10:40", "message", { text: "<img src=x>" }));
+    list.set([node({})]);
+    expect(list.el.querySelector("img")).toBeNull();
+    expect(list.el.querySelector(".run-list-earlier")!.textContent).toBe("Older messages are in each run's own log.");
+    const full = mount();
+    full.list.apply(ev(1, "09:59", "message", { text: "hi" }));
+    full.list.set([node({})]);
+    expect(full.list.el.querySelector(".run-list-earlier")).toBeNull();
+  });
+  it("keeps the focus on a row through a refresh, and rebuilds nothing when nothing changed", () => {
+    const { list } = mount();
+    list.set([node({})]);
+    const row = list.el.querySelector<HTMLButtonElement>("button.run-row")!;
+    row.focus();
+    list.set([node({})]);
+    expect(list.el.querySelector("button.run-row")).toBe(row);
+    list.set([node({ microUSD: 3_000_000 })]);
+    expect((document.activeElement as HTMLElement).dataset.run).toBe("r1");
+  });
+});
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/run-list.test.ts`
Expected: FAIL. `Failed to resolve import "../src/run-list"`.

- [ ] **Step 3: Write the code**

```diff
# web/src/run-list.ts
new file mode 100644
--- /dev/null
+++ b/web/src/run-list.ts
@@ -0,0 +1,105 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// An ended room's runs, one closed row each, with what people said and decided between them in time
+// order. A row opens the run view (runview.ts), which reads the run's whole log: this list holds none
+// of it. Messages and decisions come from the events the page was sent, so older ones may be missing.
+
+import type { RoomEvent } from "./conn";
+import { el } from "./controls";
+import { decisionText } from "./decision";
+import { chip, detailParts, personaLabel } from "./flow";
+import { absoluteTime, plural, usd } from "./format";
+import { span } from "./duration";
+import { glyph, glyphFor } from "./glyphs";
+import { icon } from "./icons";
+import { personName } from "./person";
+import type { FlowNode } from "./summary";
+
+const maxSaid = 200;
+
+export interface RunList {
+  el: HTMLElement;
+  apply(e: RoomEvent): void;
+  set(nodes: FlowNode[]): void;
+}
+
+const isSaid = (e: RoomEvent) => e.actor.kind === "human"
+  && ((e.type === "message" && e.payload?.kind !== "team_comment" && !!String(e.payload?.text ?? "").trim()) || e.type === "approval_decided");
+
+function facts(n: FlowNode): string {
+  const d = detailParts(n, NaN); // no clock: a run with no end says no duration
+  const calls = n.tools.ok + n.tools.failed;
+  return [d.ms === undefined ? "" : span(d.ms), calls ? plural(calls, "tool call") : "", n.tools.failed ? `${n.tools.failed} failed` : "",
+    n.microUSD ? usd(n.microUSD) : ""].filter(Boolean).join(" · ");
+}
+
+// mountRunList: select opens a run; show takes the reader to an event in the log.
+export function mountRunList(o: { select: (run: string) => void; show: (seq: number) => void; you: () => string | undefined }): RunList {
+  const root = el("div", { className: "run-list" });
+  const ol = el("ol");
+  ol.setAttribute("aria-label", "Runs and what people said");
+  root.append(ol);
+  const said = new Map<number, RoomEvent>();
+  const asked = new Map<string, RoomEvent>();
+  let nodes: FlowNode[] | undefined;
+  let first = Infinity; // the oldest event the page was sent
+  let shown = "";
+
+  const runRow = (n: FlowNode) => {
+    const b = el("button", { type: "button", className: "run-row" });
+    b.dataset.run = n.run;
+    const c = chip(n);
+    const mark = el("span", { className: "rail-chip", textContent: c.text === "✓" ? "✓ finished" : c.text });
+    mark.dataset.kind = c.kind;
+    b.append(icon("chevron"), glyph(glyphFor(n.persona, n.role)),
+      el("span", { className: "run-name", textContent: personaLabel(n.persona || n.role) + (n.round > 1 ? ` · round ${n.round}` : "") }),
+      mark, el("span", { className: "run-facts", textContent: facts(n) }));
+    b.onclick = () => o.select(n.run);
+    return b;
+  };
+  const saidRow = (e: RoomEvent) => {
+    const b = el("button", { type: "button", className: "run-said", title: "Show it in the log" });
+    b.dataset.seq = String(e.seq);
+    const you = o.you();
+    if (e.type === "message") {
+      const who = personName({ principal: e.actor.id }, you);
+      b.append(el("span", { className: "run-said-who", textContent: who === "you" ? "You" : who }), " ",
+        el("span", { className: "run-said-text", textContent: String(e.payload.text).replace(/\s+/g, " ").trim() }), " ");
+    } else {
+      b.append(el("span", { className: "run-said-text", textContent: decisionText(e, asked.get(String(e.payload?.approvalId)), you) }), " ");
+    }
+    b.append(el("time", { dateTime: e.ts, textContent: absoluteTime(e.ts) }));
+    b.onclick = () => o.show(e.seq);
+    return b;
+  };
+
+  const draw = () => {
+    if (!nodes) return;
+    const key = JSON.stringify([nodes, [...said.keys()], first > 1, o.you()]);
+    if (key === shown) return;
+    shown = key;
+    let at = 0; // a run with no start stands after the one before it
+    const items = [
+      ...nodes.map((n) => ({ at: (at = Date.parse(n.startedAt ?? "") || at), seq: n.fromSeq, row: runRow(n) })),
+      ...[...said.values()].map((e) => ({ at: Date.parse(e.ts) || 0, seq: e.seq, row: saidRow(e) })),
+    ].sort((a, b) => a.at - b.at || a.seq - b.seq);
+    const held = document.activeElement instanceof HTMLElement && ol.contains(document.activeElement) ? document.activeElement.dataset : undefined;
+    ol.replaceChildren(...items.map((i) => { const li = el("li"); li.append(i.row); return li; }));
+    root.querySelector(".run-list-earlier")?.remove();
+    if (first > 1 && first !== Infinity) root.prepend(el("p", { className: "run-list-earlier", textContent: "Older messages are in each run's own log." }));
+    if (held) [...ol.querySelectorAll<HTMLElement>("button")].find((b) => held.run ? b.dataset.run === held.run : b.dataset.seq === held.seq)?.focus({ preventScroll: true });
+  };
+
+  return {
+    el: root,
+    apply(e) {
+      first = Math.min(first, e.seq);
+      if (e.type === "approval_requested") asked.set(String(e.payload?.approvalId), e);
+      if (!isSaid(e) || said.has(e.seq)) return;
+      said.set(e.seq, e);
+      if (said.size > maxSaid) said.delete(said.keys().next().value!);
+      draw();
+    },
+    set(next) { nodes = next; draw(); },
+  };
+}
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/run-list.test.ts && npx tsc --noEmit`
Expected: PASS. 6 passed.

- [ ] **Step 5: Commit**

```bash
git add web/src/run-list.ts web/test/run-list.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): list a room's runs, with what people said between them"
```

### Task 10: An ended room opens on its outcome

M15, M16. `ended.ts` picks what the column shows and writes it on the room body as `data-show`: `wait`, `log`, `outcome` or `both`. See "How the view is chosen" above. The log is hidden, never emptied, and the announcer sits outside the part that folds, so folding reads nothing out again.

**Files:**
- Modify: `web/DESIGN.md`
- Modify: `web/preview/flow-fixtures.ts`
- Modify: `web/preview/full.ts`
- Modify: `web/preview/page.ts`
- Modify: `web/src/app.css`
- Create: `web/src/ended.ts`
- Modify: `web/src/room.ts`
- Create: `web/test/ended.test.ts`
- Modify: `web/test/room.test.ts`
- Modify: `website/content/docs/use/interfaces/room-page.md`

**Interfaces:**
- Consumes: Tasks 8 and 9
- Produces: `ended.ts` `mountEnded(body, transcript, o): Ended`, `WAIT_MS = 5000`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/ended.test.ts
new file mode 100644
--- /dev/null
+++ b/web/test/ended.test.ts
@@ -0,0 +1,108 @@
+// SPDX-License-Identifier: Apache-2.0
+// @vitest-environment jsdom
+import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import { mountEnded, WAIT_MS } from "../src/ended";
+import type { Summary } from "../src/summary";
+
+const sum = (phase: string, state: string): Summary => ({
+  apiVersion: "summary/v1", room: "3kq7x2ma", url: "", needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:9",
+  status: { phase, state, run: null, budget: null, pr: null, issue: null, lastVerdict: null },
+  flow: { nodes: [{ run: "r1", persona: "implementer", role: "implementer", round: 1, startedAt: "2026-10-04T10:00:00Z", endedAt: "2026-10-04T10:29:00Z",
+    fromSeq: 2, toSeq: 9, outcome: "succeeded", tools: { ok: 1, failed: 0 } }] } });
+const over = sum("Done", "done"), busy = sum("Reviewing", "running");
+
+const mount = () => {
+  const body = document.createElement("div"), main = document.createElement("main");
+  const head = document.createElement("div");
+  body.append(head, main);
+  document.body.replaceChildren(body);
+  const opened = vi.fn();
+  const e = mountEnded(body, head, { select: () => {}, show: () => {}, you: () => undefined, opened });
+  return { e, body, main, opened, show: () => body.dataset.show };
+};
+
+describe("what an opened room shows", () => {
+  beforeEach(() => vi.useFakeTimers());
+  afterEach(() => vi.useRealTimers());
+
+  it("waits for the state, the history and the summary, then opens an ended room on its outcome", () => {
+    const { e, show, body, main } = mount();
+    expect(show()).toBe("wait");
+    e.state(false, 9);
+    e.history(8);
+    e.summary(over);
+    expect(show()).toBe("wait");
+    e.history(9);
+    expect(show()).toBe("outcome");
+    expect(e.el.nextElementSibling!.nextElementSibling).toBe(main); // above the transcript's head
+    expect(body.querySelector(".outcome h2")!.textContent).toBe("Outcome");
+    expect(body.querySelectorAll(".run-row")).toHaveLength(1);
+    expect(body.querySelector(".log-toggle")!.getAttribute("aria-expanded")).toBe("false");
+  });
+  it("opens a live room on its log at the first state frame", () => {
+    const { e, show } = mount();
+    e.state(true, 500);
+    expect(show()).toBe("log");
+    e.summary(busy);
+    expect(show()).toBe("log");
+  });
+  it("opens a room between two runs on its log", () => {
+    const { e, show } = mount();
+    e.state(false, 0);
+    e.summary(busy);
+    expect(show()).toBe("log");
+  });
+  it.each(["a summary that failed", "a history that never completes"])("falls back to the log on %s", (why) => {
+    const { e, show } = mount();
+    e.state(false, 9);
+    if (why.startsWith("a summary")) { e.history(9); e.summary(undefined); } else { vi.advanceTimersByTime(WAIT_MS); }
+    expect(show()).toBe("log");
+  });
+  it("on a history that never completes, uses the summary it has", () => {
+    const { e, show } = mount();
+    e.state(false, 9);
+    e.summary(over);
+    vi.advanceTimersByTime(WAIT_MS);
+    expect(show()).toBe("outcome");
+  });
+  it("leaves the log open when a run ends under a reader, and shows the outcome above it", () => {
+    const { e, show, opened } = mount();
+    e.state(true, 0);
+    e.running(false);
+    e.summary(over);
+    expect(show()).toBe("both");
+    expect(opened).not.toHaveBeenCalled();
+  });
+  it("hides the outcome and opens the log when a new run starts", () => {
+    const { e, show } = mount();
+    e.state(false, 0);
+    e.summary(over);
+    e.running(true);
+    expect(show()).toBe("log");
+    e.summary(over); // a summary that lags the run
+    expect(show()).toBe("log");
+  });
+  it("opens and folds the log with its button, and opens it for a link", () => {
+    const { e, show, body, opened } = mount();
+    e.state(false, 0);
+    e.summary(over);
+    const b = body.querySelector<HTMLButtonElement>(".log-toggle")!;
+    expect(b.textContent).toBe("Show the whole log");
+    b.click();
+    expect([show(), b.textContent, b.getAttribute("aria-expanded")]).toEqual(["both", "Hide the log", "true"]);
+    b.click();
+    expect(show()).toBe("outcome");
+    expect(opened).toHaveBeenCalledTimes(1);
+    e.openLog();
+    expect(show()).toBe("both");
+    e.openLog();
+    expect(opened).toHaveBeenCalledTimes(2);
+  });
+  it("opens the log for a link that lands before the view is chosen", () => {
+    const { e, show } = mount();
+    e.openLog();
+    e.state(false, 0);
+    e.summary(over);
+    expect(show()).toBe("both");
+  });
+});
```

```diff
# web/test/room.test.ts
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -385,7 +385,7 @@ describe("the room page", () => {
     expect(vi.getTimerCount()).toBe(one);
     app.replaceChildren(); // the page left the app: its timer goes too
     vi.advanceTimersByTime(1000);
-    expect(vi.getTimerCount()).toBe(one - 1);
+    expect(vi.getTimerCount()).toBe(one - 2); // and the wait for its first view
   });
 
   it("styles only the page chrome as a header: a message head is not sticky navy (U1)", () => {
@@ -728,14 +728,66 @@ describe("the room page", () => {
     expect(p.app.querySelector<HTMLElement>("details.session")!.hidden).toBe(true);
   });
 
-  it("shows a skeleton stream until the first frame, then the stream alone", () => {
+  it("shows a skeleton stream until the page knows what to show, at once in a live room", () => {
     const p = page();
     const skeleton = p.app.querySelector<HTMLElement>(".skeleton")!;
     expect(skeleton.hidden).toBe(false);
     expect(skeleton.querySelectorAll(".sk-msg")).toHaveLength(3);
     expect(skeleton.getAttribute("aria-hidden")).toBe("true");
-    p.join(snapshot(), 0);
-    expect(skeleton.hidden).toBe(true);
+    const shows = () => p.app.querySelector<HTMLElement>(".room-body")!.dataset.show;
+    expect(shows()).toBe("wait");
+    p.join(live(), 40);
+    expect(shows()).toBe("log");
+  });
+
+  // An ended room (ended.ts): the outcome and one row per run, the log folded, and every way into the
+  // log opens it.
+  describe("whose run has ended", () => {
+    const flow = { nodes: [{ run: "ikely2yk", persona: "implementer", role: "implementer", round: 1, startedAt: "2026-10-06T10:00:00Z", endedAt: "2026-10-06T10:29:00Z",
+      fromSeq: 1, toSeq: 3, outcome: "failed", tools: { ok: 1, failed: 0 } }] };
+    const body = { apiVersion: "summary/v1", room: "3kq7x2ma", url: "", needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:3", flow,
+      status: { phase: "Escalated", state: "waiting_for_human", reason: "the agent stopped on an error", run: null, budget: null, pr: null, issue: null, lastVerdict: null } };
+    const open = async (phase = "Escalated") => {
+      const p = page((async (u: string) => String(u).endsWith("/summary") ? Response.json({ ...body, status: { ...body.status, phase } }) : new Response("", { status: 404 })) as unknown as typeof fetch);
+      p.join(snapshot(), 3);
+      p.last().recv(agent(1, "message", { kind: "chat", text: "On it" }));
+      p.last().recv(agent(2, "tool_call", { callId: "c1", tool: "terminal", args: { command: "go test" } }));
+      p.last().recv(agent(3, "tool_result", { callId: "c1", status: "ok", output: "ok" }));
+      await vi.advanceTimersByTimeAsync(0);
+      return { ...p, column: p.app.querySelector<HTMLElement>(".room-body")! };
+    };
+    it("opens on its outcome, one row for the run, the log one press away", async () => {
+      const p = await open();
+      expect(p.column.dataset.show).toBe("outcome");
+      expect(p.column.querySelector(".outcome dd")!.textContent).toBe("Stopped before opening a pull request");
+      expect(p.column.querySelectorAll(".run-row")).toHaveLength(1);
+      p.column.querySelector<HTMLButtonElement>(".log-toggle")!.click();
+      expect(p.column.dataset.show).toBe("both");
+    });
+    it("opens the log for n, which has no line to go to, and says nothing of the history it holds", async () => {
+      const p = await open();
+      document.body.replaceChildren(p.app); // the keys answer only for a page in the document
+      document.dispatchEvent(new KeyboardEvent("keydown", { key: "n", bubbles: true }));
+      expect(p.column.dataset.show).toBe("both");
+      const voice = p.app.querySelector(".transcript-live")!;
+      expect(voice.textContent).toBe("");
+      expect(voice.closest(".room-body")).toBeNull(); // outside what folds: opening the log moves no live region
+      expect(p.column.querySelector('[role="log"]')!.getAttribute("aria-live")).toBe("off");
+    });
+    it("opens a run in the run view, and comes back to the folded log", async () => {
+      const p = await open();
+      p.column.querySelector<HTMLButtonElement>(".run-row")!.click();
+      expect(p.column.hasAttribute("data-run")).toBe(true);
+      expect(p.column.querySelector(".run-view")).not.toBeNull();
+      p.column.querySelector<HTMLButtonElement>(".run-view-back")!.click();
+      expect(p.column.hasAttribute("data-run")).toBe(false);
+      expect(p.column.dataset.show).toBe("outcome");
+    });
+    it("shows the log at once when a new run starts", async () => {
+      const p = await open();
+      p.last().recv(event(4, "participant", { principal: "agent:n3wrun22", change: "joined", role: "implementer" }));
+      expect(p.column.dataset.show).toBe("log");
+    });
   });
 
   it("docks the composer at the bottom and disables Send while reconnecting or sealed", () => {
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/ended.test.ts test/room.test.ts`
Expected: FAIL. `Failed to resolve import "../src/ended"`; 6 failed, 84 passed in the other file.

- [ ] **Step 3: Write the code**

```diff
# web/DESIGN.md
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -461,6 +461,19 @@ bottom:
   and the operator's dashboards in one line, each a new tab with no referrer, https only.
 The rail shows whenever any of these has something to say, even with no path drawn.
 
+### Ended room
+- What the column shows is chosen once, when the page has the state, its history and the summary
+  (`ended.ts`, `data-show`). Until then three grey message shapes stand in its place. A live room
+  opens on its log at the first frame.
+- An ended room opens on the **Outcome** card (`outcome.ts`) and one closed row per run
+  (`run-list.ts`), with what people said and decided between them. The log is folded behind "Show the
+  whole log". Ended means no run is on and nothing more comes until a person acts.
+- The Outcome holds the broker's facts only, and leaves out what it does not know. An agent's words
+  stand under "The implementer reports", never under Result. An App that merged reads as Maku.
+- The page never folds a log someone reads: a run that ends puts the Outcome above it. A new run hides
+  the Outcome and shows the log.
+- A run's row opens the run view. A second transcript is never built.
+
 ### Transcript
 At its top a segmented control (`transcript-view.ts`, legend "Transcript view") picks how it
 reads, kept in `localStorage` (`maku.transcript.view`); `e` toggles it when focus is in no text
@@ -501,7 +514,7 @@ field (a radio or a button is not one), the new view announced politely.
 The room page's single keys (`shortcuts.ts`), none with Ctrl, Meta or Alt (Shift is how `?` is
 typed), none while focus is in a text field, a select or an editable element, none inside an open
 dialog. Each control a key works names it in `aria-keyshortcuts`:
-- `n` jumps to now, the Now band's row (`.now-link`); `f` toggles Follow; `e` toggles Narrative and
+- `n` jumps to now, the Now band's row (`.now-link`), or opens an ended room's folded log; `f` toggles Follow; `e` toggles Narrative and
   Activity (`transcript-view.ts`).
 - `[` and `]` move the focus to the previous and next run on the rail's path (`railpane.ts step`),
   never into the run's view; from outside the path the first press lands on the run the transcript
```

```diff
# web/preview/flow-fixtures.ts
--- a/web/preview/flow-fixtures.ts
+++ b/web/preview/flow-fixtures.ts
@@ -8,7 +8,7 @@
 import { ghostsAfter } from "../src/flow";
 import type { Flow, FlowNode, Milestone } from "../src/summary";
 
-export type FlowName = "default" | "finished" | "split" | "part" | "many";
+export type FlowName = "default" | "finished" | "split" | "part" | "many" | "merged" | "stopped" | "norun";
 
 export interface FlowFixture { flow: Flow; phase: string }
 
@@ -62,6 +62,16 @@ export function flowFixture(name: FlowName): FlowFixture {
       const nodes = [scoper, tester, ended(implementer), rev(1), rev(2), rev(3), retry(4), rev(5), retry(6), rev(7)];
       return { phase: "AwaitingHuman", flow: { plan, nodes, ghosts: ["merge"], milestones: milestones.slice(0, 2) } };
     }
+    // The ended rooms (ended.ts), each as a reader meets it: ?merged, ?stopped, ?norun.
+    case "merged":
+      return { phase: "Done", flow: flow([scoper, tester,
+        { ...ended(implementer), tools: { ok: 212, failed: 7 }, microUSD: 2_310_000, handoff: "The list sorts by status again. The comparator read the label, not the state; `rooms-table.ts` now sorts on the state." },
+        { ...reviewer, microUSD: 290_000 }], { milestones }) };
+    case "stopped":
+      return { phase: "Escalated", flow: flow([{ ...ended(implementer), outcome: "failed", tools: { ok: 402, failed: 31 }, microUSD: 2_640_000 }],
+        { milestones: [{ phase: "Escalated", at: "2026-10-04T14:06:00Z", seq: 28 }] }) };
+    case "norun":
+      return { phase: "Closed", flow: { nodes: [] } };
     case "part":
       return { phase: "Implementing", flow: { ...flow([{ ...implementer, edge: undefined }]), plan: ["implementer", "reviewer"], ghosts: ["reviewer"], parent: { room: "m3pq6xzb", issue: 50, index: 2, of: 3 } } };
     default:
@@ -69,8 +79,8 @@ export function flowFixture(name: FlowName): FlowFixture {
   }
 }
 
-// flowName reads the page's query: ?finished, ?split, ?part or ?many, else the default.
+// flowName reads the page's query: the first of the names it holds, else the default.
 export function flowName(params: URLSearchParams): FlowName {
-  for (const n of ["finished", "split", "part", "many"] as const) if (params.has(n)) return n;
+  for (const n of ["finished", "split", "part", "many", "merged", "stopped", "norun"] as const) if (params.has(n)) return n;
   return "default";
 }
```

```diff
# web/preview/full.ts
--- a/web/preview/full.ts
+++ b/web/preview/full.ts
@@ -18,6 +18,9 @@
 //                 add #screenshots to open its gallery, as the link GitHub gets does
 // One rail fixture (flow-fixtures.ts), the first of:
 //   ?finished     every run ended, a reviewer, the milestones to Done
+//   ?merged       merged by a person, with checks and a cost: what an ended room opens on
+//   ?stopped      a run that stopped over its token budget, no pull request
+//   ?norun        closed before any run started
 //   ?split        a scoper whose handoff split into three parts
 //   ?many         a long task: retries and reviewers, a rail taller than the window, the unsandboxed banner above the header
 //   ?part         a part's room, linked back to its parent
@@ -61,7 +64,9 @@ async function run() {
   const running = params.has("running");
   // ?waiting: the run's agents left and the task waits on a maintainer, as a skill change does.
   const waiting = params.has("waiting");
-  if (waiting) {
+  const ended = (["finished", "split", "merged", "stopped", "norun"] as const).find((n) => params.has(n));
+  if (ended === "norun") events.splice(0, events.length, ...events.filter((e) => e.actor.kind === "human").slice(0, 1).map((e) => ({ ...e, seq: 1 })));
+  if (waiting || (ended && ended !== "norun")) {
     const last = events[events.length - 1];
     const agents = [...new Set(events.filter((e) => e.type === "participant" && e.payload?.change === "joined" && String(e.payload?.principal).startsWith("agent:"))
       .map((e) => String(e.payload!.principal)))];
@@ -92,7 +97,15 @@ async function run() {
   const shots = params.has("shots");
   const fx = shots ? { ...fx1, flow: withShots(fx1.flow) } : fx1;
   if (shots) events.push(...shotEvents(events[events.length - 1]));
-  const finished = params.has("finished") || params.has("split");
+  // What the broker holds of a room that ended, beside its phase.
+  const endedStatus: Partial<Summary["status"]> = !ended ? {} : { run: null, next: undefined, evidence: undefined, pr: null, spendFinal: true,
+    ...(ended === "stopped" ? { state: "waiting_for_human", reason: "too little task budget left for a run", reasonCode: "budget-task",
+        budget: { usedTokens: 8_400_000, limitTokens: 3_000_000 }, spend: { usedMicroUSD: 2_640_000, limitMicroUSD: 5_100_000 } }
+      : ended === "norun" ? { state: "stopped", reason: undefined, reasonCode: undefined, budget: null, spend: undefined }
+      : { state: "done", reason: undefined, reasonCode: undefined, spend: { usedMicroUSD: 2_640_000, limitMicroUSD: 5_100_000 },
+          pr: { number: 41, url: "https://github.com/acme/shop/pull/41", mergedBy: "lea" },
+          evidence: { head: "4be19c2f", checks: { round: 1, seconds: 312, steps: [
+            { name: "lint", result: "pass", seconds: 41, ci: "lint" }, { name: "test", result: "pass", seconds: 260, ci: "test" }, { name: "e2e", result: "skip", seconds: 0, ci: "e2e" }] } } }) };
   const phase = params.has("escalated") ? status.phase : fx.phase;
   // The fixture's events are weeks old: the rail's clock starts at the last one (?quiet: five minutes on).
   const loaded = Date.now() - (params.has("quiet") ? 5 * 60_000 : 0);
@@ -116,13 +129,13 @@ async function run() {
     return new Response(JSON.stringify(m ? setupReads[m[1]] : {}), { status: m ? 200 : 404, headers: { "content-type": "application/json" } });
   }) as typeof fetch;
   const page = mountPreviewPage(document.getElementById("app")!, { snap, unsandboxed: params.has("many"), get: read,
-    summary: { ...summary, status: { ...status, phase, task: summary.room, profile, ...(finished ? { run: null } : {}) }, flow: fx.flow,
-      ...(waiting ? { needsYou: [] } : {}),
+    summary: { ...summary, status: { ...status, phase, task: summary.room, profile, ...endedStatus }, flow: fx.flow,
+      ...(waiting || ended ? { needsYou: [] } : {}),
       // A note queued for the next run, so the rail shows its chip (none once the task is over).
-      ...(finished ? {} : { queued: { untrusted: true, items: [{ ref: 26, author: "human:291847362183", text: "Add the dashboard's screenshot to the PR." }] } }) },
+      ...(ended ? {} : { queued: { untrusted: true, items: [{ ref: 26, author: "human:291847362183", text: "Add the dashboard's screenshot to the PR." }] } }) },
     count: events.length, dashboards,
     ...(params.has("needs") || long ? { needs: async () => ({ apiVersion: "needs/v1", items: long ? [LONG_NEED, ...NEED_FIXTURES] : NEED_FIXTURES }) } : {}), now: () => lastAt + Date.now() - loaded,
-    nothingSent: "Offline preview: nothing was sent.", sessionOpen: new URLSearchParams(location.search).has("session"), theme });
+    ...(ended ? { sessionLabel: "Session · you drive · no run" } : {}), nothingSent: "Offline preview: nothing was sent.", sessionOpen: new URLSearchParams(location.search).has("session"), theme });
   if (params.has("briefs")) {
     // The two the factory posts before a run, in their real shape (reconciler/text.go), after the fixture's last seq.
     const last = events[events.length - 1];
```

```diff
# web/preview/page.ts
--- a/web/preview/page.ts
+++ b/web/preview/page.ts
@@ -32,6 +32,7 @@ import { mountRunView, mountScrollIndex } from "../src/runview";
 import { shotFromPayload, type Shot } from "../src/shots";
 import { ensureSkipLink, ensureSkipTo, mountPrimaryNav } from "../src/settingslink";
 import { mountShortcuts } from "../src/shortcuts";
+import { mountEnded } from "../src/ended";
 import { mountStrip } from "../src/strip";
 import type { Summary } from "../src/summary";
 import { mountThemeButton, type ThemeController } from "../src/theme";
@@ -135,14 +136,10 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   forkPanel.after(follow.chip);
   const dock = mountDock(footer, composerEl, () => follow.changed());
   // The Now line takes the reader to its row, as room.ts does.
-  strip.onNowClick((seq) => {
-    runView.leave();
-    const row = main.querySelector<HTMLElement>(`.view-chat [data-seq="${seq}"]`) ?? main.querySelector<HTMLElement>(`[data-seq="${seq}"]`);
-    if (row) focusRow(row);
-  });
+  strip.onNowClick((seq) => showRow(seq));
   // The room's keys, as room.ts mounts them.
   const shortcuts = mountShortcuts({
-    n: () => { const b = header.querySelector<HTMLButtonElement>(".now-link"); b?.click(); return !!b; },
+    n: () => { const b = header.querySelector<HTMLButtonElement>(".now-link"); b?.click(); return !!b || ended.openLog(); },
     f: () => follow.toggle(),
     "[": () => pane.step(-1),
     "]": () => pane.step(1),
@@ -152,14 +149,23 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   // The skip links, as room.ts adds them.
   main.id = "main";
   ensureSkipLink("main");
-  ensureSkipTo("transcript", "Skip to the transcript", () => viewToggle.heading);
+  ensureSkipTo("transcript", "Skip to the transcript", () => { ended.openLog(); return viewToggle.heading; });
   ensureSkipTo("message-box", "Skip to the message box", () => composerEl.querySelector<HTMLTextAreaElement>("textarea:not(:disabled)"));
   // The run view reads the events held here instead of fetching them.
   const log: RoomEvent[] = [];
+  // An ended room opens on its outcome, as room.ts mounts it.
+  const ended = mountEnded(pane.body, viewToggle.el, {
+    select: (run) => { void runView.select(run); }, show: (seq) => showRow(seq), you: () => snap.you.principal, opened: () => follow.hold() });
+  const showRow = (seq: number) => {
+    runView.leave();
+    ended.openLog();
+    const row = main.querySelector<HTMLElement>(`.view-chat [data-seq="${seq}"]`) ?? main.querySelector<HTMLElement>(`.view-raw [data-seq="${seq}"]`);
+    if (row) focusRow(row);
+  };
   const runView = mountRunView(main, {
     load: async (after, limit) => log.filter((e) => e.seq > after).slice(0, limit),
     views: (el) => mountViews(el, (seq) => fork.open(seq), () => snap.you.principal),
-    chosen: (run) => rail.chosen(run),
+    chosen: (run) => { rail.chosen(run); pane.body.toggleAttribute("data-run", run !== undefined); },
     // The gallery reads the screenshots held here, as the broker's list would serve them.
     shots: { room: o.summary.room, load: async (run) => log.filter((e) => e.type === "screenshot")
       .map((e) => shotFromPayload(e.payload)).filter((s): s is Shot => !!s && s.run === run) },
@@ -211,6 +217,8 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       runView.apply(e);
       scrollIndex.refresh();
       state.apply(e);
+      ended.apply(e);
+      if (settled) ended.running(state.running());
       views.counters(`seq ${++applied} · gaps 0 · dups 0`);
     },
     settle() {
@@ -230,6 +238,8 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       settled = true;
       pane.show(summary.flow, summary.status.phase, now(), undefined, summary.queued?.items?.length ?? 0,
         summary.status.policy ? mergeMode(summary.status.policy) : undefined);
+      ended.state(state.running(), 0);
+      ended.summary(summary);
       runView.set(summary.flow?.nodes ?? []);
     },
     setSummary(s) { summary = s; },
@@ -245,6 +255,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       viewToggle.dispose();
       announcer.dispose();
       follow.dispose();
+      ended.dispose();
       dock.dispose();
       shortcuts.dispose();
     },
```

```diff
# web/src/app.css
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1122,6 +1122,42 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .raw-events > summary { cursor: pointer; padding: 4px 0; }
 /* Until the first frame (P9): three message shapes, pulsing where motion is welcome. */
 .skeleton { padding: 8px 16px; display: grid; gap: 12px; max-width: var(--log-w); }
+/* What the room's column shows (ended.ts, data-show); an open run view (data-run) takes main itself. */
+.room-body:not([data-show="wait"]) > .skeleton, .room-body[data-run] > .skeleton,
+.room-body[data-show="wait"]:not([data-run]) > main,
+.room-body:is([data-show="wait"], [data-show="outcome"]):not([data-run]) > :is(.transcript-view, .follow-dock),
+.room-body[data-show="outcome"] > main > :not(.run-view),
+.room-body:is([data-show="wait"], [data-show="log"], [data-run]) > .ended { display: none; }
+.ended { display: grid; gap: 12px; max-width: var(--log-w); padding: 8px 16px 16px; min-width: 0; }
+.ended:focus { outline: none; }
+.outcome { border: 1px solid var(--border); border-radius: var(--radius-md); padding: var(--space-4); background: var(--card); color: var(--card-foreground); }
+.outcome > h2 { margin: 0 0 12px; }
+.outcome > dl { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 8px 24px; margin: 0; }
+.outcome dt { color: var(--muted-foreground); }
+.outcome dd { margin: 0; overflow-wrap: anywhere; max-width: 72ch; }
+.outcome a.need-go { all: unset; cursor: pointer; color: var(--link); text-decoration: underline; }
+.outcome a.need-go:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; }
+.run-list > ol { list-style: none; margin: 0; padding: 0; display: grid; gap: 8px; }
+.run-list-earlier { margin: 0 0 8px; color: var(--muted-foreground); font-size: var(--text-small); }
+.run-row, .run-said { width: 100%; box-sizing: border-box; min-height: var(--hit); text-align: left; font: inherit; cursor: pointer; color: var(--foreground); }
+.run-row {
+  display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; padding: 10px var(--space-4);
+  border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card);
+}
+.run-name { font-weight: 700; }
+.run-row > .rail-chip { margin-left: 0; }
+.run-facts { margin-left: auto; color: var(--muted-foreground); font-size: var(--text-small); font-variant-numeric: tabular-nums; }
+.run-said { border: 0; background: transparent; padding: 6px var(--space-4); overflow-wrap: anywhere; border-radius: var(--radius-md); }
+.run-said-who { font-weight: 700; }
+.run-said-text { display: block; max-height: calc(3 * var(--leading-body)); overflow: hidden; }
+.run-said time { color: var(--muted-foreground); font-size: var(--text-small); }
+.run-row:hover, .run-said:hover { background: var(--muted); }
+.log-toggle { justify-self: start; min-height: var(--hit); }
+@media (max-width: 639.98px) {
+  .outcome > dl { grid-template-columns: minmax(0, 1fr); gap: 2px; }
+  .outcome dd { margin-bottom: 8px; }
+  .run-facts { margin-left: 0; flex-basis: 100%; }
+}
 .sk-msg { height: 56px; border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card); }
 .sk-msg:nth-child(2) { width: 70%; }
 .sk-msg:nth-child(3) { width: 85%; }
```

```diff
# web/src/ended.ts
new file mode 100644
--- /dev/null
+++ b/web/src/ended.ts
@@ -0,0 +1,107 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// What the room's column shows, on body's data-show (app.css hides the rest):
+//   wait     the state, the history or the summary is still on its way: grey shapes, no log
+//   log      the log alone: a live room, one between two runs, or one whose summary failed
+//   outcome  an ended room as it opens: the outcome and one row per run, the log folded
+//   both     the outcome above the log: the reader opened it, or a run ended under them
+// The view is chosen once. After that only the reader folds the log, and only a new run hides the
+// outcome: the page never folds what someone is reading. The log stays in the page, folded, and its
+// own announcing is off (announce.ts), so opening it reads nothing out.
+
+import type { RoomEvent } from "./conn";
+import { el } from "./controls";
+import { isEnded, renderOutcome } from "./outcome";
+import { mountRunList } from "./run-list";
+import type { Summary } from "./summary";
+
+// How long an ended room waits for a history or a summary that does not come.
+export const WAIT_MS = 5000;
+
+export interface Ended {
+  el: HTMLElement; // the outcome and the runs, above the transcript's own head
+  state(running: boolean, throughSeq: number): void; // a state frame
+  history(last: number): void; // the last seq the page holds
+  summary(s: Summary | undefined): void; // undefined: the read failed
+  apply(e: RoomEvent): void;
+  running(on: boolean): void;
+  openLog(): boolean; // a link into the log; false when it was open already
+  dispose(): void;
+}
+
+export function mountEnded(body: HTMLElement, transcript: HTMLElement, o: {
+  select: (run: string) => void; show: (seq: number) => void; you: () => string | undefined;
+  opened: () => void; // the reader, or a link, opened the log
+}): Ended {
+  const root = el("div", { className: "ended" });
+  const outcome = el("section");
+  const list = mountRunList(o);
+  const toggle = el("button", { type: "button", className: "log-toggle" });
+  root.append(outcome, list.el, toggle);
+  root.tabIndex = -1; // the skip link's target while the log is folded
+  transcript.before(root);
+
+  let chosen = false;
+  let log = false; // the log is open
+  let ended = false;
+  let isRunning = false;
+  let through: number | undefined;
+  let last = 0;
+  let sum: Summary | undefined | null = null; // null: no answer yet
+
+  const paint = () => {
+    const now = !chosen ? "wait" : !ended ? "log" : log ? "both" : "outcome";
+    if (body.dataset.show !== now) body.dataset.show = now;
+    toggle.textContent = log ? "Hide the log" : "Show the whole log";
+    toggle.setAttribute("aria-expanded", String(log));
+  };
+  const choose = (late = false) => {
+    if (chosen || through === undefined) return;
+    if (!isRunning && !late && (sum === null || last < through)) return;
+    chosen = true;
+    clearTimeout(timer);
+    ended = !isRunning && !!sum && isEnded(sum);
+    if (!ended) log = true;
+  };
+  const refresh = () => { choose(); paint(); };
+  const timer = setTimeout(() => { choose(true); paint(); }, WAIT_MS);
+  const openLog = () => {
+    if (log) return false;
+    choose(true); // the link does not wait for the history
+    log = true;
+    paint();
+    o.opened();
+    return true;
+  };
+  toggle.onclick = () => {
+    if (openLog()) return;
+    log = false;
+    paint();
+    root.scrollIntoView?.({ block: "nearest" });
+  };
+  paint();
+
+  return {
+    el: root,
+    state(on, throughSeq) { through ??= throughSeq; isRunning = on; refresh(); },
+    history(n) { last = Math.max(last, n); if (!chosen) refresh(); },
+    summary(s) {
+      sum = s ?? sum ?? undefined;
+      if (s) {
+        renderOutcome(outcome, s);
+        list.set(s.flow?.nodes ?? []);
+        if (chosen) ended = !isRunning && isEnded(s);
+      }
+      refresh();
+    },
+    apply(e) { list.apply(e); },
+    running(on) {
+      if (on === isRunning) return;
+      isRunning = on;
+      if (on) { ended = false; if (chosen) log = true; }
+      refresh();
+    },
+    openLog,
+    dispose() { clearTimeout(timer); },
+  };
+}
```

```diff
# web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -35,6 +35,7 @@ import { mountRunSetup } from "./run-setup";
 import { mountRunView, mountScrollIndex } from "./runview";
 import { fetchShots } from "./shots";
 import { mountShortcuts } from "./shortcuts";
+import { mountEnded } from "./ended";
 import { mountStrip } from "./strip";
 import { mountFollowButton } from "./subscription";
 import { mountTeamPanel } from "./team-panel";
@@ -78,7 +79,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   summaryError.hidden = true;
   lead.append(summaryError);
   const setup = mountRunSetup();
-  // Until the first frame, three grey message shapes stand where the stream will be:
+  // Until the page knows what to show (ended.ts), three grey message shapes stand where it will be:
   // an empty page reads as broken (P9).
   const skeleton = document.createElement("div");
   skeleton.className = "skeleton";
@@ -199,6 +200,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // The transcript is a log named by its heading; its voice says new prose and messages only.
   viewToggle.heading.id = "transcript"; // the page's one: the skip link's target
   const announcer = transcriptLog(chatView, viewToggle.heading);
+  app.append(announcer.el); // beside the page's regions: a folded log hides the heading, never the voice
   // Follow the tail: its toggle beside the view's, its "N new below" chip at the foot of the
   // transcript's column: the body's, not main's, so it stays in view above the transcript too.
   const follow = mountFollow(chatView);
@@ -207,7 +209,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   const dock = mountDock(footer, composerEl, () => follow.changed());
   // The room's keys (shortcuts.ts); e is the view toggle's own. Each answers whether it acted.
   const shortcuts = mountShortcuts({
-    n: () => { const now = header.querySelector<HTMLButtonElement>(".now-link"); now?.click(); return !!now; },
+    n: () => { const now = header.querySelector<HTMLButtonElement>(".now-link"); now?.click(); return !!now || ended.openLog(); },
     f: () => follow.toggle(),
     "[": () => pane.step(-1),
     "]": () => pane.step(1),
@@ -220,15 +222,34 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   }, { active: () => header.isConnected });
   viewToggle.el.append(shortcuts.button);
   // Past the skip to main: the transcript's heading and the message box, each one Tab from the top.
-  ensureSkipTo(viewToggle.heading.id, "Skip to the transcript", () => viewToggle.heading);
+  ensureSkipTo(viewToggle.heading.id, "Skip to the transcript", () => { ended.openLog(); return viewToggle.heading; });
   const toNeeds = () => { needsPanel.scrollIntoView?.({ block: "start" }); needsPanel.tabIndex = -1; return needsPanel; };
   const skipToNeeds = ensureSkipTo("needs-title", "Skip to what needs you", toNeeds, "main");
   skipToNeeds.hidden = true; // until a card is there: refreshStrip
   ensureSkipTo("message-box", "Skip to the message box", () => composerEl.querySelector<HTMLTextAreaElement>("textarea:not(:disabled)"));
+  // What an ended room opens on (ended.ts): its outcome and its runs, the log folded.
+  const ended = mountEnded(roomBody, viewToggle.el, {
+    select: (run) => { void runView.select(run); },
+    show: (seq) => showRow(seq),
+    you: () => snap?.you.principal,
+    opened: () => follow.hold(), // the reader opened it to read: it does not start at the bottom
+  });
+  // Main is the transcript: folded, it holds nothing, and the skip link goes to the outcome instead.
+  main.tabIndex = -1;
+  ensureSkipTo("main", "Skip to main content", () => (roomBody.dataset.show === "outcome" && !roomBody.hasAttribute("data-run") ? ended.el : main));
+  // showRow takes the reader to an event: the chat's row, else the raw log's (the chat folds a result
+  // into its call's row, which carries the call's seq). A row gone at the cap finds nothing. A run
+  // view and the folded log hide these rows, so the one closes and the other opens first.
+  const showRow = (seq: number) => {
+    runView.leave();
+    ended.openLog();
+    const row = main.querySelector<HTMLElement>(`.view-chat [data-seq="${seq}"]`) ?? main.querySelector<HTMLElement>(`.view-raw [data-seq="${seq}"]`);
+    if (row) focusRow(row);
+  };
   const runView = mountRunView(main, {
     load: (after, limit) => fetchEvents(id, after, limit, o.get),
     views: (el) => mountViews(el, (seq) => fork.open(seq), () => snap?.you.principal),
-    chosen: (run) => rail.chosen(run),
+    chosen: (run) => { rail.chosen(run); roomBody.toggleAttribute("data-run", run !== undefined); },
     shots: { room: id, load: async (run) => (await fetchShots(id, o.get)).filter((s) => s.run === run) },
   });
   const scrollIndex = mountScrollIndex(main.querySelector<HTMLElement>(".view-chat")!,
@@ -247,7 +268,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     });
   }
   const pin = mountPin(header, strip.pinSlot, () => state.running());
-  const needsPanelView = mountNeeds(needsPanel, sender, state, () => snap?.you, { rowFor: views.rowFor, reveal: () => runView.leave() }, () => snap?.fourEyes,
+  const needsPanelView = mountNeeds(needsPanel, sender, state, () => snap?.you, { rowFor: views.rowFor, reveal: () => { runView.leave(); ended.openLog(); } }, () => snap?.fourEyes,
     // The panel's list is this room's from the route the CLI and the tools read (CD21), through the
     // page's own fetch so a test drives it as it drives the summary.
     { needs: () => fetchNeeds(id, undefined, o.get), roomActs: roomActsPromise ? () => roomActsPromise : o.roomActs,
@@ -372,21 +393,13 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   void o.dashboards?.().then((d) => { dashboards = d; refreshStrip(); }).catch(() => { /* no links */ });
   // The pill takes the reader, and the keyboard focus, to the panel.
   strip.onNeedsClick(() => { toNeeds().focus({ preventScroll: true }); });
-  // The Now line's row: the chat's, else the raw log's (the chat folds a result into its
-  // call's row, which carries the call's seq). A row gone at the cap finds nothing. The
-  // row opens, and so does every fold or raw log around it; the focus moves to it. A run view
-  // hides these rows, so it closes first.
   strip.onApprovalsClick(() => needsPanelView.focusFirst());
-  strip.onNowClick((seq) => {
-    runView.leave();
-    const row = main.querySelector<HTMLElement>(`.view-chat [data-seq="${seq}"]`) ?? main.querySelector<HTMLElement>(`[data-seq="${seq}"]`);
-    if (row) focusRow(row);
-  });
+  strip.onNowClick(showRow);
   // The strip's ages (the Now line's, the run's) move with the clock: one timer per
   // mounted page, rewriting them in place every second. It stops with the page, and on
   // its own once the page has left app (a re-mount or the "no such room" page replaced it).
   const ticker = setInterval(() => {
-    if (!app.contains(header)) { clearInterval(ticker); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); pin.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); dock.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
+    if (!app.contains(header)) { clearInterval(ticker); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); pin.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); dock.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); ended.dispose(); }
     else { needsPanelView.refresh(); refreshStrip(); rail.tick(Date.now()); }
   }, 1000);
   // The summary loads on mount, then at most once a second while events it folds arrive
@@ -446,6 +459,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
         coordination.set(sum.flow?.coordination, sum.coordination);
         const runActive = sum.status.state === "running" || (sum.status.run != null && !sum.status.run.endedAt);
         roomCapabilities.setFindings(sum.capabilities, runActive);
+        ended.summary(sum);
         runView.set(sum.flow?.nodes ?? []);
         shown = key;
       }
@@ -454,6 +468,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       if (stopped || n < rendered) return;
       summaryError.textContent = e instanceof Error ? e.message : String(e);
       summaryError.hidden = lead.hidden = false;
+      ended.summary(undefined);
     });
   };
   const scheduleSummary = () => { refreshTimer ??= setTimeout(loadSummary, 1000); };
@@ -545,7 +560,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       stopControl.refresh();
       showSession();
       refreshCapabilities(true);
-      skeleton.hidden = true;
+      ended.state(state.running(), throughSeq);
       land();
     },
     onEvent: (e) => {
@@ -586,7 +601,8 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       stopControl.refresh();
       showSession();
       refreshCapabilities(false);
-      skeleton.hidden = true;
+      ended.apply(e);
+      ended.running(state.running());
       land();
       // A membership change naming you: the page projects none (R10). The reconnect's
       // state frame re-resolves you, and the broker re-checks every act anyway.
@@ -643,6 +659,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       follow.dispose();
       shortcuts.dispose();
       roomCapabilities.dispose();
+      ended.dispose();
       const back = document.createElement("a");
       back.href = "/";
       back.textContent = "See the rooms you can read";
@@ -653,6 +670,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     }).catch(() => {}),
     onCounters: (c) => {
       events = c.last;
+      ended.history(c.last);
       views.counters(`seq ${c.last} · gaps ${c.gaps} · dups ${c.duplicates}`);
       showStatus();
     },
```

```diff
# website/content/docs/use/interfaces/room-page.md
--- a/website/content/docs/use/interfaces/room-page.md
+++ b/website/content/docs/use/interfaces/room-page.md
@@ -46,6 +46,15 @@ One card per thing waiting for you, deadlines first. Most cards act in place:
 | **Mention** | Open the **Team** tab where a teammate `@mentioned` you (opening the tab marks mentions read) |
 | **Merge** or **review** | Follow the link to GitHub: merges and reviews happen there ([Merging]({{< relref "/docs/use/workflow/merging.md" >}})) |
 
+## A room whose run has ended {#ended}
+
+The page opens on the **Outcome**: the result, the pull request, its checks, the cost, and why it
+stopped. A merge names who made it. What the agent says of its own work is labelled as its report.
+
+Below it, each run is one row with its role, duration, tool calls, failures, verdict and cost. Press a
+row to read that run. Your team's messages and decisions sit between the rows. **Show the whole log**
+opens the transcript. A room with a run on, or between two runs, opens on the transcript.
+
 ## The transcript {#transcript}
 
 The transcript is the log of record. A control at its top picks how it reads, and is remembered:
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/ended.test.ts test/room.test.ts && npx tsc --noEmit`
Expected: PASS. 100 passed.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/preview/flow-fixtures.ts web/preview/full.ts web/preview/page.ts web/src/app.css web/src/ended.ts web/src/room.ts web/test/ended.test.ts web/test/room.test.ts website/content/docs/use/interfaces/room-page.md internal/humanapi/ui/dist
git commit -m "feat(web): open an ended room on its outcome, the log one press away"
```

## Pull request 4: reading the log

### Task 11: Back leaves a run, and a reload keeps the place

M17. Opening a run pushes a history entry. The last row read is kept per room in `sessionStorage`, for a reload and for Back from another page only: a fresh visit still opens on the outcome. Follow goes off when a row is put back: in a live room it would pull the page away from it.

**Files:**
- Modify: `web/DESIGN.md`
- Modify: `web/preview/page.ts`
- Modify: `web/src/ended.ts`
- Create: `web/src/place.ts`
- Modify: `web/src/room.ts`
- Modify: `web/src/runview.ts`
- Modify: `web/test/ended.test.ts`
- Modify: `web/test/fakes.ts`
- Create: `web/test/place.test.ts`
- Modify: `web/test/room.test.ts`
- Modify: `web/test/runview.test.ts`

**Interfaces:**
- Consumes: `Ended` (Task 10)
- Produces: `place.ts` `mountPlace(room, o): Place`, `reloaded(): boolean`; `RunView` gains `leave()` and `dispose()`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/ended.test.ts
--- a/web/test/ended.test.ts
+++ b/web/test/ended.test.ts
@@ -16,9 +16,9 @@ const mount = () => {
   const head = document.createElement("div");
   body.append(head, main);
   document.body.replaceChildren(body);
-  const opened = vi.fn();
-  const e = mountEnded(body, head, { select: () => {}, show: () => {}, you: () => undefined, opened });
-  return { e, body, main, opened, show: () => body.dataset.show };
+  const opened = vi.fn(), chosen = vi.fn();
+  const e = mountEnded(body, head, { select: () => {}, show: () => {}, you: () => undefined, opened, chosen });
+  return { e, body, main, opened, chosen, show: () => body.dataset.show };
 };
 
 describe("what an opened room shows", () => {
@@ -39,6 +39,15 @@ describe("what an opened room shows", () => {
     expect(body.querySelectorAll(".run-row")).toHaveLength(1);
     expect(body.querySelector(".log-toggle")!.getAttribute("aria-expanded")).toBe("false");
   });
+  it("says once that the view is chosen", async () => {
+    const { e, chosen } = mount();
+    await Promise.resolve();
+    expect(chosen).not.toHaveBeenCalled();
+    e.state(true, 5);
+    e.summary(busy);
+    await Promise.resolve();
+    expect(chosen).toHaveBeenCalledTimes(1);
+  });
   it("opens a live room on its log at the first state frame", () => {
     const { e, show } = mount();
     e.state(true, 500);
```

```diff
# web/test/fakes.ts
--- a/web/test/fakes.ts
+++ b/web/test/fakes.ts
@@ -1,3 +1,4 @@
+import { vi } from "vitest";
 import type { SocketLike } from "../src/conn";
 
 // A WebSocket the test drives: open, recv a frame, or drop as the broker would.
@@ -19,3 +20,11 @@ export class FakeSocket implements SocketLike {
     this.onclose?.({ code, reason });
   }
 }
+
+// popped runs go, which moves through the history, and waits for the browser's popstate.
+export async function popped(go: () => void): Promise<void> {
+  const done = new Promise<void>((ok) => addEventListener("popstate", () => ok(), { once: true }));
+  go();
+  if (vi.isFakeTimers()) await vi.advanceTimersByTimeAsync(1); // jsdom moves on a timer
+  await done;
+}
```

```diff
# web/test/place.test.ts
new file mode 100644
--- /dev/null
+++ b/web/test/place.test.ts
@@ -0,0 +1,75 @@
+// SPDX-License-Identifier: Apache-2.0
+// @vitest-environment jsdom
+import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import { mountPlace } from "../src/place";
+
+// A column of rows 100 px tall, scrolled by y: jsdom lays nothing out.
+let y = 0;
+Object.defineProperty(window, "scrollY", { configurable: true, get: () => y });
+const column = (seqs: number[], shown = true) => {
+  const root = document.createElement("div");
+  seqs.forEach((s, n) => {
+    const row = root.appendChild(document.createElement("div"));
+    row.dataset.seq = String(s);
+    row.getBoundingClientRect = () => ({ top: n * 100 - y, bottom: n * 100 + 100 - y, height: shown ? 100 : 0 }) as DOMRect;
+  });
+  document.body.replaceChildren(root);
+  return root;
+};
+const by = vi.fn((d: number) => { y += d; });
+const mount = (root: HTMLElement, again: boolean, o: { log?: boolean; tail?: boolean; link?: boolean; openLog?: () => void } = {}) =>
+  mountPlace("3kq7x2ma", { root: () => root, top: () => 0, log: () => o.log ?? true, atTail: () => o.tail ?? false,
+    openLog: o.openLog ?? (() => {}), again: () => again, linked: () => o.link ?? false, scrollBy: by });
+const saveAt = (at: number, o = {}) => { y = at; const p = mount(column([1, 2, 3, 4]), false, o); dispatchEvent(new Event("pagehide")); p.dispose(); y = 0; };
+
+describe("the last row read", () => {
+  beforeEach(() => { vi.useFakeTimers(); y = 0; by.mockClear(); sessionStorage.clear(); });
+  afterEach(() => vi.useRealTimers());
+
+  it("comes back on a reload, to the pixel, once its row is there", () => {
+    saveAt(230); // row 3, 30 px into it
+    const root = column([1, 2]);
+    const p = mount(root, true);
+    p.ready();
+    vi.advanceTimersByTime(300);
+    expect(by).not.toHaveBeenCalled();
+    root.append(...column([1, 2, 3, 4]).children);
+    document.body.replaceChildren(root);
+    vi.advanceTimersByTime(300);
+    expect(by).toHaveBeenCalledTimes(1);
+    expect(y).toBe(230);
+    vi.advanceTimersByTime(5000);
+    expect(by).toHaveBeenCalledTimes(1);
+    p.dispose();
+  });
+  it("opens the log it was read in", () => {
+    saveAt(230);
+    const openLog = vi.fn();
+    mount(column([1, 2, 3, 4]), true, { openLog }).ready();
+    expect(openLog).toHaveBeenCalledTimes(1);
+  });
+  it.each<[string, () => void, boolean, object]>([
+    ["the page is opened afresh", () => saveAt(230), false, {}],
+    ["the URL names something to land on", () => saveAt(230), true, { link: true }],
+    ["the reader was at the tail", () => saveAt(230, { tail: true }), true, {}],
+    ["the reader was at the top", () => saveAt(0), true, {}],
+    ["the log was folded", () => saveAt(230, { log: false }), true, {}],
+  ])("does nothing when %s", (_, save, again, o) => {
+    save();
+    const openLog = vi.fn();
+    mount(column([1, 2, 3, 4]), again, { ...o, openLog }).ready();
+    vi.advanceTimersByTime(5000);
+    expect(by).not.toHaveBeenCalled();
+    expect(openLog).not.toHaveBeenCalled();
+  });
+  it("gives up when the reader scrolls first, or the row never comes", () => {
+    saveAt(230);
+    const p = mount(column([1, 2]), true);
+    p.ready();
+    dispatchEvent(new Event("wheel"));
+    column([1, 2, 3, 4]);
+    vi.advanceTimersByTime(6000);
+    expect(by).not.toHaveBeenCalled();
+    p.dispose();
+  });
+});
```

```diff
# web/test/room.test.ts
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -5,7 +5,7 @@ import type { Snapshot } from "../src/conn";
 import type { NeedsPage } from "../src/api";
 import type { Dashboard } from "../src/dashboards";
 import { mountRoom } from "../src/room";
-import { FakeSocket } from "./fakes";
+import { FakeSocket, popped } from "./fakes";
 
 const theme = { mode: "light" as const, cycle: () => "light" as const };
 
@@ -739,6 +739,17 @@ describe("the room page", () => {
     p.join(live(), 40);
     expect(shows()).toBe("log");
   });
+  // Follow is on while a run is: it would pull the page from the row a reload puts back (place.ts).
+  it("puts Follow off when a reload returns a live room's reader to a row", async () => {
+    sessionStorage.setItem("maku.place.3kq7x2ma", JSON.stringify({ seq: 2, into: 0 }));
+    const nav = vi.spyOn(performance, "getEntriesByType").mockReturnValue([{ type: "reload" }] as unknown as PerformanceEntryList);
+    try {
+      const p = page();
+      p.join(live(), 40);
+      await vi.advanceTimersByTimeAsync(0);
+      expect(p.app.querySelector(".follow-toggle")!.getAttribute("aria-pressed")).toBe("false");
+    } finally { nav.mockRestore(); sessionStorage.clear(); }
+  });
 
   // An ended room (ended.ts): the outcome and one row per run, the log folded, and every way into the
   // log opens it.
@@ -779,7 +790,7 @@ describe("the room page", () => {
       p.column.querySelector<HTMLButtonElement>(".run-row")!.click();
       expect(p.column.hasAttribute("data-run")).toBe(true);
       expect(p.column.querySelector(".run-view")).not.toBeNull();
-      p.column.querySelector<HTMLButtonElement>(".run-view-back")!.click();
+      await popped(() => p.column.querySelector<HTMLButtonElement>(".run-view-back")!.click());
       expect(p.column.hasAttribute("data-run")).toBe(false);
       expect(p.column.dataset.show).toBe("outcome");
     });
@@ -1227,8 +1238,7 @@ describe("the room page", () => {
       it("with no run view open, a call link leaves the page's hash alone", async () => {
         const { p } = await open();
         try {
-          p.app.querySelector<HTMLElement>(".run-view-back")!.click();
-          await vi.advanceTimersByTimeAsync(0);
+          await popped(() => p.app.querySelector<HTMLElement>(".run-view-back")!.click());
           history.replaceState(null, "", "/#ap1");
           p.app.querySelector<HTMLElement>("a.approval-call")!.click();
           expect(location.hash).toBe("#ap1");
```

```diff
# web/test/runview.test.ts
--- a/web/test/runview.test.ts
+++ b/web/test/runview.test.ts
@@ -3,6 +3,7 @@ import type { RoomEvent } from "../src/conn";
 import { mountViews } from "../src/roomview";
 import { maxRunEvents, mountRunView, mountScrollIndex, nodeAt } from "../src/runview";
 import type { FlowNode } from "../src/summary";
+import { popped } from "./fakes";
 
 const node = (run: string, fromSeq: number, toSeq: number): FlowNode => ({ run, persona: "implementer", role: "implementer",
   round: 1, fromSeq, toSeq, tools: { ok: 0, failed: 0 } });
@@ -63,7 +64,7 @@ describe("the run view", () => {
     const { main, rv, chosen } = setup();
     rv.set([node("r-1", 100, 130)]);
     await rv.select("r-1");
-    main.querySelector<HTMLElement>(".run-view-back")!.click();
+    await popped(() => main.querySelector<HTMLElement>(".run-view-back")!.click());
     expect(main.querySelector("div.run-view")).toBeNull();
     expect(main.querySelector<HTMLElement>(".view-chat")!.hidden).toBe(false);
     expect(main.querySelector<HTMLElement>("details.raw-events")!.hidden).toBe(false);
@@ -183,6 +184,44 @@ describe("bringing the run view into sight", () => {
     cleanup();
   });
 
+  // Back returns to the room: the first run opened adds one entry, another run replaces it.
+  it("opening a run adds one history entry, and Back closes it", async () => {
+    const { main, rv, chosen } = setup();
+    rv.set([node("r-1", 1, 9), node("r-2", 10, 19)]);
+    const before = history.length;
+    await rv.select("r-1");
+    expect(history.length).toBe(before + 1);
+    await rv.select("r-2");
+    expect(history.length).toBe(before + 1);
+    expect(location.hash).toBe("#run=r-2");
+    await popped(() => history.back());
+    expect(location.hash).toBe("");
+    expect(main.querySelector(".run-view")).toBeNull();
+    expect(chosen).toHaveBeenLastCalledWith(undefined);
+    rv.dispose();
+  });
+  it("Forward opens the run again, and All runs goes back rather than on", async () => {
+    const { main, rv } = setup();
+    rv.set([node("r-1", 1, 9)]);
+    await rv.select("r-1");
+    await popped(() => main.querySelector<HTMLButtonElement>(".run-view-back")!.click());
+    expect(main.querySelector(".run-view")).toBeNull();
+    await popped(() => history.forward());
+    expect(main.querySelector(".run-view-title")!.textContent).toContain("r-1");
+    rv.dispose();
+    history.replaceState(null, "", "/");
+  });
+  it("a link's own hash is not a run: it closes the one open and stays in the URL", async () => {
+    const { main, rv } = setup();
+    rv.set([node("r-1", 1, 9)]);
+    await rv.select("r-1");
+    history.pushState(null, "", "/#approval-x");
+    dispatchEvent(new PopStateEvent("popstate"));
+    expect(main.querySelector(".run-view")).toBeNull();
+    expect(location.hash).toBe("#approval-x");
+    rv.dispose();
+  });
+
   it("a run restored from the hash is brought into sight too", async () => {
     motion(false);
     history.replaceState(null, "", "/#run=r-1");
@@ -199,11 +238,30 @@ describe("bringing the run view into sight", () => {
     const { main, rv, scrollBy, cleanup } = onPage();
     rv.set([node("r-1", 100, 130)]);
     await rv.select("r-1");
-    main.querySelector<HTMLElement>(".run-view-back")!.click();
+    await popped(() => main.querySelector<HTMLElement>(".run-view-back")!.click());
     expect(scrollBy).toHaveBeenCalledTimes(1);
     cleanup();
   });
 
+  it("Back puts the reader where they opened the run, the focus on what opened it", async () => {
+    motion(false);
+    const { main, rv, cleanup } = onPage();
+    const row = document.body.appendChild(document.createElement("button"));
+    const scrollTo = vi.spyOn(window, "scrollTo").mockImplementation(() => {});
+    vi.stubGlobal("scrollY", 640);
+    rv.set([node("r-1", 100, 130)]);
+    row.focus();
+    await rv.select("r-1");
+    vi.stubGlobal("scrollY", 120);
+    await popped(() => main.querySelector<HTMLElement>(".run-view-back")!.click());
+    expect(scrollTo).toHaveBeenCalledWith(0, 640);
+    expect(document.activeElement).toBe(row);
+    scrollTo.mockRestore();
+    vi.unstubAllGlobals();
+    row.remove();
+    cleanup();
+  });
+
   it("opening for the screenshots leaves the scroll to the gallery", async () => {
     motion(false);
     const { rv, scrollBy, cleanup } = onPage();
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/ended.test.ts test/place.test.ts test/room.test.ts test/runview.test.ts`
Expected: FAIL. `Failed to resolve import "../src/place"`; 10 failed, 119 passed in the other files.

- [ ] **Step 3: Write the code**

```diff
# web/DESIGN.md
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -473,6 +473,9 @@ The rail shows whenever any of these has something to say, even with no path dra
 - The page never folds a log someone reads: a run that ends puts the Outcome above it. A new run hides
   the Outcome and shows the log.
 - A run's row opens the run view. A second transcript is never built.
+- A run opened over the room adds one history entry, so Back returns to the room, where the reader
+  stood. A reload, or Back from another page, returns to the row last read (`place.ts`, kept in the
+  tab). A link that names a place in the room wins over it.
 
 ### Transcript
 At its top a segmented control (`transcript-view.ts`, legend "Transcript view") picks how it
```

```diff
# web/preview/page.ts
--- a/web/preview/page.ts
+++ b/web/preview/page.ts
@@ -33,6 +33,7 @@ import { shotFromPayload, type Shot } from "../src/shots";
 import { ensureSkipLink, ensureSkipTo, mountPrimaryNav } from "../src/settingslink";
 import { mountShortcuts } from "../src/shortcuts";
 import { mountEnded } from "../src/ended";
+import { mountPlace } from "../src/place";
 import { mountStrip } from "../src/strip";
 import type { Summary } from "../src/summary";
 import { mountThemeButton, type ThemeController } from "../src/theme";
@@ -155,13 +156,19 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   const log: RoomEvent[] = [];
   // An ended room opens on its outcome, as room.ts mounts it.
   const ended = mountEnded(pane.body, viewToggle.el, {
-    select: (run) => { void runView.select(run); }, show: (seq) => showRow(seq), you: () => snap.you.principal, opened: () => follow.hold() });
+    select: (run) => { void runView.select(run); }, show: (seq) => showRow(seq), you: () => snap.you.principal, opened: () => follow.hold(), chosen: () => place.ready() });
   const showRow = (seq: number) => {
     runView.leave();
     ended.openLog();
     const row = main.querySelector<HTMLElement>(`.view-chat [data-seq="${seq}"]`) ?? main.querySelector<HTMLElement>(`.view-raw [data-seq="${seq}"]`);
     if (row) focusRow(row);
   };
+  // The row last read, as room.ts keeps it.
+  if ("scrollRestoration" in history) history.scrollRestoration = "manual";
+  const inRun = () => location.hash.startsWith("#run=");
+  const place = mountPlace(o.summary.room, { root: () => main.querySelector(".run-view") ?? main,
+    log: () => pane.body.dataset.show !== "outcome" || inRun(), atTail: () => follow.on() && !inRun(), openLog: () => { if (!inRun()) ended.openLog(); follow.hold(); },
+    linked: () => location.hash.length > 1 && !inRun() });
   const runView = mountRunView(main, {
     load: async (after, limit) => log.filter((e) => e.seq > after).slice(0, limit),
     views: (el) => mountViews(el, (seq) => fork.open(seq), () => snap.you.principal),
@@ -256,6 +263,8 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       announcer.dispose();
       follow.dispose();
       ended.dispose();
+      runView.dispose();
+      place.dispose();
       dock.dispose();
       shortcuts.dispose();
     },
```

```diff
# web/src/ended.ts
--- a/web/src/ended.ts
+++ b/web/src/ended.ts
@@ -32,6 +32,7 @@ export interface Ended {
 export function mountEnded(body: HTMLElement, transcript: HTMLElement, o: {
   select: (run: string) => void; show: (seq: number) => void; you: () => string | undefined;
   opened: () => void; // the reader, or a link, opened the log
+  chosen?: () => void; // the view is chosen: the column shows what it will show
 }): Ended {
   const root = el("div", { className: "ended" });
   const outcome = el("section");
@@ -62,6 +63,7 @@ export function mountEnded(body: HTMLElement, transcript: HTMLElement, o: {
     clearTimeout(timer);
     ended = !isRunning && !!sum && isEnded(sum);
     if (!ended) log = true;
+    queueMicrotask(() => o.chosen?.()); // once painted
   };
   const refresh = () => { choose(); paint(); };
   const timer = setTimeout(() => { choose(true); paint(); }, WAIT_MS);
```

```diff
# web/src/place.ts
new file mode 100644
--- /dev/null
+++ b/web/src/place.ts
@@ -0,0 +1,80 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Where the reader was in a room's log: a reload, or Back from another page, puts them on the same
+// row. Kept in this tab only (sessionStorage), by row and not by pixel: the log is longer by then.
+// A room opened afresh, or by a link that names a place in it, starts where ended.ts says.
+
+export interface Place {
+  ready(): void; // the view is chosen: a kept row may be looked for
+  dispose(): void;
+}
+
+// viewTop is where reading starts: under what stays at the top of the screen (pinned.ts).
+const viewTop = () => parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--header-h")) || 0;
+
+const TRY_MS = 100;
+const GIVE_UP_MS = 5000; // the history and a run's own log come in pages
+
+interface Kept { seq: number; into: number }
+
+const key = (room: string) => `maku.place.${room}`;
+
+// reloaded is whether the browser came back to this page rather than opened it.
+export function reloaded(): boolean {
+  const nav = performance.getEntriesByType?.("navigation")[0] as PerformanceNavigationTiming | undefined;
+  return nav?.type === "reload" || nav?.type === "back_forward";
+}
+
+export function mountPlace(room: string, o: {
+  root: () => ParentNode; // the rows on show: the log's, or an open run's
+  log: () => boolean; // rows are on show
+  atTail: () => boolean; // following: a reload follows again
+  openLog: () => void; // a row is about to be put back: the log opens, and Follow lets the page stand there
+  again?: () => boolean;
+  linked: () => boolean; // the URL names something to land on
+  top?: () => number; // the view's upper edge, for a test
+  scrollBy?: (dy: number) => void;
+}): Place {
+  const top = o.top ?? viewTop;
+  const scrollBy = o.scrollBy ?? ((dy: number) => window.scrollBy(0, dy));
+  const rows = () => [...o.root().querySelectorAll<HTMLElement>("[data-seq]")].map((row) => ({ row, at: row.getBoundingClientRect() })).filter((r) => r.at.height > 0);
+  const save = () => {
+    const edge = top();
+    const all = o.log() && !o.atTail() ? rows() : [];
+    const first = all.find((r) => r.at.bottom > edge);
+    try {
+      // At the page's top there is no place to keep: it starts there anyway.
+      if (!first || scrollY === 0) sessionStorage.removeItem(key(room));
+      else sessionStorage.setItem(key(room), JSON.stringify({ seq: Number(first.row.dataset.seq), into: Math.round(edge - first.at.top) } satisfies Kept));
+    } catch { /* the place is not kept */ }
+  };
+  let timer: ReturnType<typeof setInterval> | undefined;
+  const stop = () => { clearInterval(timer); timer = undefined; };
+  const theirs = ["wheel", "touchmove", "keydown", "pointerdown"] as const; // the reader moved first
+  addEventListener("pagehide", save);
+  for (const t of theirs) addEventListener(t, stop, { passive: true });
+  return {
+    ready() {
+      if (!(o.again ?? reloaded)() || o.linked()) return;
+      let kept: Kept | undefined;
+      try { kept = JSON.parse(sessionStorage.getItem(key(room)) ?? "null") ?? undefined; } catch { /* unreadable: none */ }
+      if (!kept || !Number.isFinite(kept.seq) || !Number.isFinite(kept.into)) return;
+      const { seq, into } = kept;
+      o.openLog();
+      let left = GIVE_UP_MS / TRY_MS;
+      const look = () => {
+        const r = rows().find((x) => Number(x.row.dataset.seq) === seq);
+        if (!r) { if (--left <= 0) stop(); return; }
+        stop();
+        scrollBy(r.at.top - top() + into);
+      };
+      timer = setInterval(look, TRY_MS);
+      look();
+    },
+    dispose() {
+      stop();
+      removeEventListener("pagehide", save);
+      for (const t of theirs) removeEventListener(t, stop);
+    },
+  };
+}
```

```diff
# web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -36,6 +36,7 @@ import { mountRunView, mountScrollIndex } from "./runview";
 import { fetchShots } from "./shots";
 import { mountShortcuts } from "./shortcuts";
 import { mountEnded } from "./ended";
+import { mountPlace } from "./place";
 import { mountStrip } from "./strip";
 import { mountFollowButton } from "./subscription";
 import { mountTeamPanel } from "./team-panel";
@@ -233,6 +234,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     show: (seq) => showRow(seq),
     you: () => snap?.you.principal,
     opened: () => follow.hold(), // the reader opened it to read: it does not start at the bottom
+    chosen: () => place.ready(),
   });
   // Main is the transcript: folded, it holds nothing, and the skip link goes to the outcome instead.
   main.tabIndex = -1;
@@ -246,6 +248,17 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     const row = main.querySelector<HTMLElement>(`.view-chat [data-seq="${seq}"]`) ?? main.querySelector<HTMLElement>(`.view-raw [data-seq="${seq}"]`);
     if (row) focusRow(row);
   };
+  // A reload, or Back from another page, returns to the row last read: the page's, not the browser's,
+  // which would scroll before the log is there.
+  if ("scrollRestoration" in history) history.scrollRestoration = "manual";
+  const inRun = () => location.hash.startsWith("#run=");
+  const place = mountPlace(id, {
+    root: () => main.querySelector(".run-view") ?? main,
+    log: () => roomBody.dataset.show !== "outcome" || inRun(),
+    atTail: () => follow.on() && !inRun(),
+    openLog: () => { if (!inRun()) ended.openLog(); follow.hold(); },
+    linked: () => location.hash.length > 1 && !inRun(),
+  });
   const runView = mountRunView(main, {
     load: (after, limit) => fetchEvents(id, after, limit, o.get),
     views: (el) => mountViews(el, (seq) => fork.open(seq), () => snap?.you.principal),
@@ -399,7 +412,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // mounted page, rewriting them in place every second. It stops with the page, and on
   // its own once the page has left app (a re-mount or the "no such room" page replaced it).
   const ticker = setInterval(() => {
-    if (!app.contains(header)) { clearInterval(ticker); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); pin.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); dock.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); ended.dispose(); }
+    if (!app.contains(header)) { clearInterval(ticker); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); pin.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); dock.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); ended.dispose(); place.dispose(); runView.dispose(); }
     else { needsPanelView.refresh(); refreshStrip(); rail.tick(Date.now()); }
   }, 1000);
   // The summary loads on mount, then at most once a second while events it folds arrive
@@ -660,6 +673,8 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       shortcuts.dispose();
       roomCapabilities.dispose();
       ended.dispose();
+      place.dispose();
+      runView.dispose();
       const back = document.createElement("a");
       back.href = "/";
       back.textContent = "See the rooms you can read";
```

```diff
# web/src/runview.ts
--- a/web/src/runview.ts
+++ b/web/src/runview.ts
@@ -22,7 +22,14 @@ export function nodeAt(nodes: FlowNode[], seq: number): string | undefined {
 }
 
 // leave returns to All runs, if a run is open: synchronously, so a caller can then land on a row.
-export interface RunView { set(nodes: FlowNode[]): void; select(run: string | undefined, revealShots?: boolean): Promise<void>; apply(e: RoomEvent): void; leave(): void }
+export interface RunView {
+  set(nodes: FlowNode[]): void;
+  // moved: the browser already changed the URL (Back or Forward), so select leaves it alone.
+  select(run: string | undefined, revealShots?: boolean, moved?: boolean): Promise<void>;
+  apply(e: RoomEvent): void;
+  leave(): void;
+  dispose(): void;
+}
 
 // The links GitHub and the Evidence card get: #screenshots opens the latest run that took any
 // screenshots; #screenshots-<run> opens that specific run on its gallery.
@@ -46,11 +53,19 @@ function hashRun(): string | undefined {
   try { return decodeURIComponent(m[1]); } catch { return undefined; }
 }
 
-// replaceState, not location.hash: a hash assignment fires hashchange, which the room page
-// reads as an approval to land on.
-function setHash(run: string | undefined) {
+// overRoom marks the entry a run opened over the room's own: Back leaves it for the room.
+const overRoom = () => (history.state as { overRoom?: boolean } | null)?.overRoom === true;
+
+// setHash names the run in the URL. The first run opened adds an entry, so Back returns to the room;
+// another run, or a link that named one, replaces it. The history API, not location.hash: a hash
+// assignment fires hashchange, which the room page reads as an approval to land on.
+function setHash(run: string | undefined, from: string | undefined) {
   const base = location.pathname + location.search;
-  history.replaceState(history.state, "", run ? `${base}#run=${encodeURIComponent(run)}` : base);
+  if (!run) { history.replaceState(null, "", base); return; }
+  const url = `${base}#run=${encodeURIComponent(run)}`;
+  const named = hashRun() !== undefined || parseShotsHash(location.hash).reveal;
+  if (from === undefined && !named) history.pushState({ overRoom: true }, "", url);
+  else history.replaceState(history.state, "", url);
 }
 
 // bring scrolls a run view's bar to just below the page's pinned header and focuses its All runs
@@ -82,6 +97,10 @@ export function mountRunView(roomMain: HTMLElement, o: {
   let chosen: string | undefined;
   let view: { el: HTMLElement; bar: HTMLElement; back: HTMLElement; views: Views; note: HTMLElement; gallery?: ReturnType<typeof mountGallery>; shotsEl?: HTMLElement } | undefined;
   let gen = 0;
+  // Where the reader stood when a run opened over the room: Back puts them there, leave does not
+  // (its caller lands them on a row).
+  let cameFrom: { y: number; el?: HTMLElement } | undefined;
+  let leaving = false;
   // While a load runs, live events wait; after it, only seqs past the last applied count.
   let loading = false;
   let through = 0;
@@ -122,7 +141,8 @@ export function mountRunView(roomMain: HTMLElement, o: {
     back.type = "button";
     back.className = "run-view-back";
     back.textContent = "All runs";
-    back.onclick = () => void api.select(undefined);
+    // Back in the history too, when this view added an entry: All runs and Back leave the same trail.
+    back.onclick = () => { if (overRoom()) history.back(); else void api.select(undefined); };
     const title = document.createElement("span");
     title.className = "run-view-title";
     title.textContent = `${n.persona} · ${n.run}`;
@@ -175,18 +195,28 @@ export function mountRunView(roomMain: HTMLElement, o: {
       }
       if (chosen && !nodes.some((n) => n.run === chosen)) void api.select(undefined);
     },
-    async select(run, showShots = false) {
+    async select(run, showShots = false, moved = false) {
       const g = ++gen;
       const n = run === undefined ? undefined : nodes.find((x) => x.run === run);
+      const from = chosen;
       chosen = n?.run;
       if (showShots) revealShots = true;
-      setHash(chosen);
+      if (!moved) setHash(chosen, from);
       o.chosen(chosen);
       loading = false;
       waiting = [];
       through = 0;
       count = 0;
-      if (!n) { close(); return; }
+      if (!n) {
+        close();
+        const to = cameFrom;
+        cameFrom = undefined;
+        if (!to || leaving) return;
+        if (scrollY !== to.y) window.scrollTo(0, to.y);
+        if (to.el?.isConnected) to.el.focus({ preventScroll: true });
+        return;
+      }
+      if (from === undefined) cameFrom = { y: scrollY, el: document.activeElement instanceof HTMLElement && document.activeElement !== document.body ? document.activeElement : undefined };
       open(n);
       // The screenshots reveal scrolls to the gallery itself, once its shots have loaded.
       if (!revealShots && view) bring(view.bar, view.back);
@@ -224,9 +254,18 @@ export function mountRunView(roomMain: HTMLElement, o: {
       feed(n, e);
     },
     leave() {
-      if (chosen !== undefined) void api.select(undefined);
+      if (chosen === undefined) return;
+      leaving = true;
+      void api.select(undefined);
+      leaving = false;
     },
+    dispose() { removeEventListener("popstate", onPop); },
+  };
+  const onPop = () => {
+    const run = hashRun();
+    if (run !== chosen) void api.select(run, false, true);
   };
+  addEventListener("popstate", onPop);
   return api;
 }
 
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/ended.test.ts test/place.test.ts test/room.test.ts test/runview.test.ts && npx tsc --noEmit`
Expected: PASS. 137 passed.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/preview/page.ts web/src/ended.ts web/src/place.ts web/src/room.ts web/src/runview.ts web/test/ended.test.ts web/test/fakes.ts web/test/place.test.ts web/test/room.test.ts web/test/runview.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): let Back leave a run, and a reload keep the reader's place"
```

### Task 12: Two names for two follow buttons

M18. "Notify me" follows the room, "Stick to latest" follows the log, and the dock says "connected".

**Files:**
- Modify: `web/DESIGN.md`
- Modify: `web/preview/full.ts`
- Modify: `web/src/follow.ts`
- Modify: `web/src/room.ts`
- Modify: `web/src/shortcuts.ts`
- Modify: `web/src/subscription.ts`
- Modify: `web/test/follow.test.ts`
- Modify: `web/test/projects.test.ts`
- Modify: `web/test/room.test.ts`
- Modify: `web/test/subscription.test.ts`
- Modify: `website/content/docs/use/interfaces/room-page.md`
- Modify: `website/content/docs/use/work-as-a-team.md`

**Interfaces:**
- Consumes: nothing new
- Produces: nothing new

- [ ] **Step 1: Write the failing test**

```diff
# web/test/follow.test.ts
--- a/web/test/follow.test.ts
+++ b/web/test/follow.test.ts
@@ -51,6 +51,12 @@ describe("rowsAfter", () => {
 });
 
 describe("Follow", () => {
+  it("says what it does, not that it follows the room", () => {
+    const f = mountFollow(document.createElement("div"), { scroller: { y: () => 0, gap: () => 0, toBottom: () => {}, listen: () => () => {} } });
+    expect(f.button.querySelector("span")!.textContent).toBe("Stick to latest");
+    f.dispose();
+  });
+
   it("is a toggle button with its key, on while a run is on and off when none is", () => {
     const p = page();
     expect(p.f.button.tagName).toBe("BUTTON");
```

```diff
# web/test/projects.test.ts
--- a/web/test/projects.test.ts
+++ b/web/test/projects.test.ts
@@ -338,7 +338,7 @@ describe("mountProject", () => {
     expect(trs[2].querySelector(".chip-author")).toBeNull();
   });
 
-  it("toggles Follow / Following in the project header via PUT and DELETE /api/subscriptions/project/{id}", async () => {
+  it("toggles Notify me / Notifying you in the project header via PUT and DELETE /api/subscriptions/project/{id}", async () => {
     const calls: { url: string; method: string; body?: string }[] = [];
     let failNext = false;
     const get = ((input: RequestInfo | URL, init?: RequestInit) => {
@@ -360,30 +360,30 @@ describe("mountProject", () => {
     await mountProject(app, "k3f7a2qz", get);
     const btn = app.querySelector<HTMLButtonElement>('button[data-act="follow-project"]')!;
     expect(btn).not.toBeNull();
-    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Follow", "false"]);
+    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);
 
     // Follow -> PUT {"mode":"follow"}.
     btn.click();
     await vi.waitFor(() => expect(btn.getAttribute("aria-pressed")).toBe("true"));
-    expect(btn.textContent).toBe("Following");
+    expect(btn.textContent).toBe("Notifying you");
     expect(calls.at(-1)).toEqual({ url: "/api/subscriptions/project/k3f7a2qz", method: "PUT", body: '{"mode":"follow"}' });
 
     // Unfollow -> DELETE.
     btn.click();
     await vi.waitFor(() => expect(btn.getAttribute("aria-pressed")).toBe("false"));
-    expect(btn.textContent).toBe("Follow");
+    expect(btn.textContent).toBe("Notify me");
     expect(calls.at(-1)).toEqual({ url: "/api/subscriptions/project/k3f7a2qz", method: "DELETE", body: undefined });
 
     // Failure preserves state and reports via notice.
     failNext = true;
     btn.click();
     await vi.waitFor(() => expect(app.querySelector(".list-tools .notice")?.textContent).toMatch(/503/));
-    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Follow", "false"]);
+    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);
 
     // Initial following: true renders Following on first paint.
     const followedApp = await page(view({ following: true }));
     const followedBtn = followedApp.querySelector<HTMLButtonElement>('button[data-act="follow-project"]')!;
-    expect([followedBtn.textContent, followedBtn.getAttribute("aria-pressed")]).toEqual(["Following", "true"]);
+    expect([followedBtn.textContent, followedBtn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
   });
 
   it("does not let a stale background refresh overwrite a user Follow toggle", async () => {
@@ -420,6 +420,6 @@ describe("mountProject", () => {
     // The stale refresh resolves with following=false: must NOT overwrite the user's Following state.
     resolveSlowRefresh(json(view({ title: "Refreshed title", following: false })));
     await vi.waitFor(() => expect(app.querySelector("h1")?.textContent).toBe("Refreshed title"));
-    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Following", "true"]);
+    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
   });
 });
```

```diff
# web/test/room.test.ts
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -819,7 +819,7 @@ describe("the room page", () => {
     const p = page();
     expect(p.app.querySelector("footer .status")?.textContent).toBe("connecting…");
     p.join(snapshot(), 0, event(1, "message", { kind: "chat", text: "a", delivery: "none" }), event(2, "message", { kind: "chat", text: "b", delivery: "none" }));
-    expect(p.app.querySelector("footer .status")?.textContent).toBe("live");
+    expect(p.app.querySelector("footer .status")?.textContent).toBe("connected");
     expect(p.app.querySelector<HTMLElement>("footer .status")?.title).toBe("2 events");
     expect(p.app.querySelector("details.raw-events > summary")?.textContent).toBe("Raw events · seq 2 · gaps 0 · dups 0");
     expect(p.app.querySelector("header .header-actions nav.primary-nav")).not.toBeNull();
@@ -1456,7 +1456,7 @@ describe("the room page", () => {
     expect(p.app.querySelector(".chip-presence")).toBeNull();
   });
 
-  it("toggles Follow / Following in the room header via PUT and DELETE /api/subscriptions/room/{id}", async () => {
+  it("toggles Notify me / Notifying you in the room header via PUT and DELETE /api/subscriptions/room/{id}", async () => {
     const calls: { url: string; method: string; body?: string }[] = [];
     let failNext = false;
     const get = (async (input: RequestInfo | URL, init?: RequestInit) => {
@@ -1476,32 +1476,32 @@ describe("the room page", () => {
     p.join(snapshot(), 0);
     const btn = p.app.querySelector<HTMLButtonElement>('.page-header button[data-act="follow-room"]')!;
     expect(btn).not.toBeNull();
-    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Follow", "false"]);
+    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);
 
     // Click Follow -> PUT {"mode":"follow"}.
     btn.click();
     await vi.advanceTimersByTimeAsync(0);
-    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Following", "true"]);
+    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
     expect(calls.at(-1)).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "PUT", body: '{"mode":"follow"}' });
 
     // Click Following -> DELETE.
     btn.click();
     await vi.advanceTimersByTimeAsync(0);
-    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Follow", "false"]);
+    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);
     expect(calls.at(-1)).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "DELETE", body: undefined });
 
     // Failure keeps previous state and surfaces the error in the act notice.
     failNext = true;
     btn.click();
     await vi.advanceTimersByTimeAsync(0);
-    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Follow", "false"]);
+    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);
     expect(p.app.querySelector(".act-notice")?.textContent).toMatch(/503/);
 
     // A snapshot carrying following: true initializes the button to Following.
     const q = page(get);
     q.join({ ...snapshot(), following: true }, 0);
     const qBtn = q.app.querySelector<HTMLButtonElement>('.page-header button[data-act="follow-room"]')!;
-    expect([qBtn.textContent, qBtn.getAttribute("aria-pressed")]).toEqual(["Following", "true"]);
+    expect([qBtn.textContent, qBtn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
   });
 
   it("renders By @login in the room header when snapshot.author is set, and omits it when absent", () => {
@@ -1534,16 +1534,16 @@ describe("the room page", () => {
     const p = page(get);
     p.join({ ...snapshot(), following: true, followInherited: true }, 0);
     const btn = p.app.querySelector<HTMLButtonElement>('.page-header button[data-act="follow-room"]')!;
-    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Following", "true"]);
+    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
 
     btn.click();
     await vi.advanceTimersByTimeAsync(0);
-    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Follow", "false"]);
+    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);
     expect(calls[0]).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "PUT", body: '{"mode":"mute"}' });
 
     btn.click();
     await vi.advanceTimersByTimeAsync(0);
-    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Following", "true"]);
+    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
     expect(calls[1]).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "PUT", body: '{"mode":"follow"}' });
   });
 
```

```diff
# web/test/subscription.test.ts
--- a/web/test/subscription.test.ts
+++ b/web/test/subscription.test.ts
@@ -25,7 +25,7 @@ describe("mountFollowButton", () => {
     resolveReq(new Response(JSON.stringify({ kind: "room", id: "3kq7x2ma", mode: "follow" }), { status: 200 }));
     await vi.waitFor(() => expect(follow.button.disabled).toBe(false));
     expect(follow.button.getAttribute("aria-busy")).toBeNull();
-    expect([follow.button.textContent, follow.button.getAttribute("aria-pressed")]).toEqual(["Following", "true"]);
+    expect([follow.button.textContent, follow.button.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
   });
 
   it("suppresses onError when a 401 triggers SignInRequired", async () => {
@@ -66,7 +66,7 @@ describe("mountFollowButton", () => {
       inherited: true,
       get: get as unknown as typeof fetch,
     });
-    expect([follow.button.textContent, follow.button.getAttribute("aria-pressed")]).toEqual(["Following", "true"]);
+    expect([follow.button.textContent, follow.button.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
 
     // Unfollowing an inherited room sends PUT {"mode":"mute"} instead of DELETE.
     follow.button.click();
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/follow.test.ts test/projects.test.ts test/room.test.ts test/subscription.test.ts`
Expected: FAIL. 8 failed, 130 passed.

- [ ] **Step 3: Write the code**

```diff
# web/DESIGN.md
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -497,7 +497,7 @@ field (a radio or a button is not one), the new view announced politely.
 - A step's line has no duration under 1 s, and its duration sits beside the line after a visible
   separator, never at the far edge.
 - Briefs (Task snapshot, Run brief) stay folded to their first line in both views.
-- **Follow** (`follow.ts`, `f`): a toggle beside the view's, drawn as its raised segment with a
+- **Stick to latest** (`follow.ts`, `f`): a toggle beside the view's, drawn as its raised segment with a
   drawn check while on. On by default while a run is on, set again when a run starts or ends; on,
   each new row keeps the window at the bottom (at once, never a smooth scroll, coalesced to one per
   frame). Scrolling up more than 48 px from the bottom turns it off by itself; scrolling back to the
@@ -505,7 +505,7 @@ field (a radio or a button is not one), the new view announced politely.
   reader on its card. While off, the rows that arrive are counted on a chip, "N new below" (Signal
   Blue pill, a down chevron), held above the dock at the foot of the transcript's column by a
   zero-height sticky box so it moves no row; it jumps down (smooth, at once under reduced motion)
-  and turns Follow back on. The history the page loaded, up to the first state frame's mark, is
+  and turns it back on. The history the page loaded, up to the first state frame's mark, is
   never new below; a reconnect resends nothing the reader had, and what it missed while away is.
 - **For assistive tech** the transcript is a `role="log"` named by its h2 "Transcript" (visually
   hidden), its own announcing off: left polite, every tool row would be read. A polite region
@@ -517,7 +517,7 @@ field (a radio or a button is not one), the new view announced politely.
 The room page's single keys (`shortcuts.ts`), none with Ctrl, Meta or Alt (Shift is how `?` is
 typed), none while focus is in a text field, a select or an editable element, none inside an open
 dialog. Each control a key works names it in `aria-keyshortcuts`:
-- `n` jumps to now, the Now band's row (`.now-link`), or opens an ended room's folded log; `f` toggles Follow; `e` toggles Narrative and
+- `n` jumps to now, the Now band's row (`.now-link`), or opens an ended room's folded log; `f` toggles Stick to latest; `e` toggles Narrative and
   Activity (`transcript-view.ts`).
 - `[` and `]` move the focus to the previous and next run on the rail's path (`railpane.ts step`),
   never into the run's view; from outside the path the first press lands on the run the transcript
```

```diff
# web/preview/full.ts
--- a/web/preview/full.ts
+++ b/web/preview/full.ts
@@ -150,7 +150,7 @@ async function run() {
         text: `You are the implementer for agent factory task gmmrmund in Smana/cloud-native-ref. Source: GitHub issue #2759.\nAs you work, call room_progress with one line at each milestone. ${fence}${task}` }));
   }
   for (const e of events) page.apply(e);
-  page.setStatus("live", `${events.length} events (offline fixture)`);
+  page.setStatus("connected", `${events.length} events (offline fixture)`);
   page.settle();
   if (params.has("atdock")) setTimeout(() => {
     const c = document.getElementById("approval-01M4A")!;
```

```diff
# web/src/follow.ts
--- a/web/src/follow.ts
+++ b/web/src/follow.ts
@@ -65,7 +65,7 @@ export function mountFollow(chat: HTMLElement, o: { scroller?: Scroller; reduce?
   button.setAttribute("aria-keyshortcuts", "f");
   const key = el("kbd", { className: "view-key", textContent: "f" });
   key.setAttribute("aria-hidden", "true"); // aria-keyshortcuts says it
-  button.append(el("span", { textContent: "Follow" }), key);
+  button.append(el("span", { textContent: "Stick to latest" }), key);
   // A zero-height sticky dock, so the chip never moves the rows it floats over.
   const chip = el("div", { className: "follow-dock", hidden: true });
   const jump = el("button", { type: "button", className: "follow-chip" });
```

```diff
# web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -379,7 +379,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   let lastEventAt: number | undefined; // the newest event's time: the pulse's evidence of life
   const showStatus = () => {
     // Why, and when the page retries, is the banner's: the dock keeps one word.
-    status.textContent = connection.replace(/^(\w+) in .*$/, "$1…");
+    status.textContent = connection === "live" ? "connected" : connection.replace(/^(\w+) in .*$/, "$1…");
     status.title = connection === "live" ? `${events} events` : connection;
   };
   // The strip renders from the state frame alone until a summary arrives: a summary
```

```diff
# web/src/shortcuts.ts
--- a/web/src/shortcuts.ts
+++ b/web/src/shortcuts.ts
@@ -19,7 +19,7 @@ export function typing(t: EventTarget | null): boolean {
 // The keys, in the order the help lists them, with what each does.
 export const KEYS: readonly (readonly [key: string, words: string])[] = [
   ["n", "Jump to now: the latest activity"],
-  ["f", "Follow the transcript's tail, or stop following"],
+  ["f", "Stick to the latest, or stop"],
   ["e", "Switch the transcript between Narrative and Activity"],
   ["[", "Previous run in the path"],
   ["]", "Next run in the path"],
```

```diff
# web/src/subscription.ts
--- a/web/src/subscription.ts
+++ b/web/src/subscription.ts
@@ -1,6 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
-// Follow / Following toggle button shared by the room header and project page: talks to
+// The Notify me / Notifying you toggle, a follow in the API and the CLI, shared by the room header and project page: talks to
 // PUT/DELETE /api/subscriptions/{kind}/{id} with accessible aria-pressed and aria-busy states.
 // Unfollowing a room whose follow is inherited from a project sends PUT {"mode":"mute"} instead
 // of DELETE so the single room actually unfollows.
@@ -40,9 +40,9 @@ export function mountFollowButton(opts: FollowButtonOptions): FollowButton {
   button.className = "follow-sub";
   button.dataset.act = `follow-${opts.kind}`;
   const render = () => {
-    button.textContent = following ? "Following" : "Follow";
+    button.textContent = following ? "Notifying you" : "Notify me";
     button.setAttribute("aria-pressed", String(following));
-    button.title = following ? `Following this ${opts.kind} — click to unfollow` : `Follow this ${opts.kind}`;
+    button.title = following ? `You get this ${opts.kind}'s notifications. Press to stop them.` : `Get this ${opts.kind}'s notifications`;
   };
   render();
   button.onclick = () => {
```

```diff
# website/content/docs/use/interfaces/room-page.md
--- a/website/content/docs/use/interfaces/room-page.md
+++ b/website/content/docs/use/interfaces/room-page.md
@@ -64,7 +64,7 @@ The transcript is the log of record. A control at its top picks how it reads, an
 | **Narrative** (default) | The agents' prose, human messages, handoffs, verdicts and failures. Each step folds to one line (`Ran 3 commands · 1 rejected · 15 s`); a failed step opens itself. Boilerplate and plumbing stay out |
 | **Activity** | Every step open, every row shown, each message with its author and time |
 
-**Follow** keeps the view on the newest row while a run is on. Scroll up and it turns off; new rows
+**Stick to latest** keeps the view on the newest row while a run is on. Scroll up and it turns off; new rows
 are then counted on a `N new below` chip that jumps back down. Briefs stay folded to their first
 line. Screenshots from a
 [browser-enabled repository]({{< relref "/docs/use/repositories/browser-verification.md" >}})
@@ -103,7 +103,7 @@ Single keys, never while you type in a field. Press `?` for the list.
 | Key | Does |
 |---|---|
 | `n` | Jump to now: the latest activity |
-| `f` | Follow the transcript's tail, or stop following |
+| `f` | Stick to the latest row, or stop |
 | `e` | Switch the transcript between Narrative and Activity |
 | `[` / `]` | Previous / next run on the path |
 | `/` | Write a message |
```

```diff
# website/content/docs/use/work-as-a-team.md
--- a/website/content/docs/use/work-as-a-team.md
+++ b/website/content/docs/use/work-as-a-team.md
@@ -72,12 +72,12 @@ Four-eyes applies only when you guide the agent, never when you comment in **Tea
 ## Follow rooms, `@mentions`, and team triage {#follow-mentions-triage}
 
 Rooms show who started each task (`By @login`), who is currently viewing the room (`Watching now`),
-and a **Follow** toggle on the room header (and on project headers).
+and a **Notify me** toggle on the room header (and on project headers).
 
 | Goal | Web UI | CLI (`maku`) |
 |---|---|---|
-| Follow or unfollow a room | **Follow** button in the room header | `maku follow <room>` · `maku unfollow <room>` |
-| Follow or unfollow a project | **Follow** button in the project header | `maku follow --project <project>` · `maku unfollow --project <project>` |
+| Follow or unfollow a room | **Notify me** button in the room header | `maku follow <room>` · `maku unfollow <room>` |
+| Follow or unfollow a project | **Notify me** button in the project header | `maku follow --project <project>` · `maku unfollow --project <project>` |
 | List followed rooms | **Following** filter on the [room list]({{< relref "/docs/use/interfaces/web-ui.md#the-room-list" >}}) | `maku rooms --following` |
 | Post a Team comment | **Team** rail tab composer | `maku comment <room> "hey @bob, bump timeout to 30s?"` |
 | See what needs you and your team | **Needs me** filter + **Needs you** cards | `maku needs --team` |
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/follow.test.ts test/projects.test.ts test/room.test.ts test/subscription.test.ts && npx tsc --noEmit`
Expected: PASS. 138 passed.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/preview/full.ts web/src/follow.ts web/src/room.ts web/src/shortcuts.ts web/src/subscription.ts web/test/follow.test.ts web/test/projects.test.ts web/test/room.test.ts web/test/subscription.test.ts website/content/docs/use/interfaces/room-page.md website/content/docs/use/work-as-a-team.md internal/humanapi/ui/dist
git commit -m "feat(web): tell the two follow buttons apart, and say connected"
```

### Task 13: The pull request is a link, and the model is the one that served

M19. The band and the path link the pull request. A model name is the served one, with "asked for X" on hover.

**Files:**
- Modify: `web/DESIGN.md`
- Modify: `web/preview/page.ts`
- Modify: `web/src/app.css`
- Modify: `web/src/rail.ts`
- Modify: `web/src/railpane.ts`
- Modify: `web/src/room.ts`
- Modify: `web/src/run-setup.ts`
- Modify: `web/src/strip.ts`
- Modify: `web/test/rail.test.ts`
- Modify: `web/test/run-setup.test.ts`
- Modify: `web/test/strip.test.ts`

**Interfaces:**
- Consumes: `outLink` (Needs)
- Produces: `rail.ts` `PR`; `rail.set` and `pane.show` take the pull request as a new last parameter

- [ ] **Step 1: Write the failing test**

```diff
# web/test/rail.test.ts
--- a/web/test/rail.test.ts
+++ b/web/test/rail.test.ts
@@ -315,7 +315,7 @@ describe("rail", () => {
     expect(c.hidden).toBe(true);
   });
 
-  it("a node names its served models, the alias asked for second, and never truncates to +N", () => {
+  it("a node names its served models, the route asked for on hover, and never truncates to +N", () => {
     const { rail } = mount();
     const done = { endedAt: "2026-11-03T10:06:00Z", outcome: "succeeded", microUSD: 230_000 };
     rail.set({ nodes: [
@@ -325,18 +325,34 @@ describe("rail", () => {
     ] }, "Implementing", now);
     const models = (run: string) => {
       const m = nodeOf(rail, run).querySelector<HTMLElement>(".rail-models")!;
-      return { served: [...m.querySelectorAll(".rail-model")].map((x) => x.textContent), asked: m.querySelector(".rail-asked")?.textContent };
+      return { served: [...m.querySelectorAll(".rail-model")].map((x) => x.textContent), asked: m.title || undefined };
     };
     expect(nodeOf(rail, "a").querySelector(".rail-detail")!.textContent).toBe("6 min · $0.23");
     const t = nodeOf(rail, "a").querySelector<HTMLTimeElement>(".rail-detail time")!;
     expect(t.dateTime).toBe("2026-11-03T10:00:00.000Z");
     expect(t.title).toBe(new Date("2026-11-03T10:00:00Z").toLocaleString());
-    expect(models("a")).toEqual({ served: ["glm-5.3"], asked: "agent-default" });
+    expect(models("a")).toEqual({ served: ["glm-5.3"], asked: "asked for agent-default" });
     expect(models("b")).toEqual({ served: ["glm-5.3"], asked: undefined });
-    expect(models("c")).toEqual({ served: ["glm-5.3", "claude-haiku-4.5"], asked: "agent-default" });
+    expect(models("c")).toEqual({ served: ["glm-5.3", "claude-haiku-4.5"], asked: "asked for agent-default" });
     expect(rail.el.querySelector(".rail-path")!.textContent).not.toMatch(/\+\d/);
   });
 
+  it("says a route is what was asked for, until the model that served it is known", () => {
+    const { rail } = mount();
+    rail.set({ nodes: [node({ run: "a", model: "agent-default" })] }, "Implementing", now);
+    expect(nodeOf(rail, "a").querySelector(".rail-models")!.textContent).toBe("asked for agent-default");
+  });
+  it("links the edge that names the task's pull request, and no other label", () => {
+    const { rail } = mount();
+    const nodes = [node({ run: "a" }), node({ run: "b", edge: "PR #41" }), node({ run: "c", edge: "PR #9" })];
+    const link = () => rail.el.querySelectorAll<HTMLAnchorElement>(".rail-edge a");
+    rail.set({ nodes }, "Reviewing", now, undefined, 0, undefined, { number: 41, url: "https://github.com/o/r/pull/41" });
+    expect([...link()].map((a) => [a.textContent, a.href])).toEqual([["PR #41", "https://github.com/o/r/pull/41"]]);
+    rail.set({ nodes }, "Reviewing", now, undefined, 0, undefined, { number: 41, url: "javascript:alert(1)" });
+    expect(link()).toHaveLength(0);
+    rail.set({ nodes }, "Reviewing", now);
+    expect(link()).toHaveLength(0);
+  });
   it("a node with no model draws no model line", () => {
     const { rail } = mount();
     rail.set({ nodes: [node()] }, "Implementing", now);
```

```diff
# web/test/run-setup.test.ts
--- a/web/test/run-setup.test.ts
+++ b/web/test/run-setup.test.ts
@@ -63,6 +63,10 @@ describe("run setup", () => {
     expect(at({ run: null })).toBeUndefined();
     const s = mount(input({ summary: summary({ runModel: { run: "ikely2yk", model: "agent-default", effort: "high" } }) }));
     expect(rowText(s, "setup-run")).toBe("ikely2yk · agent-default · high");
+    const served = mount(input({ summary: summary({ runModel: { run: "ikely2yk", model: "agent-default", effort: "high" } },
+      { runs: [{ id: "ikely2yk", role: "implementer", provenance: { servedModels: ["glm-5.3", "claude-haiku-4.5"] } }] }) }));
+    expect(rowText(served, "setup-run")).toBe("ikely2yk · glm-5.3, claude-haiku-4.5 · high");
+    expect(served.el.querySelector<HTMLElement>(".setup-run .run-model")!.title).toBe("asked for agent-default");
     expect(s.el.querySelector(".setup-run code.run-id")?.textContent).toBe("ikely2yk");
     const last = mount(input({ summary: summary({ run: null, lastRunModel: { run: "w4ywisvv", effort: "max" } }) }));
     expect(last.el.querySelector(".setup-run .workflow-label")?.textContent).toBe("Last run");
```

```diff
# web/test/strip.test.ts
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -90,6 +90,17 @@ describe("the run status line", () => {
     strip.update(input({ summary: { ...sum, step: { ...sum.step, url: "https://evil.example/x" } } }));
     expect(h.querySelector(".run-status a")).toBeNull();
   });
+  it("links the pull request among the facts, unless the status line already does", () => {
+    const { h, strip } = mount();
+    const pr = { number: 42, url: "https://github.com/o/r/pull/42" };
+    const chip = () => h.querySelector<HTMLAnchorElement>(".band-facts .chip-pr a");
+    strip.update(input({ summary: state({ pr }) }));
+    expect([chip()?.textContent, chip()?.href]).toEqual(["PR #42", pr.url]);
+    strip.update(input({ summary: { ...state({ phase: "AwaitingHuman", state: "waiting_for_human", pr }), step: { kind: "pr", label: "x", url: pr.url } } }));
+    expect(chip()).toBeNull();
+    strip.update(input({ summary: state({ pr: { number: 42, url: "javascript:alert(1)" } }) }));
+    expect(chip()).toBeNull();
+  });
   it("reads done, failed and stopped, and a sealed room without a summary", () => {
     const { h, strip } = mount();
     const text = () => h.querySelector(".run-status")?.textContent;
@@ -424,7 +435,7 @@ describe("the title strip", () => {
     expect(h.querySelector("h1 a")).toBeNull();
     strip.update(input());
     expect([...h.querySelectorAll("a")].map((a) => a.getAttribute("href")))
-      .toEqual(["https://github.com/o/r", "https://github.com/o/r/issues/74", "https://github.com/o/r/issues/74"]);
+      .toEqual(["https://github.com/o/r", "https://github.com/o/r/issues/74", "https://github.com/o/r/issues/74", expect.stringMatching(/\/pull\//)]);
   });
   it("skips the parts the broker omits", () => {
     const { h, strip } = mount();
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/rail.test.ts test/run-setup.test.ts test/strip.test.ts`
Expected: FAIL. 6 failed, 177 passed.

- [ ] **Step 3: Write the code**

```diff
# web/DESIGN.md
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -420,6 +420,9 @@ change during a run or decide an intervention:
 - **No status line**: the room phase says itself in the status row, muted, with no icon.
 - **No run on** (`data-run="off"`): Next leads under the status, and the Now line follows as a quiet
   line, "Last: <the last activity> · 12 d ago", small and regular, wrapping as text.
+- **Pull request**: `PR #41` links it among the facts, unless the status line is that link already;
+  the rail's edge that names it links it too. A model is the one that served the run, the route it was
+  asked for on hover; the route alone reads "asked for …".
 - **Facts** (`.band-facts`): one budget meter (the dollars and the tokens, each "used of limit";
   whichever is nearer its limit drives the bar, the share and the tone: `--warning-foreground` from
   80 %, `--band-destructive-text` at 100 %) followed by "stops when spent" in words; the merge mode
```

```diff
# web/preview/page.ts
--- a/web/preview/page.ts
+++ b/web/preview/page.ts
@@ -244,7 +244,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       refresh();
       settled = true;
       pane.show(summary.flow, summary.status.phase, now(), undefined, summary.queued?.items?.length ?? 0,
-        summary.status.policy ? mergeMode(summary.status.policy) : undefined);
+        summary.status.policy ? mergeMode(summary.status.policy) : undefined, summary.status.pr);
       ended.state(state.running(), 0);
       ended.summary(summary);
       runView.set(summary.flow?.nodes ?? []);
```

```diff
# web/src/app.css
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1427,7 +1427,6 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rail-models > :not(:first-child)::before { content: "·\00a0"; }
 .rail-model { color: var(--foreground); }
 .rail-asked { opacity: 0.8; }
-.rail-asked::after { content: " (asked)"; }
 /* A picked node's lines take its foreground: muted text on the accent was unreadable (v0.40.0). */
 .rail-button[aria-pressed="true"] :is(.rail-detail, .rail-models, .rail-model, .rail-chip, .rail-judge, .rail-activity, .rail-steered) { color: inherit; }
 .rail-edge { display: flex; align-items: center; gap: 6px; padding-left: 4px; }
```

```diff
# web/src/rail.ts
--- a/web/src/rail.ts
+++ b/web/src/rail.ts
@@ -10,7 +10,10 @@ import { el } from "./controls";
 import { chip, fillDetail, isLive, modelsOf, partRunChip, parts, personaLabel, railSteps, rows, tone, type Row } from "./flow";
 import { glyph, glyphFor } from "./glyphs";
 import { timeEl } from "./duration";
-import type { Flow, FlowNode } from "./summary";
+import { safeLink, type Flow, type FlowNode } from "./summary";
+
+// The task's pull request: the edge that names it links it.
+export type PR = { number: number; url: string } | null;
 
 // The merge step's chip: policy.ts mergeMode's mode (the colour key) and label (the words).
 export interface MergeMode { mode: string; label: string }
@@ -28,7 +31,7 @@ export interface Rail {
   // cursor is the seq the summary folded through: live counts only past it. queued is how many
   // notes wait for the next run (the summary's queued). merge is the merge mode the merge step
   // carries (policy.ts mergeMode), absent without a policy.
-  set(f: Flow | undefined, phase: string, now: number, cursor?: number, queued?: number, merge?: MergeMode): void;
+  set(f: Flow | undefined, phase: string, now: number, cursor?: number, queued?: number, merge?: MergeMode, pr?: PR): void;
   tick(now: number): void;
   live(e: RoomEvent): void;
   mark(run: string | undefined): void;
@@ -85,7 +88,7 @@ function animate(e: Element, cls: string): void {
   e.addEventListener("animationend", (ev) => { if (ev.target === e) e.classList.remove(cls); });
 }
 
-function edge(from: string, to: string, label: string | undefined, ghost: boolean): HTMLLIElement {
+function edge(from: string, to: string, label: string | undefined, ghost: boolean, pr?: PR): HTMLLIElement {
   const li = el("li", { className: "rail-edge" });
   li.dataset.from = from;
   li.dataset.to = to;
@@ -97,7 +100,11 @@ function edge(from: string, to: string, label: string | undefined, ghost: boolea
   p.setAttribute("class", "rail-stroke");
   svg.append(p);
   li.append(svg);
-  if (label) li.append(el("span", { className: "rail-edge-label", textContent: label }));
+  if (label) {
+    const l = el("span", { className: "rail-edge-label", textContent: label });
+    if (pr && label === `PR #${pr.number}` && pr.url.startsWith("https://")) l.replaceChildren(safeLink(label, pr.url));
+    li.append(l);
+  }
   return li;
 }
 
@@ -151,6 +158,7 @@ export function mountRail(h: RailHandlers): Rail {
   let flow: Flow | undefined;
   let phaseNow = "";
   let mergeNow: MergeMode | undefined;
+  let prNow: PR | undefined;
   let clock = 0;
   let known: Set<string> | undefined;
   let current: string | undefined;
@@ -314,11 +322,9 @@ export function mountRail(h: RailHandlers): Rail {
     if (m.served.length || m.asked) {
       const models = el("span", { className: "rail-models" });
       models.append(...m.served.map((x) => el("span", { className: "rail-model", textContent: x })));
-      if (m.asked) {
-        const asked = el("span", { className: "rail-asked", textContent: m.asked });
-        asked.title = `asked for ${m.asked}`;
-        models.append(asked);
-      }
+      // The route is on hover beside the model that served it, and in words while none is known.
+      if (m.asked && m.served.length) models.title = `asked for ${m.asked}`;
+      else if (m.asked) models.append(el("span", { className: "rail-asked", textContent: `asked for ${m.asked}` }));
       b.append(models);
     }
     // On touch there is no hover: the first tap opens the card, a tap on its open card selects.
@@ -476,7 +482,7 @@ export function mountRail(h: RailHandlers): Rail {
     for (const r of out) {
       const first = "node" in r ? r.node : r.nodes[0];
       const last = "node" in r ? r.node : r.nodes[r.nodes.length - 1];
-      if (prev) items.push(edge(prev, first.run, first.edge, false));
+      if (prev) items.push(edge(prev, first.run, first.edge, false, prNow));
       items.push("node" in r ? nodeItem(r.node) : roundItem(r));
       prev = last.run;
     }
@@ -556,11 +562,12 @@ export function mountRail(h: RailHandlers): Rail {
     if (focused) buttons.get(focused)?.focus();
   }
 
-  function show(f: Flow | undefined, phase: string, now: number, cursor?: number, q = 0, merge?: MergeMode): void {
+  function show(f: Flow | undefined, phase: string, now: number, cursor?: number, q = 0, merge?: MergeMode, pr?: PR): void {
     flow = f;
     queued = q;
     phaseNow = phase;
     mergeNow = merge;
+    prNow = pr;
     clock = now;
     if (cursor === undefined) extra = [];
     else {
@@ -583,8 +590,8 @@ export function mountRail(h: RailHandlers): Rail {
     extras,
     visible,
     sync() { root.hidden = !visible(); },
-    set(f, phase, now, cursor, q, merge) {
-      show(f, phase, now, cursor, q, merge);
+    set(f, phase, now, cursor, q, merge, pr) {
+      show(f, phase, now, cursor, q, merge, pr);
     },
     tick(now) {
       clock = now;
```

```diff
# web/src/railpane.ts
--- a/web/src/railpane.ts
+++ b/web/src/railpane.ts
@@ -5,7 +5,7 @@
 
 import { chip, isLive, personaLabel, tone } from "./flow";
 import { icon } from "./icons";
-import { mountRail, type MergeMode, type Rail, type RailHandlers } from "./rail";
+import { mountRail, type MergeMode, type PR, type Rail, type RailHandlers } from "./rail";
 import type { Flow } from "./summary";
 
 // stripItem says one step of the path as a glyph and a word: the glyph is text, so the strip reads
@@ -41,7 +41,7 @@ export interface RailPaneHandlers extends RailHandlers {
 export interface RailPane {
   body: HTMLElement; // div.room-body: dots, the regions, backdrop, then the rail
   rail: Rail;
-  show(flow: Flow | undefined, phase: string, now: number, cursor?: number, queued?: number, merge?: MergeMode): void;
+  show(flow: Flow | undefined, phase: string, now: number, cursor?: number, queued?: number, merge?: MergeMode, pr?: PR): void;
   // sync re-reads whether the rail has anything to show after the page changed its extras (the
   // run setup): the rail, and below 1100 px its drawer, then appear with no flow too.
   sync(): void;
@@ -362,8 +362,8 @@ export function mountRailPane(h: RailPaneHandlers, ...regions: HTMLElement[]): R
     activeTab() {
       return tab;
     },
-    show(f, phase, now, cursor, queued, merge) {
-      rail.set(f, phase, now, cursor, queued, merge);
+    show(f, phase, now, cursor, queued, merge, pr) {
+      rail.set(f, phase, now, cursor, queued, merge, pr);
       items = f ? Array.from({ length: f.nodes.length + (f.ghosts?.length ?? 0) }, (_, i) => stripItem(f, i)) : [];
       sync();
     },
```

```diff
# web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -185,7 +185,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   app.replaceChildren(sandbox, header, banner, roomBody, footer);
   const showRail = (sum: Summary) =>
     pane.show(sum.flow, sum.status.phase, Date.now(), Number(sum.cursor?.replace("seq:", "")) || 0, sum.queued?.items?.length ?? 0,
-      sum.status.policy ? mergeMode(sum.status.policy) : undefined);
+      sum.status.policy ? mergeMode(sum.status.policy) : undefined, sum.status.pr);
   // The pinned block (the unsandboxed banner, then the header) and the dock place the sticky rail between
   // them. The header strip's left edge, past the lockup: on a wide screen the conversation and the composer
   // start there (app.css), one left edge from the title down. The lockup's width moves it when the display
```

```diff
# web/src/run-setup.ts
--- a/web/src/run-setup.ts
+++ b/web/src/run-setup.ts
@@ -85,7 +85,12 @@ function facts(i: SetupIn): HTMLElement[] {
   const r = st && runParts(st);
   if (r) {
     const v: (string | Node)[] = [el("code", { className: "run-id", textContent: r.id })];
-    for (const x of [r.model, r.effort]) if (x) v.push(" · ", el("span", { className: "run-model", textContent: x }));
+    // The models that served the run, the route its claim asked for on hover; the route alone until one is known.
+    const served = i.summary?.runs?.find((x) => x.id === r.id)?.provenance?.servedModels ?? [];
+    const model = served.length ? served.join(", ") : r.model;
+    const named = model && el("span", { className: "run-model", textContent: model });
+    if (named && r.model && !served.includes(r.model)) named.title = `asked for ${r.model}`;
+    for (const x of [named, r.effort && el("span", { className: "run-model", textContent: r.effort })]) if (x) v.push(" · ", x);
     out.push(row(r.last ? "Last run" : "Run", "setup-run", ...v));
   }
   if (i.snap?.dataClass) {
@@ -155,7 +160,7 @@ export function mountRunSetup(): RunSetup {
         setup.open = !i.running;
       }
       const st = i.summary?.status;
-      const k = JSON.stringify([i.roomId, !!st, st?.run, st?.runModel, st?.lastRunModel, st?.issue, st?.pr, st?.profile?.name,
+      const k = JSON.stringify([i.roomId, !!st, st?.run, st?.runModel, st?.lastRunModel, i.summary?.runs, st?.issue, st?.pr, st?.profile?.name,
         st?.source, st?.routine, st?.repository, st?.task, i.summary?.runs?.at(-1)?.id, i.snap?.dataClass, i.snap?.you.principal,
         i.snap?.runs?.at(-1)?.id, i.snap?.createdAt, i.snap?.closedAt, i.driver, i.dashboards]);
       if (k === key) return;
```

```diff
# web/src/strip.ts
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -264,6 +264,11 @@ function budgetChip(st: Summary["status"]): HTMLElement | undefined {
 }
 
 // mergeChip is the band's merge mode: the class and its mode in the mode's colour, and who merges.
+// prChip links the pull request: the status line links it only while it waits for a review there.
+function prChip(st: Summary["status"]): HTMLElement | undefined {
+  return st.pr?.url.startsWith("https://") ? chip("chip-pr", safeLink(`PR #${st.pr.number}`, st.pr.url)) : undefined;
+}
+
 function mergeChip(st: Summary["status"]): HTMLElement | undefined {
   if (!st.policy) return undefined;
   const m = mergeMode(st.policy);
@@ -434,12 +439,12 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
       const { now: latest, sealedBy, needs, approvals: _pend, pulse: beat, ...rest } = i;
       const status = statusOf(i, t);
       const headKey = JSON.stringify([rest.summary?.status.spend, rest.summary?.status.spendFinal, rest.summary?.status.budget,
-        rest.summary?.status.state, rest.summary?.status.phase, rest.summary?.status.policy, rest.summary?.status.issue?.labelledBy,
+        rest.summary?.status.state, rest.summary?.status.phase, rest.summary?.status.policy, status.kind, rest.summary?.status.pr, rest.summary?.status.issue?.labelledBy,
         rest.summary?.status.issue?.author, rest.snap?.you, rest.snap?.author, rest.presence]);
       if (headKey !== shown.head) {
         const infoChips = [
           stripAuthorChip(i),
-          ...(st ? [budgetChip(st), mergeChip(st)] : []),
+          ...(st ? [budgetChip(st), status.kind === "waiting-pr" ? undefined : prChip(st), mergeChip(st)] : []),
           presenceChip(i),
         ].filter((x): x is HTMLElement => !!x);
         factsInfo.replaceChildren(...infoChips);
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/rail.test.ts test/run-setup.test.ts test/strip.test.ts && npx tsc --noEmit`
Expected: PASS. 183 passed.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/preview/page.ts web/src/app.css web/src/rail.ts web/src/railpane.ts web/src/room.ts web/src/run-setup.ts web/src/strip.ts web/test/rail.test.ts web/test/run-setup.test.ts web/test/strip.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): link the pull request in the band and the path, and name the model that served"
```

### Task 14: One menu per message on touch, and headings under the page's

M20 second half, M21. A message's highest heading becomes `h3` and the others keep their order. Settings pages that render a document call `markdown` without the new parameter and change nothing.

**Files:**
- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/chat.ts`
- Modify: `web/src/render.ts`
- Modify: `web/src/team-panel.ts`
- Modify: `web/test/chat.test.ts`
- Modify: `web/test/polish.test.ts`
- Modify: `web/test/render.test.ts`

**Interfaces:**
- Consumes: nothing new
- Produces: `render.ts` `markdown(src: string, top?: number): HTMLElement`

- [ ] **Step 1: Write the failing test**

````diff
# web/test/chat.test.ts
--- a/web/test/chat.test.ts
+++ b/web/test/chat.test.ts
@@ -274,6 +274,29 @@ describe("ChatView noise rules (U7)", () => {
     (buttons[0] as HTMLButtonElement).click();
     expect(forks).toEqual([1]);
   });
+  // On touch the row's acts fold behind one button (app.css shows it there only).
+  it("opens a message's acts from its menu button, and closes them on a choice, Escape or a press elsewhere", () => {
+    const forks: number[] = [];
+    const { el, view } = mount((seq) => forks.push(seq));
+    document.body.replaceChildren(el);
+    view.apply(ev(7, "message", { kind: "chat", text: "hi", delivery: "none" }));
+    const more = el.querySelector<HTMLButtonElement>(".row-tools > .row-more")!;
+    const bar = more.parentElement!;
+    const open = () => [bar.hasAttribute("data-open"), more.getAttribute("aria-expanded")];
+    expect(more.getAttribute("aria-label")).toBe("More for message 7");
+    expect(open()).toEqual([false, "false"]);
+    more.click();
+    expect(open()).toEqual([true, "true"]);
+    more.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
+    expect(open()).toEqual([false, "false"]);
+    more.click();
+    document.body.dispatchEvent(new Event("pointerdown", { bubbles: true }));
+    expect(open()).toEqual([false, "false"]);
+    more.click();
+    el.querySelector<HTMLButtonElement>(".fork-here")!.click();
+    expect(forks).toEqual([7]);
+    expect(open()).toEqual([false, "false"]);
+  });
   it("names the actor as role · id after its role's glyph, and 'you' for the viewer", () => {
     const { el, view } = mount(undefined, "human:291847362183");
     view.apply(ev(1, "message", { kind: "chat", text: "hi", delivery: "none" }, { kind: "agent", id: "agent:ikely2yk", role: "implementer" }));
````

````diff
# web/test/polish.test.ts
--- a/web/test/polish.test.ts
+++ b/web/test/polish.test.ts
@@ -187,18 +187,15 @@ describe("fork here on touch screens", () => {
     expect(bar).toMatch(/visibility:\s*visible/);
     expect(bar).toMatch(/pointer-events:\s*auto/);
   });
-  it("is drawn quiet on touch: no border, background or shadow, muted small text", () => {
-    const b = decl(touch, ".row-tools .fork-here");
-    expect(b).toMatch(/border:\s*(0|none)/);
-    expect(b).toMatch(/background:\s*none|background:\s*transparent/);
-    expect(b).toMatch(/box-shadow:\s*none/);
-    expect(b).toMatch(/color:\s*var\(--muted-foreground\)/);
-    expect(b).toMatch(/font-size:\s*var\(--text-small\)/);
-    expect(b).not.toMatch(/min-height:\s*[1-9]/);
-  });
-  it("gets its 44 px hit area from ::after, not from visible padding", () => {
-    const a = decl(touch, ".row-tools .fork-here::after");
-    expect(a).toMatch(/inset:\s*-12px\s+-8px/);
+  it("folds behind one 44 px button on touch, and shows no such button elsewhere", () => {
+    expect(decl(outside, ".row-more")).toMatch(/display:\s*none/);
+    const more = decl(touch, ".row-more");
+    expect(more).toMatch(/width:\s*44px/);
+    expect(more).toMatch(/height:\s*44px/);
+    expect(decl(touch, ".row-tools:not([data-open]) > :not(.row-more)")).toMatch(/display:\s*none/);
+  });
+  it("hides the keyboard's hints", () => {
+    expect(decl(touch, ".view-key, .composer .keys, .page-dock[data-rest] .composer-slash, .keys-button")).toMatch(/display:\s*none/);
   });
 });
 
````

````diff
# web/test/render.test.ts
--- a/web/test/render.test.ts
+++ b/web/test/render.test.ts
@@ -1,7 +1,7 @@
 import { readdirSync, readFileSync } from "node:fs";
 import { join } from "node:path";
 import { describe, expect, it } from "vitest";
-import { renderEvent } from "../src/render";
+import { markdown, renderEvent } from "../src/render";
 
 const ev = (type: string, payload: unknown, actorId = "agent:7f3cq2xz") => ({
   v: 1, id: "x", seq: 3, roomId: "3kq7x2ma", actor: { kind: "agent", id: actorId, role: "reviewer" },
@@ -120,10 +120,24 @@ describe("renderEvent (T10)", () => {
     expect(p.querySelector(".change")?.textContent).toBe("human:b · role_changed · collaborator");
     for (const row of [h, d, p]) expect(row.querySelector("pre.raw")).toBeNull();
   });
+  // The page's own outline is h1 and h2: what an agent wrote never joins it.
+  it.each([
+    ["# A\n\n## B\n\n### C", ["H3 A", "H4 B", "H5 C"]],
+    ["### A\n\n#### B", ["H3 A", "H4 B"]],
+    ["## A\n\n###### B", ["H3 A", "H6 B"]],
+    ["Title\n=====\n\n### C\n\n##### D", ["H3 Title", "H5 C", "H6 D"]],
+  ])("starts an agent's headings at h3, their order kept: %#", (src, want) => {
+    const got = (root: HTMLElement) => [...root.querySelectorAll("h1, h2, h3, h4, h5, h6")].map((h) => `${h.tagName} ${h.textContent}`);
+    expect(got(markdown(src, 3))).toEqual(want);
+    expect(got(chat(src))).toEqual(want);
+  });
+  it("leaves a document's own headings alone", () => {
+    expect(markdown("# A").querySelector("h1")).not.toBeNull();
+  });
   it("keeps markdown's structure", () => {
     const el = chat("# T\n\n- a\n- `b`\n\n```\n<i>c</i>\n```\n\n> q");
     inert(el);
-    expect(el.querySelector("h1")?.textContent).toBe("T");
+    expect(el.querySelector("h3")?.textContent).toBe("T");
     expect(el.querySelectorAll("li")).toHaveLength(2);
     expect(el.querySelector("li code")?.textContent).toBe("b");
     expect(el.querySelector("pre code")?.textContent).toBe("<i>c</i>\n");
````

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/chat.test.ts test/polish.test.ts test/render.test.ts`
Expected: FAIL. 7 failed, 187 passed.

- [ ] **Step 3: Write the code**

```diff
# web/DESIGN.md
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -516,6 +516,10 @@ field (a radio or a button is not one), the new view announced politely.
   160 characters, at most one every 2 s, the latest one winning; never a tool row, plumbing, the
   replayed history or the viewer's own message, and never the status (the band's twin says it).
 
+- An agent's headings start at `h3`, their order kept, so they never join the page's own outline.
+- On touch each message has one "⋯" button that opens its acts ("fork here", "Remember this"); with a
+  mouse they show on hover and focus. A touch screen shows no keyboard hints.
+
 ### Keyboard
 The room page's single keys (`shortcuts.ts`), none with Ctrl, Meta or Alt (Shift is how `?` is
 typed), none while focus is in a text field, a select or an editable element, none inside an open
```

```diff
# web/src/app.css
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1044,19 +1044,22 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .manifest pre { background: var(--muted); padding: 8px; border-radius: 6px; }
 .new-room { padding: 8px 16px; } .new-room .notice { color: var(--destructive); }
 .fork-here { font-size: var(--text-small); padding: 0 6px; }
+.row-more { display: none; }
 /* U7: fork here sits in a toolbar beside a message or a handoff, shown on hover and focus. */
 .row { position: relative; max-width: var(--log-w); }
 .row-tools { position: absolute; right: -4px; top: 0; opacity: 0; visibility: hidden; pointer-events: none; transition-property: opacity, visibility; transition-duration: 150ms; transition-timing-function: ease-out; }
 .row:hover .row-tools, .row:focus-within .row-tools { opacity: 1; visibility: visible; pointer-events: auto; }
-/* No hover, no reveal: on touch the control stays visible, in the flow under the row where it
-   cannot cover the timestamp, and is a full 44 px target. */
+/* No hover, no reveal: on touch one button per message stays visible, in the flow under the row where
+   it cannot cover the timestamp, and opens the row's acts. */
 @media (hover: none), (pointer: coarse) {
   .row-tools { position: static; opacity: 1; visibility: visible; pointer-events: auto; text-align: right; }
-  .row-tools { margin-top: -2px; }
-  .row-tools .fork-here { border: 0; background: none; box-shadow: none; color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); height: 20px; min-height: 0; padding: 0 8px; }
-  .row-tools .fork-here:hover { box-shadow: none; text-decoration: underline; }
-  /* 20 px visible + 12 px each way = 44 px, over the row's own inert space. */
-  .row-tools .fork-here::after { inset: -12px -8px; }
+  .row-tools { display: flex; justify-content: flex-end; align-items: center; gap: 8px; }
+  /* The 44 px target overlaps the space between two rows, so the menu adds no height of its own. */
+  .row-more { display: inline-flex; align-items: center; justify-content: center; width: 44px; height: 44px; margin: -12px 0; padding: 0; border: 0; background: none; box-shadow: none; color: var(--muted-foreground); }
+  .row-tools:not([data-open]) > :not(.row-more) { display: none; }
+  .row-tools[data-open] > :not(.row-more) { order: -1; min-height: var(--hit); padding: 0 12px; }
+  /* No keyboard to hint at. */
+  .view-key, .composer .keys, .page-dock[data-rest] .composer-slash, .keys-button { display: none; }
 }
 .fork { padding: 8px 16px; border-top: 1px solid var(--border); background: var(--background); }
 .fork form { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
```

```diff
# web/src/chat.ts
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -243,7 +243,7 @@ function bubble(ev: RoomEvent, clips: Clips, you?: string): HTMLElement {
   }
   head.append(time(ev.ts));
   const body = el("div", "bubble");
-  const text = markdown(String(p.text ?? ""));
+  const text = markdown(String(p.text ?? ""), 3);
   body.append(text);
   const kind = briefKind(ev);
   if (kind) {
@@ -506,7 +506,7 @@ function handoff(ev: RoomEvent): HTMLElement {
   box.dataset.seq = String(ev.seq);
   const line = el("div", "sys", `${handoffHead(p)}${p.branch ? " · " + p.branch : ""}`);
   line.append(time(ev.ts));
-  box.append(line, markdown(String(p.summary ?? "")));
+  box.append(line, markdown(String(p.summary ?? ""), 3));
   return box;
 }
 
@@ -656,6 +656,25 @@ function refreshStep(step: HTMLElement) {
 // ChatView holds the log as a conversation, newest rows last. A resume can
 // resend a seq: the row is replaced in place. A tool_call's row is re-rendered
 // when its result or a decision lands, so a result never doubles its call.
+// moreButton opens bar's acts on a touch screen, where they would else stand under every message
+// (app.css shows the button there only). A choice, Escape or a press elsewhere closes them.
+function moreButton(bar: HTMLElement, seq: number): HTMLElement {
+  const b = el("button", "row-more", "⋯") as HTMLButtonElement;
+  b.type = "button";
+  b.setAttribute("aria-label", `More for message ${seq}`);
+  const elsewhere = (e: Event) => { if (!bar.contains(e.target as Node)) set(false); };
+  const set = (open: boolean) => {
+    bar.toggleAttribute("data-open", open);
+    b.setAttribute("aria-expanded", String(open));
+    if (open) document.addEventListener("pointerdown", elsewhere);
+    else document.removeEventListener("pointerdown", elsewhere);
+  };
+  set(false);
+  bar.addEventListener("click", (e) => { set(e.target === b && !bar.hasAttribute("data-open")); });
+  bar.addEventListener("keydown", (e) => { if (e.key === "Escape" && bar.hasAttribute("data-open")) { e.stopPropagation(); set(false); b.focus(); } });
+  return b;
+}
+
 export class ChatView {
   private rows = new Map<number, HTMLElement>();
   private seqs: number[] = [];
@@ -802,7 +821,7 @@ export class ChatView {
     b.setAttribute("aria-label", `fork here, at #${seq}`);
     b.onclick = () => fork(seq);
     const bar = el("div", "row-tools");
-    bar.append(b);
+    bar.append(moreButton(bar, seq), b);
     const wrap = el("div", "row");
     wrap.append(row, bar);
     return wrap;
```

```diff
# web/src/render.ts
--- a/web/src/render.ts
+++ b/web/src/render.ts
@@ -97,10 +97,18 @@ function build(tokens: Token[], root: HTMLElement) {
   }
 }
 
-// markdown renders untrusted markdown into a fresh element.
-export function markdown(src: string): HTMLElement {
+const heading = (t: Token) => (t.type === "heading_open" || t.type === "heading_close" ? Number(t.tag.slice(1)) : 0);
+
+// markdown renders untrusted markdown into a fresh element. top, when set, is the level its highest
+// heading takes, the others below it in their order: a message's headings stay under the page's.
+export function markdown(src: string, top?: number): HTMLElement {
   const body = el("div", "md");
-  build(md.parse(src, {}), body);
+  const tokens = md.parse(src, {});
+  if (top) {
+    const first = Math.min(...tokens.map(heading).filter(Boolean));
+    for (const t of tokens) if (heading(t)) t.tag = `h${Math.min(6, heading(t) - first + top)}`;
+  }
+  build(tokens, body);
   return body;
 }
 
@@ -154,7 +162,7 @@ export function renderEvent(ev: RoomEvent): HTMLElement {
         if (kind) head.append(kind);
       }
       if (p.kind === "review_verdict") row.append(el("div", `verdict verdict-${cls(p.verdict)}`, `verdict: ${p.verdict}`));
-      row.append(markdown(String(p.text ?? "")));
+      row.append(markdown(String(p.text ?? ""), 3));
       break;
     case "tool_call": {
       const d = el("details", "tool");
@@ -176,7 +184,7 @@ export function renderEvent(ev: RoomEvent): HTMLElement {
       row.append(el("div", `decision decision-${cls(p.decision)}`, [p.decision, p.reason ?? ""].filter(Boolean).join(" · ")));
       break;
     case "handoff": // the summary is the agent's: untrusted markdown (T10)
-      row.append(el("div", "handoff-head", handoffHead(p)), markdown(String(p.summary ?? "")));
+      row.append(el("div", "handoff-head", handoffHead(p)), markdown(String(p.summary ?? ""), 3));
       break;
     case "driver":
       row.append(el("div", "change", `${p.from ?? "?"} → ${p.to ?? "?"}${p.reason ? " · " + p.reason : ""}`));
```

```diff
# web/src/team-panel.ts
--- a/web/src/team-panel.ts
+++ b/web/src/team-panel.ts
@@ -256,7 +256,7 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
     head.append(ts);
 
     const body = el("div", { className: "team-msg-body" });
-    const md = markdown(plainText);
+    const md = markdown(plainText, 3);
     highlightMentions(md);
     body.append(md);
 
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/chat.test.ts test/polish.test.ts test/render.test.ts && npx tsc --noEmit`
Expected: PASS. 194 passed.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/chat.ts web/src/render.ts web/src/team-panel.ts web/test/chat.test.ts web/test/polish.test.ts web/test/render.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): fold a message's acts on touch, and keep its headings under the page's"
```

### Task 15: A refused team comment says so beside its own Send

M22. The draft is kept in `sessionStorage` under `maku.team-draft.<room>`, apart from the agent's box, until the broker accepts it.

**Files:**
- Modify: `web/src/room.ts`
- Modify: `web/src/team-panel.ts`
- Modify: `web/test/room.test.ts`
- Modify: `web/test/team-panel.test.ts`

**Interfaces:**
- Consumes: `rejection`, `lostAct` (existing)
- Produces: nothing new

- [ ] **Step 1: Write the failing test**

```diff
# web/test/room.test.ts
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -1634,6 +1634,9 @@ describe("the room page", () => {
     teamBox.dispatchEvent(new Event("input", { bubbles: true }));
     p.app.querySelector<HTMLButtonElement>('button[data-act="team_comment"]')!.click();
     expect(p.last().sent.at(-1)).toMatchObject({ type: "act", action: { kind: "team_comment", text: "Looks good" } });
+    p.last().recv({ type: "ack", clientSeq: (p.last().sent.at(-1) as { clientSeq: number }).clientSeq, rejected: "conflict" });
+    expect(p.app.querySelector(".team-notice")!.textContent).toBe("The room changed at the same moment. Retry.");
+    expect(p.app.querySelector(".act-notice")!.textContent).toBe(""); // said once, where it was sent
   });
 
   it("opens the Team tab automatically when landing on #team", async () => {
```

```diff
# web/test/team-panel.test.ts
--- a/web/test/team-panel.test.ts
+++ b/web/test/team-panel.test.ts
@@ -78,7 +78,7 @@ function setup(o: {
   return { panel, state, snap, who, sent, promoted, counts, fetched, textarea, sendBtn };
 }
 
-afterEach(() => { document.body.replaceChildren(); });
+afterEach(() => { document.body.replaceChildren(); sessionStorage.clear(); });
 
 describe("TeamPanel rendering", () => {
   it("renders team_comment with author (@login or you), optional via chip, safe mentions, and timestamp", () => {
@@ -195,6 +195,38 @@ describe("TeamPanel composer and permissions (D4, D5)", () => {
     expect(shown(w.sendBtn)).toBe(false);
   });
 
+  const type = (w: ReturnType<typeof setup>, text: string) => { w.textarea.value = text; w.textarea.dispatchEvent(new Event("input", { bubbles: true })); };
+  const said = (w: ReturnType<typeof setup>) => w.sendBtn.closest(".team-actions")!.querySelector(".team-notice")!.textContent;
+
+  it("says beside its Send why a comment was refused, keeps it, and stops saying so once it is edited", () => {
+    const w = setup();
+    type(w, "Ship it");
+    w.sendBtn.click();
+    w.panel.onAck({ type: "ack", clientSeq: w.sent[0].clientSeq, rejected: "bad_action" });
+    expect(said(w)).toBe("The broker refused the comment: it is empty, over 16 KiB, or contains disallowed characters.");
+    expect([w.textarea.value, w.sendBtn.disabled]).toEqual(["Ship it", false]);
+    type(w, "Ship it.");
+    expect(said(w)).toBe("");
+  });
+  it("says so when the connection drops before the answer", () => {
+    const w = setup();
+    type(w, "Ship it");
+    w.sendBtn.click();
+    w.panel.setLive(false);
+    expect(said(w)).toBe("The connection dropped before the broker answered: check the log before retrying.");
+    expect(w.textarea.value).toBe("Ship it");
+  });
+  it("keeps the draft through a reload, per room, until it is sent", () => {
+    type(setup(), "Half a thou");
+    const w = setup();
+    expect(w.textarea.value).toBe("Half a thou");
+    expect(sessionStorage.getItem("maku.draft.3kq7x2ma")).toBeNull(); // not the agent's box
+    w.sendBtn.click();
+    expect(setup().textarea.value).toBe("Half a thou"); // not sent until the broker says so
+    w.panel.onAck({ type: "ack", clientSeq: w.sent[0].clientSeq, seq: 5 });
+    expect(setup().textarea.value).toBe("");
+  });
+
   it("shows Use as agent note ONLY for Collaborator+ on open rooms and calls onPromote without auto-sending", () => {
     const watcher = setup({ who: you("human:carol", "watcher") });
     watcher.panel.apply(comment(1, "human:bob", "Bump timeout to 30s"));
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/room.test.ts test/team-panel.test.ts`
Expected: FAIL. 4 failed, 101 passed.

- [ ] **Step 3: Write the code**

```diff
# web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -623,7 +623,9 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     },
     onAck: (f) => {
       const kind = pending.ack(f);
-      if (f.rejected) sayAct(rejection(f.rejected, kind)); else clearAct();
+      // A refused team comment is told beside its own Send (team-panel.ts), not in the dock.
+      if (!f.rejected) clearAct();
+      else if (kind !== "team_comment") sayAct(rejection(f.rejected, kind));
       controls?.onAck(f);
       composer?.onAck(f);
       team.onAck(f);
```

```diff
# web/src/team-panel.ts
--- a/web/src/team-panel.ts
+++ b/web/src/team-panel.ts
@@ -8,7 +8,8 @@
 import { fetchParticipants } from "./api";
 import { actorName, idTail } from "./chat";
 import type { Frame, RoomEvent, Snapshot } from "./conn";
-import { act, button, el, maxMessageBytes, messageSize, named, type Sender } from "./controls";
+import { act, button, el, maxMessageBytes, messageSize, named, rejection, type Sender } from "./controls";
+import { lostAct } from "./pending";
 import { markdown } from "./render";
 import type { RoomState } from "./room-state";
 import { safeLink, type Summary } from "./summary";
@@ -184,6 +185,12 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
   let live = true;
   let over: "" | "bytes" | "frame" = "";
   let sent = { seq: 0, text: "" };
+  // The draft, as the agent's box keeps its own: this tab only, a reload keeps it, closing forgets it.
+  const draft = `maku.team-draft.${o.roomId}`;
+  const keep = () => {
+    try { if (textarea.value) sessionStorage.setItem(draft, textarea.value); else sessionStorage.removeItem(draft); } catch { /* the draft stays in the field */ }
+  };
+  try { textarea.value = sessionStorage.getItem(draft) ?? ""; } catch { /* no draft */ }
 
   const canPromote = () => {
     const role = o.you()?.role;
@@ -334,6 +341,7 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
     textarea.value = `${before}${inserted}${after}`;
     const caret = before.length + inserted.length;
     textarea.selectionStart = textarea.selectionEnd = caret;
+    keep();
     closeMentions();
     measure();
     textarea.focus();
@@ -412,6 +420,8 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
   };
 
   textarea.oninput = () => {
+    notice.textContent = ""; // what it said was of the text before
+    keep();
     measure();
     updateMentions();
   };
@@ -502,8 +512,10 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
     refresh,
     onAck(f: Frame) {
       if (!f.clientSeq || f.clientSeq !== sent.seq) return;
-      if (!f.rejected && textarea.value === sent.text) {
+      if (f.rejected) notice.textContent = rejection(f.rejected, "team_comment");
+      else if (textarea.value === sent.text) {
         textarea.value = "";
+        keep();
         measure();
       }
       sent = { seq: 0, text: "" };
@@ -511,7 +523,10 @@ export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
     },
     setLive(on: boolean) {
       live = on;
-      if (!on) sent = { seq: 0, text: "" };
+      if (!on) {
+        if (sent.seq) notice.textContent = lostAct;
+        sent = { seq: 0, text: "" };
+      }
       syncSend();
     },
     onOpen() {
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/room.test.ts test/team-panel.test.ts && npx tsc --noEmit`
Expected: PASS. 105 passed.

- [ ] **Step 5: Commit**

```bash
git add web/src/room.ts web/src/team-panel.ts web/test/room.test.ts web/test/team-panel.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): say beside its Send why a team comment was refused, and keep its draft"
```

## Pull request 5: cloud checks

### Task 16: A request and a result carry the check's name

M26. `capwire.LookupOperation` already holds the words. The broker and the factory send them, so the page keeps no copy of the table. Both fields are optional.

**Files:**
- Modify: `internal/capwire/actions.go`
- Modify: `internal/factory/api/capabilities.go`
- Modify: `internal/factory/api/capabilities_test.go`
- Modify: `internal/summary/capabilities_test.go`
- Modify: `internal/summary/summary.go`

**Interfaces:**
- Consumes: `capwire.LookupOperation(op string)` (existing)
- Produces: `capwire.GrantView.ActionLabel`, `summary.CapabilityFinding.ActionLabel` (`json:"actionLabel,omitempty"`)

- [ ] **Step 1: Write the failing test**

```diff
# internal/factory/api/capabilities_test.go
--- a/internal/factory/api/capabilities_test.go
+++ b/internal/factory/api/capabilities_test.go
@@ -363,6 +363,9 @@ func TestCapabilityAPIReviewFlowPendingInboxAndCancelHook(t *testing.T) {
 		t.Fatalf("expected pending grant, got %+v", reqView.Receipt)
 	}
 	grantID := reqView.Receipt.ID
+	if len(reqView.Grants) != 1 || reqView.Grants[0].ActionLabel != "Investigate database health" {
+		t.Fatalf("grants %+v: want the check's name on the grant", reqView.Grants)
+	}
 
 	// GET /v1/capabilities/pending shows item to Carol (reviewer), not Alice (requester) or Bob.
 	fetchPending := func(token string) []capwire.PendingReview {
```

```diff
# internal/summary/capabilities_test.go
--- a/internal/summary/capabilities_test.go
+++ b/internal/summary/capabilities_test.go
@@ -69,6 +69,9 @@ func TestCapabilityFindingFoldBrokerOnly(t *testing.T) {
 		},
 	})
 
+	if got := st.Capabilities[0].ActionLabel; got != "Investigate database health" {
+		t.Fatalf("action label %q: the page names the check, never its operation code", got)
+	}
 	cloned := st.Clone()
 	if len(cloned.Capabilities) != 1 {
 		t.Fatalf("folded capabilities = %d, want 1 (agent forgery must be ignored)", len(cloned.Capabilities))
```

- [ ] **Step 2: Run it, and see it fail**

Run: `go test ./internal/capwire/ ./internal/summary/ ./internal/roomview/ ./internal/humanapi/ ./internal/factory/api/ -count=1`
Expected: FAIL. `ActionLabel undefined` for `summary.CapabilityFinding` and for `capwire.GrantView`.

- [ ] **Step 3: Write the code**

```diff
# internal/capwire/actions.go
--- a/internal/capwire/actions.go
+++ b/internal/capwire/actions.go
@@ -66,6 +66,8 @@ type GrantView struct {
 	RejectPreview  *Action   `json:"rejectPreview,omitempty"`
 	LatestStatus   string    `json:"latestStatus,omitempty"`
 	LatestReason   string    `json:"latestReason,omitempty"`
+	// ActionLabel names the check in words (LookupOperation), as ActionItem's does.
+	ActionLabel string `json:"actionLabel,omitempty"`
 }
 
 // View is the server-computed capability view returned to the room UI.
```

```diff
# internal/factory/api/capabilities.go
--- a/internal/factory/api/capabilities.go
+++ b/internal/factory/api/capabilities.go
@@ -613,7 +613,9 @@ func (s *Server) buildCapabilityView(
 		if !canReq && !canRev && !isOwn {
 			continue
 		}
+		opSpec, _ := capwire.LookupOperation(rec.Grant.Scope.Operation)
 		gv := capwire.GrantView{
+			ActionLabel: opSpec.ActionLabel,
 			GrantID:     rec.Receipt.ID,
 			BindingID:   rec.Grant.Scope.BindingID,
 			Operation:   rec.Grant.Scope.Operation,
```

```diff
# internal/summary/summary.go
--- a/internal/summary/summary.go
+++ b/internal/summary/summary.go
@@ -14,6 +14,7 @@ import (
 	"strings"
 	"time"
 
+	"github.com/Smana/maku/internal/capwire"
 	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/policy/matrix"
 	"github.com/Smana/maku/internal/projectwire"
@@ -176,6 +177,8 @@ type CapabilityFinding struct {
 	Environment string    `json:"environment"`
 	Status      string    `json:"status"`
 	Sentence    string    `json:"sentence"`
+	// ActionLabel names the check in words; absent for an operation this broker does not know.
+	ActionLabel string `json:"actionLabel,omitempty"`
 }
 
 // QueuedNote is a note still queued for the room's next run: the developer's words, stored redacted.
@@ -427,6 +430,7 @@ func (st *State) Add(evs []envelope.Event) {
 				// Only broker-originated release events are trusted; agent bridges cannot forge findings.
 				if ev.Origin == envelope.OriginBroker && m.CapabilityFinding != nil {
 					f := m.CapabilityFinding
+					op, _ := capwire.LookupOperation(f.Operation)
 					st.Capabilities = append(st.Capabilities, CapabilityFinding{
 						Seq:         ev.Seq,
 						At:          ev.TS,
@@ -438,6 +442,7 @@ func (st *State) Add(evs []envelope.Event) {
 						Environment: f.Environment,
 						Status:      f.Status,
 						Sentence:    m.Text,
+						ActionLabel: op.ActionLabel,
 					})
 					if len(st.Capabilities) > maxNotes {
 						st.Capabilities = st.Capabilities[len(st.Capabilities)-maxNotes:]
```

- [ ] **Step 4: Run it, and see it pass**

Run: `go test ./internal/capwire/ ./internal/summary/ ./internal/roomview/ ./internal/humanapi/ ./internal/factory/api/ -count=1`
Expected: PASS. `ok` for every package.

- [ ] **Step 5: Commit**

```bash
git add internal/capwire/actions.go internal/factory/api/capabilities.go internal/factory/api/capabilities_test.go internal/summary/capabilities_test.go internal/summary/summary.go
git commit -m "feat(rooms): name a cloud check in words on its request and its result"
```

### Task 17: One row per check

M23 to M29. The panel is rewritten on top of #1151. Its new test (newest first, times, finished requests hidden) passes unchanged, and so do the six older ones. Rows are drawn again on each answer, with open folds and focus put back by key. A signed preview is only reachable through a button of the current rows: a button taken off the page does nothing.

**Files:**
- Modify: `web/DESIGN.md`
- Create: `web/preview/check-fixtures.ts`
- Modify: `web/preview/full.ts`
- Modify: `web/preview/page.ts`
- Modify: `web/src/api.ts`
- Modify: `web/src/app.css`
- Modify: `web/src/room-capabilities.ts`
- Modify: `web/src/room.ts`
- Modify: `web/src/summary.ts`
- Modify: `web/test/room-capabilities.test.ts`
- Modify: `website/content/docs/install/external-capabilities.md`

**Interfaces:**
- Consumes: `actionLabel` (Task 16); `personName`, `absoluteTime`, `plural`, `reasonText`, `renderFetchError` (Needs)
- Produces: `api.ts` `CapabilityError` with `status`; the controller gains `tick(now: number): void`; `mountCapabilities` takes an optional `name(sub)`

- [ ] **Step 1: Write the failing test**

```diff
# web/test/room-capabilities.test.ts
--- a/web/test/room-capabilities.test.ts
+++ b/web/test/room-capabilities.test.ts
@@ -1,9 +1,10 @@
 // SPDX-License-Identifier: Apache-2.0
 
-import { describe, expect, it, vi } from "vitest";
-import type { CapabilityView } from "../src/api";
+import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import type { CapabilityActionItem, CapabilityGrantView, CapabilityView } from "../src/api";
 import { mountCapabilities } from "../src/room-capabilities";
 import { needCard, needType } from "../src/needs";
+import type { CapabilityFinding } from "../src/summary";
 
 function jsonResp(body: unknown, status = 200): Response {
   return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
@@ -289,3 +290,202 @@ describe("room capabilities panel", () => {
     expect(findingCards[0].querySelector("time.cap-time")?.getAttribute("datetime")).toBe("2026-12-24T17:15:00.000Z");
   });
 });
+
+describe("cloud checks, one row per check", () => {
+  const NOW = new Date(2026, 11, 24, 17, 20);
+  beforeEach(() => { vi.useFakeTimers({ now: NOW, toFake: ["Date"] }); });
+  afterEach(() => { vi.useRealTimers(); document.body.replaceChildren(); });
+  const at = (h: number, m: number) => new Date(2026, 11, 24, h, m).toISOString();
+
+  const LOGS = { bindingID: "logs-v1", operation: "logs.read", target: "shop-logs", environment: "staging", actionLabel: "Check application logs" };
+  const PLAN = { bindingID: "plan-v1", operation: "infra.plan", target: "shop-plan", environment: "staging", actionLabel: "Run infrastructure plan" };
+  const DB = { bindingID: "db-v1", operation: "database.health", target: "shop-db", environment: "staging", actionLabel: "Investigate database health" };
+  type Check = typeof LOGS;
+  const action = (c: Check, extra: Partial<CapabilityActionItem> = {}): CapabilityActionItem => ({
+    ...c, approval: "preauthorized", summary: `Read ${c.target}.`, audience: "room-history-v1",
+    preview: { kind: "request", bindingID: c.bindingID, requestID: `req-${c.bindingID}`, proof: `proof-${c.bindingID}` }, ...extra });
+  const grant = (c: Check, id: string, extra: Partial<CapabilityGrantView> = {}): CapabilityGrantView => ({
+    ...c, grantID: id, state: "pending", version: 1, callsSpent: 0, maxCalls: 1, requestedBy: "314159265358", audience: "room-history-v1",
+    scopeDigest: "0123456789abcdef0123456789abcdef", inputDigest: "fedcba9876543210", expiresAt: at(17, 32), ...extra });
+  const forMe = { canApprove: true, canStop: true, approvePreview: { kind: "approve", proof: "pa" }, rejectPreview: { kind: "reject", proof: "pr" } } as Partial<CapabilityGrantView>;
+  let seq = 0;
+  const finding = (c: Check, time: string, status: string, sentence: string): CapabilityFinding => ({
+    ...c, seq: ++seq, at: time, grantID: `g${seq}`, operationID: `op${seq}`, status, sentence: `${c.target}: ${sentence}` });
+
+  async function panel(view: Partial<CapabilityView>, findings: CapabilityFinding[] = [], respond?: (kind: string) => Response | Promise<Response>) {
+    const host = document.createElement("section");
+    document.body.replaceChildren(host);
+    const get = vi.fn(async (_url: RequestInfo | URL, init?: RequestInit) => {
+      const kind = (JSON.parse(String(init?.body)) as { kind: string }).kind;
+      return (await respond?.(kind)) ?? jsonResp({ actions: [], grants: [], ...view });
+    });
+    const ctrl = mountCapabilities(host, "r1234567", { get: get as unknown as typeof fetch, name: (sub) => (sub === "314159265358" ? "@lea" : "you") });
+    ctrl.setFindings(findings);
+    await ctrl.refresh("human:me|collaborator|human:me|Open");
+    const fold = () => host.querySelector<HTMLDetailsElement>(".cap-panel")!;
+    const rows = () => [...host.querySelectorAll<HTMLElement>(".cap-row")];
+    const act = (name: string) => host.querySelector<HTMLButtonElement>(`button[data-act="${name}"]`)!;
+    return { host, ctrl, get, fold, rows, act, line: () => host.querySelector(".cap-panel > summary")!.textContent };
+  }
+
+  it("folds two runs of one check into its row, the newest shown and the earlier one behind it", async () => {
+    const p = await panel({ actions: [action(LOGS)] }, [
+      finding(LOGS, at(16, 52), "normal", "no error spike detected."),
+      finding(LOGS, at(17, 14), "normal", "no error spike detected."),
+    ]);
+    expect(p.rows()).toHaveLength(1);
+    const row = p.rows()[0];
+    expect(row.querySelector(".cap-name")!.textContent).toBe("Application logs");
+    expect(row.querySelector(".cap-latest")!.textContent).toBe("Normal · no error spike detected. · 17:14");
+    const earlier = row.querySelector<HTMLDetailsElement>("details.cap-earlier")!;
+    expect(earlier.open).toBe(false);
+    expect(earlier.querySelector("summary")!.textContent).toBe("1 earlier result");
+    expect(earlier.querySelector("li")!.textContent).toContain("16:52");
+    expect(p.act("cap-run").textContent).toBe("Check again");
+    expect(p.act("cap-run").classList.contains("primary")).toBe(false);
+  });
+
+  it("is one closed line while nothing needs a look, and still counts what had no data", async () => {
+    const quiet = await panel({ actions: [action(LOGS), action(DB)] }, [
+      finding(DB, at(16, 52), "no_data", "no metric."), finding(LOGS, at(17, 14), "normal", "no error spike."),
+    ]);
+    expect([quiet.fold().open, quiet.line()]).toEqual([false, "Cloud checks · 2 checks, nothing abnormal, 1 with no data · last 17:14"]);
+    const unused = await panel({ actions: [action(LOGS)] });
+    expect([unused.fold().open, unused.line()]).toEqual([false, "Cloud checks · 1 check, not run yet"]);
+  });
+
+  it.each<[string, Partial<CapabilityView>, string | undefined, string]>([
+    ["a review waits for the viewer", { grants: [grant(PLAN, "g_wait", forMe)] }, undefined, "Cloud checks · 1 waits for you"],
+    ["a check is running", { grants: [grant(PLAN, "g_run", { state: "active", latestStatus: "reserved", canStop: true })] }, undefined, "Cloud checks · 1 running"],
+    ["the latest result is abnormal", {}, "errors_detected", "Cloud checks · 1 abnormal · last 17:14"],
+    ["the latest result is a status this page does not know", {}, "half_broken", "Cloud checks · 1 abnormal · last 17:14"],
+  ])("opens by itself when %s", async (_name, view, status, line) => {
+    const p = await panel(view, status ? [finding(LOGS, at(17, 14), status, "x")] : []);
+    expect([p.fold().open, p.line()]).toEqual([true, line]);
+  });
+
+  it("stays closed for a review that waits for somebody else", async () => {
+    const p = await panel({ grants: [grant(PLAN, "g_mine", { requestedBy: "me", canStop: true })] });
+    expect([p.fold().open, p.line()]).toEqual([false, "Cloud checks · 1 waits for a reviewer"]);
+    expect(p.rows()[0].textContent).toContain("You asked to run this on shop-plan. A reviewer has to approve it.");
+    expect(p.act("cap-stop").textContent).toBe("Stop this check");
+  });
+
+  it("orders rows: waiting for the viewer, running, abnormal, the rest", async () => {
+    const p = await panel({
+      actions: [action(LOGS)],
+      grants: [grant(DB, "g_run", { state: "active", latestStatus: "reserved" }), grant(PLAN, "g_wait", forMe)],
+    }, [finding(LOGS, at(17, 0), "normal", "ok"), finding({ ...LOGS, target: "pay-logs" }, at(17, 1), "errors_detected", "12 errors")]);
+    expect(p.rows().map((r) => r.querySelector(".cap-name")!.textContent)).toEqual(["Infrastructure plan", "Database health", "Application logs", "Application logs"]);
+    expect(p.rows()[2].textContent).toContain("12 errors");
+  });
+
+  it("says a request in words, its expiry as a wait, and keeps identifiers under Details", async () => {
+    const p = await panel({ grants: [grant(PLAN, "g_wait", forMe)] });
+    const row = p.rows()[0];
+    const details = row.querySelector("details.cap-details")!;
+    expect(details.textContent).toContain("0123456789abcdef");
+    const words = row.textContent!.replace(details.textContent!, "");
+    expect(words).toContain("@lea asked to run this on shop-plan.");
+    expect(words).toContain("Expires in 12 min");
+    expect(words).not.toMatch(/infra\.plan|pending|314159265358|plan-v1|T17|Z/);
+    expect([...row.querySelectorAll("button")].map((b) => [b.textContent, b.classList.contains("primary")])).toEqual([["Approve and run", true], ["Decline", false]]);
+    p.ctrl.tick(NOW.getTime() + 11 * 60_000 + 30_000);
+    expect(row.textContent).toContain("Expires in under a minute");
+  });
+
+  it("names a check alike from a Run, a Request or no label at all", async () => {
+    const name = async (c: Partial<CapabilityActionItem>) => (await panel({ actions: [action(LOGS, c)] })).rows()[0].querySelector(".cap-name")!.textContent;
+    expect(await name({ actionLabel: "Check application logs" })).toBe("Application logs");
+    expect(await name({ actionLabel: "Request application logs check" })).toBe("Application logs");
+    expect(await name({ actionLabel: "Request infrastructure plan" })).toBe("Infrastructure plan");
+    expect(await name({ actionLabel: "", operation: "queue.depth_read" })).toBe("Queue depth read");
+  });
+
+  it("asks for a check that needs an approval, and says who may give it", async () => {
+    const p = await panel({ actions: [action(DB, { approval: "review", actionLabel: "Request database health check" }), action(PLAN, { approval: "independent_review" })] });
+    expect([...p.host.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Request a check", "Request a check"]);
+    expect(p.host.querySelector("button.primary")).toBeNull();
+    expect(p.rows()[0].textContent).toContain("A reviewer other than you has to approve it.");
+    expect(p.rows()[1].textContent).toContain("A reviewer who cannot run it themselves has to approve it.");
+  });
+
+  it("shows progress and a refusal in the row that was pressed, and keeps focus there", async () => {
+    let answer!: (r: Response) => void;
+    const p = await panel({ actions: [action(LOGS), action(DB)] }, [], (kind) => (kind === "request" ? new Promise((res) => { answer = res; }) : undefined as never));
+    p.fold().open = true;
+    const press = () => p.rows()[1].querySelector<HTMLButtonElement>('[data-act="cap-run"]')!;
+    press().focus();
+    press().click();
+    expect(p.rows().map((r) => r.querySelector(".cap-notice")?.textContent ?? "")).toEqual(["", "Running the check…"]);
+    expect(document.activeElement).toBe(press());
+    answer(jsonResp({ error: "kill_switch" }, 503));
+    await vi.waitFor(() => expect(p.rows()[1].querySelector(".cap-notice")!.textContent).toBe("Paused by the platform kill switch."));
+    expect(p.rows()[0].querySelector(".cap-notice")).toBeNull();
+    expect(document.activeElement).toBe(press());
+    expect(p.host.querySelector(".cap-live")!.textContent).toBe("Paused by the platform kill switch.");
+  });
+
+  it("says a refusal it has no words for without its underscores", async () => {
+    const p = await panel({ actions: [action(LOGS)] }, [], (kind) => (kind === "request" ? jsonResp({ error: "quota_reached" }, 409) : undefined as never));
+    p.act("cap-run").click();
+    await vi.waitFor(() => expect(p.host.querySelector(".cap-notice")!.textContent).toBe("The check did not run: quota reached."));
+  });
+
+  it.each<[string, () => Response]>([
+    ["a 502", () => jsonResp({ error: "capabilities_unavailable" }, 502)],
+    ["no network", () => { throw new TypeError("Failed to fetch"); }],
+  ])("says so with a Retry when the list cannot be read: %s", async (_name, fail) => {
+    let down = true;
+    const p = await panel({ actions: [action(LOGS)] }, [], () => (down ? fail() : undefined as never));
+    expect(p.host.hidden).toBe(false);
+    expect(p.host.querySelector(".fetch-error")!.textContent).toContain("Could not read this room's cloud checks.");
+    down = false;
+    p.act("retry").click();
+    await vi.waitFor(() => expect(p.rows()).toHaveLength(1));
+    expect(p.host.querySelector(".fetch-error")).toBeNull();
+  });
+
+  it.each([403, 404])("shows nothing on a %i, so no target is revealed", async (status) => {
+    const p = await panel({}, [], () => jsonResp({ error: "not_permitted" }, status));
+    expect(p.host.hidden).toBe(true);
+    expect(p.host.textContent).toBe("");
+  });
+
+  it("keeps open folds and focus through a refresh", async () => {
+    const p = await panel({ actions: [action(LOGS)] }, [finding(LOGS, at(16, 0), "normal", "a"), finding(LOGS, at(17, 0), "normal", "b")]);
+    p.fold().querySelector("summary")!.click();
+    p.host.querySelector<HTMLDetailsElement>("details.cap-earlier")!.open = true;
+    p.act("cap-run").focus();
+    const before = p.act("cap-run");
+    await p.ctrl.refresh("human:me|collaborator|human:me|Open");
+    expect(p.act("cap-run")).not.toBe(before);
+    expect([p.fold().open, p.host.querySelector<HTMLDetailsElement>("details.cap-earlier")!.open]).toEqual([true, true]);
+    expect(document.activeElement).toBe(p.act("cap-run"));
+  });
+
+  it("drops every signed preview at once when the viewer changes, an open fold kept", async () => {
+    let late!: (r: Response) => void;
+    let lists = 0;
+    const p = await panel({ actions: [action(LOGS)], grants: [grant(PLAN, "g_wait", forMe)] },
+      [finding(LOGS, at(16, 0), "normal", "a"), finding(LOGS, at(17, 0), "normal", "b")],
+      () => (++lists > 1 ? new Promise((res) => { late = res; }) : undefined as never));
+    p.host.querySelector<HTMLDetailsElement>("details.cap-earlier")!.open = true;
+    const stale = p.act("cap-approve");
+    const next = p.ctrl.refresh("human:other|watcher|human:me|Open"); // its answer is not in yet
+    expect(p.host.querySelectorAll("button")).toHaveLength(0);
+    stale.click();
+    expect(p.get).toHaveBeenCalledTimes(2); // the two lists: the old approval was never sent
+    expect(p.host.querySelector<HTMLDetailsElement>("details.cap-earlier")!.open).toBe(true);
+    late(jsonResp({ actions: [], grants: [] }));
+    await next;
+  });
+
+  it("opens the fold for a link to a request", async () => {
+    const p = await panel({ grants: [grant(PLAN, "g_mine", { requestedBy: "me", canStop: true })] });
+    expect(p.fold().open).toBe(false);
+    expect(p.ctrl.focus("g_mine")).toBe(true);
+    expect(p.fold().open).toBe(true);
+    expect(document.activeElement).toBe(p.act("cap-stop"));
+  });
+});
```

- [ ] **Step 2: Run it, and see it fail**

Run: `cd web && npx vitest run test/room-capabilities.test.ts`
Expected: FAIL. 18 failed, 9 passed.

- [ ] **Step 3: Write the code**

```diff
# web/DESIGN.md
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -520,6 +520,19 @@ field (a radio or a button is not one), the new view announced politely.
 - On touch each message has one "⋯" button that opens its acts ("fork here", "Remember this"); with a
   mouse they show on hover and focus. A touch screen shows no keyboard hints.
 
+### Cloud checks
+
+- One row per check (what it reads, its target and environment), never one card per result: the latest
+  result in words and its hour, its button, and the earlier results behind "1 earlier result".
+- The panel stands under the decision cards, on the log's edges. It is one closed line ("Cloud checks ·
+  2 checks, nothing abnormal · last 17:14") and opens by itself only when a request waits for the
+  viewer, a check is running, or a latest result is abnormal: every status but normal, passed, no
+  changes and no data. Rows stand in that order.
+- Only a request that waits for the viewer has a primary button. "Check again" and "Request a check"
+  are secondary, and "Stop this check" ends one.
+- Progress and refusals are said in the row that was pressed. Identifiers and digests stay in Details.
+- A list that cannot be read says so with Retry; a refused one shows nothing at all.
+
 ### Keyboard
 The room page's single keys (`shortcuts.ts`), none with Ctrl, Meta or Alt (Shift is how `?` is
 typed), none while focus is in a text field, a select or an editable element, none inside an open
```

```diff
# web/preview/check-fixtures.ts
new file mode 100644
--- /dev/null
+++ b/web/preview/check-fixtures.ts
@@ -0,0 +1,55 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Cloud checks of an invented shop, for the offline page: ?checks is a room where a teammate's
+// request waits for the viewer, one check is running and one came back abnormal; ?checks=quiet is
+// the same room at rest; ?checks=down cannot read its list. An answer to a press takes a second.
+
+import type { CapabilityActionItem, CapabilityGrantView, CapabilityView } from "../src/api";
+import type { CapabilityFinding } from "../src/summary";
+
+const LOGS = { bindingID: "logs-v1", operation: "logs.read", target: "shop-logs", environment: "staging", actionLabel: "Check application logs" };
+const DB = { bindingID: "db-v1", operation: "database.health", target: "shop-orders-db", environment: "staging", actionLabel: "Investigate database health" };
+const PLAN = { bindingID: "plan-v1", operation: "infra.plan", target: "shop-network", environment: "staging", actionLabel: "Run infrastructure plan" };
+const TESTS = { bindingID: "tests-v1", operation: "integration.test", target: "shop-api", environment: "staging", actionLabel: "Run integration tests" };
+
+const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();
+const LEA = "271828182845";
+export const checkRequester = (sub: string) => (sub === LEA ? "@lea" : "you");
+
+const action = (c: typeof LOGS, extra: Partial<CapabilityActionItem> = {}): CapabilityActionItem => ({
+  ...c, approval: "preauthorized", summary: `Check ${c.target}: shares only the result with this room.`, audience: "room-history-v1",
+  preview: { kind: "request", bindingID: c.bindingID, requestID: "preview", proof: "preview" }, ...extra });
+const grant = (c: typeof LOGS, id: string, extra: Partial<CapabilityGrantView>): CapabilityGrantView => ({
+  ...c, grantID: id, state: "pending", version: 1, callsSpent: 0, maxCalls: 1, requestedBy: LEA, audience: "room-history-v1",
+  scopeDigest: "5d41402abc4b2a76b9719d911017c592", inputDigest: "7d793037a0760186574b0282f2f435e7",
+  expiresAt: new Date(Date.now() + 12.5 * 60_000).toISOString(), ...extra });
+const finding = (seq: number, c: typeof LOGS, min: number, status: string, text: string): CapabilityFinding => ({
+  ...c, seq, at: ago(min), grantID: `done${seq}`, operationID: `op${seq}`, status, sentence: `${c.target}: ${text}` });
+
+export function checkFindings(mode: string): CapabilityFinding[] {
+  const quiet = [
+    finding(1, LOGS, 95, "normal", "no error spike detected in application logs."),
+    finding(2, DB, 26, "no_data", "no complete database connection metric was available for the latest minute."),
+    finding(3, LOGS, 4, "normal", "no error spike detected in application logs."),
+  ];
+  return mode === "quiet" || mode === "down" ? quiet : [...quiet, finding(4, TESTS, 2, "failed", "3 of 41 integration tests failed.")];
+}
+
+export function checkAnswers(mode: string): typeof fetch {
+  const review = action(DB, { approval: "review", actionLabel: "Request database health check" });
+  const full: CapabilityView = {
+    actions: [action(LOGS), review, action(TESTS, { disabledReason: "Waiting for a pull request commit to pin.", preview: undefined })],
+    grants: [
+      grant(PLAN, "previewplan", { canApprove: true, canStop: true, approvePreview: { kind: "approve", grantID: "previewplan" }, rejectPreview: { kind: "reject", grantID: "previewplan" } }),
+      grant({ ...LOGS, target: "shop-payments-logs" }, "previewlogs", { state: "active", callsSpent: 1, latestStatus: "reserved", canStop: true }),
+    ],
+  };
+  const view = mode === "quiet" ? { actions: [action(LOGS), review], grants: [] } : full;
+  return (async (_url: RequestInfo | URL, init?: RequestInit) => {
+    const { kind } = JSON.parse(String(init?.body)) as { kind: string };
+    if (mode === "down") return new Response("", { status: 502 });
+    if (kind === "list") return Response.json(view);
+    await new Promise((res) => setTimeout(res, 1000));
+    return Response.json({ error: "kill_switch" }, { status: 503 });
+  }) as typeof fetch;
+}
```

```diff
# web/preview/full.ts
--- a/web/preview/full.ts
+++ b/web/preview/full.ts
@@ -10,6 +10,7 @@
 //   ?needs        every needs/v1 kind as the route serves it (needs-fixtures.ts), each with its one action
 //   ?atdock       scrolls the live approval card to the bottom edge: its buttons clear the sticky dock
 //   ?briefs       the factory's task snapshot and a run's brief, as the live room posts them (folded)
+//   ?checks       the cloud checks: one waits for you, one runs, one failed; =quiet at rest, =down unreadable (check-fixtures.ts)
 //   ?running      the factory's running room: a status line, spend, model and effort, every fact the header shows
 //   ?quiet        the clock five minutes past the last event: the page stands still and says the run is quiet
 //   ?waiting      no run on, the PR waiting on a maintainer: what comes next leads the band, the last words after it
@@ -29,6 +30,7 @@
 import type { RoomEvent, Snapshot } from "../src/conn";
 import type { Summary } from "../src/summary";
 import { applyTheme, initTheme } from "../src/theme";
+import { checkAnswers, checkFindings, checkRequester } from "./check-fixtures";
 import { flowFixture, flowName } from "./flow-fixtures";
 import { NEED_FIXTURES } from "./needs-fixtures";
 import { LONG_NEED, longEvents, longFlow } from "./long-fixtures";
@@ -128,8 +130,10 @@ async function run() {
     const m = /\/(skills|lessons)$/.exec(String(url));
     return new Response(JSON.stringify(m ? setupReads[m[1]] : {}), { status: m ? 200 : 404, headers: { "content-type": "application/json" } });
   }) as typeof fetch;
+  const checks = params.get("checks");
   const page = mountPreviewPage(document.getElementById("app")!, { snap, unsandboxed: params.has("many"), get: read,
-    summary: { ...summary, status: { ...status, phase, task: summary.room, profile, ...endedStatus }, flow: fx.flow,
+    ...(checks === null ? {} : { checks: checkAnswers(checks), nameOf: checkRequester }),
+    summary: { ...summary, ...(checks === null ? {} : { capabilities: checkFindings(checks) }), status: { ...status, phase, task: summary.room, profile, ...endedStatus }, flow: fx.flow,
       ...(waiting || ended ? { needsYou: [] } : {}),
       // A note queued for the next run, so the rail shows its chip (none once the task is over).
       ...(ended ? {} : { queued: { untrusted: true, items: [{ ref: 26, author: "human:291847362183", text: "Add the dashboard's screenshot to the PR." }] } }) },
```

```diff
# web/preview/page.ts
--- a/web/preview/page.ts
+++ b/web/preview/page.ts
@@ -23,6 +23,7 @@ import { renderProfile } from "../src/profile";
 import { mountRailPane } from "../src/railpane";
 import { mountTranscriptView } from "../src/transcript-view";
 import { mountRoomLessons } from "../src/room-lessons";
+import { mountCapabilities } from "../src/room-capabilities";
 import { mountRoomSkills } from "../src/room-skills";
 import { trackPinned } from "../src/pinned";
 import { mountRunSetup } from "../src/run-setup";
@@ -63,6 +64,8 @@ export interface PreviewOptions {
   dashboards?: Dashboard[]; // the strip's link templates; none by default
   now?: () => number; // the rail's clock; Date.now unless the fixture's events are not recent
   needs?: () => Promise<NeedsPage>; // the needs route's answer; none: the summary's needs, as before a read
+  checks?: typeof fetch; // answers the cloud checks' route; none: no panel
+  nameOf?: (sub: string) => string; // the name a cloud check's requester reads by
   get?: typeof fetch; // answers the room's skills and lessons reads; none: the rail shows neither
 }
 
@@ -89,6 +92,9 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   session.className = "session";
   session.open = o.sessionOpen;
   session.append(Object.assign(document.createElement("summary"), { textContent: o.sessionLabel ?? "Session · you drive · a run is on" }), section);
+  // The cloud checks, as room.ts mounts them; a page whose fixture has none shows no panel.
+  const checksRegion = document.createElement("section");
+  const checks = mountCapabilities(checksRegion, o.summary.room, { get: o.checks ?? ((() => Promise.resolve(new Response("", { status: 404 }))) as typeof fetch), name: o.nameOf });
   const forkPanel = document.createElement("section");
   const footer = document.createElement("footer");
   footer.className = "page-dock";
@@ -105,7 +111,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   meta.append(status);
   footer.append(session, composerEl, meta);
   const transcriptHead = document.createElement("div");
-  const pane = mountRailPane({ select: (run) => { void runView.select(run); }, you: () => snap.you.principal }, needsPanel, transcriptHead, main, forkPanel);
+  const pane = mountRailPane({ select: (run) => { void runView.select(run); }, you: () => snap.you.principal }, needsPanel, checksRegion, transcriptHead, main, forkPanel);
   const { rail } = pane;
   const viewToggle = mountTranscriptView(pane.body);
   transcriptHead.replaceWith(viewToggle.el);
@@ -211,7 +217,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
     pane.sync();
   };
   let settled = false;
-  const ticker = setInterval(() => { rail.tick(now()); if (settled) refresh(); }, 1000);
+  const ticker = setInterval(() => { rail.tick(now()); checks.tick(Date.now()); if (settled) refresh(); }, 1000);
   return {
     apply(e) {
       log.push(e);
@@ -239,6 +245,8 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       renderPolicy(setup.policy, summary);
       renderProfile(setup.profile, summary);
       if (o.get) { void skills.refresh(); void lessons.refresh(); }
+      checks.setFindings(summary.capabilities, state.running());
+      void checks.refresh("preview");
       stop.setSummary(summary);
       stop.refresh();
       refresh();
@@ -262,6 +270,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       viewToggle.dispose();
       announcer.dispose();
       follow.dispose();
+      checks.dispose();
       ended.dispose();
       runView.dispose();
       place.dispose();
```

```diff
# web/src/api.ts
--- a/web/src/api.ts
+++ b/web/src/api.ts
@@ -238,6 +238,7 @@ export interface CapabilityGrantView {
   rejectPreview?: CapabilityAction;
   latestStatus?: string;
   latestReason?: string;
+  actionLabel?: string; // the check in words; absent from an older factory
 }
 
 export interface CapabilityReceipt {
@@ -254,6 +255,11 @@ export interface CapabilityView {
   message?: string;
 }
 
+// A refused or failed capability call: message, the broker's reason code, or "HTTP <status>".
+export class CapabilityError extends Error {
+  constructor(message: string, readonly status: number) { super(message); }
+}
+
 // capability submits one same-origin human-web capability action for room id.
 // Returns an empty view on 404 (broker or factory without capabilities configured).
 export async function capability(
@@ -274,7 +280,7 @@ export async function capability(
       const body = (await r.json()) as { error?: unknown };
       if (typeof body.error === "string" && body.error) code = body.error;
     } catch { /* non-JSON error */ }
-    throw new Error(code);
+    throw new CapabilityError(code, r.status);
   }
   const body = (await r.json()) as Partial<CapabilityView>;
   return {
```

```diff
# web/src/app.css
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1058,6 +1058,7 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
   .row-more { display: inline-flex; align-items: center; justify-content: center; width: 44px; height: 44px; margin: -12px 0; padding: 0; border: 0; background: none; box-shadow: none; color: var(--muted-foreground); }
   .row-tools:not([data-open]) > :not(.row-more) { display: none; }
   .row-tools[data-open] > :not(.row-more) { order: -1; min-height: var(--hit); padding: 0 12px; }
+  .cap-panel > summary, .room-capabilities :is(.cap-details, .cap-earlier) > summary { padding: 10px 0; }
   /* No keyboard to hint at. */
   .view-key, .composer .keys, .page-dock[data-rest] .composer-slash, .keys-button { display: none; }
 }
@@ -2576,32 +2577,32 @@ button.secondary:hover { color: var(--foreground); }
   background: color-mix(in srgb, var(--warning) 12%, var(--card)); color: var(--warning-foreground);
 }
 /* Isolated cloud capability checks and findings in the room view. */
+/* One card under the decision cards, on the log's own edges; its rows are parted by hairlines. */
 .room-capabilities {
-  display: grid; gap: 10px; margin: 12px 0; padding: 12px 14px;
-  border: 1px solid var(--border); border-radius: var(--radius-card);
-  background: var(--card); color: var(--card-foreground); max-width: var(--log-w);
+  margin: 0 16px 8px; padding: 0 var(--space-4); max-width: var(--log-w); min-width: 0;
+  border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card); color: var(--card-foreground);
 }
 .room-capabilities[hidden] { display: none; }
-.cap-title { margin: 0; font-size: var(--text-body); }
-.cap-notice { margin: 0; font-size: var(--text-small); color: var(--muted-foreground); }
-.cap-notice:empty { display: none; }
-.cap-actions, .cap-grants, .cap-findings { list-style: none; margin: 0; padding: 0; display: grid; gap: 8px; }
-.cap-actions[hidden], .cap-grants[hidden], .cap-findings[hidden] { display: none; }
-.cap-card {
-  display: grid; gap: 6px; padding: 10px 12px;
-  border: 1px solid var(--border); border-radius: var(--radius-row); background: var(--muted);
-}
-.cap-card-head { display: flex; flex-wrap: wrap; gap: 6px 8px; align-items: center; }
-.cap-target { font-family: var(--font-mono); font-size: var(--text-small); }
-.cap-summary { margin: 0; font-size: var(--text-small); color: var(--foreground); }
-.cap-controls { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
+.cap-panel > summary { padding: 8px 0; color: var(--muted-foreground); }
+.cap-panel > summary > strong { color: var(--foreground); }
+.cap-rows { list-style: none; margin: 0; padding: 0; }
+.cap-row { display: grid; gap: 4px; padding: 12px 0; border-top: 1px solid var(--border); }
+.cap-row p, .room-capabilities > .cap-notice { margin: 0; }
+.cap-name:focus { outline: none; }
+.cap-name:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; }
+.cap-block { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 16px; }
+.cap-text { flex: 1 1 280px; min-width: 0; display: grid; gap: 2px; overflow-wrap: anywhere; }
+.cap-controls { display: flex; flex-wrap: wrap; gap: 8px; }
 .cap-controls button { min-height: var(--hit); }
-.cap-disabled-reason { font-size: var(--text-small); color: var(--muted-foreground); }
-.cap-details { font-size: var(--text-small); color: var(--muted-foreground); }
+.cap-sub, .cap-notice, .cap-details, .cap-earlier { font-size: var(--text-small); color: var(--muted-foreground); }
+.cap-notice[data-refused] { color: var(--destructive-text); }
+.room-capabilities > .cap-notice, .room-capabilities > .fetch-error { padding: 10px 0; }
+.cap-earlier > ol { list-style: none; margin: 0; padding: 0; }
+.cap-earlier li { padding: 4px 0; }
 .cap-meta { display: grid; grid-template-columns: auto 1fr; gap: 2px 12px; margin: 6px 0 0; }
 .cap-meta dt { font-weight: 500; }
 .cap-meta dd { margin: 0; font-family: var(--font-mono); overflow-wrap: anywhere; }
-.cap-finding-status.st-normal, .cap-finding-status.st-passed, .cap-finding-status.st-no_changes { color: var(--success-text); border-color: color-mix(in srgb, var(--success) 45%, var(--border)); }
-.cap-finding-status.st-above_threshold, .cap-finding-status.st-errors_detected, .cap-finding-status.st-changes_planned { color: var(--warning-foreground); border-color: color-mix(in srgb, var(--warning) 55%, var(--border)); }
-.cap-finding-status.st-failed, .cap-finding-status.st-errored, .cap-finding-status.st-error { color: var(--destructive-text); border-color: color-mix(in srgb, var(--destructive) 45%, var(--border)); }
-.cap-finding-status.st-no_data { color: var(--muted-foreground); }
+.cap-finding-status { color: var(--destructive-text); }
+.cap-finding-status:is(.st-normal, .st-passed, .st-no_changes) { color: var(--success-text); }
+.cap-finding-status:is(.st-above_threshold, .st-errors_detected, .st-changes_planned) { color: var(--warning-foreground); }
+.cap-finding-status.st-no_data { color: var(--foreground); }
```

```diff
# web/src/room-capabilities.ts
--- a/web/src/room-capabilities.ts
+++ b/web/src/room-capabilities.ts
@@ -1,19 +1,25 @@
 // SPDX-License-Identifier: Apache-2.0
 
-// Room cloud checks panel: server-filtered one-click diagnostic checks, pending capability
-// reviews anchored at #capability-<grantID>, and broker-released findings. Stays hidden when
-// nothing is available for this viewer, and aborts/drops stale previews on handoff or identity
-// change so no prior viewer's signed preview can linger.
+// The room's cloud checks: one row per check (operation, target, environment) with its latest
+// result, its button and the requests that wait on it, under one line that stays closed while
+// nothing needs a look. The broker decides who may run, approve or stop; this only arranges what it
+// sends. Each request is anchored at #capability-<grantID>. A change of viewer or driver drops every
+// signed preview at once, and a late answer to the one before never renders.
 
-import { capability, type CapabilityAction, type CapabilityActionItem, type CapabilityGrantView, type CapabilityView } from "./api";
+import { capability, CapabilityError, type CapabilityAction, type CapabilityActionItem, type CapabilityGrantView, type CapabilityView } from "./api";
 import { button, el } from "./controls";
 import { timeEl } from "./duration";
+import { absoluteTime, plural } from "./format";
+import { personName } from "./person";
+import { reasonText } from "./reasons";
+import { renderFetchError } from "./states";
 import type { CapabilityFinding } from "./summary";
 
 export interface CapabilitiesController {
   refresh(identityKey?: string): Promise<void>;
   setFindings(findings?: CapabilityFinding[], runActive?: boolean): void;
   focus(grantID: string): boolean;
+  tick(now: number): void; // the waits: "Expires in 12 min"
   dispose(): void;
 }
 
@@ -29,36 +35,82 @@ const statusLabels: Record<string, string> = {
   failed: "Failed",
   errored: "Errored",
 };
+const QUIET = new Set(["normal", "passed", "no_changes", "no_data"]);
 
-function friendlyError(err: unknown): string {
-  const code = err instanceof Error ? err.message : String(err);
-  switch (code) {
-    case "stale_preview": return "This preview expired or changed — refreshed below.";
-    case "self_approval_refused": return "A second reviewer must approve your own request.";
-    case "kill_switch": return "Paused by the platform kill switch.";
-    case "web_only": return "Cloud checks can only be triggered from the web room.";
-    case "not_permitted": return "You are not permitted to perform this cloud check.";
-    default: return `Could not complete cloud check (${code}).`;
-  }
+const refusals: Record<string, string> = {
+  stale_preview: "This check changed since the page read it. Look at it again, then retry.",
+  self_approval_refused: "A second reviewer must approve your own request.",
+  kill_switch: "Paused by the platform kill switch.",
+  web_only: "Cloud checks can only be triggered from the web room.",
+  not_permitted: "You are not permitted to perform this cloud check.",
+  capability_conflict: "Somebody else acted on this check first.",
+  capabilities_unavailable: "Cloud checks are unavailable right now. Retry in a moment.",
+};
+
+const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
+
+function refusal(err: unknown): string {
+  if (!(err instanceof CapabilityError)) return "The connection dropped before the answer: look at the result before you retry.";
+  return Object.hasOwn(refusals, err.message) ? refusals[err.message] : `The check did not run: ${reasonText(err.message)}.`;
+}
+
+// checkName is what a check looks at, from its button's words: "Check application logs" and
+// "Request application logs check" are both "Application logs".
+function checkName(label: string | undefined, operation: string): string {
+  const words = (label ?? "").replace(/^(?:Run|Check|Investigate|Request)\s+/i, "").replace(/\s+check$/i, "").trim();
+  return sentence(words || reasonText(operation.replace(/\./g, " ")));
+}
+
+// clock is the hour of today's results, the date with it for an older one.
+function clock(iso: string): string {
+  const d = new Date(iso);
+  if (isNaN(d.getTime())) return "";
+  return d.toDateString() === new Date().toDateString() ? absoluteTime(iso).split(", ")[1] : absoluteTime(iso);
 }
 
+function expiry(iso: string, now: number): string {
+  const ms = Date.parse(iso) - now;
+  if (isNaN(ms)) return "";
+  if (ms <= 0) return "Expired";
+  const min = Math.floor(ms / 60_000);
+  if (min < 1) return "Expires in under a minute";
+  return min < 120 ? `Expires in ${min} min` : `Expires in ${Math.floor(min / 60)} h`;
+}
+
+// One check: everything the page holds about an operation on a target in an environment.
+interface Row {
+  key: string;
+  name: string;
+  target: string;
+  environment: string;
+  actions: CapabilityActionItem[];
+  grants: CapabilityGrantView[];
+  findings: CapabilityFinding[]; // newest first
+}
+
+const waitsForMe = (g: CapabilityGrantView) => g.state === "pending" && !!g.canApprove && !!g.approvePreview;
+const waits = (g: CapabilityGrantView) => g.state === "pending";
+const runs = (g: CapabilityGrantView) => !waits(g) && (g.latestStatus === "reserved" || g.latestStatus === "unknown");
+const abnormal = (r: Row) => r.findings.length > 0 && !QUIET.has(r.findings[0].status);
+const rank = (r: Row) => (r.grants.some(waitsForMe) ? 0 : r.grants.some(runs) ? 1 : abnormal(r) ? 2 : 3);
+
 export function mountCapabilities(
   host: HTMLElement,
   room: string,
-  opts: { get?: typeof fetch; onUpdated?: () => void } = {},
+  opts: { get?: typeof fetch; onUpdated?: () => void; name?: (sub: string) => string } = {},
 ): CapabilitiesController {
   host.classList.add("room-capabilities");
   host.setAttribute("aria-label", "Cloud checks");
   host.hidden = true;
 
-  const heading = el("h2", { className: "cap-title", textContent: "Cloud checks" });
-  const notice = el("p", { className: "cap-notice" });
-  notice.setAttribute("role", "status");
-  notice.setAttribute("aria-live", "polite");
-  const actionList = el("ul", { className: "cap-actions" });
-  const grantList = el("ul", { className: "cap-grants" });
-  const findingList = el("ul", { className: "cap-findings" });
-  host.replaceChildren();
+  const fold = el("details", { className: "cap-panel" });
+  const line = el("summary");
+  const list = el("ul", { className: "cap-rows" });
+  fold.append(line, list);
+  // One live region for the page's life: a line made with its words already in it is often not read.
+  const voice = el("p", { className: "cap-live sr-only" });
+  voice.setAttribute("role", "status");
+  const name = opts.name ?? ((sub: string) => personName({ principal: `human:${sub}` }));
 
   let view: CapabilityView = { actions: [], grants: [] };
   let findings: CapabilityFinding[] = [];
@@ -68,183 +120,250 @@ export function mountCapabilities(
   let inflight: AbortController | undefined;
   let busy = false;
   let disposed = false;
+  let unread: HTMLElement | undefined; // the failed read's line, one element so it is read out once
+  let note: { row: string; text: string; refused: boolean } | undefined; // what the last press came to
+  let chosen: boolean | undefined; // the reader's own open or closed; none: the rows decide
+  let asked = ""; // the rows that opened it by themselves
+
+  line.addEventListener("click", () => { chosen = !fold.open; });
 
   const abortInflight = () => {
     inflight?.abort();
     inflight = undefined;
   };
 
-  const renderActionItem = (item: CapabilityActionItem): HTMLLIElement => {
-    const li = el("li", { className: "cap-card cap-action-card" });
-    li.dataset.binding = item.bindingID;
-    const head = el("div", { className: "cap-card-head" });
-    head.append(
-      el("strong", { className: "cap-target", textContent: item.target }),
-      el("span", { className: "chip cap-env", textContent: item.environment }),
-    );
-    if (item.approval === "review") {
-      head.append(el("span", { className: "chip", textContent: "Needs review" }));
-    } else if (item.approval === "independent_review") {
-      head.append(el("span", { className: "chip", textContent: "Needs independent review" }));
+  const rows = (): Row[] => {
+    const byKey = new Map<string, Row>();
+    const at = (c: { operation: string; target: string; environment: string; actionLabel?: string }): Row => {
+      const key = JSON.stringify([c.operation, c.target, c.environment]);
+      let row = byKey.get(key);
+      if (!row) byKey.set(key, row = { key, name: checkName(c.actionLabel, c.operation), target: c.target, environment: c.environment, actions: [], grants: [], findings: [] });
+      return row;
+    };
+    for (const a of view.actions) at(a).actions.push(a);
+    for (const g of view.grants) if (waits(g) || runs(g)) at(g).grants.push(g);
+    for (const f of findings) at(f).findings.unshift(f);
+    return [...byKey.values()].sort((a, b) => rank(a) - rank(b)); // stable: the broker's order within a rank
+  };
+
+  // act is a row's button. While a press is answered every button stays where it is, so focus does.
+  const act = (row: Row, label: string, kind: string, id: string, run: () => void): HTMLButtonElement => {
+    // A button no longer on the page holds a preview made for somebody else, or already answered.
+    const b = button(label, kind, () => { if (!busy && host.contains(b)) run(); });
+    b.dataset.k = JSON.stringify([row.key, kind, id]);
+    b.setAttribute("aria-label", `${label}: ${row.name}, ${row.environment}`);
+    if (busy) b.setAttribute("aria-disabled", "true");
+    return b;
+  };
+
+  const block = (className: string, text: Node[], controls: HTMLElement[]): HTMLElement => {
+    const box = el("div", { className: `cap-block ${className}` });
+    const words = el("div", { className: "cap-text" });
+    words.append(...text);
+    box.append(words);
+    if (controls.length) {
+      const bar = el("div", { className: "cap-controls" });
+      bar.append(...controls);
+      box.append(bar);
     }
+    return box;
+  };
+
+  const renderAction = (row: Row, item: CapabilityActionItem): HTMLElement => {
+    const review = item.approval === "review" || item.approval === "independent_review";
+    const run = act(row, review ? "Request a check" : row.findings.length ? "Check again" : item.actionLabel || `Run ${row.name.toLowerCase()}`,
+      "cap-run", item.bindingID, () => { if (item.preview) void submit(row, item.preview); });
+    const why = item.disabledReason || (runActive && (item.operation === "infra.plan" || item.operation === "integration.test")
+      ? "Wait for active coding run to finish" : "");
+    run.disabled = !item.preview || !!why;
+    const text: Node[] = [];
+    if (!row.findings.length && item.summary) text.push(el("p", { className: "cap-summary", textContent: item.summary }));
     const commit = item.preview?.inputs?.commit;
-    if (commit && commit.length >= 7) {
-      head.append(el("span", { className: "chip", textContent: `@${commit.slice(0, 7)}` }));
-    }
-    const summary = el("p", { className: "cap-summary", textContent: item.summary });
-    const controls = el("div", { className: "cap-controls" });
-    const label = item.actionLabel || `Run ${item.operation}`;
-    const btn = button(label, "cap-run", () => {
-      if (!item.preview || busy) return;
-      void submit(item.preview);
-    });
-    btn.classList.add("primary");
-    const activeRunBlock = runActive && (item.operation === "infra.plan" || item.operation === "integration.test")
-      ? "Wait for active coding run to finish"
-      : "";
-    const disabledReason = item.disabledReason || activeRunBlock;
-    if (busy || !item.preview || disabledReason) {
-      btn.disabled = true;
+    const facts = [row.target, commit && commit.length >= 7 ? `at ${commit.slice(0, 7)}` : ""].filter(Boolean).join(" · ");
+    text.push(el("p", { className: "cap-sub", textContent: facts }));
+    if (review) {
+      text.push(el("p", { className: "cap-sub", textContent: item.approval === "review"
+        ? "A reviewer other than you has to approve it." : "A reviewer who cannot run it themselves has to approve it." }));
     }
-    controls.append(btn);
-    if (disabledReason) {
-      controls.append(el("span", { className: "cap-disabled-reason", textContent: disabledReason }));
-    }
-    li.append(head, summary, controls);
-    return li;
+    if (why) text.push(el("p", { className: "cap-sub cap-disabled-reason", textContent: why }));
+    const box = block("cap-action-card", text, [run]);
+    box.dataset.binding = item.bindingID;
+    return box;
   };
 
-  const renderGrant = (g: CapabilityGrantView): HTMLLIElement => {
-    const li = el("li", { className: "cap-card cap-grant-card" });
-    li.id = `capability-${g.grantID}`;
-    li.dataset.grant = g.grantID;
-    li.dataset.state = g.state;
-
-    const head = el("div", { className: "cap-card-head" });
-    head.append(
-      el("strong", { className: "cap-target", textContent: g.target }),
-      el("span", { className: "chip cap-env", textContent: g.environment }),
-      el("span", { className: "chip cap-state", textContent: g.state }),
-    );
-
-    const desc = el("p", {
-      className: "cap-summary",
-      textContent: g.state === "pending"
-        ? `${g.operation} requested by ${g.requestedBy || "a teammate"} — waiting for review.`
-        : `${g.operation} (${g.callsSpent}/${g.maxCalls} calls used${g.latestStatus ? `, latest: ${g.latestStatus}` : ""}).`,
-    });
-
-    const controls = el("div", { className: "cap-controls" });
-    if (g.canApprove && g.approvePreview) {
-      const approveBtn = button("Approve and run", "cap-approve", () => {
-        if (busy || !g.approvePreview) return;
-        void submit(g.approvePreview);
-      });
-      approveBtn.classList.add("primary");
-      approveBtn.disabled = busy;
-      controls.append(approveBtn);
-    }
-    if (g.canApprove && g.rejectPreview) {
-      const rejectBtn = button("Decline", "cap-reject", () => {
-        if (busy || !g.rejectPreview) return;
-        void submit(g.rejectPreview);
-      });
-      rejectBtn.disabled = busy;
-      controls.append(rejectBtn);
+  const renderGrant = (row: Row, g: CapabilityGrantView): HTMLElement => {
+    const who = sentence(g.requestedBy ? name(g.requestedBy) : "a teammate");
+    const said = waits(g) ? `${who} asked to run this on ${g.target}.${waitsForMe(g) ? "" : " A reviewer has to approve it."}`
+      : g.latestStatus === "unknown" ? `Finding out how the check on ${g.target} ended.` : `Running on ${g.target}.`;
+    const text: Node[] = [el("p", { className: "cap-summary", textContent: said })];
+    if (waits(g)) {
+      const left = el("p", { className: "cap-sub cap-expires", textContent: expiry(g.expiresAt, Date.now()) });
+      left.dataset.expires = g.expiresAt;
+      text.push(left);
     }
-    if (g.canStop) {
-      const stopBtn = button("Cancel", "cap-stop", () => {
-        if (busy) return;
-        void submit({ kind: "stop", room, grantID: g.grantID });
-      });
-      stopBtn.disabled = busy;
-      controls.append(stopBtn);
+    const controls: HTMLElement[] = [];
+    const { approvePreview, rejectPreview } = g;
+    if (g.canApprove && approvePreview) {
+      const yes = act(row, "Approve and run", "cap-approve", g.grantID, () => void submit(row, approvePreview));
+      yes.classList.add("primary");
+      controls.push(yes);
     }
+    const decline = g.canApprove && rejectPreview;
+    if (decline) controls.push(act(row, "Decline", "cap-reject", g.grantID, () => void submit(row, rejectPreview)));
+    if (g.canStop && !decline) controls.push(act(row, "Stop this check", "cap-stop", g.grantID, () => void submit(row, { kind: "stop", room, grantID: g.grantID })));
 
     const details = el("details", { className: "cap-details" });
-    details.append(el("summary", { textContent: "Details" }));
+    details.dataset.k = JSON.stringify([row.key, "details", g.grantID]);
     const meta = el("dl", { className: "cap-meta" });
-    const addMeta = (k: string, v: string) => {
-      meta.append(el("dt", { textContent: k }), el("dd", { textContent: v }));
-    };
-    addMeta("Binding", g.bindingID);
-    addMeta("Audience", g.audience);
-    addMeta("Scope digest", g.scopeDigest.slice(0, 16));
-    addMeta("Expires", g.expiresAt);
-    details.append(meta);
-
-    li.append(head, desc);
-    if (controls.childElementCount > 0) li.append(controls);
-    li.append(details);
-    return li;
+    const fact = (k: string, v: string) => { meta.append(el("dt", { textContent: k }), el("dd", { textContent: v })); };
+    fact("Binding", g.bindingID);
+    fact("Audience", g.audience);
+    fact("Scope digest", g.scopeDigest.slice(0, 16));
+    fact("Calls used", `${g.callsSpent} of ${g.maxCalls}`);
+    fact("Expires", g.expiresAt);
+    details.append(el("summary", { textContent: "Details" }), meta);
+    text.push(details);
+
+    const box = block("cap-grant-card", text, controls);
+    box.id = `capability-${g.grantID}`;
+    box.dataset.grant = g.grantID;
+    box.dataset.state = g.state;
+    return box;
   };
 
-  const renderFinding = (f: CapabilityFinding): HTMLLIElement => {
-    const li = el("li", { className: "cap-card cap-finding-card" });
-    li.dataset.status = f.status;
-    const head = el("div", { className: "cap-card-head" });
-    head.append(
-      el("strong", { className: "cap-target", textContent: f.target }),
-      el("span", { className: "chip cap-env", textContent: f.environment }),
-      el("span", { className: `chip cap-finding-status st-${f.status}`, textContent: statusLabels[f.status] ?? f.status }),
+  const renderFinding = (tag: "p" | "li", f: CapabilityFinding): HTMLElement => {
+    const p = el(tag, { className: "cap-finding-card" });
+    p.dataset.status = f.status;
+    const about = `${f.target}: `;
+    p.append(
+      el("strong", { className: `cap-finding-status st-${f.status}`, textContent: Object.hasOwn(statusLabels, f.status) ? statusLabels[f.status] : sentence(reasonText(f.status)) }),
+      " · ",
+      el("span", { className: "cap-summary", textContent: f.sentence.startsWith(about) ? f.sentence.slice(about.length) : f.sentence }),
     );
-    if (f.at) {
-      const ts = Date.parse(f.at);
-      if (!Number.isNaN(ts)) {
-        const tm = timeEl(Date.now() - ts, f.at, "ago");
-        tm.classList.add("cap-time");
-        head.append(tm);
-      }
+    const when = clock(f.at);
+    if (when) {
+      const time = timeEl(Date.now() - Date.parse(f.at), f.at, "ago");
+      time.classList.add("cap-time");
+      time.textContent = when; // the panel is drawn again only on news: "2 min ago" would go stale
+      p.append(" · ", time);
     }
-    const body = el("p", { className: "cap-summary", textContent: f.sentence });
-    li.append(head, body);
+    return p;
+  };
+
+  const renderRow = (row: Row): HTMLLIElement => {
+    const li = el("li", { className: "cap-row" });
+    li.dataset.row = row.key;
+    const head = el("p", { className: "cap-head" });
+    head.append(el("strong", { className: "cap-name", textContent: row.name }), " ", el("span", { className: "chip cap-env", textContent: row.environment }));
+    li.append(head, ...row.grants.map((g) => renderGrant(row, g)));
+    if (row.findings.length) {
+      const latest = renderFinding("p", row.findings[0]);
+      latest.classList.add("cap-latest");
+      li.append(latest);
+    }
+    li.append(...row.actions.map((a) => renderAction(row, a)));
+    if (!row.actions.length && !row.grants.length) li.append(el("p", { className: "cap-sub", textContent: row.target }));
+    if (row.findings.length > 1) {
+      const earlier = el("details", { className: "cap-earlier" });
+      earlier.dataset.k = JSON.stringify([row.key, "earlier"]);
+      const past = el("ol");
+      past.append(...row.findings.slice(1).map((f) => renderFinding("li", f)));
+      earlier.append(el("summary", { textContent: plural(row.findings.length - 1, "earlier result") }), past);
+      li.append(earlier);
+    }
+    if (note?.row === row.key) li.append(noteLine());
     return li;
   };
 
+  const noteLine = () => {
+    const p = el("p", { className: "cap-notice", textContent: note!.text });
+    p.toggleAttribute("data-refused", note!.refused);
+    return p;
+  };
+
+  const words = (all: Row[]): string => {
+    const n = (count: number, one: string, many = one) => (count ? `${count} ${count === 1 ? one : many}` : "");
+    const mine = all.filter((r) => r.grants.some(waitsForMe)).length;
+    const parts = [
+      n(mine, "waits for you", "wait for you"),
+      n(all.filter((r) => r.grants.some(waits) && !r.grants.some(waitsForMe)).length, "waits for a reviewer", "wait for a reviewer"),
+      n(all.filter((r) => r.grants.some(runs)).length, "running"),
+      n(all.filter(abnormal).length, "abnormal"),
+    ].filter(Boolean);
+    const last = findings.length ? clock(findings[findings.length - 1].at) : "";
+    if (!parts.length) parts.push(plural(all.length, "check"), findings.length ? "nothing abnormal" : "not run yet");
+    const empty = n(all.filter((r) => r.findings[0]?.status === "no_data").length, "with no data");
+    if (empty) parts.push(empty);
+    return ` · ${parts.join(", ")}${last ? ` · last ${last}` : ""}`;
+  };
+
   const render = () => {
-    const visibleGrants = view.grants.filter((g) => g.state === "pending" || g.latestStatus === "reserved" || g.latestStatus === "unknown");
-    const hasAnything = view.actions.length > 0 || visibleGrants.length > 0 || findings.length > 0;
-    host.hidden = !hasAnything;
-    if (!hasAnything) {
+    const all = rows();
+    host.hidden = !all.length && !note && !unread;
+    if (host.hidden) {
       host.replaceChildren();
       return;
     }
-    actionList.replaceChildren(...view.actions.map(renderActionItem));
-    grantList.replaceChildren(...visibleGrants.map(renderGrant));
-    findingList.replaceChildren(...[...findings].reverse().map(renderFinding));
-    actionList.hidden = view.actions.length === 0;
-    grantList.hidden = visibleGrants.length === 0;
-    findingList.hidden = findings.length === 0;
-    if (!host.contains(heading)) {
-      host.replaceChildren(heading, notice, actionList, grantList, findingList);
+    // What the reader had open and where they stood, put back on the new rows.
+    const open = new Set([...list.querySelectorAll<HTMLElement>("details[open][data-k]")].map((d) => d.dataset.k));
+    const on = list.contains(document.activeElement) ? document.activeElement as HTMLElement : undefined;
+    const stood = on?.closest<HTMLElement>("[data-k]")?.dataset.k;
+    const stoodRow = on?.closest<HTMLElement>("[data-row]")?.dataset.row;
+
+    line.replaceChildren(el("strong", { textContent: "Cloud checks" }), all.length ? words(all) : "");
+    list.replaceChildren(...all.map(renderRow));
+    for (const d of list.querySelectorAll<HTMLDetailsElement>("details[data-k]")) d.open = open.has(d.dataset.k);
+    const want = all.filter((r) => rank(r) < 3).map((r) => `${rank(r)}${r.key}`).join();
+    if (want && want !== asked) chosen = undefined; // something new to see: the reader closed it on less
+    asked = want;
+    fold.open = chosen ?? want !== "";
+    const orphan = note && !all.some((r) => r.key === note!.row) ? [noteLine()] : []; // its row went with the answer
+    const parts = [voice, ...(all.length ? [fold] : []), ...orphan, ...(unread ? [unread] : [])];
+    if (parts.length !== host.childNodes.length || parts.some((p, i) => host.childNodes[i] !== p)) host.replaceChildren(...parts);
+
+    if (on && !host.contains(document.activeElement)) {
+      const same = [...list.querySelectorAll<HTMLElement>("[data-k]")].find((e) => e.dataset.k === stood);
+      const to = same instanceof HTMLDetailsElement ? same.querySelector<HTMLElement>("summary") : same;
+      if (to && !(to instanceof HTMLButtonElement && to.disabled)) to.focus({ preventScroll: true });
+      else {
+        const row = [...list.querySelectorAll<HTMLElement>("[data-row]")].find((e) => e.dataset.row === stoodRow)?.querySelector<HTMLElement>(".cap-name");
+        if (row) row.tabIndex = -1;
+        (row ?? line).focus({ preventScroll: true });
+      }
     }
   };
 
-  const submit = async (act: CapabilityAction): Promise<void> => {
+  const tell = (row: string, text: string, refused = false) => {
+    note = text ? { row, text, refused } : undefined;
+    voice.textContent = text;
+  };
+
+  const submit = async (row: Row, action: CapabilityAction): Promise<void> => {
     if (disposed || busy) return;
     busy = true;
-    notice.textContent = act.kind === "reject" ? "Declining…" : act.kind === "stop" ? "Cancelling…" : "Running check…";
+    chosen = true; // the answer comes in this row: the panel does not close on it
+    tell(row.key, action.kind === "reject" ? "Declining…" : action.kind === "stop" ? "Stopping the check…" : action.kind === "approve" ? "Approved. Running the check…"
+      : row.actions.some((a) => a.preview === action && a.approval !== "preauthorized") ? "Asking for the check…" : "Running the check…");
     render();
     abortInflight();
     const myEpoch = ++epoch;
     const ac = new AbortController();
     inflight = ac;
     try {
-      const next = await capability(room, act, { signal: ac.signal, get: opts.get });
+      const next = await capability(room, action, { signal: ac.signal, get: opts.get });
       if (disposed || myEpoch !== epoch) return;
       view = next;
-      notice.textContent = next.message ?? "";
+      unread = undefined;
       busy = false;
+      tell(row.key, next.message ?? "");
       render();
       opts.onUpdated?.();
     } catch (err) {
       if (disposed || myEpoch !== epoch || (err instanceof DOMException && err.name === "AbortError")) return;
       busy = false;
-      notice.textContent = friendlyError(err);
+      tell(row.key, refusal(err), true);
       render();
-      if (err instanceof Error && err.message === "stale_preview") {
-        void refresh(lastIdentity);
-      }
+      if (err instanceof CapabilityError && err.message === "stale_preview") void refresh(lastIdentity);
     } finally {
       if (inflight === ac) inflight = undefined;
     }
@@ -257,8 +376,9 @@ export function mountCapabilities(
     if (identityChanged) {
       // Drop any prior viewer/driver's pre-signed previews immediately.
       abortInflight();
+      epoch++;
       busy = false;
-      notice.textContent = "";
+      tell("", "");
       view = { actions: [], grants: [] };
       render();
     }
@@ -271,10 +391,18 @@ export function mountCapabilities(
       const next = await capability(room, { kind: "list", room }, { signal: ac.signal, get: opts.get });
       if (disposed || myEpoch !== epoch) return;
       view = next;
+      unread = undefined;
       render();
     } catch (err) {
       if (disposed || myEpoch !== epoch || (err instanceof DOMException && err.name === "AbortError")) return;
-      // Silent degrade when capabilities are unavailable or viewer is unauthorized.
+      if (err instanceof CapabilityError && err.status < 500) {
+        // Refused: nothing is shown, so no target is revealed.
+        view = { actions: [], grants: [] };
+        unread = undefined;
+      } else {
+        unread ??= renderFetchError("Could not read this room's cloud checks.", () => { void refresh(lastIdentity); });
+      }
+      render();
     } finally {
       if (inflight === ac) inflight = undefined;
     }
@@ -290,6 +418,7 @@ export function mountCapabilities(
   const focus = (grantID: string): boolean => {
     const card = host.querySelector<HTMLElement>(`#capability-${CSS.escape(grantID)}`);
     if (!card) return false;
+    fold.open = chosen = true;
     const btn = card.querySelector<HTMLElement>("button:not(:disabled)") ?? card;
     if (btn === card) card.tabIndex = -1;
     btn.scrollIntoView?.({ block: "center" });
@@ -297,11 +426,18 @@ export function mountCapabilities(
     return true;
   };
 
+  const tick = (now: number) => {
+    for (const p of list.querySelectorAll<HTMLElement>("[data-expires]")) {
+      const text = expiry(p.dataset.expires!, now);
+      if (p.textContent !== text) p.textContent = text;
+    }
+  };
+
   const dispose = () => {
     disposed = true;
     epoch++;
     abortInflight();
   };
 
-  return { refresh, setFindings, focus, dispose };
+  return { refresh, setFindings, focus, tick, dispose };
 }
```

```diff
# web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -36,6 +36,7 @@ import { mountRunView, mountScrollIndex } from "./runview";
 import { fetchShots } from "./shots";
 import { mountShortcuts } from "./shortcuts";
 import { mountEnded } from "./ended";
+import { personName } from "./person";
 import { mountPlace } from "./place";
 import { mountStrip } from "./strip";
 import { mountFollowButton } from "./subscription";
@@ -133,6 +134,10 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       loadSummary();
       void needsPanelView.refresh(true);
     },
+    name: (sub) => {
+      const principal = `human:${sub}`;
+      return personName({ principal, login: state.presence().find((v) => v.principal === principal)?.login }, you?.principal);
+    },
   });
   const state = new RoomState();
   let snap: Snapshot | undefined;
@@ -176,7 +181,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
         },
       },
     },
-    needsPanel, lead, coordinationRegion, capabilitiesRegion, transcriptHead, skeleton, main, forkPanel,
+    needsPanel, capabilitiesRegion, lead, coordinationRegion, transcriptHead, skeleton, main, forkPanel,
   );
   const { rail, body: roomBody } = pane;
   const viewToggle = mountTranscriptView(roomBody);
@@ -413,7 +418,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // its own once the page has left app (a re-mount or the "no such room" page replaced it).
   const ticker = setInterval(() => {
     if (!app.contains(header)) { clearInterval(ticker); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); pin.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); dock.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); ended.dispose(); place.dispose(); runView.dispose(); }
-    else { needsPanelView.refresh(); refreshStrip(); rail.tick(Date.now()); }
+    else { needsPanelView.refresh(); refreshStrip(); rail.tick(Date.now()); roomCapabilities.tick(Date.now()); }
   }, 1000);
   // The summary loads on mount, then at most once a second while events it folds arrive
   // (R27). A failed fetch shows its text on the error line and leaves the stream alone.
```

```diff
# web/src/summary.ts
--- a/web/src/summary.ts
+++ b/web/src/summary.ts
@@ -24,6 +24,7 @@ export interface CapabilityFinding {
   environment: string;
   status: string;
   sentence: string;
+  actionLabel?: string; // the check in words; absent from an older broker
 }
 
 export interface FlowNode {
```

```diff
# website/content/docs/install/external-capabilities.md
--- a/website/content/docs/install/external-capabilities.md
+++ b/website/content/docs/install/external-capabilities.md
@@ -197,6 +197,9 @@ binding IDs.
 
 ## Using checks in a room
 
+- The panel has one row per check: its latest result, when it came, and its button. Earlier results
+  fold into the row. The panel stays one closed line until a request waits for you, a check is
+  running, or a latest result is abnormal.
 - **Pre-authorized checks** appear in the room's **Cloud checks** panel only for eligible callers and
   run in one click. Unauthorized participants see no controls and no target names.
 - **Reviewed checks** wait in `pending` until a second reviewer approves from the room or from
```

Then run `npm run build` in `web/` and commit `internal/humanapi/ui/dist` with the task.

- [ ] **Step 4: Run it, and see it pass**

Run: `cd web && npx vitest run test/room-capabilities.test.ts && npx tsc --noEmit`
Expected: PASS. 27 passed.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/preview/check-fixtures.ts web/preview/full.ts web/preview/page.ts web/src/api.ts web/src/app.css web/src/room-capabilities.ts web/src/room.ts web/src/summary.ts web/test/room-capabilities.test.ts website/content/docs/install/external-capabilities.md internal/humanapi/ui/dist
git commit -m "feat(web): give each cloud check one row, under one line that opens only when something needs a look"
```

## Appendix: the stand-ins used to test this plan

The clone held these minimal versions of what plans 1 and 2 deliver. They show exactly what the tasks above rely on. Do not commit them: use the real ones.

```diff
# web/src/busy.ts
new file mode 100644
--- /dev/null
+++ b/web/src/busy.ts
@@ -0,0 +1,16 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// busy runs fn while b says so: disabled, aria-busy and its label replaced, all put back however fn ends.
+export async function busy<T>(b: HTMLButtonElement, label: string, fn: () => Promise<T>): Promise<T> {
+  const before = b.textContent;
+  const off = b.disabled;
+  b.disabled = true;
+  b.setAttribute("aria-busy", "true");
+  b.textContent = label;
+  try { return await fn(); }
+  finally {
+    b.disabled = off;
+    b.removeAttribute("aria-busy");
+    b.textContent = before;
+  }
+}
```

```diff
# web/src/controls.ts
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -206,8 +206,8 @@ export interface ConfirmOptions {
   asking?: string;
   // note says what the act will do, beside the armed button and as its description.
   note?: () => string;
-  // plain leaves out the destructive style: an act with a consequence, not a loss.
-  plain?: boolean;
+  // tone is the button's rank: destructive only for an act that loses something (default plain).
+  tone?: "destructive" | "primary" | "plain";
 }
 let noteIds = 0;
 
@@ -250,7 +250,7 @@ export function confirmButton(label: string, act: string, onConfirm: () => void,
     reset();
     onConfirm();
   });
-  if (!o.plain) main.classList.add("destructive");
+  if (o.tone === "destructive" || o.tone === "primary") main.classList.add(o.tone);
   span.append(main);
   return Object.assign(span, { disarm: () => { if (timer !== undefined) reset(); } });
 }
@@ -421,14 +421,13 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
     const to = giveTo.value.trim();
     if (to && send({ kind: "driver_give", to })) giveTo.value = "";
   });
-  const interrupt = confirmButton("interrupt", "interrupt", () => send({ kind: "interrupt" }));
+  const interrupt = confirmButton("interrupt", "interrupt", () => send({ kind: "interrupt" }), undefined, { tone: "destructive" });
   // A system holder (the factory) yields at once (internal/humanapi/acts.go driver_request), and its
   // task's next run waits while a human drives: that press asks first. A human holder is only asked.
   const request = confirmButton("Request driver token", "driver_request", () => send({ kind: "driver_request" }), undefined, {
     ask: () => state.driver.startsWith("system:"),
     asking: "confirm: take the token now",
     note: () => takeoverNote(state.driver, state.running()),
-    plain: true,
   });
   const takeReason = named(el("input", { name: "takeReason", maxLength: 256 }), "Why take it (the driver token)");
   const takeLabel = labelled("Why take it", takeReason);
@@ -440,7 +439,7 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
     if (takeReason.value.trim()) return true;
     say("Say why you take the driver token.");
     return false;
-  });
+  }, { tone: "destructive" });
   const driver = el("div", { className: "driver" });
   driver.append(holder, giveLabel, give, interrupt, request, takeLabel, take);
   drv.append(driver);
@@ -494,7 +493,7 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
         li.append(editBtn);
       }
       if (remove) li.append(button("Remove", "remove_queued", () => send({ kind: "remove_queued", ref: q.ref })));
-      if (promote) li.append(confirmButton("steer now", "promote_queued", () => send({ kind: "promote_queued", ref: q.ref })));
+      if (promote) li.append(confirmButton("steer now", "promote_queued", () => send({ kind: "promote_queued", ref: q.ref }), undefined, { tone: "destructive" }));
       return li;
     } };
   }));
@@ -524,7 +523,7 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
   inviteForm.append(labelled("Invite @github-login", invitee), labelled("as", memberRole), approverLabel, button("Invite", "invite", invite), inviteHint);
   inviteForm.onsubmit = (e) => { e.preventDefault(); invite(); };
   // Closing seals the room for good: it asks first.
-  const closer = confirmButton("close room", "close", () => send({ kind: "close" }));
+  const closer = confirmButton("close room", "close", () => send({ kind: "close" }), undefined, { tone: "destructive" });
   room.append(memberList, inviteForm, closer);
   room.addEventListener("toggle", () => { if (!room.open) closer.disarm(); }); // folded away is hidden too
 
```

```diff
# web/src/format.ts
new file mode 100644
--- /dev/null
+++ b/web/src/format.ts
@@ -0,0 +1,33 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Stand-in for the shared parts plan's format.ts: only what the room page uses.
+import { ago } from "./duration";
+
+const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
+const pad = (n: number) => String(n).padStart(2, "0");
+
+export function absoluteTime(iso: string, now: number = Date.now()): string {
+  const d = new Date(iso);
+  if (isNaN(d.getTime())) return iso;
+  const year = d.getFullYear() === new Date(now).getFullYear() ? "" : ` ${d.getFullYear()}`;
+  return `${d.getDate()} ${MONTHS[d.getMonth()]}${year}, ${pad(d.getHours())}:${pad(d.getMinutes())}`;
+}
+
+export function timeText(iso: string, now: number = Date.now()): HTMLTimeElement {
+  const t = document.createElement("time");
+  const at = Date.parse(iso);
+  t.dateTime = iso;
+  t.textContent = isNaN(at) || at > now + 60_000 ? absoluteTime(iso, now) : ago(now - at);
+  if (!isNaN(at)) t.title = absoluteTime(iso, now);
+  return t;
+}
+
+const dollars = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });
+
+export function usd(microUSD: number): string {
+  return microUSD > 0 && microUSD < 10_000 ? "under $0.01" : dollars.format(microUSD / 1e6);
+}
+
+export function plural(n: number, one: string, many = `${one}s`): string {
+  return `${n.toLocaleString("en-US")} ${n === 1 ? one : many}`;
+}
```

```diff
# web/src/links.ts
new file mode 100644
--- /dev/null
+++ b/web/src/links.ts
@@ -0,0 +1,14 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Stand-in for the shared parts plan's links.ts, moved from needs.ts.
+import { el } from "./controls";
+
+const isHttps = (url: string) => { try { return new URL(url).protocol === "https:"; } catch { return false; } };
+const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
+
+export function outLink(label: string, url: string): Node {
+  if (!isHttps(url)) return document.createTextNode(`${cap(label)} (${url})`);
+  const a = el("a", { className: "need-go", href: url, rel: "noopener noreferrer", target: "_blank", textContent: `${cap(label)} ↗` });
+  a.setAttribute("aria-label", `${cap(label)} (opens in a new tab)`);
+  return a;
+}
```

```diff
# web/src/person.ts
new file mode 100644
--- /dev/null
+++ b/web/src/person.ts
@@ -0,0 +1,17 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Stand-in for the shared parts plan's person.ts.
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
```

```diff
# web/src/reasons.ts
--- a/web/src/reasons.ts
+++ b/web/src/reasons.ts
@@ -228,3 +228,8 @@ export const REASONS: Record<string, { short: string; long: string; next: string
   "waiting_run_slot": { short: "waiting for a run slot", long: "the factory runs its tasks one at a time and another one has the slot", next: "a maintainer reviews the task and chooses the next step" },
   "waiting_upkeep_review_wip": { short: "waiting for an upkeep review slot", long: "upkeep pull requests are at their limit in review", next: "nothing to do: it starts once an open upkeep pull request closes" },
 };
+
+// Stand-in for the shared parts plan's reasonText: a code in words, an unknown one without its underscores.
+export function reasonText(code: string): string {
+  return Object.hasOwn(REASONS, code) ? REASONS[code].long : code.replace(/[_-]+/g, " ");
+}
```

```diff
# web/src/states.ts
new file mode 100644
--- /dev/null
+++ b/web/src/states.ts
@@ -0,0 +1,4 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Stand-in for the shared parts plan's states.ts: only the failed read.
+export { renderFetchError } from "./controls";
```
