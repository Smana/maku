// SPDX-License-Identifier: Apache-2.0

package mcpwire

// ToolAnnotations are MCP advisory hints for a tool entry (MCP 2025-06-18+).
type ToolAnnotations struct {
	ReadOnlyHint    *bool `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool `json:"openWorldHint,omitempty"`
}

// BoolPtr returns a pointer to b, for building ToolAnnotations literals.
func BoolPtr(b bool) *bool { return &b }

// BlockResult builds the three-part MCP tools/call result: the developer's Markdown block
// (audience: ["user"]), an optional one-sentence instruction for the assistant (audience:
// ["assistant"]), and structuredContent.
func BlockResult(block, agent string, data any, isError bool) map[string]any {
	content := []map[string]any{
		{
			"type": "text",
			"text": block,
			"annotations": map[string]any{
				"audience": []string{"user"},
			},
		},
	}
	if agent != "" {
		content = append(content, map[string]any{
			"type": "text",
			"text": agent,
			"annotations": map[string]any{
				"audience": []string{"assistant"},
			},
		})
	}
	res := map[string]any{
		"content": content,
	}
	if data != nil {
		res["structuredContent"] = data
	}
	if isError {
		res["isError"] = true
	}
	return res
}
