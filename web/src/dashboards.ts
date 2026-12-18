// SPDX-License-Identifier: Apache-2.0

// Dashboard links (human.dashboards): templates the broker serves on GET /api/roomctl, filled
// here with the room's own ids. Each id is URL-encoded; a link whose placeholder has no value
// is hidden, and one that does not come out https is dropped.

import { api } from "./api";

export interface Dashboard { label: string; url: string }

// The room's values a template may name: the room, its current or last run, its task, and its
// lifetime in epoch milliseconds: created, and ended (or "now" while the room runs).
export interface DashboardIds { room: string; run?: string; task?: string; created?: string; ended?: string }

const placeholder = /\{(room|run|task|created|ended)\}/g;

// fill puts each placeholder's value in, encoded; undefined when one has none.
function fill(tmpl: string, value: (k: keyof DashboardIds) => string | undefined): string | undefined {
  let missing = false;
  const url = tmpl.replace(placeholder, (_, k: keyof DashboardIds) => {
    const v = value(k);
    if (!v) missing = true;
    return encodeURIComponent(v ?? "");
  });
  return missing ? undefined : url;
}

// A filled link must stay https, on the template's own host (as filled with sample values),
// with no username or password: no id can choose where it goes.
export function expandDashboards(templates: Dashboard[] | undefined, ids: DashboardIds): Dashboard[] {
  const out: Dashboard[] = [];
  for (const t of templates ?? []) {
    const url = fill(t.url, (k) => ids[k]);
    if (url === undefined) continue;
    try {
      const u = new URL(url);
      const host = new URL(fill(t.url, () => "x")!).host;
      if (u.protocol === "https:" && u.host === host && !u.username && !u.password) out.push({ label: t.label, url });
    } catch { /* not a URL: dropped */ }
  }
  return out;
}

export interface RoomctlSetup {
  dashboards: Dashboard[];
  roomActs: string[];
  githubApprove: boolean;
}

const CLI_SETUP_STORAGE_PREFIX = "maku:cli-setup:";
const ROOMCTL_TTL_MS = 5 * 60_000;

const roomctlCache = new WeakMap<typeof fetch, Promise<RoomctlSetup>>();
const roomctlRevalidated = new WeakSet<typeof fetch>();

function roomctlStorageKey(): string | null {
  try {
    if (typeof sessionStorage === "undefined" || typeof location === "undefined") return null;
    return `${CLI_SETUP_STORAGE_PREFIX}${location.origin}`;
  } catch {
    return null;
  }
}

function parseRoomctlBody(body: { dashboards?: unknown; roomActs?: unknown; githubApprove?: unknown }): RoomctlSetup {
  const dashboards = Array.isArray(body.dashboards)
    ? body.dashboards.filter((d): d is Dashboard =>
      typeof d?.label === "string" && typeof d?.url === "string").map((d) => ({ label: d.label, url: d.url }))
    : [];
  const roomActs = Array.isArray(body.roomActs)
    ? body.roomActs.filter((a): a is string => typeof a === "string")
    : [];
  return { dashboards, roomActs, githubApprove: body.githubApprove === true };
}

function readCachedRoomctl(): RoomctlSetup | null {
  const key = roomctlStorageKey();
  if (!key) return null;
  try {
    const raw = sessionStorage.getItem(key);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as { ts?: unknown; data?: unknown };
    if (typeof parsed.ts !== "number" || Date.now() - parsed.ts >= ROOMCTL_TTL_MS) return null;
    if (!parsed.data || typeof parsed.data !== "object") return null;
    return parseRoomctlBody(parsed.data as { dashboards?: unknown; roomActs?: unknown });
  } catch {
    return null;
  }
}

function writeCachedRoomctl(data: RoomctlSetup): void {
  const key = roomctlStorageKey();
  if (!key) return;
  try {
    sessionStorage.setItem(key, JSON.stringify({ ts: Date.now(), data }));
  } catch { /* storage disabled or full */ }
}

async function loadRoomctl(get: typeof fetch): Promise<{ ok: boolean; setup: RoomctlSetup }> {
  try {
    const r = await api("/api/roomctl", {}, get);
    if (!r.ok) return { ok: false, setup: { dashboards: [], roomActs: [], githubApprove: false } };
    const body = (await r.json()) as { dashboards?: unknown; roomActs?: unknown; githubApprove?: unknown };
    const setup = parseRoomctlBody(body);
    if (get === fetch) writeCachedRoomctl(setup);
    return { ok: true, setup };
  } catch {
    return { ok: false, setup: { dashboards: [], roomActs: [], githubApprove: false } };
  }
}

// fetchRoomctl reads GET /api/roomctl once per document (keyed by fetch function) with
// stale-while-revalidate sessionStorage caching when using the browser's fetch.
export function fetchRoomctl(get: typeof fetch = fetch): Promise<RoomctlSetup> {
  const existing = roomctlCache.get(get);
  if (existing) return existing;
  if (get === fetch) {
    const cached = readCachedRoomctl();
    if (cached) {
      const p = Promise.resolve(cached);
      roomctlCache.set(get, p);
      if (!roomctlRevalidated.has(get)) {
        roomctlRevalidated.add(get);
        void loadRoomctl(get).then((res) => {
          if (res.ok) roomctlCache.set(get, Promise.resolve(res.setup));
        });
      }
      return p;
    }
  }
  const tracked = loadRoomctl(get).then((res) => {
    if (!res.ok && roomctlCache.get(get) === tracked) roomctlCache.delete(get);
    return res.setup;
  });
  roomctlCache.set(get, tracked);
  return tracked;
}

// fetchDashboards reads the templates once; none when the broker has none or cannot answer,
// since the links are a convenience the page works without.
export async function fetchDashboards(get: typeof fetch = fetch): Promise<Dashboard[]> {
  return (await fetchRoomctl(get)).dashboards;
}

// fetchRoomActs reads the enabled room acts (human.roomActs) once.
export async function fetchRoomActs(get: typeof fetch = fetch): Promise<string[]> {
  return (await fetchRoomctl(get)).roomActs;
}
