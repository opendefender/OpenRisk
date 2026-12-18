// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/opendefender/openrisk/internal/domain"
)

// CustodyAuditAppender appends an audit entry on the caller's transaction.
// Satisfied by GormAuditChainRepository.
type CustodyAuditAppender interface {
	AppendTx(ctx context.Context, tx *gorm.DB, e *domain.AuditEvent) error
}

// GormEvidenceCustodyRepository is the append-only custody log of evidence
// (#1450). It exposes Append, AppendTx and List, and nothing that updates or
// deletes a row: TestEvidenceCustody_ChainOfCustodyAppendOnly pins that.
type GormEvidenceCustodyRepository struct {
	db    *gorm.DB
	audit CustodyAuditAppender
}

// NewGormEvidenceCustodyRepository builds the custody log. audit is required:
// a custody row without its chained audit entry cannot prove itself.
func NewGormEvidenceCustodyRepository(db *gorm.DB, audit CustodyAuditAppender) *GormEvidenceCustodyRepository {
	return &GormEvidenceCustodyRepository{db: db, audit: audit}
}

var _ domain.EvidenceCustodyRepository = (*GormEvidenceCustodyRepository)(nil)

// Append stores the event and its chained audit entry in one transaction of
// its own.
func (r *GormEvidenceCustodyRepository) Append(ctx context.Context, e *domain.EvidenceCustodyEvent) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return r.AppendTx(ctx, tx, e)
	})
}

// AppendTx stores the event and its chained audit entry on the caller's
// transaction, so the write it records and the record commit or roll back
// together. tx must be the *gorm.DB handed to a Transaction callback.
func (r *GormEvidenceCustodyRepository) AppendTx(ctx context.Context, tx *gorm.DB, e *domain.EvidenceCustodyEvent) error {
	if tx == nil {
		return errors.New("evidence custody: nil transaction")
	}
	if r.audit == nil {
		return errors.New("evidence custody: no audit chain wired")
	}
	if err := e.Validate(); err != nil {
		return err
	}
	e.Seal()
	if err := tx.WithContext(ctx).Create(e).Error; err != nil {
		return fmt.Errorf("evidence custody: store event: %w", err)
	}
	if err := r.audit.AppendTx(ctx, tx, e.ChainedAuditEvent()); err != nil {
		return fmt.Errorf("evidence custody: chain event: %w", err)
	}
	return nil
}

// auditLookupChunk bounds the IN list of the audit-entry read.
const auditLookupChunk = 500

// List returns the custody of one artefact of the tenant, oldest first, at
// most limit rows (limit <= 0 means 1000). Each row's Integrity is checked
// against its own hash and against the audit entry it was chained with.
func (r *GormEvidenceCustodyRepository) List(ctx context.Context, tenantID, evidenceID uuid.UUID, limit int) ([]domain.EvidenceCustodyEvent, error) {
	if tenantID == uuid.Nil {
		return nil, domain.ErrForbidden
	}
	if limit <= 0 {
		limit = 1000
	}
	var rows []domain.EvidenceCustodyEvent
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND evidence_id = ?", tenantID, evidenceID).
		Order("occurred_at ASC, id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("evidence custody: list: %w", err)
	}
	if len(rows) == 0 {
		return rows, nil
	}

	chained := make(map[uuid.UUID]string, len(rows))
	for start := 0; start < len(rows); start += auditLookupChunk {
		end := start + auditLookupChunk
		if end > len(rows) {
			end = len(rows)
		}
		ids := make([]uuid.UUID, 0, end-start)
		for _, row := range rows[start:end] {
			ids = append(ids, row.AuditEventID)
		}
		var entries []domain.AuditEvent
		if err := r.db.WithContext(ctx).Model(&domain.AuditEvent{}).
			Select("id", "after").
			Where("tenant_id = ? AND id IN ?", tenantID, ids).
			Find(&entries).Error; err != nil {
			return nil, fmt.Errorf("evidence custody: read chained audit entries: %w", err)
		}
		for _, a := range entries {
			h, _ := a.After["record_hash"].(string)
			chained[a.ID] = h
		}
	}
	for i := range rows {
		h, found := chained[rows[i].AuditEventID]
		rows[i].Integrity = domain.VerifyCustodyRecord(&rows[i], h, found)
	}
	return rows, nil
}
