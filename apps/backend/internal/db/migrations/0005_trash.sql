-- Deleted items (ADR 0035).
--
-- A photo an admin deletes has its file moved to `.memries-trash/` in its
-- Folder and its row soft-deleted, as a pruned photo's is. This row is what
-- tells the two apart: where the file came from, where it is now, and when it
-- was deleted, so it can be restored until the trash is emptied 60 days on.
CREATE TABLE IF NOT EXISTS trash (
  photo_key  TEXT PRIMARY KEY,
  from_path  TEXT NOT NULL,
  trash_path TEXT NOT NULL,
  trashed_at BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_trash_at ON trash (trashed_at);
