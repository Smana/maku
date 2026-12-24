// SPDX-License-Identifier: Apache-2.0

// A phone's navigation: a bar at the foot of the page with Rooms and how many of them need you,
// Routines, Policies, and More for the rest. app.css shows it at 640 px and below, where it takes the
// place of the header's own links.

import { api } from "./api";
import { disclosure } from "./disclosure";
import { button, el } from "./controls";
import { icon } from "./icons";
import { plural } from "./format";
import { mountNavLinks, mountSystemLink, type NavSection } from "./settingslink";
import { mountThemeButton, type ThemeController } from "./theme";

const PHONE = "(max-width: 640px)";

// onPhone runs f once, now or when the window first gets as narrow as a phone.
function onPhone(f: () => void): void {
  if (typeof matchMedia !== "function") return;
  const q = matchMedia(PHONE);
  if (q.matches) return f();
  q.addEventListener?.("change", () => f(), { once: true });
}

// mountBottomBar appends the bar to host. The count is read once per page, and only on a phone; a
// broker that cannot say, or serves no needs, leaves the bar without one.
export function mountBottomBar(host: HTMLElement, current: NavSection, get: typeof fetch = fetch, theme?: ThemeController): HTMLElement {
  const bar = el("nav", { className: "bottom-bar" });
  bar.setAttribute("aria-label", "Primary");
  const panel = el("div", { className: "bottom-more" });
  const more = button("", "bottom-more", () => {});
  more.append(icon("more"), el("span", { textContent: "More" }));
  const { rooms, projects, routines, policies, learning } = mountNavLinks(bar, current, get);
  panel.append(projects, learning);
  const system = mountSystemLink(panel, "/system", current === "system");
  system.append(el("span", { textContent: "System" }));
  if (theme) mountThemeButton(panel, theme);
  bar.append(rooms, routines, policies, more, panel);
  if (current === "projects" || current === "learning" || current === "system") more.setAttribute("aria-current", "true");
  disclosure(more, panel);
  host.append(bar);
  onPhone(() => void (async () => {
    try {
      const r = await api("/api/needs", {}, get);
      if (!r.ok) return;
      const n = ((await r.json()) as { items?: unknown[] }).items?.length ?? 0;
      if (n === 0) return;
      const badge = el("span", { className: "bottom-count" });
      const seen = el("span", { textContent: n > 99 ? "99+" : String(n) });
      seen.setAttribute("aria-hidden", "true");
      badge.append(seen, el("span", { className: "sr-only", textContent: `, ${plural(n, "needs you", "need you")}` }));
      rooms.append(badge);
    } catch { /* no count */ }
  })());
  return bar;
}
