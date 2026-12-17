// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

// Package evidence is the evidence library: reusable proof artifacts, their
// links to controls, their expiry, and the "what am I missing" view.
//
// It sits beside application/compliance rather than inside it because evidence
// outlives any one framework. The same certificate answers ISO, SOC 2 and a
// customer questionnaire; owning it from the compliance package would make it a
// property of whichever framework happened to reference it first.
package evidence

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/pkg/fileupload"
	"github.com/opendefender/openrisk/pkg/storage"
	"github.com/rs/zerolog/log"
)

// ControlLookup is the narrow slice of the compliance repository this package
// needs: enough to check a control belongs to the tenant before linking to it,
// and to label links for display.
//
// A narrow port rather than domain.ComplianceRepository so the library cannot
// quietly grow the ability to mutate the control register.
type ControlLookup interface {
	GetControlByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, asOf time.Time) (*domain.ComplianceControl, error)
	ListControlsByFramework(ctx context.Context, tenantID uuid.UUID, frameworkID uuid.UUID) ([]domain.ComplianceControl, error)
	GetFrameworkByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ComplianceFramework, error)
	ListFrameworks(ctx context.Context, tenantID uuid.UUID) ([]domain.ComplianceFramework, error)
}

// UserLookup resolves actor ids to emails for display. Optional: a nil lookup
// degrades to showing the raw id, never to failing the read.
type UserLookup interface {
	EmailsByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// maxEvidenceServe bounds the bytes Download buffers to re-hash (64 MiB). The
// upload limit is far lower; this caps a blob swapped for a huge file on disk.
const maxEvidenceServe = 64 << 20

// IntegrityAudit is the narrow audit port the evidence library needs: append one
// event to the tenant's audit chain. domain.AuditEventRepository's chain
// implementation satisfies it; the library cannot read the trail through it.
type IntegrityAudit interface {
	Append(ctx context.Context, e *domain.AuditEvent) error
}

// Service is the evidence library's use cases.
//
// One struct rather than a file per verb: these operations share the decoration
// pipeline (derive status, materialise links, resolve actors) and splitting them
// would mean duplicating it five times or inventing a sixth type to hold it.
type Service struct {
	repo     domain.EvidenceRepository
	controls ControlLookup
	storage  storage.Storage
	users    UserLookup
	audit    IntegrityAudit
	// now is injectable so expiry behaviour is testable without sleeping.
	now func() time.Time
}

func NewService(repo domain.EvidenceRepository, controls ControlLookup, store storage.Storage) *Service {
	return &Service{repo: repo, controls: controls, storage: store, now: time.Now}
}

// WithUserLookup is optional and nil-safe.
func (s *Service) WithUserLookup(u UserLookup) *Service {
	if u != nil {
		s.users = u
	}
	return s
}

// WithIntegrityAudit wires the sink that records an integrity alert when a
// download fails its hash check. Optional and nil-safe: without it the content
// is still refused, only the audit entry is missing.
func (s *Service) WithIntegrityAudit(a IntegrityAudit) *Service {
	if a != nil {
		s.audit = a
	}
	return s
}

// WithClock overrides the clock (tests).
func (s *Service) WithClock(f func() time.Time) *Service {
	if f != nil {
		s.now = f
	}
	return s
}

// =============================================================================
// Create
// =============================================================================

// CreateInput describes a new artifact. Content is optional: evidence can be a
// file, or a reference to one held in another system of record.
type CreateInput struct {
	Title        string
	Type         string
	Description  string
	Source       string
	SourceDetail string
	ExternalURL  string

	Filename string
	Content  io.Reader

	CollectedAt *time.Time
	ValidUntil  *time.Time
	Review      string

	// ControlIDs the artifact answers. Every one is checked against the tenant
	// before anything is written.
	ControlIDs []uuid.UUID

	CollectedBy uuid.UUID

	// Record integrity (#554). There is deliberately no hash field: the content
	// hash is computed here from the bytes, never taken from the caller.
	//
	// CollectionMethod empty derives manual_upload on the human path (a source
	// label never implies an automated method). Only manual_upload and
	// attestation are accepted there. CollectorKind/CollectorRef are IGNORED on
	// the human path: they are forced to user / CollectedBy. ObservedFrom/
	// ObservedTo empty default to the collection instant. Signature is base64,
	// stored and never verified.
	CollectionMethod   string
	ObservedFrom       *time.Time
	ObservedTo         *time.Time
	CollectorKind      string
	CollectorRef       string
	Signature          string
	SignatureAlgorithm string

	// serverCollected marks a record collected by a server-side collector. It is
	// unexported on purpose: a handler (another package) cannot set it from
	// request data. No ingest entry point sets it yet; when one exists it is the
	// only place allowed to. A human session (the HTTP path) leaves it false.
	serverCollected bool
}

func (s *Service) Create(ctx context.Context, tenantID uuid.UUID, in CreateInput) (*domain.Evidence, error) {
	if tenantID == uuid.Nil {
		return nil, domain.NewValidationError("tenant is required")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = strings.TrimSpace(in.Filename)
	}
	if title == "" {
		return nil, domain.NewValidationError("a title or a file is required")
	}
	// Evidence that is neither a file, nor a link, nor a written statement is not
	// evidence — it is a row claiming a control is covered by nothing.
	if in.Content == nil && strings.TrimSpace(in.ExternalURL) == "" && strings.TrimSpace(in.Description) == "" {
		return nil, domain.NewValidationError("evidence needs a file, a link, or a description")
	}

	evType, err := domain.ParseEvidenceType(in.Type)
	if err != nil {
		return nil, err
	}
	source, err := domain.ParseEvidenceSource(in.Source)
	if err != nil {
		return nil, err
	}
	review, err := domain.ParseEvidenceReview(in.Review)
	if err != nil {
		return nil, err
	}

	collectedAt := s.now()
	if in.CollectedAt != nil {
		collectedAt = *in.CollectedAt
	}
	if in.ValidUntil != nil && !in.ValidUntil.After(collectedAt) {
		// An expiry at or before collection describes proof that was never valid.
		// Better to refuse than to file something that reads as expired the moment
		// it lands and quietly stops covering anything.
		return nil, domain.NewValidationError("valid_until must be after collected_at")
	}

	// Verify every control BEFORE touching storage: a tenant must never attach
	// proof to a control it cannot see, and a half-written upload is worse than a
	// refused one.
	if err := s.assertControlsOwned(ctx, tenantID, in.ControlIDs); err != nil {
		return nil, err
	}

	ev := &domain.Evidence{
		ID:           uuid.New(),
		TenantID:     tenantID,
		Title:        title,
		Type:         evType,
		Description:  in.Description,
		ExternalURL:  strings.TrimSpace(in.ExternalURL),
		Filename:     in.Filename,
		CollectedAt:  collectedAt,
		ValidUntil:   in.ValidUntil,
		Review:       review,
		Source:       source,
		SourceDetail: in.SourceDetail,

		ObservedFrom:       in.ObservedFrom,
		ObservedTo:         in.ObservedTo,
		CollectorKind:      domain.CollectorKind(strings.TrimSpace(in.CollectorKind)),
		CollectorRef:       strings.TrimSpace(in.CollectorRef),
		Signature:          strings.TrimSpace(in.Signature),
		SignatureAlgorithm: strings.TrimSpace(in.SignatureAlgorithm),
	}
	if in.CollectedBy != uuid.Nil {
		ev.CollectedBy = &in.CollectedBy
		ev.Ownership.OwnerID = &in.CollectedBy
	}
	if m := strings.TrimSpace(in.CollectionMethod); m != "" {
		method, err := domain.ParseCollectionMethod(m)
		if err != nil {
			return nil, err
		}
		ev.CollectionMethod = method
	}
	if !in.serverCollected {
		// Human session: method, collector identity and signature are
		// client-asserted, so they may not claim a machine collected the proof.
		if ev.CollectionMethod.IsAutomated() {
			return nil, domain.NewValidationError("automated_collector and api_pull are reserved for a server-side collector")
		}
		if ev.CollectionMethod == "" {
			ev.CollectionMethod = domain.CollectionManualUpload
		}
		// Collector identity is the authenticated user, whatever the client sent.
		ev.CollectorKind, ev.CollectorRef = "", ""
		if ev.CollectedBy != nil {
			ev.CollectorKind = domain.CollectorUser
			ev.CollectorRef = ev.CollectedBy.String()
		}
	}
	ev.ApplyRecordDefaults()
	if err := ev.ValidateRecord(); err != nil {
		return nil, err
	}

	if in.Content != nil {
		// The type is decided from the bytes, never from the client's filename or
		// Content-Type (#1316). The stored name is server-generated from that type;
		// the client's name survives only in ev.Filename, for display.
		file, err := fileupload.Evidence.Read(in.Content)
		if err != nil {
			return nil, fileValidationError(err)
		}
		// Hashed from the exact bytes handed to storage, before Save.
		ev.ContentHash = domain.ContentHashOf(file.Data)
		ev.HashAlgorithm = domain.HashAlgorithmSHA256
		key, err := s.storage.Save(ctx, tenantID, "evidence"+file.Extension, file.Reader())
		if err != nil {
			return nil, domain.NewInternalError("failed to store evidence file: " + err.Error())
		}
		ev.FileRef = key
	}

	if err := s.repo.Create(ctx, ev); err != nil {
		if ev.FileRef != "" {
			// Never leave an orphaned blob behind a failed row.
			_ = s.storage.Delete(ctx, ev.FileRef)
		}
		return nil, err
	}

	for _, cid := range in.ControlIDs {
		link := &domain.EvidenceControlLink{
			ID: uuid.New(), TenantID: tenantID, EvidenceID: ev.ID, ControlID: cid,
		}
		if in.CollectedBy != uuid.Nil {
			link.LinkedBy = &in.CollectedBy
		}
		if err := s.repo.Link(ctx, link); err != nil {
			return nil, err
		}
	}

	return s.decorateOne(ctx, tenantID, ev)
}

// fileValidationError maps an upload rejection to a typed domain error.
func fileValidationError(err error) error {
	switch {
	case errors.Is(err, fileupload.ErrTooLarge):
		return domain.NewPayloadTooLargeError("The file is larger than 3 MB.")
	case errors.Is(err, fileupload.ErrEmpty):
		return domain.NewValidationError("The file is empty.")
	case errors.Is(err, fileupload.ErrUnsupported):
		return domain.NewValidationError("This file type is not allowed. Attach a PDF, PNG, JPEG, WebP, text or Office (docx, xlsx, pptx) file.")
	default:
		return domain.NewInternalError("failed to read uploaded file: " + err.Error())
	}
}

// =============================================================================
// Read
// =============================================================================

func (s *Service) Get(ctx context.Context, tenantID, id uuid.UUID) (*domain.Evidence, error) {
	ev, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if ev == nil {
		return nil, domain.NewNotFoundError("evidence", id)
	}
	return s.decorateOne(ctx, tenantID, ev)
}

// ListResult is a page of the library.
type ListResult struct {
	Items []domain.Evidence `json:"items"`
	Total int64             `json:"total"`
	// Counts by effective status across the WHOLE filtered set, not just this
	// page — the tabs above a list must not change meaning when you paginate.
	Summary StatusSummary `json:"summary"`
}

// StatusSummary counts artifacts by effective status.
type StatusSummary struct {
	Valid    int `json:"valid"`
	Expiring int `json:"expiring_soon"`
	Expired  int `json:"expired"`
	Rejected int `json:"rejected"`
	Pending  int `json:"pending"`
}

func (s *Service) List(ctx context.Context, tenantID uuid.UUID, f domain.EvidenceFilter) (*ListResult, error) {
	items, total, err := s.repo.List(ctx, tenantID, f)
	if err != nil {
		return nil, err
	}
	if err := s.decorateMany(ctx, tenantID, items); err != nil {
		return nil, err
	}

	// The summary spans the filter, not the page. Counting it means a second read
	// without limit/offset; that is one query against a table sized by a tenant's
	// document count, and it is the difference between tabs that tell the truth
	// and tabs that say "3 expired" because three happened to land on page one.
	summaryFilter := f
	summaryFilter.Limit, summaryFilter.Offset = 0, 0
	all, _, err := s.repo.List(ctx, tenantID, summaryFilter)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var sum StatusSummary
	for i := range all {
		// A replaced version is on record, not in play (#1626): it would
		// otherwise inflate the expired and expiring tabs once its file was corrected.
		if all[i].IsSupersededAt(now) {
			continue
		}
		switch all[i].EffectiveStatus(now) {
		case domain.EvidenceStatusValid:
			sum.Valid++
		case domain.EvidenceStatusExpiring:
			sum.Expiring++
		case domain.EvidenceStatusExpired:
			sum.Expired++
		case domain.EvidenceStatusRejected:
			sum.Rejected++
		case domain.EvidenceStatusPending:
			sum.Pending++
		}
	}

	return &ListResult{Items: items, Total: total, Summary: sum}, nil
}

// ListByControl returns the artifacts attached to one control.
func (s *Service) ListByControl(ctx context.Context, tenantID, controlID uuid.UUID) ([]domain.Evidence, error) {
	control, err := s.controls.GetControlByID(ctx, controlID, tenantID, s.now())
	if err != nil {
		return nil, err
	}
	if control == nil {
		return nil, domain.NewNotFoundError("control", controlID)
	}
	items, err := s.repo.ListByControl(ctx, tenantID, controlID)
	if err != nil {
		return nil, err
	}
	if err := s.decorateMany(ctx, tenantID, items); err != nil {
		return nil, err
	}
	return items, nil
}

// Download returns the artifact's bytes. The only path to file content: it
// re-verifies tenant ownership on every call rather than trusting a key.
//
// The whole blob is read and re-hashed BEFORE the first byte is handed back. A
// mismatch returns the typed integrity error with no content, and records an
// integrity alert in the tenant's audit chain (the failure to record is logged
// and does not weaken the refusal). verified is true only when the re-hash
// matched; a legacy row with no hash is served with verified == false.
func (s *Service) Download(ctx context.Context, tenantID, actorID, id uuid.UUID) (ev *domain.Evidence, content io.ReadCloser, verified bool, err error) {
	if tenantID == uuid.Nil {
		return nil, nil, false, domain.NewUnauthorizedError("tenant context is required")
	}
	ev, err = s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, nil, false, err
	}
	if ev == nil {
		return nil, nil, false, domain.NewNotFoundError("evidence", id)
	}
	if ev.FileRef == "" {
		// A link or a written statement has no bytes to serve. Saying so is better
		// than a 500 from a storage layer asked for an empty key.
		return nil, nil, false, domain.NewValidationError("this evidence holds no file (it is a link or a statement)")
	}
	handle, err := s.storage.Open(ctx, ev.FileRef)
	if err != nil {
		return nil, nil, false, domain.NewInternalError("evidence file is missing from storage: " + err.Error())
	}
	data, err := io.ReadAll(io.LimitReader(handle, maxEvidenceServe+1))
	_ = handle.Close()
	if err != nil {
		return nil, nil, false, domain.NewInternalError("failed to read evidence file: " + err.Error())
	}

	if int64(len(data)) > maxEvidenceServe {
		return nil, nil, false, domain.NewInternalError("evidence file exceeds the size the server will serve")
	}
	if ev.ContentHash == "" {
		// Legacy row (or one whose hash was blanked): served, flagged unverified.
		return ev, io.NopCloser(bytes.NewReader(data)), false, nil
	}
	observed := domain.ContentHashOf(data)
	if subtle.ConstantTimeCompare([]byte(observed), []byte(ev.ContentHash)) != 1 {
		s.recordIntegrityAlert(ctx, tenantID, actorID, ev, observed)
		return nil, nil, false, domain.NewEvidenceIntegrityError(id)
	}
	return ev, io.NopCloser(bytes.NewReader(data)), true, nil
}

// recordIntegrityAlert appends the alert to the tenant's audit chain. Hashes are
// not secrets; no content, path or credential is written.
func (s *Service) recordIntegrityAlert(ctx context.Context, tenantID, actorID uuid.UUID, ev *domain.Evidence, observed string) {
	if s.audit == nil {
		log.Error().Str("tenant_id", tenantID.String()).Str("evidence_id", ev.ID.String()).
			Msg("evidence integrity mismatch: no audit sink wired")
		return
	}
	prefix := func(h string) string {
		if len(h) > 12 {
			return h[:12]
		}
		return h
	}
	event := &domain.AuditEvent{
		ID:         uuid.New(),
		TenantID:   tenantID,
		Action:     domain.AuditActionIntegrityAlert,
		EntityType: "evidence",
		EntityID:   ev.ID.String(),
		Summary:    "evidence.integrity_alert: stored file does not match its content hash",
		After: domain.JSONMap{
			"expected_hash_prefix": prefix(ev.ContentHash),
			"observed_hash_prefix": prefix(observed),
			"hash_algorithm":       ev.HashAlgorithm,
		},
		Source:    domain.AuditSourceExplicit,
		CreatedAt: s.now().UTC(),
	}
	if actorID != uuid.Nil {
		a := actorID
		event.ActorID = &a
		event.ActorType = domain.AuditActorUser
	} else {
		event.ActorType = domain.AuditActorUnattributed
	}
	// Detached from the request: a client that hangs up must not drop the alert.
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.audit.Append(actx, event); err != nil {
		// The refusal stands; only the record of it is missing, and that is loud.
		log.Error().Err(err).Str("tenant_id", tenantID.String()).Str("evidence_id", ev.ID.String()).
			Msg("evidence integrity alert could not be appended to the audit chain")
	}
}

// =============================================================================
// Update / review / delete
// =============================================================================

// UpdateInput patches metadata. Pointer fields are tri-state: nil means "leave
// alone", which is what keeps a form that does not render a field from silently
// clearing it.
type UpdateInput struct {
	Title       *string
	Type        *string
	Description *string
	ExternalURL *string
	CollectedAt *time.Time
	// ValidUntil is doubly-optional: a nil pointer leaves it, a non-nil pointer to
	// nil clears the expiry.
	ValidUntil   **time.Time
	SourceDetail *string
	// Observation period (#554). Re-validated against the resulting collected_at.
	ObservedFrom *time.Time
	ObservedTo   *time.Time
}

func (s *Service) Update(ctx context.Context, tenantID, id uuid.UUID, in UpdateInput) (*domain.Evidence, error) {
	ev, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if ev == nil {
		return nil, domain.NewNotFoundError("evidence", id)
	}
	before := *ev

	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" {
			return nil, domain.NewValidationError("title cannot be empty")
		}
		ev.Title = t
	}
	if in.Type != nil {
		t, err := domain.ParseEvidenceType(*in.Type)
		if err != nil {
			return nil, err
		}
		ev.Type = t
	}
	if in.Description != nil {
		ev.Description = *in.Description
	}
	if in.ExternalURL != nil {
		ev.ExternalURL = strings.TrimSpace(*in.ExternalURL)
	}
	if in.SourceDetail != nil {
		ev.SourceDetail = *in.SourceDetail
	}
	if in.CollectedAt != nil {
		ev.CollectedAt = *in.CollectedAt
	}
	if in.ValidUntil != nil {
		ev.ValidUntil = *in.ValidUntil
	}
	if ev.ValidUntil != nil && !ev.ValidUntil.After(ev.CollectedAt) {
		return nil, domain.NewValidationError("valid_until must be after collected_at")
	}
	if in.ObservedFrom != nil {
		ev.ObservedFrom = in.ObservedFrom
	}
	if in.ObservedTo != nil {
		ev.ObservedTo = in.ObservedTo
	}
	// Compared before the legacy default below, which is not the caller's edit.
	if sealedFieldsChanged(&before, ev) {
		if err := s.refuseIfSealed(ctx, tenantID, id, nil); err != nil {
			return nil, err
		}
	}
	// A legacy row read back before the backfill has no period: the point-in-time
	// default applies, then the ordering is checked against the (possibly moved)
	// collected_at.
	if ev.ObservedFrom == nil && ev.ObservedTo == nil {
		ev.ObservedFrom, ev.ObservedTo = domain.PointInTime(ev.CollectedAt)
	}
	if err := ev.ValidateObservation(); err != nil {
		return nil, err
	}

	if err := s.repo.Update(ctx, ev); err != nil {
		return nil, err
	}
	return s.decorateOne(ctx, tenantID, ev)
}

// Review records a human verdict. Rejecting requires a reason, because a
// rejection with no reason is an artifact nobody can fix.
func (s *Service) Review(ctx context.Context, tenantID, id, reviewer uuid.UUID, verdict, note string) (*domain.Evidence, error) {
	r, err := domain.ParseEvidenceReview(verdict)
	if err != nil {
		return nil, err
	}
	if r == domain.EvidenceReviewRejected && strings.TrimSpace(note) == "" {
		return nil, domain.NewValidationError("a rejection must say why")
	}

	ev, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if ev == nil {
		return nil, domain.NewNotFoundError("evidence", id)
	}

	now := s.now()
	ev.Review = r
	ev.ReviewNote = note
	ev.ReviewedAt = &now
	if reviewer != uuid.Nil {
		ev.ReviewedBy = &reviewer
	}
	if err := s.repo.Update(ctx, ev); err != nil {
		return nil, err
	}
	return s.decorateOne(ctx, tenantID, ev)
}

// Delete removes the artifact, its links and its bytes.
func (s *Service) Delete(ctx context.Context, tenantID, id uuid.UUID) error {
	ev, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if ev == nil {
		return domain.NewNotFoundError("evidence", id)
	}
	if err := s.refuseIfSealed(ctx, tenantID, id, nil); err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, tenantID, id); err != nil {
		return err
	}
	if ev.FileRef != "" {
		// Best-effort: the row is gone, and a blob that outlives it is a storage
		// cost, not a correctness problem. Failing the request here would tell the
		// user the delete did not happen when it did.
		_ = s.storage.Delete(ctx, ev.FileRef)
	}
	return nil
}

// =============================================================================
// Versions (#1626)
// =============================================================================

// ReplaceFileInput is a corrected file for an existing evidence.
type ReplaceFileInput struct {
	Filename string
	Content  io.Reader
	Actor    uuid.UUID
}

// ReplaceFile files a new version of an evidence: a new row that copies the
// title, type, description, external link, expiry (when still in the future)
// and ownership of the current version and its control links, with the new
// file's own SHA-256 and the replacement instant as its collection date. The
// review verdict and source are those of a fresh human upload (accepted,
// manual): a verdict on the old file says nothing about the new one. The one
// exception is a rejected old version: its replacement starts pending (D-149).
//
// The old version keeps its row, file, hash and links; it is only marked
// superseded, in the same transaction that creates the new row, and from then
// on it no longer covers a control. Only the current version can be replaced:
// replacing a superseded one is ErrConflict. A rejected file or a failed
// storage write leaves the old version untouched; a failed row write deletes
// the blob it had just stored, so no orphan remains.
func (s *Service) ReplaceFile(ctx context.Context, tenantID, id uuid.UUID, in ReplaceFileInput) (*domain.Evidence, error) {
	if tenantID == uuid.Nil {
		return nil, domain.NewUnauthorizedError("tenant context is required")
	}
	if in.Content == nil {
		return nil, domain.NewValidationError("a file is required")
	}
	prev, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if prev == nil {
		return nil, domain.NewNotFoundError("evidence", id)
	}
	if prev.SupersededAt != nil {
		return nil, domain.NewEvidenceSupersededError(id)
	}

	// The bytes are validated and hashed before anything is written (#1316, #554).
	file, err := fileupload.Evidence.Read(in.Content)
	if err != nil {
		return nil, fileValidationError(err)
	}

	now := s.now()
	next := &domain.Evidence{
		ID:          uuid.New(),
		TenantID:    tenantID,
		Title:       prev.Title,
		Type:        prev.Type,
		Description: prev.Description,
		ExternalURL: prev.ExternalURL,
		Filename:    strings.TrimSpace(in.Filename),
		CollectedAt: now,
		ValidUntil:  prev.ValidUntil,
		// The verdict on the old file is not a verdict on this one: the new file
		// takes the default of any human upload (POST /evidence), and a person
		// uploading is a manual source whatever produced the old version.
		Review:    domain.EvidenceReviewAccepted,
		Source:    domain.EvidenceSourceManual,
		Ownership: prev.Ownership,

		ContentHash:   domain.ContentHashOf(file.Data),
		HashAlgorithm: domain.HashAlgorithmSHA256,
		// A file a person uploads is a manual upload, whatever the old version was.
		CollectionMethod: domain.CollectionManualUpload,
	}
	if next.Filename == "" {
		next.Filename = prev.Filename
	}
	if prev.Review == domain.EvidenceReviewRejected {
		// D-149: a reviewer's rejection is not undone by an upload. The new file
		// waits for a review, so it covers nothing until someone accepts it.
		next.Review = domain.EvidenceReviewPending
	}
	if next.ValidUntil != nil && !next.ValidUntil.After(now) {
		// The old expiry has passed: the new file starts with none rather than
		// being filed already expired. The owner sets one with PATCH.
		next.ValidUntil = nil
	}
	if in.Actor != uuid.Nil {
		actor := in.Actor
		next.CollectedBy = &actor
		next.CollectorKind = domain.CollectorUser
		next.CollectorRef = actor.String()
	}
	next.ApplyRecordDefaults()
	if err := next.ValidateRecord(); err != nil {
		return nil, err
	}

	key, err := s.storage.Save(ctx, tenantID, "evidence"+file.Extension, file.Reader())
	if err != nil {
		return nil, domain.NewInternalError("failed to store evidence file: " + err.Error())
	}
	next.FileRef = key

	var linkedBy *uuid.UUID
	if in.Actor != uuid.Nil {
		actor := in.Actor
		linkedBy = &actor
	}
	if err := s.repo.CreateVersion(ctx, prev, next, linkedBy, now); err != nil {
		// Never leave an orphaned blob behind a version that was not recorded.
		// The cleanup outlives a cancelled request: a client that hung up is the
		// likeliest reason the write failed.
		if delErr := s.storage.Delete(context.WithoutCancel(ctx), key); delErr != nil {
			log.Error().Err(delErr).Str("tenant_id", tenantID.String()).Str("evidence_id", next.ID.String()).
				Msg("evidence version: failed to delete the blob of an unrecorded version")
		}
		return nil, err
	}
	return s.decorateOne(ctx, tenantID, next)
}

// Versions returns every live version of the chain the evidence belongs to,
// oldest first, decorated like any other read (hash, collection date,
// uploader, superseded_at). Another tenant's id is ErrNotFound.
func (s *Service) Versions(ctx context.Context, tenantID, id uuid.UUID) ([]domain.Evidence, error) {
	if tenantID == uuid.Nil {
		return nil, domain.NewUnauthorizedError("tenant context is required")
	}
	items, err := s.repo.ListVersions(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, domain.NewNotFoundError("evidence", id)
	}
	if err := s.decorateMany(ctx, tenantID, items); err != nil {
		return nil, err
	}
	return items, nil
}

// =============================================================================
// Linking
// =============================================================================

// Link attaches an existing artifact to controls — the reuse path. This is the
// operation that turns a document store into a library: proving a second
// framework's control costs one click, not one re-upload.
func (s *Service) Link(ctx context.Context, tenantID, evidenceID uuid.UUID, controlIDs []uuid.UUID, note string, actor uuid.UUID) (*domain.Evidence, error) {
	ev, err := s.repo.GetByID(ctx, tenantID, evidenceID)
	if err != nil {
		return nil, err
	}
	if ev == nil {
		return nil, domain.NewNotFoundError("evidence", evidenceID)
	}
	if len(controlIDs) == 0 {
		return nil, domain.NewValidationError("at least one control is required")
	}
	if err := s.assertControlsOwned(ctx, tenantID, controlIDs); err != nil {
		return nil, err
	}
	for _, cid := range controlIDs {
		link := &domain.EvidenceControlLink{
			ID: uuid.New(), TenantID: tenantID, EvidenceID: evidenceID, ControlID: cid, Note: note,
		}
		if actor != uuid.Nil {
			link.LinkedBy = &actor
		}
		if err := s.repo.Link(ctx, link); err != nil {
			return nil, err
		}
	}
	return s.decorateOne(ctx, tenantID, ev)
}

func (s *Service) Unlink(ctx context.Context, tenantID, evidenceID, controlID uuid.UUID) error {
	ev, err := s.repo.GetByID(ctx, tenantID, evidenceID)
	if err != nil {
		return err
	}
	if ev == nil {
		return domain.NewNotFoundError("evidence", evidenceID)
	}
	// Only the sealing link is held: unlinking a control no audit covers is
	// ordinary clean-up.
	if err := s.refuseIfSealed(ctx, tenantID, evidenceID, &controlID); err != nil {
		return err
	}
	return s.repo.Unlink(ctx, tenantID, evidenceID, controlID)
}

// =============================================================================
// Seal (D-148)
// =============================================================================

// refuseIfSealed returns the evidence_sealed conflict when an audit relies on
// the artifact, or, with controlID set, on its link to that control.
//
// Review, Link and Download never call it: the verdict is the auditor's own
// act, and adding a control or reading the file changes nothing the audit saw.
func (s *Service) refuseIfSealed(ctx context.Context, tenantID, evidenceID uuid.UUID, controlID *uuid.UUID) error {
	seals, err := s.repo.ListSeals(ctx, tenantID, []uuid.UUID{evidenceID})
	if err != nil {
		return err
	}
	for _, seal := range seals {
		if controlID == nil || seal.ControlID == *controlID {
			return domain.NewEvidenceSealedError(evidenceID, seal.AuditID)
		}
	}
	return nil
}

// sealedFieldsChanged reports whether an update moves any field the seal
// freezes. Re-sending the stored value is not a change, so a form that posts
// every field back unchanged still saves on sealed proof.
func sealedFieldsChanged(a, b *domain.Evidence) bool {
	return a.Title != b.Title ||
		a.Type != b.Type ||
		a.Description != b.Description ||
		a.ExternalURL != b.ExternalURL ||
		a.SourceDetail != b.SourceDetail ||
		!a.CollectedAt.Equal(b.CollectedAt) ||
		!sameInstant(a.ValidUntil, b.ValidUntil) ||
		!sameInstant(a.ObservedFrom, b.ObservedFrom) ||
		!sameInstant(a.ObservedTo, b.ObservedTo)
}

func sameInstant(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// assertControlsOwned refuses the whole operation if any control is not the
// tenant's. All-or-nothing: a partial link would leave the user believing they
// attached proof to controls they did not.
func (s *Service) assertControlsOwned(ctx context.Context, tenantID uuid.UUID, ids []uuid.UUID) error {
	now := s.now()
	for _, cid := range ids {
		if cid == uuid.Nil {
			return domain.NewValidationError("invalid control id")
		}
		c, err := s.controls.GetControlByID(ctx, cid, tenantID, now)
		if err != nil {
			return err
		}
		if c == nil {
			return domain.NewNotFoundError("control", cid)
		}
	}
	return nil
}

// =============================================================================
// Decoration
// =============================================================================

func (s *Service) decorateOne(ctx context.Context, tenantID uuid.UUID, ev *domain.Evidence) (*domain.Evidence, error) {
	items := []domain.Evidence{*ev}
	if err := s.decorateMany(ctx, tenantID, items); err != nil {
		return nil, err
	}
	return &items[0], nil
}

// decorateMany fills status, links and actor emails for a page of artifacts in a
// bounded number of queries: one for links, one for the controls they name, one
// for the actors. Never one per row.
func (s *Service) decorateMany(ctx context.Context, tenantID uuid.UUID, items []domain.Evidence) error {
	now := s.now()
	if len(items) == 0 {
		return nil
	}

	ids := make([]uuid.UUID, 0, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
	}
	links, err := s.repo.ListLinks(ctx, tenantID, ids)
	if err != nil {
		return err
	}
	seals, err := s.repo.ListSeals(ctx, tenantID, ids)
	if err != nil {
		return err
	}
	sealedBy := make(map[uuid.UUID]uuid.UUID, len(seals))
	for _, seal := range seals {
		if _, ok := sealedBy[seal.EvidenceID]; !ok {
			sealedBy[seal.EvidenceID] = seal.AuditID
		}
	}

	byEvidence := make(map[uuid.UUID][]uuid.UUID, len(items))
	controlIDs := make(map[uuid.UUID]bool)
	for _, l := range links {
		byEvidence[l.EvidenceID] = append(byEvidence[l.EvidenceID], l.ControlID)
		controlIDs[l.ControlID] = true
	}

	// Label the linked controls. Resolved through the control lookup one id at a
	// time, but only for the DISTINCT controls this page references — a page of
	// twenty artifacts sharing three controls costs three lookups, not sixty.
	refs := make(map[uuid.UUID]domain.EvidenceControlRef, len(controlIDs))
	frameworkNames := map[uuid.UUID]string{}
	for cid := range controlIDs {
		c, err := s.controls.GetControlByID(ctx, cid, tenantID, now)
		if err != nil || c == nil {
			// A link to a control that has since been deleted: skip the label rather
			// than fail the read. The link is cleaned up when the control's framework
			// is deleted; until then the artifact is still perfectly readable.
			continue
		}
		fwName, ok := frameworkNames[c.FrameworkID]
		if !ok {
			if fw, err := s.controls.GetFrameworkByID(ctx, c.FrameworkID, tenantID); err == nil && fw != nil {
				fwName = fw.Name
			}
			frameworkNames[c.FrameworkID] = fwName
		}
		refs[cid] = domain.EvidenceControlRef{
			ControlID: c.ID, ReferenceCode: c.ReferenceCode, Name: c.Name,
			FrameworkID: c.FrameworkID, FrameworkName: fwName,
		}
	}

	actorIDs := make([]uuid.UUID, 0, len(items))
	for i := range items {
		if items[i].CollectedBy != nil {
			actorIDs = append(actorIDs, *items[i].CollectedBy)
		}
	}
	emails := map[uuid.UUID]string{}
	if s.users != nil && len(actorIDs) > 0 {
		if m, err := s.users.EmailsByIDs(ctx, actorIDs); err == nil {
			emails = m
		}
		// A failed lookup degrades to the raw id. Being unable to name the person
		// is not a reason to refuse to show the proof.
	}

	for i := range items {
		ev := &items[i]
		ev.ControlIDs = byEvidence[ev.ID]
		if ev.ControlIDs == nil {
			ev.ControlIDs = []uuid.UUID{}
		}
		ev.Controls = make([]domain.EvidenceControlRef, 0, len(ev.ControlIDs))
		for _, cid := range ev.ControlIDs {
			if r, ok := refs[cid]; ok {
				ev.Controls = append(ev.Controls, r)
			}
		}
		if ev.CollectedBy != nil {
			ev.CollectedByEmail = emails[*ev.CollectedBy]
		}
		if auditID, ok := sealedBy[ev.ID]; ok {
			ev.Sealed, ev.SealedByAuditID = true, &auditID
		}
		ev.Decorate(now)
	}
	return nil
}
