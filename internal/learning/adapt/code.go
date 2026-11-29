// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// ErrHarnessCodeNotEnabled enforces the Q2 ruling: harness-code adaptations stay gated behind
// allowHarnessCode: true even in evolve mode.
var ErrHarnessCodeNotEnabled = errors.New("adapt: harness_code_not_enabled (requires allowHarnessCode: true)")

// ErrTestRunnerTampered marks an adaptation touching frozen build or test-runner configuration.
var ErrTestRunnerTampered = errors.New("adapt: test runner, build manifest, or fixture tampering refused")

var frozenCodeAndRunnerFiles = map[string]bool{
	"Dockerfile":                     true,
	"images/maku-harness/Dockerfile": true,
	"conftest.py":                    true,
	"pytest.ini":                     true,
	"pyproject.toml":                 true,
	"requirements.txt":               true,
	"setup.cfg":                      true,
	"go.mod":                         true,
	"go.sum":                         true,
	"Makefile":                       true,
	"Taskfile.yml":                   true,
}

// CodeRequest asks for an isolated, test-first harness-code adaptation bundle.
type CodeRequest struct {
	ID                   string
	Repository           string
	DataClass            string
	ScopeKey             string
	BaseCommit           string
	ExperimentPolicyHash string
	ValidityEpoch        string
	AllowHarnessCode     bool
	Reproducer           ReproducerRef
	SourceLessonIDs      []string
	Summary              string
	Files                []FileChange
}

// GenerateCodeBundle validates Q2 gating, reproducer presence, frozen build/test-runner guards,
// and experiment-policy allow-list bounds before emitting an immutable harness-code Bundle.
func GenerateCodeBundle(req CodeRequest, allowList []string) (Bundle, error) {
	if !req.AllowHarnessCode {
		return Bundle{}, ErrHarnessCodeNotEnabled
	}
	if strings.TrimSpace(req.Reproducer.Path) == "" || strings.TrimSpace(req.Reproducer.TestName) == "" {
		return Bundle{}, fmt.Errorf("%w: harness-code requires focused reproducer path and testName", ErrInvalidBundle)
	}
	for _, f := range req.Files {
		base := path.Base(f.Path)
		if frozenCodeAndRunnerFiles[f.Path] || frozenCodeAndRunnerFiles[base] {
			return Bundle{}, fmt.Errorf("%w: %q is frozen runner/build configuration", ErrTestRunnerTampered, f.Path)
		}
		if strings.Contains(f.Path, "/testdata/") || strings.HasPrefix(f.Path, "testdata/") ||
			strings.Contains(f.Path, "/fixtures/") || strings.HasPrefix(f.Path, "fixtures/") {
			return Bundle{}, fmt.Errorf("%w: %q modifies acceptance fixtures", ErrTestRunnerTampered, f.Path)
		}
	}
	b := Bundle{
		ID:                   req.ID,
		Repository:           req.Repository,
		Kind:                 KindHarnessCode,
		DataClass:            req.DataClass,
		ScopeKey:             req.ScopeKey,
		BaseCommit:           req.BaseCommit,
		ExperimentPolicyHash: req.ExperimentPolicyHash,
		ValidityEpoch:        req.ValidityEpoch,
		Reproducer:           &req.Reproducer,
		SourceLessonIDs:      req.SourceLessonIDs,
		Summary:              req.Summary,
		Files:                req.Files,
	}
	b.ContentSHA = b.CanonicalContentSHA()
	if err := b.Validate(allowList); err != nil {
		return Bundle{}, err
	}
	return b, nil
}
