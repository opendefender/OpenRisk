// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package scanner

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

func authKeys(t *testing.T) *authpkg.RSAKeys {
	t.Helper()
	pk, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return &authpkg.RSAKeys{PrivateKey: pk, PublicKey: &pk.PublicKey}
}

func TestMintScannerTokens_Typed(t *testing.T) {
	keys := authKeys(t)
	tenant, cfg, agent := uuid.New(), uuid.New(), uuid.New()

	reg, err := MintRegistrationToken(keys, tenant, cfg)
	require.NoError(t, err)
	c, err := authpkg.ValidateToken(keys, reg, nil)
	require.NoError(t, err)
	assert.Equal(t, authpkg.TokenTypeScannerRegistration, c.Type)
	assert.Equal(t, []string{ScopeRegister}, c.Permissions)
	assert.Equal(t, cfg, c.Sub)
	assert.Equal(t, tenant, c.TenantID)
	assert.Empty(t, c.SID)
	assert.Empty(t, c.OrgRoles)

	ag, err := MintAgentToken(keys, tenant, agent)
	require.NoError(t, err)
	c, err = authpkg.ValidateToken(keys, ag, nil)
	require.NoError(t, err)
	assert.Equal(t, authpkg.TokenTypeScannerAgent, c.Type)
	assert.Equal(t, []string{ScopeStream, ScopePush}, c.Permissions)
	assert.Equal(t, agent, c.Sub)
	assert.Empty(t, c.SID)
	assert.Empty(t, c.OrgRoles)

	_, err = MintRegistrationToken(keys, uuid.Nil, cfg)
	assert.ErrorIs(t, err, ErrScannerMint)
	_, err = MintRegistrationToken(keys, tenant, uuid.Nil)
	assert.ErrorIs(t, err, ErrScannerMint)
	_, err = MintAgentToken(keys, uuid.Nil, agent)
	assert.ErrorIs(t, err, ErrScannerMint)
	_, err = MintAgentToken(keys, tenant, uuid.Nil)
	assert.ErrorIs(t, err, ErrScannerMint)
}

func TestValidateScannerToken_Success(t *testing.T) {
	keys := authKeys(t)
	tenant, id := uuid.New(), uuid.New()
	reg, err := MintRegistrationToken(keys, tenant, id)
	require.NoError(t, err)
	ag, err := MintAgentToken(keys, tenant, id)
	require.NoError(t, err)

	for name, tc := range map[string]struct{ token, scope string }{
		"registration/register": {reg, ScopeRegister},
		"agent/stream":          {ag, ScopeStream},
		"agent/push":            {ag, ScopePush},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := ValidateScannerToken(keys, tc.token, tc.scope, nil)
			require.NoError(t, err)
			assert.Equal(t, tenant, c.TenantID)
			assert.Equal(t, id, c.Sub)
		})
	}
}

func TestValidateScannerToken_Unauthorized(t *testing.T) {
	keys := authKeys(t)
	tenant, id := uuid.New(), uuid.New()
	roles := map[uuid.UUID]string{tenant: "root"}
	allScopes := []string{ScopeRegister, ScopeStream, ScopePush}

	reg, _ := MintRegistrationToken(keys, tenant, id)
	ag, _ := MintAgentToken(keys, tenant, id)
	session := func(perms []string) string {
		tok, _, err := authpkg.GenerateSessionAccessToken(keys, id, tenant, roles, perms, nil, time.Hour, uuid.New())
		require.NoError(t, err)
		return tok
	}
	typed := func(sub, ten uuid.UUID, perms []string, typ string, ttl time.Duration) string {
		tok, _, err := authpkg.GenerateTypedToken(keys, sub, ten, nil, perms, nil, ttl, typ)
		require.NoError(t, err)
		return tok
	}
	rolesReg, _, err := authpkg.GenerateAccessToken(keys, id, tenant, roles, []string{ScopeRegister}, nil, time.Hour)
	require.NoError(t, err)
	sidReg, _, err := authpkg.GenerateSessionAccessToken(keys, id, tenant, nil, []string{ScopeRegister}, nil, time.Hour, uuid.New())
	require.NoError(t, err)
	type tc struct{ token, scope string }
	cases := map[string]tc{
		"registration used for stream":    {reg, ScopeStream},
		"registration used for push":      {reg, ScopePush},
		"agent used for register":         {ag, ScopeRegister},
		"user org_roles+scanner:register": {rolesReg, ScopeRegister},
		"user sid+scanner:register":       {sidReg, ScopeRegister},
		"MFA_REQUIRED":                    {typed(id, tenant, []string{ScopeRegister}, authpkg.TokenTypeMFARequired, time.Hour), ScopeRegister},
		"MFA_ENROLLMENT":                  {typed(id, tenant, []string{ScopeRegister}, authpkg.TokenTypeMFAEnrollment, time.Hour), ScopeRegister},
		"nil tenant":                      {typed(id, uuid.Nil, []string{ScopeRegister}, authpkg.TokenTypeScannerRegistration, time.Hour), ScopeRegister},
		"nil subject":                     {typed(uuid.Nil, tenant, []string{ScopeRegister}, authpkg.TokenTypeScannerRegistration, time.Hour), ScopeRegister},
		"expired":                         {typed(id, tenant, []string{ScopeRegister}, authpkg.TokenTypeScannerRegistration, -time.Minute), ScopeRegister},
		"unknown scope":                   {reg, "scanner:read"},
		"typed with wildcard perm":        {typed(id, tenant, []string{"*"}, authpkg.TokenTypeScannerRegistration, time.Hour), ScopeRegister},
		"garbage":                         {"not-a-jwt", ScopeRegister},
	}
	for _, s := range allScopes {
		cases["user * for "+s] = tc{session([]string{"*"}), s}
		cases["user scanner:* for "+s] = tc{session([]string{"scanner:*"}), s}
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			claims, err := ValidateScannerToken(keys, c.token, c.scope, nil)
			require.Error(t, err)
			assert.Nil(t, claims)
		})
	}

	t.Run("revoked jti", func(t *testing.T) {
		claims, err := ValidateScannerToken(keys, typed(id, tenant, []string{ScopeRegister}, authpkg.TokenTypeScannerRegistration, time.Hour), ScopeRegister,
			func(string) (bool, error) { return true, nil })
		assert.ErrorIs(t, err, authpkg.ErrTokenRevoked)
		assert.Nil(t, claims)
	})
}

// D-138 (ii): untyped scanner tokens minted before the typed ones are still
// accepted by the scanner endpoint of their own kind, and only that one.
func TestValidateScannerToken_LegacyDualAccept(t *testing.T) {
	keys := authKeys(t)
	tenant, id := uuid.New(), uuid.New()
	legacyReg, _, err := authpkg.GenerateAccessToken(keys, id, tenant, nil, []string{ScopeRegister}, nil, time.Hour)
	require.NoError(t, err)
	legacyAgent, _, err := authpkg.GenerateAccessToken(keys, id, tenant, nil, []string{ScopeStream, ScopePush}, nil, time.Hour)
	require.NoError(t, err)

	_, err = ValidateScannerToken(keys, legacyReg, ScopeRegister, nil)
	require.NoError(t, err)
	_, err = ValidateScannerToken(keys, legacyReg, ScopeStream, nil)
	assert.Error(t, err)
	_, err = ValidateScannerToken(keys, legacyReg, ScopePush, nil)
	assert.Error(t, err)

	_, err = ValidateScannerToken(keys, legacyAgent, ScopeStream, nil)
	require.NoError(t, err)
	_, err = ValidateScannerToken(keys, legacyAgent, ScopePush, nil)
	require.NoError(t, err)
	_, err = ValidateScannerToken(keys, legacyAgent, ScopeRegister, nil)
	assert.Error(t, err)
}
