// SPDX-License-Identifier: Apache-2.0

// Opening /r/<id>: the summary is asked first, so a room that is not there is said once, in the page's
// shell, and no half of a room page is ever drawn for it.

import { api, SignInRequired } from "./api";
import { el } from "./controls";
import { mountShell } from "./shell";
import { emptyState, loadingSkeleton } from "./states";
import type { ThemeController } from "./theme";

const shell = (app: HTMLElement, title: string, theme?: ThemeController, get?: typeof fetch) =>
  mountShell(app, { section: "rooms", title, crumbs: [{ label: "Rooms", href: "/" }, { label: title }], theme, get }).main;

// noRoom is the page of a room that does not exist or that this caller cannot read: the broker answers
// the same for both, and so does the page.
export function noRoom(app: HTMLElement, theme?: ThemeController, get?: typeof fetch): void {
  shell(app, "No such room", theme, get).append(emptyState({ title: "No such room", body: "It does not exist, or you cannot read it.",
    action: el("a", { href: "/", textContent: "See the rooms you can read" }) }));
}

// WAITS are the pauses before a missing room is asked for again: one just created is answered 404 until
// the controller has written its first log row.
const WAITS = [1000, 2000];

// openRoom calls mount once the room is known to be there, or when the broker cannot say (mount then
// shows why and retries). mount's fetch answers the page's first summary read from the one made here.
export async function openRoom(app: HTMLElement, id: string, theme: ThemeController, mount: (get: typeof fetch) => void,
  get: typeof fetch = fetch, wait: (ms: number) => Promise<void> = (ms) => new Promise((r) => setTimeout(r, ms))): Promise<void> {
  const path = `/api/rooms/${encodeURIComponent(id)}/summary`;
  shell(app, `Room ${id}`, theme, get).append(loadingSkeleton("Opening the room"));
  for (let n = 0; ; n++) {
    let first: Response | undefined;
    try { first = await api(path, {}, get); }
    catch (e) { if (e instanceof SignInRequired) return; } // the signed-out line offers the way back in
    if (first?.status !== 404) {
      mount(((input, init) => {
        const kept = first;
        if (!kept || input !== path) return get(input, init);
        first = undefined;
        return Promise.resolve(kept);
      }) as typeof fetch);
      return;
    }
    if (n === WAITS.length) break;
    await wait(WAITS[n]);
  }
  noRoom(app, theme, get);
}
