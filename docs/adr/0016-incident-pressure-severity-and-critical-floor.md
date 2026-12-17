# 0016 — Incident pressure is graded by severity, and an open critical incident floors the tenant score at medium

Status: **accepted**
Proposed: 2026-12-16 under D-089, recorded as D-151 (#1665). Tech-lead sign-off: see the
review recorded on #1665.
Related: #1665, #1672 (regulatory follow-up), `docs/scoring/SCORE_MODEL.md`

## Context

Under `FormulaVersion` 2.2 the tenant score's `incident_pressure` factor was
`clamp(8·open + 20·critical_open)` with weight 0.15. An open `high` incident counted
the same as a `low` one, and one of them added 8 × 0.15 = 1.2 points out of 100. The
factor can add at most 15 points, so on its own it can never lift a tenant out of the
`low` band (< 25). An organisation with a critical incident in progress read "Faible"
on the first screen, which a regulated-finance CISO will not accept in a pilot demo.

`pkg/scoring/engine.go` (Risk.Score) and SmartScore are not touched: this is the
displayed model in `internal/domain/scoring` only.

## Options

**Q1 — Grade by severity?**
(a) keep critical-vs-rest; (b) grade the four existing severities; (c) add an age or
response-time dimension.

**Q2 — Band floor?**
(a) points only; (b) one floor on the band; (c) floor plus escalation (three critical
incidents mean `high`).

**Q3 — Weight?**
(a) raise 0.15, taking weight from the other three factors; (b) keep 0.15 with the
floor; (c) take incidents out of the score and show them beside it.

## Decision

1. **Q1 (b).** `incident_pressure = clamp(2·low + 8·medium + 20·high + 50·critical)`
   over incidents whose status is `open`, `in_progress` or `investigating`. Severity
   already exists on every incident, so no migration. A medium incident keeps 2.2's 8
   points, so a quiet tenant sees no change. Two open critical incidents saturate the
   factor.
   - `in_progress` is new to the count. The incident API writes `in_progress` for an
     incident under way, while 2.2 counted only `open` and `investigating`, so an
     incident in progress (the very case reported) added nothing. The Action Center
     already reads the three statuses (#902); the score now agrees with it.
2. **Q2 (b).** While at least one critical incident is open, the displayed tenant score
   is never below `CriticalIncidentFloor` = `BandMediumFloor` = 25.0.
   - The inherent score is lifted to 25.0 when below it, and the mitigation credit cannot
     take the residual (the displayed value) back below 25.0. `Value`, `Band`, inherent
     and residual stay consistent, and residual ≤ inherent still holds.
   - The floor is an explicit breakdown line placed after the factors:
     `critical_incident_floor`, weight 0, raw 25, contribution = the points added to the
     inherent score. The lines still sum to the inherent value. `inputs` carries
     `critical_incident_floor: 25`.
   - A value already at or above 25.0 is untouched and gets no line.
   - The floor never applies without incident data or to a tenant that is not measured.
     A `high` incident gets points, never a floor.
3. **Q3 (b).** Weight stays 0.15. Showing incidents beside the score is the separate
   display issue and is additive.
4. `FormulaVersion` 2.2 → 2.3. Stored snapshots keep the version they were computed
   under and are never recomputed; each history point now returns its `formula_version`.

## Why

- With weight 0.15 points alone cannot move a band (maximum 15), so no re-grading fixes
  the reported problem; a floor does, and it fits in one sentence a CISO can repeat.
- Moving weight (Q3 a) changes the meaning of every tenant's number on all four factors
  for a problem the floor already solves. Removing incidents (Q3 c) blinds the score to
  the most important live event, the opposite of the complaint.
- An age dimension (Q1 c) needs timestamps the score input does not carry, and makes the
  number drift with no new event, which is hard to explain.
- Escalating floors (Q2 c) are deferred: one rule first, tuned on pilot feedback.

## Consequences

- A pilot tenant with an open critical incident jumps to at least 25 on the day this
  ships; the history chart shows a step, explained by the per-point `formula_version`.
- A single noisy critical incident can make the score read `medium`. The rule is one
  constant on purpose, so it is easy to tune.
- The floor line has weight 0 by design. A client that renders `weight × raw =
  contribution` must render this line as an adjustment, not as a weighted factor.
- No regulatory alignment is claimed. What COBAC and BCEAO expect for incident
  reporting is not sourced yet; it is tracked by #1672, which stays open until the
  official texts are found.
