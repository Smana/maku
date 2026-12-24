# Web UI Trust and Layout Fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Nothing on screen is false, cut off or silent.

**Architecture:** Corrections only: no page changes shape. Most of the work is in `web/src` and its one stylesheet. One Go change gives every escalated task a need. Four small modules are new: `pinned.ts` (what the page pins), `busy.ts` (a button that waits), `earlier.ts` (the start of a long log) and the draft kept by `newtask.ts`.

**Tech Stack:** TypeScript with no framework, one CSS file, esbuild, vitest with jsdom; Go (stdlib `testing`) for `internal/summary`.

**Spec:** [Web UI 1: trust and layout fixes](../specs/2026-12-24-web-ui-trust-and-layout-design.md), of the [web UI improvements](../specs/2026-12-24-web-ui-improvements-design.md) programme.

## Global Constraints

- No framework and no new runtime dependency.
- Text enters the page as text, never as HTML.
- The broker checks every act again. What the page hides is a courtesy.
- Colours, sizes and spaces come from the tokens in `app.css`. `web/DESIGN.md` is the authority; a task that changes one of its rules edits it.
- Every commit that changes `web/src` also commits the built bundle: run `npm run build` in `web/`, then `git add internal/humanapi/ui/dist`. The diffs below leave the bundle out. `test/assets.test.ts` fails on a stale one.
- Only one web pull request merges at a time, because each one rebuilds the bundle. After a rebase, build again.
- `task check` passes before every pull request.
- Commits and pull requests are in English, with no co-author and no "Generated with" line.

## Verified before planning

Built as one commit per task on `d79f82c6`, in a scratch clone. The diffs below come from those commits. Apply them in order.

| Checked | Result |
|---|---|
| `npx vitest run`, before | 2203 passed, 9 skipped |
| `npx vitest run`, after each task | Pass each time: 2212 after Task 1, 2283 after Task 22, 9 skipped |
| `npx tsc --noEmit`, after each task | Clean |
| Each task's tests on the code before it | Fail, as each Step 2 shows |
| `go test` on `internal/{summary,humanapi,roomview,chat,chat/slack,maku,mcp}`, after Task 22 | Pass |
| 15 pages in Chromium at 320, 390, 720x450, 768, 1024, 1280 and 1440 px, after Task 22, offline fixtures | No cut content, no sideways scroll |
| Header at 768 px | Was up to 1,322 px tall and pinned. Now 116 px (a project 160, a room up to 346) and it scrolls away |
| Title column | Was 17 px at 768. Now 249 px or more at every width |
| Tab through a room, stops hidden behind the header or the message box | Were 21 of 29 (390 px), 18 of 29 (768), 18 of 35 (1440x700). Now 0 |
| More menu | Left the window by 144 px from 320 to 768 px. Now inside at every width |
| Layout shift on Rooms, API slowed by 300 ms (390, 768, 1280, 1440 px) | Was 0.129, 0.039, 0.174, 0.476. Now 0.000, 0.022, 0.021, 0.024 |
| Layout shift in a room, same widths | Was 1.016, 0.914, 0.826, 0.642. Now 0.054 or less |
| A log from event 419 of 918, at 390 and 1280 px | "418 earlier events not shown"; one press shows all 918 |
| Signed out, a kept draft and a repository's Retry, at 320 and 1280 px | Fit the window; the draft and its plan come back after a reload |
| **Not run** | `task check`, envtest, the reconciler suite, the live install, any cluster |

`runview.test.ts` ("stops at the cap") timed out twice at 5 s on a busy machine and passed when run again. It is not related to these changes.

### What the factory accepts (T8)

The spec asks that a need offers only what the factory accepts. The code says:

| Reason of an `Escalated` task | Retry | What the need offers |
|---|---|---|
| `split_proposed`, `needs_author`, the failed checks | Their own need | Unchanged |
| `budget-task` | Held before this plan | Unchanged |
| `budget-family` | Never read: the reconciler waits for the split, though the retry route answers "retried" | Close the room |
| `integration_pending` | Never read by an integration task | Close the room |
| `secret_scan_red` | The factory's own words say it does not retry | Close the room |
| Every other one, an unknown reason included | Accepted | Retry |

A closed pull request drops the need. `needs_author` stays asked of the author and the room's owner only: `TestInboxScopeMineAndTeamMatchesNeedsRoute` pins that rule.

### What the page can know (T11, T12)

- **Is the policy live now?** Yes: `report.classes[].mode` is `live`. A room reads `status.policy.mode`.
- **Is the pull request still undecided?** No. The decisions response has no open or merged state, and `policyview.ReadRecent` lists merged pull requests only. So the page uses the latest decision of each pull request. In a room, the phase `AwaitingHuman` tells.
- For the same reason the page cannot say "#N is not merged yet". Task 11 says "Rule saved. It does not merge #N: open the pull request to decide it.", with the link.

### Where a cost ceiling comes from (T19)

Only `POST /api/handoffs/{id}/check` knows it, as `plan.budget.ceilingUSD`: the sum of the workflow ceilings of the plan's issues. The recommendations response has none. So the ceiling shows after the first press, in the confirmation. When the plan carries none, the text says so. A removal starts no run, so it shows no cost.

### Left to other plans

- The message box still takes 388 px of a 320x640 window. Plan 3 folds it to one line.
- The Evidence table is narrow at 320 px. Plan 5 merges that page into Policies.
- The 503 on one repository came from the broker's response cap, fixed by #1148. After the next deploy, check that its page loads.

## Pull requests

| PR | Branch | Title | Tasks | Needs |
|---|---|---|---|---|
| 1 | `fix/web-header-room` | `fix(web): keep the header and the message box out of the way` | 1, 2 | Nothing |
| 2 | `fix/web-tables-reachable` | `fix(web): keep every column and menu in the window` | 3, 4 | PR 1 |
| 3 | `fix/web-steady-loading` | `fix(web): keep a page still while it loads` | 5, 6 | PR 2 |
| 4 | `fix/needs-every-escalation` | `fix(summary): ask a maintainer about every escalated task` | 7 | PR 3 |
| 5 | `fix/web-true-counts` | `fix(web): say the budget and the merges as they are` | 8, 9 | PR 4 |
| 6 | `fix/web-approval-rules` | `fix(web): offer and save the right approval rule` | 10, 11 | PR 5 |
| 7 | `fix/web-true-transcript` | `fix(web): say what a room's log leaves out or never got` | 12, 13, 14, 15 | PR 6 |
| 8 | `fix/web-retry-reads` | `fix(web): offer Retry beside every read that failed` | 16, 17 | PR 7 |
| 9 | `fix/web-acts-answer` | `fix(web): say what an act does, costs and answered` | 18, 19, 20 | PR 8 |
| 10 | `fix/web-keep-work` | `fix(web): lose nothing when the session or the page ends` | 21, 22 | PR 9 |

PR 1 to 3 are the layout, first and alone. Each pull request starts from `main` once the one before it has merged: the diffs are cumulative.

## Requirements

| Requirement | Task |
|---|---|
| T1 | 1 |
| T2 | 3 |
| T3 | 4 |
| T4 | 2 |
| T5 | 5 |
| T6 | 6 |
| T7 | 6 |
| T8 | 7 |
| T9 | 8 |
| T10 | 9 |
| T11 | 10 |
| T12 | 11 |
| T13 | 13 |
| T14 | 14 |
| T15 | 15 |
| T16 | 16 |
| T17 | 17 |
| T18 | 12, 18 |
| T19 | 19 |
| T20 | 20 |
| T21 | 21 |
| T22 | 22 |

---

## PR 1: keep the header and the message box out of the way

### Task 1: The header leaves room for the page

**Requirement:** T1. At 768 px the header was up to 1,322 px tall and the title column 17 px wide. The navigation gets its own row below 960 px and the header scrolls away there. The room's status strip is a subgrid of the header, so it gets the same rows. One new module measures what is pinned, because three pages each did it their own way.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/preview/page.ts`
- Modify: `web/src/app.css`
- Modify: `web/src/lessons.ts`
- Create: `web/src/pinned.ts`
- Modify: `web/src/room.ts`
- Modify: `web/src/settings.ts`
- Modify: `web/src/shell.ts`
- Test: `web/test/brand-style.test.ts`
- Create: `web/test/layout.test.ts`
- Test: `web/test/polish.test.ts`
- Test: `web/test/strip.test.ts`

**Interfaces:**

- Consumes: `mountShell` (`shell.ts`), the room's `header` and `page-dock`.
- Produces: `web/src/pinned.ts`: `trackPinned(p: PinnedParts): () => void`. It publishes `--banner-h`, `--header-h` and `--dock-h` on the root, 0 for a part that scrolls away.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/brand-style.test.ts b/web/test/brand-style.test.ts
index d25b3b4d..a8363209 100644
--- a/web/test/brand-style.test.ts
+++ b/web/test/brand-style.test.ts
@@ -92,7 +92,7 @@ describe("Maku brand header", () => {
   });
 
   it("lays the header out as brand, content and actions, with a phone adjustment", () => {
-    expect(rule(".page-header")).toMatch(/grid-template-columns:\s*auto minmax\(0,\s*1fr\) auto/);
+    expect(rule(".page-header")).toMatch(/grid-template-columns:\s*auto minmax\(200px,\s*1fr\) auto/);
     const phone = css.match(/@media \(max-width: 640px\)\s*{([\s\S]*?)\n}\n/g)?.join("\n") ?? "";
     expect(phone).toMatch(/\.brand\s*{[^}]*gap:\s*14px/);
     expect(phone).toMatch(/\.brand img\s*{[^}]*width:\s*28px/);
diff --git a/web/test/layout.test.ts b/web/test/layout.test.ts
new file mode 100644
index 00000000..37872cb8
--- /dev/null
+++ b/web/test/layout.test.ts
@@ -0,0 +1,94 @@
+// SPDX-License-Identifier: Apache-2.0
+import { readFileSync } from "node:fs";
+import { join } from "node:path";
+import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import { trackPinned } from "../src/pinned";
+
+// jsdom lays nothing out: the rules that keep every page usable from 320 px up are pinned here as
+// text, and were measured in a browser at 320, 390, 720x450, 768, 1024, 1280 and 1440 px.
+const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
+const media = (query: string) => {
+  const esc = query.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
+  const blocks = [...css.matchAll(new RegExp(`@media ${esc}\\s*{([\\s\\S]*?)\\n}\\n`, "g"))].map((m) => m[1]);
+  expect(blocks, `@media ${query}`).not.toHaveLength(0);
+  return blocks.join("\n");
+};
+const decl = (src: string, sel: string) => {
+  const esc = sel.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
+  const m = src.match(new RegExp(`(?:^|\\n)\\s*${esc}\\s*{([^}]*)}`));
+  expect(m, `rule ${sel}`).not.toBeNull();
+  return m![1];
+};
+
+describe("the header leaves room for the page", () => {
+  const narrow = () => media("(max-width: 959.98px)");
+  it("gives the title at least 200 px beside the navigation", () => {
+    expect(decl(css, ".page-header")).toMatch(/grid-template-columns:\s*auto minmax\(200px, 1fr\) auto/);
+  });
+  it("under 960 px puts the navigation on its own row and scrolls away", () => {
+    expect(decl(narrow(), ".page-header")).toMatch(/position:\s*static;\s*grid-template-columns:\s*auto minmax\(0, 1fr\)/);
+    expect(decl(narrow(), ".page-header > .header-actions")).toMatch(/grid-column:\s*1 \/ -1;\s*justify-content:\s*flex-start/);
+  });
+  it("on the narrowest phones gives the title a row too", () => {
+    expect(decl(media("(max-width: 380px)"), ".page-header > .page-title")).toMatch(/grid-column:\s*1 \/ -1/);
+  });
+  it("in a room under 960 px keeps the title beside the lockup and gives the band the whole width", () => {
+    const room = media("(min-width: 641px) and (max-width: 959.98px)");
+    expect(decl(room, ".page-header > .strip")).toMatch(/grid-column:\s*1 \/ -1/);
+    expect(decl(room, ".page-header > .strip > .strip-head")).toMatch(/grid-column:\s*2;/);
+  });
+  it("under 600 px of height pins nothing", () => {
+    expect(decl(media("(max-height: 599.98px)"), ".page-header, .page-dock, .banner-unsandboxed")).toMatch(/position:\s*static/);
+  });
+});
+
+describe("trackPinned", () => {
+  let fire: () => void;
+  beforeEach(() => vi.stubGlobal("ResizeObserver", class {
+    constructor(cb: () => void) { fire = cb; }
+    observe() {}
+    disconnect() {}
+  }));
+  afterEach(() => { vi.unstubAllGlobals(); document.documentElement.removeAttribute("style"); document.body.replaceChildren(); });
+  const part = (height: number, position: string) => {
+    const e = document.createElement("div");
+    e.style.position = position;
+    Object.defineProperty(e, "offsetHeight", { value: height, configurable: true });
+    document.body.append(e);
+    return e;
+  };
+  const read = (name: string) => document.documentElement.style.getPropertyValue(name);
+
+  it("publishes what is pinned: the banner with the header above, the dock below", () => {
+    trackPinned({ banner: part(30, "sticky"), header: part(72, "sticky"), dock: part(200, "sticky") });
+    expect([read("--banner-h"), read("--header-h"), read("--dock-h")]).toEqual(["30px", "102px", "200px"]);
+  });
+  it("counts nothing for a part that scrolls away or is hidden", () => {
+    const banner = part(30, "sticky");
+    banner.hidden = true;
+    trackPinned({ banner, header: part(232, "static"), dock: part(200, "static") });
+    expect([read("--banner-h"), read("--header-h"), read("--dock-h")]).toEqual(["0px", "0px", "0px"]);
+  });
+  it("reads again when a part or the window changes", () => {
+    const header = part(72, "sticky");
+    const stop = trackPinned({ header });
+    header.style.position = "static";
+    window.dispatchEvent(new Event("resize")); // a height change alone resizes no part
+    expect(read("--header-h")).toBe("0px");
+    header.style.position = "sticky";
+    fire();
+    expect(read("--header-h")).toBe("72px");
+    stop();
+    header.style.position = "static";
+    window.dispatchEvent(new Event("resize"));
+    expect(read("--header-h")).toBe("72px");
+  });
+  it("a second page's parts replace the first's", () => {
+    const first = part(72, "sticky");
+    trackPinned({ header: first });
+    trackPinned({ header: part(50, "sticky") });
+    first.style.position = "static";
+    window.dispatchEvent(new Event("resize"));
+    expect(read("--header-h")).toBe("50px");
+  });
+});
diff --git a/web/test/polish.test.ts b/web/test/polish.test.ts
index d43af1ea..67beb0c0 100644
--- a/web/test/polish.test.ts
+++ b/web/test/polish.test.ts
@@ -220,7 +220,7 @@ describe("phone clamps and long tokens", () => {
 const wide = media("(min-width: 1100px)");
 describe("layout", () => {
   it("lets the header scroll away on a phone, so the chrome never pins two thirds of the screen", () => {
-    expect(decl(phone, ".page-header")).toMatch(/position:\s*static/);
+    expect(decl(media("(max-width: 959.98px)"), ".page-header")).toMatch(/position:\s*static/);
   });
   it("keeps Send beside the text on a phone rather than a full-width row under it", () => {
     expect(phone).not.toMatch(/\.composer-write\s*{[^}]*flex-direction:\s*column/);
@@ -301,8 +301,7 @@ describe("layout", () => {
     expect(decl(outside, ".page-header")).toMatch(/top:\s*var\(--banner-h/);
     expect(decl(media("(min-width: 641px)"), ".banner-unsandboxed")).toMatch(/position:\s*sticky;\s*top:\s*0/);
     const room = readFileSync(join(__dirname, "../src/room.ts"), "utf8");
-    expect(room).toMatch(/--header-h",\s*`\$\{banner \+ header\.offsetHeight\}px`/);
-    expect(room).toMatch(/ro\.observe\(sandbox\)/);
+    expect(room).toMatch(/trackPinned\(\{ header, banner: sandbox, dock: footer/);
   });
   it("shares the conversation's grid with the composer on a wide screen", () => {
     const d = decl(wide, ".page-dock");
diff --git a/web/test/strip.test.ts b/web/test/strip.test.ts
index 0f829da7..f6d6f9ce 100644
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -604,7 +604,8 @@ describe("the strip on a phone", () => {
     expect(decl(wide, ".page-header > .strip")).toMatch(/grid-column:\s*2 \/ -1;[^}]*grid-template-columns:\s*subgrid/);
     expect(decl(wide, ".page-header > .strip > *")).toMatch(/grid-column:\s*1 \/ -1/);
     expect(decl(wide, ".page-header > .strip > .strip-head")).toMatch(/grid-column:\s*1;/);
-    expect(decl(wide, ".page-header:has(> .strip) > .header-actions")).toMatch(/grid-column:\s*3;\s*grid-row:\s*1/);
+    const beside = [...css.matchAll(/@media \(min-width: 960px\)\s*{([\s\S]*?)\n}\n/g)].map((m) => m[1]).join("\n");
+    expect(decl(beside, ".page-header:has(> .strip) > .header-actions")).toMatch(/grid-column:\s*3;\s*grid-row:\s*1/);
   });
   it("clamps the title, what comes next, its why and the Now line to two lines each", () => {
     for (const sel of [".strip-title", ".page-header .next-what, .page-header .next-why", ".page-header .now-link"]) expect(decl(phone, sel), sel).toMatch(clamp2);
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/brand-style.test.ts test/layout.test.ts test/polish.test.ts test/strip.test.ts)
```

Expected:

```text
FAIL test/layout.test.ts [ test/layout.test.ts ]
FAIL test/brand-style.test.ts > Maku brand header > lays the header out as brand, content and actions, with a phone adjustment
FAIL test/polish.test.ts > layout > lets the header scroll away on a phone, so the chrome never pins two thirds of the screen
FAIL test/polish.test.ts > layout > pins the unsandboxed banner with the header, so the rail clears both
FAIL test/strip.test.ts > the strip on a phone > spans the band across the header's column under the nav, at every state
Error: Failed to resolve import "../src/pinned" from "test/layout.test.ts". Does the file exist?
AssertionError: expected '\n top: var(--banner-h, 0px); z-inde…' to match /grid-template-columns:\s*auto minmax\…/
AssertionError: rule .page-header: expected null not to be null
Tests 4 failed | 192 passed (196)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index da8d4b38..23371f87 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -237,7 +237,11 @@ the Now band and the conversation share one left edge, and the title and the ban
 rail does (the nav alone stays at the window's right); the composer takes the transcript's text
 width, the dock's notice and connection the rail's column. Below 1100 px the rail folds into a
 labelled strip (each run's persona and its state glyph, or "Run setup" when no path is drawn) that
-opens it as a drawer, Run setup and Links with it. Phone breakpoints sit at 640 px (header and dock reflow, the settings nav becomes a
+opens it as a drawer, Run setup and Links with it. The header is pinned from 960 px up, the
+title keeping at least 200 px beside the navigation. Under 960 px the navigation takes a row of its
+own and the header scrolls away; under 600 px of height (200 % zoom on a laptop) the dock is not
+pinned either. `pinned.ts` publishes what is pinned as `--header-h` and `--dock-h`, zero for a part
+that scrolls away. Phone breakpoints sit at 640 px (header and dock reflow, the settings nav becomes a
 scrolling row) and 720 px (settings forms, repository, decision and backtest tables stack into
 labelled rows without horizontal page scrolling). Policy modes use a native radio group labelled
 Off, Shadow and Live; Off serializes as `disabled`.
diff --git a/web/preview/page.ts b/web/preview/page.ts
index f39dc101..c77e7ec7 100644
--- a/web/preview/page.ts
+++ b/web/preview/page.ts
@@ -22,6 +22,7 @@ import { mountRailPane } from "../src/railpane";
 import { mountTranscriptView } from "../src/transcript-view";
 import { mountRoomLessons } from "../src/room-lessons";
 import { mountRoomSkills } from "../src/room-skills";
+import { trackPinned } from "../src/pinned";
 import { mountRunSetup } from "../src/run-setup";
 import { RoomState } from "../src/room-state";
 import { mountViews } from "../src/roomview";
@@ -114,26 +115,9 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   sandbox.textContent = "Not sandboxed: run ikely2yk runs without gVisor (ALLOW_UNSANDBOXED=1). Use only on a machine you trust.";
   app.replaceChildren(sandbox, header, pane.body, footer);
   // The sticky rail sits between the header and the dock, as room.ts measures them.
-  let ro: ResizeObserver | undefined;
-  if (typeof ResizeObserver !== "undefined") {
-    const size = () => {
-      const banner = sandbox.hidden ? 0 : sandbox.offsetHeight;
-      app.style.setProperty("--banner-h", `${banner}px`);
-      app.style.setProperty("--header-h", `${banner + header.offsetHeight}px`);
-      app.style.setProperty("--dock-h", `${footer.offsetHeight}px`);
-      // The header strip's left edge, past the lockup: on a wide screen the conversation and the
-      // composer start there (app.css), one left edge from the title down.
-      app.style.setProperty("--strip-x", `${header.querySelector<HTMLElement>(":scope > .strip")?.offsetLeft ?? 16}px`);
-    };
-    ro = new ResizeObserver(size);
-    ro.observe(header);
-    // The lockup's width moves the strip when the display face loads; the header's size may not.
-    const lockup = header.querySelector(".brand");
-    if (lockup) ro.observe(lockup);
-    ro.observe(sandbox);
-    ro.observe(footer);
-    size();
-  }
+  const lockup = header.querySelector<HTMLElement>(".brand");
+  const untrack = trackPinned({ header, banner: sandbox, dock: footer, also: lockup ? [lockup] : [],
+    onSize: () => app.style.setProperty("--strip-x", `${header.querySelector<HTMLElement>(":scope > .strip")?.offsetLeft ?? 16}px`) });
   const now = o.now ?? Date.now;
 
   const say = (text: string) => { notice.textContent = text; };
@@ -246,7 +230,7 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
     setStatus(text) { status.textContent = text; },
     dispose() {
       clearInterval(ticker);
-      ro?.disconnect();
+      untrack();
       scrollIndex.disconnect();
       rail.dispose();
       strip.dispose();
diff --git a/web/src/app.css b/web/src/app.css
index acf026d1..0b245442 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -261,7 +261,7 @@ a:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; border-ra
 }
 .page-header {
   top: var(--banner-h, 0px); z-index: 2;
-  display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 4px 16px; align-items: start;
+  display: grid; grid-template-columns: auto minmax(200px, 1fr) auto; gap: 4px 16px; align-items: start;
   padding: 16px;
   background: var(--brand-header); color: var(--brand-header-foreground);
 }
@@ -366,18 +366,38 @@ button.send[aria-busy="true"] .icon { display: none; }
 /* An act notice with nothing to say takes no place: as a third, empty item it pushed the phone's
    theme button off the edge toward the middle of a space-between row. */
 .dock-meta .act-notice:empty { display: none; }
+/* Under 960 px the lockup, a title and the navigation do not fit one row: beside the navigation the
+   title fell to 17 px, one letter a line, under a pinned header taller than the window. The
+   navigation takes a row of its own and the header scrolls away; the dock stays. */
+@media (max-width: 959.98px) {
+  .page-header { position: static; grid-template-columns: auto minmax(0, 1fr); }
+  .page-header > .header-actions { grid-column: 1 / -1; justify-content: flex-start; }
+}
+/* On the narrowest phones the title takes a row too: beside the lockup it had under 200 px. */
+@media (max-width: 380px) {
+  .page-header > .page-title { grid-column: 1 / -1; border-left: 0; padding-left: 0; }
+}
+/* Just above 960 px the navigation's icons step aside, so the title keeps its 200 px on one row. */
+@media (min-width: 960px) and (max-width: 1059.98px) {
+  .primary-nav .icon { display: none; }
+  .page-header .primary-nav a { padding-inline: 10px; }
+}
+/* A short window (a laptop at 200 % zoom, a phone on its side) pins nothing: the header and the dock
+   together took more than its whole height. */
+@media (max-height: 599.98px) {
+  .page-header, .page-dock, .banner-unsandboxed { position: static; }
+}
 @media (max-width: 640px) {
   :root { --hit: 44px; }
-  /* The header is static here (pinned, it took a third of an 844 px screen); the dock stays sticky and
-     the room body and the needs cards reserve its height (--dock-h), so it never covers a decision. */
-  .page-header { position: static; padding: 14px; row-gap: 14px; }
+  /* The header is static from 960 px down; the dock stays sticky and the room body reserves its
+     height (--dock-h), so it never covers a decision. */
+  .page-header { padding: 14px; row-gap: 14px; }
   /* Only here: on a wider screen the dock sits after the body at the end of the scroll, and the
      padding would be a blank band; the scroll margins below hold at every width. */
   .room-body { padding-bottom: var(--dock-h, 0px); }
   .brand { gap: 14px; }
   .brand img { width: 28px; height: 28px; }
   .page-header .strip { grid-column: 1 / -1; }
-  .page-header .header-actions { grid-column: 1 / -1; justify-content: flex-start; }
   .page-dock { grid-template-columns: minmax(0, 1fr); }
   .dock-meta { flex-wrap: nowrap; justify-content: space-between; }
   .dock-meta .theme-toggle { flex: none; white-space: nowrap; }
@@ -449,8 +469,17 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
   .page-header > .strip { grid-column: 2 / -1; grid-row: 1; grid-template-columns: subgrid; }
   .page-header > .strip > * { grid-column: 1 / -1; }
   .page-header > .strip > .strip-head { grid-column: 1; }
+}
+@media (min-width: 960px) {
   .page-header:has(> .strip) > .header-actions { grid-column: 3; grid-row: 1; position: relative; z-index: 1; }
 }
+/* With the navigation under it, the strip spans both columns: the title beside the lockup, which
+   paints over the strip's empty corner, and the band on the header's whole width. */
+@media (min-width: 641px) and (max-width: 959.98px) {
+  .page-header > .strip { grid-column: 1 / -1; }
+  .page-header > .strip > .strip-head { grid-column: 2; }
+  .page-header:has(> .strip) > .brand { grid-column: 1; grid-row: 1; position: relative; z-index: 1; }
+}
 /* The breadcrumb over the title: project › repository › issue, receding at 68 %. The separator is
    generated, with empty alt text, so a screen reader reads the links alone. */
 .strip-crumbs ol {
diff --git a/web/src/lessons.ts b/web/src/lessons.ts
index 09356200..3171b607 100644
--- a/web/src/lessons.ts
+++ b/web/src/lessons.ts
@@ -19,6 +19,7 @@ import {
 } from "./lessons-api";
 import { cachedCapabilities, fetchInstall } from "./install-banner";
 import { ensureSkipLink, mountPrimaryNav, mountSystemLink } from "./settingslink";
+import { trackPinned } from "./pinned";
 import { learningErrorCard, renderSkillsTab } from "./skills";
 import { when } from "./summary";
 import { mountThemeButton, type ThemeController } from "./theme";
@@ -121,6 +122,8 @@ export async function mountLessonsPage(
   if (theme) mountThemeButton(headerActions, theme);
   header.append(headerActions);
 
+  trackPinned({ header });
+
   const main = el("main", { className: "settings lessons-page", id: "main" });
 
   const params = new URLSearchParams(search);
diff --git a/web/src/pinned.ts b/web/src/pinned.ts
new file mode 100644
index 00000000..b9a55706
--- /dev/null
+++ b/web/src/pinned.ts
@@ -0,0 +1,43 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// What the page pins, measured: the header (with the unsandboxed banner over it) at the top, the
+// dock at the foot. app.css decides what is pinned at which size; this publishes the heights on the
+// root element as --banner-h, --header-h and --dock-h, zero for a part that scrolls away, so scroll
+// targets, keyboard focus and the rail clear exactly what covers the page.
+
+export interface PinnedParts {
+  header: HTMLElement;
+  banner?: HTMLElement; // pinned above the header while it shows
+  dock?: HTMLElement;
+  also?: HTMLElement[]; // parts whose size moves onSize's own measures
+  onSize?: () => void;
+}
+
+let current: (() => void) | undefined;
+
+// trackPinned measures the parts now and whenever one, or the window, changes size. One page is up at
+// a time, so a second call replaces the first. It returns what stops it.
+export function trackPinned(p: PinnedParts): () => void {
+  current?.();
+  current = undefined;
+  if (typeof ResizeObserver === "undefined") return () => {};
+  const height = (e?: HTMLElement) => (e && !e.hidden && getComputedStyle(e).position === "sticky" ? e.offsetHeight : 0);
+  const size = () => {
+    const root = document.documentElement.style;
+    const banner = height(p.banner);
+    root.setProperty("--banner-h", `${banner}px`);
+    root.setProperty("--header-h", `${banner + height(p.header)}px`);
+    root.setProperty("--dock-h", `${height(p.dock)}px`);
+    p.onSize?.();
+  };
+  const ro = new ResizeObserver(size);
+  for (const e of [p.header, p.banner, p.dock, ...(p.also ?? [])]) if (e) ro.observe(e);
+  addEventListener("resize", size); // a window's height alone can unpin a part without resizing it
+  size();
+  const stop = () => {
+    ro.disconnect();
+    removeEventListener("resize", size);
+  };
+  current = stop;
+  return stop;
+}
diff --git a/web/src/room.ts b/web/src/room.ts
index c6479e43..88e9a65e 100644
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -19,6 +19,7 @@ import { mergeMode, renderPolicy } from "./policy";
 import { renderProfile } from "./profile";
 import { changesSummary, fetchSummary, focusApproval, type Summary } from "./summary";
 import { PendingActs } from "./pending";
+import { trackPinned } from "./pinned";
 import { RoomState } from "./room-state";
 import { mountViews } from "./roomview";
 import type { Dashboard } from "./dashboards";
@@ -182,27 +183,13 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   const showRail = (sum: Summary) =>
     pane.show(sum.flow, sum.status.phase, Date.now(), Number(sum.cursor?.replace("seq:", "")) || 0, sum.queued?.items?.length ?? 0,
       sum.status.policy ? mergeMode(sum.status.policy) : undefined);
-  // The pinned block (the unsandboxed banner, then the header) and the dock place the sticky rail between them.
-  let ro: ResizeObserver | undefined;
-  if (typeof ResizeObserver !== "undefined") {
-    const size = () => {
-      const banner = sandbox.hidden ? 0 : sandbox.offsetHeight;
-      app.style.setProperty("--banner-h", `${banner}px`);
-      app.style.setProperty("--header-h", `${banner + header.offsetHeight}px`);
-      app.style.setProperty("--dock-h", `${footer.offsetHeight}px`);
-      // The header strip's left edge, past the lockup: on a wide screen the conversation and the
-      // composer start there (app.css), one left edge from the title down.
-      app.style.setProperty("--strip-x", `${header.querySelector<HTMLElement>(":scope > .strip")?.offsetLeft ?? 16}px`);
-    };
-    ro = new ResizeObserver(size);
-    ro.observe(header);
-    // The lockup's width moves the strip when the display face loads; the header's size may not.
-    const lockup = header.querySelector(".brand");
-    if (lockup) ro.observe(lockup);
-    ro.observe(sandbox);
-    ro.observe(footer);
-    size();
-  }
+  // The pinned block (the unsandboxed banner, then the header) and the dock place the sticky rail between
+  // them. The header strip's left edge, past the lockup: on a wide screen the conversation and the composer
+  // start there (app.css), one left edge from the title down. The lockup's width moves it when the display
+  // face loads; the header's size may not.
+  const lockup = header.querySelector<HTMLElement>(".brand");
+  const untrack = trackPinned({ header, banner: sandbox, dock: footer, also: lockup ? [lockup] : [],
+    onSize: () => app.style.setProperty("--strip-x", `${header.querySelector<HTMLElement>(":scope > .strip")?.offsetLeft ?? 16}px`) });
   const views = mountViews(main, (seq) => fork.open(seq), () => snap?.you.principal);
   // The live tail: the transcript's last line while an agent runs (chat.ts liveTail).
   const tail = liveTail();
@@ -391,7 +378,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // mounted page, rewriting them in place every second. It stops with the page, and on
   // its own once the page has left app (a re-mount or the "no such room" page replaced it).
   const ticker = setInterval(() => {
-    if (!app.contains(header)) { clearInterval(ticker); ro?.disconnect(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
+    if (!app.contains(header)) { clearInterval(ticker); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
     else { needsPanelView.refresh(); refreshStrip(); rail.tick(Date.now()); }
   }, 1000);
   // The summary loads on mount, then at most once a second while events it folds arrive
@@ -637,7 +624,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       removeEventListener("hashchange", onHash);
       clearTimeout(refreshTimer);
       clearInterval(ticker);
-      ro?.disconnect();
+      untrack();
       scrollIndex.disconnect();
       rail.dispose();
       strip.dispose();
diff --git a/web/src/settings.ts b/web/src/settings.ts
index 8ca01e28..c6e41c84 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -14,6 +14,7 @@ import { bindingEditor } from "./binding-editor";
 import type { PolicyFile } from "./policy-editor";
 import { describeGuardrails, modeMeaning } from "./policy-describe";
 import { filterField } from "./filter";
+import { trackPinned } from "./pinned";
 import { decisionCounts, recentDecisions, type Recent } from "./decisions";
 import { REASONS } from "./reasons";
 import { mountBrand } from "./brand";
@@ -276,6 +277,7 @@ export function settingsFrame(app: HTMLElement, title: string, section: Section,
   header.append(headerActions);
   const main = el("main", undefined, "settings");
   main.id = "main";
+  trackPinned({ header });
   const nav = sectionNav(section, get);
   if (!nav) {
     app.replaceChildren(header, main);
diff --git a/web/src/shell.ts b/web/src/shell.ts
index b6c39bd1..67bbdd17 100644
--- a/web/src/shell.ts
+++ b/web/src/shell.ts
@@ -5,6 +5,7 @@
 // Routines, Policies, Learning, System and the room page build their own headers.
 
 import { mountBrand } from "./brand";
+import { trackPinned } from "./pinned";
 import { breadcrumb } from "./settings";
 import { ensureSkipLink, mountPrimaryNav, mountSystemLink, type NavSection } from "./settingslink";
 import { mountThemeButton, type ThemeController } from "./theme";
@@ -47,5 +48,6 @@ export function mountShell(app: HTMLElement, opts: ShellOptions): Shell {
   const main = document.createElement("main");
   main.id = "main";
   app.replaceChildren(header, main);
+  trackPinned({ header });
   return { header, main };
 }
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2212 passed | 9 skipped`.

- [ ] **Step 5: Look at it in a browser.** jsdom has no layout. Run `npm run preview` in `web/`, open `/preview/full.html` (a room), `/preview/list.html` (Rooms) and `/preview/preview.html` at 320, 390, 720x450, 768, 1024, 1280 and 1440 px wide. In the console, `document.documentElement.scrollWidth - innerWidth` is 0. At 768 px the header is 116 px tall and scrolls away. At 720x450 neither the header nor the message box is pinned.

- [ ] **Step 6: Commit**

```bash
git add web/DESIGN.md web/preview/page.ts web/src/app.css web/src/lessons.ts web/src/pinned.ts web/src/room.ts web/src/settings.ts web/src/shell.ts web/test/brand-style.test.ts web/test/layout.test.ts web/test/polish.test.ts web/test/strip.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): keep the title readable and the page in view under 960 px"
```

### Task 2: Keyboard focus clears what is pinned

**Requirement:** T4. With the keyboard, 18 of the 35 stops in a room landed behind the header or the message box. One rule on the root replaces three partial ones.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Test: `web/test/layout.test.ts`
- Test: `web/test/needs.test.ts`

**Interfaces:**

- Consumes: `--header-h` and `--dock-h` from Task 1.
- Produces: Nothing new.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/layout.test.ts b/web/test/layout.test.ts
index 37872cb8..f7389843 100644
--- a/web/test/layout.test.ts
+++ b/web/test/layout.test.ts
@@ -42,6 +42,15 @@ describe("the header leaves room for the page", () => {
   });
 });
 
+describe("a focused or linked element clears what is pinned", () => {
+  it("pads the root's scroll by the header and the dock", () => {
+    expect(css).toMatch(/:root \{ scroll-padding-block:\s*calc\(var\(--header-h, 72px\) \+ 8px\) calc\(var\(--dock-h, 0px\) \+ 8px\)/);
+  });
+  it("adds neither height a second time as a margin", () => {
+    expect(css).not.toMatch(/scroll-margin[^;}]*--(header|dock)-h/);
+  });
+});
+
 describe("trackPinned", () => {
   let fire: () => void;
   beforeEach(() => vi.stubGlobal("ResizeObserver", class {
diff --git a/web/test/needs.test.ts b/web/test/needs.test.ts
index 102f7e10..2ab813f2 100644
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -971,8 +971,8 @@ describe("the dock never hides a decision", () => {
     const { phone, rest } = split();
     expect(phone).toMatch(/\.room-body \{[^}]*padding-bottom: var\(--dock-h/);
     expect(rest).not.toMatch(/\.room-body \{[^}]*padding-bottom: var\(--dock-h/);
-    expect(css).toMatch(/\.approval, \.needs-other li\.need \{ scroll-margin-bottom: calc\(var\(--dock-h/);
-    expect(css).toMatch(/\.approval-decide \{ scroll-margin-bottom: calc\(var\(--dock-h/);
+    // Scrolled to, a card clears the dock by the root's scroll padding, not by a margin of its own.
+    expect(css).toMatch(/:root \{ scroll-padding-block: [^}]*var\(--dock-h/);
     expect(css).toMatch(/\.page-header, \.page-dock \{ position: sticky; \}/);
     expect(css).not.toContain("Static, not sticky");
   });
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/layout.test.ts test/needs.test.ts)
```

Expected:

```text
FAIL test/layout.test.ts > a focused or linked element clears what is pinned > pads the root's scroll by the header and the dock
FAIL test/layout.test.ts > a focused or linked element clears what is pinned > adds neither height a second time as a margin
FAIL test/needs.test.ts > the dock never hides a decision > reserves the dock's height under the body on a phone only, and beside the cards at every width
AssertionError: expected '/* SPDX-License-Identifier: Apache-2.…' to match /:root \{ scroll-padding-block:\s*calc…/
AssertionError: expected '/* SPDX-License-Identifier: Apache-2.…' not to match /scroll-margin[^;}]*--(header|dock)-h/
AssertionError: expected '/* SPDX-License-Identifier: Apache-2.…' to match /:root \{ scroll-padding-block: [^}]*v…/
Tests 3 failed | 79 passed (82)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 23371f87..54d8c75d 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -241,7 +241,8 @@ opens it as a drawer, Run setup and Links with it. The header is pinned from 960
 title keeping at least 200 px beside the navigation. Under 960 px the navigation takes a row of its
 own and the header scrolls away; under 600 px of height (200 % zoom on a laptop) the dock is not
 pinned either. `pinned.ts` publishes what is pinned as `--header-h` and `--dock-h`, zero for a part
-that scrolls away. Phone breakpoints sit at 640 px (header and dock reflow, the settings nav becomes a
+that scrolls away, and the root's `scroll-padding-block` reads both, so nothing the keyboard or a
+link reaches lands under them. Phone breakpoints sit at 640 px (header and dock reflow, the settings nav becomes a
 scrolling row) and 720 px (settings forms, repository, decision and backtest tables stack into
 labelled rows without horizontal page scrolling). Policy modes use a native radio group labelled
 Off, Shadow and Live; Off serializes as `disabled`.
diff --git a/web/src/app.css b/web/src/app.css
index 0b245442..52119fd6 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -223,9 +223,10 @@ summary::before {
 }
 details[open] > summary::before { rotate: 45deg; }
 :is(.brief-summary, .tool summary, .step-calls > summary, .run-setup > summary)::before { margin: 0 0 0 2px; align-self: center; }
-[id], section.needs, .class-card, .binding-card, .approval, [tabindex="-1"] {
-  scroll-margin-top: calc(var(--header-h, 72px) + 16px);
-}
+/* What the browser scrolls to (a link's target, the focus moved by Tab) lands clear of the pinned header
+   and dock. The measured heights are on the root (pinned.ts), so one rule covers every element. */
+:root { scroll-padding-block: calc(var(--header-h, 72px) + 8px) calc(var(--dock-h, 0px) + 8px); }
+[id], section.needs, .class-card, .binding-card, .approval, [tabindex="-1"] { scroll-margin-top: 8px; }
 .skip-link {
   position: fixed; left: 16px; top: 12px; z-index: 50;
   padding: 8px 14px; border-radius: var(--radius-control);
@@ -981,9 +982,6 @@ a.need-go:hover { box-shadow: var(--shadow-border-hover); text-decoration: under
 .need-ack:focus { outline: none; }
 .stop-ack { font-size: var(--text-small); color: var(--muted-foreground); }
 .stop-ack:empty { display: none; }
-/* A card is scrolled to (the pill, a hash) clear of the sticky dock, buttons included. */
-.approval, .needs-other li.need { scroll-margin-bottom: calc(var(--dock-h, 0px) + 8px); }
-.approval-decide { scroll-margin-bottom: calc(var(--dock-h, 0px) + 8px); }
 /* Expired: no decision on offer; the word in the warning text colour, the bar quiet. */
 .approval[data-state="expired"]::before { background: var(--border); }
 .approval[data-state="expired"] .approval-deadline { color: var(--warning-foreground); font-weight: 700; }
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2214 passed | 9 skipped`.

- [ ] **Step 5: Look at it in a browser.** jsdom has no layout. Run `npm run preview` in `web/`, open `/preview/full.html` (a room), `/preview/list.html` (Rooms) and `/preview/preview.html` at 320, 390, 720x450, 768, 1024, 1280 and 1440 px wide. In the console, `document.documentElement.scrollWidth - innerWidth` is 0. Walk a room with Tab: no focused control is behind the header or the message box.

- [ ] **Step 6: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/test/layout.test.ts web/test/needs.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): keep keyboard focus clear of the header and the message box"
```

- [ ] **Open PR 1:** run `task check`, push `fix/web-header-room`, and open it with the title `fix(web): keep the header and the message box out of the way`.

## PR 2: keep every column and menu in the window

### Task 3: Every table column can be reached

**Requirement:** T2. Tables cut their last columns on a phone, and hid some. Text wraps, Rooms stacks below 960 px, a project's row stacks on a phone, and an unreadable repository's message spans its row.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/projects.ts`
- Modify: `web/src/rooms-table.ts`
- Modify: `web/src/settings.ts`
- Test: `web/test/layout.test.ts`
- Test: `web/test/projects.test.ts`
- Test: `web/test/rooms-table.test.ts`
- Test: `web/test/settings.test.ts`

**Interfaces:**

- Consumes: `table()` (`settings.ts`), `renderRoomsTable` (`rooms-table.ts`).
- Produces: `spanMessage(row, …message)` in `settings.ts` (local); `labelCells` in `projects.ts` (local).

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/layout.test.ts b/web/test/layout.test.ts
index f7389843..288808f4 100644
--- a/web/test/layout.test.ts
+++ b/web/test/layout.test.ts
@@ -42,6 +42,43 @@ describe("the header leaves room for the page", () => {
   });
 });
 
+describe("every column can be reached", () => {
+  it("stacks a room's row under 960 px and keeps the sort buttons", () => {
+    const narrow = media("(max-width: 959.98px)");
+    expect(decl(narrow, ".room-list tr")).toMatch(/display:\s*flex;\s*flex-wrap:\s*wrap/);
+    expect(decl(narrow, ".room-list th:not(:has(.sort))")).toMatch(/display:\s*none/);
+    expect(css).not.toMatch(/table\.rooms:not\(\.settings-table\)[^{]*td:nth-child[^{]*{\s*display:\s*none/);
+  });
+  it("stacks a project's row on a phone and hides none of its cells", () => {
+    const phone = media("(max-width: 600px)");
+    expect(decl(phone, ".project-table tr")).toMatch(/display:\s*flex;\s*flex-wrap:\s*wrap/);
+    expect(phone).not.toMatch(/\.project-(index|members) td[^{]*{\s*display:\s*none/);
+  });
+  it("wraps a repository's name and a table's words instead of pushing columns out", () => {
+    expect(decl(css, ".rooms td.repo")).toMatch(/overflow-wrap:\s*anywhere/);
+    expect(decl(css, ".project-index .project-issue")).toMatch(/overflow-wrap:\s*anywhere/);
+    expect(decl(css, ".project-index .project-issue")).not.toMatch(/nowrap/);
+    expect(decl(css, ".settings .settings-table td")).toMatch(/overflow-wrap:\s*anywhere/);
+  });
+  it("keeps a select inside its row, whatever its longest option", () => {
+    expect(decl(css, "select")).toMatch(/max-width:\s*100%/);
+    expect(decl(css, "label:has(> select)")).toMatch(/max-width:\s*100%/);
+  });
+});
+
+describe("a stacked repository row", () => {
+  it("leaves its cells the grid's width: a 1 % column belongs to the wide table alone", () => {
+    expect(css).toMatch(/@media \(min-width: 720\.02px\) \{[^@]*\.repo-table[^@]*width: 1%/);
+    expect(css.match(/\.repo-table[^{}]*\{ width: 1%/g)).toHaveLength(1);
+  });
+});
+
+describe("a badge in a table", () => {
+  it("is never broken inside its word", () => {
+    expect(decl(css, ".settings .settings-table .mode-badge")).toMatch(/white-space:\s*nowrap/);
+  });
+});
+
 describe("a focused or linked element clears what is pinned", () => {
   it("pads the root's scroll by the header and the dock", () => {
     expect(css).toMatch(/:root \{ scroll-padding-block:\s*calc\(var\(--header-h, 72px\) \+ 8px\) calc\(var\(--dock-h, 0px\) \+ 8px\)/);
diff --git a/web/test/projects.test.ts b/web/test/projects.test.ts
index 5da845db..b3f8c82b 100644
--- a/web/test/projects.test.ts
+++ b/web/test/projects.test.ts
@@ -90,6 +90,8 @@ describe("mountProjects", () => {
     expect(trs[0].querySelector(".project-issue")?.textContent).toBe("acme/platform#412");
     expect([...trs[0].querySelectorAll("td")].slice(1).map((td) => td.textContent)).toEqual(["2", "4 of 6", "1", "2"]);
     expect(trs[0].querySelector(".needs-pill")?.textContent).toBe("1");
+    // A phone stacks the cells: each after the name carries its column's word.
+    expect([...trs[0].querySelectorAll<HTMLElement>("td")].map((td) => td.dataset.label)).toEqual([undefined, "Repositories", "Progress", "Needs you", "Open"]);
     expect(trs[1].querySelector(".needs-pill")).toBeNull();
     // A title is GitHub's text, never markup.
     expect(trs[1].querySelector("a.task-link")?.textContent).toBe("<img src=x onerror=alert(1)>");
diff --git a/web/test/rooms-table.test.ts b/web/test/rooms-table.test.ts
index f003a643..2fec0500 100644
--- a/web/test/rooms-table.test.ts
+++ b/web/test/rooms-table.test.ts
@@ -59,7 +59,7 @@ describe("renderRoomsTable", () => {
     const host = document.createElement("div");
     const t = renderRoomsTable(host, { ...quiet, rows, sort: DEFAULT_SORT });
     expect(host.firstElementChild).toBe(t);
-    expect(t.className).toBe("rooms");
+    expect(t.className).toBe("rooms room-list");
     expect(t.getAttribute("aria-label")).toBe("Rooms");
     const ths = [...t.querySelectorAll("thead th")];
     expect(ths.map((th) => th.textContent)).toEqual(["Needs you", "Task", "Repository", "Status", "PR", "Last activity↓", "Room"]);
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
index e5ae77cd..136018d9 100644
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -380,6 +380,11 @@ describe("the system, index and evidence pages", () => {
     expect(ths.every((th) => th.scope === "col")).toBe(true);
     expect(rows[1][0]).toBe("Smana/broken");
     expect(rows[1][1]).toMatch(/^Not readable: /);
+    // One message across the row, never beside numbers it has nothing to do with.
+    expect(rows[1]).toHaveLength(2);
+    const message = app.querySelectorAll<HTMLTableRowElement>("table.repo-table tbody tr")[1].cells[1];
+    expect(message.colSpan).toBe(4);
+    expect(message.dataset.label).toBeUndefined();
     expect(app.querySelector('table.repo-table a[href="/policies/Smana/cloud-native-ref"]')).not.toBeNull();
   });
 
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/layout.test.ts test/projects.test.ts test/rooms-table.test.ts test/settings.test.ts)
```

Expected:

```text
FAIL test/layout.test.ts > every column can be reached > stacks a room's row under 960 px and keeps the sort buttons
FAIL test/layout.test.ts > every column can be reached > stacks a project's row on a phone and hides none of its cells
FAIL test/layout.test.ts > every column can be reached > wraps a repository's name and a table's words instead of pushing columns out
FAIL test/layout.test.ts > every column can be reached > keeps a select inside its row, whatever its longest option
FAIL test/layout.test.ts > a stacked repository row > leaves its cells the grid's width: a 1 % column belongs to the wide table alone
FAIL test/layout.test.ts > a badge in a table > is never broken inside its word
… and 3 more
AssertionError: rule .room-list tr: expected null not to be null
AssertionError: rule .project-table tr: expected null not to be null
AssertionError: expected ' white-space: nowrap; ' to match /overflow-wrap:\s*anywhere/
Tests 9 failed | 104 passed (113)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 54d8c75d..f8e2cd44 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -242,7 +242,9 @@ title keeping at least 200 px beside the navigation. Under 960 px the navigation
 own and the header scrolls away; under 600 px of height (200 % zoom on a laptop) the dock is not
 pinned either. `pinned.ts` publishes what is pinned as `--header-h` and `--dock-h`, zero for a part
 that scrolls away, and the root's `scroll-padding-block` reads both, so nothing the keyboard or a
-link reaches lands under them. Phone breakpoints sit at 640 px (header and dock reflow, the settings nav becomes a
+link reaches lands under them. No table column is ever
+unreachable: Rooms stacks each room into a short block under 960 px, Projects under 600 px, and a
+long repository name wraps. Phone breakpoints sit at 640 px (header and dock reflow, the settings nav becomes a
 scrolling row) and 720 px (settings forms, repository, decision and backtest tables stack into
 labelled rows without horizontal page scrolling). Policy modes use a native radio group labelled
 Off, Shadow and Live; Off serializes as `disabled`.
diff --git a/web/src/app.css b/web/src/app.css
index 52119fd6..fe1006c7 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -646,7 +646,7 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
 
 /* Chat view */
 .msg { margin: 14px 0; max-width: var(--log-w); }
-.msg-head { color: var(--muted-foreground); font-size: var(--text-small); display: flex; gap: 8px; align-items: baseline; margin-bottom: 3px; }
+.msg-head { color: var(--muted-foreground); font-size: var(--text-small); display: flex; flex-wrap: wrap; gap: 0 8px; align-items: baseline; margin-bottom: 3px; }
 .msg-head time, .t-time { margin-left: auto; color: var(--placeholder); white-space: nowrap; }
 /* --bubble-bg is the bubble's own surface: a long message's fade (below) ends in it. */
 .bubble {
@@ -1116,6 +1116,9 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .closed-hint button { min-height: 0; padding: 0; border: 0; background: transparent; color: var(--link); font: inherit; font-weight: 700; }
 .closed-hint button:hover { box-shadow: none; text-decoration: underline; }
 .list-tools label, .list-tools select, .list-tools button { min-height: var(--hit); }
+/* A select is as wide as its longest option, which a repository's name sets: never past its row. */
+select { min-width: 0; max-width: 100%; box-sizing: border-box; }
+label:has(> select) { min-width: 0; max-width: 100%; }
 /* More holds the secondary acts (Investigate with an agent) beside New task, the one primary. */
 .list-tools .more-menu { position: relative; margin-left: auto; }
 .list-tools [data-act="more"] { padding: 0 14px; font-weight: 400; }
@@ -1205,20 +1208,36 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rooms .row-status[data-kind="finished"] .row-status-icon, .rooms .row-status[data-kind="done"] .row-status-icon { color: var(--success); }
 .rooms .row-status[data-kind="failed"] .row-status-icon { color: var(--destructive); }
 .rooms .repo, .rooms .room-id { color: var(--muted-foreground); }
-.rooms td.repo { white-space: nowrap; } /* an owner/name reads whole; the task and the status wrap */
+/* An ordinary owner/name reads on one or two lines; one as long as GitHub allows breaks anywhere, so it
+   never pushes the columns after it out of the window. */
+.rooms td.repo { min-width: 14ch; overflow-wrap: anywhere; }
+/* Under 960 px seven columns do not fit: a room is a short block, the task and its needs first, the
+   status under them, then the repository, the PR, the last activity and the room id on quiet lines. The
+   header row stays as the sort buttons. */
+@media (max-width: 959.98px) {
+  .room-list, .room-list thead, .room-list tbody { display: block; }
+  .room-list tr { display: flex; flex-wrap: wrap; gap: 2px 12px; padding: 10px 12px; border-bottom: 1px solid var(--border); }
+  .room-list tbody tr:last-child { border-bottom: 0; }
+  .room-list thead tr { padding-block: 0; }
+  .room-list :is(th, td), .room-list .room-row td:first-child { width: auto; min-width: 0; padding: 0; border: 0; }
+  .room-list th:not(:has(.sort)) { display: none; }
+  .room-list th .sort { margin: 0; }
+  .room-list td:empty { display: none; }
+  .room-list .room-row td:nth-child(2) { flex: 1 1 60%; overflow-wrap: anywhere; }
+  .room-list .room-row td.status { flex: 1 0 100%; }
+  .room-list .room-row td:is(.repo, :nth-child(n+5)) { font-size: var(--text-small); color: var(--muted-foreground); }
+  .room-list .room-row td:nth-child(5)::before { content: "PR "; }
+  .room-list tr:not(.room-row) td { flex: 1 0 100%; }
+}
 @media (max-width: 600px) {
-  /* A phone keeps what needs you, the task and its status on the room list; settings tables stack via the 720px rules. */
-  table.rooms:not(.settings-table):not(.project-table) th:nth-child(3), table.rooms:not(.settings-table):not(.project-table) td:nth-child(3),
-  table.rooms:not(.settings-table):not(.project-table) th:nth-child(n+5), table.rooms:not(.settings-table):not(.project-table) td:nth-child(n+5) { display: none; }
+  .room-list th:is(:nth-child(3), :nth-child(5)) { display: none; } /* one row of sort buttons */
   .rooms .row-status { font-size: var(--text-small); }
-  .rooms th:first-child { white-space: normal; } /* "Needs / you" on two lines, not a wide column */
-  .rooms th, .rooms td { padding: 8px 10px; }
 }
 
 /* Projects (projects.ts). The index and a project's member tables are rooms tables: the same
    card, the same stretched row link, the same status line. Their first column is the name. */
 .rooms.project-table th:first-child, .rooms.project-table .room-row td:first-child { width: auto; white-space: normal; }
-.project-index .project-issue { color: var(--muted-foreground); font-size: var(--text-small); white-space: nowrap; }
+.project-index .project-issue { color: var(--muted-foreground); font-size: var(--text-small); overflow-wrap: anywhere; }
 .project { padding-bottom: var(--space-8); }
 .project-summary { display: flex; flex-wrap: wrap; gap: 4px 16px; align-items: center; margin: 0; padding: 0 16px; font-variant-numeric: tabular-nums; }
 .project-summary .project-progress { font-weight: 700; }
@@ -1232,11 +1251,15 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .project-footer, .project-empty { margin: 0; padding: 12px 16px 0; color: var(--muted-foreground); font-size: var(--text-small); }
 .project-empty a { color: var(--link); }
 @media (max-width: 600px) {
-  /* A phone keeps the project, its progress and what needs you. */
-  .project-index th:nth-child(2), .project-index td:nth-child(2),
-  .project-index th:nth-child(5), .project-index td:nth-child(5) { display: none; }
-  /* A member keeps its issue, its status and its pull requests. */
-  .project-members th:nth-child(4), .project-members td:nth-child(4) { display: none; }
+  /* A phone stacks a project's cells under its name, each with its column's word. */
+  .project-table, .project-table tbody { display: block; }
+  .project-table thead { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
+  .project-table tr { display: flex; flex-wrap: wrap; gap: 2px 12px; padding: 10px 12px; border-bottom: 1px solid var(--border); }
+  .project-table tbody tr:last-child { border-bottom: 0; }
+  .rooms.project-table td, .rooms.project-table .room-row td:first-child { min-width: 0; padding: 0; border: 0; overflow-wrap: anywhere; }
+  .project-table td:is(:first-child, .status) { flex: 1 0 100%; }
+  .project-table td:empty { display: none; }
+  .project-table td[data-label]::before { content: attr(data-label) " "; color: var(--muted-foreground); font-size: var(--text-small); }
 }
 
 /* Approval card: the plain-words block leads, the raw command folds under details. */
@@ -1693,9 +1716,18 @@ main.settings.approval-memory > p { max-width: 56ch; }
 .settings { margin: 0 16px; }
 .settings .settings-table { width: 100%; margin: 0 0 16px; }
 .settings .repo-table th:first-child, .settings .repo-table td:first-child { min-width: 24ch; }
-.settings .repo-table th:nth-child(n+2):nth-child(-n+4), .settings .repo-table td:nth-child(n+2):nth-child(-n+4) { width: 1%; white-space: nowrap; }
-/* A policy's repositories: the name stays on one line, and the other columns take the rest. */
-.settings .consumers td:first-child, .settings .impact td:first-child, .settings .policy-table td:first-child, .settings .policy-table td:last-child { white-space: nowrap; }
+@media (min-width: 720.02px) { /* a phone stacks the cells: their width is the grid's there */
+  .settings .repo-table th:nth-child(n+2):nth-child(-n+4), .settings .repo-table td:not([colspan]):nth-child(n+2):nth-child(-n+4) { width: 1%; }
+}
+.settings .settings-table th { white-space: normal; }
+.settings .settings-table td { overflow-wrap: anywhere; }
+.settings .settings-table .mode-badge { display: inline-block; white-space: nowrap; } /* one word: never broken */
+.settings .evidence-table td:first-child { min-width: 16ch; }
+/* A policy's name and its count stay on one line, and what it allows takes the rest. */
+.settings .policy-table td:first-child, .settings .policy-table td:last-child { white-space: nowrap; }
+.settings .consumers td:first-child, .settings .impact td:first-child { min-width: 24ch; }
+/* A repository the factory could not read says why across the whole row. */
+.settings .repo-table td[colspan] { color: var(--muted-foreground); }
 .breadcrumb {
   display: flex; flex-wrap: wrap; gap: 4px 8px; align-items: center; margin-bottom: 8px;
   font-size: var(--text-small); color: var(--muted-foreground);
@@ -1870,7 +1902,7 @@ a.mode-badge:hover { text-decoration: underline; }
   .settings .repo-table tr + tr, .settings .decisions-table tr + tr, .settings .backtest-table tr + tr, .settings .timeline table tr + tr, .settings .bindings tr + tr, .settings .consumers tr + tr, .settings .policy-table tr + tr, .settings .evidence-table tr + tr { border-top: 1px solid var(--border); }
   .settings .repo-table td, .settings .decisions-table td, .settings .backtest-table td, .settings .timeline table td, .settings .bindings td, .settings .consumers td, .settings .policy-table td, .settings .evidence-table td { padding: 0; border: 0; overflow-wrap: anywhere; }
   .settings .repo-table td { display: block; }
-  .settings .repo-table td:first-child { grid-column: 1 / -1; }
+  .settings .repo-table td:is(:first-child, [colspan]) { grid-column: 1 / -1; }
   .settings .repo-table td:nth-child(n + 2) { font-size: var(--text-small); color: var(--muted-foreground); }
   .settings .repo-table td:nth-child(n + 2)[data-label]::before { content: attr(data-label) ": "; }
   .settings .decisions-table td, .settings .backtest-table td, .settings .timeline table td, .settings .bindings td, .settings .consumers td, .settings .policy-table td, .settings .evidence-table td { display: grid; grid-template-columns: 9.5rem minmax(0, 1fr); gap: 8px; font-size: var(--text-small); align-items: baseline; }
@@ -2230,13 +2262,13 @@ a.mode-badge:hover { text-decoration: underline; }
 .routine-configure-link:focus-visible, .routine-github-prompt-link:focus-visible {
   outline: 2px solid var(--ring); outline-offset: 2px;
 }
-.routine-editor { display: grid; gap: 16px; margin-bottom: 24px; }
+.routine-editor { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; margin-bottom: 24px; }
 .routine-editor-section {
-  display: grid; gap: 10px; margin: 0; padding: var(--space-4) 0;
+  min-width: 0; display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; margin: 0; padding: var(--space-4) 0;
   border: 0; border-top: 1px solid var(--border); border-radius: 0; background: transparent;
 }
 .routine-editor-section:first-of-type { border-top: 0; padding-top: 0; }
-.routine-editor-section legend { font-family: var(--font-display); font-size: var(--text-heading); line-height: var(--leading-heading); font-weight: 700; padding: 0; margin-bottom: 4px; }
+.routine-editor-section legend { max-width: 100%; overflow-wrap: anywhere; font-family: var(--font-display); font-size: var(--text-heading); line-height: var(--leading-heading); font-weight: 700; padding: 0; margin-bottom: 4px; }
 .routine-editor .editor-field :is(input, select) {
   min-height: var(--hit); padding: 6px 10px; background: var(--card); color: var(--foreground);
 }
diff --git a/web/src/projects.ts b/web/src/projects.ts
index ce3475ea..f895c47c 100644
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -70,6 +70,12 @@ export function staleWords(observedAt: string | undefined, nowMs: number): strin
 
 const INDEX_COLUMNS = ["Project", "Repositories", "Progress", "Needs you", "Open"];
 
+// labelCells names each cell after the first by its column, for the phone's stacked rows (app.css).
+function labelCells(tr: HTMLTableRowElement, columns: string[]): HTMLTableRowElement {
+  [...tr.cells].forEach((td, i) => { if (i > 0 && !td.classList.contains("status")) td.dataset.label = columns[i]; });
+  return tr;
+}
+
 function indexRow(row: ProjectRow): HTMLTableRowElement {
   // The link is stretched over its row in CSS (.task-link::after), as a room's is.
   const name = cell("td", el("a", { className: "task-link", href: `/projects/${encodeURIComponent(row.id)}`, textContent: row.title }));
@@ -79,7 +85,7 @@ function indexRow(row: ProjectRow): HTMLTableRowElement {
   if (row.needsYou > 0) needs.append(el("span", { className: "needs-pill", textContent: String(row.needsYou), title: `${row.needsYou} need you` }));
   const tr = el("tr", { className: "room-row" });
   tr.append(name, cell("td", String(row.repositories)), cell("td", progressWords(row.progress)), needs, cell("td", String(row.open)));
-  return tr;
+  return labelCells(tr, INDEX_COLUMNS);
 }
 
 // mountProjects renders /projects: one table of the projects the viewer may read, the open ones
@@ -204,7 +210,7 @@ function memberRow(m: ProjectMember, repository: string): HTMLTableRowElement {
   if (links.childElementCount > 0) prs.append(links);
   // The room's status line when it has one, else the issue's own state as a chip.
   tr.append(name, statusCell(m.status, m.state === "closed" ? "Closed" : "Open"), prs, cell("td", m.costMicroUSD > 0 ? usd(m.costMicroUSD) : "—"));
-  return tr;
+  return labelCells(tr, MEMBER_COLUMNS);
 }
 
 function groupSection(g: ProjectGroup): HTMLElement {
diff --git a/web/src/rooms-table.ts b/web/src/rooms-table.ts
index f7b99f1d..8aedf6bf 100644
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -306,7 +306,7 @@ const mounted = new WeakMap<HTMLElement, Mounted>();
 
 function build(opts: RoomsTableOptions): Mounted {
   const table = document.createElement("table");
-  table.className = "rooms";
+  table.className = "rooms room-list";
   const m: Mounted = { table, tbody: document.createElement("tbody"), heads: new Map(), opts };
   const head = document.createElement("tr");
   for (const h of COLUMNS) {
diff --git a/web/src/settings.ts b/web/src/settings.ts
index c6e41c84..41b86abb 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -557,6 +557,15 @@ function closestCell(r: Report): string | Node {
   return wrap;
 }
 
+// spanMessage puts one message in place of every cell after a row's name.
+function spanMessage(row: HTMLTableRowElement, ...message: (string | Node)[]): void {
+  const td = row.cells[1];
+  td.colSpan = row.cells.length - 1;
+  delete td.dataset.label; // no column's label describes it
+  td.replaceChildren(...message);
+  while (row.cells.length > 2) row.cells[2].remove();
+}
+
 async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeController) {
   const main = settingsFrame(app, "Policies", "/policies", theme, get);
   main.replaceChildren(loadingSkeleton("Loading policies"));
@@ -621,10 +630,7 @@ async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
       } catch (e) {
         const msg = e instanceof Error ? e.message : String(e);
         cells[0].replaceChildren(repo);
-        cells[1].replaceChildren(`Not readable: ${explain(msg)}`);
-        cells[2].replaceChildren("-");
-        cells[3].replaceChildren("-");
-        cells[4].replaceChildren("-");
+        spanMessage(row, `Not readable: ${explain(msg)}`);
         return;
       }
       row.dataset.object = report.repositoryObject ?? "";
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2220 passed | 9 skipped`.

- [ ] **Step 5: Look at it in a browser.** jsdom has no layout. Run `npm run preview` in `web/`, open `/preview/full.html` (a room), `/preview/list.html` (Rooms) and `/preview/preview.html` at 320, 390, 720x450, 768, 1024, 1280 and 1440 px wide. In the console, `document.documentElement.scrollWidth - innerWidth` is 0. Check Rooms, Projects, a project, Policies, Evidence and the routine editor. At 320 px a repository's counts read on normal lines, not one letter per line.

- [ ] **Step 6: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/projects.ts web/src/rooms-table.ts web/src/settings.ts web/test/layout.test.ts web/test/projects.test.ts web/test/rooms-table.test.ts web/test/settings.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): keep every table column reachable from 320 px up"
```

### Task 4: The More menu stays in the window

**Requirement:** T3. The menu hangs from its button's right edge. When the toolbar wraps, the button is on the left and 144 px of the menu left the window.

**Files:**

- Modify: `web/src/app.css`
- Modify: `web/src/view.ts`
- Test: `web/test/view.test.ts`

**Interfaces:**

- Consumes: `moreMenu` (`view.ts`).
- Produces: `inWindow(left: number, right: number, width: number, gap?: number): number` in `view.ts`.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/view.test.ts b/web/test/view.test.ts
index 2fcd9cc4..23c2ccab 100644
--- a/web/test/view.test.ts
+++ b/web/test/view.test.ts
@@ -1,6 +1,6 @@
 import { afterEach, describe, expect, it, vi } from "vitest";
 import { nav } from "../src/api";
-import { listRooms, newRoomForm, RoomLog, rowCells, sortRooms, type RoomRow } from "../src/view";
+import { inWindow, listRooms, moreMenu, newRoomForm, RoomLog, rowCells, sortRooms, type RoomRow } from "../src/view";
 
 const row = (text: string) => { const p = document.createElement("p"); p.textContent = text; return p; };
 
@@ -534,6 +534,26 @@ describe("the room list's layout", () => {
   });
 });
 
+describe("the More menu's place", () => {
+  it.each([
+    ["fits where it hangs", 1152, 1408, 1440, 0],
+    ["leaves the window on the left", -144, 121, 768, 152],
+    ["leaves it on the right", 600, 900, 768, -140],
+    ["is wider than the window: its left edge wins", -10, 400, 390, 18],
+  ])("%s", (_, left, right, width, dx) => expect(inWindow(left, right, width)).toBe(dx));
+  it("slides an open menu back into the window", () => {
+    const box = moreMenu(() => {});
+    document.body.append(box);
+    const menu = box.querySelector<HTMLElement>(".more-items")!;
+    vi.spyOn(menu, "getBoundingClientRect").mockReturnValue({ left: -144, right: 121 } as DOMRect);
+    vi.spyOn(document.documentElement, "clientWidth", "get").mockReturnValue(768);
+    box.querySelector<HTMLButtonElement>('[data-act="more"]')!.click();
+    expect(menu.style.translate).toBe("152px 0");
+    vi.restoreAllMocks();
+    box.remove();
+  });
+});
+
 describe("newRoomForm", () => {
   afterEach(() => vi.restoreAllMocks());
 
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/view.test.ts)
```

Expected:

```text
FAIL test/view.test.ts > the More menu's place > fits where it hangs
FAIL test/view.test.ts > the More menu's place > leaves the window on the left
FAIL test/view.test.ts > the More menu's place > leaves it on the right
FAIL test/view.test.ts > the More menu's place > is wider than the window: its left edge wins
FAIL test/view.test.ts > the More menu's place > slides an open menu back into the window
TypeError: inWindow is not a function
AssertionError: expected '' to be '152px 0' // Object.is equality
Tests 5 failed | 51 passed (56)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/src/app.css b/web/src/app.css
index fe1006c7..7a9cd4ee 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1122,7 +1122,7 @@ label:has(> select) { min-width: 0; max-width: 100%; }
 /* More holds the secondary acts (Investigate with an agent) beside New task, the one primary. */
 .list-tools .more-menu { position: relative; margin-left: auto; }
 .list-tools [data-act="more"] { padding: 0 14px; font-weight: 400; }
-.more-items { position: absolute; right: 0; top: calc(100% + 4px); z-index: 2; min-width: 16em; padding: 4px; background: var(--card); border: 1px solid var(--border); border-radius: var(--radius-row); box-shadow: var(--shadow-dock); }
+.more-items { position: absolute; right: 0; top: calc(100% + 4px); z-index: 2; min-width: min(16em, calc(100vw - 16px)); box-sizing: border-box; padding: 4px; background: var(--card); border: 1px solid var(--border); border-radius: var(--radius-row); box-shadow: var(--shadow-dock); }
 .more-items[hidden] { display: none; }
 .more-items [role="menuitem"] { display: block; width: 100%; text-align: left; border: 0; background: transparent; font-weight: 400; padding: 0 10px; }
 .more-items [role="menuitem"]:hover, .more-items [role="menuitem"]:focus-visible { background: color-mix(in srgb, var(--primary) 8%, var(--card)); }
diff --git a/web/src/view.ts b/web/src/view.ts
index 79bdb321..7e66a9e3 100644
--- a/web/src/view.ts
+++ b/web/src/view.ts
@@ -437,6 +437,13 @@ export const roomId = /^[a-z2-7]{8}$/;
 // searchDebounce is how long the search box waits after a keystroke before it filters the rows.
 export const searchDebounce = 150;
 
+// inWindow is how far a box from left to right must slide to sit 8 px inside a window this wide; the
+// left edge wins when the box is wider than the window.
+export function inWindow(left: number, right: number, width: number, gap = 8): number {
+  const dx = Math.min(0, width - gap - right);
+  return left + dx < gap ? gap - left : dx;
+}
+
 // moreMenu is the filters row's secondary actions behind a "More" button, beside New task: for
 // now one, Investigate with an agent, which opens the live-session form (open). The menu closes
 // on a choice, Escape (focus back on the button) or a click elsewhere.
@@ -466,13 +473,26 @@ export function moreMenu(open: () => void): HTMLElement {
   item.setAttribute("aria-description", item.title);
   menu.append(item);
   const away = (e: Event) => { if (!box.contains(e.target as Node)) show(false); };
+  // The menu hangs from the button's right edge. The toolbar wraps, so the button may sit at either
+  // side of the window: the menu slides by what would leave it.
+  const place = () => {
+    menu.style.translate = "";
+    const r = menu.getBoundingClientRect();
+    const dx = inWindow(r.left, r.right, document.documentElement.clientWidth);
+    if (dx) menu.style.translate = `${dx}px 0`;
+  };
   const show = (on: boolean) => {
     menu.hidden = !on;
     btn.setAttribute("aria-expanded", String(on));
     if (on) {
+      place();
       document.addEventListener("click", away);
+      addEventListener("resize", place);
       item.focus();
-    } else document.removeEventListener("click", away);
+    } else {
+      document.removeEventListener("click", away);
+      removeEventListener("resize", place);
+    }
   };
   btn.onclick = () => show(menu.hidden);
   item.onclick = () => {
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2225 passed | 9 skipped`.

- [ ] **Step 5: Look at it in a browser.** jsdom has no layout. Run `npm run preview` in `web/`, open `/preview/full.html` (a room), `/preview/list.html` (Rooms) and `/preview/preview.html` at 320, 390, 720x450, 768, 1024, 1280 and 1440 px wide. In the console, `document.documentElement.scrollWidth - innerWidth` is 0. Open More at every width: the menu is whole.

- [ ] **Step 6: Commit**

```bash
git add web/src/app.css web/src/view.ts web/test/view.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): keep the More menu inside the window"
```

- [ ] **Open PR 2:** run `task check`, push `fix/web-tables-reachable`, and open it with the title `fix(web): keep every column and menu in the window`.

## PR 3: keep a page still while it loads

### Task 5: Nothing moves while a page loads

**Requirement:** T5. Rooms shifted by up to 0.476 and a room by up to 1.016. The parts that arrive late now keep their place. A room shows its page once its first frame and its summary are in, or two seconds after the first frame.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/room.ts`
- Modify: `web/src/settingslink.ts`
- Test: `web/test/layout.test.ts`
- Test: `web/test/room.test.ts`

**Interfaces:**

- Consumes: `trackPinned` (Task 1).
- Produces: `app.dataset.loading` on a loading room, `nav[data-pending]` until the install answers.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/layout.test.ts b/web/test/layout.test.ts
index 288808f4..1f5f42ca 100644
--- a/web/test/layout.test.ts
+++ b/web/test/layout.test.ts
@@ -66,6 +66,20 @@ describe("every column can be reached", () => {
   });
 });
 
+describe("nothing moves while a page loads", () => {
+  it("gives the Rooms toolbar's repository select one width and keeps the hint's line", () => {
+    expect(decl(css, '.list-tools select[name="repo"]')).toMatch(/width:\s*15em/);
+    expect(decl(css, ".closed-hint[hidden]")).toMatch(/visibility:\s*hidden;\s*min-height:/);
+  });
+  it("keeps the navigation's place until the install answers", () => {
+    expect(decl(css, ".primary-nav[data-pending] > a[hidden]")).toMatch(/visibility:\s*hidden/);
+  });
+  it("draws a loading room's header at its usual height and the grey shapes alone under it", () => {
+    expect(decl(css, "[data-loading] .strip-band")).toMatch(/min-height:\s*144px/);
+    expect(decl(css, "[data-loading] > .room-body > :not(.skeleton)")).toMatch(/display:\s*none/);
+  });
+});
+
 describe("a stacked repository row", () => {
   it("leaves its cells the grid's width: a 1 % column belongs to the wide table alone", () => {
     expect(css).toMatch(/@media \(min-width: 720\.02px\) \{[^@]*\.repo-table[^@]*width: 1%/);
diff --git a/web/test/room.test.ts b/web/test/room.test.ts
index 1d15f041..84d2371f 100644
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -693,14 +693,29 @@ describe("the room page", () => {
     expect(p.app.querySelector<HTMLElement>("details.session")!.hidden).toBe(true);
   });
 
-  it("shows a skeleton stream until the first frame, then the stream alone", () => {
+  it("shows a skeleton stream until the room is ready, then the whole page at once", async () => {
     const p = page();
     const skeleton = p.app.querySelector<HTMLElement>(".skeleton")!;
     expect(skeleton.hidden).toBe(false);
     expect(skeleton.querySelectorAll(".sk-msg")).toHaveLength(3);
     expect(skeleton.getAttribute("aria-hidden")).toBe("true");
+    expect(p.app.dataset.loading).toBe("");
     p.join(snapshot(), 0);
+    expect(skeleton.hidden).toBe(false); // the summary and the needs are still on their way
+    await vi.advanceTimersByTimeAsync(0);
     expect(skeleton.hidden).toBe(true);
+    expect(p.app.dataset.loading).toBeUndefined();
+  });
+
+  it("waits two seconds at most for a slow summary, and never shows a page before its first frame", async () => {
+    const p = page((() => new Promise(() => {})) as unknown as typeof fetch);
+    await vi.advanceTimersByTimeAsync(5000);
+    expect(p.app.dataset.loading).toBe(""); // no frame yet
+    p.join(snapshot(), 0);
+    await vi.advanceTimersByTimeAsync(1999);
+    expect(p.app.dataset.loading).toBe("");
+    await vi.advanceTimersByTimeAsync(1);
+    expect(p.app.dataset.loading).toBeUndefined();
   });
 
   it("docks the composer at the bottom and disables Send while reconnecting or sealed", () => {
@@ -764,11 +779,12 @@ describe("the room page", () => {
       action: {}, expiresAt: "2099-01-01T00:00:00Z" });
     afterEach(() => { location.hash = ""; });
 
-    it("focuses the Approve button of the approval the hash names", () => {
+    it("focuses the Approve button of the approval the hash names, once the page shows", async () => {
       location.hash = "#01M4A";
       const p = page();
       document.body.append(p.app);
       p.join(snapshot({ approver: true }), 0, requested(1, "01M4A"));
+      await vi.advanceTimersByTimeAsync(0);
       expect(document.activeElement).toBe(p.app.querySelector("#approval-01M4A [data-act=approve]"));
       p.app.remove();
     });
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/layout.test.ts test/room.test.ts)
```

Expected:

```text
FAIL test/layout.test.ts > nothing moves while a page loads > gives the Rooms toolbar's repository select one width and keeps the hint's line
FAIL test/layout.test.ts > nothing moves while a page loads > keeps the navigation's place until the install answers
FAIL test/layout.test.ts > nothing moves while a page loads > draws a loading room's header at its usual height and the grey shapes alone under it
FAIL test/room.test.ts > the room page > shows a skeleton stream until the room is ready, then the whole page at once
FAIL test/room.test.ts > the room page > waits two seconds at most for a slow summary, and never shows a page before its first frame
AssertionError: rule .list-tools select[name="repo"]: expected null not to be null
AssertionError: rule .primary-nav[data-pending] > a[hidden]: expected null not to be null
AssertionError: rule [data-loading] .strip-band: expected null not to be null
Tests 5 failed | 99 passed (104)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index f8e2cd44..d2718443 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -242,7 +242,10 @@ title keeping at least 200 px beside the navigation. Under 960 px the navigation
 own and the header scrolls away; under 600 px of height (200 % zoom on a laptop) the dock is not
 pinned either. `pinned.ts` publishes what is pinned as `--header-h` and `--dock-h`, zero for a part
 that scrolls away, and the root's `scroll-padding-block` reads both, so nothing the keyboard or a
-link reaches lands under them. No table column is ever
+link reaches lands under them. A page that is still
+loading holds the places it knows (the navigation, the repository select, the closed-rooms line, the
+header of a room), and a room appears once, when its first state, summary and needs are in: layout
+shift stays under 0.1. No table column is ever
 unreachable: Rooms stacks each room into a short block under 960 px, Projects under 600 px, and a
 long repository name wraps. Phone breakpoints sit at 640 px (header and dock reflow, the settings nav becomes a
 scrolling row) and 720 px (settings forms, repository, decision and backtest tables stack into
diff --git a/web/src/app.css b/web/src/app.css
index 7a9cd4ee..c3ddbad7 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1068,6 +1068,14 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .evidence-stale { color: var(--warning-foreground); }
 .raw-events { margin-top: 8px; }
 .raw-events > summary { cursor: pointer; padding: 4px 0; }
+/* A room before its first state and summary (room.ts settled): the grey shapes alone, under a header
+   already as tall as it will be, so nothing the reader sees moves when the room appears. */
+[data-loading] > :is(.room-body, .page-dock) { visibility: hidden; }
+[data-loading] > .room-body > .skeleton { visibility: visible; }
+[data-loading] > .room-body > :not(.skeleton) { display: none !important; }
+[data-loading] .strip-crumbs[hidden] { display: block !important; visibility: hidden; min-height: var(--leading-small); }
+[data-loading] .strip-band { min-height: 144px; box-sizing: border-box; align-content: start; }
+@media (max-width: 640px) { [data-loading] .strip-band { min-height: 208px; } } /* its facts wrap under the status */
 /* Until the first frame (P9): three message shapes, pulsing where motion is welcome. */
 .skeleton { padding: 8px 16px; display: grid; gap: 12px; max-width: var(--log-w); }
 .sk-msg { height: 56px; border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card); }
@@ -1113,9 +1121,14 @@ button.deny:hover { background: color-mix(in srgb, var(--destructive) 10%, trans
 .list-tools .chip-filter button:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; }
 /* The closed hint (view.ts): the rooms that ended are on the closed view, one click away. */
 .closed-hint { margin: 0; padding: 0 16px 8px; color: var(--muted-foreground); font-size: var(--text-small); }
+/* The line keeps its place while it has nothing to say: it filled in over a table already on screen. */
+.closed-hint[hidden] { display: block !important; visibility: hidden; min-height: var(--leading-small); }
 .closed-hint button { min-height: 0; padding: 0; border: 0; background: transparent; color: var(--link); font: inherit; font-weight: 700; }
 .closed-hint button:hover { box-shadow: none; text-decoration: underline; }
 .list-tools label, .list-tools select, .list-tools button { min-height: var(--hit); }
+/* One width, whatever the repositories read after the first paint are called: a wider select wrapped the
+   toolbar and dropped the table. */
+.list-tools select[name="repo"] { width: 15em; }
 /* A select is as wide as its longest option, which a repository's name sets: never past its row. */
 select { min-width: 0; max-width: 100%; box-sizing: border-box; }
 label:has(> select) { min-width: 0; max-width: 100%; }
@@ -1942,6 +1955,7 @@ a.mode-badge:hover { text-decoration: underline; }
   border: 1px solid color-mix(in srgb, var(--brand-header-foreground) 22%, transparent);
   transition-property: background-color, border-color, color; transition-duration: 150ms; transition-timing-function: ease-out;
 }
+.primary-nav[data-pending] > a[hidden] { display: inline-flex !important; visibility: hidden; }
 .page-header .system-link {
   align-self: center; display: inline-flex; align-items: center; justify-content: center;
   min-width: var(--hit); min-height: var(--hit); box-sizing: border-box;
diff --git a/web/src/room.ts b/web/src/room.ts
index 88e9a65e..ccf04098 100644
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -76,8 +76,8 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   summaryError.hidden = true;
   lead.append(summaryError);
   const setup = mountRunSetup();
-  // Until the first frame, three grey message shapes stand where the stream will be:
-  // an empty page reads as broken (P9).
+  // Until the room is ready, three grey message shapes stand where the stream will be: an empty page
+  // reads as broken (P9). See settled, below.
   const skeleton = document.createElement("div");
   skeleton.className = "skeleton";
   skeleton.setAttribute("aria-hidden", "true");
@@ -180,6 +180,22 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   transcriptHead.replaceWith(viewToggle.el);
   rail.extras.append(setup.el);
   app.replaceChildren(sandbox, header, banner, roomBody, footer);
+  // The first state frame, summary and needs land apart, and each grew the header, the cards and the
+  // dock under the reader's eyes. data-loading (app.css) holds the header at its usual height and shows
+  // the grey shapes alone until all three are in, so the page appears once. Two seconds after
+  // the frame the page stops waiting for the other two.
+  app.dataset.loading = "";
+  let patience: ReturnType<typeof setTimeout> | undefined;
+  let summaryIn = false;
+  let needsIn = false;
+  const settled = () => {
+    if (app.dataset.loading === undefined || !snap || !summaryIn || !needsIn) return;
+    clearTimeout(patience);
+    delete app.dataset.loading;
+    skeleton.hidden = true;
+    follow.changed();
+    land(); // a link's card can be scrolled to only now
+  };
   const showRail = (sum: Summary) =>
     pane.show(sum.flow, sum.status.phase, Date.now(), Number(sum.cursor?.replace("seq:", "")) || 0, sum.queued?.items?.length ?? 0,
       sum.status.policy ? mergeMode(sum.status.policy) : undefined);
@@ -378,7 +394,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // mounted page, rewriting them in place every second. It stops with the page, and on
   // its own once the page has left app (a re-mount or the "no such room" page replaced it).
   const ticker = setInterval(() => {
-    if (!app.contains(header)) { clearInterval(ticker); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
+    if (!app.contains(header)) { clearInterval(ticker); clearTimeout(patience); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
     else { needsPanelView.refresh(); refreshStrip(); rail.tick(Date.now()); }
   }, 1000);
   // The summary loads on mount, then at most once a second while events it folds arrive
@@ -442,10 +458,14 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
         shown = key;
       }
       summaryError.hidden = lead.hidden = true;
+      summaryIn = true;
+      settled();
     }).catch((e) => {
       if (stopped || n < rendered) return;
       summaryError.textContent = e instanceof Error ? e.message : String(e);
       summaryError.hidden = lead.hidden = false;
+      summaryIn = true;
+      settled();
     });
   };
   const scheduleSummary = () => { refreshTimer ??= setTimeout(loadSummary, 1000); };
@@ -455,7 +475,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // the landing shows it and focuses nothing.
   let landed = false;
   const land = () => {
-    if (landed) return;
+    if (landed || app.dataset.loading !== undefined) return;
     let id = "";
     try { id = decodeURIComponent(location.hash.slice(1)); } catch { return; }
     if (id.startsWith("run=") || id === "screenshots" || id.startsWith("screenshots-")) return; // the run view's, not an approval
@@ -489,6 +509,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     // A state frame comes on every (re)connect: an invite may have changed the role.
     onState: (s: Snapshot, throughSeq: number) => {
       snap = s;
+      if (app.dataset.loading !== undefined) patience ??= setTimeout(() => { summaryIn = needsIn = true; settled(); }, 2000);
       mark = throughSeq;
       loadedThrough ??= throughSeq;
       follow.loaded(throughSeq); // the history the page loads is never "new below"
@@ -497,7 +518,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       showBanner();
       state.reset(s, throughSeq);
       if (s.following !== undefined) roomFollow.set(s.following, { inherited: Boolean(s.followInherited) });
-      needsPanelView.refresh();
+      void needsPanelView.refresh().finally(() => { needsIn = true; settled(); });
       showSandbox();
       refreshStrip();
       // One you for the page: the controls and the composer read it, and an invite that
@@ -536,7 +557,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       stopControl.refresh();
       showSession();
       refreshCapabilities(true);
-      skeleton.hidden = true;
+      settled();
       land();
     },
     onEvent: (e) => {
@@ -577,7 +598,6 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       stopControl.refresh();
       showSession();
       refreshCapabilities(false);
-      skeleton.hidden = true;
       land();
       // A membership change naming you: the page projects none (R10). The reconnect's
       // state frame re-resolves you, and the broker re-checks every act anyway.
@@ -623,6 +643,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       stopped = true;
       removeEventListener("hashchange", onHash);
       clearTimeout(refreshTimer);
+      clearTimeout(patience);
       clearInterval(ticker);
       untrack();
       scrollIndex.disconnect();
diff --git a/web/src/settingslink.ts b/web/src/settingslink.ts
index 80e8e159..7c5a48c4 100644
--- a/web/src/settingslink.ts
+++ b/web/src/settingslink.ts
@@ -106,10 +106,14 @@ export function mountPrimaryNav(host: HTMLElement, current: NavSection, get: typ
   const cached = cachedCapabilities(get);
   if (cached) applyCapabilities(cached, current, projects, routines, policies, learning);
 
+  // Until the install answers, the links that depend on it keep their place unseen (app.css): appearing
+  // one by one they wrapped the row and dropped the page.
+  nav.toggleAttribute("data-pending", !cached);
   nav.append(rooms, projects, routines, policies, learning);
   host.append(nav);
 
   void fetchInstall(get).then((info) => {
+    nav.removeAttribute("data-pending");
     const caps = info?.capabilities;
     if (!caps) return;
     applyCapabilities(caps, current, projects, routines, policies, learning);
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2229 passed | 9 skipped`.

- [ ] **Step 5: Look at it in a browser.** jsdom has no layout. Run `npm run preview` in `web/`, open `/preview/full.html` (a room), `/preview/list.html` (Rooms) and `/preview/preview.html` at 320, 390, 720x450, 768, 1024, 1280 and 1440 px wide. In the console, `document.documentElement.scrollWidth - innerWidth` is 0. Slow the network to "Slow 4G" and record a load in the Performance panel: the layout shift is under 0.1 on Rooms and in a room.

- [ ] **Step 6: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/room.ts web/src/settingslink.ts web/test/layout.test.ts web/test/room.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): stop Rooms and a room from moving while they load"
```

### Task 6: A phone shows the whole next step

**Requirement:** T6, T7. The title was cut to one line and Next to two. "(asked)" beside a model name was faded below the readable contrast: the fade goes.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Test: `web/test/polish.test.ts`
- Test: `web/test/strip.test.ts`

**Interfaces:**

- Consumes: Nothing new.
- Produces: Nothing new.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/polish.test.ts b/web/test/polish.test.ts
index 67beb0c0..9c84962f 100644
--- a/web/test/polish.test.ts
+++ b/web/test/polish.test.ts
@@ -375,7 +375,7 @@ describe("the rail at full size", () => {
   it.each([
     '.rail-node[data-state="done"] > .rail-button', '.rail-node[data-state="ghost"] > .rail-button',
     '.rail-node[data-state="ghost"] .rail-button', '.rail-milestone[data-state="ghost"]',
-    '.rail-dot[data-state="done"]', '.rail-edge[data-state="ghost"] .rail-stroke',
+    '.rail-dot[data-state="done"]', ".rail-asked", '.rail-edge[data-state="ghost"] .rail-stroke',
   ])("%s keeps full opacity", (sel) => {
     for (const body of rules(sel)) expect(body).not.toMatch(/opacity:\s*0?\.\d/);
   });
diff --git a/web/test/strip.test.ts b/web/test/strip.test.ts
index f6d6f9ce..28b26af3 100644
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -607,8 +607,12 @@ describe("the strip on a phone", () => {
     const beside = [...css.matchAll(/@media \(min-width: 960px\)\s*{([\s\S]*?)\n}\n/g)].map((m) => m[1]).join("\n");
     expect(decl(beside, ".page-header:has(> .strip) > .header-actions")).toMatch(/grid-column:\s*3;\s*grid-row:\s*1/);
   });
-  it("clamps the title, what comes next, its why and the Now line to two lines each", () => {
-    for (const sel of [".strip-title", ".page-header .next-what, .page-header .next-why", ".page-header .now-link"]) expect(decl(phone, sel), sel).toMatch(clamp2);
+  it("clamps the title and the Now line to two lines each", () => {
+    for (const sel of [".strip-title", ".page-header .now-link"]) expect(decl(phone, sel), sel).toMatch(clamp2);
+    expect(decl(phone, ".strip-title")).toMatch(/white-space:\s*normal/); // the desktop's nowrap would keep it to one
+  });
+  it("never cuts what comes next", () => {
+    expect(css).not.toMatch(/\.next-(what|why)[^{]*{[^}]*(line-clamp|overflow:\s*hidden)/);
   });
   it("leaves the desktop strip as it was", () => {
     expect(desktop).not.toMatch(/line-clamp|scrollbar-width/);
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/polish.test.ts test/strip.test.ts)
```

Expected:

```text
FAIL test/polish.test.ts > the rail at full size > .rail-asked keeps full opacity
FAIL test/strip.test.ts > the strip on a phone > clamps the title and the Now line to two lines each
FAIL test/strip.test.ts > the strip on a phone > never cuts what comes next
AssertionError: expected ' opacity: 0.8; ' not to match /opacity:\s*0?\.\d/
AssertionError: expected ' font-size: var(--text-heading); line…' to match /white-space:\s*normal/
AssertionError: expected '/* SPDX-License-Identifier: Apache-2.…' not to match /\.next-(what|why)[^{]*{[^}]*(line-cla…/
Tests 3 failed | 173 passed (176)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index d2718443..1b52d0b0 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -420,7 +420,8 @@ change during a run or decide an intervention:
   ("— a maintainer merges", the short form of `policy.how`); then `Needs you · N`, `View only` for
   a watcher who cannot act, and the room's Stop (its two-press confirm), always the row's end, at its right: the budget and the merge mode
   wrap inside their own box first, and the row itself wraps only at 640 px and below.
-At 640 px and below the Now line, Next and its why each clamp at two lines.
+At 640 px and below the title and the Now line clamp at two lines. Next and its why are never cut:
+they say what the reader has to do.
 
 ### Rail: path, Run setup, Links
 The rail (`rail.ts`, `run-setup.ts`) is the home of the run's shape and configuration, top to
diff --git a/web/src/app.css b/web/src/app.css
index c3ddbad7..9838d064 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -621,14 +621,12 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
   border: 0; border-radius: 999px; padding: 2px 10px; font-weight: 700; font-size: var(--text-small);
 }
 .theme-toggle { font-size: var(--text-small); }
-/* On a phone the strip stays short, so the conversation starts on the first screen: the title,
-   the waiting lines and the Now line clamp at two lines. The desktop strip is untouched: nothing
+/* On a phone the strip stays short, so the conversation starts on the first screen: the title
+   and the Now line clamp at two lines. What comes next is never cut: it says what the reader has to do. The desktop strip is untouched: nothing
    here applies above 640px. */
 @media (max-width: 640px) {
   .page-header .needs-pill::after { inset: -8px 0; }
-  .strip-title { font-size: var(--text-heading); line-height: var(--leading-heading); display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
-  /* What comes next and why, two lines each: a clamp over the whole line would cut the why. */
-  .page-header .next-what, .page-header .next-why { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
+  .strip-title { font-size: var(--text-heading); line-height: var(--leading-heading); white-space: normal; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
   /* The clamp's overflow clips an ::after: the button's own box grows instead, the margin
      taking the 24 px back: 20 px of line and 24 px of padding is the 44. The clamp hides lines
      past the second only by clipping at the padding box, so a third line used to show in the
@@ -1370,11 +1368,10 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
   display: block; width: fit-content; margin: 4px 0 0 12px; padding: 0 8px; border: 1px dashed var(--border); border-radius: 999px;
   color: var(--muted-foreground); font-variant-numeric: tabular-nums;
 }
-/* Every served model, then the alias asked for, dimmer, when no served model is it. */
+/* Every served model, then the alias asked for, in the muted ink, when no served model is it. */
 .rail-models { display: flex; flex-wrap: wrap; gap: 0 4px; color: var(--muted-foreground); }
 .rail-models > :not(:first-child)::before { content: "·\00a0"; }
 .rail-model { color: var(--foreground); }
-.rail-asked { opacity: 0.8; }
 .rail-asked::after { content: " (asked)"; }
 /* A picked node's lines take its foreground: muted text on the accent was unreadable (v0.40.0). */
 .rail-button[aria-pressed="true"] :is(.rail-detail, .rail-models, .rail-model, .rail-chip, .rail-judge, .rail-activity, .rail-steered) { color: inherit; }
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2231 passed | 9 skipped`.

- [ ] **Step 5: Look at it in a browser.** jsdom has no layout. Run `npm run preview` in `web/`, open `/preview/full.html` (a room), `/preview/list.html` (Rooms) and `/preview/preview.html` at 320, 390, 720x450, 768, 1024, 1280 and 1440 px wide. In the console, `document.documentElement.scrollWidth - innerWidth` is 0. At 390 px, a room's title takes two lines and Next is whole.

- [ ] **Step 6: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/test/polish.test.ts web/test/strip.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): show a phone's whole next step and two lines of the title"
```

- [ ] **Open PR 3:** run `task check`, push `fix/web-steady-loading`, and open it with the title `fix(web): keep a page still while it loads`.

## PR 4: ask a maintainer about every escalated task

### Task 7: Every escalated task asks a maintainer

**Requirement:** T8. A task escalated as `stuck` said "comment `/factory retry`" in its status, and its needs list was empty. The cause: `recoveries` was a short list of reasons, and every other reason fell through. Now every reason gives a recovery need, unless it has a need of its own. Read "What the factory accepts" above before you change the list.

**Files:**

- Modify: `internal/summary/needs.go`
- Test: `internal/summary/needs_test.go`
- Modify: `internal/summary/summary.go`
- Modify: `web/src/needs.ts`
- Test: `web/test/needs.test.ts`

**Interfaces:**

- Consumes: `reasons.Codes()` (`internal/factory/reasons`), for the test table.
- Produces: `NeedRecovery` for every other `Escalated` reason. `RetryHeld` is true, `Act` empty and the action `close` for a reason the factory does not retry.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/internal/summary/needs_test.go b/internal/summary/needs_test.go
index 0744ead7..9cdd635e 100644
--- a/internal/summary/needs_test.go
+++ b/internal/summary/needs_test.go
@@ -11,6 +11,7 @@ import (
 	"time"
 
 	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/reasons"
 	"github.com/Smana/maku/internal/summary"
 )
 
@@ -512,3 +513,78 @@ func TestTheMergeNeedClearsTheHoldFirst(t *testing.T) {
 		}
 	}
 }
+
+// An escalated task always waits for a person, whatever stopped it: a list of the reasons that ask for
+// one left the others (stuck, ci_red, agent_error) with a status naming a command and no need at all.
+func TestEveryEscalationAsksAMaintainer(t *testing.T) {
+	own := map[string]string{ // the reasons with a need of their own; every other is a recovery
+		"split_proposed": summary.NeedPlanConfirmation, "needs_author": summary.NeedQuestion,
+		"ci_wait_expired": summary.NeedFailedCheck, "release_age_red": summary.NeedFailedCheck,
+		"verdict_stale": summary.NeedFailedCheck, "contract_invalid": summary.NeedFailedCheck,
+		"contract_disputed": summary.NeedFailedCheck, "contract_too_large": summary.NeedFailedCheck,
+		"contract_check_unset": summary.NeedFailedCheck, "contract_modified": summary.NeedFailedCheck,
+	}
+	for _, reason := range append(reasons.Codes(), "a_reason_no_table_knows", "") {
+		for name, caller := range map[string]summary.NeedsIn{
+			"room owner":            {Caller: summary.Caller{CanClose: true}},
+			"repository maintainer": {GitHub: summary.GitHubStanding{Login: "bob", MayWrite: true}},
+		} {
+			if reason == "needs_author" && name == "repository maintainer" {
+				continue // a question is its author's and its room's owner's (the inbox's team scope pins it)
+			}
+			in := caller
+			in.Room, in.URL, in.Repository, in.FactsRead = "p1a2b3c4", "https://rooms.example/r/p1a2b3c4", "o/r", true
+			in.Facts = &envelope.TaskFacts{Phase: "Escalated", Reason: reason,
+				Issue: &envelope.IssueFact{Number: 55, URL: "https://github.com/o/r/issues/55"}}
+			want := own[reason]
+			if want == "" {
+				want = summary.NeedRecovery
+			}
+			got := summary.Items(in)
+			if len(got) != 1 || got[0].Kind != want {
+				t.Errorf("%q for the %s: %+v, want one %s", reason, name, got, want)
+			}
+		}
+	}
+}
+
+// The factory reads no retry of a split whose family spent its cap, nor of a coordination's integration
+// check, and says it does not retry a leaked key: those needs name what a person does instead.
+func TestARecoveryOffersOnlyWhatTheFactoryAccepts(t *testing.T) {
+	need := func(reason string, issue *envelope.IssueFact) summary.Need {
+		t.Helper()
+		got := summary.Items(summary.NeedsIn{Room: "p1a2b3c4", URL: "https://rooms.example/r/p1a2b3c4", Repository: "o/r", FactsRead: true,
+			Caller: summary.Caller{CanClose: true}, Facts: &envelope.TaskFacts{Phase: "Escalated", Reason: reason, Issue: issue,
+				Profile: &envelope.ProfileFact{Name: "standard", StepUp: &envelope.StepUpFact{From: "standard", To: "careful", Mode: "offered"}}}})
+		if len(got) != 1 {
+			t.Fatalf("%s: %+v", reason, got)
+		}
+		return got[0]
+	}
+	issue := &envelope.IssueFact{Number: 55, URL: "https://github.com/o/r/issues/55"}
+	for reason, want := range map[string]string{
+		"budget-family":       "open the rest of the work as a new issue",
+		"secret_scan_red":     "revokes the leaked key",
+		"integration_pending": "parent room",
+	} {
+		n := need(reason, issue)
+		if n.Act != "" || !n.RetryHeld || n.Deeper != nil || n.Action.Kind != "close" || !strings.Contains(n.What, want) || strings.Contains(n.What, "/factory retry") {
+			t.Errorf("%s offers a retry: %+v", reason, n)
+		}
+	}
+	if n := need("stuck", issue); n.Act != "retry" || n.RetryHeld || n.Deeper == nil || !strings.Contains(n.What, "`/factory retry` on issue #55") {
+		t.Errorf("stuck: %+v", n)
+	}
+	if n := need("stuck", nil); n.Act != "retry" || strings.Contains(n.What, "issue") {
+		t.Errorf("a task with no issue is told to comment on one: %+v", n)
+	}
+}
+
+// Its pull request merged or closed: the factory is about to end the task, and no retry is read.
+func TestAnEscalationWhosePullRequestClosedAsksNothing(t *testing.T) {
+	in := summary.NeedsIn{Room: "p1a2b3c4", URL: "https://rooms.example/r/p1a2b3c4", FactsRead: true, PRClosed: true, Caller: summary.Caller{CanClose: true},
+		Facts: &envelope.TaskFacts{Phase: "Escalated", Reason: "ci_red", PR: &envelope.PRFact{Number: 7}}}
+	if got := summary.Items(in); len(got) != 0 {
+		t.Fatalf("items %+v", got)
+	}
+}
diff --git a/web/test/needs.test.ts b/web/test/needs.test.ts
index 2ab813f2..0716d492 100644
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -566,6 +566,12 @@ describe("a need's one action", () => {
     expect(held.querySelector('button[data-act="need-retry"]')).toBeNull();
     expect(held.querySelector('button[data-act="need-close"]')).not.toBeNull();
     expect(held.querySelector(".need-where")?.textContent).toContain("new task");
+    const never = needCard({ kind: "recovery", id: "secret_scan_red", what: "a maintainer revokes the leaked key", issue: 12, retryHeld: true,
+      url: "https://github.com/o/r/issues/12" }, { hands });
+    expect(never.querySelector(".need-title")?.textContent).toBe("The task cannot run again");
+    expect(never.querySelector('button[data-act="need-retry"]')).toBeNull();
+    expect(never.textContent).not.toContain("cap");
+    expect(never.querySelector<HTMLAnchorElement>(".need-act a")?.href).toBe("https://github.com/o/r/issues/12");
     const deeper = needCard({ kind: "recovery", id: "budget-task", what: "w", issue: 12, retryHeld: true,
       deeper: { workflow: "careful" } }, { hands });
     expect(deeper.querySelector(".need-title")?.textContent).toBe("Run it again deeper");
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/needs.test.ts)
go test ./internal/summary/ -count=1
```

Expected:

```text
FAIL test/needs.test.ts > a need's one action > a recovery card offers only what the factory takes: no Retry at a held task cap, and no deeper promise without one
--- FAIL: TestEveryEscalationAsksAMaintainer (0.00s)
--- FAIL: TestARecoveryOffersOnlyWhatTheFactoryAccepts (0.00s)
FAIL
AssertionError: expected 'The task\'s cap leaves no room for an…' to be 'The task cannot run again' // Object.is equality
Tests 1 failed | 70 passed (71)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/internal/summary/needs.go b/internal/summary/needs.go
index dec0d172..8c3c13e5 100644
--- a/internal/summary/needs.go
+++ b/internal/summary/needs.go
@@ -220,19 +220,20 @@ func factsNeed(in NeedsIn) (Need, bool) {
 	case !in.PRClosed && f.Phase == "AwaitingHuman" && f.PR != nil && (in.GitHub.MayWrite || in.Caller.RoomScoped):
 		return mergeNeed(in, f)
 	// failed_check: a check the factory waited on is the one thing a person re-runs or the factory
-	// retries, and re-running it is GitHub's too.
-	case (!in.PRClosed || f.PR == nil) && f.Phase != "Merged" && f.Phase != "Verifying" && failedChecks()[f.Reason] && (in.GitHub.MayWrite || in.Caller.RoomScoped):
+	// retries, and re-running it is GitHub's too. Once the task escalated on it, the room's owner may
+	// retry or close it as well.
+	case (!in.PRClosed || f.PR == nil) && f.Phase != "Merged" && f.Phase != "Verifying" && failedChecks()[f.Reason] &&
+		(in.GitHub.MayWrite || in.Caller.RoomScoped || f.Phase == "Escalated" && in.Caller.CanClose):
 		return failedCheckNeed(in, f), true
-	// recovery: the run spent what it had, or the sandbox was lost as often as the factory resumes a
-	// task, or an escalated task offers a deeper step-up, so a maintainer decides whether to retry.
-	case f.Phase == "Escalated" && (recoveries()[f.Reason] || offeredStepUp(f) != nil) && (in.Caller.CanClose || in.Caller.RoomScoped):
-		return recoveryNeed(in, f), true
 	// hold: summary.Hold's two Queued reasons, for a caller the policy's StartRun lets release them.
 	case f.Phase == "Queued" && holds()[f.Reason] != "" && in.Caller.CanRelease:
 		return holdNeed(in, f), true
 	// question: the scoper bounced the task to its issue's author (SC8), and the room's owner is who
 	// can close the room over it.
-	case !in.QuestionAnswered && f.Phase == "Escalated" && f.Reason == "needs_author" && (in.Caller.CanClose || isIssueAuthor(f, in.GitHub.Login) || in.Caller.RoomScoped):
+	case f.Phase == "Escalated" && f.Reason == "needs_author":
+		if in.QuestionAnswered || !in.Caller.CanClose && !isIssueAuthor(f, in.GitHub.Login) && !in.Caller.RoomScoped {
+			return Need{}, false
+		}
 		n, ok := QuestionNeed(f)
 		if !ok {
 			return Need{}, false
@@ -241,6 +242,11 @@ func factsNeed(in NeedsIn) (Need, bool) {
 		n.Act = "answer"
 		n.Action = NeedAction{Kind: "answer", Label: fmt.Sprintf("answer on issue #%s", n.ID), URL: n.URL}
 		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason}), true
+	// recovery: every other escalation. Nothing runs on alone, whatever stopped the task, so whoever may
+	// retry it (a maintainer, by GitHub's write) or close its room is asked. A pull request merged or
+	// closed meanwhile ends the task on the factory's next pass, which then reads no retry.
+	case f.Phase == "Escalated" && (!in.PRClosed || f.PR == nil) && (in.Caller.CanClose || in.GitHub.MayWrite || in.Caller.RoomScoped):
+		return recoveryNeed(in, f), true
 	}
 	return Need{}, false
 }
@@ -342,16 +348,22 @@ func OfferedDeeper(p *envelope.ProfileFact) *DeeperOffer {
 	return &DeeperOffer{Workflow: su.To, CeilingMicroUSD: su.CeilingMicroUSD}
 }
 
-// recoveryNeed is a task nothing runs on any more (its budget is spent, or the sandbox was lost as
-// often as the factory resumes one): a maintainer decides whether to retry it or to close it.
+// recoveryNeed is an escalated task: a maintainer decides whether to retry it or to close it. It offers
+// what the factory accepts: a retry, unless the task's cap holds (RetryHeld) or its reason takes none.
 func recoveryNeed(in NeedsIn, f *envelope.TaskFacts) Need {
 	n := Need{Kind: NeedRecovery, Act: "retry", ID: f.Reason, Issue: issueNumber(f), PR: prNumber(f),
 		Why: whyOf(f.Reason), URL: firstURL(issueURL(in, f), in.URL), Deeper: offeredStepUp(f)}
-	n.What = clipWhat("a maintainer decides whether the task is retried or closed: a retry is `/factory retry` on the issue")
+	n.What = "a maintainer retries the task from its room to run it again, or closes the room"
 	if n.Issue > 0 {
 		n.What = clipWhat(fmt.Sprintf("a maintainer comments `/factory retry` on issue #%d to run it again, or closes the room", n.Issue))
 	}
 	n.Action = NeedAction{Kind: "retry", Label: "retry the task or close the room", URL: in.URL}
+	if do := notRetried()[f.Reason]; do != "" {
+		n.RetryHeld, n.Act, n.Deeper = true, "", nil
+		n.What = clipWhat(do)
+		n.Action = NeedAction{Kind: "close", Label: "close the room once that is done", URL: in.URL}
+		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
+	}
 	if f.RetryHeld {
 		// F-4: a plain retry would only stop at the cap again, and the factory refuses it.
 		n.RetryHeld = true
@@ -482,15 +494,14 @@ func failedChecks() map[string]bool {
 	}
 }
 
-// recoveries are the reasons nothing runs on alone: the budget or the resumes are gone, or a merge was
-// reverted, so only a person decides whether the task runs again.
-func recoveries() map[string]bool {
-	return map[string]bool{
-		"budget_reached":    true,
-		"budget-task":       true,
-		"resume_budget":     true,
-		"resumes_exhausted": true,
-		"reverted":          true,
+// notRetried are the escalations no retry answers, with what a person does instead: the parent of an
+// approved split only waits for its expiry once the family's cap is spent, an integration check gets one
+// attempt per manifest, and a leaked key is revoked, never run again.
+func notRetried() map[string]string {
+	return map[string]string{
+		"budget-family":       "the parts that merged stay merged: open the rest of the work as a new issue, then close the room",
+		"integration_pending": "this check runs once: a maintainer confirms the coordination's recovery in its parent room",
+		"secret_scan_red":     "a maintainer revokes the leaked key and closes the pull request; the factory does not retry",
 	}
 }
 
diff --git a/internal/summary/summary.go b/internal/summary/summary.go
index a8a7ed14..c65eb9f3 100644
--- a/internal/summary/summary.go
+++ b/internal/summary/summary.go
@@ -228,8 +228,8 @@ type Need struct {
 	// Deeper carries the offered step-up target on a recovery need when automatic step-up was held
 	// back (WR4): absent when no deeper workflow is offered.
 	Deeper *DeeperOffer `json:"deeper,omitempty"`
-	// RetryHeld marks a recovery need whose plain retry the factory would refuse (TaskFacts.RetryHeld,
-	// F-4): no view offers Retry on it; Deeper, when set, is still offered.
+	// RetryHeld marks a recovery need whose plain retry the factory would not take (TaskFacts.RetryHeld,
+	// F-4, or a reason no retry answers): no view offers Retry on it; Deeper, when set, is still offered.
 	RetryHeld bool `json:"retryHeld,omitempty"`
 	// Source is where the item was derived from: for the tests, never in the object a surface renders.
 	Source NeedSource `json:"-"`
diff --git a/web/src/needs.ts b/web/src/needs.ts
index 79b11c0e..55a9d574 100644
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -128,7 +128,8 @@ const NEED_TITLE: Record<string, string> = {
 // recoveryTitle names only what the card offers: Retry unless the task cap holds (F-4), and Run
 // again deeper only when a deeper workflow is offered.
 export function recoveryTitle(n: NeedItem): string {
-  if (n.retryHeld) return n.deeper?.workflow ? "Run it again deeper" : "The task's cap leaves no room for another run";
+  if (n.retryHeld) return n.deeper?.workflow ? "Run it again deeper"
+    : n.id === "budget-task" ? "The task's cap leaves no room for another run" : "The task cannot run again";
   return n.deeper?.workflow ? "Retry the task, or run it again deeper" : "Retry the task";
 }
 
@@ -278,9 +279,11 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
     );
   } else if (n.kind === "recovery") {
     if (n.retryHeld && !n.deeper?.workflow) {
-      // F-4: the factory refuses a plain retry; the cap is part of the task's spec.
+      // The factory takes no retry: the task's cap holds (F-4; the cap is part of its spec), or its
+      // reason takes none, and the need's own line says what to do instead.
       if (ctx.hands.openSession) bar.append(button("Close the room…", "need-close", () => ctx.hands.openSession!("close")));
-      bar.append(where("Raise the cap on a new task: a retry here would stop at the same cap."));
+      if (n.id === "budget-task") bar.append(where("Raise the cap on a new task: a retry here would stop at the same cap."));
+      else if (n.url && isGitHubUrl(n.url)) bar.append(outLink("Open on GitHub", n.url));
     } else if (ctx.hands.retry && actEnabled("retry")) {
       if (!n.retryHeld) bar.append(confirmButton("Retry", "need-retry", () => ctx.hands.retry!(false)));
       if (n.deeper?.workflow) {
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
go test ./internal/summary/ -count=1
```

Expected: no type error, `Tests  2231 passed | 9 skipped`, and `ok` for `internal/summary`.

- [ ] **Step 5: Commit**

```bash
git add internal/summary/needs.go internal/summary/needs_test.go internal/summary/summary.go web/src/needs.ts web/test/needs.test.ts internal/humanapi/ui/dist
git commit -m "fix(summary): ask a maintainer about every escalated task"
```

- [ ] **Open PR 4:** run `task check`, push `fix/needs-every-escalation`, and open it with the title `fix(summary): ask a maintainer about every escalated task`.

## PR 5: say the budget and the merges as they are

### Task 8: The budget says when it is passed

**Requirement:** T9. A task at 280 % of its tokens still said "stops when spent". The line has three forms, and the last one gives the amount over.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/strip.ts`
- Test: `web/test/strip.test.ts`

**Interfaces:**

- Consumes: `Budget` (`strip.ts`).
- Produces: `Budget` gains `stands?: string`.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/strip.test.ts b/web/test/strip.test.ts
index 28b26af3..b5634d1f 100644
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -239,6 +239,21 @@ describe("the title strip", () => {
     expect(level(800)).toBe("warn");
     expect(level(1000)).toBe("over");
   });
+  it("says in words where the budget stands: stops when spent, close to its limit, over it and by how much", () => {
+    const stop = (st: Partial<Summary["status"]>) => {
+      const { h, strip } = mount();
+      strip.update(input({ summary: summary(st) }));
+      return h.querySelector(".budget-stop")!.textContent;
+    };
+    const tokens = (usedTokens: number) => stop({ budget: { usedTokens, limitTokens: 1_500_000 } });
+    expect(tokens(189_000)).toBe(" · stops when spent");
+    expect(tokens(1_200_000)).toBe(" · close to its limit");
+    expect(tokens(4_200_000)).toBe(" · over its limit by 2.7 M tokens"); // 280 %, as a live room stood
+    expect(tokens(1_500_000)).toBe(" · over its limit"); // spent to the token: nothing over it to name
+    // The amount is the one the share is read from: the dollars here, though the tokens are over too.
+    expect(stop({ spend: { usedMicroUSD: 9_000_000, limitMicroUSD: 3_000_000 }, budget: { usedTokens: 1_600_000, limitTokens: 1_500_000 } }))
+      .toBe(" · over its limit by $6.00");
+  });
   // The status line already says where the task stands; a phase chip beside it said it again.
   it("drops the phase chip under a status line, the raw phase its tooltip", () => {
     const { h, strip } = mount();
@@ -688,15 +703,15 @@ describe("budgetMeter", () => {
   const tokens = (used: number, limit: number) => ({ budget: { usedTokens: used, limitTokens: limit } });
   const dollars = (used: number, limit?: number) => ({ spend: { usedMicroUSD: used, limitMicroUSD: limit } });
   it.each([
-    ["tokens alone", st(tokens(189_093, 1_500_000)), { figures: ["189 k of 1.5 M tokens"], pct: 13 }],
-    ["tokens at 80 %", st(tokens(800, 1000)), { figures: ["800 of 1 k tokens"], pct: 80, level: "warn" }],
-    ["tokens spent", st(tokens(1000, 1000)), { figures: ["1 k of 1 k tokens"], pct: 100, level: "over" }],
+    ["tokens alone", st(tokens(189_093, 1_500_000)), { figures: ["189 k of 1.5 M tokens"], pct: 13, stands: "stops when spent" }],
+    ["tokens at 80 %", st(tokens(800, 1000)), { figures: ["800 of 1 k tokens"], pct: 80, level: "warn", stands: "close to its limit" }],
+    ["tokens spent", st(tokens(1000, 1000)), { figures: ["1 k of 1 k tokens"], pct: 100, level: "over", stands: "over its limit" }],
     ["dollars nearer their limit", st({ ...tokens(150_000, 1_500_000), ...dollars(4_500_000, 5_000_000) }),
-      { figures: ["$4.50 of $5.00", "150 k of 1.5 M tokens"], pct: 90, level: "warn" }],
+      { figures: ["$4.50 of $5.00", "150 k of 1.5 M tokens"], pct: 90, level: "warn", stands: "close to its limit" }],
     ["tokens nearer theirs", st({ ...tokens(1_200_000, 1_500_000), ...dollars(40_000, 5_100_000) }),
-      { figures: ["$0.04 of $5.10", "1.2 M of 1.5 M tokens"], pct: 80, level: "warn" }],
+      { figures: ["$0.04 of $5.10", "1.2 M of 1.5 M tokens"], pct: 80, level: "warn", stands: "close to its limit" }],
     ["dollars spent", st({ ...tokens(10, 1000), ...dollars(5_100_000, 5_100_000) }),
-      { figures: ["$5.10 of $5.10", "10 of 1 k tokens"], pct: 100, level: "over" }],
+      { figures: ["$5.10 of $5.10", "10 of 1 k tokens"], pct: 100, level: "over", stands: "over its limit" }],
     ["dollars with no limit", st({ budget: null, ...dollars(40_000) }), { figures: ["$0.04"] }],
     ["a zero token limit", st(tokens(5000, 0)), { figures: ["5 k tokens"] }],
     ["nothing spent, nothing known", st({ budget: null }), undefined],
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/strip.test.ts)
```

Expected:

```text
FAIL test/strip.test.ts > the title strip > says in words where the budget stands: stops when spent, close to its limit, over it and by how much
FAIL test/strip.test.ts > budgetMeter > tokens alone
FAIL test/strip.test.ts > budgetMeter > tokens at 80 %
FAIL test/strip.test.ts > budgetMeter > tokens spent
FAIL test/strip.test.ts > budgetMeter > dollars nearer their limit
FAIL test/strip.test.ts > budgetMeter > tokens nearer theirs
… and 1 more
AssertionError: expected ' · stops when spent' to be ' · close to its limit' // Object.is equality
AssertionError: expected { …(2) } to deeply equal { …(3) }
AssertionError: expected { …(3) } to deeply equal { …(4) }
Tests 7 failed | 108 passed (115)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 1b52d0b0..9c0f9e37 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -415,7 +415,8 @@ change during a run or decide an intervention:
   line, "Last: <the last activity> · 12 d ago", small and regular, wrapping as text.
 - **Facts** (`.band-facts`): one budget meter (the dollars and the tokens, each "used of limit";
   whichever is nearer its limit drives the bar, the share and the tone: `--warning-foreground` from
-  80 %, `--band-destructive-text` at 100 %) followed by "stops when spent" in words; the merge mode
+  80 %, `--band-destructive-text` at 100 %) followed by where it stands in words: "stops when spent" under
+  80 %, "close to its limit" from there, "over its limit by <amount>" from 100 %; the merge mode
   as a mode badge (live green, shadow blue, unarmed and gate off muted) with who merges in words
   ("— a maintainer merges", the short form of `policy.how`); then `Needs you · N`, `View only` for
   a watcher who cannot act, and the room's Stop (its two-press confirm), always the row's end, at its right: the budget and the merge mode
diff --git a/web/src/strip.ts b/web/src/strip.ts
index 8a53ca4f..a68eebcc 100644
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -221,33 +221,36 @@ const label = (text: string) => el("span", { className: "fact-label", textConten
 
 // Budget is the task's budget as one meter: the dollars and the tokens, each "used of limit", and
 // the share of whichever is nearer its limit, which drives the bar and the tone (warn from 80 %,
-// over at 100 %). pct and level are absent when neither has a limit.
-export interface Budget { figures: string[]; pct?: number; level?: "warn" | "over" }
+// over at 100 %). pct, level and stands are absent when neither has a limit. stands says it in words,
+// with the amount past the limit: a task that ran on past its budget must not read "stops when spent".
+export interface Budget { figures: string[]; pct?: number; level?: "warn" | "over"; stands?: string }
 
 export function budgetMeter(st: Summary["status"]): Budget | undefined {
   const figures: string[] = [];
-  const shares: number[] = [];
+  const shares: { share: number; over: string }[] = [];
   // CD23: the dollars in the room's own words — a figure only while it is the task's, else the
   // state that stands in its place (spendWords: settling, unpriced). Only a figure has a share.
   const words = spendWords(st);
   const spent = st.spend?.usedMicroUSD ?? 0, cap = st.spend?.limitMicroUSD ?? 0;
   if (words && spent > 0 && words !== "spend settling") {
     figures.push(cap > 0 ? `${usd(spent)} of ${usd(cap)}` : usd(spent));
-    if (cap > 0) shares.push(spent / cap);
+    if (cap > 0) shares.push({ share: spent / cap, over: spent > cap ? usd(spent - cap) : "" });
   } else if (words) figures.push(words);
   if (st.budget) {
     const { usedTokens: used, limitTokens: limit } = st.budget;
     figures.push(`${fmtTokens(used)}${limit > 0 ? ` of ${fmtTokens(limit)}` : ""} tokens`);
-    if (limit > 0) shares.push(used / limit);
+    if (limit > 0) shares.push({ share: used / limit, over: used > limit ? `${fmtTokens(used - limit)} tokens` : "" });
   }
   if (figures.length === 0) return undefined;
   if (shares.length === 0) return { figures };
-  const share = Math.max(...shares);
-  return { figures, pct: Math.round(share * 100), ...(share >= 1 ? { level: "over" as const } : share >= 0.8 ? { level: "warn" as const } : {}) };
+  const { share, over } = shares.reduce((a, b) => (b.share > a.share ? b : a));
+  const pct = Math.round(share * 100);
+  if (share >= 1) return { figures, pct, level: "over", stands: `over its limit${over ? ` by ${over}` : ""}` };
+  return share >= 0.8 ? { figures, pct, level: "warn", stands: "close to its limit" } : { figures, pct, stands: "stops when spent" };
 }
 
-// budgetChip is the band's meter: the figures, the bar, the share, and in words what a spent
-// budget does. Never in a tooltip alone.
+// budgetChip is the band's meter: the figures, the bar, the share, and in words where the
+// budget stands. Never in a tooltip alone.
 function budgetChip(st: Summary["status"]): HTMLElement | undefined {
   const m = budgetMeter(st);
   if (!m) return undefined;
@@ -257,7 +260,7 @@ function budgetChip(st: Summary["status"]): HTMLElement | undefined {
     bar.style.setProperty("--fill", `${Math.min(m.pct, 100)}%`); // CSSOM: the CSP refuses a style attribute
     bar.setAttribute("aria-hidden", "true");
     b.append(" ", bar, " ", el("span", { className: "budget-pct", textContent: `${m.pct} %` }),
-      el("span", { className: "budget-stop", textContent: " · stops when spent" }));
+      el("span", { className: "budget-stop", textContent: ` · ${m.stands}` }));
     if (m.level) b.dataset.level = m.level;
   }
   return b;
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2232 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/strip.ts web/test/strip.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): say when a task is past its budget, and by how much"
```

### Task 9: Merges a maintainer approved are counted apart

**Requirement:** T10. Sixteen merges a maintainer approved were counted as merged on their own. The reasons `maintainer_approved` and `reentered_approved` get their own column and their own outcome words.

**Files:**

- Modify: `web/src/app.css`
- Modify: `web/src/decisions.ts`
- Modify: `web/src/settings.ts`
- Test: `web/test/decisions.test.ts`
- Test: `web/test/settings.test.ts`

**Interfaces:**

- Consumes: `Recent` (`settings.ts`).
- Produces: `DecisionCounts` gains `afterApproval: number`.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/decisions.test.ts b/web/test/decisions.test.ts
index 8e498511..2505b93c 100644
--- a/web/test/decisions.test.ts
+++ b/web/test/decisions.test.ts
@@ -44,7 +44,20 @@ describe("recent decisions", () => {
       decision({ pullRequest: 3, outcome: "human", reason: "holdout_red", at: "2026-11-10T12:00:00Z" }),
       decision({ pullRequest: 4, outcome: "human", reason: "holdout_red", at: "2026-11-20T12:00:00Z" }),
     ]), now);
-    expect(counts).toEqual({ automatic: 1, wouldMerge: 1, waited: 1 });
+    expect(counts).toEqual({ automatic: 1, afterApproval: 0, wouldMerge: 1, waited: 1 });
+  });
+
+  // A live repository read "Merged on its own: 16" when a maintainer had approved all sixteen.
+  it("counts a merge a maintainer approved apart from one the policy made alone", () => {
+    const approved = Array.from({ length: 16 }, (_, i) => decision({ pullRequest: i + 1, outcome: "arm",
+      reason: i % 2 ? "reentered_approved" : "maintainer_approved" }));
+    expect(decisionCounts(recent(approved))).toMatchObject({ automatic: 0, afterApproval: 16 });
+    expect(decisionCounts(recent([...approved, decision({ pullRequest: 99, outcome: "arm", reason: "clean" })])))
+      .toMatchObject({ automatic: 1, afterApproval: 16 });
+    expect(outcomeWords(approved[0])).toBe("Merged after approval");
+    expect(outcomeWords(approved[1])).toBe("Merged after approval");
+    expect(outcomeWords(decision({ outcome: "arm", reason: "clean" }))).toBe("Merged on its own");
+    expect(outcomeWords(decision({ reason: "maintainer_approved" }))).toBe("Waited for a maintainer"); // it did not merge
   });
 
   it("links the policy class and wires Create approval rule for human-held decisions matching ruleFromQuery", () => {
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
index 136018d9..dc1bc49d 100644
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -372,18 +372,18 @@ describe("the system, index and evidence pages", () => {
     const app = document.createElement("div");
     await mountSettings(app, "/policies", two());
     const rows = [...app.querySelectorAll("table.repo-table tbody tr")].map((tr) => [...tr.children].map((td) => td.textContent));
-    expect(rows[0]).toEqual(["Smana/cloud-native-ref", "-", "-", "-", "docs-links 20 (20 needed) Eligible"]);
+    expect(rows[0]).toEqual(["Smana/cloud-native-ref", "-", "-", "-", "-", "docs-links 20 (20 needed) Eligible"]);
     expect(app.querySelector('table.repo-table tbody tr .state-pill[data-tone="ok"]')?.textContent).toBe("Eligible");
     const ths = [...app.querySelectorAll<HTMLTableCellElement>("table.repo-table thead th")];
     expect(ths.map((th) => th.textContent)).toEqual(
-      ["Repository", "Merged on its own", "Would have merged", "Waited (7 days)", "Closest to going live"]);
+      ["Repository", "Merged on its own", "Merged after approval", "Would have merged", "Waited (7 days)", "Closest to going live"]);
     expect(ths.every((th) => th.scope === "col")).toBe(true);
     expect(rows[1][0]).toBe("Smana/broken");
     expect(rows[1][1]).toMatch(/^Not readable: /);
     // One message across the row, never beside numbers it has nothing to do with.
     expect(rows[1]).toHaveLength(2);
     const message = app.querySelectorAll<HTMLTableRowElement>("table.repo-table tbody tr")[1].cells[1];
-    expect(message.colSpan).toBe(4);
+    expect(message.colSpan).toBe(5);
     expect(message.dataset.label).toBeUndefined();
     expect(app.querySelector('table.repo-table a[href="/policies/Smana/cloud-native-ref"]')).not.toBeNull();
   });
@@ -419,7 +419,7 @@ describe("the system, index and evidence pages", () => {
     const app = document.createElement("div");
     await mountSettings(app, "/settings/merge-policies", two());
     expect([...app.querySelectorAll("table.repo-table tbody tr")[0].children].map((td) => td.getAttribute("data-label")))
-      .toEqual(["Repository", "Merged on its own", "Would have merged", "Waited (7 days)", "Closest to going live"]);
+      .toEqual(["Repository", "Merged on its own", "Merged after approval", "Would have merged", "Waited (7 days)", "Closest to going live"]);
     const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
     expect(css).toMatch(/td:nth-child\(n \+ 2\)\[data-label\]::before \{ content: attr\(data-label\) ": "; \}/);
     expect(css).not.toMatch(/(^|\n)\.policy-conditions\s*\{/);
@@ -470,11 +470,11 @@ describe("the system, index and evidence pages", () => {
     const done = mountSettings(app, "/settings/merge-policies", get);
     for (let n = 0; n < 20 && !answer; n++) await settle();
     const cells = () => [...app.querySelectorAll("table.repo-table tbody tr")[0].children].map((td) => td.textContent);
-    expect(cells()).toEqual(["Smana/cloud-native-ref", "\u2026", "\u2026", "\u2026", "docs-links 20 (20 needed) Eligible"]);
+    expect(cells()).toEqual(["Smana/cloud-native-ref", "\u2026", "\u2026", "\u2026", "\u2026", "docs-links 20 (20 needed) Eligible"]);
     answer(new Response(JSON.stringify({ repository: "Smana/cloud-native-ref", since: "2026-10-26", decisions: [
       { at: new Date().toISOString(), pullRequest: 7, head: "a", outcome: "shadow", policy: "docs-links", reason: "shadow_would_arm", rows: { counted: false, files: 0, maxFiles: 0, lines: 0, maxLines: 0 }, commentURL: "" }] })));
     await done;
-    expect(cells()).toEqual(["Smana/cloud-native-ref", "0", "1", "0", "docs-links 20 (20 needed) Eligible"]);
+    expect(cells()).toEqual(["Smana/cloud-native-ref", "0", "0", "1", "0", "docs-links 20 (20 needed) Eligible"]);
   });
 
   it("counts a report's classes by mode", () => {
@@ -924,11 +924,11 @@ describe("the filter", () => {
     // Fast row is already populated while the slow repo is still pending.
     const trs = app.querySelectorAll<HTMLTableRowElement>("table.repo-table tbody tr");
     expect(trs).toHaveLength(2);
-    expect(trs[0].cells[4].textContent).toContain("docs-links");
-    expect(trs[1].cells[4].textContent).toBe("\u2026");
+    expect(trs[0].cells[5].textContent).toContain("docs-links");
+    expect(trs[1].cells[5].textContent).toBe("\u2026");
     resolveSlow(new Response(JSON.stringify({ repository: "Smana/slow-repo", report: slowPage.report }), { status: 200 }));
     await done;
-    expect(trs[1].cells[4].textContent).toContain("docs-links");
+    expect(trs[1].cells[5].textContent).toContain("docs-links");
     expect(polCalls).toContain("/api/policy/repositories/Smana/cloud-native-ref?summary=1");
     expect(polCalls).toContain("/api/policy/repositories/Smana/slow-repo?summary=1");
   });
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/decisions.test.ts test/settings.test.ts)
```

Expected:

```text
FAIL test/decisions.test.ts > recent decisions > counts each pull request once and limits the waiting count to seven days
FAIL test/decisions.test.ts > recent decisions > counts a merge a maintainer approved apart from one the policy made alone
FAIL test/settings.test.ts > the system, index and evidence pages > lists each repository's decisions and closest policy to going live
FAIL test/settings.test.ts > the system, index and evidence pages > labels each cell with its column, for the stacked phone table, and scopes its styles to the settings header
FAIL test/settings.test.ts > the system, index and evidence pages > draws the repository table before its decision counts, then fills them
FAIL test/settings.test.ts > the filter > shares one /api/install probe on /system and streams /policies rows via ?summary=1
AssertionError: expected { automatic: 1, wouldMerge: 1, …(1) } to deeply equal { automatic: 1, …(3) }
AssertionError: expected { automatic: 16, wouldMerge: +0, …(1) } to match object { automatic: +0, afterApproval: 16 }
AssertionError: expected [ 'Smana/cloud-native-ref', '-', …(3) ] to deeply equal [ 'Smana/cloud-native-ref', '-', …(4) ]
Tests 6 failed | 62 passed (68)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/src/app.css b/web/src/app.css
index 9838d064..7b59c7cb 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1727,7 +1727,7 @@ main.settings.approval-memory > p { max-width: 56ch; }
 .settings .settings-table { width: 100%; margin: 0 0 16px; }
 .settings .repo-table th:first-child, .settings .repo-table td:first-child { min-width: 24ch; }
 @media (min-width: 720.02px) { /* a phone stacks the cells: their width is the grid's there */
-  .settings .repo-table th:nth-child(n+2):nth-child(-n+4), .settings .repo-table td:not([colspan]):nth-child(n+2):nth-child(-n+4) { width: 1%; }
+  .settings .repo-table th:nth-child(n+2):nth-child(-n+5), .settings .repo-table td:not([colspan]):nth-child(n+2):nth-child(-n+5) { width: 1%; }
 }
 .settings .settings-table th { white-space: normal; }
 .settings .settings-table td { overflow-wrap: anywhere; }
diff --git a/web/src/decisions.ts b/web/src/decisions.ts
index 3684fcd5..5b58bbdf 100644
--- a/web/src/decisions.ts
+++ b/web/src/decisions.ts
@@ -13,7 +13,7 @@ export interface RecentDecision {
   rows: DecisionRows; considered?: string; commentURL: string;
 }
 export interface Recent { repository: string; since: string; decisions: RecentDecision[] }
-export interface DecisionCounts { automatic: number; wouldMerge: number; waited: number }
+export interface DecisionCounts { automatic: number; afterApproval: number; wouldMerge: number; waited: number }
 
 function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?: string): HTMLElementTagNameMap[K] {
   const e = document.createElement(tag);
@@ -26,8 +26,12 @@ function reasonWords(code: string): string {
   return REASONS[code]?.long ?? code.replaceAll("_", " ");
 }
 
+const merged = (d: RecentDecision): boolean => ["arm", "auto", "merge", "merged"].includes(d.outcome);
+// approved: a maintainer's approval made the merge, so it says nothing of what the policy does alone.
+const approved = (d: RecentDecision): boolean => ["maintainer_approved", "reentered_approved"].includes(d.reason);
+
 export function outcomeWords(d: RecentDecision): string {
-  if (["arm", "auto", "merge", "merged"].includes(d.outcome)) return "Merged automatically";
+  if (merged(d)) return approved(d) ? "Merged after approval" : "Merged on its own";
   if (d.outcome === "shadow" && d.reason === "shadow_would_arm") return "Would merge";
   if (d.outcome === "shadow") return "Shadow decision";
   return "Waited for a maintainer";
@@ -94,7 +98,7 @@ export function recentDecisions(recent: Recent, now: number = Date.now()): HTMLT
 }
 
 const rank = (d: RecentDecision): number => {
-  if (["arm", "auto", "merge", "merged"].includes(d.outcome)) return 3;
+  if (merged(d)) return 3;
   if (d.outcome === "shadow" && d.reason === "shadow_would_arm") return 2;
   return 1;
 };
@@ -105,10 +109,10 @@ export function decisionCounts(recent: Recent, now: number = Date.now()): Decisi
     const old = byPR.get(d.pullRequest);
     if (!old || rank(d) > rank(old)) byPR.set(d.pullRequest, d);
   }
-  const out: DecisionCounts = { automatic: 0, wouldMerge: 0, waited: 0 };
+  const out: DecisionCounts = { automatic: 0, afterApproval: 0, wouldMerge: 0, waited: 0 };
   const cutoff = now - 7 * 24 * 60 * 60 * 1000;
   for (const d of byPR.values()) {
-    if (rank(d) === 3) out.automatic++;
+    if (rank(d) === 3) approved(d) ? out.afterApproval++ : out.automatic++;
     else if (rank(d) === 2) out.wouldMerge++;
     else if (Date.parse(d.at) >= cutoff) out.waited++;
   }
diff --git a/web/src/settings.ts b/web/src/settings.ts
index 41b86abb..13ef8fdd 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -604,8 +604,8 @@ async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
     // Paint the repository rows immediately once /api/policy/repositories returns, then fill each
     // row incrementally as its summary and decision counts arrive.
     const repoTable = table(
-      ["Repository", "Merged on its own", "Would have merged", "Waited (7 days)", "Closest to going live"],
-      repositories.map((repo) => [repoCell(repo), reading(), reading(), reading(), reading("Loading repository policy status.")]),
+      ["Repository", "Merged on its own", "Merged after approval", "Would have merged", "Waited (7 days)", "Closest to going live"],
+      repositories.map((repo) => [repoCell(repo), reading(), reading(), reading(), reading(), reading("Loading repository policy status.")]),
       "repo-table",
     );
     const { box, apply } = filterField({ label: "Filter repositories", noun: ["repository", "repositories"],
@@ -635,12 +635,12 @@ async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
       }
       row.dataset.object = report.repositoryObject ?? "";
       cells[0].replaceChildren(repoCell(repo, report));
-      cells[4].replaceChildren(closestCell(report));
+      cells[5].replaceChildren(closestCell(report));
       apply();
       const p: RepositoryPage = { report, promotions: [], exceptions: [], you: { login: "", maintainer: false, operator: false } };
       await readRecent(p, repo, get);
       const counts = p.recent ? decisionCounts(p.recent) : undefined;
-      [counts?.automatic, counts?.wouldMerge, counts?.waited].forEach((n, j) => { cells[j + 1].replaceChildren(n === undefined ? "-" : String(n)); });
+      [counts?.automatic, counts?.afterApproval, counts?.wouldMerge, counts?.waited].forEach((n, j) => { cells[j + 1].replaceChildren(n === undefined ? "-" : String(n)); });
     });
   } catch (e) { failed(main, e); }
 }
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2233 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/src/app.css web/src/decisions.ts web/src/settings.ts web/test/decisions.test.ts web/test/settings.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): count the merges a maintainer approved apart"
```

- [ ] **Open PR 5:** run `task check`, push `fix/web-true-counts`, and open it with the title `fix(web): say the budget and the merges as they are`.

## PR 6: offer and save the right approval rule

### Task 10: An approval rule is offered only where one can be used

**Requirement:** T11. "Create approval rule" showed on old decisions, on merged ones, on policies that are not live, and on `-`. Read "What the page can know" above.

**Files:**

- Modify: `web/src/decisions.ts`
- Modify: `web/src/policy.ts`
- Modify: `web/src/settings.ts`
- Test: `web/test/decisions.test.ts`
- Test: `web/test/policy.test.ts`
- Test: `web/test/settings.test.ts`

**Interfaces:**

- Consumes: `report.classes[].mode` for the policies that are live now.
- Produces: `ruleOffered(d, latest, live): boolean` and `recentDecisions(recent, now?, live?)` in `decisions.ts`; `livePolicies(report)` in `settings.ts` (local).

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/decisions.test.ts b/web/test/decisions.test.ts
index 2505b93c..fe8f332f 100644
--- a/web/test/decisions.test.ts
+++ b/web/test/decisions.test.ts
@@ -60,19 +60,38 @@ describe("recent decisions", () => {
     expect(outcomeWords(decision({ reason: "maintainer_approved" }))).toBe("Waited for a maintainer"); // it did not merge
   });
 
+  const ruled = (table: HTMLElement) => [...table.querySelectorAll("tbody tr")].map((tr) => !!tr.querySelector("a.decision-rule-link"));
+
   it("links the policy class and wires Create approval rule for human-held decisions matching ruleFromQuery", () => {
     const table = recentDecisions(recent([
       decision({ pullRequest: 42, outcome: "human", policy: "docs" }),
       decision({ pullRequest: 43, outcome: "arm", policy: "docs", reason: "clean" }),
-    ]));
+    ]), undefined, new Set(["docs"]));
     const rows = [...table.querySelectorAll("tbody tr")];
     expect(rows[0].children[2].querySelector("a")?.getAttribute("href")).toBe("/policies/Smana/docs#class-docs");
     const rule = rows[0].querySelector<HTMLAnchorElement>("a.decision-rule-link")!;
-    expect(rule).not.toBeNull();
     expect(rule.textContent).toBe("Create approval rule");
     const href = rule.getAttribute("href")!;
     expect(href).toBe("/policies/approval-memory?repository=Smana%2Fdocs&class=docs&pr=42");
     expect(ruleFromQuery(href.slice(href.indexOf("?")))).toMatchObject({ repository: "Smana/docs", class: "docs", pullRequest: 42 });
-    expect(rows[1].querySelector("a.decision-rule-link")).toBeNull();
+    expect(ruled(table)).toEqual([true, false]);
+  });
+
+  // A rule only lets a live policy merge: anywhere else the link led to a form that saves nothing useful.
+  it("offers a rule on a pull request's latest decision alone, under a named policy that is live now", () => {
+    const at = (hour: number) => `2026-11-20T${hour}:00:00Z`;
+    const table = recentDecisions(recent([
+      decision({ pullRequest: 1, at: at(12), outcome: "arm", reason: "maintainer_approved" }), // decided since
+      decision({ pullRequest: 1, at: at(11) }),
+      decision({ pullRequest: 2, at: at(12), policy: "deps" }), // in shadow now
+      decision({ pullRequest: 3, at: at(12), policy: "-" }), // no policy matched
+      decision({ pullRequest: 4, at: at(10) }), // an older one listed first
+      decision({ pullRequest: 4, at: at(12) }),
+    ]), undefined, new Set(["docs"]));
+    expect(ruled(table)).toEqual([false, false, false, false, false, true]);
+    expect(table.querySelectorAll("tbody tr")[3].children[2].querySelector("a")).toBeNull(); // "-" is no policy's page
+  });
+  it("offers no rule while which policies are live is unknown", () => {
+    expect(ruled(recentDecisions(recent([decision()])))).toEqual([false]);
   });
 });
diff --git a/web/test/policy.test.ts b/web/test/policy.test.ts
index a9488caa..11617bb7 100644
--- a/web/test/policy.test.ts
+++ b/web/test/policy.test.ts
@@ -73,6 +73,11 @@ describe("the Merge policy fold", () => {
     expect(href).toBe("/policies/approval-memory?repository=Smana%2Fmaku&class=docs-links&pr=42");
     const parsed = ruleFromQuery(href.slice(href.indexOf("?")));
     expect(parsed).toMatchObject({ repository: "Smana/maku", class: "docs-links", pullRequest: 42 });
+    for (const [mode, phase] of [["shadow", "AwaitingHuman"], ["unarmed", "AwaitingHuman"], ["live", "Merged"]] as const) {
+      const none = summary({ class: "docs-links", mode });
+      Object.assign(none.status, { phase, pr: s.status.pr });
+      expect(render(none).querySelector("a.policy-rule-link"), `${mode} ${phase}`).toBeNull();
+    }
     const classLinks = [...root.querySelectorAll<HTMLAnchorElement>(".policy-classes li a")].map((a) => a.getAttribute("href"));
     expect(classLinks).toEqual(["/policies/Smana/maku#class-docs-links", "/policies/Smana/maku#class-deps"]);
   });
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
index dc1bc49d..2ef98974 100644
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -2,7 +2,7 @@
 
 import { readFileSync } from "node:fs";
 import { join } from "node:path";
-import { afterEach, describe, expect, it } from "vitest";
+import { afterEach, describe, expect, it, vi } from "vitest";
 import { canonicalPath, evidenceAge, blockerActions, hardeningLine, explain, isSettings, LADDER_LEGEND, modeCounts, mountSettings, poll, settingsFrame, trackRecord, type Evidence, type Rate, type RepositoryPage } from "../src/settings";
 import { READING } from "../src/class-card";
 
@@ -530,7 +530,10 @@ describe("the system, index and evidence pages", () => {
 describe("the decision timeline", () => {
   it("renders each decision's rows, revisions and links", async () => {
     const app = document.createElement("div");
+    const live = page();
+    live.report.classes.find((c) => c.class === "docs-links")!.mode = "live";
     await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref/decisions/24", fakeFetch({
+      "/api/policy/repositories/Smana/cloud-native-ref?summary=1": live,
       "/api/policy/repositories/Smana/cloud-native-ref/decisions/24": { repository: "Smana/cloud-native-ref", pullRequest: 24, decisions: [{
         at: "2026-10-01T00:00:00Z", head: "a24bcdef0123", class: "docs-links", verdict: "human", reason: "patch_too_large",
         steps: [{ row: "fixed_base", status: "passed" }, { row: "class", status: "refused", detail: "patch_too_large" }, { row: "grant", status: "recorded", detail: "no grant used" }],
@@ -551,6 +554,7 @@ describe("the decision timeline", () => {
     expect(app.querySelector('section.timeline .state-pill[data-tone="muted"]')?.textContent).toBe("recorded");
     expect(app.textContent).toContain("sha256 0123456789ab");
     expect(app.querySelector('a[href="https://github.com/Smana/cloud-native-ref/pull/24#issuecomment-1"]')).not.toBeNull();
+    await vi.waitFor(() => expect(app.querySelector("a.decision-rule-link")).not.toBeNull());
     const rule = app.querySelector<HTMLAnchorElement>("a.decision-rule-link")!;
     expect(rule).not.toBeNull();
     expect(rule.textContent).toBe("Create approval rule");
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/decisions.test.ts test/policy.test.ts test/settings.test.ts)
```

Expected:

```text
FAIL test/decisions.test.ts > recent decisions > offers a rule on a pull request's latest decision alone, under a named policy that is live now
FAIL test/decisions.test.ts > recent decisions > offers no rule while which policies are live is unknown
FAIL test/policy.test.ts > the Merge policy fold > deep-links policy class, PR decisions, and Create approval rule when repository and PR are present
AssertionError: expected [ false, true, true, true, true, true ] to deeply equal [ false, false, false, false, …(2) ]
AssertionError: expected [ true ] to deeply equal [ false ]
AssertionError: shadow AwaitingHuman: expected <a class="policy-rule-link" …(1)></a> to be null
Tests 3 failed | 85 passed (88)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/src/decisions.ts b/web/src/decisions.ts
index 5b58bbdf..11a240ff 100644
--- a/web/src/decisions.ts
+++ b/web/src/decisions.ts
@@ -58,7 +58,20 @@ export function decisionCriterion(d: RecentDecision): string {
   return [main, ...considered].join("; ");
 }
 
-export function recentDecisions(recent: Recent, now: number = Date.now()): HTMLTableElement {
+// ruleOffered is whether a decision may lead to an approval rule: a rule lets a live policy merge what it
+// held, so the policy has a name ("-" is the record of none) and is live now, and the decision still
+// stands. The decisions carry no open or merged state, so "stands" is the pull request's latest.
+export function ruleOffered(d: { policy: string; outcome: string }, latest: boolean, live: ReadonlySet<string>): boolean {
+  return latest && d.outcome === "human" && d.policy !== "" && d.policy !== "-" && live.has(d.policy);
+}
+
+// live names the policies that are live now, as the repository's report says.
+export function recentDecisions(recent: Recent, now: number = Date.now(), live: ReadonlySet<string> = new Set()): HTMLTableElement {
+  const latest = new Map<number, RecentDecision>();
+  for (const d of recent.decisions) {
+    const seen = latest.get(d.pullRequest);
+    if (!seen || Date.parse(d.at) > Date.parse(seen.at)) latest.set(d.pullRequest, d);
+  }
   const table = el("table", undefined, "rooms settings-table decisions-table");
   const headings = ["Pull request", "Outcome", "Policy", "Deciding criterion", "When"];
   const head = el("tr");
@@ -70,14 +83,14 @@ export function recentDecisions(recent: Recent, now: number = Date.now()): HTMLT
     const link = el("a", `#${d.pullRequest}`);
     link.href = d.commentURL;
     let policyCell: string | Node = d.policy;
-    if (d.policy && recent.repository) {
+    if (d.policy && d.policy !== "-" && recent.repository) {
       const pLink = el("a", d.policy);
       pLink.href = `/policies/${repoPath(recent.repository)}#class-${encodeURIComponent(d.policy)}`;
       policyCell = pLink;
     }
     const criterionText = decisionCriterion(d);
     let criterionCell: string | Node = criterionText;
-    if (d.outcome === "human" && d.policy && recent.repository) {
+    if (recent.repository && ruleOffered(d, latest.get(d.pullRequest) === d, live)) {
       const wrap = el("span");
       if (criterionText) wrap.append(criterionText, " · ");
       const ruleLink = el("a", "Create approval rule", "decision-rule-link");
diff --git a/web/src/policy.ts b/web/src/policy.ts
index 0227e6df..8a60fc21 100644
--- a/web/src/policy.ts
+++ b/web/src/policy.ts
@@ -82,7 +82,8 @@ export function renderPolicy(root: HTMLElement, s: Summary): void {
         href: `/policies/${repoPath(repo)}/decisions/${prNumber}`,
         textContent: `PR #${prNumber} decisions`,
       }));
-      if (p.class && !p.gateOff) {
+      // A rule lets a live policy merge what it held: nothing to create one for otherwise.
+      if (p.class && !p.gateOff && p.mode === "live" && s.status.phase === "AwaitingHuman") {
         links.append(el("a", {
           className: "policy-rule-link",
           href: approvalRuleHref(repo, p.class, prNumber),
diff --git a/web/src/settings.ts b/web/src/settings.ts
index 13ef8fdd..3d3469d2 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -15,7 +15,7 @@ import type { PolicyFile } from "./policy-editor";
 import { describeGuardrails, modeMeaning } from "./policy-describe";
 import { filterField } from "./filter";
 import { trackPinned } from "./pinned";
-import { decisionCounts, recentDecisions, type Recent } from "./decisions";
+import { decisionCounts, recentDecisions, ruleOffered, type Recent } from "./decisions";
 import { REASONS } from "./reasons";
 import { mountBrand } from "./brand";
 import { fetchInstall, type InstallBrokerEnv, type InstallFactoryEnv, type InstallInfo } from "./install-banner";
@@ -938,7 +938,7 @@ async function repositoryPage(app: HTMLElement, repository: string, get: typeof
   const decisions = el("p", "Reading recent decisions\u2026", "reading");
   main.append(decisions);
   const filled = recent.then(() => decisions.replaceWith(
-    page.recent?.decisions.length ? recentDecisions(page.recent)
+    page.recent?.decisions.length ? recentDecisions(page.recent, undefined, livePolicies(page.report))
       : page.recentUnavailable ? el("p", "Recent decisions are not available from this factory. The policies below still work.", "notice")
         : el("p", "No decision was recorded in this window.")));
 
@@ -1092,6 +1092,11 @@ function stepTone(status: string): "ok" | "bad" | "muted" {
   return "muted";
 }
 
+// livePolicies names the policies the repository's report says are live now.
+function livePolicies(r: Report): ReadonlySet<string> {
+  return new Set(r.classes.filter((c) => c.mode === "live").map((c) => c.class));
+}
+
 async function timelinePage(app: HTMLElement, repository: string, pr: number, get: typeof fetch, theme?: ThemeController) {
   const main = settingsFrame(app, `${repository} #${pr}: decisions`, "/policies", theme, get);
   const crumb = breadcrumb([
@@ -1109,6 +1114,7 @@ async function timelinePage(app: HTMLElement, repository: string, pr: number, ge
       main.append(note);
     }
     if (t.decisions.length === 0 && !t.unread?.length) main.append(el("p", "The factory recorded no decision on this pull request."));
+    const latest = t.decisions.reduce<Decision | undefined>((a, d) => (!a || Date.parse(d.at) >= Date.parse(a.at) ? d : a), undefined);
     for (const d of t.decisions) {
       const sec = el("section", undefined, "timeline");
       const h2 = el("h2", undefined, "timeline-heading");
@@ -1125,10 +1131,14 @@ async function timelinePage(app: HTMLElement, repository: string, pr: number, ge
       sec.append(h2);
       const links = el("p");
       links.append(link(d.commentURL, "the decision's PR comment"), " · ", link(d.policyURL, "the policy file's commits"));
-      if (d.verdict === "human" && d.class) {
-        const ruleLink = link(approvalRuleHref(repository, d.class, pr), "Create approval rule");
-        ruleLink.className = "decision-rule-link";
-        links.append(" · ", ruleLink);
+      if (d === latest && d.verdict === "human") {
+        // The timeline does not say which policies are live: the repository's report does. Unread, no link.
+        void read<{ report: Report }>(`/api/policy/repositories/${repository}?summary=1`, get).then(({ report }) => {
+          if (!ruleOffered({ policy: d.class, outcome: d.verdict }, true, livePolicies(report))) return;
+          const ruleLink = link(approvalRuleHref(repository, d.class, pr), "Create approval rule");
+          ruleLink.className = "decision-rule-link";
+          links.append(" · ", ruleLink);
+        }, () => {});
       }
       const stepsTable = table(
         ["Row", "Status", "Detail"],
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2235 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/src/decisions.ts web/src/policy.ts web/src/settings.ts web/test/decisions.test.ts web/test/policy.test.ts web/test/settings.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): offer an approval rule only where one can be used"
```

### Task 11: The rule saved is the rule previewed

**Requirement:** T12. "Merge and create rule" merged nothing, and sent the form as it was at the press, not as it was previewed.

**Files:**

- Modify: `web/src/approval-memory.ts`
- Test: `web/test/approval-memory.test.ts`

**Interfaces:**

- Consumes: `POST /api/approval-memory/grants` and its preview, unchanged.
- Produces: Nothing new.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/approval-memory.test.ts b/web/test/approval-memory.test.ts
index ee7526c1..8cf8744b 100644
--- a/web/test/approval-memory.test.ts
+++ b/web/test/approval-memory.test.ts
@@ -195,6 +195,54 @@ describe("approval memory", () => {
     await flush();
     expect(calls.some((c) => c.path === "/api/approval-memory/grants" && c.init?.method === "POST")).toBe(true);
     expect(root.querySelector(".rule-preview")!.textContent).toContain("Rule saved: aaaaaaaa");
+    // Saving merges nothing, and says so beside the way to do it.
+    const saved = root.querySelector(".rule-saved")!;
+    expect(saved.textContent).toBe("Rule saved. It does not merge #12: open the pull request to decide it.");
+    expect(saved.querySelector("a")?.href).toBe("https://github.com/smana/x/pull/12");
+    expect(root.querySelector(".rule h2")!.textContent).toBe("Save an approval as a rule");
+    expect(root.textContent).not.toContain("Merge and create");
+  });
+
+  it("saves the request that was previewed, and hides Save rule after any edit until the next preview", async () => {
+    const calls: Call[] = [];
+    const prop = { predicate: { repository: "smana/x", class: "docs", files: ["a\\.md"], policyHash: "h" }, matches: "m", outside: [],
+      expiresAt: "2027-02-06T00:00:00Z", revoke: "r", mergeOnce: "approve" };
+    const root = document.createElement("div");
+    mountApprovalMemory(root, fake({ "/api/approval-memory/preview": { status: 200, body: prop },
+      "/api/approval-memory/grants?": { status: 200, body: { grants: [] } },
+      "/api/approval-memory/grants": { status: 201, body: { ...prop, grant } } }, calls));
+    await flush();
+    const input = (name: string) => root.querySelector<HTMLInputElement>(`[name=${name}]`)!;
+    const press = async (act: string) => { root.querySelector<HTMLButtonElement>(`button[data-act=${act}]`)!.click(); await flush(); await flush(); };
+    const create = root.querySelector<HTMLButtonElement>("button[data-act=create]")!;
+    expect(create.textContent).toBe("Save rule");
+    input("repository").value = "smana/x"; input("pr").value = "12"; input("files").value = "a.md";
+    await press("preview");
+    for (const [name, type] of [["files", "input"], ["diffShape", "change"], ["lifetimeDays", "input"]]) {
+      expect(create.hidden, name).toBe(false);
+      input(name).dispatchEvent(new Event(type, { bubbles: true }));
+      expect(create.hidden, name).toBe(true);
+      expect(root.querySelector(".rule-out")!.textContent).toBe("The form changed: preview the rule again to save it.");
+      await press("preview");
+    }
+    input("files").value = "b.md"; // set by a script, with no edit event: the previewed request is still what is sent
+    await press("create");
+    const sent = calls.find((c) => c.path === "/api/approval-memory/grants" && c.init?.method === "POST")!;
+    expect(JSON.parse(String(sent.init!.body)).caughtFiles).toEqual(["a.md"]);
+  });
+
+  it("drops a preview answered after an edit", async () => {
+    let answer!: (r: Response) => void;
+    const get = (async (path: string) => path.endsWith("/preview") ? new Promise<Response>((res) => { answer = res; })
+      : new Response(JSON.stringify({ grants: [] }))) as unknown as typeof fetch;
+    const root = document.createElement("div");
+    mountApprovalMemory(root, get);
+    await flush();
+    root.querySelector<HTMLButtonElement>("button[data-act=preview]")!.click();
+    root.querySelector("[name=files]")!.dispatchEvent(new Event("input", { bubbles: true }));
+    answer(new Response(JSON.stringify({ predicate: { repository: "o/r", class: "c", files: [], policyHash: "" }, matches: "", outside: [], expiresAt: "", revoke: "", mergeOnce: "" })));
+    await flush(); await flush();
+    expect(root.querySelector<HTMLButtonElement>("button[data-act=create]")!.hidden).toBe(true);
   });
   it("says why a preview was refused in plain English, wraps rule inputs in a form, and offers no save", async () => {
     const root = document.createElement("div");
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/approval-memory.test.ts)
```

Expected:

```text
FAIL test/approval-memory.test.ts > approval memory > previews before it saves, then saves the previewed rule and lists it
FAIL test/approval-memory.test.ts > approval memory > saves the request that was previewed, and hides Save rule after any edit until the next preview
FAIL test/approval-memory.test.ts > approval memory > drops a preview answered after an edit
TypeError: Cannot read properties of null (reading 'textContent')
AssertionError: expected 'Merge and create rule' to be 'Save rule' // Object.is equality
AssertionError: expected false to be true // Object.is equality
Tests 3 failed | 13 passed (16)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/src/approval-memory.ts b/web/src/approval-memory.ts
index b9147344..a0cee065 100644
--- a/web/src/approval-memory.ts
+++ b/web/src/approval-memory.ts
@@ -8,6 +8,7 @@
 
 import { api } from "./api";
 import { button, el } from "./controls";
+import { repoPath } from "./summary";
 
 // Grant is one grant as GET /api/approval-memory/grants lists it.
 export interface Grant {
@@ -118,7 +119,7 @@ export interface GrantDetail {
   outside: string[];
 }
 
-// Proposal is "merge and create rule" before (preview) and after (create) it is saved.
+// Proposal is a rule before (preview) and after (create) it is saved.
 export interface Proposal {
   grant?: Grant;
   predicate: { repository: string; class: string; files: string[]; diffShape?: string; policyHash: string };
@@ -168,7 +169,7 @@ export const previewRule = (req: RuleRequest, get: typeof fetch = fetch) => post
 export const createRule = (req: RuleRequest, get: typeof fetch = fetch) => postRule("/api/approval-memory/grants", req, get);
 
 // ruleFromQuery reads a rule request from the page's query, so a pull request's decision can link
-// to "merge and create rule" prefilled: ?repository=&class=&pr=&resolved=&file=…&file=…. resolved= is
+// to the rule form prefilled: ?repository=&class=&pr=&resolved=&file=…&file=…. resolved= is
 // the decision record's class definition hash (B13); policy=, its name before, is read for one release.
 export function ruleFromQuery(search: string): Partial<RuleRequest> {
   const q = new URLSearchParams(search);
@@ -360,7 +361,8 @@ export function proposalView(p: Proposal): HTMLElement {
   return box;
 }
 
-// mountRule renders "merge and create rule" for a pull request in a live class's approval subset.
+// mountRule renders the form that saves a pull request's approval as a rule. Save sends the request that
+// was previewed, never what the form holds since: an edit hides it until the next preview.
 function mountRule(root: HTMLElement, get: typeof fetch, saved: () => Promise<void>) {
   const pre = ruleFromQuery(location.search);
   const repository = el("input", { name: "repository", placeholder: "owner/name", value: pre.repository ?? "", spellcheck: false, autocomplete: "off" });
@@ -377,18 +379,27 @@ function mountRule(root: HTMLElement, get: typeof fetch, saved: () => Promise<vo
   const req = (): RuleRequest => ({ repository: repository.value.trim().toLowerCase(), class: klass.value.trim(), policyHash: policy.value.trim(),
     pullRequest: Number(pr.value), caughtFiles: files.value.split("\n").map((f) => f.trim()).filter(Boolean),
     diffShape: shape.value || undefined, lifetimeDays: Number(days.value) || undefined });
-  const create = button("Merge and create rule", "create", async () => {
+  let previewed: RuleRequest | undefined;
+  let edits = 0; // a preview answered after an edit is of an older form
+  const create = button("Save rule", "create", async () => {
+    const rule = previewed;
+    if (!rule) return;
     create.disabled = true;
     create.textContent = "Saving\u2026";
     try {
-      out.replaceChildren(proposalView(await createRule(req(), get)));
+      const p = await createRule(rule, get);
+      const done = el("p", { className: "rule-saved" });
+      const open = el("a", { href: `https://github.com/${repoPath(rule.repository)}/pull/${rule.pullRequest}`, textContent: "open the pull request", target: "_blank", rel: "noopener noreferrer" });
+      done.append(`Rule saved. It does not merge #${rule.pullRequest}: `, open, " to decide it.");
+      out.replaceChildren(done, proposalView(p));
+      previewed = undefined;
       create.hidden = true;
       await saved();
     } catch (e) {
       out.append(el("p", { className: "grants-note", textContent: `Not saved: ${explainGrantError((e as Error).message)}` }));
     } finally {
       create.disabled = false;
-      create.textContent = "Merge and create rule";
+      create.textContent = "Save rule";
     }
   });
   create.hidden = true;
@@ -396,7 +407,11 @@ function mountRule(root: HTMLElement, get: typeof fetch, saved: () => Promise<vo
     preview.disabled = true;
     preview.textContent = "Previewing\u2026";
     try {
-      out.replaceChildren(proposalView(await previewRule(req(), get)));
+      const [rule, at] = [req(), edits];
+      const p = await previewRule(rule, get);
+      if (at !== edits) return;
+      out.replaceChildren(proposalView(p));
+      previewed = rule;
       create.hidden = false;
     } catch (e) {
       out.replaceChildren(el("p", { className: "grants-note", textContent: `No preview: ${explainGrantError((e as Error).message)}` }));
@@ -407,6 +422,13 @@ function mountRule(root: HTMLElement, get: typeof fetch, saved: () => Promise<vo
     }
   });
   const form = el("form");
+  form.oninput = form.onchange = () => {
+    edits++;
+    if (!previewed) return;
+    previewed = undefined;
+    create.hidden = true;
+    out.replaceChildren(el("p", { className: "grants-note", textContent: "The form changed: preview the rule again to save it." }));
+  };
   form.onsubmit = (e) => {
     e.preventDefault();
     preview.click();
@@ -417,8 +439,8 @@ function mountRule(root: HTMLElement, get: typeof fetch, saved: () => Promise<vo
   const actions = el("div", { className: "grant-actions" });
   actions.append(preview, create);
   form.append(fields, actions);
-  root.append(el("h2", { textContent: "Merge and create rule" }),
-    el("p", { textContent: "For a pull request a live class sent to approval: save its approval as a rule for the same files. Each file becomes an exact pattern; preview it before saving." }),
+  root.append(el("h2", { textContent: "Save an approval as a rule" }),
+    el("p", { textContent: "For a pull request a live class sent to approval: save its approval as a rule for the same files. Each file becomes an exact pattern; preview it before saving. Saving a rule merges nothing." }),
     form, out);
 }
 
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2237 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/src/approval-memory.ts web/test/approval-memory.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): save the approval rule that was previewed"
```

- [ ] **Open PR 6:** run `task check`, push `fix/web-approval-rules`, and open it with the title `fix(web): offer and save the right approval rule`.

## PR 7: say what a room's log leaves out or never got

### Task 12: One helper for a button that waits

**Requirement:** T18 (first part). Each page disabled its buttons in its own way, or not at all. One helper does it. The other plans of this programme use it too, so its name and signature are fixed.

**Files:**

- Modify: `web/src/approval-memory.ts`
- Create: `web/src/busy.ts`
- Create: `web/test/busy.test.ts`

**Interfaces:**

- Consumes: Nothing.
- Produces: `web/src/busy.ts`: `busy<T>(b: HTMLButtonElement, label: string, fn: () => Promise<T>): Promise<T>`.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/busy.test.ts b/web/test/busy.test.ts
new file mode 100644
index 00000000..5ffea46e
--- /dev/null
+++ b/web/test/busy.test.ts
@@ -0,0 +1,39 @@
+import { afterEach, describe, expect, it } from "vitest";
+import { busy } from "../src/busy";
+
+const make = () => {
+  const b = document.createElement("button");
+  b.append(document.createElement("svg"), "Plan");
+  document.body.append(b);
+  return b;
+};
+afterEach(() => document.body.replaceChildren());
+
+describe("busy", () => {
+  it("disables the button and says what it does until the act settles, then puts it back", async () => {
+    const b = make();
+    const icon = b.firstChild;
+    b.focus();
+    let done!: (n: number) => void;
+    const p = busy(b, "Planning…", () => new Promise<number>((r) => { done = r; }));
+    expect([b.disabled, b.getAttribute("aria-busy"), b.textContent]).toEqual([true, "true", "Planning…"]);
+    done(3);
+    expect(await p).toBe(3);
+    expect([b.disabled, b.hasAttribute("aria-busy"), b.textContent]).toEqual([false, false, "Plan"]);
+    expect(b.firstChild).toBe(icon);
+    expect(document.activeElement).toBe(b);
+  });
+  it("puts the button back when the act fails, and hands its error on", async () => {
+    const b = make();
+    await expect(busy(b, "Planning…", async () => { throw new Error("no"); })).rejects.toThrow("no");
+    expect([b.disabled, b.hasAttribute("aria-busy"), b.textContent]).toEqual([false, false, "Plan"]);
+  });
+  it("leaves the focus where the reader took it meanwhile", async () => {
+    const b = make();
+    const other = document.createElement("input");
+    document.body.append(other);
+    b.focus();
+    await busy(b, "Planning…", async () => { other.focus(); });
+    expect(document.activeElement).toBe(other);
+  });
+});
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/busy.test.ts)
```

Expected:

```text
FAIL test/busy.test.ts [ test/busy.test.ts ]
Error: Failed to resolve import "../src/busy" from "test/busy.test.ts". Does the file exist?
Tests no tests
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/src/approval-memory.ts b/web/src/approval-memory.ts
index a0cee065..501ef546 100644
--- a/web/src/approval-memory.ts
+++ b/web/src/approval-memory.ts
@@ -381,6 +381,11 @@ function mountRule(root: HTMLElement, get: typeof fetch, saved: () => Promise<vo
     diffShape: shape.value || undefined, lifetimeDays: Number(days.value) || undefined });
   let previewed: RuleRequest | undefined;
   let edits = 0; // a preview answered after an edit is of an older form
+  const stale = () => {
+    previewed = undefined;
+    create.hidden = true;
+    out.replaceChildren(el("p", { className: "grants-note", textContent: "The form changed: preview the rule again to save it." }));
+  };
   const create = button("Save rule", "create", async () => {
     const rule = previewed;
     if (!rule) return;
@@ -409,7 +414,7 @@ function mountRule(root: HTMLElement, get: typeof fetch, saved: () => Promise<vo
     try {
       const [rule, at] = [req(), edits];
       const p = await previewRule(rule, get);
-      if (at !== edits) return;
+      if (at !== edits) return stale();
       out.replaceChildren(proposalView(p));
       previewed = rule;
       create.hidden = false;
@@ -424,10 +429,7 @@ function mountRule(root: HTMLElement, get: typeof fetch, saved: () => Promise<vo
   const form = el("form");
   form.oninput = form.onchange = () => {
     edits++;
-    if (!previewed) return;
-    previewed = undefined;
-    create.hidden = true;
-    out.replaceChildren(el("p", { className: "grants-note", textContent: "The form changed: preview the rule again to save it." }));
+    if (previewed) stale();
   };
   form.onsubmit = (e) => {
     e.preventDefault();
diff --git a/web/src/busy.ts b/web/src/busy.ts
new file mode 100644
index 00000000..2cf893b5
--- /dev/null
+++ b/web/src/busy.ts
@@ -0,0 +1,21 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// A press that waits for an answer: the button says what it is doing and takes no second press.
+
+// busy disables b, marks it aria-busy and shows label until fn settles, then puts back what b was
+// before, whatever fn did. fn's result, or its error, is the caller's to report beside the control.
+export async function busy<T>(b: HTMLButtonElement, label: string, fn: () => Promise<T>): Promise<T> {
+  const was = { children: [...b.childNodes], disabled: b.disabled, focused: document.activeElement === b };
+  b.disabled = true;
+  b.setAttribute("aria-busy", "true");
+  b.replaceChildren(label);
+  try {
+    return await fn();
+  } finally {
+    b.disabled = was.disabled;
+    b.removeAttribute("aria-busy");
+    b.replaceChildren(...was.children);
+    // A browser drops the focus from a button it disables: give it back, unless the reader moved on.
+    if (was.focused && b.isConnected && (document.activeElement === document.body || !document.activeElement)) b.focus();
+  }
+}
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2240 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/src/approval-memory.ts web/src/busy.ts web/test/busy.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): one helper for a button that waits for its answer"
```

### Task 13: A long log says what it left out

**Requirement:** T13. A room opened on event 419 of 918 and did not say that anything came before.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Create: `web/src/earlier.ts`
- Modify: `web/src/room.ts`
- Create: `web/test/earlier.test.ts`
- Test: `web/test/room.test.ts`

**Interfaces:**

- Consumes: `busy` (Task 12), `fetchEvents` (`api.ts`), `mountViews` (`roomview.ts`).
- Produces: `web/src/earlier.ts`: `mountEarlier(o): Earlier`, with `starts(seq)` and `dispose()`.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/earlier.test.ts b/web/test/earlier.test.ts
new file mode 100644
index 00000000..5a566164
--- /dev/null
+++ b/web/test/earlier.test.ts
@@ -0,0 +1,54 @@
+import { describe, expect, it, vi } from "vitest";
+import type { RoomEvent } from "../src/conn";
+import { mountEarlier } from "../src/earlier";
+import { mountViews } from "../src/roomview";
+
+const event = (seq: number): RoomEvent => ({ v: 1, id: String(seq), seq, roomId: "3kq7x2ma", actor: { kind: "human", id: "human:a" },
+  type: "message", origin: "broker", ts: "2026-10-06T10:00:00Z", redactions: [], payload: { kind: "chat", text: `say ${seq}`, delivery: "none" } });
+const log = (n: number) => vi.fn(async (after: number, limit: number) =>
+  Array.from({ length: Math.min(limit, Math.max(0, n - after)) }, (_, i) => event(after + 1 + i)));
+const press = (e: HTMLElement) => e.querySelector<HTMLButtonElement>("button[data-act=load-earlier]")!.click();
+const line = (e: HTMLElement) => e.querySelector<HTMLElement>(".earlier-line")!;
+const seqs = (e: HTMLElement) => [...e.querySelectorAll<HTMLElement>(".view-chat [data-seq]")].map((r) => Number(r.dataset.seq));
+
+describe("the events before the page's log", () => {
+  it("says how many are not shown, loads them all in order above, then says nothing", async () => {
+    const load = log(918);
+    const before = vi.fn();
+    const e = mountEarlier({ load, views: (el) => mountViews(el), before });
+    expect(line(e.el).hidden).toBe(true); // nothing known yet
+    e.starts(419);
+    e.starts(700); // a reconnect's first event is not the log's start
+    expect(line(e.el).hidden).toBe(false);
+    expect(line(e.el).textContent).toContain("418 earlier events not shown");
+    press(e.el);
+    expect(before).toHaveBeenCalledOnce();
+    await vi.waitFor(() => expect(line(e.el).hidden).toBe(true));
+    expect(seqs(e.el)).toEqual(Array.from({ length: 418 }, (_, i) => i + 1));
+    expect(e.el.querySelector("section")!.getAttribute("aria-label")).toBe("Events 1 to 418");
+  });
+  it("says nothing for a log that starts at its first event", () => {
+    const e = mountEarlier({ load: log(5), views: (el) => mountViews(el) });
+    e.starts(1);
+    expect(line(e.el).hidden).toBe(true);
+  });
+  it("loads a very long log a block at a time, each above the last", async () => {
+    const e = mountEarlier({ load: log(30), views: (el) => mountViews(el), max: 10 });
+    e.starts(16);
+    press(e.el);
+    await vi.waitFor(() => expect(line(e.el).textContent).toMatch(/^5 earlier events not shown/));
+    press(e.el);
+    await vi.waitFor(() => expect(line(e.el).hidden).toBe(true));
+    expect(seqs(e.el)).toEqual(Array.from({ length: 15 }, (_, i) => i + 1));
+  });
+  it("says why a load failed, draws nothing, and can be pressed again", async () => {
+    const load = vi.fn(async (): Promise<RoomEvent[]> => { throw new Error("The room's log is unavailable: 503"); });
+    const e = mountEarlier({ load, views: (el) => mountViews(el) });
+    e.starts(3);
+    press(e.el);
+    await vi.waitFor(() => expect(line(e.el).textContent).toContain("Not loaded: The room's log is unavailable: 503"));
+    expect(e.el.querySelector("section")).toBeNull();
+    expect(e.el.querySelector("button")!.disabled).toBe(false);
+    expect(line(e.el).textContent).toContain("2 earlier events not shown");
+  });
+});
diff --git a/web/test/room.test.ts b/web/test/room.test.ts
index 84d2371f..8bbeeab9 100644
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -718,6 +718,25 @@ describe("the room page", () => {
     expect(p.app.dataset.loading).toBeUndefined();
   });
 
+  it("says how many events came before a log it opened at the tail, and loads them above it", async () => {
+    const get = (async (path: string) => String(path).includes("/events?")
+      ? new Response(JSON.stringify({ events: String(path).includes("after=0&") ? [event(1, "message", { kind: "chat", text: "first words", delivery: "none" }).event] : [] }))
+      : new Response("", { status: 503 })) as unknown as typeof fetch;
+    const p = page(get);
+    p.last().open();
+    p.last().recv({ type: "state", throughSeq: 3, snapshot: snapshot() });
+    p.last().recv({ type: "sync", fromSeq: 2 });
+    p.last().recv(event(2, "message", { kind: "chat", text: "later words", delivery: "none" }));
+    const line = p.app.querySelector<HTMLElement>(".earlier-line")!;
+    expect(line.textContent).toContain("1 earlier event not shown");
+    line.querySelector("button")!.click();
+    await vi.advanceTimersByTimeAsync(0);
+    expect(line.hidden).toBe(true);
+    const text = p.app.querySelector(".room-body main")!.textContent!;
+    expect(text.indexOf("first words")).toBeGreaterThan(-1);
+    expect(text.indexOf("first words")).toBeLessThan(text.indexOf("later words"));
+  });
+
   it("docks the composer at the bottom and disables Send while reconnecting or sealed", () => {
     const p = page();
     p.join(snapshot({ role: "collaborator" }), 0);
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/earlier.test.ts test/room.test.ts)
```

Expected:

```text
FAIL test/earlier.test.ts [ test/earlier.test.ts ]
FAIL test/room.test.ts > the room page > says how many events came before a log it opened at the tail, and loads them above it
Error: Failed to resolve import "../src/earlier" from "test/earlier.test.ts". Does the file exist?
TypeError: Cannot read properties of null (reading 'textContent')
Tests 1 failed | 84 passed (85)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 9c0f9e37..25cca8db 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -470,6 +470,8 @@ field (a radio or a button is not one), the new view announced politely.
   a colour square: the state palette is the page's only colour, so an actor in pink read as a failure.
 - A step's line has no duration under 1 s, and its duration sits beside the line after a visible
   separator, never at the far edge.
+- A log the page opened past its first event says so at its top, "418 earlier events not shown", with
+  **Load them**: they load above, in a block of their own, and Follow goes off.
 - Briefs (Task snapshot, Run brief) stay folded to their first line in both views.
 - **Follow** (`follow.ts`, `f`): a toggle beside the view's, drawn as its raised segment with a
   drawn check while on. On by default while a run is on, set again when a run starts or ends; on,
diff --git a/web/src/app.css b/web/src/app.css
index 7b59c7cb..1df50750 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1637,6 +1637,9 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 }
 
 /* A run's own view (runview.ts), in place of the room's conversation. */
+/* The events before the page's log (earlier.ts), at the top of the transcript. */
+.earlier-line { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin: 0 0 12px; color: var(--muted-foreground); font-size: var(--text-small); }
+.earlier-events:focus { outline: none; }
 .run-view-bar { display: flex; gap: 8px; align-items: center; margin-bottom: 8px; }
 .run-view-title { font-weight: 500; min-width: 0; overflow-wrap: anywhere; }
 .run-view-note { margin: 0 0 8px; color: var(--muted-foreground); }
diff --git a/web/src/earlier.ts b/web/src/earlier.ts
new file mode 100644
index 00000000..b06cbfcc
--- /dev/null
+++ b/web/src/earlier.ts
@@ -0,0 +1,77 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The page opens a long log at its tail. earlier says how many events came before it, and loads them
+// into views of their own above the transcript: the live conversation and its trim stay untouched.
+
+import { busy } from "./busy";
+import type { RoomEvent } from "./conn";
+import { button, el } from "./controls";
+import { maxRows } from "./limits";
+import type { Views } from "./roomview";
+
+const pageSize = 500; // the route's own limit
+const count = new Intl.NumberFormat("en-US");
+
+export interface Earlier {
+  el: HTMLElement;
+  // starts takes the first event the page was sent; only the first call counts, so a reconnect says nothing.
+  starts(seq: number): void;
+  dispose(): void;
+}
+
+// mountEarlier: load is one page of the log after a seq, views mounts a chat and its raw log into an
+// element, and before runs when the reader asks, so the page can stop following the tail.
+export function mountEarlier(o: { load: (after: number, limit: number) => Promise<RoomEvent[]>; views: (el: HTMLElement) => Views;
+  before?: () => void; max?: number }): Earlier {
+  const max = o.max ?? maxRows; // the most a view holds: a longer log takes a press for each block
+  const root = el("div", { className: "earlier" });
+  const line = el("p", { className: "earlier-line", hidden: true });
+  const text = el("span");
+  const status = el("span", { className: "earlier-status" });
+  status.setAttribute("role", "status");
+  const mounted: Views[] = [];
+  let first = 0; // the first seq on the page, 0 until one is known
+  const show = () => {
+    const n = first - 1;
+    line.hidden = n < 1;
+    text.textContent = `${count.format(n)} earlier ${n === 1 ? "event" : "events"} not shown`;
+  };
+  const read = async (from: number, to: number) => {
+    const out: RoomEvent[] = [];
+    for (let after = from - 1; after < to;) {
+      const page = await o.load(after, pageSize);
+      out.push(...page.filter((e) => e.seq <= to));
+      if (page.length === 0) break;
+      after = page[page.length - 1].seq;
+    }
+    return out;
+  };
+  const load = button("Load them", "load-earlier", () => {
+    o.before?.();
+    status.textContent = "";
+    void busy(load, "Loading…", async () => {
+      const [from, to] = [Math.max(1, first - max), first - 1];
+      const events = await read(from, to); // all of them before any is drawn: a failure leaves no half block
+      const block = el("section", { className: "earlier-events", tabIndex: -1 });
+      block.setAttribute("aria-label", `Events ${count.format(from)} to ${count.format(to)}`);
+      const v = o.views(block);
+      for (const e of events) v.apply(e);
+      v.counters(`events ${from} to ${to}`);
+      mounted.push(v);
+      line.after(block);
+      first = from;
+      block.focus({ preventScroll: true });
+    }).then(show, (e: unknown) => { status.textContent = `Not loaded: ${e instanceof Error ? e.message : String(e)}`; });
+  });
+  line.append(text, " ", load, " ", status);
+  root.append(line);
+  return {
+    el: root,
+    starts(seq) {
+      if (first) return;
+      first = seq;
+      show();
+    },
+    dispose() { for (const v of mounted) v.destroy?.(); },
+  };
+}
diff --git a/web/src/room.ts b/web/src/room.ts
index ccf04098..2ae3642f 100644
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -6,6 +6,7 @@
 
 import { transcriptLog } from "./announce";
 import { api, confirmCoordination, fetchEvents, fetchNeeds, fetchSteerDraft, markMentionsRead, markSteerDraftSent, recoverCoordination } from "./api";
+import { mountEarlier } from "./earlier";
 import { mountBrand } from "./brand";
 import { focusRow, lastVisibleSeq, liveTail, rememberAction } from "./chat";
 import { RoomConnection, type Options, type RoomEvent, type Snapshot } from "./conn";
@@ -242,7 +243,14 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     chosen: (run) => rail.chosen(run),
     shots: { room: id, load: async (run) => (await fetchShots(id, o.get)).filter((s) => s.run === run) },
   });
-  const scrollIndex = mountScrollIndex(main.querySelector<HTMLElement>(".view-chat")!,
+  // The page opens at the log's tail: what came before it is counted above the transcript, and loads there.
+  const earlier = mountEarlier({
+    load: (after, limit) => fetchEvents(id, after, limit, o.get),
+    views: (el) => mountViews(el, (seq) => fork.open(seq), () => snap?.you.principal),
+    before: () => follow.hold(),
+  });
+  main.prepend(earlier.el);
+  const scrollIndex = mountScrollIndex(chatView,
     { nodes: () => summary?.flow?.nodes ?? [], mark: (run) => rail.mark(run) });
   let enabledActs = new Set<string>(Array.isArray(o.roomActs) ? o.roomActs : []);
   const roomActsPromise = typeof o.roomActs === "function" ? o.roomActs().catch(() => [] as string[]) : undefined;
@@ -394,7 +402,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // mounted page, rewriting them in place every second. It stops with the page, and on
   // its own once the page has left app (a re-mount or the "no such room" page replaced it).
   const ticker = setInterval(() => {
-    if (!app.contains(header)) { clearInterval(ticker); clearTimeout(patience); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
+    if (!app.contains(header)) { clearInterval(ticker); clearTimeout(patience); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); earlier.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); }
     else { needsPanelView.refresh(); refreshStrip(); rail.tick(Date.now()); }
   }, 1000);
   // The summary loads on mount, then at most once a second while events it folds arrive
@@ -566,6 +574,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
         const at = Date.parse(e.ts);
         if (Number.isFinite(at) && (lastEventAt === undefined || at > lastEventAt)) lastEventAt = at;
       }
+      earlier.starts(e.seq);
       views.apply(e);
       if (team.apply(e) && e.seq > mark) {
         if (!pane.isTeamVisible()) {
@@ -652,6 +661,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       viewToggle.dispose();
       announcer.dispose();
       follow.dispose();
+      earlier.dispose();
       shortcuts.dispose();
       roomCapabilities.dispose();
       const back = document.createElement("a");
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2245 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/earlier.ts web/src/room.ts web/test/earlier.test.ts web/test/room.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): say how many events a long log left out, and load them"
```

### Task 14: No empty bubble

**Requirement:** T14. `run_timings` and `output_shadowed` carry their facts in fields, not in `text`, so each drew an empty bubble. They get one plain line each. Any other message with no text gets its kind and its author.

**Files:**

- Modify: `web/src/app.css`
- Modify: `web/src/chat.ts`
- Modify: `web/src/room-state.ts`
- Test: `web/test/chat.test.ts`
- Test: `web/test/room-state.test.ts`

**Interfaces:**

- Consumes: `REASONS` (`reasons.ts`).
- Produces: `textless(ev: RoomEvent): string` in `chat.ts`.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/chat.test.ts b/web/test/chat.test.ts
index 23c51336..3f24c643 100644
--- a/web/test/chat.test.ts
+++ b/web/test/chat.test.ts
@@ -877,3 +877,37 @@ describe("liveTail", () => {
     expect(tail.el.querySelector("img")).toBeNull();
   });
 });
+
+// A room opened on run_timings and output_shadowed records drew an empty bubble for each.
+describe("a message with no text", () => {
+  const message = (payload: Record<string, unknown>) => {
+    const { el, view } = mount();
+    view.apply(ev(1, "message", { kind: "progress", text: "Working on it", delivery: "none" }));
+    view.apply(ev(2, "message", { text: "", delivery: "none", ...payload }));
+    inert(el);
+    expect(el.querySelectorAll(".bubble")).toHaveLength(1); // the first message's own
+    return el.querySelector<HTMLElement>('.sys[data-seq="2"]')!;
+  };
+  const line = (row: HTMLElement) => row.querySelector("span")!.textContent;
+  it("reads a run's timings as one line, the longest phase first", () => {
+    const row = message({ kind: "run_timings", timings: { phases: { boot: 12, conversation: 740, checks: 185, other: 0 }, checkRuns: 2, steps: 41 } });
+    expect(line(row)).toBe("Where the run's time went · conversation 12 min · checks 3 min · boot 12 s · 2 check runs · 41 steps");
+    expect(row.closest(".step")).toBeNull(); // it ends the run: never inside a folded step
+  });
+  it("reads an audit record as what the check would have done, with the object on GitHub", () => {
+    const output = { id: "0123456789abcdef", type: "comment", digest: "d".repeat(64), object: "https://github.com/o/r/issues/7#issuecomment-1" };
+    const row = message({ kind: "output_shadowed", output });
+    expect(line(row)).toBe("The run wrote this comment itself. The factory's check, on trial, would have let it through");
+    expect(row.querySelector("a")!.getAttribute("href")).toBe(output.object);
+    expect(line(message({ kind: "output_shadowed", output: { ...output, reason: "some_new_reason" } })))
+      .toBe("The run wrote this comment itself. The factory's check, on trial, would have stopped it: some new reason");
+  });
+  it.each([
+    [{ kind: "chat" }, "message from implementer · ikely2yk, with no text"],
+    [{ kind: "output_waiting", text: " \n" }, "output waiting from implementer · ikely2yk, with no text"],
+    [{ kind: "review_verdict", verdict: "approve" }, "review verdict: approve from implementer · ikely2yk, with no text"],
+    [{ kind: "run_timings", timings: "?" }, "run timings from implementer · ikely2yk, with no text"],
+  ])("names any other kind: %o", (payload, want) => {
+    expect(line(message(payload))).toBe(want);
+  });
+});
diff --git a/web/test/room-state.test.ts b/web/test/room-state.test.ts
index 6a30a774..740a0464 100644
--- a/web/test/room-state.test.ts
+++ b/web/test/room-state.test.ts
@@ -22,6 +22,13 @@ describe("RoomState", () => {
     s.apply(ev(6, "state_changed", { kind: "run_requested", role: "implementer", runId: "a2b3c4d5", consumed: [3] }));
     expect(s.queue()).toEqual([]);
   });
+  it("never names a message with no text as the latest activity", () => {
+    const s = new RoomState();
+    s.apply(agentEv(1, "message", { kind: "progress", text: "Pull request opened" }));
+    s.apply(agentEv(2, "message", { kind: "run_timings", text: "", timings: { phases: { boot: 3 } } }));
+    s.apply(agentEv(3, "message", { kind: "output_shadowed", text: "" }));
+    expect(s.latest()?.text).toBe("Pull request opened");
+  });
   it("keeps what a brief did not quote, and a reviewer's request consumes nothing", () => {
     const s = new RoomState();
     for (const seq of [1, 2, 3]) s.apply(ev(seq, "message", { kind: "chat", text: `m${seq}`, delivery: "queued" }));
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/chat.test.ts test/room-state.test.ts)
```

Expected:

```text
FAIL test/chat.test.ts > a message with no text > reads a run's timings as one line, the longest phase first
FAIL test/chat.test.ts > a message with no text > reads an audit record as what the check would have done, with the object on GitHub
FAIL test/chat.test.ts > a message with no text > names any other kind: { kind: 'chat' }
FAIL test/chat.test.ts > a message with no text > names any other kind: { kind: 'output_waiting', text: '
FAIL test/chat.test.ts > a message with no text > names any other kind: { kind: 'review_verdict', …(1) }
FAIL test/chat.test.ts > a message with no text > names any other kind: { kind: 'run_timings', timings: '?' }
… and 1 more
AssertionError: expected <div class="bubble" …(1)>…(1)</div>
AssertionError: expected '' to be 'Pull request opened' // Object.is equality
Tests 7 failed | 145 passed (152)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/src/app.css b/web/src/app.css
index 1df50750..cd6a67a7 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -769,6 +769,7 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
 .mark-text { overflow-wrap: anywhere; }
 .sys { font-style: italic; }
 .sys::before { content: "·"; }
+.sys > span { min-width: 0; overflow-wrap: anywhere; }
 .mk-harness_error .mark-text, .mk-limit .mark-text { color: var(--destructive); }
 .mark { max-width: var(--log-w); }
 /* U7: a run of plumbing rows reads as one "· N changes" line, open on click. */
diff --git a/web/src/chat.ts b/web/src/chat.ts
index 96f2e9d2..64fbf01f 100644
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -20,6 +20,7 @@ import { span } from "./duration";
 import type { Pulse } from "./liveness";
 import type { Latest } from "./room-state";
 import { screenshotCard, shotFromPayload, type Shot } from "./shots";
+import { REASONS } from "./reasons";
 import { REFUSALS } from "./skills";
 import { count, emptyTally, stepLine, stepState, type StepCall, type StepTally } from "./step";
 
@@ -497,6 +498,48 @@ function skillNote(ev: RoomEvent): HTMLElement {
   return row;
 }
 
+// textless is the one line a message with no text reads as, or "" when it has text. A run's timings and
+// the audit stage's record carry their facts in a field of their own; any other kind says what it is: an
+// empty bubble says nothing, and looks like a message that failed to load.
+export function textless(ev: RoomEvent): string {
+  const p = ev.payload ?? {};
+  if (typeof p.text === "string" && p.text.trim()) return "";
+  if (p.kind === "run_timings" && p.timings?.phases && typeof p.timings.phases === "object") {
+    const spent = Object.entries(p.timings.phases as Record<string, unknown>)
+      .filter((e): e is [string, number] => typeof e[1] === "number" && e[1] > 0).sort((a, b) => b[1] - a[1]);
+    const of = (n: unknown, one: string) => (typeof n === "number" && n > 0 ? [`${n} ${one}${n === 1 ? "" : "s"}`] : []);
+    return ["Where the run's time went", ...spent.map(([phase, s]) => `${phase} ${span(s * 1000)}`),
+      ...of(p.timings.checkRuns, "check run"), ...of(p.timings.steps, "step")].join(" · ");
+  }
+  if (p.kind === "output_shadowed" && typeof p.output?.type === "string") {
+    const o = p.output;
+    const refused = typeof o.reason === "string" && o.reason;
+    return `The run wrote this ${o.type.replaceAll("_", " ")} itself. The factory's check, on trial, would have ` +
+      (refused ? `stopped it: ${REASONS[o.reason]?.long ?? o.reason.replaceAll("_", " ")}` : "let it through");
+  }
+  const kind = typeof p.kind === "string" && p.kind !== "chat" ? p.kind.replaceAll("_", " ") : "message";
+  return `${kind}${p.verdict ? `: ${String(p.verdict).replaceAll("_", " ")}` : ""} from ${whoText(ev)}, with no text`;
+}
+
+// textlessNote draws that line, with the GitHub object an output names.
+function textlessNote(ev: RoomEvent, line: string): HTMLElement {
+  const row = el("div", `sys mk-${cls(ev.payload?.kind)}`);
+  row.append(el("span", "", line));
+  row.dataset.seq = String(ev.seq);
+  const url = String(ev.payload?.output?.object ?? "");
+  if (url.startsWith("https://github.com/")) {
+    const a = el("a", "", "on GitHub") as HTMLAnchorElement;
+    a.href = url;
+    a.target = "_blank";
+    a.rel = "noopener noreferrer";
+    row.append(a);
+  }
+  row.append(time(ev.ts));
+  const r = redacted(ev);
+  if (r) row.append(r);
+  return row;
+}
+
 // handoff renders work passing between roles: its line, then the agent's summary
 // as markdown (untrusted, T10).
 function handoff(ev: RoomEvent): HTMLElement {
@@ -692,6 +735,12 @@ export class ChatView {
           this.put(ev.seq, note, "member");
           break;
         }
+        const bare = textless(ev);
+        if (bare) {
+          // A run's timings end it and read in the stream; an audit record is part of the step's work.
+          this.put(ev.seq, textlessNote(ev, bare), p.kind === "run_timings" ? "break" : "member");
+          break;
+        }
         // An agent's message opens a step; anyone else's closes the one open.
         const row = this.tools(bubble(ev, this.clips, you), ev.seq);
         if (boring(ev)) row.dataset.boring = "1";
diff --git a/web/src/room-state.ts b/web/src/room-state.ts
index 0bdbdc10..606d0b47 100644
--- a/web/src/room-state.ts
+++ b/web/src/room-state.ts
@@ -124,7 +124,8 @@ export class RoomState {
       }
       case "message":
         if (p.kind === "team_comment") break;
-        if (ev.actor.kind === "agent" || ev.actor.kind === "human") {
+        // A message with no text (a run's timings, an audit record) is no activity to name.
+        if ((ev.actor.kind === "agent" || ev.actor.kind === "human") && String(p.text ?? "").trim()) {
           const said: Latest = { seq: ev.seq, text: firstLine(String(p.text ?? "")), status: "message", ts: ev.ts, ...role(ev) };
           const owner = ev.actor.kind === "agent" && ev.runId ? `agent:${ev.runId}` : ev.actor.id;
           this.set(said, ev.seq, owner);
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2252 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/src/app.css web/src/chat.ts web/src/room-state.ts web/test/chat.test.ts web/test/room-state.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): never draw an empty message"
```

### Task 15: A call its run never answered is settled

**Requirement:** T15. When a run ended before a result came, the call kept its spinner for good. The run's end, its agent leaving, or the room closing settles it. A late result still replaces the line.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/chat.ts`
- Modify: `web/src/room-state.ts`
- Modify: `web/src/step.ts`
- Test: `web/test/chat.test.ts`
- Test: `web/test/step.test.ts`

**Interfaces:**

- Consumes: `tally`, `stepLine` and `stepState` (`step.ts`).
- Produces: `terminal` is exported from `room-state.ts`; `StepTally` gains `lost: number`; `ToolCall`'s status may be `"lost"`.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/chat.test.ts b/web/test/chat.test.ts
index 3f24c643..3959c92b 100644
--- a/web/test/chat.test.ts
+++ b/web/test/chat.test.ts
@@ -911,3 +911,43 @@ describe("a message with no text", () => {
     expect(line(message(payload))).toBe(want);
   });
 });
+
+// A run that ended before a call's result left the call spinning for good.
+describe("a call with no result", () => {
+  const call = (seq: number, id: string) => ev(seq, "tool_call", { callId: id, tool: "read", args: { path: id } });
+  const result = (seq: number, id: string) => ev(seq, "tool_result", { callId: id, status: "ok", output: "x" });
+  const system = { kind: "system", id: "system:room-broker" };
+  const say = (seq: number) => ev(seq, "message", { kind: "progress", text: "Reading", delivery: "none" });
+  const line = (el: HTMLElement) => el.querySelector(".step-calls > summary")!.textContent;
+  it.each([
+    ["its run ends", ev(5, "state_changed", { kind: "run_phase", phase: "Succeeded" }, system)],
+    ["its agent leaves", { ...ev(5, "participant", { principal: "agent:ikely2yk", change: "left" }, system), runId: undefined }],
+    ["the room closes", { ...ev(5, "state_changed", { kind: "room_phase", phase: "Closed" }, system), runId: undefined }],
+  ])("says so once %s, and its step counts it", (_, end) => {
+    const { el, view } = mount();
+    for (const e of [say(1), call(2, "a"), result(3, "a"), call(4, "b")]) view.apply(e);
+    expect(line(el)).toContain("Running 2 tool calls");
+    view.apply(end);
+    expect(line(el)).toContain("Ran 2 tool calls · 1 without a result");
+    const row = el.querySelector<HTMLElement>('[data-call-id="b"]')!;
+    expect(row.querySelector(".t-status")!.textContent).toBe("no result recorded");
+    expect(row.querySelector(".icon-spinner")).toBeNull();
+    expect(row.textContent).not.toContain("waiting for the result");
+    inert(el);
+  });
+  it("leaves another run's call running, and takes a result that lands after all", () => {
+    const { el, view } = mount();
+    const other = { ...call(2, "b"), runId: "zzzz2222", actor: { kind: "agent", id: "agent:zzzz2222", role: "reviewer" } };
+    for (const e of [say(1), other, call(3, "a"), ev(4, "state_changed", { kind: "run_phase", phase: "Failed" }, system)]) view.apply(e);
+    const status = (id: string) => el.querySelector<HTMLElement>(`[data-call-id="${id}"]`)!.dataset.status;
+    expect([status("a"), status("b")]).toEqual(["lost", "running"]);
+    view.apply(result(5, "a"));
+    expect(status("a")).toBe("ok");
+  });
+  it("does not end a run that comes back", () => {
+    const { el, view } = mount();
+    const who = (seq: number, change: string) => ev(seq, "participant", { principal: "agent:ikely2yk", change }, system);
+    for (const e of [say(1), who(2, "left"), who(3, "joined"), call(4, "a")]) view.apply(e);
+    expect(el.querySelector<HTMLElement>('[data-call-id="a"]')!.dataset.status).toBe("running");
+  });
+});
diff --git a/web/test/step.test.ts b/web/test/step.test.ts
index a378881b..a099608f 100644
--- a/web/test/step.test.ts
+++ b/web/test/step.test.ts
@@ -24,6 +24,11 @@ describe("stepState", () => {
 });
 
 describe("stepLine", () => {
+  it("says how many calls a run ended without a result for, and settles the step", () => {
+    const x = tally(c("ok", t(1), t(2), "read"), c("lost", t(3)), c("lost", t(4)));
+    expect(stepLine(x)).toMatchObject({ head: "Ran 3 tool calls", exceptions: "2 without a result" });
+    expect(stepState(x)).toBe("done");
+  });
   it("counts commands while running, with no duration until one ends", () => {
     expect(stepLine(tally(c("running", t(1)), c("running", t(2))))).toEqual({ head: "Running 2 commands", exceptions: "", duration: "" });
   });
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/chat.test.ts test/step.test.ts)
```

Expected:

```text
FAIL test/chat.test.ts > a call with no result > says so once its run ends, and its step counts it
FAIL test/chat.test.ts > a call with no result > says so once its agent leaves, and its step counts it
FAIL test/chat.test.ts > a call with no result > says so once the room closes, and its step counts it
FAIL test/chat.test.ts > a call with no result > leaves another run's call running, and takes a result that lands after all
FAIL test/step.test.ts > stepLine > says how many calls a run ended without a result for, and settles the step
AssertionError: expected 'Running 2 tool calls · 1 s' to contain 'Ran 2 tool calls · 1 without a result'
AssertionError: expected [ 'running', 'running' ] to deeply equal [ 'lost', 'running' ]
AssertionError: expected { head: 'Ran 3 tool calls', …(2) } to match object { head: 'Ran 3 tool calls', …(1) }
Tests 5 failed | 130 passed (135)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 25cca8db..90879ddc 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -468,6 +468,8 @@ field (a radio or a button is not one), the new view announced politely.
   the role's glyph from the rail (`glyphs.ts`: tools for the implementer, an eye for the reviewer, …),
   a person for a human, a branch for a system actor such as the factory, 16 px in muted ink. Never
   a colour square: the state palette is the page's only colour, so an actor in pink read as a failure.
+- A call whose run ended with no result reads "no result recorded" beside a still circle, never a
+  spinner, and its step's line "Ran 3 tool calls · 1 without a result".
 - A step's line has no duration under 1 s, and its duration sits beside the line after a visible
   separator, never at the far edge.
 - A log the page opened past its first event says so at its top, "418 earlier events not shown", with
diff --git a/web/src/app.css b/web/src/app.css
index cd6a67a7..72ee440e 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -705,6 +705,7 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
 .t-status { display: inline-flex; gap: 4px; align-items: center; font-size: var(--text-small); }
 .t-status.st-ok { color: var(--placeholder); }
 .t-status.st-running { color: var(--link); }
+.t-status.st-lost { color: var(--muted-foreground); }
 .t-status.st-rejected { color: var(--warning-foreground); }
 .t-status.st-error { color: var(--destructive-text); }
 /* The live tail (chat.ts liveTail): the transcript's last line while an agent runs, in the log's
diff --git a/web/src/chat.ts b/web/src/chat.ts
index 64fbf01f..e5cc4f6a 100644
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -18,7 +18,7 @@ import { icon, type IconName } from "./icons";
 import { maxRows } from "./limits";
 import { span } from "./duration";
 import type { Pulse } from "./liveness";
-import type { Latest } from "./room-state";
+import { terminal, type Latest } from "./room-state";
 import { screenshotCard, shotFromPayload, type Shot } from "./shots";
 import { REASONS } from "./reasons";
 import { REFUSALS } from "./skills";
@@ -274,8 +274,12 @@ interface Call {
   call?: RoomEvent;
   result?: RoomEvent;
   decisions: RoomEvent[];
+  over?: boolean; // its run ended: no result will come
 }
 
+// runOf is the principal of the run an event belongs to, as the room's participants name it.
+const runOf = (ev: RoomEvent) => (ev.runId ? `agent:${ev.runId}` : ev.actor.id);
+
 // preview is the one-line summary of a call: its command, or its args compacted.
 function preview(call: RoomEvent | undefined, result: RoomEvent | undefined): string {
   const args = call?.payload?.args;
@@ -295,15 +299,17 @@ function polBadge(d: RoomEvent): HTMLElement {
 // The status a call line shows. ok is the norm: a muted check, no word. The rest are
 // named beside their icon, so a colour is never the only sign.
 const statuses: Record<string, [IconName, boolean]> = {
-  ok: ["check", false], running: ["spinner", false], rejected: ["ban", true], error: ["x", true],
+  ok: ["check", false], running: ["spinner", false], rejected: ["ban", true], error: ["x", true], lost: ["circle", true],
 };
+// The word a status is read as, when it is not the status itself.
+const statusWords: Record<string, string> = { lost: "no result recorded" };
 
 function statusMark(status: string): HTMLElement {
   const [glyph, worded] = statuses[status] ?? ["x", true];
   const s = el("span", `t-status st-${cls(status)}`);
   // A worded status is announced by its word; the icon then only decorates it.
   s.append(icon(glyph, worded ? undefined : status));
-  if (worded) s.append(el("span", "", status));
+  if (worded) s.append(el("span", "", statusWords[status] ?? status));
   return s;
 }
 
@@ -313,7 +319,7 @@ const capLines = 20;
 const capChars = 1500;
 
 function toolRow(c: Call): HTMLElement {
-  const status = c.result ? String(c.result.payload?.status ?? "ok") : "running";
+  const status = c.result ? String(c.result.payload?.status ?? "ok") : c.over ? "lost" : "running";
   const d = el("details", `tool st-${cls(status)}`) as HTMLDetailsElement;
   d.dataset.seq = String(c.seq);
   d.dataset.callId = c.callId;
@@ -364,7 +370,7 @@ function toolRow(c: Call): HTMLElement {
       body.append(more);
     }
   } else {
-    body.append(el("div", "t-sec", "waiting for the result…"));
+    body.append(el("div", "t-sec", c.over ? "The run ended with no result recorded for this call." : "waiting for the result…"));
   }
   const meta = [`callId ${c.callId}`];
   if (c.call?.payload?.class) meta.push(`class ${c.call.payload.class}`);
@@ -712,6 +718,25 @@ export class ChatView {
 
   private viewer(): string | undefined { return typeof this.you === "function" ? this.you() : this.you; }
 
+  // over is whether the run ev belongs to has ended, as the log said it: a call of its own that has no
+  // result by then never gets one, and must not spin for good. A run that comes back (resumed) is not over.
+  private ended = new Set<string>();
+  private over(ev: RoomEvent): boolean { return this.ended.has(runOf(ev)); }
+  private follow(ev: RoomEvent) {
+    const p = ev.payload ?? {};
+    const all = ev.type === "state_changed" && p.kind === "room_phase" && p.phase === "Closed";
+    const run = ev.type === "state_changed" && p.kind === "run_phase" && terminal.has(String(p.phase)) ? runOf(ev)
+      : ev.type === "participant" && p.change === "left" ? String(p.principal ?? "") : "";
+    if (ev.type === "participant" && p.change === "joined") this.ended.delete(String(p.principal ?? ""));
+    if (run) this.ended.add(run);
+    if (!run && !all) return;
+    for (const c of this.calls.values()) {
+      if (c.result || c.over || !c.call || (!all && runOf(c.call) !== run)) continue;
+      c.over = true;
+      this.put(c.seq, toolRow(c), "member");
+    }
+  }
+
   // rowFor is the row of a call the page still holds, for a link to it.
   rowFor(callId: string): HTMLElement | undefined { return this.rows.get(this.calls.get(callId)?.seq ?? -1); }
 
@@ -721,6 +746,7 @@ export class ChatView {
   apply(ev: RoomEvent) {
     const p = ev.payload ?? {};
     const you = this.viewer();
+    this.follow(ev);
     const put = (row: HTMLElement) => {
       const quiet = plumbing(ev, you);
       if (quiet) row.dataset.plumbing = "1";
@@ -820,7 +846,10 @@ export class ChatView {
       }
       this.pending.delete(callId);
     }
-    if (part === "call") c.call = ev;
+    if (part === "call") {
+      c.call = ev;
+      c.over = this.over(ev);
+    }
     else if (part === "result") c.result = ev;
     else if (!c.decisions.some((d) => d.seq === ev.seq)) c.decisions.push(ev);
     this.put(c.seq, toolRow(c), "member");
diff --git a/web/src/room-state.ts b/web/src/room-state.ts
index 606d0b47..783d50c7 100644
--- a/web/src/room-state.ts
+++ b/web/src/room-state.ts
@@ -239,7 +239,7 @@ export class RoomState {
 }
 
 // A run's terminal phases (internal/runwatch Terminal): its agent is gone.
-const terminal = new Set(["Succeeded", "Failed", "BudgetExhausted", "Revoked"]);
+export const terminal: ReadonlySet<string> = new Set(["Succeeded", "Failed", "BudgetExhausted", "Revoked"]);
 
 const maxCalls = maxRows; // the chat's row cap: an open call older than that is gone from the page too
 
diff --git a/web/src/step.ts b/web/src/step.ts
index ba600477..b56e696a 100644
--- a/web/src/step.ts
+++ b/web/src/step.ts
@@ -10,7 +10,7 @@ import { span } from "./duration";
 
 export interface StepCall {
   tool: string;
-  status: string; // "running" until the result lands, else the result's status
+  status: string; // "running" until the result lands, "lost" when its run ended first, else the result's status
   start: string; // the call's ts
   end?: string; // the result's ts
 }
@@ -20,6 +20,7 @@ export interface StepTally {
   running: number;
   rejected: number;
   failed: number; // error, or any status the page does not know
+  lost: number; // the run ended with no result recorded
   tools: number; // calls to a tool other than the terminal
   quiet: number; // plumbing rows: they count toward no call
   start: number; // ms; the earliest call's start
@@ -27,7 +28,7 @@ export interface StepTally {
 }
 
 export const emptyTally = (): StepTally =>
-  ({ calls: 0, running: 0, rejected: 0, failed: 0, tools: 0, quiet: 0, start: Infinity, end: -Infinity });
+  ({ calls: 0, running: 0, rejected: 0, failed: 0, lost: 0, tools: 0, quiet: 0, start: Infinity, end: -Infinity });
 
 // count adds a call (sign 1) or takes one away (sign -1); undefined is a plumbing row.
 // Taking a call away leaves start and end: a bound cannot be undone without a rescan,
@@ -41,6 +42,7 @@ export function count(t: StepTally, c: StepCall | undefined, sign: 1 | -1) {
   t.calls += sign;
   if (c.status === "running") t.running += sign;
   else if (c.status === "rejected") t.rejected += sign;
+  else if (c.status === "lost") t.lost += sign;
   else if (c.status !== "ok") t.failed += sign;
   if (c.tool !== "terminal") t.tools += sign;
   if (sign === 1) {
@@ -49,7 +51,7 @@ export function count(t: StepTally, c: StepCall | undefined, sign: 1 | -1) {
   }
 }
 
-// running: a call has no result yet; failed: one errored or was rejected; done: all ok.
+// running: a call has no result yet; failed: one errored or was rejected; done: all ok, or their run ended before a result.
 export type StepState = "running" | "failed" | "done";
 
 export function stepState(t: StepTally): StepState {
@@ -60,7 +62,7 @@ export function stepState(t: StepTally): StepState {
 
 export interface StepLine {
   head: string; // "Running 2 commands", "Ran 1 tool call", "3 changes" for plumbing alone
-  exceptions: string; // "1 rejected · 2 failed", or ""
+  exceptions: string; // "1 rejected · 2 failed · 3 without a result", or ""
   duration: string; // "15 s" (duration.ts's span), or "" for one call, none finished, or under 1 s
 }
 
@@ -68,7 +70,7 @@ export function stepLine(t: StepTally): StepLine {
   if (t.calls === 0) return { head: `${t.quiet} ${t.quiet === 1 ? "change" : "changes"}`, exceptions: "", duration: "" };
   const one = t.calls === 1;
   const noun = t.tools === 0 ? (one ? "command" : "commands") : (one ? "tool call" : "tool calls");
-  const exceptions = [[t.rejected, "rejected"], [t.failed, "failed"]].filter(([k]) => (k as number) > 0)
+  const exceptions = [[t.rejected, "rejected"], [t.failed, "failed"], [t.lost, "without a result"]].filter(([k]) => (k as number) > 0)
     .map(([k, word]) => `${k} ${word}`).join(" · ");
   return {
     head: `${t.running > 0 ? "Running" : "Ran"} ${t.calls} ${noun}`,
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2258 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/chat.ts web/src/room-state.ts web/src/step.ts web/test/chat.test.ts web/test/step.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): settle the calls a run ended without a result for"
```

- [ ] **Open PR 7:** run `task check`, push `fix/web-true-transcript`, and open it with the title `fix(web): say what a room's log leaves out or never got`.

## PR 8: offer Retry beside every read that failed

### Task 16: The Evidence filter shows its choice

**Requirement:** T16. `aria-pressed` was set and nothing drew it. The choice gets a check and its weight, as Follow has.

**Files:**

- Modify: `web/src/app.css`
- Test: `web/test/layout.test.ts`

**Interfaces:**

- Consumes: Nothing.
- Produces: Nothing new.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/layout.test.ts b/web/test/layout.test.ts
index 1f5f42ca..1e65666f 100644
--- a/web/test/layout.test.ts
+++ b/web/test/layout.test.ts
@@ -152,3 +152,10 @@ describe("trackPinned", () => {
     expect(read("--header-h")).toBe("50px");
   });
 });
+
+describe("the Evidence page's status filter", () => {
+  it("marks the choice that is on by a check and its weight, not by a tone alone", () => {
+    expect(decl(css, '.evidence-status-filter button[aria-pressed="true"]')).toMatch(/font-weight:\s*700/);
+    expect(decl(css, '.evidence-status-filter button[aria-pressed="true"]::before')).toMatch(/border-width:\s*0 0 1\.5px 1\.5px/);
+  });
+});
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/layout.test.ts)
```

Expected:

```text
FAIL test/layout.test.ts > the Evidence page's status filter > marks the choice that is on by a check and its weight, not by a tone alone
AssertionError: rule .evidence-status-filter button[aria-pressed="true"]: expected null not to be null
Tests 1 failed | 20 passed (21)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/src/app.css b/web/src/app.css
index 72ee440e..94d3f7c1 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -802,6 +802,13 @@ button:focus-visible, input:focus-visible, select:focus-visible, textarea:focus-
   content: ""; flex: none; width: 8px; height: 4px; margin: 0 1px 3px; border: solid currentColor; border-width: 0 0 1.5px 1.5px; rotate: -45deg;
 }
 .follow-toggle .view-key { font-weight: 400; }
+/* The Evidence page's status filter: the choice that is on is raised, bold and checked, as Follow is. */
+.evidence-status-filter { display: flex; flex-wrap: wrap; gap: 4px; }
+.evidence-status-filter button { display: inline-flex; gap: 6px; align-items: center; border-color: transparent; background: var(--muted); color: var(--muted-foreground); }
+.evidence-status-filter button[aria-pressed="true"] { background: var(--card); color: var(--foreground); border-color: var(--input); font-weight: 700; }
+.evidence-status-filter button[aria-pressed="true"]::before {
+  content: ""; flex: none; width: 8px; height: 4px; margin: 0 1px 3px; border: solid currentColor; border-width: 0 0 1.5px 1.5px; rotate: -45deg;
+}
 /* The shortcuts (shortcuts.ts): a quiet button at the row's end opens the list, a native modal
    dialog in the card's dress; Esc and its Close button shut it. */
 .keys-button {
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2259 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/src/app.css web/test/layout.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): show which Evidence filter is on"
```

### Task 17: A read that failed offers Retry

**Requirement:** T17. Failed pages said "Retry." in their text with no button, and an unreadable repository lost its link. The two optional panels of a room (its lessons, its skills) still hide when they fail: that is a rule of theirs.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/approval-memory.ts`
- Modify: `web/src/controls.ts`
- Modify: `web/src/needs.ts`
- Modify: `web/src/policy-page.ts`
- Modify: `web/src/projects.ts`
- Modify: `web/src/room.ts`
- Modify: `web/src/settings.ts`
- Modify: `web/src/skill-recs.ts`
- Modify: `web/src/view.ts`
- Test: `web/test/approval-memory.test.ts`
- Test: `web/test/needs.test.ts`
- Test: `web/test/projects.test.ts`
- Test: `web/test/settings.test.ts`

**Interfaces:**

- Consumes: `renderFetchError(message, onRetry)` (`controls.ts`). Plan 2 moves it to `states.ts`.
- Produces: `renderFetchError` drops a trailing "Retry." from its message: the button says it.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/approval-memory.test.ts b/web/test/approval-memory.test.ts
index 8cf8744b..de6ae03c 100644
--- a/web/test/approval-memory.test.ts
+++ b/web/test/approval-memory.test.ts
@@ -113,7 +113,8 @@ describe("approval memory", () => {
     const down = document.createElement("div");
     mountApprovalMemory(down, fake({ "/api/approval-memory/grants": { status: 503, body: {} } }));
     await flush();
-    expect(down.querySelector(".grants-note")!.textContent).toBe("The grants are unavailable: 503.");
+    expect(down.querySelector(".grants-note .notice")!.textContent).toBe("The grants are unavailable: 503.");
+    expect(down.querySelector('.grants-note [data-act="retry"]')).not.toBeNull();
   });
   it("splits a grant's audit into its usage and its outcome", () => {
     const box = history({ grant, outside: [], events: [
diff --git a/web/test/needs.test.ts b/web/test/needs.test.ts
index 0716d492..c811db1d 100644
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -184,7 +184,11 @@ describe("the panel's list from the needs route", () => {
     panel.setSummary(sum([{ kind: "hold", id: "waiting_human_driver", what: "hand the driver back", url: "u" }]));
     await panel.refresh();
     expect([...root.querySelectorAll("ul.needs-other li")].map((l) => l.className)).toEqual(["need", "needs-stale"]);
-    expect(root.querySelector("li.needs-stale")?.textContent).toBe("The needs list is unavailable: 503.");
+    expect(root.querySelector("li.needs-stale .notice")?.textContent).toBe("The needs list is unavailable: 503.");
+    const kept = root.querySelector('li.needs-stale [data-act="retry"]');
+    expect(kept).not.toBeNull();
+    await panel.refresh();
+    expect(root.querySelector('li.needs-stale [data-act="retry"]')).toBe(kept); // the same line, so the focus on it stays
     expect(root.hidden).toBe(false);
     expect(panel.count()).toBe(1); // the line is not a need
   });
@@ -284,7 +288,7 @@ describe("the panel's list from the needs route", () => {
   it("shows the warning, and no Needs you heading, when only the read failed", async () => {
     const { root, needs: panel } = mount(new RoomState(), [], { needs: async () => { throw new Error("The needs list is unavailable: 503."); } });
     await panel.refresh();
-    expect([...root.querySelectorAll("ul.needs-other li")].map((l) => l.textContent))
+    expect([...root.querySelectorAll("ul.needs-other li .notice")].map((l) => l.textContent))
       .toEqual(["The needs list is unavailable: 503."]);
     expect(root.querySelector("ul.needs-other li.needs-stale")).not.toBeNull();
     expect(root.hidden).toBe(false);
diff --git a/web/test/projects.test.ts b/web/test/projects.test.ts
index b3f8c82b..f5a2755c 100644
--- a/web/test/projects.test.ts
+++ b/web/test/projects.test.ts
@@ -132,15 +132,15 @@ describe("mountProjects", () => {
     }
   });
 
-  it("says why when the list cannot be read, and recovers on the next refresh", async () => {
+  it("says why when the list cannot be read, and recovers on Retry", async () => {
     history.replaceState(null, "", "/projects");
     const app = document.createElement("div");
     const m = manual();
     let down = true;
     await mountProjects(app, fake({ "/api/projects": () => (down ? new Response("", { status: 503 }) : json([row()])) }), undefined, m.refresh);
-    expect(app.querySelector(".notice")?.textContent).toBe("The project list is unavailable (503).");
+    expect(app.querySelector(".fetch-error .notice")?.textContent).toBe("The project list is unavailable (503).");
     down = false;
-    m.fires.at(-1)!();
+    app.querySelector<HTMLButtonElement>('[data-act="retry"]')!.click();
     await vi.waitFor(() => expect(app.querySelectorAll("tbody a.task-link")).toHaveLength(1));
     expect(app.querySelector(".notice")?.textContent).toBe("");
   });
@@ -149,7 +149,7 @@ describe("mountProjects", () => {
     history.replaceState(null, "", "/projects");
     const app = document.createElement("div");
     await mountProjects(app, (() => Promise.reject(new TypeError("Failed to fetch"))) as typeof fetch);
-    expect(app.querySelector(".notice")?.textContent).toBe("The project list is unavailable: Failed to fetch");
+    expect(app.querySelector(".fetch-error .notice")?.textContent).toBe("The project list is unavailable: Failed to fetch");
     expect(app.querySelector("h1")?.textContent).toBe("Projects");
   });
 });
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
index 2ef98974..8f099163 100644
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -937,3 +937,45 @@ describe("the filter", () => {
     expect(polCalls).toContain("/api/policy/repositories/Smana/slow-repo?summary=1");
   });
 });
+
+// A repository whose read failed lost its link, and no failed page offered a way to try again.
+describe("a read that failed", () => {
+  const retry = (el: ParentNode) => el.querySelector<HTMLButtonElement>('[data-act="retry"]')!;
+  const repo = "/api/policy/repositories/Smana/cloud-native-ref";
+  it.each(["/policies", "/policies/evidence", "/policies/Smana/cloud-native-ref", "/policies/decisions/Smana/cloud-native-ref/7", "/policies/policies/dead-links", "/system"])(
+    "%s says why and Retry reads it again", async (path) => {
+      const app = document.createElement("div");
+      const calls: string[] = [];
+      await mountSettings(app, path, fakeFetch({}, calls));
+      expect(app.querySelector(".fetch-error .notice")!.textContent).not.toBe("");
+      const n = calls.length;
+      retry(app).click();
+      await settle();
+      expect(calls.length).toBeGreaterThan(n);
+    });
+  it("keeps the link of a repository that cannot be read, and Retry fills its row", async () => {
+    const app = document.createElement("div");
+    const routes: Record<string, unknown> = { "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] } };
+    await mountSettings(app, "/policies", fakeFetch(routes));
+    const row = () => app.querySelector<HTMLTableRowElement>("table.repo-table tbody tr")!;
+    expect(row().querySelector("a")!.getAttribute("href")).toBe("/policies/Smana/cloud-native-ref");
+    routes[repo] = page();
+    retry(row()).click();
+    await vi.waitFor(() => expect(row().lastElementChild!.textContent).toContain("Eligible"));
+    expect(app.querySelectorAll("table.repo-table tbody tr")).toHaveLength(1);
+  });
+  it("offers Retry on the Evidence page's row and on the recent decisions", async () => {
+    const app = document.createElement("div");
+    const routes: Record<string, unknown> = { "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] } };
+    await mountSettings(app, "/policies/evidence", fakeFetch(routes));
+    routes[repo] = page();
+    retry(app).click();
+    await vi.waitFor(() => expect(app.querySelector(".evidence-table")!.textContent).toContain("Eligible"));
+    const one = document.createElement("div");
+    await mountSettings(one, "/policies/Smana/cloud-native-ref", fakeFetch(routes));
+    await vi.waitFor(() => expect(one.textContent).toContain("The recent decisions could not be read."));
+    routes[`${repo}/decisions`] = { days: 7, decisions: [] };
+    retry(one).click();
+    await vi.waitFor(() => expect(one.textContent).not.toContain("could not be read"));
+  });
+});
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/approval-memory.test.ts test/needs.test.ts test/projects.test.ts test/settings.test.ts)
```

Expected:

```text
FAIL test/approval-memory.test.ts > approval memory > says a list may be short when access could not be verified, and says a refusal
FAIL test/needs.test.ts > the panel's list from the needs route > keeps the summary's items and says why when the read fails
FAIL test/needs.test.ts > the panel's list from the needs route > shows the warning, and no Needs you heading, when only the read failed
FAIL test/projects.test.ts > mountProjects > says why when the list cannot be read, and recovers on Retry
FAIL test/projects.test.ts > mountProjects > says a failed fetch in words, never a blank page
FAIL test/settings.test.ts > a read that failed > /policies says why and Retry reads it again
… and 7 more
TypeError: Cannot read properties of null (reading 'textContent')
AssertionError: expected undefined to be 'The needs list is unavailable: 503.' // Object.is equality
AssertionError: expected [] to deeply equal [ Array(1) ]
Tests 13 failed | 168 passed (181)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 90879ddc..f24d2c86 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -345,6 +345,9 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
 ### Inputs / Fields
 - **Style:** card fill, 1 px `--input` edge (3:1), 6 px radius, placeholder in muted ink.
 - **Focus:** the ring below.
+- **A read that failed:** `renderFetchError` (`controls.ts`): why, in the place of what could not be
+  read, beside a **Retry** button that reads it again. The text never tells the reader to retry
+  without that button, and a row that names something keeps its link.
 - **Error:** the field's message in `--destructive-text`; the YAML gutter marks the line in bold
   pink.
 
diff --git a/web/src/approval-memory.ts b/web/src/approval-memory.ts
index 501ef546..7298ecba 100644
--- a/web/src/approval-memory.ts
+++ b/web/src/approval-memory.ts
@@ -7,7 +7,7 @@
 // as is. Every string is a maintainer's or the broker's, so all of it enters the DOM as text.
 
 import { api } from "./api";
-import { button, el } from "./controls";
+import { button, el, renderFetchError } from "./controls";
 import { repoPath } from "./summary";
 
 // Grant is one grant as GET /api/approval-memory/grants lists it.
@@ -278,7 +278,7 @@ function row(g: Grant, act: (g: Grant, action: string) => Promise<void>, get: ty
 
   const slot = el("div");
   const historyBtn = button("History", "history", async () => {
-    if (slot.firstChild) {
+    if (slot.firstChild && !slot.querySelector(".fetch-error")) {
       slot.replaceChildren();
       historyBtn.setAttribute("aria-expanded", "false");
       return;
@@ -288,7 +288,7 @@ function row(g: Grant, act: (g: Grant, action: string) => Promise<void>, get: ty
       slot.replaceChildren(history(await fetchGrant(g.id, get)));
       historyBtn.setAttribute("aria-expanded", "true");
     } catch (e) {
-      slot.replaceChildren(el("p", { className: "grants-note", textContent: explainGrantError((e as Error).message) }));
+      slot.replaceChildren(renderFetchError(explainGrantError((e as Error).message), () => historyBtn.click()));
       historyBtn.setAttribute("aria-expanded", "false");
     } finally {
       historyBtn.disabled = false;
@@ -454,7 +454,7 @@ export function mountApprovalMemory(root: HTMLElement, get: typeof fetch = fetch
   status.setAttribute("aria-label", "Filter by status");
   status.append(el("option", { value: "", textContent: "any status" }), ...statuses.map((s) => el("option", { value: s, textContent: s })));
   const exportLink = el("a", { href: "/api/approval-memory/export", textContent: "Export as YAML" });
-  const note = el("p", { className: "grants-note" });
+  const note = el("div", { className: "grants-note" });
   note.setAttribute("role", "status");
   note.setAttribute("aria-live", "polite");
   const list = el("ul", { className: "grants" });
@@ -485,12 +485,11 @@ export function mountApprovalMemory(root: HTMLElement, get: typeof fetch = fetch
       const l = await fetchGrants(search.value.trim(), status.value, get);
       if (reqSeq !== seq) return;
       list.replaceChildren(...l.grants.map((g) => row(g, act, get)));
-      note.textContent = l.unverified
-        ? "Some repositories' access could not be verified: their grants are not listed. Retry."
-        : l.grants.length ? "" : "No grant matches.";
+      if (l.unverified) note.replaceChildren(renderFetchError("Some repositories' access could not be verified: their grants are not listed.", () => void refresh()));
+      else note.textContent = l.grants.length ? "" : "No grant matches.";
     } catch (e) {
       if (reqSeq !== seq) return;
-      note.textContent = explainGrantError((e as Error).message);
+      note.replaceChildren(renderFetchError(explainGrantError((e as Error).message), () => void refresh()));
     }
   };
   search.oninput = () => {
diff --git a/web/src/controls.ts b/web/src/controls.ts
index 21f8a98d..0a17ca9b 100644
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -179,10 +179,10 @@ export function labelled(text: string, field: HTMLElement, cls = "field"): HTMLL
 }
 
 // renderFetchError is a failed load's message beside Retry: the one error idiom of the settings,
-// Routines and Learning pages. The message is the caller's, set as text.
+// Routines and Learning pages. The message is the caller's, set as text; the button says "Retry", so the text does not.
 export function renderFetchError(message: string, onRetry: () => void): HTMLElement {
   const box = el("div", { className: "fetch-error" });
-  const p = el("p", { className: "notice", textContent: message });
+  const p = el("p", { className: "notice", textContent: message.replace(/\s*Retry\.$/, "") });
   p.setAttribute("role", "alert");
   box.append(p, button("Retry", "retry", onRetry));
   return box;
diff --git a/web/src/needs.ts b/web/src/needs.ts
index 55a9d574..4c61f222 100644
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -13,7 +13,7 @@ import { nav, startGitHubApprove, type NeedItem, type NeedsPage } from "./api";
 import { decideStatus, deadlineText, expiredAt, expiredText, ruleFor } from "./approval-help";
 import { focusRow } from "./chat";
 import type { Frame, Snapshot } from "./conn";
-import { act, approvalAnchor, approvalCard, button, confirmButton, el, keyed, named, rejection, type Sender } from "./controls";
+import { act, approvalAnchor, approvalCard, button, confirmButton, el, keyed, named, rejection, renderFetchError, type Sender } from "./controls";
 import type { RoomState } from "./room-state";
 import { inlineCode, needsItems, type ProposedPlan, type Summary } from "./summary";
 
@@ -568,7 +568,15 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
       return kept?.textContent === text ? kept : el("li", { className: cls, textContent: text });
     };
     const notes: HTMLLIElement[] = [];
-    if (stale) notes.push(note("needs-stale", stale));
+    if (stale) {
+      const kept = other.querySelector<HTMLLIElement>(":scope > li.needs-stale");
+      const li = kept?.dataset.said === stale ? kept : el("li", { className: "needs-stale" });
+      if (li !== kept) {
+        li.dataset.said = stale;
+        li.append(renderFetchError(stale, () => void read()));
+      }
+      notes.push(li);
+    }
     if (unread.length) notes.push(note("needs-unread", unreadLine(unread)));
     for (const s of settled) notes.push(note("needs-settled", s.text));
     const next = [...items, ...notes];
diff --git a/web/src/policy-page.ts b/web/src/policy-page.ts
index 4624121f..c6ba275d 100644
--- a/web/src/policy-page.ts
+++ b/web/src/policy-page.ts
@@ -2,6 +2,7 @@
 
 // A reusable policy, the repositories that bind it, and an editor built from presets and valid fields.
 // The factory validates every preview; committing the resulting manifest remains a maintainer's job.
+import { renderFetchError } from "./controls";
 import { explain, post, read } from "./settings-api";
 import { fileActions, toYAML } from "./policy-editor";
 import { backtestView, type Backtest } from "./backtest";
@@ -95,7 +96,7 @@ export async function policyPage(app: HTMLElement, name: string, get: typeof fet
     p = policyRes;
     catalog = catalogRes ?? [p];
     repositories = reposRes;
-  } catch (e) { main.replaceChildren(crumb, el("p", explain(e instanceof Error ? e.message : String(e)), "notice")); return; }
+  } catch (e) { main.replaceChildren(crumb, renderFetchError(explain(e instanceof Error ? e.message : String(e)), () => void policyPage(app, name, get, theme))); return; }
   main.replaceChildren(crumb);
   // The sentence the factory built, what checks the meaning, and the fields the form cannot edit.
   main.append(meaningNode(p.meaning));
diff --git a/web/src/projects.ts b/web/src/projects.ts
index f895c47c..b646d225 100644
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -139,7 +139,7 @@ export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch,
     try {
       const r = await api(closed.checked ? "/api/projects?closed=1" : "/api/projects", {}, get);
       if (!r.ok) {
-        if (mark === seq) notice.textContent = `The project list is unavailable (${r.status}).`;
+        if (mark === seq) notice.replaceChildren(renderFetchError(`The project list is unavailable (${r.status}).`, () => void refetch()));
         return false;
       }
       const rows = (await r.json()) as ProjectRow[];
@@ -150,8 +150,8 @@ export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch,
       return true;
     } catch (e) {
       if (mark === seq) {
-        notice.textContent = e instanceof SignInRequired ? "signing in again…"
-          : `The project list is unavailable: ${e instanceof Error ? e.message : String(e)}`;
+        notice.replaceChildren(e instanceof SignInRequired ? "signing in again…"
+          : renderFetchError(`The project list is unavailable: ${e instanceof Error ? e.message : String(e)}`, () => void refetch()));
       }
       return false;
     }
diff --git a/web/src/room.ts b/web/src/room.ts
index 2ae3642f..01d9527e 100644
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -10,7 +10,7 @@ import { mountEarlier } from "./earlier";
 import { mountBrand } from "./brand";
 import { focusRow, lastVisibleSeq, liveTail, rememberAction } from "./chat";
 import { RoomConnection, type Options, type RoomEvent, type Snapshot } from "./conn";
-import { hasControls, mountControls, mountGuideComposer, mountStop, rejection, shortPrincipal } from "./controls";
+import { hasControls, mountControls, mountGuideComposer, mountStop, rejection, renderFetchError, shortPrincipal } from "./controls";
 import { mountFollow } from "./follow";
 import { mountFork } from "./fork";
 import { mountNeeds } from "./needs";
@@ -71,7 +71,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   const lead = document.createElement("section");
   lead.className = "summary";
   lead.hidden = true;
-  const summaryError = document.createElement("p");
+  const summaryError = document.createElement("div");
   summaryError.className = "summary-error";
   summaryError.setAttribute("role", "status");
   summaryError.hidden = true;
@@ -470,7 +470,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       settled();
     }).catch((e) => {
       if (stopped || n < rendered) return;
-      summaryError.textContent = e instanceof Error ? e.message : String(e);
+      summaryError.replaceChildren(renderFetchError(e instanceof Error ? e.message : String(e), () => loadSummary()));
       summaryError.hidden = lead.hidden = false;
       summaryIn = true;
       settled();
diff --git a/web/src/settings.ts b/web/src/settings.ts
index 3d3469d2..e1c353bd 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -5,6 +5,7 @@
 // exceptions. The broker decides every write (MP17): this page shows what it answers, and a
 // button it hides is only a convenience. Every value is written as text.
 
+import { renderFetchError } from "./controls";
 import { SignInRequired } from "./api";
 import { classCard, READING } from "./class-card";
 import type { Sentence } from "./sentence";
@@ -329,8 +330,10 @@ export function evidenceAge(r: Report, now: number = Date.now()): (string | Node
 // poll is how often, and how many times, a page with pending evidence asks again; a test shortens it.
 export const poll = { every: 5000, times: 60 };
 
-function failed(main: HTMLElement, e: unknown) {
-  main.replaceChildren(el("p", e instanceof SignInRequired ? "signing in again…" : explain(e instanceof Error ? e.message : String(e)), "notice"));
+// failed puts why the page could not be read in its place, beside a Retry that reads it again.
+function failed(main: HTMLElement, e: unknown, retry: () => void) {
+  main.replaceChildren(e instanceof SignInRequired ? el("p", "signing in again…", "notice")
+    : renderFetchError(explain(e instanceof Error ? e.message : String(e)), retry));
 }
 
 function loadingSkeleton(label: string, rows = 3): HTMLElement {
@@ -531,6 +534,7 @@ async function systemPage(app: HTMLElement, get: typeof fetch, theme?: ThemeCont
   const nodes: HTMLElement[] = [];
   const envSec = install ? environmentSection(install) : undefined;
   if (envSec) nodes.push(envSec);
+  else if (!install) nodes.push(renderFetchError("What is installed could not be read.", () => void systemPage(app, get, theme)));
   nodes.push(accountsSection());
   main.replaceChildren(...nodes);
 }
@@ -603,11 +607,11 @@ async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
     };
     // Paint the repository rows immediately once /api/policy/repositories returns, then fill each
     // row incrementally as its summary and decision counts arrive.
-    const repoTable = table(
-      ["Repository", "Merged on its own", "Merged after approval", "Would have merged", "Waited (7 days)", "Closest to going live"],
-      repositories.map((repo) => [repoCell(repo), reading(), reading(), reading(), reading(), reading("Loading repository policy status.")]),
-      "repo-table",
-    );
+    const columns = ["Repository", "Merged on its own", "Merged after approval", "Would have merged", "Waited (7 days)", "Closest to going live"];
+    const waiting = (repos: string[]) => table(columns,
+      repos.map((repo) => [repoCell(repo), reading(), reading(), reading(), reading(), reading("Loading repository policy status.")]), "repo-table");
+    const waitingRow = (repo: string) => waiting([repo]).tBodies[0].rows[0];
+    const repoTable = waiting(repositories);
     const { box, apply } = filterField({ label: "Filter repositories", noun: ["repository", "repositories"],
       items: () => [...repoTable.tBodies[0].rows], text: (tr) => `${tr.cells[0].querySelector("a")?.textContent ?? tr.cells[0].textContent} ${tr.dataset.object ?? ""}` });
     const filterInput = box.querySelector<HTMLInputElement>('input[type="search"]');
@@ -619,7 +623,7 @@ async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
     }
     main.replaceChildren(box, repoTable);
     tail();
-    await eachLimited(repositories.length, 4, async (i) => {
+    const fill = async (i: number) => {
       const repo = repositories[i];
       const row = repoTable.tBodies[0].rows[i];
       const cells = row.cells;
@@ -629,8 +633,11 @@ async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
         report = summary.report;
       } catch (e) {
         const msg = e instanceof Error ? e.message : String(e);
-        cells[0].replaceChildren(repo);
-        spanMessage(row, `Not readable: ${explain(msg)}`);
+        // The name keeps its link: the repository's own page may read what this summary could not.
+        spanMessage(row, renderFetchError(`Not readable: ${explain(msg)}`, () => {
+          row.replaceWith(waitingRow(repo));
+          void fill(i);
+        }));
         return;
       }
       row.dataset.object = report.repositoryObject ?? "";
@@ -641,8 +648,9 @@ async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
       await readRecent(p, repo, get);
       const counts = p.recent ? decisionCounts(p.recent) : undefined;
       [counts?.automatic, counts?.afterApproval, counts?.wouldMerge, counts?.waited].forEach((n, j) => { cells[j + 1].replaceChildren(n === undefined ? "-" : String(n)); });
-    });
-  } catch (e) { failed(main, e); }
+    };
+    await eachLimited(repositories.length, 4, fill);
+  } catch (e) { failed(main, e, () => void repositories(app, get, theme)); }
 }
 
 // loadingCell is what a cell of a row whose evidence the factory is still reading holds.
@@ -683,7 +691,7 @@ async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
   try {
     ({ repositories } = await read<{ repositories: string[] }>("/api/policy/repositories", get));
     pages = await readAll(repositories, get);
-  } catch (e) { failed(main, e); return; }
+  } catch (e) { failed(main, e, () => void evidencePage(app, get, theme)); return; }
 
   let statusFilter: EvidenceFilter = "all";
   const filterBar = el("div", undefined, "filter evidence-filter");
@@ -782,7 +790,9 @@ async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeCo
     for (const [i, r] of repositories.entries()) {
       const page = pages[i];
       if (page instanceof Error) {
-        rows.push([link(`/policies/${repoPath(r)}`, r), "-", "-", "Not readable", explain(page.message)]);
+        rows.push([link(`/policies/${repoPath(r)}`, r), "-", "-", "Not readable", renderFetchError(explain(page.message), () => {
+          void readAll([r], get).then(([again]) => { pages[i] = again; draw(); });
+        })]);
         meta.push({ mode: "error", eligible: false, search: r });
         continue;
       }
@@ -871,7 +881,7 @@ async function repositoryPage(app: HTMLElement, repository: string, get: typeof
     if (pages[0] instanceof Error) throw pages[0];
     page = pages[0];
     page.policySpecs = policySpecs;
-  } catch (e) { failed(main, e); main.prepend(crumb); return; }
+  } catch (e) { failed(main, e, () => void repositoryPage(app, repository, get, theme)); main.prepend(crumb); return; }
   // The recent decisions, a GitHub search of seconds, fill their section once the page is drawn.
   const recent = readRecent(page, repository, get);
   const reload = () => void repositoryPage(app, repository, get, theme);
@@ -937,10 +947,19 @@ async function repositoryPage(app: HTMLElement, repository: string, get: typeof
   main.append(el("h2", "Recent decisions"));
   const decisions = el("p", "Reading recent decisions\u2026", "reading");
   main.append(decisions);
-  const filled = recent.then(() => decisions.replaceWith(
+  const showDecisions = (): Element => (
     page.recent?.decisions.length ? recentDecisions(page.recent, undefined, livePolicies(page.report))
-      : page.recentUnavailable ? el("p", "Recent decisions are not available from this factory. The policies below still work.", "notice")
-        : el("p", "No decision was recorded in this window.")));
+      : page.recentUnavailable ? renderFetchError("The recent decisions could not be read. The policies on this page still work.", () => {
+        const wait = el("p", "Reading recent decisions\u2026", "reading");
+        shown.replaceWith(wait);
+        shown = wait;
+        page.recentUnavailable = false;
+        void readRecent(page, repository, get).then(putDecisions);
+      })
+        : el("p", "No decision was recorded in this window."));
+  let shown: Element = decisions;
+  const putDecisions = () => { const next = showDecisions(); shown.replaceWith(next); shown = next; };
+  const filled = recent.then(putDecisions);
 
   main.append(el("h2", "Decision timeline"));
   const tl = el("form", undefined, "timeline-form");
@@ -1155,5 +1174,5 @@ async function timelinePage(app: HTMLElement, repository: string, pr: number, ge
       sec.append(links, stepsTable, el("h3", "Bound to"), revTable);
       main.append(sec);
     }
-  } catch (e) { failed(main, e); main.prepend(crumb); }
+  } catch (e) { failed(main, e, () => void timelinePage(app, repository, pr, get, theme)); main.prepend(crumb); }
 }
diff --git a/web/src/skill-recs.ts b/web/src/skill-recs.ts
index 83a3b380..644a4ee1 100644
--- a/web/src/skill-recs.ts
+++ b/web/src/skill-recs.ts
@@ -7,7 +7,7 @@
 // creator; Dismiss hides it until new evidence (D42). Every string enters the DOM as text.
 
 import { api, SignInRequired } from "./api";
-import { el } from "./controls";
+import { el, renderFetchError } from "./controls";
 import { dismissRecommendation, findMore, FIND_MORE_OUTCOMES, type RecCard, type RecsResponse } from "./skills-api";
 
 export type { RecCard, RecEvidence, RecsResponse } from "./skills-api";
@@ -255,7 +255,7 @@ export function renderRecommended(repo: string, data: RecsResponse, get: typeof
   const canFind = maint && (data.findMore?.configured ?? false);
   if (data.unavailable) {
     section.append(el("h2", { textContent: "Recommended" }),
-      el("p", { className: "rec-next", textContent: "Recommendations could not be read right now; reload the page to retry." }));
+      renderFetchError("Recommendations could not be read right now.", reload));
     return section;
   }
   if (!data.enabled || (cards.length === 0 && !canFind)) return section;
diff --git a/web/src/view.ts b/web/src/view.ts
index 7e66a9e3..b82f78cd 100644
--- a/web/src/view.ts
+++ b/web/src/view.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { renderFetchError } from "./controls";
 import { api, nav, SignInRequired } from "./api";
 import { type AutoRefreshOptions, mountAutoRefresh } from "./autorefresh";
 import { icon } from "./icons";
@@ -81,11 +82,11 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
   refresh: AutoRefreshOptions = {}) {
   // closedSeen is the count of closed rooms the last answer carried (X-Rooms-Closed), when it did.
   let closedSeen: number | undefined;
-  const fetchRooms = async (f: RoomFilters, say: (msg: string) => void = (m) => { app.textContent = m; }): Promise<RoomRow[] | undefined> => {
+  const fetchRooms = async (f: RoomFilters, say: (msg: string, retry: boolean) => void): Promise<RoomRow[] | undefined> => {
     try {
       const r = await api(roomsURL(f), {}, get);
       if (!r.ok) {
-        say(`The room list is unavailable (${r.status}). Retry.`);
+        say(`The room list is unavailable (${r.status}).`, true);
         return;
       }
       const rows = (await r.json()) as RoomRow[];
@@ -93,8 +94,8 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
       closedSeen = r.headers?.has("X-Rooms-Closed") && Number.isInteger(n) && n >= 0 ? n : undefined;
       return rows;
     } catch (e) {
-      say(e instanceof SignInRequired ? "signing in again…"
-        : `The room list is unavailable (reload to sign in again): ${e instanceof Error ? e.message : String(e)}`);
+      if (e instanceof SignInRequired) say("signing in again…", false);
+      else say(`The room list is unavailable (reload to sign in again): ${e instanceof Error ? e.message : String(e)}`, true);
     }
   };
   const params = typeof location !== "undefined" ? new URLSearchParams(location.search) : new URLSearchParams();
@@ -111,16 +112,8 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
 
   // Start the rooms fetch before mounting nav so /api/rooms and /api/install run in parallel while
   // the shell (header, primary nav, toolbar, filters, and loading skeleton) paints immediately.
-  const firstPromise = fetchRooms({ ...resolved, closedCount: !resolved.closed }, (m) => {
-    const p = document.createElement("p");
-    p.textContent = m;
-    app.replaceChildren(p);
-    if (m.startsWith("signing")) return;
-    const retry = document.createElement("button");
-    retry.type = "button";
-    retry.textContent = "Retry";
-    retry.onclick = () => void listRooms(app, get, filters, theme, refresh);
-    app.append(retry);
+  const firstPromise = fetchRooms({ ...resolved, closedCount: !resolved.closed }, (m, retry) => {
+    app.replaceChildren(retry ? renderFetchError(m, () => void listRooms(app, get, filters, theme, refresh)) : m);
   });
   // closedN is how many rooms the closed view holds for the page's repository filter: the default
   // list reads live Room objects, and the factory deletes a task's Room once it ends.
@@ -368,7 +361,8 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
     const repoNow = repo.value;
     const recount = !closed.input.checked && repoNow !== countFor;
     const rows = await fetchRooms({ mine: mine.input.checked, needsMe: needsMe.input.checked, following: following.input.checked,
-      repo: repoNow || undefined, closed: closed.input.checked, closedCount: recount, project }, (m) => { if (mark === seq) notice.textContent = m; });
+      repo: repoNow || undefined, closed: closed.input.checked, closedCount: recount, project },
+      (m, retry) => { if (mark === seq) notice.replaceChildren(retry ? renderFetchError(m, () => void refetch()) : m); });
     if (rows && mark === seq) {
       if (closed.input.checked) [closedN, countFor] = [rows.length, repoNow];
       else if (recount) [closedN, countFor] = [closedSeen ?? 0, repoNow];
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2267 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/approval-memory.ts web/src/controls.ts web/src/needs.ts web/src/policy-page.ts web/src/projects.ts web/src/room.ts web/src/settings.ts web/src/skill-recs.ts web/src/view.ts web/test/approval-memory.test.ts web/test/needs.test.ts web/test/projects.test.ts web/test/settings.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): offer Retry beside every read that failed"
```

- [ ] **Open PR 8:** run `task check`, push `fix/web-retry-reads`, and open it with the title `fix(web): offer Retry beside every read that failed`.

## PR 9: say what an act does, costs and answered

### Task 18: An act says it is on its way, and answers beside its button

**Requirement:** T18. Approve and Deny changed nothing on screen until the log answered, and a second press sent a second act. Plan, Answer, Start, New room, Fork and Promote to live now use `busy`. The routine editor's Save already did this by hand; its answer moves from the top of the page to the bar that holds the button.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/app.css`
- Modify: `web/src/busy.ts`
- Modify: `web/src/class-card.ts`
- Modify: `web/src/fork.ts`
- Modify: `web/src/needs.ts`
- Modify: `web/src/newtask.ts`
- Modify: `web/src/routine-editor.ts`
- Modify: `web/src/view.ts`
- Test: `web/test/class-card.test.ts`
- Test: `web/test/fork.test.ts`
- Test: `web/test/needs.test.ts`
- Test: `web/test/newtask.test.ts`
- Test: `web/test/routine-editor.test.ts`
- Test: `web/test/view.test.ts`

**Interfaces:**

- Consumes: `busy` (Task 12), `rejection` (`controls.ts`), `stallAfter` and `unansweredText` (`needs.ts`).
- Produces: `answers(ms: number)` in `busy.ts`: `wait(seq): Promise<Frame | undefined>` and `onAck(f)`, for an act sent over the socket.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/class-card.test.ts b/web/test/class-card.test.ts
index a4df79f5..5967d469 100644
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -391,8 +391,10 @@ describe("a class card", () => {
     const cx = { ...ctx(p), get };
     const b = classCard(p.report.classes[0], cx).querySelector<HTMLButtonElement>("button.primary")!;
     b.click();
-    await vi.waitFor(() => expect(cx.say.textContent).not.toBe(""));
-    expect(cx.say.textContent).toBe("Not eligible to promote: No rollback drill on this repository yet. " +
+    expect([b.textContent, b.getAttribute("aria-busy"), b.disabled]).toEqual(["Requesting\u2026", "true", true]);
+    const result = b.nextElementSibling!;
+    await vi.waitFor(() => expect(result.textContent).not.toBe(""));
+    expect(result.textContent).toBe("Not eligible to promote: No rollback drill on this repository yet. " +
       "Run `maku policy drill owner/name#PR` on a merged pull request, then merge the revert it opens.");
     expect(b.disabled).toBe(false);
   });
diff --git a/web/test/fork.test.ts b/web/test/fork.test.ts
index fee31afb..19d91826 100644
--- a/web/test/fork.test.ts
+++ b/web/test/fork.test.ts
@@ -2,6 +2,7 @@ import { afterEach, describe, expect, it, vi } from "vitest";
 import { nav } from "../src/api";
 import { ChatView } from "../src/chat";
 import type { RoomEvent } from "../src/conn";
+import { rejection } from "../src/controls";
 import { mountFork } from "../src/fork";
 import { RoomState } from "../src/room-state";
 import { cliSetup } from "../src/view";
@@ -48,6 +49,18 @@ describe("mountFork", () => {
     f.fork.onAck({ type: "ack", clientSeq: f.sent[0].clientSeq, seq: 4, result: { roomId: "abcdefgh" } });
     expect(go).toHaveBeenCalledWith("/r/abcdefgh");
   });
+  it("says it is forking, takes no second press, and says a refusal beside the button", async () => {
+    const f = setup();
+    f.fork.open(3);
+    const b = f.root.querySelector<HTMLButtonElement>('button[type="submit"]')!;
+    f.submit();
+    f.submit();
+    expect(f.sent).toHaveLength(1);
+    expect([b.textContent, b.getAttribute("aria-busy"), b.disabled]).toEqual(["Forking…", "true", true]);
+    f.fork.onAck({ type: "ack", clientSeq: f.sent[0].clientSeq, rejected: "rate_limited" });
+    await vi.waitFor(() => expect(b.textContent).toBe("fork"));
+    expect(f.root.querySelector(".fork-result")!.textContent).toBe(rejection("rate_limited", "fork"));
+  });
   it("shows a run's claim and links the fork instead of leaving the page", () => {
     const go = vi.spyOn(nav, "go").mockImplementation(() => {});
     const f = setup();
diff --git a/web/test/needs.test.ts b/web/test/needs.test.ts
index c811db1d..239354fc 100644
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -49,6 +49,34 @@ describe("the needs-you panel", () => {
     expect(root.querySelector("#approval-01M4A")).toBeNull();
     expect(needs.count()).toBe(0);
   });
+  it("says Approving… and takes no second press until the broker answers, then says what it answered", async () => {
+    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [approval] }, 20);
+    const { root, needs, sent } = mount(state); needs.refresh();
+    const btn = (act: string) => root.querySelector<HTMLButtonElement>(`button[data-act="${act}"]`)!;
+    btn("approve").click();
+    expect([btn("approve").textContent, btn("approve").getAttribute("aria-busy"), btn("approve").disabled, btn("deny").disabled])
+      .toEqual(["Approving…", "true", true, true]);
+    btn("approve").click();
+    expect(sent).toHaveLength(1);
+    needs.onAck({ type: "ack", clientSeq: sent[0].clientSeq as number, rejected: "four_eyes" });
+    await vi.waitFor(() => expect(btn("approve").textContent).toBe("Approve"));
+    expect(root.querySelector(".approval-status")!.textContent).toBe(rejection("four_eyes", "decide"));
+    btn("deny").click();
+    expect(btn("deny").textContent).toBe("Denying…");
+    needs.onAck({ type: "ack", clientSeq: sent[1].clientSeq as number, seq: 22 });
+    await vi.waitFor(() => expect(root.querySelector(".approval-status")!.textContent).toBe("✓ Denied by you."));
+    expect(btn("approve")).toBeNull();
+  });
+  it("names the act a need's card is sending on the button that was pressed", () => {
+    const { root, needs, sent } = mount(new RoomState());
+    needs.setSummary(sum([{ kind: "recovery", id: "stuck", what: "retry the task", url: "u" }]));
+    const retry = () => root.querySelector<HTMLButtonElement>('[data-act="need-retry"]')!;
+    retry().click();
+    retry().click();
+    expect([retry().textContent, retry().getAttribute("aria-busy")]).toEqual(["Sending…", "true"]);
+    needs.onAck({ type: "ack", clientSeq: sent[0].clientSeq as number, rejected: "conflict" });
+    expect([retry().textContent, retry().getAttribute("aria-busy")]).toEqual(["Retry", null]);
+  });
   it("lists a merge and a hold from the summary, and is empty when nothing needs you", () => {
     const { root, needs } = mount();
     needs.setSummary(sum([{ kind: "merge", id: "77", what: "a maintainer with admin merges PR #77", url: "https://github.com/o/r/pull/77" },
diff --git a/web/test/newtask.test.ts b/web/test/newtask.test.ts
index 09e4bc57..2e394b78 100644
--- a/web/test/newtask.test.ts
+++ b/web/test/newtask.test.ts
@@ -11,6 +11,26 @@ function jsonResp(body: unknown, status = 200): Response {
 }
 
 describe("newTaskForm", () => {
+  it("says what each press is doing, and puts a refused start beside Start", async () => {
+    let answer!: (r: Response) => void;
+    const get = vi.fn(() => new Promise<Response>((r) => { answer = r; }));
+    const root = newTaskForm(get as unknown as typeof fetch);
+    root.querySelector("textarea")!.value = "Fix the link";
+    const plan = root.querySelector<HTMLButtonElement>('[data-act="plan-task"]')!;
+    root.querySelector("form")!.requestSubmit();
+    expect([plan.textContent, plan.getAttribute("aria-busy"), plan.disabled]).toEqual(["Planning…", "true", true]);
+    const step = async (r: Response) => { const n = get.mock.calls.length; answer(r); await vi.waitFor(() => expect(get.mock.calls.length).toBeGreaterThan(n)); };
+    await step(jsonResp({ id: "h1", ready: true, workflow: "standard", repository: "o/r" }));
+    await step(jsonResp({ id: "h1", hash: "x", canStart: true, linked: true, repository: "o/r", title: "t", body: "b" }));
+    answer(jsonResp({ enabled: false, lessons: [] }));
+    const start = await vi.waitFor(() => { const b = root.querySelector<HTMLButtonElement>('[data-act="start-task"]'); expect(b).not.toBeNull(); return b!; });
+    await vi.waitFor(() => expect(plan.textContent).toBe("Plan"));
+    start.click();
+    expect([start.textContent, start.disabled]).toEqual(["Starting…", true]);
+    answer(jsonResp({ message: "The daily budget is spent." }, 409));
+    await vi.waitFor(() => expect(start.textContent).toBe("Start"));
+    expect(start.nextElementSibling!.textContent).toBe("The daily budget is spent.");
+  });
   it("the new task form shows the card before it files", async () => {
     const calls: { url: string; body: Record<string, unknown> }[] = [];
     const hash1 = "sha256:" + "a".repeat(64);
diff --git a/web/test/routine-editor.test.ts b/web/test/routine-editor.test.ts
index e6149a63..fffe6fe2 100644
--- a/web/test/routine-editor.test.ts
+++ b/web/test/routine-editor.test.ts
@@ -355,6 +355,8 @@ describe("routine editor (/routines/<owner>/<name>/<routine>/edit)", () => {
     const putCall = calls.find((c) => c.method === "PUT");
     expect(putCall?.path).toBe("/api/routines/Smana/cloud-native-ref/dead-links");
     expect(saveApp.querySelector(".routine-notice")?.textContent).toContain("Saved");
+    // The answer is in the bar that holds Save, not at the top of a long page.
+    expect(saveBtn.closest(".routine-editor-actions")!.contains(saveApp.querySelector(".routine-notice"))).toBe(true);
 
     putRoutes.putResp = new Response(JSON.stringify({ error: "defined_twice" }), { status: 409 });
     saveBtn.click();
diff --git a/web/test/view.test.ts b/web/test/view.test.ts
index 23c2ccab..ec9f7709 100644
--- a/web/test/view.test.ts
+++ b/web/test/view.test.ts
@@ -557,6 +557,22 @@ describe("the More menu's place", () => {
 describe("newRoomForm", () => {
   afterEach(() => vi.restoreAllMocks());
 
+  it("says Creating… and takes no second press until the broker answers", async () => {
+    let answer!: (r: Response) => void;
+    const get = vi.fn(() => new Promise<Response>((r) => { answer = r; }));
+    const form = newRoomForm(get as unknown as typeof fetch);
+    (form.elements.namedItem("dataClass") as HTMLSelectElement).value = "internal";
+    (form.elements.namedItem("repository") as HTMLInputElement).value = "o/r";
+    const b = form.querySelector<HTMLButtonElement>('button[type="submit"]')!;
+    form.dispatchEvent(new Event("submit", { cancelable: true }));
+    form.dispatchEvent(new Event("submit", { cancelable: true }));
+    expect(get).toHaveBeenCalledTimes(1);
+    expect([b.textContent, b.getAttribute("aria-busy")]).toEqual(["Creating…", "true"]);
+    answer(new Response("", { status: 503 }));
+    await vi.waitFor(() => expect(b.textContent).toBe("New room"));
+    expect(form.querySelector(".notice")!.textContent).toContain("cannot be created right now");
+  });
+
   // R11: the data class is fixed for the room's life and governs its runs, so the
   // human chooses it: no default, least of all public.
   it("sends nothing until a data class is chosen", async () => {
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/class-card.test.ts test/fork.test.ts test/needs.test.ts test/newtask.test.ts test/routine-editor.test.ts test/view.test.ts)
```

Expected:

```text
FAIL test/class-card.test.ts > a class card > says a factory refusal's blockers, each with its next step, when Promote to live is refused
FAIL test/fork.test.ts > mountFork > says it is forking, takes no second press, and says a refusal beside the button
FAIL test/needs.test.ts > the needs-you panel > says Approving… and takes no second press until the broker answers, then says what it answered
FAIL test/needs.test.ts > the needs-you panel > names the act a need's card is sending on the button that was pressed
FAIL test/newtask.test.ts > newTaskForm > says what each press is doing, and puts a refused start beside Start
FAIL test/routine-editor.test.ts > routine editor (/routines/<owner>/<name>/<routine>/edit) > hides Save to cluster when uiWrite is false and calls PUT when uiWrite is true for writable non-gitops routines
… and 1 more
AssertionError: expected [ 'Requesting…', null, true ] to deeply equal [ 'Requesting…', 'true', true ]
AssertionError: expected [ { type: 'act', …(3) }, …(1) ] to have a length of 1 but got 2
AssertionError: expected [ 'Approve', null, false, false ] to deeply equal [ 'Approving…', 'true', true, true ]
Tests 7 failed | 214 passed (221)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index f24d2c86..5eb09124 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -345,6 +345,9 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
 ### Inputs / Fields
 - **Style:** card fill, 1 px `--input` edge (3:1), 6 px radius, placeholder in muted ink.
 - **Focus:** the ring below.
+- **An act on its way:** `busy` (`busy.ts`): the pressed button is disabled and `aria-busy`, and its
+  label says what it does ("Planning…", "Approving…"). The answer, good or bad, is one line with
+  `role="status"` beside that button, never only at the top of the page.
 - **A read that failed:** `renderFetchError` (`controls.ts`): why, in the place of what could not be
   read, beside a **Retry** button that reads it again. The text never tells the reader to retry
   without that button, and a row that names something keeps its link.
diff --git a/web/src/app.css b/web/src/app.css
index 94d3f7c1..40c0caa2 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2340,6 +2340,8 @@ a.mode-badge:hover { text-decoration: underline; }
   margin: 0 -16px; padding: 12px 16px calc(12px + env(safe-area-inset-bottom));
   background: var(--surface-raised); border-top: 1px solid var(--border); box-shadow: var(--shadow-dock);
 }
+.routine-editor-actions-sticky .routine-notice { flex: 1 0 100%; margin: 0; }
+.routine-editor-actions-sticky .routine-notice:empty { display: none; }
 .routine-mono { font-family: var(--font-mono); font-size: var(--text-small); font-variant-numeric: tabular-nums; }
 .routine-preview-output { display: grid; gap: 10px; }
 .preview-prompt-error { margin: 0; font-size: var(--text-small); color: var(--destructive-text); }
diff --git a/web/src/busy.ts b/web/src/busy.ts
index 2cf893b5..733023fb 100644
--- a/web/src/busy.ts
+++ b/web/src/busy.ts
@@ -2,6 +2,8 @@
 
 // A press that waits for an answer: the button says what it is doing and takes no second press.
 
+import type { Frame } from "./conn";
+
 // busy disables b, marks it aria-busy and shows label until fn settles, then puts back what b was
 // before, whatever fn did. fn's result, or its error, is the caller's to report beside the control.
 export async function busy<T>(b: HTMLButtonElement, label: string, fn: () => Promise<T>): Promise<T> {
@@ -19,3 +21,17 @@ export async function busy<T>(b: HTMLButtonElement, label: string, fn: () => Pro
     if (was.focused && b.isConnected && (document.activeElement === document.body || !document.activeElement)) b.focus();
   }
 }
+
+// answers turns the room's acks into promises, for a press that sends a frame rather than a request:
+// wait(seq) settles with that act's ack, or undefined when none came within ms.
+export function answers(ms: number) {
+  const waiting = new Map<number, (f?: Frame) => void>();
+  return {
+    wait: (seq: number) => new Promise<Frame | undefined>((done) => {
+      const timer = setTimeout(() => settle(), ms);
+      const settle = (f?: Frame) => { clearTimeout(timer); waiting.delete(seq); done(f); };
+      waiting.set(seq, settle);
+    }),
+    onAck(f: Frame): void { if (f.clientSeq) waiting.get(f.clientSeq)?.(f); },
+  };
+}
diff --git a/web/src/class-card.ts b/web/src/class-card.ts
index 0252c84a..630e071a 100644
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -6,6 +6,7 @@
 // Runtime values come from settings-api.ts; settings.ts is imported for its types only, as it
 // imports this module.
 
+import { busy } from "./busy";
 import { bindingAnchor } from "./binding-editor";
 import { modeMeaning } from "./policy-describe";
 import { patternDetails } from "./policy-words";
@@ -320,22 +321,23 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
     else if (c.proposal && ctx.page.you.maintainer && eligible) {
       const b = el("button", "Promote to live", "primary");
       b.type = "button";
+      const result = el("span", "", "class-result");
+      result.setAttribute("role", "status");
       b.onclick = async () => {
-        b.disabled = true;
-        b.textContent = "Requesting\u2026";
+        result.textContent = "";
         try {
-          const out = (await post("/api/policy/promotions", { repository: r.repository, class: c.class, ...(exc && !e.eligible ? { exceptionId: exc.id } : {}) }, ctx.get)) as { promotion: Promotion; proposal: Proposal; command?: string };
+          const out = (await busy(b, "Requesting\u2026", () => post("/api/policy/promotions", { repository: r.repository, class: c.class, ...(exc && !e.eligible ? { exceptionId: exc.id } : {}) }, ctx.get))) as { promotion: Promotion; proposal: Proposal; command?: string };
+          b.remove(); // the broker refuses a second request while this one is open
+          result.textContent = "Requested. The next step is at the top of this page.";
           if (out.promotion.pullRequestURL) showPromotionPR(ctx.main, out.promotion.pullRequestURL);
           // A demoted class's file already says live: only maku's pull request lifts it, so it is
           // held whatever the authority reads.
           else showProposal(ctx.main, out.proposal, out.command, policyState(r) === "repository" || c.reason === "relaxed");
         } catch (err) {
-          ctx.say.textContent = explainRefusal(err, e);
-          b.disabled = false;
-          b.textContent = "Promote to live";
+          result.textContent = explainRefusal(err, e);
         }
       };
-      act.append(b);
+      act.append(b, result);
     } else if (c.proposal && ctx.page.you.maintainer && !eligible) {
       // The button stays, disabled: the lines above say why and what to do next.
       const off = el("button", "Promote to live", "primary");
diff --git a/web/src/fork.ts b/web/src/fork.ts
index 9c84bb2c..a42418df 100644
--- a/web/src/fork.ts
+++ b/web/src/fork.ts
@@ -6,9 +6,11 @@
 // so the panel is mounted for every viewer, watchers included.
 
 import { nav } from "./api";
+import { answers, busy } from "./busy";
 import type { Frame } from "./conn";
 import { act, claimText, el, named, rejection, runRoles, select, type Sender } from "./controls";
 import type { RoomState } from "./room-state";
+import { notSentText, stallAfter, unansweredText } from "./needs";
 import { roomId } from "./view";
 
 export function mountFork(root: HTMLElement, conn: Sender, state: RoomState) {
@@ -24,12 +26,16 @@ export function mountFork(root: HTMLElement, conn: Sender, state: RoomState) {
   const cancel = el("button", { type: "button", textContent: "cancel" });
   cancel.onclick = () => { root.hidden = true; };
   const form = el("form");
-  form.append(title, note, role, prUrl, egress, el("button", { type: "submit", textContent: "fork" }), cancel);
+  const submit = el("button", { type: "submit", textContent: "fork" });
+  form.append(title, note, role, prUrl, egress, submit, cancel);
   const out = el("div", { className: "fork-result" });
+  out.setAttribute("role", "status");
+  const acks = answers(stallAfter);
   root.replaceChildren(form, out);
 
   form.onsubmit = (e) => {
     e.preventDefault();
+    if (submit.disabled) return;
     const action: Record<string, unknown> = { kind: "fork", seq: at };
     if (note.value.trim()) action.note = note.value.trim();
     if (role.value) {
@@ -39,6 +45,12 @@ export function mountFork(root: HTMLElement, conn: Sender, state: RoomState) {
       if (profiles.length) action.egressProfiles = profiles;
     }
     sent = act(conn, state, action);
+    out.replaceChildren();
+    if (!sent) { out.textContent = notSentText; return; }
+    void busy(submit, "Forking…", () => acks.wait(sent)).then((f) => {
+      if (f?.rejected) out.textContent = rejection(f.rejected, "fork");
+      else if (!f) out.textContent = unansweredText;
+    });
   };
 
   return {
@@ -53,9 +65,10 @@ export function mountFork(root: HTMLElement, conn: Sender, state: RoomState) {
     // more to show opens the new room; one with a claim to apply or a run that
     // failed stays here, with a link to it.
     onAck(f: Frame) {
+      acks.onAck(f);
       if (!sent || f.clientSeq !== sent) return;
       sent = 0;
-      if (f.rejected) return; // the page's notice says why
+      if (f.rejected) return; // said beside the button
       const r = (f.result ?? {}) as { roomId?: unknown; run?: unknown; runError?: unknown };
       if (typeof r.roomId !== "string" || !roomId.test(r.roomId)) {
         out.replaceChildren(el("p", { textContent: "The broker answered an unexpected room id." }));
diff --git a/web/src/needs.ts b/web/src/needs.ts
index 4c61f222..33da9a16 100644
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -13,6 +13,7 @@ import { nav, startGitHubApprove, type NeedItem, type NeedsPage } from "./api";
 import { decideStatus, deadlineText, expiredAt, expiredText, ruleFor } from "./approval-help";
 import { focusRow } from "./chat";
 import type { Frame, Snapshot } from "./conn";
+import { answers, busy } from "./busy";
 import { act, approvalAnchor, approvalCard, button, confirmButton, el, keyed, named, rejection, renderFetchError, type Sender } from "./controls";
 import type { RoomState } from "./room-state";
 import { inlineCode, needsItems, type ProposedPlan, type Summary } from "./summary";
@@ -62,6 +63,20 @@ export function applyAct(li: HTMLElement, st: ActState | undefined): void {
   li.dataset.ack = phase;
   if (!phase) delete li.dataset.ack;
   for (const c of bar.querySelectorAll<HTMLButtonElement | HTMLInputElement>("button, input")) c.disabled = phase === "sending";
+  // The pressed button says it is sending; a refusal gives its own word back.
+  const pressed = bar.querySelector<HTMLButtonElement>("button[data-pressed]");
+  if (pressed) {
+    if (phase === "sending") {
+      pressed.dataset.label ??= pressed.textContent ?? "";
+      pressed.textContent = "Sending…";
+      pressed.setAttribute("aria-busy", "true");
+    } else {
+      pressed.textContent = pressed.dataset.label ?? pressed.textContent;
+      pressed.removeAttribute("aria-busy");
+      delete pressed.dataset.label;
+      delete pressed.dataset.pressed;
+    }
+  }
   bar.toggleAttribute("aria-busy", phase === "sending");
   const done = phase === "accepted" || phase === "stalled";
   bar.hidden = done;
@@ -329,6 +344,16 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
     bar.append(url ? outLink(label, url) : where(cap(label)));
     if (url && isHttps(url)) bar.append(where(githubLine(n)));
   }
+  // Which button an act came from, for its label while it waits: the last pressed, or the field's own.
+  const press = (b: Element | null | undefined) => {
+    bar.querySelector("[data-pressed]")?.removeAttribute("data-pressed");
+    b?.setAttribute("data-pressed", "");
+  };
+  bar.addEventListener("click", (e) => press((e.target as Element).closest("button")), true);
+  bar.addEventListener("keydown", (e) => {
+    const field = (e.target as Element).closest("input");
+    if (e.key === "Enter" && field) press(field.name === "planNote" ? bar.querySelector('[data-act="need-plan-revise"]') : bar.querySelector("button.primary"));
+  }, true);
   li.append(bar, status);
   return li;
 }
@@ -458,6 +483,7 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
   let summarisedItems: NeedItem[] = [];
   const cards = new Map<string, HTMLLIElement>();
 
+  const decided = answers(stallAfter);
   const card = (a: Approval, st: { can: boolean; text: string }) => {
     const li = approvalCard(a, "li");
     li.id = approvalAnchor(a.approvalId);
@@ -475,6 +501,7 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
     const late = expiredAt(a.expiresAt);
     const status = el("p", { className: "approval-status", textContent: st.text });
     status.dataset.can = String(st.can);
+    status.setAttribute("role", "status");
     const details = el("details", { className: "approval-details" });
     // What each answer does folds too: the card leads with what, why, by when and who may.
     details.append(el("summary", { textContent: "details" }), outcomes, ...Array.from(li.children));
@@ -493,14 +520,26 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
     if (late) { expire(li, late); return li; }
     if (!st.can) return li;
     const reason = named(el("input", { name: "decisionReason", maxLength: 1024, placeholder: "reason (optional)" }), "reason for the decision (optional)");
-    const send = (decision: string) => () => {
+    const send = (b: () => HTMLButtonElement, decision: string) => () => {
       const action: Record<string, unknown> = { kind: "decide", approvalId: a.approvalId, decision };
       if (reason.value.trim()) action.reason = reason.value.trim();
-      act(conn, state, action);
+      const seq = act(conn, state, action);
+      const pressed = b();
+      if (!seq) { status.textContent = notSentText; return; }
+      const other = pressed === approve ? deny : approve;
+      other.disabled = reason.disabled = true;
+      // An accepted decision takes the card away once the room records it; anything else is said here.
+      void busy(pressed, decision === "approved" ? "Approving…" : "Denying…", () => decided.wait(seq)).then((f) => {
+        other.disabled = reason.disabled = false;
+        if (li.dataset.state === "expired") return;
+        status.textContent = f?.rejected ? rejection(f.rejected, "decide")
+          : f ? (decision === "approved" ? "✓ Approved by you." : "✓ Denied by you.") : unansweredText;
+        if (f && !f.rejected) bar.remove();
+      });
     };
-    const approve = button("Approve", "approve", send("approved"));
+    const approve = button("Approve", "approve", send(() => approve, "approved"));
     approve.classList.add("primary");
-    const deny = button("Deny", "deny", send("denied"));
+    const deny = button("Deny", "deny", send(() => deny, "denied"));
     deny.classList.add("deny");
     // Each button names what it decides: "approve" alone repeats on every card.
     for (const e of [reason, approve, deny]) e.setAttribute("aria-describedby", command.id);
@@ -633,6 +672,7 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
     // onAck answers a card's act: accepted, its status replaces the buttons (and the stall clock
     // restarts); refused, the reason shows and the buttons come back.
     onAck(f: Frame): void {
+      decided.onAck(f);
       for (const [kind, st] of acts) {
         if (!f.clientSeq || st.seq !== f.clientSeq || st.phase !== "sending") continue;
         clearTimeout(st.timer);
diff --git a/web/src/newtask.ts b/web/src/newtask.ts
index 8312fed8..7912a7a9 100644
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -7,6 +7,7 @@
 // Start button. Every string from the broker enters the DOM as text (T10).
 
 import { api, SignInRequired } from "./api";
+import { busy as waiting } from "./busy";
 import { button, el, labelled, named } from "./controls";
 import { fetchLessons } from "./lessons-api";
 import { uniqueRepositories } from "./repository";
@@ -339,7 +340,9 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
     planBtn.disabled = on;
   };
 
-  const showNotice = (msg: string) => {
+  // showNotice says msg beside the control it is about: the form, or the button pressed in the plan.
+  const showNotice = (msg: string, near: HTMLElement = form) => {
+    (root.contains(near) ? near : form).after(notice); // an answer replaces the plan it was pressed in
     notice.textContent = msg;
   };
 
@@ -382,12 +385,12 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
     const answerBtn = button("Answer", "answer-handoff", () => {
       const val = answerInput.value.trim();
       if (!val || busy) return;
-      void continueHandoff({ id: h.id, answer: val });
+      void waiting(answerBtn, "Answering…", () => continueHandoff({ id: h.id, answer: val }, row));
     });
     answerBtn.classList.add("primary");
     const acceptBtn = button("Accept recommendation", "accept-rest", () => {
       if (busy) return;
-      void continueHandoff({ id: h.id, acceptRest: true });
+      void waiting(acceptBtn, "Answering…", () => continueHandoff({ id: h.id, acceptRest: true }, row));
     });
     const row = el("div", { className: "new-task-q-actions" });
     row.append(answerInput, answerBtn, acceptBtn);
@@ -495,7 +498,8 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
       const startLabel = multiSlices ? `Start all ${multiSlices.length}` : "Start";
       const startBtn = button(startLabel, "start-task", () => {
         if (busy || !currentChecked) return;
-        void startHandoff(currentChecked.id, currentChecked.hash);
+        const { id, hash } = currentChecked;
+        void waiting(startBtn, "Starting…", () => startHandoff(id, hash, startBtn));
       });
       startBtn.classList.add("primary");
       actions.append(startBtn);
@@ -543,7 +547,7 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
     }
   };
 
-  const continueHandoff = async (payload: Record<string, unknown>) => {
+  const continueHandoff = async (payload: Record<string, unknown>, near?: HTMLElement) => {
     setBusy(true);
     showNotice("");
     try {
@@ -558,7 +562,7 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
           renderNotLinked();
           return;
         }
-        showNotice(ref.message || `Could not plan the task (${r.status}).`);
+        showNotice(ref.message || `Could not plan the task (${r.status}).`, near);
         return;
       }
       const h = (await r.json()) as HandoffCreateResponse;
@@ -570,14 +574,14 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
       await checkHandoff(h.id);
     } catch (err) {
       if (!(err instanceof SignInRequired)) {
-        showNotice(`Could not plan the task: ${err instanceof Error ? err.message : String(err)}`);
+        showNotice(`Could not plan the task: ${err instanceof Error ? err.message : String(err)}`, near);
       }
     } finally {
       setBusy(false);
     }
   };
 
-  const startHandoff = async (id: string, hash: string) => {
+  const startHandoff = async (id: string, hash: string, near?: HTMLElement) => {
     setBusy(true);
     showNotice("");
     try {
@@ -594,7 +598,7 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
           renderNotLinked();
           return;
         }
-        showNotice(ref.message || `Could not start the task (${r.status}).`);
+        showNotice(ref.message || `Could not start the task (${r.status}).`, near);
         return;
       }
       const started = (await r.json()) as HandoffStartResponse;
@@ -636,7 +640,7 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
       showWithoutLessons = false;
     } catch (err) {
       if (!(err instanceof SignInRequired)) {
-        showNotice(`Could not start the task: ${err instanceof Error ? err.message : String(err)}`);
+        showNotice(`Could not start the task: ${err instanceof Error ? err.message : String(err)}`, near);
       }
     } finally {
       setBusy(false);
@@ -658,7 +662,7 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
     currentChecked = undefined;
     withoutLessons = false;
     showWithoutLessons = false;
-    void continueHandoff(payload);
+    void waiting(planBtn, "Planning…", () => continueHandoff(payload));
   };
 
   // Expose the active handoff id for debugging if needed.
diff --git a/web/src/routine-editor.ts b/web/src/routine-editor.ts
index e424f875..fe4e623e 100644
--- a/web/src/routine-editor.ts
+++ b/web/src/routine-editor.ts
@@ -1129,6 +1129,7 @@ export async function mountRoutineEditor(
       };
     }
 
+    actionsBar.append(notice); // beside the buttons it answers, not at the top of a long page
     editor.append(actionsBar);
     if (uiWrite && definedIn === "gitops") {
       editor.append(
diff --git a/web/src/view.ts b/web/src/view.ts
index b82f78cd..26f315fd 100644
--- a/web/src/view.ts
+++ b/web/src/view.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { busy } from "./busy";
 import { renderFetchError } from "./controls";
 import { api, nav, SignInRequired } from "./api";
 import { type AutoRefreshOptions, mountAutoRefresh } from "./autorefresh";
@@ -723,6 +724,7 @@ export function newRoomForm(get: typeof fetch = fetch): HTMLFormElement {
   form.append(lead, dataClass, repository, submit, notice, hint);
   form.onsubmit = async (e) => {
     e.preventDefault();
+    if (submit.disabled) return;
     if (!dataClass.value) { // required stops a click; this stops any other submit
       notice.textContent = "Choose a data class first.";
       return;
@@ -734,7 +736,7 @@ export function newRoomForm(get: typeof fetch = fetch): HTMLFormElement {
     const body = { dataClass: dataClass.value, repository: repository.value.trim() };
     notice.textContent = "";
     try {
-      const r = await api("/api/rooms", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }, get);
+      const r = await busy(submit, "Creating…", () => api("/api/rooms", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }, get));
       if (r.status !== 201) {
         notice.textContent = createErrors[r.status] ?? `The room was not created: ${r.status}`;
         return;
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2272 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/app.css web/src/busy.ts web/src/class-card.ts web/src/fork.ts web/src/needs.ts web/src/newtask.ts web/src/routine-editor.ts web/src/view.ts web/test/class-card.test.ts web/test/fork.test.ts web/test/needs.test.ts web/test/newtask.test.ts web/test/routine-editor.test.ts web/test/view.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): say an act is on its way, and its answer beside the button"
```

### Task 19: A recommended skill says what it costs first

**Requirement:** T19. "Draft it" started a paid task on one press. The first press now checks the draft, which files nothing. The check's own plan carries the ceiling. One confirmation starts the task.

**Files:**

- Modify: `web/src/app.css`
- Modify: `web/src/skill-recs.ts`
- Test: `web/test/skill-recs.test.ts`

**Interfaces:**

- Consumes: `busy` (Task 12); `plan.budget.ceilingUSD` in the answer of `POST /api/handoffs/{id}/check`.
- Produces: `checkDraft(repo, draft, get?): Promise<CheckedDraft>` replaces `fileDraft`; `CheckedDraft` is `{ ceilingUSD: number; start(): Promise<{ issue: number; url: string }> }`.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/skill-recs.test.ts b/web/test/skill-recs.test.ts
index bd473d55..fb301c5c 100644
--- a/web/test/skill-recs.test.ts
+++ b/web/test/skill-recs.test.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { describe, expect, it, vi } from "vitest";
-import { fileDraft, DraftOnGitHub, renderRecommended, withoutEvidence } from "../src/skill-recs";
+import { checkDraft, DraftOnGitHub, renderRecommended, withoutEvidence } from "../src/skill-recs";
 import { fetchRecommendations } from "../src/skills-api";
 
 function jsonResp(body: unknown, status = 200): Response {
@@ -20,14 +20,14 @@ const card = (over: Record<string, unknown> = {}) => ({
 const flush = () => new Promise((r) => setTimeout(r, 0));
 
 describe("Recommended section", () => {
-  it("shows each card's suggestion and evidence as text, with Draft it, Copy prompt and Dismiss for a maintainer", () => {
+  it("shows each card's suggestion and evidence as text, with Start a task, Copy prompt and Dismiss for a maintainer", () => {
     const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: true },
       cards: [card({ suggestion: "<img src=x onerror=alert(1)>" })] }, vi.fn() as unknown as typeof fetch, () => {}, () => {});
     expect(host.querySelector("h2")?.textContent).toBe("Recommended");
     expect(host.querySelector("img")).toBeNull();
     expect(host.querySelector(".rec-card p")?.textContent).toContain("<img");
     const acts = [...host.querySelectorAll("button")].map((b) => b.textContent);
-    expect(acts).toEqual(expect.arrayContaining(["Draft it", "Copy prompt", "Dismiss", "Find more"]));
+    expect(acts).toEqual(expect.arrayContaining(["Start a task to write it", "Copy prompt", "Dismiss", "Find more"]));
     expect(host.querySelectorAll(".rec-evidence a")).toHaveLength(2);
   });
 
@@ -116,7 +116,7 @@ describe("Recommended section", () => {
     expect(notes.at(-1)).toContain("did not answer in time");
   });
 
-  it("under local sign-in, Draft it offers GitHub's pre-filled issue form", async () => {
+  it("under local sign-in, Start a task offers GitHub's pre-filled issue form", async () => {
     const get = vi.fn(async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true })
       : jsonResp({ canStart: false, canStartWhy: "access_unwired" }));
     const open = vi.spyOn(window, "open").mockImplementation(() => null);
@@ -132,7 +132,7 @@ describe("Recommended section", () => {
   });
 });
 
-describe("fileDraft", () => {
+describe("checkDraft", () => {
   it("files through the hand-off: create, check, start", async () => {
     const calls: string[] = [];
     const get = vi.fn(async (url: string) => {
@@ -141,21 +141,22 @@ describe("fileDraft", () => {
       if (url === "/api/handoffs/h1/check") return jsonResp({ canStart: true, hash: "abc" });
       return jsonResp({ issue: 42, url: "https://github.com/Smana/maku/issues/42" });
     });
-    const out = await fileDraft("Smana/maku", { title: "t", body: "skill: generate x" }, get as unknown as typeof fetch);
-    expect(out.issue).toBe(42);
+    const checked = await checkDraft("Smana/maku", { title: "t", body: "skill: generate x" }, get as unknown as typeof fetch);
+    expect(calls).toHaveLength(2); // nothing is filed by the check
+    expect((await checked.start()).issue).toBe(42);
     expect(calls).toEqual(["/api/handoffs", "/api/handoffs/h1/check", "/api/handoffs/h1/start"]);
   });
 
   it("falls back to GitHub's pre-filled form under local sign-in", async () => {
     const get = vi.fn(async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true })
       : jsonResp({ canStart: false, canStartWhy: "not_linked" }));
-    await expect(fileDraft("Smana/maku", { title: "t", body: "skill: generate x" }, get as unknown as typeof fetch))
+    await expect(checkDraft("Smana/maku", { title: "t", body: "skill: generate x" }, get as unknown as typeof fetch))
       .rejects.toBeInstanceOf(DraftOnGitHub);
   });
 
   it("falls back when the create itself refuses not_linked", async () => {
     const get = vi.fn(async () => jsonResp({ error: "not_linked", message: "link" }, 403));
-    await expect(fileDraft("Smana/maku", { title: "t", body: "x" }, get as unknown as typeof fetch)).rejects.toBeInstanceOf(DraftOnGitHub);
+    await expect(checkDraft("Smana/maku", { title: "t", body: "x" }, get as unknown as typeof fetch)).rejects.toBeInstanceOf(DraftOnGitHub);
   });
 });
 
@@ -180,7 +181,7 @@ describe("fix round 1", () => {
   it("opens the GitHub form for a writer the hand-off refuses as not_maintainer", async () => {
     const get = vi.fn(async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true })
       : jsonResp({ canStart: false, canStartWhy: "not_maintainer" }));
-    await expect(fileDraft("Smana/maku", draft, get as unknown as typeof fetch)).rejects.toBeInstanceOf(DraftOnGitHub);
+    await expect(checkDraft("Smana/maku", draft, get as unknown as typeof fetch)).rejects.toBeInstanceOf(DraftOnGitHub);
   });
 
   it("opens the GitHub form when start refuses not_linked", async () => {
@@ -189,12 +190,12 @@ describe("fix round 1", () => {
       if (url === "/api/handoffs/h1/check") return jsonResp({ canStart: true, hash: "abc" });
       return jsonResp({ error: "not_linked", message: "link" }, 403);
     });
-    await expect(fileDraft("Smana/maku", draft, get as unknown as typeof fetch)).rejects.toBeInstanceOf(DraftOnGitHub);
+    await expect(checkDraft("Smana/maku", draft, get as unknown as typeof fetch).then((c) => c.start())).rejects.toBeInstanceOf(DraftOnGitHub);
   });
 
   it("builds no GitHub link for a repository that is not owner/name", async () => {
     const get = vi.fn(async () => jsonResp({ error: "not_linked", message: "Link your account." }, 403));
-    const err = await fileDraft("evil/../x?y", draft, get as unknown as typeof fetch).catch((e: unknown) => e);
+    const err = await checkDraft("evil/../x?y", draft, get as unknown as typeof fetch).catch((e: unknown) => e);
     expect(err).not.toBeInstanceOf(DraftOnGitHub);
     expect((err as Error).message).toBe("Link your account.");
   });
@@ -211,11 +212,34 @@ describe("fix round 1", () => {
       cards: [card()] }, get as unknown as typeof fetch, (m) => notes.push(m), reload);
     const b = host.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!;
     b.click();
+    (await vi.waitFor(() => { const go = host.querySelector<HTMLButtonElement>('button[data-act="rec-start"]'); expect(go).not.toBeNull(); return go!; })).click();
     await vi.waitFor(() => expect(reload).toHaveBeenCalled());
     expect(b.hasAttribute("aria-busy")).toBe(false);
     expect(notes.at(-1)).toContain("Filed issue #42");
   });
 
+  it.each([
+    ["the plan's ceiling", { budget: { ceilingUSD: 5.1 } }, "It costs up to $5.10."],
+    ["that the plan gives none", { budget: {} }, "The plan gives no cost ceiling."],
+  ])("asks once before it starts a task, and says %s", async (_, plan, cost) => {
+    const calls: string[] = [];
+    const get = vi.fn(async (url: string) => {
+      calls.push(url);
+      return url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true }) : jsonResp({ canStart: true, hash: "abc", plan });
+    });
+    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
+      cards: [card()] }, get as unknown as typeof fetch, () => {}, () => {});
+    const btn = (act: string) => host.querySelector<HTMLButtonElement>(`button[data-act="${act}"]`);
+    btn("rec-draft")!.click();
+    expect([btn("rec-draft")!.textContent, btn("rec-draft")!.getAttribute("aria-busy")]).toEqual(["Checking…", "true"]);
+    await vi.waitFor(() => expect(btn("rec-start")).not.toBeNull());
+    expect(host.querySelector(`#${btn("rec-start")!.getAttribute("aria-describedby")}`)!.textContent).toBe(
+      `Files an issue on Smana/maku and starts a task that writes the skill and opens a pull request. ${cost}`);
+    btn("rec-start-cancel")!.click();
+    expect([btn("rec-start"), btn("rec-draft")!.hidden]).toEqual([null, false]);
+    expect(calls).toEqual(["/api/handoffs", "/api/handoffs/h1/check"]); // no start: nothing was filed
+  });
+
   it("reads a network failure as unavailable and says so", async () => {
     const get = vi.fn(async () => { throw new TypeError("network down"); });
     const data = await fetchRecommendations("Smana/maku", get as unknown as typeof fetch);
@@ -235,6 +259,7 @@ describe("fix round 1", () => {
       cards: [card({ key: "remove_unloaded:idle", rule: "remove_unloaded", removal: true, skill: "idle", prompt: undefined })] },
       removalFetch as unknown as typeof fetch, (m) => removalNotes.push(m), () => {});
     host1.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!.click();
+    (await vi.waitFor(() => { const go = host1.querySelector<HTMLButtonElement>('button[data-act="rec-start"]'); expect(go).not.toBeNull(); return go!; })).click();
     await vi.waitFor(() => expect(removalNotes.length).toBeGreaterThan(0));
     expect(removalNotes.at(-1)).toContain("Filed removal issue #77");
     expect(removalNotes.at(-1)).toContain("https://github.com/Smana/maku/issues/77");
@@ -248,6 +273,7 @@ describe("fix round 1", () => {
     const host2 = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
       cards: [card()] }, unsafeFetch as unknown as typeof fetch, (m) => unsafeNotes.push(m), () => {});
     host2.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!.click();
+    (await vi.waitFor(() => { const go = host2.querySelector<HTMLButtonElement>('button[data-act="rec-start"]'); expect(go).not.toBeNull(); return go!; })).click();
     await vi.waitFor(() => expect(unsafeNotes.length).toBeGreaterThan(0));
     expect(unsafeNotes.at(-1)).toBe("Filed issue #42; a run will open the pull request.");
   });
@@ -276,7 +302,7 @@ describe("fix round 1", () => {
     }
   });
 
-  it("ignores stale Find more, Draft it, and Dismiss completions once isCurrent turns false", async () => {
+  it("ignores stale Find more, draft, and Dismiss completions once isCurrent turns false", async () => {
     let resolveFind!: (r: Response) => void;
     let resolveDismiss!: (r: Response) => void;
     let resolveDraft!: (r: Response) => void;
@@ -320,7 +346,7 @@ describe("the GitHub form for a long draft", () => {
   it("builds a form URL that keeps the Scope past a long Evidence list", async () => {
     const body = "skill: generate x\n\n## Evidence\n\n" + "- evidence line\n".repeat(1000) + "\n## Scope\n\nkeep me";
     const get = vi.fn(async () => jsonResp({ error: "not_linked", message: "link" }, 403));
-    const err = await fileDraft("Smana/maku", { title: "t", body }, get as unknown as typeof fetch).catch((e: unknown) => e);
+    const err = await checkDraft("Smana/maku", { title: "t", body }, get as unknown as typeof fetch).catch((e: unknown) => e);
     expect(err).toBeInstanceOf(DraftOnGitHub);
     const sent = new URL((err as DraftOnGitHub).url).searchParams.get("body") ?? "";
     expect(sent).toContain("## Scope\n\nkeep me");
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/skill-recs.test.ts)
```

Expected:

```text
FAIL test/skill-recs.test.ts > Recommended section > shows each card's suggestion and evidence as text, with Start a task, Copy prompt and Dismiss for a maintainer
FAIL test/skill-recs.test.ts > checkDraft > files through the hand-off: create, check, start
FAIL test/skill-recs.test.ts > checkDraft > falls back to GitHub's pre-filled form under local sign-in
FAIL test/skill-recs.test.ts > checkDraft > falls back when the create itself refuses not_linked
FAIL test/skill-recs.test.ts > fix round 1 > opens the GitHub form for a writer the hand-off refuses as not_maintainer
FAIL test/skill-recs.test.ts > fix round 1 > opens the GitHub form when start refuses not_linked
… and 6 more
AssertionError: expected [ 'Find more', 'Draft it', …(2) ] to deeply equal ArrayContaining{…}
TypeError: checkDraft is not a function
AssertionError: expected null not to be null
Tests 12 failed | 17 passed (29)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/src/app.css b/web/src/app.css
index 40c0caa2..0fee6b82 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2455,6 +2455,8 @@ button.secondary:hover { color: var(--foreground); }
 .rec-evidence li:not(:has(a)) { display: inline-flex; align-items: center; min-height: var(--hit); color: var(--muted-foreground); }
 .rec-actions { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
 .rec-actions button { min-height: var(--hit); }
+.rec-confirm { flex: 1 1 100%; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
+.rec-confirm .rec-next { flex: 1 0 100%; }
 .rec-github { display: inline-flex; align-items: center; min-height: var(--hit); font-size: var(--text-small); color: var(--link); }
 .rec-prompt {
   width: 100%; box-sizing: border-box; font-family: var(--font-mono); font-size: var(--text-small);
diff --git a/web/src/skill-recs.ts b/web/src/skill-recs.ts
index 644a4ee1..2ce584a6 100644
--- a/web/src/skill-recs.ts
+++ b/web/src/skill-recs.ts
@@ -2,11 +2,13 @@
 
 // The Skills tab's Recommended section (run skills design, Recommendations, D37–D44): cards the
 // broker derives from lessons, runs and CI failures, and, on a maintainer's click, one model pass.
-// A card's Draft it files the issue the broker drafted through the hand-off (D38, D43), with GitHub's
+// A card's Start a task checks the broker's draft through the hand-off, says what the task may cost and,
+// on one confirm, files it (D38, D43), with GitHub's
 // pre-filled form under local sign-in (D36's fallback); Copy prompt copies a prompt for a local skill
 // creator; Dismiss hides it until new evidence (D42). Every string enters the DOM as text.
 
 import { api, SignInRequired } from "./api";
+import { busy } from "./busy";
 import { el, renderFetchError } from "./controls";
 import { dismissRecommendation, findMore, FIND_MORE_OUTCOMES, type RecCard, type RecsResponse } from "./skills-api";
 
@@ -14,6 +16,7 @@ export type { RecCard, RecEvidence, RecsResponse } from "./skills-api";
 
 type Notify = (msg: string, tone?: "ok" | "bad" | "") => void;
 
+const usd = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });
 const triggerLabel = "factory/ready";
 const maxIssueURL = 7500;
 // The hand-off's refusals that mean "this sign-in cannot start a task here": local sign-in, or a
@@ -34,7 +37,7 @@ class Refused extends Error {
 
 /**
  * DraftOnGitHub is a draft the hand-off cannot start under this sign-in: url is GitHub's pre-filled
- * form. fileDraft throws it only with a URL: an invalid repository gets the refusal itself.
+ * form. checkDraft and its start throw it only with a URL: an invalid repository gets the refusal itself.
  */
 export class DraftOnGitHub extends Error {
   constructor(readonly url: string) { super("Tasks cannot be started from this sign-in; file the issue on GitHub instead."); }
@@ -70,8 +73,17 @@ export function withoutEvidence(body: string): string {
   return next < 0 ? body.slice(0, at) : body.slice(0, at) + body.slice(next);
 }
 
-/** fileDraft files draft on repo through the hand-off; DraftOnGitHub when this sign-in cannot start one. */
-export async function fileDraft(repo: string, draft: { title: string; body: string }, get: typeof fetch = fetch): Promise<{ issue: number; url: string }> {
+/** A draft the hand-off checked: nothing is filed yet. ceilingUSD is the plan's, 0 when it carries none. */
+export interface CheckedDraft {
+  ceilingUSD: number;
+  start(): Promise<{ issue: number; url: string }>;
+}
+
+/**
+ * checkDraft checks draft on repo through the hand-off, which files nothing; start then files the
+ * issue. DraftOnGitHub when this sign-in cannot start one.
+ */
+export async function checkDraft(repo: string, draft: { title: string; body: string }, get: typeof fetch = fetch): Promise<CheckedDraft> {
   const toGitHub = (code: string, fallback: Error): never => {
     const url = onGitHubWhy.has(code) ? issueURL(repo, draft) : null;
     throw url ? new DraftOnGitHub(url) : fallback;
@@ -84,8 +96,21 @@ export async function fileDraft(repo: string, draft: { title: string; body: stri
   const id = encodeURIComponent(String(created.id ?? ""));
   const checked = await postJSON(`/api/handoffs/${id}/check`, {}, get).catch(onGitHub);
   if (!checked.canStart) toGitHub(String(checked.canStartWhy ?? ""), new Error("You cannot start a task in this repository."));
-  const started = await postJSON(`/api/handoffs/${id}/start`, { hash: checked.hash }, get).catch(onGitHub);
-  return { issue: Number(started.issue), url: String(started.url ?? "") };
+  const ceiling = Number((checked.plan as { budget?: { ceilingUSD?: number } } | undefined)?.budget?.ceilingUSD);
+  return {
+    ceilingUSD: ceiling > 0 ? ceiling : 0,
+    start: async () => {
+      const started = await postJSON(`/api/handoffs/${id}/start`, { hash: checked.hash }, get).catch(onGitHub);
+      return { issue: Number(started.issue), url: String(started.url ?? "") };
+    },
+  };
+}
+
+// What the confirm says a start does: the cost only as the plan gave it, never a guess.
+function startNote(repo: string, removal: boolean, ceilingUSD: number): string {
+  if (removal) return `Files an issue on ${repo}. The factory opens the pull request that removes the skill.`;
+  const cost = ceilingUSD ? `It costs up to ${usd.format(ceilingUSD)}.` : "The plan gives no cost ceiling.";
+  return `Files an issue on ${repo} and starts a task that writes the skill and opens a pull request. ${cost}`;
 }
 
 async function copyText(text: string, host: HTMLElement, label: string): Promise<boolean> {
@@ -178,36 +203,64 @@ function cardView(repo: string, c: RecCard, i: number, maint: boolean, get: type
   const acts = el("div", { className: "rec-actions" });
   if (maint && c.draft) {
     const draft = c.draft;
-    const b = actButton(c.removal ? "Draft removal pull request" : "Draft it", "rec-draft", sid);
+    const label = c.removal ? "Draft removal pull request" : "Start a task to write it";
+    const b = actButton(label, "rec-draft", sid);
+    // The press checks the draft, which files nothing and says what the task may cost; one confirm starts it.
+    const ask = el("div", { className: "rec-confirm", hidden: true });
+    ask.setAttribute("role", "group");
+    ask.setAttribute("aria-label", label);
+    const refused = (err: unknown) => {
+      if (!isCurrent()) return;
+      if (err instanceof DraftOnGitHub) {
+        // A pop-up opened after an await may be blocked: the link stays beside the button.
+        acts.querySelector(".rec-github")?.remove();
+        const link = el("a", { className: "rec-github", href: err.url, target: "_blank", rel: "noopener noreferrer",
+          textContent: "Open the drafted issue on GitHub" });
+        acts.append(link);
+        window.open(err.url, "_blank", "noopener,noreferrer");
+        setNotice("This sign-in cannot start a task: file the drafted issue on GitHub, then label it factory/ready.", "ok");
+      } else if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad");
+    };
+    const back = () => {
+      ask.hidden = true;
+      ask.replaceChildren();
+      b.hidden = false;
+      b.focus();
+    };
+    const confirm = (checked: CheckedDraft) => {
+      const note = el("p", { className: "rec-next", id: `rec-${i}-cost`, textContent: startNote(repo, !!c.removal, checked.ceilingUSD) });
+      const go = actButton(c.removal ? "Open the removal" : "Start the task", "rec-start", note.id);
+      go.classList.add("primary");
+      const cancel = actButton("Cancel", "rec-start-cancel", "");
+      cancel.onclick = back;
+      go.onclick = async () => {
+        cancel.disabled = true;
+        try {
+          const out = await busy(go, "Starting…", checked.start);
+          if (!isCurrent()) return;
+          const url = safeHTTPS(out.url);
+          const ref = `#${out.issue}${url ? ` (${url})` : ""}`;
+          setNotice(c.removal
+            ? `Filed removal issue ${ref}; the factory will open the pull request.`
+            : `Filed issue ${ref}; a run will open the pull request.`, "ok");
+          reload();
+        } catch (err) {
+          if (isCurrent()) back();
+          refused(err);
+        }
+      };
+      ask.replaceChildren(note, go, cancel);
+      b.hidden = true;
+      ask.hidden = false;
+      go.focus();
+    };
     b.addEventListener("click", async () => {
-      b.disabled = true;
-      b.setAttribute("aria-busy", "true");
       try {
-        const out = await fileDraft(repo, draft, get);
-        if (!isCurrent()) return;
-        b.removeAttribute("aria-busy");
-        const url = safeHTTPS(out.url);
-        const ref = `#${out.issue}${url ? ` (${url})` : ""}`;
-        setNotice(c.removal
-          ? `Filed removal issue ${ref}; the factory will open the pull request.`
-          : `Filed issue ${ref}; a run will open the pull request.`, "ok");
-        reload();
-      } catch (err) {
-        if (!isCurrent()) return;
-        b.disabled = false;
-        b.removeAttribute("aria-busy");
-        if (err instanceof DraftOnGitHub) {
-          // A pop-up opened after an await may be blocked: the link stays beside the button.
-          acts.querySelector(".rec-github")?.remove();
-          const link = el("a", { className: "rec-github", href: err.url, target: "_blank", rel: "noopener noreferrer",
-            textContent: "Open the drafted issue on GitHub" });
-          acts.append(link);
-          window.open(err.url, "_blank", "noopener,noreferrer");
-          setNotice("This sign-in cannot start a task: file the drafted issue on GitHub, then label it factory/ready.", "ok");
-        } else if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad");
-      }
+        const checked = await busy(b, "Checking…", () => checkDraft(repo, draft, get));
+        if (isCurrent()) confirm(checked);
+      } catch (err) { refused(err); }
     });
-    acts.append(b);
+    acts.append(b, ask);
   }
   if (c.prompt) {
     const prompt = c.prompt;
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2274 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/src/app.css web/src/skill-recs.ts web/test/skill-recs.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): say what a recommended skill costs before a task writes it"
```

### Task 20: Pink marks what ends something

**Requirement:** T20. Every confirmed act was pink, Retry included. The caller now names the tone. Interrupt, Stop and Close room stay pink; taking the token, Steer now and Run again deeper are plain; Retry is primary.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/controls.ts`
- Modify: `web/src/needs.ts`
- Test: `web/test/controls.test.ts`
- Test: `web/test/needs.test.ts`

**Interfaces:**

- Consumes: Nothing.
- Produces: `ConfirmOptions.tone?: "destructive" | "primary" | "plain"`, default `"plain"`. It replaces `plain?: boolean`.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/controls.test.ts b/web/test/controls.test.ts
index 6de6fece..5ead9a94 100644
--- a/web/test/controls.test.ts
+++ b/web/test/controls.test.ts
@@ -383,12 +383,19 @@ describe("the control groups", () => {
     close.click(); (root.querySelector('button[data-act="close"]') as HTMLButtonElement).click();
     expect(sent.at(-1)).toMatchObject({ action: { kind: "close" } });
     expect(root.querySelector('button[data-act="interrupt"]')?.classList.contains("destructive")).toBe(true);
+    expect(root.querySelector('button[data-act="close"]')?.classList.contains("destructive")).toBe(true);
+    // Pink is for what ends or discards something: taking the token or steering now does neither.
     for (const a of ["driver_take", "promote_queued"]) {
       const b = root.querySelector<HTMLElement>(`[data-act="${a}"]`);
-      expect(b === null || b.classList.contains("destructive"), a).toBe(true);
+      expect(b?.classList.contains("destructive") ?? false, a).toBe(false);
     }
   });
 
+  it.each([[undefined, ""], ["plain", ""], ["primary", "primary"], ["destructive", "destructive"]] as const)(
+    "dresses a confirm of tone %s as \"%s\"", (tone, cls) => {
+      expect(confirmButton("go", "go", () => {}, undefined, { tone }).querySelector("button")!.className).toBe(cls);
+    });
+
   it("puts the confirm back after 10 s, and the cancel returns the focus to the button", () => {
     vi.useFakeTimers();
     let done = 0;
diff --git a/web/test/needs.test.ts b/web/test/needs.test.ts
index 239354fc..9d005825 100644
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -71,6 +71,7 @@ describe("the needs-you panel", () => {
     const { root, needs, sent } = mount(new RoomState());
     needs.setSummary(sum([{ kind: "recovery", id: "stuck", what: "retry the task", url: "u" }]));
     const retry = () => root.querySelector<HTMLButtonElement>('[data-act="need-retry"]')!;
+    expect(retry().className).toBe("primary"); // the card's act, and no loss: never pink
     retry().click();
     retry().click();
     expect([retry().textContent, retry().getAttribute("aria-busy")]).toEqual(["Sending…", "true"]);
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/controls.test.ts test/needs.test.ts)
```

Expected:

```text
FAIL test/controls.test.ts > the control groups > confirms interrupt, take, close and steer-now inline, with a cancel
FAIL test/controls.test.ts > the control groups > dresses a confirm of tone undefined as ""
FAIL test/controls.test.ts > the control groups > dresses a confirm of tone plain as ""
FAIL test/controls.test.ts > the control groups > dresses a confirm of tone primary as "primary"
FAIL test/needs.test.ts > the needs-you panel > names the act a need's card is sending on the button that was pressed
AssertionError: driver_take: expected true to be false // Object.is equality
AssertionError: expected 'destructive' to be '' // Object.is equality
AssertionError: expected 'destructive' to be 'primary' // Object.is equality
Tests 5 failed | 115 passed (120)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 5eb09124..50a845f3 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -313,6 +313,9 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
 - **Primary:** Signal Blue fill with ink-on-accent text (approve, Send, Open the pull request).
   Send keeps the composer field's resting height (two lines) and sits at its bottom edge: a field
   that grows with its text never stretches it. Steer now, the secondary button beside it, matches.
+- **Destructive** (`tone: "destructive"` on `confirmButton`): only an act that ends or discards
+  something (Interrupt, Stop, Close room). An act that asks first for another reason is plain, and
+  Retry, the one act its card is for, is primary.
 - **Ghost (deny):** the destructive word, no border until hovered, then a 10 % pink tint.
 - **Secondary** (`button.secondary`): an act beside a fact, small muted text, no fill and no
   border until the hover ring. The rail's `Stop offering <skill>` wears it: it stops offering a
diff --git a/web/src/controls.ts b/web/src/controls.ts
index 0a17ca9b..dc1fe6d5 100644
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -199,12 +199,13 @@ export interface ConfirmOptions {
   asking?: string;
   // note says what the act will do, beside the armed button and as its description.
   note?: () => string;
-  // plain leaves out the destructive style: an act with a consequence, not a loss.
-  plain?: boolean;
+  // tone is the button's dress (default "plain"): destructive only for an act that ends or discards
+  // something, primary for the one act its card is for.
+  tone?: "destructive" | "primary" | "plain";
 }
 let noteIds = 0;
 
-// confirmButton is a destructive act's button: the first click asks ("confirm: label")
+// confirmButton is the button of an act that must not start by accident: the first click asks ("confirm: label")
 // beside a cancel, the second does it. The ask goes back after 10 s, on cancel, or on
 // disarm (the control was hidden), so a stale confirm never fires on a stray click. ready,
 // when given, is checked before the ask: false keeps the button unarmed. The span is a
@@ -243,7 +244,7 @@ export function confirmButton(label: string, act: string, onConfirm: () => void,
     reset();
     onConfirm();
   });
-  if (!o.plain) main.classList.add("destructive");
+  if (o.tone && o.tone !== "plain") main.classList.add(o.tone);
   span.append(main);
   return Object.assign(span, { disarm: () => { if (timer !== undefined) reset(); } });
 }
@@ -414,14 +415,13 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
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
@@ -517,7 +517,7 @@ export function mountControls(root: HTMLElement, conn: Sender, state: RoomState,
   inviteForm.append(labelled("Invite @github-login", invitee), labelled("as", memberRole), approverLabel, button("Invite", "invite", invite), inviteHint);
   inviteForm.onsubmit = (e) => { e.preventDefault(); invite(); };
   // Closing seals the room for good: it asks first.
-  const closer = confirmButton("close room", "close", () => send({ kind: "close" }));
+  const closer = confirmButton("close room", "close", () => send({ kind: "close" }), undefined, { tone: "destructive" });
   room.append(memberList, inviteForm, closer);
   room.addEventListener("toggle", () => { if (!room.open) closer.disarm(); }); // folded away is hidden too
 
diff --git a/web/src/needs.ts b/web/src/needs.ts
index 33da9a16..906de7e5 100644
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -300,7 +300,7 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
       if (n.id === "budget-task") bar.append(where("Raise the cap on a new task: a retry here would stop at the same cap."));
       else if (n.url && isGitHubUrl(n.url)) bar.append(outLink("Open on GitHub", n.url));
     } else if (ctx.hands.retry && actEnabled("retry")) {
-      if (!n.retryHeld) bar.append(confirmButton("Retry", "need-retry", () => ctx.hands.retry!(false)));
+      if (!n.retryHeld) bar.append(confirmButton("Retry", "need-retry", () => ctx.hands.retry!(false), undefined, { tone: "primary" }));
       if (n.deeper?.workflow) {
         const ceil = n.deeper.ceilingMicroUSD && n.deeper.ceilingMicroUSD > 0
           ? `, up to ${usdFmt.format(n.deeper.ceilingMicroUSD / 1e6)}`
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2278 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/controls.ts web/src/needs.ts web/test/controls.test.ts web/test/needs.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): keep pink for the acts that end something"
```

- [ ] **Open PR 9:** run `task check`, push `fix/web-acts-answer`, and open it with the title `fix(web): say what an act does, costs and answered`.

## PR 10: lose nothing when the session or the page ends

### Task 21: The page stays when the session ends

**Requirement:** T21. Any 401, a background refresh included, sent the browser away and lost what was being written. One line now says it, and only its button navigates.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/api.ts`
- Modify: `web/src/app.css`
- Modify: `web/src/projects.ts`
- Modify: `web/src/routine-catalog.ts`
- Modify: `web/src/routine-detail.ts`
- Modify: `web/src/routine-editor.ts`
- Modify: `web/src/routines.ts`
- Modify: `web/src/settings.ts`
- Modify: `web/src/view.ts`
- Test: `web/test/api.test.ts`
- Test: `web/test/subscription.test.ts`

**Interfaces:**

- Consumes: Nothing.
- Produces: `signIn()` in `api.ts` keeps its name and shows the line. `SignInRequired`'s message is "Signed out."

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/api.test.ts b/web/test/api.test.ts
index 8256bad9..e44e30c8 100644
--- a/web/test/api.test.ts
+++ b/web/test/api.test.ts
@@ -9,11 +9,22 @@ describe("api", () => {
 
   // An expired session that oauth2-proxy could not refresh answers 401: without a
   // sign-in the page would sit dead until a reload.
-  it("sends a 401 to sign in again, back to the current page", async () => {
+  const line = () => document.querySelectorAll<HTMLElement>(".signed-out");
+  it("says a 401 is a session that ended, and leaves the page only on a press, back to the same hash", async () => {
     const go = vi.spyOn(nav, "go").mockImplementation(() => {});
-    history.replaceState(null, "", "/r/3kq7x2ma?x=1");
+    history.replaceState(null, "", "/r/3kq7x2ma?x=1#approval-01M4A");
+    for (let i = 0; i < 2; i++) await expect(api("/api/rooms", {}, answer(401))).rejects.toBeInstanceOf(SignInRequired);
+    expect(line()).toHaveLength(1);
+    expect(line()[0].textContent).toBe("Signed out. Sign in again");
+    expect(line()[0].getAttribute("role")).toBe("alert");
+    expect(go).not.toHaveBeenCalled();
+    line()[0].querySelector("button")!.click();
+    expect(go).toHaveBeenCalledWith("/oauth2/start?rd=%2Fr%2F3kq7x2ma%3Fx%3D1%23approval-01M4A");
+  });
+  it("takes the line away once a call is answered: the session is back", async () => {
     await expect(api("/api/rooms", {}, answer(401))).rejects.toBeInstanceOf(SignInRequired);
-    expect(go).toHaveBeenCalledWith("/oauth2/start?rd=%2Fr%2F3kq7x2ma%3Fx%3D1");
+    await api("/api/rooms", {}, answer(200));
+    expect(line()).toHaveLength(0);
   });
 
   it("passes any other status through", async () => {
@@ -22,13 +33,14 @@ describe("api", () => {
     expect(go).not.toHaveBeenCalled();
   });
 
-  it("signs in from the room list too", async () => {
+  it("says so from the room list too", async () => {
     const go = vi.spyOn(nav, "go").mockImplementation(() => {});
     history.replaceState(null, "", "/");
     const el = document.createElement("div");
     await listRooms(el, answer(401));
-    expect(go).toHaveBeenCalledWith("/oauth2/start?rd=%2F");
-    expect(el.textContent).toMatch(/signing in/);
+    expect(go).not.toHaveBeenCalled();
+    expect(el.textContent).toBe("Signed out.");
+    expect(line()).toHaveLength(1);
   });
 });
 
diff --git a/web/test/subscription.test.ts b/web/test/subscription.test.ts
index ec9761b2..74e455ec 100644
--- a/web/test/subscription.test.ts
+++ b/web/test/subscription.test.ts
@@ -43,7 +43,7 @@ describe("mountFollowButton", () => {
       });
       follow.button.click();
       await vi.waitFor(() => expect(follow.button.disabled).toBe(false));
-      expect(nav.go).toHaveBeenCalledTimes(1);
+      expect(nav.go).not.toHaveBeenCalled(); // the page stays; one line offers to sign in again
       expect(errors).toEqual([]);
       expect(follow.button.getAttribute("aria-pressed")).toBe("false");
     } finally {
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/api.test.ts test/subscription.test.ts)
```

Expected:

```text
FAIL test/api.test.ts > api > says a 401 is a session that ended, and leaves the page only on a press, back to the same hash
FAIL test/api.test.ts > api > says so from the room list too
FAIL test/subscription.test.ts > mountFollowButton > suppresses onError when a 401 triggers SignInRequired
AssertionError: expected to have a length of 1 but got +0
AssertionError: expected "go" to not be called at all, but actually been called 1 times
AssertionError: expected "vi.fn()" to not be called at all, but actually been called 1 times
Tests 3 failed | 14 passed (17)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index 50a845f3..c13586f4 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -351,6 +351,9 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
 - **An act on its way:** `busy` (`busy.ts`): the pressed button is disabled and `aria-busy`, and its
   label says what it does ("Planning…", "Approving…"). The answer, good or bad, is one line with
   `role="status"` beside that button, never only at the top of the page.
+- **The session ended:** one line over the page, "Signed out." beside **Sign in again** (`signIn`,
+  `api.ts`). The page never leaves on its own: only that press navigates, and it comes back to the
+  same address, hash included.
 - **A read that failed:** `renderFetchError` (`controls.ts`): why, in the place of what could not be
   read, beside a **Retry** button that reads it again. The text never tells the reader to retry
   without that button, and a row that names something keeps its link.
diff --git a/web/src/api.ts b/web/src/api.ts
index 2c8303b6..0ad76ceb 100644
--- a/web/src/api.ts
+++ b/web/src/api.ts
@@ -6,23 +6,40 @@ import type { RoomEvent } from "./conn";
 export const nav = { go: (url: string) => location.assign(url) };
 
 export class SignInRequired extends Error {
-  constructor() { super("signing in again"); }
+  constructor() { super("Signed out."); }
 }
 
-// signIn sends the browser through oauth2-proxy and back to this page.
+// signedOut is the one line that says the session ended, while it has.
+let signedOut: HTMLElement | undefined;
+
+// signIn says the session ended and offers the way back in. The page stays as it is, with whatever the
+// reader was writing: only the press navigates, through oauth2-proxy and back to the address the page
+// has by then, its hash included.
 export function signIn() {
-  nav.go(`/oauth2/start?rd=${encodeURIComponent(location.pathname + location.search)}`);
+  if (signedOut?.isConnected) return;
+  const again = document.createElement("button");
+  again.type = "button";
+  again.className = "primary";
+  again.dataset.act = "sign-in";
+  again.textContent = "Sign in again";
+  again.onclick = () => nav.go(`/oauth2/start?rd=${encodeURIComponent(location.pathname + location.search + location.hash)}`);
+  signedOut = document.createElement("div");
+  signedOut.className = "signed-out";
+  signedOut.setAttribute("role", "alert");
+  signedOut.append("Signed out. ", again);
+  document.body.append(signedOut);
 }
 
-// api is fetch for the human API. A 401 means oauth2-proxy could not refresh the
-// session: without a new sign-in every later call fails the same way, and the page
-// sits dead until a reload.
+// api is fetch for the human API. A 401 means oauth2-proxy could not refresh the session: without a
+// new sign-in every later call fails the same way. An answer that is not a 401 means the session is
+// back, from another tab for instance, so the line goes.
 export async function api(path: string, init: RequestInit = {}, get: typeof fetch = fetch): Promise<Response> {
   const r = await get(path, { credentials: "same-origin", ...init });
   if (r.status === 401) {
     signIn();
     throw new SignInRequired();
   }
+  signedOut?.remove();
   return r;
 }
 
diff --git a/web/src/app.css b/web/src/app.css
index 0fee6b82..cda19866 100644
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2174,6 +2174,13 @@ a.mode-badge:hover { text-decoration: underline; }
 .routine-notice:empty { display: none; }
 .routine-notice[data-tone="bad"] { color: var(--destructive-text); }
 .routine-notice[data-tone="ok"] { color: var(--success-text); }
+/* The session ended (api.ts): one line over the page, which stays as it was. */
+.signed-out {
+  position: fixed; z-index: 40; top: 12px; left: 50%; translate: -50% 0; box-sizing: border-box; max-width: calc(100vw - 24px);
+  display: flex; gap: 8px 12px; align-items: center; padding: 8px 8px 8px 16px; white-space: nowrap;
+  background: var(--card); color: var(--card-foreground); border: 1px solid var(--warning-border); border-radius: var(--radius-row); box-shadow: var(--shadow-dock);
+}
+.signed-out button { min-height: var(--hit); }
 .fetch-error { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; }
 .fetch-error .notice { margin: 0; color: var(--destructive-text); }
 .fetch-error button { min-height: var(--hit); }
diff --git a/web/src/projects.ts b/web/src/projects.ts
index b646d225..1cf4cdc7 100644
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -150,7 +150,7 @@ export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch,
       return true;
     } catch (e) {
       if (mark === seq) {
-        notice.replaceChildren(e instanceof SignInRequired ? "signing in again…"
+        notice.replaceChildren(e instanceof SignInRequired ? "Signed out."
           : renderFetchError(`The project list is unavailable: ${e instanceof Error ? e.message : String(e)}`, () => void refetch()));
       }
       return false;
@@ -275,7 +275,7 @@ export async function mountProject(app: HTMLElement, id: string, get: typeof fet
       if (!r.ok) return { error: `This project is unavailable (${r.status}).` };
       return { view: (await r.json()) as ProjectView };
     } catch (e) {
-      return { error: e instanceof SignInRequired ? "signing in again…" : `This project is unavailable: ${e instanceof Error ? e.message : String(e)}` };
+      return { error: e instanceof SignInRequired ? "Signed out." : `This project is unavailable: ${e instanceof Error ? e.message : String(e)}` };
     }
   };
   const first = await read();
diff --git a/web/src/routine-catalog.ts b/web/src/routine-catalog.ts
index 54c0703b..cfe88124 100644
--- a/web/src/routine-catalog.ts
+++ b/web/src/routine-catalog.ts
@@ -277,7 +277,7 @@ export async function mountRoutineCatalog(
       resp = await fetchRoutineCatalog(get);
     } catch (e) {
       if (e instanceof SignInRequired) {
-        body.replaceChildren(el("p", "signing in again…", "notice"));
+        body.replaceChildren(el("p", "Signed out.", "notice"));
         return;
       }
       body.replaceChildren(renderFetchError(explainRoutineError(e instanceof Error ? e.message : String(e)), () => void load()));
diff --git a/web/src/routine-detail.ts b/web/src/routine-detail.ts
index 50a64f35..0f03d881 100644
--- a/web/src/routine-detail.ts
+++ b/web/src/routine-detail.ts
@@ -274,7 +274,7 @@ export async function mountRoutineDetail(
       d = await fetchRoutineDetail(owner, name, routine, get);
     } catch (e) {
       if (e instanceof SignInRequired) {
-        body.replaceChildren(el("p", "signing in again…", "notice"));
+        body.replaceChildren(el("p", "Signed out.", "notice"));
         return;
       }
       body.replaceChildren(renderFetchError(explainRoutineError(e instanceof Error ? e.message : String(e)), () => void load()));
diff --git a/web/src/routine-editor.ts b/web/src/routine-editor.ts
index fe4e623e..45204df3 100644
--- a/web/src/routine-editor.ts
+++ b/web/src/routine-editor.ts
@@ -336,7 +336,7 @@ export async function mountRoutineEditor(
       detail = detailRes.value;
     } else {
       if (detailRes.reason instanceof SignInRequired) {
-        body.replaceChildren(el("p", "signing in again…", "notice"));
+        body.replaceChildren(el("p", "Signed out.", "notice"));
         return;
       }
       const errCode = detailRes.reason instanceof Error ? detailRes.reason.message : String(detailRes.reason);
@@ -346,7 +346,7 @@ export async function mountRoutineEditor(
       }
       if (catalogRes.status === "rejected") {
         if (catalogRes.reason instanceof SignInRequired) {
-          body.replaceChildren(el("p", "signing in again…", "notice"));
+          body.replaceChildren(el("p", "Signed out.", "notice"));
           return;
         }
         body.replaceChildren(renderFetchError(explainRoutineError(errCode), () => void load()));
diff --git a/web/src/routines.ts b/web/src/routines.ts
index 06c35fab..cd4c8632 100644
--- a/web/src/routines.ts
+++ b/web/src/routines.ts
@@ -841,7 +841,7 @@ async function mountOverview(app: HTMLElement, get: typeof fetch, theme?: ThemeC
       routines = await fetchRoutines(undefined, get);
     } catch (e) {
       if (e instanceof SignInRequired) {
-        body.replaceChildren(el("p", "signing in again…", "notice"));
+        body.replaceChildren(el("p", "Signed out.", "notice"));
         return;
       }
       body.replaceChildren(renderFetchError(explainRoutineError(e instanceof Error ? e.message : String(e)), () => void load()));
diff --git a/web/src/settings.ts b/web/src/settings.ts
index e1c353bd..2b20ada7 100644
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -332,7 +332,7 @@ export const poll = { every: 5000, times: 60 };
 
 // failed puts why the page could not be read in its place, beside a Retry that reads it again.
 function failed(main: HTMLElement, e: unknown, retry: () => void) {
-  main.replaceChildren(e instanceof SignInRequired ? el("p", "signing in again…", "notice")
+  main.replaceChildren(e instanceof SignInRequired ? el("p", "Signed out.", "notice")
     : renderFetchError(explain(e instanceof Error ? e.message : String(e)), retry));
 }
 
diff --git a/web/src/view.ts b/web/src/view.ts
index 26f315fd..4d091152 100644
--- a/web/src/view.ts
+++ b/web/src/view.ts
@@ -95,7 +95,7 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
       closedSeen = r.headers?.has("X-Rooms-Closed") && Number.isInteger(n) && n >= 0 ? n : undefined;
       return rows;
     } catch (e) {
-      if (e instanceof SignInRequired) say("signing in again…", false);
+      if (e instanceof SignInRequired) say("Signed out.", false);
       else say(`The room list is unavailable (reload to sign in again): ${e instanceof Error ? e.message : String(e)}`, true);
     }
   };
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2279 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/api.ts web/src/app.css web/src/projects.ts web/src/routine-catalog.ts web/src/routine-detail.ts web/src/routine-editor.ts web/src/routines.ts web/src/settings.ts web/src/view.ts web/test/api.test.ts web/test/subscription.test.ts internal/humanapi/ui/dist
git commit -m "fix(web): never leave the page when the session ends"
```

### Task 22: New task keeps its draft

**Requirement:** T22. A reload, Back, a sign-in or the GitHub link page lost the text and the plan. The plan is read again by its id, so it is not paid for twice.

**Files:**

- Modify: `web/DESIGN.md`
- Modify: `web/src/newtask.ts`
- Modify: `web/src/view.ts`
- Test: `web/test/newtask.test.ts`
- Test: `web/test/view.test.ts`

**Interfaces:**

- Consumes: `POST /api/handoffs/{id}/check`.
- Produces: In `newtask.ts`: `draftKey`, `restoreTaskPlan(form)`; `newTaskForm` takes a third argument, the store; `prefillTaskProject` resolves to a boolean, false when the session ended first.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/newtask.test.ts b/web/test/newtask.test.ts
index 2e394b78..ae206845 100644
--- a/web/test/newtask.test.ts
+++ b/web/test/newtask.test.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
-import { describe, expect, it, vi } from "vitest";
-import { newTaskForm, offerServedRepositories, prefillTaskProject, setTaskProject } from "../src/newtask";
+import { beforeEach, describe, expect, it, vi } from "vitest";
+import { draftKey, newTaskForm, offerServedRepositories, prefillTaskProject, restoreTaskPlan, setTaskProject } from "../src/newtask";
 
 function jsonResp(body: unknown, status = 200): Response {
   return new Response(JSON.stringify(body), {
@@ -10,6 +10,55 @@ function jsonResp(body: unknown, status = 200): Response {
   });
 }
 
+beforeEach(() => sessionStorage.clear());
+
+describe("a kept draft", () => {
+  const field = <T extends HTMLElement>(root: HTMLElement, name: string) => root.querySelector<T>(`[name="${name}"]`)!;
+  const type = (root: HTMLElement, value: string) => {
+    field<HTMLTextAreaElement>(root, "text").value = value;
+    field(root, "text").dispatchEvent(new Event("input"));
+  };
+  const broker = () => vi.fn(async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true, repository: "o/r" })
+    : url.endsWith("/check") ? jsonResp({ id: "h1", hash: "x", canStart: true, linked: true, repository: "o/r", title: "fix: the link", body: "b" })
+    : url.endsWith("/start") ? jsonResp({ issue: 7, url: "https://github.com/o/r/issues/7", repository: "o/r" }) : jsonResp({ enabled: false, lessons: [] }));
+
+  it("comes back with its text, repository and project after a reload", () => {
+    const get = broker() as unknown as typeof fetch;
+    const first = newTaskForm(get, ["o/r"]);
+    type(first, "Fix the link");
+    field<HTMLSelectElement>(first, "repository").value = "o/r";
+    field(first, "repository").dispatchEvent(new Event("change"));
+    setTaskProject(first, { id: "k3f7a2qz", title: "SSO" });
+    const again = newTaskForm(get); // the served list has not answered yet
+    expect(field<HTMLTextAreaElement>(again, "text").value).toBe("Fix the link");
+    expect(field<HTMLSelectElement>(again, "repository").value).toBe("o/r");
+    expect(again.querySelector(".new-task-project")!.textContent).toContain("Project: SSO");
+  });
+  it("reads its plan again when the form opens, without planning twice, and goes once the task starts", async () => {
+    const get = broker();
+    const first = newTaskForm(get as unknown as typeof fetch);
+    type(first, "Fix the link");
+    first.querySelector("form")!.requestSubmit();
+    await vi.waitFor(() => expect(first.querySelector('[data-act="start-task"]')).not.toBeNull());
+    get.mockClear();
+    const again = newTaskForm(get as unknown as typeof fetch);
+    expect(get).not.toHaveBeenCalled(); // a closed form costs no request
+    restoreTaskPlan(again);
+    const start = await vi.waitFor(() => { const b = again.querySelector<HTMLButtonElement>('[data-act="start-task"]'); expect(b).not.toBeNull(); return b!; });
+    expect(get.mock.calls.map((c) => c[0])).not.toContain("/api/handoffs");
+    await vi.waitFor(() => expect(again.querySelector<HTMLButtonElement>('[data-act="plan-task"]')!.disabled).toBe(false));
+    start.click();
+    await vi.waitFor(() => expect(again.textContent).toContain("Filed and started"));
+    expect(sessionStorage.getItem(draftKey)).toBeNull();
+  });
+  it("works when the browser refuses storage, and ignores a draft it cannot read", () => {
+    const refuses = { getItem: () => { throw new Error("no"); }, setItem: () => { throw new Error("no"); }, removeItem: () => { throw new Error("no"); } } as unknown as Storage;
+    type(newTaskForm(fetch, [], refuses), "x");
+    sessionStorage.setItem(draftKey, "{");
+    expect(field<HTMLTextAreaElement>(newTaskForm(), "text").value).toBe("");
+  });
+});
+
 describe("newTaskForm", () => {
   it("says what each press is doing, and puts a refused start beside Start", async () => {
     let answer!: (r: Response) => void;
diff --git a/web/test/view.test.ts b/web/test/view.test.ts
index ec9f7709..79a8f8ff 100644
--- a/web/test/view.test.ts
+++ b/web/test/view.test.ts
@@ -145,6 +145,25 @@ describe("listRooms", () => {
       await vi.waitFor(() => expect(form.querySelector(".new-task-project")?.textContent).toContain("Project: SSO for tenants"));
       // into is not the room list's filter: the list is not narrowed to the project.
       expect(get.mock.calls.map((c) => String(c[0])).some((u) => u.startsWith("/api/rooms") && u.includes("project="))).toBe(false);
+      // The draft holds the project from here on: removing it must outlive a reload.
+      expect(location.search).toBe("?new=1");
+    } finally {
+      history.replaceState(null, "", "/");
+    }
+  });
+
+  it("keeps New task's open state in the address, beside the filters", async () => {
+    history.replaceState(null, "", "/?mine=1");
+    try {
+      const root = app();
+      await listRooms(root, (async () => new Response("[]", { status: 200 })) as unknown as typeof fetch);
+      const toggle = root.querySelector<HTMLButtonElement>('button[data-act="new-task"]')!;
+      toggle.click();
+      expect(location.search).toBe("?mine=1&new=1");
+      root.querySelector<HTMLInputElement>(".list-tools input[type=checkbox]")!.click(); // a filter keeps it
+      expect(location.search).toContain("new=1");
+      toggle.click();
+      expect(location.search).not.toContain("new=1");
     } finally {
       history.replaceState(null, "", "/");
     }
```

- [ ] **Step 2: Run them and see them fail**

```bash
(cd web && npx vitest run test/newtask.test.ts test/view.test.ts)
```

Expected:

```text
FAIL test/newtask.test.ts > a kept draft > comes back with its text, repository and project after a reload
FAIL test/newtask.test.ts > a kept draft > reads its plan again when the form opens, without planning twice, and goes once the task starts
FAIL test/view.test.ts > listRooms > opens New task on ?new=1 and names the project of into=<id>
FAIL test/view.test.ts > listRooms > keeps New task's open state in the address, beside the filters
AssertionError: expected '' to be 'Fix the link' // Object.is equality
TypeError: restoreTaskPlan is not a function
AssertionError: expected '?new=1&into=k3f7a2qz' to be '?new=1' // Object.is equality
Tests 4 failed | 73 passed (77)
```

- [ ] **Step 3: Write the code**

```diff
diff --git a/web/DESIGN.md b/web/DESIGN.md
index c13586f4..8e9ea990 100644
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -348,6 +348,8 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
 ### Inputs / Fields
 - **Style:** card fill, 1 px `--input` edge (3:1), 6 px radius, placeholder in muted ink.
 - **Focus:** the ring below.
+- **A draft is never lost:** the New task form keeps its text, repository, project and plan in
+  `sessionStorage`, and the address says it is open (`?new=1`). Starting the task drops the draft.
 - **An act on its way:** `busy` (`busy.ts`): the pressed button is disabled and `aria-busy`, and its
   label says what it does ("Planning…", "Approving…"). The answer, good or bad, is one line with
   `role="status"` beside that button, never only at the top of the page.
diff --git a/web/src/newtask.ts b/web/src/newtask.ts
index 7912a7a9..be6882a9 100644
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -263,7 +263,7 @@ export interface TaskProject {
 }
 
 // projectHooks is each New task form's way to take or drop its project, and to say one line.
-const projectHooks = new WeakMap<HTMLElement, { set: (p: TaskProject | null) => void; say: (msg: string) => void }>();
+const projectHooks = new WeakMap<HTMLElement, { set: (p: TaskProject | null) => void; say: (msg: string) => void; restore: () => void }>();
 
 // setTaskProject names the project form files into, or with null drops it. The form has no
 // project picker: the project page's New task link is the one way in.
@@ -271,33 +271,55 @@ export function setTaskProject(form: HTMLElement, p: TaskProject | null): void {
   projectHooks.get(form)?.set(p);
 }
 
+// restoreTaskPlan reads again the plan a kept draft was checked into: called when the form opens, so a
+// closed form costs no request.
+export function restoreTaskPlan(form: HTMLElement): void {
+  projectHooks.get(form)?.restore();
+}
+
 const taskProjectId = /^[a-z2-7]{8}$/;
 
 // prefillTaskProject reads project id as the viewer may see it and names it on form. A project
 // that is closed, gone or unreadable is said in one line, and the task is filed under none: the
-// broker would refuse it at Plan.
-export async function prefillTaskProject(form: HTMLElement, id: string, get: typeof fetch = fetch): Promise<void> {
-  if (!taskProjectId.test(id)) return;
+// broker would refuse it at Plan. It answers false when the session ended first: the caller keeps
+// the project in the address for after the sign-in.
+export async function prefillTaskProject(form: HTMLElement, id: string, get: typeof fetch = fetch): Promise<boolean> {
+  if (!taskProjectId.test(id)) return true;
   const hooks = projectHooks.get(form);
-  if (!hooks) return;
+  if (!hooks) return true;
   try {
     const r = await api(`/api/projects/${encodeURIComponent(id)}`, {}, get);
     if (r.ok) {
       const v = (await r.json()) as { id?: string; title?: string; state?: string };
       if (v.id === id && v.state === "open") {
         hooks.set({ id, title: v.title ?? "" });
-        return;
+        return true;
       }
     }
   } catch (e) {
-    if (e instanceof SignInRequired) return;
+    if (e instanceof SignInRequired) return false;
   }
+  hooks.set(null); // a kept draft may still name another
   hooks.say("That project is closed, or you cannot read it: this task will be filed under no project.");
+  return true;
 }
 
 // newTaskForm builds the New task planner and confirmation form over POST /api/handoffs,
 // POST /api/handoffs/{id}/check and POST /api/handoffs/{id}/start.
-export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HTMLElement {
+// draftKey is where the form's draft waits: sessionStorage, so a reload, Back, a sign-in or a trip to
+// link a GitHub account gives it back, and closing the tab drops it.
+export const draftKey = "maku.newTask.draft";
+interface TaskDraft { text: string; repository?: string; project?: TaskProject; plan?: string }
+
+function readDraft(store: Storage | undefined): TaskDraft | undefined {
+  try {
+    const d = JSON.parse(store?.getItem(draftKey) ?? "null") as TaskDraft | null;
+    return d && typeof d.text === "string" ? d : undefined;
+  } catch { return undefined; }
+}
+
+export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
+  store: Storage | undefined = typeof sessionStorage === "undefined" ? undefined : sessionStorage): HTMLElement {
   const root = el("section", { className: "new-task" });
   root.setAttribute("aria-label", "New task");
 
@@ -341,6 +363,17 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
   };
 
   // showNotice says msg beside the control it is about: the form, or the button pressed in the plan.
+  // keep writes the draft as it stands; forget drops it once its task has started.
+  let plan = ""; // the handoff the plan on screen is of: a reload reads it again, at no cost
+  const forget = () => { try { store?.removeItem(draftKey); } catch { /* storage refused */ } };
+  const keep = () => {
+    if (!text.value && !repository.value && !project) return forget();
+    const d: TaskDraft = { text: text.value, repository: repository.value || undefined, project: project ?? undefined, plan: plan || undefined };
+    try { store?.setItem(draftKey, JSON.stringify(d)); } catch { /* storage refused: the page still works */ }
+  };
+  text.addEventListener("input", keep);
+  repository.addEventListener("change", keep);
+
   const showNotice = (msg: string, near: HTMLElement = form) => {
     (root.contains(near) ? near : form).after(notice); // an answer replaces the plan it was pressed in
     notice.textContent = msg;
@@ -361,12 +394,20 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
       preview.hidden = true;
       preview.replaceChildren();
     }
+    plan = unread = "";
+    keep();
   };
   const dropProject = button("Remove", "remove-project", () => setProject(null));
   dropProject.setAttribute("aria-label", "Remove the project: file this task under no project");
   projectLine.append("Project: ", projectName, " ", dropProject);
   form.insertBefore(projectLine, controlsRow);
-  projectHooks.set(root, { set: setProject, say: showNotice });
+  let unread = ""; // the kept draft's plan, until the form opens
+  projectHooks.set(root, { set: setProject, say: showNotice, restore: () => {
+    if (!unread) return;
+    currentId = unread;
+    unread = "";
+    void checkHandoff(currentId);
+  } });
 
   const renderNotLinked = () => {
     preview.hidden = false;
@@ -414,6 +455,8 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
 
   const renderChecked = (checked: HandoffCheckResponse) => {
     currentChecked = checked;
+    plan = checked.id;
+    keep();
     preview.hidden = false;
     const kids: HTMLElement[] = [renderPlanCard(checked)];
     const issue = checked.plan?.issues?.[0];
@@ -634,6 +677,8 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
       }
       preview.replaceChildren(...shown);
       text.value = "";
+      plan = "";
+      forget();
       currentId = "";
       currentChecked = undefined;
       withoutLessons = false;
@@ -662,9 +707,23 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = []): HT
     currentChecked = undefined;
     withoutLessons = false;
     showWithoutLessons = false;
+    plan = unread = "";
+    keep(); // the text may have come without an input event
     void waiting(planBtn, "Planning…", () => continueHandoff(payload));
   };
 
+  const draft = readDraft(store);
+  if (draft) {
+    text.value = draft.text;
+    if (draft.repository) {
+      offer([draft.repository]);
+      repository.value = uniqueRepositories([draft.repository])[0] ?? "";
+    }
+    if (draft.project) setProject(draft.project);
+    plan = unread = draft.plan ?? "";
+    keep();
+  }
+
   // Expose the active handoff id for debugging if needed.
   void currentId;
   return root;
diff --git a/web/src/view.ts b/web/src/view.ts
index 4d091152..3e83b09c 100644
--- a/web/src/view.ts
+++ b/web/src/view.ts
@@ -14,7 +14,7 @@ import {
 import { mountShell } from "./shell";
 import type { ThemeController } from "./theme";
 import { canonicalRepository, uniqueRepositories } from "./repository";
-import { addTaskRepositories, newTaskForm, offerServedRepositories, prefillTaskProject } from "./newtask";
+import { addTaskRepositories, newTaskForm, offerServedRepositories, prefillTaskProject, restoreTaskPlan } from "./newtask";
 
 // The rooms table's rows, order and cells live in rooms-table.ts. They stay importable from here.
 export {
@@ -194,7 +194,9 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
     taskForm.hidden = !taskForm.hidden;
     const open = !taskForm.hidden;
     addTask.setAttribute("aria-expanded", String(open));
+    syncURL();
     if (open) {
+      restoreTaskPlan(taskForm);
       if (!servedOffered) {
         servedOffered = true;
         void offerServedRepositories(taskForm, get);
@@ -202,17 +204,11 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
       taskForm.querySelector<HTMLTextAreaElement>('textarea[name="text"]')?.focus();
     }
   };
-  // The project page's New task link lands here: ?new=1 opens the form, and into=<id> names the
-  // project its issues are filed under. into is not project, which filters the list.
-  if (params.get("new") === "1") {
-    addTask.click();
-    const into = params.get("into");
-    if (into) void prefillTaskProject(taskForm, into, get);
-  }
   // The advanced path, behind More beside New task: a room tied to no issue, driven by you.
   const more = moreMenu(() => {
     taskForm.hidden = true;
     addTask.setAttribute("aria-expanded", "false");
+    syncURL();
     form.hidden = false;
     form.querySelector("select")?.focus();
   });
@@ -337,6 +333,7 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
 
   let seq = 0; // a slow answer to an older filter never overwrites a newer one
   let countFor = resolved.repo ?? ""; // the repository filter closedN counts for
+  let into = ""; // the project ?into= names, until the form has read it
   const syncURL = () => {
     if (typeof history === "undefined" || typeof location === "undefined") return;
     const p = new URLSearchParams();
@@ -350,10 +347,25 @@ export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, fil
     if (project) p.set("project", project);
     const qv = search.value.trim();
     if (qv) p.set("q", qv);
+    // The open form is part of the address: a reload, Back or a sign-in comes back to it.
+    if (!taskForm.hidden) p.set("new", "1");
+    if (into) p.set("into", into);
     const qs = p.toString();
     const next = qs ? `${location.pathname}?${qs}${location.hash}` : `${location.pathname}${location.hash}`;
     try { history.replaceState(null, "", next); } catch { /* non-browser or restricted origin */ }
   };
+  // The project page's New task link lands here: ?new=1 opens the form, and into=<id> names the
+  // project its issues are filed under, which the form's draft then keeps. into is not project,
+  // which filters the list.
+  if (params.get("new") === "1") {
+    into = params.get("into") ?? "";
+    addTask.click();
+    if (into) void prefillTaskProject(taskForm, into, get).then((read) => {
+      if (!read) return;
+      into = "";
+      syncURL();
+    });
+  }
   // refetch reads the list under the filters the page shows; it resolves whether it read one. The
   // closed view's own rows are its count; the default view asks for one only on a new repository.
   const refetch = async (): Promise<boolean> => {
```

- [ ] **Step 4: Build, then run them and see them pass**

```bash
(cd web && npm run build && npx tsc --noEmit && npx vitest run)
```

Expected: no type error, `Tests  2283 passed | 9 skipped`.

- [ ] **Step 5: Commit**

```bash
git add web/DESIGN.md web/src/newtask.ts web/src/view.ts web/test/newtask.test.ts web/test/view.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): keep New task's draft and open state over a reload"
```

- [ ] **Open PR 10:** run `task check`, push `fix/web-keep-work`, and open it with the title `fix(web): lose nothing when the session or the page ends`.
