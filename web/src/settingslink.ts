// SPDX-License-Identifier: Apache-2.0

// The primary navigation and skip link shared across page headers: Rooms, Routines,
// Learning and Settings in one consistent order, on the 16×16 1.5 px icon grid.

import { api } from "./api";
import { icon } from "./icons";

export type NavSection = "rooms" | "routines" | "learning" | "settings";

// ensureSkipLink prepends a skip-to-main link as the first child of document.body if none exists.
export function ensureSkipLink(targetId = "main"): void {
  if (!document.body || document.body.querySelector(".skip-link")) return;
  const a = document.createElement("a");
  a.className = "skip-link";
  a.href = `#${targetId}`;
  a.textContent = "Skip to main content";
  document.body.prepend(a);
}

// mountSettingsLink appends the link to host, hidden until the settings API proves the feature is on
// and the caller maintains a repository (unless alwaysVisible is set for the active page).
export function mountSettingsLink(host: HTMLElement, href = "/settings", get: typeof fetch = fetch, alwaysVisible = false): HTMLAnchorElement {
  const a = document.createElement("a");
  a.className = "settings-link";
  a.href = href;
  a.hidden = !alwaysVisible;
  const label = document.createElement("span");
  label.textContent = "Settings";
  a.append(icon("gear"), label);
  host.append(a);
  if (alwaysVisible) return a;
  // The settings are a maintainer's: an empty maintains list hides the gear. A factory that does not
  // say (no maintains) shows it, as before.
  void api("/api/policy/repositories", {}, get)
    .then(async (r) => {
      if (!r.ok) {
        a.hidden = true;
        return;
      }
      const body = (await r.json().catch(() => ({}))) as { maintains?: string[] | null };
      a.hidden = Array.isArray(body.maintains) && body.maintains.length === 0;
    })
    .catch(() => { a.hidden = true; });
  return a;
}

// mountRoutinesLink appends a top-level Routines link beside Settings, hidden until /api/routines answers ok.
export function mountRoutinesLink(host: HTMLElement, href = "/routines", get: typeof fetch = fetch, alwaysVisible = false): HTMLAnchorElement {
  const a = document.createElement("a");
  a.className = "routines-link";
  a.href = href;
  a.hidden = !alwaysVisible;
  const label = document.createElement("span");
  label.textContent = "Routines";
  a.append(icon("clock"), label);
  host.append(a);
  if (alwaysVisible) return a;
  void api("/api/routines", {}, get).then((r) => { a.hidden = !r.ok; }).catch(() => { a.hidden = true; });
  return a;
}

// mountLearningLink appends a quiet top-level Learning link, hidden until /api/learning answers ok.
export function mountLearningLink(host: HTMLElement, href = "/learning", get: typeof fetch = fetch, alwaysVisible = false): HTMLAnchorElement {
  const a = document.createElement("a");
  a.className = "learning-nav-link";
  a.href = href;
  a.hidden = !alwaysVisible;
  const label = document.createElement("span");
  label.textContent = "Learning";
  a.append(icon("book"), label);
  host.append(a);
  if (alwaysVisible) return a;
  void api("/api/learning", {}, get).then((r) => { a.hidden = !r.ok; }).catch(() => { a.hidden = true; });
  return a;
}

// mountPrimaryNav mounts the four top-level destinations in fixed order inside a Primary landmark,
// marking the active section with aria-current="page" and keeping it visible even if its probe fails.
export function mountPrimaryNav(host: HTMLElement, current: NavSection, get: typeof fetch = fetch): HTMLElement {
  const nav = document.createElement("nav");
  nav.className = "primary-nav";
  nav.setAttribute("aria-label", "Primary");

  const rooms = document.createElement("a");
  rooms.className = "rooms-link";
  rooms.href = "/";
  const roomsLabel = document.createElement("span");
  roomsLabel.textContent = "Rooms";
  rooms.append(icon("rooms"), roomsLabel);
  if (current === "rooms") rooms.setAttribute("aria-current", "page");
  nav.append(rooms);

  const routines = mountRoutinesLink(nav, "/routines", get, current === "routines");
  if (current === "routines") routines.setAttribute("aria-current", "page");

  const learning = mountLearningLink(nav, "/learning", get, current === "learning");
  if (current === "learning") learning.setAttribute("aria-current", "page");

  const settings = mountSettingsLink(nav, "/settings", get, current === "settings");
  if (current === "settings") settings.setAttribute("aria-current", "page");

  host.append(nav);
  return nav;
}
