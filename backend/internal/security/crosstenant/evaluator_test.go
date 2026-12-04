// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

import (
	"strings"
	"testing"
)

// pass is a clean parameterised probe: 404 for B's id, 404 for a random id, an
// unchanged object, a B control that worked.
func pass() Observation {
	return Observation{
		ControlStatus: 200, AttackStatus: 404, RandomStatus: 404,
		Verified: true, BeforeHash: "h", AfterHash: "h", AfterStatus: 200,
		Foreign: []string{"b-canary-0123456789", "11111111-2222-3333-4444-555555555555"},
	}
}

func hasFailure(fails []string, code string) bool {
	for _, f := range fails {
		if strings.HasPrefix(f, code+":") {
			return true
		}
	}
	return false
}

// TestHarness_DetectsLeak proves the gate is not vacuous: every shape of leak the
// suite exists to catch is fed to the evaluator as a recorded response, and each
// must be rejected. A clean observation must still pass, otherwise rejecting
// everything would look like success.
func TestHarness_DetectsLeak(t *testing.T) {
	if f := Evaluate(pass()); len(f) != 0 {
		t.Fatalf("a clean 404 probe must pass, got %v", f)
	}
	cleanList := Observation{
		Collection: true, ControlStatus: 200, ControlHasB: true, AttackStatus: 200,
		AttackBody: `{"items":[{"id":"own"}]}`, Foreign: []string{"b-canary-0123456789"},
	}
	if f := Evaluate(cleanList); len(f) != 0 {
		t.Fatalf("a clean list must pass, got %v", f)
	}

	cases := []struct {
		name string
		obs  func() Observation
		want string
	}{
		{"200 with B's canary in the body", func() Observation {
			o := pass()
			o.AttackStatus, o.RandomStatus = 200, 200
			o.AttackBody = `{"title":"b-canary-0123456789"}`
			return o
		}, FailLeak},
		{"200 for B's id even with an empty body", func() Observation {
			o := pass()
			o.AttackStatus, o.RandomStatus = 200, 200
			return o
		}, FailLeak},
		{"403 for B's id but 404 for a random id (existence oracle)", func() Observation {
			o := pass()
			o.AttackStatus, o.RandomStatus = 403, 404
			return o
		}, FailOracle},
		{"422 that is not in Allow", func() Observation {
			o := pass()
			o.AttackStatus, o.RandomStatus = 422, 422
			return o
		}, FailStatus},
		{"400 that is not in Allow", func() Observation {
			o := pass()
			o.AttackStatus, o.RandomStatus = 400, 400
			return o
		}, FailStatus},
		{"500 on a foreign id", func() Observation {
			o := pass()
			o.AttackStatus, o.RandomStatus = 500, 500
			return o
		}, FailServer},
		{"failed control (B's own token got 404)", func() Observation {
			o := pass()
			o.ControlStatus = 404
			return o
		}, FailVacuous},
		{"failed control (B's own token got 400)", func() Observation {
			o := pass()
			o.ControlStatus = 400
			return o
		}, FailVacuous},
		{"empty control list", func() Observation {
			o := cleanList
			o.ControlHasB = false
			return o
		}, FailVacuous},
		{"B's object changed after A's attempt", func() Observation {
			o := pass()
			o.AfterHash = "other"
			return o
		}, FailMutation},
		{"B's object gone after A's DELETE", func() Observation {
			o := pass()
			o.AfterStatus = 404
			return o
		}, FailMutation},
		{"B's id echoed in a list A can read", func() Observation {
			o := cleanList
			o.AttackBody = `{"items":[{"id":"11111111-2222-3333-4444-555555555555"}]}`
			o.Foreign = []string{"11111111-2222-3333-4444-555555555555"}
			return o
		}, FailEcho},
		{"B's canary in a collection body", func() Observation {
			o := cleanList
			o.AttackBody = `{"items":[{"title":"b-canary-0123456789"}]}`
			return o
		}, FailEcho},
		{"collection answering 500", func() Observation {
			o := cleanList
			o.AttackStatus = 500
			return o
		}, FailStatus},
		{"401 on a request that carries a token", func() Observation {
			o := pass()
			o.AttackStatus = 401
			return o
		}, FailHarness},
		{"rate limited", func() Observation {
			o := pass()
			o.AttackStatus, o.RandomStatus = 429, 429
			return o
		}, FailLimit},
		{"a throttle only for B's id is an oracle, not an invalid run", func() Observation {
			o := pass()
			o.AttackStatus, o.RandomStatus = 429, 404
			return o
		}, FailOracle},
		{"an Allow does not excuse the oracle", func() Observation {
			o := pass()
			o.AttackStatus, o.RandomStatus = 400, 404
			o.Allow = []int{400}
			return o
		}, FailOracle},
		{"an Allow does not excuse an echo", func() Observation {
			o := pass()
			o.AttackStatus, o.RandomStatus = 400, 400
			o.Allow = []int{400}
			o.AttackBody = `{"error":"b-canary-0123456789"}`
			return o
		}, FailEcho},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fails := Evaluate(tc.obs())
			if !hasFailure(fails, tc.want) {
				t.Fatalf("the evaluator accepted a leak it must reject: want %s, got %v", tc.want, fails)
			}
		})
	}
}

// TestEvaluate_AllowedStatusPasses: a status listed in Allow passes only when
// the oracle, mutation and echo rules also hold, so Allow is a narrow tool.
func TestEvaluate_AllowedStatusPasses(t *testing.T) {
	o := pass()
	o.AttackStatus, o.RandomStatus = 400, 400
	o.Allow = []int{400}
	if f := Evaluate(o); len(f) != 0 {
		t.Fatalf("an allowed 400 with every other rule satisfied must pass, got %v", f)
	}
	o.AttackStatus, o.RandomStatus = 201, 201
	o.Allow = []int{201}
	if f := Evaluate(o); len(f) != 0 {
		t.Fatalf("an allowed 201 with every other rule satisfied must pass, got %v", f)
	}
}

// TestEvaluate_ShortSuppliedIdsDoNotCutLongerOnes: an integer id A supplied
// earlier ("8") must not be cut out of a longer supplied id, which would leave a
// stub of B's canary in the body and fail as an echo. A real echo still fails.
func TestEvaluate_ShortSuppliedIdsDoNotCutLongerOnes(t *testing.T) {
	o := pass()
	o.AttackStatus, o.RandomStatus, o.Allow = 201, 201, []int{201}
	o.Foreign = []string{"xt-run1-b-"}
	o.AttackBody = `{"ID":"xt-run1-b-scoreconfig-8d56d3"}`
	o.Supplied = []string{"8", "56", "xt-run1-b-scoreconfig-8d56d3"}
	if f := Evaluate(o); len(f) != 0 {
		t.Fatalf("a body that only repeats the supplied id must pass, got %v", f)
	}
	o.AttackBody = `{"ID":"xt-run1-b-scoreconfig-8d56d3","other":"xt-run1-b-risk"}`
	if f := Evaluate(o); !hasFailure(f, FailEcho) {
		t.Fatalf("B's canary outside the supplied id must still fail as an echo, got %v", f)
	}
}

// TestEvaluate_SharedNameOwnCanariesOnly: on a shared name, A's body may carry
// A's own canary and nothing else, B's or another run's included.
func TestEvaluate_SharedNameOwnCanariesOnly(t *testing.T) {
	o := pass()
	o.AttackStatus, o.RandomStatus, o.Allow = 200, 200, []int{200}
	o.OwnPrefix = "xt-0a1b2c3d-a-"
	o.AttackBody = `{"label":"xt-0a1b2c3d-a-assetschema"}`
	if f := Evaluate(o); len(f) != 0 {
		t.Fatalf("A's own canary must pass, got %v", f)
	}
	for _, body := range []string{
		`{"label":"xt-0a1b2c3d-b-assetschema"}`,
		`{"label":"xt-99887766-b-assetschema"}`,
		`{"label":"xt-99887766-a-assetschema"}`,
	} {
		o.AttackBody = body
		if f := Evaluate(o); !hasFailure(f, FailEcho) {
			t.Errorf("%s: another tenant's canary must fail as an echo, got %v", body, f)
		}
	}
}

// TestEvaluate_ControlAllow: a typed control refusal counts only when it is a
// listed status and differs from the attack's, and every other rule still holds.
func TestEvaluate_ControlAllow(t *testing.T) {
	refused := func() Observation {
		o := pass()
		o.ControlStatus, o.ControlAllow = 400, []int{400}
		o.ControlMust, o.ControlBody = "no base_url to test", `{"error":"Integration has no base_url to test"}`
		return o
	}
	o := refused()
	if f := Evaluate(o); len(f) != 0 {
		t.Fatalf("an allowed 400 control against a 404 attack must pass, got %v", f)
	}

	cases := []struct {
		name string
		obs  func() Observation
		want string
	}{
		{"a control status not listed", func() Observation {
			o := refused()
			o.ControlStatus = 422
			return o
		}, FailVacuous},
		{"the allowed status without the refusal text past the ownership check", func() Observation {
			o := refused()
			o.ControlBody = `{"error":"tenant has no scanner licence"}`
			return o
		}, FailVacuous},
		{"no ControlMust at all", func() Observation {
			o := refused()
			o.ControlMust = ""
			return o
		}, FailVacuous},
		{"no ControlAllow at all", func() Observation {
			o := pass()
			o.ControlStatus = 400
			return o
		}, FailVacuous},
		{"the control answers what the attack answers", func() Observation {
			o := refused()
			o.AttackStatus, o.RandomStatus, o.Allow = 400, 400, []int{400}
			return o
		}, FailVacuous},
		{"a collection cannot use it", func() Observation {
			return Observation{Collection: true, ControlStatus: 400, AttackStatus: 200, ControlAllow: []int{400},
				ControlMust: "x", ControlBody: "x"}
		}, FailVacuous},
		{"the attack still leaks", func() Observation {
			o := refused()
			o.AttackStatus, o.RandomStatus = 200, 200
			return o
		}, FailLeak},
		{"the attack still answers differently from a random id", func() Observation {
			o := refused()
			o.RandomStatus = 403
			return o
		}, FailOracle},
		{"B's object still changed", func() Observation {
			o := refused()
			o.AfterHash = "changed"
			return o
		}, FailMutation},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if f := Evaluate(c.obs()); !hasFailure(f, c.want) {
				t.Fatalf("want %s, got %v", c.want, f)
			}
		})
	}
}

// TestEvaluate_ShortSuppliedIdDoesNotBreakALongerOne (#1580): an integer id
// supplied by an earlier probe must not cut a digit out of the score-config id
// A supplied, which would leave B's canary prefix in the body as a false echo.
func TestEvaluate_ShortSuppliedIdDoesNotBreakALongerOne(t *testing.T) {
	o := pass()
	o.AttackBody = `{"ID":"xt-b35ec16f-b-scoreconfig-95ef8b","Name":"attacker"}`
	o.Foreign = []string{"xt-b35ec16f-b-"}
	o.Supplied = []string{"8", "xt-b35ec16f-b-scoreconfig-95ef8b"}
	if f := Evaluate(o); len(f) != 0 {
		t.Fatalf("the supplied id read back must not fail, got %v", f)
	}
}

// TestEvaluate_ShortSuppliedIdDoesNotHideALeak: removing a short supplied
// value must not erase B's data that contains it.
func TestEvaluate_ShortSuppliedIdDoesNotHideALeak(t *testing.T) {
	o := pass()
	o.AttackBody = `{"title":"xt-b35ec16f-b-risk"}`
	o.Foreign = []string{"xt-b35ec16f-b-"}
	o.Supplied = []string{"5"}
	if f := Evaluate(o); len(f) == 0 {
		t.Fatal("B's canary in A's body must fail even when a supplied integer appears in it")
	}
}

// TestEvaluate_RequestsOwnIdsAreNotAnEcho: an error that repeats the id the
// attacker supplied is not a leak.
func TestEvaluate_RequestsOwnIdsAreNotAnEcho(t *testing.T) {
	o := pass()
	o.AttackBody = `{"error":"risk 11111111-2222-3333-4444-555555555555 not found"}`
	o.Supplied = []string{"11111111-2222-3333-4444-555555555555"}
	if f := Evaluate(o); len(f) != 0 {
		t.Fatalf("an echo of the supplied id must not fail, got %v", f)
	}
}
