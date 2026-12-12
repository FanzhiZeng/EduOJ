-- Keep raw score snapshots consistent with the verdict. The grade query
-- still computes scaled programming marks from individual test results.
ALTER TABLE exercise_submissions ADD CONSTRAINT choice_score_matches_verdict CHECK (
  choice_result IS NULL OR CASE WHEN eduoj_choice_valid(choice_result) THEN
    (choice_result->>'score')::numeric =
      CASE choice_result->>'status'
        WHEN 'correct' THEN (choice_result->>'max_score')::numeric
        WHEN 'partial' THEN (choice_result->>'max_score')::numeric/2
        WHEN 'incorrect' THEN 0 END
    ELSE false END
) NOT VALID;
ALTER TABLE exercise_submissions VALIDATE CONSTRAINT choice_score_matches_verdict;

ALTER TABLE submission_judge_runs ADD CONSTRAINT run_score_matches_cases CHECK (
 CASE WHEN status IN ('Pending','Judging','SE') THEN score IS NULL
      WHEN status='CE' THEN case_results_json IS NOT DISTINCT FROM '[]'::jsonb
      ELSE (score=round(max_score::numeric*eduoj_passed_cases(case_results_json,testcase_count)/testcase_count,2)) IS TRUE
 END
) NOT VALID;
ALTER TABLE submission_judge_runs VALIDATE CONSTRAINT run_score_matches_cases;

-- Record the original set only. Later hiding a graded assignment is a
-- normal operation and must not generate a historical migration finding.
CREATE TABLE exercise_upgrade_review (
    exercise_id bigint PRIMARY KEY REFERENCES exercises,
    reason text NOT NULL,
    reviewed_at timestamptz
);
INSERT INTO exercise_upgrade_review(exercise_id,reason)
SELECT e.id,'hidden_with_submissions'
FROM exercises e JOIN lessons l ON l.id=e.lesson_id LEFT JOIN chapters c ON c.id=l.chapter_id
WHERE NOT (e.is_visible AND l.is_visible AND coalesce(c.is_visible,true))
AND EXISTS (SELECT 1 FROM exercise_submissions s WHERE s.exercise_id=e.id);

-- No source code, passwords, invite codes, test data or user names.
CREATE VIEW upgrade_review_v14 AS
SELECT q.course_id,NULL::bigint AS exercise_id,NULL::bigint AS user_id,NULL::bigint AS submission_id,
       q.reason, q.old_status,q.old_visibility,q.had_code
FROM course_upgrade_review q WHERE q.reviewed_at IS NULL
UNION ALL
SELECT e.course_id,e.id,NULL,NULL,q.reason,NULL,NULL,NULL
FROM exercise_upgrade_review q JOIN exercises e ON e.id=q.exercise_id WHERE q.reviewed_at IS NULL
UNION ALL
SELECT s.course_id,s.exercise_id,s.user_id,s.id,q.reason,NULL,NULL,NULL
FROM submission_upgrade_review q JOIN exercise_submissions s ON s.id=q.submission_id
WHERE q.reviewed_at IS NULL OR s.is_trial IS NULL;
