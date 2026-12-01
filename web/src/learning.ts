// SPDX-License-Identifier: Apache-2.0

// Quiet Learning home (/learning): displays repository mode, quarantined/active/disputed lessons,
// independent evaluation evidence, variants, breakers, and benefit vs spend on separate axes.
// No routine approval queue and no private chain-of-thought. Every string enters DOM as text.

import { api } from "./api";
import { mountBrand } from "./brand";
import { el } from "./controls";
import {
  fetchLearningHome,
  postLearningAction,
  shortSHA,
  type LearningFilter,
  type LearningHomeResponse,
} from "./learning-api";
import { openExplainDrawer } from "./learning-explain";
import { mountPersonalPreferencesPanel } from "./learning-value";
import { ensureSkipLink, mountPrimaryNav } from "./settingslink";
import { mountThemeButton, type ThemeController } from "./theme";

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

const intPctFmt = new Intl.NumberFormat("en-US", {
  maximumFractionDigits: 0,
});

function noTranslate<T extends HTMLElement>(node: T): T {
  node.setAttribute("translate", "no");
  return node;
}

function formatRescueDelta(delta: number): string {
  const pct = delta * 100;
  if (pct > 0) return `+${pctFmt.format(pct)}% (fewer human rescues)`;
  if (pct < 0) return `${pctFmt.format(pct)}% (more human rescues)`;
  return "0.0% (no change)";
}

function formatFlowDelta(sec: number): string {
  const rounded = Math.round(sec);
  if (rounded > 0) return `+${rounded} s`;
  if (rounded < 0) return `${rounded} s`;
  return "0 s";
}

async function fetchAvailableRepositories(get: typeof fetch): Promise<string[]> {
  try {
    const r = await api("/api/policy/repositories", {}, get);
    if (!r.ok) return [];
    const body = (await r.json().catch(() => ({}))) as { repositories?: unknown };
    if (!Array.isArray(body.repositories)) return [];
    return body.repositories.filter((v): v is string => typeof v === "string" && v.trim() !== "");
  } catch {
    return [];
  }
}

export function isLearning(pathname: string): boolean {
  return pathname === "/learning" || pathname.startsWith("/learning/");
}

function syncFilterURL(filter: LearningFilter): void {
  if (typeof window === "undefined" || !window.history?.replaceState) return;
  const qs = new URLSearchParams();
  if (filter.repo) qs.set("repo", filter.repo);
  if (filter.status) qs.set("status", filter.status);
  if (filter.stage) qs.set("stage", filter.stage);
  if (filter.scope && filter.scope !== "repository") qs.set("scope", filter.scope);
  const query = qs.toString();
  const base = location.pathname.startsWith("/learning") ? location.pathname : "/learning";
  const next = query ? `${base}?${query}` : base;
  try {
    window.history.replaceState(null, "", next);
  } catch {
    // ignore history errors in constrained test environments
  }
}

export async function mountLearning(
  app: HTMLElement,
  get: typeof fetch = fetch,
  theme?: ThemeController,
  search = location.search,
): Promise<void> {
  const params = new URLSearchParams(search);
  const filter: LearningFilter = {
    repo: params.get("repo") ?? "",
    status: params.get("status") ?? "",
    stage: params.get("stage") ?? "",
    scope: params.get("scope") ?? "repository",
  };

  document.title = filter.repo ? `${filter.repo} · Learning · Maku` : "Learning · Maku";

  const header = el("header", { className: "page-header" });
  mountBrand(header);
  header.append(el("h1", { className: "page-title", textContent: "Learning" }));
  const headerActions = el("div", { className: "header-actions" });
  mountPrimaryNav(headerActions, "learning", get);
  if (theme) mountThemeButton(headerActions, theme);
  header.append(headerActions);

  const main = el("main", { id: "main", className: "learning-home" });
  const headingRow = el("div", { className: "learning-home-head" });
  const headingCopy = el("div", { className: "learning-home-copy" });
  const repoHeading = noTranslate(el("h2", {
    className: "learning-repo-title",
    textContent: filter.repo || "Repository recall",
  }));
  headingCopy.append(
    repoHeading,
    el("p", {
      className: "hint",
      textContent: "Evidence-gated repository recall. Quarantined lessons never influence runs until independent evaluation passes.",
    }),
  );

  const repoField = el("label", { className: "learning-repo-picker" });
  repoField.style.display = "inline-flex";
  repoField.style.alignItems = "center";
  repoField.style.gap = "var(--space-2)";
  const repoSelect = el("select", { name: "repo", className: "learning-select" });
  repoSelect.setAttribute("aria-label", "Repository");
  repoField.append(el("span", { className: "hint", textContent: "Repository" }), repoSelect);

  const controlsWrap = el("div", { className: "learning-home-controls" });
  const stateControls = el("div", { className: "learning-home-controls" });
  controlsWrap.append(repoField, stateControls);
  headingRow.append(headingCopy, controlsWrap);

  const notice = el("p", { className: "learning-action-status" });
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");

  const axesSection = el("section", { className: "learning-axes" });
  axesSection.setAttribute("aria-label", "Value and learning spend");

  const filterBar = el("form", { className: "learning-filters" });
  filterBar.setAttribute("aria-label", "Filter lessons");

  const statusSel = el("select", { name: "status", className: "learning-select" });
  statusSel.setAttribute("aria-label", "Lesson status");
  for (const [val, label] of [
    ["", "All statuses"],
    ["active", "Active"],
    ["quarantined", "Quarantined"],
    ["evaluating", "Evaluating"],
    ["disputed", "Disputed"],
    ["suspended", "Suspended"],
    ["codified", "Codified"],
    ["dormant", "Dormant"],
  ]) {
    const opt = el("option", { value: val, textContent: label });
    if (filter.status === val) opt.selected = true;
    statusSel.append(opt);
  }

  const stageSel = el("select", { name: "stage", className: "learning-select" });
  stageSel.setAttribute("aria-label", "Run stage");
  for (const [val, label] of [
    ["", "All stages"],
    ["scope", "Scope"],
    ["implement", "Implement"],
    ["verify", "Verify"],
    ["review", "Review"],
    ["handoff", "Handoff"],
  ]) {
    const opt = el("option", { value: val, textContent: label });
    if (filter.stage === val) opt.selected = true;
    stageSel.append(opt);
  }

  const scopeSel = el("select", { name: "scope", className: "learning-select" });
  scopeSel.setAttribute("aria-label", "Memory scope");
  for (const [val, label] of [
    ["repository", "Repository shared"],
    ["personal", "Personal (you only)"],
  ]) {
    const opt = el("option", { value: val, textContent: label });
    if (filter.scope === val) opt.selected = true;
    scopeSel.append(opt);
  }

  filterBar.append(statusSel, stageSel, scopeSel);

  const claimsSection = el("section", { className: "learning-section" });
  claimsSection.append(el("p", { className: "hint", textContent: "Loading learning state…" }));
  const variantsSection = el("section", { className: "learning-section" });
  const evalsSection = el("section", { className: "learning-section" });
  const personalHost = el("div");
  mountPersonalPreferencesPanel(personalHost, get);

  main.append(headingRow, notice, axesSection, filterBar, claimsSection, variantsSection, evalsSection, personalHost);
  app.replaceChildren(header, main);
  ensureSkipLink("main");

  let confirmingPause = false;
  let confirmingStopID: string | null = null;
  let confirmingRollbackScope: string | null = null;
  let busy = false;
  let lastData: LearningHomeResponse | null = null;
  let knownRepos: string[] = [];

  const syncRepoOptions = (activeRepo: string) => {
    const selected = filter.repo || activeRepo;
    const merged = [...new Set([
      ...knownRepos,
      ...(filter.repo ? [filter.repo] : []),
      ...(activeRepo ? [activeRepo] : []),
    ].filter(Boolean))].sort((a, b) => a.localeCompare(b));
    repoSelect.replaceChildren();
    if (merged.length === 0) {
      repoSelect.append(el("option", { value: "", textContent: "Default repository" }));
      repoSelect.disabled = true;
      return;
    }
    repoSelect.disabled = false;
    for (const repo of merged) {
      const opt = noTranslate(el("option", { value: repo, textContent: repo }));
      if (repo === selected) opt.selected = true;
      repoSelect.append(opt);
    }
  };

  const cancelConfirmPause = () => {
    if (!confirmingPause) return;
    confirmingPause = false;
    notice.textContent = "Pause cancelled.";
    if (lastData) render(lastData);
  };

  const cancelConfirmStop = () => {
    if (!confirmingStopID) return;
    confirmingStopID = null;
    notice.textContent = "Stop cancelled.";
    if (lastData) render(lastData);
  };

  const cancelConfirmRollback = () => {
    if (!confirmingRollbackScope) return;
    confirmingRollbackScope = null;
    notice.textContent = "Rollback cancelled.";
    if (lastData) render(lastData);
  };

  const onEscape = (e: KeyboardEvent) => {
    if (!main.isConnected) {
      document.removeEventListener("keydown", onEscape);
      return;
    }
    if (e.key !== "Escape" || document.querySelector(".learning-drawer")) return;
    if (confirmingPause) cancelConfirmPause();
    else if (confirmingStopID) cancelConfirmStop();
    else if (confirmingRollbackScope) cancelConfirmRollback();
  };
  document.addEventListener("keydown", onEscape);

  const load = async () => {
    try {
      const data = await fetchLearningHome(filter, get);
      lastData = data;
      render(data);
    } catch (err) {
      claimsSection.replaceChildren(
        el("p", { className: "summary-error", textContent: err instanceof Error ? err.message : String(err) }),
      );
    }
  };

  const render = (data: LearningHomeResponse) => {
    if (data.repository) {
      repoHeading.textContent = data.repository;
      document.title = `${data.repository} · Learning · Maku`;
    }
    syncRepoOptions(data.repository || "");

    stateControls.replaceChildren();
    const modeChip = noTranslate(el("span", { className: "learning-mode-badge", textContent: `mode: ${data.mode}` }));
    stateControls.append(modeChip);

    if (!data.evolveReady) {
      stateControls.append(
        el("span", { className: "hint", textContent: "evolve gated until self-evolution lands" }),
      );
    }

    const pauseBtn = el("button", {
      type: "button",
      className: confirmingPause ? "destructive" : "",
      textContent: confirmingPause ? "Confirm pause learning" : "Pause learning",
      disabled: busy,
    });
    pauseBtn.setAttribute("data-learning-action", "pause_learning");
    pauseBtn.addEventListener("click", async () => {
      if (busy) return;
      if (!confirmingPause) {
        confirmingPause = true;
        confirmingStopID = null;
        confirmingRollbackScope = null;
        notice.textContent = "Select Confirm pause learning to switch this repository to capture-only observe.";
        render(data);
        return;
      }
      confirmingPause = false;
      busy = true;
      render(data);
      notice.textContent = "Pausing learning…";
      try {
        const res = await postLearningAction({
          action: "pause_learning",
          repository: data.repository,
          confirmed: true,
        }, get);
        notice.textContent = `Paused learning: ${res.containmentApplied}`;
        busy = false;
        await load();
      } catch (err) {
        busy = false;
        notice.textContent = `Could not pause learning: ${err instanceof Error ? err.message : String(err)}`;
        render(data);
      }
    });
    stateControls.append(pauseBtn);

    if (confirmingPause) {
      const cancelBtn = el("button", {
        type: "button",
        textContent: "Cancel",
        disabled: busy,
      });
      cancelBtn.setAttribute("data-learning-action", "cancel_pause");
      cancelBtn.addEventListener("click", cancelConfirmPause);
      stateControls.append(cancelBtn);
    }

    // Benefit vs Spend on SEPARATE axes (Q16, Task 11).
    axesSection.replaceChildren();
    const benefitCard = el("article", { className: "learning-axis-card" });
    benefitCard.setAttribute("data-axis", "benefit");
    benefitCard.append(
      el("span", { className: "learning-label", textContent: `Observed benefit (${data.value.windowDays}d)` }),
      el("p", {
        className: "learning-metric tabular",
        textContent: `Human rescue delta: ${formatRescueDelta(data.value.humanRescueDelta)}`,
      }),
      el("p", {
        className: "learning-submetric tabular",
        textContent: `Flow duration delta: ${formatFlowDelta(data.value.flowDurationDeltaSec)}`,
      }),
      el("p", { className: "hint", textContent: `Compared against: ${data.value.baselineLabel || "current stable variant"}` }),
    );
    if (data.value.cohortBiasDisclosure) {
      benefitCard.append(el("p", { className: "hint", textContent: data.value.cohortBiasDisclosure }));
    }

    const spendCard = el("article", { className: "learning-axis-card" });
    spendCard.setAttribute("data-axis", "spend");
    spendCard.append(
      el("span", { className: "learning-label", textContent: "Learning spend (separate budget)" }),
      el("p", {
        className: "learning-metric tabular",
        textContent: `${usdFmt.format(data.value.learningSpendUSD)} spent`,
      }),
      el("p", {
        className: "learning-submetric tabular",
        textContent: `Daily cap ${usdFmt.format(data.value.dailyBudgetUSD)} · Monthly cap ${usdFmt.format(data.value.monthlyBudgetUSD)}`,
      }),
      el("p", {
        className: "hint",
        textContent: "Exhausting the learning budget pauses learning only; tasks stay unaffected.",
      }),
    );
    axesSection.append(benefitCard, spendCard);

    // Lessons list.
    claimsSection.replaceChildren(el("h2", { textContent: "Lessons" }));
    const claims = data.claims ?? [];
    if (claims.length === 0) {
      claimsSection.append(el("p", { className: "hint", textContent: "No lessons match the current filter." }));
    } else {
      const list = el("ul", { className: "learning-list" });
      for (const c of claims) {
        const li = el("li", { className: "learning-item" });
        const head = el("div", { className: "learning-item-head" });
        head.append(
          el("span", { className: `learning-chip status-${c.status}`, textContent: c.status }),
          noTranslate(el("span", { className: "learning-mono", textContent: `${c.kind.replaceAll("_", " ")} · ${c.role} · ${c.stage}` })),
          noTranslate(el("span", { className: "learning-mono hint", textContent: shortSHA(c.contentSHA) })),
        );
        const body = el("p", { className: "learning-lesson-text", textContent: c.lesson });
        const rowActs = el("div", { className: "learning-action-row" });
        const inspectBtn = el("button", { type: "button", textContent: "Inspect evidence" });
        inspectBtn.addEventListener("click", () => {
          openExplainDrawer({
            repository: c.repository,
            lessonID: c.id,
            get,
            opener: inspectBtn,
            onAction: () => { void load(); },
          });
        });
        rowActs.append(inspectBtn);

        if (c.status === "active") {
          const isConfirmingStop = confirmingStopID === c.id;
          const stopBtn = el("button", {
            type: "button",
            className: "destructive",
            textContent: isConfirmingStop ? "Confirm stop" : "Stop",
            disabled: busy,
          });
          stopBtn.setAttribute("data-learning-action", "stop_lesson");
          stopBtn.dataset.lessonId = c.id;
          stopBtn.addEventListener("click", async () => {
            if (busy) return;
            if (!isConfirmingStop) {
              confirmingPause = false;
              confirmingRollbackScope = null;
              confirmingStopID = c.id;
              notice.textContent = `Select Confirm stop to immediately stop lesson ${c.id}.`;
              render(data);
              return;
            }
            confirmingStopID = null;
            busy = true;
            render(data);
            notice.textContent = `Stopping ${c.id}…`;
            try {
              const res = await postLearningAction({
                action: "stop_lesson",
                repository: c.repository,
                targetID: c.id,
                severity: "ambiguous",
              }, get);
              notice.textContent = `Stopped ${c.id}: ${res.containmentApplied}`;
              busy = false;
              await load();
            } catch (err) {
              busy = false;
              notice.textContent = err instanceof Error ? err.message : String(err);
              render(data);
            }
          });
          rowActs.append(stopBtn);
          if (isConfirmingStop) {
            const cancelStopBtn = el("button", {
              type: "button",
              textContent: "Cancel",
              disabled: busy,
            });
            cancelStopBtn.setAttribute("data-learning-action", "cancel_stop");
            cancelStopBtn.addEventListener("click", cancelConfirmStop);
            rowActs.append(cancelStopBtn);
          }
        }
        li.append(head, body, rowActs);
        list.append(li);
      }
      claimsSection.append(list);
    }

    // Variants & Breakers.
    variantsSection.replaceChildren(el("h2", { textContent: "Variants & circuit breakers" }));
    const vList = el("ul", { className: "learning-list" });
    for (const v of data.variants ?? []) {
      const li = el("li", { className: "learning-item" });
      const head = el("div", { className: "learning-item-head" });
      head.append(
        noTranslate(el("span", { className: "learning-mono", textContent: v.scopeKey })),
        noTranslate(el("span", { className: "learning-mono", textContent: `current ${shortSHA(v.currentSHA)}` })),
        noTranslate(el("span", { className: "learning-mono hint", textContent: `prev ${shortSHA(v.previousSHA)}` })),
      );
      li.append(head);
      if (v.previousSHA) {
        const isConfirmingRollback = confirmingRollbackScope === v.scopeKey;
        const rbRow = el("div", { className: "learning-action-row" });
        const rb = el("button", {
          type: "button",
          className: "destructive",
          textContent: isConfirmingRollback ? "Confirm rollback" : "Roll back to previous",
          disabled: busy,
        });
        rb.setAttribute("data-learning-action", "rollback_adaptation");
        rb.dataset.scopeKey = v.scopeKey;
        rb.addEventListener("click", async () => {
          if (busy) return;
          if (!isConfirmingRollback) {
            confirmingPause = false;
            confirmingStopID = null;
            confirmingRollbackScope = v.scopeKey;
            notice.textContent = `Select Confirm rollback to revert ${v.scopeKey} to ${shortSHA(v.previousSHA)}.`;
            render(data);
            return;
          }
          confirmingRollbackScope = null;
          busy = true;
          render(data);
          notice.textContent = `Rolling back ${v.scopeKey}…`;
          try {
            const res = await postLearningAction({
              action: "rollback_adaptation",
              repository: v.repository,
              targetID: v.scopeKey,
              scopeKey: v.scopeKey,
            }, get);
            notice.textContent = `Rolled back ${v.scopeKey}: ${res.containmentApplied}`;
            busy = false;
            await load();
          } catch (err) {
            busy = false;
            notice.textContent = err instanceof Error ? err.message : String(err);
            render(data);
          }
        });
        rbRow.append(rb);
        if (isConfirmingRollback) {
          const cancelRbBtn = el("button", {
            type: "button",
            textContent: "Cancel",
            disabled: busy,
          });
          cancelRbBtn.setAttribute("data-learning-action", "cancel_rollback");
          cancelRbBtn.addEventListener("click", cancelConfirmRollback);
          rbRow.append(cancelRbBtn);
        }
        li.append(rbRow);
      }
      vList.append(li);
    }
    for (const b of data.breakers ?? []) {
      const li = el("li", { className: "learning-item" });
      const bHead = el("div", { className: "learning-item-head" });
      bHead.append(
        el("span", { className: `learning-chip status-${b.state}`, textContent: `breaker: ${b.state}` }),
        noTranslate(el("span", { className: "learning-mono", textContent: b.scopeKey })),
        el("span", {
          className: "hint tabular",
          textContent: `rejected streak ${b.rejectedStreak} · rollback ${intPctFmt.format(b.rollbackRate * 100)}% · dispute ${intPctFmt.format(b.disputeRate * 100)}%`,
        }),
      );
      li.append(bHead);
      vList.append(li);
    }
    if (vList.childElementCount === 0) {
      variantsSection.append(el("p", { className: "hint", textContent: "Running on built-in baseline with healthy breakers." }));
    } else {
      variantsSection.append(vList);
    }

    // Evaluations table.
    evalsSection.replaceChildren(el("h2", { textContent: "Independent evaluations" }));
    const evals = data.evaluations ?? [];
    if (evals.length === 0) {
      evalsSection.append(el("p", { className: "hint", textContent: "No completed independent evaluations yet." }));
    } else {
      const tableWrap = el("div", { className: "learning-table-wrap" });
      const table = el("table", { className: "learning-table" });
      const thead = el("thead");
      const htr = el("tr");
      for (const col of ["Evaluation", "Candidate", "Phase", "Samples", "Effect", "Decision", "Policy"]) {
        htr.append(el("th", { scope: "col", textContent: col }));
      }
      thead.append(htr);
      const tbody = el("tbody");
      for (const ev of evals) {
        const tr = el("tr");
        tr.append(
          noTranslate(el("td", { className: "learning-mono", textContent: ev.id })),
          noTranslate(el("td", { className: "learning-mono", textContent: ev.candidateID })),
          el("td", { textContent: ev.phase }),
          el("td", { className: "learning-mono tabular", textContent: `${ev.samplesCandidate}/${ev.samplesControl}` }),
          el("td", { className: "learning-mono tabular", textContent: `${pctFmt.format(ev.effectEstimate * 100)}%` }),
          el("td", { textContent: ev.decision }),
          noTranslate(el("td", { className: "learning-mono", textContent: shortSHA(ev.experimentPolicyHash) })),
        );
        tbody.append(tr);
      }
      table.append(thead, tbody);
      tableWrap.append(table);
      evalsSection.append(tableWrap);
    }
  };

  repoSelect.addEventListener("change", () => {
    filter.repo = repoSelect.value;
    confirmingPause = false;
    confirmingStopID = null;
    confirmingRollbackScope = null;
    document.title = filter.repo ? `${filter.repo} · Learning · Maku` : "Learning · Maku";
    syncFilterURL(filter);
    void load();
  });

  const onFilterChange = () => {
    filter.status = statusSel.value;
    filter.stage = stageSel.value;
    filter.scope = scopeSel.value;
    syncFilterURL(filter);
    void load();
  };
  statusSel.addEventListener("change", onFilterChange);
  stageSel.addEventListener("change", onFilterChange);
  scopeSel.addEventListener("change", onFilterChange);

  await Promise.all([
    fetchAvailableRepositories(get).then((repos) => {
      knownRepos = repos;
      syncRepoOptions(lastData?.repository || "");
    }),
    load(),
  ]);
}
