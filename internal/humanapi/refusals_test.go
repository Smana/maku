// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"regexp"
	"strings"
	"testing"
)

var (
	settingClauseRE = regexp.MustCompile(`\(setting: ` + "`" + `[^` + "`" + `]+` + "`" + `\)`)
	forbiddenWordRE = regexp.MustCompile(`(?i)\b(zitadel|rooms?|factory|factories)\b`)
)

func TestRefusalCatalogueVocabularyAndCoverage(t *testing.T) {
	required := []string{
		"planning_off", "access_off", "github_not_linked", "task_not_found",
		"task_ambiguous", "issue_changed", "not_watching", "rate_limited",
		"unavailable", "too_large", "repository_not_allowed",
	}
	for _, code := range required {
		if _, ok := refusalCatalogue[code]; !ok {
			t.Errorf("missing required refusal code %q", code)
		}
	}
	for code, entry := range refusalCatalogue {
		t.Run(code, func(t *testing.T) {
			if len(entry.Lines) == 0 || entry.Next == "" {
				t.Fatalf("entry %q must have headline and next: %+v", code, entry)
			}
			res := refusalBlockResult(code)
			if res["isError"] != true {
				t.Fatalf("isError = %v, want true", res["isError"])
			}
			content := res["content"].([]map[string]any)
			text := content[0]["text"].(string)
			stripped := settingClauseRE.ReplaceAllString(text, "")
			if strings.Contains(stripped, "human.") {
				t.Errorf("config key outside (setting: ...) form:\n%s", text)
			}
			if m := forbiddenWordRE.FindString(stripped); m != "" {
				t.Errorf("forbidden word %q in refusal %q:\n%s", m, code, text)
			}
		})
	}
}
