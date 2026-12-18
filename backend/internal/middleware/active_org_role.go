// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package middleware

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// activeTenant returns the request's active organisation. It reads the same
// locals the auth middlewares publish and falls back to the session claims and
// the request context, which carry the same value, so
// a caller never has to know which of the two a given test or path populated.
func activeTenant(c *fiber.Ctx) (uuid.UUID, bool) {
	if id, ok := c.Locals("tenant_id").(uuid.UUID); ok && id != uuid.Nil {
		return id, true
	}
	if claims := GetUserClaims(c); claims != nil && claims.TenantID != uuid.Nil {
		return claims.TenantID, true
	}
	if rc := GetContext(c); rc != nil && rc.OrganizationID != uuid.Nil {
		return rc.OrganizationID, true
	}
	return uuid.Nil, false
}

// ActiveOrgRole returns the caller's role in the active organisation only:
// org_roles[tenant_id]. A role held in any other organisation never counts, and
// "root" is no exception. The boolean is false when the request has no tenant,
// so a caller can fail closed with 401; the role is "" when the tenant is known
// but holds no entry for it.
func ActiveOrgRole(c *fiber.Ctx) (string, bool) {
	tenant, ok := activeTenant(c)
	if !ok {
		return "", false
	}
	roles, ok := c.Locals("org_roles").(map[uuid.UUID]string)
	if !ok {
		if claims := GetUserClaims(c); claims != nil {
			roles = claims.OrgRoles
		}
	}
	return roles[tenant], true
}

// IsActiveOrgAdmin reports whether the caller is admin or root in the active
// organisation. It is the single answer the handlers that gate on "admin-like"
// share, so none of them re-implements an any-organisation loop.
func IsActiveOrgAdmin(c *fiber.Ctx) bool {
	role, _ := ActiveOrgRole(c)
	return role == "admin" || role == "root"
}
