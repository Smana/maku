-- Chat multiplayer tables (Slack v6, D8, D9, D11, D17):
--   - chat_comment_dedup: prevents duplicate inbound chat-to-Team appends on adapter retries.
--   - chat_project_cards: tracks one live-edited Project card message per (project, channel).
--   - chat_threads extensions: root_message_id (universal feed root) and project_id.
-- events grants and RLS are untouched (SC-10).

CREATE TABLE chat_comment_dedup (
  provider     text        NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
  workspace_id text        NOT NULL CHECK (length(workspace_id) BETWEEN 1 AND 128),
  channel_id   text        NOT NULL CHECK (length(channel_id) BETWEEN 1 AND 256),
  message_id   text        NOT NULL CHECK (length(message_id) BETWEEN 1 AND 256),
  room_id      text        NOT NULL CHECK (room_id ~ '^[a-z2-7]{8}$'),
  seq          bigint      NOT NULL CHECK (seq > 0),
  created_at   timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  PRIMARY KEY (provider, workspace_id, channel_id, message_id)
);
CREATE INDEX chat_comment_dedup_expiry ON chat_comment_dedup (expires_at);

GRANT SELECT, INSERT ON chat_comment_dedup TO rooms_broker;
GRANT SELECT (expires_at), DELETE ON chat_comment_dedup TO rooms_retention;
ALTER TABLE chat_comment_dedup ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_chat_comment_dedup ON chat_comment_dedup FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY retention_read_chat_comment_dedup ON chat_comment_dedup FOR SELECT TO rooms_retention USING (expires_at <= now());
CREATE POLICY retention_purge_chat_comment_dedup ON chat_comment_dedup FOR DELETE TO rooms_retention USING (expires_at <= now());

CREATE TABLE chat_project_cards (
  provider     text        NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
  workspace_id text        NOT NULL CHECK (length(workspace_id) BETWEEN 1 AND 128),
  project_id   text        NOT NULL CHECK (project_id ~ '^[a-z2-7]{8}$'),
  channel_id   text        NOT NULL CHECK (length(channel_id) BETWEEN 1 AND 256),
  message_id   text        NOT NULL CHECK (length(message_id) BETWEEN 1 AND 256),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  PRIMARY KEY (provider, workspace_id, project_id, channel_id)
);
CREATE INDEX chat_project_cards_expiry ON chat_project_cards (expires_at);

GRANT SELECT, INSERT, UPDATE, DELETE ON chat_project_cards TO rooms_broker;
GRANT SELECT (expires_at), DELETE ON chat_project_cards TO rooms_retention;
ALTER TABLE chat_project_cards ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_chat_project_cards ON chat_project_cards FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY retention_read_chat_project_cards ON chat_project_cards FOR SELECT TO rooms_retention USING (expires_at <= now());
CREATE POLICY retention_purge_chat_project_cards ON chat_project_cards FOR DELETE TO rooms_retention USING (expires_at <= now());

ALTER TABLE chat_threads
  ADD COLUMN root_message_id text NOT NULL DEFAULT '' CHECK (length(root_message_id) <= 256),
  ADD COLUMN project_id      text NOT NULL DEFAULT '' CHECK (project_id = '' OR project_id ~ '^[a-z2-7]{8}$');
