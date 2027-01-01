// SPDX-License-Identifier: Apache-2.0

// The offline preview: Repositories, Approval memory, and System pages as main.ts routes them, fed
// canned answers instead of the broker. `npm run preview`, then open /preview/settings.html with
// ?path= set to one of: /system, /policies (nine repositories, ?status= to filter),
// /policies/Smana/maku (bound, repository authority: the file holds the bindings; ?tab=skills for run skills),
// /policies/Smana/cloud-native-ref (bound, central authority, out of sync with its
// file, every evidence state), /policies/Smana/legacy (not migrated),
// /policies/policies/docs (a policy's page),
// /policies/approval-memory. Legacy /settings* paths redirect as in production. ?theme=dark for the dark palette, ?q= to filter a list.

import { mountApprovalMemory } from "../src/approval-memory";
import { canonicalPath, mountSettings, settingsFrame } from "../src/settings";
import { applyTheme, initTheme } from "../src/theme";
import { backtestFixture, cnrPage, legacyPage, makuPage, policies, recentByRepository, smallPages } from "./settings-fixtures";

const params = new URLSearchParams(location.search);
const rawPath = params.get("path") ?? "/policies";
const path = canonicalPath(rawPath) ?? rawPath;
// Longest prefix first: "/api/policy/repositories" is a prefix of every repository's route.
const answers: Record<string, unknown> = {
  ...Object.fromEntries(Object.entries(recentByRepository).map(([r, recent]) => [`/api/policy/repositories/${r}/decisions`, recent])),
  "/api/policy/repositories/Smana/cloud-native-ref/backtest": backtestFixture,
  "/api/policy/repositories/Smana/maku/backtest": { ...backtestFixture, repository: "Smana/maku" },
  "/api/policy/repositories/Smana/maku": makuPage,
  "/api/policy/repositories/Smana/cloud-native-ref": cnrPage,
  "/api/policy/repositories/Smana/legacy": legacyPage,
  ...Object.fromEntries(Object.entries(smallPages).map(([r, p]) => [`/api/policy/repositories/${r}`, p])),
  "/api/policy/repositories": { repositories: ["Smana/maku", "Smana/cloud-native-ref", "Smana/legacy", ...Object.keys(smallPages)] },
  ...Object.fromEntries(policies.map((p) => [`/api/policy/policies/${p.name}`, p])),
  "/api/policy/policies": { policies },
  "/api/approval-memory": { grants: [] },
  "/api/install": {
    unsafe: [],
    version: "v0.59.0-rc.2",
    environment: {
      broker: { version: "v0.59.0-rc.2", namespace: "agent-system", authMode: "oidc" },
      factory: { reachable: true, version: "v0.59.0-rc.2", name: "preview", namespace: "agent-system", defaultHarness: "opencode", policyStage: "manage", hardening: "enforce", routinesUIWrite: true },
    },
    capabilities: { routines: true, policies: true, approvalMemory: true, skills: true, workflows: true },
  },
};
const get = (async (url: string) => {
  const key = Object.keys(answers).sort((a, b) => b.length - a.length).find((k) => url.startsWith(k));
  return key ? new Response(JSON.stringify(answers[key])) : new Response(JSON.stringify({ error: "not_found" }), { status: 404 });
}) as unknown as typeof fetch;

const theme = initTheme();
const t = params.get("theme");
if (t === "light" || t === "dark") applyTheme(t);
const app = document.getElementById("app")!;
if (path === "/policies/approval-memory") mountApprovalMemory(settingsFrame(app, "Approval memory", "/policies/approval-memory", theme, get), get);
else void mountSettings(app, path, get, theme);
