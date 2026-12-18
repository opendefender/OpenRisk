// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	invapp "github.com/opendefender/openrisk/internal/application/inventory"
	scanapp "github.com/opendefender/openrisk/internal/application/scanner"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/middleware"
	scanpkg "github.com/opendefender/openrisk/internal/scanner"
)

// bearerToken extracts a "Bearer <token>" value, or "" if absent/malformed.
func bearerToken(c *fiber.Ctx) string {
	h := c.Get("Authorization")
	parts := strings.SplitN(h, " ", 2)
	if len(parts) != 2 || parts[0] != "Bearer" {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

// authenticateAgent authenticates an on-prem Agent for the stream/push endpoints.
// It is called INLINE by those handlers (not as Fiber middleware) so the agent
// routes can be mounted ahead of the /api/v1 user-token middleware without
// inheriting it. Returns (agent, true) on success; on failure it has already
// written the 401/500 response and returns (nil, false).
//
// Steps: (1) validate the RS256 scanner token: type plus exact scope (#1052); (2) resolve the
// Agent by its token hash — a revoked/rotated token has no matching hash, so
// the hash check stays the revocation check; (3) bind token identity
// (tenant + subject) to the resolved Agent; (4) if the token is the agent's
// PENDING one (D-139), promote it: its first use makes it current.
func (h *ScannerHandler) authenticateAgent(c *fiber.Ctx, requiredScope string) (*domain.ScannerAgent, bool) {
	token := bearerToken(c)
	if token == "" {
		_ = c.Status(401).JSON(fiber.Map{"error": "missing agent token"})
		return nil, false
	}
	claims, err := scanpkg.ValidateScannerToken(h.rsaKeys, token, requiredScope, h.blacklist)
	if err != nil {
		_ = c.Status(401).JSON(fiber.Map{"error": "invalid or unscoped agent token"})
		return nil, false
	}
	agent, err := h.agentRepo.GetByTokenHash(c.UserContext(), scanpkg.HashToken(token))
	if err != nil {
		_ = c.Status(500).JSON(fiber.Map{"error": "agent lookup failed"})
		return nil, false
	}
	if agent == nil {
		_ = c.Status(401).JSON(fiber.Map{"error": "agent unknown or revoked"})
		return nil, false
	}
	if agent.TenantID != claims.TenantID || agent.ID != claims.Sub {
		_ = c.Status(401).JSON(fiber.Map{"error": "token/agent mismatch"})
		return nil, false
	}
	hash := scanpkg.HashToken(token)
	if agent.TokenHash != hash {
		promoted, ok := h.promotePending(c, agent, hash)
		if !ok {
			return nil, false
		}
		agent = promoted
	}
	return agent, true
}

// promotePending makes the agent's pending token current on its first use
// (D-139). When the guarded UPDATE matches no row, a concurrent request may have
// promoted the same token first: the agent is read once more and accepted only
// if the token is now its current one. Anything else is a 401, which covers a
// revocation, a pending token overwritten by a later rotation and a stale token.
// On success the returned agent holds the presented hash as TokenHash, so the
// liveness writes and the stream check stay keyed to the current token.
func (h *ScannerHandler) promotePending(c *fiber.Ctx, agent *domain.ScannerAgent, hash string) (*domain.ScannerAgent, bool) {
	if agent.PendingTokenHash == "" || agent.PendingTokenHash != hash {
		_ = c.Status(401).JSON(fiber.Map{"error": "agent unknown or revoked"})
		return nil, false
	}
	ctx := c.UserContext()
	err := h.agentRepo.PromotePendingToken(ctx, agent.ID, agent.TenantID, hash, time.Now())
	if err == nil {
		agent.TokenHash, agent.PendingTokenHash = hash, ""
		return agent, true
	}
	if !errors.Is(err, domain.ErrNotFound) {
		_ = c.Status(500).JSON(fiber.Map{"error": "agent lookup failed"})
		return nil, false
	}
	fresh, err := h.agentRepo.GetByTokenHash(ctx, hash)
	if err != nil {
		_ = c.Status(500).JSON(fiber.Map{"error": "agent lookup failed"})
		return nil, false
	}
	if fresh == nil || fresh.ID != agent.ID || fresh.TenantID != agent.TenantID || fresh.TokenHash != hash {
		_ = c.Status(401).JSON(fiber.Map{"error": "agent unknown or revoked"})
		return nil, false
	}
	return fresh, true
}

// --- Register --------------------------------------------------------------

type registerAgentInput struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
}

// RegisterAgent POST /scanner/agents/register — the Agent's first contact.
// Authenticated by the 24h registration token (scope scanner:register); the
// tenant and config come from the token, never the body.
func (h *ScannerHandler) RegisterAgent(c *fiber.Ctx) error {
	token := bearerToken(c)
	if token == "" {
		return c.Status(401).JSON(fiber.Map{"error": "missing registration token"})
	}
	claims, err := scanpkg.ValidateScannerToken(h.rsaKeys, token, scanpkg.ScopeRegister, h.blacklist)
	if err != nil {
		return c.Status(401).JSON(fiber.Map{"error": "invalid or expired registration token"})
	}
	in := new(registerAgentInput)
	if err := c.BodyParser(in); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid input format"})
	}

	// The validator guarantees a non-nil subject: the registration token carries
	// the config ID in it.
	result, err := h.register.Execute(c.UserContext(), scanapp.RegisterAgentInput{
		TenantID: claims.TenantID,
		ConfigID: &claims.Sub,
		Name:     in.Name,
		Version:  in.Version,
		IP:       c.IP(),
		Hostname: in.Hostname,
		OS:       in.OS,
	})
	if err != nil {
		return writeAppError(c, err)
	}
	// Token + push_secret are shown exactly once, here.
	return c.Status(201).JSON(result)
}

// --- Stream ----------------------------------------------------------------

// AgentStream GET /scanner/agent/stream — SSE of queued jobs + keepalive.
// Connecting marks the Agent online; disconnecting marks it offline.
func (h *ScannerHandler) AgentStream(c *fiber.Ctx) error {
	agent, ok := h.authenticateAgent(c, scanpkg.ScopeStream)
	if !ok {
		return nil // response already written
	}
	// Mark online on connect (best-effort).
	_ = h.heartbeat.Execute(c.UserContext(), agent, domain.AgentOnline)

	tenantID, agentID, tokenHash := agent.TenantID, agent.ID, agent.TokenHash
	preamble := h.queuedJobFrames(c.UserContext(), agent)
	h.streamChannel(c, scanpkg.AgentJobChannel(tenantID), channelStream{
		onClose: func() {
			// On disconnect, mark offline. Detached context (the request is
			// gone), bounded so a stalled database cannot pin the goroutine.
			ctx, cancel := context.WithTimeout(context.Background(), agentStreamDBTimeout)
			defer cancel()
			h.markAgentStreamClosed(ctx, agentID, tenantID, tokenHash)
		},
		preamble: preamble,
		// The agent token has no jti, so the session revocation check never
		// applies to it. Re-reading the agent on each tick is what bounds a
		// revoked agent's stream to one keepalive interval (#962).
		stillAuthorized: func() bool {
			ctx, cancel := context.WithTimeout(context.Background(), agentStreamDBTimeout)
			defer cancel()
			_, ok := h.agentStillValid(ctx, agentID, tenantID, tokenHash)
			return ok
		},
	})
	return nil
}

// agentStreamDBTimeout bounds the agent re-reads a live stream makes. A lookup
// that times out counts as "not valid", so the stream closes and the agent
// reconnects through authenticateAgent.
const agentStreamDBTimeout = 5 * time.Second

// markAgentStreamClosed marks the agent offline when its stream ends.
//
// The row is re-read rather than written from a copy taken at connect: that
// copy still holds the token hash and push secret, and writing it back after a
// revocation restored both, which undid the revocation (#962). An agent that
// was revoked or re-registered meanwhile is left as it is.
func (h *ScannerHandler) markAgentStreamClosed(ctx context.Context, agentID, tenantID uuid.UUID, tokenHash string) {
	fresh, ok := h.agentStillValid(ctx, agentID, tenantID, tokenHash)
	if !ok {
		return
	}
	_ = h.heartbeat.Execute(ctx, fresh, domain.AgentOffline)
}

// agentStillValid re-reads the agent and reports whether the token its stream
// authenticated with is still the agent's current one. Revocation clears the
// hash and a re-registration replaces it, so either ends the stream. A lookup
// error answers false: the stream closes and the agent reconnects through
// authenticateAgent, which is the check that decides.
func (h *ScannerHandler) agentStillValid(ctx context.Context, agentID, tenantID uuid.UUID, tokenHash string) (*domain.ScannerAgent, bool) {
	agent, err := h.agentRepo.GetByID(ctx, agentID, tenantID)
	if err != nil || agent == nil {
		return nil, false
	}
	if agent.Status == domain.AgentRevoked || agent.TokenHash == "" || agent.TokenHash != tokenHash {
		return nil, false
	}
	return agent, true
}

// queuedJobFrames returns the tenant's still-queued agent jobs as pre-serialised
// SSE dispatch payloads. Delivered as the stream preamble so a job never gets
// lost to a reconnect gap. Cloud jobs are excluded (they never go to agents).
func (h *ScannerHandler) queuedJobFrames(ctx context.Context, agent *domain.ScannerAgent) []string {
	jobs, err := h.jobRepo.ListByStatus(ctx, agent.TenantID, domain.ScanQueued)
	if err != nil {
		return nil
	}
	frames := make([]string, 0, len(jobs))
	for _, j := range jobs {
		if !j.Provider.IsAgentBased() {
			continue
		}
		payload, err := json.Marshal(scanpkg.AgentJobDispatch{
			Type:     "scan.job",
			JobID:    j.ID,
			ConfigID: j.ConfigID,
			TenantID: j.TenantID,
			Provider: string(j.Provider),
			// A replayed job keeps the type it was queued with (#1164).
			ScanType: string(j.ScanType),
			Targets:  j.Targets,
		})
		if err == nil {
			frames = append(frames, string(payload))
		}
	}
	// An inventory job asked while this agent was reconnecting (#910).
	if h.redis != nil {
		if job, err := h.redis.Get(ctx, invapp.PendingKey(agent.ID.String())); err == nil && job != "" {
			if jobID, err := uuid.Parse(job); err == nil {
				payload, err := json.Marshal(scanpkg.AgentJobDispatch{
					Type: "inventory.job", JobID: jobID, TenantID: agent.TenantID,
					AgentIDs: []string{agent.ID.String()},
				})
				if err == nil {
					frames = append(frames, string(payload))
				}
			}
		}
	}
	return frames
}

// agentHeartbeatLimit is the heartbeats one agent may send per minute (#1390).
const agentHeartbeatLimit = 12

// AgentHeartbeat POST /scanner/agent/heartbeat — keeps the Agent marked online
// between scans (the SSE connect only refreshes liveness once). Scoped token.
func (h *ScannerHandler) AgentHeartbeat(c *fiber.Ctx) error {
	agent, ok := h.authenticateAgent(c, scanpkg.ScopeStream)
	if !ok {
		return nil
	}
	// Per agent, after authentication: the route sits outside the user
	// middleware and an agent beats about once a minute.
	if h.heartbeatLimiter != nil && !h.heartbeatLimiter.IsAllowed(
		"scanner-agent-heartbeat:"+agent.ID.String(), agentHeartbeatLimit, time.Minute) {
		return writeAppError(c, domain.NewRateLimitError("too many heartbeats",
			middleware.RetryAfter(time.Now(), time.Minute)))
	}
	status := domain.AgentOnline
	if s := c.Query("status"); s == string(domain.AgentScanning) {
		status = domain.AgentScanning
	}
	if err := h.heartbeat.Execute(c.UserContext(), agent, status); err != nil {
		return writeAppError(c, err)
	}
	return c.JSON(fiber.Map{"ok": true})
}

// agentRotateLimit is the rotations one agent may make per hour (D-139). A
// healthy agent rotates twice a week; the budget is for retries.
const agentRotateLimit = 6

// AgentTokenRotate POST /scanner/agent/token/rotate — a running agent renews its
// own token (D-139, #1594). Authenticated exactly like the heartbeat, so a
// revoked agent matches no row and cannot rotate. The new token is staged as
// pending: the agent's current one keeps working until the new one is first
// presented. The tenant and subject of the new token are the authenticated
// row's, never the request's. The response carries a credential and is never
// cached; nothing secret is logged.
func (h *ScannerHandler) AgentTokenRotate(c *fiber.Ctx) error {
	agent, ok := h.authenticateAgent(c, scanpkg.ScopeStream)
	if !ok {
		return nil // response already written
	}
	if h.rotate == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "token rotation not enabled"})
	}
	// The signed body proves the caller holds the push secret, which a bearer
	// token captured on the wire does not. The use case verifies it and stages
	// nothing on failure.
	proof := scanapp.RotationProof{Body: c.Body(), Signature: c.Get("X-OpenRisk-Signature")}
	if err := h.rotate.VerifyProof(agent, proof); err != nil {
		return writeAppError(c, err)
	}
	// Per agent, after authentication AND proof: one agent cannot spend another's
	// budget, and a thief holding only the bearer token cannot burn the real
	// agent's budget with unsigned attempts.
	if h.heartbeatLimiter != nil && !h.heartbeatLimiter.IsAllowed(
		"scanner-agent-rotate:"+agent.ID.String(), agentRotateLimit, time.Hour) {
		return writeAppError(c, domain.NewRateLimitError("too many token rotations",
			middleware.RetryAfter(time.Now(), time.Hour)))
	}
	result, err := h.rotate.Execute(c.UserContext(), agent)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			// Revoked or replaced between authentication and the write.
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "agent unknown or revoked"})
		}
		return writeAppError(c, err)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(result)
}

// --- Push ------------------------------------------------------------------

type pushResultsInput struct {
	JobID    string                     `json:"job_id"`
	Assets   []scanpkg.AssetDiscovery   `json:"assets"`
	Findings []scanpkg.FindingDiscovery `json:"findings"`
	Errors   []string                   `json:"errors"`
}

// AgentPush POST /scanner/agent/push — receive an Agent's scan results.
// Requires the scanner:push scope AND a valid HMAC-SHA256 body signature
// (X-OpenRisk-Signature) using the Agent's per-agent push secret.
func (h *ScannerHandler) AgentPush(c *fiber.Ctx) error {
	agent, ok := h.authenticateAgent(c, scanpkg.ScopePush)
	if !ok {
		return nil // response already written
	}

	body := c.Body()
	sig := c.Get("X-OpenRisk-Signature")
	secret, err := h.cipher.DecryptString(agent.PushSecretEnc)
	if err != nil || secret == "" {
		return c.Status(401).JSON(fiber.Map{"error": "agent push secret unavailable"})
	}
	if sig == "" || !scanpkg.VerifyPushSignature(secret, body, sig) {
		return c.Status(401).JSON(fiber.Map{"error": "invalid push signature"})
	}

	in := new(pushResultsInput)
	if err := json.Unmarshal(body, in); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid input format"})
	}
	jobID, err := uuid.Parse(in.JobID)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid job id"})
	}

	job, err := h.push.Execute(c.UserContext(), scanapp.PushResultsInput{
		Agent:    agent,
		JobID:    jobID,
		Assets:   in.Assets,
		Findings: in.Findings,
		Errors:   in.Errors,
	})
	if err != nil {
		return writeAppError(c, err)
	}
	return c.JSON(job)
}

// inventoryInput is the body of POST /scanner/agent/inventory (#910).
type inventoryInput struct {
	JobID     string                    `json:"job_id"`
	Host      invapp.HostReport         `json:"host"`
	Packages  []domain.HostPackageInput `json:"packages"`
	Collector string                    `json:"collector"`
	Errors    []string                  `json:"errors"`
}

// AgentInventory POST /scanner/agent/inventory — the packages installed on the
// agent's host (#910). Same gate as a scan push: the scanner:push scope AND a
// valid HMAC-SHA256 signature of the body. The tenant is the agent's, never the
// body's. Answers 202: the vulnerability match runs after the response.
func (h *ScannerHandler) AgentInventory(c *fiber.Ctx) error {
	if h.inventory == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "inventory not enabled"})
	}
	agent, ok := h.authenticateAgent(c, scanpkg.ScopePush)
	if !ok {
		return nil // response already written
	}
	body := c.Body()
	sig := c.Get("X-OpenRisk-Signature")
	secret, err := h.cipher.DecryptString(agent.PushSecretEnc)
	if err != nil || secret == "" {
		return c.Status(401).JSON(fiber.Map{"error": "agent push secret unavailable"})
	}
	if sig == "" || !scanpkg.VerifyPushSignature(secret, body, sig) {
		return c.Status(401).JSON(fiber.Map{"error": "invalid push signature"})
	}
	in := new(inventoryInput)
	if err := json.Unmarshal(body, in); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid input format"})
	}
	inv, err := h.inventory.Execute(c.UserContext(), invapp.StoreInput{
		Agent: agent, JobID: in.JobID, Host: in.Host, Packages: in.Packages,
		Collector: in.Collector, Errors: in.Errors,
	})
	if err != nil {
		return writeAppError(c, err)
	}
	// Answered: a reconnect must not replay the job (#910).
	if h.redis != nil {
		_ = h.redis.Del(c.UserContext(), invapp.PendingKey(agent.ID.String()))
	}
	return c.Status(fiber.StatusAccepted).JSON(fiber.Map{
		"inventory_id": inv.ID, "packages": inv.PackageCount, "asset_id": inv.AssetID,
	})
}
