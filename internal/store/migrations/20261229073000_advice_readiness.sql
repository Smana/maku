-- Recommendations, stage 2 (R13): per-maintainer dismissals of the day-one repository readiness check.
-- Shown once per maintainer and repository until dismissed or the repository finishes a task.
CREATE TABLE advice_readiness_dismissals (
  principal    text        NOT NULL CHECK (length(principal) BETWEEN 1 AND 261),
  repository   text        NOT NULL CHECK (length(repository) BETWEEN 3 AND 140 AND repository = lower(repository)),
  dismissed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (principal, repository)
);

GRANT SELECT, INSERT, UPDATE, DELETE ON advice_readiness_dismissals TO rooms_broker;

ALTER TABLE advice_readiness_dismissals ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_advice_readiness_dismissals ON advice_readiness_dismissals FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
