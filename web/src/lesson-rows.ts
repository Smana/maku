// SPDX-License-Identifier: Apache-2.0

// The lessons of one repository: what a run reads or a person must settle first, every other state in a
// fold of its own. A row keeps its own form and answers, so saving one never redraws, or loses, another.

import { SignInRequired } from "./api";
import { statePill, toneOf } from "./badges";
import { busy } from "./busy";
import { askInPlace, stopLessonAsk } from "./confirm-box";
import { button, el, labelled, named } from "./controls";
import { plural, timeText } from "./format";
import { actOnLesson, codifyLesson, editLesson, fetchLessons, LessonError, teachLesson, type Lesson, type LessonViewer } from "./lessons-api";
import { outLink } from "./links";
import { personOf } from "./person";

const OPEN = ["suspended", "proposed", "active"];
const FOLDED = ["stopped", "dormant", "codified", "dismissed"];
export const LESSON_STATES = [...OPEN, ...FOLDED];

export interface LessonRights { edit: boolean; stop: boolean; resume: boolean; codify: boolean }
export const rightsOf = (v?: LessonViewer): LessonRights => ({
  edit: v?.canEdit ?? v?.canTeach ?? false, stop: v?.canStop ?? false, resume: v?.canResume ?? false, codify: v?.canCodify ?? v?.canStop ?? false,
});

const said = (e: unknown) => (e instanceof Error ? e.message : String(e));
const word = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

function sourceLink(source: string): Node | undefined {
  if (source.startsWith("/r/")) return el("a", { href: source, textContent: "from a task" });
  try {
    const u = new URL(source);
    if (u.protocol === "https:") return outLink(`from ${u.hostname === "github.com" ? "GitHub" : u.hostname}`, u.href);
  } catch { /* taught here or in the CLI: nothing to open */ }
  return undefined;
}

function pullRequestLink(repo: string, n: number, url?: string): Node {
  const [owner = "", name = ""] = repo.split("/");
  const given = url && /^https:\/\//.test(url) ? url : `https://github.com/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/pull/${n}`;
  return outLink(`PR #${n}`, given, "lesson-pr-link");
}

// facts is one line: where the lesson applies, who taught it and when, and what came of it.
function facts(l: Lesson): HTMLElement {
  const p = el("p", { className: "lesson-facts" });
  const add = (...parts: (string | Node)[]) => {
    const s = el("span");
    s.append(...parts);
    p.append(...(p.childNodes.length ? [" · "] : []), s);
  };
  add([l.class || "All tasks", ...(l.paths ?? [])].join(", "));
  add(`Taught by ${personOf(l.taughtBy)} `, timeText(l.createdAt));
  const updated = timeText(l.updatedAt);
  if (Date.parse(l.updatedAt) - Date.parse(l.createdAt) > 60_000 && updated.textContent !== timeText(l.createdAt).textContent) add("Updated ", updated);
  if (l.recallCount > 0) add(`Used ${plural(l.recallCount, "time")}`, ...(l.lastRecalledAt ? [", last ", timeText(l.lastRecalledAt)] : []));
  else add("Never used");
  if (l.notRelevantCount > 0) add(`Not relevant for ${plural(l.notRelevantCount, "person", "people")}`);
  const source = l.source ? sourceLink(l.source) : undefined;
  if (source) add(source);
  return p;
}

// ruleFields are the three things a person writes about a lesson; about names them for one lesson.
function ruleFields(l?: Lesson) {
  const about = l ? ` of ${l.id}` : "";
  const text = named(el("textarea", { name: "text", rows: 2, maxLength: 500, required: true, value: l?.text ?? "",
    placeholder: l ? "" : "Run task chart:check before handoff when a chart changes." }), `Rule${about}`);
  const cls = named(el("input", { type: "text", name: "class", value: l?.class ?? "", placeholder: "All tasks" }), `Task class${about}`);
  const paths = named(el("input", { type: "text", name: "paths", value: (l?.paths ?? []).join(", "), placeholder: "charts/**, docs/**" }), `Paths${about}`);
  const row = el("div", { className: "lesson-fields" });
  row.append(labelled("Task class", cls), labelled("Paths", paths));
  const values = () => ({ text: text.value.trim(), class: cls.value.trim(), paths: paths.value.split(",").map((x) => x.trim()).filter(Boolean) });
  return { text, row, rule: labelled("Rule", text), values };
}

const alertLine = () => {
  const p = el("p", { className: "notice lesson-refused" });
  p.setAttribute("role", "alert");
  return p;
};
const statusLine = () => {
  const p = el("p", { className: "lesson-said" });
  p.setAttribute("role", "status");
  return p;
};

export function teachForm(repo: string, get: typeof fetch, taught: (l: Lesson) => void): HTMLFormElement {
  const form = el("form", { className: "lessons-teach-form" });
  form.dataset.act = "teach-lesson";
  const f = ruleFields();
  const data = named(el("select", { name: "dataClass" }), "Data class");
  for (const v of ["public", "internal"]) data.append(el("option", { value: v, textContent: v }));
  f.row.append(labelled("Data class", data));
  const submit = el("button", { type: "submit", className: "primary", textContent: "Teach a lesson" });
  const refused = alertLine();
  const answer = statusLine();
  const actions = el("div", { className: "lesson-actions" });
  actions.append(submit, answer);
  form.append(el("h2", { textContent: "Teach a lesson" }), f.rule, f.row, refused, actions);
  form.onsubmit = (ev) => {
    ev.preventDefault();
    if (submit.disabled) return;
    refused.textContent = answer.textContent = "";
    const v = f.values();
    if (!v.text) { refused.textContent = "Write the rule first."; f.text.focus(); return; }
    busy(submit, "Saving…", async () => {
      const l = await teachLesson({ repository: repo, ...v, dataClass: data.value }, get);
      f.text.value = "";
      taught(l);
      answer.textContent = `Lesson saved as ${l.id}.`;
    }).catch((e: unknown) => { if (!(e instanceof SignInRequired)) refused.textContent = said(e); });
  };
  return form;
}

export class LessonList {
  readonly host = el("div", { className: "lessons-groups" });
  private readonly open = el("div", { className: "lessons-list" });
  private readonly none = el("p", { className: "lessons-none", textContent: "No active lesson. Resume one below, or teach one." });
  private readonly moved = statusLine();
  private readonly folds = new Map<string, HTMLDetailsElement>();
  private readonly rows = new Map<number, LessonRow>();

  // flat: one state was asked for, so its rows are the page and no fold hides them.
  constructor(private readonly repo: string, private readonly rights: LessonRights, private readonly get: typeof fetch, private readonly flat: boolean) {
    this.host.append(this.open, this.none, this.moved);
    for (const s of FOLDED) {
      const d = el("details", { className: "lessons-fold" });
      d.dataset.state = s;
      d.append(el("summary"), el("div", { className: "lessons-list" }));
      this.folds.set(s, d);
      this.host.append(d);
    }
  }

  get size(): number { return this.rows.size; }

  // show draws the lessons as the broker ordered them, what needs a person first.
  show(lessons: Lesson[]): void {
    const rank = (l: Lesson) => (LESSON_STATES.indexOf(l.state) + LESSON_STATES.length + 1) % (LESSON_STATES.length + 1);
    for (const l of [...lessons].sort((a, b) => rank(a) - rank(b))) {
      const row = new LessonRow(l, this.repo, this.rights, this.get, (was) => this.settle(row, was));
      this.rows.set(l.number, row);
      this.groupOf(l.state).append(row.el);
    }
    this.count();
  }

  // add shows a lesson just taught, above the active ones.
  add(l: Lesson): void {
    const row = new LessonRow(l, this.repo, this.rights, this.get, (was) => this.settle(row, was));
    this.rows.set(l.number, row);
    const first = [...this.open.children].find((c) => (c as HTMLElement).dataset.state === "active");
    this.open.insertBefore(row.el, first ?? null);
    this.count();
  }

  private groupOf(state: string): HTMLElement {
    const fold = this.flat ? undefined : this.folds.get(state);
    return fold ? (fold.lastElementChild as HTMLElement) : this.open;
  }

  private count(): void {
    for (const [s, d] of this.folds) {
      const n = d.lastElementChild!.childElementCount;
      d.hidden = n === 0;
      d.querySelector("summary")!.textContent = `${word(s)} (${n})`;
    }
    this.none.hidden = this.flat || this.open.childElementCount > 0 || this.rows.size === 0;
  }

  // settle puts a row whose state changed where its state goes, says so, and leaves the keyboard there.
  private settle(row: LessonRow, was: string): void {
    const l = row.lesson;
    if (l.state === was) return;
    const home = this.groupOf(l.state);
    if (home !== row.el.parentElement) home.prepend(row.el);
    this.count();
    this.moved.textContent = `${l.id} is now ${l.state}.`;
    const fold = home.closest("details");
    (fold && !fold.open ? fold.querySelector<HTMLElement>("summary") : row.el.querySelector<HTMLElement>("button"))?.focus();
  }
}

class LessonRow {
  readonly el = el("article", { className: "lesson-row" });
  private readonly view = el("div", { className: "lesson-view" });
  private readonly editor = el("div", { className: "lesson-edit-host" });
  private readonly refused = alertLine();
  private readonly answer = statusLine();
  private prURL?: string;

  constructor(public lesson: Lesson, private readonly repo: string, private readonly rights: LessonRights, private readonly get: typeof fetch,
    private readonly settled: (was: string) => void) {
    this.el.append(this.view, this.refused, this.answer, this.editor);
    this.draw();
  }

  // take redraws what the row says of the lesson. An open form stays, with what was typed in it.
  private take(l: Lesson, words = ""): void {
    const was = this.lesson.state;
    this.lesson = l;
    this.refused.textContent = "";
    this.answer.textContent = words;
    this.draw();
    this.settled(was);
  }

  private refuse = (e: unknown) => { if (!(e instanceof SignInRequired)) this.refused.textContent = said(e); };

  private draw(): void {
    const l = this.lesson;
    this.el.id = l.id;
    this.el.dataset.state = l.state;
    this.el.setAttribute("aria-label", `Lesson ${l.id}`);
    const head = el("div", { className: "lesson-head" });
    head.append(el("span", { className: "lesson-id", textContent: l.id }));
    if (l.state !== "active") head.append(statePill(l.state, toneOf(l.state)));
    if (l.state === "suspended") {
      head.append(el("span", { className: "lesson-attention", textContent: `${plural(l.notRelevantCount || 3, "person", "people")} marked it not relevant` }));
    }
    if (l.readyToCodify) head.append(statePill("ready to codify", "info", "Used often and never contested: it can move into the repository's own notes"));
    const parts = [head, el("p", { className: "lesson-text", textContent: l.text }), facts(l)];
    if (this.rights.edit && l.votes?.length) {
      parts.push(el("p", { className: "lesson-votes", textContent: `Marked not relevant by ${l.votes.map((v) => (v.roomID ? `${personOf(v.actor)} (${v.roomID})` : personOf(v.actor))).join(", ")}` }));
    }
    const acts = this.acts();
    if (acts.childElementCount > 0) parts.push(acts);
    this.view.replaceChildren(...parts);
  }

  private acts(): HTMLElement {
    const l = this.lesson;
    const { repo, get, rights } = this;
    const box = el("div", { className: "lesson-actions" });
    if (rights.edit && l.state !== "codified" && l.state !== "dismissed") box.append(named(button("Edit", "edit-lesson", () => this.edit()), `Edit ${l.id}`));
    if (rights.stop && l.state === "active") {
      const stop = named(button("Stop", "stop-lesson", () => askInPlace(stop, {
        ...stopLessonAsk(l.id), onConfirm: async () => this.take(await actOnLesson(repo, l.number, { action: "stop" }, get)),
      })), `Stop ${l.id}`);
      box.append(stop);
    }
    if (rights.resume && ["stopped", "suspended", "dormant"].includes(l.state)) {
      const resume = named(button("Resume", "resume-lesson", () => {
        this.refused.textContent = "";
        busy(resume, "Resuming…", async () => this.take(await actOnLesson(repo, l.number, { action: "resume" }, get))).catch(this.refuse);
      }), `Resume ${l.id}`);
      box.append(resume);
    }
    if (l.codifyPR) box.append(pullRequestLink(repo, l.codifyPR, this.prURL));
    else if (rights.codify && l.state === "active") {
      const codify = named(button("Codify", "codify-lesson", () => askInPlace(codify, {
        title: `Codify ${l.id}?`,
        consequence: `Opens a pull request in ${repo} that adds this lesson to the steering note of ${l.class || "its task class"}. A person merges it.`,
        cost: "Costs nothing: no agent runs.",
        confirmLabel: "Open the pull request",
        onConfirm: async () => {
          const { lesson, pullRequest: pr } = await codifyLesson(repo, l.number, get);
          this.prURL = pr.url;
          this.take({ ...lesson, codifyPR: lesson.codifyPR ?? pr.number }, pr.created ? `Opened pull request #${pr.number}.` : `Pull request #${pr.number} is already open.`);
          this.el.querySelector<HTMLElement>(".lesson-pr-link")?.focus();
        },
      })), `Codify ${l.id}`);
      box.append(codify);
    }
    return box;
  }

  // edit opens the form; pressed again it goes to it. Only Save and Cancel close it.
  private edit(): void {
    const at = this.editor.querySelector("textarea");
    if (at) { at.focus(); return; }
    let version = this.lesson.version;
    const id = this.lesson.id;
    const form = el("form", { className: "lesson-edit-form" });
    form.dataset.act = "edit-lesson-form";
    const f = ruleFields(this.lesson);
    const refused = alertLine();
    const save = named(el("button", { type: "submit", className: "primary", textContent: "Save" }), `Save ${id}`);
    const close = () => {
      this.editor.replaceChildren();
      this.view.querySelector<HTMLElement>('[data-act="edit-lesson"]')?.focus();
    };
    const cancel = named(button("Cancel", "cancel-edit-lesson", close), `Cancel the edit of ${id}`);
    const actions = el("div", { className: "lesson-actions" });
    actions.append(save, cancel);
    form.append(f.rule, f.row, refused, actions);
    form.onsubmit = (ev) => {
      ev.preventDefault();
      if (save.disabled) return;
      refused.textContent = "";
      const v = f.values();
      if (!v.text) { refused.textContent = "Write the rule first."; f.text.focus(); return; }
      busy(save, "Saving…", async () => {
        const l = await editLesson(this.repo, this.lesson.number, { version, ...v }, this.get);
        this.take(l, `Saved ${id}.`);
        close();
      }).catch(async (e: unknown) => {
        if (e instanceof SignInRequired) return;
        refused.textContent = said(e);
        if (!(e instanceof LessonError) || e.code !== "version_conflict") return;
        // Someone else saved first. Show theirs above, keep what was typed here, and let the next Save replace it.
        const theirs = await fetchLessons(this.repo, "", this.get).then((d) => d.lessons?.find((l) => l.number === this.lesson.number)).catch(() => undefined);
        if (!theirs || !this.editor.contains(form)) return;
        version = theirs.version;
        this.take(theirs);
        refused.textContent = `Someone else changed ${id} while you were writing. Theirs is shown above; Save replaces it with yours.`;
      });
    };
    this.editor.replaceChildren(form);
    f.text.focus();
  }
}
