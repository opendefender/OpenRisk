// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package evidence

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/pkg/storage"
)

// ListFilesForIntegrity on the in-memory repo: tenant-scoped, keyset on id.
func (r *fakeRepo) ListFilesForIntegrity(_ context.Context, tenantID, after uuid.UUID, limit int) ([]domain.Evidence, error) {
	var out []domain.Evidence
	for _, e := range r.items {
		if e.TenantID != tenantID || e.FileRef == "" {
			continue
		}
		if after != uuid.Nil && e.ID.String() <= after.String() {
			continue
		}
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID.String() < out[j].ID.String() })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// sweepBlobs is a storage that says ErrNotFound like the real drivers do, and
// can be told to fail every read as an unreachable disk would.
type sweepBlobs struct {
	files   map[string][]byte
	openErr error
	errFor  map[string]error
	opened  int
}

func (s *sweepBlobs) Save(context.Context, uuid.UUID, string, io.Reader) (string, error) {
	return "", errors.New("the sweep never writes")
}

func (s *sweepBlobs) Open(_ context.Context, key string) (io.ReadCloser, error) {
	s.opened++
	if s.openErr != nil {
		return nil, s.openErr
	}
	if err := s.errFor[key]; err != nil {
		return nil, err
	}
	b, ok := s.files[key]
	if !ok {
		return nil, storage.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (s *sweepBlobs) Delete(context.Context, string) error {
	return errors.New("the sweep never deletes")
}

type staticTenants []uuid.UUID

func (t staticTenants) ListTenantIDs(context.Context) ([]uuid.UUID, error) { return t, nil }

// hookStore lets a test change the world between the listing and the re-read.
type hookStore struct {
	*fakeRepo
	afterList func()
}

func (h *hookStore) ListFilesForIntegrity(ctx context.Context, tenantID, after uuid.UUID, limit int) ([]domain.Evidence, error) {
	out, err := h.fakeRepo.ListFilesForIntegrity(ctx, tenantID, after, limit)
	if h.afterList != nil {
		h.afterList()
	}
	return out, err
}

type sweepEnv struct {
	repo  *fakeRepo
	blobs *sweepBlobs
	audit *fakeAudit
	a, b  uuid.UUID
}

func newSweepEnv() *sweepEnv {
	return &sweepEnv{repo: newFakeRepo(), blobs: &sweepBlobs{files: map[string][]byte{}}, audit: &fakeAudit{}, a: uuid.New(), b: uuid.New()}
}

// put stores a file-bearing evidence. hashed=false makes it a legacy row.
func (e *sweepEnv) put(tenant uuid.UUID, content []byte, hashed bool) *domain.Evidence {
	ev := &domain.Evidence{ID: uuid.New(), TenantID: tenant, Title: "doc"}
	ev.FileRef = tenant.String() + "/" + ev.ID.String() + ".pdf"
	if hashed {
		ev.ContentHash = domain.ContentHashOf(content)
		ev.HashAlgorithm = domain.HashAlgorithmSHA256
	}
	e.repo.items[ev.ID] = ev
	e.blobs.files[ev.FileRef] = append([]byte(nil), content...)
	return ev
}

func (e *sweepEnv) sweeper(store IntegritySweepStore) *SweepIntegrityUseCase {
	if store == nil {
		store = e.repo
	}
	return NewSweepIntegrityUseCase(store, staticTenants{e.a, e.b}, e.blobs, e.audit).WithPause(0).WithPageSize(2)
}

func (e *sweepEnv) alertsFor(tenant, id uuid.UUID) []domain.AuditEvent {
	var out []domain.AuditEvent
	for _, ev := range e.audit.events {
		if ev.TenantID == tenant && ev.EntityID == id.String() {
			out = append(out, ev)
		}
	}
	return out
}

// AC3: unchanged and legacy files raise nothing; the summary counts the legacy ones.
func TestSweepIntegrity_Success(t *testing.T) {
	e := newSweepEnv()
	for i := 0; i < 3; i++ {
		e.put(e.a, []byte{byte(i), 1, 2}, true)
	}
	e.put(e.b, []byte("b"), true)
	e.put(e.a, []byte("legacy"), false)
	e.put(e.b, []byte("legacy too"), false)
	e.repo.items[uuid.New()] = &domain.Evidence{TenantID: e.a, ExternalURL: "https://x"} // a link: no file

	res, err := e.sweeper(nil).Execute(context.Background())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(e.audit.events) != 0 {
		t.Fatalf("no alert expected, got %d", len(e.audit.events))
	}
	if res.Tenants != 2 || res.Checked != 4 || res.OK != 4 || res.Unhashed != 2 || res.Mismatched != 0 || res.Missing != 0 {
		t.Fatalf("summary %+v", res)
	}
	if e.blobs.opened != 4 {
		t.Fatalf("legacy files must never be opened: %d opens", e.blobs.opened)
	}
}

// AC1: an altered file gets exactly one alert in its tenant's trail and is left as is.
func TestSweepIntegrity_AlteredFileWritesOneAlertAndIsNotModified(t *testing.T) {
	e := newSweepEnv()
	ev := e.put(e.a, []byte("original"), true)
	e.put(e.a, []byte("fine"), true)
	tampered := []byte("tampered")
	e.blobs.files[ev.FileRef] = tampered

	res, err := e.sweeper(nil).Execute(context.Background())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	got := e.alertsFor(e.a, ev.ID)
	if len(got) != 1 || len(e.audit.events) != 1 {
		t.Fatalf("want exactly one alert, got %d (all %d)", len(got), len(e.audit.events))
	}
	a := got[0]
	if a.Action != domain.AuditActionIntegrityAlert || a.EntityType != "evidence" ||
		a.After["observed_state"] != IntegrityStateMismatch || a.After["detected_by"] != "integrity_sweep" ||
		a.ActorType != domain.AuditActorJob || a.ActorLabel != AuditJobEvidenceIntegritySweep || a.ActorID != nil {
		t.Fatalf("alert %+v", a)
	}
	if a.After["observed_hash_prefix"] != domain.ContentHashOf(tampered)[:12] {
		t.Fatalf("observed prefix %v", a.After["observed_hash_prefix"])
	}
	if !bytes.Equal(e.blobs.files[ev.FileRef], tampered) || e.repo.items[ev.ID].ContentHash != domain.ContentHashOf([]byte("original")) {
		t.Fatal("the sweep must not touch the file or the recorded hash")
	}
	if res.Mismatched != 1 || res.OK != 1 || res.AlertsWritten != 1 {
		t.Fatalf("summary %+v", res)
	}
}

// AC2: a deleted blob is reported as "missing".
func TestSweepIntegrity_MissingBlobAlertsMissing(t *testing.T) {
	e := newSweepEnv()
	ev := e.put(e.a, []byte("x"), true)
	delete(e.blobs.files, ev.FileRef)

	res, err := e.sweeper(nil).Execute(context.Background())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	got := e.alertsFor(e.a, ev.ID)
	if len(got) != 1 || got[0].After["observed_state"] != IntegrityStateMissing || got[0].After["observed_hash_prefix"] != "" {
		t.Fatalf("alerts %+v", got)
	}
	if res.Missing != 1 || res.Mismatched != 0 {
		t.Fatalf("summary %+v", res)
	}
}

// AC4: one alert per sweep, never two in one, across page boundaries.
func TestSweepIntegrity_OneAlertPerEvidencePerSweep(t *testing.T) {
	e := newSweepEnv()
	var bad []*domain.Evidence
	for i := 0; i < 5; i++ { // page size 2: three pages
		ev := e.put(e.a, []byte{byte(i)}, true)
		e.blobs.files[ev.FileRef] = []byte("changed")
		bad = append(bad, ev)
	}
	uc := e.sweeper(nil)
	for run := 1; run <= 2; run++ {
		if _, err := uc.Execute(context.Background()); err != nil {
			t.Fatalf("sweep %d: %v", run, err)
		}
		for _, ev := range bad {
			if n := len(e.alertsFor(e.a, ev.ID)); n != run {
				t.Fatalf("after sweep %d evidence %s has %d alerts", run, ev.ID, n)
			}
		}
	}
}

// AC5: tenant A's alert lands in A's trail only.
func TestSweepIntegrity_AlertStaysInItsTenant(t *testing.T) {
	e := newSweepEnv()
	evA := e.put(e.a, []byte("a"), true)
	e.put(e.b, []byte("b"), true)
	e.blobs.files[evA.FileRef] = []byte("a'")

	if _, err := e.sweeper(nil).Execute(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(e.audit.events) != 1 || e.audit.events[0].TenantID != e.a {
		t.Fatalf("events %+v", e.audit.events)
	}
	for _, ev := range e.audit.events {
		if ev.TenantID == e.b {
			t.Fatal("tenant B received tenant A's alert")
		}
	}
}

// NotFound: evidence deleted after the listing raises nothing.
func TestSweepIntegrity_NotFound_DeletedDuringTheSweepIsNotAnAlert(t *testing.T) {
	e := newSweepEnv()
	ev := e.put(e.a, []byte("x"), true)
	delete(e.blobs.files, ev.FileRef)                                                        // the delete removed the blob...
	store := &hookStore{fakeRepo: e.repo, afterList: func() { delete(e.repo.items, ev.ID) }} // ...and the row

	res, err := e.sweeper(store).Execute(context.Background())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(e.audit.events) != 0 || res.Missing != 0 {
		t.Fatalf("a deleted evidence is not tampering: %+v %d", res, len(e.audit.events))
	}
}

// A file replaced (new ref and hash) after the listing is not an alert either.
func TestSweepIntegrity_ReplacedDuringTheSweepIsNotAnAlert(t *testing.T) {
	e := newSweepEnv()
	ev := e.put(e.a, []byte("x"), true)
	e.blobs.files[ev.FileRef] = []byte("y")
	store := &hookStore{fakeRepo: e.repo, afterList: func() {
		cp := *e.repo.items[ev.ID]
		cp.FileRef, cp.ContentHash = "new/ref", domain.ContentHashOf([]byte("y"))
		e.repo.items[ev.ID] = &cp
	}}
	if _, err := e.sweeper(store).Execute(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(e.audit.events) != 0 {
		t.Fatalf("got %d alerts", len(e.audit.events))
	}
}

// Unauthorized: a row carrying another tenant's id is never checked or alerted
// under the tenant being swept, and the nil tenant is never swept.
func TestSweepIntegrity_Unauthorized_ForeignRowIsNeverCheckedUnderAnotherTenant(t *testing.T) {
	e := newSweepEnv()
	foreign := e.put(e.b, []byte("b"), true)
	e.blobs.files[foreign.FileRef] = []byte("b'")
	leaky := &leakyStore{fakeRepo: e.repo, leak: *foreign}

	uc := NewSweepIntegrityUseCase(leaky, staticTenants{uuid.Nil, e.a}, e.blobs, e.audit).WithPause(0)
	res, err := uc.Execute(context.Background())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(e.audit.events) != 0 || res.Checked != 0 || res.Tenants != 1 {
		t.Fatalf("a foreign row must be skipped: %+v, %d alerts", res, len(e.audit.events))
	}
	for _, tid := range leaky.asked {
		if tid == uuid.Nil {
			t.Fatal("the nil tenant must never be queried")
		}
	}
}

// leakyStore simulates a broken repository that returns another tenant's row.
type leakyStore struct {
	*fakeRepo
	leak  domain.Evidence
	asked []uuid.UUID
}

func (l *leakyStore) ListFilesForIntegrity(_ context.Context, tenantID, after uuid.UUID, _ int) ([]domain.Evidence, error) {
	l.asked = append(l.asked, tenantID)
	if after != uuid.Nil {
		return nil, nil
	}
	return []domain.Evidence{l.leak}, nil
}

// AC7 (use-case half): storage unreachable stops the sweep as incomplete and
// writes no alert.
func TestSweepIntegrity_StorageUnreachableIsIncompleteAndSilent(t *testing.T) {
	e := newSweepEnv()
	for i := 0; i < 8; i++ {
		e.put(e.a, []byte{byte(i)}, true)
	}
	e.blobs.openErr = errors.New("input/output error")

	res, err := e.sweeper(nil).Execute(context.Background())
	if !errors.Is(err, ErrIntegritySweepIncomplete) {
		t.Fatalf("want incomplete, got %v", err)
	}
	if len(e.audit.events) != 0 {
		t.Fatal("a transient storage error must never raise an alert")
	}
	if res.Errors != defaultMaxConsecutiveErrors || e.blobs.opened != defaultMaxConsecutiveErrors {
		t.Fatalf("must stop after %d consecutive failures: %+v opened=%d", defaultMaxConsecutiveErrors, res, e.blobs.opened)
	}
}

func TestSweepIntegrity_WithoutAuditSinkIsIncomplete(t *testing.T) {
	e := newSweepEnv()
	e.put(e.a, []byte("x"), true)
	_, err := NewSweepIntegrityUseCase(e.repo, staticTenants{e.a}, e.blobs, nil).Execute(context.Background())
	if !errors.Is(err, ErrIntegritySweepIncomplete) || e.blobs.opened != 0 {
		t.Fatalf("err=%v opened=%d", err, e.blobs.opened)
	}
}

func TestSweepIntegrity_CancelledSweepIsIncomplete(t *testing.T) {
	e := newSweepEnv()
	e.put(e.a, []byte("x"), true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := e.sweeper(nil).Execute(ctx)
	if !errors.Is(err, ErrIntegritySweepIncomplete) {
		t.Fatalf("err=%v", err)
	}
}

func TestSweepIntegrity_ReportsDuration(t *testing.T) {
	e := newSweepEnv()
	start := time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC)
	calls := 0
	clock := func() time.Time { calls++; return start.Add(time.Duration(calls) * time.Second) }
	res, err := e.sweeper(nil).WithClock(clock).Execute(context.Background())
	if err != nil || res.Duration <= 0 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// Devsecops #1628: altering a file and then making it unreadable (chmod 000, a
// directory or a pipe in its place) is a finding, not a transient error.
func TestSweepIntegrity_UnreadableBlobIsAFinding(t *testing.T) {
	e := newSweepEnv()
	ev := e.put(e.a, []byte("x"), true)
	e.blobs.errFor = map[string]error{ev.FileRef: storage.ErrUnreadable}

	res, err := e.sweeper(nil).Execute(context.Background())
	if err != nil {
		t.Fatalf("an unreadable file is a verdict, the sweep is complete: %v", err)
	}
	got := e.alertsFor(e.a, ev.ID)
	if len(got) != 1 || got[0].After["observed_state"] != IntegrityStateUnreadable {
		t.Fatalf("alerts %+v", got)
	}
	if res.Unreadable != 1 || res.Errors != 0 || res.Checked != 1 {
		t.Fatalf("summary %+v", res)
	}
}

// Devsecops #1628: a run of failing files in one tenant stops that tenant only;
// a tenant visited after it is still checked.
func TestSweepIntegrity_FailingTenantDoesNotStarveTheNextOne(t *testing.T) {
	e := newSweepEnv()
	e.blobs.errFor = map[string]error{}
	for i := 0; i < defaultMaxConsecutiveErrors+3; i++ {
		ev := e.put(e.a, []byte{byte(i)}, true)
		e.blobs.errFor[ev.FileRef] = errors.New("input/output error")
	}
	evB := e.put(e.b, []byte("b"), true)
	e.blobs.files[evB.FileRef] = []byte("b'")

	res, err := e.sweeper(nil).Execute(context.Background())
	if !errors.Is(err, ErrIntegritySweepIncomplete) {
		t.Fatalf("tenant A was not fully checked, the sweep is incomplete: %v", err)
	}
	if len(e.alertsFor(e.b, evB.ID)) != 1 {
		t.Fatal("tenant B must still be swept and alerted")
	}
	if res.Errors != defaultMaxConsecutiveErrors || len(e.alertsFor(e.a, uuid.Nil)) != 0 {
		t.Fatalf("summary %+v", res)
	}
}
