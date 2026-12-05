// SPDX-License-Identifier: Apache-2.0

// Skill requests (skills design D15, D36): a request is an ordinary issue whose first lines the
// factory reads. The Skills and Lessons tabs file it through the existing hand-off with a drafted
// issue, so the planner never rewrites those lines; the draft holds the template sanitize.CheckDraft
// accepts. A viewer the hand-off cannot start for under local sign-in (not_linked, access_unwired,
// repository_unverified, refused by create or check alike) gets GitHub's new-issue form pre-filled with the same issue and the trigger label instead. Every
// string enters the DOM as text.

import { api, SignInRequired } from "./api";
import { el, labelled } from "./controls";
import { safeLink } from "./summary";

export interface SkillRequestDraft {
  sentence: string;
  lessons?: number[];
}

/** The factory's bounds on a generate request (internal/factory/skillrequest). */
export const maxSentence = 1024;
export const maxLessons = 8;
const maxTitleSentence = 60;
const triggerLabel = "factory/ready";
// GitHub refuses a new-issue URL much past 8 KB; stay under it.
const maxIssueURL = 7500;

// The refusals a GitHub issue still gets past: the maintainer labels it there. Under local sign-in
// the draft hand-off answers them before any check does (403 not_linked, 503 repository_unverified),
// and the check reports them as canStartWhy (not_linked, access_unwired).
const onGitHubWhy = new Set(["not_linked", "access_unwired", "repository_unverified"]);

/** HandoffRefused is a hand-off route's refusal: code is the response's error. */
class HandoffRefused extends Error {
  constructor(readonly code: string, message: string) {
    super(message);
  }
}

/** SkillRequestOnGitHub is a request the hand-off cannot start: url is GitHub's pre-filled form. */
export class SkillRequestOnGitHub extends Error {
  constructor(readonly url: string) {
    super("Tasks cannot be started from this sign-in; file the request on GitHub instead.");
  }
}

/** skillRequestIssue is the issue a request files: `skill: generate …`, then `lessons: …` when any. */
export function skillRequestIssue(d: SkillRequestDraft): { title: string; body: string } {
  const sentence = d.sentence.replace(/\s+/g, " ").trim();
  const lessons = [...new Set(d.lessons ?? [])].slice(0, maxLessons).map((n) => `L-${n}`);
  const lines = [`skill: generate ${sentence}`];
  if (lessons.length > 0) lines.push(`lessons: ${lessons.join(" ")}`);
  lines.push(
    "",
    "## Goal",
    "",
    // Quoted, so a sentence such as "## Requirements" or "``` x" is never a heading or a fence.
    `> ${sentence}`,
    "",
    "## Requirements",
    "",
    "- Add one directory, `.agents/skills/<name>/`, whose `SKILL.md` frontmatter sets `name`, `description` and `maku-roles`.",
    "- The pull request body has four sections: Request, Lessons used, Already documented, Should load / should not load.",
  );
  if (lessons.length > 0) lines.push(`- Codify the lessons ${lessons.join(", ")}.`);
  lines.push(
    "",
    // Names the path the change touches, so the hand-off's floor asks no scope question (C1).
    "## Scope",
    "",
    "Touches: `.agents/skills/<name>/` only.",
    "",
    "## Acceptance check",
    "",
    "- `.agents/skills/<name>/SKILL.md` exists.",
    "- Its frontmatter parses.",
    "- Nothing outside `.agents/skills/` changes.",
  );
  const points = Array.from(sentence);
  const short = points.length > maxTitleSentence ? `${points.slice(0, maxTitleSentence - 1).join("").trimEnd()}…` : sentence;
  return { title: `skills: ${short}`, body: lines.join("\n") };
}

/** skillIssueURL is GitHub's new-issue form on repository, pre-filled with issue and the trigger label. */
export function skillIssueURL(repository: string, issue: { title: string; body: string }): string {
  const [owner, name] = repository.split("/");
  const build = (body: string) => {
    const q = new URLSearchParams({ title: issue.title, body, labels: triggerLabel });
    return `https://github.com/${encodeURIComponent(owner)}/${encodeURIComponent(name ?? "")}/issues/new?${q.toString()}`;
  };
  let url = build(issue.body);
  if (url.length <= maxIssueURL) return url;
  // Too long: the Goal repeats the first line's sentence, so point at it instead of copying it.
  const lean = issue.body.replace(/(## Goal\n\n)> .*\n/, "$1> See the first line.\n");
  url = build(lean);
  if (url.length <= maxIssueURL) return url;
  // Still too long: keep the lines the factory reads, and let the maintainer add the rest.
  return build(lean.split("\n## Goal")[0]);
}

async function postJSON(path: string, payload: unknown, get: typeof fetch): Promise<any> {
  const r = await api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload) }, get);
  const data = await r.json().catch(() => ({}));
  if (!r.ok) {
    const code = typeof data.error === "string" ? data.error : "";
    throw new HandoffRefused(code, data.message || code || `request failed (${r.status})`);
  }
  return data;
}

/**
 * fileSkillRequest files d on repo as the viewer: create with a drafted issue, check, start. It
 * throws SkillRequestOnGitHub when create or check refuses with, or the check answers, a reason a
 * GitHub issue gets past (onGitHubWhy).
 */
export async function fileSkillRequest(
  repo: string,
  d: SkillRequestDraft,
  get: typeof fetch = fetch,
): Promise<{ issue: number; url: string }> {
  const issue = skillRequestIssue(d);
  const onGitHub = (err: unknown): never => {
    if (err instanceof HandoffRefused && onGitHubWhy.has(err.code)) throw new SkillRequestOnGitHub(skillIssueURL(repo, issue));
    throw err;
  };
  const created = await postJSON("/api/handoffs", { repository: repo, issues: [{ ...issue, outcome: "change" }] }, get).catch(onGitHub);
  const id = encodeURIComponent(created.id);
  const checked = await postJSON(`/api/handoffs/${id}/check`, {}, get).catch(onGitHub);
  if (!checked.canStart) {
    if (onGitHubWhy.has(checked.canStartWhy)) throw new SkillRequestOnGitHub(skillIssueURL(repo, issue));
    throw new Error("You cannot start a task in this repository.");
  }
  const started = await postJSON(`/api/handoffs/${id}/start`, { hash: checked.hash }, get);
  return { issue: started.issue, url: started.url };
}

/** skillRequestForm asks for one sentence and files the request, codifying lessons when given. */
export function skillRequestForm(
  repo: string,
  get: typeof fetch,
  lessons: number[] = [],
  onDone: (msg: string) => void = () => {},
): HTMLFormElement {
  const form = el("form", { className: "skill-request-form" });
  form.dataset.act = "skill-request";
  const prompt = lessons.length
    ? `Codify ${lessons.map((n) => `L-${n}`).join(", ")} into a skill. Describe the skill in one sentence:`
    : "Describe the skill in one sentence:";
  const input = el("textarea", { name: "sentence", maxLength: maxSentence, rows: 2 });
  const label = labelled(prompt, input, "skill-request-field");
  const submit = el("button", { type: "submit", className: "primary", textContent: "File the request" });
  let filed = false;
  const status = el("p", { className: "skill-request-status" });
  status.setAttribute("role", "status");
  form.append(label, submit, status);
  form.onsubmit = (ev) => {
    ev.preventDefault();
    if (filed) return;
    const sentence = input.value.trim();
    if (!sentence) {
      status.textContent = "Write one sentence first.";
      return;
    }
    const bytes = new TextEncoder().encode(sentence.replace(/\s+/g, " ")).length;
    if (bytes > maxSentence) {
      status.textContent = `The sentence is ${bytes} bytes; at most ${maxSentence} bytes of UTF-8. Shorten it.`;
      return;
    }
    submit.disabled = true;
    status.textContent = "Filing…";
    void fileSkillRequest(repo, { sentence, lessons }, get)
      .then((f) => {
        filed = true;
        status.replaceChildren("Filed ", safeLink(`#${f.issue}`, f.url), ". A run will open the pull request.");
        onDone(`Filed #${f.issue}.`);
      })
      .catch((err) => {
        if (err instanceof SkillRequestOnGitHub) {
          const link = el("a", { href: err.url, textContent: "Open the issue on GitHub", rel: "noopener noreferrer", target: "_blank" });
          link.dataset.act = "skill-request-github";
          status.replaceChildren("Tasks cannot be started from this sign-in. ", link,
            ": it is filled in with the request and the factory/ready label, for a maintainer to submit.");
        } else if (!(err instanceof SignInRequired)) {
          status.textContent = `Could not file the request: ${err instanceof Error ? err.message : String(err)}`;
        }
      })
      .finally(() => {
        submit.disabled = filed;
      });
  };
  return form;
}
