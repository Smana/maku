// SPDX-License-Identifier: Apache-2.0

// How far a policy is from going live, for the index and for a repository's page: which policy is
// closest, what it needs next, and whether anything was counted yet. A report in, words out.

import { blockerActions } from "./settings-api";
import type { StateTone } from "./badges";
import type { ClassReport, Report } from "./settings";

export const isOff = (c: ClassReport): boolean => c.mode === "off" || c.mode === "disabled";

// livePolicies names the policies the repository's report says are live now.
export const livePolicies = (r: Report): ReadonlySet<string> => new Set(r.classes.filter((c) => c.mode === "live").map((c) => c.class));

// refusedBinding is why the repository's binding of cls is refused, undefined when it is accepted.
export function refusedBinding(r: Report, cls: string): string | undefined {
  const b = r.bindings?.find((x) => x.name === cls);
  const st = r.repositoryStatus?.status.classes?.find((x) => x.name === cls);
  if (b?.accepted === false || st?.accepted === false) return st?.message || b?.reason || st?.reason || "no reason given";
  return undefined;
}

// nothingCounted is a policy whose evidence was read and holds no decision at all.
export function nothingCounted(c: ClassReport): boolean {
  const e = c.evidence;
  if (!e || c.mode === "live") return false;
  const s = e.shadow;
  return [e.clean, e.bad, e.immature, e.pending, s.mergedUnchanged, s.changed, s.reverted, s.reported, s.closed, s.unknownVersion, s.autoMerged, e.unread?.length]
    .every((n) => !n);
}

// What no number of agreed decisions lifts: somebody changes the policy first.
const STUCK = ["Unchecked", "live_refused"];

// distance orders policies by how close they are to going live: eligible, then those that decisions
// alone can take there, those with something counted first, then by the decisions still to agree.
function distance(r: Report, c: ClassReport): number[] | undefined {
  const e = c.evidence;
  if (c.mode !== "shadow" || !e || refusedBinding(r, c.class)) return undefined;
  const blockers = e.blockers ?? [];
  return [e.eligible ? 0 : 1, blockers.some((b) => STUCK.includes(b)) || c.unproposed === "unchecked" ? 1 : 0, nothingCounted(c) ? 1 : 0,
    Math.max(0, e.minimum - e.clean), blockers.length, -e.clean];
}

function compare(a: number[] | undefined, b: number[] | undefined): number {
  if (!a || !b) return Number(!a) - Number(!b);
  const i = a.findIndex((n, j) => n !== b[j]);
  return i < 0 ? 0 : a[i] - b[i];
}

const byName = (a: string, b: string) => a.localeCompare(b, "en");

// closestFirst is the report's policies, the closest to going live first, then the live ones, those
// it cannot say for (unread, refused), and those switched off. Ties go by name.
export function closestFirst(r: Report): ClassReport[] {
  const rank = (c: ClassReport) => distance(r, c) ? 0 : c.mode === "live" ? 1 : isOff(c) ? 3 : 2;
  return [...r.classes].sort((a, b) => rank(a) - rank(b) || compare(distance(r, a), distance(r, b)) || byName(a.class, b.class));
}

// closest is the policy nearest to going live, undefined when none is on its way.
export function closest(r: Report): ClassReport | undefined {
  const first = closestFirst(r)[0];
  return first && distance(r, first) ? first : undefined;
}

// compareRepositories puts the repository whose policy is closest to going live first; one with
// none on its way comes after, and ties go by name.
export function compareRepositories(a: Report, b: Report): number {
  const at = (r: Report) => { const c = closest(r); return c && distance(r, c); };
  return compare(at(a), at(b)) || byName(a.repository, b.repository);
}

export interface NextStep { text: string; tone?: StateTone }
const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

// nextStep is the one thing that moves a policy on, or says that nothing does. A caller that knows of an
// approved exception passes its own eligible.
export function nextStep(r: Report, c: ClassReport, eligible = c.evidence?.eligible === true): NextStep {
  if (refusedBinding(r, c.class)) return { text: "Binding refused: fix the field it names", tone: "warn" };
  if (isOff(c)) return { text: "Off: decides nothing", tone: "muted" };
  if (c.mode === "live") return { text: "Live: nothing to do", tone: "muted" };
  const e = c.evidence;
  const open = r.repositoryStatus?.status.promotions?.find((p) => p.class === c.class && p.state === "open");
  if (open) return { text: open.pullRequest ? `Merge pull request #${open.pullRequest} unchanged` : "Its promotion pull request is on its way" };
  if (!e) return { text: "Reading its evidence\u2026", tone: "muted" };
  if (c.reason === "relaxed" && !eligible) return { text: "Demoted: an edit relaxed it", tone: "warn" };
  if (eligible) return { text: "Eligible: promote it to live", tone: "ok" };
  const steps = blockerActions(e);
  if (!steps.length) return { text: "Not eligible: no reason given", tone: "warn" };
  return { text: sentence(steps[0]) + (steps.length > 1 ? `, and ${steps.length - 1} more` : "") };
}

// stepNode is a next step in words; its tone only repeats what they say.
export function stepNode(s: NextStep): HTMLElement {
  const words = document.createElement("span");
  words.className = "step-words";
  words.textContent = s.text;
  if (s.tone) words.dataset.tone = s.tone;
  return words;
}
