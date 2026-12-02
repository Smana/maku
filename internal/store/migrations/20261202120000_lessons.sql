-- Repository-scoped lessons taught by maintainers, versioned, audited, and recalled
-- into implementer and reviewer briefs. Applied by Atlas as rooms_owner.

CREATE TABLE lessons (
  repository         text        NOT NULL CHECK (repository = lower(repository) AND length(repository) BETWEEN 3 AND 201),
  number             integer     NOT NULL CHECK (number >= 1),
  state              text        NOT NULL CHECK (state IN ('active', 'proposed', 'stopped', 'suspended', 'dormant', 'codified', 'dismissed')),
  state_at           timestamptz NOT NULL DEFAULT now(),
  data_class         text        NOT NULL CHECK (data_class IN ('public', 'internal')),
  origin             text        NOT NULL CHECK (origin IN ('taught', 'proposed')),
  current_version    integer     NOT NULL DEFAULT 1 CHECK (current_version >= 1),
  class              text        NOT NULL DEFAULT '',
  paths              text[]      NOT NULL DEFAULT '{}',
  recall_count       integer     NOT NULL DEFAULT 0 CHECK (recall_count >= 0),
  first_recalled_at  timestamptz,
  last_recalled_at   timestamptz,
  not_relevant_count integer     NOT NULL DEFAULT 0 CHECK (not_relevant_count >= 0),
  vote_epoch         integer     NOT NULL DEFAULT 0 CHECK (vote_epoch >= 0),
  codify_pr          integer     CHECK (codify_pr >= 1),
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (repository, number)
);
CREATE INDEX lessons_active_lookup ON lessons (repository, state);

CREATE TABLE lesson_versions (
  repository text        NOT NULL,
  number     integer     NOT NULL,
  version    integer     NOT NULL CHECK (version >= 1),
  text       text        NOT NULL CHECK (octet_length(text) BETWEEN 1 AND 500),
  author     text        NOT NULL CHECK (length(author) BETWEEN 1 AND 128),
  source_url text        NOT NULL DEFAULT '',
  class      text        NOT NULL DEFAULT '',
  paths      text[]      NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (repository, number, version),
  FOREIGN KEY (repository, number) REFERENCES lessons (repository, number) ON DELETE CASCADE
);

CREATE TABLE lesson_actions (
  action_id  bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  repository text        NOT NULL,
  number     integer     NOT NULL,
  action     text        NOT NULL CHECK (action IN ('teach', 'accept', 'edit', 'stop', 'resume', 'not_relevant', 'dismiss', 'codify', 'suspend', 'dormant')),
  actor      text        NOT NULL CHECK (length(actor) BETWEEN 1 AND 128),
  room_id    text        NOT NULL DEFAULT '',
  run_id     text        NOT NULL DEFAULT '',
  at         timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (repository, number) REFERENCES lessons (repository, number) ON DELETE CASCADE
);
CREATE INDEX lesson_actions_lesson ON lesson_actions (repository, number, action_id);

CREATE TABLE lesson_recall_runs (
  run_id     text        PRIMARY KEY CHECK (run_id ~ '^[a-z2-7]{8}$'),
  room_id    text        NOT NULL REFERENCES rooms (room_id),
  repository text        NOT NULL,
  outcome    text        NOT NULL CHECK (outcome IN ('served', 'empty', 'skipped')),
  omitted    integer     NOT NULL DEFAULT 0 CHECK (omitted >= 0),
  at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lesson_recall_runs_room ON lesson_recall_runs (room_id, at);
CREATE INDEX lesson_recall_runs_repo_at ON lesson_recall_runs (repository, at DESC);

CREATE TABLE lesson_recalls (
  run_id     text    NOT NULL REFERENCES lesson_recall_runs (run_id) ON DELETE CASCADE,
  repository text    NOT NULL,
  number     integer NOT NULL,
  version    integer NOT NULL,
  PRIMARY KEY (run_id, repository, number),
  FOREIGN KEY (repository, number, version) REFERENCES lesson_versions (repository, number, version) ON DELETE CASCADE
);

-- Lessons never move repository, number, origin, or data_class, and only transition along the
-- lifecycle state diagram. Same-state updates are allowed for non-retention updates.
CREATE FUNCTION lessons_before_update() RETURNS trigger
  LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  IF NEW.repository <> OLD.repository OR NEW.number <> OLD.number
      OR NEW.origin <> OLD.origin OR NEW.data_class <> OLD.data_class THEN
    RAISE EXCEPTION 'lesson %.% immutable fields (repository, number, origin, data_class) cannot change',
      OLD.repository, OLD.number USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.state = OLD.state THEN
    RETURN NEW;
  END IF;
  IF (OLD.state = 'active' AND NEW.state IN ('stopped', 'suspended', 'dormant', 'codified'))
      OR (OLD.state IN ('stopped', 'suspended', 'dormant') AND NEW.state = 'active')
      OR (OLD.state = 'proposed' AND NEW.state IN ('active', 'dismissed')) THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'lesson %.% cannot transition from % to %',
    OLD.repository, OLD.number, OLD.state, NEW.state USING ERRCODE = 'check_violation';
END $$;

CREATE TRIGGER lessons_before_update BEFORE UPDATE ON lessons
  FOR EACH ROW EXECUTE FUNCTION lessons_before_update();

-- Every state transition records a matching lesson_actions row in the same transaction.
CREATE FUNCTION lesson_state_has_action() RETURNS trigger
  LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  want text;
BEGIN
  want := CASE
    WHEN OLD.state = 'proposed' AND NEW.state = 'active' THEN 'accept'
    WHEN NEW.state = 'active' THEN 'resume'
    WHEN NEW.state = 'stopped' THEN 'stop'
    WHEN NEW.state = 'suspended' THEN 'suspend'
    WHEN NEW.state = 'dormant' THEN 'dormant'
    WHEN NEW.state = 'codified' THEN 'codify'
    WHEN NEW.state = 'dismissed' THEN 'dismiss'
  END;
  IF NOT EXISTS (
    SELECT 1 FROM public.lesson_actions a
    WHERE a.repository = NEW.repository AND a.number = NEW.number AND a.action = want AND a.at = now()
  ) THEN
    RAISE EXCEPTION 'lesson %.% state change % -> % requires % action',
      NEW.repository, NEW.number, OLD.state, NEW.state, want USING ERRCODE = 'check_violation';
  END IF;
  RETURN NULL;
END $$;

CREATE CONSTRAINT TRIGGER lesson_state_has_action
  AFTER UPDATE ON lessons
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
  WHEN (NEW.state IS DISTINCT FROM OLD.state)
  EXECUTE FUNCTION lesson_state_has_action();

-- lesson_versions and lesson_actions are append-only: direct UPDATE, DELETE, and TRUNCATE are
-- refused, while ON DELETE CASCADE from an expired parent lesson (pg_trigger_depth() > 0) passes.
CREATE FUNCTION lesson_history_append_only() RETURNS trigger
  LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  IF TG_OP = 'DELETE' AND pg_trigger_depth() > 0 THEN
    RETURN OLD;
  END IF;
  RAISE EXCEPTION 'lesson history (%) is append-only', TG_TABLE_NAME
    USING ERRCODE = 'insufficient_privilege';
END $$;

CREATE TRIGGER lesson_versions_append_only
  BEFORE UPDATE OR DELETE ON lesson_versions
  FOR EACH ROW EXECUTE FUNCTION lesson_history_append_only();
CREATE TRIGGER lesson_versions_no_truncate
  BEFORE TRUNCATE ON lesson_versions
  FOR EACH STATEMENT EXECUTE FUNCTION lesson_history_append_only();

CREATE TRIGGER lesson_actions_append_only
  BEFORE UPDATE OR DELETE ON lesson_actions
  FOR EACH ROW EXECUTE FUNCTION lesson_history_append_only();
CREATE TRIGGER lesson_actions_no_truncate
  BEFORE TRUNCATE ON lesson_actions
  FOR EACH STATEMENT EXECUTE FUNCTION lesson_history_append_only();

GRANT SELECT, INSERT, UPDATE ON lessons TO rooms_broker;
GRANT SELECT, INSERT ON lesson_versions, lesson_actions, lesson_recall_runs, lesson_recalls TO rooms_broker;

GRANT SELECT (repository, number, state, state_at) ON lessons TO rooms_retention;
GRANT DELETE ON lessons TO rooms_retention;
GRANT SELECT (room_id) ON lesson_recall_runs TO rooms_retention;
GRANT DELETE ON lesson_recall_runs TO rooms_retention;

ALTER TABLE lessons ENABLE ROW LEVEL SECURITY;
ALTER TABLE lesson_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE lesson_actions ENABLE ROW LEVEL SECURITY;
ALTER TABLE lesson_recall_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE lesson_recalls ENABLE ROW LEVEL SECURITY;

CREATE POLICY broker_lessons ON lessons FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_read_lesson_versions ON lesson_versions FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_lesson_versions ON lesson_versions FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY broker_read_lesson_actions ON lesson_actions FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_lesson_actions ON lesson_actions FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY broker_read_lesson_recall_runs ON lesson_recall_runs FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_lesson_recall_runs ON lesson_recall_runs FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY broker_read_lesson_recalls ON lesson_recalls FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_lesson_recalls ON lesson_recalls FOR INSERT TO rooms_broker WITH CHECK (true);

CREATE POLICY retention_read_lessons ON lessons FOR SELECT TO rooms_retention
  USING (state IN ('stopped', 'dismissed') AND state_at <= now() - interval '90 days');
CREATE POLICY retention_purge_lessons ON lessons FOR DELETE TO rooms_retention
  USING (state IN ('stopped', 'dismissed') AND state_at <= now() - interval '90 days');
CREATE POLICY retention_read_lesson_recall_runs ON lesson_recall_runs FOR SELECT TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
CREATE POLICY retention_purge_lesson_recall_runs ON lesson_recall_runs FOR DELETE TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
