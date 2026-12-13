// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

// Proof for #1627 (D-148) at the HTTP boundary: real handler, real repository.
// Evidence an in-progress audit relies on answers 409 evidence_sealed to a
// delete or an edit, reads back as sealed, and frees once the audit is
// cancelled.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
)

func TestEvidenceSeal_HTTP(t *testing.T) {
	e := newEvIntEnv(t)
	app := e.appFor(e.tenantA)
	ev := e.create(t, app, map[string]string{"title": "access review"})

	fw, ctl, audit := uuid.New(), uuid.New(), uuid.New()
	require.NoError(t, e.db.Exec(`INSERT INTO compliance_frameworks (id, tenant_id, name) VALUES (?, ?, 'ISO/IEC 27001')`, fw, e.tenantA).Error)
	require.NoError(t, e.db.Exec(`INSERT INTO compliance_controls (id, tenant_id, framework_id, reference_code, name) VALUES (?, ?, ?, 'A.5.33', 'Records')`, ctl, e.tenantA, fw).Error)
	require.NoError(t, repository.NewGormEvidenceRepository(e.db).Link(context.Background(),
		&domain.EvidenceControlLink{TenantID: e.tenantA, EvidenceID: ev.ID, ControlID: ctl}))
	require.NoError(t, e.db.Exec(`INSERT INTO compliance_audits (id, tenant_id, framework_id, status) VALUES (?, ?, ?, 'in_progress')`, audit, e.tenantA, fw).Error)

	path := "/api/v1/evidence/" + ev.ID.String()
	requireSealed := func(status int, raw []byte) {
		t.Helper()
		require.Equal(t, http.StatusConflict, status, string(raw))
		var body map[string]string
		require.NoError(t, json.Unmarshal(raw, &body))
		require.Equal(t, domain.ReasonEvidenceSealed, body["code"])
		require.Contains(t, body["error"], "new version")
	}

	// The read exposes the seal and the audit behind it.
	status, raw := e.get(t, app, http.MethodGet, path)
	require.Equal(t, http.StatusOK, status, string(raw))
	var got domain.Evidence
	require.NoError(t, json.Unmarshal(raw, &got))
	require.True(t, got.Sealed)
	require.NotNil(t, got.SealedByAuditID)
	require.Equal(t, audit, *got.SealedByAuditID)

	// Criterion 1: the delete is refused; the row and the file stay.
	status, raw = e.get(t, app, http.MethodDelete, path)
	requireSealed(status, raw)
	status, _ = e.get(t, app, http.MethodGet, path)
	require.Equal(t, http.StatusOK, status)
	require.Len(t, e.storedFiles(t), 1)

	// Criterion 2: an edit of the description is refused.
	req := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(`{"description":"rewritten"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, -1)
	require.NoError(t, err)
	raw, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	requireSealed(resp.StatusCode, raw)

	// Another tenant gets not found, never the conflict.
	status, _ = e.get(t, e.appFor(e.tenantB), http.MethodDelete, path)
	require.Equal(t, http.StatusNotFound, status)

	// Criterion 3: once the audit is cancelled the evidence is free again.
	require.NoError(t, e.db.Exec(`UPDATE compliance_audits SET status = 'cancelled' WHERE id = ? AND tenant_id = ?`, audit, e.tenantA).Error)
	status, raw = e.get(t, app, http.MethodDelete, path)
	require.Less(t, status, 300, string(raw))
}
