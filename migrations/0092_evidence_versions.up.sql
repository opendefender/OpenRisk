-- #1626 — evidence versions: replace a file with a corrected one and keep the
-- old one on record.
--
-- Expand only: two nullable columns and two indexes, nothing dropped or
-- renamed, no backfill (every existing row is the current version of a chain
-- of one).
--
--   supersedes_id  on the NEW row: the version it replaces.
--   superseded_at  on the OLD row: when it stopped being the current version.
--                  A superseded row no longer covers a control.
--
-- The unique index keeps the chain linear: one version can be replaced once.
-- Several NULLs are allowed by a unique index in Postgres, so every row that
-- replaces nothing coexists.
--
-- Idempotent: AutoMigrate and database.PrepareForAutoMigrate add the same
-- columns and indexes on boot.

ALTER TABLE evidences ADD COLUMN IF NOT EXISTS supersedes_id uuid;
ALTER TABLE evidences ADD COLUMN IF NOT EXISTS superseded_at timestamptz;

CREATE UNIQUE INDEX IF NOT EXISTS uq_evidences_supersedes_id ON evidences (supersedes_id);
CREATE INDEX IF NOT EXISTS idx_evidences_superseded_at ON evidences (superseded_at);
