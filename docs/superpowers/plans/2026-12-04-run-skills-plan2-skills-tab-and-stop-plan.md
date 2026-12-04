# Skills for task runs, plan 2: the Skills tab and the stop — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A maintainer sees a repository's run skills on a "Skills" tab of `/learning` (offered, loaded, last load, size, the "never loaded" flag), opens one to read its text and the runs that loaded it, and stops or resumes it in one step; the stop reaches runs already in progress.

**Architecture:** The broker gains two append-guarded tables (`skill_stops`, `skill_stop_actions`) modelled on the lessons' stop, a stop check in plan 1's `skill_list` and `skill_load`, and four human routes (`/api/skills…`, `/api/rooms/{id}/skills`). The list joins the default branch, read through a new factory route `POST /v1/skills/catalogue`, with the broker's bookkeeping from plan 1's tables. The web UI adds a tab to the existing `/learning` page and a skills panel to the room; the CLI adds `maku learning skills` and `maku learning skill`.

**Tech Stack:** Go (stdlib `testing`, testcontainers Postgres for `internal/store`, `httptest`), Postgres with Atlas migrations, TypeScript with vitest in `web/`.

**Spec:** [`docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md`](../specs/2026-12-04-skills-for-task-runs-design.md): read [The stop (plan 2)](../specs/2026-12-04-skills-for-task-runs-design.md#the-stop-plan-2), [Surfaces](../specs/2026-12-04-skills-for-task-runs-design.md#surfaces), [Storage](../specs/2026-12-04-skills-for-task-runs-design.md#storage) and [Observability](../specs/2026-12-04-skills-for-task-runs-design.md#observability) before any task.

**Prerequisite:** plan 1 ([`2026-12-04-run-skills-plan1-loading-loop-plan.md`](2026-12-04-run-skills-plan1-loading-loop-plan.md)) merged on the working branch, and the owner's go for trial 1 recorded in the spec's [Trial results](../specs/2026-12-04-skills-for-task-runs-design.md#trial-results). Do not start without both.

## Global Constraints

- The stop is per skill name, per repository; deny-only: no broker state adds a skill, edits one or widens its roles (D2, D6).
- Who may stop or resume: `repoStanding` write on the repository, the lessons' rule; sponsored principals and admins without write cannot (D6).
- A reason is required for a stop; a resume takes an optional one.
- A stop never expires; only "Resume" lifts it (D6).
- From the moment of a stop, `skill_load` answers `stopped` in every run with the text "This skill was stopped by a maintainer. Continue without it."; `skill_list` leaves the skill out (D19).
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
| `internal/store/skillstops.go` | stop and resume, the stop lookups, the stop history |
| `internal/store/skillusage.go` | per-skill counts, the runs that loaded a skill, a room's skills per run |
| `internal/store/skillstops_test.go`, `internal/store/skillusage_test.go` | real Postgres |
| `internal/mcp/skills.go` (modify) | `skill_list` omits stopped skills; `skill_load` answers `stopped` |
| `internal/factory/api/skills.go` (modify) | `POST /v1/skills/catalogue` |
| `internal/mcp/skillsclient.go` (modify) | `Catalogue` |
| `internal/humanapi/skills.go` | `/api/skills`, `/api/skills/{owner}/{name}/{skill}`, its `/actions`, `/api/rooms/{id}/skills` |
| `internal/metrics/skills.go` (modify, or `metrics.go` if plan 1 put skills there) | `SkillStopAction` |
| `internal/app/broker.go` (modify) | wiring |
| `web/src/skills-api.ts`, `web/src/skills.ts` | the tab's client and view |
| `web/src/room-skills.ts` | the room's skills panel |
| `web/src/lessons.ts`, `web/src/room.ts` (modify) | the tab strip; the panel's mount |
| `internal/maku/skills.go`, `internal/app/maku_skills.go` | the CLI client and commands |
| `website/content/docs/use/learning.md`, `website/content/docs/reference/learning.md`, `website/content/docs/use/web-ui.md`, `website/content/docs/status.md` | reader docs |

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
- Create: `internal/store/skillstops.go`
- Test: `internal/store/skillstops_test.go`

**Interfaces:**
- Consumes: the `open(t)` helper of `internal/store/store_test.go` (returns the broker-role store and the broker, retention and superuser DSNs).
- Produces:

```go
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
func (s *Store) SkillStopped(ctx context.Context, repository, name string) (bool, error)
func (s *Store) StoppedSkills(ctx context.Context, repository string) (map[string]SkillStop, error)
func (s *Store) SkillStopHistory(ctx context.Context, repository, name string) ([]SkillStopHistoryEntry, error)
```

- [ ] **Step 1: Write the failing tests**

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

	if stopped, err := s.SkillStopped(ctx, "Smana/Maku", "chart-check"); err != nil || stopped {
		t.Fatalf("SkillStopped before any action = (%v, %v), want (false, nil)", stopped, err)
	}
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "Smana/Maku", Name: "chart-check", Action: "stop", Actor: "bob"}); !errors.Is(err, ErrSkillReasonRequired) {
		t.Fatalf("stop without reason err = %v, want ErrSkillReasonRequired", err)
	}
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "chart-check", Action: "resume", Actor: "bob"}); !errors.Is(err, ErrSkillBadTransition) {
		t.Fatalf("resume of an unstopped skill err = %v, want ErrSkillBadTransition", err)
	}

	got, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "Smana/Maku", Name: "chart-check", Action: "stop", Actor: "bob", Reason: "It runs the wrong target."})
	if err != nil {
		t.Fatal(err)
	}
	if got.Repository != "smana/maku" || got.State != "stopped" || got.By != "bob" || got.Reason != "It runs the wrong target." {
		t.Fatalf("stop = %+v", got)
	}
	if stopped, err := s.SkillStopped(ctx, "SMANA/MAKU", "chart-check"); err != nil || !stopped {
		t.Fatalf("SkillStopped after stop = (%v, %v), want (true, nil)", stopped, err)
	}
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "chart-check", Action: "stop", Actor: "bob", Reason: "again"}); !errors.Is(err, ErrSkillBadTransition) {
		t.Fatalf("second stop err = %v, want ErrSkillBadTransition", err)
	}

	all, err := s.StoppedSkills(ctx, "smana/maku")
	if err != nil || len(all) != 1 || all["chart-check"].State != "stopped" {
		t.Fatalf("StoppedSkills = (%+v, %v)", all, err)
	}

	got, err = s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "chart-check", Action: "resume", Actor: "alice"})
	if err != nil || got.State != "active" || got.By != "alice" {
		t.Fatalf("resume = (%+v, %v)", got, err)
	}
	if stopped, _ := s.SkillStopped(ctx, "smana/maku", "chart-check"); stopped {
		t.Fatal("SkillStopped after resume = true")
	}
	if all, _ := s.StoppedSkills(ctx, "smana/maku"); len(all) != 0 {
		t.Fatalf("StoppedSkills after resume = %+v, want none", all)
	}

	hist, err := s.SkillStopHistory(ctx, "smana/maku", "chart-check")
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
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test -race -count=1 ./internal/store -run 'TestSkillStop'`
Expected: FAIL to compile, `undefined: SkillStopAction`.

- [ ] **Step 3: Write the migration**

`internal/store/migrations/20261215120000_skill_stops.sql`:

```sql
-- The skill stop (run skills plan 2): a maintainer's per-skill, per-repository stop held outside
-- Git. Deny-only: it can hide and refuse a skill, never add or edit one. Applied by Atlas as
-- rooms_owner.

CREATE TABLE skill_stops (
  repository text        NOT NULL CHECK (repository = lower(repository) AND length(repository) BETWEEN 3 AND 201),
  name       text        NOT NULL CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$'),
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

-- A skill stopped when a run was pinned is recorded in the pin as not offered, code 'stopped'.
ALTER TABLE skill_pin_entries DROP CONSTRAINT skill_pin_entries_refusal_check;
ALTER TABLE skill_pin_entries ADD CONSTRAINT skill_pin_entries_refusal_check
  CHECK (refusal IN ('', 'skill_md_too_large', 'too_many_files', 'file_too_large', 'skill_too_large',
                     'not_text', 'invisible_characters', 'not_a_file', 'refused_type', 'bad_frontmatter',
                     'bad_roles', 'over_limit', 'stopped'));

GRANT SELECT, INSERT, UPDATE ON skill_stops TO rooms_broker;
GRANT SELECT, INSERT ON skill_stop_actions TO rooms_broker;

ALTER TABLE skill_stops ENABLE ROW LEVEL SECURITY;
ALTER TABLE skill_stop_actions ENABLE ROW LEVEL SECURITY;

CREATE POLICY broker_skill_stops ON skill_stops FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_read_skill_stop_actions ON skill_stop_actions FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_skill_stop_actions ON skill_stop_actions FOR INSERT TO rooms_broker WITH CHECK (true);
```

Copy the exact refusal list from plan 1's migration and append `'stopped'`; the list above is the spec's. Add `- ./20261215120000_skill_stops.sql` to `kustomization.yaml` after the last migration (pick a timestamp later than the newest file in the directory if `20261215120000` is not), then run:

```bash
atlas migrate hash --dir file://internal/store/migrations
```

- [ ] **Step 4: Write the store code**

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
	State      string // "stopped" or "active"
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

// SkillStopped reports whether name is stopped in repository: the check every skill_list and
// skill_load makes.
func (s *Store) SkillStopped(ctx context.Context, repository, name string) (bool, error) {
	var stopped bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM skill_stops WHERE repository = $1 AND name = $2 AND state = 'stopped')`,
		strings.ToLower(repository), name).Scan(&stopped)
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

- [ ] **Step 5: Run the tests**

Run: `go test -race -count=1 ./internal/store -run 'TestSkillStop'` (Docker must be running).
Expected: PASS. Then `atlas migrate validate --dir file://internal/store/migrations`: exit 0.

- [ ] **Step 6: Commit**

```bash
git add internal/store/migrations internal/store/skillstops.go internal/store/skillstops_test.go
git commit -m "feat(store): hold a per-skill stop outside Git"
```

---

### Task 3: Read skill usage from the bookkeeping

**Files:**
- Create: `internal/store/skillusage.go`
- Test: `internal/store/skillusage_test.go`

**Interfaces:**
- Consumes: plan 1's `PinSkills`, `RecordSkillLoad` (to seed tests) and tables; Task 2's `ActOnSkill`.
- Produces:

```go
type SkillUsage struct {
	Name         string
	Offered      int        // runs whose pin offered it
	Loaded       int        // runs with at least one served load
	FirstOffered *time.Time
	LastLoad     *time.Time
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

- [ ] **Step 1: Write the failing tests**

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"testing"
	"time"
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

func TestSkillUsageAndRoomSkills(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	room := seedRoom(t, s, "smana/maku") // the helper store tests already use to create a room; see Step 3
	pin := func(run string, offered ...string) {
		t.Helper()
		in := SkillPinInput{RunID: run, RoomID: room, Repository: "smana/maku", Role: "implementer", Commit: "0123456789abcdef0123456789abcdef01234567", Outcome: "pinned"}
		for _, n := range offered {
			in.Entries = append(in.Entries, SkillPinEntry{Name: n, Offered: true, Description: n + " desc", SHA256: "aa"})
		}
		in.Entries = append(in.Entries, SkillPinEntry{Name: "too-big", Offered: false, Refusal: "skill_md_too_large"})
		if _, _, err := s.PinSkills(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	pin("aaaaaaaa", "chart-check", "release")
	pin("bbbbbbbb", "chart-check")
	if err := s.RecordSkillLoad(ctx, "aaaaaaaa", "chart-check", "served"); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordSkillLoad(ctx, "aaaaaaaa", "chart-check", "served"); err != nil { // a second load in the same run
		t.Fatal(err)
	}
	if err := s.RecordSkillLoad(ctx, "bbbbbbbb", "chart-check", "unknown"); err != nil {
		t.Fatal(err)
	}

	u, err := s.SkillUsage(ctx, "Smana/Maku")
	if err != nil {
		t.Fatal(err)
	}
	if c := u["chart-check"]; c.Offered != 2 || c.Loaded != 1 || c.LastLoad == nil || c.FirstOffered == nil {
		t.Fatalf("chart-check usage = %+v, want offered 2, loaded 1", c)
	}
	if r := u["release"]; r.Offered != 1 || r.Loaded != 0 || r.LastLoad != nil {
		t.Fatalf("release usage = %+v", r)
	}
	if _, ok := u["too-big"]; ok {
		t.Fatal("a refused skill counts as offered")
	}

	runs, err := s.SkillLoadRuns(ctx, "smana/maku", "chart-check", 50)
	if err != nil || len(runs) != 1 || runs[0].RunID != "aaaaaaaa" || runs[0].RoomID != room {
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
		if r.RunID == "aaaaaaaa" {
			a = r
		}
	}
	if len(a.Loaded) != 1 || a.Loaded[0] != "chart-check" || len(a.StoppedAfterLoad) != 1 || a.Refused["too-big"] != "skill_md_too_large" {
		t.Fatalf("run aaaaaaaa = %+v", a)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test -race -count=1 ./internal/store -run 'TestNeverLoaded|TestSkillUsageAndRoomSkills'`
Expected: FAIL to compile, `undefined: SkillUsage`.

- [ ] **Step 3: Find or write the room seed helper**

Run: `grep -n "func seed\|func mustRoom\|func createRoom" internal/store/*_test.go`. Use the helper plan 1's skill tests used to create a room for `PinSkills` (plan 1's `skill_pins.room_id` references `rooms`). If its name differs from `seedRoom`, change the call in the test; do not add a second helper.

- [ ] **Step 4: Write the reads**

`internal/store/skillusage.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"strings"
	"time"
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

// SkillUsage counts, per skill of repository, the runs that were offered it and the runs that
// loaded it (a served load), with the first offer and the last load.
func (s *Store) SkillUsage(ctx context.Context, repository string) (map[string]SkillUsage, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.name,
		       count(DISTINCT p.run_id),
		       count(DISTINCT l.run_id),
		       min(p.pinned_at),
		       max(l.loaded_at)
		FROM skill_pins p
		JOIN skill_pin_entries e ON e.run_id = p.run_id AND e.offered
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
		if err := rows.Scan(&u.Name, &u.Offered, &u.Loaded, &u.FirstOffered, &u.LastLoad); err != nil {
			return nil, fmt.Errorf("store: skill usage: %w", err)
		}
		out[u.Name] = u
	}
	return out, rows.Err()
}

// SkillLoadRuns is the newest limit runs of repository that loaded name, each at its first served load.
func (s *Store) SkillLoadRuns(ctx context.Context, repository, name string, limit int) ([]SkillLoadRun, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.run_id, p.room_id, p.role, p.commit, min(l.loaded_at) AS at
		FROM skill_pins p
		JOIN skill_loads l ON l.run_id = p.run_id AND l.name = $2 AND l.outcome = 'served'
		WHERE p.repository = $1
		GROUP BY p.run_id, p.room_id, p.role, p.commit
		ORDER BY at DESC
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
		SELECT p.run_id, p.role, p.commit, p.outcome, p.pinned_at,
		       coalesce(array_agg(e.name ORDER BY e.name) FILTER (WHERE e.offered), '{}'),
		       coalesce(array_agg(e.name ORDER BY e.name) FILTER (WHERE NOT e.offered), '{}'),
		       coalesce(array_agg(e.refusal ORDER BY e.name) FILTER (WHERE NOT e.offered), '{}'),
		       coalesce((SELECT array_agg(DISTINCT l.name) FROM skill_loads l
		                 WHERE l.run_id = p.run_id AND l.outcome = 'served'), '{}'),
		       coalesce((SELECT array_agg(DISTINCT l.name) FROM skill_loads l
		                 JOIN skill_stops st ON st.repository = p.repository AND st.name = l.name AND st.state = 'stopped'
		                 WHERE l.run_id = p.run_id AND l.outcome = 'served' AND st.updated_at > l.loaded_at), '{}')
		FROM skill_pins p
		LEFT JOIN skill_pin_entries e ON e.run_id = p.run_id
		WHERE p.room_id = $1
		GROUP BY p.run_id, p.role, p.commit, p.outcome, p.pinned_at, p.repository
		ORDER BY p.pinned_at`, roomID)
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

If plan 1 named the input types differently (`SkillPinInput`, `SkillPinEntry`), use plan 1's names in the test (Task 1's table).

- [ ] **Step 5: Run the tests**

Run: `go test -race -count=1 ./internal/store -run 'TestNeverLoaded|TestSkillUsageAndRoomSkills|TestSkillStop'`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/store/skillusage.go internal/store/skillusage_test.go
git commit -m "feat(store): read skill offers, loads and a room's skills"
```

---

### Task 4: The run tools honour the stop

**Files:**
- Modify: `internal/mcp/skills.go`
- Test: `internal/mcp/skills_test.go`

**Interfaces:**
- Consumes: plan 1's `skillStore` consumer interface and `SkillTools`; Task 2's `(*store.Store).SkillStopped`, `StoppedSkills`.
- Produces: `skillStore` gains

```go
SkillStopped(ctx context.Context, repository, name string) (bool, error)
StoppedSkills(ctx context.Context, repository string) (map[string]store.SkillStop, error)
```

and the tool texts:

```go
const skillStoppedText = "This skill was stopped by a maintainer. Continue without it."
```

- [ ] **Step 1: Write the failing tests**

Add to `internal/mcp/skills_test.go`, using plan 1's fake store (`fakeSkillStore` or its plan 1 name) extended with a `stopped map[string]bool`:

```go
func (f *fakeSkillStore) SkillStopped(_ context.Context, _ string, name string) (bool, error) {
	return f.stopped[name], nil
}

func (f *fakeSkillStore) StoppedSkills(_ context.Context, _ string) (map[string]store.SkillStop, error) {
	out := map[string]store.SkillStop{}
	for n, s := range f.stopped {
		if s {
			out[n] = store.SkillStop{Name: n, State: "stopped"}
		}
	}
	return out, nil
}

func TestStoppedSkills(t *testing.T) {
	cases := []struct {
		name         string
		stoppedFirst bool // stopped before the pin
		call         string
		wantText     string
		wantOutcome  string
		wantListed   bool
	}{
		{"a skill stopped before the pin is not listed", true, "skill_list", "", "", false},
		{"a skill stopped before the pin answers stopped on load", true, "skill_load", skillStoppedText, "stopped", false},
		{"a skill stopped after the pin answers stopped on load", false, "skill_load", skillStoppedText, "stopped", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := newFakeSkillStore()
			fc := newFakeSkillsFactory("chart-check") // plan 1's fake factory offering one skill
			if tc.stoppedFirst {
				st.stopped = map[string]bool{"chart-check": true}
			}
			tools := SkillTools(SkillsConfig{Client: fc, Store: st, Log: &fakeLog{}, Now: fixedNow})
			list := callTool(t, tools, "skill_list", runCaller("implementer"), `{}`)
			if got := strings.Contains(list, "chart-check"); got != tc.wantListed {
				t.Fatalf("skill_list lists chart-check = %v, want %v:\n%s", got, tc.wantListed, list)
			}
			if tc.stoppedFirst {
				if e := st.entry("chart-check"); e.Offered || e.Refusal != "stopped" {
					t.Fatalf("pin entry = %+v, want not offered, refusal stopped", e)
				}
			}
			if tc.call != "skill_load" {
				return
			}
			st.stopped = map[string]bool{"chart-check": true}
			got := callTool(t, tools, "skill_load", runCaller("implementer"), `{"name":"chart-check"}`)
			if !strings.Contains(got, tc.wantText) {
				t.Fatalf("skill_load = %s, want %q", got, tc.wantText)
			}
			if o := st.lastLoadOutcome(); o != tc.wantOutcome {
				t.Fatalf("recorded load outcome = %q, want %q", o, tc.wantOutcome)
			}
			if fc.textCalls != 0 {
				t.Fatal("a stopped skill's text was read from the factory")
			}
		})
	}
}
```

`callTool`, `runCaller`, `fixedNow`, `newFakeSkillsFactory`, `entry` and `lastLoadOutcome` are plan 1's test helpers; where one is missing, add it to `skills_test.go` with that name.

- [ ] **Step 2: Run it to see it fail**

Run: `go test -race -count=1 ./internal/mcp -run TestStoppedSkills`
Expected: FAIL: the stopped skill is listed and served.

- [ ] **Step 3: Implement**

In `internal/mcp/skills.go`:

1. Add the two methods above to the `skillStore` interface, and `skillStoppedText`.
2. In the `skill_list` handler, after receiving the factory's entries and before `PinSkills`, read `StoppedSkills(ctx, repository)` once and mark each offered entry whose name is in it:

```go
stopped, err := cfg.Store.StoppedSkills(ctx, repository)
if err != nil {
	return pinUnavailable(ctx, err) // plan 1's path for an unreadable dependency: the run starts without skills
}
for i := range entries {
	if entries[i].Offered {
		if _, ok := stopped[entries[i].Name]; ok {
			entries[i].Offered, entries[i].Refusal = false, "stopped"
		}
	}
}
```

   On a repeated `skill_list` for a run already pinned (plan 1 returns the stored pin), filter the answer the same way, without rewriting the stored pin.
3. In the `skill_load` handler, after the "is it in this run's pin" check and before any factory read:

```go
stopped, err := cfg.Store.SkillStopped(ctx, pin.Repository, name)
if err != nil {
	return loadError(ctx, name, err) // plan 1's `error` outcome
}
if stopped {
	if err := cfg.Store.RecordSkillLoad(ctx, runID, name, "stopped"); err != nil {
		return loadError(ctx, name, err)
	}
	cfg.Count(ctx, "load", "stopped")
	return textResult(skillStoppedText), nil
}
```

   Use plan 1's helper names for `pinUnavailable`, `loadError`, `textResult` and the counter (Task 1's table).

- [ ] **Step 4: Run the package's tests**

Run: `go test -race -count=1 ./internal/mcp`
Expected: PASS, plan 1's skill tests included.

- [ ] **Step 5: Commit**

```bash
git add internal/mcp/skills.go internal/mcp/skills_test.go
git commit -m "feat(mcp): refuse and unlist stopped skills at once"
```

---

### Task 5: The factory's catalogue route and its client

The tab lists every marked skill on the default branch, whatever its role and whether it was refused. Plan 1's pin route answers one role and is recorded as a run's pin, so it does not fit. **Decision: add `POST /v1/skills/catalogue`, read-only, built from the same reader and validator; it records nothing.**

**Files:**
- Modify: `internal/factory/api/skills.go`, `internal/factory/api/server.go` (route registration), `internal/factory/skillread/reader.go` (export `MarkedSkills` if plan 1 kept it unexported)
- Modify: `internal/mcp/skillsclient.go`
- Test: `internal/factory/api/skills_test.go`, `internal/mcp/skillsclient_test.go`

**Interfaces:**
- Consumes: `skillread.Reader` and `skills.ForRole` from plan 1.
- Produces:

```go
// in internal/skills (Kubernetes-free, shared by both sides)
type CatalogueEntry struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Roles       []string          `json:"roles"`
	Refusal     string            `json:"refusal,omitempty"`    // a validation refusal: offered to no role
	OverLimit   []string          `json:"overLimit,omitempty"`  // roles for which it falls past the 20 cap
	SkillMDSize int64             `json:"skillMDSize"`
	Files       []File            `json:"files"`                // every file but SKILL.md
	Source      map[string]string `json:"source,omitempty"`     // the github-* provenance keys, when present
}
type Catalogue struct {
	Commit string           `json:"commit"`
	Skills []CatalogueEntry `json:"skills"`
}
// factory route
//   POST /v1/skills/catalogue  {"repository": "owner/name"}  ->  skills.Catalogue
// broker client
func (c SkillsClient) Catalogue(ctx context.Context, repository string) (skills.Catalogue, error)
```

- [ ] **Step 1: Write the failing factory test**

In `internal/factory/api/skills_test.go`, beside plan 1's pin route tests, using plan 1's fake GitHub tree (`fakeSkillTree` or its plan 1 name) holding three skills: `chart-check` (roles `implementer tester`, valid), `big` (roles `implementer`, a 40 KiB `SKILL.md`), and `dev-only` (no `maku-roles`):

```go
func TestSkillCatalogue(t *testing.T) {
	srv := newSkillsTestServer(t, fakeSkillTree{
		".agents/skills/chart-check/SKILL.md":       skillMD("chart-check", "Check charts before handoff.", "implementer tester"),
		".agents/skills/chart-check/scripts/run.sh": "#!/bin/sh\ntask chart:check\n",
		".agents/skills/big/SKILL.md":               skillMD("big", "Too large.", "implementer") + strings.Repeat("x", 40<<10),
		".agents/skills/dev-only/SKILL.md":          skillMD("dev-only", "For people.", ""),
	})
	code, body := postSystem(t, srv, "/v1/skills/catalogue", `{"repository":"smana/maku"}`)
	if code != http.StatusOK {
		t.Fatalf("catalogue = %d %s", code, body)
	}
	var got skills.Catalogue
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Commit == "" || len(got.Skills) != 2 {
		t.Fatalf("catalogue = %+v, want the two marked skills only", got)
	}
	byName := map[string]skills.CatalogueEntry{}
	for _, e := range got.Skills {
		byName[e.Name] = e
	}
	cc := byName["chart-check"]
	if cc.Refusal != "" || len(cc.Roles) != 2 || len(cc.Files) != 1 || cc.Files[0].Path != "scripts/run.sh" {
		t.Fatalf("chart-check = %+v", cc)
	}
	if byName["big"].Refusal != "skill_md_too_large" {
		t.Fatalf("big = %+v, want refusal skill_md_too_large", byName["big"])
	}
	if strings.Contains(body, "task chart:check") {
		t.Fatal("the catalogue carries file contents")
	}
}

func TestSkillCatalogueRefusesHumans(t *testing.T) {
	srv := newSkillsTestServer(t, fakeSkillTree{})
	code, _ := postAs(t, srv, "/v1/skills/catalogue", `{"repository":"smana/maku"}`, humanToken("bob"))
	if code != http.StatusForbidden {
		t.Fatalf("human caller = %d, want 403", code)
	}
}
```

Use plan 1's helpers for the server, the system post and the human token; add any that are missing under these names.

- [ ] **Step 2: Run it to see it fail**

Run: `go test -race -count=1 ./internal/factory/api -run TestSkillCatalogue`
Expected: FAIL: 404 for the route.

- [ ] **Step 3: Implement the route**

Add `CatalogueEntry` and `Catalogue` to `internal/skills` (a new file `internal/skills/catalogue.go`, with `// Package` already declared by plan 1), and:

```go
// Catalogue builds the tab's view of every marked skill from the reader's entries: each one's
// roles and validation refusal, and the roles whose 20-skill cap it falls past. It reads no text.
func BuildCatalogue(commit string, marked []Entry) Catalogue {
	out := Catalogue{Commit: commit, Skills: make([]CatalogueEntry, 0, len(marked))}
	over := map[string][]string{}
	for _, role := range AcceptedRoles { // plan 1's ["implementer", "tester", "reviewer"]
		for _, e := range ForRole(marked, role) {
			if e.Refusal == "over_limit" {
				over[e.Name] = append(over[e.Name], role)
			}
		}
	}
	for _, e := range marked {
		ce := CatalogueEntry{Name: e.Name, Description: e.Description, Roles: e.Roles, OverLimit: over[e.Name], Source: e.Source}
		if e.Refusal != "over_limit" {
			ce.Refusal = e.Refusal
		}
		for _, f := range e.Manifest {
			if f.Path == "SKILL.md" {
				ce.SkillMDSize = f.Size
				continue
			}
			ce.Files = append(ce.Files, f)
		}
		out.Skills = append(out.Skills, ce)
	}
	return out
}
```

If plan 1's `Entry` has no `Source` field, add `Source map[string]string` to it and fill it in the reader from the frontmatter's `metadata` keys that start with `github-`; if its manifest leaves `SKILL.md` out, read `SkillMDSize` from plan 1's size field instead. Add a table test `TestBuildCatalogue` in `internal/skills/catalogue_test.go` with 21 skills marked `implementer` (the 21st by name gets `OverLimit: ["implementer"]` and no `Refusal`) and one `bad_roles` skill (keeps its refusal).

Then in `internal/factory/api/skills.go`:

```go
// skillCatalogue handles POST /v1/skills/catalogue: every marked skill on repository's default
// branch, validated, for the broker's Skills tab. System callers only, as the pin route; it
// records nothing and returns no file contents.
func (s *Server) skillCatalogue(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.skillRequest(w, r) // plan 1's shared decode, system-caller and fence check
	if !ok {
		return
	}
	commit, marked, err := s.Skills.MarkedSkills(r.Context(), repo)
	if err != nil {
		s.skillReadFailed(w, r, err) // plan 1's error mapping
		return
	}
	writeJSON(w, skills.BuildCatalogue(commit, marked))
}
```

and register `mux.HandleFunc("POST /v1/skills/catalogue", s.skillCatalogue)` next to plan 1's two routes. If plan 1 inlined the decode and checks in its pin handler, extract them into `skillRequest` first, unchanged.

- [ ] **Step 4: Write the failing client test, then the client**

`internal/mcp/skillsclient_test.go`:

```go
func TestSkillsClientCatalogue(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/skills/catalogue" || r.Header.Get("Authorization") != "Bearer factory-token" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"commit":"abc","skills":[{"name":"chart-check","description":"d","roles":["implementer"],"skillMDSize":10,"files":[]}]}`))
	}))
	defer ts.Close()
	c := SkillsClient{FactoryURL: ts.URL, TokenFile: writeToken(t, "factory-token"), HTTP: func() (*http.Client, error) { return ts.Client(), nil }}
	got, err := c.Catalogue(t.Context(), "smana/maku")
	if err != nil || got.Commit != "abc" || len(got.Skills) != 1 || got.Skills[0].Name != "chart-check" {
		t.Fatalf("Catalogue = (%+v, %v)", got, err)
	}
}
```

Implement `Catalogue` with plan 1's private post helper used by `Pin` (same token read at use, same bounded body read, same error wrapping):

```go
// Catalogue posts /v1/skills/catalogue: every marked skill on repository's default branch.
func (c SkillsClient) Catalogue(ctx context.Context, repository string) (skills.Catalogue, error) {
	var out skills.Catalogue
	if err := c.post(ctx, "/v1/skills/catalogue", map[string]string{"repository": repository}, &out); err != nil {
		return skills.Catalogue{}, fmt.Errorf("skills catalogue: %w", err)
	}
	return out, nil
}
```

- [ ] **Step 5: Run the tests**

Run: `go test -race -count=1 ./internal/skills ./internal/factory/api ./internal/mcp`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/skills internal/factory/api internal/factory/skillread internal/mcp/skillsclient.go internal/mcp/skillsclient_test.go
git commit -m "feat(factory): serve the default branch's skill catalogue"
```

---

### Task 6: The human API for skills

**Files:**
- Create: `internal/humanapi/skills.go`
- Modify: `internal/humanapi/server.go` (fields and routes), `internal/metrics/` (the stop counter), `internal/app/broker.go` (wiring)
- Test: `internal/humanapi/skills_test.go`, `internal/metrics/skills_test.go` (or plan 1's metrics test file)

**Interfaces:**
- Consumes: Task 2's and Task 3's store methods; Task 5's `SkillsClient.Catalogue` and plan 1's `SkillsClient.Text`; `Server.repoStanding`, `Server.principal`, `Server.readRoom`, `writeJSON`, `repositoryRE` from `internal/humanapi`.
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
	Catalogue(ctx context.Context, repository string) (skills.Catalogue, error)
	Text(ctx context.Context, repository, commit, name string) (string, error)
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
| `GET /api/skills/{owner}/{name}/{skill}` | `{"enabled":true,"repository":"…","commit":"…","viewer":{…},"skill":skillView,"text":"…","runs":[{"runID","roomID","role","commit","at"}],"history":[{"action","actor","reason","at"}],"links":{"file":"https://github.com/…/blob/<commit>/.agents/skills/<skill>/SKILL.md","history":"https://github.com/…/commits/HEAD/.agents/skills/<skill>"}}` |
| `POST /api/skills/{owner}/{name}/{skill}/actions` | body `{"action":"stop"\|"resume","reason":"…"}`; answer `{"skill":{"name","state","by","reason","updatedAt"}}` |
| `GET /api/rooms/{id}/skills` | `{"enabled":bool,"repository":"…","viewer":{…},"runs":[{"runID","role","commit","outcome","offered":[…],"refused":{…},"loaded":[…],"stoppedAfterLoad":[…],"at"}]}` |

`skillView`: `{"name","description","roles":[…],"state":"offered"|"refused"|"stopped","refusal":"…","overLimit":[…],"stoppedBy","stoppedAt","stopReason","source":{…},"skillMDSize","fileCount","files":[{"path","size"}],"offered":n,"loaded":n,"lastLoad":"…"|null,"neverLoaded":bool}`.

`enabled` is `false` when `Skills` or `SkillCatalogue` is nil (no `factoryURL`); every write route then answers `404 skills_disabled`.

- [ ] **Step 1: Write the failing tests**

`internal/humanapi/skills_test.go`, with a memory fake for each interface and the lessons' `setup`, `world`, `as` and `sendJSON` helpers (`bob` writes `Smana/maku`, `alice` reads it, `carol` is unlinked):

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

type memSkillCatalogue struct{ cat skills.Catalogue }

func (m memSkillCatalogue) Catalogue(context.Context, string) (skills.Catalogue, error) { return m.cat, nil }
func (m memSkillCatalogue) Text(context.Context, string, string, string) (string, error) {
	return "---\nname: chart-check\n---\nRun task chart:check.", nil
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
		if st != nil {
			if st.stops == nil {
				st.stops = map[string]store.SkillStop{}
			}
			if st.usage == nil {
				st.usage = map[string]store.SkillUsage{"idle": {Name: "idle", Offered: 25, FirstOffered: &old}}
			}
			s.Skills = st
			s.SkillCatalogue = memSkillCatalogue{cat: skills.Catalogue{Commit: "0123456789abcdef0123456789abcdef01234567", Skills: []skills.CatalogueEntry{
				{Name: "chart-check", Description: "Check charts.", Roles: []string{"implementer"}, SkillMDSize: 120},
				{Name: "idle", Description: "Never used.", Roles: []string{"tester"}, SkillMDSize: 80},
				{Name: "big", Description: "Too large.", Roles: []string{"implementer"}, Refusal: "skill_md_too_large"},
			}}}
		}
	})
}

func TestSkillsListJoinsGitAndBookkeeping(t *testing.T) {
	e := skillsSetup(t, &memSkillStore{})
	code, body := sendJSON(t, e, http.MethodGet, "/api/skills?repo=Smana/maku", as("alice", false), nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d %s", code, body)
	}
	var got struct {
		Enabled bool                          `json:"enabled"`
		Viewer  struct{ CanStop bool }        `json:"viewer"`
		Skills  []struct {
			Name        string `json:"name"`
			State       string `json:"state"`
			Refusal     string `json:"refusal"`
			Offered     int    `json:"offered"`
			NeverLoaded bool   `json:"neverLoaded"`
		} `json:"skills"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Viewer.CanStop || len(got.Skills) != 3 {
		t.Fatalf("list = %+v, want enabled, a reader cannot stop, three skills", got)
	}
	states := map[string]string{}
	for _, s := range got.Skills {
		states[s.Name] = s.State
		if s.Name == "idle" && (!s.NeverLoaded || s.Offered != 25) {
			t.Fatalf("idle = %+v, want neverLoaded and 25 offers", s)
		}
	}
	if states["chart-check"] != "offered" || states["big"] != "refused" {
		t.Fatalf("states = %v", states)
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
				var out struct{ Message string }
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
	code, body = sendJSON(t, off, http.MethodGet, "/api/skills?repo=Smana/maku", as("alice", false), nil)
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
		runs: []store.SkillLoadRun{{RunID: "aaaaaaaa", RoomID: "bbbbbbbb", Role: "implementer", Commit: "0123456"}},
		room: []store.RoomSkillRun{{RunID: "aaaaaaaa", Role: "implementer", Outcome: "pinned", Offered: []string{"chart-check"}, Loaded: []string{"chart-check"}, StoppedAfterLoad: []string{"chart-check"}}},
	}
	e := skillsSetup(t, st)
	code, body := sendJSON(t, e, http.MethodGet, "/api/skills/Smana/maku/chart-check", as("alice", false), nil)
	if code != http.StatusOK || !strings.Contains(body, "Run task chart:check.") || !strings.Contains(body, `"roomID":"bbbbbbbb"`) ||
		!strings.Contains(body, "/blob/0123456789abcdef0123456789abcdef01234567/.agents/skills/chart-check/SKILL.md") {
		t.Fatalf("detail = %d %s", code, body)
	}
	code, _ = sendJSON(t, e, http.MethodGet, "/api/skills/Smana/maku/not-there", as("alice", false), nil)
	if code != http.StatusNotFound {
		t.Fatalf("absent detail = %d, want 404", code)
	}
	roomID := e.seedRoom(t, "Smana/maku") // the room helper the lessons' room tests use
	code, body = sendJSON(t, e, http.MethodGet, "/api/rooms/"+roomID+"/skills", as("alice", false), nil)
	if code != http.StatusOK || !strings.Contains(body, `"stoppedAfterLoad":["chart-check"]`) {
		t.Fatalf("room skills = %d %s", code, body)
	}
}
```

Replace `e.seedRoom` with the helper `TestRoomLessonsMarksUnavailable` uses to give `alice` a readable room on `Smana/maku`.

Add to the metrics tests:

```go
func TestSkillStopActionIsClosed(t *testing.T) {
	set, reader := newTestSet(t) // the helper the package's tests use
	set.SkillStopAction(t.Context(), "stop")
	set.SkillStopAction(t.Context(), "drop table") // not in the closed set
	got := collect(t, reader, "rooms_skill_stop_actions_total")
	if got[`action="stop"`] != 1 || got[`action="other"`] != 1 {
		t.Fatalf("rooms_skill_stop_actions_total = %v", got)
	}
}
```

(Use the package's existing collection helper and its closed-set fallback value; if it is not `other`, assert that value.)

- [ ] **Step 2: Run them to see them fail**

Run: `go test -race -count=1 ./internal/humanapi -run 'TestSkill' ./internal/metrics -run TestSkillStopAction`
Expected: FAIL to compile, `s.Skills undefined`.

- [ ] **Step 3: Write the metric**

In the metrics file plan 1 used for skills, next to `SkillLoad`:

```go
var skillStopActions = []string{"stop", "resume"}

// SkillStopAction counts one stop or resume of a run skill. No skill or repository label.
func (s *Set) SkillStopAction(ctx context.Context, action string) {
	s.skillStopActions.Add(ctx, 1, metric.WithAttributes(attribute.String("action", closed(skillStopActions, action))))
}
```

and in `New`, beside plan 1's skill counters:

```go
s.skillStopActions, err = meter.Int64Counter("rooms_skill_stop_actions_total",
	metric.WithDescription("Run skill stops and resumes, by action."))
check(err)
```

with `skillStopActions metric.Int64Counter` in `Set`.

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
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

const maxSkillLoadRuns = 50

var skillNameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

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

// SkillCatalogue reads the default branch's skills through the factory; mcp.SkillsClient implements it.
type SkillCatalogue interface {
	Catalogue(ctx context.Context, repository string) (skills.Catalogue, error)
	Text(ctx context.Context, repository, commit, name string) (string, error)
}

type skillViewer struct {
	CanStop   bool `json:"canStop"`
	CanResume bool `json:"canResume"`
}

type skillFileView struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type skillView struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Roles       []string          `json:"roles"`
	State       string            `json:"state"`
	Refusal     string            `json:"refusal,omitempty"`
	OverLimit   []string          `json:"overLimit,omitempty"`
	StoppedBy   string            `json:"stoppedBy,omitempty"`
	StoppedAt   *time.Time        `json:"stoppedAt,omitempty"`
	StopReason  string            `json:"stopReason,omitempty"`
	Source      map[string]string `json:"source,omitempty"`
	SkillMDSize int64             `json:"skillMDSize"`
	FileCount   int               `json:"fileCount"`
	Files       []skillFileView   `json:"files"`
	Offered     int               `json:"offered"`
	Loaded      int               `json:"loaded"`
	LastLoad    *time.Time        `json:"lastLoad"`
	NeverLoaded bool              `json:"neverLoaded"`
}

func (s *Server) skillsEnabled() bool { return s.Skills != nil && s.SkillCatalogue != nil }

func skillViewFor(e skills.CatalogueEntry, stop *store.SkillStop, u store.SkillUsage, now time.Time) skillView {
	v := skillView{Name: e.Name, Description: e.Description, Roles: e.Roles, State: "offered", OverLimit: e.OverLimit,
		Source: e.Source, SkillMDSize: e.SkillMDSize, FileCount: len(e.Files) + 1, Files: []skillFileView{},
		Offered: u.Offered, Loaded: u.Loaded, LastLoad: u.LastLoad, NeverLoaded: store.NeverLoaded(u, now)}
	for _, f := range e.Files {
		v.Files = append(v.Files, skillFileView{Path: f.Path, Size: f.Size})
	}
	if e.Refusal != "" {
		v.State, v.Refusal = "refused", e.Refusal
	}
	if stop != nil {
		at := stop.UpdatedAt
		v.State, v.StoppedBy, v.StoppedAt, v.StopReason = "stopped", stop.By, &at, stop.Reason
	}
	return v
}

// skillReadAccess resolves the repository from ?repo= or the path and checks the caller reads it.
// It writes the refusal and returns ok=false when it does not.
func (s *Server) skillStanding(w http.ResponseWriter, r *http.Request, p authn.Principal, repo string) (viewer skillViewer, login string, ok bool) {
	if len(repo) > 140 || !repositoryRE.MatchString(repo) {
		writeLessonError(w, http.StatusBadRequest, "bad_repository", "Specify the repository as owner/name.")
		return skillViewer{}, "", false
	}
	read, write, login, err := s.repoStanding(r.Context(), p, repo)
	switch {
	case err != nil:
		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
		return skillViewer{}, "", false
	case !read:
		writeLessonError(w, http.StatusForbidden, "not_permitted", fmt.Sprintf("You need read access to %s to see its skills.", repo))
		return skillViewer{}, "", false
	}
	return skillViewer{CanStop: write, CanResume: write}, login, true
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
	viewer, _, ok := s.skillStanding(w, r, p, repo)
	if !ok {
		return
	}
	cat, stops, usage, ok := s.skillState(w, r, repo)
	if !ok {
		return
	}
	now := s.now()
	views := make([]skillView, 0, len(cat.Skills))
	for _, e := range cat.Skills {
		var stop *store.SkillStop
		if st, found := stops[e.Name]; found {
			stop = &st
		}
		views = append(views, skillViewFor(e, stop, usage[e.Name], now))
	}
	sort.Slice(views, func(i, j int) bool { return views[i].Name < views[j].Name })
	writeJSON(w, map[string]any{"enabled": true, "repository": repo, "commit": cat.Commit, "viewer": viewer, "skills": views})
}

func (s *Server) skillState(w http.ResponseWriter, r *http.Request, repo string) (skills.Catalogue, map[string]store.SkillStop, map[string]store.SkillUsage, bool) {
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	cat, err := s.SkillCatalogue.Catalogue(ctx, repo)
	if err != nil {
		s.log().Warn("skill catalogue failed", "repository", repo, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The repository's skills could not be read from GitHub right now; retry in a moment.")
		return skills.Catalogue{}, nil, nil, false
	}
	stops, err := s.Skills.StoppedSkills(ctx, repo)
	if err != nil {
		s.log().Warn("stopped skills failed", "repository", repo, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skills' state could not be read right now; retry in a moment.")
		return skills.Catalogue{}, nil, nil, false
	}
	usage, err := s.Skills.SkillUsage(ctx, repo)
	if err != nil {
		s.log().Warn("skill usage failed", "repository", repo, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skills' use could not be read right now; retry in a moment.")
		return skills.Catalogue{}, nil, nil, false
	}
	return cat, stops, usage, true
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
	if !skillNameRE.MatchString(name) {
		writeLessonError(w, http.StatusBadRequest, "bad_skill", "Specify a skill by its directory name.")
		return
	}
	viewer, _, ok := s.skillStanding(w, r, p, repo)
	if !ok {
		return
	}
	cat, stops, usage, ok := s.skillState(w, r, repo)
	if !ok {
		return
	}
	var entry *skills.CatalogueEntry
	for i := range cat.Skills {
		if cat.Skills[i].Name == name {
			entry = &cat.Skills[i]
		}
	}
	if entry == nil {
		writeLessonError(w, http.StatusNotFound, "no_skill", fmt.Sprintf("%s has no run skill named %s on its default branch.", repo, name))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	text, err := s.SkillCatalogue.Text(ctx, repo, cat.Commit, name)
	if err != nil {
		s.log().Warn("skill text failed", "repository", repo, "skill", name, "err", err)
		writeLessonError(w, http.StatusServiceUnavailable, "skills_unavailable", "The skill's text could not be read from GitHub right now; retry in a moment.")
		return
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
	var stop *store.SkillStop
	if st, found := stops[name]; found {
		stop = &st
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
	writeJSON(w, map[string]any{
		"enabled": true, "repository": repo, "commit": cat.Commit, "viewer": viewer,
		"skill": skillViewFor(*entry, stop, usage[name], s.now()), "text": text, "runs": rv, "history": hv,
		"links": map[string]string{
			"file":    base + "/blob/" + cat.Commit + "/.agents/skills/" + name + "/SKILL.md",
			"history": base + "/commits/HEAD/.agents/skills/" + name,
		},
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
	if len(repo) > 140 || !repositoryRE.MatchString(repo) || !skillNameRE.MatchString(name) {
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
	viewer := skillViewer{}
	if repo := room.Spec.Repository; repo != "" {
		if _, write, _, err := s.repoStanding(ctx, p, repo); err == nil {
			viewer = skillViewer{CanStop: write, CanResume: write}
		}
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
	writeJSON(w, map[string]any{"enabled": true, "repository": room.Spec.Repository, "viewer": viewer, "runs": out})
}
```

Notes for the implementer:
- Every message ends with what to do. Add the five new messages to `TestErrorsAreSentences`' list if that test enumerates routes.

In `internal/humanapi/server.go`, add the two fields after `LessonRedactor` with doc comments, and the routes after the lessons' ones:

```go
mux.HandleFunc("GET /api/skills", s.listSkills)
mux.HandleFunc("GET /api/skills/{owner}/{name}/{skill}", s.skillDetail)
mux.HandleFunc("POST /api/skills/{owner}/{name}/{skill}/actions", s.actOnSkill)
mux.HandleFunc("GET /api/rooms/{id}/skills", s.roomSkills)
```

- [ ] **Step 5: Wire it in the broker**

In `internal/app/broker.go`, after the lessons' block:

```go
if cfg.FactoryURL != "" && cfg.ForgeReadTokenFile() != "" { // the token plan 1's skill tools post with
	f := runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}
	humans.Skills = st
	humans.SkillCatalogue = mcp.SkillsClient{FactoryURL: cfg.FactoryURL, TokenFile: cfg.ForgeReadTokenFile(), HTTP: f.HTTPClient}
}
```

Use the exact condition and token plan 1 uses to build `SkillTools` in `internal/app/mcp.go`, so the tab is on exactly when runs get skills.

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
- Consumes: Task 6's JSON; `api` from `./api`, `el`, `button` from `./controls`, `SignInRequired` from `./api`.
- Produces:

```ts
// skills-api.ts
export interface SkillView { name: string; description: string; roles: string[]; state: "offered" | "refused" | "stopped";
  refusal?: string; overLimit?: string[]; stoppedBy?: string; stoppedAt?: string; stopReason?: string;
  source?: Record<string, string>; skillMDSize: number; fileCount: number; files: { path: string; size: number }[];
  offered: number; loaded: number; lastLoad: string | null; neverLoaded: boolean; }
export interface SkillViewer { canStop: boolean; canResume: boolean }
export interface SkillsResponse { enabled: boolean; repository?: string; commit?: string; viewer?: SkillViewer; skills?: SkillView[] }
export interface SkillDetailResponse { enabled: boolean; repository: string; commit: string; viewer: SkillViewer; skill: SkillView;
  text: string; runs: { runID: string; roomID: string; role: string; commit: string; at: string }[];
  history: { action: string; actor: string; reason: string; at: string }[]; links: { file: string; history: string } }
export interface RoomSkillRun { runID: string; role: string; commit: string; outcome: string; offered: string[];
  refused: Record<string, string>; loaded: string[]; stoppedAfterLoad: string[]; at: string }
export interface RoomSkillsResponse { enabled: boolean; repository?: string; viewer?: SkillViewer; runs?: RoomSkillRun[] }
export function fetchSkills(repo: string, get?: typeof fetch): Promise<SkillsResponse>
export function fetchSkill(repo: string, name: string, get?: typeof fetch): Promise<SkillDetailResponse>
export function actOnSkill(repo: string, name: string, action: "stop" | "resume", reason: string, get?: typeof fetch): Promise<void>
export function fetchRoomSkills(roomID: string, get?: typeof fetch): Promise<RoomSkillsResponse>
// skills.ts
export async function renderSkillsTab(host: HTMLElement, repo: string, get: typeof fetch,
  setNotice: (msg: string, tone?: "ok" | "bad" | "") => void, skill?: string): Promise<void>
```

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
  skillMDSize: 1200, fileCount: 2, files: [{ path: "scripts/run.sh", size: 40 }],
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
    expect(app.textContent).not.toMatch(/success|cost|verdict/i);
    expect(app.querySelector('button[data-act="stop-skill"]')).toBeNull();
  });

  it("shows a refused skill's rule and a stopped skill's who, when and why", async () => {
    const get = fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, skills: [
      skill({ name: "big", state: "refused", refusal: "skill_md_too_large" }),
      skill({ name: "chart-check", state: "stopped", stoppedBy: "bob", stoppedAt: "2026-12-21T09:00:00Z", stopReason: "<b>wrong</b> target" }),
    ] });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");

    expect(app.textContent).toContain("Not offered: SKILL.md is over 32 KiB");
    expect(app.textContent).toContain("Stopped by bob");
    expect(app.querySelector("b")).toBeNull(); // the reason is text, not HTML
    expect(app.textContent).toContain("<b>wrong</b> target");
    expect(app.querySelector('button[data-act="resume-skill"]')).not.toBeNull();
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

Add to `web/test/lessons.test.ts`:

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

/* the interfaces of the Interfaces block above, exported verbatim */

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

- [ ] **Step 4: Write `skills.ts`**

```ts
// SPDX-License-Identifier: Apache-2.0

// The Skills tab of /learning: the default branch's run skills with what runs were offered and
// loaded, a skill's detail, and the maintainer's stop. It shows no outcome, cost or verdict
// (spec D13), and no editor (D17). Every untrusted string enters the DOM as text.

import { SignInRequired } from "./api";
import { el } from "./controls";
import { actOnSkill, fetchSkill, fetchSkills, type SkillView, type SkillViewer } from "./skills-api";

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
};

const fmtTime = (iso: string) => new Date(iso).toLocaleString();

function stateLine(s: SkillView): HTMLElement {
  if (s.state === "refused") return el("p", { className: "skill-state", textContent: `Not offered: ${REFUSALS[s.refusal ?? ""] ?? s.refusal ?? "refused"}.` });
  if (s.state === "stopped") {
    return el("p", { className: "skill-state", textContent: `Stopped by ${s.stoppedBy ?? "a maintainer"}${s.stoppedAt ? ` on ${fmtTime(s.stoppedAt)}` : ""}: ${s.stopReason ?? ""}` });
  }
  const over = s.overLimit?.length ? ` Not offered to ${s.overLimit.join(", ")}: over the 20-skill limit.` : "";
  return el("p", { className: "skill-state", textContent: `Offered to ${s.roles.join(", ")}.${over}` });
}

function counts(s: SkillView): HTMLElement {
  const p = el("p", { className: "skill-counts", textContent:
    `Offered ${s.offered} · Loaded ${s.loaded} · Last load ${s.lastLoad ? fmtTime(s.lastLoad) : "never"} · ${s.skillMDSize} bytes, ${s.fileCount} files` });
  return p;
}

function stopControls(repo: string, s: SkillView, viewer: SkillViewer, get: typeof fetch,
  setNotice: (m: string, t?: "ok" | "bad" | "") => void, reload: () => void): HTMLElement | null {
  const box = el("div", { className: "skill-actions" });
  if (s.state === "stopped" && viewer.canResume) {
    const b = el("button", { type: "button", textContent: "Resume" });
    b.dataset.act = "resume-skill";
    b.onclick = () => {
      b.disabled = true;
      actOnSkill(repo, s.name, "resume", "", get)
        .then(() => { setNotice(`${s.name} resumed: runs list it again from now.`, "ok"); reload(); })
        .catch((err: unknown) => { b.disabled = false; if (!(err instanceof SignInRequired)) setNotice(err instanceof Error ? err.message : String(err), "bad"); });
    };
    box.append(b);
  } else if (s.state !== "stopped" && viewer.canStop) {
    const b = el("button", { type: "button", textContent: "Stop" });
    b.dataset.act = "stop-skill";
    b.onclick = () => {
      const form = el("form", { className: "skill-stop-form" });
      form.dataset.act = "stop-skill-reason";
      const reason = el("textarea", { name: "reason", rows: 2, maxLength: 500, required: true,
        placeholder: "Why stop it? Shown to everyone who sees it stopped." });
      reason.setAttribute("aria-label", "Reason");
      const go = el("button", { type: "submit", className: "primary", textContent: "Stop now" });
      form.append(reason, go);
      form.onsubmit = (ev) => {
        ev.preventDefault();
        if (!reason.value.trim()) { setNotice("Give a reason for stopping the skill.", "bad"); return; }
        go.disabled = true;
        actOnSkill(repo, s.name, "stop", reason.value.trim(), get)
          .then(() => { setNotice(`${s.name} stopped: no run can load it from now.`, "ok"); reload(); })
          .catch((err: unknown) => { go.disabled = false; if (!(err instanceof SignInRequired)) setNotice(err instanceof Error ? err.message : String(err), "bad"); });
      };
      box.replaceChildren(form);
      reason.focus();
    };
    box.append(b);
  }
  return box.childElementCount > 0 ? box : null;
}

function skillLink(repo: string, name: string): string {
  return `/learning?${new URLSearchParams({ repo, tab: "skills", skill: name })}`;
}

export async function renderSkillsTab(host: HTMLElement, repo: string, get: typeof fetch,
  setNotice: (msg: string, tone?: "ok" | "bad" | "") => void, skill?: string): Promise<void> {
  const reload = () => void renderSkillsTab(host, repo, get, setNotice, skill);
  try {
    if (skill) {
      const d = await fetchSkill(repo, skill, get);
      const back = el("a", { href: `/learning?${new URLSearchParams({ repo, tab: "skills" })}`, textContent: "All skills" });
      const head = el("h2", { textContent: d.skill.name });
      const text = el("pre", { className: "skill-text", textContent: d.text });
      const edit = el("a", { href: d.links.file, textContent: "Edit on GitHub", rel: "noopener noreferrer", target: "_blank" });
      edit.dataset.act = "edit-on-github";
      const hist = el("a", { href: d.links.history, textContent: "History on GitHub", rel: "noopener noreferrer", target: "_blank" });
      const files = el("ul", { className: "skill-files" });
      for (const f of d.skill.files) files.append(el("li", { textContent: `${f.path} (${f.size} bytes)` }));
      const runs = el("ul", { className: "skill-runs" });
      for (const r of d.runs) {
        const li = el("li", {});
        li.append(el("a", { href: `/r/${r.roomID}`, textContent: `Run ${r.runID}` }), ` · ${r.role} · ${fmtTime(r.at)}`);
        runs.append(li);
      }
      if (d.runs.length === 0) runs.append(el("li", { textContent: "No run has loaded it yet." }));
      const history = el("ul", { className: "skill-history" });
      for (const h of d.history) history.append(el("li", { textContent: `${h.action} by ${h.actor} on ${fmtTime(h.at)}${h.reason ? `: ${h.reason}` : ""}` }));
      const nodes: Node[] = [back, head, el("p", { textContent: d.skill.description }), stateLine(d.skill), counts(d.skill)];
      const ctl = stopControls(repo, d.skill, d.viewer, get, setNotice, reload);
      if (ctl) nodes.push(ctl);
      nodes.push(el("p", {}), edit, document.createTextNode(" · "), hist, text,
        el("h3", { textContent: "Files" }), files, el("h3", { textContent: "Runs that loaded it" }), runs);
      if (d.history.length) nodes.push(el("h3", { textContent: "Stops and resumes" }), history);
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
    const ul = el("div", { className: "skills-list" });
    for (const s of list) {
      const row = el("section", { className: "skill-row" });
      const title = el("h3", {});
      title.append(el("a", { href: skillLink(repo, s.name), textContent: s.name }));
      row.append(title, el("p", { textContent: s.description }), stateLine(s), counts(s));
      if (s.neverLoaded) row.append(el("span", { className: "skill-flag", textContent: "Never loaded" }));
      if (s.source?.["github-repo"]) row.append(el("p", { className: "skill-source", textContent: `Imported from ${s.source["github-repo"]} at ${(s.source["github-tree-sha"] ?? "").slice(0, 7)}` }));
      const ctl = stopControls(repo, s, viewer, get, setNotice, reload);
      if (ctl) row.append(ctl);
      ul.append(row);
    }
    host.replaceChildren(ul);
  } catch (err) {
    host.replaceChildren();
    if (!(err instanceof SignInRequired)) setNotice(err instanceof Error ? err.message : String(err), "bad");
  }
}
```

If `el` in `./controls` does not accept `rel`, `target`, `rows`, `maxLength` or `required` as properties, set them with `setAttribute` after creation, as `lessons.ts` does where needed.

- [ ] **Step 5: Add the tab strip to `lessons.ts`**

In `mountLessonsPage`, after `currentState` is read:

```ts
let currentTab = params.get("tab") === "skills" ? "skills" : "lessons";
const currentSkill = (params.get("skill") ?? "").trim();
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

Insert `tabs` before `controls` in `main.append(...)`, call `renderTabs()` after `populateRepos` and in `repoSelect.onchange` and `manualForm.onsubmit`. Hide `stateSelect`'s label when `currentTab === "skills"`. At the top of `load`:

```ts
if (currentTab === "skills") {
  content.replaceChildren(renderLessonsSkeleton(3));
  if (!preserveNotice) setNotice("");
  await renderSkillsTab(content, currentRepo, get, (m, t = "") => setNotice(m, t), currentSkill || undefined);
  return;
}
```

and in the initial block, when `currentTab === "skills"`, `populateRepos(await fetchLessonRepositories(get)); renderTabs(); await load(); return;` before the lessons' parallel fetch. Keep `repoSelect.onchange` clearing `skill` (a different repository has different skills): `history.replaceState` is not needed; reload the tab list.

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

**Files:**
- Create: `web/src/room-skills.ts`
- Modify: `web/src/room.ts`
- Test: `web/test/room-skills.test.ts`
- Modify: `internal/humanapi/ui/dist/` (rebuilt)

**Interfaces:**
- Consumes: Task 7's `fetchRoomSkills`, `actOnSkill`, `RoomSkillsResponse`.
- Produces: `export function mountRoomSkills(host: HTMLElement, roomID: string, get?: typeof fetch): { refresh(): Promise<void> }`.

- [ ] **Step 1: Write the failing test**

```ts
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { mountRoomSkills } from "../src/room-skills";

const resp = (b: unknown) => new Response(JSON.stringify(b), { status: 200, headers: { "Content-Type": "application/json" } });

describe("mountRoomSkills", () => {
  it("lists each run's offered and loaded skills, refusals, and the later-stopped flag", async () => {
    const get = vi.fn(async () => resp({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, runs: [{
      runID: "aaaaaaaa", role: "implementer", commit: "0123456789", outcome: "pinned", offered: ["chart-check", "release"],
      refused: { big: "skill_md_too_large" }, loaded: ["chart-check"], stoppedAfterLoad: ["chart-check"], at: "2026-12-20T10:00:00Z" }] }));
    const host = document.createElement("div");
    await mountRoomSkills(host, "bbbbbbbb", get as unknown as typeof fetch).refresh();

    expect(host.textContent).toContain("Run aaaaaaaa · implementer · commit 0123456");
    expect(host.textContent).toContain("Loaded: chart-check");
    expect(host.textContent).toContain("Offered, not loaded: release");
    expect(host.textContent).toContain("Not offered: big");
    expect(host.textContent).toContain("loaded a skill that was later stopped");
    expect(host.querySelector('button[data-act="stop-skill"]')).not.toBeNull(); // "release" can still be stopped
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
// and a flag when a loaded skill was stopped afterwards. Writers can stop a skill from here, with a
// reason. Every untrusted string enters the DOM as text.

import { SignInRequired } from "./api";
import { el } from "./controls";
import { actOnSkill, fetchRoomSkills, type RoomSkillsResponse } from "./skills-api";

export function mountRoomSkills(host: HTMLElement, roomID: string, get: typeof fetch = fetch): { refresh(): Promise<void> } {
  let seq = 0;
  const render = (data: RoomSkillsResponse, refresh: () => Promise<void>) => {
    const runs = data.runs ?? [];
    if (!data.enabled || runs.length === 0) { host.replaceChildren(); return; }
    const box = el("section", { className: "room-skills" });
    box.append(el("h3", { textContent: "Skills" }));
    const notice = el("p", { className: "room-skills-notice" });
    notice.setAttribute("aria-live", "polite");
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
      if (data.viewer?.canStop && data.repository) {
        for (const n of r.offered.filter((x) => !r.stoppedAfterLoad.includes(x))) {
          const b = el("button", { type: "button", textContent: `Stop ${n}` });
          b.dataset.act = "stop-skill";
          b.onclick = () => {
            const reason = window.prompt(`Why stop ${n}? Shown to everyone who sees it stopped.`)?.trim();
            if (!reason) return;
            b.disabled = true;
            actOnSkill(data.repository!, n, "stop", reason, get)
              .then(() => { notice.textContent = `${n} stopped: no run can load it from now.`; return refresh(); })
              .catch((err: unknown) => { b.disabled = false; if (!(err instanceof SignInRequired)) notice.textContent = err instanceof Error ? err.message : String(err); });
          };
          item.append(b);
        }
      }
      box.append(item);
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

In `web/src/room.ts`, next to `lessonsBlock`: create `const skillsBlock = document.createElement("div");`, append it after `lessonsBlock` in `lead.append(...)`, mount with `const roomSkills = mountRoomSkills(skillsBlock, id, o.get);`, and call `void roomSkills.refresh();` beside `void roomLessons.refresh();` in `loadSummary`.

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
- Modify: `internal/app/maku_lessons.go` (dispatch), `internal/app/maku.go` (usage)
- Test: `internal/maku/skills_test.go`, `internal/app/maku_skills_test.go`

**Interfaces:**
- Consumes: Task 6's JSON; `Client.header`, `Client.HC`, `httpx.ReadBody`, `maxRoomsBody`, `ValidRepository`, `SafeText`, `readLessonError` in `internal/maku`; `resolveLessonRepo`, `flags`, `writeRawJSON`, `makuTimeout` in `internal/app`.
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

`internal/app/maku_skills_test.go`, with a broker fake in the style of `newFakeLessonBroker`:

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
	srv   *httptest.Server
	mu    sync.Mutex
	paths []string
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
		{"list shows offered, loaded, last load and the flag", []string{"learning", "skills", "--repo", "o/n"},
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

If `lessonApp` cannot take a broker built elsewhere, give it the server URL and client instead, or add `skillApp(t, b)` built the same way.

`internal/maku/skills_test.go`: one `httptest.NewTLSServer` case per client method asserting the method, path escaping (`o/n` and a name), the JSON body, and that a `403 {"code":"not_permitted","message":"…"}` comes back as a `*LessonError` with that message.

- [ ] **Step 2: Run them to see them fail**

Run: `go test -race -count=1 ./internal/maku ./internal/app -run 'Skill'`
Expected: FAIL: `learning: unknown subcommand "skills"`.

- [ ] **Step 3: Write the client**

`internal/maku/skills.go`, one function per route, in the shape of `ActOnLesson` (validate repository with `ValidRepository` and the name against `^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`, build the path with `url.PathEscape`, `c.header(ctx)`, `c.HC.Do`, non-200 through `readLessonError("learning skill …", resp)`, body through `httpx.ReadBody(resp.Body, maxRoomsBody)`):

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
	"regexp"
	"strings"
	"time"

	"github.com/Smana/maku/internal/httpx"
)

var skillNameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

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
	var body *bytes.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, body)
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
	if name != "" && !skillNameRE.MatchString(name) {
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
	_, _ = fmt.Fprintln(tw, "SKILL\tSTATE\tOFFERED\tLOADED\tLAST LOAD\t")
	for _, s := range l.Skills {
		state := s.State
		switch {
		case s.State == "stopped":
			state = "stopped by " + s.StoppedBy + ": " + s.StopReason
		case s.State == "refused":
			state = "refused: " + s.Refusal
		case s.NeverLoaded:
			state = "offered, never loaded"
		}
		last := "never"
		if s.LastLoad != nil {
			last = s.LastLoad.Format(time.DateOnly)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\toffered %d\tloaded %d\t%s\t\n",
			maku.SafeText(s.Name), maku.SafeText(state), s.Offered, s.Loaded, last)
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
			Skill struct{ Name, State string } `json:"skill"`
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
		Links struct{ File string } `json:"links"`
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

`maku.SafeText` strips control characters from untrusted text; if it also folds newlines, print `d.Text` line by line through it instead so the skill keeps its lines.

In `learning`'s switch add:

```go
case "skills":
	return r.learningSkills(ctx, c, rest)
case "skill":
	return r.learningSkill(ctx, c, rest)
```

update `learningUsage` to `"usage: maku learning <teach|list|show|edit|stop|resume|codify|skills|skill> ..."`, and add the two usage lines of the Interfaces block to `makuUsage` in `internal/app/maku.go` after `learning codify`.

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
- Modify: `website/content/docs/use/learning.md` (or the skills page plan 1 created; extend that one if it exists, and link it from here)
- Modify: `website/content/docs/reference/learning.md`, `website/content/docs/use/web-ui.md`, `website/content/docs/use/cli.md`, `website/content/docs/status.md`

- [ ] **Step 1: Write the "Skills" section**

Add to the use page, after plan 1's section on how runs get skills (or as `## See and stop run skills` if plan 1 wrote a separate page), in the docs' plain style:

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
| Not offered: … | The rule the skill breaks, such as `SKILL.md is over 32 KiB` |

The tab shows no success rate and no cost per skill: a skill loads on the tasks that need it, so
those numbers compare different work. Open a run from a skill's page to see that run's own result.

To stop a skill, choose **Stop** and give a reason. From that moment no run can load it, runs
already in progress included, and new runs no longer list it. A run that loaded it before the stop
keeps the text it loaded; its room says so, and you can cancel that run. The skill's files stay in
the repository: remove them with a pull request. **Resume** lifts the stop. A stop never expires.

From the CLI:

    maku learning skills --repo owner/name
    maku learning skill chart-check stop --reason "Runs the wrong target." --repo owner/name
    maku learning skill chart-check resume --repo owner/name
```

- [ ] **Step 2: Update the reference and the other pages**

In `reference/learning.md`, add rows for the four routes (method, path, who may call, answer), the two tables (`skill_stops`, `skill_stop_actions`: columns, grants, append-only), the factory route `POST /v1/skills/catalogue` (system callers only, no file contents) and the metric `maku_rooms_skill_stop_actions_total{action}`. In `web-ui.md`, mention the Skills tab and the room's Skills section. In `cli.md`, the two commands. In `status.md`, mark the Skills tab and the stop as built on the plan 2 branch, not released (D21: no release before plan 2's trial passes).

- [ ] **Step 3: Run the whole gate**

Run: `task check`
Expected: exit 0. Fix the `docs` step's findings (dead links, banned words) and the `names` step's if any.

- [ ] **Step 4: Commit**

```bash
git add website/content/docs
git commit -m "docs(learning): document the Skills tab and the skill stop"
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

| Step | Expect | Seen |
|---|---|---|
| Open Learning → Skills | trial 1's skill with offered and loaded counts matching trial 1's runs, its last load, no outcome or cost | |
| Open the skill | its text, its script listed, trial 1's loading runs as room links, "Edit on GitHub" | |
| Start a task the skill fits; stop the skill (with a reason) before the run loads it | the run's `skill_load` answers "stopped by a maintainer"; the room's Skills section shows it offered, not loaded | |
| Start a second task the skill fits | the rules text lists no skill; the room shows it not offered (`stopped`) | |
| Stop a skill after a run has loaded it | that room shows "loaded a skill that was later stopped"; the run continues | |
| Resume | the tab shows it offered; the next run lists it | |
| `maku learning skills` and `maku learning skill <name>` | the same counts and text as the page | |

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

**Spec coverage.** The stop table: unit, who, gestures (tab, room, CLI), route and required reason, effect on `skill_load` and `skill_list`, runs that already loaded it, no expiry, keyed by name, the stated limit (Tasks 2, 4, 6, 7, 8, 9, 10). Storage rows for `skill_stops` and `skill_stop_actions` with their grants (Task 2). Room skills panel (Tasks 3, 6, 8). The tab's columns, the flag, the detail view and its links, the writers' actions (Tasks 3, 5, 6, 7). CLI rows (Task 9). The stop metric (Task 6). Delivery: plan 2's trial and the go recorded (Task 11); no release before it (Task 10's status note). "Request a skill", "Import from GitHub" and "Propose removal" buttons are plans 3 and 4, as the spec's Skills tab section says; this plan adds none of them.

**Placeholder scan.** The places where this plan must name plan 1's helpers are routed through Task 1's table rather than guessed silently; each such step says which name to substitute.

**Type consistency.** `store.SkillStop`, `SkillStopAction`, `SkillUsage`, `SkillLoadRun`, `RoomSkillRun` are defined in Tasks 2 and 3 and used with the same fields in Tasks 4 and 6. `skills.Catalogue` and `CatalogueEntry` (Task 5) are what `SkillCatalogue.Catalogue` returns (Task 6). The JSON keys of Task 6 match the TypeScript interfaces (Task 7) and `maku.SkillItem` tags (Task 9).

**Spec decision made here.** The tab's list needs every marked skill whatever its role, which plan 1's per-role, recorded pin route cannot give. This plan adds a read-only `POST /v1/skills/catalogue` (Task 5) rather than calling the pin route three times, so no fake pins are recorded and refused skills are visible.
