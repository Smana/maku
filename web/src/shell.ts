// SPDX-License-Identifier: Apache-2.0

// The page shell the Rooms list and the project pages share: the skip link, the header (brand,
// title, primary navigation, System link, theme button), an optional breadcrumb and an empty main.
// Routines, Policies, Learning, System and the room page build their own headers.

import { mountBrand } from "./brand";
import { trackPinned } from "./pinned";
import { breadcrumb } from "./settings";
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
}

// What a page fills in: main is empty and the page's own, to class and to fill.
export interface Shell { header: HTMLElement; main: HTMLElement }

// mountShell replaces app's children with the page header (the breadcrumb when crumbs are given,
// the brand, the h1, the primary nav, the System link, the theme button) and an empty main
// element, makes sure the page has its skip link to main, and returns both. The breadcrumb is the
// header's first child, so that it reads above the title and survives whatever the page does to
// main. The tab's title is the page's to set.
export function mountShell(app: HTMLElement, opts: ShellOptions): Shell {
  ensureSkipLink("main");
  const header = document.createElement("header");
  header.className = "page-header";
  if (opts.crumbs?.length) header.append(breadcrumb(opts.crumbs.map((c): [string, string?] => [c.label, c.href])));
  mountBrand(header);
  const h1 = document.createElement("h1");
  h1.className = "page-title";
  h1.textContent = opts.title;
  header.append(h1);
  const headerActions = document.createElement("div");
  headerActions.className = "header-actions";
  mountPrimaryNav(headerActions, opts.section, opts.get);
  mountSystemLink(headerActions, "/system", opts.section === "system");
  if (opts.theme) mountThemeButton(headerActions, opts.theme);
  header.append(headerActions);
  const main = document.createElement("main");
  main.id = "main";
  app.replaceChildren(header, main);
  trackPinned({ header });
  return { header, main };
}
