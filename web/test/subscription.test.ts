// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { nav } from "../src/api";
import { mountFollowButton } from "../src/subscription";

describe("mountFollowButton", () => {
  it("disables and marks aria-busy while in flight and suppresses double-clicks", async () => {
    let resolveReq!: (r: Response) => void;
    const calls: { url: string; method: string; body?: string }[] = [];
    const get = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(input), method: init?.method ?? "GET", body: typeof init?.body === "string" ? init.body : undefined });
      return new Promise<Response>((res) => { resolveReq = res; });
    });
    const follow = mountFollowButton({ kind: "room", id: "3kq7x2ma", initial: false, get: get as unknown as typeof fetch });
    expect([follow.button.disabled, follow.button.getAttribute("aria-busy")]).toEqual([false, null]);

    follow.button.click();
    expect(follow.button.disabled).toBe(true);
    expect(follow.button.getAttribute("aria-busy")).toBe("true");
    // Second click while in flight is ignored.
    follow.button.click();
    expect(calls).toHaveLength(1);

    resolveReq(new Response(JSON.stringify({ kind: "room", id: "3kq7x2ma", mode: "follow" }), { status: 200 }));
    await vi.waitFor(() => expect(follow.button.disabled).toBe(false));
    expect(follow.button.getAttribute("aria-busy")).toBeNull();
    expect([follow.button.textContent, follow.button.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
  });

  it("suppresses onError when a 401 triggers SignInRequired", async () => {
    const origGo = nav.go;
    nav.go = vi.fn();
    try {
      const errors: string[] = [];
      const get = vi.fn(async () => new Response("", { status: 401 }));
      const follow = mountFollowButton({
        kind: "project",
        id: "k3f7a2qz",
        initial: false,
        get: get as unknown as typeof fetch,
        onError: (m) => errors.push(m),
      });
      follow.button.click();
      await vi.waitFor(() => expect(follow.button.disabled).toBe(false));
      expect(nav.go).not.toHaveBeenCalled(); // the page stays; one line offers to sign in again
      expect(errors).toEqual([]);
      expect(follow.button.getAttribute("aria-pressed")).toBe("false");
    } finally {
      nav.go = origGo;
    }
  });

  it("mutes a room whose follow is inherited from a project, then clears inherited so re-follow uses follow", async () => {
    const calls: { url: string; method: string; body?: string }[] = [];
    const get = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(input), method: init?.method ?? "GET", body: typeof init?.body === "string" ? init.body : undefined });
      return init?.method === "DELETE"
        ? new Response(null, { status: 204 })
        : new Response(JSON.stringify({ kind: "room", id: "3kq7x2ma", mode: "ok" }), { status: 200 });
    });
    const follow = mountFollowButton({
      kind: "room",
      id: "3kq7x2ma",
      initial: true,
      inherited: true,
      get: get as unknown as typeof fetch,
    });
    expect([follow.button.textContent, follow.button.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);

    // Unfollowing an inherited room sends PUT {"mode":"mute"} instead of DELETE.
    follow.button.click();
    await vi.waitFor(() => expect(follow.button.getAttribute("aria-pressed")).toBe("false"));
    expect(calls[0]).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "PUT", body: '{"mode":"mute"}' });

    // Re-following sends PUT {"mode":"follow"}.
    follow.button.click();
    await vi.waitFor(() => expect(follow.button.getAttribute("aria-pressed")).toBe("true"));
    expect(calls[1]).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "PUT", body: '{"mode":"follow"}' });

    // Subsequent unfollow is no longer inherited, so it sends DELETE.
    follow.button.click();
    await vi.waitFor(() => expect(follow.button.getAttribute("aria-pressed")).toBe("false"));
    expect(calls[2]).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "DELETE", body: undefined });
  });

  it("ignores stale background refresh .set() calls when a newer user toggle occurred", async () => {
    const get = vi.fn(async () => new Response(JSON.stringify({ kind: "room", id: "3kq7x2ma", mode: "follow" }), { status: 200 }));
    const follow = mountFollowButton({ kind: "room", id: "3kq7x2ma", initial: false, get: get as unknown as typeof fetch });
    const staleEpoch = follow.epoch();

    // User clicks Follow and succeeds.
    follow.button.click();
    await vi.waitFor(() => expect(follow.isFollowing()).toBe(true));

    // A stale refresh started before the click arrives with following=false: must be ignored.
    follow.set(false, { ifEpoch: staleEpoch });
    expect([follow.isFollowing(), follow.button.getAttribute("aria-pressed")]).toEqual([true, "true"]);

    // A fresh refresh started after the click has matching epoch and updates normally.
    const freshEpoch = follow.epoch();
    follow.set(false, { ifEpoch: freshEpoch });
    expect([follow.isFollowing(), follow.button.getAttribute("aria-pressed")]).toEqual([false, "false"]);
  });
});
