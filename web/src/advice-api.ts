// SPDX-License-Identifier: Apache-2.0

// The person's own recommendations: what a finished task asks them, and their tips.

import { api } from "./api";

export interface Tip {
  repository: string; entry: string; pain: string; line: string; startLine: string; insert: string; source: string;
  room?: string; state: "open" | "used" | "dismissed"; kept: boolean; new: boolean; atStart?: boolean; at: string;
}
export interface RoomAdvice { ask: boolean; why?: string; answer?: string; tip?: Tip }
export interface Advice { tips: Tip[]; ask: boolean; start: boolean }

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
// tipsChanged tells the bell a tip came or went on this page.
export const tipsChanged = "maku:tips";

const roomPath = (id: string) => `/api/rooms/${encodeURIComponent(id)}/advice`;
export const fetchRoomAdvice = async (id: string, get: typeof fetch) => read<RoomAdvice>(await api(roomPath(id), {}, get));
export const answerRoom = async (id: string, answer: string, get: typeof fetch) => read<RoomAdvice>(await api(roomPath(id), send("POST", { answer }), get));
export const fetchAdvice = async (get: typeof fetch) => read<Advice>(await api("/api/advice", {}, get));
export const actOnTip = async (t: Pick<Tip, "repository" | "entry" | "room">, act: "shown" | "kept" | "used" | "dismissed", get: typeof fetch) =>
  done(await api("/api/advice/tips", send("POST", { repository: t.repository, entry: t.entry, act, ...(t.room ? { room: t.room } : {}) }), get));
export const markTipsSeen = async (get: typeof fetch) => done(await api("/api/advice/seen", { method: "POST" }, get));
export const setSwitches = async (v: { ask: boolean; start: boolean }, get: typeof fetch) => done(await api("/api/advice/switches", send("PUT", v), get));
