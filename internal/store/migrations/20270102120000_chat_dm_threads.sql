-- Team room Slack DM threads and mention delivery tracking:
--   - chat_dm_threads: binds one per-participant DM thread for a team room and tracks its cursor.
--   - chat_mention_deliveries: records mention deliveries per (room, seq, user) to prevent duplicates.
-- events grants and RLS are untouched (SC-10).

CREATE TABLE chat_dm_threads (
  provider     text        NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
  workspace_id text        NOT NULL CHECK (length(workspace_id) BETWEEN 1 AND 128),
  room_id      text        NOT NULL CHECK (room_id ~ '^[a-z2-7]{8}$'),
  user_id      text        NOT NULL CHECK (length(user_id) BETWEEN 1 AND 128),
  channel_id   text        NOT NULL CHECK (length(channel_id) BETWEEN 1 AND 256),
  thread_id    text        NOT NULL CHECK (length(thread_id) BETWEEN 1 AND 256),
  last_seq     bigint      NOT NULL DEFAULT 0 CHECK (last_seq >= 0),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  PRIMARY KEY (provider, workspace_id, room_id, user_id),
  UNIQUE (provider, workspace_id, channel_id, thread_id)
);
CREATE INDEX chat_dm_threads_expiry ON chat_dm_threads (expires_at);

GRANT SELECT, INSERT, UPDATE, DELETE ON chat_dm_threads TO rooms_broker;
GRANT SELECT (expires_at), DELETE ON chat_dm_threads TO rooms_retention;
ALTER TABLE chat_dm_threads ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_chat_dm_threads ON chat_dm_threads FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY retention_read_chat_dm_threads ON chat_dm_threads FOR SELECT TO rooms_retention USING (expires_at <= now());
CREATE POLICY retention_purge_chat_dm_threads ON chat_dm_threads FOR DELETE TO rooms_retention USING (expires_at <= now());

CREATE TABLE chat_mention_deliveries (
  provider     text        NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
  workspace_id text        NOT NULL CHECK (length(workspace_id) BETWEEN 1 AND 128),
  room_id      text        NOT NULL CHECK (room_id ~ '^[a-z2-7]{8}$'),
  seq          bigint      NOT NULL CHECK (seq > 0),
  user_id      text        NOT NULL CHECK (length(user_id) BETWEEN 1 AND 128),
  delivered_at timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  PRIMARY KEY (provider, workspace_id, room_id, seq, user_id)
);
CREATE INDEX chat_mention_deliveries_expiry ON chat_mention_deliveries (expires_at);

GRANT SELECT, INSERT ON chat_mention_deliveries TO rooms_broker;
GRANT SELECT (expires_at), DELETE ON chat_mention_deliveries TO rooms_retention;
ALTER TABLE chat_mention_deliveries ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_chat_mention_deliveries ON chat_mention_deliveries FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY retention_read_chat_mention_deliveries ON chat_mention_deliveries FOR SELECT TO rooms_retention USING (expires_at <= now());
CREATE POLICY retention_purge_chat_mention_deliveries ON chat_mention_deliveries FOR DELETE TO rooms_retention USING (expires_at <= now());
