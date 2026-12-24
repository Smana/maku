import { describe, expect, it } from "vitest";
import { mountRunSetup, runParts, type SetupIn } from "../src/run-setup";
import type { Summary } from "../src/summary";

const summary = (over: Partial<Summary["status"]> = {}, rest: Partial<Summary> = {}): Summary => ({
  apiVersion: "summary/v1", room: "3kq7x2ma", url: "https://rooms.example/r/3kq7x2ma",
  status: { phase: "Implementing", task: "agent-task-1", run: { id: "ikely2yk", role: "implementer", startedAt: "2026-10-04T14:00:02Z" },
    budget: null, pr: { number: 77, url: "https://github.com/o/r/pull/77" },
    issue: { number: 74, url: "https://github.com/o/r/issues/74", title: "Chat view" }, lastVerdict: null, ...over },
  needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:27", ...rest,
});
const snap = { roomId: "3kq7x2ma", phase: "Active", driver: "human:291847362183", driverEpoch: 3, dataClass: "internal",
  createdAt: "2026-10-04T13:00:00Z", runs: [{ id: "aaaaaaaa", role: "implementer", phase: "Running" }],
  you: { principal: "human:291847362183", role: "owner", approver: true, driver: true, webUI: true } };
const input = (over: Partial<SetupIn> = {}): SetupIn =>
  ({ roomId: "3kq7x2ma", snap, driver: snap.driver, summary: summary(), running: true, ...over });
const mount = (i: SetupIn = input()) => { const s = mountRunSetup(); document.body.replaceChildren(s.el); s.update(i); return s; };
const rowText = (s: { el: HTMLElement }, cls: string) => s.el.querySelector(`.${cls} .workflow-value`)?.textContent;
const linkTexts = (s: { el: HTMLElement }) => [...s.el.querySelectorAll(".rail-links li")].map((li) => li.textContent);

// The page's outline below its h1: the rail's blocks are h2s, their look unchanged.
describe("the run setup's headings", () => {
  it("heads the disclosure and the links with an h2 each", () => {
    const s = mount(input({ summary: summary({ issue: { number: 7, url: "https://github.com/a/b/issues/7", title: "t" } }) }));
    expect(s.el.querySelector("details.run-setup > summary > h2")?.textContent).toBe("Run setup");
    expect(s.el.querySelector(".rail-links h2")?.textContent).toBe("Links");
  });
});

describe("run setup", () => {
  it("is one disclosure, closed while a run is on and open when none is, the reader's toggle kept until the run starts or ends", () => {
    const s = mount();
    const d = s.el.querySelector<HTMLDetailsElement>("details.run-setup")!;
    expect(d.querySelector(":scope > summary")?.textContent).toBe("Run setup");
    expect(d.open).toBe(false);
    d.open = true; // the reader opens it
    s.update(input({ summary: summary({ budget: { usedTokens: 1, limitTokens: 10 } }) }));
    expect(d.open).toBe(true);
    s.update(input({ running: false }));
    expect(d.open).toBe(true);
    d.open = false;
    s.update(input({ running: false, dashboards: [] }));
    expect(d.open).toBe(false);
    s.update(input({ running: true }));
    expect(d.open).toBe(false);
    expect(mount(input({ running: false })).el.querySelector<HTMLDetailsElement>("details.run-setup")!.open).toBe(true);
  });
  it("holds the workflow card, the merge policy, the run, the data class, the driver, the skills and the lessons, in that order", () => {
    const s = mount(input({ summary: summary({ profile: { name: "standard", source: "repository", cohort: "" } }) }));
    const body = s.el.querySelector(".run-setup-body")!;
    expect([...body.children].map((c) => c.classList[0])).toEqual(["setup-workflow", "setup-policy", "workflow-head", "setup-skills", "setup-lessons"]);
    expect([s.profile, s.policy, s.skills, s.lessons].every((h) => body.contains(h))).toBe(true);
    expect(s.el.querySelector("details.run-setup > summary")?.textContent).toBe("Run setup · standard");
    expect([...s.el.querySelectorAll(".setup-facts .workflow-label")].map((l) => l.textContent)).toEqual(["Run", "Data", "Driven by"]);
    expect(s.el.firstElementChild).toBe(s.evidence);
  });
  it("names the run in mono, its model (its claim's) and effort (its harness's), the last run's when none is present", () => {
    const at = (over: Partial<Summary["status"]>) => runParts(summary(over).status);
    expect(at({ runModel: { run: "ikely2yk", model: "agent-default", effort: "high" } })).toEqual({ id: "ikely2yk", model: "agent-default", effort: "high", last: false });
    expect(at({ lastRunModel: { run: "ikely2yk", model: "agent-default", effort: "low" } })).toEqual({ id: "ikely2yk", model: "agent-default", effort: "low", last: false });
    expect(at({ runModel: { run: "zzzzzzzz", model: "agent-default" } })).toEqual({ id: "ikely2yk", model: undefined, effort: undefined, last: false });
    expect(at({ run: null, lastRunModel: { run: "w4ywisvv", model: "agent-default" } })).toEqual({ id: "w4ywisvv", model: "agent-default", effort: undefined, last: true });
    expect(at({ run: null })).toBeUndefined();
    const s = mount(input({ summary: summary({ runModel: { run: "ikely2yk", model: "agent-default", effort: "high" } }) }));
    expect(rowText(s, "setup-run")).toBe("ikely2yk · agent-default · high");
    const served = mount(input({ summary: summary({ runModel: { run: "ikely2yk", model: "agent-default", effort: "high" } },
      { runs: [{ id: "ikely2yk", role: "implementer", provenance: { servedModels: ["glm-5.3", "claude-haiku-4.5"] } }] }) }));
    expect(rowText(served, "setup-run")).toBe("ikely2yk · glm-5.3, claude-haiku-4.5 · high");
    expect(served.el.querySelector<HTMLElement>(".setup-run .run-model")!.title).toBe("asked for agent-default");
    expect(s.el.querySelector(".setup-run code.run-id")?.textContent).toBe("ikely2yk");
    const last = mount(input({ summary: summary({ run: null, lastRunModel: { run: "w4ywisvv", effort: "max" } }) }));
    expect(last.el.querySelector(".setup-run .workflow-label")?.textContent).toBe("Last run");
  });
  it("says the data class with what it allows, in words", () => {
    expect(rowText(mount(), "setup-data")).toBe("internal — the runs use self-hosted models only, with no egress");
    expect(rowText(mount(input({ snap: { ...snap, dataClass: "public" } })), "setup-data")).toBe("public — the runs may use external model providers");
  });
  // A cut id has the whole one beside it for assistive technology, never only in a tooltip.
  it("names the driver: you, the factory, a login, or a short id", () => {
    expect(rowText(mount(), "setup-driver")).toBe("you");
    expect(rowText(mount(input({ driver: "system:factory" })), "setup-driver")).toBe("the factory");
    const other = mount(input({ driver: "human:999999999999" }));
    expect(other.el.querySelector(".setup-driver .principal")?.textContent).toBe("9999…");
    expect(other.el.querySelector(".setup-driver .sr-only")?.textContent).toBe("human:999999999999");
    expect(rowText(mount(input({ driver: "human:999999999999", driverLogin: "lea" })), "setup-driver")).toBe("@lea");
  });
  it("puts agent-written facts in as text", () => {
    const evil = "<img src=x onerror=alert(1)>";
    const s = mount(input({ summary: summary({ run: { id: evil, role: "implementer" }, runModel: { run: evil, model: evil, effort: evil } }) }));
    expect(s.el.querySelector("img")).toBeNull();
    expect(rowText(s, "setup-run")).toContain(evil);
  });
});

describe("rail links", () => {
  const dashboards = [{ label: "Room", url: "https://g.example.com/d/r?var-room={room}" },
    { label: "Run", url: "https://g.example.com/d/x?var-run={run}" }, { label: "Task", url: "https://g.example.com/d/t?var-task={task}" },
    { label: "Life", url: "https://g.example.com/d/l?from={created}&to={ended}" }];
  it("is one fixed block, the issue, the PR and the dashboards, each opening in a new tab with no referrer", () => {
    const s = mount(input({ dashboards }));
    const box = s.el.querySelector<HTMLElement>("section.rail-links")!;
    expect(box.hidden).toBe(false);
    expect(box.querySelector("h2")?.textContent).toBe("Links");
    expect(box.getAttribute("aria-labelledby")).toBe(box.querySelector("h2")!.id);
    expect(linkTexts(s)).toEqual(["Issue #74 ↗", "PR #77 ↗", "Dashboards: Room ↗ · Run ↗ · Task ↗ · Life ↗"]);
    const hrefs = [...box.querySelectorAll("a")].map((a) => [a.getAttribute("href"), a.target, a.rel]);
    expect(hrefs).toEqual([
      ["https://github.com/o/r/issues/74", "_blank", "noopener noreferrer"], ["https://github.com/o/r/pull/77", "_blank", "noopener noreferrer"],
      ["https://g.example.com/d/r?var-room=3kq7x2ma", "_blank", "noopener noreferrer"], ["https://g.example.com/d/x?var-run=ikely2yk", "_blank", "noopener noreferrer"],
      ["https://g.example.com/d/t?var-task=agent-task-1", "_blank", "noopener noreferrer"],
      [`https://g.example.com/d/l?from=${Date.parse("2026-10-04T13:00:00Z")}&to=now`, "_blank", "noopener noreferrer"]]);
  });
  it("takes the last run from the run history, else the state frame, for a run link", () => {
    const run = (over: Partial<SetupIn>) => mount(input({ dashboards: [dashboards[1]], ...over })).el.querySelector(".link-dashboards a")?.getAttribute("href");
    expect(run({ summary: summary({ run: null }, { runs: [{ id: "bbbbbbbb", role: "reviewer" }] }) })).toBe("https://g.example.com/d/x?var-run=bbbbbbbb");
    expect(run({ summary: summary({ run: null }) })).toBe("https://g.example.com/d/x?var-run=aaaaaaaa");
  });
  it("links only https, and hides with nothing to link", () => {
    const s = mount(input({ summary: summary({ pr: { number: 7, url: "javascript:alert(1)" }, issue: { number: 3, url: "http://insecure.example/3" } }) }));
    expect([...s.el.querySelectorAll(".rail-links a")]).toHaveLength(0);
    expect(linkTexts(s)).toEqual(["Issue #3 (http://insecure.example/3)", "PR #7 (javascript:alert(1))"]);
    const none = mount(input({ summary: summary({ pr: null, issue: null }) }));
    expect(none.el.querySelector<HTMLElement>("section.rail-links")!.hidden).toBe(true);
  });
  it("links a routine-triggered room's routine when no workflow card holds it", () => {
    const s = mount(input({ summary: summary({ source: "routine", routine: "deps", repository: "o/r" }) }));
    expect(s.el.querySelector<HTMLAnchorElement>(".link-routine a")?.getAttribute("href")).toBe("/routines/o/r/deps");
    const carded = mount(input({ summary: summary({ source: "routine", routine: "deps", repository: "o/r", profile: { name: "standard", source: "schedule", cohort: "" } }) }));
    expect(carded.el.querySelector(".link-routine")).toBeNull();
  });
});
