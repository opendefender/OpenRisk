<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/opendefender-risk-stacked-dark.svg" />
    <img src="docs/brand/opendefender-risk-stacked-light.svg" alt="OpenDefender Risk logo" width="300" />
  </picture>

  # OpenDefender Risk

  **The open-source risk register where every score shows its arithmetic.**

  Risk management and compliance for banks, microfinance institutions and SMEs, self-hosted or hosted.

  [Website](https://opendefender.app/?utm_source=github&utm_medium=readme) ·
  [Self-host it](#quick-start-self-hosting) ·
  [Hosted beta, opening 18 January 2027](https://risk.opendefender.app/?utm_source=github&utm_medium=readme) ·
  [Discussions](https://github.com/opendefender/Risk/discussions)

  Part of the [OpenDefender](https://github.com/opendefender) ecosystem. Formerly named OpenRisk.

  [![License: AGPL v3 + Commercial](https://img.shields.io/badge/license-AGPL%20v3%20%2B%20Commercial-blue.svg)](LICENSING.md)
  [![Latest release](https://img.shields.io/github/v/release/opendefender/Risk?include_prereleases)](https://github.com/opendefender/Risk/releases)
  [![CI](https://github.com/opendefender/Risk/workflows/CI%20Pipeline/badge.svg)](https://github.com/opendefender/Risk/actions/workflows/ci.yml)
  [![GitHub stars](https://img.shields.io/github/stars/opendefender/Risk?style=flat)](https://github.com/opendefender/Risk/stargazers)

  **English** · [Français](README.fr.md)
</div>

---

## Why OpenDefender Risk

Most risk tools hand you a number and ask you to trust it. OpenDefender Risk hands you the working.

- **A score you can check.** `0.85 × 9.5 × 3.0 = 24.2 → Critical`: probability × impact × asset criticality, the same formula for every risk ([Risk management](#1-risk-management)).
- **Risk in money.** A FAIR-style annual loss expectancy per risk, computed in XAF and shown in eight currencies (Beta).
- **Regional frameworks next to the global ones.** COBAC, BCEAO and ANTIC Cameroon ship with ISO 27001, NIST CSF, SOC 2, DORA and NIS2, reformulated and pending professional review ([Compliance content](#compliance-content)).
- **Yours to run.** AGPL-3.0 core, one installer script, no cap on users, risks or assets when self-hosted (Beta).
- **Claims with evidence.** Every capability on this page carries a maturity level and the test or claim that backs it. The known gaps are listed too.

> If OpenDefender Risk is useful to you or your team, a star helps other risk teams find it.

---

## What this page is

This README is written for someone deciding whether OpenDefender Risk does what they need:
a risk team, a CISO, a consultant shortlisting GRC tools, or an auditor checking that
public statements have evidence. Every capability below carries a maturity level and
the evidence behind it: a row of the
[Marketing Claim Matrix](docs/MARKETING_CLAIM_MATRIX.md), or a file path and a test
that exist on `develop`. A capability with neither is not on this page.

OpenDefender Risk keeps a risk register scored by a fixed formula, links risks to assets,
vendors, controls and evidence, imports regulatory control catalogues, and runs as a
multi-tenant web application (Go API, React frontend, PostgreSQL, Redis).

---

## Maturity levels

| Level | What it means | Evidence rule |
|---|---|---|
| **GA** | Generally available. A user can rely on it as described. | A `VERIFIED` row in the claim matrix, set by `product-verifier`. |
| **Beta** | Available to users, with a limitation that is named. | A `PARTIAL` row in the claim matrix; the limitation is written next to it below. |
| **Preview** | Code a user can reach in the product, not yet verified end to end. | A file path and a test on `develop`; no `VERIFIED` row and no `PARTIAL` claim stated. |
| **In Development** | Not reachable by a user yet; the work is open. | An open GitHub issue, no user-reachable surface. |
| **Planned** | Intended, not available. Written in the future tense. | An open GitHub issue or a `ROADMAP.md` entry. |

A claim whose matrix status is `MOCKED` or `ABSENT` never appears here as something that
exists (matrix blocking rule). The levels are re-checked against the matrix at each
release.

---

## Capabilities

Paths are relative to the repository root. A test file listed after › sits in the folder
named just before it. A UI route is the path after the application's address.

### 1. Risk management

| Capability | Level | Evidence | Known limitation |
|---|---|---|---|
| Risk register: create, edit, import, lifecycle, timeline | Preview | `backend/internal/application/risk/` › `create_risk_test.go`, `import_risks_test.go` · UI `frontend/src/features/risks/` | — |
| Risk score = Probability × Impact × Asset criticality, with critical / high / medium / low thresholds | Preview | `backend/pkg/scoring/engine.go` · `backend/pkg/scoring/scorer_test.go` (`TestCalculate_Nominal_Cases`, `TestToCriticality_Thresholds`) · [docs/SCORE_ENGINE_FORMULA.md](docs/SCORE_ENGINE_FORMULA.md) | — |
| SmartScore (0–100, eight weighted factors), shown next to the risk score, never replacing it | Preview | `backend/pkg/scoring/smart.go` · `backend/pkg/scoring/smart_test.go` | Plan-gated on hosted plans (`smart_score`, `backend/pkg/entitlements/entitlements.go`). |
| Mitigation plans with sub-actions | Preview | `backend/internal/application/mitigation/` › `create_plan_usecase_test.go`, `complete_subaction_usecase_test.go` | — |
| FAIR-style financial quantification (SLE, ARO, ALE, residual ALE, ROSI), computed in XAF and shown in eight currencies; deterministic ALE per risk on every hosted plan, portfolio dashboard and Monte-Carlo from Pro | Beta | Claim matrix **C-004** · `backend/pkg/crq/` | Engine and handler tests pass (2026-12-10), but no live run on a reproducible stack is recorded; the projection chart clips its Y-axis labels ([#655](https://github.com/opendefender/OpenRisk/issues/655)). |
| First value: a new organisation reaches a Posture Reveal computed from its own risks and controls in under 8 minutes | Beta | Claim matrix **C-002** · `tests/e2e/activation.spec.ts` | The nine activation tests have not yet passed in one run on a CI runner (authentication rate limit); `product-verifier` must reproduce. |
| Onboarding checklist that reflects work done before it existed | Beta | Claim matrix **C-003** · `backend/internal/infrastructure/repository/gorm_activation_backfill_test.go` | The `profile` step cannot be derived from any record. |

### 2. GRC (governance)

| Capability | Level | Evidence | Known limitation |
|---|---|---|---|
| Approval workflows and delegations | Preview | `backend/internal/application/governance/` › `governance_test.go`, `approval_ownership_test.go` · UI route `governance` | — |
| Organisations, members, invitations and seat limits | Preview | `backend/internal/application/membership/` › `invitations_test.go`, `seat_quota_test.go` | — |
| Role-based access control and personal access tokens | Preview | `backend/internal/middleware/pat_roles_test.go` (`TestPATRoles_ScopedAdminTokenFailsRoleGuards`) · UI routes `settings/members`, `settings` (API tokens tab) | — |
| Automation rules and SLA tracking | Preview | `backend/internal/application/automation/` › `engine_test.go`, `sla_test.go` | — |
| Self-hosted install with no cap on users, risks, assets, frameworks, rules, scans or approval workflows | Beta | Claim matrix **C-008** · `backend/pkg/entitlements/selfhosted_test.go` | No live boot of the self-host compose recorded for this claim; no screen creates an SSO account yet ([#1165](https://github.com/opendefender/OpenRisk/issues/1165)). |

### 3. Compliance

| Capability | Level | Evidence | Known limitation |
|---|---|---|---|
| Import a custom framework from JSON (schema_version 1, up to 2 MiB and 2000 controls, all or nothing) | **GA** | Claim matrix **C-011** | JSON only: no CSV, no OSCAL. Imported content is the tenant's own, unreviewed text. |
| Export a framework as JSON from its page | **GA** | Claim matrix **C-012** | JSON only. |
| African regulatory catalogues: COBAC R-2016/04, BCEAO 15/2002/CM/UEMOA, ANTIC Cameroon Loi 2010/012 | Beta | Claim matrix **C-005** | Reformulated, pending professional validation; review status `unreviewed` ([#1469](https://github.com/opendefender/OpenRisk/issues/1469)). |
| Fourteen other importable catalogues (see [Compliance content](#compliance-content)) | Preview | `backend/pkg/compliance/catalog_*.go` · `backend/pkg/compliance/catalog_test.go` (`TestExpectedControlCounts`) | Same caveat: reformulated, pending professional validation, all `unreviewed`. |
| Gap analysis and compliance report | Preview | `backend/internal/application/compliance/` › `gap_analysis_test.go`, `generate_compliance_report_test.go` | — |
| Control status computed from evidence and tests | Preview | `backend/internal/application/controlstatus/` › `compute_test.go` · [docs/adr/0012-control-status-engine.md](docs/adr/0012-control-status-engine.md) | — |
| Control exceptions | Preview | `backend/internal/application/controlexception/control_exception_test.go` | — |

### 4. Cyber risk

| Capability | Level | Evidence | Known limitation |
|---|---|---|---|
| Asset inventory, dependencies and topology | Preview | `backend/internal/application/asset/` › `create_asset_test.go`, `topology_test.go` · UI `frontend/src/features/assets/` | — |
| Asset discovery: 10 collectors (AWS, Azure, Google Cloud, Kubernetes, Docker, VMware vCenter, Active Directory, Microsoft 365, GitHub, GitLab) and an on-premise agent (nmap) | Beta | Claim matrix **C-006** · `backend/internal/scanner/collectors/` | The AWS, Azure and Google Cloud collectors have no test; no scan against a real account is recorded. |
| Vulnerability register and prioritisation | Preview | `backend/internal/application/vulnerability/vulnerability_test.go` · `backend/pkg/vulnprio/vulnprio_test.go` | — |
| Incident register, timeline and post-mortem | Preview | `backend/internal/handler/incident_handler_test.go` (`TestIncidentE2EFlow`, `TestIncident_CrossTenant`) · `backend/internal/application/incident/postmortem_test.go` | The War Room screen shows a real incident's timeline; its roster, tasks and chat are not backed by a service ([#207](https://github.com/opendefender/OpenRisk/issues/207)). |

### 5. Third-party risk

| Capability | Level | Evidence | Known limitation |
|---|---|---|---|
| Vendor register, questionnaires sent by public link (no vendor account), vendor score 0–100 that never changes a risk's score, J-7/J-3/J-1 reminders, vendor → asset → risk chain | Beta | Claim matrix **C-009** · `backend/internal/application/tprm/` | Business and Enterprise hosted plans, and every self-hosted install. Reminders not replayed live; self-hosted access proven by tests, not by a live boot. |

### 6. Audit

| Capability | Level | Evidence | Known limitation |
|---|---|---|---|
| Audit trail of create / update / delete on auditable records, hash-chained, tampering detected | Preview | `backend/internal/infrastructure/audittrail/plugin_test.go` · `backend/internal/handler/audit_trail_e2e_test.go` (`TestAuditTrail_TamperingIsDetectedThroughTheRepository`) · UI route `governance/audit-trail` | — |
| Compliance audits with generated remediation plans | Preview | `backend/internal/application/complianceaudit/` › `create_audit_test.go`, `generate_remediations_test.go` · UI route `compliance/audits` | — |

### 7. Evidence

| Capability | Level | Evidence | Known limitation |
|---|---|---|---|
| Evidence hashed (SHA-256) on upload and re-verified on every download; an altered file is never served | Beta | Claim matrix **C-010** | Evidence library: assurance badge per row, and a toast when a download is refused for integrity. Evidence drawer: provenance section with fingerprint and signature state, and an integrity alert when a download is refused. The integrity result of a served download shows only where the response header reaches the browser ([#1451](https://github.com/opendefender/OpenRisk/issues/1451)); a coordinated change of a file and its stored hash is not detected. |
| Evidence library, missing-evidence view, expiry tracking | Preview | `backend/internal/application/evidence/` › `usecases_test.go`, `missing_test.go` · `backend/internal/infrastructure/workers/evidence_expiry_worker_test.go` · UI route `compliance/evidence` | — |
| Append-only chain of custody for evidence, chained into the audit trail | In Development | [#1450](https://github.com/opendefender/OpenRisk/issues/1450) | — |
| Tamper-evident evidence vault | Planned | [#380](https://github.com/opendefender/OpenRisk/issues/380): will store evidence so that any later change is detectable | — |

### 8. Threat intelligence

| Capability | Level | Evidence | Known limitation |
|---|---|---|---|
| Threat list per tenant, with dismissal | Preview | `backend/internal/application/threatintel/threatintel_test.go` · UI route `threat-intel` | Plan-gated on hosted plans (`cti`). |
| CVE matching against assets (NVD CPE) and enrichment of vulnerabilities | Preview | `backend/pkg/cti/nvd_cpe_test.go` · `backend/internal/application/vulnerability/cti_enrich_test.go` | — |

### 9. AI

| Capability | Level | Evidence | Known limitation |
|---|---|---|---|
| AI advisor: treatment-plan suggestions, emerging-risk detection, audit summary, evidence analysis | Preview | `backend/internal/application/ai/ai_test.go` · UI route `ai/emerging-risks` | Enterprise Edition code (`LicenseRef-OpenRisk-Commercial`); plan-gated on hosted plans (`ai_advisor`). |
| Without an API key, a deterministic template advisor answers instead of a model | Preview | `backend/pkg/ai/factory.go` · `backend/pkg/ai/template_advisor_test.go` (`TestNewAdvisor_FallsBackToTemplateWithoutKey`) | Unit-tested only. The end-to-end proof, and the published list of what changes without a key, are open in [#559](https://github.com/opendefender/OpenRisk/issues/559). |

---

## Architecture

Each component is described from code that exists; the directory is where to check it.

| Component | What exists | Where |
|---|---|---|
| Frontend | React 19, TypeScript, Zustand, Tailwind, React Router; one folder per feature | `frontend/src/features/`, `frontend/src/App.tsx` (routes) |
| API | Go and Fiber v2 REST API under `/api/v1`; handlers and middleware (authentication, RBAC, plan gates, rate limits, security headers) | `backend/internal/handler/`, `backend/internal/middleware/`, `backend/cmd/server/main.go` (composition root) |
| Domain and use cases | Entities without framework imports; one use case per file | `backend/internal/domain/`, `backend/internal/application/` |
| Shared engines | Risk score, SmartScore, FAIR quantification, compliance catalogues, vendor score, plan entitlements | `backend/pkg/scoring/`, `backend/pkg/crq/`, `backend/pkg/compliance/`, `backend/pkg/vendorscore/`, `backend/pkg/entitlements/` |
| PostgreSQL 16 | One database through GORM repositories; versioned SQL migrations. Tenant-scoped queries filter on `tenant_id`; a route registry and a cross-tenant probe suite check it | `migrations/`, `backend/internal/infrastructure/repository/`, `backend/internal/security/isolation/coverage_test.go`, `backend/internal/security/crosstenant/suite_test.go` |
| Redis | Cache, rate-limit counters, pub/sub channels | `backend/internal/infrastructure/redis/`, `backend/internal/middleware/ratelimit.go`, `backend/pkg/events/events.go` (channel names) |
| Eventing | Redis pub/sub between the API and the workers; a transactional outbox in PostgreSQL relayed to browsers over Server-Sent Events. No external message broker | `backend/pkg/events/`, `backend/internal/application/realtime/outbox_relay_test.go`, [docs/adr/0010-realtime-transactional-outbox.md](docs/adr/0010-realtime-transactional-outbox.md) |
| Workers | Background workers started inside the server process: score recalculation, scans, reminders, expiries, reports, outbox relay, retention | `backend/internal/infrastructure/workers/` |
| Integrations | Asset collectors, ticketing, OSV and NVD lookups, email; outbound requests go through an SSRF guard | `backend/internal/scanner/collectors/`, `backend/pkg/ticketing/`, `backend/internal/infrastructure/osv/`, `backend/pkg/netguard/` |
| AI | One `Advisor` interface: an Anthropic-backed advisor when `ANTHROPIC_API_KEY` is set, a deterministic template advisor otherwise | `backend/pkg/ai/`, `backend/internal/application/ai/` |

PostgreSQL row-level security is proposed, not implemented
([docs/adr/0011-postgres-row-level-security.md](docs/adr/0011-postgres-row-level-security.md)).
Architecture decisions: [docs/adr/](docs/adr/).

---

## Performance

**None published.** Benchmark code exists (`tests/performance_benchmark_test.go`,
[docs/LOAD_TESTING_PROCEDURE.md](docs/LOAD_TESTING_PROCEDURE.md)), but no result has
been published with its command, hardware and date. Until one is, this README states
no latency, throughput or scale figure.

The only activation number OpenDefender Risk publishes is the 8-minute time to first value
(claim matrix C-002, Beta).

---

## Security

Each control listed has code and a test.

| Control | Code | Test |
|---|---|---|
| Passwords hashed with Argon2id, random salt per hash | `backend/internal/auth/password_hasher.go` | `backend/internal/auth/password_hasher_test.go` (`TestArgon2id_HashAndVerifyRoundTrip`, `TestArgon2id_SaltIsRandomPerHash`) |
| Password policy: length, character classes, weak passwords rejected | `backend/pkg/pwpolicy/` | `backend/pkg/pwpolicy/pwpolicy_test.go` |
| Signed access tokens with expiry; other token types refused where an access token is expected | `backend/pkg/auth/` | `backend/pkg/auth/jwt_test.go` (`TestValidateAccessToken_Expired`, `TestValidateAccessToken_RejectsTypedTokens`) |
| Multi-factor authentication (TOTP, backup codes) | `backend/pkg/otp/`, `backend/internal/handler/auth/` | `backend/internal/handler/auth/mfa_challenge_e2e_test.go`, `backend/internal/handler/auth/mfa_regenerate_backup_codes_e2e_test.go` |
| Rate limits, stricter on credential endpoints | `backend/internal/middleware/ratelimit.go`, `backend/internal/middleware/auth_limits.go` | `backend/internal/middleware/ratelimit_test.go`, `backend/internal/middleware/auth_limits_test.go` |
| Security headers (CSP; HSTS over TLS) | `backend/internal/middleware/` | `backend/internal/middleware/securityheaders_test.go` (`TestSecurityHeaders_EmitsCSP`, `TestSecurityHeaders_EmitsHSTSOverTLS`) |
| Tenant isolation: every parameterised route carries a recorded isolation decision; cross-tenant probes | `backend/internal/security/isolation/registry.go` | `backend/internal/security/isolation/coverage_test.go` (`TestEveryParameterisedRouteHasAnIsolationDecision`), `backend/internal/security/crosstenant/suite_test.go` |
| Outbound requests to private and internal addresses blocked (SSRF guard) | `backend/pkg/netguard/` | `backend/pkg/netguard/netguard_test.go` |
| Hash-chained audit trail, tampering detected | `backend/internal/infrastructure/audittrail/` | `backend/internal/handler/audit_trail_e2e_test.go` |
| Production refuses to boot without its secrets | `backend/cmd/server/` | `backend/cmd/server/production_secrets_test.go` |

**Known gaps**

- Release artifacts and container images are not signed ([#795](https://github.com/opendefender/OpenRisk/issues/795)).
- No release has shipped an SBOM yet. The pipeline exists; the claim stays off this
  page until a real release carries one (claim matrix C-007).
- SAML2 is turned off until signed assertions are verified; its endpoints redirect to
  the login screen ([#1045](https://github.com/opendefender/OpenRisk/issues/1045)).
  OAuth2 providers can be configured, but no screen creates an SSO account yet
  ([#1165](https://github.com/opendefender/OpenRisk/issues/1165)).
- Evidence is not stored in a tamper-evident vault ([#380](https://github.com/opendefender/OpenRisk/issues/380)).
- PostgreSQL row-level security is not in place; isolation is enforced by the
  application (ADR 0011, proposed).

OpenDefender Risk ships no default password. To report a vulnerability, see [SECURITY.md](SECURITY.md).

---

## Compliance content

Catalogues shipped with the product and importable by a tenant. The control counts are
what `Get(key)` in `backend/pkg/compliance/` returns, locked by
`TestExpectedControlCounts` in `backend/pkg/compliance/catalog_test.go`.

> **Reformulated, pending professional validation.** Control descriptions are
> synthesised rewordings, not the regulatory text. Every catalogue below has review
> status `unreviewed` (`Catalog.Review` in `backend/pkg/compliance/catalog.go`, served by
> `GET /api/v1/compliance/catalogs`). Have them reviewed by a qualified professional
> before relying on them in a real audit. The review record is tracked in
> [#1469](https://github.com/opendefender/OpenRisk/issues/1469).

| Catalogue | Edition | Controls | Scope | Key |
|---|---|---|---|---|
| COBAC (CEMAC) — internal control | R-2016/04 | 45 | Internal-control obligations | `cobac` |
| BCEAO / UEMOA — payment systems | Règlement 15/2002/CM/UEMOA | 35 | The regulation and its instructions | `bceao` |
| ANTIC (Cameroon) — cybersecurity | Loi 2010/012 | 25 | Obligations of operators and certification authorities | `antic-cm` |
| ISO/IEC 27001 | 2022 | 93 | Annex A controls | `iso27001-2022` |
| ISO/IEC 27005 | 2022 | 19 | Process activities, clauses 5–10 | `iso27005-2022` |
| ISO 22301 | 2019 | 32 | Clauses 4–10, with sub-clauses of 8.2 and 8.4 | `iso22301-2019` |
| ISO 31000 | 2018 | 22 | Principles, framework components, process activities | `iso31000-2018` |
| NIST Cybersecurity Framework | 2.0 | 22 | Categories (6 functions) | `nist-csf-2.0` |
| NIST SP 800-53 | Rev. 5 | 287 | SP 800-53B MODERATE baseline only (controls and enhancements), not the full catalogue | `nist-800-53-r5` |
| CIS Critical Security Controls | 8 | 18 | Family level: the 18 controls, not the safeguards | `cis-v8` |
| SOC 2 (Trust Services Criteria) | 2017 (rev. 2022) | 51 | Common Criteria and the A, C, PI, P criteria | `soc2-tsc` |
| PCI DSS | 4.0 | 12 | Family level: the 12 core requirements, not the sub-requirements | `pci-dss-4.0` |
| HIPAA Security Rule | 45 CFR Part 164 Subpart C | 22 | Administrative, physical, technical, organisational and documentation standards | `hipaa-security` |
| GDPR (EU 2016/679) | 2016 | 22 | Key operational articles only | `gdpr-2016-679` |
| NIS2 (EU 2022/2555) | 2022 | 77 | Art. 20, 21, 23 and the annex of Implementing Regulation (EU) 2024/2690 | `nis2-2022-2555` |
| DORA (EU 2022/2554) | 2022 | 105 | Entity-facing paragraphs of art. 5–30, and art. 45 | `dora-2022-2554` |
| SOX (Sarbanes-Oxley) | 2002 | 10 | Six statutory sections and four ITGC domains | `sox-2002` |

Shipping a catalogue is not a certification, and OpenDefender Risk holds none.

---

## Quick start (self-hosting)

Prerequisites: Docker with Docker Compose, and Git. Sizing guidance is in
[docs/SELF_HOSTING.md](docs/SELF_HOSTING.md).

```bash
git clone https://github.com/opendefender/Risk.git
cd Risk
./install.sh
```

The installer generates the RS256 keypair and every secret, starts PostgreSQL, Redis,
the API and the frontend, waits for health, and prints the credentials of the
administrator it created. No file is edited by hand, and re-running it keeps your
configuration, keys and account. The workflow
[`selfhost-install.yml`](.github/workflows/selfhost-install.yml) runs it on a fresh
Ubuntu 24.04 runner, signs in with the printed credentials, re-runs the installer and
checks a backup and restore.

A self-hosted install resolves every organisation to the self-hosted plan
(`OPENRISK_DEPLOYMENT=self_hosted`): no caps, with FAIR quantification and vendor risk
included (claim matrix C-008, C-009). Upgrades, backups and entitlements:
[docs/SELF_HOSTING.md](docs/SELF_HOSTING.md). Kubernetes:
[docs/KUBERNETES_DEPLOYMENT.md](docs/KUBERNETES_DEPLOYMENT.md) and the chart in
`helm/openrisk/`. Working on OpenDefender Risk itself:
[docs/LOCAL_DEVELOPMENT.md](docs/LOCAL_DEVELOPMENT.md).

---

## Known limitations

- No capability is GA except framework import and export (C-011, C-012). Everything
  else stays Beta or Preview until `product-verifier` verifies it.
- No compliance catalogue has been reviewed by a qualified professional ([#1469](https://github.com/opendefender/OpenRisk/issues/1469)).
- No performance benchmark is published.
- Release artifacts are unsigned and no release has shipped an SBOM ([#795](https://github.com/opendefender/OpenRisk/issues/795), C-007).
- SAML2 is off and no screen creates an SSO account ([#1045](https://github.com/opendefender/OpenRisk/issues/1045), [#1165](https://github.com/opendefender/OpenRisk/issues/1165)).
- Evidence signatures are stored but never verified, so no signature is shown as verified (the drawer would display one only if the server reported it, which it never does today); the chain of custody is in development ([#1450](https://github.com/opendefender/OpenRisk/issues/1450)).
- The AI fallback without an API key is unit-tested, not proven end to end ([#559](https://github.com/opendefender/OpenRisk/issues/559)).

---

## Roadmap

Nothing in this section is available today. Module status lives in
[ROADMAP.md](ROADMAP.md); the work lives in GitHub milestones:

- [v1.0 — Launch](https://github.com/opendefender/OpenRisk/milestone/21): will include the evidence chain of custody ([#1450](https://github.com/opendefender/OpenRisk/issues/1450)) and the catalogue review record ([#1469](https://github.com/opendefender/OpenRisk/issues/1469)).
- [trust-v1](https://github.com/opendefender/OpenRisk/milestone/11): will sign release artifacts and images ([#795](https://github.com/opendefender/OpenRisk/issues/795)).
- [Release 1.4 — Evidence Fabric](https://github.com/opendefender/OpenRisk/milestone/15): will add the tamper-evident evidence vault ([#380](https://github.com/opendefender/OpenRisk/issues/380)) and the chain of custody screen ([#1450](https://github.com/opendefender/OpenRisk/issues/1450)).
- [Release 1.5 — Governed AI](https://github.com/opendefender/OpenRisk/milestone/16)
- [Release 1.6 — IT-native & Ecosystem](https://github.com/opendefender/OpenRisk/milestone/17)

A comparison with other GRC vendors will be published with
[#406](https://github.com/opendefender/OpenRisk/issues/406); this README carries none.

---

## Documentation

| Document | Purpose |
|---|---|
| [docs/SELF_HOSTING.md](docs/SELF_HOSTING.md) | Install, upgrade and back up a self-hosted instance |
| [docs/LOCAL_DEVELOPMENT.md](docs/LOCAL_DEVELOPMENT.md) | Development environment |
| [docs/KUBERNETES_DEPLOYMENT.md](docs/KUBERNETES_DEPLOYMENT.md) | Kubernetes deployment |
| [docs/API_REFERENCE.md](docs/API_REFERENCE.md) | API reference |
| [docs/PRICING.md](docs/PRICING.md) | Hosted plans and what a self-hosted install gets |
| [docs/MARKETING_CLAIM_MATRIX.md](docs/MARKETING_CLAIM_MATRIX.md) | Every public claim with its proof |
| [docs/adr/](docs/adr/) | Architecture decision records |

---

## License

OpenDefender Risk is **open-core**:

- **Community Edition** (the core GRC platform) — **GNU AGPL v3.0** ([`LICENSE`](LICENSE)).
  Free to self-host, study, modify and redistribute. The AGPL's network clause
  means anyone running a **modified** core as a hosted service must publish their
  changes under the AGPL.
- **Enterprise Edition** (advanced SSO, AI copilot, premium connectors & SOAR,
  multi-organisation management) — **OpenRisk Commercial License**
  ([`LICENSE.commercial`](LICENSE.commercial)), used under a paid subscription.
- **The design system** (`frontend/design-system/` and `frontend/src/shared/ds/`)
  — **Apache License 2.0** ([`frontend/design-system/LICENSE`](frontend/design-system/LICENSE)).
  Deliberately permissive: the tokens and primitives are meant to be copied and
  extended, including by commercial code. Attribution lives in
  [`NOTICE`](frontend/design-system/NOTICE). Apache-2.0 grants no trademark
  rights — the OpenRisk and OpenDefender names and logos are not licensed by it.

Every source file declares its edition via its `SPDX-License-Identifier` header
(`AGPL-3.0-only`, `LicenseRef-OpenRisk-Commercial` or `Apache-2.0`). The
authoritative boundary between the three is [`LICENSING.md`](LICENSING.md).

For commercial licensing: **licensing@opendefender.io**

---

## Contributing and support

- Contributing: [CONTRIBUTING.md](CONTRIBUTING.md)
- Bugs and requests: [GitHub issues](https://github.com/opendefender/OpenRisk/issues)
- Discussions: [GitHub discussions](https://github.com/opendefender/OpenRisk/discussions)
- Security reports: [SECURITY.md](SECURITY.md)

Checking this page: `node scripts/ci/check-readme-paths.mjs` fails on any path or test
name cited here that does not exist.
