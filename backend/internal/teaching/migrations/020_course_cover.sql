-- Original user filenames are never served or stored.
ALTER TABLE courses ADD COLUMN cover_key text
 CHECK (cover_key IS NULL OR cover_key ~ '^[0-9a-f]{64}[.]jpg$');
