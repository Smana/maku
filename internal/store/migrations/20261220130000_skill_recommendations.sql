-- Skill recommendations (run skills plan 4): a maintainer's dismissal of a card, remembered per
-- repository until new evidence (D42), and Find more's passes, results and cards (D40). Rule cards
-- are never stored: the broker computes them on read. Append-only for the broker; rooms_retention
-- deletes passes after 90 days.
CREATE TABLE skill_rec_dismissals (
  dismissal_id bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  repository   text        NOT NULL CHECK (repository = lower(repository) AND length(repository) BETWEEN 3 AND 201),
  key          text        NOT NULL CHECK (key ~ '^[a-z_]{1,20}:[A-Za-z0-9:._-]{1,80}$'),
  evidence     text[]      NOT NULL CHECK (cardinality(evidence) BETWEEN 1 AND 64),
  actor        text        NOT NULL CHECK (length(actor) BETWEEN 1 AND 128),
  at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX skill_rec_dismissals_key ON skill_rec_dismissals (repository, key, dismissal_id DESC);

-- Each evidence id is a closed form: L-<n>, room:<id>, skill:<name>, pass:<id>:<n>.
CREATE FUNCTION skill_rec_evidence_ok(ids text[]) RETURNS boolean
  LANGUAGE sql IMMUTABLE SET search_path = pg_catalog AS $$
  SELECT bool_and(i ~ '^(L-[1-9][0-9]{0,8}|room:[a-z2-7]{8}|skill:[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?|pass:[0-9]{1,18}:[1-5])$')
  FROM unnest(ids) AS i
$$;
ALTER TABLE skill_rec_dismissals ADD CONSTRAINT skill_rec_dismissals_evidence CHECK (skill_rec_evidence_ok(evidence));

CREATE TABLE skill_rec_passes (
  pass_id    bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  repository text        NOT NULL CHECK (repository = lower(repository) AND length(repository) BETWEEN 3 AND 201),
  actor      text        NOT NULL CHECK (length(actor) BETWEEN 1 AND 128),
  at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX skill_rec_passes_repo ON skill_rec_passes (repository, at DESC);
CREATE INDEX skill_rec_passes_at ON skill_rec_passes (at);

CREATE TABLE skill_rec_results (
  pass_id           bigint      PRIMARY KEY REFERENCES skill_rec_passes (pass_id) ON DELETE CASCADE,
  outcome           text        NOT NULL CHECK (outcome IN ('ok', 'empty', 'timeout', 'invalid', 'unavailable')),
  prompt_tokens     integer     NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
  completion_tokens integer     NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
  at                timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE skill_rec_cards (
  pass_id    bigint  NOT NULL REFERENCES skill_rec_passes (pass_id) ON DELETE CASCADE,
  ordinal    integer NOT NULL CHECK (ordinal BETWEEN 1 AND 5),
  suggestion text    NOT NULL CHECK (octet_length(suggestion) BETWEEN 1 AND 200),
  why        text    NOT NULL DEFAULT '' CHECK (octet_length(why) <= 300),
  evidence   text[]  NOT NULL CHECK (cardinality(evidence) BETWEEN 1 AND 32),
  PRIMARY KEY (pass_id, ordinal)
);
ALTER TABLE skill_rec_cards ADD CONSTRAINT skill_rec_cards_evidence CHECK (skill_rec_evidence_ok(evidence));

GRANT SELECT, INSERT ON skill_rec_dismissals, skill_rec_passes, skill_rec_results, skill_rec_cards TO rooms_broker;
GRANT SELECT (pass_id, at), DELETE ON skill_rec_passes TO rooms_retention;

ALTER TABLE skill_rec_dismissals ENABLE ROW LEVEL SECURITY;
ALTER TABLE skill_rec_passes ENABLE ROW LEVEL SECURITY;
ALTER TABLE skill_rec_results ENABLE ROW LEVEL SECURITY;
ALTER TABLE skill_rec_cards ENABLE ROW LEVEL SECURITY;

CREATE POLICY broker_read_skill_rec_dismissals ON skill_rec_dismissals FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_skill_rec_dismissals ON skill_rec_dismissals FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY broker_read_skill_rec_passes ON skill_rec_passes FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_skill_rec_passes ON skill_rec_passes FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY broker_read_skill_rec_results ON skill_rec_results FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_skill_rec_results ON skill_rec_results FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY broker_read_skill_rec_cards ON skill_rec_cards FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_skill_rec_cards ON skill_rec_cards FOR INSERT TO rooms_broker WITH CHECK (true);
CREATE POLICY retention_read_skill_rec_passes ON skill_rec_passes FOR SELECT TO rooms_retention USING (at < now() - interval '90 days');
CREATE POLICY retention_purge_skill_rec_passes ON skill_rec_passes FOR DELETE TO rooms_retention USING (at < now() - interval '90 days');
