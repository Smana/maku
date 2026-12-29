// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { disclosure, inWindow } from "../src/disclosure";

afterEach(() => { vi.restoreAllMocks(); document.body.replaceChildren(); });
const mount = () => {
  document.body.innerHTML = '<button id="b">More</button><div id="p"><a hidden href="/x">x</a><select></select></div><button id="o">Other</button>';
  const get = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
  const [btn, panel] = [get<HTMLButtonElement>("b"), get("p")];
  disclosure(btn, panel);
  return { btn, panel, other: get("o") };
};

describe("inWindow", () => {
  it.each([
    ["fits where it hangs", 1152, 1408, 1440, 0],
    ["leaves the window on the left", -144, 121, 768, 152],
    ["leaves it on the right", 600, 900, 768, -140],
    ["is wider than the window: its left edge wins", -10, 400, 390, 18],
  ])("%s", (_, left, right, width, dx) => expect(inWindow(left, right, width)).toBe(dx));
});

describe("disclosure", () => {
  it("opens on a press with the focus on its first control, and says so on the button", () => {
    const { btn, panel } = mount();
    expect([panel.hidden, btn.getAttribute("aria-expanded")]).toEqual([true, "false"]);
    btn.click();
    expect([panel.hidden, btn.getAttribute("aria-expanded")]).toEqual([false, "true"]);
    expect(document.activeElement).toBe(panel.querySelector("select"));
  });
  it.each([
    ["Escape, the focus back on the button", (m: ReturnType<typeof mount>) => { m.panel.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })); expect(document.activeElement).toBe(m.btn); }],
    ["a press elsewhere", (m: ReturnType<typeof mount>) => m.other.click()],
    ["the focus going elsewhere", (m: ReturnType<typeof mount>) => m.other.focus()],
    ["a second press", (m: ReturnType<typeof mount>) => m.btn.click()],
  ])("closes on %s", (_, act) => {
    const m = mount();
    m.btn.click();
    act(m);
    expect(m.panel.hidden).toBe(true);
  });
  it("stays open and keeps focus inside when the press repaints the panel, though the button pressed is gone from it", () => {
    const { btn, panel } = mount();
    btn.click();
    const act = document.createElement("button");
    const status = document.createElement("p");
    status.tabIndex = -1;
    status.textContent = "Done.";
    act.addEventListener("click", () => {
      panel.replaceChildren(status);
      status.focus();
    });
    panel.append(act);
    act.focus();
    act.click();
    expect([panel.textContent, panel.hidden, panel.contains(document.activeElement)]).toEqual(["Done.", false, true]);
    expect(document.activeElement).toBe(status);
  });
  it("slides an open panel back into the window", () => {
    const { btn, panel } = mount();
    vi.spyOn(panel, "getBoundingClientRect").mockReturnValue({ left: -144, right: 121 } as DOMRect);
    vi.spyOn(document.documentElement, "clientWidth", "get").mockReturnValue(768);
    btn.click();
    expect(panel.style.translate).toBe("152px 0");
  });
});
