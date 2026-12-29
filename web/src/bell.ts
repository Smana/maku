// SPDX-License-Identifier: Apache-2.0

// The bell: the person's own tips, repository fixes and impact, day-one readiness, maintainer skill
// suggestions, and two switches. Hidden until at least one item exists; a dot marks unseen open tips,
// open repository fixes, or day-one readiness checks. Nothing in it is urgent, so there is no number.
// It adds nothing when the install has recommendations off, and ignores 404/network errors on Stage 2/3
// endpoints so Stage 1 always works regardless of deploy order.

import {
  actOnAdviceFix, actOnTip, type Advice, type AdviceFix, type AdviceSkillsRepo, type AdviceSkillsResponse,
  dismissAdviceReadiness, failed, fetchAdvice, fetchAdviceFixes, fetchAdviceReadiness, fetchAdviceSkills,
  keptLine, markTipsSeen, type PublicSkillsSearch, type ReadinessItem, setSwitches, type Tip, tipsChanged,
} from "./advice-api";
import { button, el } from "./controls";
import { copyButton } from "./copy";
import { disclosure } from "./disclosure";
import { plural } from "./format";
import { icon } from "./icons";
import { fetchInstall } from "./install-banner";
import { isHttps, outLink } from "./links";
import { repoPath } from "./summary";

const DID = { open: "", used: "Used", dismissed: "Dismissed" } as const;

const emptyFixes = (): AdviceFix[] => [];
const emptyReadiness = (): ReadinessItem[] => [];
const emptySkills = (): AdviceSkillsResponse => ({ repositories: [] });

const loadFixes = (get: typeof fetch): Promise<AdviceFix[]> =>
  fetchAdviceFixes(get).then((r) => (Array.isArray(r?.fixes) ? r.fixes : []), emptyFixes);
const loadReadiness = (get: typeof fetch): Promise<ReadinessItem[]> =>
  fetchAdviceReadiness(get).then((r) => (Array.isArray(r?.items) ? r.items : []), emptyReadiness);
const loadSkills = (get: typeof fetch): Promise<AdviceSkillsResponse> =>
  fetchAdviceSkills(get).then((r) => ({
    repositories: Array.isArray(r?.repositories) ? r.repositories : [],
    publicSkills: r?.publicSkills,
  }), emptySkills);

const fixKey = (f: Pick<AdviceFix, "repository" | "fixId">) => `${f.repository}\0${f.fixId}`;
const isVisibleFix = (f: AdviceFix) => f.state === "open" || f.state === "sent" || (f.state === "merged" && Boolean(f.impact));
const isVisibleReadiness = (r: ReadinessItem) => Array.isArray(r.findings) && r.findings.length > 0;
const hasPublicLink = (ps?: PublicSkillsSearch): ps is PublicSkillsSearch => Boolean(ps?.label && isHttps(ps.url));
const isVisibleSkillRepo = (r: AdviceSkillsRepo) =>
  (Array.isArray(r.cards) && r.cards.length > 0) ||
  (Array.isArray(r.imports) && r.imports.length > 0) ||
  hasPublicLink(r.publicSkills);

export function mountBell(host: HTMLElement, get: typeof fetch = fetch): void {
  const slot = el("div", { className: "bell" });
  slot.hidden = true;
  host.append(slot);
  // With nothing yet it waits: a tip offered on this page brings the bell without a reload.
  const start = async () => {
    const install = await fetchInstall(get);
    if (!install?.capabilities?.recommendations) { slot.remove(); return; }
    let [advice, fixes, readiness, skills] = await Promise.all([
      fetchAdvice(get),
      loadFixes(get),
      loadReadiness(get),
      loadSkills(get),
    ]);
    const hasContent =
      advice.tips.length > 0 ||
      fixes.some(isVisibleFix) ||
      readiness.some(isVisibleReadiness) ||
      skills.repositories.some(isVisibleSkillRepo) ||
      hasPublicLink(skills.publicSkills);
    if (!hasContent) { document.addEventListener(tipsChanged, () => void start().catch(() => slot.remove()), { once: true }); return; }

    const btn = button("", "bell", () => {});
    btn.append(icon("bell"), el("span", { className: "bell-name", textContent: "Recommendations" }));
    const panel = el("div", { className: "bell-panel" });
    const mark = () => {
      const fresh = advice.tips.some((t) => t.new) || fixes.some((f) => f.state === "open") || readiness.some(isVisibleReadiness);
      btn.toggleAttribute("data-new", fresh);
      btn.setAttribute("aria-label", fresh ? "Recommendations, something new" : "Recommendations");
    };
    const notice = el("p", { className: "hint", tabIndex: -1 });
    notice.setAttribute("role", "status");
    const fixErrors = new Map<string, string>();
    const readinessErrors = new Map<string, string>();
    const pending = new Set<string>();

    const paint = (said = "") => {
      mark();
      notice.textContent = said || "Only you see these.";
      panel.replaceChildren(notice, ...contents({
        advice,
        fixes,
        readiness,
        skills,
        fixErrors,
        readinessErrors,
        pending,
        act,
        actFix,
        actReadiness,
        flip,
        say: (text) => { notice.textContent = text; },
      }));
    };
    const act = (t: Tip, what: "kept" | "dismissed") => {
      void actOnTip(t, what, get).then(async () => {
        advice = await fetchAdvice(get);
        paint(what === "kept" ? keptLine(t) : "Dismissed.");
      }).catch(() => paint(failed)).then(() => notice.focus());
    };
    const actFix = (f: AdviceFix, what: "send" | "dismiss") => {
      const key = fixKey(f);
      if (pending.has(key)) return;
      pending.add(key);
      paint();
      void actOnAdviceFix(f, what, get).then((res) => {
        pending.delete(key);
        fixErrors.delete(key);
        if (what === "send") {
          fixes = fixes.map((x) =>
            fixKey(x) === key
              ? {
                  ...x,
                  state: "sent",
                  url: res?.url || x.url,
                  kind: res?.kind === "rule" || res?.kind === "issue" ? res.kind : x.kind,
                }
              : x,
          );
          paint("Sent to maintainers.");
        } else {
          fixes = fixes.filter((x) => fixKey(x) !== key);
          paint("Dismissed.");
        }
      }).catch(() => {
        pending.delete(key);
        fixErrors.set(key, failed);
        paint(failed);
      }).then(() => notice.focus());
    };
    const actReadiness = (repository: string) => {
      const key = `readiness\0${repository}`;
      if (pending.has(key)) return;
      pending.add(key);
      paint();
      void dismissAdviceReadiness(repository, get).then(() => {
        pending.delete(key);
        readinessErrors.delete(repository);
        readiness = readiness.filter((r) => r.repository !== repository);
        paint("Dismissed.");
      }).catch(() => {
        pending.delete(key);
        readinessErrors.set(repository, failed);
        paint(failed);
      }).then(() => notice.focus());
    };
    const flip = (v: { ask: boolean; start: boolean }) => {
      const before = advice;
      advice = { ...advice, ...v };
      void setSwitches(v, get).catch(() => { advice = before; paint(failed); });
    };
    paint();
    disclosure(btn, panel);
    btn.addEventListener("click", () => {
      if (panel.hidden || !advice.tips.some((t) => t.new)) return;
      advice = { ...advice, tips: advice.tips.map((t) => ({ ...t, new: false })) };
      mark();
      void markTipsSeen(get).catch(() => {});
    });
    slot.append(btn, panel);
    slot.hidden = false;
    document.addEventListener(tipsChanged, () => {
      void Promise.all([fetchAdvice(get), loadFixes(get), loadReadiness(get), loadSkills(get)])
        .then(([a, fx, rd, sk]) => { advice = a; fixes = fx; readiness = rd; skills = sk; paint(); })
        .catch(() => {});
    });
  };
  void start().catch(() => slot.remove());
}

interface PanelState {
  advice: Advice;
  fixes: AdviceFix[];
  readiness: ReadinessItem[];
  skills: AdviceSkillsResponse;
  fixErrors: Map<string, string>;
  readinessErrors: Map<string, string>;
  pending: Set<string>;
  act: (t: Tip, what: "kept" | "dismissed") => void;
  actFix: (f: AdviceFix, what: "send" | "dismiss") => void;
  actReadiness: (repository: string) => void;
  flip: (v: { ask: boolean; start: boolean }) => void;
  say: (text: string) => void;
}

function contents(s: PanelState): HTMLElement[] {
  const out: HTMLElement[] = [];
  for (const [title, tips] of [["Open", s.advice.tips.filter((t) => t.state === "open")], ["History", s.advice.tips.filter((t) => t.state !== "open")]] as const) {
    if (!tips.length) continue;
    const section = el("section");
    section.append(el("h2", { textContent: title }));
    for (const repository of new Set(tips.map((t) => t.repository))) {
      const list = el("ul");
      for (const t of tips.filter((x) => x.repository === repository)) list.append(row(t, s.act));
      section.append(el("h3", { textContent: repository }), list);
    }
    out.push(section);
  }
  const fixesSec = renderFixesSection(s.fixes, s.fixErrors, s.pending, s.actFix);
  if (fixesSec) out.push(fixesSec);
  const readinessSec = renderReadinessSection(s.readiness, s.readinessErrors, s.pending, s.actReadiness);
  if (readinessSec) out.push(readinessSec);
  const skillsSec = renderSkillsSection(s.skills, s.say);
  if (skillsSec) out.push(skillsSec);
  out.push(renderAdviceSwitches(s.advice, s.flip));
  return out;
}

function renderFixesSection(fixes: AdviceFix[], errors: Map<string, string>, pending: Set<string>, actFix: (f: AdviceFix, what: "send" | "dismiss") => void): HTMLElement | undefined {
  const visible = fixes.filter(isVisibleFix);
  if (!visible.length) return undefined;
  const section = el("section", { className: "bell-fixes" });
  section.append(el("h2", { textContent: "Repository fixes" }));
  for (const repository of new Set(visible.map((f) => f.repository))) {
    const list = el("ul");
    for (const f of visible.filter((x) => x.repository === repository)) {
      const key = fixKey(f);
      list.append(fixRow(f, actFix, errors.get(key), pending.has(key)));
    }
    section.append(el("h3", { textContent: repository }), list);
  }
  return section;
}

function fixRow(f: AdviceFix, actFix: (f: AdviceFix, what: "send" | "dismiss") => void, err?: string, busy = false): HTMLElement {
  const li = el("li", { className: "bell-item bell-fix" });
  li.append(el("span", { className: "bell-item-title", textContent: f.title }));
  const linkLabel = f.kind === "rule" ? "Open PR" : "Open issue";
  if (f.state === "open") {
    if (f.summary) li.append(el("span", { textContent: f.summary }));
    const countText = f.taskCount && f.taskCount > 0 ? plural(f.taskCount, "task") : "recent tasks";
    li.append(el("span", {
      className: "bell-item-hint",
      textContent: `Based on ${countText} in 30 days. Filed anonymously — nobody is named.`,
    }));
    const actions = el("div", { className: "bell-item-actions" });
    const sendBtn = button("Send to maintainers", "bell-fix-send", () => actFix(f, "send"));
    const dismissBtn = button("Dismiss", "bell-fix-dismiss", () => actFix(f, "dismiss"));
    sendBtn.disabled = busy;
    dismissBtn.disabled = busy;
    actions.append(sendBtn, dismissBtn);
    if (f.source) actions.append(outLink("Source", f.source));
    li.append(actions);
    if (err) li.append(el("span", { className: "bell-error", textContent: err }));
  } else if (f.state === "sent") {
    const actions = el("div", { className: "bell-item-actions" });
    if (f.url) actions.append(outLink(linkLabel, f.url));
    else actions.append(el("span", { className: "bell-item-meta", textContent: "Sent to maintainers" }));
    li.append(actions);
  } else if (f.state === "merged" && f.impact) {
    li.append(el("span", { className: "bell-impact", textContent: f.impact.summary }));
    if (f.url) {
      const actions = el("div", { className: "bell-item-actions" });
      actions.append(outLink(linkLabel, f.url));
      li.append(actions);
    }
  }
  return li;
}

function renderReadinessSection(items: ReadinessItem[], errors: Map<string, string>, pending: Set<string>, actReadiness: (repository: string) => void): HTMLElement | undefined {
  const visible = items.filter(isVisibleReadiness);
  if (!visible.length) return undefined;
  const section = el("section", { className: "bell-readiness" });
  section.append(el("h2", { textContent: "Day-one readiness" }));
  for (const item of visible) {
    const group = el("div", { className: "bell-readiness-repo" });
    group.append(el("h3", { textContent: item.repository }));
    const list = el("ul");
    for (const finding of item.findings) {
      const li = el("li", { className: "bell-item" });
      li.append(el("span", { className: "bell-item-title", textContent: finding.title }));
      if (finding.detail) li.append(el("span", { className: "bell-item-meta", textContent: finding.detail }));
      list.append(li);
    }
    const actions = el("div", { className: "bell-item-actions" });
    const dismiss = button("Dismiss", "bell-readiness-dismiss", () => actReadiness(item.repository));
    dismiss.setAttribute("aria-label", `Dismiss ${item.repository} readiness`);
    dismiss.disabled = pending.has(`readiness\0${item.repository}`);
    actions.append(dismiss);
    group.append(list, actions);
    const err = errors.get(item.repository);
    if (err) group.append(el("span", { className: "bell-error", textContent: err }));
    section.append(group);
  }
  return section;
}

function renderSkillsSection(skills: AdviceSkillsResponse, say: (text: string) => void): HTMLElement | undefined {
  const repos = skills.repositories.filter(isVisibleSkillRepo);
  const topPublic = hasPublicLink(skills.publicSkills) ? skills.publicSkills : undefined;
  if (!repos.length && !topPublic) return undefined;

  const section = el("section", { className: "bell-skills" });
  section.append(el("h2", { textContent: "Skills for maintainers" }));
  const seenPublic = new Set<string>();

  for (const repo of repos) {
    section.append(el("h3", { textContent: repo.repository }));
    const skillsHref = `/policies/${repoPath(repo.repository)}?tab=skills`;
    const cards = Array.isArray(repo.cards) ? repo.cards : [];
    const imports = Array.isArray(repo.imports) ? repo.imports : [];
    if (cards.length || imports.length) {
      const list = el("ul");
      for (const c of cards) {
        const li = el("li", { className: "bell-item bell-skill" });
        if (c.title) li.append(el("span", { className: "bell-item-title", textContent: c.title }));
        if (c.suggestion && c.suggestion !== c.title) li.append(el("span", { textContent: c.suggestion }));
        const actions = el("div", { className: "bell-item-actions" });
        actions.append(el("a", { href: skillsHref, textContent: "Review on Skills tab" }));
        li.append(actions);
        list.append(li);
      }
      for (const imp of imports) {
        const li = el("li", { className: "bell-item bell-skill" });
        li.append(el("span", { className: "bell-item-title", textContent: imp.name }));
        if (imp.repo) {
          const ref = imp.commit ? `${imp.repo}@${imp.commit.slice(0, 7)}` : imp.repo;
          const meta = el("span", { className: "bell-item-meta" });
          meta.append("From ", el("code", { textContent: ref }));
          li.append(meta);
        }
        if (imp.description) li.append(el("span", { textContent: imp.description }));
        const actions = el("div", { className: "bell-item-actions" });
        actions.append(el("a", { href: skillsHref, textContent: "Review on Skills tab" }));
        if (imp.draft) {
          const draftText = `${imp.draft.title}\n\n${imp.draft.body}`;
          const copy = copyButton("Copy import draft", draftText, (copied) => {
            say(copied ? "Import draft copied." : "Copy failed: select the text.");
          });
          copy.dataset.act = "bell-skill-copy";
          actions.append(copy);
        }
        li.append(actions);
        list.append(li);
      }
      section.append(list);
    }
    if (hasPublicLink(repo.publicSkills)) {
      seenPublic.add(repo.publicSkills.url);
      const p = el("p", { className: "bell-public-skills" });
      p.append(outLink(repo.publicSkills.label, repo.publicSkills.url));
      section.append(p);
    }
  }

  if (topPublic && !seenPublic.has(topPublic.url)) {
    const p = el("p", { className: "bell-public-skills" });
    p.append(outLink(topPublic.label, topPublic.url));
    section.append(p);
  }
  return section;
}

// renderAdviceSwitches is shared by the bell panel and /system so users can turn recommendations off
// before any tip exists.
export function renderAdviceSwitches(a: Pick<Advice, "ask" | "start">, flip: (v: { ask: boolean; start: boolean }) => void, cls = "bell-switches"): HTMLElement {
  const ask = check("ask", "After a task, ask what went wrong or suggest a tip", a.ask);
  const start = check("start", "When I start a task, show a tip", a.start);
  const changed = () => flip({ ask: ask.input.checked, start: start.input.checked });
  ask.input.onchange = changed;
  start.input.onchange = changed;
  const switches = el("div", { className: cls });
  switches.append(ask.label, start.label);
  return switches;
}

function row(t: Tip, act: (t: Tip, what: "kept" | "dismissed") => void): HTMLElement {
  const li = el("li");
  li.append(el("span", { textContent: t.line }));
  if (t.room) li.append(el("a", { href: `/r/${t.room}`, textContent: "Task" }));
  li.append(outLink("Source", t.source));
  if (t.state !== "open") li.append(el("span", { className: "hint", textContent: DID[t.state] }));
  else {
    if (!t.kept) li.append(button("Add to my next task", "bell-keep", () => act(t, "kept")));
    li.append(button("Dismiss", "bell-dismiss", () => act(t, "dismissed")));
  }
  return li;
}

function check(name: string, text: string, on: boolean): { label: HTMLElement; input: HTMLInputElement } {
  const input = el("input", { type: "checkbox", name, checked: on });
  const label = el("label");
  label.append(input, ` ${text}`);
  return { label, input };
}
