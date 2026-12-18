// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package domain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Chain of custody of an evidence artefact (#1450).
//
// A custody event says who held, re-collected or opened an artefact, when, and
// which bytes (by hash) it was at that moment. Events are append-only: the
// repository port has no update and no delete, and on PostgreSQL a trigger
// refuses UPDATE and DELETE on the table (migration 0093, mirrored at boot).
//
// Each event is also written to the tenant audit chain, in the same
// transaction, as an AuditActionEvidenceCustody entry whose After carries the
// event's RecordHash. That gives two independent proofs:
//
//   - VerifyAuditChain covers the audit entry, so rewriting or removing it is
//     reported at its sequence;
//   - VerifyCustodyRecord recomputes the event's own hash and compares it with
//     the stored one and with the copy sealed into the chain, so editing the
//     custody row itself is reported at that event.
// ---------------------------------------------------------------------------

// CustodyEventType is what happened to the artefact.
type CustodyEventType string

const (
	// CustodyIngested — the artefact entered the library (POST /evidence).
	CustodyIngested CustodyEventType = "ingested"
	// CustodyReCollected — a new version replaced it, with its own hash
	// (POST /evidence/:id/versions). Recorded on the new version.
	CustodyReCollected CustodyEventType = "re_collected"
	// CustodyTransferred — reserved for a hand-over between holders. No code
	// path writes it yet: ownership changes are journalled by the audit trail.
	CustodyTransferred CustodyEventType = "transferred"
	// CustodyAccessed — the bytes were served (GET .../download).
	CustodyAccessed CustodyEventType = "accessed"
	// CustodyIntegrityAlert — the stored bytes no longer match the recorded
	// hash, or are gone or unreadable (download check and daily sweep).
	CustodyIntegrityAlert CustodyEventType = "integrity_alert"
)

// Valid reports whether t is one of the five custody event types.
func (t CustodyEventType) Valid() bool {
	switch t {
	case CustodyIngested, CustodyReCollected, CustodyTransferred, CustodyAccessed, CustodyIntegrityAlert:
		return true
	}
	return false
}

// AuditActionEvidenceCustody is the audit action of the chained copy of a
// custody event (EntityType "evidence", EntityID the evidence id).
const AuditActionEvidenceCustody AuditAction = "evidence_custody"

// Integrity states of a custody event, as the read reports them.
const (
	// CustodyIntact — the row re-hashes to its stored hash, and the chained
	// audit entry carries the same hash.
	CustodyIntact = "intact"
	// CustodyAltered — the row no longer re-hashes to its stored hash, or the
	// chained audit entry carries another hash: the row was edited.
	CustodyAltered = "altered"
	// CustodyAuditEntryMissing — the chained audit entry cannot be found
	// (removed, or pruned by retention). The row alone cannot prove itself.
	CustodyAuditEntryMissing = "audit_entry_missing"
)

// EvidenceCustodyEvent is one append-only row of an artefact's custody.
//
// It is NOT an Auditable model on purpose: its audit entry is written
// explicitly, on the same transaction, by the repository. The GORM plugin
// journalling it a second time would add an entry the row cannot point to.
type EvidenceCustodyEvent struct {
	ID         uuid.UUID        `gorm:"type:uuid;primaryKey" json:"id"`
	TenantID   uuid.UUID        `gorm:"type:uuid;not null;index:idx_evidence_custody_tenant_evidence,priority:1" json:"-"`
	EvidenceID uuid.UUID        `gorm:"type:uuid;not null;index:idx_evidence_custody_tenant_evidence,priority:2" json:"evidence_id"`
	EventType  CustodyEventType `gorm:"type:varchar(32);not null" json:"event_type"`
	// Actor kinds are those of the audit trail (AuditActorUser, ...).
	ActorType  string     `gorm:"type:varchar(16);not null" json:"actor_type"`
	ActorID    *uuid.UUID `gorm:"type:uuid" json:"actor_id,omitempty"`
	ActorLabel string     `gorm:"type:varchar(128)" json:"actor_label,omitempty"`
	OccurredAt time.Time  `gorm:"not null;index:idx_evidence_custody_tenant_evidence,priority:3" json:"occurred_at"`
	// ContentHash is the hash of the bytes at that moment: the recorded hash on
	// ingest, re-collection and access; the observed one on an integrity alert
	// (empty when the file is missing). Empty for a link or a statement.
	ContentHash   string `gorm:"type:varchar(128)" json:"content_hash,omitempty"`
	HashAlgorithm string `gorm:"type:varchar(16)" json:"hash_algorithm,omitempty"`
	// Note is written by the server only (never request text).
	Note string `gorm:"type:text" json:"note,omitempty"`
	// AuditEventID is the chained audit entry written with this row.
	AuditEventID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:uq_evidence_custody_audit_event" json:"audit_event_id"`
	// RecordHash is the SHA-256 of CanonicalPayload, sealed into the audit
	// entry's After as "record_hash".
	RecordHash string `gorm:"type:varchar(64);not null" json:"record_hash"`

	// Integrity is derived on read, never stored.
	Integrity string `gorm:"-" json:"integrity,omitempty"`
}

func (EvidenceCustodyEvent) TableName() string { return "evidence_custody_events" }

// CanonicalPayload is the exact byte sequence RecordHash covers. The field
// order is fixed: changing it would invalidate every recorded hash. A field
// added later must be appended and omitted when empty, as AuditEvent does.
func (e *EvidenceCustodyEvent) CanonicalPayload() []byte {
	var b strings.Builder
	write := func(k, v string) {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(v)
		b.WriteByte('\n')
	}
	actor := ""
	if e.ActorID != nil {
		actor = e.ActorID.String()
	}
	write("id", e.ID.String())
	write("tenant", e.TenantID.String())
	write("evidence", e.EvidenceID.String())
	write("event_type", string(e.EventType))
	write("actor_type", e.ActorType)
	write("actor", actor)
	write("actor_label", e.ActorLabel)
	write("at", e.OccurredAt.UTC().Format(time.RFC3339Nano))
	write("content_hash", e.ContentHash)
	write("hash_algorithm", e.HashAlgorithm)
	write("note", e.Note)
	write("audit_event", e.AuditEventID.String())
	return []byte(b.String())
}

// ComputeRecordHash returns the SHA-256 of the canonical payload, hex-encoded.
func (e *EvidenceCustodyEvent) ComputeRecordHash() string {
	sum := sha256.Sum256(e.CanonicalPayload())
	return hex.EncodeToString(sum[:])
}

// Seal assigns the ids that are part of the hash, truncates the instant to
// what PostgreSQL stores (microseconds, as AuditEvent.SealChain does), and
// computes RecordHash. Callers set every other field first.
func (e *EvidenceCustodyEvent) Seal() {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	if e.AuditEventID == uuid.Nil {
		e.AuditEventID = uuid.New()
	}
	if e.OccurredAt.IsZero() {
		e.OccurredAt = time.Now()
	}
	e.OccurredAt = e.OccurredAt.UTC().Truncate(time.Microsecond)
	e.RecordHash = e.ComputeRecordHash()
}

// Validate refuses an event that could not be verified or attributed.
func (e *EvidenceCustodyEvent) Validate() error {
	switch {
	case e == nil:
		return NewValidationError("custody event is required")
	case e.TenantID == uuid.Nil:
		return NewValidationError("custody event: tenant_id is required")
	case e.EvidenceID == uuid.Nil:
		return NewValidationError("custody event: evidence_id is required")
	case !e.EventType.Valid():
		return NewValidationError("custody event: unknown event_type")
	}
	switch e.ActorType {
	case AuditActorUser, AuditActorServiceToken, AuditActorOperator:
		if e.ActorID == nil || *e.ActorID == uuid.Nil {
			return NewValidationError("custody event: actor_id is required for actor_type " + e.ActorType)
		}
	case AuditActorJob:
		if strings.TrimSpace(e.ActorLabel) == "" {
			return NewValidationError("custody event: actor_label is required for a job")
		}
	case AuditActorUnattributed:
	default:
		return NewValidationError("custody event: unknown actor_type")
	}
	return nil
}

// ChainedAuditEvent is the audit entry written with the event. Its ID is the
// event's AuditEventID, so call it after Seal.
func (e *EvidenceCustodyEvent) ChainedAuditEvent() *AuditEvent {
	a := &AuditEvent{
		ID:         e.AuditEventID,
		TenantID:   e.TenantID,
		ActorType:  e.ActorType,
		ActorLabel: e.ActorLabel,
		Action:     AuditActionEvidenceCustody,
		EntityType: "evidence",
		EntityID:   e.EvidenceID.String(),
		Summary:    "evidence.custody: " + string(e.EventType),
		After: JSONMap{
			"custody_event_id": e.ID.String(),
			"event_type":       string(e.EventType),
			"content_hash":     e.ContentHash,
			"hash_algorithm":   e.HashAlgorithm,
			"record_hash":      e.RecordHash,
		},
		Source:    AuditSourceExplicit,
		CreatedAt: e.OccurredAt,
	}
	if e.ActorID != nil {
		id := *e.ActorID
		a.ActorID = &id
	}
	return a
}

// VerifyCustodyRecord says whether the row is intact. chainedRecordHash is the
// "record_hash" of the row's audit entry; found is false when that entry is
// absent.
func VerifyCustodyRecord(e *EvidenceCustodyEvent, chainedRecordHash string, found bool) string {
	if e.RecordHash == "" || e.ComputeRecordHash() != e.RecordHash {
		return CustodyAltered
	}
	if !found {
		return CustodyAuditEntryMissing
	}
	if chainedRecordHash != e.RecordHash {
		return CustodyAltered
	}
	return CustodyIntact
}

// CustodyEventFor builds the custody event of an artefact write, attributed to
// the artefact's collector (a person) or, with none, recorded unattributed.
func CustodyEventFor(ev *Evidence, t CustodyEventType, at time.Time, note string) *EvidenceCustodyEvent {
	c := &EvidenceCustodyEvent{
		TenantID:      ev.TenantID,
		EvidenceID:    ev.ID,
		EventType:     t,
		ActorType:     AuditActorUnattributed,
		OccurredAt:    at,
		ContentHash:   ev.ContentHash,
		HashAlgorithm: ev.HashAlgorithm,
		Note:          note,
	}
	if ev.CollectedBy != nil && *ev.CollectedBy != uuid.Nil {
		id := *ev.CollectedBy
		c.ActorType = AuditActorUser
		c.ActorID = &id
	}
	return c
}

// EvidenceCustodyRepository is the append-only port of the custody log. It has
// no update and no delete, by design (#1450 criterion 3).
type EvidenceCustodyRepository interface {
	// Append seals the event and stores it with its chained audit entry, in one
	// transaction.
	Append(ctx context.Context, e *EvidenceCustodyEvent) error
	// List returns the custody of one artefact of the tenant, oldest first, at
	// most limit rows, each with Integrity set.
	List(ctx context.Context, tenantID, evidenceID uuid.UUID, limit int) ([]EvidenceCustodyEvent, error)
}
