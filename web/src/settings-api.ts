// SPDX-License-Identifier: Apache-2.0

// What the settings pages and their class cards share: the broker's calls, a refusal's words, and
// a class's evidence in one line. Kept apart from settings.ts so a card can use them without
// importing the page that draws it.

import { reasonText } from "./reasons";
import { api } from "./api";
import { plural } from "./format";
import { blockerLine } from "./promote-blockers";
import type { Condition, Evidence, Rate, Report } from "./settings";

// Moved to format.ts; the policy pages still import it from here.
export { timeText } from "./format";

// Refusal is a refused call: its message is the broker's bounded code, else the status,
// blockers are a not_eligible's blocker codes, each bounded the same way, and detail is an
// invalid_definition's own words, a line for each problem.
export class Refusal extends Error {
  constructor(code: string, readonly blockers: string[] = [], readonly detail = "") { super(code); }
}

// A blocker code: the evidence's are lower case, the meaning's (Unchecked) are not.
const BLOCKER = /^[a-z][a-z0-9_]{0,47}$/i;

async function refusal(r: Response): Promise<Refusal> {
  try {
    const body = (await r.json()) as { error?: unknown; blockers?: unknown; detail?: unknown };
    if (typeof body.error === "string" && /^[a-z][a-z0-9_]{0,47}$/.test(body.error)) {
      const blockers = Array.isArray(body.blockers) ? body.blockers.filter((b): b is string => typeof b === "string" && BLOCKER.test(b)).slice(0, 8) : [];
      return new Refusal(body.error, blockers, typeof body.detail === "string" ? body.detail : "");
    }
  } catch { /* not JSON */ }
  return new Refusal(`HTTP ${r.status}`);
}

// explain is a refused read or act in words. A status with no code says so, and what to do.
export function explain(code: string): string {
  if (/^HTTP \d+$/.test(code)) return `The broker did not answer as expected (${code}). Retry.`;
  return /^[A-Za-z][\w-]*$/.test(code) ? reasonText(code) : code; // a sentence already: a failed fetch's
}

// explainRefusal is a refused call in words: a not_eligible that names its blockers says each one
// with its next step, counted from the class's evidence when given and naming at's repository; any other
// refusal is explain's.
export function explainRefusal(err: unknown, e?: Pick<Evidence, "clean" | "minimum" | "bad" | "wrong">, at: { repository?: string; policy?: string } = {}): string {
  if (err instanceof Refusal && err.message === "not_eligible" && err.blockers.length) {
    const lines = err.blockers.map((b) => blockerLine(b, e, { uncheckedStaysShadow: true, ...at }));
    return `Not eligible to promote: ${lines.map((l) => l.next ? `${l.says} ${l.next}` : l.says).join(" ")}`;
  }
  return explain(err instanceof Error ? err.message : String(err));
}

export async function post(path: string, body: unknown, get: typeof fetch): Promise<unknown> {
  const r = await api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }, get);
  if (!r.ok) throw await refusal(r);
  return r.json();
}

export async function read<T>(path: string, get: typeof fetch): Promise<T> {
  const r = await api(path, {}, get);
  if (!r.ok) throw await refusal(r);
  return (await r.json()) as T;
}

// LADDER_LEGEND is the one line that says what the 29 / 46 / 61 ladder is; it is the same for every
// class, so a page says it once rather than on every row.
export const LADDER_LEGEND = "29 / 46 / 61 quiet merges in a row prove a wrong-call rate under ~10 % / 6.5 % / 5 % at 95 % confidence; shown, never acted on.";

// cleanCount is the agreed decisions (the wire's clean: shadow decisions merged unchanged, by a
// maintainer or after one approved that exact commit) against the minimum: "3 of 5" below it, and
// past it the count with what was needed, since "9 of 5" reads as a fraction (#629). short is the
// table cell's form.
export function cleanCount(e: Pick<Evidence, "clean" | "minimum">, short = false): string {
  if (e.clean >= e.minimum) return short ? `${e.clean} (${e.minimum} needed)` : `${e.clean} agreed (${e.minimum} needed)`;
  return short ? `${e.clean}/${e.minimum}` : `${e.clean} of ${e.minimum} agreed`;
}

// worstCase is a rate in words: its count, and its worst case once five decisions make it a number.
export function worstCase(r: Rate, word: string): string {
  const n = r.right + r.wrong;
  if (n === 0) return "none yet";
  if (r.worst == null) return `too few to say (${plural(n, "merge", "merges")})`;
  return `${r.right} of ${n} ${word}, at worst ${Math.round(r.worst * 100)} % wrong`;
}

// trackRecordParts is a class's evidence in words, each with the explanation shown on hover.
export function trackRecordParts(e: Evidence): { text: string; title: string }[] {
  const parts = [
    { text: cleanCount(e), title: "Agreed decisions: shadow decisions merged unchanged since the last wrong call, by a maintainer or after one approved that exact commit, toward the minimum needed to promote." },
    { text: plural(e.bad, "wrong call", "wrong calls"), title: "Merges reverted, requests for changes on a commit the policy would have merged, and merges it made alone that regressed or needed a later fix. The count of agreed decisions restarts after each." },
  ];
  if (e.shadow.unknownVersion) parts.push({ text: `${e.shadow.unknownVersion} under an unknown version`, title: "Agreed decisions that do not count: maku keeps up to 10 versions of a policy, and these were made under another." });
  if (e.immature > 0) parts.push({ text: `${e.immature} awaiting outcome`, title: "Merged, but still inside the monitor window: they neither count nor block yet." });
  if (e.pending > 0) parts.push({ text: `${e.pending} awaiting a verdict`, title: "Past the monitor window, with no verdict recorded yet." });
  if (e.agreement && e.outcome) {
    parts.push({ text: `people's decisions: ${worstCase(e.agreement, "agreed")}`, title: `Worst case at 95 % confidence that a maintainer would decide otherwise. The budget is ${Math.round(e.budget * 100)} %: shown, never acted on. Agreed means merged or approved at that exact commit, not proven read.` });
    parts.push({ text: `without a person: ${worstCase(e.outcome, "quiet")}`, title: `Merges nobody decided, past their monitor window, and the worst case at 95 % confidence that one goes wrong. The budget is ${Math.round(e.budget * 100)} %: shown, never acted on. A wrong call nobody reported is not in this number.` });
  } else parts.push({ text: `worst-case wrong-call rate \u2264 ${Math.round(e.bound * 100)} %`, title: `Worst-case wrong-call rate \u2264 ${Math.round(e.bound * 100)} % at 95 % confidence (the Clopper-Pearson upper bound on the quiet merges so far). It falls as quiet merges accumulate. A wrong call nobody reported is not in this number.` });
  parts.push(e.drill === "passed"
    ? { text: "rollback drill done", title: "A factory/drill revert of one of the repository's pull requests merged." }
    : { text: e.drill === "none" ? "no rollback drill yet" : `rollback drill ${e.drill.replaceAll("_", " ")}`, title: "Promotion needs a factory/drill revert of one of the repository's pull requests to merge." });
  return parts;
}

// trackRecord is trackRecordParts as one line, each part carrying its explanation as a title.
export function trackRecord(e: Evidence): HTMLElement {
  const box = document.createElement("span");
  box.className = "track-record";
  trackRecordParts(e).forEach((p, i) => {
    if (i > 0) box.append(" \u00b7 ");
    const s = document.createElement("span");
    s.textContent = p.text;
    s.title = p.title;
    box.append(s);
  });
  return box;
}

// blockerActions are a class's promotion blockers as what to do; any other code is its reason in words.
export function blockerActions(e: Evidence): string[] {
  return (e.blockers ?? []).map((k) => {
    if (k === "below_minimum") return `needs ${plural(Math.max(1, e.minimum - e.clean), "more decision you agree with", "more decisions you agree with")}`;
    if (k === "bad_outcome") return `${plural(Math.max(1, e.bad), "wrong call", "wrong calls")} to explain`;
    if (k === "no_drill" || k === "drill_not_passed") return "run a rollback drill (factory/drill)";
    if (k === "history_unread") return `edit the text of ${(e.unread ?? []).map((n) => `#${n}`).join(", ")}: it may hide a wrong call`;
    if (k === "live_refused") return "fix what the factory would refuse live";
    if (k === "Unchecked") return "add a signal: nothing checks what its changes mean";
    return reasonText(k);
  });
}

export type PolicyState = "central" | "repository" | "not-migrated";

// policyState says who holds the merge authority: a repository with no Repository object is
// not-migrated (its config file serves it); a bound one's status says central or repository (B3).
export function policyState(r: Report): PolicyState {
  if (!r.repositoryObject) return "not-migrated";
  return r.repositoryStatus?.status.authority === "repository" ? "repository" : "central";
}

export type Tone = "ok" | "warn" | "bad" | "unknown";

// differences is how many differences an InSync message lists: statuswriter joins up to five with
// "; " and, past five, appends "; and N more".
export function differences(message?: string): number {
  const parts = (message ?? "").split(";").map((x) => x.trim()).filter(Boolean);
  const more = parts.at(-1)?.match(/^and (\d+) more$/);
  return more ? parts.length - 1 + Number(more[1]) : parts.length;
}

// Why an InSync or RepositoryFileValid condition is Unknown, as statuswriter's reasons say it.
const unknownWhy: Record<string, string> = {
  PolicyReadOff: "the factory does not read repository files",
  NotServed: "the Repository is not served yet",
  NotRead: "the file has not been read yet",
};

// conditionWords reads each condition of a Repository's status in the page's words, with the type it
// came from. One whose type it does not know is said as not known, never as healthy.
export function conditionWords(st?: { status: { conditions?: Condition[] } }): { type: string; word: string; tone: Tone; message?: string }[] {
  return (st?.status.conditions ?? []).map((c) => ({ type: c.type, ...conditionWord(c), message: c.message || undefined }));
}

// CONDITIONS are the words of a condition's three states; a state left out has none of its own.
const CONDITIONS: Record<string, Partial<Record<string, [string, Tone]>>> = {
  Ready: { True: ["Ready", "ok"], False: ["Not ready", "bad"], Unknown: ["Not looked at yet", "unknown"] },
  Accepted: { True: ["Accepted", "ok"], False: ["Refused", "bad"], Unknown: ["Not looked at yet", "unknown"] },
  Connected: { True: ["Connected", "ok"], False: ["Not connected", "bad"], Unknown: ["Connection not checked yet", "unknown"] },
  Paused: { True: ["Paused by an operator", "warn"], False: ["Not paused", "ok"], Unknown: ["Pause not read yet", "unknown"] },
  BindingsValid: { True: ["Bindings valid", "ok"], False: ["Bindings refused", "bad"], Unknown: ["Bindings not checked yet", "unknown"] },
  RoutinesValid: { True: ["Routines valid", "ok"], False: ["Routines refused", "bad"], Unknown: ["Routines not checked yet", "unknown"] },
  RepositoryFileValid: { True: ["Repository file valid", "ok"], False: ["Repository file invalid", "bad"], Unknown: ["Repository file not checked yet", "unknown"] },
  ConfigValid: { True: ["Configuration valid", "ok"], False: ["Configuration file invalid", "bad"], Unknown: ["Configuration not checked yet", "unknown"] },
  PrivateCode: { True: ["Private code settled", "ok"], False: ["Private code not acknowledged", "warn"], Unknown: ["Visibility not checked yet", "unknown"] },
};

function conditionWord(c: Condition): { word: string; tone: Tone } {
  if (c.type === "InSync") {
    if (c.status === "True") return { word: "In sync with the repository's policy file", tone: "ok" };
    if (c.status === "False") {
      if (c.reason === "FileInvalid") return { word: "Not in sync: file invalid", tone: "bad" };
      const n = differences(c.message);
      return { word: n ? `Not in sync: ${plural(n, "difference")}` : "Not in sync", tone: "warn" };
    }
    return { word: c.reason === "PolicyReadOff" ? "File not read" : "Not compared yet", tone: "unknown" };
  }
  const known = Object.hasOwn(CONDITIONS, c.type) ? CONDITIONS[c.type][c.status] : undefined;
  return known ? { word: known[0], tone: known[1] } : { word: `${c.type}: ${String(c.status)}`, tone: "unknown" };
}

// status is what serves the classes: the Repository (B10).
export const servingStatus = (r: Report) => r.repositoryStatus;
const condition = (r: Report, type: string) => servingStatus(r)?.status.conditions?.find((c) => c.type === type);

// policyFile is the name the repository's policy file has on its default branch.
export const policyFile = (r: Report) => r.filePath || ".github/maku.yaml";

// moveLine suggests the move of a file still under its old name, undefined otherwise.
export function moveLine(r: Report): string | undefined {
  if (policyFile(r) !== ".github/agent-factory.yaml") return undefined;
  return `This file is .github/maku.yaml now. The old name is read until v0.80: \`maku repo migrate ${r.repository}\` opens the pull request that moves it.`;
}

// fileLine says what the repository's policy file is to its classes now, and only
// what the report shows to be true; prominent only when it needs the reader's attention: an
// invalid file under repository authority, or a not-migrated repository whose file is refused.
export function fileLine(r: Report): { text: string; prominent: boolean } {
  const state = policyState(r);
  const F = policyFile(r);
  if (state === "not-migrated") {
    if (r.policyError) return { text: `The repository's policy file is ${r.policyError}: the factory's own policies are shown.`, prominent: true };
    return { text: `The policies come from ${F}.`, prominent: false };
  }
  const who = "the Repository";
  const valid = condition(r, "RepositoryFileValid");
  const sync = condition(r, "InSync");
  const invalid = !!r.policyError || valid?.status === "False" || sync?.reason === "FileInvalid";
  if (state === "repository") {
    if (invalid) return { text: `${F} is invalid: auto-merge is paused until it is fixed.`, prominent: true };
    return { text: `The policies come from ${F}, which ${who} defers to.`, prominent: false };
  }
  if (invalid) return { text: `${F} is invalid; ${who} serves the policies.`, prominent: false };
  if (sync?.status === "True") return { text: `${F} matches ${who}.`, prominent: false };
  if (sync?.status === "False") {
    const n = differences(sync.message);
    return { text: `${F} differs from ${who}${n ? ` in ${plural(n, "place")}` : ""}; ${who} wins.`, prominent: false };
  }
  const why = sync?.reason && Object.hasOwn(unknownWhy, sync.reason) ? unknownWhy[sync.reason] : `${who} has no status yet`;
  return { text: `${F} has not been compared with ${who} yet (${why}).`, prominent: false };
}
