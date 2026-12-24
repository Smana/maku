// SPDX-License-Identifier: Apache-2.0

// The dedicated Team discussion panel in the room's right rail: renders human-only team_comment
// events isolated from agents, lets any repository reader (Watcher+) post comments with @mention
// autocomplete, and offers Collaborator+ a manual "Use as agent note" promotion into the Guide
// agent bar. Every untrusted string enters the DOM via text nodes only (T10).

import { fetchParticipants } from "./api";
import { actorName, idTail } from "./chat";
import type { Frame, RoomEvent, Snapshot } from "./conn";
import { act, button, el, maxMessageBytes, messageSize, named, type Sender } from "./controls";
import { clockEl, setDay } from "./format";
import { markdown } from "./render";
import type { RoomState } from "./room-state";
import { safeLink, type Summary } from "./summary";

export interface TeamPanelOptions {
  roomId: string;
  conn: Sender;
  state: RoomState;
  you: () => Snapshot["you"] | undefined;
  snap: () => Snapshot | undefined;
  summary?: () => Summary | undefined;
  get?: typeof fetch;
  onPromote: (plainText: string) => void;
  onCountChange?: (count: number) => void;
}

export interface TeamPanel {
  el: HTMLElement;
  apply(ev: RoomEvent): boolean;
  refresh(): void;
  onAck(f: Frame): void;
  setLive(on: boolean): void;
  onOpen(): void;
  count(): number;
  focusInput(): void;
}

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const GITHUB_ALPHA_LOGIN = /^[A-Za-z](?:[A-Za-z0-9]|-(?=[A-Za-z0-9])){0,38}$/;
const MENTION_LOGIN_RE = /^[A-Za-z0-9](?:[A-Za-z0-9]|-(?=[A-Za-z0-9])){0,38}$/;
const MENTION_TOKEN_RE = /@([A-Za-z0-9-]+)/g;
const ACTIVE_MENTION_RE = /(?:^|[\s([{"'])@([A-Za-z0-9-]*)$/;
const MAX_SUGGESTIONS = 8;

let mentionListIds = 0;

function validMentionBefore(ch: string | undefined): boolean {
  if (!ch) return true;
  if (/[\p{L}\p{N}\p{M}]/u.test(ch)) return false;
  return !"_.+-%/@".includes(ch);
}

function validMentionAfter(rest: string): boolean {
  if (!rest) return true;
  const ch = rest[0];
  if (/[\p{L}\p{N}\p{M}]/u.test(ch)) return false;
  if ("_@/[-".includes(ch)) return false;
  if (ch === ".") {
    if (rest.length === 1) return true;
    const next = rest[1];
    return !/[\p{L}\p{N}\p{M}_]/u.test(next);
  }
  return true;
}

// highlightMentions walks text nodes inside root (skipping code, pre and links) and wraps valid
// @login tokens in <span class="team-mention"> using DOM nodes only.
function highlightMentions(root: HTMLElement): void {
  const skip = new Set(["CODE", "PRE", "A"]);
  const textNodes: Text[] = [];
  const walk = (node: Node) => {
    for (let child = node.firstChild; child; child = child.nextSibling) {
      if (child.nodeType === Node.TEXT_NODE) {
        textNodes.push(child as Text);
      } else if (child.nodeType === Node.ELEMENT_NODE && !skip.has((child as Element).tagName)) {
        walk(child);
      }
    }
  };
  walk(root);

  for (const node of textNodes) {
    const value = node.nodeValue ?? "";
    if (!value.includes("@")) continue;
    MENTION_TOKEN_RE.lastIndex = 0;
    let last = 0;
    const frag = document.createDocumentFragment();
    let changed = false;
    let m: RegExpExecArray | null;
    while ((m = MENTION_TOKEN_RE.exec(value)) !== null) {
      const start = m.index;
      const end = start + m[0].length;
      const before = start > 0 ? value[start - 1] : undefined;
      const after = value.slice(end);
      if (!MENTION_LOGIN_RE.test(m[1]) || !validMentionBefore(before) || !validMentionAfter(after)) continue;
      if (start > last) frag.append(document.createTextNode(value.slice(last, start)));
      frag.append(el("span", { className: "team-mention", textContent: m[0] }));
      last = end;
      changed = true;
    }
    if (changed) {
      if (last < value.length) frag.append(document.createTextNode(value.slice(last)));
      node.replaceWith(frag);
    }
  }
}

function viaLabel(via: unknown): { cls: string; text: string } | undefined {
  if (via === "slack") return { cls: "team-via-slack", text: "via Slack" };
  if (via === "cli") return { cls: "team-via-cli", text: "via CLI" };
  return undefined;
}

export function mountTeamPanel(o: TeamPanelOptions): TeamPanel {
  const root = el("section", { className: "team-panel" });
  const heading = el("h2", { className: "sr-only", textContent: "Team discussion" });
  const header = el("div", { className: "team-header" });
  const note = el("p", { className: "team-note", textContent: "Human-only discussion — never sent to the agent." });
  const syncLine = el("p", { className: "team-sync", hidden: true });
  header.append(note, syncLine);

  const empty = el("p", { className: "team-empty", textContent: "No team comments yet. Discuss here without prompting the agent." });
  const list = el("ol", { className: "team-list" });
  list.setAttribute("aria-label", "Team comments");

  // Team composer (visible to Watcher+ when room is open; hidden when sealed).
  const composer = el("div", { className: "team-composer" });
  const fieldLabel = el("span", { className: "team-label", textContent: "Message the team" });
  const textarea = named(
    el("textarea", {
      name: "teamText",
      maxLength: 4 * maxMessageBytes,
      rows: 2,
      placeholder: "Message the team (@ to mention)…",
    }),
    "Message the team",
  );
  const field = el("label", { className: "team-field" });
  field.append(fieldLabel, textarea);

  const listId = `team-mentions-${++mentionListIds}`;
  const mentionList = el("ul", { className: "team-mentions", id: listId, hidden: true });
  mentionList.setAttribute("role", "listbox");
  mentionList.setAttribute("aria-label", "Mention a teammate");
  textarea.setAttribute("aria-controls", listId);

  const mentionLive = el("span", { className: "sr-only team-mention-live" });
  mentionLive.setAttribute("role", "status");
  mentionLive.setAttribute("aria-live", "polite");
  mentionLive.setAttribute("aria-atomic", "true");

  const notice = el("span", { className: "notice team-notice" });
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");

  const sendLabel = el("span", { textContent: "Send" });
  const sendBtn = button("", "team_comment", () => submit());
  sendBtn.replaceChildren(sendLabel);
  sendBtn.classList.add("primary", "team-send");

  const actions = el("div", { className: "team-actions" });
  actions.append(notice, sendBtn);
  composer.append(mentionList, mentionLive, field, actions);
  root.append(heading, header, empty, list, composer);

  // Known principal -> GitHub login cache gathered from live presence frames.
  const knownLogins = new Map<string, string>();
  interface CommentEntry {
    ev: RoomEvent;
    item: HTMLLIElement;
    authorWrap: HTMLSpanElement;
    authorKey: string;
    promoteBtn: HTMLButtonElement;
    foot: HTMLElement;
  }
  const comments = new Map<number, CommentEntry>();
  let participants: string[] = [];
  let participantsLoaded = false;
  let participantsLoading = false;
  let matches: string[] = [];
  let activeIndex = 0;
  let mentionSpan: { start: number; end: number } | null = null;
  let live = true;
  let over: "" | "bytes" | "frame" = "";
  let sent = { seq: 0, text: "" };

  const canPromote = () => {
    const role = o.you()?.role;
    return (role === "collaborator" || role === "owner") && !o.state.sealed;
  };
  const canComment = () => !!o.you() && !o.state.sealed;

  const absorbPresence = () => {
    for (const v of o.state.presence()) {
      if (v.principal && v.login) knownLogins.set(v.principal, v.login.toLowerCase());
    }
  };

  const resolveAuthor = (ev: RoomEvent): { key: string; nodes: HTMLElement[] } => {
    const viewer = o.you()?.principal;
    const id = ev.actor.id;
    if (viewer && id === viewer) {
      const span = el("span", { className: "team-author", textContent: "you" });
      span.title = id;
      return { key: "you", nodes: [span] };
    }
    const cached = knownLogins.get(id);
    if (cached) {
      const span = el("span", { className: "team-author", textContent: `@${cached}` });
      span.title = id;
      return { key: `login:${cached}`, nodes: [span] };
    }
    if (id.startsWith("github:")) {
      const login = id.slice("github:".length);
      const span = el("span", { className: "team-author", textContent: `@${login}` });
      span.title = id;
      return { key: `gh:${login}`, nodes: [span] };
    }
    if (id.startsWith("human:")) {
      const tail = id.slice("human:".length);
      if (GITHUB_ALPHA_LOGIN.test(tail) && !UUID_RE.test(tail)) {
        const span = el("span", { className: "team-author", textContent: `@${tail}` });
        span.title = id;
        return { key: `alpha:${tail}`, nodes: [span] };
      }
      const short = idTail(id);
      const span = el("span", { className: "team-author", textContent: short });
      span.title = id;
      return {
        key: `short:${id}`,
        nodes: short.includes("…") ? [span, el("span", { className: "sr-only", textContent: id })] : [span],
      };
    }
    const name = actorName(ev.actor, viewer);
    const span = el("span", { className: "team-author", textContent: name });
    span.title = id;
    return { key: `actor:${name}`, nodes: [span] };
  };

  const buildEntry = (ev: RoomEvent): CommentEntry => {
    const p = ev.payload ?? {};
    const plainText = String(p.text ?? "");
    const li = el("li", { className: "team-msg" });
    li.dataset.seq = String(ev.seq);
    li.dataset.at = ev.ts;

    const head = el("header", { className: "team-msg-head" });
    const author = resolveAuthor(ev);
    const authorWrap = el("span", { className: "team-author-wrap" });
    authorWrap.append(...author.nodes);
    head.append(authorWrap);
    const via = viaLabel(p.via);
    if (via) head.append(el("span", { className: `chip team-via ${via.cls}`, textContent: via.text }));
    head.append(clockEl(ev.ts));

    const body = el("div", { className: "team-msg-body" });
    const md = markdown(plainText);
    highlightMentions(md);
    body.append(md);

    const foot = el("div", { className: "team-msg-foot" });
    const promoteBtn = button("Use as agent note", "promote_team_comment", () => o.onPromote(plainText));
    promoteBtn.classList.add("team-promote");
    promoteBtn.hidden = !canPromote();
    foot.append(promoteBtn);
    foot.hidden = promoteBtn.hidden;

    li.append(head, body, foot);
    if (ev.redactions?.length) {
      li.append(el("div", { className: "redacted", textContent: `redacted: ${ev.redactions.join(", ")}` }));
    }
    return { ev, item: li, authorWrap, authorKey: author.key, promoteBtn, foot };
  };

  const upsertEntry = (entry: CommentEntry) => {
    const seq = entry.ev.seq;
    const prev = comments.get(seq);
    if (prev) {
      prev.item.replaceWith(entry.item);
      comments.set(seq, entry);
      markDays(entry.item);
      return;
    }
    comments.set(seq, entry);
    const last = list.lastElementChild as HTMLElement | null;
    if (!last || seq > Number(last.dataset.seq)) {
      list.append(entry.item);
    } else {
      let inserted = false;
      for (let child = list.firstElementChild as HTMLElement | null; child; child = child.nextElementSibling as HTMLElement | null) {
        if (Number(child.dataset.seq) > seq) {
          list.insertBefore(entry.item, child);
          inserted = true;
          break;
        }
      }
      if (!inserted) list.append(entry.item);
    }
    markDays(entry.item);
    empty.hidden = comments.size > 0;
  };

  // A comment that lands can open a day, or take that from the one after it.
  const markDays = (item: HTMLElement) => {
    for (const li of [item, item.nextElementSibling as HTMLElement | null]) {
      if (li) setDay(li, li.dataset.at!, (li.previousElementSibling as HTMLElement | null)?.dataset.at);
    }
  };

  const syncSend = () => {
    const busy = sent.seq !== 0;
    sendBtn.disabled = !live || busy || over !== "";
    sendLabel.textContent = busy ? "Sending…" : "Send";
    if (busy) sendBtn.setAttribute("aria-busy", "true");
    else sendBtn.removeAttribute("aria-busy");
  };

  const measure = () => {
    const m = messageSize(textarea.value);
    over = m.over;
    if (over === "bytes") notice.textContent = "Too long to send: a comment holds at most 16 KiB.";
    else if (over === "frame") notice.textContent = "Too long to send once encoded. Shorten it, or split it into two comments.";
    else if (notice.textContent.startsWith("Too long")) notice.textContent = "";
    syncSend();
  };

  const closeMentions = () => {
    matches = [];
    mentionSpan = null;
    activeIndex = 0;
    mentionList.hidden = true;
    mentionList.replaceChildren();
    mentionLive.textContent = "";
  };

  const insertMention = (login: string) => {
    if (!mentionSpan) return;
    const before = textarea.value.slice(0, mentionSpan.start);
    const after = textarea.value.slice(mentionSpan.end);
    const inserted = `@${login} `;
    textarea.value = `${before}${inserted}${after}`;
    const caret = before.length + inserted.length;
    textarea.selectionStart = textarea.selectionEnd = caret;
    closeMentions();
    measure();
    textarea.focus();
  };

  const renderMentionMenu = () => {
    if (!matches.length) {
      closeMentions();
      return;
    }
    const items = matches.map((login, i) => {
      const optId = `${listId}-opt-${i}`;
      const li = el("li", { className: "team-mention-option", id: optId, textContent: `@${login}` });
      li.setAttribute("role", "option");
      li.setAttribute("aria-selected", String(i === activeIndex));
      li.onmousedown = (e) => { e.preventDefault(); }; // keep focus in textarea
      li.onclick = () => insertMention(login);
      return li;
    });
    mentionList.replaceChildren(...items);
    mentionList.hidden = false;
    const noun = matches.length === 1 ? "suggestion" : "suggestions";
    mentionLive.textContent = `${matches.length} ${noun}, @${matches[activeIndex]} selected (${activeIndex + 1} of ${matches.length})`;
  };

  const updateMentions = () => {
    const caret = textarea.selectionStart ?? textarea.value.length;
    const prefix = textarea.value.slice(0, caret);
    const m = ACTIVE_MENTION_RE.exec(prefix);
    if (!m) {
      closeMentions();
      return;
    }
    loadParticipants();
    const query = m[1].toLowerCase();
    const start = caret - m[1].length - 1; // index of '@'
    const span = { start, end: caret };
    matches = participants
      .filter((p) => p.toLowerCase().startsWith(query))
      .slice(0, MAX_SUGGESTIONS);
    activeIndex = 0;
    if (!matches.length) {
      closeMentions();
      mentionSpan = span;
      return;
    }
    mentionSpan = span;
    renderMentionMenu();
  };

  const loadParticipants = () => {
    if (participantsLoaded || participantsLoading) return;
    participantsLoading = true;
    void fetchParticipants(o.roomId, o.get).then((listOut) => {
      participantsLoading = false;
      participantsLoaded = true;
      participants = listOut;
      if (mentionSpan) updateMentions();
    }).catch(() => {
      participantsLoading = false;
      participantsLoaded = true;
      participants = [];
    });
  };

  const submit = () => {
    if (sent.seq || !textarea.value.trim()) return;
    measure();
    if (over) return;
    closeMentions();
    const seq = act(o.conn, o.state, { kind: "team_comment", text: textarea.value });
    if (!seq) return;
    sent = { seq, text: textarea.value };
    notice.textContent = "";
    syncSend();
  };

  textarea.oninput = () => {
    measure();
    updateMentions();
  };

  textarea.onkeydown = (e) => {
    if (!mentionList.hidden && matches.length > 0) {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        activeIndex = (activeIndex + 1) % matches.length;
        renderMentionMenu();
        return;
      }
      if (e.key === "ArrowUp") {
        e.preventDefault();
        activeIndex = (activeIndex - 1 + matches.length) % matches.length;
        renderMentionMenu();
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        insertMention(matches[activeIndex]);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        closeMentions();
        return;
      }
    }
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      if (!sendBtn.disabled) submit();
    }
  };

  const updateSyncHeader = () => {
    const snap = o.snap();
    const sum = o.summary?.();
    if (snap?.dataClass && snap.dataClass !== "public") {
      syncLine.textContent = "Local only — private repository";
      syncLine.hidden = false;
      return;
    }
    const slack = sum?.status?.slackThread;
    if (slack) {
      syncLine.replaceChildren();
      if (slack.url) {
        syncLine.append("Synced with ", safeLink(slack.channel ? `#${slack.channel}` : "Slack thread", slack.url));
      } else {
        syncLine.textContent = slack.channel ? `Synced with #${slack.channel}` : "Synced with Slack thread";
      }
      syncLine.hidden = false;
      return;
    }
    syncLine.textContent = "";
    syncLine.hidden = true;
  };

  const refresh = () => {
    absorbPresence();
    updateSyncHeader();
    composer.hidden = !canComment();
    if (composer.hidden) closeMentions();
    const promoteAllowed = canPromote();
    for (const entry of comments.values()) {
      const nextAuthor = resolveAuthor(entry.ev);
      if (nextAuthor.key !== entry.authorKey) {
        entry.authorWrap.replaceChildren(...nextAuthor.nodes);
        entry.authorKey = nextAuthor.key;
      }
      entry.promoteBtn.hidden = !promoteAllowed;
      entry.foot.hidden = !promoteAllowed;
    }
    syncSend();
  };

  return {
    el: root,
    apply(ev: RoomEvent): boolean {
      if (ev.type !== "message" || ev.payload?.kind !== "team_comment") return false;
      absorbPresence();
      const prevCount = comments.size;
      upsertEntry(buildEntry(ev));
      if (comments.size !== prevCount) o.onCountChange?.(comments.size);
      return true;
    },
    refresh,
    onAck(f: Frame) {
      if (!f.clientSeq || f.clientSeq !== sent.seq) return;
      if (!f.rejected && textarea.value === sent.text) {
        textarea.value = "";
        measure();
      }
      sent = { seq: 0, text: "" };
      syncSend();
    },
    setLive(on: boolean) {
      live = on;
      if (!on) sent = { seq: 0, text: "" };
      syncSend();
    },
    onOpen() {
      loadParticipants();
    },
    count() {
      return comments.size;
    },
    focusInput() {
      if (!composer.hidden) textarea.focus();
    },
  };
}
