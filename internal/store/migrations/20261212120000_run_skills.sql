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
