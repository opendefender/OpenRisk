// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package middleware

import (
	"github.com/gofiber/fiber/v2"

	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

// Protected middleware verifies JWT token validity (RS256) and checks the
// Redis-backed JTI blacklist. Use this to protect routes that require
// authentication.
func Protected(rsaKeys *authpkg.RSAKeys, blacklistChecker func(jti string) (bool, error)) fiber.Handler {
	return AuthMiddlewareRS256(rsaKeys, blacklistChecker)
}

// RequireRole middleware checks if user has required role(s).
//
// NOTE: this used to read c.Locals("role") as a flat string — a key
// AuthMiddlewareRS256 never sets (it sets "org_roles", a map[uuid.UUID]string,
// instead; see auth.go). Every route guarded by RequireRole therefore returned 401
// "No role in token" unconditionally, for every caller, regardless of their actual
// role — this broke every mitigation/incident/risk-management write route wholesale.
// Fixed to read "org_roles". It matches the role held in the ACTIVE organisation
// (org_roles[tenant_id]) only, never a role held in another one (#1034).
func RequireRole(roleNames ...string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// A scoped personal access token acts with its scopes, never with its
		// owner's role (GHSA-92r7-7fhw-45gg).
		if patWithoutRoles(c) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Token scopes do not grant this action",
			})
		}

		role, ok := ActiveOrgRole(c)
		if !ok {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "No role in token",
			})
		}
		if role == "" {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Insufficient permissions",
			})
		}

		// "root" is the platform superuser (the seeded admin's role) — it
		// satisfies every role gate, but only as the ACTIVE organisation's
		// role: a root entry for another organisation never counts (#1034).
		if role == "root" {
			return c.Next()
		}
		for _, allowed := range roleNames {
			if role == allowed {
				return c.Next()
			}
		}

		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Insufficient permissions",
		})
	}
}
