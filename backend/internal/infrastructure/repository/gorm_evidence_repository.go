// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package repository

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/controlchain"
	"github.com/opendefender/openrisk/internal/infrastructure/controlstatus"
	"github.com/opendefender/openrisk/internal/infrastructure/tenantguard"
)

// GormEvidenceRepository implements domain.EvidenceRepository.
//
// ABSOLUTE RULE #2: every query filters by tenant_id. The link table carries its
// own tenant_id as well as the two foreign keys, so a join that reaches through
// it cannot bridge two registers even if a caller passes the wrong id.
type GormEvidenceRepository struct {
	db      *gorm.DB
	custody EvidenceCustodyAppender
}

// EvidenceCustodyAppender writes a custody event and its chained audit entry
// on the caller's transaction. Satisfied by GormEvidenceCustodyRepository.
type EvidenceCustodyAppender interface {
	AppendTx(ctx context.Context, tx *gorm.DB, e *domain.EvidenceCustodyEvent) error
}

func NewGormEvidenceRepository(db *gorm.DB) *GormEvidenceRepository {
	return &GormEvidenceRepository{db: db}
}

// WithCustody makes Create and CreateVersion record the artefact's custody
// (#1450) in the same transaction as the write: an artefact is never stored
// without its ingest event, and a failed custody write rolls the artefact back.
func (r *GormEvidenceRepository) WithCustody(c EvidenceCustodyAppender) *GormEvidenceRepository {
	r.custody = c
	return r
}

func (r *GormEvidenceRepository) Create(ctx context.Context, e *domain.Evidence) error {
	if e.TenantID == uuid.Nil {
		return domain.NewValidationError("tenant_id is required")
	}
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	if r.custody == nil {
		return r.db.WithContext(ctx).Create(e).Error
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(e).Error; err != nil {
			return err
		}
		return r.appendCustody(ctx, tx, e, domain.CustodyIngested, e.CreatedAt, "")
	})
}

func (r *GormEvidenceRepository) Update(ctx context.Context, e *domain.Evidence) error {
	if e.TenantID == uuid.Nil {
		return domain.NewValidationError("tenant_id is required")
	}
	// Scoped by id AND tenant: an update is as much a cross-tenant risk as a read.
	// The column list is an allow-list on purpose: content_hash, hash_algorithm,
	// collection_method, collector_* and signature* are written by Create only,
	// so no metadata edit can rewrite the record's integrity (#554).
	// One transaction with the stale mark (#555): the review verdict, the collection
	// date, the expiry and the file decide whether this proof covers and is fresh.
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.
			Model(&domain.Evidence{}).
			Where("id = ? AND tenant_id = ?", e.ID, e.TenantID).
			Select("title", "type", "description", "file_ref", "filename", "external_url",
				"collected_at", "valid_until", "review", "review_note", "reviewed_by",
				"reviewed_at", "source", "source_detail", "owner_id", "assignee_id",
				"reviewer_id", "observed_from", "observed_to", "updated_at").
			Updates(e)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return domain.NewNotFoundError("evidence", e.ID)
		}
		return controlstatus.MarkEvidence(ctx, tx, e.TenantID, e.ID)
	})
}

func (r *GormEvidenceRepository) GetByID(ctx context.Context, tenantID, id uuid.UUID) (*domain.Evidence, error) {
	var ev domain.Evidence
	err := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		First(&ev).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &ev, nil
}

// List returns a filtered page of the library plus the total matching count (so
// the UI can paginate without a second round trip).
func (r *GormEvidenceRepository) List(ctx context.Context, tenantID uuid.UUID, f domain.EvidenceFilter) ([]domain.Evidence, int64, error) {
	q := r.db.WithContext(ctx).Model(&domain.Evidence{}).Where("evidences.tenant_id = ?", tenantID)

	if f.Type != "" {
		q = q.Where("evidences.type = ?", f.Type)
	}
	if f.Review != "" {
		q = q.Where("evidences.review = ?", f.Review)
	}
	if f.ExpiringBefore != nil {
		q = q.Where("evidences.valid_until IS NOT NULL AND evidences.valid_until < ?", *f.ExpiringBefore)
	}
	if f.Search != "" {
		like := "%" + f.Search + "%"
		q = q.Where("evidences.title ILIKE ? OR evidences.description ILIKE ? OR evidences.filename ILIKE ?", like, like, like)
	}
	// Narrowing by control or framework goes through the link table. A subquery
	// rather than a join keeps the row set free of duplicates when one artifact
	// answers several controls of the same framework — which is the normal case,
	// and would otherwise make the library appear to hold the same file twice.
	if f.ControlID != nil {
		q = q.Where("EXISTS (SELECT 1 FROM evidence_control_links l WHERE l.evidence_id = evidences.id AND l.tenant_id = evidences.tenant_id AND l.control_id = ?)", *f.ControlID)
	}
	if f.FrameworkID != nil {
		q = q.Where(`EXISTS (
			SELECT 1 FROM evidence_control_links l
			JOIN compliance_controls c ON c.id = l.control_id AND c.tenant_id = l.tenant_id
			WHERE l.evidence_id = evidences.id AND l.tenant_id = evidences.tenant_id
			  AND c.framework_id = ? AND c.deleted_at IS NULL)`, *f.FrameworkID)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// Newest collection first: an evidence library is read to answer "what do we
	// have now", not "what did we have first".
	q = q.Order("evidences.collected_at DESC, evidences.created_at DESC")
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	if f.Offset > 0 {
		q = q.Offset(f.Offset)
	}

	var out []domain.Evidence
	if err := q.Find(&out).Error; err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// Delete soft-deletes the artifact and keeps its links (#1178).
//
// The links used to be hard-deleted here, which made a delete impossible to
// undo: the artifact came back, the mappings to the controls it proved did not.
// They now stay until the artifact is purged. Nothing counts them while the
// artifact is soft-deleted: every coverage read joins on e.deleted_at IS NULL
// (CountCoveringByFramework, GetControlByID, CountEvidencesByFramework, the
// posture read, the entity relations), List and ListByControl go through the
// Evidence model's soft-delete scope, and controlchain.Reconcile does not carry
// the link of a soft-deleted artifact as an edge.
//
// The control chain still loses the evidenced_by edges now, in the same
// transaction: an edge to a deleted proof is a claim of coverage. Restore puts
// them back from the links.
func (r *GormEvidenceRepository) Delete(ctx context.Context, tenantID, id uuid.UUID) error {
	if tenantID == uuid.Nil {
		return domain.NewNotFoundError("evidence", id)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Marked first, while the edges that say which controls this proof backs are
		// still there (#555): the control-level ones go below, the test-level ones stay.
		if err := controlstatus.MarkEvidence(ctx, tx, tenantID, id); err != nil {
			return err
		}
		res := tx.Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&domain.Evidence{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return domain.NewNotFoundError("evidence", id)
		}
		// The control chain mirror (#1413) needs the controls the links name.
		var controlIDs []uuid.UUID
		if err := tx.Model(&domain.EvidenceControlLink{}).
			Where("evidence_id = ? AND tenant_id = ?", id, tenantID).
			Pluck("control_id", &controlIDs).Error; err != nil {
			return err
		}
		return controlchain.MirrorEvidenceDeleted(ctx, tx, tenantID, id, controlIDs)
	})
}

// Restore brings a soft-deleted artifact back with the links it had (#1178).
//
// One transaction: the row is live again, then every link it kept is mirrored
// back onto the control chain as Link would have written it, then the controls
// it backs are marked for a status recompute (#555). A link whose control was
// deleted in the meantime keeps its row and gets no live edge, as Link would
// refuse it: restoring the proof must not fail because one of its controls is
// gone. The boot reconciler carries that edge, as it carries every link to a
// soft-deleted requirement (D-108 Q8), so the chain ends where it was before
// the delete.
//
// Idempotent: restoring a live artifact changes nothing and is not an error, so
// a double press on Undo means the same thing as one. An absent id, or another
// tenant's, is ErrNotFound.
func (r *GormEvidenceRepository) Restore(ctx context.Context, tenantID, id uuid.UUID) error {
	if tenantID == uuid.Nil {
		return domain.NewNotFoundError("evidence", id)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Unscoped().Model(&domain.Evidence{}).
			Where("id = ? AND tenant_id = ? AND deleted_at IS NOT NULL", id, tenantID).
			UpdateColumn("deleted_at", nil)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var live int64
			if err := tx.Model(&domain.Evidence{}).
				Where("id = ? AND tenant_id = ?", id, tenantID).
				Count(&live).Error; err != nil {
				return err
			}
			if live == 0 {
				return domain.NewNotFoundError("evidence", id)
			}
			return nil
		}
		var links []domain.EvidenceControlLink
		if err := tx.Where("evidence_id = ? AND tenant_id = ?", id, tenantID).
			Order("created_at, id").
			Find(&links).Error; err != nil {
			return err
		}
		for _, l := range links {
			at := l.CreatedAt
			if at.IsZero() {
				at = time.Now().UTC()
			}
			err := controlchain.MirrorEvidenceLinked(ctx, tx, tenantID, l.ID, id, l.ControlID, l.Note, at)
			if err != nil && !errors.Is(err, domain.ErrNotFound) {
				return err
			}
		}
		return controlstatus.MarkEvidence(ctx, tx, tenantID, id)
	})
}

// Link attaches an artifact to a control, idempotently.
//
// ON CONFLICT DO NOTHING against the (evidence_id, control_id) unique index: the
// UI's "attach to control" is a button people press twice, and the second press
// must mean the same thing as the first, not create a phantom second proof that
// inflates every coverage count.
func (r *GormEvidenceRepository) Link(ctx context.Context, link *domain.EvidenceControlLink) error {
	if link.TenantID == uuid.Nil {
		return domain.NewValidationError("tenant_id is required")
	}
	if link.ID == uuid.Nil {
		link.ID = uuid.New()
	}
	// One transaction with the control chain mirror (#1413): the evidenced_by edge
	// commits with the link or not at all.
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "evidence_id"}, {Name: "control_id"}}, DoNothing: true}).
			Create(link)
		if res.Error != nil {
			return res.Error
		}
		linkID, note, at := link.ID, link.Note, link.CreatedAt
		if res.RowsAffected == 0 {
			// Already linked: the edge carries the stored row, as Reconcile would.
			var stored domain.EvidenceControlLink
			if err := tx.Where("tenant_id = ? AND evidence_id = ? AND control_id = ?", link.TenantID, link.EvidenceID, link.ControlID).
				First(&stored).Error; err != nil {
				return err
			}
			linkID, note, at = stored.ID, stored.Note, stored.CreatedAt
		}
		if at.IsZero() {
			at = time.Now().UTC()
		}
		return controlchain.MirrorEvidenceLinked(ctx, tx, link.TenantID, linkID, link.EvidenceID, link.ControlID, note, at)
	})
}

func (r *GormEvidenceRepository) Unlink(ctx context.Context, tenantID, evidenceID, controlID uuid.UUID) error {
	if tenantID == uuid.Nil {
		return domain.NewForbiddenError("tenant_id is required")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND evidence_id = ? AND control_id = ?", tenantID, evidenceID, controlID).
			Delete(&domain.EvidenceControlLink{}).Error; err != nil {
			return err
		}
		return controlchain.MirrorEvidenceUnlinked(ctx, tx, tenantID, evidenceID, controlID)
	})
}

func (r *GormEvidenceRepository) ListLinks(ctx context.Context, tenantID uuid.UUID, evidenceIDs []uuid.UUID) ([]domain.EvidenceControlLink, error) {
	if len(evidenceIDs) == 0 {
		return nil, nil
	}
	var out []domain.EvidenceControlLink
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND evidence_id IN ?", tenantID, evidenceIDs).
		Find(&out).Error
	return out, err
}

// ListSeals derives the seals on a set of artifacts (D-148) in one query.
//
// Every join is pinned to the link's tenant: the audit, the control and the link
// must all belong to tenantID, so another tenant's audit of the same framework
// can never seal this tenant's proof. A soft-deleted control or audit seals
// nothing. A completed audit seals only the links that existed when it closed
// (a NULL completed_at, from before the stamp, counts as always): proof filed
// after the auditor left was never part of the audit.
func (r *GormEvidenceRepository) ListSeals(ctx context.Context, tenantID uuid.UUID, evidenceIDs []uuid.UUID) ([]domain.EvidenceSeal, error) {
	if tenantID == uuid.Nil || len(evidenceIDs) == 0 {
		return nil, nil
	}
	var out []domain.EvidenceSeal
	err := r.db.WithContext(ctx).
		Table("evidence_control_links l").
		Select("DISTINCT l.evidence_id AS evidence_id, l.control_id AS control_id, a.id AS audit_id, a.created_at").
		Joins("JOIN compliance_controls c ON c.id = l.control_id AND c.tenant_id = l.tenant_id AND c.deleted_at IS NULL").
		Joins(`JOIN compliance_audits a ON a.tenant_id = l.tenant_id AND a.deleted_at IS NULL
			AND (a.framework_id = c.framework_id OR a.framework_id IS NULL)
			AND (a.status = ? OR (a.status = ? AND (a.completed_at IS NULL OR l.created_at <= a.completed_at)))`,
			domain.AuditStatusInProgress, domain.AuditStatusCompleted).
		Where("l.tenant_id = ? AND l.evidence_id IN ?", tenantID, evidenceIDs).
		Order("a.created_at, a.id").
		Scan(&out).Error
	return out, err
}

func (r *GormEvidenceRepository) ListByControl(ctx context.Context, tenantID, controlID uuid.UUID) ([]domain.Evidence, error) {
	var out []domain.Evidence
	err := r.db.WithContext(ctx).
		Joins("JOIN evidence_control_links l ON l.evidence_id = evidences.id AND l.tenant_id = evidences.tenant_id").
		Where("evidences.tenant_id = ? AND l.control_id = ?", tenantID, controlID).
		Order("evidences.collected_at DESC").
		Find(&out).Error
	return out, err
}

// coveringPredicate is the SQL twin of domain.Evidence.Covers.
//
// It exists because counting coverage row-by-row in Go would mean loading every
// artifact of every framework; it is kept next to its Go counterpart in spirit by
// this comment and pinned by a repository test that runs the same fixtures
// through both. If the two ever disagree, the product reports coverage it cannot
// substantiate.
//
// A superseded version does not cover (#1626); both placeholders take the
// same instant.
const coveringPredicate = `e.review = 'accepted' AND (e.valid_until IS NULL OR e.valid_until > ?) AND (e.superseded_at IS NULL OR e.superseded_at > ?)`

func (r *GormEvidenceRepository) CountCoveringByFramework(ctx context.Context, tenantID, frameworkID uuid.UUID, now time.Time) (map[uuid.UUID]int, error) {
	type row struct {
		ControlID uuid.UUID
		N         int
	}
	var rows []row
	err := r.db.WithContext(ctx).
		Table("evidence_control_links l").
		Select("l.control_id AS control_id, COUNT(*) AS n").
		Joins("JOIN evidences e ON e.id = l.evidence_id AND e.tenant_id = l.tenant_id AND e.deleted_at IS NULL").
		Joins("JOIN compliance_controls c ON c.id = l.control_id AND c.tenant_id = l.tenant_id AND c.deleted_at IS NULL").
		Where("l.tenant_id = ? AND c.framework_id = ?", tenantID, frameworkID).
		Where(coveringPredicate, now, now).
		Group("l.control_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.ControlID] = r.N
	}
	return out, nil
}

func (r *GormEvidenceRepository) ControlsWithCoverage(ctx context.Context, tenantID, frameworkID uuid.UUID, now time.Time) (map[uuid.UUID]bool, error) {
	counts, err := r.CountCoveringByFramework(ctx, tenantID, frameworkID, now)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]bool, len(counts))
	for id, n := range counts {
		if n > 0 {
			out[id] = true
		}
	}
	return out, nil
}

// ListExpiring returns artifacts falling due inside the window that have not been
// reminded since they last changed.
//
// Cross-tenant by design — it feeds a background worker that sweeps every tenant,
// the same shape as the mitigation due worker. The tenant scoping happens where
// the reminder is addressed, not here.
func (r *GormEvidenceRepository) ListExpiring(ctx context.Context, now time.Time, window time.Duration, limit int) ([]domain.Evidence, error) {
	if limit <= 0 {
		limit = 500
	}
	var out []domain.Evidence
	err := tenantguard.CrossTenant(r.db.WithContext(ctx), "evidence expiry sweep across tenants; each row carries its tenant").
		Where("valid_until IS NOT NULL AND valid_until <= ?", now.Add(window)).
		Where("review = ?", domain.EvidenceReviewAccepted).
		// A replaced version is not the proof anyone has to refresh (#1626).
		Where("superseded_at IS NULL").
		// "Not reminded since the artifact last changed" rather than "never
		// reminded": re-dating an expiry (the whole point of renewing a proof)
		// bumps updated_at and legitimately re-arms the reminder.
		Where("reminder_sent_at IS NULL OR reminder_sent_at < updated_at").
		Order("valid_until ASC").
		Limit(limit).
		Find(&out).Error
	return out, err
}

func (r *GormEvidenceRepository) MarkReminded(ctx context.Context, tenantID, id uuid.UUID, at time.Time) error {
	return r.db.WithContext(ctx).
		Model(&domain.Evidence{}).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		UpdateColumn("reminder_sent_at", at).Error
}

// ListFilesForIntegrity returns one page of a tenant's evidence that holds a
// file, for the daily integrity sweep (#1628). Keyset-paginated on id so a row
// created or deleted mid-sweep never shifts a page; soft-deleted rows are
// excluded by GORM. Only the columns the check needs are read. Superseded
// versions are included: they keep their file and hash, and their history is
// evidence too.
//
// Tenant-scoped like every other read here: the sweep visits tenants one at a
// time rather than reading the whole table across them.
func (r *GormEvidenceRepository) ListFilesForIntegrity(ctx context.Context, tenantID, after uuid.UUID, limit int) ([]domain.Evidence, error) {
	if tenantID == uuid.Nil {
		return nil, domain.NewValidationError("tenant_id is required")
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	q := r.db.WithContext(ctx).
		Select("id", "tenant_id", "file_ref", "content_hash", "hash_algorithm").
		Where("tenant_id = ? AND file_ref <> ''", tenantID)
	if after != uuid.Nil {
		q = q.Where("id > ?", after)
	}
	var out []domain.Evidence
	err := q.Order("id ASC").Limit(limit).Find(&out).Error
	return out, err
}

// CreateVersion records next as the version that replaces prev (#1626).
//
// One transaction, in this order: prev is marked superseded only while it is
// still current (a conditional UPDATE, so of two concurrent replacements one
// wins and the other gets ErrConflict with nothing written; on Postgres the
// loser waits on the row lock and then re-reads superseded_at), next is
// created pointing back at prev, prev's control links are copied onto next
// with their control-chain edges, and the controls prev backs are marked for
// re-evaluation. prev keeps its file, hash, links and timestamps: only
// superseded_at is written, through UpdateColumn so updated_at stays the
// record's own.
func (r *GormEvidenceRepository) CreateVersion(ctx context.Context, prev, next *domain.Evidence, linkedBy *uuid.UUID, at time.Time) error {
	if prev == nil || next == nil || prev.TenantID == uuid.Nil || next.TenantID != prev.TenantID {
		return domain.NewValidationError("tenant_id is required and must match across versions")
	}
	if next.ID == uuid.Nil {
		next.ID = uuid.New()
	}
	prevID := prev.ID
	next.SupersedesID = &prevID
	next.SupersededAt = nil
	tenantID := prev.TenantID

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&domain.Evidence{}).
			Where("id = ? AND tenant_id = ? AND superseded_at IS NULL", prevID, tenantID).
			UpdateColumn("superseded_at", at)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			// Either already replaced (possibly a moment ago by a concurrent
			// request) or gone: the caller read it live in the tenant first.
			return domain.NewEvidenceSupersededError(prevID)
		}
		if err := tx.Create(next).Error; err != nil {
			return err
		}

		var links []domain.EvidenceControlLink
		if err := tx.Where("tenant_id = ? AND evidence_id = ?", tenantID, prevID).
			Order("created_at ASC, id ASC").Find(&links).Error; err != nil {
			return err
		}
		for _, old := range links {
			link := domain.EvidenceControlLink{
				ID: uuid.New(), TenantID: tenantID, EvidenceID: next.ID, ControlID: old.ControlID,
				Note: old.Note, LinkedBy: linkedBy,
			}
			if err := tx.Create(&link).Error; err != nil {
				return err
			}
			linkedAt := link.CreatedAt
			if linkedAt.IsZero() {
				linkedAt = at
			}
			if err := controlchain.MirrorEvidenceLinked(ctx, tx, tenantID, link.ID, next.ID, link.ControlID, link.Note, linkedAt); err != nil {
				return err
			}
		}
		// prev stopped covering: every control it backs is re-evaluated (#555).
		if err := controlstatus.MarkEvidence(ctx, tx, tenantID, prevID); err != nil {
			return err
		}
		return r.appendCustody(ctx, tx, next, domain.CustodyReCollected, at, "replaces version "+prevID.String())
	})
}

// appendCustody records a custody event on tx when a custody log is wired. It
// is the LAST write of its transaction on purpose: the append takes the
// tenant's audit-chain lock until commit, and a later write journalled by the
// audit plugin outside a request would wait on that lock from another
// connection.
func (r *GormEvidenceRepository) appendCustody(ctx context.Context, tx *gorm.DB, e *domain.Evidence, t domain.CustodyEventType, at time.Time, note string) error {
	if r.custody == nil {
		return nil
	}
	return r.custody.AppendTx(ctx, tx, domain.CustodyEventFor(e, t, at, note))
}

// maxVersionDepth bounds the chain walk. A chain is linear by the unique index
// on supersedes_id, so the bound only guards against a cycle written by hand.
const maxVersionDepth = 1000

// ListVersions returns the live versions of the chain id belongs to, oldest
// first. The walk follows supersedes_id both ways inside the tenant (every
// step filters tenant_id), through soft-deleted versions so a deleted middle
// version does not cut the chain, and returns only the live rows. The anchor
// must be live: a deleted or foreign id yields an empty chain.
func (r *GormEvidenceRepository) ListVersions(ctx context.Context, tenantID, id uuid.UUID) ([]domain.Evidence, error) {
	if tenantID == uuid.Nil {
		return nil, nil
	}
	var ids []uuid.UUID
	err := r.db.WithContext(ctx).Raw(`
		WITH RECURSIVE back(id, supersedes_id, depth) AS (
			SELECT id, supersedes_id, 0 FROM evidences
			 WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL
			UNION ALL
			SELECT e.id, e.supersedes_id, b.depth + 1 FROM evidences e
			  JOIN back b ON e.id = b.supersedes_id
			 WHERE e.tenant_id = ? AND b.depth < ?
		), fwd(id, depth) AS (
			SELECT id, 0 FROM evidences
			 WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL
			UNION ALL
			SELECT e.id, f.depth + 1 FROM evidences e
			  JOIN fwd f ON e.supersedes_id = f.id
			 WHERE e.tenant_id = ? AND f.depth < ?
		)
		SELECT id FROM back UNION SELECT id FROM fwd`,
		id, tenantID, tenantID, maxVersionDepth,
		id, tenantID, tenantID, maxVersionDepth).Scan(&ids).Error
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []domain.Evidence
	if err := r.db.WithContext(ctx).Unscoped().
		Where("tenant_id = ? AND id IN ?", tenantID, ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return orderVersionChain(rows), nil
}

// orderVersionChain puts a chain oldest first by following supersedes_id from
// the row that replaces nothing in the set, then drops the soft-deleted rows.
// Rows the walk cannot place (a broken pointer) go last, by created_at.
func orderVersionChain(rows []domain.Evidence) []domain.Evidence {
	byPrev := make(map[uuid.UUID]int, len(rows))
	inSet := make(map[uuid.UUID]bool, len(rows))
	for i := range rows {
		inSet[rows[i].ID] = true
	}
	head := -1
	for i := range rows {
		if rows[i].SupersedesID != nil && inSet[*rows[i].SupersedesID] {
			byPrev[*rows[i].SupersedesID] = i
		} else if head < 0 || rows[i].CreatedAt.Before(rows[head].CreatedAt) {
			head = i
		}
	}
	ordered := make([]domain.Evidence, 0, len(rows))
	placed := make(map[int]bool, len(rows))
	for i := head; i >= 0 && !placed[i] && len(ordered) < len(rows); {
		placed[i] = true
		ordered = append(ordered, rows[i])
		nxt, ok := byPrev[rows[i].ID]
		if !ok {
			break
		}
		i = nxt
	}
	var rest []domain.Evidence
	for i := range rows {
		if !placed[i] {
			rest = append(rest, rows[i])
		}
	}
	sort.SliceStable(rest, func(a, b int) bool { return rest[a].CreatedAt.Before(rest[b].CreatedAt) })
	ordered = append(ordered, rest...)

	live := ordered[:0]
	for _, ev := range ordered {
		if !ev.DeletedAt.Valid {
			live = append(live, ev)
		}
	}
	return live
}
