// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package scanner

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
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

// RotationProofWindow is how far a rotation request's timestamp may sit from the
// server's clock. A host whose clock is further off cannot rotate.
const RotationProofWindow = 5 * time.Minute

// RotationProof is the signed body of a rotation request: proof that the caller
// holds the agent's push secret, not just a bearer token captured on the wire.
type RotationProof struct {
	Body      []byte // the raw request body
	Signature string // X-OpenRisk-Signature: HMAC-SHA256(push secret, Body), hex
}

type rotationBody struct {
	AgentID   string `json:"agent_id"`
	Timestamp string `json:"timestamp"` // RFC 3339
}

// ErrClockSkew is the Reason of the 401 a correctly signed rotation gets when its
// timestamp is outside RotationProofWindow, so the agent can tell a skewed clock
// from a revocation.
const ErrClockSkew = "clock_skew"

// RotateAgentTokenUseCase mints a fresh SCANNER_AGENT token for an authenticated
// agent and stages it as pending (D-139, #1594). The agent's current token stays
// valid until the pending one is first presented; that first use promotes it, so
// a response lost on the way never strands the agent.
type RotateAgentTokenUseCase struct {
	repo    domain.ScannerAgentRepository
	rsaKeys *authpkg.RSAKeys
	cipher  *CredentialCipher
	ttl     time.Duration
	now     func() time.Time
}

func NewRotateAgentTokenUseCase(repo domain.ScannerAgentRepository, rsaKeys *authpkg.RSAKeys, cipher *CredentialCipher) *RotateAgentTokenUseCase {
	return &RotateAgentTokenUseCase{repo: repo, rsaKeys: rsaKeys, cipher: cipher, now: time.Now}
}

// VerifyProof checks the signed body (the handler calls it before Execute and
// before spending the rate budget): HMAC under the agent's push secret, the
// agent id the row's own, a timestamp inside the window. The order matters: the
// clock-skew answer is only given to a caller that proved it holds the secret.
func (uc *RotateAgentTokenUseCase) VerifyProof(agent *domain.ScannerAgent, proof RotationProof) error {
	if agent == nil {
		return domain.NewUnauthorizedError("unauthenticated agent")
	}
	secret := ""
	if agent.PushSecretEnc != "" {
		if dec, err := uc.cipher.DecryptString(agent.PushSecretEnc); err == nil {
			secret = dec
		}
	}
	if secret == "" || proof.Signature == "" || !scanpkg.VerifyPushSignature(secret, proof.Body, proof.Signature) {
		return domain.NewUnauthorizedError("rotation request is not signed with the push secret")
	}
	var b rotationBody
	if err := json.Unmarshal(proof.Body, &b); err != nil || b.AgentID != agent.ID.String() {
		return domain.NewUnauthorizedError("rotation request names another agent")
	}
	ts, err := time.Parse(time.RFC3339, b.Timestamp)
	if err != nil {
		return domain.NewUnauthorizedError("rotation request has no valid timestamp")
	}
	if d := uc.now().Sub(ts); d > RotationProofWindow || d < -RotationProofWindow {
		return &domain.AppError{Err: domain.ErrUnauthorized, Message: ErrClockSkew, Reason: ErrClockSkew,
			Detail: "rotation timestamp outside the accepted window", Code: http.StatusUnauthorized}
	}
	return nil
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
	now := uc.now()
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
