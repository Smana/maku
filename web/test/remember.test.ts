// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { rememberAction } from "../src/chat";
import type { RoomEvent } from "../src/conn";
import { fetchRoomRules } from "../src/rules-api";

function said(kind = "human", delivery = "steering"): RoomEvent {
  return {
    v: 1, id: "ev-12", seq: 12, roomId: "3kq7x2ma", actor: { kind, id: `${kind}:bob` }, type: "message", origin: "web",
    ts: "2026-12-27T10:00:00Z", redactions: [], payload: { kind: "chat", delivery, text: "Always run task check first." },
  };
}

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
const can = { canTeach: true, repository: "Smana/maku" };
const press = (act: string) => document.querySelector<HTMLButtonElement>(`button[data-act="${act}"]`)!.click();

afterEach(() => document.body.replaceChildren());

describe("rememberAction", () => {
  it("is offered on a person's message to a run, to a viewer who can write", () => {
    expect(rememberAction(said(), "3kq7x2ma", can)?.textContent).toBe("Remember this");
    expect(rememberAction(said(), "3kq7x2ma", { ...can, canTeach: false })).toBeNull();
    expect(rememberAction(said("agent"), "3kq7x2ma", can)).toBeNull();
    expect(rememberAction(said("human", "none"), "3kq7x2ma", can)).toBeNull();
  });

  it("says where the text goes, posts the edited rule and links its pull request", async () => {
    const get = vi.fn(async () => json({ status: "proposed", message: "Proposed in #57.", url: "https://github.com/Smana/maku/pull/57" }));
    document.body.append(rememberAction(said(), "3kq7x2ma", { ...can, get: get as unknown as typeof fetch })!);
    press("remember");
    const text = document.querySelector("textarea")!;
    expect(document.activeElement).toBe(text);
    expect(document.querySelector(".hint")?.textContent).toBe("Opens a pull request on Smana/maku, visible to everyone who can read it.");
    const count = document.querySelector(".remember-count")!;
    expect(count.textContent).toBe("28 / 500 bytes");
    text.value = "Run é";
    text.dispatchEvent(new Event("input"));
    expect(count.textContent).toBe("6 / 500 bytes");
    text.value = "Run task check.";
    text.dispatchEvent(new Event("input"));
    expect(count.textContent).toBe("15 / 500 bytes");
    press("remember-confirm");
    await vi.waitFor(() => expect(document.querySelector(".remember-ack")?.textContent).toContain("Proposed in #57."));
    const [url, init] = get.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/api/rules");
    expect(JSON.parse(String(init.body))).toEqual({ repository: "Smana/maku", text: "Run task check.", roomID: "3kq7x2ma", seq: 12 });
    expect(document.querySelector<HTMLAnchorElement>(".remember-ack a")?.href).toBe("https://github.com/Smana/maku/pull/57");
    expect(document.querySelector("form")).toBeNull();
  });

  it("links the open pull request when the rule was already proposed", async () => {
    const get = vi.fn(async () => json({ status: "already_proposed", message: "Already proposed in #57.", url: "https://github.com/Smana/maku/pull/57" }));
    document.body.append(rememberAction(said(), "3kq7x2ma", { ...can, get: get as unknown as typeof fetch })!);
    press("remember");
    press("remember-confirm");
    await vi.waitFor(() => expect(document.querySelector(".remember-ack")?.textContent).toContain("Already proposed in #57."));
    expect(document.querySelector<HTMLAnchorElement>(".remember-ack a")?.href).toBe("https://github.com/Smana/maku/pull/57");
  });

  it("keeps the text and shows the reason when it is refused", async () => {
    const get = vi.fn(async () => json({ code: "text_has_secret", message: "No secrets." }, 422));
    document.body.append(rememberAction(said(), "3kq7x2ma", { ...can, get: get as unknown as typeof fetch })!);
    press("remember");
    press("remember-confirm");
    await vi.waitFor(() => expect(document.querySelector(".remember-error")?.textContent).toBe("No secrets."));
    expect(document.querySelector("textarea")?.disabled).toBe(false);
    press("remember-cancel");
    expect(document.activeElement?.textContent).toBe("Remember this");
  });
});

it("a room whose rules cannot be read offers no gesture", async () => {
  expect(await fetchRoomRules("3kq7x2ma", (async () => json({}, 503)) as typeof fetch)).toEqual({ repository: "", canTeach: false });
});
