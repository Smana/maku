// SPDX-License-Identifier: Apache-2.0

// The room page: the header, the reconnecting banner, the needs-you panel, the chat and raw
// views with the rail beside them (the run's path, then its setup and links), and the dock (the
// session's controls behind a toggle, the composer, the connection), all fed by one RoomConnection.

import { noRoom } from "./open-room";
import { transcriptLog } from "./announce";
import { api, confirmCoordination, fetchEvents, fetchNeeds, fetchSteerDraft, markMentionsRead, markSteerDraftSent, recoverCoordination } from "./api";
import { mountEarlier } from "./earlier";
import { mountRoomBack, onPhone } from "./bottombar";
import { mountBrand } from "./brand";
import { focusRow, lastVisibleSeq, liveTail, rememberAction } from "./chat";
import { RoomConnection, type Options, type RoomEvent, type Snapshot } from "./conn";
import { hasControls, mountControls, mountGuideComposer, mountStartAnyway, mountStop, drives, rejection, renderFetchError } from "./controls";
import { mountDock } from "./dock";
import { mountFollow } from "./follow";
import { mountFork } from "./fork";
import { mountLanding } from "./landing";
import { namePeople, personName } from "./person";
import { mountNeeds } from "./needs";
import { answersNeed, mountNextRoom } from "./nextroom";
import { renderEvidence } from "./evidence";
import { pulse } from "./liveness";
import { mergeMode, renderPolicy } from "./policy";
import { renderProfile } from "./profile";
import { changesSummary, fetchSummary, focusApproval, type Summary } from "./summary";
import { PendingActs } from "./pending";
import { trackPinned } from "./pinned";
import { mountPin } from "./pin";
import { RoomState } from "./room-state";
import { mountViews } from "./roomview";
import type { Dashboard } from "./dashboards";
import { mountRailPane } from "./railpane";
import { mountTranscriptView } from "./transcript-view";
import { mountCoordinationPanel } from "./coordination";
import { mountCapabilities } from "./room-capabilities";
import { fetchRoomRules } from "./rules-api";
import { mountRoomSkills } from "./room-skills";
import { mountRunSetup } from "./run-setup";
import { mountRunView, mountScrollIndex } from "./runview";
import { fetchShots } from "./shots";
import { mountShortcuts } from "./shortcuts";
import { mountAdvice } from "./advice";
import { mountBell } from "./bell";
import { mountEnded } from "./ended";
import { fetchInstall } from "./install-banner";
import { isEnded } from "./outcome";
import { mountPlace } from "./place";
import { mountStrip } from "./strip";
import { mountFollowButton } from "./subscription";
import { mountTeamPanel } from "./team-panel";
import { mountThemeButton, type ThemeController } from "./theme";
import { ensureSkipLink, ensureSkipTo, mountPrimaryNav, mountSystemLink } from "./settingslink";

// mountRoom renders room id into app. get and socket are parameters so tests
// drive the page with no broker. dashboards loads the strip's link templates once (main
// passes fetchDashboards); absent, the strip shows none.
export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
  o: Options & { get?: typeof fetch; dashboards?: () => Promise<Dashboard[]>; roomActs?: string[] | (() => Promise<string[]>);
    githubApprove?: boolean | (() => Promise<boolean>) } = {}) {
  ensureSkipLink("main");
  const header = document.createElement("header");
  header.className = "page-header";
  mountBrand(header);
  const setCount = mountRoomBack(header, o.get);
  const strip = mountStrip(header);
  const headerActions = document.createElement("div");
  headerActions.className = "header-actions";
  header.append(headerActions);
  // Not live: why, and when the page retries. Hidden while live.
  const banner = document.createElement("div");
  banner.className = "banner";
  banner.setAttribute("role", "status");
  banner.hidden = true;
  // A run without gVisor (ALLOW_UNSANDBOXED=1): said above everything, for as long as the page is open.
  const sandbox = document.createElement("div");
  sandbox.className = "banner-unsandboxed";
  sandbox.setAttribute("role", "alert");
  sandbox.hidden = true;
  const needsPanel = document.createElement("section");
  // The summary's error line, at the top of the transcript only while a refresh fails: the blocks
  // the summary feeds (the evidence, the run setup, the links) sit in the rail and keep what they
  // showed. No aria-live on them: a rebuild would re-read every block.
  const lead = document.createElement("section");
  lead.className = "summary";
  lead.hidden = true;
  const summaryError = document.createElement("div");
  summaryError.className = "summary-error";
  summaryError.setAttribute("role", "status");
  summaryError.hidden = true;
  lead.append(summaryError);
  const setup = mountRunSetup();
  // Until the room is ready and the page knows what to show (ended.ts), three grey message shapes stand
  // where it will be: an empty page reads as broken (P9). See settled, below.
  const skeleton = document.createElement("div");
  skeleton.className = "skeleton";
  skeleton.setAttribute("aria-hidden", "true");
  for (let i = 0; i < 3; i++) skeleton.append(Object.assign(document.createElement("div"), { className: "sk-msg" }));
  const main = document.createElement("main");
  main.id = "main";
  const section = document.createElement("section");
  section.className = "controls";
  // The session: Run, Driver, the queue and Room, behind a toggle in the dock (P7). Its
  // line says who drives and whether a run is on, so a closed toggle still answers both.
  const session = document.createElement("details");
  session.className = "session";
  session.hidden = true; // until the first frame says whether the viewer has controls
  const sessionLine = document.createElement("summary");
  session.append(sessionLine, section);
  const showSession = () => {
    session.hidden = !you || !hasControls(you);
    sessionLine.textContent = `Session · ${drives(state.driver, you?.principal, state.login(state.driver))} · ${state.running() ? "a run is on" : "no run"}`;
  };
  const forkPanel = document.createElement("section");
  // The dock: the session, the composer (mounted with the first state frame), then the
  // page's act notice and the connection.
  const footer = document.createElement("footer");
  footer.className = "page-dock";
  const composerEl = document.createElement("div");
  composerEl.className = "composer";
  const meta = document.createElement("div");
  meta.className = "dock-meta";
  const notice = document.createElement("span");
  notice.className = "notice act-notice";
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  const status = document.createElement("span");
  status.className = "status";
  status.textContent = "connecting…";
  meta.append(notice, status);
  footer.append(session, composerEl, meta);
  // The rail beside the conversation, not in main: mountViews wipes main's children.
  const coordinationRegion = document.createElement("div");
  const coordination = mountCoordinationPanel(coordinationRegion, {
    confirm: (c) => confirmCoordination(id, c, o.get),
    recover: (r) => recoverCoordination(id, r, o.get),
    refresh: () => loadSummary(),
  });
  const nextRoom = mountNextRoom(id, () => fetchNeeds(undefined, undefined, o.get), setCount);
  const capabilitiesRegion = document.createElement("section");
  const roomCapabilities = mountCapabilities(capabilitiesRegion, id, {
    get: o.get,
    onUpdated: () => {
      loadSummary();
      void needsPanelView.refresh(true);
      void nextRoom.acted();
    },
    name: (sub) => {
      const principal = `human:${sub}`;
      return personName({ principal, login: state.login(principal) }, you?.principal);
    },
  });
  const state = new RoomState();
  let snap: Snapshot | undefined;
  let summary: Summary | undefined;
  let you: Snapshot["you"] | undefined;
  let composer: ReturnType<typeof mountGuideComposer> | undefined;
  const sender = {
    send: (f: Record<string, unknown>) => {
      const sent = pending.send(conn, f);
      sayAct(sent ? "" : "Not connected: the action was not sent. Retry once the room is live.");
      return sent;
    },
  };
  const team = mountTeamPanel({
    roomId: id,
    conn: sender,
    state,
    you: () => you,
    snap: () => snap,
    summary: () => summary,
    get: o.get,
    onPromote: (plainText) => {
      pane.closeDrawer();
      composer?.prefillGuide(plainText);
    },
    onCountChange: (n) => pane.setTeamCount(n),
  });
  // The transcript's view (Narrative or Activity) heads it, outside main: mountViews wipes main.
  const transcriptHead = document.createElement("div");
  const pane = mountRailPane(
    {
      select: (run) => { void runView.select(run); },
      you: () => snap?.you.principal,
      stripBefore: lead, // what waits for the reader comes first, then what the room holds
      team: {
        el: team.el,
        onOpen: () => {
          team.onOpen();
          void markMentionsRead(id, o.get).then((read) => {
            if (!stopped && read > 0) void needsPanelView.refresh(true);
          }).catch(() => {});
        },
      },
    },
    needsPanel, capabilitiesRegion, nextRoom.el, lead, coordinationRegion, transcriptHead, skeleton, main, forkPanel,
  );
  const { rail, body: roomBody } = pane;
  const viewToggle = mountTranscriptView(roomBody);
  transcriptHead.replaceWith(viewToggle.el);
  rail.extras.append(setup.el);
  app.replaceChildren(sandbox, header, banner, roomBody, footer);
  // The first state frame, summary and needs land apart, and each grew the header, the cards and the
  // dock under the reader's eyes. data-loading (app.css) holds the header at its usual height and shows
  // the grey shapes alone until all three are in and the column's view is chosen (ended.ts), so the page
  // appears once. Two seconds after the frame the page stops waiting: a room whose column is not chosen
  // yet keeps the shapes there.
  app.dataset.loading = "";
  let patience: ReturnType<typeof setTimeout> | undefined;
  let summaryIn = false;
  let needsIn = false;
  const showSkeleton = () => {
    skeleton.hidden = app.dataset.loading === undefined && (roomBody.dataset.show !== "wait" || roomBody.hasAttribute("data-run"));
  };
  const settled = (late = false) => {
    if (app.dataset.loading === undefined || !snap || !summaryIn || !needsIn || (roomBody.dataset.show === "wait" && !late)) return;
    clearTimeout(patience);
    // On a phone what waits for the reader is one screen, the log's tail another: the page opens on the first.
    if (needsPanelView.count() > 0 && onPhone()) {
      const followed = follow.on();
      follow.hold();
      if (followed) window.scrollTo(0, 0); // the page had gone to the tail; a reader who scrolled had let go of it
    }
    refreshStrip(); // the band drops the next step a card holds: now, not at the next second
    delete app.dataset.loading;
    showSkeleton();
    follow.changed();
    runView.set(summary?.flow?.nodes ?? []); // a run the URL names opens, and scrolls into view, only now
    land(); // a link's card can be scrolled to only now
  };
  const showRail = (sum: Summary) =>
    pane.show(sum.flow, sum.status.phase, Date.now(), Number(sum.cursor?.replace("seq:", "")) || 0, sum.queued?.items?.length ?? 0,
      sum.status.policy ? mergeMode(sum.status.policy) : undefined, sum.status.pr);
  // The pinned block (the unsandboxed banner, then the header) and the dock place the sticky rail between
  // them. The header strip's left edge, past the lockup: on a wide screen the conversation and the composer
  // start there (app.css), one left edge from the title down. The lockup's width moves it when the display
  // face loads; the header's size may not.
  const lockup = header.querySelector<HTMLElement>(".brand");
  const untrack = trackPinned({ header, banner: sandbox, dock: footer, also: lockup ? [lockup] : [],
    onSize: () => app.style.setProperty("--strip-x", `${header.querySelector<HTMLElement>(":scope > .strip")?.offsetLeft ?? 16}px`) });
  const views = mountViews(main, (seq) => fork.open(seq), () => snap?.you.principal, (p) => state.login(p));
  // The live tail: the transcript's last line while an agent runs (chat.ts liveTail).
  const tail = liveTail();
  const chatView = main.querySelector<HTMLElement>(".view-chat")!;
  chatView.after(tail.el);
  // The transcript is a log named by its heading; its voice says new prose and messages only.
  viewToggle.heading.id = "transcript"; // the page's one: the skip link's target
  const announcer = transcriptLog(chatView, viewToggle.heading);
  app.append(announcer.el); // beside the page's regions: a folded log hides the heading, never the voice
  // Follow the tail: its toggle beside the view's, its "N new below" chip at the foot of the
  // transcript's column: the body's, not main's, so it stays in view above the transcript too.
  const follow = mountFollow(chatView);
  viewToggle.el.append(follow.button);
  forkPanel.after(follow.chip);
  const dock = mountDock(footer, composerEl, () => follow.changed());
  // The room's keys (shortcuts.ts); e is the view toggle's own. Each answers whether it acted.
  const shortcuts = mountShortcuts({
    n: () => { const now = header.querySelector<HTMLButtonElement>(".now-link"); now?.click(); return !!now || ended.openLog(); },
    f: () => follow.toggle(),
    "[": () => pane.step(-1),
    "]": () => pane.step(1),
    "/": () => {
      const box = composerEl.querySelector<HTMLTextAreaElement>("textarea");
      if (!box || box.disabled || box.closest("[hidden]")) return false;
      box.focus();
      return true;
    },
  }, { active: () => header.isConnected });
  viewToggle.el.append(shortcuts.button);
  // Past the skip to main: the transcript's heading and the message box, each one Tab from the top.
  ensureSkipTo(viewToggle.heading.id, "Skip to the transcript", () => { ended.openLog(); return viewToggle.heading; });
  const toNeeds = () => { needsPanel.scrollIntoView?.({ block: "start" }); needsPanel.tabIndex = -1; return needsPanel; };
  const skipToNeeds = ensureSkipTo("needs-title", "Skip to what needs you", toNeeds, "main");
  skipToNeeds.hidden = true; // until a card is there: refreshStrip
  ensureSkipTo("message-box", "Skip to the message box", () => composerEl.querySelector<HTMLTextAreaElement>("textarea:not(:disabled)"));
  // What an ended room opens on (ended.ts): its outcome and its runs, the log folded.
  const adviceSlot = document.createElement("div");
  adviceSlot.className = "advice-slot";
  let adviceCheck: Promise<void> | undefined;
  const ensureAdvice = () => {
    if (adviceCheck) return;
    adviceCheck = fetchInstall(o.get).then((info) => {
      if (stopped || !info?.capabilities?.recommendations) return;
      const a = mountAdvice(id, o.get);
      adviceSlot.replaceChildren(a.el);
      a.load();
    }).catch(() => {});
  };
  const ended = mountEnded(roomBody, viewToggle.el, {
    select: (run) => { void runView.select(run); },
    show: (seq) => showRow(seq),
    you: () => snap?.you.principal,
    login: (p) => state.login(p),
    painted: () => { showSkeleton(); settled(); },
    opened: () => follow.hold(), // the reader opened it to read: it does not start at the bottom
    chosen: () => place.ready(),
    below: adviceSlot,
  });
  // Main is the transcript: folded, it holds nothing, and the skip link goes to the outcome instead.
  main.tabIndex = -1;
  ensureSkipTo("main", "Skip to main content", () => (roomBody.dataset.show === "outcome" && !roomBody.hasAttribute("data-run") ? ended.el : main));
  // showRow takes the reader to an event: the chat's row, else the raw log's (the chat folds a result
  // into its call's row, which carries the call's seq). A row gone at the cap finds nothing. A run
  // view and the folded log hide these rows, so the one closes and the other opens first.
  const showRow = (seq: number) => {
    runView.leave();
    ended.openLog();
    const row = main.querySelector<HTMLElement>(`.view-chat [data-seq="${seq}"]`) ?? main.querySelector<HTMLElement>(`.view-raw [data-seq="${seq}"]`);
    if (row) focusRow(row);
  };
  // A reload, or Back from another page, returns to the row last read: the page's, not the browser's,
  // which would scroll before the log is there.
  if ("scrollRestoration" in history) history.scrollRestoration = "manual";
  const inRun = () => location.hash.startsWith("#run=");
  const place = mountPlace(id, {
    root: () => main.querySelector(".run-view") ?? main,
    log: () => roomBody.dataset.show !== "outcome" || inRun(),
    atTail: () => follow.on() && !inRun(),
    openLog: () => { if (!inRun()) ended.openLog(); follow.hold(); },
    linked: () => location.hash.length > 1 && !inRun(),
  });
  const runView = mountRunView(main, {
    load: (after, limit) => fetchEvents(id, after, limit, o.get),
    views: (el) => mountViews(el, (seq) => fork.open(seq), () => snap?.you.principal, (p) => state.login(p)),
    chosen: (run) => { rail.chosen(run); roomBody.toggleAttribute("data-run", run !== undefined); showSkeleton(); },
    shots: { room: id, load: async (run) => (await fetchShots(id, o.get)).filter((s) => s.run === run) },
  });
  // The page opens at the log's tail: what came before it is counted above the transcript, and loads there.
  const earlier = mountEarlier({
    load: (after, limit) => fetchEvents(id, after, limit, o.get),
    views: (el) => {
      const v = mountViews(el, (seq) => fork.open(seq), () => snap?.you.principal, (p) => state.login(p));
      return { ...v, apply: (e) => { v.apply(e); ended.apply(e); } }; // the list of runs holds what people said there too
    },
    before: () => follow.hold(),
  });
  main.prepend(earlier.el);
  const scrollIndex = mountScrollIndex(chatView,
    { nodes: () => summary?.flow?.nodes ?? [], mark: (run) => rail.mark(run) });
  let enabledActs = new Set<string>(Array.isArray(o.roomActs) ? o.roomActs : []);
  const roomActsPromise = typeof o.roomActs === "function" ? o.roomActs().catch(() => [] as string[]) : undefined;
  mountPrimaryNav(headerActions, "rooms", o.get);
  // The room's Stop sits in the Now band, beside Needs you: the two acts that answer what the band says.
  const stopControl = mountStop(strip.stopSlot, sender, state, () => snap?.you, () => enabledActs.has("stop"));
  const startControl = mountStartAnyway(strip.stopSlot, sender, state, () => snap?.you, () => enabledActs.has("retry"));
  mountSystemLink(headerActions, "/system", false);
  mountBell(headerActions, o.get);
  mountThemeButton(headerActions, theme);
  if (roomActsPromise) {
    void roomActsPromise.then((acts) => {
      enabledActs = new Set(acts);
      stopControl.refresh();
      startControl.refresh();
    });
  }
  const pin = mountPin(header, strip.pinSlot, () => state.running());
  const needsPanelView = mountNeeds(needsPanel, sender, state, () => snap?.you, { rowFor: views.rowFor, reveal: () => { runView.leave(); ended.openLog(); } }, () => snap?.fourEyes,
    // The panel's list is this room's from the route the CLI and the tools read (CD21), through the
    // page's own fetch so a test drives it as it drives the summary.
    { needs: () => fetchNeeds(id, undefined, o.get), roomActs: roomActsPromise ? () => roomActsPromise : o.roomActs,
      roomId: id, get: o.get, githubApprove: o.githubApprove, hands: {
      // A need done in this room takes the reader to its control: the session opened at the group.
      openSession(to) {
        session.open = true;
        const group = session.querySelector<HTMLElement>(to === "close" ? ".group-room" : ".group-driver");
        if (group instanceof HTMLDetailsElement) group.open = true;
        const target = to === "close" ? group?.querySelector<HTMLElement>('[data-act="close"]') : group;
        if (!target) return;
        if (target === group) target.tabIndex = -1;
        target.scrollIntoView?.({ block: "nearest" });
        target.focus({ preventScroll: true });
      },
      focusCoordination() {
        const go = coordinationRegion.querySelector<HTMLElement>("button") ?? coordinationRegion;
        if (go === coordinationRegion) go.tabIndex = -1;
        go.scrollIntoView?.({ block: "start" });
        go.focus({ preventScroll: true });
      },
      focusCapability(grantID) {
        if (!roomCapabilities.focus(grantID)) {
          capabilitiesRegion.tabIndex = -1;
          capabilitiesRegion.scrollIntoView?.({ block: "start" });
          capabilitiesRegion.focus({ preventScroll: true });
        }
      },
      openTeam() {
        pane.openTeam();
        team.focusInput();
      },
    } });
  let controls: ReturnType<typeof mountControls> | undefined;
  const steerDraftParam = new URLSearchParams(location.search).get("steer")?.trim() ?? "";
  let steerDraftLoaded = false;
  const say = (text: string) => { notice.textContent = text; };
  // Outcome notice when returning from GET /approve/github/callback (?approve=<outcome>&head=<sha>).
  const approveNotice = (() => {
    try {
      const q = new URLSearchParams(location.search);
      const outcome = q.get("approve");
      if (!outcome) return "";
      const head = q.get("head") ?? "";
      q.delete("approve");
      q.delete("head");
      const next = `${location.pathname}${q.size ? `?${q}` : ""}${location.hash}`;
      history.replaceState(history.state, "", next);
      switch (outcome) {
        case "posted":
          return head ? `Approved ${head} on GitHub. The merge gate will read your review.` : "Approved on GitHub. The merge gate will read your review.";
        case "head_moved":
          return "Not approved: a new commit arrived — read it before approving.";
        case "login_mismatch":
          return "Not approved: the GitHub account you authorized does not match your linked GitHub account.";
        case "github_error":
          return "Not approved: GitHub refused the review. Try again or approve on the pull request.";
        case "state_invalid":
          return "Not approved: the approval request expired or was started in another browser. Try again.";
        default:
          return "";
      }
    } catch { return ""; }
  })();
  if (approveNotice) say(approveNotice);
  if (approveNotice.startsWith("Approved")) void nextRoom.acted();
  // What an act said (a refusal, not connected, a lost act): an ack clears only that,
  // never a notice the controls set meanwhile, such as a lost token's. A send that went
  // out supersedes every notice.
  let actSaid = "";
  const sayAct = (text: string) => { say((actSaid = text)); };
  const clearAct = () => { if (notice.textContent === actSaid) sayAct(""); };
  const roomFollow = mountFollowButton({ kind: "room", id, get: o.get, onError: sayAct, onClearError: clearAct });
  strip.mountFollow(roomFollow.button);
  // Refusals in a row the room list answered without this room (R11); while any, the
  // page says it is checking the room rather than reconnecting.
  let absent = 0;
  let checking = false;
  // write changes a live region only when its words do: each change is read aloud again.
  const write = (region: HTMLElement, text: string) => { if (region.textContent !== text) region.textContent = text; };
  const showSandbox = () => {
    const ids = state.unsandboxed();
    sandbox.hidden = ids.length === 0;
    write(sandbox, sandbox.hidden ? "" : `Not sandboxed: run ${ids.join(", ")} runs without gVisor (ALLOW_UNSANDBOXED=1). ` +
      "Its code runs as a plain container that holds your model key and GitHub token.");
  };
  const showBanner = () => {
    banner.hidden = connection === "live" && !checking;
    write(banner, banner.hidden ? "" : checking ? "Checking the room…" : connection.charAt(0).toUpperCase() + connection.slice(1));
  };
  let mark = 0; // the latest state frame's throughSeq
  // The first state frame's throughSeq: what the page loaded as history. A steer's receipt
  // after it is news to its sender, a reconnect's replay included; one at or before it is not.
  let loadedThrough: number | undefined;
  let dashboards: Dashboard[] = [];
  let connection = "connecting…";
  let events = 0; // the counters' last seq, for the dock's connection, on hover
  let lastEventAt: number | undefined; // the newest event's time: the pulse's evidence of life
  const showStatus = () => {
    // Why, and when the page retries, is the banner's: the dock keeps one word.
    status.textContent = connection === "live" ? "connected" : connection.replace(/^(\w+) in .*$/, "$1…");
    status.title = connection === "live" ? `${events} events` : connection;
  };
  // The strip renders from the state frame alone until a summary arrives: a summary
  // that cannot be fetched leaves the room's id, phase, driver and you in place.
  // The pulse (liveness.ts) gates every working animation: the band's, the tail's and the rail's
  // (room-body's data-pulse).
  const refreshStrip = (sum = summary) => {
    const t = Date.now();
    const beat = pulse({ live: connection === "live", running: state.running(), lastEventAt, now: t });
    const latest = state.latest();
    strip.update({ roomId: id, snap, phase: state.phase, driver: state.driver,
      sealedBy: state.closed, sealed: state.sealed, summary: sum, needs: needsPanelView.count(), approvals: needsPanelView.approvalCounts(),
      now: latest, running: state.running(), ran: state.ran(), cardActs: ["plan"].filter((a) => needsPanelView.offers(a)), startHere: startControl.offered(), pulse: beat,
      presence: state.presence() });
    setup.update({ roomId: id, summary: sum, snap, driver: state.driver, driverLogin: state.login(state.driver), dashboards, running: state.running() });
    pane.sync();
    skipToNeeds.hidden = needsPanelView.count() === 0;
    tail.update({ latest, running: state.running(), pulse: beat, now: t, lastSeq: () => lastVisibleSeq(chatView) });
    follow.running(state.running());
    pin.refresh();
    const on = beat.on ? "on" : "off";
    if (roomBody.dataset.pulse !== on) roomBody.dataset.pulse = on;
  };
  void o.dashboards?.().then((d) => { dashboards = d; refreshStrip(); }).catch(() => { /* no links */ });
  // The pill takes the reader, and the keyboard focus, to the panel.
  strip.onNeedsClick(() => { toNeeds().focus({ preventScroll: true }); });
  strip.onApprovalsClick(() => needsPanelView.focusFirst());
  strip.onNowClick(showRow);
  // The strip's ages (the Now line's, the run's) move with the clock: one timer per
  // mounted page, rewriting them in place every second. It stops with the page, and on
  // its own once the page has left app (a re-mount or the "no such room" page replaced it).
  const ticker = setInterval(() => {
    if (!app.contains(header)) { clearInterval(ticker); clearTimeout(patience); untrack(); scrollIndex.disconnect(); rail.dispose(); strip.dispose(); pin.dispose(); viewToggle.dispose(); announcer.dispose(); follow.dispose(); dock.dispose(); earlier.dispose(); shortcuts.dispose(); roomCapabilities.dispose(); ended.dispose(); place.dispose(); runView.dispose(); landing.dispose(); }
    else { needsPanelView.refresh(); refreshStrip(); rail.tick(Date.now()); roomCapabilities.tick(Date.now()); landing.try(); }
  }, 1000);
  // The summary loads on mount, then at most once a second while events it folds arrive
  // (R27). A failed fetch shows its text on the error line and leaves the stream alone.
  let refreshTimer: ReturnType<typeof setTimeout> | undefined;
  let stopped = false;
  // Responses can overlap: only one newer than the last rendered one counts, and an
  // unchanged summary is not rebuilt (it would drop the focus on a link in it). A render
  // that throws keeps the blocks, shows its error, and counts as not shown, so the next
  // refresh tries again.
  const steeringEvents = new Map<number, RoomEvent>();
  const rememberCtx = { canTeach: false, repository: "", get: o.get };
  const attachRemember = (ev: RoomEvent) => {
    if (!rememberCtx.canTeach) return;
    const msg = main.querySelector<HTMLElement>(`.view-chat [data-seq="${ev.seq}"]`);
    const tools = msg?.parentElement?.classList.contains("row")
      ? msg.parentElement.querySelector<HTMLElement>(":scope > .row-tools")
      : null;
    if (!tools || tools.querySelector(".remember-this")) return;
    const btn = rememberAction(ev, id, rememberCtx);
    if (btn) tools.prepend(btn);
  };
  void fetchRoomRules(id, o.get).then((rules) => {
    Object.assign(rememberCtx, rules);
    for (const sev of steeringEvents.values()) attachRemember(sev);
  });

  const roomSkills = mountRoomSkills(setup.skills, id, o.get);

  let requested = 0;
  let rendered = 0;
  let shown = "";
  const loadSummary = () => {
    refreshTimer = undefined;
    const n = ++requested;
    const followEpoch = roomFollow.epoch();
    void roomSkills.refresh();
    fetchSummary(id, o.get).then((sum) => {
      if (stopped || n < rendered) return;
      rendered = n;
      const key = JSON.stringify(sum);
      if (key !== shown) {
        summary = sum; // first: a controls group mounted by a render below, or the next tick, reads it
        needsPanelView.setSummary(sum); // before the strip: its count reads it
        controls?.setSummary(sum);
        stopControl.setSummary(sum);
        startControl.setSummary(sum);
        if (sum.status.following !== undefined) roomFollow.set(sum.status.following, { ifEpoch: followEpoch });
        refreshStrip(sum); // a strip that throws leaves the rail's blocks as they were
        renderEvidence(setup.evidence, sum, (run) => { void runView.select(run, true); });
        renderPolicy(setup.policy, sum);
        renderProfile(setup.profile, sum);
        showRail(sum);
        team.refresh();
        coordination.set(sum.flow?.coordination, sum.coordination);
        const runActive = sum.status.state === "running" || (sum.status.run != null && !sum.status.run.endedAt);
        roomCapabilities.setFindings(sum.capabilities, runActive);
        ended.summary(sum);
        if (isEnded(sum)) ensureAdvice();
        if (app.dataset.loading === undefined) runView.set(sum.flow?.nodes ?? []);
        shown = key;
      }
      summaryError.hidden = lead.hidden = true;
      summaryIn = true;
      settled();
    }).catch((e) => {
      if (stopped || n < rendered) return;
      summaryError.replaceChildren(renderFetchError(e instanceof Error ? e.message : String(e), () => loadSummary()));
      summaryError.hidden = lead.hidden = false;
      summaryIn = true;
      ended.summary(undefined);
      settled();
    });
  };
  const scheduleSummary = () => { refreshTimer ??= setTimeout(loadSummary, 1000); };
  // The rooms list and the broker link a card: #needs-title, #approval-<id> (or the bare id, maku
  // status and the summary's needsYou url), #capability-<id>, #team. It lands once (landing.ts).
  const landing = mountLanding((id) => {
    if (app.dataset.loading !== undefined) return false;
    if (id.startsWith("run=") || id === "screenshots" || id.startsWith("screenshots-")) return false; // the run view's
    let landed = false;
    if (id === "team") {
      pane.openTeam();
      team.focusInput();
      landed = true;
    } else if (id === "approve") {
      const btn = needsPanel.querySelector<HTMLElement>('button[data-act="github-approve"]');
      if (btn) {
        btn.scrollIntoView?.({ block: "nearest" });
        btn.focus({ preventScroll: true });
        landed = true;
      }
    } else if (id === "needs-title") {
      // The panel, not one card: a card is rebuilt when the broker says what the viewer may press.
      landed = needsPanelView.count() > 0;
      if (landed) toNeeds().focus({ preventScroll: true });
    } else if (id.startsWith("capability-")) {
      landed = roomCapabilities.focus(id.slice("capability-".length));
    } else landed = focusApproval(id.replace(/^approval-/, ""));
    if (landed) follow.hold(); // the link put the reader on a card: new rows must not pull them away
    return landed;
  });
  const land = () => landing.try();
  const capIdentityKey = () => `${snap?.you.principal ?? ""}|${snap?.you.role ?? ""}|${state.driver ?? ""}|${state.phase ?? ""}`;
  let lastCapIdentity = "";
  const refreshCapabilities = (force = false) => {
    const next = capIdentityKey();
    if (!force && next === lastCapIdentity) return;
    lastCapIdentity = next;
    void roomCapabilities.refresh(next).then(() => landing.try());
  };
  const conn = new RoomConnection(id, {
    // A state frame comes on every (re)connect: an invite may have changed the role.
    onState: (s: Snapshot, throughSeq: number) => {
      snap = s;
      if (app.dataset.loading !== undefined) patience ??= setTimeout(() => { summaryIn = needsIn = true; settled(true); }, 2000);
      mark = throughSeq;
      loadedThrough ??= throughSeq;
      follow.loaded(throughSeq); // the history the page loads is never "new below"
      absent = 0; // the broker let us in: the room is readable
      checking = false;
      showBanner();
      state.reset(s, throughSeq);
      if (s.following !== undefined) roomFollow.set(s.following, { inherited: Boolean(s.followInherited) });
      void needsPanelView.refresh().finally(() => { needsIn = true; settled(); });
      showSandbox();
      refreshStrip();
      // One you for the page: the controls and the composer read it, and an invite that
      // changes the role updates it in place.
      if (you) Object.assign(you, s.you);
      else you = { ...s.you };
      if (!hasControls(s.you)) {
        controls = undefined;
        section.replaceChildren();
      } else {
        if (!controls) {
          controls = mountControls(section, sender, state, you, say);
          if (summary) controls.setSummary(summary);
        }
        controls.refresh();
      }
      if (!composer) {
        composer = mountGuideComposer(composerEl, sender, state, you, { roomId: id });
        composer.setLive(connection === "live");
        if (steerDraftParam && !steerDraftLoaded && you.role !== "watcher") {
          steerDraftLoaded = true;
          const next = new URL(location.href);
          next.searchParams.delete("steer");
          history.replaceState(null, "", next.pathname + next.search + next.hash);
          const target = composer;
          void fetchSteerDraft(id, steerDraftParam, o.get).then((res) => {
            if (stopped) return;
            if (res === "expired") target.showSteerNotice("error", "This steer link expired after 10 minutes. Write your steer below.");
            else if (res === "missing") target.showSteerNotice("error", "This steer link is unavailable or belongs to another account.");
            else target.prefillGuide(res.text, () => { void markSteerDraftSent(id, steerDraftParam, o.get).catch(() => {}); });
          }).catch(() => {});
        }
      }
      composer.refresh();
      dock.sync(); // before the first paint: a restored draft opens it, an empty field rests
      team.refresh();
      stopControl.refresh();
      startControl.refresh();
      showSession();
      refreshCapabilities(true);
      ended.state(state.running(), throughSeq);
      settled();
      land();
    },
    onEvent: (e) => {
      const isTeamComment = e.type === "message" && e.payload?.kind === "team_comment";
      if (!isTeamComment) {
        const at = Date.parse(e.ts);
        if (Number.isFinite(at) && (lastEventAt === undefined || at > lastEventAt)) lastEventAt = at;
      }
      earlier.starts(e.seq);
      views.apply(e);
      if (team.apply(e) && e.seq > mark) {
        if (!pane.isTeamVisible()) {
          pane.markTeamUnread();
        } else if (Array.isArray(e.payload?.mentions) && e.payload.mentions.length > 0) {
          void markMentionsRead(id, o.get).then((read) => {
            if (!stopped && read > 0) void needsPanelView.refresh(true);
          }).catch(() => {});
        }
      }
      composer?.observe(e, e.seq > (loadedThrough ?? Infinity));
      // History the state frame already covers (a replay, a reconnect) is not news.
      if (snap && e.seq > mark) announcer.offer(e, snap.you.principal);
      follow.changed();
      if (e.type === "message" && e.actor.kind === "human" && e.payload?.delivery === "steering") {
        steeringEvents.set(e.seq, e);
        attachRemember(e);
      }
      rail.live(e);
      runView.apply(e);
      scrollIndex.refresh();
      if (changesSummary(e)) scheduleSummary();
      state.apply(e);
      needsPanelView.refresh();
      showSandbox();
      refreshStrip();
      controls?.refresh();
      composer?.refresh();
      team.refresh();
      stopControl.refresh();
      startControl.refresh();
      showSession();
      refreshCapabilities(false);
      ended.apply(e);
      ended.running(state.running());
      land();
      // A membership change naming you: the page projects none (R10). The reconnect's
      // state frame re-resolves you, and the broker re-checks every act anyway.
      if (e.type === "participant" && e.seq > mark && e.payload?.principal === snap?.you.principal) conn.resync();
    },
    onAck: (f) => {
      const kind = pending.ack(f);
      // A refused team comment is told beside its own Send (team-panel.ts), not in the dock.
      if (!f.rejected) {
        clearAct();
        if (answersNeed(kind)) void nextRoom.acted();
      }
      else if (kind !== "team_comment") sayAct(rejection(f.rejected, kind));
      controls?.onAck(f);
      composer?.onAck(f);
      team.onAck(f);
      fork.onAck(f);
      stopControl.onAck(f);
      startControl.onAck(f);
      needsPanelView.onAck(f);
      needsPanelView.refresh();
    },
    onPresence: (viewers) => {
      state.setPresence(viewers);
      namePeople(app, (p) => state.login(p), snap?.you.principal);
      showSession();
      team.refresh();
      refreshStrip();
    },
    // Refused before it opened: an expired session (a 401 from the list signs in
    // again), a broker restarting, or a room this caller cannot read. Only the list
    // tells the last apart, and it says the same of a room that does not exist: no
    // existence oracle (R11). A room just created is refused until roomctrl writes its
    // log row, and the list reads a replica's informer cache, which may lag the POST:
    // only three absent answers in a row, a backoff apart, stop the page.
    onRefused: () => void api("/api/rooms", {}, o.get).then(async (r) => {
      if (!r.ok) return;
      const rooms = (await r.json()) as { id: string }[];
      if (rooms.some((row) => row.id === id)) {
        absent = 0;
        checking = false;
        showBanner();
        return;
      }
      if (++absent < 3) {
        checking = true;
        showBanner();
        return;
      }
      conn.stop();
      stopped = true;
      landing.dispose();
      clearTimeout(refreshTimer);
      clearTimeout(patience);
      clearInterval(ticker);
      untrack();
      scrollIndex.disconnect();
      rail.dispose();
      strip.dispose();
      pin.dispose();
      viewToggle.dispose();
      announcer.dispose();
      follow.dispose();
      dock.dispose();
      earlier.dispose();
      shortcuts.dispose();
      roomCapabilities.dispose();
      ended.dispose();
      place.dispose();
      runView.dispose();
      noRoom(app, theme, o.get);
    }).catch(() => {}),
    onCounters: (c) => {
      events = c.last;
      ended.history(c.last);
      views.counters(`seq ${c.last} · gaps ${c.gaps} · dups ${c.duplicates}`);
      showStatus();
    },
    onStatus: (s) => {
      footer.dataset.status = s.startsWith("reconnecting") ? "reconnecting" : s;
      connection = s;
      if (s !== "live") state.setPresence([]);
      showStatus();
      showBanner();
      composer?.setLive(s === "live");
      team.setLive(s === "live");
      showSandbox();
      refreshStrip();
      pending.status(s);
    },
  }, o);
  const pending = new PendingActs(sayAct);
  const fork = mountFork(forkPanel, sender, state);
  showSandbox();
  refreshStrip();
  loadSummary();
  conn.connect();
}
