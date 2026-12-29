-- Recommendations, stage 3: when a person last got the question as a private message, so that they get at
-- most one a day. NULL until the first one.
ALTER TABLE advice_prefs ADD COLUMN dm_at timestamptz;
