-- Skill recommendations (run skills plan 4, T4-6): a failing check's one-line summary (its check
-- run's output title, else its summary's first line) and the task's pull request number, so a card
-- and its prompt can say what failed and where. Both optional: a source with no summary leaves it
-- NULL. The detail is attacker-influenced like the item, bounded here and in the route, and the
-- route drops one the redactor flags. Table grants already cover the new columns.
ALTER TABLE task_evidence
  ADD COLUMN detail text    CHECK (detail IS NULL OR octet_length(detail) BETWEEN 1 AND 200),
  ADD COLUMN pr     integer CHECK (pr IS NULL OR pr > 0);
