// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/roomview"
)

// blockResult is an everyday tool's three-part MCP result: a Markdown block for the developer
// (audience: ["user"]), an optional one-sentence instruction for the agent (audience: ["assistant"]),
// and structuredContent.
type blockResult struct {
	state   roomview.BlockState
	block   string
	agent   string
	data    any
	isError bool
}

// otherWaitingCount returns how many other tasks are currently waiting on p, excluding excludeRoom.
// A failure to count returns 0 so the footer never fails a tool call (Speak human D12).
func (s *Server) otherWaitingCount(ctx context.Context, p authn.Principal, excludeRoom string) int {
	if !s.Needs || p.Sponsored {
		return 0
	}
	items, _, _, _, err := s.needsScan(ctx, p, needsFilter{})
	if err != nil {
		return 0
	}
	n := 0
	for _, it := range items {
		if it.Room != excludeRoom {
			n++
		}
	}
	return n
}
