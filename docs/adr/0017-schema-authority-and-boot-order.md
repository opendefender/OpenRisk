# 0017 — golang-migrate is the only schema writer, and the boot migrates before it serves

Status: **accepted**
Proposed and accepted: 2026-12-18 by the tech lead under D-089, recorded as D-155 (#1668)
Related: #1669 (schema-diff harness), #1670 (backfill migrations), #1671 (boot change),
#1001 (compose runs the SQL layer), D-108 (control chain at boot), ADR 0011 (RLS)
Implements nothing. No code, migration or CI file changes with this ADR.

## Context

Read on 2026-12-18 at commit `ea7a2efd` (then the tip of `origin/develop`). Every boot of `backend/cmd/server/main.go`
writes DDL twice, in this order:

1. `database.PrepareForAutoMigrate` (`internal/infrastructure/database/prepare.go`): twelve
   repairs, each a Go mirror of a SQL file (0048, 0057, 0058, 0062, 0063, 0067, 0076, 0082,
   0083, 0085, 0088, 0092). Several of them issue `ALTER TABLE` and `CREATE UNIQUE INDEX`.
2. `database.DB.AutoMigrate(schemaModels()...)`: 102 models from `cmd/server/schema.go`.
3. `database.EnsureEvidenceCustodyAppendOnly`: the 0093 trigger, again in Go.
4. `controlchain.ReconcileAtBoot`: rows only, no DDL (D-108).
5. `migrations.RunMigrations()`: golang-migrate over `migrations/` (0048 to 0093).
6. The audit-trail plugin, then the tenant guard with `tenantguard.WithModels(schemaModels()...)`.

The comments in `main.go`, `prepare.go`, `append_only.go` and `schema.go` still
say step 5 is skipped without `DATABASE_URL`. That stopped being true with #1001:
`migrations.databaseURL()` builds a DSN from `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD` and
`DB_NAME` whenever `MIGRATIONS_DIR` is set, and both Dockerfiles set it to `/app/migrations`. So
the compose, self-host and Helm installs all run both layers today. Only a bare `go run` with
neither variable skips the SQL layer.

Two writers means nobody can say what an upgrade does to a database:

- The live chain starts at 0048 with `ALTER TABLE audit_events`. No live file creates
  `audit_events`, nor 76 other tables. The SQL history cannot rebuild a database on its own,
  and `schema_migrations` reports version 93 for a schema that is mostly unversioned.
- AutoMigrate cannot express what the SQL layer carries (triggers, CHECK constraints, partial
  unique indexes, data backfills), never drops anything, has no version and no down. Every
  data repair it would trip over has to be mirrored into `prepare.go` and kept in step by hand.
- ADR 0011 (RLS, proposed) requires migrations to run as the table owner while the application
  connects as a non-owner role. An AutoMigrate call at application boot cannot live under that
  rule, and RLS policies are SQL only.
- `schema.go` itself cites archived files as if they ran: `ControlCrosswalk` "migration 0053"
  and `Report` "migration 0054" point at `_archive/backend-0026-0047-neverread/`; the live 0053
  and 0054 are other changes. `_archive/` is never read (golang-migrate's file source is not
  recursive).
- The opposite position is still on record without a decision number: `docs/MIGRATIONS.md`,
  `migrations/_archive/README.md`, `docs/W0-02_RELEASE_LINE_INTEGRITY.md` and the
  `RunMigrations` doc comment in `backend/internal/migrations/migrator.go` all say AutoMigrate
  is the schema authority. This ADR supersedes that position.

## Decision

### The single DDL writer

**golang-migrate, over the repository-root `migrations/` directory, is the only thing that
writes DDL to a production database.** A table, column, index, constraint, trigger, function
or policy exists because a versioned `NNNN_*.up.sql` file created it, with its `.down.sql`.

- No production boot path calls `AutoMigrate`, `Migrator().Create*/Add*/Alter*/Drop*`, or
  `Exec` of DDL. The one Go step inside the runner, the 0056 backup-code purge in
  `internal/migrations/universal_backup_codes.go` (with its `mfa_backup_code_purges` ledger),
  is part of the SQL layer and stays.
- A new model arrives with its migration in the same PR. The #1669 harness fails a model with
  no SQL behind it; there is no "additive, so AutoMigrate owns it" exception any more (the
  `SavedView` and TPRM comments in `schema.go` go).
- A drop or rename ships in two releases, expand then contract (CLAUDE.md), as 0084 already
  did for `control_evidences`. With one writer, every schema change goes through a file, and so
  through this rule.
- `schemaModels()` stays, renamed in meaning only: it is the list of models the SQL layer must
  build. The tenant guard keeps reading it through `WithModels` to know which tables are
  tenant-scoped, `TestSchemaModels_CoverEveryTableModelInUse` keeps its ratchet, and #1669
  diffs it against the SQL-built database. None of those needs AutoMigrate to run.

### The dev AutoMigrate switch

AutoMigrate stays reachable for one purpose: a developer iterating on a model locally before
writing the file. It is behind **`OPENRISK_DEV_AUTOMIGRATE`**, **off by default**.

- Unset, `false` or `0`: off. `true` or `1`: on. Any other value stops the boot, as
  `TENANT_GUARD` does with a typo.
- Set to on while `middleware.IsProductionEnv()` is true (any `APP_ENV` other than
  `development`, `dev`, `test`, `testing`, `local`, including unset) stops the boot. It is
  therefore off in production by construction, not by convention.
- When on, it runs **after** the SQL layer, never before, and logs a warning naming the
  variable. The SQL layer stays the base; AutoMigrate adds what the model is ahead by (and
  may alter a column type to match it, which is why it is local only).
- No CI job, image, compose file or Helm value sets it. The CI boots exercise the production
  path.

### The boot order

1. `migrate` subcommand short-circuit (unchanged).
2. Deployment, secrets, config, audit hash key (unchanged).
3. `database.Connect()`.
4. Redis (unchanged; it touches no schema).
5. **`migrations.RunMigrations()`**, fail loud. Its DSN is `DATABASE_URL` if set, otherwise
   the same `DB_*` variables and defaults `database.Connect` uses, with the password
   percent-encoded. The `MIGRATIONS_DIR` precondition and the "skip the SQL layer" branch
   (`errNoDatabaseURL`) are removed: `MIGRATIONS_DIR` keeps its default `migrations`, and a
   missing or empty directory stops the boot with a message naming `MIGRATIONS_DIR`. A dirty
   database keeps its `dirtyStateError` recovery text. This is how a compose boot with
   `DB_HOST` only runs the SQL layer: exactly as today since #1001, minus the possibility of
   silently not doing it.
6. `OPENRISK_DEV_AUTOMIGRATE` (development only, see above).
7. `controlchain.ReconcileAtBoot`.
8. Audit-trail plugin, then the tenant guard (`TENANT_GUARD`) with `WithModels(schemaModels()...)`.
9. Seeds and the boot-time data backfills (`SeedAdminUser`, `SeedRBAC`, the activation
   backfills). These write rows, not schema, and stay where they are. A new one must not
   issue DDL.

Replicas booting together are serialised by golang-migrate's Postgres advisory lock, as today.

### PrepareForAutoMigrate

**It leaves the boot path, and so does `EnsureEvidenceCustodyAppendOnly`.** Both exist
because AutoMigrate ran before the SQL layer and either failed on legacy rows (a new unique
index over populated data) or added a column without the backfill that belongs to it. With
AutoMigrate gone from production, the SQL file each step mirrors does the work in order on its
own, as it already does on Helm. Under the dev switch AutoMigrate runs after the SQL layer, so
the repairs have already happened.

- The functions stay in `internal/infrastructure/database` only while integration tests use
  them to reproduce a database built by an earlier release (the `migration_00xx` and
  `migration_compose_upgrade` tests). They are frozen: no new step is added. They are deleted
  when #1617's previous-release fixture replaces those tests.
- Tests that assert what an AutoMigrate-only boot does (`TestMigration0086_AutoMigrateOnly`,
  the custody trigger's Go mirror) describe a boot that no longer exists in production. #1671
  keeps them only if they test the dev switch, and deletes the rest.
- The existing `migration_00xx_integration_test.go` ordering (Prepare + AutoMigrate, then SQL)
  stays valid: it is the shape of every install upgraded before #1671. Tests for migrations
  written after #1671 build their starting database with the chain up to N-1 instead.

### ReconcileAtBoot

**It stays at boot, after the SQL layer.** It writes no DDL: it inserts the ADR 0008 control
chain rows from the legacy compliance tables, insert-only and idempotent under its advisory
lock. It needs the 0086 tables, which the SQL layer now builds, so it moves from before
`RunMigrations` to directly after it (and after the dev switch). Its failure policy is D-108 as
amended on 2026-11-12, unchanged: a database error stops the boot, `ErrNotReconciled` is logged,
raises the gauge and lets the boot go on. Moving it into a SQL file was considered and rejected:
it is Go logic with a reconciliation proof and an alert, which a migration cannot carry.

### Existing installs and the baseline

The 77 tables below must be created by SQL. Where the backfill goes is forced by the chain:
0048 alters `audit_events`, so on an empty database **any file numbered after 0093 runs too late**
and the chain stops at 0048. #1670's scope says "numbered after the highest"; this ADR
overrides that for the creation of the tables.

- **Baseline, version 0047.** One file (or, if #1670 splits it by table group, consecutive
  versions ending at 0047) creates each "needs backfill" table with the columns, indexes and
  constraints of the current model that no live file 0048–0093 adds. What a live file adds
  stays in that file, so on a fresh database every chain statement does the work it was
  written for. 0047 is free in the live directory; the archived 0047 is never read.
- **Catch-up, version 0094 and up.** Whatever the #1669 harness still reports after the
  baseline (a column AutoMigrate gave a table that has SQL DDL, a type or default that
  differs) is closed by idempotent files after the head.
- **Every statement is idempotent**: `CREATE TABLE IF NOT EXISTS`, `ADD COLUMN IF NOT EXISTS`,
  `CREATE INDEX IF NOT EXISTS`, and constraints inside a `DO` block that checks
  `pg_constraint` first (Postgres has no `ADD CONSTRAINT IF NOT EXISTS`). The baseline carries
  no data statement.

What each population of databases sees:

| Database | `schema_migrations` | What runs |
|---|---|---|
| Helm install, or compose and self-host since #1001 | 48 or above, clean | Not 0047: golang-migrate applies only versions above the current one. The rest of the chain and 0094+ run and find everything present. No change (#1671 criterion 5). |
| Fresh install | none | 0047, then 0048–0093, then 0094+. Same schema as above (#1669, #1671 criterion 1). |
| Compose install last upgraded before #1001 (2026-10-19), or a dev database built by AutoMigrate alone | none | The whole chain, idempotently, on top of the AutoMigrate tables. The late-replay hazards of 0049, 0056 and 0076 are already gated (#1001). |
| Any database left dirty | dirty | Boot stops with the recovery text, as today. |

Stepping `migrate down` below 0048 on an existing install would run the baseline's down and
remove tables AutoMigrate built. #1671 adds that warning to `docs/runbooks/migrations.md`.

## Model classification

102 models in `schemaModels()`. Table names were resolved with GORM's own
`schema.Parse` and `NamingStrategy{}` over `schemaModels()` (so `TableName()` overrides count),
and matched against every `CREATE TABLE` in `migrations/*.up.sql`. `_archive/` was not read.
No model is dropped from the list: each one is a table a running install holds rows in, and
removing one is a two-release change with its own issue. `ReportJob` is the only one marked
legacy in `schema.go`; it is backfilled like the rest until its route goes.

### Has SQL DDL (25)

| Model | Table | Created by |
|---|---|---|
| `domain.Invitation` | `invitations` | `0058_organization_member_management` |
| `domain.TenantScoreSnapshot` | `tenant_score_snapshots` | `0069_tenant_score_snapshots` |
| `domain.MFAPolicy` | `mfa_policies` | `0060_mfa_deferred_enrollment` |
| `domain.AssetTypeSchema` | `asset_type_schemas` | `0052_asset_typed_attributes` |
| `domain.VulnRiskRule` | `vuln_risk_rules` | `0054_vuln_risk_rule` |
| `domain.CTIThreatDismissal` | `cti_threat_dismissals` | `0074_cti_threat_dismissals` |
| `domain.HostInventory` | `host_inventories` | `0075_host_inventories` |
| `domain.HostPackage` | `host_packages` | `0075_host_inventories` |
| `domain.EvidenceCustodyEvent` | `evidence_custody_events` | `0093_evidence_custody` |
| `controlchain.ControlRow` | `controls` | `0086_control_chain` |
| `controlchain.ControlImplementationRow` | `control_implementations` | `0086_control_chain` |
| `controlchain.ControlTestRow` | `control_tests` | `0086_control_chain` |
| `controlchain.ControlTestResultRow` | `control_test_results` | `0086_control_chain` |
| `controlchain.ControlGapFindingRow` | `control_gap_findings` | `0086_control_chain` |
| `controlchain.CanonicalEdgeRow` | `canonical_edges` | `0086_control_chain` |
| `controlexception.ExceptionRow` | `control_exceptions` | `0087_control_exceptions` |
| `controlstatus.EvaluationRow` | `control_status_evaluations` | `0089_control_status_evaluations` |
| `domain.IncidentPostMortem` | `incident_post_mortems` | `0051_incident_provenance_and_postmortem` |
| `domain.AuditChainSeal` | `audit_chain_seals` | `0048_audit_trail_hash_chain` |
| `domain.AuditRetentionPolicy` | `audit_retention_policies` | `0048_audit_trail_hash_chain` |
| `domain.RealtimeEvent` | `realtime_events` | `0059_realtime_event_log` |
| `domain.RealtimeEventSequence` | `realtime_event_sequences` | `0085_realtime_outbox` |
| `domain.NoticeEmailOutbox` | `notice_email_outbox` | `0081_notice_email_outbox` |
| `domain.NoticeEmailThrottle` | `notice_email_throttle` | `0081_notice_email_outbox` |
| `domain.NoticeEmailPolicy` | `notice_email_policies` | `0081_notice_email_outbox` |

### Needs backfill (77) — the list #1670 consumes

"Touched by" names the live files that alter, index or update the table. Those 31 tables must
exist before 0048 on a fresh database, which is why the baseline sits at 0047. The other 46 are
touched by nothing in the chain and could go either side of it; putting them in the baseline
keeps one rule.

| Model | Table | Touched by live files |
|---|---|---|
| `domain.User` | `users` | `0067`, `0068`, `0080` |
| `domain.Organization` | `organizations` | `0058`, `0082` |
| `domain.OrganizationMember` | `organization_members` | `0058`, `0060` |
| `auth.RefreshToken` | `refresh_tokens` | `0057` |
| `domain.MFASecret` | `mfa_secrets` | `0066` |
| `domain.MFABackupCode` | `mfa_backup_codes` | `0056` |
| `domain.PersonalAccessToken` | `personal_access_tokens` | `0067` |
| `domain.OAuthProvider` | `user_oauth_providers` | — |
| `domain.AuthAuditLog` | `auth_audit_logs` | `0079` |
| `domain.PasswordResetToken` | `password_reset_tokens` | `0079` |
| `domain.Risk` | `risks` | `0054`, `0077` |
| `domain.RiskCategory` | `risk_categories` | — |
| `domain.RiskControlMapping` | `risk_control_mappings` | — |
| `domain.RiskScoringWeights` | `risk_scoring_weights` | — |
| `domain.Mitigation` | `mitigations` | `0076` |
| `domain.MitigationSubAction` | `mitigation_subactions` | — |
| `domain.Asset` | `assets` | `0052` |
| `domain.AssetSnapshot` | `asset_snapshots` | — |
| `domain.AssetDependency` | `asset_dependencies` | — |
| `domain.ControlCrosswalk` | `control_crosswalks` | `0091` |
| `domain.RiskHistory` | `risk_histories` | — |
| `domain.CustomField` | `custom_fields` | — |
| `domain.CustomFieldTemplate` | `custom_field_templates` | — |
| `domain.BulkOperation` | `bulk_operations` | — |
| `domain.BulkOperationLog` | `bulk_operation_logs` | — |
| `domain.Team` | `teams` | — |
| `domain.TeamMember` | `team_members` | — |
| `domain.AdminAuditEvent` | `admin_audit_events` | `0055` |
| `domain.BoardReport` | `board_reports` | `0077` |
| `domain.ReportJob` | `report_jobs` | — |
| `domain.Report` | `reports` | — |
| `domain.ReportComment` | `report_comments` | — |
| `domain.PermissionDB` | `permissions` | — |
| `domain.RoleEnhanced` | `roles` | — |
| `domain.RolePermission` | `role_permissions` | — |
| `domain.Tenant` | `tenants` | — |
| `domain.UserTenant` | `user_tenants` | — |
| `domain.AuditLog` | `audit_logs` | `0061` |
| `domain.Incident` | `incidents` | `0051` |
| `domain.IncidentTimeline` | `incident_timelines` | — |
| `domain.IncidentAction` | `incident_actions` | — |
| `domain.ScanConfig` | `scan_configs` | — |
| `domain.ScannerAgent` | `scanner_agents` | — |
| `domain.ScanJob` | `scan_jobs` | `0083` |
| `cti.CTIVulnerability` | `cti_vulnerabilities` | — |
| `domain.Vulnerability` | `vulnerabilities` | `0053`, `0070`, `0073` |
| `domain.VulnIntegration` | `vuln_integrations` | — |
| `domain.VulnTicketingConfig` | `vuln_ticketing_configs` | — |
| `domain.Notification` | `notifications` | — |
| `domain.NotificationPreference` | `notification_preferences` | — |
| `domain.ComplianceFramework` | `compliance_frameworks` | `0090`, `0091` |
| `domain.ComplianceControl` | `compliance_controls` | `0091` |
| `domain.ComplianceAudit` | `compliance_audits` | — |
| `domain.RemediationPlan` | `remediation_plans` | — |
| `domain.Evidence` | `evidences` | `0084`, `0088`, `0092` |
| `domain.EvidenceControlLink` | `evidence_control_links` | `0084` |
| `domain.AutomationRule` | `automation_rules` | `0049` |
| `domain.AutomationExecution` | `automation_executions` | `0049` |
| `domain.SLATracker` | `sla_trackers` | — |
| `domain.AutomationChannelConfig` | `automation_channels` | `0049` |
| `domain.AuditEvent` | `audit_events` | `0048`, `0055`, `0064` |
| `domain.Delegation` | `delegations` | — |
| `domain.ApprovalWorkflow` | `approval_workflows` | `0050` |
| `domain.ApprovalRequest` | `approval_requests` | `0050`, `0071` |
| `domain.ActivationEvent` | `activation_events` | — |
| `domain.ActivationCelebration` | `activation_celebrations` | — |
| `domain.OnboardingProgress` | `onboarding_progress` | `0063` |
| `domain.Subscription` | `subscriptions` | — |
| `domain.Invoice` | `invoices` | — |
| `domain.TelemetryConfig` | `telemetry_config` | — |
| `domain.OrgDeletionRequest` | `org_deletion_requests` | — |
| `domain.SavedView` | `saved_views` | — |
| `domain.VendorQuestionnaireTemplate` | `vendor_questionnaire_templates` | — |
| `domain.VendorQuestionnaireQuestion` | `vendor_questionnaire_questions` | — |
| `domain.VendorAssessment` | `vendor_assessments` | — |
| `domain.VendorAssessmentItem` | `vendor_assessment_items` | — |
| `domain.VendorAssessmentToken` | `vendor_assessment_tokens` | `0062` |

"Has SQL DDL" says a live file creates the table, not that its shape matches the model. The
#1669 harness compares columns, types, nullability, defaults, indexes and constraints, and its
allowlist is the authoritative remainder for the catch-up files.

## Consequences

Easier:
- An operator reads `migrations/` and `schema_migrations` and knows the schema. A fresh
  install and an upgrade end on the same database, and the harness proves it on every PR.
- A schema change is one file with a down, reviewed as SQL. No Go mirror in `prepare.go`, no
  "what does a DB_HOST boot do?" question (the defect class of #757 and #1450).
- RLS (ADR 0011) becomes possible: the DDL writer can run under a different role from the
  application later, without another change of authority.

Harder:
- Every model change now costs a migration file, including the trivial ones AutoMigrate used
  to absorb. The harness makes forgetting it a red build rather than a production 500.
- The baseline is large and has to match a live AutoMigrate shape exactly where a later file
  depends on it. A mismatch locks a fresh install at boot; #1669 must be green before #1670
  merges and before #1671 removes AutoMigrate.
- `go run` from `backend/` with no `MIGRATIONS_DIR` now stops the boot instead of skipping the
  SQL layer. Developers set `MIGRATIONS_DIR=../migrations`, as `e2e.yml` already does.
- Stale comments and `docs/MIGRATIONS.md` (which says "`AutoMigrate` (GORM) est l'autorité de schéma")
  must be rewritten with #1671, or they will mislead the next reader.

## Follow-ups

| Issue | Does | Order |
|---|---|---|
| #1669 | Harness: SQL-only database against Prepare + AutoMigrate + SQL, shrinking allowlist, in the Backend Integration Tests job. | First. |
| #1670 | Baseline at 0047 for the 77 tables above, catch-up files from 0094 for what the allowlist still lists, each with a down. Takes the version rule from this ADR, not from its own "after the highest". Its body and criteria are rewritten to match before work starts (done in the #1668 hand-over comment on #1670). | After #1669. |
| #1671 | Boot order above, `OPENRISK_DEV_AUTOMIGRATE`, fail loud on a missing directory, `PrepareForAutoMigrate` and `EnsureEvidenceCustodyAppendOnly` off the boot path, `ReconcileAtBoot` after the SQL layer, comments (including the `RunMigrations` doc comment in `migrator.go`), `docs/MIGRATIONS.md`, `docs/W0-02_RELEASE_LINE_INTEGRITY.md` (marked historical), `docs/runbooks/migrations.md`, `_archive/README.md`, CHANGELOG upgrade note. | After #1669 and #1670 merge. |

Not affected: `ROADMAP.md`, `docs/MARKETING_CLAIM_MATRIX.md`, the Score Engine and SmartScore.
No query is added, so no tenant gate is involved; the harness reads catalog tables only.

## Alternatives rejected

- **AutoMigrate as the only writer.** No version, no down, no data step, no trigger, CHECK,
  partial index or policy. It never drops a column, so the two-release contract step cannot
  be expressed. The SQL layer would come back the first time a trigger is needed; it already
  has 46 files.
- **Keep both writers and rely on the harness.** The harness catches drift, it does not say
  which side wins. Production would still run AutoMigrate on every boot, under the
  application's role, before or after the files, and the `prepare.go` mirrors would keep
  growing.
- **A declarative tool (Atlas, sqldef) diffing the models against the database.** A new
  dependency and a second migration of the whole history, to get what golang-migrate already
  gives plus a diff engine whose output still has to be reviewed as SQL.
- **Backfills numbered after 0093 only, as #1670 proposed.** A fresh SQL-only database stops at
  0048 on `ALTER TABLE audit_events`. Renumbering the live chain instead would rewrite the
  version of every install.
- **Drop the dev switch entirely.** Defensible, and the cheaper choice. Kept because local model
  iteration without a file is real, and the production refusal plus the harness bound it.
