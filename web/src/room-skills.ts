// SPDX-License-Identifier: Apache-2.0

// The room page's skills section: per run, the skills it was offered and loaded, the ones refused,
// and a flag when a loaded skill was stopped afterwards. Writers stop a skill here with the tab's
// form, once per skill however many runs were offered it. Every untrusted string enters the DOM as text.

import { el } from "./controls";
import { REFUSALS, stopSkillForm } from "./skills";
import { fetchRoomSkills, type RoomSkillsResponse } from "./skills-api";
import { repoPath } from "./summary";

const code = (text: string) => el("code", { textContent: text });

function line(...parts: (string | Node)[]): HTMLElement {
  const p = el("p");
  p.append(...parts);
  return p;
}

// names is a list of skill names, each in mono, comma-separated, with an optional note after each.
function names(list: string[], note: (n: string) => string = () => ""): (string | Node)[] {
  return list.flatMap((n, i) => [...(i ? [", "] : []), code(n), ...(note(n) ? [note(n)] : [])]);
}

export function mountRoomSkills(host: HTMLElement, roomID: string, get: typeof fetch = fetch): { refresh(): Promise<void> } {
  let seq = 0;
  let lastKey = "";
  // The notice outlives a refresh, so "x stopped" stays readable after the panel redraws.
  const notice = el("p", { className: "room-skills-notice" });
  notice.setAttribute("role", "status");
  const setNotice = (msg: string, tone: "ok" | "bad" | "" = "") => { notice.textContent = msg; notice.dataset.tone = tone; };

  const render = (data: RoomSkillsResponse, refresh: () => Promise<void>) => {
    // A redraw would wipe a stop form and the reason typed into it: keep the panel while one is open; Cancel replays the skipped refresh.
    if (host.querySelector("form.skill-stop-form")) return;
    const key = JSON.stringify(data);
    if (key === lastKey) return;
    lastKey = key;
    const runs = data.runs ?? [];
    const stopped = new Set(data.stopped ?? []);
    if (!data.enabled || runs.length === 0) { host.replaceChildren(); return; }
    const box = el("section", { className: "room-skills" });
    box.setAttribute("aria-label", "Run skills");
    // The same header row as the recalled lessons beside it: a title, then the way to the tab.
    const header = el("div", { className: "room-lessons-header" });
    header.append(el("h3", { className: "room-lessons-title", textContent: "Run skills" }));
    if (data.repository) {
      header.append(el("a", { className: "room-lessons-manage", textContent: "Manage skills",
        href: `/policies/${repoPath(data.repository)}?tab=skills` }));
    }
    box.append(header);
    for (const r of runs) {
      const item = el("div", { className: "room-skills-run" });
      // Ids (the run, the commit, a skill's name) are set in mono; the words around them in sans.
      item.append(line("Run ", code(r.runID), ` · ${r.role} · commit `, code(r.commit.slice(0, 7))));
      const notLoaded = r.offered.filter((n) => !r.loaded.includes(n));
      if (r.loaded.length) item.append(line("Loaded: ", ...names(r.loaded)));
      if (notLoaded.length) item.append(line("Offered, not loaded: ", ...names(notLoaded, (n) => (stopped.has(n) ? " (stopped)" : ""))));
      const refused = Object.entries(r.refused ?? {});
      if (refused.length) item.append(line("Not offered: ", ...names(refused.map(([n]) => n), (n) => ` (${REFUSALS[r.refused[n]] ?? r.refused[n]})`)));
      if (r.stoppedAfterLoad.length) {
        // The one line here that may call for cancelling the run: led by its state word, toned amber.
        const flag = el("p", { className: "room-skills-flag" });
        flag.append(el("strong", { textContent: "Stopped after load:" }), " ", ...names(r.stoppedAfterLoad),
          ". This run keeps the text it loaded; cancel the run if it must not continue.");
        item.append(flag);
      }
      box.append(item);
    }
    const stoppable = [...new Set(runs.flatMap((r) => r.offered))].filter((n) => !stopped.has(n)).sort();
    if (data.viewer?.canStop && data.repository && stoppable.length) {
      const repo = data.repository;
      const actions = el("div", { className: "room-skills-actions" });
      const buttons: HTMLButtonElement[] = [];
      for (const n of stoppable) {
        // It stops offering one skill, not the task: its words say so, and it is the quiet secondary
        // button, never the room's destructive Stop in the band.
        const b = el("button", { type: "button", className: "secondary", textContent: "Stop offering " });
        b.append(code(n));
        b.dataset.act = "stop-skill";
        b.onclick = () => actions.replaceChildren(stopSkillForm(
          repo,
          n,
          get,
          setNotice,
          () => { lastKey = ""; actions.replaceChildren(); void refresh(); },
          () => { actions.replaceChildren(...buttons); b.focus(); void refresh(); },
        ));
        buttons.push(b);
      }
      actions.append(...buttons);
      box.append(actions);
    }
    box.append(notice);
    host.replaceChildren(box);
  };
  const refresh = async (): Promise<void> => {
    const n = ++seq;
    try {
      const data = await fetchRoomSkills(roomID, get);
      if (n === seq) render(data, refresh);
    } catch {
      if (n === seq) { lastKey = ""; host.replaceChildren(); } // the panel is optional: a failure hides it
    }
  };
  return { refresh };
}
