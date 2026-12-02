-- Carry the web start form's "don't use lessons for this task" flag through to the factory's intake.
ALTER TABLE handoff_starts ADD COLUMN without_lessons boolean NOT NULL DEFAULT false;
