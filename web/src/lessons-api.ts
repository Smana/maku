// SPDX-License-Identifier: Apache-2.0

// Client types and fetch helpers for the broker's human lesson routes
// (/api/lessons, /api/lessons/{owner}/{name}/{number}/actions, /api/rooms/{id}/lessons).

import { api } from "./api";
import { uniqueRepositories } from "./repository";

export interface LessonViewer {
  canTeach: boolean;
  canStop: boolean;
  canResume: boolean;
  canEdit?: boolean;
  canCodify?: boolean;
}

export interface LessonVote {
  actor: string;
  roomID: string;
  at: string;
}

export interface Lesson {
  id: string;
  number: number;
  version: number;
  state: string;
  text: string;
  class: string;
  paths: string[];
  taughtBy: string;
  source: string;
  recallCount: number;
  lastRecalledAt: string | null;
  notRelevantCount: number;
  votes?: LessonVote[];
  attention?: string;
  readyToCodify?: boolean;
  codifyPR?: number | null;
  createdAt: string;
  updatedAt: string;
}

export interface LessonsResponse {
  enabled: boolean;
  repository?: string;
  viewer?: LessonViewer;
  lessons?: Lesson[];
  omittedLastRun?: number;
}

export interface RoomLessonRun {
  runID: string;
  role: string;
  outcome: string;
  omitted?: number;
  lessons: Lesson[];
  at: string;
}

export interface RoomLessonsResponse {
  enabled: boolean;
  repository?: string;
  viewer?: LessonViewer;
  runs?: RoomLessonRun[];
}

export interface TeachLessonPayload {
  repository: string;
  text: string;
  class?: string;
  paths?: string[];
  dataClass?: string;
  roomID?: string;
  seq?: number;
}

export interface EditLessonPayload {
  version: number;
  text?: string;
  class?: string;
  paths?: string[];
}

export interface LessonActionPayload {
  action: "stop" | "resume" | "not_relevant" | "codify";
  roomID?: string;
  runID?: string;
}

export interface CodifyPullRequest {
  number: number;
  url: string;
  created: boolean;
}

export interface CodifyLessonResult {
  lesson: Lesson;
  pullRequest: CodifyPullRequest;
}

export class LessonError extends Error {
  constructor(
    public readonly code: string,
    public readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

async function readLessonError(r: Response): Promise<LessonError> {
  try {
    const body = (await r.json()) as { code?: unknown; message?: unknown };
    const code = typeof body.code === "string" ? body.code : `http_${r.status}`;
    const msg = typeof body.message === "string" && body.message ? body.message : `The request failed (${r.status}).`;
    return new LessonError(code, r.status, msg);
  } catch {
    return new LessonError(`http_${r.status}`, r.status, `The request failed (${r.status}).`);
  }
}

// The broker stores a lesson defused, so that an agent's brief never holds live markup: sanitize.go's defuse
// writes "<" before a tag as "&lt;", "![" as "!\[" and "]:" as "]\:". The page shows a lesson as text, never as
// markup, so it shows what was typed. An edit saves that, and the broker defuses it again.
function asTyped<T extends { text?: string }>(l: T): T {
  if (!l?.text) return l;
  return { ...l, text: l.text.replace(/&lt;(?=[A-Za-z/!?])/g, "<").replaceAll("!\\[", "![").replaceAll("]\\:", "]:") };
}

export async function fetchLessons(repo: string, state = "", get: typeof fetch = fetch): Promise<LessonsResponse> {
  const q = new URLSearchParams();
  if (repo) q.set("repo", repo);
  if (state && state !== "all") q.set("state", state);
  const qs = q.toString();
  const r = await api(`/api/lessons${qs ? `?${qs}` : ""}`, {}, get);
  if (!r.ok) throw await readLessonError(r);
  const body = (await r.json()) as LessonsResponse;
  return body.lessons ? { ...body, lessons: body.lessons.map(asTyped) } : body;
}

export async function teachLesson(payload: TeachLessonPayload, get: typeof fetch = fetch): Promise<Lesson> {
  const r = await api(
    "/api/lessons",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    },
    get,
  );
  if (!r.ok) throw await readLessonError(r);
  const body = (await r.json()) as { lesson: Lesson };
  return asTyped(body.lesson);
}

export async function editLesson(
  repo: string,
  number: number,
  payload: EditLessonPayload,
  get: typeof fetch = fetch,
): Promise<Lesson> {
  const [owner, name] = repo.split("/");
  const path = `/api/lessons/${encodeURIComponent(owner ?? "")}/${encodeURIComponent(name ?? "")}/${number}`;
  const r = await api(
    path,
    {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    },
    get,
  );
  if (!r.ok) throw await readLessonError(r);
  const body = (await r.json()) as { lesson: Lesson };
  return asTyped(body.lesson);
}

export async function actOnLesson(
  repo: string,
  number: number,
  payload: LessonActionPayload,
  get: typeof fetch = fetch,
): Promise<Lesson> {
  const [owner, name] = repo.split("/");
  const path = `/api/lessons/${encodeURIComponent(owner ?? "")}/${encodeURIComponent(name ?? "")}/${number}/actions`;
  const r = await api(
    path,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    },
    get,
  );
  if (!r.ok) throw await readLessonError(r);
  const body = (await r.json()) as { lesson: Lesson };
  return asTyped(body.lesson);
}

export async function codifyLesson(
  repo: string,
  number: number,
  get: typeof fetch = fetch,
): Promise<CodifyLessonResult> {
  const [owner, name] = repo.split("/");
  const path = `/api/lessons/${encodeURIComponent(owner ?? "")}/${encodeURIComponent(name ?? "")}/${number}/actions`;
  const r = await api(
    path,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action: "codify" }),
    },
    get,
  );
  if (!r.ok) throw await readLessonError(r);
  const body = (await r.json()) as CodifyLessonResult;
  return { ...body, lesson: asTyped(body.lesson) };
}

export async function fetchRoomLessons(roomID: string, get: typeof fetch = fetch): Promise<RoomLessonsResponse> {
  const r = await api(`/api/rooms/${encodeURIComponent(roomID)}/lessons`, {}, get);
  if (!r.ok) throw await readLessonError(r);
  const body = (await r.json()) as RoomLessonsResponse;
  return body.runs ? { ...body, runs: body.runs.map((run) => ({ ...run, lessons: (run.lessons ?? []).map(asTyped) })) } : body;
}

// fetchLessonRepositories is the Lessons and Skills tabs' repository picker: the repositories the
// planner serves (GET /api/handoffs/repositories), or, when that list is empty (a factory that did
// not answer), the distinct repositories of the viewer's rooms, from the Rooms page's GET /api/rooms.
export async function fetchLessonRepositories(get: typeof fetch = fetch): Promise<string[]> {
  const served = await repositoryList("/api/handoffs/repositories", get, (body) =>
    Array.isArray((body as { repositories?: unknown } | null)?.repositories) ? (body as { repositories: unknown[] }).repositories : []);
  if (served.length > 0) return served;
  return repositoryList("/api/rooms", get, (body) =>
    Array.isArray(body) ? body.map((row) => (row as { repository?: unknown } | null)?.repository) : []);
}

// repositoryList reads path and keeps the owner/name strings pick finds in its body, each once and
// in its canonical spelling (repository.ts); any failure is an empty list.
async function repositoryList(path: string, get: typeof fetch, pick: (body: unknown) => unknown[]): Promise<string[]> {
  try {
    const r = await api(path, {}, get);
    if (!r.ok) return [];
    return uniqueRepositories(pick(await r.json()).filter((x): x is string => typeof x === "string" && x.includes("/")));
  } catch {
    return [];
  }
}
