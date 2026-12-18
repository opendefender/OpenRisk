// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package compliance

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/opendefender/openrisk/internal/domain"
	pkgcompliance "github.com/opendefender/openrisk/pkg/compliance"
)

// #1181 — one framework holds one catalogue. Importing a second one into it is
// refused with ErrConflict, before anything is written, and a re-import names
// the codes it skipped.

func mismatchRepo(t *testing.T, fw *domain.ComplianceFramework, held []domain.ComplianceControl) *MockComplianceRepository {
	t.Helper()
	return &MockComplianceRepository{
		getFrameworkByIDFunc: func(_ context.Context, id, tid uuid.UUID) (*domain.ComplianceFramework, error) {
			if id != fw.ID || tid != fw.TenantID {
				return nil, nil
			}
			f := *fw
			return &f, nil
		},
		listControlsByFrameworkFunc: func(_ context.Context, tid, fid uuid.UUID) ([]domain.ComplianceControl, error) {
			require.Equal(t, fw.TenantID, tid)
			require.Equal(t, fw.ID, fid)
			return held, nil
		},
		updateFrameworkFunc: func(context.Context, *domain.ComplianceFramework) error {
			t.Error("an import never relabels a framework outside its plan")
			return nil
		},
	}
}

// Criterion 1: a framework stamped with another catalogue is refused.
func TestImportCatalog_Conflict_FrameworkStampedWithAnotherCatalogue(t *testing.T) {
	tenant := uuid.New()
	fw := &domain.ComplianceFramework{ID: uuid.New(), TenantID: tenant, Name: "ISO 27001", CatalogKey: "iso27001-2022"}
	repo := mismatchRepo(t, fw, nil)
	repo.listControlsByFrameworkFunc = func(context.Context, uuid.UUID, uuid.UUID) ([]domain.ComplianceControl, error) {
		t.Error("the stamp is checked before any control is read")
		return nil, nil
	}

	_, err := NewImportCatalogUseCase(repo).Execute(context.Background(), tenant, ImportCatalogInput{FrameworkID: fw.ID, CatalogKey: "soc2-tsc"})

	require.ErrorIs(t, err, domain.ErrConflict)
	assert.Equal(t, ReasonCatalogMismatch, domain.ReasonFromError(err))
	msg := domain.MessageFromError(err)
	assert.Contains(t, msg, "ISO 27001", "names the framework")
	soc2, _ := pkgcompliance.Get("soc2-tsc")
	iso, _ := pkgcompliance.Get("iso27001-2022")
	assert.Contains(t, msg, soc2.Name, "names the catalogue being imported")
	assert.Contains(t, msg, iso.Name, "names the catalogue already held")
	assert.Empty(t, repo.appliedPlans, "nothing written")
}

// Criterion 1: an unstamped framework holding live controls of another
// catalogue is refused too.
func TestImportCatalog_Conflict_UnstampedFrameworkHoldsAnotherCataloguesControls(t *testing.T) {
	tenant := uuid.New()
	fw := &domain.ComplianceFramework{ID: uuid.New(), TenantID: tenant, Name: "Mixed"}
	held := []domain.ComplianceControl{
		{ID: uuid.New(), TenantID: tenant, FrameworkID: fw.ID, ReferenceCode: "CC1.1", PackKey: "soc2-tsc", PackItemKey: "CC1.1"},
	}
	repo := mismatchRepo(t, fw, held)

	_, err := NewImportCatalogUseCase(repo).Execute(context.Background(), tenant, ImportCatalogInput{FrameworkID: fw.ID, CatalogKey: "iso27001-2022"})

	require.ErrorIs(t, err, domain.ErrConflict)
	assert.Equal(t, ReasonCatalogMismatch, domain.ReasonFromError(err))
	assert.Empty(t, repo.appliedPlans)
}

// Hand-made controls carry no provenance and a deleted row of another
// catalogue no longer counts towards the posture: neither blocks an import
// into an unstamped framework.
func TestImportCatalog_HandMadeAndDeletedForeignRowsDoNotBlock(t *testing.T) {
	tenant := uuid.New()
	fw := &domain.ComplianceFramework{ID: uuid.New(), TenantID: tenant, Name: "Custom"}
	held := []domain.ComplianceControl{
		{ID: uuid.New(), TenantID: tenant, FrameworkID: fw.ID, ReferenceCode: "MY-1", Name: "hand-made"},
		{ID: uuid.New(), TenantID: tenant, FrameworkID: fw.ID, ReferenceCode: "CC1.1", PackKey: "soc2-tsc", PackItemKey: "CC1.1",
			DeletedAt: gorm.DeletedAt{Valid: true}},
	}
	repo := mismatchRepo(t, fw, held)

	res, err := NewImportCatalogUseCase(repo).Execute(context.Background(), tenant, ImportCatalogInput{FrameworkID: fw.ID, CatalogKey: "iso27001-2022"})

	require.NoError(t, err)
	assert.Equal(t, 93, res.Imported)
	require.Len(t, repo.appliedPlans, 1)
	assert.Equal(t, "iso27001-2022", repo.appliedPlans[0].CatalogKey)
}

// Criterion 3: a re-import of the same catalogue is idempotent and names every
// code it skipped, in catalogue order.
func TestImportCatalog_ReimportReportsSkippedCodes(t *testing.T) {
	tenant := uuid.New()
	fw := &domain.ComplianceFramework{ID: uuid.New(), TenantID: tenant, Name: "ISO", CatalogKey: "iso27001-2022"}
	held := []domain.ComplianceControl{
		{ReferenceCode: "A.5.2", PackKey: "iso27001-2022", PackItemKey: "A.5.2"},
		{ReferenceCode: "A.5.1", PackKey: "iso27001-2022", PackItemKey: "A.5.1"},
	}
	repo := mismatchRepo(t, fw, held)

	res, err := NewImportCatalogUseCase(repo).Execute(context.Background(), tenant, ImportCatalogInput{FrameworkID: fw.ID, CatalogKey: "iso27001-2022"})

	require.NoError(t, err)
	assert.Equal(t, 2, res.Skipped)
	assert.Equal(t, []string{"A.5.1", "A.5.2"}, res.SkippedCodes)
	assert.Equal(t, 91, res.Imported)
	assert.Len(t, res.SkippedCodes, res.Skipped, "the list and the count agree")
}

// A first import skips nothing and says so with an empty list, never null.
func TestImportCatalog_FirstImportSerialisesEmptySkippedCodes(t *testing.T) {
	tenant := uuid.New()
	fw := &domain.ComplianceFramework{ID: uuid.New(), TenantID: tenant, Name: "ISO"}
	res, err := NewImportCatalogUseCase(mismatchRepo(t, fw, nil)).Execute(context.Background(), tenant, ImportCatalogInput{FrameworkID: fw.ID, CatalogKey: "iso27001-2022"})
	require.NoError(t, err)

	out, err := json.Marshal(res)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"skipped_codes":[]`)
}

// Criterion 2 (use-case half): when the transactional write fails, the error
// is returned as is and no success is reported. The rollback itself is proven
// on the repository (TestApplyCatalogImport_RollsBackOnInjectedFailure) and end
// to end in the handler package (TestImportCatalog_FailureMidImportLeavesNothing).
func TestImportCatalog_WriteFailureReturnsErrorAndNoResult(t *testing.T) {
	tenant := uuid.New()
	fw := &domain.ComplianceFramework{ID: uuid.New(), TenantID: tenant, Name: "ISO"}
	repo := mismatchRepo(t, fw, nil)
	boom := errors.New("write failed")
	repo.applyCatalogImportFunc = func(context.Context, *domain.CatalogImportPlan) error { return boom }
	rec := &countingRecorder{}

	res, err := NewImportCatalogUseCase(repo).WithActivation(rec).Execute(context.Background(), tenant, ImportCatalogInput{FrameworkID: fw.ID, CatalogKey: "iso27001-2022"})

	require.ErrorIs(t, err, boom)
	assert.Nil(t, res)
	assert.Zero(t, rec.n, "no activation milestone for an import that did not happen")
}

type countingRecorder struct{ n int }

func (r *countingRecorder) Record(context.Context, uuid.UUID, string, map[string]interface{}) { r.n++ }
