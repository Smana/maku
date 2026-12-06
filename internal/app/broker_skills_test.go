// SPDX-License-Identifier: Apache-2.0

package app

import (
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/Smana/maku/internal/bridgeapi"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/store"
)

// D40: Find more exists only with human.skillRecommendations; its internal route only when enabled.
func TestFindMoreWiring(t *testing.T) {
	if got := findMore(config.Config{}); got != nil {
		t.Fatalf("no block = %+v, want nil: no Find more", got)
	}
	cfg := config.Config{Human: config.HumanConfig{SkillRecommendations: &config.SkillRecommendationsConfig{
		URL: "https://gateway.example/v1", APIKeyFile: "/keys/rec", DailyPasses: 5}}}
	got := findMore(cfg)
	if got == nil || got.Model == nil || got.Internal != nil || got.Daily != 5 {
		t.Fatalf("block = %+v, want the public route only, daily 5", got)
	}
	if m := got.Model; m.URL != "https://gateway.example/v1" || m.KeyFile != "/keys/rec" || m.Alias != config.DefaultRecModel ||
		m.HC == nil || m.HC.Timeout != 35*time.Second {
		t.Fatalf("model = %+v, want the configured route, the default alias and a 35 s client", m)
	}
	cfg.Human.SkillRecommendations.Internal = &config.PlanInternalConfig{Enabled: true, URL: "https://internal.example/v1", APIKeyFile: "/keys/int"}
	if got := findMore(cfg); got.Internal == nil || got.Internal.URL != "https://internal.example/v1" || got.Internal.KeyFile != "/keys/int" ||
		got.Internal.Alias != config.DefaultRecModel {
		t.Fatalf("internal = %+v", got.Internal)
	}
	cfg.Human.SkillRecommendations.Internal.Enabled = false
	if got := findMore(cfg); got.Internal != nil {
		t.Fatalf("a disabled internal route = %+v, want nil", got.Internal)
	}
}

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

// The factory's skill routes need their stores: an unset TaskEvidence 403s every evidence post.
func TestSkillStores(t *testing.T) {
	api := &bridgeapi.Server{}
	skillStores(api, &store.Store{}, fake.NewClientBuilder().Build(), "agent-system")
	if api.SkillPins == nil || api.TaskEvidence == nil || api.RoomRepository == nil {
		t.Fatalf("SkillPins = %v, TaskEvidence = %v, RoomRepository set %v, want all set", api.SkillPins, api.TaskEvidence, api.RoomRepository != nil)
	}
}
