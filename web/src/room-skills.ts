// SPDX-License-Identifier: Apache-2.0

// The room page's skills section: per run, the skills it was offered and loaded, the ones refused,
// and a flag when a loaded skill was stopped afterwards. Writers stop a skill here with the tab's
// form, once per skill however many runs were offered it. Every untrusted string enters the DOM as text.

import { el } from "./controls";
import { stopSkillForm } from "./skills";
import { fetchRoomSkills, type RoomSkillsResponse } from "./skills-api";

export function mountRoomSkills(host: HTMLElement, roomID: string, get: typeof fetch = fetch): { refresh(): Promise<void> } {
  let seq = 0;
  // The notice outlives a refresh, so "x stopped" stays readable after the panel redraws.
  const notice = el("p", { className: "room-skills-notice" });
  notice.setAttribute("aria-live", "polite");
  const setNotice = (msg: string) => { notice.textContent = msg; };

  const render = (data: RoomSkillsResponse, refresh: () => Promise<void>) => {
    const runs = data.runs ?? [];
    if (!data.enabled || runs.length === 0) { host.replaceChildren(); return; }
    const box = el("section", { className: "room-skills" });
    box.append(el("h3", { textContent: "Skills" }));
    for (const r of runs) {
      const item = el("div", { className: "room-skills-run" });
      item.append(el("p", { textContent: `Run ${r.runID} · ${r.role} · commit ${r.commit.slice(0, 7)}` }));
      const notLoaded = r.offered.filter((n) => !r.loaded.includes(n));
      if (r.loaded.length) item.append(el("p", { textContent: `Loaded: ${r.loaded.join(", ")}` }));
      if (notLoaded.length) item.append(el("p", { textContent: `Offered, not loaded: ${notLoaded.join(", ")}` }));
      const refused = Object.keys(r.refused ?? {});
      if (refused.length) item.append(el("p", { textContent: `Not offered: ${refused.join(", ")}` }));
      if (r.stoppedAfterLoad.length) {
        item.append(el("p", { className: "room-skills-flag", textContent:
          `This run loaded a skill that was later stopped (${r.stoppedAfterLoad.join(", ")}). It keeps the text it loaded; cancel the run if it must not continue.` }));
      }
      box.append(item);
    }
    const stopped = new Set(data.stopped ?? []);
    const stoppable = [...new Set(runs.flatMap((r) => r.offered))].filter((n) => !stopped.has(n)).sort();
    if (data.viewer?.canStop && data.repository && stoppable.length) {
      const repo = data.repository;
      const actions = el("div", { className: "room-skills-actions" });
      for (const n of stoppable) {
        const b = el("button", { type: "button", textContent: `Stop ${n}` });
        b.dataset.act = "stop-skill";
        b.onclick = () => actions.replaceChildren(stopSkillForm(repo, n, get, setNotice, () => void refresh()));
        actions.append(b);
      }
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
      if (n === seq) host.replaceChildren(); // the panel is optional: a failure hides it
    }
  };
  return { refresh };
}
