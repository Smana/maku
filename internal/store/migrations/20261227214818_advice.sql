-- Recommendations, stage 1: one person's answers to "What went wrong?", their tips, and their switches.
-- The rows are personal: the broker answers for the caller only, and retention reads no principal.
CREATE TABLE advice_answers (
  room_id   text        NOT NULL CHECK (room_id ~ '^[a-z2-7]{8}$'),
  principal text        NOT NULL CHECK (length(principal) BETWEEN 1 AND 261),
  answer    text        NOT NULL DEFAULT '' CHECK (answer IN ('', 'off_course', 'not_done', 'hard_to_review', 'other', 'closed', 'stopped')),
  entry     text        NOT NULL DEFAULT '' CHECK (length(entry) <= 40), -- the tip this task brought
  asked_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (room_id, principal)
);
CREATE TABLE advice_tips (
  principal  text        NOT NULL CHECK (length(principal) BETWEEN 1 AND 261),
  repository text        NOT NULL CHECK (length(repository) BETWEEN 3 AND 140 AND repository = lower(repository)),
  entry      text        NOT NULL CHECK (entry ~ '^[a-z][a-z0-9-]{1,38}[a-z0-9]$'),
  pain       text        NOT NULL CHECK (pain IN ('off_course', 'not_done', 'hard_to_review', 'stopped')),
  room_id    text        NOT NULL DEFAULT '' CHECK (room_id = '' OR room_id ~ '^[a-z2-7]{8}$'),
  state      text        NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'used', 'dismissed')),
  kept       boolean     NOT NULL DEFAULT false,
  fresh      boolean     NOT NULL DEFAULT true,
  seen       boolean     NOT NULL DEFAULT false,
  shown      integer     NOT NULL DEFAULT 0 CHECK (shown >= 0),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (principal, repository, entry)
);
CREATE INDEX advice_tips_updated ON advice_tips (updated_at);
CREATE TABLE advice_prefs (
  principal text    PRIMARY KEY CHECK (length(principal) BETWEEN 1 AND 261),
  ask       boolean NOT NULL DEFAULT true,
  at_start  boolean NOT NULL DEFAULT true
);

GRANT SELECT, INSERT, UPDATE, DELETE ON advice_answers, advice_tips, advice_prefs TO rooms_broker;
GRANT SELECT (room_id), DELETE ON advice_answers TO rooms_retention;
GRANT SELECT (updated_at), DELETE ON advice_tips TO rooms_retention;

ALTER TABLE advice_answers ENABLE ROW LEVEL SECURITY;
ALTER TABLE advice_tips ENABLE ROW LEVEL SECURITY;
ALTER TABLE advice_prefs ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_advice_answers ON advice_answers FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_advice_tips ON advice_tips FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_advice_prefs ON advice_prefs FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY retention_read_advice_answers ON advice_answers FOR SELECT TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
CREATE POLICY retention_purge_advice_answers ON advice_answers FOR DELETE TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
CREATE POLICY retention_read_advice_tips ON advice_tips FOR SELECT TO rooms_retention USING (updated_at < now() - interval '90 days');
CREATE POLICY retention_purge_advice_tips ON advice_tips FOR DELETE TO rooms_retention USING (updated_at < now() - interval '90 days');
