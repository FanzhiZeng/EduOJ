-- Read-only report for a database at migration 010. Never emit code, answers or credentials.
WITH snapshots AS (
 SELECT course_id,exercise_id,user_id,id,current_run_id,choice_result AS v FROM exercise_submissions
), checks AS (
 SELECT s.course_id,s.exercise_id,s.user_id,s.id AS submission_id,s.current_run_id AS run_id,
   CASE WHEN s.v IS NULL THEN
     CASE WHEN s.current_run_id IS NULL OR r.id IS NULL THEN 'missing_current_run'
       WHEN r.status IN ('SE','Pending','Judging') AND EXISTS (
          SELECT 1 FROM submission_judge_runs earlier WHERE earlier.submission_id=s.id
          AND earlier.finished_at IS NOT NULL AND earlier.status NOT IN ('Pending','Judging','SE')
       ) THEN 'lost_effective_run'
       WHEN EXISTS (
          SELECT 1 FROM submission_judge_runs newer WHERE newer.submission_id=s.id
          AND newer.id>s.current_run_id AND newer.finished_at IS NOT NULL
          AND newer.status NOT IN ('Pending','Judging','SE')
       ) THEN 'stale_current_run' END
   WHEN jsonb_typeof(s.v->'score') IS DISTINCT FROM 'number' THEN 'invalid_choice_score'
   WHEN jsonb_typeof(s.v->'max_score') IS DISTINCT FROM 'number' THEN 'invalid_choice_max'
   WHEN (s.v->>'max_score')::numeric<=0 THEN 'invalid_choice_max'
   WHEN (s.v->>'score')::numeric NOT BETWEEN 0 AND (s.v->>'max_score')::numeric THEN 'choice_out_of_range'
   WHEN COALESCE(s.v->>'status','') NOT IN ('correct','partial','incorrect') THEN 'invalid_choice_status'
   WHEN (s.v->>'score')::numeric<>CASE s.v->>'status'
     WHEN 'correct' THEN (s.v->>'max_score')::numeric
     WHEN 'partial' THEN (s.v->>'max_score')::numeric/2 ELSE 0 END THEN 'choice_verdict_mismatch'
   END AS reason
 FROM snapshots s LEFT JOIN submission_judge_runs r ON r.id=s.current_run_id AND r.submission_id=s.id
 UNION ALL
 SELECT s.course_id,s.exercise_id,s.user_id,s.id,r.id,
   CASE WHEN s.choice_result IS NOT NULL THEN 'run_on_choice'
    WHEN r.status IN ('Pending','Judging','SE') THEN CASE WHEN r.score IS NOT NULL THEN 'unexpected_score' END
    WHEN r.finished_at IS NULL OR r.max_score<=0 OR r.score IS NULL OR r.score NOT BETWEEN 0 AND r.max_score THEN 'invalid_run_score'
    WHEN r.status='CE' THEN CASE WHEN r.score<>0 OR r.case_results_json IS DISTINCT FROM '[]'::jsonb THEN 'invalid_compile_score' END
    WHEN jsonb_typeof(r.case_results_json) IS DISTINCT FROM 'array' THEN 'missing_case_results'
    WHEN jsonb_array_length(r.case_results_json)<>r.testcase_count THEN 'case_count_mismatch'
    WHEN EXISTS (SELECT 1 FROM jsonb_array_elements(r.case_results_json) WITH ORDINALITY a(item,ord)
      WHERE item->'case_no' IS DISTINCT FROM to_jsonb(ord)
      OR COALESCE(item->>'status','') NOT IN ('AC','WA','TLE','MLE','RE','OLE')) THEN 'invalid_case_results'
    WHEN (r.status='AC') IS DISTINCT FROM (NOT EXISTS(SELECT 1 FROM jsonb_array_elements(r.case_results_json) item
      WHERE item->>'status'<>'AC')) THEN 'verdict_mismatch'
    WHEN r.score<>round(r.max_score::numeric*(SELECT count(*) FROM jsonb_array_elements(r.case_results_json) item
      WHERE item->>'status'='AC')/r.testcase_count,2) THEN 'case_score_mismatch'
    END
 FROM submission_judge_runs r JOIN exercise_submissions s ON s.id=r.submission_id
)
SELECT course_id,exercise_id,user_id,submission_id,run_id,reason
FROM checks WHERE reason IS NOT NULL ORDER BY course_id,submission_id,run_id
