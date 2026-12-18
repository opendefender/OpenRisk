-- Reverses 0093: the trigger, then the table. The function belongs to 0055
-- and stays.
DROP TRIGGER IF EXISTS trg_evidence_custody_append_only ON evidence_custody_events;
DROP TABLE IF EXISTS evidence_custody_events;
