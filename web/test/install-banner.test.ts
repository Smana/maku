import { describe, expect, it } from "vitest";
import { cachedCapabilities, fetchInstall, mountInstallBanner, renderInstallBanner } from "../src/install-banner";

const answer = (status: number, body: unknown) => (async (path: string) => {
  expect(path).toBe("/api/install");
  return new Response(JSON.stringify(body), { status });
}) as unknown as typeof fetch;

const line = (b: Element) => b.querySelector("summary")!.textContent;
const each = (b: Element) => [...b.querySelectorAll("li")].map((li) => li.textContent);

describe("the install banner", () => {
  it("is one folded line", () => {
    const b = renderInstallBanner(["db_single_replica"])!;
    expect(b.querySelector("details")!.open).toBe(false);
    expect(line(b)).toBe("1 install warning");
  });
  it("renders nothing for an empty list", () => {
    expect(renderInstallBanner([])).toBeNull();
    expect(renderInstallBanner(["not_a_code"])).toBeNull();
  });
  it("says the runs are not sandboxed under unsafeAllowRunc", () => {
    const b = renderInstallBanner(["unsafe_allow_runc"])!;
    expect(b.getAttribute("role")).toBe("status");
    expect(line(b)).toBe("1 install warning: use this install for demos only");
    expect(each(b)).toEqual(["Runs are not sandboxed: sandbox.unsafeAllowRunc is set."]);
  });
  it("names each unsafe setting once", () => {
    const b = renderInstallBanner(["unsafe_allow_runc", "network_policy_none", "shared_git_token"])!;
    expect(b.textContent).toContain("sandbox.unsafeAllowRunc");
    expect(b.textContent).toContain("network policies are off");
    expect(b.textContent).toContain("runController.gitSecret");
    expect(line(b)).toMatch(/^\d install warnings: use this install for demos only$/);
  });
  it("says the provider key sits in the sandbox under model.mode secret (v4 step 8, R4)", () => {
    const b = renderInstallBanner(["model_key_in_sandbox"])!;
    expect(each(b)).toEqual(["The model provider's key sits in every run's sandbox: runController.model.mode is secret."]);
  });
  it("says private code is served without its acknowledgement (D3), not demos only", () => {
    const b = renderInstallBanner(["private_code_unacknowledged"])!;
    expect(b.getAttribute("role")).toBe("status");
    expect(each(b).join()).toBe("A private repository is served without spec.privateCode.acknowledged: true. " +
      "That field states the code is sent to the configured models, which are usually SaaS. " +
      "Set it on the Repository: the next release refuses private code without it.");
  });
  it("keeps demos only for an isolation setting beside private code", () => {
    const b = renderInstallBanner(["private_code_unacknowledged", "unsafe_allow_runc"])!;
    expect(b.textContent).toContain("spec.privateCode.acknowledged");
    expect(line(b)).toMatch(/^\d install warnings: use this install for demos only$/);
  });
  it("shows Tier-1 bundled database notices without marking the install demo-only (v5 DB2, DB4)", () => {
    const b = renderInstallBanner(["db_single_replica", "db_backups_off"])!;
    expect(b.getAttribute("role")).toBe("status");
    expect(b.textContent).toContain("single bundled replica (Tier-1 Pilot)");
    expect(b.textContent).toContain("Scheduled backups are off");
    expect(b.textContent).not.toContain("demos only");
  });
  it("warns about unsigned chat approvals without marking the install demo-only (chat_unsigned_deputy)", () => {
    const b = renderInstallBanner(["chat_unsigned_deputy"])!;
    expect(b.getAttribute("role")).toBe("status");
    expect(each(b).join()).toBe("Chat push approvals run over an unsigned transport (allowUnsignedDecisions is set): " +
      "a compromised chat adapter could forge forge.push decisions. Switch to Events API mode or approve pushes in the Room UI.");
    expect(b.textContent).not.toContain("demos only");
  });
  it("warns about Substrate S3 shared snapshot role without marking the install demo-only (substrate_s3_shared_snapshot_role)", () => {
    const b = renderInstallBanner(["substrate_s3_shared_snapshot_role"])!;
    expect(b.getAttribute("role")).toBe("status");
    expect(b.textContent).toContain("Substrate S3/RustFS snapshots use the worker's shared role");
    expect(b.textContent).not.toContain("demos only");
  });
  it("is mounted above the page from GET /api/install", async () => {
    document.body.innerHTML = `<div id="app"></div>`;
    const app = document.getElementById("app")!;
    await mountInstallBanner(app, answer(200, { unsafe: ["unsafe_allow_runc"] }));
    const b = document.body.firstElementChild!;
    expect(b.getAttribute("role")).toBe("status");
    expect(b.nextElementSibling).toBe(app);
  });
  it("renders nothing when the list is empty or the fetch fails", async () => {
    for (const get of [answer(200, { unsafe: [] }), answer(503, {}), answer(401, {}), answer(200, { unsafe: "x" }),
      (async () => { throw new Error("offline"); }) as unknown as typeof fetch]) {
      document.body.innerHTML = `<div id="app"></div>`;
      await mountInstallBanner(document.getElementById("app")!, get);
      expect(document.querySelector(".banner-install")).toBeNull();
    }
  });
  it("coalesces concurrent fetchInstall probes sharing one fetch function", async () => {
    let calls = 0;
    const get = (async () => {
      calls++;
      return new Response(JSON.stringify({ unsafe: [], capabilities: { routines: true, policies: true, approvalMemory: false, learning: false } }), { status: 200 });
    }) as unknown as typeof fetch;
    const [a, b] = await Promise.all([fetchInstall(get), fetchInstall(get)]);
    expect(calls).toBe(1);
    expect(a?.capabilities?.routines).toBe(true);
    expect(b?.capabilities?.policies).toBe(true);
    // Sequential calls for the same fetch function reuse the resolved document-lifetime cache.
    const c = await fetchInstall(get);
    expect(calls).toBe(1);
    expect(c?.capabilities?.routines).toBe(true);
  });
  it("does not cache failed fetchInstall responses and isolates sessionStorage to real fetch", async () => {
    let calls = 0;
    const flaky = (async () => {
      calls++;
      if (calls === 1) return new Response("", { status: 503 });
      return new Response(JSON.stringify({ unsafe: [], capabilities: { routines: true } }), { status: 200 });
    }) as unknown as typeof fetch;
    expect(await fetchInstall(flaky)).toBeNull();
    expect((await fetchInstall(flaky))?.capabilities?.routines).toBe(true);
    expect(calls).toBe(2);
    // Mock fetch functions never read sessionStorage capabilities.
    expect(cachedCapabilities(flaky)).toBeNull();

    sessionStorage.clear();
    const origFetch = globalThis.fetch;
    const stubFetch = (async () =>
      new Response(JSON.stringify({ unsafe: [], capabilities: { routines: true, policies: true, learning: true } }), { status: 200 })) as unknown as typeof fetch;
    globalThis.fetch = stubFetch;
    try {
      expect(cachedCapabilities()).toBeNull();
      await fetchInstall();
      expect(cachedCapabilities()).toEqual({ routines: true, policies: true, learning: true });
    } finally {
      globalThis.fetch = origFetch;
      sessionStorage.clear();
    }
  });
});
