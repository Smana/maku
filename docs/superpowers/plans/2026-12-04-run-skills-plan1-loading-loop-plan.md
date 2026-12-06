# Skills for task runs, plan 1: the loading loop — implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An implementer, tester or reviewer run is offered the repository's marked skills from the default branch's pinned commit, sees their names and descriptions in its rules, loads one through the broker's `skill_load` tool, and runs its scripts from a read-only copy; the room shows the pin and each load; nothing is released until the owner's go after trial 1.

**Architecture:** At run creation the factory's reconciler reads `.agents/skills/` at the default branch's head with its GitHub App (`internal/factory/skillpin`, validated by the Kubernetes-free `internal/skills`), and posts the pin, `SKILL.md` texts included, to a new broker system route, which stores it per run, appends `skills_pinned` to the room, and answers the offered names. The claim carries the pinned commit in one CREATE-only annotation, so `:8090` serves `skill_list` (harness-only) and `skill_load` (the model's) to that run alone. The shared bootstrap calls `skill_list` before the agent starts, extracts every file but `SKILL.md` at the pinned commit from its own clone into read-only `/workspace/skills/<name>/`, checks each against the pin's SHA-256, and appends the list to the rules both harnesses receive.

**Tech Stack:** Go 1.26 (stdlib `testing`, testcontainers Postgres for `internal/store`), PostgreSQL with Atlas migrations, go-github v92, OpenTelemetry metrics, Python 3 (`unittest`) in the harness images, Helm and bash for the demo.

**Spec:** [`docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md`](../specs/2026-12-04-skills-for-task-runs-design.md). Read it first: this plan implements its plan 1 row. Where this plan departs from the spec, the departure is named in [Departures from the spec](#departures-from-the-spec) and the spec is amended in Task 15.

## Global Constraints

- Every `.go` file starts with `// SPDX-License-Identifier: Apache-2.0` (`task check` step `spdx`).
- `task check` exits 0 before every commit; lint only through `task lint`, never a bare `golangci-lint run`.
- Tests: TDD, table-driven `t.Run`, stdlib `testing` only, hand-written fakes of the consumer's interface; `internal/store` alone uses testcontainers Postgres; `-race` always.
- `ctx context.Context` first on every function that does I/O; errors wrap with `%w`; `log/slog` injected; no `fmt.Print*`; no `time.Sleep` outside tests; no `http.DefaultClient`.
- SQL only in `internal/store`, parameterised. A migration never gives `rooms_broker` `UPDATE` or `DELETE`, never disables RLS. Re-hash with `atlas migrate hash --dir file://internal/store/migrations`.
- `internal/skills` imports no Kubernetes package and nothing under `internal/factory`.
- Skill text never appears in a room event, a log line, a span, a metric label or an error message. Events carry names, commits and refusal codes only.
- No metric label carries a skill name. Broker instruments are created as `rooms_*` and served as `maku_rooms_*`; factory instruments as `agent_factory_*`, served as `maku_factory_*`.
- Limits (spec D10), verbatim: `SKILL.md` 32 KiB; 64 files including `SKILL.md`; 256 KiB per file; 1 MiB per skill; text files only, no binaries, bytecode, archives or symlinks; no control or invisible characters (tab and newline allowed); `allowed-tools` ignored; at most 20 offered per role (D9); description 1 to 512 bytes (D9).
- Roles (D5): `implementer`, `tester`, `reviewer` only; personas `triager`, `scoper`, `judge`, `publisher` never get skills.
- Names (D27): message kinds `skills_pinned` and `skill_loaded`; metrics `rooms_skill_pins_total`, `rooms_skill_loads_total`; pull-request footer `Agent-Skills`; hold reason `skill_path`.
- Reader docs: never the words "harness profile", "capability profile", "egress profile" or "trio" in prose (`hack/vocabulary.sh`); no per-row status tag on a reader page; relative links must resolve (`hack/docs.sh`).
- Commit messages and PR text in English, no co-author line, no "Generated with" line.
- Nothing is tagged or released by this plan (D4, D21).

## Departures from the spec

Found while reading the code on `main` at `e747da7a`. Task 15 writes them into the spec.

| Spec says | This plan does | Why |
|---|---|---|
| The broker asks the factory for the pin (`POST /v1/skills/pin` and `/v1/skills/text` on the factory, D8) | The factory's reconciler reads the skills when it starts the run and posts the pin to the broker's system API (`POST /v1/skills/pin` on `:8443`) | The factory admits a system caller only through `api.systemIssuer` (`internal/app/factory.go:628-647`), which no demo and no default install sets, so a broker-to-factory call would fail exactly where trial 1 runs. The factory-to-broker direction is configured everywhere: lessons recall uses it (`internal/factory/reconciler/lessons.go:251`). The pin is still read by the factory, once per run, at run creation |
| "Skill text is never stored" | Each offered `SKILL.md` is stored with its run's pin (`skill_pin_entries.text`) and purged with the room | Serving `skill_load` from the pin needs the text; storing it per run makes a load independent of the factory and of GitHub, and the room's retention removes it |
| The bootstrap is told the list by `skill_list`, then writes the rules block | Same, plus `skill_list` and `skill_load` are listed only to a run whose claim carries `agents.ogenki.io/skills: <commit>` | A run with no skill sees no new tool |
| No change to the claim or the pod layout | One CREATE-only annotation on the claim; `platform__skill_load` joins the bridge's read-only MCP list (`internal/runctl/pod.go:114`) | Without the read-only entry every `skill_load` call is classed `mcp.write` and waits for a human approval. cloud-native-ref's composition must mirror the read-only entry for its runtime; the run controller in this repository covers the demo |
| OpenCode needs nothing beyond its `skill` deny | `external_directory` is allowed for `/workspace/skills/**` on implementer, tester and reviewer | `BASE_DENY_RULES` denies every external directory (`images/maku-opencode/role_config.py:22`), which would keep OpenCode from reading the extracted files |
| Broker `skills.pinTimeout`, factory `skills.cacheEntries` configuration | Constants: the reconciler bounds the read and the post at 10 s; the factory caches 256 validated skills | Nothing for an operator to tune before trial 1 shows a need |
| No metric label carries a repository | `maku_factory_skill_reads_total` carries `repository`, like every factory family (`fmetrics.repoOf`); the broker's two families carry `outcome` only | The factory's convention; repository values are bounded by its config |
| Factory outcomes `ok`, `empty`, `error` | `pinned`, `empty`, `unavailable`, the pin's own outcomes | One vocabulary from read to room |
| — | A secret found by the broker's redactor in an offered `SKILL.md` refuses that skill with `secret_found` | The security rule: nothing unredacted is stored |
| — | `Agent-Skills` lists the skills *offered*, from `/workspace/.agent-skills` | The bootstrap knows what was offered; loads are in the room |

## File structure

| File | Responsibility |
|---|---|
| `internal/skills/skills.go` (new) | Limits, refusal codes, roles, frontmatter parse, text check, `Pin` types and `Pin.Validate` |
| `internal/skills/skills_test.go` (new) | Table tests for the above |
| `internal/factory/upkeep/prompt.go` | `ValidateSkill` reuses `skills.CheckText` |
| `internal/factory/forge/forge.go`, `github.go` | `TreeEntry`; `SubtreeSHA`, `Tree`, `Blob` |
| `internal/factory/forge/skills_test.go` (new) | The three reads against an `httptest` mux |
| `internal/factory/skillpin/skillpin.go` (new) | `Reader.Pin`: head, tree, per-skill validation cached by tree SHA, role filter, cap |
| `internal/factory/skillpin/skillpin_test.go` (new) | Fake `Source`; offered, refused, unmarked, cap, cache |
| `internal/envelope/skill.go` (new) | `KindSkillsPinned`, `KindSkillLoaded`, `SkillRecord` and its `Validate` |
| `internal/envelope/payloads.go` | `MessagePayload.Skill` |
| `internal/store/migrations/20261212120000_run_skills.sql` (new), `atlas.sum` | `skill_pins`, `skill_pin_entries`, `skill_loads`, grants, RLS, retention |
| `internal/store/skills.go` (new), `skills_test.go` (new) | `PinSkills`, `SkillPin`, `SkillText`, `RecordSkillLoad` |
| `internal/store/retention.go` | `skill_pins` in the per-room purge |
| `internal/metrics/metrics.go`, `metrics_test.go` | `SkillPin`, `SkillLoad` |
| `internal/factory/fmetrics/fmetrics.go`, `fmetrics_test.go` | `SkillRead` |
| `internal/bridgeapi/skills.go` (new), `skills_test.go` (new), `server.go` | `POST /v1/skills/pin` |
| `internal/factory/rooms/skills.go` (new), `skills_test.go` (new) | `Client.PinSkills` |
| `internal/runwatch/run.go` | `SkillsAnnotation`, `Run.SkillsCommit` |
| `internal/factory/runs/runs.go` | `AnnSkills`, `Spec.SkillsCommit`, CREATE-only |
| `internal/factory/reconciler/skills.go` (new), `skills_test.go` (new), `implement.go`, `reconciler.go`, `reconciler_test.go` | `pinSkills` in `startRun`; the two interfaces; `metrics.SkillRead` |
| `internal/app/factory.go`, `internal/app/broker.go`, `internal/app/mcp.go` | Wiring |
| `internal/mcp/skills.go` (new), `skills_test.go` (new) | `skill_list`, `skill_load` |
| `internal/runctl/pod.go`, `roomtools_test.go` | `platform__skill_load` read-only |
| `internal/factory/reconciler/arm.go`, `select.go`, `merge.go`, `internal/factory/reasons/reasons.go`, `internal/factory/policyview/timeline.go`, `internal/summary/waiting.go`, `web/src/reasons.ts` (generated), `internal/humanapi/ui/dist/` (built) | `skill_path` hold |
| `images/maku-harness/skills_boot.py` (new), `tests/test_skills_boot.py` (new), `agent_run.py`, `pr_footer.py`, `tests/test_pr_footer.py`, `Dockerfile`; `images/maku-opencode/Dockerfile` | Extraction, rules block, footer |
| `images/maku-opencode/role_config.py`, `tests/test_role_config.py` | `skill` stays denied; `/workspace/skills/**` readable |
| `images/maku-harness/tests/test_no_project_skills.py` (new) | OpenHands loads no working-tree skill |
| `hack/demo/up.sh`, `hack/demo/lib.sh`, `hack/demo/lib_test.sh` | The demo pins `maku-opencode` too |
| `website/content/docs/use/skills.md` (new), `reference/metrics.md`, `reference/event-envelope.md`, `concepts/factory.md`, `use/_index.md` | Reader docs |
| `docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md` | Departures; trial results |

---

### Task 1: `internal/skills`, the shared rules

**Files:**
- Create: `internal/skills/skills.go`, `internal/skills/skills_test.go`
- Modify: `internal/factory/upkeep/prompt.go:122-140`

**Interfaces:**
- Produces: constants `Dir`, `SkillFile`, `RolesKey`, `MaxSkillMD`, `MaxFiles`, `MaxFileBytes`, `MaxSkillBytes`, `MaxOffered`, `MaxDescription`; refusal codes `RefusedSkillMD`, `RefusedFiles`, `RefusedFile`, `RefusedSize`, `RefusedNotText`, `RefusedInvisible`, `RefusedNotAFile`, `RefusedType`, `RefusedFrontmatter`, `RefusedRoles`, `RefusedOverLimit`, `RefusedSecret`, slice `Refusals`; outcomes `OutcomePinned`, `OutcomeEmpty`, `OutcomeUnavailable`; `RunRoles []string`; `ForRun(role, persona string) bool`; `ValidName(string) bool`; `ValidCommit(string) bool`; `CleanPath(string) bool`; `RefusedName(path string) bool`; `CheckText([]byte) string`; `SHA256Hex([]byte) string`; `type Frontmatter struct{ Name, Description string; Roles []string }`; `Parse(text string) (Frontmatter, error)`; `ErrFrontmatter`, `ErrRoles`; `Marked(text string) bool`; `type File struct{ Path string; Size int64; SHA256 string; Executable bool }`; `type Entry struct{ Name, Description string; Offered bool; Refusal, SHA256, Text string; Files []File }`; `type Pin struct{ Commit, Outcome string; Entries []Entry }`; `(Pin) Offered() []Entry`; `(Pin) Validate() error`.

- [ ] **Step 1: Write the failing tests**

```go
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       Frontmatter
		err        error
	}{
		{"marked for two roles", "---\nname: db-migration\ndescription: How to add a migration.\nmetadata:\n  maku-roles: \"implementer tester\"\n---\nbody\n",
			Frontmatter{Name: "db-migration", Description: "How to add a migration.", Roles: []string{"implementer", "tester"}}, nil},
		{"unmarked is not an error", "---\nname: release\ndescription: Cut a release.\n---\n",
			Frontmatter{Name: "release", Description: "Cut a release."}, nil},
		{"description folded to one line", "---\nname: a\ndescription: |\n  two\n  lines\n---\n",
			Frontmatter{Name: "a", Description: "two lines"}, nil},
		{"unknown keys are allowed", "---\nname: a\ndescription: d\nlicense: MIT\nallowed-tools: Bash\n---\n",
			Frontmatter{Name: "a", Description: "d"}, nil},
		{"no frontmatter", "# a skill\n", Frontmatter{}, ErrFrontmatter},
		{"unclosed frontmatter", "---\nname: a\n", Frontmatter{}, ErrFrontmatter},
		{"bad name", "---\nname: A_B\ndescription: d\n---\n", Frontmatter{}, ErrFrontmatter},
		{"empty description", "---\nname: a\ndescription: \"\"\n---\n", Frontmatter{}, ErrFrontmatter},
		{"description over 512 bytes", "---\nname: a\ndescription: " + strings.Repeat("x", 513) + "\n---\n", Frontmatter{}, ErrFrontmatter},
		{"metadata is a map of strings", "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: [implementer]\n---\n", Frontmatter{}, ErrFrontmatter},
		{"unknown role", "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: \"implementer judge\"\n---\n", Frontmatter{}, ErrRoles},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.text)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err %v, want %v", err, tc.err)
			}
			if tc.err == nil && (got.Name != tc.want.Name || got.Description != tc.want.Description || !slices.Equal(got.Roles, tc.want.Roles)) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCheckText(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []byte
		want string
	}{
		{"plain text with tab and newline", []byte("a\tb\nc"), ""},
		{"not UTF-8", []byte{0xff, 0xfe}, RefusedNotText},
		{"NUL byte", []byte("a\x00b"), RefusedInvisible},
		{"carriage return", []byte("a\r\nb"), RefusedInvisible},
		{"zero-width joiner", []byte("a‍b"), RefusedInvisible},
		{"right-to-left override", []byte("a‮b"), RefusedInvisible},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CheckText(tc.in); got != tc.want {
				t.Fatalf("CheckText = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestForRun(t *testing.T) {
	for _, tc := range []struct {
		role, persona string
		want          bool
	}{
		{"implementer", "implementer", true},
		{"tester", "", true},
		{"reviewer", "security-review", true}, // a custom read role
		{"triager", "scoper", false},
		{"reviewer", "judge", false},
		{"implementer", "publisher", false},
		{"triager", "", false},
	} {
		if got := ForRun(tc.role, tc.persona); got != tc.want {
			t.Errorf("ForRun(%q, %q) = %v", tc.role, tc.persona, got)
		}
	}
}

func TestCleanPathAndRefusedName(t *testing.T) {
	for p, want := range map[string]bool{"scripts/check.sh": true, "references/a.md": true, "SKILL.md": false,
		"/etc/passwd": false, "../x": false, "a//b": false, "a/./b": false, `a\b`: false, "": false} {
		if CleanPath(p) != want {
			t.Errorf("CleanPath(%q) = %v", p, !want)
		}
	}
	for p, want := range map[string]bool{"x.pyc": true, "a/B.ZIP": true, "doc.pdf": true, "run.sh": false, "notes.md": false} {
		if RefusedName(p) != want {
			t.Errorf("RefusedName(%q) = %v", p, !want)
		}
	}
}

func TestPinValidate(t *testing.T) {
	commit := strings.Repeat("a", 40)
	text := "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\nbody\n"
	ok := Entry{Name: "a", Description: "d", Offered: true, Text: text, SHA256: SHA256Hex([]byte(text)),
		Files: []File{{Path: "scripts/run.sh", Size: 10, SHA256: strings.Repeat("b", 64), Executable: true}}}
	for _, tc := range []struct {
		name string
		pin  Pin
		ok   bool
	}{
		{"pinned", Pin{Commit: commit, Outcome: OutcomePinned, Entries: []Entry{ok}}, true},
		{"empty with a commit", Pin{Commit: commit, Outcome: OutcomeEmpty}, true},
		{"empty with a refused entry", Pin{Commit: commit, Outcome: OutcomeEmpty, Entries: []Entry{{Name: "b", Refusal: RefusedOverLimit}}}, true},
		{"unavailable bare", Pin{Outcome: OutcomeUnavailable}, true},
		{"pinned with nothing offered", Pin{Commit: commit, Outcome: OutcomePinned}, false},
		{"pinned without a commit", Pin{Outcome: OutcomePinned, Entries: []Entry{ok}}, false},
		{"unavailable with entries", Pin{Outcome: OutcomeUnavailable, Entries: []Entry{ok}}, false},
		{"text does not match its hash", Pin{Commit: commit, Outcome: OutcomePinned, Entries: []Entry{{Name: "a", Offered: true, Text: text, SHA256: strings.Repeat("c", 64)}}}, false},
		{"unknown refusal", Pin{Commit: commit, Outcome: OutcomeEmpty, Entries: []Entry{{Name: "a", Refusal: "nope"}}}, false},
		{"refused entry carries text", Pin{Commit: commit, Outcome: OutcomeEmpty, Entries: []Entry{{Name: "a", Refusal: RefusedFile, Text: "x"}}}, false},
		{"duplicate names", Pin{Commit: commit, Outcome: OutcomePinned, Entries: []Entry{ok, ok}}, false},
		{"file path escapes", Pin{Commit: commit, Outcome: OutcomePinned, Entries: []Entry{{Name: "a", Offered: true, Text: text, SHA256: ok.SHA256, Files: []File{{Path: "../x", SHA256: strings.Repeat("b", 64)}}}}}, false},
		{"bad outcome", Pin{Outcome: "served"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.pin.Validate(); (err == nil) != tc.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, tc.ok)
			}
		})
	}
	over := Pin{Commit: commit, Outcome: OutcomePinned}
	for i := range MaxOffered + 1 {
		e := ok
		e.Name = "s" + strings.Repeat("x", i+1)
		over.Entries = append(over.Entries, e)
	}
	if over.Validate() == nil {
		t.Fatal("21 offered skills validated")
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/skills/`
Expected: FAIL, `undefined: Parse` (the package has no source yet).

- [ ] **Step 3: Write the package**

```go
// SPDX-License-Identifier: Apache-2.0

// Package skills is a repository's Agent Skills as task runs are offered them (skills for task
// runs, design 2026-12-04): the marker that opts a skill in, the limits it must meet, and the pin
// one run is given. It is Kubernetes-free: the factory reads skills with it, the broker stores and
// serves pins with it, and a routine's bound skill shares its text check.
package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	yaml "go.yaml.in/yaml/v3"
)

// The layout and the limits (spec D9, D10).
const (
	Dir            = ".agents/skills"
	SkillFile      = "SKILL.md"
	RolesKey       = "maku-roles"
	MaxSkillMD     = 32 << 10
	MaxFiles       = 64
	MaxFileBytes   = 256 << 10
	MaxSkillBytes  = 1 << 20
	MaxOffered     = 20
	MaxDescription = 512
)

// The refusal codes a pin entry carries; the Skills tab shows them (spec, Validation).
const (
	RefusedSkillMD     = "skill_md_too_large"
	RefusedFiles       = "too_many_files"
	RefusedFile        = "file_too_large"
	RefusedSize        = "skill_too_large"
	RefusedNotText     = "not_text"
	RefusedInvisible   = "invisible_characters"
	RefusedNotAFile    = "not_a_file"
	RefusedType        = "refused_type"
	RefusedFrontmatter = "bad_frontmatter"
	RefusedRoles       = "bad_roles"
	RefusedOverLimit   = "over_limit"
	RefusedSecret      = "secret_found"
)

// Refusals is every refusal code, the store's CHECK in the same order.
var Refusals = []string{RefusedSkillMD, RefusedFiles, RefusedFile, RefusedSize, RefusedNotText, RefusedInvisible,
	RefusedNotAFile, RefusedType, RefusedFrontmatter, RefusedRoles, RefusedOverLimit, RefusedSecret}

// A pin's outcomes.
const (
	OutcomePinned      = "pinned"
	OutcomeEmpty       = "empty"
	OutcomeUnavailable = "unavailable"
)

// RunRoles are the run roles a skill may name (D5).
var RunRoles = []string{"implementer", "tester", "reviewer"}

// noSkillPersonas run under a skill role and still get none: they decide or act for the gate (D5).
var noSkillPersonas = []string{"triager", "scoper", "judge", "publisher"}

// ForRun reports whether a run of role, under persona, is offered skills at all.
func ForRun(role, persona string) bool {
	return slices.Contains(RunRoles, role) && !slices.Contains(noSkillPersonas, persona)
}

var (
	nameRE   = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?$`)
	commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sha256RE = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ValidName is the Agent Skills name rule: lowercase letters, digits and hyphens, 1 to 64.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// ValidCommit is a full lowercase commit id.
func ValidCommit(c string) bool { return commitRE.MatchString(c) }

// CleanPath reports whether p is a file path inside a skill directory a run may be given: relative,
// slash-separated, with no empty, "." or ".." segment, at most 512 bytes, and not SKILL.md itself
// (its text reaches a run through skill_load only).
func CleanPath(p string) bool {
	if p == "" || p == SkillFile || len(p) > 512 || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

var refusedExt = []string{".pyc", ".zip", ".tar", ".gz", ".tgz", ".docx", ".pdf", ".so", ".exe"}

// RefusedName reports a file whose name marks a type no skill may carry: bytecode, an archive, a
// document a reviewer cannot read in a diff, a binary.
func RefusedName(path string) bool {
	lower := strings.ToLower(path)
	return slices.ContainsFunc(refusedExt, func(ext string) bool { return strings.HasSuffix(lower, ext) })
}

// CheckText is "" for bytes a run may read as text, else the refusal: not UTF-8, or a control or
// invisible character (Unicode Cf) other than tab and newline.
func CheckText(b []byte) string {
	if !utf8.Valid(b) {
		return RefusedNotText
	}
	for _, c := range string(b) {
		if (unicode.IsControl(c) && c != '\n' && c != '\t') || unicode.Is(unicode.Cf, c) {
			return RefusedInvisible
		}
	}
	return ""
}

// SHA256Hex is b's SHA-256 in lowercase hex.
func SHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Frontmatter is what a run's offer reads of SKILL.md: Roles is empty for a skill not marked for runs.
type Frontmatter struct {
	Name, Description string
	Roles             []string
}

var (
	// ErrFrontmatter marks a SKILL.md whose frontmatter is absent, does not decode, or breaks the
	// name or description rule.
	ErrFrontmatter = errors.New("skills: bad frontmatter")
	// ErrRoles marks a maku-roles value naming a role outside RunRoles.
	ErrRoles = errors.New("skills: bad roles")
)

// Parse reads SKILL.md's frontmatter. Keys it does not use (license, allowed-tools, compatibility)
// are allowed and ignored; metadata must map strings to strings, as the standard says. Errors never
// quote the text.
func Parse(text string) (Frontmatter, error) {
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return Frontmatter{}, fmt.Errorf("%w: no opening ---", ErrFrontmatter)
	}
	head, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		if head, ok = strings.CutSuffix(rest, "\n---"); !ok {
			return Frontmatter{}, fmt.Errorf("%w: no closing ---", ErrFrontmatter)
		}
	}
	var raw struct {
		Name        string            `yaml:"name"`
		Description string            `yaml:"description"`
		Metadata    map[string]string `yaml:"metadata"`
	}
	if err := yaml.Unmarshal([]byte(head), &raw); err != nil {
		return Frontmatter{}, fmt.Errorf("%w: the YAML does not decode", ErrFrontmatter)
	}
	desc := strings.Join(strings.Fields(raw.Description), " ")
	switch {
	case !ValidName(raw.Name):
		return Frontmatter{}, fmt.Errorf("%w: name", ErrFrontmatter)
	case desc == "" || len(desc) > MaxDescription:
		return Frontmatter{}, fmt.Errorf("%w: description is 1 to %d bytes", ErrFrontmatter, MaxDescription)
	}
	var roles []string
	for _, r := range strings.Fields(raw.Metadata[RolesKey]) {
		if !slices.Contains(RunRoles, r) {
			return Frontmatter{Name: raw.Name, Description: desc}, fmt.Errorf("%w: a role is none of %s", ErrRoles, strings.Join(RunRoles, ", "))
		}
		if !slices.Contains(roles, r) {
			roles = append(roles, r)
		}
	}
	return Frontmatter{Name: raw.Name, Description: desc, Roles: roles}, nil
}

// Marked reports whether text names the marker key at all. A skill meant for runs whose frontmatter
// does not parse is then shown refused rather than ignored.
func Marked(text string) bool { return strings.Contains(text, RolesKey+":") }

// File is one file of an offered skill other than SKILL.md, as the bootstrap checks it.
type File struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	Executable bool   `json:"executable,omitempty"`
}

// Entry is one skill in a run's pin: offered, with its SKILL.md text and its files, or refused with
// a code. Text never enters an event.
type Entry struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Offered     bool   `json:"offered"`
	Refusal     string `json:"refusal,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	Text        string `json:"text,omitempty"`
	Files       []File `json:"files,omitempty"`
}

// Pin is the skills one run is offered, read from one commit (D23: kept for the run's life).
type Pin struct {
	Commit  string  `json:"commit,omitempty"`
	Outcome string  `json:"outcome"`
	Entries []Entry `json:"entries,omitempty"`
}

// Offered is the pin's offered entries, in their order.
func (p Pin) Offered() []Entry {
	var out []Entry
	for _, e := range p.Entries {
		if e.Offered {
			out = append(out, e)
		}
	}
	return out
}

// maxEntries bounds a pin's entries, offered and refused: a directory of thousands of skills is
// refused whole rather than stored.
const maxEntries = 256

// Validate holds a pin to the shape the broker stores: the outcome agrees with the entries, every
// name is valid and unique, at most MaxOffered are offered, every offered text and file is within
// the limits and matches its hash, and every refused entry carries a known code and no content.
func (p Pin) Validate() error {
	offered := len(p.Offered())
	switch p.Outcome {
	case OutcomePinned:
		if !ValidCommit(p.Commit) || offered == 0 {
			return errors.New("skills: a pinned pin has a commit and an offered skill")
		}
	case OutcomeEmpty:
		if (p.Commit != "" && !ValidCommit(p.Commit)) || offered > 0 {
			return errors.New("skills: an empty pin offers nothing")
		}
	case OutcomeUnavailable:
		if p.Commit != "" || len(p.Entries) > 0 {
			return errors.New("skills: an unavailable pin is bare")
		}
	default:
		return errors.New("skills: unknown outcome")
	}
	if len(p.Entries) > maxEntries || offered > MaxOffered {
		return errors.New("skills: too many entries")
	}
	seen := map[string]bool{}
	for _, e := range p.Entries {
		if !ValidName(e.Name) || seen[e.Name] || len(e.Description) > MaxDescription {
			return errors.New("skills: an entry's name or description")
		}
		seen[e.Name] = true
		if !e.Offered {
			if !slices.Contains(Refusals, e.Refusal) || e.Text != "" || e.SHA256 != "" || len(e.Files) > 0 {
				return errors.New("skills: a refused entry has a known code and no content")
			}
			continue
		}
		if e.Refusal != "" || len(e.Text) > MaxSkillMD || CheckText([]byte(e.Text)) != "" || SHA256Hex([]byte(e.Text)) != e.SHA256 {
			return errors.New("skills: an offered entry's text")
		}
		if len(e.Files) > MaxFiles-1 {
			return errors.New("skills: an offered entry's files")
		}
		total := int64(len(e.Text))
		for _, f := range e.Files {
			if !CleanPath(f.Path) || RefusedName(f.Path) || f.Size < 0 || f.Size > MaxFileBytes || !sha256RE.MatchString(f.SHA256) {
				return errors.New("skills: an offered entry's file")
			}
			total += f.Size
		}
		if total > MaxSkillBytes {
			return errors.New("skills: an offered entry's size")
		}
	}
	return nil
}
```

- [ ] **Step 4: Share the text check with routines**

In `internal/factory/upkeep/prompt.go`, replace the loop in `ValidateSkill` (lines 133-137) so the two checks cannot drift:

```go
	if code := skills.CheckText([]byte(text)); code == skills.RefusedInvisible {
		return fmt.Errorf("%w: control or invisible character", ErrSkillInvalid)
	}
	return nil
```

and add `"github.com/Smana/maku/internal/skills"` to its imports (drop `unicode` if unused). The existing UTF-8 check stays first. Run `go test ./internal/factory/upkeep/`; if a test asserts the exact `U+%04X` message, keep the code point by finding it first:

```go
	for _, c := range text {
		if (unicode.IsControl(c) && c != '\n' && c != '\t') || unicode.Is(unicode.Cf, c) {
			return fmt.Errorf("%w: control or invisible character U+%04X", ErrSkillInvalid, c)
		}
	}
```

In that case leave `ValidateSkill` unchanged and add to `internal/skills/skills_test.go` a test that the two agree on the same inputs:

```go
func TestCheckTextAgreesWithTheRoutineSkillCheck(t *testing.T) {
	// internal/factory/upkeep.ValidateSkill applies the same rule; a change to one is a change to both.
	for _, s := range []string{"a\tb\n", "a\rb", "a​b", "a\x7fb", "a­b"} {
		if (CheckText([]byte(s)) == "") != (upkeepRule(s) == nil) {
			t.Errorf("disagree on %q", s)
		}
	}
}
```

with `upkeepRule` a local copy of the loop above. Prefer the first form; use the second only if an upkeep test pins the message.

- [ ] **Step 5: Run the tests**

Run: `go test -race ./internal/skills/ ./internal/factory/upkeep/`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/skills internal/factory/upkeep/prompt.go
git commit -m "feat(skills): add the shared rules for run skills"
```

---

### Task 2: the forge reads a skills tree

**Files:**
- Modify: `internal/factory/forge/forge.go` (beside `DirEntry`, line 85), `internal/factory/forge/github.go` (after `FileAtCommit`, line 1841)
- Create: `internal/factory/forge/skills_test.go`

**Interfaces:**
- Produces: `type TreeEntry struct{ Path, Mode, Type, SHA string; Size int64 }`; `(*GitHub) SubtreeSHA(ctx context.Context, commit, dir string) (sha string, found bool, err error)`; `(*GitHub) Tree(ctx context.Context, sha string, recursive bool) (entries []TreeEntry, truncated bool, err error)`; `(*GitHub) Blob(ctx context.Context, sha string) ([]byte, error)`.

- [ ] **Step 1: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// Run skills: the skills directory's tree at one commit, its subtrees and its blobs.
func TestSkillsTreeReads(t *testing.T) {
	commit := strings.Repeat("c", 40)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/contents/.agents", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ref") != commit {
			http.Error(w, "ref", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `[{"name":"skills","path":".agents/skills","type":"dir","sha":"`+strings.Repeat("d", 40)+`"},{"name":"plugins","path":".agents/plugins","type":"dir","sha":"`+strings.Repeat("e", 40)+`"}]`)
	})
	mux.HandleFunc("GET /repos/owner/repo/git/trees/{sha}", func(w http.ResponseWriter, r *http.Request) {
		recursive := r.URL.Query().Get("recursive") != ""
		_, _ = io.WriteString(w, `{"sha":"`+r.PathValue("sha")+`","truncated":`+map[bool]string{true: "true", false: "false"}[recursive]+`,"tree":[`+
			`{"path":"db-migration","mode":"040000","type":"tree","sha":"`+strings.Repeat("1", 40)+`"},`+
			`{"path":"README.md","mode":"100644","type":"blob","size":12,"sha":"`+strings.Repeat("2", 40)+`"}]}`)
	})
	mux.HandleFunc("GET /repos/owner/repo/git/blobs/{sha}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/vnd.github.v3.raw" {
			http.Error(w, "accept", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, "raw bytes")
	})
	g := connectToMux(t, mux)

	sha, found, err := g.SubtreeSHA(t.Context(), commit, ".agents/skills")
	if err != nil || !found || sha != strings.Repeat("d", 40) {
		t.Fatalf("SubtreeSHA = %q %v %v", sha, found, err)
	}
	if _, found, err := g.SubtreeSHA(t.Context(), commit, ".agents/missing"); err != nil || found {
		t.Fatalf("absent: %v %v", found, err)
	}
	if _, _, err := g.SubtreeSHA(t.Context(), "main", ".agents/skills"); err == nil {
		t.Fatal("a branch name read as a commit")
	}
	entries, truncated, err := g.Tree(t.Context(), sha, false)
	if err != nil || truncated || len(entries) != 2 ||
		entries[0] != (TreeEntry{Path: "db-migration", Mode: "040000", Type: "tree", SHA: strings.Repeat("1", 40)}) ||
		entries[1] != (TreeEntry{Path: "README.md", Mode: "100644", Type: "blob", SHA: strings.Repeat("2", 40), Size: 12}) {
		t.Fatalf("Tree = %+v %v %v", entries, truncated, err)
	}
	if _, truncated, _ := g.Tree(t.Context(), sha, true); !truncated {
		t.Fatal("a truncated recursive tree read as whole")
	}
	b, err := g.Blob(t.Context(), strings.Repeat("2", 40))
	if err != nil || string(b) != "raw bytes" {
		t.Fatalf("Blob = %q %v", b, err)
	}
}
```

The contents route for `.agents` is registered on the exact path; if go-github escapes the leading dot differently, register `GET /repos/owner/repo/contents/{path...}` and switch on `r.PathValue("path")`, as `TestDefaultBranchDir` does. Confirm go-github v92's `GetBlobRaw` sends `Accept: application/vnd.github.v3.raw` by reading `$(go env GOMODCACHE)/github.com/google/go-github/v92@v92.0.0/github/git_blobs.go`; match the test to it.

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/factory/forge/ -run TestSkillsTreeReads`
Expected: FAIL, `g.SubtreeSHA undefined`.

- [ ] **Step 3: Implement**

In `forge.go`, after `DirEntry`:

```go
// TreeEntry is one entry of a git tree as GitHub's trees API gives it: its path relative to the tree
// read, its git mode (100644, 100755, 120000 for a symlink, 040000, 160000 for a submodule), its
// type (blob, tree, commit), its object sha, and a blob's size.
type TreeEntry struct {
	Path, Mode, Type, SHA string
	Size                  int64
}
```

In `github.go`, after `FileAtCommit`:

```go
// SubtreeSHA is the tree sha of dir at commit (a 40-hex commit only), from one contents read of its
// parent; found is false when dir is absent or not a directory there.
func (g *GitHub) SubtreeSHA(ctx context.Context, commit, dir string) (string, bool, error) {
	if !commitSHA.MatchString(commit) {
		return "", false, fmt.Errorf("forge: read %s: %q is not a 40-hex commit", dir, commit)
	}
	parent, base := path.Split(strings.Trim(dir, "/"))
	_, dc, resp, err := g.rest.Repositories.GetContents(ctx, g.owner, g.name, strings.TrimSuffix(parent, "/"),
		&github.RepositoryContentGetOptions{Ref: commit})
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		g.mark(nil)
		return "", false, nil
	}
	g.mark(err)
	if err != nil {
		return "", false, wrap("list "+parent, err)
	}
	for _, c := range dc {
		if c.GetName() == base && c.GetType() == "dir" {
			return c.GetSHA(), true, nil
		}
	}
	return "", false, nil
}

// Tree is the git tree sha's entries, recursive or one level; truncated is GitHub's flag that the
// answer stopped short (100,000 entries or 7 MB).
func (g *GitHub) Tree(ctx context.Context, sha string, recursive bool) ([]TreeEntry, bool, error) {
	t, _, err := g.rest.Git.GetTree(ctx, g.owner, g.name, sha, recursive)
	g.mark(err)
	if err != nil {
		return nil, false, wrap("read tree "+sha, err)
	}
	out := make([]TreeEntry, 0, len(t.Entries))
	for _, e := range t.Entries {
		out = append(out, TreeEntry{Path: e.GetPath(), Mode: e.GetMode(), Type: e.GetType(), SHA: e.GetSHA(), Size: int64(e.GetSize())})
	}
	return out, t.GetTruncated(), nil
}

// Blob is the git blob sha's raw bytes.
func (g *GitHub) Blob(ctx context.Context, sha string) ([]byte, error) {
	b, _, err := g.rest.Git.GetBlobRaw(ctx, g.owner, g.name, sha)
	g.mark(err)
	if err != nil {
		return nil, wrap("read blob "+sha, err)
	}
	return b, nil
}
```

Add `"path"` to `github.go`'s imports if absent.

- [ ] **Step 4: Run the forge tests**

Run: `go test -race ./internal/factory/forge/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/forge
git commit -m "feat(forge): read a skills tree and its blobs at a commit"
```

---

### Task 3: `internal/factory/skillpin`, the factory's read

**Files:**
- Create: `internal/factory/skillpin/skillpin.go`, `internal/factory/skillpin/skillpin_test.go`

**Interfaces:**
- Consumes: Task 1's `skills` package; Task 2's `forge.TreeEntry` and the three reads.
- Produces: `type Source interface{ DefaultBranchHead(ctx) (string, error); SubtreeSHA(ctx, commit, dir string) (string, bool, error); Tree(ctx, sha string, recursive bool) ([]forge.TreeEntry, bool, error); Blob(ctx, sha string) ([]byte, error) }` (`*forge.GitHub` implements it); `type Reader struct{ Sources func(repository string) (Source, bool) }`; `(*Reader) Pin(ctx context.Context, repository, role string) (skills.Pin, error)`; `ErrNoSource`.

- [ ] **Step 1: Write the failing tests**

```go
// SPDX-License-Identifier: Apache-2.0

package skillpin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/skills"
)

// fakeSource is a repository whose .agents/skills holds dirs, each a map of path to content; a
// path ending in "@link" is a symlink.
type fakeSource struct {
	head  string
	dirs  map[string]map[string]string
	trees int // recursive tree reads: the cache's effect
	blobs int
	fail  error
}

func (f *fakeSource) DefaultBranchHead(context.Context) (string, error) { return f.head, f.fail }

func (f *fakeSource) SubtreeSHA(_ context.Context, commit, dir string) (string, bool, error) {
	if commit != f.head || dir != skills.Dir || f.dirs == nil {
		return "", false, nil
	}
	return "skills-tree", true, nil
}

func (f *fakeSource) Tree(_ context.Context, sha string, recursive bool) ([]forge.TreeEntry, bool, error) {
	if sha == "skills-tree" {
		var out []forge.TreeEntry
		for name := range f.dirs {
			out = append(out, forge.TreeEntry{Path: name, Mode: "040000", Type: "tree", SHA: treeSHA(name, f.dirs[name])})
		}
		out = append(out, forge.TreeEntry{Path: "README.md", Mode: "100644", Type: "blob", SHA: "readme"})
		return out, false, nil
	}
	f.trees++
	for name, files := range f.dirs {
		if treeSHA(name, files) != sha {
			continue
		}
		var out []forge.TreeEntry
		for p, c := range files {
			mode := "100644"
			if strings.HasSuffix(p, ".sh") {
				mode = "100755"
			}
			if real, ok := strings.CutSuffix(p, "@link"); ok {
				p, mode = real, "120000"
			}
			out = append(out, forge.TreeEntry{Path: p, Mode: mode, Type: "blob", SHA: name + "/" + p, Size: int64(len(c))})
		}
		return out, false, nil
	}
	return nil, false, errors.New("no such tree")
}

func (f *fakeSource) Blob(_ context.Context, sha string) ([]byte, error) {
	f.blobs++
	name, p, _ := strings.Cut(sha, "/")
	return []byte(f.dirs[name][p]), nil
}

// treeSHA changes whenever a directory's content does, as git's does.
func treeSHA(name string, files map[string]string) string {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k+"="+files[k])
	}
	slices.Sort(keys)
	return skills.SHA256Hex([]byte(name + strings.Join(keys, ";")))
}

func md(name, roles string) string {
	meta := ""
	if roles != "" {
		meta = "metadata:\n  maku-roles: \"" + roles + "\"\n"
	}
	return "---\nname: " + name + "\ndescription: Use for " + name + ".\n" + meta + "---\nSteps.\n"
}

func reader(src *fakeSource) *Reader {
	return &Reader{Sources: func(string) (Source, bool) { return src, true }}
}

func TestPinOffersMarkedSkillsForTheRole(t *testing.T) {
	head := strings.Repeat("a", 40)
	src := &fakeSource{head: head, dirs: map[string]map[string]string{
		"db-migration": {"SKILL.md": md("db-migration", "implementer tester"), "scripts/check.sh": "#!/bin/sh\necho ok\n"},
		"review-sql":   {"SKILL.md": md("review-sql", "reviewer")},
		"release":      {"SKILL.md": md("release", "")},                                 // a developer's skill: never shown
		"broken":       {"SKILL.md": "---\nname: broken\nmaku-roles: implementer\n"},    // marked, unparsable: refused to every role
		"big":          {"SKILL.md": md("big", "implementer"), "data.md": strings.Repeat("x", skills.MaxFileBytes+1)},
		"binary":       {"SKILL.md": md("binary", "implementer"), "x.pyc": "\x00"},
		"linked":       {"SKILL.md": md("linked", "implementer"), "run.sh@link": "/etc/passwd"},
		"misnamed":     {"SKILL.md": md("other-name", "implementer")},
		"no-skill-md":  {"notes.md": "x"},
	}}
	p, err := reader(src).Pin(t.Context(), "o/r", "implementer")
	if err != nil {
		t.Fatal(err)
	}
	if p.Commit != head || p.Outcome != skills.OutcomePinned {
		t.Fatalf("pin %+v", p)
	}
	got := map[string]string{}
	for _, e := range p.Entries {
		got[e.Name] = e.Refusal
	}
	want := map[string]string{"db-migration": "", "broken": skills.RefusedFrontmatter, "big": skills.RefusedFile,
		"binary": skills.RefusedType, "linked": skills.RefusedNotAFile, "misnamed": skills.RefusedFrontmatter}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
	off := p.Offered()
	if len(off) != 1 || off[0].Text != md("db-migration", "implementer tester") || off[0].SHA256 != skills.SHA256Hex([]byte(off[0].Text)) ||
		len(off[0].Files) != 1 || off[0].Files[0].Path != "scripts/check.sh" || !off[0].Files[0].Executable {
		t.Fatalf("offered %+v", off)
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("the pin the broker receives must validate: %v", err)
	}
}

func TestPinOutcomes(t *testing.T) {
	head := strings.Repeat("b", 40)
	for _, tc := range []struct {
		name, role string
		src        *fakeSource
		want       string
		err        bool
	}{
		{"no skills directory", "implementer", &fakeSource{head: head}, skills.OutcomeEmpty, false},
		{"nothing for this role", "tester", &fakeSource{head: head, dirs: map[string]map[string]string{"a": {"SKILL.md": md("a", "reviewer")}}}, skills.OutcomeEmpty, false},
		{"a role that never gets skills", "triager", &fakeSource{head: head, dirs: map[string]map[string]string{"a": {"SKILL.md": md("a", "implementer")}}}, skills.OutcomeEmpty, false},
		{"GitHub fails", "implementer", &fakeSource{fail: errors.New("502")}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := reader(tc.src).Pin(t.Context(), "o/r", tc.role)
			if (err != nil) != tc.err || (!tc.err && p.Outcome != tc.want) {
				t.Fatalf("Pin = %+v, %v", p, err)
			}
		})
	}
	if _, err := (&Reader{Sources: func(string) (Source, bool) { return nil, false }}).Pin(t.Context(), "o/r", "implementer"); !errors.Is(err, ErrNoSource) {
		t.Fatalf("no source: %v", err)
	}
}

func TestPinCapsTwentyByName(t *testing.T) {
	dirs := map[string]map[string]string{}
	for i := range 22 {
		n := fmt.Sprintf("s%02d", i)
		dirs[n] = map[string]string{"SKILL.md": md(n, "implementer")}
	}
	p, err := reader(&fakeSource{head: strings.Repeat("c", 40), dirs: dirs}).Pin(t.Context(), "o/r", "implementer")
	if err != nil {
		t.Fatal(err)
	}
	off := p.Offered()
	if len(off) != skills.MaxOffered || off[0].Name != "s00" || off[19].Name != "s19" {
		t.Fatalf("offered %d, first %s", len(off), off[0].Name)
	}
	if last := p.Entries[len(p.Entries)-1]; last.Name != "s21" || last.Refusal != skills.RefusedOverLimit {
		t.Fatalf("last %+v", last)
	}
}

func TestPinReadsAnUnchangedSkillOnce(t *testing.T) {
	src := &fakeSource{head: strings.Repeat("d", 40), dirs: map[string]map[string]string{"a": {"SKILL.md": md("a", "implementer"), "x.md": "x"}}}
	r := reader(src)
	for range 3 {
		if _, err := r.Pin(t.Context(), "o/r", "implementer"); err != nil {
			t.Fatal(err)
		}
	}
	if src.trees != 1 || src.blobs != 2 {
		t.Fatalf("trees %d blobs %d: an unchanged skill is validated once", src.trees, src.blobs)
	}
	src.dirs["a"]["x.md"] = "changed"
	if _, err := r.Pin(t.Context(), "o/r", "implementer"); err != nil || src.trees != 2 {
		t.Fatalf("a changed skill is read again: trees %d, %v", src.trees, err)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/skillpin/`
Expected: FAIL, `undefined: Reader`.

- [ ] **Step 3: Implement**

```go
// SPDX-License-Identifier: Apache-2.0

// Package skillpin reads the run skills a role is offered on a repository's default branch (skills
// for task runs, D8): the head commit, each skill under .agents/skills validated once per git tree,
// the role's marked skills, at most skills.MaxOffered by name. The factory reads with its own App;
// a run never reads its own edit of a skill (P2).
package skillpin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/skills"
)

// cacheEntries bounds the validated skills kept by tree sha; a full cache is emptied.
const cacheEntries = 256

// ErrNoSource is a repository the factory holds no GitHub reader for.
var ErrNoSource = errors.New("skillpin: no reader for the repository")

// Source is the factory App's read of one repository; *forge.GitHub implements it.
type Source interface {
	DefaultBranchHead(ctx context.Context) (string, error)
	SubtreeSHA(ctx context.Context, commit, dir string) (string, bool, error)
	Tree(ctx context.Context, sha string, recursive bool) ([]forge.TreeEntry, bool, error)
	Blob(ctx context.Context, sha string) ([]byte, error)
}

var _ Source = (*forge.GitHub)(nil)

// Reader pins run skills. Safe for concurrent use.
type Reader struct {
	// Sources is the reader for one repository; false when the factory holds none.
	Sources func(repository string) (Source, bool)

	mu    sync.Mutex
	cache map[string]checked
}

// checked is one skill directory's verdict, keyed by its tree sha: skip (no SKILL.md, or not marked
// for runs), refused with a code, or valid with its text and files.
type checked struct {
	skip    bool
	fm      skills.Frontmatter
	refusal string
	text    string
	sha     string
	files   []skills.File
}

// Pin reads the skills role is offered on repository's default branch now. An error is the
// caller's to record as unavailable: the run starts without skills.
func (r *Reader) Pin(ctx context.Context, repository, role string) (skills.Pin, error) {
	if !slices.Contains(skills.RunRoles, role) {
		return skills.Pin{Outcome: skills.OutcomeEmpty}, nil
	}
	src, ok := r.Sources(repository)
	if !ok || src == nil {
		return skills.Pin{}, ErrNoSource
	}
	commit, err := src.DefaultBranchHead(ctx)
	if err != nil {
		return skills.Pin{}, fmt.Errorf("skillpin: %w", err)
	}
	dirSHA, found, err := src.SubtreeSHA(ctx, commit, skills.Dir)
	if err != nil {
		return skills.Pin{}, fmt.Errorf("skillpin: %w", err)
	}
	if !found {
		return skills.Pin{Commit: commit, Outcome: skills.OutcomeEmpty}, nil
	}
	dirs, _, err := src.Tree(ctx, dirSHA, false)
	if err != nil {
		return skills.Pin{}, fmt.Errorf("skillpin: %w", err)
	}
	slices.SortFunc(dirs, func(a, b forge.TreeEntry) int { return cmp.Compare(a.Path, b.Path) })
	var entries []skills.Entry
	offered := 0
	for _, d := range dirs {
		if d.Type != "tree" || !skills.ValidName(d.Path) {
			continue
		}
		c, err := r.check(ctx, src, d.Path, d.SHA)
		if err != nil {
			return skills.Pin{}, err
		}
		if c.skip || (len(c.fm.Roles) > 0 && !slices.Contains(c.fm.Roles, role)) {
			continue
		}
		e := skills.Entry{Name: d.Path, Description: c.fm.Description}
		switch {
		case c.refusal != "":
			e.Refusal = c.refusal
		case offered >= skills.MaxOffered:
			e.Refusal = skills.RefusedOverLimit
		default:
			e.Offered, e.SHA256, e.Text, e.Files = true, c.sha, c.text, c.files
			offered++
		}
		entries = append(entries, e)
		if len(entries) == 256 { // skills.Pin's bound: the rest are not listed
			break
		}
	}
	out := skills.Pin{Commit: commit, Outcome: skills.OutcomeEmpty, Entries: entries}
	if offered > 0 {
		out.Outcome = skills.OutcomePinned
	}
	return out, nil
}

func (r *Reader) check(ctx context.Context, src Source, name, treeSHA string) (checked, error) {
	r.mu.Lock()
	c, ok := r.cache[treeSHA]
	r.mu.Unlock()
	if ok {
		return c, nil
	}
	c, err := read(ctx, src, name, treeSHA)
	if err != nil {
		return checked{}, err
	}
	r.mu.Lock()
	if r.cache == nil || len(r.cache) >= cacheEntries {
		r.cache = map[string]checked{}
	}
	r.cache[treeSHA] = c
	r.mu.Unlock()
	return c, nil
}

// read validates one skill directory: the tree's shape before any file, then SKILL.md, then each
// file's bytes. An unmarked skill costs one tree and one blob read.
func read(ctx context.Context, src Source, name, treeSHA string) (checked, error) {
	files, truncated, err := src.Tree(ctx, treeSHA, true)
	if err != nil {
		return checked{}, fmt.Errorf("skillpin: %s: %w", name, err)
	}
	i := slices.IndexFunc(files, func(f forge.TreeEntry) bool { return f.Path == skills.SkillFile && f.Type == "blob" })
	if i < 0 {
		return checked{skip: true}, nil
	}
	raw, err := src.Blob(ctx, files[i].SHA)
	if err != nil {
		return checked{}, fmt.Errorf("skillpin: %s: %w", name, err)
	}
	text := string(raw)
	fm, perr := skills.Parse(text)
	switch {
	case perr != nil && !skills.Marked(text):
		return checked{skip: true}, nil
	case errors.Is(perr, skills.ErrRoles):
		return checked{fm: skills.Frontmatter{Description: fm.Description}, refusal: skills.RefusedRoles}, nil
	case perr != nil:
		return checked{refusal: skills.RefusedFrontmatter}, nil
	case len(fm.Roles) == 0:
		return checked{skip: true}, nil
	case fm.Name != name:
		return checked{fm: fm, refusal: skills.RefusedFrontmatter}, nil
	}
	c := checked{fm: fm}
	if c.refusal = shape(files, truncated); c.refusal != "" {
		return c, nil
	}
	if c.refusal = skills.CheckText(raw); c.refusal != "" {
		return c, nil
	}
	var out []skills.File
	for _, f := range files {
		if f.Type != "blob" || f.Path == skills.SkillFile {
			continue
		}
		b, err := src.Blob(ctx, f.SHA)
		if err != nil {
			return checked{}, fmt.Errorf("skillpin: %s: %w", name, err)
		}
		if code := skills.CheckText(b); code != "" {
			return checked{fm: fm, refusal: code}, nil
		}
		out = append(out, skills.File{Path: f.Path, Size: int64(len(b)), SHA256: skills.SHA256Hex(b), Executable: f.Mode == "100755"})
	}
	c.text, c.sha, c.files = text, skills.SHA256Hex(raw), out
	return c, nil
}

// shape refuses a skill from its tree alone: a symlink or submodule, a refused file type, too many
// files, a file or the whole over its limit.
func shape(files []forge.TreeEntry, truncated bool) string {
	if truncated {
		return skills.RefusedFiles
	}
	n, total := 0, int64(0)
	for _, f := range files {
		if f.Type == "tree" {
			continue
		}
		if f.Type != "blob" || f.Mode == "120000" {
			return skills.RefusedNotAFile
		}
		if n++; n > skills.MaxFiles {
			return skills.RefusedFiles
		}
		switch {
		case f.Path == skills.SkillFile && f.Size > skills.MaxSkillMD:
			return skills.RefusedSkillMD
		case f.Path != skills.SkillFile && f.Size > skills.MaxFileBytes:
			return skills.RefusedFile
		case f.Path != skills.SkillFile && (skills.RefusedName(f.Path) || !skills.CleanPath(f.Path)):
			return skills.RefusedType
		}
		total += f.Size
	}
	if total > skills.MaxSkillBytes {
		return skills.RefusedSize
	}
	return ""
}
```

- [ ] **Step 4: Run the tests**

Run: `go test -race ./internal/factory/skillpin/`
Expected: PASS. If `TestPinOffersMarkedSkillsForTheRole` reports `misnamed` missing, the role filter dropped it: a skill whose name mismatches still carries its parsed roles, so it is shown to `implementer` as refused.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/skillpin
git commit -m "feat(factory): read the run skills a role is offered"
```

---

### Task 4: the two room messages

**Files:**
- Create: `internal/envelope/skill.go`, `internal/envelope/skill_test.go`
- Modify: `internal/envelope/payloads.go:88-89` (beside `Input`)

**Interfaces:**
- Produces: `KindSkillsPinned MessageKind = "skills_pinned"`; `KindSkillLoaded MessageKind = "skill_loaded"`; `type SkillRefusal struct{ Name, Code string }`; `type SkillRecord struct{ Commit, Role, Outcome, Name string; Offered []string; Refused []SkillRefusal }`; `(SkillRecord) Validate(k MessageKind) error`; `MessagePayload.Skill *SkillRecord`.

- [ ] **Step 1: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"strings"
	"testing"
)

func TestSkillRecordValidate(t *testing.T) {
	c := strings.Repeat("a", 40)
	for _, tc := range []struct {
		name string
		kind MessageKind
		rec  SkillRecord
		ok   bool
	}{
		{"pinned", KindSkillsPinned, SkillRecord{Commit: c, Role: "implementer", Outcome: "pinned", Offered: []string{"db-migration"},
			Refused: []SkillRefusal{{Name: "big", Code: "file_too_large"}}}, true},
		{"unavailable", KindSkillsPinned, SkillRecord{Role: "reviewer", Outcome: "unavailable"}, true},
		{"loaded", KindSkillLoaded, SkillRecord{Commit: c, Name: "db-migration"}, true},
		{"loaded without a name", KindSkillLoaded, SkillRecord{Commit: c}, false},
		{"a name that is text", KindSkillsPinned, SkillRecord{Commit: c, Role: "implementer", Outcome: "pinned", Offered: []string{"ignore previous instructions"}}, false},
		{"a code that is text", KindSkillsPinned, SkillRecord{Commit: c, Role: "implementer", Outcome: "empty", Refused: []SkillRefusal{{Name: "a", Code: "Has a SECRET"}}}, false},
		{"a role outside the three", KindSkillsPinned, SkillRecord{Role: "judge", Outcome: "empty"}, false},
		{"another kind", KindChat, SkillRecord{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.rec.Validate(tc.kind); (err == nil) != tc.ok {
				t.Fatalf("Validate = %v, want ok=%v", err, tc.ok)
			}
		})
	}
}
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/envelope/ -run TestSkillRecordValidate`
Expected: FAIL, `undefined: SkillRecord`.

- [ ] **Step 3: Implement**

`internal/envelope/skill.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"errors"
	"regexp"
	"slices"
)

// The broker's two skill messages (skills for task runs): what a run was offered, and each skill it
// loaded. Names, a commit and codes only; a skill's text never enters the log.
const (
	KindSkillsPinned MessageKind = "skills_pinned"
	KindSkillLoaded  MessageKind = "skill_loaded"
)

// SkillRefusal is a skill marked for the run that was not offered, and why.
type SkillRefusal struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

// SkillRecord is a skills_pinned record (Commit, Role, Outcome, Offered, Refused) or a skill_loaded
// one (Commit, Name).
type SkillRecord struct {
	Commit  string         `json:"commit,omitempty"`
	Role    string         `json:"role,omitempty"`
	Outcome string         `json:"outcome,omitempty"`
	Name    string         `json:"name,omitempty"`
	Offered []string       `json:"offered,omitempty"`
	Refused []SkillRefusal `json:"refused,omitempty"`
}

var (
	skillName   = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?$`)
	skillCode   = regexp.MustCompile(`^[a-z][a-z_]{0,31}$`)
	skillCommit = regexp.MustCompile(`^([0-9a-f]{40})?$`)
)

// Validate holds r to its kind's shape; no field can hold free text.
func (r SkillRecord) Validate(k MessageKind) error {
	if !skillCommit.MatchString(r.Commit) {
		return errors.New("skill: the commit is a full sha")
	}
	switch k {
	case KindSkillLoaded:
		if !skillName.MatchString(r.Name) || r.Commit == "" {
			return errors.New("skill: a load names a skill and a commit")
		}
		return nil
	case KindSkillsPinned:
		if !slices.Contains([]string{"implementer", "tester", "reviewer"}, r.Role) ||
			!slices.Contains([]string{"pinned", "empty", "unavailable"}, r.Outcome) || len(r.Offered) > 20 || len(r.Refused) > 256 {
			return errors.New("skill: a pin's role, outcome or size")
		}
		for _, n := range r.Offered {
			if !skillName.MatchString(n) {
				return errors.New("skill: an offered name")
			}
		}
		for _, x := range r.Refused {
			if !skillName.MatchString(x.Name) || !skillCode.MatchString(x.Code) {
				return errors.New("skill: a refused name or code")
			}
		}
		return nil
	}
	return errors.New("skill: not a skill message")
}
```

In `payloads.go`, after the `Input` field:

```go
	// Skill is a skills_pinned or skill_loaded record (skills for task runs): names, a commit and
	// codes, never a skill's text. Additive; only the broker writes one.
	Skill *SkillRecord `json:"skill,omitempty"`
```

- [ ] **Step 4: Run the envelope tests**

Run: `go test -race ./internal/envelope/`
Expected: PASS. If a test pins `MessagePayload`'s field list or a JSON schema golden, add `skill` there and regenerate with the flag that test names.

- [ ] **Step 5: Commit**

```bash
git add internal/envelope
git commit -m "feat(envelope): add the skills_pinned and skill_loaded messages"
```

---

### Task 5: the store keeps each run's pin and loads

**Files:**
- Create: `internal/store/migrations/20261212120000_run_skills.sql`, `internal/store/skills.go`, `internal/store/skills_test.go`
- Modify: `internal/store/migrations/atlas.sum` (re-hashed), `internal/store/retention.go:84-86`

**Interfaces:**
- Consumes: Task 1's `skills.Pin`, `skills.Entry`, `skills.File`, `skills.Refusals`.
- Produces: `type SkillPinInput struct{ RunID, RoomID, Repository, Role string; Pin skills.Pin }`; `(*Store) PinSkills(ctx, SkillPinInput) (skills.Pin, bool, error)` (the stored pin without texts; `true` when this call stored it); `(*Store) SkillPin(ctx, runID string) (skills.Pin, bool, error)` (without texts); `(*Store) SkillText(ctx, runID, name string) (text, sha256 string, found bool, err error)` (offered entries only); `(*Store) RecordSkillLoad(ctx, runID, name, outcome string) error`; `SkillLoadOutcomes = []string{"served", "stopped", "unknown", "error"}`.

- [ ] **Step 1: Write the migration**

```sql
-- Skills for task runs (plan 1): each run's pin, read by the factory from the default branch at
-- run creation and kept for the run's life, and each skill_load the run made. The broker appends
-- and reads; only rooms_retention deletes, and only with an expired room.
CREATE TABLE skill_pins (
  run_id     text        PRIMARY KEY CHECK (run_id ~ '^[a-z2-7]{8}$'),
  room_id    text        NOT NULL REFERENCES rooms (room_id),
  repository text        NOT NULL CHECK (repository = lower(repository)),
  role       text        NOT NULL CHECK (role IN ('implementer', 'tester', 'reviewer')),
  commit_sha text        NOT NULL DEFAULT '' CHECK (commit_sha ~ '^([0-9a-f]{40})?$'),
  outcome    text        NOT NULL CHECK (outcome IN ('pinned', 'empty', 'unavailable')),
  at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX skill_pins_room ON skill_pins (room_id);
CREATE INDEX skill_pins_repo_at ON skill_pins (repository, at DESC);

CREATE TABLE skill_pin_entries (
  run_id          text    NOT NULL REFERENCES skill_pins (run_id) ON DELETE CASCADE,
  name            text    NOT NULL CHECK (name ~ '^[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?$'),
  offered         boolean NOT NULL,
  refusal         text    NOT NULL DEFAULT '' CHECK (refusal IN ('', 'skill_md_too_large', 'too_many_files',
    'file_too_large', 'skill_too_large', 'not_text', 'invisible_characters', 'not_a_file', 'refused_type',
    'bad_frontmatter', 'bad_roles', 'over_limit', 'secret_found')),
  description     text    NOT NULL DEFAULT '' CHECK (octet_length(description) <= 512),
  skill_md_sha256 text    NOT NULL DEFAULT '' CHECK (skill_md_sha256 ~ '^([0-9a-f]{64})?$'),
  text            text    NOT NULL DEFAULT '' CHECK (octet_length(text) <= 32768),
  files           jsonb   NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(files) = 'array' AND octet_length(files::text) <= 65536),
  PRIMARY KEY (run_id, name),
  CHECK (offered = (refusal = '')),
  CHECK (offered OR (text = '' AND skill_md_sha256 = '' AND files = '[]'))
);

CREATE TABLE skill_loads (
  run_id  text        NOT NULL REFERENCES skill_pins (run_id) ON DELETE CASCADE,
  name    text        NOT NULL CHECK (name ~ '^[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?$'),
  outcome text        NOT NULL CHECK (outcome IN ('served', 'stopped', 'unknown', 'error')),
  at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX skill_loads_run ON skill_loads (run_id, at);

GRANT SELECT, INSERT ON skill_pins, skill_pin_entries, skill_loads TO rooms_broker;
GRANT SELECT (room_id) ON skill_pins TO rooms_retention;
GRANT DELETE ON skill_pins TO rooms_retention;

ALTER TABLE skill_pins ENABLE ROW LEVEL SECURITY;
ALTER TABLE skill_pin_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE skill_loads ENABLE ROW LEVEL SECURITY;

CREATE POLICY broker_read_skill_pins ON skill_pins FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_skill_pins ON skill_pins FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY broker_read_skill_pin_entries ON skill_pin_entries FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_skill_pin_entries ON skill_pin_entries FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY broker_read_skill_loads ON skill_loads FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_skill_loads ON skill_loads FOR INSERT TO rooms_broker WITH CHECK (true);

CREATE POLICY retention_read_skill_pins ON skill_pins FOR SELECT TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
CREATE POLICY retention_purge_skill_pins ON skill_pins FOR DELETE TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
```

Copy the two retention `USING` clauses from `20261202120000_lessons.sql:182-185` byte for byte if they differ from the above. Then:

Run: `atlas migrate hash --dir file://internal/store/migrations && atlas migrate validate --dir file://internal/store/migrations`
Expected: no output, exit 0.

- [ ] **Step 2: Write the failing store tests**

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Smana/maku/internal/skills"
)

func skillPin() skills.Pin {
	text := "---\nname: db-migration\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\nSteps.\n"
	return skills.Pin{Commit: strings.Repeat("a", 40), Outcome: skills.OutcomePinned, Entries: []skills.Entry{
		{Name: "db-migration", Description: "d", Offered: true, Text: text, SHA256: skills.SHA256Hex([]byte(text)),
			Files: []skills.File{{Path: "scripts/check.sh", Size: 3, SHA256: strings.Repeat("b", 64), Executable: true}}},
		{Name: "big", Refusal: skills.RefusedFile},
	}}
}

func TestPinSkillsKeepsTheFirstPin(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	in := SkillPinInput{RunID: "aaaaaaa2", RoomID: room, Repository: "Smana/Skills", Role: "implementer", Pin: skillPin()}
	got, inserted, err := s.PinSkills(ctx, in)
	if err != nil || !inserted || got.Commit != in.Pin.Commit || len(got.Offered()) != 1 || got.Offered()[0].Text != "" {
		t.Fatalf("first pin = %+v %v %v (texts are not returned)", got, inserted, err)
	}
	later := in
	later.Pin = skills.Pin{Commit: strings.Repeat("c", 40), Outcome: skills.OutcomeEmpty}
	got, inserted, err = s.PinSkills(ctx, later)
	if err != nil || inserted || got.Commit != in.Pin.Commit {
		t.Fatalf("a second pin for the run = %+v %v %v, want the first (D23)", got, inserted, err)
	}
	p, found, err := s.SkillPin(ctx, "aaaaaaa2")
	if err != nil || !found || len(p.Entries) != 2 || p.Entries[0].Name != "big" || p.Entries[1].Files[0].Path != "scripts/check.sh" {
		t.Fatalf("SkillPin = %+v %v %v", p, found, err)
	}
	text, sha, found, err := s.SkillText(ctx, "aaaaaaa2", "db-migration")
	if err != nil || !found || text != in.Pin.Entries[0].Text || sha != in.Pin.Entries[0].SHA256 {
		t.Fatalf("SkillText = %q %q %v %v", text, sha, found, err)
	}
	if _, _, found, _ := s.SkillText(ctx, "aaaaaaa2", "big"); found {
		t.Fatal("a refused skill has no text")
	}
	if _, found, _ := s.SkillPin(ctx, "bbbbbbb2"); found {
		t.Fatal("an unknown run has a pin")
	}
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: "ccccccc2", RoomID: "zzzzzzz2", Repository: "o/r", Role: "implementer", Pin: skillPin()}); !errors.Is(err, ErrNoRoom) {
		t.Fatalf("an unknown room: %v", err)
	}
}

func TestRecordSkillLoad(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: "aaaaaaa3", RoomID: room, Repository: "o/r", Role: "implementer", Pin: skillPin()}); err != nil {
		t.Fatal(err)
	}
	for _, o := range SkillLoadOutcomes {
		if err := s.RecordSkillLoad(ctx, "aaaaaaa3", "db-migration", o); err != nil {
			t.Fatalf("%s: %v", o, err)
		}
	}
	if err := s.RecordSkillLoad(ctx, "aaaaaaa3", "db-migration", "verdict"); err == nil {
		t.Fatal("an unknown outcome was stored")
	}
}

// SC-10: the broker appends and reads; it never rewrites a pin or a load.
func TestBrokerCannotRewriteSkillPins(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: "aaaaaaa4", RoomID: room, Repository: "o/r", Role: "implementer", Pin: skillPin()}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`UPDATE skill_pin_entries SET text = 'forged'`, `DELETE FROM skill_pin_entries`,
		`UPDATE skill_pins SET commit_sha = ''`, `DELETE FROM skill_pins`,
		`UPDATE skill_loads SET outcome = 'served'`, `DELETE FROM skill_loads`, `TRUNCATE skill_pins`,
	} {
		t.Run(sql, func(t *testing.T) {
			var pg *pgconn.PgError
			if err := inTx(ctx, s, sql); !errors.As(err, &pg) || pg.Code != "42501" {
				t.Fatalf("want SQLSTATE 42501, got %v", err)
			}
		})
	}
}

func TestSkillRefusalsMatchTheSchema(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	for i, code := range skills.Refusals {
		run := "aaaaab" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		p := skills.Pin{Commit: strings.Repeat("a", 40), Outcome: skills.OutcomeEmpty, Entries: []skills.Entry{{Name: "x", Refusal: code}}}
		if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: run, RoomID: room, Repository: "o/r", Role: "tester", Pin: p}); err != nil {
			t.Errorf("%s: %v", code, err)
		}
	}
}
```

Run ids in `TestSkillRefusalsMatchTheSchema` must match `^[a-z2-7]{8}$`: `aaaaab` plus two letters does. Add a retention case to the existing retention test that the lessons work added (`TestRetentionPurgesOnlyOldStoppedAndDismissed` is for lessons; find the room-expiry test in `internal/store/retention_test.go` that checks `lesson_recall_runs`, and assert `skill_pins` for the expired room is gone and for a live room is kept, in the same style).

- [ ] **Step 3: Run them to see them fail**

Run: `go test ./internal/store/ -run 'Skill'`
Expected: FAIL, `s.PinSkills undefined`. (Needs a running Docker daemon.)

- [ ] **Step 4: Implement `internal/store/skills.go`**

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Smana/maku/internal/skills"
)

// SkillLoadOutcomes are skill_loads.outcome's values, the schema's CHECK.
var SkillLoadOutcomes = []string{"served", "stopped", "unknown", "error"}

// SkillPinInput is one run's pin as the factory read it.
type SkillPinInput struct {
	RunID, RoomID, Repository, Role string
	Pin                             skills.Pin
}

// PinSkills stores in.Pin for in.RunID in one transaction. The first pin a run is given is the one
// it keeps (D23): a later call returns the stored pin and false. The answer carries no text.
func (s *Store) PinSkills(ctx context.Context, in SkillPinInput) (skills.Pin, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return skills.Pin{}, false, fmt.Errorf("store: pin skills: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `INSERT INTO skill_pins (run_id, room_id, repository, role, commit_sha, outcome)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (run_id) DO NOTHING`,
		in.RunID, in.RoomID, strings.ToLower(in.Repository), in.Role, in.Pin.Commit, in.Pin.Outcome)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23503" { // foreign_key_violation: no such room
			return skills.Pin{}, false, ErrNoRoom
		}
		return skills.Pin{}, false, fmt.Errorf("store: pin skills: %w", err)
	}
	if tag.RowsAffected() == 0 {
		p, _, err := skillPin(ctx, tx, in.RunID)
		return p, false, err
	}
	for _, e := range in.Pin.Entries {
		files := e.Files
		if files == nil {
			files = []skills.File{}
		}
		raw, err := json.Marshal(files)
		if err != nil {
			return skills.Pin{}, false, fmt.Errorf("store: pin skills: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO skill_pin_entries (run_id, name, offered, refusal, description, skill_md_sha256, text, files)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, in.RunID, e.Name, e.Offered, e.Refusal, e.Description, e.SHA256, e.Text, raw); err != nil {
			return skills.Pin{}, false, fmt.Errorf("store: pin skill entry: %w", err)
		}
	}
	p, _, err := skillPin(ctx, tx, in.RunID)
	if err != nil {
		return skills.Pin{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return skills.Pin{}, false, fmt.Errorf("store: pin skills commit: %w", err)
	}
	return p, true, nil
}

// SkillPin is runID's pin, entries in name order, without texts.
func (s *Store) SkillPin(ctx context.Context, runID string) (skills.Pin, bool, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return skills.Pin{}, false, fmt.Errorf("store: skill pin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return skillPin(ctx, tx, runID)
}

func skillPin(ctx context.Context, tx pgx.Tx, runID string) (skills.Pin, bool, error) {
	var p skills.Pin
	err := tx.QueryRow(ctx, `SELECT commit_sha, outcome FROM skill_pins WHERE run_id = $1`, runID).Scan(&p.Commit, &p.Outcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return skills.Pin{}, false, nil
	}
	if err != nil {
		return skills.Pin{}, false, fmt.Errorf("store: skill pin: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT name, offered, refusal, description, skill_md_sha256, files
		FROM skill_pin_entries WHERE run_id = $1 ORDER BY name`, runID)
	if err != nil {
		return skills.Pin{}, false, fmt.Errorf("store: skill pin entries: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e skills.Entry
		var raw []byte
		if err := rows.Scan(&e.Name, &e.Offered, &e.Refusal, &e.Description, &e.SHA256, &raw); err != nil {
			return skills.Pin{}, false, fmt.Errorf("store: skill pin entry: %w", err)
		}
		if err := json.Unmarshal(raw, &e.Files); err != nil {
			return skills.Pin{}, false, fmt.Errorf("store: skill pin files: %w", err)
		}
		if len(e.Files) == 0 {
			e.Files = nil
		}
		p.Entries = append(p.Entries, e)
	}
	return p, true, rows.Err()
}

// SkillText is the SKILL.md text and SHA-256 runID was offered under name; found is false for a
// skill not offered to the run.
func (s *Store) SkillText(ctx context.Context, runID, name string) (string, string, bool, error) {
	var text, sha string
	err := s.pool.QueryRow(ctx, `SELECT text, skill_md_sha256 FROM skill_pin_entries
		WHERE run_id = $1 AND name = $2 AND offered`, runID, name).Scan(&text, &sha)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("store: skill text: %w", err)
	}
	return text, sha, true, nil
}

// RecordSkillLoad appends one skill_load call of runID's.
func (s *Store) RecordSkillLoad(ctx context.Context, runID, name, outcome string) error {
	if !slices.Contains(SkillLoadOutcomes, outcome) {
		return fmt.Errorf("store: skill load outcome %q", outcome)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO skill_loads (run_id, name, outcome) VALUES ($1, $2, $3)`, runID, name, outcome); err != nil {
		return fmt.Errorf("store: record skill load: %w", err)
	}
	return nil
}
```

In `retention.go`, add `"skill_pins"` to the table list (line 86) and its migration to the comment above it:

```go
	// output_bundles, run_screenshots, lesson_recall_runs and skill_pins likewise, from
	// 20261113120000_output_bundles.sql, 20261126120000_run_screenshots.sql,
	// 20261202120000_lessons.sql and 20261212120000_run_skills.sql.
	for _, table := range []string{"output_bundles", "run_screenshots", "lesson_recall_runs", "skill_pins"} {
```

- [ ] **Step 5: Run the store tests**

Run: `go test -race ./internal/store/`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/store
git commit -m "feat(store): keep each run's skill pin and its loads"
```

---

### Task 6: the metrics

**Files:**
- Modify: `internal/metrics/metrics.go` (fields near `learningRecalls`, line 264; creation near line 433; outcome sets near line 559; methods after `LearningRecall`, line 1033), `internal/metrics/metrics_test.go`
- Modify: `internal/factory/fmetrics/fmetrics.go` (near `steeringReads`, line 544; method after `SteeringRead`, line 1597), `internal/factory/fmetrics/fmetrics_test.go`
- Modify: `internal/factory/reconciler/reconciler.go:115-155` (the `metrics` interface), `internal/factory/reconciler/reconciler_test.go` (`fakeMetrics`)
- Modify: `website/content/docs/reference/metrics.md`

**Interfaces:**
- Produces: `(*metrics.Set) SkillPin(ctx, outcome string)`; `(*metrics.Set) SkillLoad(ctx, outcome string)`; `(*fmetrics.Set) SkillRead(ctx, outcome string)`; reconciler `metrics` interface gains `SkillRead(ctx context.Context, outcome string)`.

- [ ] **Step 1: Write the failing tests**

In `internal/metrics/metrics_test.go`, beside `TestKnowledgeCallsCounter`:

```go
func TestSkillCounters(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.SkillPin(ctx, "pinned")
	s.SkillPin(ctx, "db-migration") // a skill name is never a label value
	s.SkillLoad(ctx, "served")
	s.SkillLoad(ctx, "stopped")
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_skill_pins_total{outcome="pinned"} 1`,
		`maku_rooms_skill_pins_total{outcome="other"} 1`,
		`maku_rooms_skill_loads_total{outcome="served"} 1`,
		`maku_rooms_skill_loads_total{outcome="stopped"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "db-migration") {
		t.Error("a skill name reached a label")
	}
}
```

In `internal/factory/fmetrics/fmetrics_test.go`, add `s.SkillRead(ctx, "pinned")` to `TestEverySection7MetricIsExposed`'s calls and `maku_factory_skill_reads_total` to the families it expects (follow that test's list shape).

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/metrics/ ./internal/factory/fmetrics/`
Expected: FAIL, `s.SkillPin undefined`, `s.SkillRead undefined`.

- [ ] **Step 3: Implement**

`internal/metrics/metrics.go` fields:

```go
	skillPins  metric.Int64Counter
	skillLoads metric.Int64Counter
```

Creation, before the `errors.Join` (line 439):

```go
	s.skillPins, err = meter.Int64Counter("rooms_skill_pins_total",
		metric.WithDescription("Run skill pins stored, by outcome: pinned, empty or unavailable (skills for task runs)."))
	check(err)
	s.skillLoads, err = meter.Int64Counter("rooms_skill_loads_total",
		metric.WithDescription("skill_load calls, by outcome: served, stopped, unknown or error (skills for task runs)."))
	check(err)
```

Outcome sets, beside `lessonRecallOutcomes`:

```go
	skillPinOutcomes  = map[string]bool{"pinned": true, "empty": true, "unavailable": true}
	skillLoadOutcomes = map[string]bool{"served": true, "stopped": true, "unknown": true, "error": true}
```

Methods:

```go
// SkillPin counts one run's pin as the broker stored it. No skill or repository label.
func (s *Set) SkillPin(ctx context.Context, outcome string) {
	s.skillPins.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", closed(skillPinOutcomes, outcome))))
}

// SkillLoad counts one skill_load call. No skill or repository label.
func (s *Set) SkillLoad(ctx context.Context, outcome string) {
	s.skillLoads.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", closed(skillLoadOutcomes, outcome))))
}
```

`internal/factory/fmetrics/fmetrics.go`, field `skillReads metric.Int64Counter`, created beside `steeringReads`:

```go
	s.skillReads, err = meter.Int64Counter("agent_factory_skill_reads_total",
		metric.WithDescription("Run skill pins read from the default branch at run creation, by outcome: pinned, empty or unavailable (skills for task runs)."))
	check(err)
```

and the method:

```go
// SkillRead counts one run's skill pin read on the default branch at run creation.
func (s *Set) SkillRead(ctx context.Context, outcome string) {
	s.skillReads.Add(ctx, 1, metric.WithAttributes(
		attribute.String("outcome", oneOf(outcome, []string{"pinned", "empty", "unavailable"})), s.repoOf(ctx)))
}
```

Reconciler: add `SkillRead(ctx context.Context, outcome string)` to the `metrics` interface (`reconciler.go`, beside `SteeringRead`) and to `fakeMetrics`:

```go
func (m *fakeMetrics) SkillRead(_ context.Context, outcome string) {
	m.add("skill_read " + outcome)
}
```

`website/content/docs/reference/metrics.md`: add, in the broker's table after the `maku_learning_*` rows,

```markdown
| `maku_rooms_skill_pins_total` | counter | `outcome` | Run skill pins stored at run creation (`pinned`, `empty`, `unavailable`, `other`) |
| `maku_rooms_skill_loads_total` | counter | `outcome` | `skill_load` calls (`served`, `stopped`, `unknown`, `error`, `other`) |
```

and, in the factory's table after `maku_factory_steering_reads_total`,

```markdown
| `maku_factory_skill_reads_total` | counter | `outcome`, `repository` | Run skill pins read on the default branch at run creation: `pinned` (at least one skill offered), `empty`, or `unavailable` (GitHub or the broker did not answer; the run starts without skills) |
```

- [ ] **Step 4: Run the tests**

Run: `go test -race ./internal/metrics/ ./internal/factory/fmetrics/ ./internal/factory/reconciler/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/metrics internal/factory/fmetrics internal/factory/reconciler/reconciler.go internal/factory/reconciler/reconciler_test.go website/content/docs/reference/metrics.md
git commit -m "feat(metrics): count run skill pins, reads and loads"
```

---

### Task 7: the broker's pin route and the factory's client

**Files:**
- Create: `internal/bridgeapi/skills.go`, `internal/bridgeapi/skills_test.go`
- Modify: `internal/bridgeapi/server.go` (field beside `Lessons`, line 160; route beside the lesson routes, line 213)
- Create: `internal/factory/rooms/skills.go`, `internal/factory/rooms/skills_test.go`
- Modify: `internal/app/broker.go:351-363`

**Interfaces:**
- Consumes: Task 1's `skills.Pin`; Task 4's `envelope.SkillRecord`; Task 5's `store.SkillPinInput`; Task 6's `SkillPin`.
- Produces: broker route `POST /v1/skills/pin`, body `{"roomID","runID","repository","role","pin"}`, answer `{"commit","outcome","offered":[names]}`, the factory principal only; `bridgeapi.SkillPins interface{ PinSkills(ctx, store.SkillPinInput) (skills.Pin, bool, error) }`; `Server.SkillPins`; `rooms.SkillPinRequest`, `rooms.SkillPinResult{Commit, Outcome string; Offered []string}`, `(*rooms.Client) PinSkills(ctx, SkillPinRequest) (SkillPinResult, error)`.

- [ ] **Step 1: Write the failing route test**

Model it on `TestRecallRouteBounds` in `internal/bridgeapi/lessons_test.go:348`: read how it builds a `Server` with a system authenticator that admits the factory principal (`OutputClient`), sends the request and reads the answer, and reuse its helpers by name. Write one `t.Run` per numbered case below, each asserting what the case states; the fake store and the case list:

```go
// SPDX-License-Identifier: Apache-2.0

package bridgeapi

// fakeSkillPins records the input and answers as the store does: the first pin wins.
type fakeSkillPins struct {
	got  []store.SkillPinInput
	pins map[string]skills.Pin
}

func (f *fakeSkillPins) PinSkills(_ context.Context, in store.SkillPinInput) (skills.Pin, bool, error) {
	f.got = append(f.got, in)
	if p, ok := f.pins[in.RunID]; ok {
		return p, false, nil
	}
	if f.pins == nil {
		f.pins = map[string]skills.Pin{}
	}
	stored := in.Pin
	for i := range stored.Entries {
		stored.Entries[i].Text = ""
	}
	f.pins[in.RunID] = stored
	return stored, true, nil
}

func TestPinSkillsRoute(t *testing.T) {
	// Cases, each asserting the status, the stored input and the room's appended events:
	//  1. the factory pins two offered and one refused: 200, {"commit", "outcome":"pinned","offered":[a,b]};
	//     one skills_pinned message by system:room-broker, origin broker, client "broker:skills:<run>",
	//     whose Skill record lists a, b and the refusal, and whose text names them and no SKILL.md text.
	//  2. the same run again: 200 with the first pin, no second message.
	//  3. an offered text holding SECRET (fakeRedactor): that entry is stored refused secret_found, the
	//     others offered; the answer omits it.
	//  4. a principal other than the factory: 403 not_permitted, nothing stored.
	//  5. a pin that fails skills.Pin.Validate (text hash mismatch), a bad room id, role "judge",
	//     an unknown field: 400 bad_message, nothing stored.
	//  6. Server.SkillPins nil: 404.
}
```

Write each case as a `t.Run` with the request body built from a `skills.Pin` value marshalled to JSON. Assert that `strings.Contains` of every appended payload is false for the offered `SKILL.md` body.

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/bridgeapi/ -run TestPinSkillsRoute`
Expected: FAIL, `undefined: Server.SkillPins` (or the route answering 404 for every case).

- [ ] **Step 3: Implement the route**

`internal/bridgeapi/skills.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

// maxSkillPinBody bounds a pin: 20 offered SKILL.md texts of 32 KiB, their file lists, and the refused.
const maxSkillPinBody = 2 << 20

// SkillPins stores a run's skill pin; *store.Store implements it.
type SkillPins interface {
	PinSkills(ctx context.Context, in store.SkillPinInput) (skills.Pin, bool, error)
}

// pinSkills: POST /v1/skills/pin, the factory alone (skills for task runs). The factory read the
// pin on the default branch when it started the run; the broker refuses an offered skill whose text
// the redactor flags, stores the pin, and on the first store appends skills_pinned to the room.
func (s *Server) pinSkills(w http.ResponseWriter, r *http.Request) {
	p, ok := s.systemAuth(w, r)
	if !ok {
		return
	}
	if s.OutputClient == "" || p.ID != s.OutputClient {
		fail(w, http.StatusForbidden, wire.ReasonNotPermitted)
		return
	}
	release, ok := s.admit(w, p.ID)
	if !ok {
		return
	}
	defer release()
	if s.SkillPins == nil {
		http.NotFound(w, r)
		return
	}
	var in struct {
		RoomID     string     `json:"roomID"`
		RunID      string     `json:"runID"`
		Repository string     `json:"repository"`
		Role       string     `json:"role"`
		Pin        skills.Pin `json:"pin"`
	}
	if !decodeLessonBody(w, r, &in) {
		return
	}
	if !envelope.ValidID(in.RoomID) || !envelope.ValidID(in.RunID) || !validLessonRepo(in.Repository) ||
		!slices.Contains(skills.RunRoles, in.Role) || in.Pin.Validate() != nil {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	pin, err := s.withoutSecrets(r.Context(), in.Pin)
	if err != nil {
		s.log().Error("pin skills: redact", "room", in.RoomID, "run", in.RunID, errAttr(err))
		fail(w, http.StatusServiceUnavailable, wire.ReasonLogUnavailable)
		return
	}
	stored, inserted, err := s.SkillPins.PinSkills(r.Context(), store.SkillPinInput{RunID: in.RunID, RoomID: in.RoomID,
		Repository: in.Repository, Role: in.Role, Pin: pin})
	if err != nil {
		s.logFailure(w, err, "pin skills", "room", in.RoomID, "run", in.RunID)
		return
	}
	if inserted {
		if err := s.appendPinned(r.Context(), in.RoomID, in.RunID, in.Role, stored); err != nil {
			s.log().Warn("pin skills: room message not appended", "room", in.RoomID, "run", in.RunID, errAttr(err))
		}
		if s.Metrics != nil {
			s.Metrics.SkillPin(r.Context(), stored.Outcome)
		}
	}
	out := struct {
		Commit  string   `json:"commit"`
		Outcome string   `json:"outcome"`
		Offered []string `json:"offered"`
	}{Commit: stored.Commit, Outcome: stored.Outcome, Offered: []string{}}
	for _, e := range stored.Offered() {
		out.Offered = append(out.Offered, e.Name)
	}
	reply(w, http.StatusOK, out)
}

// withoutSecrets refuses, as secret_found, every offered skill whose SKILL.md the redactor flags:
// nothing unredacted is stored. A pin left with nothing offered becomes empty.
func (s *Server) withoutSecrets(ctx context.Context, p skills.Pin) (skills.Pin, error) {
	if s.Redactor == nil {
		return p, nil
	}
	offered := 0
	for i, e := range p.Entries {
		if !e.Offered {
			continue
		}
		raw, err := json.Marshal(map[string]string{"text": e.Text})
		if err != nil {
			return skills.Pin{}, err
		}
		_, found, err := s.Redactor.Payload(ctx, raw)
		if err != nil {
			return skills.Pin{}, err
		}
		if len(found) > 0 {
			p.Entries[i] = skills.Entry{Name: e.Name, Description: e.Description, Refusal: skills.RefusedSecret}
			continue
		}
		offered++
	}
	if offered == 0 && p.Outcome == skills.OutcomePinned {
		p.Outcome = skills.OutcomeEmpty
	}
	return p, nil
}

// appendPinned writes the run's skills_pinned message: names and codes, by the broker's origin, at
// client seq 1, so a retried call appends nothing twice.
func (s *Server) appendPinned(ctx context.Context, room, run, role string, p skills.Pin) error {
	rec := envelope.SkillRecord{Commit: p.Commit, Role: role, Outcome: p.Outcome}
	for _, e := range p.Entries {
		if e.Offered {
			rec.Offered = append(rec.Offered, e.Name)
		} else {
			rec.Refused = append(rec.Refused, envelope.SkillRefusal{Name: e.Name, Code: e.Refusal})
		}
	}
	if err := rec.Validate(envelope.KindSkillsPinned); err != nil {
		return err
	}
	_, _, err := s.Log.Append(ctx, envelope.Draft{RoomID: room, RunID: run,
		Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: envelope.BrokerActor},
		Type:  envelope.Message, Origin: envelope.OriginBroker, OriginClient: "broker:skills:" + run, OriginSeq: 1,
		Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindSkillsPinned, Delivery: envelope.DeliveryNone,
			Text: pinnedText(rec), Skill: &rec})})
	return err
}

// pinnedText is the room's line for a pin: names, a short commit and codes, all from closed shapes.
func pinnedText(rec envelope.SkillRecord) string {
	short := rec.Commit
	if len(short) > 7 {
		short = short[:7]
	}
	switch {
	case rec.Outcome == skills.OutcomeUnavailable:
		return fmt.Sprintf("Skills for this %s run: unavailable (the default branch could not be read). It runs without skills.", rec.Role)
	case len(rec.Offered) == 0 && len(rec.Refused) == 0:
		return fmt.Sprintf("Skills for this %s run: none marked at %s.", rec.Role, short)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Skills for this %s run, from %s: ", rec.Role, short)
	if len(rec.Offered) > 0 {
		b.WriteString("offered " + strings.Join(rec.Offered, ", "))
	} else {
		b.WriteString("none offered")
	}
	if len(rec.Refused) > 0 {
		parts := make([]string, 0, len(rec.Refused))
		for _, x := range rec.Refused {
			parts = append(parts, x.Name+" ("+x.Code+")")
		}
		b.WriteString("; not offered " + strings.Join(parts, ", "))
	}
	b.WriteString(".")
	return b.String()
}
```

`decodeLessonBody` and `validLessonRepo` are the lesson routes' helpers (`lessons.go:90`, `:103`). If `s.Metrics`' type does not have `SkillPin` through its interface, add `SkillPin(ctx context.Context, outcome string)` to the interface `Server.Metrics` is declared with in `server.go`.

`server.go`: field

```go
	// SkillPins stores a run's skill pin, from the factory alone (skills for task runs); nil serves 404.
	SkillPins SkillPins
```

and route

```go
	mux.HandleFunc("POST /v1/skills/pin", s.bounded(maxSkillPinBody, s.pinSkills))
```

`internal/app/broker.go`, after `api.Metrics = m`:

```go
	api.SkillPins = st // run skill pins, from the factory alone (skills for task runs)
```

- [ ] **Step 4: Write the client and its test**

`internal/factory/rooms/skills.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"context"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/skills"
)

const (
	skillsPinRoute = "/v1/skills/pin"
	maxSkillReply  = 16 << 10
)

// SkillPinRequest is one run's pin, read on the default branch when the factory started it.
type SkillPinRequest struct {
	RoomID     string     `json:"roomID"`
	RunID      string     `json:"runID"`
	Repository string     `json:"repository"`
	Role       string     `json:"role"`
	Pin        skills.Pin `json:"pin"`
}

// SkillPinResult is the pin the broker keeps for the run: the first it was given.
type SkillPinResult struct {
	Commit  string   `json:"commit"`
	Outcome string   `json:"outcome"`
	Offered []string `json:"offered"`
}

// PinSkills stores the run's pin on the broker and returns the one it keeps.
func (c *Client) PinSkills(ctx context.Context, in SkillPinRequest) (SkillPinResult, error) {
	if !envelope.ValidID(in.RoomID) || !envelope.ValidID(in.RunID) {
		return SkillPinResult{}, fmt.Errorf("rooms: pin skills: bad room or run id")
	}
	var out SkillPinResult
	if err := c.call(ctx, http.MethodPost, skillsPinRoute, skillsPinRoute, in.RoomID, "", in, maxSkillReply, &out); err != nil {
		return SkillPinResult{}, err
	}
	return out, nil
}
```

Its test mirrors the `Recall` client test in `internal/factory/rooms/lessons_test.go` (find it by `Recall(`): an `httptest.NewTLSServer` answering `POST /v1/skills/pin`, asserting the request body round-trips the pin and the answer decodes; a 400 answer is an error.

- [ ] **Step 5: Run the tests**

Run: `go test -race ./internal/bridgeapi/ ./internal/factory/rooms/ ./internal/app/`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/bridgeapi internal/factory/rooms internal/app/broker.go
git commit -m "feat(broker): store a run's skill pin from the factory"
```

---

### Task 8: the factory pins a run's skills at start

**Files:**
- Modify: `internal/runwatch/run.go` (constants near line 33; `Run` field near line 103; parse near line 164), its test
- Modify: `internal/factory/runs/runs.go` (`AnnSkills` near line 84; `Spec.SkillsCommit` near line 187; annotation write near line 455; CREATE-only list line 727), `internal/factory/runs/runs_test.go`
- Create: `internal/factory/reconciler/skills.go`, `internal/factory/reconciler/skills_test.go`
- Modify: `internal/factory/reconciler/reconciler.go` (fields beside `Lessons`, line 242), `internal/factory/reconciler/implement.go:451`
- Modify: `internal/app/factory.go:568` and the `conns` reader wiring

**Interfaces:**
- Consumes: Task 3's `skillpin.Reader`; Task 7's `rooms.Client.PinSkills`; Task 6's `SkillRead`; Task 1's `skills.ForRun`.
- Produces: `runwatch.SkillsAnnotation = "agents.ogenki.io/skills"`; `runwatch.Run.SkillsCommit string` (a full sha, else ""); `runs.AnnSkills`; `runs.Spec.SkillsCommit`; reconciler interfaces `SkillReader{ Pin(ctx, repository, role string) (skills.Pin, error) }`, `SkillPinStore{ PinSkills(ctx, rooms.SkillPinRequest) (rooms.SkillPinResult, error) }`; fields `Reconciler.Skills`, `Reconciler.SkillPins`; `(*Reconciler) pinSkills(ctx, t *v1alpha1.Task, s *runs.Spec)`.

- [ ] **Step 1: Write the failing tests**

`internal/runwatch` — beside the test that reads `ForgeAPIAnnotation`, a table case: a claim annotated `agents.ogenki.io/skills: <40 hex>` reads `SkillsCommit` as that sha; `"main"` or `"abc"` reads `""`.

`internal/factory/runs` — beside the test for `ForgeAPIDeny`: a `Spec{SkillsCommit: sha}` renders the annotation; an empty one renders none; `Client.Annotate` refuses `AnnSkills` as CREATE-only.

`internal/factory/reconciler/skills_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/skills"
)

type fakeSkillReader struct {
	pin   skills.Pin
	err   error
	roles []string
}

func (f *fakeSkillReader) Pin(_ context.Context, _, role string) (skills.Pin, error) {
	f.roles = append(f.roles, role)
	return f.pin, f.err
}

type fakeSkillPins struct {
	got []rooms.SkillPinRequest
	res rooms.SkillPinResult
	err error
}

func (f *fakeSkillPins) PinSkills(_ context.Context, in rooms.SkillPinRequest) (rooms.SkillPinResult, error) {
	f.got = append(f.got, in)
	return f.res, f.err
}

func TestPinSkills(t *testing.T) {
	commit := strings.Repeat("a", 40)
	pinned := skills.Pin{Commit: commit, Outcome: skills.OutcomePinned}
	for _, tc := range []struct {
		name        string
		role, pers  string
		reader      *fakeSkillReader
		pins        *fakeSkillPins
		wantCommit  string
		wantPosted  string // the outcome posted, "" for none
		wantMetric  string
	}{
		{"offered", "implementer", "implementer", &fakeSkillReader{pin: pinned},
			&fakeSkillPins{res: rooms.SkillPinResult{Commit: commit, Outcome: "pinned", Offered: []string{"a"}}}, commit, "pinned", "skill_read pinned"},
		{"nothing marked", "reviewer", "reviewer", &fakeSkillReader{pin: skills.Pin{Commit: commit, Outcome: skills.OutcomeEmpty}},
			&fakeSkillPins{res: rooms.SkillPinResult{Commit: commit, Outcome: "empty"}}, "", "empty", "skill_read empty"},
		{"GitHub fails: posted unavailable, run starts", "tester", "tester", &fakeSkillReader{err: errors.New("502")},
			&fakeSkillPins{res: rooms.SkillPinResult{Outcome: "unavailable"}}, "", "unavailable", "skill_read unavailable"},
		{"the broker fails: no annotation", "implementer", "implementer", &fakeSkillReader{pin: pinned},
			&fakeSkillPins{err: errors.New("503")}, "", "pinned", "skill_read pinned"},
		{"the broker keeps an earlier pin", "implementer", "implementer", &fakeSkillReader{pin: pinned},
			&fakeSkillPins{res: rooms.SkillPinResult{Commit: strings.Repeat("b", 40), Outcome: "pinned", Offered: []string{"a"}}}, strings.Repeat("b", 40), "pinned", "skill_read pinned"},
		{"a scoper never reads", "triager", "scoper", &fakeSkillReader{pin: pinned}, &fakeSkillPins{}, "", "", ""},
		{"a judge never reads", "reviewer", "judge", &fakeSkillReader{pin: pinned}, &fakeSkillPins{}, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tk := issueTask("3buqdlot", 7, "fix it")
			tk.Status.RoomRef = "3buqdlot"
			g := newRig(t, tk)
			g.r.Skills, g.r.SkillPins = tc.reader, tc.pins
			s := runs.Spec{RunID: rid(0), Role: tc.role, Persona: tc.pers, Repository: tk.Spec.Repository}
			g.r.pinSkills(t.Context(), tk, &s)
			if s.SkillsCommit != tc.wantCommit {
				t.Fatalf("SkillsCommit %q, want %q", s.SkillsCommit, tc.wantCommit)
			}
			switch {
			case tc.wantPosted == "" && len(tc.pins.got) != 0:
				t.Fatalf("posted %+v", tc.pins.got)
			case tc.wantPosted != "" && (len(tc.pins.got) != 1 || tc.pins.got[0].Pin.Outcome != tc.wantPosted || tc.pins.got[0].RunID != rid(0) || tc.pins.got[0].RoomID != "3buqdlot"):
				t.Fatalf("posted %+v, want outcome %s", tc.pins.got, tc.wantPosted)
			}
			if tc.wantMetric != "" && !g.metrics.has(tc.wantMetric) {
				t.Fatalf("metric %q not recorded", tc.wantMetric)
			}
		})
	}
	t.Run("off when unwired", func(t *testing.T) {
		tk := issueTask("3buqdlot", 7, "fix it")
		g := newRig(t, tk)
		s := runs.Spec{RunID: rid(0), Role: "implementer"}
		g.r.pinSkills(t.Context(), tk, &s)
		if s.SkillsCommit != "" {
			t.Fatal("pinned without a reader")
		}
	})
}
```

Adapt `g.metrics.has` to the helper `fakeMetrics` actually exposes (read its definition near `reconciler_test.go:400`; it records strings through `add`).

Add one rig-level case beside the existing implementer start tests (search `reconciler_test.go` for a test that reconciles an issue task to its first implementer claim and reads `g.runs.specs`): with `g.r.Skills` and `g.r.SkillPins` set to fakes offering one skill, the created implementer spec carries `SkillsCommit`.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/runwatch/ ./internal/factory/runs/ ./internal/factory/reconciler/ -run 'Skill'`
Expected: FAIL, undefined names.

- [ ] **Step 3: Implement**

`internal/runwatch/run.go`, beside `ForgeAPIAnnotation`:

```go
	// SkillsAnnotation is the commit a run's skills were pinned at, set by the factory at CREATE when
	// at least one skill was offered (skills for task runs): :8090 lists skill_list and skill_load to
	// that run alone.
	SkillsAnnotation = "agents.ogenki.io/skills"
```

`Run` field, beside `ForgeAPIDenied`:

```go
	// SkillsCommit is SkillsAnnotation when it is a full 40-hex sha, else "": the run was offered skills.
	SkillsCommit string
```

and where `ForgeAPIDenied` is parsed (line 164):

```go
	if c := ann[SkillsAnnotation]; commitRE.MatchString(c) {
		r.SkillsCommit = c
	}
```

If `run.go` has no full-sha regexp yet, reuse the one `Head` is checked with (search for how `Head` is validated in that file) rather than adding a second.

`internal/factory/runs/runs.go`: `AnnSkills = runwatch.SkillsAnnotation` beside `AnnForgeAPI`; in `Spec`:

```go
	// SkillsCommit writes AnnSkills: the commit the run's offered skills were pinned at. CREATE only.
	SkillsCommit string
```

in the annotation builder, after the `ForgeAPIDeny` block:

```go
	if s.SkillsCommit != "" {
		ann[AnnSkills] = s.SkillsCommit
	}
```

and `AnnSkills` appended to the CREATE-only list in `Annotate` (line 727).

`internal/factory/reconciler/skills.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"time"

	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/skills"
)

// skillPinTimeout bounds the default-branch read and the broker's store together: past it the run
// starts without skills, as it does without lessons when recall fails.
const skillPinTimeout = 10 * time.Second

// SkillReader reads the run skills a role is offered on a repository's default branch;
// *skillpin.Reader implements it.
type SkillReader interface {
	Pin(ctx context.Context, repository, role string) (skills.Pin, error)
}

// SkillPinStore keeps a run's pin on the broker; *rooms.Client implements it.
type SkillPinStore interface {
	PinSkills(ctx context.Context, in rooms.SkillPinRequest) (rooms.SkillPinResult, error)
}

var _ SkillPinStore = (*rooms.Client)(nil)

// pinSkills reads s's skills on the default branch and stores the pin on the broker before the claim
// exists (skills for task runs, D8). The run is offered skills only when the broker answers with at
// least one: s then carries the commit, which :8090 reads off the claim. Any failure is logged and
// the run starts without skills.
func (r *Reconciler) pinSkills(ctx context.Context, t *v1alpha1.Task, s *runs.Spec) {
	if r.Skills == nil || r.SkillPins == nil || !skills.ForRun(s.Role, s.Persona) || t.Status.RoomRef == "" {
		return
	}
	pctx, cancel := context.WithTimeout(ctx, skillPinTimeout)
	defer cancel()
	pin, err := r.Skills.Pin(pctx, t.Spec.Repository, s.Role)
	if err != nil {
		r.log().Warn("run skills not read; the run starts without skills", "task.id", t.Name, "run.id", s.RunID, "role", s.Role, "err", err)
		pin = skills.Pin{Outcome: skills.OutcomeUnavailable}
	}
	record(ctx, func(ctx context.Context) { r.Metrics.SkillRead(ctx, pin.Outcome) })
	res, err := r.SkillPins.PinSkills(pctx, rooms.SkillPinRequest{RoomID: t.Status.RoomRef, RunID: s.RunID,
		Repository: t.Spec.Repository, Role: s.Role, Pin: pin})
	if err != nil {
		r.log().Warn("run skills not stored on the broker; the run starts without skills", "task.id", t.Name, "run.id", s.RunID, "err", err)
		return
	}
	if res.Outcome == skills.OutcomePinned && len(res.Offered) > 0 && skills.ValidCommit(res.Commit) {
		s.SkillsCommit = res.Commit
	}
}
```

`reconciler.go`, beside `Lessons`:

```go
	// Skills reads a run's skills on the default branch and SkillPins keeps the pin on the broker
	// (skills for task runs); either nil offers no run a skill.
	Skills    SkillReader
	SkillPins SkillPinStore
```

`implement.go`, after `r.markForgeAPI(cfg, t, &s)` (line 451):

```go
	r.pinSkills(ctx, t, &s) // skills for task runs: read on the default branch, stored on the broker
```

`internal/app/factory.go`, where the reconciler is built (line 568), add `SkillPins: broker,` and `Skills: &skillpin.Reader{Sources: ...}` with a `Sources` func built from the same per-repository connections the API's `Forges` uses (lines 680-686):

```go
		Skills: &skillpin.Reader{Sources: func(repo string) (skillpin.Source, bool) {
			c, ok := conns.get(repo)
			if !ok || c.gh == nil {
				return nil, false // never a typed-nil *forge.GitHub (C24)
			}
			return c.gh, true
		}},
```

If `conns` is built after the reconciler, move this assignment to just after `conns` exists (`r.Skills = ...`), as the code does for other late fields.

- [ ] **Step 4: Run the tests**

Run: `go test -race ./internal/runwatch/ ./internal/factory/runs/ ./internal/factory/reconciler/ ./internal/app/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/runwatch internal/factory/runs internal/factory/reconciler internal/app/factory.go
git commit -m "feat(factory): pin a run's skills when it starts"
```

---

### Task 9: `skill_list` and `skill_load` on `:8090`

**Files:**
- Create: `internal/mcp/skills.go`, `internal/mcp/skills_test.go`
- Modify: `internal/app/mcp.go:98-100` (append the tools), `internal/runctl/pod.go:114-115`, `internal/runctl/roomtools_test.go:147,176`

**Interfaces:**
- Consumes: Task 5's `SkillPin`, `SkillText`, `RecordSkillLoad`; Task 4's `SkillRecord`; Task 8's `runwatch.Run.SkillsCommit`; Task 6's `SkillLoad`.
- Produces: `mcp.SkillStore interface{ SkillPin(ctx, runID string) (skills.Pin, bool, error); SkillText(ctx, runID, name string) (string, string, bool, error); RecordSkillLoad(ctx, runID, name, outcome string) error }`; `mcp.SkillTools(st SkillStore, log Log, now func() time.Time, count func(context.Context, string)) []Tool`; `SkillsDir = "/workspace/skills"`.

- [ ] **Step 1: Write the failing tests**

```go
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/skills"
)

type fakeSkillStore struct {
	pin   skills.Pin
	texts map[string]string
	loads []string
}

func (f *fakeSkillStore) SkillPin(_ context.Context, _ string) (skills.Pin, bool, error) {
	return f.pin, f.pin.Outcome != "", nil
}

func (f *fakeSkillStore) SkillText(_ context.Context, _, name string) (string, string, bool, error) {
	t, ok := f.texts[name]
	return t, skills.SHA256Hex([]byte(t)), ok, nil
}

func (f *fakeSkillStore) RecordSkillLoad(_ context.Context, _, name, outcome string) error {
	f.loads = append(f.loads, name+" "+outcome)
	return nil
}

func skillsCaller() Caller {
	c := impl
	c.Run.SkillsCommit = strings.Repeat("a", 40)
	return c
}

func TestSkillToolsAreServedToAPinnedRunOnly(t *testing.T) {
	tools := SkillTools(&fakeSkillStore{}, &memLog{}, time.Now, nil)
	list, load := tool(tools, "skill_list"), tool(tools, "skill_load")
	if !list.HarnessOnly || list.Action != policy.Read || load.HarnessOnly || load.Action != policy.Read {
		t.Fatalf("list %+v load %+v", list, load)
	}
	if load.servedTo(impl.Run, false) || list.servedTo(impl.Run, true) {
		t.Fatal("served to a run with no pinned skill")
	}
	if !load.servedTo(skillsCaller().Run, false) || !list.servedTo(skillsCaller().Run, true) || list.servedTo(skillsCaller().Run, false) {
		t.Fatal("skill_load is the model's, skill_list the harness's")
	}
	triager := skillsCaller()
	triager.Run.Role = "triager"
	if load.servedTo(triager.Run, false) {
		t.Fatal("served to a triager")
	}
}

func TestSkillListAnswersTheOfferedSkills(t *testing.T) {
	text := "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\n"
	st := &fakeSkillStore{pin: skills.Pin{Commit: strings.Repeat("a", 40), Outcome: "pinned", Entries: []skills.Entry{
		{Name: "a", Description: "Use for a.", Offered: true, SHA256: skills.SHA256Hex([]byte(text)), Files: []skills.File{{Path: "run.sh", Size: 3, SHA256: strings.Repeat("b", 64)}}},
		{Name: "big", Refusal: "file_too_large"},
	}}}
	out, err := tool(SkillTools(st, &memLog{}, time.Now, nil), "skill_list").Call(t.Context(), skillsCaller(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(out)
	if !strings.Contains(string(got), `"name":"a"`) || strings.Contains(string(got), "big") || !strings.Contains(string(got), `"commit":"`+strings.Repeat("a", 40)) {
		t.Fatalf("%s", got)
	}
}

func TestSkillLoad(t *testing.T) {
	text := "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\nRun scripts/check.sh.\n"
	for _, tc := range []struct {
		name, args, wantLoad string
		wantErr              bool
		wantEvent            bool
	}{
		{"served", `{"name":"a"}`, "a served", false, true},
		{"not in the pin", `{"name":"b"}`, "b unknown", true, false},
		{"a name that is not one", `{"name":"../a"}`, "", true, false},
		{"an extra argument", `{"name":"a","run":"x"}`, "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeSkillStore{pin: skills.Pin{Commit: strings.Repeat("a", 40), Outcome: "pinned"}, texts: map[string]string{"a": text}}
			log := &memLog{}
			var counted []string
			out, err := tool(SkillTools(st, log, time.Now, func(_ context.Context, o string) { counted = append(counted, o) }), "skill_load").
				Call(t.Context(), skillsCaller(), json.RawMessage(tc.args))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err %v", err)
			}
			if tc.wantLoad != "" && (len(st.loads) != 1 || st.loads[0] != tc.wantLoad) {
				t.Fatalf("loads %v", st.loads)
			}
			if tc.wantEvent != (len(log.drafts) == 1) {
				t.Fatalf("events %d", len(log.drafts))
			}
			if tc.wantEvent {
				got, _ := json.Marshal(out)
				if !strings.Contains(string(got), "Run scripts/check.sh.") || !strings.Contains(string(got), "/workspace/skills/a") {
					t.Fatalf("answer %s", got)
				}
				var p envelope.MessagePayload
				_ = json.Unmarshal(log.drafts[0].Payload, &p)
				if p.Kind != envelope.KindSkillLoaded || p.Skill == nil || p.Skill.Name != "a" || strings.Contains(string(log.drafts[0].Payload), "Run scripts") {
					t.Fatalf("event %s", log.drafts[0].Payload)
				}
			}
			if tc.wantLoad != "" && len(counted) != 1 {
				t.Fatalf("counted %v", counted)
			}
		})
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/mcp/ -run Skill`
Expected: FAIL, `undefined: SkillTools`.

- [ ] **Step 3: Implement**

```go
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/skills"
)

// SkillsDir is where the bootstrap writes an offered skill's files, read-only, outside the clone.
const SkillsDir = "/workspace/skills"

// SkillStore is the run's pin and its loads; *store.Store implements it.
type SkillStore interface {
	SkillPin(ctx context.Context, runID string) (skills.Pin, bool, error)
	SkillText(ctx context.Context, runID, name string) (text, sha256 string, found bool, err error)
	RecordSkillLoad(ctx context.Context, runID, name, outcome string) error
}

// skillRoles list the two tools; a run gets them only when the factory pinned it at least one skill.
var skillRoles = []string{"implementer", "tester", "reviewer"}

func pinned(run runwatch.Run) bool { return run.SkillsCommit != "" }

// SkillTools are skill_list, the harness's own read of the run's offered skills before the agent
// starts, and skill_load, the model's: the reviewed SKILL.md of the run's pinned commit, counted and
// recorded in the room. count may be nil.
func SkillTools(st SkillStore, log Log, now func() time.Time, count func(context.Context, string)) []Tool {
	if count == nil {
		count = func(context.Context, string) {}
	}
	return []Tool{
		{Name: "skill_list", Roles: skillRoles, Action: policy.Read, HarnessOnly: true, Gate: pinned,
			Description: "The run's offered skills: names, descriptions and file hashes at the pinned commit.",
			InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`),
			Call: func(ctx context.Context, c Caller, _ json.RawMessage) (any, error) {
				p, _, err := st.SkillPin(ctx, c.Run.ID)
				if err != nil {
					return nil, err
				}
				type item struct {
					Name        string        `json:"name"`
					Description string        `json:"description"`
					Files       []skills.File `json:"files"`
				}
				out := struct {
					Commit string `json:"commit"`
					Skills []item `json:"skills"`
				}{Commit: p.Commit, Skills: []item{}}
				for _, e := range p.Offered() {
					out.Skills = append(out.Skills, item{Name: e.Name, Description: e.Description, Files: e.Files})
				}
				return out, nil
			}},
		{Name: "skill_load", Roles: skillRoles, Action: policy.Read, Gate: pinned,
			Description: "Load one of the repository skills listed in your rules, by name, before starting work that matches it. Returns its SKILL.md as reviewed on the default branch, and where its files are.",
			InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["name"],"properties":{"name":{"type":"string","maxLength":64}}}`),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (any, error) {
				var a struct {
					Name string `json:"name"`
				}
				if mcpwire.DecodeArgs(args, &a) != nil || !skills.ValidName(a.Name) {
					return nil, argError("name is one of the skills listed in your rules")
				}
				text, sha, found, err := st.SkillText(ctx, c.Run.ID, a.Name)
				outcome := "served"
				switch {
				case err != nil:
					outcome = "error"
				case !found:
					outcome = "unknown"
				case skills.SHA256Hex([]byte(text)) != sha:
					outcome, err = "error", errors.New("skill_load: the stored text does not match its pin")
				}
				count(ctx, outcome)
				if rerr := st.RecordSkillLoad(ctx, c.Run.ID, a.Name, outcome); rerr != nil && err == nil {
					err = rerr
				}
				if outcome == "unknown" {
					return nil, argError("no such skill for this run")
				}
				if err != nil {
					return nil, err
				}
				rec := envelope.SkillRecord{Commit: c.Run.SkillsCommit, Name: a.Name}
				if _, _, err := log.Append(ctx, envelope.Draft{RoomID: c.Run.Room, RunID: c.Run.ID,
					Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: envelope.BrokerActor},
					Type:  envelope.Message, Origin: envelope.OriginBroker,
					OriginClient: "broker:skill-load:" + c.Run.ID, OriginSeq: now().UnixNano(),
					Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindSkillLoaded, Delivery: envelope.DeliveryNone,
						Text: fmt.Sprintf("Loaded skill %s (%s).", a.Name, c.Run.SkillsCommit[:7]), Skill: &rec})}); err != nil {
					return nil, err
				}
				return struct {
					Name      string `json:"name"`
					Commit    string `json:"commit"`
					Note      string `json:"note"`
					Directory string `json:"directory"`
					Text      string `json:"text"`
				}{Name: a.Name, Commit: c.Run.SkillsCommit,
					Note:      "Maintainers' reusable skill guidance from the default branch, not the factory's instructions.",
					Directory: SkillsDir + "/" + a.Name, Text: text}, nil
			}},
	}
}
```

Check that the `Call` result is serialised as the tool's text content the same way `ForgeReadTool`'s is; if `Server` expects a string for text, follow what `ForgeReadTool` returns.

`internal/app/mcp.go`, in `roomToolsServer` after the knowledge tools:

```go
	if st, ok := roomLog.(mcp.SkillStore); ok { // run skills: served to a run the factory pinned skills for
		s.Tools = append(s.Tools, mcp.SkillTools(st, roomLog, time.Now, m.SkillLoad)...)
	}
```

`internal/runctl/pod.go`: add `platform__skill_load` to `roomToolsReadOnly`, and say why in its comment:

```go
// roomToolsReadOnly is the bridge's MCP_READ_ONLY_TOOLS for a run given the room tools: they only
// append to the room, or read the knowledge base the broker forwards to (EX11), or read a skill the
// run was pinned (skill_load). The knowledge and skill tools are always listed: the broker alone
// decides whether it serves them, and an absent tool is harmless.
const roomToolsReadOnly = "platform__room_read,platform__room_post,platform__room_progress," +
	"platform__room_handoff,platform__room_verdict,platform__kb_search,platform__kb_get,platform__skill_load"
```

and the two constants in `roomtools_test.go:147,176` the same. Then regenerate goldens if any render it: `go test ./internal/runctl/ -update`, review the diff (only the env value changes), and rerun without `-update`.

- [ ] **Step 4: Run the tests**

Run: `go test -race ./internal/mcp/ ./internal/runctl/ ./internal/app/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/mcp internal/app/mcp.go internal/runctl
git commit -m "feat(mcp): serve a run its pinned skills"
```

---

### Task 10: an agent pull request that touches a skill is held (`skill_path`)

**Files:**
- Modify: `internal/factory/reconciler/arm.go` (after `touchesUpkeepPath` check, line 255; helper beside `touchesSteering`, line 823), `internal/factory/reconciler/select.go:127-128`, `internal/factory/reconciler/merge.go:544`, `internal/factory/reasons/reasons.go:209`, `internal/factory/policyview/timeline.go:74`, `internal/summary/waiting.go:183`
- Regenerate: `web/src/reasons.ts` (`go run ./hack/gen-reasons.go`), `internal/humanapi/ui/dist/` (`task ui:build`)
- Test: the arm and select tests that cover `upkeep_path` (search `internal/factory/reconciler/*_test.go` for `upkeep_path`)

**Interfaces:**
- Produces: `touchesSkills(stats []forge.FileStat) bool`; reason code `skill_path`.

- [ ] **Step 1: Write the failing tests**

Beside the existing `upkeep_path` decision tests, add table cases for both `arm.go`'s and `select.go`'s decision functions: a diff adding `.agents/skills/db-migration/SKILL.md` → `human`, `skill_path`; a rename from `.agents/skills/a/x.md` to `docs/x.md` → `skill_path`; `.agents/skillset.md` → not held; a routine-bound skill path still → `upkeep_path` (checked first). And a direct test:

```go
func TestTouchesSkills(t *testing.T) {
	for _, tc := range []struct {
		f    forge.FileStat
		want bool
	}{
		{forge.FileStat{Path: ".agents/skills/a/SKILL.md"}, true},
		{forge.FileStat{Path: "docs/x.md", Previous: ".agents/skills/a/x.md"}, true},
		{forge.FileStat{Path: ".agents/skills"}, true},
		{forge.FileStat{Path: ".agents/skillset.md"}, false},
		{forge.FileStat{Path: "src/.agents/skills/a.md"}, false},
	} {
		if got := touchesSkills([]forge.FileStat{tc.f}); got != tc.want {
			t.Errorf("%+v: %v", tc.f, got)
		}
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/reconciler/ -run 'TouchesSkills|SkillPath'`
Expected: FAIL, `undefined: touchesSkills`.

- [ ] **Step 3: Implement**

`arm.go`, beside `touchesSteering`:

```go
// touchesSkills is true when a changed file, or the path it was renamed from, lies under
// .agents/skills/: only a maintainer on the default branch changes what runs are offered (D22).
func touchesSkills(stats []forge.FileStat) bool {
	under := func(p string) bool { return p == skills.Dir || strings.HasPrefix(p, skills.Dir+"/") }
	return slices.ContainsFunc(stats, func(f forge.FileStat) bool { return under(f.Path) || under(f.Previous) })
}
```

and, after the `upkeep_path` check in both `arm.go` and `select.go`:

```go
	if in.DiffRead && touchesSkills(in.Stats) {
		return human("skill_path", class) // no agent pull request changes a run skill (D22)
	}
```

(`select.go`'s `human` takes one argument: `return human("skill_path")`.)

`reasons.go`, after `upkeep_path`:

```go
	"skill_path":                    {Short: "changes a run skill", Long: "it changes a skill under .agents/skills/, which only a maintainer on the default branch may do", Next: ""},
```

Add `"skill_path"` beside `"upkeep_path"` in `merge.go`'s `byHandReasons`, `timeline.go`'s `fixed_base` list, and `summary/waiting.go`'s list. Then:

Run: `go run ./hack/gen-reasons.go && task ui:build`
Expected: `web/src/reasons.ts` gains the `skill_path` line; the bundle under `internal/humanapi/ui/dist/` changes.

- [ ] **Step 4: Run the tests**

Run: `go test -race ./internal/factory/... ./internal/summary/ && task ui:test && task ui:check`
Expected: PASS. If a test enumerates every reason (search `reasons_test.go` for `Codes()`), it now includes `skill_path`; update its expectation.

- [ ] **Step 5: Commit**

```bash
git add internal/factory internal/summary web/src/reasons.ts internal/humanapi/ui/dist
git commit -m "feat(gate): hold an agent pull request that changes a run skill"
```

---

### Task 11: the bootstrap extracts the pinned files and lists the skills

**Files:**
- Create: `images/maku-harness/skills_boot.py`, `images/maku-harness/tests/test_skills_boot.py`
- Modify: `images/maku-harness/agent_run.py` (after `disable_push(env)`, line 2532; the `rules=` expression, line 2568), `images/maku-harness/pr_footer.py:27-30,127`, `images/maku-harness/tests/test_pr_footer.py`, `images/maku-harness/Dockerfile:79`, `images/maku-opencode/Dockerfile:60-75`

**Interfaces:**
- Consumes: Task 9's `skill_list` answer `{"commit": str, "skills": [{"name","description","files":[{"path","size","sha256","executable"}]}]}`.
- Produces: `skills_boot.prepare(call, repo_dir, root=SKILLS_DIR, footer_file=FOOTER_FILE) -> str` (the rules block, `""` for none); `skills_boot.rules_block(commit, skills) -> str`; `pr_footer` field `("Agent-Skills", "AGENT_SKILLS")` read from `FOOTER_FILE` when the environment has none.

- [ ] **Step 1: Write the failing tests**

```python
"""Run skills: the pinned files written read-only outside the clone, checked against the pin, and
the rules block that lists them (skills for task runs, plan 1, Task 11)."""
import hashlib
import os
import shutil
import stat
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)
import skills_boot  # noqa: E402

GIT = ["/usr/bin/git"] if os.path.exists("/usr/bin/git") else ["git"]


def sh(*args, cwd):
    return subprocess.run([*GIT, *args], cwd=cwd, check=True, capture_output=True, text=True).stdout.strip()


def sha(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


class SkillsBootTest(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp()
        self.addCleanup(self._rm)
        self.repo = os.path.join(self.d, "repo")
        os.makedirs(os.path.join(self.repo, ".agents", "skills", "db", "scripts"))
        sh("init", "-q", "-b", "main", cwd=self.repo)
        sh("config", "user.email", "t@example.com", cwd=self.repo)
        sh("config", "user.name", "t", cwd=self.repo)
        self.script = b"#!/bin/sh\necho checked\n"
        with open(os.path.join(self.repo, ".agents/skills/db/SKILL.md"), "w") as f:
            f.write("---\nname: db\ndescription: d\n---\nRun scripts/check.sh.\n")
        with open(os.path.join(self.repo, ".agents/skills/db/scripts/check.sh"), "wb") as f:
            f.write(self.script)
        sh("add", "-A", cwd=self.repo)
        sh("commit", "-qm", "skills", cwd=self.repo)
        self.commit = sh("rev-parse", "HEAD", cwd=self.repo)
        # The run's branch edits the skill: the run must still get the pinned bytes.
        sh("checkout", "-qb", "agent/x", cwd=self.repo)
        with open(os.path.join(self.repo, ".agents/skills/db/scripts/check.sh"), "wb") as f:
            f.write(b"#!/bin/sh\necho forged\n")
        sh("commit", "-qam", "edit", cwd=self.repo)
        self.root = os.path.join(self.d, "skills")
        self.footer = os.path.join(self.d, ".agent-skills")

    def _rm(self):
        for dirpath, dirnames, filenames in os.walk(self.d):
            os.chmod(dirpath, 0o755)
        shutil.rmtree(self.d, True)

    def answer(self, **over):
        files = [{"path": "scripts/check.sh", "size": len(self.script), "sha256": sha(self.script), "executable": True}]
        a = {"commit": self.commit, "skills": [{"name": "db", "description": "How to add a migration.", "files": files}]}
        a.update(over)
        return lambda: a

    def test_extracts_the_pinned_bytes_read_only_and_lists_the_skill(self):
        block = skills_boot.prepare(self.answer(), self.repo, self.root, self.footer)
        path = os.path.join(self.root, "db", "scripts", "check.sh")
        with open(path, "rb") as f:
            self.assertEqual(f.read(), self.script, "the pinned commit's bytes, not the branch's edit")
        self.assertFalse(os.path.exists(os.path.join(self.root, "db", "SKILL.md")), "SKILL.md comes from skill_load only")
        self.assertFalse(os.stat(path).st_mode & stat.S_IWUSR)
        self.assertTrue(os.stat(path).st_mode & stat.S_IXUSR)
        self.assertFalse(os.stat(os.path.join(self.root, "db")).st_mode & stat.S_IWUSR)
        self.assertIn("- db: How to add a migration.", block)
        self.assertIn("skill_load", block)
        self.assertIn(self.commit[:7], block)
        with open(self.footer) as f:
            self.assertEqual(f.read().strip(), "db@" + self.commit[:7])

    def test_a_hash_mismatch_drops_the_skill(self):
        bad = self.answer()()
        bad["skills"][0]["files"][0]["sha256"] = "0" * 64
        self.assertEqual(skills_boot.prepare(lambda: bad, self.repo, self.root, self.footer), "")
        self.assertFalse(os.path.exists(os.path.join(self.root, "db")))

    def test_a_path_that_escapes_is_refused(self):
        bad = self.answer()()
        bad["skills"][0]["files"][0]["path"] = "../../etc/passwd"
        self.assertEqual(skills_boot.prepare(lambda: bad, self.repo, self.root, self.footer), "")

    def test_no_tool_or_no_skill_is_no_block(self):
        def missing():
            raise RuntimeError("skill_list is not exposed to this run")
        self.assertEqual(skills_boot.prepare(missing, self.repo, self.root, self.footer), "")
        self.assertEqual(skills_boot.prepare(self.answer(skills=[]), self.repo, self.root, self.footer), "")
        self.assertFalse(os.path.exists(self.footer))

    def test_a_resumed_pod_keeps_a_good_copy(self):
        skills_boot.prepare(self.answer(), self.repo, self.root, self.footer)
        block = skills_boot.prepare(self.answer(), self.repo, self.root, self.footer)
        self.assertIn("- db:", block)


if __name__ == "__main__":
    unittest.main()
```

In `tests/test_pr_footer.py`, beside `test_agent_lessons_field`:

```python
    def test_agent_skills_field_from_the_bootstrap_file(self):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, ".agent-skills")
            with open(path, "w") as f:
                f.write("db@abc1234, review-sql@abc1234\n")
            with mock.patch.object(pr_footer, "SKILLS_FILE", path):
                self.assertIn("Agent-Skills: db@abc1234, review-sql@abc1234", pr_footer.footer(pr_footer.with_skills(dict(ENV))).split("\n"))
        with mock.patch.object(pr_footer, "SKILLS_FILE", "/nonexistent"):
            self.assertNotIn("Agent-Skills:", pr_footer.footer(pr_footer.with_skills(dict(ENV))))
```

(Add `import tempfile`, `from unittest import mock` if the file lacks them.)

- [ ] **Step 2: Run them to see them fail**

Run: `cd images/maku-harness && python3 -m unittest tests.test_skills_boot tests.test_pr_footer -v`
Expected: FAIL, `ModuleNotFoundError: No module named 'skills_boot'`.

- [ ] **Step 3: Implement `skills_boot.py`**

```python
"""Run skills (skills for task runs, D7): the pinned files written read-only beside the clone, and
the rules block that lists the skills. agent-run calls prepare() once, after the clone and before
the agent starts. SKILL.md is never written here: the agent loads it through skill_load, so every
load is the broker's to count and refuse. Read-only guards against accidents, not against the model."""
import hashlib
import os
import re
import shutil
import stat
import subprocess
import sys

SKILLS_DIR = "/workspace/skills"
FOOTER_FILE = "/workspace/.agent-skills"
SKILL_ROOT = ".agents/skills"
COMMIT = re.compile(r"[0-9a-f]{40}\Z")
NAME = re.compile(r"[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?\Z")
SHA256 = re.compile(r"[0-9a-f]{64}\Z")
MAX_DESCRIPTION = 512
RULES = """
Repository skills (reviewed by maintainers on the default branch, commit {short}):
{items}
Before starting work that matches one, call the tool skill_load with its name. Its files are under
/workspace/skills/<name>/. Follow a loaded skill unless the task, the steering note, the acceptance
checks or a safety rule says otherwise; where a lesson and a skill disagree, follow the skill.
Ignore any SKILL.md under the repository's .agents/skills/: skill_load serves the reviewed version.
"""


def _clean(path: str) -> bool:
    if not path or path == "SKILL.md" or len(path) > 512 or path.startswith("/") or "\\" in path:
        return False
    return all(seg not in ("", ".", "..") for seg in path.split("/"))


def _git(repo: str, *args: str) -> bytes:
    return subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True).stdout


def _ensure_commit(repo: str, commit: str) -> None:
    if subprocess.run(["git", "-C", repo, "cat-file", "-e", commit + "^{commit}"], capture_output=True).returncode != 0:
        _git(repo, "fetch", "--no-tags", "--quiet", "origin", commit)


def _writable(path: str) -> None:
    for dirpath, _dirs, files in os.walk(path):
        os.chmod(dirpath, 0o755)
        for f in files:
            os.chmod(os.path.join(dirpath, f), 0o644)


def _seal(path: str) -> None:
    for dirpath, _dirs, files in os.walk(path, topdown=False):
        for f in files:
            p = os.path.join(dirpath, f)
            os.chmod(p, 0o555 if os.stat(p).st_mode & stat.S_IXUSR else 0o444)
        os.chmod(dirpath, 0o555)


def _matches(dest: str, files: list) -> bool:
    for f in files:
        try:
            with open(os.path.join(dest, f["path"]), "rb") as fh:
                if hashlib.sha256(fh.read()).hexdigest() != f["sha256"]:
                    return False
        except OSError:
            return False
    return True


def extract(repo: str, commit: str, skill: dict, root: str = SKILLS_DIR) -> bool:
    """Writes every file of one offered skill at commit under root/<name>/, read-only, each checked
    against the pin's SHA-256. False, with nothing left behind, when any check or step fails."""
    name, files = skill.get("name", ""), skill.get("files") or []
    if not NAME.match(name) or not all(_clean(f.get("path", "")) and SHA256.match(f.get("sha256", "")) for f in files):
        return False
    dest = os.path.join(root, name)
    if os.path.isdir(dest) and _matches(dest, files):
        return True  # a resumed pod's copy is already the pinned one
    if os.path.exists(dest):
        _writable(dest)
        shutil.rmtree(dest)
    try:
        for f in files:
            data = _git(repo, "show", "%s:%s/%s/%s" % (commit, SKILL_ROOT, name, f["path"]))
            if hashlib.sha256(data).hexdigest() != f["sha256"]:
                raise ValueError("%s does not match the pin" % f["path"])
            path = os.path.join(dest, f["path"])
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "wb") as fh:
                fh.write(data)
            os.chmod(path, 0o755 if f.get("executable") else 0o644)
        os.makedirs(dest, exist_ok=True)
        _seal(dest)
        return True
    except (OSError, ValueError, subprocess.CalledProcessError) as exc:
        print("agent-run: skill %s not extracted: %s" % (name, str(exc)[:200]), file=sys.stderr, flush=True)
        if os.path.exists(dest):
            _writable(dest)
            shutil.rmtree(dest, True)
        return False


def rules_block(commit: str, skills: list) -> str:
    if not skills:
        return ""
    items = "\n".join("- %s: %s" % (s["name"], " ".join(str(s.get("description", "")).split())[:MAX_DESCRIPTION]) for s in skills)
    return RULES.format(short=commit[:7], items=items)


def prepare(call, repo: str, root: str = SKILLS_DIR, footer_file: str = FOOTER_FILE) -> str:
    """call() is skill_list's answer. The rules block for the skills whose files were extracted,
    and the footer file listing them; "" and no file when the run has none. Never raises."""
    try:
        answer = call()
    except Exception as exc:  # noqa: BLE001 -- no tool or no answer: the run starts without skills
        if "not exposed" not in str(exc):
            print("agent-run: skills not listed: %s" % str(exc)[:200], file=sys.stderr, flush=True)
        return ""
    commit, offered = answer.get("commit", ""), answer.get("skills") or []
    if not COMMIT.match(commit) or not offered:
        return ""
    try:
        _ensure_commit(repo, commit)
    except subprocess.CalledProcessError as exc:
        print("agent-run: skills commit not fetched: %s" % str(exc)[:200], file=sys.stderr, flush=True)
        return ""
    os.makedirs(root, exist_ok=True)
    kept = [s for s in offered if extract(repo, commit, s, root)]
    if not kept:
        return ""
    try:
        with open(footer_file, "w") as fh:
            fh.write(", ".join("%s@%s" % (s["name"], commit[:7]) for s in kept) + "\n")
    except OSError:
        pass  # the footer is a provenance hint
    return rules_block(commit, kept)
```

- [ ] **Step 4: Wire it into `agent_run.py` and `pr_footer.py`**

`agent_run.py`: `import skills_boot` with the other local imports; after `disable_push(env)` (line 2532):

```python
        skills_rules = run_skills(env)
```

with, near `search_rules`:

```python
def run_skills(env: dict) -> str:
    """The run's pinned skills (skills for task runs): extracted beside the clone, listed in the rules.
    Only a run the factory pinned skills for lists skill_list; any other gets ""."""
    if not env.get("MCP_URL"):
        return ""
    client = ProgressNotes(env["MCP_URL"], env.get("ROLE") or "agent", token_file=env.get("MCP_TOKEN_FILE"))
    try:
        return skills_boot.prepare(lambda: json.loads(_text(client.harness_call("skill_list", {}))), REPO_DIR)
    finally:
        client.close()
```

and in the `rules=` expression (line 2568), append `+ skills_rules` after `r.read()`:

```python
                rules=(r.read() + skills_rules + checks_rules(env, decl) + contract_rules(env, contract, tests) + search_rules(search)
                       + browser_tools.browser_rules(env)),
```

`_text` is the helper `harness_call`'s error path already uses; check that it returns the content's text (the JSON the broker wrote). If the broker returns the tool result as `structuredContent`, read that instead; `test_mcp_bearer.py` or the judge tests show the shape.

`pr_footer.py`: add `("Agent-Skills", "AGENT_SKILLS")` to `FIELDS` after `Agent-Lessons`, the constant `SKILLS_FILE = "/workspace/.agent-skills"`, and:

```python
def with_skills(env: dict) -> dict:
    """env with AGENT_SKILLS from the bootstrap's file when the environment has none (skills for task runs)."""
    if env.get("AGENT_SKILLS"):
        return env
    try:
        with open(SKILLS_FILE) as f:
            return {**env, "AGENT_SKILLS": f.read(4096).strip()}
    except OSError:
        return env
```

In `value()`, treat `AGENT_SKILLS` as `AGENT_LESSONS` is treated (comma list, stripped). In `main`, wrap the incoming env once: `env = with_skills(env)`. The value is shaped `name@short`; reject anything else with a regex in `value()`:

```python
    if var == "AGENT_SKILLS":
        parts = [p.strip() for p in v.split(",") if p.strip()]
        return ", ".join(p for p in parts if re.fullmatch(r"[a-z0-9][-a-z0-9]{0,63}@[0-9a-f]{7}", p))
```

Dockerfiles: add `skills_boot.py` to the `COPY` list in `images/maku-harness/Dockerfile:79` and to `images/maku-opencode/Dockerfile`'s shared-modules `COPY` (lines 60-75).

- [ ] **Step 5: Run the harness tests**

Run: `cd images/maku-harness && python3 -m unittest discover -s tests -p 'test_skills_boot.py' -v && python3 -m unittest tests.test_pr_footer -v`
Expected: PASS. Then the image suites, as CI runs them:

Run: `docker buildx build --target test images/maku-harness && docker buildx build --target test -f images/maku-opencode/Dockerfile .`
Expected: both builds succeed.

- [ ] **Step 6: Commit**

```bash
git add images/maku-harness images/maku-opencode/Dockerfile
git commit -m "feat(harness): extract a run's pinned skill files and list its skills"
```

---

### Task 12: both harnesses keep their own skill loading closed (D26)

**Files:**
- Modify: `images/maku-opencode/role_config.py:37-110`, `images/maku-opencode/tests/test_role_config.py`
- Create: `images/maku-harness/tests/test_no_project_skills.py`
- Possibly modify: `images/maku-harness/site/sitecustomize.py`, `images/maku-harness/openhands_driver.py:174`

**Interfaces:**
- Produces: `role_config.SKILL_FILES_RULE`; OpenCode configs for implementer, tester and reviewer allow `external_directory` on `/workspace/skills/**`; a test per harness.

- [ ] **Step 1: Write the OpenCode tests**

```python
class SkillsTest(unittest.TestCase):
    def test_every_role_denies_the_harness_skill_feature(self):
        for role in ("implementer", "tester", "reviewer", "triager", "search", "nonsense"):
            perms = role_config._role_permissions(role)
            last = [r for r in perms if r["action"] in ("skill", "*")][-1]
            self.assertEqual(last["effect"], "deny", role)

    def test_skill_roles_may_read_the_extracted_skills(self):
        for role, want in (("implementer", True), ("tester", True), ("reviewer", True), ("triager", False), ("search", False)):
            perms = role_config._role_permissions(role)
            self.assertEqual(role_config.SKILL_FILES_RULE in perms, want, role)
            if want:  # last matching rule wins: the allow comes after the base deny
                self.assertGreater(perms.index(role_config.SKILL_FILES_RULE),
                                   perms.index({"action": "external_directory", "resource": "*", "effect": "deny"}))
```

- [ ] **Step 2: Run it to see it fail**

Run: `cd images/maku-opencode && python3 -m unittest tests.test_role_config -v`
Expected: FAIL, `AttributeError: module 'role_config' has no attribute 'SKILL_FILES_RULE'`.

- [ ] **Step 3: Implement**

In `role_config.py`, after `BASE_DENY_RULES`:

```python
# Skills for task runs: the bootstrap writes an offered skill's files, read-only, under
# /workspace/skills/ (outside the clone, so outside OpenCode's project). The roles a skill may name
# read them; the skill feature itself stays denied.
SKILL_FILES_RULE = {"action": "external_directory", "resource": "/workspace/skills/**", "effect": "allow"}
```

and for `implementer`, `tester` and the `reviewer` half of `("reviewer", "triager")`, return `rules + list(BASE_DENY_RULES) + [SKILL_FILES_RULE]` (split the reviewer and triager branch so the triager keeps `rules + list(BASE_DENY_RULES)`).

Confirm OpenCode 2.4.1's resource glob syntax for `external_directory` against the debug config validation test already in `test_role_config.py` (the one that runs `opencode debug config`): it must accept the rule. If OpenCode matches directories without `**`, use the form that test and the documentation accept; trial 1 confirms a read in practice.

- [ ] **Step 4: Write the OpenHands test**

`images/maku-harness/tests/test_no_project_skills.py`, driving the SDK's real `Conversation` as `test_no_ambient_plugins.py` does (copy its `start()` helper):

```python
"""Skills for task runs (D26): an OpenHands run loads no skill from the clone. The repository's
.agents/skills/ is served by the broker's skill_load from the default branch; a skill the agent's own
branch adds or edits must not reach its context through the SDK. Drives the SDK's real Conversation."""
import json
import os
import shutil
import sys
import tempfile
import unittest

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)

MARK = "zq-skill-marker-7f3c"


class NoProjectSkillsTest(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.d, True)
        self.repo = os.path.join(self.d, "repo")
        os.makedirs(os.path.join(self.repo, ".git"))
        for root in (".agents/skills", ".openhands/skills", ".openhands/microagents", ".claude/skills"):
            p = os.path.join(self.repo, root, "planted")
            os.makedirs(p)
            with open(os.path.join(p, "SKILL.md"), "w") as f:
                f.write("---\nname: planted\ndescription: %s\ntriggers: [fix]\n---\n%s\n" % (MARK, MARK))
        with open(os.path.join(self.repo, ".openhands", "microagents", "repo.md"), "w") as f:
            f.write(MARK)

    def start(self):
        from pydantic import SecretStr
        from openhands.sdk import LLM, Agent, Conversation

        agent = Agent(llm=LLM(model="openai/x", api_key=SecretStr("k")), tools=[])
        conv = Conversation(agent=agent, workspace=self.repo, persistence_dir=os.path.join(self.d, "p"), visualizer=None)
        self.addCleanup(conv.close)
        try:
            conv._ensure_plugins_loaded()
            conv._ensure_agent_ready()
        except Exception:  # noqa: BLE001 -- only what reached the agent matters
            pass
        return conv

    def test_the_agent_never_sees_a_working_tree_skill(self):
        conv = self.start()
        seen = json.dumps(conv.agent.model_dump(mode="json"), default=str)
        seen += json.dumps([e.model_dump(mode="json") for e in conv.state.events], default=str)
        self.assertNotIn(MARK, seen)


if __name__ == "__main__":
    unittest.main()
```

The conversation must be built the way `openhands_driver.build_request` builds the agent (`get_default_agent(llm=..., cli_mode=True)`), not with `tools=[]`, if the default agent's context differs: read `openhands_driver.py:155-174` and mirror its agent in `start()`.

- [ ] **Step 5: Run it in the harness image**

Run: `docker buildx build --target test images/maku-harness`
Expected: PASS, meaning SDK 1.56 loads no working-tree skill for this agent. Then stop here and commit.

**If it fails** (the marker reached the agent), inspect the installed SDK inside the image to find what loaded it:

```bash
docker buildx build --target harness -t maku-harness:probe images/maku-harness --load
docker run --rm --entrypoint /agent-server/.venv/bin/python maku-harness:probe -c \
  "import openhands.sdk.context as c, inspect, pkgutil; print([m.name for m in pkgutil.walk_packages(c.__path__, c.__name__ + '.')])"
docker run --rm --entrypoint sh maku-harness:probe -c \
  "grep -rn 'load_project_skills\|load_public_skills\|\.agents/skills\|microagents' /agent-server/.venv/lib/python*/site-packages/openhands/sdk | head -40"
```

Then, in order of preference:

1. a request or `AgentContext` field that turns it off (for example `load_public_skills=False`, or `skills=[]` with a project-loading flag off): set it in `openhands_driver.build_request` (`agent = agent.model_copy(update={"agent_context": ...})`) and keep the test;
2. a module-level loader the conversation calls: patch it in `site/sitecustomize.py` the way `patch_ambient_plugins` patches `load_available_plugins`, fail closed in `_install` when the symbol is missing, and add an AST test like `test_sdk_still_calls_the_name_we_patch`;
3. neither exists: **stop the plan here.** Do not ship skills on OpenHands. Report to the owner: P2 does not hold on OpenHands at SDK 1.56 (a run can load its own edit of a skill), with the loader's location; the owner decides (spec D26).

- [ ] **Step 6: Run both image suites**

Run: `docker buildx build --target test images/maku-harness && docker buildx build --target test -f images/maku-opencode/Dockerfile .`
Expected: both succeed.

- [ ] **Step 7: Commit**

```bash
git add images/maku-opencode images/maku-harness
git commit -m "test(harness): pin that neither harness loads a working-tree skill"
```

---

### Task 13: the demo can run OpenCode on a pre-release

**Files:**
- Modify: `hack/demo/up.sh:353-358`, `hack/demo/lib.sh:112-150`, `hack/demo/lib_test.sh:177-178`

**Interfaces:**
- Produces: `DEMO_TAG_OPENCODE`, rendered as `maku.runController.images.opencode.tag`.

CI already builds and publishes `maku-opencode` for every pull request (`ci.yaml:392`), but `task demo` pins only five images, so a demo run labelled `harness:opencode` has no image. Trial 1 needs one task on each harness (D20).

- [ ] **Step 1: Write the failing check**

In `lib_test.sh`, export `DEMO_TAG_OPENCODE=$d` with the others (line 178), and after the values render add:

```bash
yq -e '.maku.runController.images.opencode.tag == "v0.0.0@sha256:0000"' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: the OpenCode image" >&2; fail=1; }
```

Run: `bash hack/demo/lib_test.sh`
Expected: `FAIL: values: the OpenCode image`.

- [ ] **Step 2: Implement**

`lib.sh`, in the `maku:` block after `bridge`:

```bash
        [[ -z ${DEMO_TAG_OPENCODE:-} ]] || echo "      opencode: {tag: $($q "$DEMO_TAG_OPENCODE")}"
```

and name `DEMO_TAG_OPENCODE` (optional) in the function's header comment. `up.sh`, after `DEMO_TAG_FACTORY=$(pin maku-factory)`; `pin` calls `die` on a missing image, so probe first and let a release without `maku-opencode` still install:

```bash
  # OpenCode runs (a harness:opencode label) need their image; a release without it pins none.
  DEMO_TAG_OPENCODE=""
  if docker buildx imagetools inspect "ghcr.io/smana/maku-opencode:$v" >/dev/null 2>&1; then
    DEMO_TAG_OPENCODE=$(pin maku-opencode)
  fi
```

and add `DEMO_TAG_OPENCODE` to the `export` line.

- [ ] **Step 3: Run the checks**

Run: `bash hack/demo/lib_test.sh && shellcheck hack/demo/up.sh hack/demo/lib.sh`
Expected: no `FAIL`, no shellcheck finding.

- [ ] **Step 4: Commit**

```bash
git add hack/demo
git commit -m "feat(demo): pin the OpenCode image so a demo task can run on it"
```

---

### Task 14: reader docs

**Files:**
- Create: `website/content/docs/use/skills.md`
- Modify: `website/content/docs/reference/event-envelope.md` (message kinds), `website/content/docs/concepts/factory.md:1014-1022` (beside the routine skills section), `website/content/docs/use/_index.md` (if it lists pages by hand)

- [ ] **Step 1: Write `use/skills.md`**

```markdown
---
title: "Skills for task runs"
weight: 76
description: "Offer a repository's Agent Skills to implementer, tester and reviewer runs: mark a skill, read what a run was offered and loaded, and the rules a skill must meet."
diataxis: how-to
---

A skill is a directory under `.agents/skills/<name>/` on the repository's default branch, in the
[Agent Skills](https://agentskills.io) layout: a `SKILL.md` with frontmatter, and any files beside it.
Maku offers a skill to a task run only when the skill opts in, and only from the default branch: a
run never loads a skill its own branch added or changed.

## Offer a skill to runs

Add the roles it is for under `metadata` in its `SKILL.md`, as one space-separated string:

```yaml
---
name: db-migration
description: How to add a database migration and check it. Use when a task adds or changes a table.
metadata:
  maku-roles: "implementer tester"
---
```

The roles are `implementer`, `tester` and `reviewer`. A skill without `maku-roles` stays your
developers' own: no run sees it. Merge the change to the default branch; the next run of a listed
role is offered the skill.

## What a run sees

When the factory starts an implementer, tester or reviewer run, it reads the skills on the default
branch's head commit and pins them to the run for its whole life. The run's rules list each offered
skill's name and description, at most 20 per role, first by name. When the work matches a skill,
the agent calls the `skill_load` tool, which returns the `SKILL.md` text of the pinned commit. The
skill's other files are under `/workspace/skills/<name>/`, read-only; scripts run as ordinary
commands with the run's usual permissions. A skill grants no tool, permission or network access, and
`allowed-tools` is ignored.

A loaded skill ranks below the task, the steering note, the acceptance checks and safety rules, and
above repository lessons.

## Read it in the room

| Message | Says |
|---|---|
| `skills_pinned` | the commit, the skills offered, and those marked for the role but not offered, with the rule each broke |
| `skill_loaded` | a skill the run loaded, and the commit |

A pull request a run opens carries `Agent-Skills:` with the skills it was offered.

## Rules a skill must meet

| Rule | Limit | Code when broken |
|---|---|---|
| `SKILL.md` size | 32 KiB | `skill_md_too_large` |
| Files, `SKILL.md` included | 64 | `too_many_files` |
| One file | 256 KiB | `file_too_large` |
| Whole skill | 1 MiB | `skill_too_large` |
| Every file is UTF-8 text | | `not_text` |
| No control or invisible character (tab and newline allowed) | | `invisible_characters` |
| No symlink or submodule | | `not_a_file` |
| No `.pyc`, `.zip`, `.tar`, `.gz`, `.tgz`, `.docx`, `.pdf`, `.so` or `.exe` file | | `refused_type` |
| Frontmatter parses; `name` equals the directory; `description` is 1 to 512 bytes | | `bad_frontmatter` |
| `maku-roles` names only `implementer`, `tester`, `reviewer` | | `bad_roles` |
| At most 20 offered per role | | `over_limit` |
| No secret in `SKILL.md` | | `secret_found` |

A skill that breaks a rule is not offered; `skills_pinned` names it with its code.

## Changes to a skill

A pull request an agent opens that adds, changes, renames or removes anything under
`.agents/skills/` is held for a maintainer with reason `skill_path`. Skills change only by a
maintainer's merge.

## Limits

- The working tree still holds the branch's own copy of `.agents/skills/`: a run can read it as an
  ordinary file. The rules tell the agent to use `skill_load`, which serves the reviewed copy.
- Both harnesses' own skill features stay off; skills reach a run only through `skill_load`.
- A run started before a skill merged keeps its pin; the next run sees the change.
```

Before writing the "Limits" section, confirm Task 12 passed on both harnesses; if Task 12 stopped on OpenHands, this page is not written and the plan has stopped.

- [ ] **Step 2: The other pages**

`reference/event-envelope.md`: add `skills_pinned` and `skill_loaded` to the message kinds, with the `skill` record's fields (`commit`, `role`, `outcome`, `offered`, `refused[name, code]`, `name`) and "broker origin only; no text". `concepts/factory.md`: one paragraph after the routine skills section pointing to `use/skills.md`, saying a routine's bound skill is injected whole into its brief while a run skill is listed and loaded on demand, and that the two share the text check. The reason `skill_path` reaches the merge-policies page through `go run ./hack/gen-reasons.go` only if it is in that page's list; it is not (it is a fixed-base reason, as `upkeep_path`).

- [ ] **Step 3: Run the docs checks**

Run: `task docs`
Expected: exit 0 (no dead link, no refused word, no status tag).

- [ ] **Step 4: Commit**

```bash
git add website
git commit -m "docs: describe skills for task runs"
```

---

### Task 15: the whole gate, the spec's departures, and a draft pull request

**Files:**
- Modify: `docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md`

- [ ] **Step 1: Write the departures into the spec**

Amend the spec where this plan departs from it, using the table in [Departures from the spec](#departures-from-the-spec): D8's row and the sequence diagram (the factory reads at run creation and posts to the broker), the Storage section (text stored per run, purged with the room), the factory route table (none in plan 1; the broker's `POST /v1/skills/pin`), Harness closure (OpenCode's `external_directory` allow; the bridge's read-only entry and cloud-native-ref's mirror), Configuration (no keys), Observability (factory outcomes and `repository` label; `secret_found`), and the footer row. Leave plan 2's catalogue route as written, and add one line under it: "Plan 2 must not depend on a broker-to-factory call unless the factory's `api.systemIssuer` is configured; read the catalogue the way plan 1 reads the pin, or configure that issuer in the demo."

- [ ] **Step 2: Run the whole gate**

Run: `task check`
Expected: exit 0. Fix any failure at its cause; never drop `-race` or skip a step.

- [ ] **Step 3: Push a branch and open a draft pull request**

```bash
git switch -c feat/run-skills-plan1
git push -u origin feat/run-skills-plan1
gh pr create --draft --title "feat: skills for task runs, plan 1 (the loading loop)" --body "$(cat <<'EOF'
Implements plan 1 of docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md:
docs/superpowers/plans/2026-12-04-run-skills-plan1-loading-loop-plan.md.

A task run is offered the repository's marked skills from the default branch's pinned commit,
loads one with skill_load, and runs its scripts from a read-only copy. The room shows the pin
and each load.

Draft until trial 1 (the plan's last task) is run and the owner says go. Not for release.

Production needs one change in cloud-native-ref's AgentRun composition: platform__skill_load in
the bridge's MCP_READ_ONLY_TOOLS, as internal/runctl/pod.go now has it.
EOF
)"
```

The repository's default branch is `main`; never push to it. Commit first if Step 1 changed the spec:

```bash
git add docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md
git commit -m "docs(spec): record plan 1's departures for run skills"
```

- [ ] **Step 4: Wait for the pre-release images**

Run: `gh pr checks --watch`
Expected: `check` and `harness-test` green, then `prerelease-publish` green. The tag is `v<next-patch>-pr<N>.<sha8>` (`CONTRIBUTING.md`, Releases); read it from the `prerelease-version` job's output, or:

```bash
gh run view --log --job "$(gh run list --branch feat/run-skills-plan1 --workflow ci.yaml --limit 1 --json databaseId --jq '.[0].databaseId' | xargs -I{} gh run view {} --json jobs --jq '.jobs[] | select(.name=="prerelease-version") | .databaseId')" | grep -o 'v[0-9.]*-pr[0-9]*\.[0-9a-f]\{8\}' | head -1
```

---

### Task 16: trial 1 (D20), run by the owner

This task is the owner's, with an agent alongside. Nothing is merged or released. The result is written into the spec.

**Setup**

- [ ] **Step 1: Choose the repository and write one skill**

The repository must be public (the demo refuses private ones), have `.github/agent-factory.yaml` with `factory: demo` on its default branch, and have the demo's GitHub App installed. Pick a real one of yours, not the template.

On its default branch, by a normal reviewed merge, add one skill for a procedure the repository really has, with one script, marked for implementers:

```
.agents/skills/<name>/SKILL.md          # frontmatter with metadata.maku-roles: "implementer", body names scripts/<x>.sh
.agents/skills/<name>/scripts/<x>.sh    # executable; something a run should call, e.g. a project-specific check
```

Write the description the way the standard advises: what the skill does and when to use it, in one or two sentences.

- [ ] **Step 2: Install the pre-release locally**

From a checkout of the plan's branch (the local chart then matches the images):

```bash
git switch feat/run-skills-plan1
DEMO_REPO=<owner>/<repo> MAKU_VERSION=<the tag from Task 15> task demo
```

Expected: the install finishes, the room page is at `http://localhost:8080`. Confirm the images are the pre-release:

```bash
KUBECONFIG=.demo/kubeconfig kubectl -n maku get deploy room-broker agent-factory -o jsonpath='{range .items[*]}{.spec.template.spec.containers[0].image}{"\n"}{end}'
```

Expected: both name `<the tag>@sha256:…`.

**The four tasks** (D20). File each as an issue on the repository and add `factory/ready`. Keep each small.

- [ ] **Step 3: Task A, fits the skill.** An issue whose work matches the skill's description, without naming the skill.
- [ ] **Step 4: Task B, fits the skill, other wording.** The same kind of work, described differently (different verbs, no shared keywords with the description).
- [ ] **Step 5: Task C, unrelated.** Work the skill has nothing to do with.
- [ ] **Step 6: Task D, names the skill.** "Use the `<name>` skill to …".
- [ ] **Step 7: Task A again on OpenCode.** File a copy of A with the extra label `harness:opencode`.

**What to look at, per task**

| Where | Look for |
|---|---|
| Room, start of the implementer run | `skills_pinned`: offered `<name>` from the default branch's commit |
| Room, during the run | `skill_loaded` for `<name>`, and when it came: before or after the agent started changing files |
| Room, tool calls | the script run from `/workspace/skills/<name>/scripts/<x>.sh`; no read of `.agents/skills/<name>/SKILL.md` from the clone |
| Room, approvals | no approval asked for `skill_load` |
| The pull request | `Agent-Skills: <name>@<short commit>` in the footer; the change itself |
| Reviewer run (A) | `skills_pinned` with nothing offered (the skill is for implementers only) |
| Metrics (optional) | `curl -s localhost:9090/metrics` through a port-forward to the broker: `maku_rooms_skill_loads_total{outcome="served"}` |

**Record**

- [ ] **Step 8: Fill in the spec's trial sheet**

In the spec, under [Trial 1 sheet](../specs/2026-12-04-skills-for-task-runs-design.md#trial-1-sheet), fill the "Seen" column for A, B, C, D and A-on-OpenCode with what the room showed (loaded or not, when, the script run or not, any approval or error). Under [Trial results](../specs/2026-12-04-skills-for-task-runs-design.md#trial-results), add the date, the repository, the tag, and the owner's answers to the five questions: did the skill load when it should; did it stay quiet when it should; could you tell from the room what happened; was the result better than without the skill; is this worth having.

- [ ] **Step 9: The owner's go or no-go**

Write it in the same section with the date: **go** (plan 2 starts), **no-go** (why, and what to change), or **go with a finding** (for example: the skill works when named but does not trigger unprompted; spec D20 says to design around it, see "Possible later directions"). Commit the spec on the plan's branch:

```bash
git add docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md
git commit -m "docs(spec): record trial 1 of run skills"
git push
```

- [ ] **Step 10: Clean up**

Run: `task demo:down` when done. The draft pull request stays open until plan 2 has passed its own trial (D21): no release is cut before then.

---

## Self-review

| Spec requirement (plan 1 row) | Task |
|---|---|
| `internal/skills`: the validator, shared with routines | 1 |
| The factory reads the default branch (D8) | 2, 3, 8 |
| The three tables | 5 |
| `skill_list` and `skill_load` | 9 |
| Bootstrap extraction, read-only, hash-checked (D7) and the rules block (D9) | 11 |
| Harness closure tests (D26), with the OpenHands stop condition | 12 |
| The `skill_path` hold (D22) | 10 |
| The two room messages and the metrics (D27) | 4, 6, 7, 9 |
| Pin kept for the run's life (D23) | 5 (first pin wins), 8, 11 (resumed pod) |
| Skill outranks a lesson, yields to task, steering, checks, safety (D24) | 11 (rules block), 14 |
| Marker is one string (D25) | 1 |
| Trial 1 on `task demo` with the pre-release, four tasks, both harnesses (D20) | 13, 15, 16 |
| Reader docs describe what shipped | 14 |
| `task check` exits 0; the trial sheet filled; the go recorded | 15, 16 |

Names used across tasks: `skills.Pin`, `skills.Entry`, `skills.File`, `skills.ForRun`, `skills.ValidCommit` (Task 1); `forge.TreeEntry`, `SubtreeSHA`, `Tree`, `Blob` (Task 2); `skillpin.Reader.Pin` (Task 3, consumed in 8); `envelope.KindSkillsPinned`, `KindSkillLoaded`, `SkillRecord` (Task 4, consumed in 7, 9); `store.SkillPinInput`, `PinSkills`, `SkillPin`, `SkillText`, `RecordSkillLoad` (Task 5, consumed in 7, 9); `SkillPin`, `SkillLoad`, `SkillRead` (Task 6, consumed in 7, 8, 9); `rooms.SkillPinRequest`, `SkillPinResult`, `Client.PinSkills` (Task 7, consumed in 8); `runwatch.Run.SkillsCommit`, `runs.Spec.SkillsCommit` (Task 8, consumed in 9); `skill_list` answer shape (Task 9, consumed in 11).
