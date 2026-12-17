// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	applicationcompliance "github.com/opendefender/openrisk/internal/application/compliance"
	"github.com/opendefender/openrisk/internal/domain"
)

// #1181 — one framework, one catalogue, through the real handler, use case and
// repository on SQLite.

func frameworkCatalogKey(t *testing.T, db *gorm.DB, fw uuid.UUID) string {
	t.Helper()
	var got domain.ComplianceFramework
	require.NoError(t, db.First(&got, "id = ?", fw).Error)
	return got.CatalogKey
}

// Criterion 1: importing a second catalogue into a framework is a 409 that
// names the reason, and the framework keeps its controls and its key.
func TestImportCatalog_Conflict_SecondCatalogueIntoSameFramework(t *testing.T) {
	db := packSchema(t)
	tenant := uuid.New()
	app := buildPackApp(db, tenant, packPerms)
	fw := newFramework(t, app, "ISO 27001")
	code, first := importCatalog(t, app, fw, "iso27001-2022")
	require.Equal(t, 200, code)
	before := countRows(t, db, &domain.ComplianceControl{}, "framework_id = ?", fw)
	require.EqualValues(t, first.Imported, before)

	body, _ := json.Marshal(map[string]string{"catalog_key": "soc2-tsc"})
	status, _, out := doReq(t, app, http.MethodPost, "/api/v1/compliance/frameworks/"+fw.String()+"/import-catalog", body)

	require.Equal(t, http.StatusConflict, status, string(out))
	var resp map[string]any
	require.NoError(t, json.Unmarshal(out, &resp))
	assert.Equal(t, applicationcompliance.ReasonCatalogMismatch, resp["code"])
	assert.Contains(t, resp["error"], "ISO 27001")
	assert.NotContains(t, string(out), "framework catalog", "the internal detail is not sent")
	assert.Equal(t, before, countRows(t, db, &domain.ComplianceControl{}, "framework_id = ?", fw), "no control added")
	assert.Equal(t, "iso27001-2022", frameworkCatalogKey(t, db, fw), "the framework is not relabelled")
}

// Criterion 1: an unstamped framework that already holds another catalogue's
// controls (provenance set) is refused the same way.
func TestImportCatalog_Conflict_UnstampedFrameworkWithForeignControls(t *testing.T) {
	db := packSchema(t)
	tenant := uuid.New()
	app := buildPackApp(db, tenant, packPerms)
	fw := newFramework(t, app, "Mixed")
	code, _ := importCatalog(t, app, fw, "soc2-tsc")
	require.Equal(t, 200, code)
	require.NoError(t, db.Model(&domain.ComplianceFramework{}).Where("id = ?", fw).Update("catalog_key", "").Error)
	before := countRows(t, db, &domain.ComplianceControl{}, "framework_id = ?", fw)

	code, _ = importCatalog(t, app, fw, "iso27001-2022")

	assert.Equal(t, http.StatusConflict, code)
	assert.Equal(t, before, countRows(t, db, &domain.ComplianceControl{}, "framework_id = ?", fw))
	assert.Empty(t, frameworkCatalogKey(t, db, fw))
}

// Criterion 3: re-importing the same catalogue is idempotent and names every
// skipped code.
func TestImportCatalog_ReimportSameCatalogueListsSkippedCodes(t *testing.T) {
	db := packSchema(t)
	tenant := uuid.New()
	app := buildPackApp(db, tenant, packPerms)
	fw := newFramework(t, app, "ISO")
	code, first := importCatalog(t, app, fw, "iso27001-2022")
	require.Equal(t, 200, code)
	assert.Empty(t, first.SkippedCodes)
	assert.NotNil(t, first.SkippedCodes)

	code, again := importCatalog(t, app, fw, "iso27001-2022")

	require.Equal(t, 200, code)
	assert.Zero(t, again.Imported)
	assert.Equal(t, again.Total, again.Skipped)
	require.Len(t, again.SkippedCodes, again.Total)
	assert.Equal(t, "A.5.1", again.SkippedCodes[0])
	assert.EqualValues(t, first.Imported, countRows(t, db, &domain.ComplianceControl{}, "framework_id = ?", fw), "nothing duplicated")
}

// Criterion 2: a write failing halfway leaves no control and no stamp behind.
func TestImportCatalog_FailureMidImportLeavesNothing(t *testing.T) {
	db := packSchema(t)
	tenant := uuid.New()
	app := buildPackApp(db, tenant, packPerms)
	fw := newFramework(t, app, "ISO")

	boom := errors.New("injected write failure")
	calls := 0
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:fail_import_1181", func(tx *gorm.DB) {
		if tx.Statement.Table == "compliance_controls" {
			calls++
			if calls == 40 {
				_ = tx.AddError(boom)
			}
		}
	}))
	t.Cleanup(func() { _ = db.Callback().Create().Remove("test:fail_import_1181") })

	code, _ := importCatalog(t, app, fw, "iso27001-2022")

	assert.GreaterOrEqual(t, code, 500)
	assert.GreaterOrEqual(t, calls, 40, "the failure struck after controls had been written")
	assert.Zero(t, countRows(t, db, &domain.ComplianceControl{}, "framework_id = ?", fw), "all or nothing")
	assert.Empty(t, frameworkCatalogKey(t, db, fw), "no stamp remains")
}
