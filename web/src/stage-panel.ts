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

// slug turns a workflow name into a safe, whitespace-free token for DOM ids and aria-* references.
export const slug = (name: string): string => {
  const s = name.trim().toLowerCase().replace(/[^a-z0-9_-]+/g, "-");
  let start = 0;
  let end = s.length;
  while (start < end && s[start] === "-") start++;
  while (end > start && s[end - 1] === "-") end--;
  return s.slice(start, end) || "workflow";
};

// mark is the sign of what the platform wrote, and marked is parts with it when yours.
export const mark = () => el("span", { className: "yours", textContent: "yours" });
export const marked = (yours: boolean, ...parts: (string | Node)[]): (string | Node)[] => yours ? [...parts, " ", mark()] : parts;

// Trial is what a person tries on one workflow: their changes by stage, and the factory's last word on them.
interface Trial {
  changes: Record<string, Change>;
  tried?: { entry: string; after: Workflow; estimate?: Estimate };
  refused?: string[]; failed?: string; error?: string; asking?: boolean;
  change: (role: string, c?: Change) => void; // the changes of one stage, none when left out
  reset: () => void; // clears every trial override on this workflow
  ask: () => void;
  draw: () => void; // on the stage that is open
}

// Tries is what it takes to try changes: what they may name, the broker, and the page's trials by workflow.
export interface Tries {
  choices: Choices;
  get: typeof fetch;
  trials: Map<string, Trial>;
  onChange?: (workflow: string, edited: Set<string>) => void;
}

// editedStages is the set of stage roles in workflow that currently have a live trial override.
export function editedStages(workflow: string, tries?: Tries): Set<string> {
  const changes = tries?.trials.get(workflow)?.changes ?? {};
  return new Set(Object.entries(changes).filter(([, c]) => Object.keys(c).length > 0).map(([r]) => r));
}

// resetTrial clears every live trial override for workflow and re-renders its open stage panel.
export function resetTrial(workflow: string, tries?: Tries): void {
  tries?.trials.get(workflow)?.reset();
}

// trialOf is the page's trial of workflow, which starts with no change. It asks the factory one question at a time: what
// changes before the answer is asked next.
function trialOf(workflow: string, tries: Tries): Trial {
  const { get, trials } = tries;
  const existing = trials.get(workflow);
  if (existing) return existing;
  let gen = 0;
  const notify = () => tries.onChange?.(workflow, new Set(Object.keys(t.changes)));
  const ask = async () => {
    if (t.asking) return t.draw();
    if (!Object.keys(t.changes).length) {
      Object.assign(t, { tried: undefined, refused: undefined, failed: undefined, error: undefined });
      t.draw();
      return;
    }
    const myGen = gen;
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
          if (myGen !== gen) return;
          if (e instanceof SignInRequired) {
            t.asking = false;
            t.tried = undefined;
            t.refused = undefined;
            t.failed = undefined;
            t.error = "Signed out. Sign in again to try changes.";
            return;
          }
          if (e instanceof Refusal && e.message === "invalid_definition") refused = e.detail.split("\n").filter(Boolean);
          else failed = explain(e instanceof Error ? e.message : String(e));
        }
        if (myGen !== gen) return;
        Object.assign(t, { tried, refused, failed, error: undefined });
      } while (asked !== JSON.stringify(t.changes));
    } finally {
      if (myGen === gen) {
        t.asking = false;
        t.draw();
      }
    }
  };
  const t: Trial = {
    changes: {}, draw: () => {}, ask: () => void ask(),
    change: (role, c = {}) => {
      if (Object.keys(c).length) t.changes[role] = c; else delete t.changes[role];
      notify();
      void ask();
    },
    reset: () => {
      gen++;
      t.changes = {};
      Object.assign(t, { tried: undefined, refused: undefined, failed: undefined, error: undefined, asking: false });
      notify();
      t.draw();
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
    const prev = (may.find(([v]) => v === now)?.[1] ?? today.value).split(" — ")[0];
    from.replaceChildren(control && JSON.stringify(chosen) !== now ? `was ${prev}`
      : x.from === "yours" ? mark() : ORIGINS[x.from ?? ""] ?? x.from ?? "");
    why.hidden = !refused.length;
    why.textContent = refused.join(" ");
    if (refused.length) control?.setAttribute("aria-invalid", "true"); else control?.removeAttribute("aria-invalid");
  };
  draw(today);
  return { row, draw };
}

// agentPrompt formats a self-contained prompt for a coding agent to apply the tried workflow entry.
export function agentPrompt(name: string, entry: string): string {
  return [
    `Update \`Factory.spec.workflows.${name}\` in our platform configuration repository with the following entry (replacing any existing \`${name}\` entry), run the repository's checks, and open a pull request:`,
    "",
    "```yaml",
    entry.trimEnd(),
    "```",
  ].join("\n");
}

// resultOf is what the changes of t do, beside the controls of stage role of w: the cost and the entry to copy, or why
// there is none. yours is whether the platform set something on that stage. draw shows it, with the refused lines that no
// control has.
function resultOf(w: Workflow, role: string, t: Trial, yours: boolean) {
  const box = el("div", { className: "stage-result" }), says = el("p", { className: "stage-says", tabIndex: -1 }), refusals = el("ul", { className: "stage-refusals" });
  const failure = el("div"), entry = el("pre", { className: "stage-entry" }), acts = el("div", { className: "stage-acts" }), where = el("p", { className: "stage-change" });
  const copy = copyButton(`Copy ${w.name}`, () => t.tried?.entry ?? "");
  const prompt = copyButton("Copy agent prompt", () => agentPrompt(w.name, t.tried?.entry ?? ""));
  const reset = button("Reset", "reset-workflow", () => t.reset());
  const back = button("Back to shipped", "shipped", () => t.change(role, t.changes[role]?.shipped ? undefined : { shipped: true }));
  says.setAttribute("role", "status");
  copy.classList.add("primary");
  reset.className = "btn-warn stage-reset";
  reset.setAttribute("aria-label", `Reset changes in ${w.name}`);
  reset.hidden = true;
  back.hidden = !yours;
  acts.append(copy, prompt, reset, back);
  where.append(
    "Nothing is saved here: to keep a change, put this entry under ",
    el("code", { textContent: "Factory.spec.workflows" }),
    " (replacing any ",
    el("code", { textContent: w.name }),
    " entry), or paste the agent prompt into your coding agent. ",
    outLink("Docs", CHANGE_DOCS),
  );
  box.append(says, refusals, failure, entry, acts, where);
  const draw = (refused: string[]) => {
    const [lead, rest] = t.asking ? ["", "Estimating…"]
      : t.error ? [t.error, ""]
      : t.failed ? ["", ""]
      : t.refused ? [explain("invalid_definition"), ""]
      : t.tried?.estimate ? estimateWords(t.tried.estimate)
      : t.tried ? ["Maku can't estimate this now", ": GitHub did not say which repositories you can read."]
      : ["", "Change a setting to see what it does to the cost of a task."];
    if (says.textContent !== lead + rest) {
      says.replaceChildren(...[lead && el("strong", { textContent: lead }), rest].filter((x): x is HTMLElement | string => Boolean(x)));
    }
    if (t.asking) says.setAttribute("aria-busy", "true"); else says.removeAttribute("aria-busy");
    refusals.replaceChildren(...refused.map((l) => el("li", { textContent: l })));
    const held = failure.contains(document.activeElement); // it pressed Retry
    const resetHeld = document.activeElement === reset;
    failure.replaceChildren(...t.failed && !t.asking ? [renderFetchError(t.failed, t.ask)] : []);
    entry.textContent = t.tried?.entry ?? "";
    entry.hidden = copy.hidden = prompt.hidden = !t.tried || !!t.refused || !!t.failed || !!t.error;
    copy.disabled = prompt.disabled = !!t.asking;
    reset.hidden = Object.keys(t.changes).length === 0;
    if (held || (resetHeld && reset.hidden)) says.focus({ preventScroll: true });
    back.textContent = t.changes[role]?.shipped ? "Keep yours" : "Back to shipped";
    back.setAttribute("aria-label", `${back.textContent}, ${stageName(role)} in ${w.name}`);
    acts.hidden = copy.hidden && prompt.hidden && back.hidden && reset.hidden;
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
    where.append("To change a setting, write it under ", code(`Factory.spec.workflows.${w.name}`), " in your platform's config. ", outLink("Docs", CHANGE_DOCS));
    return [facts, where];
  }

  const t = trialOf(w.name, tries);
  const base = slug(w.name);
  const rows = today.map((x, i) => settingRow(x, `${base}-setting-${i}`, title, (value) => {
    const mine: Change = { ...t.changes[role], [x.key!]: value };
    if (!mine.shipped && JSON.stringify(value) === JSON.stringify(x.at)) delete mine[x.key!]; // put back
    t.change(role, mine);
  }));
  const yours = w.from.stages !== "yours" && today.some((x) => x.may?.length && s.from[x.key!] === "yours");
  const result = resultOf(w, role, t, yours);
  list.classList.add("stage-form");
  list.append(...rows.map((r) => r.row));
  t.draw = () => {
    const agreed = !t.asking && !t.refused && !t.failed && !t.error, mine = t.changes[role] ?? {}, now = settingsOf(t.tried?.after ?? w, role, tries.choices, w);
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
