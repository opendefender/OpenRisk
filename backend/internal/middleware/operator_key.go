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
	"github.com/rs/zerolog/log"
)

// OperatorKeyHeader carries the operator key on the routes only the operator of
// the instance may call (#1037, D-138).
const OperatorKeyHeader = "X-OpenRisk-Operator-Key"

// OperatorKeyMinLength is the shortest key the middleware will compare. A
// shorter header is refused whatever the configured hash.
const OperatorKeyMinLength = 32

// emptyKeyHash is sha256(""): configured by mistake (an empty $KEY piped to
// sha256sum), it would let a request with no header through.
var emptyKeyHash = sha256.Sum256(nil)

// decodeOperatorKeyHash returns the 32-byte digest, or nil when the value is not
// a usable hash: not hex, not 32 bytes, or the hash of the empty string.
func decodeOperatorKeyHash(h string) []byte {
	raw, err := hex.DecodeString(strings.TrimSpace(h))
	if err != nil || len(raw) != sha256.Size || subtle.ConstantTimeCompare(raw, emptyKeyHash[:]) == 1 {
		return nil
	}
	return raw
}

// OperatorKeyHashUsable reports whether h would open the route. Used at boot to
// warn about a configured but unusable value; it never reveals the value.
func OperatorKeyHashUsable(h string) bool { return decodeOperatorKeyHash(h) != nil }

// RequireOperatorKey admits a request only when the SHA-256 of the
// X-OpenRisk-Operator-Key header equals expectedHash (hex, as
// OPENRISK_OPERATOR_KEY_HASH holds it) and the key is at least
// OperatorKeyMinLength characters.
//
// It is closed by default: an empty, malformed or empty-key expectedHash answers
// 403 to everybody, so an instance that never configured an operator key never
// exposes the route. The comparison is constant-time over the two digests. The
// refusal is the same generic 403 whatever the reason, and neither the header nor
// the hash is ever logged or echoed. A refusal where a header WAS sent is logged
// as a security event with user, tenant and IP only.
//
// It is a second factor, not a login: mount it behind the authentication
// middleware so the request also carries a session.
func RequireOperatorKey(expectedHash string) fiber.Handler {
	want := decodeOperatorKeyHash(expectedHash)
	return func(c *fiber.Ctx) error {
		key := c.Get(OperatorKeyHeader)
		got := sha256.Sum256([]byte(key))
		// Compare even when no hash is configured, so the work done does not
		// reveal whether the route is open.
		ref := want
		if ref == nil {
			ref = make([]byte, sha256.Size)
		}
		match := subtle.ConstantTimeCompare(got[:], ref) == 1
		if want == nil || !match || len(key) < OperatorKeyMinLength {
			if key != "" {
				ev := log.Warn().Str("event", "operator_key_refused").Str("ip", c.IP()).Str("path", c.Path())
				if rc := GetContext(c); rc != nil {
					ev = ev.Str("user_id", rc.UserID.String()).Str("tenant_id", rc.OrganizationID.String())
				}
				ev.Msg("operator key refused")
			}
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "forbidden"})
		}
		return c.Next()
	}
}
