// SPDX-License-Identifier: Apache-2.0

// Ambient learning provenance and the 5-view explanation drawer (Lesson, Evidence, Evaluation,
// Diff, History). Renders untrusted text exclusively through textContent, never injects messages
// into the room timeline, and provides immediate one-click containment before optional reasons.

import { el } from "./controls";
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
  const eyebrow = el("span", { className: "eyebrow", textContent: "Learning provenance" });
  const title = el("h2", { id: "learning-drawer-title", textContent: opts.lessonID });
  titleWrap.append(eyebrow, title);

  const closeBtn = el("button", { type: "button", className: "btn-ghost learning-close", textContent: "Close" });
  closeBtn.setAttribute("aria-label", "Close learning provenance drawer");
  head.append(titleWrap, closeBtn);

  const tablist = el("div", { className: "learning-tabs" });
  tablist.setAttribute("role", "tablist");
  tablist.setAttribute("aria-label", "Provenance views");

  const panel = el("div", { className: "learning-tab-panel" });
  panel.setAttribute("role", "tabpanel");

  const footer = el("footer", { className: "learning-drawer-actions" });
  const statusLine = el("p", { className: "learning-action-status" });
  statusLine.setAttribute("role", "status");
  statusLine.setAttribute("aria-live", "polite");

  dialog.append(head, tablist, panel, statusLine, footer);
  backdrop.append(dialog);
  document.body.append(backdrop);

  let activeTab: ExplainTab = opts.initialTab ?? "lesson";
  let data: LearningExplainResponse | null = null;
  let lastDisputeID = "";

  const close = () => {
    document.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
    opts.opener?.focus();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      close();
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
    const btn = el("button", {
      type: "button",
      className: "learning-tab",
      textContent: t.label,
    });
    btn.setAttribute("role", "tab");
    btn.setAttribute("data-tab", t.id);
    btn.setAttribute("aria-selected", String(t.id === activeTab));
    btn.tabIndex = t.id === activeTab ? 0 : -1;
    btn.addEventListener("click", () => selectTab(t.id));
    btn.addEventListener("keydown", (e) => {
      if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") return;
      e.preventDefault();
      const nextIdx = (i + (e.key === "ArrowRight" ? 1 : TABS.length - 1)) % TABS.length;
      const next = TABS[nextIdx].id;
      selectTab(next);
      tabButtons.get(next)?.focus();
    });
    tabButtons.set(t.id, btn);
    tablist.append(btn);
  }

  const selectTab = (tab: ExplainTab) => {
    activeTab = tab;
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

    // Immediate one-click containment: no explanation required up front.
    const notRelBtn = el("button", {
      type: "button",
      className: "btn-secondary",
      textContent: "Not relevant here",
    });
    notRelBtn.setAttribute("data-learning-action", "not_relevant_here");
    notRelBtn.addEventListener("click", () => {
      void runAction({
        action: "not_relevant_here",
        repository: claim.repository,
        targetID: claim.id,
        scope: "run",
      });
    });

    const stopBtn = el("button", {
      type: "button",
      className: "btn-destructive",
      textContent: "Stop lesson",
    });
    stopBtn.setAttribute("data-learning-action", "stop_lesson");
    stopBtn.addEventListener("click", () => {
      void runAction({
        action: "stop_lesson",
        repository: claim.repository,
        targetID: claim.id,
        severity: "ambiguous",
      });
    });

    btnRow.append(notRelBtn, stopBtn);

    if (lastDisputeID) {
      const undoBtn = el("button", {
        type: "button",
        className: "btn-secondary",
        textContent: "Undo stop",
      });
      undoBtn.setAttribute("data-learning-action", "undo_dispute");
      undoBtn.addEventListener("click", () => {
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
      const rbBtn = el("button", {
        type: "button",
        className: "btn-secondary",
        textContent: "Roll back variant",
      });
      rbBtn.setAttribute("data-learning-action", "rollback_adaptation");
      rbBtn.addEventListener("click", () => {
        void runAction({
          action: "rollback_adaptation",
          repository: claim.repository,
          targetID: data!.diff!.scopeKey,
          scopeKey: data!.diff!.scopeKey,
        });
      });
      btnRow.append(rbBtn);
    }

    footer.append(btnRow);
  };

  const runAction = async (req: Parameters<typeof postLearningAction>[0]) => {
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
      renderControls();
      opts.onAction?.(res);
    } catch (err) {
      statusLine.textContent = `Refused: ${err instanceof Error ? err.message : String(err)}`;
    }
  };

  renderPanel();
  closeBtn.focus();

  void fetchLearningExplain(opts.repository, opts.lessonID, get)
    .then((res) => {
      data = res;
      title.textContent = `${res.claim.kind.replace(/_/g, " ")} · ${res.claim.id}`;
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

function kv(label: string, value: string, mono = false): HTMLElement {
  const row = el("div", { className: "learning-kv" });
  row.append(
    el("dt", { textContent: label }),
    el("dd", { className: mono ? "mono tabular" : "", textContent: value }),
  );
  return row;
}

function renderLessonView(res: LearningExplainResponse): HTMLElement {
  const c = res.claim;
  const wrap = el("div", { className: "learning-view" });
  const meta = el("dl", { className: "learning-kv-grid" });
  meta.append(
    kv("Status", c.status),
    kv("Scope", `${c.scopeType} · ${c.role} · ${c.stage}`),
    kv("Data class", c.dataClass),
    kv("Content SHA", shortSHA(c.contentSHA), true),
  );
  if (c.validityEpoch) meta.append(kv("Validity epoch", c.validityEpoch, true));

  const body = el("div", { className: "learning-callout" });
  body.append(
    el("h3", { className: "eyebrow", textContent: "Advisory lesson (untrusted data)" }),
    el("p", { className: "learning-lesson-text", textContent: c.lesson }),
  );
  if (c.friction) {
    body.append(
      el("h4", { className: "eyebrow", textContent: "Observed friction" }),
      el("p", { className: "hint", textContent: c.friction }),
    );
  }
  if (c.verification) {
    body.append(
      el("h4", { className: "eyebrow", textContent: "Verification check" }),
      el("code", { className: "learning-code", textContent: c.verification }),
    );
  }
  if (c.paths && c.paths.length > 0) {
    body.append(
      el("h4", { className: "eyebrow", textContent: "Scoped paths" }),
      el("p", { className: "mono", textContent: c.paths.join(", ") }),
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
      el("span", { className: "mono", textContent: item.episodeID }),
      el("span", { className: "learning-chip", textContent: `${item.relation} · ${item.actorStanding}` }),
      el("span", { className: "hint", textContent: item.sourceRef }),
    );
    li.append(top, el("p", { textContent: item.summary }));
    if (item.scopedPaths && item.scopedPaths.length > 0) {
      li.append(el("p", { className: "mono hint", textContent: item.scopedPaths.join(", ") }));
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
    kv("Effect (CI)", `${(ev.effectEstimate * 100).toFixed(1)}% [${(ev.ciLow * 100).toFixed(1)}%, ${(ev.ciHigh * 100).toFixed(1)}%]`, true),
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
      el("span", { className: "mono tabular", textContent: `v${h.version}` }),
      el("span", { className: "learning-chip", textContent: h.status }),
      el("span", { className: "hint", textContent: `${h.actorRole}${h.reasonCode ? ` · ${h.reasonCode}` : ""}` }),
    );
    li.append(head);
    list.append(li);
  }
  for (const d of res.disputes ?? []) {
    const li = el("li", { className: "learning-item" });
    const head = el("div", { className: "learning-item-head" });
    head.append(
      el("span", { className: "mono", textContent: d.id }),
      el("span", { className: "learning-chip", textContent: d.action }),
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
    const variantBtn = el("button", {
      type: "button",
      className: "learning-pill mono",
      textContent: `factory variant ${prov.variantID || shortSHA(prov.variantSHA)} · ${variantLabel}`,
    });
    variantBtn.setAttribute("data-learning-affordance", "factory-variant");
    variantBtn.addEventListener("click", () => {
      if (count > 0) {
        openExplainDrawer({
          repository: prov.repository,
          lessonID: prov.priorLessons[0].id,
          initialTab: "diff",
          get,
          opener: variantBtn,
        });
      }
    });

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
