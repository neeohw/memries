-- What the last Index run could not read, so the interface can say more than
-- a count (ADR 0023).
--
-- A new file rather than an edit to 0001: this is additive, so it applies to
-- an existing catalog without a backfill and without the delete-and-reindex
-- that editing the schema in place costs (ADR 0020). There is no migration
-- machinery here to disagree with — the runner simply has one more file it
-- has not applied yet.
--
-- Rows describe the latest run only: a run clears them before it starts. So
-- this does not grow without bound, and `path` can be the key — a file fails
-- at most once in a run.
CREATE TABLE IF NOT EXISTS index_failures (
  path      TEXT PRIMARY KEY,
  -- "file" for one unreadable photo, "source" for a whole folder that could
  -- not be walked. They are counted together in `failed` but they are not the
  -- same news, and a reader looking at the list wants to know which.
  kind      TEXT NOT NULL DEFAULT 'file',
  error     TEXT NOT NULL DEFAULT '',
  failed_at BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_index_failures_at ON index_failures (failed_at);
