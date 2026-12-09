// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

// #1034 — the five handlers that used to loop over every organisation's role
// now read the active organisation's role only.

type adminProbe struct {
	savedView, approver, actionCenter, orgAdmin, canEdit bool
	savedViewRoles                                       []string
}

func probe(t *testing.T, tenant uuid.UUID, roles map[uuid.UUID]string) adminProbe {
	t.Helper()
	var got adminProbe
	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error {
		user := uuid.New()
		c.Locals("tenant_id", tenant)
		c.Locals("user_id", user)
		c.Locals("org_roles", roles)
		c.Locals("user", &authpkg.Claims{Sub: user, TenantID: tenant, OrgRoles: roles})
		got.savedView = savedViewCaller(c).IsAdmin
		got.approver = approverFromCtx(c).IsAdmin
		ac := callerFromCtx(c)
		got.actionCenter = ac.IsAdmin
		got.savedViewRoles = ac.Roles
		got.orgAdmin = isOrgAdmin(c)
		got.canEdit = canEditOrganization(c)
		return c.SendStatus(fiber.StatusOK)
	})
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/", nil), -1)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return got
}

func TestActiveOrgRoleHandlers_Success_AdminOfActiveOrganisation(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	got := probe(t, a, map[uuid.UUID]string{a: "admin"})
	assert.True(t, got.savedView && got.approver && got.actionCenter && got.orgAdmin && got.canEdit, "%+v", got)
	_ = b
}

// The token {A: user, B: admin} with tenant A is a plain user in A.
func TestActiveOrgRoleHandlers_Forbidden_AdminOfAnotherOrganisationIsNotAdmin(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	got := probe(t, a, map[uuid.UUID]string{a: "user", b: "admin"})
	assert.False(t, got.savedView, "saved_view_handler")
	assert.False(t, got.approver, "governance_handler")
	assert.False(t, got.actionCenter, "action_center_handler")
	assert.False(t, got.orgAdmin, "organization_member_handler")
	assert.False(t, got.canEdit, "activation_handler")
	assert.Equal(t, []string{"user"}, got.savedViewRoles)
}

func TestActiveOrgRoleHandlers_Forbidden_RootOfAnotherOrganisationIsNotAdmin(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	got := probe(t, a, map[uuid.UUID]string{a: "viewer", b: "root"})
	assert.False(t, got.savedView || got.approver || got.actionCenter || got.orgAdmin || got.canEdit, "%+v", got)
}
