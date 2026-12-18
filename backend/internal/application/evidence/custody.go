// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package evidence

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/opendefender/openrisk/internal/domain"
)

// maxCustodyEvents bounds one custody read. An artefact gains one row per
// download, so the bound keeps a heavily read file's history to one page.
const maxCustodyEvents = 1000

// CustodyResult is the custody of one artefact as read back: the events oldest
// first, and Verified when every row matched its own hash and its chained audit
// entry. Truncated says the list stopped at maxCustodyEvents.
type CustodyResult struct {
	EvidenceID uuid.UUID                     `json:"evidence_id"`
	Items      []domain.EvidenceCustodyEvent `json:"items"`
	Verified   bool                          `json:"verified"`
	Truncated  bool                          `json:"truncated"`
}

// WithCustody wires the custody log (#1450). With it, a download is served only
// once its "accessed" event is recorded, and integrity alerts add a custody
// event. Optional and nil-safe.
func (s *Service) WithCustody(c domain.EvidenceCustodyRepository) *Service {
	if c != nil {
		s.custody = c
	}
	return s
}

// Custody returns the chain of custody of one artefact of the tenant, each event
// re-verified at read time. A foreign or deleted artefact is not found.
func (s *Service) Custody(ctx context.Context, tenantID, id uuid.UUID) (*CustodyResult, error) {
	if tenantID == uuid.Nil {
		return nil, domain.NewUnauthorizedError("tenant context is required")
	}
	if s.custody == nil {
		return nil, domain.NewInternalError("evidence custody log is not configured")
	}
	ev, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if ev == nil {
		return nil, domain.NewNotFoundError("evidence", id)
	}
	items, err := s.custody.List(ctx, tenantID, id, maxCustodyEvents+1)
	if err != nil {
		return nil, err
	}
	res := &CustodyResult{EvidenceID: id, Verified: true}
	if len(items) > maxCustodyEvents {
		items = items[:maxCustodyEvents]
		res.Truncated = true
	}
	if items == nil {
		items = []domain.EvidenceCustodyEvent{}
	}
	for i := range items {
		if items[i].Integrity != domain.CustodyIntact {
			res.Verified = false
		}
	}
	res.Items = items
	return res, nil
}

// recordAccess appends the "accessed" event of a download. actorID is the user
// who downloaded; uuid.Nil is recorded unattributed.
func (s *Service) recordAccess(ctx context.Context, ev *domain.Evidence, actorID uuid.UUID) error {
	if s.custody == nil {
		return nil
	}
	c := custodyEvent(ev, domain.CustodyAccessed, s.now(), actorID, "", "")
	if err := s.custody.Append(ctx, c); err != nil {
		log.Error().Err(err).Str("tenant_id", ev.TenantID.String()).Str("evidence_id", ev.ID.String()).
			Msg("evidence custody: access could not be recorded, download refused")
		return domain.NewInternalError("the download could not be recorded in the chain of custody")
	}
	return nil
}

// appendCustodyAlert records an integrity alert in the artefact's custody. Best
// effort: the audit alert and the refusal stand either way.
func appendCustodyAlert(ctx context.Context, custody domain.EvidenceCustodyRepository, at time.Time, ev *domain.Evidence, f integrityFinding) {
	if custody == nil {
		return
	}
	label := ""
	if f.ActorID == uuid.Nil && f.DetectedBy == detectedBySweep {
		label = AuditJobEvidenceIntegritySweep
	}
	c := custodyEvent(ev, domain.CustodyIntegrityAlert, at, f.ActorID, label,
		"detected by "+f.DetectedBy+": "+f.State)
	// The hash seen, not the one recorded: empty when the file is missing.
	c.ContentHash = f.Observed
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := custody.Append(actx, c); err != nil {
		log.Error().Err(err).Str("tenant_id", ev.TenantID.String()).Str("evidence_id", ev.ID.String()).
			Msg("evidence custody: integrity alert could not be recorded")
	}
}

// custodyEvent builds an event attributed to a user, else to a job label, else
// unattributed. The hash is the one the artefact was recorded with.
func custodyEvent(ev *domain.Evidence, t domain.CustodyEventType, at time.Time, actorID uuid.UUID, jobLabel, note string) *domain.EvidenceCustodyEvent {
	c := &domain.EvidenceCustodyEvent{
		TenantID:      ev.TenantID,
		EvidenceID:    ev.ID,
		EventType:     t,
		ActorType:     domain.AuditActorUnattributed,
		OccurredAt:    at,
		ContentHash:   ev.ContentHash,
		HashAlgorithm: ev.HashAlgorithm,
		Note:          note,
	}
	switch {
	case actorID != uuid.Nil:
		id := actorID
		c.ActorType = domain.AuditActorUser
		c.ActorID = &id
	case jobLabel != "":
		c.ActorType = domain.AuditActorJob
		c.ActorLabel = jobLabel
	}
	return c
}
