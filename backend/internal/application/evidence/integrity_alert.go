// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package evidence

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/opendefender/openrisk/internal/domain"
)

// Observed states an integrity alert can carry. "mismatch": the stored bytes
// hash to something else. "missing": storage no longer holds the blob.
// "unreadable": something is stored under the key but cannot be read as a file.
const (
	IntegrityStateMismatch   = "mismatch"
	IntegrityStateMissing    = "missing"
	IntegrityStateUnreadable = "unreadable"
)

// Who noticed. The download path and the scheduled sweep (#1628) write the same
// event; this field is how an auditor tells them apart.
const (
	detectedByDownload = "download"
	detectedBySweep    = "integrity_sweep"
)

// AuditJobEvidenceIntegritySweep is the ActorLabel of alerts the sweep writes.
const AuditJobEvidenceIntegritySweep = "evidence-integrity-sweep"

// errNoIntegrityAudit is returned when no audit sink is wired.
var errNoIntegrityAudit = errors.New("evidence integrity: no audit sink wired")

type integrityFinding struct {
	State      string
	Observed   string // observed hash; empty when the blob is missing
	DetectedBy string
	// ActorID is the user whose download tripped the check; uuid.Nil for the
	// sweep, which is recorded as a job.
	ActorID uuid.UUID
}

// appendIntegrityAlert appends one integrity_alert to the tenant's audit chain.
// Hashes are not secrets; no content, storage key or credential is written. A
// failure is logged loudly and returned: the download refusal or the sweep
// count stands either way.
func appendIntegrityAlert(ctx context.Context, audit IntegrityAudit, at time.Time, tenantID uuid.UUID, ev *domain.Evidence, f integrityFinding) error {
	if audit == nil {
		log.Error().Str("tenant_id", tenantID.String()).Str("evidence_id", ev.ID.String()).
			Str("observed_state", f.State).Msg("evidence integrity alert: no audit sink wired")
		return errNoIntegrityAudit
	}
	prefix := func(h string) string {
		if len(h) > 12 {
			return h[:12]
		}
		return h
	}
	summary := "evidence.integrity_alert: stored file does not match its content hash"
	switch f.State {
	case IntegrityStateMissing:
		summary = "evidence.integrity_alert: stored file is missing from storage"
	case IntegrityStateUnreadable:
		summary = "evidence.integrity_alert: stored file can no longer be read"
	}
	event := &domain.AuditEvent{
		ID:         uuid.New(),
		TenantID:   tenantID,
		Action:     domain.AuditActionIntegrityAlert,
		EntityType: "evidence",
		EntityID:   ev.ID.String(),
		Summary:    summary,
		After: domain.JSONMap{
			"expected_hash_prefix": prefix(ev.ContentHash),
			"observed_hash_prefix": prefix(f.Observed),
			"hash_algorithm":       ev.HashAlgorithm,
			"observed_state":       f.State,
			"detected_by":          f.DetectedBy,
		},
		Source:    domain.AuditSourceExplicit,
		CreatedAt: at.UTC(),
	}
	switch {
	case f.ActorID != uuid.Nil:
		a := f.ActorID
		event.ActorID = &a
		event.ActorType = domain.AuditActorUser
	case f.DetectedBy == detectedBySweep:
		event.ActorType = domain.AuditActorJob
		event.ActorLabel = AuditJobEvidenceIntegritySweep
	default:
		event.ActorType = domain.AuditActorUnattributed
	}
	// Detached from the caller: a client that hangs up, or a sweep cancelled at
	// shutdown, must not drop an alert already decided.
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := audit.Append(actx, event); err != nil {
		log.Error().Err(err).Str("tenant_id", tenantID.String()).Str("evidence_id", ev.ID.String()).
			Msg("evidence integrity alert could not be appended to the audit chain")
		return err
	}
	return nil
}
