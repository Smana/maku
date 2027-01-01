// SPDX-License-Identifier: Apache-2.0

// The install's unsafe settings (GET /api/install, v4 D18), capabilities, and bounded environment
// metadata (v4 D3): a persistent banner above the rooms list and every section page while the broker
// lists any unsafe code. The codes are bounded; an unknown one is ignored. A failed read shows
// nothing: the page works without it, and its own reads sign in again.

import { plural } from "./format";

export interface InstallCapabilities {
  projects?: boolean; // the Projects view: /projects and the project a room names
  routines?: boolean;
  policies?: boolean;
  approvalMemory?: boolean;
  skills?: boolean;
  recommendations?: boolean;
  workflows?: boolean; // the Workflows page, /workflows
}

export interface InstallBrokerEnv {
  version?: string;
  namespace?: string;
  authMode?: string;
}

export interface InstallFactoryEnv {
  reachable: boolean;
  version?: string;
  name?: string;
  namespace?: string;
  defaultHarness?: string;
  policyStage?: string;
  hardening?: string;
  routinesUIWrite?: boolean;
  demo?: boolean;
  projectsLabel?: string; // the GitHub label that makes an issue a project; absent from an older factory
}

export interface InstallInfo {
  unsafe?: string[];
  version?: string;
  environment?: {
    broker?: InstallBrokerEnv;
    factory?: InstallFactoryEnv;
  };
  capabilities?: InstallCapabilities;
}

const CAPS_STORAGE_PREFIX = "maku:install-caps:";
const CAPS_TTL_MS = 5 * 60_000;

const installCache = new WeakMap<typeof fetch, Promise<InstallInfo | null>>();

function capsStorageKey(): string | null {
  try {
    if (typeof sessionStorage === "undefined" || typeof location === "undefined") return null;
    return `${CAPS_STORAGE_PREFIX}${location.origin}`;
  } catch {
    return null;
  }
}

function writeCachedCapabilities(caps: InstallCapabilities): void {
  const key = capsStorageKey();
  if (!key) return;
  try {
    sessionStorage.setItem(key, JSON.stringify({ ts: Date.now(), capabilities: caps }));
  } catch {
    // Storage disabled or full; in-memory cache still holds for this document.
  }
}

// cachedCapabilities returns the recently cached InstallCapabilities from sessionStorage when
// using the real browser fetch, so primary navigation renders optional links on first paint
// without leaking state across mock-fetch unit tests.
export function cachedCapabilities(get: typeof fetch = fetch): InstallCapabilities | null {
  if (get !== fetch) return null;
  const key = capsStorageKey();
  if (!key) return null;
  try {
    const raw = sessionStorage.getItem(key);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as { ts?: unknown; capabilities?: unknown };
    if (typeof parsed.ts !== "number" || Date.now() - parsed.ts >= CAPS_TTL_MS) return null;
    if (!parsed.capabilities || typeof parsed.capabilities !== "object") return null;
    return parsed.capabilities as InstallCapabilities;
  } catch {
    return null;
  }
}

async function loadInstall(get: typeof fetch): Promise<InstallInfo | null> {
  try {
    const r = await get("/api/install", { credentials: "same-origin" });
    if (!r.ok) return null;
    const body = (await r.json()) as unknown;
    if (!body || typeof body !== "object") return null;
    const info = body as InstallInfo;
    if (get === fetch && info.capabilities && typeof info.capabilities === "object") {
      writeCachedCapabilities(info.capabilities);
    }
    return info;
  } catch {
    return null;
  }
}

// fetchInstall reads GET /api/install, caching a resolved InstallInfo for the document lifetime
// (keyed per fetch function so unit tests stay isolated) and coalescing concurrent in-flight calls.
export function fetchInstall(get: typeof fetch = fetch): Promise<InstallInfo | null> {
  const existing = installCache.get(get);
  if (existing) return existing;
  const tracked = loadInstall(get).then((info) => {
    if (!info && installCache.get(get) === tracked) installCache.delete(get);
    return info;
  });
  installCache.set(get, tracked);
  return tracked;
}

const SAYS: Record<string, string> = {
  unsafe_allow_runc: "Runs are not sandboxed: sandbox.unsafeAllowRunc is set.",
  network_policy_none: "Nothing confines a run's network: network policies are off.",
  shared_git_token: "Every role shares one write token: runController.gitSecret names a laptop PAT.",
  model_key_in_sandbox: "The model provider's key sits in every run's sandbox: runController.model.mode is secret.",
  private_code_unacknowledged: "A private repository is served without spec.privateCode.acknowledged: true. " +
    "That field states the code is sent to the configured models, which are usually SaaS. " +
    "Set it on the Repository: the next release refuses private code without it.",
  db_single_replica: "The rooms database runs as a single bundled replica (Tier-1 Pilot): " +
    "restarts or node drains briefly interrupt rooms until the pod returns.",
  chat_unsigned_deputy: "Chat push approvals run over an unsigned transport (allowUnsignedDecisions is set): " +
    "a compromised chat adapter could forge forge.push decisions. Switch to Events API mode or approve pushes in the Room UI.",
  db_backups_off: "Scheduled backups are off for the bundled rooms database: " +
    "enable postgres.backup or take CSI VolumeSnapshots.",
  substrate_s3_shared_snapshot_role: "Substrate S3/RustFS snapshots use the worker's shared role (atelet) for snapshot uploads: " +
    "every sandbox snapshot shares one bucket credential until upstream envelope-encryption lands.",
};

// DEMOS_ONLY are the codes that weaken a run's isolation: the banner then says the install is for
// demos only. Private code is a choice to acknowledge, not an isolation setting.
const DEMOS_ONLY = new Set(["unsafe_allow_runc", "network_policy_none", "shared_git_token", "model_key_in_sandbox"]);

// renderInstallBanner is one line that opens on each warning, or null when no code is known. It is a
// status, not an alert: it says the same thing on every page.
export function renderInstallBanner(unsafe: string[]): HTMLElement | null {
  const codes = [...new Set(unsafe)].filter((c) => SAYS[c] !== undefined);
  if (codes.length === 0) return null;
  const b = document.createElement("div");
  b.className = "banner banner-install";
  b.setAttribute("role", "status");
  const fold = document.createElement("details");
  const line = document.createElement("summary");
  line.textContent = plural(codes.length, "install warning") + (codes.some((c) => DEMOS_ONLY.has(c)) ? ": use this install for demos only" : "");
  const list = document.createElement("ul");
  for (const c of codes) {
    const li = document.createElement("li");
    li.textContent = SAYS[c];
    list.append(li);
  }
  fold.append(line, list);
  b.append(fold);
  return b;
}

// mountInstallBanner reads GET /api/install and puts the banner before el, outside the part of the
// page each view redraws.
export async function mountInstallBanner(el: HTMLElement, get: typeof fetch = fetch): Promise<void> {
  const body = await fetchInstall(get);
  if (!body || !Array.isArray(body.unsafe)) return;
  const b = renderInstallBanner(body.unsafe.filter((c): c is string => typeof c === "string"));
  if (b) el.before(b);
}
