// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only

package orgdeletion

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/opendefender/openrisk/internal/domain"
)

type memStore struct {
	active   *domain.OrgDeletionRequest
	created  *domain.OrgDeletionRequest
	canceled bool
}

func (m *memStore) GetActive(context.Context, uuid.UUID) (*domain.OrgDeletionRequest, error) {
	return m.active, nil
}
func (m *memStore) Create(_ context.Context, r *domain.OrgDeletionRequest) error {
	m.created = r
	m.active = r
	return nil
}
func (m *memStore) Cancel(context.Context, uuid.UUID, uuid.UUID, time.Time) error {
	m.canceled = true
	m.active = nil
	return nil
}
func (m *memStore) ListDue(context.Context, time.Time) ([]domain.OrgDeletionRequest, error) {
	if m.active != nil {
		return []domain.OrgDeletionRequest{*m.active}, nil
	}
	return nil, nil
}

type fakeOrg struct{ name string }

func (f fakeOrg) Name(context.Context, uuid.UUID) (string, error) { return f.name, nil }

type fakeExporter struct{ called bool }

func (f *fakeExporter) Export(context.Context, uuid.UUID) (string, error) {
	f.called = true
	return "/exports/x.json", nil
}

type fakeMFA struct{ err error }

func (f fakeMFA) VerifyRequired(context.Context, uuid.UUID, uuid.UUID, string) error { return f.err }

// fakePurger erases nothing; like the real purger it completes the request it
// purged, and on err leaves it pending.
type fakePurger struct {
	purged []uuid.UUID
	err    error
	store  *memStore
}

func (f *fakePurger) PurgeTenant(_ context.Context, req domain.OrgDeletionRequest, _ time.Time) (*domain.OrgPurgeReport, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.purged = append(f.purged, req.OrganizationID)
	if f.store != nil {
		f.store.active = nil
	}
	return &domain.OrgPurgeReport{Tables: map[string]int64{"risks": 2}, Total: 2}, nil
}

type countingObserver struct{ completed, failed int }

func (c *countingObserver) PurgeCompleted(*domain.OrgPurgeReport) { c.completed++ }
func (c *countingObserver) PurgeFailed()                          { c.failed++ }

func deps() (*memStore, *fakeExporter, *fakePurger) {
	store := &memStore{}
	return store, &fakeExporter{}, &fakePurger{store: store}
}

func TestRequest_HappyPath_ExportsThenSchedules(t *testing.T) {
	store, exp, purger := deps()
	svc := NewService(store, fakeOrg{name: "Acme"}, exp, fakeMFA{}, purger)
	req, err := svc.Request(context.Background(), uuid.New(), uuid.New(), "Acme", "123456", "shutting down")
	if err != nil {
		t.Fatal(err)
	}
	if !exp.called {
		t.Fatal("export must run before scheduling")
	}
	if req.ExportPath == "" || req.Status != domain.DeletionPending {
		t.Fatalf("bad request %+v", req)
	}
	if req.ScheduledPurgeAt.Before(time.Now().Add(29 * 24 * time.Hour)) {
		t.Fatal("grace window should be ~30 days")
	}
}

func TestRequest_NameMismatch(t *testing.T) {
	store, exp, purger := deps()
	svc := NewService(store, fakeOrg{name: "Acme"}, exp, fakeMFA{}, purger)
	if _, err := svc.Request(context.Background(), uuid.New(), uuid.New(), "acme inc", "1", ""); err != ErrNameMismatch {
		t.Fatalf("expected name mismatch, got %v", err)
	}
	if exp.called {
		t.Fatal("must NOT export when name mismatches")
	}
}

func TestRequest_MFARejected(t *testing.T) {
	store, exp, purger := deps()
	svc := NewService(store, fakeOrg{name: "Acme"}, exp, fakeMFA{err: errors.New("bad code")}, purger)
	if _, err := svc.Request(context.Background(), uuid.New(), uuid.New(), "Acme", "000000", ""); err != ErrMFARequired {
		t.Fatalf("expected MFA required, got %v", err)
	}
	if exp.called {
		t.Fatal("must NOT export when MFA fails")
	}
}

func TestRequest_AlreadyPending(t *testing.T) {
	store, exp, purger := deps()
	store.active = &domain.OrgDeletionRequest{Status: domain.DeletionPending}
	svc := NewService(store, fakeOrg{name: "Acme"}, exp, fakeMFA{}, purger)
	if _, err := svc.Request(context.Background(), uuid.New(), uuid.New(), "Acme", "1", ""); err != ErrAlreadyPending {
		t.Fatalf("expected already pending, got %v", err)
	}
}

func TestRunDuePurges_Success(t *testing.T) {
	store, exp, purger := deps()
	obs := &countingObserver{}
	svc := NewService(store, fakeOrg{name: "Acme"}, exp, fakeMFA{}, purger).WithObserver(obs)
	tenant := uuid.New()
	store.active = &domain.OrgDeletionRequest{ID: uuid.New(), OrganizationID: tenant, Status: domain.DeletionPending}
	n, err := svc.RunDuePurges(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("expected 1 purge, got %d err=%v", n, err)
	}
	if len(purger.purged) != 1 || purger.purged[0] != tenant {
		t.Fatal("tenant should have been purged")
	}
	if store.active != nil {
		t.Fatal("the purger completes the request it purged")
	}
	if obs.completed != 1 || obs.failed != 0 {
		t.Fatalf("observer: %+v", obs)
	}
}

// #1533 criterion 3: a purge that fails is not counted as done, is counted as a
// failure, and stays due for the next sweep, which retries it.
func TestRunDuePurges_FailureLeavesTheRequestDue(t *testing.T) {
	store, exp, purger := deps()
	obs := &countingObserver{}
	svc := NewService(store, fakeOrg{name: "Acme"}, exp, fakeMFA{}, purger).WithObserver(obs)
	tenant := uuid.New()
	store.active = &domain.OrgDeletionRequest{ID: uuid.New(), OrganizationID: tenant, Status: domain.DeletionPending}

	purger.err = errors.New("erasure failed halfway")
	n, err := svc.RunDuePurges(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("a failed purge is not a purge: n=%d err=%v", n, err)
	}
	if store.active == nil {
		t.Fatal("the request must stay due")
	}
	if obs.failed != 1 || obs.completed != 0 {
		t.Fatalf("observer: %+v", obs)
	}

	purger.err = nil
	n, err = svc.RunDuePurges(context.Background())
	if err != nil || n != 1 || store.active != nil {
		t.Fatalf("the next sweep retries it: n=%d err=%v", n, err)
	}
}

// A purge deferred after its lockout is neither a completion nor a failure.
func TestRunDuePurges_DeferredIsNotAFailure(t *testing.T) {
	store, exp, purger := deps()
	obs := &countingObserver{}
	svc := NewService(store, fakeOrg{name: "Acme"}, exp, fakeMFA{}, purger).WithObserver(obs)
	store.active = &domain.OrgDeletionRequest{ID: uuid.New(), OrganizationID: uuid.New(), Status: domain.DeletionPending}
	purger.err = domain.ErrOrgPurgeDeferred
	n, err := svc.RunDuePurges(context.Background())
	if err != nil || n != 0 || store.active == nil || obs.failed != 0 || obs.completed != 0 {
		t.Fatalf("n=%d err=%v obs=%+v", n, err, obs)
	}
}

// Nothing due: nothing purged, nothing failed.
func TestRunDuePurges_NotFound(t *testing.T) {
	store, exp, purger := deps()
	obs := &countingObserver{}
	svc := NewService(store, fakeOrg{name: "Acme"}, exp, fakeMFA{}, purger).WithObserver(obs)
	n, err := svc.RunDuePurges(context.Background())
	if err != nil || n != 0 || len(purger.purged) != 0 || obs.failed != 0 {
		t.Fatalf("n=%d err=%v purged=%v obs=%+v", n, err, purger.purged, obs)
	}
}

func TestCancel(t *testing.T) {
	store, exp, purger := deps()
	svc := NewService(store, fakeOrg{name: "Acme"}, exp, fakeMFA{}, purger)
	if err := svc.Cancel(context.Background(), uuid.New(), uuid.New()); err != ErrNoActiveRequest {
		t.Fatalf("cancel with nothing pending should error, got %v", err)
	}
	store.active = &domain.OrgDeletionRequest{Status: domain.DeletionPending}
	if err := svc.Cancel(context.Background(), uuid.New(), uuid.New()); err != nil {
		t.Fatal(err)
	}
	if !store.canceled {
		t.Fatal("should have canceled")
	}
}

// #1533: once the purge has locked the organisation out, it can no longer be
// cancelled; the lockout would otherwise be left in place with no purge to come.
func TestCancel_AfterLockoutIsRefused(t *testing.T) {
	store, exp, purger := deps()
	svc := NewService(store, fakeOrg{name: "Acme"}, exp, fakeMFA{}, purger)
	locked := time.Now().Add(-time.Hour)
	store.active = &domain.OrgDeletionRequest{Status: domain.DeletionPending, LockedAt: &locked}
	if err := svc.Cancel(context.Background(), uuid.New(), uuid.New()); err != ErrPurgeUnderway {
		t.Fatalf("expected ErrPurgeUnderway, got %v", err)
	}
	if store.canceled {
		t.Fatal("a locked request must not be cancelled")
	}
}
