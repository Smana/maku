// SPDX-License-Identifier: Apache-2.0

package app

import (
	"testing"

	"github.com/Smana/maku/internal/config"
)

// D33: only a local-mode broker reads the skills catalogue with its own factory token.
func TestLocalSkillReads(t *testing.T) {
	tok := "/var/run/secrets/maku/factory/token"
	if got := localSkillReads(config.Config{RoomTools: &config.RoomToolsConfig{ForgeReadTokenFile: tok}}); got != nil {
		t.Fatalf("OIDC = %+v, want nil: humans read with their own token", got)
	}
	local := config.Config{Human: config.HumanConfig{Mode: config.HumanModeLocal}}
	if got := localSkillReads(local); got == nil || got.TokenFile != "" {
		t.Fatalf("local, no token = %+v, want reads with no token file", got)
	}
	local.RoomTools = &config.RoomToolsConfig{ForgeReadTokenFile: tok}
	if got := localSkillReads(local); got == nil || got.TokenFile != tok {
		t.Fatalf("local = %+v, want the forge_read token", got)
	}
}
