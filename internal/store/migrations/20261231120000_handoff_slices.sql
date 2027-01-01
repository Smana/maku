-- A plan is filed once. One row per slice of a stored handoff: written before GitHub is asked for the
-- slice's issue, and given its number once it is filed, so a second Start files only what is missing.
-- One press at a time files a slice, until claimed_until. A row goes with its handoff.
CREATE TABLE handoff_slices (
  handoff       text        NOT NULL REFERENCES handoffs (id) ON DELETE CASCADE,
  slice         integer     NOT NULL CHECK (slice BETWEEN 1 AND 100),
  issue         integer     CHECK (issue > 0),
  tried_at      timestamptz NOT NULL,
  claimed_until timestamptz NOT NULL,
  PRIMARY KEY (handoff, slice)
);

GRANT SELECT, INSERT, UPDATE ON handoff_slices TO rooms_broker;
ALTER TABLE handoff_slices ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_handoff_slices ON handoff_slices FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
