ALTER TABLE exercises
    ADD COLUMN type text NOT NULL DEFAULT 'programming'
        CHECK (type IN ('programming','single_choice','multiple_choice')),
    ADD COLUMN choice_config jsonb,
    ADD CHECK ((type = 'programming') = (choice_config IS NULL));

ALTER TABLE exercise_submissions
    ALTER COLUMN language DROP NOT NULL,
    ALTER COLUMN source_code DROP NOT NULL,
    ADD COLUMN choice_result jsonb,
    ADD CHECK ((choice_result IS NULL AND language IS NOT NULL AND source_code IS NOT NULL)
        OR (choice_result IS NOT NULL AND language IS NULL AND source_code IS NULL AND current_run_id IS NULL));

CREATE OR REPLACE VIEW exercise_grades AS
SELECT s.course_id, s.exercise_id, s.user_id,
       max(COALESCE((s.choice_result->>'score')::numeric, r.score)) AS score
FROM exercise_submissions s LEFT JOIN submission_judge_runs r ON r.id=s.current_run_id
WHERE s.choice_result IS NOT NULL OR (r.finished_at IS NOT NULL AND r.status <> 'SE')
GROUP BY s.course_id, s.exercise_id, s.user_id;
