-- Skill recommendations (run skills plan 4): facts only the factory sees, posted once per task —
-- the names of the checks that failed on its pull request and the directories its merged pull
-- request changed. Each item is an attacker-influenced string, bounded here and in the route. The
-- broker appends and reads; only rooms_retention deletes, and only with an expired room.
CREATE TABLE task_evidence (
  room_id    text        NOT NULL REFERENCES rooms (room_id),
  repository text        NOT NULL CHECK (repository = lower(repository) AND length(repository) BETWEEN 3 AND 201),
  kind       text        NOT NULL CHECK (kind IN ('ci_failure', 'changed_path')),
  item       text        NOT NULL CHECK (octet_length(item) BETWEEN 1 AND 200),
  at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (room_id, kind, item)
);
CREATE INDEX task_evidence_repo ON task_evidence (repository, kind, at DESC);

GRANT SELECT, INSERT ON task_evidence TO rooms_broker;
GRANT SELECT (room_id), DELETE ON task_evidence TO rooms_retention;

ALTER TABLE task_evidence ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_read_task_evidence ON task_evidence FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_task_evidence ON task_evidence FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY retention_read_task_evidence ON task_evidence FOR SELECT TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
CREATE POLICY retention_purge_task_evidence ON task_evidence FOR DELETE TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
