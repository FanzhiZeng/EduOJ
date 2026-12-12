-- Expand the v1.4 schema without dropping the legacy API's columns or views.
-- 001-010 stay byte-for-byte stable. Apply with API and worker writes drained.
CREATE TABLE course_upgrade_review (
    course_id bigint PRIMARY KEY REFERENCES courses,
    old_status text NOT NULL,
    old_visibility text NOT NULL,
    had_code boolean NOT NULL,
    reason text NOT NULL,
    reviewed_at timestamptz
);
INSERT INTO course_upgrade_review(course_id,old_status,old_visibility,had_code,reason)
SELECT id,status,visibility,join_code IS NOT NULL,
       CASE WHEN status='archived' THEN 'unknown_previous_access' ELSE 'draft_kept_private' END
FROM courses WHERE deleted_at IS NULL AND
    (status='archived' OR (status='draft' AND (visibility='public' OR join_code IS NOT NULL)));

ALTER TABLE courses
    ALTER COLUMN visibility SET DEFAULT 'private',
    ADD COLUMN enrollment_mode text NOT NULL DEFAULT 'manual',
    ADD COLUMN learning_open boolean NOT NULL DEFAULT false,
    ADD COLUMN archived_at timestamptz,
    ADD COLUMN revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0);

-- A legacy archive has no original timestamp. This records migration time,
-- not a reconstructed event. course_upgrade_review preserves that distinction.
UPDATE courses SET
    archived_at=CASE WHEN status='archived' AND deleted_at IS NULL THEN transaction_timestamp() END,
    learning_open=(status='published' AND deleted_at IS NULL),
    visibility=CASE WHEN status='draft' THEN 'private' ELSE visibility END,
    enrollment_mode=CASE
      WHEN status<>'published' OR deleted_at IS NOT NULL THEN 'manual'
      WHEN join_code IS NOT NULL THEN 'invite'
      WHEN visibility='public' THEN 'self'
      ELSE 'manual' END,
    join_code=CASE WHEN status='published' AND deleted_at IS NULL THEN join_code END;
ALTER TABLE courses ADD CONSTRAINT course_enrollment_valid CHECK (
    enrollment_mode IN ('manual','self','invite')
    AND (enrollment_mode='invite')=(join_code IS NOT NULL)
    AND (enrollment_mode<>'self' OR visibility='public')
    AND ((archived_at IS NULL AND deleted_at IS NULL) OR enrollment_mode='manual')
);

-- Only pre-existing chapters and courseware inherit their old parent visibility.
ALTER TABLE chapters ADD COLUMN is_visible boolean NOT NULL DEFAULT true,
    ADD COLUMN is_free_preview boolean NOT NULL DEFAULT false;
ALTER TABLE chapters ALTER COLUMN is_visible SET DEFAULT false;
ALTER TABLE lessons ADD COLUMN is_visible boolean NOT NULL DEFAULT false,
    ADD COLUMN asset_visible boolean NOT NULL DEFAULT true;
UPDATE lessons SET is_visible=is_published;
ALTER TABLE lessons ALTER COLUMN asset_visible SET DEFAULT false;
ALTER TABLE exercises ADD COLUMN is_visible boolean NOT NULL DEFAULT false,
    ADD COLUMN purpose text NOT NULL DEFAULT 'graded' CHECK (purpose IN ('practice','graded'));
UPDATE exercises SET is_visible=is_published;
ALTER TABLE exercises ALTER COLUMN purpose SET DEFAULT 'practice';

CREATE TABLE audit_logs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id bigint NOT NULL REFERENCES users,
    course_id bigint NOT NULL REFERENCES courses,
    course_revision bigint NOT NULL CHECK (course_revision>0),
    action text NOT NULL, target_type text NOT NULL, target_id bigint NOT NULL,
    meta_json jsonb NOT NULL CHECK (jsonb_typeof(meta_json)='object'),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_by_course ON audit_logs(course_id,course_revision,id);

-- Preserve uncertain roles as unknown, rather than reclassifying old student
-- work when a user has become a teacher or left a course. No usernames in SQL.
ALTER TABLE exercise_submissions ADD COLUMN is_trial boolean;
CREATE TABLE submission_upgrade_review (
    submission_id bigint PRIMARY KEY REFERENCES exercise_submissions,
    reason text NOT NULL,
    reviewed_at timestamptz
);
WITH evidence(course_id,user_id) AS (
    SELECT course_id,uploader_id FROM courseware_assets
    UNION SELECT e.course_id,v.actor_id FROM testcase_visibility_changes v
      JOIN oj_testcases t ON t.id=v.testcase_id JOIN exercises e ON e.id=t.exercise_id
    UNION SELECT s.course_id,r.triggered_by FROM submission_judge_runs r
      JOIN exercise_submissions s ON s.id=r.submission_id WHERE r.triggered_by IS NOT NULL
    UNION SELECT id,created_by FROM courses
)
INSERT INTO submission_upgrade_review(submission_id,reason)
SELECT s.id, CASE WHEN m.role IS NULL THEN 'not_enrolled'
        WHEN m.role<>'student' THEN 'staff_now' ELSE 'past_staff_activity' END
FROM exercise_submissions s JOIN users u ON u.id=s.user_id
LEFT JOIN course_members m ON m.course_id=s.course_id AND m.user_id=s.user_id
LEFT JOIN evidence h ON h.course_id=s.course_id AND h.user_id=s.user_id
WHERE u.global_role<>'admin' AND (m.role IS DISTINCT FROM 'student' OR h.user_id IS NOT NULL);
UPDATE exercise_submissions s SET is_trial=(u.global_role='admin') FROM users u
WHERE s.user_id=u.id AND NOT EXISTS (
    SELECT 1 FROM submission_upgrade_review q WHERE q.submission_id=s.id
);

-- Old snapshots can contain strings, JSON nulls or missing keys. Never cast
-- until the JSON type is known and never let SQL NULL satisfy a score check.
CREATE FUNCTION eduoj_choice_valid(v jsonb) RETURNS boolean
LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT CASE WHEN jsonb_typeof(v->'score')='number' AND jsonb_typeof(v->'max_score')='number'
    AND v->>'status' IN ('correct','partial','incorrect') THEN
   (v->>'max_score')::numeric > 0
   AND (v->>'score')::numeric BETWEEN 0 AND (v->>'max_score')::numeric
   ELSE false END
$$;
ALTER TABLE exercise_submissions ADD CONSTRAINT valid_choice_snapshot
    CHECK (choice_result IS NULL OR eduoj_choice_valid(choice_result)) NOT VALID;
ALTER TABLE exercise_submissions VALIDATE CONSTRAINT valid_choice_snapshot;

CREATE FUNCTION eduoj_passed_cases(v jsonb, n integer) RETURNS integer
LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT CASE WHEN count(*)=n AND bool_and(
    (item->'case_no'=to_jsonb(ord) AND item->>'status' IN ('AC','WA','TLE','MLE','RE','OLE')) IS TRUE
 ) THEN count(*) FILTER (WHERE item->>'status'='AC')::integer END
 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(v)='array' THEN v ELSE '[]' END)
      WITH ORDINALITY AS items(item,ord)
$$;
ALTER TABLE submission_judge_runs ADD CONSTRAINT valid_run_snapshot CHECK (
 CASE WHEN status IN ('Pending','Judging','SE') THEN score IS NULL
      WHEN status='CE' THEN finished_at IS NOT NULL AND score IS NOT DISTINCT FROM 0
      ELSE (finished_at IS NOT NULL AND score BETWEEN 0 AND max_score AND
       (status='AC')=(eduoj_passed_cases(case_results_json,testcase_count)=testcase_count)) IS TRUE END
) NOT VALID;
ALTER TABLE submission_judge_runs VALIDATE CONSTRAINT valid_run_snapshot;

-- Side-by-side with exercise_grades until the report consumers are switched.
-- A raw effective result is independent of visibility, membership and purpose.
CREATE VIEW submission_scores_v14 AS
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
  round(earned*max_score*100/NULLIF(possible,0))::bigint AS score_cents,passed
FROM ratios WHERE possible>0 AND earned BETWEEN 0 AND possible;

CREATE VIEW exercise_grades_v14 AS
SELECT course_id,exercise_id,user_id,is_trial,max(score_cents) AS score_cents,bool_or(passed) AS passed
FROM submission_scores_v14
WHERE is_trial IS NOT NULL
GROUP BY course_id,exercise_id,user_id,is_trial;
