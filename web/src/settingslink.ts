// SPDX-License-Identifier: Apache-2.0

// The primary navigation, System utility link, and skip link shared across page headers:
// Rooms · Projects · Routines · Policies · Learning plus the always-visible System gear icon,
// driven by a single GET /api/install capability probe on the 16×16 1.5 px icon grid.

import { icon } from "./icons";
import { cachedCapabilities, fetchInstall, type InstallCapabilities } from "./install-banner";

export type NavSection = "rooms" | "projects" | "routines" | "policies" | "learning" | "system";

// ensureSkipLink prepends a skip-to-main link as the first child of document.body if none exists.
export function ensureSkipLink(targetId = "main"): void {
  if (!document.body || document.body.querySelector(".skip-link")) return;
  const a = document.createElement("a");
  a.className = "skip-link";
  a.href = `#${targetId}`;
  a.textContent = "Skip to main content";
  document.body.prepend(a);
}

// ensureSkipTo adds a skip link after the page's skip links, once per id: "Skip to the transcript".
// after names the link it follows instead of the last one. Its click focuses what target returns, when there is one, and leaves the URL alone (the room page
// reads its hash); a page mounted again takes the link over with its own target.
export function ensureSkipTo(id: string, text: string, target: () => HTMLElement | null | undefined, after?: string): HTMLAnchorElement {
  const links = [...document.body.querySelectorAll<HTMLAnchorElement>(":scope > a.skip-link")];
  let a = links.find((l) => l.getAttribute("href") === `#${id}`);
  if (!a) {
    a = document.createElement("a");
    a.className = "skip-link";
    a.href = `#${id}`;
    const prev = links.find((l) => l.getAttribute("href") === `#${after}`) ?? links.at(-1);
    if (prev) prev.after(a);
    else document.body.prepend(a);
  }
  a.textContent = text;
  a.onclick = (e) => {
    const t = target();
    if (!t) return;
    e.preventDefault();
    t.focus();
  };
  return a;
}

function navItem(cls: string, href: string, iconName: "rooms" | "folder" | "clock" | "shield" | "book", text: string, current: boolean, visible: boolean): HTMLAnchorElement {
  const a = document.createElement("a");
  a.className = cls;
  a.href = href;
  a.hidden = !visible;
  const label = document.createElement("span");
  label.textContent = text;
  a.append(icon(iconName), label);
  if (current) a.setAttribute("aria-current", "page");
  return a;
}

// mountSystemLink appends the compact System gear icon link beside the theme toggle,
// always visible regardless of which optional capabilities are enabled.
export function mountSystemLink(host: HTMLElement, href = "/system", current = false): HTMLAnchorElement {
  const a = document.createElement("a");
  a.className = "system-link";
  a.href = href;
  a.setAttribute("aria-label", "System");
  a.title = "System";
  a.append(icon("gear"));
  if (current) a.setAttribute("aria-current", "page");
  host.append(a);
  return a;
}

function applyCapabilities(
  caps: InstallCapabilities,
  current: NavSection,
  projects: HTMLAnchorElement,
  routines: HTMLAnchorElement,
  policies: HTMLAnchorElement,
  learning: HTMLAnchorElement,
): void {
  if (current !== "projects") projects.hidden = !caps.projects;
  if (current !== "routines") routines.hidden = !caps.routines;
  const hasPolicies = Boolean(caps.policies || caps.approvalMemory);
  if (current !== "policies") policies.hidden = !hasPolicies;
  if (!caps.policies && caps.approvalMemory) policies.href = "/policies/approval-memory";
  else if (caps.policies) policies.href = "/policies";
  // Learning holds two tabs with their own switches: Lessons (learning.enabled) and Skills (a
  // factory). Skills alone still reaches the page, on its own tab, so a stopped skill can be resumed.
  if (current !== "learning") learning.hidden = !(caps.learning || caps.skills);
  learning.href = !caps.learning && caps.skills ? "/learning?tab=skills" : "/learning";
}

// NavLinks are the five destinations, each hidden while the install does not serve it.
export type NavLinks = Record<"rooms" | "projects" | "routines" | "policies" | "learning", HTMLAnchorElement>;

// mountNavLinks builds the five links for nav to place: the active section marked with
// aria-current="page" and visible even if its probe fails, the optional ones seeded synchronously from
// sessionStorage when available and reconciled from GET /api/install. nav carries data-pending until
// the install answers.
export function mountNavLinks(nav: HTMLElement, current: NavSection, get: typeof fetch = fetch): NavLinks {
  const rooms = navItem("rooms-link", "/", "rooms", "Rooms", current === "rooms", true);
  const projects = navItem("projects-link", "/projects", "folder", "Projects", current === "projects", current === "projects");
  const routines = navItem("routines-link", "/routines", "clock", "Routines", current === "routines", current === "routines");
  const policies = navItem("policies-link", "/policies", "shield", "Policies", current === "policies", current === "policies");
  const learning = navItem("learning-link", "/learning", "book", "Learning", current === "learning", current === "learning");

  const cached = cachedCapabilities(get);
  if (cached) applyCapabilities(cached, current, projects, routines, policies, learning);

  // Until the install answers, the links that depend on it keep their place unseen (app.css): appearing
  // one by one they wrapped the row and dropped the page.
  nav.toggleAttribute("data-pending", !cached);
  void fetchInstall(get).then((info) => {
    nav.removeAttribute("data-pending");
    const caps = info?.capabilities;
    if (!caps) return;
    applyCapabilities(caps, current, projects, routines, policies, learning);
  });
  return { rooms, projects, routines, policies, learning };
}

// mountPrimaryNav mounts the five in fixed order inside a Primary landmark, for a page's header.
export function mountPrimaryNav(host: HTMLElement, current: NavSection, get: typeof fetch = fetch): HTMLElement {
  const nav = document.createElement("nav");
  nav.className = "primary-nav";
  nav.setAttribute("aria-label", "Primary");
  const { rooms, projects, routines, policies, learning } = mountNavLinks(nav, current, get);
  nav.append(rooms, projects, routines, policies, learning);
  host.append(nav);
  return nav;
}
