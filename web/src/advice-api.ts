// SPDX-License-Identifier: Apache-2.0

// The person's own recommendations: what a finished task asks them, and their tips.

import { api } from "./api";

export interface Tip {
  repository: string; entry: string; pain: string; line: string; startLine: string; insert: string; source: string;
  room?: string; state: "open" | "used" | "dismissed"; kept: boolean; new: boolean; atStart?: boolean; at: string;
}
export interface RoomAdvice { ask: boolean; why?: string; answer?: string; tip?: Tip }
export interface Advice { tips: Tip[]; ask: boolean; start: boolean }

export interface AdviceFixImpact {
  beforePain: number; beforeTotal: number; afterPain: number; afterTotal: number;
  helped: boolean; summary: string;
}
export interface AdviceFix {
  repository: string; fixId: string; pain: string; kind: "rule" | "issue";
  title: string; summary: string; source: string;
  state: "open" | "sent" | "merged" | "dismissed";
  taskCount?: number; url?: string; sentAt?: string; mergedAt?: string;
  impact?: AdviceFixImpact;
}
export interface AdviceFixesResponse { fixes: AdviceFix[] }
export interface AdviceFixSent { url: string; kind: string }

export interface ReadinessFinding { id: string; title: string; detail: string }
export interface ReadinessItem { repository: string; findings: ReadinessFinding[] }
export interface AdviceReadinessResponse { items: ReadinessItem[] }

export interface PublicSkillsSearch { label: string; url: string; stacks?: string[] }
export interface SkillImportCandidate {
  repo: string; commit: string; path: string; name: string; description: string;
  matchedOn: string; roles: string[]; draft?: { title: string; body: string };
}
export interface AdviceSkillCard {
  key: string; rule: string; suggestion: string; title?: string;
  evidence?: unknown[]; draft?: { title: string; body: string }; prompt?: string;
}
export interface AdviceSkillsRepo {
  repository: string; cards: AdviceSkillCard[];
  imports?: SkillImportCandidate[]; publicSkills?: PublicSkillsSearch;
}
export interface AdviceSkillsResponse {
  repositories: AdviceSkillsRepo[];
  publicSkills?: PublicSkillsSearch;
}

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

export const fetchAdviceFixes = async (get: typeof fetch) => read<AdviceFixesResponse>(await api("/api/advice/fixes", {}, get));
export async function actOnAdviceFix(
  fix: Pick<AdviceFix, "repository" | "fixId">,
  act: "send" | "dismiss",
  get: typeof fetch,
): Promise<AdviceFixSent | undefined> {
  const r = await api("/api/advice/fixes", send("POST", { repository: fix.repository, fixId: fix.fixId, act }), get);
  if (!r.ok) throw new Error(`Recommendations are unavailable (${r.status}).`);
  if (r.status === 204) return undefined;
  return (await r.json().catch(() => undefined)) as AdviceFixSent | undefined;
}
export const fetchAdviceReadiness = async (get: typeof fetch) => read<AdviceReadinessResponse>(await api("/api/advice/readiness", {}, get));
export const dismissAdviceReadiness = async (repository: string, get: typeof fetch) =>
  done(await api("/api/advice/readiness/dismiss", send("POST", { repository }), get));
export const fetchAdviceSkills = async (get: typeof fetch) => read<AdviceSkillsResponse>(await api("/api/advice/skills", {}, get));
