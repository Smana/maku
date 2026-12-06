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
