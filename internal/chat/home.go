// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/Smana/maku/internal/summary"
)

// homePath is the broker's App Home read.
const homePath = "/api/chat/home"

// Home is one linked chat user's dashboard as /api/chat/home answers it: the needs waiting on them
// (at most 20; NeedsMore counts the rest), their open projects (at most 5), and their open rooms
// (at most 10), a restricted room or project as a stub (RestrictedCount counts all restricted rooms).
// An unlinked user is Linked false with both lists empty.
type Home struct {
	Linked bool `json:"linked"`
	// Login is the linked person's GitHub login, display only; "" when it cannot be read.
	Login     string        `json:"login,omitempty"`
	Needs     []HomeNeed    `json:"needs"`
	NeedsMore int           `json:"needsMore,omitempty"`
	Projects  []HomeProject `json:"projects,omitempty"`
	Rooms     []HomeRoom    `json:"rooms"`
	// RestrictedCount is every restricted room of the person's, whether or not its stub fit in Rooms.
	RestrictedCount int `json:"restrictedCount,omitempty"`
}

// HomeNeed is one needs/v1 item, its room's repository, and the chat thread its room is followed
// in (Channel and Thread, empty when the room has no binding). A restricted room contributes none.
type HomeNeed struct {
	summary.Need
	Repository string `json:"repository,omitempty"`
	Channel    string `json:"channel,omitempty"`
	Thread     string `json:"thread,omitempty"`
}

// HomeProject is one open project visible to the viewer; a Restricted one carries only ID and URL.
type HomeProject struct {
	ID               string `json:"id"`
	Title            string `json:"title,omitempty"`
	Repository       string `json:"repository,omitempty"`
	Done             int    `json:"done,omitempty"`
	Total            int    `json:"total,omitempty"`
	NeedsYou         int    `json:"needsYou,omitempty"`
	SpentMicroUSD    int64  `json:"spentMicroUSD,omitempty"`
	ApprovedMicroUSD int64  `json:"approvedMicroUSD,omitempty"`
	URL              string `json:"url"`
	Restricted       bool   `json:"restricted,omitempty"`
}

// HomeRoom is one open room; a Restricted one carries only Room and URL (Lock 3, v5 §2.2).
type HomeRoom struct {
	Room       string `json:"room"`
	Repository string `json:"repository,omitempty"`
	Title      string `json:"title,omitempty"`
	Phase      string `json:"phase,omitempty"`
	URL        string `json:"url"`
	Restricted bool   `json:"restricted,omitempty"`
}

// Home reads user's App Home. team, when set, is sent as the workspace: the broker refuses one that
// is not the caller's own.
func (b Broker) Home(ctx context.Context, team, user string) (Home, error) {
	q := url.Values{"user": {user}}
	if team != "" {
		q.Set("workspace", team)
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: homePath + "?" + q.Encode()})
	if err != nil {
		return Home{}, err
	}
	if status != http.StatusOK {
		return Home{}, routeError(homePath, status, raw)
	}
	var out Home
	if err := json.Unmarshal(raw, &out); err != nil {
		return Home{}, fmt.Errorf("chat: home decode: %w", err)
	}
	return out, nil
}
