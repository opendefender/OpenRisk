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
	"github.com/opendefender/openrisk/internal/infrastructure/controlchain"
	"github.com/opendefender/openrisk/internal/infrastructure/controlstatus"
	"github.com/opendefender/openrisk/internal/testsupport/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// The schema comes from AutoMigrate, not from hand-written DDL. Two tests in this
// repository have already been red for months because a hand-written CREATE TABLE
// drifted from the model it was meant to mirror; deriving it removes the whole
// class of failure.
func setupEvidenceRepo(t *testing.T) (*GormEvidenceRepository, *gorm.DB) {
	t.Helper()
	db, err := testdb.Open(t, sqlite.Open(":memory:"), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&domain.Evidence{},
		&domain.EvidenceControlLink{},
		&evJoinedControl{},
	))
	// The repository mirrors its writes onto the control chain (#1413).
	require.NoError(t, db.AutoMigrate(controlchain.Models()...))
	require.NoError(t, db.AutoMigrate(controlstatus.Models()...))
	return NewGormEvidenceRepository(db), db
}

// evJoinedControl stands in for compliance_controls, which AutoMigrate cannot
// build under sqlite: its Framework relation drags in a table carrying a Postgres
// gen_random_uuid() default. Only the four columns the evidence queries actually
// join on are declared, so the stand-in cannot drift in ways these tests would
// miss — a query touching a column it lacks fails loudly here rather than
// silently passing against a fuller fake. The control chain mirror (#1413) reads
// the six more it splits a requirement from: name, description, status and the
// two timestamps.
type evJoinedControl struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey"`
	TenantID    uuid.UUID `gorm:"type:uuid;not null"`
	FrameworkID uuid.UUID `gorm:"type:uuid;not null"`
	Name        string
	Description string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DeletedAt   gorm.DeletedAt
}

func (evJoinedControl) TableName() string { return "compliance_controls" }

func seedEvControl(t *testing.T, db *gorm.DB, tenant, framework uuid.UUID, code string) uuid.UUID {
	t.Helper()
	c := evJoinedControl{ID: uuid.New(), TenantID: tenant, FrameworkID: framework, Name: "control " + code, Status: "not_implemented"}
	require.NoError(t, db.Create(&c).Error)
	return c.ID
}

func TestEvidenceRepo_TenantIsolation(t *testing.T) {
	repo, _ := setupEvidenceRepo(t)
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()

	ev := &domain.Evidence{TenantID: tenantA, Title: "ISO certificate", CollectedAt: time.Now(), Review: domain.EvidenceReviewAccepted}
	require.NoError(t, repo.Create(ctx, ev))

	// Same id, other tenant → not found, never someone else's proof.
	got, err := repo.GetByID(ctx, tenantB, ev.ID)
	require.NoError(t, err)
	assert.Nil(t, got, "tenant B must not read tenant A's evidence")

	got, err = repo.GetByID(ctx, tenantA, ev.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "ISO certificate", got.Title)

	// A forged delete from the wrong tenant must not remove the row.
	err = repo.Delete(ctx, tenantB, ev.ID)
	assert.Error(t, err, "cross-tenant delete must fail")
	still, err := repo.GetByID(ctx, tenantA, ev.ID)
	require.NoError(t, err)
	assert.NotNil(t, still, "row must survive a cross-tenant delete attempt")

	list, total, err := repo.List(ctx, tenantB, domain.EvidenceFilter{})
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.Zero(t, total)
}

// One artifact, N controls — the property the module exists for.
func TestEvidenceRepo_LinkIsReusableAndIdempotent(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant, fw := uuid.New(), uuid.New()

	c1 := seedEvControl(t, db, tenant, fw, "A.5.1")
	c2 := seedEvControl(t, db, tenant, fw, "A.8.2")

	ev := &domain.Evidence{TenantID: tenant, Title: "Pentest report", CollectedAt: time.Now(), Review: domain.EvidenceReviewAccepted}
	require.NoError(t, repo.Create(ctx, ev))

	require.NoError(t, repo.Link(ctx, &domain.EvidenceControlLink{TenantID: tenant, EvidenceID: ev.ID, ControlID: c1}))
	require.NoError(t, repo.Link(ctx, &domain.EvidenceControlLink{TenantID: tenant, EvidenceID: ev.ID, ControlID: c2}))
	// Pressing "attach" twice must not create a second proof.
	require.NoError(t, repo.Link(ctx, &domain.EvidenceControlLink{TenantID: tenant, EvidenceID: ev.ID, ControlID: c1}))

	links, err := repo.ListLinks(ctx, tenant, []uuid.UUID{ev.ID})
	require.NoError(t, err)
	assert.Len(t, links, 2, "re-linking the same pair must be a no-op, not a duplicate")

	byControl, err := repo.ListByControl(ctx, tenant, c1)
	require.NoError(t, err)
	require.Len(t, byControl, 1)
	assert.Equal(t, ev.ID, byControl[0].ID)

	require.NoError(t, repo.Unlink(ctx, tenant, ev.ID, c1))
	byControl, err = repo.ListByControl(ctx, tenant, c1)
	require.NoError(t, err)
	assert.Empty(t, byControl)

	// Unlinking one control leaves the artifact and its other links intact — that
	// is the difference between a library and a per-control attachment.
	still, err := repo.GetByID(ctx, tenant, ev.ID)
	require.NoError(t, err)
	assert.NotNil(t, still)
	byControl2, err := repo.ListByControl(ctx, tenant, c2)
	require.NoError(t, err)
	assert.Len(t, byControl2, 1)
}

// The SQL coverage predicate and domain.Evidence.Covers must agree. They are two
// implementations of one rule; if they drift, the product reports coverage it
// cannot substantiate.
func TestEvidenceRepo_CoverageMatchesDomainRule(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant, fw := uuid.New(), uuid.New()
	now := time.Now()

	control := seedEvControl(t, db, tenant, fw, "A.5.1")

	fixtures := []domain.Evidence{
		{Title: "no expiry", Review: domain.EvidenceReviewAccepted},
		{Title: "far future", Review: domain.EvidenceReviewAccepted, ValidUntil: evPtr(now.Add(90 * 24 * time.Hour))},
		{Title: "expiring soon", Review: domain.EvidenceReviewAccepted, ValidUntil: evPtr(now.Add(5 * 24 * time.Hour))},
		{Title: "expired", Review: domain.EvidenceReviewAccepted, ValidUntil: evPtr(now.Add(-24 * time.Hour))},
		{Title: "rejected", Review: domain.EvidenceReviewRejected},
		{Title: "pending", Review: domain.EvidenceReviewPending},
	}

	wantCovering := 0
	for i := range fixtures {
		ev := fixtures[i]
		ev.TenantID = tenant
		ev.CollectedAt = now
		require.NoError(t, repo.Create(ctx, &ev))
		require.NoError(t, repo.Link(ctx, &domain.EvidenceControlLink{TenantID: tenant, EvidenceID: ev.ID, ControlID: control}))
		if ev.Covers(now) {
			wantCovering++
		}
	}
	require.Equal(t, 3, wantCovering, "fixtures should give three currently-good artifacts")

	counts, err := repo.CountCoveringByFramework(ctx, tenant, fw, now)
	require.NoError(t, err)
	assert.Equal(t, wantCovering, counts[control],
		"SQL coverage count must match what domain.Covers says about the same rows")

	covered, err := repo.ControlsWithCoverage(ctx, tenant, fw, now)
	require.NoError(t, err)
	assert.True(t, covered[control])

	// An uncovered control is simply absent — the "missing evidence" view reads
	// exactly this.
	bare := seedEvControl(t, db, tenant, fw, "A.9.9")
	assert.False(t, covered[bare])
}

func TestEvidenceRepo_CoverageIgnoresOtherTenants(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenantA, tenantB, fw := uuid.New(), uuid.New(), uuid.New()
	now := time.Now()

	control := seedEvControl(t, db, tenantA, fw, "A.5.1")

	// Tenant B forges a link to tenant A's control. Since #1413 the link is refused
	// (the control does not resolve in tenant B); and even a link row that did
	// exist could not move A's coverage: the count joins on tenant_id at every hop.
	evB := &domain.Evidence{TenantID: tenantB, Title: "not yours", CollectedAt: now, Review: domain.EvidenceReviewAccepted}
	require.NoError(t, repo.Create(ctx, evB))
	require.ErrorIs(t, repo.Link(ctx, &domain.EvidenceControlLink{TenantID: tenantB, EvidenceID: evB.ID, ControlID: control}), domain.ErrNotFound)

	counts, err := repo.CountCoveringByFramework(ctx, tenantA, fw, now)
	require.NoError(t, err)
	assert.Zero(t, counts[control], "another tenant's artifact must never count as coverage")
}

func TestEvidenceRepo_ListExpiringAndReminderStamp(t *testing.T) {
	repo, _ := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant := uuid.New()
	now := time.Now()

	due := &domain.Evidence{TenantID: tenant, Title: "due", CollectedAt: now, Review: domain.EvidenceReviewAccepted, ValidUntil: evPtr(now.Add(3 * 24 * time.Hour))}
	far := &domain.Evidence{TenantID: tenant, Title: "far", CollectedAt: now, Review: domain.EvidenceReviewAccepted, ValidUntil: evPtr(now.Add(300 * 24 * time.Hour))}
	never := &domain.Evidence{TenantID: tenant, Title: "never", CollectedAt: now, Review: domain.EvidenceReviewAccepted}
	for _, e := range []*domain.Evidence{due, far, never} {
		require.NoError(t, repo.Create(ctx, e))
	}

	got, err := repo.ListExpiring(ctx, now, domain.EvidenceExpiryWindow, 100)
	require.NoError(t, err)
	require.Len(t, got, 1, "only the artifact inside the window is due a reminder")
	assert.Equal(t, due.ID, got[0].ID)

	// Stamped at send time, as the worker does — the row already exists, so the
	// stamp necessarily lands after the write that created it.
	// #808: a stamp carrying another tenant's id touches nothing.
	require.NoError(t, repo.MarkReminded(ctx, uuid.New(), due.ID, time.Now()))
	got, err = repo.ListExpiring(ctx, now, domain.EvidenceExpiryWindow, 100)
	require.NoError(t, err)
	require.Len(t, got, 1, "a foreign tenant must not be able to stamp the reminder")
	require.NoError(t, repo.MarkReminded(ctx, tenant, due.ID, time.Now()))
	got, err = repo.ListExpiring(ctx, now, domain.EvidenceExpiryWindow, 100)
	require.NoError(t, err)
	assert.Empty(t, got, "a stamped reminder must not fire again on the next tick")
}

func TestEvidenceRepo_ListFiltersByControlAndFramework(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant := uuid.New()
	fwA, fwB := uuid.New(), uuid.New()
	now := time.Now()

	cA1 := seedEvControl(t, db, tenant, fwA, "A.5.1")
	cA2 := seedEvControl(t, db, tenant, fwA, "A.5.2")
	cB1 := seedEvControl(t, db, tenant, fwB, "CC6.1")

	shared := &domain.Evidence{TenantID: tenant, Title: "shared", CollectedAt: now, Review: domain.EvidenceReviewAccepted}
	other := &domain.Evidence{TenantID: tenant, Title: "other", CollectedAt: now, Review: domain.EvidenceReviewAccepted}
	require.NoError(t, repo.Create(ctx, shared))
	require.NoError(t, repo.Create(ctx, other))

	// The shared artifact answers two controls of framework A and one of B.
	for _, c := range []uuid.UUID{cA1, cA2, cB1} {
		require.NoError(t, repo.Link(ctx, &domain.EvidenceControlLink{TenantID: tenant, EvidenceID: shared.ID, ControlID: c}))
	}
	require.NoError(t, repo.Link(ctx, &domain.EvidenceControlLink{TenantID: tenant, EvidenceID: other.ID, ControlID: cB1}))

	// Filtering by framework A must return the shared artifact ONCE, not once per
	// linked control — the reason the filter is a subquery and not a join.
	list, total, err := repo.List(ctx, tenant, domain.EvidenceFilter{FrameworkID: &fwA})
	require.NoError(t, err)
	assert.Len(t, list, 1)
	assert.EqualValues(t, 1, total)
	assert.Equal(t, shared.ID, list[0].ID)

	list, _, err = repo.List(ctx, tenant, domain.EvidenceFilter{ControlID: &cB1})
	require.NoError(t, err)
	assert.Len(t, list, 2)
}

func evPtr(t time.Time) *time.Time { return &t }

// #554: Update writes an allow-listed set of columns. The content hash, its
// algorithm, the collection method, the collector and the signature are written
// by Create only, so no metadata edit can rewrite the record's integrity; the
// observation period is editable.
func TestEvidenceRepo_UpdateNeverWritesTheIntegrityColumns(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant := uuid.New()
	collected := time.Now().UTC().Truncate(time.Second)
	hash := domain.ContentHashOf([]byte("original"))
	ev := &domain.Evidence{
		ID: uuid.New(), TenantID: tenant, Title: "proof", Type: domain.EvidenceTypeDocument,
		CollectedAt: collected, Review: domain.EvidenceReviewPending, Source: domain.EvidenceSourceManual,
		ContentHash: hash, HashAlgorithm: domain.HashAlgorithmSHA256,
		CollectionMethod: domain.CollectionManualUpload, CollectorKind: domain.CollectorUser, CollectorRef: "u-1",
	}
	require.NoError(t, repo.Create(ctx, ev))

	from := collected.Add(-time.Hour)
	to := collected.Add(-time.Minute)
	ev.Title = "renamed"
	ev.ContentHash = domain.ContentHashOf([]byte("forged"))
	ev.HashAlgorithm = "md5"
	ev.CollectionMethod = domain.CollectionAttestation
	ev.CollectorRef = "someone-else"
	ev.Signature = "c2ln"
	ev.ObservedFrom, ev.ObservedTo = &from, &to
	require.NoError(t, repo.Update(ctx, ev))

	var row domain.Evidence
	require.NoError(t, db.First(&row, "id = ? AND tenant_id = ?", ev.ID, tenant).Error)
	assert.Equal(t, "renamed", row.Title)
	assert.Equal(t, hash, row.ContentHash, "Update must not write content_hash")
	assert.Equal(t, domain.HashAlgorithmSHA256, row.HashAlgorithm)
	assert.Equal(t, domain.CollectionManualUpload, row.CollectionMethod)
	assert.Equal(t, "u-1", row.CollectorRef)
	assert.Empty(t, row.Signature)
	require.NotNil(t, row.ObservedFrom)
	require.NotNil(t, row.ObservedTo)
	assert.True(t, row.ObservedFrom.Equal(from))
	assert.True(t, row.ObservedTo.Equal(to))
}

// #1178: deleting an artifact parks it with its control links, so coverage drops
// at once but Restore brings back every mapping it had.
func TestEvidenceRepo_DeleteThenRestore_KeepsControlLinks(t *testing.T) {
	repo, db := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant, fw := uuid.New(), uuid.New()
	now := time.Now()
	c1 := seedEvControl(t, db, tenant, fw, "A.5.1")
	c2 := seedEvControl(t, db, tenant, fw, "A.8.2")

	ev := &domain.Evidence{TenantID: tenant, Title: "Pentest report", CollectedAt: now, Review: domain.EvidenceReviewAccepted}
	require.NoError(t, repo.Create(ctx, ev))
	require.NoError(t, repo.Link(ctx, &domain.EvidenceControlLink{TenantID: tenant, EvidenceID: ev.ID, ControlID: c1, Note: "scope: prod"}))
	require.NoError(t, repo.Link(ctx, &domain.EvidenceControlLink{TenantID: tenant, EvidenceID: ev.ID, ControlID: c2}))

	require.NoError(t, repo.Delete(ctx, tenant, ev.ID))

	got, err := repo.GetByID(ctx, tenant, ev.ID)
	require.NoError(t, err)
	assert.Nil(t, got, "a deleted artifact is gone from every read")
	var parked int64
	require.NoError(t, db.Model(&domain.EvidenceControlLink{}).Where("tenant_id = ? AND evidence_id = ?", tenant, ev.ID).Count(&parked).Error)
	assert.Equal(t, int64(2), parked, "the links wait for Restore")
	counts, err := repo.CountCoveringByFramework(ctx, tenant, fw, now)
	require.NoError(t, err)
	assert.Zero(t, counts[c1], "a parked link never counts as coverage")
	covered, err := repo.ControlsWithCoverage(ctx, tenant, fw, now)
	require.NoError(t, err)
	assert.False(t, covered[c1])
	byControl, err := repo.ListByControl(ctx, tenant, c1)
	require.NoError(t, err)
	assert.Empty(t, byControl)

	require.NoError(t, repo.Restore(ctx, tenant, ev.ID))

	got, err = repo.GetByID(ctx, tenant, ev.ID)
	require.NoError(t, err)
	require.NotNil(t, got)
	links, err := repo.ListLinks(ctx, tenant, []uuid.UUID{ev.ID})
	require.NoError(t, err)
	require.Len(t, links, 2, "every control link comes back")
	notes := map[uuid.UUID]string{}
	for _, l := range links {
		notes[l.ControlID] = l.Note
	}
	assert.Equal(t, "scope: prod", notes[c1], "a link comes back with its note")
	assert.Contains(t, notes, c2)
	counts, err = repo.CountCoveringByFramework(ctx, tenant, fw, now)
	require.NoError(t, err)
	assert.Equal(t, 1, counts[c1])
	assert.Equal(t, 1, counts[c2])
}

func TestEvidenceRepo_Restore_LiveArtifactIsANoOp(t *testing.T) {
	repo, _ := setupEvidenceRepo(t)
	ctx := context.Background()
	tenant := uuid.New()
	ev := &domain.Evidence{TenantID: tenant, Title: "Policy", CollectedAt: time.Now()}
	require.NoError(t, repo.Create(ctx, ev))

	require.NoError(t, repo.Restore(ctx, tenant, ev.ID), "a double-pressed Undo must not fail")
	require.NoError(t, repo.Delete(ctx, tenant, ev.ID))
	require.NoError(t, repo.Restore(ctx, tenant, ev.ID))
	require.NoError(t, repo.Restore(ctx, tenant, ev.ID))
	got, err := repo.GetByID(ctx, tenant, ev.ID)
	require.NoError(t, err)
	assert.NotNil(t, got)
}

func TestEvidenceRepo_Restore_NotFound(t *testing.T) {
	repo, _ := setupEvidenceRepo(t)
	require.ErrorIs(t, repo.Restore(context.Background(), uuid.New(), uuid.New()), domain.ErrNotFound)
}

func TestEvidenceRepo_Restore_Unauthorized_OtherTenantOrNilTenant(t *testing.T) {
	repo, _ := setupEvidenceRepo(t)
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	ev := &domain.Evidence{TenantID: tenantA, Title: "ISO certificate", CollectedAt: time.Now()}
	require.NoError(t, repo.Create(ctx, ev))
	require.NoError(t, repo.Delete(ctx, tenantA, ev.ID))

	require.ErrorIs(t, repo.Restore(ctx, tenantB, ev.ID), domain.ErrNotFound, "another tenant cannot undo A's delete")
	require.ErrorIs(t, repo.Restore(ctx, uuid.Nil, ev.ID), domain.ErrNotFound)
	got, err := repo.GetByID(ctx, tenantA, ev.ID)
	require.NoError(t, err)
	assert.Nil(t, got, "a refused restore leaves the artifact in the bin")
}

// #1628: the sweep's page query is tenant-scoped, keyset-paginated on id, and
// skips evidence without a file and soft-deleted evidence.
func TestListFilesForIntegrity_TenantScopedKeysetPages(t *testing.T) {
	repo, _ := setupEvidenceRepo(t)
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	mk := func(tenant uuid.UUID, ref string) *domain.Evidence {
		e := &domain.Evidence{TenantID: tenant, Title: "e", FileRef: ref, ContentHash: "h", CollectedAt: time.Now()}
		require.NoError(t, repo.Create(ctx, e))
		return e
	}
	want := map[uuid.UUID]bool{}
	for i := 0; i < 5; i++ {
		want[mk(a, "a/"+uuid.NewString()).ID] = true
	}
	mk(a, "")                  // a link or a statement: no file
	mk(b, "b/x")               // another tenant
	gone := mk(a, "a/deleted") // soft-deleted
	require.NoError(t, repo.Delete(ctx, a, gone.ID))

	got := map[uuid.UUID]bool{}
	after := uuid.Nil
	pages := 0
	for {
		page, err := repo.ListFilesForIntegrity(ctx, a, after, 2)
		require.NoError(t, err)
		pages++
		for _, e := range page {
			require.Equal(t, a, e.TenantID)
			require.NotEmpty(t, e.FileRef)
			require.False(t, got[e.ID], "an evidence appears twice")
			got[e.ID] = true
			after = e.ID
		}
		if len(page) < 2 {
			break
		}
	}
	require.Equal(t, want, got)
	require.Equal(t, 3, pages)

	_, err := repo.ListFilesForIntegrity(ctx, uuid.Nil, uuid.Nil, 10)
	require.Error(t, err, "the nil tenant is refused, never read as every tenant")
}
