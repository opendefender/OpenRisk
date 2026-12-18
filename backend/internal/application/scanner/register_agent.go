// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package scanner

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/opendefender/openrisk/internal/domain"
	scanpkg "github.com/opendefender/openrisk/internal/scanner"
	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

// RegisterAgentInput is the Agent's registration payload. TenantID and ConfigID
// come from the validated 24h registration token, never from the body.
type RegisterAgentInput struct {
	TenantID uuid.UUID
	ConfigID *uuid.UUID
	Name     string
	Version  string
	IP       string
	Hostname string
	OS       string
}

// RegisterAgentResult is returned ONCE to the Agent. Token and PushSecret are
// shown only here; the SaaS stores only their hash / ciphertext.
type RegisterAgentResult struct {
	Agent       *domain.ScannerAgent `json:"agent"`
	Token       string               `json:"token"`        // scoped scanner JWT (7d)
	PushSecret  string               `json:"push_secret"`  // HMAC key for signing pushes
	ExpiresAt   time.Time            `json:"expires_at"`   // when the token stops being accepted
	RotateAfter time.Time            `json:"rotate_after"` // when the agent should rotate it (half the TTL)
	// RotateInSeconds is RotateAfter relative to issue: the agent adds it to its
	// own clock, so skew with the server has no effect (D-139).
	RotateInSeconds int64 `json:"rotate_in_seconds"`
}

// RegisterAgentUseCase enrols (or re-enrols) an on-prem Agent: it mints the
// scoped token + HMAC push secret, stores their hash/ciphertext, and marks the
// Agent online. Re-running the installer on the same host re-registers (rotates
// the token) rather than creating a duplicate.
type RegisterAgentUseCase struct {
	repo    domain.ScannerAgentRepository
	rsaKeys *authpkg.RSAKeys
	cipher  *CredentialCipher
	ttl     time.Duration
}

// WithTokenTTL overrides the agent token lifetime. Only a test sets it, to cross
// the expiry without waiting seven days.
func (uc *RegisterAgentUseCase) WithTokenTTL(ttl time.Duration) *RegisterAgentUseCase {
	uc.ttl = ttl
	return uc
}

func (uc *RegisterAgentUseCase) tokenTTL() time.Duration {
	if uc.ttl > 0 {
		return uc.ttl
	}
	return scanpkg.AgentTokenTTL
}

func NewRegisterAgentUseCase(repo domain.ScannerAgentRepository, rsaKeys *authpkg.RSAKeys, cipher *CredentialCipher) *RegisterAgentUseCase {
	return &RegisterAgentUseCase{repo: repo, rsaKeys: rsaKeys, cipher: cipher}
}

func (uc *RegisterAgentUseCase) Execute(ctx context.Context, in RegisterAgentInput) (*RegisterAgentResult, error) {
	if in.TenantID == uuid.Nil {
		return nil, domain.NewUnauthorizedError("missing tenant")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = strings.TrimSpace(in.Hostname)
	}
	if name == "" {
		name = "OpenRisk Agent"
	}

	agent, err := uc.findReenrollable(ctx, in)
	if err != nil {
		return nil, domain.NewInternalError(err.Error())
	}

	now := time.Now()
	isNew := agent == nil
	if isNew {
		agent = &domain.ScannerAgent{
			ID:                   uuid.New(),
			TenantID:             in.TenantID,
			RegistrationConfigID: in.ConfigID,
			RegisteredAt:         now,
		}
	}
	agent.Name = name
	agent.Version = in.Version
	agent.IP = in.IP
	agent.Hostname = in.Hostname
	agent.OS = in.OS
	agent.Status = domain.AgentOnline
	agent.LastHeartbeat = now
	agent.TokenRotatedAt = now

	// Mint the scoped token and per-agent HMAC push secret.
	ttl := uc.tokenTTL()
	token, err := scanpkg.MintAgentTokenWithTTL(uc.rsaKeys, in.TenantID, agent.ID, ttl)
	if err != nil {
		return nil, domain.NewInternalError("mint agent token: " + err.Error())
	}
	pushSecret, err := scanpkg.GenerateHMACSecret()
	if err != nil {
		return nil, domain.NewInternalError("generate push secret: " + err.Error())
	}
	pushSecretEnc, err := uc.cipher.EncryptString(pushSecret)
	if err != nil {
		return nil, err
	}
	agent.TokenHash = scanpkg.HashToken(token)
	// A re-enrolment supersedes any rotation that was staged (D-139).
	agent.PendingTokenHash = ""
	agent.PushSecretEnc = pushSecretEnc

	if isNew {
		if err := uc.repo.Create(ctx, agent); err != nil {
			return nil, domain.NewInternalError(err.Error())
		}
	} else {
		// Guarded on status<>'revoked': a revocation that committed after
		// findReenrollable read the row wins, and the installer retries into a
		// fresh agent row (#1402).
		if err := uc.repo.Reenroll(ctx, agent); err != nil {
			if errors.Is(err, domain.ErrConflict) {
				return nil, &domain.AppError{
					Err: domain.ErrConflict, Message: "agent was revoked during enrolment, register again",
					Code: http.StatusConflict,
				}
			}
			return nil, domain.NewInternalError(err.Error())
		}
	}

	result := &RegisterAgentResult{
		Agent:           agent,
		Token:           token,
		PushSecret:      pushSecret,
		ExpiresAt:       now.Add(ttl),
		RotateAfter:     now.Add(ttl / 2),
		RotateInSeconds: int64((ttl / 2) / time.Second),
	}
	// Strip secrets from the embedded agent copy (they live only in Token/PushSecret).
	result.Agent.TokenHash = ""
	result.Agent.PendingTokenHash = ""
	result.Agent.PushSecretEnc = ""
	return result, nil
}

// findReenrollable returns a non-revoked agent on the same host+config to update
// in place (Agent restart / installer re-run), or nil to create a fresh one.
func (uc *RegisterAgentUseCase) findReenrollable(ctx context.Context, in RegisterAgentInput) (*domain.ScannerAgent, error) {
	if strings.TrimSpace(in.Hostname) == "" {
		return nil, nil
	}
	agents, err := uc.repo.List(ctx, in.TenantID)
	if err != nil {
		return nil, err
	}
	for i := range agents {
		a := agents[i]
		if a.Status == domain.AgentRevoked {
			continue
		}
		if !strings.EqualFold(a.Hostname, in.Hostname) {
			continue
		}
		if in.ConfigID != nil && a.RegistrationConfigID != nil && *a.RegistrationConfigID != *in.ConfigID {
			continue
		}
		return &agents[i], nil
	}
	return nil, nil
}
