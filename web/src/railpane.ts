// SPDX-License-Identifier: Apache-2.0

// The room body with its rail: the conversation's regions beside the run rail, the dots button
// and the drawer a narrow screen opens. room.ts and the offline preview mount it the same way.

import { chip, isLive, personaLabel, tone } from "./flow";
import { icon } from "./icons";
import { mountRail, type MergeMode, type PR, type Rail, type RailHandlers } from "./rail";
import type { Flow } from "./summary";

// stripItem says one step of the path as a glyph and a word: the glyph is text, so the strip reads
// without colour, and the word goes to the accessible name. ✗ is the rail's own mark for a run that
// did not land (flow.ts chip), – one that ended with no outcome.
function stripItem(f: Flow, i: number): { who: string; role: string; glyph: string; word: string; st: string } {
  const n = f.nodes[i];
  if (!n) { const g = f.ghosts![i - f.nodes.length]; return { who: personaLabel(g), role: g, glyph: "○", word: "planned", st: "ghost" }; }
  const who = personaLabel(n.persona), role = n.role;
  if (isLive(n)) return { who, role, glyph: "●", word: "running", st: "live" };
  switch (chip(n).kind) {
    case "ok": return { who, role, glyph: "✓", word: "done", st: "done" };
    case "changes": return { who, role, glyph: "✗", word: "changes requested", st: "failed" };
    case "fail": return { who, role, glyph: "✗", word: "failed", st: "failed" };
    case "stop": return { who, role, glyph: "✗", word: "stopped", st: "failed" };
    default: return { who, role, glyph: "–", word: "ended", st: "done" };
  }
}

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

let railTabIds = 0;

export interface RailTeam {
  el: HTMLElement;
  onOpen?: () => void;
}

export interface RailPaneHandlers extends RailHandlers {
  stripBefore?: HTMLElement; // the region the narrow layout's strip stands before; absent, the first
  team?: RailTeam;
}

export interface RailPane {
  body: HTMLElement; // div.room-body: dots, the regions, backdrop, then the rail
  rail: Rail;
  show(flow: Flow | undefined, phase: string, now: number, cursor?: number, queued?: number, merge?: MergeMode, pr?: PR): void;
  // sync re-reads whether the rail has anything to show after the page changed its extras (the
  // run setup): the rail, and below 1100 px its drawer, then appear with no flow too.
  sync(): void;
  // step moves the focus to the previous (-1) or next (1) run on the path, opening the drawer below
  // 1100 px; a node takes the focus, never the view (shortcuts.ts [ and ]). False with no run.
  step(dir: -1 | 1): boolean;
  // closeDrawer closes the narrow-screen modal drawer when open without moving focus.
  closeDrawer(): void;
  // isTeamVisible reports whether the Team panel is active and visible on screen (including open
  // when the rail is a narrow-screen drawer).
  isTeamVisible(): boolean;
  // Team tab helpers (no-ops when no team panel was mounted).
  setTeamCount(n: number): void;
  markTeamUnread(): void;
  openTeam(): void;
  activeTab(): "runs" | "team";
}

// mountRailPane puts regions in order inside the body. h.select is called with the run a node
// picks, after the drawer has closed; h.you goes to the rail as is. When h.team is set, the rail
// hosts accessible Runs | Team tabs and stays visible even with no flow.
export function mountRailPane(h: RailPaneHandlers, ...regions: HTMLElement[]): RailPane {
  const rail = mountRail({ select: (run) => { setOpen(false); h.select(run); }, you: h.you });
  const dots = document.createElement("button");
  dots.type = "button";
  dots.className = "rail-dots";
  dots.setAttribute("aria-label", "Show the task path");
  dots.hidden = true;
  rail.el.id = "task-rail";
  dots.setAttribute("aria-controls", rail.el.id);
  dots.setAttribute("aria-expanded", "false");
  const backdrop = document.createElement("div");
  backdrop.className = "rail-backdrop";
  backdrop.setAttribute("aria-hidden", "true");
  backdrop.hidden = true;
  // The narrow layout, where the rail is a drawer: app.css's breakpoint.
  const narrow = () => typeof matchMedia === "function" && matchMedia("(max-width: 1099.98px)").matches;

  // Optional Runs | Team tabs when a Team panel is provided.
  let tab: "runs" | "team" = "runs";
  let teamCount = 0;
  let teamUnread = false;
  let runsTab: HTMLButtonElement | undefined;
  let teamTab: HTMLButtonElement | undefined;
  let teamTabLabel: HTMLSpanElement | undefined;
  let unreadDot: HTMLSpanElement | undefined;
  let unreadSr: HTMLSpanElement | undefined;
  let runsPanel: HTMLDivElement | undefined;
  let teamPanel: HTMLDivElement | undefined;
  let items: ReturnType<typeof stripItem>[] = [];

  const isTeamVisible = () => Boolean(h.team) && tab === "team" && (!narrow() || rail.el.classList.contains("open"));

  const updateTeamTabText = () => {
    if (!teamTabLabel || !unreadDot || !unreadSr) return;
    teamTabLabel.textContent = teamCount > 0 ? `Team (${teamCount})` : "Team";
    unreadDot.hidden = !teamUnread;
    unreadSr.textContent = teamUnread ? " (unread)" : "";
  };

  const renderDots = () => {
    const unreadCue = () => {
      const dot = document.createElement("span");
      dot.className = "rail-dots-unread";
      dot.setAttribute("aria-hidden", "true");
      return dot;
    };
    if (teamUnread) dots.dataset.teamUnread = "true";
    else delete dots.dataset.teamUnread;
    // The name starts with the strip's own words, so a voice user can say what they see.
    if (items.length) {
      const base = `${items.map((x) => `${x.who} ${x.word}`).join(", ")}: show the task path`;
      dots.setAttribute("aria-label", teamUnread ? `${base}, unread Team messages` : base);
      const nodes: (Node | string)[] = items.flatMap((x, i) => {
        const d = document.createElement("span");
        d.className = "rail-dot";
        d.dataset.tone = tone(x.role);
        d.dataset.state = x.st;
        const g = document.createElement("span");
        g.className = "rail-dot-glyph";
        g.dataset.state = x.st;
        g.textContent = x.glyph;
        // A no-break space keeps a name with its glyph; items wrap at the separators, and
        // .rail-dots' overflow-wrap still breaks a name too long for the line.
        d.append(`${x.who}\u00a0`, g);
        return i ? [" · ", d] : [d];
      });
      if (teamUnread) nodes.push(unreadCue());
      const chev = icon("chevron");
      chev.classList.add("rail-dots-chevron");
      nodes.push(chev);
      dots.replaceChildren(...nodes);
    } else if (h.team) {
      const label = teamCount > 0 ? `Runs & Team (${teamCount})` : "Runs & Team";
      dots.setAttribute("aria-label", teamUnread ? `Show ${label}, unread Team messages` : `Show ${label}`);
      if (teamUnread) dots.replaceChildren(label, unreadCue());
      else dots.textContent = label;
    } else {
      dots.setAttribute("aria-label", "Show the run setup");
      dots.textContent = "Run setup";
    }
  };

  const setOpen = (open: boolean) => {
    const wasOpen = rail.el.classList.contains("open");
    rail.el.classList.toggle("open", open);
    dots.setAttribute("aria-expanded", String(open));
    backdrop.hidden = !open;
    if (open) {
      rail.el.setAttribute("role", "dialog");
      rail.el.setAttribute("aria-modal", "true");
      rail.el.setAttribute("aria-label", h.team ? "Runs and Team" : "Run progress");
      if (!wasOpen && h.team && tab === "team") {
        teamUnread = false;
        updateTeamTabText();
        renderDots();
        h.team.onOpen?.();
      }
    } else {
      rail.el.removeAttribute("role");
      rail.el.removeAttribute("aria-modal");
      rail.el.removeAttribute("aria-label");
    }
  };
  const dismissDrawer = () => {
    setOpen(false);
    dots.focus();
  };
  const drawerClose = document.createElement("button");
  drawerClose.type = "button";
  drawerClose.className = "rail-close";
  drawerClose.textContent = "Close";
  rail.el.prepend(drawerClose);

  const selectTab = (next: "runs" | "team", focusTab = false) => {
    if (!h.team || !runsTab || !teamTab || !runsPanel || !teamPanel) return;
    const changed = tab !== next;
    tab = next;
    const isRuns = next === "runs";
    runsTab.setAttribute("aria-selected", String(isRuns));
    runsTab.tabIndex = isRuns ? 0 : -1;
    teamTab.setAttribute("aria-selected", String(!isRuns));
    teamTab.tabIndex = isRuns ? -1 : 0;
    runsPanel.hidden = !isRuns;
    teamPanel.hidden = isRuns;
    if (!isRuns && isTeamVisible()) {
      teamUnread = false;
      updateTeamTabText();
      renderDots();
      if (changed) h.team.onOpen?.();
    }
    if (focusTab) (isRuns ? runsTab : teamTab).focus();
  };

  if (h.team) {
    const seq = ++railTabIds;
    const tablist = document.createElement("div");
    tablist.className = "rail-tabs";
    tablist.setAttribute("role", "tablist");
    tablist.setAttribute("aria-label", "Room panels");

    runsTab = document.createElement("button");
    runsTab.type = "button";
    runsTab.className = "rail-tab";
    runsTab.id = `rail-tab-runs-${seq}`;
    runsTab.dataset.tab = "runs";
    runsTab.setAttribute("role", "tab");
    runsTab.setAttribute("aria-selected", "true");
    runsTab.setAttribute("aria-controls", `rail-panel-runs-${seq}`);
    runsTab.textContent = "Runs";

    teamTab = document.createElement("button");
    teamTab.type = "button";
    teamTab.className = "rail-tab";
    teamTab.id = `rail-tab-team-${seq}`;
    teamTab.dataset.tab = "team";
    teamTab.setAttribute("role", "tab");
    teamTab.setAttribute("aria-selected", "false");
    teamTab.setAttribute("aria-controls", `rail-panel-team-${seq}`);
    teamTab.tabIndex = -1;

    teamTabLabel = document.createElement("span");
    teamTabLabel.className = "rail-tab-label";
    teamTabLabel.textContent = "Team";
    unreadDot = document.createElement("span");
    unreadDot.className = "rail-tab-unread";
    unreadDot.setAttribute("aria-hidden", "true");
    unreadDot.hidden = true;
    unreadSr = document.createElement("span");
    unreadSr.className = "sr-only rail-tab-unread-sr";
    teamTab.append(teamTabLabel, unreadDot, unreadSr);

    runsTab.onclick = () => selectTab("runs");
    teamTab.onclick = () => selectTab("team");
    tablist.addEventListener("keydown", (e) => {
      if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
        e.preventDefault();
        selectTab(tab === "runs" ? "team" : "runs", true);
      } else if (e.key === "Home") {
        e.preventDefault();
        selectTab("runs", true);
      } else if (e.key === "End") {
        e.preventDefault();
        selectTab("team", true);
      }
    });
    tablist.append(runsTab, teamTab);

    runsPanel = document.createElement("div");
    runsPanel.className = "rail-panel rail-panel-runs";
    runsPanel.id = `rail-panel-runs-${seq}`;
    runsPanel.setAttribute("role", "tabpanel");
    runsPanel.setAttribute("aria-labelledby", runsTab.id);

    const railNav = rail.el.querySelector(":scope > nav");
    if (railNav) runsPanel.append(railNav);
    runsPanel.append(rail.extras);

    teamPanel = document.createElement("div");
    teamPanel.className = "rail-panel rail-panel-team";
    teamPanel.id = `rail-panel-team-${seq}`;
    teamPanel.setAttribute("role", "tabpanel");
    teamPanel.setAttribute("aria-labelledby", teamTab.id);
    teamPanel.hidden = true;
    teamPanel.append(h.team.el);

    drawerClose.after(tablist, runsPanel, teamPanel);
  }

  dots.onclick = () => { setOpen(true); drawerClose.focus(); };
  drawerClose.onclick = dismissDrawer;
  backdrop.onclick = dismissDrawer;
  rail.el.addEventListener("keydown", (e) => {
    if (!rail.el.classList.contains("open")) return;
    if (e.key === "Escape") {
      if (e.defaultPrevented) return;
      e.preventDefault();
      dismissDrawer();
      return;
    }
    if (e.key === "Tab") {
      const items = [...rail.el.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((el) => !el.hidden && !el.closest("[hidden]"));
      if (items.length === 0) {
        e.preventDefault();
        return;
      }
      const first = items[0];
      const last = items[items.length - 1];
      if (e.shiftKey) {
        if (document.activeElement === first || !rail.el.contains(document.activeElement)) {
          e.preventDefault();
          last.focus();
        }
      } else if (document.activeElement === last || !rail.el.contains(document.activeElement)) {
        e.preventDefault();
        first.focus();
      }
    }
  });
  const body = document.createElement("div");
  body.className = "room-body";
  body.append(dots, ...regions, backdrop, rail.el);
  h.stripBefore?.before(dots);
  // The rail is on while it has a path, a run setup, or a Team tab to show.
  const sync = () => {
    rail.sync();
    const on = rail.visible() || Boolean(h.team);
    rail.el.hidden = !on;
    body.classList.toggle("has-rail", on);
    dots.hidden = !on;
    if (!on) setOpen(false);
    renderDots();
  };
  const step = (dir: -1 | 1): boolean => {
    const nodes = [...rail.el.querySelectorAll<HTMLButtonElement>(".rail-path .rail-node > .rail-button")];
    if (!nodes.length) return false;
    if (tab === "team") selectTab("runs");
    const at = nodes.indexOf(document.activeElement as HTMLButtonElement);
    // From outside the path, the first press lands where the reader is: the run the transcript is
    // at, else the live one, else the path's first or last.
    const here = nodes.find((b) => b.getAttribute("aria-current") === "true") ?? nodes.find((b) => b.parentElement?.dataset.state === "live");
    const to = at >= 0 ? nodes[Math.max(0, Math.min(nodes.length - 1, at + dir))] : here ?? (dir > 0 ? nodes[0] : nodes[nodes.length - 1]);
    if (narrow() && body.classList.contains("has-rail") && !rail.el.classList.contains("open")) setOpen(true);
    to.focus();
    return true;
  };
  return {
    body, rail, sync, step,
    closeDrawer() {
      if (rail.el.classList.contains("open")) setOpen(false);
    },
    isTeamVisible,
    setTeamCount(n: number) {
      teamCount = n;
      updateTeamTabText();
      if (!items.length && h.team) sync();
    },
    markTeamUnread() {
      if (!h.team || isTeamVisible()) return;
      teamUnread = true;
      updateTeamTabText();
      renderDots();
    },
    openTeam() {
      if (!h.team) return;
      if (!body.classList.contains("has-rail")) sync();
      const wasVisible = isTeamVisible();
      const needOpen = narrow() && body.classList.contains("has-rail") && !rail.el.classList.contains("open");
      if (tab !== "team") selectTab("team");
      if (needOpen) {
        setOpen(true);
      } else if (wasVisible) {
        teamUnread = false;
        updateTeamTabText();
        renderDots();
        h.team.onOpen?.();
      }
    },
    activeTab() {
      return tab;
    },
    show(f, phase, now, cursor, queued, merge, pr) {
      rail.set(f, phase, now, cursor, queued, merge, pr);
      items = f ? Array.from({ length: f.nodes.length + (f.ghosts?.length ?? 0) }, (_, i) => stripItem(f, i)) : [];
      sync();
    },
  };
}
