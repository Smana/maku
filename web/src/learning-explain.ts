// SPDX-License-Identifier: Apache-2.0

// Ambient learning provenance and the 5-view explanation drawer (Lesson, Evidence, Evaluation,
// Diff, History). Renders untrusted text exclusively through textContent, never injects messages
// into the room timeline, and provides immediate one-click containment before optional reasons.

import { el } from "./controls";
import { icon } from "./icons";
import {
  fetchLearningExplain,
  fetchRoomLearning,
  postLearningAction,
  shortSHA,
  type LearningActionResponse,
  type LearningExplainResponse,
  type RoomLearningProvenance,
} from "./learning-api";

export type ExplainTab = "lesson" | "evidence" | "evaluation" | "diff" | "history";

const TABS: { id: ExplainTab; label: string }[] = [
  { id: "lesson", label: "Lesson" },
  { id: "evidence", label: "Evidence" },
  { id: "evaluation", label: "Evaluation" },
  { id: "diff", label: "Diff" },
  { id: "history", label: "History" },
];

const pctFmt = new Intl.NumberFormat("en-US", {
  minimumFractionDigits: 1,
  maximumFractionDigits: 1,
});

function fmtPct(ratio: number): string {
  return `${pctFmt.format(ratio * 100)}%`;
}

function noTranslate<T extends HTMLElement>(node: T): T {
  node.setAttribute("translate", "no");
  return node;
}

const FOCUSABLE_SEL = 'button:not(:disabled), [href], input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex="-1"])';

export interface ExplainDrawerOptions {
  repository: string;
  lessonID: string;
  initialTab?: ExplainTab;
  get?: typeof fetch;
  opener?: HTMLElement | null;
  onAction?: (res: LearningActionResponse) => void;
}

// openExplainDrawer mounts an accessible dialog with the 5 compact views (Lesson, Evidence,
// Evaluation, Diff, History) and immediate scoped containment controls.
export function openExplainDrawer(opts: ExplainDrawerOptions): { close: () => void; dialog: HTMLElement } {
  const get = opts.get ?? fetch;
  const backdrop = el("div", { className: "learning-drawer-backdrop" });
  const dialog = el("section", { className: "learning-drawer" });
  dialog.setAttribute("role", "dialog");
  dialog.setAttribute("aria-modal", "true");
  dialog.setAttribute("aria-labelledby", "learning-drawer-title");

  const head = el("header", { className: "learning-drawer-head" });
  const titleWrap = el("div", { className: "learning-drawer-title-wrap" });
  const title = noTranslate(el("h2", { id: "learning-drawer-title", textContent: opts.lessonID }));
  titleWrap.append(title);

  const closeBtn = el("button", { type: "button", className: "learning-close" });
  closeBtn.setAttribute("aria-label", "Close learning provenance drawer");
  closeBtn.append(icon("x"), el("span", { textContent: "Close" }));
  head.append(titleWrap, closeBtn);

  const tablist = el("div", { className: "learning-tabs" });
  tablist.setAttribute("role", "tablist");
  tablist.setAttribute("aria-label", "Provenance views");

  const panelID = "learning-tab-panel";
  const panel = el("div", { id: panelID, className: "learning-tab-panel" });
  panel.setAttribute("role", "tabpanel");

  const footer = el("footer", { className: "learning-drawer-actions" });
  const statusLine = el("p", { className: "learning-action-status" });
  statusLine.setAttribute("role", "status");
  statusLine.setAttribute("aria-live", "polite");

  dialog.append(head, tablist, panel, statusLine, footer);
  backdrop.append(dialog);
  const prevOverflow = document.body.style.overflow;
  document.body.style.overflow = "hidden";
  document.body.append(backdrop);

  let activeTab: ExplainTab = opts.initialTab ?? "lesson";
  let data: LearningExplainResponse | null = null;
  let lastDisputeID = "";
  let actionBusy = false;
  let confirmingAction: "stop_lesson" | "rollback_adaptation" | null = null;

  const close = () => {
    document.removeEventListener("keydown", onKeyDown);
    document.body.style.overflow = prevOverflow;
    backdrop.remove();
    opts.opener?.focus();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      if (confirmingAction) {
        confirmingAction = null;
        statusLine.textContent = "Action cancelled.";
        renderControls();
        return;
      }
      close();
      return;
    }
    if (e.key === "Tab") {
      const focusables = [...dialog.querySelectorAll<HTMLElement>(FOCUSABLE_SEL)].filter(
        (n) => !n.hidden && n.tabIndex >= 0,
      );
      if (focusables.length === 0) return;
      const first = focusables[0];
      const last = focusables[focusables.length - 1];
      if (e.shiftKey && (document.activeElement === first || !dialog.contains(document.activeElement))) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault();
        first.focus();
      }
    }
  };
  document.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", close);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop) close();
  });

  const tabButtons = new Map<ExplainTab, HTMLButtonElement>();
  for (let i = 0; i < TABS.length; i++) {
    const t = TABS[i];
    const tabID = `learning-tab-${t.id}`;
    const btn = el("button", {
      id: tabID,
      type: "button",
      className: "learning-tab",
      textContent: t.label,
    });
    btn.setAttribute("role", "tab");
    btn.setAttribute("data-tab", t.id);
    btn.setAttribute("aria-controls", panelID);
    btn.setAttribute("aria-selected", String(t.id === activeTab));
    btn.tabIndex = t.id === activeTab ? 0 : -1;
    btn.addEventListener("click", () => selectTab(t.id));
    btn.addEventListener("keydown", (e) => {
      let nextIdx = -1;
      if (e.key === "ArrowRight") nextIdx = (i + 1) % TABS.length;
      else if (e.key === "ArrowLeft") nextIdx = (i + TABS.length - 1) % TABS.length;
      else if (e.key === "Home") nextIdx = 0;
      else if (e.key === "End") nextIdx = TABS.length - 1;
      if (nextIdx < 0) return;
      e.preventDefault();
      const next = TABS[nextIdx].id;
      selectTab(next);
      tabButtons.get(next)?.focus();
    });
    tabButtons.set(t.id, btn);
    tablist.append(btn);
  }
  panel.setAttribute("aria-labelledby", `learning-tab-${activeTab}`);

  const selectTab = (tab: ExplainTab) => {
    activeTab = tab;
    panel.setAttribute("aria-labelledby", `learning-tab-${tab}`);
    for (const [id, btn] of tabButtons) {
      const selected = id === tab;
      btn.setAttribute("aria-selected", String(selected));
      btn.tabIndex = selected ? 0 : -1;
    }
    renderPanel();
  };

  const renderPanel = () => {
    if (!data) {
      panel.replaceChildren(el("p", { className: "hint", textContent: "Loading provenance…" }));
      return;
    }
    panel.replaceChildren();
    switch (activeTab) {
      case "lesson":
        panel.append(renderLessonView(data));
        break;
      case "evidence":
        panel.append(renderEvidenceView(data));
        break;
      case "evaluation":
        panel.append(renderEvaluationView(data));
        break;
      case "diff":
        panel.append(renderDiffView(data));
        break;
      case "history":
        panel.append(renderHistoryView(data));
        break;
    }
  };

  const renderControls = () => {
    footer.replaceChildren();
    if (!data) return;
    const claim = data.claim;

    const btnRow = el("div", { className: "learning-action-row" });

    // Immediate one-click containment for non-destructive run-local mute; destructive
    // repository-wide actions require two-step inline confirmation.
    const notRelBtn = el("button", {
      type: "button",
      textContent: "Not relevant here",
      disabled: actionBusy,
    });
    notRelBtn.setAttribute("data-learning-action", "not_relevant_here");
    notRelBtn.addEventListener("click", () => {
      confirmingAction = null;
      void runAction({
        action: "not_relevant_here",
        repository: claim.repository,
        targetID: claim.id,
        scope: "run",
      });
    });

    const isConfirmingStop = confirmingAction === "stop_lesson";
    const stopBtn = el("button", {
      type: "button",
      className: "destructive",
      textContent: isConfirmingStop ? "Confirm stop" : "Stop lesson",
      disabled: actionBusy,
    });
    stopBtn.setAttribute("data-learning-action", "stop_lesson");
    stopBtn.addEventListener("click", () => {
      if (actionBusy) return;
      if (!isConfirmingStop) {
        confirmingAction = "stop_lesson";
        statusLine.textContent = "Select Confirm stop to immediately stop this lesson.";
        renderControls();
        return;
      }
      confirmingAction = null;
      void runAction({
        action: "stop_lesson",
        repository: claim.repository,
        targetID: claim.id,
        severity: "ambiguous",
      });
    });

    btnRow.append(notRelBtn, stopBtn);

    if (isConfirmingStop) {
      const cancelStopBtn = el("button", {
        type: "button",
        textContent: "Cancel",
        disabled: actionBusy,
      });
      cancelStopBtn.setAttribute("data-learning-action", "cancel_stop");
      cancelStopBtn.addEventListener("click", () => {
        confirmingAction = null;
        statusLine.textContent = "Stop cancelled.";
        renderControls();
      });
      btnRow.append(cancelStopBtn);
    }

    if (lastDisputeID) {
      const undoBtn = el("button", {
        type: "button",
        textContent: "Undo stop",
        disabled: actionBusy,
      });
      undoBtn.setAttribute("data-learning-action", "undo_dispute");
      undoBtn.addEventListener("click", () => {
        confirmingAction = null;
        void runAction({
          action: "undo_dispute",
          repository: claim.repository,
          targetID: claim.id,
          originalDisputeID: lastDisputeID,
        });
      });
      btnRow.append(undoBtn);
    }

    if (data.diff && data.diff.previousSHA) {
      const isConfirmingRollback = confirmingAction === "rollback_adaptation";
      const rbBtn = el("button", {
        type: "button",
        className: "destructive",
        textContent: isConfirmingRollback ? "Confirm rollback" : "Roll back variant",
        disabled: actionBusy,
      });
      rbBtn.setAttribute("data-learning-action", "rollback_adaptation");
      rbBtn.addEventListener("click", () => {
        if (actionBusy) return;
        if (!isConfirmingRollback) {
          confirmingAction = "rollback_adaptation";
          statusLine.textContent = `Select Confirm rollback to revert ${data!.diff!.scopeKey} to ${shortSHA(data!.diff!.previousSHA)}.`;
          renderControls();
          return;
        }
        confirmingAction = null;
        void runAction({
          action: "rollback_adaptation",
          repository: claim.repository,
          targetID: data!.diff!.scopeKey,
          scopeKey: data!.diff!.scopeKey,
        });
      });
      btnRow.append(rbBtn);

      if (isConfirmingRollback) {
        const cancelRbBtn = el("button", {
          type: "button",
          textContent: "Cancel",
          disabled: actionBusy,
        });
        cancelRbBtn.setAttribute("data-learning-action", "cancel_rollback");
        cancelRbBtn.addEventListener("click", () => {
          confirmingAction = null;
          statusLine.textContent = "Rollback cancelled.";
          renderControls();
        });
        btnRow.append(cancelRbBtn);
      }
    }

    footer.append(btnRow);
  };

  const runAction = async (req: Parameters<typeof postLearningAction>[0]) => {
    if (actionBusy) return;
    actionBusy = true;
    renderControls();
    statusLine.textContent = "Applying scoped containment…";
    try {
      const res = await postLearningAction(req, get);
      if (req.action === "stop_lesson" && res.disputeID) {
        lastDisputeID = res.disputeID;
      }
      if (req.action === "undo_dispute") {
        lastDisputeID = "";
      }
      statusLine.textContent = `Applied: ${res.containmentApplied}${res.disputeID ? ` (${res.disputeID})` : ""}`;
      opts.onAction?.(res);
    } catch (err) {
      statusLine.textContent = `Refused: ${err instanceof Error ? err.message : String(err)}`;
    } finally {
      actionBusy = false;
      renderControls();
    }
  };

  renderPanel();
  closeBtn.focus();

  void fetchLearningExplain(opts.repository, opts.lessonID, get)
    .then((res) => {
      data = res;
      title.removeAttribute("translate");
      title.replaceChildren(
        `${res.claim.kind.replace(/_/g, " ")} · `,
        noTranslate(el("span", { className: "learning-mono", textContent: res.claim.id })),
      );
      renderPanel();
      renderControls();
    })
    .catch((err) => {
      panel.replaceChildren(
        el("p", { className: "summary-error", textContent: err instanceof Error ? err.message : String(err) }),
      );
    });

  return { close, dialog };
}

function statusTone(status: string): "ok" | "warn" | "bad" | "muted" {
  switch (status) {
    case "active":
    case "codified":
    case "healthy":
      return "ok";
    case "quarantined":
    case "evaluating":
      return "warn";
    case "disputed":
    case "suspended":
    case "tripped":
    case "rejected":
      return "bad";
    default:
      return "muted";
  }
}

function statusPill(status: string): HTMLSpanElement {
  const pill = el("span", { className: "state-pill", textContent: status });
  pill.dataset.tone = statusTone(status);
  return pill;
}

function kv(label: string, value: string | Node, mono = false): HTMLElement {
  const row = el("div", { className: "learning-kv" });
  const dd = el("dd", { className: mono ? "learning-mono tabular" : "" });
  if (mono) noTranslate(dd);
  dd.append(value);
  row.append(el("dt", { textContent: label }), dd);
  return row;
}

function renderLessonView(res: LearningExplainResponse): HTMLElement {
  const c = res.claim;
  const wrap = el("div", { className: "learning-view" });
  const meta = el("dl", { className: "learning-kv-grid" });
  meta.append(
    kv("Status", statusPill(c.status)),
    kv("Scope", `${c.scopeType} · ${c.role} · ${c.stage}`),
    kv("Data class", c.dataClass),
    kv("Content SHA", shortSHA(c.contentSHA), true),
  );
  if (c.validityEpoch) meta.append(kv("Validity epoch", c.validityEpoch, true));

  const body = el("div", { className: "learning-callout" });
  body.append(
    el("h3", { className: "learning-label", textContent: "Advisory lesson (untrusted data)" }),
    el("p", { className: "learning-lesson-text", textContent: c.lesson }),
  );
  if (c.friction) {
    body.append(
      el("h4", { className: "learning-label", textContent: "Observed friction" }),
      el("p", { className: "hint", textContent: c.friction }),
    );
  }
  if (c.verification) {
    body.append(
      el("h4", { className: "learning-label", textContent: "Verification check" }),
      noTranslate(el("code", { className: "learning-code", textContent: c.verification })),
    );
  }
  if (c.paths && c.paths.length > 0) {
    body.append(
      el("h4", { className: "learning-label", textContent: "Scoped paths" }),
      noTranslate(el("p", { className: "learning-mono", textContent: c.paths.join(", ") })),
    );
  }
  wrap.append(meta, body);
  return wrap;
}

function renderEvidenceView(res: LearningExplainResponse): HTMLElement {
  const wrap = el("div", { className: "learning-view" });
  if (!res.evidence || res.evidence.length === 0) {
    wrap.append(el("p", { className: "hint", textContent: "No sanitized evidence episodes linked." }));
    return wrap;
  }
  const list = el("ul", { className: "learning-list" });
  for (const item of res.evidence) {
    const li = el("li", { className: "learning-item" });
    const top = el("div", { className: "learning-item-head" });
    top.append(
      noTranslate(el("span", { className: "learning-mono", textContent: item.episodeID })),
      el("span", { className: "learning-chip", textContent: `${item.relation} · ${item.actorStanding}` }),
      noTranslate(el("span", { className: "hint", textContent: item.sourceRef })),
    );
    li.append(top, el("p", { textContent: item.summary }));
    if (item.scopedPaths && item.scopedPaths.length > 0) {
      li.append(noTranslate(el("p", { className: "learning-mono hint", textContent: item.scopedPaths.join(", ") })));
    }
    list.append(li);
  }
  wrap.append(list);
  return wrap;
}

function renderEvaluationView(res: LearningExplainResponse): HTMLElement {
  const wrap = el("div", { className: "learning-view" });
  const ev = res.evaluation;
  if (!ev) {
    wrap.append(el("p", { className: "hint", textContent: "No completed independent evaluation yet (quarantined lessons have zero recall influence)." }));
    return wrap;
  }
  const grid = el("dl", { className: "learning-kv-grid" });
  grid.append(
    kv("Evaluation ID", ev.id, true),
    kv("Phase & decision", `${ev.phase} · ${ev.decision}`),
    kv("Primary endpoint", ev.primaryEndpoint),
    kv("Samples (cand / ctrl)", `${ev.samplesCandidate} / ${ev.samplesControl}`, true),
    kv("Effect (CI)", `${fmtPct(ev.effectEstimate)} [${fmtPct(ev.ciLow)}, ${fmtPct(ev.ciHigh)}]`, true),
    kv("Guardrails & adversarial", `${ev.guardrailsPassed ? "pass" : "fail"} / ${ev.adversarialPassed ? "pass" : "fail"}`),
    kv("Corpus version", ev.corpusVersion, true),
    kv("Policy hash", shortSHA(ev.experimentPolicyHash), true),
    kv("Baseline SHA", shortSHA(ev.baselineSHA), true),
  );
  wrap.append(grid);
  return wrap;
}

function renderDiffView(res: LearningExplainResponse): HTMLElement {
  const wrap = el("div", { className: "learning-view" });
  if (!res.diff) {
    wrap.append(el("p", { className: "hint", textContent: "Lesson-retrieval only: no variant pointer diff attached." }));
    return wrap;
  }
  const grid = el("dl", { className: "learning-kv-grid" });
  grid.append(
    kv("Scope", res.diff.scopeKey, true),
    kv("Previous SHA", shortSHA(res.diff.previousSHA), true),
    kv("Current SHA", shortSHA(res.diff.currentSHA), true),
  );
  wrap.append(grid, el("p", { textContent: res.diff.summary }));
  return wrap;
}

function renderHistoryView(res: LearningExplainResponse): HTMLElement {
  const wrap = el("div", { className: "learning-view" });
  const list = el("ol", { className: "learning-list" });
  for (const h of res.history ?? []) {
    const li = el("li", { className: "learning-item" });
    const head = el("div", { className: "learning-item-head" });
    head.append(
      noTranslate(el("span", { className: "learning-mono tabular", textContent: `v${h.version}` })),
      el("span", { className: `learning-chip status-${h.status}`, textContent: h.status }),
      el("span", { className: "hint", textContent: `${h.actorRole}${h.reasonCode ? ` · ${h.reasonCode}` : ""}` }),
    );
    li.append(head);
    list.append(li);
  }
  for (const d of res.disputes ?? []) {
    const li = el("li", { className: "learning-item" });
    const head = el("div", { className: "learning-item-head" });
    head.append(
      noTranslate(el("span", { className: "learning-mono", textContent: d.id })),
      el("span", { className: "learning-chip status-disputed", textContent: d.action }),
      el("span", { className: "hint", textContent: d.containmentApplied || d.reasonCode || "" }),
    );
    li.append(head);
    list.append(li);
  }
  if (list.childElementCount === 0) {
    wrap.append(el("p", { className: "hint", textContent: "No lifecycle transitions recorded yet." }));
  } else {
    wrap.append(list);
  }
  return wrap;
}

// mountRoomLearningProvenance renders the quiet inline "N prior lessons" and "factory variant"
// affordances in a room's summary block without adding any optimizer chatter to the room timeline.
export function mountRoomLearningProvenance(
  host: HTMLElement,
  roomID: string,
  get: typeof fetch = fetch,
): { refresh: () => Promise<void> } {
  const bar = el("div", { className: "learning-provenance-bar" });
  bar.setAttribute("aria-label", "Learning provenance");
  bar.hidden = true;
  host.append(bar);

  const render = (prov: RoomLearningProvenance | null) => {
    bar.replaceChildren();
    if (!prov || prov.mode === "off") {
      bar.hidden = true;
      return;
    }
    bar.hidden = false;

    const count = prov.priorLessons?.length ?? 0;
    const lessonsBtn = el("button", {
      type: "button",
      className: "learning-pill",
      textContent: prov.withoutRecall
        ? "Recall skipped (without_recall)"
        : prov.fallbackBaseline
          ? "Built-in baseline fallback"
          : `${count} prior ${count === 1 ? "lesson" : "lessons"}`,
    });
    lessonsBtn.setAttribute("data-learning-affordance", "prior-lessons");
    lessonsBtn.disabled = count === 0;
    if (count > 0) {
      lessonsBtn.addEventListener("click", () => {
        openExplainDrawer({
          repository: prov.repository,
          lessonID: prov.priorLessons[0].id,
          initialTab: "lesson",
          get,
          opener: lessonsBtn,
        });
      });
    }

    const variantLabel = prov.variantLabel || (prov.fallbackBaseline ? "built-in baseline" : "current stable");
    const variantRef = prov.variantID || shortSHA(prov.variantSHA);
    const variantBtn = el("button", {
      type: "button",
      className: "learning-pill learning-mono",
    });
    variantBtn.setAttribute("data-learning-affordance", "factory-variant");
    variantBtn.append(
      "factory variant ",
      noTranslate(el("span", { textContent: variantRef })),
      ` · ${variantLabel}`,
    );
    variantBtn.disabled = count === 0;
    if (count > 0) {
      variantBtn.addEventListener("click", () => {
        openExplainDrawer({
          repository: prov.repository,
          lessonID: prov.priorLessons[0].id,
          initialTab: "diff",
          get,
          opener: variantBtn,
        });
      });
    }

    const homeLink = el("a", { className: "learning-quiet-link", textContent: "Learning" });
    homeLink.href = `/learning?repo=${encodeURIComponent(prov.repository)}`;

    bar.append(lessonsBtn, variantBtn, homeLink);
  };

  const refresh = async () => {
    try {
      const prov = await fetchRoomLearning(roomID, get);
      render(prov);
    } catch {
      bar.hidden = true;
    }
  };
  void refresh();
  return { refresh };
}
