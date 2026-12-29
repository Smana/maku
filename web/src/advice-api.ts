// SPDX-License-Identifier: Apache-2.0

// The person's own recommendations: what a finished task asks them, and their tips.

import { api } from "./api";

export interface Tip {
  repository: string; entry: string; pain: string; line: string; startLine: string; insert: string; source: string;
  room?: string; state: "open" | "used" | "dismissed"; kept: boolean; new: boolean; atStart?: boolean; at: string;
}
export interface RoomAdvice { ask: boolean; why?: string; answer?: string; tip?: Tip }
// Repeated is a problem of the person's own that repeats on a repository.
export interface Repeated { repository: string; entry: string; pain: string; count: number; new: boolean }
export interface Advice { tips: Tip[]; repeated: Repeated[]; ask: boolean; start: boolean }

// What several tasks did, by pain.
export const painWords: Record<string, string> = {
  off_course: "went off course", not_done: "came back not really done", hard_to_review: "were hard to review", stopped: "stopped before they were done",
};

const send = (method: string, body: unknown): RequestInit =>
  ({ method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

async function read<T>(r: Response): Promise<T> {
  if (!r.ok) throw new Error(`Recommendations are unavailable (${r.status}).`);
  return r.json() as Promise<T>;
}
async function done(r: Response): Promise<void> {
  if (!r.ok) throw new Error(`Recommendations are unavailable (${r.status}).`);
}

export const keptLine = (t: Tip) => `It will be in your next request on ${t.repository}.`;
export const failed = "That was not saved. Try again.";
export const hiddenLine = "Hidden from everyone on this repository for 90 days.";
// tipsChanged tells the bell a tip came or went on this page.
export const tipsChanged = "maku:tips";

const roomPath = (id: string) => `/api/rooms/${encodeURIComponent(id)}/advice`;
export const fetchRoomAdvice = async (id: string, get: typeof fetch) => read<RoomAdvice>(await api(roomPath(id), {}, get));
export const answerRoom = async (id: string, answer: string, get: typeof fetch) => read<RoomAdvice>(await api(roomPath(id), send("POST", { answer }), get));
// The header's bell and the phone menu's ask at the same time: they share one request.
const asking = new WeakMap<typeof fetch, Promise<Advice>>();
export function fetchAdvice(get: typeof fetch): Promise<Advice> {
  const now = asking.get(get) ?? api("/api/advice", {}, get).then(read<Advice>).finally(() => asking.delete(get));
  asking.set(get, now);
  return now;
}
export const actOnTip = async (t: { repository: string; entry: string; room?: string }, act: "shown" | "kept" | "used" | "dismissed", get: typeof fetch) =>
  done(await api("/api/advice/tips", send("POST", { repository: t.repository, entry: t.entry, act, ...(t.room ? { room: t.room } : {}) }), get));
export const markTipsSeen = async (get: typeof fetch) => done(await api("/api/advice/seen", { method: "POST" }, get));
export const setSwitches = async (v: { ask: boolean; start: boolean }, get: typeof fetch) => done(await api("/api/advice/switches", send("PUT", v), get));

// What Maku suggests for a whole repository (its Suggestions tab).
export interface Fix {
  fixId: string; pain: string; kind: "rule" | "issue"; title: string; text: string; source: string; state: "open" | "sent" | "merged";
  taskCount?: number; canDismiss?: boolean; url?: string; sentAt?: string; mergedAt?: string; outcome?: string;
}
export interface SetupCheck { id: string; title: string; detail: string; source: string }

// Refused carries the broker's own sentence, for the person who pressed.
export class Refused extends Error {}

const of = (repository: string) => new URLSearchParams({ repository });
export const fetchFixes = async (repository: string, get: typeof fetch) =>
  (await read<{ fixes: Fix[] }>(await api(`/api/advice/fixes?${of(repository)}`, {}, get))).fixes;
export async function actOnFix(repository: string, fixId: string, act: "send" | "dismiss", get: typeof fetch): Promise<{ status: "sent" | "already"; kind: Fix["kind"]; url?: string } | undefined> {
  const r = await api("/api/advice/fixes", send("POST", { repository, fixId, act }), get);
  if (r.status === 204) return undefined;
  if (r.ok) return r.json();
  const said = (await r.text()).trim();
  throw r.status < 500 && said.endsWith(".") ? new Refused(said) : new Error(said);
}
export const fetchSetupChecks = async (repository: string, get: typeof fetch) =>
  (await read<{ findings: SetupCheck[] }>(await api(`/api/advice/readiness?${of(repository)}`, {}, get))).findings;
export const dismissSetupChecks = async (repository: string, get: typeof fetch) =>
  done(await api("/api/advice/readiness/dismiss", send("POST", { repository }), get));
