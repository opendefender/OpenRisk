// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package database

import (
	"fmt"

	"gorm.io/gorm"

	"github.com/opendefender/openrisk/internal/infrastructure/tenantguard"
)

// PrepareForAutoMigrate performs the data repairs that AutoMigrate cannot do
// for itself, and MUST run before it.
//
// WHY THIS EXISTS. AutoMigrate creates the indexes declared by the model tags,
// but it will not touch row data. When a model gains a UNIQUE index over a
// column that already exists and is populated — as audit_events did when the
// hash chain introduced `sequence` — AutoMigrate tries to create the index,
// Postgres rejects it because the legacy rows collide, and the whole boot
// fails with "duplicated key not allowed". The server then refuses to start
// against any database that has pre-existing data.
//
// The SQL migrations do handle this (0048 backfills sequences before creating
// the index). But AutoMigrate runs on every boot regardless of whether
// golang-migrate has been able to apply them, so a deployment whose migration
// chain is behind — or blocked — cannot come up at all. That is a bad failure:
// the operator sees a database error, not the migration problem behind it.
//
// Everything here must be IDEMPOTENT and safe to run on a fresh database.
func PrepareForAutoMigrate(db *gorm.DB) error {
	if err := backfillAuditSequences(db); err != nil {
		return fmt.Errorf("audit_events: %w", err)
	}
	if err := backfillRefreshTokenFamilies(db); err != nil {
		return fmt.Errorf("refresh_tokens: %w", err)
	}
	if err := prepareMembershipIntegrity(db); err != nil {
		return fmt.Errorf("organization_members: %w", err)
	}
	if err := prepareVendorAssessmentTokens(db); err != nil {
		return fmt.Errorf("vendor_assessment_tokens: %w", err)
	}
	if err := prepareOnboardingProgressPerOrg(db); err != nil {
		return fmt.Errorf("onboarding_progress: %w", err)
	}
	if err := backfillPersonalAccessTokenTenant(db); err != nil {
		return fmt.Errorf("personal_access_tokens: %w", err)
	}
	if err := prepareMitigationOverdueReminder(db); err != nil {
		return fmt.Errorf("mitigations: %w", err)
	}
	if err := retireStarterPlan(db); err != nil {
		return fmt.Errorf("organizations: %w", err)
	}
	if err := prepareScanJobType(db); err != nil {
		return fmt.Errorf("scan_jobs: %w", err)
	}
	if err := prepareRealtimeOutbox(db); err != nil {
		return fmt.Errorf("realtime_events: %w", err)
	}
	if err := prepareEvidenceRecordIntegrity(db); err != nil {
		return fmt.Errorf("evidences: %w", err)
	}
	if err := prepareEvidenceVersions(db); err != nil {
		return fmt.Errorf("evidences: %w", err)
	}
	return nil
}

// prepareEvidenceVersions mirrors migrations/0092_evidence_versions (#1626): the
// two nullable version-chain columns and their indexes. There is no backfill, so
// AutoMigrate would add the same columns alone; the mirror is kept so the unique
// index that keeps a chain linear exists under the same name whichever layer
// built the schema. Idempotent; a no-op outside Postgres and on a fresh database.
func prepareEvidenceVersions(db *gorm.DB) error {
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	if !db.Migrator().HasTable("evidences") || db.Migrator().HasColumn("evidences", "supersedes_id") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, stmt := range []string{
			`ALTER TABLE evidences ADD COLUMN IF NOT EXISTS supersedes_id uuid`,
			`ALTER TABLE evidences ADD COLUMN IF NOT EXISTS superseded_at timestamptz`,
			`CREATE UNIQUE INDEX IF NOT EXISTS uq_evidences_supersedes_id ON evidences (supersedes_id)`,
			`CREATE INDEX IF NOT EXISTS idx_evidences_superseded_at ON evidences (superseded_at)`,
		} {
			if err := tx.Exec(stmt).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// prepareEvidenceRecordIntegrity adds the record-integrity columns of evidences
// (#554) and backfills collection_method from source and the observation period
// from collected_at, so a legacy row never reads as an empty method.
//
// It has to happen here, not only in migrations/0088: the compose files boot
// with DB_HOST and no DATABASE_URL, which skips the SQL layer, and AutoMigrate
// alone would leave every existing row with an empty method. content_hash is
// deliberately not backfilled (a legacy blob was never hashed; those rows are
// served flagged unverified).
//
// Runs once: only while collection_method does not exist yet; a late replay of
// the SQL migration is a no-op because it touches only rows still empty. A
// no-op outside Postgres and on a fresh database.
func prepareEvidenceRecordIntegrity(db *gorm.DB) error {
	// Boot schema preparation maintains every tenant's rows before any session exists.
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	if !db.Migrator().HasTable("evidences") || db.Migrator().HasColumn("evidences", "collection_method") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, col := range []string{
			"content_hash varchar(64) NOT NULL DEFAULT ''",
			"hash_algorithm varchar(16) NOT NULL DEFAULT ''",
			"observed_from timestamptz",
			"observed_to timestamptz",
			"collection_method varchar(24) NOT NULL DEFAULT ''",
			"collector_kind varchar(16) NOT NULL DEFAULT ''",
			"collector_ref varchar(128) NOT NULL DEFAULT ''",
			"signature text NOT NULL DEFAULT ''",
			"signature_algorithm varchar(32) NOT NULL DEFAULT ''",
		} {
			if err := tx.Exec(`ALTER TABLE evidences ADD COLUMN IF NOT EXISTS ` + col).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec(evidenceMethodBackfill).Error; err != nil {
			return err
		}
		return tx.Exec(evidenceObservationBackfill).Error
	})
}

// evidenceMethodBackfill and evidenceObservationBackfill mirror
// migrations/0088_evidence_record_integrity (and domain.CollectionMethodForSource).
const evidenceMethodBackfill = `UPDATE evidences
   SET collection_method = CASE source
         WHEN 'integration' THEN 'api_pull'
         WHEN 'scanner'     THEN 'automated_collector'
         WHEN 'automation'  THEN 'automated_collector'
         ELSE 'manual_upload'
       END
 WHERE collection_method = ''`

const evidenceObservationBackfill = `UPDATE evidences
   SET observed_from = collected_at,
       observed_to   = collected_at
 WHERE observed_from IS NULL
   AND observed_to IS NULL`

// prepareRealtimeOutbox adds realtime_events.published_at (#344, ADR 0010) with
// a fast default, so every row that exists now reads as published at this
// moment, and then drops the default so new rows are born NULL (pending).
//
// It has to happen here, not only in migrations/0085: the compose files boot
// with DB_HOST and no DATABASE_URL, which skips the SQL layer. AutoMigrate
// would then add the column with every row NULL and the relay would republish
// the whole retention window to every connected client (#757 pattern). The
// other four outbox columns, the partial index and the counter table are
// additive and AutoMigrate creates them.
//
// Runs only while the column is absent, so a second call changes nothing. Two
// replicas booting together may both see it absent: ADD COLUMN IF NOT EXISTS
// makes the loser wait on the winner's table lock and then skip, and its DROP
// DEFAULT finds no default to drop, which is harmless. Only the winner
// backfills. A no-op outside Postgres and on a fresh database.
func prepareRealtimeOutbox(db *gorm.DB) error {
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	if !db.Migrator().HasTable("realtime_events") || db.Migrator().HasColumn("realtime_events", "published_at") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`ALTER TABLE realtime_events ADD COLUMN IF NOT EXISTS published_at TIMESTAMPTZ DEFAULT now()`).Error; err != nil {
			return err
		}
		return tx.Exec(`ALTER TABLE realtime_events ALTER COLUMN published_at DROP DEFAULT`).Error
	})
}

// retireStarterPlan moves every organisation still on the legacy 'starter'
// plan to Free (#612). 'starter' was the column default, and the resolver reads
// it as Pro, so organisations created without a plan got Pro caps for free. No
// customer holds it on purpose (owner, 2026-10-29). Mirrors migrations/0082 for
// deployments that skip the SQL layer; AutoMigrate changes the column default.
// Idempotent, and a no-op on a fresh database.
func retireStarterPlan(db *gorm.DB) error {
	// Boot schema preparation maintains every tenant's rows before any session exists.
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	if !db.Migrator().HasTable("organizations") {
		return nil
	}
	return db.Exec("UPDATE organizations SET plan = 'free' WHERE plan = 'starter'").Error
}

// prepareScanJobType adds scan_jobs.scan_type (#1164) with its default, so
// every job from before scan types existed reads as a vulnerability scan,
// which is what it ran. AutoMigrate would add the same column, but the
// default is the backfill and is stated here, next to migrations/0083, rather
// than left to a model tag. Idempotent; a no-op outside Postgres and on a
// fresh database.
func prepareScanJobType(db *gorm.DB) error {
	// Boot schema preparation maintains every tenant's rows before any session exists.
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	if !db.Migrator().HasTable("scan_jobs") {
		return nil
	}
	return db.Exec(`ALTER TABLE scan_jobs ADD COLUMN IF NOT EXISTS scan_type VARCHAR(16) NOT NULL DEFAULT 'vulnerability'`).Error
}

// prepareMitigationOverdueReminder adds the "deadline passed" stamp (#757) and
// stamps every plan that is ALREADY late, before the deadline sweep starts.
//
// It has to happen here, not only in migrations/0076: the compose files boot
// with DB_HOST and no DATABASE_URL, which skips the SQL layer. AutoMigrate
// would then add the column with every row NULL and the first sweep would mail
// every overdue plan in every tenant, some of them months late.
//
// Runs once: only while the column does not exist yet. After that, lateness is
// news and is announced once by the sweep. D-1 and D-7 are closed too, so a
// backfilled plan cannot fall through to an earlier nudge worded as overdue.
// A no-op outside Postgres and on a fresh database.
func prepareMitigationOverdueReminder(db *gorm.DB) error {
	// Boot schema preparation maintains every tenant's rows before any session exists.
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	if !db.Migrator().HasTable("mitigations") || db.Migrator().HasColumn("mitigations", "reminder_overdue_sent_at") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// The D-7 / D-1 stamps predate this, but a database old enough may not
		// have them yet (AutoMigrate runs after this function), and the
		// backfill writes them.
		for _, col := range []string{"reminder_d7_sent_at", "reminder_d1_sent_at", "reminder_overdue_sent_at"} {
			if err := tx.Exec(`ALTER TABLE mitigations ADD COLUMN IF NOT EXISTS ` + col + ` timestamptz`).Error; err != nil {
				return err
			}
		}
		return tx.Exec(overdueReminderBackfill).Error
	})
}

// overdueReminderBackfill mirrors migrations/0076_mitigation_overdue_reminder.
const overdueReminderBackfill = `UPDATE mitigations
   SET reminder_overdue_sent_at = NOW(),
       reminder_d1_sent_at = COALESCE(reminder_d1_sent_at, NOW()),
       reminder_d7_sent_at = COALESCE(reminder_d7_sent_at, NOW())
 WHERE reminder_overdue_sent_at IS NULL
   AND due_date IS NOT NULL
   AND due_date < date_trunc('day', NOW())`

// backfillPersonalAccessTokenTenant gives every pre-existing personal access
// token the tenant it already acted in, before AutoMigrate makes tenant_id NOT
// NULL (#782).
//
// Before tenant_id existed, the PAT middleware resolved a token's tenant from
// its owner's default organization on every request. Copying
// users.default_org_id therefore changes no token's behaviour. A token whose
// owner has no default organization never authenticated a single request (the
// resolver refused it), so it is deleted rather than guessed at: a credential
// pinned to the wrong tenant is worse than one that is gone.
// Mirrors migrations/0067_personal_access_tokens_tenant.up.sql. Idempotent; a
// no-op outside Postgres and on a fresh database.
func backfillPersonalAccessTokenTenant(db *gorm.DB) error {
	// Boot schema preparation maintains every tenant's rows before any session exists.
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	if !db.Migrator().HasTable("personal_access_tokens") {
		return nil
	}
	stmts := []string{
		`ALTER TABLE personal_access_tokens ADD COLUMN IF NOT EXISTS tenant_id uuid`,
		`UPDATE personal_access_tokens p
		    SET tenant_id = u.default_org_id
		   FROM users u
		  WHERE p.user_id = u.id
		    AND p.tenant_id IS NULL
		    AND u.default_org_id IS NOT NULL`,
		`DELETE FROM personal_access_tokens WHERE tenant_id IS NULL`,
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, s := range stmts {
			if err := tx.Exec(s).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// prepareOnboardingProgressPerOrg moves onboarding_progress from one row per
// user to one row per (organization, user) (#735). The old unique index on
// user_id made a member of two organizations share a single row, which moved
// to whichever organization last wrote it. AutoMigrate adds the composite index
// from the model tag but never drops the old one, so it is dropped here.
// Mirrors migrations/0063_onboarding_progress_per_org.up.sql.
//
// No data is rewritten: every existing row already names one organization, and
// the composite key cannot be violated by rows that were unique on user_id.
// Idempotent; a no-op outside Postgres and on a fresh database.
func prepareOnboardingProgressPerOrg(db *gorm.DB) error {
	// Boot schema preparation maintains every tenant's rows before any session exists.
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	if !db.Migrator().HasTable("onboarding_progress") {
		return nil
	}
	stmts := []string{
		`DROP INDEX IF EXISTS idx_onboarding_progress_user_id`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_onboarding_progress_tenant_user
		     ON onboarding_progress (tenant_id, user_id)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			return err
		}
	}
	return nil
}

// prepareMembershipIntegrity backfills the membership status column and creates
// the two uniqueness constraints that member management depends on but that
// AutoMigrate cannot express (one is partial).
//
// The application refuses duplicate memberships and duplicate pending
// invitations before writing, but that check and the write are two steps: two
// admins acting at the same instant both pass the check. These indexes are the
// half that holds under concurrency. They mirror
// migrations/0058_organization_member_management.up.sql, so a deployment whose
// migration chain is behind still boots with the constraints in place.
//
// Duplicates that predate the index are collapsed first, keeping the oldest
// membership: creating the index on a table that already violates it would fail
// the boot, and refusing to start is a worse outcome than converging the data.
// Idempotent; a no-op on a fresh database and outside Postgres.
func prepareMembershipIntegrity(db *gorm.DB) error {
	// Boot schema preparation maintains every tenant's rows before any session exists.
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	if db.Migrator().HasTable("organization_members") {
		stmts := []string{
			`ALTER TABLE organization_members ADD COLUMN IF NOT EXISTS status VARCHAR(16)`,
			// NULL is a row from before the column; '' is a row from before the
			// BeforeCreate hook, because GORM sends the Go zero value explicitly
			// and the column DEFAULT therefore never applied. Both mean "unset".
			`UPDATE organization_members SET status = CASE WHEN is_active THEN 'active' ELSE 'deactivated' END WHERE COALESCE(status, '') = ''`,
			// Keep the oldest row per (organization, user); the later ones are the
			// accidental duplicates.
			`DELETE FROM organization_members om
			  WHERE EXISTS (
			        SELECT 1 FROM organization_members keep
			         WHERE keep.organization_id = om.organization_id
			           AND keep.user_id = om.user_id
			           AND (keep.created_at, keep.id) < (om.created_at, om.id))`,
			`CREATE UNIQUE INDEX IF NOT EXISTS uq_org_members_org_user
			     ON organization_members (organization_id, user_id)`,
		}
		for _, s := range stmts {
			if err := db.Exec(s).Error; err != nil {
				return fmt.Errorf("prepare membership: %w", err)
			}
		}
	}
	if db.Migrator().HasTable("invitations") && db.Migrator().HasColumn("invitations", "token_hash") {
		if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS uq_invitations_pending_email
		                       ON invitations (organization_id, email) WHERE status = 'pending'`).Error; err != nil {
			return fmt.Errorf("prepare invitations: %w", err)
		}
	}
	return nil
}

// prepareVendorAssessmentTokens creates the partial unique index that keeps at
// most one ACTIVE public link per vendor assessment (ADR 0004 D4). AutoMigrate
// cannot express a partial index. It mirrors
// migrations/0062_vendor_assessment_tokens_one_active.up.sql, so a deployment
// whose migration chain is behind still boots with the constraint in place.
//
// Idempotent; a no-op outside Postgres, and on a fresh database where the table
// does not exist yet — there, AutoMigrate builds the table and migration 0062
// creates the index right after.
func prepareVendorAssessmentTokens(db *gorm.DB) error {
	// Boot schema preparation maintains every tenant's rows before any session exists.
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	if !db.Migrator().HasTable("vendor_assessment_tokens") {
		return nil
	}
	return db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_vendor_assessment_tokens_one_active
	                    ON vendor_assessment_tokens (assessment_id) WHERE superseded_at IS NULL`).Error
}

// backfillRefreshTokenFamilies gives every pre-existing refresh token a family
// lineage before AutoMigrate makes family_id NOT NULL.
//
// The reuse-detection work (W0-03) adds family_id (NOT NULL) and rotated_at to
// refresh_tokens. AutoMigrate would try `ADD family_id uuid NOT NULL` on a table
// whose existing rows have no value and fail with 23502. We add the columns
// nullable first and seed each live session as its own family (family_id = id),
// so AutoMigrate's later SET NOT NULL succeeds. Mirrors
// migrations/0057_refresh_token_family_rotation.up.sql. Idempotent; a no-op on a
// fresh database where the table does not exist yet.
func backfillRefreshTokenFamilies(db *gorm.DB) error {
	// Boot schema preparation maintains every tenant's rows before any session exists.
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	if !db.Migrator().HasTable("refresh_tokens") {
		return nil
	}
	stmts := []string{
		`ALTER TABLE refresh_tokens ADD COLUMN IF NOT EXISTS family_id uuid`,
		`ALTER TABLE refresh_tokens ADD COLUMN IF NOT EXISTS rotated_at timestamptz`,
		`UPDATE refresh_tokens SET family_id = id WHERE family_id IS NULL`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			return fmt.Errorf("prepare family_id: %w", err)
		}
	}
	return nil
}

// backfillAuditSequences numbers the audit entries written before the hash
// chain existed, so the unique (tenant_id, sequence) index can be created.
//
// Legacy rows are numbered per tenant in creation order and marked
// source='legacy'. They are NOT given hashes: chain verification must be able
// to tell "never chained" apart from "chain broken", and back-filling plausible
// hashes would be the one lie an audit trail cannot tell. This mirrors
// migrations/0048_audit_trail_hash_chain.up.sql exactly.
func backfillAuditSequences(db *gorm.DB) error {
	// Boot schema preparation maintains every tenant's rows before any session exists.
	db = tenantguard.CrossTenant(db, "boot schema preparation maintains every tenant before any session exists")
	// Nothing to do when the table or the column is not there yet — a fresh
	// database creates both correctly during AutoMigrate.
	if !db.Migrator().HasTable("audit_events") || !db.Migrator().HasColumn("audit_events", "sequence") {
		return nil
	}

	var unnumbered int64
	if err := db.Raw(`SELECT COUNT(*) FROM audit_events WHERE sequence = 0`).Scan(&unnumbered).Error; err != nil {
		return fmt.Errorf("count unnumbered entries: %w", err)
	}
	if unnumbered == 0 {
		return nil
	}

	// `source` arrived with the same change; tolerate its absence so this works
	// against a database sitting between the two states.
	setSource := ""
	if db.Migrator().HasColumn("audit_events", "source") {
		setSource = ", source = COALESCE(e.source, 'legacy')"
	}

	stmt := fmt.Sprintf(`
		WITH numbered AS (
			SELECT id,
			       ROW_NUMBER() OVER (PARTITION BY tenant_id ORDER BY created_at, id) AS seq
			FROM audit_events
			WHERE sequence = 0
		)
		UPDATE audit_events e
		SET sequence = numbered.seq%s
		FROM numbered
		WHERE e.id = numbered.id`, setSource)

	// This legacy backfill normally runs before the append-only trigger (0055)
	// exists, but wrap it in a maintenance-authorised transaction so it can never
	// be blocked by the trigger if the two ever coexist. SET LOCAL is tx-scoped.
	if err := db.Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SET LOCAL openrisk.audit_maintenance = 'on'").Error; err != nil {
				return err
			}
		}
		return tx.Exec(stmt).Error
	}); err != nil {
		return fmt.Errorf("backfill sequences for %d legacy entries: %w", unnumbered, err)
	}
	return nil
}
