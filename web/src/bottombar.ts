// SPDX-License-Identifier: Apache-2.0

// A phone's navigation: a bar at the foot of the page with Rooms and how many of them need you,
// Routines, Repositories, and More for the rest. app.css shows it at 640 px and below, where it takes the
// place of the header's own links.

import { api } from "./api";
import { mountBell } from "./bell";
import { disclosure } from "./disclosure";
import { button, el } from "./controls";
import { icon } from "./icons";
import { plural } from "./format";
import { mountNavLinks, mountSystemLink, type NavSection } from "./settingslink";
import { mountThemeButton, type ThemeController } from "./theme";

const PHONE = "(max-width: 640px)";

export const onPhone = (): boolean => typeof matchMedia === "function" && matchMedia(PHONE).matches;

// oncePhone runs f once, now or when the window first gets as narrow as a phone.
function oncePhone(f: () => void): void {
  if (typeof matchMedia !== "function") return;
  const q = matchMedia(PHONE);
  if (q.matches) return f();
  q.addEventListener?.("change", () => f(), { once: true });
}

// countNeeds puts on link how many things need the reader, read once per page and only on a phone; a
// broker that cannot say leaves it without a count. It returns what sets a newer count.
export function countNeeds(link: HTMLElement, get: typeof fetch = fetch): (n: number) => void {
  let newer = false;
  const show = (n: number) => {
    link.querySelector(":scope > .bottom-count")?.remove();
    if (n === 0) return;
    const badge = el("span", { className: "bottom-count" });
    const seen = el("span", { textContent: n > 99 ? "99+" : String(n) });
    seen.setAttribute("aria-hidden", "true");
    badge.append(seen, el("span", { className: "sr-only", textContent: `, ${plural(n, "needs you", "need you")}` }));
    link.append(badge);
  };
  oncePhone(() => void (async () => {
    try {
      const r = await api("/api/needs", {}, get);
      if (r.ok && !newer) show(((await r.json()) as { items?: unknown[] }).items?.length ?? 0);
    } catch { /* no count */ }
  })());
  return (n) => { newer = true; show(n); };
}

// mountRoomBack is a room's way back on a phone, in its top bar: the bottom bar is not there, so the
// composer keeps the foot of the page (app.css shows it at 640 px and below).
export function mountRoomBack(header: HTMLElement, get: typeof fetch = fetch): (n: number) => void {
  const link = el("a", { className: "room-back", href: "/" });
  link.append(icon("back"), el("span", { textContent: "Rooms" }));
  header.append(link);
  return countNeeds(link, get);
}

// mountBottomBar appends the bar to host. 
export function mountBottomBar(host: HTMLElement, current: NavSection, get: typeof fetch = fetch, theme?: ThemeController): HTMLElement {
  const bar = el("nav", { className: "bottom-bar" });
  bar.setAttribute("aria-label", "Primary");
  const panel = el("div", { className: "bottom-more" });
  const more = button("", "bottom-more", () => {});
  more.append(icon("more"), el("span", { textContent: "More" }));
  const { rooms, projects, routines, policies } = mountNavLinks(bar, current, get);
  panel.append(projects);
  const system = mountSystemLink(panel, "/system", current === "system");
  system.append(el("span", { textContent: "System" }));
  mountBell(panel, get);
  if (theme) mountThemeButton(panel, theme);
  bar.append(rooms, routines, policies, more, panel);
  if (current === "projects" || current === "system") more.setAttribute("aria-current", "true");
  disclosure(more, panel);
  host.append(bar);
  countNeeds(rooms, get);
  return bar;
}
