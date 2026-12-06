// SPDX-License-Identifier: Apache-2.0

// The Skills tab's Recommended section (run skills design, Recommendations, D37–D44): cards the
// broker derives from lessons, runs and CI failures, and, on a maintainer's click, one model pass.
// A card's Draft it files the issue the broker drafted through the hand-off (D38, D43), with GitHub's
// pre-filled form under local sign-in (D36's fallback); Copy prompt copies a prompt for a local skill
// creator; Dismiss hides it until new evidence (D42). Every string enters the DOM as text.

import { api, SignInRequired } from "./api";
import { el } from "./controls";
import { dismissRecommendation, findMore, FIND_MORE_OUTCOMES, type RecCard, type RecsResponse } from "./skills-api";

export type { RecCard, RecEvidence, RecsResponse } from "./skills-api";

type Notify = (msg: string, tone?: "ok" | "bad" | "") => void;

const triggerLabel = "factory/ready";
const maxIssueURL = 7500;
// The hand-off's refusals that mean "this sign-in cannot start a task here": local sign-in, or a
// writer who is not a maintainer (handoff.go's not_maintainer). GitHub's form still files the draft.
const onGitHubWhy = new Set(["not_linked", "access_unwired", "repository_unverified", "not_maintainer"]);
// The page's repository rule (summary.ts GITHUB_REPO_RE): anything else gets no GitHub link.
const repoRE = /^[A-Za-z0-9-]+\/[A-Za-z0-9._-]+$/;

// One short label per skillrec rule, above a card's title.
export const SKILL_RULE_LABELS: Record<string, string> = {
  lessons_class: "Lessons on one class", lessons_paths: "Lessons on the same paths", lesson_recalled: "An often recalled lesson",
  ci_check: "A recurring CI failure", remove_unloaded: "Not loaded in 60 days", remove_worse: "Runs with it do worse", model: "Find more",
};

class Refused extends Error {
  constructor(readonly code: string, message: string) { super(message); }
}

/**
 * DraftOnGitHub is a draft the hand-off cannot start under this sign-in: url is GitHub's pre-filled
 * form. fileDraft throws it only with a URL: an invalid repository gets the refusal itself.
 */
export class DraftOnGitHub extends Error {
  constructor(readonly url: string) { super("Tasks cannot be started from this sign-in; file the issue on GitHub instead."); }
}

async function postJSON(path: string, payload: unknown, get: typeof fetch): Promise<Record<string, unknown>> {
  const r = await api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload) }, get);
  const data = (await r.json().catch(() => ({}))) as Record<string, unknown>;
  if (!r.ok) {
    const code = typeof data.error === "string" ? data.error : typeof data.code === "string" ? data.code : "";
    const msg = typeof data.message === "string" && data.message ? data.message : `The request failed (${r.status}).`;
    throw new Refused(code, msg);
  }
  return data;
}

function issueURL(repo: string, draft: { title: string; body: string }): string | null {
  if (!repoRE.test(repo)) return null;
  const [owner, name] = repo.split("/");
  const build = (body: string) => `https://github.com/${encodeURIComponent(owner ?? "")}/${encodeURIComponent(name ?? "")}/issues/new?${
    new URLSearchParams({ title: draft.title, body, labels: triggerLabel })}`;
  const url = build(draft.body);
  // A long Evidence list would overflow GitHub's URL limit: the form then drops that section alone
  // and keeps every other one, before and after it.
  return url.length <= maxIssueURL ? url : build(withoutEvidence(draft.body));
}

/** withoutEvidence is body without its "## Evidence" section, up to the next "## " heading. */
export function withoutEvidence(body: string): string {
  const at = body.indexOf("\n## Evidence");
  if (at < 0) return body;
  const next = body.indexOf("\n## ", at + 1);
  return next < 0 ? body.slice(0, at) : body.slice(0, at) + body.slice(next);
}

/** fileDraft files draft on repo through the hand-off; DraftOnGitHub when this sign-in cannot start one. */
export async function fileDraft(repo: string, draft: { title: string; body: string }, get: typeof fetch = fetch): Promise<{ issue: number; url: string }> {
  const toGitHub = (code: string, fallback: Error): never => {
    const url = onGitHubWhy.has(code) ? issueURL(repo, draft) : null;
    throw url ? new DraftOnGitHub(url) : fallback;
  };
  const onGitHub = (err: unknown): never => {
    if (err instanceof Refused) toGitHub(err.code, err);
    throw err;
  };
  const created = await postJSON("/api/handoffs", { repository: repo, issues: [{ ...draft, outcome: "change" }] }, get).catch(onGitHub);
  const id = encodeURIComponent(String(created.id ?? ""));
  const checked = await postJSON(`/api/handoffs/${id}/check`, {}, get).catch(onGitHub);
  if (!checked.canStart) toGitHub(String(checked.canStartWhy ?? ""), new Error("You cannot start a task in this repository."));
  const started = await postJSON(`/api/handoffs/${id}/start`, { hash: checked.hash }, get).catch(onGitHub);
  return { issue: Number(started.issue), url: String(started.url ?? "") };
}

async function copyText(text: string, host: HTMLElement, label: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    // No clipboard (an insecure origin, a refused permission): show the prompt, selected.
    host.querySelector(".rec-prompt")?.remove();
    const box = el("textarea", { className: "rec-prompt", readOnly: true, value: text, rows: 8 });
    box.setAttribute("aria-label", label);
    host.append(box);
    box.select();
    return false;
  }
}

const errText = (err: unknown) => (err instanceof Error ? err.message : String(err));

function safeHTTPS(url: string): string {
  try {
    const u = new URL(url);
    return u.protocol === "https:" ? u.href : "";
  } catch {
    return "";
  }
}

function actButton(text: string, act: string, describedBy: string): HTMLButtonElement {
  const b = el("button", { type: "button", textContent: text });
  b.dataset.act = act;
  // Several cards repeat the same buttons: each names its card's suggestion.
  if (describedBy) b.setAttribute("aria-describedby", describedBy);
  return b;
}

function findMoreControl(repo: string, data: RecsResponse, get: typeof fetch, setNotice: Notify, reload: () => void, isCurrent: () => boolean): HTMLElement {
  const box = el("div", { className: "rec-actions rec-find" });
  const btn = actButton("Find more", "rec-find-more", "");
  const next = data.findMore?.nextAt;
  if (next) {
    btn.disabled = true;
    const hint = el("p", { className: "rec-next", id: "rec-next",
      textContent: `One pass per repository per hour: the next pass is possible at ${new Date(next).toLocaleTimeString()}.` });
    btn.setAttribute("aria-describedby", hint.id);
    box.append(btn, hint);
  } else box.append(btn);
  btn.addEventListener("click", async () => {
    btn.disabled = true;
    btn.setAttribute("aria-busy", "true");
    setNotice("Asking a model for more suggestions from the repository's summaries…");
    try {
      const out = await findMore(repo, get);
      if (!isCurrent()) return;
      setNotice(out.cards.length ? `Find more added ${out.cards.length} ${out.cards.length === 1 ? "suggestion" : "suggestions"}.`
        : FIND_MORE_OUTCOMES[out.outcome] ?? FIND_MORE_OUTCOMES.empty, "ok");
      reload();
    } catch (err) {
      if (!isCurrent()) return;
      btn.removeAttribute("aria-busy");
      if (err instanceof SignInRequired) return;
      setNotice(errText(err), "bad");
      // A pass that ran counts toward the hour: the reload shows when the next one may.
      reload();
    }
  });
  return box;
}

function cardView(repo: string, c: RecCard, i: number, maint: boolean, get: typeof fetch, setNotice: Notify, reload: () => void, isCurrent: () => boolean): HTMLElement {
  const row = el("article", { className: "rec-card" });
  const sid = `rec-${i}-suggestion`;
  row.dataset.key = c.key;
  // Two lines: the title says what was learnt, the detail the counts (an older broker sends none).
  row.append(el("span", { className: "rec-rule", textContent: SKILL_RULE_LABELS[c.rule] ?? c.rule }),
    el("p", { className: "rec-suggestion", id: sid, textContent: c.suggestion }));
  if (c.detail) row.append(el("p", { className: "rec-detail", textContent: c.detail }));
  if (c.model) {
    const when = c.at ? new Date(c.at).toLocaleDateString() : "";
    row.append(el("p", { className: "rec-model", textContent: `Suggested by a model from summaries${when ? ` on ${when}` : ""}${c.why ? `: ${c.why}` : "."}` }));
  } else if (c.why) row.append(el("p", { className: "rec-why", textContent: c.why }));
  const ev = el("ul", { className: "rec-evidence" });
  ev.setAttribute("aria-label", "Evidence");
  for (const e of c.evidence) {
    const li = el("li", {});
    li.append(e.href ? el("a", { href: e.href, textContent: e.label }) : document.createTextNode(e.label));
    ev.append(li);
  }
  row.append(ev);
  const acts = el("div", { className: "rec-actions" });
  if (maint && c.draft) {
    const draft = c.draft;
    const b = actButton(c.removal ? "Draft removal pull request" : "Draft it", "rec-draft", sid);
    b.addEventListener("click", async () => {
      b.disabled = true;
      b.setAttribute("aria-busy", "true");
      try {
        const out = await fileDraft(repo, draft, get);
        if (!isCurrent()) return;
        b.removeAttribute("aria-busy");
        const url = safeHTTPS(out.url);
        const ref = `#${out.issue}${url ? ` (${url})` : ""}`;
        setNotice(c.removal
          ? `Filed removal issue ${ref}; the factory will open the pull request.`
          : `Filed issue ${ref}; a run will open the pull request.`, "ok");
        reload();
      } catch (err) {
        if (!isCurrent()) return;
        b.disabled = false;
        b.removeAttribute("aria-busy");
        if (err instanceof DraftOnGitHub) {
          // A pop-up opened after an await may be blocked: the link stays beside the button.
          acts.querySelector(".rec-github")?.remove();
          const link = el("a", { className: "rec-github", href: err.url, target: "_blank", rel: "noopener noreferrer",
            textContent: "Open the drafted issue on GitHub" });
          acts.append(link);
          window.open(err.url, "_blank", "noopener,noreferrer");
          setNotice("This sign-in cannot start a task: file the drafted issue on GitHub, then label it factory/ready.", "ok");
        } else if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad");
      }
    });
    acts.append(b);
  }
  if (c.prompt) {
    const prompt = c.prompt;
    const b = actButton("Copy prompt", "rec-copy", sid);
    let copyTimer: ReturnType<typeof setTimeout> | undefined;
    b.addEventListener("click", async () => {
      const copied = await copyText(prompt, row, `Prompt for: ${c.suggestion}`);
      if (!isCurrent()) return;
      if (copied) {
        clearTimeout(copyTimer);
        b.textContent = "Copied";
        copyTimer = setTimeout(() => { b.textContent = "Copy prompt"; }, 1800);
      }
      setNotice(copied ? "Prompt copied." : "Copy the prompt from the box below the card.", "ok");
    });
    acts.append(b);
  }
  if (maint) {
    const b = actButton("Dismiss", "rec-dismiss", sid);
    b.addEventListener("click", async () => {
      b.disabled = true;
      try {
        await dismissRecommendation(repo, c, get);
        if (!isCurrent()) return;
        setNotice("Dismissed: it comes back only with new evidence.", "ok");
        reload();
      } catch (err) {
        if (!isCurrent()) return;
        b.disabled = false;
        if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad");
      }
    });
    acts.append(b);
  }
  if (acts.childElementCount) row.append(acts);
  return row;
}

/** renderRecommended is the section for data; empty when there is no card and Find more is off. */
export function renderRecommended(repo: string, data: RecsResponse, get: typeof fetch, setNotice: Notify, reload: () => void,
  isCurrent: () => boolean = () => true): HTMLElement {
  const section = el("section", { className: "skills-recommended" });
  const cards = data.cards ?? [];
  const maint = data.viewer?.maintainer ?? false;
  const canFind = maint && (data.findMore?.configured ?? false);
  if (data.unavailable) {
    section.append(el("h2", { textContent: "Recommended" }),
      el("p", { className: "rec-next", textContent: "Recommendations could not be read right now; reload the page to retry." }));
    return section;
  }
  if (!data.enabled || (cards.length === 0 && !canFind)) return section;
  section.setAttribute("aria-labelledby", "skills-recommended-heading");
  section.append(el("h2", { id: "skills-recommended-heading", textContent: "Recommended" }));
  if (canFind) section.append(findMoreControl(repo, data, get, setNotice, reload, isCurrent));
  const list = el("div", { className: "rec-list" });
  cards.forEach((c, i) => list.append(cardView(repo, c, i, maint, get, setNotice, reload, isCurrent)));
  if (cards.length) section.append(list);
  return section;
}
