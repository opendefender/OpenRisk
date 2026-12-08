// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package middleware

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// OperatorKeyHeader carries the operator key on the routes only the operator of
// the instance may call (#1037, D-138).
const OperatorKeyHeader = "X-OpenRisk-Operator-Key"

// RequireOperatorKey admits a request only when the SHA-256 of the
// X-OpenRisk-Operator-Key header equals expectedHash (lowercase or uppercase
// hex, as OPENRISK_OPERATOR_KEY_HASH holds it).
//
// It is closed by default: an empty expectedHash answers 403 to everybody, so an
// instance that never configured an operator key never exposes the route. The
// comparison is constant-time over the two digests. The refusal is the same
// generic 403 whatever the reason, and neither the header nor the hash is ever
// logged or echoed.
//
// It is a second factor, not a login: mount it behind the authentication
// middleware so the request also carries a session.
func RequireOperatorKey(expectedHash string) fiber.Handler {
	var want []byte
	if raw, err := hex.DecodeString(strings.TrimSpace(expectedHash)); err == nil && len(raw) == sha256.Size {
		want = raw
	}
	return func(c *fiber.Ctx) error {
		got := sha256.Sum256([]byte(c.Get(OperatorKeyHeader)))
		// Compare even when no hash is configured, so the work done does not
		// reveal whether the route is open.
		ref := want
		if ref == nil {
			ref = make([]byte, sha256.Size)
		}
		match := subtle.ConstantTimeCompare(got[:], ref) == 1
		if want == nil || !match {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "forbidden"})
		}
		return c.Next()
	}
}
