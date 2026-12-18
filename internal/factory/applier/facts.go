// SPDX-License-Identifier: Apache-2.0

package applier

import (
	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/hardening"
)

// prBody is a pull request body as the factory publishes it: the model's text, the factory's facts,
// then the provenance footer as the last paragraph (hardening.PRBody). applyPR writes it and find
// compares it, and the tracer compares GitHub's copy with hardening.PRText, so none of the three
// disagree on what the factory would have written.
func prBody(t *v1alpha1.Task, body string, p hardening.Provenance, roomsURL string) string {
	return hardening.PRBody(body, t.Room(), roomsURL, p)
}
