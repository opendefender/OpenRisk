// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only

package middleware

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func opKeyHash(k string) string {
	s := sha256.Sum256([]byte(k))
	return hex.EncodeToString(s[:])
}

func opKeyApp(expected string) *fiber.App {
	app := fiber.New()
	app.Post("/x", RequireOperatorKey(expected), func(c *fiber.Ctx) error { return c.SendStatus(http.StatusNoContent) })
	return app
}

func opKeyCall(t *testing.T, app *fiber.App, key string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	if key != "" {
		req.Header.Set("X-OpenRisk-Operator-Key", key)
	}
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	buf := new(strings.Builder)
	b := make([]byte, 512)
	n, _ := res.Body.Read(b)
	buf.Write(b[:n])
	return res.StatusCode, buf.String()
}

func TestRequireOperatorKey_Success(t *testing.T) {
	app := opKeyApp(opKeyHash("k-correct"))
	if code, _ := opKeyCall(t, app, "k-correct"); code != http.StatusNoContent {
		t.Fatalf("matching key: %d", code)
	}
	// uppercase hex of the stored hash is the same hash
	app = opKeyApp(strings.ToUpper(opKeyHash("k-correct")))
	if code, _ := opKeyCall(t, app, "k-correct"); code != http.StatusNoContent {
		t.Fatalf("uppercase hash: %d", code)
	}
}

func TestRequireOperatorKey_Unauthorized(t *testing.T) {
	h := opKeyHash("k-correct")
	cases := []struct {
		name, expected, key string
	}{
		{"wrong key", h, "k-wrong"},
		{"missing header", h, ""},
		{"unset hash, right key", "", "k-correct"},
		{"unset hash, no key", "", ""},
		{"the hash itself is not the key", h, h},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := opKeyCall(t, opKeyApp(tc.expected), tc.key)
			if code != http.StatusForbidden {
				t.Fatalf("status %d", code)
			}
			if tc.key != "" && strings.Contains(body, tc.key) || strings.Contains(body, h) {
				t.Fatalf("body echoes secret material: %s", body)
			}
		})
	}
}

func TestRequireOperatorKey_NotFoundIsNotLeaked(t *testing.T) {
	// A refused caller learns nothing about the route: same body for every refusal.
	_, a := opKeyCall(t, opKeyApp(opKeyHash("k")), "bad")
	_, b := opKeyCall(t, opKeyApp(""), "bad")
	if a != b {
		t.Fatalf("refusal bodies differ: %q vs %q", a, b)
	}
}
