-- Formerly invisible questions with no submissions have no grade to preserve.
UPDATE exercises e SET purpose='practice'
FROM lessons l JOIN courses c ON c.id=l.course_id
WHERE l.id=e.lesson_id AND c.deleted_at IS NULL AND e.purpose='graded'
  AND (NOT e.is_published OR NOT l.is_published OR c.status='draft')
  AND NOT EXISTS (SELECT 1 FROM exercise_submissions s WHERE s.exercise_id=e.id);

-- Keep review evidence after soft deletion, but only gate accessible courses.
-- Unknown flags must block even if the corresponding review row was lost.
CREATE OR REPLACE VIEW upgrade_review_v14 AS
SELECT q.course_id,NULL::bigint AS exercise_id,NULL::bigint AS user_id,NULL::bigint AS submission_id,
       q.reason,q.old_status,q.old_visibility,q.had_code
FROM course_upgrade_review q JOIN courses c ON c.id=q.course_id
WHERE q.reviewed_at IS NULL AND c.deleted_at IS NULL
UNION ALL
SELECT e.course_id,e.id,NULL,NULL,q.reason,NULL,NULL,NULL
FROM exercise_upgrade_review q JOIN exercises e ON e.id=q.exercise_id
JOIN courses c ON c.id=e.course_id
WHERE q.reviewed_at IS NULL AND c.deleted_at IS NULL
UNION ALL
SELECT s.course_id,s.exercise_id,s.user_id,s.id,coalesce(q.reason,'unknown_trial_flag'),NULL,NULL,NULL
FROM exercise_submissions s JOIN courses c ON c.id=s.course_id
LEFT JOIN submission_upgrade_review q ON q.submission_id=s.id
WHERE c.deleted_at IS NULL AND (s.is_trial IS NULL OR
    (q.submission_id IS NOT NULL AND q.reviewed_at IS NULL));

CREATE INDEX submissions_unknown_trial ON exercise_submissions(id) WHERE is_trial IS NULL;
