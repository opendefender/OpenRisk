// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package scanner

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/opendefender/openrisk/internal/domain"
	scanpkg "github.com/opendefender/openrisk/internal/scanner"
	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

// RotateAgentTokenResult is what a rotation returns to the agent, once. The push
// secret is not part of it: it does not rotate (D-139).
type RotateAgentTokenResult struct {
	Token           string    `json:"token"`
	ExpiresAt       time.Time `json:"expires_at"`
	RotateAfter     time.Time `json:"rotate_after"`
	RotateInSeconds int64     `json:"rotate_in_seconds"`
}

// RotateAgentTokenUseCase mints a fresh SCANNER_AGENT token for an authenticated
// agent and stages it as pending (D-139, #1594). The agent's current token stays
// valid until the pending one is first presented; that first use promotes it, so
// a response lost on the way never strands the agent.
type RotateAgentTokenUseCase struct {
	repo    domain.ScannerAgentRepository
	rsaKeys *authpkg.RSAKeys
	ttl     time.Duration
}

func NewRotateAgentTokenUseCase(repo domain.ScannerAgentRepository, rsaKeys *authpkg.RSAKeys) *RotateAgentTokenUseCase {
	return &RotateAgentTokenUseCase{repo: repo, rsaKeys: rsaKeys}
}

// WithTokenTTL overrides the agent token lifetime. Only a test sets it.
func (uc *RotateAgentTokenUseCase) WithTokenTTL(ttl time.Duration) *RotateAgentTokenUseCase {
	uc.ttl = ttl
	return uc
}

// Execute rotates the token of agent, the row that authenticated the request.
// The tenant and the subject of the new token come from that row, never from the
// request. The statement is guarded by agent.TokenHash, which authenticateAgent
// has set to the hash the agent presented (a promotion updates it in memory), so a
// revocation or a re-enrolment that committed meanwhile leaves no row to write
// and the caller gets ErrNotFound (the handler answers 401).
func (uc *RotateAgentTokenUseCase) Execute(ctx context.Context, agent *domain.ScannerAgent) (*RotateAgentTokenResult, error) {
	if agent == nil || agent.TenantID == uuid.Nil || agent.ID == uuid.Nil {
		return nil, domain.NewUnauthorizedError("unauthenticated agent")
	}
	ttl := uc.ttl
	if ttl <= 0 {
		ttl = scanpkg.AgentTokenTTL
	}
	token, err := scanpkg.MintAgentTokenWithTTL(uc.rsaKeys, agent.TenantID, agent.ID, ttl)
	if err != nil {
		return nil, domain.NewInternalError("mint agent token: " + err.Error())
	}
	now := time.Now()
	if err := uc.repo.StagePendingToken(ctx, agent.ID, agent.TenantID, agent.TokenHash, scanpkg.HashToken(token)); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.NewNotFoundError("agent", agent.ID)
		}
		return nil, domain.NewInternalError(err.Error())
	}
	return &RotateAgentTokenResult{
		Token:           token,
		ExpiresAt:       now.Add(ttl),
		RotateAfter:     now.Add(ttl / 2),
		RotateInSeconds: int64((ttl / 2) / time.Second),
	}, nil
}
