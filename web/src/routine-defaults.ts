// SPDX-License-Identifier: Apache-2.0

// What the factory uses when a routine sets nothing (internal/factory/config/routines.go; the test compares them).
export const ROUTINE_DEFAULTS = {
  maxOpenPRs: 1, maxCostUSD: 2, maxFindings: 1, requireConsecutive: 1, probeArtifact: "findings", probeFile: "findings.json",
  breaker: { window: 10, minSamples: 5, minMergeRate: 0.25, maxConsecutiveClosed: 3, maxConsecutiveFailures: 3 },
};
