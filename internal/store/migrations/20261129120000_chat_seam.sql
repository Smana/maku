-- Provider-agnostic chat seam (docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md §1.1):
-- links, one-time link codes, thread bindings and the signed-request replay fence, keyed by provider.
-- handle and display_name on links and codes are display-only extras kept so the legacy Slack link
-- page loses nothing until its callers move to the chat routes.
CREATE TABLE chat_links (
  provider     text        NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
  workspace_id text        NOT NULL CHECK (length(workspace_id) BETWEEN 1 AND 128),
  user_id      text        NOT NULL CHECK (length(user_id) BETWEEN 1 AND 128),
  sub          text        NOT NULL CHECK (length(sub) BETWEEN 1 AND 128),
  handle       text        NOT NULL DEFAULT '' CHECK (length(handle) <= 80),
  display_name text        NOT NULL DEFAULT '' CHECK (length(display_name) <= 80),
  linked_at    timestamptz NOT NULL,
  updated_at   timestamptz NOT NULL,
  PRIMARY KEY (provider, workspace_id, user_id)
);
CREATE INDEX chat_links_sub ON chat_links (sub);

CREATE TABLE chat_link_codes (
  code_hash    bytea       PRIMARY KEY CHECK (length(code_hash) = 32),
  provider     text        NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
  workspace_id text        NOT NULL CHECK (length(workspace_id) BETWEEN 1 AND 128),
  user_id      text        NOT NULL CHECK (length(user_id) BETWEEN 1 AND 128),
  handle       text        NOT NULL DEFAULT '' CHECK (length(handle) <= 80),
  display_name text        NOT NULL DEFAULT '' CHECK (length(display_name) <= 80),
  created_at   timestamptz NOT NULL,
  expires_at   timestamptz NOT NULL,
  consumed_at  timestamptz
);
CREATE INDEX chat_link_codes_user ON chat_link_codes (provider, workspace_id, user_id);
CREATE INDEX chat_link_codes_expiry ON chat_link_codes (expires_at);

CREATE TABLE chat_threads (
  provider          text        NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
  workspace_id      text        NOT NULL CHECK (length(workspace_id) BETWEEN 1 AND 128),
  channel_id        text        NOT NULL CHECK (length(channel_id) BETWEEN 1 AND 256),
  thread_id         text        NOT NULL CHECK (length(thread_id) BETWEEN 1 AND 256),
  room_id           text        NOT NULL CHECK (length(room_id) BETWEEN 1 AND 256),
  repository        text        NOT NULL,
  author_user_id    text        NOT NULL,
  filer_user_id     text        NOT NULL,
  is_dm             boolean     NOT NULL DEFAULT false,
  feed_channel_id   text        NOT NULL DEFAULT '',
  feed_message_id   text        NOT NULL DEFAULT '',
  pinned_message_id text        NOT NULL DEFAULT '',
  task_id           text        NOT NULL DEFAULT '',
  created_at        timestamptz NOT NULL,
  updated_at        timestamptz NOT NULL,
  expires_at        timestamptz NOT NULL,
  PRIMARY KEY (provider, workspace_id, channel_id, thread_id)
);
CREATE UNIQUE INDEX chat_threads_room ON chat_threads (provider, workspace_id, room_id);
CREATE INDEX chat_threads_expiry ON chat_threads (expires_at);

CREATE TABLE chat_replay_fence (
  provider     text        NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
  workspace_id text        NOT NULL CHECK (length(workspace_id) BETWEEN 1 AND 128),
  replay_key   text        NOT NULL CHECK (length(replay_key) BETWEEN 1 AND 512),
  seen_at      timestamptz NOT NULL,
  expires_at   timestamptz NOT NULL,
  PRIMARY KEY (provider, workspace_id, replay_key)
);
CREATE INDEX chat_replay_fence_expiry ON chat_replay_fence (expires_at);

-- Existing Slack links carry over. slack_links and slack_link_codes both stay for one release:
-- the chart migrates in an init container, so replicas of the previous release keep serving their
-- link routes against them during the rolling update. slack_link_codes is not copied (its codes
-- live 10 minutes). The next minor's cleanup migration copies slack_links once more, then drops both;
-- the new broker's unlinks delete the slack_links row too, so that copy brings back no removed link.
INSERT INTO chat_links (provider, workspace_id, user_id, sub, handle, display_name, linked_at, updated_at)
  SELECT 'slack', team_id, user_id, sub, handle, display_name, linked_at, linked_at FROM slack_links
  ON CONFLICT DO NOTHING;

GRANT SELECT, INSERT, UPDATE, DELETE ON chat_links, chat_link_codes, chat_threads TO rooms_broker;
GRANT SELECT, INSERT, DELETE ON chat_replay_fence TO rooms_broker;
GRANT SELECT, DELETE ON chat_links, chat_link_codes, chat_threads, chat_replay_fence TO rooms_retention;
ALTER TABLE chat_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat_link_codes ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat_threads ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat_replay_fence ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_chat_links        ON chat_links        FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_chat_link_codes   ON chat_link_codes   FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_chat_threads      ON chat_threads      FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_chat_replay_fence ON chat_replay_fence FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
-- Retention sees and deletes only what has expired. chat_links has no retention policy: a link is
-- kept until it is unlinked, so the grant above is inert for it.
CREATE POLICY retention_read_chat_link_codes   ON chat_link_codes   FOR SELECT TO rooms_retention USING (expires_at < now() - interval '1 day');
CREATE POLICY retention_purge_chat_link_codes  ON chat_link_codes   FOR DELETE TO rooms_retention USING (expires_at < now() - interval '1 day');
CREATE POLICY retention_read_chat_threads      ON chat_threads      FOR SELECT TO rooms_retention USING (expires_at < now());
CREATE POLICY retention_purge_chat_threads     ON chat_threads      FOR DELETE TO rooms_retention USING (expires_at < now());
CREATE POLICY retention_read_chat_replay_fence ON chat_replay_fence FOR SELECT TO rooms_retention USING (expires_at < now());
CREATE POLICY retention_purge_chat_replay_fence ON chat_replay_fence FOR DELETE TO rooms_retention USING (expires_at < now());
