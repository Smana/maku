// SPDX-License-Identifier: Apache-2.0

// The needs-you panel sits in the room's lead, under the title strip: one card per
// pending approval, command first, decided right there, then the list the needs route answers for
// this room — the same list the CLI and the tools read (CD21) — with the summary's merges, answers
// and holds standing in until the first read lands. This page is still the only place every approval
// class is decided; a `forge.push` approval is also decidable from its Slack card, under the same
// fence. A card leaves when the log decides it (approval_decided), whoever decided, so a decide that
// lost the race (already_decided) leaves no dead button. Every string here may be agent-written: all
// of it enters the DOM as text.

import { usd } from "./format";
import { isHttps, outLink } from "./links";
import { nav, startGitHubApprove, type NeedItem, type NeedsPage } from "./api";
import { decideStatus, deadlineText, expiredAt, expiredText, ruleFor } from "./approval-help";
import { focusRow } from "./chat";
import type { Frame, Snapshot } from "./conn";
import { answers, busy } from "./busy";
import { act, approvalAnchor, approvalCard, button, confirmButton, el, keyed, named, rejection, renderFetchError, type Sender } from "./controls";
import type { RoomState } from "./room-state";
import { lostWords } from "./run-status";
import { inlineCode, needsItems, spendWords, type ProposedPlan, type Summary } from "./summary";

// routeEvery is how often the panel asks the route. refresh runs on every frame the page draws — the
// ticker's one a second, and each event a replay delivers — and one read is a scan of every room the
// caller may read, so a burst of frames costs one read, not one each.
const routeEvery = 5000;

// stallAfter is how long an accepted act may leave its card unchanged before the card says the task
// has not moved: the broker took the act, but nothing it should start has shown up yet.
export const stallAfter = 30_000;
export const stalledText = "Sent, but the task has not moved yet — see the room log.";
export const unansweredText = "No answer from the broker yet: check the room log before retrying.";
export const notSentText = "Not connected: the action was not sent. Retry once the room is live.";
// settledFor is how long an accepted act's confirmation stays once its card has left: the card goes
// because the task moved, and the reader is told what moved it rather than seeing it vanish.
export const settledFor = 60_000;

// What a card says, in place of its buttons, once the broker took its act; n is the item it answered.
export function ackText(action: Record<string, unknown>, n?: NeedItem): string {
  switch (action.kind) {
    case "plan":
      return action.decision === "approve" ? "✓ Approved by you — the implementer starts next."
        : action.decision === "revise" ? "↻ Revision sent — the scoper is re-planning."
        : "✓ Split requested — the scoper splits the plan.";
    case "answer": return "✓ Answer sent — the scoper picks it up next.";
    case "split": return action.decision === "accept" ? "✓ Split accepted — the parts open one at a time." : "✓ Running it whole — the implementer starts next.";
    case "stop":
    case "cancel": return "✓ Drop requested.";
    case "retry": return n?.waitsFor ? (lostPart(n) ? "✓ Requested — the other parts go on." : "✓ Start requested — a run starts next.") : action.deeper ? "↻ Deeper run requested — it starts next." : "↻ Retry requested — a new run starts next.";
    default: return "✓ Sent.";
  }
}

// ActState is one card's act as the broker has answered it so far.
export interface ActState { phase: "sending" | "accepted" | "stalled" | "refused"; text: string }

// applyAct shows an act's state on its card in place, so the card (and the focus) stays: while in
// flight its controls are disabled; once accepted the status replaces them; a refusal says why
// and gives them back.
export function applyAct(li: HTMLElement, st: ActState | undefined): void {
  const bar = li.querySelector<HTMLElement>(".need-act");
  const status = li.querySelector<HTMLElement>(".need-ack");
  if (!bar || !status) return;
  const phase = st?.phase ?? "";
  if (li.dataset.ack === phase && status.dataset.text === (st?.text ?? "")) return;
  const held = bar.contains(document.activeElement);
  li.dataset.ack = phase;
  if (!phase) delete li.dataset.ack;
  for (const c of bar.querySelectorAll<HTMLButtonElement | HTMLInputElement>("button, input")) c.disabled = phase === "sending";
  // The pressed button says it is sending; a refusal gives its own word back.
  const pressed = bar.querySelector<HTMLButtonElement>("button[data-pressed]");
  if (pressed) {
    if (phase === "sending") {
      pressed.dataset.label ??= pressed.textContent ?? "";
      pressed.textContent = "Sending…";
      pressed.setAttribute("aria-busy", "true");
    } else {
      pressed.textContent = pressed.dataset.label ?? pressed.textContent;
      pressed.removeAttribute("aria-busy");
      delete pressed.dataset.label;
      delete pressed.dataset.pressed;
    }
  }
  bar.toggleAttribute("aria-busy", phase === "sending");
  const done = phase === "accepted" || phase === "stalled";
  bar.hidden = done;
  status.dataset.text = st?.text ?? "";
  status.replaceChildren();
  if (st) status.append(el("span", { className: "need-ack-text", textContent: st.text }));
  if (phase === "stalled") status.append(el("span", { className: "need-ack-stalled", textContent: stalledText }));
  if (done && held) { status.tabIndex = -1; status.focus({ preventScroll: true }); }
}

// The five closed inbox types in urgency order (phase G5), matching internal/summary.NeedType.
export const NEED_TYPES = ["question", "plan", "review", "blocked", "failed"] as const;
export type NeedType = (typeof NEED_TYPES)[number];

export function needType(kind: string): NeedType | "" {
  switch (kind) {
    case "question":
    case "mention": return "question";
    case "plan_confirmation":
    case "plan_review": return "plan";
    case "merge":
    case "review": return "review";
    case "hold":
    case "failed_check":
    case "approval":
    case "capability_approval": return "blocked";
    case "recovery": return "failed";
    default: return "";
  }
}

export function needTypeRank(t: string): number {
  const i = NEED_TYPES.indexOf(t as NeedType);
  return i >= 0 ? i : NEED_TYPES.length;
}

// NeedHands are the page's hands a need may take the reader to: the session's driver group or its
// close button, the coordination panel, and the broker's enabled room acts (phase G2). The preview
// has none: a need then names where to go.
export interface NeedHands {
  openSession?(to: "driver" | "close"): void;
  focusCoordination?(): void;
  focusCapability?(grantID: string): void;
  openTeam?(): void;
  retry?(deeper: boolean): void;
  drop?(): void; // stop the task and discard it
  answer?(text: string): void;
  split?(decision: "accept" | "decline"): void;
  plan?(decision: "approve" | "revise" | "split", note?: string): void;
}

// What each kind asks, as the question its buttons answer; the item's own sentence follows it.
const NEED_TITLE: Record<string, string> = {
  plan_confirmation: "Split this task into parts?",
  plan_review: "Is this plan right?",
  question: "Can you answer the scoper?",
  mention: "Can you answer in Team?",
  merge: "Merge the pull request?",
  review: "Review the pull request?",
  failed_check: "Run the failed check again?",
  capability_approval: "Run this cloud check?",
  hold: "Let the task go on?",
};

// lostPart: a split asks about a part of its own, where any other task asks about an issue it waited for.
const lostPart = (n: NeedItem) => n.id === "child_dropped";

// recoveryTitle names only what the card offers: Retry unless the task cap holds (F-4), and Run
// again deeper only when a deeper workflow is offered. A dropped dependency's says what happened.
export function recoveryTitle(n: NeedItem): string {
  if (n.waitsFor) return lostWords(n.waitsFor);
  if (n.retryHeld) return n.deeper?.workflow ? "Run this task again, deeper?" : n.id === "budget-task" ? "Close this room?" : "The task cannot run again";
  return "Run this task again?";
}

// taskLeft is what the task may still spend: its limit less what it spent, the most any new run of it
// can cost. undefined while the broker does not know it (no limit, no price, a figure that may move).
// A task that never ran spent nothing.
export function taskLeft(s: Summary): number | undefined {
  const { usedMicroUSD: used = 0, limitMicroUSD: limit = 0 } = s.status.spend ?? {};
  if ((used <= 0 && s.status.run) || limit <= used || spendWords(s.status) === "spend settling") return undefined;
  return limit - used;
}

const costNotKnown = "Cost not known.";
const leftWords = (left?: number) => (left ? `Up to ${usd(left)}, what this task has left.` : costNotKnown);

// choice is one answer: its control, and under it what pressing it starts and may cost.
function choice(control: Node, line: string): HTMLElement {
  const c = el("div", { className: "need-choice" });
  c.append(control, el("p", { className: "need-starts", textContent: line }));
  return c;
}

const isGitHubUrl = (url?: string) => { try { const u = url ? new URL(url) : null; return !!u && u.protocol === "https:" && u.hostname === "github.com"; } catch { return false; } };
const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
const primary = (b: HTMLButtonElement) => { b.classList.add("primary"); return b; };

// goLink is the action done elsewhere (GitHub): a button-shaped link out.
const goLink = (label: string, url: string): Node => outLink(cap(label), url, "need-go");

// needCard is one item the route lists, as a card that always ends in its one action: the control
// on this page when the room has one (an enabled room act, hand the driver back, close the room,
// the coordination panel), else a link to where it is done, with a line saying where it happens.
// The route ordered the items: this list never reorders them.
// Where the action happens, one line per kind (D3); a merge that wants an approval says whose.
const GITHUB_LINE: Record<string, string> = {
  merge: "Merging happens on GitHub.",
  review: "Reviewing happens on GitHub.",
  question: "Answer it on GitHub.",
  failed_check: "Fix it on GitHub.",
  plan_confirmation: "Confirm it on GitHub.",
  plan_review: "Review the plan on GitHub.",
  recovery: "Retry it on GitHub.",
};
const githubLine = (n: NeedItem) => n.kind === "merge" && n.approve
  ? "Approve the pull request on GitHub: the merge gate reads the approval there."
  : GITHUB_LINE[n.kind] ?? "This happens on GitHub.";

// cardAct returns the broker room act kind this card accepts, or "" when handled elsewhere.
function cardAct(n: NeedItem): string {
  if (n.action?.kind === "decide" && n.action.url?.endsWith("#coordination")) return "";
  if (n.act) return n.act;
  switch (n.kind) {
    case "question": return "answer";
    case "plan_confirmation": return "split";
    case "plan_review": return "plan";
    case "recovery": return "retry";
    default: return "";
  }
}

// planFold is the proposed plan a plan-review card folds under its sentence, so the reader sees what
// Approve approves without leaving the room. Agent-written: every part enters the DOM as text.
export function planFold(p: ProposedPlan): HTMLDetailsElement {
  const d = el("details", { className: "need-plan" });
  d.append(el("summary", { textContent: "The proposed plan" }), el("p", { className: "need-plan-task", textContent: p.task }));
  const list = (heading: string, items: string[] | undefined, ordered = false) => {
    if (!items?.length) return;
    const l = el(ordered ? "ol" : "ul");
    for (const it of items) l.append(el("li", { textContent: it }));
    d.append(el("p", { className: "need-plan-head", textContent: heading }), l);
  };
  list("It assumes", p.assumptions);
  list("Steps", p.steps, true);
  list("Expected files to touch", p.touches);
  list("Acceptance checks", p.acceptance?.map((a) => `${a.check} — ${a.proves}`));
  return d;
}

const validCommit = (s?: string): s is string => !!s && /^[0-9a-f]{40}$/.test(s);

export interface GitHubApproveCtx {
  roomId: string;
  head?: string;
  blocked: boolean;
  get?: typeof fetch;
}

export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => void; roomActs?: ReadonlySet<string>; plan?: ProposedPlan; lookFirst?: string[]; githubApprove?: GitHubApproveCtx; left?: number }): HTMLLIElement {
  const li = el("li", { className: "need" });
  li.dataset.kind = n.kind;
  const type = n.type || needType(n.kind);
  if (type) li.dataset.type = type;
  const title = n.kind === "merge" && n.approve ? "Approve the pull request?" : n.kind === "recovery" ? recoveryTitle(n)
    : NEED_TITLE[n.kind] ?? cap(n.kind.replace(/_/g, " "));
  const what = el("p", { className: "need-what" });
  what.append(...inlineCode(n.what));
  li.append(el("p", { className: "need-title", textContent: title }), what);
  let performed = false; // a button here does what the item's GitHub comment would
  if (n.why) li.append(el("p", { className: "need-why", textContent: n.waitsFor ? `${cap(n.why)}.` : `Why: ${n.why}` }));
  if ((n.kind === "merge" || n.kind === "review") && ctx.lookFirst?.length) {
    const box = el("div", { className: "need-look-first" });
    const list = el("ul");
    for (const line of ctx.lookFirst) {
      const item = el("li");
      item.append(...inlineCode(line));
      list.append(item);
    }
    box.append(el("p", { className: "need-look-first-head", textContent: "Where to look first" }), list);
    li.append(box);
  }
  if (n.kind === "plan_review" && ctx.plan?.task) li.append(planFold(ctx.plan));
  const bar = el("div", { className: "need-act" });
  const status = el("p", { className: "need-ack" });
  status.setAttribute("role", "status");
  status.setAttribute("aria-live", "polite");
  const where = (text: string) => el("span", { className: "need-where", textContent: text });
  const a = n.action;
  const label = a?.label || n.what;
  const actKind = cardAct(n);
  const actEnabled = (k: string) => !ctx.roomActs || ctx.roomActs.has(k);
  const approveHead = n.kind === "merge" && ctx.githubApprove
    ? (validCommit(n.head) ? n.head : validCommit(ctx.githubApprove.head) ? ctx.githubApprove.head : "")
    : "";
  if (n.kind === "mention") {
    bar.append(ctx.hands.openTeam
      ? primary(button("Open Team", "need-team", () => ctx.hands.openTeam!()))
      : where("Open the Team tab to read the mention."));
  } else if (n.kind === "capability_approval") {
    bar.append(ctx.hands.focusCapability
      ? primary(button("Review in room", "need-capability", () => ctx.hands.focusCapability!(n.id)))
      : where("Review this capability request in the room."));
  } else if (a?.kind === "release") {
    // A hold the driver releases: one press here, when the viewer drives; else the Driver group.
    if (/wait for the other run/.test(label)) bar.append(where("Nothing to do here: the task starts when the other run in the room ends."));
    else if (ctx.release) bar.append(choice(primary(button("Hand the driver back to the factory", "need-release", ctx.release)), `The factory starts the task's next run. ${leftWords(ctx.left)}`));
    else if (ctx.hands.openSession) bar.append(primary(button("Open Session › Driver", "need-driver", () => ctx.hands.openSession!("driver"))), where(cap(label) + ", from the Driver group."));
    else bar.append(where(cap(label) + ", under Session › Driver."));
  } else if (a?.kind === "decide" && a.url?.endsWith("#coordination")) {
    const go = cap(label.replace(/ in the parent room$/, ""));
    bar.append(ctx.hands.focusCoordination ? primary(button(go, "need-coordination", () => ctx.hands.focusCoordination!())) : where(`${go}, in the coordination panel.`));
  } else if (actKind === "answer" && ctx.hands.answer && actEnabled("answer")) {
    const input = named(el("input", { type: "text", name: "answer", maxLength: 1024, placeholder: "One-line answer…" }), "Answer the scoper's question");
    const submit = () => {
      const text = input.value.replace(/[\r\n]+/g, " ").trim();
      if (!text) { input.focus(); return; }
      ctx.hands.answer!(text);
    };
    input.onkeydown = (e) => { if (e.key === "Enter") { e.preventDefault(); submit(); } };
    performed = true;
    bar.append(input, choice(primary(button("Answer", "need-answer", submit)), `The scoper starts again with your answer. ${leftWords(ctx.left)}`));
  } else if (actKind === "split" && ctx.hands.split && actEnabled("split")) {
    performed = true;
    bar.append(
      choice(primary(button("Accept the split", "need-split-accept", () => ctx.hands.split!("accept"))), `Each part is its own task, opened one at a time, on your daily budget. ${costNotKnown}`),
      choice(button("Run it whole", "need-split-decline", () => ctx.hands.split!("decline")), `The implementer starts on the whole task. ${leftWords(ctx.left)}`),
    );
  } else if (actKind === "plan" && ctx.hands.plan && actEnabled("plan")) {
    const note = named(el("input", { type: "text", name: "planNote", maxLength: 1024, placeholder: "One-line revision note…" }), "Revision note for the plan");
    const revise = () => {
      const text = note.value.replace(/[\r\n]+/g, " ").trim();
      if (!text) { note.focus(); return; }
      ctx.hands.plan!("revise", text);
    };
    note.onkeydown = (e) => { if (e.key === "Enter") { e.preventDefault(); revise(); } };
    li.dataset.offers = "plan";
    performed = true;
    const revision = el("div", { className: "need-with-field" });
    revision.append(note, button("Revise", "need-plan-revise", revise));
    bar.append(
      choice(primary(button("Approve", "need-plan-approve", () => ctx.hands.plan!("approve"))), `The implementer starts. ${leftWords(ctx.left)}`),
      choice(revision, `The scoper plans again with your note. ${leftWords(ctx.left)}`),
      choice(button("Split", "need-plan-split", () => ctx.hands.plan!("split")), `The scoper splits the plan into parts. ${costNotKnown}`),
    );
  } else if (n.kind === "recovery" && n.waitsFor) {
    // Today's retry and today's stop with discard, named for what they do without the lost issue.
    const start = actEnabled("retry") && ctx.hands.retry, drop = ctx.hands.drop;
    performed = !!(start || drop);
    if (start) bar.append(choice(confirmButton("Start anyway", "need-retry", () => start(false), undefined, { tone: "primary" }),
      lostPart(n) ? `The other parts go on without #${n.waitsFor.issue}.` : `It starts now, without waiting for #${n.waitsFor.issue} or any other issue. ${leftWords(ctx.left)}`));
    const all = 1 + (n.waitsFor.behind ?? 0); // with what waits behind it
    if (drop) bar.append(choice(confirmButton(all > 1 ? `Drop all ${all}` : "Drop this task", "need-drop", drop, undefined, { tone: "destructive" }),
      lostPart(n) ? "It stops with its open parts, and their issues close as not planned. What merged stays merged."
        : all > 1 ? "They stop, and their issues close as not planned." : "It stops, and its issue closes as not planned."));
    if (!performed) bar.append(isGitHubUrl(n.url) ? goLink("Open the issue", n.url!) : where("Only a maintainer starts or drops this task."));
  } else if (n.kind === "recovery") {
    if (n.retryHeld && !n.deeper?.workflow) {
      // The factory takes no retry: the task's cap holds (F-4; the cap is part of its spec), or its
      // reason takes none, and the need's own line says what to do instead.
      const capped = n.id === "budget-task";
      const close = ctx.hands.openSession && button("Close the room…", "need-close", () => ctx.hands.openSession!("close"));
      if (close) bar.append(capped ? primary(close) : close);
      if (capped) bar.append(where("Raise the cap on a new task: a retry here would stop at the same cap."));
      else if (n.url && isGitHubUrl(n.url)) bar.append(outLink("Open on GitHub", n.url));
    } else if (ctx.hands.retry && actEnabled("retry")) {
      performed = true;
      if (!n.retryHeld) bar.append(choice(confirmButton("Retry", "need-retry", () => ctx.hands.retry!(false), undefined, { tone: "primary" }),
        `A new run, same workflow. ${leftWords(ctx.left)}`));
      if (n.deeper?.workflow) {
        const ceil = n.deeper.ceilingMicroUSD ?? 0;
        bar.append(choice(confirmButton("Run again deeper", "need-retry-deeper", () => ctx.hands.retry!(true), undefined, { tone: n.retryHeld ? "primary" : "plain" }),
          `A new run under the ${n.deeper.workflow} workflow. ${ceil > 0 ? `Up to ${usd(ceil)} for the task.` : costNotKnown}`));
      }
      if (ctx.hands.openSession) bar.append(choice(button("Close the room…", "need-close", () => ctx.hands.openSession!("close")), "Nothing runs again."));
    } else if (ctx.roomActs && !ctx.roomActs.has("retry") && isGitHubUrl(n.url)) {
      bar.append(goLink(label, n.url!), where(githubLine(n)));
    } else if (ctx.hands.openSession) {
      bar.append(choice(primary(button("Close the room…", "need-close", () => ctx.hands.openSession!("close"))), "Nothing runs again."));
    } else {
      bar.append(where("Only a maintainer can retry this task."));
    }
  } else if (approveHead && ctx.githubApprove) {
    const ga = ctx.githubApprove;
    const short = approveHead.slice(0, 7);
    const btn = primary(button(`Approve ${short}`, "github-approve", () => {
      if (btn.disabled) return;
      btn.disabled = true;
      status.textContent = "Redirecting to GitHub…";
      void startGitHubApprove(ga.roomId, approveHead, "web", ga.get).then(
        ({ authorizeURL }) => { nav.go(authorizeURL); },
        (err: unknown) => {
          btn.disabled = false;
          status.textContent = err instanceof Error ? err.message : String(err);
        },
      );
    }));
    btn.dataset.head = approveHead;
    if (ga.blocked) {
      btn.disabled = true;
      btn.title = "Wait for the current run to finish before approving.";
    }
    bar.append(btn);
    const url = a?.url || n.url;
    if (url) bar.append(goLink("Open PR", url));
    if (ga.blocked) bar.append(where("Wait for the current run to finish before approving."));
  } else {
    const url = a?.url || n.url;
    bar.append(url ? goLink(label, url) : where(cap(label)));
    if (url && isHttps(url)) bar.append(where(githubLine(n)));
  }
  // Which button an act came from, for its label while it waits: the last pressed, or the field's own.
  const press = (b: Element | null | undefined) => {
    bar.querySelector("[data-pressed]")?.removeAttribute("data-pressed");
    b?.setAttribute("data-pressed", "");
  };
  bar.addEventListener("click", (e) => press((e.target as Element).closest("button")), true);
  bar.addEventListener("keydown", (e) => {
    const field = (e.target as Element).closest("input");
    if (e.key === "Enter" && field) press(field.name === "planNote" ? bar.querySelector('[data-act="need-plan-revise"]') : bar.querySelector("button.primary"));
  }, true);
  li.append(bar, status);
  // The comment that does the same on GitHub is one way of two: folded where a button here does it.
  if (performed && n.what.includes("`/factory")) {
    const fold = el("details", { className: "need-github" });
    const p = el("p");
    p.append(...what.childNodes);
    what.remove();
    if (isGitHubUrl(n.url)) p.append(". ", outLink("Open the issue", n.url!));
    fold.append(el("summary", { textContent: "Do it from GitHub" }), p);
    li.append(fold);
  }
  return li;
}

// unreadLine is the one line for the rooms whose state could not be read (Review Focus 1). They
// contribute no item, and the route names only rooms the caller may read: a refusal never reveals
// another room's existence.
function unreadLine(rooms: string[]): string {
  return rooms.length === 1
    ? `Room ${rooms[0]}: its state could not be read, so it lists nothing here.`
    : `Rooms ${rooms.join(", ")}: their state could not be read, so they list nothing here.`;
}

// mountNeeds renders the panel into root. you reads the viewer as the latest state frame
// has it; chat finds a call's row for the card's link; opts.needs reads the route's list for this
// room, and no reader leaves the summary's items as the list (the preview, which has no broker).
export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, you: () => Snapshot["you"] | undefined,
  chat: { rowFor(callId: string): HTMLElement | undefined; reveal?(): void }, fourEyes: () => boolean | undefined = () => undefined,
  opts: { needs?: () => Promise<NeedsPage>; hands?: NeedHands; roomActs?: string[] | (() => Promise<string[]>);
    roomId?: string; get?: typeof fetch; githubApprove?: boolean | (() => Promise<boolean>) } = {}):
  { refresh(force?: boolean): Promise<void>; onAck(f: Frame): void; setSummary(s: Summary): void; count(): number; approvalCounts(): { total: number; mine: number }; focusFirst(): void;
    offers(act: string): boolean } {
  root.classList.add("needs");
  root.setAttribute("aria-labelledby", "needs-title");
  const approvals = el("ul", { className: "approvals" });
  const other = el("ul", { className: "needs-other" });
  const title = el("h2", { id: "needs-title", textContent: "Needs you" });
  root.replaceChildren(title, approvals, other);
  root.hidden = true; // until something needs showing: never an empty heading
  const rows = keyed(approvals);
  // Approvers and owners decide (policy Decide); a sealed room answers every act sealed;
  // with four-eyes, whoever prompted the turn waits for another. The card says which, and
  // the broker still checks four-eyes and who decided first.
  type Approval = ReturnType<RoomState["approvals"]>[number];
  const standing = (a: Approval, withDeadline = true) =>
    decideStatus({ you: you(), sealed: state.sealed, fourEyes: fourEyes(), prompters: a.prompters, expiresAt: withDeadline ? a.expiresAt : undefined });
  // An approval past its deadline is closed by the broker within ~30 s (approval_decided{expired});
  // by the browser's clock the card stops offering a decision at the deadline, in place.
  const expire = (li: HTMLElement, hhmm: string) => {
    li.dataset.state = "expired";
    const status = li.querySelector<HTMLElement>(".approval-status");
    if (status) { status.textContent = expiredText(hhmm); status.dataset.can = "false"; }
    const dl = li.querySelector<HTMLElement>(".approval-deadline");
    if (dl) dl.textContent = "Expired";
    const bar = li.querySelector(".approval-decide");
    // The focus would fall to the body with the button it sat on: it stays on the card.
    const held = !!bar?.contains(document.activeElement);
    bar?.remove();
    if (held) { li.tabIndex = -1; li.focus({ preventScroll: true }); }
  };
  let others = 0;
  // The list under the cards: the route's items once a read answered (listed), the summary's until
  // then (summarised), and two lines — why a read failed, and the rooms the route could not read.
  let unread: string[] = [];
  let stale = "";
  let reading: Promise<void> | undefined; // one read at a time
  let readAgain = false; // a forced refresh arrived while a read was already in flight
  let readAt = 0; // when the last read started, for routeEvery
  // Enabled broker room acts (human.roomActs from GET /api/roomctl): when omitted, only retry is
  // enabled by default for backwards compatibility with standalone callers; an explicit array or
  // loader sets the exact allowed set.
  let enabledActs = new Set<string>(Array.isArray(opts.roomActs) ? opts.roomActs : opts.roomActs ? [] : ["retry"]);
  if (typeof opts.roomActs === "function") {
    void opts.roomActs().then((acts) => { enabledActs = new Set(acts); render(); }).catch(() => {});
  }
  let githubApproveEnabled = opts.githubApprove === true;
  if (typeof opts.githubApprove === "function") {
    void opts.githubApprove().then((on) => { githubApproveEnabled = on; render(); }).catch(() => {});
  }
  let prHead: string | undefined;
  let prApprovable: boolean | undefined;
  // Each card's act, by its act kind (one card per kind in a room), with the item it answered: a
  // card whose item changes or leaves has moved, and its state goes with it.
  const acts = new Map<string, ActState & { seq: number; sig: string; ok: string; timer?: ReturnType<typeof setTimeout> }>();
  const itemFor = (kind: string) => (listedItems ?? summarisedItems).find((n) => cardAct(n) === kind);
  const track = (kind: string, action: Record<string, unknown>) => {
    const cur = acts.get(kind);
    if (cur && cur.phase !== "refused") return; // one act at a time; a sent one is not repeated
    clearTimeout(cur?.timer);
    const seq = act(conn, state, action);
    const sig = JSON.stringify(itemFor(kind) ?? null);
    const entry = { phase: (seq ? "sending" : "refused") as ActState["phase"], text: seq ? "Sending…" : notSentText, seq, sig, ok: ackText(action, itemFor(kind)),
      timer: undefined as ReturnType<typeof setTimeout> | undefined };
    acts.set(kind, entry);
    if (seq) entry.timer = setTimeout(() => wait(kind, entry), stallAfter);
    render();
  };
  // wait runs stallAfter after a send or an accept: an act still unanswered is given back, and one
  // accepted whose card has not changed says so.
  const wait = (kind: string, entry: ActState & { seq: number }) => {
    if (acts.get(kind) !== entry) return;
    if (entry.phase === "sending") Object.assign(entry, { phase: "refused", text: unansweredText });
    else if (entry.phase === "accepted") entry.phase = "stalled";
    render();
  };
  // A hold's one press: the driver hands the token back to the factory, as Session › Driver's give does.
  const ctx = () => {
    const viewer = you();
    const canAct = !state.sealed && (viewer?.role === "owner" || viewer?.role === "collaborator");
    const retry = opts.hands?.retry ?? (canAct && enabledActs.has("retry")
      ? (deeper: boolean) => { track("retry", deeper ? { kind: "retry", deeper: true } : { kind: "retry" }); }
      : undefined);
    // Who may stop the task may drop it: the owner, and a collaborator where the stop act is on (mountStop).
    const stops = enabledActs.has("stop");
    const drop = opts.hands?.drop ?? (canAct && (stops || viewer?.role === "owner")
      ? () => { track("retry", { kind: stops ? "stop" : "cancel", discard: true }); }
      : undefined);
    const answer = opts.hands?.answer ?? (canAct && enabledActs.has("answer")
      ? (text: string) => { track("answer", { kind: "answer", text }); }
      : undefined);
    const split = opts.hands?.split ?? (canAct && enabledActs.has("split")
      ? (decision: "accept" | "decline") => { track("split", { kind: "split", decision }); }
      : undefined);
    const plan = opts.hands?.plan ?? (canAct && enabledActs.has("plan")
      ? (decision: "approve" | "revise" | "split", note?: string) => { track("plan", note ? { kind: "plan", decision, note } : { kind: "plan", decision }); }
      : undefined);
    const githubApprove: GitHubApproveCtx | undefined = githubApproveEnabled && opts.roomId
      ? { roomId: opts.roomId, head: prHead, blocked: state.running() || prApprovable === false, get: opts.get }
      : undefined;
    return {
      hands: { ...(opts.hands ?? {}), retry, drop, answer, split, plan },
      release: viewer?.driver ? () => { act(conn, state, { kind: "driver_give", to: "system:factory" }); } : undefined,
      roomActs: enabledActs,
      plan: proposedPlan,
      lookFirst,
      githubApprove,
      left,
    };
  };
  // The confirmations of accepted acts whose card left, each until its time (settledFor).
  let settled: { text: string; until: number }[] = [];
  let listedItems: NeedItem[] | undefined;
  let proposedPlan: ProposedPlan | undefined;
  let lookFirst: string[] | undefined;
  let left: number | undefined; // what the task may still spend
  let summarisedItems: NeedItem[] = [];
  const cards = new Map<string, HTMLLIElement>();

  const decided = answers(stallAfter);
  const card = (a: Approval, st: { can: boolean; text: string }) => {
    const li = approvalCard(a, "li");
    li.id = approvalAnchor(a.approvalId);
    const command = li.querySelector<HTMLElement>(".approval-command")!;
    command.id = `${li.id}-command`;
    // What it wants, why it stopped, what each answer does, by when, who may: fixed prose
    // per class. The agent's own command and raw action sit folded under "details".
    const rule = ruleFor(a.class);
    const intent = el("p", { className: "approval-intent", id: `${li.id}-intent`, textContent: rule.intent });
    const why = el("p", { className: "approval-why", textContent: `Why it stopped: ${rule.why}` });
    const outcomes = el("div", { className: "approval-outcomes" });
    outcomes.append(el("p", { textContent: `If you approve: ${rule.approve}` }), el("p", { textContent: `If you deny: ${rule.deny}` }));
    const deadline = el("p", { className: "approval-deadline", textContent: deadlineText(a.expiresAt) });
    deadline.dataset.expires = a.expiresAt;
    const late = expiredAt(a.expiresAt);
    const status = el("p", { className: "approval-status", textContent: st.text });
    status.dataset.can = String(st.can);
    status.setAttribute("role", "status");
    const details = el("details", { className: "approval-details" });
    // What each answer does folds too: the card leads with what, why, by when and who may.
    details.append(el("summary", { textContent: "Details" }), outcomes, ...Array.from(li.children));
    li.replaceChildren(intent, why, deadline, status, details);
    // A same-page link to the call's row, shown while the chat holds that row; refresh
    // names it by the row's seq, which also tells two cards' links apart.
    const link = el("a", { className: "approval-call", href: "#" });
    link.dataset.callId = a.callId;
    link.onclick = (e) => {
      e.preventDefault();
      chat.reveal?.();
      const row = chat.rowFor(a.callId);
      if (row) focusRow(row); // the row, and any fold around it, opened and focused
    };
    details.before(link);
    if (late) { expire(li, late); return li; }
    if (!st.can) return li;
    const reason = named(el("input", { name: "decisionReason", maxLength: 1024, placeholder: "reason (optional)" }), "reason for the decision (optional)");
    const send = (b: () => HTMLButtonElement, decision: string) => () => {
      const action: Record<string, unknown> = { kind: "decide", approvalId: a.approvalId, decision };
      if (reason.value.trim()) action.reason = reason.value.trim();
      const seq = act(conn, state, action);
      const pressed = b();
      if (!seq) { status.textContent = notSentText; return; }
      const other = pressed === approve ? deny : approve;
      other.disabled = reason.disabled = true;
      // An accepted decision takes the card away once the room records it; anything else is said here.
      void busy(pressed, decision === "approved" ? "Approving…" : "Denying…", () => decided.wait(seq)).then((f) => {
        other.disabled = reason.disabled = false;
        if (li.dataset.state === "expired") return;
        status.textContent = f?.rejected ? rejection(f.rejected, "decide")
          : f ? (decision === "approved" ? "✓ Approved by you." : "✓ Denied by you.") : unansweredText;
        if (f && !f.rejected) bar.remove();
      });
    };
    const approve = button("Approve", "approve", send(() => approve, "approved"));
    approve.classList.add("primary");
    const deny = button("Deny", "deny", send(() => deny, "denied"));
    // Each button names what it decides: "approve" alone repeats on every card.
    for (const e of [reason, approve, deny]) e.setAttribute("aria-describedby", command.id);
    const bar = el("div", { className: "approval-decide" });
    bar.append(reason, approve, deny);
    details.before(bar);
    return li;
  };

  // render draws what the panel holds now: the cards, then the list and its two lines. It never reads
  // the route: a frame that draws cannot wait, and a replay draws hundreds of them.
  const render = () => {
    const pending = state.approvals();
    // The signature leaves the deadline out: a card turns expired in place, not rebuilt.
    rows(pending.map((a) => ({ key: a.approvalId, sig: standing(a, false).text, build: () => card(a, standing(a)) })));
    // The deadline counts down without a rebuild, which would drop a reason being typed.
    for (const d of approvals.querySelectorAll<HTMLElement>("p.approval-deadline")) {
      const li = d.closest<HTMLElement>("li.approval");
      const late = expiredAt(d.dataset.expires);
      if (late && li) { if (li.dataset.state !== "expired") expire(li, late); continue; }
      const text = deadlineText(d.dataset.expires ?? "");
      if (d.textContent !== text) d.textContent = text;
    }
    // A call's row comes and goes (it leaves at the chat's cap): the link follows it
    // without a rebuild, which would drop a reason being typed.
    for (const l of approvals.querySelectorAll<HTMLAnchorElement>("a.approval-call")) {
      const row = chat.rowFor(l.dataset.callId ?? "");
      l.hidden = !row;
      const text = row ? `see the call #${row.dataset.seq ?? "?"}` : "see the call";
      if (l.textContent !== text) l.textContent = text;
    }
    // The list the route answered, the summary's until then; and under it, one line each for a read
    // that failed and for a room the route could not read. A failure is itself something to show: the
    // line is the panel's, and it is never suppressed, so an unreadable list cannot pass for a quiet
    // one. The heading stays the count's — with nothing to count it reads "Waiting for an approver",
    // never "Needs you" over a single warning.
    // A card is rebuilt only when its item or the viewer's hands change: a frame a second would
    // otherwise drop the keyboard focus on its button.
    const c = ctx();
    const actSig = [...enabledActs].sort().join(",");
    const items = (listedItems ?? summarisedItems).map((n) => {
      const key = JSON.stringify([n, !!c.release, !!c.hands.answer, !!c.hands.split, !!c.hands.plan, !!c.hands.retry, !!c.hands.openTeam, actSig, c.left ?? 0,
        n.kind === "plan_review" ? c.plan ?? null : null,
        n.kind === "merge" || n.kind === "review" ? c.lookFirst ?? null : null,
        n.kind === "merge" ? [!!c.githubApprove, c.githubApprove?.head ?? "", !!c.githubApprove?.blocked] : null]);
      let li = cards.get(key);
      if (!li) cards.set(key, li = needCard(n, c));
      return li;
    });
    for (const k of [...cards.keys()]) if (!items.includes(cards.get(k)!)) cards.delete(k);
    // An act's card that changed or left has moved: its state goes. The rest show theirs in place.
    for (const [kind, st] of acts) {
      if (JSON.stringify(itemFor(kind) ?? null) !== st.sig) {
        clearTimeout(st.timer);
        acts.delete(kind);
        if (st.phase === "accepted" || st.phase === "stalled") settled.push({ text: st.ok, until: Date.now() + settledFor });
      }
    }
    settled = settled.filter((s) => s.until > Date.now());
    (listedItems ?? summarisedItems).forEach((n, i) => {
      const k = cardAct(n);
      if (k) applyAct(items[i], acts.get(k));
    });
    const note = (cls: string, text: string) => {
      const kept = other.querySelector<HTMLLIElement>(`:scope > li.${cls}`);
      return kept?.textContent === text ? kept : el("li", { className: cls, textContent: text });
    };
    const notes: HTMLLIElement[] = [];
    if (stale) {
      const kept = other.querySelector<HTMLLIElement>(":scope > li.needs-stale");
      const li = kept?.dataset.said === stale ? kept : el("li", { className: "needs-stale" });
      if (li !== kept) {
        li.dataset.said = stale;
        li.append(renderFetchError(stale, () => void read()));
      }
      notes.push(li);
    }
    if (unread.length) notes.push(note("needs-unread", unreadLine(unread)));
    for (const s of settled) notes.push(note("needs-settled", s.text));
    const next = [...items, ...notes];
    if (next.length !== other.children.length || next.some((e, i) => other.children[i] !== e)) other.replaceChildren(...next);
    others = items.length;
    const show = items.length + pending.length + unread.length + settled.length + (stale ? 1 : 0) > 0;
    // A viewer who decides nothing here and has no merge, answer or hold reads the cards as
    // someone else's turn; when every card left is expired, no one is awaited any more.
    const lapsed = pending.length > 0 && pending.every((a) => expiredAt(a.expiresAt));
    const onlySettled = settled.length > 0 && !items.length && !pending.length && !unread.length && !stale;
    const heading = panel.count() > 0 ? "Needs you" : lapsed ? "Expired: no one decided" : onlySettled ? "Sent" : "Waiting for an approver";
    if (title.textContent !== heading) title.textContent = heading;
    root.hidden = !show;
  };

  // read asks the route for this room's list and renders the answer: the items become the list, and a
  // failure leaves the list it could not refresh in place with its one line, never a blank panel.
  const read = (): Promise<void> => {
    if (!opts.needs) return Promise.resolve();
    readAt = Date.now();
    const p = opts.needs()
      .then((page) => {
        // Deciding is the cards': the route lists an approval for every door, and a second one here
        // would not know four-eyes or the policy.
        listedItems = (page.items ?? []).filter((n) => n.kind !== "approval");
        unread = page.unread ?? [];
        stale = "";
      })
      .catch((e: unknown) => {
        stale = e instanceof Error ? e.message : String(e);
      })
      .finally(() => {
        reading = undefined;
        render();
      });
    reading = p;
    return p;
  };

  const panel = {
    // refresh draws the panel and, on its cadence (or immediately when force is true), reads the
    // route beside it: the page calls it on every frame, and the one read it starts is the promise
    // a caller can wait on.
    refresh(force = false): Promise<void> {
      render();
      if (reading) {
        if (!force) return reading;
        readAgain = true;
        return reading.then(() => (readAgain ? (readAgain = false, read()) : reading ?? Promise.resolve()));
      }
      if (!force && Date.now() - readAt < routeEvery) return Promise.resolve();
      return read();
    },
    // onAck answers a card's act: accepted, its status replaces the buttons (and the stall clock
    // restarts); refused, the reason shows and the buttons come back.
    onAck(f: Frame): void {
      decided.onAck(f);
      for (const [kind, st] of acts) {
        if (!f.clientSeq || st.seq !== f.clientSeq || st.phase !== "sending") continue;
        clearTimeout(st.timer);
        if (f.rejected) Object.assign(st, { phase: "refused", text: rejection(f.rejected) });
        else {
          Object.assign(st, { phase: "accepted", text: st.ok });
          st.timer = setTimeout(() => wait(kind, st), stallAfter);
        }
      }
      render();
    },
    setSummary(s: Summary): void {
      summarisedItems = needsItems(s);
      proposedPlan = s.status.proposedPlan;
      lookFirst = s.status.pr?.lookFirst;
      left = taskLeft(s);
      prHead = s.status.pr?.head;
      prApprovable = s.status.pr?.approvable;
      render();
    },
    // offers is whether a card here holds act's controls (the plan's Approve, Revise and Split), so
    // the strip's Next line need not repeat them as commands.
    offers(act: string): boolean {
      return !root.hidden && [...other.querySelectorAll<HTMLElement>(":scope > li.need")].some((li) => li.dataset.offers === act);
    },
    // count is what needs this viewer: the approvals it may decide, then merges, answers and holds.
    count(): number { return panel.approvalCounts().mine + others; },
    // approvalCounts: the pending approvals, and those this viewer may decide.
    approvalCounts(): { total: number; mine: number } {
      if (state.sealed) return { total: 0, mine: 0 };
      const all = state.approvals().filter((a) => !expiredAt(a.expiresAt));
      return { total: all.length, mine: all.filter((a) => standing(a).can).length };
    },
    // focusFirst takes the reader, and the keyboard focus, to the first card still open to a
    // decision (the status line's link names a live one), else the first card.
    focusFirst(): void {
      const li = approvals.querySelector<HTMLElement>('li.approval:not([data-state="expired"])') ?? approvals.querySelector<HTMLElement>("li.approval");
      if (!li) return;
      li.tabIndex = -1;
      li.scrollIntoView?.({ block: "start" });
      li.focus({ preventScroll: true });
    },
  };
  return panel;
}
