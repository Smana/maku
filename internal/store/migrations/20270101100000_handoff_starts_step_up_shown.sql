-- Whether the start showed what a task may cost once it has stepped up. Such a task steps up by itself; one without is asked
-- about first, which is what false says for the records an older broker wrote.
ALTER TABLE handoff_starts ADD COLUMN step_up_shown boolean NOT NULL DEFAULT false;
