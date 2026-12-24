import { afterEach, describe, expect, it, vi } from "vitest";
import { nav } from "../src/api";
import { rowCells, sortRooms } from "../src/rooms-table";
import { listRooms, newRoomForm, RoomLog, type RoomRow } from "../src/view";

// What each row shows on its two lines, with the act of one that needs you.
const shown = (root: HTMLElement) => [...root.querySelectorAll(".room-row")].map((li) =>
  [li.querySelector(".task-link")!.textContent, ...[...li.querySelector(".room-meta")!.children].map((c) => c.textContent!.trim()), li.querySelector(".room-act")?.textContent].filter(Boolean));
const radio = (root: HTMLElement, value: string) => root.querySelector<HTMLInputElement>(`input[name="view"][value="${value}"]`)!;
const pick = (root: HTMLElement, name: string, value: string) => {
  const sel = root.querySelector<HTMLSelectElement>(`select[name="${name}"]`)!;
  sel.value = value;
  sel.dispatchEvent(new Event("change"));
};

const row = (text: string) => { const p = document.createElement("p"); p.textContent = text; return p; };

describe("RoomLog", () => {
  it("replaces a resent seq's row in place", () => {
    const el = document.createElement("main");
    const log = new RoomLog(el, 10);
    log.put(1, row("a"));
    log.put(2, row("b"));
    log.put(1, row("a2"));
    expect([...el.children].map((c) => c.textContent)).toEqual(["a2", "b"]);
  });
  it("inserts a resent seq it no longer holds in order, never at the end", () => {
    const el = document.createElement("main");
    const log = new RoomLog(el, 10);
    for (const s of [1, 3, 5]) log.put(s, row(String(s)));
    log.put(4, row("4"));
    log.put(2, row("2"));
    log.put(6, row("6"));
    expect([...el.children].map((c) => c.textContent)).toEqual(["1", "2", "3", "4", "5", "6"]);
  });
  it("keeps the newest rows up to its cap (review M2)", () => {
    const el = document.createElement("main");
    const log = new RoomLog(el, 3);
    for (let s = 1; s <= 5; s++) log.put(s, row(String(s)));
    expect([...el.children].map((c) => c.textContent)).toEqual(["3", "4", "5"]);
    log.put(2, row("late")); // a clamped resume resending a row already dropped
    expect([...el.children].map((c) => c.textContent)).toEqual(["3", "4", "5"]);
  });
});

describe("listRooms", () => {
  const app = () => document.createElement("div");
  it("says why when the list cannot be read, not a blank page (review M3)", async () => {
    for (const fail of [
      () => Promise.reject(new TypeError("Failed to fetch")),
      () => Promise.resolve(new Response("<html>sign in</html>", { status: 200 })),
      () => Promise.resolve(new Response("", { status: 503 })),
    ]) {
      const el = app();
      await listRooms(el, fail as typeof fetch);
      expect(el.textContent).toMatch(/^The room list is unavailable/);
    }
  });
  it("links each room", async () => {
    const el = app();
    const rows = [{ id: "3kq7x2ma", phase: "", owner: "human:1", driver: "", dataClass: "internal", lastSeq: 4 }];
    await listRooms(el, (() => Promise.resolve(new Response(JSON.stringify(rows)))) as typeof fetch);
    expect(el.querySelector(".room-row a")?.getAttribute("href")).toBe("/r/3kq7x2ma");
  });
  // #50: a row says which task it is, not only a random id; the title is text, never markup.
  it("names the issue, title, task phase, PR and the act that waits for you", async () => {
    const el = app();
    const rows = [
      { id: "yacoriey", phase: "Idle", owner: "system:factory", driver: "", dataClass: "internal", lastSeq: 70, repository: "Smana/a",
        issue: 2266, title: "<img src=x onerror=alert(1)>", task: "Reviewing", pr: 2267, needsYou: 2 },
      { id: "d66mo4b4", phase: "Idle", owner: "human:1", driver: "", dataClass: "internal", lastSeq: 95, needsYou: 0 },
    ];
    await listRooms(el, (() => Promise.resolve(new Response(JSON.stringify(rows)))) as typeof fetch);
    expect(shown(el)).toEqual([
      ["#2266 <img src=x onerror=alert(1)>", "Reviewing", "2 need you", "Smana/a", "PR #2267", "Review"],
      ["Room d66mo4b4", "Idle"],
    ]);
    expect(el.querySelector(".rooms img")).toBeNull();
    expect(el.querySelector(".task-link")!.getAttribute("title")).toBe("Room yacoriey");
  });
  it("renders a zero lastEventAt as a dash, never 1970", () => {
    const base = { id: "a", phase: "Idle", owner: "", driver: "", dataClass: "", lastSeq: 1 };
    const now = new Date("2026-10-15T10:00:00Z");
    expect(rowCells({ ...base, lastEventAt: "0001-01-01T00:00:00Z" }, now).last).toBe("");
    expect(rowCells({ ...base, lastEventAt: "2026-10-15T09:00:00Z" }, now).last).toBe("1 h ago");
  });

  it("shows a row's project as a chip that links to it, beside the row's own link", async () => {
    const el = app();
    const rows = [
      { id: "3kq7x2ma", phase: "", owner: "human:1", driver: "", dataClass: "internal", lastSeq: 4, project: { id: "k3f7a2qz", title: "<b>SSO</b>" } },
      { id: "4kq7x2mb", phase: "", owner: "human:1", driver: "", dataClass: "internal", lastSeq: 2 },
    ];
    await listRooms(el, (() => Promise.resolve(new Response(JSON.stringify(rows)))) as typeof fetch);
    const chips = el.querySelectorAll<HTMLAnchorElement>(".room-row a.chip-project");
    expect(chips).toHaveLength(1);
    expect([chips[0].getAttribute("href"), chips[0].textContent]).toEqual(["/projects/k3f7a2qz", "<b>SSO</b>"]);
    expect(el.querySelector(".rooms b")).toBeNull();
    // Not the stretched link: app.css lifts every other link of a row above it.
    expect(chips[0].classList.contains("task-link")).toBe(false);
    expect(chips[0].closest("li")?.querySelector("a.task-link")?.getAttribute("href")).toBe("/r/3kq7x2ma");
  });

  it("reads ?project= into the request, shows it as a removable chip, and drops it on remove", async () => {
    history.replaceState(null, "", "/?project=k3f7a2qz");
    try {
      const seen: string[] = [];
      const rows = [{ id: "3kq7x2ma", phase: "", owner: "human:1", driver: "", dataClass: "internal", lastSeq: 4, project: { id: "k3f7a2qz", title: "SSO for tenants" } }];
      const get = ((url: string) => { seen.push(String(url)); return Promise.resolve(new Response(JSON.stringify(rows))); }) as unknown as typeof fetch;
      const el = app();
      await listRooms(el, get);
      const asked = () => seen.filter((u) => u.startsWith("/api/rooms"));
      expect(asked()[0]).toBe("/api/rooms?closed_count=1&project=k3f7a2qz");
      const chip = el.querySelector<HTMLElement>(".list-tools .chip-filter")!;
      expect(chip.hidden).toBe(false);
      expect(chip.textContent!.trim()).toBe("Project: SSO for tenants");
      const remove = chip.querySelector<HTMLButtonElement>("button")!;
      expect(remove.getAttribute("aria-label")).toBe("Remove the project filter");
      remove.click();
      // Without the project the closed rooms are counted again: the count was the project's.
      await vi.waitFor(() => expect(asked().at(-1)).toBe("/api/rooms?closed_count=1"));
      expect(chip.hidden).toBe(true);
      expect(location.search).toBe("");
    } finally {
      history.replaceState(null, "", "/");
    }
  });

  it("shows no project chip without the filter, and ignores a ?project= that is no id", async () => {
    history.replaceState(null, "", "/?project=NOPE");
    try {
      const seen: string[] = [];
      const get = ((url: string) => { seen.push(String(url)); return Promise.resolve(new Response("[]")); }) as unknown as typeof fetch;
      const el = app();
      await listRooms(el, get);
      expect(seen.find((u) => u.startsWith("/api/rooms"))).toBe("/api/rooms?closed_count=1");
      expect(el.querySelector<HTMLElement>(".list-tools .chip-filter")?.hidden).toBe(true);
    } finally {
      history.replaceState(null, "", "/");
    }
  });

  it("opens New task on ?new=1 and names the project of into=<id>", async () => {
    history.replaceState(null, "", "/?new=1&into=k3f7a2qz");
    try {
      const isNav = (url: string) => /^\/api\/(install|routines|policy\/repositories)$/.test(url);
      const get = vi.fn(async (url: string) => {
        if (isNav(url)) return new Response("", { status: 404 });
        if (url === "/api/projects/k3f7a2qz") return new Response(JSON.stringify({ id: "k3f7a2qz", title: "SSO for tenants", state: "open" }), { status: 200 });
        return new Response(JSON.stringify(url.startsWith("/api/rooms") ? [] : {}), { status: 200 });
      });
      const root = app();
      await listRooms(root, get as unknown as typeof fetch);
      const form = root.querySelector(".new-task") as HTMLElement;
      expect(form.hidden).toBe(false);
      expect(root.querySelector('button[data-act="new-task"]')?.getAttribute("aria-expanded")).toBe("true");
      await vi.waitFor(() => expect(form.querySelector(".new-task-project")?.textContent).toContain("Project: SSO for tenants"));
      // into is not the room list's filter: the list is not narrowed to the project.
      expect(get.mock.calls.map((c) => String(c[0])).some((u) => u.startsWith("/api/rooms") && u.includes("project="))).toBe(false);
      // The draft holds the project from here on: removing it must outlive a reload.
      expect(location.search).toBe("?new=1");
    } finally {
      history.replaceState(null, "", "/");
    }
  });

  it("keeps New task's open state in the address, beside the filters", async () => {
    history.replaceState(null, "", "/?mine=1");
    try {
      const root = app();
      await listRooms(root, (async () => new Response("[]", { status: 200 })) as unknown as typeof fetch);
      const toggle = root.querySelector<HTMLButtonElement>('button[data-act="new-task"]')!;
      toggle.click();
      expect(location.search).toBe("?mine=1&new=1");
      root.querySelector<HTMLInputElement>(".list-tools input[type=checkbox]")!.click(); // a filter keeps it
      expect(location.search).toContain("new=1");
      toggle.click();
      expect(location.search).not.toContain("new=1");
    } finally {
      history.replaceState(null, "", "/");
    }
  });

  it("leaves New task closed without ?new=1, and asks for no project", async () => {
    history.replaceState(null, "", "/?into=k3f7a2qz");
    try {
      const isNav = (url: string) => /^\/api\/(install|routines|policy\/repositories)$/.test(url);
      const get = vi.fn(async (url: string) => isNav(url) ? new Response("", { status: 404 }) : new Response("[]", { status: 200 }));
      const root = app();
      await listRooms(root, get as unknown as typeof fetch);
      expect((root.querySelector(".new-task") as HTMLElement).hidden).toBe(true);
      expect(get.mock.calls.map((c) => String(c[0])).some((u) => u.startsWith("/api/projects"))).toBe(false);
    } finally {
      history.replaceState(null, "", "/");
    }
  });
});

describe("the room table", () => {
  const isNav = (url: string) => /^\/api\/(install|routines|policy\/repositories)$/.test(url);
  const lastRoomCall = (get: ReturnType<typeof vi.fn>) =>
    get.mock.calls.map((c) => String(c[0])).filter((u) => !isNav(u)).at(-1);
  afterEach(() => {
    history.replaceState(null, "", "/");
    document.querySelector(".skip-link")?.remove();
  });
  const app = () => document.createElement("div");
  const rows = [
    { id: "d66mo4b4", phase: "Idle", owner: "human:5", driver: "human:5", dataClass: "public", lastSeq: 95, repository: "o/a", needsYou: 0, lastEventAt: "2026-10-15T09:00:00Z" },
    { id: "3kq7x2ma", phase: "Active", owner: "human:2", driver: "human:2", dataClass: "internal", lastSeq: 142, repository: "o/b", issue: 74, title: "Chat view", task: "Implementing", pr: 77, needsYou: 2, lastEventAt: "2026-10-15T08:00:00Z" },
    { id: "k2p9rt4v", phase: "Active", owner: "human:2", driver: "system:factory", dataClass: "public", lastSeq: 318, repository: "o/a", issue: 81, title: "Bump mako", task: "Reviewing", pr: 83, needsYou: 0, lastEventAt: "2026-10-15T09:30:00Z" },
  ];
  it("sorts needs-you first, then the most recent activity", () => {
    expect(sortRooms(rows).map((r) => r.id)).toEqual(["3kq7x2ma", "k2p9rt4v", "d66mo4b4"]);
  });
  it("mounts one Maku brand in the list header and titles the tab", async () => {
    const root = app();
    await listRooms(root, (async () => new Response("[]", { status: 200 })) as unknown as typeof fetch);
    expect(root.querySelectorAll(".brand")).toHaveLength(1);
    expect(root.querySelector("header.page-header")?.firstElementChild?.classList.contains("brand")).toBe(true);
    expect(root.querySelector("h1")?.textContent).toBe("Rooms");
    expect(document.title).toBe("Rooms · Maku");
  });
  it("groups the rooms under their headings, and Needs me asks the broker for those alone", async () => {
    const get = vi.fn(async (url: string) => new Response(JSON.stringify(url.includes("needs_me=1") ? [rows[1]] : rows), { status: 200 }));
    const root = app();
    await listRooms(root, get as unknown as typeof fetch);
    expect([...root.querySelectorAll(".room-group > h2")].map((h) => h.textContent)).toEqual(["Needs you 1", "Waiting 2"]);
    expect(shown(root)[0]).toEqual(expect.arrayContaining(["#74 Chat view", "o/b"]));
    pick(root, "need", "any");
    await vi.waitFor(() => expect(root.querySelectorAll(".room-row").length).toBe(1));
    expect(get).toHaveBeenLastCalledWith(expect.stringContaining("needs_me=1"), expect.anything());
  });
  it("says no room matches a filter that leaves none", async () => {
    const get = vi.fn(async (url: string) => new Response(JSON.stringify(url.includes("mine=1") ? [] : rows), { status: 200 }));
    const root = app();
    await listRooms(root, get as unknown as typeof fetch);
    (root.querySelector('input[name="mine"]') as HTMLInputElement).click();
    await vi.waitFor(() => expect(root.querySelector(".rooms-empty")?.textContent).toBe("No rooms match"));
    history.replaceState(null, "", "/");
    const empty = app();
    await listRooms(empty, (async () => new Response("[]", { status: 200 })) as unknown as typeof fetch);
    expect(empty.querySelector(".rooms-empty")?.textContent).toBe("No rooms you can read yet");
  });
  // The factory deletes a finished task's Room: its sealed room is only on the closed view, which
  // the default list never asks for.
  it("Closed lists the closed rooms under one heading with how each ended, and sets Mine and the need aside", async () => {
    const closed: RoomRow = { id: "w3hq7c2a", phase: "Closed", owner: "", driver: "", dataClass: "", lastSeq: 40, repository: "o/a",
      issue: 90, title: "Investigate a flaky gate", task: "Escalated", needsYou: 0, lastEventAt: "2026-11-07T09:00:00Z",
      status: { kind: "stopped", icon: "■", text: "Stopped by @ada, budget spent" } };
    const get = vi.fn(async (url: string) => new Response(JSON.stringify(url.includes("closed=1") ? [closed] : rows), { status: 200 }));
    const root = app();
    await listRooms(root, get as unknown as typeof fetch);
    expect(lastRoomCall(get)).toBe("/api/rooms?closed_count=1"); // the default view, counting the closed
    expect([radio(root, "open").checked, radio(root, "closed").checked]).toEqual([true, false]);
    radio(root, "closed").click();
    await vi.waitFor(() => expect(root.querySelectorAll(".room-row").length).toBe(1));
    expect(lastRoomCall(get)).toBe("/api/rooms?closed=1");
    expect(root.querySelector(".room-group > h2")?.textContent).toBe("Closed in the last 30 days 1");
    expect(shown(root)[0].slice(0, 2)).toEqual(["#90 Investigate a flaky gate", "Stopped by @ada, budget spent"]);
    expect(root.querySelector(".room-row a")?.getAttribute("href")).toBe("/r/w3hq7c2a");
    for (const n of ["mine", "need"]) expect((root.querySelector(`[name="${n}"]`) as HTMLInputElement).disabled).toBe(true);
    radio(root, "open").click();
    await vi.waitFor(() => expect(root.querySelectorAll(".room-row").length).toBe(3));
    expect((root.querySelector('input[name="mine"]') as HTMLInputElement).disabled).toBe(false);
  });
  it("an empty closed view names its window", async () => {
    const get = vi.fn(async (url: string) => new Response(JSON.stringify(url.includes("closed=1") ? [] : rows), { status: 200 }));
    const root = app();
    await listRooms(root, get as unknown as typeof fetch);
    radio(root, "closed").click();
    await vi.waitFor(() => expect(root.querySelector(".rooms-empty")?.textContent).toBe("No room closed in the last 30 days"));
  });
  // The factory deletes a task's Room once it ends: the Closed view says how many it holds.
  describe("the count on Closed", () => {
    const answer = (open: RoomRow[], closedRows: RoomRow[], count?: string) => vi.fn(async (url: string) =>
      new Response(JSON.stringify(url.includes("closed=1") ? closedRows : open),
        { status: 200, headers: count !== undefined && url.includes("closed_count=1") ? { "X-Rooms-Closed": count } : {} }));
    const words = (root: HTMLElement) => radio(root, "closed").nextElementSibling!.textContent;
    const done: RoomRow = { id: "w3hq7c2a", phase: "Closed", owner: "", driver: "", dataClass: "", lastSeq: 40, repository: "o/a" };
    it.each([["3", "Closed (3)"], ["0", "Closed"], [undefined, "Closed"]])("a broker that counts %s reads %s", async (count, want) => {
      const root = app();
      await listRooms(root, answer(rows, [], count) as unknown as typeof fetch);
      expect(words(root)).toBe(want);
    });
    it("a page opened on the closed view counts its own rows", async () => {
      const get = answer(rows, [done], "1");
      const root = app();
      await listRooms(root, get as unknown as typeof fetch, { closed: true });
      expect(get).toHaveBeenCalledWith("/api/rooms?closed=1", expect.anything());
      expect(words(root)).toBe("Closed (1)");
    });
    it("an empty default list points at the closed rooms", async () => {
      const root = app();
      await listRooms(root, answer([], [done], "2") as unknown as typeof fetch);
      expect(root.querySelector(".rooms-empty")?.textContent).toBe("No open rooms: 2 rooms ended in the last 30 days, under Closed");
    });
    it("counts again for a new repository, not on a refresh", async () => {
      const get = answer(rows, [], "4");
      const root = app();
      await listRooms(root, get as unknown as typeof fetch);
      (root.querySelector('input[name="mine"]') as HTMLInputElement).click();
      await vi.waitFor(() => expect(lastRoomCall(get)).toBe("/api/rooms?mine=1"));
      expect(words(root)).toBe("Closed (4)");
      pick(root, "repo", "o/b");
      await vi.waitFor(() => expect(lastRoomCall(get)).toBe("/api/rooms?mine=1&closed_count=1&repo=o%2Fb"));
    });
  });
  it("filters by repository with the API's repo param", async () => {
    const get = vi.fn(async (_url: string) => new Response(JSON.stringify(rows), { status: 200 }));
    const root = app();
    await listRooms(root, get as unknown as typeof fetch);
    const sel = root.querySelector('select[name="repo"]') as HTMLSelectElement;
    expect([...sel.options].map((o) => o.value)).toEqual(["", "o/a", "o/b"]);
    sel.value = "o/a";
    sel.dispatchEvent(new Event("change"));
    await vi.waitFor(() => expect(lastRoomCall(get)).toBe("/api/rooms?closed_count=1&repo=o%2Fa"));
  });
  // #877: rooms spell an owner as their Room does, so one repository could appear twice, in two
  // spellings. The filter and the New task picker beside it show one, lower case.
  it("lists each repository once, in lower case, when rooms spell it differently", async () => {
    const mixed = [
      { ...rows[0], repository: "Smana/image-gallery" },
      { ...rows[1], repository: "smana/image-gallery" },
      { ...rows[2], repository: "Smana/runlore" },
    ];
    const get = vi.fn(async () => new Response(JSON.stringify(mixed), { status: 200 }));
    const root = app();
    await listRooms(root, get as unknown as typeof fetch);
    const sel = root.querySelector('select[name="repo"]') as HTMLSelectElement;
    expect([...sel.options].map((o) => o.value)).toEqual(["", "smana/image-gallery", "smana/runlore"]);
    const picker = [...root.querySelectorAll<HTMLOptionElement>('select[name="repository"] option')].map((o) => o.value);
    expect(picker).toEqual(["", "smana/image-gallery", "smana/runlore"]);
  });
  it("selects the repository ?repo= names whatever its case, and asks for it in lower case", async () => {
    const get = vi.fn(async (_url: string) => new Response(JSON.stringify(rows), { status: 200 }));
    const root = app();
    history.replaceState(null, "", "/?repo=Smana/O/A");
    try {
      await listRooms(root, get as unknown as typeof fetch);
      const sel = root.querySelector('select[name="repo"]') as HTMLSelectElement;
      expect(sel.value).toBe("smana/o/a");
      expect(get.mock.calls.map((c) => String(c[0])).filter((u) => u.startsWith("/api/rooms"))[0])
        .toBe("/api/rooms?closed_count=1&repo=smana%2Fo%2Fa");
    } finally {
      history.replaceState(null, "", "/");
    }
  });
  it("opens the new-room form above the list", async () => {
    const root = app();
    await listRooms(root, (async () => new Response("[]", { status: 200 })) as unknown as typeof fetch);
    const form = root.querySelector("form.new-room")!;
    const table = root.querySelector(".rooms")!;
    expect(form.compareDocumentPosition(table) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
  it("mounts header, primary nav, toolbar, filters, and loading skeleton immediately before /api/rooms resolves", async () => {
    let resolveRooms!: (r: Response) => void;
    const seen: string[] = [];
    const get = vi.fn((url: string) => {
      seen.push(url);
      if (url.startsWith("/api/rooms")) return new Promise<Response>((res) => { resolveRooms = res; });
      return Promise.resolve(new Response(JSON.stringify({ unsafe: [], capabilities: { routines: true } }), { status: 200 }));
    });
    const root = app();
    const done = listRooms(root, get as unknown as typeof fetch);
    // Synchronously painted before /api/rooms resolves, and /api/rooms + /api/install started in parallel.
    expect(root.querySelector("header.page-header h1")?.textContent).toBe("Rooms");
    expect(root.querySelector("nav.primary-nav")).not.toBeNull();
    expect(root.querySelector('button[data-act="new-task"]')).not.toBeNull();
    expect(root.querySelector(".rooms .skeleton")).not.toBeNull();
    expect(seen).toEqual(["/api/rooms?closed_count=1", "/api/install"]);
    resolveRooms(new Response(JSON.stringify(rows), { status: 200 }));
    await done;
    expect(root.querySelector(".rooms .skeleton")).toBeNull();
    expect(root.querySelectorAll(".room-row")).toHaveLength(3);
  });
  it("never lets an older filter answer overwrite a newer one", async () => {
    const waiting: ((r: Response) => void)[] = [];
    const get = vi.fn((url: string) => isNav(url) ? Promise.resolve(new Response("", { status: 404 }))
      : url === "/api/rooms?closed_count=1"
        ? Promise.resolve(new Response(JSON.stringify(rows)))
        : new Promise<Response>((res) => waiting.push(res)));
    const root = app();
    await listRooms(root, get as unknown as typeof fetch);
    (root.querySelector('input[name="mine"]') as HTMLInputElement).click(); // older
    pick(root, "need", "any"); // newer
    await vi.waitFor(() => expect(waiting.length).toBe(2));
    waiting[1](new Response(JSON.stringify([rows[1]])));
    await vi.waitFor(() => expect(root.querySelectorAll(".room-row").length).toBe(1));
    waiting[0](new Response(JSON.stringify(rows)));
    await new Promise((r) => setTimeout(r, 20));
    expect(root.querySelectorAll(".room-row").length).toBe(1);
  });
  it("offers Retry when the first fetch fails", async () => {
    let n = 0;
    const get = vi.fn(async () => (n++ ? new Response("[]") : new Response("", { status: 503 })));
    const root = app();
    await listRooms(root, get as unknown as typeof fetch);
    (root.querySelector("button") as HTMLButtonElement).click();
    await vi.waitFor(() => expect(root.querySelector(".rooms")).not.toBeNull());
  });
  it("keeps the new-room form behind a button and the CLI setup below the table inside main", async () => {
    const root = app();
    await listRooms(root, (async () => new Response("[]", { status: 200 })) as unknown as typeof fetch);
    expect((root.querySelector("form.new-room") as HTMLElement).hidden).toBe(true);
    (root.querySelector('button[data-act="new-room"]') as HTMLButtonElement).click();
    expect((root.querySelector("form.new-room") as HTMLElement).hidden).toBe(false);
    const main = root.querySelector("main#main.rooms-main")!;
    expect(main).not.toBeNull();
    expect(main.lastElementChild?.className).toBe("cli-setup");
    expect(document.body.querySelector('a.skip-link[href="#main"]')).not.toBeNull();
  });
  it("supports / search shortcut, aria-expanded on New task with focus, and URL filter sync", async () => {
    history.replaceState(null, "", "/?mine=1&q=Chat");
    const get = vi.fn(async (url: string) => isNav(url) ? new Response("", { status: 404 }) : new Response(JSON.stringify(rows), { status: 200 }));
    const root = app();
    document.body.append(root);
    try {
      await listRooms(root, get as unknown as typeof fetch);
      expect((root.querySelector('input[name="mine"]') as HTMLInputElement).checked).toBe(true);
      const search = root.querySelector<HTMLInputElement>('input[name="q"]')!;
      expect(search.placeholder).toBe("Search issue, title, repo, room");
      expect(search.spellcheck).toBe(false);
      expect(search.autocomplete).toBe("off");
      expect(search.value).toBe("Chat");
      expect(root.querySelectorAll(".room-row")).toHaveLength(1);

      // `/` focuses search when outside form controls, and does not hijack typing inside inputs.
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "/", bubbles: true, cancelable: true }));
      expect(document.activeElement).toBe(search);

      // New task toggles aria-expanded and focuses textarea[name="text"].
      const addTask = root.querySelector<HTMLButtonElement>('button[data-act="new-task"]')!;
      expect(addTask.getAttribute("aria-expanded")).toBe("false");
      addTask.click();
      expect(addTask.getAttribute("aria-expanded")).toBe("true");
      expect(document.activeElement).toBe(root.querySelector('textarea[name="text"]'));
      addTask.click();
      expect(addTask.getAttribute("aria-expanded")).toBe("false");

      // Filter toggles sync to URL via history.replaceState.
      pick(root, "need", "review");
      expect(location.search).toContain("needs_me=1");
      expect(location.search).toContain("need=review");
      expect(location.search).toContain("mine=1");
      radio(root, "closed").click();
      expect(location.search).toContain("closed=1");
      expect(location.search).not.toContain("mine=1");
      expect(location.search).not.toContain("need");
    } finally {
      root.remove();
    }
  });
});

describe("the room list's layout", () => {
  const rows = [
    { id: "3kq7x2ma", phase: "Active", owner: "", driver: "", dataClass: "internal", lastSeq: 1, repository: "o/b", issue: 74, title: "Chat view", task: "Reviewing", pr: 77, needsYou: 2 },
  ];
  const mount = async () => {
    const root = document.createElement("div");
    await listRooms(root, (async () => new Response(JSON.stringify(rows), { status: 200 })) as unknown as typeof fetch);
    return root;
  };
  it("sets the page title apart from the brand, as its own element", async () => {
    const h1 = (await mount()).querySelector("header.page-header h1")!;
    expect(h1.className).toBe("page-title");
    expect(h1.previousElementSibling?.classList.contains("brand")).toBe(true);
  });
  it("makes the whole row a link to the room through its title, and links the act and an older broker's PR stays text", async () => {
    const li = (await mount()).querySelector(".room-row") as HTMLElement;
    expect(li.onclick).toBeNull();
    const links = [...li.querySelectorAll("a")];
    expect(links.map((a) => [a.className, a.getAttribute("href")])).toEqual([["task-link", "/r/3kq7x2ma"], ["room-act", "/r/3kq7x2ma#needs-title"]]);
    expect(links[0].textContent).toBe("#74 Chat view");
    expect(li.querySelector(".room-meta")?.textContent).toContain("PR #77");
  });
  it("leaves a running line's seconds out: the list does not tick, and \"20 s\" would stand still", async () => {
    const words = async (text: string) => {
      const root = document.createElement("div");
      const said = [{ ...rows[0], status: { kind: "running", icon: "●", text } }];
      await listRooms(root, (async () => new Response(JSON.stringify(said), { status: 200 })) as unknown as typeof fetch);
      return root.querySelector(".row-status-words")?.textContent;
    };
    expect(await words("Running — implementer, 20 s")).toBe("Running — implementer");
    expect(await words("Running — 5 s")).toBe("Running");
    expect(await words("Running — implementer, 12 min")).toBe("Running — implementer, 12 min");
  });
  it("says the room page's status line, its icon and words, with the raw phase in the tooltip", async () => {
    const root = document.createElement("div");
    const said = [{ ...rows[0], status: { kind: "waiting-you", icon: "⏳", text: "Waiting for you — approve a pending action" } }];
    await listRooms(root, (async () => new Response(JSON.stringify(said), { status: 200 })) as unknown as typeof fetch);
    const line = root.querySelector<HTMLElement>(".room-row .row-status")!;
    expect(line.title).toBe("Reviewing");
    expect(line.dataset.kind).toBe("waiting-you");
    // The broker's character is the CLI's; the page draws its own glyph for the kind.
    expect(line.querySelector(".row-status-icon svg.icon-clock")).not.toBeNull();
    expect(line.querySelector(".row-status-icon")?.getAttribute("aria-hidden")).toBe("true");
    expect(line.querySelector(".row-status-words")?.textContent).toBe("Waiting for you — approve a pending action");
    expect(root.querySelector(".rooms [role], .rooms [aria-live]")).toBeNull(); // no live region per row
    expect(root.querySelector(".chip-phase")).toBeNull();
  });
  it("falls back to the phase chip when the broker sends no status", async () => {
    const chip = (await mount()).querySelector<HTMLElement>(".room-meta > span.chip.chip-phase")!;
    expect(chip.title).toBe(""); // the chip already says the phase
    expect(chip.textContent).toBe("Reviewing");
    expect(chip.children).toHaveLength(0);
  });
  it("puts New task in the title row as the one primary act, and the rarer controls behind Options", async () => {
    const root = await mount();
    const addTask = root.querySelector<HTMLButtonElement>(".page-header > .page-action")!;
    expect([addTask.dataset.act, addTask.textContent, addTask.classList.contains("primary")]).toEqual(["new-task", "New task", true]);
    expect(addTask.getAttribute("aria-description")).toMatch(/GitHub issue the factory works on/);
    const tools = root.querySelector(".list-tools")!;
    expect(tools.querySelectorAll("button.primary")).toHaveLength(0);
    expect([...tools.children].filter((c) => !(c as HTMLElement).hidden).map((c) => c.className || c.tagName))
      .toEqual(["view-toggle", "LABEL", "SELECT", "room-search", "notice", "more-menu"]);
    const panel = tools.querySelector<HTMLElement>(".more-items")!;
    expect(panel.hidden).toBe(true);
    for (const inside of ['select[name="sort"]', 'select[name="need"]', 'input[name="following"]', ".refresh", 'button[data-act="new-room"]']) {
      expect(panel.querySelector(inside), inside).not.toBeNull();
    }
    expect(panel.querySelector('[data-act="new-room"]')?.textContent).toBe("New room");
  });
});


describe("newRoomForm", () => {
  afterEach(() => vi.restoreAllMocks());

  it("says Creating… and takes no second press until the broker answers", async () => {
    let answer!: (r: Response) => void;
    const get = vi.fn(() => new Promise<Response>((r) => { answer = r; }));
    const form = newRoomForm(get as unknown as typeof fetch);
    (form.elements.namedItem("dataClass") as HTMLSelectElement).value = "internal";
    (form.elements.namedItem("repository") as HTMLInputElement).value = "o/r";
    const b = form.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    expect(get).toHaveBeenCalledTimes(1);
    expect([b.textContent, b.getAttribute("aria-busy")]).toEqual(["Creating…", "true"]);
    answer(new Response("", { status: 503 }));
    await vi.waitFor(() => expect(b.textContent).toBe("New room"));
    expect(form.querySelector(".notice")!.textContent).toContain("cannot be created right now");
  });

  // R11: the data class is fixed for the room's life and governs its runs, so the
  // human chooses it: no default, least of all public.
  it("sends nothing until a data class is chosen", async () => {
    vi.spyOn(nav, "go").mockImplementation(() => {});
    const posts: string[] = [];
    const get = ((_: string, init: RequestInit) => {
      posts.push(String(init.body));
      return Promise.resolve(new Response(JSON.stringify({ id: "3kq7x2ma" }), { status: 201 }));
    }) as unknown as typeof fetch;
    const form = newRoomForm(get);
    const repoInput = form.elements.namedItem("repository") as HTMLInputElement;
    expect(repoInput.spellcheck).toBe(false);
    expect(repoInput.autocomplete).toBe("off");
    const notice = form.querySelector(".notice")!;
    expect(notice.getAttribute("role")).toBe("status");
    expect(notice.getAttribute("aria-live")).toBe("polite");
    const dataClass = form.elements.namedItem("dataClass") as HTMLSelectElement;
    expect(dataClass.value).toBe("");
    expect(dataClass.required).toBe(true);
    expect([dataClass.selectedOptions[0].textContent, dataClass.selectedOptions[0].disabled]).toEqual(["Choose a data class", true]);
    expect([...form.querySelectorAll("label")].map((l) => [l.querySelector("span")!.textContent, l.control])).toEqual([["Data class", dataClass], ["Repository", repoInput]]);
    expect([form.getAttribute("aria-label"), form.querySelector('[type="submit"]')!.textContent]).toEqual(["New room", "New room"]);
    const hint = form.querySelector(".hint")!.textContent;
    for (const says of [/cannot change/, /model route, the tools and the egress/, /does not change who can read the room/]) expect(hint).toMatch(says);
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await Promise.resolve();
    expect(posts).toEqual([]);
    expect(form.querySelector(".notice")?.textContent).toBe("Choose a data class first.");
    dataClass.value = "internal";
    (form.elements.namedItem("repository") as HTMLInputElement).value = "Smana/a";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(posts).toEqual([JSON.stringify({ dataClass: "internal", repository: "Smana/a" })]));
  });
});

describe("the room list's auto-refresh", () => {
  const base = { owner: "", driver: "", dataClass: "internal", lastSeq: 1, repository: "o/a" };
  const a = { ...base, id: "aaaaaaaa", phase: "Active", title: "A", issue: 1, needsYou: 1 };
  const b = { ...base, id: "bbbbbbbb", phase: "Active", title: "B", issue: 2, needsYou: 0 };
  // A clock whose timers fire by hand: fire() runs the last one set, the next refresh.
  const manual = () => {
    const fires: (() => void)[] = [];
    return {
      clock: { now: () => 0, set: (f: () => void) => fires.push(f), clear: () => {} },
      fire: () => fires.at(-1)!(),
    };
  };
  const isNav = (url: string) => /^\/api\/(install|routines|policy\/repositories)$/.test(url);
  const mount = async (answers: unknown[][]) => {
    const m = manual();
    let n = 0;
    const roomCalls: string[] = [];
    const get = vi.fn(async (url: string) => {
      if (isNav(url)) return new Response("", { status: 404 });
      roomCalls.push(url);
      return new Response(JSON.stringify(answers[Math.min(n++, answers.length - 1)]));
    });
    const root = document.createElement("div");
    document.body.append(root); // focus needs a connected element
    await listRooms(root, get as unknown as typeof fetch, {}, undefined, { clock: m.clock, store: localStorage });
    return { root, get, roomCalls, fire: m.fire };
  };
  afterEach(() => { document.body.replaceChildren(); localStorage.clear(); history.replaceState(null, "", "/"); });

  it("keeps the refresh control under Options", async () => {
    const { root } = await mount([[a]]);
    const ctl = root.querySelector(".more-items .refresh")!;
    expect((ctl.querySelector("select") as HTMLSelectElement).value).toBe("10");
  });
  it("refreshes with the filters the page shows", async () => {
    const { root, roomCalls, fire } = await mount([[a]]);
    (root.querySelector('input[name="mine"]') as HTMLInputElement).click();
    await vi.waitFor(() => expect(roomCalls).toHaveLength(2));
    fire();
    await vi.waitFor(() => expect(roomCalls).toHaveLength(3));
    expect(roomCalls.at(-1)).toContain("mine=1");
  });
  it("leaves the rows alone when a refresh reads the same list", async () => {
    const { root, roomCalls, fire } = await mount([[a, b], [a, b]]);
    const before = root.querySelector(".room-row");
    fire();
    await vi.waitFor(() => expect(roomCalls).toHaveLength(2));
    await new Promise((r) => setTimeout(r, 0));
    expect(root.querySelector(".room-row")).toBe(before);
  });
  it("keeps the focused room focused when a refresh changes the list", async () => {
    const { root, fire } = await mount([[a, b], [{ ...a, title: "A2" }, b]]);
    const link = root.querySelector('a[href="/r/bbbbbbbb"]') as HTMLAnchorElement;
    link.focus();
    fire();
    await vi.waitFor(() => expect(root.querySelector('a[href="/r/aaaaaaaa"]')?.textContent).toBe("#1 A2"));
    expect(document.activeElement).not.toBe(link); // rebuilt
    expect(document.activeElement?.getAttribute("href")).toBe("/r/bbbbbbbb");
  });
  it("counts the rooms that need you in the tab title, and drops the count at none", async () => {
    const { roomCalls, fire } = await mount([[a, { ...b, needsYou: 3 }], [b]]);
    expect(document.title).toBe("(2) Rooms · Maku");
    fire();
    await vi.waitFor(() => expect(roomCalls).toHaveLength(2));
    await vi.waitFor(() => expect(document.title).toBe("Rooms · Maku"));
  });
});

describe("a coordination parent's row", () => {
  it("shows the family compactly, not a second needs list", () => {
    const row: RoomRow = { id: "pppppppp", phase: "Active", owner: "o", driver: "d", dataClass: "public", lastSeq: 1, task: "Coordinating",
      coordination: { planVersion: 2, restrictedChildren: 1, recoveryCode: "retry_child",
        children: [{ id: "contract", phase: "Merged", dependsOn: [] }, { id: "consumer", phase: "Running", dependsOn: ["contract"] }] } };
    expect(rowCells(row, new Date()).phase).toBe("Coordinating · family v2: contract Merged, consumer Running (+1 restricted). Next: Run the failed task again.");
  });
});

describe("the five inbox types in the room list (phase G5)", () => {
  afterEach(() => history.replaceState(null, "", "/"));
  const mk = (id: string, kind: string, type: string): RoomRow => ({
    id, phase: "Active", owner: "human:a", driver: "system:factory", dataClass: "internal", lastSeq: 1,
    repository: "o/a", issue: 1, title: id, task: "Escalated", needsYou: 1,
    need: { kind, type, id: "1", what: kind },
  });

  it("sorts rooms that need you by the five inbox types: question, plan, review, blocked, failed", () => {
    const rows = [
      mk("failed01", "recovery", "failed"),
      mk("blockd01", "hold", "blocked"),
      mk("review01", "merge", "review"),
      mk("plan0001", "plan_review", "plan"),
      mk("quest001", "question", "question"),
    ];
    expect(sortRooms(rows).map((r) => r.id)).toEqual(["quest001", "plan0001", "review01", "blockd01", "failed01"]);
  });

  it("filters by the kind of need, keeps it in the address, and shows it as a chip that removes it", async () => {
    const rows = [
      mk("quest001", "question", "question"),
      mk("plan0001", "plan_confirmation", "plan"),
      mk("review01", "merge", "review"),
    ];
    const get = vi.fn(async (_url: string) => new Response(JSON.stringify(rows), { status: 200 }));
    const titles = (root: HTMLElement) => [...root.querySelectorAll<HTMLElement>(".task-link")].map((a) => a.title);
    history.replaceState(null, "", "/?need=plan");
    const root = document.createElement("div");
    await listRooms(root, get as unknown as typeof fetch);
    expect(titles(root)).toEqual(["Room plan0001"]);
    expect(get.mock.calls.map((c) => String(c[0]))).toContain("/api/rooms?needs_me=1&closed_count=1");
    const remove = root.querySelector<HTMLButtonElement>('[data-act="clear-need"]')!;
    expect(remove.parentElement!.textContent!.trim()).toBe("Needs me: plan");
    remove.click();
    await vi.waitFor(() => expect(titles(root)).toHaveLength(3));
    expect(location.search).toBe("");
    expect(remove.parentElement!.hidden).toBe(true);
  });
});

describe("task authors and Following filter", () => {
  afterEach(() => {
    history.replaceState(null, "", "/");
    document.querySelector(".skip-link")?.remove();
  });

  it("renders a by @login author chip via textContent when row.author is present", async () => {
    const rows: RoomRow[] = [
      { id: "aaaaaaaa", phase: "Active", owner: "system:factory", driver: "system:factory", dataClass: "public", lastSeq: 4,
        repository: "acme/api", issue: 12, title: "Fix login", author: "alice" },
      { id: "bbbbbbbb", phase: "Active", owner: "system:factory", driver: "system:factory", dataClass: "public", lastSeq: 3,
        repository: "acme/api", issue: 13, title: "Untrusted author", author: "<img src=x onerror=alert(1)>" },
      { id: "cccccccc", phase: "Open", owner: "human:1", driver: "human:1", dataClass: "internal", lastSeq: 1,
        repository: "acme/api" },
    ];
    const root = document.createElement("div");
    await listRooms(root, (() => Promise.resolve(new Response(JSON.stringify(rows)))) as typeof fetch);
    const trs = [...root.querySelectorAll(".room-row")];
    expect(trs[0].querySelector(".chip-author")?.textContent).toBe("by @alice");
    expect(trs[1].querySelector(".chip-author")?.textContent).toBe("by @<img src=x onerror=alert(1)>");
    expect(root.querySelector(".rooms img")).toBeNull();
    expect(trs[2].querySelector(".chip-author")).toBeNull();
  });

  it("syncs the Following filter toggle with ?following=1 and GET /api/rooms?following=1", async () => {
    history.replaceState(null, "", "/?following=1");
    const seen: string[] = [];
    const followed: RoomRow = {
      id: "aaaaaaaa", phase: "Active", owner: "system:factory", driver: "system:factory", dataClass: "public", lastSeq: 4,
      repository: "acme/api", issue: 12, title: "Followed task", author: "alice", following: true,
    };
    const allRows: RoomRow[] = [
      followed,
      { id: "bbbbbbbb", phase: "Active", owner: "system:factory", driver: "system:factory", dataClass: "public", lastSeq: 2,
        repository: "acme/api", issue: 13, title: "Other task", author: "bob" },
    ];
    const get = vi.fn(async (url: string) => {
      seen.push(String(url));
      if (!url.startsWith("/api/rooms")) return new Response("", { status: 404 });
      return new Response(JSON.stringify(url.includes("following=1") ? [followed] : allRows), { status: 200 });
    });
    const root = document.createElement("div");
    await listRooms(root, get as unknown as typeof fetch);
    const asked = () => seen.filter((u) => u.startsWith("/api/rooms"));
    const box = root.querySelector<HTMLInputElement>('input[name="following"]')!;
    expect(box).not.toBeNull();
    expect(box.closest("label")?.textContent?.trim()).toBe("Following");
    expect(box.checked).toBe(true);
    expect(asked()[0]).toBe("/api/rooms?closed_count=1&following=1");
    expect(root.querySelectorAll(".room-row")).toHaveLength(1);

    // Unchecking drops ?following=1 and loads all rooms.
    box.click();
    await vi.waitFor(() => expect(root.querySelectorAll(".room-row")).toHaveLength(2));
    expect(asked().at(-1)).toBe("/api/rooms");
    expect(location.search).toBe("");

    // Checking restores ?following=1 and requests /api/rooms?following=1.
    box.click();
    await vi.waitFor(() => expect(root.querySelectorAll(".room-row")).toHaveLength(1));
    expect(asked().at(-1)).toBe("/api/rooms?following=1");
    expect(location.search).toBe("?following=1");
  });
});
