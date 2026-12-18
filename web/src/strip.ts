// SPDX-License-Identifier: Apache-2.0

// The title strip heads the room page: a breadcrumb (project › repository › issue), the task's
// title (its issue's link), the Now band, what comes next, and the quieter facts. The Now band is
// the loudest thing on the page: the status line and what the agent is doing now, then the facts
// that decide an intervention (the budget, the merge mode, Needs you, Stop). The quiet row's tier 1
// holds the phase when no status line says it and the run's persona and age when the status does
// not; tier 2 the rest (the run's id, model and effort, PR, dashboards, data class, who drives, a
// watcher's View only), folded behind Details on a phone. A fact that is the norm says nothing: the
// role shows only when it stops you. It renders from the state frame alone until a summary arrives,
// so a summary that cannot be fetched leaves a working strip. Every string here may
// be agent- or human-written: all of it enters the DOM as text.

import type { Snapshot } from "./conn";
import { el, shortPrincipal } from "./controls";
import { type Dashboard, expandDashboards } from "./dashboards";
import { span, timeEl } from "./duration";
import { statusIcon } from "./icons";
import type { Pulse } from "./liveness";
import { mergeMode } from "./policy";
import type { Latest } from "./room-state";
import { type RunStatus, statusLine } from "./run-status";
import { ago, routineHref, safeLink, spendWords, summaryRepository, type Summary, usd, when } from "./summary";

export { shortPrincipal };

// A step's link is the broker's own, but it still goes in only when it is https on github.com.
function isGitHubUrl(url?: string): boolean {
  try { const u = url ? new URL(url) : null; return !!u && u.protocol === "https:" && u.hostname === "github.com"; } catch { return false; }
}

export interface StripInput {
  roomId: string; snap?: Snapshot; phase: string; driver: string; sealedBy?: { who: string; at: string };
  sealed?: boolean; // the room is sealed, closer known (sealedBy) or not
  summary?: Summary; needs: number;
  // Pending approvals: all of them, and those the viewer may decide (needs.ts approvalCounts).
  approvals?: { total: number; mine: number };
  now?: Latest; // the latest activity (RoomState.latest), for the Now line
  // Whether an agent is present now, and whether one ever was (RoomState.running, ran).
  // Undefined when nothing tracks it: the Now line then reads the latest activity as current.
  running?: boolean; ran?: boolean;
  dashboards?: Dashboard[]; // the operator's link templates (GET /api/roomctl); none, no group
  // The room acts a Needs-you card offers as controls (needs.ts offers): Next then says so in one
  // line, its slash commands folded under "or comment on the issue".
  cardActs?: string[];
  // Whether the page may move (liveness.ts pulse): the band's dot, sheen and quiet line follow it.
  pulse?: Pulse;
}

// The reason whose Next is a card's acts as slash commands, by the act the card offers.
const CARD_ACT_REASON: Record<string, { act: string; line: string }> = {
  plan_review: { act: "plan", line: "Approve, revise or split the plan on its card under Needs you" },
};

// fmtTokens reads a token count at a glance: 189093 → "189 k", 1500000 → "1.5 M". A count
// that would round to "1000 k" reads "1 M", as roomctl's tokens() does.
export function fmtTokens(n: number): string {
  if (n < 1000) return String(n);
  if (n < 999_500) return `${Math.round(n / 1e3)} k`;
  return `${String(Math.round(n / 1e5) / 10)} M`;
}

function since(iso: string, now: number): string {
  const t = Date.parse(iso);
  if (isNaN(t)) return "";
  return span(now - t);
}

// plainText reduces an agent's markdown to one line of text for a place that cannot render it
// (the Now line): line prefixes, links, code and clear emphasis go; whitespace collapses. An
// underscore or star counts as emphasis only at a word edge, so snake_case and "2 * 3" stay.
export function plainText(src: string): string {
  return src
    .replace(/^\s{0,3}(?:#{1,6}\s+|>\s?|[-*+]\s+|\d+[.)]\s+)/gm, "")
    .replace(/!?\[([^\]]*)\]\([^)\s]*\)/g, "$1")
    .replace(/`+([^`]+)`+/g, "$1")
    .replace(/\*\*(?!\s)(.+?)(?<!\s)\*\*/g, "$1")
    .replace(/(?<!\w)__(?!\s)(.+?)(?<!\s)__(?!\w)/g, "$1")
    .replace(/(?<![\w*])\*(?![\s*])([^*]+?)(?<!\s)\*(?![\w*])/g, "$1")
    .replace(/(?<!\w)_(?![\s_])([^_]+?)(?<!\s)_(?!\w)/g, "$1")
    .replace(/\s+/g, " ")
    .trim();
}

// firstSentence is a message's first sentence, for the Now band's one line: up to the first
// ., ! or ? that ends a word, else the whole line.
export function firstSentence(src: string): string {
  const m = /^.*?[.!?](?=\s|$)/.exec(src);
  return (m ? m[0] : src).trim();
}

// nowParts is the Now line: what (the agent's words, else the call), the call beside the words,
// the call's status, and how long ago; with no agent present, the last activity ("Last: …"),
// which no longer runs and follows what comes next. Parts, so the call and the meta can recede.
function nowParts(n: Latest, t: number, present: boolean): { lead: string; text: string; call: string; status: string; age: string; ts: string } {
  const said = n.status === "message";
  const call = present && said ? n.call : undefined;
  const at = call ?? n;
  const status = present && at.status !== "message" ? at.status : "";
  return { lead: present ? "" : "Last: ", text: said ? firstSentence(plainText(n.text)) : plainText(n.text),
    call: call ? plainText(call.text) : "", status, age: ago(at.ts, t), ts: at.ts };
}

let nowIds = 0;

// setNow fills the Now button with its parts, as text, only when the line changed. The button's
// name stays "Jump to the latest activity"; what it shows is its description, so a screen reader
// hears a stable control and then what the agent is doing.
function setNow(b: HTMLElement, n: Latest, t: number, present: boolean): void {
  const p = nowParts(n, t, present);
  const meta = [p.status, p.age].filter(Boolean).join(" · ");
  const want = p.lead + p.text + (p.call ? ` ${p.call}` : "") + (meta ? ` · ${meta}` : "");
  if (b.textContent === want) return;
  const id = b.dataset.nowId ?? String(++nowIds);
  b.dataset.nowId = id;
  const text = el("span", { className: `now-text${!present || n.status === "message" ? "" : " now-text-call"}`, textContent: p.text, id: `now-text-${id}` });
  const call = p.call ? el("code", { className: "now-call", textContent: p.call, id: `now-call-${id}` }) : undefined;
  const m = el("span", { className: "now-meta", textContent: p.status ? ` · ${p.status}` : "", id: `now-meta-${id}` });
  if (p.age) m.append(" · ", timeEl(t - Date.parse(p.ts), p.ts, "ago"));
  b.setAttribute("aria-describedby", [text, call, m].filter((x) => !!x).map((x) => x!.id).join(" "));
  b.replaceChildren(...(p.lead ? [el("span", { className: "now-lead", textContent: p.lead })] : []), text, ...(call ? [" ", call] : []), m);
}

// planWaits stands in for the last activity while a plan-first task waits in plan review: the
// scoper's own last words ("Scope handed off to the implementer") read as if the implementer had
// started, when the plan waits for a maintainer's approval (gcp-0, 2026-11-25).
// A proposed split waits the same way, for a maintainer's decision.
function planWaits(n: Latest | undefined, s: Summary | undefined, present: boolean): Latest | undefined {
  if (!n || present) return n;
  const code = s?.status.reasonCode;
  if (code === "plan_review" || (!code && s?.status.proposedPlan && s.status.phase === "AwaitingHuman")) {
    return { ...n, text: "The scoper proposed a plan; it waits for approval", status: "ended", call: undefined };
  }
  if (code === "split_proposed") return { ...n, text: "The scoper proposed a split; it waits for a decision", status: "ended", call: undefined };
  return n;
}

// nowLine says what the agent is doing: the latest activity, a button that takes the
// reader to its row. With no agent present it names the last activity ("Last: …"), else "No run
// yet" until one ever ran (a human's message does not start one), then "No run"; an owner or the
// driver is told where to start a run.
function nowLine(i: StripInput, t: number, onNow: (seq: number) => void): HTMLElement[] {
  const line = el("div", { className: "now" });
  const present = i.running ?? !!i.now;
  const ran = i.ran || !!i.summary?.status.run;
  const n = present || ran ? planWaits(i.now, i.summary, present) : undefined;
  if (n) {
    const b = el("button", { type: "button", className: "now-link" });
    b.setAttribute("aria-label", "Jump to the latest activity");
    setNow(b, n, t, present);
    b.onclick = () => onNow(n.call && present ? n.call.seq : n.seq);
    line.append(b);
  } else line.textContent = present ? "The run has started" : ran ? "No run" : "No run yet";
  // A room that already says what comes next (a /factory retry, a PR to merge) gets no
  // second, contrary way forward.
  const told = !!(i.summary?.status.next || ownStep(i.summary));
  // A room whose task ended, or a sealed one, starts no run: Session › Run is gone or moot there.
  const ended = !!i.sealed || ["done", "failed", "stopped"].includes(i.summary?.status.state ?? "")
    || i.phase === "Closed" || i.phase === "Sealed";
  const lead = !present && !told && !ended && i.snap && (i.snap.you.role === "owner" || i.snap.you.driver);
  return lead ? [line, el("span", { className: "now-hint", textContent: "Start one under Session › Run" })] : [line];
}

type Parts = [cls: string, text: string | undefined][];

// runParts is the run chip, tier 1's: persona · age. The age moves in place every second.
function runParts(st: Summary["status"], t: number): Parts {
  const r = st.run!;
  return [["run-role", r.role], ["run-age", r.startedAt ? since(r.startedAt, t) : ""]];
}

// detailParts is the run's detail chip, tier 2's: id · model · effort. The model and effort are the
// run's own (the present run's or the last's, matched by id), each left out when the log does not say it.
function detailParts(st: Summary["status"]): Parts {
  const r = st.run!;
  const m = [st.runModel, st.lastRunModel].find((x) => x?.run === r.id);
  return [["run-id", r.id], ["run-model", m?.model], ["run-model", m?.effort]];
}

// withClass adds cls beside the element's own classes (a <time>'s "dur").
function withClass<T extends Element>(e: T, cls: string): T {
  e.classList.add(cls);
  return e;
}

// setParts fills a chip with its parts, dot-separated, the empty ones left out; the age as a
// <time>. Text only; only when changed.
function setParts(c: Element, all: Parts, t: number, at = ""): void {
  const parts = all.filter((p): p is [string, string] => !!p[1]);
  if (c.textContent === parts.map((p) => p[1]).join(" · ")) return;
  c.replaceChildren(...parts.flatMap(([cls, text], n) => [
    ...(n ? [el("span", { className: "sep", textContent: " · " })] : []),
    cls === "run-age" ? withClass(timeEl(t - Date.parse(at), at, "span"), cls) : el("span", { className: cls, textContent: text })]));
}

const setRun = (c: Element, st: Summary["status"], t: number) => setParts(c, runParts(st, t), t, st.run?.startedAt);

// statusOf is the room's run status: the summary's own state, phase and facts, and the viewer's approvals.
// timed false leaves the run's age out: the words a screen reader is told, which change with the status only.
function statusOf(i: StripInput, t: number, timed = true): RunStatus {
  const st = i.summary?.status;
  const run = st?.run;
  return statusLine({
    state: st?.state || (i.sealed || i.sealedBy ? "stopped" : undefined), phase: st?.phase || i.phase, reasonCode: st?.reasonCode,
    runRole: run?.role, runStartedAt: timed ? run?.startedAt : undefined, runPresent: !!run && (i.running ?? !run.endedAt),
    pr: st?.pr?.number, issue: st?.issue?.number,
    mine: i.approvals?.mine ?? 0, others: Math.max(0, (i.approvals?.total ?? 0) - (i.approvals?.mine ?? 0)),
    step: i.summary?.step, now: t,
  });
}

// The data class, in words: which model backends the room's runs may reach (docs/concepts.md).
const DATA_CLASS: Record<string, string> = {
  public: "Public: the runs may use external model providers",
  internal: "Internal: the runs use self-hosted models only, with no egress",
};

const COPY_RESET_MS = 2000;

// withCode sets a line of text with its backticked spans as code, each with a copy button.
// Every part goes in as text: the line may be agent- or factory-written.
export function withCode(text: string): Node[] {
  let live: HTMLSpanElement | undefined;
  const nodes = text.split(/`([^`]+)`/).flatMap<Node>((part, n) => {
    if (n % 2 === 0) return part ? [document.createTextNode(part)] : [];
    const copy = el("button", { type: "button", className: "copy-code", textContent: "Copy" });
    copy.setAttribute("aria-label", `Copy ${part}`);
    if (!live) {
      live = el("span", { className: "sr-only cli-live copy-live" });
      live.setAttribute("role", "status");
      live.setAttribute("aria-live", "polite");
    }
    const status = live;
    let revert: ReturnType<typeof setTimeout> | undefined;
    copy.onclick = () => void navigator.clipboard?.writeText(part).then(() => {
      clearTimeout(revert);
      copy.textContent = "Copied";
      status.textContent = `Copied ${part}`;
      revert = setTimeout(() => {
        copy.textContent = "Copy";
        if (status.textContent === `Copied ${part}`) status.textContent = "";
      }, COPY_RESET_MS);
    }, () => {});
    return [el("code", { textContent: part }), copy];
  });
  if (live) nodes.push(live);
  return nodes;
}

const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

// phaseTitle is the status line's tooltip: the task's raw phase, and the room's when it differs.
function phaseTitle(i: StripInput): string {
  const task = i.summary?.status.phase;
  if (!task) return i.phase ? `phase: ${i.phase}` : "";
  return i.phase && i.phase !== task ? `phase: ${task} · room: ${i.phase}` : `phase: ${task}`;
}

function chip(cls: string, ...body: (string | Node)[]): HTMLElement {
  const c = el("span", { className: `chip ${cls}` });
  c.append(...body);
  return c;
}

// label is a fact's name ("Tokens", "Data:"): it recedes so the value reads first.
const label = (text: string) => el("span", { className: "fact-label", textContent: text });

// group gathers the facts of one kind (the run, its cost, its links, who and what may reach it),
// so the row reads as four clusters rather than one dotted sentence. None, no group.
function group(name: string, items: (HTMLElement | undefined)[]): HTMLElement[] {
  const kept = items.filter((x): x is HTMLElement => !!x);
  if (kept.length === 0) return [];
  const g = el("span", { className: "fact-group" });
  g.dataset.group = name;
  g.append(...kept);
  return [g];
}

// epochMs is an RFC 3339 time as epoch milliseconds, undefined when absent or unreadable.
function epochMs(at?: string): string | undefined {
  const ms = at ? Date.parse(at) : NaN;
  return Number.isFinite(ms) ? String(ms) : undefined;
}

// dashboardsChip is the "Dashboards:" group, filled with the room's ids: the run is the
// facts' current or last one, else the history's last, else the state frame's last; the
// room's lifetime is the state frame's, ending "now" until the log is sealed. A chip in
// tier 2's links. Undefined when no link shows.
function dashboardsChip(i: StripInput): HTMLElement | undefined {
  const s = i.summary;
  const run = s?.status.run?.id || s?.runs?.at(-1)?.id || i.snap?.runs?.at(-1)?.id;
  const links = expandDashboards(i.dashboards, { room: i.roomId, run, task: s?.status.task,
    created: epochMs(i.snap?.createdAt), ended: epochMs(i.snap?.closedAt) ?? "now" });
  if (links.length === 0) return undefined;
  const body: (string | Node)[] = [label("Dashboards:"), " "];
  links.forEach((l, n) => body.push(...(n ? [" · "] : []), safeLink(l.label, l.url)));
  return chip("chip-dashboards", ...body);
}

// Budget is the task's budget as one meter: the dollars and the tokens, each "used of limit", and
// the share of whichever is nearer its limit, which drives the bar and the tone (warn from 80 %,
// over at 100 %). pct and level are absent when neither has a limit.
export interface Budget { figures: string[]; pct?: number; level?: "warn" | "over" }

export function budgetMeter(st: Summary["status"]): Budget | undefined {
  const figures: string[] = [];
  const shares: number[] = [];
  // CD23: the dollars in the room's own words — a figure only while it is the task's, else the
  // state that stands in its place (spendWords: settling, unpriced). Only a figure has a share.
  const words = spendWords(st);
  const spent = st.spend?.usedMicroUSD ?? 0, cap = st.spend?.limitMicroUSD ?? 0;
  if (words && spent > 0 && words !== "spend settling") {
    figures.push(cap > 0 ? `${usd(spent)} of ${usd(cap)}` : usd(spent));
    if (cap > 0) shares.push(spent / cap);
  } else if (words) figures.push(words);
  if (st.budget) {
    const { usedTokens: used, limitTokens: limit } = st.budget;
    figures.push(`${fmtTokens(used)}${limit > 0 ? ` of ${fmtTokens(limit)}` : ""} tokens`);
    if (limit > 0) shares.push(used / limit);
  }
  if (figures.length === 0) return undefined;
  if (shares.length === 0) return { figures };
  const share = Math.max(...shares);
  return { figures, pct: Math.round(share * 100), ...(share >= 1 ? { level: "over" as const } : share >= 0.8 ? { level: "warn" as const } : {}) };
}

// budgetChip is the band's meter: the figures, the bar, the share, and in words what a spent
// budget does. Never in a tooltip alone.
function budgetChip(st: Summary["status"]): HTMLElement | undefined {
  const m = budgetMeter(st);
  if (!m) return undefined;
  const b = chip("chip-budget", label("Budget"), " ", el("span", { className: "budget-figures", textContent: m.figures.join(" · ") }));
  if (m.pct !== undefined) {
    const bar = el("span", { className: "meter-bar" });
    bar.style.setProperty("--fill", `${Math.min(m.pct, 100)}%`); // CSSOM: the CSP refuses a style attribute
    bar.setAttribute("aria-hidden", "true");
    b.append(" ", bar, " ", el("span", { className: "budget-pct", textContent: `${m.pct} %` }),
      el("span", { className: "budget-stop", textContent: " · stops when spent" }));
    if (m.level) b.dataset.level = m.level;
  }
  return b;
}

// mergeChip is the band's merge mode: the class and its mode in the mode's colour, and who merges.
function mergeChip(st: Summary["status"]): HTMLElement | undefined {
  if (!st.policy) return undefined;
  const m = mergeMode(st.policy);
  const c = chip("chip-merge", label("Merge"), " ", el("span", { className: "merge-mode", textContent: m.label }),
    el("span", { className: "merge-gloss", textContent: ` — ${m.gloss}` }));
  c.dataset.mode = m.mode;
  return c;
}

// chips are the quiet row's facts, as [tier 1, tier 2]. status is the status line that heads the
// band: when it says where the task stands, the phase is its tooltip, not a chip; when it names the
// running run's persona and age, the run chip would say them twice.
function chips(i: StripInput, now: number, status: RunStatus): [HTMLElement[], HTMLElement[]] {
  const st = i.summary?.status;
  const tier1: HTMLElement[] = [], run: HTMLElement[] = [], links: HTMLElement[] = [], who: HTMLElement[] = [];
  if (st?.profile?.name) tier1.push(chip("chip-workflow", st.profile.name));
  const phase = st?.phase || i.phase;
  if (phase && !status.kind) tier1.push(chip("chip-phase", phase));
  // The facts' run outlives it: with no agent present, its age would keep counting.
  if (st?.run && i.running !== false) {
    if (!saysRun(status, st)) {
      const c = chip("chip-run");
      setRun(c, st, now);
      tier1.push(c);
    }
    const d = chip("chip-run-detail");
    setParts(d, detailParts(st), now);
    run.push(d);
  }
  if (st?.lastVerdict) run.push(chip("chip-verdict", `last verdict: ${st.lastVerdict.by} ${st.lastVerdict.verdict}`));
  if (st?.pr) links.push(chip("chip-pr", safeLink(`PR #${st.pr.number}`, st.pr.url)));
  // The title links the issue when it names it; an issue with no title keeps its own link here.
  if (st?.issue && !st.issue.title) links.push(chip("chip-issue", safeLink(`Issue #${st.issue.number}`, st.issue.url)));
  const rLink = i.summary ? routineHref(i.summary) : undefined;
  if (rLink) links.push(chip("chip-routine", label("Routine:"), " ", el("a", { href: rLink.href, textContent: rLink.label })));
  links.push(...[dashboardsChip(i)].filter((x): x is HTMLElement => !!x));
  if (i.snap) {
    const c = chip("chip-class", label("Data:"), ` ${i.snap.dataClass}`);
    if (Object.hasOwn(DATA_CLASS, i.snap.dataClass)) c.title = DATA_CLASS[i.snap.dataClass];
    who.push(c);
  }
  if (i.driver) {
    const yours = i.snap?.you.principal === i.driver;
    const name = yours ? "you" : i.driver === "system:factory" ? "the factory" : shortPrincipal(i.driver);
    const d = chip("chip-driver", label("Driven by"), ` ${name}`);
    d.title = `${yours ? "You" : i.driver}: the one who may steer or interrupt the running run`;
    who.push(d);
  }
  // A watcher who cannot approve can only read: the one role worth saying.
  const you = i.snap?.you;
  if (you && (you.role === "watcher" || !you.role) && !you.approver) {
    const c = chip("chip-you", "View only");
    c.title = `Your role here: ${you.role || "none"}`;
    who.push(c);
  }
  return [tier1, [...group("run", run), ...group("links", links), ...group("who", who)]];
}

// saysRun is whether the status line already names the present run's persona and age.
function saysRun(status: RunStatus, st: Summary["status"]): boolean {
  return status.kind === "running" && !!st.run?.role && status.words.includes(st.run.role);
}

// httpsUrl is url when it is https, else "".
const httpsUrl = (url?: string) => (url && /^https:\/\//.test(url) ? url : "");

// crumbs is the line above the title: the project the issue belongs to, the repository and the
// issue, each a link where the summary carries one. Empty before the summary.
function crumbs(s: Summary | undefined): Node[] {
  const st = s?.status;
  if (!s || !st) return [];
  const items: Node[] = [];
  if (st.project) items.push(el("a", { href: `/projects/${encodeURIComponent(st.project.id)}`, textContent: st.project.title }));
  const repo = summaryRepository(s);
  // The repository links GitHub only when the issue or the PR is on github.com: the name alone says nothing of where it lives.
  const onGitHub = [st.issue?.url, st.pr?.url].some((u) => !!u && u.startsWith("https://github.com/"));
  if (repo) items.push(onGitHub ? safeLink(repo, `https://github.com/${repo}`) : document.createTextNode(repo));
  if (st.issue) {
    const href = httpsUrl(st.issue.url);
    items.push(href ? safeLink(`#${st.issue.number}`, href) : document.createTextNode(`#${st.issue.number}`));
  }
  return items.map((n) => {
    const li = el("li");
    li.append(n);
    return li;
  });
}

// The Needs-you kind that holds each step: its card says the same thing, and the pill takes you
// there. An approval step is always one (the broker sets it from a live approval it lists).
const STEP_NEED: Record<string, string> = { approve: "approval", pr: "merge", answer: "question" };

// ownStep is the summary's step when no Needs-you item holds it: only then does NEXT name it.
function ownStep(s?: Summary): Summary["step"] {
  const step = s?.step;
  if (!step || step.kind === "approve" || s?.needsYou?.some((n) => n.kind === STEP_NEED[step.kind])) return undefined;
  return step;
}

// sealedText is the closed line: who closed the room and when, else what sealed it.
function sealedText(i: StripInput): string {
  if (i.sealedBy) {
    const who = i.sealedBy.who === i.snap?.you.principal ? "you" : shortPrincipal(i.sealedBy.who);
    return `Closed ${when(i.sealedBy.at)} by ${who}`;
  }
  const phase = i.summary?.status.phase;
  return phase === "Closed" || phase === "Sealed" ? phase : i.phase === "Closed" ? "Closed" : "Sealed";
}

// mountStrip renders into a container it appends to header, so the header's other
// children (the theme button) stay. now is the clock the ages are read from. stopSlot is where the
// page mounts the room's Stop (controls.ts mountStop): in the band, beside Needs you.
export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
  const root = el("div", { className: "strip" });
  // The parts, in the spec's order: the breadcrumb and title, the Now band (with the waiting or
  // closed line), the quiet facts. Each is rebuilt only when its own input changes. The ages (the run's,
  // the Now line's, the quiet line's), the needs-you count and the pulse move in place, so a
  // focused link, button or pill keeps its focus.
  const head = el("div", { className: "strip-head" });
  const trail = el("nav", { className: "strip-crumbs" });
  trail.setAttribute("aria-label", "Breadcrumb");
  const trailList = el("ol");
  trail.append(trailList);
  const title = el("h1", { className: "strip-title" });
  head.append(trail, title);
  // The Now band: the status and what the agent does now, then the facts that decide an
  // intervention. The loudest block on the page.
  const band = el("div", { className: "strip-band" });
  const bandMain = el("div", { className: "band-main" });
  const nowRow = el("div", { className: "strip-now" });
  // The status leads: icon, colour and words, the first thing the page says about the room.
  const statusRow = el("div", { className: "run-status" });
  statusRow.hidden = true;
  const quiet = el("span", { className: "band-quiet" });
  bandMain.append(statusRow, quiet, nowRow);
  const facts = el("div", { className: "band-facts" });
  const factsInfo = el("div", { className: "band-info" });
  const acts = el("div", { className: "band-acts" });
  const stopSlot = el("div", { className: "band-stop" });
  acts.append(stopSlot);
  facts.append(factsInfo, acts);
  // What comes next (the waiting or closed line) lives in the band: one home per fact.
  const tail = el("div", { className: "strip-tail" });
  band.append(bandMain, tail, facts);
  // The status is announced from a hidden twin without the age: the visible row's age moves every
  // second for a run's first minute, and a live region there would be read out at each tick.
  const statusLive = el("span", { className: "run-status-live" });
  statusLive.setAttribute("role", "status");
  statusLive.setAttribute("aria-live", "polite");
  // The quiet facts: tier 1 always shows and wraps; tier 2 wraps open on a desktop and folds behind
  // Details on a phone. The disclosure is kept across rebuilds, so it stays as the reader left it.
  const row = el("div", { className: "strip-chips" });
  const tier1 = el("div", { className: "strip-tier1" });
  const details = el("details", { className: "strip-details" });
  const tier2 = el("div", { className: "strip-tier2" });
  details.append(el("summary", { textContent: "Details" }), tier2);
  root.append(head, band, row, statusLive);
  header.append(root);
  // Open above 640 px (the CSS hides its toggle there), closed by default below; set again only
  // when the width crosses the line, so a phone reader's choice stands. matchMedia, not
  // ::details-content: every browser then shows tier 2 on a desktop.
  const wide = typeof matchMedia === "function" ? matchMedia("(min-width: 641px)") : undefined;
  const fit = () => { details.open = !!wide?.matches; };
  fit();
  wide?.addEventListener("change", fit);
  row.append(tier1);
  const pill = el("button", { type: "button", className: "needs-pill" });
  let onNeeds = () => {};
  let onNow = (_seq: number) => {};
  let onApprovals = () => {};
  pill.onclick = () => onNeeds();
  const shown = { head: "", now: "", tail: "", status: "", crumbs: "" };
  return {
    stopSlot,
    update(i: StripInput): void {
      const t = now();
      const st = i.summary?.status;
      const text = st?.issue?.title ? `#${st.issue.number} ${st.issue.title}` : `Room ${i.roomId}`;
      const phase = st?.phase || i.phase;
      // The title links its issue, when that is https: the issue chip it replaces said no more.
      const href = st?.issue?.title && /^https:\/\//.test(st.issue.url) ? st.issue.url : "";
      if (title.textContent !== text || (title.querySelector("a")?.getAttribute("href") ?? "") !== href) {
        title.replaceChildren(href ? safeLink(text, href) : document.createTextNode(text));
        title.title = text; // one line, cut with an ellipsis (two on a phone): the whole of it on hover
      }
      const crumbsKey = JSON.stringify([st?.project, st?.repository, st?.issue, st?.pr?.url]);
      if (crumbsKey !== shown.crumbs) {
        trailList.replaceChildren(...crumbs(i.summary));
        trail.hidden = trailList.childElementCount === 0;
        shown.crumbs = crumbsKey;
      }
      document.title = phase ? `${text} · ${phase} · Maku` : `${text} · Maku`;
      const { now: latest, sealedBy, needs, approvals: _pend, pulse: beat, ...rest } = i;
      const status = statusOf(i, t);
      const headKey = JSON.stringify([rest, status.kind, !!st && saysRun(status, st)]);
      if (headKey !== shown.head) {
        const [one, two] = chips(i, t, status);
        tier1.replaceChildren(...one);
        tier2.replaceChildren(...two);
        if (two.length === 0) details.remove();
        else if (!details.isConnected) row.append(details);
        row.hidden = one.length === 0 && two.length === 0;
        factsInfo.replaceChildren(...(st ? [budgetChip(st), mergeChip(st)].filter((x): x is HTMLElement => !!x) : []));
        shown.head = headKey;
      } else if (st?.run) {
        const run = row.querySelector(".chip-run");
        if (run) setRun(run, st, t);
      }
      if (needs > 0) {
        const p = `Needs you · ${needs}`;
        if (pill.textContent !== p) pill.textContent = p;
        if (pill.parentElement !== acts) acts.prepend(pill);
      } else pill.remove();
      // The pulse (liveness.ts): the band moves only while the room is alive, and a quiet run says so.
      const on = beat?.on ? "on" : "off";
      if (band.dataset.pulse !== on) band.dataset.pulse = on;
      const q = beat?.quietMs !== undefined ? `quiet for ${span(beat.quietMs)}` : "";
      if (quiet.textContent !== q) quiet.textContent = q;
      const step = i.summary?.step;
      const own = ownStep(i.summary);
      // A line that waits for an approval takes you to its card; one that waits for a PR links it.
      const toCard = status.kind === "waiting-you" || status.kind === "waiting-other";
      const prUrl = status.kind === "waiting-pr" && isGitHubUrl(step?.url) ? step!.url! : "";
      const said = status.kind ? statusOf(i, t, false).words : "";
      if (statusLive.textContent !== said) statusLive.textContent = said;
      const statusKey = JSON.stringify([status, prUrl, phaseTitle(i)]);
      if (statusKey !== shown.status) {
        statusRow.hidden = !status.kind;
        statusRow.dataset.kind = status.kind;
        band.dataset.kind = status.kind;
        statusRow.title = phaseTitle(i);
        const icon = el("span", { className: "run-status-icon" });
        const svg = statusIcon(status.kind);
        if (svg) icon.append(svg);
        else icon.textContent = status.icon;
        icon.setAttribute("aria-hidden", "true"); // the words say it all
        let words: HTMLElement;
        if (toCard) {
          words = el("a", { className: "run-status-words", href: "#needs-title", textContent: status.words });
          words.onclick = (e) => { e.preventDefault(); onApprovals(); };
        } else if (prUrl) {
          words = el("a", { className: "run-status-words", href: prUrl, textContent: status.words, rel: "noopener noreferrer", target: "_blank" });
        } else words = el("span", { className: "run-status-words", textContent: status.words });
        statusRow.replaceChildren(icon, " ", words); // the space keeps the copied text readable; the flex row ignores it
        shown.status = statusKey;
      }
      const present = i.running ?? !!latest;
      // A run on: what it does now sits beside the status. None: what comes next leads, and the
      // last activity follows it as a quiet line.
      const run = present ? "on" : "off";
      if (band.dataset.run !== run) {
        band.dataset.run = run;
        if (present) quiet.after(nowRow);
        else tail.after(nowRow);
      }
      // The tick redraws the age in place, from the line nowLine showed: a plan that waits keeps
      // its words rather than the scoper's last ones (planWaits).
      const nowKey = JSON.stringify([latest, i.running, i.ran || !!st?.run, i.snap?.you.role, i.snap?.you.driver, !!(st?.next || own),
        st?.reasonCode, st?.state, i.phase, !!i.sealed]);
      if (nowKey !== shown.now) {
        nowRow.replaceChildren(...nowLine(i, t, (seq) => onNow(seq)));
        shown.now = nowKey;
      } else if (latest) {
        const b = nowRow.querySelector<HTMLElement>(".now-link");
        const n = planWaits(latest, i.summary, present);
        if (b && n) setNow(b, n, t, present);
      }
      // What a Needs-you card or pending approval already holds belongs to the pill and the panel,
      // never repeated in the band's Next (DESIGN.md).
      const heldByNeeds = i.needs > 0 || (i.approvals?.total ?? 0) > 0;
      const tailKey = JSON.stringify([sealedBy, i.sealed, i.snap?.you.principal, st?.phase, i.phase, st?.reason, st?.next, own, st?.reasonCode, i.cardActs, heldByNeeds]);
      if (tailKey !== shown.tail) {
        const lines: HTMLElement[] = [];
        if (sealedBy || i.sealed) lines.push(el("div", { className: "closed", textContent: sealedText(i) }));
        else if (!heldByNeeds) {
          if (st?.reason || st?.next) {
            // Who acts and what leads, the band's sentence; why follows, quieter. A reason with
            // nothing next leads alone.
            const line = el("div", { className: "waiting" });
            const onCard = CARD_ACT_REASON[st.reasonCode ?? ""];
            const carded = !!(onCard && st.next && i.cardActs?.includes(onCard.act));
            const what = el("span", { className: "next-what" });
            what.append(...withCode(cap(carded ? onCard!.line : st.next || st.reason!)));
            line.append(what);
            if (st.next && st.reason) {
              const why = el("span", { className: "next-why" });
              why.append(...withCode(`Why: ${st.reason.charAt(0).toLowerCase()}${st.reason.slice(1)}`));
              line.append(why);
            }
            if (carded) {
              const fold = el("details", { className: "next-commands" });
              const cmds = el("p");
              cmds.append(...withCode(cap(st.next!)));
              fold.append(el("summary", { textContent: "or comment on the issue" }), cmds);
              line.append(fold);
            }
            lines.push(line);
          }
          // A step no Needs-you card holds: say where to act, and link it on GitHub. What the
          // cards hold (an approval, a merge, a question), the pill takes you to.
          if (own) {
            const line = el("div", { className: "waiting", textContent: "Your move: " });
            line.append(isGitHubUrl(own.url) ? safeLink(own.label, own.url!) : document.createTextNode(own.label));
            lines.push(line);
          }
        }
        // What comes next: the band's lead while no run is on; a closed room has nothing next.
        const next = lines.length > 0 && !(sealedBy || i.sealed);
        tail.classList.toggle("strip-next", next);
        tail.replaceChildren(...lines);
        shown.tail = tailKey;
      }
    },
    onNeedsClick(f: () => void): void { onNeeds = f; },
    onApprovalsClick(f: () => void): void { onApprovals = f; },
    onNowClick(f: (seq: number) => void): void { onNow = f; },
    // dispose drops the width listener: the page calls it when the strip leaves.
    dispose(): void { wide?.removeEventListener("change", fit); },
  };
}
