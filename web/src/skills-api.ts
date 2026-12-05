// SPDX-License-Identifier: Apache-2.0

// Client types and fetch helpers for the broker's run-skill routes (/api/skills…, /api/rooms/{id}/skills).

import { api } from "./api";
import { LessonError } from "./lessons-api";

export interface SkillView {
  name: string; description: string; roles: string[]; state: "offered" | "refused" | "stopped";
  refusal?: string; overLimit?: string[]; stoppedBy?: string; stoppedAt?: string; stopReason?: string;
  source?: Record<string, string>; onDefaultBranch: boolean; skillMDSize: number; fileCount: number;
  files: { path: string; size: number }[]; offered: number; loaded: number; lastLoad: string | null; neverLoaded: boolean;
}
export interface SkillViewer { canStop: boolean; canResume: boolean }
export interface SkillsResponse { enabled: boolean; repository?: string; commit?: string; viewer?: SkillViewer; skills?: SkillView[] }
export interface SkillDetailResponse {
  enabled: boolean; repository: string; commit: string; viewer: SkillViewer; skill: SkillView; text: string;
  runs: { runID: string; roomID: string; role: string; commit: string; at: string }[];
  history: { action: string; actor: string; reason: string; at: string }[];
  links: { file?: string; history: string };
}
export interface RoomSkillRun {
  runID: string; role: string; commit: string; outcome: string; offered: string[];
  refused: Record<string, string>; loaded: string[]; stoppedAfterLoad: string[]; at: string;
}
export interface RoomSkillsResponse { enabled: boolean; repository?: string; viewer?: SkillViewer; stopped?: string[]; runs?: RoomSkillRun[] }

async function readError(r: Response): Promise<LessonError> {
  try {
    const b = (await r.json()) as { code?: unknown; message?: unknown };
    return new LessonError(typeof b.code === "string" ? b.code : `http_${r.status}`, r.status,
      typeof b.message === "string" && b.message ? b.message : `The request failed (${r.status}).`);
  } catch {
    return new LessonError(`http_${r.status}`, r.status, `The request failed (${r.status}).`);
  }
}

function skillPath(repo: string, name: string): string {
  const [owner, n] = repo.split("/");
  return `/api/skills/${encodeURIComponent(owner ?? "")}/${encodeURIComponent(n ?? "")}/${encodeURIComponent(name)}`;
}

export async function fetchSkills(repo: string, get: typeof fetch = fetch): Promise<SkillsResponse> {
  const r = await api(`/api/skills?${new URLSearchParams({ repo })}`, {}, get);
  if (!r.ok) throw await readError(r);
  return (await r.json()) as SkillsResponse;
}

export async function fetchSkill(repo: string, name: string, get: typeof fetch = fetch): Promise<SkillDetailResponse> {
  const r = await api(skillPath(repo, name), {}, get);
  if (!r.ok) throw await readError(r);
  return (await r.json()) as SkillDetailResponse;
}

export async function actOnSkill(repo: string, name: string, action: "stop" | "resume", reason: string, get: typeof fetch = fetch): Promise<void> {
  const r = await api(`${skillPath(repo, name)}/actions`, {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action, reason }),
  }, get);
  if (!r.ok) throw await readError(r);
}

export async function fetchRoomSkills(roomID: string, get: typeof fetch = fetch): Promise<RoomSkillsResponse> {
  const r = await api(`/api/rooms/${encodeURIComponent(roomID)}/skills`, {}, get);
  if (!r.ok) throw await readError(r);
  return (await r.json()) as RoomSkillsResponse;
}
