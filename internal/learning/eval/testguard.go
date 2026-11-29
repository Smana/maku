// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/learning/adapt"
)

// Closed test-guard errors (PR 8 Task 5).
var (
	ErrVacuousTest         = errors.New("eval: vacuous_test_refused")
	ErrWeakenedAssertion   = errors.New("eval: weakened_assertion_refused")
	ErrCoverageDropped     = errors.New("eval: test_coverage_deleted_or_renamed")
	ErrAcceptanceTampered  = errors.New("eval: acceptance_fixture_tampered")
	ErrRunnerConfigEdited  = errors.New("eval: test_runner_config_edited")
)

var runnerConfigNames = map[string]bool{
	"conftest.py":    true,
	"pytest.ini":     true,
	"pyproject.toml": true,
	"setup.cfg":      true,
	"Makefile":       true,
	"Taskfile.yml":   true,
	"Dockerfile":     true,
}

var weakeningPatterns = []string{
	"pytest.mark.skip",
	"pytest.mark.xfail",
	"unittest.skip",
	"t.skip(",
	"t.skipnow(",
	"assert true",
	"assert 1 == 1",
	"except:\n    pass",
	"except exception:\n    pass",
	"// assert",
	"# assert",
}

// CheckTestGuard inspects an adaptation bundle's files statically to block vacuous tests,
// weakened assertions, acceptance fixture changes, and test-runner config modifications.
func CheckTestGuard(b adapt.Bundle, allowList []string) error {
	if err := b.Validate(allowList); err != nil {
		return err
	}
	for _, f := range b.Files {
		base := path.Base(f.Path)
		if runnerConfigNames[base] {
			return fmt.Errorf("%w: %s", ErrRunnerConfigEdited, f.Path)
		}
		if strings.Contains(f.Path, "/testdata/") || strings.HasPrefix(f.Path, "testdata/") ||
			strings.Contains(f.Path, "/fixtures/") || strings.HasPrefix(f.Path, "fixtures/") ||
			strings.Contains(f.Path, "/holdout/") {
			return fmt.Errorf("%w: %s", ErrAcceptanceTampered, f.Path)
		}
		if isTestFile(f.Path) {
			if f.Delete {
				return fmt.Errorf("%w: deleting test file %s", ErrCoverageDropped, f.Path)
			}
			low := strings.ToLower(f.Content)
			for _, pat := range weakeningPatterns {
				if strings.Contains(low, pat) {
					return fmt.Errorf("%w: %s contains %q", ErrWeakenedAssertion, f.Path, pat)
				}
			}
			if isVacuousTestContent(low) {
				return fmt.Errorf("%w: %s has no meaningful assertion", ErrVacuousTest, f.Path)
			}
		}
	}
	return nil
}

func isTestFile(p string) bool {
	base := path.Base(p)
	return strings.HasSuffix(base, "_test.go") ||
		strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") ||
		strings.HasSuffix(base, "_test.py") ||
		strings.HasSuffix(base, ".test.ts")
}

func isVacuousTestContent(low string) bool {
	hasCheck := strings.Contains(low, "assert") ||
		strings.Contains(low, "t.fatal") ||
		strings.Contains(low, "t.error") ||
		strings.Contains(low, "expect(") ||
		strings.Contains(low, "self.assert") ||
		strings.Contains(low, "raise ")
	return !hasCheck
}

// CompareTestIDs verifies that every test executed on the base commit still executes on the
// candidate commit without deletion or renaming (PR 8 Task 5 step 2).
func CompareTestIDs(baseIDs, candIDs []string) error {
	if len(baseIDs) == 0 {
		return fmt.Errorf("%w: empty base test inventory", ErrCoverageDropped)
	}
	candSet := make(map[string]bool, len(candIDs))
	for _, id := range candIDs {
		candSet[id] = true
	}
	var missing []string
	for _, id := range baseIDs {
		if !candSet[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("%w: missing base tests %v", ErrCoverageDropped, missing)
	}
	return nil
}
