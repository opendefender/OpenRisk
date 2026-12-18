// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

// #1034 — the role guards read the role of the ACTIVE organisation only.

func orgRoleApp(tenant *uuid.UUID, roles map[uuid.UUID]string) *fiber.App {
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		if tenant != nil {
			c.Locals("tenant_id", *tenant)
		}
		c.Locals("org_roles", roles)
		return c.Next()
	})
	ok := func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusOK) }
	app.Get("/require-role", RequireRole("admin"), ok)
	app.Get("/role-guard", RoleGuard("admin"), ok)
	return app
}

func orgRoleStatus(t *testing.T, app *fiber.App, path string) int {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, path, nil), -1)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}

func TestRoleGuards_Success_ActiveOrganisationRoleMatches(t *testing.T) {
	x, y := uuid.New(), uuid.New()
	app := orgRoleApp(&y, map[uuid.UUID]string{x: "viewer", y: "admin"})
	for _, p := range []string{"/require-role", "/role-guard"} {
		assert.Equal(t, http.StatusOK, orgRoleStatus(t, app, p), p)
	}
}

func TestRoleGuards_Forbidden_AdminElsewhereIsNotAdminHere(t *testing.T) {
	x, y := uuid.New(), uuid.New()
	app := orgRoleApp(&y, map[uuid.UUID]string{x: "admin", y: "viewer"})
	for _, p := range []string{"/require-role", "/role-guard"} {
		assert.Equal(t, http.StatusForbidden, orgRoleStatus(t, app, p), p)
	}
}

func TestRequireRole_Forbidden_RootElsewhereIsNotRootHere(t *testing.T) {
	x, y := uuid.New(), uuid.New()
	app := orgRoleApp(&y, map[uuid.UUID]string{x: "root", y: "viewer"})
	assert.Equal(t, http.StatusForbidden, orgRoleStatus(t, app, "/require-role"))
}

func TestRequireRole_Success_RootInActiveOrganisationPasses(t *testing.T) {
	y := uuid.New()
	app := orgRoleApp(&y, map[uuid.UUID]string{y: "root"})
	assert.Equal(t, http.StatusOK, orgRoleStatus(t, app, "/require-role"))
}

func TestRoleGuards_Unauthorized_MissingTenant(t *testing.T) {
	x := uuid.New()
	app := orgRoleApp(nil, map[uuid.UUID]string{x: "admin"})
	for _, p := range []string{"/require-role", "/role-guard"} {
		assert.Equal(t, http.StatusUnauthorized, orgRoleStatus(t, app, p), p)
	}
}

func TestActiveOrgRole_NotFound_TenantWithoutEntry(t *testing.T) {
	x, y := uuid.New(), uuid.New()
	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error {
		c.Locals("tenant_id", y)
		c.Locals("org_roles", map[uuid.UUID]string{x: "admin"})
		role, ok := ActiveOrgRole(c)
		assert.True(t, ok)
		assert.Equal(t, "", role)
		assert.False(t, IsActiveOrgAdmin(c))
		return c.SendStatus(fiber.StatusOK)
	})
	assert.Equal(t, http.StatusOK, orgRoleStatus(t, app, "/"))
}

// The auth middleware refuses an access token that names more than one
// organisation, or one that is not the active tenant.
func TestProtected_RefusesTokenWithMoreThanOneOrgRole(t *testing.T) {
	f := newTokenFixture(t)
	app := f.protectedApp(t, nil, nil)
	other := uuid.New()

	cases := map[string]map[uuid.UUID]string{
		"two entries":            {f.tenant: "viewer", other: "admin"},
		"single foreign key":     {other: "admin"},
		"two entries, no tenant": {other: "admin", uuid.New(): "viewer"},
	}
	for name, roles := range cases {
		t.Run(name, func(t *testing.T) {
			token, _, err := authpkg.GenerateTypedToken(f.keys, f.user, f.tenant, roles,
				[]string{"*"}, nil, 5*time.Minute, authpkg.TokenTypeAccess)
			require.NoError(t, err)
			status, _ := send(t, app, http.MethodGet, "/api/v1/auth/me", credential{bearer: token})
			assert.Equal(t, http.StatusUnauthorized, status)
		})
	}
}

func TestMFAEnrollmentMiddleware_RefusesAccessTokenWithMoreThanOneOrgRole(t *testing.T) {
	f := newTokenFixture(t)
	app := fiber.New()
	app.Post("/api/v1/auth/mfa/setup", MFAEnrollmentMiddleware(f.keys, f.blacklist), func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"reached": true})
	})
	other := uuid.New()
	for name, roles := range map[string]map[uuid.UUID]string{
		"two entries":        {f.tenant: "viewer", other: "admin"},
		"single foreign key": {other: "admin"},
	} {
		t.Run(name, func(t *testing.T) {
			token, _, err := authpkg.GenerateTypedToken(f.keys, f.user, f.tenant, roles,
				[]string{"*"}, nil, 5*time.Minute, authpkg.TokenTypeAccess)
			require.NoError(t, err)
			status, body := send(t, app, http.MethodPost, "/api/v1/auth/mfa/setup", credential{bearer: token})
			assert.Equal(t, http.StatusUnauthorized, status)
			assert.Nil(t, body["reached"])
		})
	}
}

func TestProtected_AcceptsTokenWithExactlyTheActiveOrgRole(t *testing.T) {
	f := newTokenFixture(t)
	app := f.protectedApp(t, nil, nil)
	access, _ := f.mint(t, authpkg.TokenTypeAccess)
	status, _ := send(t, app, http.MethodGet, "/api/v1/auth/me", credential{bearer: access})
	assert.Equal(t, http.StatusOK, status)
}
