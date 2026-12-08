// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package scanner

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

// Agent token scopes, aliases of the pkg/auth definitions. The scopes live in the
// Permissions claim of a SCANNER_REGISTRATION / SCANNER_AGENT token, which only
// ValidateScannerToken accepts: Protected and ValidateAccessToken refuse both
// types, so a scanner credential never opens a user session (ADR 0015, #1052).
const (
	ScopeRegister = authpkg.ScannerScopeRegister // 24h token embedded in the Agent download
	ScopeStream   = authpkg.ScannerScopeStream   // long-lived, lets the Agent hold the SSE job stream
	ScopePush     = authpkg.ScannerScopePush     // long-lived, lets the Agent push results
)

const (
	// RegistrationTokenTTL — the download's embedded token is valid 24h.
	RegistrationTokenTTL = 24 * time.Hour
	// AgentTokenTTL — the scoped agent token lives 7 days; the agent renews it (D-139).
	AgentTokenTTL = 7 * 24 * time.Hour
	// AgentTokenRotateAfter — a running agent rotates at half the TTL, which
	// leaves the other half to retry before expiry (D-139, #1594).
	AgentTokenRotateAfter = AgentTokenTTL / 2
)

// ErrScannerScope is returned when a token is valid but lacks the required
// scanner scope.
var ErrScannerScope = errors.New("token missing required scanner scope")

// ErrScannerTokenType is returned when a token is validly signed but is not the
// scanner credential the scope calls for (a user token, an MFA token, or the
// other scanner kind).
var ErrScannerTokenType = errors.New("token is not a scanner credential of the required type")

// ErrScannerMint is returned when a minter is given a nil tenant or subject.
var ErrScannerMint = errors.New("scanner token requires a tenant and a subject")

// MintRegistrationToken issues the 24h token embedded in an Agent download. The
// config ID is carried in the JWT subject so registration knows which ScanConfig
// the Agent is enrolling into; the tenant is the standard tenant_id claim.
func MintRegistrationToken(keys *authpkg.RSAKeys, tenantID, configID uuid.UUID) (string, error) {
	if tenantID == uuid.Nil || configID == uuid.Nil {
		return "", ErrScannerMint
	}
	token, _, err := authpkg.GenerateTypedToken(
		keys, configID, tenantID, nil, []string{ScopeRegister}, nil, RegistrationTokenTTL,
		authpkg.TokenTypeScannerRegistration,
	)
	return token, err
}

// MintAgentToken issues the long-lived scoped token an Agent uses for the SSE
// stream and pushes. The subject is the Agent ID.
func MintAgentToken(keys *authpkg.RSAKeys, tenantID, agentID uuid.UUID) (string, error) {
	return MintAgentTokenWithTTL(keys, tenantID, agentID, AgentTokenTTL)
}

// MintAgentTokenWithTTL is MintAgentToken with an explicit lifetime. Production
// callers use AgentTokenTTL; a shorter one lets a test cross the expiry without
// waiting a week.
func MintAgentTokenWithTTL(keys *authpkg.RSAKeys, tenantID, agentID uuid.UUID, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		return "", ErrScannerMint
	}
	if tenantID == uuid.Nil || agentID == uuid.Nil {
		return "", ErrScannerMint
	}
	token, _, err := authpkg.GenerateTypedToken(
		keys, agentID, tenantID, nil, []string{ScopeStream, ScopePush}, nil, ttl,
		authpkg.TokenTypeScannerAgent,
	)
	return token, err
}

// HashToken returns the SHA-256 hex of a token. The SaaS stores this (never the
// token) so it can authenticate an Agent's requests and revoke instantly by
// clearing/replacing the hash.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ValidateScannerToken validates an RS256 token as a scanner credential for the
// given scope: the type that matches the scope, the scope matched EXACTLY
// (wildcards never satisfy it), no org_roles, no sid, and a non-nil tenant and
// subject. Used by the registration endpoint (ScopeRegister) and the agent-auth
// check (ScopePush/ScopeStream). An unknown scope matches nothing.
func ValidateScannerToken(keys *authpkg.RSAKeys, tokenString, requiredScope string, blacklist func(jti string) (bool, error)) (*authpkg.Claims, error) {
	claims, err := authpkg.ValidateToken(keys, tokenString, blacklist)
	if err != nil {
		return nil, err
	}

	var expectedType string
	var legacySet []string
	switch requiredScope {
	case ScopeRegister:
		expectedType = authpkg.TokenTypeScannerRegistration
		legacySet = []string{ScopeRegister}
	case ScopeStream, ScopePush:
		expectedType = authpkg.TokenTypeScannerAgent
		legacySet = []string{ScopeStream, ScopePush}
	default:
		return nil, ErrScannerScope
	}

	if claims.Type != expectedType {
		// #1052 legacy dual-accept: untyped scanner tokens minted before D-138. Remove in the release after the one that ships #1052 (follow-up issue #1593).
		if !claims.IsLegacyScannerToken() || !sameSet(claims.Permissions, legacySet) {
			return nil, ErrScannerTokenType
		}
	}

	// Exact match: HasPermission would honour "*" and "scanner:*".
	if !slices.Contains(claims.Permissions, requiredScope) {
		return nil, ErrScannerScope
	}
	if len(claims.OrgRoles) != 0 || claims.SID != "" ||
		claims.TenantID == uuid.Nil || claims.Sub == uuid.Nil {
		return nil, ErrScannerTokenType
	}
	return claims, nil
}

// sameSet reports whether a and b hold the same strings, ignoring order and
// duplicates.
func sameSet(a, b []string) bool {
	for _, x := range a {
		if !slices.Contains(b, x) {
			return false
		}
	}
	for _, x := range b {
		if !slices.Contains(a, x) {
			return false
		}
	}
	return true
}

// GenerateHMACSecret returns 32 random bytes hex-encoded, used as the per-agent
// push-signing secret. Handed to the Agent once at registration; stored encrypted
// server-side.
func GenerateHMACSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// SignPush computes the HMAC-SHA256 (hex) of a request body with the agent's push
// secret. The Agent sends this in the X-OpenRisk-Signature header.
func SignPush(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyPushSignature constant-time-compares a provided signature against the
// expected HMAC of the body.
func VerifyPushSignature(secret string, body []byte, providedHex string) bool {
	expected := SignPush(secret, body)
	return hmac.Equal([]byte(expected), []byte(providedHex))
}
