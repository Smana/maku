// SPDX-License-Identifier: Apache-2.0

// Client types and fetch helpers for the broker's run-skill routes (/api/skills…, /api/rooms/{id}/skills).

import { api, SignInRequired } from "./api";
import { BrokerError } from "./broker-error";

export interface SkillView {
  name: string; description: string; roles: string[]; state: "offered" | "refused" | "stopped";
  refusal?: string; overLimit?: string[]; stoppedBy?: string; stoppedAt?: string; stopReason?: string;
  source?: Record<string, string>; onDefaultBranch: boolean; skillMDSize: number; fileCount: number;
  files: { path: string; size: number }[]; offered: number; loaded: number; lastLoad: string | null; neverLoaded: boolean;
  // outcome is the broker's 30-day outcome line, counts only (D41), shown as served.
  outcome?: string;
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

async function readError(r: Response): Promise<BrokerError> {
  try {
    const b = (await r.json()) as { code?: unknown; message?: unknown };
    return new BrokerError(typeof b.code === "string" ? b.code : `http_${r.status}`, r.status,
      typeof b.message === "string" && b.message ? b.message : `The request failed (${r.status}).`);
  } catch {
    return new BrokerError(`http_${r.status}`, r.status, `The request failed (${r.status}).`);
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

// The Recommended section's shapes (GET /api/skills/recommendations). Every string is data.
export interface RecEvidence { id: string; label: string; href?: string }
export interface RecSource { repo: string; commit: string; path: string; name: string; description: string }
export interface RecCard {
  // suggestion is the card's title, what was learnt; detail its second line, the counts.
  key: string; rule: string; suggestion: string; detail?: string; why?: string; skill?: string;
  source?: RecSource; model: boolean; removal: boolean;
  at?: string; evidence: RecEvidence[];
  // ids is the server's Card.Evidence(), sent back verbatim on Dismiss.
  ids: string[];
  draft?: { title: string; body: string }; prompt?: string;
}
export interface RecsResponse {
  enabled: boolean; repository?: string; viewer?: { maintainer: boolean };
  findMore?: { configured: boolean; nextAt?: string | null }; cards?: RecCard[];
  // unavailable is set by the page, never the broker: the request failed, the list still renders.
  unavailable?: boolean;
}
export interface FindMoreResult { outcome: string; cards: RecCard[] }

// The broker encodes a draft as skillrec.Issue, with JSON tags (title, body); an older broker sent
// its untagged field names (Title, Body), so both spellings are still read.
function draftOf(d: unknown): RecCard["draft"] {
  if (!d || typeof d !== "object") return undefined;
  const o = d as Record<string, unknown>;
  const title = o.title ?? o.Title, body = o.body ?? o.Body;
  return typeof title === "string" && typeof body === "string" ? { title, body } : undefined;
}

function cardsOf(cards: unknown): RecCard[] {
  return Array.isArray(cards) ? (cards as RecCard[]).map((c) => ({ ...c, draft: draftOf(c.draft) })) : [];
}

// fetchRecommendations reads repo's Recommended section. It never fails the Skills tab: a server
// error or a network failure reads as unavailable, any other answer that is not OK as off.
export async function fetchRecommendations(repo: string, get: typeof fetch = fetch): Promise<RecsResponse> {
  let r: Response;
  try {
    r = await api(`/api/skills/recommendations?${new URLSearchParams({ repo })}`, {}, get);
  } catch (err) {
    if (err instanceof SignInRequired) throw err;
    return { enabled: false, unavailable: true };
  }
  if (r.status >= 500) return { enabled: false, unavailable: true };
  if (!r.ok) return { enabled: false };
  try {
    const data = (await r.json()) as RecsResponse;
    return { ...data, cards: cardsOf(data.cards) };
  } catch {
    return { enabled: false };
  }
}

function postJSON(path: string, payload: unknown, get: typeof fetch): Promise<Response> {
  return api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload) }, get);
}

// dismissRecommendation hides card from everyone on repo for 90 days; the card's ids are its record.
export async function dismissRecommendation(repo: string, card: RecCard, get: typeof fetch = fetch): Promise<void> {
  const r = await postJSON("/api/skills/recommendations/dismiss", { repo, key: card.key, evidence: card.ids }, get);
  if (!r.ok) throw await readError(r);
}

// What a Find more pass that added nothing says, by the outcome the broker answers with.
export const FIND_MORE_OUTCOMES: Record<string, string> = {
  empty: "Find more found nothing new.",
  timeout: "The model did not answer in time. The pass counts toward the hourly limit; retry after it.",
  invalid: "The model's answer could not be read, so nothing was added. The pass counts toward the hourly limit.",
  unavailable: "Find more could not read the repository's recent work. The pass counts toward the hourly limit.",
};

// findMore runs one model pass for repo (a maintainer's click, one per repository per hour).
export async function findMore(repo: string, get: typeof fetch = fetch): Promise<FindMoreResult> {
  const r = await postJSON("/api/skills/recommendations/find-more", { repo }, get);
  let body: { outcome?: unknown; code?: unknown; message?: unknown; cards?: unknown } = {};
  try { body = await r.json(); } catch { /* the status speaks */ }
  const outcome = typeof body.outcome === "string" ? body.outcome : "";
  if (!r.ok) {
    const message = typeof body.message === "string" && body.message ? body.message
      : FIND_MORE_OUTCOMES[outcome] ?? `The request failed (${r.status}).`;
    throw new BrokerError(typeof body.code === "string" ? body.code : outcome || `http_${r.status}`, r.status, message);
  }
  return { outcome, cards: cardsOf(body.cards) };
}
