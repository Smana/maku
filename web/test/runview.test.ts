import { afterEach, describe, expect, it, vi } from "vitest";
import type { RoomEvent } from "../src/conn";
import { mountViews } from "../src/roomview";
import { maxRunEvents, mountRunView, mountScrollIndex, nodeAt } from "../src/runview";
import type { FlowNode } from "../src/summary";
import { popped } from "./fakes";

const node = (run: string, fromSeq: number, toSeq: number): FlowNode => ({ run, persona: "implementer", role: "implementer",
  round: 1, fromSeq, toSeq, tools: { ok: 0, failed: 0 } });

const ev = (seq: number, runId = "r-1"): RoomEvent => ({ v: 1, id: String(seq), seq, roomId: "3kq7x2ma", runId,
  actor: { kind: "agent", id: "agent:x" }, type: "message", origin: "bridge", ts: "2026-10-06T10:00:00Z", redactions: [],
  payload: { text: `m${seq}` } });

// A log of seqs 1..last, every event run r-1's unless the caller says otherwise.
const log = (last: number) => vi.fn(async (after: number, limit: number) => {
  const out: RoomEvent[] = [];
  for (let s = after + 1; s <= Math.min(last, after + limit); s++) out.push(ev(s));
  return out;
});

function setup(load = log(200), max?: number) {
  const main = document.createElement("main");
  mountViews(main);
  const chosen = vi.fn();
  const rv = mountRunView(main, { load, views: (el) => mountViews(el), chosen, max });
  const seqs = () => [...main.querySelectorAll<HTMLElement>(".run-view .view-chat [data-seq]")].map((r) => Number(r.dataset.seq));
  return { main, rv, load, chosen, seqs };
}

afterEach(() => history.replaceState(null, "", "/"));

describe("nodeAt", () => {
  const nodes = [node("a", 5, 10), node("b", 11, 0)];
  it.each([
    ["a seq inside the first node", 7, "a"],
    ["a seq of the live node", 40, "b"],
    ["a seq before any node", 3, undefined],
  ])("%s", (_, seq, want) => expect(nodeAt(nodes, seq)).toBe(want));

  it("a seq between two ranges is the node that started before it", () => {
    expect(nodeAt([node("a", 5, 10), node("b", 20, 30)], 15)).toBe("a");
  });

  it("a node with no range holds no seq", () => {
    expect(nodeAt([node("f", 0, 0)], 7)).toBeUndefined();
  });
});

describe("the run view", () => {
  it("select loads the run in a view of its own", async () => {
    const { main, rv, load, chosen, seqs } = setup();
    rv.set([node("r-1", 100, 130)]);
    await rv.select("r-1");
    expect(load).toHaveBeenCalledWith(99, 500);
    expect(seqs()).toEqual(Array.from({ length: 31 }, (_, i) => 100 + i));
    expect(main.querySelector("div.run-view")).not.toBeNull();
    for (const c of main.children) if (!c.classList.contains("run-view")) expect((c as HTMLElement).hidden).toBe(true);
    expect(location.hash).toBe("#run=r-1");
    expect(chosen).toHaveBeenLastCalledWith("r-1");
  });

  it("All runs returns", async () => {
    const { main, rv, chosen } = setup();
    rv.set([node("r-1", 100, 130)]);
    await rv.select("r-1");
    await popped(() => main.querySelector<HTMLElement>(".run-view-back")!.click());
    expect(main.querySelector("div.run-view")).toBeNull();
    expect(main.querySelector<HTMLElement>(".view-chat")!.hidden).toBe(false);
    expect(main.querySelector<HTMLElement>("details.raw-events")!.hidden).toBe(false);
    expect(location.hash).toBe("");
    expect(chosen).toHaveBeenLastCalledWith(undefined);
  });

  it("stops at the cap", async () => {
    const { main, rv, load, seqs } = setup(log(1300), 1000);
    rv.set([node("r-1", 1, 1300)]);
    await rv.select("r-1");
    expect(load).toHaveBeenCalledTimes(2);
    expect(seqs()).toHaveLength(1000);
    expect(main.querySelector(".run-view-note")!.textContent).toBe("Showing the first 1,000 events of this run");
  }, 30_000); // a thousand rows in jsdom: seconds, more on a busy machine

  it("the default cap is 2000", () => expect(maxRunEvents).toBe(2000));

  it("live events in the chosen run's range, whoever wrote them", async () => {
    const { rv, seqs } = setup(log(150));
    rv.set([node("r-1", 100, 0)]);
    await rv.select("r-1");
    const human: RoomEvent = { ...ev(152), runId: undefined, actor: { kind: "human", id: "human:a" } };
    rv.apply(ev(151));
    rv.apply(human);
    expect(seqs().slice(-2)).toEqual([151, 152]);
  });

  it("no live events past a closed run's toSeq", async () => {
    const { rv, seqs } = setup(log(150));
    rv.set([node("r-1", 100, 0)]);
    await rv.select("r-1");
    rv.set([node("r-1", 100, 151)]);
    rv.apply(ev(151));
    rv.apply(ev(152));
    expect(seqs().slice(-1)).toEqual([151]);
  });

  it("a run that ends during its load keeps the events it held", async () => {
    let release: (v: RoomEvent[]) => void = () => {};
    const load = vi.fn(() => new Promise<RoomEvent[]>((r) => { release = r; }));
    const { rv, seqs } = setup(load);
    rv.set([node("r-1", 100, 0)]);
    const done = rv.select("r-1");
    rv.apply(ev(151));
    rv.set([node("r-1", 100, 150)]);
    release(Array.from({ length: 51 }, (_, i) => ev(100 + i)));
    await done;
    expect(seqs().slice(-1)).toEqual([151]);
  });

  it("a run with no range in the log says so and loads nothing", async () => {
    const { main, rv, load } = setup();
    rv.set([node("r-f", 0, 0)]);
    await rv.select("r-f");
    expect(load).not.toHaveBeenCalled();
    expect(main.querySelector(".run-view-note")!.textContent).toBe("This run's events are not in this room's log");
  });

  it("a refetch drops the chosen run", async () => {
    const { main, rv, chosen } = setup();
    rv.set([node("r-1", 100, 130)]);
    await rv.select("r-1");
    rv.set([node("r-2", 140, 0)]);
    await vi.waitFor(() => expect(main.querySelector("div.run-view")).toBeNull());
    expect(chosen).toHaveBeenLastCalledWith(undefined);
  });

  it("the hash restores", async () => {
    history.replaceState(null, "", "/#run=r-1");
    const { rv, chosen, seqs } = setup();
    rv.set([node("r-1", 100, 130)]);
    await vi.waitFor(() => expect(seqs()).toHaveLength(31));
    expect(chosen).toHaveBeenLastCalledWith("r-1");
  });
});

// The run view opens below the room's other sections, so choosing a run must bring it into sight.
describe("bringing the run view into sight", () => {
  // jsdom has neither matchMedia nor scrollBy: each case installs its own.
  const motion = (reduce: boolean) => {
    window.matchMedia = vi.fn((q: string) => ({ matches: reduce && q.includes("reduce") }) as MediaQueryList);
  };

  // A page with a header pinned 60 px tall and the run view's bar 1600 px down the viewport.
  // reach is how far one scroll can go: the page may still be short.
  function onPage(load = log(200), reach = Infinity) {
    const s = setup(load);
    document.body.append(s.main);
    document.documentElement.style.setProperty("--header-h", "60px"); // pinned.ts: nothing, where the header scrolls away
    let at = 1600;
    const scrollBy = vi.fn((o: { top: number }) => { at -= Math.min(o.top, reach); });
    window.scrollBy = scrollBy as unknown as typeof window.scrollBy;
    const bar = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      return (this.classList.contains("run-view-bar") ? { top: at } : { top: 0, bottom: 0 }) as DOMRect;
    });
    return { ...s, scrollBy, cleanup: () => { document.documentElement.removeAttribute("style"); s.main.remove(); bar.mockRestore(); } };
  }

  afterEach(() => vi.restoreAllMocks());

  it("choosing a run scrolls its bar below the pinned header and focuses All runs", async () => {
    motion(false);
    const { main, rv, scrollBy, cleanup } = onPage();
    rv.set([node("r-1", 100, 130)]);
    await rv.select("r-1");
    expect(scrollBy).toHaveBeenCalledWith({ top: 1600 - 60 - 12, behavior: "smooth" });
    expect(document.activeElement).toBe(main.querySelector(".run-view-back"));
    cleanup();
  });

  it("under reduced motion the scroll jumps", async () => {
    motion(true);
    const { rv, scrollBy, cleanup } = onPage();
    rv.set([node("r-1", 100, 130)]);
    await rv.select("r-1");
    expect(scrollBy).toHaveBeenCalledWith({ top: 1528, behavior: "auto" });
    cleanup();
  });

  // Back returns to the room: the first run opened adds one entry, another run replaces it.
  it("opening a run adds one history entry, and Back closes it", async () => {
    const { main, rv, chosen } = setup();
    rv.set([node("r-1", 1, 9), node("r-2", 10, 19)]);
    const before = history.length;
    await rv.select("r-1");
    expect(history.length).toBe(before + 1);
    await rv.select("r-2");
    expect(history.length).toBe(before + 1);
    expect(location.hash).toBe("#run=r-2");
    await popped(() => history.back());
    expect(location.hash).toBe("");
    expect(main.querySelector(".run-view")).toBeNull();
    expect(chosen).toHaveBeenLastCalledWith(undefined);
    rv.dispose();
  });
  it("Forward opens the run again, and All runs goes back rather than on", async () => {
    const { main, rv } = setup();
    rv.set([node("r-1", 1, 9)]);
    await rv.select("r-1");
    await popped(() => main.querySelector<HTMLButtonElement>(".run-view-back")!.click());
    expect(main.querySelector(".run-view")).toBeNull();
    await popped(() => history.forward());
    expect(main.querySelector(".run-view-title")!.textContent).toContain("r-1");
    rv.dispose();
    history.replaceState(null, "", "/");
  });
  it("a link's own hash is not a run: it closes the one open and stays in the URL", async () => {
    const { main, rv } = setup();
    rv.set([node("r-1", 1, 9)]);
    await rv.select("r-1");
    history.pushState(null, "", "/#approval-x");
    dispatchEvent(new PopStateEvent("popstate"));
    expect(main.querySelector(".run-view")).toBeNull();
    expect(location.hash).toBe("#approval-x");
    rv.dispose();
  });

  it("a run restored from the hash is brought into sight too", async () => {
    motion(false);
    history.replaceState(null, "", "/#run=r-1");
    const { main, rv, scrollBy, seqs, cleanup } = onPage();
    rv.set([node("r-1", 100, 130)]);
    await vi.waitFor(() => expect(seqs()).toHaveLength(31));
    expect(scrollBy).toHaveBeenCalledTimes(1);
    expect(document.activeElement).toBe(main.querySelector(".run-view-back"));
    cleanup();
  });

  it("All runs scrolls nothing", async () => {
    motion(false);
    const { main, rv, scrollBy, cleanup } = onPage();
    rv.set([node("r-1", 100, 130)]);
    await rv.select("r-1");
    await popped(() => main.querySelector<HTMLElement>(".run-view-back")!.click());
    expect(scrollBy).toHaveBeenCalledTimes(1);
    cleanup();
  });

  it("scrolls again once the first events make the page long enough, unless the reader moved", async () => {
    motion(true);
    for (const [move, times] of [[false, 2], [true, 1]] as const) {
      history.replaceState(null, "", "/");
      const { rv, scrollBy, cleanup } = onPage(log(200), 400);
      rv.set([node("r-1", 100, 130)]);
      const opened = rv.select("r-1");
      expect(scrollBy).toHaveBeenCalledTimes(1);
      if (move) dispatchEvent(new Event("wheel"));
      await opened;
      expect(scrollBy).toHaveBeenCalledTimes(times);
      cleanup();
    }
  });
  it("Back puts the reader where they opened the run, the focus on what opened it", async () => {
    motion(false);
    const { main, rv, cleanup } = onPage();
    const row = document.body.appendChild(document.createElement("button"));
    const scrollTo = vi.spyOn(window, "scrollTo").mockImplementation(() => {});
    vi.stubGlobal("scrollY", 640);
    rv.set([node("r-1", 100, 130)]);
    row.focus();
    await rv.select("r-1");
    vi.stubGlobal("scrollY", 120);
    await popped(() => main.querySelector<HTMLElement>(".run-view-back")!.click());
    expect(scrollTo).toHaveBeenCalledWith(0, 640);
    expect(document.activeElement).toBe(row);
    scrollTo.mockRestore();
    vi.unstubAllGlobals();
    row.remove();
    cleanup();
  });

  it("opening for the screenshots leaves the scroll to the gallery", async () => {
    motion(false);
    const { rv, scrollBy, cleanup } = onPage();
    rv.set([node("r-1", 100, 130)]);
    await rv.select("r-1", true);
    expect(scrollBy).not.toHaveBeenCalled();
    cleanup();
  });
});

describe("the scroll index", () => {
  it("the scroll index marks the topmost visible row's node", () => {
    const chat = document.createElement("div");
    for (const s of [100, 120, 140]) {
      const row = document.createElement("div");
      row.dataset.seq = String(s);
      chat.append(row);
    }
    document.body.append(chat);
    let cb: IntersectionObserverCallback = () => {};
    const observed: Element[] = [];
    const mark = vi.fn();
    mountScrollIndex(chat, {
      nodes: () => [node("a", 90, 110), node("b", 111, 0)],
      mark,
      observe: (c) => { cb = c; return { observe: (el) => observed.push(el), unobserve: () => {}, disconnect: () => {} }; },
    });
    expect(observed).toHaveLength(3);
    const row = chat.querySelector('[data-seq="120"]')!;
    cb([{ target: row, isIntersecting: true } as unknown as IntersectionObserverEntry], {} as IntersectionObserver);
    expect(mark).toHaveBeenLastCalledWith("b");
    chat.remove();
  });

  it("a detached row is unobserved", () => {
    const chat = document.createElement("div");
    chat.innerHTML = '<div data-seq="5"></div>';
    document.body.append(chat);
    let cb: IntersectionObserverCallback = () => {};
    const unobserve = vi.fn();
    mountScrollIndex(chat, {
      nodes: () => [node("a", 1, 0)], mark: () => {},
      observe: (c) => { cb = c; return { observe: () => {}, unobserve, disconnect: () => {} }; },
    });
    const row = chat.querySelector('[data-seq="5"]')!;
    cb([{ target: row, isIntersecting: true } as unknown as IntersectionObserverEntry], {} as IntersectionObserver);
    row.remove();
    cb([], {} as IntersectionObserver);
    expect(unobserve).toHaveBeenCalledWith(row);
    chat.remove();
  });

  it("disconnect stops the observer", () => {
    const disconnect = vi.fn();
    const index = mountScrollIndex(document.createElement("div"), {
      nodes: () => [], mark: () => {}, observe: () => ({ observe: () => {}, unobserve: () => {}, disconnect }),
    });
    index.disconnect();
    expect(disconnect).toHaveBeenCalledOnce();
  });
});
