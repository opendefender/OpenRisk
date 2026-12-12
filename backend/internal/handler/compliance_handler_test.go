// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	applicationcompliance "github.com/opendefender/openrisk/internal/application/compliance"
	applicationevidence "github.com/opendefender/openrisk/internal/application/evidence"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/controlchain"
	"github.com/opendefender/openrisk/internal/infrastructure/controlstatus"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
	"github.com/opendefender/openrisk/internal/middleware"
	"github.com/opendefender/openrisk/internal/service"
	"github.com/opendefender/openrisk/internal/testsupport/testdb"
	"github.com/opendefender/openrisk/pkg/storage"
)

// setupComplianceSchema creates a shared in-memory SQLite DB with the
// compliance tables + unique indexes, mirroring
// backend/migrations/0028_create_compliance_schema.up.sql.
func setupComplianceSchema(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := testdb.Open(t, sqlite.Open(":memory:"), &gorm.Config{TranslateError: true})
	require.NoError(t, err)

	require.NoError(t, db.Exec(`
		CREATE TABLE compliance_frameworks (
			id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, name TEXT NOT NULL, version TEXT NOT NULL DEFAULT '',
			catalog_key TEXT NOT NULL DEFAULT '',
			catalog_content_version TEXT NOT NULL DEFAULT '', catalog_crosswalks_version TEXT NOT NULL DEFAULT '',
			catalog_pending_kinds TEXT NOT NULL DEFAULT '[]',
			catalog_version TEXT NOT NULL DEFAULT '',
			catalog_revision TEXT NOT NULL DEFAULT '',
			description TEXT, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
		);
	`).Error)
	require.NoError(t, db.Exec(`
		CREATE UNIQUE INDEX idx_compliance_frameworks_tenant_name_version
			ON compliance_frameworks(tenant_id, name, version) WHERE deleted_at IS NULL;
	`).Error)
	require.NoError(t, db.Exec(`
		CREATE TABLE compliance_controls (
			id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, framework_id TEXT NOT NULL,
			reference_code TEXT NOT NULL DEFAULT '', name TEXT NOT NULL, description TEXT,
			source_reference TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'not_implemented',
			pack_key TEXT NOT NULL DEFAULT '', pack_item_key TEXT NOT NULL DEFAULT '', pack_version TEXT NOT NULL DEFAULT '',
			pack_base TEXT, pack_base_hash TEXT, pack_retired_in TEXT NOT NULL DEFAULT '', pack_reverted_by TEXT,
			created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
		);
	`).Error)
	require.NoError(t, db.Exec(`
		CREATE UNIQUE INDEX idx_compliance_controls_tenant_fw_ref
			ON compliance_controls(tenant_id, framework_id, reference_code)
			WHERE deleted_at IS NULL AND reference_code != '';
	`).Error)
	require.NoError(t, db.Exec(`
		CREATE UNIQUE INDEX ux_compliance_controls_pack_item
			ON compliance_controls(tenant_id, framework_id, pack_key, pack_item_key)
			WHERE pack_key <> '';
	`).Error)
	// The evidence library's tables come from the models, not from hand-written
	// DDL: the two tests in this repository that were red for months were both
	// hand-written DDL that had drifted from the struct it mirrored.
	require.NoError(t, db.AutoMigrate(&domain.Evidence{}, &domain.EvidenceControlLink{}))
	// Every evidence read derives the seal from the audits (#1627, D-142).
	// Hand-written because AutoMigrate cannot build the model's Postgres
	// gen_random_uuid() default under sqlite; only the columns the seal reads.
	require.NoError(t, db.Exec(`
		CREATE TABLE compliance_audits (
			id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, framework_id TEXT,
			status TEXT NOT NULL DEFAULT 'planned', completed_at DATETIME,
			created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
		);
	`).Error)
	// The legacy repositories mirror their writes onto the control chain (#1413).
	require.NoError(t, db.AutoMigrate(controlchain.Models()...))
	require.NoError(t, db.AutoMigrate(controlstatus.Models()...))
	require.NoError(t, db.Exec(`
		CREATE TABLE control_mappings (
			id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL,
			source_control_id TEXT NOT NULL, target_control_id TEXT NOT NULL,
			relation TEXT NOT NULL DEFAULT 'equivalent', note TEXT, created_by TEXT,
			created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
		);
	`).Error)

	return db
}

// buildComplianceApp wires a real handler (real repo, real use cases, real
// local storage) behind a fake auth middleware that stamps both the tenant
// context (used by the handler) and the role claim (used by
// middleware.RequirePermissions) — so RBAC is exercised for real, not
// bypassed.
func buildComplianceApp(t *testing.T, db *gorm.DB, store storage.Storage, tenantID uuid.UUID, role string) *fiber.App {
	t.Helper()

	ps := service.NewPermissionService()
	require.NoError(t, ps.InitializeDefaultRoles())

	repo := repository.NewGormComplianceRepository(db)
	mappingRepo := repository.NewGormControlCrosswalkRepository(db)
	h := NewComplianceHandler(
		applicationcompliance.NewCreateFrameworkUseCase(repo),
		applicationcompliance.NewGetFrameworkUseCase(repo),
		applicationcompliance.NewListFrameworksUseCase(repo),
		applicationcompliance.NewDeleteFrameworkUseCase(repo),
		applicationcompliance.NewCreateControlUseCase(repo),
		applicationcompliance.NewGetControlUseCase(repo),
		applicationcompliance.NewListControlsUseCase(repo),
		applicationcompliance.NewUpdateControlUseCase(repo),
		applicationcompliance.NewDeleteControlUseCase(repo),
		applicationcompliance.NewGetComplianceProgressUseCase(repo),
		applicationcompliance.NewListCatalogsUseCase(),
		applicationcompliance.NewImportCatalogUseCase(repo),
		applicationcompliance.NewGenerateComplianceReportUseCase(repo, repository.NewGormOrganizationRepository(db), repository.NewGormUserRepository(db)),
		applicationcompliance.NewGetGapAnalysisUseCase(repo),
		applicationcompliance.NewCreateControlMappingUseCase(mappingRepo, repo),
		applicationcompliance.NewListControlMappingsUseCase(mappingRepo, repo),
		applicationcompliance.NewDeleteControlMappingUseCase(mappingRepo),
	)

	// Evidence is served by its own handler now; the per-control URLs are
	// unchanged, so this test still exercises the same flow the UI drives.
	evidenceH := NewEvidenceHandler(
		applicationevidence.NewService(repository.NewGormEvidenceRepository(db), repo, store),
	)

	app := fiber.New()
	userID := uuid.New()
	app.Use(func(c *fiber.Ctx) error {
		middleware.SetContext(c, &middleware.RequestContext{UserID: userID, OrganizationID: tenantID})
		c.Locals("user", &domain.UserClaims{ID: userID, RoleName: role})
		return c.Next()
	})

	frameworkRead := middleware.RequirePermissions(ps, domain.Permission{Resource: domain.PermissionResourceComplianceFramework, Action: domain.PermissionRead})
	frameworkCreate := middleware.RequirePermissions(ps, domain.Permission{Resource: domain.PermissionResourceComplianceFramework, Action: domain.PermissionCreate})
	controlRead := middleware.RequirePermissions(ps, domain.Permission{Resource: domain.PermissionResourceComplianceControl, Action: domain.PermissionRead})
	controlCreate := middleware.RequirePermissions(ps, domain.Permission{Resource: domain.PermissionResourceComplianceControl, Action: domain.PermissionCreate})
	controlUpdate := middleware.RequirePermissions(ps, domain.Permission{Resource: domain.PermissionResourceComplianceControl, Action: domain.PermissionUpdate})
	controlDelete := middleware.RequirePermissions(ps, domain.Permission{Resource: domain.PermissionResourceComplianceControl, Action: domain.PermissionDelete})
	evidenceRead := middleware.RequirePermissions(ps, domain.Permission{Resource: domain.PermissionResourceComplianceEvidence, Action: domain.PermissionRead})
	evidenceCreate := middleware.RequirePermissions(ps, domain.Permission{Resource: domain.PermissionResourceComplianceEvidence, Action: domain.PermissionCreate})
	evidenceDelete := middleware.RequirePermissions(ps, domain.Permission{Resource: domain.PermissionResourceComplianceEvidence, Action: domain.PermissionDelete})

	api := app.Group("/api/v1")
	api.Get("/compliance/catalogs", frameworkRead, h.ListCatalogs)
	api.Post("/compliance/frameworks/:frameworkId/import-catalog", frameworkCreate, h.ImportCatalog)
	api.Get("/compliance/frameworks", frameworkRead, h.ListFrameworks)
	api.Post("/compliance/frameworks", frameworkCreate, h.CreateFramework)
	api.Get("/compliance/frameworks/:frameworkId", frameworkRead, h.GetFramework)
	api.Get("/compliance/frameworks/:frameworkId/progress", controlRead, h.GetProgress)
	api.Get("/compliance/gap-analysis", controlRead, h.GetGapAnalysis)
	api.Get("/compliance/frameworks/:frameworkId/controls", controlRead, h.ListControls)
	api.Post("/compliance/frameworks/:frameworkId/controls", controlCreate, h.CreateControl)
	api.Get("/compliance/controls/:controlId", controlRead, h.GetControl)
	api.Patch("/compliance/controls/:controlId", controlUpdate, h.UpdateControl)
	api.Delete("/compliance/controls/:controlId", controlDelete, h.DeleteControl)
	api.Get("/compliance/controls/:controlId/evidences", evidenceRead, evidenceH.ListByControl)
	api.Post("/compliance/controls/:controlId/evidences", evidenceCreate, evidenceH.CreateForControl)
	api.Get("/compliance/evidences/:evidenceId/download", evidenceRead, evidenceH.Download)
	api.Delete("/compliance/evidences/:evidenceId", evidenceDelete, evidenceH.Delete)

	return app
}

func mustJSON(t *testing.T, v interface{}) *bytes.Reader {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return bytes.NewReader(b)
}

func newMultipartFileRequest(t *testing.T, url, fieldFilename, description, content string) *http.Request {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", fieldFilename)
	require.NoError(t, err)
	_, err = part.Write([]byte(content))
	require.NoError(t, err)
	require.NoError(t, writer.WriteField("description", description))
	require.NoError(t, writer.Close())

	req := httptest.NewRequest(http.MethodPost, url, body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

// TestComplianceE2EFlow is the automated proof of ROADMAP.md's M1
// acceptance criterion: a tenant can walk a framework end-to-end via the
// API (admin creates the framework, analyst instantiates/works a control,
// attaches and downloads evidence, and progress reflects reality).
func TestComplianceE2EFlow(t *testing.T) {
	db := setupComplianceSchema(t)
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	tenantID := uuid.New()

	adminApp := buildComplianceApp(t, db, store, tenantID, "admin")
	analystApp := buildComplianceApp(t, db, store, tenantID, "analyst")

	// 1. Admin creates a framework.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks",
		mustJSON(t, map[string]string{"name": "ISO 27001", "version": "2022"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err := adminApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	var fw domain.ComplianceFramework
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&fw))
	resp.Body.Close()

	// 2. Analyst instantiates a control under that framework.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks/"+fw.ID.String()+"/controls",
		mustJSON(t, map[string]string{"reference_code": "A.5.1.1", "name": "Policies for information security"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = analystApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	var control domain.ComplianceControl
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&control))
	resp.Body.Close()
	require.Equal(t, domain.ControlStatusNotImplemented, control.Status)

	// 3. The strict compliance rule blocks marking the control "implemented"
	//    while it has no evidence to substantiate it.
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/compliance/controls/"+control.ID.String(),
		mustJSON(t, map[string]string{"status": "implemented"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = analystApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode, "implemented must be blocked until at least one evidence exists")
	resp.Body.Close()

	// 4. Analyst uploads evidence (real multipart file).
	req = newMultipartFileRequest(t, "/api/v1/compliance/controls/"+control.ID.String()+"/evidences",
		"audit-report.pdf", "Q3 internal audit", "pdf bytes here")
	resp, err = analystApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	var evidence domain.Evidence
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&evidence))
	resp.Body.Close()

	// 5. Now that a proof is attached, the control can be marked "implemented".
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/compliance/controls/"+control.ID.String(),
		mustJSON(t, map[string]string{"status": "implemented"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = analystApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	resp.Body.Close()

	// 5. Analyst downloads it back and gets the exact bytes.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/compliance/evidences/"+evidence.ID.String()+"/download", nil)
	resp, err = analystApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	downloaded, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, "pdf bytes here", string(downloaded))

	// 6. Progress reflects the one implemented control.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/compliance/frameworks/"+fw.ID.String()+"/progress", nil)
	resp, err = analystApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	var progress applicationcompliance.ComplianceProgress
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&progress))
	resp.Body.Close()
	require.Equal(t, 1, progress.Total)
	require.InDelta(t, 100.0, progress.PercentComplete, 0.001)

	// 7. Analyst cannot delete evidence or the control (admin-only, see
	// permission.go's audit-trail-integrity rationale).
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/compliance/evidences/"+evidence.ID.String(), nil)
	resp, err = analystApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 403, resp.StatusCode)
	resp.Body.Close()

	// 8. Admin deletes evidence, then the control.
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/compliance/evidences/"+evidence.ID.String(), nil)
	resp, err = adminApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 204, resp.StatusCode)
	resp.Body.Close()

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/compliance/controls/"+control.ID.String(), nil)
	resp, err = adminApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 204, resp.StatusCode)
	resp.Body.Close()
}

func TestCreateFramework_AnalystForbidden(t *testing.T) {
	db := setupComplianceSchema(t)
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	analystApp := buildComplianceApp(t, db, store, uuid.New(), "analyst")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks",
		mustJSON(t, map[string]string{"name": "COBAC"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err := analystApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 403, resp.StatusCode, "an Analyst must not be able to create a global framework")
}

func TestCreateControl_ViewerForbidden(t *testing.T) {
	db := setupComplianceSchema(t)
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	tenantID := uuid.New()
	adminApp := buildComplianceApp(t, db, store, tenantID, "admin")
	viewerApp := buildComplianceApp(t, db, store, tenantID, "viewer")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks",
		mustJSON(t, map[string]string{"name": "PCI-DSS", "version": "4.0"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err := adminApp.Test(req)
	require.NoError(t, err)
	var fw domain.ComplianceFramework
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&fw))
	resp.Body.Close()

	req = httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks/"+fw.ID.String()+"/controls",
		mustJSON(t, map[string]string{"name": "Requirement 1"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = viewerApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 403, resp.StatusCode, "a Viewer must not be able to create a control")
}

func TestControl_CrossTenant_NotFoundAtHandlerLevel(t *testing.T) {
	db := setupComplianceSchema(t)
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	tenantA := uuid.New()
	tenantB := uuid.New()
	appA := buildComplianceApp(t, db, store, tenantA, "admin")
	appB := buildComplianceApp(t, db, store, tenantB, "admin")

	// Create framework + control under tenantA.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks",
		mustJSON(t, map[string]string{"name": "SOC 2", "version": "2023"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err := appA.Test(req)
	require.NoError(t, err)
	var fw domain.ComplianceFramework
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&fw))
	resp.Body.Close()

	req = httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks/"+fw.ID.String()+"/controls",
		mustJSON(t, map[string]string{"name": "CC1.1"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = appA.Test(req)
	require.NoError(t, err)
	var control domain.ComplianceControl
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&control))
	resp.Body.Close()

	// tenantB (different app instance, same DB) must get 404 on Get/Patch/Delete.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/compliance/controls/"+control.ID.String(), nil)
	resp, err = appB.Test(req)
	require.NoError(t, err)
	require.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()

	req = httptest.NewRequest(http.MethodPatch, "/api/v1/compliance/controls/"+control.ID.String(),
		mustJSON(t, map[string]string{"status": "implemented"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = appB.Test(req)
	require.NoError(t, err)
	require.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/compliance/controls/"+control.ID.String(), nil)
	resp, err = appB.Test(req)
	require.NoError(t, err)
	require.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()

	// The control must still exist for tenantA.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/compliance/controls/"+control.ID.String(), nil)
	resp, err = appA.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	resp.Body.Close()
}

func TestEvidenceDownload_CrossTenant_NotFound(t *testing.T) {
	db := setupComplianceSchema(t)
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	tenantA := uuid.New()
	tenantB := uuid.New()
	appA := buildComplianceApp(t, db, store, tenantA, "admin")
	appB := buildComplianceApp(t, db, store, tenantB, "admin")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks",
		mustJSON(t, map[string]string{"name": "NIST CSF", "version": "2.0"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err := appA.Test(req)
	require.NoError(t, err)
	var fw domain.ComplianceFramework
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&fw))
	resp.Body.Close()

	req = httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks/"+fw.ID.String()+"/controls",
		mustJSON(t, map[string]string{"name": "ID.AM-1"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = appA.Test(req)
	require.NoError(t, err)
	var control domain.ComplianceControl
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&control))
	resp.Body.Close()

	req = newMultipartFileRequest(t, "/api/v1/compliance/controls/"+control.ID.String()+"/evidences",
		"secret.pdf", "confidential", "sensitive content")
	resp, err = appA.Test(req)
	require.NoError(t, err)
	var evidence domain.Evidence
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&evidence))
	resp.Body.Close()

	// tenantB guessing the evidence ID must not be able to download it.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/compliance/evidences/"+evidence.ID.String()+"/download", nil)
	resp, err = appB.Test(req)
	require.NoError(t, err)
	require.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()
}

// TestListCatalogs_IncludesISO27001AndPlaceholders is the automated proof of ROADMAP.md's M2
// acceptance criterion for the catalog-listing side: ISO 27001:2022 is offered as available,
// and the not-yet-modeled African frameworks are listed as explicit placeholders rather than
// silently absent.
func TestListCatalogs_IncludesISO27001AndPlaceholders(t *testing.T) {
	db := setupComplianceSchema(t)
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	adminApp := buildComplianceApp(t, db, store, uuid.New(), "admin")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/compliance/catalogs", nil)
	resp, err := adminApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	rawBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	resp.Body.Close()

	// Assert the actual wire format, not just a struct-to-struct round trip: decoding JSON
	// into the exact same untagged Go struct used to encode it silently hides a missing/wrong
	// `json:` tag (Go's decoder matches field names case-insensitively as a fallback), which is
	// exactly the bug a live browser check caught here — CatalogSummary had no json tags at all,
	// so every catalog serialized as "Available" instead of "available" and the frontend (which
	// only knows the openapi.yaml contract) read undefined and rendered every catalog as unavailable.
	require.Contains(t, string(rawBody), `"available"`)
	require.Contains(t, string(rawBody), `"control_count"`)
	require.Contains(t, string(rawBody), `"review":{"status":"unreviewed"`)

	var catalogs []applicationcompliance.CatalogSummary
	require.NoError(t, json.Unmarshal(rawBody, &catalogs))

	byKey := map[string]applicationcompliance.CatalogSummary{}
	for _, c := range catalogs {
		byKey[c.Key] = c
	}
	require.Contains(t, byKey, "iso27001-2022")
	require.True(t, byKey["iso27001-2022"].Available)
	require.Equal(t, 93, byKey["iso27001-2022"].ControlCount)
	require.Equal(t, "unreviewed", byKey["iso27001-2022"].Review.Status)

	// African regulatory frameworks are now real, available catalogs.
	for _, key := range []string{"cobac", "bceao", "antic-cm"} {
		require.Contains(t, byKey, key)
		require.True(t, byKey[key].Available, "catalog %q must be marked available", key)
		require.Greater(t, byKey[key].ControlCount, 0, "catalog %q must carry controls", key)
	}

	// The Cameroonian data-protection law is WITHDRAWN: absent from the picker
	// entirely, not shown as "coming soon". Offering a framework the product
	// cannot cite article by article invites a compliance officer to import a
	// shell and believe they have a programme — it would then count in the
	// dashboard, the gap analysis and the report.
	require.NotContains(t, byKey, "cm-loi-2024-017",
		"a withdrawn catalog must not appear in the import picker")

	// Business continuity, modelled clause by clause.
	require.Contains(t, byKey, "iso22301-2019")
	require.True(t, byKey["iso22301-2019"].Available)
	require.Greater(t, byKey["iso22301-2019"].ControlCount, 0)
}

// Importing a withdrawn catalog must fail with a reason a compliance officer can
// act on, not a generic "unavailable" they cannot plan around.
func TestImportCatalog_WithdrawnIsRefusedWithItsReason(t *testing.T) {
	db := setupComplianceSchema(t)
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	tenantID := uuid.New()
	adminApp := buildComplianceApp(t, db, store, tenantID, "admin")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks",
		mustJSON(t, map[string]string{"name": "Cameroun PDP", "version": "2024"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err := adminApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	var fw domain.ComplianceFramework
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&fw))
	resp.Body.Close()

	req = httptest.NewRequest(http.MethodPost,
		"/api/v1/compliance/frameworks/"+fw.ID.String()+"/import-catalog",
		mustJSON(t, map[string]string{"catalog_key": "cm-loi-2024-017"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = adminApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	resp.Body.Close()
	require.Contains(t, string(body), "retiré",
		"the refusal must say the catalog was withdrawn")
	require.Contains(t, string(body), "CM-LOI-2024-017-reconstruction.md",
		"the refusal must point at the work that would bring it back")
}

// TestImportCatalog_AdminSuccess_AnalystForbidden is the automated proof of ROADMAP.md's M2
// acceptance criterion: an admin can load ISO 27001:2022's full 93 controls into a framework
// in one call instead of entering each by hand, it's idempotent, and it's gated the same as
// framework creation (global, structural change) — an analyst cannot do it.
func TestImportCatalog_AdminSuccess_AnalystForbidden(t *testing.T) {
	db := setupComplianceSchema(t)
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	tenantID := uuid.New()
	adminApp := buildComplianceApp(t, db, store, tenantID, "admin")
	analystApp := buildComplianceApp(t, db, store, tenantID, "analyst")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks",
		mustJSON(t, map[string]string{"name": "ISO 27001", "version": "2022"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err := adminApp.Test(req)
	require.NoError(t, err)
	var fw domain.ComplianceFramework
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&fw))
	resp.Body.Close()

	// Analyst cannot import — same permission tier as creating a framework.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks/"+fw.ID.String()+"/import-catalog",
		mustJSON(t, map[string]string{"catalog_key": "iso27001-2022"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = analystApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 403, resp.StatusCode)
	resp.Body.Close()

	// Admin imports the full catalog.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks/"+fw.ID.String()+"/import-catalog",
		mustJSON(t, map[string]string{"catalog_key": "iso27001-2022"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = adminApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	var result applicationcompliance.ImportCatalogResult
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&result))
	resp.Body.Close()
	require.Equal(t, 93, result.Imported)
	require.Equal(t, 0, result.Skipped)

	// The controls are actually there, tenant-scoped, with a source citation each.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/compliance/frameworks/"+fw.ID.String()+"/controls", nil)
	resp, err = adminApp.Test(req)
	require.NoError(t, err)
	var controls []domain.ComplianceControl
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&controls))
	resp.Body.Close()
	require.Len(t, controls, 93)
	for _, c := range controls {
		require.Equal(t, tenantID, c.TenantID)
		require.NotEmpty(t, c.SourceReference)
	}

	// Re-importing is idempotent: everything is already there, nothing new created.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks/"+fw.ID.String()+"/import-catalog",
		mustJSON(t, map[string]string{"catalog_key": "iso27001-2022"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = adminApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&result))
	resp.Body.Close()
	require.Equal(t, 0, result.Imported)
	require.Equal(t, 93, result.Skipped)
}

// TestImportCatalog_UnavailableCatalog_ValidationError proves a placeholder catalog (no
// reviewed content) is rejected rather than silently importing nothing.
func TestImportCatalog_UnavailableCatalog_ValidationError(t *testing.T) {
	db := setupComplianceSchema(t)
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	adminApp := buildComplianceApp(t, db, store, uuid.New(), "admin")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks",
		mustJSON(t, map[string]string{"name": "Data protection"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err := adminApp.Test(req)
	require.NoError(t, err)
	var fw domain.ComplianceFramework
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&fw))
	resp.Body.Close()

	// cm-loi-2024-017 is a genuine placeholder (no reviewed content) — importing it must 400.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/compliance/frameworks/"+fw.ID.String()+"/import-catalog",
		mustJSON(t, map[string]string{"catalog_key": "cm-loi-2024-017"}))
	req.Header.Set("Content-Type", "application/json")
	resp, err = adminApp.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
	resp.Body.Close()
}
