// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	scanapp "github.com/opendefender/openrisk/internal/application/scanner"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
	scanpkg "github.com/opendefender/openrisk/internal/scanner"
	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

// #1052 — scanner credentials are typed, and the scanner endpoints accept only
// the matching type with an exact scope.

// writeCountingRepo counts the rows a registration would have written.
type writeCountingRepo struct {
	*repository.GormScannerAgentRepository
	writes int
}

func (r *writeCountingRepo) Create(ctx context.Context, a *domain.ScannerAgent) error {
	r.writes++
	return r.GormScannerAgentRepository.Create(ctx, a)
}

func (r *writeCountingRepo) Reenroll(ctx context.Context, a *domain.ScannerAgent) error {
	r.writes++
	return r.GormScannerAgentRepository.Reenroll(ctx, a)
}

func registerHandler(t *testing.T) (*ScannerHandler, *writeCountingRepo, *authpkg.RSAKeys) {
	t.Helper()
	base := agentTestRepo(t)
	repo := &writeCountingRepo{GormScannerAgentRepository: base}
	keys := testSigningKeys(t)
	cipher, err := scanapp.NewCredentialCipher([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	h := &ScannerHandler{
		agentRepo: repo, rsaKeys: keys,
		register:  scanapp.NewRegisterAgentUseCase(repo, keys, cipher),
		heartbeat: scanapp.NewHeartbeatAgentUseCase(repo),
	}
	return h, repo, keys
}

func postRegister(t *testing.T, h *ScannerHandler, token string) (int, map[string]any) {
	t.Helper()
	app := fiber.New()
	app.Post("/scanner/agents/register", h.RegisterAgent)
	req := httptest.NewRequest("POST", "/scanner/agents/register", strings.NewReader(`{"name":"a","hostname":"h"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func TestRegisterAgent_Success(t *testing.T) {
	h, repo, keys := registerHandler(t)
	tenant, configID := uuid.New(), uuid.New()
	reg, err := scanpkg.MintRegistrationToken(keys, tenant, configID)
	require.NoError(t, err)

	status, body := postRegister(t, h, reg)
	require.Equal(t, 201, status, "%v", body)

	tok, _ := body["token"].(string)
	claims, err := authpkg.ValidateToken(keys, tok, nil)
	require.NoError(t, err)
	assert.Equal(t, authpkg.TokenTypeScannerAgent, claims.Type)

	agentMap, _ := body["agent"].(map[string]any)
	id, err := uuid.Parse(agentMap["id"].(string))
	require.NoError(t, err)
	row, err := repo.GetByID(context.Background(), id, tenant)
	require.NoError(t, err)
	require.NotNil(t, row.RegistrationConfigID)
	assert.Equal(t, configID, *row.RegistrationConfigID)
}

func TestRegisterAgent_Unauthorized(t *testing.T) {
	h, repo, keys := registerHandler(t)
	tenant := uuid.New()
	roles := map[uuid.UUID]string{tenant: "root"}
	session := func(perms []string) string {
		tok, _, err := authpkg.GenerateSessionAccessToken(keys, uuid.New(), tenant, roles, perms, nil, time.Hour, uuid.New())
		require.NoError(t, err)
		return tok
	}
	agentTok, err := scanpkg.MintAgentToken(keys, tenant, uuid.New())
	require.NoError(t, err)

	for name, tok := range map[string]string{
		"user with *":         session([]string{"*"}),
		"user with scanner:*": session([]string{"scanner:*"}),
		"agent token":         agentTok,
		"missing token":       "",
		"garbage":             "not-a-jwt",
	} {
		t.Run(name, func(t *testing.T) {
			status, _ := postRegister(t, h, tok)
			assert.Equal(t, 401, status)
		})
	}
	assert.Zero(t, repo.writes, "a refused registration must not create an agent row")
}

// D-138 (ii): an untyped agent token minted before the upgrade keeps working on
// the agent endpoints until it expires.
func TestAgentHeartbeat_LegacyAgentToken_DualAccept(t *testing.T) {
	repo := agentTestRepo(t)
	keys := testSigningKeys(t)
	agent := &domain.ScannerAgent{
		ID: uuid.New(), TenantID: uuid.New(), Name: "legacy",
		Status: domain.AgentOffline, PushSecretEnc: "secret", RegisteredAt: time.Now(),
	}
	legacy, _, err := authpkg.GenerateAccessToken(keys, agent.ID, agent.TenantID, nil,
		[]string{scanpkg.ScopeStream, scanpkg.ScopePush}, nil, time.Hour)
	require.NoError(t, err)
	agent.TokenHash = scanpkg.HashToken(legacy)
	require.NoError(t, repo.Create(context.Background(), agent))
	h := &ScannerHandler{agentRepo: repo, heartbeat: scanapp.NewHeartbeatAgentUseCase(repo), rsaKeys: keys}

	assert.Equal(t, 200, beat(t, h, legacy, ""))
}

// The validator refuses a user token before the hash lookup: planting the
// token's hash on an agent row does not help.
func TestAgentHeartbeat_UserToken_Unauthorized(t *testing.T) {
	repo := agentTestRepo(t)
	keys := testSigningKeys(t)
	tenant, user := uuid.New(), uuid.New()
	tok, _, err := authpkg.GenerateSessionAccessToken(keys, user, tenant,
		map[uuid.UUID]string{tenant: "root"}, []string{"*"}, nil, time.Hour, uuid.New())
	require.NoError(t, err)
	require.NoError(t, repo.Create(context.Background(), &domain.ScannerAgent{
		ID: user, TenantID: tenant, Name: "planted", Status: domain.AgentOffline,
		TokenHash: scanpkg.HashToken(tok), PushSecretEnc: "s", RegisteredAt: time.Now(),
	}))
	h := &ScannerHandler{agentRepo: repo, heartbeat: scanapp.NewHeartbeatAgentUseCase(repo), rsaKeys: keys}

	assert.Equal(t, 401, beat(t, h, tok, ""))
}
