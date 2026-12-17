// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// evSealingAudit stands in for compliance_audits, which AutoMigrate cannot build
// under sqlite (gen_random_uuid() default). Only the columns ListSeals reads.
// The Postgres twin is TestPurge_SealedEvidence_Postgres in orgdeletion.
type evSealingAudit struct {
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey"`
	TenantID    uuid.UUID  `gorm:"type:uuid;not null"`
	FrameworkID *uuid.UUID `gorm:"type:uuid"`
	Status      string
	CompletedAt *time.Time
	CreatedAt   time.Time
	DeletedAt   gorm.DeletedAt
}

func (evSealingAudit) TableName() string { return "compliance_audits" }

type sealFixture struct {
	repo          *GormEvidenceRepository
	db            *gorm.DB
	tenant, other uuid.UUID
	fwF, fwG      uuid.UUID
	ctlF, ctlG    uuid.UUID
	ev            uuid.UUID
	linkedAt      time.Time
}

// newSealFixture files one artifact of tenant linked to a control of framework
// F and a control of framework G (criterion 5's shape).
func newSealFixture(t *testing.T) *sealFixture {
	t.Helper()
	repo, db := setupEvidenceRepo(t)
	require.NoError(t, db.AutoMigrate(&evSealingAudit{}))
	f := &sealFixture{repo: repo, db: db, tenant: uuid.New(), other: uuid.New(), fwF: uuid.New(), fwG: uuid.New()}
	f.ctlF = seedEvControl(t, db, f.tenant, f.fwF, "F.1")
	f.ctlG = seedEvControl(t, db, f.tenant, f.fwG, "G.1")
	ctx := context.Background()
	ev := &domain.Evidence{TenantID: f.tenant, Title: "access review", CollectedAt: time.Now(), Review: domain.EvidenceReviewAccepted}
	require.NoError(t, repo.Create(ctx, ev))
	f.ev = ev.ID
	f.linkedAt = time.Now().UTC().Add(-time.Hour)
	for _, c := range []uuid.UUID{f.ctlF, f.ctlG} {
		require.NoError(t, repo.Link(ctx, &domain.EvidenceControlLink{TenantID: f.tenant, EvidenceID: f.ev, ControlID: c, CreatedAt: f.linkedAt}))
	}
	return f
}

func (f *sealFixture) audit(t *testing.T, tenant uuid.UUID, fw *uuid.UUID, status domain.AuditStatus, completedAt *time.Time) uuid.UUID {
	t.Helper()
	a := evSealingAudit{ID: uuid.New(), TenantID: tenant, FrameworkID: fw, Status: string(status), CompletedAt: completedAt}
	require.NoError(t, f.db.Create(&a).Error)
	return a.ID
}

func (f *sealFixture) seals(t *testing.T) []domain.EvidenceSeal {
	t.Helper()
	out, err := f.repo.ListSeals(context.Background(), f.tenant, []uuid.UUID{f.ev})
	require.NoError(t, err)
	return out
}

// Criteria 1 and 5: an in-progress audit of F seals the F link, not the G link.
func TestListSeals_InProgressSealsTheAuditedFrameworkOnly(t *testing.T) {
	f := newSealFixture(t)
	audit := f.audit(t, f.tenant, &f.fwF, domain.AuditStatusInProgress, nil)

	assert.Equal(t, []domain.EvidenceSeal{{EvidenceID: f.ev, ControlID: f.ctlF, AuditID: audit}}, f.seals(t))
}

// Criterion 3: planned and cancelled audits seal nothing.
func TestListSeals_PlannedAndCancelledDoNotSeal(t *testing.T) {
	f := newSealFixture(t)
	f.audit(t, f.tenant, &f.fwF, domain.AuditStatusPlanned, nil)
	f.audit(t, f.tenant, &f.fwF, domain.AuditStatusCancelled, nil)

	assert.Empty(t, f.seals(t))
}

// Criterion 4: a completed audit seals the links it saw, and a later audit of
// the same framework, planned or cancelled, does not lift it.
func TestListSeals_CompletedSealsForGood(t *testing.T) {
	f := newSealFixture(t)
	closed := f.linkedAt.Add(30 * time.Minute)
	audit := f.audit(t, f.tenant, &f.fwF, domain.AuditStatusCompleted, &closed)
	f.audit(t, f.tenant, &f.fwF, domain.AuditStatusPlanned, nil)
	f.audit(t, f.tenant, &f.fwF, domain.AuditStatusCancelled, nil)

	assert.Equal(t, []domain.EvidenceSeal{{EvidenceID: f.ev, ControlID: f.ctlF, AuditID: audit}}, f.seals(t))
}

// D-148 bound: a link made after the audit closed was never part of it.
func TestListSeals_CompletedDoesNotSealLaterLinks(t *testing.T) {
	f := newSealFixture(t)
	closed := f.linkedAt.Add(-24 * time.Hour)
	f.audit(t, f.tenant, &f.fwF, domain.AuditStatusCompleted, &closed)

	assert.Empty(t, f.seals(t))
}

// A completed audit from before the completed_at stamp seals, as the safe side.
func TestListSeals_CompletedWithoutStampSeals(t *testing.T) {
	f := newSealFixture(t)
	audit := f.audit(t, f.tenant, &f.fwF, domain.AuditStatusCompleted, nil)

	assert.Equal(t, []domain.EvidenceSeal{{EvidenceID: f.ev, ControlID: f.ctlF, AuditID: audit}}, f.seals(t))
}

// A program-wide audit (no framework) covers every linked control.
func TestListSeals_ProgramWideAuditSealsEveryLink(t *testing.T) {
	f := newSealFixture(t)
	f.audit(t, f.tenant, nil, domain.AuditStatusInProgress, nil)

	got := f.seals(t)
	require.Len(t, got, 2)
	assert.ElementsMatch(t, []uuid.UUID{f.ctlF, f.ctlG}, []uuid.UUID{got[0].ControlID, got[1].ControlID})
}

// Criterion 6: another tenant's audit of the same framework seals nothing here,
// and another tenant cannot read this tenant's seals either.
func TestListSeals_TenantIsolation(t *testing.T) {
	f := newSealFixture(t)
	f.audit(t, f.other, &f.fwF, domain.AuditStatusInProgress, nil)
	f.audit(t, f.other, nil, domain.AuditStatusInProgress, nil)
	assert.Empty(t, f.seals(t), "tenant B's audit must not seal tenant A's evidence")

	f.audit(t, f.tenant, &f.fwF, domain.AuditStatusInProgress, nil)
	out, err := f.repo.ListSeals(context.Background(), f.other, []uuid.UUID{f.ev})
	require.NoError(t, err)
	assert.Empty(t, out, "tenant B must not read tenant A's seals")
}

// A soft-deleted audit or control seals nothing.
func TestListSeals_DeletedAuditOrControlDoesNotSeal(t *testing.T) {
	f := newSealFixture(t)
	audit := f.audit(t, f.tenant, &f.fwF, domain.AuditStatusInProgress, nil)
	require.NoError(t, f.db.Delete(&evSealingAudit{}, "id = ?", audit).Error)
	assert.Empty(t, f.seals(t))

	f.audit(t, f.tenant, &f.fwF, domain.AuditStatusInProgress, nil)
	require.NoError(t, f.db.Delete(&evJoinedControl{}, "id = ?", f.ctlF).Error)
	assert.Empty(t, f.seals(t))
}

func TestListSeals_EmptyInput(t *testing.T) {
	f := newSealFixture(t)
	out, err := f.repo.ListSeals(context.Background(), f.tenant, nil)
	require.NoError(t, err)
	assert.Empty(t, out)
	out, err = f.repo.ListSeals(context.Background(), uuid.Nil, []uuid.UUID{f.ev})
	require.NoError(t, err)
	assert.Empty(t, out)
}
