ALTER TABLE oj_testcases ADD COLUMN id bigint GENERATED ALWAYS AS IDENTITY UNIQUE;
ALTER TABLE oj_testcases
    ADD COLUMN input_bytes bigint CHECK (input_bytes >= 0),
    ADD COLUMN output_bytes bigint CHECK (output_bytes >= 0);
CREATE TABLE testcase_visibility_changes (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    testcase_id bigint NOT NULL REFERENCES oj_testcases(id),
    actor_id bigint NOT NULL REFERENCES users(id),
    is_public boolean NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now()
);
