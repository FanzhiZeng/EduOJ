-- Expose the original numerator and denominator to preview a proposed maximum.
-- Never scale a score that has already been rounded to the current maximum.
CREATE FUNCTION eduoj_score_cents(earned numeric, possible numeric, maximum numeric)
RETURNS bigint LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT round(earned * maximum * 100 / NULLIF(possible,0))::bigint
$$;

CREATE OR REPLACE VIEW submission_scores_v14 AS
WITH ratios AS (
 SELECT s.id AS submission_id,s.course_id,s.exercise_id,s.user_id,s.is_trial,e.max_score,
   CASE WHEN s.choice_result IS NOT NULL THEN
       CASE WHEN eduoj_choice_valid(s.choice_result) THEN (s.choice_result->>'score')::numeric END
     WHEN r.status='CE' THEN 0
     ELSE eduoj_passed_cases(r.case_results_json,r.testcase_count) END AS earned,
   CASE WHEN s.choice_result IS NOT NULL THEN
       CASE WHEN eduoj_choice_valid(s.choice_result) THEN (s.choice_result->>'max_score')::numeric END
     ELSE r.testcase_count END AS possible,
   CASE WHEN s.choice_result IS NOT NULL THEN s.choice_result->>'status'='correct'
     ELSE r.status='AC' END AS passed
 FROM exercise_submissions s JOIN exercises e ON e.id=s.exercise_id
 LEFT JOIN submission_judge_runs r ON r.id=s.current_run_id AND r.submission_id=s.id
 WHERE s.choice_result IS NOT NULL OR
   (r.finished_at IS NOT NULL AND r.status NOT IN ('Pending','Judging','SE') AND r.score BETWEEN 0 AND r.max_score)
)
SELECT submission_id,course_id,exercise_id,user_id,is_trial,
  eduoj_score_cents(earned,possible,max_score) AS score_cents,passed,earned,possible
FROM ratios WHERE possible>0 AND earned BETWEEN 0 AND possible;
