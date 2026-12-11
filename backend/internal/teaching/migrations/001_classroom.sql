CREATE TABLE users (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    username text NOT NULL UNIQUE,
    email text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    display_name text NOT NULL,
    global_role text NOT NULL DEFAULT 'user' CHECK (global_role IN ('user', 'admin')),
    is_active boolean NOT NULL DEFAULT true
);

CREATE TABLE courses (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug text NOT NULL UNIQUE,
    title text NOT NULL,
    description text NOT NULL DEFAULT '',
    created_by bigint NOT NULL REFERENCES users,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'archived'))
);
CREATE TABLE course_members (
    course_id bigint NOT NULL REFERENCES courses,
    user_id bigint NOT NULL REFERENCES users,
    role text NOT NULL CHECK (role IN ('teacher', 'ta', 'student')),
    PRIMARY KEY (course_id, user_id)
);
CREATE INDEX course_members_by_user ON course_members (user_id, course_id);

CREATE TABLE lessons (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    course_id bigint NOT NULL REFERENCES courses,
    title text NOT NULL,
    content_md text NOT NULL,
    is_published boolean NOT NULL DEFAULT false,
    UNIQUE (course_id, id)
);
CREATE TABLE exercises (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    course_id bigint NOT NULL,
    lesson_id bigint NOT NULL,
    title text NOT NULL,
    prompt_md text NOT NULL,
    max_score integer NOT NULL CHECK (max_score > 0),
    grading_rule_version integer NOT NULL DEFAULT 1,
    is_published boolean NOT NULL DEFAULT false,
    FOREIGN KEY (course_id, lesson_id) REFERENCES lessons (course_id, id),
    UNIQUE (course_id, id)
);
CREATE TABLE oj_problems (
    exercise_id bigint PRIMARY KEY REFERENCES exercises,
    time_limit_ms integer NOT NULL CHECK (time_limit_ms BETWEEN 1 AND 60000),
    memory_limit_mb integer NOT NULL CHECK (memory_limit_mb BETWEEN 1 AND 512),
    testcase_version integer NOT NULL DEFAULT 1 CHECK (testcase_version > 0),
    samples_json jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(samples_json) = 'array')
);
CREATE TABLE oj_testcases (
    exercise_id bigint NOT NULL REFERENCES oj_problems,
    testcase_version integer NOT NULL CHECK (testcase_version > 0),
    case_no integer NOT NULL CHECK (case_no > 0),
    input_rel_path text NOT NULL,
    output_rel_path text NOT NULL,
    is_public boolean NOT NULL DEFAULT false,
    note text NOT NULL DEFAULT '',
    PRIMARY KEY (exercise_id, testcase_version, case_no)
);

CREATE TABLE exercise_submissions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    course_id bigint NOT NULL,
    exercise_id bigint NOT NULL,
    user_id bigint NOT NULL REFERENCES users,
    language text NOT NULL CHECK (language = 'python3'),
    source_code text NOT NULL CHECK (octet_length(source_code) BETWEEN 1 AND 65536),
    current_run_id bigint,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (course_id, exercise_id) REFERENCES exercises (course_id, id)
);
CREATE INDEX submissions_by_student ON exercise_submissions (course_id, user_id, id DESC);

CREATE TABLE submission_judge_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    submission_id bigint NOT NULL REFERENCES exercise_submissions,
    testcase_version integer NOT NULL,
    grading_rule_version integer NOT NULL,
    time_limit_ms integer NOT NULL CHECK (time_limit_ms > 0),
    memory_limit_mb integer NOT NULL CHECK (memory_limit_mb > 0),
    testcase_count integer NOT NULL CHECK (testcase_count > 0),
    max_score integer NOT NULL CHECK (max_score > 0),
    status text NOT NULL DEFAULT 'Pending'
      CHECK (status IN ('Pending','Judging','AC','WA','TLE','MLE','RE','CE','OLE','SE')),
    claim_attempt bigint NOT NULL DEFAULT 0,
    claimed_by text,
    lease_expires_at timestamptz,
    score numeric(10,2),
    case_results_json jsonb,
    finished_at timestamptz,
    UNIQUE (submission_id, id)
);
ALTER TABLE exercise_submissions ADD FOREIGN KEY (id, current_run_id)
    REFERENCES submission_judge_runs (submission_id, id);
CREATE INDEX runs_expiring ON submission_judge_runs (lease_expires_at) WHERE status = 'Judging';
CREATE TABLE judge_jobs (
    run_id bigint PRIMARY KEY REFERENCES submission_judge_runs,
    dispatch_status text NOT NULL DEFAULT 'pending'
      CHECK (dispatch_status IN ('pending','dispatched','done')),
    dispatch_attempts bigint NOT NULL DEFAULT 0,
    next_retry_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX jobs_ready ON judge_jobs (next_retry_at, run_id) WHERE dispatch_status <> 'done';

CREATE VIEW exercise_grades AS
SELECT s.course_id, s.exercise_id, s.user_id, max(r.score) AS score
FROM exercise_submissions s
JOIN submission_judge_runs r ON r.id = s.current_run_id
WHERE r.finished_at IS NOT NULL AND r.status <> 'SE'
GROUP BY s.course_id, s.exercise_id, s.user_id;
