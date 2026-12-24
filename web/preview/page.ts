// SPDX-License-Identifier: Apache-2.0

// The room page's regions for an offline page, mounted as room.ts mounts them, with no
// broker: every act is inert. The rail and the run view are mounted as room.ts mounts them. The developer preview (full.ts) and the live demo (demo.ts)
// both mount through here, so the demo can never drift from what the preview shows.

import { transcriptLog } from "../src/announce";
import { mountBrand } from "../src/brand";
import type { RoomEvent, Snapshot } from "../src/conn";
import { focusRow, lastVisibleSeq, liveTail } from "../src/chat";
import { mountComposer, mountControls, mountStop } from "../src/controls";
import type { Dashboard } from "../src/dashboards";
import { mountDock } from "../src/dock";
import { mountFollow } from "../src/follow";
import { mountFork } from "../src/fork";
import type { NeedsPage } from "../src/api";
import { pulse } from "../src/liveness";
import { mountPin } from "../src/pin";
import { mountNeeds } from "../src/needs";
import { renderEvidence } from "../src/evidence";
import { mergeMode, renderPolicy } from "../src/policy";
import { renderProfile } from "../src/profile";
import { mountRailPane } from "../src/railpane";
import { mountTranscriptView } from "../src/transcript-view";
import { mountRoomLessons } from "../src/room-lessons";
import { mountCapabilities } from "../src/room-capabilities";
import { mountRoomSkills } from "../src/room-skills";
import { trackPinned } from "../src/pinned";
import { mountRunSetup } from "../src/run-setup";
import { RoomState } from "../src/room-state";
import { mountViews } from "../src/roomview";
import { mountRunView, mountScrollIndex } from "../src/runview";
import { shotFromPayload, type Shot } from "../src/shots";
import { ensureSkipLink, ensureSkipTo, mountPrimaryNav } from "../src/settingslink";
import { mountShortcuts } from "../src/shortcuts";
import { mountEnded } from "../src/ended";
import { mountPlace } from "../src/place";
import { mountStrip } from "../src/strip";
import type { Summary } from "../src/summary";
import { mountThemeButton, type ThemeController } from "../src/theme";

export interface PreviewPage {
  apply(e: RoomEvent): void;
  settle(): void; // refresh needs, controls, composer, strip and the rail's run setup
  setSummary(s: Summary): void; // the summary the next settle() shows
  say(text: string): void; // the dock's act notice
  setStatus(text: string, title?: string): void;
  dispose(): void;
  header: HTMLElement;
  footer: HTMLElement;
}

export interface PreviewOptions {
  snap: Snapshot;
  summary: Summary;
  count: number; // the seq the snapshot stands at: events at or below it are already in it
  nothingSent: string; // what an act says, since it goes nowhere
  sessionOpen: boolean;
  sessionLabel?: string; // the session toggle's text
  homeHref?: string; // the brand link target; "/" unless the demo keeps it on its own page
  assetBase?: string; // where the brand marks are served; "/assets" unless the demo serves them relative
  theme: ThemeController; // initialised by the caller, so a ?theme override can follow it
  unsandboxed?: boolean; // the page's "Not sandboxed" banner above the header, as room.ts shows it
  dashboards?: Dashboard[]; // the strip's link templates; none by default
  now?: () => number; // the rail's clock; Date.now unless the fixture's events are not recent
  needs?: () => Promise<NeedsPage>; // the needs route's answer; none: the summary's needs, as before a read
  checks?: typeof fetch; // answers the cloud checks' route; none: no panel
  nameOf?: (sub: string) => string; // the name a cloud check's requester reads by
  get?: typeof fetch; // answers the room's skills and lessons reads; none: the rail shows neither
}

export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPage {
  const { snap } = o;
  let summary = o.summary;
  const header = document.createElement("header");
  header.className = "page-header";
  mountBrand(header, o.assetBase ?? "/assets", o.homeHref ?? "/");
  const strip = mountStrip(header);
  // The primary nav, as room.ts mounts it: the header's third column, which the band spans under.
  const headerActions = document.createElement("div");
  headerActions.className = "header-actions";
  header.append(headerActions);
  mountPrimaryNav(headerActions, "rooms", (() => Promise.resolve(new Response("{}", { status: 404 }))) as typeof fetch);
  mountThemeButton(headerActions, o.theme);
  const needsPanel = document.createElement("section");
  const setup = mountRunSetup();
  const main = document.createElement("main");
  const section = document.createElement("section");
  section.className = "controls";
  // The session toggle, as room.ts mounts it.
  const session = document.createElement("details");
  session.className = "session";
  session.open = o.sessionOpen;
  session.append(Object.assign(document.createElement("summary"), { textContent: o.sessionLabel ?? "Session · you drive · a run is on" }), section);
  // The cloud checks, as room.ts mounts them; a page whose fixture has none shows no panel.
  const checksRegion = document.createElement("section");
  const checks = mountCapabilities(checksRegion, o.summary.room, { get: o.checks ?? ((() => Promise.resolve(new Response("", { status: 404 }))) as typeof fetch), name: o.nameOf });
  const forkPanel = document.createElement("section");
  const footer = document.createElement("footer");
  footer.className = "page-dock";
  footer.dataset.status = "live";
  const composerEl = document.createElement("div");
  composerEl.className = "composer";
  const meta = document.createElement("div");
  meta.className = "dock-meta";
  const notice = document.createElement("span");
  notice.className = "notice act-notice";
  const status = document.createElement("span");
  status.className = "status";
  meta.append(notice);
  meta.append(status);
  footer.append(session, composerEl, meta);
  const transcriptHead = document.createElement("div");
  const pane = mountRailPane({ select: (run) => { void runView.select(run); }, you: () => snap.you.principal }, needsPanel, checksRegion, transcriptHead, main, forkPanel);
  const { rail } = pane;
  const viewToggle = mountTranscriptView(pane.body);
  transcriptHead.replaceWith(viewToggle.el);
  rail.extras.append(setup.el);
  const skills = mountRoomSkills(setup.skills, o.summary.room, o.get);
  const lessons = mountRoomLessons(setup.lessons, o.summary.room, o.get);
  const sandbox = document.createElement("div");
  sandbox.className = "banner-unsandboxed";
  sandbox.setAttribute("role", "alert");
  sandbox.hidden = !o.unsandboxed;
  sandbox.textContent = "Not sandboxed: run ikely2yk runs without gVisor (ALLOW_UNSANDBOXED=1). Use only on a machine you trust.";
  app.replaceChildren(sandbox, header, pane.body, footer);
  // The sticky rail sits between the header and the dock, as room.ts measures them.
  const lockup = header.querySelector<HTMLElement>(".brand");
  const untrack = trackPinned({ header, banner: sandbox, dock: footer, also: lockup ? [lockup] : [],
    onSize: () => app.style.setProperty("--strip-x", `${header.querySelector<HTMLElement>(":scope > .strip")?.offsetLeft ?? 16}px`) });
  const now = o.now ?? Date.now;

  const say = (text: string) => { notice.textContent = text; };
  const sender = { send: () => { say(o.nothingSent); return false; } };
  const views = mountViews(main, (seq) => fork.open(seq), () => snap.you.principal);
  const tail = liveTail();
  main.querySelector(".view-chat")!.after(tail.el);
  // The transcript's log and its voice, as room.ts makes them: what arrives once the page settled.
  viewToggle.heading.id = "transcript";
  const announcer = transcriptLog(main.querySelector<HTMLElement>(".view-chat")!, viewToggle.heading, now);
  const follow = mountFollow(main.querySelector<HTMLElement>(".view-chat")!);
  viewToggle.el.append(follow.button);
  forkPanel.after(follow.chip);
  const dock = mountDock(footer, composerEl, () => follow.changed());
  // The Now line takes the reader to its row, as room.ts does.
  strip.onNowClick((seq) => showRow(seq));
  // The room's keys, as room.ts mounts them.
  const shortcuts = mountShortcuts({
    n: () => { const b = header.querySelector<HTMLButtonElement>(".now-link"); b?.click(); return !!b || ended.openLog(); },
    f: () => follow.toggle(),
    "[": () => pane.step(-1),
    "]": () => pane.step(1),
    "/": () => { const box = composerEl.querySelector<HTMLTextAreaElement>("textarea"); box?.focus(); return !!box; },
  }, { active: () => header.isConnected });
  viewToggle.el.append(shortcuts.button);
  // The skip links, as room.ts adds them.
  main.id = "main";
  ensureSkipLink("main");
  ensureSkipTo("transcript", "Skip to the transcript", () => { ended.openLog(); return viewToggle.heading; });
  ensureSkipTo("message-box", "Skip to the message box", () => composerEl.querySelector<HTMLTextAreaElement>("textarea:not(:disabled)"));
  // The run view reads the events held here instead of fetching them.
  const log: RoomEvent[] = [];
  // An ended room opens on its outcome, as room.ts mounts it.
  const ended = mountEnded(pane.body, viewToggle.el, {
    select: (run) => { void runView.select(run); }, show: (seq) => showRow(seq), you: () => snap.you.principal, opened: () => follow.hold(), chosen: () => place.ready() });
  const showRow = (seq: number) => {
    runView.leave();
    ended.openLog();
    const row = main.querySelector<HTMLElement>(`.view-chat [data-seq="${seq}"]`) ?? main.querySelector<HTMLElement>(`.view-raw [data-seq="${seq}"]`);
    if (row) focusRow(row);
  };
  // The row last read, as room.ts keeps it.
  if ("scrollRestoration" in history) history.scrollRestoration = "manual";
  const inRun = () => location.hash.startsWith("#run=");
  const place = mountPlace(o.summary.room, { root: () => main.querySelector(".run-view") ?? main,
    log: () => pane.body.dataset.show !== "outcome" || inRun(), atTail: () => follow.on() && !inRun(), openLog: () => { if (!inRun()) ended.openLog(); follow.hold(); },
    linked: () => location.hash.length > 1 && !inRun() });
  const runView = mountRunView(main, {
    load: async (after, limit) => log.filter((e) => e.seq > after).slice(0, limit),
    views: (el) => mountViews(el, (seq) => fork.open(seq), () => snap.you.principal),
    chosen: (run) => { rail.chosen(run); pane.body.toggleAttribute("data-run", run !== undefined); },
    // The gallery reads the screenshots held here, as the broker's list would serve them.
    shots: { room: o.summary.room, load: async (run) => log.filter((e) => e.type === "screenshot")
      .map((e) => shotFromPayload(e.payload)).filter((s): s is Shot => !!s && s.run === run) },
  });
  const scrollIndex = mountScrollIndex(main.querySelector<HTMLElement>(".view-chat")!,
    { nodes: () => summary.flow?.nodes ?? [], mark: (run) => rail.mark(run) });
  const state = new RoomState();
  state.reset(snap, o.count);
  follow.loaded(o.count); // the fixture's log is the page's loaded history
  const needs = mountNeeds(needsPanel, sender, state, () => snap.you, views, () => undefined, {
    needs: o.needs,
    hands: { openSession: () => { session.open = true; }, focusCoordination: () => say("Offline preview: no coordination panel.") } });
  const you = { ...snap.you };
  const controls = mountControls(section, sender, state, you, say);
  const composer = mountComposer(composerEl, sender, state, you);
  composer.setLive(true);
  const fork = mountFork(forkPanel, sender, state);
  const stop = mountStop(strip.stopSlot, sender, state, () => snap.you);

  const pin = mountPin(header, strip.pinSlot, () => state.running());

  let applied = 0;
  let lastEventAt: number | undefined;
  // The header and the tail, as room.ts refreshes them: the preview's socket is always live.
  const refresh = () => {
    const t = now();
    const beat = pulse({ live: true, running: state.running(), lastEventAt, now: t });
    const latest = state.latest();
    strip.update({ roomId: summary.room, snap, phase: state.phase, driver: state.driver, sealedBy: state.closed, sealed: state.sealed,
      summary, needs: needs.count(), now: latest, running: state.running(), ran: state.ran(), pulse: beat });
    tail.update({ latest, running: state.running(), pulse: beat, now: t, lastSeq: () => lastVisibleSeq(main.querySelector<HTMLElement>(".view-chat")!) });
    pane.body.dataset.pulse = beat.on ? "on" : "off";
    follow.running(state.running());
    pin.refresh();
    setup.update({ roomId: summary.room, summary, snap, driver: state.driver, dashboards: o.dashboards, running: state.running() });
    pane.sync();
  };
  let settled = false;
  const ticker = setInterval(() => { rail.tick(now()); checks.tick(Date.now()); if (settled) refresh(); }, 1000);
  return {
    apply(e) {
      log.push(e);
      const at = Date.parse(e.ts);
      if (Number.isFinite(at) && (lastEventAt === undefined || at > lastEventAt)) lastEventAt = at;
      views.apply(e);
      if (settled) announcer.offer(e, snap.you.principal);
      if (settled) follow.changed();
      rail.live(e);
      runView.apply(e);
      scrollIndex.refresh();
      state.apply(e);
      ended.apply(e);
      if (settled) ended.running(state.running());
      views.counters(`seq ${++applied} · gaps 0 · dups 0`);
    },
    settle() {
      needs.refresh();
      needs.setSummary(summary);
      controls.setSummary(summary);
      controls.refresh();
      composer.refresh();
      dock.sync();
      renderEvidence(setup.evidence, summary, (run) => { void runView.select(run, true); });
      renderPolicy(setup.policy, summary);
      renderProfile(setup.profile, summary);
      if (o.get) { void skills.refresh(); void lessons.refresh(); }
      checks.setFindings(summary.capabilities, state.running());
      void checks.refresh("preview");
      stop.setSummary(summary);
      stop.refresh();
      refresh();
      settled = true;
      pane.show(summary.flow, summary.status.phase, now(), undefined, summary.queued?.items?.length ?? 0,
        summary.status.policy ? mergeMode(summary.status.policy) : undefined, summary.status.pr);
      ended.state(state.running(), 0);
      ended.summary(summary);
      runView.set(summary.flow?.nodes ?? []);
    },
    setSummary(s) { summary = s; },
    say,
    setStatus(text, title = "") { status.textContent = text; status.title = title; },
    dispose() {
      clearInterval(ticker);
      untrack();
      scrollIndex.disconnect();
      rail.dispose();
      strip.dispose();
      pin.dispose();
      viewToggle.dispose();
      announcer.dispose();
      follow.dispose();
      checks.dispose();
      ended.dispose();
      runView.dispose();
      place.dispose();
      dock.dispose();
      shortcuts.dispose();
    },
    header,
    footer,
  };
}
