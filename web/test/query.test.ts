import { afterEach, describe, expect, it } from "vitest";
import { mountApprovalMemory } from "../src/approval-memory";
import { mountLessonsPage } from "../src/lessons";
import { readQuery, syncQuery } from "../src/query";
import { mountRoutineCatalog } from "../src/routine-catalog";
import { mountSettings } from "../src/settings";

afterEach(() => history.replaceState(null, "", "/"));

describe("syncQuery", () => {
  it("sets, removes the empty, keeps what it does not name, the hash and the history state", () => {
    history.replaceState({ back: 1 }, "", "/policies?theme=dark&q=old#run=x");
    syncQuery({ q: "a b", status: "", state: undefined });
    expect(location.pathname + location.search + location.hash).toBe("/policies?theme=dark&q=a+b#run=x");
    expect(history.state).toEqual({ back: 1 });
    expect([readQuery("q"), readQuery("status")]).toEqual(["a b", ""]);
    syncQuery({ q: "" });
    expect(location.search).toBe("?theme=dark");
  });
});

const answers = (byPath: Record<string, unknown>) => ((url: string) => {
  const hit = Object.keys(byPath).find((k) => String(url).startsWith(k));
  return Promise.resolve(new Response(JSON.stringify(hit ? byPath[hit] : {}), { status: 200 }));
}) as unknown as typeof fetch;

describe("a page's filters come back with its address", () => {
  it("approval memory", async () => {
    history.replaceState(null, "", "/policies/approval-memory?q=docs&status=active");
    const seen: string[] = [];
    const get = ((url: string) => { seen.push(String(url)); return Promise.resolve(new Response('{"grants":[]}', { status: 200 })); }) as unknown as typeof fetch;
    const root = document.createElement("main");
    mountApprovalMemory(root, get);
    expect(seen[0]).toBe("/api/approval-memory/grants?q=docs&status=active");
    const status = root.querySelector<HTMLSelectElement>('select[name="status"]')!;
    status.value = "";
    status.dispatchEvent(new Event("change"));
    expect(location.search).toBe("?q=docs");
  });

  it("the routine catalog", async () => {
    history.replaceState(null, "", "/routines/catalog?repo=acme%2Fweb&q=links");
    const app = document.createElement("div");
    const routine = (name: string) => ({ name, description: "", catalog: true, requires: [], egress: [], consumers: [], consumerCount: 0, breaker: {} });
    await mountRoutineCatalog(app, answers({ "/api/routines/catalog": { repositories: ["acme/api", "acme/web"], capabilities: [],
      routines: [routine("dead-links"), routine("renovate-red")], upkeepDailyUSD: 1, uiWrite: false } }));
    expect(app.querySelector<HTMLSelectElement>('select[name="targetRepository"]')?.value).toBe("acme/web");
    expect([...app.querySelectorAll<HTMLElement>(".routine-catalog-grid > *")].map((c) => c.hidden)).toEqual([false, true]);
    expect(location.search).toBe("?repo=acme%2Fweb&q=links");
  });

  it("evidence", async () => {
    history.replaceState(null, "", "/policies/evidence?status=live&q=docs");
    const app = document.createElement("div");
    await mountSettings(app, "/policies/evidence", answers({ "/api/policy/repositories": { repositories: [] } }));
    expect(app.querySelector<HTMLInputElement>('input[name="q"]')?.value).toBe("docs");
    expect(app.querySelector('button[data-status="live"]')?.getAttribute("aria-pressed")).toBe("true");
    app.querySelector<HTMLButtonElement>('button[data-status="all"]')!.click();
    expect(location.search).toBe("?q=docs");
  });

  it("learning", async () => {
    history.replaceState(null, "", "/learning?repo=acme/web&state=suspended");
    const app = document.createElement("div");
    await mountLessonsPage(app, answers({ "/api/lessons": { enabled: true, lessons: [], viewer: {} }, "/api/handoffs/repositories": { repositories: ["acme/web"] } }));
    const state = app.querySelector<HTMLSelectElement>('select[name="state"]')!;
    expect(state.value).toBe("suspended");
    state.value = "all";
    state.dispatchEvent(new Event("change"));
    expect(location.search).toBe("?repo=acme%2Fweb");
  });
});
