// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { absoluteTime } from "../src/format";
import { actionsFor, fetchGrants, type Grant, history, mountApprovalMemory, moveGrant, predicate, type Proposal,
  proposalView, ruleFromQuery } from "../src/approval-memory";

const grant: Grant = {
  id: "aaaaaaaaaaaaaaaaaaaaaaaaaa", version: 2, repository: "smana/cloud-native-ref", class: "docs-broad",
  files: ["docs/security/a\\.md"], policyHash: "0123456789ab", originPR: 42, createdBy: "smana",
  expiresAt: "2027-02-01T00:00:00Z", status: "active",
};

type Call = { path: string; init?: RequestInit };

// fake answers each path with its body and records the calls.
function fake(answers: Record<string, { status: number; body: unknown }>, calls: Call[] = []): typeof fetch {
  return (async (path: string, init?: RequestInit) => {
    calls.push({ path, init });
    const key = Object.keys(answers).find((k) => path.startsWith(k));
    const a = key ? answers[key] : { status: 404, body: {} };
    return new Response(JSON.stringify(a.body), { status: a.status });
  }) as unknown as typeof fetch;
}

const flush = () => new Promise((r) => setTimeout(r, 0));

afterEach(() => { vi.restoreAllMocks(); window.history.replaceState(null, "", "/"); });

// at opens the page on a decision's link; TIMELINE is that decision as the factory read it.
const at = (query: string) => window.history.replaceState(null, "", `/policies/approval-memory${query}`);
const LINK = "?repository=Smana%2FX&class=docs-broad&pr=12";
const TIMELINE = "/api/policy/repositories/Smana/X/decisions/12";
const timeline = (over: Record<string, unknown> = {}) => ({ status: 200, body: { repository: "Smana/X", pullRequest: 12, decisions: [
  { at: "2026-11-20T00:00:00Z", class: "docs-broad", verdict: "human", reason: "approval_required", resolved: "0123456789ab", approvalFiles: ["a.md"], ...over },
  { at: "2026-11-21T00:00:00Z", class: "docs-broad", verdict: "arm", reason: "maintainer_approved", resolved: "0123456789ab" }] } });

describe("approval memory", () => {
  it("offers what each status allows: revoked and disabled are for good", () => {
    expect(actionsFor("active")).toEqual(["renew", "revoke"]);
    expect(actionsFor("suspended")).toEqual(["reconfirm", "revoke"]);
    expect(actionsFor("expired")).toEqual(["renew", "revoke"]);
    expect(actionsFor("revoked")).toEqual([]);
    expect(actionsFor("disabled")).toEqual([]);
  });
  it("shows a grant's exact predicate", () => {
    expect(predicate(grant)).toBe("smana/cloud-native-ref · docs-broad · every caught file matches docs/security/a\\.md · policy 0123456789ab");
    expect(predicate({ ...grant, diffShape: "links-only" })).toContain(", diff shape links-only");
  });
  it("lists with the search and the status as the query", async () => {
    const calls: Call[] = [];
    const l = await fetchGrants("security", "active", fake({ "/api/approval-memory/grants": { status: 200, body: { grants: [grant] } } }, calls));
    expect(calls[0].path).toBe("/api/approval-memory/grants?q=security&status=active");
    expect(l.grants.map((g) => g.id)).toEqual([grant.id]);
    await fetchGrants("", "", fake({ "/api/approval-memory/grants": { status: 200, body: {} } }, calls));
    expect(calls[1].path).toBe("/api/approval-memory/grants");
  });
  it("names a refused action by the broker's bounded code, never its free text", async () => {
    const refused = fake({ "/api/approval-memory/grants/": { status: 403, body: { error: "repository_permission" } } });
    await expect(moveGrant(grant.id, "revoke", {}, refused)).rejects.toThrow("repository_permission");
    const odd = fake({ "/api/approval-memory/grants/": { status: 409, body: { error: "<b>not a code</b>" } } });
    await expect(moveGrant(grant.id, "renew", {}, odd)).rejects.toThrow("HTTP 409");
  });
  it("renders each grant as text, with its actions, and revokes on inline two-step confirmation", async () => {
    const calls: Call[] = [];
    const evil = { ...grant, id: "bbbbbbbbbbbbbbbbbbbbbbbbbb", createdBy: "<img src=x onerror=alert(1)>", status: "suspended" };
    const get = fake({
      "/api/approval-memory/grants/": { status: 200, body: { ...grant, status: "revoked" } },
      "/api/approval-memory/grants": { status: 200, body: { grants: [grant, evil] } },
    }, calls);
    const root = document.createElement("div");
    mountApprovalMemory(root, get);
    await flush();
    expect(root.querySelector("h1")).toBeNull();
    const search = root.querySelector<HTMLInputElement>('input[name="q"]')!;
    expect(search.getAttribute("aria-label")).toBe("Search rules");
    expect(search.spellcheck).toBe(false);
    expect(search.autocomplete).toBe("off");
    expect(root.querySelector('select[name="status"]')?.getAttribute("aria-label")).toBe("Filter by status");
    expect(root.querySelector('.grants-note[role="status"]')?.getAttribute("aria-live")).toBe("polite");

    const rows = root.querySelectorAll<HTMLLIElement>("li.grant");
    expect(rows.length).toBe(2);
    expect(root.querySelector("img")).toBeNull();
    expect(rows[1].textContent).toContain("<img src=x onerror=alert(1)>");
    expect(rows[0].querySelector(".grant-title")?.textContent).toBe("smana/cloud-native-ref \u00b7 docs-broad");
    expect(rows[0].querySelector('.state-pill[data-tone="ok"]')?.textContent).toBe("Active");
    expect(rows[1].querySelector('.state-pill[data-tone="warn"]')?.textContent).toBe("Suspended");
    expect([...rows[0].querySelectorAll("button")].map((b) => b.dataset.act)).toEqual(["renew", "history", "revoke"]);
    expect([...rows[0].querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Renew", "History", "Revoke"]);
    expect([...rows[1].querySelectorAll("button")].map((b) => b.dataset.act)).toEqual(["reconfirm", "history", "revoke"]);
    expect(rows[0].querySelector("button[data-act=revoke]")?.classList.contains("destructive")).toBe(true);
    expect(rows[0].querySelector("button[data-act=history]")?.getAttribute("aria-expanded")).toBe("false");
    expect(root.querySelector<HTMLAnchorElement>("a")!.getAttribute("href")).toBe("/api/approval-memory/export");

    // Inline two-step confirm (no window.confirm): first click arms, Cancel disarms without POST.
    const revoke = rows[0].querySelector<HTMLButtonElement>("button[data-act=revoke]")!;
    revoke.click();
    await flush();
    expect(revoke.textContent).toBe("Confirm revoke");
    expect(calls.some((c) => c.init?.method === "POST")).toBe(false);
    rows[0].querySelector<HTMLButtonElement>("button[data-act=revoke-cancel]")!.click();
    expect(revoke.textContent).toBe("Revoke");
    expect(calls.some((c) => c.init?.method === "POST")).toBe(false);

    // Arm again and confirm revoke.
    revoke.click();
    expect(revoke.textContent).toBe("Confirm revoke");
    revoke.click();
    await flush();
    await flush();
    const post = calls.find((c) => c.init?.method === "POST")!;
    expect(post.path).toBe(`/api/approval-memory/grants/${grant.id}/revoke`);
    expect(JSON.parse(String(post.init!.body))).toEqual({ version: 2 });
    expect(calls.filter((c) => c.path.startsWith("/api/approval-memory/grants?") || c.path === "/api/approval-memory/grants").length).toBe(2);
  });
  it("says a list may be short when access could not be verified, and says a refusal", async () => {
    const root = document.createElement("div");
    mountApprovalMemory(root, fake({ "/api/approval-memory/grants": { status: 200, body: { grants: [], unverified: true } } }));
    await flush();
    expect(root.querySelector(".grants-note")!.textContent).toContain("could not be verified");
    const down = document.createElement("div");
    mountApprovalMemory(down, fake({ "/api/approval-memory/grants": { status: 503, body: {} } }));
    await flush();
    expect(down.querySelector(".grants-note .notice")!.textContent).toBe("The rules are unavailable: 503.");
    expect(down.querySelector('.grants-note [data-act="retry"]')).not.toBeNull();
  });
  it("splits a grant's audit into its usage and its outcome", () => {
    const box = history({ grant, outside: [], events: [
      { event: "created", version: 1, actor: "smana", at: "2026-11-01T10:00:00Z" },
      { event: "used", version: 1, actor: "system:factory", pr: 51, head: "0123456789abcdef", at: "2026-11-02T10:00:00Z" },
      { event: "disabled", version: 1, actor: "system:factory", reason: "main_red", pr: 51, at: "2026-11-03T10:00:00Z" },
    ] });
    const [usage, outcome] = [...box.querySelectorAll("ul")].map((u) => u.textContent);
    expect(usage).toContain("used (v1) by system:factory on #51 at 0123456");
    expect(usage).not.toContain("disabled");
    expect(outcome).toContain("disabled (v1) by system:factory on #51: main_red");
    expect(history({ grant, outside: [], events: [] }).textContent).toContain("Never used.");
  });
  it("opens a grant's history on demand", async () => {
    const get = fake({
      [`/api/approval-memory/grants/${grant.id}`]: { status: 200, body: { grant, outside: [], events: [
        { event: "used", version: 2, actor: "system:factory", pr: 7, at: "2026-11-02T10:00:00Z" }] } },
      "/api/approval-memory/grants": { status: 200, body: { grants: [grant] } },
    });
    const root = document.createElement("div");
    mountApprovalMemory(root, get);
    await flush();
    const historyBtn = root.querySelector<HTMLButtonElement>("button[data-act=history]")!;
    expect(historyBtn.getAttribute("aria-expanded")).toBe("false");
    historyBtn.click();
    await flush();
    await flush();
    expect(historyBtn.getAttribute("aria-expanded")).toBe("true");
    expect(root.querySelector(".grant-history")!.textContent).toContain("used (v2) by system:factory on #7");
    historyBtn.click();
    expect(historyBtn.getAttribute("aria-expanded")).toBe("false");
    expect(root.querySelector(".grant-history")).toBeNull();
  });
  it("prefills merge and create rule from a decision's link", () => {
    expect(ruleFromQuery("?repository=smana/x&class=docs-broad&pr=12&policy=0123456789ab&file=a.md&file=b.md")).toEqual({
      repository: "smana/x", class: "docs-broad", pullRequest: 12, policyHash: "0123456789ab", caughtFiles: ["a.md", "b.md"] });
    expect(ruleFromQuery("?pr=-3").pullRequest).toBe(0);
  });
  it("prefills the class definition from the decision record's resolved= (B13), policy= kept one release", () => {
    expect(ruleFromQuery("?repository=smana/x&class=docs-broad&pr=12&resolved=abcdef012345").policyHash).toBe("abcdef012345");
    expect(ruleFromQuery("?resolved=abcdef012345&policy=0123456789ab").policyHash).toBe("abcdef012345");
  });
  it("shows the exact rule, the future pull requests it matches, what stays outside, expiry, revocation and merge once", () => {
    const p: Proposal = { predicate: { repository: "smana/x", class: "docs-broad", files: ["docs/a\\.md"], policyHash: "0123456789ab" },
      matches: "a future pull request of smana/x …", outside: ["the breaker and the daily caps"], expiresAt: "2027-02-06T00:00:00Z",
      revoke: "POST /api/approval-memory/grants/<id>/revoke, once saved", mergeOnce: "approve the pull request's head on GitHub" };
    const view = proposalView(p);
    const t = view.textContent!;
    const expectedDate = absoluteTime("2027-02-06T00:00:00Z");
    expect(view.querySelector("time")?.getAttribute("datetime")).toBe("2027-02-06T00:00:00Z");
    for (const want of ["every caught file matches docs/a\\.md", "Future pull requests it would match", "a future pull request of smana/x",
      "the breaker and the daily caps", `Expires ${expectedDate}`, "/revoke, once saved", "Merge once instead: approve"]) expect(t).toContain(want);
  });
  it("previews before it saves, then saves the previewed rule and lists it", async () => {
    const calls: Call[] = [];
    const prop = { predicate: { repository: "smana/x", class: "docs-broad", files: ["a\\.md"], policyHash: "0123456789ab" },
      matches: "m", outside: ["o"], expiresAt: "2027-02-06T00:00:00Z", revoke: "r", mergeOnce: "approve" };
    const get = fake({
      [TIMELINE]: timeline(),
      "/api/approval-memory/preview": { status: 200, body: prop },
      "/api/approval-memory/grants?": { status: 200, body: { grants: [] } },
      "/api/approval-memory/grants": { status: 201, body: { ...prop, grant } },
    }, calls);
    const root = document.createElement("div");
    at(LINK);
    mountApprovalMemory(root, get);
    await flush();
    const create = root.querySelector<HTMLButtonElement>("button[data-act=create]")!;
    expect(create.hidden).toBe(true);
    root.querySelector<HTMLButtonElement>("button[data-act=preview]")!.click();
    await flush();
    const preview = calls.find((c) => c.path === "/api/approval-memory/preview")!;
    expect(JSON.parse(String(preview.init!.body))).toEqual({ repository: "smana/x", class: "docs-broad", policyHash: "0123456789ab",
      pullRequest: 12, caughtFiles: ["a.md"], lifetimeDays: 90 });
    expect(root.querySelector(".rule-preview")!.textContent).toContain("before it is saved");
    expect(create.hidden).toBe(false);
    create.click();
    await flush();
    await flush();
    expect(calls.some((c) => c.path === "/api/approval-memory/grants" && c.init?.method === "POST")).toBe(true);
    expect(root.querySelector(".rule-preview")!.textContent).toContain("Rule saved: aaaaaaaa");
    // Saving merges nothing, and says so beside the way to do it.
    const saved = root.querySelector(".rule-saved")!;
    expect(saved.textContent).toBe("Rule saved. It does not merge #12: open the pull request ↗ to decide it.");
    expect(saved.querySelector("a")?.href).toBe("https://github.com/smana/x/pull/12");
    expect(root.querySelector(".rule h2")!.textContent).toBe("Save an approval as a rule");
    expect(root.textContent).not.toContain("Merge and create");
  });

  it("saves the request that was previewed, and hides Save rule after any edit until the next preview", async () => {
    const calls: Call[] = [];
    const prop = { predicate: { repository: "smana/x", class: "docs", files: ["a\\.md"], policyHash: "h" }, matches: "m", outside: [],
      expiresAt: "2027-02-06T00:00:00Z", revoke: "r", mergeOnce: "approve" };
    const root = document.createElement("div");
    at("?pr=12");
    mountApprovalMemory(root, fake({ "/api/approval-memory/preview": { status: 200, body: prop },
      "/api/approval-memory/grants?": { status: 200, body: { grants: [] } },
      "/api/approval-memory/grants": { status: 201, body: { ...prop, grant } } }, calls));
    await flush();
    const input = (name: string) => root.querySelector<HTMLInputElement>(`[name=${name}]`)!;
    const press = async (act: string) => { root.querySelector<HTMLButtonElement>(`button[data-act=${act}]`)!.click(); await flush(); await flush(); };
    const create = root.querySelector<HTMLButtonElement>("button[data-act=create]")!;
    expect(create.textContent).toBe("Save rule");
    input("repository").value = "smana/x"; input("pr").value = "12"; input("files").value = "a.md";
    await press("preview");
    for (const [name, type] of [["files", "input"], ["diffShape", "change"], ["lifetimeDays", "input"]]) {
      expect(create.hidden, name).toBe(false);
      input(name).dispatchEvent(new Event(type, { bubbles: true }));
      expect(create.hidden, name).toBe(true);
      expect(root.querySelector(".rule-out")!.textContent).toBe("The form changed: preview the rule again to save it.");
      await press("preview");
    }
    input("files").value = "b.md"; // set by a script, with no edit event: the previewed request is still what is sent
    await press("create");
    const sent = calls.find((c) => c.path === "/api/approval-memory/grants" && c.init?.method === "POST")!;
    expect(JSON.parse(String(sent.init!.body)).caughtFiles).toEqual(["a.md"]);
  });

  it("drops a preview answered after an edit", async () => {
    let answer!: (r: Response) => void;
    const get = (async (path: string) => path.endsWith("/preview") ? new Promise<Response>((res) => { answer = res; })
      : new Response(JSON.stringify({ grants: [] }))) as unknown as typeof fetch;
    const root = document.createElement("div");
    at("?pr=12");
    mountApprovalMemory(root, get);
    await flush();
    root.querySelector<HTMLButtonElement>("button[data-act=preview]")!.click();
    root.querySelector("[name=files]")!.dispatchEvent(new Event("input", { bubbles: true }));
    answer(new Response(JSON.stringify({ predicate: { repository: "o/r", class: "c", files: [], policyHash: "" }, matches: "", outside: [], expiresAt: "", revoke: "", mergeOnce: "" })));
    await flush(); await flush();
    expect(root.querySelector<HTMLButtonElement>("button[data-act=create]")!.hidden).toBe(true);
  });
  it("says why a preview was refused in plain English, wraps rule inputs in a form, and offers no save", async () => {
    const root = document.createElement("div");
    at("?pr=12");
    mountApprovalMemory(root, fake({ "/api/approval-memory/preview": { status: 403, body: { error: "repository_permission" } },
      "/api/approval-memory/grants": { status: 200, body: { grants: [] } } }));
    await flush();
    const ruleForm = root.querySelector("section.rule form");
    expect(ruleForm).not.toBeNull();
    expect(ruleForm?.querySelector<HTMLInputElement>('input[name="repository"]')?.spellcheck).toBe(false);
    expect(ruleForm?.querySelector<HTMLInputElement>('input[name="repository"]')?.autocomplete).toBe("off");
    root.querySelector<HTMLButtonElement>("button[data-act=preview]")!.click();
    await flush();
    expect(root.querySelector(".rule-out")!.textContent).toBe("No preview: Only a maintainer with write access to this repository may do this.");
    expect(root.querySelector<HTMLButtonElement>("button[data-act=create]")!.hidden).toBe(true);
  });

  it("debounces search input and discards out-of-order responses", async () => {
    vi.useFakeTimers();
    const pending: Array<{ q: string; resolve: (r: Response) => void }> = [];
    const get = ((path: string) => new Promise<Response>((resolve) => {
      if (!path.startsWith("/api/approval-memory/grants")) return; // the decisions, never answered here
      const q = new URL(path, "http://localhost").searchParams.get("q") ?? "";
      pending.push({ q, resolve });
    })) as unknown as typeof fetch;
    try {
      const root = document.createElement("div");
      mountApprovalMemory(root, get);
      // Resolve initial load
      pending.shift()!.resolve(new Response(JSON.stringify({ grants: [grant] }), { status: 200 }));
      await vi.advanceTimersByTimeAsync(0);

      const search = root.querySelector<HTMLInputElement>('input[name="q"]')!;
      search.value = "a";
      search.dispatchEvent(new Event("input"));
      await vi.advanceTimersByTimeAsync(100);
      expect(pending).toHaveLength(0); // still debouncing

      await vi.advanceTimersByTimeAsync(60);
      expect(pending).toHaveLength(1);
      expect(pending[0].q).toBe("a");

      search.value = "ab";
      search.dispatchEvent(new Event("input"));
      await vi.advanceTimersByTimeAsync(160);
      expect(pending).toHaveLength(2);
      expect(pending[1].q).toBe("ab");

      // Newer response ("ab") arrives first, older ("a") arrives second and must be discarded.
      const newer = { ...grant, id: "cccccccccccccccccccccccccc", class: "newer-class" };
      const stale = { ...grant, id: "dddddddddddddddddddddddddd", class: "stale-class" };
      pending[1].resolve(new Response(JSON.stringify({ grants: [newer] }), { status: 200 }));
      await vi.advanceTimersByTimeAsync(0);
      expect(root.querySelector("li.grant")?.textContent).toContain("newer-class");

      pending[0].resolve(new Response(JSON.stringify({ grants: [stale] }), { status: 200 }));
      await vi.advanceTimersByTimeAsync(0);
      expect(root.querySelector("li.grant")?.textContent).toContain("newer-class");
      expect(root.querySelector("li.grant")?.textContent).not.toContain("stale-class");
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("where a rule starts", () => {
  const REPOS = "/api/policy/repositories";
  const cls = (name: string, mode: string, clean = 0) => ({ class: name, source: "", mode, evidence: { clean, minimum: 5, bad: 0, drill: "none", eligible: false, blockers: ["below_minimum"], shadow: {}, outcomes: { merges: 0 } } });
  const report = (repository: string, ...classes: unknown[]) => ({ status: 200, body: { report: { repository, classes } } });
  const d = (pullRequest: number, day: number, over: Record<string, unknown> = {}) => ({ at: `2026-11-${day}T00:00:00Z`, pullRequest, head: "h", outcome: "human", policy: "docs",
    reason: "approval_required", rows: { counted: false }, commentURL: `https://github.com/o/live/pull/${pullRequest}`, ...over });
  const page = async (answers: Record<string, { status: number; body: unknown }>, calls: Call[] = []) => {
    const root = document.createElement("div");
    // The longest path first: fake answers by prefix.
    mountApprovalMemory(root, fake(Object.fromEntries(Object.entries(answers).sort((a, b) => b[0].length - a[0].length)), calls));
    await vi.waitFor(() => expect(root.querySelector(".rule-from .skeleton")).toBeNull());
    return root;
  };
  const none = { "/api/approval-memory/grants": { status: 200, body: { grants: [] } } };
  const live = {
    [REPOS]: { status: 200, body: { repositories: ["o/live", "o/shadow"] } },
    [`${REPOS}/o/live?`]: report("o/live", cls("docs", "live"), cls("deps", "shadow")),
    [`${REPOS}/o/shadow?`]: report("o/shadow", cls("docs", "shadow", 3)),
    [`${REPOS}/o/live/decisions`]: { status: 200, body: { repository: "o/live", since: "", decisions: [
      d(1, 10), // still waiting for its files
      d(2, 11), d(2, 12, { outcome: "arm", reason: "maintainer_approved" }), // approved since
      d(3, 13), d(3, 14, { reason: "patch_too_large" }), // held for something else now
      d(4, 15, { policy: "deps" }), d(5, 16, { reason: "file_protected" })] } },
  };

  it("lists the decisions a live policy left for their files, the newest first, each opening the form on it", async () => {
    const calls: Call[] = [];
    const root = await page({ ...none, ...live }, calls);
    expect([...root.querySelectorAll(".rule-start a.decision-rule-link")].map((a) => a.getAttribute("href"))).toEqual([
      "/policies/approval-memory?repository=o%2Flive&class=docs&pr=2", "/policies/approval-memory?repository=o%2Flive&class=docs&pr=1"]);
    expect(root.querySelector("form")).toBeNull();
    expect(root.textContent).toContain("No rule yet. A rule remembers an approval");
    expect(root.querySelector<HTMLElement>(".grants-filter")!.hidden).toBe(true); // nothing to search or export
    expect(calls.some((c) => c.path.startsWith(`${REPOS}/o/shadow/decisions`))).toBe(false);
  });

  it("without a live policy says nothing can be remembered, and which policy is closest", async () => {
    const root = await page({ ...none, [REPOS]: { status: 200, body: { repositories: ["o/shadow", "o/new"] } },
      [`${REPOS}/o/shadow?`]: report("o/shadow", cls("docs", "shadow", 3)), [`${REPOS}/o/new?`]: report("o/new", cls("deps", "shadow", 1)) });
    expect(root.querySelector(".empty-state h2")!.textContent).toBe("No live policy yet, so nothing can be remembered");
    const nearest = root.querySelector(".nearest-policy")!;
    expect(nearest.textContent).toBe("Closest to going live: docs on o/shadow. Needs 2 more decisions you agree with");
    expect(nearest.querySelector("a")!.getAttribute("href")).toBe("/policies/o/shadow#class-docs");
    expect(root.querySelector(".rule-start")).toBeNull();
  });

  it("does not call a policy missing when a repository could not be read", async () => {
    const root = await page({ ...none, [REPOS]: { status: 200, body: { repositories: ["o/down"] } }, [`${REPOS}/o/down?`]: { status: 503, body: {} } });
    expect(root.querySelector(".empty-state")).toBeNull();
    expect(root.textContent).toContain("The decisions of 1 repository could not be read.");
  });

  it("keeps the search and the export once a rule is saved", async () => {
    const root = await page({ "/api/approval-memory/grants": { status: 200, body: { grants: [grant] } }, ...live });
    expect(root.querySelector<HTMLElement>(".grants-filter")!.hidden).toBe(false);
    expect(root.textContent).not.toContain("No rule yet");
    expect(root.querySelectorAll(".rule-start")).toHaveLength(2);
  });
});

describe("the form a decision opens", () => {
  const value = (root: HTMLElement, name: string) => root.querySelector<HTMLInputElement>(`[name=${name}]`)!;
  const open = async (query: string, answer: { status: number; body: unknown }) => {
    at(query);
    const root = document.createElement("div");
    const calls: Call[] = [];
    mountApprovalMemory(root, fake({ [TIMELINE]: answer, "/api/approval-memory/grants": { status: 200, body: { grants: [] } } }, calls));
    await flush(); await flush();
    return { root, calls };
  };

  it("arrives filled in, with nothing to type from another page", async () => {
    const { root } = await open(LINK, timeline({ approvalFiles: ["docs/a.md", "docs/b.md"] }));
    expect(["repository", "class", "pr", "policy", "files"].map((n) => [value(root, n).value, value(root, n).readOnly])).toEqual([
      ["Smana/X", true], ["docs-broad", true], ["12", true], ["0123456789ab", true], ["docs/a.md\ndocs/b.md", true]]);
    expect(value(root, "lifetimeDays").readOnly).toBe(false);
    expect(root.querySelector(".rule-missing")).toBeNull();
    expect(root.querySelector(".rule-starts")).toBeNull();
  });

  it("takes a link that carries everything as it is, without reading the decision", async () => {
    const { root, calls } = await open(`${LINK}&resolved=abcdef012345&file=x.md`, timeline());
    expect([value(root, "policy").value, value(root, "files").value]).toEqual(["abcdef012345", "x.md"]);
    expect(calls.some((c) => c.path === TIMELINE)).toBe(false);
  });

  it("says what is missing, and lets it be written, when the files could not be read", async () => {
    for (const answer of [{ status: 503, body: {} }, timeline({ approvalFiles: undefined })]) {
      const { root } = await open(LINK, answer);
      expect(root.querySelector(".rule-missing")!.textContent).toContain("are not known: it did not wait for its files, they could not be read, or its policy has changed since");
      expect(value(root, "files").readOnly).toBe(false);
      expect(value(root, "repository").readOnly).toBe(true);
    }
  });
});
