ALTER TABLE courses ADD COLUMN visibility text NOT NULL DEFAULT 'public' CHECK (visibility IN ('public','private')),
    ADD COLUMN join_code text UNIQUE CHECK (join_code ~ '^[A-Z0-9]{8}$');

CREATE TABLE chapters (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    course_id bigint NOT NULL REFERENCES courses,
    title text NOT NULL,
    sort_order integer NOT NULL DEFAULT 0,
    UNIQUE(course_id,id)
);

CREATE TABLE courseware_assets (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    course_id bigint NOT NULL REFERENCES courses,
    uploader_id bigint NOT NULL REFERENCES users,
    original_filename text NOT NULL,
    storage_key text NOT NULL UNIQUE,
    content_type text NOT NULL CHECK (content_type IN ('docx','slide_pdf','slide_pptx')),
    size_bytes bigint NOT NULL CHECK (size_bytes BETWEEN 1 AND 31457280),
    sha256 text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(course_id,id)
);
ALTER TABLE lessons ADD COLUMN chapter_id bigint,
    ADD COLUMN sort_order integer NOT NULL DEFAULT 0,
    ADD COLUMN content_type text NOT NULL DEFAULT 'markdown' CHECK (content_type IN ('markdown','slide_md','docx','slide_pdf','slide_pptx')),
    ADD COLUMN primary_asset_id bigint,
    ADD COLUMN is_free_preview boolean NOT NULL DEFAULT false,
    ADD FOREIGN KEY(course_id,chapter_id) REFERENCES chapters(course_id,id),
    ADD FOREIGN KEY(course_id,primary_asset_id) REFERENCES courseware_assets(course_id,id),
    ADD CHECK ((content_type IN ('docx','slide_pdf','slide_pptx')) = (primary_asset_id IS NOT NULL));
CREATE INDEX lessons_asset ON lessons(primary_asset_id) WHERE primary_asset_id IS NOT NULL;
