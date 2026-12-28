-- "fine": the person says nothing was wrong, so the signal that brought the question was.
ALTER TABLE advice_answers DROP CONSTRAINT advice_answers_answer_check;
ALTER TABLE advice_answers ADD CONSTRAINT advice_answers_answer_check
  CHECK (answer IN ('', 'off_course', 'not_done', 'hard_to_review', 'other', 'fine', 'closed', 'stopped'));
