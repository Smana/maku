import { describe, expect, it, vi } from "vitest";
import { openRoom } from "../src/open-room";

const theme = { mode: "light" as const, cycle: () => "light" as const };
// A broker whose summary route answers these statuses in turn, the last one for good.
const broker = (...statuses: number[]) => vi.fn((url: string) => Promise.resolve(String(url).endsWith("/summary")
  ? new Response(JSON.stringify({ apiVersion: "summary/v1" }), { status: statuses.length > 1 ? statuses.shift() : statuses[0] })
  : new Response("{}", { status: 200 })));
const asked = (get: ReturnType<typeof broker>) => get.mock.calls.filter(([u]) => String(u).endsWith("/summary")).length;
const open = async (get: ReturnType<typeof broker>, mount: (g: typeof fetch) => void = () => {}) => {
  const app = document.createElement("div");
  const waits: number[] = [];
  await openRoom(app, "3kq7x2ma", theme, mount, get as unknown as typeof fetch, (ms) => { waits.push(ms); return Promise.resolve(); });
  return { app, waits };
};

describe("openRoom", () => {
  it("says a missing room once, inside the shell, and draws no room", async () => {
    const mount = vi.fn();
    const get = broker(404);
    const { app, waits } = await open(get, mount);
    expect(mount).not.toHaveBeenCalled();
    expect([asked(get), waits]).toEqual([3, [1000, 2000]]);
    expect(app.querySelector("header.page-header nav.primary-nav")).not.toBeNull();
    expect([...app.querySelectorAll("main .empty-state > *")].map((e) => e.textContent))
      .toEqual(["No such room", "It does not exist, or you cannot read it.", "See the rooms you can read"]);
    expect(document.title).toBe("No such room · Maku");
  });

  it("opens a room just created once its log row lands", async () => {
    const mount = vi.fn();
    await open(broker(404, 200), mount);
    expect(mount).toHaveBeenCalledOnce();
  });

  it("hands the summary it read to the page: one request, not two", async () => {
    const get = broker(200);
    let page!: typeof fetch;
    await open(get, (g) => { page = g; });
    const first = await page("/api/rooms/3kq7x2ma/summary");
    expect([await first.json(), asked(get)]).toEqual([{ apiVersion: "summary/v1" }, 1]);
    await page("/api/rooms/3kq7x2ma/summary");
    expect(asked(get)).toBe(2);
  });

  it.each([500, 503])("opens the room when the broker cannot say (%d): the page says why and retries", async (status) => {
    const mount = vi.fn();
    await open(broker(status), mount);
    expect(mount).toHaveBeenCalledOnce();
  });
});
