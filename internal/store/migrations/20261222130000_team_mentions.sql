-- Team mentions: per-login unread/read tracking for @mentions inside team_comment events.
-- Stores only validated lowercase GitHub logins and event references, never message text.
-- Mutable read_at by rooms_broker; rooms_retention purges mentions when their sealed room expires.
CREATE TABLE team_mentions (
  mention_id   bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  room_id      text        NOT NULL CHECK (room_id ~ '^[a-z2-7]{8}$'),
  seq          bigint      NOT NULL CHECK (seq > 0),
  target_login text        NOT NULL CHECK (target_login = lower(target_login) AND length(target_login) BETWEEN 1 AND 39),
  author_login text        NOT NULL DEFAULT '' CHECK (length(author_login) <= 39),
  created_at   timestamptz NOT NULL DEFAULT now(),
  read_at      timestamptz,
  UNIQUE (room_id, seq, target_login)
);
CREATE INDEX team_mentions_unread ON team_mentions (target_login, created_at DESC) WHERE read_at IS NULL;

GRANT SELECT, INSERT, UPDATE ON team_mentions TO rooms_broker;
GRANT SELECT (room_id), DELETE ON team_mentions TO rooms_retention;

ALTER TABLE team_mentions ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_team_mentions ON team_mentions FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY retention_read_team_mentions ON team_mentions FOR SELECT TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
CREATE POLICY retention_purge_team_mentions ON team_mentions FOR DELETE TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
