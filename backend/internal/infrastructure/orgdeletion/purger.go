// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package orgdeletion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/opendefender/openrisk/internal/auth"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/tenantguard"
	"gorm.io/gorm"
)

// TablePurger erases an organisation after its grace window (#1533).
//
// The tables are read from the live schema, not from a hand-kept list: every base
// table with a tenant_id or organization_id column is erased for the
// organisation, so a table added later cannot be forgotten. The isolation
// registry (internal/security/isolation.TenantTables) only names 11 control-chain
// tables; it is a subset the tests check, not the source. Tables with no tenant
// column are classified in ChildTables, AccountTables or GlobalTables, and a test
// fails on a table in none of them.
//
// A purge runs in three steps:
//  1. Lockout, committed on its own: memberships revoked, refresh lineages and
//     personal access tokens deleted, accounts that will be erased deactivated,
//     the organisation deactivated, the request's locked_at set. A later failure
//     leaves nobody signed in. Access tokens are stateless and live up to
//     auth.AccessTokenTTL, so the first sweep stops here (ErrOrgPurgeDeferred)
//     and the erasure runs at a sweep at least LockoutSettle later: a request
//     made with a token minted before the lockout cannot write a row for the
//     organisation after it was erased.
//  2. Files referenced by the organisation's rows are deleted (idempotent).
//  3. One transaction erases every row and, in the same transaction, marks the
//     request completed with its proof. A failure rolls the whole step back and
//     leaves the request pending for the next sweep.
type TablePurger struct {
	db        *gorm.DB
	files     FileStore
	exportDir string

	// beforeCommit lets a test fail the erasure after every delete ran.
	beforeCommit func(tx *gorm.DB) error
}

// FileStore deletes stored files by key. Satisfied by pkg/storage.Storage.
// Deleting a missing key is not an error.
type FileStore interface {
	Delete(ctx context.Context, key string) error
}

// NewTablePurger builds the purger. files may be nil (no stored files to erase);
// exportDir is the directory the pre-deletion exports are written to.
func NewTablePurger(db *gorm.DB, files FileStore, exportDir string) *TablePurger {
	if exportDir == "" {
		exportDir = "uploads/exports" // orgexport.New's default
	}
	return &TablePurger{db: db, files: files, exportDir: exportDir}
}

// RetainedTables carry a tenant column and are kept on purpose, with the reason.
// Nothing in them names a person once the purge has run.
var RetainedTables = map[string]string{
	"org_deletion_requests": "the erasure request is the proof of erasure: kept, its free text, name, export path and user ids cleared",
	"invoices":              "accounting records kept for the statutory retention period (Code de commerce L123-22, OHADA AUDCIF art. 24); amounts and provider ids only",
	"subscriptions":         "the billing contract record, kept with the invoices it explains; plan, status and provider ids only",
}

// ChildRule erases a table with no tenant column through its parent: rows whose
// Column is in the ParentKey of the organisation's Parent rows.
type ChildRule struct {
	Table     string
	Column    string
	Parent    string
	ParentKey string // SQL expression over the parent, e.g. "id" or "id::text"
}

// ChildTables have no tenant column and belong to a tenant-scoped parent. They
// are erased before their parents, while the parent rows still name the tenant.
var ChildTables = []ChildRule{
	{"risk_histories", "risk_id", "risks", "id"},
	{"risk_assets", "risk_id", "risks", "id"},
	{"risk_assets", "asset_id", "assets", "id"},
	{"mitigation_subactions", "mitigation_id", "mitigations", "id"},
	{"incident_actions", "incident_id", "incidents", "id"},
	{"incident_timelines", "incident_id", "incidents", "id"},
	{"team_members", "team_id", "teams", "id::text"},
	{"bulk_operation_logs", "bulk_operation_id", "bulk_operations", "id::text"},
	{"role_permissions", "role_id", "roles", "id"},
}

// AccountTables hold a person's own account data, keyed by user_id. They are
// erased by user for the accounts the purge erases. A person who belongs to
// another organisation keeps their account and these rows; the ones stamped
// with the erased organisation are moved to the account's new home organisation
// (users, mfa_secrets, mfa_backup_codes, user_oauth_providers).
var AccountTables = []string{
	"mfa_secrets", "mfa_backup_codes", "user_oauth_providers", "password_reset_tokens",
	"refresh_tokens", "personal_access_tokens", "user_tenants",
}

// restampTables are account-level tables stamped with a tenant: for a person
// who keeps their account, the stamp moves to their new home organisation
// instead of the row being erased with the organisation.
var restampTables = []string{"mfa_secrets", "mfa_backup_codes", "user_oauth_providers"}

// GlobalTables have no tenant column and hold no organisation's data, or are
// erased explicitly by the purge (organizations, tenants, users' own rows).
var GlobalTables = map[string]string{
	"organizations":         "the organisation row itself, deleted by id at the end of the purge",
	"tenants":               "the legacy mirror of organizations, deleted by id (absent for many organisations)",
	"password_reset_tokens": "account table, erased by user_id",
	"admin_audit_events":    "platform administrator audit trail, not an organisation's data",
	"cti_vulnerabilities":   "public CVE catalogue shared by every tenant",
	"permissions":           "global permission catalogue",
	"schema_migrations":     "migration bookkeeping",
	"telemetry_config":      "instance-wide telemetry switch",
}

// LockoutSettle is how long the erasure waits after the lockout: the access
// token lifetime, plus a margin for clock skew between instances.
var LockoutSettle = auth.AccessTokenTTL + 5*time.Minute

var identRe = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// tenantTable is one discovered table and its tenant columns.
type tenantTable struct {
	name    string
	columns []string // tenant_id and/or organization_id
}

// DiscoverTenantTables lists every base table of the current schema with a
// tenant_id or organization_id column, sorted.
func DiscoverTenantTables(ctx context.Context, db *gorm.DB) ([]tenantTable, error) {
	var rows []struct {
		TableName  string
		ColumnName string
	}
	// tenant: information_schema describes the schema's shape, it reads no tenant row.
	err := db.WithContext(ctx).Raw(`SELECT c.table_name, c.column_name
		FROM information_schema.columns c
		JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name
		WHERE c.table_schema = current_schema() AND t.table_type = 'BASE TABLE'
		  AND c.column_name IN ('tenant_id', 'organization_id')
		ORDER BY c.table_name, c.column_name`).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	var out []tenantTable
	for _, r := range rows {
		if !identRe.MatchString(r.TableName) {
			return nil, fmt.Errorf("org purge: unexpected table name %q", r.TableName)
		}
		if n := len(out); n > 0 && out[n-1].name == r.TableName {
			out[n-1].columns = append(out[n-1].columns, r.ColumnName)
			continue
		}
		out = append(out, tenantTable{name: r.TableName, columns: []string{r.ColumnName}})
	}
	return out, nil
}

// PurgeTenant erases the request's organisation and completes the request.
func (p *TablePurger) PurgeTenant(ctx context.Context, req domain.OrgDeletionRequest, at time.Time) (*domain.OrgPurgeReport, error) {
	org := req.OrganizationID
	if org == uuid.Nil {
		return nil, errors.New("org purge: request has no organisation")
	}
	tables, err := DiscoverTenantTables(ctx, p.db)
	if err != nil {
		return nil, fmt.Errorf("org purge: discover tables: %w", err)
	}
	if len(tables) == 0 {
		return nil, errors.New("org purge: no tenant table found; refusing to report an erasure")
	}

	erased, survivors, err := p.classifyAccounts(ctx, org)
	if err != nil {
		return nil, fmt.Errorf("org purge: classify accounts: %w", err)
	}

	if err := p.lockout(ctx, req, erased, at); err != nil {
		return nil, fmt.Errorf("org purge: lockout: %w", err)
	}
	if req.LockedAt == nil || at.Sub(*req.LockedAt) < LockoutSettle {
		return nil, domain.ErrOrgPurgeDeferred
	}

	report := &domain.OrgPurgeReport{Tables: map[string]int64{}}
	files, err := p.deleteFiles(ctx, org, erased)
	if err != nil {
		return nil, fmt.Errorf("org purge: files: %w", err)
	}
	report.Files = files

	err = p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The tenant's audit trail is append-only (migration 0055) and goes with
		// the organisation: the privileged maintenance switch, local to this
		// transaction, as the retention purge uses it.
		// tenant: a transaction-local setting, it reads and writes no row.
		if err := tx.Exec("SET LOCAL openrisk.audit_maintenance = 'on'").Error; err != nil {
			return err
		}
		if err := restampSurvivors(tx, org, survivors); err != nil {
			return err
		}
		if err := eraseChildren(tx, org, tables, report); err != nil {
			return err
		}
		if err := eraseAccounts(tx, erased, report); err != nil {
			return err
		}
		for _, t := range tables {
			if _, keep := RetainedTables[t.name]; keep {
				continue
			}
			for _, col := range t.columns {
				// tenant: col is the table's own tenant_id or organization_id, bound to org.
				res := tx.Exec(fmt.Sprintf("DELETE FROM %s WHERE %s = ?", t.name, col), org)
				if res.Error != nil {
					return fmt.Errorf("%s: %w", t.name, res.Error)
				}
				report.Tables[t.name] += res.RowsAffected
			}
		}
		for _, t := range []string{"tenants", "organizations"} {
			// tenant: the organisation's own row, addressed by its id.
			res := tx.Exec(fmt.Sprintf("DELETE FROM %s WHERE id = ?", t), org)
			if res.Error != nil {
				return fmt.Errorf("%s: %w", t, res.Error)
			}
			report.Tables[t] += res.RowsAffected
		}
		for name, n := range report.Tables {
			if n == 0 {
				delete(report.Tables, name)
			}
			report.Total += n
		}
		if p.beforeCommit != nil {
			if err := p.beforeCommit(tx); err != nil {
				return err
			}
		}
		return complete(tx, req, at, report)
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}

// classifyAccounts splits the people attached to the organisation (members, and
// accounts stamped with it) into those whose account is erased and those who keep
// it because another existing organisation still has them. survivors maps a kept
// account to its new home organisation.
func (p *TablePurger) classifyAccounts(ctx context.Context, org uuid.UUID) (erased []uuid.UUID, survivors map[uuid.UUID]uuid.UUID, err error) {
	db := tenantguard.CrossTenant(p.db.WithContext(ctx), "org purge resolves the accounts of an organisation's members across their other organisations")
	var candidates []uuid.UUID
	if err = db.Raw(`SELECT user_id FROM organization_members WHERE organization_id = ? AND user_id IS NOT NULL
		UNION SELECT id FROM users WHERE tenant_id = ? OR default_org_id = ?`, org, org, org).Scan(&candidates).Error; err != nil {
		return nil, nil, err
	}
	survivors = map[uuid.UUID]uuid.UUID{}
	for _, u := range candidates {
		var home []uuid.UUID
		// Another existing organisation that has this person, active memberships
		// first, then the earliest joined.
		if err = db.Raw(`SELECT m.organization_id FROM organization_members m
			JOIN organizations o ON o.id = m.organization_id
			WHERE m.user_id = ? AND m.organization_id <> ?
			ORDER BY m.is_active DESC, m.joined_at ASC NULLS LAST, m.created_at ASC
			LIMIT 1`, u, org).Scan(&home).Error; err != nil {
			return nil, nil, err
		}
		if len(home) == 0 {
			// A legacy account with no membership row but a default organisation
			// that is another existing organisation keeps its account too.
			if err = db.Raw(`SELECT u.default_org_id FROM users u JOIN organizations o ON o.id = u.default_org_id
				WHERE u.id = ? AND u.default_org_id <> ?`, u, org).Scan(&home).Error; err != nil {
				return nil, nil, err
			}
		}
		if len(home) > 0 && home[0] != uuid.Nil {
			survivors[u] = home[0]
			continue
		}
		erased = append(erased, u)
	}
	sort.Slice(erased, func(i, j int) bool { return erased[i].String() < erased[j].String() })
	return erased, survivors, nil
}

// lockout is committed before anything is erased, so a purge that fails later
// still leaves nobody signed in to the organisation.
func (p *TablePurger) lockout(ctx context.Context, req domain.OrgDeletionRequest, erased []uuid.UUID, at time.Time) error {
	org := req.OrganizationID
	return p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The first lockout's time is kept: the settle delay counts from it.
		if err := tx.Exec(`UPDATE org_deletion_requests SET locked_at = ?
			WHERE id = ? AND organization_id = ? AND status = ? AND locked_at IS NULL`,
			at, req.ID, org, domain.DeletionPending).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE organization_members SET is_active = false, status = ?, revoked_at = COALESCE(revoked_at, ?), updated_at = ?
			WHERE organization_id = ?`, domain.MembershipRevoked, at, at, org).Error; err != nil {
			return err
		}
		// Refresh lineages and personal access tokens of the organisation: no
		// token can be refreshed or presented for it again.
		for _, t := range []string{"refresh_tokens", "personal_access_tokens"} {
			if err := tx.Exec(fmt.Sprintf("DELETE FROM %s WHERE tenant_id = ?", t), org).Error; err != nil {
				return err
			}
		}
		// tenant: the organisation's own row, addressed by its id.
		if err := tx.Exec(`UPDATE organizations SET is_active = false, updated_at = ? WHERE id = ?`, at, org).Error; err != nil {
			return err
		}
		if len(erased) > 0 {
			acct := tenantguard.CrossTenant(tx, "org purge deactivates the accounts it is about to erase, by user id")
			if err := acct.Exec(`UPDATE users SET is_active = false WHERE id IN ?`, erased).Error; err != nil {
				return err
			}
			if err := acct.Exec(`DELETE FROM refresh_tokens WHERE user_id IN ?`, erased).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// deleteFiles removes the stored files the organisation's rows reference: its
// evidence files, its logo, the avatars of the accounts it erases, and its
// pre-deletion exports. Deleting a missing file is not an error, so a retry
// after a failed transaction finds nothing left to do.
func (p *TablePurger) deleteFiles(ctx context.Context, org uuid.UUID, erased []uuid.UUID) (int, error) {
	n := 0
	if p.files != nil {
		var keys []string
		db := p.db.WithContext(ctx)
		if err := db.Raw(`SELECT file_ref FROM evidences WHERE tenant_id = ? AND file_ref <> ''`, org).Scan(&keys).Error; err != nil {
			return n, err
		}
		var logo []string
		// tenant: the organisation's own row, addressed by its id.
		if err := db.Raw(`SELECT logo_key FROM organizations WHERE id = ? AND logo_key <> ''`, org).Scan(&logo).Error; err != nil {
			return n, err
		}
		keys = append(keys, logo...)
		if len(erased) > 0 {
			var avatars []string
			if err := tenantguard.CrossTenant(db, "org purge erases the avatars of the accounts it erases, by user id").
				Raw(`SELECT avatar_key FROM users WHERE id IN ? AND avatar_key <> ''`, erased).Scan(&avatars).Error; err != nil {
				return n, err
			}
			keys = append(keys, avatars...)
		}
		for _, k := range keys {
			if err := p.files.Delete(ctx, k); err != nil {
				return n, fmt.Errorf("delete stored file: %w", err)
			}
			n++
		}
	}
	// The export file name is built from the organisation's id alone
	// (orgexport.Exporter), so the pattern matches no other organisation's file.
	matches, err := filepath.Glob(filepath.Join(p.exportDir, fmt.Sprintf("org-export-%s-*.json", org.String())))
	if err != nil {
		return n, err
	}
	for _, m := range matches {
		if err := os.Remove(m); err != nil && !errors.Is(err, os.ErrNotExist) {
			return n, fmt.Errorf("delete export: %w", err)
		}
		n++
	}
	return n, nil
}

// restampSurvivors moves the accounts that outlive the organisation to their new
// home organisation, so their sign-in does not resolve to an erased one.
func restampSurvivors(tx *gorm.DB, org uuid.UUID, survivors map[uuid.UUID]uuid.UUID) error {
	acct := tenantguard.CrossTenant(tx, "org purge moves a surviving account to its other organisation, by user id")
	for u, home := range survivors {
		if err := acct.Exec(`UPDATE users SET default_org_id = ? WHERE id = ? AND default_org_id = ?`, home, u, org).Error; err != nil {
			return err
		}
		if err := acct.Exec(`UPDATE users SET tenant_id = ? WHERE id = ? AND tenant_id = ?`, home, u, org).Error; err != nil {
			return err
		}
		for _, t := range restampTables {
			if err := acct.Exec(fmt.Sprintf("UPDATE %s SET tenant_id = ? WHERE user_id = ? AND tenant_id = ?", t), home, u, org).Error; err != nil {
				return fmt.Errorf("%s: %w", t, err)
			}
		}
	}
	return nil
}

// eraseChildren deletes the rows of tables with no tenant column through their
// tenant-scoped parent, before the parent rows go.
func eraseChildren(tx *gorm.DB, org uuid.UUID, tables []tenantTable, report *domain.OrgPurgeReport) error {
	cols := map[string][]string{}
	for _, t := range tables {
		cols[t.name] = t.columns
	}
	for _, r := range ChildTables {
		for _, pc := range cols[r.Parent] {
			// tenant: the child has no tenant column; gated through its parent's tenant column (pc), bound to org.
			res := tx.Exec(fmt.Sprintf("DELETE FROM %s WHERE %s IN (SELECT %s FROM %s WHERE %s = ?)",
				r.Table, r.Column, r.ParentKey, r.Parent, pc), org)
			if res.Error != nil {
				return fmt.Errorf("%s: %w", r.Table, res.Error)
			}
			report.Tables[r.Table] += res.RowsAffected
		}
	}
	return nil
}

// eraseAccounts deletes the accounts the purge erases and their own rows.
func eraseAccounts(tx *gorm.DB, erased []uuid.UUID, report *domain.OrgPurgeReport) error {
	if len(erased) == 0 {
		return nil
	}
	acct := tenantguard.CrossTenant(tx, "org purge erases the accounts of people who belong to no other organisation, by user id")
	for _, t := range AccountTables {
		res := acct.Exec(fmt.Sprintf("DELETE FROM %s WHERE user_id IN ?", t), erased)
		if res.Error != nil {
			return fmt.Errorf("%s: %w", t, res.Error)
		}
		report.Tables[t] += res.RowsAffected
	}
	res := acct.Exec(`DELETE FROM users WHERE id IN ?`, erased)
	if res.Error != nil {
		return fmt.Errorf("users: %w", res.Error)
	}
	report.Tables["users"] += res.RowsAffected
	return nil
}

// complete anonymises the organisation's deletion requests and marks this one
// completed with its proof. It must touch exactly this request.
func complete(tx *gorm.DB, req domain.OrgDeletionRequest, at time.Time, report *domain.OrgPurgeReport) error {
	proof, err := json.Marshal(report)
	if err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE org_deletion_requests
		SET reason = '', confirmed_name = '', export_path = '', requested_by = ?, canceled_by = NULL
		WHERE organization_id = ?`, uuid.Nil, req.OrganizationID).Error; err != nil {
		return err
	}
	res := tx.Exec(`UPDATE org_deletion_requests SET status = ?, completed_at = ?, purge_report = ?, purged_rows = ?
		WHERE id = ? AND organization_id = ? AND status = ?`,
		domain.DeletionCompleted, at, string(proof), report.Total, req.ID, req.OrganizationID, domain.DeletionPending)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("org purge: request %s is no longer pending for its organisation", req.ID)
	}
	return nil
}
