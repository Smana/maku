// SPDX-License-Identifier: Apache-2.0

// A state is a word in a coloured pill, never a colour alone, in sentence case whatever the wire's case.

import { modeMeaning } from "./policy-describe";

export type StateTone = "ok" | "warn" | "bad" | "muted" | "info";

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1).replaceAll("_", " ");

export function statePill(text: string, tone: StateTone, title?: string): HTMLSpanElement {
  const s = document.createElement("span");
  s.className = "state-pill";
  s.textContent = sentence(text);
  s.dataset.tone = tone;
  if (title) s.title = title;
  return s;
}

// A routine's modes; a policy's are modeMeaning's.
const routineModes: Record<string, { label: string; meaning: string }> = {
  propose: { label: "Propose", meaning: "files an issue for a maintainer to start" },
  draft: { label: "Draft PR", meaning: "opens a draft pull request" },
  pr: { label: "Pull request", meaning: "opens a pull request for review" },
  disabled: { label: "Disabled", meaning: "does not run" },
};

// modeBadge is a policy's or a routine's mode: the word, with what it means as its title.
export function modeBadge(mode: string): HTMLElement {
  const m = Object.hasOwn(routineModes, mode) ? routineModes[mode] : modeMeaning(mode);
  const b = document.createElement("span");
  b.className = "mode-badge";
  b.textContent = sentence(m.label);
  b.dataset.mode = mode;
  b.title = m.meaning;
  return b;
}

const TONES: Record<string, StateTone> = {
  active: "ok", offered: "ok", accepted: "ok", merged_human: "ok", pass: "ok", passed: "ok", ok: "ok", approved: "ok",
  proposed: "warn", suspended: "warn", paused: "warn", half_open: "warn", closed: "warn", pending: "warn", expired: "warn",
  tripped: "bad", failed: "bad", fail: "bad", timeout: "bad", stopped: "bad", rejected: "bad", reverted: "bad",
  refused: "bad", blocked: "bad", error: "bad", denied: "bad", revoked: "bad", escalated: "bad",
};

// toneOf is the tone of a state word the wire sends; one it does not know is muted.
export const toneOf = (state: string): StateTone => {
  const s = state.toLowerCase();
  return Object.hasOwn(TONES, s) ? TONES[s] : "muted";
};
