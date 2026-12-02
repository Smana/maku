// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { rememberAction } from "../src/chat";
import type { RoomEvent } from "../src/conn";

function steeringEvent(seq = 12, kind = "human"): RoomEvent {
  return {
    v: 1,
    id: `ev-${seq}`,
    seq,
    roomId: "3kq7x2ma",
    actor: { kind, id: `${kind}:bob` },
    type: "message",
    origin: "web",
    ts: "2026-12-01T10:00:00Z",
    redactions: [],
    payload: { kind: "chat", delivery: "steering", text: "Always run task check first." },
  };
}

describe("rememberAction", () => {
  it("returns Remember this only on human steering messages when viewer canTeach", () => {
    const ev = steeringEvent();
    expect(rememberAction(ev, "3kq7x2ma", { canTeach: false })).toBeNull();
    expect(rememberAction(steeringEvent(12, "agent"), "3kq7x2ma", { canTeach: true })).toBeNull();
    expect(
      rememberAction(
        { ...ev, payload: { kind: "chat", delivery: "none", text: "hello" } },
        "3kq7x2ma",
        { canTeach: true },
      ),
    ).toBeNull();

    const btn = rememberAction(ev, "3kq7x2ma", { canTeach: true, repository: "Smana/maku", class: "docs" });
    expect(btn).not.toBeNull();
    expect(btn?.textContent).toBe("Remember this");
  });

  it("moves focus to confirm on open, returns focus to Remember this on cancel, and posts {repository, text, class, roomID, seq}", async () => {
    const posts: { url: string; body: unknown }[] = [];
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      posts.push({ url, body: JSON.parse(String(init?.body)) });
      return new Response(
        JSON.stringify({
          lesson: {
            id: "L-12",
            number: 12,
            version: 1,
            state: "active",
            text: "Always run task check first.",
            class: "docs",
            paths: [],
            taughtBy: "bob",
            source: "/r/3kq7x2ma#12",
            recallCount: 0,
            lastRecalledAt: null,
            notRelevantCount: 0,
            createdAt: "2026-12-01T10:00:00Z",
            updatedAt: "2026-12-01T10:00:00Z",
          },
        }),
        { status: 201, headers: { "Content-Type": "application/json" } },
      );
    });

    const host = document.createElement("div");
    document.body.append(host);
    try {
      const btn = rememberAction(steeringEvent(12), "3kq7x2ma", {
        canTeach: true,
        repository: "Smana/maku",
        class: "docs",
        get: get as unknown as typeof fetch,
      })!;
      host.append(btn);

      // Open editor -> focus moves to confirm button.
      btn.click();
      const confirmBtn = host.querySelector<HTMLButtonElement>('button[data-act="remember-confirm"]')!;
      const cancelBtn = host.querySelector<HTMLButtonElement>('button[data-act="remember-cancel"]')!;
      expect(confirmBtn).not.toBeNull();
      expect(document.activeElement).toBe(confirmBtn);

      // Cancel -> editor closes and focus returns to Remember this.
      cancelBtn.click();
      expect(host.querySelector('button[data-act="remember-confirm"]')).toBeNull();
      expect(document.activeElement).toBe(btn);

      // Reopen and confirm -> posts exact payload and shows acknowledgment.
      btn.click();
      const confirmAgain = host.querySelector<HTMLButtonElement>('button[data-act="remember-confirm"]')!;
      confirmAgain.click();

      await vi.waitFor(() => expect(posts).toHaveLength(1));
      expect(posts[0]).toEqual({
        url: "/api/lessons",
        body: {
          repository: "Smana/maku",
          text: "Always run task check first.",
          class: "docs",
          roomID: "3kq7x2ma",
          seq: 12,
        },
      });
      await vi.waitFor(() => expect(host.querySelector(".remember-ack")?.textContent).toContain("L-12"));
      expect(host.querySelector(".remember-ack")?.textContent).toContain("Always run task check first.");
    } finally {
      host.remove();
    }
  });
});
