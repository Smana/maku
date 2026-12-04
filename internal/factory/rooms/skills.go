// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"context"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/skills"
)

const (
	skillsPinRoute = "/v1/skills/pin"
	maxSkillReply  = 16 << 10
)

// SkillPinRequest is one run's pin, read on the default branch when the factory started it.
type SkillPinRequest struct {
	RoomID     string     `json:"roomID"`
	RunID      string     `json:"runID"`
	Repository string     `json:"repository"`
	Role       string     `json:"role"`
	Pin        skills.Pin `json:"pin"`
}

// SkillPinResult is the pin the broker keeps for the run: the first it was given.
type SkillPinResult struct {
	Commit  string   `json:"commit"`
	Outcome string   `json:"outcome"`
	Offered []string `json:"offered"`
}

// PinSkills stores the run's pin on the broker and returns the one it keeps.
func (c *Client) PinSkills(ctx context.Context, in SkillPinRequest) (SkillPinResult, error) {
	if !envelope.ValidID(in.RoomID) || !envelope.ValidID(in.RunID) {
		return SkillPinResult{}, fmt.Errorf("rooms: pin skills: bad room or run id")
	}
	var out SkillPinResult
	if err := c.call(ctx, http.MethodPost, skillsPinRoute, skillsPinRoute, in.RoomID, "", in, maxSkillReply, &out); err != nil {
		return SkillPinResult{}, err
	}
	return out, nil
}
