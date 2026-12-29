-- Recommendations, stage 2 (R11, R12): repository fixes sent to maintainers and 30-day before/after impact.
-- advice_answers carries the lowercase repository name so 30-day per-repository pain counts need no
-- external join. advice_fixes tracks one row per (repository, fix_id) with no person column: nobody
-- who was asked, answered or clicked Send is recorded here.
ALTER TABLE advice_answers
  ADD COLUMN repository text NOT NULL DEFAULT ''
    CHECK (repository = '' OR (length(repository) BETWEEN 3 AND 140 AND repository = lower(repository)));

CREATE INDEX advice_answers_repo_asked ON advice_answers (repository, asked_at DESC)
  WHERE repository <> '';

CREATE TABLE advice_fixes (
  repository   text        NOT NULL CHECK (length(repository) BETWEEN 3 AND 140 AND repository = lower(repository)),
  fix_id       text        NOT NULL CHECK (fix_id ~ '^[a-z][a-z0-9-]{1,38}[a-z0-9]$'),
  pain         text        NOT NULL CHECK (pain IN ('off_course', 'not_done', 'hard_to_review', 'stopped')),
  kind         text        NOT NULL CHECK (kind IN ('rule', 'issue')),
  state        text        NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'sent', 'merged', 'dismissed')),
  url          text        NOT NULL DEFAULT '' CHECK (length(url) <= 500),
  task_rooms   text[]      NOT NULL DEFAULT '{}',
  sent_at      timestamptz,
  merged_at    timestamptz,
  before_pain  integer     NOT NULL DEFAULT 0 CHECK (before_pain >= 0),
  before_total integer     NOT NULL DEFAULT 0 CHECK (before_total >= 0),
  after_pain   integer     NOT NULL DEFAULT 0 CHECK (after_pain >= 0),
  after_total  integer     NOT NULL DEFAULT 0 CHECK (after_total >= 0),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (repository, fix_id)
);

CREATE INDEX advice_fixes_updated ON advice_fixes (updated_at);

GRANT SELECT, INSERT, UPDATE, DELETE ON advice_fixes TO rooms_broker;
GRANT SELECT (state, updated_at), DELETE ON advice_fixes TO rooms_retention;

ALTER TABLE advice_fixes ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_advice_fixes ON advice_fixes FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY retention_read_advice_fixes ON advice_fixes FOR SELECT TO rooms_retention
  USING (state = 'dismissed' AND updated_at < now() - interval '90 days');
CREATE POLICY retention_purge_advice_fixes ON advice_fixes FOR DELETE TO rooms_retention
  USING (state = 'dismissed' AND updated_at < now() - interval '90 days');
