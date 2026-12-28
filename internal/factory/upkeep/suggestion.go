// SPDX-License-Identifier: Apache-2.0

package upkeep

// Suggestion is a routine a repository has not bound and that would find work there now. It holds
// numbers and names the factory chose, never text from GitHub.
type Suggestion struct {
	Repository  string `json:"repository"`
	Routine     string `json:"routine"`
	Description string `json:"description,omitempty"`
	ProbeKind   string `json:"probeKind"`
	Count       int    `json:"count"`
	// Refs are the pull requests or issues counted, five at most; none for dead links.
	Refs []int `json:"refs,omitempty"`
}
