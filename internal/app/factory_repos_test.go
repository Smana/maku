// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/promote"
	"github.com/Smana/maku/internal/factory/skillremove"
)

func TestSkillRemoveGit(t *testing.T) {
	factoryGH, mergerGH := &forge.GitHub{}, &forge.GitHub{}
	c := &repoConns{by: map[string]repoConn{
		"o/separate": {gh: factoryGH, merger: mergerGH},
		"o/factory":  {gh: factoryGH, merger: forge.Absent{}},
		"o/empty":    {gh: nil, merger: forge.Absent{}},
	}}
	for _, tc := range []struct {
		name, repo string
		want       skillremove.Git
	}{
		{"the merger when connected", "o/separate", mergerGH},
		{"the factory App without a merger", "o/factory", factoryGH},
		{"no connection with no App", "o/empty", nil},
		{"an unlisted repository has no connection", "o/unknown", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := c.skillRemoveGit(tc.repo)
			if ok != (tc.want != nil) || got != tc.want {
				t.Fatalf("got (%v, %v), want %v", got, ok, tc.want)
			}
		})
	}
}

func TestSkillRemoverRefusesAnUnlistedRepository(t *testing.T) {
	r := skillRemover{conns: &repoConns{by: map[string]repoConn{}}}
	_, err := r.RemoveSkill(t.Context(), "o/unknown", "idle", 7, "")
	if !errors.Is(err, skillremove.ErrOff) {
		t.Fatalf("err %v, want ErrOff", err)
	}
}

// RP2.4: a promotion writes as writeGit's choice and names its login: the merger App when
// connected, else the factory App; none without a write connection or a login.
func TestRepoConnsPromotionWriterNamesItsLogin(t *testing.T) {
	factoryGH, mergerGH := &forge.GitHub{}, &forge.GitHub{}
	var typedNilGH *forge.GitHub
	c := &repoConns{by: map[string]repoConn{
		"o/separate": {gh: factoryGH, merger: mergerGH},
		"o/nologin":  {gh: factoryGH, merger: mergerGH},
		"o/absent":   {gh: factoryGH, merger: forge.Absent{}},
		"o/typednil": {gh: factoryGH, merger: typedNilGH},
		"o/empty":    {gh: nil, merger: forge.Absent{}},
	}}
	cfg := &config.Config{FactoryLogin: "factory[bot]", Repositories: []config.Repository{
		{Name: "o/separate", Merge: config.Merge{MergerLogin: "merger[bot]"}}, {Name: "o/nologin"}, {Name: "o/absent"},
		{Name: "o/typednil"}, {Name: "o/empty"}}}
	w := c.promotionWriter(cfg)
	for _, tc := range []struct {
		name, repo string
		want       promote.RepoGit
		login      string
	}{
		{"the merger App with its login when connected, whatever the case", "O/Separate", mergerGH, "merger[bot]"},
		{"the factory App without a merger", "o/absent", factoryGH, "factory[bot]"},
		{"the factory App when the merger is a typed-nil connection", "o/typednil", factoryGH, "factory[bot]"},
		{"none when the connected merger names no login", "o/nologin", nil, ""},
		{"none with no App", "o/empty", nil, ""},
		{"none for an unlisted repository", "o/unknown", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, login, ok := w(tc.repo)
			if ok != (tc.want != nil) || g != tc.want || login != tc.login {
				t.Fatalf("got (%v, %q, %v), want (%v, %q)", g, login, ok, tc.want, tc.login)
			}
		})
	}
	cfg.FactoryLogin = ""
	if _, _, ok := w("o/absent"); ok {
		t.Fatal("the factory App wrote with no factoryLogin")
	}
}

// A connected merger with no mergerLogin writes no promotion, and says so once per repository, so
// the operator finds why every promotion answers no_write_connection.
func TestRepoConnsPromotionWriterLogsAMissingMergerLoginOnce(t *testing.T) {
	var logs bytes.Buffer
	c := &repoConns{log: slog.New(slog.NewTextHandler(&logs, nil)), by: map[string]repoConn{
		"o/nologin": {gh: &forge.GitHub{}, merger: &forge.GitHub{}},
		"o/other":   {gh: &forge.GitHub{}, merger: &forge.GitHub{}},
	}}
	w := c.promotionWriter(&config.Config{FactoryLogin: "factory[bot]", Repositories: []config.Repository{{Name: "o/nologin"}, {Name: "o/other"}}})
	for range 3 {
		if _, _, ok := w("o/nologin"); ok {
			t.Fatal("a merger with no login wrote")
		}
	}
	_, _, _ = w("o/other")
	if n := strings.Count(logs.String(), "merger connected without mergerLogin"); n != 2 ||
		strings.Count(logs.String(), "repository=o/nologin") != 1 || strings.Count(logs.String(), "repository=o/other") != 1 {
		t.Fatalf("want one line per repository, got %d:\n%s", n, logs.String())
	}
}

// RP1: the recognizer reads a promotion's pull request with the repository's factory App, never
// the merger, and has none while the factory App is not connected.
func TestRepoConnsPromotionForgeIsTheFactoryApp(t *testing.T) {
	factoryGH, mergerGH := &forge.GitHub{}, &forge.GitHub{}
	c := &repoConns{by: map[string]repoConn{
		"o/both":  {gh: factoryGH, merger: mergerGH},
		"o/empty": {gh: nil, merger: mergerGH},
	}}
	for _, tc := range []struct {
		name, repo string
		want       promote.PRForge
	}{
		{"the factory App, whatever the case", "O/Both", factoryGH},
		{"none without the factory App", "o/empty", nil},
		{"none for an unlisted repository", "o/unknown", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, ok := c.promotionForge(tc.repo)
			if ok != (tc.want != nil) || f != tc.want {
				t.Fatalf("got (%v, %v), want %v", f, ok, tc.want)
			}
		})
	}
}

// #939: a connection that fails names the App by its role and id, never by a file's other content.
func TestAConnectionErrorNamesItsApp(t *testing.T) {
	id := filepath.Join(t.TempDir(), "app_id")
	if err := os.WriteFile(id, []byte("4242\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	junk := filepath.Join(t.TempDir(), "app_id")
	if err := os.WriteFile(junk, []byte("-----BEGIN KEY-----"), 0o600); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		id:             "the merger App (id 4242): the App is not installed on the repository",
		junk:           "the merger App: the App is not installed on the repository",
		id + ".absent": "the merger App: the App is not installed on the repository",
	} {
		err := appErr("merger", file, forge.ErrNotInstalled)
		if err.Error() != want || !errors.Is(err, forge.ErrNotInstalled) {
			t.Errorf("got %q, want %q", err, want)
		}
	}
	if appErr("merger", id, nil) != nil {
		t.Error("no error became one")
	}
	c := newRepoConns(slog.New(slog.DiscardHandler))
	cfg := &config.Config{GitHub: config.GitHub{AppIDFile: id, PrivateKeyFile: junk, MergerAppIDFile: id, MergerKeyFile: junk}}
	if _, err := c.connectGH(t.Context(), cfg, "acme/x"); err == nil || !strings.HasPrefix(err.Error(), "the factory App (id 4242): ") {
		t.Errorf("connectGH: %v", err)
	}
	if _, err := c.connectMerger(t.Context(), cfg, "acme/x"); err == nil || !strings.HasPrefix(err.Error(), "the merger App (id 4242): ") {
		t.Errorf("connectMerger: %v", err)
	}
}

// The metric was documented and never set: what a connection hears reaches it, by the repository's owner.
func TestAConnectionsAllowanceIsMeasured(t *testing.T) {
	c := newRepoConns(slog.New(slog.DiscardHandler))
	hear := c.options(&config.Config{}, "acme/api").Allowance
	hear(forge.Allowance{Resource: "core", Remaining: 1, Limit: 2}) // before the metrics exist
	var got []string
	c.allowance = func(owner, resource string, remaining, limit int64) {
		got = append(got, fmt.Sprintf("%s %s %d/%d", owner, resource, remaining, limit))
	}
	hear(forge.Allowance{Resource: "core", Remaining: 900, Limit: 5000})
	if !slices.Equal(got, []string{"acme core 900/5000"}) {
		t.Fatalf("measured %q", got)
	}
}
