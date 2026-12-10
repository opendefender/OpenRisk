//go:build crosstenant

// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

import (
	"encoding/json"
	"testing"
	"time"
)

// TestCrossTenant_Automation_Bulk_Notifications_Reports runs the operations
// probes of probe_ops.go, one subtest per route (#1530): tenant A's token on
// tenant B's ids, with the shared rules of Evaluate (404 or 403 or a recorded
// allowance, the same answer as for a random id, B's object unchanged, no B data
// in the body, and a 2xx control as B).
//
// TestCrossTenant leaves these rows out, so the Bearer suite runs each route
// once; the cookie-session and two-tenant runs run them again (#1601). The test
// keeps its own tenants: a probe here never changes what the general suite reads.
//
// Beyond the shared rules it asserts what a status cannot show:
//   - POST /reports/jobs: A's job is "failed", so no document was produced;
//   - POST /risks/bulk: a list holding A's own risk and B's risk changes neither
//     (all or nothing);
//   - POST /bulk-operations: a job over a filter that matches every risk of A
//     (the tenant's whole register) does not touch B's risks.
func TestCrossTenant_Automation_Bulk_Notifications_Reports(t *testing.T) {
	h := newHarness(t)
	for _, p := range opsProbes {
		t.Run(p.ID(), func(t *testing.T) {
			o := h.evaluateProbe(t, p)
			t.Logf("attack=%d random=%d control=%d verified=%t", o.AttackStatus, o.RandomStatus, o.ControlStatus, o.Verified)
		})
	}
	h.opsScenarios(t)
}

// opsScenarios runs the two bulk checks that no single probe can express. The
// ops test runs them as Bearer with one membership; the cookie-session and
// two-tenant runs run them again (#1601), where a sweep scoped by membership
// instead of by the active tenant would reach B's risks.
func (h *harness) opsScenarios(t *testing.T) {
	t.Run("POST /api/v1/risks/bulk with A's own risk and B's risk", func(t *testing.T) {
		own, foreign := h.seedFresh(h.A, KindRisk), h.seedFresh(h.B, KindRisk)
		if own == nil || foreign == nil {
			t.Fatal("suite defect: cannot seed the two risks")
		}
		ownPath, foreignPath := "/api/v1/risks/"+own[KindRisk], "/api/v1/risks/"+foreign[KindRisk]
		_, ownBefore := h.do(h.A, "GET", ownPath, "")
		_, foreignBefore := h.do(h.B, "GET", foreignPath, "")

		body := jb(map[string]any{"type": "add_tags", "risk_ids": []string{own[KindRisk], foreign[KindRisk]}, "tags": []string{"attacker"}})
		status, resp := h.do(h.A, "POST", "/api/v1/risks/bulk", body)
		if status != 404 {
			t.Errorf("A's mixed list answered %d %.200s, want 404", status, resp)
		}
		if _, after := h.do(h.A, "GET", ownPath, ""); hashBody(after) != hashBody(ownBefore) {
			t.Errorf("A's own risk changed although the list held a foreign id (not all-or-nothing)")
		}
		if _, after := h.do(h.B, "GET", foreignPath, ""); hashBody(after) != hashBody(foreignBefore) {
			t.Errorf("B's risk changed after A's bulk request")
		}
		// The control: the same call over A's own risk alone does apply.
		own2 := h.seedFresh(h.A, KindRisk)
		if own2 == nil {
			t.Fatal("suite defect: cannot seed A's second risk")
		}
		cs, cb := h.do(h.A, "POST", "/api/v1/risks/bulk", jb(map[string]any{"type": "add_tags", "risk_ids": []string{own2[KindRisk]}, "tags": []string{"attacker"}}))
		if cs != 200 {
			t.Errorf("control: A's bulk request over A's own risk answered %d %.200s, want 200", cs, cb)
		}
	})

	t.Run("POST /api/v1/bulk-operations over every risk of A", func(t *testing.T) {
		ownRisk, foreign := h.seedFresh(h.A, KindRisk), h.seedFresh(h.B, KindRisk)
		if ownRisk == nil || foreign == nil {
			t.Fatal("suite defect: cannot seed the two risks")
		}
		foreignPath := "/api/v1/risks/" + foreign[KindRisk]
		_, foreignBefore := h.do(h.B, "GET", foreignPath, "")

		// An empty filter matches the whole register of the caller's tenant.
		status, resp := h.do(h.A, "POST", "/api/v1/bulk-operations", jb(map[string]any{
			"operation_type": "update", "filter_query": map[string]any{}, "update_data": map[string]any{"owner": "xt-sweep-" + h.run},
		}))
		if status != 201 {
			t.Fatalf("A's own bulk update answered %d %.200s, want 201", status, resp)
		}
		var op struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal([]byte(resp), &op)

		var done struct {
			Status    string `json:"status"`
			Processed int    `json:"processed_count"`
		}
		for i := 0; i < 60 && done.Status != "completed" && done.Status != "failed"; i++ {
			time.Sleep(250 * time.Millisecond)
			_, body := h.do(h.A, "GET", "/api/v1/bulk-operations/"+op.ID, "")
			_ = json.Unmarshal([]byte(body), &done)
		}
		if done.Status != "completed" {
			t.Fatalf("A's bulk update ended as %q, want completed", done.Status)
		}
		if done.Processed < 1 {
			t.Fatalf("A's bulk update processed %d risks: the test would prove nothing", done.Processed)
		}
		if _, after := h.do(h.B, "GET", foreignPath, ""); hashBody(after) != hashBody(foreignBefore) {
			t.Errorf("B's risk changed after A's bulk update over its whole register")
		}
	})
}

// probeChecks are the assertions a probe carries beyond the shared rules of
// Evaluate, for what a status cannot show. evaluateProbe applies them, so every
// run that evaluates the probe enforces them, not only the Bearer one (#1601).
var probeChecks = map[string]func(t *testing.T, o Observation){
	// A's job for B's framework is "failed", so no document was produced (RR-22).
	"POST /api/v1/reports/jobs": func(t *testing.T, o Observation) {
		var job struct {
			Status   string `json:"status"`
			Filename string `json:"filename"`
			Size     int64  `json:"size_bytes"`
		}
		if err := json.Unmarshal([]byte(o.AttackBody), &job); err != nil {
			t.Fatalf("A's job is not JSON: %v", err)
		}
		if job.Status != "failed" || job.Filename != "" || job.Size != 0 {
			t.Errorf("A's report job for B's framework is %q (file %q, %d bytes), want failed with no document", job.Status, job.Filename, job.Size)
		}
	},
}

// opsKindSet are the kinds that the ops test seeds on demand. seedBoth does not
// create them for both tenants: they have side effects (runs, jobs, approvals)
// that no aggregate probe needs.
func opsKindSet() map[Kind]bool {
	return map[Kind]bool{
		KindDryRun: true, KindExecution: true, KindBulkOp: true, KindNotification: true,
		KindEvidenceLink: true, KindControlLink: true, KindIncidentAction: true,
		KindAcceptedRisk: true, KindOnboarding: true,
	}
}
