// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { mountRoomSkills } from "../src/room-skills";

const resp = (b: unknown) => new Response(JSON.stringify(b), { status: 200, headers: { "Content-Type": "application/json" } });

const room = {
  enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, stopped: ["chart-check"],
  runs: [
    { runID: "aaaaaaaa", role: "implementer", commit: "0123456789", outcome: "pinned", offered: ["chart-check", "release"],
      refused: { big: "skill_md_too_large" }, loaded: ["chart-check"], stoppedAfterLoad: ["chart-check"], at: "2026-12-20T10:00:00Z" },
    { runID: "cccccccc", role: "tester", commit: "0123456789", outcome: "pinned", offered: ["release"],
      refused: {}, loaded: [], stoppedAfterLoad: [], at: "2026-12-20T11:00:00Z" },
  ],
};

describe("mountRoomSkills", () => {
  it("lists each run's offered and loaded skills, refusals, and the later-stopped flag", async () => {
    const get = vi.fn(async () => resp(room));
    const host = document.createElement("div");
    await mountRoomSkills(host, "bbbbbbbb", get as unknown as typeof fetch).refresh();

    expect(host.textContent).toContain("Run aaaaaaaa · implementer · commit 0123456");
    expect(host.textContent).toContain("Loaded: chart-check");
    expect(host.textContent).toContain("Offered, not loaded: release");
    expect(host.textContent).toContain("Not offered: big (SKILL.md is over 32 KiB)");
    expect(host.textContent).toContain("Offered, not loaded: release");
    const flag = host.querySelector(".room-skills-flag");
    expect(flag?.querySelector("strong")?.textContent).toBe("Stopped after load:");
    expect(flag?.textContent).toContain("Stopped after load: chart-check. This run keeps the text it loaded");
    // Run skills has the lessons block's header: a title, and the way to the Skills tab.
    expect(host.querySelector(".room-lessons-header h3.room-lessons-title")?.textContent).toBe("Run skills"); // under Run setup's h2
    const manage = host.querySelector<HTMLAnchorElement>(".room-lessons-header a.room-lessons-manage");
    expect(manage?.textContent).toBe("Manage skills");
    expect(manage?.getAttribute("href")).toBe("/learning?repo=Smana%2Fmaku&tab=skills");
    // One Stop per distinct skill not already stopped: "release" once, across both runs; none for chart-check.
    const stops = host.querySelectorAll('button[data-act="stop-skill"]');
    expect(stops).toHaveLength(1);
    // It stops offering one skill, not the task: its words say so, and it wears the quiet secondary
    // style, never the room's destructive Stop.
    expect(stops[0].textContent).toBe("Stop offering release");
    expect(stops[0].classList.contains("secondary")).toBe(true);
    expect(stops[0].classList.contains("destructive")).toBe(false);
  });

  it("sets the ids in mono: the run, the commit, each skill and the skill a Stop names", async () => {
    const host = document.createElement("div");
    await mountRoomSkills(host, "bbbbbbbb", vi.fn(async () => resp(room)) as unknown as typeof fetch).refresh();
    const first = host.querySelector(".room-skills-run")!;
    expect([...first.querySelectorAll("code")].map((c) => c.textContent)).toEqual(["aaaaaaaa", "0123456", "chart-check", "release", "big", "chart-check"]);
    expect(host.querySelector('button[data-act="stop-skill"] code')?.textContent).toBe("release");
  });

  it("stops a skill with a reason through the shared form, then refreshes", async () => {
    let posted = "";
    const get = vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === "POST") { posted = String(init.body); return resp({ skill: { name: "release", state: "stopped" } }); }
      return resp(room);
    });
    const host = document.createElement("div");
    await mountRoomSkills(host, "bbbbbbbb", get as unknown as typeof fetch).refresh();

    (host.querySelector('button[data-act="stop-skill"]') as HTMLButtonElement).click();
    const form = host.querySelector('form[data-act="stop-skill-reason"]') as HTMLFormElement;
    expect(form).not.toBeNull();
    (form.querySelector("textarea") as HTMLTextAreaElement).value = "Wrong target.";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(posted).toContain('"action":"stop"'));
    expect(posted).toContain("Wrong target.");
    await vi.waitFor(() => expect(get.mock.calls.filter(([, init]) => !init || init.method !== "POST").length).toBe(2));
    expect(host.textContent).toContain("release stopped");
  });

  it("keeps an open stop form and its typed reason across a refresh, and Cancel restores the buttons", async () => {
    const get = vi.fn(async () => resp(room));
    const host = document.createElement("div");
    const panel = mountRoomSkills(host, "bbbbbbbb", get as unknown as typeof fetch);
    await panel.refresh();
    (host.querySelector('button[data-act="stop-skill"]') as HTMLButtonElement).click();
    const ta = host.querySelector("textarea") as HTMLTextAreaElement;
    ta.value = "half-typed";
    await panel.refresh();
    expect(host.querySelector("textarea")).toBe(ta);
    expect(ta.value).toBe("half-typed");
    (host.querySelector('button[data-act="cancel-stop-skill"]') as HTMLButtonElement).click();
    expect(host.querySelector("form")).toBeNull();
    expect(host.querySelectorAll('button[data-act="stop-skill"]')).toHaveLength(1);
  });

  it("replays a refresh skipped while the stop form was open once Cancel is pressed", async () => {
    let body: unknown = room;
    const get = vi.fn(async () => resp(body));
    const host = document.createElement("div");
    const panel = mountRoomSkills(host, "bbbbbbbb", get as unknown as typeof fetch);
    await panel.refresh();
    (host.querySelector('button[data-act="stop-skill"]') as HTMLButtonElement).click();
    body = { ...room, runs: [{ ...room.runs[1], runID: "dddddddd" }] };
    await panel.refresh(); // skipped: the form is open
    expect(host.textContent).not.toContain("dddddddd");
    (host.querySelector('button[data-act="cancel-stop-skill"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(host.textContent).toContain("Run dddddddd"));
  });

  it("marks a stopped offered-not-loaded skill and tones the notice", async () => {
    const body = { ...room, stopped: ["release"], runs: [{ ...room.runs[1], offered: ["release"] }] };
    const host = document.createElement("div");
    await mountRoomSkills(host, "bbbbbbbb", vi.fn(async () => resp(body)) as unknown as typeof fetch).refresh();
    expect(host.textContent).toContain("Offered, not loaded: release (stopped)");
    // A success notice must not interrupt a screen reader: status, not alert.
    expect(host.querySelector(".room-skills-notice")?.getAttribute("role")).toBe("status");
  });

  it("renders nothing when disabled or when no run was pinned", async () => {
    for (const body of [{ enabled: false }, { enabled: true, runs: [] }]) {
      const host = document.createElement("div");
      await mountRoomSkills(host, "bbbbbbbb", vi.fn(async () => resp(body)) as unknown as typeof fetch).refresh();
      expect(host.childElementCount).toBe(0);
    }
  });

  it("skips redrawing when a repeat refresh returns identical data, keeping button identity and focus", async () => {
    let body: unknown = room;
    const get = vi.fn(async () => resp(body));
    const host = document.createElement("div");
    document.body.append(host);
    try {
      const panel = mountRoomSkills(host, "bbbbbbbb", get as unknown as typeof fetch);
      await panel.refresh();
      const stopBtn = host.querySelector<HTMLButtonElement>('button[data-act="stop-skill"]')!;
      const manageLink = host.querySelector<HTMLAnchorElement>("a.room-lessons-manage")!;
      stopBtn.focus();
      expect(document.activeElement).toBe(stopBtn);

      await panel.refresh();
      expect(host.querySelector('button[data-act="stop-skill"]')).toBe(stopBtn);
      expect(host.querySelector("a.room-lessons-manage")).toBe(manageLink);
      expect(document.activeElement).toBe(stopBtn);

      body = { ...room, runs: [{ ...room.runs[1], runID: "eeeeeeee" }] };
      await panel.refresh();
      expect(host.textContent).toContain("Run eeeeeeee");
    } finally {
      host.remove();
    }
  });

  it("restores focus to the Stop button when closing an inline stop form with Cancel or Escape", async () => {
    const get = vi.fn(async () => resp(room));
    const host = document.createElement("div");
    document.body.append(host);
    try {
      const panel = mountRoomSkills(host, "bbbbbbbb", get as unknown as typeof fetch);
      await panel.refresh();
      const stopBtn = host.querySelector<HTMLButtonElement>('button[data-act="stop-skill"]')!;
      stopBtn.click();
      host.querySelector<HTMLButtonElement>('button[data-act="cancel-stop-skill"]')!.click();
      expect(document.activeElement).toBe(stopBtn);
      await new Promise((r) => setTimeout(r, 0));
      expect(document.activeElement).toBe(stopBtn);

      stopBtn.click();
      host.querySelector<HTMLTextAreaElement>("textarea")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      expect(host.querySelector("form")).toBeNull();
      expect(document.activeElement).toBe(stopBtn);
    } finally {
      host.remove();
    }
  });
});
