// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// OrgDeletionStatus is the lifecycle of a danger-zone organization-deletion.
type OrgDeletionStatus string

const (
	// DeletionPending — the org is scheduled for purge; still cancelable during
	// the grace window.
	DeletionPending OrgDeletionStatus = "pending"
	// DeletionCanceled — an admin cancelled before the grace window elapsed.
	DeletionCanceled OrgDeletionStatus = "canceled"
	// DeletionCompleted — the grace window elapsed and the tenant data was purged.
	DeletionCompleted OrgDeletionStatus = "completed"
)

// OrgDeletionGraceDays is the cancelable grace period before a purge runs.
// The erasure is reversible during this window and its purge is logged, rather
// than instant and irreversible. No regulatory text is claimed here (#1187).
const OrgDeletionGraceDays = 30

// OrgDeletionRequest records a requested tenant erasure. Creating one requires
// (enforced at the endpoint, not here): a completed data export, the operator
// typing the exact organization name, and a fresh MFA challenge. This struct is
// the durable, auditable record of that intent and its scheduled purge.
type OrgDeletionRequest struct {
	ID             uuid.UUID         `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	OrganizationID uuid.UUID         `gorm:"type:uuid;index;not null" json:"organization_id"`
	RequestedBy    uuid.UUID         `gorm:"type:uuid;not null" json:"requested_by"`
	Status         OrgDeletionStatus `gorm:"not null;default:'pending'" json:"status"`
	Reason         string            `json:"reason,omitempty"`

	// ConfirmedName is the exact name the operator typed to confirm; stored so
	// the record shows the confirmation actually happened.
	ConfirmedName string `json:"confirmed_name"`
	// ExportPath points at the pre-deletion export the operator was required to
	// produce. Empty is not allowed by the create use case.
	ExportPath string `json:"export_path,omitempty"`

	ScheduledPurgeAt time.Time  `gorm:"not null" json:"scheduled_purge_at"`
	CreatedAt        time.Time  `gorm:"autoCreateTime" json:"created_at"`
	CanceledBy       *uuid.UUID `gorm:"type:uuid" json:"canceled_by,omitempty"`
	CanceledAt       *time.Time `json:"canceled_at,omitempty"`
	CompletedAt      *time.Time `json:"completed_at,omitempty"`

	// LockedAt is when the purge locked the organisation out (#1533): members
	// revoked, refresh lineages and personal access tokens deleted. The erasure
	// waits until every access token minted before it has expired, so no request
	// can write a row for the organisation after it was erased.
	LockedAt *time.Time `json:"locked_at,omitempty"`

	// PurgeReport is the proof of erasure (#1533): a JSON object of rows erased per
	// table and files removed, written in the same transaction that erases the
	// data and marks the request completed. It names tables, never a person. The
	// request row itself survives the purge, anonymised, so this proof outlives
	// the organisation.
	PurgeReport string `gorm:"type:text" json:"purge_report,omitempty"`
	// PurgedRows is the total of rows erased, the sum of PurgeReport's tables.
	PurgedRows int64 `gorm:"not null;default:0" json:"purged_rows"`
}

func (OrgDeletionRequest) TableName() string { return "org_deletion_requests" }

// Cancelable reports whether the request can still be called off (pending and the
// grace window has not yet elapsed).
func (r *OrgDeletionRequest) Cancelable(now time.Time) bool {
	return r.Status == DeletionPending && r.ScheduledPurgeAt.After(now)
}

// DaysRemaining returns whole days left in the grace window (0 if elapsed).
func (r *OrgDeletionRequest) DaysRemaining(now time.Time) int {
	if !r.ScheduledPurgeAt.After(now) {
		return 0
	}
	return int(r.ScheduledPurgeAt.Sub(now).Hours() / 24)
}

// ErrOrgPurgeDeferred — the purge locked the organisation out and erases it at a
// later sweep, once the access tokens minted before the lockout have expired.
// Not a failure: the request stays pending.
var ErrOrgPurgeDeferred = errors.New("org purge: organisation locked out, erasure deferred to a later sweep")

// ErrOrgDeletionLocked — the purge has locked the organisation out; the request
// can no longer be cancelled.
var ErrOrgDeletionLocked = errors.New("org deletion: the purge has started and can no longer be cancelled")

// OrgPurgeReport is what a purge erased: rows per table and files removed. It
// carries counts only, never a value read from a row.
type OrgPurgeReport struct {
	Tables map[string]int64 `json:"tables"`
	Files  int              `json:"files"`
	Total  int64            `json:"total_rows"`
	// Retained counts the organisation's rows kept on purpose (invoices, the
	// audit trail), so the proof states what survived, not only what went.
	Retained map[string]int64 `json:"retained,omitempty"`
}
