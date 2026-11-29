#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# End-to-end verification of developer-journey learning isolation, recall, and evidence-gated assist:
#   - mode off / disabled: zero learning calls, built-in baseline
#   - mode observe: zero recall influence, non-blocking journey outbox
#   - complete assist loop: chart correction -> quarantine/no influence -> independent holdout
#     replay + 10 adversarial suites + group-sequential promotion -> active recall -> scoped stop
#     & undo -> validity-epoch drift suspension -> wrong-reviewer & poisoned non-writer isolation
#   - without_recall: skips direct lessons while preserving current variant
#   - learning outage: built-in baseline fallback with no cached pointer (A12, Q20)
#   - harness snapshot pinning: unpinned/tampered lessons rejected, stopped lessons withheld
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

echo "[e2e-learning] 1/5 verifying learning config, modes, and policy hashes"
go test -race -count=1 ./internal/factory/config -run 'TestLearning'

echo "[e2e-learning] 2/5 verifying isolated learning packages, metrics, and read-only MCP"
go test -race -count=1 ./internal/learning/... ./internal/mcp -run 'Test'

echo "[e2e-learning] 3/5 verifying complete evidence-gated assist and bounded evolve end-to-end loops"
go test -race -count=1 -v ./internal/learning -run 'TestAssistEndToEnd|TestEvolveEndToEnd'

echo "[e2e-learning] 4/5 verifying factory reconciler provenance, off/observe/without_recall, and outage fallback"
go test -race -count=1 ./internal/factory/reconciler -run 'TestPrepareRunLearning|TestRenderLearningHintBlock'

echo "[e2e-learning] 5/5 verifying harness snapshot-bound resolution and read-only enforcement"
python3 -m unittest discover -s images/maku-harness/tests -p 'test_learning.py' -v

echo "[e2e-learning] OK"
