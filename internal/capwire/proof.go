// SPDX-License-Identifier: Apache-2.0

package capwire

import "time"

// Proof attests that a repository's default branch opted into IDs through a reviewed change to
// .github/agent-factory.yaml under the expected owning factory.
type Proof struct {
	Factory    string    `json:"factory"`
	Head       string    `json:"head"`
	Blob       string    `json:"blob"`
	Merge      string    `json:"merge"`
	ReviewedAt time.Time `json:"reviewedAt"`
	IDs        []string  `json:"ids"`
}
