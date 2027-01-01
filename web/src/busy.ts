// SPDX-License-Identifier: Apache-2.0

// A press that waits for an answer: the button says what it is doing and takes no second press.

import type { Frame } from "./conn";

// busy disables b, marks it aria-busy and shows label until fn settles, then puts back what b was
// before, whatever fn did. fn's result, or its error, is the caller's to report beside the control.
export async function busy<T>(b: HTMLButtonElement, label: string, fn: () => Promise<T>): Promise<T> {
  const was = { children: [...b.childNodes], disabled: b.disabled, focused: document.activeElement === b };
  b.disabled = true;
  b.setAttribute("aria-busy", "true");
  b.replaceChildren(label);
  try {
    return await fn();
  } finally {
    b.disabled = was.disabled;
    b.removeAttribute("aria-busy");
    b.replaceChildren(...was.children);
    // A browser drops the focus from a button it disables: give it back, unless the reader moved on.
    if (was.focused && b.isConnected && (document.activeElement === document.body || !document.activeElement)) b.focus({ preventScroll: true });
  }
}

// answers turns the room's acks into promises, for a press that sends a frame rather than a request:
// wait(seq) settles with that act's ack, or undefined when none came within ms.
export function answers(ms: number) {
  const waiting = new Map<number, (f?: Frame) => void>();
  return {
    wait: (seq: number) => new Promise<Frame | undefined>((done) => {
      const timer = setTimeout(() => settle(), ms);
      const settle = (f?: Frame) => { clearTimeout(timer); waiting.delete(seq); done(f); };
      waiting.set(seq, settle);
    }),
    onAck(f: Frame): void { if (f.clientSeq) waiting.get(f.clientSeq)?.(f); },
  };
}
