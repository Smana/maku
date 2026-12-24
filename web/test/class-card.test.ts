// SPDX-License-Identifier: Apache-2.0

import { blockerLine } from "../src/promote-blockers";
import { describe, expect, it, vi } from "vitest";
import { classCard, evidenceBar, READING, showProposal } from "../src/class-card";
import { absoluteTime } from "../src/format";
import { boundPage } from "./bound-fixture";
import type { Evidence, RepositoryPage } from "../src/settings";

const ev = (over: Partial<Evidence> = {}): Evidence => ({
  shadow: { mergedUnchanged: 14, changed: 1, reverted: 0, autoMerged: 0, drill: 1, reviewers: [] },
  clean: 14, bad: 0, immature: 0, pending: 0, bound: 0.1, budget: 0.2, widen: false,
  ladder: [{ merges: 29, maxBad: 0, reached: false }, { merges: 46, maxBad: 1, reached: false }, { merges: 61, maxBad: 2, reached: false }],
  drill: "passed", minimum: 20, eligible: false, blockers: ["below_minimum"], ...over,
});
// The factory's sentence for docs in shadow (correctness signals CS7): the card prints it as sent.
const docsMeaning = { signal: "none", prose: true, lead: "Would merge without you when", checkedBy: "nothing: this is prose",
  text: "**Would merge without you when** an agent changes Markdown files and a reviewer approves. **Meaning checked by** nothing: this is prose." };
const DOCS_WORDS = "Would merge without you when an agent changes Markdown files and a reviewer approves. Meaning checked by nothing: this is prose.";
const page = (): RepositoryPage => ({
  report: { repository: "o/r", minimum: 20, readAt: "", factory: "aws-0", defaultBranch: "main", harnessProfiles: ["plain"], guardrails: {},
    policy: { factory: "aws-0" },
    classes: [{ class: "docs", source: "repository", mode: "shadow", evidence: ev(), meaning: docsMeaning }] },
  promotions: [], exceptions: [], you: { login: "me", maintainer: true, operator: false },
});
const ctx = (p = page()) => ({ page: p, get: fetch, say: document.createElement("p"), reload: () => {}, main: document.createElement("main") });

describe("a class card", () => {
  it("is one row, closed: the name, the mode, what it merges, its progress and its next step", () => {
    const c = classCard(page().report.classes[0], ctx());
    expect(c.id).toBe("class-docs");
    expect(c.querySelector("h3")?.textContent).toBe("docs");
    const badge = c.querySelector(".mode-badge")!;
    expect(badge.textContent).toBe("Shadow");
    expect(badge.getAttribute("data-mode")).toBe("shadow");
    expect(badge.getAttribute("title")).toBe("records what it would do, merges nothing");
    expect(c.querySelector(".class-intent")).toBeNull();
    const fold = c.querySelector<HTMLDetailsElement>(":scope > details")!;
    expect(fold.open).toBe(false);
    const row = fold.querySelector("summary")!;
    expect([...row.children].map((e) => e.className || e.tagName.toLowerCase())).toEqual(["h3", "mode-badge", "class-short", "class-progress", "step-words"]);
    expect(row.querySelector(".evidence-count")?.textContent).toBe("14 of 20");
    expect(row.querySelector(".step-words")?.textContent).toBe("Needs 6 more decisions you agree with");
    expect(row.querySelector("a, button")).toBeNull(); // the whole row is the control
    const order = [...c.querySelector(".class-body")!.children].map((e) => e.className || e.tagName.toLowerCase());
    expect(order.slice(0, 3)).toEqual(["policy-sentence", "evidence-progress", "policy-certainty"]);
    expect(c.querySelector("details.class-conditions")).toBeNull();
    expect(c.querySelector(".class-source")).toBeNull();
  });
  it("leads with the policy's sentence and a link to its definition", () => {
    const p = page();
    p.report.repositoryObject = "r";
    const card = classCard(p.report.classes[0], ctx(p));
    expect(card.querySelector(".policy-sentence")?.textContent).toBe(DOCS_WORDS);
    expect(card.querySelector(".class-summary")).toBeNull();
  });
  it("links a bound policy to its binding on the Edit tab", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.bindings = [{ name: "docs", parameters: { name: "docs", mode: "shadow" } }] as typeof p.report.bindings;
    const edit = () => [...classCard(p.report.classes[0], ctx(p)).querySelectorAll(".binding-policy a")].map((a) => a.getAttribute("href")).filter((h) => h?.includes("tab=edit"));
    expect(edit()).toEqual(["/policies/o/r?tab=edit#binding-docs"]);
    // Bound in the repository's own file, or not migrated: no editor row to go to.
    p.report.repositoryStatus = { status: { authority: "repository" } } as typeof p.report.repositoryStatus;
    expect(edit()).toEqual([]);
  });
  it("links the definition to the Policies page, not the legacy settings path", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.bindings = [{ name: "docs", parameters: { name: "docs", mode: "shadow" } }] as typeof p.report.bindings;
    const a = classCard(p.report.classes[0], ctx(p)).querySelector(".binding-policy a")!;
    expect(a.getAttribute("href")).toBe("/policies/policies/docs");
  });
  it("shows the badge as the bare word for each mode", () => {
    for (const [mode, word] of [["live", "Live"], ["shadow", "Shadow"], ["off", "Off"]]) {
      const p = page();
      p.report.classes[0].mode = mode;
      expect(classCard(p.report.classes[0], ctx(p)).querySelector(".mode-badge")?.textContent).toBe(word);
    }
  });
  it("uses the same plain sentence for a factory-defined policy and no per-card source", () => {
    const p = page();
    p.report.classes[0].source = "central";
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".policy-sentence")?.textContent).toBe(DOCS_WORDS);
    expect(c.querySelector(".class-source")).toBeNull();
    expect(c.querySelector("details.class-conditions")).toBeNull();
  });
  it("shows the evidence as progress toward the minimum, with the count in words", () => {
    const bar = evidenceBar(ev());
    expect(bar.getAttribute("role")).toBe("meter");
    expect(bar.getAttribute("aria-valuenow")).toBe("14");
    expect(bar.getAttribute("aria-valuemax")).toBe("20");
    expect(bar.textContent).toContain("14 of 20 agreed to promote");
  });
  it("shows promotion ETA at the last 28 days' pace, or zero-pace text", () => {
    const withETA = evidenceBar(ev({ clean: 3, minimum: 5, pace: 4, etaWeeks: 2 }));
    expect(withETA.querySelector(".evidence-count")?.textContent).toBe("3 of 5 agreed \u00b7 about 2 weeks at the last 28 days' pace");
    const oneWeek = evidenceBar(ev({ clean: 4, minimum: 5, pace: 4, etaWeeks: 1 }));
    expect(oneWeek.querySelector(".evidence-count")?.textContent).toBe("4 of 5 agreed \u00b7 about 1 week at the last 28 days' pace");
    const stalled = evidenceBar(ev({ clean: 3, minimum: 5, pace: 0 }));
    expect(stalled.querySelector(".evidence-count")?.textContent).toBe("3 of 5 agreed \u00b7 no agreed merge in 28 days");
    const met = evidenceBar(ev({ clean: 5, minimum: 5, pace: 0, eligible: true, blockers: [] }));
    expect(met.querySelector(".evidence-count")?.textContent).toBe("5 of 5 agreed to promote");
  });
  it("counts the decisions recorded past the minimum, and never fills a blocked bar", () => {
    const past = evidenceBar(ev({ clean: 21, eligible: true, blockers: [] }));
    expect(past.querySelector(".evidence-count")?.textContent).toBe("20 of 20 agreed (21 recorded)");
    expect(past.hasAttribute("data-blocked")).toBe(false);
    expect((past.querySelector(".evidence-fill") as HTMLElement).style.width).toBe("100%");
    const blocked = evidenceBar(ev({ clean: 25, eligible: false, blockers: ["no_drill"] }));
    expect(blocked.getAttribute("data-blocked")).toBe("true");
    expect((blocked.querySelector(".evidence-fill") as HTMLElement).style.width).toBe("95%");
  });
  it("offers no promotion nor exception while the class has a promotion open", () => {
    for (const [state, eligible] of [["requested", true], ["pr_opened", false]] as const) {
      const p = page();
      p.report.classes[0] = { ...p.report.classes[0], evidence: ev(eligible ? { clean: 20, eligible: true, blockers: [] } : {}),
        proposal: { path: ".github/maku.yaml", line: 3, file: "", editURL: "" } };
      p.promotions = [{ id: "p1", repository: "o/r", class: "docs", threshold: 20, requestedBy: "me", requestedAt: "2026-11-09", state }];
      const names = [...classCard(p.report.classes[0], ctx(p)).querySelectorAll("button")].map((b) => b.textContent);
      expect(names).not.toContain("Promote to live");
      expect(names).not.toContain("Ask an operator for an exception");
    }
  });
  it("leaves the page's one reading line alone, and offers no promotion meanwhile", () => {
    const p = page();
    delete p.report.classes[0].evidence;
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.textContent).not.toContain(READING);
    expect(c.querySelector(".evidence-reading")).toBeNull();
    expect([...c.querySelectorAll("button")].some((b) => b.textContent === "Promote to live")).toBe(false);
  });
  it("says a class added since the last read is still being read", () => {
    const p = page();
    p.report.evidenceAt = "2026-11-10T00:00:00Z";
    delete p.report.classes[0].evidence;
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".evidence-reading")?.textContent).toBe("Evidence for this policy is still being read.");
    expect([...c.querySelectorAll("button")].some((b) => b.textContent === "Promote to live")).toBe(false);
  });
  it("says nothing of promotions or exceptions the class does not have", () => {
    const c = classCard(page().report.classes[0], ctx());
    expect(c.querySelector("table")).toBeNull();
    expect(c.querySelector(".class-promotions")).toBeNull();
    expect(c.querySelector(".class-exceptions")).toBeNull();
    expect(c.textContent).not.toContain("No promotion requested");
    expect(c.textContent).not.toContain("adds no condition of its own");
  });
  it("lists the class's own promotion and exception inside it", () => {
    const p = page();
    p.promotions = [{ id: "p1", repository: "o/r", class: "docs", threshold: 20, requestedBy: "me", requestedAt: "2026-11-09", state: "pr_opened", pullRequest: 7 }];
    p.exceptions = [{ id: "e1", repository: "o/r", class: "docs", minimum: 12, justification: "low blast radius, docs only", requestedBy: "me", requestedAt: "2026-11-08", state: "approved" }];
    p.exceptions[0].expiresAt = "2026-12-08T09:00:00Z";
    const now = () => Date.parse("2026-11-10T00:00:00Z");
    const c = classCard(p.report.classes[0], { ...ctx(p), now });
    expect(c.textContent).toContain("Promotion requested by @me 1 d ago: pull request opened #7 ↗ (threshold 20)");
    expect(c.querySelector(".class-promotions time")?.getAttribute("datetime")).toBe("2026-11-09");
    const until = c.querySelector(".class-exceptions time")!;
    expect(c.querySelector(".class-exceptions")?.textContent).toContain(` until ${until.textContent}.`);
    expect(until.textContent).toBe(absoluteTime("2026-12-08T09:00:00Z"));
    expect(classCard(p.report.classes[0], { ...ctx(p), now: () => Date.parse("2027-01-01T00:00:00Z") }).querySelector(".class-exceptions")?.textContent)
      .toContain(", expired 23 d ago.");
    p.promotions[0] = { ...p.promotions[0], threshold: 12, exceptionId: "e1" };
    expect(classCard(p.report.classes[0], ctx(p)).textContent).toContain("pull request opened #7 ↗ (under exception e1, threshold 12)");
    expect(c.querySelector('a[href="https://github.com/o/r/pull/7"]')).not.toBeNull();
    expect(c.textContent).toContain("Exception: 12 agreed decisions instead of 20, approved");
  });
  it("shows a live class no bar and no promotion, its statistics folded", () => {
    const p = page();
    p.report.classes[0] = { class: "docs", source: "repository", mode: "live", unproposed: "not_shadow", evidence: ev({ clean: 40, eligible: true, blockers: [] }) };
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector('[role="meter"]')).toBeNull();
    expect(c.querySelector(":scope > .evidence-ladder")).toBeNull();
    expect(c.querySelector("details.policy-certainty .evidence-ladder")).not.toBeNull();
    expect([...c.querySelectorAll("button")].some((b) => b.textContent === "Promote to live")).toBe(false);
    expect(c.textContent).toContain("Live. 0 merged. 0 quiet. 0 wrong calls.");
    expect(c.querySelector(".evidence-detail")).not.toBeNull();
    expect(c.textContent).not.toContain("Not promotable");
    expect(c.querySelector(".class-actions")?.textContent).toBe("");
  });
  it("shows an off class no bar: one line, and no word on promotion", () => {
    const p = page();
    p.report.classes[0] = { class: "docs", source: "repository", mode: "off", unproposed: "not_shadow", evidence: ev({ clean: 0 }) };
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector('[role="meter"]')).toBeNull();
    expect(c.textContent).toContain("Off: no decisions recorded.");
    expect(c.textContent).not.toContain("Not promotable");
    expect(c.querySelector(".class-actions")?.textContent).toBe("");
  });
  it("writes eligibility as sentences, never bare codes", () => {
    const say = (e: Partial<Evidence>, over: Partial<RepositoryPage> = {}) => {
      const p = { ...page(), ...over };
      p.report.classes[0] = { class: "docs", source: "repository", mode: "shadow", evidence: ev(e) };
      return classCard(p.report.classes[0], ctx(p)).querySelector(".evidence-eligibility")?.textContent;
    };
    expect(say({ eligible: true, blockers: [] })).toBe("Eligible to promote: enough agreed decisions, rollback drill done.");
    expect(say({ clean: 4, bad: 1, blockers: ["below_minimum", "bad_outcome", "no_drill", "odd_one"] })).toBe("Blocks promotion:");
    const exceptions = [{ id: "e1", repository: "o/r", class: "docs", minimum: 12, justification: "x", requestedBy: "me", requestedAt: "", state: "approved", expiresAt: "2999-01-01T00:00:00Z" }] as RepositoryPage["exceptions"];
    expect(say({ clean: 14 }, { exceptions })).toBe("Eligible to promote under exception e1 (12 agreed decisions required).");
    // A binding refused live is promoted under no exception.
    expect(say({ clean: 14, refusal: "why", blockers: ["live_refused"] }, { exceptions })).toBe("Blocks promotion:");
    expect(say({ clean: 14, unread: [9], blockers: ["history_unread"] }, { exceptions })).toBe("Blocks promotion:");
  });
  // CS2: the blocker says what to add, and no exception lifts it.
  it("says what an unchecked policy needs, and keeps it blocked under an exception", () => {
    const p = page();
    p.report.classes[0] = { class: "docs", source: "repository", mode: "shadow", evidence: ev({ clean: 14, blockers: ["Unchecked"] }) };
    p.exceptions = [{ id: "e1", repository: "o/r", class: "docs", minimum: 12, justification: "x", requestedBy: "me", requestedAt: "", state: "approved", expiresAt: "2999-01-01T00:00:00Z" }] as RepositoryPage["exceptions"];
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".evidence-eligibility")?.textContent).toBe("Blocks promotion:");
    expect(c.querySelector(".promote-blockers li")?.textContent)
      .toBe("Nothing checks what these changes mean, so this policy cannot merge alone. Add a signal: require a plan and tests, or a shape.");
  });
  it("writes the track record in words, each part with its hover explanation", () => {
    const p = page();
    p.report.classes[0] = { class: "docs", source: "repository", mode: "shadow", evidence: ev({ clean: 4, bad: 1, immature: 2, bound: 0.751, drill: "none" }) };
    const d = classCard(p.report.classes[0], ctx(p)).querySelector(".evidence-detail")!;
    expect(d.textContent).toBe("4 of 20 agreed \u00b7 1 wrong call \u00b7 2 awaiting outcome \u00b7 worst-case wrong-call rate \u2264 75 % \u00b7 no rollback drill yet");
    const titles = [...d.querySelectorAll("span[title]")].map((s) => s.getAttribute("title"));
    expect(titles.join("|")).toContain("inside the monitor window");
    expect(titles.join("|")).toContain("Worst-case wrong-call rate \u2264 75 % at 95 % confidence");
    expect(d.textContent).not.toMatch(/bound|immature|widening/i);
  });
  it("says why a shadow class of a repository file cannot be proposed, in words", () => {
    const p = page();
    p.report.classes[0] = { class: "docs", source: "central", mode: "shadow", unproposed: "not_in_repository_policy", evidence: ev() };
    expect(classCard(p.report.classes[0], ctx(p)).querySelector(".class-actions")?.textContent)
      .toBe("Not promotable here: the policy is not declared in the repository's policy file.");
  });
  it("says a demoted class runs in shadow because an edit relaxed it, and offers its promotion when eligible", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository",
      classes: [{ name: "docs", mode: "live", accepted: true, reason: "relaxed", message: "maxModifiedLines raised or removed", liveClass: "{}" }] } };
    p.report.policy = { factory: "aws-0", mergePolicies: [{ name: "docs", mode: "live" }] };
    p.report.classes[0] = { class: "docs", source: "repository", mode: "shadow", reason: "relaxed", evidence: ev({ eligible: true, blockers: [] }),
      meaning: docsMeaning, proposal: { path: ".github/maku.yaml", line: 4, file: "", editURL: "" } };
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".mode-badge")?.textContent).toBe("Shadow");
    expect(c.querySelector(".class-demoted")?.textContent).toBe(
      "Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). Promote it to serve it live as written, or restore the version last served live in the file.");
    expect(c.querySelector(".promote-where")).toBeNull();
    expect(c.querySelector(".evidence-eligibility")?.textContent).toContain("Eligible to promote");
    const b = c.querySelector<HTMLButtonElement>("button.primary");
    expect(b?.textContent).toBe("Promote to live");
    expect(b?.disabled).toBe(false);
  });
  it("tells a demoted class maku cannot annotate only to restore the version served live, and offers no promotion", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository",
      classes: [{ name: "docs", mode: "live", accepted: true, reason: "relaxed", message: "maxModifiedLines raised or removed", liveClass: "{}" }] } };
    p.report.classes[0] = { class: "docs", source: "repository", mode: "shadow", reason: "relaxed", unproposed: "lift_refused",
      evidence: ev({ eligible: true, blockers: [] }), meaning: docsMeaning };
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".class-demoted")?.textContent).toBe(
      "Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). Restore the version last served live in the file.");
    expect(c.textContent).not.toContain("Promote to serve it live");
    expect(c.querySelector("button.primary")).toBeNull();
  });
  it("tells a class raised by hand, never served live, to be promoted, not to restore a version it never had", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository",
      classes: [{ name: "docs", mode: "live", accepted: true, reason: "relaxed", message: "never served live: promote it" }] } };
    const raised = { class: "docs", source: "repository", mode: "shadow", reason: "relaxed", evidence: ev({ eligible: true, blockers: [] }), meaning: docsMeaning };
    const text = (unproposed?: string) => {
      const c = classCard({ ...raised, unproposed }, ctx(p));
      expect(c.textContent).not.toContain("last served live");
      return c;
    };
    expect(text().querySelector(".class-demoted")?.textContent).toBe(
      "Demoted: no promotion covers this live policy as written (never served live: promote it). Promote it to serve it live as written.");
    const refused = text("lift_refused");
    expect(refused.querySelector(".class-demoted")?.textContent).toBe(
      "Demoted: no promotion covers this live policy as written (never served live: promote it). Set it back to mode: shadow in the file, then promote it.");
    expect(refused.querySelector(".class-actions")?.textContent).toBe(
      "Not promotable here: maku cannot annotate this policy's mode line safely; set it back to mode: shadow in the file, then promote it.");
  });
  it("says a demoted class with maku's promotion open runs in shadow until it merges, and offers no second one", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository",
      classes: [{ name: "docs", mode: "live", accepted: true, reason: "relaxed", message: "maxModifiedLines raised or removed" }],
      promotions: [{ class: "docs", kind: "lift", pullRequest: 94, branch: "factory/promote-docs-ba5e000", head: "c".repeat(40), want: "d".repeat(64),
        openedBy: "merger[bot]", openedAt: "2026-12-19T12:00:00Z", state: "open" }] } };
    p.report.classes[0] = { class: "docs", source: "repository", mode: "shadow", reason: "relaxed", evidence: ev({ eligible: true, blockers: [] }),
      meaning: docsMeaning, proposal: { path: ".github/maku.yaml", line: 4, file: "", editURL: "" } };
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".class-demoted")?.textContent).toBe(
      "Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). It runs in shadow until maku's promotion pull request is merged unchanged.");
    expect(c.querySelector(".promotion-intent")?.textContent).toBe("Pull request #94 open: merge it unchanged. ↗");
    expect(c.querySelector("button.primary")).toBeNull();
  });
  it("says a repository-held promotion opens a pull request, never to set mode: live by hand", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository" } };
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".promote-where")?.textContent).toBe(
      "Promotion opens a one-line pull request on this repository; merge it to take the policy live. Editing mode by hand runs it in shadow.");
    expect(c.textContent).not.toContain("set mode: live");
  });
  it("says how to promote only while no promotion pull request of maku's is open (R11)", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository", promotions: [
      { class: "docs", kind: "raise", pullRequest: 93, branch: "b", head: "c".repeat(40), want: "d".repeat(64), openedBy: "m[bot]",
        openedAt: "2026-12-19T12:00:00Z", state: "open" }] } };
    expect(classCard(p.report.classes[0], ctx(p)).querySelector(".promote-where")).toBeNull();
    p.report.repositoryStatus.status.promotions![0].state = "changed";
    expect(classCard(p.report.classes[0], ctx(p)).querySelector(".promote-where")).not.toBeNull();
    p.report.repositoryStatus.status.promotions![0].class = "other";
    p.report.repositoryStatus.status.promotions![0].state = "open";
    expect(classCard(p.report.classes[0], ctx(p)).querySelector(".promote-where")).not.toBeNull();
  });
  it.each<[string, string | undefined, string]>([
    ["open", undefined, "Pull request #93 open: merge it unchanged."],
    ["changed", undefined, "#93 changed after maku opened it: merging it will not promote. Close it and promote again."],
    ["class_changed", undefined, "#93 merged, but the policy changed on the default branch since: it runs in shadow. Promote again."],
    ["vetoed", "merged_by_other", "#93 was merged by someone who is not a maintainer here: the policy runs in shadow."],
    ["vetoed", "no_drill", "#93 merged but did not promote. No rollback drill on this repository yet."],
    ["vetoed", "Unchecked", "#93 merged but did not promote. Nothing checks what these changes mean, so this policy cannot merge alone."],
    ["vetoed", undefined, "#93 merged but did not promote."],
    ["vetoed", "brand_new_reason", "#93 merged but did not promote (brand_new_reason)."],
    ["recognized", undefined, "Live since #93."],
  ])("says the factory's promotion pull request in state %s (%s)", (state, reason, words) => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository", promotions: [
      { class: "docs", kind: "raise", pullRequest: 93, branch: "factory/promote-docs-ba5e000", head: "c".repeat(40), want: "d".repeat(64),
        openedBy: "merger[bot]", openedAt: "2026-12-19T12:00:00Z", state, ...(reason ? { reason } : {}) }] } };
    const line = classCard(p.report.classes[0], ctx(p)).querySelector(".promotion-intent");
    expect(line?.textContent).toBe(`${words} ↗`);
    expect(line?.querySelector("a")?.getAttribute("href")).toBe("https://github.com/o/r/pull/93");
  });
  it("shows no intent line before the pull request exists, nor for an unknown state, and never the branch", () => {
    const p = page();
    p.report.repositoryObject = "r";
    const intent = { class: "docs", kind: "raise", branch: "<img src=x onerror=alert(1)>", head: "c".repeat(40), want: "d".repeat(64),
      openedBy: "m[bot]", openedAt: "2026-12-19T12:00:00Z", state: "open" };
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository", promotions: [intent] } };
    let c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".promotion-intent")).toBeNull();
    expect(c.querySelector("img")).toBeNull();
    p.report.repositoryStatus.status.promotions = [{ ...intent, pullRequest: 5, state: "brand_new" }];
    c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".promotion-intent")).toBeNull();
    expect(c.textContent).not.toContain("onerror");
  });
  it("says a vetoed blocker without the class's evidence in words that need no count", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.classes[0] = { ...p.report.classes[0], evidence: undefined };
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository", promotions: [
      { class: "docs", kind: "raise", pullRequest: 93, branch: "b", head: "c".repeat(40), want: "d".repeat(64), openedBy: "m[bot]",
        openedAt: "2026-12-19T12:00:00Z", state: "vetoed", reason: "below_minimum" }] } };
    expect(classCard(p.report.classes[0], ctx(p)).querySelector(".promotion-intent")?.textContent)
      .toBe("#93 merged but did not promote. Needs more decisions you agree with. ↗");
  });
  it.each<[string, string | undefined, string | undefined]>([
    ["a repository-held class", "repository", undefined],
    ["a demoted class, whatever the authority reads", undefined, "relaxed"],
  ])("shows the promotion of %s with no pull request back as maku's to open, never a hand edit", async (_, authority, reason) => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: authority ? { authority } : {} };
    p.report.classes[0] = { ...p.report.classes[0], ...(reason ? { reason } : {}), evidence: ev({ eligible: true, blockers: [], clean: 20 }),
      proposal: { path: ".github/maku.yaml", line: 4, file: "mode: live\n", editURL: "" } };
    const get = (async () => new Response(JSON.stringify({ promotion: { id: "p1" }, proposal: p.report.classes[0].proposal }), { status: 201 })) as typeof fetch;
    const cx = { ...ctx(p), get };
    classCard(p.report.classes[0], cx).querySelector<HTMLButtonElement>("button.primary")!.click();
    await vi.waitFor(() => expect(cx.main.querySelector(".proposal")).not.toBeNull());
    expect(cx.main.querySelector(".proposal p")?.textContent).toBe(
      "The policy runs in shadow until a promotion pull request maku opens on .github/maku.yaml is merged unchanged. Editing mode by hand keeps it in shadow.");
    expect(cx.main.textContent).not.toMatch(/mode: shadow to mode: live|Flux/);
  });
  it("offers no second promotion while the factory's pull request is open", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.classes[0] = { ...p.report.classes[0], evidence: ev({ eligible: true, blockers: [], clean: 20 }),
      proposal: { path: ".github/maku.yaml", line: 4, file: "", editURL: "" } };
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository", promotions: [
      { class: "docs", kind: "raise", pullRequest: 93, branch: "b", head: "c".repeat(40), want: "d".repeat(64), openedBy: "m[bot]",
        openedAt: "2026-12-19T12:00:00Z", state: "open" }] } };
    expect(classCard(p.report.classes[0], ctx(p)).querySelector("button.primary")).toBeNull();
  });
  it("says a factory refusal's blockers, each with its next step, when Promote to live is refused", async () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository" } };
    p.report.classes[0] = { ...p.report.classes[0], evidence: ev({ eligible: true, blockers: [], clean: 20 }),
      proposal: { path: ".github/maku.yaml", line: 4, file: "", editURL: "" } };
    const get = (async () => new Response(JSON.stringify({ error: "not_eligible", blockers: ["no_drill"] }), { status: 409 })) as typeof fetch;
    const cx = { ...ctx(p), get };
    const b = classCard(p.report.classes[0], cx).querySelector<HTMLButtonElement>("button.primary")!;
    b.click();
    expect([b.textContent, b.getAttribute("aria-busy"), b.disabled]).toEqual(["Requesting\u2026", "true", true]);
    const result = b.nextElementSibling!;
    await vi.waitFor(() => expect(result.textContent).not.toBe(""));
    expect(result.textContent).toBe("Not eligible to promote: No rollback drill on this repository yet. " +
      "Run maku policy drill o/r#PR Copy on a merged pull request, with its number for PR, then merge the revert it opens.");
    expect(b.disabled).toBe(false);
  });
  it("shows a class's last decision from the Repository's status", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { classes: [{ name: "docs", mode: "shadow", accepted: true, lastDecision: "would_merge:clean", lastDecisionAt: "2026-11-10T00:00:00Z" }] } };
    const now = () => Date.parse("2026-11-10T03:00:00Z");
    const last = classCard(p.report.classes[0], { ...ctx(p), now }).querySelector(".class-last")!;
    expect(last.textContent).toBe("Last decision: would merge (nothing held it), 3 h ago");
    expect(last.querySelector("time")?.getAttribute("datetime")).toBe("2026-11-10T00:00:00Z");
    expect(last.querySelector("time")?.title).toBe(absoluteTime("2026-11-10T00:00:00Z"));
    for (const [at, words] of [["2026-11-10T02:59:30Z", "just now"], ["2026-11-10T02:15:00Z", "45 min ago"], ["2026-11-09T03:00:00Z", "1 d ago"], ["2026-11-01T00:00:00Z", "9 d ago"], ["not a time", "not a time"]]) {
      p.report.repositoryStatus.status.classes![0].lastDecisionAt = at;
      expect(classCard(p.report.classes[0], { ...ctx(p), now }).querySelector(".class-last time")?.textContent).toBe(words);
    }
    expect(classCard(page().report.classes[0], ctx()).querySelector(".class-last")).toBeNull();
  });
  it("counts a class eligible only under an approved exception as eligible, its bar not blocked", () => {
    const p = page();
    p.report.classes[0] = { class: "docs", source: "repository", mode: "shadow", evidence: ev({ clean: 14, eligible: false, blockers: ["below_minimum"] }) };
    p.exceptions = [{ id: "e1", repository: "o/r", class: "docs", minimum: 12, justification: "x", requestedBy: "me", requestedAt: "", state: "approved", expiresAt: "2999-01-01T00:00:00Z" }];
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".evidence-bar")?.hasAttribute("data-blocked")).toBe(false);
    expect(c.querySelector(".evidence-eligibility")?.textContent).toContain("exception e1");
    p.exceptions = [];
    expect(classCard(p.report.classes[0], ctx(p)).querySelector(".evidence-bar")?.getAttribute("data-blocked")).toBe("true");
  });

  // Correctness signals W5: progress names the judge of every number, live and in shadow.
  it("counts agreed, quiet and wrong calls, each with its judge", () => {
    const p = page();
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".evidence-progress")?.textContent).toBe("14 of 20 agreed: you merged or approved 14 unchanged, changed 1. 0 wrong calls. Rollback drill: done.");
    p.report.classes[0] = { class: "docs-links", source: "central", mode: "live", unproposed: "not_shadow",
      evidence: ev({ clean: 5, minimum: 5, eligible: true, blockers: [], outcomes: { merges: 34, conclusive: 34, bad: 0 } }),
      meaning: { signal: "links-only", prose: false, lead: "", checkedBy: "", text: "x" } };
    expect(classCard(p.report.classes[0], ctx(p)).querySelector(".evidence-live")?.textContent)
      .toBe("Live. 34 merged, all signal-checked by links-only. 34 quiet. 0 wrong calls.");
    // Twenty merges a maintainer made in shadow are not Maku's.
    p.report.classes[0].evidence = ev({ clean: 5, minimum: 5, outcomes: { merges: 21, conclusive: 21, bad: 0, alone: 1, unattended: { quiet: 1 } } });
    expect(classCard(p.report.classes[0], ctx(p)).querySelector(".evidence-live")?.textContent)
      .toBe("Live. 1 merged alone, all signal-checked by links-only. 1 quiet. 0 wrong calls.");
    p.report.classes[0].meaning = { signal: "none", prose: true, lead: "", checkedBy: "", text: "x" };
    p.report.classes[0].evidence = ev({ shadow: { mergedUnchanged: 4, changed: 0, reverted: 0, audited: 4, autoMerged: 0, drill: 0, reviewers: [] },
      outcomes: { merges: 20, conclusive: 19, bad: 1, alone: 16, unattended: { quiet: 15 } }, bad: 1 });
    expect(classCard(p.report.classes[0], ctx(p)).querySelector(".evidence-live")?.textContent)
      .toBe("Live. 16 merged alone, unchecked. 4 audited and agreed. 15 quiet. 1 wrong call.");
    // A factory that predates the two counts: what it merged, not "0 merged alone".
    p.report.classes[0].evidence = ev({ outcomes: { merges: 20, conclusive: 19, bad: 1 }, bad: 1 });
    expect(classCard(p.report.classes[0], ctx(p)).querySelector(".evidence-live")?.textContent)
      .toBe("Live. 20 merged, unchecked. 18 quiet. 1 wrong call.");
  });

  // A wrong call restarts the count: the card names it, links it, and shows the whole record beside.
  it("names and links the wrong call that restarted the count", () => {
    const p = page();
    p.report.classes[0].evidence = ev({ clean: 2, minimum: 5, bad: 1, wrong: { pullRequest: 412, kind: "changes_requested", at: "2026-10-10T00:00:00Z" },
      shadow: { ...ev().shadow, mergedUnchanged: 13, reverted: 1, closed: 2 } });
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".evidence-progress")?.textContent)
      .toBe("2 of 5 agreed since the wrong call on #412: in all, you merged or approved 14 unchanged, changed 1, closed 2. 1 wrong call. Rollback drill: done.");
    expect(c.querySelector(".evidence-wrong")?.textContent).toBe("Last wrong call: #412 ↗, a maintainer requested changes on the commit it would have merged.");
    expect(c.querySelector(".evidence-wrong a")?.getAttribute("href")).toBe("https://github.com/o/r/pull/412");
    expect(c.querySelector(".promote-blockers li")?.textContent)
      .toBe("Needs 3 more decisions you agree with: 2 of 5 agreed since the wrong call on #412. Merge unchanged the pull requests it would have merged.");
  });

  // CS6: a maintainer's factory/wrong restarts the count, and the merge is no longer one that was agreed to.
  it("says a maintainer reported the merge", () => {
    const p = page();
    p.report.classes[0].evidence = ev({ clean: 0, minimum: 5, bad: 1, wrong: { pullRequest: 7, kind: "reported", at: "2026-10-10T00:00:00Z" },
      shadow: { ...ev().shadow, mergedUnchanged: 13, reported: 1 } });
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".evidence-progress")?.textContent).toContain("you merged or approved 14 unchanged");
    expect(c.querySelector(".evidence-wrong")?.textContent).toBe("Last wrong call: #7 ↗, a maintainer reported it as wrong.");
  });

  // CS2: a held policy's file already says live, so the card says what to add instead.
  it("says what a held policy needs, and not to set mode: live", () => {
    const p = boundPage();
    p.report.classes[0] = { ...p.report.classes[0], mode: "shadow", reason: "Unchecked", unproposed: "unchecked", proposal: undefined };
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".promote-where")).toBeNull();
    expect(c.textContent).toContain("Not promotable here: nothing checks what its changes mean: require a plan and tests, or a diffShape, or keep every path to .md, .mdx, .adoc or .rst.");
  });

  // W6: a maintainer sees Promote disabled, one line per blocker with its next step.
  it("keeps Promote visible and disabled, and says why with the next step", () => {
    const p = page();
    p.report.classes[0] = { ...p.report.classes[0], proposal: { path: "f.yaml", line: 3, file: "", editURL: "" },
      evidence: ev({ clean: 7, bad: 1, drill: "none", blockers: ["below_minimum", "bad_outcome", "no_drill", "Unchecked"] }) };
    const c = classCard(p.report.classes[0], ctx(p));
    const promote = [...c.querySelectorAll("button")].find((b) => b.textContent === "Promote to live")!;
    expect(promote.disabled).toBe(true);
    const lines = [...c.querySelectorAll(".promote-blockers li")].map((li) => li.textContent);
    expect(lines).toEqual([
      "Needs 13 more decisions you agree with. Merge unchanged the pull requests it would have merged.",
      "1 wrong call among its recent merges. The count restarted after the last one: promote again once enough decisions agree.",
      "No rollback drill on this repository yet. Run maku policy drill o/r#PR Copy on a merged pull request, with its number for PR, then merge the revert it opens.",
      "Nothing checks what these changes mean, so this policy cannot merge alone. Add a signal: require a plan and tests, or a shape.",
    ]);
    // No exception lifts Unchecked; without it one is offered.
    const asks = (card: Element) => [...card.querySelectorAll("button")].some((b) => b.textContent === "Ask an operator for an exception");
    expect(asks(c)).toBe(false);
    p.report.classes[0].evidence = ev({ clean: 7, blockers: ["below_minimum"] });
    expect(asks(classCard(p.report.classes[0], ctx(p)))).toBe(true);
  });

  it("copies the proposed file, names exception inputs, and shows Requesting… in flight", async () => {
    vi.useFakeTimers();
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    try {
      const main = document.createElement("main");
      showProposal(main, { path: ".github/maku.yaml", line: 6, file: "mode: live\n", editURL: "" });
      const copy = [...main.querySelectorAll("button")].find((b) => b.textContent === "Copy the file")!;
      copy.click();
      await vi.advanceTimersByTimeAsync(0);
      expect(writeText).toHaveBeenCalledWith("mode: live\n");
      expect(copy.textContent).toBe("Copied");
    } finally {
      vi.useRealTimers();
    }

    const p = page();
    p.report.classes[0] = { ...p.report.classes[0], proposal: { path: "f.yaml", line: 3, file: "", editURL: "" },
      evidence: ev({ clean: 2, minimum: 5, blockers: ["below_minimum"] }) };
    const card = classCard(p.report.classes[0], ctx(p));
    [...card.querySelectorAll("button")].find((b) => b.textContent === "Ask an operator for an exception")!.click();
    // Below the policy's own minimum, not the repository's 20: the broker refuses 5 and above.
    expect(card.querySelector<HTMLInputElement>('input[name="minimum"]')?.max).toBe("4");
    expect(card.querySelector<HTMLTextAreaElement>('textarea[name="justification"]')).not.toBeNull();

    let resolvePromote!: (r: Response) => void;
    const p2 = page();
    p2.report.classes[0] = { ...p2.report.classes[0], proposal: { path: "f.yaml", line: 3, file: "", editURL: "" },
      evidence: ev({ clean: 20, eligible: true, blockers: [] }) };
    const card2 = classCard(p2.report.classes[0], { ...ctx(p2), get: (() => new Promise<Response>((r) => { resolvePromote = r; })) as typeof fetch });
    const promote = [...card2.querySelectorAll("button")].find((b) => b.textContent === "Promote to live")!;
    promote.click();
    expect(promote.disabled).toBe(true);
    expect(promote.textContent).toBe("Requesting\u2026");
    resolvePromote(new Response(JSON.stringify({ promotion: { id: "p1", pullRequestURL: "https://github.com/o/r/pull/1" }, proposal: p2.report.classes[0].proposal })));
  });

  it("never tells a repository-held class to edit mode by hand, nor that Flux applies it, when no pull request came back", () => {
    const main = document.createElement("main");
    showProposal(main, { path: ".github/maku.yaml", line: 4, file: "", editURL: "" }, "", true);
    const box = main.querySelector(".proposal")!;
    expect(box.querySelector("p")?.textContent).toBe(
      "The policy runs in shadow until a promotion pull request maku opens on .github/maku.yaml is merged unchanged. Editing mode by hand keeps it in shadow.");
    expect(box.textContent).not.toMatch(/mode: shadow to mode: live|Flux/);
    expect(box.querySelector("button")).toBeNull();
    expect(box.querySelector("pre")).toBeNull();
  });
});

describe("an adopted policy nothing checks", () => {
  it("is told to add a shape, having no plan or tests stage", () => {
    expect(blockerLine("Unchecked", undefined, { uncheckedStaysShadow: true, adopted: true }).next).toBe("Add a shape.");
  });
});
