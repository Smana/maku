// SPDX-License-Identifier: Apache-2.0

// The chat view: the event log read as a conversation. Messages are bubbles, a
// tool_call pairs with its tool_result into one collapsed row (by callId), the
// policy's decisions hang off that row as badges, and state_changed/turn become
// slim timeline markers. The raw stream stays one toggle away (roomview.ts).
// Plumbing (markers and system lines that say nothing the reader acts on) folds:
// a run of consecutive plumbing rows reads as one "· turn <id> · N changes" line (the
// turn named when the run holds one), open on click.
// The same untrusted-text rules as render.ts hold: DOM nodes and textContent only.

import { reasonText } from "./reasons";
import { providerText } from "./refusals";
import type { RoomEvent } from "./conn";
import { Clips } from "./clip";
import { askedText, decisionNodes } from "./decision";
import { teachLesson } from "./lessons-api";
import { deliveryChip, handoffHead, kindChip, markdown, stateHead } from "./render";
import { glyph, glyphFor, type GlyphName } from "./glyphs";
import { icon, type IconName } from "./icons";
import { maxRows } from "./limits";
import { outLink } from "./links";
import { span } from "./duration";
import { clockEl, plural, setDay } from "./format";
import { personName, personNodes } from "./person";
import type { Pulse } from "./liveness";
import { terminal, type Latest } from "./room-state";
import { screenshotCard, shotFromPayload, type Shot } from "./shots";
import { REFUSALS } from "./skills";
import { count, emptyTally, stepLine, stepState, type StepCall, type StepTally } from "./step";

function el(tag: string, cls: string, text?: string): HTMLElement {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
}

export interface RememberContext {
  canTeach?: boolean;
  repository?: string;
  class?: string;
  get?: typeof fetch;
}

// rememberAction returns a "Remember this" button for human steering messages when the viewer
// has write access to teach repository lessons; clicking it opens an inline editor that posts
// {repository, text, class, roomID, seq} to /api/lessons.
export function rememberAction(ev: RoomEvent, roomID: string, ctx?: RememberContext): HTMLButtonElement | null {
  if (ev.type !== "message" || ev.actor?.kind !== "human" || ev.payload?.delivery !== "steering") {
    return null;
  }
  if (!ctx?.canTeach) {
    return null;
  }

  const btn = el("button", "remember-this", "Remember this") as HTMLButtonElement;
  btn.type = "button";
  btn.dataset.act = "remember";

  let editor: HTMLFormElement | null = null;

  btn.onclick = () => {
    if (editor && editor.isConnected) {
      editor.querySelector<HTMLButtonElement>('button[data-act="remember-confirm"]')?.focus();
      return;
    }

    const hostRow = btn.closest(".row, .msg");
    const form = el("form", "remember-editor") as HTMLFormElement;
    editor = form;

    const textLabel = el("label", "remember-field");
    textLabel.append(el("span", "", "Lesson"));
    const textInput = document.createElement("textarea");
    textInput.name = "text";
    textInput.rows = 2;
    textInput.maxLength = 500;
    textInput.value = String(ev.payload?.text ?? "").trim();
    textLabel.append(textInput);

    const classLabel = el("label", "remember-field");
    classLabel.append(el("span", "", "Policy"));
    const classInput = document.createElement("input");
    classInput.type = "text";
    classInput.name = "class";
    classInput.placeholder = "All tasks (optional)";
    classInput.value = ctx.class ?? "";
    classLabel.append(classInput);

    const errLine = el("p", "remember-error");
    errLine.setAttribute("role", "alert");

    const actions = el("div", "remember-actions");
    const confirmBtn = el("button", "primary remember-confirm", "Confirm") as HTMLButtonElement;
    confirmBtn.type = "submit";
    confirmBtn.dataset.act = "remember-confirm";
    const cancelBtn = el("button", "remember-cancel", "Cancel") as HTMLButtonElement;
    cancelBtn.type = "button";
    cancelBtn.dataset.act = "remember-cancel";
    actions.append(confirmBtn, cancelBtn);

    form.append(textLabel, classLabel, errLine, actions);

    const setBusy = (on: boolean) => {
      textInput.disabled = on;
      classInput.disabled = on;
      confirmBtn.disabled = on;
      cancelBtn.disabled = on;
    };

    cancelBtn.onclick = () => {
      form.remove();
      editor = null;
      btn.focus();
    };

    form.onsubmit = (submitEv) => {
      submitEv.preventDefault();
      if (confirmBtn.disabled) return;
      setBusy(true);
      errLine.textContent = "";
      void teachLesson(
        {
          repository: ctx.repository ?? "",
          text: textInput.value,
          class: classInput.value.trim(),
          roomID,
          seq: ev.seq,
        },
        ctx.get ?? fetch,
      )
        .then((lesson) => {
          form.remove();
          editor = null;
          const scope = lesson.class ? `${lesson.class} tasks` : "all tasks";
          const ack = el(
            "p",
            "remember-ack",
            `Learned ${lesson.id} for ${scope}: "${lesson.text}". Used from the next run.`,
          );
          ack.setAttribute("role", "status");
          if (hostRow) hostRow.append(ack);
          else btn.after(ack);
        })
        .catch((err) => {
          setBusy(false);
          errLine.textContent = err instanceof Error ? err.message : String(err);
        });
    };

    if (hostRow) hostRow.append(form);
    else btn.after(form);
    confirmBtn.focus();
  };

  return btn;
}

// A class name from a payload value: letters, digits, _ and - only.
const cls = (v: unknown) => String(v ?? "").replace(/[^A-Za-z0-9_-]/g, "");

function redacted(ev: RoomEvent): HTMLElement | null {
  return ev.redactions?.length ? el("div", "redacted", `redacted: ${ev.redactions.join(", ")}`) : null;
}

// actorGlyph is an actor's mark beside its name: its role's glyph, the rail's own (glyphs.ts), a
// person for a human and the pipeline's branch for a system actor (the factory, the broker). A mark
// in ink, not a colour: on this page colour means state (DESIGN.md).
export function actorGlyph(actor: RoomEvent["actor"]): GlyphName {
  if (actor.kind === "human") return "person";
  if (actor.kind === "system") return "branch";
  return glyphFor(actor.role ?? "", actor.role ?? "");
}

// actorName is how the conversation names an actor: "you" for the viewer, else its room role
// and short id. The rail's steer card names a steerer the same way.
export function actorName(actor: RoomEvent["actor"], you?: string, login?: string): string {
  const name = personName({ principal: actor.id, login }, you);
  return actor.role && name !== "you" ? `${actor.role} · ${name}` : name;
}

// who names the actor with actorName, the full id as the title, after its role's glyph. A name that
// cuts the id (a long human id, "alic…") has the whole id beside it for assistive tech: never in
// a tooltip only.
function who(ev: RoomEvent, you?: string, login?: string): (HTMLElement | SVGSVGElement)[] {
  const id = ev.actor.id;
  const name = actorName(ev.actor, you, login);
  const mark = glyph(actorGlyph(ev.actor));
  mark.classList.add("actor-glyph");
  if (!ev.actor.role) return [mark, ...personNodes(id, { you, login, cls: "who" })];
  const w = el("span", "who", name);
  w.title = id;
  return [mark, w];
}

// whoText is who as one string, for a summary line.
function whoText(ev: RoomEvent): string {
  return actorName(ev.actor);
}

// A brief shorter than this reads whole: only the long boilerplate folds.
const briefMin = 400;

// briefKind says whether a message is boilerplate a reader rarely re-reads: the factory's task
// snapshot (a task_state message), or a run's brief, which the bridge mirrors as the agent's own
// message addressed to it (bridge/mapping.go: a user-source MessageEvent). Short ones are not folded.
export function briefKind(ev: RoomEvent): "snapshot" | "brief" | "" {
  const p = ev.payload ?? {};
  if (String(p.text ?? "").length < briefMin) return "";
  if (p.kind === "task_state") return "snapshot";
  if (ev.actor.kind === "agent" && Array.isArray(p.to) && p.to.includes(ev.actor.id)) return "brief";
  return "";
}

// briefPurpose is a brief's first line, as plain text, clipped: "You are the implementer for …". A
// parenthesised digest (the snapshot's "(sha256 7f65…, untrusted)") is detail, not purpose: it goes.
export function briefPurpose(text: string): string {
  const line = (text.split("\n").find((l) => l.trim()) ?? "").replace(/\s*\((?:sha256 )?[0-9a-f]{16,}[^)]*\)/g, "")
    .replace(/[`*_#>]/g, "").replace(/\s+/g, " ").trim();
  return line.length > 160 ? `${line.slice(0, 159).trimEnd()}…` : line;
}

// bubble renders a message as the agent's or human's prose, folded when long (clip.ts).
function bubble(ev: RoomEvent, clips: Clips, you?: string, login?: string): HTMLElement {
  const p = ev.payload ?? {};
  const row = el("article", `msg from-${cls(ev.actor.kind)}`);
  row.dataset.at = ev.ts;
  row.dataset.seq = String(ev.seq);
  const head = el("header", "msg-head");
  head.append(...who(ev, you, login));
  const delivery = deliveryChip(p);
  if (delivery) head.append(delivery);
  const change = kindChip(ev);
  if (change) head.append(change);
  if (p.kind === "review_verdict" && p.verdict) {
    head.append(el("span", `chip verdict-${cls(p.verdict)}`, `verdict: ${p.verdict}`));
  }
  head.append(clockEl(ev.ts));
  const body = el("div", "bubble");
  const text = markdown(String(p.text ?? ""), 3);
  body.append(text);
  const kind = briefKind(ev);
  if (kind) {
    // A brief folds to its first line: the text stays in the DOM, so copy and find-in-page reach it
    // (Chrome opens a closed <details> on a match).
    row.dataset.brief = kind;
    const fold = el("details", "brief") as HTMLDetailsElement;
    const toggle = el("span", "brief-toggle", "Show the full brief");
    const sum = el("summary", "brief-summary");
    sum.append(el("span", "brief-kind", kind === "snapshot" ? "Task snapshot" : "Run brief"), el("span", "brief-purpose", briefPurpose(String(p.text))), toggle);
    fold.append(sum, body);
    fold.addEventListener("toggle", () => { toggle.textContent = fold.open ? "Hide the brief" : "Show the full brief"; });
    row.append(head, fold);
  } else {
    row.append(head, body);
    clips.attach(body, text, ev.seq);
  }
  const r = redacted(ev);
  if (r) row.append(r);
  return row;
}

// One tool row's state: the call, its result when it lands, and the policy's
// decisions about it, re-rendered together whenever one changes.
interface Call {
  seq: number; // the row's place: the call's seq, or an orphan result's own
  callId: string;
  call?: RoomEvent;
  result?: RoomEvent;
  decisions: RoomEvent[];
  over?: boolean; // its run ended: no result will come
}

// runOf is the principal of the run an event belongs to, as the room's participants name it.
const runOf = (ev: RoomEvent) => (ev.runId ? `agent:${ev.runId}` : ev.actor.id);

// preview is the one-line summary of a call: its command, or its args compacted.
function preview(call: RoomEvent | undefined, result: RoomEvent | undefined): string {
  const args = call?.payload?.args;
  if (args && typeof args.command === "string") return args.command;
  if (args) return JSON.stringify(args);
  const out = String(result?.payload?.output ?? "");
  return out.split("\n", 1)[0];
}

function polBadge(d: RoomEvent): HTMLElement {
  const p = d.payload ?? {};
  // policy_decision carries `decision`; decision_applied may carry only a ref.
  const label = p.decision ?? (p.kind === "decision_applied" ? "applied" : "?");
  return el("span", `pol pol-${cls(label)}`, `policy: ${label}`);
}

// The status a call line shows. ok is the norm: a muted check, no word. The rest are
// named beside their icon, so a colour is never the only sign.
const statuses: Record<string, [IconName, boolean]> = {
  ok: ["check", false], running: ["spinner", false], rejected: ["ban", true], error: ["x", true], lost: ["circle", true],
};
// The word a status is read as, when it is not the status itself.
const statusWords: Record<string, string> = { lost: "no result recorded" };

function statusMark(status: string): HTMLElement {
  const [glyph, worded] = statuses[status] ?? ["x", true];
  const s = el("span", `t-status st-${cls(status)}`);
  // A worded status is announced by its word; the icon then only decorates it.
  s.append(icon(glyph, worded ? undefined : status));
  if (worded) s.append(el("span", "", statusWords[status] ?? status));
  return s;
}

// An output longer than this many lines, or characters, opens capped, with a "show all":
// a long line with few newlines would otherwise fill the page.
const capLines = 20;
const capChars = 1500;

function toolRow(c: Call): HTMLElement {
  const status = c.result ? String(c.result.payload?.status ?? "ok") : c.over ? "lost" : "running";
  const d = el("details", `tool st-${cls(status)}`) as HTMLDetailsElement;
  d.dataset.seq = String(c.seq);
  d.dataset.callId = c.callId;
  d.dataset.lastSeq = String(Math.max(...[c.call, c.result, ...c.decisions].map((e) => e?.seq ?? 0)));
  const name = c.call ? String(c.call.payload?.tool ?? "tool") : "tool";
  const args = c.call?.payload?.args;
  const command = args && typeof args.command === "string" ? args.command : undefined;
  // What the step's summary line reads off the row (step.ts).
  d.dataset.tool = name;
  d.dataset.status = status;
  d.dataset.start = (c.call ?? c.result ?? c.decisions[0])!.ts;
  if (c.result) d.dataset.end = c.result.ts;

  const sum = el("summary", "");
  // A shell command reads as one: a prompt, then the command. Any other tool is named.
  sum.append(name === "terminal" && command !== undefined ? el("span", "t-prompt", "$") : el("span", "t-name", name));
  sum.append(el("code", "t-cmd", preview(c.call, c.result)), statusMark(status));
  const by = c.call?.payload?.decidedBy;
  // An allowed call is the norm: only a decision that is not a plain allow, or one a
  // person made, earns a badge.
  for (const dec of c.decisions) if (by || dec.payload?.decision !== "allow") sum.append(polBadge(dec));
  if (by) sum.append(el("span", "pol pol-by", `decided by ${cls(by)}`));
  sum.append(clockEl((c.result ?? c.call ?? c.decisions[0])!.ts));

  const body = el("div", "t-body");
  if (command !== undefined) body.append(el("pre", "t-command", command));
  // The arguments the summary does not already show: all of them for a tool with no
  // command, the rest beside one, nothing when the command was all there was.
  const rest = args && command !== undefined ? Object.fromEntries(Object.entries(args).filter(([k]) => k !== "command")) : args;
  if (c.call && (command === undefined || Object.keys(rest ?? {}).length > 0)) {
    body.append(el("div", "t-sec", "arguments"));
    body.append(el("pre", "t-args", JSON.stringify(rest ?? null, null, 2)));
  }
  if (c.result) {
    const p = c.result.payload ?? {};
    const output = String(p.output ?? "");
    body.append(el("div", "t-sec", `output · ${p.bytes ?? "?"} B${p.truncated ? " · truncated" : ""}`));
    const out = el("pre", "t-out", output);
    body.append(out);
    if (output.replace(/\n$/, "").split("\n").length > capLines || output.length > capChars) {
      out.classList.add("capped");
      const more = el("button", "t-more", "Show all") as HTMLButtonElement;
      more.type = "button";
      more.onclick = () => {
        const capped = out.classList.toggle("capped");
        more.textContent = capped ? "Show all" : "Show less";
      };
      body.append(more);
    }
  } else {
    body.append(el("div", "t-sec", c.over ? "The run ended with no result recorded for this call." : "waiting for the result…"));
  }
  const meta = [`callId ${c.callId}`];
  if (c.call?.payload?.class) meta.push(`policy ${c.call.payload.class}`);
  if (c.call?.payload?.risk) meta.push(`risk ${c.call.payload.risk}`);
  body.append(el("div", "t-meta", meta.join(" · ")));
  for (const e of [c.call, c.result, ...c.decisions]) {
    const r = e ? redacted(e) : null;
    if (r) body.append(r);
  }
  d.append(sum, body);
  return d;
}

// ANSWER_SOURCES are the closed source labels rendered in the room timeline.
const ANSWER_SOURCES: Record<string,string> = { form:"in a form, from a coding agent", relayed:"relayed by a coding agent", web:"on this page", slack:"in Slack" };

// marker renders a state_changed or turn as one slim timeline line.
function marker(ev: RoomEvent): HTMLElement {
  const p = ev.payload ?? {};
  const kind = ev.type === "turn" ? "turn" : String(p.kind ?? "");
  const row = el("div", `mark mk-${cls(kind)}`);
  row.dataset.seq = String(ev.seq);
  if (ev.type === "turn" && p.turnId) row.dataset.turn = String(p.turnId); // names its fold
  let raw = ""; // a provider's own text: folded, never the sentence
  let text: string;
  switch (ev.type === "turn" ? "turn" : p.kind) {
    case "turn":
      text = `turn ${p.turnId ?? "?"} ${p.phase ?? "?"}`;
      break;
    case "harness_status":
      text = `harness ${p.previous ? p.previous + " → " : ""}${p.status ?? "?"}`;
      break;
    case "run_phase":
      text = `run ${String(p.phase ?? "?").toLowerCase()}${p.reason ? ": " + reasonText(String(p.reason)) : ""}`;
      break;
    case "room_phase":
      text = `room ${String(p.phase ?? "?").toLowerCase()}${p.reason ? ": " + p.reason : ""}`;
      break;
    case "answer": {
      const how=ANSWER_SOURCES[String(p.source ?? "")];
      text=how ? `question answered · ${how}` : "question answered";
      break;
    }
    case "run_requested":
      text = `run requested: ${p.role ?? "?"}${p.via ? " via " + p.via : ""}${usedNotes(p.consumed, "")}`;
      break;
    case "queued_consumed":
      text = usedNotes(p.refs, `run ${p.runId ?? "?"}`).replace(/^ · /, "");
      break;
    case "policy_decision":
    case "decision_applied":
      text = `policy: ${p.decision ?? "?"}${p.class ? " · " + p.class : ""}${p.callId ? " · " + p.callId : ""}`;
      break;
    case "limit":
      text = `room sealed${p.events ? `: ${p.events} events` : p.reason ? ": " + p.reason : ""}`;
      break;
    case "harness_error":
      text = providerText(String(p.code ?? ""));
      raw = [p.code, p.detail].filter(Boolean).join(": ");
      break;
    case "delivered":
    case "undeliverable":
    case "interrupted":
    case "queued_removed":
      text = `${stateHead(p)}${p.code ? " · " + p.code : ""}`;
      break;
    case "harness_paused":
      text = "harness paused";
      break;
    case "harness_event":
      text = `harness event the UI does not know: ${p.harnessKind ?? p.detail ?? "?"}`;
      break;
    default:
      text = [kind, ...Object.entries(p).filter(([k]) => k !== "kind").map(([k, v]) => `${k}=${typeof v === "object" ? JSON.stringify(v) : v}`)].join(" · ");
  }
  row.append(el("span", "dot"), el("span", "mark-text", text));
  if (raw) {
    const d = el("details", "mark-raw");
    d.append(el("summary", "", "What it said"), el("code", "", raw));
    row.append(d);
  }
  row.append(clockEl(ev.ts));
  return row;
}

// usedNotes names the queued notes a run's brief quoted, by seq: " · queued #3, #5 used by run x"
// (by, when set), or "" when it quoted none.
function usedNotes(refs: unknown, by: string): string {
  const seqs = Array.isArray(refs) ? refs.filter((r): r is number => typeof r === "number") : [];
  if (!seqs.length) return "";
  return ` · queued ${seqs.map((r) => "#" + r).join(", ")} used${by ? " by " + by : ""}`;
}

// sysline renders membership and coordination as a subtle single line.
function sysline(ev: RoomEvent, name: (principal: string) => string): HTMLElement {
  const p = ev.payload ?? {};
  const named = (v: unknown) => (typeof v === "string" && v ? name(v) : "?");
  let text: string;
  switch (ev.type) {
    case "participant":
      text = `${named(p.principal)} ${p.change ?? "?"}${p.role && p.change !== "left" ? " as " + p.role : ""}${p.approver ? " (approver)" : ""}`;
      break;
    case "driver":
      text = `driver: ${named(p.from)} → ${named(p.to)}${p.reason ? " · " + p.reason : ""}`;
      break;
    default:
      text = `${ev.type}: ${JSON.stringify(p)}`;
  }
  const row = el("div", "sys", text);
  row.dataset.seq = String(ev.seq);
  row.append(clockEl(ev.ts));
  return row;
}

const short = (c: unknown) => (typeof c === "string" && c ? ` (${c.slice(0, 7)})` : "");

// skillLine is the one line a skills_pinned or skill_loaded message reads as, from its structured
// `skill` field; the broker's own text when the field is missing or has no known shape.
export function skillLine(p: any): string {
  const s = p?.skill;
  if (p?.kind === "skill_loaded" && typeof s?.name === "string") return `Skill loaded: ${s.name}${short(s.commit)}`;
  if (p?.kind === "skills_pinned" && s && typeof s === "object") {
    const role = typeof s.role === "string" && s.role ? s.role : "the run";
    const offered = Array.isArray(s.offered) ? s.offered.filter((n: unknown) => typeof n === "string") : [];
    const refused = Array.isArray(s.refused) ? s.refused.filter((r: any) => typeof r?.name === "string") : [];
    const parts: string[] = [];
    if (offered.length) parts.push(`Skills offered to ${role}: ${offered.join(", ")}${short(s.commit)}`);
    if (refused.length) parts.push(`refused: ${refused.map((r: any) => `${r.name}${typeof r.code === "string" && r.code ? ` (${REFUSALS[r.code] ?? r.code})` : ""}`).join(", ")}`);
    if (parts.length) return parts.join(" · ");
    return s.outcome === "unavailable" ? `Skills for ${role}: unavailable` : `Skills for ${role}: none`;
  }
  return String(p?.text ?? "");
}

// skillNote renders a broker message about skills as a slim system line (textContent only).
function skillNote(ev: RoomEvent): HTMLElement {
  const row = el("div", `sys sys-skill mk-${cls(ev.payload?.kind)}`, skillLine(ev.payload));
  row.dataset.seq = String(ev.seq);
  row.append(clockEl(ev.ts));
  return row;
}

// textless is the one line a message with no text reads as, or "" when it has text. A run's timings and
// the audit stage's record carry their facts in a field of their own; any other kind says what it is: an
// empty bubble says nothing, and looks like a message that failed to load.
export function textless(ev: RoomEvent): string {
  const p = ev.payload ?? {};
  if (typeof p.text === "string" && p.text.trim()) return "";
  if (p.kind === "run_timings" && p.timings?.phases && typeof p.timings.phases === "object") {
    const spent = Object.entries(p.timings.phases as Record<string, unknown>)
      .filter((e): e is [string, number] => typeof e[1] === "number" && e[1] > 0).sort((a, b) => b[1] - a[1]);
    const of = (n: unknown, one: string) => (typeof n === "number" && n > 0 ? [plural(n, one)] : []);
    return ["Where the run's time went", ...spent.map(([phase, s]) => `${phase} ${span(s * 1000)}`),
      ...of(p.timings.checkRuns, "check run"), ...of(p.timings.steps, "step")].join(" · ");
  }
  if (p.kind === "output_shadowed" && typeof p.output?.type === "string") {
    const o = p.output;
    const refused = typeof o.reason === "string" && o.reason;
    return `The run wrote this ${o.type.replaceAll("_", " ")} itself. The factory's check, on trial, would have ` +
      (refused ? `stopped it: ${reasonText(o.reason)}` : "let it through");
  }
  const kind = typeof p.kind === "string" && p.kind !== "chat" ? p.kind.replaceAll("_", " ") : "message";
  return `${kind}${p.verdict ? `: ${String(p.verdict).replaceAll("_", " ")}` : ""} from ${whoText(ev)}, with no text`;
}

// textlessNote draws that line, with the GitHub object an output names.
function textlessNote(ev: RoomEvent, line: string): HTMLElement {
  const row = el("div", `sys mk-${cls(ev.payload?.kind)}`);
  row.append(el("span", "", line));
  row.dataset.seq = String(ev.seq);
  const url = String(ev.payload?.output?.object ?? "");
  if (url.startsWith("https://github.com/")) row.append(outLink("on GitHub", url));
  row.append(clockEl(ev.ts));
  const r = redacted(ev);
  if (r) row.append(r);
  return row;
}

// handoff renders work passing between roles: its line, then the agent's summary
// as markdown (untrusted, T10).
function handoff(ev: RoomEvent): HTMLElement {
  const p = ev.payload ?? {};
  const box = el("div", "handoff");
  box.dataset.seq = String(ev.seq);
  const line = el("div", "sys", `${handoffHead(p)}${p.branch ? " · " + p.branch : ""}`);
  line.append(clockEl(ev.ts));
  box.append(line, markdown(String(p.summary ?? ""), 3));
  return box;
}

// fallback keeps a type the view does not know visible, behind a toggle.
function fallback(ev: RoomEvent): HTMLElement {
  const d = el("details", "other");
  d.dataset.seq = String(ev.seq);
  d.append(el("summary", "", `${ev.type} · ${whoText(ev)}`), el("pre", "", JSON.stringify(ev.payload ?? null, null, 2)));
  return d;
}

// decisionRow is an approval's request or its answer as one sentence, the event behind it.
function decisionRow(ev: RoomEvent, ...text: (Node | string)[]): HTMLElement {
  const d = fallback(ev);
  d.classList.add("decision");
  const line = el("span", "decision-text");
  line.append(...text);
  d.querySelector("summary")!.replaceChildren(line, " ", clockEl(ev.ts));
  return d;
}

// The harness's note as a run starts (images/maku-harness/agent_run.py ProgressNotes): it repeats
// what the rail's live node and the Now band already say.
const harnessStart = /^(?:\(resumed\) )?Harness \([^)]*\): the agent started working\.$/;

// boring is whether ev is boilerplate Narrative leaves out and Activity shows: the harness's
// "started working" note, and the broker's "Skills offered to …" line (the run setup lists them).
export function boring(ev: RoomEvent): boolean {
  const p = ev.payload ?? {};
  if (ev.type !== "message") return false;
  if (p.kind === "skills_pinned") return true;
  return ev.actor.kind === "agent" && p.kind === "progress" && harnessStart.test(String(p.text ?? "").trim());
}

// plumbing is whether ev is a row the reader need not see one by one: a marker or a
// system line, except a harness error, a seal, and a driver change to or from you.
export function plumbing(ev: RoomEvent, you?: string): boolean {
  const p = ev.payload ?? {};
  if (!["state_changed", "turn", "participant", "driver"].includes(ev.type)) return false;
  if (p.kind === "harness_error" || p.kind === "limit") return false;
  return !(ev.type === "driver" && you !== undefined && (p.from === you || p.to === you));
}

// reveal opens every fold and row around row, so a link to it lands on a visible line.
export function reveal(row: HTMLElement): void {
  for (let n: HTMLElement | null = row; n; n = n.parentElement) if (n instanceof HTMLDetailsElement) n.open = true;
}

// focusRow takes the reader to row: opened, scrolled to, and focused, so a keyboard user
// continues from there. A row is no tab stop: tabindex -1 only lets the link focus it.
export function focusRow(row: HTMLElement): void {
  reveal(row);
  row.scrollIntoView?.({ block: "center" });
  if (!row.hasAttribute("tabindex")) row.tabIndex = -1;
  row.focus({ preventScroll: true });
}

const body = (fold: HTMLElement) => fold.querySelector<HTMLElement>(":scope > .fold-body")!;

// label writes a fold's line: the first turn it holds, when it holds one, and its count.
// The turn stays on the fold, so a row appended to it needs no walk of its rows.
function label(fold: HTMLElement, turn = body(fold).querySelector<HTMLElement>(":scope > [data-turn]")?.dataset.turn) {
  const n = body(fold).childElementCount;
  if (turn) fold.dataset.turn = turn;
  else delete fold.dataset.turn;
  fold.querySelector(":scope > summary")!.textContent = turn ? `turn ${turn} · ${n} changes` : `${n} changes`;
}

// tidy keeps a fold honest after a row left it: an empty one goes, one with a single
// row gives the row back to the stream, else its line is rewritten.
function tidy(fold: HTMLElement) {
  const inner = body(fold);
  if (inner.childElementCount === 0) fold.remove();
  else if (inner.childElementCount === 1) fold.replaceWith(inner.firstElementChild!);
  else label(fold);
}

// A step's DOM: the section that holds its owner (the agent's message) and, once a call
// or plumbing row joins, the toggle over them.
const callsOf = (step: HTMLElement) => step.querySelector<HTMLDetailsElement>(":scope > details.step-calls");
const stepBodyOf = (step: HTMLElement) => callsOf(step)?.querySelector<HTMLElement>(":scope > .step-body");

// Each step's tally (step.ts), counted as rows land and leave.
const tallies = new WeakMap<HTMLElement, StepTally>();
const tallyOf = (step: HTMLElement) => {
  let t = tallies.get(step);
  if (!t) tallies.set(step, (t = emptyTally()));
  return t;
};

// callOf is what a member row adds to its step's tally: a call, or nothing (plumbing).
function callOf(row: HTMLElement): StepCall | undefined {
  const d = row.dataset;
  return d.callId === undefined ? undefined : { tool: d.tool!, status: d.status!, start: d.start!, end: d.end };
}

// recount tallies a step from its rows: for the rare moves (rows changing step on an
// out-of-order replay), never on the live path.
function recount(step: HTMLElement) {
  const t = emptyTally();
  for (const r of stepBodyOf(step)?.querySelectorAll<HTMLElement>("[data-flow]") ?? []) count(t, callOf(r), 1);
  tallies.set(step, t);
}

// TranscriptView is how the transcript reads (transcript-view.ts): Narrative, the default, folds
// every step to its one line and leaves boilerplate and plumbing out; Activity opens them all.
export type TranscriptView = "narrative" | "activity";

// viewOf is the view of the transcript n sits in: its nearest [data-view], else Narrative.
export function viewOf(n: HTMLElement): TranscriptView {
  return n.closest<HTMLElement>("[data-view]")?.dataset.view === "activity" ? "activity" : "narrative";
}

// stepOpen is whether a step's calls show: always in Activity; in Narrative only a failed step
// opens itself, a running one says so in the live tail.
const stepOpen = (view: TranscriptView, state: string) => view === "activity" || state === "failed";

// applyView sets root's view and opens or folds every step in it to match: a change of view
// overrides the reader's own toggles, which then stay theirs until a step's state changes.
export function applyView(root: HTMLElement, view: TranscriptView): void {
  root.dataset.view = view;
  for (const calls of root.querySelectorAll<HTMLDetailsElement>("details.step-calls")) calls.open = stepOpen(view, calls.dataset.state ?? "");
}

// refreshStep rewrites a step's summary line from its tally and opens or folds it when its
// state changes, by the view's rule (stepOpen). A state that did not change leaves the
// reader's own toggle alone. A step of plumbing alone is quiet: Narrative leaves it out.
function refreshStep(step: HTMLElement) {
  const calls = callsOf(step);
  if (!calls) return;
  const t = tallyOf(step);
  const line = stepLine(t);
  const sum = calls.querySelector(":scope > summary")!;
  sum.replaceChildren(el("span", "step-head", line.head));
  // Visible separators keep the accessible name readable: "Ran 3 commands · 1 rejected · 15 s".
  const sep = () => el("span", "step-sep", " · ");
  if (line.exceptions) sum.append(sep(), el("span", "step-exc", line.exceptions));
  if (line.duration) sum.append(sep(), el("span", "step-dur", line.duration));
  const state = stepState(t);
  step.dataset.state = state;
  if (t.calls === 0) calls.dataset.quiet = "1";
  else delete calls.dataset.quiet;
  if (calls.dataset.state !== state) {
    calls.dataset.state = state;
    calls.open = stepOpen(viewOf(step), state);
  }
}

// moreButton opens bar's acts on a touch screen, where they would else stand under every message
// (app.css shows the button there only). A choice, Escape or a press elsewhere closes them.
function moreButton(bar: HTMLElement, seq: number): HTMLElement {
  const b = el("button", "row-more", "⋯") as HTMLButtonElement;
  b.type = "button";
  b.setAttribute("aria-label", `More for message ${seq}`);
  const elsewhere = (e: Event) => { if (!bar.contains(e.target as Node)) set(false); };
  const set = (open: boolean) => {
    bar.toggleAttribute("data-open", open);
    b.setAttribute("aria-expanded", String(open));
    if (open) document.addEventListener("pointerdown", elsewhere);
    else document.removeEventListener("pointerdown", elsewhere);
  };
  set(false);
  bar.addEventListener("click", (e) => { set(e.target === b && !bar.hasAttribute("data-open")); });
  bar.addEventListener("keydown", (e) => { if (e.key === "Escape" && bar.hasAttribute("data-open")) { e.stopPropagation(); set(false); b.focus(); } });
  return b;
}

// ChatView holds the log as a conversation, newest rows last. A resume can
// resend a seq: the row is replaced in place. A tool_call's row is re-rendered
// when its result or a decision lands, so a result never doubles its call.
export class ChatView {
  private rows = new Map<number, HTMLElement>();
  private seqs: number[] = [];
  private calls = new Map<string, Call>();
  // A decision whose call the page never saw (the tail started between them)
  // renders as a marker; if the call still arrives, the marker folds into it.
  private pending = new Map<string, RoomEvent[]>();
  // Each approval's request, for its answer's sentence: what was asked for.
  private asked = new Map<string, RoomEvent>();
  // Each run's screenshots the chat has shown, for the viewer's previous and next.
  private shots = new Map<string, Shot[]>();
  private clips: Clips;

  // fork, when set, gives every message and handoff a "fork here" at its seq. you, the
  // viewer's principal (or a getter for it, known once the state frame lands), names
  // the viewer's own rows "you". overflows measures a message's body for its fold
  // (clip.ts): the browser's layout, unless a test passes its own.
  constructor(private el: HTMLElement, private cap = maxRows, private fork?: (seq: number) => void,
    private you?: string | (() => string | undefined), overflows?: (body: HTMLElement) => boolean,
    private login?: (principal: string) => string | undefined) {
    this.clips = new Clips(overflows);
  }

  private viewer(): string | undefined { return typeof this.you === "function" ? this.you() : this.you; }

  // over is whether the run ev belongs to has ended, as the log said it: a call of its own that has no
  // result by then never gets one, and must not spin for good. A run that comes back (resumed) is not over.
  private ended = new Set<string>();
  private over(ev: RoomEvent): boolean { return this.ended.has(runOf(ev)); }
  private follow(ev: RoomEvent) {
    const p = ev.payload ?? {};
    const all = ev.type === "state_changed" && p.kind === "room_phase" && p.phase === "Closed";
    const run = ev.type === "state_changed" && p.kind === "run_phase" && terminal.has(String(p.phase)) ? runOf(ev)
      : ev.type === "participant" && p.change === "left" ? String(p.principal ?? "") : "";
    if (ev.type === "participant" && p.change === "joined") this.ended.delete(String(p.principal ?? ""));
    if (run) this.ended.add(run);
    if (!run && !all) return;
    for (const c of this.calls.values()) {
      if (c.result || c.over || !c.call || (!all && runOf(c.call) !== run)) continue;
      c.over = true;
      this.put(c.seq, toolRow(c), "member");
    }
  }

  // rowFor is the row of a call the page still holds, for a link to it.
  rowFor(callId: string): HTMLElement | undefined { return this.rows.get(this.calls.get(callId)?.seq ?? -1); }

  // destroy releases the ResizeObserver held by clips when this view is unmounted.
  destroy(): void { this.clips.destroy(); }

  apply(ev: RoomEvent) {
    const p = ev.payload ?? {};
    const you = this.viewer();
    this.follow(ev);
    const name = (principal: string) => personName({ principal, login: this.login?.(principal) }, you);
    const put = (row: HTMLElement) => {
      const quiet = plumbing(ev, you);
      if (quiet) row.dataset.plumbing = "1";
      this.put(ev.seq, row, quiet ? "member" : "break");
    };
    switch (ev.type) {
      case "message": {
        if (p.kind === "team_comment") break; // routed exclusively to the isolated Team rail tab
        if (!ev.actor.role && ev.actor.kind !== "human" && (p.kind === "skills_pinned" || p.kind === "skill_loaded")) {
          const note = skillNote(ev);
          if (boring(ev)) note.dataset.boring = "1";
          this.put(ev.seq, note, "member");
          break;
        }
        const bare = textless(ev);
        if (bare) {
          // A run's timings end it and read in the stream; an audit record is part of the step's work.
          this.put(ev.seq, textlessNote(ev, bare), p.kind === "run_timings" ? "break" : "member");
          break;
        }
        // An agent's message opens a step; anyone else's closes the one open.
        const row = this.tools(bubble(ev, this.clips, you, this.login?.(ev.actor.id)), ev.seq);
        if (boring(ev)) row.dataset.boring = "1";
        else row.dataset.speaker = `${ev.actor.id}|${ev.runId ?? ""}`;
        this.put(ev.seq, row, ev.actor.kind === "agent" ? "owner" : "break");
        break;
      }
      case "tool_call":
        this.merge(String(p.callId ?? `seq${ev.seq}`), ev, "call");
        break;
      case "tool_result":
        this.merge(String(p.callId ?? `seq${ev.seq}`), ev, "result");
        break;
      case "state_changed":
        if ((p.kind === "policy_decision" || p.kind === "decision_applied") && p.callId) {
          const callId = String(p.callId);
          if (this.calls.has(callId)) this.merge(callId, ev, "decision");
          else {
            const list = this.pending.get(callId) ?? [];
            if (!list.some((d) => d.seq === ev.seq)) list.push(ev);
            this.pending.set(callId, list);
            const row = marker(ev);
            row.dataset.pendingCallId = callId;
            put(row);
          }
        } else {
          put(marker(ev));
        }
        break;
      case "turn":
        put(marker(ev));
        break;
      case "participant":
        put(sysline(ev, name));
        break;
      case "driver": {
        // Never a breaker, even naming the viewer (which stays unfolded, as no plumbing).
        const row = sysline(ev, name);
        if (plumbing(ev, you)) row.dataset.plumbing = "1";
        this.put(ev.seq, row, "member");
        break;
      }
      // An approval is part of the step's work, not a turn of the conversation.
      case "approval_requested":
        this.asked.set(String(p.approvalId), ev);
        this.put(ev.seq, decisionRow(ev, askedText(ev)), "member");
        break;
      case "approval_decided":
        this.put(ev.seq, decisionRow(ev, ...decisionNodes(ev, this.asked.get(String(p.approvalId)), you, this.login?.(ev.actor.id))), "member");
        break;
      case "handoff":
        this.put(ev.seq, this.tools(handoff(ev), ev.seq), "break");
        break;
      case "screenshot": {
        // Part of the step's work, like a tool call: the agent took it.
        const s = shotFromPayload(p);
        if (!s) { this.put(ev.seq, fallback(ev), "member"); break; }
        const run = s.run || ev.runId || "";
        const list = this.shots.get(run) ?? [];
        if (!list.some((x) => x.digest === s.digest)) list.push(s);
        list.sort((a, b) => a.n - b.n);
        this.shots.set(run, list);
        this.put(ev.seq, screenshotCard(ev.roomId, ev.seq, s, () => this.shots.get(run) ?? []), "member");
        break;
      }
      default:
        this.put(ev.seq, fallback(ev), "break");
    }
  }

  private merge(callId: string, ev: RoomEvent, part: "call" | "result" | "decision") {
    let c = this.calls.get(callId);
    if (!c) {
      c = { seq: ev.seq, callId, decisions: [] };
      this.calls.set(callId, c);
      // Adopt decisions rendered as markers while the call was unseen.
      for (const d of this.pending.get(callId) ?? []) {
        c.decisions.push(d);
        this.drop(d.seq);
      }
      this.pending.delete(callId);
    }
    if (part === "call") {
      c.call = ev;
      c.over = this.over(ev);
    }
    else if (part === "result") c.result = ev;
    else if (!c.decisions.some((d) => d.seq === ev.seq)) c.decisions.push(ev);
    this.put(c.seq, toolRow(c), "member");
  }

  // tools puts a "fork here" beside row, outside any summary, when forking is on.
  private tools(row: HTMLElement, seq: number): HTMLElement {
    const fork = this.fork;
    if (!fork) return row;
    const b = el("button", "fork-here", "Fork here") as HTMLButtonElement;
    b.type = "button";
    b.dataset.act = "fork";
    b.title = "Branch a room of your own from the log up to here";
    b.setAttribute("aria-label", `Fork here, at #${seq}`);
    b.onclick = () => fork(seq);
    const bar = el("div", "row-tools");
    bar.append(moreButton(bar, seq), b);
    const wrap = el("div", "row");
    wrap.append(row, bar);
    return wrap;
  }

  // The layout is two layers over the seq order. A step: an agent's message (its owner)
  // and the member rows after it (tool rows and plumbing), up to the next row that is
  // neither, inside one section.step. A fold: a run of two or more plumbing rows, inside
  // whatever holds them (a step's body, or the stream before any step).
  private flow(i: number): string | undefined { return this.rows.get(this.seqs[i])?.dataset.flow; }
  private isPlumbing(i: number): boolean { return this.rows.get(this.seqs[i])?.dataset.plumbing === "1"; }

  // One head per run of messages from the same actor in the same run: a message continues the
  // message before it (data-cont, its head left to Activity) when nothing but members (calls,
  // plumbing) and boilerplate sits between them. Any other row (a handoff, an error) breaks it.
  private passes(i: number): boolean {
    const d = this.rows.get(this.seqs[i])!.dataset;
    return d.speaker === undefined && (d.flow === "member" || d.boring === "1");
  }
  private head(i: number) {
    const row = this.rows.get(this.seqs[i]);
    const me = row?.dataset.speaker;
    if (!row || me === undefined) return;
    let j = i - 1;
    while (j >= 0 && this.passes(j)) j--;
    const cont = j >= 0 && this.rows.get(this.seqs[j])!.dataset.speaker === me;
    if (cont) row.dataset.cont = "1";
    else delete row.dataset.cont;
  }
  // day names the message's day at i when the message before it was on another one. Only a message
  // carries data-at, so tool rows and plumbing never open a day.
  private message(i: number): HTMLElement | null {
    const row = this.rows.get(this.seqs[i])!;
    return row.dataset.at ? row : row.querySelector<HTMLElement>(":scope > .msg[data-at]");
  }
  private day(i: number) {
    const msg = i < this.seqs.length ? this.message(i) : null;
    if (!msg) return;
    let j = i - 1;
    while (j >= 0 && !this.message(j)) j--;
    setDay(msg, msg.dataset.at!, j >= 0 ? this.message(j)!.dataset.at : undefined);
  }
  // heads re-reads the head and the day at i and at the first message from i on that it could change.
  private heads(i: number) {
    this.head(i);
    let j = i + 1;
    while (j < this.seqs.length && this.passes(j)) j++;
    if (j < this.seqs.length) this.head(j);
    this.day(i);
    let k = i + 1;
    while (k < this.seqs.length && !this.message(k)) k++;
    this.day(k);
  }

  // The fold around a row, if any.
  private foldOf(n: HTMLElement): HTMLElement | undefined {
    const parent = n.parentElement;
    return parent?.classList.contains("fold-body") ? parent.parentElement ?? undefined : undefined;
  }
  // within is the child of box that holds n, or null when box does not hold it.
  private within(n: HTMLElement, box: HTMLElement): HTMLElement | null {
    let c: HTMLElement | null = n;
    while (c && c.parentElement !== box) c = c.parentElement;
    return c;
  }
  // top is what sits in the stream for a row: its step, its fold, or the row itself.
  private top(n: HTMLElement): HTMLElement { return this.within(n, this.el) ?? n; }
  private stepOf(n: HTMLElement): HTMLElement | undefined {
    const t = this.top(n);
    return t.classList.contains("step") ? t : undefined;
  }
  // members is a step's member box, made on its first member.
  private members(step: HTMLElement): HTMLElement {
    const have = stepBodyOf(step);
    if (have) return have;
    const calls = el("details", "step-calls") as HTMLDetailsElement;
    const inner = el("div", "step-body");
    calls.append(el("summary", ""), inner);
    step.append(calls);
    return inner;
  }
  // box is where member i belongs: the body of the step its nearest non-member before
  // it owns, else the stream. Constant time: the row before i already sits in place.
  private box(i: number): HTMLElement {
    if (i === 0) return this.el;
    const prev = this.rows.get(this.seqs[i - 1])!;
    if (prev.dataset.flow === "owner") return this.members(this.stepOf(prev)!);
    if (prev.dataset.flow === "member") return (this.foldOf(prev) ?? prev).parentElement as HTMLElement;
    return this.el;
  }
  // settle drops a step's toggle once no member is left in it, and rewrites its line.
  private settle(step: HTMLElement | undefined) {
    if (!step) return;
    const inner = stepBodyOf(step);
    if (inner && inner.childElementCount === 0) callsOf(step)!.remove();
    else refreshStep(step);
  }
  private detach(n: HTMLElement) {
    const fold = this.foldOf(n);
    const step = this.stepOf(n);
    n.remove();
    if (fold) tidy(fold);
    if (step) count(tallyOf(step), callOf(n), -1);
    this.settle(step);
  }

  // rehome moves the members from index i on (up to the next non-member) into box,
  // before anchor: an owner landing among them takes them; a break or a lost owner
  // hands them to the stream. Their folds move whole.
  private rehome(i: number, box: HTMLElement, anchor: HTMLElement | null) {
    const touched = new Set<HTMLElement>();
    let moved = false;
    for (let j = i; j < this.seqs.length && this.flow(j) === "member"; j++) {
      const row = this.rows.get(this.seqs[j])!;
      const home = (this.foldOf(row) ?? row);
      if (home.parentElement === box) continue;
      const from = this.stepOf(row);
      if (from) touched.add(from);
      box.insertBefore(home, anchor);
      moved = true;
    }
    const to = this.stepOf(box);
    if (to && moved) touched.add(to);
    for (const s of touched) {
      recount(s);
      this.settle(s);
    }
  }

  private drop(seq: number) {
    const i = this.seqs.indexOf(seq);
    if (i < 0) return;
    const row = this.rows.get(seq)!;
    const flow = row.dataset.flow;
    const step = flow === "owner" ? this.stepOf(row) : undefined;
    this.detach(row);
    this.rows.delete(seq);
    this.seqs.splice(i, 1);
    if (step) {
      // A step without its owner hands its members to whatever holds the row before it.
      const box = this.box(i);
      this.rehome(i, box, box === this.el ? step : null);
      step.remove();
      this.settle(this.stepOf(box));
    } else if (flow === "break") {
      const box = this.box(i);
      this.rehome(i, box, box === this.el ? (i > 0 ? this.top(this.rows.get(this.seqs[i - 1])!).nextElementSibling as HTMLElement | null : this.el.firstElementChild as HTMLElement | null) : null);
    }
    this.regroup(i - 1);
    this.regroup(i);
    if (i < this.seqs.length) this.heads(i);
  }

  // regroup lays out the run of consecutive plumbing rows around index i: one fold for
  // two or more, the row alone for one. A fold that already holds just the run stays
  // (its open state with it); otherwise the run moves into a fresh one.
  private regroup(i: number) {
    if (i < 0 || i >= this.seqs.length || !this.isPlumbing(i)) return;
    let a = i, b = i;
    while (a > 0 && this.isPlumbing(a - 1)) a--;
    while (b < this.seqs.length - 1 && this.isPlumbing(b + 1)) b++;
    const box = this.box(a);
    const items = this.seqs.slice(a, b + 1).map((s) => this.rows.get(s)!);
    const held = new Set<Element>(items);
    const after = b + 1 < this.seqs.length ? this.within(this.rows.get(this.seqs[b + 1])!, box) : null;
    const sources = new Set(items.map((n) => this.foldOf(n)).filter((f): f is HTMLElement => !!f));
    if (items.length === 1) {
      const fold = this.foldOf(items[0]);
      if (fold) {
        box.insertBefore(items[0], after);
        tidy(fold);
      }
      return;
    }
    let target = [...sources].find((f) => [...body(f).children].every((c) => held.has(c)));
    if (!target) {
      target = el("details", "fold");
      (target as HTMLDetailsElement).open = [...sources].some((f) => (f as HTMLDetailsElement).open);
      target.append(el("summary", ""), el("div", "fold-body"));
    }
    const inner = body(target);
    if (inner.children.length !== items.length || items.some((n, k) => inner.children[k] !== n)) inner.replaceChildren(...items);
    if (target.parentElement !== box || target.nextElementSibling !== after) box.insertBefore(target, after);
    for (const f of sources) if (f !== target) tidy(f);
    tidy(target);
  }

  // joinsLastFold appends row, the newest, to the fold holding the row before it, when
  // that row ends the fold: no regroup, which would walk the whole run (O(n²) on a replay).
  private joinsLastFold(i: number, row: HTMLElement): boolean {
    const prev = i > 0 ? this.rows.get(this.seqs[i - 1]) : undefined;
    const fold = prev && this.foldOf(prev);
    if (!fold || body(fold).lastElementChild !== prev) return false;
    body(fold).append(row);
    label(fold, fold.dataset.turn ?? row.dataset.turn);
    return true;
  }

  private put(seq: number, row: HTMLElement, flow: "owner" | "member" | "break") {
    row.dataset.flow = flow;
    const old = this.rows.get(seq);
    if (old && old.dataset.plumbing === row.dataset.plumbing && old.dataset.flow === flow) {
      const step = this.stepOf(old);
      // A command the reader opened stays open when its result lands, and keeps the focus.
      if (old instanceof HTMLDetailsElement && row instanceof HTMLDetailsElement) row.open ||= old.open;
      const summary = old.querySelector(":scope > summary");
      const had = summary !== null && summary === document.activeElement;
      old.replaceWith(row); // inside its fold or step, if in one: a resend never doubles a line
      if (had) row.querySelector<HTMLElement>(":scope > summary")?.focus({ preventScroll: true });
      this.rows.set(seq, row);
      this.heads(this.seqs.indexOf(seq));
      if (step) {
        count(tallyOf(step), callOf(old), -1);
        count(tallyOf(step), callOf(row), 1);
        refreshStep(step);
      }
      return;
    }
    if (old) this.drop(seq);
    let i = this.seqs.length;
    while (i > 0 && this.seqs[i - 1] > seq) i--; // from the end: live events land there
    const last = i === this.seqs.length;
    this.seqs.splice(i, 0, seq);
    this.rows.set(seq, row);
    if (flow === "member") {
      const box = this.box(i);
      const next = last ? null : this.within(this.rows.get(this.seqs[i + 1])!, box);
      // The live path: a plumbing row after a fold's last row joins it, in constant time.
      if (row.dataset.plumbing === "1") {
        if (next !== null || !this.joinsLastFold(i, row)) {
          box.insertBefore(row, next);
          this.regroup(i);
        }
      } else {
        box.insertBefore(row, next);
        this.regroup(i - 1);
        this.regroup(i + 1);
      }
      const step = this.stepOf(row);
      if (step) {
        count(tallyOf(step), callOf(row), 1);
        refreshStep(step);
      }
    } else {
      // An owner or a break sits in the stream, right after what holds the row before it.
      const prev = i > 0 ? this.top(this.rows.get(this.seqs[i - 1])!) : null;
      const anchor = (prev ? prev.nextElementSibling : this.el.firstElementChild) as HTMLElement | null;
      let node = row;
      if (flow === "owner") {
        node = el("section", "step");
        node.append(row);
      }
      this.el.insertBefore(node, anchor);
      this.regroup(i - 1); // a plumbing run it lands in splits here
      if (!last) {
        // The members after it were the step before's (or the stream's): now they are its own.
        if (flow === "owner") this.rehome(i + 1, this.members(node), null);
        else this.rehome(i + 1, this.el, node.nextElementSibling as HTMLElement | null);
        this.regroup(i + 1);
        this.settle(node.classList.contains("step") ? node : undefined);
      }
    }
    this.heads(i);
    while (this.seqs.length > this.cap) {
      const s = this.seqs[0];
      const gone = this.rows.get(s)!;
      if (gone.dataset.callId) this.calls.delete(gone.dataset.callId);
      if (gone.dataset.pendingCallId) {
        const list = this.pending.get(gone.dataset.pendingCallId);
        if (list) {
          const next = list.filter((d) => d.seq !== s);
          if (next.length) this.pending.set(gone.dataset.pendingCallId, next);
          else this.pending.delete(gone.dataset.pendingCallId);
        }
      }
      this.clips.forget(s);
      this.drop(s);
    }
  }
}

// TailIn is what the live tail reads: the room's latest activity (RoomState.latest), whether an
// agent is present, the pulse (liveness.ts), the clock, and the seq of the transcript's last
// visible row (lastVisibleSeq), read only while a call runs.
export interface TailIn { latest?: Latest; running: boolean; pulse: Pulse; now: number; lastSeq?: () => number | undefined }

// lastVisibleSeq is the seq of the row a reader sees last in the transcript: a row inside a folded
// step or under [hidden] does not count, and a part of a row (a decision inside a call's row)
// counts as its row.
export function lastVisibleSeq(chat: HTMLElement): number | undefined {
  const rows = chat.querySelectorAll<HTMLElement>("[data-seq]");
  for (let i = rows.length - 1; i >= 0; i--) {
    if (!shownIn(chat, rows[i])) continue;
    let row = rows[i];
    for (let up = row.parentElement; up && up !== chat; up = up.parentElement) if (up.dataset.seq) row = up;
    return Number(row.dataset.seq);
  }
  return undefined;
}

// rowsAfter counts the rows a reader would see past seq in the transcript, each row once: a part of
// a row (a decision inside a call's row) is its row, a hidden or folded one does not count. The
// Follow chip's "N new below" (follow.ts). A row is new when its own seq is past seq.
export function rowsAfter(chat: HTMLElement, seq: number): number {
  const seen = new Set<HTMLElement>();
  for (const r of chat.querySelectorAll<HTMLElement>("[data-seq]")) {
    if (Number(r.dataset.seq) <= seq || !shownIn(chat, r)) continue;
    let row = r;
    for (let up = r.parentElement; up && up !== chat; up = up.parentElement) if (up.dataset.seq) row = up;
    if (Number(row.dataset.seq) > seq) seen.add(row); // a result landing in an older call's row is not a new row
  }
  return seen.size;
}

// shownIn says whether r shows inside root: no [hidden] ancestor, and no folded details it sits in
// below the summary.
function shownIn(root: HTMLElement, r: HTMLElement): boolean {
  let child: HTMLElement = r;
  for (let up = r.parentElement; up && up !== root; child = up, up = up.parentElement) {
    if (r.hidden || up.hidden) return false;
    if (up instanceof HTMLDetailsElement && !up.open && child.tagName !== "SUMMARY") return false;
  }
  return !r.hidden;
}

// liveTail is the transcript's last line while an agent runs: "implementer · running <call> · 12 s"
// beside the spinner, replaced as events arrive, emptied when the run stops. A quiet run's line says
// "quiet for N min" and stands still; the spinner turns only while the pulse is on (app.css). It is
// aria-hidden: the Now band's button and the status twin already say what runs, and a line that
// changed on every event would read the shell aloud. It steps aside while the running call's own
// row, spinner and all, is the transcript's last visible row: it would say the same line twice.
export function liveTail(): { el: HTMLElement; update(i: TailIn): void } {
  const root = el("div", "live-tail");
  root.setAttribute("aria-hidden", "true");
  let key = "";
  let age: HTMLElement | undefined;
  return {
    el: root,
    update(i) {
      const beat = i.pulse.on ? "on" : "off";
      if (root.dataset.pulse !== beat) root.dataset.pulse = beat;
      const l = i.latest;
      if (!i.running || !l) {
        root.hidden = false;
        if (key) root.replaceChildren();
        key = "";
        return;
      }
      const call = l.status === "message" ? l.call : l;
      const who = (call ?? l).by || "the agent";
      const quiet = i.pulse.quietMs !== undefined;
      const runs = !quiet && call?.status === "running";
      const at = Math.max(Date.parse(l.ts) || 0, Date.parse(call?.ts ?? "") || 0);
      // Under a second, no age: "0 s" says nothing a reader can use (a step's line has none either).
      const since = quiet ? `quiet for ${span(i.pulse.quietMs!)}` : i.now - at < 1000 ? "" : span(i.now - at);
      const twin = runs && i.lastSeq?.() === call!.seq;
      if (root.hidden !== twin) root.hidden = twin;
      const k = JSON.stringify([who, quiet, runs, runs ? call!.seq : 0, runs ? call!.text : ""]);
      if (k !== key) {
        // The separator lives in the age, so a line with no age ends on its words.
        age = el("span", "live-tail-age", since && ` · ${since}`);
        const glyph = el("span", "live-tail-icon");
        glyph.append(icon(quiet ? "circle" : "spinner"));
        const body: Node[] = [glyph, el("span", "live-tail-who", who)];
        if (runs) body.push(document.createTextNode(" · running "), Object.assign(el("code", "live-tail-call", call!.text), { title: call!.text }));
        else if (!quiet) body.push(document.createTextNode(" · working"));
        body.push(age);
        root.replaceChildren(...body);
        key = k;
      } else if (age && age.textContent !== (since && ` · ${since}`)) age.textContent = since && ` · ${since}`;
    },
  };
}
