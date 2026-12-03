-- Photo upload (ADR 0033).
--
-- accept_uploads marks the one local Folder whose `upload/` directory
-- receives what readers upload. 0 or 1, as an integer so both dialects read
-- it the same way; the store keeps it to one row.
ALTER TABLE sources ADD COLUMN accept_uploads INTEGER NOT NULL DEFAULT 0;

-- upload_session marks a reader's "Last upload" Album and holds the id of the
-- upload session that last filled it. Empty on every other Album. A request
-- carrying a different session id empties the Album and takes it over, so the
-- Album always holds the reader's most recent upload and nothing older.
ALTER TABLE albums ADD COLUMN upload_session TEXT NOT NULL DEFAULT '';
