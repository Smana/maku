// SPDX-License-Identifier: Apache-2.0

// The install's unsafe settings (GET /api/install, v4 D18), capabilities, and bounded environment
// metadata (v4 D3): a persistent banner above the rooms list and every section page while the broker
// lists any unsafe code. The codes are bounded; an unknown one is ignored. A failed read shows
// nothing: the page works without it, and its own reads sign in again.

export interface InstallCapabilities {
  routines?: boolean;
  policies?: boolean;
  approvalMemory?: boolean;
  learning?: boolean;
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

const inFlightInstall = new WeakMap<typeof fetch, Promise<InstallInfo | null>>();

// fetchInstall reads GET /api/install, coalescing concurrent in-flight calls that share the same
// fetch function so the install banner, primary nav, and section tabs issue one probe per page load.
export function fetchInstall(get: typeof fetch = fetch): Promise<InstallInfo | null> {
  const existing = inFlightInstall.get(get);
  if (existing) return existing;
  const pending = (async (): Promise<InstallInfo | null> => {
    try {
      const r = await get("/api/install", { credentials: "same-origin" });
      if (!r.ok) return null;
      const body = (await r.json()) as unknown;
      return body && typeof body === "object" ? (body as InstallInfo) : null;
    } catch {
      return null;
    }
  })();
  const tracked = pending.finally(() => {
    if (inFlightInstall.get(get) === tracked) inFlightInstall.delete(get);
  });
  inFlightInstall.set(get, tracked);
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
};

// DEMOS_ONLY are the codes that weaken a run's isolation: the banner then says the install is for
// demos only. Private code is a choice to acknowledge, not an isolation setting.
const DEMOS_ONLY = new Set(["unsafe_allow_runc", "network_policy_none", "shared_git_token", "model_key_in_sandbox"]);

// renderInstallBanner is the banner for these codes, or null when none is known.
export function renderInstallBanner(unsafe: string[]): HTMLElement | null {
  const codes = [...new Set(unsafe)].filter((c) => SAYS[c] !== undefined);
  if (codes.length === 0) return null;
  const lines = codes.map((c) => SAYS[c] ?? "");
  if (codes.some((c) => DEMOS_ONLY.has(c))) lines.push("Use this install for demos only.");
  const b = document.createElement("div");
  b.className = "banner banner-install";
  b.setAttribute("role", "alert");
  b.textContent = lines.join(" ");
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
