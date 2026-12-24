// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountPin, type Pin } from "../src/pin";
import { trackPinned } from "../src/pinned";
import { mountStrip } from "../src/strip";

const headerH = () => document.documentElement.style.getPropertyValue("--header-h");

describe("the row that keeps Stop on screen", () => {
  let position = "static", top = 300, live = true;
  let pin: Pin | undefined;
  let untrack = () => {};
  beforeEach(() => {
    position = "static"; top = 300; live = true;
    vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
  });
  afterEach(() => { pin?.dispose(); pin = undefined; untrack(); vi.unstubAllGlobals(); document.documentElement.removeAttribute("style"); document.body.replaceChildren(); });

  function mount() {
    const header = document.createElement("header");
    header.style.position = position;
    Object.defineProperty(header, "offsetHeight", { value: 200 });
    const strip = mountStrip(header);
    const stop = Object.assign(document.createElement("button"), { textContent: "Stop" });
    const control = Object.assign(document.createElement("span"), { className: "stop-control" });
    control.append(stop);
    strip.stopSlot.append(control);
    document.body.replaceChildren(header);
    const slot = header.querySelector<HTMLElement>(".band-pin")!;
    const acts = slot.querySelector<HTMLElement>(".band-acts")!;
    slot.getBoundingClientRect = () => ({ top, width: 180, height: 44 }) as DOMRect;
    untrack = trackPinned({ header });
    pin = mountPin(header, slot, () => live);
    const scroll = (to: number) => { top = to; dispatchEvent(new Event("scroll")); };
    return { slot, acts, stop, control, scroll, pinned: () => acts.hasAttribute("data-pinned") };
  }

  it("holds the row at the top once it would scroll away, its place kept, and gives it back", () => {
    const p = mount();
    expect([p.pinned(), headerH()]).toEqual([false, "57px"]); // a jump down the page meets the row
    p.scroll(-900);
    expect([p.pinned(), p.slot.style.height, p.slot.style.width]).toEqual([true, "44px", "180px"]);
    p.scroll(300);
    expect([p.pinned(), p.slot.style.height, p.slot.style.width]).toEqual([false, "", ""]);
  });
  it("moves the one Stop, which keeps the focus", () => {
    const p = mount();
    p.stop.focus();
    p.scroll(-900);
    expect(document.querySelectorAll(".stop-control")).toHaveLength(1);
    expect(document.activeElement).toBe(p.stop);
  });
  it("lets go when the run ends, and holds again when one starts", () => {
    const p = mount();
    p.scroll(-900);
    live = false;
    pin!.refresh();
    expect([p.pinned(), headerH()]).toEqual([false, "0px"]);
    live = true;
    pin!.refresh();
    expect(p.pinned()).toBe(true);
  });
  it("follows the Stop control: hidden, there is nothing to hold", async () => {
    const p = mount();
    p.scroll(-900);
    p.control.hidden = true;
    await vi.waitFor(() => expect(p.pinned()).toBe(false));
    p.control.hidden = false;
    await vi.waitFor(() => expect(p.pinned()).toBe(true));
  });
  it("does nothing where the whole header stays", () => {
    position = "sticky";
    const p = mount();
    p.scroll(-900);
    expect([p.pinned(), headerH()]).toEqual([false, "200px"]);
  });
  it("counts the height of a Stop being confirmed, and stays under the unsandboxed banner", () => {
    const p = mount();
    document.documentElement.style.setProperty("--banner-h", "30px");
    Object.defineProperty(p.acts, "offsetHeight", { value: 120 });
    p.scroll(40);
    expect(p.pinned()).toBe(false);
    p.scroll(35);
    expect([p.pinned(), headerH()]).toEqual([true, "120px"]);
  });
  it("leaves nothing behind when the page goes", () => {
    const p = mount();
    p.scroll(-900);
    pin!.dispose();
    expect([p.pinned(), headerH()]).toEqual([false, "0px"]);
  });
});
