// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { KEYS, mountShortcuts, typing } from "../src/shortcuts";

const mounted: { dispose(): void }[] = [];
afterEach(() => {
  for (const m of mounted.splice(0)) m.dispose();
  document.body.replaceChildren();
});

function page() {
  const calls: string[] = [];
  const h = (k: string) => () => { calls.push(k); };
  const s = mountShortcuts({ n: h("n"), f: h("f"), "[": h("["), "]": h("]"), "/": h("/"), x: () => false });
  mounted.push(s);
  document.body.append(s.button);
  return { s, calls };
}

const press = (target: EventTarget, key: string, init: KeyboardEventInit = {}) => {
  const e = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init });
  target.dispatchEvent(e);
  return e;
};

const field = (html: string) => {
  const d = document.createElement("div");
  d.innerHTML = html;
  document.body.append(d);
  return d.firstElementChild as HTMLElement;
};

describe("typing", () => {
  it.each([
    ["a text input", "<input type=text>", true],
    ["a search input", "<input type=search>", true],
    ["a textarea", "<textarea></textarea>", true],
    ["a select", "<select><option>a</option></select>", true],
    ["an editable element", "<div contenteditable=true></div>", true],
    ["a radio", "<input type=radio>", false],
    ["a checkbox", "<input type=checkbox>", false],
    ["a button", "<button>b</button>", false],
    ["a link", "<a href=#x>x</a>", false],
  ])("%s", (_, html, want) => expect(typing(field(html))).toBe(want));
});

describe("the room's shortcuts", () => {
  it.each(["n", "f", "[", "]", "/"])("%s runs its handler and takes the key", (k) => {
    const { calls } = page();
    const e = press(document.body, k);
    expect(calls).toEqual([k]);
    expect(e.defaultPrevented).toBe(true); // "/" must not type into the field it focuses
  });

  it.each(["n", "f", "[", "]", "/", "?"])("%s does nothing while focus is in a text field", (k) => {
    const { s, calls } = page();
    for (const html of ["<input type=text>", "<textarea></textarea>", "<select><option>a</option></select>", "<div contenteditable=true></div>"]) {
      const e = press(field(html), k);
      expect(e.defaultPrevented).toBe(false);
    }
    expect(calls).toEqual([]);
    expect(s.help.open).toBe(false);
  });

  it.each([
    ["Ctrl", { ctrlKey: true }],
    ["Meta", { metaKey: true }],
    ["Alt", { altKey: true }],
    ["an IME composition", { isComposing: true }],
  ])("ignores a key with %s", (_, init) => {
    const { calls } = page();
    press(document.body, "n", init);
    expect(calls).toEqual([]);
  });

  it("works from a radio or a button, which take no text", () => {
    const { calls } = page();
    press(field("<input type=radio>"), "f");
    press(field("<button>b</button>"), "n");
    expect(calls).toEqual(["f", "n"]);
  });

  it("leaves a key whose handler had nothing to do to the page", () => {
    page();
    expect(press(document.body, "x").defaultPrevented).toBe(false);
    expect(press(document.body, "q").defaultPrevented).toBe(false);
  });

  it("opens the help with ?, Shift included, listing every key, and is inert inside it", () => {
    const { s, calls } = page();
    press(document.body, "?", { shiftKey: true });
    expect(s.help.open).toBe(true);
    expect(s.help.tagName).toBe("DIALOG");
    expect(document.getElementById(s.help.getAttribute("aria-labelledby")!)?.textContent).toBe("Keyboard shortcuts");
    expect([...s.help.querySelectorAll("dt kbd")].map((k) => k.textContent)).toEqual(KEYS.map(([k]) => k));
    expect([...s.help.querySelectorAll("dd")].map((d) => d.textContent)).toEqual(KEYS.map(([, w]) => w));
    // Esc is the dialog's own; its Close button submits a method=dialog form.
    expect(s.help.querySelector<HTMLFormElement>("form")!.getAttribute("method")).toBe("dialog");
    press(s.help.querySelector("button")!, "n");
    expect(calls).toEqual([]);
  });

  it("opens the help from its button, which names its key", () => {
    const { s } = page();
    expect(s.button.getAttribute("aria-keyshortcuts")).toBe("?");
    s.button.click();
    expect(s.help.open).toBe(true);
  });

  it("stops listening and takes its dialog away when disposed", () => {
    const fn = vi.fn();
    const s = mountShortcuts({ n: fn });
    s.dispose();
    press(document.body, "n");
    expect(fn).not.toHaveBeenCalled();
    expect(document.querySelector("dialog.keys-help")).toBeNull();
  });
});

describe("a page that is no longer shown", () => {
  it("keeps quiet, so the page that replaced it answers", () => {
    let shown = true;
    const fn = vi.fn();
    const s = mountShortcuts({ n: fn }, { active: () => shown });
    shown = false;
    const e = new KeyboardEvent("keydown", { key: "n", bubbles: true, cancelable: true });
    document.body.dispatchEvent(e);
    expect(fn).not.toHaveBeenCalled();
    expect(e.defaultPrevented).toBe(false);
    s.dispose();
  });
});
