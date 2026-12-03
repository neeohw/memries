-- Memries holds no passwords: a forward-auth proxy authenticates, and this
-- server reads who it says is asking (ADR 0032). The column outlived that
-- because dropping it used to mean wiping the catalog; it is the first schema
-- change made as a migration instead (ADR 0014).
--
-- Not indexed and in no constraint, so SQLite (3.35+) drops it in place,
-- without the copy-and-rename table rebuild.
ALTER TABLE users DROP COLUMN password_hash;
