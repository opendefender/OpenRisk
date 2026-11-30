// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package repository

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/testsupport/sqliteschema"
	"github.com/opendefender/openrisk/internal/testsupport/testdb"
)

// #1561: re-saving a scanner connector or the ticketing config updates with a
// tenant filter on the write itself. Every database here runs the tenant guard
// in enforce mode (testdb), which fails the test on any unscoped statement
// coming from the repository, and the UPDATE statements are recorded so the
// test reads the WHERE clause the engine received.

// updateRecorder keeps the SQL of every UPDATE the database runs.
type updateRecorder struct {
	mu  sync.Mutex
	sql []string
}

func (u *updateRecorder) install(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Callback().Update().After("gorm:update").Register("test:record_update_1561", func(tx *gorm.DB) {
		u.mu.Lock()
		defer u.mu.Unlock()
		u.sql = append(u.sql, tx.Statement.SQL.String())
	}))
}

func (u *updateRecorder) all() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.sql...)
}

// tok gives each seeded connector its own webhook token: an empty token on two
// rows hits the deployment-wide unique index, a separate defect (#1560).
func tok() string { return "tok-" + uuid.NewString() }

func vulnIntegSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := testdb.Open(t, sqlite.Open("file:"+uuid.NewString()+"?mode=memory"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE vuln_integrations (id TEXT PRIMARY KEY)`).Error)
	require.NoError(t, sqliteschema.Reconcile(db, "vuln_integrations", &domain.VulnIntegration{}))
	require.NoError(t, db.Exec(`CREATE TABLE vuln_ticketing_configs (id TEXT PRIMARY KEY)`).Error)
	require.NoError(t, sqliteschema.Reconcile(db, "vuln_ticketing_configs", &domain.VulnTicketingConfig{}))
	return db
}

// vulnIntegPostgres opens a throwaway schema on DATABASE_URL, or skips.
func vulnIntegPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	cfg := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), TranslateError: true}
	admin, err := testdb.Open(t, postgres.Open(dsn), cfg)
	require.NoError(t, err)
	schema := "vulninteg1561_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	require.NoError(t, admin.Exec("CREATE SCHEMA "+schema).Error)
	t.Cleanup(func() {
		admin.Exec("DROP SCHEMA " + schema + " CASCADE")
		if s, err := admin.DB(); err == nil {
			_ = s.Close()
		}
	})
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	db, err := testdb.Open(t, postgres.Open(dsn+sep+"search_path="+schema), cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		if s, err := db.DB(); err == nil {
			_ = s.Close()
		}
	})
	require.NoError(t, db.AutoMigrate(&domain.VulnIntegration{}, &domain.VulnTicketingConfig{}))
	return db
}

var vulnIntegEngines = []struct {
	name string
	open func(*testing.T) *gorm.DB
}{
	{"sqlite", vulnIntegSQLite},
	{"postgres", vulnIntegPostgres},
}

func assertUpdatesScoped(t *testing.T, rec *updateRecorder) {
	t.Helper()
	updates := rec.all()
	require.NotEmpty(t, updates, "the re-save must run an UPDATE")
	for _, q := range updates {
		assert.Contains(t, q, "tenant_id = ", "UPDATE without a tenant filter: %s", q)
	}
}

func TestUpsertIntegration_ResaveFiltersByTenant_Success(t *testing.T) {
	for _, e := range vulnIntegEngines {
		t.Run(e.name, func(t *testing.T) {
			db := e.open(t)
			repo := NewGormVulnIntegrationRepository(db)
			ctx := context.Background()
			tenantA, tenantB := uuid.New(), uuid.New()

			// Tenant B owns a connector of the same source, so same key shape.
			b := &domain.VulnIntegration{ID: uuid.New(), TenantID: tenantB, Source: domain.VulnSourceOpenVAS, Name: "b-original", Enabled: true, WebhookToken: tok()}
			require.NoError(t, repo.UpsertIntegration(ctx, b))
			a := &domain.VulnIntegration{ID: uuid.New(), TenantID: tenantA, Source: domain.VulnSourceOpenVAS, Name: "a-original", Enabled: true, WebhookToken: tok()}
			require.NoError(t, repo.UpsertIntegration(ctx, a))
			aID := a.ID

			rec := &updateRecorder{}
			rec.install(t, db)
			resave := &domain.VulnIntegration{TenantID: tenantA, Source: domain.VulnSourceOpenVAS, Name: "a-renamed", Enabled: true, ScheduleMinutes: 60}
			require.NoError(t, repo.UpsertIntegration(ctx, resave), "a re-save is refused by the tenant guard when unscoped")
			assert.Equal(t, aID, resave.ID, "a re-save keeps the row's id")
			assertUpdatesScoped(t, rec)

			gotA, err := repo.GetIntegration(ctx, aID, tenantA)
			require.NoError(t, err)
			require.NotNil(t, gotA)
			assert.Equal(t, "a-renamed", gotA.Name)
			assert.Equal(t, 60, gotA.ScheduleMinutes)

			gotB, err := repo.GetIntegration(ctx, b.ID, tenantB)
			require.NoError(t, err)
			require.NotNil(t, gotB)
			assert.Equal(t, "b-original", gotB.Name, "another tenant's connector is untouched")
			assert.Equal(t, 0, gotB.ScheduleMinutes)
		})
	}
}

// The pull outcome goes through the same update (livepull.go touch): the
// last_pull_* columns are written for the caller's row only.
func TestUpsertIntegration_PullOutcomePersisted_Success(t *testing.T) {
	for _, e := range vulnIntegEngines {
		t.Run(e.name, func(t *testing.T) {
			db := e.open(t)
			repo := NewGormVulnIntegrationRepository(db)
			ctx := context.Background()
			tenantA, tenantB := uuid.New(), uuid.New()
			b := &domain.VulnIntegration{ID: uuid.New(), TenantID: tenantB, Source: domain.VulnSourceOpenVAS, Name: "b", Enabled: true, WebhookToken: tok()}
			require.NoError(t, repo.UpsertIntegration(ctx, b))
			a := &domain.VulnIntegration{ID: uuid.New(), TenantID: tenantA, Source: domain.VulnSourceOpenVAS, Name: "a", Enabled: true, WebhookToken: tok()}
			require.NoError(t, repo.UpsertIntegration(ctx, a))

			loaded, err := repo.GetIntegration(ctx, a.ID, tenantA)
			require.NoError(t, err)
			require.NotNil(t, loaded)
			now := loaded.CreatedAt
			loaded.LastPullAt = &now
			loaded.LastPullStatus = "error"
			loaded.LastPullError = "openvas: not wired"
			loaded.LastPullCount = 3
			require.NoError(t, repo.UpsertIntegration(ctx, loaded))

			got, err := repo.GetIntegration(ctx, a.ID, tenantA)
			require.NoError(t, err)
			require.NotNil(t, got.LastPullAt)
			assert.Equal(t, "error", got.LastPullStatus)
			assert.Equal(t, "openvas: not wired", got.LastPullError)
			assert.Equal(t, 3, got.LastPullCount)

			gotB, err := repo.GetIntegration(ctx, b.ID, tenantB)
			require.NoError(t, err)
			assert.Nil(t, gotB.LastPullAt, "another tenant's pull status is untouched")
			assert.Empty(t, gotB.LastPullError)
		})
	}
}

// A tenant without a connector re-saving nothing finds nothing: the lookup is
// tenant-filtered, so another tenant's row is never the one updated.
func TestUpsertIntegration_OtherTenantRow_NotFound(t *testing.T) {
	for _, e := range vulnIntegEngines {
		t.Run(e.name, func(t *testing.T) {
			db := e.open(t)
			repo := NewGormVulnIntegrationRepository(db)
			ctx := context.Background()
			tenantA, tenantB := uuid.New(), uuid.New()
			b := &domain.VulnIntegration{ID: uuid.New(), TenantID: tenantB, Source: domain.VulnSourceOpenVAS, Name: "b", Enabled: true, WebhookToken: tok()}
			require.NoError(t, repo.UpsertIntegration(ctx, b))

			got, err := repo.GetIntegration(ctx, b.ID, tenantA)
			require.NoError(t, err)
			assert.Nil(t, got, "tenant A cannot read tenant B's connector")
		})
	}
}

func TestUpsertTicketing_ResaveFiltersByTenant_Success(t *testing.T) {
	for _, e := range vulnIntegEngines {
		t.Run(e.name, func(t *testing.T) {
			db := e.open(t)
			repo := NewGormVulnIntegrationRepository(db)
			ctx := context.Background()
			tenantA, tenantB := uuid.New(), uuid.New()

			require.NoError(t, repo.UpsertTicketing(ctx, &domain.VulnTicketingConfig{ID: uuid.New(), TenantID: tenantB, Provider: "jira", BaseURL: "https://b.example"}))
			require.NoError(t, repo.UpsertTicketing(ctx, &domain.VulnTicketingConfig{ID: uuid.New(), TenantID: tenantA, Provider: "jira", BaseURL: "https://a.example"}))

			rec := &updateRecorder{}
			rec.install(t, db)
			require.NoError(t, repo.UpsertTicketing(ctx, &domain.VulnTicketingConfig{TenantID: tenantA, Provider: "servicenow", BaseURL: "https://a2.example", Enabled: true}))
			assertUpdatesScoped(t, rec)

			gotA, err := repo.GetTicketing(ctx, tenantA)
			require.NoError(t, err)
			require.NotNil(t, gotA)
			assert.Equal(t, domain.VulnTicketProvider("servicenow"), gotA.Provider)
			assert.Equal(t, "https://a2.example", gotA.BaseURL)

			gotB, err := repo.GetTicketing(ctx, tenantB)
			require.NoError(t, err)
			require.NotNil(t, gotB)
			assert.Equal(t, domain.VulnTicketProvider("jira"), gotB.Provider, "another tenant's ticketing config is untouched")
			assert.Equal(t, "https://b.example", gotB.BaseURL)
		})
	}
}

func TestUpsertTicketing_OtherTenant_NotFound(t *testing.T) {
	for _, e := range vulnIntegEngines {
		t.Run(e.name, func(t *testing.T) {
			db := e.open(t)
			repo := NewGormVulnIntegrationRepository(db)
			ctx := context.Background()
			require.NoError(t, repo.UpsertTicketing(ctx, &domain.VulnTicketingConfig{ID: uuid.New(), TenantID: uuid.New(), Provider: "jira"}))
			got, err := repo.GetTicketing(ctx, uuid.New())
			require.NoError(t, err)
			assert.Nil(t, got)
		})
	}
}
