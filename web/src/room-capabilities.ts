// SPDX-License-Identifier: Apache-2.0

// Room cloud checks panel: server-filtered one-click diagnostic checks, pending capability
// reviews anchored at #capability-<grantID>, and broker-released findings. Stays hidden when
// nothing is available for this viewer, and aborts/drops stale previews on handoff or identity
// change so no prior viewer's signed preview can linger.

import { keepPlace } from "./keep";
import { statePill, toneOf } from "./badges";
import { capability, type CapabilityAction, type CapabilityActionItem, type CapabilityGrantView, type CapabilityView } from "./api";
import { button, el } from "./controls";
import { timeEl, timeText } from "./format";
import type { CapabilityFinding } from "./summary";

export interface CapabilitiesController {
  refresh(identityKey?: string): Promise<void>;
  setFindings(findings?: CapabilityFinding[], runActive?: boolean): void;
  focus(grantID: string): boolean;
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

function friendlyError(err: unknown): string {
  const code = err instanceof Error ? err.message : String(err);
  switch (code) {
    case "stale_preview": return "This preview expired or changed — refreshed below.";
    case "self_approval_refused": return "A second reviewer must approve your own request.";
    case "kill_switch": return "Paused by the platform kill switch.";
    case "web_only": return "Cloud checks can only be triggered from the web room.";
    case "not_permitted": return "You are not permitted to perform this cloud check.";
    default: return `Could not complete cloud check (${code}).`;
  }
}

export function mountCapabilities(
  host: HTMLElement,
  room: string,
  opts: { get?: typeof fetch; onUpdated?: () => void } = {},
): CapabilitiesController {
  host.classList.add("room-capabilities");
  host.setAttribute("aria-label", "Cloud checks");
  host.hidden = true;

  const heading = el("h2", { className: "cap-title", textContent: "Cloud checks" });
  const notice = el("p", { className: "cap-notice" });
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  const actionList = el("ul", { className: "cap-actions" });
  const grantList = el("ul", { className: "cap-grants" });
  const findingList = el("ul", { className: "cap-findings" });
  host.replaceChildren();

  let view: CapabilityView = { actions: [], grants: [] };
  let findings: CapabilityFinding[] = [];
  let runActive = false;
  let lastIdentity: string | undefined;
  let epoch = 0;
  let inflight: AbortController | undefined;
  let busy = false;
  let disposed = false;

  const abortInflight = () => {
    inflight?.abort();
    inflight = undefined;
  };

  const renderActionItem = (item: CapabilityActionItem): HTMLLIElement => {
    const li = el("li", { className: "cap-card cap-action-card" });
    li.dataset.binding = li.dataset.keep = item.bindingID;
    const head = el("div", { className: "cap-card-head" });
    head.append(
      el("strong", { className: "cap-target", textContent: item.target }),
      el("span", { className: "chip cap-env", textContent: item.environment }),
    );
    if (item.approval === "review") {
      head.append(el("span", { className: "chip", textContent: "Needs review" }));
    } else if (item.approval === "independent_review") {
      head.append(el("span", { className: "chip", textContent: "Needs independent review" }));
    }
    const commit = item.preview?.inputs?.commit;
    if (commit && commit.length >= 7) {
      head.append(el("span", { className: "chip", textContent: `@${commit.slice(0, 7)}` }));
    }
    const summary = el("p", { className: "cap-summary", textContent: item.summary });
    const controls = el("div", { className: "cap-controls" });
    const label = item.actionLabel || `Run ${item.operation}`;
    const btn = button(label, "cap-run", () => {
      if (!item.preview || busy) return;
      void submit(item.preview);
    });
    btn.classList.add("primary");
    const activeRunBlock = runActive && (item.operation === "infra.plan" || item.operation === "integration.test")
      ? "Wait for active coding run to finish"
      : "";
    const disabledReason = item.disabledReason || activeRunBlock;
    if (busy || !item.preview || disabledReason) {
      btn.disabled = true;
    }
    controls.append(btn);
    if (disabledReason) {
      controls.append(el("span", { className: "cap-disabled-reason", textContent: disabledReason }));
    }
    li.append(head, summary, controls);
    return li;
  };

  const renderGrant = (g: CapabilityGrantView): HTMLLIElement => {
    const li = el("li", { className: "cap-card cap-grant-card" });
    li.id = `capability-${g.grantID}`;
    li.dataset.grant = li.dataset.keep = g.grantID;
    li.dataset.state = g.state;

    const head = el("div", { className: "cap-card-head" });
    head.append(
      el("strong", { className: "cap-target", textContent: g.target }),
      el("span", { className: "chip cap-env", textContent: g.environment }),
      statePill(g.state, toneOf(g.state)),
    );

    const desc = el("p", {
      className: "cap-summary",
      textContent: g.state === "pending"
        ? `${g.operation} requested by ${g.requestedBy || "a teammate"} — waiting for review.`
        : `${g.operation} (${g.callsSpent}/${g.maxCalls} calls used${g.latestStatus ? `, latest: ${g.latestStatus}` : ""}).`,
    });

    const controls = el("div", { className: "cap-controls" });
    if (g.canApprove && g.approvePreview) {
      const approveBtn = button("Approve and run", "cap-approve", () => {
        if (busy || !g.approvePreview) return;
        void submit(g.approvePreview);
      });
      approveBtn.classList.add("primary");
      approveBtn.disabled = busy;
      controls.append(approveBtn);
    }
    if (g.canApprove && g.rejectPreview) {
      const rejectBtn = button("Decline", "cap-reject", () => {
        if (busy || !g.rejectPreview) return;
        void submit(g.rejectPreview);
      });
      rejectBtn.disabled = busy;
      controls.append(rejectBtn);
    }
    if (g.canStop) {
      const stopBtn = button("Cancel", "cap-stop", () => {
        if (busy) return;
        void submit({ kind: "stop", room, grantID: g.grantID });
      });
      stopBtn.disabled = busy;
      controls.append(stopBtn);
    }

    const details = el("details", { className: "cap-details" });
    details.append(el("summary", { textContent: "Details" }));
    const meta = el("dl", { className: "cap-meta" });
    const addMeta = (k: string, v: string | Node) => {
      const dd = el("dd");
      dd.append(v);
      meta.append(el("dt", { textContent: k }), dd);
    };
    addMeta("Binding", g.bindingID);
    addMeta("Audience", g.audience);
    addMeta("Scope digest", g.scopeDigest.slice(0, 16));
    addMeta("Expires", timeText(g.expiresAt));
    details.append(meta);

    li.append(head, desc);
    if (controls.childElementCount > 0) li.append(controls);
    li.append(details);
    return li;
  };

  const renderFinding = (f: CapabilityFinding): HTMLLIElement => {
    const li = el("li", { className: "cap-card cap-finding-card" });
    li.dataset.status = f.status;
    const head = el("div", { className: "cap-card-head" });
    head.append(
      el("strong", { className: "cap-target", textContent: f.target }),
      el("span", { className: "chip cap-env", textContent: f.environment }),
      el("span", { className: `chip cap-finding-status st-${f.status}`, textContent: statusLabels[f.status] ?? f.status }),
    );
    if (f.at) {
      const ts = Date.parse(f.at);
      if (!Number.isNaN(ts)) {
        const tm = timeEl(Date.now() - ts, f.at, "ago");
        tm.classList.add("cap-time");
        head.append(tm);
      }
    }
    const body = el("p", { className: "cap-summary", textContent: f.sentence });
    li.append(head, body);
    return li;
  };

  const render = () => {
    const visibleGrants = view.grants.filter((g) => g.state === "pending" || g.latestStatus === "reserved" || g.latestStatus === "unknown");
    const hasAnything = view.actions.length > 0 || visibleGrants.length > 0 || findings.length > 0;
    host.hidden = !hasAnything;
    if (!hasAnything) {
      host.replaceChildren();
      return;
    }
    keepPlace(host, () => {
      actionList.replaceChildren(...view.actions.map(renderActionItem));
      grantList.replaceChildren(...visibleGrants.map(renderGrant));
      findingList.replaceChildren(...[...findings].reverse().map(renderFinding));
    });
    actionList.hidden = view.actions.length === 0;
    grantList.hidden = visibleGrants.length === 0;
    findingList.hidden = findings.length === 0;
    if (!host.contains(heading)) {
      host.replaceChildren(heading, notice, actionList, grantList, findingList);
    }
  };

  const submit = async (act: CapabilityAction): Promise<void> => {
    if (disposed || busy) return;
    busy = true;
    notice.textContent = act.kind === "reject" ? "Declining…" : act.kind === "stop" ? "Cancelling…" : "Running check…";
    render();
    abortInflight();
    const myEpoch = ++epoch;
    const ac = new AbortController();
    inflight = ac;
    try {
      const next = await capability(room, act, { signal: ac.signal, get: opts.get });
      if (disposed || myEpoch !== epoch) return;
      view = next;
      notice.textContent = next.message ?? "";
      busy = false;
      render();
      opts.onUpdated?.();
    } catch (err) {
      if (disposed || myEpoch !== epoch || (err instanceof DOMException && err.name === "AbortError")) return;
      busy = false;
      notice.textContent = friendlyError(err);
      render();
      if (err instanceof Error && err.message === "stale_preview") {
        void refresh(lastIdentity);
      }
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
      busy = false;
      notice.textContent = "";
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
      render();
    } catch (err) {
      if (disposed || myEpoch !== epoch || (err instanceof DOMException && err.name === "AbortError")) return;
      // Silent degrade when capabilities are unavailable or viewer is unauthorized.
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
    const btn = card.querySelector<HTMLElement>("button:not(:disabled)") ?? card;
    if (btn === card) card.tabIndex = -1;
    btn.scrollIntoView?.({ block: "center" });
    btn.focus({ preventScroll: true });
    return true;
  };

  const dispose = () => {
    disposed = true;
    epoch++;
    abortInflight();
  };

  return { refresh, setFindings, focus, dispose };
}
