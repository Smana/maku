// SPDX-License-Identifier: Apache-2.0

package fence

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestCapabilityIDs(t *testing.T) {
	t.Run("absent returns empty slice", func(t *testing.T) {
		ids, err := CapabilityIDs([]byte("factory: production\n"))
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(ids) != 0 {
			t.Fatalf("ids = %v, want empty", ids)
		}
	})

	t.Run("valid list", func(t *testing.T) {
		raw := []byte("factory: production\ncapabilities:\n  - payments-health-v1\n  - billing-health-v2\n")
		ids, err := CapabilityIDs(raw)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := []string{"payments-health-v1", "billing-health-v2"}
		if !slices.Equal(ids, want) {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
		if owner, err := Parse(raw); err != nil || owner != "production" {
			t.Fatalf("Parse = (%q, %v), want (production, nil)", owner, err)
		}
	})

	tooMany := "factory: production\ncapabilities:\n"
	for i := 1; i <= 33; i++ {
		tooMany += fmt.Sprintf("  - cap-%d-v1\n", i)
	}

	cases := map[string][]byte{
		"duplicate id":      []byte("factory: production\ncapabilities:\n  - payments-health-v1\n  - payments-health-v1\n"),
		"duplicate key":     []byte("factory: production\ncapabilities:\n  - a-v1\ncapabilities:\n  - b-v1\n"),
		"wrong case key":    []byte("factory: production\nCapabilities:\n  - a-v1\n"),
		"object value":      []byte("factory: production\ncapabilities:\n  payments-health-v1: true\n"),
		"null value":        []byte("factory: production\ncapabilities: null\n"),
		"empty list":        []byte("factory: production\ncapabilities: []\n"),
		"empty string item": []byte("factory: production\ncapabilities:\n  - \"\"\n"),
		"unversioned item":  []byte("factory: production\ncapabilities:\n  - payments-health\n"),
		"zero version":      []byte("factory: production\ncapabilities:\n  - payments-health-v0\n"),
		"33rd entry":        []byte(tooMany),
		"over 256 KiB":      []byte("factory: production\n# " + strings.Repeat("a", 256<<10) + "\n"),
	}

	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if ids, err := CapabilityIDs(raw); err == nil {
				t.Fatalf("CapabilityIDs succeeded with %v, want error", ids)
			}
		})
	}
}
