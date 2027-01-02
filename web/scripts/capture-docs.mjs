// SPDX-License-Identifier: Apache-2.0

// capture-docs.mjs: the Web UI screenshots the docs and maku.build show, recaptured from a
// running install in both themes, into docs/assets/web-ui/<name>-<light|dark>.png.
//
//   PLAYWRIGHT_MODULES=/path/to/node_modules [CHROME_PATH=/usr/bin/chromium] \
//   MAKU_URL=https://rooms.example.com [MAKU_TOKEN_FILE=~/.config/maku/token.json] \
//     node web/scripts/capture-docs.mjs [name ...]
//
// It signs in as you: the access token `maku login` saved is sent as a bearer header, read from
// the file and never put on argv. Run `maku login` first if it has expired. With names, only
// those shots are taken. The rooms, policies and routines shown are whatever the install holds:
// pick a moment when a run is live and a task has merged recently. The terminal setup names the
// install, so that picture shows example values in its place.

import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";

const modules = process.env.PLAYWRIGHT_MODULES;
if (!modules) throw new Error("set PLAYWRIGHT_MODULES to a node_modules holding playwright or playwright-core");
const req = createRequire(join(modules, "noop.js"));
let chromium;
try { ({ chromium } = req("playwright")); } catch { ({ chromium } = req("playwright-core")); }

const base = (process.env.MAKU_URL ?? "").replace(/\/$/, "");
if (!base.startsWith("https://")) throw new Error("set MAKU_URL to the install's https:// rooms URL");
const tokenFile = process.env.MAKU_TOKEN_FILE ?? join(homedir(), ".config/maku/token.json");
const token = JSON.parse(readFileSync(tokenFile, "utf8")).access_token;
if (!token) throw new Error(`no access_token in ${tokenFile}: run maku login`);

const out = resolve(dirname(fileURLToPath(import.meta.url)), "../../docs/assets/web-ui");
mkdirSync(out, { recursive: true });

const desktop = { width: 1280, height: 800 };
const phone = { width: 390, height: 844 };
const settle = (page, ms = 1500) => page.waitForLoadState("networkidle").then(() => page.waitForTimeout(ms));

// The room list, read by the page (its fetch carries the header and trusts the install's CA, and a
// failure never prints the header the way Playwright's request log would).
async function rooms(page, closed = false) {
  return page.evaluate(async (c) => {
    const r = await fetch(c ? "/api/rooms?closed=1" : "/api/rooms");
    if (!r.ok) throw new Error(`GET /api/rooms: ${r.status}`);
    return r.json();
  }, closed);
}

// Room picks: a live room, else the newest room; and the newest merged task.
async function pickRoom(page, kind) {
  const byNewest = (list) => [...list].sort((a, b) => (b.lastEventAt ?? "").localeCompare(a.lastEventAt ?? ""));
  const open = byNewest(await rooms(page, false));
  const all = byNewest([...open, ...(await rooms(page, true))]);
  if (kind === "live") {
    // "live": a running room, else one waiting on someone, else any that has not ended, else newest merged/closed.
    const want = ["running", "waiting"].map((k) => open.find((r) => r.status?.kind === k)).find(Boolean)
      ?? open.find((r) => r.status?.kind !== "done")
      ?? open[0]
      ?? all.find((r) => /merged/i.test(r.status?.text ?? ""))
      ?? all[0];
    return want.id;
  }
  const want = all.find((r) => /merged/i.test(r.status?.text ?? ""))
    ?? all.find((r) => r.state === "done" && r.pr);
  return (want ?? all[0]).id;
}

// Project pick: first open project (preferring one spanning multiple repositories or with open work).
async function pickProject(page) {
  const list = await page.evaluate(async () => {
    const r = await fetch("/api/projects");
    if (!r.ok) throw new Error(`GET /api/projects: ${r.status}`);
    return r.json();
  });
  const open = list.filter((p) => p.state === "open");
  const want = open.find((p) => (p.repositories ?? 0) > 1) ?? open[0] ?? list[0];
  if (!want) throw new Error("GET /api/projects: no projects available");
  return want.id;
}

// The terminal setup names this install: its address and ids stay out of a public picture. The page may
// redraw the text at any time, so they are replaced right before the shot and looked for right after it.
const example = (page) => page.evaluate((origin) => {
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n; (n = walk.nextNode());) {
    n.data = n.data.replaceAll(origin, "https://rooms.example.com")
      .replace(/(--issuer )\S+/, "$1https://auth.example.com").replace(/(--(?:client|project)-id )\S+/g, "$1123456789012345678");
  }
}, base);
async function onlyExamples(page) {
  const text = await page.evaluate(() => document.body.innerText);
  if (!text.includes("--url https://rooms.example.com") || text.includes(new URL(base).host)
    || /--issuer (?!https:\/\/auth\.example\.com)|-id (?!123456789012345678)/.test(text)) throw new Error("cli-setup: the install's own values may be in the picture");
}

// Each shot: where to go, the window, whether the whole page or the window, and what to do first.
const shots = [
  { name: "rooms", path: "/", view: desktop, before: async (p) => {
    const empty = await p.locator("text=No open rooms").count();
    if (empty) {
      await p.locator('input[name="view"][value="closed"]').click();
      await settle(p, 1000);
    }
  } },
  { name: "new-task", path: "/?new=1", view: desktop, before: async (p) => {
    await p.fill("textarea[name=text]", "Add a --json flag to the status command so scripts can read it");
  } },
  { name: "room", room: "live", view: desktop },
  { name: "room-fold", room: "merged", view: desktop },
  { name: "room-run-view", room: "merged", view: desktop, before: async (p) => {
    await p.locator(".rail-node .rail-button", { hasText: "implementer" }).filter({ hasText: "✓" }).last().click();
    await settle(p, 2500); // the folds above it finish loading first, or they push it down after the scroll
    // The run view opens under the room's folds: bring its All runs bar up under the pinned header.
    await p.evaluate(() => {
      const v = document.querySelector(".run-view");
      const pinned = document.querySelector("header")?.getBoundingClientRect().bottom ?? 0;
      if (v) window.scrollBy(0, v.getBoundingClientRect().top - pinned - 12);
    });
    await p.mouse.move(0, 0);
    await p.waitForTimeout(1500);
  } },
  { name: "room-phone", room: "live", view: phone, scale: 2 },
  { name: "cli-setup", path: "/", view: desktop, mask: true, before: async (p) => {
    const fold = p.locator("details", { hasText: "Use maku from your terminal" }).last();
    await fold.locator("summary").click();
    await fold.scrollIntoViewIfNeeded();
    await p.evaluate(() => window.scrollBy(0, 120));
  } },
  { name: "merge-policies-1280", path: "/policies", view: desktop, full: true, before: async (p) => {
    await p.waitForFunction(() => !document.body.innerText.includes("Reading evidence"), { timeout: 15000 }).catch(() => {});
    await p.waitForTimeout(500);
  } },
  { name: "merge-policies-390", path: "/policies", view: phone, full: true, before: async (p) => {
    await p.waitForFunction(() => !document.body.innerText.includes("Reading evidence"), { timeout: 15000 }).catch(() => {});
    await p.waitForTimeout(500);
  } },
  { name: "policy-repository-1280", path: "/policies/Smana/headlamp-crossplane-trace", view: desktop, clip: 1400 },
  { name: "approval-memory-1280", path: "/policies/approval-memory", view: desktop, full: true },
  { name: "routines-overview-1280", path: "/routines", view: desktop, full: true },
  { name: "routines-catalog-1280", path: "/routines/catalog", view: desktop, full: true },
  { name: "routine-detail-1280", path: "/routines/Smana/headlamp-crossplane-trace/doc-drift", view: desktop, full: true },
  { name: "routines-configurator-1280", path: "/routines/Smana/headlamp-crossplane-trace/doc-drift/edit", view: desktop, full: true },
  { name: "skills-1280", path: "/policies/Smana/cloud-native-ref?tab=skills", view: desktop, full: true, wait: 9000 },
  { name: "skill-detail-1280", path: "/policies/Smana/cloud-native-ref?tab=skills", view: desktop, clip: 1400, wait: 9000, before: async (p) => {
    await p.locator("a[href*='skill=']").first().click();
    await settle(p);
  } },
  { name: "suggestions-1280", path: "/policies/Smana/cloud-native-ref?tab=suggestions", view: desktop, full: true, wait: 4000 },
  { name: "settings-env-1280", path: "/system", view: desktop },
  { name: "workflows-1280", path: "/workflows", view: desktop, full: true },
  { name: "project-detail-1280", project: true, view: desktop, full: true },
];

const only = new Set(process.argv.slice(2));
const browser = await chromium.launch({ executablePath: process.env.CHROME_PATH });
try {
  for (const theme of ["light", "dark"]) {
    for (const s of shots) {
      if (only.size && !only.has(s.name)) continue;
      const ctx = await browser.newContext({
        viewport: s.view, deviceScaleFactor: s.scale ?? 1,
        extraHTTPHeaders: { Authorization: `Bearer ${token}` },
        colorScheme: theme, reducedMotion: "reduce",
      });
      await ctx.addInitScript((t) => localStorage.setItem("app-wizard:theme", t), theme);
      const page = await ctx.newPage();
      if (!s.path) await page.goto(base + "/", { waitUntil: "networkidle" });
      const path = s.path ?? (s.project ? `/projects/${await pickProject(page)}` : `/r/${await pickRoom(page, s.room)}`);
      await page.goto(base + path, { waitUntil: "networkidle" });
      await settle(page, s.wait ?? 1500);
      if (s.before) await s.before(page);
      const file = join(out, `${s.name}-${theme}.png`);
      if (s.full || s.clip) { // a window as tall as the page: a full-page shot leaves pinned bars in its middle
        const tall = await page.evaluate(() => document.documentElement.scrollHeight);
        await page.setViewportSize({ width: s.view.width, height: Math.max(s.view.height, Math.min(tall, s.clip ?? tall)) });
        await page.waitForTimeout(500);
      }
      if (s.mask) await example(page);
      const png = await page.screenshot();
      if (s.mask) await onlyExamples(page);
      writeFileSync(file, png);
      console.log(`${s.name}-${theme}.png  ${path}`);
      await ctx.close();
    }
  }
} finally {
  await browser.close();
}
