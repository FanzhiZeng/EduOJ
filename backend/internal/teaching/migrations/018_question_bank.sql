-- An exercise is either a private source or a course placement, never both.
ALTER TABLE exercises
  ALTER COLUMN course_id DROP NOT NULL,
  ALTER COLUMN lesson_id DROP NOT NULL,
  ADD COLUMN bank_owner_id bigint REFERENCES users(id),
  ADD COLUMN bank_version_id bigint,
  ADD COLUMN bank_revision bigint NOT NULL DEFAULT 1,
  ADD COLUMN bank_updated_at timestamptz NOT NULL DEFAULT now(),
  ADD CONSTRAINT exercise_location CHECK (
     (bank_owner_id IS NULL AND course_id IS NOT NULL AND lesson_id IS NOT NULL) OR
     (bank_owner_id IS NOT NULL AND course_id IS NULL AND lesson_id IS NULL AND bank_version_id IS NULL
       AND purpose='practice' AND NOT is_published AND NOT is_visible)
  );
CREATE INDEX exercise_owner ON exercises(bank_owner_id,bank_updated_at DESC) WHERE bank_owner_id IS NOT NULL;
-- Store the statement, choice answers or public examples and templates once
-- for each referenced revision. Later author edits only change the draft.
CREATE TABLE bank_versions (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 source_id bigint NOT NULL REFERENCES exercises(id),
 revision bigint NOT NULL,
 title text NOT NULL, prompt_md text NOT NULL, type text NOT NULL,
 choice_config jsonb, samples_json jsonb, starter_codes jsonb, testcase_version integer,
 time_limit_ms integer, memory_limit_mb integer, allowed_languages text[],
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(source_id,revision)
);
ALTER TABLE exercises ADD FOREIGN KEY(bank_version_id) REFERENCES bank_versions(id);
ALTER TABLE oj_testcases ADD COLUMN source_testcase_id bigint REFERENCES oj_testcases(id);
CREATE VIEW course_exercises_v18 AS
 SELECT e.id,e.course_id,e.lesson_id,e.title,coalesce(v.prompt_md,e.prompt_md) AS prompt_md,
 e.max_score,e.grading_rule_version,e.is_published,e.type,coalesce(v.choice_config,e.choice_config) AS choice_config,
 e.is_visible,e.purpose,e.chapter_id,e.effective_visible,v.source_id,v.revision AS source_revision,
 v.samples_json AS source_samples,v.starter_codes AS source_templates
 FROM exercise_access_v14 e JOIN exercises link ON link.id=e.id LEFT JOIN bank_versions v ON v.id=link.bank_version_id;
CREATE INDEX exercise_source ON exercises(bank_version_id) WHERE bank_version_id IS NOT NULL;

-- Reuse the existing queue and sandbox without inventing a course or an enrollment.
ALTER TABLE exercise_submissions
  ALTER COLUMN course_id DROP NOT NULL,
  ADD CONSTRAINT trial_exercise_id FOREIGN KEY(exercise_id) REFERENCES exercises(id),
  ADD CONSTRAINT standalone_submission CHECK
    (course_id IS NOT NULL OR (is_trial IS TRUE AND language IS NOT NULL));

CREATE TABLE bank_grants (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 exercise_id bigint NOT NULL REFERENCES exercises(id),
 user_id bigint NOT NULL REFERENCES users(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 revoked_at timestamptz
);
CREATE UNIQUE INDEX current_grant ON bank_grants(user_id,exercise_id) WHERE revoked_at IS NULL;

-- Grant events refer to the recipient via target_id. The source exercise is
-- identified by the grant row. These events contain no answers or test data.
CREATE VIEW global_audit_v18 AS
 SELECT * FROM global_audit_v17
 UNION ALL
 SELECT 'share',g.id,g.created_at,e.bank_owner_id,'bank.grant',NULL,'user',g.user_id,NULL,NULL,NULL
 FROM bank_grants g JOIN exercises e ON e.id=g.exercise_id
 UNION ALL
 SELECT 'revoke',g.id,g.revoked_at,e.bank_owner_id,'bank.revoke',NULL,'user',g.user_id,NULL,NULL,NULL
 FROM bank_grants g JOIN exercises e ON e.id=g.exercise_id WHERE g.revoked_at IS NOT NULL;
