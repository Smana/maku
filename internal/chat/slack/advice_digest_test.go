// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/chat"
)

func TestAdviceDigestWeeklyScheduleDedupAndQuietSkip(t *testing.T) {
	now := time.Date(2026, 11, 23, 9, 0, 15, 0, time.UTC) // Monday 09:00:15 UTC
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/maku", "Smana/quiet"},
		MaxCostUSD:   2,
		AdviceDigest: &AdviceDigestConfig{
			Enabled: true,
			Cron:    DefaultAdviceDigestCron,
		},
	})
	rig.broker.adviceDigests = map[string]chat.AdviceDigest{
		"Smana/maku": {
			Repository:  "Smana/maku",
			Days:        7,
			Answers:     map[string]int{"off_course": 3, "not_done": 1},
			TipsOffered: 4,
			TipsUsed:    2,
			FixesSent:   1,
		},
		"Smana/quiet": {
			Repository: "Smana/quiet",
			Days:       7,
			Answers:    map[string]int{},
		},
	}

	// Non-matching minute posts nothing.
	rig.app.Now = func() time.Time { return now.Add(-time.Minute) }
	rig.app.runDigestTick(t.Context())
	if len(rig.posts()) != 0 {
		t.Fatalf("non-matching minute posted: %+v", rig.posts())
	}

	// Matching minute fires once; second tick in the same minute is deduplicated.
	rig.app.Now = func() time.Time { return now }
	rig.app.runDigestTick(t.Context())
	rig.app.Now = func() time.Time { return now.Add(30 * time.Second) }
	rig.app.runDigestTick(t.Context())
	posts := rig.posts()
	if len(posts) != 1 {
		t.Fatalf("posts = %d, want 1", len(posts))
	}
	p := posts[0]
	if p.channel != "C03" || p.thread != "" || len(p.blocks) == 0 {
		t.Fatalf("unexpected post target/blocks: %+v", p)
	}
	blocksStr := string(p.blocks)
	for _, want := range []string{"Weekly recommendations digest (7d)", "Smana/maku", "off course: 3", "not really done: 1", "tips 4 offered / 2 used", "1 fixes sent"} {
		if !strings.Contains(blocksStr, want) {
			t.Errorf("digest blocks missing %q: %s", want, blocksStr)
		}
	}
	if strings.Contains(blocksStr, "Smana/quiet") {
		t.Errorf("quiet repo should be omitted from digest: %s", blocksStr)
	}

	// Next Monday with zero activity across all repos skips posting.
	rig.app.Now = func() time.Time { return now.Add(7 * 24 * time.Hour) }
	rig.broker.adviceDigests = map[string]chat.AdviceDigest{
		"Smana/maku":  {Repository: "Smana/maku", Days: 7, Answers: map[string]int{}},
		"Smana/quiet": {Repository: "Smana/quiet", Days: 7, Answers: map[string]int{}},
	}
	rig.app.runDigestTick(t.Context())
	if len(rig.posts()) != 1 {
		t.Fatalf("quiet week should not post: %+v", rig.posts())
	}
}

func TestAdviceDigestOffByDefault(t *testing.T) {
	now := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/maku"},
		MaxCostUSD:   2,
		// AdviceDigest omitted -> off by default.
	})
	rig.broker.adviceDigests = map[string]chat.AdviceDigest{
		"Smana/maku": {Repository: "Smana/maku", Days: 7, Answers: map[string]int{"off_course": 5}, TipsOffered: 5},
	}
	rig.app.Now = func() time.Time { return now }
	rig.app.runDigestTick(t.Context())
	if len(rig.posts()) != 0 {
		t.Fatalf("disabled digest posted: %+v", rig.posts())
	}
}

func TestAdviceDigestConfigValidation(t *testing.T) {
	base := `teamID: T01ABC
botUserIDFile: /u
botTokenFile: /t
appTokenFile: /a
webhookKeyFile: /w
brokerURL: https://broker.example
roomsURL: https://rooms.example
channels:
  C03:
    repositories: [Smana/maku]
    maxCostUSD: 2
`
	writeCfg := func(t *testing.T, extra string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "cfg.yaml")
		if err := os.WriteFile(p, []byte(base+extra), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// Enabled without cron defaults to DefaultAdviceDigestCron.
	cfg, err := LoadConfig(writeCfg(t, "    adviceDigest:\n      enabled: true\n"))
	if err != nil {
		t.Fatalf("valid adviceDigest failed: %v", err)
	}
	if cfg.Channels["C03"].AdviceDigest.Cron != DefaultAdviceDigestCron {
		t.Errorf("cron = %q, want %q", cfg.Channels["C03"].AdviceDigest.Cron, DefaultAdviceDigestCron)
	}

	// Invalid cron fails strict validation.
	if _, err := LoadConfig(writeCfg(t, "    adviceDigest:\n      enabled: true\n      cron: bad-cron\n")); err == nil || !strings.Contains(err.Error(), "adviceDigest: cron") {
		t.Errorf("bad cron: %v", err)
	}

	// Invalid repository fails strict validation.
	if _, err := LoadConfig(writeCfg(t, "    adviceDigest:\n      enabled: true\n      repositories: [not-a-repo]\n")); err == nil || !strings.Contains(err.Error(), "adviceDigest: repository") {
		t.Errorf("bad repo: %v", err)
	}

	// Non-bool enabled fails shape check.
	if _, err := LoadConfig(writeCfg(t, "    adviceDigest:\n      enabled: \"yes\"\n")); err == nil || !strings.Contains(err.Error(), "enabled must be true or false") {
		t.Errorf("non-bool enabled: %v", err)
	}
}
