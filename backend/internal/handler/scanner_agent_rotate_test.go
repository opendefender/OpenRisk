// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	scanapp "github.com/opendefender/openrisk/internal/application/scanner"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
	"github.com/opendefender/openrisk/internal/middleware"
	scanpkg "github.com/opendefender/openrisk/internal/scanner"
	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

// POST /scanner/agent/token/rotate (D-139, #1594).

const rotateTestSecret = "push-secret-1594"

type rotateEnv struct {
	h      *ScannerHandler
	repo   *repository.GormScannerAgentRepository
	keys   *authpkg.RSAKeys
	encSec string // rotateTestSecret, encrypted as the register use case stores it
}

// newRotateEnv wires the real use cases over the SQLite agent table. ttl, when
// positive, shortens the agent token lifetime.
func newRotateEnv(t *testing.T, ttl time.Duration) *rotateEnv {
	t.Helper()
	repo := agentTestRepo(t)
	keys := testSigningKeys(t)
	cipher, err := scanapp.NewCredentialCipher([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	rotate := scanapp.NewRotateAgentTokenUseCase(repo, keys, cipher)
	register := scanapp.NewRegisterAgentUseCase(repo, keys, cipher)
	if ttl > 0 {
		rotate.WithTokenTTL(ttl)
		register.WithTokenTTL(ttl)
	}
	h := (&ScannerHandler{
		agentRepo: repo, rsaKeys: keys, cipher: cipher,
		register: register, heartbeat: scanapp.NewHeartbeatAgentUseCase(repo),
	}).WithTokenRotation(rotate).WithHeartbeatLimiter(middleware.NewRateLimitStore())
	enc, err := cipher.EncryptString(rotateTestSecret)
	require.NoError(t, err)
	return &rotateEnv{h: h, repo: repo, keys: keys, encSec: enc}
}

type rotateReply struct {
	Status int
	Header map[string]string
	Raw    string
	Body   map[string]any
}

func (e *rotateEnv) call(t *testing.T, method, path, token string, body []byte, handler fiber.Handler) rotateReply {
	t.Helper()
	app := fiber.New()
	app.Add(method, path, handler)
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := app.Test(req, -1)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return rotateReply{
		Status: resp.StatusCode, Raw: string(raw), Body: out,
		Header: map[string]string{
			"Cache-Control": resp.Header.Get("Cache-Control"), "Retry-After": resp.Header.Get("Retry-After"),
		},
	}
}

// rotate sends a correctly signed rotation for the agent the token names.
func (e *rotateEnv) rotate(t *testing.T, token string) rotateReply {
	t.Helper()
	id := uuid.New().String()
	if claims, err := authpkg.ValidateToken(e.keys, token, nil); err == nil {
		id = claims.Sub.String()
	}
	body, sig := signedRotation(id, time.Now(), rotateTestSecret)
	return e.rotateRaw(t, token, body, sig)
}

func (e *rotateEnv) rotateRaw(t *testing.T, token string, body []byte, sig string) rotateReply {
	t.Helper()
	app := fiber.New()
	app.Post("/scanner/agent/token/rotate", e.h.AgentTokenRotate)
	req := httptest.NewRequest("POST", "/scanner/agent/token/rotate", bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	if sig != "" {
		req.Header.Set("X-OpenRisk-Signature", sig)
	}
	resp, err := app.Test(req, -1)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return rotateReply{Status: resp.StatusCode, Raw: string(raw), Body: out, Header: map[string]string{
		"Cache-Control": resp.Header.Get("Cache-Control"), "Retry-After": resp.Header.Get("Retry-After"),
	}}
}

func signedRotation(agentID string, at time.Time, secret string) ([]byte, string) {
	body, _ := json.Marshal(map[string]string{"agent_id": agentID, "timestamp": at.UTC().Format(time.RFC3339)})
	return body, scanpkg.SignPush(secret, body)
}

func (e *rotateEnv) beat(t *testing.T, token string) int {
	t.Helper()
	return e.call(t, "POST", "/scanner/agent/heartbeat", token, nil, e.h.AgentHeartbeat).Status
}

func (e *rotateEnv) seed(t *testing.T) (*domain.ScannerAgent, string) {
	t.Helper()
	agent, token := seedTokenAgent(t, e.repo, e.keys)
	agent.PushSecretEnc = e.encSec
	require.NoError(t, e.repo.Update(context.Background(), agent))
	return agent, token
}

func (e *rotateEnv) row(t *testing.T, a *domain.ScannerAgent) *domain.ScannerAgent {
	t.Helper()
	row, err := e.repo.GetByID(context.Background(), a.ID, a.TenantID)
	require.NoError(t, err)
	require.NotNil(t, row)
	return row
}

func tokenOf(t *testing.T, r rotateReply) string {
	t.Helper()
	tok, _ := r.Body["token"].(string)
	require.NotEmpty(t, tok, "no token in %s", r.Raw)
	return tok
}

// Criteria 1, 5, 19.
func TestRotateAgentToken_Success(t *testing.T) {
	e := newRotateEnv(t, 0)
	agent, old := e.seed(t)

	r := e.rotate(t, old)
	require.Equal(t, 200, r.Status, r.Raw)
	assert.Equal(t, "no-store", r.Header["Cache-Control"])

	token := tokenOf(t, r)
	claims, err := scanpkg.ValidateScannerToken(e.keys, token, scanpkg.ScopeStream, nil)
	require.NoError(t, err)
	assert.Equal(t, authpkg.TokenTypeScannerAgent, claims.Type, "typed SCANNER_AGENT, not the legacy shape")
	assert.Equal(t, agent.TenantID, claims.TenantID)
	assert.Equal(t, agent.ID, claims.Sub)

	assert.EqualValues(t, scanpkg.AgentTokenRotateAfter/time.Second, r.Body["rotate_in_seconds"])
	for _, f := range []string{"expires_at", "rotate_after"} {
		_, err := time.Parse(time.RFC3339, r.Body[f].(string))
		assert.NoError(t, err, f)
	}
	assert.NotContains(t, r.Body, "push_secret", "the push secret does not rotate")

	row := e.row(t, agent)
	assert.Equal(t, e.encSec, row.PushSecretEnc, "push secret unchanged")
	assert.Equal(t, scanpkg.HashToken(old), row.TokenHash, "the current token stays current until the new one is used")
	assert.Equal(t, scanpkg.HashToken(token), row.PendingTokenHash)

	// Criterion 19: no token, hash or secret in the body beyond the one token, and no hash.
	assert.NotContains(t, r.Raw, row.TokenHash)
	assert.NotContains(t, r.Raw, row.PendingTokenHash)
	assert.NotContains(t, r.Raw, "secret")
}

// Criterion 9 and the unknown-agent case: nothing is issued.
func TestRotateAgentToken_NotFound(t *testing.T) {
	e := newRotateEnv(t, 0)
	// A validly signed token for an agent that does not exist.
	ghost, err := scanpkg.MintAgentToken(e.keys, uuid.New(), uuid.New())
	require.NoError(t, err)
	r := e.rotate(t, ghost)
	assert.Equal(t, 401, r.Status)
	assert.NotContains(t, r.Body, "token")
}

// Criterion 16.
func TestRotateAgentToken_Unauthorized(t *testing.T) {
	e := newRotateEnv(t, 0)
	agent, good := e.seed(t)
	other := uuid.New()

	expired, _, err := authpkg.GenerateTypedToken(e.keys, agent.ID, agent.TenantID, nil,
		[]string{scanpkg.ScopeStream, scanpkg.ScopePush}, nil, -time.Minute, authpkg.TokenTypeScannerAgent)
	require.NoError(t, err)
	session, _, err := authpkg.GenerateSessionAccessToken(e.keys, uuid.New(), agent.TenantID,
		map[uuid.UUID]string{agent.TenantID: "root"}, []string{"*"}, nil, time.Hour, uuid.New())
	require.NoError(t, err)
	reg, err := scanpkg.MintRegistrationToken(e.keys, agent.TenantID, uuid.New())
	require.NoError(t, err)
	// Right agent id, wrong tenant claim, and its hash is on the row: only the
	// tenant/sub binding stops it.
	foreign, err := scanpkg.MintAgentToken(e.keys, other, agent.ID)
	require.NoError(t, err)
	bound := &domain.ScannerAgent{ID: uuid.New(), TenantID: uuid.New(), Name: "b", Status: domain.AgentOffline,
		PushSecretEnc: "s", RegisteredAt: time.Now(), TokenHash: scanpkg.HashToken(foreign)}
	require.NoError(t, e.repo.Create(context.Background(), bound))

	for name, tok := range map[string]string{
		"missing":              "",
		"garbage":              "not-a-jwt",
		"expired":              expired,
		"user session":         session,
		"registration token":   reg,
		"cross-tenant binding": foreign,
	} {
		t.Run(name, func(t *testing.T) {
			r := e.rotate(t, tok)
			assert.Equal(t, 401, r.Status)
			assert.NotContains(t, r.Body, "token")
		})
	}
	assert.Empty(t, e.row(t, agent).PendingTokenHash, "a refused rotation writes nothing")
	assert.Empty(t, e.row(t, bound).PendingTokenHash)
	assert.Equal(t, 200, e.beat(t, good), "the agent's own token is untouched")
}

// Criterion 2: old works until new is first used; new promotes; old then refused.
func TestRotateAgentToken_StagedPromotion(t *testing.T) {
	e := newRotateEnv(t, 0)
	agent, old := e.seed(t)
	next := tokenOf(t, e.rotate(t, old))

	assert.Equal(t, 200, e.beat(t, old), "the old token still works before the new one is used")
	assert.Equal(t, scanpkg.HashToken(old), e.row(t, agent).TokenHash)

	before := e.row(t, agent).TokenRotatedAt
	assert.Equal(t, 200, e.beat(t, next), "first use of the new token")
	row := e.row(t, agent)
	assert.Equal(t, scanpkg.HashToken(next), row.TokenHash)
	assert.Empty(t, row.PendingTokenHash)
	assert.True(t, row.TokenRotatedAt.After(before), "token_rotated_at is set")

	assert.Equal(t, 401, e.beat(t, old), "the old token is refused once the new one is current")
	assert.Equal(t, 200, e.beat(t, next))
}

// Criterion 3: a second rotate with the old token overwrites the pending hash.
func TestRotateAgentToken_SecondRotateOverwritesPending(t *testing.T) {
	e := newRotateEnv(t, 0)
	agent, old := e.seed(t)
	first := tokenOf(t, e.rotate(t, old))
	second := tokenOf(t, e.rotate(t, old))
	require.NotEqual(t, first, second)

	assert.Equal(t, scanpkg.HashToken(second), e.row(t, agent).PendingTokenHash)
	assert.Equal(t, 401, e.beat(t, first), "the earlier pending token is dead")
	assert.Equal(t, 200, e.beat(t, second))
	assert.Equal(t, scanpkg.HashToken(second), e.row(t, agent).TokenHash)
}

// Rotating with the pending token promotes it and stages the next one on top.
func TestRotateAgentToken_RotateWithPendingTokenPromotesFirst(t *testing.T) {
	e := newRotateEnv(t, 0)
	agent, old := e.seed(t)
	next := tokenOf(t, e.rotate(t, old))
	third := tokenOf(t, e.rotate(t, next))

	row := e.row(t, agent)
	assert.Equal(t, scanpkg.HashToken(next), row.TokenHash)
	assert.Equal(t, scanpkg.HashToken(third), row.PendingTokenHash)
	assert.Equal(t, 401, e.beat(t, old))
}

// promoteAfterLookup promotes the pending token right after the first lookup,
// which is the window a concurrent first request lives in.
type promoteAfterLookup struct {
	*repository.GormScannerAgentRepository
	once sync.Once
}

func (r *promoteAfterLookup) GetByTokenHash(ctx context.Context, hash string) (*domain.ScannerAgent, error) {
	agent, err := r.GormScannerAgentRepository.GetByTokenHash(ctx, hash)
	if agent != nil && agent.PendingTokenHash == hash {
		r.once.Do(func() {
			_ = r.GormScannerAgentRepository.PromotePendingToken(ctx, agent.ID, agent.TenantID, hash, time.Now())
		})
	}
	return agent, err
}

// Criterion 4: two first requests with the same pending token are both accepted
// and the row ends with one current hash.
func TestRotateAgentToken_ConcurrentFirstUse(t *testing.T) {
	t.Run("lost the promotion race, re-lookup accepts", func(t *testing.T) {
		e := newRotateEnv(t, 0)
		agent, old := e.seed(t)
		next := tokenOf(t, e.rotate(t, old))
		e.h.agentRepo = &promoteAfterLookup{GormScannerAgentRepository: e.repo}

		assert.Equal(t, 200, e.beat(t, next))
		row := e.row(t, agent)
		assert.Equal(t, scanpkg.HashToken(next), row.TokenHash)
		assert.Empty(t, row.PendingTokenHash)
	})
	t.Run("parallel requests", func(t *testing.T) {
		e := newRotateEnv(t, 0)
		agent, old := e.seed(t)
		next := tokenOf(t, e.rotate(t, old))

		const n = 8
		codes := make([]int, n)
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes[i] = e.beat(t, next)
			}()
		}
		wg.Wait()
		for i, c := range codes {
			assert.Equal(t, 200, c, "request %d", i)
		}
		row := e.row(t, agent)
		assert.Equal(t, scanpkg.HashToken(next), row.TokenHash)
		assert.Empty(t, row.PendingTokenHash)
	})
}

// Criterion 9: a revoked agent cannot rotate, its pending token is dead, and no
// agent endpoint answers it.
func TestRotateAgentToken_RevokedAgentIsRefused(t *testing.T) {
	e := newRotateEnv(t, 0)
	agent, old := e.seed(t)
	pending := tokenOf(t, e.rotate(t, old))
	require.NoError(t, e.repo.Revoke(context.Background(), agent.ID, agent.TenantID))

	row := e.row(t, agent)
	assert.Equal(t, domain.AgentRevoked, row.Status)
	assert.Empty(t, row.PendingTokenHash, "Revoke clears the pending hash")

	for name, tok := range map[string]string{"current token": old, "pending token": pending} {
		r := e.rotate(t, tok)
		assert.Equal(t, 401, r.Status, "rotate with the %s", name)
		assert.NotContains(t, r.Body, "token")
		assert.Equal(t, 401, e.beat(t, tok), "heartbeat with the %s", name)
		assert.Equal(t, 401, e.call(t, "POST", "/scanner/agent/push", tok, []byte(`{}`), e.h.AgentPush).Status)
		assert.Equal(t, 401, e.call(t, "GET", "/scanner/agent/stream", tok, nil, e.h.AgentStream).Status)
	}
	assert.Empty(t, e.row(t, agent).PendingTokenHash)
}

// A revocation that commits between authentication and the write issues nothing.
func TestRotateAgentToken_RevokedBetweenAuthAndWrite(t *testing.T) {
	e := newRotateEnv(t, 0)
	agent, old := e.seed(t)
	e.h.agentRepo = revokeAfterLookup{e.repo, t}

	r := e.rotate(t, old)
	assert.Equal(t, 401, r.Status)
	assert.NotContains(t, r.Body, "token")
	assert.Empty(t, e.row(t, agent).PendingTokenHash)
}

// Criterion 15: a legacy untyped token is exchanged for a typed one.
func TestRotateAgentToken_LegacyTokenReceivesTypedToken(t *testing.T) {
	e := newRotateEnv(t, 0)
	agent := &domain.ScannerAgent{ID: uuid.New(), TenantID: uuid.New(), Name: "legacy",
		Status: domain.AgentOffline, PushSecretEnc: e.encSec, RegisteredAt: time.Now()}
	legacy, _, err := authpkg.GenerateAccessToken(e.keys, agent.ID, agent.TenantID, nil,
		[]string{scanpkg.ScopeStream, scanpkg.ScopePush}, nil, time.Hour)
	require.NoError(t, err)
	agent.TokenHash = scanpkg.HashToken(legacy)
	require.NoError(t, e.repo.Create(context.Background(), agent))

	r := e.rotate(t, legacy)
	require.Equal(t, 200, r.Status, r.Raw)
	claims, err := authpkg.ValidateToken(e.keys, tokenOf(t, r), nil)
	require.NoError(t, err)
	assert.Equal(t, authpkg.TokenTypeScannerAgent, claims.Type)
}

// Criterion 17: 6 per hour per agent, 429 with Retry-After, keyed per agent.
func TestRotateAgentToken_RateLimitedPerAgent(t *testing.T) {
	e := newRotateEnv(t, 0)
	_, a := e.seed(t)
	_, b := e.seed(t)

	for i := 1; i <= 6; i++ {
		require.Equal(t, 200, e.rotate(t, a).Status, "rotation %d", i)
	}
	over := e.rotate(t, a)
	assert.Equal(t, 429, over.Status, "the 7th inside an hour")
	assert.NotEmpty(t, over.Header["Retry-After"])
	assert.NotContains(t, over.Body, "token")
	assert.Equal(t, 200, e.rotate(t, b).Status, "another agent has its own budget")
	// Unauthenticated calls never spend an agent's budget.
	assert.Equal(t, 401, e.rotate(t, "").Status)
}

// The bearer token alone is not enough: the body must be signed with the push
// secret, name this agent and carry a fresh timestamp. Nothing is staged and no
// rotation budget is spent on a refusal.
func TestRotateAgentToken_RequiresSignedProof(t *testing.T) {
	e := newRotateEnv(t, 0)
	agent, tok := e.seed(t)
	now := time.Now()
	good, goodSig := signedRotation(agent.ID.String(), now, rotateTestSecret)
	otherAgent, otherSig := signedRotation(uuid.New().String(), now, rotateTestSecret)
	stale, staleSig := signedRotation(agent.ID.String(), now.Add(-6*time.Minute), rotateTestSecret)
	future, futureSig := signedRotation(agent.ID.String(), now.Add(6*time.Minute), rotateTestSecret)
	wrongKey, wrongKeySig := signedRotation(agent.ID.String(), now, "not-the-push-secret")
	junk := []byte("not json")
	badTS, _ := json.Marshal(map[string]string{"agent_id": agent.ID.String(), "timestamp": "yesterday"})

	cases := map[string]struct {
		body []byte
		sig  string
		skew bool
	}{
		"unsigned":                  {good, "", false},
		"empty body":                {nil, "", false},
		"bad signature":             {good, strings.Repeat("0", 64), false},
		"signed with a wrong key":   {wrongKey, wrongKeySig, false},
		"signature of another body": {good, otherSig, false},
		"wrong agent_id":            {otherAgent, otherSig, false},
		"not json, signed":          {junk, scanpkg.SignPush(rotateTestSecret, junk), false},
		"bad timestamp":             {badTS, scanpkg.SignPush(rotateTestSecret, badTS), false},
		"stale timestamp":           {stale, staleSig, true},
		"future timestamp":          {future, futureSig, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := e.rotateRaw(t, tok, c.body, c.sig)
			assert.Equal(t, 401, r.Status, r.Raw)
			assert.NotContains(t, r.Body, "token")
			if c.skew {
				assert.Equal(t, "clock_skew", r.Body["error"], "a signed request with a bad clock is told so")
			} else {
				assert.NotEqual(t, "clock_skew", r.Body["error"])
			}
		})
	}
	assert.Empty(t, e.row(t, agent).PendingTokenHash, "nothing staged")

	// The refusals above spent no budget: all 6 rotations still go through.
	for i := 1; i <= 6; i++ {
		require.Equal(t, 200, e.rotate(t, tok).Status, "rotation %d", i)
	}
	// A valid proof past the budget is a 429, not a proof failure.
	assert.Equal(t, 429, e.rotateRaw(t, tok, good, goodSig).Status)
}

func TestRotateAgentToken_WithoutUseCaseAnswers503(t *testing.T) {
	e := newRotateEnv(t, 0)
	_, tok := e.seed(t)
	e.h.rotate = nil
	assert.Equal(t, 503, e.rotate(t, tok).Status)
}

// Criteria 6 (server side) and 2: enrol, rotate at half the lifetime, promote,
// let the first token's own exp pass. The old token is refused, the new works.
// A 3 s TTL stands in for 7 days; the clock is the real one because the JWT
// library validates exp against it.
func TestRotateAgentToken_AgentOutlivesOriginalExpiry(t *testing.T) {
	if testing.Short() {
		t.Skip("waits 3 s of wall clock")
	}
	const ttl = 3 * time.Second
	e := newRotateEnv(t, ttl)
	tenant, cfg := uuid.New(), uuid.New()
	reg, err := scanpkg.MintRegistrationToken(e.keys, tenant, cfg)
	require.NoError(t, err)

	start := time.Now()
	r := e.call(t, "POST", "/scanner/agents/register", reg, []byte(`{"name":"a","hostname":"h"}`), e.h.RegisterAgent)
	require.Equal(t, 201, r.Status, r.Raw)
	assert.EqualValues(t, 1, r.Body["rotate_in_seconds"], "half of 3 s, whole seconds")
	original := tokenOf(t, r)
	origClaims, err := authpkg.ValidateToken(e.keys, original, nil)
	require.NoError(t, err)
	origExp := origClaims.ExpiresAt.Time

	// The agent's tick fires after rotate_after (half the TTL) and renews.
	time.Sleep(1500 * time.Millisecond)
	assert.Equal(t, 200, e.beat(t, original), "still inside the original lifetime")
	secret, _ := r.Body["push_secret"].(string)
	body, sig := signedRotation(origClaims.Sub.String(), time.Now(), secret)
	next := tokenOf(t, e.rotateRaw(t, original, body, sig))
	assert.Equal(t, 200, e.beat(t, next), "the new token promotes on first use")

	// Wait for the original token's own exp to pass.
	time.Sleep(time.Until(origExp.Add(300 * time.Millisecond)))
	require.True(t, time.Now().After(origExp))
	require.Less(t, time.Since(start), ttl+time.Second)

	assert.Equal(t, 401, e.beat(t, original), "the original token is refused")
	assert.Equal(t, 200, e.beat(t, next), "the rotated agent keeps working past the original expiry")
}
