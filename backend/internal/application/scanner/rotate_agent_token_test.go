// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package scanner

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/opendefender/openrisk/internal/domain"
	scanpkg "github.com/opendefender/openrisk/internal/scanner"
	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

// D-139 (#1594): staged token rotation.

func TestRotateAgentToken_Success(t *testing.T) {
	keys := testKeys()
	agent := &domain.ScannerAgent{ID: uuid.New(), TenantID: uuid.New(), TokenHash: "current-hash"}
	var gotID, gotTenant uuid.UUID
	var gotCurrent, gotPending string
	repo := &mockAgentRepo{stageFunc: func(_ context.Context, id, tenant uuid.UUID, cur, pending string) error {
		gotID, gotTenant, gotCurrent, gotPending = id, tenant, cur, pending
		return nil
	}}

	res, err := NewRotateAgentTokenUseCase(repo, keys, testCipher()).Execute(context.Background(), agent)
	require.NoError(t, err)

	// The tenant and subject of the new token are the agent row's.
	claims, err := scanpkg.ValidateScannerToken(keys, res.Token, scanpkg.ScopeStream, nil)
	require.NoError(t, err)
	assert.Equal(t, authpkg.TokenTypeScannerAgent, claims.Type)
	assert.Equal(t, agent.TenantID, claims.TenantID)
	assert.Equal(t, agent.ID, claims.Sub)

	// Staged under the agent's tenant, guarded by the current hash, stored as a hash.
	assert.Equal(t, agent.ID, gotID)
	assert.Equal(t, agent.TenantID, gotTenant)
	assert.Equal(t, "current-hash", gotCurrent)
	assert.Equal(t, scanpkg.HashToken(res.Token), gotPending)
	assert.NotEqual(t, res.Token, gotPending)

	// Criterion 5: rotate_after is half the TTL after issue and rotate_in_seconds matches.
	assert.Equal(t, int64(scanpkg.AgentTokenRotateAfter/time.Second), res.RotateInSeconds)
	assert.WithinDuration(t, time.Now().Add(scanpkg.AgentTokenRotateAfter), res.RotateAfter, 5*time.Second)
	assert.WithinDuration(t, time.Now().Add(scanpkg.AgentTokenTTL), res.ExpiresAt, 5*time.Second)
	assert.Equal(t, scanpkg.AgentTokenTTL/2, scanpkg.AgentTokenRotateAfter)
}

func TestRotateAgentToken_NotFound(t *testing.T) {
	// The guarded UPDATE matched no row: revoked, re-enrolled or foreign agent.
	repo := &mockAgentRepo{stageFunc: func(context.Context, uuid.UUID, uuid.UUID, string, string) error {
		return domain.ErrNotFound
	}}
	res, err := NewRotateAgentTokenUseCase(repo, testKeys(), testCipher()).Execute(context.Background(),
		&domain.ScannerAgent{ID: uuid.New(), TenantID: uuid.New(), TokenHash: "h"})
	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrNotFound)
	assert.Nil(t, res, "no token is handed out when nothing was staged")
}

func TestRotateAgentToken_Unauthorized(t *testing.T) {
	repo := &mockAgentRepo{stageFunc: func(context.Context, uuid.UUID, uuid.UUID, string, string) error {
		t.Fatal("an unauthenticated rotation must write nothing")
		return nil
	}}
	uc := NewRotateAgentTokenUseCase(repo, testKeys(), testCipher())
	for name, agent := range map[string]*domain.ScannerAgent{
		"nil agent":  nil,
		"nil tenant": {ID: uuid.New(), TenantID: uuid.Nil, TokenHash: "h"},
		"nil id":     {ID: uuid.Nil, TenantID: uuid.New(), TokenHash: "h"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := uc.Execute(context.Background(), agent)
			require.Error(t, err)
			assert.ErrorIs(t, err, domain.ErrUnauthorized)
		})
	}
}

// Criterion 14: the revocation event names the revoked agent.
func TestRevokeAgent_EventNamesTheAgent(t *testing.T) {
	tenant, id := uuid.New(), uuid.New()
	kv := newFakeKV()
	require.NoError(t, NewRevokeAgentUseCase(&mockAgentRepo{}, kv).Execute(context.Background(), tenant, id))
	ev, ok := kv.last.(scanpkg.AgentJobDispatch)
	require.True(t, ok, "published payload is %T", kv.last)
	assert.Equal(t, "agent.revoked", ev.Type)
	assert.Equal(t, []string{id.String()}, ev.AgentIDs)
}

// Criterion 5 on registration: the four fields, rotate_after at half the TTL.
func TestRegisterAgent_ReturnsRotationFields(t *testing.T) {
	uc := NewRegisterAgentUseCase(&mockAgentRepo{}, testKeys(), testCipher())
	res, err := uc.Execute(context.Background(), RegisterAgentInput{TenantID: uuid.New(), Hostname: "edge-01"})
	require.NoError(t, err)
	assert.Equal(t, int64(scanpkg.AgentTokenRotateAfter/time.Second), res.RotateInSeconds)
	assert.WithinDuration(t, time.Now().Add(scanpkg.AgentTokenRotateAfter), res.RotateAfter, 5*time.Second)
	assert.WithinDuration(t, time.Now().Add(scanpkg.AgentTokenTTL), res.ExpiresAt, 5*time.Second)
}

// A re-enrolment supersedes a staged rotation.
func TestRegisterAgent_ReEnrollClearsPending(t *testing.T) {
	tenant, cfg := uuid.New(), uuid.New()
	existing := domain.ScannerAgent{ID: uuid.New(), TenantID: tenant, Hostname: "edge-01",
		RegistrationConfigID: &cfg, Status: domain.AgentOnline, PendingTokenHash: "staged"}
	var pending = "unset"
	repo := &mockAgentRepo{
		listFunc: func(context.Context, uuid.UUID) ([]domain.ScannerAgent, error) {
			return []domain.ScannerAgent{existing}, nil
		},
		reenrollFunc: func(_ context.Context, a *domain.ScannerAgent) error { pending = a.PendingTokenHash; return nil },
	}
	_, err := NewRegisterAgentUseCase(repo, testKeys(), testCipher()).Execute(context.Background(),
		RegisterAgentInput{TenantID: tenant, ConfigID: &cfg, Hostname: "edge-01"})
	require.NoError(t, err)
	assert.Empty(t, pending)
}
