// SPDX-License-Identifier: Apache-2.0

// The Skills tab of /learning: the default branch's run skills with what runs were offered and
// loaded, a skill's detail, the maintainer's stop, and above them the Recommended section
// (skill-recs.ts). Its only outcome is the broker's 30-day counts line (D41): no score, cost or
// rate; and no editor (D37). Every untrusted string enters the DOM as text.

import { SignInRequired } from "./api";
import { el, labelled, renderFetchError } from "./controls";
import { timeEl } from "./duration";
import { icon } from "./icons";
import { markdown } from "./render";
import { breadcrumb } from "./settings";
import { renderRecommended } from "./skill-recs";
import { actOnSkill, fetchRecommendations, fetchSkill, fetchSkills, type SkillDetailResponse, type SkillView, type SkillViewer } from "./skills-api";

export type Notify = (msg: string, tone?: "ok" | "bad" | "") => void;

// One sentence per refusal code in skills.Refusals.
export const REFUSALS: Record<string, string> = {
  skill_md_too_large: "SKILL.md is over 32 KiB",
  too_many_files: "it has more than 64 files",
  file_too_large: "a file is over 256 KiB",
  skill_too_large: "the skill is over 1 MiB",
  not_text: "a file is not UTF-8 text",
  invisible_characters: "a file holds control or invisible characters",
  not_a_file: "it holds a symlink or a submodule",
  refused_type: "it holds a binary, bytecode or archive file",
  bad_frontmatter: "its frontmatter is invalid",
  bad_roles: "maku-roles names a role runs cannot have",
  over_limit: "its roles already have 20 skills",
  secret_found: "its SKILL.md or description looks like it holds a secret",
  stopped: "a maintainer stopped it",
};

// History actions as human-readable past-tense verbs.
const HISTORY_ACTIONS: Record<string, string> = { stop: "Stopped", resume: "Resumed" };

const fmtTime = (iso: string) => new Date(iso).toLocaleString();
const errText = (err: unknown) => (err instanceof Error ? err.message : String(err));

// A skill's state as a word plus a colour (DESIGN.md › The Word-and-Colour Rule); the sentence
// below it says why.
const PILLS: Record<SkillView["state"], [string, "ok" | "bad" | "warn"]> = {
  offered: ["Offered", "ok"],
  stopped: ["Stopped", "bad"],
  refused: ["Not offered", "warn"],
};

function statePill(s: SkillView): HTMLElement {
  const [word, tone] = PILLS[s.state] ?? [s.state, "muted"];
  const pill = el("span", { className: "state-pill skill-pill", textContent: word });
  pill.dataset.tone = tone;
  return pill;
}

function skillHead(heading: HTMLElement, s: SkillView): HTMLElement {
  const head = el("div", { className: "skill-head" });
  head.append(heading, statePill(s));
  return head;
}

// learningErrorCard is a failed load on /learning: a card naming what failed, the broker's
// message, and Retry, in place of the content it could not load.
export function learningErrorCard(title: string, message: string, onRetry: () => void): HTMLElement {
  const card = el("section", { className: "lessons-empty lessons-error" });
  card.append(el("h2", { textContent: title }), renderFetchError(message, onRetry));
  return card;
}

function stateLine(s: SkillView): HTMLElement {
  if (s.state === "refused") return el("p", { className: "skill-state", textContent: `Not offered: ${REFUSALS[s.refusal ?? ""] ?? s.refusal ?? "refused"}.` });
  if (s.state === "stopped") {
    const gone = s.onDefaultBranch ? "" : " No longer on the default branch.";
    return el("p", { className: "skill-state", textContent: `Stopped by ${s.stoppedBy ?? "a maintainer"}${s.stoppedAt ? ` on ${fmtTime(s.stoppedAt)}` : ""}${s.stopReason ? `: ${s.stopReason}` : "."}${gone}` });
  }
  const over = s.overLimit?.length ? ` Not offered to ${s.overLimit.join(", ")}: over the 20-skill limit.` : "";
  return el("p", { className: "skill-state", textContent: `Offered to ${s.roles.join(", ")}.${over}` });
}

function counts(s: SkillView): HTMLElement {
  const size = s.onDefaultBranch && s.skillMDSize > 0 ? ` · ${bytes(s.skillMDSize)}, ${s.fileCount} ${s.fileCount === 1 ? "file" : "files"}` : "";
  return el("p", { className: "skill-counts", textContent:
    `Offered ${s.offered} · Loaded ${s.loaded} · Last load ${s.lastLoad ? fmtTime(s.lastLoad) : "never"}${size}` });
}

// outcomeLine is the broker's 30-day outcome line as served, or nothing.
function outcomeLine(s: SkillView): HTMLElement[] {
  return s.outcome ? [el("p", { className: "skill-outcome", textContent: s.outcome })] : [];
}

// splitFrontMatter takes a SKILL.md's leading front matter off its body. The broker has already
// parsed it (name, description, maku-roles arrive as fields), so the page only cuts it, and only
// when it is the simple shape: an opening "---" line, key, list or indented lines, and a closing
// "---" or "..." within 64 lines. On any doubt the text is returned whole, front matter and all,
// rather than guess where the instructions start.
export function splitFrontMatter(text: string): { body: string; stripped: boolean } {
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  if (lines[0]?.trimEnd() !== "---") return { body: text, stripped: false };
  for (let i = 1; i < lines.length && i <= 64; i++) {
    const line = lines[i];
    if (line.trimEnd() === "---" || line.trimEnd() === "...") {
      return { body: lines.slice(i + 1).join("\n").replace(/^\s*\n/, ""), stripped: true };
    }
    if (line.trim() === "" || /^\s*#/.test(line) || /^\s/.test(line) || /^- /.test(line) || /^[A-Za-z0-9_.-]+\s*:/.test(line)) continue;
    break;
  }
  return { body: text, stripped: false };
}

// bytes is a size in the unit the refusals use: bytes under 1 KiB, else KiB to one place.
export function bytes(n: number): string {
  return n < 1024 ? `${n} B` : `${(n / 1024).toFixed(1).replace(/\.0$/, "")} KiB`;
}

// The repository's own text, rendered by chat's safe renderer (HTML off, web links only). Its
// headings move down two levels so they sit under the page's h1 and the skill's h2.
function skillBody(text: string): HTMLElement {
  const md = markdown(text);
  for (const h of Array.from(md.querySelectorAll("h1, h2, h3, h4, h5, h6"))) {
    const level = Math.min(6, Number(h.tagName[1]) + 2);
    const moved = document.createElement(`h${level}`);
    moved.append(...Array.from(h.childNodes));
    h.replaceWith(moved);
  }
  return md;
}

// A fact list: eyebrow labels over mono values, the details panel's and the stats' shape.
function facts(className: string, rows: [string, string | Node][]): HTMLDListElement {
  const dl = el("dl", { className });
  for (const [k, v] of rows) {
    const item = el("div", {});
    const dd = el("dd", {});
    dd.append(v);
    item.append(el("dt", { textContent: k }), dd);
    dl.append(item);
  }
  return dl;
}

function sideHeading(text: string): HTMLElement {
  return el("h3", { className: "skill-side-heading", textContent: text });
}

// skillDetail is one skill's page: the instructions on the left, and beside them its state,
// counts, actions and links, then its files and the runs that loaded it. On a narrow screen the
// state card comes first, the instructions next, the files and runs last.
function skillDetail(repo: string, d: SkillDetailResponse, get: typeof fetch, setNotice: Notify, reload: () => void): Node[] {
  const s = d.skill;
  const crumb = breadcrumb([["All skills", `/learning?${new URLSearchParams({ repo, tab: "skills" })}`], [s.name]]);
  crumb.querySelector("a")?.prepend(icon("back"));
  const head = el("header", { className: "skill-detail-head" });
  head.append(skillHead(el("h2", { textContent: s.name }), s));
  if (s.description) head.append(el("p", { className: "skill-lead", textContent: s.description }));

  // State, counts, actions, links.
  const summary = el("section", { className: "skill-card skill-summary" });
  summary.setAttribute("aria-label", "Status");
  const lastLoad: string | Node = s.lastLoad ? timeEl(Date.now() - new Date(s.lastLoad).getTime(), s.lastLoad, "ago") : "never";
  summary.append(stateLine(s), facts("skill-stats", [["Offered", String(s.offered)], ["Loaded", String(s.loaded)], ["Last load", lastLoad]]),
    ...outcomeLine(s));
  const ctl = stopControls(repo, s, d.viewer, get, setNotice, reload);
  if (ctl) summary.append(ctl);
  const links = el("p", { className: "skill-links" });
  if (d.links.file) {
    const edit = el("a", { href: d.links.file, textContent: "Edit on GitHub", rel: "noopener noreferrer", target: "_blank" });
    edit.dataset.act = "edit-on-github";
    links.append(edit);
  }
  links.append(el("a", { href: d.links.history, textContent: "History on GitHub", rel: "noopener noreferrer", target: "_blank" }));
  summary.append(links);

  // The instructions: what the front matter said as a fact panel, then the body.
  const doc = el("article", { className: "skill-doc" });
  doc.setAttribute("aria-label", `SKILL.md of ${s.name}`);
  const roles = el("span", { className: "skill-roles" });
  for (const r of s.roles) roles.append(el("span", { className: "chip", textContent: r }));
  const meta: [string, string | Node][] = [["Name", s.name], ["Roles", s.roles.length ? roles : "none"]];
  if (d.commit) meta.push(["Pinned at", d.commit.slice(0, 7)]);
  if (s.onDefaultBranch && s.skillMDSize > 0) meta.push(["Size", `${bytes(s.skillMDSize)} · ${s.fileCount} ${s.fileCount === 1 ? "file" : "files"}`]);
  doc.append(facts("skill-meta", meta));
  if (d.text) doc.append(skillBody(splitFrontMatter(d.text).body));
  else if (!s.onDefaultBranch) doc.append(el("p", { className: "skill-state", textContent: "SKILL.md is not on the default branch any more." }));
  else if (s.state === "refused") doc.append(el("p", { className: "skill-state", textContent: REFUSALS[s.refusal ?? ""] ?? "This skill was refused and its SKILL.md was not served." }));
  else doc.append(el("p", { className: "skill-state", textContent: "SKILL.md was not served." }));

  // Files, the runs that loaded it, and its stops and resumes.
  const more = el("section", { className: "skill-card skill-more" });
  more.setAttribute("aria-label", "Files and runs");
  if (s.files.length) {
    const files = el("ul", { className: "skill-files" });
    for (const f of s.files) {
      const li = el("li", {});
      li.append(el("code", { textContent: f.path }), el("span", { className: "skill-size", textContent: bytes(f.size) }));
      files.append(li);
    }
    more.append(sideHeading("Files"), files);
  }
  const runs = el("ul", { className: "skill-runs" });
  for (const r of d.runs) {
    const li = el("li", {});
    const meta = el("span", { className: "skill-run-meta" });
    meta.append(`${r.role} · `, timeEl(Date.now() - new Date(r.at).getTime(), r.at, "ago"));
    li.append(el("a", { href: `/r/${r.roomID}`, textContent: `Room ${r.roomID}` }), meta);
    runs.append(li);
  }
  if (d.runs.length === 0) runs.append(el("li", { className: "skill-state", textContent: "No run has loaded it yet." }));
  more.append(sideHeading("Runs that loaded it"), runs);
  if (d.history.length) {
    const history = el("ul", { className: "skill-history" });
    for (const h of d.history) {
      const verb = HISTORY_ACTIONS[h.action] ?? h.action;
      history.append(el("li", { textContent: `${verb} by ${h.actor} on ${fmtTime(h.at)}${h.reason ? `: ${h.reason}` : ""}` }));
    }
    more.append(sideHeading("Stops and resumes"), history);
  }

  const grid = el("div", { className: "skill-detail" });
  grid.append(summary, doc, more);
  return [crumb, head, grid];
}

// stopSkillForm asks for the reason a stop needs and posts it; done runs after a saved stop.
export function stopSkillForm(repo: string, name: string, get: typeof fetch, setNotice: Notify, done: () => void, onCancel?: () => void): HTMLFormElement {
  const form = el("form", { className: "skill-stop-form" });
  form.dataset.act = "stop-skill-reason";
  const reason = el("textarea", { name: "reason", rows: 2, maxLength: 500, required: true,
    placeholder: `Why stop ${name}?` });
  // Stop is reversible but not an approval: the ghost destructive button, never the blue primary.
  const go = el("button", { type: "submit", className: "deny", textContent: "Stop now" });
  form.append(labelled("Reason, shown to everyone", reason), go);
  let cancel: HTMLButtonElement | undefined;
  if (onCancel) {
    cancel = el("button", { type: "button", textContent: "Cancel" });
    cancel.dataset.act = "cancel-stop-skill";
    cancel.onclick = onCancel;
    form.append(cancel);
    form.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape" && !go.disabled) {
        ev.preventDefault();
        onCancel();
      }
    });
  }
  const setBusy = (busy: boolean) => {
    reason.disabled = busy;
    go.disabled = busy;
    if (cancel) cancel.disabled = busy;
    go.textContent = busy ? "Stopping…" : "Stop now";
    if (busy) go.setAttribute("aria-busy", "true");
    else go.removeAttribute("aria-busy");
  };
  form.onsubmit = (ev) => {
    ev.preventDefault();
    if (go.disabled) return;
    if (!reason.value.trim()) { setNotice("Give a reason for stopping the skill.", "bad"); return; }
    setBusy(true);
    actOnSkill(repo, name, "stop", reason.value.trim(), get)
      .then(() => { setNotice(`${name} stopped: no run can load it from now.`, "ok"); done(); })
      .catch((err: unknown) => { setBusy(false); if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad"); });
  };
  queueMicrotask(() => reason.focus());
  return form;
}

function stopControls(repo: string, s: SkillView, viewer: SkillViewer, get: typeof fetch, setNotice: Notify, reload: () => void): HTMLElement | null {
  const box = el("div", { className: "skill-actions" });
  if (s.state === "stopped" && viewer.canResume) {
    const b = el("button", { type: "button", textContent: "Resume" });
    b.dataset.act = "resume-skill";
    b.setAttribute("aria-label", `Resume ${s.name}`);
    b.onclick = () => {
      b.disabled = true;
      actOnSkill(repo, s.name, "resume", "", get)
        .then(() => { setNotice(`${s.name} resumed: runs list it again from now.`, "ok"); reload(); })
        .catch((err: unknown) => { b.disabled = false; if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad"); });
    };
    box.append(b);
  } else if (s.state !== "stopped" && viewer.canStop) {
    const b = el("button", { type: "button", textContent: "Stop" });
    b.dataset.act = "stop-skill";
    b.setAttribute("aria-label", `Stop ${s.name}`);
    const restore = () => { box.replaceChildren(b); b.focus(); };
    b.onclick = () => box.replaceChildren(stopSkillForm(repo, s.name, get, setNotice, reload, restore));
    box.append(b);
  }
  return box.childElementCount > 0 ? box : null;
}

function skillLink(repo: string, name: string): string {
  return `/learning?${new URLSearchParams({ repo, tab: "skills", skill: name })}`;
}

// draws numbers each host's latest renderSkillsTab call.
const draws = new WeakMap<HTMLElement, number>();

// renderSkillsTab draws the list, or one skill's detail, into host and resolves true once drawn.
// isCurrent is the caller's guard against a newer load: once it is false, a fetch that returns
// late draws nothing, so one repository's list never lands under another's picker. onRetry, when
// given, is what the error card's Retry runs instead of redrawing the tab alone: the page's own load,
// which also settles the repository select.
export async function renderSkillsTab(host: HTMLElement, repo: string, get: typeof fetch, setNotice: Notify, skill?: string,
  isCurrent: () => boolean = () => true, onRetry?: () => void): Promise<boolean> {
  const caller = isCurrent;
  const reload = () => void renderSkillsTab(host, repo, get, setNotice, skill, caller, onRetry);
  // Each draw of host takes the next number: a reload that answers after a newer one draws nothing.
  const mine = (draws.get(host) ?? 0) + 1;
  draws.set(host, mine);
  isCurrent = () => caller() && draws.get(host) === mine;
  try {
    if (skill) {
      const d = await fetchSkill(repo, skill, get);
      if (!isCurrent()) return false;
      host.replaceChildren(...skillDetail(repo, d, get, setNotice, reload));
      return true;
    }
    // Recommendations never hold up the list: it is drawn first, and their section fills a slot.
    const recsP = fetchRecommendations(repo, get);
    const data = await fetchSkills(repo, get);
    if (!isCurrent()) return false;
    const slot = el("div", { className: "rec-slot" });
    const fillRecs = async (): Promise<boolean> => {
      const recs = await recsP;
      if (!isCurrent()) return false;
      slot.replaceWith(renderRecommended(repo, recs, get, setNotice, reload, isCurrent));
      return true;
    };
    if (!data.enabled) {
      const card = el("section", { className: "lessons-off" });
      card.append(el("h2", { textContent: "Skills need the factory" }),
        el("p", { textContent: "Run skills are read from the repository's default branch through maku-factory. Ask an operator to set the broker's factoryURL." }));
      host.replaceChildren(card);
      return true;
    }
    const list = data.skills ?? [];
    if (list.length === 0) {
      const empty = el("section", { className: "lessons-empty" });
      empty.append(el("h2", { textContent: "No run skills yet" }),
        el("p", { textContent: `Add a directory under .agents/skills/ on ${repo}'s default branch whose SKILL.md metadata has maku-roles, for example: maku-roles: "implementer tester".` }));
      host.replaceChildren(slot, empty);
      return fillRecs();
    }
    const viewer = data.viewer ?? { canStop: false, canResume: false };
    // The list opens with an h2 under the page's h1, naming the repository and the commit read.
    const heading = el("h2", { className: "skills-heading", textContent: `Skills on ${data.repository || repo}` });
    if (data.commit) heading.append(" · ", el("code", { textContent: data.commit.slice(0, 7) }));
    const intro = el("p", { className: "skills-intro" });
    intro.append("Skills are written in the repository's ", el("code", { textContent: ".agents/skills/" }),
      " folder. Runs read them. Maku does not edit skills: write them there. Maku recommends where a skill would help; drafting one files an issue a run turns into a pull request.");
    const rows = el("div", { className: "skills-list" });
    for (const s of list) {
      const row = el("section", { className: "skill-row" });
      const title = el("h3", {});
      title.append(el("a", { href: skillLink(repo, s.name), textContent: s.name }));
      row.append(skillHead(title, s));
      if (s.description) row.append(el("p", { textContent: s.description }));
      row.append(stateLine(s), counts(s), ...outcomeLine(s));
      if (s.neverLoaded) row.append(el("span", { className: "skill-flag", textContent: "Never loaded" }));
      if (s.source?.["github-repo"]) row.append(el("p", { className: "skill-source", textContent: `Imported from ${s.source["github-repo"]} at ${(s.source["github-tree-sha"] ?? "").slice(0, 7)}` }));
      const ctl = stopControls(repo, s, viewer, get, setNotice, reload);
      if (ctl) row.append(ctl);
      rows.append(row);
    }
    host.replaceChildren(slot, heading, intro, rows);
    return fillRecs();
  } catch (err) {
    if (!isCurrent()) return false;
    if (err instanceof SignInRequired) host.replaceChildren();
    else host.replaceChildren(learningErrorCard(skill ? `Couldn't load ${skill} from ${repo}` : `Couldn't load skills for ${repo}`, errText(err), onRetry ?? reload));
    return false;
  }
}
