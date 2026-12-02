-- Distinct "not relevant here" votes per lesson and vote_epoch; three distinct voters suspend
-- an active lesson, and resuming advances vote_epoch without deleting past votes.
CREATE TABLE lesson_votes (
  repository text        NOT NULL,
  number     integer     NOT NULL,
  vote_epoch integer     NOT NULL CHECK (vote_epoch >= 0),
  actor      text        NOT NULL CHECK (length(actor) BETWEEN 1 AND 128),
  room_id    text        NOT NULL,
  at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (repository, number, vote_epoch, actor),
  FOREIGN KEY (repository, number) REFERENCES lessons (repository, number) ON DELETE CASCADE
);

GRANT SELECT, INSERT ON lesson_votes TO rooms_broker;

ALTER TABLE lesson_votes ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_read_lesson_votes ON lesson_votes FOR SELECT TO rooms_broker USING (true);
CREATE POLICY broker_write_lesson_votes ON lesson_votes FOR INSERT TO rooms_broker WITH CHECK (true);
