// SPDX-License-Identifier: Apache-2.0

// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { mountPersonalPreferencesPanel, renderNetValueSection } from "../src/learning-value";

afterEach(() => {
  document.body.innerHTML = "";
});

describe("learning net value & personal preferences UI", () => {
  it("renders human benefit and machine USD spend on separate axes with stratified families and cohort bias disclosure", () => {
    const sec = renderNetValueSection({
      windowDays: 30,
      baselineKind: "current_stable",
      baselineLabel: "current stable variant",
      featureLevelROI: false,
      cohortBiasDisclosure: "Canary developers could see their experiment arm in provenance.",
      confinedToSingleRepo: true,
      humanRescueDeltaAvg: 0.24,
      flowDurationDeltaSec: 120,
      totalDisputes: 1,
      totalRollbacks: 0,
      spend: { reflectionUSD: 1.1, replayUSD: 2.2, shadowUSD: 1.5, canaryUSD: 0.4, dailyCapUSD: 2.0, monthlyCapUSD: 30.0 },
      totalSpendUSD: 5.2,
      recommendation: "observe",
      recommendationReason: "benefit_confined_to_single_repository",
      families: [
        {
          repository: "Smana/maku",
          taskFamily: "charts",
          admittedTasks: 20,
          mergedRate: 0.9,
          rescueDeltaPerTask: 0.3,
          reviewRoundsDelta: 0.8,
          ciRoundsDelta: 0.6,
          workingSecondsDelta: 60,
          waitingSecondsDelta: 120,
          disputes: 1,
          rollbacks: 0,
          positiveBenefit: true,
        },
      ],
    });
    document.body.append(sec);

    expect(sec.querySelector('[data-axis="benefit"]')?.textContent).toContain("Rescue delta: 24.0%");
    expect(sec.querySelector('[data-axis="benefit"]')?.textContent).toContain("see their experiment arm");
    expect(sec.querySelector('[data-axis="benefit"]')?.textContent).toContain("single repository");
    expect(sec.querySelector('[data-axis="spend"]')?.textContent).toContain("$5.20 total");
    expect(sec.querySelector('[data-axis="spend"]')?.textContent).toContain("observe");
    expect(sec.querySelector(".learning-table-wrap .learning-table tbody tr")?.textContent).toContain("Smana/maku");
  });

  it("manages opt-in personal preferences and hard deletion without affecting shared repository state", async () => {
    const host = document.createElement("div");
    document.body.append(host);

    let optedIn = false;
    let prefs = [{ id: "pref_1", category: "output_verbosity", value: "concise" }];
    const calls: string[] = [];

    const get = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      calls.push(`${init?.method ?? "GET"} ${url}`);
      if (url === "/api/learning/personal") {
        return new Response(JSON.stringify({ optedIn, preferences: optedIn ? prefs : [] }), { status: 200 });
      }
      if (url === "/api/learning/personal/opt-in" && init?.method === "PUT") {
        const body = JSON.parse(String(init.body ?? "{}")) as { optedIn: boolean };
        optedIn = body.optedIn;
        return new Response(JSON.stringify({ optedIn }), { status: 200 });
      }
      if (url === "/api/learning/personal/preferences/all" && init?.method === "DELETE") {
        prefs = [];
        return new Response(JSON.stringify({ deleted: true }), { status: 200 });
      }
      return new Response("{}", { status: 404 });
    }) as unknown as typeof fetch;

    const ctl = mountPersonalPreferencesPanel(host, get);
    await ctl.refresh();

    expect(host.textContent).toContain("never change shared repository lessons");
    const optBtn = host.querySelector<HTMLButtonElement>('[data-personal-action="toggle-opt-in"]')!;
    expect(optBtn.textContent).toContain("Opt in");
    optBtn.click();
    await vi.waitFor(() => {
      expect(host.querySelector('[data-personal-action="delete-all"]')).not.toBeNull();
    });

    // Delete-all requires explicit two-step confirmation and supports cancel.
    host.querySelector<HTMLButtonElement>('[data-personal-action="delete-all"]')!.click();
    expect(calls).not.toContain("DELETE /api/learning/personal/preferences/all");
    host.querySelector<HTMLButtonElement>('[data-personal-action="cancel-delete-all"]')!.click();
    expect(host.querySelector('[data-personal-action="cancel-delete-all"]')).toBeNull();

    host.querySelector<HTMLButtonElement>('[data-personal-action="delete-all"]')!.click();
    host.querySelector<HTMLButtonElement>('[data-personal-action="delete-all"]')!.click();
    await vi.waitFor(() => {
      expect(calls).toContain("DELETE /api/learning/personal/preferences/all");
    });
  });
});
