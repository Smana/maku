// SPDX-License-Identifier: Apache-2.0

// Net DevEx value vs learning spend panel and strictly opt-in personal preferences controls
// (PR 9 Tasks 10 & 12). Renders every string via textContent only; keeps human benefit and
// machine USD spend on separate axes with explicit baseline and cohort-bias disclosure.

import { api } from "./api";
import { el } from "./controls";

const usdFmt = new Intl.NumberFormat("en-US", {
  style: "currency",
  currency: "USD",
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});

const pctFmt = new Intl.NumberFormat("en-US", {
  minimumFractionDigits: 1,
  maximumFractionDigits: 1,
});

export interface LearningFamilyValue {
  repository: string;
  taskFamily: string;
  admittedTasks: number;
  mergedRate: number;
  rescueDeltaPerTask: number;
  reviewRoundsDelta: number;
  ciRoundsDelta: number;
  workingSecondsDelta: number;
  waitingSecondsDelta: number;
  disputes: number;
  rollbacks: number;
  positiveBenefit: boolean;
}

export interface LearningSpendBreakdown {
  reflectionUSD: number;
  replayUSD: number;
  shadowUSD: number;
  canaryUSD: number;
  dailyCapUSD: number;
  monthlyCapUSD: number;
}

export interface NetValueViewModel {
  windowDays: number;
  baselineKind: "current_stable" | "declared_pre_learning_baseline" | string;
  baselineLabel: string;
  featureLevelROI: boolean;
  cohortBiasDisclosure: string;
  families: LearningFamilyValue[];
  confinedToSingleRepo: boolean;
  humanRescueDeltaAvg: number;
  flowDurationDeltaSec: number;
  totalDisputes: number;
  totalRollbacks: number;
  spend: LearningSpendBreakdown;
  totalSpendUSD: number;
  recommendation: "keep" | "observe" | "off" | string;
  recommendationReason: string;
}

export interface PersonalPreference {
  id: string;
  category: string;
  value: string;
  updatedAt?: string;
}

export interface PersonalPreferencesState {
  optedIn: boolean;
  allowedCategories?: string[];
  subordinationNotice?: string;
  preferences: PersonalPreference[];
}

// renderNetValueSection renders stratified task-family DevEx outcomes on a separate axis from
// full learning spend (reflection, replay, shadow, canary), never inventing a $/dev-hour rate.
export function renderNetValueSection(rep: NetValueViewModel): HTMLElement {
  const section = el("section", { className: "learning-section" });
  section.setAttribute("data-learning-section", "net-value");

  const heading = el("h2", { textContent: "Net developer value & spend" });
  const baselineNote = el("p", {
    className: "hint",
    textContent: `Baseline: ${rep.baselineLabel} · Window: ${rep.windowDays}d`,
  });

  const axes = el("div", { className: "learning-axes" });

  const benefitCard = el("article", { className: "learning-axis-card" });
  benefitCard.setAttribute("data-axis", "benefit");
  benefitCard.append(
    el("span", { className: "learning-label", textContent: "Human DevEx benefit axis" }),
    el("p", {
      className: "learning-metric tabular",
      textContent: `Rescue delta: ${pctFmt.format(rep.humanRescueDeltaAvg * 100)}%`,
    }),
    el("p", {
      className: "learning-submetric tabular",
      textContent: `Flow delta: ${rep.flowDurationDeltaSec.toFixed(0)} s · Disputes: ${rep.totalDisputes} · Rollbacks: ${rep.totalRollbacks}`,
    }),
    el("p", { className: "hint", textContent: rep.cohortBiasDisclosure }),
  );
  if (rep.confinedToSingleRepo) {
    benefitCard.append(
      el("p", {
        className: "learning-chip status-quarantined",
        textContent: "Benefit currently confined to a single repository",
      }),
    );
  }

  const spendCard = el("article", { className: "learning-axis-card" });
  spendCard.setAttribute("data-axis", "spend");
  spendCard.append(
    el("span", { className: "learning-label", textContent: "Full learning spend axis (separate USD budget)" }),
    el("p", {
      className: "learning-metric tabular",
      textContent: `${usdFmt.format(rep.totalSpendUSD)} total`,
    }),
    el("p", {
      className: "learning-submetric tabular",
      textContent: `Reflect ${usdFmt.format(rep.spend.reflectionUSD)} · Replay ${usdFmt.format(rep.spend.replayUSD)} · Shadow ${usdFmt.format(rep.spend.shadowUSD)} · Canary ${usdFmt.format(rep.spend.canaryUSD)}`,
    }),
    el("p", {
      className: "hint",
      textContent: `Autonomy recommendation: ${rep.recommendation} (${rep.recommendationReason})`,
    }),
  );

  axes.append(benefitCard, spendCard);
  section.append(heading, baselineNote, axes);

  if (rep.families.length > 0) {
    const wrap = el("div", { className: "learning-table-wrap" });
    const table = el("table", { className: "learning-table" });
    const thead = el("thead");
    const htr = el("tr");
    for (const col of ["Repository", "Task family", "Admitted", "Merged", "Rescue delta", "Review delta", "CI delta", "Disputes/Rollbacks"]) {
      htr.append(el("th", { scope: "col", textContent: col }));
    }
    thead.append(htr);
    const tbody = el("tbody");
    for (const fm of rep.families) {
      const tr = el("tr");
      const repoCell = el("td", { className: "learning-mono", textContent: fm.repository });
      repoCell.setAttribute("translate", "no");
      tr.append(
        repoCell,
        el("td", { textContent: fm.taskFamily }),
        el("td", { className: "learning-mono tabular", textContent: String(fm.admittedTasks) }),
        el("td", { className: "learning-mono tabular", textContent: `${pctFmt.format(fm.mergedRate * 100)}%` }),
        el("td", { className: "learning-mono tabular", textContent: `${pctFmt.format(fm.rescueDeltaPerTask * 100)}%` }),
        el("td", { className: "learning-mono tabular", textContent: fm.reviewRoundsDelta.toFixed(2) }),
        el("td", { className: "learning-mono tabular", textContent: fm.ciRoundsDelta.toFixed(2) }),
        el("td", { className: "learning-mono tabular", textContent: `${fm.disputes}/${fm.rollbacks}` }),
      );
      tbody.append(tr);
    }
    table.append(thead, tbody);
    wrap.append(table);
    section.append(wrap);
  }

  return section;
}

// mountPersonalPreferencesPanel renders owner-only opt-in/out and hard-delete controls for
// personal presentation preferences, clearly distinguishing them from repository learning and
// evolved factory variants (PR 9 Task 10).
export function mountPersonalPreferencesPanel(
  host: HTMLElement,
  get: typeof fetch = fetch,
): { refresh: () => Promise<void> } {
  const section = el("section", { className: "learning-section" });
  section.setAttribute("data-learning-section", "personal-preferences");
  const title = el("h2", { textContent: "Personal preferences (opt-in, presentation only)" });
  const explain = el("p", {
    className: "hint",
    textContent: "Personal preferences are default-off, visible only to you, affect output presentation only, and never change shared repository lessons, review standards, merge gates, or factory variants.",
  });
  const statusLine = el("p", { className: "learning-action-status" });
  statusLine.setAttribute("role", "status");
  statusLine.setAttribute("aria-live", "polite");
  const body = el("div", { className: "learning-view" });
  section.append(title, explain, statusLine, body);
  host.append(section);

  let busy = false;
  let confirmingDeleteAll = false;
  let confirmingDeleteID: string | null = null;

  const render = (state: PersonalPreferencesState) => {
    body.replaceChildren();
    const controls = el("div", { className: "learning-action-row" });

    const toggleBtn = el("button", {
      type: "button",
      className: state.optedIn ? "" : "primary",
      textContent: state.optedIn ? "Turn off personal preferences" : "Opt in to personal preferences",
      disabled: busy,
    });
    toggleBtn.setAttribute("data-personal-action", "toggle-opt-in");
    toggleBtn.addEventListener("click", async () => {
      if (busy) return;
      busy = true;
      render(state);
      statusLine.textContent = state.optedIn ? "Turning off personal preferences…" : "Opting in to personal preferences…";
      try {
        const r = await api("/api/learning/personal/opt-in", {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ optedIn: !state.optedIn }),
        }, get);
        if (!r.ok) throw new Error(`personal opt-in failed (${r.status})`);
        statusLine.textContent = !state.optedIn ? "Personal preferences enabled." : "Personal preferences disabled.";
        busy = false;
        await refresh();
      } catch (err) {
        busy = false;
        statusLine.textContent = err instanceof Error ? err.message : String(err);
        render(state);
      }
    });
    controls.append(toggleBtn);

    if (state.preferences.length > 0) {
      const clearBtn = el("button", {
        type: "button",
        className: "destructive",
        textContent: confirmingDeleteAll ? "Confirm delete all" : "Delete all personal preferences",
        disabled: busy,
      });
      clearBtn.setAttribute("data-personal-action", "delete-all");
      clearBtn.addEventListener("click", async () => {
        if (busy) return;
        if (!confirmingDeleteAll) {
          confirmingDeleteID = null;
          confirmingDeleteAll = true;
          statusLine.textContent = "Select Confirm delete all to permanently erase all personal preferences (no shadow copy is kept).";
          render(state);
          return;
        }
        confirmingDeleteAll = false;
        busy = true;
        render(state);
        statusLine.textContent = "Deleting personal preferences…";
        try {
          const r = await api("/api/learning/personal/preferences/all", { method: "DELETE" }, get);
          if (!r.ok) throw new Error(`delete failed (${r.status})`);
          statusLine.textContent = "Deleted all personal preferences (no shadow copy kept).";
          busy = false;
          await refresh();
        } catch (err) {
          busy = false;
          statusLine.textContent = err instanceof Error ? err.message : String(err);
          render(state);
        }
      });
      controls.append(clearBtn);

      if (confirmingDeleteAll) {
        const cancelBtn = el("button", {
          type: "button",
          textContent: "Cancel",
          disabled: busy,
        });
        cancelBtn.setAttribute("data-personal-action", "cancel-delete-all");
        cancelBtn.addEventListener("click", () => {
          confirmingDeleteAll = false;
          statusLine.textContent = "Delete cancelled.";
          render(state);
        });
        controls.append(cancelBtn);
      }
    }

    body.append(controls);

    if (state.preferences.length === 0) {
      body.append(
        el("p", {
          className: "hint",
          textContent: state.optedIn
            ? "No personal presentation preferences saved yet."
            : "Personal preference capture is off.",
        }),
      );
      return;
    }

    const list = el("ul", { className: "learning-list" });
    for (const pref of state.preferences) {
      const li = el("li", { className: "learning-item" });
      const head = el("div", { className: "learning-item-head" });
      const cat = el("span", { className: "learning-chip", textContent: pref.category });
      cat.setAttribute("translate", "no");
      head.append(cat, el("span", { textContent: pref.value }));
      const isConfirming = confirmingDeleteID === pref.id;
      const del = el("button", {
        type: "button",
        className: "destructive",
        textContent: isConfirming ? "Confirm delete" : "Delete",
        disabled: busy,
      });
      del.setAttribute("data-personal-delete", pref.id);
      del.addEventListener("click", async () => {
        if (busy) return;
        if (!isConfirming) {
          confirmingDeleteAll = false;
          confirmingDeleteID = pref.id;
          statusLine.textContent = `Select Confirm delete to permanently erase ${pref.category} (no shadow copy is kept).`;
          render(state);
          return;
        }
        confirmingDeleteID = null;
        busy = true;
        render(state);
        statusLine.textContent = `Deleting ${pref.category}…`;
        try {
          const r = await api(`/api/learning/personal/preferences/${encodeURIComponent(pref.id)}`, { method: "DELETE" }, get);
          if (!r.ok) throw new Error(`delete failed (${r.status})`);
          statusLine.textContent = `Deleted preference ${pref.category}.`;
          busy = false;
          await refresh();
        } catch (err) {
          busy = false;
          statusLine.textContent = err instanceof Error ? err.message : String(err);
          render(state);
        }
      });
      const delRow = el("div", { className: "learning-action-row" });
      delRow.append(del);
      if (isConfirming) {
        const cancelDel = el("button", {
          type: "button",
          textContent: "Cancel",
          disabled: busy,
        });
        cancelDel.setAttribute("data-personal-cancel-delete", pref.id);
        cancelDel.addEventListener("click", () => {
          confirmingDeleteID = null;
          statusLine.textContent = "Delete cancelled.";
          render(state);
        });
        delRow.append(cancelDel);
      }
      li.append(head, delRow);
      list.append(li);
    }
    body.append(list);
  };

  const refresh = async () => {
    try {
      const r = await api("/api/learning/personal", {}, get);
      if (r.status === 404 || r.status === 403) {
        section.hidden = true;
        return;
      }
      if (!r.ok) {
        statusLine.textContent = `Could not load personal preferences (${r.status}).`;
        return;
      }
      section.hidden = false;
      const state = (await r.json()) as PersonalPreferencesState;
      if (state.subordinationNotice) {
        explain.textContent = state.subordinationNotice;
      }
      render({
        optedIn: Boolean(state.optedIn),
        allowedCategories: state.allowedCategories,
        subordinationNotice: state.subordinationNotice,
        preferences: state.preferences ?? [],
      });
    } catch {
      section.hidden = true;
    }
  };
  void refresh();
  return { refresh };
}
