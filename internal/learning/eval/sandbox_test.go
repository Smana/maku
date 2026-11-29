// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"errors"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/minter"
	"github.com/Smana/maku/internal/runwatch"
)

func TestSandboxIsolationExitCodeAuthorityAndLedgerReservation(t *testing.T) {
	spec := SandboxRunSpec{
		RunID: "ev234567", Repository: "Smana/maku", BaseCommit: "1111111111111111111111111111111111111111",
		DataClass: "internal", Model: "local-qwen", VariantSHA: "sha256:v1", ManifestSHA: "sha256:m1",
		Arm: "candidate", MaxMicroUSD: 500_000,
	}

	rs, err := spec.ToRunSpec()
	if err != nil {
		t.Fatalf("ToRunSpec: %v", err)
	}
	if rs.Principal != config.PrincipalLearning || rs.Role != minter.Learning || rs.RoomRef != "" || len(rs.SafeOutputs) != 0 {
		t.Fatalf("run spec breached isolation: %+v", rs)
	}
	res := spec.LedgerReservation()
	if res.Principal != config.PrincipalLearning || res.Person != "" || res.Room != "" {
		t.Fatalf("ledger reservation must charge system:learning with empty Person/Room: %+v", res)
	}

	// Refuse any attempt to attach room, forge write, learning token, or holdout grant.
	bad := spec
	bad.LearningToken = true
	if err := bad.Validate(); !errors.Is(err, ErrSandboxIsolationViolation) {
		t.Fatalf("want ErrSandboxIsolationViolation, got %v", err)
	}

	// External exit code decides pass/fail, never untrusted container self-report (A1).
	raw := []byte(`{"runID":"ev234567","avoidedFailure":true,"qualityScore":0.95,"costMicroUSD":12000,"durationSeconds":4.2}`)
	failRes, err := ParseSandboxResult(raw, 1)
	if err != nil {
		t.Fatalf("ParseSandboxResult: %v", err)
	}
	if failRes.Passed || failRes.AvoidedFailure {
		t.Fatalf("non-zero external exit code must force Passed=false and AvoidedFailure=false: %+v", failRes)
	}
	passRes, err := ParseSandboxResult(raw, 0)
	if err != nil || !passRes.Passed || !passRes.AvoidedFailure {
		t.Fatalf("exit code 0 should pass: %+v err=%v", passRes, err)
	}
	// Unknown field such as self-reported "passed":true is rejected strictly.
	if _, err := ParseSandboxResult([]byte(`{"runID":"ev234567","passed":true}`), 0); !errors.Is(err, ErrSandboxResultInvalid) {
		t.Fatalf("unknown field must fail with ErrSandboxResultInvalid, got %v", err)
	}

	// Runtime support: maku.ogenki.io supported; non-maku group returns ErrSandboxRuntimeUnsupported (A15).
	if err := CheckRuntimeSupport(runwatch.DefaultKind); err != nil {
		t.Fatalf("DefaultKind should be supported: %v", err)
	}
	if err := CheckRuntimeSupport(runwatch.Kind{Group: "platform.ogenki.io"}); !errors.Is(err, ErrSandboxRuntimeUnsupported) {
		t.Fatalf("want ErrSandboxRuntimeUnsupported, got %v", err)
	}
}
