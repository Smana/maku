// SPDX-License-Identifier: Apache-2.0

// What a part of a page shows before it has data, when it could not be read, and when there is none.
// The page's shell stays around each of them.

function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  e.className = cls;
  e.textContent = text;
  return e;
}

export function loadingSkeleton(label: string, rows = 3): HTMLElement {
  const wrap = el("div", "skeleton");
  wrap.setAttribute("role", "status");
  wrap.setAttribute("aria-label", label);
  for (let i = 0; i < rows; i++) wrap.append(el("div", "sk-msg"));
  return wrap;
}

// renderFetchError is a failed read's message beside a real Retry button.
// The button says "Retry", so the message does not.
export function renderFetchError(message: string, onRetry: () => void): HTMLElement {
  const box = el("div", "fetch-error");
  const p = el("p", "notice", message.replace(/\s*Retry\.$/, ""));
  p.setAttribute("role", "alert");
  const retry = el("button", "", "Retry");
  retry.type = "button";
  retry.dataset.act = "retry";
  retry.onclick = onRetry;
  box.append(p, retry);
  return box;
}

// emptyState says what the thing is and how to get one; action is the way, a button or a link.
export function emptyState(o: { title: string; body: string; action?: Node }): HTMLElement {
  const box = el("section", "empty-state");
  box.append(el("h2", "", o.title), el("p", "", o.body));
  if (o.action) box.append(o.action);
  return box;
}
