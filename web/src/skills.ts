// SPDX-License-Identifier: Apache-2.0

// The Skills tab of /learning: the default branch's run skills with what runs were offered and
// loaded, a skill's detail, and the maintainer's stop. It shows no outcome, cost or verdict
// (spec D13), and no editor (D17). Every untrusted string enters the DOM as text.

import { SignInRequired } from "./api";
import { el, labelled, renderFetchError } from "./controls";
import { actOnSkill, fetchSkill, fetchSkills, type SkillView, type SkillViewer } from "./skills-api";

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
  const size = s.onDefaultBranch && s.skillMDSize > 0 ? ` · ${s.skillMDSize} bytes, ${s.fileCount} files` : "";
  return el("p", { className: "skill-counts", textContent:
    `Offered ${s.offered} · Loaded ${s.loaded} · Last load ${s.lastLoad ? fmtTime(s.lastLoad) : "never"}${size}` });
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
  if (onCancel) {
    const cancel = el("button", { type: "button", textContent: "Cancel" });
    cancel.dataset.act = "cancel-stop-skill";
    cancel.onclick = onCancel;
    form.append(cancel);
  }
  form.onsubmit = (ev) => {
    ev.preventDefault();
    if (!reason.value.trim()) { setNotice("Give a reason for stopping the skill.", "bad"); return; }
    go.disabled = true;
    actOnSkill(repo, name, "stop", reason.value.trim(), get)
      .then(() => { setNotice(`${name} stopped: no run can load it from now.`, "ok"); done(); })
      .catch((err: unknown) => { go.disabled = false; if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad"); });
  };
  queueMicrotask(() => reason.focus());
  return form;
}

function stopControls(repo: string, s: SkillView, viewer: SkillViewer, get: typeof fetch, setNotice: Notify, reload: () => void): HTMLElement | null {
  const box = el("div", { className: "skill-actions" });
  if (s.state === "stopped" && viewer.canResume) {
    const b = el("button", { type: "button", textContent: "Resume" });
    b.dataset.act = "resume-skill";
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
    const restore = () => box.replaceChildren(b);
    b.onclick = () => box.replaceChildren(stopSkillForm(repo, s.name, get, setNotice, reload, restore));
    box.append(b);
  }
  return box.childElementCount > 0 ? box : null;
}

function skillLink(repo: string, name: string): string {
  return `/learning?${new URLSearchParams({ repo, tab: "skills", skill: name })}`;
}

// renderSkillsTab draws the list, or one skill's detail, into host and resolves true once drawn.
// isCurrent is the caller's guard against a newer load: once it is false, a fetch that returns
// late draws nothing, so one repository's list never lands under another's picker. onRetry, when
// given, is what the error card's Retry runs instead of redrawing the tab alone: the page's own load,
// which also settles the repository select.
export async function renderSkillsTab(host: HTMLElement, repo: string, get: typeof fetch, setNotice: Notify, skill?: string,
  isCurrent: () => boolean = () => true, onRetry?: () => void): Promise<boolean> {
  const reload = () => void renderSkillsTab(host, repo, get, setNotice, skill, isCurrent, onRetry);
  try {
    if (skill) {
      const d = await fetchSkill(repo, skill, get);
      if (!isCurrent()) return false;
      const back = el("a", { href: `/learning?${new URLSearchParams({ repo, tab: "skills" })}`, textContent: "All skills" });
      const nodes: Node[] = [back, skillHead(el("h2", { textContent: d.skill.name }), d.skill), el("p", { textContent: d.skill.description }), stateLine(d.skill), counts(d.skill)];
      const ctl = stopControls(repo, d.skill, d.viewer, get, setNotice, reload);
      if (ctl) nodes.push(ctl);
      const links = el("p", {});
      if (d.links.file) {
        const edit = el("a", { href: d.links.file, textContent: "Edit on GitHub", rel: "noopener noreferrer", target: "_blank" });
        edit.dataset.act = "edit-on-github";
        links.append(edit, " · ");
      }
      links.append(el("a", { href: d.links.history, textContent: "History on GitHub", rel: "noopener noreferrer", target: "_blank" }));
      nodes.push(links);
      if (d.text) {
        // A scroller the keyboard can reach, named for what it holds: the repository's own text.
        const pre = el("pre", { className: "skill-text", textContent: d.text, tabIndex: 0 });
        pre.setAttribute("aria-label", `SKILL.md of ${d.skill.name}`);
        nodes.push(pre);
      }
      const files = el("ul", { className: "skill-files" });
      for (const f of d.skill.files) files.append(el("li", { textContent: `${f.path} (${f.size} bytes)` }));
      if (d.skill.files.length) nodes.push(el("h3", { textContent: "Files" }), files);
      const runs = el("ul", { className: "skill-runs" });
      for (const r of d.runs) {
        const li = el("li", {});
        li.append(el("a", { href: `/r/${r.roomID}`, textContent: `Run ${r.runID}` }), ` · ${r.role} · ${fmtTime(r.at)}`);
        runs.append(li);
      }
      if (d.runs.length === 0) runs.append(el("li", { textContent: "No run has loaded it yet." }));
      nodes.push(el("h3", { textContent: "Runs that loaded it" }), runs);
      if (d.history.length) {
        const history = el("ul", { className: "skill-history" });
        for (const h of d.history) history.append(el("li", { textContent: `${h.action} by ${h.actor} on ${fmtTime(h.at)}${h.reason ? `: ${h.reason}` : ""}` }));
        nodes.push(el("h3", { textContent: "Stops and resumes" }), history);
      }
      host.replaceChildren(...nodes);
      return true;
    }
    const data = await fetchSkills(repo, get);
    if (!isCurrent()) return false;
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
      host.replaceChildren(empty);
      return true;
    }
    const viewer = data.viewer ?? { canStop: false, canResume: false };
    // The list opens with an h2 under the page's h1, naming the repository and the commit read.
    const heading = el("h2", { className: "skills-heading", textContent: `Skills on ${data.repository || repo}` });
    if (data.commit) heading.append(" · ", el("code", { textContent: data.commit.slice(0, 7) }));
    const rows = el("div", { className: "skills-list" });
    for (const s of list) {
      const row = el("section", { className: "skill-row" });
      const title = el("h3", {});
      title.append(el("a", { href: skillLink(repo, s.name), textContent: s.name }));
      row.append(skillHead(title, s));
      if (s.description) row.append(el("p", { textContent: s.description }));
      row.append(stateLine(s), counts(s));
      if (s.neverLoaded) row.append(el("span", { className: "skill-flag", textContent: "Never loaded" }));
      if (s.source?.["github-repo"]) row.append(el("p", { className: "skill-source", textContent: `Imported from ${s.source["github-repo"]} at ${(s.source["github-tree-sha"] ?? "").slice(0, 7)}` }));
      const ctl = stopControls(repo, s, viewer, get, setNotice, reload);
      if (ctl) row.append(ctl);
      rows.append(row);
    }
    host.replaceChildren(heading, rows);
    return true;
  } catch (err) {
    if (!isCurrent()) return false;
    if (err instanceof SignInRequired) host.replaceChildren();
    else host.replaceChildren(learningErrorCard(skill ? `Couldn't load ${skill} from ${repo}` : `Couldn't load skills for ${repo}`, errText(err), onRetry ?? reload));
    return false;
  }
}
