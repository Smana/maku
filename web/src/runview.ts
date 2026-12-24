// SPDX-License-Identifier: Apache-2.0

// One run's events in a view of their own, and the scroll index that marks the rail for the rows
// on screen. A separate mountViews leaves the room's conversation and its trim untouched.

import { grouped } from "./format";
import { pinnedTop } from "./pinned";
import type { RoomEvent } from "./conn";
import type { Views } from "./roomview";
import { mountGallery, shotFromPayload, type Shot } from "./shots";
import type { FlowNode } from "./summary";

export const maxRunEvents = 2000;
const pageSize = 500;
const moves = ["wheel", "touchmove", "keydown", "pointerdown"] as const; // the reader went somewhere

// nodeAt is the run whose range holds seq: the last node started at or before it. A node
// with fromSeq 0 has no range in this log and never holds a seq.
export function nodeAt(nodes: FlowNode[], seq: number): string | undefined {
  let best: FlowNode | undefined;
  for (const n of nodes) {
    if (n.fromSeq > 0 && n.fromSeq <= seq && (!best || n.fromSeq >= best.fromSeq)) best = n;
  }
  return best?.run;
}

// leave returns to All runs, if a run is open: synchronously, so a caller can then land on a row.
export interface RunView {
  set(nodes: FlowNode[]): void;
  // moved: the browser already changed the URL (Back or Forward), so select leaves it alone.
  select(run: string | undefined, revealShots?: boolean, moved?: boolean): Promise<void>;
  apply(e: RoomEvent): void;
  leave(): void;
  dispose(): void;
}

// The links GitHub and the Evidence card get: #screenshots opens the latest run that took any
// screenshots; #screenshots-<run> opens that specific run on its gallery.
const shotsHash = "#screenshots";

export function parseShotsHash(hash: string): { reveal: boolean; run?: string } {
  if (hash === shotsHash) return { reveal: true };
  const m = /^#screenshots-(.+)$/.exec(hash);
  if (!m) return { reveal: false };
  try {
    const run = decodeURIComponent(m[1]);
    return run ? { reveal: true, run } : { reveal: false };
  } catch {
    return { reveal: false };
  }
}

function hashRun(): string | undefined {
  const m = /^#run=(.+)$/.exec(location.hash);
  if (!m) return undefined;
  try { return decodeURIComponent(m[1]); } catch { return undefined; }
}

// overRoom marks the entry a run opened over the room's own: Back leaves it for the room.
const overRoom = () => (history.state as { overRoom?: boolean } | null)?.overRoom === true;

// setHash names the run in the URL. The first run opened adds an entry, so Back returns to the room;
// another run, or a link that named one, replaces it. The history API, not location.hash: a hash
// assignment fires hashchange, which the room page reads as an approval to land on.
function setHash(run: string | undefined, from: string | undefined) {
  const base = location.pathname + location.search;
  if (!run) { history.replaceState(null, "", base); return; }
  const url = `${base}#run=${encodeURIComponent(run)}`;
  const named = hashRun() !== undefined || parseShotsHash(location.hash).reveal;
  if (from === undefined && !named) history.pushState({ overRoom: true }, "", url);
  else history.replaceState(history.state, "", url);
}

// bring scrolls a run view's bar to just below the page's pinned header and focuses its All runs
// button. The view opens in the room's main column, below the sections above it, so without this
// a rail click changes nothing in sight. A detached view (no page) is left alone.
function bring(bar: HTMLElement, back: HTMLElement): void {
  if (!bar.isConnected) return;
  const reduce = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false;
  const off = bar.getBoundingClientRect().top - pinnedTop() - 12;
  if (Math.abs(off) >= 1) window.scrollBy({ top: off, behavior: reduce ? "auto" : "smooth" });
  if (document.activeElement !== back) back.focus({ preventScroll: true });
}

// mountRunView shows a chosen run's events in place of roomMain's children. load is one page
// of the room's log after a seq; views mounts the chat and raw views into the run's element.
// shots, when set, reads a run's screenshots for the gallery above its events.
export function mountRunView(roomMain: HTMLElement, o: {
  load: (after: number, limit: number) => Promise<RoomEvent[]>;
  views: (el: HTMLElement) => Views;
  chosen: (run: string | undefined) => void;
  max?: number;
  shots?: { room: string; load: (run: string) => Promise<Shot[]> };
}): RunView {
  let nodes: FlowNode[] = [];
  const shotsInit = parseShotsHash(location.hash);
  let restore = hashRun() ?? shotsInit.run;
  let revealShots = shotsInit.reveal;
  let first = true;
  let chosen: string | undefined;
  let view: { el: HTMLElement; bar: HTMLElement; back: HTMLElement; views: Views; note: HTMLElement; gallery?: ReturnType<typeof mountGallery>; shotsEl?: HTMLElement } | undefined;
  let gen = 0;
  // arrive scrolls to where an opened run is read from; undefined once the reader has moved, which
  // watch listens for until the run's first events are in.
  let arrive: (() => void) | undefined;
  let watch: AbortController | undefined;
  // Where the reader stood when a run opened over the room: Back puts them there, leave does not
  // (its caller lands them on a row).
  let cameFrom: { y: number; el?: HTMLElement } | undefined;
  let leaving = false;
  // While a load runs, live events wait; after it, only seqs past the last applied count.
  let loading = false;
  let through = 0;
  let count = 0;
  let waiting: RoomEvent[] = [];

  const max = o.max ?? maxRunEvents;
  const capped = () => count >= max;
  const say = (text: string) => { if (view) { view.note.textContent = text; view.note.hidden = !text; } };
  const put = (e: RoomEvent) => {
    view?.views.apply(e);
    if (e.type === "screenshot") {
      const s = shotFromPayload(e.payload);
      if (s && (s.run || e.runId) === chosen) view?.gallery?.add(s);
    }
    count++;
    through = Math.max(through, e.seq);
    if (capped()) say(`Showing the first ${grouped(max)} events of this run`);
  };
  // The live feed follows the run's seq range, whoever wrote the event, and ends at its toSeq.
  const feed = (n: FlowNode, e: RoomEvent) => {
    if (n.fromSeq > 0 && !(n.toSeq > 0 && e.seq > n.toSeq) && e.seq > through && !capped()) put(e);
  };
  const close = () => {
    view?.views.destroy?.();
    view?.el.remove();
    view = undefined;
    for (const c of roomMain.children) (c as HTMLElement).hidden = false;
  };
  const open = (n: FlowNode) => {
    close();
    for (const c of roomMain.children) (c as HTMLElement).hidden = true;
    const el = document.createElement("div");
    el.className = "run-view";
    const bar = document.createElement("div");
    bar.className = "run-view-bar";
    const back = document.createElement("button");
    back.type = "button";
    back.className = "run-view-back";
    back.textContent = "All runs";
    // Back in the history too, when this view added an entry: All runs and Back leave the same trail.
    back.onclick = () => { if (overRoom()) history.back(); else void api.select(undefined); };
    const title = document.createElement("span");
    title.className = "run-view-title";
    title.textContent = `${n.persona} · ${n.run}`;
    bar.append(back, title);
    const note = document.createElement("p");
    note.className = "run-view-note";
    note.setAttribute("role", "status");
    note.hidden = true;
    const body = document.createElement("div");
    el.append(bar, note);
    let gallery: ReturnType<typeof mountGallery> | undefined;
    let shotsEl: HTMLElement | undefined;
    if (o.shots) {
      shotsEl = document.createElement("section");
      shotsEl.id = "screenshots";
      shotsEl.setAttribute("aria-label", "Screenshots");
      gallery = mountGallery(shotsEl, o.shots.room);
      el.append(shotsEl);
    }
    el.append(body);
    roomMain.append(el);
    view = { el, bar, back, views: o.views(body), note, gallery, shotsEl };
  };
  // loadShots fills the open run's gallery; a failed read leaves it as the live events fill it.
  const loadShots = (n: FlowNode, g: number) => {
    const reveal = revealShots;
    revealShots = false;
    if (reveal) arrive = undefined;
    if (!o.shots || !view?.gallery || !(n.screenshots ?? 0)) return;
    const { gallery, shotsEl } = view;
    o.shots.load(n.run).then((list) => {
      if (g !== gen) return;
      gallery.set(list.filter((s) => s.run === n.run));
      if (!reveal) return;
      arrive = () => shotsEl?.scrollIntoView?.({ block: "start" });
      arrive();
    }).catch(() => { /* the live events still add to it */ });
  };

  const api: RunView = {
    set(next) {
      nodes = next;
      if (first) {
        first = false;
        const r = restore;
        restore = undefined;
        if (r && nodes.some((n) => n.run === r)) { void api.select(r, revealShots); return; }
        if (revealShots) {
          const latest = nodes.filter((n) => (n.screenshots ?? 0) > 0 && n.fromSeq > 0).sort((a, b) => b.fromSeq - a.fromSeq)[0];
          if (latest) { void api.select(latest.run, true); return; }
          revealShots = false;
        }
      }
      if (chosen && !nodes.some((n) => n.run === chosen)) void api.select(undefined);
    },
    async select(run, showShots = false, moved = false) {
      const g = ++gen;
      const n = run === undefined ? undefined : nodes.find((x) => x.run === run);
      const from = chosen;
      chosen = n?.run;
      if (showShots) revealShots = true;
      if (!moved) setHash(chosen, from);
      o.chosen(chosen);
      watch?.abort();
      loading = false;
      waiting = [];
      through = 0;
      count = 0;
      if (!n) {
        close();
        const to = cameFrom;
        cameFrom = undefined;
        if (!to || leaving) return;
        if (scrollY !== to.y) window.scrollTo(0, to.y);
        if (to.el?.isConnected) to.el.focus({ preventScroll: true });
        return;
      }
      if (from === undefined) cameFrom = { y: scrollY, el: document.activeElement instanceof HTMLElement && document.activeElement !== document.body ? document.activeElement : undefined };
      open(n);
      // The screenshots reveal scrolls to the gallery itself, once its shots have loaded.
      const v = view!;
      arrive = () => bring(v.bar, v.back);
      const ac = watch = new AbortController();
      for (const t of moves) addEventListener(t, () => { arrive = undefined; }, { passive: true, signal: ac.signal });
      if (!revealShots) arrive();
      loadShots(n, g);
      if (n.fromSeq <= 0) { ac.abort(); say("This run's events are not in this room's log"); return; }
      loading = true;
      let after = n.fromSeq - 1;
      try {
        for (;;) {
          const page = await o.load(after, pageSize);
          if (g !== gen) return;
          let done = page.length < pageSize;
          const empty = count === 0;
          for (const e of page) {
            if (n.toSeq > 0 && e.seq > n.toSeq) { done = true; break; }
            put(e);
            if (capped()) { done = true; break; }
          }
          // The empty view was too short to scroll that far: once its first events make it long enough.
          if (empty && count > 0) { arrive?.(); ac.abort(); }
          if (page.length) after = page[page.length - 1].seq;
          if (done || (n.toSeq > 0 && after >= n.toSeq)) break;
        }
      } catch (err) {
        if (g === gen) say(err instanceof Error ? err.message : String(err));
      }
      if (g !== gen) return;
      ac.abort();
      loading = false;
      const held = waiting;
      waiting = [];
      // Against n as loaded: a refetch that closed the run meanwhile must not drop what it held.
      for (const e of held) feed(n, e);
    },
    apply(e) {
      const n = chosen ? nodes.find((x) => x.run === chosen) : undefined;
      if (!n) return;
      if (loading) { waiting.push(e); return; }
      feed(n, e);
    },
    leave() {
      if (chosen === undefined) return;
      leaving = true;
      void api.select(undefined);
      leaving = false;
    },
    dispose() { removeEventListener("popstate", onPop); },
  };
  const onPop = () => {
    const run = hashRun();
    if (run !== chosen) void api.select(run, false, true);
  };
  addEventListener("popstate", onPop);
  return api;
}

// mountScrollIndex marks the node holding the topmost chat row on screen. refresh picks up
// rows added since; it is coalesced, since it runs on every event of a replay.
export function mountScrollIndex(chat: HTMLElement, o: {
  nodes: () => FlowNode[]; mark: (run: string | undefined) => void;
  observe?: (cb: IntersectionObserverCallback) => { observe(el: Element): void; unobserve(el: Element): void; disconnect(): void };
}): { refresh(): void; disconnect(): void } {
  const visible = new Map<Element, number>();
  const seen = new WeakSet<Element>();
  // jsdom has no IntersectionObserver: the room page's own tests run without one.
  const make = o.observe ?? ((cb) => typeof IntersectionObserver === "undefined" ? { observe() {}, unobserve() {}, disconnect() {} } : new IntersectionObserver(cb));
  const io = make((entries) => {
    for (const en of entries) {
      const seq = Number((en.target as HTMLElement).dataset.seq);
      if (en.isIntersecting && seq > 0) visible.set(en.target, seq); else visible.delete(en.target);
    }
    for (const el of visible.keys()) if (!el.isConnected) { visible.delete(el); io.unobserve(el); }
    const top = visible.size ? Math.min(...visible.values()) : 0;
    o.mark(top ? nodeAt(o.nodes(), top) : undefined);
  });
  const scan = () => {
    timer = undefined;
    for (const el of chat.querySelectorAll("[data-seq]")) {
      if (seen.has(el)) continue;
      seen.add(el);
      io.observe(el);
    }
  };
  let timer: ReturnType<typeof setTimeout> | undefined;
  scan();
  return {
    refresh() { timer ??= setTimeout(scan, 200); },
    disconnect() { clearTimeout(timer); io.disconnect(); },
  };
}
