// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package service

import (
	"testing"

	"github.com/google/uuid"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// #1665: the organisation score reads open incidents by severity through this
// count. It must count only the caller's tenant and only open work.

func seedIncident(t *testing.T, db *gorm.DB, tenant uuid.UUID, severity, status string) {
	t.Helper()
	require.NoError(t, db.Create(&domain.Incident{
		TenantID: tenant.String(), Title: "i", Severity: severity, Status: status,
	}).Error)
}

func TestOpenIncidentCountsBySeverity_Success(t *testing.T) {
	db := newIncidentRiskDB(t)
	svc := NewIncidentService(db)
	tA, tB := uuid.New(), uuid.New()

	seedIncident(t, db, tA, "critical", "open")
	seedIncident(t, db, tA, "critical", "investigating")
	seedIncident(t, db, tA, "high", "in_progress") // what the API writes for work under way
	seedIncident(t, db, tA, "medium", "investigating")
	seedIncident(t, db, tA, "low", "open")
	// Resolved and closed work counts for nothing.
	seedIncident(t, db, tA, "critical", "resolved")
	seedIncident(t, db, tA, "high", "closed")
	// Tenant B's open incidents must never reach tenant A's score.
	seedIncident(t, db, tB, "critical", "open")
	seedIncident(t, db, tB, "high", "open")

	got, err := svc.OpenIncidentCountsBySeverity(tA.String())
	require.NoError(t, err)
	require.Equal(t, map[string]int{"critical": 2, "high": 1, "medium": 1, "low": 1}, got)

	got, err = svc.OpenIncidentCountsBySeverity(tB.String())
	require.NoError(t, err)
	require.Equal(t, map[string]int{"critical": 1, "high": 1}, got)
}

// A tenant with no incident (or one unknown to the table) reads as zero open
// incidents, which is a real reading, not an error.
func TestOpenIncidentCountsBySeverity_NotFound(t *testing.T) {
	db := newIncidentRiskDB(t)
	svc := NewIncidentService(db)
	seedIncident(t, db, uuid.New(), "critical", "open")

	got, err := svc.OpenIncidentCountsBySeverity(uuid.NewString())
	require.NoError(t, err)
	require.Empty(t, got)
}

// No tenant means no count: an empty or nil tenant must not count every tenant.
func TestOpenIncidentCountsBySeverity_Unauthorized(t *testing.T) {
	db := newIncidentRiskDB(t)
	svc := NewIncidentService(db)
	seedIncident(t, db, uuid.New(), "critical", "open")

	for _, tenant := range []string{"", uuid.Nil.String()} {
		got, err := svc.OpenIncidentCountsBySeverity(tenant)
		require.ErrorIs(t, err, domain.ErrForbidden, "tenant %q", tenant)
		require.Nil(t, got)
	}
}
