// SPDX-License-Identifier: Apache-2.0

// The page shell every page but the room has: the skip link, the header (brand, title, primary
// navigation, System link, theme button), an optional breadcrumb, a section's tabs, the page's one
// sentence with its docs link, and an empty main.

import { mountBottomBar } from "./bottombar";
import { mountBell } from "./bell";
import { mountBrand } from "./brand";
import { trackPinned } from "./pinned";
import type { Intro } from "./intros";
import { outLink } from "./links";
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
  tabs?: HTMLElement;         // the section's tabs, on the header band
  intro?: Intro;              // the sentence under the title, and its docs link
  bottomBar?: boolean;        // false leaves a phone without its bar of links: the page has its own way back
  action?: HTMLElement;       // the page's one primary act, in the title row at every width
}

// breadcrumb is the trail above a title; its last step is the current page.
export function breadcrumb(items: [label: string, href?: string][]): HTMLElement {
  const nav = document.createElement("nav");
  nav.className = "breadcrumb";
  nav.setAttribute("aria-label", "Breadcrumb");
  items.forEach(([label, href], i) => {
    const step = document.createElement(href ? "a" : "span");
    step.textContent = label;
    if (step instanceof HTMLAnchorElement) step.href = href!;
    else step.setAttribute("aria-current", "page");
    if (i === items.length - 1) { nav.append(step); return; }
    // A step and its slash wrap together: no line ends or starts with a lone "/".
    const pair = document.createElement("span");
    pair.className = "breadcrumb-step";
    const sep = document.createElement("span");
    sep.className = "breadcrumb-sep";
    sep.textContent = "/";
    sep.setAttribute("aria-hidden", "true");
    pair.append(step, sep);
    nav.append(pair);
  });
  return nav;
}

// tabTitle is a page's browser tab: the page, then Maku, and first how many things need you.
export const tabTitle = (page: string, needs = 0): string => `${needs > 0 ? `(${needs}) ` : ""}${page} \u00b7 Maku`;

// What a page fills in: main is empty and the page's own, to class and to fill.
export interface Shell { header: HTMLElement; main: HTMLElement }

// mountShell replaces app's children with the page header (the breadcrumb when crumbs are given,
// the brand, the h1, the primary nav, the System link, the theme button) and an empty main
// element, then a phone's bottom bar, makes sure the page has its skip link to main, and returns both. The breadcrumb is the
// header's first child, so that it reads above the title and survives whatever the page does to
// main. The tab's title is the page's; a page that counts what needs you sets it again (tabTitle).
export function mountShell(app: HTMLElement, opts: ShellOptions): Shell {
  document.title = tabTitle(opts.title);
  ensureSkipLink("main");
  const header = document.createElement("header");
  header.className = "page-header";
  if (opts.crumbs?.length) header.append(breadcrumb(opts.crumbs.map((c): [string, string?] => [c.label, c.href])));
  mountBrand(header);
  const h1 = document.createElement("h1");
  h1.className = "page-title";
  h1.textContent = opts.title;
  header.append(h1);
  if (opts.action) {
    opts.action.classList.add("page-action");
    header.append(opts.action);
  }
  const headerActions = document.createElement("div");
  headerActions.className = "header-actions";
  mountPrimaryNav(headerActions, opts.section, opts.get);
  mountSystemLink(headerActions, "/system", opts.section === "system");
  mountBell(headerActions, opts.get);
  if (opts.theme) mountThemeButton(headerActions, opts.theme);
  header.append(headerActions);
  const main = document.createElement("main");
  main.id = "main";
  const above: HTMLElement[] = opts.tabs ? [header, opts.tabs] : [header];
  if (opts.intro) {
    const p = document.createElement("p");
    p.className = "page-intro";
    p.append(`${opts.intro.text} `, outLink("Docs", opts.intro.docs));
    above.push(p);
  }
  app.replaceChildren(...above, main);
  // The bar carries the header's links on a phone, so the header drops its own there (app.css).
  const bar = opts.bottomBar === false ? undefined : mountBottomBar(app, opts.section, opts.get, opts.theme);
  header.toggleAttribute("data-bar", !!bar);
  trackPinned({ header, dock: bar });
  return { header, main };
}
