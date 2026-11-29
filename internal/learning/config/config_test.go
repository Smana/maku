// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/store"
)

func TestParseStrictAndRoleDefaults(t *testing.T) {
	cases := []struct {
		name     string
		role     string
		raw      string
		wantRole store.Role
		wantEnv  string
		wantAud  string
		wantErr  string
	}{
		{
			name:     "api defaults",
			role:     RoleAPI,
			raw:      `repositories: [acme/app]`,
			wantRole: store.RoleLearningAPI,
			wantEnv:  "LEARNING_API_DATABASE_URL",
			wantAud:  AudienceAPI,
		},
		{
			name:     "reflect defaults",
			role:     RoleReflect,
			raw:      `{}`,
			wantRole: store.RoleLearningReflect,
			wantEnv:  "LEARNING_REFLECT_DATABASE_URL",
			wantAud:  AudienceReflect,
		},
		{
			name:     "evaluate defaults",
			role:     RoleEvaluate,
			raw:      `{}`,
			wantRole: store.RoleLearningEvaluate,
			wantEnv:  "LEARNING_EVALUATE_DATABASE_URL",
			wantAud:  AudienceEvaluate,
		},
		{
			name:     "promote defaults",
			role:     RolePromote,
			raw:      `{}`,
			wantRole: store.RoleLearningPromote,
			wantEnv:  "LEARNING_PROMOTE_DATABASE_URL",
			wantAud:  AudiencePromote,
		},
		{
			name:     "retention defaults",
			role:     RoleRetention,
			raw:      `{}`,
			wantRole: store.RoleLearningRetention,
			wantEnv:  "LEARNING_RETENTION_DATABASE_URL",
		},
		{
			name:     "migrate defaults",
			role:     RoleMigrate,
			raw:      `{}`,
			wantRole: store.RoleLearningOwner,
			wantEnv:  "LEARNING_MIGRATION_DATABASE_URL",
		},
		{
			name:    "unknown field rejected",
			role:    RoleAPI,
			raw:     `unknownKey: true`,
			wantErr: "unknown field",
		},
		{
			name:    "plaintext broker URL refused",
			role:    RoleReflect,
			raw:     `broker: {url: "http://broker:8443"}`,
			wantErr: "must be an https:// URL",
		},
		{
			name:    "same judge and reflect model family refused",
			role:    RoleEvaluate,
			raw:     `models: {reflectFamily: anthropic, semanticJudgeFamily: anthropic}`,
			wantErr: "must differ",
		},
		{
			name:    "partial tls rejected",
			role:    RoleAPI,
			raw:     `tls: {certFile: /tls.crt}`,
			wantErr: "both certFile and keyFile",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Parse([]byte(tc.raw), tc.role)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Parse() err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse() unexpected error: %v", err)
			}
			gotRole, err := StoreRoleForSubcommand(tc.role)
			if err != nil || gotRole != tc.wantRole {
				t.Fatalf("StoreRoleForSubcommand(%s) = (%q, %v), want %q", tc.role, gotRole, err, tc.wantRole)
			}
			if cfg.Database.URLEnv != tc.wantEnv {
				t.Fatalf("URLEnv = %q, want %q", cfg.Database.URLEnv, tc.wantEnv)
			}
			if cfg.Auth.Audience != tc.wantAud {
				t.Fatalf("Audience = %q, want %q", cfg.Auth.Audience, tc.wantAud)
			}
		})
	}
}

func TestResolveDSNFromFileAndEnv(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "dsn")
	if err := os.WriteFile(p, []byte("postgres://learning_api:secret@db/rooms\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse([]byte("database:\n  urlFile: "+p+"\n"), RoleAPI)
	if err != nil {
		t.Fatal(err)
	}
	dsn, err := cfg.ResolveDSN(func(string) string { return "" })
	if err != nil || dsn != "postgres://learning_api:secret@db/rooms" {
		t.Fatalf("ResolveDSN file = (%q, %v)", dsn, err)
	}

	cfgEnv, err := Parse([]byte(`{}`), RoleEvaluate)
	if err != nil {
		t.Fatal(err)
	}
	dsnEnv, err := cfgEnv.ResolveDSN(func(k string) string {
		if k == "LEARNING_EVALUATE_DATABASE_URL" {
			return "postgres://learning_evaluate:pw@db/rooms"
		}
		return ""
	})
	if err != nil || dsnEnv != "postgres://learning_evaluate:pw@db/rooms" {
		t.Fatalf("ResolveDSN env = (%q, %v)", dsnEnv, err)
	}
}
