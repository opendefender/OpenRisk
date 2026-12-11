// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

// Proof for #1626 (evidence versions) at the HTTP boundary: real handler, real
// repository, LocalStorage in a TempDir, the route-level permission gates of
// main.go.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	applicationevidence "github.com/opendefender/openrisk/internal/application/evidence"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
	"github.com/opendefender/openrisk/internal/middleware"
)

const evPDFv2 = "%PDF-1.7\n1 0 obj\n<<>>\nendobj\n% corrected\n"

const permsEvidenceRW = "compliance:evidences:read,compliance:evidences:create"

type evVersionsEnv struct {
	*uaEvidenceEnv
	app *fiber.App
}

func newEvVersionsEnv(t *testing.T) *evVersionsEnv {
	t.Helper()
	e := newUAEvidenceEnv(t)
	repo := repository.NewGormEvidenceRepository(e.db)
	h := NewEvidenceHandler(applicationevidence.NewService(repo, repository.NewGormComplianceRepository(e.db), e.store))

	app := fiber.New()
	api := app.Group("/api/v1")
	api.Use(func(c *fiber.Ctx) error {
		ctx := &middleware.RequestContext{}
		if v, err := uuid.Parse(c.Get("X-Test-Tenant")); err == nil {
			ctx.OrganizationID = v
		}
		if v, err := uuid.Parse(c.Get("X-Test-User")); err == nil {
			ctx.UserID = v
		}
		middleware.SetContext(c, ctx)
		c.Locals("permissions", strings.Split(c.Get("X-Test-Perms"), ","))
		return c.Next()
	})
	read := middleware.RequirePermission("compliance:evidences:read")
	create := middleware.RequirePermission("compliance:evidences:create")
	api.Post("/evidence", create, h.Create)
	api.Get("/evidence/:evidenceId", read, h.Get)
	api.Get("/evidence/:evidenceId/download", read, h.Download)
	api.Get("/evidence/:evidenceId/versions", read, h.Versions)
	api.Post("/evidence/:evidenceId/versions", create, h.ReplaceFile)
	return &evVersionsEnv{uaEvidenceEnv: e, app: app}
}

func (e *evVersionsEnv) do(t *testing.T, method, path string, tenant uuid.UUID, perms, filename, content string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if filename != "" {
		body, ctype := uaMultipart(t, filename, content, map[string]string{"title": "access review", "control_ids": e.control.String()})
		req = httptest.NewRequest(method, path, body)
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("X-Test-Tenant", tenant.String())
	req.Header.Set("X-Test-User", uuid.NewString())
	req.Header.Set("X-Test-Perms", perms)
	resp, err := e.app.Test(req, -1)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func (e *evVersionsEnv) createE1(t *testing.T) domain.Evidence {
	t.Helper()
	status, raw := e.do(t, "POST", "/api/v1/evidence", e.tenantA, permsEvidenceRW, "review.pdf", uaPDF)
	require.Equal(t, 201, status, string(raw))
	var ev domain.Evidence
	require.NoError(t, json.Unmarshal(raw, &ev))
	return ev
}

// uaMultipart builds a multipart body with one file part and form fields.
func uaMultipart(t *testing.T, filename, content string, fields map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)
	part, err := w.CreateFormFile("file", filename)
	require.NoError(t, err)
	_, err = part.Write([]byte(content))
	require.NoError(t, err)
	for k, v := range fields {
		require.NoError(t, w.WriteField(k, v))
	}
	require.NoError(t, w.Close())
	return body, w.FormDataContentType()
}

func sha(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }

// AC1 + AC7 over HTTP: 201 with the new version, the old file still downloads
// with its original hash, and the chain reads back oldest first.
func TestEvidenceVersionsHTTP_Success(t *testing.T) {
	e := newEvVersionsEnv(t)
	e1 := e.createE1(t)

	status, raw := e.do(t, "POST", "/api/v1/evidence/"+e1.ID.String()+"/versions", e.tenantA, permsEvidenceRW, "review-v2.pdf", evPDFv2)
	require.Equal(t, 201, status, string(raw))
	var e2 domain.Evidence
	require.NoError(t, json.Unmarshal(raw, &e2))
	require.NotNil(t, e2.SupersedesID)
	require.Equal(t, e1.ID, *e2.SupersedesID)
	require.Equal(t, sha(evPDFv2), e2.ContentHash)
	require.Equal(t, []uuid.UUID{e.control}, e2.ControlIDs, "the control link is copied")

	status, raw = e.do(t, "GET", "/api/v1/evidence/"+e1.ID.String()+"/download", e.tenantA, permsEvidenceRW, "", "")
	require.Equal(t, 200, status)
	require.Equal(t, uaPDF, string(raw), "E1's file still downloads")
	require.Equal(t, sha(uaPDF), sha(string(raw)))

	status, raw = e.do(t, "GET", "/api/v1/evidence/"+e2.ID.String()+"/versions", e.tenantA, permsEvidenceRW, "", "")
	require.Equal(t, 200, status, string(raw))
	var chain struct {
		Items []domain.Evidence `json:"items"`
	}
	require.NoError(t, json.Unmarshal(raw, &chain))
	require.Len(t, chain.Items, 2)
	require.Equal(t, e1.ID, chain.Items[0].ID)
	require.NotNil(t, chain.Items[0].SupersededAt)
	require.Equal(t, e2.ID, chain.Items[1].ID)
	require.Nil(t, chain.Items[1].SupersededAt)
}

// AC3 over HTTP: 409 with the stable code, nothing written.
func TestEvidenceVersionsHTTP_ConflictOnSuperseded(t *testing.T) {
	e := newEvVersionsEnv(t)
	e1 := e.createE1(t)
	path := "/api/v1/evidence/" + e1.ID.String() + "/versions"
	status, _ := e.do(t, "POST", path, e.tenantA, permsEvidenceRW, "v2.pdf", evPDFv2)
	require.Equal(t, 201, status)
	files := len(e.storedFiles(t))

	status, raw := e.do(t, "POST", path, e.tenantA, permsEvidenceRW, "v3.pdf", uaPDF)
	require.Equal(t, 409, status, string(raw))
	var body map[string]any
	require.NoError(t, json.Unmarshal(raw, &body))
	require.Equal(t, domain.ReasonEvidenceSuperseded, body["code"])
	require.Equal(t, files, len(e.storedFiles(t)), "no orphan blob")
}

// AC5 over HTTP: tenant B gets 404 on both routes and changes nothing.
func TestEvidenceVersionsHTTP_NotFound_ForAnotherTenant(t *testing.T) {
	e := newEvVersionsEnv(t)
	e1 := e.createE1(t)
	path := "/api/v1/evidence/" + e1.ID.String() + "/versions"

	status, raw := e.do(t, "POST", path, e.tenantB, permsEvidenceRW, "evil.pdf", evPDFv2)
	require.Equal(t, 404, status, string(raw))
	status, _ = e.do(t, "GET", path, e.tenantB, permsEvidenceRW, "", "")
	require.Equal(t, 404, status)

	status, raw = e.do(t, "GET", "/api/v1/evidence/"+e1.ID.String(), e.tenantA, permsEvidenceRW, "", "")
	require.Equal(t, 200, status)
	var got domain.Evidence
	require.NoError(t, json.Unmarshal(raw, &got))
	require.Nil(t, got.SupersededAt, "tenant A's evidence is untouched")
}

// AC6 over HTTP: without the evidence write permission, 403 and nothing written.
func TestEvidenceVersionsHTTP_Unauthorized_WithoutWritePermission(t *testing.T) {
	e := newEvVersionsEnv(t)
	e1 := e.createE1(t)
	files := len(e.storedFiles(t))

	status, raw := e.do(t, "POST", "/api/v1/evidence/"+e1.ID.String()+"/versions", e.tenantA, "compliance:evidences:read", "v2.pdf", evPDFv2)
	require.Equal(t, 403, status, string(raw))
	require.Equal(t, files, len(e.storedFiles(t)))

	status, _ = e.do(t, "GET", "/api/v1/evidence/"+e1.ID.String()+"/versions", e.tenantA, "", "", "")
	require.Equal(t, 403, status, "reading the chain needs the read permission")
}

// AC4 over HTTP: a disallowed file type is 400 and leaves E1 current.
func TestEvidenceVersionsHTTP_RejectedFileLeavesNothing(t *testing.T) {
	e := newEvVersionsEnv(t)
	e1 := e.createE1(t)
	files := len(e.storedFiles(t))

	status, raw := e.do(t, "POST", "/api/v1/evidence/"+e1.ID.String()+"/versions", e.tenantA, permsEvidenceRW, "v2.pdf", uaHTML)
	require.Equal(t, 400, status, string(raw))
	require.Equal(t, files, len(e.storedFiles(t)))

	status, raw = e.do(t, "GET", "/api/v1/evidence/"+e1.ID.String()+"/versions", e.tenantA, permsEvidenceRW, "", "")
	require.Equal(t, 200, status)
	var chain struct {
		Items []domain.Evidence `json:"items"`
	}
	require.NoError(t, json.Unmarshal(raw, &chain))
	require.Len(t, chain.Items, 1)
	require.Nil(t, chain.Items[0].SupersededAt)
}
