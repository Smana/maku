// SPDX-License-Identifier: Apache-2.0

import { mountApprovalMemory } from "./approval-memory";
import { fetchRoomctl } from "./dashboards";
import { mountInstallBanner } from "./install-banner";
import { mountProject, mountProjects, projectRoute } from "./projects";
import { openRoom } from "./open-room";
import { mountPlan, planRoute } from "./plan-page";
import { mountRoom } from "./room";
import { isRoutines, mountRoutines } from "./routines";
import { canonicalPath, isSettings, learningHref, mountSettings, settingsFrame } from "./settings";
import { initTheme } from "./theme";
import { listRooms } from "./view";
import { mountWorkflows } from "./workflows-page";

const app = document.getElementById("app")!;

// The platform's theme, before anything paints: light by default, dark when the
// user chose it or follows a dark OS (theme.ts, the app-wizard's contract).
const theme = initTheme();

// Legacy /settings* bookmarks redirect client-side to canonical /system and /policies* routes.
const redirected = canonicalPath(location.pathname);
const pathname = redirected ?? location.pathname;
if (redirected) {
  try {
    history.replaceState(history.state, "", `${redirected}${location.search}${location.hash}`);
  } catch { /* non-URL environment */ }
}

const m = pathname.match(/^\/r\/([a-z2-7]{8})$/);
const project = projectRoute(pathname);
const plan = planRoute(pathname);
// The install's unsafe settings, on the rooms list and every section page (the room has its own
// per-run "Not sandboxed" banner).
if (!m) void mountInstallBanner(app, fetch);
if (m) {
  const setup = fetchRoomctl(fetch);
  void openRoom(app, m[1], theme, (get) => mountRoom(app, m[1], theme, {
    get,
    dashboards: () => setup.then((s) => s.dashboards),
    roomActs: () => setup.then((s) => s.roomActs),
    githubApprove: () => setup.then((s) => s.githubApprove),
  }));
}
// Approval memory is a Policies tab: the same header and tabs, its own page in main.
else if (pathname === "/policies/approval-memory") mountApprovalMemory(settingsFrame(app, "Approval memory", "/policies/approval-memory", theme, fetch), fetch);
else if (pathname === "/learning") location.replace(learningHref(location.search));
else if (isRoutines(pathname)) void mountRoutines(app, pathname, fetch, theme, location.search);
else if (isSettings(pathname)) void mountSettings(app, pathname, fetch, theme);
else if (pathname === "/workflows") void mountWorkflows(app, fetch, theme);
else if (project) void (project.id === undefined ? mountProjects(app, fetch, theme) : mountProject(app, project.id, fetch, theme));
else if (plan) void mountPlan(app, plan, fetch, theme);
else void listRooms(app, fetch, {}, theme);
