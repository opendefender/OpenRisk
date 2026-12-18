// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func sealedCustodyEvent(t *testing.T) *EvidenceCustodyEvent {
	t.Helper()
	actor := uuid.New()
	e := &EvidenceCustodyEvent{
		TenantID:      uuid.New(),
		EvidenceID:    uuid.New(),
		EventType:     CustodyAccessed,
		ActorType:     AuditActorUser,
		ActorID:       &actor,
		OccurredAt:    time.Date(2026, 12, 18, 9, 30, 0, 123456789, time.FixedZone("WAT", 3600)),
		ContentHash:   ContentHashOf([]byte("proof")),
		HashAlgorithm: "sha256",
	}
	require.NoError(t, e.Validate())
	e.Seal()
	return e
}

func TestEvidenceCustodyEvent_Success_SealIsStableAndChained(t *testing.T) {
	e := sealedCustodyEvent(t)
	require.NotEqual(t, uuid.Nil, e.ID)
	require.NotEqual(t, uuid.Nil, e.AuditEventID)
	require.Equal(t, time.UTC, e.OccurredAt.Location())
	require.Zero(t, e.OccurredAt.Nanosecond()%1000, "truncated to microseconds, as Postgres stores it")
	require.Len(t, e.RecordHash, 64)
	require.Equal(t, e.RecordHash, e.ComputeRecordHash(), "recomputing gives the sealed hash")

	a := e.ChainedAuditEvent()
	require.Equal(t, e.AuditEventID, a.ID)
	require.Equal(t, AuditActionEvidenceCustody, a.Action)
	require.Equal(t, e.EvidenceID.String(), a.EntityID)
	require.Equal(t, e.RecordHash, a.After["record_hash"])
	require.LessOrEqual(t, len(string(AuditActionEvidenceCustody)), 24, "fits audit_events.action")

	require.Equal(t, CustodyIntact, VerifyCustodyRecord(e, e.RecordHash, true))
}

func TestEvidenceCustodyEvent_EveryFieldIsCoveredByTheHash(t *testing.T) {
	other := uuid.New()
	mutations := map[string]func(e *EvidenceCustodyEvent){
		"tenant":         func(e *EvidenceCustodyEvent) { e.TenantID = uuid.New() },
		"evidence":       func(e *EvidenceCustodyEvent) { e.EvidenceID = uuid.New() },
		"event_type":     func(e *EvidenceCustodyEvent) { e.EventType = CustodyIngested },
		"actor_type":     func(e *EvidenceCustodyEvent) { e.ActorType = AuditActorJob },
		"actor":          func(e *EvidenceCustodyEvent) { e.ActorID = &other },
		"actor_label":    func(e *EvidenceCustodyEvent) { e.ActorLabel = "x" },
		"at":             func(e *EvidenceCustodyEvent) { e.OccurredAt = e.OccurredAt.Add(time.Microsecond) },
		"content_hash":   func(e *EvidenceCustodyEvent) { e.ContentHash = ContentHashOf([]byte("other")) },
		"hash_algorithm": func(e *EvidenceCustodyEvent) { e.HashAlgorithm = "md5" },
		"note":           func(e *EvidenceCustodyEvent) { e.Note = "edited" },
		"audit_event":    func(e *EvidenceCustodyEvent) { e.AuditEventID = uuid.New() },
		"id":             func(e *EvidenceCustodyEvent) { e.ID = uuid.New() },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			e := sealedCustodyEvent(t)
			sealed := e.RecordHash
			mutate(e)
			require.NotEqual(t, sealed, e.ComputeRecordHash())
			require.Equal(t, CustodyAltered, VerifyCustodyRecord(e, sealed, true))
		})
	}
}

func TestVerifyCustodyRecord_States(t *testing.T) {
	e := sealedCustodyEvent(t)
	require.Equal(t, CustodyAuditEntryMissing, VerifyCustodyRecord(e, "", false))
	require.Equal(t, CustodyAltered, VerifyCustodyRecord(e, "0000", true), "audit entry carries another hash")

	blank := *e
	blank.RecordHash = ""
	require.Equal(t, CustodyAltered, VerifyCustodyRecord(&blank, "", true))
}

func TestEvidenceCustodyEvent_Validate(t *testing.T) {
	base := func() *EvidenceCustodyEvent {
		return &EvidenceCustodyEvent{TenantID: uuid.New(), EvidenceID: uuid.New(), EventType: CustodyIngested, ActorType: AuditActorUnattributed}
	}
	require.NoError(t, base().Validate())

	cases := map[string]func(e *EvidenceCustodyEvent){
		"no tenant":       func(e *EvidenceCustodyEvent) { e.TenantID = uuid.Nil },
		"no evidence":     func(e *EvidenceCustodyEvent) { e.EvidenceID = uuid.Nil },
		"unknown type":    func(e *EvidenceCustodyEvent) { e.EventType = "moved" },
		"user without id": func(e *EvidenceCustodyEvent) { e.ActorType = AuditActorUser },
		"job without label": func(e *EvidenceCustodyEvent) {
			e.ActorType = AuditActorJob
		},
		"unknown actor": func(e *EvidenceCustodyEvent) { e.ActorType = "robot" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			e := base()
			mutate(e)
			require.Error(t, e.Validate())
		})
	}
	var nilEvent *EvidenceCustodyEvent
	require.Error(t, nilEvent.Validate())
}

func TestCustodyEventFor_AttributesTheCollector(t *testing.T) {
	collector := uuid.New()
	ev := &Evidence{ID: uuid.New(), TenantID: uuid.New(), CollectedBy: &collector, ContentHash: "abc", HashAlgorithm: "sha256"}
	c := CustodyEventFor(ev, CustodyIngested, time.Now(), "")
	require.Equal(t, AuditActorUser, c.ActorType)
	require.Equal(t, collector, *c.ActorID)
	require.Equal(t, "abc", c.ContentHash)
	require.NoError(t, c.Validate())

	ev.CollectedBy = nil
	c = CustodyEventFor(ev, CustodyIngested, time.Now(), "")
	require.Equal(t, AuditActorUnattributed, c.ActorType)
	require.Nil(t, c.ActorID)
	require.NoError(t, c.Validate())
}
