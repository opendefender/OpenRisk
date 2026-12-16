// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/domain/canonical"
	"github.com/opendefender/openrisk/internal/infrastructure/controlchain"
)

// coverageFixture is one evidence on its own control: each SQL site answers
// per control, so one fixture per control lets every site be compared to
// domain.Evidence.Covers row by row.
type coverageFixture struct {
	name         string
	review       domain.EvidenceReview
	validUntil   *time.Time
	supersededAt *time.Time
}

// TestEvidenceCoverage_PredicatesAgree pins every copy of the coverage
// predicate to domain.Evidence.Covers (#1626, #1456): the evidence library's
// coveringPredicate, the two in GormComplianceRepository, the posture credit,
// and the control chain's hasLiveEvidence (reached through UpdateControl). A
// superseded version must not cover anywhere, a version replaced only after
// the instant still covers at that instant, and the boundary is strict.
func TestEvidenceCoverage_PredicatesAgree(t *testing.T) {
	compliance, evRepo := setupComplianceRepoWithEvidence(t)
	db := compliance.db
	require.NoError(t, db.Exec(`
		CREATE TABLE risk_control_mappings (
			id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, risk_id TEXT NOT NULL,
			framework_id TEXT NOT NULL, control_id TEXT, note TEXT, created_by TEXT,
			source TEXT DEFAULT 'manual',
			created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
		);
	`).Error)
	posture := NewGormPostureRepository(db)
	chain := controlchain.NewControlRepository(db, nil)
	ctx := context.Background()
	tenant, other, fw := uuid.New(), uuid.New(), uuid.New()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { t := now.Add(d); return &t }

	fixtures := []coverageFixture{
		{name: "current, no expiry", review: domain.EvidenceReviewAccepted},
		{name: "current, expiring later", review: domain.EvidenceReviewAccepted, validUntil: at(48 * time.Hour)},
		{name: "superseded an hour ago", review: domain.EvidenceReviewAccepted, supersededAt: at(-time.Hour)},
		{name: "superseded exactly now", review: domain.EvidenceReviewAccepted, supersededAt: at(0)},
		{name: "superseded only after the instant", review: domain.EvidenceReviewAccepted, supersededAt: at(time.Hour)},
		{name: "superseded and expired", review: domain.EvidenceReviewAccepted, validUntil: at(-time.Hour), supersededAt: at(-2 * time.Hour)},
		{name: "expired", review: domain.EvidenceReviewAccepted, validUntil: at(-time.Hour)},
		{name: "rejected", review: domain.EvidenceReviewRejected},
		{name: "pending", review: domain.EvidenceReviewPending},
	}

	type row struct {
		f       coverageFixture
		control uuid.UUID
		risk    uuid.UUID
		want    bool
	}
	rows := make([]row, 0, len(fixtures))
	wantCovering := 0
	for i, f := range fixtures {
		ctrl := &domain.ComplianceControl{
			ID: uuid.New(), TenantID: tenant, FrameworkID: fw,
			ReferenceCode: fmt.Sprintf("P.%d", i), Name: f.name, Status: domain.ControlStatusImplemented,
		}
		require.NoError(t, compliance.CreateControl(ctx, ctrl))
		ev := &domain.Evidence{
			TenantID: tenant, Title: f.name, Description: "statement", CollectedAt: now.Add(-72 * time.Hour),
			Review: f.review, ValidUntil: f.validUntil,
		}
		require.NoError(t, evRepo.Create(ctx, ev))
		require.NoError(t, evRepo.Link(ctx, &domain.EvidenceControlLink{TenantID: tenant, EvidenceID: ev.ID, ControlID: ctrl.ID}))
		if f.supersededAt != nil {
			require.NoError(t, db.Model(&domain.Evidence{}).Where("id = ? AND tenant_id = ?", ev.ID, tenant).
				UpdateColumn("superseded_at", *f.supersededAt).Error)
			ev.SupersededAt = f.supersededAt
		}
		risk := uuid.New()
		require.NoError(t, db.Exec(
			`INSERT INTO risk_control_mappings (id, tenant_id, risk_id, framework_id, control_id) VALUES (?, ?, ?, ?, ?)`,
			uuid.New(), tenant, risk, fw, ctrl.ID).Error)
		want := ev.Covers(now)
		if want {
			wantCovering++
		}
		rows = append(rows, row{f: f, control: ctrl.ID, risk: risk, want: want})
	}
	require.Equal(t, 3, wantCovering, "the fixtures give three covering artifacts")

	// A foreign tenant's superseded-but-current-looking row must not leak in.
	foreign := &domain.Evidence{TenantID: other, Title: "foreign", Description: "x", CollectedAt: now, Review: domain.EvidenceReviewAccepted}
	require.NoError(t, evRepo.Create(ctx, foreign))

	libCounts, err := evRepo.CountCoveringByFramework(ctx, tenant, fw, now)
	require.NoError(t, err)
	fwCounts, err := compliance.CountEvidencesByFramework(ctx, tenant, fw, now)
	require.NoError(t, err)
	riskIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		riskIDs = append(riskIDs, r.risk)
	}
	credits, err := posture.ControlCreditsByRisk(ctx, tenant, riskIDs, now)
	require.NoError(t, err)

	for _, r := range rows {
		t.Run(r.f.name, func(t *testing.T) {
			assert.Equal(t, r.want, libCounts[r.control] > 0, "evidence library coveringPredicate")
			assert.Equal(t, r.want, fwCounts[r.control] > 0, "GormComplianceRepository.CountEvidencesByFramework")

			c, err := compliance.GetControlByID(ctx, r.control, tenant, now)
			require.NoError(t, err)
			require.NotNil(t, c)
			assert.Equal(t, r.want, c.EvidenceCount > 0, "GormComplianceRepository.GetControlByID EvidenceCount")

			require.Len(t, credits[r.risk], 1)
			assert.Equal(t, r.want, credits[r.risk][0].HasEvidence, "GormPostureRepository.ControlCreditsByRisk")

			var live bool
			_, err = chain.UpdateControl(ctx, tenant, canonical.ControlIDFor(r.control),
				func(cur canonical.Control, evidenced func(time.Time) (bool, error)) (canonical.Control, *domain.AuditEvent, error) {
					var e error
					live, e = evidenced(now)
					return cur, nil, e
				})
			require.NoError(t, err)
			assert.Equal(t, r.want, live, "controlchain hasLiveEvidence")
		})
	}
}

func seedVersionedEvidence(t *testing.T, db *gorm.DB, r *GormEvidenceRepository, tenant uuid.UUID, hash string, controls ...uuid.UUID) *domain.Evidence {
	t.Helper()
	ev := &domain.Evidence{
		TenantID: tenant, Title: "access review", Type: domain.EvidenceTypeDocument, Description: "Q3",
		FileRef: "blob/" + hash, Filename: "review.pdf", ContentHash: hash, HashAlgorithm: domain.HashAlgorithmSHA256,
		CollectedAt: time.Now().Add(-time.Hour), Review: domain.EvidenceReviewAccepted,
	}
	require.NoError(t, r.Create(context.Background(), ev))
	for _, c := range controls {
		require.NoError(t, r.Link(context.Background(), &domain.EvidenceControlLink{TenantID: tenant, EvidenceID: ev.ID, ControlID: c, Note: "why " + hash}))
	}
	var stored domain.Evidence
	require.NoError(t, db.Where("id = ?", ev.ID).First(&stored).Error)
	return &stored
}

func nextVersion(prev *domain.Evidence, hash string) *domain.Evidence {
	return &domain.Evidence{
		TenantID: prev.TenantID, Title: prev.Title, Type: prev.Type, Description: prev.Description,
		FileRef: "blob/" + hash, Filename: "review-v.pdf", ContentHash: hash, HashAlgorithm: domain.HashAlgorithmSHA256,
		CollectedAt: time.Now(), Review: domain.EvidenceReviewAccepted,
	}
}

func TestEvidenceRepo_CreateVersion_Success(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant, fw := uuid.New(), uuid.New()
	c1, c2 := seedEvControl(t, db, tenant, fw, "A.5.1"), seedEvControl(t, db, tenant, fw, "A.5.2")
	e1 := seedVersionedEvidence(t, db, repo, tenant, "h1", c1, c2)
	actor := uuid.New()
	at := time.Now().UTC().Truncate(time.Second)

	e2 := nextVersion(e1, "h2")
	require.NoError(t, repo.CreateVersion(ctx, e1, e2, &actor, at))

	got1, err := repo.GetByID(ctx, tenant, e1.ID)
	require.NoError(t, err)
	require.NotNil(t, got1.SupersededAt)
	assert.True(t, got1.SupersededAt.Equal(at))
	assert.Equal(t, "h1", got1.ContentHash, "E1 keeps its hash")
	assert.Equal(t, e1.FileRef, got1.FileRef, "E1 keeps its file")
	assert.True(t, got1.UpdatedAt.Equal(e1.UpdatedAt), "only superseded_at is written on E1")

	got2, err := repo.GetByID(ctx, tenant, e2.ID)
	require.NoError(t, err)
	require.NotNil(t, got2.SupersedesID)
	assert.Equal(t, e1.ID, *got2.SupersedesID)
	assert.Nil(t, got2.SupersededAt)

	links, err := repo.ListLinks(ctx, tenant, []uuid.UUID{e1.ID, e2.ID})
	require.NoError(t, err)
	per := map[uuid.UUID][]domain.EvidenceControlLink{}
	for _, l := range links {
		per[l.EvidenceID] = append(per[l.EvidenceID], l)
	}
	assert.Len(t, per[e1.ID], 2, "E1 keeps its links")
	require.Len(t, per[e2.ID], 2, "E2 gets the same control links")
	for _, l := range per[e2.ID] {
		assert.Equal(t, "why h1", l.Note, "the reason a control is answered is carried over")
		require.NotNil(t, l.LinkedBy)
		assert.Equal(t, actor, *l.LinkedBy)
	}

	// The control chain mirrors the new links: E2 has its evidenced_by edges.
	var edges int64
	require.NoError(t, db.Table(controlchain.TableCanonicalEdges).
		Where("tenant_id = ? AND to_id = ? AND verb = ?", tenant, e2.ID, string(canonical.VerbEvidencedBy)).
		Count(&edges).Error)
	assert.Equal(t, int64(2), edges)

	// Coverage: each control is covered once, by E2.
	counts, err := repo.CountCoveringByFramework(ctx, tenant, fw, time.Now())
	require.NoError(t, err)
	assert.Equal(t, 1, counts[c1])
	assert.Equal(t, 1, counts[c2])
}

// AC3 at the repository: the conditional UPDATE refuses a superseded prev and
// the whole transaction rolls back.
func TestEvidenceRepo_CreateVersion_ConflictWritesNothing(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant, fw := uuid.New(), uuid.New()
	c1 := seedEvControl(t, db, tenant, fw, "A.5.1")
	e1 := seedVersionedEvidence(t, db, repo, tenant, "h1", c1)
	require.NoError(t, repo.CreateVersion(ctx, e1, nextVersion(e1, "h2"), nil, time.Now()))

	var before, linksBefore int64
	db.Model(&domain.Evidence{}).Count(&before)
	db.Model(&domain.EvidenceControlLink{}).Count(&linksBefore)

	late := nextVersion(e1, "h3")
	err := repo.CreateVersion(ctx, e1, late, nil, time.Now())
	require.Error(t, err)
	assert.True(t, errors.Is(err, domain.ErrConflict))
	assert.Equal(t, domain.ReasonEvidenceSuperseded, domain.ReasonFromError(err))

	var after, linksAfter int64
	db.Model(&domain.Evidence{}).Count(&after)
	db.Model(&domain.EvidenceControlLink{}).Count(&linksAfter)
	assert.Equal(t, before, after, "no E3 row")
	assert.Equal(t, linksBefore, linksAfter, "no copied links")
}

// AC5 at the repository: another tenant can neither supersede nor read a chain.
func TestEvidenceRepo_Versions_TenantIsolation(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	e1 := seedVersionedEvidence(t, db, repo, tenantA, "h1")

	forged := *e1
	forged.TenantID = tenantB
	err := repo.CreateVersion(ctx, &forged, nextVersion(&forged, "evil"), nil, time.Now())
	require.Error(t, err)
	got, _ := repo.GetByID(ctx, tenantA, e1.ID)
	assert.Nil(t, got.SupersededAt, "tenant B cannot supersede tenant A's evidence")

	chain, err := repo.ListVersions(ctx, tenantB, e1.ID)
	require.NoError(t, err)
	assert.Empty(t, chain)

	err = repo.CreateVersion(ctx, e1, nextVersion(&forged, "evil"), nil, time.Now())
	require.Error(t, err, "versions of one chain share a tenant")
}

// AC7: E1 -> E2 -> E3 reads back oldest first from any id, with distinct
// hashes; a soft-deleted middle version is left out without cutting the chain.
func TestEvidenceRepo_ListVersions_Success(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant := uuid.New()
	e1 := seedVersionedEvidence(t, db, repo, tenant, "h1")
	// Created out of order in time, so the order cannot come from created_at.
	e2 := nextVersion(e1, "h2")
	require.NoError(t, repo.CreateVersion(ctx, e1, e2, nil, time.Now()))
	e3 := nextVersion(e2, "h3")
	require.NoError(t, repo.CreateVersion(ctx, e2, e3, nil, time.Now()))
	unrelated := seedVersionedEvidence(t, db, repo, tenant, "hx")

	for _, from := range []uuid.UUID{e3.ID, e2.ID, e1.ID} {
		chain, err := repo.ListVersions(ctx, tenant, from)
		require.NoError(t, err)
		require.Len(t, chain, 3)
		assert.Equal(t, []uuid.UUID{e1.ID, e2.ID, e3.ID}, []uuid.UUID{chain[0].ID, chain[1].ID, chain[2].ID})
		assert.Equal(t, []string{"h1", "h2", "h3"}, []string{chain[0].ContentHash, chain[1].ContentHash, chain[2].ContentHash})
	}
	single, err := repo.ListVersions(ctx, tenant, unrelated.ID)
	require.NoError(t, err)
	require.Len(t, single, 1, "a first version alone is a chain of one")

	require.NoError(t, db.Where("id = ?", e2.ID).Delete(&domain.Evidence{}).Error)
	chain, err := repo.ListVersions(ctx, tenant, e3.ID)
	require.NoError(t, err)
	require.Len(t, chain, 2)
	assert.Equal(t, e1.ID, chain[0].ID)
	assert.Equal(t, e3.ID, chain[1].ID)

	none, err := repo.ListVersions(ctx, tenant, e2.ID)
	require.NoError(t, err)
	assert.Empty(t, none, "a deleted anchor reads as not found")
}

// A replaced version is not the proof anyone must refresh: the expiry sweep
// skips it.
func TestEvidenceRepo_ListExpiring_SkipsSuperseded(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant := uuid.New()
	now := time.Now()
	soon := now.Add(48 * time.Hour)
	e1 := seedVersionedEvidence(t, db, repo, tenant, "h1")
	require.NoError(t, db.Model(&domain.Evidence{}).Where("id = ?", e1.ID).UpdateColumn("valid_until", soon).Error)
	e1.ValidUntil = &soon
	e2 := nextVersion(e1, "h2")
	e2.ValidUntil = &soon
	require.NoError(t, repo.CreateVersion(ctx, e1, e2, nil, now))

	due, err := repo.ListExpiring(ctx, now, 7*24*time.Hour, 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	assert.Equal(t, e2.ID, due[0].ID)
}

// The action center does not ask anyone to refresh a version already replaced.
func TestActionCenterRepo_ExpiringEvidence_SkipsSuperseded(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant := uuid.New()
	now := time.Now()
	soon := now.Add(48 * time.Hour)
	e1 := seedVersionedEvidence(t, db, repo, tenant, "h1")
	require.NoError(t, db.Model(&domain.Evidence{}).Where("id = ?", e1.ID).UpdateColumn("valid_until", soon).Error)
	e1.ValidUntil = &soon
	e2 := nextVersion(e1, "h2")
	e2.ValidUntil = &soon
	require.NoError(t, repo.CreateVersion(ctx, e1, e2, nil, now))

	rows, err := NewActionCenterRepository(db).ExpiringEvidence(tenant, now, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, e2.ID, rows[0].ID)
}
