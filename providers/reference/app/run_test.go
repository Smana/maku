// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"testing"
)

func TestRunRequiresConfig(t *testing.T) {
	t.Setenv("PROVIDER_CONFIG", "")
	var out bytes.Buffer
	if err := Run(t.Context(), nil, &out); err == nil {
		t.Fatal("Run succeeded without PROVIDER_CONFIG, want error")
	}
}
