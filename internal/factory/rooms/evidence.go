// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/envelope"
)

const taskEvidenceRoute = "/v1/skills/evidence"

// MaxEvidencePost is the broker's bound on one evidence post's body (bridgeapi maxEvidenceBody).
const MaxEvidencePost = 32 << 10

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
	type post struct {
		RoomID     string            `json:"roomID"`
		Repository string            `json:"repository"`
		Kind       string            `json:"kind"`
		PR         int               `json:"pr,omitempty"`
		Items      []string          `json:"items"`
		Details    map[string]string `json:"details,omitempty"`
	}
	in := post{room, repository, e.Kind, e.PR, e.Items, e.Details}
	// JSON can escape a byte to six: past the broker's bound, the details go first, then items
	// from the end, so the post still lands.
	for {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("rooms: task evidence: %w", err)
		}
		if len(b) <= MaxEvidencePost {
			break
		}
		switch {
		case in.Details != nil:
			in.Details = nil
		case len(in.Items) > 1:
			in.Items = in.Items[:len(in.Items)-1]
		default:
			return fmt.Errorf("rooms: task evidence: one item exceeds the post bound")
		}
	}
	var out struct {
		Stored int `json:"stored"`
	}
	return c.call(ctx, http.MethodPost, taskEvidenceRoute, taskEvidenceRoute, room, "", in, maxReplyOverhead, &out)
}
