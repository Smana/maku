// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"context"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/envelope"
)

const taskEvidenceRoute = "/v1/skills/evidence"

// Evidence is one post of task evidence: Items of Kind (ci_failure or changed_path), the task's
// pull request number (0 when it has none) and, per item, an optional one-line detail (a failing
// check's summary).
type Evidence struct {
	Kind    string
	PR      int
	Items   []string
	Details map[string]string
}

// TaskEvidence posts e for room's task on repository. The broker keeps the valid, distinct items
// and the details its redactor does not flag; nothing here logs an item or a detail.
func (c *Client) TaskEvidence(ctx context.Context, room, repository string, e Evidence) error {
	if !envelope.ValidID(room) {
		return fmt.Errorf("rooms: task evidence: bad room id")
	}
	if _, _, err := splitRepo(repository); err != nil {
		return err
	}
	if len(e.Items) == 0 {
		return nil
	}
	in := struct {
		RoomID     string            `json:"roomID"`
		Repository string            `json:"repository"`
		Kind       string            `json:"kind"`
		PR         int               `json:"pr,omitempty"`
		Items      []string          `json:"items"`
		Details    map[string]string `json:"details,omitempty"`
	}{room, repository, e.Kind, e.PR, e.Items, e.Details}
	var out struct {
		Stored int `json:"stored"`
	}
	return c.call(ctx, http.MethodPost, taskEvidenceRoute, taskEvidenceRoute, room, "", in, maxReplyOverhead, &out)
}
