// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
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

afterEach(() => { vi.restoreAllMocks(); });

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
    expect(search.getAttribute("aria-label")).toBe("Search grants");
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
    expect(down.querySelector(".grants-note .notice")!.textContent).toBe("The grants are unavailable: 503.");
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
    const expectedDate = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" }).format(new Date("2027-02-06T00:00:00Z"));
    expect(view.querySelector("time")?.getAttribute("datetime")).toBe("2027-02-06T00:00:00Z");
    for (const want of ["every caught file matches docs/a\\.md", "Future pull requests it would match", "a future pull request of smana/x",
      "the breaker and the daily caps", `Expires ${expectedDate}`, "/revoke, once saved", "Merge once instead: approve"]) expect(t).toContain(want);
  });
  it("previews before it saves, then saves the previewed rule and lists it", async () => {
    const calls: Call[] = [];
    const prop = { predicate: { repository: "smana/x", class: "docs-broad", files: ["a\\.md"], policyHash: "0123456789ab" },
      matches: "m", outside: ["o"], expiresAt: "2027-02-06T00:00:00Z", revoke: "r", mergeOnce: "approve" };
    const get = fake({
      "/api/approval-memory/preview": { status: 200, body: prop },
      "/api/approval-memory/grants?": { status: 200, body: { grants: [] } },
      "/api/approval-memory/grants": { status: 201, body: { ...prop, grant } },
    }, calls);
    const root = document.createElement("div");
    mountApprovalMemory(root, get);
    await flush();
    const set = (name: string, v: string) => { root.querySelector<HTMLInputElement>(`[name=${name}]`)!.value = v; };
    set("repository", "Smana/X"); set("class", "docs-broad"); set("pr", "12"); set("policy", "0123456789ab"); set("files", "a.md\n\n");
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
    expect(saved.textContent).toBe("Rule saved. It does not merge #12: open the pull request to decide it.");
    expect(saved.querySelector("a")?.href).toBe("https://github.com/smana/x/pull/12");
    expect(root.querySelector(".rule h2")!.textContent).toBe("Save an approval as a rule");
    expect(root.textContent).not.toContain("Merge and create");
  });

  it("saves the request that was previewed, and hides Save rule after any edit until the next preview", async () => {
    const calls: Call[] = [];
    const prop = { predicate: { repository: "smana/x", class: "docs", files: ["a\\.md"], policyHash: "h" }, matches: "m", outside: [],
      expiresAt: "2027-02-06T00:00:00Z", revoke: "r", mergeOnce: "approve" };
    const root = document.createElement("div");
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
