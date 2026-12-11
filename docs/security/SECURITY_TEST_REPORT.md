# Security test report

| | |
|---|---|
| Date | 2026-11-26 |
| Base commit | `ae28a16f` (develop, merged into the branch on 2026-11-27), branch `security/1319-cross-tenant-suite` |
| Issue | #1319 (part of #229) |
| Threat model | [`THREAT_MODEL.md`](THREAT_MODEL.md) |
| Gap register | [`ASVS_GAP_REGISTER.md`](ASVS_GAP_REGISTER.md) |
| Sign-off | Owner, 2026-11-27, with conditions: D-130 in [`docs/DECISIONS.md`](../DECISIONS.md). Before launch: #1207, #1520, #1521 (#1518 closed: RR-03) |

This report records what was run, how, and what it found. It is evidence for the
launch gate, not a penetration test: no one attacked the system by hand beyond
the automated probes described here. Findings that are tracked in private
security advisories are named by their advisory id only, as `SECURITY.md`
requires, until their fix is released.

## 1. Cross-tenant suite (live, Postgres)

**What it is.** `backend/internal/security/crosstenant/`. Two organisations
register through the real API (`POST /api/v1/auth/register`) on the real server
binary, booted on Postgres 16 and Redis 7 with `TENANT_GUARD=enforce` and
`APP_ENV=test` (the non-production error handler; the rate limits are raised for
this job only, D-129; the MFA policy is the production one). Tenant B
gets one object of each seeded kind through the API, and every text field carries
a per-run canary. Tenant A's token is then pointed at B's ids.

**What counts as a pass** (D-129):
- A's request on B's id answers 404 (preferred) or 403.
- It answers the same status as for a random UUID on the same route, so no
  existence oracle.
- B's object reads the same (same body hash) before and after A's attempt.
- No A response contains a B id or B's canary.
- B's own token gets 2xx on the same route and body: the positive control. A
  failed control fails the probe as vacuous; it is never skipped. Two routes stop
  at an external system the suite cannot reach once they have loaded B's object;
  there the control may answer a typed 400 instead, only when its body carries
  the refusal given past the ownership check and the attack answered something
  else for the same id (RR-17, `TestEvaluate_ControlAllow`).
- The boot log holds no `tenantguard` line.

Any 2xx, 5xx, 401 or 429 fails. A 400 or 422 fails unless that probe allows it,
with a reason and a row below. `TestHarness_DetectsLeak` feeds 19 known-bad
responses to the checker and requires each one to be rejected.

A few values are not B's object but a name every tenant addresses the same way:
an asset category, a CVE of the deployment-wide catalogue. Each tenant holds its
own row under that name, so A's request answers 2xx on A's own row. For those
(RR-16) the probe checks that B's own row, read by B, is unchanged and that every
canary in A's body is A's own (`TestEvaluate_SharedNameOwnCanariesOnly`).

**Coverage gate.** A ratchet (`ratchet_test.go`, runs in unit CI) reads the route
table from `cmd/server/main.go` and fails when a route has neither a probe nor a
written exemption, when a group has no passing probe, when a probe names a route
that no longer exists, or when an exemption cites a register row that is not in
this file. `TestRatchet_NoOpenRRRows` (#1521) is the closing gate of D-130: the
exemptions still carried by RR-01, RR-03, RR-04, RR-05, RR-06, RR-08 and RR-09
may only go down. Each child issue (#1528 to #1532) lowers its count in
`openRRRemaining` in the PR that adds its probes. The test fails if an exemption
is re-added under one of these rows, or if a row shrinks without its count being
lowered. Since #1531 closed RR-05, RR-06 and RR-08 on 2026-12-09, every row is
at 0 and `openRRRemaining` is empty: RR-01 (#1529, #1530), RR-03 (#1518), RR-04
and RR-09 (#1519), RR-05, RR-06 and RR-08 (#1531).

**Coverage** (499 routes in 60 groups, counted by the ratchet's own classifier,
recounted after #1528, #1529, #527, #1519, #1530 and #1531 on 2026-12-09):

| Route class | Total | Probed live | of which allowed (row) | Exempt (row) | Exempt, nothing to name | Auto-exempt¹ |
|---|---|---|---|---|---|---|
| Parameterised | 233 | 215 | 13² | 3 | 1 | 14 |
| Collection GET | 150 | 117 | 0 | 0 | 0 | 33 |
| Write without an id in the path | 116 | 33 | 13 | 1 | 72 | 10 |
| **Total** | **499** | **365** | **26** | **4** | **73** | **57** |

¹ The isolation registry records the route as public by design, machine-authenticated
or self-scoped.
² 11 with an allowed attack status, 2 with an allowed control status (RR-17).

These counts are recomputed with the ratchet's own classifier (`needsCoverage`,
`IsParameterised`) from `probes.go` and `exemptions.go`. Check: 365 + 4 + 73 + 57 =
499, and 215 + 3 + 1 + 14 = 233, 117 + 0 + 0 + 33 = 150, 33 + 1 + 72 + 10 = 116.
The 4 exemptions by row: RR-14 1, RR-15 1, RR-19 1, RR-24 1. The 26 allowances by
row: RR-15 4, RR-16 4, RR-10 3, RR-11 3, RR-13 3, RR-17 2 (control status), RR-18 2,
RR-20 2, RR-21 1, RR-22 1, RR-23 1.

**Operations probes (#1530).** Automation runs, bulk operations, notifications,
reports, evidence links, incident actions, risk acceptance and onboarding are in
`probe_ops.go`, seeded through the API by `seed_ops_test.go` (no SQL seed) and run
by `TestCrossTenant_Automation_Bulk_Notifications_Reports`
(`suite_ops_test.go`), one subtest per route. `TestCrossTenant` skips these rows
so each route runs once. Besides the shared rules, that test requires A's report
job for B's framework to be `failed`, and checks that a bulk-operation job over
the whole register of A, and a `/risks/bulk` list holding A's risk and B's risk,
leave B's risks (and, for the list, A's own risk) unchanged. 14 routes moved from
RR-01 to probed (5 of them with an allowance, RR-20 to RR-23); `POST
/automation/dry-runs/:id/cancel` stays exempt under RR-24. With #1529, this
closes RR-01.

The suite probes every parameterised and collection route except the 4
exemptions listed against a register row in
`backend/internal/security/crosstenant/exemptions.go`; no group is exempted as a
whole. The control chain (compliance sub-resources, `controls`,
`control-exceptions` and a risk's control mappings, 25 routes) runs as
`TestCrossTenant_Compliance` since #1528, and the vulnerability, CTI,
attack-surface, integration and vendor-link routes as
`TestCrossTenant_Vulnerabilities_Cti_AttackSurface` since #1529.
The artefact routes (#1531, 15 routes) run as `TestCrossTenant_Artefacts`: the
harness uploads an evidence file, an avatar and a logo (a PNG carrying B's canary
in a text chunk, stored byte for byte), waits for a report and a report job to
finish rendering, has a second user of B request the approval that B's root user
then decides or defers, and seeds the throttled invitation first so that its
control runs once the 60 s resend cooldown is over. The AI routes answer through
the deterministic template assistant that production uses without an
`ANTHROPIC_API_KEY`; no provider is stubbed. `POST /ai/assistant/query` names no id:
each tenant gets a risk titled with its canary and a shared search word, both ask
for that word, each answer must cite its own tenant's risk, and A's must hold
none of B's data. The event stream runs as
`TestCrossTenant_SSE_Bounded`: A subscribes to `/realtime/events` (session
cookie and Bearer, with a replay cursor), B's tenant emits an event while A
listens (a risk created through the API), and the read stops after 2 s and the
client closes the connection (the test does not observe the server side
releasing it). A's stream must carry nothing of B's; B's own subscription with
the same trigger must carry, live, the event that trigger emitted (the created
risk's id). The test fails when it takes over 60 s (checked at its end). A token
in the query string alone is refused (401): #527 removed that fallback, and
`/mitigations/events` with it.
It does not prove "all routes".

**What a collection probe proves.** Of the 117 collection probes, 30 are lists of
a seeded kind, 86 are aggregates (dashboards, stats, counts) and 1 is the event
stream above. An aggregate probe
proves that B gets a 2xx and that A's body holds no B id and no B canary. It cannot
see a numeric leak: a count or an average that includes B's rows. F1 was such a
leak; the evaluator did not see it, and the tenant guard log did. For aggregates,
the guard of numeric leaks is that log (`scripts/ci/cross-tenant.sh` fails on any
`tenantguard` line) plus the unit tests of each aggregate, not the probe.

**Run it**
```
make test-cross-tenant          # throwaway Postgres and Redis in Docker, then scripts/ci/cross-tenant.sh
```
CI runs it in the `cross-tenant-suite` job of `.github/workflows/ci.yml`. The job
is required by the summary job.

**Result.** A local run of `scripts/ci/cross-tenant.sh` on a fresh Postgres 16
database after #1528, #1529 and #1530 (merge e42e0f1b, 2026-12-04), with exit 0 and
no `tenantguard` line in the boot log:
```
--- PASS: TestCrossTenant_Automation_Bulk_Notifications_Reports (1.73s)
--- PASS: TestCrossTenant_Seeds (3.75s)
--- PASS: TestCrossTenant (7.71s)
--- PASS: TestCrossTenant_Compliance (2.46s)
--- PASS: TestCrossTenant_Vulnerabilities_Cti_AttackSurface (2.24s)
ok  	github.com/opendefender/openrisk/internal/security/crosstenant	17.883s
```
`TestCrossTenant_Vulnerabilities_Cti_AttackSurface` holds the vulnerability, CTI,
attack-surface, integration and vendor-link probes, one subtest per route. Every
kind is seeded through the API except one synthetic row of the CVE catalogue,
`cti_vulnerabilities`, which is deployment-wide (no tenant column) and written only
by the feed sync (`SQLSeeds` in `probes.go`).

**Result on #1521** (2026-11-27). Two consecutive runs of `make test-cross-tenant`
on a fresh database, with the four new tests and the F9 fixes:
```
--- PASS: TestCrossTenant_CookieSession (16.61s)
--- PASS: TestCrossTenant_TwoTenantPrincipal (8.20s)
--- PASS: TestCrossTenant_OwnObjectForeignBodyID (1.79s)
--- PASS: TestCrossTenant_MFABranches (17.64s)
--- PASS: TestCrossTenant_Seeds (1.12s)
--- PASS: TestCrossTenant (8.16s)
ok  	github.com/opendefender/openrisk/internal/security/crosstenant	53.519s
```
Each run reported 0 FAIL, 2026 PASS and 1 SKIP. The skip is the `asset_ids` probe,
blocked on #1517: `blocked on #1517: the control with A's own ids answers 500`.

**The suite is not vacuous.** With the production fixes below stashed, the same
script exits 1. Ten probes fail, and the guard logs two refused queries.

### Findings of the suite

| Id | Finding | Severity | Status |
|---|---|---|---|
| F1 | Cross-tenant read of score aggregates | critical (policy) · CVSS medium | Fixed in #1319, GHSA-m6gp-q4m7-27c6 |
| F2 | Cross-tenant read through a stored foreign reference, on write and on read | critical (policy) · CVSS medium | Fixed in #1319, GHSA-3x9h-57v5-w5q3 |
| F3 | Cross-tenant e-mail disclosure by user id, through two fields | critical (policy) · CVSS medium | Fixed in #1319, GHSA-39cg-g3rv-985p |
| F4 | Incident update and delete answered 500 and 204 for a foreign id; no data reached | low | Fixed in #1319: typed `ErrNotFound`, 404 |
| F5 | Five mitigation routes answered 400 with the typed error text for a foreign id; no data reached | low | Fixed in #1319: one 404 body |
| F6 | Cross-tenant read and write of scoring configurations | critical (policy) · CVSS medium | Fixed in #1319, GHSA-m6gp-q4m7-27c6 |
| F7 | One run in eight echoed a B canary in A's response on `POST /score-engine/configs`. Not reproduced in 12 later runs, and no path from the config store to that response was traced. Leading hypothesis: fasthttp aliasing (Fiber returns views of the request buffer, and F6's store kept such a string as a map key) | high (unconfirmed) → most likely a checker false positive | Hardened in #1319: `Immutable: true` in `fiber.Config` makes Fiber's accessors (`c.Params`, `c.Query`, `c.Get`, `c.Body`, ...) return copies (D-129). Raw fasthttp calls are not covered; the two in the code copy or hash at once (`asset_handler.go:100`, `pkg/cache/decoration.go:118`). A test pins the setting. **Explained by #1529:** a run on 2026-11-30 reproduced it with the hardening in place, and the body named only the id A had put in its own query (`{"ID":"xt-…-b-scoreconfig-8d56d3",…}`). The checker removes the ids A supplied before it searches for B's data, and it had first removed an earlier integer incident id (`8`), which cut the longer id and left B's canary prefix. The checker now ignores supplied values under 8 characters and removes the longest first (`TestEvaluate_ShortSuppliedIdsDoNotCutLongerOnes`); 3 runs since are clean. #1521 reproduced it independently, 1 run in 4, with the same fragment (F9). The body of the original #1319 occurrence was not kept, so that one is attributed to this cause by mechanism, not by evidence |
| F8 | Found in security review, not by the suite. A workflow step's `approver_user_ids` are stored unchecked, and the approval notifier loaded those users across tenants: it e-mailed and notified another tenant's user an attacker-titled request | medium | Fixed in #1319: the notifier resolves only active members of the request's tenant, test `approval_notifier_tenant_test.go` |
| F9 | Found in #1521, in the harness rather than in the product. Each verification read used the same URL as its before-read, so it hit the 5-minute response cache. That cache is cleared only for the tenant that writes, so B's after-read replayed the before-read, and a mutation check could pass while the row had changed. Once the cache was bypassed, two further false positives appeared. A fresh risk's `updated_at` moves by less than 10 ms after its create with no other request (5 of 20 risks). The echo scan cut a long id the attacker had supplied with a short one, leaving a fragment of B's canary | medium (assurance) | Fixed in #1521. Every verification read gets its own query string (`uncached`). The before-read waits for two identical reads (`settled`). The echo scan strips supplied ids of 8 characters or more, longest first. `TestEvaluate_SuppliedIdsStripLongestFirst` fails on the previous code. The suite was re-run with the fix: no mutation and no leak |

`SECURITY.md` treats any flaw that lets one tenant read or change another tenant's
data as critical, whatever its CVSS score: F1, F2, F3 and F6 are critical by that
policy. The CVSS rating is the one recorded in the advisory.

Functional defects found on the way, none of them a cross-tenant leak: #1169,
#1516, #1517, #1518, #1519, and by #1529: #1560 (a connector without a webhook
fails with 500 for every tenant after the first: its empty token hits a
deployment-wide unique index) and #1561 (re-saving a connector, and every live
pull, updates without a tenant filter; refused under `TENANT_GUARD=enforce`).

## 2. SAST

| | |
|---|---|
| Tool | gosec v2.29.0, the version pinned in `.github/workflows/security-scanning.yml` |
| Command | `cd backend && gosec -no-fail -quiet -fmt json -out gosec.json ./...` |
| Scope | 886 files, 174,456 lines, test files excluded (gosec default) |
| Result | 47 issues: 12 high, 14 medium, 21 low. 3 `#nosec` |

Triage of the high and medium issues, read in the code:

| Rule | Where | Verdict |
|---|---|---|
| G101 ×3 | a header name, the login timing dummy password, the dev scanner key | False positive. Each has a justified `//nolint:gosec`. The dev key is refused in production by the production-secrets gate (#1317) |
| G115 ×4 | thehive id, password hasher digest length, score history quarter | False positive: bounded values, annotated |
| G404 ×2 | `pkg/crq/montecarlo.go` | Accepted: seeded RNG for reproducible simulations, not security use |
| G703 | `demoseed.locateFixture` | Accepted: path from operator environment, demo seeding only |
| G118 ×2 | `trigger_scan.go:167`, `sync_engine.go:79` | Accepted: background jobs deliberately detached from the request context |
| G304 ×10 | `pkg/storage/local.go`, key loading, CLI tools | False positive: storage keys are server-generated and `resolveKey` rejects escapes; the others read operator-supplied paths |
| G302, G301 | storage file 0640, CTI data dir 0755 | Low: RR-SAST-1 |
| G401, G501 | md5 for cache keys | False positive, annotated |

The 21 low issues (G104 unchecked errors, G706 log injection on structured fields)
were not triaged one by one; see RR-SAST-2.

## 3. SCA

| Tool | Command | Result |
|---|---|---|
| govulncheck v1.10.0 | `cd backend && govulncheck ./...` | Exit 3. Two reachable standard-library vulnerabilities with go1.26.9 (`go.mod`): GO-2026-6859 (`net/http`, fixed in 1.26.11) and GO-2026-6809 (`crypto/x509`, fixed in 1.26.10). One in imported packages and two in required modules, not reachable |
| npm audit | `cd frontend && npm audit --omit=dev` | 0 vulnerabilities in production dependencies |
| npm audit | `cd frontend && npm audit` | 5 in development dependencies only (1 high `nanoid`, 4 moderate in vitest and `@humanfs/node`) |

The Dependency gate (`.github/workflows/dependency-gate.yml`, #1318) runs both
on every pull request. It has been red on develop since 2026-11-24 because of the
two Go advisories. Both are tracked in #1207.

## 4. DAST

| | |
|---|---|
| Tool | OWASP ZAP 2.17.0 baseline (passive), `.github/workflows/dast.yml`, gate `.zap/rules.tsv` (every passive rule is FAIL) |
| Stack | The real backend binary on Postgres 16 and Redis 7 in CI, ephemeral RS256 keys, `OPENRISK_DEPLOYMENT=self_hosted`, OpenAPI spec imported so every documented path is scanned |
| Run | `gh workflow run dast.yml --ref security/1319-cross-tenant-suite`: run 45823419745 on `53c5b0fb`, conclusion success |

| Scan | URLs scanned | Documented paths | Result |
|---|---|---|---|
| Signed out | 216 | 150 | `FAIL-NEW: 0 WARN-NEW: 0 INFO: 0 IGNORE: 0 PASS: 67` |
| Signed in (Bearer, GET only) | 136 | 88 | `FAIL-NEW: 0 WARN-NEW: 0 INFO: 0 IGNORE: 0 PASS: 67` |
| Cache-Control on signed-in GETs | 47 routes | | 43 answered 2xx, 0 cacheable |

No finding. Limits: the scan is passive (no active attack rules), and it sees only
the paths documented in `docs/openapi.yaml` (150 of them). See RR-DAST-1.

## 5. Residual-risk register

Every finding not fixed above, and every exemption or allowance in the suite.
"Owner" is the issue that closes the row. "Decision" is accept until that issue
lands, or the stated reason. The owner signed this register on 2026-11-27 (D-130), on condition that RR-SCA-1 (#1207), RR-12 (#1520) and #1521 close before the launch.

| Id | Risk | Severity | Owner | Decision |
|---|---|---|---|---|
| RR-01 | Closed by #1530. Every route that had no seed or no successful control call is now probed: the compliance chain left this row with #1528, the vulnerability, CTI, attack-surface, vendor-link and `integrations` entries with #1529, and the last 14 (notifications, automation runs, bulk operations, report jobs, evidence links, incident actions, risk acceptance, onboarding) with #1530; `POST /automation/dry-runs/:id/cancel` moved to RR-24 | medium | #1530 | Closed |
| RR-02 | Closed. Seven routes used to answer 200 with an empty body, or touched nothing, for a foreign parent or user id instead of 404: five list routes, and `DELETE /rbac/users/:user_id` and `PATCH /rbac/users/:user_id/role` (added to this row by #1518). Each now answers 404, with one body for a foreign and an unknown id (proof below) | low | #1520 | Closed by #1520 |
| RR-03 | Closed by #1518. 17 `/rbac` routes were unprobed because registration wrote no `tenants` row and no `user_tenants` row, so a new root got 403 there. Registration now writes both in its transaction (the root as Admin, no restart). Of the 17: 15 are live probes (4 of them allowed, under RR-15; the 2 that were allowed under RR-02 now answer 404, #1520; `POST /rbac/users` is a plain probe: it now answers 404 for a user outside the caller's organisation), `POST /rbac/roles` is exempt as having no id to name, and `DELETE /rbac/tenants/:tenant_id` is exempt under RR-15 | medium | #1518 | Closed |
| RR-04 | Closed by #1519. `/audit-logs` answered 500 on Postgres (the `inet` address could not be scanned into `net.IP`) and `/rbac/users/stats` was shadowed by `/:user_id`. Both now answer 200 and are live probes (`probe_org.go`, `probe_rbac.go`). The two dashboard routes it also listed, `GET /dashboard/complete` and `GET /dashboard/top-risks`, were removed by #1169 | medium | #1519 | Closed by #1519 |
| RR-05 | Closed by #1531. 18 routes and the `ai` group needed an artefact the harness did not create. 14 are live probes in `TestCrossTenant_Artefacts` (its 15th route, `GET /organization/logo`, was never an RR-05 exemption); `PUT` and `DELETE /organization/logo`, `POST /ai/assistant/query` and `POST /ai/emerging-risks` name no id and are exempt as having nothing to name (the assistant query is also asked for B's canary, see section 1). No AI provider was missing: the template assistant answers | low | #1531 | Closed |
| RR-06 | Closed by #1531. The server-sent-event stream `/realtime/events` is read for 2 s per variant in `TestCrossTenant_SSE_Bounded`; `/mitigations/events` was removed by #527 | low | #1531 | Closed |
| RR-08 | Closed by #1531. The invitation resend's control runs once, after the 60 s cooldown | low | #1531 | Closed |
| RR-09 | Closed by #1519. The 2 dead incident-risk routes that parsed a UUID as an integer (`GET /risks/:id/incidents`, `POST /incidents/:id/risks/:riskId`) are removed and answer 404 | low | #1519 | Closed by #1519 |
| RR-10 | 3 bulk preview routes answer 200 with "missing" for a foreign id. The body is the same as for a random id, and nothing is read or written | low | #1520 | Accept |
| RR-11 | 3 routes refuse foreign body ids with 400 rather than 404 (`POST /compliance/control-mappings` added by #1528: "source control not found"). The answer is the same for a random id, and nothing is written | low | #1520 | Accept |
| RR-12 | Closed. Four writes (six with `PUT /governance/workflows/:id` and `PATCH /compliance/audits/:id`) used to store a foreign body-addressed reference as is (201). Each now answers 404 for a foreign or unknown id and stores nothing (proof below) | medium | #1520 | Closed by #1520 |
| RR-13 | Scoring config ids are chosen by the caller. A write, compute or classify naming another tenant's id acts on the caller's own copy or on the default. B's config was verified unchanged; the unit tests pin the rest | low | devsecops (GHSA-m6gp-q4m7-27c6) | Accept: by design after F6. Revisit if configs move to the database |
| RR-14 | Telemetry consent is one row for the whole deployment, and any tenant's admin can change it | medium | #1522 | Accept until #1522 |
| RR-15 | `/rbac/tenants/:tenant_id` routes ignore the path id and act on the caller's own tenant: 4 probed routes answer 200 for a foreign id exactly as for a random one, and `DELETE` would delete the caller's own tenant, so it is exempt. Nothing of another tenant is read or changed. The path parameter is decorative | low | #1526 | Accept until fixed |
| RR-16 | 4 routes address a per-tenant row by a name every tenant shares, not an id: an asset category's schema (read, replace, reset) and the dismissal of a catalogue CVE. A gets 2xx on its own row. B's row was verified unchanged and every canary in A's body was A's own. No random-id comparison applies: the twin addresses the same name | low | #1529 | Accept: by design |
| RR-17 | 2 routes stop at an external system once they have loaded the owner's object (`POST /integrations/:id/test`, `POST /vulnerabilities/:id/ticket`). B's control answers a typed 400, A gets 404 as for a random id. The success path is not run live | low | #1529 | Accept |
| RR-18 | 2 writes skip a foreign body id instead of refusing it: `POST /vulnerabilities/ingest` ignores a foreign `default_asset_id` (201, finding unassigned), and the draft-risk review answers 200 with the id under failed. Same answer for a random id, B's object unchanged; the unit test `TestIngest_ForeignDefaultAssetIsIgnored` pins that the finding is attached to nothing, which the live suite cannot see. It departs from the 404 rule of #1520 for body ids | low | #1529 | Accept; align with #1520 when either route is next changed |
| RR-19 | 1 route, `POST /vulnerabilities/integrations/:id/pull`, is not probed: its control records the pull outcome through an update with no tenant filter, which the tenant guard refuses. The lookup before it filters by tenant, so no other tenant's row is written | medium | #1561 | Accept until #1561 |
| RR-20 | 2 notification writes (`PATCH /notifications/:notificationId/read`, `DELETE /notifications/:notificationId`) answer 200 for any id, foreign or random, instead of 404, because the row count is not checked. A correctness defect, not an isolation one: the statement is keyed by id, user and tenant and nothing is changed (B's inbox verified unchanged) | low | | Fix (correctness) |
| RR-21 | Saving an automation rule is inert: `POST /automation/rules` answers 201 for a foreign and a random action target, and nothing of the other tenant is read or written by the save. The run-time resolution of action targets is a known defect, tracked privately | high | | Fix |
| RR-22 | `POST /reports/jobs` answers 201 with a `failed` job ("framework not found") for a foreign framework id, as for a random one. The test requires the job to be failed with no file, and B's framework to be unchanged | low | #1521 | Accept |
| RR-23 | `PUT /onboarding/steps/:step` takes a literal step and writes the caller's own onboarding state: no foreign id exists. A answers 200, and B's onboarding state reads the same before and after | low | #1521 | Accept |
| RR-24 | `POST /automation/dry-runs/:id/cancel` cannot answer 2xx for its owner: the id is minted inside the dry-run request and returned only with the finished trace, when cancel answers 409. The registry is keyed by tenant and id (code read, not probed) | low | #1521 | Accept |
| RR-SCA-1 | GO-2026-6859 and GO-2026-6809, reachable, in the Go standard library | high | #1207 (widened to both on 2026-11-26) | Fix: bump to go1.26.11 |
| RR-SCA-2 | 5 frontend development-only advisories (`nanoid`, vitest) | low | Dependabot | Accept: not shipped |
| RR-SAST-1 | Uploaded files are written 0640 and the CTI data directory 0755. Group and other read access on a shared host | low | #1521 | Accept: the image runs as one non-root user, `openrisk` (`Dockerfile:51`) |
| RR-SAST-2 | 21 low gosec issues not triaged one by one | low | #1521 | Accept |
| RR-DAST-1 | DAST is passive only, and it covers only the routes documented in `docs/openapi.yaml`. No active scan (injection, fuzzing) was run against a live stack | medium | #1121 (documentation); active scan not planned | Accept for v1.0: the cross-tenant suite and the input-validation audit (#1316) cover the active classes that matter most |
| RR-SCOPE-1 | Closed by #1521. The suite now also runs: with a cookie session (`or_access` and double-submit CSRF, the same answers as Bearer on every probe of `scopeProbes()`, `TestCrossTenant_CookieSession`); with a user who is a member of both tenants and holds a token scoped to A (`TestCrossTenant_TwoTenantPrincipal`); for a root in its MFA grace period and an enrolled one (`TestCrossTenant_MFABranches`); with A's own object carrying B's id in the body on 5 routes (`TestCrossTenant_OwnObjectForeignBodyID`). Since #1601 the cookie-session and two-tenant runs also evaluate the 14 operations probes of #1530 (`probe_ops.go`, seeded on demand as in `TestCrossTenant_Automation_Bulk_Notifications_Reports`) and the 15 artefact probes of #1531 (B's aged invitation seeded first and its cooldown waited out, as in `TestCrossTenant_Artefacts`): The checks that a status cannot show run there too: the failed report job of RR-22 (`probeChecks`, applied wherever the probe is evaluated), the all-or-nothing mixed bulk list, the bulk-operations sweep over A's whole register and the assistant query (`scopeScenarios`). `scopeProbes()` leaves out only the stream probe of #1531, which has its own runner (`TestCrossTenant_SSE_Bounded`, session cookie and Bearer). The two MFA runs keep `sessionProbes()`, which leaves out the operations, artefact and stream probes. A sixth body-id probe, `PATCH /risks/:id` `asset_ids`, is written: the route drops a foreign id without an error, so it passes on 200 only if the control links A's own asset and a query on `risk_assets` (gated through the tenant of the parent risk) finds no link to B's asset. A's own read cannot show such a link, because it filters assets by tenant. That probe is skipped while #1517 stays open, because the route answers 500 for every caller, A's own asset included | — | #1521 | Closed |

### RR-02 and RR-12: closure proof (#1520)

Rule for every row: a foreign id and an unknown id give the same status and the
same body (`{"error":"<resource> not found"}`, the id is not echoed), and the
caller's own object keeps its previous answer. Each parent lookup is the
tenant-scoped finder (`tenant_id = ?` from the token), never a query by id alone.
The live suite no longer allows any of these answers: no `allow(` and no exemption
carries RR-02 or RR-12 (`backend/internal/security/crosstenant/`), so a 200 or 201
for a foreign id fails the run.

RR-12, body-addressed writes (404, nothing written):

| Route | Check | Unit tests |
|---|---|---|
| `POST /compliance/audits` (`framework_id`) | `complianceaudit.CreateAuditUseCase`, `frameworks.GetFrameworkByID(id, tenant)`; absent `framework_id` stays accepted | `create_audit_test.go`: `TestCreateAudit_Success`, `_NotFound_ForeignAndUnknownAlike`, `_Unauthorized` |
| `PATCH /compliance/audits/:id` (`framework_id` in the body) | `complianceaudit.UpdateAuditUseCase`, same `frameworks.GetFrameworkByID(id, tenant)` as the create path, before any field is assigned; an absent `framework_id` or an empty `framework_id` (clears it) needs no lookup | `update_audit_test.go`: `TestUpdateAudit_Success`, `_NotFound`, `_Unauthorized` |
| `POST /governance/approvals` (`entity_id`) | `governance.SubmitApprovalRequestUseCase`, `checkEntity`, through `approvalEntityOwnership` (`cmd/server/approval_entities.go`); empty `entity_id` stays accepted | `approval_ownership_test.go`: `TestSubmitApproval_OwnEntities_Success`, `_NotFound_ForeignAndUnknownAlike`, `_Unauthorized_NoTenantOrNoLookup` |
| `POST /incidents` (`risk_ids`) | `service.IncidentService.checkRiskIDs`: one query `tenant_id = ? AND id IN ?`, before `db.Create`; a non-UUID entry is 400 | `service/incident_risk_ownership_test.go`: `TestCreateIncident_RiskIDs_Success`, `_NotFound_ForeignAndUnknownAlike`, `_Unauthorized`; route: `handler/incident_risk_ids_test.go` |
| `POST /governance/workflows` (`steps[].approver_user_ids`) | `governance.checkApprovers`: `MemberLookup.GetMember(tenant, user)`, no member row is 404, a deactivated member is 400 | `approval_ownership_test.go`: `TestCreateWorkflow_Approvers_Success`, `_NotFound_ForeignAndUnknownAlike`, `_Unauthorized` |
| `PUT /governance/workflows/:id` (same field; added so a clean workflow cannot be edited to name a foreign approver) | same `checkApprovers`, only when the call supplies `steps` | `TestUpdateWorkflow_Approvers_Success`, `TestUpdateWorkflow_NotFound_ForeignAndUnknownApproverAlike`, `TestUpdateWorkflow_Unauthorized` |

Live suite probes: `probe_body.go` (audits, approvals, incidents), `probe_org.go`
(`POST /governance/workflows`, new). There is no live `PUT` approver probe: the probe
language puts B's id in every slot, so the workflow lookup (also B's id) answers 404 before
the approver is read. The unit tests above pin the `PUT` check.

`entity_id` of an approval request, per entity type (`domain/approval_engine.go`):

| Entity type | Validated | Reason |
|---|---|---|
| `risk_acceptance` | yes, against the tenant's risks (`RiskRepository.GetByID`) | maps to `risks`; the risk lifecycle reads the approval |
| `compliance_control` | yes, against the tenant's controls (`GetControlByID`) | maps to `compliance_controls` |
| `security_exception`, `policy`, `access_request`, `vendor` | no, kept as an opaque label | no owning table or domain entity exists for these types, and no code reads `ApprovalRequest.EntityID` to join anything (it is only displayed and journaled), so a foreign value cannot be dereferenced |

If one of those four types later gets an owning table, it must be added to
`checkEntity` in the same change.

RR-02, parent-addressed reads (404 for a foreign or unknown parent):

| Route | Parent lookup | Unit tests |
|---|---|---|
| `GET /assets/:id/inventories` | `inventory.ListAssetInventoriesUseCase`, `AssetRepository.GetByID(id, tenant)`; an own asset with none answers 200 `[]` | `inventory/list_asset_inventories_test.go` |
| `GET /automation/rules/:id/executions` | `automation.ExecutionService.ListByRule`, rule repository `GetByID(id, tenant)`; the handler now maps a typed error to its status | `automation/executions_test.go` |
| `GET /compliance/frameworks/:frameworkId/progress` | `compliance.GetComplianceProgressUseCase`, `GetFrameworkByID(id, tenant)`; the id is no longer echoed | `compliance/progress_test.go`: `TestGetComplianceProgressUseCase_NotFound`, `_Unauthorized` |
| `GET /audit-logs/user/:user_id` | `service.AuditService.EnsureUserInTenant`: a membership row in the caller's organisation (any status) or an audit row already recorded for that user in the caller's tenant (a removed member keeps their history, 200). A non-UUID `user_id` keeps today's empty 200. The 403 for a non-admin is evaluated first | `service/audit_user_in_tenant_test.go`; route: `handler/audit_log_user_ownership_test.go` |
| `GET /risks/:id/control-mappings` | `risk.ControlMappingUseCase.ListForRisk`, `RiskRepository.GetByID(id, tenant)` | `risk/control_mapping_list_test.go` |

Live suite probes: `probe_assets.go`, `probe_governance.go`, `probe_org.go`, `probe_risks.go`.

Not covered, noted for follow-up (decision D-131):
- Risk ids already stored by earlier versions on an incident may be foreign. They are not
  rewritten here. `application/incident/postmortem.go` reads the first stored risk id
  (`firstRiskID`) toward a mitigation, which is a possible read of a stored foreign id
  and is mitigated, not closed, by the write check above.
- `asset_ids` and `impacted_assets` on `POST /incidents` are not checked (they were never
  part of RR-12).

## Appendix: how to reproduce

```
make test-cross-tenant
cd backend && go test ./internal/security/...                        # ratchet + harness checks
cd backend && gosec -no-fail -fmt json ./...                         # SAST
cd backend && govulncheck ./...                                      # SCA, Go
cd frontend && npm audit --omit=dev                                  # SCA, npm
gh workflow run dast.yml --ref <branch>                              # DAST, see .github/workflows/dast.yml
```
