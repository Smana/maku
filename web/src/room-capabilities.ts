// SPDX-License-Identifier: Apache-2.0

// The room's cloud checks: one row per check (operation, target, environment) with its latest
// result, its button and the requests that wait on it, under one line that stays closed while
// nothing needs a look. The broker decides who may run, approve or stop; this only arranges what it
// sends. Each request is anchored at #capability-<grantID>. A change of viewer or driver drops every
// signed preview at once, and a late answer to the one before never renders.

import { capability, CapabilityError, SignInRequired, type CapabilityAction, type CapabilityActionItem, type CapabilityGrantView, type CapabilityView } from "./api";
import { button, el } from "./controls";
import { statePill, type StateTone } from "./badges";
import { absoluteTime, clockTime, plural, timeEl, timeText } from "./format";
import { keepPlace } from "./keep";
import { personName } from "./person";
import { reasonText } from "./reasons";
import { renderFetchError } from "./states";
import type { CapabilityFinding } from "./summary";

export interface CapabilitiesController {
  refresh(identityKey?: string): Promise<void>;
  setFindings(findings?: CapabilityFinding[], runActive?: boolean): void;
  focus(grantID: string): boolean;
  tick(now: number): void; // the waits: "Expires in 12 min"
  dispose(): void;
}

const statusLabels: Record<string, string> = {
  normal: "Normal",
  above_threshold: "Above threshold",
  no_data: "No data",
  errors_detected: "Errors detected",
  no_changes: "No changes",
  changes_planned: "Changes planned",
  error: "Error",
  passed: "Passed",
  failed: "Failed",
  errored: "Errored",
};
const QUIET = new Set(["normal", "passed", "no_changes", "no_data"]);
const TONES: Record<string, StateTone> = { normal: "ok", passed: "ok", no_changes: "ok", no_data: "muted",
  above_threshold: "warn", errors_detected: "warn", changes_planned: "warn" };
const toneOf = (status: string): StateTone => (Object.hasOwn(TONES, status) ? TONES[status] : "bad");

// What the panel says of a refusal: its own words where they are more exact than the shared ones.

const refusals: Record<string, string> = {
  stale_preview: "This check changed since the page read it. Look at it again, then retry.",
  self_approval_refused: "A second reviewer must approve your own request.",
  kill_switch: "Paused by the platform kill switch.",
  web_only: "Cloud checks can only be triggered from the web room.",
  not_permitted: "You are not permitted to perform this cloud check.",
  capability_conflict: "Somebody else acted on this check first.",
  capabilities_unavailable: "Cloud checks are unavailable right now. Retry in a moment.",
};

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

function refusal(err: unknown): string {
  if (err instanceof SignInRequired) return "The check did not run: you are signed out.";
  if (!(err instanceof CapabilityError)) return "The connection dropped before the answer: look at the result before you retry.";
  return Object.hasOwn(refusals, err.message) ? refusals[err.message] : `The check did not run. ${sentence(reasonText(err.message)).replace(/\.?$/, ".")}`;
}

// checkName is what a check looks at, from its button's words: "Check application logs" and
// "Request application logs check" are both "Application logs".
function checkName(label: string | undefined, operation: string): string {
  const words = (label ?? "").replace(/^(?:Run|Check|Investigate|Request)\s+/i, "").replace(/\s+check$/i, "").trim();
  return sentence(words || operation.replace(/[._]/g, " "));
}

// clock is the hour of today's results, the date with it for an older one.
function clock(iso: string): string {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return "";
  return d.toDateString() === new Date().toDateString() ? clockTime(iso) : absoluteTime(iso);
}

function expiry(iso: string, now: number): string {
  const ms = Date.parse(iso) - now;
  if (isNaN(ms)) return "";
  if (ms <= 0) return "Expired";
  const min = Math.floor(ms / 60_000);
  if (min < 1) return "Expires in under a minute";
  return min < 120 ? `Expires in ${min} min` : `Expires in ${Math.floor(min / 60)} h`;
}

// One check: everything the page holds about an operation on a target in an environment.
interface Row {
  key: string;
  name: string;
  target: string;
  environment: string;
  actions: CapabilityActionItem[];
  grants: CapabilityGrantView[];
  findings: CapabilityFinding[]; // newest first
}

const waitsForMe = (g: CapabilityGrantView) => g.state === "pending" && !!g.canApprove && !!g.approvePreview;
const waits = (g: CapabilityGrantView) => g.state === "pending";
const runs = (g: CapabilityGrantView) => !waits(g) && (g.latestStatus === "reserved" || g.latestStatus === "unknown");
const abnormal = (r: Row) => r.findings.length > 0 && !QUIET.has(r.findings[0].status);
const rank = (r: Row) => (r.grants.some(waitsForMe) ? 0 : r.grants.some(runs) ? 1 : abnormal(r) ? 2 : 3);

export function mountCapabilities(
  host: HTMLElement,
  room: string,
  opts: { get?: typeof fetch; onUpdated?: () => void; name?: (sub: string) => string } = {},
): CapabilitiesController {
  host.classList.add("room-capabilities");
  host.setAttribute("aria-label", "Cloud checks");
  host.hidden = true;

  const fold = el("details", { className: "cap-panel" });
  const line = el("summary");
  const list = el("ul", { className: "cap-rows" });
  fold.append(line, list);
  // One live region for the page's life: a line made with its words already in it is often not read.
  const voice = el("p", { className: "cap-live sr-only" });
  voice.setAttribute("role", "status");
  const name = opts.name ?? ((sub: string) => personName({ principal: `human:${sub}` }));

  let view: CapabilityView = { actions: [], grants: [] };
  let findings: CapabilityFinding[] = [];
  let runActive = false;
  let lastIdentity: string | undefined;
  let epoch = 0;
  let inflight: AbortController | undefined;
  let busy = false;
  let disposed = false;
  let unread: HTMLElement | undefined; // the failed read's line, one element so it is read out once
  let note: { row: string; text: string; refused: boolean } | undefined; // what the last press came to
  let chosen: boolean | undefined; // the reader's own open or closed; none: the rows decide
  let asked = ""; // the rows that opened it by themselves

  line.addEventListener("click", () => { chosen = !fold.open; });

  const abortInflight = () => {
    inflight?.abort();
    inflight = undefined;
  };

  const rows = (): Row[] => {
    const byKey = new Map<string, Row>();
    const at = (c: { operation: string; target: string; environment: string; actionLabel?: string }): Row => {
      const key = JSON.stringify([c.operation, c.target, c.environment]);
      let row = byKey.get(key);
      if (!row) byKey.set(key, row = { key, name: checkName(c.actionLabel, c.operation), target: c.target, environment: c.environment, actions: [], grants: [], findings: [] });
      return row;
    };
    for (const a of view.actions) at(a).actions.push(a);
    for (const g of view.grants) if (waits(g) || runs(g)) at(g).grants.push(g);
    for (const f of findings) at(f).findings.unshift(f);
    return [...byKey.values()].sort((a, b) => rank(a) - rank(b)); // stable: the broker's order within a rank
  };

  // act is a row's button. While a press is answered every button stays where it is, so focus does.
  const act = (row: Row, label: string, kind: string, run: () => void): HTMLButtonElement => {
    // A button no longer on the page holds a preview made for somebody else, or already answered.
    const b = button(label, kind, () => { if (!busy && host.contains(b)) run(); });
    b.setAttribute("aria-label", `${label}: ${row.name}, ${row.environment}`);
    if (busy) b.setAttribute("aria-disabled", "true");
    return b;
  };

  const block = (className: string, text: Node[], controls: HTMLElement[]): HTMLElement => {
    const box = el("div", { className: `cap-block ${className}` });
    const words = el("div", { className: "cap-text" });
    words.append(...text);
    box.append(words);
    if (controls.length) {
      const bar = el("div", { className: "cap-controls" });
      bar.append(...controls);
      box.append(bar);
    }
    return box;
  };

  const renderAction = (row: Row, item: CapabilityActionItem): HTMLElement => {
    const review = item.approval === "review" || item.approval === "independent_review";
    const run = act(row, review ? "Request a check" : row.findings.length ? "Check again" : item.actionLabel || `Run ${row.name.toLowerCase()}`,
      "cap-run", () => { if (item.preview) void submit(row, item.preview); });
    const why = item.disabledReason || (runActive && (item.operation === "infra.plan" || item.operation === "integration.test")
      ? "Wait for active coding run to finish" : "");
    run.disabled = !item.preview || !!why;
    const text: Node[] = [];
    if (!row.findings.length && item.summary) text.push(el("p", { className: "cap-summary", textContent: item.summary }));
    const commit = item.preview?.inputs?.commit;
    const facts = [row.target, commit && commit.length >= 7 ? `at ${commit.slice(0, 7)}` : ""].filter(Boolean).join(" · ");
    text.push(el("p", { className: "cap-sub", textContent: facts }));
    if (review) {
      text.push(el("p", { className: "cap-sub", textContent: item.approval === "review"
        ? "A reviewer other than you has to approve it." : "A reviewer who cannot run it themselves has to approve it." }));
    }
    if (why) text.push(el("p", { className: "cap-sub cap-disabled-reason", textContent: why }));
    const box = block("cap-action-card", text, [run]);
    box.dataset.binding = box.dataset.keep = item.bindingID;
    return box;
  };

  const renderGrant = (row: Row, g: CapabilityGrantView): HTMLElement => {
    const who = sentence(g.requestedBy ? name(g.requestedBy) : "a teammate");
    const said = waits(g) ? `${who} asked to run this on ${g.target}.${waitsForMe(g) ? "" : " A reviewer has to approve it."}`
      : g.latestStatus === "unknown" ? `Finding out how the check on ${g.target} ended.` : `Running on ${g.target}.`;
    const text: Node[] = [el("p", { className: "cap-summary", textContent: said })];
    if (waits(g)) {
      const left = el("p", { className: "cap-sub cap-expires", textContent: expiry(g.expiresAt, Date.now()) });
      left.dataset.expires = g.expiresAt;
      text.push(left);
    }
    const controls: HTMLElement[] = [];
    const { approvePreview, rejectPreview } = g;
    if (g.canApprove && approvePreview) {
      const yes = act(row, "Approve and run", "cap-approve", () => void submit(row, approvePreview));
      yes.classList.add("primary");
      controls.push(yes);
    }
    const decline = g.canApprove && rejectPreview;
    if (decline) controls.push(act(row, "Decline", "cap-reject", () => void submit(row, rejectPreview)));
    if (g.canStop && !decline) controls.push(act(row, "Stop this check", "cap-stop", () => void submit(row, { kind: "stop", room, grantID: g.grantID })));

    const details = el("details", { className: "cap-details" });
    const meta = el("dl", { className: "cap-meta" });
    const fact = (k: string, v: string | Node) => {
      const dd = el("dd");
      dd.append(v);
      meta.append(el("dt", { textContent: k }), dd);
    };
    fact("Binding", g.bindingID);
    fact("Audience", g.audience);
    fact("Scope digest", g.scopeDigest.slice(0, 16));
    fact("Calls used", `${g.callsSpent} of ${g.maxCalls}`);
    fact("Expires", timeText(g.expiresAt));
    details.append(el("summary", { textContent: "Details" }), meta);
    text.push(details);

    const box = block("cap-grant-card", text, controls);
    box.id = `capability-${g.grantID}`;
    box.dataset.grant = box.dataset.keep = g.grantID;
    box.dataset.state = g.state;
    return box;
  };

  const renderFinding = (tag: "p" | "li", f: CapabilityFinding): HTMLElement => {
    const p = el(tag, { className: "cap-finding-card" });
    p.dataset.status = f.status;
    const about = `${f.target}: `;
    const pill = statePill(Object.hasOwn(statusLabels, f.status) ? statusLabels[f.status] : f.status, toneOf(f.status));
    pill.classList.add("cap-finding-status");
    p.append(pill, " ",
      el("span", { className: "cap-summary", textContent: f.sentence.startsWith(about) ? f.sentence.slice(about.length) : f.sentence }),
    );
    const when = clock(f.at);
    if (when) {
      const time = timeEl(Date.now() - Date.parse(f.at), f.at, "ago");
      time.classList.add("cap-time");
      time.textContent = when; // the panel is drawn again only on news: "2 min ago" would go stale
      p.append(" · ", time);
    }
    return p;
  };

  const renderRow = (row: Row): HTMLLIElement => {
    const li = el("li", { className: "cap-row" });
    li.dataset.row = li.dataset.keep = row.key;
    const head = el("p", { className: "cap-head" });
    head.append(el("strong", { className: "cap-name", textContent: row.name }), " ", el("span", { className: "chip cap-env", textContent: row.environment }));
    li.append(head, ...row.grants.map((g) => renderGrant(row, g)));
    if (row.findings.length) {
      const latest = renderFinding("p", row.findings[0]);
      latest.classList.add("cap-latest");
      li.append(latest);
    }
    li.append(...row.actions.map((a) => renderAction(row, a)));
    if (!row.actions.length && !row.grants.length) li.append(el("p", { className: "cap-sub", textContent: row.target }));
    if (row.findings.length > 1) {
      const earlier = el("details", { className: "cap-earlier" });
      const past = el("ol");
      past.append(...row.findings.slice(1).map((f) => renderFinding("li", f)));
      earlier.append(el("summary", { textContent: plural(row.findings.length - 1, "earlier result") }), past);
      li.append(earlier);
    }
    if (note?.row === row.key) li.append(noteLine());
    return li;
  };

  const noteLine = () => {
    const p = el("p", { className: "cap-notice", textContent: note!.text });
    p.toggleAttribute("data-refused", note!.refused);
    return p;
  };

  const words = (all: Row[]): string => {
    const n = (count: number, one: string, many = one) => (count ? `${count} ${count === 1 ? one : many}` : "");
    const mine = all.filter((r) => r.grants.some(waitsForMe)).length;
    const parts = [
      n(mine, "waits for you", "wait for you"),
      n(all.filter((r) => r.grants.some(waits) && !r.grants.some(waitsForMe)).length, "waits for a reviewer", "wait for a reviewer"),
      n(all.filter((r) => r.grants.some(runs)).length, "running"),
      n(all.filter(abnormal).length, "abnormal"),
    ].filter(Boolean);
    const last = findings.length ? clock(findings[findings.length - 1].at) : "";
    if (!parts.length) parts.push(plural(all.length, "check"), findings.length ? "nothing abnormal" : "not run yet");
    const empty = n(all.filter((r) => r.findings[0]?.status === "no_data").length, "with no data");
    if (empty) parts.push(empty);
    return ` · ${parts.join(", ")}${last ? ` · last ${last}` : ""}`;
  };

  const render = () => {
    const all = rows();
    host.hidden = !all.length && !note && !unread;
    if (host.hidden) {
      host.replaceChildren();
      return;
    }
    const on = list.contains(document.activeElement) ? document.activeElement as HTMLElement : undefined;
    const stoodRow = on?.closest<HTMLElement>("[data-row]")?.dataset.row;

    line.replaceChildren(el("strong", { textContent: "Cloud checks" }), all.length ? words(all) : "");
    const want = all.filter((r) => rank(r) < 3).map((r) => `${rank(r)}${r.key}`).join();
    if (want && want !== asked) chosen = undefined; // something new to see: the reader closed it on less
    asked = want;
    fold.open = chosen ?? want !== "";
    const orphan = note && !all.some((r) => r.key === note!.row) ? [noteLine()] : []; // its row went with the answer
    const parts = [voice, ...(all.length ? [fold] : []), ...orphan, ...(unread ? [unread] : [])];
    if (parts.length !== host.childNodes.length || parts.some((p, i) => host.childNodes[i] !== p)) host.replaceChildren(...parts);
    keepPlace(list, () => list.replaceChildren(...all.map(renderRow)));
    // The control the reader stood on went with the answer: its row's name, else the panel's line.
    if (on && !host.contains(document.activeElement)) {
      const row = [...list.querySelectorAll<HTMLElement>("[data-row]")].find((e) => e.dataset.row === stoodRow)?.querySelector<HTMLElement>(".cap-name");
      if (row) row.tabIndex = -1;
      (row ?? line).focus({ preventScroll: true });
    }
  };

  const tell = (row: string, text: string, refused = false) => {
    note = text ? { row, text, refused } : undefined;
    voice.textContent = text;
  };

  const submit = async (row: Row, action: CapabilityAction): Promise<void> => {
    if (disposed || busy) return;
    busy = true;
    chosen = true; // the answer comes in this row: the panel does not close on it
    tell(row.key, action.kind === "reject" ? "Declining…" : action.kind === "stop" ? "Stopping the check…" : action.kind === "approve" ? "Approved. Running the check…"
      : row.actions.some((a) => a.preview === action && a.approval !== "preauthorized") ? "Asking for the check…" : "Running the check…");
    render();
    abortInflight();
    const myEpoch = ++epoch;
    const ac = new AbortController();
    inflight = ac;
    try {
      const next = await capability(room, action, { signal: ac.signal, get: opts.get });
      if (disposed || myEpoch !== epoch) return;
      view = next;
      unread = undefined;
      busy = false;
      tell(row.key, next.message ?? "");
      render();
      opts.onUpdated?.();
    } catch (err) {
      if (disposed || myEpoch !== epoch || (err instanceof DOMException && err.name === "AbortError")) return;
      busy = false;
      tell(row.key, refusal(err), true);
      render();
      if (err instanceof CapabilityError && err.message === "stale_preview") void refresh(lastIdentity);
    } finally {
      if (inflight === ac) inflight = undefined;
    }
  };

  const refresh = async (identityKey?: string): Promise<void> => {
    if (disposed) return;
    const identityChanged = identityKey !== undefined && lastIdentity !== undefined && identityKey !== lastIdentity;
    if (identityKey !== undefined) lastIdentity = identityKey;
    if (identityChanged) {
      // Drop any prior viewer/driver's pre-signed previews immediately.
      abortInflight();
      epoch++;
      busy = false;
      tell("", "");
      view = { actions: [], grants: [] };
      render();
    }
    if (busy) return;
    abortInflight();
    const myEpoch = ++epoch;
    const ac = new AbortController();
    inflight = ac;
    try {
      const next = await capability(room, { kind: "list", room }, { signal: ac.signal, get: opts.get });
      if (disposed || myEpoch !== epoch) return;
      view = next;
      unread = undefined;
      render();
    } catch (err) {
      if (disposed || myEpoch !== epoch || (err instanceof DOMException && err.name === "AbortError")) return;
      if (err instanceof CapabilityError && err.status < 500) {
        // Refused: nothing is shown, so no target is revealed.
        view = { actions: [], grants: [] };
        unread = undefined;
      } else {
        unread ??= renderFetchError("Could not read this room's cloud checks.", () => { void refresh(lastIdentity); });
      }
      render();
    } finally {
      if (inflight === ac) inflight = undefined;
    }
  };

  const setFindings = (next?: CapabilityFinding[], active?: boolean) => {
    if (disposed) return;
    findings = Array.isArray(next) ? next : [];
    if (active !== undefined) runActive = active;
    render();
  };

  const focus = (grantID: string): boolean => {
    const card = host.querySelector<HTMLElement>(`#capability-${CSS.escape(grantID)}`);
    if (!card) return false;
    fold.open = chosen = true;
    const btn = card.querySelector<HTMLElement>("button:not(:disabled)") ?? card;
    if (btn === card) card.tabIndex = -1;
    btn.scrollIntoView?.({ block: "center" });
    btn.focus({ preventScroll: true });
    return true;
  };

  const tick = (now: number) => {
    for (const p of list.querySelectorAll<HTMLElement>("[data-expires]")) {
      const text = expiry(p.dataset.expires!, now);
      if (p.textContent !== text) p.textContent = text;
    }
  };

  const dispose = () => {
    disposed = true;
    epoch++;
    abortInflight();
  };

  return { refresh, setFindings, focus, tick, dispose };
}
