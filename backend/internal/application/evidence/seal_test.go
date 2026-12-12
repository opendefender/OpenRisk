// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package evidence

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/opendefender/openrisk/internal/domain"
)

// The seal (#1627, D-142). Which audits seal is SQL, pinned in the repository
// tests; these pin what the use cases do with a seal once the repository
// reports one.

// sealed files evidence linked to c1 and c2, with c1's link held by an audit.
func sealed(t *testing.T, f *fixture) (*domain.Evidence, uuid.UUID) {
	t.Helper()
	ev, err := f.svc.Create(context.Background(), f.tenant, CreateInput{
		Title: "Access review Q3", Description: "signed", Filename: "review.txt",
		Content: strings.NewReader("reviewed by the CISO"), ControlIDs: []uuid.UUID{f.c1, f.c2},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	audit := uuid.New()
	f.repo.seals = []domain.EvidenceSeal{{EvidenceID: ev.ID, ControlID: f.c1, AuditID: audit}}
	return ev, audit
}

func requireSealed(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("want ErrConflict, got %v", err)
	}
	if got := domain.ReasonFromError(err); got != domain.ReasonEvidenceSealed {
		t.Fatalf("want reason %q, got %q", domain.ReasonEvidenceSealed, got)
	}
	if !strings.Contains(domain.MessageFromError(err), "new version") {
		t.Fatalf("the message must say how to replace sealed proof: %q", domain.MessageFromError(err))
	}
}

// Criterion 1: the delete is refused, the row and the file stay.
func TestDeleteSealed_Conflict(t *testing.T) {
	f := setup(t)
	ev, _ := sealed(t, f)

	requireSealed(t, f.svc.Delete(context.Background(), f.tenant, ev.ID))
	if _, err := f.svc.Get(context.Background(), f.tenant, ev.ID); err != nil {
		t.Fatalf("the row must remain: %v", err)
	}
	if len(f.store.deleted) != 0 || len(f.store.saved) != 1 {
		t.Fatalf("the file must remain: deleted=%v", f.store.deleted)
	}
}

// Criterion 3, from the use case's side: no seal, the delete goes through.
func TestDeleteUnsealed_Success(t *testing.T) {
	f := setup(t)
	ev, _ := sealed(t, f)
	f.repo.seals = nil

	if err := f.svc.Delete(context.Background(), f.tenant, ev.ID); err != nil {
		t.Fatalf("unsealed evidence must delete: %v", err)
	}
}

func TestDeleteSealed_NotFound(t *testing.T) {
	f := setup(t)
	err := f.svc.Delete(context.Background(), f.tenant, uuid.New())
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

// Another tenant learns nothing about the seal: it gets not found, never the
// conflict that would confirm the artifact exists and is under audit.
func TestDeleteSealed_Unauthorized_OtherTenant(t *testing.T) {
	f := setup(t)
	ev, _ := sealed(t, f)

	err := f.svc.Delete(context.Background(), f.other, ev.ID)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("another tenant must get not found, got %v", err)
	}
	if _, err := f.svc.Get(context.Background(), f.tenant, ev.ID); err != nil {
		t.Fatalf("the row must remain: %v", err)
	}
}

// Criterion 2: every frozen field is refused, one at a time.
func TestUpdateSealed_ConflictOnEveryFrozenField(t *testing.T) {
	later := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	text := "changed"
	evType := string(domain.EvidenceTypeLog)
	validUntil := &later
	cases := map[string]UpdateInput{
		"title":         {Title: &text},
		"type":          {Type: &evType},
		"description":   {Description: &text},
		"external_url":  {ExternalURL: &text},
		"source_detail": {SourceDetail: &text},
		"collected_at":  {CollectedAt: evAt(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC))},
		"valid_until":   {ValidUntil: &validUntil},
		"observed_from": {ObservedFrom: evAt(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC))},
		"observed_to":   {ObservedTo: evAt(time.Date(2026, 8, 13, 11, 0, 0, 0, time.UTC))},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			ev, _ := sealed(t, f)
			_, err := f.svc.Update(context.Background(), f.tenant, ev.ID, in)
			requireSealed(t, err)
			got, _ := f.svc.Get(context.Background(), f.tenant, ev.ID)
			if got.Title != ev.Title || got.Description != ev.Description || !got.CollectedAt.Equal(ev.CollectedAt) {
				t.Fatalf("a refused update must change nothing: %+v", got)
			}
		})
	}
}

// A form that posts the stored values back changes nothing, so it saves.
func TestUpdateSealed_SuccessWhenNothingMoves(t *testing.T) {
	f := setup(t)
	ev, _ := sealed(t, f)
	title, desc, collected := ev.Title, ev.Description, ev.CollectedAt

	if _, err := f.svc.Update(context.Background(), f.tenant, ev.ID, UpdateInput{
		Title: &title, Description: &desc, CollectedAt: &collected,
	}); err != nil {
		t.Fatalf("an unchanged re-post must save: %v", err)
	}
}

func TestUpdateSealed_NotFound(t *testing.T) {
	f := setup(t)
	text := "x"
	_, err := f.svc.Update(context.Background(), f.tenant, uuid.New(), UpdateInput{Title: &text})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestUpdateSealed_Unauthorized_OtherTenant(t *testing.T) {
	f := setup(t)
	ev, _ := sealed(t, f)
	text := "x"
	_, err := f.svc.Update(context.Background(), f.other, ev.ID, UpdateInput{Title: &text})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("another tenant must get not found, got %v", err)
	}
}

// Criterion 2: the review verdict is the auditor's own act and goes through.
func TestReviewSealed_Success(t *testing.T) {
	f := setup(t)
	ev, _ := sealed(t, f)

	got, err := f.svc.Review(context.Background(), f.tenant, ev.ID, uuid.New(), "rejected", "the signature page is missing")
	if err != nil {
		t.Fatalf("review must stay open on sealed evidence: %v", err)
	}
	if got.Review != domain.EvidenceReviewRejected {
		t.Fatalf("verdict not recorded: %s", got.Review)
	}
}

// Linking to one more control and reading the file stay open.
func TestLinkAndDownloadSealed_Success(t *testing.T) {
	f := setup(t)
	ev, _ := sealed(t, f)
	c3 := uuid.New()
	f.controls.controls[c3] = domain.ComplianceControl{ID: c3, TenantID: f.tenant, FrameworkID: f.fw, ReferenceCode: "A.5.2", Name: "Roles"}

	if _, err := f.svc.Link(context.Background(), f.tenant, ev.ID, []uuid.UUID{c3}, "", uuid.Nil); err != nil {
		t.Fatalf("link must stay open on sealed evidence: %v", err)
	}
	if _, body, _, err := f.svc.Download(context.Background(), f.tenant, uuid.Nil, ev.ID); err != nil {
		t.Fatalf("download must stay open on sealed evidence: %v", err)
	} else {
		_ = body.Close()
	}
}

// Criterion 5: only the sealing link is held.
func TestUnlinkSealed_ConflictOnTheSealingControlOnly(t *testing.T) {
	f := setup(t)
	ev, _ := sealed(t, f)

	requireSealed(t, f.svc.Unlink(context.Background(), f.tenant, ev.ID, f.c1))
	if err := f.svc.Unlink(context.Background(), f.tenant, ev.ID, f.c2); err != nil {
		t.Fatalf("the control no audit covers must unlink: %v", err)
	}
	got, _ := f.svc.Get(context.Background(), f.tenant, ev.ID)
	if len(got.ControlIDs) != 1 || got.ControlIDs[0] != f.c1 {
		t.Fatalf("want only the sealing link left, got %v", got.ControlIDs)
	}
}

func TestUnlinkSealed_NotFound(t *testing.T) {
	f := setup(t)
	err := f.svc.Unlink(context.Background(), f.tenant, uuid.New(), f.c1)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestUnlinkSealed_Unauthorized_OtherTenant(t *testing.T) {
	f := setup(t)
	ev, _ := sealed(t, f)
	err := f.svc.Unlink(context.Background(), f.other, ev.ID, f.c1)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("another tenant must get not found, got %v", err)
	}
}

// The read paths expose the seal and the audit behind it.
func TestReadSealed_ExposesTheSealingAudit(t *testing.T) {
	f := setup(t)
	ev, audit := sealed(t, f)
	other, err := f.svc.Create(context.Background(), f.tenant, CreateInput{Title: "free", Description: "x"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.svc.Get(context.Background(), f.tenant, ev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Sealed || got.SealedByAuditID == nil || *got.SealedByAuditID != audit {
		t.Fatalf("Get must expose the seal: sealed=%v by=%v", got.Sealed, got.SealedByAuditID)
	}
	list, err := f.svc.List(context.Background(), f.tenant, domain.EvidenceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list.Items {
		if it.ID == other.ID && (it.Sealed || it.SealedByAuditID != nil) {
			t.Fatal("unsealed evidence must not read as sealed")
		}
		if it.ID == ev.ID && !it.Sealed {
			t.Fatal("List must expose the seal")
		}
	}
}
