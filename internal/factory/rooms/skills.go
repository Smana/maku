// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/skills"
)

const (
	skillsPinRoute     = "/v1/skills/pin"
	skillsStoppedRoute = "/v1/skills/stopped"
	maxSkillReply      = 16 << 10
	maxStoppedReply    = 32 << 10 // skills.MaxStopped names of at most 64 bytes, quoted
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

// StoppedSkills is the names of repository's stopped skills on the broker (D34): the scoper's brief
// leaves them out, as the broker's pin does. A reply that is not a list of at most
// skills.MaxStopped skill names is an error.
func (c *Client) StoppedSkills(ctx context.Context, repository string) ([]string, error) {
	if _, _, err := splitRepo(repository); err != nil {
		return nil, err
	}
	var out struct {
		Stopped []string `json:"stopped"`
	}
	q := "?" + url.Values{"repository": {repository}}.Encode()
	if err := c.call(ctx, http.MethodGet, skillsStoppedRoute, skillsStoppedRoute, "", q, nil, maxStoppedReply, &out); err != nil {
		return nil, err
	}
	if out.Stopped == nil || len(out.Stopped) > skills.MaxStopped {
		return nil, errors.New("rooms: the broker's stopped skills are not a bounded list")
	}
	for _, n := range out.Stopped {
		if !skills.ValidName(n) {
			return nil, errors.New("rooms: the broker's stopped skills hold a name that is not a skill's")
		}
	}
	return out.Stopped, nil
}
