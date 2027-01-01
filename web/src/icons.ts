// SPDX-License-Identifier: Apache-2.0

// The page's icons: one outline set, a 1.5 px stroke on a 16 px grid, built with
// createElementNS so the strict CSP needs no markup. Each draws in currentColor: its
// state (hover, disabled, a status) comes from CSS, never from a second asset.

const NS = "http://www.w3.org/2000/svg";

const paths = {
  check: ["M3.5 8.5l3 3 6-7"],
  x: ["M4.5 4.5l7 7M11.5 4.5l-7 7"],
  ban: ["M8 1.75a6.25 6.25 0 1 0 0 12.5a6.25 6.25 0 1 0 0-12.5z", "M3.6 3.6l8.8 8.8"],
  spinner: ["M8 1.75a6.25 6.25 0 1 0 6.25 6.25"],
  chevron: ["M6 3.5l4.5 4.5-4.5 4.5"],
  back: ["M10 3.5L5.5 8l4.5 4.5"],
  down: ["M8 2.5v10", "M4 8.5l4 4 4-4"],
  send: ["M2.5 8h10", "M8.5 4l4 4-4 4"],
  // The run status's kinds (statusIcon). dot is filled by CSS (.icon-dot): a live run.
  clock: ["M8 1.75a6.25 6.25 0 1 0 0 12.5a6.25 6.25 0 1 0 0-12.5z", "M8 4.75V8l2.25 1.5"],
  shield: ["M8 2L3 4v4c0 3.25 2.15 5.45 5 6.25 2.85-.8 5-3 5-6.25V4z"],
  book: ["M2.25 3.25h3.5A2.25 2.25 0 0 1 8 5.5v7.25a1.5 1.5 0 0 0-1.5-1.5H2.25z", "M13.75 3.25h-3.5A2.25 2.25 0 0 0 8 5.5v7.25a1.5 1.5 0 0 1 1.5-1.5h4.25z"],
  gear: [
    "M8 5.75a2.25 2.25 0 1 0 0 4.5a2.25 2.25 0 1 0 0-4.5z",
    "M6.75 2h2.5l.4 1.6a4.7 4.7 0 0 1 1.35.78l1.55-.48 1.25 2.16-1.15 1.15a4.7 4.7 0 0 1 0 1.58l1.15 1.15-1.25 2.16-1.55-.48a4.7 4.7 0 0 1-1.35.78L9.25 14h-2.5l-.4-1.6a4.7 4.7 0 0 1-1.35-.78l-1.55.48-1.25-2.16 1.15-1.15a4.7 4.7 0 0 1 0-1.58L2.2 6.06 3.45 3.9 5 4.38a4.7 4.7 0 0 1 1.35-.78z",
  ],
  rooms: ["M3.25 3h9.5A1.5 1.5 0 0 1 14.25 4.5v6a1.5 1.5 0 0 1-1.5 1.5H6.5L3.5 14v-2h-.25A1.5 1.5 0 0 1 1.75 10.5v-6A1.5 1.5 0 0 1 3.25 3z"],
  // A project: one folder, drawn like the other header icons.
  folder: ["M1.75 4.5A1.5 1.5 0 0 1 3.25 3h3l1.5 1.75h5A1.5 1.5 0 0 1 14.25 6.25v5.25a1.5 1.5 0 0 1-1.5 1.5h-9.5a1.5 1.5 0 0 1-1.5-1.5z"],
  play: ["M4.5 3.25l8.5 4.75-8.5 4.75z"],
  pause: ["M5.5 3.25v9.5", "M10.5 3.25v9.5"],
  more: ["M3.25 8h.01", "M8 8h.01", "M12.75 8h.01"],
  bell: ["M4 11.25V7a4 4 0 0 1 8 0v4.25l1 1.25H3z", "M6.75 14h2.5"],
  dot: ["M8 4.5a3.5 3.5 0 1 0 0 7a3.5 3.5 0 1 0 0-7z"],
  circle: ["M8 3.25a4.75 4.75 0 1 0 0 9.5a4.75 4.75 0 1 0 0-9.5z"],
  square: ["M4.25 4.25h7.5v7.5h-7.5z"],
  // A version: a label with its hole.
  tag: ["M2.25 3.5A1.25 1.25 0 0 1 3.5 2.25h4.4a1.5 1.5 0 0 1 1.06.44l4.6 4.6a1.5 1.5 0 0 1 0 2.12l-4.15 4.15a1.5 1.5 0 0 1-2.12 0l-4.6-4.6a1.5 1.5 0 0 1-.44-1.06z", "M5.5 5.5h.01"],
  hourglass: ["M4.5 2.5h7M4.5 13.5h7", "M5.3 2.7c0 3 5.4 3.4 5.4 5.3s-5.4 2.3-5.4 5.3", "M10.7 2.7c0 3-5.4 3.4-5.4 5.3s5.4 2.3 5.4 5.3"],
} as const;

export type IconName = keyof typeof paths;

// icon is one glyph: decorative (hidden from assistive tech) unless it carries a label,
// for an icon that is the only sign of a state.
export function icon(name: IconName, label?: string): SVGSVGElement {
  const svg = document.createElementNS(NS, "svg");
  for (const [k, v] of Object.entries({
    viewBox: "0 0 16 16", width: "16", height: "16", fill: "none", stroke: "currentColor",
    "stroke-width": "1.5", "stroke-linecap": "round", "stroke-linejoin": "round", class: `icon icon-${name}`,
  })) svg.setAttribute(k, v);
  if (label) {
    svg.setAttribute("role", "img");
    svg.setAttribute("aria-label", label);
  } else {
    svg.setAttribute("aria-hidden", "true");
  }
  for (const d of paths[name]) {
    const p = document.createElementNS(NS, "path");
    p.setAttribute("d", d);
    svg.append(p);
  }
  return svg;
}

// The run status's glyph by kind. The status carries a character too (the CLI prints it, and
// internal/summary mirrors it); the page draws this instead, so the line matches the icon set.
const STATUS: Record<string, IconName> = {
  running: "dot", queued: "circle", "waiting-you": "clock", "waiting-other": "clock", "waiting-pr": "clock",
  waiting: "clock", finished: "check", done: "check", failed: "x", stopped: "square", "not-started": "circle",
};

// statusIcon is the decorative glyph for a run-status kind, null for a kind it does not know.
export function statusIcon(kind: string): SVGSVGElement | null {
  return Object.hasOwn(STATUS, kind) ? icon(STATUS[kind]) : null;
}
