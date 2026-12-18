// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { checksSummaryLine, renderEvidence } from "../src/evidence";
import { mountRunView, parseShotsHash } from "../src/runview";
import { changesSummary, type Evidence, type FlowNode, type Summary } from "../src/summary";

const summary = (evidence?: Evidence): Summary => ({
  apiVersion: "summary/v1",
  room: "3kq7x2ma",
  url: "https://rooms.example/r/3kq7x2ma",
  status: {
    phase: "AwaitingHuman",
    run: null,
    budget: null,
    pr: { number: 42, url: "https://github.com/acme/api/pull/42" },
    issue: null,
    lastVerdict: null,
    ...(evidence ? { evidence } : {}),
  },
  needsYou: [],
  actions: [],
  notes: { untrusted: true, items: [] },
  cursor: "seq:1",
});

const render = (s: Summary, onSelectShots?: (run: string) => void) => {
  const root = document.createElement("div");
  renderEvidence(root, s, onSelectShots);
  return root;
};

describe("the Evidence fold", () => {
  it("is absent without evidence", () => {
    expect(render(summary()).childElementCount).toBe(0);
  });

  it("renders checks counts, steps table, screenshots links, comment link, and disclaimer", () => {
    const onSelect = vi.fn();
    const root = render(summary({
      head: "a1b2c3d400000000000000000000000000000000",
      checks: {
        round: 1,
        seconds: 41.2,
        steps: [
          { name: "kustomize-build", result: "pass", seconds: 41, ci: "validate / kustomize" },
          { name: "docs-links", result: "skip", seconds: 0, ci: "validate / docs", reason: "not selected" },
        ],
      },
      shots: [{ run: "k3m5q7ra", count: 4 }],
      comment: "https://github.com/acme/api/pull/42#issuecomment-123",
    }), onSelect);

    const d = root.querySelector("details")!;
    expect(d.open).toBe(false);
    expect(d.dataset.block).toBe("evidence");
    expect(d.querySelector("summary")!.textContent).toBe("Evidence · checks 1 pass, 1 skip on a1b2c3d · 4 screenshots");
    expect(root.querySelector(".evidence-meta")!.textContent).toBe("Sandbox checks · round 1 · 41 s");

    const rows = [...root.querySelectorAll(".evidence-steps tbody tr")];
    expect(rows).toHaveLength(2);
    expect([...rows[0].querySelectorAll("td")].map((td) => td.textContent)).toEqual([
      "kustomize-build", "pass", "41 s", "validate / kustomize",
    ]);
    expect([...rows[1].querySelectorAll("td")].map((td) => td.textContent)).toEqual([
      "docs-links", "skip", "", "validate / docs (not selected)",
    ]);

    const shotLink = root.querySelector<HTMLAnchorElement>(".evidence-shots a")!;
    expect(shotLink.getAttribute("href")).toBe("#screenshots-k3m5q7ra");
    expect(shotLink.textContent).toBe("4 by k3m5q7ra");
    shotLink.click();
    expect(onSelect).toHaveBeenCalledWith("k3m5q7ra");

    const commentLink = root.querySelector<HTMLAnchorElement>(".evidence-comment a")!;
    expect(commentLink.href).toBe("https://github.com/acme/api/pull/42#issuecomment-123");
    expect(root.querySelector(".evidence-disclaimer")!.textContent).toBe("Evidence, not a gate: CI and the merge policy decide.");
  });

  // One duration rule (duration.ts span): "1 min", never "1.5 s", and nothing under a second.
  it.each([
    [1.5, "1 s"],
    [75, "1 min"],
    [0.4, ""],
  ])("says %s seconds as the shared span: %j", (seconds, want) => {
    const root = render(summary({ head: "a1b2c3d4", checks: { round: 2, seconds, steps: [{ name: "lint", result: "pass", seconds, ci: "lint" }] } }));
    expect(root.querySelector(".evidence-meta")!.textContent).toBe(want ? `Sandbox checks · round 2 · ${want}` : "Sandbox checks · round 2");
    expect(root.querySelectorAll(".evidence-steps tbody td")[2].textContent).toBe(want);
  });

  it("renders stale evidence and skipped checks", () => {
    const staleRoot = render(summary({
      head: "f9e8d7c600000000000000000000000000000000",
      stale: "the pull request head moved after the implementer's checks",
    }));
    expect(staleRoot.querySelector("summary")!.textContent).toBe("Evidence · checks stale on f9e8d7c");
    expect(staleRoot.querySelector(".evidence-stale")!.textContent).toBe("the pull request head moved after the implementer's checks");

    const skippedRoot = render(summary({
      head: "a1b2c3d400000000000000000000000000000000",
      checks: { round: 1, seconds: 0, skipped: "deadline" },
    }));
    expect(skippedRoot.querySelector("summary")!.textContent).toBe("Evidence · checks skipped (deadline) on a1b2c3d");
    expect(skippedRoot.querySelector(".evidence-skipped")!.textContent).toBe("Sandbox checks skipped (deadline) on a1b2c3d.");
  });

  it("stays open across refresh and keeps untrusted text inert", () => {
    const root = render(summary({
      head: "a1b2c3d400000000000000000000000000000000",
      checks: {
        round: 1,
        seconds: 1,
        steps: [{ name: "x", result: "skip", seconds: 0, ci: "<img src=x>", reason: "<b>bad</b>" }],
      },
      comment: "javascript:alert(1)",
    }));
    expect(root.querySelector("img, b")).toBeNull();
    expect(root.querySelector(".evidence-comment a")).toBeNull();
    expect(root.textContent).toContain("<img src=x>");

    root.querySelector("details")!.open = true;
    renderEvidence(root, summary({
      head: "a1b2c3d400000000000000000000000000000000",
      stale: "moved",
    }));
    expect(root.querySelector("details")!.open).toBe(true);
  });

  it("formats checksSummaryLine across states", () => {
    expect(checksSummaryLine({ shots: [{ run: "r1", count: 1 }] })).toBe("");
    expect(checksSummaryLine({
      head: "a1b2c3d400000000000000000000000000000000",
      checks: { round: 1, seconds: 5, steps: [{ name: "a", result: "fail", seconds: 2, ci: "ci/a" }, { name: "b", result: "timeout", seconds: 3, ci: "ci/b" }] },
    })).toBe("checks 1 fail, 1 timeout on a1b2c3d");
  });

  it("marks screenshot events as changing the summary", () => {
    expect(changesSummary({ v: 1, id: "e1", roomId: "r", seq: 1, ts: "", runId: "r1", origin: "harness", redactions: [], actor: { kind: "agent", id: "agent:r1" }, type: "screenshot", payload: {} })).toBe(true);
  });
});

describe("screenshots hash routing", () => {
  it("parses #screenshots and #screenshots-<run>", () => {
    expect(parseShotsHash("#screenshots")).toEqual({ reveal: true });
    expect(parseShotsHash("#screenshots-k3m5q7ra")).toEqual({ reveal: true, run: "k3m5q7ra" });
    expect(parseShotsHash("#run=k3m5q7ra")).toEqual({ reveal: false });
    expect(parseShotsHash("")).toEqual({ reveal: false });
  });

  it("opens the named run on #screenshots-<run> and loads its gallery", async () => {
    const prevHash = location.hash;
    history.replaceState(null, "", `${location.pathname}${location.search}#screenshots-r1`);
    try {
      const main = document.createElement("div");
      const chosen = vi.fn();
      const loadShots = vi.fn().mockResolvedValue([
        { run: "r1", n: 1, digest: "a".repeat(64), mime: "image/png", width: 100, height: 100, bytes: 10, source: "browser", at: "2026-12-09T00:00:00Z" },
      ]);
      const rv = mountRunView(main, {
        load: async () => [],
        views: () => ({ apply() {}, rowFor: () => undefined, counters() {} }),
        chosen,
        shots: { room: "room1", load: loadShots },
      });
      const nodes: FlowNode[] = [
        { run: "r1", persona: "implementer", role: "implementer", round: 1, fromSeq: 1, toSeq: 10, tools: { ok: 0, failed: 0 }, screenshots: 1 },
        { run: "r2", persona: "implementer", role: "implementer", round: 2, fromSeq: 11, toSeq: 20, tools: { ok: 0, failed: 0 }, screenshots: 2 },
      ];
      rv.set(nodes);
      await Promise.resolve();
      await Promise.resolve();
      expect(chosen).toHaveBeenCalledWith("r1");
      expect(loadShots).toHaveBeenCalledWith("r1");
    } finally {
      history.replaceState(null, "", `${location.pathname}${location.search}${prevHash}`);
    }
  });
});
