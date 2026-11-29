// SPDX-License-Identifier: Apache-2.0

// @vitest-environment jsdom
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { mountLearning } from "../src/learning";
import { newTaskForm } from "../src/newtask";
import { mountLearningLink } from "../src/settingslink";

const sampleHome = {
  repository: "Smana/maku",
  mode: "assist",
  evolveReady: false,
  claims: [
    {
      id: "les_active_1",
      repository: "Smana/maku",
      scopeType: "repository",
      dataClass: "public",
      stage: "verify",
      role: "implementer",
      kind: "implementer_prevention",
      friction: "missing install schema sync",
      lesson: "Run task chart:check after schema edits.",
      contentSHA: "sha256:112233445566",
      status: "active",
      version: 2,
      createdAt: "2026-11-29T10:00:00Z",
      updatedAt: "2026-11-29T10:00:00Z",
    },
    {
      id: "les_quar_2",
      repository: "Smana/maku",
      scopeType: "repository",
      dataClass: "public",
      stage: "review",
      role: "reviewer",
      kind: "reviewer_precision",
      friction: "false positive",
      lesson: "Do not flag table-driven helpers.",
      contentSHA: "sha256:665544332211",
      status: "quarantined",
      version: 1,
      createdAt: "2026-11-29T11:00:00Z",
      updatedAt: "2026-11-29T11:00:00Z",
    },
  ],
  variants: [
    {
      scopeKey: "Smana/maku|charts|implementer",
      repository: "Smana/maku",
      currentSHA: "sha256:cur1234567890",
      previousSHA: "sha256:prev987654321",
      version: 2,
      updatedAt: "2026-11-29T12:00:00Z",
    },
  ],
  evaluations: [
    {
      id: "eval_9",
      candidateID: "les_active_1",
      phase: "canary",
      baselineSHA: "sha256:prev987654321",
      corpusVersion: "v1",
      experimentPolicyHash: "sha256:pol1234567890",
      primaryEndpoint: "human_rescue",
      samplesCandidate: 15,
      samplesControl: 15,
      effectEstimate: 0.30,
      ciLow: 0.08,
      ciHigh: 0.52,
      guardrailsPassed: true,
      adversarialPassed: true,
      decision: "promote",
      createdAt: "2026-11-29T12:00:00Z",
    },
  ],
  breakers: [
    {
      scopeKey: "Smana/maku|charts|implementer",
      repository: "Smana/maku",
      state: "healthy",
      rejectedStreak: 0,
      rollbackRate: 0,
      disputeRate: 0,
      updatedAt: "2026-11-29T12:00:00Z",
    },
  ],
  disputes: [],
  value: {
    windowDays: 30,
    humanRescueDelta: 0.22,
    flowDurationDeltaSec: -45,
    learningSpendUSD: 4.5,
    dailyBudgetUSD: 2.0,
    monthlyBudgetUSD: 30.0,
    cohortBiasDisclosure: "Visible canary cohort bias applies when maintainers inspect provenance.",
    baselineLabel: "current stable variant",
  },
};

afterEach(() => {
  document.body.innerHTML = "";
});

describe("Learning home", () => {
  it("renders separate benefit/spend axes, filters, confirmation-gated pause, and rollback", async () => {
    const app = document.createElement("div");
    document.body.append(app);
    const urls: string[] = [];
    const posted: unknown[] = [];
    const get = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      urls.push(url);
      if (url.startsWith("/api/learning/actions")) {
        const body = JSON.parse(String(init?.body ?? "{}"));
        posted.push(body);
        return new Response(JSON.stringify({
          action: body.action,
          repository: body.repository,
          targetID: body.targetID || "",
          resultStatus: "ok",
          containmentApplied: "applied",
        }), { status: 200 });
      }
      if (url.startsWith("/api/learning")) {
        return new Response(JSON.stringify(sampleHome), { status: 200 });
      }
      return new Response("{}", { status: 404 });
    }) as unknown as typeof fetch;

    await mountLearning(app, get, undefined, "?repo=Smana/maku");

    // Separate benefit vs spend axes + cohort bias disclosure.
    expect(app.querySelector('[data-axis="benefit"]')?.textContent).toContain("Human rescue delta: 22.0%");
    expect(app.querySelector('[data-axis="benefit"]')?.textContent).toContain("Visible canary cohort bias");
    expect(app.querySelector('[data-axis="spend"]')?.textContent).toContain("$4.50 spent");

    // Single H1 inside .page-header, no banned eyebrow above headings, responsive table wrapper.
    expect(app.querySelectorAll("h1")).toHaveLength(1);
    expect(app.querySelector(".page-header h1.page-title")?.textContent).toBe("Learning");
    expect(app.querySelector(".learning-home-head .eyebrow")).toBeNull();
    expect(app.querySelector(".learning-table-wrap .learning-table")).not.toBeNull();

    // Pause requires explicit two-step confirmation and can be cancelled cleanly.
    const pauseBtn = app.querySelector<HTMLButtonElement>('[data-learning-action="pause_learning"]')!;
    pauseBtn.click();
    expect(posted.length).toBe(0);
    const cancelBtn = app.querySelector<HTMLButtonElement>('[data-learning-action="cancel_pause"]')!;
    expect(cancelBtn).not.toBeNull();
    cancelBtn.click();
    expect(posted.length).toBe(0);
    expect(app.querySelector('[data-learning-action="cancel_pause"]')).toBeNull();

    app.querySelector<HTMLButtonElement>('[data-learning-action="pause_learning"]')!.click();
    const confirmBtn = app.querySelector<HTMLButtonElement>('[data-learning-action="pause_learning"]')!;
    expect(confirmBtn.textContent).toContain("Confirm pause");
    expect(confirmBtn.classList.contains("destructive")).toBe(true);
    confirmBtn.click();
    await vi.waitFor(() => expect(posted.length).toBe(1));
    expect(posted[0]).toMatchObject({ action: "pause_learning", confirmed: true });

    // Status filter refetches with query string and syncs URL.
    const replaceSpy = vi.spyOn(window.history, "replaceState");
    const statusSel = app.querySelector<HTMLSelectElement>('select[aria-label="Lesson status"]')!;
    statusSel.value = "quarantined";
    statusSel.dispatchEvent(new Event("change"));
    await vi.waitFor(() => {
      expect(urls.some((u) => u.includes("status=quarantined"))).toBe(true);
    });
    expect(replaceSpy).toHaveBeenCalled();
    expect(String(replaceSpy.mock.calls.at(-1)?.[2])).toContain("status=quarantined");
    replaceSpy.mockRestore();
  });

  it("matches header icon weight, dark-header contrast, and tiered reduced-motion rules", async () => {
    const host = document.createElement("div");
    const okFetch = vi.fn(async () => new Response("{}", { status: 200 })) as unknown as typeof fetch;
    const link = mountLearningLink(host, "/learning", okFetch);
    await vi.waitFor(() => expect(link.hidden).toBe(false));
    expect(link.querySelector('svg[aria-hidden="true"]')).not.toBeNull();

    const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
    expect(css).toMatch(/\.page-header \.learning-nav-link\s*\{[^}]*color:\s*var\(--brand-header-foreground\)/);
    expect(css).toMatch(/\.learning-drawer\s*\{[^}]*overscroll-behavior:\s*contain/);
    expect(css).toMatch(/@media\s*\(prefers-reduced-motion:\s*reduce\)\s*\{[^}]*\.learning-drawer-backdrop,\s*\.learning-drawer\s*\{\s*animation:\s*learning-fade-in\s+140ms\s+ease-out;/);
  });
});

describe("Start form without_recall option", () => {
  it("labels without_recall honestly and sends withoutRecall when checked", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    let startPayload: Record<string, unknown> | null = null;
    const get = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/handoffs/repositories") {
        return new Response(JSON.stringify({ repositories: ["Smana/maku"] }), { status: 200 });
      }
      if (url === "/api/handoffs") {
        return new Response(JSON.stringify({ id: "h1", ready: true }), { status: 200 });
      }
      if (url === "/api/handoffs/h1/check") {
        return new Response(JSON.stringify({
          id: "h1", hash: "sha256:abc", canStart: true, linked: true,
          repository: "Smana/maku", title: "Fix chart", body: "Body", workflow: "standard",
        }), { status: 200 });
      }
      if (url === "/api/handoffs/h1/start") {
        startPayload = JSON.parse(String(init?.body ?? "{}"));
        return new Response(JSON.stringify({ repository: "Smana/maku", issue: 99, url: "https://github.com/Smana/maku/issues/99" }), { status: 200 });
      }
      return new Response("{}", { status: 404 });
    }) as unknown as typeof fetch;

    host.append(newTaskForm(get, ["Smana/maku"]));
    await vi.waitFor(() => expect(host.querySelector("textarea")).not.toBeNull());

    const ta = host.querySelector<HTMLTextAreaElement>("textarea")!;
    ta.value = "Fix chart schema mismatch";
    host.querySelector<HTMLFormElement>("form")!.dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() => expect(host.querySelector('[data-learning-opt="without-recall"]')).not.toBeNull());
    const wrap = host.querySelector(".new-task-without-recall")!;
    expect(wrap.textContent).toContain("current factory variant");
    expect(wrap.textContent).toContain("not the pre-learning baseline");

    const cb = host.querySelector<HTMLInputElement>('[data-learning-opt="without-recall"]')!;
    cb.checked = true;
    host.querySelector<HTMLButtonElement>('[data-act="start-task"]')!.click();

    await vi.waitFor(() => expect(startPayload).not.toBeNull());
    expect(startPayload).toMatchObject({ hash: "sha256:abc", withoutRecall: true });
  });
});
