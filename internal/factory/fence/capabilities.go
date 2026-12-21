// SPDX-License-Identifier: Apache-2.0

package fence

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	yamlv3 "go.yaml.in/yaml/v3"

	"github.com/Smana/maku/internal/capwire"
)

// CapabilityIDs parses and strictly validates the top-level capabilities opt-in list from raw
// .github/agent-factory.yaml bytes. Absent returns an empty slice and nil error.
// Duplicate keys, wrong casing, non-string items, duplicates, >32 entries, or files >256 KiB fail.
func CapabilityIDs(raw []byte) ([]string, error) {
	if len(raw) > capwire.MaxFileBytes {
		return nil, fmt.Errorf("fence: capabilities file exceeds %d bytes", capwire.MaxFileBytes)
	}
	var doc yamlv3.Node
	if err := yamlv3.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("fence: not YAML: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	root := doc.Content[0]
	if root.Kind != yamlv3.MappingNode {
		return nil, errors.New("fence: expected a YAML mapping")
	}

	var capNode *yamlv3.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		k := root.Content[i].Value
		if k == "capabilities" {
			if capNode != nil {
				return nil, errors.New("fence: capabilities is written twice")
			}
			capNode = root.Content[i+1]
		} else if bytes.EqualFold([]byte(k), []byte("capabilities")) {
			return nil, fmt.Errorf("fence: %q must be spelled capabilities", k)
		}
	}
	if capNode == nil {
		return nil, nil
	}
	if capNode.Kind != yamlv3.SequenceNode {
		return nil, errors.New("fence: capabilities must be a list of versioned capability IDs")
	}
	if len(capNode.Content) == 0 {
		return nil, errors.New("fence: capabilities must list 1 to 32 IDs (omit the key if none)")
	}
	if len(capNode.Content) > capwire.MaxRepoCapabilities {
		return nil, fmt.Errorf("fence: capabilities lists %d entries, at most %d", len(capNode.Content), capwire.MaxRepoCapabilities)
	}

	seen := make(map[string]bool, len(capNode.Content))
	ids := make([]string, 0, len(capNode.Content))
	for i, item := range capNode.Content {
		if item.Kind != yamlv3.ScalarNode || item.Tag != "!!str" {
			return nil, fmt.Errorf("fence: capabilities[%d] must be a string ID", i)
		}
		id := item.Value
		if !capwire.ValidID(id) {
			return nil, fmt.Errorf("fence: capabilities[%d] %q is not a versioned capability ID (expected <name>-v<N>)", i, id)
		}
		if seen[id] {
			return nil, fmt.Errorf("fence: capability %q is listed twice", id)
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}

// EqualCapabilityIDs reports whether two capability opt-in lists contain the same IDs in order.
func EqualCapabilityIDs(a, b []string) bool {
	return slices.Equal(a, b)
}
