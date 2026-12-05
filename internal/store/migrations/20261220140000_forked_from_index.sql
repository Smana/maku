-- atlas:txmode none

-- SkillOutcomes reads each offered room's fork point, its forked_from records' highest named seq.
-- Without this the lookup walks each room's whole log; the predicate there must match verbatim.
-- CONCURRENTLY, outside a transaction, like events_task_facts.
CREATE INDEX CONCURRENTLY events_forked_from ON events (room_id, seq)
  WHERE type = 'state_changed' AND payload->>'kind' = 'forked_from';
