// SPDX-License-Identifier: Apache-2.0

package repofiles

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Smana/maku/internal/factory/repopath"
)

func TestLintFindingCodes(t *testing.T) {
	validSteering := "# Go\n\n## Verify\n- `go test ./...` (CI: check)\n"
	validUpkeep := "# Doc drift\n\n## Verify\n- `task docs` (CI: check)\n"
	validChecks := "version: 1\nsteps:\n  - name: build\n    run: go build ./...\n    ci: check\n"

	cases := map[string]struct {
		files    map[string][]byte
		wantCode Code
	}{
		"clean full repo": {
			files: map[string][]byte{
				repopath.OldFile:                       []byte("factory: prod-0\nmergePolicies:\n  - name: docs\n    mode: shadow\n    allowedFiles: ['^docs/.*$']\nhardening:\n  minAuthorTrust: approved\n  protectedPaths:\n    - path: deploy/**\n      on: blocked\n"),
				ChecksPath:                             []byte(validChecks + "tests:\n  paths: [tests/]\n  select: ['tests/*.sh']\n  runner: [tests/run.sh]\n  run: tests/run.sh \"$@\"\n"),
				".github/agent-factory/steering/go.md": []byte(validSteering),
				".github/agent-factory/upkeep/docs.md": []byte(validUpkeep),
			},
			wantCode: "",
		},
		"yaml_invalid on fence": {
			files:    map[string][]byte{repopath.OldFile: []byte("factory: [\n")},
			wantCode: CodeYAMLInvalid,
		},
		"yaml_invalid on checks": {
			files:    map[string][]byte{ChecksPath: []byte("version: [\n")},
			wantCode: CodeYAMLInvalid,
		},
		"fence_invalid bad name": {
			files:    map[string][]byte{repopath.OldFile: []byte("factory: Not_Valid!\n")},
			wantCode: CodeFenceInvalid,
		},
		"classes_removed": {
			files:    map[string][]byte{repopath.OldFile: []byte("factory: prod-0\nclasses:\n  docs:\n    live: true\n")},
			wantCode: CodeClassesRemoved,
		},
		"merge_policy_invalid unknown key": {
			files:    map[string][]byte{repopath.OldFile: []byte("factory: prod-0\nmergePolicies:\n  - name: docs\n    mode: shadow\n    bogus: 1\n")},
			wantCode: CodeMergePolicyInvalid,
		},
		"hardening_invalid bad trust": {
			files:    map[string][]byte{repopath.OldFile: []byte("factory: prod-0\nhardening:\n  minAuthorTrust: blocked\n")},
			wantCode: CodeHardeningInvalid,
		},
		"a workflow block": {
			files:    map[string][]byte{repopath.File: []byte("factory: prod-0\nworkflow:\n  default: careful\n  testFirst: true\n  planGate: ask\n")},
			wantCode: "",
		},
		"workflow_invalid the platform's key": {
			files:    map[string][]byte{repopath.File: []byte("factory: prod-0\nworkflow:\n  budget: light\n")},
			wantCode: CodeWorkflowInvalid,
		},
		"releases beside a merge policy": {
			files:    map[string][]byte{repopath.File: []byte("factory: prod-0\nreleases: v*\nmergePolicies:\n  - name: docs\n    mode: shadow\n    allowedFiles: ['^docs/.*$']\n")},
			wantCode: "",
		},
		"releases_invalid a regular expression": {
			files:    map[string][]byte{repopath.File: []byte("factory: prod-0\nreleases: ^v.*$\n")},
			wantCode: CodeReleasesInvalid,
		},
		"checks_invalid step timeout over file": {
			files:    map[string][]byte{ChecksPath: []byte("version: 1\ntimeoutMinutes: 5\nsteps:\n  - name: build\n    run: go build ./...\n    ci: check\n    timeoutMinutes: 6\n")},
			wantCode: CodeChecksInvalid,
		},
		"tests_invalid absolute path": {
			files:    map[string][]byte{ChecksPath: []byte(validChecks + "tests:\n  paths: [/abs/path]\n  select: ['tests/*.sh']\n  runner: [tests/run.sh]\n  run: tests/run.sh\n")},
			wantCode: CodeTestsInvalid,
		},
		"steering_invalid missing verify": {
			files:    map[string][]byte{".github/agent-factory/steering/go.md": []byte("## Leave alone\n- vendor/\n")},
			wantCode: CodeSteeringInvalid,
		},
		"upkeep_invalid missing verify": {
			files:    map[string][]byte{".github/agent-factory/upkeep/docs.md": []byte("## Scope\n- docs/\n")},
			wantCode: CodeUpkeepInvalid,
		},
		"path_invalid steering filename": {
			files:    map[string][]byte{".github/agent-factory/steering/BAD_NAME.md": []byte(validSteering)},
			wantCode: CodePathInvalid,
		},
		"path_invalid upkeep extension": {
			files:    map[string][]byte{".github/agent-factory/upkeep/docs.txt": []byte(validUpkeep)},
			wantCode: CodePathInvalid,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := Lint(tc.files, nil)
			if tc.wantCode == "" {
				if len(got) != 0 {
					t.Fatalf("got findings %+v, want none", got)
				}
				return
			}
			if len(got) == 0 {
				t.Fatalf("got no findings, want code %q", tc.wantCode)
			}
			found := false
			for _, f := range got {
				if f.Code == tc.wantCode {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("findings %+v do not contain code %q", got, tc.wantCode)
			}
		})
	}
}

func TestDiff(t *testing.T) {
	baseChecks := []byte("version: 1\ndefinedBy: [mise.toml]\nsteps:\n  - {name: build, run: go build ./..., ci: check}\n  - {name: lint, run: task lint, ci: check}\n")
	headChecks := []byte("version: 1\ndefinedBy: [mise.toml, go.mod]\nsteps:\n  - {name: build, run: go build ./..., ci: check}\n  - {name: docs, run: task docs, ci: check}\n")

	t.Run("ownership moved, steering changed, checks changed", func(t *testing.T) {
		base := map[string][]byte{
			repopath.OldFile:                        []byte("factory: alpha\n"),
			ChecksPath:                              baseChecks,
			".github/agent-factory/steering/old.md": []byte("## Verify\n- x\n"),
		}
		head := map[string][]byte{
			repopath.OldFile:                        []byte("factory: beta\n"),
			ChecksPath:                              headChecks,
			".github/agent-factory/steering/new.md": []byte("## Verify\n- x\n"),
		}
		changes := Diff(base, head)
		want := map[ChangeKind]bool{
			ChangeOwnershipMoved:    false,
			ChangeSteeringAdded:     false,
			ChangeSteeringRemoved:   false,
			ChangeChecksStepRemoved: false,
			ChangeChecksStepAdded:   false,
			ChangeDefinedByWidened:  false,
		}
		for _, c := range changes {
			if _, ok := want[c.Kind]; ok {
				want[c.Kind] = true
			}
		}
		for k, seen := range want {
			if !seen {
				t.Errorf("missing change kind %q in %+v", k, changes)
			}
		}
	})

	t.Run("ownership gained and lost", func(t *testing.T) {
		gained := Diff(nil, map[string][]byte{repopath.OldFile: []byte("factory: prod\n")})
		if len(gained) != 1 || gained[0].Kind != ChangeOwnershipGained {
			t.Fatalf("gained = %+v, want ownership_gained", gained)
		}
		lost := Diff(map[string][]byte{repopath.OldFile: []byte("factory: prod\n")}, nil)
		if len(lost) != 1 || lost[0].Kind != ChangeOwnershipLost {
			t.Fatalf("lost = %+v, want ownership_lost", lost)
		}
	})
}

func TestDiffSaysWhatARepositoryPublishes(t *testing.T) {
	file := func(releases string) map[string][]byte {
		return map[string][]byte{repopath.File: []byte("factory: prod\n" + releases)}
	}
	for name, tc := range map[string]struct{ base, head, want string }{
		"nothing":              {"", "", ""},
		"the same":             {"releases: v*\n", "releases: \"v*\"\n", ""},
		"releases from now on": {"", "releases: v*\n", `publishes releases: the tags that match "v*"`},
		"others":               {"releases: v*\n", "releases: maku-*\n", `publishes releases: the tags that match "maku-*", no longer "v*"`},
		"none any more":        {"releases: v*\n", "", "publishes no releases any more"},
		"a fault is Lint's":    {"releases: v*\n", "releases: ^v\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			changes := Diff(file(tc.base), file(tc.head))
			if tc.want == "" && len(changes) == 0 {
				return
			}
			if len(changes) != 1 || changes[0] != (Change{Path: repopath.File, Kind: ChangeReleases, Message: tc.want}) {
				t.Fatalf("changes %+v, want %q", changes, tc.want)
			}
		})
	}
}

func TestCollectDirAndIsFactoryPath(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(repopath.OldFile, "factory: prod\n")
	mustWrite(".github/agent-factory/steering/go.md", "## Verify\n- go test\n")
	mustWrite(".github/agent-factory/upkeep/docs.md", "## Verify\n- task docs\n")
	mustWrite("README.md", "ignored\n")

	got, err := CollectDir(dir)
	if err != nil {
		t.Fatalf("CollectDir: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("CollectDir returned %d files, want 3: %v", len(got), got)
	}
	for p := range got {
		if !IsFactoryPath(p) {
			t.Errorf("IsFactoryPath(%q) = false, want true", p)
		}
	}
	if IsFactoryPath("README.md") {
		t.Errorf("IsFactoryPath(README.md) = true, want false")
	}
}
