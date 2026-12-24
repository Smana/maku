// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { ruleFromQuery } from "../src/approval-memory";
import { decisionCounts, decisionCriterion, outcomeWords, recentDecisions, type Recent, type RecentDecision } from "../src/decisions";

const decision = (over: Partial<RecentDecision> = {}): RecentDecision => ({
  at: "2026-11-20T12:00:00Z", pullRequest: 42, head: "abc123", outcome: "human", policy: "docs", reason: "patch_too_large",
  rows: { counted: true, files: 2, maxFiles: 5, lines: 131, maxLines: 100 },
  commentURL: "https://github.com/Smana/docs/pull/42#issuecomment-1", ...over,
});
const recent = (decisions: RecentDecision[]): Recent => ({ repository: "Smana/docs", since: "2026-11-01", decisions });

describe("recent decisions", () => {
  it("puts the measured criterion and its limits in the decision row", () => {
    const table = recentDecisions(recent([decision()]), Date.parse("2026-11-21T12:00:00Z"));
    expect([...table.querySelectorAll("th")].map((x) => x.textContent)).toEqual(["Pull request", "Outcome", "Policy", "Deciding criterion", "When"]);
    expect(table.textContent).toContain("131 lines changed, limit 100");
    expect(table.textContent).toContain("2 files changed, limit 5");
    expect(table.textContent).toContain("Waited for a maintainer");
    expect(table.querySelector("a")?.getAttribute("href")).toBe("https://github.com/Smana/docs/pull/42#issuecomment-1");
    expect(table.querySelector("time")?.textContent).toBe("1 d ago");
  });

  it("says when a diff was not measured, and considers the other policy refusals", () => {
    const d = decision({ rows: { counted: false, files: 0, maxFiles: 0, lines: 0, maxLines: 0 }, reason: "diff_unreadable", considered: "docs-links:class_mismatch,deps:holdout_red" });
    expect(decisionCriterion(d)).toBe("a changed file could not be read, so the gate cannot prove the diff");
    expect(decisionCriterion({ ...d, reason: "no_policy_matched" })).toContain("docs-links: the diff is not the class the triage predicted");
    expect(recentDecisions(recent([d])).textContent).toContain("Waited for a maintainer");
  });

  it("uses the shared reason table for a shadow decision", () => {
    const d = decision({ outcome: "shadow", reason: "shadow_would_arm" });
    expect(outcomeWords(d)).toBe("Would merge");
    expect(decisionCriterion(d)).toBe("2 files and 131 lines changed; it would auto-merge, and the merge gate is in shadow");
  });

  it("counts each pull request once and limits the waiting count to seven days", () => {
    const now = Date.parse("2026-11-21T12:00:00Z");
    const counts = decisionCounts(recent([
      decision({ pullRequest: 1, outcome: "shadow", reason: "shadow_would_arm", at: "2026-11-20T12:00:00Z" }),
      decision({ pullRequest: 1, outcome: "human", reason: "patch_too_large", policy: "other", at: "2026-11-20T12:00:00Z" }),
      decision({ pullRequest: 2, outcome: "arm", reason: "clean", at: "2026-11-19T12:00:00Z" }),
      decision({ pullRequest: 3, outcome: "human", reason: "holdout_red", at: "2026-11-10T12:00:00Z" }),
      decision({ pullRequest: 4, outcome: "human", reason: "holdout_red", at: "2026-11-20T12:00:00Z" }),
    ]), now);
    expect(counts).toEqual({ automatic: 1, afterApproval: 0, wouldMerge: 1, waited: 1 });
  });

  // A live repository read "Merged on its own: 16" when a maintainer had approved all sixteen.
  it("counts a merge a maintainer approved apart from one the policy made alone", () => {
    const approved = Array.from({ length: 16 }, (_, i) => decision({ pullRequest: i + 1, outcome: "arm",
      reason: i % 2 ? "reentered_approved" : "maintainer_approved" }));
    expect(decisionCounts(recent(approved))).toMatchObject({ automatic: 0, afterApproval: 16 });
    expect(decisionCounts(recent([...approved, decision({ pullRequest: 99, outcome: "arm", reason: "clean" })])))
      .toMatchObject({ automatic: 1, afterApproval: 16 });
    expect(outcomeWords(approved[0])).toBe("Merged after approval");
    expect(outcomeWords(approved[1])).toBe("Merged after approval");
    expect(outcomeWords(decision({ outcome: "arm", reason: "clean" }))).toBe("Merged on its own");
    expect(outcomeWords(decision({ reason: "maintainer_approved" }))).toBe("Waited for a maintainer"); // it did not merge
  });

  const ruled = (table: HTMLElement) => [...table.querySelectorAll("tbody tr")].map((tr) => !!tr.querySelector("a.decision-rule-link"));

  it("links the policy class and wires Create approval rule for human-held decisions matching ruleFromQuery", () => {
    const table = recentDecisions(recent([
      decision({ pullRequest: 42, outcome: "human", policy: "docs" }),
      decision({ pullRequest: 43, outcome: "arm", policy: "docs", reason: "clean" }),
    ]), undefined, new Set(["docs"]));
    const rows = [...table.querySelectorAll("tbody tr")];
    expect(rows[0].children[2].querySelector("a")?.getAttribute("href")).toBe("/policies/Smana/docs#class-docs");
    const rule = rows[0].querySelector<HTMLAnchorElement>("a.decision-rule-link")!;
    expect(rule.textContent).toBe("Create approval rule");
    const href = rule.getAttribute("href")!;
    expect(href).toBe("/policies/approval-memory?repository=Smana%2Fdocs&class=docs&pr=42");
    expect(ruleFromQuery(href.slice(href.indexOf("?")))).toMatchObject({ repository: "Smana/docs", class: "docs", pullRequest: 42 });
    expect(ruled(table)).toEqual([true, false]);
  });

  // A rule only lets a live policy merge: anywhere else the link led to a form that saves nothing useful.
  it("offers a rule on a pull request's latest decision alone, under a named policy that is live now", () => {
    const at = (hour: number) => `2026-11-20T${hour}:00:00Z`;
    const table = recentDecisions(recent([
      decision({ pullRequest: 1, at: at(12), outcome: "arm", reason: "maintainer_approved" }), // decided since
      decision({ pullRequest: 1, at: at(11) }),
      decision({ pullRequest: 2, at: at(12), policy: "deps" }), // in shadow now
      decision({ pullRequest: 3, at: at(12), policy: "-" }), // no policy matched
      decision({ pullRequest: 4, at: at(10) }), // an older one listed first
      decision({ pullRequest: 4, at: at(12) }),
    ]), undefined, new Set(["docs"]));
    expect(ruled(table)).toEqual([false, false, false, false, false, true]);
    expect(table.querySelectorAll("tbody tr")[3].children[2].querySelector("a")).toBeNull(); // "-" is no policy's page
  });
  it("offers no rule while which policies are live is unknown", () => {
    expect(ruled(recentDecisions(recent([decision()])))).toEqual([false]);
  });
});
