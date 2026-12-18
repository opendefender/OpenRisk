# Changelog

All notable changes to OpenRisk will be documented in this file.

The format is based on [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning 2.0.0](https://semver.org/spec/v2.0.0.html).
Git tags use the `vMAJOR.MINOR.PATCH[-rc.N]` convention; see [docs/VERSIONING.md](docs/VERSIONING.md).

## [Unreleased]

### Planned
- Board Report mensuel (IA, human-in-the-loop, FCFA) — the second half of M4
- Mobile app (React Native)

## [1.1.0-rc.10] - 2026-12-18

> **Evidence record and control chain release.** This release candidate adds the
> evidence record layer (a content hash at ingest, a daily integrity sweep, versions,
> seal under audit, chain of custody), the control chain behind the compliance module
> (control library, implementations, tests, results, exceptions and a computed control
> status, API only), governed bulk operations on the risk register, a redesigned
> register, a new score model (2.3) for the tenant score, and a self-hosted backup
> schedule. It also fixes a personal access token that carried its owner's role
> (GHSA-92r7-7fhw-45gg, #1432), the public key that encrypted tenant credentials in
> production (#1200), and cross-tenant reads and writes found by the live suite.
> Several changes stop an existing install or change an API response, so read the
> operator actions and the breaking changes before upgrading.
>
> **Operator actions**
> - Set `SCANNER_CREDENTIAL_KEY` before upgrading. In production the backend now
>   refuses to boot without it, or with the public development value (#1200).
>   Keep the value you already use. If you never set one, set any new random secret
>   (`openssl rand -hex 32`): at boot, cloud, scanner-agent, vulnerability-tool and
>   Jira/ServiceNow credentials that were encrypted with the development key are
>   re-encrypted with yours. Never change it afterwards, and give every replica the
>   same value.
> - If the backend ever ran without `SCANNER_CREDENTIAL_KEY`, rotate those credentials
>   anyway. Re-encryption only changes the live rows: every backup, dump, replica or
>   WAL archive taken before still holds them under a key anyone can read in this
>   repository. Rotate the AWS, Azure and GCP keys, the vulnerability-tool and
>   Jira/ServiceNow tokens at their provider, and re-register the scanner agents.
>   The first boot with a real key logs a `WARN` line for each column it moved.
>   Self-hosted compose: re-running `./scripts/install.sh` fills it when absent.
>   Helm: `--set secrets.inline.scannerCredentialKey=...`, stored in the
>   `openrisk-secrets` Secret; the render fails without it, so `helm upgrade` stops
>   before any pod restarts. A values file that sets `backend.env.SCANNER_CREDENTIAL_KEY`
>   keeps working, and the value moves into the Secret. Staging compose: set
>   `STAGING_SCANNER_CREDENTIAL_KEY` in `.env.staging`.
> - **Migrations 0084 to 0093 run at boot**, through the SQL layer, which runs only when
>   `DATABASE_URL` is set. Do not skip them: this release reads their tables and columns.
>   - `0084` drops the legacy `control_evidences` table (#813). It first proves that every
>     row has a library evidence with the same id and tenant, and that every live row has
>     its control link. A miss refuses the migration, boot stops, and the message names the
>     counts; nothing is dropped. This is the one step with no way back for its data: the
>     down file recreates an empty table.
>   - `0085` realtime outbox (#344). Additive. Reversible.
>   - `0086` control chain: six new tables (#553). `0087` control exceptions: one new table
>     (#1428). Both are new tables only, and no existing row changes. Reversible: the down
>     files drop the tables.
>   - `0088` evidence record integrity (#554): nine columns on `evidences`, added empty or
>     nullable, then backfilled with each row's collection method and observation period.
>     Content hashes are not backfilled, so existing files are served as unverified.
>     Reversible, but the down loses every hash, collector identity and signature recorded
>     since the migration ran.
>   - `0089` control status evaluations (#555): a cache table, refilled by the worker.
>     Reversible.
>   - `0090` and `0091` framework and control columns, with two partial unique indexes on
>     pack items (#1478, #1483). Expand only. Reversible.
>   - `0092` evidence versions (#1626): two columns and two indexes. Expand only.
>     Reversible.
>   - `0093` evidence custody events (#1450): one append-only table with its trigger.
>     Reversible; the down drops the table and every custody entry in it, while the audit
>     trail keeps its own copy of each event.
>   - Duration on a large tenant is not measured for this release. `0084` copies the rows
>     that are not yet in the library and `0088` updates every evidence row once; plan a
>     maintenance window on a tenant with many evidence files.
>   - Rollback: restore the backup taken before the upgrade (`./scripts/backup.sh`). Running
>     the down files is possible for every step except the data loss named above.
>   - Skipping them is not an option: the boot runs the SQL layer after the control-chain
>     reconcile, and the code of this release expects the new tables and columns.
> - **Boot reconcile of the control chain (#553).** Every boot runs
>   `controlchain.Reconcile` after AutoMigrate and before the SQL layer. It is insert-only
>   and idempotent. A database error stops the boot. A count that does not reconcile is
>   rolled back, logged at `ERROR`, raised on the `openrisk_control_chain_reconcile_refused`
>   gauge, and the boot goes on. Alert on that gauge; there is nothing to run by hand.
> - **Production secrets gate (#1317).** With `APP_ENV=production` the backend refuses to
>   boot, and names every problem in one message, when: the RS256 key
>   (`RSA_PRIVATE_KEY_PATH` or `RSA_PRIVATE_KEY`) is missing, not PEM, a placeholder, or
>   under 2048 bits; `MFA_ENCRYPTION_KEY` or `AUDIT_HASH_KEY` is missing, a development
>   default or a placeholder (`change-me`, `changeme`, `secret`, `test`, `password`,
>   `your-api-key`); `AUDIT_HASH_KEY` is shorter than 32 characters; or
>   `DEVICE_COOKIE_KEY`, `DEVICE_COOKIE_PREVIOUS_KEY`, `AUDIT_EXPORT_KEY` or
>   `MFA_ENCRYPTION_PREVIOUS_KEY` is set to a development default or a placeholder (leave
>   it unset instead). The message never prints a value. Check your production values
>   before you upgrade.
> - **MFA key rotation (#1317).** To rotate `MFA_ENCRYPTION_KEY`, put the old value in
>   `MFA_ENCRYPTION_PREVIOUS_KEY` and the new one in `MFA_ENCRYPTION_KEY`. At boot, the
>   secrets still under the previous key are re-encrypted with the current one; if that
>   fails, the boot stops. Helm: `secrets.inline.mfaEncryptionPreviousKey`, or
>   `backend.env.MFA_ENCRYPTION_PREVIOUS_KEY`. Procedure in `docs/security/KEY_ROTATION.md`.
> - **Plan changes through the API need the operator key (#1037).** See Breaking. Set
>   `OPENRISK_OPERATOR_KEY_HASH` (the SHA-256 hex digest of the operator key) only if you
>   use the operator route; unset, the route stays closed. `docs/SELF_HOSTING.md` gives the
>   request.
> - **Self-hosted: uploaded files (#1502).** Run `./scripts/migrate-uploads.sh` before
>   `docker compose up -d --build`; `./scripts/install.sh` runs it for you. Evidence files
>   used to live in the backend container's own layer and were lost each time it was
>   recreated. The script copies them once into the `openrisk_uploads` volume, never
>   overwrites or deletes a file, and writes a marker when every copy succeeded.
> - **Self-hosted: scheduled backups (#1629), optional.** `sudo ./scripts/backup-schedule.sh
>   install` runs `scripts/backup.sh` every day at 02:00 UTC. Set `BACKUP_AGE_RECIPIENT`
>   to encrypt the archive. An off-site copy through `BACKUP_PUSH_CMD` is refused unless
>   the archive is encrypted. Helm has no backup job in this version (D-150).
> - **Evidence integrity sweep (#1628).** It runs once a day. Set
>   `EVIDENCE_INTEGRITY_SWEEP_INTERVAL` to change the interval; `0` disables it.
> - **Agent upgrade (#1594).** See Fixed: scanner agents deployed as 1.0.0 need a
>   replacement binary within 7 days of their last enrolment.

### Breaking
- **`POST /api/v1/billing/change-plan` is operator-only (#1037, D-138).** It needs a valid
  login and the `X-OpenRisk-Operator-Key` header matching `OPENRISK_OPERATOR_KEY_HASH`. With
  the variable unset it answers 403 to everyone, tenant admins and root included. A
  customer leaves a plan through `POST /api/v1/billing/cancel`. The web app no longer sends
  plan changes to this route. Integrations that changed plans through the API must use the
  operator route described in `docs/SELF_HOSTING.md`.
- **A scoped personal access token acts only with its scopes (GHSA-92r7-7fhw-45gg, #1432).**
  It no longer carries its owner's organisation role. An integration that relied on the
  owner's role needs each scope it uses granted to the token.
- **A bulk delete needs `risks:delete` (#1423).** `POST /api/v1/risks/bulk` and
  `POST /api/v1/risks/bulk/delete` refuse a token that lacks `risks:delete`.
- **Compressed request bodies are refused with 415 (#1472).** A `Content-Encoding` other
  than `identity` is refused before the body is read. No client of this project sends one.
- **Uploaded text evidence must be UTF-8, and markup is refused (#1316).** An SVG file is refused. Uploads are sniffed, capped and renamed.
- **Removed endpoints** answer 404: see Removed.
- **The legacy `control_evidences` table is dropped (migration 0084).** See Operator actions.

### Security
- **Scanner tokens no longer open a user session (#1052).** The scanner registration
  token (24 h, embedded in the Agent download) and the agent token (7 days) were
  ordinary access tokens, so every `/api/v1` route without a permission guard answered
  them, `/export/pdf` and `/stats/risk-matrix` included. They are now typed
  (`SCANNER_REGISTRATION`, `SCANNER_AGENT`): `Protected` answers them 401, and the
  scanner endpoints accept only the matching type with an exact scope, so a user token
  holding `*` or `scanner:*` can no longer enrol an agent. Enrolled agents keep working:
  tokens issued before the upgrade are refused as a session at once but are still
  accepted by their own scanner endpoint until they expire, and registration tokens
  issued before the upgrade still enrol for 24 h. No operator action is needed
  (ADR 0015, D-138).
- **Tenant credentials are no longer encrypted with a public key in production (#1200).**
  When `SCANNER_CREDENTIAL_KEY` was unset, the server encrypted every tenant's cloud,
  scanner-agent, vulnerability-tool and ITSM credentials with a constant from this
  repository, so anyone with a database backup could decrypt them. Production now
  refuses to boot without a real key, and values left on the development key are
  re-encrypted at boot. Credentials that decrypt with neither key are left as they
  are and counted in an `ERROR` log line.
- **A scoped personal access token no longer carries its owner's organisation role
  (GHSA-92r7-7fhw-45gg, #1432).** The token acts with its scopes, never with the role of
  the user who created it.
- **Google Cloud scans accept only a service-account key (GHSA-jxfm-p72g-w272).** The
  collector reads `service_account_json` and refuses any other credential shape.
- **Cross-tenant reads and writes closed (#1319, #1520, #1518, #1561).** Found by the
  live suite and by review: scoring configurations, delegations, approval notifications
  and e-mail listings are scoped to the tenant; a foreign parent id on five list routes
  answers 404; a foreign reference in a request body is refused; a foreign framework on
  an audit update is refused; a vulnerability connector re-save is filtered by tenant;
  registration writes the membership and the tenant mirror before a user is bound to a
  tenant.
- **Roles and tokens across organisations (#1034, #1032).** A multi-organisation access
  token is refused at MFA enrolment as well, and the role checked is the one of the
  active organisation only. Regenerating backup codes refuses a personal access token.
- **Ten wrong second-factor proofs lock the session (#1392, D-107).** Disabling MFA and
  regenerating backup codes lock for 24 hours after ten wrong proofs in 24 hours, and the
  account owner is mailed. This lock is separate from the sign-in challenge lock (#689).
- **Operator key hardening (#1037).** The empty-key hash and operator keys under 32
  characters are refused, and a boot logs a warning when `OPENRISK_OPERATOR_KEY_HASH` is unusable.
- **Request and upload hardening (#1316, #1472, #1318).** Compressed bodies are refused;
  uploads are sniffed, capped (evidence files at 3 MiB) and renamed; downloads are served
  `no-store`; every `429` carries `Retry-After` (#1318).
- **Tenant guard (#808).** A guard that refuses queries on tenant-scoped tables without a
  tenant filter can be installed at boot (`TENANT_GUARD=off|report|enforce`). Staging and
  the CI boot run it in `enforce`; unset, it is off, so production does not run it. Defence
  in depth: no user-visible change.
- **Dependencies and images.** Go 1.26.11, required to build, for GO-2026-6809 and
  GO-2026-6859 (#1207); `react-router` 8.5.1 for three HIGH advisories (#1567); the backend
  runtime image pinned to `alpine:3.24` with its packages upgraded (#1573, #1570).

### Added
- **Governed bulk operations and the redesigned risk register (#913, #599, #1441, #1423).**
  The register is laid out on the V2 design, with views, a summary, a score trend, a drawer
  and a new-risk modal. Bulk status, tag, owner and delete changes go through a preview
  (`POST /api/v1/risks/bulk/preview`, capabilities at `GET /api/v1/risks/bulk/capabilities`)
  that shows the impact and returns a fingerprint. The apply routes
  (`/risks/bulk/change-status`, `/add-tags`, `/remove-tags`, `/set-owner`, `/delete`) refuse
  a selection that moved since its preview, with a 409 that says so.
- **Evidence record integrity (#554).** Each evidence file is hashed with SHA-256 when it is
  stored, and the hash is checked before any byte is served. A mismatch answers 409
  `evidence_integrity_mismatch`, records an `integrity_alert` audit event and sends the
  `X-Evidence-Integrity` header. Each record carries its observation period, its collection
  method, its collector identity and an optional signature, which is stored but not yet
  verified. Files stored before this release have no hash and are served as unverified.
- **Assurance and provenance in the evidence library (#1451).** An assurance badge with five
  levels (text, gauge and outline, never colour alone) in the library and in the drawer, and
  a "Provenance and integrity" section in the drawer. A refused download shows the integrity
  alert instead of a file.
- **Daily evidence integrity sweep (#1628).** Once a day, a worker re-hashes every stored
  file that carries a hash, tenant by tenant, and records an `integrity_alert` audit event
  for each file that is mismatched, missing or unreadable. The alerts
  `EvidenceIntegritySweepStale` and `EvidenceIntegrityMismatch` are in
  `deployment/monitoring/alerts.yml`.
- **Evidence versions (#1626, API only).** `POST /api/v1/evidence/:evidenceId/versions`
  stores a corrected file as a new version. The file it replaces is kept, stays
  downloadable, and no longer covers any control. `GET /api/v1/evidence/:evidenceId/versions`
  returns the chain, oldest first.
- **Seal of evidence under audit (#1627, API only).** Evidence linked to a control of a
  framework whose audit is in progress, or completed after the link, is sealed. Deleting it,
  editing its descriptive fields or dates, and unlinking the sealing control answer 409
  `evidence_sealed`. Review, linking and download stay open.
- **Chain of custody (#1450, API only).** Each ingest, re-collection, access and integrity
  alert adds an append-only entry to the custody record of the evidence, chained into the
  audit trail. `GET /api/v1/evidence/:evidenceId/custody` returns it, oldest first. A download
  whose access cannot be recorded serves no byte.
- **Delete with confirmation and undo (#1178).** Deleting evidence asks for confirmation and
  offers an undo that keeps its control links (`POST /api/v1/evidence/:evidenceId/restore`).
- **Control library, implementations, tests and results (#1414, #1415, #1416, API only).**
  Internal controls linked to requirements; implementations and tests on each control;
  test results, which are append-only, with the evidence attached to them. Routes under
  `/api/v1/compliance/internal-controls`, `/api/v1/compliance/implementations` and
  `/api/v1/compliance/tests`.
- **Control exceptions (#1428, API only).** A time-boxed, owned and justified waiver of one
  control, revocable on its own: `POST` and `GET /api/v1/controls/:controlId/exceptions`,
  and `POST /api/v1/control-exceptions/:exceptionId/revoke`. Each change is written to the
  audit trail in the same transaction.
- **Control status (#555, API only).** `GET /api/v1/compliance/internal-controls/:controlId/status`
  computes one of five statuses (`pass`, `fail`, `insufficient_evidence`, `exception_active`,
  `not_applicable`) from the latest result of each test, the fresh evidence and an active
  exception. No route accepts a status.
- **Custom frameworks as JSON (#307).** Export a framework to JSON from its page, and import
  a custom framework from a JSON file (`GET /api/v1/compliance/frameworks/:frameworkId/export`,
  `POST /api/v1/compliance/frameworks/import`).
- **Control-level catalogues for NIST SP 800-53 r5, NIS2 and DORA (#809).** The wording is reformulated and awaits professional
  validation, as the claim matrix states (C-024).
- **Framework edition and provenance (#1478, #1483).** A framework records the edition of the
  catalogue it was imported from and a fingerprint of the catalogue content. Frameworks
  imported before this release keep an empty value, read as unknown.
- **MFA backup codes regeneration (#1032).** The MFA settings let you regenerate the backup codes
  (`POST /api/v1/auth/mfa/backup-codes/regenerate`).
- **Disaster recovery statement (#1631).** `docs/ops/DISASTER_RECOVERY.md`, with a French
  version, states targets for the loss of a whole instance: RPO 24 hours, RTO 8 hours and 30
  days of backup retention. They are targets, not measured figures.

### Changed
- **Tenant score model 2.3 (#1665, ADR 0016, D-151).** The incident factor of the displayed
  tenant score weighs each open incident by severity: low 2, medium 8, high 20, critical 50
  points, over incidents that are open, in progress or investigating. An open critical
  incident holds the displayed score at 25 or more (band medium), shown as its own line
  `critical_incident_floor` in the score explainer. `Risk.Score` and SmartScore are unchanged.
- **Every score on screen names its scale (#1664).** The score screens name and scale each
  score, and the trend label is reworded.
- **Report exposure uses the financial screen's engine (#1033).** A report values its
  exposure with the same quantification engine as the financial screen. A zero is no
  loss figure, and reference-SLE rows are marked as such.
- **Asset import publishes its realtime events through a transactional outbox (#344, ADR 0010).**
  The events are written in the same transaction as the change and relayed to the realtime
  hub afterwards. An event the relay gives up on is marked abandoned and alerted.
- **Self-hosted uploads live in one volume (#1502).** See Operator actions.
- **The product is presented as OpenDefender Risk (D-154).** The logo, the page title, the
  interface copy in English and French, and the README use the new name. The Go module
  path, binaries, environment variables, Docker images, Helm chart and database names are
  unchanged.
- **Security contact moved to `security@opendefender.app` (`SECURITY.md`).**
- **Source builds need Go 1.26.11 (#1207)** (`backend/go.mod`).

### Fixed
- **Scanner agents no longer stop 7 days after enrolment (#1594, D-139).** The agent token
  is valid for 7 days and nothing renewed it, so every agent went dark a week after it was
  enrolled, and on the first 401 it exited as if revoked. Agent 1.1.0 renews its own token
  at half its lifetime through the new `POST /scanner/agent/token/rotate` (6 per hour per
  agent). The new token is staged and the old one stays valid until the new one is first
  used, so a lost response cannot strand an agent; a revoked agent cannot rotate. The
  rotate request is signed with the agent's push secret (HMAC body), so a token captured
  on the wire cannot be renewed; a host clock more than 5 minutes off cannot rotate until
  it is fixed and the agent logs why. Revoking
  one agent used to make every agent of the tenant exit: the `agent.revoked` event now names
  the revoked agent and the others ignore it. An agent that cannot renew exits with status
  78 and the generated systemd unit does not restart it (`RestartPreventExitStatus=78`).
  **Agents already deployed (1.0.0) cannot be rescued by the server**: replace the binary
  within 7 days of the last enrolment (the state file is kept); an agent that has already
  stopped needs a fresh registration token and one run with `-token`; for a 1.0.0 binary,
  delete `state.json` first. See `agent/README.md`.
- **A revocation is no longer undone by a racing request (#1390, #1402).** A heartbeat or a
  push that races a scanner agent's revocation no longer restores its token, and a
  re-registration that races a revocation can no longer undo it.
- **A revoked agent's stream ends (#962).** The agent's job stream ends when its agent is
  revoked, its close no longer undoes the revocation, and it outlives the server's write
  timeout.
- **Organisation erasure (#1533).** The erasure removes the rows of every tenant table before
  the purge is marked complete, keeps the audit trail through the purge, cancels the subscription and
  closes every sign-in path before the erasure, and counts the rows it keeps in its proof.
  Sign-in is refused to an inactive organisation without a membership row.
- **Audit logs read correctly on PostgreSQL (#1519).** `GET` on the audit logs works on
  PostgreSQL; a bad severity on `PUT` of an incident answers 400; `GET /api/v1/rbac/users/stats`
  is no longer shadowed by the user-id route; an `INetAddr` is encoded as text in JSON.
- **Bulk operations never replay a refused apply (#1441), and a stale preview says why (#599).**
  A stale preview answers 409, and the message says that the selection changed, not that
  the item already exists.
- **Register fixes (#913).** The status filters cover both vocabularies, bulk status changes
  offer only the statuses the server accepts, the list pages by 100, and an export is
  cancelled when you leave the page.
- **Custom framework import (#307).** An import is never retried by the client; NUL bytes are
  rejected; a duplicate import is serialised; an import is audited as its collection; an
  over-limit file answers 400 at every size.
- **Catalogue import (#1181).** Importing a catalogue into a framework stamped with, or
  holding controls of, another catalogue is refused with 409 `catalog_mismatch` before
  anything is written.
- **Catalogues state their review status (#1190, API only).** `GET /api/v1/compliance/catalogs`
  returns a `review` status for every catalogue instead of implying one; the web app does
  not show it yet.
- **The danger zone no longer cites Cameroon law 2024/017 (#1187).** The deletion notice
  now states only the export, the notification of administrators and the 30-day
  cancellation window.
- **Financial screen (#1111).** A figure is not printed when the display gives no rate, and
  the screen reads the entitlement depth and the organisation's currency.
- **Plan operator route (#1037).** Cancel errors are neutral, and no Free action is offered
  without a subscription.
- **Shared saved views (#702)** read the organisation role from the token.
- **Accessibility and navigation (#591).** The kanban column buttons on the mitigations board
  have names; the mitigations view, the topology filter and the danger zone are addressable
  by link.
- **Self-hosted scripts (#1502, #1629).** The backup job runs as the owner of the clone, the
  archives are owner-only, an install refuses a symlinked backups directory, and stale work
  directories are swept.
- **Evidence versions (#1626).** A superseded version stays out of the
  reminders and the tabs; a rejected file's replacement waits for review.

### Removed
- **The three legacy server-sent-event endpoints are gone (#527).** Deprecated by #347
  with an RFC 8594 `Sunset` of 2026-12-02, they now answer 404:
  - `GET /mitigations/events` → `GET /realtime/events?aggregates=mitigation`. It took the
    access token as a query parameter; no route left in the API accepts a session or
    access token in the URL.
  - `GET /scanner/events` → `GET /scanner/jobs` (polling; the realtime hub has no `scan.*`
    events).
  - `GET /reports/{reportId}/progress` → `GET /reports/{reportId}` (polling; no `report.*`
    events).

  `GET /scanner/agent/stream`, the Agent's job channel, is unchanged. Nothing in this
  repository called the three. See `docs/API_REFERENCE.md#deprecated-endpoints`.
- **`GET /api/v1/dashboard/complete` and `GET /api/v1/dashboard/top-risks` (#1169).** Both
  answered 500 for every caller, and nothing in the product called them.
  `GET /api/v1/analytics/executive` serves the top risks and the consolidated dashboard.
- **`POST /api/v1/incidents/:id/risks/:riskId` and `GET /api/v1/risks/:id/incidents` (#1519).**
  Nothing in the product called them.
- **The legacy `control_evidences` table (#813, migration 0084).** Its rows are in the
  evidence library; the migration proves it before it drops the table.

### Internal
- Canonical model v1 types and validation (#1240, with no table and no route); the write-through
  of the legacy evidence and control writes into the control chain (#1413); the agent,
  merge-queue and work tooling, the release gates and the pull deployer (#1246, #1613,
  #1615, #1652); CI and board sync (#1404); the tenant-guard test harness
  (#808); seed and demo data (#1181, #1203); the decision records D-138 to D-154; and the
  documentation and test changes of the period. Not user-visible.

### Honest remainders
- **Most of the new evidence and control features are API only.** Chain of custody, evidence
  versions, seal, the control library, implementations, tests, results, exceptions and the
  control status have no interface yet. #1429 tracks the exceptions and status screens,
  and #1451 the rest. An API client can use them today.
- **Control status does not move the score yet.** Score readers still read the status stored on
  each control, and the score does not change with the control status engine (#1465). A control
  split from an existing one reads `insufficient_evidence` until a test has a result.
- **The control status cache is not marked stale by the boot reconcile.** The reconcile does
  not yet mark the status evaluations it writes; the worker's `next_change_at` sweep does not
  catch them either.
- **The custody and integrity model has gaps.** There is no WORM storage (#380), no freshness
  rule (#379), and the signature is stored but not verified. Files stored before 0088 are
  served as unverified. The `transferred` custody event is reserved for #489 and is never
  written. The integrity sweep has no "run now" button. The verdict is not persisted and not
  yet excluded from coverage (#1456). A completed audit does not lock its evidence yet (#1644).
- **Migration 0084 is one-way for its data, and does not run without `DATABASE_URL`.** On an
  install that boots with `DB_HOST` only, the SQL layer does not run, so the table is not
  dropped there.
- **Canonical model v1 has types only.** It has no table and no route. Persistence and readers
  come later.
- **Self-hosted backups stay on the host by default.** The nightly job writes locally and
  pushes only through the command you supply; Helm has no backup job in this version (D-150).
- **The disaster-recovery RTO is not measured yet (#488).** The RPO and RTO are targets.
- **The operator route has no screen.** Operators change plans with an API call (`docs/SELF_HOSTING.md`).
- **Carried from rc.9:** the web app's CSP has no `script-src` (#1314); an authenticator is
  still one per account (#897); a plan written across organisations before GHSA-2w75-9qj8-fwwp
  is not quarantined yet (D-086); OAuth-only accounts do not exist yet (#1151);
  `OUTBOUND_ALLOWED_CIDRS` cannot reopen plain `http://` (#1315).

## [1.1.0-rc.9] - 2026-11-09

> **Security release: fixes GHSA-45mr-j2w6-m4jv, GHSA-rv5c-pr27-gpxh and
> GHSA-2w75-9qj8-fwwp (second factor on organisation switch and on SSO sign-in,
> cross-organisation mitigation plans), closes server-side request forgery through
> tenant-supplied URLs (#1315), restricts reading a bulk operation to its author
> (#1219), and bumps `golang.org/x/net` for CVE-2026-78661.**
>
> Beyond these, this release candidate requires the CSRF token on cookie
> refresh and invitation accept, sends browser protection headers on the web app's
> static files, stops clients behind a proxy from sharing rate-limit counters,
> lets a self-hosted instance declare itself with `OPENRISK_DEPLOYMENT`, lets you pick
> a scan type, and rebuilds the Infrastructure page. One change stops an existing
> install from booting until you act, so read the operator actions before upgrading.
>
> **Operator actions**
> - Set `OPENRISK_DEPLOYMENT`. The backend refuses to boot without it. Own compose
>   file or binary: `OPENRISK_DEPLOYMENT=self_hosted`. Helm: `--set
>   backend.deployment=self_hosted`. See Breaking below (#1185).
> - Custom clients that refresh a session through the cookie, or accept an invitation
>   while signed in through the cookie, must send the `X-CSRF-Token` header with the
>   value of the `or_csrf` cookie, or the request is refused with 403 `CSRF_FAILED`.
>   The OpenRisk web app already does. A refresh that sends its token in the request
>   body, and a bearer-token caller, are unaffected (#1314).
> - Webhook, Slack, Teams and SMS gateway URLs of Automation channels must now be
>   public `https://` addresses; a stored one that is not stops delivering and its
>   test answers 400. An on-premise target on a private range needs that range in
>   `OUTBOUND_ALLOWED_CIDRS` (never loopback or link-local, and never plain `http://`).
>   These sends ignore `HTTP(S)_PROXY`, so an install whose only egress is an HTTP
>   proxy loses them (#1315).
> - Helm and the frontend image: the browser protection headers now come from the two
>   static locations of the nginx configuration. If you override the frontend
>   ConfigMap or `nginx.conf`, carry the same headers over (#1314).
> - Staging Compose stack only (`docker-compose.staging.yaml`): set
>   `STAGING_MFA_ENCRYPTION_KEY` in `.env.staging`, or `docker compose` refuses to
>   start. Pick a random value and never change it once MFA secrets are encrypted
>   with it (#1243).
> - Migrations 0082 and 0083 run at boot. 0082 moves organisations stored on the
>   legacy `starter` plan to `free`; 0083 adds `scan_jobs.scan_type`. See Changed and
>   Honest remainders for their rollback.

### Breaking
- `OPENRISK_DEPLOYMENT` is required: the backend refuses to boot without it, and the log names the variable and its two values (#1185, D-081). The official `deploy/selfhost/docker-compose.yml` already sets it. Own compose file or binary: add `OPENRISK_DEPLOYMENT=self_hosted`. Helm: `backend.deployment` has no default and `helm upgrade` fails at render time, before any pod restarts, until you pass `--set backend.deployment=self_hosted` or set it in your values file (the repository's `helm/values-*.yaml` already do).

### Security
- **A second factor is asked on an organisation switch (GHSA-45mr-j2w6-m4jv).**
  Authenticators and MFA policies are kept per organisation, and only the default
  organisation's was checked at sign-in. `POST /auth/switch-org` now runs the target
  organisation's check: when a factor is owed it answers 200 with `mfa_required` or
  `mfa_enrollment_required` and a token for the target, sets no cookie, and leaves the
  current session as it is. The organisation switcher shows the challenge or enrolment
  and goes back to the current organisation on cancel (D-084).
- **An SSO sign-in asks for the second factor (GHSA-rv5c-pr27-gpxh).** The identity
  provider proves the first factor only. An SSO sign-in by a user with an enrolled
  authenticator, or whose role's MFA grace period is over, now stops at the MFA
  challenge or enrolment, as after a correct password, and ends in a session only
  after it. A revoked membership is refused before any code is asked for.
- **A plan could be created on another organisation's risk (GHSA-2w75-9qj8-fwwp).**
  `POST /risks/:id/mitigations` did not check that the risk belonged to the caller's
  organisation. It now answers 404 "risk not found" for a foreign, unknown or deleted
  risk alike, and the plan queries that load a risk or its plans are scoped by
  organisation. Plans already written across organisations before this release are
  not removed (D-086 tracks it).
- **Tenant-supplied outbound URLs go through the outbound guard (#1315).** The server
  no longer calls a loopback, link-local (cloud metadata) or private address named by a
  tenant, unless the operator opened that private range with `OUTBOUND_ALLOWED_CIDRS`,
  so the API pod cannot be used to reach its own network.
  `PUT /automation/channels` answers 400 for a Slack, Teams, webhook or SMS gateway URL
  that is `http://` or points at a denied address (such URLs used to be stored), and
  `POST /automation/channels/test` answers 400 for a refused URL, including one stored
  earlier, where it used to call that URL and answer 200. The
  address is checked again where the connection is made, on every redirect hop, so a
  name that later resolves to a private address is refused. The refusal reads
  `<field>: target address is not allowed (must be a public https host)`; it never
  echoes the stored URL (for Slack and Teams the path is the secret) nor the address it
  resolved to. In Automation > Channels it shows as "Channels not saved: ..." or "Test
  refused: ...", and a delivery failure no longer quotes the URL.
- **Only the author reads a bulk operation by id (#1219).** `GET /api/v1/bulk-operations/:id`
  returned any job of the organisation, filter and update data included. It now returns
  the job to the member who created it, as the list already did; a colleague, or
  another organisation, gets 404.
- **An MFA backup code works once (#946).** Two concurrent challenges with the same
  code could both open a session. The code is now spent by one conditional update
  scoped to the user and organisation; a code that was not spent is refused and
  counted like a wrong code.
- **Cookie refresh and invitation accept need the CSRF token (#1314).**
  `POST /auth/refresh` with the refresh cookie, and `POST /api/v1/invitations/accept`
  by a signed-in cookie session, sat outside the CSRF check, so any page could act
  in a signed-in user's name. Both answer 403 `CSRF_FAILED` without a matching
  `X-CSRF-Token`. A token sent in the refresh request body needs none.
- **The web app's static files carry the browser protection headers (#1314).**
  `Content-Security-Policy` (`frame-ancestors 'none'`, `base-uri 'self'`,
  `object-src 'none'`, `form-action 'self'`), `X-Frame-Options: DENY`,
  `X-Content-Type-Options`, `Referrer-Policy` and `Permissions-Policy`, in the image's
  `nginx.conf` and the Helm chart. The chart's previous set reached no static
  response, because nginx drops inherited headers in a location that sets its own.
- **Clients behind a proxy no longer share rate-limit counters (#1302).** Behind a
  trusted proxy the client key was a string Fiber reuses after the request, so the
  next request rewrote it and counters mixed between clients. The key is now copied.
- **Dependencies (#1372, #1341).** `golang.org/x/net` v0.62.0 (CVE-2026-78661) and
  `andybalholm/brotli` v1.2.7. `follow-redirects` 1.16.2 (CVE-2026-116689, #1229)
  in the frontend lockfile.

### Added
- **Pick a scan type (#1164).** An agent scan is either a network discovery (live
  hosts and service versions, no vulnerability scripts, lighter probe) or a
  vulnerability scan (the nmap `vuln` scripts, slower). The trigger accepts
  `scan_type` (`discovery` or `vulnerability`; any other value is refused as a validation
  error, as is a type for a non-agent provider), and "Run a scan" on the Infrastructure page
  offers the choice. With no type, a scan stays a vulnerability scan. The agent runs
  the matching nmap command and treats a missing type as vulnerability, so an older
  server keeps working. Migration 0083 adds `scan_jobs.scan_type`, default
  `vulnerability`.
- **A self-hosted instance has its own plan (#612, D-040).** With
  `OPENRISK_DEPLOYMENT=self_hosted`, every organisation resolves to a Self-hosted set:
  no caps on users, risks, assets, integrations and the newer plan counts, whatever
  its stored plan, and SSO as the operator configures it. The sidebar, the billing
  panel and the organisation profile name it, and Settings has no Billing tab (a
  link to it lands on General; the telemetry consent stays in General). Support and
  SLA stay services the owner renders. Never reached by a stored or tenant value.
- **Rebuilt Infrastructure page (#912).** Provider cards, scan configurations,
  connected agents and recent scans on the redesign, in French and English. Creating,
  starting, deleting and revoking show a toast. A deleted configuration and a revoked
  agent change in their list at once and come back if the server refuses; a started
  scan joins the recent scans as soon as the server answers.

### Changed
- **Plan caps read in your language (#783).** Reactivating a member, resending an
  invitation and adopting the starter risks show the cap from `limit_key`, `limit`
  and `used` in the interface language, not the backend's French sentence. The
  front end no longer retries a 402, on a mutation either (a capped create used to
  send four requests and wait about 14 s). The executive portfolio figures name Pro
  as the plan that opens them.
- **New organisations are created on Free (#612).** The legacy `starter` plan, read as
  Pro, is retired: migration 0082 moves every organisation stored as `starter` to
  `free` and sets the column default to `free`. A subscription, when present, still
  decides the plan.
- **`OPENRISK_DEPLOYMENT=self_hosted` is declared on every in-repo deployment path
  (#1185, #612).** The self-host, root, staging and test Compose files,
  `helm/values-*.yaml`, the `.env.example` files, the Makefile and CI set it; the
  kind chart check passes it with `--set`.
- **Release and developer tooling (#1364, #1337, #1243).** `scripts/release/cut.mjs`
  cuts the changelog, a script seeds a dev dataset, and the dev and staging Compose
  stacks have their own project name, ports and volumes. Not shipped to operators.

### Fixed
- **Hosted plan caps hold at the edges (#783).** These apply to hosted plans only; a
  self-hosted instance is uncapped. A seat is an active member or a pending,
  unexpired invitation, so invitations can no longer exceed the user cap.
  Reactivating a member and resending an expired invitation are held to the seat
  cap. `POST /onboarding/starter-risks` adopts the three risks only if all three fit
  under the risk cap, and writes none otherwise (Free could reach 33). A count or plan
  read that errors still admits the write, and now logs a warning.
- **Bulk "assign mitigation" gives each risk its own plan (#1213).** Plans are created
  through the plan use case, in the job's organisation and with the requesting user
  as creator, and a risk that already has a live plan with the template's title is
  skipped, so rerunning a job adds no duplicate.
- **Bulk operations can be read back on PostgreSQL (#1215).** `GET /bulk-operations/:id`
  answered 404 and the list failed for any job with a filter.
- **The MFA step of an organisation switch works without a reload (GHSA-45mr-j2w6-m4jv).**
  The MFA token is no longer replaced by the session token on the enrolment and
  challenge requests, the step stays open while a code is checked, and its enrolment
  has a way back. When the account's single authenticator belongs to another
  organisation, enrolment answers 409 and the user is told why (#897).

### Internal
- Agent runner, daily brief, merge queue and review-bot changes, board sync, CI repairs
  and decision records (D-084, D-086, D-096). Not shipped to operators.

### Honest remainders
- The CSP on the web app has no `script-src`: `index.html` runs an inline theme
  script, so a script policy needs its hash kept in step with the file (tracked
  separately, #1314).
- A factor proved in one organisation does not count in another (D-066, D-084), and
  repeated switches from one session can trigger the account-wide challenge lock;
  D-084 asks the owner to confirm.
- Plans written across organisations before the GHSA-2w75-9qj8-fwwp fix are not
  quarantined yet (D-086).
- Migration 0082 cannot restore which organisations were `starter`: its down
  migration restores the old column default only. 0083 is reversible.
- The authenticator is still one per account (#897).
- `OUTBOUND_ALLOWED_CIDRS` cannot reopen plain `http://`: an on-premise SMS gateway or
  webhook that only speaks `http` cannot be saved (#1315).
- #1151: OAuth-only accounts do not exist yet.

## [1.1.0-rc.8] - 2026-10-29

> **Security release: fixes GHSA-xpwg-46r2-2rjr and GHSA-c27r-qq9m-jg54, both in
> OAuth and Microsoft sign-in.**
>
> Beyond the two advisories, this release candidate hardens sign-up, sessions,
> sign-out and secret keys, queues notice e-mails in an
> outbox and fixes how a risk's Timeline names who changed it. Several changes stop
> an existing install from booting or signing people in until you act, so read the
> operator actions before upgrading.
>
> **Operator actions**
> - An account now signs in with a password or with an identity provider, never
>   both. OAuth sign-in no longer links to an account that has a password, so OAuth
>   works only for identities linked before this release. Every account created
>   today has a password; OAuth-only accounts are tracked in #1151 (#1150, PR #1152).
> - Microsoft sign-in needs `OAUTH2_AZURE_TENANT_ID` set to the directory's tenant ID
>   (GUID preferred) or its domain. Empty, `common`, `organizations` and `consumers`
>   leave Microsoft sign-in disabled, as do the consumers tenant ID and a value that is
>   not a tenant ID or a domain. Helm: `--set backend.env.OAUTH2_AZURE_TENANT_ID=...`;
>   Compose: add it to the backend service's `environment:`. A guest of the directory
>   is refused unless already linked (#1153, PR #1155).
> - Microsoft sign-in checks the ID token and trusts only addresses on the directory's
>   verified domains. If the Graph `/organization` call fails, sign-in fails (#1154,
>   PR #1157).
> - After upgrading, audit your accounts. Accounts that have both a password and a
>   provider link, and every Microsoft link:
>   ```sql
>   SELECT u.id, u.email, u.created_at, p.provider, p.linked_at
>     FROM users u JOIN user_oauth_providers p ON p.user_id = u.id
>    WHERE u.password <> '';
>
>   SELECT user_id, email, provider_user_id, linked_at
>     FROM user_oauth_providers WHERE provider = 'azure';
>   ```
> - In production, which includes an unset `APP_ENV`, the server refuses to boot
>   without `AUDIT_HASH_KEY` (32 characters or more). With
>   Compose, add it to `.env` (rerunning `install.sh` fills it, and never replaces an
>   existing value); with Helm, pass `--set secrets.inline.auditHashKey=...`. Migration
>   0079 is irreversible (#879, PR #1056).
> - In production (an unset `APP_ENV` included), the server refuses to boot without
>   `MFA_ENCRYPTION_KEY`, or with the public
>   development value. An install that never set it must set one, any new random
>   value, before upgrading: its two-factor secrets are moved onto it at boot, so
>   nobody re-enrols. Compose: rerunning `install.sh` fills it when absent. Helm:
>   `secrets.inline.mfaEncryptionKey`; a values file that
>   sets `backend.env.MFA_ENCRYPTION_KEY` keeps working with the same value (#1062,
>   #1057, PRs #1068, #1058).
> - Run all replicas with the same `AUDIT_HASH_KEY` and `MFA_ENCRYPTION_KEY`. A replica
>   that differs is reported in the logs and by `openrisk_key_fingerprint_mismatch`;
>   no alert rule ships for it (#1063).
> - Migrations 0079 to 0081 run at boot: 0079 cannot be undone, 0080 adds
>   `users.devices_revoked_at`, 0081 adds the notice e-mail tables.
> - `RATE_LIMIT_AUTH_DISABLED=true` switches off the per-IP sign-in limiters for test
>   suites. It is ignored in production, including when `APP_ENV` is unset (#588).
> - Notice e-mails are sent by a background worker, so they can arrive after a delay.
>   `NOTICE_EMAIL_MAX_IN_FLIGHT` (default 8) bounds it (#997).

### Security
- **OAuth sign-in could link an identity to an account that has a password
  (GHSA-xpwg-46r2-2rjr).** OAuth sign-in matched an existing account by e-mail
  address and linked the identity to it, including an account that signs in with a
  password. An account now uses a password or an identity provider, never both: an
  account that has a password is refused (the sign-in page says why) and nothing is
  linked. Identities already linked keep signing in. Every account created today has
  a password, so OAuth works only for links made before this release (#1150).
  **Operator action:** run the audit queries above for accounts that hold both.
- **Microsoft sign-in accepted any directory (GHSA-c27r-qq9m-jg54).** Microsoft sign-in
  was not restricted to one directory, and it reported guests of a directory with a
  verified address. It now requires `OAUTH2_AZURE_TENANT_ID` and
  admits only that directory. Guests of the directory are no longer reported with a
  verified address, so an unlinked guest is refused and a linked one keeps signing
  in (#1153). The ID token is then checked (tenant, issuer, audience, expiry, object
  ID), the Graph user must be the one the token names, and an address is trusted
  only on a verified domain of the directory. The stored subject is unchanged, so
  existing links keep working (#1154).
  **Operator actions:** set the variable; review Microsoft links with the query above.
- **A password alone no longer opens routes behind the second factor (#944).** The
  token issued after a correct password, which is meant only for the MFA challenge,
  and the MFA enrolment token were accepted by every protected route. Protected
  routes now refuse any token that is not a full access token; the enrolment routes
  check the type themselves.
- **Duplicate sign-up says so, and alerts the owner (#686).** `POST /auth/register`
  with an address that already has an account still answers 409, now limited to 5
  attempts per address per hour (then 429 `REGISTER_RATE_LIMITED`). The owner gets a
  FR/EN e-mail, at most once per 24 h, with sign-in and reset links and no password.
  Every attempt is audited. The sign-up screen offers "Sign in with this address"
  and "Forgot password?". The username is checked before the address, so a taken
  username reveals nothing about the address (D-073).
- **Addresses are hashed with a server key (#879, D-065).** The hash used in the auth
  audit trail, the Redis keys of the sign-in and sign-up limits and the reset limiter
  is an HMAC under `AUDIT_HASH_KEY`. Migration 0079 redacts the old plain hashes in
  `auth_audit_logs` and deletes expired reset requests; it cannot be undone (D-074).
- **A locked address no longer locks out its owner's usual browser (#879, D-064).** A
  sign-in that ends in a full session plants a signed `__Secure-or_trusted_device`
  cookie (HttpOnly, 90 days). On a locked address, that browser gets its own budget
  (5 failures per 15 min, 20 per hour across the account's devices); an unknown
  browser stays locked. The cookie is revoked with the sessions, and only while the
  account still trusts it (#1118). `DEVICE_COOKIE_KEY` is optional, derived from
  `AUDIT_HASH_KEY` when unset; `DEVICE_COOKIE_PREVIOUS_KEY` handles rotation. When
  set, each needs 32 characters or more in production.
- **Sign-out really ends the session (#1061, #727, #1059, #1060).** Browser logout
  revokes the session named by the access token, so a copy of its refresh token stops
  working. "Sign out other devices" keeps the caller's session, refuses a caller whose
  session was already signed out, and mints no session of its own: a token without a
  session identifier is signed out everywhere and told to sign in again, for the
  15 minutes after the upgrade.
- **Personal access tokens can no longer mint a session (#1123).**
  `POST /auth/switch-org` and `POST /auth/password/change` answer 403 to a personal
  access token.
- **API responses are no longer cacheable (#1124).** Every API response, including
  the organization logo and user avatars, carries `Cache-Control: no-store`. A CDN or
  reverse-proxy cache in front of the API stops caching them.
- **The MFA key stays out of the Helm Deployment (#1057).** `MFA_ENCRYPTION_KEY` is
  read from the `openrisk-secrets` Secret instead of a literal in the Deployment.
- **Replicas on different secret keys are detected (#1063).** Each replica publishes
  a non-reversible fingerprint of its keys and logs, and sets a metric, when they
  differ.
- **Dependencies (#1102, #1141).** `klauspost/compress` 1.18.7 (CVE-2026-63209),
  `follow-redirects` 1.16.1 (CVE-2026-111755, CVE-2026-111756) and `zod` 4.6.6
  (CVE-2023-54404).

### Added
- **Entitlement levels are enforced (#613).** `RequireLevel` tells depths apart.
  `GET /risks/:id/financial` takes `basic` and serves the closed-form figures without
  the simulation; the simulation and financial dashboards need Pro. No shipped plan
  grants `basic`, so Free still gets 402.
- **Notice e-mails queue in an outbox, grouped per item (#997).** Each e-mail is
  stored and sent by a worker on every replica, retried for about six hours, then
  marked failed and kept for a month; none is dropped once queued. The worker runs
  when an SMTP transport is configured. Later
  notices on the same item within the window join one digest that ends on the item's
  current state. `GET/PUT /api/v1/notifications/email-policy` and Settings >
  Notifications set the window (15, 30, 60, 240 or 1440 min; default 60).
- **Risk Timeline names the real author (#793).** Each change shows who made it,
  including the `score-engine` job; the tab reads the audit trail alone.
- **A DAST gate (#649).** A workflow scans the booted backend with OWASP ZAP and fails
  when any rule listed in `.zap/rules.tsv` fires.
- **A licence gate (#457, #774).** Every npm tree and Go module is checked against
  `security/license-policy.yaml`; the build fails on a licence outside it.
- **An API contract gate (#814, #1120).** `docs/openapi.yaml` is linted, the frontend
  types must match it, and a registered route missing from it fails the build.
  Every `/auth` route is now documented (22 added); 310 routes remain on a frozen
  baseline.

### Changed
- **Sign-in page and sign-up screen explain refusals (#1150, #686).**
- **The live stream renews an expired session (#701).** The stream refreshes once and
  reconnects, or sends the user to sign-in if refused.
- **The risk drawer handles Escape and focus (#793).** Escape closes the top layer;
  focus enters the drawer. Chip contrast now clears 4.5:1.
- **SSO is sold on no plan, and the docs say SAML is off (#1159, #1148).** SAML
  refuses every request since #866, so the plan matrix, `docs/PRICING.md`, the
  self-hosting table and the billing panel no longer list SSO. It returns with #1045.

### Fixed
- **An automation rule created disabled is stored disabled.** A draft or an adopted
  template was stored active and fired (#783, kept by #1159).
- **Clearing a mitigation's owner, assignee, reviewer or due date works (#1104).**
  `PATCH /mitigations/:id` with `null` answered 200 and kept the value. An invalid
  date is a 400; a plan of another organization is a 404; moving a date restarts the
  D-7 and D-1 reminders.
- **`POST /users` works and keeps the role on the membership (#590).** It answered
  404 "Role not found"; `role` is `admin` or `user` with an optional `business_role`.
- **Settings > Sessions marks this device and lists live sessions once (#727).**

### Internal
- CI repairs and pins (#818), a restored build after a bad merge (#1115), Helm
  required-secret checks (#1132), the e2e rate-limit switch (#588), decision records
  and ADR 0007, and the `react-leaflet` removal (#457).

### Honest remainders
- The hosted plan gates of #783 (PR #1131) were merged during this cycle and are
  reverted by #1159 (PR #1160) before this release: until #612 lands, they would
  have capped self-hosted installs. #783 is reopened and re-lands after #612.
- #1151: OAuth-only accounts do not exist yet, so OAuth sign-in has no path for new
  users.
- Some advertised plan depths are still not enforced (`knownUnenforced` in
  `backend/pkg/entitlements/pricing_enforcement_test.go`).
- Migration 0079 cannot be undone; rolling back leaves the data as it is.
- No Prometheus alert rule on `openrisk_key_fingerprint_mismatch`.
- With Redis down, the sign-up budget and its alert apply per replica.
- Clearing a mitigation slot sends no notice to the person removed.
- The four direct e-mail paths (scan-complete, risk-review, evidence-expiry,
  acceptance-expiry) are outside the outbox (#1053).
- The server's 10 s write timeout cuts the live stream before its first keepalive;
  the client reconnects it about every 70 s (#962).
- 310 routes are still undocumented in `docs/openapi.yaml` (epic #1121).

## [1.1.0-rc.7] - 2026-10-20

> **Security release: fixes GHSA-6m8w-33j5-ff68, a cross-organisation role change.**
>
> A large release candidate: a run of authentication and session hardening, the
> October 2026 console redesign, e-mail work notices, dated risk acceptances and
> vulnerabilities found from the agent's package inventory. Several changes alter
> how an existing install boots or signs people in, so read the operator actions
> before upgrading.
>
> **Operator actions**
> - Docker Compose refuses to start until `DB_PASSWORD` (and the other passwords the
>   compose files used to default) is set. `.env.example` no longer ships one (#485).
> - With `INITIAL_ADMIN_PASSWORD` unset, the first boot now writes a generated admin
>   password to `INITIAL_ADMIN_PASSWORD_FILE` (default `secrets/initial_admin_password`)
>   and stops if it cannot. An instance still accepting the old published default
>   password logs a `SECURITY WARNING` at every boot: change that password (#485).
> - `JWT_SECRET` and the chart's `secrets.inline.jwtSecret` are no longer read; you
>   can drop them. The RSA key pair is what the backend needs (#789).
> - Accounts whose password is still stored in the first-release SHA-256 format can
>   no longer sign in and must use "Forgot password?". The
>   `openrisk_password_hash_accounts` metric counts them. Argon2id cost is set with
>   `ARGON2ID_MEMORY_KIB`, `ARGON2ID_TIME`, `ARGON2ID_PARALLELISM` and
>   `ARGON2ID_MAX_CONCURRENT`; the server refuses to start on a value below its floor.
>   The Helm chart raises the API limits to `1000m / 1Gi` (#484).
> - SAML sign-in is turned off (#866).
> - Every install now runs the SQL migrations at boot, Docker Compose included (#1001).
>   Members who still held the universal pre-#240 MFA backup codes lose them and are
>   told by e-mail. Rolling back to an earlier image needs the `migrate force` step in
>   `docs/runbooks/migrations.md` (#349).
> - A stored GCP scanner credential that is not a service-account key now fails on the
>   next scan (#957).
> - Building from source needs Go 1.26 (#979).
> - Agents need osquery and a rebuilt binary to report their package inventory. Package
>   versions are then looked up at OSV and NVD, on by default for each organization;
>   it can be switched off in Settings (#910).

### Security
- **An organisation's administrator could change another organisation's roles
  (GHSA-6m8w-33j5-ff68).** The `/api/v1/rbac/roles/:role_id` routes checked that
  the caller administers their own organisation, then read and changed the role
  by its ID alone. Anyone holding the UUID of another organisation's custom role
  could read it, rename or deactivate it, and add or remove its permissions. The
  same routes also let any organisation change the predefined roles (Admin,
  Manager, Analyst, Viewer) that every organisation shares. Every role-specific
  read and write is now bound to the caller's organisation:
  - another organisation's role answers 404, the same as a missing role;
  - changing a predefined role answers 403;
  - a session with no organisation answers 401.

  Along the way:
  - `GET` and `PATCH` on a single role work again; they answered 404.
  - `PATCH` writes only the fields it is sent, so `is_active` can be set back to
    false.
  - A role that users still hold cannot be deactivated (409).

  **Operator action:** permissions added to a predefined role through this hole
  before the upgrade are not removed by it. Compare `role_permissions` for the
  four predefined roles against the seeded baseline. Reported by Sithum Shihara.
- **A revoked token family can no longer leave one token behind (#775).** When
  two requests refreshed the same single-use token at once, the loser detected
  the reuse and deleted the family, but the winner's brand-new token was written
  after that sweep and survived it. The lineage was reported as revoked while a
  usable refresh token stayed in the database. The rotation now re-checks, after
  storing the new token, that the row it consumed is still there; if the family
  was swept meanwhile, it drops what it issued and answers reuse. When a
  revocation is warranted, nothing of the lineage survives it — and the entry
  below decides when it is warranted.
- **A concurrent refresh no longer signs the user out (#777).** Reuse detection
  read "this token was already rotated" as proof of theft, so two browser tabs
  refreshing together, or a retry after a timeout, killed the whole session. A
  token rotated less than 10 seconds ago is now served the token that first
  rotation already issued — the same one, so a session still has exactly one
  live refresh token and the lineage cannot fork. Past that window, when the
  device fingerprints disagree, or once the chain has moved past that step,
  reuse detection is unchanged and still revokes the whole family.
- **Revocations hold on PostgreSQL too (#725).** A refresh could store its successor
  while a revocation's `DELETE` was still running and keep it. Revoking a family, all
  of a user's sessions, or a member's sessions in one organization now repeats the
  delete until a pass finds nothing. The refresh path is unchanged.
- **No more default credentials (#485).** The first boot no longer seeds a published
  default admin password, a Helm install included; the compose files no longer carry
  default database, Redis or Grafana passwords; and the guides stop showing them. See
  the operator actions above.
- **A disclosure policy (#485).** `SECURITY.md` is rewritten: GitHub private reporting
  and `security@opendefender.io`, response targets, coordinated disclosure, safe
  harbour, supported versions, and what is and is not in place today.
- **The second factor can no longer be guessed (#689).** An MFA challenge token allows
  five attempts and is then revoked; ten failures in fifteen minutes lock the account
  for fifteen minutes (`429 MFA_LOCKED`) and the owner gets one e-mail; the route has
  its own per-address limit. Logout now also revokes the access token, not only the
  refresh token.
- **A TOTP code is accepted only once (#849)**, wherever a code is checked: sign-in,
  enrolment, turning MFA off and the step-up gate. A replayed code gets the same answer
  as a wrong one. The code that finishes enrolment cannot be reused to sign in.
- **Turning MFA off requires the password (#754).** Accounts that sign in through an
  identity provider confirm with a current TOTP code instead. Attempts are limited to
  five per fifteen minutes, roles that must keep MFA are refused, and every attempt is
  audited. The owner is told by e-mail and in the app.
- **Sign-in throttling that stops locking out the wrong people (#688).** Sign-in,
  sign-up, password reset, the password-strength meter and re-authentication each have
  their own limit, so typing on the sign-up screen no longer blocks signing in. A 429
  says how long to wait. Ten failed sign-ins on one address lock it for fifteen minutes,
  ended early by a password reset. Unknown and disabled addresses cost the same work as
  a wrong password, and the e-mail lookup ignores case.
- **OAuth sign-in is bound to the browser that started it (#295).** The state now
  travels in an HttpOnly `or_oauth_state` cookie, so an attacker's callback link can no
  longer sign a victim in to the attacker's account.
- **SSO sign-in no longer prints tokens on a page (#803).** A successful Google, GitHub
  or Entra sign-in used to end on a page of raw JSON holding both tokens. It now sets
  the session in HttpOnly cookies, as password sign-in does, and lands in the app. The
  return-address check now refuses control characters and backslashes anywhere.
- **SAML sign-in is turned off until assertions are verified (#866).** The login and
  ACS endpoints redirect to `/login?error=provider_not_configured&provider=saml2` and
  create no user and no session. The code that accepted unsigned assertions is removed.
  SAML had never been proven end to end.
- **An organization can no longer lock someone out of another one (#807).** The
  unused `PATCH /users/:id/status`, `PATCH /users/:id/role` and `DELETE /users/:id`
  routes are removed. If a person's default organization withdraws their access, sign-in
  now falls back to another organization where they are still an active member.
- **Withdrawing access ends sessions only in the organization that acted (#831).**
  Changing a member's role or deactivating them used to sign the person out of every
  organization they belong to.
- **`/teams` is authorized from the session's organization role (#830)**, not the
  global account role. Adding a member requires an active membership in the caller's
  organization, and deleting a team is one transaction.
- **The audit log records the real client address (#877).** It used to store the raw
  `X-Forwarded-For` header, which any client could set; it now trusts that header only
  from a configured proxy.
- Organization exports are written with mode `0600` (#957).
- Dependency upgrades: `google.golang.org/grpc` 1.83.2 and `golang.org/x/crypto`
  0.55.0 (#804); axios 1.20.0, Go 1.26.9 and `golang.org/x/net` 0.60.0 (#979). The
  published images move to alpine 3.24, and the self-host frontend to nginx 1.30
  (#487).

### Added
- **The October 2026 console redesign (#899).** Ten screens move onto the new layout:
  - the shell: sidebar with badges for action items, open KEV flaws, open incidents
    and pending invitations, a new header, notifications panel and command palette
    (#900);
  - the dashboard, one layout for every member, with a twelve-month score history
    (`GET /score/history`, daily snapshots) and the business role choosing the
    counters and priorities (#901);
  - the Action Center, grouped by deadline, with a tick that finishes the work after
    a 5-second undo, and new categories for vulnerability deadlines, vendor follow-ups
    and plans in review. Every finding now gets a remediation deadline by severity,
    at most 14 days for a KEV flaw. Organization admins and owners see every category
    (#902);
  - the executive view, a one-page committee summary where a pending approval can be
    deferred to the next committee (#903);
  - financial quantification, with the loss-exceedance curve, mitigation payback, a
    3-year ROSI and a risk appetite admins can set (#904);
  - the Activity journal, one sentence per entry, filtered by domain (#905);
  - the asset inventory, with open vulnerabilities and KEV per asset and a
    "Lancer une découverte" button that starts a real scan (#906), and an exposure
    analysis in the asset drawer (#937);
  - the topology, with paths from internet-exposed assets to critical ones and a list
    view for keyboard and screen-reader users (#907);
  - the vendor register, as a list beside a vendor profile (#908);
  - the vulnerability queue, with a real MTTR on criticals and SLA breaches (#909);
  - Threat Intel, listing only the NVD, KEV and ATT&CK entries that touch the
    organization's own assets, with an explained relevance score that never feeds the
    Score Engine, and a per-organization "Non pertinent" (#911).
- **Vulnerabilities from the agent's package inventory (#910).** The agent reports
  the packages installed on its host; the backend checks them against OSV and NVD,
  files the findings on the matching asset and closes a finding when a later
  inventory shows a fixed version. "Lancer un scan" on the queue triggers it, and the
  asset drawer lists the installed software. An agent can report only its own host.
- **Work notices by e-mail (#757).** Assignments, D-7 and D-1 deadline reminders, a
  single overdue reminder, plan validation and every change to a risk's state now
  reach people by e-mail as well as in the bell, in their language and within their
  notification preferences. `/health` reports whether e-mail is `smtp`, `log` or
  `disabled`.
- **Residual-risk acceptances expire (#811).** Accepting a risk records an end date
  (12 months by default, capped by an organization maximum), an approver and the
  approval behind it. The owner and approver are reminded at D-30 and D-7; at the end
  date the risk goes back to `assessed` and appears in the Action Center. Renewal needs
  a new approval. A risk can no longer be made accepted through creation, CSV import,
  bulk status change or `PATCH`. There is no screen yet to pick the end date, renew or
  set the policy; the API supports it.
- **Score working and a trail that verifies on PostgreSQL (#486).** A risk's Score tab
  shows how its score was produced, who set each term and when, and whether each
  journal entry is intact. The tamper-evident trail now verifies on PostgreSQL for new
  entries, and records who acted (user, service token or job). Entries sealed on
  PostgreSQL before this release still fail verification.
- **CSV import of risks and assets (#755, #861).** `POST /risks/import` was never
  mounted and reported success on zero rows. Both imports now validate every row,
  report each error with its line and column, and write all or nothing. A risk file can
  link assets by name; files on the old 1–5 scale are refused with a conversion message.
- **Ownership transfer (#302).** `POST /risks/:id/transfer-owner`, and the same for
  mitigations and incidents, audit the previous and new owner and notify the new one.
  No screen calls them yet.
- **Release verification (#487).** The release workflow is set to attach CycloneDX
  SBOMs and a `SHA256SUMS` file, push a versioned image and publish nothing while the
  dependency gate fails. `SECURITY.md` explains how to verify a release.

### Changed
- **One security score (#287).** Every surface reads the same score. An organization
  with no risk and no applicable control shows "non mesuré" instead of 0/100, and a
  failed request shows "indisponible". A factor with no data behind it no longer counts
  as perfect, so organizations with risks but no vulnerability data see their score rise
  a little (score model 2.2).
- **Motion across the console (#751).** Reduced motion now also stops script-driven
  animation; menus, dialogs and drawers share the motion tokens; modals and drawers
  animate on close; the bell shows the real unread count; the notification panel closes
  on Escape and returns focus; toasts use the theme and stay until dismissed when they
  carry an action; MFA enrolment submits when the last digit is typed.
- **One keyboard-accessible select (#935)**, used for member roles, the scan schedule,
  the display currency and the simulator, with type-ahead and accent-insensitive search.
- **A lighter first load (#966, #858).** The initial bundle drops from 223.6 KB to
  161.5 KB gzipped: rarely used icons, panels and screens load on first use, and the
  French strings arrive with the screen that uses them. English readers download the
  English catalogue after the entry.
- The case-insensitive account lookup is indexed (#876).
- The README lists only what ships today; unshipped modules move to a labelled roadmap,
  and vendor risk management, which does ship, is listed (#483).

### Fixed
- **Risk scores include asset criticality from the first save (#792).** Creating or
  updating a risk stored `Probability × Impact` and left asset criticality to a
  background worker. Both now score through the Score Engine with the linked assets, in
  one transaction. A risk with no asset uses a neutral 1.0 everywhere.
- **API tokens from Settings work (#782).** They were kept in memory, lost on restart
  and never checked. Tokens are now stored, authenticate requests, act only in the
  organization they were created in, and are copied correctly.
- **An unfinished MFA enrolment can start over (#889, #714).** A member whose role
  requires MFA and who once left enrolment unfinished could never sign in again.
  Enrolment is now one transaction, and an unexpected error answers with a generic
  message instead of database text.
- **The sign-in screen explains MFA refusals (#872).** After too many codes it returns
  to the password form or says how long to wait, instead of "incorrect code" or a
  silent reload.
- An SSO account's Settings shows that its password lives at the identity provider,
  instead of a form that could only fail (#850).
- An account created with `POST /users` can sign in (#870).
- Owners and admins can edit the risk weights again (#867).
- Reloading or opening a link to `/assets` no longer answers 403 behind nginx (#758).
- Migration 0060's `mfa_policies` constraints were never applied on a booted server;
  they are now added, and a runbook covers the upgrade and rollback (#349).
- Approval deferrals are saved (#903); incidents in progress appear in the Action
  Center (#902); the Activity filter by type is applied by the database (#905);
  Cmd/Ctrl+K opens the palette the first time (#900).
- The accent swatches in Settings show the colour the accent will actually be (#627).

### Removed
- The unreachable HS256 authentication stack and `JWT_SECRET` (#789, #293).
- The legacy in-memory API token service (#782).
- The `cyber_score` field of `/analytics/executive` and its second score formula (#287).
- The five persona dashboards and the dashboard's period control (#901); the P10/P50/P90
  band, 5-year projection and by-criticality card of the financial page, which the
  loss-exceedance curve supersedes (#904).

### Internal
- Agent tooling, CI repairs and retired checks, test hardening, decision records and
  ADR 0005; regressions introduced and fixed between rc.6 and rc.7 are not listed.

### Added after the notes were drafted
These two PRs merged just before the tag, and are part of 1.1.0-rc.7.

- **The Helm chart can now run a backend and a frontend on a current cluster (#1022).**
  Four defects stopped the chart from running a backend, each hiding the next:
  - capabilities were declared at pod level, so the API server refused the Deployments;
  - no RSA keys were mounted;
  - the uploads directory was not writable;
  - the probes targeted the wrong path.

  The frontend no longer hides nginx's `mime.types`, and it runs as uid 1000. HPAs render only when autoscaling is on. PDBs no longer block a node drain on a single replica. A kind-based workflow installs, upgrades and checks the chart.

  **Operator actions:**
  - Provide the RSA key pair, with `--set-file secrets.inline.rsaPrivateKey=…` or `secrets.rsa.existingSecret`.
  - Uploads now live on a `backend-uploads` PVC, which defaults to `ReadWriteMany`. The chart refuses `ReadWriteOnce` with more than one replica or with autoscaling.
- **Trends and financial figures no longer show zeros or reference amounts as if they were data (#756).**
  - **Trends:** a day with no risk is a gap, not a score of 0. Below two dated points, a trend answers `insufficient_data`.
  - **Financial pages:** when no risk has its own loss figures, the financial page, the executive dashboard and the executive counters say so. They no longer show the reference model's amounts as the organisation's exposure.
  - No amount, formula or score changed.

## [1.1.0-rc.6] - 2026-09-23

> A security release. Both fixes below change how an existing scan config
> behaves, so read the operator actions before upgrading.

### Security
- **SSRF through discovery connectors — GHSA-98hp-4h7m-v45m, high (#750).** The
  Kubernetes, Docker, VMware, Active Directory, GitHub and GitLab connectors run
  inside the backend and connected to whatever address a scan config named:
  loopback, the cluster network, cloud metadata, or the host's Docker socket. They
  now go through the same outbound guard as integrations. The address is checked
  when the config is saved and again when each connection opens.
  **Action for operators:** a scan config aimed at a private address fails until
  its range is added to `OUTBOUND_ALLOWED_CIDRS`. Docker configs that use a unix
  socket need `SCANNER_DOCKER_SOCKET_ENABLED=true`. Active Directory accepts only
  `ldap://` and `ldaps://`. Kubernetes, vCenter, GitHub and GitLab endpoints must
  use https. These connections no longer go through `HTTP(S)_PROXY` (see
  `docs/SELF_HOSTING.md`).
- **Kubernetes scans no longer skip TLS verification on their own (#770).** A
  Kubernetes scan config with no `ca_cert` connected to the cluster's API server
  with verification disabled, and sent the tenant's ServiceAccount token over
  that connection. Verification is now on by default, and skipping it takes the
  explicit credential `insecure: "true"`, the same opt-in the vCenter connector
  requires.
  **Action for operators:** a self-signed cluster scanned without a `ca_cert`
  now fails with a certificate error until you supply the cluster's CA in
  `ca_cert` (preferred) or set `insecure` to `true` on that scan config.

## [1.1.0-rc.5] - 2026-09-21

> Supersedes `v1.1.0-rc.4`, which was tagged but never published: the release
> workflow failed to build the frontend, because a conflict resolution in the
> organization-switcher merge (#734) had dropped an import from the sidebar
> (#746). The tag `v1.1.0-rc.4` is left in place with no release attached — a
> pushed tag is never moved or deleted (see [docs/VERSIONING.md](docs/VERSIONING.md) §4).
> Everything listed under `[1.1.0-rc.4]` below ships in this release, including
> the fix for [GHSA-cjh4-89ww-2jpr](https://github.com/opendefender/OpenRisk/security/advisories/GHSA-cjh4-89ww-2jpr).
> The full list of changes since `v1.1.0-rc.3` is in
> [CHANGELOG.md](https://github.com/opendefender/OpenRisk/blob/v1.1.0-rc.5/CHANGELOG.md).

### Security
- **SSRF through integration URLs — GHSA-cjh4-89ww-2jpr, high (#743).** Scanner
  live-pull, Jira / ServiceNow ticketing and `POST /integrations/:id/test` could be
  pointed at loopback, private networks or cloud metadata, and could send stored
  credentials to another host. Outbound requests to tenant-configured URLs now only
  reach public https addresses, and credentials must be re-entered when `base_url`
  changes host.
  **Action for operators:** integrations whose `base_url` is `http://` or a private
  address stop working until fixed. Tools on your own network can be opened with
  `OUTBOUND_ALLOWED_CIDRS` (see `docs/SELF_HOSTING.md`); these requests no longer use
  `HTTP(S)_PROXY`.

### Added
- Change your password while signed in, from the settings screen. Your other devices
  are signed out and this one stays signed in; accounts that sign in through an
  identity provider are sent to it (#726, #720).

### Fixed
- The frontend builds again: the sidebar's "My profile" icon import was restored, and
  so were the organization's branded name and logo in the sidebar, which the #734 merge
  had replaced with the login name and initials (#747, #746).
- Every table production code uses is checked against the tables startup builds; the
  marketplace routes, whose tables are never built and which answered 500, are no
  longer mounted (#711, #707).
- The release workflow builds the frontend on Node 20, which Vite 7 requires (#748).

## [1.1.0-rc.4] - 2026-09-21

> Ships the fix for [GHSA-cjh4-89ww-2jpr](https://github.com/opendefender/OpenRisk/security/advisories/GHSA-cjh4-89ww-2jpr)
> to self-hosted operators, together with everything merged since `v1.1.0-rc.3`.
> Still a release candidate: the release trains that follow Wave 0 remain open.

### Security
- **SSRF through integration URLs — GHSA-cjh4-89ww-2jpr, high (#743, #573).** Scanner
  live-pull, Jira / ServiceNow ticketing and `POST /integrations/:id/test` fetched the
  tenant-configured `base_url` with no restriction, and echoed the remote response back
  through `last_pull_error`, ticket errors and the test endpoint. Changing only
  `base_url` also sent the stored API credentials to the new host. Outbound requests
  now go through `pkg/netguard`: https only; loopback, private, link-local (cloud
  metadata), CGNAT, reserved and IPv4-embedding IPv6 ranges refused when the URL is
  saved and again at connect time; redirects stay on the original host. Stored
  credentials must be re-entered when `base_url` moves to another host, and remote
  bodies are no longer echoed.
  **Action for operators:** integrations whose `base_url` is `http://` or a private
  address stop working until fixed. Tools on your own network can be opened with
  `OUTBOUND_ALLOWED_CIDRS` (see `docs/SELF_HOSTING.md`); these requests no longer use
  `HTTP(S)_PROXY`.
- `audit_logs` scoped to the acting organisation — a P0 cross-tenant read (#534).
- Audit of the 92 protected routes that had no permission guard; 17 were wrong (#577).
- Isolation assessment of the 97 pending collection routes (#533).
- Live permission-denial test matrix over all 52 guards, with a route ratchet (#530).
- Session revocation enforced on live streams (#526); no session for a disabled or
  deleted account (#525); MFA sign-in carries the current business role (#523).

### Added
- **Third-party risk (TPRM v1):** vendor register and the vendor → asset → risk chain on
  Business and Enterprise (#676), questionnaire templates, assessments and a public
  token link for vendors (#677, #682), J-7 / J-3 / J-1 reminders (#679). ADR 0004 (#675).
- **Onboarding tunnel:** posture reveal and recognition (#628), residual score from
  control coverage and a starter catalogue (#625), versioned Aha metric (#622), theme and
  language switch inside the tunnel (#667).
- **Organisation and profile:** editable organisation profile and regional settings
  (#721), organisation logo and accent for every member (#723), self-service profile,
  preferences and avatar (#722), switching between organisations (#734).
- **Action Center:** aggregation API (#431) and the `/action-center` page (#434, #436).
- Server-side saved table views that a tenant can share (#584); governed bulk
  operations for risks, vulnerabilities and assets (#585, #586, #603).
- Polymorphic entity contract, universal drawer and global timeline (#414).
- Locale registry, CLDR pluralisation and locale-aware formatting (#604).
- Tenant-safe response caching replacing the passthrough (#531).
- One-command self-host: first admin and generated entitlement table (#610).
- Design system: canonical token contract and theme foundation (#407, #423), form
  primitives, Spinner, AlertDialog, Popover, Menu, Command, OtpField, Empty, TagInput,
  RiskMatrix (#465–#477, #497, #642), in-house chart layer replacing Recharts (#498),
  scoped SVG entry motion (#515).
- Deferrable MFA enrolment before the Aha moment (#334).

### Changed
- Frontend migrated to Tailwind v4 (#449); Prettier adopted (#506); initial bundle
  reduced from 245.8 KB to 179.7 KB (#466).
- Licence references aligned on AGPL-3.0-only with a CLA and DCO check (#448, #516);
  `frontend/design-system/` and `frontend/src/shared/ds/` relicensed to Apache-2.0 (#456).
- Navigation regrouped into the five ratified intentions (#705).
- Lint, test, build, performance-budget and E2E gates made blocking in CI (#500, #469,
  #661).
- The Helm chart exposes `OUTBOUND_ALLOWED_CIDRS` (#743).

### Fixed
- Auth: session refresh when the access cookie has expired (#692); registration is
  atomic and duplicates nothing (#694); pasted one-time codes accepted (#478).
- Onboarding: the tunnel completes from its last step (#693), keeps one state per
  organisation (#736), stops its load-failure remount loop (#697), and five defects found
  by walking it (#633, #635, #644, #717).
- Transactions: mitigation creation (#518), risk bulk actions (#585), mitigation
  sub-actions built at startup and scoped to the tenant (#708).
- RBAC and UI truthfulness: the sidebar shows the real plan and role (#698, #699),
  read-only members no longer get create controls the server refuses (#740), every
  business role can hold the realtime stream (#742), `events:read` in the permission
  catalogue (#618), notifications open their subject (#733), `/threat-intel` redirect
  (#738).
- Infrastructure: `docker-up` starts a stack you can sign up to (#648); the backend cache
  reaches Redis in Docker (#729); no `record not found` error logs from a healthy backend
  (#617).
- Accessibility: unnamed selects and unreachable scroll regions (#646), tint contrast
  pairs (#460).
- Pending invitations counted against the caller's clock (#418).

### Deprecated
- Three legacy SSE endpoints now carry RFC 8594 `Deprecation`, `Sunset` and `Link` headers and are
  **removed in 1.2.0** (sunset **2026-12-02**) — see
  [docs/API_REFERENCE.md](docs/API_REFERENCE.md#deprecated-endpoints) and #527:
  - `GET /mitigations/events` → `GET /realtime/events?aggregates=mitigation`. This one matters:
    it accepts the access token as a **query parameter**, so the credential reaches access logs,
    proxy logs and browser history. The replacement uses the HttpOnly session cookie.
  - `GET /scanner/events` → `GET /scanner/jobs` (**polling**; the realtime hub has no `scan.*`
    events).
  - `GET /reports/{reportId}/progress` → `GET /reports/{reportId}` (**polling**; no `report.*`
    events).

  `GET /scanner/agent/stream` — the Agent's own job channel — is **not** deprecated.

### Removed
- `frontend/src/hooks/useSSE.ts`, a generic SSE hook with no consumers, superseded by
  `src/lib/realtime.ts`.

## [1.1.0-rc.3] - 2026-08-25

> Supersedes `v1.1.0-rc.2`, which was tagged but never published: the release
> workflow builds and tests from the tag, and three cache tests failed on a
> runner with no Redis alongside them. Those tests now skip when Redis is absent
> instead of reporting a missing dependency as a defect. The tag `v1.1.0-rc.2`
> is left in place — a pushed tag is never moved or deleted (see
> [docs/VERSIONING.md](docs/VERSIONING.md) §4) — and simply has no release
> attached to it.

### Milestone

**Wave 0 — "Audit & proof" is complete** (8/8 issues, W0-01 → W0-07). The wave did
not add product surface for its own sake: it established what is actually true
about the system and closed the gaps the audit found. Waves 1–8 remain open, so
this is a release candidate, not a GA.

### Added
- **W0-07 — Real-time event hub and stream contracts.** One authenticated,
  tenant-scoped SSE backbone (`GET /api/v1/realtime/events`) replacing three
  hand-rolled streams and two WebSocket clients that pointed at endpoints the
  backend never served. A versioned event envelope (id, version, tenant,
  aggregate, per-tenant sequence, correlation and causation ids) over a closed
  catalog of 25 canonical domain events across risks, assets, vulnerabilities,
  incidents, controls, assessments and mitigations. Events are appended to a
  durable per-tenant ordered log (`realtime_events`, migration `0059`) before
  delivery, so a reconnect replays from a cursor instead of refetching
  everything; a cursor older than the retained window gets an explicit resync
  rather than a silent partial replay. Delivery is **at-least-once** with
  server-minted ids and idempotent consumers — exactly-once is not claimed.
  Backpressure is real: bounded per-subscriber buffers, per-instance and
  per-tenant connection limits, and a coalescing resync instruction instead of
  blocking. Stream authorization is two-layered (`events:read` to hold a stream,
  then the read permission of each event's own aggregate to receive it). New
  permission `events:read`, 18 Prometheus series with no unbounded labels, and 8
  alert rules built around the hub's real failure mode — silence. The frontend
  gets one shared transport per tab with jittered backoff, a liveness watchdog,
  duplicate suppression, sequence-gap detection and tenant-switch teardown.
  See [docs/W0-07_REALTIME_EVENT_HUB.md](docs/W0-07_REALTIME_EVENT_HUB.md).
- **W0-04 — Real organization member management.** Inviting a colleague is now an
  invitation: a hashed, expiring, revocable token, instead of `POST /rbac/members`
  creating the account immediately and handing the administrator a temporary
  password to relay by hand. Membership gains an explicit lifecycle (status plus
  the timestamps that say when it changed), backfilled from the boolean that used
  to be the only signal (migration `0058`).
  See [docs/W0-04_ORGANIZATION_MEMBER_MANAGEMENT.md](docs/W0-04_ORGANIZATION_MEMBER_MANAGEMENT.md).
- **Financial risk quantification** (FAIR + Monte Carlo).
- **Open-core entitlements and billing**: a plan matrix enforced in the backend,
  with telemetry consent and a cancelable organization-erasure grace period.
- **Attack-surface module**, and **compliance evidence crosswalks + reporting**.

- **Guided onboarding to the Aha moment.** After signup (email + password only),
  the dashboard runs a 4-step action-driven checklist — create your first risk (the
  Aha), import a framework, invite a teammate, personalize your workspace — with a
  progress bar. Steps auto-tick from real data; the current step is emphasized so no
  one faces an empty dashboard; completion celebrates (reduced-motion-safe confetti).
  Post-Aha personalization (theme + accent) is an inline ghost edit. New
  `features/onboarding`; replaces the single dismissible banner. (UX-01/07/13/17/32.)
- The founder's latest UX guidelines are folded into the living rollout plan
  (`docs/UI_IA_ROLLOUT_PLAN.md`, section 1bis): a sequenced backlog of shared
  primitives (undoable delete, impact radiography, contextual hints, ProgressState,
  categorized notifications, keyboard shortcuts, time-travel, premium peek), each
  mapped to screens and priority — to apply UI_ELEVATION + IA_NAVIGATION screen by
  screen without regressing the healthy surface.
- **End-to-end test harness + UX audit (Gate 0).** A runnable Playwright workspace at
  the repo root (`package.json`, `playwright.config.ts`, `tests/e2e/`) that drives the
  real app: a deterministic seed (`scripts/seed-e2e.mjs` + `dev/fixtures/e2e-dataset.json`),
  API-minted `storageState` auth (no UI login except `auth.login.spec.ts`), and suites
  `smoke.routes` (every route in `App.tsx`/`navModel.ts`), `journey.newcomer`,
  `journey.settings`, `journey.rbac`, `a11y` (axe-core WCAG 2.1 AA) and a real risk
  `workflows` journey. **Local run: 95 passed / 0 failed / 19 fixme** (chromium +
  Mobile Chrome); 42 routes render (0 broken), time-to-value measured at 3.7 s. Broken
  flows are written and quarantined `test.fixme` with a bug id. E2E workflow rebuilt on
  v4/v5 actions (Node 20, PR-blocking chromium + Mobile Chrome, nightly firefox/webkit,
  route×status job summary); `ci.yml` gains a blocking `frontend-typecheck` job. Stable
  `data-testid`s added (attribute-only): `login-*`, `nav-*`, `app-main`, `settings-tab-*`.
  Deliverables: [docs/UX_CHARTER.md](docs/UX_CHARTER.md), [docs/UX_AUDIT_2026-07.md](docs/UX_AUDIT_2026-07.md),
  [docs/IA_NAVIGATION_PROPOSAL.md](docs/IA_NAVIGATION_PROPOSAL.md),
  [docs/UI_ELEVATION_PROPOSAL.md](docs/UI_ELEVATION_PROPOSAL.md) (+ 3 mockups),
  [docs/DOCS_INVENTORY.md](docs/DOCS_INVENTORY.md).
- **Single-source versioning.** The root `VERSION` file is the sole source of truth,
  propagated to the Go binary (via `-ldflags` → reported by `GET /api/v1/health`), the
  Helm chart (`version`/`appVersion`) and the frontend (`package.json`) through
  `make sync-version` / `make check-version`. Tag convention `vX.Y.Z[-rc.N]` (SemVer 2.0.0)
  with a tag-triggered release workflow that fails when the tag and `VERSION` diverge.
  See [docs/VERSIONING.md](docs/VERSIONING.md).
- **M4 — Official compliance report (PDF, 1-click).** New `GET /compliance/frameworks/{id}/report?locale=fr|en`
  streams a print-ready PDF for a framework: cover identity (organization, framework, date, requester),
  executive summary (compliance %, per-status breakdown, progress bar) and a paginated controls table
  (reference, name, colored status, evidence count, source citation). All data strictly tenant-scoped.
  Pure renderer in `backend/pkg/report` (fully unit-tested, no DB/HTTP), `GenerateComplianceReportUseCase`
  in the application layer, `CountEvidencesByFramework` repo method (single grouped query), and a
  "PDF report" button on the Compliance page (FR/EN). Serves the COBAC/BCEAO/ISO one-click statement goal.

- **Member invite** (`POST /rbac/members`, admin): provision a real tenant member
  (user + organization_member) with an org role and an optional business-role preset;
  returns a one-time temporary password. Frontend invite modal on `/settings/roles`.

### Changed
- **W0-06 — The home Security Command Center reads what it displays.** Home is a
  dispatcher over six persona dashboards plus an executive view, which is why the
  earlier cleanups had not finished the job. Every persona now reads real tenant
  data, `/stats` gains a period and one score instead of two, the inventory is
  counted in SQL rather than in the browser, and a rejected period is refused
  instead of being answered with a dashboard.
  See [docs/W0-06_SECURITY_COMMAND_CENTER.md](docs/W0-06_SECURITY_COMMAND_CENTER.md).
- **W0-02 — Release-line integrity.** `master` is established as the single
  trustworthy release line with zero branch divergence; the P1 operational risks
  found (hardcoded `latest` image tags, unlocked AutoMigrate on boot) are recorded
  in [docs/W0-02_RELEASE_LINE_INTEGRITY.md](docs/W0-02_RELEASE_LINE_INTEGRITY.md).

- **Navigation restructured into 5 GRC intentions** (founder-ratified UX proposal).
  The sidebar is regrouped by the user's intention, in the natural order of the work —
  **Piloter → Identifier → Évaluer → Traiter → Prouver** — plus a utility group
  (7 groups/~20 items → 5 intentions + utility, UX-16/UX-07). Infrastructure and Asset
  Universe are un-flagged as "soon" (both shipped); genuine placeholders (Leaderboard,
  Simulations) are withheld from the sidebar; fake count badges removed from
  Risks/Mitigations. `docs/IA_NAVIGATION_PROPOSAL.md` + `docs/UI_ELEVATION_PROPOSAL.md`
  ratified (accent default azure, density Confort, 4K master-detail); mockups polished.

- **UI elevation lot** (`feat/ia-nav-ui-elevation`): design tokens (motion, type
  scale, spacing, radii, elevation), a persisted density system (Confort default) with
  a header control, reusable `DataTable`/`EmptyState` primitives, and confetti
  micro-victories (UX-32). See `docs/UI_ELEVATION_PROPOSAL.md` §10.

### Fixed
- **The cache tests no longer fail a CI job that has no Redis.** Three of the
  four built a client against `localhost:6379` and then asserted on the result
  unconditionally, so an absent server was reported as a defect in the cache
  service. All four now ping first and skip with the reason — which is what the
  first test in the file had always intended. This is what blocked `v1.1.0-rc.2`
  from publishing.
- **UX bug registry — all 12 audit findings** (`fix/ux-audit-bug-registry`, atomic
  commits): **OR-BUG-001/009** registration is real (3 fields → account + org
  membership → auto-login → land; fake MFA façade removed); **OR-BUG-002** first-run
  onboarding card + personalized greeting; **OR-BUG-003** invite a member into the
  tenant (`InviteMemberUseCase` + `POST /rbac/members` + invite modal; live-proven:
  invite → member logs in with tenant + business role → RBAC governs them);
  **OR-BUG-004** Settings shows real session data (org/email/time zone) + honest
  placeholders for un-built areas, with persisted "Saved ✓" preference toggles;
  **OR-BUG-005** sidebar shows the real org name + real cyber score (was hardcoded
  72/"Banque Atlantique"); **OR-BUG-006** scan preview no longer retry-spams the
  console; **OR-BUG-008** auth rate limit relaxed 5/15min → 15/5min; **OR-BUG-010**
  plain-language glossary tooltips for CVE/KEV/EPSS/CVSS; **OR-BUG-011/012** WCAG 2.1
  AA — axe-core reports 0 serious/critical on the 6 key screens (labels + contrast
  fixed, a11y gate un-quarantined).

### Removed
- **W0-05 — Deceptive UI.** Fixtures, placeholders and dead-end actions removed
  across the app, with the audit and the disposition of every finding recorded in
  [docs/W0-05_DECEPTIVE_UI_AUDIT.md](docs/W0-05_DECEPTIVE_UI_AUDIT.md). Two dead
  WebSocket clients and the unrouted page that consumed them go with W0-07.

### Security
- **W0-03 — Authentication security baseline.** The identity surface — login,
  registration, MFA, OAuth2, SAML2, access tokens, refresh-token rotation,
  revocation, logout, sessions, recovery and tenant switching — is verified and
  hardened, with its actual state recorded rather than assumed. Refresh-token
  family rotation (migration `0057`), MFA backup codes moved to a CSPRNG, and
  HttpOnly cookie sessions with double-submit CSRF.
  See [docs/W0-03_AUTHENTICATION_SECURITY_BASELINE.md](docs/W0-03_AUTHENTICATION_SECURITY_BASELINE.md).
- **Tenant-isolation sweep**: every route audited against the tenant predicate,
  with regression probes for the leaks it found.
- The audit trail is made append-only (migration `0055`).

### Known limitations

- The real-time hub is an event log, **not a transactional outbox**: the row is
  appended after the business transaction commits, so a crash in that window
  loses the event. Survivable because the stream is never the source of truth and
  every client has a resync path.
- Stream authorization happens at connect, so a session revoked mid-stream keeps
  its stream until it ends (2 h ceiling) or the client reconnects.
- No load test was run against the real-time hub, so no capacity figure is
  claimed.

## [1.1.0-rc.1] - 2026-07-23

> Release-candidate hardening pass (branch `release/hardening-rc1`, stacked on
> `release/1.0-rc1`). Focus: reliability, security, multi-tenant isolation,
> performance and a green test suite — no new features.
>
> ⚠️ Versioning note: GitHub already carries `1.0.0`–`1.0.8` tags/releases that
> predate most of the current product. They do **not** reflect today's feature
> set. This RC proposes restarting the line at `1.1.0-rc.1`; the stale releases
> should be curated/relabelled (see `docs/RC_HARDENING_REPORT.md`).

### Security
- **Cross-tenant leak fixed** in bulk operations: `/bulk-operations` ran
  delete/update/export/assign filtered only by a user-supplied query with no
  `tenant_id` scope (a bulk delete could hit every tenant). Now tenant-scoped
  end-to-end with isolation tests. (Earlier RC also fixed the analytics/dashboard
  aggregation leak.)
- **Rate limiter is now Redis-backed** so brute-force protection on
  `/auth/login|register|refresh` holds across a horizontally-scaled deployment
  (was per-instance in-memory); degrades gracefully to in-memory if Redis is down.
- Legacy HS256 `/auth/legacy/*` login surface removed; default `admin123` seed
  refused in production (earlier RC).

### Performance
- **Route-based code splitting** (React.lazy): initial JS bundle 1.56 MB → ~651 kB.
- **Composite DB indexes** (migration 0039) on hot `(tenant_id, …)` access paths
  across risks/vulnerabilities/assets/compliance_controls/incidents/mitigations/audit_events.

### Fixed
- **Edit-Risk "Save" was broken in production**: the form declared `tags` as an
  array while the input produced a string, so Zod rejected every save. Fixed.
- Frontend test suite: 7 failing tests + 2 unloadable files → **43 passed / 0 failed**.
- `TestRiskCRUDFlow` green (sqlite DDL re-synced) — backend **36 pkg OK / 0 FAIL**.

### Accessibility
- Shared `Input` now associates `<label>`/`<input>` (screen readers + testability).

### RBAC
- Real per-route `PermissionRoute` guard wired from the shared nav permission map.

### Removed (dead code / duplicates)
- `ai_risk_predictor_service.go` (never wired), tenant-blind `risk_repo.go`,
  duplicate `components/CreateRiskModal.tsx`, dead `shared/fixtures.ts`, and two
  legacy Jest test files.

## [1.0.4] - 2025-01-02

### Added
- Analytics dashboard with real-time risk metrics
- Gamification system with badges and progress tracking
- Custom fields framework (5 field types supported)
- Bulk operations for risks and mitigations
- Advanced search and filtering capabilities
- Risk timeline view (audit trail)

### Improved
- Dashboard load time reduced by 40%
- Mobile responsive design across all pages
- API response times optimized
- Documentation structure reorganized

### Fixed
- API token expiration edge cases
- Search filter bugs with special characters
- Session handling on token refresh
- Mobile menu navigation issues

## [1.0.3] - 2024-12-15

### Added
- OAuth2/SAML2 SSO support (Google, GitHub, Azure AD)
- Role-Based Access Control (RBAC)
- API token management (create, revoke, rotate)
- Comprehensive audit logging

### Improved
- Authentication flow security
- Permission matrix granularity
- Database query optimization

### Fixed
- JWT token refresh bugs
- Permission check edge cases

## [1.0.2] - 2024-12-01

### Added
- Mitigation sub-actions (checklist items)
- Asset relationship management
- Risk scoring engine improvements

### Fixed
- Soft-delete cascade issues
- Asset linking bugs

## [1.0.1] - 2024-11-15

### Added
- Basic CRUD for risks, mitigations, assets
- Initial dashboard
- Documentation structure

## [1.0.0] - 2024-11-01

### Added
- Initial release
- Core risk management features
- React frontend + Go backend
- Docker Compose setup
- Basic authentication

---

[Unreleased]: https://github.com/opendefender/OpenRisk/compare/v1.1.0-rc.10...HEAD
[1.1.0-rc.10]: https://github.com/opendefender/OpenRisk/compare/v1.1.0-rc.9...v1.1.0-rc.10
[1.1.0-rc.9]: https://github.com/opendefender/OpenRisk/compare/v1.1.0-rc.8...v1.1.0-rc.9
[1.1.0-rc.8]: https://github.com/opendefender/OpenRisk/compare/v1.1.0-rc.7...v1.1.0-rc.8
[1.1.0-rc.7]: https://github.com/opendefender/OpenRisk/compare/v1.1.0-rc.6...v1.1.0-rc.7
[1.1.0-rc.6]: https://github.com/opendefender/OpenRisk/compare/v1.1.0-rc.5...v1.1.0-rc.6
[1.1.0-rc.5]: https://github.com/opendefender/OpenRisk/compare/v1.1.0-rc.4...v1.1.0-rc.5
[1.1.0-rc.4]: https://github.com/opendefender/OpenRisk/compare/v1.1.0-rc.3...v1.1.0-rc.4
[1.1.0-rc.3]: https://github.com/opendefender/OpenRisk/compare/v1.1.0-rc.1...v1.1.0-rc.3
[1.1.0-rc.1]: https://github.com/opendefender/OpenRisk/compare/v1.0.8...v1.1.0-rc.1
[1.0.4]: https://github.com/opendefender/OpenRisk/compare/v1.0.3...v1.0.4
[1.0.3]: https://github.com/opendefender/OpenRisk/compare/v1.0.2...v1.0.3
[1.0.2]: https://github.com/opendefender/OpenRisk/compare/v1.0.1...v1.0.2
[1.0.1]: https://github.com/opendefender/OpenRisk/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/opendefender/OpenRisk/releases/tag/v1.0.0
