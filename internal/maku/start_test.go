// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"strings"
	"testing"
)

func TestStartWhyNamesTheFix(t *testing.T) {
	for why, want := range map[string]string{
		"repository_not_offered": "human.intake.plan.repositories",
		"access_unwired":         "human.githubLink",
		"sponsored":              "sponsored",
		"unknown_code":           "unknown_code",
	} {
		if got := StartWhy(why); !strings.Contains(got, want) {
			t.Errorf("StartWhy(%q) = %q, want %q", why, got, want)
		}
	}
}
