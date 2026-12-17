// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

// Proof for #1628 (daily evidence integrity sweep) with the real parts: files
// uploaded through the HTTP handler, the GORM repository, LocalStorage in a
// TempDir and the real audit chain, across two tenants.

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	applicationevidence "github.com/opendefender/openrisk/internal/application/evidence"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
)

type sweepTenants []uuid.UUID

func (s sweepTenants) ListTenantIDs(context.Context) ([]uuid.UUID, error) { return s, nil }

func (e *evIntEnv) sweep(t *testing.T) applicationevidence.IntegritySweepResult {
	t.Helper()
	uc := applicationevidence.NewSweepIntegrityUseCase(
		repository.NewGormEvidenceRepository(e.db),
		sweepTenants{e.tenantA, e.tenantB},
		e.store,
		repository.NewGormAuditChainRepository(e.db),
	).WithPause(0).WithPageSize(2)
	res, err := uc.Execute(context.Background())
	require.NoError(t, err)
	return res
}

// AC1 + AC5: an altered file in tenant A gives one alert in A's trail, none in
// B's, and the file on disk is left exactly as found.
func TestEvidenceIntegritySweep_AlteredFileAlertsItsOwnTenantOnly(t *testing.T) {
	e := newEvIntEnv(t)
	evA := e.create(t, e.appFor(e.tenantA), map[string]string{"title": "access review A"})
	e.create(t, e.appFor(e.tenantA), map[string]string{"title": "untouched A"})
	e.create(t, e.appFor(e.tenantB), map[string]string{"title": "access review B"})

	path := e.blobPath(t, evA)
	tampered := []byte(uaPDF + "tampered")
	require.NoError(t, os.WriteFile(path, tampered, 0o600))

	res := e.sweep(t)
	require.Equal(t, 3, res.Checked)
	require.Equal(t, 2, res.OK)
	require.Equal(t, 1, res.Mismatched)

	alerts := e.alerts(t, e.tenantA)
	require.Len(t, alerts, 1)
	require.Equal(t, evA.ID.String(), alerts[0].EntityID)
	require.Equal(t, domain.AuditActorJob, alerts[0].ActorType)
	require.Equal(t, "mismatch", alerts[0].After["observed_state"])
	require.Equal(t, "integrity_sweep", alerts[0].After["detected_by"])
	require.Empty(t, e.alerts(t, e.tenantB), "tenant B must not see tenant A's alert")

	onDisk, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, tampered, onDisk, "the sweep must not modify the file")
	var row domain.Evidence
	require.NoError(t, e.db.First(&row, "id = ? AND tenant_id = ?", evA.ID, e.tenantA).Error)
	require.Equal(t, evA.ContentHash, row.ContentHash, "the recorded hash is never rewritten")

	// AC4: a second sweep writes a second alert, still one per sweep.
	e.sweep(t)
	require.Len(t, e.alerts(t, e.tenantA), 2)
	require.Empty(t, e.alerts(t, e.tenantB))
}

// AC2: a blob deleted from storage is reported as "missing" in its tenant.
func TestEvidenceIntegritySweep_DeletedBlobIsMissing(t *testing.T) {
	e := newEvIntEnv(t)
	evB := e.create(t, e.appFor(e.tenantB), map[string]string{"title": "policy B"})
	require.NoError(t, os.Remove(e.blobPath(t, evB)))

	res := e.sweep(t)
	require.Equal(t, 1, res.Missing)
	alerts := e.alerts(t, e.tenantB)
	require.Len(t, alerts, 1)
	require.Equal(t, evB.ID.String(), alerts[0].EntityID)
	require.Equal(t, "missing", alerts[0].After["observed_state"])
	require.Empty(t, e.alerts(t, e.tenantA))
}

// AC3: unchanged and legacy unhashed files raise nothing; legacy ones are counted.
func TestEvidenceIntegritySweep_CleanAndLegacyFilesRaiseNothing(t *testing.T) {
	e := newEvIntEnv(t)
	e.create(t, e.appFor(e.tenantA), map[string]string{"title": "clean"})
	e.seedEvidenceFile(t, e.tenantA, "legacy.pdf")
	e.seedEvidenceFile(t, e.tenantB, "legacy-b.pdf")

	res := e.sweep(t)
	require.Equal(t, 1, res.OK)
	require.Equal(t, 2, res.Unhashed)
	require.Empty(t, e.alerts(t, e.tenantA))
	require.Empty(t, e.alerts(t, e.tenantB))
}
