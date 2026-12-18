// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

//go:build integration

package main

// #1450 — migration 0093 creates evidence_custody_events and makes it
// append-only in the database, and database.EnsureEvidenceCustodyAppendOnly
// installs the same trigger on a DB_HOST-only boot that never runs the SQL
// layer. Both paths are checked against a real Postgres.
//
// Runs in the CI "Backend Integration Tests" job (DATABASE_URL, -tags=integration).

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/database"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
)

const lastVersionBefore0093 = 92

// schema1450 opens a throwaway schema of DATABASE_URL.
func schema1450(t *testing.T) *upgradeDB {
	t.Helper()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		t.Skip("DATABASE_URL not set")
	}
	schema := "mig0093_" + strings.ReplaceAll(uuid.New().String(), "-", "")[:12]
	admin := openGorm(t, base)
	require.NoError(t, admin.Exec(fmt.Sprintf(`CREATE SCHEMA %s`, schema)).Error)
	t.Cleanup(func() { _ = admin.Exec(fmt.Sprintf(`DROP SCHEMA %s CASCADE`, schema)).Error })

	params := map[string]string{"search_path": schema}
	if parsed, err := url.Parse(base); err == nil && parsed.Query().Get("sslmode") == "" {
		params["sslmode"] = "disable"
	}
	u := &upgradeDB{dsn: withParams(t, base, params)}
	u.db = openGorm(t, u.dsn)
	return u
}

// appendCustody writes one custody event through the repository, as the
// application does.
func appendCustody(t *testing.T, db *gorm.DB) *domain.EvidenceCustodyEvent {
	t.Helper()
	repo := repository.NewGormEvidenceCustodyRepository(db, repository.NewGormAuditChainRepository(db))
	e := &domain.EvidenceCustodyEvent{
		TenantID: uuid.New(), EvidenceID: uuid.New(), EventType: domain.CustodyIngested,
		ActorType: domain.AuditActorUnattributed, OccurredAt: time.Now(),
		ContentHash: domain.ContentHashOf([]byte("proof")), HashAlgorithm: "sha256",
	}
	require.NoError(t, repo.Append(context.Background(), e))
	return e
}

func requireAppendOnly(t *testing.T, db *gorm.DB, e *domain.EvidenceCustodyEvent) {
	t.Helper()
	err := db.Exec(`UPDATE evidence_custody_events SET actor_label = 'forged' WHERE id = ? AND tenant_id = ?`, e.ID, e.TenantID).Error
	require.Error(t, err, "UPDATE must be refused")
	// check_violation (23514), raised by openrisk_audit_append_only; the
	// connection translates errors, as database.Connect does.
	require.ErrorIs(t, err, gorm.ErrCheckConstraintViolated, "%v", err)

	err = db.Exec(`DELETE FROM evidence_custody_events WHERE id = ? AND tenant_id = ?`, e.ID, e.TenantID).Error
	require.Error(t, err, "DELETE must be refused")
	require.ErrorIs(t, err, gorm.ErrCheckConstraintViolated, "%v", err)

	// The maintenance escape of the audit trail applies, transaction-scoped.
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SET LOCAL openrisk.audit_maintenance = 'on'`).Error; err != nil {
			return err
		}
		return tx.Exec(`DELETE FROM evidence_custody_events WHERE id = ? AND tenant_id = ?`, e.ID, e.TenantID).Error
	}))
}

// A DB_HOST-only boot: PrepareForAutoMigrate, AutoMigrate, the boot mirror, and
// no SQL layer. The custody table is append-only all the same.
func TestMigration0093_ComposeBootIsAppendOnly(t *testing.T) {
	u := schema1450(t)
	require.NoError(t, database.PrepareForAutoMigrate(u.db))
	require.NoError(t, u.db.AutoMigrate(schemaModels()...))
	require.NoError(t, database.EnsureEvidenceCustodyAppendOnly(u.db))
	require.NoError(t, database.EnsureEvidenceCustodyAppendOnly(u.db), "idempotent on the next boot")

	e := appendCustody(t, u.db)
	requireAppendOnly(t, u.db, e)
}

// The SQL layer alone builds the same table and trigger, on a schema whose
// evidence_custody_events table does not exist yet, and its down step removes
// them.
func TestMigration0093_SQLLayerUpAndDown(t *testing.T) {
	u := schema1450(t)
	require.NoError(t, database.PrepareForAutoMigrate(u.db))
	require.NoError(t, u.db.AutoMigrate(schemaModels()...))
	require.NoError(t, u.db.Exec(`DROP TABLE evidence_custody_events`).Error)
	m := newMigrator(t, u.dsn)
	require.NoError(t, m.Migrate(lastVersionBefore0093))

	require.NoError(t, m.Migrate(93))
	require.True(t, u.db.Migrator().HasTable("evidence_custody_events"))
	require.EqualValues(t, 1, u.count(t, `SELECT count(*) FROM pg_trigger tg JOIN pg_class c ON c.oid = tg.tgrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND tg.tgname = 'trg_evidence_custody_append_only'`))
	require.EqualValues(t, 1, u.count(t, `SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema()
		AND indexname = 'uq_evidence_custody_audit_event'`))

	// The model matches the SQL: AutoMigrate over it changes nothing it needs.
	require.NoError(t, u.db.AutoMigrate(&domain.EvidenceCustodyEvent{}))
	e := appendCustody(t, u.db)
	requireAppendOnly(t, u.db, e)

	require.NoError(t, m.Migrate(lastVersionBefore0093))
	require.False(t, u.db.Migrator().HasTable("evidence_custody_events"))
	require.EqualValues(t, 1, u.count(t, `SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = current_schema() AND p.proname = 'openrisk_audit_append_only'`),
		"0055's function stays for the audit trail")
}
