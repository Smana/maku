// SPDX-License-Identifier: Apache-2.0

// A block redrawn from fresher data keeps the reader's place in it: each fold as they left it, and the
// focus on the same control. A row that may move carries data-keep, its own name; what is inside is found
// again by its row, its kind and its rank there.

const controls = "a, button, input, select, textarea, summary";

function names(host: HTMLElement, selector: string): Map<string, HTMLElement> {
  const out = new Map<string, HTMLElement>();
  const seen = new Map<string, number>();
  for (const e of host.querySelectorAll<HTMLElement>(selector)) {
    const kind = `${e.closest<HTMLElement>("[data-keep]")?.dataset.keep ?? ""} ${e.localName} ${e.dataset.act ?? ""}`;
    const n = seen.get(kind) ?? 0;
    seen.set(kind, n + 1);
    out.set(`${kind} ${n}`, e);
  }
  return out;
}

export function keepPlace(host: HTMLElement, redraw: () => void): void {
  const folds = [...names(host, "details")].map(([name, d]) => [name, (d as HTMLDetailsElement).open] as const);
  const focused = [...names(host, controls)].find(([, e]) => e === document.activeElement)?.[0];
  redraw();
  const now = names(host, "details");
  for (const [name, open] of folds) {
    const d = now.get(name) as HTMLDetailsElement | undefined;
    if (d) d.open = open;
  }
  if (focused) names(host, controls).get(focused)?.focus({ preventScroll: true });
}
