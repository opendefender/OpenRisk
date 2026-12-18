// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package repository

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/opendefender/openrisk/internal/domain"
)

// StagePendingToken, PromotePendingToken and the pending-aware lookups (D-139,
// #1594). Real scanner_agents row, same fixture as the liveness tests.

func TestStagePendingToken_StagesAndLeavesCurrentValid_Postgres(t *testing.T) {
	repo, agent := pgAgentFixture(t)
	ctx := context.Background()

	require.NoError(t, repo.StagePendingToken(ctx, agent.ID, agent.TenantID, "hash-1390", "pending-1594"))
	row, err := repo.GetByID(ctx, agent.ID, agent.TenantID)
	require.NoError(t, err)
	assert.Equal(t, "hash-1390", row.TokenHash, "the current token is untouched")
	assert.Equal(t, "pending-1594", row.PendingTokenHash)

	// Both hashes authenticate until the pending one is promoted.
	for _, h := range []string{"hash-1390", "pending-1594"} {
		got, err := repo.GetByTokenHash(ctx, h)
		require.NoError(t, err)
		require.NotNil(t, got, h)
		assert.Equal(t, agent.ID, got.ID)
	}

	// A second stage overwrites the first.
	require.NoError(t, repo.StagePendingToken(ctx, agent.ID, agent.TenantID, "hash-1390", "pending-b"))
	got, err := repo.GetByTokenHash(ctx, "pending-1594")
	require.NoError(t, err)
	assert.Nil(t, got, "the overwritten pending token is dead")
}

func TestStagePendingToken_GuardsTouchNothing_Postgres(t *testing.T) {
	repo, agent := pgAgentFixture(t)
	ctx := context.Background()

	assert.ErrorIs(t, repo.StagePendingToken(ctx, agent.ID, uuid.New(), "hash-1390", "p"), domain.ErrNotFound, "other tenant")
	assert.ErrorIs(t, repo.StagePendingToken(ctx, uuid.New(), agent.TenantID, "hash-1390", "p"), domain.ErrNotFound, "unknown id")
	assert.ErrorIs(t, repo.StagePendingToken(ctx, agent.ID, agent.TenantID, "stale-hash", "p"), domain.ErrNotFound, "not the current token")
	assert.ErrorIs(t, repo.StagePendingToken(ctx, agent.ID, agent.TenantID, "", "p"), domain.ErrNotFound, "empty current hash")
	assert.Error(t, repo.StagePendingToken(ctx, agent.ID, uuid.Nil, "hash-1390", "p"), "nil tenant is refused")

	row, err := repo.GetByID(ctx, agent.ID, agent.TenantID)
	require.NoError(t, err)
	assert.Empty(t, row.PendingTokenHash)

	require.NoError(t, repo.Revoke(ctx, agent.ID, agent.TenantID))
	assert.ErrorIs(t, repo.StagePendingToken(ctx, agent.ID, agent.TenantID, "hash-1390", "p"), domain.ErrNotFound, "revoked")
	row, err = repo.GetByID(ctx, agent.ID, agent.TenantID)
	require.NoError(t, err)
	assert.Empty(t, row.PendingTokenHash)
}

func TestPromotePendingToken_PromotesOnce_Postgres(t *testing.T) {
	repo, agent := pgAgentFixture(t)
	ctx := context.Background()
	require.NoError(t, repo.StagePendingToken(ctx, agent.ID, agent.TenantID, "hash-1390", "pending-1594"))

	at := time.Now().UTC().Truncate(time.Millisecond)
	require.NoError(t, repo.PromotePendingToken(ctx, agent.ID, agent.TenantID, "pending-1594", at))
	row, err := repo.GetByID(ctx, agent.ID, agent.TenantID)
	require.NoError(t, err)
	assert.Equal(t, "pending-1594", row.TokenHash)
	assert.Empty(t, row.PendingTokenHash)
	assert.WithinDuration(t, at, row.TokenRotatedAt, time.Second)
	assert.Equal(t, "secret-1390", row.PushSecretEnc, "push secret untouched")

	old, err := repo.GetByTokenHash(ctx, "hash-1390")
	require.NoError(t, err)
	assert.Nil(t, old, "the superseded token no longer authenticates")

	// A second promotion of the same hash matches no row.
	assert.ErrorIs(t, repo.PromotePendingToken(ctx, agent.ID, agent.TenantID, "pending-1594", at), domain.ErrNotFound)
}

func TestPromotePendingToken_GuardsTouchNothing_Postgres(t *testing.T) {
	repo, agent := pgAgentFixture(t)
	ctx := context.Background()
	require.NoError(t, repo.StagePendingToken(ctx, agent.ID, agent.TenantID, "hash-1390", "pending-1594"))
	at := time.Now()

	assert.ErrorIs(t, repo.PromotePendingToken(ctx, agent.ID, uuid.New(), "pending-1594", at), domain.ErrNotFound, "other tenant")
	assert.ErrorIs(t, repo.PromotePendingToken(ctx, uuid.New(), agent.TenantID, "pending-1594", at), domain.ErrNotFound, "unknown id")
	assert.ErrorIs(t, repo.PromotePendingToken(ctx, agent.ID, agent.TenantID, "other-hash", at), domain.ErrNotFound, "not the pending hash")
	assert.ErrorIs(t, repo.PromotePendingToken(ctx, agent.ID, agent.TenantID, "", at), domain.ErrNotFound, "empty hash")
	assert.Error(t, repo.PromotePendingToken(ctx, agent.ID, uuid.Nil, "pending-1594", at), "nil tenant is refused")

	row, err := repo.GetByID(ctx, agent.ID, agent.TenantID)
	require.NoError(t, err)
	assert.Equal(t, "hash-1390", row.TokenHash)
	assert.Equal(t, "pending-1594", row.PendingTokenHash)

	require.NoError(t, repo.Revoke(ctx, agent.ID, agent.TenantID))
	assert.ErrorIs(t, repo.PromotePendingToken(ctx, agent.ID, agent.TenantID, "pending-1594", at), domain.ErrNotFound, "revoked")
}

// Criterion 4: of N concurrent promotions of one hash, exactly one writes.
func TestPromotePendingToken_ConcurrentOneWinner_Postgres(t *testing.T) {
	repo, agent := pgAgentFixture(t)
	ctx := context.Background()
	require.NoError(t, repo.StagePendingToken(ctx, agent.ID, agent.TenantID, "hash-1390", "pending-1594"))

	const n = 8
	var won, lost atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch err := repo.PromotePendingToken(ctx, agent.ID, agent.TenantID, "pending-1594", time.Now()); err {
			case nil:
				won.Add(1)
			case domain.ErrNotFound:
				lost.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, won.Load())
	assert.EqualValues(t, n-1, lost.Load())
	row, err := repo.GetByID(ctx, agent.ID, agent.TenantID)
	require.NoError(t, err)
	assert.Equal(t, "pending-1594", row.TokenHash)
	assert.Empty(t, row.PendingTokenHash)
}

// Criterion 9: Revoke and Reenroll clear the pending hash.
func TestRevokeAndReenroll_ClearPendingToken_Postgres(t *testing.T) {
	repo, agent := pgAgentFixture(t)
	ctx := context.Background()

	require.NoError(t, repo.StagePendingToken(ctx, agent.ID, agent.TenantID, "hash-1390", "pending-a"))
	require.NoError(t, repo.Reenroll(ctx, reenrolled(agent)))
	row, err := repo.GetByID(ctx, agent.ID, agent.TenantID)
	require.NoError(t, err)
	assert.Equal(t, "new-hash-1402", row.TokenHash)
	assert.Empty(t, row.PendingTokenHash, "a re-enrolment supersedes a staged rotation")

	require.NoError(t, repo.StagePendingToken(ctx, agent.ID, agent.TenantID, "new-hash-1402", "pending-b"))
	require.NoError(t, repo.Revoke(ctx, agent.ID, agent.TenantID))
	row, err = repo.GetByID(ctx, agent.ID, agent.TenantID)
	require.NoError(t, err)
	assert.Equal(t, domain.AgentRevoked, row.Status)
	assert.Empty(t, row.PendingTokenHash)
	got, err := repo.GetByTokenHash(ctx, "pending-b")
	require.NoError(t, err)
	assert.Nil(t, got, "a revoked agent's pending token authenticates nothing")
}
