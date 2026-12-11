-- Reverses 0092: the indexes first, then the added columns.
DROP INDEX IF EXISTS idx_evidences_superseded_at;
DROP INDEX IF EXISTS uq_evidences_supersedes_id;

ALTER TABLE evidences DROP COLUMN IF EXISTS superseded_at;
ALTER TABLE evidences DROP COLUMN IF EXISTS supersedes_id;
