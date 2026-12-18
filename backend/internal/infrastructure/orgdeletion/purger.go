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
//     personal access tokens deleted, the organisation deactivated, the
//     request's locked_at set. Accounts are not touched here: a person with
//     another organisation keeps signing in there. A later failure
//     leaves nobody signed in. Access tokens are stateless and live up to
//     auth.AccessTokenTTL, so the first sweep stops here (ErrOrgPurgeDeferred)
//     and the erasure runs at a sweep at least LockoutSettle later: a request
//     made with a token minted before the lockout cannot write a row for the
//     organisation after it was erased.
//  2. Files referenced by the organisation's rows are deleted (idempotent),
//     before the transaction: if it then fails, rows point at missing files
//     until the retry, while the organisation stays locked out.
//  3. One transaction erases every row and, in the same transaction, marks the
//     request completed with its proof. A failure rolls the whole step back and
//     leaves the request pending for the next sweep.
type TablePurger struct {
	db        *gorm.DB
	files     FileStore
	exportDir string
	billing   SubscriptionCanceller

	// beforeCommit lets a test fail the erasure after every delete ran.
	beforeCommit func(tx *gorm.DB) error
}

// FileStore deletes stored files by key. Satisfied by pkg/storage.Storage.
// Deleting a missing key is not an error.
type FileStore interface {
	Delete(ctx context.Context, key string) error
}

// SubscriptionCanceller ends a subscription at its payment provider. It returns
// nil when the provider has nothing recurring to end.
type SubscriptionCanceller interface {
	CancelAtProvider(ctx context.Context, provider, subscriptionID string) error
}

// WithBilling attaches the provider-side subscription cancellation. Without it,
// a subscription that carries a provider id makes the purge fail rather than
// leave the customer billed.
func (p *TablePurger) WithBilling(b SubscriptionCanceller) *TablePurger { p.billing = b; return p }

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
	"invoices":              "accounting records kept for the statutory retention period (Code de commerce L123-22, OHADA AUDCIF art. 24); amounts and provider ids only, the hosted invoice link cleared",
	// The audit trail outlives the organisation (owner, 2026-12-09): it is the
	// record of what was done in it, the erasure request included. It is not
	// erased by the purge. The audit retention worker prunes audit_events past
	// the organisation's retention window, which is kept for that reason; nothing
	// prunes audit_logs or auth_audit_logs today. Rows keep the ids of accounts
	// the purge erased.
	"audit_events":             "audit trail (append-only, hash-chained): kept, pruned by the retention worker",
	"audit_chain_seals":        "seals that let the kept audit chain be verified across pruned gaps",
	"audit_retention_policies": "the retention window the audit retention worker applies to the kept trail",
	"audit_logs":               "audit trail: kept with audit_events (no retention prunes it today)",
	"auth_audit_logs":          "authentication audit trail: kept with audit_events (no retention prunes it today)",
	// The custody of an artefact is part of the audit record (#1450): each row
	// is chained into audit_events and the table is append-only like it. Rows
	// hold ids, hashes and event types, no file content and no free text.
	"evidence_custody_events": "chain of custody of evidence (append-only, chained into audit_events): kept with the audit trail",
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

	if err := p.lockout(ctx, req, at); err != nil {
		return nil, fmt.Errorf("org purge: lockout: %w", err)
	}
	if err := p.cancelSubscription(ctx, org, at); err != nil {
		return nil, fmt.Errorf("org purge: cancel subscription: %w", err)
	}
	if req.LockedAt == nil || at.Sub(*req.LockedAt) < LockoutSettle {
		return nil, domain.ErrOrgPurgeDeferred
	}

	// Read once before the files go, for the avatars; read again inside the
	// erasure transaction, which is what decides whose account is deleted.
	erased, _, err := classifyAccounts(p.db.WithContext(ctx), org)
	if err != nil {
		return nil, fmt.Errorf("org purge: classify accounts: %w", err)
	}

	report := &domain.OrgPurgeReport{Tables: map[string]int64{}}
	files, err := p.deleteFiles(ctx, org, erased)
	if err != nil {
		return nil, fmt.Errorf("org purge: files: %w", err)
	}
	report.Files = files

	err = p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		erased, survivors, err := classifyAccounts(tx, org)
		if err != nil {
			return fmt.Errorf("classify accounts: %w", err)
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
				if t.name == "org_deletion_requests" {
					continue
				}
				where, args := owned(t, org)
				var n int64
				// tenant: counts the organisation's own kept rows, bound to org (owned).
				if err := tx.Raw(fmt.Sprintf("SELECT count(*) FROM %s WHERE %s", t.name, where), args...).Scan(&n).Error; err != nil {
					return fmt.Errorf("%s: %w", t.name, err)
				}
				if n > 0 {
					if report.Retained == nil {
						report.Retained = map[string]int64{}
					}
					report.Retained[t.name] = n
				}
				continue
			}
			if err := checkOwnership(tx, t, org); err != nil {
				return err
			}
			where, args := owned(t, org)
			// tenant: where is the table's own tenant column(s), bound to org (owned).
			res := tx.Exec(fmt.Sprintf("DELETE FROM %s WHERE %s", t.name, where), args...)
			if res.Error != nil {
				return fmt.Errorf("%s: %w", t.name, res.Error)
			}
			report.Tables[t.name] += res.RowsAffected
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
// it: a person with an active membership in another active organisation.
// survivors maps a kept account to that organisation (the earliest joined). A
// revoked or deactivated membership elsewhere does not keep an account: that
// person can sign in nowhere, and their data goes with this organisation.
func classifyAccounts(db *gorm.DB, org uuid.UUID) (erased []uuid.UUID, survivors map[uuid.UUID]uuid.UUID, err error) {
	db = tenantguard.CrossTenant(db, "org purge resolves the accounts of an organisation's members across their other organisations")
	var candidates []uuid.UUID
	if err = db.Raw(`SELECT user_id FROM organization_members WHERE organization_id = ? AND user_id IS NOT NULL
		UNION SELECT id FROM users WHERE tenant_id = ? OR default_org_id = ?`, org, org, org).Scan(&candidates).Error; err != nil {
		return nil, nil, err
	}
	survivors = map[uuid.UUID]uuid.UUID{}
	for _, u := range candidates {
		var home []uuid.UUID
		if err = db.Raw(`SELECT m.organization_id FROM organization_members m
			JOIN organizations o ON o.id = m.organization_id
			WHERE m.user_id = ? AND m.organization_id <> ? AND m.is_active AND o.is_active
			ORDER BY m.joined_at ASC NULLS LAST, m.created_at ASC
			LIMIT 1`, u, org).Scan(&home).Error; err != nil {
			return nil, nil, err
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
func (p *TablePurger) lockout(ctx context.Context, req domain.OrgDeletionRequest, at time.Time) error {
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
		// The other ways in: a pending invitation (accepting it would create an
		// active membership), a scanner agent's token, a vendor's questionnaire link.
		if err := tx.Exec(`UPDATE invitations SET status = ?, revoked_at = ?, updated_at = ?
			WHERE organization_id = ? AND status = ?`, domain.InvitationRevoked, at, at, org, domain.InvitationPending).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE scanner_agents SET status = ?, updated_at = ? WHERE tenant_id = ?`, domain.AgentRevoked, at, org).Error; err != nil {
			return err
		}
		if err := tx.Exec(`DELETE FROM vendor_assessment_tokens WHERE tenant_id = ?`, org).Error; err != nil {
			return err
		}
		return nil
	})
}

// cancelSubscription ends the organisation's subscription at its provider, so
// the customer is billed no further, then marks it canceled. It runs at the
// lockout, not at the erasure, so billing stops as soon as the grace window
// ends; the row itself is erased with the organisation, the invoices are kept.
// A provider error fails the purge, which the next sweep retries.
func (p *TablePurger) cancelSubscription(ctx context.Context, org uuid.UUID, at time.Time) error {
	var subs []domain.Subscription
	if err := p.db.WithContext(ctx).Where("organization_id = ?", org).Find(&subs).Error; err != nil {
		return err
	}
	for _, sub := range subs {
		// It runs on every sweep, before the settle check; a subscription already
		// marked canceled is not sent to the provider again.
		if sub.Status == domain.SubCanceled {
			continue
		}
		if sub.ProviderSubscriptionID != "" {
			if p.billing == nil {
				return fmt.Errorf("subscription has a %s id but no provider cancellation is wired", sub.Provider)
			}
			if err := p.billing.CancelAtProvider(ctx, string(sub.Provider), sub.ProviderSubscriptionID); err != nil {
				return err
			}
		}
		if err := p.db.WithContext(ctx).Exec(`UPDATE subscriptions SET status = ?, canceled_at = COALESCE(canceled_at, ?), cancel_at_period_end = false, updated_at = ?
			WHERE id = ? AND organization_id = ?`, domain.SubCanceled, at, at, sub.ID, org).Error; err != nil {
			return err
		}
	}
	return nil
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
	byName := map[string]tenantTable{}
	for _, t := range tables {
		byName[t.name] = t
	}
	for _, r := range ChildTables {
		parent, ok := byName[r.Parent]
		if !ok {
			return fmt.Errorf("%s: parent %s has no tenant column", r.Table, r.Parent)
		}
		where, args := owned(parent, org)
		// tenant: the child has no tenant column; gated through its parent's own tenant column(s), bound to org.
		res := tx.Exec(fmt.Sprintf("DELETE FROM %s WHERE %s IN (SELECT %s FROM %s WHERE %s)",
			r.Table, r.Column, r.ParentKey, r.Parent, where), args...)
		if res.Error != nil {
			return fmt.Errorf("%s: %w", r.Table, res.Error)
		}
		report.Tables[r.Table] += res.RowsAffected
	}
	return nil
}

// owned is the predicate selecting the organisation's rows of t. A table with
// both columns (risks, assets, mitigations) is owned through tenant_id, its
// canonical column; organization_id only claims a legacy row whose tenant_id is
// empty. A row with tenant_id of another organisation is never selected.
func owned(t tenantTable, org uuid.UUID) (string, []interface{}) {
	if len(t.columns) == 2 {
		return "(tenant_id = ? OR (tenant_id IS NULL AND organization_id = ?))", []interface{}{org.String(), org.String()}
	}
	return t.columns[0] + " = ?", []interface{}{org.String()}
}

// checkOwnership fails the purge when a table with both columns has a row whose
// organization_id names the organisation and whose tenant_id names another: the
// two disagree about who owns it, and erasing it could erase another tenant's
// data while keeping it could keep this one's. A person decides.
func checkOwnership(tx *gorm.DB, t tenantTable, org uuid.UUID) error {
	if len(t.columns) != 2 {
		return nil
	}
	var n int64
	// tenant: a consistency check on the organisation's own rows, bound to org.
	if err := tx.Raw(fmt.Sprintf(`SELECT count(*) FROM %s WHERE organization_id = ? AND tenant_id IS NOT NULL AND tenant_id::text <> ?`, t.name),
		org.String(), org.String()).Scan(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%s: %d row(s) name this organisation in organization_id and another in tenant_id; resolve them before the purge", t.name, n)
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
	if err := tx.Exec(`UPDATE invoices SET hosted_url = '' WHERE organization_id = ?`, req.OrganizationID).Error; err != nil {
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
