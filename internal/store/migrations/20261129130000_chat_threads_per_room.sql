-- chat_threads keyed by room (first-class chat phase 2, ruling R-B2): one provider thread hosts
-- several rooms (a wholePlans plan's secondary rooms, a coordination family), each bound to its
-- thread at its first write. The room index becomes the primary key, the thread a plain index that
-- answers every room. end_message_id, done_mentioned and coordination are the adapter's per-room
-- thread state (the done line, its one mention, a coordination parent's marker). An upkeep row
-- names no author or filer: those columns already accept ''. Grants and policies are unchanged.
ALTER TABLE chat_threads DROP CONSTRAINT chat_threads_pkey;
ALTER TABLE chat_threads ADD CONSTRAINT chat_threads_pkey PRIMARY KEY USING INDEX chat_threads_room;
CREATE INDEX chat_threads_thread ON chat_threads (provider, workspace_id, channel_id, thread_id);
ALTER TABLE chat_threads
  ADD COLUMN end_message_id text    NOT NULL DEFAULT '' CHECK (length(end_message_id) <= 256),
  ADD COLUMN done_mentioned boolean NOT NULL DEFAULT false,
  ADD COLUMN coordination   text    NOT NULL DEFAULT '' CHECK (length(coordination) <= 256);
