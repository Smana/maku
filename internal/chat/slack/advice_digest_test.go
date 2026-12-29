// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// digestChannel is C03, which serves three repositories, at a time of the tests' own.
func digestChannel(t *testing.T, cfg *AdviceDigestConfig) (*appRig, func(time.Time) []post) {
	t.Helper()
	rig := newAppRig(t, Channel{Repositories: []string{"acme/web", "acme/api", "acme/docs"}, MaxCostUSD: 2, AdviceDigest: cfg})
	return rig, func(at time.Time) []post {
		before := len(rig.posts())
		rig.app.Now = func() time.Time { return at }
		rig.app.runDigestTick(t.Context())
		return rig.posts()[before:]
	}
}

var monday = time.Date(2026, 11, 23, 9, 0, 15, 0, time.UTC) // 09:00:15

func TestTheWeeklyLineNamesTheRepositories(t *testing.T) {
	rig, tick := digestChannel(t, &AdviceDigestConfig{Enabled: true, Cron: DefaultAdviceDigestCron})
	rig.broker.suggestions = map[string]bool{"acme/web": true, "acme/docs": true}
	if got := tick(monday.Add(-time.Minute)); len(got) != 0 {
		t.Fatalf("a minute early: %+v", got)
	}
	got := tick(monday)
	want := "*acme/web* has open suggestions for its maintainers. <https://rooms.example/policies/acme/web?tab=suggestions|See them>\n" +
		"*acme/docs* has open suggestions for its maintainers. <https://rooms.example/policies/acme/docs?tab=suggestions|See them>"
	if len(got) != 1 || got[0].channel != "C03" || got[0].thread != "" || got[0].text != want {
		t.Fatalf("posted %+v, want %q", got, want)
	}
	if again := tick(monday.Add(30 * time.Second)); len(again) != 0 {
		t.Errorf("twice in the same minute: %+v", again)
	}
	rig.broker.suggestions = nil
	if quiet := tick(monday.Add(7 * 24 * time.Hour)); len(quiet) != 0 {
		t.Errorf("a week with nothing open: %+v", quiet)
	}
}

func TestTheWeeklyLineIsOffUnlessTurnedOn(t *testing.T) {
	for name, cfg := range map[string]*AdviceDigestConfig{"not configured": nil, "not enabled": {Cron: DefaultAdviceDigestCron}} {
		rig, tick := digestChannel(t, cfg)
		rig.broker.suggestions = map[string]bool{"acme/web": true}
		if got := tick(monday); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestTheWeeklyLineTriesAgainWithinItsMinute(t *testing.T) {
	rig, tick := digestChannel(t, &AdviceDigestConfig{Enabled: true, Cron: DefaultAdviceDigestCron})
	rig.broker.suggestions = map[string]bool{"acme/web": true, "acme/docs": true}
	down := errors.New("down")
	rig.broker.suggestionErr = map[string]error{"acme/web": down, "acme/api": down, "acme/docs": down}
	if got := tick(monday); len(got) != 0 {
		t.Fatalf("with the broker down: %+v", got)
	}
	rig.broker.suggestionErr = map[string]error{"acme/web": down}
	rig.slack.failPosts = 1
	if got := tick(monday.Add(10 * time.Second)); len(got) != 0 {
		t.Fatalf("with Slack down: %+v", got)
	}
	// A repository that still cannot be read costs its own line, and brings no second message.
	if got := tick(monday.Add(20 * time.Second)); len(got) != 1 || strings.Contains(got[0].text, "acme/web") || !strings.Contains(got[0].text, "acme/docs") {
		t.Fatalf("with one repository unread: %+v", got)
	}
	if got := tick(monday.Add(30 * time.Second)); len(got) != 0 {
		t.Fatalf("a second message: %+v", got)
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
