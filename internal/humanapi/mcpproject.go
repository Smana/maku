// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/roomview"
)

const projectDescription = "List open projects or inspect one project: what needs you, its steps in order, and why each issue stands where it does."

var projectInputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"project":{"type":"string","minLength":1,"maxLength":512,"description":"a project's 8-character id, owner/name#N, or umbrella issue URL; omit to list projects"},"closed":{"type":"boolean","description":"include closed projects when listing"}}}`)

type projectToolArgs struct {
	Project string `json:"project"`
	Closed  bool   `json:"closed"`
}

type projectListResult struct {
	Projects  []projectwire.Row `json:"projects"`
	Access    string            `json:"access"`
	Untrusted bool              `json:"untrusted"`
}

type projectDetailResult struct {
	projectwire.View
	Access    string `json:"access"`
	Untrusted bool   `json:"untrusted"`
}

func (s *Server) projectToolEntry() mcpTool {
	return mcpTool{
		name:        mcpwire.Project,
		call:        s.projectTool,
		description: projectDescription,
		schema:      projectInputSchema,
	}
}

// resolveProject resolves a project selector (id, owner/name#N, or umbrella URL) for a human
// caller and returns the per-viewer filtered project/v1 view. Missing, unreadable, sponsored,
// unverified, and switched-off projects all return errProjectUnknown so existence is never leaked.
func (s *Server) resolveProject(ctx context.Context, p authn.Principal, spelled string) (projectwire.View, string, error) {
	id, err := s.handoffProjectID(ctx, p, spelled)
	if err != nil {
		return projectwire.View{}, "", err
	}
	view, access, err := s.projectFor(ctx, id, p)
	switch {
	case errors.Is(err, errProjectsUnavailable):
		return projectwire.View{}, "", errProjectUnavailable
	case err != nil:
		return projectwire.View{}, "", errProjectUnknown
	}
	return view, access, nil
}

// projectTool serves the read-only MCP `project` tool (D14): with no project argument it lists
// visible projects; with a selector it returns the consolidated project/v1 detail block.
func (s *Server) projectTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	if p.Sponsored {
		return nil, errProjectUnknown
	}
	var a projectToolArgs
	bad := toolError("invalid_arguments: project is a project's id, owner/name#N or its umbrella issue's URL; closed is a boolean")
	if mcpwire.DecodeArgs(args, &a) != nil {
		return nil, bad
	}
	if a.Project != "" {
		view, access, err := s.resolveProject(ctx, p, a.Project)
		if err != nil {
			return nil, err
		}
		var text strings.Builder
		if err := roomview.ProjectDetail(&text, view, s.viewOptions(false)); err != nil {
			return nil, err
		}
		view.Groups = nil // the steps hold the same members
		state := roomview.BlockRunning
		switch {
		case view.State == factoryv1.ProjectClosed:
			state = roomview.BlockFinished
		case view.NeedsYou > 0:
			state = roomview.BlockNeedsYou
		}
		return blockResult{
			state: state,
			block: strings.TrimRight(text.String(), "\n"),
			data: projectDetailResult{
				View:      view,
				Access:    access,
				Untrusted: true,
			},
		}, nil
	}

	rows := []projectwire.Row{}
	access := accessOK
	if s.Projects != nil {
		var err error
		rows, access, err = s.projectIndex(ctx, p, a.Closed)
		if err != nil {
			return nil, errProjectUnavailable
		}
	}
	var text strings.Builder
	if err := roomview.Projects(&text, rows, s.viewOptions(false)); err != nil {
		return nil, err
	}
	state := roomview.BlockRunning
	for _, r := range rows {
		if r.NeedsYou > 0 {
			state = roomview.BlockNeedsYou
			break
		}
	}
	return blockResult{
		state: state,
		block: strings.TrimRight(text.String(), "\n"),
		data: projectListResult{
			Projects:  rows,
			Access:    access,
			Untrusted: true,
		},
	}, nil
}
