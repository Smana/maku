// SPDX-License-Identifier: Apache-2.0
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountDock } from "../src/dock";

// A dock as room.ts builds it, with a stand-in composer: its field, a radio, Send and a receipt.
function page(draft = "") {
  document.body.innerHTML = `<main><button id="elsewhere">Retry</button></main>
    <footer class="page-dock"><div class="composer">
      <div class="composer-field"><textarea></textarea></div><button class="send">Send</button>
      <div class="composer-row"><span class="notice"></span><span class="steer-receipt" hidden></span><span class="composer-count" hidden></span></div>
    </div></footer>`;
  const dock = document.querySelector<HTMLElement>(".page-dock")!;
  const composer = dock.querySelector<HTMLElement>(".composer")!;
  const text = dock.querySelector("textarea")!;
  text.value = draft;
  const resized = vi.fn();
  const d = mountDock(dock, composer, resized);
  const elsewhere = document.querySelector<HTMLButtonElement>("#elsewhere")!;
  const press = (e: Element, type: string) => e.dispatchEvent(new MouseEvent(type, { bubbles: true }));
  return { dock, composer, text, d, resized, elsewhere, press, rest: () => dock.hasAttribute("data-rest"),
    type(v: string) { text.value = v; text.dispatchEvent(new Event("input", { bubbles: true })); } };
}
const settle = () => vi.advanceTimersByTimeAsync(1);

describe("the dock at rest", () => {
  beforeEach(() => { vi.useFakeTimers(); });
  afterEach(() => { vi.useRealTimers(); document.body.replaceChildren(); });

  it("rests while the composer is empty, and opens on focus: always the same field", async () => {
    const p = page();
    expect(p.rest()).toBe(true);
    expect(p.dock.querySelector(".composer-field > kbd")?.textContent).toBe("/");
    p.text.focus();
    expect(p.rest()).toBe(false);
    expect(document.activeElement).toBe(p.text);
    expect(p.dock.querySelector("textarea")).toBe(p.text);
    p.text.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    await settle();
    expect(p.rest()).toBe(true);
    expect(p.dock.querySelector("textarea")).toBe(p.text);
  });

  it("opens on a restored draft, and on text put in it by the page", async () => {
    expect(page("half a thought").rest()).toBe(false);
    const p = page();
    p.text.value = "use as agent note"; // prefillGuide: no input event, then the focus
    p.d.sync();
    expect(p.rest()).toBe(false);
  });

  it.each([
    ["text", (p: ReturnType<typeof page>) => p.type("a draft")],
    ["a send in progress", (p: ReturnType<typeof page>) => p.composer.querySelector(".send")!.setAttribute("aria-busy", "true")],
    ["an error", (p: ReturnType<typeof page>) => { p.composer.querySelector(".notice")!.textContent = "Too long to send."; }],
    ["a receipt", (p: ReturnType<typeof page>) => {
      const r = p.composer.querySelector<HTMLElement>(".steer-receipt")!;
      r.textContent = "Your steer is on its way.";
      r.hidden = false;
    }],
  ])("stays open while it holds %s, whatever is pressed", async (_, hold) => {
    const p = page();
    p.text.focus();
    hold(p);
    await settle();
    p.text.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    p.text.blur();
    await settle();
    expect(p.rest()).toBe(false);
  });

  it("folds only once a press elsewhere has landed, so nothing moves under the pointer", async () => {
    const p = page();
    p.text.focus();
    p.press(p.elsewhere, "pointerdown");
    p.text.blur();
    await settle();
    expect(p.rest()).toBe(false); // the button is still where it was pressed
    p.press(p.elsewhere, "pointerup");
    p.press(p.elsewhere, "click");
    expect(p.rest()).toBe(false);
    await settle();
    expect(p.rest()).toBe(true);
  });

  it("folds after a press that never clicks: a drag, or a scroll that takes the touch", async () => {
    const p = page();
    p.text.focus();
    p.press(p.elsewhere, "pointerdown");
    p.text.blur();
    p.press(p.elsewhere, "pointercancel");
    await settle();
    expect(p.rest()).toBe(true);
  });

  it("tells the page each time its height changes, and nothing when it does not", async () => {
    const p = page();
    p.resized.mockClear();
    p.d.sync();
    expect(p.resized).not.toHaveBeenCalled();
    p.text.focus();
    expect(p.resized).toHaveBeenCalledTimes(1);
  });

  it("never rests a dock whose composer is hidden: a watcher's, a sealed room's", () => {
    const p = page();
    p.composer.hidden = true;
    p.d.sync();
    expect(p.rest()).toBe(false);
  });

  it("stops listening once disposed", async () => {
    const p = page();
    p.d.dispose();
    p.text.focus();
    expect(p.rest()).toBe(true);
  });
});
