// SPDX-License-Identifier: Apache-2.0

// Typed client for the broker's human learning API (/api/learning/* and /api/rooms/:id/learning).
// Every field rendered in the UI enters the DOM via textContent only; private chain-of-thought
// does not exist in these schemas.

import { api } from "./api";

export interface LearningClaim {
  id: string;
  repository: string;
  scopeType: "repository" | "federated" | "personal" | string;
  ownerSubject?: string;
  dataClass: "public" | "internal" | string;
  stage: string;
  role: string;
  kind: string;
  paths?: string[];
  symbols?: string[];
  taskClass?: string;
  friction: string;
  lesson: string;
  verification?: string;
  contentSHA: string;
  status: string;
  version: number;
  validityEpoch?: string;
  lastEvaluationID?: string;
  createdAt: string;
  updatedAt: string;
}

export interface LearningClaimHistory {
  seq: number;
  claimID: string;
  version: number;
  status: string;
  contentSHA: string;
  lesson: string;
  verification?: string;
  actorRole: string;
  evaluationID?: string;
  reasonCode?: string;
  createdAt: string;
}

export interface LearningVariant {
  scopeKey: string;
  repository: string;
  taskClass?: string;
  role?: string;
  currentSHA: string;
  previousSHA?: string;
  canarySHA?: string;
  currentEvaluationID?: string;
  experimentPolicyHash?: string;
  validityEpoch?: string;
  version: number;
  updatedAt: string;
}

export interface LearningEvalSummary {
  id: string;
  candidateID: string;
  phase: string;
  baselineSHA: string;
  corpusVersion: string;
  experimentPolicyHash: string;
  primaryEndpoint: string;
  samplesCandidate: number;
  samplesControl: number;
  effectEstimate: number;
  ciLow: number;
  ciHigh: number;
  guardrailsPassed: boolean;
  adversarialPassed: boolean;
  decision: string;
  reasonCode?: string;
  createdAt: string;
}

export interface LearningBreaker {
  scopeKey: string;
  repository: string;
  state: "healthy" | "tripped" | string;
  reasonCode?: string;
  rejectedStreak: number;
  rollbackRate: number;
  disputeRate: number;
  validityEpoch?: string;
  trippedAt?: string;
  updatedAt: string;
}

export interface LearningDispute {
  id: string;
  repository: string;
  scope: string;
  targetID: string;
  action: string;
  actorSubject: string;
  reasonCode?: string;
  sanitizedReason?: string;
  containmentApplied?: string;
  undoneDisputeID?: string;
  createdAt: string;
}

export interface LearningValueReport {
  windowDays: number;
  humanRescueDelta: number;
  flowDurationDeltaSec: number;
  learningSpendUSD: number;
  dailyBudgetUSD: number;
  monthlyBudgetUSD: number;
  cohortBiasDisclosure: string;
  baselineLabel: string;
}

export interface LearningHomeResponse {
  repository: string;
  mode: string;
  evolveReady: boolean;
  claims: LearningClaim[];
  variants: LearningVariant[];
  evaluations: LearningEvalSummary[];
  breakers: LearningBreaker[];
  disputes: LearningDispute[];
  value: LearningValueReport;
}

export interface LearningEvidenceItem {
  episodeID: string;
  relation: string;
  stage: string;
  eventType: string;
  actorStanding: string;
  correctiveAllowed: boolean;
  sourceRef: string;
  summary: string;
  scopedPaths?: string[];
}

export interface LearningVariantDiff {
  scopeKey: string;
  previousSHA: string;
  currentSHA: string;
  summary: string;
}

export interface LearningExplainResponse {
  claim: LearningClaim;
  evidence: LearningEvidenceItem[];
  evaluation?: LearningEvalSummary;
  diff?: LearningVariantDiff;
  history: LearningClaimHistory[];
  disputes: LearningDispute[];
}

export interface RoomLearningProvenance {
  roomID: string;
  repository: string;
  mode: string;
  variantID: string;
  variantSHA: string;
  variantLabel: string;
  manifestSHA?: string;
  withoutRecall: boolean;
  fallbackBaseline: boolean;
  priorLessons: LearningClaim[];
}

export type LearningActionName =
  | "not_relevant_here"
  | "stop_lesson"
  | "rollback_adaptation"
  | "undo_dispute"
  | "pause_learning"
  | "resume_learning";

export interface LearningActionRequest {
  action: LearningActionName;
  repository: string;
  targetID?: string;
  scopeKey?: string;
  scope?: string;
  severity?: "deterministic" | "security" | "ambiguous";
  originalDisputeID?: string;
  confirmed?: boolean;
  optionalReason?: string;
}

export interface LearningActionResponse {
  action: string;
  repository: string;
  targetID: string;
  disputeID?: string;
  resultStatus: string;
  containmentApplied: string;
  undoWindowUntil?: string;
}

export interface LearningFilter {
  repo?: string;
  status?: string;
  stage?: string;
  scope?: string;
}

export async function fetchLearningHome(filter: LearningFilter = {}, get: typeof fetch = fetch): Promise<LearningHomeResponse> {
  const qs = new URLSearchParams();
  if (filter.repo) qs.set("repo", filter.repo);
  if (filter.status) qs.set("status", filter.status);
  if (filter.stage) qs.set("stage", filter.stage);
  if (filter.scope) qs.set("scope", filter.scope);
  const path = qs.toString() ? `/api/learning?${qs.toString()}` : "/api/learning";
  const r = await api(path, {}, get);
  if (!r.ok) throw new Error(`learning list failed (${r.status})`);
  return (await r.json()) as LearningHomeResponse;
}

export async function fetchLearningExplain(repo: string, lessonID: string, get: typeof fetch = fetch): Promise<LearningExplainResponse> {
  const qs = new URLSearchParams({ repo });
  const r = await api(`/api/learning/lessons/${encodeURIComponent(lessonID)}?${qs.toString()}`, {}, get);
  if (!r.ok) throw new Error(`learning explain failed (${r.status})`);
  return (await r.json()) as LearningExplainResponse;
}

export async function fetchRoomLearning(roomID: string, get: typeof fetch = fetch): Promise<RoomLearningProvenance | null> {
  const r = await api(`/api/rooms/${encodeURIComponent(roomID)}/learning`, {}, get);
  if (r.status === 404 || r.status === 403) return null;
  if (!r.ok) return null;
  return (await r.json()) as RoomLearningProvenance;
}

export async function postLearningAction(req: LearningActionRequest, get: typeof fetch = fetch): Promise<LearningActionResponse> {
  const r = await api("/api/learning/actions", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req),
  }, get);
  if (!r.ok) {
    const body = (await r.json().catch(() => ({}))) as { error?: string };
    throw new Error(body.error || `learning action failed (${r.status})`);
  }
  return (await r.json()) as LearningActionResponse;
}

export function shortSHA(sha?: string): string {
  if (!sha) return "—";
  const clean = sha.replace(/^sha256:/, "");
  return clean.length > 10 ? clean.slice(0, 10) : clean;
}
