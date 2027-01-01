// SPDX-License-Identifier: Apache-2.0

// The open stage of a workflow, on the Workflows page: each of its settings and where it comes from. On a factory that
// tries changes, a setting that a workflow may set has a control, and beside them is what the changes do to the cost of
// a task, and the entry to copy. Nothing is saved: a change lasts as long as the page.

import { SignInRequired } from "./api";
import { button, el, select } from "./controls";
import { copyButton } from "./copy";
import { outLink } from "./links";
import { explain, post, Refusal } from "./settings-api";
import { estimateWords, names, settingsOf, type Change, type Choices, type Estimate, type Setting } from "./stage-settings";
import { renderFetchError } from "./states";
import { stageName } from "./workflow-words";
import type { Workflow } from "./workflows-page";

const CHANGE_DOCS = "https://maku.build/docs/reference/config/#change-a-shipped-workflow";

// mark is the sign of what the platform wrote, and marked is parts with it when yours.
export const mark = () => el("span", { className: "yours", textContent: "yours" });
export const marked = (yours: boolean, ...parts: (string | Node)[]): (string | Node)[] => yours ? [...parts, " ", mark()] : parts;

// Trial is what a person tries on one workflow: their changes by stage, and the factory's last word on them.
interface Trial {
  changes: Record<string, Change>;
  tried?: { entry: string; after: Workflow; estimate?: Estimate };
  refused?: string[]; failed?: string; asking?: boolean;
  change: (role: string, c?: Change) => void; // the changes of one stage, none when left out
  ask: () => void;
  draw: () => void; // on the stage that is open
}

// Tries is what it takes to try changes: what they may name, the broker, and the page's trials by workflow.
export interface Tries { choices: Choices; get: typeof fetch; trials: Map<string, Trial> }

// trialOf is the page's trial of workflow, which starts with no change. It asks the factory one question at a time: what
// changes before the answer is asked next.
function trialOf(workflow: string, { get, trials }: Tries): Trial {
  const ask = async () => {
    if (t.asking) return t.draw();
    t.asking = true;
    let asked: string;
    try {
      do {
        asked = JSON.stringify(t.changes);
        t.draw();
        let tried = t.tried, refused: string[] | undefined, failed: string | undefined;
        try {
          tried = asked === "{}" ? undefined : await post("/api/workflows/dry-run", { workflow, changes: t.changes }, get) as Trial["tried"];
        } catch (e) {
          if (e instanceof SignInRequired) return;
          if (e instanceof Refusal && e.message === "invalid_definition") refused = e.detail.split("\n").filter(Boolean);
          else failed = explain(e instanceof Error ? e.message : String(e));
        }
        Object.assign(t, { tried, refused, failed });
      } while (asked !== JSON.stringify(t.changes));
    } finally {
      t.asking = false;
      t.draw();
    }
  };
  const t: Trial = trials.get(workflow) ?? {
    changes: {}, draw: () => {}, ask: () => void ask(),
    change: (role, c = {}) => {
      if (Object.keys(c).length) t.changes[role] = c; else delete t.changes[role];
      void ask();
    },
  };
  trials.set(workflow, t);
  return t;
}

// ORIGINS are the words for where a setting comes from; "yours" has its mark, and "shipped" says itself.
const ORIGINS: Record<string, string> = { budget: "follows the budget", agent: "the agent's own", private: "providers read public code only" };

// settingRow is a setting of today's stage on the page: its name, its value or, with onTry, a control for another, and
// where it comes from. draw shows it as x, at the value chosen, and why that one is refused.
function settingRow(today: Setting, id: string, title: string, onTry?: (value: unknown) => void) {
  const row = el("div"), name = el("dt"), value = el("dd"), from = el("dd", { className: "stage-from", ...(id ? { id: `${id}-from` } : {}) });
  const why = el("dd", { className: "stage-refused", ...(id ? { id: `${id}-why` } : {}) }), now = JSON.stringify(today.at);
  const may = onTry && today.from ? (today.may ?? []).map(([v, words]): [string, string] => [JSON.stringify(v), words]) : [];
  const control = may.length > 1 ? select(id, `${today.name}, ${title}`, may) : undefined;
  row.append(name, value, from);
  if (control) {
    control.id = id;
    control.setAttribute("aria-describedby", `${from.id} ${why.id}`);
    control.onchange = () => onTry!(JSON.parse(control.value));
    name.append(el("label", { htmlFor: id, textContent: today.name }));
    value.append(control);
    row.append(why);
  } else name.textContent = today.name;
  const draw = (x: Setting, chosen = x.at, refused: string[] = []) => {
    row.hidden = !x.from;
    if (control) control.value = JSON.stringify(chosen); else value.textContent = x.value;
    from.replaceChildren(control && JSON.stringify(chosen) !== now ? `was ${may.find(([v]) => v === now)?.[1] ?? today.value}`
      : x.from === "yours" ? mark() : ORIGINS[x.from ?? ""] ?? x.from ?? "");
    why.hidden = !refused.length;
    why.textContent = refused.join(" ");
    if (refused.length) control?.setAttribute("aria-invalid", "true"); else control?.removeAttribute("aria-invalid");
  };
  draw(today);
  return { row, draw };
}

// resultOf is what the changes of t do, beside the controls of stage role of w: the cost and the entry to copy, or why
// there is none. yours is whether the platform set something on that stage. draw shows it, with the refused lines that no
// control has.
function resultOf(w: Workflow, role: string, t: Trial, yours: boolean) {
  const box = el("div", { className: "stage-result" }), says = el("p", { className: "stage-says", tabIndex: -1 }), refusals = el("ul", { className: "stage-refusals" });
  const failure = el("div"), entry = el("pre", { className: "stage-entry" }), acts = el("div", { className: "stage-acts" }), where = el("p", { className: "stage-change" });
  const copy = copyButton(`Copy ${w.name}`, () => t.tried?.entry ?? "");
  const back = button("Back to shipped", "shipped", () => t.change(role, t.changes[role]?.shipped ? undefined : { shipped: true }));
  says.setAttribute("role", "status");
  copy.classList.add("primary");
  back.hidden = !yours;
  acts.append(copy, back);
  where.append("Nothing is saved here: to keep a change, put its entry in your platform's config, in place of any ", el("code", { textContent: w.name }), " there. ", outLink("Docs", CHANGE_DOCS));
  box.append(says, refusals, failure, entry, acts, where);
  const draw = (refused: string[]) => {
    const [lead, rest] = t.failed ? ["", ""] : t.refused ? [explain("invalid_definition"), ""] : t.tried?.estimate ? estimateWords(t.tried.estimate)
      : t.tried ? ["Maku can't estimate this now", ": GitHub did not say which repositories you can read."] : ["", "Change a setting to see what it does to the cost of a task."];
    if (says.textContent !== lead + rest) says.replaceChildren(el("strong", { textContent: lead }), rest);
    refusals.replaceChildren(...refused.map((l) => el("li", { textContent: l })));
    const held = failure.contains(document.activeElement); // it pressed Retry
    failure.replaceChildren(...t.failed ? [renderFetchError(t.failed, t.ask)] : []);
    if (held) says.focus({ preventScroll: true });
    entry.textContent = t.tried?.entry ?? "";
    entry.hidden = copy.hidden = !t.tried || !!t.refused || !!t.failed;
    copy.disabled = !!t.asking;
    back.textContent = t.changes[role]?.shipped ? "Keep yours" : "Back to shipped";
    back.setAttribute("aria-label", `${back.textContent}, ${stageName(role)} in ${w.name}`);
    acts.hidden = copy.hidden && back.hidden;
    box.setAttribute("aria-busy", String(!!t.asking));
  };
  return { box, draw };
}

// stagePanel is stage role of w, open under its row: its settings and, with tries, what a change of them does.
export function stagePanel(w: Workflow, role: string, tries?: Tries): HTMLElement[] {
  const s = w.stages!.find((x) => x.role === role)!, title = `${stageName(role)} in ${w.name}`, today = settingsOf(w, role, tries?.choices);
  const code = (text: string) => el("code", { textContent: text });
  const facts = el("div"), list = el("dl", { className: "stage-settings" });
  facts.append(el("h3", { className: "stage-title", textContent: title }), list);
  if (role === "implementer") {
    const note = el("p", { className: "stage-note" });
    note.append(...s.from.model === "budget" ? ["The model follows the budget: ", code(`tiers.${s.tier}.model`), ", for every workflow."]
      : ["The model comes from ", code("models.implementer"), ", under ", code("loops"), "."]);
    facts.append(note);
  }
  if (!tries) {
    list.append(...today.filter((x) => x.from).map((x) => settingRow(x, "", title).row));
    const where = el("p", { className: "stage-change" });
    where.append("To change a setting, write it under ", code(`workflows.${w.name}`), " in your platform's config. ", outLink("Docs", CHANGE_DOCS));
    return [facts, where];
  }

  const t = trialOf(w.name, tries);
  const rows = today.map((x, i) => settingRow(x, `${w.name}-setting-${i}`, title, (value) => {
    const mine: Change = { ...t.changes[role], [x.key!]: value };
    if (!mine.shipped && JSON.stringify(value) === JSON.stringify(x.at)) delete mine[x.key!]; // put back
    t.change(role, mine);
  }));
  const yours = w.from.stages !== "yours" && today.some((x) => x.may?.length && s.from[x.key!] === "yours");
  const result = resultOf(w, role, t, yours);
  list.classList.add("stage-form");
  list.append(...rows.map((r) => r.row));
  t.draw = () => {
    const agreed = !t.asking && !t.refused && !t.failed, mine = t.changes[role] ?? {}, now = settingsOf(t.tried?.after ?? w, role, tries.choices, w);
    const lines = new Set(t.refused);
    for (const [i, { key, from }] of today.entries()) {
      const about = key && from ? [...lines].filter((l) => names(l, role, key)) : [];
      about.forEach((l) => lines.delete(l));
      rows[i].draw(now[i], !agreed && key && key in mine ? mine[key] : now[i].at, about);
    }
    result.draw([...lines]);
  };
  t.draw();
  return [facts, result.box];
}
