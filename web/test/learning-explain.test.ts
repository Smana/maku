// SPDX-License-Identifier: Apache-2.0

// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { mountRoomLearningProvenance } from "../src/learning-explain";

const sampleProvenance = {
  roomID: "3kq7x2ma",
  repository: "Smana/maku",
  mode: "assist",
  variantID: "var-01",
  variantSHA: "sha256:abcdef0123456789",
  variantLabel: "current stable",
  manifestSHA: "sha256:snap01",
  withoutRecall: false,
  fallbackBaseline: false,
  priorLessons: [
    {
      id: "les_chart_1",
      repository: "Smana/maku",
      scopeType: "repository",
      dataClass: "public",
      stage: "verify",
      role: "implementer",
      kind: "implementer_prevention",
      friction: "Schema edit missed embedded copy",
      lesson: "Run task chart:check <img src=x onerror=alert(1)> after schema edits.",
      verification: "task chart:check",
      contentSHA: "sha256:content01",
      status: "active",
      version: 2,
      createdAt: "2026-11-29T10:00:00Z",
      updatedAt: "2026-11-29T10:00:00Z",
    },
  ],
};

const sampleExplain = {
  claim: sampleProvenance.priorLessons[0],
  evidence: [
    {
      episodeID: "ep_1",
      relation: "supports",
      stage: "review",
      eventType: "human_review",
      actorStanding: "maintainer",
      correctiveAllowed: true,
      sourceRef: "pr#831",
      summary: "Sync embedded schema after helm schema edits.",
      scopedPaths: ["charts/maku/values.schema.json"],
    },
  ],
  evaluation: {
    id: "eval_1",
    candidateID: "les_chart_1",
    phase: "canary",
    baselineSHA: "sha256:base00",
    corpusVersion: "corpus_v1",
    experimentPolicyHash: "sha256:policy01",
    primaryEndpoint: "human_rescue",
    samplesCandidate: 20,
    samplesControl: 20,
    effectEstimate: 0.35,
    ciLow: 0.12,
    ciHigh: 0.58,
    guardrailsPassed: true,
    adversarialPassed: true,
    decision: "promote",
    createdAt: "2026-11-29T11:00:00Z",
  },
  diff: {
    scopeKey: "Smana/maku|charts|implementer",
    previousSHA: "sha256:prev00",
    currentSHA: "sha256:abcdef0123456789",
    summary: "Added active lesson les_chart_1 to charts verify recall.",
  },
  history: [
    {
      seq: 1,
      claimID: "les_chart_1",
      version: 1,
      status: "quarantined",
      contentSHA: "sha256:content01",
      lesson: sampleProvenance.priorLessons[0].lesson,
      actorRole: "learning_reflect",
      reasonCode: "salient_reflection",
      createdAt: "2026-11-29T09:00:00Z",
    },
  ],
  disputes: [],
};

function mockFetch() {
  const actions: unknown[] = [];
  const fn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (url.includes("/api/rooms/3kq7x2ma/learning")) {
      return new Response(JSON.stringify(sampleProvenance), { status: 200 });
    }
    if (url.includes("/api/learning/lessons/les_chart_1")) {
      return new Response(JSON.stringify(sampleExplain), { status: 200 });
    }
    if (url.includes("/api/learning/actions")) {
      const body = JSON.parse(String(init?.body ?? "{}"));
      actions.push(body);
      return new Response(JSON.stringify({
        action: body.action,
        repository: body.repository,
        targetID: body.targetID,
        disputeID: "disp_42",
        resultStatus: "disputed",
        containmentApplied: "immediate",
      }), { status: 200 });
    }
    return new Response("not found", { status: 404 });
  });
  return { fn: fn as unknown as typeof fetch, actions };
}

afterEach(() => {
  document.body.innerHTML = "";
});

describe("room inline provenance and 5-view drawer", () => {
  it("renders quiet affordances without touching room timeline and exposes all 5 views safely", async () => {
    const host = document.createElement("div");
    const chatTimeline = document.createElement("div");
    chatTimeline.className = "view-chat";
    document.body.append(host, chatTimeline);

    const { fn, actions } = mockFetch();
    const ctl = mountRoomLearningProvenance(host, "3kq7x2ma", fn);
    await ctl.refresh();

    // Zero optimizer messages added to room timeline.
    expect(chatTimeline.childElementCount).toBe(0);

    const lessonsBtn = host.querySelector<HTMLButtonElement>('[data-learning-affordance="prior-lessons"]')!;
    const variantBtn = host.querySelector<HTMLButtonElement>('[data-learning-affordance="factory-variant"]')!;
    expect(lessonsBtn.textContent).toBe("1 prior lesson");
    expect(variantBtn.textContent).toContain("factory variant var-01");
    expect(variantBtn.textContent).toContain("current stable");

    // Click affordance to open 5-view drawer.
    lessonsBtn.click();
    await vi.waitFor(() => {
      expect(document.querySelector(".learning-lesson-text")?.textContent).toContain("Run task chart:check");
    });

    // XSS proof: injected HTML string rendered as literal text, never an <img> element!
    expect(document.querySelector(".learning-drawer img")).toBeNull();
    expect(document.querySelector(".learning-lesson-text")?.textContent).toContain("<img src=x onerror=alert(1)>");

    // Verify all 5 tabs switch cleanly, keep ARIA panel linkage, and show no chain-of-thought.
    const panel = document.querySelector<HTMLElement>('[role="tabpanel"]')!;
    expect(document.querySelector(".learning-drawer-head .eyebrow")).toBeNull();
    expect(document.body.style.overflow).toBe("hidden");
    for (const tab of ["evidence", "evaluation", "diff", "history", "lesson"]) {
      const btn = document.querySelector<HTMLButtonElement>(`[data-tab="${tab}"]`)!;
      btn.click();
      expect(btn.getAttribute("aria-selected")).toBe("true");
      expect(btn.getAttribute("aria-controls")).toBe(panel.id);
      expect(panel.getAttribute("aria-labelledby")).toBe(btn.id);
    }

    // Home/End keyboard navigation on tabs.
    const lessonTab = document.querySelector<HTMLButtonElement>('[data-tab="lesson"]')!;
    lessonTab.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }));
    expect(document.querySelector('[data-tab="history"]')?.getAttribute("aria-selected")).toBe("true");
    document.querySelector<HTMLButtonElement>('[data-tab="history"]')!
      .dispatchEvent(new KeyboardEvent("keydown", { key: "Home", bubbles: true }));
    expect(lessonTab.getAttribute("aria-selected")).toBe("true");

    // Status renders as a toned .state-pill instead of flat unstyled text.
    const statusPill = document.querySelector<HTMLElement>('.learning-kv .state-pill[data-tone="ok"]');
    expect(statusPill).not.toBeNull();
    expect(statusPill?.textContent).toBe("active");

    // Technical tokens carry translate="no".
    expect(document.querySelector(".learning-code")?.getAttribute("translate")).toBe("no");

    // Focus trap wraps Shift+Tab from first focusable back to last inside dialog.
    const closeBtn = document.querySelector<HTMLButtonElement>(".learning-close")!;
    closeBtn.focus();
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", shiftKey: true }));
    expect(document.querySelector(".learning-drawer")?.contains(document.activeElement)).toBe(true);
    expect(document.activeElement).not.toBe(closeBtn);

    // Two-step scoped stop (with cancel) and undo.
    document.querySelector<HTMLButtonElement>('[data-learning-action="stop_lesson"]')!.click();
    expect(actions.length).toBe(0);
    expect(document.querySelector('[data-learning-action="stop_lesson"]')?.textContent).toBe("Confirm stop");
    document.querySelector<HTMLButtonElement>('[data-learning-action="cancel_stop"]')!.click();
    expect(document.querySelector('[data-learning-action="cancel_stop"]')).toBeNull();

    document.querySelector<HTMLButtonElement>('[data-learning-action="stop_lesson"]')!.click();
    document.querySelector<HTMLButtonElement>('[data-learning-action="stop_lesson"]')!.click();
    await vi.waitFor(() => {
      const undo = document.querySelector<HTMLButtonElement>('[data-learning-action="undo_dispute"]');
      expect(undo).not.toBeNull();
      expect(undo?.disabled).toBe(false);
    });
    expect(actions[0]).toMatchObject({ action: "stop_lesson", targetID: "les_chart_1" });

    document.querySelector<HTMLButtonElement>('[data-learning-action="undo_dispute"]')!.click();
    await vi.waitFor(() => {
      expect(actions.length).toBe(2);
      expect(document.querySelector<HTMLButtonElement>('[data-learning-action="rollback_adaptation"]')?.disabled).toBe(false);
    });
    expect(actions[1]).toMatchObject({ action: "undo_dispute", originalDisputeID: "disp_42" });

    // Roll back variant carries .destructive and requires two-step confirmation.
    const rbBtn = document.querySelector<HTMLButtonElement>('[data-learning-action="rollback_adaptation"]')!;
    expect(rbBtn.classList.contains("destructive")).toBe(true);
    rbBtn.click();
    expect(actions.length).toBe(2);
    expect(document.querySelector('[data-learning-action="rollback_adaptation"]')?.textContent).toBe("Confirm rollback");
    document.querySelector<HTMLButtonElement>('[data-learning-action="cancel_rollback"]')!.click();
    expect(document.querySelector('[data-learning-action="cancel_rollback"]')).toBeNull();

    document.querySelector<HTMLButtonElement>('[data-learning-action="rollback_adaptation"]')!.click();
    document.querySelector<HTMLButtonElement>('[data-learning-action="rollback_adaptation"]')!.click();
    await vi.waitFor(() => {
      expect(actions.length).toBe(3);
      expect(document.querySelector<HTMLButtonElement>('[data-learning-action="rollback_adaptation"]')?.disabled).toBe(false);
    });
    expect(actions[2]).toMatchObject({ action: "rollback_adaptation", scopeKey: "Smana/maku|charts|implementer" });

    // Escape closes drawer and restores body overflow.
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    expect(document.querySelector(".learning-drawer")).toBeNull();
    expect(document.body.style.overflow).toBe("");
  });

  it("disables action buttons while a containment request is in flight and disables empty variant affordance", async () => {
    const host = document.createElement("div");
    document.body.append(host);

    let resolveAction: ((r: Response) => void) | null = null;
    const fn = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes("/api/rooms/empty/learning")) {
        return new Response(JSON.stringify({ ...sampleProvenance, priorLessons: [] }), { status: 200 });
      }
      if (url.includes("/api/rooms/3kq7x2ma/learning")) {
        return new Response(JSON.stringify(sampleProvenance), { status: 200 });
      }
      if (url.includes("/api/learning/lessons/les_chart_1")) {
        return new Response(JSON.stringify(sampleExplain), { status: 200 });
      }
      if (url.includes("/api/learning/actions")) {
        return await new Promise<Response>((resolve) => {
          resolveAction = resolve;
        });
      }
      return new Response("not found", { status: 404 });
    }) as unknown as typeof fetch;

    const emptyCtl = mountRoomLearningProvenance(host, "empty", fn);
    await emptyCtl.refresh();
    expect(host.querySelector<HTMLButtonElement>('[data-learning-affordance="factory-variant"]')?.disabled).toBe(true);

    host.replaceChildren();
    const ctl = mountRoomLearningProvenance(host, "3kq7x2ma", fn);
    await ctl.refresh();
    host.querySelector<HTMLButtonElement>('[data-learning-affordance="prior-lessons"]')!.click();
    await vi.waitFor(() => {
      expect(document.querySelector('[data-learning-action="stop_lesson"]')).not.toBeNull();
    });

    // Arm then confirm stop_lesson -> buttons disable while request is in flight.
    document.querySelector<HTMLButtonElement>('[data-learning-action="stop_lesson"]')!.click();
    document.querySelector<HTMLButtonElement>('[data-learning-action="stop_lesson"]')!.click();
    expect(document.querySelector<HTMLButtonElement>('[data-learning-action="stop_lesson"]')?.disabled).toBe(true);

    resolveAction!(new Response(JSON.stringify({
      action: "stop_lesson",
      repository: "Smana/maku",
      targetID: "les_chart_1",
      disputeID: "disp_99",
      resultStatus: "disputed",
      containmentApplied: "immediate",
    }), { status: 200 }));
    await vi.waitFor(() => {
      expect(document.querySelector<HTMLButtonElement>('[data-learning-action="stop_lesson"]')?.disabled).toBe(false);
    });
  });
});
