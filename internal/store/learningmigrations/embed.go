// SPDX-License-Identifier: Apache-2.0

// Package learningmigrations holds the learning control plane's embedded SQL migrations (A2).
// They have their own linear history, ledger (learning.revisions), advisory lock, and owner role
// (learning_owner) so maku-broker migrate stays unchanged on installs without learning roles.
package learningmigrations

import (
	"embed"
	"io/fs"
	"sort"
	"strings"
)

// FS holds every learning migration SQL file.
//
//go:embed *.sql
var FS embed.FS

// File is one embedded learning migration.
type File struct {
	Name    string
	Version string
	Body    string
	NoTx    bool
}

// Files lists the embedded learning migrations in apply order.
func Files() ([]File, error) {
	names, err := fs.Glob(FS, "*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	out := make([]File, 0, len(names))
	for _, name := range names {
		body, err := fs.ReadFile(FS, name)
		if err != nil {
			return nil, err
		}
		out = append(out, File{
			Name:    name,
			Version: strings.SplitN(name, "_", 2)[0],
			Body:    string(body),
			NoTx:    strings.HasPrefix(string(body), "-- atlas:txmode none"),
		})
	}
	return out, nil
}
