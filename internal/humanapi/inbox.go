// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/summary"
)

const (
	inboxDescription = "Use to see what is waiting for the developer across their tasks."
	needsSurfaceTool = "tool"
)

type needsArgs struct {
	Since   string `json:"since"`
	Room    string `json:"room"`
	Repo    string `json:"repo"`
	Project string `json:"project"`
}

func (s *Server) needsServedTool(ctx context.Context, p authn.Principal, outcome string) {
	if s.Metrics != nil {
		s.Metrics.NeedsList(ctx, needsSurfaceTool, p.ID, outcome)
	}
}

var inboxInputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"since":{"type":"string","pattern":"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$"},"room":{"type":"string","pattern":"^[a-z2-7]{8}$"},"repo":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},"project":{"type":"string","minLength":1,"maxLength":512}}}`)

var needsOutputSchema = json.RawMessage(`{"type":"object","required":["apiVersion","items","cursor","access"],"properties":{"apiVersion":{"type":"string"},"cursor":{"type":"string"},"access":{"type":"string"},"unread":{"type":"array","items":{"type":"string"}},"restricted":{"type":"array","items":{"type":"object","required":["room","restricted","url"],"properties":{"room":{"type":"string"},"restricted":{"type":"boolean"},"url":{"type":"string"}}}},"items":{"type":"array","items":{"type":"object","required":["kind","id","what","url","room"],"properties":{"kind":{"type":"string"},"type":{"type":"string"},"act":{"type":"string"},"id":{"type":"string"},"what":{"type":"string"},"url":{"type":"string"},"room":{"type":"string"},"why":{"type":"string"},"issue":{"type":"integer"},"pr":{"type":"integer"},"deadline":{"type":"string"},"at":{"type":"string"},"author":{"type":"string"},"approve":{"type":"boolean"},"action":{"type":"object","required":["kind","label"],"properties":{"kind":{"type":"string"},"label":{"type":"string"},"url":{"type":"string"}}}}}}}}`)

func (s *Server) inboxToolEntry() mcpTool {
	return mcpTool{
		name:        mcpwire.Inbox,
		call:        s.inboxTool,
		description: inboxDescription,
		schema:      inboxInputSchema,
		output:      needsOutputSchema,
	}
}

// inboxTool is inbox (UX1): what is waiting for the developer across their tasks as needs/v1,
// falling back to rooms_list {mine: true} when human.needs.enabled is off or nothing is waiting.
func (s *Server) inboxTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a needsArgs
	bad := toolError("invalid_arguments: since is an RFC 3339 instant, as the answer's cursor is, and never in the future; " +
		"room is a room id; repo is owner/name; project is a project's id, owner/name#N or its umbrella issue's URL")
	if mcpwire.DecodeArgs(args, &a) != nil {
		return nil, bad
	}
	if (a.Room != "" && !envelope.ValidID(a.Room)) || (a.Repo != "" && !repositoryRE.MatchString(a.Repo)) || !projectSpelled(a.Project) {
		return nil, bad
	}
	var since time.Time
	if a.Since != "" {
		t, err := time.Parse(time.RFC3339, a.Since)
		if err != nil || t.After(s.now()) {
			s.needsServedTool(ctx, p, needsOutcomeRefused)
			return nil, bad
		}
		since = t
	}

	cursor := s.now().UTC().Truncate(time.Second).Format(time.RFC3339)

	if p.Sponsored || s.Needs {
		items, unread, restricted, access, err := s.needsScan(ctx, p, needsFilter{room: a.Room, repo: a.Repo, project: a.Project, roomScoped: p.Sponsored})
		if err != nil {
			s.needsServedTool(ctx, p, needsOutcomeError)
			return nil, err
		}
		outcome := needsOutcomeOK
		if len(unread) > 0 {
			outcome = needsOutcomeUnread
		}
		s.needsServedTool(ctx, p, outcome)
		items = newerThan(items, since)
		s.needsItems(items)
		env := needsEnvelope{
			APIVersion: needsVersion,
			Items:      items,
			Access:     access,
			Unread:     unread,
			Cursor:     cursor,
			Restricted: restricted,
		}
		if p.Sponsored {
			var text strings.Builder
			if err := roomview.Needs(&text, items, unread, s.viewOptions(false)); err != nil {
				return nil, err
			}
			text.WriteString(chatStubText(restricted))
			return viewResult{text: text.String(), data: env}, nil
		}
		return s.inboxBlockResult(items, env), nil
	}

	_, access, err := s.roomRows(ctx, p, &roomFilter{repo: a.Repo, mine: true, project: a.Project})
	if err != nil {
		return nil, err
	}
	return s.inboxBlockResult(nil, needsEnvelope{
		APIVersion: needsVersion,
		Items:      []summary.Need{},
		Access:     access,
		Cursor:     cursor,
	}), nil
}

func (s *Server) inboxBlockResult(items []summary.Need, env needsEnvelope) blockResult {
	now := s.now()
	inboxItems := make([]roomview.InboxItem, 0, len(items))
	for _, it := range items {
		var elapsed time.Duration
		if !it.At.IsZero() {
			if d := now.Sub(it.At); d > 0 {
				elapsed = d
			}
		}
		needText := it.What
		if needText == "" {
			needText = it.Kind
		}
		inboxItems = append(inboxItems, roomview.InboxItem{
			ID:      it.Room,
			Issue:   it.Issue,
			Need:    needText,
			Elapsed: elapsed,
		})
	}
	state := roomview.BlockRunning
	if len(inboxItems) > 0 {
		state = roomview.BlockNeedsYou
	}
	return blockResult{
		state: state,
		block: roomview.InboxBlock(inboxItems),
		data:  env,
	}
}
