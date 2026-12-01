-- atlas:txmode none

-- Chat v5 §4.4 (SI9): every later brief quotes the room's task amendments, so
-- store.BriefSources reads the newest human task_amended messages, a backward scan
-- that stops at its 64th row; four-eyes reads the same messages as prompters.
-- events_brief's predicate does not hold them. CONCURRENTLY, outside a transaction,
-- like events_brief.
CREATE INDEX CONCURRENTLY events_amendments ON events (room_id, seq)
  WHERE type = 'message' AND actor_kind = 'human' AND payload->>'kind' = 'task_amended';
