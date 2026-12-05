# Skills for task runs, plan 2: the Skills tab and the stop — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A maintainer sees a repository's run skills on a "Skills" tab of `/learning` (offered, loaded, last load, size, the "never loaded" flag), opens one to read its text and the runs that loaded it, and stops or resumes it in one step; the stop reaches runs already in progress.

**Architecture:** The broker gains two append-guarded tables (`skill_stops`, `skill_stop_actions`) modelled on the lessons' stop, a stop check where plan 1 pins (`POST /v1/skills/pin` on `:8443`), in `skill_list` and in `skill_load`, and four human routes (`/api/skills…`, `/api/rooms/{id}/skills`). The list joins the default branch, read through two new read-only factory routes (`GET /v1/skills/{owner}/{name}` and `…/{skill}`) with the human's own token, with the broker's bookkeeping from plan 1's tables. The web UI adds a tab to the existing `/learning` page and a skills panel to the room; the CLI adds `maku learning skills` and `maku learning skill`.

**Tech Stack:** Go (stdlib `testing`, testcontainers Postgres for `internal/store`, `httptest`), Postgres with Atlas migrations, TypeScript with vitest in `web/`.

**Spec:** [`docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md`](../specs/2026-12-04-skills-for-task-runs-design.md): read [The stop (plan 2)](../specs/2026-12-04-skills-for-task-runs-design.md#the-stop-plan-2), [Surfaces](../specs/2026-12-04-skills-for-task-runs-design.md#surfaces), [Storage](../specs/2026-12-04-skills-for-task-runs-design.md#storage) and [Observability](../specs/2026-12-04-skills-for-task-runs-design.md#observability) before any task.

**Prerequisite:** plan 1 ([`2026-12-04-run-skills-plan1-loading-loop-plan.md`](2026-12-04-run-skills-plan1-loading-loop-plan.md)) merged on the working branch, and the owner's go for trial 1 recorded in the spec's [Trial results](../specs/2026-12-04-skills-for-task-runs-design.md#trial-results). Do not start without both.

## Global Constraints

- The stop is per skill name, per repository; deny-only: no broker state adds a skill, edits one or widens its roles (D2, D6).
- Who may stop or resume: `repoStanding` write on the repository, the lessons' rule; sponsored principals and admins without write cannot (D6).
- A reason is required for a stop; a resume takes an optional one.
- A stop never expires; only "Resume" lifts it (D6).
- From the moment of a stop, `skill_load` answers `stopped` in every run with the text "This skill was stopped by a maintainer. Continue without it."; a run pinned after the stop gets the skill refused `stopped`; `skill_list` leaves the skill out unless this run already loaded it, which it keeps with `loaded: true` (D19, D32).
- A run that already loaded a later-stopped skill continues; its room panel shows "loaded a skill that was later stopped" (D19).
- The tab shows no outcome rate, no cost and no verdict (D13).
- "Never loaded" flag: offered to at least 20 runs, first offer at least 21 days ago, no `served` load (D13).
- `rooms_broker` gets `SELECT, INSERT, UPDATE` on `skill_stops` and `SELECT, INSERT` on `skill_stop_actions`; no grant on `events` changes; row-level security on both tables.
- Metric: `rooms_skill_stop_actions_total{action}` with `action` in `stop`, `resume`; served as `maku_rooms_skill_stop_actions_total`. No metric label carries a skill name or a repository.
- Skill text never enters an event, a log line, a span or a metric. Names, commits and refusal codes may.
- Every user-facing error is one sentence that says what to do (the lessons' `TestErrorsAreSentences` rule).
- Every untrusted string (skill name, description, text, reason, actor) enters the DOM as text, never as HTML.
- No in-browser editing (D17): "Edit" links to the file on GitHub.
- `task check` exits 0 before every commit; `.go` files start with `// SPDX-License-Identifier: Apache-2.0`.
- Migrations: new file under `internal/store/migrations/`, listed in its `kustomization.yaml`, then `atlas migrate hash --dir file://internal/store/migrations`.
- The web bundle in `internal/humanapi/ui/dist/` is rebuilt and committed with any `web/` change (`task ui:check`).

## Plan 1 interfaces relied on

Plan 1 was written in parallel with this one. Task 1 checked the names below against plan 1 as merged on `feat/run-skills` (D29–D31 included) and rewrote the table. **Every later task uses the table's middle and right-hand columns; where a task's text names something this table says does not exist, the task must be revised first.**

| What | Name in plan 1 as merged | Shape in plan 1 as merged |
|---|---|---|
| Kubernetes-free skills package | `internal/skills` (`skills.go`) | `skills.Entry{Name, Description string; Offered bool; Refusal, SHA256, Text string; Files []skills.File}`: no `Roles`, no `Source`, no `Manifest`; `Files` leaves `SKILL.md` out, whose size is `len(Text)`. `skills.File{Path string; Size int64; SHA256 string; Executable bool}`. `skills.Pin{Commit, Outcome string; Entries []Entry}` with `Offered()` and `Validate()`. `skills.Frontmatter{Name, Description string; Roles []string}` from `skills.Parse` (no metadata map). `skills.MaxOffered = 20`, `skills.RunRoles` (`implementer`, `tester`, `reviewer`), `skills.ForRun(role, persona)`, `skills.Refusals` (12 codes, `secret_found` last), `skills.Outcome{Pinned,Empty,Unavailable}` |
| Role selection with the cap | none: no `skills.ForRole` | the cap is applied inside `(*skillpin.Reader).Pin`'s loop: the role's marked skills in name order, valid ones past 20 refused `over_limit` |
| Factory reader | `internal/factory/skillpin`, `skillpin.Reader{Sources func(repository string) (skillpin.Source, bool)}` | `Pin(ctx, repository, role string) (skills.Pin, error)` only, offered `SKILL.md` texts inside the pin; validation cached per git tree SHA (`check`). No `Text`, no every-marked-skill method: **Task 5 adds `MarkedSkills` beside `Pin`, built from the same code `Pin` uses before role selection** |
| Factory routes | none | the direction is factory to broker: the reconciler (`internal/factory/reconciler/skills.go`: `pinSkills`, `implementerSkills`, interfaces `SkillReader`, `SkillPinStore`) posts the pin to the broker's system API `POST /v1/skills/pin` on `:8443` (`internal/bridgeapi/skills.go`: `(*Server).pinSkills`, interface `bridgeapi.SkillPins`, redactor refusal `secret_found` in `withoutSecrets`), through `(*rooms.Client).PinSkills(ctx, rooms.SkillPinRequest{RoomID, RunID, Repository, Role string; Pin skills.Pin}) (rooms.SkillPinResult{Commit, Outcome string; Offered []string}, error)`. The factory admits a system caller only with `api.systemIssuer` (spec, [Reading and pinning](../specs/2026-12-04-skills-for-task-runs-design.md#reading-and-pinning-factory-then-broker)) |
| Broker's factory client | none: no `mcp.SkillsClient`, no `internal/mcp/skillsclient.go` | the broker's existing factory clients are `runrequest.Factory{URL, CAFile}`, which forwards the human's bearer token (for example `Catalogue(ctx, accessToken, repository, onBehalfOf)`, `GET /v1/catalogue/{owner}/{name}`), and `mcp.ForgeClient{FactoryURL, TokenFile, HTTP}`, the system token, `forge_read` only |
| Tables | `skill_pins(run_id PK, room_id, repository, role, commit_sha, outcome, at)`, `skill_pin_entries(run_id, name, offered, refusal, description, skill_md_sha256, text, files jsonb)`, `skill_loads(run_id, name, outcome, at)` in `20261212120000_run_skills.sql` | `refusal` has an inline `CHECK (refusal IN ('', …, 'secret_found'))`, Postgres-named `skill_pin_entries_refusal_check`, listing `skills.Refusals`; `skill_md_sha256` is 64 hex or empty; `skill_pins` is deleted with its room by `rooms_retention` |
| Store methods | `(*store.Store).PinSkills(ctx, store.SkillPinInput) (skills.Pin, bool, error)`, `SkillPin(ctx, runID) (skills.Pin, bool, error)`, `SkillText(ctx, runID, name) (text, sha256 string, found bool, err error)`, `RecordSkillLoad(ctx, runID, name, outcome string) error`, `SkillsLoaded(ctx, runID) ([]string, error)` (D30) | `SkillPinInput{RunID, RoomID, Repository, Role string; Pin skills.Pin}`, no `SkillPinEntry`; `SkillPin` returns no texts and no repository; `store.SkillLoadOutcomes`; store tests use the package const `room` (no `seedRoom`) and the `skillPin()` fixture |
| Tools | `internal/mcp/skills.go`: `mcp.SkillTools(st mcp.SkillStore, log Log, now func() time.Time, count func(context.Context, string), lg *slog.Logger) []Tool`; exported consumer interface `mcp.SkillStore{SkillPin, SkillText, RecordSkillLoad, SkillsLoaded}` | no `SkillsConfig`; `loadSkill(ctx, st, log, now, c, name) (answer any, outcome string, err error)`, whose caller records and counts the outcome once; gate `pinned(run)` is `run.SkillsCommit != ""`; `skill_list` answers `{"commit", "skills":[{"name","description","files","loaded"}]}` (D30); `NoSuchSkill`; wired in `internal/app/mcp.go` with `m.SkillLoad` |
| Metrics | `internal/metrics/metrics.go` (no `skills.go`): `(*metrics.Set).SkillPin(ctx, outcome)`, `SkillLoad(ctx, outcome)`; factory `(*fmetrics.Set).SkillRead(ctx, outcome)` | closed sets are `map[string]bool` read through `closed(set, v)`, which falls back to `"other"` |
| Room messages | `skills_pinned`, `skill_loaded` (`envelope.KindSkillsPinned`, `envelope.KindSkillLoaded`) | payload `envelope.SkillRecord{Commit, Role, Outcome, Name string; Offered []string; Refused []SkillRefusal}`; shown as timeline lines by `skillLine` in `web/src/chat.ts` (D31) |
| Scoper's skills block (D29) | `(*Reconciler).implementerSkills(ctx, t) []skills.Entry` | reads `Skills.Pin(…, "implementer")` on the factory side, so it knows nothing of the broker's stops |

## File structure

| File | Responsibility |
|---|---|
| `internal/store/migrations/20261215120000_skill_stops.sql` | `skill_stops`, `skill_stop_actions`, their triggers, grants and policies; `stopped` added to `skill_pin_entries.refusal` |
| `internal/skills/skills.go` (modify), `internal/skills/listing.go` | `RefusedStopped`; `Frontmatter.Source`; the tab's `Listing`, `Listed`, `ListedSkill` |
| `internal/store/skillstops.go` | stop and resume, the stop lookups (`SkillStopped` keyed on the run), the stop history |
| `internal/store/skillusage.go` | per-skill counts and the broker's last refusal, the runs that loaded a skill, a room's skills per run |
| `internal/store/skillstops_test.go`, `internal/store/skillusage_test.go` | real Postgres |
| `internal/bridgeapi/skills.go` (modify) | a skill stopped before the pin is pinned refused, `stopped` |
| `internal/mcp/skills.go` (modify) | `skill_list` leaves out a stopped skill the run did not load; `skill_load` answers `stopped` |
| `internal/factory/skillpin/skillpin.go` (modify) | `MarkedSkills` beside `Pin`, from the same reads and cache |
| `internal/factory/api/skills.go`, `internal/factory/api/server.go` (modify) | `GET /v1/skills/{owner}/{name}` and `…/{skill}`, a human's own token |
| `internal/app/factory.go` (modify) | one skill reader for the reconciler and the API |
| `internal/runrequest/skills.go` | the broker's client for the two factory reads |
| `internal/humanapi/skills.go` | `/api/skills`, `/api/skills/{owner}/{name}/{skill}`, its `/actions`, `/api/rooms/{id}/skills` |
| `internal/metrics/metrics.go` (modify) | `SkillStopAction` |
| `internal/app/broker.go` (modify) | wiring |
| `web/src/skills-api.ts`, `web/src/skills.ts` | the tab's client and view; the shared stop form |
| `web/src/room-skills.ts` | the room's skills panel |
| `web/src/lessons.ts`, `web/src/room.ts` (modify) | the tab strip; the panel's mount |
| `internal/maku/skills.go`, `internal/app/maku_skills.go` | the CLI client and commands |
| `website/content/docs/use/skills.md`, `website/content/docs/use/learning.md`, `website/content/docs/reference/learning.md`, `website/content/docs/reference/metrics.md`, `website/content/docs/use/web-ui.md`, `website/content/docs/use/cli.md`, `website/content/docs/status.md` | reader docs |

---

### Task 1: Reconcile with plan 1

**Files:**
- Modify: `docs/superpowers/plans/2026-12-04-run-skills-plan2-skills-tab-and-stop-plan.md` (the table above only)

**Interfaces:**
- Consumes: plan 1 as merged.
- Produces: the corrected table every later task reads.

- [ ] **Step 1: List plan 1's real names**

Run:

```bash
grep -n "^func \|^type \|^const \|^var " internal/skills/*.go internal/factory/skillread/*.go internal/mcp/skills*.go internal/store/skill*.go | grep -v _test
grep -n "skill" internal/factory/api/server.go internal/metrics/*.go | grep -v _test
grep -n "CHECK\|CREATE TABLE" internal/store/migrations/*skill*.sql
```

Expected: every name in the table's middle column, or its plan 1 equivalent.

- [ ] **Step 2: Rewrite any differing row**

Edit the table so its middle column holds plan 1's actual names and shapes. If the factory reader has no "every marked skill" method, note that Task 5 adds one (`MarkedSkills`) beside `Pin`, built from the same code `Pin` uses before role selection. If `skill_pin_entries.refusal` has no `CHECK`, delete the `ALTER TABLE` block from Task 2's migration.

- [ ] **Step 3: Commit**

```bash
git add docs/superpowers/plans/2026-12-04-run-skills-plan2-skills-tab-and-stop-plan.md
git commit -m "docs(plans): reconcile run skills plan 2 with plan 1's names"
```

---

### Task 2: Store the stop

**Files:**
- Create: `internal/store/migrations/20261215120000_skill_stops.sql`
- Modify: `internal/store/migrations/kustomization.yaml`, `internal/store/migrations/atlas.sum`
- Modify: `internal/skills/skills.go` (`RefusedStopped`)
- Create: `internal/store/skillstops.go`
- Test: `internal/store/skillstops_test.go`

**Interfaces:**
- Consumes: the `open(t)` helper of `internal/store/store_test.go` (returns the broker-role store and the broker, retention and superuser DSNs), the package const `room` (a room `open` creates), plan 1's `skillPin()` fixture in `internal/store/skills_test.go` (offers `db-migration`), `(*Store).PinSkills`.
- Produces:

```go
// in internal/skills/skills.go
const RefusedStopped = "stopped" // appended to skills.Refusals
// in internal/store/skillstops.go
type SkillStopAction struct {
	Repository string
	Name       string
	Action     string // "stop" or "resume"
	Actor      string
	Reason     string
}
type SkillStop struct {
	Repository string
	Name       string
	State      string // "stopped" or "active"
	UpdatedAt  time.Time
	By         string // actor of the latest action
	Reason     string // reason of the latest action
}
type SkillStopHistoryEntry struct {
	Action, Actor, Reason string
	At                    time.Time
}
var ErrSkillReasonRequired = errors.New("store: a skill stop needs a reason")
var ErrSkillBadTransition = errors.New("store: skill action does not apply to its current state")
func (s *Store) ActOnSkill(ctx context.Context, a SkillStopAction) (SkillStop, error)
// SkillStopped is keyed on the run: the repository is the one runID's pin was made for.
func (s *Store) SkillStopped(ctx context.Context, runID, name string) (bool, error)
func (s *Store) StoppedSkills(ctx context.Context, repository string) (map[string]SkillStop, error)
func (s *Store) SkillStopHistory(ctx context.Context, repository, name string) ([]SkillStopHistoryEntry, error)
```

- [ ] **Step 1: Write the failing tests**

`internal/store/skillstops_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestSkillStopAndResume(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const run = "aaaaaaa5"
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: run, RoomID: room, Repository: "Smana/Maku", Role: "implementer", Pin: skillPin()}); err != nil {
		t.Fatal(err)
	}

	if stopped, err := s.SkillStopped(ctx, run, "db-migration"); err != nil || stopped {
		t.Fatalf("SkillStopped before any action = (%v, %v), want (false, nil)", stopped, err)
	}
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "Smana/Maku", Name: "db-migration", Action: "stop", Actor: "bob"}); !errors.Is(err, ErrSkillReasonRequired) {
		t.Fatalf("stop without reason err = %v, want ErrSkillReasonRequired", err)
	}
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "db-migration", Action: "resume", Actor: "bob"}); !errors.Is(err, ErrSkillBadTransition) {
		t.Fatalf("resume of an unstopped skill err = %v, want ErrSkillBadTransition", err)
	}

	got, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "Smana/Maku", Name: "db-migration", Action: "stop", Actor: "bob", Reason: "It runs the wrong target."})
	if err != nil {
		t.Fatal(err)
	}
	if got.Repository != "smana/maku" || got.State != "stopped" || got.By != "bob" || got.Reason != "It runs the wrong target." {
		t.Fatalf("stop = %+v", got)
	}
	if stopped, err := s.SkillStopped(ctx, run, "db-migration"); err != nil || !stopped {
		t.Fatalf("SkillStopped after stop = (%v, %v), want (true, nil)", stopped, err)
	}
	if stopped, err := s.SkillStopped(ctx, "aaaaaaa6", "db-migration"); err != nil || stopped {
		t.Fatalf("SkillStopped for a run with no pin = (%v, %v), want (false, nil)", stopped, err)
	}
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "db-migration", Action: "stop", Actor: "bob", Reason: "again"}); !errors.Is(err, ErrSkillBadTransition) {
		t.Fatalf("second stop err = %v, want ErrSkillBadTransition", err)
	}

	all, err := s.StoppedSkills(ctx, "SMANA/MAKU")
	if err != nil || len(all) != 1 || all["db-migration"].State != "stopped" {
		t.Fatalf("StoppedSkills = (%+v, %v)", all, err)
	}

	got, err = s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "db-migration", Action: "resume", Actor: "alice"})
	if err != nil || got.State != "active" || got.By != "alice" {
		t.Fatalf("resume = (%+v, %v)", got, err)
	}
	if stopped, _ := s.SkillStopped(ctx, run, "db-migration"); stopped {
		t.Fatal("SkillStopped after resume = true")
	}
	if all, _ := s.StoppedSkills(ctx, "smana/maku"); len(all) != 0 {
		t.Fatalf("StoppedSkills after resume = %+v, want none", all)
	}

	hist, err := s.SkillStopHistory(ctx, "smana/maku", "db-migration")
	if err != nil || len(hist) != 2 || hist[0].Action != "resume" || hist[1].Action != "stop" || hist[1].Reason != "It runs the wrong target." {
		t.Fatalf("history = (%+v, %v), want resume then stop, newest first", hist, err)
	}
}

func TestSkillStopGuards(t *testing.T) {
	ctx := t.Context()
	s, broker, _, _ := open(t)
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "x", Action: "stop", Actor: "bob", Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, broker)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()

	cases := []struct {
		name string
		sql  string
	}{
		{"a state change without its action is refused", `UPDATE skill_stops SET state = 'active' WHERE repository = 'smana/maku' AND name = 'x'`},
		{"the action log refuses UPDATE", `UPDATE skill_stop_actions SET reason = 'edited'`},
		{"the action log refuses DELETE", `DELETE FROM skill_stop_actions`},
		{"the broker cannot DELETE a stop", `DELETE FROM skill_stops`},
		{"an unknown state is refused", `INSERT INTO skill_stops (repository, name, state) VALUES ('smana/maku', 'y', 'paused')`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := conn.Exec(ctx, tc.sql); err == nil {
				t.Fatalf("%s: succeeded, want an error", tc.sql)
			}
		})
	}
}

func TestPinEntryAcceptsTheStoppedRefusal(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	p := skillPin()
	p.Entries = append(p.Entries, skills.Entry{Name: "halted", Description: "d", Refusal: skills.RefusedStopped})
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: "aaaaaaa7", RoomID: room, Repository: "o/r", Role: "implementer", Pin: p}); err != nil {
		t.Fatalf("a pin with a stopped entry: %v", err)
	}
}
```

Add `"github.com/Smana/maku/internal/skills"` to the test's imports.

- [ ] **Step 2: Run them to see them fail**

Run: `go test -race -count=1 ./internal/store -run 'TestSkillStop|TestPinEntryAcceptsTheStoppedRefusal'`
Expected: FAIL to compile, `undefined: SkillStopAction`.

- [ ] **Step 3: Add the refusal code**

In `internal/skills/skills.go`, add to the refusal-code `const` block:

```go
	RefusedStopped     = "stopped"
```

and append it to `Refusals`, last:

```go
var Refusals = []string{RefusedSkillMD, RefusedFiles, RefusedFile, RefusedSize, RefusedNotText, RefusedInvisible,
	RefusedNotAFile, RefusedType, RefusedFrontmatter, RefusedRoles, RefusedOverLimit, RefusedSecret, RefusedStopped}
```

Only the broker writes it (Task 4, at pin time): the factory's reader never does.

- [ ] **Step 4: Write the migration**

`internal/store/migrations/20261215120000_skill_stops.sql` (sorts after the newest, `20261212120000_run_skills.sql`):

```sql
-- The skill stop (run skills plan 2): a maintainer's per-skill, per-repository stop held outside
-- Git. Deny-only: it can hide and refuse a skill, never add or edit one. Applied by Atlas as
-- rooms_owner.

CREATE TABLE skill_stops (
  repository text        NOT NULL CHECK (repository = lower(repository) AND length(repository) BETWEEN 3 AND 201),
  name       text        NOT NULL CHECK (name ~ '^[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?$'),
  state      text        NOT NULL CHECK (state IN ('stopped', 'active')),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (repository, name)
);

CREATE TABLE skill_stop_actions (
  action_id  bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  repository text        NOT NULL,
  name       text        NOT NULL,
  action     text        NOT NULL CHECK (action IN ('stop', 'resume')),
  actor      text        NOT NULL CHECK (length(actor) BETWEEN 1 AND 128),
  reason     text        NOT NULL DEFAULT '' CHECK (octet_length(reason) <= 500),
  at         timestamptz NOT NULL DEFAULT now(),
  CHECK (action <> 'stop' OR length(btrim(reason)) > 0),
  FOREIGN KEY (repository, name) REFERENCES skill_stops (repository, name)
);
CREATE INDEX skill_stop_actions_skill ON skill_stop_actions (repository, name, action_id);

-- Every insert or state change of skill_stops records its matching action in the same transaction.
CREATE FUNCTION skill_stop_has_action() RETURNS trigger
  LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  want text;
BEGIN
  IF TG_OP = 'UPDATE' AND NEW.state = OLD.state THEN
    RETURN NULL;
  END IF;
  want := CASE NEW.state WHEN 'stopped' THEN 'stop' ELSE 'resume' END;
  IF NOT EXISTS (
    SELECT 1 FROM public.skill_stop_actions a
    WHERE a.repository = NEW.repository AND a.name = NEW.name AND a.action = want AND a.at = now()
  ) THEN
    RAISE EXCEPTION 'skill %/% state % requires a % action', NEW.repository, NEW.name, NEW.state, want
      USING ERRCODE = 'check_violation';
  END IF;
  RETURN NULL;
END $$;

CREATE CONSTRAINT TRIGGER skill_stop_has_action
  AFTER INSERT OR UPDATE ON skill_stops
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
  EXECUTE FUNCTION skill_stop_has_action();

CREATE FUNCTION skill_stop_actions_append_only() RETURNS trigger
  LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  RAISE EXCEPTION 'skill stop history is append-only' USING ERRCODE = 'insufficient_privilege';
END $$;

CREATE TRIGGER skill_stop_actions_append_only
  BEFORE UPDATE OR DELETE ON skill_stop_actions
  FOR EACH ROW EXECUTE FUNCTION skill_stop_actions_append_only();
CREATE TRIGGER skill_stop_actions_no_truncate
  BEFORE TRUNCATE ON skill_stop_actions
  FOR EACH STATEMENT EXECUTE FUNCTION skill_stop_actions_append_only();

-- A skill stopped when a run is pinned is recorded in the pin as not offered, code 'stopped'.
-- The list is skills.Refusals, in its order: plan 1's twelve codes, then 'stopped'.
ALTER TABLE skill_pin_entries DROP CONSTRAINT skill_pin_entries_refusal_check;
ALTER TABLE skill_pin_entries ADD CONSTRAINT skill_pin_entries_refusal_check
  CHECK (refusal IN ('', 'skill_md_too_large', 'too_many_files', 'file_too_large', 'skill_too_large',
                     'not_text', 'invisible_characters', 'not_a_file', 'refused_type', 'bad_frontmatter',
                     'bad_roles', 'over_limit', 'secret_found', 'stopped'));

GRANT SELECT, INSERT, UPDATE ON skill_stops TO rooms_broker;
GRANT SELECT, INSERT ON skill_stop_actions TO rooms_broker;

ALTER TABLE skill_stops ENABLE ROW LEVEL SECURITY;
ALTER TABLE skill_stop_actions ENABLE ROW LEVEL SECURITY;

CREATE POLICY broker_skill_stops ON skill_stops FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_read_skill_stop_actions ON skill_stop_actions FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_skill_stop_actions ON skill_stop_actions FOR INSERT TO rooms_broker WITH CHECK (true);
```

Before writing the `ALTER`, compare its list with `skills.Refusals` after Step 3: same codes, same order. Add `- ./20261215120000_skill_stops.sql` to `kustomization.yaml` after `- ./20261212120000_run_skills.sql`, then run:

```bash
atlas migrate hash --dir file://internal/store/migrations
```

- [ ] **Step 5: Write the store code**

`internal/store/skillstops.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// SkillStopAction is one stop or resume of a run skill, by name, in one repository.
type SkillStopAction struct {
	Repository string
	Name       string
	Action     string // "stop" or "resume"
	Actor      string
	Reason     string
}

// SkillStop is a skill's stop state and its latest action.
type SkillStop struct {
	Repository string
	Name       string
	State      string
	UpdatedAt  time.Time
	By         string
	Reason     string
}

// SkillStopHistoryEntry is one recorded stop or resume.
type SkillStopHistoryEntry struct {
	Action, Actor, Reason string
	At                    time.Time
}

// ErrSkillReasonRequired refuses a stop with no reason.
var ErrSkillReasonRequired = errors.New("store: a skill stop needs a reason")

// ErrSkillBadTransition refuses a stop of a stopped skill or a resume of one that is not stopped.
var ErrSkillBadTransition = errors.New("store: skill action does not apply to its current state")

// ActOnSkill stops or resumes a.Name in a.Repository, recording the action in the same
// transaction. The stop only ever subtracts: it never adds or edits a skill.
func (s *Store) ActOnSkill(ctx context.Context, a SkillStopAction) (SkillStop, error) {
	repo := strings.ToLower(a.Repository)
	a.Reason = strings.TrimSpace(a.Reason)
	var next string
	switch a.Action {
	case "stop":
		if a.Reason == "" {
			return SkillStop{}, ErrSkillReasonRequired
		}
		next = "stopped"
	case "resume":
		next = "active"
	default:
		return SkillStop{}, fmt.Errorf("store: skill action %q: %w", a.Action, ErrSkillBadTransition)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SkillStop{}, fmt.Errorf("store: act on skill: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var current string
	err = tx.QueryRow(ctx, `SELECT state FROM skill_stops WHERE repository = $1 AND name = $2 FOR UPDATE`, repo, a.Name).Scan(&current)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		current = "active"
	case err != nil:
		return SkillStop{}, fmt.Errorf("store: lock skill stop: %w", err)
	}
	if current == next {
		return SkillStop{}, ErrSkillBadTransition
	}
	// The row first (the action's foreign key), the action second; the deferred trigger checks both.
	if _, err := tx.Exec(ctx, `INSERT INTO skill_stops (repository, name, state, updated_at) VALUES ($1, $2, $3, now())
		ON CONFLICT (repository, name) DO UPDATE SET state = EXCLUDED.state, updated_at = now()`, repo, a.Name, next); err != nil {
		return SkillStop{}, fmt.Errorf("store: write skill stop: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO skill_stop_actions (repository, name, action, actor, reason) VALUES ($1, $2, $3, $4, $5)`,
		repo, a.Name, a.Action, a.Actor, a.Reason); err != nil {
		return SkillStop{}, fmt.Errorf("store: record skill action: %w", err)
	}
	out, err := scanSkillStop(tx.QueryRow(ctx, skillStopSelect+` WHERE s.repository = $1 AND s.name = $2`, repo, a.Name))
	if err != nil {
		return SkillStop{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SkillStop{}, fmt.Errorf("store: act on skill commit: %w", err)
	}
	return out, nil
}

const skillStopSelect = `SELECT s.repository, s.name, s.state, s.updated_at, a.actor, a.reason
	FROM skill_stops s
	JOIN LATERAL (SELECT actor, reason FROM skill_stop_actions x
	              WHERE x.repository = s.repository AND x.name = s.name
	              ORDER BY x.action_id DESC LIMIT 1) a ON true`

func scanSkillStop(row pgx.Row) (SkillStop, error) {
	var out SkillStop
	if err := row.Scan(&out.Repository, &out.Name, &out.State, &out.UpdatedAt, &out.By, &out.Reason); err != nil {
		return SkillStop{}, fmt.Errorf("store: read skill stop: %w", err)
	}
	return out, nil
}

// SkillStopped reports whether name is stopped in the repository runID's pin was made for: the
// check skill_list and skill_load make. A run with no pin has no stopped skill.
func (s *Store) SkillStopped(ctx context.Context, runID, name string) (bool, error) {
	var stopped bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM skill_pins p
		JOIN skill_stops st ON st.repository = p.repository AND st.name = $2 AND st.state = 'stopped'
		WHERE p.run_id = $1)`, runID, name).Scan(&stopped)
	if err != nil {
		return false, fmt.Errorf("store: skill stopped: %w", err)
	}
	return stopped, nil
}

// StoppedSkills is every stopped skill of repository, by name.
func (s *Store) StoppedSkills(ctx context.Context, repository string) (map[string]SkillStop, error) {
	rows, err := s.pool.Query(ctx, skillStopSelect+` WHERE s.repository = $1 AND s.state = 'stopped'`, strings.ToLower(repository))
	if err != nil {
		return nil, fmt.Errorf("store: stopped skills: %w", err)
	}
	defer rows.Close()
	out := map[string]SkillStop{}
	for rows.Next() {
		st, err := scanSkillStop(rows)
		if err != nil {
			return nil, err
		}
		out[st.Name] = st
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: stopped skills: %w", err)
	}
	return out, nil
}

// SkillStopHistory is name's stops and resumes in repository, newest first.
func (s *Store) SkillStopHistory(ctx context.Context, repository, name string) ([]SkillStopHistoryEntry, error) {
	rows, err := s.pool.Query(ctx, `SELECT action, actor, reason, at FROM skill_stop_actions
		WHERE repository = $1 AND name = $2 ORDER BY action_id DESC LIMIT 100`, strings.ToLower(repository), name)
	if err != nil {
		return nil, fmt.Errorf("store: skill stop history: %w", err)
	}
	defer rows.Close()
	var out []SkillStopHistoryEntry
	for rows.Next() {
		var e SkillStopHistoryEntry
		if err := rows.Scan(&e.Action, &e.Actor, &e.Reason, &e.At); err != nil {
			return nil, fmt.Errorf("store: skill stop history: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
```

The stop and resume in one second by the same skill would leave two actions with the same `now()`: the trigger matches on action and time, so both pass; that is the lessons' behaviour too.

- [ ] **Step 6: Run the tests**

Run: `go test -race -count=1 ./internal/store -run 'TestSkillStop|TestPinEntryAcceptsTheStoppedRefusal|TestPinSkills'` (Docker must be running), then `go test -race -count=1 ./internal/skills`.
Expected: PASS. Then `atlas migrate validate --dir file://internal/store/migrations`: exit 0.

- [ ] **Step 7: Commit**

```bash
git add internal/store/migrations internal/store/skillstops.go internal/store/skillstops_test.go internal/skills/skills.go
git commit -m "feat(store): hold a per-skill stop outside Git"
```

---

### Task 3: Read skill usage from the bookkeeping

**Files:**
- Create: `internal/store/skillusage.go`
- Test: `internal/store/skillusage_test.go`

**Interfaces:**
- Consumes: plan 1's `PinSkills`, `RecordSkillLoad` (to seed tests) and tables (`skill_pins.at`, `skill_pins.commit_sha`, `skill_loads.at`); Task 2's `ActOnSkill`; the package const `room`.
- Produces:

```go
type SkillUsage struct {
	Name         string
	Offered      int        // runs whose pin offered it
	Loaded       int        // runs with at least one served load
	FirstOffered *time.Time
	LastLoad     *time.Time
	LastRefusal  string     // secret_found when the newest pin naming it refused it so; else ""
}
type SkillLoadRun struct {
	RunID, RoomID, Role, Commit string
	At                          time.Time // first served load in that run
}
type RoomSkillRun struct {
	RunID, Role, Commit, Outcome string
	Offered                      []string
	Refused                      map[string]string // name to refusal code
	Loaded                       []string
	StoppedAfterLoad             []string // loaded in this run, stopped later
	At                           time.Time
}
func (s *Store) SkillUsage(ctx context.Context, repository string) (map[string]SkillUsage, error)
func (s *Store) SkillLoadRuns(ctx context.Context, repository, name string, limit int) ([]SkillLoadRun, error)
func (s *Store) RoomSkills(ctx context.Context, roomID string) ([]RoomSkillRun, error)
// NeverLoaded is the D13 flag: offered to at least 20 runs, first offer at least 21 days before now, no served load.
func NeverLoaded(u SkillUsage, now time.Time) bool
```

`LastRefusal` carries only `secret_found`: the broker's redactor decides it at pin time, so the default branch read cannot show it (preflight C14). Every other refusal code the Skills tab reads from the default branch.

- [ ] **Step 1: Write the failing tests**

`internal/store/skillusage_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/skills"
)

func TestNeverLoaded(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	old := now.Add(-22 * 24 * time.Hour)
	young := now.Add(-20 * 24 * time.Hour)
	load := now.Add(-time.Hour)
	cases := []struct {
		name string
		u    SkillUsage
		want bool
	}{
		{"twenty offers over 21 days with no load is flagged", SkillUsage{Offered: 20, FirstOffered: &old}, true},
		{"nineteen offers is not enough", SkillUsage{Offered: 19, FirstOffered: &old}, false},
		{"younger than 21 days is not flagged", SkillUsage{Offered: 50, FirstOffered: &young}, false},
		{"one served load clears the flag", SkillUsage{Offered: 50, Loaded: 1, FirstOffered: &old, LastLoad: &load}, false},
		{"never offered is not flagged", SkillUsage{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NeverLoaded(tc.u, now); got != tc.want {
				t.Fatalf("NeverLoaded = %v, want %v", got, tc.want)
			}
		})
	}
}

// offered is a valid offered pin entry for name: its text and its hash agree, as the schema checks.
func offered(name string) skills.Entry {
	text := "---\nname: " + name + "\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\nSteps.\n"
	return skills.Entry{Name: name, Description: name + " desc", Offered: true, Text: text, SHA256: skills.SHA256Hex([]byte(text))}
}

func TestSkillUsageAndRoomSkills(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	pin := func(run string, entries ...skills.Entry) {
		t.Helper()
		p := skills.Pin{Commit: strings.Repeat("a", 40), Outcome: skills.OutcomePinned, Entries: entries}
		if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: run, RoomID: room, Repository: "smana/maku", Role: "implementer", Pin: p}); err != nil {
			t.Fatal(err)
		}
	}
	pin("aaaaaaa6", offered("chart-check"), offered("release"), skills.Entry{Name: "too-big", Refusal: skills.RefusedSkillMD})
	pin("aaaaaaa7", offered("chart-check"), skills.Entry{Name: "leaky", Refusal: skills.RefusedSecret})
	for _, l := range []struct{ run, outcome string }{
		{"aaaaaaa6", "served"}, {"aaaaaaa6", "served"}, // a second load in the same run
		{"aaaaaaa7", "unknown"},
	} {
		if err := s.RecordSkillLoad(ctx, l.run, "chart-check", l.outcome); err != nil {
			t.Fatal(err)
		}
	}

	u, err := s.SkillUsage(ctx, "Smana/Maku")
	if err != nil {
		t.Fatal(err)
	}
	if c := u["chart-check"]; c.Offered != 2 || c.Loaded != 1 || c.LastLoad == nil || c.FirstOffered == nil || c.LastRefusal != "" {
		t.Fatalf("chart-check usage = %+v, want offered 2, loaded 1", c)
	}
	if r := u["release"]; r.Offered != 1 || r.Loaded != 0 || r.LastLoad != nil {
		t.Fatalf("release usage = %+v", r)
	}
	if b := u["too-big"]; b.Offered != 0 || b.LastRefusal != "" {
		t.Fatalf("too-big usage = %+v, want never offered and no broker refusal", b)
	}
	if l := u["leaky"]; l.Offered != 0 || l.LastRefusal != skills.RefusedSecret {
		t.Fatalf("leaky usage = %+v, want LastRefusal secret_found", l)
	}

	runs, err := s.SkillLoadRuns(ctx, "smana/maku", "chart-check", 50)
	if err != nil || len(runs) != 1 || runs[0].RunID != "aaaaaaa6" || runs[0].RoomID != room {
		t.Fatalf("SkillLoadRuns = (%+v, %v)", runs, err)
	}

	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "chart-check", Action: "stop", Actor: "bob", Reason: "wrong target"}); err != nil {
		t.Fatal(err)
	}
	rs, err := s.RoomSkills(ctx, room)
	if err != nil || len(rs) != 2 {
		t.Fatalf("RoomSkills = (%+v, %v)", rs, err)
	}
	var a RoomSkillRun
	for _, r := range rs {
		if r.RunID == "aaaaaaa6" {
			a = r
		}
	}
	if len(a.Loaded) != 1 || a.Loaded[0] != "chart-check" || len(a.StoppedAfterLoad) != 1 || a.Refused["too-big"] != skills.RefusedSkillMD ||
		len(a.Offered) != 2 {
		t.Fatalf("run aaaaaaa6 = %+v", a)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test -race -count=1 ./internal/store -run 'TestNeverLoaded|TestSkillUsageAndRoomSkills'`
Expected: FAIL to compile, `undefined: SkillUsage`.

- [ ] **Step 3: Write the reads**

`internal/store/skillusage.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Smana/maku/internal/skills"
)

// Never-loaded thresholds (spec D13).
const (
	neverLoadedMinOffers = 20
	neverLoadedMinAge    = 21 * 24 * time.Hour
)

// SkillUsage is one skill's bookkeeping in one repository: never a verdict.
type SkillUsage struct {
	Name         string
	Offered      int
	Loaded       int
	FirstOffered *time.Time
	LastLoad     *time.Time
	// LastRefusal is secret_found when the newest pin naming the skill refused it so: the broker's
	// redactor decides it, so the default branch cannot show it. Empty otherwise.
	LastRefusal string
}

// SkillLoadRun is one run that loaded a skill at least once.
type SkillLoadRun struct {
	RunID, RoomID, Role, Commit string
	At                          time.Time
}

// RoomSkillRun is what one run of a room was offered, refused and loaded.
type RoomSkillRun struct {
	RunID, Role, Commit, Outcome string
	Offered                      []string
	Refused                      map[string]string
	Loaded                       []string
	StoppedAfterLoad             []string
	At                           time.Time
}

// NeverLoaded reports the D13 flag: offered to at least 20 runs, first offer at least 21 days
// before now, and no served load. It asks a human to look; it decides nothing.
func NeverLoaded(u SkillUsage, now time.Time) bool {
	return u.Loaded == 0 && u.Offered >= neverLoadedMinOffers && u.FirstOffered != nil &&
		now.Sub(*u.FirstOffered) >= neverLoadedMinAge
}

// SkillUsage counts, per skill named in repository's pins, the runs that were offered it and the
// runs that loaded it (a served load), with the first offer, the last load, and a broker refusal.
// Counts cover the pins retention keeps: they go with their room.
func (s *Store) SkillUsage(ctx context.Context, repository string) (map[string]SkillUsage, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.name,
		       count(DISTINCT p.run_id) FILTER (WHERE e.offered),
		       count(DISTINCT l.run_id),
		       min(p.at) FILTER (WHERE e.offered),
		       max(l.at),
		       (array_agg(e.refusal ORDER BY p.at DESC, p.run_id DESC))[1]
		FROM skill_pins p
		JOIN skill_pin_entries e ON e.run_id = p.run_id
		LEFT JOIN skill_loads l ON l.run_id = p.run_id AND l.name = e.name AND l.outcome = 'served'
		WHERE p.repository = $1
		GROUP BY e.name`, strings.ToLower(repository))
	if err != nil {
		return nil, fmt.Errorf("store: skill usage: %w", err)
	}
	defer rows.Close()
	out := map[string]SkillUsage{}
	for rows.Next() {
		var u SkillUsage
		var last string
		if err := rows.Scan(&u.Name, &u.Offered, &u.Loaded, &u.FirstOffered, &u.LastLoad, &last); err != nil {
			return nil, fmt.Errorf("store: skill usage: %w", err)
		}
		if last == skills.RefusedSecret {
			u.LastRefusal = last
		}
		out[u.Name] = u
	}
	return out, rows.Err()
}

// SkillLoadRuns is the newest limit runs of repository that loaded name, each at its first served load.
func (s *Store) SkillLoadRuns(ctx context.Context, repository, name string, limit int) ([]SkillLoadRun, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.run_id, p.room_id, p.role, p.commit_sha, min(l.at) AS first_load
		FROM skill_pins p
		JOIN skill_loads l ON l.run_id = p.run_id AND l.name = $2 AND l.outcome = 'served'
		WHERE p.repository = $1
		GROUP BY p.run_id, p.room_id, p.role, p.commit_sha
		ORDER BY first_load DESC
		LIMIT $3`, strings.ToLower(repository), name, limit)
	if err != nil {
		return nil, fmt.Errorf("store: skill load runs: %w", err)
	}
	defer rows.Close()
	var out []SkillLoadRun
	for rows.Next() {
		var r SkillLoadRun
		if err := rows.Scan(&r.RunID, &r.RoomID, &r.Role, &r.Commit, &r.At); err != nil {
			return nil, fmt.Errorf("store: skill load runs: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RoomSkills is every pinned run of roomID, oldest first, with what it was offered, refused and
// loaded, and which loaded skills were stopped after their first load.
func (s *Store) RoomSkills(ctx context.Context, roomID string) ([]RoomSkillRun, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.run_id, p.role, p.commit_sha, p.outcome, p.at,
		       coalesce(array_agg(e.name ORDER BY e.name) FILTER (WHERE e.offered), '{}'),
		       coalesce(array_agg(e.name ORDER BY e.name) FILTER (WHERE NOT e.offered), '{}'),
		       coalesce(array_agg(e.refusal ORDER BY e.name) FILTER (WHERE NOT e.offered), '{}'),
		       coalesce((SELECT array_agg(DISTINCT l.name) FROM skill_loads l
		                 WHERE l.run_id = p.run_id AND l.outcome = 'served'), '{}'),
		       coalesce((SELECT array_agg(DISTINCT l.name) FROM skill_loads l
		                 JOIN skill_stops st ON st.repository = p.repository AND st.name = l.name AND st.state = 'stopped'
		                 WHERE l.run_id = p.run_id AND l.outcome = 'served' AND st.updated_at > l.at), '{}')
		FROM skill_pins p
		LEFT JOIN skill_pin_entries e ON e.run_id = p.run_id
		WHERE p.room_id = $1
		GROUP BY p.run_id, p.role, p.commit_sha, p.outcome, p.at, p.repository
		ORDER BY p.at`, roomID)
	if err != nil {
		return nil, fmt.Errorf("store: room skills: %w", err)
	}
	defer rows.Close()
	var out []RoomSkillRun
	for rows.Next() {
		var r RoomSkillRun
		var refusedNames, refusedCodes []string
		if err := rows.Scan(&r.RunID, &r.Role, &r.Commit, &r.Outcome, &r.At,
			&r.Offered, &refusedNames, &refusedCodes, &r.Loaded, &r.StoppedAfterLoad); err != nil {
			return nil, fmt.Errorf("store: room skills: %w", err)
		}
		r.Refused = make(map[string]string, len(refusedNames))
		for i, n := range refusedNames {
			r.Refused[n] = refusedCodes[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
```

- [ ] **Step 4: Run the tests**

Run: `go test -race -count=1 ./internal/store -run 'TestNeverLoaded|TestSkillUsageAndRoomSkills|TestSkillStop'`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/store/skillusage.go internal/store/skillusage_test.go
git commit -m "feat(store): read skill offers, loads and a room's skills"
```

---

### Task 4: The broker honours the stop at pin, list and load

**Files:**
- Modify: `internal/bridgeapi/skills.go` (a stopped skill is pinned refused, `stopped`)
- Test: `internal/bridgeapi/skills_test.go`
- Modify: `internal/mcp/skills.go` (`skill_list` and `skill_load`)
- Test: `internal/mcp/skills_test.go`

**Interfaces:**
- Consumes: Task 2's `(*store.Store).StoppedSkills(ctx, repository)`, `(*store.Store).SkillStopped(ctx, runID, name)`, `skills.RefusedStopped`; plan 1's `bridgeapi.SkillPins`, `withoutSecrets`, `mcp.SkillStore`, `SkillTools`, `loadSkill`, test fakes `fakeSkillPins` (bridgeapi) and `fakeSkillStore`, `loadStore`, `skillsCaller`, `tool`, `memLog` (mcp).
- Produces:

```go
// internal/bridgeapi/skills.go
type SkillPins interface {
	PinSkills(ctx context.Context, in store.SkillPinInput) (skills.Pin, bool, error)
	StoppedSkills(ctx context.Context, repository string) (map[string]store.SkillStop, error)
}
// internal/mcp/skills.go
type SkillStore interface {
	SkillPin(ctx context.Context, runID string) (skills.Pin, bool, error)
	SkillText(ctx context.Context, runID, name string) (text, sha256 string, found bool, err error)
	RecordSkillLoad(ctx context.Context, runID, name, outcome string) error
	SkillsLoaded(ctx context.Context, runID string) ([]string, error)
	SkillStopped(ctx context.Context, runID, name string) (bool, error)
}
const SkillStoppedText = "This skill was stopped by a maintainer. Continue without it."
```

Where the stop acts (spec D19, D32):

| When the stop was made | Where it acts | Effect |
|---|---|---|
| Before the run's pin | `bridgeapi.pinSkills` | the entry is stored not offered, refusal `stopped`; `skills_pinned` names it refused; a run left with nothing offered gets no skills annotation, so no tools |
| After the pin, run did not load it | `skill_list` | left out of the answer; the stored pin is not rewritten |
| After the pin, run loaded it | `skill_list` | kept, `loaded: true`, so `Agent-Skills` names it (D32) |
| Any time | `skill_load` | answers `SkillStoppedText`, outcome `stopped`, recorded and counted once; `SkillText` is not read |

- [ ] **Step 1: Write the failing tests**

In `internal/bridgeapi/skills_test.go`, give `fakeSkillPins` the stop read (add the field to the struct and the method below it):

```go
// fakeSkillPins records the input and answers as the store does: the first pin wins.
type fakeSkillPins struct {
	got      []store.SkillPinInput
	pins     map[string]skills.Pin
	stopped  map[string]store.SkillStop
	stopsErr error
}

func (f *fakeSkillPins) StoppedSkills(context.Context, string) (map[string]store.SkillStop, error) {
	return f.stopped, f.stopsErr
}
```

and add:

```go
func TestPinSkillsRefusesStoppedSkills(t *testing.T) {
	pin := skills.Pin{Commit: pinCommit, Outcome: skills.OutcomePinned, Entries: []skills.Entry{
		offeredEntry("alpha", "# alpha\n"), offeredEntry("beta", "# beta\n"),
	}}
	setup := func(t *testing.T, f *fakeSkillPins) (http.Handler, *memLog) {
		t.Helper()
		s, log, _ := newServer(t)
		s.OutputClient = factory
		s.SkillPins = f
		return s.Routes(), log
	}
	reply := func(t *testing.T, rec *httptest.ResponseRecorder) (out struct {
		Outcome string
		Offered []string
	}) {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("code %d: %s", rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	t.Run("a stopped skill is pinned refused and named so in the room", func(t *testing.T) {
		f := &fakeSkillPins{stopped: map[string]store.SkillStop{"beta": {Name: "beta", State: "stopped"}}}
		h, log := setup(t, f)
		out := reply(t, call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin)))
		if out.Outcome != skills.OutcomePinned || !slices.Equal(out.Offered, []string{"alpha"}) {
			t.Fatalf("reply %+v", out)
		}
		beta := f.got[0].Pin.Entries[1]
		if beta.Name != "beta" || beta.Offered || beta.Refusal != skills.RefusedStopped || beta.Text != "" || beta.SHA256 != "" {
			t.Fatalf("stored beta %+v", beta)
		}
		var mp envelope.MessagePayload
		if err := json.Unmarshal(log.stored()[0].Payload, &mp); err != nil {
			t.Fatal(err)
		}
		if len(mp.Skill.Refused) != 1 || mp.Skill.Refused[0] != (envelope.SkillRefusal{Name: "beta", Code: skills.RefusedStopped}) {
			t.Fatalf("payload %+v", mp.Skill)
		}
	})

	t.Run("every offered skill stopped leaves an empty pin", func(t *testing.T) {
		f := &fakeSkillPins{stopped: map[string]store.SkillStop{"alpha": {Name: "alpha"}, "beta": {Name: "beta"}}}
		h, _ := setup(t, f)
		if out := reply(t, call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin))); out.Outcome != skills.OutcomeEmpty || len(out.Offered) != 0 {
			t.Fatalf("reply %+v", out)
		}
	})

	t.Run("an unreadable stop list refuses the pin", func(t *testing.T) {
		f := &fakeSkillPins{stopsErr: errors.New("db down")}
		h, log := setup(t, f)
		if rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin)); rec.Code != http.StatusServiceUnavailable || len(f.got) != 0 || len(log.stored()) != 0 {
			t.Fatalf("code %d, stored %d, events %d", rec.Code, len(f.got), len(log.stored()))
		}
	})
}
```

Add `"net/http/httptest"` to that file's imports (`call` returns `*httptest.ResponseRecorder`).

In `internal/mcp/skills_test.go`, replace `fakeSkillStore` and its `SkillText` with:

```go
type fakeSkillStore struct {
	pin       skills.Pin
	texts     map[string]string
	textErr   error
	loads     []string
	stopped   map[string]bool
	stopErr   error
	textCalls int
}

func (f *fakeSkillStore) SkillText(_ context.Context, _, name string) (string, string, bool, error) {
	f.textCalls++
	if f.textErr != nil {
		return "", "", false, f.textErr
	}
	t, ok := f.texts[name]
	return t, skills.SHA256Hex([]byte(t)), ok, nil
}

func (f *fakeSkillStore) SkillStopped(_ context.Context, _, name string) (bool, error) {
	return f.stopped[name], f.stopErr
}
```

and add:

```go
func TestSkillLoadAnswersAStoppedSkill(t *testing.T) {
	for _, tc := range []struct {
		name        string
		stopErr     error
		wantLoad    string
		wantErr     bool
		wantStopped bool
	}{
		{name: "stopped", wantLoad: "a stopped", wantStopped: true},
		{name: "the stop cannot be read", stopErr: errors.New("db down"), wantLoad: "a error", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := loadStore()
			st.stopped, st.stopErr = map[string]bool{"a": true}, tc.stopErr
			log := &memLog{}
			var counted []string
			out, err := tool(SkillTools(st, log, time.Now, func(_ context.Context, o string) { counted = append(counted, o) }, nil), "skill_load").
				Call(t.Context(), skillsCaller(), json.RawMessage(`{"name":"a"}`))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err %v", err)
			}
			if !slices.Equal(st.loads, []string{tc.wantLoad}) || !slices.Equal(counted, []string{strings.Fields(tc.wantLoad)[1]}) {
				t.Fatalf("loads %v counted %v: recorded and counted once", st.loads, counted)
			}
			if st.textCalls != 0 || len(log.drafts) != 0 {
				t.Fatalf("text reads %d, events %d: a stopped skill is neither read nor announced", st.textCalls, len(log.drafts))
			}
			got, _ := json.Marshal(out)
			if tc.wantStopped && (!strings.Contains(string(got), SkillStoppedText) || strings.Contains(string(got), "Run scripts")) {
				t.Fatalf("answer %s", got)
			}
		})
	}
}

func TestSkillListLeavesOutAStoppedSkillUnlessLoaded(t *testing.T) {
	for _, tc := range []struct {
		name  string
		loads []string
		want  []string
	}{
		{"a stopped skill the run did not load is left out (D19)", nil, []string{"a"}},
		{"a stopped skill the run loaded stays listed, loaded (D32)", []string{"b served"}, []string{"a", "b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := loadStore()
			st.pin.Entries = append(st.pin.Entries, skills.Entry{Name: "b", Description: "Use for b.", Offered: true})
			st.stopped, st.loads = map[string]bool{"b": true}, tc.loads
			out, err := tool(SkillTools(st, &memLog{}, time.Now, nil, nil), "skill_list").Call(t.Context(), skillsCaller(), json.RawMessage(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(out)
			var answer struct {
				Skills []struct {
					Name   string `json:"name"`
					Loaded bool   `json:"loaded"`
				} `json:"skills"`
			}
			if err := json.Unmarshal(got, &answer); err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, s := range answer.Skills {
				names = append(names, s.Name)
				if s.Name == "b" && !s.Loaded {
					t.Fatalf("%s: a kept stopped skill is marked loaded", got)
				}
			}
			if !slices.Equal(names, tc.want) {
				t.Fatalf("listed %v, want %v", names, tc.want)
			}
		})
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test -race -count=1 ./internal/bridgeapi -run TestPinSkillsRefusesStoppedSkills` and `go test -race -count=1 ./internal/mcp -run 'TestSkillLoadAnswersAStoppedSkill|TestSkillListLeavesOutAStoppedSkillUnlessLoaded'`
Expected: FAIL: `SkillStoppedText` undefined; the stopped skill is pinned offered.

- [ ] **Step 3: Refuse a stopped skill at pin time**

In `internal/bridgeapi/skills.go`, extend the interface:

```go
// SkillPins stores a run's skill pin and reads the repository's stopped skills; *store.Store
// implements it.
type SkillPins interface {
	PinSkills(ctx context.Context, in store.SkillPinInput) (skills.Pin, bool, error)
	StoppedSkills(ctx context.Context, repository string) (map[string]store.SkillStop, error)
}
```

In `pinSkills`, right after the `withoutSecrets` block and before `s.SkillPins.PinSkills`:

```go
	if pin, err = s.withoutStopped(r.Context(), in.Repository, pin); err != nil {
		s.log().Error("pin skills: stops", "room", in.RoomID, "run", in.RunID, errAttr(err))
		fail(w, http.StatusServiceUnavailable, wire.ReasonLogUnavailable)
		return
	}
```

and below `withoutSecrets`:

```go
// withoutStopped refuses, as stopped, every offered skill a maintainer stopped in repository
// (D19): the run neither lists nor extracts it, and skills_pinned names it refused. Deny-only: it
// never offers a skill the factory did not. A pin left with nothing offered becomes empty.
func (s *Server) withoutStopped(ctx context.Context, repository string, p skills.Pin) (skills.Pin, error) {
	stops, err := s.SkillPins.StoppedSkills(ctx, repository)
	if err != nil {
		return skills.Pin{}, err
	}
	if len(stops) == 0 {
		return p, nil
	}
	p.Entries = slices.Clone(p.Entries)
	offered := 0
	for i, e := range p.Entries {
		if _, stopped := stops[e.Name]; stopped && e.Offered {
			p.Entries[i] = skills.Entry{Name: e.Name, Description: e.Description, Refusal: skills.RefusedStopped}
			continue
		}
		if e.Offered {
			offered++
		}
	}
	if offered == 0 && p.Outcome == skills.OutcomePinned {
		p.Outcome = skills.OutcomeEmpty
	}
	return p, nil
}
```

- [ ] **Step 4: Honour the stop in `skill_list` and `skill_load`**

In `internal/mcp/skills.go`, add `SkillStopped` to `SkillStore` (the Interfaces block above) with the doc line `// SkillStopped reports whether name is stopped in the repository runID was pinned for (plan 2).`, and below `NoSuchSkill`:

```go
// SkillStoppedText is skill_load's answer for a skill a maintainer stopped (D19, outcome stopped):
// a plain answer, not an error, so the run continues without it.
const SkillStoppedText = "This skill was stopped by a maintainer. Continue without it."
```

In `skill_list`'s `Call`, replace the loop over `p.Offered()` with:

```go
				for _, e := range p.Offered() {
					isLoaded := slices.Contains(loaded, e.Name)
					// D19: a stop made after the pin leaves the skill out. D32: a skill this run already
					// loaded stays listed, loaded, so the Agent-Skills footer names what the run used.
					if !isLoaded {
						stopped, err := st.SkillStopped(ctx, c.Run.ID, e.Name)
						if err != nil { // listed: skill_load checks the stop again on every call
							lg.Warn("skill_list: a skill's stop could not be read, it stays listed", "room", c.Run.Room, "run", c.Run.ID)
						}
						if stopped {
							continue
						}
					}
					out.Skills = append(out.Skills, item{Name: e.Name, Description: e.Description, Files: e.Files, Loaded: isLoaded})
				}
```

At the top of `loadSkill`, before `st.SkillText`:

```go
	stopped, err := st.SkillStopped(ctx, c.Run.ID, name)
	switch {
	case err != nil:
		return nil, "error", err
	case stopped:
		return mcpwire.Content{"content": []map[string]string{{"type": "text", "text": SkillStoppedText}}}, "stopped", nil
	}
```

`skill_load`'s `Call` already records and counts the outcome `loadSkill` returns, once. A stopped name not in the run's pin answers `stopped` rather than `unknown`: both refuse, and the stop is the truer reason.

`internal/app/mcp.go` keeps `roomLog.(mcp.SkillStore)`: `*store.Store` gained `SkillStopped(ctx, runID, name)` in Task 2. `internal/app/broker.go`'s `api.SkillPins = st` keeps compiling for the same reason (`StoppedSkills`).

- [ ] **Step 5: Run the packages' tests**

Run: `go test -race -count=1 ./internal/bridgeapi ./internal/mcp ./internal/app -run 'Skill'`
Expected: PASS, plan 1's skill tests included.

- [ ] **Step 6: Commit**

```bash
git add internal/bridgeapi/skills.go internal/bridgeapi/skills_test.go internal/mcp/skills.go internal/mcp/skills_test.go
git commit -m "feat(skills): refuse and unlist stopped skills at once"
```

---

### Task 5: The factory's skill reads and their client

The tab lists every marked skill on the default branch, whatever its role and whether it was refused. Plan 1's pin answers one role, inside a run's creation. **Decision (preflight C5): two read-only routes on the factory's API, `GET /v1/skills/{owner}/{name}` and `GET /v1/skills/{owner}/{name}/{skill}`, read with the human's own token as `GET /v1/catalogue/{owner}/{name}` is; the broker calls them through `runrequest.Factory`.** A system-caller route would need `api.systemIssuer`, which no demo sets (spec, [Reading and pinning](../specs/2026-12-04-skills-for-task-runs-design.md#reading-and-pinning-factory-then-broker)); the demo sets `factoryURL`, which these need.

**Files:**
- Modify: `internal/skills/skills.go` (`Frontmatter.Source`), create `internal/skills/listing.go`
- Modify: `internal/factory/skillpin/skillpin.go` (`MarkedSkills`, `Marked`)
- Create: `internal/factory/api/skills.go`; modify `internal/factory/api/server.go` (field and routes)
- Modify: `internal/app/factory.go` (one reader for the reconciler and the API)
- Create: `internal/runrequest/skills.go`
- Test: `internal/skills/skills_test.go`, `internal/factory/skillpin/skillpin_test.go`, `internal/factory/api/skills_test.go`, `internal/runrequest/skills_test.go`

**Interfaces:**
- Consumes: plan 1's `skillpin.Reader`, its `check` cache and test `fakeSource`, `md`, `reader`; the factory API's `Auth.Authenticate`, `readable`, `Owned`, `refuse`, `reply`, test helpers `catalogueServer`, `getAs`, `coordPrimary`; `runrequest.Factory.call`, `ErrRefused`, `ErrForbidden`.
- Produces:

```go
// internal/skills/listing.go (Kubernetes-free, shared by both sides)
type Listed struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Roles       []string          `json:"roles"`
	Refusal     string            `json:"refusal,omitempty"`   // a validation refusal: offered to no role
	OverLimit   []string          `json:"overLimit,omitempty"` // roles for which it falls past the 20 cap
	SkillMDSize int64             `json:"skillMDSize"`         // 0 for a refused skill
	Files       []File            `json:"files"`               // every file but SKILL.md; empty for a refused skill
	Source      map[string]string `json:"source,omitempty"`    // the github-* provenance keys, when present
}
type Listing struct {
	Commit string   `json:"commit"`
	Skills []Listed `json:"skills"`
}
type ListedSkill struct {
	Commit string `json:"commit"`
	Skill  Listed `json:"skill"`
	Text   string `json:"text"` // SKILL.md at Commit; empty for a refused skill
}
// internal/skills/skills.go
type Frontmatter struct {
	Name, Description string
	Roles             []string
	Source            map[string]string // metadata keys starting "github-"
}
// internal/factory/skillpin
type Marked struct {
	skills.Listed
	Text string
}
func (r *Reader) MarkedSkills(ctx context.Context, repository string) (commit string, all []Marked, err error)
// internal/factory/api
type SkillLister interface {
	MarkedSkills(ctx context.Context, repository string) (string, []skillpin.Marked, error)
}
//   GET /v1/skills/{owner}/{name}          -> skills.Listing
//   GET /v1/skills/{owner}/{name}/{skill}  -> skills.ListedSkill
// internal/runrequest
func (f Factory) Skills(ctx context.Context, accessToken, repository string) (skills.Listing, error)
func (f Factory) Skill(ctx context.Context, accessToken, repository, name string) (skills.ListedSkill, error)
```

- [ ] **Step 1: Write the failing tests**

`internal/skills/skills_test.go`, add:

```go
func TestParseKeepsProvenanceKeys(t *testing.T) {
	text := "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n  github-repo: acme/skills\n  github-tree-sha: 0123abc\n  other: x\n---\n"
	fm, err := Parse(text)
	if err != nil || len(fm.Source) != 2 || fm.Source["github-repo"] != "acme/skills" || fm.Source["github-tree-sha"] != "0123abc" {
		t.Fatalf("Parse = (%+v, %v), want the two github-* keys only", fm, err)
	}
	if fm, _ := Parse("---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\n"); fm.Source != nil {
		t.Fatalf("Source = %v, want nil without provenance", fm.Source)
	}
}
```

`internal/factory/skillpin/skillpin_test.go`, add:

```go
func TestMarkedSkillsListsEveryMarkedSkill(t *testing.T) {
	cc := md("chart-check", "implementer tester")
	src := &fakeSource{head: strings.Repeat("c", 40), dirs: map[string]map[string]string{
		"chart-check": {"SKILL.md": cc, "scripts/run.sh": "#!/bin/sh\ntask chart:check\n"},
		"big":         {"SKILL.md": md("big", "implementer") + strings.Repeat("x", 40<<10)},
		"dev-only":    {"SKILL.md": md("dev-only", "")},
	}}
	commit, got, err := reader(src).MarkedSkills(t.Context(), "o/r")
	if err != nil || commit != src.head || len(got) != 2 {
		t.Fatalf("MarkedSkills = (%s, %+v, %v), want the two marked skills", commit, got, err)
	}
	big, chart := got[0], got[1] // name order
	if big.Name != "big" || big.Refusal != skills.RefusedSkillMD || big.Text != "" || len(big.Files) != 0 {
		t.Fatalf("big = %+v", big)
	}
	if chart.Name != "chart-check" || chart.Refusal != "" || !slices.Equal(chart.Roles, []string{"implementer", "tester"}) ||
		len(chart.Files) != 1 || chart.Files[0].Path != "scripts/run.sh" || chart.SkillMDSize != int64(len(cc)) || chart.Text != cc {
		t.Fatalf("chart-check = %+v", chart)
	}
}

func TestMarkedSkillsFlagsTheCapPerRole(t *testing.T) {
	dirs := map[string]map[string]string{}
	for i := range 22 {
		n := fmt.Sprintf("s%02d", i)
		dirs[n] = map[string]string{"SKILL.md": md(n, "implementer")}
	}
	_, got, err := reader(&fakeSource{head: strings.Repeat("c", 40), dirs: dirs}).MarkedSkills(t.Context(), "o/r")
	if err != nil || len(got) != 22 {
		t.Fatalf("MarkedSkills = (%d, %v)", len(got), err)
	}
	if len(got[19].OverLimit) != 0 || !slices.Equal(got[20].OverLimit, []string{"implementer"}) || got[20].Refusal != "" {
		t.Fatalf("s19 %+v, s20 %+v: past 20 a valid skill is over the limit, not refused", got[19].Listed, got[20].Listed)
	}
}
```

`internal/factory/api/skills_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/skillpin"
	"github.com/Smana/maku/internal/skills"
)

type fakeSkillLister struct {
	commit string
	marked []skillpin.Marked
	err    error
}

func (f *fakeSkillLister) MarkedSkills(context.Context, string) (string, []skillpin.Marked, error) {
	return f.commit, f.marked, f.err
}

const skillText = "---\nname: chart-check\ndescription: Check charts.\nmetadata:\n  maku-roles: implementer tester\n---\nRun task chart:check.\n"

func skillsServer(l SkillLister, owned bool) *Server {
	s := catalogueServer(true)
	s.Skills = l
	s.Owned = func(string) bool { return owned }
	return s
}

func lister() *fakeSkillLister {
	return &fakeSkillLister{commit: strings.Repeat("c", 40), marked: []skillpin.Marked{
		{Listed: skills.Listed{Name: "big", Description: "Too large.", Roles: []string{"implementer"}, Refusal: skills.RefusedSkillMD, Files: []skills.File{}}},
		{Listed: skills.Listed{Name: "chart-check", Description: "Check charts.", Roles: []string{"implementer", "tester"}, SkillMDSize: int64(len(skillText)),
			Files: []skills.File{{Path: "scripts/run.sh", Size: 20, SHA256: strings.Repeat("b", 64)}}}, Text: skillText},
	}}
}

func TestSkillRoutes(t *testing.T) {
	list := "/v1/skills/" + coordPrimary
	for name, tc := range map[string]struct {
		token, path string
		code        int
		want        string
	}{
		"a reader lists the skills":        {"human", list, http.StatusOK, `"name":"big"`},
		"one skill carries its text":       {"human", list + "/chart-check", http.StatusOK, "Run task chart:check."},
		"a skill not on the branch":        {"human", list + "/nope", http.StatusNotFound, `"not_found"`},
		"a name that is not a skill name":  {"human", list + "/Bad_Name", http.StatusBadRequest, `"bad_skill"`},
		"served but not readable":          {"reader", list, http.StatusNotFound, `"not_found"`},
		"an unserved repository":           {"human", "/v1/skills/Smana/elsewhere", http.StatusNotFound, `"not_found"`},
		"a sponsored principal":            {"slack", list, http.StatusForbidden, `"human_only"`},
		"a machine":                        {"machine", list, http.StatusForbidden, `"human_only"`},
		"unauthenticated":                  {"", list, http.StatusUnauthorized, `"unauthenticated"`},
	} {
		t.Run(name, func(t *testing.T) {
			w := getAs(skillsServer(lister(), true).Handler(), tc.token, tc.path)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("%d %s, want %d with %s", w.Code, w.Body, tc.code, tc.want)
			}
		})
	}

	w := getAs(skillsServer(lister(), true).Handler(), "human", list)
	var got skills.Listing
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Commit == "" || len(got.Skills) != 2 {
		t.Fatalf("listing = (%+v, %v)", got, err)
	}
	if strings.Contains(w.Body.String(), "Run task chart:check.") || strings.Contains(w.Body.String(), `"text"`) {
		t.Fatal("the list carries SKILL.md text")
	}
	w = getAs(skillsServer(lister(), true).Handler(), "human", list+"/chart-check")
	var one skills.ListedSkill
	if err := json.Unmarshal(w.Body.Bytes(), &one); err != nil || one.Skill.Name != "chart-check" || one.Text != skillText || one.Commit == "" {
		t.Fatalf("one skill = (%+v, %v)", one, err)
	}
}

func TestSkillRoutesRefusals(t *testing.T) {
	list := "/v1/skills/" + coordPrimary
	for name, tc := range map[string]struct {
		srv  *Server
		code int
		want string
	}{
		"another factory's repository": {skillsServer(lister(), false), http.StatusNotFound, `"not_found"`},
		"GitHub cannot be read":        {skillsServer(&fakeSkillLister{err: errors.New("502")}, true), http.StatusServiceUnavailable, `"skills_unavailable"`},
		"no reader configured":         {skillsServer(nil, true), http.StatusNotFound, ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := getAs(tc.srv.Handler(), "human", list)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		})
	}
}
```

`internal/runrequest/skills_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSkillsClient(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.EscapedPath()+" "+r.Header.Get("Authorization"))
		switch r.URL.EscapedPath() {
		case "/v1/skills/Smana/maku":
			_, _ = w.Write([]byte(`{"commit":"abc","skills":[{"name":"chart-check","description":"d","roles":["implementer"],"skillMDSize":10,"files":[]}]}`))
		case "/v1/skills/Smana/maku/chart-check":
			_, _ = w.Write([]byte(`{"commit":"abc","skill":{"name":"chart-check","description":"d","roles":["implementer"],"skillMDSize":10,"files":[]},"text":"Run it."}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))
		}
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}

	if _, err := f.Skills(t.Context(), "", "Smana/maku"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
	l, err := f.Skills(t.Context(), "tok", "Smana/maku")
	if err != nil || l.Commit != "abc" || len(l.Skills) != 1 || l.Skills[0].Name != "chart-check" || seen[0] != "GET /v1/skills/Smana/maku Bearer tok" {
		t.Fatalf("Skills = (%+v, %v) %q", l, err, seen)
	}
	one, err := f.Skill(t.Context(), "tok", "Smana/maku", "chart-check")
	if err != nil || one.Text != "Run it." || one.Skill.Name != "chart-check" {
		t.Fatalf("Skill = (%+v, %v)", one, err)
	}
	var ref ErrRefused
	if _, err := f.Skill(t.Context(), "tok", "Smana/maku", "nope"); !errors.As(err, &ref) || ref.Status != http.StatusNotFound {
		t.Fatalf("absent skill: %v", err)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test -race -count=1 ./internal/skills ./internal/factory/skillpin ./internal/factory/api ./internal/runrequest -run 'Provenance|MarkedSkills|SkillRoutes|SkillsClient'`
Expected: FAIL to compile, `undefined: skills.Listed`.

- [ ] **Step 3: Provenance and the listing types**

In `internal/skills/skills.go`, give `Frontmatter` its provenance:

```go
// Frontmatter is what a run's offer reads of SKILL.md: Roles is empty for a skill not marked for
// runs; Source holds the github-* metadata keys `gh skill` writes on import, when present.
type Frontmatter struct {
	Name, Description string
	Roles             []string
	Source            map[string]string
}
```

and in `Parse`, replace the final `return` with:

```go
	var source map[string]string
	for k, v := range raw.Metadata {
		if strings.HasPrefix(k, "github-") && len(k) <= 64 && len(v) <= 256 && CheckText([]byte(k+v)) == "" {
			if source == nil {
				source = map[string]string{}
			}
			source[k] = v
		}
	}
	return Frontmatter{Name: raw.Name, Description: desc, Roles: roles, Source: source}, nil
```

`internal/skills/listing.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package skills

// Listed is one marked skill on a repository's default branch as the Skills tab reads it: its
// roles, its validation refusal or the roles whose cap it falls past, its size and files, never
// its text.
type Listed struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Roles       []string          `json:"roles"`
	Refusal     string            `json:"refusal,omitempty"`
	OverLimit   []string          `json:"overLimit,omitempty"`
	SkillMDSize int64             `json:"skillMDSize"`
	Files       []File            `json:"files"`
	Source      map[string]string `json:"source,omitempty"`
}

// Listing is every marked skill on a repository's default branch at Commit, in name order.
type Listing struct {
	Commit string   `json:"commit"`
	Skills []Listed `json:"skills"`
}

// ListedSkill is one marked skill with its SKILL.md text at Commit; Text is empty for a refused one.
type ListedSkill struct {
	Commit string `json:"commit"`
	Skill  Listed `json:"skill"`
	Text   string `json:"text"`
}
```

- [ ] **Step 4: `MarkedSkills` beside `Pin`, from the same code**

In `internal/factory/skillpin/skillpin.go`, move the head of `Pin` (source, head commit, the skills directory, its listing) into `skillDirs`, and make `Pin` call it; the loop is unchanged:

```go
// skillDirs is repository's default-branch head commit and its .agents/skills directories in name
// order; dirs is nil when the directory does not exist.
func (r *Reader) skillDirs(ctx context.Context, repository string) (Source, string, []forge.TreeEntry, error) {
	src, ok := r.Sources(repository)
	if !ok || src == nil {
		return nil, "", nil, ErrNoSource
	}
	commit, err := src.DefaultBranchHead(ctx)
	if err != nil {
		return nil, "", nil, fmt.Errorf("skillpin: %w", err)
	}
	dirSHA, found, err := src.SubtreeSHA(ctx, commit, skills.Dir)
	if err != nil {
		return nil, "", nil, fmt.Errorf("skillpin: %w", err)
	}
	if !found {
		return src, commit, nil, nil
	}
	dirs, truncated, err := src.Tree(ctx, dirSHA, false)
	if err != nil {
		return nil, "", nil, fmt.Errorf("skillpin: %w", err)
	}
	if truncated {
		// A listing that lost entries would drop skills silently: the caller records unavailable.
		return nil, "", nil, ErrTruncated
	}
	slices.SortFunc(dirs, func(a, b forge.TreeEntry) int { return cmp.Compare(a.Path, b.Path) })
	return src, commit, dirs, nil
}

// Pin reads the skills role is offered on repository's default branch now. An error is the
// caller's to record as unavailable: the run starts without skills.
func (r *Reader) Pin(ctx context.Context, repository, role string) (skills.Pin, error) {
	if !slices.Contains(skills.RunRoles, role) {
		return skills.Pin{Outcome: skills.OutcomeEmpty}, nil
	}
	src, commit, dirs, err := r.skillDirs(ctx, repository)
	if err != nil {
		return skills.Pin{}, err
	}
	if dirs == nil {
		return skills.Pin{Commit: commit, Outcome: skills.OutcomeEmpty}, nil
	}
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
			e.Offered, e.SHA256, e.Text, e.Files = true, c.sha, c.text, slices.Clone(c.files)
			offered++
		}
		entries = append(entries, e)
		if len(entries) == maxEntries {
			break
		}
	}
	out := skills.Pin{Commit: commit, Outcome: skills.OutcomeEmpty, Entries: entries}
	if offered > 0 {
		out.Outcome = skills.OutcomePinned
	}
	return out, nil
}

// Marked is one marked skill on the default branch, before any role's selection, with its
// SKILL.md text when valid. Text never leaves the factory except on the one-skill read.
type Marked struct {
	skills.Listed
	Text string
}

// MarkedSkills is every skill under .agents/skills marked for runs, valid or refused, in name order,
// with the roles whose 20-skill cap a valid one falls past, counted as Pin counts. Same reads and
// cache as Pin; it records nothing.
func (r *Reader) MarkedSkills(ctx context.Context, repository string) (string, []Marked, error) {
	src, commit, dirs, err := r.skillDirs(ctx, repository)
	if err != nil {
		return "", nil, err
	}
	var out []Marked
	offered := map[string]int{}
	for _, d := range dirs {
		if d.Type != "tree" || !skills.ValidName(d.Path) {
			continue
		}
		c, err := r.check(ctx, src, d.Path, d.SHA)
		if err != nil {
			return "", nil, err
		}
		if c.skip {
			continue
		}
		m := Marked{Listed: skills.Listed{Name: d.Path, Description: c.fm.Description, Roles: slices.Clone(c.fm.Roles),
			Refusal: c.refusal, Files: []skills.File{}, Source: maps.Clone(c.fm.Source)}}
		if m.Roles == nil {
			m.Roles = []string{}
		}
		if c.refusal == "" {
			m.SkillMDSize, m.Text = int64(len(c.text)), c.text
			m.Files = append(m.Files, c.files...)
			for _, role := range m.Roles {
				if offered[role] >= skills.MaxOffered {
					m.OverLimit = append(m.OverLimit, role)
					continue
				}
				offered[role]++
			}
		}
		out = append(out, m)
		if len(out) == maxEntries {
			break
		}
	}
	return commit, out, nil
}
```

Add `"maps"` to the imports. `TestPin…` must pass unchanged: the refactor moves code, it changes no behaviour.

- [ ] **Step 5: The two routes**

`internal/factory/api/skills.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/skillpin"
	"github.com/Smana/maku/internal/skills"
)

const (
	// skillsRoute is the Skills tab's list: every marked skill on the default branch, no text.
	skillsRoute = "GET /v1/skills/{owner}/{name}"
	// skillRoute is one marked skill with its SKILL.md text at the head commit.
	skillRoute = "GET /v1/skills/{owner}/{name}/{skill}"
)

// SkillLister reads a repository's marked run skills on its default branch; *skillpin.Reader
// implements it.
type SkillLister interface {
	MarkedSkills(ctx context.Context, repository string) (string, []skillpin.Marked, error)
}

var _ SkillLister = (*skillpin.Reader)(nil)

// skillRepository authenticates a human caller, as the workflows catalogue does, and resolves the
// repository they read and this factory owns (the fence). It writes the refusal and returns "".
func (s *Server) skillRepository(w http.ResponseWriter, r *http.Request) string {
	if s.Skills == nil {
		http.NotFound(w, r)
		return ""
	}
	cfg := s.Cfg.Current()
	p, err := s.Auth.Authenticate(r)
	switch {
	case errors.Is(err, authn.ErrForbidden):
		refuse(w, http.StatusForbidden, "not_permitted")
		return ""
	case err != nil:
		refuse(w, http.StatusUnauthorized, "unauthenticated")
		return ""
	case p.Internal || p.Sponsored || p.Kind != envelope.ActorHuman || p.Sub == "":
		refuse(w, http.StatusForbidden, "human_only")
		return ""
	}
	repo := s.readable(cfg, w, r, p, r.PathValue("owner")+"/"+r.PathValue("name"))
	if repo == "" {
		return ""
	}
	if s.Owned == nil || !s.Owned(repo) { // v2 D7: another factory's skills are not this one's to read
		refuse(w, http.StatusNotFound, "not_found")
		return ""
	}
	return repo
}

// listSkills is GET /v1/skills/{owner}/{name}: every marked skill on the default branch, validated,
// for the broker's Skills tab. Read-only; it records nothing and returns no file contents.
func (s *Server) listSkills(w http.ResponseWriter, r *http.Request) {
	repo := s.skillRepository(w, r)
	if repo == "" {
		return
	}
	commit, marked, err := s.Skills.MarkedSkills(r.Context(), repo)
	if err != nil {
		refuse(w, http.StatusServiceUnavailable, "skills_unavailable")
		return
	}
	out := skills.Listing{Commit: commit, Skills: make([]skills.Listed, 0, len(marked))}
	for _, m := range marked {
		out.Skills = append(out.Skills, m.Listed)
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, out)
}

// getSkill is GET /v1/skills/{owner}/{name}/{skill}: one marked skill and its SKILL.md text at the
// head commit, for the tab's detail view. A name not marked on the default branch is a 404.
func (s *Server) getSkill(w http.ResponseWriter, r *http.Request) {
	repo := s.skillRepository(w, r)
	if repo == "" {
		return
	}
	name := r.PathValue("skill")
	if !skills.ValidName(name) {
		refuse(w, http.StatusBadRequest, "bad_skill")
		return
	}
	commit, marked, err := s.Skills.MarkedSkills(r.Context(), repo)
	if err != nil {
		refuse(w, http.StatusServiceUnavailable, "skills_unavailable")
		return
	}
	for _, m := range marked {
		if m.Name == name {
			w.Header().Set("Cache-Control", "no-store")
			reply(w, http.StatusOK, skills.ListedSkill{Commit: commit, Skill: m.Listed, Text: m.Text})
			return
		}
	}
	refuse(w, http.StatusNotFound, "not_found")
}
```

In `internal/factory/api/server.go`, add to `Server` after `Owned`:

```go
	// Skills reads a repository's marked run skills for the broker's Skills tab (run skills plan 2);
	// nil serves 404.
	Skills SkillLister
```

and register the routes after `mux.HandleFunc(catalogueRoute, s.catalogue)`:

```go
	mux.HandleFunc(skillsRoute, s.listSkills)
	mux.HandleFunc(skillRoute, s.getSkill)
```

In `internal/app/factory.go`, build the reader once, before `rec := &reconciler.Reconciler{…}`, so the tab and the pins share its cache:

```go
	skillReader := &skillpin.Reader{Sources: func(repo string) (skillpin.Source, bool) {
		c, ok := conns.get(repo)
		if !ok || c.gh == nil {
			return nil, false // never a typed-nil *forge.GitHub (C24)
		}
		return c.gh, true
	}}
```

replace the reconciler's `Skills: &skillpin.Reader{…}` with `Skills: skillReader`, and after `apiSrv := &api.Server{…}` add:

```go
	apiSrv.Skills = skillReader // the Skills tab's reads, same reader and cache as the pins (run skills plan 2)
```

- [ ] **Step 6: The broker's client**

`internal/runrequest/skills.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/Smana/maku/internal/skills"
)

func skillsPath(repository string) string {
	owner, name, _ := strings.Cut(repository, "/")
	return "/v1/skills/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

// Skills is GET /v1/skills/{owner}/{name} with the caller's own token: every marked run skill on the
// repository's default branch, without text. A refusal is an ErrRefused with its bounded reason.
func (f Factory) Skills(ctx context.Context, accessToken, repository string) (skills.Listing, error) {
	var out skills.Listing
	err := f.call(ctx, http.MethodGet, accessToken, skillsPath(repository), http.NoBody, &out)
	return out, err
}

// Skill is GET /v1/skills/{owner}/{name}/{skill} with the caller's own token: one marked run skill
// and its SKILL.md text. A name not on the default branch is an ErrRefused with Status 404.
func (f Factory) Skill(ctx context.Context, accessToken, repository, name string) (skills.ListedSkill, error) {
	var out skills.ListedSkill
	err := f.call(ctx, http.MethodGet, accessToken, skillsPath(repository)+"/"+url.PathEscape(name), http.NoBody, &out)
	return out, err
}
```

- [ ] **Step 7: Run the tests**

Run: `go test -race -count=1 ./internal/skills ./internal/factory/skillpin ./internal/factory/api ./internal/runrequest ./internal/app`
Expected: PASS, plan 1's `TestPin…` included.

- [ ] **Step 8: Commit**

```bash
git add internal/skills internal/factory/skillpin internal/factory/api/skills.go internal/factory/api/skills_test.go internal/factory/api/server.go internal/app/factory.go internal/runrequest/skills.go internal/runrequest/skills_test.go
git commit -m "feat(factory): serve the default branch's run skills to their readers"
```

---

### Task 6: The human API for skills

**Files:**
- Create: `internal/humanapi/skills.go`
- Modify: `internal/humanapi/server.go` (fields and routes), `internal/metrics/metrics.go` (the stop counter), `internal/app/broker.go` (wiring)
- Test: `internal/humanapi/skills_test.go`, `internal/metrics/metrics_test.go`

**Interfaces:**
- Consumes: Task 2's and Task 3's store methods; Task 5's `skills.Listing`, `skills.ListedSkill`, `runrequest.Factory.Skills` and `.Skill`, `runrequest.ErrRefused`; `Server.repoStanding`, `Server.principal`, `Server.readRoom`, `Server.lessonRateLimit`, `Server.lessonRedactor`, `writeLessonError`, `decodeLessonJSON`, `writeJSON`, `repositoryRE`, `routeTimeout`, `errNoSuchRoom`, `reasonAccessUnverified`, `authn.Principal.AccessToken`; tests' `setup`, `world`, `as`, `get`, `sendJSON`, `roomID` (a room on `Smana/maku`), `lessonError`.
- Produces:

```go
// internal/humanapi/skills.go
type SkillStore interface {
	ActOnSkill(ctx context.Context, a store.SkillStopAction) (store.SkillStop, error)
	StoppedSkills(ctx context.Context, repository string) (map[string]store.SkillStop, error)
	SkillStopHistory(ctx context.Context, repository, name string) ([]store.SkillStopHistoryEntry, error)
	SkillUsage(ctx context.Context, repository string) (map[string]store.SkillUsage, error)
	SkillLoadRuns(ctx context.Context, repository, name string, limit int) ([]store.SkillLoadRun, error)
	RoomSkills(ctx context.Context, roomID string) ([]store.RoomSkillRun, error)
}
type SkillCatalogue interface {
	Skills(ctx context.Context, accessToken, repository string) (skills.Listing, error)
	Skill(ctx context.Context, accessToken, repository, name string) (skills.ListedSkill, error)
}
// Server fields
Skills         SkillStore
SkillCatalogue SkillCatalogue
// metrics
func (s *Set) SkillStopAction(ctx context.Context, action string)
```

Routes and JSON (the web and the CLI read these exact keys):

| Route | Answer |
|---|---|
| `GET /api/skills?repo=owner/name` | `{"enabled":bool,"repository":"…","commit":"…","viewer":{"canStop":bool,"canResume":bool},"skills":[skillView]}` |
| `GET /api/skills/{owner}/{name}/{skill}` | `{"enabled":true,"repository":"…","commit":"…","viewer":{…},"skill":skillView,"text":"…","runs":[{"runID","roomID","role","commit","at"}],"history":[{"action","actor","reason","at"}],"links":{"file"?:"https://github.com/…/blob/<commit>/.agents/skills/<skill>/SKILL.md","history":"https://github.com/…/commits/HEAD/.agents/skills/<skill>"}}`; `file` absent for a stopped skill no longer on the default branch |
| `POST /api/skills/{owner}/{name}/{skill}/actions` | body `{"action":"stop"\|"resume","reason":"…"}`; answer `{"skill":{"name","state","by","reason","updatedAt"}}` |
| `GET /api/rooms/{id}/skills` | `{"enabled":bool,"repository":"…","viewer":{…},"stopped":[names],"runs":[{"runID","role","commit","outcome","offered":[…],"refused":{…},"loaded":[…],"stoppedAfterLoad":[…],"at"}]}` |

`skillView`: `{"name","description","roles":[…],"state":"offered"|"refused"|"stopped","refusal":"…","overLimit":[…],"stoppedBy","stoppedAt","stopReason","source":{…},"onDefaultBranch":bool,"skillMDSize","fileCount","files":[{"path","size"}],"offered":n,"loaded":n,"lastLoad":"…"|null,"neverLoaded":bool}`.

`refused` comes from the default branch's validation, else from `SkillUsage.LastRefusal` (`secret_found`, the broker's). A stopped name absent from the default branch is listed with `onDefaultBranch: false` so it can be resumed (a stop holds by name: spec, The stop).

`enabled` is `false` when `Skills` or `SkillCatalogue` is nil (no `factoryURL`); every other route then answers `404 skills_disabled`. The detail view reads only the one-skill factory route (no list read).

- [ ] **Step 1: Write the failing tests**

`internal/humanapi/skills_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

type memSkillStore struct {
	mu      sync.Mutex
	stops   map[string]store.SkillStop
	history []store.SkillStopHistoryEntry
	usage   map[string]store.SkillUsage
	runs    []store.SkillLoadRun
	room    []store.RoomSkillRun
}

func (m *memSkillStore) ActOnSkill(_ context.Context, a store.SkillStopAction) (store.SkillStop, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := m.stops[a.Name]
	if a.Action == "stop" && strings.TrimSpace(a.Reason) == "" {
		return store.SkillStop{}, store.ErrSkillReasonRequired
	}
	if (a.Action == "stop" && cur.State == "stopped") || (a.Action == "resume" && cur.State != "stopped") {
		return store.SkillStop{}, store.ErrSkillBadTransition
	}
	st := store.SkillStop{Repository: strings.ToLower(a.Repository), Name: a.Name, State: map[string]string{"stop": "stopped", "resume": "active"}[a.Action], By: a.Actor, Reason: a.Reason, UpdatedAt: time.Unix(1, 0)}
	m.stops[a.Name] = st
	m.history = append([]store.SkillStopHistoryEntry{{Action: a.Action, Actor: a.Actor, Reason: a.Reason}}, m.history...)
	return st, nil
}

func (m *memSkillStore) StoppedSkills(context.Context, string) (map[string]store.SkillStop, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]store.SkillStop{}
	for k, v := range m.stops {
		if v.State == "stopped" {
			out[k] = v
		}
	}
	return out, nil
}

func (m *memSkillStore) SkillStopHistory(context.Context, string, string) ([]store.SkillStopHistoryEntry, error) {
	return m.history, nil
}
func (m *memSkillStore) SkillUsage(context.Context, string) (map[string]store.SkillUsage, error) {
	return m.usage, nil
}
func (m *memSkillStore) SkillLoadRuns(context.Context, string, string, int) ([]store.SkillLoadRun, error) {
	return m.runs, nil
}
func (m *memSkillStore) RoomSkills(context.Context, string) ([]store.RoomSkillRun, error) {
	return m.room, nil
}

const skillsCommit = "0123456789abcdef0123456789abcdef01234567"

// memSkillCatalogue answers as the factory does: a name not on the default branch is a 404.
type memSkillCatalogue struct{ list skills.Listing }

func (m memSkillCatalogue) Skills(context.Context, string, string) (skills.Listing, error) {
	return m.list, nil
}

func (m memSkillCatalogue) Skill(_ context.Context, _, _, name string) (skills.ListedSkill, error) {
	for _, e := range m.list.Skills {
		if e.Name == name {
			return skills.ListedSkill{Commit: m.list.Commit, Skill: e, Text: "---\nname: chart-check\n---\nRun task chart:check."}, nil
		}
	}
	return skills.ListedSkill{}, runrequest.ErrRefused{Status: http.StatusNotFound, Reason: "not_found"}
}

func skillsSetup(t *testing.T, st *memSkillStore) env {
	t.Helper()
	old := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	return setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		w := world(map[string][]string{"Smana/maku": {"alice", "bob"}})
		w.writes = map[string][]string{"Smana/maku": {"bob"}}
		w.unlinked["carol"] = true
		w.gate(s)
		s.UI = fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html>rooms</html>")}}
		s.Now = func() time.Time { return time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC) }
		if st == nil {
			return
		}
		if st.stops == nil {
			st.stops = map[string]store.SkillStop{}
		}
		if st.usage == nil {
			st.usage = map[string]store.SkillUsage{
				"idle":  {Name: "idle", Offered: 25, FirstOffered: &old},
				"leaky": {Name: "leaky", LastRefusal: skills.RefusedSecret},
			}
		}
		s.Skills = st
		s.SkillCatalogue = memSkillCatalogue{list: skills.Listing{Commit: skillsCommit, Skills: []skills.Listed{
			{Name: "chart-check", Description: "Check charts.", Roles: []string{"implementer"}, SkillMDSize: 120, Files: []skills.File{}},
			{Name: "idle", Description: "Never used.", Roles: []string{"tester"}, SkillMDSize: 80, Files: []skills.File{}},
			{Name: "big", Description: "Too large.", Roles: []string{"implementer"}, Refusal: skills.RefusedSkillMD, Files: []skills.File{}},
			{Name: "leaky", Description: "Holds a key.", Roles: []string{"implementer"}, SkillMDSize: 60, Files: []skills.File{}},
		}}}
	})
}

type skillRow struct {
	Name            string `json:"name"`
	State           string `json:"state"`
	Refusal         string `json:"refusal"`
	Offered         int    `json:"offered"`
	NeverLoaded     bool   `json:"neverLoaded"`
	OnDefaultBranch bool   `json:"onDefaultBranch"`
}

func TestSkillsListJoinsGitAndBookkeeping(t *testing.T) {
	st := &memSkillStore{stops: map[string]store.SkillStop{"gone": {Name: "gone", State: "stopped", By: "bob", Reason: "removed"}}}
	e := skillsSetup(t, st)
	code, body := get(t, e, "/api/skills?repo=Smana/maku", as("alice", false))
	if code != http.StatusOK {
		t.Fatalf("list = %d %s", code, body)
	}
	var got struct {
		Enabled bool `json:"enabled"`
		Viewer  struct {
			CanStop bool `json:"canStop"`
		} `json:"viewer"`
		Skills []skillRow `json:"skills"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Viewer.CanStop || len(got.Skills) != 5 {
		t.Fatalf("list = %+v, want enabled, a reader cannot stop, five skills", got)
	}
	rows := map[string]skillRow{}
	for _, s := range got.Skills {
		rows[s.Name] = s
	}
	if rows["chart-check"].State != "offered" || rows["big"].State != "refused" || !rows["chart-check"].OnDefaultBranch {
		t.Fatalf("rows = %+v", rows)
	}
	if r := rows["idle"]; !r.NeverLoaded || r.Offered != 25 {
		t.Fatalf("idle = %+v, want neverLoaded and 25 offers", r)
	}
	if r := rows["leaky"]; r.State != "refused" || r.Refusal != skills.RefusedSecret {
		t.Fatalf("leaky = %+v, want refused secret_found from the broker's last pin", r)
	}
	if r := rows["gone"]; r.State != "stopped" || r.OnDefaultBranch {
		t.Fatalf("gone = %+v, want a stopped name off the default branch, listed", r)
	}
	if strings.Contains(body, "outcome") || strings.Contains(body, "cost") {
		t.Fatal("the list carries an outcome or a cost (D13)")
	}
}

func TestSkillStopNeedsWriteAndReason(t *testing.T) {
	st := &memSkillStore{}
	e := skillsSetup(t, st)
	path := "/api/skills/Smana/maku/chart-check/actions"
	cases := []struct {
		name     string
		user     string
		body     map[string]any
		wantCode int
		wantErr  string
	}{
		{"a reader cannot stop", "alice", map[string]any{"action": "stop", "reason": "r"}, http.StatusForbidden, "You need write access to Smana/maku to stop a skill."},
		{"a stop needs a reason", "bob", map[string]any{"action": "stop"}, http.StatusBadRequest, "Give a reason for stopping the skill; it is shown to everyone who sees it stopped."},
		{"an unknown action is refused", "bob", map[string]any{"action": "delete"}, http.StatusBadRequest, "Choose stop or resume as the skill action."},
		{"a writer stops with a reason", "bob", map[string]any{"action": "stop", "reason": "Runs the wrong target."}, http.StatusOK, ""},
		{"a second stop conflicts", "bob", map[string]any{"action": "stop", "reason": "again"}, http.StatusConflict, "The skill chart-check is already stopped; reload the page to see its state."},
		{"a writer resumes", "bob", map[string]any{"action": "resume"}, http.StatusOK, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := sendJSON(t, e, http.MethodPost, path, as(tc.user, false), tc.body)
			if code != tc.wantCode {
				t.Fatalf("code = %d %s, want %d", code, body, tc.wantCode)
			}
			if tc.wantErr != "" {
				var out lessonError
				if json.Unmarshal([]byte(body), &out) != nil || out.Message != tc.wantErr {
					t.Fatalf("message = %s, want %q", body, tc.wantErr)
				}
			}
		})
	}
	if len(st.history) != 2 || st.history[1].Actor == "" {
		t.Fatalf("history = %+v, want the stop then the resume, with an actor", st.history)
	}
}

func TestSkillStopUnknownSkillAndDisabled(t *testing.T) {
	e := skillsSetup(t, &memSkillStore{})
	code, body := sendJSON(t, e, http.MethodPost, "/api/skills/Smana/maku/nope/actions", as("bob", false), map[string]any{"action": "stop", "reason": "r"})
	if code != http.StatusOK {
		// A stop is keyed by name (spec: it also holds if the skill is removed and re-added),
		// so a name absent from the default branch may still be stopped.
		t.Fatalf("stop of an absent name = %d %s, want 200", code, body)
	}
	off := skillsSetup(t, nil)
	code, body = get(t, off, "/api/skills?repo=Smana/maku", as("alice", false))
	if code != http.StatusOK || !strings.Contains(body, `"enabled":false`) {
		t.Fatalf("disabled list = %d %s", code, body)
	}
	code, _ = sendJSON(t, off, http.MethodPost, "/api/skills/Smana/maku/x/actions", as("bob", false), map[string]any{"action": "stop", "reason": "r"})
	if code != http.StatusNotFound {
		t.Fatalf("disabled stop = %d, want 404", code)
	}
}

func TestSkillDetailAndRoomSkills(t *testing.T) {
	st := &memSkillStore{
		stops: map[string]store.SkillStop{
			"chart-check": {Name: "chart-check", State: "stopped", By: "bob", Reason: "wrong target"},
			"gone":        {Name: "gone", State: "stopped", By: "bob", Reason: "removed"},
		},
		history: []store.SkillStopHistoryEntry{{Action: "stop", Actor: "bob", Reason: "removed"}},
		runs:    []store.SkillLoadRun{{RunID: "aaaaaaaa", RoomID: "bbbbbbbb", Role: "implementer", Commit: "0123456"}},
		room: []store.RoomSkillRun{{RunID: "aaaaaaaa", Role: "implementer", Outcome: "pinned", Offered: []string{"chart-check"},
			Refused: map[string]string{}, Loaded: []string{"chart-check"}, StoppedAfterLoad: []string{"chart-check"}}},
	}
	e := skillsSetup(t, st)
	code, body := get(t, e, "/api/skills/Smana/maku/chart-check", as("alice", false))
	if code != http.StatusOK || !strings.Contains(body, "Run task chart:check.") || !strings.Contains(body, `"roomID":"bbbbbbbb"`) ||
		!strings.Contains(body, "/blob/"+skillsCommit+"/.agents/skills/chart-check/SKILL.md") {
		t.Fatalf("detail = %d %s", code, body)
	}
	code, _ = get(t, e, "/api/skills/Smana/maku/not-there", as("alice", false))
	if code != http.StatusNotFound {
		t.Fatalf("absent detail = %d, want 404", code)
	}
	code, body = get(t, e, "/api/skills/Smana/maku/gone", as("alice", false))
	if code != http.StatusOK || !strings.Contains(body, `"onDefaultBranch":false`) || !strings.Contains(body, `"state":"stopped"`) ||
		strings.Contains(body, `"file"`) {
		t.Fatalf("stopped, off the branch = %d %s", code, body)
	}
	code, body = get(t, e, "/api/rooms/"+roomID+"/skills", as("alice", false))
	if code != http.StatusOK || !strings.Contains(body, `"stoppedAfterLoad":["chart-check"]`) || !strings.Contains(body, `"stopped":["chart-check","gone"]`) {
		t.Fatalf("room skills = %d %s", code, body)
	}
}

func TestSkillErrorsAreSentences(t *testing.T) {
	e := skillsSetup(t, &memSkillStore{})
	cases := []struct {
		name, method, path, user string
		body                     any
	}{
		{"a bad repository", http.MethodGet, "/api/skills?repo=nope", "bob", nil},
		{"a reader of nothing", http.MethodGet, "/api/skills?repo=Smana/maku", "carol", nil},
		{"a bad skill name", http.MethodGet, "/api/skills/Smana/maku/Bad_Name", "bob", nil},
		{"an absent skill", http.MethodGet, "/api/skills/Smana/maku/not-there", "bob", nil},
		{"a reader stops", http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", "alice", map[string]any{"action": "stop", "reason": "r"}},
		{"no reason", http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", "bob", map[string]any{"action": "stop"}},
		{"an unknown action", http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", "bob", map[string]any{"action": "teleport"}},
		{"an unknown room", http.MethodGet, "/api/rooms/missing1/skills", "alice", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var code int
			var body string
			if tc.method == http.MethodGet {
				code, body = get(t, e, tc.path, as(tc.user, false))
			} else {
				code, body = sendJSON(t, e, tc.method, tc.path, as(tc.user, false), tc.body)
			}
			var out lessonError
			if code < 400 || json.Unmarshal([]byte(body), &out) != nil || out.Code == "" || !strings.HasSuffix(out.Message, ".") {
				t.Fatalf("error = %d %s (want {code, message} sentence ending with '.')", code, body)
			}
		})
	}
}
```

Add to `internal/metrics/metrics_test.go`, after `TestSkillCounters`:

```go
func TestSkillStopActionCounter(t *testing.T) {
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
	s.SkillStopAction(ctx, "stop")
	s.SkillStopAction(ctx, "drop table") // not in the closed set
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_skill_stop_actions_total{action="stop"} 1`,
		`maku_rooms_skill_stop_actions_total{action="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test -race -count=1 ./internal/humanapi -run 'TestSkill'` and `go test -race -count=1 ./internal/metrics -run TestSkillStopActionCounter`
Expected: FAIL to compile, `s.Skills undefined`, `s.SkillStopAction undefined`.

- [ ] **Step 3: Write the metric**

In `internal/metrics/metrics.go`: the field `skillStopActions metric.Int64Counter` in `Set` beside `skillLoads`; in `New`, after the `rooms_skill_loads_total` counter:

```go
	s.skillStopActions, err = meter.Int64Counter("rooms_skill_stop_actions_total",
		metric.WithDescription("Run skill stops and resumes, by action: stop or resume (skills for task runs)."))
	check(err)
```

the closed set beside `skillLoadOutcomes`:

```go
	skillStopActions     = map[string]bool{"stop": true, "resume": true}
```

and after `SkillLoad`:

```go
// SkillStopAction counts one stop or resume of a run skill. No skill or repository label.
func (s *Set) SkillStopAction(ctx context.Context, action string) {
	s.skillStopActions.Add(ctx, 1, metric.WithAttributes(attribute.String("action", closed(skillStopActions, action))))
}
```

- [ ] **Step 4: Write the handlers**

`internal/humanapi/skills.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

const maxSkillLoadRuns = 50

// SkillStore is the store's run-skill stop and bookkeeping as the human API reads and writes them;
// *store.Store implements it.
type SkillStore interface {
	ActOnSkill(ctx context.Context, a store.SkillStopAction) (store.SkillStop, error)
	StoppedSkills(ctx context.Context, repository string) (map[string]store.SkillStop, error)
	SkillStopHistory(ctx context.Context, repository, name string) ([]store.SkillStopHistoryEntry, error)
	SkillUsage(ctx context.Context, repository string) (map[string]store.SkillUsage, error)
	SkillLoadRuns(ctx context.Context, repository, name string, limit int) ([]store.SkillLoadRun, error)
	RoomSkills(ctx context.Context, roomID string) ([]store.RoomSkillRun, error)
}

var _ SkillStore = (*store.Store)(nil)

// SkillCatalogue reads a repository's marked run skills on its default branch through the factory,
// with the caller's own token; runrequest.Factory implements it.
type SkillCatalogue interface {
	Skills(ctx context.Context, accessToken, repository string) (skills.Listing, error)
	Skill(ctx context.Context, accessToken, repository, name string) (skills.ListedSkill, error)
}

var _ SkillCatalogue = runrequest.Factory{}

type skillViewer struct {
	CanStop   bool `json:"canStop"`
	CanResume bool `json:"canResume"`
}

type skillFileView struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type skillView struct {
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Roles           []string          `json:"roles"`
	State           string            `json:"state"`
	Refusal         string            `json:"refusal,omitempty"`
	OverLimit       []string          `json:"overLimit,omitempty"`
	StoppedBy       string            `json:"stoppedBy,omitempty"`
	StoppedAt       *time.Time        `json:"stoppedAt,omitempty"`
	StopReason      string            `json:"stopReason,omitempty"`
	Source          map[string]string `json:"source,omitempty"`
	OnDefaultBranch bool              `json:"onDefaultBranch"`
	SkillMDSize     int64             `json:"skillMDSize"`
	FileCount       int               `json:"fileCount"`
	Files           []skillFileView   `json:"files"`
	Offered         int               `json:"offered"`
	Loaded          int               `json:"loaded"`
	LastLoad        *time.Time        `json:"lastLoad"`
	NeverLoaded     bool              `json:"neverLoaded"`
}

func (s *Server) skillsEnabled() bool { return s.Skills != nil && s.SkillCatalogue != nil }

// skillViewFor joins one skill of the default branch (or, onBranch false, a stopped name no longer
// there) with its stop and its bookkeeping. A refusal is the branch's validation, else the
// broker's at the last pin (secret_found).
func skillViewFor(e skills.Listed, onBranch bool, stop *store.SkillStop, u store.SkillUsage, now time.Time) skillView {
	roles := e.Roles
	if roles == nil {
		roles = []string{}
	}
	v := skillView{Name: e.Name, Description: e.Description, Roles: roles, State: "offered", OverLimit: e.OverLimit,
		Source: e.Source, OnDefaultBranch: onBranch, SkillMDSize: e.SkillMDSize, Files: []skillFileView{},
		Offered: u.Offered, Loaded: u.Loaded, LastLoad: u.LastLoad, NeverLoaded: store.NeverLoaded(u, now)}
	if onBranch {
		v.FileCount = len(e.Files) + 1
	}
	for _, f := range e.Files {
		v.Files = append(v.Files, skillFileView{Path: f.Path, Size: f.Size})
	}
	switch {
	case e.Refusal != "":
		v.State, v.Refusal = "refused", e.Refusal
	case u.LastRefusal != "":
		v.State, v.Refusal = "refused", u.LastRefusal
	}
	if stop != nil {
		at := stop.UpdatedAt
		v.State, v.StoppedBy, v.StoppedAt, v.StopReason = "stopped", stop.By, &at, stop.Reason
	}
	return v
}

func stopFor(stops map[string]store.SkillStop, name string) *store.SkillStop {
	if st, ok := stops[name]; ok {
		return &st
	}
	return nil
}

// notOnFactory reports the factory's 404: a repository it does not serve, or a skill not on the
// default branch.
func notOnFactory(err error) bool {
	var ref runrequest.ErrRefused
	return errors.As(err, &ref) && ref.Status == http.StatusNotFound
}

// skillStanding checks repo's shape and that the caller reads it, and says whether they may stop.
// It writes the refusal and returns ok=false when they may not read it.
func (s *Server) skillStanding(w http.ResponseWriter, r *http.Request, p authn.Principal, repo string) (skillViewer, bool) {
	if len(repo) > 140 || !repositoryRE.MatchString(repo) {
		writeLessonError(w, http.StatusBadRequest, "bad_repository", "Specify the repository as owner/name.")
		return skillViewer{}, false
	}
	read, write, _, err := s.repoStanding(r.Context(), p, repo)
	switch {
	case err != nil:
		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return skillViewer{}, false
	case !read:
		writeLessonError(w, http.StatusForbidden, "not_permitted", fmt.Sprintf("You need read access to %s to see its skills.", repo))
		return skillViewer{}, false
	}
	return skillViewer{CanStop: write, CanResume: write}, true
}

// skillBookkeeping is repo's stops and usage, or a written refusal and ok=false.
func (s *Server) skillBookkeeping(ctx context.Context, w http.ResponseWriter, repo string) (map[string]store.SkillStop, map[string]store.SkillUsage, bool) {
	stops, err := s.Skills.StoppedSkills(ctx, repo)
	if err != nil {
		s.log().Warn("stopped skills failed", "repository", repo, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skills' state could not be read right now; retry in a moment.")
		return nil, nil, false
	}
	usage, err := s.Skills.SkillUsage(ctx, repo)
	if err != nil {
		s.log().Warn("skill usage failed", "repository", repo, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skills' use could not be read right now; retry in a moment.")
		return nil, nil, false
	}
	return stops, usage, true
}

// listSkills: GET /api/skills?repo=owner/name
func (s *Server) listSkills(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() {
		writeJSON(w, map[string]any{"enabled": false})
		return
	}
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	viewer, ok := s.skillStanding(w, r, p, repo)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	list, err := s.SkillCatalogue.Skills(ctx, p.AccessToken, repo)
	switch {
	case notOnFactory(err):
		writeLessonError(w, http.StatusNotFound, "not_served", fmt.Sprintf("The factory does not serve %s; choose a repository it serves.", repo))
		return
	case err != nil:
		s.log().Warn("skill listing failed", "repository", repo, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The repository's skills could not be read from GitHub right now; retry in a moment.")
		return
	}
	stops, usage, ok := s.skillBookkeeping(ctx, w, repo)
	if !ok {
		return
	}
	now := s.now()
	views := make([]skillView, 0, len(list.Skills)+len(stops))
	onBranch := map[string]bool{}
	for _, e := range list.Skills {
		onBranch[e.Name] = true
		views = append(views, skillViewFor(e, true, stopFor(stops, e.Name), usage[e.Name], now))
	}
	// A stop holds by name (spec, The stop): a stopped skill gone from the branch stays listed, to resume.
	for name := range stops {
		if !onBranch[name] {
			views = append(views, skillViewFor(skills.Listed{Name: name}, false, stopFor(stops, name), usage[name], now))
		}
	}
	slices.SortFunc(views, func(a, b skillView) int { return strings.Compare(a.Name, b.Name) })
	writeJSON(w, map[string]any{"enabled": true, "repository": repo, "commit": list.Commit, "viewer": viewer, "skills": views})
}

// skillDetail: GET /api/skills/{owner}/{name}/{skill}
func (s *Server) skillDetail(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() {
		writeLessonError(w, http.StatusNotFound, "skills_disabled", "Skills need the factory; ask an operator to set the broker's factoryURL.")
		return
	}
	repo, name := r.PathValue("owner")+"/"+r.PathValue("name"), r.PathValue("skill")
	if !skills.ValidName(name) {
		writeLessonError(w, http.StatusBadRequest, "bad_skill", "Specify a skill by its directory name.")
		return
	}
	viewer, ok := s.skillStanding(w, r, p, repo)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	one, err := s.SkillCatalogue.Skill(ctx, p.AccessToken, repo, name)
	onBranch := err == nil
	if err != nil && !notOnFactory(err) {
		s.log().Warn("skill read failed", "repository", repo, "skill", name, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skill could not be read from GitHub right now; retry in a moment.")
		return
	}
	stops, usage, ok := s.skillBookkeeping(ctx, w, repo)
	if !ok {
		return
	}
	stop := stopFor(stops, name)
	if !onBranch && stop == nil {
		writeLessonError(w, http.StatusNotFound, "no_skill", fmt.Sprintf("%s has no run skill named %s on its default branch; open one from the Skills list.", repo, name))
		return
	}
	if !onBranch {
		one = skills.ListedSkill{Skill: skills.Listed{Name: name}}
	}
	runs, err := s.Skills.SkillLoadRuns(ctx, repo, name, maxSkillLoadRuns)
	if err != nil {
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skill's runs could not be read right now; retry in a moment.")
		return
	}
	hist, err := s.Skills.SkillStopHistory(ctx, repo, name)
	if err != nil {
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skill's stop history could not be read right now; retry in a moment.")
		return
	}
	type runView struct {
		RunID  string    `json:"runID"`
		RoomID string    `json:"roomID"`
		Role   string    `json:"role"`
		Commit string    `json:"commit"`
		At     time.Time `json:"at"`
	}
	type histView struct {
		Action string    `json:"action"`
		Actor  string    `json:"actor"`
		Reason string    `json:"reason"`
		At     time.Time `json:"at"`
	}
	rv := make([]runView, 0, len(runs))
	for _, x := range runs {
		rv = append(rv, runView{x.RunID, x.RoomID, x.Role, x.Commit, x.At})
	}
	hv := make([]histView, 0, len(hist))
	for _, x := range hist {
		hv = append(hv, histView{x.Action, x.Actor, x.Reason, x.At})
	}
	base := "https://github.com/" + repo
	links := map[string]string{"history": base + "/commits/HEAD/.agents/skills/" + name}
	if onBranch {
		links["file"] = base + "/blob/" + one.Commit + "/.agents/skills/" + name + "/SKILL.md"
	}
	writeJSON(w, map[string]any{
		"enabled": true, "repository": repo, "commit": one.Commit, "viewer": viewer,
		"skill": skillViewFor(one.Skill, onBranch, stop, usage[name], s.now()), "text": one.Text,
		"runs": rv, "history": hv, "links": links,
	})
}

// actOnSkill: POST /api/skills/{owner}/{name}/{skill}/actions {"action":"stop"|"resume","reason":"…"}
func (s *Server) actOnSkill(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() {
		writeLessonError(w, http.StatusNotFound, "skills_disabled", "Skills need the factory; ask an operator to set the broker's factoryURL.")
		return
	}
	repo, name := r.PathValue("owner")+"/"+r.PathValue("name"), r.PathValue("skill")
	if len(repo) > 140 || !repositoryRE.MatchString(repo) || !skills.ValidName(name) {
		writeLessonError(w, http.StatusBadRequest, "bad_skill", "Specify a valid repository and skill name.")
		return
	}
	var in struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if !decodeLessonJSON(w, r, &in) {
		return
	}
	if in.Action != "stop" && in.Action != "resume" {
		writeLessonError(w, http.StatusBadRequest, "bad_action", "Choose stop or resume as the skill action.")
		return
	}
	if in.Action == "stop" && strings.TrimSpace(in.Reason) == "" {
		writeLessonError(w, http.StatusBadRequest, "reason_required", "Give a reason for stopping the skill; it is shown to everyone who sees it stopped.")
		return
	}
	if len(in.Reason) > 500 {
		writeLessonError(w, http.StatusBadRequest, "reason_too_long", "Keep the reason under 500 bytes.")
		return
	}
	_, write, login, err := s.repoStanding(r.Context(), p, repo)
	switch {
	case err != nil:
		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return
	case !write:
		writeLessonError(w, http.StatusForbidden, "not_permitted", fmt.Sprintf("You need write access to %s to %s a skill.", repo, in.Action))
		return
	}
	actor := login
	if actor == "" {
		actor = p.ID
	}
	reason := in.Reason
	if red := s.lessonRedactor(); red != nil {
		reason, _ = red.String(reason) // a reason is free text: redact it before it is stored and shown
	}
	st, err := s.Skills.ActOnSkill(r.Context(), store.SkillStopAction{Repository: repo, Name: name, Action: in.Action, Actor: actor, Reason: reason})
	switch {
	case errors.Is(err, store.ErrSkillBadTransition):
		state := map[string]string{"stop": "already stopped", "resume": "not stopped"}[in.Action]
		writeLessonError(w, http.StatusConflict, "bad_transition", fmt.Sprintf("The skill %s is %s; reload the page to see its state.", name, state))
		return
	case errors.Is(err, store.ErrSkillReasonRequired):
		writeLessonError(w, http.StatusBadRequest, "reason_required", "Give a reason for stopping the skill; it is shown to everyone who sees it stopped.")
		return
	case err != nil:
		s.log().Warn("skill action failed", "repository", repo, "skill", name, "action", in.Action, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skill action could not be saved right now; retry in a moment.")
		return
	}
	if s.Metrics != nil {
		s.Metrics.SkillStopAction(r.Context(), in.Action)
	}
	writeJSON(w, map[string]any{"skill": map[string]any{
		"name": st.Name, "state": st.State, "by": st.By, "reason": st.Reason, "updatedAt": st.UpdatedAt,
	}})
}

// roomSkills: GET /api/rooms/{id}/skills
func (s *Server) roomSkills(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.lessonRateLimit(w, r, p) {
		return
	}
	if !s.skillsEnabled() {
		writeJSON(w, map[string]any{"enabled": false})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	room, _, _, err := s.readRoom(ctx, r.PathValue("id"), p)
	if err != nil {
		if errors.Is(err, errNoSuchRoom) {
			writeLessonError(w, http.StatusNotFound, "no_room", "Open a room you can read to see its skills.")
			return
		}
		writeLessonError(w, http.StatusServiceUnavailable, "room_unavailable", "The room could not be read right now; retry in a moment.")
		return
	}
	runs, err := s.Skills.RoomSkills(ctx, r.PathValue("id"))
	if err != nil {
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The room's skills could not be read right now; retry in a moment.")
		return
	}
	viewer, stopped := skillViewer{}, []string{}
	if repo := room.Spec.Repository; repo != "" {
		if _, write, _, err := s.repoStanding(ctx, p, repo); err == nil {
			viewer = skillViewer{CanStop: write, CanResume: write}
		}
		stops, err := s.Skills.StoppedSkills(ctx, repo)
		if err != nil {
			writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The room's skills could not be read right now; retry in a moment.")
			return
		}
		for n := range stops {
			stopped = append(stopped, n)
		}
		slices.Sort(stopped)
	}
	type runView struct {
		RunID            string            `json:"runID"`
		Role             string            `json:"role"`
		Commit           string            `json:"commit"`
		Outcome          string            `json:"outcome"`
		Offered          []string          `json:"offered"`
		Refused          map[string]string `json:"refused"`
		Loaded           []string          `json:"loaded"`
		StoppedAfterLoad []string          `json:"stoppedAfterLoad"`
		At               time.Time         `json:"at"`
	}
	out := make([]runView, 0, len(runs))
	for _, x := range runs {
		out = append(out, runView{x.RunID, x.Role, x.Commit, x.Outcome, x.Offered, x.Refused, x.Loaded, x.StoppedAfterLoad, x.At})
	}
	writeJSON(w, map[string]any{"enabled": true, "repository": room.Spec.Repository, "viewer": viewer, "stopped": stopped, "runs": out})
}
```

Every message ends with what to do; `TestSkillErrorsAreSentences` holds them to the lessons' rule (`TestErrorsAreSentences` builds a server without skills, so the skill routes get their own test).

In `internal/humanapi/server.go`, add the two fields after `LessonRedactor` with doc comments:

```go
	// Skills is the run skills' stop and bookkeeping (run skills plan 2); nil turns the Skills tab off.
	Skills SkillStore
	// SkillCatalogue reads the default branch's run skills through the factory with the caller's
	// token; nil (no factoryURL) turns the Skills tab off.
	SkillCatalogue SkillCatalogue
```

and the routes after `mux.HandleFunc("GET /api/rooms/{id}/lessons", s.roomLessons)`:

```go
	mux.HandleFunc("GET /api/skills", s.listSkills)
	mux.HandleFunc("GET /api/skills/{owner}/{name}/{skill}", s.skillDetail)
	mux.HandleFunc("POST /api/skills/{owner}/{name}/{skill}/actions", s.actOnSkill)
	mux.HandleFunc("GET /api/rooms/{id}/skills", s.roomSkills)
```

- [ ] **Step 5: Wire it in the broker**

In `internal/app/broker.go`, after the lessons' block (`if cfg.Learning.Enabled { … }`):

```go
	humans.Skills = st // run skill stops and bookkeeping (run skills plan 2)
	if cfg.FactoryURL != "" { // the default branch's skills, read with each human's own token
		humans.SkillCatalogue = runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}
	}
```

Plan 1's run tools need no token or factory call: the tab is on wherever the broker reaches the factory, which is wherever runs get skills.

- [ ] **Step 6: Run the tests**

Run: `go test -race -count=1 ./internal/humanapi ./internal/metrics ./internal/app`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add internal/humanapi internal/metrics internal/app/broker.go
git commit -m "feat(humanapi): list, show, stop and resume run skills"
```

---

### Task 7: The Skills tab on `/learning`

**Files:**
- Create: `web/src/skills-api.ts`, `web/src/skills.ts`
- Modify: `web/src/lessons.ts`
- Test: `web/test/skills.test.ts`, `web/test/lessons.test.ts`

**Interfaces:**
- Consumes: Task 6's JSON; `api`, `SignInRequired` from `./api`; `el` from `./controls`; `LessonError` from `./lessons-api`; in `lessons.ts`, `mountLessonsPage(app, get, search, theme?)`, its `params`, `currentRepo`, `controls`, `notice`, `content`, `main`, `setNotice`, `populateRepos`, `renderLessonsSkeleton`, `load`, `repoSelect`, `manualForm`, `stateSelect`, and `fetchLessonRepositories` (`/api/handoffs/repositories`).
- Produces:

```ts
// skills-api.ts
export interface SkillView { name: string; description: string; roles: string[]; state: "offered" | "refused" | "stopped";
  refusal?: string; overLimit?: string[]; stoppedBy?: string; stoppedAt?: string; stopReason?: string;
  source?: Record<string, string>; onDefaultBranch: boolean; skillMDSize: number; fileCount: number;
  files: { path: string; size: number }[]; offered: number; loaded: number; lastLoad: string | null; neverLoaded: boolean; }
export interface SkillViewer { canStop: boolean; canResume: boolean }
export interface SkillsResponse { enabled: boolean; repository?: string; commit?: string; viewer?: SkillViewer; skills?: SkillView[] }
export interface SkillDetailResponse { enabled: boolean; repository: string; commit: string; viewer: SkillViewer; skill: SkillView;
  text: string; runs: { runID: string; roomID: string; role: string; commit: string; at: string }[];
  history: { action: string; actor: string; reason: string; at: string }[]; links: { file?: string; history: string } }
export interface RoomSkillRun { runID: string; role: string; commit: string; outcome: string; offered: string[];
  refused: Record<string, string>; loaded: string[]; stoppedAfterLoad: string[]; at: string }
export interface RoomSkillsResponse { enabled: boolean; repository?: string; viewer?: SkillViewer; stopped?: string[]; runs?: RoomSkillRun[] }
export function fetchSkills(repo: string, get?: typeof fetch): Promise<SkillsResponse>
export function fetchSkill(repo: string, name: string, get?: typeof fetch): Promise<SkillDetailResponse>
export function actOnSkill(repo: string, name: string, action: "stop" | "resume", reason: string, get?: typeof fetch): Promise<void>
export function fetchRoomSkills(roomID: string, get?: typeof fetch): Promise<RoomSkillsResponse>
// skills.ts
export type Notify = (msg: string, tone?: "ok" | "bad" | "") => void;
export function stopSkillForm(repo: string, name: string, get: typeof fetch, setNotice: Notify, done: () => void): HTMLFormElement
export async function renderSkillsTab(host: HTMLElement, repo: string, get: typeof fetch, setNotice: Notify, skill?: string): Promise<void>
```

`stopSkillForm` is the one stop gesture: the tab and the room's panel (Task 8) both use it.

Tab model: `/learning?repo=o/n` shows Lessons (unchanged); `/learning?repo=o/n&tab=skills` shows the Skills list; `&tab=skills&skill=<name>` shows one skill's detail. The tab strip is two links; switching keeps `repo`.

- [ ] **Step 1: Write the failing tests**

`web/test/skills.test.ts`:

```ts
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { mountLessonsPage } from "../src/lessons";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const skill = (over: Record<string, unknown> = {}) => ({
  name: "chart-check", description: "Check charts before handoff.", roles: ["implementer"], state: "offered",
  onDefaultBranch: true, skillMDSize: 1200, fileCount: 2, files: [{ path: "scripts/run.sh", size: 40 }],
  offered: 12, loaded: 7, lastLoad: "2026-12-20T10:00:00Z", neverLoaded: false, ...over,
});

function fetcher(list: unknown, onPost?: (url: string, body: string) => Response) {
  return vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === "POST" && onPost) return onPost(url, String(init.body));
    if (url.startsWith("/api/skills?")) return jsonResp(list);
    if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
    return jsonResp({}, 404);
  });
}

describe("Skills tab", () => {
  it("shows the tab strip with Skills selected and lists each skill's offered, loaded and last load", async () => {
    const get = fetcher({ enabled: true, repository: "Smana/maku", commit: "0123456", viewer: { canStop: false, canResume: false },
      skills: [skill(), skill({ name: "idle", offered: 25, loaded: 0, lastLoad: null, neverLoaded: true })] });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");

    expect(app.querySelector('a[aria-current="page"]')?.textContent).toBe("Skills");
    const rows = app.querySelectorAll(".skill-row");
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain("Offered 12");
    expect(rows[0].textContent).toContain("Loaded 7");
    expect(rows[1].querySelector(".skill-flag")?.textContent).toBe("Never loaded");
    expect(app.querySelector(".lessons-content")?.textContent).not.toMatch(/success|cost|verdict/i);
    expect(app.querySelector('button[data-act="stop-skill"]')).toBeNull();
  });

  it("shows each refusal's rule, a stopped skill's who, when and why, and a stopped skill gone from the branch", async () => {
    const get = fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, skills: [
      skill({ name: "big", state: "refused", refusal: "skill_md_too_large" }),
      skill({ name: "leaky", state: "refused", refusal: "secret_found" }),
      skill({ name: "chart-check", state: "stopped", stoppedBy: "bob", stoppedAt: "2026-12-21T09:00:00Z", stopReason: "<b>wrong</b> target" }),
      skill({ name: "gone", state: "stopped", stoppedBy: "bob", stopReason: "removed", onDefaultBranch: false, skillMDSize: 0, fileCount: 0, files: [] }),
    ] });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");

    expect(app.textContent).toContain("Not offered: SKILL.md is over 32 KiB");
    expect(app.textContent).toContain("Not offered: its SKILL.md or description looks like it holds a secret");
    expect(app.textContent).toContain("Stopped by bob");
    expect(app.querySelector("b")).toBeNull(); // the reason is text, not HTML
    expect(app.textContent).toContain("<b>wrong</b> target");
    expect(app.textContent).toContain("No longer on the default branch");
    expect(app.querySelectorAll('button[data-act="resume-skill"]')).toHaveLength(2);
  });

  it("asks for a reason, posts the stop and reloads", async () => {
    let posted = "";
    const get = fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, skills: [skill()] },
      (_url, body) => { posted = body; return jsonResp({ skill: { name: "chart-check", state: "stopped" } }); });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");

    (app.querySelector('button[data-act="stop-skill"]') as HTMLButtonElement).click();
    const form = app.querySelector('form[data-act="stop-skill-reason"]') as HTMLFormElement;
    expect(form).not.toBeNull();
    (form.querySelector("textarea") as HTMLTextAreaElement).value = "Runs the wrong target.";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(posted).toContain('"action":"stop"'));
    expect(posted).toContain("Runs the wrong target.");
    await vi.waitFor(() => expect(get.mock.calls.filter(([u]) => String(u).startsWith("/api/skills?")).length).toBe(2));
  });

  it("shows Skills need the factory when disabled", async () => {
    const get = fetcher({ enabled: false });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    expect(app.textContent).toContain("Skills need the factory");
  });

  it("opens a skill's detail with its text as text, its runs as room links, and GitHub links", async () => {
    const get = vi.fn(async (url: string) => {
      if (url.startsWith("/api/skills/Smana/maku/chart-check")) {
        return jsonResp({ enabled: true, repository: "Smana/maku", commit: "0123456", viewer: { canStop: true, canResume: true },
          skill: skill(), text: "---\nname: chart-check\n---\n<script>x</script>Run it.",
          runs: [{ runID: "aaaaaaaa", roomID: "bbbbbbbb", role: "implementer", commit: "0123456", at: "2026-12-20T10:00:00Z" }],
          history: [], links: { file: "https://github.com/Smana/maku/blob/0123456/.agents/skills/chart-check/SKILL.md", history: "https://github.com/Smana/maku/commits/HEAD/.agents/skills/chart-check" } });
      }
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills&skill=chart-check");

    expect(app.querySelector("pre.skill-text")?.textContent).toContain("<script>x</script>Run it.");
    expect(app.querySelector("script")).toBeNull();
    expect(app.querySelector('a[href="/r/bbbbbbbb"]')).not.toBeNull();
    expect(app.querySelector('a[data-act="edit-on-github"]')?.getAttribute("href")).toContain("/blob/0123456/");
    expect(app.querySelector("textarea.skill-editor")).toBeNull(); // no in-browser editing (D17)
  });
});
```

Add to `web/test/lessons.test.ts` (it already defines `jsonResp`):

```ts
it("shows the tab strip with Lessons selected by default", async () => {
  const get = vi.fn(async (url: string) =>
    url.startsWith("/api/lessons")
      ? jsonResp({ enabled: true, repository: "smana/maku", viewer: { canTeach: false, canStop: false, canResume: false }, lessons: [] })
      : jsonResp({ repositories: ["Smana/maku"] }),
  );
  const app = document.createElement("div");
  await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");
  expect(app.querySelector('a[aria-current="page"]')?.textContent).toBe("Lessons");
  expect(app.querySelector('a[href="/learning?repo=Smana%2Fmaku&tab=skills"]')).not.toBeNull();
});
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd web && npx vitest run test/skills.test.ts test/lessons.test.ts`
Expected: FAIL: no tab strip.

- [ ] **Step 3: Write `skills-api.ts`**

```ts
// SPDX-License-Identifier: Apache-2.0

// Client types and fetch helpers for the broker's run-skill routes (/api/skills…, /api/rooms/{id}/skills).

import { api } from "./api";
import { LessonError } from "./lessons-api";

export interface SkillView {
  name: string; description: string; roles: string[]; state: "offered" | "refused" | "stopped";
  refusal?: string; overLimit?: string[]; stoppedBy?: string; stoppedAt?: string; stopReason?: string;
  source?: Record<string, string>; onDefaultBranch: boolean; skillMDSize: number; fileCount: number;
  files: { path: string; size: number }[]; offered: number; loaded: number; lastLoad: string | null; neverLoaded: boolean;
}
export interface SkillViewer { canStop: boolean; canResume: boolean }
export interface SkillsResponse { enabled: boolean; repository?: string; commit?: string; viewer?: SkillViewer; skills?: SkillView[] }
export interface SkillDetailResponse {
  enabled: boolean; repository: string; commit: string; viewer: SkillViewer; skill: SkillView; text: string;
  runs: { runID: string; roomID: string; role: string; commit: string; at: string }[];
  history: { action: string; actor: string; reason: string; at: string }[];
  links: { file?: string; history: string };
}
export interface RoomSkillRun {
  runID: string; role: string; commit: string; outcome: string; offered: string[];
  refused: Record<string, string>; loaded: string[]; stoppedAfterLoad: string[]; at: string;
}
export interface RoomSkillsResponse { enabled: boolean; repository?: string; viewer?: SkillViewer; stopped?: string[]; runs?: RoomSkillRun[] }

async function readError(r: Response): Promise<LessonError> {
  try {
    const b = (await r.json()) as { code?: unknown; message?: unknown };
    return new LessonError(typeof b.code === "string" ? b.code : `http_${r.status}`, r.status,
      typeof b.message === "string" && b.message ? b.message : `The request failed (${r.status}).`);
  } catch {
    return new LessonError(`http_${r.status}`, r.status, `The request failed (${r.status}).`);
  }
}

function skillPath(repo: string, name: string): string {
  const [owner, n] = repo.split("/");
  return `/api/skills/${encodeURIComponent(owner ?? "")}/${encodeURIComponent(n ?? "")}/${encodeURIComponent(name)}`;
}

export async function fetchSkills(repo: string, get: typeof fetch = fetch): Promise<SkillsResponse> {
  const r = await api(`/api/skills?${new URLSearchParams({ repo })}`, {}, get);
  if (!r.ok) throw await readError(r);
  return (await r.json()) as SkillsResponse;
}

export async function fetchSkill(repo: string, name: string, get: typeof fetch = fetch): Promise<SkillDetailResponse> {
  const r = await api(skillPath(repo, name), {}, get);
  if (!r.ok) throw await readError(r);
  return (await r.json()) as SkillDetailResponse;
}

export async function actOnSkill(repo: string, name: string, action: "stop" | "resume", reason: string, get: typeof fetch = fetch): Promise<void> {
  const r = await api(`${skillPath(repo, name)}/actions`, {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action, reason }),
  }, get);
  if (!r.ok) throw await readError(r);
}

export async function fetchRoomSkills(roomID: string, get: typeof fetch = fetch): Promise<RoomSkillsResponse> {
  const r = await api(`/api/rooms/${encodeURIComponent(roomID)}/skills`, {}, get);
  if (!r.ok) throw await readError(r);
  return (await r.json()) as RoomSkillsResponse;
}
```

`LessonError`'s constructor takes `(code, status, message)`.

- [ ] **Step 4: Write `skills.ts`**

```ts
// SPDX-License-Identifier: Apache-2.0

// The Skills tab of /learning: the default branch's run skills with what runs were offered and
// loaded, a skill's detail, and the maintainer's stop. It shows no outcome, cost or verdict
// (spec D13), and no editor (D17). Every untrusted string enters the DOM as text.

import { SignInRequired } from "./api";
import { el } from "./controls";
import { actOnSkill, fetchSkill, fetchSkills, type SkillView, type SkillViewer } from "./skills-api";

export type Notify = (msg: string, tone?: "ok" | "bad" | "") => void;

// One sentence per refusal code in skills.Refusals.
const REFUSALS: Record<string, string> = {
  skill_md_too_large: "SKILL.md is over 32 KiB",
  too_many_files: "it has more than 64 files",
  file_too_large: "a file is over 256 KiB",
  skill_too_large: "the skill is over 1 MiB",
  not_text: "a file is not UTF-8 text",
  invisible_characters: "a file holds control or invisible characters",
  not_a_file: "it holds a symlink or a submodule",
  refused_type: "it holds a binary, bytecode or archive file",
  bad_frontmatter: "its frontmatter is invalid",
  bad_roles: "maku-roles names a role runs cannot have",
  over_limit: "its roles already have 20 skills",
  secret_found: "its SKILL.md or description looks like it holds a secret",
  stopped: "a maintainer stopped it",
};

const fmtTime = (iso: string) => new Date(iso).toLocaleString();
const errText = (err: unknown) => (err instanceof Error ? err.message : String(err));

function stateLine(s: SkillView): HTMLElement {
  if (s.state === "refused") return el("p", { className: "skill-state", textContent: `Not offered: ${REFUSALS[s.refusal ?? ""] ?? s.refusal ?? "refused"}.` });
  if (s.state === "stopped") {
    const gone = s.onDefaultBranch ? "" : " No longer on the default branch.";
    return el("p", { className: "skill-state", textContent: `Stopped by ${s.stoppedBy ?? "a maintainer"}${s.stoppedAt ? ` on ${fmtTime(s.stoppedAt)}` : ""}: ${s.stopReason ?? ""}${gone}` });
  }
  const over = s.overLimit?.length ? ` Not offered to ${s.overLimit.join(", ")}: over the 20-skill limit.` : "";
  return el("p", { className: "skill-state", textContent: `Offered to ${s.roles.join(", ")}.${over}` });
}

function counts(s: SkillView): HTMLElement {
  const size = s.onDefaultBranch && s.skillMDSize > 0 ? ` · ${s.skillMDSize} bytes, ${s.fileCount} files` : "";
  return el("p", { className: "skill-counts", textContent:
    `Offered ${s.offered} · Loaded ${s.loaded} · Last load ${s.lastLoad ? fmtTime(s.lastLoad) : "never"}${size}` });
}

// stopSkillForm asks for the reason a stop needs and posts it; done runs after a saved stop.
export function stopSkillForm(repo: string, name: string, get: typeof fetch, setNotice: Notify, done: () => void): HTMLFormElement {
  const form = el("form", { className: "skill-stop-form" });
  form.dataset.act = "stop-skill-reason";
  const reason = el("textarea", { name: "reason", rows: 2, maxLength: 500, required: true,
    placeholder: `Why stop ${name}? Shown to everyone who sees it stopped.` });
  reason.setAttribute("aria-label", `Reason for stopping ${name}`);
  const go = el("button", { type: "submit", className: "primary", textContent: "Stop now" });
  form.append(reason, go);
  form.onsubmit = (ev) => {
    ev.preventDefault();
    if (!reason.value.trim()) { setNotice("Give a reason for stopping the skill.", "bad"); return; }
    go.disabled = true;
    actOnSkill(repo, name, "stop", reason.value.trim(), get)
      .then(() => { setNotice(`${name} stopped: no run can load it from now.`, "ok"); done(); })
      .catch((err: unknown) => { go.disabled = false; if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad"); });
  };
  queueMicrotask(() => reason.focus());
  return form;
}

function stopControls(repo: string, s: SkillView, viewer: SkillViewer, get: typeof fetch, setNotice: Notify, reload: () => void): HTMLElement | null {
  const box = el("div", { className: "skill-actions" });
  if (s.state === "stopped" && viewer.canResume) {
    const b = el("button", { type: "button", textContent: "Resume" });
    b.dataset.act = "resume-skill";
    b.onclick = () => {
      b.disabled = true;
      actOnSkill(repo, s.name, "resume", "", get)
        .then(() => { setNotice(`${s.name} resumed: runs list it again from now.`, "ok"); reload(); })
        .catch((err: unknown) => { b.disabled = false; if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad"); });
    };
    box.append(b);
  } else if (s.state !== "stopped" && viewer.canStop) {
    const b = el("button", { type: "button", textContent: "Stop" });
    b.dataset.act = "stop-skill";
    b.onclick = () => box.replaceChildren(stopSkillForm(repo, s.name, get, setNotice, reload));
    box.append(b);
  }
  return box.childElementCount > 0 ? box : null;
}

function skillLink(repo: string, name: string): string {
  return `/learning?${new URLSearchParams({ repo, tab: "skills", skill: name })}`;
}

export async function renderSkillsTab(host: HTMLElement, repo: string, get: typeof fetch, setNotice: Notify, skill?: string): Promise<void> {
  const reload = () => void renderSkillsTab(host, repo, get, setNotice, skill);
  try {
    if (skill) {
      const d = await fetchSkill(repo, skill, get);
      const back = el("a", { href: `/learning?${new URLSearchParams({ repo, tab: "skills" })}`, textContent: "All skills" });
      const nodes: Node[] = [back, el("h2", { textContent: d.skill.name }), el("p", { textContent: d.skill.description }), stateLine(d.skill), counts(d.skill)];
      const ctl = stopControls(repo, d.skill, d.viewer, get, setNotice, reload);
      if (ctl) nodes.push(ctl);
      const links = el("p", {});
      if (d.links.file) {
        const edit = el("a", { href: d.links.file, textContent: "Edit on GitHub", rel: "noopener noreferrer", target: "_blank" });
        edit.dataset.act = "edit-on-github";
        links.append(edit, " · ");
      }
      links.append(el("a", { href: d.links.history, textContent: "History on GitHub", rel: "noopener noreferrer", target: "_blank" }));
      nodes.push(links);
      if (d.text) nodes.push(el("pre", { className: "skill-text", textContent: d.text }));
      const files = el("ul", { className: "skill-files" });
      for (const f of d.skill.files) files.append(el("li", { textContent: `${f.path} (${f.size} bytes)` }));
      if (d.skill.files.length) nodes.push(el("h3", { textContent: "Files" }), files);
      const runs = el("ul", { className: "skill-runs" });
      for (const r of d.runs) {
        const li = el("li", {});
        li.append(el("a", { href: `/r/${r.roomID}`, textContent: `Run ${r.runID}` }), ` · ${r.role} · ${fmtTime(r.at)}`);
        runs.append(li);
      }
      if (d.runs.length === 0) runs.append(el("li", { textContent: "No run has loaded it yet." }));
      nodes.push(el("h3", { textContent: "Runs that loaded it" }), runs);
      if (d.history.length) {
        const history = el("ul", { className: "skill-history" });
        for (const h of d.history) history.append(el("li", { textContent: `${h.action} by ${h.actor} on ${fmtTime(h.at)}${h.reason ? `: ${h.reason}` : ""}` }));
        nodes.push(el("h3", { textContent: "Stops and resumes" }), history);
      }
      host.replaceChildren(...nodes);
      return;
    }
    const data = await fetchSkills(repo, get);
    if (!data.enabled) {
      const card = el("section", { className: "lessons-off" });
      card.append(el("h2", { textContent: "Skills need the factory" }),
        el("p", { textContent: "Run skills are read from the repository's default branch through maku-factory. Ask an operator to set the broker's factoryURL." }));
      host.replaceChildren(card);
      return;
    }
    const list = data.skills ?? [];
    if (list.length === 0) {
      const empty = el("section", { className: "lessons-empty" });
      empty.append(el("h2", { textContent: "No run skills yet" }),
        el("p", { textContent: `Add a directory under .agents/skills/ on ${repo}'s default branch whose SKILL.md metadata has maku-roles, for example: maku-roles: "implementer tester".` }));
      host.replaceChildren(empty);
      return;
    }
    const viewer = data.viewer ?? { canStop: false, canResume: false };
    const rows = el("div", { className: "skills-list" });
    for (const s of list) {
      const row = el("section", { className: "skill-row" });
      const title = el("h3", {});
      title.append(el("a", { href: skillLink(repo, s.name), textContent: s.name }));
      row.append(title);
      if (s.description) row.append(el("p", { textContent: s.description }));
      row.append(stateLine(s), counts(s));
      if (s.neverLoaded) row.append(el("span", { className: "skill-flag", textContent: "Never loaded" }));
      if (s.source?.["github-repo"]) row.append(el("p", { className: "skill-source", textContent: `Imported from ${s.source["github-repo"]} at ${(s.source["github-tree-sha"] ?? "").slice(0, 7)}` }));
      const ctl = stopControls(repo, s, viewer, get, setNotice, reload);
      if (ctl) row.append(ctl);
      rows.append(row);
    }
    host.replaceChildren(rows);
  } catch (err) {
    host.replaceChildren();
    if (!(err instanceof SignInRequired)) setNotice(errText(err), "bad");
  }
}
```

`el` assigns properties (`Object.assign`), so `rel`, `target`, `rows`, `maxLength`, `required` and `placeholder` are set as `HTMLAnchorElement`/`HTMLTextAreaElement` properties.

- [ ] **Step 5: Add the tab strip to `lessons.ts`**

Import `renderSkillsTab` from `./skills`. In `mountLessonsPage`, after `let currentState = …`:

```ts
  const currentTab: "lessons" | "skills" = params.get("tab") === "skills" ? "skills" : "lessons";
  let currentSkill = (params.get("skill") ?? "").trim();
  const tabs = el("nav", { className: "lessons-tabs" });
  tabs.setAttribute("aria-label", "Learning");
  const tabLink = (id: "lessons" | "skills", label: string) => {
    const q = new URLSearchParams();
    if (currentRepo) q.set("repo", currentRepo);
    if (id === "skills") q.set("tab", "skills");
    const a = el("a", { href: `/learning?${q}`, textContent: label });
    if (id === currentTab) a.setAttribute("aria-current", "page");
    return a;
  };
  const renderTabs = () => tabs.replaceChildren(tabLink("lessons", "Lessons"), tabLink("skills", "Skills"));
```

Change `main.append(controls, notice, content);` to `main.append(tabs, controls, notice, content);`. Replace `controls.append(labelled("Repository", repoSelect), labelled("State", stateSelect), manualForm);` with the state filter hidden on the Skills tab (`app.css` already has `[hidden] { display: none !important; }`):

```ts
  const stateField = labelled("State", stateSelect);
  stateField.hidden = currentTab === "skills";
  controls.append(labelled("Repository", repoSelect), stateField, manualForm);
```

At the top of `load`, before `const seq = ++loadSeq;`:

```ts
    if (currentTab === "skills") {
      ++loadSeq;
      content.replaceChildren(renderLessonsSkeleton(3));
      if (!preserveNotice) setNotice("");
      await renderSkillsTab(content, currentRepo, get, setNotice, currentSkill || undefined);
      return;
    }
```

In `repoSelect.onchange` and `manualForm.onsubmit`, before `void load();`, add `currentSkill = ""; renderTabs();` (a different repository has different skills). Before the initial block `content.replaceChildren(renderLessonsSkeleton(3)); if (currentRepo) { … }`, add:

```ts
  renderTabs();
  if (currentTab === "skills") {
    populateRepos(await fetchLessonRepositories(get));
    if (currentRepo) await load();
    return;
  }
```

- [ ] **Step 6: Run the tests**

Run: `cd web && npx tsc --noEmit && npx vitest run`
Expected: PASS, every existing test included.

- [ ] **Step 7: Commit**

```bash
git add web/src/skills-api.ts web/src/skills.ts web/src/lessons.ts web/test/skills.test.ts web/test/lessons.test.ts
git commit -m "feat(web): add the Skills tab to the learning page"
```

---

### Task 8: The room's skills panel, and the bundle

The panel complements D31's timeline lines (spec, [Room](../specs/2026-12-04-skills-for-task-runs-design.md#room)): the lines are the events as they happened; the panel is each run's state now, the later-stopped flag and the Stop gesture.

**Files:**
- Create: `web/src/room-skills.ts`
- Modify: `web/src/room.ts`
- Test: `web/test/room-skills.test.ts`
- Modify: `internal/humanapi/ui/dist/` (rebuilt)

**Interfaces:**
- Consumes: Task 7's `fetchRoomSkills`, `RoomSkillsResponse` (with `stopped`), `stopSkillForm`.
- Produces: `export function mountRoomSkills(host: HTMLElement, roomID: string, get?: typeof fetch): { refresh(): Promise<void> }`.

- [ ] **Step 1: Write the failing test**

```ts
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { mountRoomSkills } from "../src/room-skills";

const resp = (b: unknown) => new Response(JSON.stringify(b), { status: 200, headers: { "Content-Type": "application/json" } });

const room = {
  enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, stopped: ["chart-check"],
  runs: [
    { runID: "aaaaaaaa", role: "implementer", commit: "0123456789", outcome: "pinned", offered: ["chart-check", "release"],
      refused: { big: "skill_md_too_large" }, loaded: ["chart-check"], stoppedAfterLoad: ["chart-check"], at: "2026-12-20T10:00:00Z" },
    { runID: "cccccccc", role: "tester", commit: "0123456789", outcome: "pinned", offered: ["release"],
      refused: {}, loaded: [], stoppedAfterLoad: [], at: "2026-12-20T11:00:00Z" },
  ],
};

describe("mountRoomSkills", () => {
  it("lists each run's offered and loaded skills, refusals, and the later-stopped flag", async () => {
    const get = vi.fn(async () => resp(room));
    const host = document.createElement("div");
    await mountRoomSkills(host, "bbbbbbbb", get as unknown as typeof fetch).refresh();

    expect(host.textContent).toContain("Run aaaaaaaa · implementer · commit 0123456");
    expect(host.textContent).toContain("Loaded: chart-check");
    expect(host.textContent).toContain("Offered, not loaded: release");
    expect(host.textContent).toContain("Not offered: big");
    expect(host.textContent).toContain("loaded a skill that was later stopped");
    // One Stop per distinct skill not already stopped: "release" once, across both runs; none for chart-check.
    const stops = host.querySelectorAll('button[data-act="stop-skill"]');
    expect(stops).toHaveLength(1);
    expect(stops[0].textContent).toBe("Stop release");
  });

  it("stops a skill with a reason through the shared form, then refreshes", async () => {
    let posted = "";
    const get = vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === "POST") { posted = String(init.body); return resp({ skill: { name: "release", state: "stopped" } }); }
      return resp(room);
    });
    const host = document.createElement("div");
    await mountRoomSkills(host, "bbbbbbbb", get as unknown as typeof fetch).refresh();

    (host.querySelector('button[data-act="stop-skill"]') as HTMLButtonElement).click();
    const form = host.querySelector('form[data-act="stop-skill-reason"]') as HTMLFormElement;
    expect(form).not.toBeNull();
    (form.querySelector("textarea") as HTMLTextAreaElement).value = "Wrong target.";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(posted).toContain('"action":"stop"'));
    expect(posted).toContain("Wrong target.");
    await vi.waitFor(() => expect(get.mock.calls.filter(([, init]) => !init || init.method !== "POST").length).toBe(2));
    expect(host.textContent).toContain("release stopped");
  });

  it("renders nothing when disabled or when no run was pinned", async () => {
    for (const body of [{ enabled: false }, { enabled: true, runs: [] }]) {
      const host = document.createElement("div");
      await mountRoomSkills(host, "bbbbbbbb", vi.fn(async () => resp(body)) as unknown as typeof fetch).refresh();
      expect(host.childElementCount).toBe(0);
    }
  });
});
```

- [ ] **Step 2: Run it to see it fail**

Run: `cd web && npx vitest run test/room-skills.test.ts`
Expected: FAIL: module not found.

- [ ] **Step 3: Write `room-skills.ts`**

```ts
// SPDX-License-Identifier: Apache-2.0

// The room page's skills section: per run, the skills it was offered and loaded, the ones refused,
// and a flag when a loaded skill was stopped afterwards. Writers stop a skill here with the tab's
// form, once per skill however many runs were offered it. Every untrusted string enters the DOM as text.

import { el } from "./controls";
import { stopSkillForm } from "./skills";
import { fetchRoomSkills, type RoomSkillsResponse } from "./skills-api";

export function mountRoomSkills(host: HTMLElement, roomID: string, get: typeof fetch = fetch): { refresh(): Promise<void> } {
  let seq = 0;
  // The notice outlives a refresh, so "x stopped" stays readable after the panel redraws.
  const notice = el("p", { className: "room-skills-notice" });
  notice.setAttribute("aria-live", "polite");
  const setNotice = (msg: string) => { notice.textContent = msg; };

  const render = (data: RoomSkillsResponse, refresh: () => Promise<void>) => {
    const runs = data.runs ?? [];
    if (!data.enabled || runs.length === 0) { host.replaceChildren(); return; }
    const box = el("section", { className: "room-skills" });
    box.append(el("h3", { textContent: "Skills" }));
    for (const r of runs) {
      const item = el("div", { className: "room-skills-run" });
      item.append(el("p", { textContent: `Run ${r.runID} · ${r.role} · commit ${r.commit.slice(0, 7)}` }));
      const notLoaded = r.offered.filter((n) => !r.loaded.includes(n));
      if (r.loaded.length) item.append(el("p", { textContent: `Loaded: ${r.loaded.join(", ")}` }));
      if (notLoaded.length) item.append(el("p", { textContent: `Offered, not loaded: ${notLoaded.join(", ")}` }));
      const refused = Object.keys(r.refused ?? {});
      if (refused.length) item.append(el("p", { textContent: `Not offered: ${refused.join(", ")}` }));
      if (r.stoppedAfterLoad.length) {
        item.append(el("p", { className: "room-skills-flag", textContent:
          `This run loaded a skill that was later stopped (${r.stoppedAfterLoad.join(", ")}). It keeps the text it loaded; cancel the run if it must not continue.` }));
      }
      box.append(item);
    }
    const stopped = new Set(data.stopped ?? []);
    const stoppable = [...new Set(runs.flatMap((r) => r.offered))].filter((n) => !stopped.has(n)).sort();
    if (data.viewer?.canStop && data.repository && stoppable.length) {
      const repo = data.repository;
      const actions = el("div", { className: "room-skills-actions" });
      for (const n of stoppable) {
        const b = el("button", { type: "button", textContent: `Stop ${n}` });
        b.dataset.act = "stop-skill";
        b.onclick = () => actions.replaceChildren(stopSkillForm(repo, n, get, setNotice, () => void refresh()));
        actions.append(b);
      }
      box.append(actions);
    }
    box.append(notice);
    host.replaceChildren(box);
  };
  const refresh = async (): Promise<void> => {
    const n = ++seq;
    try {
      const data = await fetchRoomSkills(roomID, get);
      if (n === seq) render(data, refresh);
    } catch {
      if (n === seq) host.replaceChildren(); // the panel is optional: a failure hides it
    }
  };
  return { refresh };
}
```

- [ ] **Step 4: Mount it in the room**

In `web/src/room.ts`, import `mountRoomSkills` from `./room-skills`; next to `const lessonsBlock = document.createElement("div");` add `const skillsBlock = document.createElement("div");`; change `lead.append(blocks, policyBlock, profileBlock, lessonsBlock, summaryError);` to `lead.append(blocks, policyBlock, profileBlock, lessonsBlock, skillsBlock, summaryError);`; after `const roomLessons = mountRoomLessons(…);` add `const roomSkills = mountRoomSkills(skillsBlock, id, o.get);`; and in `loadSummary`, after `void roomLessons.refresh();`, add `void roomSkills.refresh();`. D31's timeline lines in `chat.ts` (`skillLine`) stay as they are.

- [ ] **Step 5: Run the UI checks and rebuild the bundle**

Run: `task ui:test && task ui:check`
Expected: `ui:test` passes; `ui:check` fails once listing changed files in `internal/humanapi/ui/dist/`. Rebuild with the build step `ui:check` names (the `web/` build into `internal/humanapi/ui/dist/`), then rerun `task ui:check`: exit 0.

- [ ] **Step 6: Commit**

```bash
git add web/src/room-skills.ts web/src/room.ts web/test/room-skills.test.ts internal/humanapi/ui/dist
git commit -m "feat(web): show each run's skills in the room, with stop"
```

---

### Task 9: `maku learning skills` and `maku learning skill`

**Files:**
- Create: `internal/maku/skills.go`, `internal/app/maku_skills.go`
- Modify: `internal/app/maku_lessons.go` (dispatch, `learningUsage`), `internal/app/maku.go` (usage)
- Test: `internal/maku/skills_test.go`, `internal/app/maku_skills_test.go`

**Interfaces:**
- Consumes: Task 6's JSON; `Client.header`, `Client.HC`, `Client.URL`, `httpx.ReadBody`, `maxRoomsBody`, `ValidRepository`, `SafeText` (keeps `\n`, drops other control characters), `readLessonError`, `LessonError`, `ExitError` in `internal/maku`; `resolveLessonRepo`, `flags`, `writeRawJSON`, `makuTimeout`, test helpers `lessonApp(t, *fakeLessonBroker)` and `fakeLessonBroker{srv}` in `internal/app`; `skills.ValidName`.
- Produces:

```go
// internal/maku
type SkillList struct {
	Enabled    bool        `json:"enabled"`
	Repository string      `json:"repository"`
	Commit     string      `json:"commit"`
	Skills     []SkillItem `json:"skills"`
	raw        json.RawMessage
}
type SkillItem struct {
	Name, Description, State, Refusal, StoppedBy, StopReason string
	Roles                                                     []string
	Offered, Loaded                                           int
	LastLoad                                                  *time.Time
	NeverLoaded                                               bool
}
func (c Client) ListSkills(ctx context.Context, repo string) (SkillList, error)
func (c Client) GetSkill(ctx context.Context, repo, name string) (json.RawMessage, error)
func (c Client) ActOnSkill(ctx context.Context, repo, name, action, reason string) (json.RawMessage, error)
```

`SkillItem` fields carry `json` tags matching Task 6's `skillView` keys (`name`, `description`, `state`, `refusal`, `stoppedBy`, `stopReason`, `roles`, `offered`, `loaded`, `lastLoad`, `neverLoaded`).

Commands:

```
learning skills [--repo owner/name] [--json]
                                list the repository's run skills: offered, loaded, last load
learning skill <name> [stop --reason R | resume] [--repo owner/name] [--json]
                                show a run skill, or stop or resume it
```

- [ ] **Step 1: Write the failing tests**

`internal/app/maku_skills_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type skillBroker struct {
	srv    *httptest.Server
	mu     sync.Mutex
	paths  []string
	bodies []string
}

func newSkillBroker(t *testing.T) *skillBroker {
	t.Helper()
	b := &skillBroker{}
	b.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		b.mu.Lock()
		b.paths = append(b.paths, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		b.bodies = append(b.bodies, string(raw))
		b.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/skills":
			_, _ = w.Write([]byte(`{"enabled":true,"repository":"o/n","commit":"0123456789","skills":[
				{"name":"chart-check","description":"Check charts.","roles":["implementer"],"state":"offered","offered":12,"loaded":7,"lastLoad":"2026-12-20T10:00:00Z","neverLoaded":false},
				{"name":"idle","description":"Unused.","roles":["tester"],"state":"stopped","stoppedBy":"bob","stopReason":"stale","offered":25,"loaded":0,"lastLoad":null,"neverLoaded":true}]}`))
		case strings.HasSuffix(r.URL.Path, "/actions"):
			_, _ = w.Write([]byte(`{"skill":{"name":"chart-check","state":"stopped","by":"bob","reason":"wrong target"}}`))
		case strings.HasPrefix(r.URL.Path, "/api/skills/"):
			_, _ = w.Write([]byte(`{"enabled":true,"skill":{"name":"chart-check","description":"Check charts.","state":"offered","offered":12,"loaded":7},"text":"Run it.","runs":[],"history":[],"links":{"file":"https://github.com/o/n/blob/0123456/.agents/skills/chart-check/SKILL.md"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func TestLearningSkills(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantPath string
		wantOut  []string
		wantBody string
	}{
		{"list shows offered, loaded, last load, the state and the flag", []string{"learning", "skills", "--repo", "o/n"},
			"GET /api/skills?repo=o%2Fn", []string{"chart-check", "offered 12", "loaded 7", "idle", "stopped by bob: stale", "never loaded"}, ""},
		{"show prints the detail", []string{"learning", "skill", "chart-check", "--repo", "o/n"},
			"GET /api/skills/o/n/chart-check?", []string{"chart-check", "Run it."}, ""},
		{"stop sends the reason", []string{"learning", "skill", "chart-check", "stop", "--reason", "wrong target", "--repo", "o/n"},
			"POST /api/skills/o/n/chart-check/actions?", []string{"chart-check stopped"}, `"reason":"wrong target"`},
		{"resume sends no reason", []string{"learning", "skill", "chart-check", "resume", "--repo", "o/n"},
			"POST /api/skills/o/n/chart-check/actions?", []string{"chart-check"}, `"action":"resume"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newSkillBroker(t)
			m, out, _ := lessonApp(t, &fakeLessonBroker{srv: b.srv})
			if err := m.Run(t.Context(), tc.args); err != nil {
				t.Fatalf("%v: %v", tc.args, err)
			}
			if len(b.paths) != 1 || b.paths[0] != tc.wantPath {
				t.Fatalf("calls = %v, want [%s]", b.paths, tc.wantPath)
			}
			for _, w := range tc.wantOut {
				if !strings.Contains(out.String(), w) {
					t.Fatalf("output missing %q:\n%s", w, out.String())
				}
			}
			if tc.wantBody != "" && !strings.Contains(b.bodies[0], tc.wantBody) {
				t.Fatalf("body = %s, want %s", b.bodies[0], tc.wantBody)
			}
		})
	}
}

func TestLearningSkillStopNeedsReason(t *testing.T) {
	b := newSkillBroker(t)
	m, _, _ := lessonApp(t, &fakeLessonBroker{srv: b.srv})
	err := m.Run(t.Context(), []string{"learning", "skill", "chart-check", "stop", "--repo", "o/n"})
	if err == nil || !strings.Contains(err.Error(), "--reason") || len(b.paths) != 0 {
		t.Fatalf("stop without reason = %v, calls %v; want a usage error naming --reason and no call", err, b.paths)
	}
}
```

`lessonApp` reads only `b.srv` from its `*fakeLessonBroker`, so `&fakeLessonBroker{srv: b.srv}` is enough.

`internal/maku/skills_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSkillClient(t *testing.T) {
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.EscapedPath()+"?"+r.URL.RawQuery+" "+string(raw))
		if strings.Contains(r.URL.Path, "/denied/") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"not_permitted","message":"You need write access to o/denied to stop a skill."}`))
			return
		}
		_, _ = w.Write([]byte(`{"enabled":true,"skills":[{"name":"chart-check","state":"offered","neverLoaded":true}],"skill":{"name":"chart-check","state":"stopped"}}`))
	}))
	defer srv.Close()
	c := Client{URL: srv.URL, HC: srv.Client(), Token: func(context.Context) (string, error) { return "tok", nil }}

	l, err := c.ListSkills(t.Context(), "o/n")
	if err != nil || len(l.Skills) != 1 || !l.Skills[0].NeverLoaded || seen[0] != "GET /api/skills?repo=o%2Fn " {
		t.Fatalf("ListSkills = (%+v, %v) %q", l, err, seen)
	}
	if _, err := c.GetSkill(t.Context(), "o/n", "chart-check"); err != nil || seen[1] != "GET /api/skills/o/n/chart-check? " {
		t.Fatalf("GetSkill: %v %q", err, seen)
	}
	if _, err := c.ActOnSkill(t.Context(), "o/n", "chart-check", "stop", "wrong"); err != nil ||
		seen[2] != `POST /api/skills/o/n/chart-check/actions? {"action":"stop","reason":"wrong"}` {
		t.Fatalf("ActOnSkill: %v %q", err, seen)
	}
	var le *LessonError
	if _, err := c.ActOnSkill(t.Context(), "o/denied", "chart-check", "stop", "r"); !errors.As(err, &le) || le.Message != "You need write access to o/denied to stop a skill." {
		t.Fatalf("403: %v", err)
	}
	if _, err := c.GetSkill(t.Context(), "o/n", "Bad_Name"); err == nil || len(seen) != 4 {
		t.Fatalf("a bad name reached the broker: %v %q", err, seen)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test -race -count=1 ./internal/maku -run TestSkillClient` and `go test -race -count=1 ./internal/app -run 'TestLearningSkill'`
Expected: FAIL: `c.ListSkills undefined`; `learning: unknown subcommand "skills"`.

- [ ] **Step 3: Write the client**

`internal/maku/skills.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/skills"
)

// SkillList is GET /api/skills: a repository's run skills.
type SkillList struct {
	Enabled    bool        `json:"enabled"`
	Repository string      `json:"repository"`
	Commit     string      `json:"commit"`
	Skills     []SkillItem `json:"skills"`
	raw        json.RawMessage
}

// Raw is the broker's JSON as received.
func (l SkillList) Raw() json.RawMessage { return l.raw }

// SkillItem is one row of SkillList.
type SkillItem struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Roles       []string   `json:"roles"`
	State       string     `json:"state"`
	Refusal     string     `json:"refusal"`
	StoppedBy   string     `json:"stoppedBy"`
	StopReason  string     `json:"stopReason"`
	Offered     int        `json:"offered"`
	Loaded      int        `json:"loaded"`
	LastLoad    *time.Time `json:"lastLoad"`
	NeverLoaded bool       `json:"neverLoaded"`
}

func (c Client) skillDo(ctx context.Context, op, method, path string, in any) ([]byte, error) {
	h, err := c.header(ctx)
	if err != nil {
		return nil, err
	}
	var body []byte
	if in != nil {
		if body, err = json.Marshal(in); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	req.Header = h
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HC.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, readLessonError(op, resp)
	}
	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return bytes.TrimSpace(raw), nil
}

func skillPath(repo, name string) string {
	owner, n, _ := strings.Cut(repo, "/")
	return "/api/skills/" + url.PathEscape(owner) + "/" + url.PathEscape(n) + "/" + url.PathEscape(name)
}

func checkSkill(op, repo, name string) error {
	if !ValidRepository(repo) {
		return fmt.Errorf("%s: invalid repository %q (expected owner/name)", op, SafeText(repo))
	}
	if name != "" && !skills.ValidName(name) {
		return fmt.Errorf("%s: invalid skill name %q (its directory name under .agents/skills/)", op, SafeText(name))
	}
	return nil
}

// ListSkills gets GET /api/skills?repo=.
func (c Client) ListSkills(ctx context.Context, repo string) (SkillList, error) {
	if err := checkSkill("learning skills", repo, ""); err != nil {
		return SkillList{}, err
	}
	raw, err := c.skillDo(ctx, "learning skills", http.MethodGet, "/api/skills?"+url.Values{"repo": {repo}}.Encode(), nil)
	if err != nil {
		return SkillList{}, err
	}
	var out SkillList
	if err := json.Unmarshal(raw, &out); err != nil {
		return SkillList{}, fmt.Errorf("learning skills: %w", err)
	}
	out.raw = raw
	return out, nil
}

// GetSkill gets GET /api/skills/{owner}/{name}/{skill}, as received.
func (c Client) GetSkill(ctx context.Context, repo, name string) (json.RawMessage, error) {
	if err := checkSkill("learning skill", repo, name); err != nil {
		return nil, err
	}
	return c.skillDo(ctx, "learning skill", http.MethodGet, skillPath(repo, name), nil)
}

// ActOnSkill posts POST /api/skills/{owner}/{name}/{skill}/actions.
func (c Client) ActOnSkill(ctx context.Context, repo, name, action, reason string) (json.RawMessage, error) {
	op := "learning skill " + action
	if err := checkSkill(op, repo, name); err != nil {
		return nil, err
	}
	return c.skillDo(ctx, op, http.MethodPost, skillPath(repo, name)+"/actions", map[string]string{"action": action, "reason": reason})
}
```

`internal/maku` must stay free of Kubernetes: `internal/skills` imports none.

- [ ] **Step 4: Write the commands**

`internal/app/maku_skills.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/Smana/maku/internal/maku"
)

func (r Maku) learningSkills(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("learning skills", flag.ContinueOnError)
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 0 {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning skills [--repo owner/name] [--json]: %w", errors.Join(err, errors.New("no arguments")))}
	}
	repo, err := r.resolveLessonRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	l, err := c.ListSkills(ctx, repo)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeRawJSON(r.Out, l.Raw())
	}
	if !l.Enabled {
		_, err := fmt.Fprintln(r.Out, "Skills need the factory: ask an operator to set the broker's factoryURL.")
		return err
	}
	if len(l.Skills) == 0 {
		_, err := fmt.Fprintf(r.Out, "No run skills in %s. Add one under .agents/skills/ with maku-roles in its SKILL.md metadata.\n", maku.SafeText(repo))
		return err
	}
	tw := tabwriter.NewWriter(r.Out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SKILL\tSTATE\tOFFERED\tLOADED\tLAST LOAD\tFLAG\t")
	for _, s := range l.Skills {
		state := s.State
		switch s.State {
		case "stopped":
			state = "stopped by " + s.StoppedBy + ": " + s.StopReason
		case "refused":
			state = "refused: " + s.Refusal
		}
		last := "never"
		if s.LastLoad != nil {
			last = s.LastLoad.Format(time.DateOnly)
		}
		flagText := ""
		if s.NeverLoaded { // its own column: a stopped or refused skill keeps the flag
			flagText = "never loaded"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\toffered %d\tloaded %d\t%s\t%s\t\n",
			maku.SafeText(s.Name), maku.SafeText(state), s.Offered, s.Loaded, last, flagText)
	}
	return tw.Flush()
}

func (r Maku) learningSkill(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("learning skill", flag.ContinueOnError)
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	reason := fs.String("reason", "", "why the skill is stopped (required for stop)")
	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
	pos, err := flags(fs, args)
	usage := "learning skill <name> [stop --reason R | resume] [--repo owner/name] [--json]"
	if err != nil || len(pos) < 1 || len(pos) > 2 {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("%s: %w", usage, errors.Join(err, errors.New("one skill name and an optional stop or resume")))}
	}
	name, action := pos[0], ""
	if len(pos) == 2 {
		action = pos[1]
	}
	if action != "" && action != "stop" && action != "resume" {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("%s: unknown action %q", usage, maku.SafeText(action))}
	}
	if action == "stop" && *reason == "" {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("%s: stop needs --reason, shown to everyone who sees the skill stopped", usage)}
	}
	repo, err := r.resolveLessonRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	var raw json.RawMessage
	if action == "" {
		raw, err = c.GetSkill(ctx, repo, name)
	} else {
		raw, err = c.ActOnSkill(ctx, repo, name, action, *reason)
	}
	if err != nil {
		return err
	}
	if *asJSON {
		return writeRawJSON(r.Out, raw)
	}
	if action != "" {
		var out struct {
			Skill struct {
				Name  string `json:"name"`
				State string `json:"state"`
			} `json:"skill"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return fmt.Errorf("learning skill %s: %w", action, err)
		}
		_, err := fmt.Fprintf(r.Out, "%s %s\n", maku.SafeText(out.Skill.Name), maku.SafeText(out.Skill.State))
		return err
	}
	var d struct {
		Skill maku.SkillItem `json:"skill"`
		Text  string         `json:"text"`
		Links struct {
			File string `json:"file"`
		} `json:"links"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return fmt.Errorf("learning skill: %w", err)
	}
	_, err = fmt.Fprintf(r.Out, "%s (%s): %s\noffered %d · loaded %d\n%s\n\n%s\n",
		maku.SafeText(d.Skill.Name), maku.SafeText(d.Skill.State), maku.SafeText(d.Skill.Description),
		d.Skill.Offered, d.Skill.Loaded, maku.SafeText(d.Links.File), maku.SafeText(d.Text))
	return err
}
```

`maku.SafeText` keeps newlines, so the skill's text keeps its lines.

In `learning`'s switch in `internal/app/maku_lessons.go` add:

```go
	case "skills":
		return r.learningSkills(ctx, c, rest)
	case "skill":
		return r.learningSkill(ctx, c, rest)
```

change `learningUsage` to `"usage: maku learning <teach|list|show|edit|stop|resume|codify|skills|skill> ..."`, and add the two usage lines of the Commands block above to `makuUsage` in `internal/app/maku.go` after `learning codify`.

- [ ] **Step 5: Run the tests**

Run: `go test -race -count=1 ./internal/maku ./internal/app`
Expected: PASS, `TestLearningIsDispatched` and the help tests included.

- [ ] **Step 6: Commit**

```bash
git add internal/maku/skills.go internal/maku/skills_test.go internal/app/maku_skills.go internal/app/maku_skills_test.go internal/app/maku_lessons.go internal/app/maku.go
git commit -m "feat(maku): list, show, stop and resume run skills from the CLI"
```

---

### Task 10: Reader docs and the quality gate

**Files:**
- Modify: `website/content/docs/use/skills.md` (plan 1's page), `website/content/docs/use/learning.md` (a link to it)
- Modify: `website/content/docs/reference/learning.md`, `website/content/docs/reference/metrics.md`, `website/content/docs/use/web-ui.md`, `website/content/docs/use/cli.md`, `website/content/docs/status.md`

- [ ] **Step 1: Write the "See and stop run skills" section**

Add to `website/content/docs/use/skills.md`, after plan 1's section on how runs get skills, in the docs' plain style:

```markdown
## See and stop run skills

Open **Learning**, choose the repository, then **Skills**. Each skill on the default branch whose
`SKILL.md` metadata has `maku-roles` is listed with:

| Shown | Meaning |
|---|---|
| Offered | Runs whose role the skill was listed to |
| Loaded | Runs that called `skill_load` for it at least once |
| Last load | The newest of those loads |
| Never loaded | Offered to 20 runs or more over at least 21 days, and loaded by none: look at its description, or remove it |
| Not offered: … | The rule the skill breaks, such as `SKILL.md is over 32 KiB`, or a secret the broker found in it |

The counts come from the runs the broker still keeps: a room's runs go with the room at its
retention, 90 days unless the room says otherwise. Under 21 days of retention, no skill is ever
flagged "never loaded".

The tab shows no success rate and no cost per skill: a skill loads on the tasks that need it, so
those numbers compare different work. Open a run from a skill's page to see that run's own result.

To stop a skill, choose **Stop** and give a reason. From that moment no run can load it, runs
already in progress included, and new runs no longer list it. A run that loaded it before the stop
keeps the text it loaded and keeps it in its skill list, so its pull request's `Agent-Skills` line
still names it; its room says so, and you can cancel that run. The skill's files stay in the
repository: remove them with a pull request. **Resume** lifts the stop. A stop never expires, and
holds for the name: a stopped skill removed from the default branch stays listed, so you can resume it.

From the CLI:

    maku learning skills --repo owner/name
    maku learning skill chart-check stop --reason "Runs the wrong target." --repo owner/name
    maku learning skill chart-check resume --repo owner/name
```

In `use/learning.md`, add one line under its tab description linking to `skills.md#see-and-stop-run-skills`.

- [ ] **Step 2: Update the reference and the other pages**

In `reference/learning.md`, add rows for the four broker routes (method, path, who may call, answer); the two tables (`skill_stops`, `skill_stop_actions`: columns, grants, append-only) and the `stopped` refusal code; and the factory's two reads, `GET /v1/skills/{owner}/{name}` and `GET /v1/skills/{owner}/{name}/{skill}` (a human's own token, forwarded by the broker; read access to the repository; the fence; the second carries `SKILL.md` text, the first none). In `reference/metrics.md`, add `maku_rooms_skill_stop_actions_total{action}` beside `maku_rooms_skill_loads_total`. In `web-ui.md`, mention the Skills tab and the room's Skills section beside its skill lines. In `cli.md`, the two commands. In `status.md`, mark the Skills tab and the stop as built on the plan 2 branch, not released (D21: no release before plan 2's trial passes).

- [ ] **Step 3: Run the whole gate**

Run: `task check`
Expected: exit 0. Fix the `docs` step's findings (dead links, banned words) and the `names` step's if any.

- [ ] **Step 4: Commit**

```bash
git add website/content/docs
git commit -m "docs(skills): document the Skills tab and the skill stop"
```

---

### Task 11: Trial 2 and the owner's go

**Files:**
- Modify: `docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md` (the [Trial results](../specs/2026-12-04-skills-for-task-runs-design.md#trial-results) section only)

This task needs the owner. The implementer prepares and records; the owner runs the trial and decides.

- [ ] **Step 1: Open the draft pull request and wait for its images**

Push the branch, open a draft pull request, and wait until CI is green and the pre-release tag `vX.Y.Z-prN.<sha8>` is published (`CONTRIBUTING.md`, "pre-release images").

- [ ] **Step 2: Hand the owner the trial sheet**

Post this in the pull request and stop until the owner has run it:

```markdown
### Trial 2: the Skills tab and the stop

Setup: `MAKU_VERSION=<the pre-release tag> task demo`, the same repository and skill as trial 1.
`task demo` cannot fetch a maku CLI for a pull-request pre-release (trial 1): for the CLI row, build
it from the branch with `go build -o bin/maku ./cmd/maku` and run `bin/maku`.

| Step | Expect | Seen |
|---|---|---|
| Open Learning → Skills | trial 1's skill with offered and loaded counts matching trial 1's runs, its last load, no outcome or cost (if the trial-1 cluster was deleted, counts start at 0: run one task first) | |
| Open the skill | its text, its script listed, trial 1's loading runs as room links, "Edit on GitHub" | |
| Start a task the skill fits; stop the skill (with a reason) from the Skills tab, or `bin/maku learning skill <name> stop --reason …`, as soon as the room's `skills_pinned` line appears | the run's `skill_load` answers "stopped by a maintainer"; the room's Skills section shows it offered, not loaded, marked "(stopped)". A stopped load adds no room line: check the run's tool transcript or `maku_rooms_skill_loads_total{outcome="stopped"}`. If the run loads it first, this row becomes row 5 | |
| Start a second task the skill fits | the rules text lists no skill; the room's `skills_pinned` line shows it refused (`stopped`) and the Skills section reads "Not offered: <name> (a maintainer stopped it)" | |
| Stop a skill after a run has loaded it | that room shows "loaded a skill that was later stopped"; the run continues; its pull request's `Agent-Skills` still names the skill (D32) | |
| Resume | the tab shows it offered; the next run lists it | |
| `bin/maku learning skills` and `bin/maku learning skill <name>` | the same counts and text as the page | |

Questions: could you tell at a glance which skills are used; was stopping fast enough and clear
about its effect; did anything on the page read as a verdict; is this worth releasing.
```

- [ ] **Step 3: Record the result**

Under the spec's `## Trial results`, add a `### Trial 2 (YYYY-MM-DD)` subsection with the filled table, the owner's answers in their words, and the decision on its own line: `Go: <date>, <owner>` or `No-go: <date>, <reason>`. On a no-go, stop: plans 3 and 4 wait for a revised design.

- [ ] **Step 4: Commit**

```bash
git add docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md
git commit -m "docs(specs): record run skills trial 2"
```

---

## Self-review

**Spec coverage.** The stop table: unit, who, gestures (tab, room, CLI), route and required reason, effect on `skill_load` and `skill_list` at pin time and after (Task 4), runs that already loaded it (Task 4's D32 row, Task 8's flag), no expiry, keyed by name (Task 6 lists a stopped name gone from the branch), the stated limit (Tasks 2, 4, 6, 7, 8, 9, 10). Storage rows for `skill_stops` and `skill_stop_actions` with their grants (Task 2). Room skills panel (Tasks 3, 6, 8), beside D31's lines. The tab's columns, the flag, the detail view and its links, the writers' actions (Tasks 3, 5, 6, 7). CLI rows (Task 9). The stop metric (Task 6). Delivery: plan 2's trial and the go recorded (Task 11); no release before it (Task 10's status note). "Request a skill", "Import from GitHub" and "Propose removal" buttons are plans 3 and 4, as the spec's Skills tab section says; this plan adds none of them.

**Placeholder scan.** Every name comes from the reconciled table, from a task here, or from the code on the branch (checked when this plan was amended to the preflight rulings).

**Type consistency.** `store.SkillStop`, `SkillStopAction`, `SkillUsage` (with `LastRefusal`), `SkillLoadRun`, `RoomSkillRun` are defined in Tasks 2 and 3 and used with the same fields in Tasks 4 and 6; `SkillStopped(ctx, runID, name)` is the run-keyed check in both `store` and `mcp.SkillStore`. `skills.Listing`, `Listed`, `ListedSkill` (Task 5) are what `runrequest.Factory.Skills` and `.Skill` return and what `humanapi.SkillCatalogue` declares (Task 6). The JSON keys of Task 6 match the TypeScript interfaces (Task 7, `onDefaultBranch` and the room's `stopped` included) and `maku.SkillItem` tags (Task 9).

**Spec decisions made here.** The tab's list needs every marked skill whatever its role, which plan 1's per-role pin cannot give, and the broker may not call the factory as a system caller where `api.systemIssuer` is unset. Task 5 adds two read-only factory routes read with the human's own token (`GET /v1/skills/{owner}/{name}` and `…/{skill}`), as the workflows catalogue is read; no fake pins are recorded and refused skills are visible. D32 (spec): `skill_list` keeps a stopped skill the run already loaded, so the `Agent-Skills` footer stays truthful.

**Known limit, deferred (preflight C8); superseded by spec D34, which removes it.** The scoper's `## Skills` block (D29) is read on the factory side, which knows no broker stop, so the brief may still name a stopped skill and the scoper's plan may say "follow X". Harmless: the implementer's `skill_load` answers "stopped by a maintainer. Continue without it." A broker read of stops for the factory is left out until it is needed.
