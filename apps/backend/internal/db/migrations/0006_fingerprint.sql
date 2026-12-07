-- What a file shows, beside what it holds (ADR 0036).
--
-- fingerprint hashes a JPEG without its metadata segments, or a clip's mdat
-- boxes alone. Two files with one fingerprint are one photo whose metadata
-- differs: in practice a copy Android handed out with its location zeroed.
-- Empty for formats it is not computed for, and on rows indexed before this
-- column, until the next scan reads them.
ALTER TABLE photos ADD COLUMN fingerprint TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_photos_fingerprint ON photos (fingerprint);
