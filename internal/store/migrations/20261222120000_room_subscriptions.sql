-- Room and project subscriptions: a human principal's explicit follow or mute choice on a room
-- or project. Mutable by rooms_broker; rooms_retention purges room subscriptions when their
-- sealed room expires.
CREATE TABLE room_subscriptions (
  principal   text        NOT NULL CHECK (length(principal) BETWEEN 1 AND 261),
  target_kind text        NOT NULL CHECK (target_kind IN ('room', 'project')),
  target_id   text        NOT NULL CHECK (target_id ~ '^[a-z2-7]{8}$'),
  mode        text        NOT NULL CHECK (mode IN ('follow', 'mute')),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (principal, target_kind, target_id)
);
CREATE INDEX room_subscriptions_target ON room_subscriptions (target_kind, target_id);

GRANT SELECT, INSERT, UPDATE, DELETE ON room_subscriptions TO rooms_broker;
GRANT SELECT (target_kind, target_id), DELETE ON room_subscriptions TO rooms_retention;

ALTER TABLE room_subscriptions ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_room_subscriptions ON room_subscriptions FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY retention_read_room_subscriptions ON room_subscriptions FOR SELECT TO rooms_retention
  USING (target_kind = 'room' AND target_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
CREATE POLICY retention_purge_room_subscriptions ON room_subscriptions FOR DELETE TO rooms_retention
  USING (target_kind = 'room' AND target_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
