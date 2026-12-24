// SPDX-License-Identifier: Apache-2.0

import MarkdownIt, { type Token } from "markdown-it";
import type { RoomEvent } from "./conn";
import { approvalCard } from "./controls";
import { absoluteTime } from "./format";

// T10: room text is untrusted. It is parsed once, HTML off, and its tokens become DOM
// nodes whose text is set as text: no HTML string is built from it, so nothing is
// unescaped twice, and markup SP3's sanitiser defused (&lt;, !\[, ]\:) stays text.
const md = new MarkdownIt({ html: false, linkify: true });

// The elements a token may open; any other opens a span.
const blocks = new Set(["p", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li", "blockquote", "strong", "em",
  "s", "table", "thead", "tbody", "tr", "th", "td"]);

function el(tag: string, cls: string, text?: string): HTMLElement {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
}

// A link leaves only for the web: markdown-it already refuses javascript:, vbscript:,
// file: and data:, and a relative link would stay on the broker's origin.
function web(href: string | null): string | null {
  try {
    const u = new URL(href ?? "");
    return u.protocol === "https:" || u.protocol === "http:" ? u.href : null;
  } catch {
    return null;
  }
}

function open(t: Token): HTMLElement {
  if (t.type === "link_open") {
    const href = web(t.attrGet("href"));
    if (!href) return el("span", "");
    const a = el("a", "") as HTMLAnchorElement;
    a.href = href;
    a.rel = "noopener noreferrer nofollow";
    a.target = "_blank";
    return a;
  }
  const e = el(blocks.has(t.tag) ? t.tag : "span", "");
  // A list with no start attribute starts at 1: Number(null) is 0, so read the attribute only when set.
  const raw = t.attrGet("start");
  const start = raw === null ? NaN : Number(raw);
  if (t.type === "ordered_list_open" && Number.isInteger(start) && start >= 0) (e as HTMLOListElement).start = start;
  return e;
}

function leaf(t: Token, parent: HTMLElement) {
  switch (t.type) {
    case "inline":
      build(t.children ?? [], parent);
      return;
    case "code_inline":
      parent.append(el("code", "", t.content));
      return;
    case "code_block":
    case "fence": {
      const pre = el("pre", "");
      pre.append(el("code", "", t.content));
      parent.append(pre);
      return;
    }
    case "softbreak":
      parent.append("\n");
      return;
    case "hardbreak":
      parent.append(el("br", ""));
      return;
    case "hr":
      parent.append(el("hr", ""));
      return;
    case "image": // never loaded (img-src 'self' would block it anyway): its alt text shows
      parent.append(`[image: ${md.renderer.renderInlineAsText(t.children ?? [], md.options, {})}]`);
      return;
    default: // text, and anything else markdown-it may emit, as text
      if (t.content) parent.append(t.content);
  }
}

function build(tokens: Token[], root: HTMLElement) {
  const stack = [root];
  for (const t of tokens) {
    const top = stack[stack.length - 1];
    if (t.nesting === 1) {
      const e = open(t);
      top.append(e);
      stack.push(e);
    } else if (t.nesting === -1) {
      if (stack.length > 1) stack.pop();
    } else {
      leaf(t, top);
    }
  }
}

const heading = (t: Token) => (t.type === "heading_open" || t.type === "heading_close" ? Number(t.tag.slice(1)) : 0);

// markdown renders untrusted markdown into a fresh element. top, when set, is the level its highest
// heading takes, the others below it in their order: a message's headings stay under the page's.
export function markdown(src: string, top?: number): HTMLElement {
  const body = el("div", "md");
  const tokens = md.parse(src, {});
  if (top) {
    const first = Math.min(...tokens.map(heading).filter(Boolean));
    for (const t of tokens) if (heading(t)) t.tag = `h${Math.min(6, heading(t) - first + top)}`;
  }
  build(tokens, body);
  return body;
}

// A class name from a payload value: letters, digits, _ and - only.
const cls = (v: unknown) => String(v ?? "").replace(/[^A-Za-z0-9_-]/g, "");

// deliveryChip says where a message went (R09): the next run's brief, or the running
// agent it steered. A message for the room only is the norm, and gets none (null).
export function deliveryChip(p: any): HTMLElement | null {
  if (p.delivery === "none" || !p.delivery) return null; // no delivery said: no empty chip
  const to = Array.isArray(p.to) && p.to.length ? ` → ${p.to.join(", ")}` : "";
  const label = p.delivery === "steering" ? `steering${to}` : String(p.delivery ?? "");
  return el("span", `chip chip-delivery dl-${cls(p.delivery)}`, label);
}

// kindChip marks a message whose kind changes what it is (chat v5 §4.4): a human's task_amended
// message is their change to the task, quoted to every later run; only the broker's amend route
// writes one, as the human, so another actor's is not marked. Any other message gets none (null)
// and renders as any other: a kind the page does not know is never dropped.
export function kindChip(ev: RoomEvent): HTMLElement | null {
  return ev.payload?.kind === "task_amended" && ev.actor?.kind === "human" ? el("span", "chip chip-amended", "changed the task") : null;
}

// handoffHead names a handoff's roles and the commit it hands over.
export function handoffHead(p: any): string {
  return `handoff ${p.fromRole ?? "?"} → ${p.toRole ?? "?"}${p.commit ? " @ " + String(p.commit).slice(0, 7) : ""}`;
}

// stateHead names a state change and, for one about a message (delivered,
// undeliverable, interrupted, queued_removed), the message by its seq.
export function stateHead(p: any): string {
  if (p.kind === "queued_removed" && typeof p.replacedBy === "number" && p.replacedBy > 0) {
    return typeof p.ref === "number" && p.ref > 0 ? `queued_edited #${p.ref} → #${p.replacedBy}` : "queued_edited";
  }
  return typeof p.ref === "number" && p.ref > 0 ? `${p.kind} #${p.ref}` : String(p.kind ?? "");
}

export function renderEvent(ev: RoomEvent): HTMLElement {
  const row = el("article", `ev ev-${cls(ev.type)}`);
  row.dataset.seq = String(ev.seq);
  const head = el("header", "ev-head",
    `#${ev.seq} · ${ev.actor.id}${ev.actor.role ? " (" + ev.actor.role + ")" : ""} · ${absoluteTime(ev.ts)} `);
  row.append(head);
  const p = ev.payload ?? {};
  switch (ev.type) {
    case "message":
      {
        const chip = deliveryChip(p);
        if (chip) head.append(chip);
        const kind = kindChip(ev);
        if (kind) head.append(kind);
      }
      if (p.kind === "review_verdict") row.append(el("div", `verdict verdict-${cls(p.verdict)}`, `verdict: ${p.verdict}`));
      row.append(markdown(String(p.text ?? ""), 3));
      break;
    case "tool_call": {
      const d = el("details", "tool");
      d.append(el("summary", "", `${p.tool} ${p.risk ? "· risk " + p.risk : ""}`), el("pre", "", JSON.stringify(p.args, null, 2)));
      row.append(d);
      break;
    }
    case "tool_result": {
      const d = el("details", `tool-result status-${cls(p.status)}`);
      d.append(el("summary", "", `${p.status}${p.truncated ? " · truncated (" + p.bytes + " B)" : ""}`), el("pre", "", String(p.output ?? "")));
      row.append(d);
      break;
    }
    case "approval_requested": // the card, read-only: deciding is the needs-you panel's (§6)
      row.append(approvalCard({ class: String(p.class ?? ""), runId: ev.runId, callId: String(p.callId ?? ""), action: p.action,
        expiresAt: String(p.expiresAt ?? "") }, "div", true));
      break;
    case "approval_decided":
      row.append(el("div", `decision decision-${cls(p.decision)}`, [p.decision, p.reason ?? ""].filter(Boolean).join(" · ")));
      break;
    case "handoff": // the summary is the agent's: untrusted markdown (T10)
      row.append(el("div", "handoff-head", handoffHead(p)), markdown(String(p.summary ?? ""), 3));
      break;
    case "driver":
      row.append(el("div", "change", `${p.from ?? "?"} → ${p.to ?? "?"}${p.reason ? " · " + p.reason : ""}`));
      break;
    case "participant":
      row.append(el("div", "change", [p.principal, p.change, p.role].filter(Boolean).join(" · ")));
      break;
    case "screenshot": // the meta only: the image is the chat's and the gallery's
      row.append(el("div", "state", [`screenshot ${p.n ?? "?"}`, p.width && p.height ? `${p.width}×${p.height}` : "",
        p.vision === false ? "model could not see it" : "", String(p.digest ?? "").slice(0, 12)].filter(Boolean).join(" · ")));
      break;
    case "state_changed":
      row.append(el("div", "state", [stateHead(p), p.phase ?? p.status ?? "", p.reason ?? ""].filter(Boolean).join(" · ")));
      break;
    default:
      row.append(el("pre", "raw", JSON.stringify(p, null, 2)));
  }
  if (ev.redactions?.length) row.append(el("div", "redacted", `redacted: ${ev.redactions.join(", ")}`));
  return row;
}
