// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"time"
	"unicode/utf8"
)

// defaultPollProjects is poll.projects' default.
const defaultPollProjects = 60 * time.Second

// maxLabelLength is GitHub's bound on a label's name, the Repository CRD's on triggerLabel.
const maxLabelLength = 50

// Projects turns maku projects on (projects design): an issue carrying Label in a served
// repository is an umbrella, mirrored with its sub-issue tree into a Project object. It groups
// and reports only. With Label empty the feature is off and nothing is read.
type Projects struct {
	// Label is the GitHub label that makes an issue a project.
	// +kubebuilder:validation:MaxLength=50
	Label string `json:"label,omitempty"`
}

// Enabled reports whether projects are on.
func (p Projects) Enabled() bool { return p.Label != "" }

// validate refuses a label GitHub's list would misread (a comma separates labels there), and one
// that is also a trigger label: an umbrella never starts a task. GitHub compares label names
// without case, so this does too.
func (p Projects) validate(repos []Repository, bad func(string, ...any)) {
	l := p.Label
	if l == "" {
		return
	}
	if utf8.RuneCountInString(l) > maxLabelLength || strings.TrimSpace(l) != l || strings.Contains(l, ",") {
		bad("projects.label %q must be a GitHub label name: at most %d characters, no leading or trailing space, no comma", l, maxLabelLength)
	}
	for _, r := range repos {
		if strings.EqualFold(r.TriggerLabel, l) {
			bad("projects.label %q is %s's triggerLabel: an umbrella never starts a task", l, r.Name)
		}
	}
}

// ProjectsInterval is how often the project poller runs.
func (p Poll) ProjectsInterval() time.Duration {
	if p.Projects == nil {
		return defaultPollProjects
	}
	return p.Projects.Duration
}
