// SPDX-License-Identifier: Apache-2.0

// One routine as a row of the Routines table. The row redraws alone: what is asked and answered about it
// opens on the line below it, and the rest of the list stays where the reader left it.

import { modeBadge } from "./badges";
import { el, named } from "./controls";
import { routineActs, routinePath } from "./routine-actions";
import { lastCheckNode } from "./routine-words";
import {
  fetchRoutineDetail,
  link,
  renderRoutineFlags,
  renderSparkline,
  routineState,
  sparklineSummaryText,
  timeElement,
  type RoutineOverview,
} from "./routines";

const COLUMNS = ["Routine", "Mode", "Last check", "Next check", "14 days", "Actions"];

export function routineTable(rows: HTMLElement[]): HTMLTableElement {
  const table = named(el("table", { className: "rooms settings-table routine-table" }), "Routines");
  const head = el("tr");
  for (const c of COLUMNS) {
    const th = el("th", { textContent: c });
    th.scope = "col";
    head.append(th);
  }
  const thead = el("thead");
  thead.append(head);
  table.append(thead, ...rows);
  return table;
}

function nextCheck(r: RoutineOverview): string | Node {
  if (r.mode === "disabled") return "None while disabled";
  if (r.paused) return "None while paused";
  if (r.nextRunAt) return timeElement(r.nextRunAt);
  if (r.cron) return "—";
  return r.on?.length ? "When its event happens" : "No schedule";
}

function days(r: RoutineOverview): Node {
  if (r.sparkline.length === 0) return document.createTextNode("—");
  const box = el("div", { className: "routine-days" });
  box.append(renderSparkline(r.sparkline), el("span", { className: "routine-spark-summary", textContent: sparklineSummaryText(r.sparkline) }));
  return box;
}

export function routineRow(first: RoutineOverview, get: typeof fetch): HTMLTableSectionElement {
  let r = first;
  const body = el("tbody", { className: "routine-row" });
  body.dataset.keep = `${r.repository}/${r.routine}`;
  const main = el("tr");
  const ask = el("div", { className: "routine-ask" });
  const say = el("p", { className: "routine-notice" });
  say.setAttribute("role", "status");
  const below = el("td", { colSpan: COLUMNS.length });
  below.append(ask, say);
  const askRow = el("tr", { className: "routine-ask-row" });
  askRow.append(below);
  body.append(main, askRow);

  const draw = () => {
    Object.assign(body.dataset, {
      repository: r.repository, routine: r.routine, state: routineState(r), mode: r.mode, breaker: r.breakerState || "ok",
      search: `${r.repository} ${r.routine} ${r.description ?? ""} ${r.probeKind ?? ""} ${r.workflow ?? ""}`.toLowerCase(),
    });
    const title = el("div", { className: "routine-name" });
    title.append(r.routine && r.repository ? link(routinePath(r), r.routine, "routine-title") : r.routine || "A routine without a name", el("span", { className: "routine-repo", textContent: r.repository }));
    title.append(...renderRoutineFlags(r));
    const menu = el("details", { className: "routine-menu" });
    const items = el("div", { className: "routine-menu-items" });
    items.append(...routineActs(r, get, {
      ask, say,
      changed: async (patch) => {
        const [owner = "", name = ""] = r.repository.split("/");
        try { r = await fetchRoutineDetail(owner, name, r.routine, get); } catch { r = { ...r, ...patch }; } // the act is done either way
        draw();
      },
      back: () => main.querySelector("summary")?.focus(),
    }));
    menu.append(named(el("summary", { textContent: "Actions" }), `Actions for ${r.routine} in ${r.repository}`), items);
    items.addEventListener("click", (e) => {
      if ((e.target as Element).closest('[data-act="run-now"], [data-act="pause"]')) menu.open = false;
    });
    menu.addEventListener("keydown", (e) => {
      if (e.key !== "Escape" || !menu.open) return;
      e.preventDefault();
      menu.open = false;
      menu.querySelector("summary")?.focus();
    });
    menu.addEventListener("toggle", () => {
      const away = (e: Event) => {
        if (menu.isConnected && menu.open && menu.contains(e.target as Node)) return;
        menu.open = false;
        document.removeEventListener("click", away);
      };
      if (menu.open) document.addEventListener("click", away);
    });
    const last = el("span"); // one box, so that a stacked cell keeps its words together
    last.append(lastCheckNode(r.lastCheck));
    const cells: (Node | string)[] = [title, r.mode ? modeBadge(r.mode) : "—", last, nextCheck(r), days(r), menu];
    main.replaceChildren(...cells.map((c, i) => {
      const td = el("td");
      if (i > 0) td.dataset.label = COLUMNS[i];
      td.append(c);
      return td;
    }));
  };
  draw();
  return body;
}
