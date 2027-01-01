// SPDX-License-Identifier: Apache-2.0

import type { RoomEvent } from "./conn";

// Where the page goes; an object so tests can replace it (jsdom does not navigate).
export const nav = { go: (url: string) => location.assign(url) };

export class SignInRequired extends Error {
  constructor() { super("Signed out."); }
}

// signedOut is the one line that says the session ended, while it has.
let signedOut: HTMLElement | undefined;

// signIn says the session ended and offers the way back in. The page stays as it is, with whatever the
// reader was writing: only the press navigates, through oauth2-proxy and back to the address the page
// has by then, its hash included.
export function signIn() {
  if (signedOut?.isConnected) return;
  const again = document.createElement("button");
  again.type = "button";
  again.className = "primary";
  again.dataset.act = "sign-in";
  again.textContent = "Sign in again";
  again.onclick = () => nav.go(`/oauth2/start?rd=${encodeURIComponent(location.pathname + location.search + location.hash)}`);
  signedOut = document.createElement("div");
  signedOut.className = "signed-out";
  signedOut.setAttribute("role", "alert");
  signedOut.append("Signed out. ", again);
  document.body.append(signedOut);
}

// api is fetch for the human API. A 401 means oauth2-proxy could not refresh the session: without a
// new sign-in every later call fails the same way. An answer that is not a 401 means the session is
// back, from another tab for instance, so the line goes.
export async function api(path: string, init: RequestInit = {}, get: typeof fetch = fetch): Promise<Response> {
  const r = await get(path, { credentials: "same-origin", ...init });
  if (r.status === 401) {
    signIn();
    throw new SignInRequired();
  }
  signedOut?.remove();
  return r;
}

// fetchEvents is one page of a room's log after seq `after`, oldest first.
export async function fetchEvents(id: string, after: number, limit: number, get: typeof fetch = fetch): Promise<RoomEvent[]> {
  const r = await api(`/api/rooms/${encodeURIComponent(id)}/events?after=${after}&limit=${limit}`, {}, get);
  if (!r.ok) throw new Error(`The room's log is unavailable: ${r.status}`);
  const body = (await r.json()) as { events?: RoomEvent[] };
  return body.events ?? [];
}

// fetchSteerDraft loads a short-lived MCP steer link draft (?steer=<id>) for this room and viewer.
export async function fetchSteerDraft(room: string, draft: string, get: typeof fetch = fetch): Promise<{ text: string } | "expired" | "missing"> {
  const r = await api(`/api/rooms/${encodeURIComponent(room)}/steer-drafts/${encodeURIComponent(draft)}`, {}, get);
  if (r.status === 410) return "expired";
  if (!r.ok) return "missing";
  const body = (await r.json()) as { text?: unknown };
  return typeof body.text === "string" ? { text: body.text } : "missing";
}

// markSteerDraftSent notifies the broker that a prefilled steer draft was sent from the browser.
export async function markSteerDraftSent(room: string, draft: string, get: typeof fetch = fetch): Promise<void> {
  await api(`/api/rooms/${encodeURIComponent(room)}/steer-drafts/${encodeURIComponent(draft)}`, { method: "DELETE" }, get);
}

// NeedItem is one item of the needs route's answer, as needs/v1 serves it (internal/summary's Need):
// the kind in the one order's vocabulary, what it asks and why, when its cause landed, and the one
// action with the label to show and where to do it. source is where the broker derived it from: it is
// for the broker's tests, never rendered. Every string is the broker's or an agent's, so the panel
// writes all of it as text.
export interface NeedItem {
  kind: string; // plan_confirmation | plan_review | approval | question | merge | review | failed_check | recovery | hold
  type?: string; // question | plan | review | blocked | failed
  act?: string; // answer | split | plan | retry
  id: string;
  room?: string;
  what: string;
  why?: string;
  url?: string;
  issue?: number;
  pr?: number;
  head?: string;
  deadline?: string;
  at?: string;
  author?: string;
  approve?: boolean;
  deeper?: { workflow: string; ceilingMicroUSD?: number };
  retryHeld?: boolean; // recovery: the factory refuses a plain retry (the task cap holds, F-4)
  waitsFor?: { issue: number; why: string; behind?: number }; // recovery: the issue the task waited for was dropped, or is missing; the tasks a drop takes along
  action?: { kind: string; label: string; url?: string };
  source?: { kind: string; seq?: number; reason?: string };
}

// NeedsPage is GET /api/needs' answer (needs/v1): the caller's needs across the rooms they may read,
// in the route's one order, with the cursor to ask from next and the rooms whose state could not be
// read — a list may be short, and it says so rather than looking quiet (CD21, CD28).
export interface NeedsPage {
  apiVersion: string;
  items: NeedItem[];
  cursor?: string;
  access?: string;
  unread?: string[];
}

const needsFailures: Record<number, string> = {
  // Review Focus 3: the route's one 400 is a `since` it would not read, and it names the format.
  400: "The needs list was refused: the cursor is not an RFC 3339 instant.",
  503: "The needs list is unavailable: your access cannot be verified, or the rooms could not be read. Retry.",
};

// fetchNeeds is one room's needs from the human API (GET /api/needs?room=<id>), or without a room the
// caller's needs in every room they may read, most pressing first: the same list the CLI
// and the tools read (CD21, CD28). since is the route's cursor: the items whose cause landed after it.
export async function fetchNeeds(room?: string, since?: string, get: typeof fetch = fetch): Promise<NeedsPage> {
  const q = new URLSearchParams(room ? { room } : {});
  if (since) q.set("since", since);
  const r = await api(`/api/needs${q.size ? `?${q}` : ""}`, {}, get);
  if (!r.ok) throw new Error(needsFailures[r.status] ?? `The needs list is unavailable: ${r.status}.`);
  const p = (await r.json()) as NeedsPage;
  // A broker that predates needs/v1, or one answering another route: an empty list would read as
  // "nothing needs you", which is the one thing this page must not say by mistake.
  if (p?.apiVersion !== "needs/v1") throw new Error("The needs list is in a format this page does not know. Reload the page.");
  return p;
}

// confirmCoordination posts one parent confirmation or child authorization for the room's family.
// The broker forwards it, with the viewer's own session, to the factory, which decides; a refusal's
// bounded code ("stale_plan", "repository_permission", …) is the error's message.
export async function confirmCoordination(room: string, c: unknown, get: typeof fetch = fetch): Promise<void> {
  return postCoordination(room, "confirmations", c, get);
}

// recoverCoordination performs the parent's one proposed recovery, {code, planVersion}, as
// confirmCoordination posts a confirmation: forwarded with the viewer's session, decided by the factory.
export async function recoverCoordination(room: string, r: { code: string; planVersion: number }, get: typeof fetch = fetch): Promise<void> {
  return postCoordination(room, "recovery", r, get);
}

async function postCoordination(room: string, route: string, c: unknown, get: typeof fetch): Promise<void> {
  const r = await api(`/api/coordinations/${encodeURIComponent(room)}/${route}`,
    { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(c) }, get);
  if (r.ok) return;
  let code = `HTTP ${r.status}`;
  try {
    const body = (await r.json()) as { error?: unknown };
    if (typeof body.error === "string" && /^[a-z][a-z_]{0,47}$/.test(body.error)) code = body.error;
  } catch { /* not JSON: the status says it */ }
  throw new Error(code);
}

// startGitHubApprove initiates the one-shot GitHub OAuth review flow for an exact commit head.
export async function startGitHubApprove(room: string, head: string, surface: "web" | "slack" = "web",
  get: typeof fetch = fetch): Promise<{ authorizeURL: string }> {
  const r = await api("/approve/github/start", {
    method: "POST",
    headers: { "Content-Type": "application/json", Accept: "application/json" },
    body: JSON.stringify({ room, head, surface }),
  }, get);
  if (r.ok) {
    const body = (await r.json()) as { authorizeURL?: unknown };
    if (typeof body.authorizeURL === "string" && body.authorizeURL) return { authorizeURL: body.authorizeURL };
    throw new Error("Unexpected response from the approve endpoint.");
  }
  let msg = `Approve failed (HTTP ${r.status}).`;
  try {
    const body = (await r.json()) as { message?: unknown; error?: unknown };
    if (typeof body.message === "string" && body.message) msg = body.message;
    else if (typeof body.error === "string" && body.error) msg = body.error;
  } catch { /* non-JSON refusal */ }
  throw new Error(msg);
}

// setSubscription sets ("follow" | "mute") or deletes (null) a room or project subscription via
// /api/subscriptions/{kind}/{id}.
export async function setSubscription(kind: "room" | "project", id: string, mode: "follow" | "mute" | null, get: typeof fetch = fetch): Promise<void> {
  const path = `/api/subscriptions/${kind}/${encodeURIComponent(id)}`;
  const init: RequestInit = mode
    ? { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ mode }) }
    : { method: "DELETE" };
  const r = await api(path, init, get);
  if (!r.ok) throw new Error(`Could not update follow status (${r.status}).`);
}

// fetchParticipants loads deduplicated lowercase GitHub logins associated with room id for the
// Team panel's @mention picker. Tolerates 404 or empty responses.
export async function fetchParticipants(id: string, get: typeof fetch = fetch): Promise<string[]> {
  const r = await api(`/api/rooms/${encodeURIComponent(id)}/participants`, {}, get);
  if (!r.ok) return [];
  try {
    const body = (await r.json()) as { participants?: unknown };
    return Array.isArray(body?.participants)
      ? body.participants.filter((x): x is string => typeof x === "string" && x.length > 0)
      : [];
  } catch {
    return [];
  }
}

// markMentionsRead marks the caller's unread @mentions in room id as read.
export async function markMentionsRead(id: string, get: typeof fetch = fetch): Promise<number> {
  const r = await api(`/api/rooms/${encodeURIComponent(id)}/mentions/read`, { method: "POST" }, get);
  if (!r.ok) return 0;
  try {
    const body = (await r.json()) as { read?: unknown };
    return typeof body?.read === "number" ? body.read : 0;
  } catch {
    return 0;
  }
}

export interface CapabilityAction {
  kind: "list" | "request" | "approve" | "reject" | "stop";
  requestID?: string;
  room?: string;
  run?: string;
  bindingID?: string;
  grantID?: string;
  version?: number;
  inputs?: Record<string, string>;
  expiresAt?: string;
  proof?: string;
}

export interface CapabilityActionItem {
  bindingID: string;
  operation: string;
  target: string;
  environment: string;
  approval: string;
  actionLabel: string;
  summary: string;
  audience: string;
  disabledReason?: string;
  preview?: CapabilityAction;
}

export interface CapabilityGrantView {
  grantID: string;
  bindingID: string;
  operation: string;
  target: string;
  environment: string;
  state: string;
  version: number;
  callsSpent: number;
  maxCalls: number;
  requestedBy?: string;
  audience: string;
  scopeDigest: string;
  inputDigest: string;
  expiresAt: string;
  canApprove?: boolean;
  canStop?: boolean;
  approvePreview?: CapabilityAction;
  rejectPreview?: CapabilityAction;
  latestStatus?: string;
  latestReason?: string;
  actionLabel?: string; // the check in words; absent from an older factory
}

export interface CapabilityReceipt {
  id: string;
  state: string;
  version: number;
  created: boolean;
}

export interface CapabilityView {
  actions: CapabilityActionItem[];
  grants: CapabilityGrantView[];
  receipt?: CapabilityReceipt;
  message?: string;
}

// A refused or failed capability call: message, the broker's reason code, or "HTTP <status>".
export class CapabilityError extends Error {
  constructor(message: string, readonly status: number) { super(message); }
}

// capability submits one same-origin human-web capability action for room id.
// Returns an empty view on 404 (broker or factory without capabilities configured).
export async function capability(
  room: string,
  action: CapabilityAction,
  opts: { signal?: AbortSignal; get?: typeof fetch } = {},
): Promise<CapabilityView> {
  const r = await api(`/api/rooms/${encodeURIComponent(room)}/capabilities`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(action),
    signal: opts.signal,
  }, opts.get ?? fetch);
  if (r.status === 404) return { actions: [], grants: [] };
  if (!r.ok) {
    let code = `HTTP ${r.status}`;
    try {
      const body = (await r.json()) as { error?: unknown };
      if (typeof body.error === "string" && body.error) code = body.error;
    } catch { /* non-JSON error */ }
    throw new CapabilityError(code, r.status);
  }
  const body = (await r.json()) as Partial<CapabilityView>;
  return {
    actions: Array.isArray(body?.actions) ? body.actions : [],
    grants: Array.isArray(body?.grants) ? body.grants : [],
    receipt: body?.receipt,
    message: typeof body?.message === "string" ? body.message : undefined,
  };
}
