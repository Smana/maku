// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"context"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/envelope"
)

const taskEvidenceRoute = "/v1/skills/evidence"

// TaskEvidence posts items of kind (ci_failure or changed_path) for room's task on repository.
// The broker keeps the valid, distinct ones; nothing here logs an item.
func (c *Client) TaskEvidence(ctx context.Context, room, repository, kind string, items []string) error {
	if !envelope.ValidID(room) {
		return fmt.Errorf("rooms: task evidence: bad room id")
	}
	if _, _, err := splitRepo(repository); err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	in := struct {
		RoomID     string   `json:"roomID"`
		Repository string   `json:"repository"`
		Kind       string   `json:"kind"`
		Items      []string `json:"items"`
	}{room, repository, kind, items}
	var out struct {
		Stored int `json:"stored"`
	}
	return c.call(ctx, http.MethodPost, taskEvidenceRoute, taskEvidenceRoute, room, "", in, maxReplyOverhead, &out)
}
