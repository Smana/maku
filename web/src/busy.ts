// SPDX-License-Identifier: Apache-2.0

// A press that waits for an answer: the button says what it is doing and takes no second press.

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
    if (was.focused && b.isConnected && (document.activeElement === document.body || !document.activeElement)) b.focus();
  }
}
