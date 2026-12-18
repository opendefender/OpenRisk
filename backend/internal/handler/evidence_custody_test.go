// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

// #1450 — chain of custody of evidence. Every ingest, re-collection, download
// and integrity alert of an artefact is an append-only row, chained into the
// tenant's audit trail in the same transaction, and re-verified when read.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	applicationevidence "github.com/opendefender/openrisk/internal/application/evidence"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
	"github.com/opendefender/openrisk/internal/middleware"
)

type evCustodyEnv struct {
	*uaEvidenceEnv
	chain   *repository.GormAuditChainRepository
	custody *repository.GormEvidenceCustodyRepository
	app     *fiber.App
	user    uuid.UUID
}

// custodyResponse mirrors applicationevidence.CustodyResult on the wire.
type custodyResponse struct {
	EvidenceID uuid.UUID                     `json:"evidence_id"`
	Items      []domain.EvidenceCustodyEvent `json:"items"`
	Verified   bool                          `json:"verified"`
	Truncated  bool                          `json:"truncated"`
}

func newEvCustodyEnv(t *testing.T) *evCustodyEnv {
	t.Helper()
	return newEvCustodyEnvWith(t, nil)
}

// newEvCustodyEnvWith builds the evidence routes with the custody log wired as
// in cmd/server. appender, when set, replaces the custody writer on the
// download path (to make it fail).
func newEvCustodyEnvWith(t *testing.T, appender domain.EvidenceCustodyRepository) *evCustodyEnv {
	t.Helper()
	e := newUAEvidenceEnv(t)
	require.NoError(t, e.db.AutoMigrate(&domain.AuditEvent{}, &domain.EvidenceCustodyEvent{}))
	chain := repository.NewGormAuditChainRepository(e.db)
	custody := repository.NewGormEvidenceCustodyRepository(e.db, chain)
	repo := repository.NewGormEvidenceRepository(e.db).WithCustody(custody)
	var log domain.EvidenceCustodyRepository = custody
	if appender != nil {
		log = appender
	}
	svc := applicationevidence.NewService(repo, repository.NewGormComplianceRepository(e.db), e.store).
		WithIntegrityAudit(chain).WithCustody(log)
	h := NewEvidenceHandler(svc)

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
	api.Get("/evidence/:evidenceId/download", read, h.Download)
	api.Post("/evidence/:evidenceId/versions", create, h.ReplaceFile)
	api.Get("/evidence/:evidenceId/custody", read, h.Custody)
	return &evCustodyEnv{uaEvidenceEnv: e, chain: chain, custody: custody, app: app, user: uuid.New()}
}

func (e *evCustodyEnv) do(t *testing.T, method, path string, tenant uuid.UUID, perms, filename, content string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if filename != "" {
		body, ctype := uaMultipart(t, filename, content, map[string]string{"title": "access review", "control_ids": e.control.String()})
		req = httptest.NewRequest(method, path, body)
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("X-Test-Tenant", tenant.String())
	req.Header.Set("X-Test-User", e.user.String())
	req.Header.Set("X-Test-Perms", perms)
	resp, err := e.app.Test(req, -1)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func (e *evCustodyEnv) createEvidence(t *testing.T) domain.Evidence {
	t.Helper()
	status, raw := e.do(t, "POST", "/api/v1/evidence", e.tenantA, permsEvidenceRW, "review.pdf", uaPDF)
	require.Equal(t, 201, status, string(raw))
	var ev domain.Evidence
	require.NoError(t, json.Unmarshal(raw, &ev))
	return ev
}

func (e *evCustodyEnv) readCustody(t *testing.T, tenant, id uuid.UUID) custodyResponse {
	t.Helper()
	status, raw := e.do(t, "GET", "/api/v1/evidence/"+id.String()+"/custody", tenant, permsEvidenceRW, "", "")
	require.Equal(t, 200, status, string(raw))
	var res custodyResponse
	require.NoError(t, json.Unmarshal(raw, &res))
	return res
}

func eventTypes(items []domain.EvidenceCustodyEvent) []domain.CustodyEventType {
	out := make([]domain.CustodyEventType, 0, len(items))
	for _, it := range items {
		out = append(out, it.EventType)
	}
	return out
}

func (e *evCustodyEnv) verifyChain(t *testing.T, tenant uuid.UUID) domain.AuditChainReport {
	t.Helper()
	var events []domain.AuditEvent
	require.NoError(t, e.db.Where("tenant_id = ?", tenant).Order("sequence ASC").Find(&events).Error)
	return domain.VerifyAuditChain(tenant, events, nil)
}

// AC1 + AC2: ingest, download and re-collection each leave a custody event,
// attributed and hashed, chained into the audit trail, and read back intact.
func TestEvidenceCustody_Success(t *testing.T) {
	e := newEvCustodyEnv(t)
	ev := e.createEvidence(t)

	status, raw := e.do(t, "GET", "/api/v1/evidence/"+ev.ID.String()+"/download", e.tenantA, permsEvidenceRW, "", "")
	require.Equal(t, 200, status, string(raw))
	require.Equal(t, uaPDF, string(raw))

	status, raw = e.do(t, "POST", "/api/v1/evidence/"+ev.ID.String()+"/versions", e.tenantA, permsEvidenceRW, "review-v2.pdf", evPDFv2)
	require.Equal(t, 201, status, string(raw))
	var v2 domain.Evidence
	require.NoError(t, json.Unmarshal(raw, &v2))

	got := e.readCustody(t, e.tenantA, ev.ID)
	require.True(t, got.Verified)
	require.False(t, got.Truncated)
	require.Equal(t, []domain.CustodyEventType{domain.CustodyIngested, domain.CustodyAccessed}, eventTypes(got.Items))
	for _, it := range got.Items {
		require.Equal(t, domain.CustodyIntact, it.Integrity)
		require.Equal(t, ev.ContentHash, it.ContentHash)
		require.Equal(t, "sha256", it.HashAlgorithm)
		require.Equal(t, domain.AuditActorUser, it.ActorType)
		require.NotNil(t, it.ActorID)
		require.Equal(t, e.user, *it.ActorID)
		require.Len(t, it.RecordHash, 64)
	}

	next := e.readCustody(t, e.tenantA, v2.ID)
	require.True(t, next.Verified)
	require.Equal(t, []domain.CustodyEventType{domain.CustodyReCollected}, eventTypes(next.Items))
	require.Equal(t, v2.ContentHash, next.Items[0].ContentHash)
	require.Contains(t, next.Items[0].Note, ev.ID.String())

	// Each custody row has exactly one chained audit entry carrying its hash.
	var entries []domain.AuditEvent
	require.NoError(t, e.db.Where("tenant_id = ? AND action = ?", e.tenantA, domain.AuditActionEvidenceCustody).
		Order("sequence ASC").Find(&entries).Error)
	require.Len(t, entries, 3)
	byID := map[uuid.UUID]domain.AuditEvent{}
	for _, a := range entries {
		byID[a.ID] = a
	}
	for _, it := range append(got.Items, next.Items...) {
		a, ok := byID[it.AuditEventID]
		require.True(t, ok, "custody row %s has no audit entry", it.ID)
		require.Equal(t, it.RecordHash, a.After["record_hash"])
		require.Equal(t, it.ID.String(), a.After["custody_event_id"])
		require.Equal(t, it.EvidenceID.String(), a.EntityID)
	}

	rep := e.verifyChain(t, e.tenantA)
	require.True(t, rep.Valid, "%+v", rep.Breaks)
}

// AC1: a tampered file is refused on download and the alert joins the custody,
// with the hash that was observed.
func TestEvidenceCustody_IntegrityAlertJoinsCustody(t *testing.T) {
	e := newEvCustodyEnv(t)
	ev := e.createEvidence(t)
	evi := &evIntEnv{uaEvidenceEnv: e.uaEvidenceEnv}
	require.NoError(t, os.WriteFile(evi.blobPath(t, ev), []byte("%PDF-1.7\ntampered\n"), 0o600))

	status, raw := e.do(t, "GET", "/api/v1/evidence/"+ev.ID.String()+"/download", e.tenantA, permsEvidenceRW, "", "")
	require.NotEqual(t, 200, status)
	require.NotContains(t, string(raw), "tampered")

	got := e.readCustody(t, e.tenantA, ev.ID)
	require.True(t, got.Verified)
	require.Equal(t, []domain.CustodyEventType{domain.CustodyIngested, domain.CustodyIntegrityAlert}, eventTypes(got.Items))
	alert := got.Items[1]
	require.Equal(t, domain.ContentHashOf([]byte("%PDF-1.7\ntampered\n")), alert.ContentHash)
	require.Contains(t, alert.Note, "mismatch")
	require.Equal(t, e.user, *alert.ActorID)
}

// AC4: another tenant's artefact, an unknown id and a soft-deleted one are not
// found; another tenant reads nothing of the custody.
func TestEvidenceCustody_NotFound(t *testing.T) {
	e := newEvCustodyEnv(t)
	ev := e.createEvidence(t)

	status, raw := e.do(t, "GET", "/api/v1/evidence/"+ev.ID.String()+"/custody", e.tenantB, permsEvidenceRW, "", "")
	require.Equal(t, http.StatusNotFound, status, string(raw))
	require.NotContains(t, string(raw), ev.ContentHash)

	status, _ = e.do(t, "GET", "/api/v1/evidence/"+uuid.NewString()+"/custody", e.tenantA, permsEvidenceRW, "", "")
	require.Equal(t, http.StatusNotFound, status)

	// The repository itself never crosses tenants.
	rows, err := e.custody.List(context.Background(), e.tenantB, ev.ID, 0)
	require.NoError(t, err)
	require.Empty(t, rows)
	_, err = e.custody.List(context.Background(), uuid.Nil, ev.ID, 0)
	require.ErrorIs(t, err, domain.ErrForbidden)
}

// AC4: without the read permission the route refuses; without a tenant the use
// case refuses.
func TestEvidenceCustody_Unauthorized(t *testing.T) {
	e := newEvCustodyEnv(t)
	ev := e.createEvidence(t)

	status, _ := e.do(t, "GET", "/api/v1/evidence/"+ev.ID.String()+"/custody", e.tenantA, "compliance:evidences:create", "", "")
	require.Equal(t, http.StatusForbidden, status)

	status, _ = e.do(t, "GET", "/api/v1/evidence/"+ev.ID.String()+"/custody", uuid.Nil, permsEvidenceRW, "", "")
	require.Equal(t, http.StatusUnauthorized, status)

	status, _ = e.do(t, "GET", "/api/v1/evidence/not-a-uuid/custody", e.tenantA, permsEvidenceRW, "", "")
	require.Equal(t, http.StatusBadRequest, status)
}

// AC3: the custody log has no way to change or remove a row. On Postgres the
// database refuses it too (migration 0093 and the boot mirror).
func TestEvidenceCustody_ChainOfCustodyAppendOnly(t *testing.T) {
	typ := reflect.TypeOf(&repository.GormEvidenceCustodyRepository{})
	var methods []string
	for i := 0; i < typ.NumMethod(); i++ {
		methods = append(methods, typ.Method(i).Name)
	}
	sort.Strings(methods)
	require.Equal(t, []string{"Append", "AppendTx", "List"}, methods,
		"the custody log is append-only: no update or delete method may be added")

	port := reflect.TypeOf((*domain.EvidenceCustodyRepository)(nil)).Elem()
	for i := 0; i < port.NumMethod(); i++ {
		name := port.Method(i).Name
		require.Contains(t, []string{"Append", "List"}, name)
	}
	// The Postgres trigger is exercised in cmd/server/migration_0093_integration_test.go.
}

// AC3: an edit to a custody row, or to its audit entry, is reported at that
// event; an edit to the audit entry also breaks the audit chain at its sequence.
func TestEvidenceCustody_AlterationIsReportedAtTheEvent(t *testing.T) {
	e := newEvCustodyEnv(t)
	ev := e.createEvidence(t)
	status, _ := e.do(t, "GET", "/api/v1/evidence/"+ev.ID.String()+"/download", e.tenantA, permsEvidenceRW, "", "")
	require.Equal(t, 200, status)
	status, _ = e.do(t, "GET", "/api/v1/evidence/"+ev.ID.String()+"/download", e.tenantA, permsEvidenceRW, "", "")
	require.Equal(t, 200, status)

	before := e.readCustody(t, e.tenantA, ev.ID)
	require.Len(t, before.Items, 3)
	require.True(t, before.Verified)

	// Rewrite who downloaded, the second event (sqlite has no trigger; Postgres refuses this).
	other := uuid.New()
	require.NoError(t, e.db.Model(&domain.EvidenceCustodyEvent{}).
		Where("id = ? AND tenant_id = ?", before.Items[1].ID, e.tenantA).
		UpdateColumn("actor_id", other).Error)

	after := e.readCustody(t, e.tenantA, ev.ID)
	require.False(t, after.Verified)
	require.Equal(t, domain.CustodyIntact, after.Items[0].Integrity)
	require.Equal(t, domain.CustodyAltered, after.Items[1].Integrity)
	require.Equal(t, domain.CustodyIntact, after.Items[2].Integrity)

	// Rewrite the audit entry of the third event to match a forged row: the
	// chain breaks at that entry's sequence.
	var a domain.AuditEvent
	require.NoError(t, e.db.First(&a, "id = ? AND tenant_id = ?", before.Items[2].AuditEventID, e.tenantA).Error)
	after3 := domain.JSONMap{}
	for k, v := range a.After {
		after3[k] = v
	}
	after3["record_hash"] = strings.Repeat("0", 64)
	require.NoError(t, e.db.Model(&domain.AuditEvent{}).Where("id = ? AND tenant_id = ?", a.ID, e.tenantA).
		UpdateColumn("after", after3).Error)

	final := e.readCustody(t, e.tenantA, ev.ID)
	require.Equal(t, domain.CustodyAltered, final.Items[2].Integrity)
	rep := e.verifyChain(t, e.tenantA)
	require.False(t, rep.Valid)
	var seqs []int64
	for _, b := range rep.Breaks {
		seqs = append(seqs, b.Sequence)
	}
	require.Contains(t, seqs, a.Sequence)

	// A custody row whose audit entry is gone is reported as such.
	require.NoError(t, e.db.Where("id = ? AND tenant_id = ?", before.Items[0].AuditEventID, e.tenantA).
		Delete(&domain.AuditEvent{}).Error)
	gone := e.readCustody(t, e.tenantA, ev.ID)
	require.Equal(t, domain.CustodyAuditEntryMissing, gone.Items[0].Integrity)
}

// failingCustody refuses every append.
type failingCustody struct {
	domain.EvidenceCustodyRepository
}

func (failingCustody) Append(context.Context, *domain.EvidenceCustodyEvent) error {
	return errors.New("custody store down")
}

// Fail closed: a download that cannot be recorded serves no byte.
func TestEvidenceCustody_DownloadFailsClosed(t *testing.T) {
	e := newEvCustodyEnvWith(t, failingCustody{})
	ev := e.createEvidence(t)

	status, raw := e.do(t, "GET", "/api/v1/evidence/"+ev.ID.String()+"/download", e.tenantA, permsEvidenceRW, "", "")
	require.Equal(t, http.StatusInternalServerError, status)
	require.NotContains(t, string(raw), "%PDF")

	rows, err := e.custody.List(context.Background(), e.tenantA, ev.ID, 0)
	require.NoError(t, err)
	require.Equal(t, []domain.CustodyEventType{domain.CustodyIngested}, eventTypes(rows))
}

// failingAuditTx refuses the chained audit entry, so the ingest must roll back.
type failingAuditTx struct{}

func (failingAuditTx) AppendTx(context.Context, *gorm.DB, *domain.AuditEvent) error {
	return errors.New("audit chain down")
}

// AC1: an artefact is never stored without its ingest event.
func TestEvidenceCustody_IngestRollsBackWithoutCustody(t *testing.T) {
	e := newUAEvidenceEnv(t)
	require.NoError(t, e.db.AutoMigrate(&domain.AuditEvent{}, &domain.EvidenceCustodyEvent{}))
	custody := repository.NewGormEvidenceCustodyRepository(e.db, failingAuditTx{})
	repo := repository.NewGormEvidenceRepository(e.db).WithCustody(custody)

	ev := &domain.Evidence{TenantID: e.tenantA, Title: "statement", Type: domain.EvidenceTypeAttestation, Description: "d"}
	require.Error(t, repo.Create(context.Background(), ev))

	var n int64
	require.NoError(t, e.db.Model(&domain.Evidence{}).Where("tenant_id = ?", e.tenantA).Count(&n).Error)
	require.Zero(t, n, "the artefact must roll back with its custody event")
	require.NoError(t, e.db.Model(&domain.EvidenceCustodyEvent{}).Where("tenant_id = ?", e.tenantA).Count(&n).Error)
	require.Zero(t, n)
}
