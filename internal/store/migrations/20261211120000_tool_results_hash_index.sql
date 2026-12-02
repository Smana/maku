-- atlas:txmode none

-- Issue #854: model providers (e.g. Vertex AI Gemini 4 thought signatures) can emit
-- tool call ids longer than PostgreSQL v4 B-tree's 2,704-byte index row maximum,
-- failing tool_result inserts with SQLSTATE 54000. Replace events_tool_results with
-- a bounded md5(payload->>'callId') expression index; store.answeredSQL matches on
-- the hash first and rechecks exact equality on payload->>'callId', keeping the
-- full callId untouched in payload. CONCURRENTLY, outside a transaction.
DROP INDEX CONCURRENTLY IF EXISTS events_tool_results;

CREATE INDEX CONCURRENTLY events_tool_results ON events (room_id, run_id, md5(payload->>'callId'))
  WHERE type = 'tool_result';
