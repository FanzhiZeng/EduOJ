-- Store only typed identifiers and event names. No arbitrary request data.
CREATE TABLE platform_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    actor_id bigint REFERENCES users(id),
    action text NOT NULL CHECK(action IN (
        'audit.started','auth.register','auth.login','auth.rejected','auth.logout',
        'account.enable','account.disable','account.profile','account.password',
        'course.join','grades.export','submission.review','chapter.create','lesson.create','lesson.edit',
        'exercise.create','exercise.edit','exercise.templates','testcase.import','testcase.note'
    )),
    course_id bigint REFERENCES courses(id),
    target_type text NOT NULL CHECK(target_type IN ('platform','user','course','chapter','lesson','exercise','testcase','submission')),
    target_id bigint CHECK(target_id>0),
    CHECK ((actor_id IS NULL) = (action IN ('auth.rejected','audit.started')))
);
CREATE INDEX platform_events_time ON platform_events(occurred_at DESC,id DESC);
CREATE INDEX platform_events_actor ON platform_events(actor_id,occurred_at DESC);
CREATE INDEX platform_events_course ON platform_events(course_id,occurred_at DESC);
INSERT INTO platform_events(action,target_type) VALUES('audit.started','platform');

-- Read existing sources in place. Never copy arbitrary metadata, free-text
-- reasons, credentials, student solutions or file contents into this projection.
CREATE VIEW global_audit_v17 AS
SELECT 'platform'::text AS source,id AS event_id,occurred_at,actor_id,action,course_id,
       target_type,target_id,NULL::bigint AS revision,NULL::text AS previous_role,NULL::text AS new_role
FROM platform_events WHERE action<>'audit.started'
UNION ALL
SELECT 'course',id,created_at,actor_id,
       CASE WHEN action='course.learning_access' THEN
         CASE meta_json->>'learning_open' WHEN 'true' THEN 'course.open' WHEN 'false' THEN 'course.close' ELSE 'course.learning_access' END
       WHEN action IN ('course.create','course.settings','course.archive','course.restore','course.delete',
        'member.change','exercise.grading','content.visibility','demo.v3.stage','demo.v3.publish') THEN action
       ELSE 'course.other' END,
       course_id,CASE WHEN target_type IN ('user','chapter','lesson','exercise','course') THEN target_type ELSE 'object' END,
       target_id,course_revision,
       CASE WHEN action='member.change' AND meta_json->>'before' IN ('teacher','ta','student') THEN meta_json->>'before' END,
       CASE WHEN action='member.change' AND meta_json->>'after' IN ('teacher','ta','student') THEN meta_json->>'after' END
FROM audit_logs
UNION ALL
SELECT 'reset',id,created_at,actor_id,CASE WHEN actor_id IS NULL THEN 'account.recover' ELSE 'account.reset' END,
       NULL,'user',user_id,NULL,NULL,NULL FROM account_password_resets
UNION ALL
SELECT 'testcase',v.id,v.changed_at,v.actor_id,CASE WHEN v.is_public THEN 'testcase.show' ELSE 'testcase.hide' END,
       e.course_id,'testcase',v.testcase_id,NULL,NULL,NULL
FROM testcase_visibility_changes v JOIN oj_testcases t ON t.id=v.testcase_id JOIN exercises e ON e.id=t.exercise_id
UNION ALL
SELECT 'run',r.id,r.requested_at,r.triggered_by,'judge.rejudge',
       s.course_id,'submission',s.id,NULL,NULL,NULL
FROM submission_judge_runs r JOIN exercise_submissions s ON s.id=r.submission_id WHERE r.trigger_type='rejudge'
UNION ALL
SELECT 'asset',id,created_at,uploader_id,'asset.upload',course_id,'asset',id,NULL,NULL,NULL FROM courseware_assets;
