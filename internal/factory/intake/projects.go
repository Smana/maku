// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"strings"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

// reasonProjectUmbrella is the trigger label on a project's umbrella issue: it groups its
// sub-issues and never becomes a task (projects design).
const reasonProjectUmbrella = "project_umbrella"

// projectUmbrella reports whether iss carries projects.label. GitHub compares label names
// without case. With projects off, no issue is an umbrella.
func projectUmbrella(cfg *config.Config, iss forge.Issue) bool {
	if !cfg.Projects.Enabled() {
		return false
	}
	for _, l := range iss.Labels {
		if strings.EqualFold(l, cfg.Projects.Label) {
			return true
		}
	}
	return false
}
