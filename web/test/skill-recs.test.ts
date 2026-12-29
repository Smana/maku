// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { checkDraft, DraftOnGitHub, renderRecommended, withoutEvidence } from "../src/skill-recs";
import { fetchRecommendations } from "../src/skills-api";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const card = (over: Record<string, unknown> = {}) => ({
  key: "ci_check:chart", rule: "ci_check", suggestion: "Add a skill for check `chart`",
  model: false, removal: false,
  evidence: [{ id: "check:chart", label: "Check: chart", href: "https://github.com/Smana/maku/runs/1" }, { id: "room:3kq7x2ma", label: "Task 3kq7x2ma", href: "/r/3kq7x2ma" }],
  ids: ["check:chart", "room:3kq7x2ma"],
  draft: { title: "skills: Add a skill for chart", body: "skill: generate Add a skill for chart" },
  prompt: "Write one Agent Skill for the repository Smana/maku", ...over,
});

const flush = () => new Promise((r) => setTimeout(r, 0));

describe("the skills Maku suggests", () => {
  it("shows each card's suggestion and evidence as text, with Start a task, Copy prompt and Dismiss for a maintainer", () => {
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: true },
      cards: [card({ suggestion: "<img src=x onerror=alert(1)>" })] }, vi.fn() as unknown as typeof fetch, () => {}, () => {});
    expect(host.querySelector("h2")?.textContent).toBe("Skills");
    expect(host.querySelector("img")).toBeNull();
    expect(host.querySelector(".rec-card p")?.textContent).toContain("<img");
    const acts = [...host.querySelectorAll("button")].map((b) => b.textContent);
    expect(acts).toEqual(expect.arrayContaining(["Start a task to write it", "Copy prompt", "Dismiss", "Find more"]));
    expect(host.querySelectorAll(".rec-evidence a")).toHaveLength(2);
  });

  it("offers a trusted skill as an import the factory opens, not as a task that writes one", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true });
      if (url === "/api/handoffs/h1/check") return jsonResp({ canStart: true, hash: "abc" });
      return jsonResp({ issue: 78, url: "https://github.com/Smana/maku/issues/78" });
    });
    const notes: string[] = [];
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card({ key: "import:terraform-style", rule: "import", suggestion: "Import terraform-style from anthropics/skills", why: "Write Terraform that tflint accepts.", prompt: undefined })] },
      get as unknown as typeof fetch, (m) => notes.push(m), () => {});
    expect(host.querySelector(".rec-rule")?.textContent).toBe("From a trusted source");
    expect(host.querySelector(".rec-why")?.textContent).toBe("Write Terraform that tflint accepts.");
    const b = host.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!;
    expect(b.textContent).toBe("Import it with a pull request");
    b.click();
    const go = await vi.waitFor(() => { const x = host.querySelector<HTMLButtonElement>('button[data-act="rec-start"]'); expect(x).not.toBeNull(); return x!; });
    expect(host.querySelector(".rec-confirm")?.textContent).toContain("it is scanned, and a person merges it.");
    expect(host.querySelector(".rec-confirm")?.textContent).not.toMatch(/cost/i);
    go.click();
    await vi.waitFor(() => expect(notes.at(-1)).toContain("Filed issue #78"));
    expect(notes.at(-1)).toContain("the factory will open the pull request.");
  });

  it("shows a card's title and its detail as two lines of text", () => {
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: false }, findMore: { configured: false },
      cards: [card({ suggestion: "`tflint` keeps failing: 3 issues", detail: "<b>3 tasks</b> · see evidence" })] },
      vi.fn() as unknown as typeof fetch, () => {}, () => {});
    expect(host.querySelector(".rec-suggestion")?.textContent).toBe("`tflint` keeps failing: 3 issues");
    expect(host.querySelector(".rec-detail")?.textContent).toBe("<b>3 tasks</b> · see evidence");
    expect(host.querySelector(".rec-detail b")).toBeNull();
    const copy = host.querySelector<HTMLButtonElement>('button[data-act="rec-copy"]');
    expect(host.querySelector(`#${copy?.getAttribute("aria-describedby")}`)?.className).toBe("rec-suggestion");
  });

  it("shows no detail line when an older broker sends none", () => {
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: false }, findMore: { configured: false },
      cards: [card()] }, vi.fn() as unknown as typeof fetch, () => {}, () => {});
    expect(host.querySelector(".rec-detail")).toBeNull();
  });

  it("gives a reader only Copy prompt", () => {
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: false }, findMore: { configured: true },
      cards: [card({ draft: undefined })] }, vi.fn() as unknown as typeof fetch, () => {}, () => {});
    const acts = [...host.querySelectorAll("button")].map((b) => b.textContent);
    expect(acts).toEqual(["Copy prompt"]);
  });

  it("offers Draft removal pull request, and no prompt, on a removal card", () => {
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card({ key: "remove_unloaded:idle", rule: "remove_unloaded", removal: true, skill: "idle", prompt: undefined })] },
      vi.fn() as unknown as typeof fetch, () => {}, () => {});
    const acts = [...host.querySelectorAll("button")].map((b) => b.textContent);
    expect(acts).toEqual(["Draft removal pull request", "Dismiss"]);
  });

  it("marks a model card", () => {
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: true },
      cards: [card({ model: true, rule: "model", key: "pass:7:1", at: "2026-12-20T10:00:00Z", why: "three failed checks" })] },
      vi.fn() as unknown as typeof fetch, () => {}, () => {});
    expect(host.querySelector(".rec-model")?.textContent).toContain("Suggested by a model from summaries");
  });

  it("shows no section when there is no card and Find more is off", () => {
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false }, cards: [] },
      vi.fn() as unknown as typeof fetch, () => {}, () => {});
    expect(host.childElementCount).toBe(0);
  });

  it("names the card each repeated button acts on", () => {
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card(), card({ key: "ci_check:docs", suggestion: "Docs skill" })] }, vi.fn() as unknown as typeof fetch, () => {}, () => {});
    const dismiss = [...host.querySelectorAll<HTMLButtonElement>('button[data-act="rec-dismiss"]')];
    expect(dismiss).toHaveLength(2);
    const described = dismiss.map((b) => host.querySelector(`#${b.getAttribute("aria-describedby")}`)?.textContent);
    expect(described).toEqual(["Add a skill for check `chart`", "Docs skill"]);
  });

  it("says what Find more does, under the cards", () => {
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: true }, cards: [card()] },
      vi.fn() as unknown as typeof fetch, () => {}, () => {});
    const b = host.querySelector<HTMLButtonElement>('button[data-act="rec-find-more"]')!;
    expect(host.lastElementChild?.contains(b)).toBe(true);
    expect(host.querySelector(`#${b.getAttribute("aria-describedby")}`)?.textContent).toBe("Asks a model for more ideas, from this repository's last 90 days of tasks. Once an hour at most.");
  });

  it("shows inline error on the pressed card and keeps focus on failure for dismiss, draft, and start", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/skills/recommendations/dismiss") return jsonResp({ code: "boom", message: "db down" }, 503);
      if (url === "/api/handoffs") return jsonResp({ code: "boom", message: "handoff down" }, 503);
      return jsonResp({}, 404);
    });
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card(), card({ key: "ci_check:docs", suggestion: "Docs skill" })] }, get as unknown as typeof fetch, () => {}, () => {});
    document.body.replaceChildren(host);
    const first = host.querySelectorAll<HTMLElement>(".rec-card")[0];
    const second = host.querySelectorAll<HTMLElement>(".rec-card")[1];
    const dismiss = first.querySelector<HTMLButtonElement>('button[data-act="rec-dismiss"]')!;
    dismiss.click();
    await vi.waitFor(() => expect(first.querySelector(".suggestion-failed")?.textContent).toBe("That was not saved. Try again."));
    expect(first.querySelector(".suggestion-failed")?.getAttribute("role")).toBe("alert");
    expect(second.querySelector(".suggestion-failed")).toBeNull();
    expect(document.activeElement).toBe(dismiss);
    expect(dismiss.disabled).toBe(false);

    const draft = second.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!;
    draft.click();
    await vi.waitFor(() => expect(second.querySelector(".suggestion-failed")?.textContent).toBe("That was not saved. Try again."));
    expect(document.activeElement).toBe(draft);
    expect(draft.hidden).toBe(false);

    // Start failure returns to the draft button with the inline error on the card.
    const startFail = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true });
      if (url === "/api/handoffs/h1/check") return jsonResp({ canStart: true, hash: "abc" });
      return jsonResp({ code: "boom", message: "start down" }, 503);
    });
    const host2 = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card()] }, startFail as unknown as typeof fetch, () => {}, () => {});
    document.body.replaceChildren(host2);
    const draft2 = host2.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!;
    draft2.click();
    const go = await vi.waitFor(() => { const x = host2.querySelector<HTMLButtonElement>('button[data-act="rec-start"]'); expect(x).not.toBeNull(); return x!; });
    go.click();
    await vi.waitFor(() => expect(host2.querySelector(".rec-card .suggestion-failed")?.textContent).toBe("That was not saved. Try again."));
    expect(draft2.hidden).toBe(false);
    expect(document.activeElement).toBe(draft2);
  });

  it("says when the next Find more pass is possible, with the button disabled", () => {
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true },
      findMore: { configured: true, nextAt: "2026-12-20T11:00:00Z" }, cards: [] }, vi.fn() as unknown as typeof fetch, () => {}, () => {});
    const b = host.querySelector<HTMLButtonElement>('button[data-act="rec-find-more"]');
    expect(b?.disabled).toBe(true);
    expect(host.querySelector(".rec-next")?.textContent).toContain("next pass is possible at");
  });

  it("posts exactly the card's ids on Dismiss, then reloads", async () => {
    let posted: unknown;
    const get = vi.fn(async (_url: string, init?: RequestInit) => { posted = JSON.parse(String(init?.body)); return jsonResp({ dismissed: true }); });
    const reload = vi.fn();
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card({ model: true, rule: "model", key: "pass:7:1", ids: ["check:chart", "check:lint", "pass:7:1"] })] }, get as unknown as typeof fetch, () => {}, reload);
    host.querySelector<HTMLButtonElement>('button[data-act="rec-dismiss"]')!.click();
    await flush();
    expect(get.mock.calls[0][0]).toBe("/api/skills/recommendations/dismiss");
    expect(posted).toEqual({ repo: "Smana/maku", key: "pass:7:1", evidence: ["check:chart", "check:lint", "pass:7:1"] });
    expect(reload).toHaveBeenCalled();
  });

  it("announces a Find more pass that timed out, from its outcome", async () => {
    const get = vi.fn(async () => jsonResp({ outcome: "timeout", cards: [] }, 504));
    const notes: string[] = [];
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: true }, cards: [] },
      get as unknown as typeof fetch, (m) => notes.push(m), () => {});
    host.querySelector<HTMLButtonElement>('button[data-act="rec-find-more"]')!.click();
    await flush();
    expect(notes.at(-1)).toContain("did not answer in time");
  });

  it("under local sign-in, Start a task offers GitHub's pre-filled issue form", async () => {
    const get = vi.fn(async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true })
      : jsonResp({ canStart: false, canStartWhy: "access_unwired" }));
    const open = vi.spyOn(window, "open").mockImplementation(() => null);
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card()] }, get as unknown as typeof fetch, () => {}, () => {});
    host.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!.click();
    await flush(); await flush();
    const link = host.querySelector<HTMLAnchorElement>("a.rec-github");
    expect(link?.href).toMatch(/^https:\/\/github\.com\/Smana\/maku\/issues\/new\?/);
    expect(new URL(link!.href).searchParams.get("labels")).toBe("factory/ready");
    expect(open).toHaveBeenCalled();
    open.mockRestore();
  });
});

describe("checkDraft", () => {
  it("files through the hand-off: create, check, start", async () => {
    const calls: string[] = [];
    const get = vi.fn(async (url: string) => {
      calls.push(url);
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true });
      if (url === "/api/handoffs/h1/check") return jsonResp({ canStart: true, hash: "abc" });
      return jsonResp({ issue: 42, url: "https://github.com/Smana/maku/issues/42" });
    });
    const checked = await checkDraft("Smana/maku", { title: "t", body: "skill: generate x" }, get as unknown as typeof fetch);
    expect(calls).toHaveLength(2); // nothing is filed by the check
    expect((await checked.start()).issue).toBe(42);
    expect(calls).toEqual(["/api/handoffs", "/api/handoffs/h1/check", "/api/handoffs/h1/start"]);
  });

  it("falls back to GitHub's pre-filled form under local sign-in", async () => {
    const get = vi.fn(async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true })
      : jsonResp({ canStart: false, canStartWhy: "not_linked" }));
    await expect(checkDraft("Smana/maku", { title: "t", body: "skill: generate x" }, get as unknown as typeof fetch))
      .rejects.toBeInstanceOf(DraftOnGitHub);
  });

  it("falls back when the create itself refuses not_linked", async () => {
    const get = vi.fn(async () => jsonResp({ error: "not_linked", message: "link" }, 403));
    await expect(checkDraft("Smana/maku", { title: "t", body: "x" }, get as unknown as typeof fetch)).rejects.toBeInstanceOf(DraftOnGitHub);
  });
});

describe("fetchRecommendations", () => {
  it("reads a draft the broker encodes with capitalised keys", async () => {
    const get = vi.fn(async () => jsonResp({ enabled: true, cards: [card({ draft: { Title: "T", Body: "B" } })] }));
    const out = await fetchRecommendations("Smana/maku", get as unknown as typeof fetch);
    expect(out.cards?.[0].draft).toEqual({ title: "T", body: "B" });
  });

  it("reads a refused answer as off and a server error as unavailable", async () => {
    const off = vi.fn(async () => jsonResp({ code: "bad_repository" }, 400));
    expect(await fetchRecommendations("Smana/maku", off as unknown as typeof fetch)).toEqual({ enabled: false });
    const down = vi.fn(async () => jsonResp({ code: "recommendations_unavailable" }, 503));
    expect(await fetchRecommendations("Smana/maku", down as unknown as typeof fetch)).toEqual({ enabled: false, unavailable: true });
  });
});

describe("fix round 1", () => {
  const draft = { title: "t", body: "skill: generate x" };

  it("opens the GitHub form for a writer the hand-off refuses as not_maintainer", async () => {
    const get = vi.fn(async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true })
      : jsonResp({ canStart: false, canStartWhy: "not_maintainer" }));
    await expect(checkDraft("Smana/maku", draft, get as unknown as typeof fetch)).rejects.toBeInstanceOf(DraftOnGitHub);
  });

  it("opens the GitHub form when start refuses not_linked", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true });
      if (url === "/api/handoffs/h1/check") return jsonResp({ canStart: true, hash: "abc" });
      return jsonResp({ error: "not_linked", message: "link" }, 403);
    });
    await expect(checkDraft("Smana/maku", draft, get as unknown as typeof fetch).then((c) => c.start())).rejects.toBeInstanceOf(DraftOnGitHub);
  });

  it("builds no GitHub link for a repository that is not owner/name", async () => {
    const get = vi.fn(async () => jsonResp({ error: "not_linked", message: "Link your account." }, 403));
    const err = await checkDraft("evil/../x?y", draft, get as unknown as typeof fetch).catch((e: unknown) => e);
    expect(err).not.toBeInstanceOf(DraftOnGitHub);
    expect((err as Error).message).toBe("Link your account.");
  });

  it("after a filed draft, clears aria-busy, announces it and reloads", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true });
      if (url === "/api/handoffs/h1/check") return jsonResp({ canStart: true, hash: "abc" });
      return jsonResp({ issue: 42, url: "https://github.com/Smana/maku/issues/42" });
    });
    const notes: string[] = [];
    const reload = vi.fn();
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card()] }, get as unknown as typeof fetch, (m) => notes.push(m), reload);
    const b = host.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!;
    b.click();
    (await vi.waitFor(() => { const go = host.querySelector<HTMLButtonElement>('button[data-act="rec-start"]'); expect(go).not.toBeNull(); return go!; })).click();
    await vi.waitFor(() => expect(reload).toHaveBeenCalled());
    expect(b.hasAttribute("aria-busy")).toBe(false);
    expect(notes.at(-1)).toContain("Filed issue #42");
  });

  it.each([
    ["the plan's ceiling", { budget: { ceilingUSD: 5.1 } }, "It costs up to $5.10."],
    ["that the plan gives none", { budget: {} }, "The plan gives no cost ceiling."],
  ])("asks once before it starts a task, and says %s", async (_, plan, cost) => {
    const calls: string[] = [];
    const get = vi.fn(async (url: string) => {
      calls.push(url);
      return url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true }) : jsonResp({ canStart: true, hash: "abc", plan });
    });
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card()] }, get as unknown as typeof fetch, () => {}, () => {});
    const btn = (act: string) => host.querySelector<HTMLButtonElement>(`button[data-act="${act}"]`);
    btn("rec-draft")!.click();
    expect([btn("rec-draft")!.textContent, btn("rec-draft")!.getAttribute("aria-busy")]).toEqual(["Checking…", "true"]);
    await vi.waitFor(() => expect(btn("rec-start")).not.toBeNull());
    expect(host.querySelector(`#${btn("rec-start")!.getAttribute("aria-describedby")}`)!.textContent).toBe(
      `Files an issue on Smana/maku and starts a task that writes the skill and opens a pull request. ${cost}`);
    btn("rec-start-cancel")!.click();
    expect([btn("rec-start"), btn("rec-draft")!.hidden]).toEqual([null, false]);
    expect(calls).toEqual(["/api/handoffs", "/api/handoffs/h1/check"]); // no start: nothing was filed
  });

  it("reads a network failure as unavailable and says so", async () => {
    const get = vi.fn(async () => { throw new TypeError("network down"); });
    const data = await fetchRecommendations("Smana/maku", get as unknown as typeof fetch);
    expect(data.unavailable).toBe(true);
    const host = renderRecommended("Smana/maku", data, get as unknown as typeof fetch, () => {}, () => {});
    expect(host.textContent).toContain("could not be read");
  });

  it("tailors the notice for a removal draft and only includes safe https URLs", async () => {
    const removalFetch = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true });
      if (url === "/api/handoffs/h1/check") return jsonResp({ canStart: true, hash: "abc" });
      return jsonResp({ issue: 77, url: "https://github.com/Smana/maku/issues/77" });
    });
    const removalNotes: string[] = [];
    const host1 = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card({ key: "remove_unloaded:idle", rule: "remove_unloaded", removal: true, skill: "idle", prompt: undefined })] },
      removalFetch as unknown as typeof fetch, (m) => removalNotes.push(m), () => {});
    host1.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!.click();
    (await vi.waitFor(() => { const go = host1.querySelector<HTMLButtonElement>('button[data-act="rec-start"]'); expect(go).not.toBeNull(); return go!; })).click();
    await vi.waitFor(() => expect(removalNotes.length).toBeGreaterThan(0));
    expect(removalNotes.at(-1)).toContain("Filed removal issue #77");
    expect(removalNotes.at(-1)).toContain("https://github.com/Smana/maku/issues/77");

    const unsafeFetch = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h2", ready: true });
      if (url === "/api/handoffs/h2/check") return jsonResp({ canStart: true, hash: "abc" });
      return jsonResp({ issue: 42, url: "javascript:alert(1)" });
    });
    const unsafeNotes: string[] = [];
    const host2 = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: false },
      cards: [card()] }, unsafeFetch as unknown as typeof fetch, (m) => unsafeNotes.push(m), () => {});
    host2.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!.click();
    (await vi.waitFor(() => { const go = host2.querySelector<HTMLButtonElement>('button[data-act="rec-start"]'); expect(go).not.toBeNull(); return go!; })).click();
    await vi.waitFor(() => expect(unsafeNotes.length).toBeGreaterThan(0));
    expect(unsafeNotes.at(-1)).toBe("Filed issue #42; a run will open the pull request.");
  });

  it("flips Copy prompt to Copied briefly on clipboard success while keeping the notice", async () => {
    vi.useFakeTimers();
    const writeText = vi.fn(async () => {});
    const orig = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    try {
      const notes: string[] = [];
      const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: false }, findMore: { configured: false },
        cards: [card()] }, vi.fn() as unknown as typeof fetch, (m) => notes.push(m), () => {});
      const btn = host.querySelector<HTMLButtonElement>('button[data-act="rec-copy"]')!;
      btn.click();
      await Promise.resolve();
      await Promise.resolve();
      expect(btn.textContent).toBe("Copied");
      expect(notes.at(-1)).toBe("Prompt copied.");
      vi.advanceTimersByTime(2000);
      expect(btn.textContent).toBe("Copy prompt");
    } finally {
      if (orig) Object.defineProperty(navigator, "clipboard", orig);
      else delete (navigator as { clipboard?: unknown }).clipboard;
      vi.useRealTimers();
    }
  });

  it("ignores stale Find more, draft, and Dismiss completions once isCurrent turns false", async () => {
    let resolveFind!: (r: Response) => void;
    let resolveDismiss!: (r: Response) => void;
    let resolveDraft!: (r: Response) => void;
    const get = vi.fn((url: string) => {
      if (url.endsWith("/find-more")) return new Promise<Response>((r) => { resolveFind = r; });
      if (url.endsWith("/dismiss")) return new Promise<Response>((r) => { resolveDismiss = r; });
      if (url === "/api/handoffs") return new Promise<Response>((r) => { resolveDraft = r; });
      return Promise.resolve(jsonResp({}, 404));
    });
    let current = true;
    const notes: string[] = [];
    const reload = vi.fn();
    const host = renderRecommended("Smana/maku", { enabled: true, viewer: { maintainer: true }, findMore: { configured: true },
      cards: [card()] }, get as unknown as typeof fetch, (m) => notes.push(m), reload, () => current);

    host.querySelector<HTMLButtonElement>('button[data-act="rec-find-more"]')!.click();
    host.querySelector<HTMLButtonElement>('button[data-act="rec-dismiss"]')!.click();
    host.querySelector<HTMLButtonElement>('button[data-act="rec-draft"]')!.click();
    const beforeCount = notes.length; // only the synchronous "Asking a model…" notice

    current = false;
    resolveFind(jsonResp({ outcome: "empty", cards: [] }));
    resolveDismiss(jsonResp({ dismissed: true }));
    resolveDraft(jsonResp({ error: "boom", message: "stale error" }, 500));
    await flush();
    await flush();

    expect(notes.length).toBe(beforeCount);
    expect(reload).not.toHaveBeenCalled();
  });
});

describe("the GitHub form for a long draft", () => {
  it("drops the Evidence section only, keeping the sections after it", () => {
    const body = "skill: generate x\n\n## Goal\n\ng\n\n## Evidence\n\n- a\n- b\n\n## Scope\n\ns";
    expect(withoutEvidence(body)).toBe("skill: generate x\n\n## Goal\n\ng\n\n## Scope\n\ns");
    expect(withoutEvidence("a\n\n## Evidence\n\n- e")).toBe("a\n");
    expect(withoutEvidence("no evidence")).toBe("no evidence");
  });

  it("builds a form URL that keeps the Scope past a long Evidence list", async () => {
    const body = "skill: generate x\n\n## Evidence\n\n" + "- evidence line\n".repeat(1000) + "\n## Scope\n\nkeep me";
    const get = vi.fn(async () => jsonResp({ error: "not_linked", message: "link" }, 403));
    const err = await checkDraft("Smana/maku", { title: "t", body }, get as unknown as typeof fetch).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(DraftOnGitHub);
    const sent = new URL((err as DraftOnGitHub).url).searchParams.get("body") ?? "";
    expect(sent).toContain("## Scope\n\nkeep me");
    expect(sent).not.toContain("## Evidence");
  });
});
