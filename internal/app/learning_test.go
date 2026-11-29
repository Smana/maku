// SPDX-License-Identifier: Apache-2.0

package app

import (
	"log/slog"
	"strings"
	"testing"
)

func TestRunLearningValidation(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	cases := []struct {
		name    string
		args    []string
		env     map[string]string
		wantErr string
	}{
		{name: "no subcommand", args: nil, wantErr: "expected subcommand"},
		{name: "unknown subcommand", args: []string{"bogus"}, wantErr: "unknown learning role"},
		{name: "api missing its own DSN env", args: []string{"api"}, wantErr: "LEARNING_API_DATABASE_URL is empty"},
		{name: "reflect missing its own DSN env", args: []string{"reflect"}, wantErr: "LEARNING_REFLECT_DATABASE_URL is empty"},
		{name: "evaluate missing its own DSN env", args: []string{"evaluate"}, wantErr: "LEARNING_EVALUATE_DATABASE_URL is empty"},
		{name: "promote missing its own DSN env", args: []string{"promote"}, wantErr: "LEARNING_PROMOTE_DATABASE_URL is empty"},
		{name: "retention missing its own DSN env", args: []string{"retention"}, wantErr: "LEARNING_RETENTION_DATABASE_URL is empty"},
		{name: "migrate missing its own DSN env", args: []string{"migrate"}, wantErr: "LEARNING_MIGRATION_DATABASE_URL is empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := RunLearning(t.Context(), log, tc.args, func(k string) string { return tc.env[k] })
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("RunLearning(%v) err = %v, want substring %q", tc.args, err, tc.wantErr)
			}
		})
	}
}
