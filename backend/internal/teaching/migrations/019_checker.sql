-- NULL preserves the legacy comparator for existing problems and in-flight runs.
CREATE TABLE checker_sources (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    digest bytea NOT NULL UNIQUE,
    code text NOT NULL CHECK (octet_length(code) BETWEEN 1 AND 65536),
    CHECK (digest = sha256(convert_to(code,'UTF8')))
);
ALTER TABLE oj_problems ADD COLUMN checker_id bigint REFERENCES checker_sources;
ALTER TABLE bank_versions ADD COLUMN checker_id bigint REFERENCES checker_sources;
ALTER TABLE submission_judge_runs ADD COLUMN checker_id bigint REFERENCES checker_sources;

-- One bounded, owner-only compile slot per user. Replace only a finished or
-- abandoned request. Successful compilation never stores executable bytes here.
CREATE TABLE checker_builds (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id bigint NOT NULL UNIQUE REFERENCES users(id),
    digest bytea NOT NULL,
    code text CHECK (octet_length(code) BETWEEN 1 AND 65536),
    status text NOT NULL DEFAULT 'Pending' CHECK (status IN ('Pending','Compiling','OK','CE','SE')),
    message text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    attempt integer NOT NULL DEFAULT 0
);
CREATE INDEX pending_checker_builds ON checker_builds(created_at) WHERE status IN ('Pending','Compiling');
