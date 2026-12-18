// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package orgdeletion

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/tenantguard"
	"github.com/opendefender/openrisk/internal/security/isolation"
	"github.com/opendefender/openrisk/internal/testsupport/testdb"
)

// migratedDB opens DATABASE_URL, or skips: the purge reads the live schema.
func migratedDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	db, err := testdb.Open(t, postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	var present bool
	require.NoError(t, db.Raw(`SELECT to_regclass('organization_members') IS NOT NULL AND to_regclass('controls') IS NOT NULL`).Scan(&present).Error)
	if !present {
		t.Skip("schema missing: point DATABASE_URL at a migrated database")
	}
	return db
}

type column struct {
	ColumnName    string
	DataType      string
	IsNullable    string
	ColumnDefault *string
	MaxLength     *int
}

func columnsOf(t *testing.T, db *gorm.DB, table string) []column {
	t.Helper()
	var cols []column
	// tenant: information_schema describes the table's shape, it reads no row.
	require.NoError(t, db.Raw(`SELECT column_name, data_type, is_nullable, column_default, character_maximum_length AS max_length FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = ? ORDER BY ordinal_position`, table).Scan(&cols).Error)
	return cols
}

// enumRe reads a CHECK of the form (col)::text = ANY ((ARRAY['a'::..., ...
var enumRe = regexp.MustCompile(`\(\(?(\w+)\)?::text = ANY \(\(ARRAY\['([^']+)'`)

// checkEnums returns, per column of table narrowed to a list of values by a CHECK
// constraint, the first allowed value as a SQL literal.
func checkEnums(db *gorm.DB, table string) map[string]string {
	var defs []string
	// tenant: pg_constraint describes the table's constraints, it reads no row.
	_ = db.Raw(`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = to_regclass(?) AND contype = 'c'`, table).Scan(&defs).Error
	out := map[string]string{}
	for _, d := range defs {
		if m := enumRe.FindStringSubmatch(d); m != nil {
			out[m[1]] = "'" + m[2] + "'"
		}
	}
	return out
}

// specialFill satisfies the few CHECKs that are not lists: a manual test needs a
// procedure, an exception starts before it expires.
var specialFill = map[string]string{
	"procedure":  "'documented procedure'",
	"starts_at":  "now() - interval '1 day'",
	"expires_at": "now() + interval '1 day'",
}

// filler is a value every NOT NULL column without a default accepts, unless a
// CHECK constraint narrows it (that table is then left unseeded).
func filler(dataType string) string {
	switch dataType {
	case "uuid":
		return "gen_random_uuid()"
	case "text", "character varying", "character":
		return "md5(random()::text)"
	case "smallint", "integer", "bigint", "numeric", "double precision", "real":
		return "1"
	case "boolean":
		return "false"
	case "timestamp with time zone", "timestamp without time zone":
		return "now()"
	case "date":
		return "current_date"
	case "json", "jsonb":
		return "'{}'"
	case "ARRAY":
		return "'{}'"
	case "inet":
		return "'127.0.0.1'"
	case "bytea":
		return "''::bytea"
	}
	return "NULL"
}

// insertRow inserts one row: overrides first, then a filler for every NOT NULL
// column without a default. from, when set, is the FROM clause of an
// INSERT ... SELECT. It reports whether the row went in.
func insertRow(db *gorm.DB, cols []column, table string, overrides map[string]string, from string, args ...interface{}) error {
	var names, values []string
	enums := checkEnums(db, table)
	for _, c := range cols {
		if v, ok := overrides[c.ColumnName]; ok {
			names, values = append(names, `"`+c.ColumnName+`"`), append(values, v)
			continue
		}
		if v, ok := enums[c.ColumnName]; ok {
			names, values = append(names, `"`+c.ColumnName+`"`), append(values, v)
			continue
		}
		if v, ok := specialFill[c.ColumnName]; ok {
			names, values = append(names, `"`+c.ColumnName+`"`), append(values, v)
			continue
		}
		if c.IsNullable == "NO" && c.ColumnDefault == nil {
			v := filler(c.DataType)
			if c.MaxLength != nil && *c.MaxLength < 32 && strings.HasPrefix(v, "md5(") {
				v = fmt.Sprintf("left(%s, %d)", v, *c.MaxLength)
			}
			names, values = append(names, `"`+c.ColumnName+`"`), append(values, v)
		}
	}
	q := fmt.Sprintf(`INSERT INTO %s (%s) SELECT %s`, table, strings.Join(names, ", "), strings.Join(values, ", "))
	if from != "" {
		q += " FROM " + from
	}
	return db.Exec(q, args...).Error
}

// seedOrg puts one row for org in every tenant table that accepts a generic row,
// and one child row through each parent. It returns the tables seeded.
func seedOrg(t *testing.T, db *gorm.DB, org uuid.UUID, tables []tenantTable) map[string]bool {
	t.Helper()
	seeded := map[string]bool{}
	skip := map[string]bool{"org_deletion_requests": true}
	for _, tt := range tables {
		if skip[tt.name] {
			continue
		}
		cols := columnsOf(t, db, tt.name)
		over := map[string]string{}
		for _, c := range cols {
			if c.ColumnName == "tenant_id" || c.ColumnName == "organization_id" {
				if c.DataType == "uuid" {
					over[c.ColumnName] = "'" + org.String() + "'::uuid"
				} else {
					over[c.ColumnName] = "'" + org.String() + "'"
				}
			}
			if c.ColumnName == "file_ref" {
				over[c.ColumnName] = "'" + org.String() + "/evidence.pdf'"
			}
		}
		if err := db.Transaction(func(sp *gorm.DB) error { return insertRow(sp, cols, tt.name, over, "") }); err == nil {
			seeded[tt.name] = true
		}
	}
	for _, r := range ChildTables {
		cols := columnsOf(t, db, r.Table)
		var pcol string
		for _, tt := range tables {
			if tt.name == r.Parent {
				pcol = tt.columns[0]
			}
		}
		require.NotEmpty(t, pcol, "parent %s of %s has no tenant column", r.Parent, r.Table)
		over := map[string]string{r.Column: "p." + r.ParentKey}
		from := fmt.Sprintf("(SELECT * FROM %s WHERE %s = ? LIMIT 1) p", r.Parent, pcol)
		if err := db.Transaction(func(sp *gorm.DB) error { return insertRow(sp, cols, r.Table, over, from, org.String()) }); err == nil {
			seeded[r.Table] = true
		}
	}
	return seeded
}

// counts returns, per tenant table and per child table, the rows of org.
func counts(t *testing.T, db *gorm.DB, org uuid.UUID, tables []tenantTable) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	cols := map[string][]string{}
	for _, tt := range tables {
		cols[tt.name] = tt.columns
		for _, c := range tt.columns {
			var n int64
			// tenant: c is the table's own tenant column, bound to org.
			require.NoError(t, db.Raw(fmt.Sprintf("SELECT count(*) FROM %s WHERE %s = ?", tt.name, c), org.String()).Scan(&n).Error)
			out[tt.name+"."+c] = n
		}
	}
	for _, r := range ChildTables {
		for _, pc := range cols[r.Parent] {
			var n int64
			// tenant: the child is gated through its parent's tenant column.
			require.NoError(t, db.Raw(fmt.Sprintf("SELECT count(*) FROM %s WHERE %s IN (SELECT %s FROM %s WHERE %s = ?)",
				r.Table, r.Column, r.ParentKey, r.Parent, pc), org.String()).Scan(&n).Error)
			out[r.Table+"<"+r.Parent+"."+pc] = n
		}
	}
	return out
}

type recordingBilling struct{ cancelled []string }

func (r *recordingBilling) CancelAtProvider(_ context.Context, provider, id string) error {
	r.cancelled = append(r.cancelled, provider+":"+id)
	return nil
}

type recordingFiles struct{ deleted []string }

func (r *recordingFiles) Delete(_ context.Context, key string) error {
	r.deleted = append(r.deleted, key)
	return nil
}

// TestTablePurger_Postgres covers #1533 criteria 1 to 5 on the real schema.
//
// It runs inside one transaction that is rolled back at the end: the purge's own
// transactions become savepoints. The generic rows it seeds in every table (queues
// and outboxes included) are never visible to the packages tested in parallel on
// the same database, and nothing is left behind.
func TestTablePurger_Postgres(t *testing.T) {
	db := migratedDB(t).Begin()
	require.NoError(t, db.Error)
	t.Cleanup(func() { db.Rollback() })
	ctx := context.Background()
	tables, err := DiscoverTenantTables(ctx, db)
	require.NoError(t, err)

	orgA, orgB := uuid.New(), uuid.New()
	acct := tenantguard.CrossTenant(db, "test fixture: accounts across two organisations")
	orgCols := columnsOf(t, db, "organizations")
	for _, o := range []uuid.UUID{orgA, orgB} {
		require.NoError(t, insertRow(db, orgCols, "organizations", map[string]string{"id": "'" + o.String() + "'::uuid", "is_active": "true"}, ""))
	}
	// Criterion 4: B has a legacy tenants row, A has none.
	require.NoError(t, insertRow(db, columnsOf(t, db, "tenants"), "tenants", map[string]string{"id": "'" + orgB.String() + "'::uuid"}, ""))

	seededA := seedOrg(t, db, orgA, tables)
	seedOrg(t, db, orgB, tables)
	var unseeded []string
	for _, tt := range tables {
		if !seededA[tt.name] {
			unseeded = append(unseeded, tt.name)
		}
	}
	t.Logf("seeded %d of %d tenant tables; not seeded (the generic row is refused): %v", len(tables)-len(unseeded), len(tables), unseeded)
	for _, must := range []string{"risks", "assets", "evidences", "controls", "control_tests", "control_exceptions", "compliance_frameworks", "personal_access_tokens", "invitations", "incidents", "organization_members", "refresh_tokens", "audit_events", "risk_histories", "incident_timelines"} {
		require.True(t, seededA[must], "fixture: %s must be seeded for the test to mean anything", must)
	}
	assert.Equal(t, []string{"org_deletion_requests"}, unseeded,
		"fixture: every tenant table takes a generic row but org_deletion_requests, seeded below as the request itself; teach the filler a new table's constraint")

	// Three people: lone is only in A; multi is in A (default) and active in B;
	// gone is in A and was revoked from B long ago, so nothing keeps their account.
	lone, multi, gone := uuid.New(), uuid.New(), uuid.New()
	userCols := columnsOf(t, db, "users")
	for _, u := range []struct {
		id   uuid.UUID
		home uuid.UUID
	}{{lone, orgA}, {multi, orgA}, {gone, orgA}} {
		require.NoError(t, insertRow(acct, userCols, "users", map[string]string{
			"id": "'" + u.id.String() + "'::uuid", "tenant_id": "'" + u.home.String() + "'::uuid",
			"default_org_id": "'" + u.home.String() + "'::uuid", "is_active": "true",
			"avatar_key": "'" + u.id.String() + "/avatar.png'",
		}, ""))
	}
	memCols := columnsOf(t, db, "organization_members")
	rtCols := columnsOf(t, db, "refresh_tokens")
	for _, m := range []struct {
		user, org uuid.UUID
		active    bool
	}{{lone, orgA, true}, {multi, orgA, true}, {multi, orgB, true}, {gone, orgA, true}, {gone, orgB, false}} {
		status := "'active'"
		if !m.active {
			status = "'revoked'"
		}
		require.NoError(t, insertRow(db, memCols, "organization_members", map[string]string{
			"user_id": "'" + m.user.String() + "'::uuid", "organization_id": "'" + m.org.String() + "'::uuid",
			"is_active": fmt.Sprint(m.active), "status": status,
		}, ""))
		require.NoError(t, insertRow(db, rtCols, "refresh_tokens", map[string]string{
			"user_id": "'" + m.user.String() + "'::uuid", "tenant_id": "'" + m.org.String() + "'::uuid",
		}, ""))
	}
	require.NoError(t, insertRow(db, columnsOf(t, db, "mfa_secrets"), "mfa_secrets", map[string]string{
		"user_id": "'" + multi.String() + "'::uuid", "tenant_id": "'" + orgA.String() + "'::uuid",
	}, ""))

	exportDir := t.TempDir()
	for _, o := range []uuid.UUID{orgA, orgB} {
		require.NoError(t, os.WriteFile(filepath.Join(exportDir, fmt.Sprintf("org-export-%s-1.json", o)), []byte("{}"), 0o600))
	}

	req := domain.OrgDeletionRequest{ID: uuid.New(), OrganizationID: orgA, RequestedBy: lone, Status: domain.DeletionPending,
		Reason: "closing down", ConfirmedName: "Acme", ExportPath: "x", ScheduledPurgeAt: time.Now().Add(-time.Hour)}
	require.NoError(t, db.Create(&req).Error)

	beforeA := counts(t, db, orgA, tables)
	beforeB := counts(t, db, orgB, tables)

	// A Stripe subscription for A, a hosted invoice link for A.
	require.NoError(t, db.Exec(`UPDATE subscriptions SET provider = 'stripe', provider_subscription_id = 'sub_A', status = 'active' WHERE organization_id = ?`, orgA).Error)
	require.NoError(t, db.Exec(`UPDATE invoices SET hosted_url = 'https://pay.example/inv' WHERE organization_id = ?`, orgA).Error)
	require.NoError(t, db.Exec(`UPDATE invitations SET status = 'pending' WHERE organization_id = ?`, orgA).Error)

	files := &recordingFiles{}
	billing := &recordingBilling{}
	p := NewTablePurger(db, files, exportDir).WithBilling(billing)

	// The first sweep locks the organisation out and defers the erasure until
	// every access token minted before the lockout has expired.
	t0 := time.Now()
	_, err = p.PurgeTenant(ctx, req, t0)
	require.ErrorIs(t, err, domain.ErrOrgPurgeDeferred)
	afterLock := counts(t, db, orgA, tables)
	assert.Equal(t, beforeA["risks.tenant_id"], afterLock["risks.tenant_id"], "nothing is erased at the lockout")
	var active int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM organization_members WHERE organization_id = ? AND is_active`, orgA).Scan(&active).Error)
	assert.Zero(t, active, "the lockout revokes every membership")
	assert.Zero(t, afterLock["refresh_tokens.tenant_id"], "the lockout revokes the refresh lineages")
	assert.Zero(t, afterLock["personal_access_tokens.tenant_id"], "the lockout revokes the personal access tokens")
	require.NoError(t, db.Where("id = ? AND organization_id = ?", req.ID, orgA).First(&req).Error)
	require.NotNil(t, req.LockedAt)
	// Billing stops at the lockout: the Stripe subscription is ended at Stripe.
	assert.Equal(t, []string{"stripe:sub_A"}, billing.cancelled)
	var subStatus string
	require.NoError(t, db.Raw(`SELECT status FROM subscriptions WHERE organization_id = ?`, orgA).Scan(&subStatus).Error)
	assert.Equal(t, string(domain.SubCanceled), subStatus)
	var pending int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM invitations WHERE organization_id = ? AND status = 'pending'`, orgA).Scan(&pending).Error)
	assert.Zero(t, pending, "the lockout revokes pending invitations")
	assert.Zero(t, afterLock["vendor_assessment_tokens.tenant_id"], "the lockout deletes vendor questionnaire links")
	var liveAgents int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM scanner_agents WHERE tenant_id = ? AND status <> 'revoked'`, orgA).Scan(&liveAgents).Error)
	assert.Zero(t, liveAgents, "the lockout revokes scanner agents")

	// A sweep before the settle delay still defers.
	_, err = p.PurgeTenant(ctx, req, req.LockedAt.Add(LockoutSettle-time.Minute))
	require.ErrorIs(t, err, domain.ErrOrgPurgeDeferred)

	// Criterion 3: a purge that fails after every delete ran erases nothing and
	// leaves the request pending. The lockout before it stays: nobody signs in.
	later := req.LockedAt.Add(LockoutSettle + time.Minute)
	p.beforeCommit = func(*gorm.DB) error { return errors.New("injected failure") }
	_, err = p.PurgeTenant(ctx, req, later)
	require.Error(t, err)
	require.NotErrorIs(t, err, domain.ErrOrgPurgeDeferred)
	afterFail := counts(t, db, orgA, tables)
	assert.Equal(t, beforeA["risks.tenant_id"], afterFail["risks.tenant_id"], "a failed purge rolls back")
	assert.Equal(t, beforeA["evidences.tenant_id"], afterFail["evidences.tenant_id"])
	var status string
	require.NoError(t, db.Raw(`SELECT status FROM org_deletion_requests WHERE id = ? AND organization_id = ?`, req.ID, orgA).Scan(&status).Error)
	assert.Equal(t, string(domain.DeletionPending), status, "a failed purge is not completed")

	// The retry, as the next sweep runs it.
	p.beforeCommit = nil
	report, err := p.PurgeTenant(ctx, req, later)
	require.NoError(t, err)
	require.NotNil(t, report)
	assert.Positive(t, report.Total)

	// Criterion 1: nothing of A is left in any tenant table but the retained ones.
	afterA := counts(t, db, orgA, tables)
	for k, n := range afterA {
		if _, keep := RetainedTables[strings.SplitN(k, ".", 2)[0]]; keep {
			continue
		}
		assert.Zero(t, n, "%s still holds rows of the erased organisation", k)
	}
	var orgRows int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM organizations WHERE id = ?`, orgA).Scan(&orgRows).Error)
	assert.Zero(t, orgRows, "the organisation row is gone")

	// Criterion 2: the lone member's account is gone (sign-in finds no one), and
	// no refresh lineage of A is left (refresh answers 401).
	var n int64
	require.NoError(t, acct.Raw(`SELECT count(*) FROM users WHERE id = ?`, lone).Scan(&n).Error)
	assert.Zero(t, n, "an account with no other organisation is erased")
	require.NoError(t, acct.Raw(`SELECT count(*) FROM users WHERE id = ?`, gone).Scan(&n).Error)
	assert.Zero(t, n, "a revoked membership elsewhere does not keep an account")
	require.NoError(t, acct.Raw(`SELECT count(*) FROM refresh_tokens WHERE user_id = ? OR tenant_id = ?`, lone, orgA).Scan(&n).Error)
	assert.Zero(t, n)

	// Scope OUT: a person in another organisation keeps their account, moved to B.
	var kept struct {
		TenantID     *uuid.UUID
		DefaultOrgID *uuid.UUID
	}
	require.NoError(t, acct.Raw(`SELECT tenant_id, default_org_id FROM users WHERE id = ?`, multi).Scan(&kept).Error)
	require.NotNil(t, kept.DefaultOrgID)
	assert.Equal(t, orgB, *kept.DefaultOrgID)
	assert.Equal(t, orgB, *kept.TenantID)
	require.NoError(t, acct.Raw(`SELECT count(*) FROM mfa_secrets WHERE user_id = ? AND tenant_id = ?`, multi, orgB).Scan(&n).Error)
	assert.Equal(t, int64(1), n, "the surviving account keeps its MFA, stamped with its new home")
	require.NoError(t, db.Raw(`SELECT count(*) FROM organization_members WHERE organization_id = ? AND user_id = ? AND is_active`, orgB, multi).Scan(&n).Error)
	assert.Equal(t, int64(1), n, "the membership in B is untouched")

	// Criterion 5: B is untouched, table by table. The one change is the account
	// that moved to B: its users row and its MFA secret now carry B.
	wantB := map[string]int64{}
	for k, v := range beforeB {
		wantB[k] = v
	}
	wantB["users.tenant_id"]++
	wantB["mfa_secrets.tenant_id"]++
	// gone's account is erased, its own leftover session in B with it.
	wantB["refresh_tokens.tenant_id"]--
	assert.Equal(t, wantB, counts(t, db, orgB, tables))
	require.NoError(t, db.Raw(`SELECT count(*) FROM tenants WHERE id = ?`, orgB).Scan(&n).Error)
	assert.Equal(t, int64(1), n)

	// Files: A's evidence, A's erased member's avatar and A's export, not B's.
	assert.Contains(t, files.deleted, orgA.String()+"/evidence.pdf")
	assert.Contains(t, files.deleted, lone.String()+"/avatar.png")
	assert.NotContains(t, files.deleted, orgB.String()+"/evidence.pdf")
	assert.NotContains(t, files.deleted, multi.String()+"/avatar.png")
	_, err = os.Stat(filepath.Join(exportDir, fmt.Sprintf("org-export-%s-1.json", orgA)))
	assert.True(t, os.IsNotExist(err), "A's export is erased")
	_, err = os.Stat(filepath.Join(exportDir, fmt.Sprintf("org-export-%s-1.json", orgB)))
	assert.NoError(t, err, "B's export is kept")

	// The audit trail is kept, untouched (owner, 2026-12-09), and the proof says so.
	for _, k := range []string{"audit_events.tenant_id", "audit_chain_seals.tenant_id", "audit_logs.tenant_id", "auth_audit_logs.tenant_id", "audit_retention_policies.tenant_id"} {
		assert.Equal(t, beforeA[k], afterA[k], "%s is kept", k)
		assert.Positive(t, afterA[k], "%s was seeded", k)
		assert.Equal(t, afterA[k], report.Retained[strings.SplitN(k, ".", 2)[0]], "the proof counts the kept %s", k)
	}
	assert.Equal(t, int64(1), report.Retained["invoices"])

	// The subscription row goes with the organisation and is ended only once; the
	// invoices stay, without their hosted link.
	assert.Equal(t, []string{"stripe:sub_A"}, billing.cancelled, "a canceled subscription is not cancelled again")
	assert.Zero(t, afterA["subscriptions.organization_id"])
	assert.Equal(t, int64(1), afterA["invoices.organization_id"], "invoices are kept")
	var hosted string
	require.NoError(t, db.Raw(`SELECT hosted_url FROM invoices WHERE organization_id = ?`, orgA).Scan(&hosted).Error)
	assert.Empty(t, hosted)

	// The proof: completed, counts only, no personal data left on the request.
	var proof domain.OrgDeletionRequest
	require.NoError(t, db.Where("id = ? AND organization_id = ?", req.ID, orgA).First(&proof).Error)
	assert.Equal(t, domain.DeletionCompleted, proof.Status)
	require.NotNil(t, proof.CompletedAt)
	assert.Contains(t, proof.PurgeReport, `"risks":`)
	assert.Equal(t, report.Total, proof.PurgedRows)
	assert.Empty(t, proof.Reason)
	assert.Empty(t, proof.ConfirmedName)
	assert.Empty(t, proof.ExportPath)
	assert.Equal(t, uuid.Nil, proof.RequestedBy)

	// A completed request is not purged again.
	_, err = p.PurgeTenant(ctx, req, later)
	assert.Error(t, err)
}

// TestTablePurger_EveryTableIsClassified_Postgres fails on a table the purge
// would silently leave alone: every base table either has a tenant column (and
// is erased or retained with a reason), or is a child erased through its parent,
// an account table erased by user, or a global table with a reason.
func TestTablePurger_EveryTableIsClassified_Postgres(t *testing.T) {
	db := migratedDB(t)
	tables, err := DiscoverTenantTables(context.Background(), db)
	require.NoError(t, err)
	known := map[string]bool{}
	for _, tt := range tables {
		known[tt.name] = true
	}
	for _, r := range ChildTables {
		known[r.Table] = true
	}
	for _, a := range AccountTables {
		known[a] = true
	}
	for g := range GlobalTables {
		known[g] = true
	}
	var all []string
	// tenant: pg_tables lists the schema's tables, it reads no row.
	require.NoError(t, db.Raw(`SELECT tablename FROM pg_tables WHERE schemaname = current_schema()`).Scan(&all).Error)
	for _, name := range all {
		assert.True(t, known[name], "table %s is not classified for the organisation purge: add it to ChildTables, AccountTables or GlobalTables (purger.go)", name)
	}
	// Criterion 6: every table of the isolation registry is discovered and erased.
	for _, reg := range isolation.TenantTables {
		assert.True(t, known[reg] && !isRetained(reg), "registered tenant table %s is not erased by the purge", reg)
	}
	// Every child's parent is a discovered tenant table.
	for _, r := range ChildTables {
		found := false
		for _, tt := range tables {
			found = found || tt.name == r.Parent
		}
		assert.True(t, found, "parent %s of %s has no tenant column", r.Parent, r.Table)
	}
}

func isRetained(table string) bool { _, ok := RetainedTables[table]; return ok }

// A row whose organization_id names the organisation but whose tenant_id names
// another one stops the purge instead of being erased (or kept) on a guess.
func TestTablePurger_DisagreeingOwnershipStopsThePurge_Postgres(t *testing.T) {
	db := migratedDB(t).Begin()
	require.NoError(t, db.Error)
	t.Cleanup(func() { db.Rollback() })
	tables, err := DiscoverTenantTables(context.Background(), db)
	require.NoError(t, err)
	var risks tenantTable
	for _, tt := range tables {
		if tt.name == "risks" {
			risks = tt
		}
	}
	require.Len(t, risks.columns, 2, "risks carries tenant_id and organization_id")

	orgA, orgB := uuid.New(), uuid.New()
	require.NoError(t, checkOwnership(db, risks, orgA), "nothing disagrees yet")
	require.NoError(t, insertRow(db, columnsOf(t, db, "risks"), "risks", map[string]string{
		"tenant_id": "'" + orgB.String() + "'::uuid", "organization_id": "'" + orgA.String() + "'::uuid",
	}, ""))
	require.Error(t, checkOwnership(db, risks, orgA))
	require.NoError(t, checkOwnership(db, risks, orgB), "B owns its row through tenant_id")
	where, args := owned(risks, orgA)
	var n int64
	// tenant: owned binds the table's tenant columns to orgA.
	require.NoError(t, db.Raw("SELECT count(*) FROM risks WHERE "+where, args...).Scan(&n).Error)
	assert.Zero(t, n, "B's row is never selected as A's")
}
