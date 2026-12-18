//go:build crosstenant

// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

import (
	"encoding/json"
	"sync"
	"time"
)

// opsSeeders creates the kinds of probe_ops.go through the API, as the user a
// real client would be. No row is written by SQL.
func opsSeeders() map[Kind]seeder {
	linked := func(h *harness, p *principal) map[Kind]string {
		c := h.seedFresh(p, KindControl)
		if c == nil {
			return nil
		}
		e := h.create(p, "/api/v1/evidence", jb(map[string]any{
			"title": h.canary(p, KindEvidenceLink), "description": h.canary(p, KindEvidenceLink),
			"control_ids": []string{c[KindControl]},
		}))
		if e == "" {
			return nil
		}
		return map[Kind]string{
			KindEvidenceLink: e, KindControlLink: c[KindControl],
			KindControl: c[KindControl], KindFramework: c[KindFramework],
		}
	}
	return map[Kind]seeder{
		KindDryRun: func(h *harness, p *principal) map[Kind]string {
			rule := h.manualRule(p, KindDryRun)
			if rule == "" {
				return nil
			}
			id := h.create(p, "/api/v1/automation/rules/"+rule+"/dry-run", `{}`)
			return with(one(KindDryRun, id), KindRule, rule)
		},
		KindExecution: func(h *harness, p *principal) map[Kind]string {
			rule := h.manualRule(p, KindExecution)
			if rule == "" {
				return nil
			}
			id := h.create(p, "/api/v1/automation/rules/"+rule+"/run", `{"confirm":true}`)
			return with(one(KindExecution, id), KindRule, rule)
		},
		KindBulkOp: func(h *harness, p *principal) map[Kind]string {
			// An export over a filter that matches no risk: the worker reads and
			// writes nothing. It is awaited, so the row is final when B reads it.
			id := h.create(p, "/api/v1/bulk-operations", jb(map[string]any{
				"operation_type": "export", "filter_query": map[string]any{"status": "xt-no-such-status"}, "export_format": "json",
			}))
			if id == "" {
				return nil
			}
			for i := 0; i < 60; i++ {
				_, body := h.do(p, "GET", "/api/v1/bulk-operations/"+id, "")
				var op struct {
					Status string `json:"status"`
				}
				_ = json.Unmarshal([]byte(body), &op)
				if op.Status == "completed" || op.Status == "failed" {
					return one(KindBulkOp, id)
				}
				time.Sleep(250 * time.Millisecond)
			}
			h.t.Logf("seed: bulk operation %s of %s did not finish in 15s", id, p.name)
			return nil
		},
		KindNotification: func(h *harness, p *principal) map[Kind]string {
			// No route writes a notification for its own user, so one is produced
			// the way production does: a rule whose notify action targets the
			// admins, run by the root (who is the tenant's admin).
			msg := h.canary(p, KindNotification) + "-" + randHex(3)
			rule := h.create(p, "/api/v1/automation/rules", jb(map[string]any{
				"name": msg, "description": msg, "trigger": "manual",
				"actions": []map[string]any{{"type": "notify", "channels": []string{"in_app"}, "target": "admin", "message": msg}},
			}))
			if rule == "" {
				return nil
			}
			if st, body := h.do(p, "POST", "/api/v1/automation/rules/"+rule+"/run", `{"confirm":true}`); st != 200 {
				h.t.Logf("seed: run of notify rule as %s answered %d %.200s", p.name, st, body)
				return nil
			}
			st, body := h.do(p, "GET", "/api/v1/notifications", "")
			if st != 200 {
				return nil
			}
			var list struct {
				Data []struct {
					ID      string `json:"id"`
					Message string `json:"message"`
				} `json:"data"`
			}
			_ = json.Unmarshal([]byte(body), &list)
			for _, n := range list.Data {
				if n.Message == msg {
					p.learn(n.ID)
					return one(KindNotification, n.ID)
				}
			}
			h.t.Logf("seed: no notification with the canary in the list of %s", p.name)
			return nil
		},
		KindEvidenceLink: linked,
		KindControlLink:  linked,
		KindIncidentAction: func(h *harness, p *principal) map[Kind]string {
			i := h.seedFresh(p, KindIncident)
			if i == nil {
				return nil
			}
			c := h.canary(p, KindIncidentAction)
			id := h.create(p, "/api/v1/incidents/"+i[KindIncident]+"/actions", jb(map[string]any{"title": c, "description": c}))
			return with(one(KindIncidentAction, id), KindIncident, i[KindIncident])
		},
		KindAcceptedRisk: func(h *harness, p *principal) map[Kind]string {
			return h.acceptedRisk(p)
		},
		KindOnboarding: func(h *harness, p *principal) map[Kind]string {
			return map[Kind]string{KindOnboarding: p.tenantID}
		},
	}
}

// manualRule creates a rule that only a human run starts (trigger "manual"), so
// no platform event fires it behind the test's back, and returns its id.
func (h *harness) manualRule(p *principal, kind Kind) string {
	c := h.canary(p, kind) + "-" + randHex(3)
	return h.create(p, "/api/v1/automation/rules", jb(map[string]any{
		"name": c, "description": c, "trigger": "manual",
		"actions": []map[string]any{{"type": "notify", "channels": []string{"in_app"}, "target": "admin", "message": c}},
	}))
}

var (
	approverMu sync.Mutex
	approvers  = map[*principal]*principal{}
)

// approverFor is a second admin of p's tenant, created and logged in through the
// production routes: four-eyes forbids the requester from deciding their own
// request, so an acceptance needs another person.
func (h *harness) approverFor(p *principal) *principal {
	approverMu.Lock()
	a, ok := approvers[p]
	approverMu.Unlock()
	if ok {
		return a
	}
	n := randHex(4)
	email := "xt-" + h.run + "-" + p.name + "-ap" + n + "@xt.example.com"
	status, body := h.do(p, "POST", "/api/v1/users", jb(map[string]any{
		"email": email, "username": "xtap" + n + p.name, "full_name": h.canary(p, KindAcceptedRisk),
		"password": testPassword, "role": "admin",
	}))
	if status != 201 {
		h.t.Logf("seed: POST users (approver) as %s answered %d %.200s", p.name, status, body)
		return nil
	}
	a = &principal{name: p.name, email: email, tenantID: p.tenantID, memo: map[Kind]map[Kind]string{}, ids: map[string]struct{}{}}
	a.userID = h.idOf(p, body)
	h.login(a)
	approverMu.Lock()
	approvers[p] = a
	approverMu.Unlock()
	return a
}

// acceptedRisk walks a risk through the production lifecycle to residual_accepted
// and leaves a second, approved and unspent governance request behind it, which
// is what POST /risks/:id/acceptance/renew needs.
func (h *harness) acceptedRisk(p *principal) map[Kind]string {
	appr := h.approverFor(p)
	if appr == nil {
		return nil
	}
	fail := func(step string, status int, body string) map[Kind]string {
		h.t.Logf("seed: accepted risk, %s as %s answered %d %.200s", step, p.name, status, body)
		return nil
	}
	// One workflow per request type and tenant: the first call creates it, later
	// ones answer 409 and the existing one is used.
	h.do(p, "POST", "/api/v1/governance/workflows", jb(map[string]any{
		"name": h.canary(p, KindAcceptedRisk), "request_type": "risk_acceptance",
		"steps": []map[string]any{{"approver_role": "admin"}},
	}))
	r := h.seedFresh(p, KindRisk)
	if r == nil {
		return nil
	}
	risk := r[KindRisk]
	for _, to := range []string{"identified", "assessed", "treatment_planned"} {
		if st, b := h.do(p, "POST", "/api/v1/risks/"+risk+"/transition", jb(map[string]any{"to": to})); st != 200 {
			return fail("transition to "+to, st, b)
		}
	}
	if st, b := h.do(p, "POST", "/api/v1/risks/"+risk+"/mitigations", jb(map[string]any{
		"title": h.canary(p, KindAcceptedRisk), "description": "x", "status": "PLANNED",
	})); st != 201 {
		return fail("create mitigation", st, b)
	}
	if st, b := h.do(p, "POST", "/api/v1/risks/"+risk+"/transition", `{"to":"in_treatment"}`); st != 200 {
		return fail("transition to in_treatment", st, b)
	}
	approve := func() bool {
		st, b := h.do(p, "POST", "/api/v1/governance/approvals", jb(map[string]any{
			"title": h.canary(p, KindAcceptedRisk), "entity_type": "risk_acceptance", "entity_id": risk, "request_type": "risk_acceptance",
		}))
		if st != 201 {
			fail("request approval", st, b)
			return false
		}
		id := h.idOf(p, b)
		if st, b := h.do(appr, "POST", "/api/v1/governance/approvals/"+id+"/decide", `{"decision":"approve","comment":"xt"}`); st != 200 {
			fail("decide approval", st, b)
			return false
		}
		return true
	}
	if !approve() {
		return nil
	}
	if st, b := h.do(p, "POST", "/api/v1/risks/"+risk+"/transition", `{"to":"residual_accepted"}`); st != 200 {
		return fail("transition to residual_accepted", st, b)
	}
	// The first approval is spent on the acceptance: a renewal needs a new one.
	if !approve() {
		return nil
	}
	return map[Kind]string{KindAcceptedRisk: risk, KindRisk: risk}
}
