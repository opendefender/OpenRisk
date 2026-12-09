//go:build crosstenant

// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

import (
	"encoding/json"
	"testing"
)

// TestCrossTenant_ScannerTokens_RefusedOnUserRoutes is the live regression for
// #1052. A scanner registration token and a scanner agent token, both obtained
// through the real API flow, used to be plain access tokens: every /api/v1 route
// without a RequirePermission answered them, /export/pdf (the risk register) and
// /stats/risk-matrix among them. They are typed now (ADR 0015, D-138), and
// Protected must answer 401.
//
// The positive controls prove the tokens are real and that the scanner endpoints
// still accept them, so a 401 on the user routes is the type check and not a
// broken token.
func TestCrossTenant_ScannerTokens_RefusedOnUserRoutes(t *testing.T) {
	h := newHarness(t)

	status, body := h.do(h.A, "POST", "/api/v1/scanner/configs",
		`{"name":"ct-agent-`+h.run+`","provider":"agent","targets":["127.0.0.1"]}`)
	if status != 201 {
		t.Fatalf("create scan config answered %d %.300s (a plan cap would show here)", status, body)
	}
	configID := jsonField(t, body, "id")

	status, body = h.do(h.A, "POST", "/api/v1/scanner/configs/"+configID+"/registration-token", "")
	if status != 200 {
		t.Fatalf("issue registration token answered %d %.300s", status, body)
	}
	regToken := jsonField(t, body, "registration_token")

	userRoutes := []string{"/api/v1/export/pdf", "/api/v1/stats/risk-matrix"}
	refused := func(label, token string) {
		for _, path := range userRoutes {
			if got, _ := h.raw("GET", path, token, ""); got != 401 {
				t.Errorf("GET %s with a %s answered %d, want 401", path, label, got)
			}
		}
	}

	refused("registration token", regToken)

	// Positive control: the scanner endpoint accepts the registration token.
	status, body = h.raw("POST", "/api/v1/scanner/agents/register", regToken, `{"name":"ct-`+h.run+`","hostname":"ct-host"}`)
	if status != 201 {
		t.Fatalf("register with the registration token answered %d %.300s", status, body)
	}
	agentToken := jsonField(t, body, "token")

	refused("agent token", agentToken)

	// Positive control: the agent endpoint accepts the agent token.
	if got, resp := h.raw("POST", "/api/v1/scanner/agent/heartbeat?status=online", agentToken, ""); got != 200 {
		t.Errorf("heartbeat with the agent token answered %d %.300s, want 200", got, resp)
	}

	// Control: the route is alive for the principal's own token.
	h.A.mu.Lock()
	own := h.A.access
	h.A.mu.Unlock()
	if got, resp := h.raw("GET", "/api/v1/stats/risk-matrix", own, ""); got != 200 {
		t.Errorf("GET /stats/risk-matrix with the principal's own token answered %d %.300s, want 200", got, resp)
	}
}

func jsonField(t *testing.T, body, key string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	s, _ := m[key].(string)
	if s == "" {
		t.Fatalf("response has no %q field", key)
	}
	return s
}
