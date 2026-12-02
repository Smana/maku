-- Allow rooms_retention to mark active lessons dormant after 90 days unused and record the
-- matching 'dormant' audit row, without exposing lesson text or other transitions.

GRANT SELECT (repository, number, state, state_at, last_recalled_at, created_at) ON lessons TO rooms_retention;
GRANT UPDATE (state, state_at) ON lessons TO rooms_retention;
GRANT INSERT ON lesson_actions TO rooms_retention;

DROP POLICY retention_read_lessons ON lessons;
CREATE POLICY retention_read_lessons ON lessons FOR SELECT TO rooms_retention
  USING (state IN ('active', 'dormant', 'stopped', 'dismissed'));
CREATE POLICY retention_dormant_lessons ON lessons FOR UPDATE TO rooms_retention
  USING (state = 'active')
  WITH CHECK (state = 'dormant');

CREATE POLICY retention_dormant_lesson_actions ON lesson_actions FOR INSERT TO rooms_retention
  WITH CHECK (action = 'dormant');

-- Restrict rooms_retention to active -> dormant at now() with no other column changed.
CREATE OR REPLACE FUNCTION lessons_before_update() RETURNS trigger
  LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  IF current_user = 'rooms_retention' THEN
    IF OLD.state <> 'active' OR NEW.state <> 'dormant' OR NEW.state_at IS DISTINCT FROM now()
        OR NEW.repository IS DISTINCT FROM OLD.repository
        OR NEW.number IS DISTINCT FROM OLD.number
        OR NEW.data_class IS DISTINCT FROM OLD.data_class
        OR NEW.origin IS DISTINCT FROM OLD.origin
        OR NEW.current_version IS DISTINCT FROM OLD.current_version
        OR NEW.class IS DISTINCT FROM OLD.class
        OR NEW.paths IS DISTINCT FROM OLD.paths
        OR NEW.recall_count IS DISTINCT FROM OLD.recall_count
        OR NEW.first_recalled_at IS DISTINCT FROM OLD.first_recalled_at
        OR NEW.last_recalled_at IS DISTINCT FROM OLD.last_recalled_at
        OR NEW.not_relevant_count IS DISTINCT FROM OLD.not_relevant_count
        OR NEW.vote_epoch IS DISTINCT FROM OLD.vote_epoch
        OR NEW.codify_pr IS DISTINCT FROM OLD.codify_pr
        OR NEW.created_at IS DISTINCT FROM OLD.created_at
        OR NEW.updated_at IS DISTINCT FROM OLD.updated_at THEN
      RAISE EXCEPTION 'retention role can only move active lesson %.% to dormant at now()',
        OLD.repository, OLD.number USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
  END IF;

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

-- Run as rooms_owner so rooms_retention needs no SELECT privilege on lesson_actions to verify
-- the deferred state-transition audit constraint.
CREATE OR REPLACE FUNCTION lesson_state_has_action() RETURNS trigger
  LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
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
