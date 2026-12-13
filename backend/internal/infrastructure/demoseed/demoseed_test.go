// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package demoseed

import (
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/testsupport/sqliteschema"
	"github.com/opendefender/openrisk/internal/testsupport/testdb"
)

// #1615: the seeder is the only code allowed to create data nobody asked for.
// These tests pin the two halves of that rule: it does nothing unless DEMO_MODE
// is literally true, and what it does create stays inside the one tenant it was
// given and is marked as demonstration content.

// repoFixtures is dev/fixtures from this package's directory.
var repoFixtures = filepath.Join("..", "..", "..", "..", "dev", "fixtures")

func newSeedDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := testdb.Open(t, sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	for _, ddl := range []string{
		`CREATE TABLE assets (id TEXT PRIMARY KEY)`,
		`CREATE TABLE asset_dependencies (id TEXT PRIMARY KEY)`,
		`CREATE TABLE risks (id TEXT PRIMARY KEY)`,
		`CREATE TABLE risk_assets (risk_id TEXT, asset_id TEXT, PRIMARY KEY (risk_id, asset_id))`,
		`CREATE TABLE incidents (id INTEGER PRIMARY KEY AUTOINCREMENT)`,
		// Risk's create hook writes a history row.
		`CREATE TABLE risk_histories (id TEXT PRIMARY KEY)`,
	} {
		require.NoError(t, db.Exec(ddl).Error)
	}
	for _, m := range []struct {
		table string
		model any
	}{
		{"assets", &domain.Asset{}},
		{"asset_dependencies", &domain.AssetDependency{}},
		{"risks", &domain.Risk{}},
		{"incidents", &domain.Incident{}},
		{"risk_histories", &domain.RiskHistory{}},
	} {
		require.NoError(t, sqliteschema.Reconcile(db, m.table, m.model))
	}
	return db
}

func count(t *testing.T, db *gorm.DB, table, where string, args ...any) int64 {
	t.Helper()
	var n int64
	require.NoError(t, db.Table(table).Where(where, args...).Count(&n).Error)
	return n
}

func TestEnabled_OnlyLiteralTrue(t *testing.T) {
	for v, want := range map[string]bool{
		"true": true, "TRUE": true, " True ": true,
		"": false, "false": false, "1": false, "yes": false, "on": false,
	} {
		t.Setenv(EnvFlag, v)
		assert.Equal(t, want, Enabled(), "DEMO_MODE=%q", v)
	}
}

func TestSeed_Success(t *testing.T) {
	t.Setenv(EnvFlag, "true")
	t.Setenv(envFixturesDir, repoFixtures)
	db := newSeedDB(t)
	tenant, other := uuid.New(), uuid.New()

	// Another tenant already holds data. The "already seeded?" test must be
	// scoped to the target tenant, so this must not make the seeder skip.
	require.NoError(t, db.Create(&domain.Asset{ID: uuid.New(), TenantID: other, OrganizationID: other, Name: "real asset", Type: "server"}).Error)

	res, err := Seed(db, tenant, uuid.New())
	require.NoError(t, err)
	require.False(t, res.Skipped, "data in another tenant must not stop this tenant being seeded")
	require.Positive(t, res.Assets)
	require.Positive(t, res.Risks)
	require.Positive(t, res.Incidents)

	// Everything lands in the tenant it was given, and nowhere else.
	assert.EqualValues(t, res.Assets, count(t, db, "assets", "tenant_id = ?", tenant))
	assert.EqualValues(t, res.Risks, count(t, db, "risks", "tenant_id = ?", tenant))
	assert.EqualValues(t, res.Incidents, count(t, db, "incidents", "tenant_id = ?", tenant.String()))
	assert.EqualValues(t, res.Dependencies, count(t, db, "asset_dependencies", "tenant_id = ?", tenant))
	assert.EqualValues(t, 1, count(t, db, "assets", "tenant_id <> ?", tenant), "only the other tenant's own asset")
	assert.Zero(t, count(t, db, "risks", "tenant_id <> ?", tenant))
	assert.Zero(t, count(t, db, "asset_dependencies", "tenant_id <> ?", tenant))
	assert.Zero(t, count(t, db, "incidents", "tenant_id <> ?", tenant.String()))

	// Every seeded asset says it is demonstration content.
	assert.Zero(t, count(t, db, "assets", "tenant_id = ? AND source <> ?", tenant, "DEMO"))

	// A restart does not multiply the dataset.
	again, err := Seed(db, tenant, uuid.New())
	require.NoError(t, err)
	assert.True(t, again.Skipped)
	assert.EqualValues(t, res.Assets, count(t, db, "assets", "tenant_id = ?", tenant))

	// The other tenant still holds exactly its own asset.
	assert.EqualValues(t, 1, count(t, db, "assets", "tenant_id = ?", other))

	// A third, empty tenant is seeded in full: the skip is per tenant.
	third := uuid.New()
	res3, err := Seed(db, third, uuid.New())
	require.NoError(t, err)
	assert.False(t, res3.Skipped)
	assert.Equal(t, res.Assets, res3.Assets)
	assert.Equal(t, res.Risks, res3.Risks)
}

func TestSeed_NotFound(t *testing.T) {
	t.Setenv(EnvFlag, "true")
	t.Setenv(envFixturesDir, t.TempDir()) // no demo.json, and the defaults do not resolve from here
	db := newSeedDB(t)

	_, err := Seed(db, uuid.New(), uuid.New())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "demo.json not found")
	assert.Zero(t, count(t, db, "assets", "1 = 1"))
}

// Without DEMO_MODE=true the seeder is not allowed to write anything: this is
// the guard a production install relies on.
func TestSeed_Unauthorized(t *testing.T) {
	t.Setenv(envFixturesDir, repoFixtures)
	db := newSeedDB(t)

	for _, v := range []string{"", "false", "1"} {
		t.Setenv(EnvFlag, v)
		res, err := Seed(db, uuid.New(), uuid.New())
		require.NoError(t, err)
		assert.Equal(t, Result{}, res, "DEMO_MODE=%q", v)
	}
	assert.Zero(t, count(t, db, "assets", "1 = 1"))
	assert.Zero(t, count(t, db, "risks", "1 = 1"))

	// Enabled, it still refuses to seed without a tenant.
	t.Setenv(EnvFlag, "true")
	_, err := Seed(db, uuid.Nil, uuid.New())
	require.Error(t, err)
	assert.Zero(t, count(t, db, "assets", "1 = 1"))
}
