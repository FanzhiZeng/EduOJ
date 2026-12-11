CREATE TABLE demo_course_revisions (
    slug text NOT NULL,
    revision integer NOT NULL CHECK (revision > 0),
    course_id bigint NOT NULL REFERENCES courses,
    PRIMARY KEY (slug, revision)
);
