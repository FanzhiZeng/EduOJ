ALTER TABLE exercise_submissions DROP CONSTRAINT exercise_submissions_language_check;
ALTER TABLE exercise_submissions
    ADD CHECK (language IN ('c','cpp','python3')),
    ADD COLUMN template_version integer;
ALTER TABLE oj_problems
    ADD COLUMN allowed_languages text[] NOT NULL DEFAULT ARRAY['python3','c','cpp'],
    ADD COLUMN template_version integer NOT NULL DEFAULT 1,
    ADD CHECK (cardinality(allowed_languages)>0 AND allowed_languages <@ ARRAY['python3','c','cpp']);
CREATE TABLE oj_problem_templates (
    exercise_id bigint NOT NULL REFERENCES oj_problems(exercise_id),
    language text NOT NULL CHECK (language IN ('c','cpp','python3')),
    starter_code text NOT NULL,
    PRIMARY KEY(exercise_id,language)
);
ALTER TABLE submission_judge_runs ADD COLUMN compile_output text NOT NULL DEFAULT '';
