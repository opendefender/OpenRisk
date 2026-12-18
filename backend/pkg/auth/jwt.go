// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Claims représente les JWT claims RS256 d'OpenRisk.
// Conforme exactement au Master Prompt V3 — structure invariante.
type Claims struct {
	jwt.RegisteredClaims

	Sub          uuid.UUID            `json:"sub"`           // Subject (user ID)
	TenantID     uuid.UUID            `json:"tenant_id"`     // Multi-tenancy scoping
	OrgRoles     map[uuid.UUID]string `json:"org_roles"`     // {org_id: role_name}
	Permissions  []string             `json:"permissions"`   // RBAC permissions
	FeatureFlags []string             `json:"feature_flags"` // Feature toggles
	JTI          string               `json:"jti"`           // JWT ID (for Redis blacklist)
	// SID names the session the token was minted for: the refresh-token family
	// (refresh_tokens.family_id), stable across rotations. It lets any route
	// tell which session is the caller's without seeing the refresh token, whose
	// cookie only reaches /auth/refresh (ADR 0006, #727). Empty on tokens that
	// belong to no session (scanner agents, MFA steps) and on tokens minted
	// before it existed.
	SID string `json:"sid,omitempty"`
	// Type distinguishes a full access token (TokenTypeAccess, empty) from the
	// short-lived MFA_REQUIRED / MFA_ENROLLMENT tokens minted by
	// GenerateTypedToken. ValidateAccessToken refuses any non-access type (#944).
	Type string `json:"type,omitempty"`
}

// HasPermission checks whether the claims' Permissions slice grants the given
// permission string. Supports the same "*" admin wildcard and "resource:*"
// scoped wildcard already used by internal/middleware's hasPermission helper.
func (c *Claims) HasPermission(required string) bool {
	for _, perm := range c.Permissions {
		if perm == required || perm == "*" {
			return true
		}
		if len(perm) > 2 && perm[len(perm)-2:] == ":*" {
			resourceWildcard := perm[:len(perm)-1]
			if len(required) > len(resourceWildcard) && required[:len(resourceWildcard)] == resourceWildcard {
				return true
			}
		}
	}
	return false
}

// TokenTypeAccess is the default (empty) type carried by a full access token.
// TokenTypeMFARequired marks the short-lived token issued between a successful
// password check and MFA challenge completion — it grants no permissions and is
// only accepted by MFATokenMiddleware (never by ValidateAccessToken, #944).
// TokenTypeMFAEnrollment marks the short-lived token issued when a role that
// REQUIRES MFA signs in without having enrolled yet.
//
// Enrollment is a separate type from MFA_REQUIRED, and the distinction is
// load-bearing rather than tidiness. If enrolment were reachable with an
// MFA_REQUIRED token, anyone holding a stolen password could take the challenge
// token that password earns them, register a fresh authenticator over the
// victim's, verify it, and be handed a session — bypassing the victim's MFA
// entirely. The enrolment token is therefore minted ONLY when the account has no
// verified secret, so it can never overwrite one.
const (
	TokenTypeAccess        = ""
	TokenTypeMFARequired   = "MFA_REQUIRED"
	TokenTypeMFAEnrollment = "MFA_ENROLLMENT"

	// TokenTypeScannerRegistration marks the 24h token embedded in an Agent
	// download. Only scanner.ValidateScannerToken accepts it, and only for
	// ScannerScopeRegister (ADR 0015, #1052).
	TokenTypeScannerRegistration = "SCANNER_REGISTRATION"
	// TokenTypeScannerAgent marks the 7-day token an enrolled Agent keeps on its
	// host. Only scanner.ValidateScannerToken accepts it, and only for
	// ScannerScopeStream / ScannerScopePush (ADR 0015, #1052).
	TokenTypeScannerAgent = "SCANNER_AGENT"
)

// Scanner scopes, defined here so pkg/auth and internal/scanner share one
// definition. internal/scanner re-exports them as Scope*.
const (
	ScannerScopeRegister = "scanner:register"
	ScannerScopeStream   = "scanner:stream"
	ScannerScopePush     = "scanner:push"
)

// IsLegacyScannerToken reports whether the claims have the shape of a scanner
// token minted before D-138: an untyped access token with no sid, no org_roles
// and permissions exactly {scanner:register} or exactly {scanner:stream,
// scanner:push}. Sets are compared ignoring order and duplicates; any extra
// permission, including "*", makes it false.
//
// It cannot match a user session: user tokens come from
// GenerateSessionAccessToken (so they carry sid) with org_roles, and no role in
// the catalog grants these three strings (grep, 2026-12-08: they appear only in
// internal/scanner/agentauth.go).
func (c *Claims) IsLegacyScannerToken() bool {
	if c.Type != TokenTypeAccess || c.SID != "" || len(c.OrgRoles) != 0 {
		return false
	}
	var reg, stream, push bool
	for _, p := range c.Permissions {
		switch p {
		case ScannerScopeRegister:
			reg = true
		case ScannerScopeStream:
			stream = true
		case ScannerScopePush:
			push = true
		default:
			return false
		}
	}
	return (reg && !stream && !push) || (!reg && stream && push)
}

// GenerateAccessToken génère un JWT d'accès signé RS256 (Type standard, vide).
// Retourne (tokenString, jti, error). Le JTI est un UUID v4 unique par token.
// Ne jamais logger le token, même tronqué.
func GenerateAccessToken(
	rsaKeys *RSAKeys,
	userID, tenantID uuid.UUID,
	orgRoles map[uuid.UUID]string,
	permissions, featureFlags []string,
	duration time.Duration,
) (string, string, error) {
	return GenerateTypedToken(rsaKeys, userID, tenantID, orgRoles, permissions, featureFlags, duration, TokenTypeAccess)
}

// GenerateSessionAccessToken mints an access token bound to a session: the
// refresh-token family it was issued with, carried in the sid claim.
func GenerateSessionAccessToken(
	rsaKeys *RSAKeys,
	userID, tenantID uuid.UUID,
	orgRoles map[uuid.UUID]string,
	permissions, featureFlags []string,
	duration time.Duration,
	sessionID uuid.UUID,
) (string, string, error) {
	return mintToken(rsaKeys, userID, tenantID, orgRoles, permissions, featureFlags, duration, TokenTypeAccess, sessionID)
}

// GenerateTypedToken mints a token of the given type that belongs to no session.
func GenerateTypedToken(
	rsaKeys *RSAKeys,
	userID, tenantID uuid.UUID,
	orgRoles map[uuid.UUID]string,
	permissions, featureFlags []string,
	duration time.Duration,
	tokenType string,
) (string, string, error) {
	return mintToken(rsaKeys, userID, tenantID, orgRoles, permissions, featureFlags, duration, tokenType, uuid.Nil)
}

// mintToken is the single low-level RS256 token minter. Every token in the
// system (access + MFA-challenge) is produced here so signing, claims shape and
// JTI generation have exactly one implementation.
func mintToken(
	rsaKeys *RSAKeys,
	userID, tenantID uuid.UUID,
	orgRoles map[uuid.UUID]string,
	permissions, featureFlags []string,
	duration time.Duration,
	tokenType string,
	sessionID uuid.UUID,
) (string, string, error) {
	if rsaKeys == nil || rsaKeys.PrivateKey == nil {
		return "", "", errors.New("RSA private key not initialized")
	}

	jti := uuid.New().String()
	now := time.Now()

	claims := &Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(duration)),
			Issuer:    "openrisk",
			Audience:  jwt.ClaimStrings{"openrisk-api"},
		},
		Sub:          userID,
		TenantID:     tenantID,
		OrgRoles:     orgRoles,
		Permissions:  permissions,
		FeatureFlags: featureFlags,
		JTI:          jti,
		Type:         tokenType,
	}
	if sessionID != uuid.Nil {
		claims.SID = sessionID.String()
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tokenString, err := token.SignedString(rsaKeys.PrivateKey)
	if err != nil {
		return "", "", fmt.Errorf("failed to sign token: %w", err)
	}

	return tokenString, jti, nil
}

// GenerateRefreshToken génère un token opaque (32 bytes random hex).
// Durée 30 jours. Retourne le token string.
// Ce token est stocké en base dans la table refresh_tokens.
// Il n'est PAS un JWT — c'est une chaîne aléatoire forte.
func GenerateRefreshToken() (string, error) {
	// 32 bytes = 256 bits of entropy
	token := uuid.New().String() + uuid.New().String()
	return token, nil
}

// ValidateAccessToken parse et valide un JWT RS256 d'ACCÈS complet.
// Vérifie : signature RS256, expiration, JTI non blacklisté (via Redis), et que
// le token est bien un token d'accès (Type == TokenTypeAccess).
// Retourne (*Claims, error) avec erreurs typées :
//
//	ErrTokenExpired / ErrTokenInvalid / ErrTokenRevoked
//
// #944 — the type check is the point. MFA_REQUIRED (issued after the password
// alone) and MFA_ENROLLMENT tokens are signed with the same key and pass every
// other check; without this, any caller that treats the result as a session —
// the Protected gate first of all — hands a second-factor-less login the whole
// API, including minting a PAT and turning MFA off. A typed token is refused
// with ErrTokenInvalid. The two middlewares that legitimately accept a typed
// token use ValidateToken and check Type themselves.
//
// #1052 — the legacy scanner shape (an untyped token minted before the scanner
// types existed) is refused too: it is a scanner credential, never a session.
func ValidateAccessToken(
	rsaKeys *RSAKeys,
	tokenString string,
	jtiBlacklistChecker func(jti string) (bool, error),
) (*Claims, error) {
	claims, err := ValidateToken(rsaKeys, tokenString, jtiBlacklistChecker)
	if err != nil {
		return nil, err
	}
	if claims.Type != TokenTypeAccess {
		return nil, ErrTokenInvalid
	}
	if claims.IsLegacyScannerToken() {
		return nil, ErrTokenInvalid
	}
	return claims, nil
}

// ValidateToken validates any OpenRisk RS256 token — signature, expiry, JTI
// blacklist — WITHOUT asserting its type. The caller MUST check claims.Type.
//
// Only for the endpoints that exist to accept a typed token
// (MFATokenMiddleware, MFAEnrollmentMiddleware) and for logout, which revokes
// whatever valid token it is shown. Anything that grants a session uses
// ValidateAccessToken.
func ValidateToken(
	rsaKeys *RSAKeys,
	tokenString string,
	jtiBlacklistChecker func(jti string) (bool, error),
) (*Claims, error) {
	if rsaKeys == nil || rsaKeys.PublicKey == nil {
		return nil, ErrTokenInvalid
	}

	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
		// Ensure RS256 signing method
		if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return rsaKeys.PublicKey, nil
	})

	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, ErrTokenExpired
		}
		return nil, ErrTokenInvalid
	}

	if !token.Valid {
		return nil, ErrTokenInvalid
	}

	// Check JTI blacklist (Redis)
	if jtiBlacklistChecker != nil && claims.JTI != "" {
		isBlacklisted, err := jtiBlacklistChecker(claims.JTI)
		if err != nil {
			// Log error but don't fail — fail-open for availability
			return claims, nil
		}
		if isBlacklisted {
			return nil, ErrTokenRevoked
		}
	}

	return claims, nil
}

// GetExpiresIn returns seconds until token expiration.
// Returns 0 if token is already expired.
func (c *Claims) GetExpiresIn() int64 {
	if c.ExpiresAt == nil {
		return 0
	}
	secondsUntilExpiry := c.ExpiresAt.Unix() - time.Now().Unix()
	if secondsUntilExpiry < 0 {
		return 0
	}
	return secondsUntilExpiry
}

// RemainingTTL returns the remaining TTL of a JWT token for Redis blacklist.
// Returns 0 if expired.
func (c *Claims) RemainingTTL() time.Duration {
	if c.ExpiresAt == nil {
		return 0
	}
	remaining := c.ExpiresAt.Unix() - time.Now().Unix()
	if remaining <= 0 {
		return 0
	}
	return time.Duration(remaining) * time.Second
}
