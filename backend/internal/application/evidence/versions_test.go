// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package evidence

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/opendefender/openrisk/internal/domain"
)

// versionStorage gives every Save its own key, as the real storage does, so a
// replaced file and its replacement are two blobs. fail makes the next Save
// fail.
type versionStorage struct {
	*fakeStorage
	n    int
	fail error
}

func (s *versionStorage) Save(_ context.Context, tenantID uuid.UUID, filename string, content io.Reader) (string, error) {
	if s.fail != nil {
		return "", s.fail
	}
	s.n++
	b, _ := io.ReadAll(content)
	key := fmt.Sprintf("%s/%d-%s", tenantID, s.n, filename)
	s.saved[key] = b
	return key, nil
}

var pdfSampleV2 = []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n% corrected\n")

func setupVersions(t *testing.T) (*fixture, *versionStorage) {
	t.Helper()
	f := setup(t)
	vs := &versionStorage{fakeStorage: f.store}
	f.svc = NewService(f.repo, f.controls, vs).WithClock(func() time.Time { return f.now })
	return f, vs
}

func createWithFile(t *testing.T, f *fixture, content []byte) *domain.Evidence {
	t.Helper()
	ev, err := f.svc.Create(context.Background(), f.tenant, CreateInput{
		Title: "Access review", Type: "document", Description: "Q3 access review",
		Filename: "review.pdf", Content: bytes.NewReader(content),
		ControlIDs: []uuid.UUID{f.c1, f.c2}, CollectedBy: uuid.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func download(t *testing.T, f *fixture, id uuid.UUID) []byte {
	t.Helper()
	_, rc, verified, err := f.svc.Download(context.Background(), f.tenant, uuid.Nil, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if !verified {
		t.Fatal("the file must download verified against its own hash")
	}
	b, _ := io.ReadAll(rc)
	return b
}

// AC1: a new row that copies the metadata and the links, its own hash, and the
// old row superseded with its file still downloadable under its original hash.
func TestReplaceFile_Success(t *testing.T) {
	f, _ := setupVersions(t)
	ctx := context.Background()
	e1 := createWithFile(t, f, pdfSample)
	actor := uuid.New()

	e2, err := f.svc.ReplaceFile(ctx, f.tenant, e1.ID, ReplaceFileInput{Filename: "review-v2.pdf", Content: bytes.NewReader(pdfSampleV2), Actor: actor})
	if err != nil {
		t.Fatal(err)
	}
	if e2.ID == e1.ID || e2.SupersedesID == nil || *e2.SupersedesID != e1.ID {
		t.Fatalf("E2 must be a new row with supersedes_id = E1, got %+v", e2.SupersedesID)
	}
	if e2.ContentHash == "" || e2.ContentHash == e1.ContentHash || e2.ContentHash != domain.ContentHashOf(pdfSampleV2) {
		t.Fatalf("E2 must carry the SHA-256 of its own bytes, got %q (E1 %q)", e2.ContentHash, e1.ContentHash)
	}
	if e2.Title != e1.Title || e2.Type != e1.Type || e2.Description != e1.Description {
		t.Fatal("title, type and description are copied from E1")
	}
	if len(e2.ControlIDs) != 2 {
		t.Fatalf("E2 must carry E1's two control links, got %v", e2.ControlIDs)
	}
	if e2.CollectedBy == nil || *e2.CollectedBy != actor || e2.CollectorRef != actor.String() {
		t.Fatal("E2 is collected by the uploader")
	}
	if e2.SupersededAt != nil {
		t.Fatal("E2 is the current version")
	}

	old, err := f.svc.Get(ctx, f.tenant, e1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.SupersededAt == nil || !old.SupersededAt.Equal(f.now) {
		t.Fatalf("E1 must be superseded at the replacement instant, got %v", old.SupersededAt)
	}
	if old.ContentHash != e1.ContentHash || old.FileRef != e1.FileRef || len(old.ControlIDs) != 2 {
		t.Fatal("E1 keeps its file, hash and links")
	}
	if got := download(t, f, e1.ID); !bytes.Equal(got, pdfSample) {
		t.Fatal("E1's original file must still download")
	}
	if got := download(t, f, e2.ID); !bytes.Equal(got, pdfSampleV2) {
		t.Fatal("E2 downloads the new file")
	}
}

// AC2 at the use-case level: the superseded version stops covering.
func TestReplaceFile_SupersededStopsCovering(t *testing.T) {
	f, _ := setupVersions(t)
	ctx := context.Background()
	e1 := createWithFile(t, f, pdfSample)
	e2, err := f.svc.ReplaceFile(ctx, f.tenant, e1.ID, ReplaceFileInput{Filename: "v2.pdf", Content: bytes.NewReader(pdfSampleV2)})
	if err != nil {
		t.Fatal(err)
	}
	if f.repo.items[e1.ID].Covers(f.now) {
		t.Fatal("E1 is superseded: it must not cover")
	}
	if !f.repo.items[e2.ID].Covers(f.now) {
		t.Fatal("E2 is current: it covers")
	}
	counts, _ := f.repo.CountCoveringByFramework(ctx, f.tenant, f.fw, f.now)
	if counts[f.c1] != 1 || counts[f.c2] != 1 {
		t.Fatalf("each control is covered by E2 only, got %v", counts)
	}
}

// AC3: replacing a superseded version is ErrConflict and writes nothing.
func TestReplaceFile_Conflict_WhenAlreadySuperseded(t *testing.T) {
	f, vs := setupVersions(t)
	ctx := context.Background()
	e1 := createWithFile(t, f, pdfSample)
	if _, err := f.svc.ReplaceFile(ctx, f.tenant, e1.ID, ReplaceFileInput{Filename: "v2.pdf", Content: bytes.NewReader(pdfSampleV2)}); err != nil {
		t.Fatal(err)
	}
	rows, blobs, links := len(f.repo.items), len(vs.saved), len(f.repo.links)

	_, err := f.svc.ReplaceFile(ctx, f.tenant, e1.ID, ReplaceFileInput{Filename: "v3.pdf", Content: bytes.NewReader(pdfSample)})
	if !errors.Is(err, domain.ErrConflict) || domain.HTTPStatusFromError(err) != 409 || domain.ReasonFromError(err) != domain.ReasonEvidenceSuperseded {
		t.Fatalf("want 409 evidence_superseded, got %v", err)
	}
	if len(f.repo.items) != rows || len(vs.saved) != blobs || len(f.repo.links) != links {
		t.Fatal("a refused replacement writes nothing")
	}
}

// A replacement that loses the race inside the repository (the conditional
// UPDATE finds the row already superseded) leaves no orphan blob.
func TestReplaceFile_Conflict_InRepositoryDeletesTheBlob(t *testing.T) {
	f, vs := setupVersions(t)
	e1 := createWithFile(t, f, pdfSample)
	blobs := len(vs.saved)
	f.repo.failNext = domain.NewEvidenceSupersededError(e1.ID)

	_, err := f.svc.ReplaceFile(context.Background(), f.tenant, e1.ID, ReplaceFileInput{Filename: "v2.pdf", Content: bytes.NewReader(pdfSampleV2)})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("want ErrConflict, got %v", err)
	}
	if len(vs.saved) != blobs || len(vs.deleted) != 1 {
		t.Fatalf("the blob stored for the lost replacement must be deleted (saved %d, deleted %v)", len(vs.saved), vs.deleted)
	}
	if f.repo.items[e1.ID].SupersededAt != nil {
		t.Fatal("E1 stays current")
	}
}

// AC4: a rejected file or a failed storage write leaves E1 unchanged, no E2
// row and no blob.
func TestReplaceFile_RejectedFileOrStorageFailure_LeavesNothing(t *testing.T) {
	cases := map[string]struct {
		content []byte
		storErr error
		status  int
	}{
		"wrong type":      {content: []byte("<html><script>alert(1)</script></html>"), status: 400},
		"empty":           {content: nil, status: 400},
		"oversize":        {content: append(append([]byte{}, pdfSample...), make([]byte, 4<<20)...), status: 413},
		"storage failure": {content: pdfSampleV2, storErr: errors.New("disk full"), status: 500},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, vs := setupVersions(t)
			e1 := createWithFile(t, f, pdfSample)
			rows, blobs := len(f.repo.items), len(vs.saved)
			vs.fail = tc.storErr

			_, err := f.svc.ReplaceFile(context.Background(), f.tenant, e1.ID, ReplaceFileInput{Filename: "v2.pdf", Content: bytes.NewReader(tc.content)})
			if err == nil || domain.HTTPStatusFromError(err) != tc.status {
				t.Fatalf("want %d, got %v", tc.status, err)
			}
			if len(f.repo.items) != rows || len(vs.saved) != blobs {
				t.Fatal("no E2 row and no blob may remain")
			}
			if cur := f.repo.items[e1.ID]; cur.SupersededAt != nil || cur.ContentHash != e1.ContentHash {
				t.Fatal("E1 must be unchanged")
			}
		})
	}
}

// AC5: another tenant gets ErrNotFound, and nothing is written.
func TestReplaceFile_NotFound(t *testing.T) {
	f, vs := setupVersions(t)
	e1 := createWithFile(t, f, pdfSample)
	blobs := len(vs.saved)
	for name, tc := range map[string]struct{ tenant, id uuid.UUID }{
		"other tenant": {f.other, e1.ID},
		"unknown id":   {f.tenant, uuid.New()},
	} {
		_, err := f.svc.ReplaceFile(context.Background(), tc.tenant, tc.id, ReplaceFileInput{Filename: "v2.pdf", Content: bytes.NewReader(pdfSampleV2)})
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s: want ErrNotFound, got %v", name, err)
		}
	}
	if len(vs.saved) != blobs || f.repo.items[e1.ID].SupersededAt != nil {
		t.Fatal("a refused replacement writes nothing")
	}
}

func TestReplaceFile_Unauthorized_WithoutTenant(t *testing.T) {
	f, vs := setupVersions(t)
	e1 := createWithFile(t, f, pdfSample)
	blobs := len(vs.saved)
	_, err := f.svc.ReplaceFile(context.Background(), uuid.Nil, e1.ID, ReplaceFileInput{Filename: "v2.pdf", Content: bytes.NewReader(pdfSampleV2)})
	if !errors.Is(err, domain.ErrUnauthorized) || len(vs.saved) != blobs {
		t.Fatalf("a nil tenant is refused before storage, got %v", err)
	}
}

// The new version takes a fresh upload's verdict and source, and an expiry
// already past is not carried onto it.
func TestReplaceFile_FreshVerdictAndNoLapsedExpiry(t *testing.T) {
	f, _ := setupVersions(t)
	ctx := context.Background()
	e1 := createWithFile(t, f, pdfSample)
	if _, err := f.svc.Review(ctx, f.tenant, e1.ID, uuid.New(), "rejected", "wrong quarter"); err != nil {
		t.Fatal(err)
	}
	past := f.now.Add(-time.Hour)
	f.repo.items[e1.ID].ValidUntil = &past

	e2, err := f.svc.ReplaceFile(ctx, f.tenant, e1.ID, ReplaceFileInput{Filename: "v2.pdf", Content: bytes.NewReader(pdfSampleV2)})
	if err != nil {
		t.Fatal(err)
	}
	// D-142: the reviewer's note and identity stay on the old file, but a
	// rejection is not undone by an upload: the new file waits for a review.
	if e2.Review != domain.EvidenceReviewPending || e2.ReviewNote != "" || e2.ReviewedBy != nil {
		t.Fatalf("a replaced rejected file starts pending with no verdict of its own, got %q", e2.Review)
	}
	if f.repo.items[e2.ID].Covers(f.now) {
		t.Fatal("a pending version covers nothing until someone accepts it")
	}
	if e2.ValidUntil != nil {
		t.Fatal("a lapsed expiry is not carried onto the new version")
	}
	if e2.Source != domain.EvidenceSourceManual || e2.CollectionMethod != domain.CollectionManualUpload {
		t.Fatal("a person uploading is a manual source")
	}
}

// AC7: a chain E1 -> E2 -> E3 reads back oldest first, from any of its ids.
func TestVersions_Success(t *testing.T) {
	f, _ := setupVersions(t)
	ctx := context.Background()
	e1 := createWithFile(t, f, pdfSample)
	e2, err := f.svc.ReplaceFile(ctx, f.tenant, e1.ID, ReplaceFileInput{Filename: "v2.pdf", Content: bytes.NewReader(pdfSampleV2)})
	if err != nil {
		t.Fatal(err)
	}
	e3, err := f.svc.ReplaceFile(ctx, f.tenant, e2.ID, ReplaceFileInput{Filename: "v3.txt", Content: strings.NewReader("third version, plain text")})
	if err != nil {
		t.Fatal(err)
	}
	for _, from := range []uuid.UUID{e3.ID, e1.ID, e2.ID} {
		chain, err := f.svc.Versions(ctx, f.tenant, from)
		if err != nil {
			t.Fatal(err)
		}
		if len(chain) != 3 || chain[0].ID != e1.ID || chain[1].ID != e2.ID || chain[2].ID != e3.ID {
			t.Fatalf("want E1, E2, E3 oldest first, got %d entries", len(chain))
		}
		seen := map[string]bool{}
		for _, v := range chain {
			seen[v.ContentHash] = true
		}
		if len(seen) != 3 {
			t.Fatal("each version carries its own hash")
		}
		if chain[0].SupersededAt == nil || chain[1].SupersededAt == nil || chain[2].SupersededAt != nil {
			t.Fatal("only the last version is current")
		}
	}
}

func TestVersions_NotFound(t *testing.T) {
	f, _ := setupVersions(t)
	e1 := createWithFile(t, f, pdfSample)
	if _, err := f.svc.Versions(context.Background(), f.other, e1.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("tenant B must get ErrNotFound for tenant A's chain, got %v", err)
	}
	if _, err := f.svc.Versions(context.Background(), f.tenant, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("an unknown id is ErrNotFound, got %v", err)
	}
}

func TestVersions_Unauthorized_WithoutTenant(t *testing.T) {
	f, _ := setupVersions(t)
	e1 := createWithFile(t, f, pdfSample)
	if _, err := f.svc.Versions(context.Background(), uuid.Nil, e1.ID); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("a nil tenant is refused, got %v", err)
	}
}

// A replaced version stays on record but out of the status tabs: the summary
// counts the current version only.
func TestList_SummarySkipsSupersededVersions(t *testing.T) {
	f, _ := setupVersions(t)
	ctx := context.Background()
	e1 := createWithFile(t, f, pdfSample)
	if _, err := f.svc.ReplaceFile(ctx, f.tenant, e1.ID, ReplaceFileInput{Filename: "v2.pdf", Content: bytes.NewReader(pdfSampleV2)}); err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.List(ctx, f.tenant, domain.EvidenceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary.Valid != 1 {
		t.Fatalf("only the current version is valid in the summary, got %+v", res.Summary)
	}
}

// D-142: replacing an accepted or unreviewed file gives the default of any
// human upload, accepted; only a rejection holds the new file back.
func TestReplaceFile_AcceptedStaysAccepted(t *testing.T) {
	f, _ := setupVersions(t)
	e1 := createWithFile(t, f, pdfSample)
	e2, err := f.svc.ReplaceFile(context.Background(), f.tenant, e1.ID, ReplaceFileInput{Filename: "v2.pdf", Content: bytes.NewReader(pdfSampleV2)})
	if err != nil {
		t.Fatal(err)
	}
	if e2.Review != domain.EvidenceReviewAccepted {
		t.Fatalf("an accepted file is replaced by an accepted one, got %q", e2.Review)
	}
}
