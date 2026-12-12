// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package orgdeletion

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
)

// TestPurge_SealedEvidence_Postgres pins #1627 criterion 7: the seal (D-142) is
// an application rule of the evidence library, and the organisation purge
// (D-141) is not subject to it. Evidence an in-progress audit relies on is
// erased with the rest of the organisation.
//
// It also runs the seal query on the real schema, which the repository's sqlite
// tests only approximate.
func TestPurge_SealedEvidence_Postgres(t *testing.T) {
	db := migratedDB(t).Begin()
	require.NoError(t, db.Error)
	t.Cleanup(func() { db.Rollback() })
	ctx := context.Background()

	org, other := uuid.New(), uuid.New()
	for _, o := range []uuid.UUID{org, other} {
		require.NoError(t, insertRow(db, columnsOf(t, db, "organizations"), "organizations",
			map[string]string{"id": q(o), "is_active": "true"}, ""))
	}
	fw, ctl, ev := uuid.New(), uuid.New(), uuid.New()
	require.NoError(t, insertRow(db, columnsOf(t, db, "compliance_frameworks"), "compliance_frameworks",
		map[string]string{"id": q(fw), "tenant_id": q(org)}, ""))
	require.NoError(t, insertRow(db, columnsOf(t, db, "compliance_controls"), "compliance_controls",
		map[string]string{"id": q(ctl), "tenant_id": q(org), "framework_id": q(fw), "deleted_at": "NULL"}, ""))
	require.NoError(t, insertRow(db, columnsOf(t, db, "evidences"), "evidences",
		map[string]string{"id": q(ev), "tenant_id": q(org), "file_ref": "'" + org.String() + "/sealed.pdf'", "deleted_at": "NULL"}, ""))
	require.NoError(t, insertRow(db, columnsOf(t, db, "evidence_control_links"), "evidence_control_links",
		map[string]string{"tenant_id": q(org), "evidence_id": q(ev), "control_id": q(ctl), "created_at": "now() - interval '1 day'"}, ""))
	audit := uuid.New()
	audits := columnsOf(t, db, "compliance_audits")
	require.NoError(t, insertRow(db, audits, "compliance_audits",
		map[string]string{"id": q(audit), "tenant_id": q(org), "framework_id": q(fw), "status": "'in_progress'", "deleted_at": "NULL"}, ""))
	// Criterion 6 on the real schema: the other tenant's audits of the same
	// framework id seal nothing of org's.
	require.NoError(t, insertRow(db, audits, "compliance_audits",
		map[string]string{"tenant_id": q(other), "framework_id": q(fw), "status": "'in_progress'", "deleted_at": "NULL"}, ""))
	require.NoError(t, insertRow(db, audits, "compliance_audits",
		map[string]string{"tenant_id": q(other), "framework_id": "NULL", "status": "'completed'", "deleted_at": "NULL"}, ""))

	evidence := repository.NewGormEvidenceRepository(db)
	seals, err := evidence.ListSeals(ctx, org, []uuid.UUID{ev})
	require.NoError(t, err)
	require.Equal(t, []domain.EvidenceSeal{{EvidenceID: ev, ControlID: ctl, AuditID: audit}}, seals,
		"fixture: the evidence must be sealed for the test to mean anything")
	seals, err = evidence.ListSeals(ctx, other, []uuid.UUID{ev})
	require.NoError(t, err)
	assert.Empty(t, seals, "another tenant reads no seal of org's evidence")

	req := domain.OrgDeletionRequest{ID: uuid.New(), OrganizationID: org, RequestedBy: uuid.New(), Status: domain.DeletionPending,
		Reason: "closing down", ConfirmedName: "Acme", ExportPath: "x", ScheduledPurgeAt: time.Now().Add(-time.Hour)}
	require.NoError(t, db.Create(&req).Error)

	files := &recordingFiles{}
	p := NewTablePurger(db, files, t.TempDir())
	_, err = p.PurgeTenant(ctx, req, time.Now())
	require.ErrorIs(t, err, domain.ErrOrgPurgeDeferred, "the first sweep only locks the organisation out")
	require.NoError(t, db.Where("id = ? AND organization_id = ?", req.ID, org).First(&req).Error)
	require.NotNil(t, req.LockedAt)

	report, err := p.PurgeTenant(ctx, req, req.LockedAt.Add(LockoutSettle+time.Minute))
	require.NoError(t, err, "the purge completes over sealed evidence")
	require.NotNil(t, report)

	var n int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM evidences WHERE tenant_id = ?`, org).Scan(&n).Error)
	assert.Zero(t, n, "sealed evidence is erased with the organisation")
	require.NoError(t, db.Raw(`SELECT count(*) FROM evidence_control_links WHERE tenant_id = ?`, org).Scan(&n).Error)
	assert.Zero(t, n)
	assert.Contains(t, files.deleted, org.String()+"/sealed.pdf", "the sealed file is deleted too")
	require.NoError(t, db.Raw(`SELECT count(*) FROM compliance_audits WHERE tenant_id = ?`, other).Scan(&n).Error)
	assert.Equal(t, int64(2), n, "the other organisation's audits are untouched")
}

func q(id uuid.UUID) string { return "'" + id.String() + "'::uuid" }
