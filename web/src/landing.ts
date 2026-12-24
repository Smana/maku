// SPDX-License-Identifier: Apache-2.0

// A link to a card in the room (#needs-title, #approval-<id>, #capability-<id>, #team): the card may
// arrive well after the page, so the landing is tried on each change until it finds it. A reader who
// scrolls, types or presses first has chosen where to be: the page then leaves them there. A new
// address (hashchange) is a new landing.

export interface Landing {
  try(): void;
  dispose(): void;
}

// land takes the reader to what the address names, and says whether it did.
export function mountLanding(land: (id: string) => boolean): Landing {
  let done = false;
  const theirs = ["wheel", "touchmove", "keydown", "pointerdown"] as const;
  const leave = () => { done = true; };
  const attempt = () => {
    if (done) return;
    let id = "";
    try { id = decodeURIComponent(location.hash.slice(1)); } catch { return; }
    if (id && land(id)) done = true;
  };
  const again = () => { done = false; attempt(); };
  addEventListener("hashchange", again);
  for (const t of theirs) addEventListener(t, leave, { passive: true, capture: true });
  return {
    try: attempt,
    dispose() {
      done = true;
      removeEventListener("hashchange", again);
      for (const t of theirs) removeEventListener(t, leave, { capture: true });
    },
  };
}
