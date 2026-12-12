ALTER TABLE submission_judge_runs
  ADD COLUMN trigger_type text NOT NULL DEFAULT 'submit' CHECK (trigger_type IN ('submit','rejudge')),
  ADD COLUMN triggered_by bigint REFERENCES users(id),
  ADD COLUMN rejudge_reason text NOT NULL DEFAULT '' CHECK (char_length(rejudge_reason)<=500),
  ADD COLUMN requested_at timestamptz,
  ADD CHECK (trigger_type <> 'rejudge' OR (triggered_by IS NOT NULL AND requested_at IS NOT NULL));

CREATE UNIQUE INDEX one_active_judge_run ON submission_judge_runs(submission_id)
  WHERE status IN ('Pending','Judging');
CREATE INDEX programming_submissions_by_exercise ON exercise_submissions(exercise_id,id DESC)
  WHERE language IS NOT NULL;
