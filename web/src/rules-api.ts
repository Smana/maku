// SPDX-License-Identifier: Apache-2.0

// The rules a person teaches: each one is proposed as a line of the repository's AGENTS.md, in a pull
// request (POST /api/rules).

import { api } from "./api";

// RoomRules is whether the viewer may teach from a room, and on which repository.
export interface RoomRules { repository: string; canTeach: boolean }

// RuleAnswer is where the rule is now; message is the sentence to show, url its pull request.
export interface RuleAnswer { status: string; message: string; number?: number; url?: string }

export async function fetchRoomRules(roomID: string, get: typeof fetch = fetch): Promise<RoomRules> {
  const none = { repository: "", canTeach: false };
  try {
    const r = await api(`/api/rooms/${encodeURIComponent(roomID)}/rules`, {}, get);
    return r.ok ? (await r.json()) as RoomRules : none;
  } catch {
    return none; // no gesture rather than an error on a room that reads well without it
  }
}

export async function proposeRule(rule: { repository: string; text: string; roomID: string; seq: number }, get: typeof fetch = fetch): Promise<RuleAnswer> {
  const r = await api("/api/rules", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(rule) }, get);
  const body = await r.json().catch(() => ({})) as Partial<RuleAnswer>;
  if (!r.ok) throw new Error(body.message || `The request failed (${r.status}).`);
  return body as RuleAnswer;
}
