-- #1450 — chain of custody of evidence.
--
-- One append-only row per custody event of an artefact: ingested, re_collected,
-- accessed, integrity_alert ("transferred" is reserved for #489 and never
-- written yet). Each row carries the SHA-256 of its own canonical payload
-- (record_hash) and the id of the audit_events entry written with it in the same
-- transaction, whose "after" holds that same record_hash. An edit to a row
-- breaks its record_hash; an edit to the audit entry breaks the audit chain.
--
-- Expand only: a new table, its indexes and a trigger, nothing else touched.
-- No foreign key to evidences: an artefact's custody outlives the artefact
-- (the org-deletion purger keeps it with the audit trail).
--
-- Append-only at the database level, with the same function and the same
-- maintenance escape as the audit trail (0055). Only Postgres enforces it.
--
-- Idempotent: AutoMigrate creates the same table on boot, and
-- database.PrepareForAutoMigrate installs the same trigger on boots that skip
-- the SQL migrations.

CREATE TABLE IF NOT EXISTS evidence_custody_events (
    id              uuid         PRIMARY KEY,
    tenant_id       uuid         NOT NULL,
    evidence_id     uuid         NOT NULL,
    event_type      varchar(32)  NOT NULL,
    actor_type      varchar(16)  NOT NULL,
    actor_id        uuid,
    actor_label     varchar(128),
    occurred_at     timestamptz  NOT NULL,
    content_hash    varchar(128),
    hash_algorithm  varchar(16),
    note            text,
    audit_event_id  uuid         NOT NULL,
    record_hash     varchar(64)  NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_evidence_custody_tenant_evidence
    ON evidence_custody_events (tenant_id, evidence_id, occurred_at);
CREATE UNIQUE INDEX IF NOT EXISTS uq_evidence_custody_audit_event
    ON evidence_custody_events (audit_event_id);

-- 0055 defines the function; redefined identically so this file stands alone.
CREATE OR REPLACE FUNCTION openrisk_audit_append_only() RETURNS trigger AS $$
BEGIN
    IF current_setting('openrisk.audit_maintenance', true) = 'on' THEN
        RETURN COALESCE(NEW, OLD);
    END IF;
    RAISE EXCEPTION 'audit trail is append-only: % on % is not permitted', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'check_violation';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_evidence_custody_append_only ON evidence_custody_events;
CREATE TRIGGER trg_evidence_custody_append_only
    BEFORE UPDATE OR DELETE ON evidence_custody_events
    FOR EACH ROW EXECUTE FUNCTION openrisk_audit_append_only();
