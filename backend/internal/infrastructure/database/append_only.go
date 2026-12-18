// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package database

import (
	"gorm.io/gorm"

	"github.com/opendefender/openrisk/internal/infrastructure/tenantguard"
)

// EnsureEvidenceCustodyAppendOnly mirrors the trigger of
// migrations/0093_evidence_custody (#1450): UPDATE and DELETE on
// evidence_custody_events are refused unless the session set the audit
// maintenance GUC, exactly as for the audit trail (0055).
//
// It MUST run after AutoMigrate, which creates the table: the compose files
// boot with DB_HOST and no DATABASE_URL, which skips the SQL layer, and the
// custody log would otherwise be append-only by application discipline only.
// Idempotent; a no-op outside Postgres and while the table does not exist.
func EnsureEvidenceCustodyAppendOnly(db *gorm.DB) error {
	db = tenantguard.CrossTenant(db, "boot schema preparation installs a trigger before any session exists")
	if db.Dialector.Name() != "postgres" || !db.Migrator().HasTable("evidence_custody_events") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, stmt := range []string{
			`CREATE OR REPLACE FUNCTION openrisk_audit_append_only() RETURNS trigger AS $$
BEGIN
    IF current_setting('openrisk.audit_maintenance', true) = 'on' THEN
        RETURN COALESCE(NEW, OLD);
    END IF;
    RAISE EXCEPTION 'audit trail is append-only: % on % is not permitted', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'check_violation';
END;
$$ LANGUAGE plpgsql`,
			`DROP TRIGGER IF EXISTS trg_evidence_custody_append_only ON evidence_custody_events`,
			`CREATE TRIGGER trg_evidence_custody_append_only
    BEFORE UPDATE OR DELETE ON evidence_custody_events
    FOR EACH ROW EXECUTE FUNCTION openrisk_audit_append_only()`,
		} {
			if err := tx.Exec(stmt).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
