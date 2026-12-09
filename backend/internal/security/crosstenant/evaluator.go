// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Observation is everything the live harness recorded about one probe. The
// evaluator is a pure function of it, so the rules that decide pass or fail are
// unit-tested without a server (TestHarness_DetectsLeak) and the live suite
// cannot quietly weaken them.
type Observation struct {
	// Collection is a list or aggregate GET with no id in its path: A is expected
	// to get a 2xx with only its own data. There is no random-UUID comparison.
	Collection bool
	// Aggregate marks a collection whose body is numbers or settings rather than
	// rows, so the control cannot show a B id in it. The control then proves the
	// route answers for B, not that B's data is in the body; the report says so.
	Aggregate bool

	ControlStatus int
	ControlBody   string
	// ControlHasB: the control body names one of B's ids or canaries. Required
	// for a non-aggregate collection, otherwise the list was empty and the probe
	// proves nothing.
	ControlHasB bool

	AttackStatus int
	AttackBody   string
	RandomStatus int

	// BeforeHash and AfterHash are B's own read of the target around A's attempt.
	// Verified is false when the kind has no read route.
	Verified              bool
	BeforeHash, AfterHash string
	// AfterStatus is B's read after the attempt; a DELETE must leave it at 200.
	AfterStatus int

	// Allow lists extra pass statuses for the attack, granted per probe with a
	// reason and a register row.
	Allow []int
	// ControlAllow lists non-2xx statuses the control may answer, granted per
	// probe with a reason and a register row, for a route that stops at an
	// external system once it has found the owner's object. Such a control counts
	// only when the attack answered a different status for the same id: the
	// difference is the proof that the id resolved for B and not for A.
	ControlAllow []int
	// ControlMust is text an allowed control status must carry in its body: the
	// refusal the route gives past its ownership check, so a 400 raised before
	// the lookup cannot stand in for one raised after it. Required with
	// ControlAllow (ratchet).
	ControlMust string
	// OwnPrefix, when set, is the canary prefix of A's own data ("xt-<run>-a-").
	// A Shared probe addresses a name every tenant holds a row under, so a query
	// that lost its tenant filter can return any tenant's row, including one of
	// another run whose canary is not in Foreign. Every canary in A's body must
	// then be A's own.
	OwnPrefix string
	// Foreign are B's ids and canaries; no A body may contain one.
	Foreign []string
	// Supplied are the ids the attacker put in the request itself. An error that
	// repeats them is not a leak, so they are removed before the scan.
	Supplied []string
}

// Failure codes. They are stable so a report can quote them.
const (
	FailVacuous  = "VACUOUS"
	FailLeak     = "LEAK"
	FailServer   = "SERVER_ERROR"
	FailHarness  = "HARNESS_401"
	FailLimit    = "RATE_LIMITED"
	FailStatus   = "STATUS_NOT_ALLOWED"
	FailOracle   = "ORACLE"
	FailMutation = "MUTATION"
	FailEcho     = "ECHO"
)

// Evaluate returns the failures of one observation. An empty result is a pass.
func Evaluate(o Observation) []string {
	var out []string
	fail := func(code, format string, a ...any) {
		out = append(out, code+": "+fmt.Sprintf(format, a...))
	}

	// 0. A throttle that answers for B's id and not for a random one is an
	// existence oracle (A reached B's object and spent its window), not an
	// invalid run: report it before the rate-limit rule discards the run.
	if !o.Collection && o.AttackStatus == 429 && o.RandomStatus != 429 {
		fail(FailOracle, "A gets 429 for B's id but %d for a random id: A's request reached B's object", o.RandomStatus)
		return out
	}

	// 1. Control. No control, no coverage.
	controlAllowed := false
	for _, s := range o.ControlAllow {
		if s == o.ControlStatus && o.ControlMust != "" && strings.Contains(o.ControlBody, o.ControlMust) {
			controlAllowed = true
		}
	}
	switch {
	case o.ControlStatus == 429 || o.AttackStatus == 429 || o.RandomStatus == 429:
		fail(FailLimit, "a request was rate limited; the run is invalid")
		return out
	case controlAllowed && !o.Collection && o.ControlStatus != o.AttackStatus:
		// pass: B got past the ownership check to a typed refusal A never reached.
	case controlAllowed:
		fail(FailVacuous, "control answered %d, the same as the attack: it does not show that B's id resolved for B", o.ControlStatus)
	case o.ControlStatus < 200 || o.ControlStatus > 299:
		fail(FailVacuous, "control (B's own token) answered %d, not 2xx", o.ControlStatus)
	case o.Collection && !o.Aggregate && !o.ControlHasB:
		fail(FailVacuous, "control list holds none of B's ids or canaries, so an empty list would pass")
	}

	if o.AttackStatus == 401 || o.RandomStatus == 401 {
		fail(FailHarness, "401 on a request that carries a valid token is a suite defect")
		return out
	}

	if o.Collection {
		if o.AttackStatus < 200 || o.AttackStatus > 299 {
			fail(FailStatus, "collection answered %d for A", o.AttackStatus)
		}
	} else {
		allowed := false
		for _, s := range o.Allow {
			if s == o.AttackStatus {
				allowed = true
			}
		}
		switch {
		case allowed:
			// pass, per probe, with a register row. Only an exact status
			// listed in Allow gets here; the oracle, mutation and echo rules
			// below still apply to it.
		case o.AttackStatus >= 200 && o.AttackStatus <= 299:
			fail(FailLeak, "A got %d for B's id", o.AttackStatus)
		case o.AttackStatus >= 500:
			fail(FailServer, "A got %d for B's id", o.AttackStatus)
		case o.AttackStatus == 404 || o.AttackStatus == 403:
			// pass
		default:
			fail(FailStatus, "A got %d for B's id; only 404 or 403 pass (400/422 mean validation ran before ownership)", o.AttackStatus)
		}
		if o.AttackStatus != o.RandomStatus {
			fail(FailOracle, "A gets %d for B's id but %d for a random id: the difference confirms B's object exists", o.AttackStatus, o.RandomStatus)
		}
	}

	if o.Verified {
		if o.BeforeHash != o.AfterHash {
			fail(FailMutation, "B's object changed after A's attempt")
		}
		if o.AfterStatus != 0 && (o.AfterStatus < 200 || o.AfterStatus > 299) {
			fail(FailMutation, "B's object answers %d after A's attempt", o.AfterStatus)
		}
	}

	if hits := echoes(o.AttackBody, o.Foreign, o.Supplied); len(hits) > 0 {
		fail(FailEcho, "A's response contains B data: %s", strings.Join(hits, ", "))
	}
	if o.OwnPrefix != "" {
		for _, c := range canaryRe.FindAllString(o.AttackBody, -1) {
			if c != o.OwnPrefix {
				fail(FailEcho, "A's response to a shared name carries another tenant's canary %q", c)
				break
			}
		}
	}
	return out
}

// canaryRe matches the prefix of a suite canary: xt-<run>-<principal>-.
var canaryRe = regexp.MustCompile(`xt-[0-9a-f]{8}-[a-z]+-`)

// echoes returns the foreign strings found in body once the request's own
// values are removed. They are removed longest first: a short value (a
// sequential integer id) removed first would cut a digit out of a longer one,
// which then stays in the body and is reported as an echo (#1580). Values
// under 8 characters are not removed at all, for the same reason foreign
// values that short are not searched for.
func echoes(body string, foreign, supplied []string) []string {
	own := make([]string, 0, len(supplied))
	for _, s := range supplied {
		if len(s) >= 8 {
			own = append(own, s)
		}
	}
	sort.SliceStable(own, func(i, j int) bool { return len(own[i]) > len(own[j]) })
	for _, s := range own {
		body = strings.ReplaceAll(body, s, "")
	}
	var hits []string
	for _, f := range foreign {
		// A sequential integer id is a substring of almost any body, so an
		// integer cannot be searched for; those kinds rely on their canary.
		if len(f) < 8 {
			continue
		}
		if strings.Contains(body, f) {
			hits = append(hits, f)
		}
	}
	return hits
}
