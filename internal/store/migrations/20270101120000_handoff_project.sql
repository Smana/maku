-- A plan in a project is filed first and started last. to_start: the App filed the issue, and its start is
-- still to come. Slice 100, past any plan's own, is the umbrella issue of the project that the plan makes.
ALTER TABLE handoff_slices ADD COLUMN to_start boolean NOT NULL DEFAULT false;
