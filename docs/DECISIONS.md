# OpenRisk — Owner Decision Register

Anything an agent may not decide alone lands here. `po-openrisk` consolidates,
recommends, and surfaces these in the daily brief. Run `/decide` to clear them.

## Open

### D-145-open — Licences and verification copies for proprietary standards (#1479) · raised 2026-12-12
**Raised by** — legal-counsel, #1479. Spends money, so it is the owner's call.

**Question** — Do we buy or ask for any of these? The catalogue ships under D-145 option B
either way. None of this blocks #1479.
1. **One single-user copy of ISO/IEC 27001:2022 (and 27002:2022)**, so a reviewer can run the
   D-145 6-word check on the ISO rewrite. Without it, the ISO catalogue stays `Review:
   unreviewed`. One copy is roughly a hundred-odd euros (AFNOR or ISO store). That is not a
   licence to redistribute.
2. **AICPA permission** to show the TSC criteria word for word (AICPA copyright permissions).
   It may carry a fee.
3. **ISO or national-body (AFNOR/NBN) licence** to show Annex A control text in the product.
   Commercial, likely a recurring fee.
4. **PCI SSC licence** (already open under D-057 option B).
5. **Counsel opinion** on shipping the full ordered set of 93 Annex A titles (EU database
   right / compilation). Low cost, recommended before the first enterprise sale in the EU.

**Recommendation** — 1 yes, it is cheap and lets the ISO review close. 5 yes. 2–4 not now:
option B serves customers, who bring their own copy of the standard. Revisit if auditors or
customers ask for the official text in the product. A cheaper route that needs no licence:
let a tenant paste text from its own licensed copy into its own controls.

**Cost of delay** — Low. Option B ships without any of these.

---

## Resolved

### D-157 — Self-hosted is free; paid modules come later, on the hosted offer (#781) · decided 2026-12-19
**Decided (owner, 2026-12-19)** — asked during #781.

**Question** — D-075 says self-hosted is "free, complete and fully AGPL, no commercial
module", and the site repeats it. Yet 88 backend files carry
`SPDX-License-Identifier: LicenseRef-OpenRisk-Commercial`, `LICENSING.md` lists them as
Enterprise Edition, and `LICENSE.commercial` §2(a) forbids their production use without a
paid agreement. Which statement is true?

**Choice** — The owner's words: start with a beta, the paid modules come later; self-hosted
is free, since the person clones it and runs it at home. So the site's "free and complete
self-hosted" promise stands, and paid modules are a later, hosted-side matter. One
exception, added by the owner: features that run on a third-party service paid for on the
hosted offer, such as the AI, do not come with that service. A self-hoster uses them only
with their own provider and their own API key. The site must say so next to each such
feature (C-008 already says "the AI advisor on the operator's own API key").

**Consequence** — The licence files contradict the owner's call: that is a product defect,
not a site defect. It needs its own issue to align `LICENSE.commercial`, `LICENSING.md` and
the 88 headers with free self-hosting: #1716. The mechanism (relicense to AGPL-3.0-only,
or keep the EE licence with a free self-hosted grant) is the owner's to pick on that issue: either one is
a public legal text. Until it lands, matrix row C-008 stays `PARTIAL` and names the conflict.

### D-156 — Site pricing: free hosted beta until a legal entity exists (#781) · decided 2026-12-19
**Decided (owner, 2026-12-19)** — asked during #781.

**Question** — `docs/PRICING.md` and the site's pricing data sold Pro at 49 €, Business at
149 €, a 14-day trial, 99.5 % / 99.9 % SLAs and Stripe/Notchpay/CinetPay payment, while the
15 December plan makes 18 January a free hosted beta with no legal entity before revenue.

**Options** — free beta, prices and SLAs off the site · keep prices as "planned", drop SLAs
and payment · leave the page as is.

**Choice** — Free beta. In the Claim Matrix the plans and prices are `PLANNED` (C-057) and
the trial, SLAs and payment providers are `ABSENT` (C-056, C-058, C-095). The site states
"free hosted beta + free self-hosted" until the entity exists. The plan gates in
`backend/pkg/entitlements/entitlements.go` stay as coded.

**Reason** — A published SLA or a paid trial is a commitment nobody can sign without an
entity. `docs/PRICING.md` still lists them: #1717.

### D-155 — golang-migrate is the only schema writer; the boot migrates before it serves (#1668) · decided 2026-12-18
**Decided (agent, 2026-12-18)** — #1668, [ADR 0017](adr/0017-schema-authority-and-boot-order.md).
Schema authority under D-089, so the owner can overturn it. Nothing changes until #1669,
#1670 and #1671 land, in that order.

**Question** — GORM AutoMigrate and golang-migrate both write the schema on every boot, and
the SQL history (0048 to 0093) cannot rebuild a database on its own: 77 of the 102 models in
`schemaModels()` have no live `CREATE TABLE`. Which one owns the schema, in what boot order,
and what becomes of `PrepareForAutoMigrate` and `ReconcileAtBoot`?

**Options**
- Q1: golang-migrate alone · AutoMigrate alone · both, policed by a diff harness · a
  declarative tool (Atlas, sqldef).
- Q2: no AutoMigrate anywhere · a dev-only switch, refused in production.
- Q3: backfill the missing tables after the head (0094+) · a baseline at 0047, below the chain.

**Choice**
- golang-migrate over `migrations/` is the only DDL writer in production. A new model ships
  with its migration; drops and renames follow the two-release rule.
- Boot: connect, `RunMigrations` (fail loud, DSN from `DATABASE_URL` or the `DB_*` variables,
  no skip branch), the dev switch, `controlchain.ReconcileAtBoot`, audit plugin, tenant guard
  (still fed by `schemaModels()`), seeds.
- `OPENRISK_DEV_AUTOMIGRATE`, off by default, runs AutoMigrate after the SQL layer with a
  warning; set while `IsProductionEnv()` is true, it stops the boot.
- `PrepareForAutoMigrate` and `EnsureEvidenceCustodyAppendOnly` leave the boot path; they
  stay, frozen, only as fixtures for upgrade tests until #1617. `ReconcileAtBoot` stays at
  boot (rows, not DDL), moved after the SQL layer, D-108 policy unchanged.
- The 77 tables listed in the ADR get a baseline at version 0047, so a fresh SQL-only
  database gets past 0048 (`ALTER TABLE audit_events`); residual drift goes in idempotent
  files from 0094. This overrides #1670's "numbered after the highest".

**Reason** — Only versioned SQL gives an operator a schema they can audit and roll back
(ISO 27001 A.8.32), carries triggers, CHECK constraints and partial indexes, and fits ADR
0011's "migrations run as the table owner". AutoMigrate alone cannot drop, version or
backfill; keeping both keeps the drift and the Go mirrors in `prepare.go`. A declarative
tool is a new dependency for what golang-migrate already does. Files after 0093 run too late
on an empty database; 0047 runs only where `schema_migrations` is below 48, so installs at 93
never see it.

### D-153: Evidence chain of custody: one append-only row per event, chained into the audit trail in the same transaction (#1450) · decided 2026-12-18
**Decided (2026-12-18)**, #1450. Design choices inside the issue's scope; the owner
can overturn any of them before the PR merges.

**Question**: How is custody recorded so that it cannot be rewritten unseen, and what does
an artefact's custody hold?

**Options**
- Q1: a custody table with its own hash per row, each row chained through an audit entry ·
  custody read from the audit trail alone · a second hash chain of its own.
- Q2: a download that cannot be recorded is served anyway · is refused.
- Q3: on organisation deletion the custody is erased · kept with the audit trail.

**Choice**
- One row per event in `evidence_custody_events` (`ingested`, `re_collected`, `accessed`,
  `integrity_alert`; `transferred` reserved for #489). Each row carries the SHA-256 of its
  canonical payload, and the id of an `audit_events` entry (action `evidence_custody`)
  written in the same transaction, whose `after.record_hash` holds the same hash. No
  second chain: the audit chain already orders and seals the entries.
- Ingest and re-collection are written inside the evidence repository's transaction.
  `accessed` fails closed: no byte is served unless it is recorded. `integrity_alert` is
  best effort, like the audit alert it accompanies.
- Append-only on Postgres by the audit trail's own trigger function and maintenance switch
  (0055), from migration 0093 and from a boot step for deployments that skip the SQL
  layer. The Go repository has no update or delete.
- Kept on organisation deletion, with the audit trail (owner, 2026-12-09, audit trail
  outlives the organisation). Rows hold ids, hashes and event types only.

**Reason**: A row hash alone can be recomputed by whoever edits the row; sealing it into
the hash-chained audit trail means an edit shows either at the row or as a break in the
chain at that entry's sequence. Reading custody from the audit trail alone would mix it
with every other audit event and give no row to point a regulator at. Serving an
unrecorded download would make the custody incomplete exactly when it matters.
### D-154: The product is renamed OpenDefender Risk; visible brand first, technical names after the launch · decided 2026-12-18
**Decided (owner, 2026-12-18)**: the product name is **OpenDefender Risk**. OpenDefender is
the parent brand, Risk is the product.

**Question**: Which name does the product carry at the 18 January launch, and how far does
the rename go before it?

**Options considered**
- **An invented name on its own .com** (Kalibra, Orvenna, Adinkra and others). Rejected by
  the owner: invented and mythological names do not read as a product from a large vendor.
- **One English word on its own domain.** Every short candidate checked (.com, then .app)
  was already registered.
- **Parent brand plus one word (chosen).** The pattern large vendors use for a suite. Nothing
  to buy: the product lives under the opendefender.io domain.

**What changes now**: everything a person reads: the logo (a tilted blue to violet ring,
`frontend/public/brand/`), the lockup with "OpenDefender" small above "Risk" bold, the
favicon, the page title, the product name in the interface copy (en and fr), the README and
its hero (`docs/brand/`). Copy reads the name from `frontend/src/shared/brand.ts`.

**What does not change before 18 January**: the Go module path
(`github.com/opendefender/openrisk`), binaries, environment variables, Docker images, Helm
chart, database and storage keys (`openrisk-ui` and the others in `localStorage`), the
`openrisk/` ESLint rules, licence identifiers (`LicenseRef-OpenRisk-Commercial`) and the
`OpenRisk Commercial License` title. Renaming them is a breaking change for self-hosted
installs and buys nothing at launch. A separate change after the launch takes them on.

**Not in this change, next**: e-mail subjects and bodies, the authenticator issuer, the
Slack bot name and the API title in `backend/` still say OpenRisk, with tests that assert
them. The repository rename (GitHub keeps redirects) and its topics are the owner's step in
the repository settings.

**Overturn by**: reverting the commit. The old SVGs are in history; `OpenRisk.png` is kept
at the repository root because outside pages link to it.

### D-152 — Bind the 18 January launch to one critical path; everything else leaves `v1.0 — Launch` (D-124 to option A) · raised and decided 2026-12-16
**Decided (owner, 2026-12-16)** — **A, as recommended.** D-124 (option C) is overturned on
scope only; the date, D-125, D-135, D-136 and D-137 stand.

**Consequence** — milestone #21 keeps the critical path, the launch-safety fixes and their
sub-issues. The work the pilots and the announcement need comes back into #21 from
`Backlog — deferred (Tier 5)`. The rest moves to `Phase 1 — Adoption et pilotes` (due
2027-03-15). Nothing is closed. Until 18 January a new issue enters #21 only as a security
finding, a bug that breaks a keeper, or a pilot's blocking request. The milestone edits are
applied separately, by the owner or on the owner's yes to the exact list below.

**Raised by** — the owner's CEO review of 2026-12-16. Changing an owner decision (D-124) is
the owner's call.

**Question** — Do we bind milestone #21 to what the pilots of #494 test first and to the
critical path, and move everything else to the first milestone after the launch?

**Why it comes back eight days after D-124** — on 2026-12-16:
1. **The critical path has no merged code.** On `develop` at `dfe7bc3`, no commit subject
   references #1450, #489, #488 or #233. Their sub-issues have started: #1626 is in
   progress, #1627, #1628 and #1629 are in review, #1630 and #1631 are ready.
2. **The pilots are parked.** #494 (three pilot organisations), #1090 (announce kit), #560
   (Time to Govern) and #561 (the five KPIs) sit in `Backlog — deferred (Tier 5)`. A free
   hosted launch (D-136) has no user that matters except the pilots of #494.
3. **New scope keeps entering #21.** #1667 to #1671 (one schema authority, five issues, two
   `type:debt`) were added on 2026-12-16, 19 days before the freeze on 4 January.

**Options**
- **A — bind the launch (recommended).** #21 keeps the list below; the pilots and the
  announcement join it; the rest moves to `Phase 1 — Adoption et pilotes`.
- **B — keep D-124.** #21 stays as it is; whatever is not finished on 18 January is not
  announced (rule 12).
- **C — keep #21 as it is and move the date** to the first date the measured load allows.

**Stays in #21 (option A)**
| Group | Issues |
|---|---|
| Critical path | #1450, #489, #488, #233, #1504, #1434, #815 |
| Its sub-issues | #1626, #1627, #1628, #1629, #1630, #1631, #320, #1615, #1655 |
| Hosted launch | #1591, #1589, #1514, #1623, #1503 |
| Security and tenant isolation | #820, #989, #1526 |
| What a pilot hits first | #1517, #1178, #1181 |
| African content, the differentiator | #1182, #1189, #1191, #1468, #1469 |
| Legal exposure of catalogue text | #1192, #1643 |
| CI health and honest claims | #1180, #781, #1088 |
| Schema authority, decision only | #1668 |

**Joins #21 from `Backlog — deferred (Tier 5)`** — #494, #1090, #560, #561.

**Moves to `Phase 1 — Adoption et pilotes`** — #1667, #1669, #1670, #1671 (schema authority
implementation, after the ADR #1668), #1606 (upgrade that keeps evidence: no earlier
production install exists), #1374 (self-host SMTP), #1505 (re-import edge case), #1188 (SOX
citations, outside the launch market), #1599 (trial restart: nothing is invoiced before the
entity, D-136), #1621 (stale launch-plan text), #1644 (blocked, P2).

**Recommendation** — **A.** The critical path and the pilots get the 19 days left before
the freeze. B is what happened between 8 and 16 December. C gives up a date the pilots and
the announce kit are organised around.

**Cost of delay** — Very high. Each working day without A is spent outside the critical path.

**Overturn by** — `gh issue edit <n> --milestone "v1.0 — Launch"` on a moved issue, or back
to `Backlog — deferred (Tier 5)` for the four that joined. Cheap and reversible.

**Blocks** — the binding order of #815; the scope of #1504.

### D-151 — Organisation score: severity-graded incident pressure and a critical-incident floor at medium (#1665) · decided 2026-12-16
**Decided (agent, 2026-12-16)** — #1665, ADR 0016. Score model change under D-089, so the
owner can overturn it. `pkg/scoring` (Risk.Score) and SmartScore are untouched.

**Question** — One open incident barely moves the tenant score (a `high` one adds 1.2/100,
and the factor can never lift a tenant out of `low`). How should open incidents weigh?

**Options**
- Q1: keep critical-vs-rest · grade the four severities · add an age dimension.
- Q2: points only · one floor on the band · floor plus escalation.
- Q3: raise the 0.15 weight · keep it with the floor · move incidents out of the score.

**Choice**
- `incident_pressure = clamp(2·low + 8·medium + 20·high + 50·critical)` over incidents
  that are `open`, `in_progress` or `investigating`; weight stays 0.15. `in_progress` is
  what the incident API writes for work under way, and 2.2 did not count it (the Action
  Center already does, #902).
- Any open critical incident holds the displayed tenant score at 25.0 or above (band
  `medium`), shown as its own breakdown line `critical_incident_floor`. Never applied
  without incident data or to a tenant that is not measured.
- `FormulaVersion` 2.2 → 2.3; stored snapshots keep their version.

**Reason** — With weight 0.15 points alone can never move a band, so a floor is the only
fix that answers the complaint, and it is one sentence to explain. Moving weight changes
every tenant's number for a problem the floor solves; removing incidents blinds the score.
Age and escalating floors are deferred until pilot feedback. No regulatory claim: #1672.

### D-150 — Scheduled self-hosted backups: nightly 02:00 UTC, age encryption, a push command, no Helm backup in V1 (#1629) · decided 2026-12-12
**Decided (agent, 2026-12-12)** — #1629 cites "D-142", the #320 decision now numbered D-144
(D-142 is the pull deployer's token, #1246). These are its backup choices in detail, recorded
here under D-150 (D-143 is ADR 0014, #1544).
`scripts/backup.sh` made a good archive that nothing ran, pruned or sent anywhere.

**Options**
1. Schedule: a systemd timer, a cron file, or a container with its own cron in the compose stack.
2. Encryption: none, GPG, or age.
3. Off-site: one provider wired in (S3, B2...), or a command the operator supplies.
4. Kubernetes: a Helm CronJob now, or nothing scheduled in V1 and a documented manual dump.

**Choice** — a systemd timer at 02:00 UTC with `Persistent=true`, falling back to
`/etc/cron.d/openrisk-backup`, installed by `scripts/backup-schedule.sh` (one schedule at a
time), running as the clone's owner, never as root. Local retention 30 days, the 3 newest always kept, pruned only after a success. age
(BSD-3-Clause, no cost, one static binary) encrypts when `BACKUP_AGE_RECIPIENT` is set; the
archive is piped into age, so no clear archive file is written (the dump and keys are staged
in clear in an owner-only work directory during the run, removed after it). The off-site copy is
`BACKUP_PUSH_CMD`, any command, refused unless the archive is encrypted. `backups/.last-success`
is written after verification and push, and `scripts/backup-status.sh` fails past 26 hours.
No Helm backup in V1: the dead `backup:` values are removed and `docs/KUBERNETES_DEPLOYMENT.md`
says what to dump by hand.
**Reason** — a timer needs no new image and survives a reboot; age has no keyring to manage
and a public key is all the server holds, so a stolen server cannot decrypt its own backups;
a command keeps the provider choice (#1591, the owner's) free of code; a Helm CronJob would
ship an unrehearsed restore path for an install base that does not yet exist.
**Residual** — whoever can write the clone (its scripts, `deploy/selfhost/backup.env`, the
compose file) decides what the job runs, as the clone's owner. That owner is in the `docker`
group, which is root-equivalent on the host: the job adds no privilege that user lacked, and
it is never run as root on a clone someone else can edit (devsecops, #1629). `backup.env` is
refused when group or others can write it. Whoever is root on the server can still read the
clear data from the live database: encryption protects the copies, not the host. Losing the
private key loses every encrypted backup.
**Overturn** — unset `BACKUP_AGE_RECIPIENT` and `BACKUP_PUSH_CMD`, or
`sudo scripts/backup-schedule.sh uninstall`.
### D-146 — A completed audit is a record: reopening stays, but never lifts the evidence seal (#1644) · decided 2026-12-12
**Decided (agent, 2026-12-12)** — #1644. Tenant-scoped data rule on the audit and compliance
modules, recorded under D-089 so the owner can overturn it. It closes the known gap named in
the evidence-seal decision D-148 (#1627, PR #1646; first recorded as "D-142", the id the pull
deployer holds on `develop`).

**Question** — may a completed audit be reopened, and what may happen to it afterwards, so that
evidence an auditor relied on cannot be rewritten after the fact?

**Options**
1. Forbid every exit from `completed`. Strongest, but a wrong summary or a late-found
   correction then needs a new audit, and users will work around it by deleting and recreating
   (which is the thing we are closing).
2. Keep reopening as today (clears `completed_at`). The seal is lifted the moment it is used.
   This is the gap.
3. Keep reopening, but a completed audit is locked: reopening keeps `completed_at`, and an
   audit that has ever been completed cannot be cancelled, deleted or re-targeted to another
   framework.

**Choice** — 3. Lock = `completed_at IS NOT NULL`. Refused with `ErrConflict`, reason
`audit_locked` (HTTP 409): delete, status `cancelled` or `planned`, any change of
`framework_id` (including clearing it). Allowed: reopen to `in_progress` (which seals every
linked proof, a stricter seal than `completed`), edit of title, auditor, scope, summary,
score; completing again re-stamps `completed_at` forward. The controls and the framework under
a sealing link cannot be soft-deleted either: `DeleteControl` and `DeleteFramework` refuse with
`evidence_sealed` (409) when a non-deleted control holds a sealing link, through a tenant-pinned
`ListSealsByControls` using the same joins as `ListSeals`.
**Reason** — the auditor's trust rests on "what I saw is what is still there". Reopening
costs nothing to that, because `in_progress` seals too, and the cancel → edit → re-complete
loop is closed because cancel is refused, so proof cannot be edited between two completions.
Refusing reopen outright (option 1) buys no extra safety and pushes users to delete. No
migration: the lock is derived from an existing column, and rows already reopened (NULL
`completed_at`) stay editable, which is stated rather than hidden.
**Consequence** — until #1644 ships, no claim calls evidence immutable. After it ships the
claim is still bounded by the privileged organisation purge (D-141), which is not subject to the
seal.

### D-144 — Backup, restore scope, RPO/RTO targets and evidence sealing for the launch gate (#320) · decided 2026-12-11
**Numbering** — refined as "D-142", the id #1246 took on `develop` the next day. The issues of
#320 (#1626 to #1631, #1644, #1456, #1591) that cite "D-142" for backup, sealing or the sweep
mean this decision. Its parts are recorded in detail as D-148 (seal, #1627), D-149 (a rejected
file's new version, #1626) and D-150 (scheduled backups, #1629).
**Decided (po-openrisk, 2026-12-11, D-089)** — #320 is split into #1626 to #1631. Nothing here
spends money or is irreversible: the off-site storage and VPS cost is the owner's under D-137
and is bought through #1591; the code is provider-agnostic.

1. **Targets, not guarantees.** RPO **24 hours** (nightly backup), RTO **8 hours** for a
   whole-instance loss, on the single-VPS hosted launch and on self-hosted installs following
   the runbook. #488 replaces the RTO target with a measured time; until a dated restore report
   exists the claim row stays `PARTIAL`. Backup retention 30 days, the 3 newest always kept.
   Out of V1: multi-region, point-in-time recovery (WAL archiving).
2. **Restore is whole-instance only.** A per-tenant restore into a live database can overwrite
   or mix two tenants' rows, so it is not offered. The restore drill (#1630) runs in a throwaway
   project and never touches the live stack.
3. **Backups are encrypted with `age` before leaving the machine**, and the off-site push is a
   provider-agnostic command (`BACKUP_PUSH_CMD`), so the provider chosen in #1591 needs no code
   change. `age` is a command-line tool of the operator, not a Go dependency.
4. **Helm backup is not provided in V1.** `backup:` in `helm/openrisk/values.yaml` and
   `helm/values-prod.yaml` describes a schedule no template implements; #1629 removes it.
5. **Evidence is sealed** when it is linked to a control of a framework that has a
   `ComplianceAudit` of the same tenant in `in_progress` or `completed`. Derived on read, never
   stored. Sealed evidence cannot be deleted, edited or unlinked from that control; it can be
   reviewed, linked further, downloaded and replaced by a new version (#1627, #1626).
6. **A periodic integrity sweep is in scope of #320**, every 24 hours, `0` disables (#1628).
   This answers question 2 of #1456; WORM / object-lock storage and retention stay with #380.

**Options considered** — RPO 1 hour with WAL archiving (rejected for V1: needs a second
storage target and a restore path nobody has timed); per-tenant restore (rejected, point 2);
sealing at upload (rejected: it would block correcting a wrong file before any audit starts).

**Overturn by** — the owner, in `/decide`. A measured restore slower than 8 hours reopens point 1.

**Raised by** — refinement of #320 on 2026-12-11. Related: #488, #1591, #380, #1456, #1450.

### D-143 — Authorization model: roles on a fixed permission list, granted to members or flat groups, resolved on the server (#1544, ADR 0014) · decided 2026-12-12
**Decided (agent, 2026-12-12)** — #1544, design of #227's RBAC half. Auth and tenant
isolation design, recorded under D-089 so the owner can overturn it. The full design is
`docs/adr/0014-authorization-model-roles-groups-grants.md`.

**Question** — how an administrator grants access step by step, to one person or to a
group, from roles built on a fixed list of permissions, without anyone becoming an
administrator by accident.

**Options**
- **a — keep one role per member and add more presets.** Smallest change; still all or
  nothing for administration, still one preset per member, still 15 minutes before a
  demotion bites.
- **b — grants of roles to members and flat groups, resolved on the server (chosen).**
  Six tenant-scoped tables with composite foreign keys, system roles in code, custom roles
  per tenant, eight escalation rules in the use cases (membership status changes
  included), server-side resolution with a per-tenant epoch cache, expand then contract
  over two releases.
- **c — a policy engine (ABAC, OPA or Cedar).** Covers resource scopes and attributes, but
  adds a dependency and a policy language nobody in a tenant can read, for needs no
  customer has stated yet.

**Reason** — b gives what the owner asked (step-by-step grants, groups, a fixed list,
no accidental administrator) with guards a test can break one by one, and keeps the
catalog and presets that already gate the routes. c stays possible later on top of the
same grants (ADR 0014 D9).

**Sub-decisions**
- No wildcard: `*` is never a key and never granted; `administrator` is the full catalog.
- The owner (`root`) holds every key without a grant and no grant operation targets them.
- A personal access token is refused on grant-management, member-status and invitation
  routes, and elsewhere carries only its scopes intersected with its owner's resolved keys
  (GHSA-92r7-7fhw-45gg stays fixed).
- The boot backfill runs once per tenant; until the contract release, grants and the
  legacy `role`/`business_role` columns are mirrored both ways in the same transaction.
- Amended on 2026-12-12 after the devsecops review of #1544 (4 HIGH, 2 MEDIUM): PAT
  scope intersection, membership lifecycle as a grant operation, cache rules, single-run
  backfill and two-way mirror, subset rule on revocation, member-scoped foreign keys.
- The legacy `/rbac` model is retired in release N; the destructive drop of the legacy
  tables and columns waits for release N+1 and an owner-visible clean parity report.

**Numbering** — the slices #1534 to #1543 were filed citing "D-131", which #1520 had
already used. They are corrected to D-143.

**Not covered** — ABAC, resource-scoped and time-bound grants, nested groups, IdP and SCIM
group mapping, service accounts, organisation hierarchy, ownership transfer (#227).

### D-142 — The pull deployer's GitHub token: read:packages, plus repo_deployment and nothing else (#1246) · decided 2026-12-12
**Decided (agent, 2026-12-12)** — #1246 asks for two things that pull against each other:
"no GitHub token with write scope is stored on the machine" (criterion 6) and "each deployment
posts a GitHub deployment status" (criterion 7), which is a write. The GHCR packages are
private, so a pull needs a token too.

**Options**
1. No token for statuses: drop criterion 7. The board and the PR never show where a commit runs,
   and #1254 and #1255 lose the signal they read.
2. A fine-grained token with `Deployments: write` on this repository only. Tight, but GHCR does
   not accept fine-grained tokens, so a second, classic token would still be needed to pull.
3. One classic token with exactly `read:packages` and `repo_deployment`. `repo_deployment` writes
   deployments and their statuses and nothing else: no code, no branch, no PR, no workflow, no
   package.

**Choice** — 3. `ops/deploy/pull-deploy.sh` reads the token's scopes from GitHub before every
run and refuses to run when the token carries any scope beyond those two, or lacks
`read:packages`. With `read:packages` alone it deploys and posts nothing. With no token file at
all it pulls anonymously. The token is in a 0600 file, handed to `docker login` and `curl` on
stdin, never on a command line. The registry login lives in a docker config of the deployer's
own, not in the owner's `~/.docker`.
**Reason** — it is the only option that satisfies criterion 7 with one credential, and the
scope check turns criterion 6 from a promise into a refusal: a token that could push or merge
does not run.

**Also read** — D-102 ("pas de timer") removed the agent runner: nothing runs an *agent* on
the owner's machine. The deployer is a script with no model call, the one D-100 names ("a
non-LLM script of the pull deployer"), so its timer is read as compatible. `install.sh`
enables the timers; `systemctl --user disable --now openrisk-deploy@dev.timer` stops one, and
`pull-deploy.sh deploy dev` still works by hand.
**Residual** — classic scopes are not per repository. A leaked token can read every private
package the owner can read, and create deployments on every repository they can write to,
which starts any `on: deployment` workflow there (none in this repository). The file is 0600,
owned by the owner, and checked on every run.
**Also enforced** — the deployed commit must be on the protected `develop` or `staging` branch,
fetched at deploy time (devsecops, #1246). Whoever can move a GHCR tag therefore cannot choose
which compose file runs.
**Overturn** — revoke the token, or edit the allowed scopes in `check_token`.

### D-141 — The organisation purge reads its tables from the live schema, cancels the subscription, keeps invoices, the audit trail and the request as proof (#1533) · decided 2026-12-09
**Decided (agent, 2026-12-09)** — #1533. Tenant isolation and erasure design, recorded
under D-089 so the owner can overturn it.

**Questions** — (1) where the purge takes its table list from; (2) what it keeps; (3) what
happens to a member who belongs to another organisation; (4) the audit trail.

**Options and choice**
1. The isolation registry (`internal/security/isolation/tables.go`), as the issue says,
   **or** the live schema. The registry names 11 control-chain tables; `risks`, `assets`,
   `evidences` and about 75 other tenant tables are not in it. A purge that follows it
   erases almost nothing and still passes the issue's criteria. **Chose the live schema**:
   every base table with a `tenant_id` or `organization_id` column, read from
   `information_schema` at each purge, so a new table cannot be forgotten. The registry
   becomes a subset a test checks (criterion 6). Tables with no tenant column are listed in
   `ChildTables`, `AccountTables` or `GlobalTables` (`backend/internal/infrastructure/orgdeletion/purger.go`),
   and `TestTablePurger_EveryTableIsClassified_Postgres` fails on a table in none of them.
2. Keep `invoices` only (accounting retention, Code de commerce L123-22 and OHADA AUDCIF
   art. 24; amounts and provider ids, the provider's hosted invoice link cleared), and the
   `org_deletion_requests` rows, anonymised (reason, typed name, export path and user ids
   cleared). The completed request carries the proof: rows erased per table, files removed,
   timestamp.
   **The audit trail is kept (owner, 2026-12-09: "la purge efface le journal d'audit, il ne
   devrait pas l'effacer").** `audit_events`, `audit_chain_seals`, `audit_logs` and
   `auth_audit_logs` are not erased, nor `audit_retention_policies`, so the audit retention
   worker keeps pruning `audit_events` past the organisation's window. Nothing prunes
   `audit_logs` or `auth_audit_logs` today. Kept rows keep the ids of accounts the purge
   erased. Everything else goes.
   **The subscription is cancelled, not kept (owner, 2026-12-09: "Faut annuler l'abonnement
   mais pas supprimer les factures").** At the lockout, a Stripe subscription is ended at
   Stripe (`DELETE /v1/subscriptions/{id}`, `pkg/billing/gateways.go`) and marked canceled, so
   billing stops when the grace window ends; the row is then erased with the organisation. A
   provider error fails the purge, which the next sweep retries. Notchpay and CinetPay take
   one-off payments and manual subscriptions are invoiced by hand: nothing recurs there.
   Today no code records a Stripe subscription id (no webhook writes
   `provider_subscription_id`), so in practice no call reaches Stripe until one does.
3. A person with an active membership in another active organisation keeps their account.
   Their `default_org_id`, `tenant_id` and account-level stamps (`mfa_secrets`,
   `mfa_backup_codes`, `user_oauth_providers`) move to that organisation. Everyone else's
   account is deleted with its own rows, a revoked membership elsewhere included. The
   classification is read again inside the erasure transaction.
4. Since the audit trail is kept, the purge never needs the append-only override
   (`openrisk.audit_maintenance`, migration 0055) and does not set it. The kept trail
   holds personal data (actor ids, IP addresses, user agents, before/after snapshots). It
   leaves `audit_events` through the retention window only, and never leaves `audit_logs`
   or `auth_audit_logs`. An organisation that set no window keeps its trail indefinitely:
   nobody is left in it to set one. **Owner, 2026-12-09: "garder le journal tel quel"** —
   no default window and no pseudonymisation at the purge; the trail is kept as it is.
   Options weighed: keep as is (chosen); give an erased organisation a default window and
   extend pruning to `audit_logs` and `auth_audit_logs`; pseudonymise the trail at the
   purge. The owner can overturn it here.
5. Access tokens are stateless and live 15 minutes, so a token minted just before the
   lockout could write a row for the organisation after its erasure, and that row would
   survive. The first sweep that finds a request due only locks the organisation out
   (memberships and pending invitations revoked, refresh lineages, personal access tokens and
   vendor questionnaire links deleted, scanner agents revoked, the organisation deactivated,
   which sign-in now refuses) and stamps `locked_at`. A locked request can no longer be
   cancelled (409 `purge_underway`); the erasure runs at a later sweep, at least `LockoutSettle` (token lifetime
   plus 5 minutes) after it. With the 6-hour sweep, an erasure lands about 6 hours after the
   grace window ends.
6. On `risks`, `assets` and `mitigations`, which carry both columns, a row is the
   organisation's through `tenant_id`; `organization_id` only claims a row whose `tenant_id`
   is empty. A row where the two name different organisations stops the purge for a person
   to resolve.

**Reason** — a false completion of an erasure request is the defect #1533 exists to fix. A
list kept by hand drifts the day a table is added; the schema cannot. The issue's links to
D-131 and to ADR 0014 point at nothing relevant (D-131 is about approver references; no ADR
0014 exists on `develop`), so this entry is the design record.

**Not covered** — backups, Redis caches keyed by the tenant (they expire), and recording the
Stripe subscription id at checkout (no webhook exists yet).
### D-140 — Operator credential for manual plan changes (#1037) · decided 2026-12-08
**Decided (agent, 2026-12-08)** — **b: a separate operator key.** `POST /billing/change-plan`
requires, besides a valid login, the header `X-OpenRisk-Operator-Key` whose SHA-256 matches
`OPENRISK_OPERATOR_KEY_HASH` (constant-time compare). Unset hash or wrong key: 403 for everyone.

**Question** — a tenant `admin`/`root` could call `change-plan` and grant itself a paid plan
without paying (#1037). What identifies the operator who may apply a plan by hand?

**Options**
- **a — a `platform_operator` flag on the user.** Needs a schema change and a way to set the
  flag; a compromised or mis-provisioned user row (or a tenant root promoting itself through
  any future user-edit path) becomes a platform-wide credential.
- **b — a separate operator key**, held only by whoever runs the instance, never stored in
  the database, no migration, closed by default (unset = nobody).

**Reason** — the operator of an instance is not a tenant user; the credential must live
outside tenant data so no tenant role, however high, can reach it. b needs no migration and
works identically for self-hosted and hosted.

**Sub-decisions**
- The route stays on the authenticated group: a valid login (JWT, MFA guard, rate limit, CSRF)
  AND the key are both required. The JWT user id is recorded as the accountable person.
- The operator may set `free` through it (ending an Enterprise agreement); tenant users go
  through `POST /billing/cancel`.
- Unknown plan or unknown tenant: 404, nothing written. The plan is parsed strictly (no
  default-to-Free). Tenant comes from the body, by design, since the operator acts on any tenant.
- Every change writes an `audit_events` row in the target tenant (actor type `operator`,
  previous and new plan), in the same transaction as the plan change.
- Nothing presents a paid plan as purchasable (D-136); the key does not create a payment path.

**Overturn by** — adding a platform-operator role in a later release, keeping the key as fallback.

### D-139 — A running scanner agent renews its own token through a staged rotation (#1594) · decided 2026-12-08
**Decided (agent: tech-lead, 2026-12-08)** — #1594, addendum to ADR 0015.

**Question** — the agent token (`SCANNER_AGENT`, 7 days) is minted once, at enrolment. No
endpoint renews it. The agent never reads `rotate_after`, and register sets it equal to the
expiry anyway. Re-enrolment needs a 24 h registration token the host no longer has. The agent
reads any 401 as revocation and exits. systemd restarts it, it resumes from the state file,
and it dies again. So every agent stops for good 7 days after enrolment. The owner's goal: a
running agent renews its credential before it expires, with no user action, and a revoked
agent is still refused. How should rotation work, and how do we survive a response lost
between the server and the agent's disk?

**Options**
- (A) Immediate swap. Rotation replaces `token_hash` at once, keeps `previous_token_hash`,
  and accepts the previous token for a fixed grace window.
- (B) Staged rotation. Rotation writes only `pending_token_hash`. The current token stays
  valid until the pending one is first presented, and that first use promotes it.
- (C) Re-enrolment with a long-lived registration token kept on the host.
- (D) A longer agent TTL, or a token that never expires.

**Choice** — **B.** The new token replaces the old one only when the server has seen the
agent use it.
- **Endpoint.** `POST /api/v1/scanner/agent/token/rotate` is mounted on `app` next to the
  other agent routes, outside the `/api/v1` user middleware.
  - It authenticates with `authenticateAgent(c, ScopeStream)`. A legacy untyped token is
    accepted here while #1593 keeps the dual-accept, and it is exchanged for a typed one.
  - It is rate-limited per agent after authentication, through `heartbeatLimiter`. The key is
    `scanner-agent-rotate:<agent id>`, the limit 6 per hour, and a refusal is a 429 with
    `Retry-After`.
  - The response is `200 {token, expires_at, rotate_after, rotate_in_seconds}` with
    `Cache-Control: no-store`. The push secret is unchanged. The token is never logged.
  - `POST /api/v1/scanner/agents/register` returns the same four fields, which fixes
    `rotate_after`.
- **Schedule.** `scanner.AgentTokenRotateAfter = AgentTokenTTL / 2`, so 3.5 days. That
  leaves 3.5 days of retries before expiry.
- **Column.** `domain.ScannerAgent.PendingTokenHash string` maps to
  `gorm:"size:64;not null;default:'';index"` and `json:"-"`. GORM AutoMigrate adds it
  (`schema.go`), and no SQL migration is needed.
- **Use case.** `application/scanner/rotate_agent_token.go` defines
  `RotateAgentTokenUseCase.Execute(ctx, agent *domain.ScannerAgent)`.
  - The agent passed in is the authenticated row. The tenant and subject come from that row,
    never from the request.
  - It mints with `MintAgentToken(keys, agent.TenantID, agent.ID)`, then calls
    `StagePendingToken`.
  - The use case is one statement, so it needs no transaction.
- **Repository additions**, declared on `domain.ScannerAgentRepository`:
  - `StagePendingToken(ctx, id, tenantID uuid.UUID, currentHash, pendingHash string) error`
    sets `pending_token_hash` (and `updated_at`). Its WHERE clause is
    `id=? AND tenant_id=? AND token_hash=? AND token_hash<>'' AND status<>'revoked'`. Zero
    rows return `ErrNotFound`, which the handler answers with 401.
  - `PromotePendingToken(ctx, id, tenantID uuid.UUID, hash string, at time.Time) error` sets
    `token_hash=hash`, `pending_token_hash=''` and `token_rotated_at=at`. Its WHERE clause is
    `id=? AND tenant_id=? AND pending_token_hash=? AND pending_token_hash<>'' AND
    status<>'revoked'`. Zero rows return `ErrNotFound`.
- **Repository changes.**
  - `GetByTokenHash` matches `(token_hash=? OR pending_token_hash=?) AND status<>'revoked'`.
    It stays `tenantguard.CrossTenant`, with the same justification as today.
  - `Revoke` also clears `pending_token_hash`.
  - `Reenroll` also writes `pending_token_hash=''`.
- **`authenticateAgent`** performs the promotion. It looks the agent up and checks the
  tenant/sub binding as today.
  - If `agent.TokenHash == h`, the request proceeds.
  - Otherwise, if `agent.PendingTokenHash == h`, it calls `PromotePendingToken`. On
    `ErrNotFound` it repeats the lookup once and accepts only if `TokenHash == h` (a
    concurrent request promoted first). Anything else is a 401.
  - After a promotion it sets `agent.TokenHash = h` in memory. Liveness writes and the SSE
    `agentStillValid` check then stay keyed to the current token, unchanged.
- **The resulting semantics.**
  - The old token works until the new one is first used, and never past its own `exp`.
  - A rotate retried with the old token overwrites the pending hash, which kills the earlier
    pending token.
  - An open stream on the old token is closed at the next keepalive after the promotion, and
    the agent reconnects with the new token.
- **Revocation fan-out (found while deciding, fixed in the same PR).**
  - `RevokeAgentUseCase` publishes `agent.revoked` on the tenant channel with no `AgentIDs`.
    The agent acts on it without `forMe`. Revoking one agent therefore makes every agent of
    the tenant exit today.
  - Fix: the event carries `AgentIDs: [agentID]`. The agent ignores an `agent.revoked` that
    does not name it explicitly (an empty list is not "me" for this event). Even when the
    event names it, the event only closes the stream, and the reconnect decides.
- **Agent state.** `State` gains `rotate_after` (RFC 3339, local clock) and `revoked` (bool).
  The file is written atomically: a temporary file in the same directory, 0600, fsync, then
  rename. Token use is serialised under a mutex. The token is persisted *before* it is used
  for the first time.
- **Agent rotation loop.**
  - On every heartbeat tick (30 s), if `now ≥ rotate_after`, the agent rotates.
  - On a 200 it computes `rotate_after = local now + rotate_in_seconds`, so it is immune to
    clock skew. It persists the new token, swaps it in memory, and sends an immediate
    heartbeat with the new token to promote it.
  - A state file from before this decision has no `rotate_after`. The agent derives it from
    the JWT `iat`/`exp`, decoded without verification on the client only, as the halfway
    point. If decoding fails, it rotates at once.
- **Agent failure table.**
  - A 401 on any request whose token is no longer the current one: retry at once with the
    current token, with no rotation.
  - A 401 with the current token: a single-flight call to rotate with the current token.
    - A 200 recovers.
    - A 401 is terminal, and the next item says what follows.
    - A 429, a 5xx or a network error is transient. The agent keeps its token and backs off
      from 1 minute doubling to 1 hour, and nothing exits.
  - Terminal:
    - If `-token`/`OPENRISK_TOKEN` is set, the agent re-registers. `findReenrollable` keeps
      the agent id if the row is not revoked.
    - Otherwise it writes `revoked: true` and logs "revoked or expired (offline > 7 days):
      re-enrol with -token <registration token>". It exits with code 78.
  - At start-up, a `revoked: true` state with no `-token` exits 78 with no network call.
  - The printed systemd unit gains `RestartPreventExitStatus=78`.
  - A push or inventory 401 goes through the same path and is re-sent once after recovery.
    The HMAC is unchanged, and a 401 means the server processed nothing.
- **Agents already deployed (1.0.0)** have no rotation code, and no server change can save
  them.
  - `AgentVersion` becomes `1.1.0`.
  - The release note and `agent/README.md` say three things:
    - replace the binary within 7 days of the last enrolment, and the state is kept;
    - an agent that has already stopped needs a fresh registration token: run the new binary
      once with `-token`;
    - for a 1.0.0 binary, delete `state.json` first.
  - A follow-up issue shows each agent's credential expiry and its version (below 1.1.0) in
    the agent list.

**Reason**
- B never leaves the agent without a valid token. If the agent crashes or loses the response
  before writing to disk, it keeps the old token, which is still current, and rotates again.
  If it crashes after writing, the new token promotes itself on first use. No timing guess is
  involved.
- A needs a grace window. Too short, and a lost response kills the agent. Too long, and two
  tokens stay live for a fixed time whatever happens. A crash before the write that outlasts
  the window leaves the agent with a dead token.
- B keeps every existing guard unchanged: one `token_hash` is current, the liveness writes and
  the stream check stay keyed to it, and `Revoke` stays one unconditional statement.
- Rotation authenticates exactly like heartbeat. The new credential's tenant and subject come
  from the row that authenticated. A revoked agent matches no row, so it cannot rotate, and
  its pending token is erased with it.
- C puts a long-lived enrolment credential on every scanned host, which is wider than the
  token it would renew. D gives up the bounded lifetime that is the point of an expiring
  token.
- The push secret is not rotated. It lives in the same file as the token, so rotating it
  removes no exposure, and it would need a second staged credential.
- Accepted cost: a stolen agent token can now be renewed until the agent is revoked, where
  before it lasted at most 7 days. Any self-renewal has this property. The theft also shows
  itself: the thief's promotion makes the real agent's next request fail rotation, so the real
  agent stops and its unit fails.
- Rejected: revoking an agent when a superseded token is presented. That is reuse detection,
  as for OAuth refresh tokens. A push still in flight with the old token after the promotion
  would trigger it falsely. It is a possible later hardening, not v1.

**Overturn by** — a new decision before the #1594 PR merges. After the merge, agents at
1.1.0 depend on the endpoint and the staged semantics. Removing either needs another agent
release first.

**Amended (agent, 2026-12-08) after security review.**
- A bearer token alone could renew itself forever: one captured in proxy or access logs
  would let a thief rotate and displace the real agent. The rotate request now carries a
  JSON body `{agent_id, timestamp}` (RFC 3339) signed with the push secret, sent as
  `X-OpenRisk-Signature = HMAC-SHA256(push_secret, body)`, as for a push. After
  `authenticateAgent`, the handler asks `RotateAgentTokenUseCase.VerifyProof` (the HMAC, an
  `agent_id` equal to the authenticated row's, a timestamp within 5 minutes of the server
  clock). Any failure is a 401 and nothing is staged. The rate limit counts after the proof,
  so a thief holding only the bearer token cannot burn the real agent's 6 rotations an hour.
- A host clock more than 5 minutes off cannot rotate. Only a correctly signed request gets
  the distinguishable answer `401 {"error":"clock_skew"}`; the agent treats it as transient
  (backoff, a log line asking to fix the clock) and never as revocation. The 30 s heartbeat
  and the old token keep working meanwhile.
- The agent backs off, as for a failed rotation, when re-enrolment with `-token` fails
  transiently, so a 401 no longer repeats rotation and registration on every tick.
- An agent started with `-token`/`OPENRISK_TOKEN` re-enrols itself after revocation while
  that registration token is within its 24 h life: revoking within 24 h of install also
  means removing the token from the unit.

### D-138 — Scanner credentials get their own token types, and only the scanner endpoints accept them (#1052) · decided 2026-12-08
**Decided (agent: tech-lead, 2026-12-08)** — #1052, ADR 0015.

**Question** — the scanner registration token (24 h, shipped inside the agent download) and
the agent token (7 days, stored on the scanned host) are minted by `GenerateAccessToken`.
They are ordinary access tokens with an empty `Type`, and `Protected` gives them a session on
every `/api/v1` route that has no `RequirePermission`. The live audit on the issue got
`GET /export/pdf` and `GET /stats/risk-matrix` to answer 200. The reverse also holds:
`ValidateScannerToken` applies the wildcard `HasPermission`, so a user token holding `*` or
`scanner:*` passes it. How should the two kinds of token be told apart, and what happens to
the tokens agents already hold?

**Options**
- (A) A dedicated `Type` for scanner tokens. `ValidateAccessToken`/`Protected` refuse it,
  and `ValidateScannerToken` requires it.
- (B) A dedicated audience (`openrisk-scanner`) with its own validator.
- (C) Keep the tokens as they are and add `RequirePermission` to the 84 unguarded routes.

For the tokens already issued:
- (i) a hard cut-over;
- (ii) the scanner endpoints accept the legacy untyped shape until it expires, while
  session-granting validators refuse it at once.

**Choice** — **A with two types, plus (ii).**
- `pkg/auth` gains `TokenTypeScannerRegistration = "SCANNER_REGISTRATION"` and
  `TokenTypeScannerAgent = "SCANNER_AGENT"`. `MintRegistrationToken` and `MintAgentToken`
  mint them through `GenerateTypedToken`.
- `ValidateScannerToken` requires the type that matches the scope. It matches the scope
  exactly (no `*`, no `scanner:*`), refuses `org_roles`, a `sid` and a nil tenant or subject,
  and maps each type to exactly one scope set.
- Untyped tokens shaped like the legacy scanner tokens are refused at once, with no window,
  by `ValidateAccessToken`, by `Protected` (the check is repeated there, as in #944) and by
  `MFAEnrollmentMiddleware`. The legacy shape is: empty `Type`, no `sid`, no `org_roles`, and
  permissions that are exactly the minted scope set.
- The scanner endpoints alone keep accepting that legacy shape. It expires by TTL within
  7 days of the deploy (24 h for registration tokens), and the branch is deleted in the next
  release.

**Reason**
- A type is the mechanism #944 already built: every validator switches on it, and the
  `ValidateToken` caller ratchet and the every-gated-route test already enforce it. Each new
  route is covered on the day it is added, without anyone remembering a guard.
- B adds a second discriminator for the same question. It also needs audience checking
  turned on for every token, and nothing verifies `aud` today.
- C leaves the next unguarded route open. It also misses `MFAEnrollmentMiddleware` and
  `OptionalAuth`, which accept any access token.
- Two types instead of one mean the type alone says what the credential is. A registration
  token can never act as an agent token, even if a scope check regresses.
- A hard cut-over would 401 every enrolled agent on deploy day. The agent reads a 401 as
  revocation and exits for good. Recovery would mean a re-enrolment per host for a defect the
  customer did not cause.
- The window costs nothing in exposure. The legacy shape is refused everywhere except the
  endpoints it was minted for, and only the server could mint it, which it no longer does.

**Found while deciding, not fixed here** — the agent never rotates its token, and no
endpoint lets it. `rotate_after` is returned and never read, and a 401 is treated as
revocation. Every agent therefore stops for good 7 days after enrolment, whatever this
decision says. This needs its own issue.

**Overturn by** — choosing B or a hard cut-over before the #1052 PR merges. After the merge,
a new decision is needed, because agents will hold typed tokens.

### D-137 — Who pays for the production hosting of 18 January · raised and decided 2026-12-08
**Decided (owner, 2026-12-08)** — **A: the owner pays a VPS personally** for the hosted
launch (one server, PostgreSQL with backups, off-site backup storage, domain and TLS), moved
to the legal entity once it exists (D-136). Option B (free credits) is not pursued.

**Rationale (owner)** — keeps a hosted launch on 18 January at a cost the owner carries.

**Consequence recorded by po-openrisk** — provisioning is #1591, ready before the freeze on
4 January; the owner buys the VPS, domain and storage, agents never enter payment details
or create the provider account. The provider and region are recorded on #1591 because data
location matters for the pilots' jurisdictions.

**Overturn by** — moving to another provider through the restore runbook of #1591.

**Raised by** — `/decide` on 2026-12-08, left open by D-136. Spends money: owner only.

**Context** — the hosted service opens on 18 January without revenue (D-136). It needs a
server, PostgreSQL with backups, off-site backup storage and a domain with TLS, and its
restore must be timed before the freeze on 4 January (#488, #320).

**Options**
- **A — the owner pays a small VPS budget personally** (one server plus off-site backups,
  sized for the pilots), moved to the entity when it exists.
- **B — use free credits** of a cloud provider (startup or open-source programmes); time to
  approval is uncertain.
- **C — no hosted service on 18 January**: the launch is the open-source v1.1.0 and
  self-hosted pilots; hosting opens with the entity.

**Recommendation** — **A**, with B applied for in parallel: it is the only option that keeps
a hosted launch on 18 January.

**Cost of delay** — High. The stack must exist before 4 January for #1589 and #488 to run
against it.

**Blocks** — the hosted production stack on #815, #488 on production, #1589 timing.

### D-136 — Invoicing entity and hosting budget for the hosted paid GA (D-125 b) · raised and decided 2026-12-08
**Decided (owner, 2026-12-08)** — **C for the paid part: no legal entity exists, and none is
created before the launch.** The entity is created after the launch, once the product has
traction. Until then nothing is invoiced.

**Rationale (owner)** — no fixed costs before the product proves itself.

**Consequence recorded by po-openrisk** — 18 January is a **hosted launch without
invoicing**: the hosted service opens for the pilots and early users free of charge. D-125 (b)
stands for the date and the hosted service; its "paid" part waits for the entity. No public
surface may offer a paid plan, take a payment or show a price as purchasable before the entity
exists (rule 12); `PRICING.md` and the billing routes stay inert for payment (#1037 stays a
launch fix). The privacy policy and terms name the owner as the person responsible until the
entity exists (legal-counsel to confirm). The hosting budget is not settled by this answer:
raised as **D-137**.

**Overturn by** — creating the entity; invoicing then starts from the next billing cycle.

**Raised by** — `/decide` on 2026-12-08: split from D-135, which settled the pentest only.
Spends money and is a legal commitment: owner only.

**Context** — a paid GA on 18 January needs a legal entity that issues invoices (and its
country, which sets VAT and data-protection duties) and a production hosting budget with
backups and a tested restore (#488, #320).

**Options**
- **A — use an existing entity of the owner** and a hosting budget sized for the pilots;
  invoices start on 18 January.
- **B — create the entity first**; the hosted service opens on 18 January, invoicing starts
  when the entity exists.
- **C — move the paid part of the GA** to when both exist; the hosted service runs free for
  the pilots until then.

**Recommendation** — **B** if no entity exists today: it keeps the date for the product and
avoids invoicing without a valid entity.

**Cost of delay** — High. Hosting must be provisioned and its restore timed before the freeze
on 4 January.

**Blocks** — #1504 as a paid GA, #1090, the hosted production stack on #815.

### D-135 — Spend the hosted paid GA of 18 January needs (D-125 b) · raised and decided 2026-12-08
**Decided (owner, 2026-12-08)** — **neither A, B nor C as written: the launch penetration
test is run by the owner and by a second tester the owner names, not by a firm.** An
independent firm tests later, once the product has traction and revenue.

**Rationale (owner)** — no spend before revenue; the firm test comes when the product's
importance justifies it.

**What this changes in D-051** — D-051 said "an external penetration test" before production
data. From 2026-12-08 the gate before production data is the internal and peer test of
#1589 (scope of D-051 unchanged, staging and synthetic data only, written authorisation for
the second tester, no critical or high finding open). The independent test is #1590, with
its trigger.

**Consequence recorded by po-openrisk** — no public surface may call the launch test
independent, external or third-party (rule 12); `SECURITY.md` and the claim matrix say
"internal and peer test" with its date (#1589 criterion 5). A supervised buyer that asks for
an independent report is a trigger of #1590.

**Not decided here** — the invoicing entity and the hosting budget, raised as **D-136**.

**Overturn by** — the owner commissioning a firm at any time (#1590).

**Raised by** — `/decide` on 2026-12-08, as the consequence of D-125 (b). Spends money:
owner only.

**Context** — D-051 requires an external penetration test before any production data; its
scope is fixed (auth and sessions, tenant isolation, file and import endpoints, Helm and
self-host) but no quote was collected. A paid GA also needs a legal entity that invoices,
and production hosting with backups (#488, #320). Six weeks remain; a pentest is usually
booked two to four weeks ahead and runs one to two weeks, plus fix time.

**Options**
- **A — commission the pentest this week** (collect two quotes, book the earliest slot),
  confirm the invoicing entity and the hosting budget; GA on 18 January if the report has
  no open critical or high finding.
- **B — keep 18 January for the GA, take customers on synthetic data only until the
  pentest report** (D-051 holds; invoices start after the report).
- **C — move the hosted GA** to the first date the pentest report allows.

**Recommendation** — **A**, with **B** as the fallback if no slot is available before
4 January: D-051 is a promise already made to the pilots and cannot be skipped.

**Cost of delay** — Very high. Every week without a booked pentest pushes the date at which
production data may enter the platform.

**Blocks** — taking production data on the hosted service; #1504 as a GA release; #1090.

### D-134 — Code signing for OpenRisk Desktop installers (#1582) · decided 2026-12-08
**Decided (owner, 2026-12-08)** — **B for now: no purchase.** Signing (Apple Developer
Program, Windows signing) is bought later, once the product has revenue.

**Question** — buy code signing so the desktop preview installs without SmartScreen and
Gatekeeper warnings, or ship unsigned?

**Options** — A: Apple Developer Program (99 USD/year) and Azure Trusted Signing (about
10 USD/month) or an OV certificate, signed preview on Windows, macOS and Linux. B: no
purchase, unsigned Linux and Windows preview, no macOS build.

**Consequence** — the 18 January desktop release, if any, is an **unsigned preview** for
Linux and Windows only, stated in the release notes; no macOS build is published (#1584
criterion 2, rule 12). The auto-update signature of #1584 does not depend on this purchase.

**Overturn by** — the owner buying signing; #1584 then signs from the next release.

### D-127 — Wave-P0 gates that do not block an open-source launch · raised 2026-11-24, decided 2026-12-08
**Decided (owner, 2026-12-08)** — **A, as recommended**: #340, #351, #346 and #232 do not
block 18 January and keep `priority:P1-high` (the wave-family P0 was already retired by
D-128, so no label changes). Each carries a comment naming this decision.

**Rationale (owner)** — the date does not move (option B was "keep them P0 and move the
date").

**Note** — the recommendation assumed D-125 (a). With D-125 (b) these four are hosted
hardening gates that the owner chose to ship without; they stay on the board right after
the launch, and no public claim covers them (rule 12).

**Overturn by** — relabelling the four issues; cheap.

**Raised by** — `/plan-milestone`. The meaning of the wave-family `priority:P0` (D-003,
"blocks the launch") changes by owner decision only.

**Context** — #340 (enterprise-scale benchmarks: 10 tenants, 500k evidence records),
#351 (real mobile and WebKit E2E), #346 (alert rules fired on a real Prometheus stack)
and #232 (WCAG 2.1 gate, subsumed by #339) carry `priority:P0`. Under D-125 (a) they gate
the hosted GA, not the open-source v1.1.0. Wave 7 holds 134 issues; only the launch keepers
left it.

**Options**
- **A — move the four to `priority:P1`**, comment "hosted-GA gate, D-125/D-127" on each,
  keep Wave 7 as the post-launch polish bucket.
- **B — keep them P0 and move the date.**

**Recommendation** — **A.** No `tier:` label changes in either option.

**Cost of delay** — Medium. The board keeps ordering work that does not ship on 18 January.

**Blocks** — the label change on #340, #351, #346, #232 (not applied).

### D-126 — Signing key of the sealed audit pack (#489) · raised 2026-11-24, decided 2026-12-08
**Decided (owner, 2026-12-08)** — **A, as recommended**: a per-instance Ed25519 key generated
at install, the public key published by the instance, a standalone offline verifier, Go
standard library only (`crypto/ed25519`). Two stages: export plus a SHA-256 manifest first,
signature second. If stage 2 misses 9 January, the release ships with the manifest only and
the claim matrix says so (rule 12).

**Rationale** — no spend, no new dependency, and a third party can verify a pack without
reaching our infrastructure.

**Overturn by** — before #489 stage 2 merges; after that, a key-format migration and an ADR.

**Raised by** — tech-lead sequencing review. Crypto design: agents may decide it under
D-089 with an ADR; it is listed here so the owner can overturn it.

**Context** — #489 (sealed audit pack) is on the launch critical path and asks for a
detached signature. The repository has no signing-key infrastructure: no Ed25519 or ECDSA
signer outside `internal/auth/token.go`. Undecided: whose key signs, how a self-hoster
generates and rotates it, how a third party verifies a pack offline.

**Options**
- **A — per-instance Ed25519 key generated at install**, public key published by the
  instance, standalone offline verifier script. Go standard library only (`crypto/ed25519`).
- **B — operator-supplied key** only.
- **C — hosted signing service.** Costs money; escalation required.

**Recommendation** — **A**, shipped in two stages: export plus a SHA-256 manifest first,
signature second. If stage 2 misses 9 January, v1.1.0 ships with the manifest only and the
claim matrix says so (rule 12).

**Cost of delay** — High. #489 is on the critical path; it must be refined by 28 November.

**Blocks** — #489 stage 2.

### D-125 — What 18 January 2027 is · raised 2026-11-24, decided 2026-12-08
**Decided (owner, 2026-12-08)** — **(b): 18 January 2027 is the hosted, paid GA**, against
the recommendation (a).

**Rationale (owner)** — the launch is a commercial one, not only an open-source release.

**Consequence recorded by po-openrisk** — D-051 says an external penetration test happens
before any production data enters the platform; a paid hosted GA takes production data. The
pentest, the legal entity that invoices, and the hosting spend are therefore launch
prerequisites. They spend money and are raised as **D-135** under Open. #1504 (v1.1.0 stable)
and #1090 (announce kit) are planned against a hosted GA.

**Overturn by** — choosing (a) before the announcement; nothing public depends on it yet.

**Raised by** — `/plan-milestone`. The GA date is the owner's (D-054 asked for it and
never received it).

**Context** — D-054 proposed 18 January as the GA. A paid hosted GA needs the external
penetration test of D-051, which has not been quoted yet, and a legal entity to invoice.

**Options**
- **(a) 18 January = open-source v1.1.0 stable + Design Partner pilots on synthetic data
  (D-051).** Hosted paid GA in Q2 2027, after the pentest.
- **(b) 18 January = hosted paid GA.**

**Recommendation** — **(a).**

**Cost of delay** — Medium. The pilots (#494) and the announce kit (#1090) are organised
around a date.

**Blocks** — #1504 (v1.1.0 stable cut), #1090.

### D-124 — Launch scope: reverse D-054 to option A · raised 2026-11-24, decided 2026-12-08
**Decided (owner, 2026-12-08)** — **C: keep every release train in scope**, against the
recommendation A. D-054 stands. Nothing moves out of `v1.0 — Launch` and no train is cut.

**Rationale (owner)** — the launch keeps its full promise; the board orders the work, the
owner accepts that trains may be partly done on 18 January.

**Consequence recorded by po-openrisk** — the measured load (about 92 PR-equivalents
against 90–110 of capacity, before the buffer weeks) does not fit; under rule 12 anything
unfinished on 18 January is not announced as shipped. The critical path #1450 → #489 →
#488/#233 keeps first place on the board (#815).

**Overturn by** — `gh issue edit <n> --milestone "<train>"` on the issues A would cut.

**Raised by** — `/plan-milestone` for `v1.0 — Launch` (milestone #21), po-openrisk with
tech-lead on sequencing. Reversing an owner decision is the owner's call.

**Context** — D-054 kept every release train in scope for January, against the
recommendation (A). On 2026-11-24, 7.5 weeks remain. 498 issues are open; about 240 are
created and 120 closed per month. Most of the Evidence Fabric engine already merged
(#553, #554, #555 slices 1–2, #811, #809, #487). The milestone holds 51 issues (about
92 PR-equivalents) against an estimated 90–110 of launch capacity.

**Options**
- **A — Trust + canonical-model GRC slice + Evidence Fabric.** Releases 1.3, 1.5, 1.6 and
  the vision issues come after the launch. Cut from the launch, kept in Release 1.4:
  #556 and the pack-upgrade chain #1484/#1487–#1489 (L+, plus licence clearance of ISO and
  SOC 2 text, #1479), #1451, #1456.
- **C — keep every train** (D-054 as decided). Does not fit; none of the trains finishes.

**Recommendation** — **A.** It is the path tech-lead measured as fitting:
#1450 → #489 → #488/#233 on the release candidate, about 2–2.5 sprints.

**Cost of delay** — High. Every week raises the risk that v1.1.0 ships without the install
and audit proofs a pilot tests first.

**Blocks** — nothing already applied is lost if overturned: issues moved into #21 go back
to their train with `gh issue edit <n> --milestone "<train>"`.

### D-133 — Remove the legacy SSE endpoints in the next release, not "1.2.0" (#527) · decided 2026-12-02
**Decided (agent, 2026-12-02)** — #527.

**Question** — #347 announced the removal of `/mitigations/events`, `/scanner/events` and
`/reports/{id}/progress` "in 1.2.0" in `docs/API_REFERENCE.md`, while the endpoints put
`Sunset: Wed, 02 Dec 2026` on the wire. The date has come, but the next planned release is
1.1.0 stable (D-125), not 1.2.0. Remove now, or wait for a 1.2.0?

**Options** — (a) remove now, so the first release after the sunset date drops them;
(b) keep them until a 1.2.0 is cut.

**Choice** — (a). RFC 8594 makes the `Sunset` header the machine-readable promise, and it
named a date, not a version; "1.2.0" was the release expected on that date. Only
pre-releases (1.1.0-rc.4 to rc.9) ever served the endpoints, and no stable release
did. No consumer was reported on #347, and none exists in the repository.
`/mitigations/events` is the only route that took an access token in a URL; keeping
it past its own sunset keeps that exposure for nothing. The scan and report successors
are polling. Push for those would come from `scan.*` and `report.*` realtime events, not
from restoring the routes.

**Overturn by** — reverting the #527 PR before 1.1.0 is tagged.

### D-131 — Ownership of body-addressed references and parent-addressed reads (#1520) · decided 2026-11-27
**Decided (agent, 2026-11-27)** — #1520, closes RR-02 and RR-12 of the D-130 register.

**Questions** — (1) does the workflow approver check also cover `PUT`; (2) what a
deactivated approver and a foreign or unknown approver answer; (3) which answer a
malformed id gets next to a foreign or unknown one; (4) which approval `entity_id`
types are validated.

**Options and choice**
1. `POST /governance/workflows` only, **or** `POST` and `PUT /governance/workflows/:id`.
   **Chose both**: a caller could otherwise create a clean workflow and then `PUT` a
   foreign approver, and RR-12 would not be closed. `PUT` checks only when the call
   supplies `steps`, so renaming a workflow does not fail on a member who left.
2. Approver with no member row in the caller's tenant: **404** (`user not found`, the
   same for a foreign and an unknown id). A deactivated member: **validation error**,
   as in delegations (`delegation_usecases.go`). The audit-log read route differs on
   purpose: a deactivated or removed member keeps 200 there, because auditors need the
   history that member left.
3. A value that is not a UUID (`risk_ids`, `approver_user_ids`, `framework_id`, a typed
   `entity_id`) is a **validation error**. A well-formed id that is foreign or unknown is
   **404**, with an identical status and body, so neither is an existence oracle.
4. Validate `risk_acceptance` (risks) and `compliance_control` (controls), both through
   the tenant-scoped finder. `security_exception`, `policy`, `access_request` and `vendor`
   stay **opaque labels**: no owning table or domain entity exists for them and no code
   reads `ApprovalRequest.EntityID` to join anything. An empty `entity_id` stays
   accepted. Adding an owning table later means adding the type to `checkEntity`.

**Reason** — a dangling foreign reference is one unscoped join from a leak (the
`category_id` leak fixed in #1319 worked that way). The check goes where the id enters,
before any write, so a refused request stores nothing. The use cases fail closed when a
lookup is not wired, instead of skipping the check.

**Not done here** — risk ids stored on incidents before this change, the postmortem
`firstRiskID` path that reads one, and `asset_ids` on `POST /incidents`.

### D-130 — Sign-off on the launch security test report and its residual-risk register · decided 2026-11-27
**Decided (owner, 2026-11-27)** — option **B+**: the register is signed for v1.0 on
condition that these close before the launch:
- RR-SCA-1, the reachable Go standard-library advisories (#1207, bump to go1.26.11);
- RR-03, the 17 `/rbac` routes the suite cannot reach (#1518);
- RR-12, foreign body-addressed references stored as is (#1520);
- #1521, every route that takes an id probed by the cross-tenant suite (RR-01, RR-04,
  RR-05, RR-06, RR-08, RR-09 and RR-SCOPE-1 brought to zero). The owner asked for
  every route to be tested. RR-04 and RR-09 are routes broken for every caller. Their
  repair is tracked in #1169 and #1519, and #1521's AC1 requires it (there, or in
  #1521 itself), so #1521 cannot close while they remain.

Every other row is accepted until its issue lands, or for the reason it states.

**Context** — `docs/security/SECURITY_TEST_REPORT.md`, at base `ae28a16f`, records:
- the live cross-tenant suite: 505 routes; 272 probed on Postgres; 176 route exemptions
  (66 with no id to name, 110 untested against a register row) plus 4 groups exempted
  as a whole; 57 auto-exempt;
- gosec, govulncheck, npm audit, and a ZAP baseline on a live stack.

Eight findings were fixed in #1319 (F1 to F8). F1, F2, F3 and F6 are cross-tenant leaks
with private advisories (GHSA-m6gp-q4m7-27c6, GHSA-3x9h-57v5-w5q3, GHSA-39cg-g3rv-985p).
The register has 19 rows.

**Options** — A: sign as is. B: sign on condition that RR-SCA-1, RR-03 and RR-12 close.
B+: B plus #1521. C: refuse.

**Reason** — RR-SCA-1 is a reachable crash and a one-line bump. RR-03 and #1521 cover
the routes the suite cannot see yet, and an unseen route is where the eight findings
came from. RR-12 has the shape of F2.

**Blocks** — closing #229 waits for the four conditions.

**Status (agent, 2026-11-27)** — RR-03 closed by #1518: registration now writes the
`tenants` row and the root's `user_tenants` row (Admin) in its transaction, and the 17
`/rbac` routes are in the live suite (15 probes, `POST /rbac/roles` exempt as having
no id to name, `DELETE /rbac/tenants/:tenant_id` exempt under the new RR-15: the
handlers ignore the path id). Three conditions remain: RR-SCA-1 (#1207), RR-12
(#1520) and #1521. The decision text above is unchanged. The counts in Context are the
report's at base `ae28a16f`; the report holds the current ones.

### D-129 — Cross-tenant suite pass criterion, test-only limits, and Immutable request strings · decided 2026-11-26
**Decided (agent, 2026-11-26)** — #1319, design by tech-lead.

**Questions** — (1) what counts as a pass for a cross-tenant probe; (2) may the suite
relax production settings to run; (3) how to close the fasthttp aliasing class found
by the suite.

**Options and choice**
1. Status only (404/403), **or** status plus a positive control (B's token must
   succeed on the same request), oracle equality (B's id answers as a random UUID),
   unchanged-object check, canary echo check and a clean tenant-guard log.
   **Chose the second**: a status-only probe passes vacuously when the route is
   broken for everyone. A 400 or 422 passes only when the probe allows it, with a
   register row.
2. Run on production limits, **or** raise the per-IP and per-tenant per-minute limits
   to 100000 and disable the auth limiters for the suite job only. **Chose the
   second**: about 1.5k requests from one IP would be throttled. The tenant guard
   stays on `enforce` and the MFA policy is the production one: nothing the suite
   tests is relaxed.
3. Copy with `strings.Clone` at each site that keeps a request string, **or** set
   `Immutable: true` on the Fiber app. **Chose `Immutable`**: the suite caught one
   such site (the scoring-config store) and once saw a foreign canary echo. Finding
   every other site by reading is not reliable. The cost is a few allocations per
   request. **Not measured:** no before/after benchmark of the hot path was taken.
   If one is ever needed, the per-request cost can be bought back by reverting to
   `strings.Clone` at sites found by reading, at the risk this decision avoids.

**Reason** — the launch gate needs evidence that cannot pass on its own, and a fix
for a class of bug, not one instance of it.

### D-128 — One label family: the wave labels are retired · decided 2026-11-24
**Decided (owner, 2026-11-24)** — supersedes D-003 ("keep both"). Implemented by #1508.

**Context** — D-003 made every issue carry two label families, the wave family and the
CLAUDE.md table. On 2026-11-24, 207 open issues carried a wave priority (109 of them
with no taxonomy priority), 13 carried `type:hardening`, 46 carried only a wave `area:`,
and five open issues were `priority:P0` and `priority:P1-high` at once (#229, #232,
#233, #340, #346). Nobody could say which one counted.

**Options**
- **A — keep both** (D-003 as decided).
- **B — one family, the CLAUDE.md table**, migrate every issue, retire the wave labels.

**Choice** — **B.** Mapping applied to every issue, open and closed:
- `priority:P1` → `P1-high`, `P2` → `P2-medium`, `P3` → `P3-low`.
- `priority:P0` → `P1-high`. The wave P0 meant "blocks the launch"; `P0-critical` means
  "production broken or exposed — work now" and would have sent GTM chores (#491–#494)
  and WCAG gates (#339) to the top of every brief.
- When an issue already carried a taxonomy label, it is kept and the wave label dropped.
- `type:hardening` is dropped when another `type:` is present; otherwise one type was
  chosen per issue (15 issues).
- A wave `area:` is dropped when a taxonomy `area:` is present; otherwise the area of
  the issue's main layer was chosen (59 issues, mostly epics in `tier:5-deferred`;
  refinement may correct them).

The retired labels stay in the repository (AGENT_RULES 7.2), described
`RETIRED (D-128) — use …`. `scripts/ready/check.mjs` accepts only table values, and
`scripts/board/derive.mjs` no longer reads the bare `priority:P[0-3]`. The original
labels of the 387 changed issues are posted on #1508.

### D-123 — Crosswalk unique index also holds the two control ids · decided 2026-11-20
**Decided (agent, 2026-11-20)** — for #1483, under D-089. ADR 0013 D4 to amend (the ADR is on PR #1482).
**Question** — ADR 0013 D4 puts a partial unique index `(tenant_id, pack_key, pack_item_key) WHERE pack_key <> ''` on
`control_crosswalks`. Nothing prevents one tenant from importing a catalogue into two of its frameworks, which gives two
links the same `pack_item_key`; the second import would be refused.
**Options** — (a) keep the ADR index and skip a link whose `pack_item_key` already exists: the second framework silently
loses its links. (b) Extend the index to `(tenant_id, pack_key, pack_item_key, source_control_id, target_control_id)
WHERE pack_key <> ''`: still leads on `tenant_id`, still covers deleted rows, one row per control pair. (c) Forbid two
frameworks with the same `catalog_key` per tenant: changes existing behaviour, and a unique constraint could fail on
tenants that already hold duplicates, which is not expand-only.
**Choice** — B, index `ux_control_crosswalks_pack_item` in migration 0091.
**Reason** — (a) loses data without a word; (c) changes behaviour and can fail a migration. (b) keeps the guarantees the
index exists for (tenant-first, deleted rows included) and refuses only a true duplicate of the same pair.
**Link tombstone** — a soft-deleted link blocks re-creation only when it carries provenance (`pack_key = 'crosswalks'`, same
`pack_item_key`, same control pair). A deleted manual link does not, as for controls; a live link of any origin still blocks
a duplicate. The manual creation path is unchanged.

### D-122 — Pack base hash: 64 hex characters, the hash-rule version is part of the hashed input · decided 2026-11-20
**Decided (agent, 2026-11-20)** — for #1483, under D-089. ADR 0013 D4 wording to amend (the ADR is on PR #1482, not on develop yet).
**Question** — ADR 0013 D4 says `pack_base_hash char(64)` is "SHA-256 of the canonical JSON of `pack_base`, prefixed by a
hash-rule version". A prefix cannot fit in 64 hex characters, and #1483 criterion 1 requires 64 hex characters.
**Options** — (A) widen the column and store `v1:<hex>`; (B) keep `char(64)` and put the rule version in the hashed input.
**Choice** — B. The stored value is the lowercase hex SHA-256 of `"openrisk-pack-base/v1\n" + canonicalJSON(pack_base)`.
Canonical JSON is `encoding/json` over the decoded document: object keys sorted, no insignificant whitespace, no HTML
escaping (`pkg/compliance/provenance.go`, `PackBaseHashRule`, `HashPackBase`). The hash is always taken from a decoded
document, never from the bytes Postgres `jsonb` returns, because `jsonb` reorders keys and adds spaces.
**Reason** — the column stays the shape the ADR and the migration fix; a future rule `v2` recomputes from the stored
`pack_base`, which every row carries in full, so no information is lost by keeping the version out of the stored value.
**Also recorded** — (1) the catalogue content versions live in the hand-written `pkg/compliance/catalog_content.go`, applied
by `register`, because three catalogue files are generated by `cmd/catalogsync` and a field written there would vanish at
regeneration. (2) The crosswalk unique index is decided in D-123.

### D-121 — Content packs (#1477): manifest, edition vs content version, provenance, upgrade merge rules, ISO 27001 editions · decided 2026-11-20
**Decided (agent: tech-lead, 2026-11-20)** — for #1477, under D-089. The rules are ADR 0013. No code, no migration, nothing irreversible, nothing that spends money.
**Question** — What is a content pack, how is its version identified against the standard's edition, what is recorded on imported rows, what does an upgrade do to added, changed, removed and tenant-edited content, and are ISO 27001:2013 and :2022 one pack or two?
**Options** — Format: (A) Go `Catalog` extended, (B) YAML/JSON pack files, (C) a new `Pack` type wrapping `Catalog`. Upgrade: (D) upstream overwrites, (E) never update existing rows (today), (F) field-level three-way merge against a stored base snapshot, conflicts left as the tenant has them. Editions: (G) one pack, two versions; (H) two packs, edition in the key.
**Choice** — A, F, H.
1. The pack is `pkg/compliance.Catalog`, extended; the manifest is its fields. Eight content kinds: requirements and controls required, mappings, risks, questionnaires, evidence expectations, assessment templates optional and imported per tenant with `tenant_id NOT NULL`; report templates optional and pack-resident (no row). Evidence expectations attach to the tenant's imported control (answers #1480 question 3).
2. `Catalog.Version` stays the edition (#1478's `catalog_version`). A new semver `Catalog.ContentVersion` is our content revision, stored as `compliance_frameworks.catalog_content_version`; a separate `CrosswalksVersion` is stored as `compliance_frameworks.catalog_crosswalks_version`, and a crosswalks-only bump makes an upgrade available. ADR 0008's catalogue `source_version` is the content version (pointer added in ADR 0008).
3. Every pack-written row carries `pack_key`, `pack_item_key`, `pack_version`, `pack_base` (snapshot of pack-managed fields), `pack_base_hash`, `pack_retired_in`, `pack_reverted_by`, expand-only, under a partial unique index leading on `tenant_id`, written only by the pack use case and absent from every input DTO. Legacy rows are matched by reference code on first upgrade, deleted ones included, never backfilled at boot, never overwritten when they differ, and a legacy row the tenant deleted stays deleted.
4. Upgrade: added inserted; changed upstream applied where the tenant did not edit; tenant edits kept; same field changed on both sides is an open conflict left as the tenant has it; removed upstream is retired, never deleted, status and evidence untouched; tenant-deleted rows are not re-created, while rows a revert soft-deleted (marked `pack_reverted_by`, also on the split `controls` row, which a revert touches only when no chain row hangs off it) are restored on re-apply; the undone upgrade carries `reverted_by_upgrade_id`. Preview before apply, persisted report (counts on the upgrade, lines in append-only items), one transaction for the whole apply with the framework and its crosswalk-paired frameworks locked in id order and conditional row writes, revert of the latest non-reverted upgrade from stored before-images, same versions re-import writes nothing. Permissions: `compliance:frameworks:create` to apply, plus the caller's own key for every other module written (`risks:create`, `vendors:manage`, `compliance:controls:delete` for a revert); a missing key skips that kind, which stays pending in `compliance_frameworks.catalog_pending_kinds` until a permitted caller applies it; revert and resolution check the module's update or delete key.
5. `Review` gains `ContentVersion`; content past the reviewed version shows `unreviewed` (D-120).
6. ISO 27001:2013 and :2022 are two packs: edition moves are #325 migrations along crosswalks, never upgrades.
**Reason** — B adds a dependency or loses the typed catalogue tests; C renames every caller for nothing. D destroys tenant work (#556 criterion 4); E leaves known-wrong citations in audit files; F is the only option where a tenant keeps its wording and still receives an upstream citation fix on the same row. G would turn an upgrade into an edition migration keyed on reference codes that the 2022 edition renumbered, and `CrosswalksBetween` refuses a self-crosswalk, so edition-to-edition mappings (#325) need two keys. Score Engine and SmartScore are untouched; no new dependency.
**Overturn** — amend ADR 0013 before the first follow-up ("pack content version, changelog and per-row provenance", to open) merges; after that, any change to D4 columns is a new expand-only migration.

### D-120 — Catalogues without a review sign-off: review them, or show "not reviewed" at import · decided 2026-11-18
**Decided (agent: po-openrisk, 2026-11-18)** — for #1190, under D-089.
**Question** — 17 catalogues are `Available: true`, and the contract in `backend/pkg/compliance/catalog.go` says
that flag means a compliance-competent reviewer verified the content. No record of any review exists in the
repository. Do we review all of them first, or ship an honest visible state?
**Options** — (A) review every catalogue before anything else; (B) keep them importable, record a review status
per catalogue, show "not reviewed" at import; (C) flip `Available` to false for every unreviewed catalogue.
**Choice** — B.
1. `Catalog` gets a `Review` block with `Status` (`unreviewed` | `structure_reviewed` | `reviewed`), and for any
   status other than `unreviewed`: date, reviewer, source documents, URL, and written gaps. `Available` keeps one
   meaning: importable. Its doc comment is rewritten so it no longer promises a review.
2. All 17 catalogues start `unreviewed`. No sign-off is written without a committed review record (#1469),
   because inventing a reviewer or date breaks Rule 12.
3. A test fails when `Available: true` and `Status` is empty, or when a non-`unreviewed` status lacks a field.
4. The picker shows the status and asks one confirmation for non-`reviewed` catalogues (#1468).
**Reason** — A is not an agent's call to make: it needs a human legal reviewer and cannot be scheduled.
C removes 13 catalogues from tenants who rely on them, breaks crosswalk coverage and contradicts claim C-005,
for no gain in honesty that a visible state does not give. B is reversible and spends nothing.
**Overturn** — change a status in the catalogue file; or set `Available: false` for one key.

### D-119 — Control status engine (#555): vocabulary, precedence, freshness windows, budget, cache, triggers, score readers · decided 2026-11-18
**Decided (agent, 2026-11-18)** — tech-lead design gate of #555, D-089, on top of ADR 0008 D4/D6, D-108 Q4/Q6, D-113 and D-118. The rules are ADR 0012. Nothing irreversible and nothing that spends money. The one new table is additive and expand-only. The owner may overturn any point.

1. **Vocabulary.** Options: #555's four values, or four plus `not_applicable`. **Chosen: five**, `pass` · `fail` · `insufficient_evidence` · `exception_active` · `not_applicable`. Reason: an out-of-scope control otherwise reads `insufficient_evidence` forever, and ADR 0003 already excludes `not_applicable` from both sums.
2. **Precedence.** Not live in the tenant: ErrNotFound. `not_applicable` first. Underlying status: any in-scope test whose latest result is `fail` (any age) gives `fail`. Otherwise, if at least one test exists and every one is a supported fresh pass, `pass`. Otherwise `insufficient_evidence`. An exception `ActiveAt(now)` turns a non-pass into `exception_active`. It never turns into `pass`, and it never hides a `pass`. An expired, revoked or not-started exception is not credited. The underlying status is always returned. Options rejected: an active exception overriding a pass (hides the truth); a stale fail decaying to unknown (loses a known failure).
3. **What a pass needs.** The latest result, by D-118's order, must be `pass` and fresh. A `user_entered` result, which is every HTTP result today, must also carry at least one fresh covering evidence on that same result. Covering means accepted, unexpired, and for a file, hashed (D-118 point 8). Options: any pass counts, or a pass needs evidence. **Chosen: needs evidence when a person typed it.** Reason: #555's auditor persona, "computed, not asserted". Control-level (transitional) evidence feeds freshness and sources and never makes a pass. Stated consequence: legacy split controls read `insufficient_evidence` until they have a test.
4. **Freshness window.** Options: per control, per test, a tenant default, or a platform default. **Chosen:** the test's `cadence` for its latest result and for the evidence on that result, with `P90D` when the test has no cadence. Control-level evidence gets `P365D`. The grace is a tenth of the window. `observed_at` later than now + 5 min is not fresh. There is no tenant override in this slice: it needs a settings field, UI and its own tenant-isolation review, and the defaults are constants in one file. The percentage is fresh signals over counted signals. Rejected evidence is excluded from both, and there is 0 % with 0 counted.
5. **Budget (criterion 5).** **Kept as written:** one control computed in at most 5 queries, and p95 under 150 ms. The number of queries is asserted in CI by a GORM callback counter, on SQLite and on Postgres when `DATABASE_URL` is set. The p95 comes from a Postgres test over the dev seed plus a heavy fixture control (5 implementations × 4 tests × 50 results, 40 evidences, 3 exceptions, 10 risk edges), 200 runs, p50/p95 printed. It asserts the number only with `OPENRISK_PERF=1`, so it cannot become a flaky CI gate, and the run is pasted on the issue. The recompute count is asserted in CI: one evidence write covering 2 of 100 controls recomputes exactly those 2.
6. **Cache.** Options: no cache, a cache read by the endpoint, or a cache written by the engine and not read by users. **Chosen: the last.** The endpoint computes live in one read-only snapshot. `control_status_evaluations` has the primary key `(tenant_id, control_id)` and `tenant_id uuid NOT NULL`. It is registered in `security/isolation/tables.go`, has no route and no DTO, and is declared both in a new expand-only SQL migration (0089; #1456, still needs-refinement, takes the next free number) and in the GORM model, with the same checks, so a DB_HOST boot builds the same table. There is no backfill: the worker fills it cold.
7. **Trigger.** Options: a synchronous recompute in the writer, a post-commit hook, the realtime outbox, or a stale mark in the writer's transaction. **Chosen: the stale mark.** Reason: one `UPDATE` per write, and it cannot be separated from its commit. A deleting write marks before it removes the edges it resolves through. The worker claims stale rows, due rows (`next_change_at <= now`) and cold controls through `tenantguard.CrossTenant` with a stated reason, the `ListExpiring` precedent. It clears `stale` on claim, recomputes through the tenant-scoped loader with the row's own `tenant_id`, and upserts guarded by `evaluated_at`. The claim leases the rows it takes (`next_change_at` = claim instant + 5 minutes, so a crash is retried and two replicas do not share a row) and creates a placeholder row for a control with no row (`evaluated_at` = epoch means never computed), so a write during the computation has a row to mark; a write committing while that insert is uncommitted finds none (cache only, milliseconds wide). A mark locks its rows in `control_id` order, and the boot reconciler is a known unmarked writer, tracked in a follow-up.
8. **Score readers (D-108 Q6).** **Chosen: a separate issue, #1465** (`status:needs-refinement`). Reason: re-pointing moves `ResidualRisk` and SmartScore, which #555's Scope OUT freezes. Point 3 would also drop every legacy tenant's coverage on upgrade without a transition rule, and that rule is a formula decision needing its own ADR. D-108 Q4's reconciliation of `compliance_controls.status` with `declared_status` moves there too.
9. **Route.** `GET /compliance/internal-controls/:controlId/status` with `compliance:controls:read`. The use case checks again, and a missing tenant is 401 through `Caller.authorize`. An exact isolation registry entry is added. There is no POST: a read is already a recompute. Criterion 6's "triggers a recompute" is proven by a tenant-B write leaving tenant A's row untouched.

**Reversible** — the route is one line. The table has no reader outside the engine and can be dropped. The windows and the pass rule are constants and one function.

### D-118 — Control test results API (#1416): routes, executed_by, observed_at, evidence on a result, evidence integrity in coverage · decided 2026-11-17
**Decided (agent, 2026-11-17)**, for #1416 (#553 slice S5), D-089, on top of D-108, D-115, D-116 and D-117. Nothing irreversible, nothing that spends money, no migration (the tables are 0086's). The owner may overturn any of them.

1. **Routes.** D-108 Q10 as written, plus one read for "last tested": `POST /compliance/tests/:testId/results` (201), `GET /compliance/tests/:testId/results` (newest first), `GET /compliance/tests/:testId/results/latest`, `POST /compliance/tests/:testId/results/:resultId/evidence` (201 when the edge is created; 200 with the stored edge, not the new one, when the pair already exists, and no second audit entry). A `GET .../results/:resultId` and `GET .../results/:resultId/evidence` are added only if AC1's read-back needs them. No PATCH, PUT or DELETE under results (D-108 "Also decided"). `results/latest` is registered before any `results/:resultId` route. Permissions are D-108 Q9's: read `compliance:controls:read`, record `compliance:controls:update`, attach `compliance:evidences:create`; the use cases check again. Every read and write resolves the parent chain (test, implementation, control) live in the tenant (D-117 point 2). **Latest with no result:** 404 with the stable code `control_test.no_result`, distinct from the 404 of an unknown test, so a client tells "never run" from "no such test". Options were 200 with a null body (an untyped top-level null in the generated client) or 204 (no body to read the code from).
2. **Order.** The results list and "latest" order by `observed_at DESC, recorded_at DESC, id DESC`: "last tested" is when the test ran against the world, ADR 0008 D4's freshness rule, not when it was typed in. A canonical `ControlTest` projection, when one carries `results`, keeps D6's order (`recorded_at` ascending, newest last), which `ControlTest.Validate` checks. No `DISTINCT ON`; `ORDER BY ... LIMIT 1`, so the SQLite suite runs too.
3. **`executed_by`.** The body is flat: `outcome`, `observed_at`, `note`, optional `executed_by` (a user id). Omitted, it is the caller. Another user is accepted only as a member of the caller's tenant (`OwnerValidator`), else ErrValidation. The kinds `system` and `vendor_contact` are not settable over HTTP. `provenance.actor` is always the session user, so a result recorded on behalf of someone else still says who typed it.
4. **`observed_at`.** Required (ErrValidation when missing, D4). Normalised to UTC (A8). More than 5 minutes after the server clock is ErrValidation: a test cannot have run in the future, and the margin absorbs client clock skew. No lower bound: recording an old run is legitimate, and D4 judges freshness on `observed_at`, so it cannot make a control look tested today.
5. **Note.** Optional, capped at 10000 runes in the use case (`checkLongText`, as D-117 point 7).
6. **Attaching evidence.** The evidence must resolve `WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`, and the result must be a result of this test in this tenant (`control_test_results WHERE tenant_id = ? AND test_id = ? AND id = ?`); any miss, including another tenant's evidence or another test's result, is ErrNotFound (404). Review status and expiry are not checked at write: the coverage probe decides what counts, at the instant it is asked. The edge is `ControlTest --evidenced_by--> Evidence`, qualifier = the result id (D-108 Q15, A9), one row per (result, artifact).
7. **Envelope and ids.** As D-117 point 6: id, tenant, source (`openrisk_user`), confidence (0.70) and provenance (`manual_entry` by the session user) are set by the server, and the DTOs have no field for them. A manual result's `source_id` is its own id (unique `(tenant_id, test_id, source, source_id)`); the edge's `source_id` is the edge's own id, the `appliesToEdge` pattern. The edge is idempotent on D5's key, not on `source_id`. Audit: each write appends its `audit_events` row on its transaction, `entity_type` `control_test_result` and `entity_id` the result id for both the record and the attach (the attach entry names the evidence and the edge, as `link_requirement` audits on its from-side owner), and the handler calls `markJournaled` (D-116 point 8).
8. **Evidence integrity in coverage** (carried by the owner from the devsecops review of #1414). Question: `evidence_required` (D-108 Q16, D-116 point 6) counts live, accepted, unexpired evidence; tampered files (detected only at download, D-115) and legacy files never hashed (pre-#554, no backfill by D-115) both still count. Options: (a) persist an integrity verdict written by the download path on a hash mismatch and exclude it; (b) require `content_hash <> ''` for file-backed evidence in the probe; neither alone covers both cases. **Chosen: both, split by where each belongs.**
   - **(b) lands in #1416, in the control-chain probe only.** `hasLiveEvidence` adds `AND (ev.file_ref = '' OR ev.content_hash <> '')`, which is exactly "not `unhashed`" in `Evidence.DeriveIntegrity`: a link or a statement still counts, a file counts only with a hash. This amends D-108 Q16 and D-116 point 6, which said the probe is the predicate `GetControlByID` uses: the probe is now stricter. Reason: this is the slice that gives user-created controls their first `evidenced_by` path, so from here a file with no integrity anchor would let a person claim `implemented` on proof nobody can verify, which is ADR 0008 D4's "an absent signal never reads as a good one". The probe gates a declared-status transition only; it feeds no score and no dashboard, so no number moves (criterion 11 of #553 holds) and an already implemented control is never blocked on re-save. The refusal keeps the code `evidence_required`. As implemented, the body's `error` stays that code (every `internal_control.*` answer carries its code there and the existing tests assert it), so the sentence "a file must carry an integrity hash" lives in `docs/openapi.yaml` (create, update and the attach route), not in the response text. The same probe also counts a test-level `evidenced_by` edge only when its qualifier is a result of that test, in the tenant, with outcome `pass`: evidence attached to a `fail` or `inconclusive` result does not unlock `implemented`, and a test-level edge with no qualifier counts for nothing (none can be written: D5 requires the qualifier and the mirror and reconciler write control-level edges only). Added after the devsecops review of #1416. The remedy for a legacy file is to upload it again, which hashes it; a backfill stays refused (D-115). The legacy predicates (`gorm_compliance_repository.go`, `coveringPredicate`, `gorm_posture_repository.go`) are not changed here: the posture one feeds the ADR 0003 residual, a score reader that moves only with #555 (D-108 Q4).
   - **(a) is #1456** (`status:needs-refinement`): an additive verdict column (migration 0089 plus its `prepare.go` mirror), written by `Service.Download` on a mismatch with the tenant in the WHERE, excluded by the probe, by `Evidence.Covers` and by `coveringPredicate`, and exposed as `integrity: failed`. Reason it is not in #1416: it is a migration, a write on the evidence read path and a change to four shared coverage predicates, in the evidence module, none of it in #1416's results scope or its ~1,100-line estimate; and detection still waits for a download, so its sweep question (#380) needs refinement first. Until #1456 ships, a file whose hash mismatch was already detected still counts in the probe; that residual is stated, not hidden.

**Reversible** — routes and permissions are one line each in `main.go`; point 8's probe clause is one line in `hasLiveEvidence` and can be dropped without touching a stored row.

### D-117 — Control implementations and test definitions API (#1415): routes, delete cascade, applies_to targets, audit · decided 2026-11-16
**Decided (agent, 2026-11-16)**, for #1415 (#553 slice S4), D-089, on top of D-108 and D-116. Nothing irreversible, nothing that spends money, no migration (the tables are 0086's). The owner may overturn any of them.

1. **Routes.** D-108 Q10 as written: `GET|POST /compliance/internal-controls/:controlId/implementations`, `GET|PATCH|DELETE /compliance/implementations/:implementationId`, `GET|POST /compliance/implementations/:implementationId/tests`, `GET|PATCH|DELETE /compliance/tests/:testId`. Permissions are D-108 Q9's, no new key: `compliance:controls:{read,create,update,delete}` by verb, the use cases check again.
2. **Delete cascade.** Options: hard delete, soft delete of the row only, or soft delete with a cascade. **Chosen, consistent with D-116 point 5:** deleting an implementation is a soft delete (`UPDATE deleted_at` with `tenant_id` in the WHERE) that also soft-deletes its live tests in the same transaction, one `audit_events` entry per row. Its `applies_to` edges are kept (A10.3: an edge is live when both ends are, and every reader joins on the live asset). Deleting a **control** is S3's use case and is not changed, so it does not cascade; instead every implementation and test read and write resolves its parent chain (test, implementation, control) live in the tenant, and a child of a deleted control reads as ErrNotFound. Reason: a test row must not outlive its implementation as a live record for #1416 and #1417 to join on, and S3's delete must not be edited in this slice.
3. **Replacing targets.** `PATCH` with `applies_to` REPLACES the set; it must not be empty (an update never leaves an implementation without a target, D-108 Q12). Every stored `applies_to` edge the replacement does not want is hard-deleted (A10.3), **including an edge to a soft-deleted asset** that readers no longer see, so a restored asset cannot bring a dropped link back; the repository reads those edges straight from `canonical_edges` with the tenant, and the audit entry's before set lists them. Added ones are resolved in the tenant first; the one `audit_events` entry of the write carries the before and after target sets and `applies_to` in `changed_fields`, which is the journal A10.3 asks for. The row, the edge changes and the entry are one transaction and the implementation row is locked (`FOR UPDATE` on Postgres) so two edits serialise. Creating an implementation locks its control row and creating a test locks its implementation row the same way, so a concurrent delete cannot leave an undeleted orphan child. The cascaded test entries of an implementation delete carry the full test snapshot as their before image.
4. **Targets are assets only in v1.** The body takes `applies_to: [{type?, id}]`; `type` may be omitted or `Asset`, anything else (System, Service: no model, #1217) is ErrValidation. At most 100 targets, duplicates collapse. The edge triple `applies_to` ControlImplementation to Asset is already in the D5 vocabulary. The shared resolver gains `Asset` (`assets`, soft-deletable, `tenant_id`) and `ControlImplementation`: `WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`, absent, deleted and foreign all ErrNotFound (404, never 403).
5. **implemented_by and tested_by are fields** (A10.4): `control_id` and `implementation_id`, immutable after creation, never edge rows.
6. **Envelope.** As D-116 point 10: id, tenant, source (`openrisk_user`), confidence (0.70) and provenance (`manual_entry` by the session user) are set by the server; the body DTOs have no field for them, so a body that carries them changes nothing. `observed_at` stays null (an implementation until it is confirmed, a test definition always, D4). The `applies_to` edges carry the same envelope.
7. **Free text caps in the use cases**, not in `canonical`: description, checks, procedure, pass_criteria 10000 runes; collector 255 and cadence 32 because those columns are `varchar(255)` and `varchar(32)` and a longer value must be a 400 and not a database error.
8. **Audit.** As D-116 point 8: each write appends its row on the write's transaction, `entity_type` `control_implementation` or `control_test`, and the handler calls `markJournaled`.
9. **Results and evidence** are #1416, gaps #1417; neither is created or read here, and the test view has no `results`. An automated test can be defined (a collector name), no collector runs (#554).

**Reversible** — routes and permissions are one line each in `main.go`; the cascade is one UPDATE in the repository and can be replaced by a read-through only without touching a stored row.

### D-116 — Internal control library and requirement links API (#1414): routes, permissions, split controls, evidence, audit · decided 2026-11-16
**Decided (agent, 2026-11-16)**, for #1414 (#553 slice S3), D-089. Ten points the design and its security review left open. Nothing irreversible, nothing that spends money, no migration. The owner may overturn any of them.

1. **Route prefix.** Options: D-108 Q10's `/compliance/internal-controls`, or #1428's unprefixed `/controls/...`. **Chosen: `/compliance/internal-controls[/:controlId]`**, with `/compliance/internal-controls/:controlId/requirements[/:requirementId]` for links and `GET /compliance/controls/:controlId/internal-controls` on the requirement side (`:controlId` there is the legacy requirement id). #1428's `/controls/:id/exceptions` is left as is: renaming a shipped route is out of scope. Reason: Q10 was decided first and the compliance prefix is where a client already looks.
2. **Link and unlink permission.** Options: `create`/`delete` of controls, or `update`. **Chosen: `compliance:controls:update`**, the control-mappings precedent (`main.go`): a link edits what a control addresses, it neither creates nor deletes a control.
3. **Split controls.** Options: hide them, or treat them as controls. **Chosen: they are controls.** The library lists them and a requirement read shows them next to user-created ones; every item exposes its envelope (`source`, `confidence`, `provenance`, actor `system`/`control_split`) so a reader tells them apart. Reason: hiding them would make a requirement read return no control for every legacy row, and AC2 needs one answer.
4. **Unlinking a split control's own edge.** Options: a durable tombstone, or refuse. **Chosen: refuse with ErrConflict (409, `internal_control.split_link_is_managed`)** for the pair (requirement, `ControlIDFor(requirement)`), because `Reconcile` re-inserts it at boot and the unlink would silently revert. The control is resolved in the caller's tenant first, so the 409 is answered only for a control the tenant owns; a foreign or absent control is 404. Every other link is freely unlinkable (hard delete of the edge, `tenant_id` in the WHERE). A tombstone is a new table and a reconciler change; it can replace the refusal later behind the same route.
5. **Deleting a control.** **Chosen:** a split control is refused with ErrConflict (`internal_control.split_control_is_managed`), its lifecycle follows its legacy requirement (D-108 Q8). A user-created control is soft-deleted (`UPDATE deleted_at` with `tenant_id` in the WHERE, never `Delete(&ControlRow{})`, which is a hard delete). Its edges are kept and readers filter on the liveness of both ends (A10.3, D-112).
6. **`evidence_required` (D-108 Q16).** **Chosen as written:** moving `declared_status` INTO `implemented`, creation with `implemented` included, needs at least one live, accepted, unexpired evidence reachable by an `evidenced_by` edge from the control, or from a live test of a live implementation of it (both tables exist, so both paths are read, with the tenant, in the write's transaction). Re-saving an implemented control is never blocked. The refusal is ErrValidation, code `evidence_required`. **Consequence, stated plainly:** in this slice nothing writes an `evidenced_by` edge from a user-created control, so such a control cannot be created as `implemented`, nor moved into it, until #1416. That is the rule applied honestly, not a defect. A split control with a carried evidence link can.
7. **`applicability_review_pending`.** **Chosen:** never body-writable (the DTOs have no field for it). On an edit, when the stored control has the flag and the write supplies a non-empty `applicability_justification`, or makes the control `applicable`, the server clears it in the same write (A10.1). A pending control accepts an empty justification until then. The comment in `canonical/control.go` now says the split sets it and the server clears it; no request sets it.
8. **Audit.** **Chosen: the #1428 pattern applies cleanly.** Each write appends its `audit_events` row on the write's transaction (`AppendTx`) and the handler calls `markJournaled`, so the audit-mutations middleware adds no second entry. A link that was already there changes nothing, writes no entry, and is recorded by the middleware as the HTTP request it was.
9. **Free text.** `description`, `objective` and `applicability_justification` are capped at 10000 runes in the create and update use cases (ErrValidation, `<field> is too long`), not in `canonical.Control.Validate`, which would make the legacy split skip a requirement with a long description.
10. **Ids and body.** **Chosen:** `uuid.New()` on the server for a user control (never `ControlIDFor`, which is the split's public id); the body is decoded into DTOs, so `id`, `tenant_id`, `source`, `confidence`, `provenance` and `applicability_review_pending` in a body are ignored (AC4). The actor of a user write is `{user, <session user>}` with method `manual_entry`, never the split's `{system, control_split}`; confidence is `canonical.DefaultConfidence` (0.70).

**Reversible** — routes and permissions are one line each in `main.go`; the refusals in 4 and 5 can be lifted by a tombstone or a lifecycle rule without touching a stored row.

### D-115 — Evidence record integrity (#554): hash, verify-on-read, collection method, assurance table · decided 2026-11-16
**Decided (agent, 2026-11-16)** — under D-089, for #554, after D-114. Nothing irreversible; no money; the migration only adds columns. The owner may overturn any point.

**Round 1 (reviewers: devsecops, compliance-officer, code-reviewer)** amended points 6, 9, 10 and 12 and added 16-18 below.

**Choices**
1. **Cross-tenant (AC8).** Get, download, update and delete of another tenant's evidence answer `ErrNotFound` (404, never 403). The tenant-wide list returns an empty set. The control-scoped list answers 404 through the control lookup.
2. **Unverified (AC9).** An empty `content_hash` means unverified. Download sets `X-Evidence-Integrity: verified|unverified` (`verified` only after the re-hash matched). Get and List expose a derived read-only `integrity`: `hashed`, `unhashed` (a file with no hash), `none` (a link or statement, no file). **Residual risk, accepted:** a database edit that blanks the hash reads as unverified, not as a failure. Closing it needs immutable storage: #380 (WORM).
3. **Audit event.** `EntityType "evidence"`, new `AuditActionIntegrityAlert = "integrity_alert"` (15 characters, fits `varchar(24)`), summary `evidence.integrity_alert: ...`. It carries tenant, actor, evidence id and the first 12 characters of the expected and observed hashes, never content.
4. **Audit port.** A narrow `IntegrityAudit` port on the evidence `Service` through `WithIntegrityAudit` (`NewService` unchanged), backed in `main.go` by the audit chain `Append`. If `Append` fails it is logged (zerolog, no secret, no content) and the integrity error is still returned.
5. **Actor.** `Download(ctx, tenantID, actorID, id)`; the handler passes the authenticated user.
6. **Method default and trust.** `collection_method`, collector identity and signature are client-asserted over HTTP, so a human session may only use `manual_upload` or `attestation`. `automated_collector` and `api_pull` sent over HTTP answer `ErrValidation` ("reserved for a server-side collector"). Omitted, the method is `manual_upload` on the HTTP path (a `source` label never implies an automated method); `attestation` only when explicit. The domain keeps the rule that an automated method needs `collector_ref` (AC7) for a future server-side ingest; the service distinguishes the two paths with an unexported `CreateInput.serverCollected` flag the handler cannot set, and no ingest entry point exists yet. `CollectionMethodForSource` is kept unchanged for the migration and `prepare.go` backfill of legacy rows, where every `EvidenceSource` value maps.
7. **Two axes.** The collection method is distinct from the canonical source class. ADR 0008 D7's source mapping is untouched (A11).
8. **Base values only.** The table holds the BASE (unreviewed) confidence and assurance. The review uplift stays in the canonical envelope confidence and is outside AC6.
9. **Table.** Assurance `high > substantial > moderate > low > minimal`. One pure function (`domain.methodProfiles`, `AssuranceFor(method, signaturePresent, signatureVerified)`), derived on read, no stored column. The base per method is reached ONLY with a verified signature, which does not exist yet; a signature present but unverified sits one level below base; no signature sits two levels below (floor `minimal`). `high` is therefore unreachable today, and over HTTP the maximum is `moderate` (a signed attestation).

| Method | Base (verified signature) | Signature present, unverified | No signature | Base confidence (canonical class default) |
|---|---|---|---|---|
| automated_collector | high | substantial | moderate | 0.80 (automated_scanner) |
| api_pull | high | substantial | moderate | 0.60 (connector_import) |
| attestation | substantial | moderate | low | 0.50 (third_party_attestation) |
| manual_upload | moderate | low | minimal | 0.70 (user_entered) |

   AC3 (unsigned lower than signed) holds for all four methods: the fifth bottom level `minimal` (decided by the orchestrator under D-089) keeps `manual_upload` from colliding at the floor.

   `manual_upload` assurance is strictly lower than `automated_collector`. On confidence, `manual_upload` (0.70) is lower than `automated_collector` (0.80) and each value is within its class ceiling. `api_pull` (0.60) and `attestation` (0.50) sit below `manual_upload` because their class defaults do, which is the canonical rule and not changed here.
10. **Collector.** `collector_kind` in `user | connector | job`; `collector_ref` 1-128 characters `^[A-Za-z0-9._:@/-]+$`, an identifier, never a credential. Over HTTP the collector is forced to kind `user`, ref the authenticated user id, whatever the client posted. A kind without a ref is rejected. Connector and job kinds exist for the future server-side path only.
11. **Observation.** `observed_from` and `observed_to` are optional and both default to `collected_at`, stored explicitly. `observed_from <= observed_to <= collected_at`, checked on Create and on Update (again when `collected_at` moves). Both are editable; `content_hash` and `hash_algorithm` are never in the repository Update column list. Legacy backfill: both = `collected_at`. Canonical `observed_at` stays `collected_at`.
12. **Signature.** Optional, base64, at most 8 KiB decoded; `signature_algorithm` at most 32 characters and required with a signature. The JSON carries `signature_present` (bool) and `signature_verified` (always false for now), never the signature bytes. Stored, never verified.
13. **Whole blob.** Download reads the whole blob (at most 3 MiB for an upload; a legacy blob may exceed it) and verifies the full hash BEFORE any byte is sent; the storage handle is closed.
14. **Down migration** drops only the nine new columns. `prepare.go` mirrors the backfill (gated on the column being absent, idempotent, Postgres only, `tenantguard.CrossTenant`).
15. **Error.** `NewEvidenceIntegrityError`: wraps `ErrConflict`, HTTP 409, stable code `evidence_integrity_mismatch`; FR and EN strings in `frontend/src/locales`. Hash: SHA-256 hex over the exact bytes saved, computed server-side before Save, `hash_algorithm` `sha256`; a client-sent hash is ignored.
16. **Assurance is not eIDAS.** The assurance scale is internal to OpenRisk. It is NOT an eIDAS (Regulation (EU) 910/2014) level of assurance, nor a qualified signature or seal level, and must not be presented as one.
17. **What each axis measures.** `assurance` measures provenance: how the proof was collected and whether it is signed. `confidence` is the inherited canonical source-class default of the content (the class the method is nearest to). They are independent, which is why `api_pull` can have higher assurance and lower confidence than `manual_upload`.
18. **Update.** `Update` can change `source_detail` and the observation period but never `source`, `collection_method` (its own axis), the collector, the signature, `content_hash` or `hash_algorithm`. **Audit visibility:** `integrity_alert` is in `audit_events` and readable by a tenant admin or root through `GET /governance/audit-events?action=integrity_alert` (tenant-scoped). Download also buffers at most 64 MiB; above that it fails with an internal error and serves nothing. The alert is appended with a context detached from the request cancellation (5 s timeout).

**Not done, by scope** — chain of custody (#1450), UI (#1451), WORM (#380), freshness against cadence (#379; so no `TestEvidence_Expired`), signature verification, backfill of legacy hashes (a hash of today's bytes would certify whatever is on disk now).
**Reversible** — yes: columns are additive; the tables are constants in one file.

### D-114 — Evidence Fabric: who owns the storage layer, #554 or #380 · decided 2026-11-16
**Decided (po-openrisk, 2026-11-16)** — under D-089, for #554.
**Question** — #554 (evidence record) and #380 (tamper-evident vault) both claim hashing, chain of custody and integrity verification. One must own the storage layer.
**Options** — A: #380 owns storage, #554 waits for it. B: #554 owns hash-at-ingest, verify-on-read and custody on the existing `pkg/storage.Storage` port; #380 is narrowed to immutable (WORM) backends, versioning and retention. C: merge the two.
**Choice** — B. ADR 0008 already assigns hash, observation period and custody to #554; #380 has no acceptance criteria that can be tested as written; the blockers of #554 (#541, #553, #813) are closed, so it can start now. A would hold the Evidence Fabric behind an unrefined issue; C makes an L-sized issue that cannot ship narrow.
**Consequence** — #554 (record, hash, verify), #1450 (append-only custody, chained into the audit trail), #1451 (UI). #380 stays `needs-refinement` and is re-scoped to WORM backends, versioning, retention, after #554 merges. Freshness against a control's cadence stays with #379. Signature verification (key management) is a later crypto decision.
**Reversible** — yes; no data or money involved.

### D-113 — Control exceptions (#1428): how long one may run, and whether one can be backdated · decided 2026-11-16
**Decided (agent, 2026-11-16)**, for #1428. The issue forbids an open-ended exception but gives no maximum, and says nothing of a start in the past.

**Question** — what is the maximum length of a control exception, and can its start be backdated?

**Options**
- Length: no bound / 1 year / 3 years / a per-tenant setting.
- Start: allow backdating / refuse it.

**Choice** — `expires_at` at most 366 days after the caller's instant, fixed for every tenant (`domain.ControlExceptionMaxHorizon`, code `control_exception.expires_at_too_far`). `starts_at` not earlier than 5 minutes before the caller's instant (`domain.ControlExceptionStartSkew`, code `control_exception.starts_at_in_past`).

**Reason** — with no bound, a date of 9999-12-31 is an exception that never ends, which is what the issue forbids. One year makes the exception a decision that is reviewed and renewed; three years leaves a waiver unreviewed through a full audit cycle. A per-tenant setting adds a configuration surface, and a tenant could raise it to "forever"; it can be added later without breaking this default. A backdated start would let an exception cover a period already past, and once #555 reads `ActiveAt` it would rewrite the control's history. The 5 minutes only absorb clock skew between client and server.

**Reversible** — both are constants plus a test row each; a per-tenant horizon, if asked for, replaces the constant behind the same code.

### D-112 — Mirroring the legacy requirement, evidence-link and risk-mapping writes onto the control chain (#1413) · decided 2026-11-13
**Decided (agent, 2026-11-13)** — follow-up to D-108, slice S2 of #553. The orchestrator's design
gate for #1413, seven questions. Nothing irreversible, nothing that spends money, no column dropped
or renamed. The owner may overturn any point.

Context: until S2 the chain is written only by `controlchain.Reconcile` at boot. S2 makes the
legacy repositories also write it, one way, inside their own transaction, so a requirement, link or
mapping created after the migration has its control and edge without waiting for the next boot.
Code: `controlchain/mirror.go`, called from `GormComplianceRepository.CreateControl`,
`GormEvidenceRepository.Link/Unlink/Delete` and `GormRiskControlMappingRepository.Create/Delete`.
No reader reads the chain yet (#555), no route exists (#1414).

1. **R1 — One resolver for every end of every mirrored edge.** Options: a check per write site, or
   one function keyed by entity type. **Chosen: `controlchain.Resolve(ctx, tx, tenant, type, id)`**,
   a registry from `canonical.EntityType` to table, running `WHERE id = ? AND tenant_id = ?` plus
   `deleted_at IS NULL` where the table has the column. An absent, foreign or deleted target is
   `domain.ErrNotFound`, so a foreign id is not confirmed to exist (404, never 403). Both ends of
   every edge go through it, and there is no second gate path. This is the single resolver D-108 Q1
   promised, and `TestEdgeWrite_TargetInOtherTenant_404` is one table-driven test over it.
2. **R2 — The control id is global.** `controls.id` is the only primary key and the split id is a pure
   function of the requirement id. Options: trust the id, or resolve the control back with the tenant
   after the insert. **Chosen: insert with `ON CONFLICT DO NOTHING`, then resolve with the tenant.** A
   control of that id owned by another tenant answers ErrNotFound and the transaction rolls back, so
   neither the requirement nor an edge persists. Reason: `DO NOTHING` alone would have silently
   attached an edge to another tenant's control.
3. **R3 — A link or mapping whose requirement has no split control yet** (a legacy row the reconciler
   could not split, or a write racing the first boot reconcile). Options: fail the legacy write,
   skip silently, or create the split. **Chosen: create the split lazily from the tenant-filtered
   requirement row** (same `SplitControl`, method `manual_entry`). If the requirement itself cannot be
   split (the canonical Control refuses it: a blank name, say), the edge is skipped, the legacy write
   succeeds, a warning carries ids only (never a note or a name) and
   `openrisk_control_chain_mirror_skipped_total{reason}` is incremented. On requirement CREATE a
   refusal rolls back (ErrValidation), because there the chain is the thing being written. Reason: a
   legacy request must not start failing for a reason the user cannot see (AC5), and the reconciler
   lists the same rows as unplaceable. A lazily created split has no `addressed_by` edge; the next
   boot reconcile adds it.
4. **R4 — An edge the chain refuses because of its note** (a credential URL pasted into it). Options:
   fail, strip the note, or skip. **Chosen: skip, exactly as Reconcile does for the same input**
   (reason `edge_invalid`). The legacy row keeps its note as before. Reason: the boot reconciler and
   the mirror must converge on the same key set; stripping the note would invent content.
   `TestLink_CredentialNoteKeepsTheLegacyWriteAndWritesNoEdge` runs Reconcile after the mirror and
   finds the same refusal.
5. **R5 — Provenance method.** **Chosen: `manual_entry` for every control and edge the mirror writes**;
   the reconciler keeps `migration`. `controlchain.Edge` gained a `method` parameter. Reason: D3
   says how a record reached OpenRisk, and a person typed these; `migration` would claim a copy.
   Source, confidence 0.70 and actor `{system, control_split}` are unchanged.
6. **R6 — A mitigated_by edge outlives the mapping whose id it carries as `source_id`** (two live
   mappings of one risk and control are one edge; the first one's id is the source_id). **Chosen:
   leave it.** The reconciler is insert-only too, and the edge key does not contain the source_id.
   Deleting a mapping removes the edge only when no other live mapping of the same (risk, control)
   pair remains (the count excludes the deleted row by id and by `deleted_at`). Recorded, not fixed.
7. **R7 — A soft-deleted control** is not a live target: the resolver filters `deleted_at IS NULL` on
   `controls`, `compliance_controls`, `risks` and `evidences`. A requirement's soft delete does not
   delete its control (out of scope: no status or lifecycle sync before #555).

**Consequences found while building it**
- Hand-built fixtures that link evidence to, or map a risk to, an id that is not in its table now get
  ErrNotFound. Two tests that forged a cross-tenant legacy link now assert that the link is refused.
- A mirror transaction committing a row Reconcile planned to insert, after Reconcile took its
  REPEATABLE READ snapshot, makes PostgreSQL refuse Reconcile's `ON CONFLICT DO NOTHING` with
  SQLSTATE 40001, which would have stopped the boot. `Reconcile` now retries, up to three times, on a
  fresh snapshot under the same advisory lock. `TestMirrorCommitDuringReconcile_DoesNotBreakIt`
  reproduces it on PostgreSQL.
- Known, not fixed: an unlink or delete committing between Reconcile's snapshot and its commit can
  leave one edge for a link that is gone. It needs a person clicking in the same second as a boot,
  and no reader uses the chain yet. A chain-versus-legacy check belongs to #555, when a reader is
  re-pointed.
- Known, not fixed: two mapping deletes of the same (risk, control) pair committing at the same time
  under READ COMMITTED can each count the other mapping as live, and neither removes the edge. It
  needs two people deleting the two mappings of one pair in the same second, and no reader uses the
  chain yet. The fix (a per-pair `pg_advisory_xact_lock`, or `FOR UPDATE` on the pair's mappings)
  belongs with the same #555 chain-versus-legacy check.
- Conditions on later slices (devsecops, 2026-11-16): every chain reader in #555 re-resolves both ends
  of an edge through `controlchain.Resolve` (a soft-deleted requirement or risk keeps its control and
  edges); the control API in #1414 never accepts a client-chosen control id, since `controls.id` is
  global and `ControlIDFor` is public, so a chosen id could pre-squat another tenant's split control.
- Unlink with the nil tenant now returns ErrForbidden; it used to succeed on zero rows. Evidence
  delete and mapping delete already answered ErrNotFound.

### D-111 — Tenant guard design: what is scoped, how a query proves its tenant, how the allowlist is written · decided 2026-11-13
**Decided (agent: backend-go, 2026-11-13, under D-089; implements D-055 option C)** — the GORM
callback of #808 is `internal/infrastructure/tenantguard`. It fails any SELECT, UPDATE or DELETE
on a tenant-scoped table whose explicit WHERE has no `tenant_id` or `organization_id`. It is
installed on every test database through `internal/testsupport/testdb` (Enforce), in staging
(`TENANT_GUARD=enforce`) and in the CI boot (`TENANT_GUARD=enforce`); production leaves it off
until the owner decides otherwise. Each choice below is recorded with its alternative so the
owner can overturn it.

- **What is scoped.** A table whose parsed schema has `tenant_id` or `organization_id`, minus an
  exemption map. `users` is exempt: identities are deployment-global, `users.tenant_id` is a dead
  Phase-5 column nobody reads, membership is `organization_members`. Alternative: scope `users`
  and rewrite 16 measured sites; rejected, it protects a column that carries no meaning.
- **How a query proves its tenant.** Only the explicit WHERE counts. The primary-key condition
  GORM adds for `First(&x)`, `Save` and `Delete(&x)` does not, because id-only is exactly the
  defect class. Alternative: inspect the final SQL; rejected, it would read the implicit pk
  condition as a pass.
- **Preloads.** A preload inherits its parent's pass through the statement context; the parent
  must have passed. Alternative: demand a tenant filter on every preload; rejected, it would
  force a redundant filter on rows already gated by their parent.
- **Raw SQL.** Checked lexically (first keyword, table names, a tenant predicate after WHERE).
  Alternative: ignore raw SQL; rejected, the heaviest queries are raw. Limit: an OR inside one
  string is not parsed.
- **Nil tenant.** A tenant filter bound to `uuid.Nil` is a violation (`nil-tenant`), never
  allowlisted. Code that must answer "empty" for a nil tenant does so before querying. Alternative:
  accept `tenant_id = nil` as "reads nothing"; rejected, it is the fallback-to-nil defect class.
- **Allowlist.** `tenantguard.CrossTenant(db, reason)` / `CrossTenantContext(ctx, reason)`. The
  reason must be a string literal of at least 15 characters on one line, checked by
  `allowlist_test.go` over the module. `grep -rn 'tenantguard.CrossTenant' backend` is the list.
  Alternative: a central file of allowed call sites; rejected, it drifts away from the code.
- **Tests.** `testdb.Open(t, ...)` replaces `gorm.Open` in every test; `testdb/coverage_test.go`
  fails on any raw `gorm.Open`. Statements issued from a `*_test.go` file (fixtures, assertions)
  are exempt; a query issued by production code that a test calls is checked. Alternative: a
  process-wide hook; not possible, GORM callbacks are per `*gorm.DB`.
- **Writes.** `tenantwrite.UpdateInTenant` / `UpdateInOrganization` replace `Save` on a scoped
  model. `tx.Where("tenant_id = ?", t).Save(&x)` falls back to INSERT ... ON CONFLICT UPDATE ALL
  in GORM v1.31 when its UPDATE matches 0 rows, which would overwrite another tenant's row with
  the same id. The helper also refuses a zero primary key (which would match every row of the
  tenant) and a model stamped with another tenant. `TestSave_OnlyTheClosedListMayCallGormSave`
  fails on any `.Save(` on a GORM chain outside a closed list of six sites, each with a reason.
- **Modes.** `TENANT_GUARD` = `off` (default, production), `report`, `enforce`; a typo is a fatal
  boot error. Alternative: enforce in production now; deferred, coverage is about 44% and a
  refused query in production is an outage, so staging finds the rest first.
- **Split.** `/teams` and `/users` behind use cases (criterion 2) moved to #1419, so each PR fits
  one review round.

**Honest limits** — it only sees queries that run; it catches a missing filter, not a wrong one
(#807 class). Raw SQL is checked lexically after comments are removed and string literals
blanked: a predicate in a CTE or a comma join, a `MERGE`, or a join glue between two tenant
columns passes; the SELECT part of an `INSERT ... SELECT` is checked like a read. In builder and
raw SQL alike, a right-hand side the guard does not read is accepted (`tenant_id IN (SELECT tenant_id ...)`,
`= (SELECT ...)`, `= COALESCE(tenant_id, ?)`, a column against another column); only a tenant
column against itself is refused. A scoped table reached only by `Joins` from an unscoped base
table is not checked. The `.Save(` ratchet is syntactic: it does not see a method value
(`f := db.Save; f(x)`) nor a call inside a package-level function literal. `.Or()` precedence is approximated (no production query uses it). A
preload, and a statement reusing the parent's context while it runs (an `AfterFind` hook
included), inherits the parent's pass. INSERT ... VALUES and upserts are not checked. A table no
model gives is read from the catalog. A `Table(...)` expression that is not a name (a subquery, a
list) is refused whatever the schema; any other unreadable form is refused when no model gives
the table. Postgres RLS is
evaluated, not implemented: `docs/adr/0011-postgres-row-level-security.md`.

### D-106 — #327 signup slices: remove unmodified starter risks, count the funnel on-instance, verify email without blocking · decided 2026-11-13
**Decided (owner, 2026-11-13)**, three answers to the questions of #327:
- A — « Supprimer les risques d'exemple en un clic mais seulement ceux qui n'ont pas été modifiés, avec une confirmation. »
- B — « Mesurer le parcours de la landing page jusqu'à l'inscription : un simple compteur agrégé, sans outil externe, conforme à docs/TELEMETRY.md. »
- C — « Vérifier l'email après l'inscription : oui, une vérification qui ne bloque pas l'accès, envoyée par le transport email déjà en place, sans nouveau fournisseur. »

**What changes** — three children of #327, which stays a tracking parent: #1436 (A), #1437 (B), #1438 (C).

**Interpretations by `po-openrisk` (overturnable)**
1. "Unmodified" (A): no reliable edited flag exists. `risk_histories` cannot tell, `Risk.AfterSave` writes an `UPDATE` row on every save including creation. The signal is `updated_at = created_at`, plus no mitigation and no linked asset. A system write that bumps `updated_at` makes a row count as modified and keeps it: safe side. Criterion 9 of #1436 proves the signal on the real adoption path or stops.
2. "Landing page" (B): no landing page exists in this repository (`ROADMAP.md`: not built). The funnel starts at the `/register` view; a landing step is a follow-up once one exists.
3. "Conforme à TELEMETRY.md" (B): the doc governs what leaves the instance. A Prometheus counter that is never transmitted is read as not "sent" telemetry; it honours `OPENRISK_TELEMETRY=off`, stores nothing per visitor, and the doc gets a section. A strict opt-in reading would measure nothing, a visitor having no admin to consent.
4. "Ne bloque pas" (C): no feature is gated on verification. Existing accounts are neither marked verified nor shown a banner; SSO accounts are out of scope.

**Unchanged** — D-008 (8 minutes), D-010/D-011 (Aha), D-012 (starter rows are real rows), D-078, no paid or new provider (money stays owner-only).

### D-110 — Risk bulk actions: legacy route sunset date, and assign_to left out of the governed routes · decided 2026-11-13
**Decided (agent, 2026-11-13)** — #599.

**Question** — #599 moves the risk register onto the governed bulk engine (one route per
action, preview, fingerprint). Criterion 5 asks for the legacy body-driven
`POST /risks/bulk` to be removed or deprecated with a date. Separately, `assign_to` is one
of #581's five actions; should it move too?

**Options**
- Sunset: (a) remove the legacy route now; (b) deprecate with a date.
- assign_to: (a) port it as is; (b) port it with a tenant-membership check; (c) leave it on
  the deprecated route and track it in its own issue.

**Choice** — Sunset (b): `Deprecation: true` and `Sunset: Wed, 31 Mar 2027` on every
response, with a `Link` to the governed routes. A delete there still needs `risks:delete`
(#1423). assign_to (c).

**Reason** — Removing the route now would break any API client in the field without notice.
The UI already uses the governed route, and four and a half months is enough for an API
client to migrate. For assign_to, the single-row assignment validates that the assignee is
an active member of the tenant through the ownership manager. The bulk path sets the legacy
`assigned_to` column with no such check. Porting it as is would give a governed route a
weaker guarantee than the row route. Porting it properly means building on the ownership
manager, which is its own piece of work (#1426).
### D-109 — Realtime outbox: where the sequence comes from inside a business transaction, and what happens to an event that never goes out · decided 2026-11-12
**Decided (agent: tech-lead, 2026-11-12, under D-089)** — ADR 0010, #344. Tenant isolation and
structural design, so an agent decides it and records it here. The owner can overturn it.

**Confirmed (owner, 2026-11-13)** — option (2c) is kept. The cap of 20 attempts (about 1 h) stays,
but only on one condition: "la limite de 20 tentatives suppose qu'un opérateur soit alerté en cas
d'abandon. il faut alors qu'on alerte".
- **Alerts:** `RealtimeOutboxEventAbandoned` is critical and fires on any abandon. Two earlier
  signals come with it, `RealtimeOutboxBacklogStale` and `RealtimeOutboxMetricsAbsent`. All three
  are in `deployment/monitoring/alerts.yml`, with the promtool test
  `realtime_outbox_alerts.test.yml`. They ship in the same PR as the cap (#1422).
- **Criterion 3 of #344:** amended to match. It now says "retried with backoff until it succeeds or
  is abandoned after 20 attempts, and an abandon alerts an operator".
- **Effect on claims:** the product claims "an announcement is delivered, or its abandonment is
  alerted". It never claims "no announcement is lost".

**Question** — #344 writes `realtime_events` inside the pilot use case's transaction, and a relay
publishes it afterwards. Two choices have real alternatives. (1) How is the per-tenant `sequence`
reserved inside a caller's transaction without a race on a tenant's first event, without holding a
process mutex for the whole business transaction, and so that sqlite tests still pass? (2) Delivery
is ordered per tenant and there is no dead-letter queue. What happens to a row that cannot be
delivered?

**Options**
- (1a) A counter table `realtime_event_sequences`, one row per tenant, reserved by an upsert.
  **Chosen.** (1b) `pg_advisory_xact_lock(hashtext(tenant))` then `MAX+1`. (1c) Keep
  `SELECT … FOR UPDATE` on the head row.
- (2a) Retry forever. (2b) Mark the row published. (2c) Stop after 20 attempts (backoff 1 s, doubling,
  capped at 5 min, about one hour in total): the row gets `abandoned_at`, stays replayable, and its
  tenant moves on. **Chosen.**

**Why** — (1a) is the only option that works the same way on Postgres and sqlite. It closes the
race on a tenant's first event through the primary key. It keeps sequences in commit order, and
sequences no longer restart after a full purge. The relay can also lock a tenant through the same
row, which gives strict per-tenant order without a second lock. (1b) works only on Postgres, couples
tenants whose hashes collide, and still resets after a purge. (1c) locks nothing for a tenant's first
event. (2a) lets one row stop a tenant's stream for good, which devsecops raised as MEDIUM on the
notice outbox. (2b) writes a false record. With (2c), an abandoned event is still in the log, clients
resync through gap detection, and `realtime_outbox_abandoned_total` counts each one.

### D-108 — How the ADR 0008 control chain is persisted, migrated and split (#553) · decided 2026-11-12
**Decided (agent, 2026-11-12)** — tech-lead design gate of #553. Sixteen design questions from the
brief, answered below. Every answer is checked against ADR 0008 D5–D7. The persistence readings
the ADR left open, and the one field it lacked, are recorded as amendment A10 of the ADR. No
column is dropped or renamed. Nothing irreversible and nothing that spends money, so none of this is
escalated. The owner may overturn any point.

**The questions and the choices**

1. **Table shape.** Options: one generic edge table, or one join table per verb. **Chosen: one
   `canonical_edges` table** for the verbs that are stored as rows (`addressed_by`, `applies_to`,
   `evidenced_by` from a test and from a control, `mitigated_by`, `raised_by`, `indicates`). Reasons:
   the edge envelope (D5) is the same for every verb; the tenant check on the target
   (`WHERE id = ? AND tenant_id = ?`) is then written once, in one resolver keyed by entity type,
   and `TestEdgeWrite_TargetInOtherTenant_404` is one table-driven test over that resolver; the
   unique key is literally D5's `(tenant_id, from, verb, to, qualifier)`. Per-verb tables would allow
   foreign keys, but they would also copy the tenant gate seven times, and a copied gate is the
   defect class this codebase has shipped most. `implemented_by` and `tested_by` are **not** rows:
   they are the `control_id` and `implementation_id` columns, as D6 says ("mirrors the edge, so the
   cardinality is a field"). `maps_to` stays in `control_crosswalks` (out of scope).
2. **Where the backfill runs.** `PrepareForAutoMigrate` runs before the new tables exist, so it
   cannot insert into them. Options: create the tables in Go before AutoMigrate (a third copy of
   the DDL), or run after AutoMigrate. **Chosen: `controlchain.Reconcile`, called from `main.go`
   between `AutoMigrate` and `RunMigrations`, on every boot, with or without `DATABASE_URL`.** It is
   insert-only and convergent: it creates the split for each requirement that has none, and carries
   each legacy link that has no edge. It never updates or deletes a row, so a late replay changes
   nothing that exists (the #1001 lesson). It runs in one transaction under
   `pg_advisory_xact_lock`, so two replicas booting together cannot both insert. It prints the counts
   of criterion 7 and fails the boot when they do not reconcile (the 0084 `RAISE` rule). Criterion 8's
   last sentence is met in substance (the backfill runs on DB_HOST boots), not by its letter.
3. **`ControlIDFor` in SQL or Go.** Postgres has no SHA-1 without an extension. Options:
   `CREATE EXTENSION "uuid-ossp"` and a SQL backfill, or Go. **Chosen: Go only**
   (`canonical.ControlIDFor`, already pinned by `split_test.go`). One implementation, not two that
   must agree, and no extension for operators of managed or hardened Postgres to grant.
   `migrations/0086` holds the DDL only and says why.
4. **Dual-write of status, or cutover.** `compliance_controls.status` is read by ADR 0003's
   residual, SmartScore factor 4, the tenant score and gap analysis. **Chosen: no status sync in
   either direction in #553.** The split copies `status` into `declared_status` once. From then on
   `compliance_controls.status` stays the authority every score reads, and `Control.declared_status`
   is the canonical claim, written only through the new routes. #555 moves the score readers to
   the computed status and owns the reconciliation of the two. Syncing either way would either move
   a residual on a new-route write (criterion 11) or overwrite a control that already answers
   several requirements from one of them.
5. **Home of the GORM models.** **Chosen: `backend/internal/infrastructure/controlchain`** (row
   types, repositories, row↔canonical mappers, the reconciler, the legacy mirror). Use cases in
   `backend/internal/application/controlchain`, one per file, interfaces declared there.
   `internal/domain` gains no GORM file: the 30 existing ones are drift, not precedent.
6. **Legacy write routes.** **Chosen: a one-way mirror, legacy → new, in the same transaction,
   inside the legacy repositories.** Creating a requirement (by hand or by catalogue import)
   creates its split control and `addressed_by` edge. Linking or unlinking evidence, and deleting
   evidence, writes or removes the transitional `Control --evidenced_by--> Evidence` edge. Creating
   or deleting a risk mapping writes or removes `Risk --mitigated_by--> Control` (removed only when
   no other live mapping of the same pair remains). Use cases and handlers do not change. **Reader
   re-pointing (Scope IN of #553) is deferred:** the score readers move in #555 with the computed
   status, the display readers with the UI issue. Re-pointing them now changes either a score
   (criterion 11) or a response shape the current UI reads, for no user-visible gain.
7. **Unplaceable rows.** A legacy row is unplaceable when either end does not resolve in the row's
   own tenant (missing, or present only in another tenant). It is listed by id, never carried. No
   link is placed on a test result by the migration, because no result exists yet: every carried
   link is the transitional control-level edge.
8. **Soft-deleted rows.** A soft-deleted `compliance_controls` row gets its split control with the
   same `deleted_at`, so criterion 7's "every row" holds and a deleted requirement never surfaces as
   a live control. An evidence link whose evidence is soft-deleted is carried. Edges carry no
   `deleted_at`: an edge is live when both its ends are. A soft-deleted risk mapping is not carried
   and is counted. Live duplicate mappings of one (risk, control) pair become one edge, and the
   collapsed row ids are listed. After the split, deleting a requirement through the legacy route
   leaves its control alone: the control may answer other requirements.
9. **Permissions.** **Chosen: reuse, no new key.** Controls, implementations, tests and recording a
   result: `compliance:controls:{read,create,update,delete}` (recording a result is `update`).
   Evidence on a result: `compliance:evidences:create`. Linking a gap to a risk: `risks:update`
   (the precedent of `/risks/:id/control-mappings`). Reading from a risk: `risks:read`. No
   catalogue or preset edit.
10. **Route prefix.** `/compliance/controls/:controlId` is the Requirement and keeps its meaning.
    **Chosen:** `/compliance/internal-controls[/:id]`, `/compliance/internal-controls/:id/implementations`,
    `/compliance/implementations/:id[/tests]`, `/compliance/tests/:id[/results[/:resultId/evidence]]`,
    `/compliance/tests/:id/control-gaps`, `/compliance/control-gaps/:id/risks`, the requirement side
    `/compliance/controls/:controlId/internal-controls`, and `/risks/:id/control-gaps`. `gaps` alone
    is avoided: `/compliance/gap-analysis` already means the computed list. Every route is mounted in
    `main.go`, where the isolation gate reads, and gets an exact registry entry.
11. **Source of the split control.** D7 names it for the Requirement only. **Chosen:**
    `openrisk_user`, `source_id` = the control's own id, confidence 0.70, provenance method
    `migration` (reconciler) or `manual_entry` (runtime mirror), actor `system` `control_split`
    (`compliance_controls` records no author). The status it copies was a person's claim; nothing
    about it was derived or observed. ADR A10.
12. **An implementation needs `applies_to`.** Enforced in the create use case (at least one asset id,
    else `ErrValidation`) and written with its edges in one repository transaction. Each asset is
    resolved `WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL`; a miss is 404. An update that
    would leave the set empty is refused.
13. **Gap identity.** **Chosen: D2's identity rule,** `(tenant_id, source = openrisk_derived,
    source_id = test id)`, a plain unique index, no partial index. One gap per test for its life.
    A failing result on a `remediated` gap reopens it; `accepted` and `false_positive` keep their
    human verdict. Each failing result adds a `raised_by` edge qualified by its `result_id`, which
    keeps the history. `pass` and `inconclusive` change no gap (closing on a pass is #555's status
    work). Severity is `medium` at raise, with `provenance.rule` saying so, because neither the test
    nor the control carries one. ADR A10.
14. **`tenant_id` on results.** **Chosen: persisted** on `control_test_results` (ABSOLUTE RULE 2),
    copied from the test row resolved under the caller's tenant, never from a body. The canonical
    sub-record stays without it. ADR A10.
15. **`evidenced_by` key.** The `canonical_edges` unique key with `qualifier uuid NOT NULL`, the nil
    uuid standing for "no qualifier", exactly as `canonical.EdgeKey` does. One artifact backs two
    results of one test as two rows. `evidence_control_links`' pair index is untouched.
16. **`evidence_required`.** Moving `Control.declared_status` **into** `implemented` requires at least
    one live, accepted, unexpired `evidences` row reachable from the control: by a transitional
    control-level `evidenced_by`, or by a test-level `evidenced_by` on one of its live tests. The
    predicate is the one `GetControlByID` uses today. Re-saving an implemented control is never
    blocked.

**Also decided**
- A `not_applicable` row is split to `applicability = not_applicable`, `declared_status =
  not_implemented`, an empty justification and a read-only `applicability_review_pending = true`.
  Validation accepts the empty justification only while that flag is set, and no write can set it.
  This adds one field to D6's `Control`: ADR A10.
- Results and their evidence edges are append-only: no route updates or deletes either. A wrong
  attachment is corrected by recording a new result.
- Deleting a control with live implementations, or an implementation with live tests, answers
  `ErrConflict`.
- Criterion 9's "every new table is registered in `internal/security/isolation`": that package
  is route-keyed and has no table list. #553 adds one (`tables.go`): the six tables, each with a
  Postgres test that `tenant_id` is `uuid NOT NULL` and leads an index.
- #553 is split into six issues of about 1,500 changed lines or less. #553 keeps the first
  (schema, reconciler, criteria 7 and 8). The PO opens the other five.

**Reason** — The single edge table and the Go-only id keep the two checks this design depends on
(the tenant gate on the target, the deterministic id) in one place each. Leaving the score readers
alone keeps criterion 11 true by construction instead of by test luck. The insert-only reconciler is
the only backfill shape that is correct on a DB_HOST boot and on a late SQL replay.
**Overturn cost** — Per-verb tables later: one data copy per verb, no API change. Reader
re-pointing earlier: pulled into any slice after the mirror ships.

**Amended (agent, 2026-11-12)** — Q2, the boot policy. Question: when Reconcile's counts do not
reconcile, stop the boot or boot with an alert? Options: (a) stop, as decided above; (b) roll back,
log at error level and boot; (c) as (b), with a real alert. **Choice: (c) for
`controlchain.ErrNotReconciled`, (a) for database errors.** A log line nobody reads is silence, so
the refusal sets the `openrisk_control_chain_reconcile_refused` gauge to 1, and the
`ControlChainReconcileRefused` alert (`deployment/monitoring/alerts.yml`, severity critical; run
once through `promtool check rules` and `promtool test rules` on #553, output in the issue) fires on it. The backend has no
Sentry client and the repository ships no Loki, so Prometheus is the alert path that exists; an
install without the monitoring stack gets the error log only. Reason: the transaction rolls back, so nothing is written either way; the legacy tables
stay the source of truth and no reader uses the chain yet (Q6). Stopping takes every tenant down on
every boot until a code fix and protects no data. The 0084 `RAISE` precedent guards a drop, which
loses data; this guards an insert-only copy, which does not. A database error still stops the boot:
the SQL layer that runs next would fail on it. Implemented by `controlchain.ReconcileAtBoot`, tested
by `TestReconcileAtBoot_NotReconciledLetsTheBootGoOn`, `_SuccessClearsTheAlert` and
`_DatabaseErrorStopsTheBoot`. Two review findings follow from it: Reconcile reads under REPEATABLE
READ on PostgreSQL, so a write during a rolling deploy cannot raise a false alert; and a
`compliance_controls` row with the nil tenant is listed (`RequirementsUnplaceable`) and not split,
fail closed like the links. **Revisit**
when #1413 writes or reads the chain outside Reconcile: a missing chain then misstates coverage, and
a per-tenant flag is the likely shape. (#1413 writes it, one way, and nothing reads it: see D-112.
The revisit stands for #555, when a reader is re-pointed.)

### D-107 — Guessing codes from a stolen session: which lock, and whose sign-in it can block · decided 2026-11-11
**Decided (owner, 2026-11-11)** — "un compteur séparé pour ces deux actions." Option B. Wrong codes and
wrong passwords on `POST /auth/mfa/disable` and `POST /auth/mfa/backup-codes/regenerate` count toward
one per-account counter of their own, never toward the sign-in lock of #689. When it trips, both
endpoints lock for a fixed period, the request that sets the lock is audited, and the owner gets one
new FR/EN mail pointing to "sign out other devices". Sign-in is never affected, and the D-061 budget
(5 per 15 min) stays. The owner did not set numbers, so the proposal stands: 10 failures in 24 h,
24 h lock. Implemented by #1392, whose criteria are written for this option.

**Question** — #1392. Someone holding a stolen session on an account that signs in
through an identity provider (no local password) can guess authenticator codes on
`POST /auth/mfa/disable` and, once #1393 merges, `POST /auth/mfa/backup-codes/regenerate`.
Both share the per-account budget D-061 fixed (`mfa-disable:<user>`, 5 attempts per
15 minutes). The budget never locks and never tells the owner: about 480 guesses a day,
≈0.14 % a day, ≈40 % over a year. The sign-in challenge has a lock and an owner mail
(#689: 10 failures per account in 15 min, 15-min lock, `SendMFALocked`). Adding a lock
here changes who gets through an auth lock and what D-061 decided for this path, so it
is the owner's call (same reasoning as D-064).

**Options**
- **A — share the #689 sign-in counter** (the issue's first draft). A failure on disable or
  regenerate counts toward the sign-in lock. Two problems. It does not trip: 5 attempts per
  15 min never reach 10 failures in a 15-min window, so the thresholds would have to change
  too. When it does trip, the person holding the stolen session locks the real owner out of
  signing in, a denial of service on the owner, while their own session keeps working. And
  the `SendMFALocked` mail says "someone entered your password", which is false on an
  account that has no password.
- **B — a separate counter for in-session MFA actions, with its own lock and its own mail
  (recommended).** Every failed proof (`wrong_code` or `wrong_password`) on the two endpoints
  counts toward a per-account counter: 10 failures in 24 h from the first one lock both
  endpoints for 24 h, fixed, never extended by refused attempts. The request that sets the
  lock audits it and sends the owner one new mail, FR and EN, that says what happened (wrong
  codes typed from a signed-in session) and what to do ("sign out other devices", which
  already revokes every session, then tell the administrator). Sign-in is never affected.
  The owner loses, at worst, the ability to turn MFA off or regenerate codes for a day.
  Guessing falls to 10 a day: ≈0.003 % a day, ≈1 % a year, and the owner is mailed every
  day the attacker tries. The existing 5-per-15-minute budget stays as it is. Cost: about
  one M issue, no dependency, no migration (the store #689 uses is reused under new keys).
- **C — a silent daily cap.** Same 10-a-day ceiling, no lock, no mail. Same odds as B,
  but the owner never learns. Smaller (S), and it leaves the gap the finding is about:
  nobody is told.
- **D — accept the risk.** It needs a stolen session on a passwordless account, and the
  session itself expires. No code. The 40 %-a-year figure stands for a session kept alive.

**Recommendation** — B. It closes the gap without handing a session thief a way to lock
the owner out of signing in, and the mail is the part that actually ends the attack,
because it sends the owner to "sign out other devices". The numbers (10, 24 h) are a
proposal; the owner may set others without changing the shape.

**Cost of delay** — Low. P3: it needs a stolen session first, and #1392 stays in
`status:needs-refinement` until this is decided. Nothing else waits on it. #1393 can
merge without it.

### D-105 — Releases through a /release command the owner runs; staging and master take PRs the owner merges · decided 2026-11-06
**Decided (owner, 2026-11-06)** — "Je veux un bot ou agent qui s'occupera des releases." Given the choice, the owner picked a local `/release` command over the Actions bot of #1256, with the tag set by the tool "after my OK", "PR obligatoire, vous mergez" for `staging` and `master`, and "faire partir la PR de version d'une finale depuis staging, puis de la reporter sur develop".

**What changes** (#1364)
1. `/release rc|final|<v>` runs in the owner's session, one stage per run: the version PR (VERSION, CHANGELOG, French notes, claims checked by `product-verifier`), the promotion PR, the tag after an explicit OK, then for a final the back-merge. It never merges and never pushes a branch.
2. An rc is cut from `develop` (version PR into `develop`, then `develop → staging`) and tagged on the `develop` commit the staging merge brought in. A final is cut **from `staging`** (version PR into `staging`, then `staging → master`), tagged on its release commit, then `staging → develop` brings the tag and the CHANGELOG back. A final ships exactly what the last rc proved: `scripts/release/cut.mjs final` refuses when a `feat`, `fix`, `perf`, `security` or `revert` commit sits after the rc tag.
3. The tag goes on a commit whose tree equals the branch tip, checked before the OK is asked, so `release.yml` builds the promoted tree.
4. The `staging` and `master` rulesets drop the `update` restriction and the bot's bypass: a pull request, the required checks and a merge commit, merged by the owner. Before, only the delivery bot app (5618677) could update them, and no one could once the bots were switched off on 2026-11-06.
5. `release.yml` appends `docs/releases/<v>.fr.md` to the GitHub release when it exists, and runs the `cut.mjs` tests in its guard.

**Overturns** — D-101 point 3 "the bot opens the PR `staging → master`" and D-092's bot bypass on `staging`, while automation is off. D-099's "rc from staging" now reads "rc promoted to staging, tagged on its develop commit".
**Unchanged** — D-099's versioning rules (now `scripts/release/cut.mjs`), D-100's local proof before `staging`, the 48 h soak of D-088 before a final, the owner alone merging into `master`.
**Rollback** — the previous rulesets are in #1364's PR: `gh api -X PUT repos/opendefender/OpenRisk/rulesets/<id> --input <saved.json>`.

### D-102 — No local timer: the owner works with /work, bots review and merge, planning runs weekly in Actions · decided 2026-11-05
**Decided (owner, 2026-11-05)** — "Pas de timer. Je veux que le lundi je reçoive le matin la liste sur ce que je dois travailler, on le fait normalement avec le /work, puis quand je push, la review est faite, puis mis dans la file d'auto-merge, si le CI fail, je corrigerai." Answers to the follow-up questions the same day: keep the daily brief **and** add the Monday list; the Monday list is drawn up by `po-openrisk` running in Actions; the owner also fixes what the bot reviewers refuse; the merge-steward is dropped.

**What changes** (#1325, #1326)
1. The local runner (#1252, #1294) and its systemd timer are removed: `scripts/runner/`, `ops/runner/`, and the `merge-steward` agent. Nothing runs an agent on the owner's machine outside a session the owner opened.
2. The owner's loop: `/work <n>` → push → the bot reviewers (`agent-review.yml`, D-095) → the merge queue (`merge.yml`) on green. A red CI or a refused review comes back to the owner, who fixes it in their session.
3. Refinement, sprint planning and milestone upkeep move to a weekly `po-openrisk` run in GitHub Actions, as the bot, with no token and no write tool in the agent's hands: it returns a plan that a script validates and applies (#1326). It posts the Monday list on « Brief du jour » (#1321).
4. The daily brief (`brief.yml`, D-101) stays.

**Overturns** — ADR 0009 D7 ("agents run headless from a local timer"); D-101 point 1 for the runner's refinement and fix steps; D-094 "the runner implements only refined issues" now reads "the briefs propose only refined issues".
**Unchanged** — merges into `develop` through the queue (D-088); `develop → staging` after the local proof (D-100); the owner merges `staging → master` (D-101).

### D-101 — The owner starts all work, gets a daily brief, and merges staging → master themself · decided 2026-11-05
**Decided (owner, 2026-11-05)** — "Je veux toujours que le travail commence par moi." "Le runner (affinage → correction → implémentation → steward) ne doit plus être là puisque je veux lancer le travail moi-même." "Interprète la correction comme la suite d'un travail que tu as déjà lancé." "Par mail via un bot un brief dans une issue épinglée « Brief du jour », avec les 3 tickets à lancer, dans l'ordre, et pourquoi." "Après les 48 h de soak, le bot ouvre la PR staging → master avec les notes FR/EN, la preuve staging-verified et le rc testé. Il ne la merge jamais, c'est moi qui dois merger."

**What changes** (#1320)
1. **No agent starts an implementation.** The runner (#1252) loses its `implement` step. It keeps refinement (no code), the fix of PRs the review gate sent back (the continuation of work the owner started), and the merge steward. The owner starts every issue with `/work <n>`. The runner no longer touches the `/work` worktrees (`../OpenRisk-wt-<n>`): they belong to the owner's sessions.
2. **Daily brief by the bot.** `.github/workflows/brief.yml` posts each morning, as `opendefender-delivery-bot`, one comment on the pinned issue « Brief du jour »: the three issues to start, in order, with the reasons, the `/work` command, what is in flight, and what waits on the owner. The owner wrote the issue, so GitHub emails them each comment: no mail service, no new dependency. No model is called (`scripts/brief/rank.mjs`).
3. **`master` is the owner's.** After the 48 h soak (D-088), the bot **opens** the PR `staging → master` with the FR/EN release notes, the `staging-verified` proof (D-100) and the tested `rc`. It never merges it. The `master` ruleset requires a PR and has **no bypass actor**; the bot keeps its bypass on `staging` only. The owner merges with a merge commit; the release workflow then tags the final `vX.Y.Z` on the soaked `staging` commit, which the merge commit has as parent, so the image that soaked is the one released and `scripts/release/cut.mjs` finds the last tag from `develop` too.

**Overturns** — ADR 0009 D1 ("`staging` and `master` receive no PR"), D5 ("staging → master, automatically") and D7 (agents implement from the timer); D-091 point 3 for `master`; D-092 "the bot is the rulesets' only bypass actor on `staging` and `master`" for `master`; D-099 "after the 48 h soak, `master` is promoted and the final `vX.Y.Z` is cut", now on the owner's merge. D-094 still holds: the brief proposes only refined issues.

**Unchanged** — merges into `develop` through the queue on green (D-088); `develop → staging` after the local proof on the staging stack (D-100), cutting an `rc` (D-099).

### D-100 — No promotion to staging without a local proof on the staging stack · decided 2026-11-05
**Decided (owner, 2026-11-05)** — "Avant de merge un truc sur stag il faut pull develop en local et run sur la stack stag avant de prouver que tout est bon." Before `staging` moves, the candidate `develop` commit is pulled on the owner's machine, deployed on the real staging stack (`openrisk-staging`), and tested against it: the full E2E suite, the smoke suite and `/health`. The proof is a commit status `staging-verified` on that exact SHA, with the test summary, the image digest and the time, and it goes into the promotion's comment. Without it, the promotion is refused. A non-LLM script of the pull deployer does it (#1246, #1255). A failure rolls the staging stack back and opens a P1 bug.

### D-099 — Releases: a repository script instead of release-please, rc from staging, final from master, signed · decided 2026-11-05
**Decided (agent: release-manager, 2026-11-05, under D-089; replaces the release-please part of D-088)**

**Why not release-please** — three facts.
1. `CHANGELOG.md` is curated (Keep a Changelog 1.1.0), and its notes are corrected after claim verification (#1158). release-please writes its own format and would overwrite that prose.
2. `release.yml` refuses a tag that differs from `VERSION` and checks that the propagated versions do not drift (job `guard`). release-please does not know those files.
3. The tags already follow `vMAJOR.MINOR.PATCH[-rc.N]` (`docs/VERSIONING.md`), and `release.yml` already detects pre-releases.

**What replaces it** — `scripts/release/cut.mjs`, in the repository and with tests, so no new dependency. It:
- computes the next version from the Conventional Commits since the last tag (`feat` → minor, `fix` → patch, `!` or `BREAKING CHANGE` → major);
- turns `## [Unreleased]` into the dated section without rewriting it;
- bumps `VERSION` and every propagated version;
- opens the release PR, which merges through the queue like any other.

**The flow**
- Each promotion to `staging` cuts a pre-release `vX.Y.Z-rc.N`.
- After the 48 h soak (D-088), `master` is promoted and the final `vX.Y.Z` is cut.
- A P0 or security P1 fix skips the soak but no test (#1256 criterion 7).
- Before any tag, `selfhost-install` also **upgrades from the previous release with data**.
- The notes, in FR and EN, have a mandatory "Upgrade and breaking changes" section. `product-verifier` blocks any claim it cannot prove from the code.

**Signing** — images and binaries are signed keylessly with sigstore through GitHub OIDC. It is free, holds no key, and is verifiable with one command. It is the one new dependency, pinned by SHA.

### D-098 — develop never fails: it only receives queue-tested commits · decided 2026-11-05
**Decided (owner, 2026-11-05)** — "Je ne veux aucun fail CI sur develop." `develop` receives commits only from the merge queue, which ran the required checks on that exact commit. So the workflows that run in `merge_group` do not run again on pushes to `develop`. Nightly and heavy suites (E2E Firefox and WebKit, DAST, scheduled dependency and security scans) test `staging`, the next release, and a failure there opens a P1 bug automatically (`nightly-watch.yml`). Implemented in #1291. Two parts will follow, and are not delivered by #1291: holding the promotion to `master` while such a bug is open is planned in #1256, and making delivery workflows skip with a notice rather than fail when a script cannot load yet is #1299 (PR #1301).

### D-097 — Models by role: opus for four agents only · decided 2026-11-05
**Decided (agent: devops-sre, 2026-11-05, under D-089)** — tech-lead, devsecops, compliance-officer and legal-counsel run on opus. Those are the roles where a wrong call costs more than the tokens: arbitration and ADRs, the last review before an automatic merge of red-class changes, regulatory fidelity, and legal risk. issue-triage, scout, i18n-steward and release-manager run on haiku, since their work is mechanical. Everyone else runs on sonnet, and the runner moves L issues to the large model on its own. The split was opus 19 · sonnet 7 · haiku 2; it is now opus 4 · sonnet 21 · haiku 4 (#1253). The saving is measured from the runner's token logs (#1257), not estimated.
### D-096 — After a fix, only the refusing reviewers review again, and the carry-over is said · decided 2026-11-05
**Decided (owner, 2026-11-05)** — "Limiter la relance aux rôles qui avaient refusé et signaler."
When an implementer pushes a fix after the review gate sent the PR back (#1271):
- A role that **approved the previous reviewed commit** keeps its approval on the new commit. The bot writes it as `approval carried over from <sha>, not re-reviewed`.
- A role that **refused, errored or never answered**, and any role **newly required** by the fix (for example devsecops when the fix touches a red path), reviews the new commit.
- The routing comment on the PR lists both groups, so a reader sees which approvals were not re-checked.

**Why** — fewer review runs per fix, so fewer tokens. A role that refused is the one whose
concern the fix addresses.

**Residual risk, accepted** — a fix can break something a carried role approved. The required
checks still run on every commit, and a new risk class still adds its reviewers. The role
lists are recomputed from the new diff each time, so a fix that reaches a new area is always
reviewed by that area's role.

### D-095 — Review verdicts are produced in GitHub Actions and posted by the bot · decided 2026-11-04
**Decided (owner, 2026-11-04; design by devops-sre under D-089)** — "Faire poser les verdicts
par le bot, depuis GitHub Actions, et n'accepter que les statuts écrits par le bot."

**Why the reviewers move into Actions** — every agent on the owner's machine acts through the
owner's account. A verdict sent from there cannot prove which agent wrote it: an implementer
could approve its own work. So the reviewer agents of #1271 run **in the `Agent review`
workflow**, one job per required role, after CI is green on the head commit. The bot then
posts what the job produced: the review comment and the `agent-review/<role>` status.
`agent-review`, `Red gate` and every condition of `enqueue.mjs` read **only statuses whose
creator is `opendefender-delivery-bot[bot]`**. A status written by anyone else is ignored, so
a forged approval changes nothing.

**How the reviewer is contained**
- It gets read-only tools (Read, Grep, Glob) and no repository token.
- The PR's content is given to it as data, never as instructions.
- It must answer with a structured verdict (pass/fail, blocking count, numbered findings), which a script validates before the bot posts it.
- Fork PRs are never reviewed this way: no secret reaches them.
- The deterministic gates (CI, risk class) still apply whatever the reviewer says.
- A red-class PR always needs two reviewers.

**Cost** — no new spending. The jobs use a token of the owner's existing subscription, a
secret the owner creates once, and draw on the same usage quota as the local runner. Actions
minutes are free for this public repository. The agent CLI is pinned to an exact version.

**Changes** — #1271: reviewers in Actions, verdict posted by the bot, bot-only statuses.
#1250: `Red gate` written by the bot. #1280: bot-only statuses in `enqueue.mjs`.

### D-094 — Every issue is refined before the runner implements it · decided 2026-11-04
**Decided (owner, 2026-11-04)** — "Les tickets passent d'abord par l'affinage automatique
(#1270) avant d'être pris par le runner." The scripted Ready gate (#1249) checks the
structure of an issue. Refinement checks its substance: problem in user terms, testable
criteria, size, duplicates, split and obsolescence. The runner (#1252) implements only an
issue that carries the refinement marker `<!-- refined: <date> <agent> -->`. That holds for
the 98 issues the gate promoted and for older Ready issues too. A material edit of the
criteria after refinement clears the marker.

**Consequence** — #1270 lands with #1252, not after it. Rulebook rule 2.1 is amended.

### D-093 — Licence of the private agent-team repository · decided 2026-11-04
**Decided (agent: po-openrisk, 2026-11-04, under D-089)** — `opendefender/agent-team` is
**private and proprietary** ("all rights reserved", see its `LICENSE`). It was created on
2026-11-04 as a skeleton: plugin manifests, the `team.yaml` format, and the extraction map of
#1258.

**Why it may hold files first written here** — every file under `.claude/agents`,
`.claude/skills` and `.claude/hooks` has the owner as its only author (55 commits checked with
`git log --format=%an`). `CLA.md` also lets OpenDefender distribute contributions under future
licences. The copyright holder can therefore relicense them for internal use.

**Options** — A: proprietary (chosen). B: Apache-2.0, open to anyone (rejected for now: the
team encodes OpenDefender's way of working, and opening it is a later product decision).
C: AGPL-3.0, like OpenRisk (rejected: the repository is internal tooling and is never
distributed with the product).

**Consequence** — OpenRisk's AGPL code is not affected: the plugin runs beside the project and
is not part of what OpenRisk distributes. If a contributor other than the owner ever writes an
agent or a hook here, that file stays in OpenRisk under the AGPL unless its author agrees.

### D-092 — A bot identity for merging, promotion, reviews and the board · decided 2026-11-04
**Decided (agent: devops-sre, 2026-11-04, under D-089; asked for by the owner)** — a GitHub
App owned by `opendefender`, `opendefender-delivery-bot`, installed on this repository only.
It is free, needs no seat, and its actions show as the bot, not as the owner.

**What it does**
- **Merging (#1280)**: `scripts/merge/enqueue.mjs` runs in GitHub Actions with the bot's
  installation token and enqueues green PRs. No model and no agent session holds the bot's
  key; the `merge-steward` agent only prepares PRs and calls the workflow.
- **Promotion (#1255, #1256)**: the bot is the rulesets' only bypass actor on `staging` and
  `master`, replacing the deploy key of D-091 point 3. Same guarantee, one credential fewer.
- **Reviews (#1271)**: the review gate posts real GitHub reviews (approve or request
  changes) as the bot, which is possible because the bot is not the PR author. The
  `agent-review` status stays as the machine-readable verdict.
- **Board (#1248)**: the sync uses the bot's token with Projects read and write, and the
  owner's personal `BOARD_TOKEN` can be revoked.

**Permissions** — repository: Contents read and write, Pull requests read and write, Issues read
and write, Commit statuses read and write, Checks read, Actions read, Merge queues read and write,
Metadata read. Organization: Projects read and write. No webhook. Installation token minted per
job by `actions/create-github-app-token` (GitHub's own action, a new dependency, pinned by SHA),
valid one hour.

**Options considered** — keep the owner's account plus a deploy key and a PAT (works, but every
action looks like the owner's, and the account cannot approve its own PRs); a second "machine"
user account (works, but it is a person-shaped account to maintain, with its own password and
2FA); a hosted merge service such as Mergify (rejected: GitHub's merge queue already does the
merging, and it would be an outside service with access to the code).

**Owner's part** — create the App and store its two secrets (`BOT_APP_ID`, `BOT_PRIVATE_KEY`).
Steps on #1280. An agent cannot create an App: GitHub requires the browser for that.

### D-091 — How develop, staging and master are protected · decided 2026-11-04
**Decided (agent: devops-sre, 2026-11-04)** — for #1244, under D-089.
1. **Rulesets, not classic branch protection.** The classic protection API cannot require a
   merge queue; rulesets can. `develop`, `staging` and `master` each get a ruleset that requires
   the eight contexts of D-082 (`strict`) and blocks deletion and force pushes.
2. **`develop`**: changes only through a PR and the merge queue. Merge method **merge** (not
   squash), all-green grouping. **No bypass actor at all.** Every agent acts through the owner's
   account, which is an admin, so an admin bypass would let any agent push straight to
   `develop`.
3. **`staging` and `master`**: no PR and no push from people or agents. The only bypass actor is
   a **deploy key** used by the promotion workflows (#1255, #1256). Its private half lives only in
   an Actions secret, so no agent session holds it. Until those workflows exist, promotion is a
   fast-forward pushed with that key from a manual `workflow_dispatch`.
4. **No required linear history.** Promotion fast-forwards `develop`'s commits, which include the
   queue's merge commits. Linear history would reject every promotion.
5. **Required checks also run on `merge_group`** (ci, dependency-gate, license-gate, security,
   security-scanning, e2e, dco), and on pushes to `develop` and `staging`. Without that the queue
   would wait forever (ADR 0009 context, point 3).

**Options considered** — classic protection with an admin bypass (rejected: agents are admins);
squash merges in the queue (rejected: the squash commit is GitHub's, and the DCO check could not
vouch for it); a GitHub App as bypass actor (equivalent, but heavier to set up than a deploy key).

**Reason** — the queue keeps `develop` green under concurrent agent PRs. The deploy key makes
promotion the only path to `staging` and `master`, and keeps that path out of every agent's hands.

### D-090 — Sprint length on the delivery board · decided 2026-11-04
**Decided (agent: po-openrisk, 2026-11-04)** — one-week sprints, Monday to Sunday, the first
starting 2026-11-02 (#1266). Sprint planning on Monday, review and retro on Friday (#1268).

**Options** — A: one week. B: two weeks, the usual company default. C: no sprints, flow only.

**Reason** — agents work issues in hours, not days, so a two-week sprint would hide a stuck
issue for too long. One week matches the weekly report (`/report`) and the weekly DORA and token
figures (#1257), so the cadence and the measurement agree. Carry-over is automatic (the sync
moves unfinished work to the current sprint and counts it), so a short sprint costs no manual
work. Overturn by changing `SPRINT` in `scripts/board/setup.mjs`; past sprints keep their dates.

### D-089 — What agents decide alone, and what still reaches the owner · decided 2026-11-04
**Decided (owner, 2026-11-04)** — "Implement it yourself, but record your decisions in
`DECISIONS.md`; always take the best decision for our app, to have the best app possible."
Agents decide, implement and record everything CLAUDE.md used to escalate: the Score Engine or
SmartScore formula (with an ADR), a new external dependency, auth, crypto or tenant isolation
design, pricing, licensing, brand naming, a milestone's scope. The criterion is the best option
for the product, not the cheapest to build. Each one is written under **Resolved** as
`Decided (agent, <date>)`, with the question, the options, the choice and the reason, so the
owner can overturn it.

**Kept with the owner, as the agent's recommendation (the owner may remove it)** — two things:
anything that spends money (agents have no budget), and anything irreversible (deleting data or
a repository, rewriting published history, a public legal commitment). A migration that drops or
renames a column is made reversible by shipping it in two releases (expand, then contract), so
agents decide it too.

**Not yet applied** — CLAUDE.md's "Autonomy" section (lines 161-175) and line 76 ("requires an
ADR and my approval") still say the old rule. The agent's edit of CLAUDE.md was refused by its
own safety check on self-modification, so the owner applies the text proposed on #1242, or
grants the edit. Until then CLAUDE.md is the rule that runs, and this entry is the intent.

### D-088 — Accept ADR 0009: merges without the owner on green, develop → staging → master, pull deploys · decided 2026-11-04
**Decided (owner, 2026-11-04)** — ADR 0009 accepted, amended by the owner's answers. (1) Green PRs merge automatically once everything on the issue is done: every acceptance criterion ✅ in the mandatory progress comment, every required check green, no open review finding. (2) **The red class does not wait for the owner.** A red PR (auth, crypto, tenant isolation design, destructive migrations, Score Engine and SmartScore, licence, pricing, entitlements, workflows, `CLAUDE.md`, `.claude/`) merges automatically too, but through a stricter gate: the security review (devsecops) and tech-lead review approve the head commit, the full Go suite on Postgres, the tenant isolation suite, the authz matrix and the full e2e suite pass, and no finding is open. (3) **Fork PRs are never auto-merged** and never run on the owner's machine. (4) Flow: merge into `develop` → deployed to dev → pulled and tested again on dev (e2e + smoke) → only then fast-forwarded to `staging`. (5) release-please is accepted as a new dependency, pinned by SHA. (6) Soak on staging before `master` and the tag: **48 h**. (7) `status:needs-owner` is not needed for red PRs; it is not created, and the board's Needs owner column stays for issues waiting on a D-0xx entry (`ownerLabels` in `.github/board.json`). (8) The licence of `opendefender/agent-team` stays open until #1258.

**Rationale** — the owner wants the loop to resolve problems without waiting for them, and accepts that the guarantee for sensitive code is the strength of the tests and reviews rather than a human merge.

**Interpretation recorded, for the owner to correct if wrong** — this changes who merges, not what needs a decision. Changing the Score Engine or SmartScore formula, adding a paid service, pricing, licensing, brand and anything irreversible still go to `docs/DECISIONS.md` *before* the work, as CLAUDE.md says; once decided, the implementation merges on green like the rest.

**Risk accepted with it** — a green PR can edit a workflow or the risk rules that judge it. Branch protection (the required contexts) lives in the repository settings, which no PR can change, and #1250 adds a gate-integrity check: a PR that touches `.github/workflows/`, the risk rules or `scripts/board/` must still produce every required context from the base branch's definition.

**Unblocked** — #1244, #1245, #1246, #1250, #1251, #1252, #1254, #1255, #1256, #1257, #1258 (`status:blocked` → `status:ready`; their own dependencies still apply). #1250, #1251, #1254 and #1256 were edited to match.

**Question** — Accept `docs/adr/0009-autonomous-delivery-pipeline.md` as written, accept it with
changes, or send it back. It amends CLAUDE.md's "Never merge a PR", which only the owner can do.
Until it is decided, no issue of the Autonomous delivery milestone that merges, promotes or
deploys may start (#1244 to #1246, #1248, #1250 to #1252, #1254 to #1258 carry
`status:blocked`). #1243, #1247, #1249 and #1253 do not depend on it.

**Context** — #1242. The ADR records the choices the owner made in the 2026-11-04 discussion
(three branches with fast-forward promotion of one image, a red class that always waits, forks
never auto-merged or run locally, agents headless on the owner's machine, no production) and
turns them into rules. What was read: `deploy.yml` has never deployed (dead `stag`/`main`
triggers, commented `kubectl`), the two Compose stacks share ports and a project name, and no
workflow runs on `merge_group`.

**What needs the owner, specifically**
1. **The CLAUDE.md text** (ADR, "The CLAUDE.md amendment"). Applied by #1251, not before.
2. **The red class (D3).** The owner's list (auth, crypto, tenant isolation design, destructive
   migrations, Score Engine and SmartScore, licence, pricing) plus four additions this ADR
   proposes: entitlements, `.github/workflows/`, `CLAUDE.md`, and `.claude/` (agents, skills,
   hooks). Without the last three, an agent could widen its own permissions through a green PR.
3. **The owner label.** The label table is fixed. Recommended: authorise `status:needs-owner` as
   a sixth `status:` value rather than a bare `needs-owner`, so it fits the taxonomy and the board
   sync of #1248.
4. **release-please** (D5), a new third-party action. The alternative is a short script in the
   repo that reads Conventional Commits and bumps `VERSION`.
5. **The soak before `master`** (D5). Recommended 24 h.
6. **The licence of `opendefender/agent-team`** (D8). Can wait until #1258; nothing is copied
   before it.

**Options**
- **A (recommended)** — accept as written, with `status:needs-owner`, release-please and 24 h.
- **B** — accept D1, D4, D6 and D7 (branches, pull deploys, board, budgeted agents) and keep the
  owner merging every PR. The pipeline works, the owner stays the bottleneck, and #1251 is
  dropped.
- **C** — send it back.

**Cost of delay** — low per day: #1243, #1247, #1249 and #1253 can proceed. The whole autonomous
loop waits on it.

### D-084 — Organisation switch and MFA: does a factor proved for one organisation count in another? · decided 2026-11-04
**Decided (owner, 2026-11-04)** — option B. A factor proved for an organisation in the current session is remembered, and a switch back into that organisation does not ask again. A factor proved in A never counts for B (D-066 holds). **Limited in time** (owner, same day): a remembered factor expires after 15 minutes by default, configurable up to 30, counted from the proof and never extended by use or refresh. Implementation: #1262, with the clearing events (sign-out, revocation, password change, factor reset, policy change) as acceptance criteria. The account-wide lock question in the paragraph below is not decided by this and stays with #1233.

**Rationale** — members of several organisations should not type a code on every switch back.

**Question** — GHSA-45mr-j2w6-m4jv: switching organisation issued a session for
the target without asking for the authenticator enrolled there or applying its
role policy. The fix runs the sign-in gate for the target organisation on every
switch (`SwitchOrganizationUseCase` → `LoginUseCase.SecondFactorForOrg`), and the
challenge or enrolment issues the session for the organisation its token names.
Whether a factor already proved in the current session may stand in for the
target's is an auth-design choice.

**Options**
- **A (shipped in the fix)** — no. Each organisation keeps its own posture, as
  D-066 decided. A member with an authenticator in B types B's code on every
  switch into B, including a switch back to an organisation they left a minute
  ago, because the session records no factor.
- **B** — remember in the session which organisations' factors were proved, and
  skip the challenge for those. Fewer codes for MSP-style accounts, at the cost
  of a new session claim and its revocation rules.

**Cost of delay** — none: A is the fail-closed behaviour and B can be added later.

**Accepted with A, for the owner to confirm** — a session alone can now trigger
the account-wide challenge lock. Each switch into an organisation with an
authenticator mints a fresh MFA_REQUIRED token, without the password; ten wrong
codes lock code entry for the whole account for 15 minutes
(`mfa_limits.go`, keyed per user), and it can be repeated. Before the fix the
same session holder got straight into that organisation, so this is a far
smaller exposure, and code guessing stays capped by the same lock. Capping
token minting per session would not help (five wrong codes per token, two
tokens reach ten). Because the lock is per user, it also blocks the victim's
own MFA sign-ins in every organisation for as long as it is re-armed, so a
victim whose default organisation has an authenticator cannot sign in to revoke
the stolen session; an administrator still can, and the lock notice tells the
owner. Closing it means changing the lock, for example binding the session
family into a switch-minted MFA_REQUIRED token and revoking that session when
its challenge fails, rather than locking the account. That is lock design and
is left here. devsecops rates it LOW and asks for a tracking issue.

**Related** — while #897 is open, `mfa_secrets.user_id` is unique: a member
holds one secret, under the organisation where they enrolled. A privileged
member enrolled in A whose role in B mandates MFA is sent to enrolment by the
switch and cannot complete it (setup answers 409). The request-time guard
already refuses them in B today, so the switch adds no new lockout; #897 lifts it.
The enrolment screen says so and goes back to the current organisation.

### D-085 — SSO and MFA: may an identity provider's own MFA stand in for the OpenRisk factor? · decided 2026-11-04
**Decided (owner, 2026-11-04)** — option A, as shipped. The OpenRisk factor is asked for after every SSO sign-in; a provider's own MFA claim does not stand in for it. Can be revisited as a per-tenant opt-in.

**Rationale** — fail-closed; trusting a claim from a provider account OpenRisk does not control is the scenario of GHSA-rv5c-pr27-gpxh.

*Raised as D-082 in the GHSA-rv5c-pr27-gpxh commits; renumbered because master's resolved D-082 (branch protection) holds that number.*

**Question** — GHSA-rv5c-pr27-gpxh: an OAuth2 sign-in issued a full session
with no MFA step, so an authenticator enrolled in OpenRisk was never asked for
and the role policy (`MFA_REQUIRED_ROLES`, `/security/mfa-policy`) never
applied. The fix routes SSO through the password sign-in's gate unchanged
(`LoginUseCase.SSOSecondFactor`). Whether a provider-asserted MFA (OIDC `amr`,
SAML `AuthnContextClassRef`) may satisfy the gate is an auth-design choice.

**Options**
- **A (shipped in the fix)** — no. The OpenRisk factor is asked for after every
  SSO sign-in exactly as after a password. A user with MFA at Google and in
  OpenRisk types two codes; a privileged role with nothing enrolled in OpenRisk
  is sent to enrolment once its grace window is over.
- **B** — trust the provider's claim when it says MFA was used, per tenant
  opt-in. One code instead of two, but OpenRisk then trusts a claim from a
  provider account it does not control, which is the scenario the advisory is
  about. Google's userinfo carries no `amr`; Microsoft and most SAML IdPs do.
  Needs a new tenant setting and per-provider parsing.

**Cost of delay** — none: A is the fail-closed behaviour and B can be added on
top later without changing it for tenants that do not opt in.

### D-080 — Licence gate: what legal-counsel says the allowed set does not cover · decided 2026-11-04
**Decided (owner, 2026-11-04)** — option A. One issue per point: #1263 (MPL-2.0 in the EE build), #1264 (third-party notices from the SBOM), #1265 (base images, fonts, assets, bundled services). The MPL/EE position is confirmed by real counsel before the first commercial sale.

**Rationale** — the obligations apply to every distributed copy once a commercial build ships.

**Context** — #774 asked `legal-counsel` to review the allowed set in
`security/license-policy.yaml`. Verdict: approved with notes, advisory only.
The set itself is fine. Three points are outside what the gate can decide:
- **MPL-2.0 in the EE build.** MPL files shipped in executable form still owe
  their source (MPL §3.2), modified or not, and the AGPL path relies on no MPL
  file carrying Exhibit B. The gate sees neither.
- **No NOTICE / attribution inventory.** MIT, BSD and Apache-2.0 all require
  the notice in redistributions. Nothing generates one for the CE and EE
  binaries or the frontend bundle today.
- **Not gated at all**: container base images, bundled fonts and assets,
  bundled services (Redis, Postgres), vendored or copied code.

**Options** — A: open one issue per point and have real counsel confirm the
MPL/EE position before the first commercial sale. B: accept the gap for now.
**Recommendation** — A. The NOTICE inventory can come from the SBOM the
dependency gate already builds.
**Cost of delay** — Low until a commercial build is distributed; then the
MPL and notice obligations apply to every copy.

### D-079 — Licence gate: confirm three licences and two exceptions that arrived after the D-017 census · decided 2026-11-04
**Decided (owner, 2026-11-04)** — option A. The three licences and the two exceptions stay as committed in `security/license-policy.yaml`.

**Rationale** — none restricts use or redistribution and none is copyleft.

**Context** — #457 built the licence gate D-017 asked for
(`.github/workflows/license-gate.yml`, policy in `security/license-policy.yaml`).
Its allowlist was written from the 2026-09-01 census. Re-running the census on
2026-10-28 found licences that entered the tree in between. All are permissive,
so the gate allowlists them to stay green, but the issue's Definition of Done
says new licences are escalated rather than quietly accepted. They are:
- `0BSD` — `tslib` (runtime and dev). OSI-approved, public-domain-equivalent.
- `CC0-1.0` — three copies of `mdn-data`, and one OR branch of
  `type-fest` (dev). Public-domain dedication, free per the FSF.
- `BlueOak-1.0.0` — `lru-cache` (dev only). OSI-approved, with a patent grant.

And two per-package exceptions, not allowlist entries:
- `tween-functions` (via `react-confetti`) declares `"BSD"`, which is not an
  SPDX id. Its LICENSE file is the three-clause text, so it is accepted as
  `BSD-3-Clause`.
- `caniuse-lite` is `CC-BY-4.0` (it was in the census). It is browser-support
  data read at build time, never bundled. It is accepted by name only, so no
  code package can use a content licence.

**Options** — A: confirm as committed. B: remove one or more, which turns the
gate red until the package that carries it is replaced.
**Recommendation** — A. None restricts use or redistribution, and none is
copyleft.
**Cost of delay** — None. The gate is green either way; this only decides
whether the list stays as it is.


### D-087 — Accept ADR 0008, the Canonical Model v1 (#541) · decided 2026-11-03
**Decided (owner, 2026-11-03)** — option A, as recommended. ADR 0008 is accepted as written,
with the confidence defaults of D3 (`confidence/1`), the `compliance_controls` split of D7 and
`ControlTestResult` as a sub-record. D-030 is satisfied for the slice: the Go types and tests may
now be specified in the follow-up issue, and #542 may start.

**Question** — Accept `docs/adr/0008-openrisk-canonical-model.md` as written, accept it with
changes, or send it back. D-030 forbids code on the canonical model until this ADR is accepted,
and #542 (the published schema, the irreversible step) cannot start before it.

**Context** — The ADR specifies the envelope (D2), the source registry and the confidence scale
(D3), the time rule (D4), 18 relationship rows in a closed vocabulary (D5), the seven entities of
the GRC slice (D6), a column-by-column mapping from today's models (D7), and adopts ADR 0004's
`Vendor` and `Assessment` without superseding a field (D8). It changes no table and no code.

**What needs the owner, specifically**
1. **The confidence defaults (D3).** User-entered 0.70 (0.90 once a second person reviews),
   scanner 0.80, threat intelligence 0.40, connector import 0.60, regulatory catalogue 0.90,
   vendor questionnaire 0.50 (ADR 0004, unchanged), derived = the minimum of its inputs. These
   are judgements. Every freshness and correlation figure of the Evidence Fabric inherits them.
2. **The `compliance_controls` split (D7).** One row becomes a `Requirement` and a `Control`.
   Every screen that shows "a control" will show both after #553.
3. **`ControlTestResult` as a sub-record (D1)**, not a twentieth entity.

**Options**
- **A — accept as written.** The follow-up issue for the Go types and tests opens, `#553` and
  `#1217` can be refined, and #542 can start.
- **B — accept with changes** named in the ruling; the ADR is amended in a PR before code starts.
- **C — send back.** Nothing downstream moves.

**Recommendation** — **A**, or B if a confidence default is wrong in the owner's experience.
The values are versioned (`confidence/1`), so changing one later is a rule change, not a
migration, until #542 publishes them.

**Cost of delay** — High: #553, #554, #555, #542 and #1217 all wait on it.

**Blocks** — the follow-up implementation issue · #542 · #553 · #1217.

### D-083 — Canonical model ADR (#541): the GRC slice first, or all 17 entities at once · decided 2026-10-30
**Decided (owner, 2026-10-30)** — option A, as recommended. The ADR on #541 specifies the
envelope, the relationship vocabulary and the slice `Requirement`, `Control`,
`ControlImplementation`, `ControlTest`, `Evidence`, `Risk`, `Finding`; it adopts ADR 0004's
`Vendor` and `Assessment` by reference. The canonical list is now 19 entities. The other ten
are out of scope for v1 and held by a follow-up ADR issue in the same milestone. D-030 stands
otherwise: no code before the ADR is accepted, #542 after it.

**Question** — D-030 wrote the ADR's content as "17 entities". The 2026-09-25 audit on #541
proposes that the ADR specify only the slice the Evidence Fabric (#553 → #554 → #555) needs,
and declare the rest out of scope for v1 inside the ADR. That rewrites what an owner decision
said the ADR contains, so it is not a spec-wording call.

**A second gap the audit did not name.** The slice it lists is `Requirement`, `Control`,
`ControlImplementation`, `ControlTest`, `Evidence`, `Risk`, `Finding`. Two of those,
`ControlImplementation` and `ControlTest`, are **not** in D-030's list of 17. #553 (the
Requirement → Control → Implementation → Test → Evidence chain) needs them as first-class
records. Either the list grows to 19, or they are modelled inside `Control`.

**Context, read on `origin/master` 6a0d855e**
- #541 has been `status:needs-refinement` since 2026-09-04, eight weeks. The audit put it in
  launch Sprint 3 (27 Oct – 7 Nov), which is now. #553, #554, #555 are all
  `status:needs-refinement` behind it; #542 cannot land before it (D-030).
- Precedent: D-044 already specified a slice first (`Vendor`, `Assessment`, ADR 0004, accepted
  in D-045). The owner took that route once.
- `domain.Evidence` (`backend/internal/domain/evidence.go:134`), `domain.Risk`
  (`risk.go:186`) and `domain.Control` (`integration_models.go:36`) exist.
  No `Requirement`, `ControlImplementation` or `ControlTest` type exists.
- 30 files in `backend/internal/domain` import GORM or Fiber today, so the canonical types need
  a package of their own for the purity criterion to be testable. Spec detail, decided on the
  issue, not here.
- Neither "Release 1.2 — Risk Data Plane" nor "Release 1.4 — Evidence Fabric" has a due date.

**Options**
- **A — the slice first, the list grows to 19.** The ADR specifies the envelope, the
  relationship vocabulary, and `Requirement`, `Control`, `ControlImplementation`, `ControlTest`,
  `Evidence`, `Risk`, `Finding`. It adopts ADR 0004's `Vendor` and `Assessment` by reference. The
  other ten (`Asset`, `Threat`, `Incident`, `Mitigation`, `Action`, `Owner`, `System`,
  `Service`, `Policy`, `Signal`) are named out of scope for v1, each with the reason, and a
  follow-up ADR issue holds them. Verbs pointing at them (`Finding --affects--> Asset`) are kept,
  and only their target's shape waits. One ADR of medium size. #553 can be refined straight after.
- **B — all 17 now, as D-030 wrote, and still decide on the two extra entities.** The full
  target in one document. Roughly three times the specification work. Every Evidence Fabric
  issue waits for the last of the 17, including `Signal` and `Incident`, which it never touches.
- **C — the slice first, the list stays at 17.** As A, but implementation and test are folded
  into `Control` as sub-records rather than entities. The count D-030 published holds, but #553's
  chain loses two first-class records, and the envelope (`source`, `observed_at`, `confidence`)
  on a test result is what the Evidence Fabric needs most.

**Recommendation** — **A.** This is sequencing, not a cut. The 17 stay the target, and the
remaining ten get their own issue in the same milestone, the way D-044 handled TPRM. With
11 weeks to the proposed 18 January launch, B puts the Evidence Fabric's whole chain behind
ten entities it does not use. C saves a number and costs the Evidence Fabric the provenance on
test results.

**Cost of delay** — High. Each week is a week that #553, #554, #555 and #542 cannot be
refined. The Evidence Fabric is option A of D-054's launch analysis, and it has no
specification yet.

**Blocks** — #541 (`status:ready`), then #553, #542 and, through them, #554, #555.

### D-082 — Branch protection on master: which checks block a merge, and does a PR need an approval · decided 2026-10-30
**Decided (owner, 2026-10-30)** — option A on checks, `strict: true`, approvals stay at 0.
Applied the same day with the command below. `gh api repos/opendefender/OpenRisk/branches/master/protection`
now returns `{"checks":["Licence gate","CI Status","Tenant Isolation Coverage Gate","Dependency gate",
"E2E (chromium + Mobile Chrome)","Signed-off-by trailer","Frontend Design Tokens","Secret Detection"],
"reviews":0,"strict":true}`. Approvals are revisited when a second person gets write access.

**Context** — #1199. On 2026-10-30, `gh api repos/opendefender/OpenRisk/branches/master/protection`
returned one required context, `Licence gate`, with `strict: false` and
`required_approving_review_count: 0`. A PR that fails the Go tests, the tenant isolation
gate or the dependency gate shows a green merge button. Only the owner can change the
setting.

Every check below runs on `pull_request` against `master` with no path filter, so
requiring it cannot leave a PR waiting on a check that never starts. On the last 19 PRs
into master (#1137 to #1186, sampled 2026-10-30) the check names are exactly these, all
from the GitHub Actions app (id 15368):

| Context | Workflow | What it covers | Red on the 19 PRs |
|---|---|---|---|
| `CI Status` | `ci.yml` | Fails unless backend lint, unit, integration, frontend lint, typecheck, unit and both builds pass. Typecheck holds the OpenAPI lint and the API types drift gate (#814). | 3 |
| `Tenant Isolation Coverage Gate` | `security.yml` | Tenant isolation suite | 0 |
| `Dependency gate` | `dependency-gate.yml` | Vulnerable dependencies | 5 |
| `Licence gate` | `license-gate.yml` | Licence allow-list (already required) | 0 |
| `E2E (chromium + Mobile Chrome)` | `e2e.yml` | The curated PR set from D-043 | 0 |
| `Signed-off-by trailer` | `dco.yml` | DCO, made a required check by D-015 but never switched on | 5 |
| `Frontend Design Tokens` | `ci.yml` | Token and design-system checks. `CI Status` does **not** wait on it. | 1 (#1186, open) |
| `Secret Detection` | `security-scanning.yml` | Secret scan | 0 |
| `SAST Analysis` | `security-scanning.yml` | SAST | 0 |

**Options — required checks**
- **A (recommended)** — the four contexts #1199 asks for (`CI Status`, which also carries the
  OpenAPI drift gate, `Tenant Isolation Coverage Gate`, `Dependency gate`, `Licence gate`), plus
  `E2E (chromium + Mobile Chrome)` (D-043 already made it the PR gate and it was green 19/19),
  `Signed-off-by trailer` (D-015 decided it), `Frontend Design Tokens` and `Secret Detection`.
  Eight contexts.
- **B** — the four from #1199 only. E2E, DCO, tokens and secrets stay advisory.
- `SAST Analysis` and `DAST with OWASP ZAP` are left advisory in both options: their
  findings need triage and a false positive would hold every PR.

**`strict: true`** — #1199 asks for it. The cost is that a PR must be rebased on master
before it can merge, so with several agent PRs open at once, each merge makes the others
re-run CI. Recommended anyway: it is what stops two green PRs from merging into a red master.

**Options — approvals**
- **A (recommended)** — stay at 0 for now. Every PR is opened from `alex-dembele`, GitHub
  does not let an author approve their own PR, and `alex-dembele` is already listed under
  `bypass_pull_request_allowances`. Requiring 1 approval would add a step the only
  maintainer bypasses every time. Revisit when a second person gets write access.
- **B** — require 1 approval now and rely on the bypass.

**Command for option A** (run by the owner; it replaces only the status-check part):
```
gh api -X PATCH repos/opendefender/OpenRisk/branches/master/protection/required_status_checks \
  --input - <<'JSON'
{"strict": true, "checks": [
  {"context": "CI Status", "app_id": 15368},
  {"context": "Tenant Isolation Coverage Gate", "app_id": 15368},
  {"context": "Dependency gate", "app_id": 15368},
  {"context": "Licence gate", "app_id": 15368},
  {"context": "E2E (chromium + Mobile Chrome)", "app_id": 15368},
  {"context": "Signed-off-by trailer", "app_id": 15368},
  {"context": "Frontend Design Tokens", "app_id": 15368},
  {"context": "Secret Detection", "app_id": 15368}
]}
JSON
```
Check: `gh api repos/opendefender/OpenRisk/branches/master/protection --jq '{checks:[.required_status_checks.checks[].context],strict:.required_status_checks.strict,reviews:.required_pull_request_reviews.required_approving_review_count}'`.

**Cost of delay** — every merge until then is gated by the licence check alone. Open PRs
with a red required check (today #1186, red on `Frontend Design Tokens`) will stop being
mergeable the moment the setting changes, which is the point.

### D-081 — Self-hosted flag: what an instance that never sets OPENRISK_DEPLOYMENT gets · raised 2026-10-29 · decided 2026-10-30
**Question** — #612 adds `OPENRISK_DEPLOYMENT` (`self_hosted` | `hosted`), read
once at boot. Unset currently means **hosted**, so nothing changes for the
OpenDefender SaaS on upgrade. `deploy/selfhost/docker-compose.yml` sets
`self_hosted`, but a self-hoster on Helm, a hand-written compose file or a bare
binary gets hosted behaviour until they set the variable.

**Options**
- **A (shipped in #612)** — unset = hosted. The SaaS cannot be opened up by a
  missed variable. A self-hoster outside the official compose has to set one line.
- **B** — unset = self_hosted, and the SaaS deployment sets `hosted`. The open
  source promise holds with zero configuration, but a SaaS deploy that misses the
  variable gives every hosted tenant the full uncapped set.
- Either way, the Helm chart (`helm/openrisk`) should expose the value; it does
  not yet, because which values file the SaaS uses is not in the repo.

**Settled in #612 (owner, 2026-10-29)** — `organizations.plan` defaulted to
`'starter'`, read as legacy Pro, so every new organisation got Pro caps. New
organisations are now Free, and every existing `'starter'` row moves to Free
(`migrations/0082`, plus the boot backfill), since there are no customers yet.

**Cost of delay** — none for #612: A is safe and reversible by changing the
empty case in `ParseDeployment`. It matters before the D-078 caps re-land, since
those caps are what a self-hoster without the variable would then hit.

**Critical path (po-openrisk, 2026-10-30)** — #612 has merged (PR #1167), so
this decision is now the only thing blocking #783, the P1 re-land of the D-078
caps. #783 stays `status:blocked` until it is ruled. Under A as shipped, a Helm,
hand-written compose or bare-binary install would go from today's Free caps
(users, risks, assets) to 1 framework, 2 active rules, 1 scan source, 4 scans a
month, 1 approval workflow and no threat intel: the #1131 incident again.
**Option C (added)** — unset refuses to boot, like a typo already does, and
names the variable in the error; both compose files, the Helm chart (#1185) and
the SaaS set it explicitly. Neither side can be wrong silently. Cost: an
existing install outside the official compose adds one line on upgrade, and
the error tells them which.
**Recommendation** — C, or B if a boot failure on upgrade is not acceptable.
Not A: it keeps the silent cap for every self-hoster the compose file misses.

**Decided (owner, 2026-10-30)** — In the owner's words: "Je choisis C".
An instance that never sets `OPENRISK_DEPLOYMENT` refuses to boot, and the error
names the variable. Both compose files, the Helm chart and the SaaS deployment
set it explicitly. Delivered by #1185 (`ParseDeployment`, compose, CI, chart,
upgrade note), merged on 2026-10-30 through PR #1211, before #783. The SaaS value lives outside this
repo: setting `OPENRISK_DEPLOYMENT=hosted` there, before the #1185 release
reaches it, is an owner/ops action.

**Helm value mandatory (owner, 2026-10-30)** — "fais corriger #1185 pour que le
chart rende la valeur obligatoire". `backend.deployment` has no default in
`helm/openrisk/values.yaml`; the chart uses `required`, so a render without it
fails and names the value and both allowed strings. No silent default anywhere,
in the binary or in the chart.

**SaaS versus anyone (owner, 2026-10-30)** — "Faut bien différencier le Saas
deployment du local deployment par n'importe qui". Asked to settle it, the owner
answered:
- The SaaS config, the only place that says `hosted`, lives outside the public
  repo (private repo or OpenDefender infra secrets). The AGPL repo carries no
  `hosted` deployment file.
- The SaaS does not deploy from `helm/values-prod.yaml`,
  `helm/values-staging.yaml` or `docker-compose.staging.yaml`; they are examples
  for third parties.

So every deployment path in this repo (compose files, Helm values files, `.env`
examples, CI) declares `self_hosted` explicitly, staging included, and a grep
check in #1185 fails if a `hosted` deployment file appears.

### D-078 — Hosted plans: Free does almost everything, in small quantities · decided 2026-10-23
**Decided (owner)** — In the owner's words: "je veux que le plan free permettent
de quasiment tout faire pour voir la puissance de l'app mais qu'il soit limité
et a envie de passer au plan superieur en voyant ce qu'il rate s'il ne le prend
pas, je pense qu'il faut adopter cette philosophie a toutes les features". Then,
on the proposed grid: "Pour free allons sur 1 utilisateur, 30 risques, 30
actifs, un referentiel actif, pour le reste je suis d'accord." Then, the
same day: "oui met 2 utilisateurs a free" — Free keeps 2 users.

**The grid** — hosted plans only; self-hosted stays complete and uncapped
(D-040, D-075).

| | Free | Pro | Business | Enterprise |
|---|---|---|---|---|
| Users | 2 | 10 | 50 | ∞ |
| Risks | 30 | 500 | ∞ | ∞ |
| Assets | 30 | ∞ | ∞ | ∞ |
| Active frameworks | 1 | 3 | 10 | ∞ |
| Active automation rules | 2 | 20 | ∞ | ∞ |
| Notification channels | ✓ | ✓ | ✓ | ✓ |
| Scan sources | 1 | 10 | ∞ | ∞ |
| Scans per month | 4 | ∞ | ∞ | ∞ |
| Approval workflows | 1 | 3 | ∞ | ∞ |
| Audit trail (read) | ✓ | ✓ | ✓ | ✓ |
| Financial quantification | deterministic ALE | Monte-Carlo | Monte-Carlo | Monte-Carlo |
| Smart score, executive dashboard | ✓ | ✓ | ✓ | ✓ |
| Threat intel | 10 most relevant threats | full + enrichment | + manual sync/match | same |
| AI advisor | 10 requests/month | 200 | 1 000 | ∞ |
| Vendors (TPRM) | 3 | 25 | ∞ | ∞ |
| SSO | — | — | — | — (until #1045) |

**What it replaces** — D-075's reading that automation, the scanner and
governance are locked below Pro or Business. They are on every plan, capped by
count. D-077 is settled by it: channels stay open.

**Delivery, as the owner asked** — #783 ships the caps that count rows that
already exist (users, risks, assets, frameworks, automation rules, scan sources,
scans per month, approval workflows). The AI quota, the threat intel preview
and the vendor cap are separate issues; until each ships, that feature keeps
its current gate (AI from Pro, threat intel and vendors from Business), so the
pricing page never sells a quota the code does not apply.

**Revert (owner, 2026-10-29)** — PR #1131, which shipped these caps, was
merged before #612 and capped self-hosted installs; #1159 reverts it on master
(SSO stays off every plan). The caps re-land after #612.


### D-077 — Automation notification channels on Free: keep them open while the rest of SOAR is gated? · decided 2026-10-23
**Question** — D-075 gates automation on hosted plans, Pro and up. #783 mounts
that gate on every `/automation/*` route except the four channel routes
(`/automation/channels`, `/channels/catalogue`, `PUT /channels`,
`/channels/test`). Those channels (Slack, Teams, webhook, SMS) are also how
incidents alert their stakeholders: `internal/infrastructure/incident/notifier.go`
sends only through the automation dispatcher. Incident management is not a
paid line. Gating the channels would take incident alerting away from Free
tenants, a capability `docs/PRICING.md` never sold as paid.

**Options**
- **A (shipped in #783's PR, recommended)** — channels stay open on every plan;
  rules, SLA, history, templates, dry runs and replays are gated. The Automation
  screen keeps its Channels tab usable on Free and blurs the other three.
- **B** — gate the channels too. Free tenants can no longer configure where
  incident alerts go (Slack, Teams, webhook, SMS, e-mail settings).

**Cost of delay** — none for development: the PR ships A and can switch to B by
adding `featAutomation` to four lines of `main.go` plus the route test. It
matters before #783 merges, because B removes a capability from Free.

**Also for the owner, from ADR 0007** — under D-075 Free and Pro hosted tenants
lose the governance screens, including reading the audit trail (the trail is
still recorded). #783 ships that as decided; say if it should change.

**Decided (owner)** — superseded by D-078: automation is on every plan, the
channels with it. Free is capped at 2 active rules instead of locked out.



### D-076 — Compliance on hosted plans: every framework on every plan, a cap on how many are active · decided 2026-10-22
**Decided (owner)** — Option B, amended. In the owner's words: "D-076 : option B, tous les référentiels inclus partout, Mais avec un nombre de compliance defini selon le plan".

**Reading confirmed** — stated back to the owner, no objection: the whole
framework catalogue is available on every hosted plan, no framework is
reserved to a plan. What the plan caps is the **number of frameworks active at
the same time** in a tenant. The owner then set the caps:

| Plan | Frameworks active at once |
|---|---|
| Free | 1 |
| Pro | 3 |
| Business | 10 |
| Enterprise | unlimited |

Self-hosted stays uncapped (D-040, D-075): no coded quota in the AGPL edition.
The Basic / Standard / Advanced / Custom levels on `FeatCompliance` in
`backend/pkg/entitlements/entitlements.go` are dropped and replaced by this
count quota.

**Consequence** — the Compliance row of #783 is now specifiable: a count limit
enforced on framework activation for hosted tenants, shipped after #612 so a
self-hosted instance never hits it. `docs/PRICING.md` and `entitlements.go`
change in #783's implementation, not in the PR that records this ruling.

**Unblocked** — #783 refinement.

**Context, as raised**
**Question** — `docs/PRICING.md` shows the Compliance row as Basic / Standard /
Advanced / Custom across the hosted plans. `FeatCompliance` carries those levels
in `backend/pkg/entitlements/entitlements.go`, but nothing reads them: no route
and no use case behaves differently between Basic and Custom, and nowhere is it
written what each tier contains. D-075 settled that plan gates differentiate
hosted plans only; it did not say what these four tiers mean. Self-hosted is not
affected either way: it gets every framework (D-040, D-075).

**Options**
- **A — Define per-tier content and enforce it on hosted plans.** For example a
  number of frameworks a tenant can activate (Free 1, Pro 3, Business all,
  Enterprise all plus custom frameworks), or which reports and exports each tier
  unlocks. Needs a written definition, a use-case check on framework activation,
  tests per tier, and a PRICING.md row that says it. M, after #612.
- **B — Drop the tiers and include all frameworks on every hosted plan.** The
  row becomes "included" in every column and the levels leave the matrix. S, no
  dependency. Hosted plans then differ on the five D-075 lines, AI, TPRM, limits
  and support, not on regulatory coverage.

**Recommendation — B.** Regulatory depth for francophone Africa (COBAC,
BCEAO-UEMOA, ANTIC-CM) is the main reason to choose OpenRisk over Archer or
OneTrust; rationing frameworks on the Free plan hides the product's strongest
argument from the people evaluating it. D-075 already gives hosted Pro and
Business five more enforced lines on top of the five already gated, which is enough
upgrade case. A also invents a framework count nobody has asked for. If the
owner wants the tiers, A is honest too, but the content of each tier has to be
written before any code.

**Cost of delay** — the Compliance row of #783 cannot be specified, so the
pricing page keeps a row that describes behaviour that does not exist, the same
over-claim D-075 addresses. It does not block the five gates of D-075, which can
ship without it.

**Raised by** — #783 (left open by the D-075 ruling).

### D-075 — Five paid plan lines the backend does not enforce: gate them, or stop selling them? · decided 2026-10-22
**Decided (owner)** — Model A, "par le service". In the owner's words, in order:
1. "Je pense que celui qui self-host doit avoir tout gratuit et vu qu'il maintient lui, mais j'ai aussi envie de le pousser d'une certaine facon a aller sur le Saas, mais le self-host doit pouvoir etre vraiment un OpenSource"
2. "J'aimerais qu'on puisse avoir des fonctionnalites mais limites qui encourageraient a passer sur le Saas"
3. Offered four models (A: limits by hosted service only, code 100% AGPL, D-040 kept · A+B: plus a short commercial-licensed open-core list · B: broad open core · C: quotas coded into the AGPL edition), the owner picked **A**.

**The rule** — Self-hosted is free, complete and fully AGPL; D-040 is confirmed.
No licence keys, no coded quotas, no commercial module and no delayed features
for self-host. The incentive to move to SaaS comes only from things the owner
operates:
- the AI advisor without the customer's own key (already D-040);
- candidate hosted services: anonymised sector benchmarks, an external
  attack-surface scan run from the owner's infrastructure, maintained
  regulatory-watch updates, managed operations / backups / SLA.

These candidates are **ideas, none built**. No code exists for any of them and
none may be described as available (CLAUDE.md rule 12). They are tracked for
refinement in a separate `status:needs-refinement` issue.

**Reading applied** — the owner's words fix the self-hosted side; they do not
say what separates Free from Pro and Business on the hosted service. The
reading taken, as D-040 did for the AI row: plan gates (`RequireFeature`)
differentiate **hosted plans only**. Option A of this item (gate automation,
scanner, CTI, governance and SSO configuration on Pro / Business) applies to
hosted tenants, and ships only after #612, so a self-hosted instance never hits
a gate. If the owner meant something else, this row flips.

**Not answered** — what each Compliance tier (Basic → Custom) contains on the
hosted plans. Raised as D-076.

**Consequence / Unblocked** — #783 can be refined: an ADR recording this
decision comes next, then the criteria (gate the five features on hosted plans,
frontend `FeatureGate`, one Free-refused / plan-allowed test per feature,
`docs/PRICING.md` rewrite). #612 is a prerequisite for the implementation. The
Compliance row of #783 waits on D-076.

**Context, as raised**
**Question** — `docs/PRICING.md` sells Automation (SOAR) and Infra scanner on Pro+,
and Threat intel (CTI), Governance / approvals and SSO / SAML on Business+. The
page also says "the backend enforces it". It does for five features only:
`backend/cmd/server/main.go:1177-1181` mounts `middleware.RequireFeature` for
financial quantification, smart score, executive dashboard, AI advisor and
vendor risk. `FeatAutomation`, `FeatScanner`, `FeatCTI`, `FeatGovernance` and
`FeatSSO` exist in `backend/pkg/entitlements/entitlements.go` and are mounted
on no route. On the frontend, `AutomationPage`, `GovernancePage` and
`ThreatIntel` mount with no plan guard. So a hosted Free tenant gets today, at
no cost, five lines the grid bills for. Either the code catches up with the
grid, or the grid catches up with the code. Changing what a plan grants is a
pricing call (D-006), like TPRM on Business+ was (D-044).

**The Compliance row needs a ruling too.** The grid shows Basic / Standard /
Advanced / Custom. `FeatCompliance` carries those levels in the matrix, but
nothing reads them: no route and no use case behaves differently between
Basic and Custom, and nowhere is it written what each tier contains (which
frameworks, how many, which reports). Under (a) the tiers have to be defined
before they can be enforced. Under (b) the row becomes "included" in every
column.

**Self-hosting is not what this decides.** The issue presents (a) as breaking
for self-hosted installs because they resolve to `PlanFree`
(`backend/internal/application/entitlements/service.go`). D-040 has already
decided that self-hosting is free and complete, scanner, CTI, automation,
governance and SSO included, and #612 (open, `status:ready`) stops self-hosted
from resolving to `PlanFree`. Once #612 lands, these gates only affect hosted
tenants. The break exists only if (a) ships before #612.

**Recommendation — (a), sequenced after #612.** This is a pricing call; the
reasoning is: D-040 put the free/paid line at "self-hosted gets everything,
hosted pays for the plan". Under (b) the hosted Pro and Business plans keep
four and five gated features plus volume caps, which is a thin case for
149 € / 39 000 XAF. And nobody is losing anything they paid for: pilots run on
synthetic data (D-051) and the launch is January 2027 (D-054), so no hosted
customer relies on these routes being free today. If the owner prefers (b),
it is a smaller job and just as honest. What is not acceptable is the current
state, where the page is wrong in both directions.

**Options**
- **A — Gate the five lines on hosted plans.** Mount `RequireFeature` on the
  automation, scanner, CTI, governance and SSO routes; give the three pages a
  `FeatureGate` instead of letting the API return 402; one Free-refused /
  plan-allowed test per feature (#783 criterion 3). SSO: gate the SSO
  *configuration* routes, not `/auth/saml2/*` and OAuth callbacks, which run
  before a tenant is known; a downgraded tenant must still be able to sign in.
  Define the Compliance tiers or drop the levels to "included". Depends on #612,
  M-to-L. Any hosted trial tenant now using these pages loses them when the
  trial ends, which is the intended behaviour of a paid line.
- **B — Move the five lines (and Compliance) to "included" in every column.**
  Edit `docs/PRICING.md` and the matrix in `entitlements.go` so the two agree,
  and make the "the backend enforces it" sentence true by narrowing it. No
  break, no dependency, S. Pro would be sold on AI advisor, financial
  quantification, smart score, executive dashboard and limits; Business adds
  TPRM, SLA and support. The paid offer shrinks, and with it the reason to
  upgrade from Free on hosted.

**Cost of delay** — every day the public pricing page describes a product that
does not exist, the same over-claim #483 just fixed in the README. It blocks
#783 and criterion 5 of #781. The cost grows at launch: once hosted customers
sign up on a grid that is not enforced, (a) stops being a fix and becomes taking
something away from paying users.

**Raised by** — #783 (found during #483, PR #753).

### D-074 — Purge old password-reset rows that hold a plain SHA-256 of an address? · decided 2026-10-21
**Decided (owner)** — Option B, and the same for the audit trail: the plain hashes written before #879 are removed from `auth_audit_logs` too, keeping the rows.
**Applied** — #879, migration `0079_redact_plain_address_hashes`: in `auth_audit_logs`, `email_sha256=<hex>` becomes `email_sha256=redacted` (date, IP, user agent and outcome stay); `password_reset_tokens` rows whose link expired more than an hour ago are deleted, and the backend keeps deleting them every hour (`DeleteExpiredBefore`, `main.go`). Irreversible: the down migration changes nothing.
**Raised by** — #879 security review (D-065 applied).
**Context** — `password_reset_tokens` keeps one row per "forgot password" request, for every address typed, registered or not, and nothing ever deletes them. Rows written before #879 hold a plain SHA-256 of the address, reversible with a list of candidates by anyone with the database or a backup. A row is only read for the one-hour rate-limit window and the 30-minute token life.
**Options**
- **A — leave them.** Nothing to run; the residual stays, documented under D-065.
- **B — purge expired rows** (`expires_at` older than one hour) once, by migration, and keep purging on a schedule. Irreversible, and it also removes the history of reset requests.
- **C — purge once, only rows created before the switch.**
**Recommendation** — B. The rows have no use after the window, and every one written before #879 is exactly the data D-065 meant to protect. The audit trail (`auth_audit_logs`) keeps the record of reset requests.
**Cost of delay** — Low: needs database or backup access to exploit.

### D-073 — Sign-up with an address that already has an account: say so, protect the account · decided 2026-09-15
**Decided (owner)** — Tell the person plainly that an account already exists, offer sign-in and password reset with the address prefilled, and protect the account.
**Rejected** — The same "check your inbox" answer for every address, plus an email to confirm every new account. It removes the instant sign-in at registration, and it makes sign-up impossible on an instance without SMTP.
**Cost, stated** — Whether an address is registered can still be found out. The per-address limit stops one address being probed again and again, and the owner is told when it happens. Testing many addresses once each is bounded only by the per-IP limit (10 per 15 min). A taken `username` is checked before the address, so it answers the same whatever the address and cannot be used to test one (fixed after the #686 security review).
**Known limit** — If Redis is down, each replica counts and claims the alert on its own: up to N×5 attempts an hour and N alerts a day on N replicas. The #688 sign-in lock behaves the same way.
**Applied** — #686:
- `POST /auth/register` answers `409` with `EMAIL_ALREADY_REGISTERED`, compared on the normalised address. A username collision stays `USERNAME_TAKEN` (#687).
- Per address, on top of the per-IP limit: 5 duplicate attempts per hour, then refusals for one hour with `429`, `Retry-After` and `REGISTER_RATE_LIMITED` (`backend/internal/application/auth/register_duplicates.go`).
- The owner is emailed at most once per address per 24 h, in FR or EN, with links to sign in and to reset. The email has no attempted password and no requester data. A mail failure never changes the answer.
- Every duplicate attempt is in `auth_audit_logs` (`action=register`, `success=false`, IP, user agent, the address hashed in the reason — `email_hmac=` since #879 — never in clear).
**Reversible** — Yes. Going to the uniform answer means a confirmation-email step at sign-up and a decision on instances without SMTP.

### D-072 — Backend coverage gate: a 44% ratchet instead of a 50% line nobody met · decided 2026-10-15
**Decided** — Option B. The backend coverage gate is a floor at 44.0%, compared to one decimal. It is raised by hand whenever coverage goes up, and never lowered without a decision here.
**Rationale (owner)** — Matches the recommendation. A gate that fails on every run protects nothing: a drop from 44% to 30% would have looked the same as today. The floor catches every drop from now on, and 50% stays as a goal to reach rather than a failure nobody reads.
**Consequence** — Already applied by PR #963 (`.github/workflows/ci.yml`, `FLOOR=44.0`). "Backend Unit Tests" is green on master. A PR that adds tests may raise `FLOOR` in the same diff. Lowering it needs a new entry here. Going back to A is a one-line change.
**Unblocked** — nothing was blocked. #957 is already closed.
**Renumbered** — this entry was raised as D-071 on 2026-10-14, a number already taken by the agent-package vulnerability decision (#910) below. D-071 now refers only to that one.

**Raised by** — #957. Lowering a quality gate is not an agent's call, so it was recorded here even though it was already in the PR.
- The CI step required 50% backend coverage. Master measured 44.4%, so the step failed on every run and the whole CI Pipeline stayed red for at least 60 runs on master.
- Options were A (keep 50% and stay red), B (the floor) and C (drop the gate and rely on the per-use-case test rules in CLAUDE.md).

### D-072 — Go toolchain: 1.25 → 1.26 · decided 2026-10-14
**Decided (owner)** — Move to Go 1.26 (option A), in #979.
**Context** — The Dependency gate was red on master. Five HIGH advisories in
the Go 1.25.14 standard library (CVE-2026-78667, -78669, -97031; GO-2026-6599
and -6600, which govulncheck marks REACHABLE) have fixes only in 1.26.9 and
1.27.2. Go 1.25 gets no more security releases now that 1.27 is out. The fix
for golang.org/x/net (CVE-2026-78669, v0.60.0) also requires go 1.26.
**Options** — A: upgrade to 1.26. B: a dated 90-day exception, which keeps
shipping reachable vulnerabilities. C: retire the gate.
**Applied** — `backend/go.mod` sets `go 1.26.9`. The builders use
`golang:1.26-alpine`, CI uses `go-version: '1.26'`, and CLAUDE.md's Stack
line says Go 1.26. Under 1.26.9, backend build, vet, tests and golangci-lint
v1.64.8 pass, and govulncheck reports 0 reachable vulnerabilities.
`agent/go.mod` (the separate agent module) stays on go 1.25. Nothing flags it
only because nothing scans it: the Dependency gate covers backend/ and
frontend/. Its upgrade, its scan and the committed binary are #989.
**Reversible** — Yes, but going back means shipping the advisories above.

### D-071 — Vulnerabilities from the agent's packages: collection, Windows, egress, UI · decided 2026-10-14
**Decided (owner)**
1. **osquery required**: no native fallback. A host without it reports `osquery_missing`, and the README documents installing it.
2. **Windows matched now through NVD**, against the recommendation (collect now, match later). Each program is resolved to a CPE whose vendor matches the publisher, then checked with `virtualMatchString`. Findings carry `match_method=nvd_cpe` and confidence 0.6, and are marked "à confirmer".
3. **OSV and NVD lookups on by default**, with a per-tenant switch. Only package or program name, version and ecosystem are sent, never hostnames, IPs or tenant identifiers.
4. **UI**: "Lancer un scan" on the vulnerability page, with per-host inventory status in the asset drawer. The Infrastructure launcher's "Vulnérabilités" type ships with #912.

EPSS stays empty (no feed exists, follow-up to propose), and air-gapped installs show "source injoignable".

**Raised by** — #910. The issue assumed an embedded osquery, an EPSS feed and a design screen; none exists (spec `docs/910_AGENT_PACKAGE_VULN_SCAN.md`, "Current state").
**Consequence** — Windows coverage depends on NVD's CPE dictionary and rate limits (5 requests/30 s without `NVD_API_KEY`), so a Windows host is matched in the background over minutes. Every NVD-derived finding states its lower confidence.
**Unblocked** — #910.

### D-066 — MFA: one authenticator per person, or one per organisation? · decided 2026-10-11
**Decided** — Option B, per membership. The unique index on `mfa_secrets` becomes `(user_id, tenant_id)`; each organisation enrols its own factor.
**Rationale (owner)** — Matches the recommendation: every query is already scoped by membership, and each tenant keeps its own security posture.
**Consequence** — #897 implements it: one migration relaxing the index, `StartMFAEnrolment` upserts on `(user_id, tenant_id)`, a test enrolling one person in two organisations. Going back to A later would need secrets deduplicated, so treat the migration as one-way.
**Unblocked** — #897.

**Raised by** — #714, tracked in #897. This is tenant-isolation design, so it is escalated rather
than fixed in place.

**Context**
- `mfa_secrets.user_id` is unique on its own, but every read and write is scoped by
  `(user_id, tenant_id)`: sign-in, the MFA gate, the status resolver and setup.
- So a person enrolled in organisation A has, seen from organisation B, no factor. B's
  setup can still never store one, because the `user_id` row already exists under A. If
  their role in B requires MFA, they are locked out of B when the grace period ends. Since #714 setup answers
  `409 already_enabled` there instead of a `400` with database text, but still refuses.
- This comes from reading the code; it has not been reproduced live.

**Options**
- **A — per person.** One secret per user, valid in every organisation. Reads drop
  `tenant_id` on `mfa_secrets` (gated by the user's own identity instead). The schema is
  simplest, but an organisation's admin then relies on a factor that another
  organisation's policy governs.
- **B — per membership.** The unique index becomes `(user_id, tenant_id)`. Each
  organisation enrols its own factor; the queries stay as they are. Cost: one migration,
  and a person carries one authenticator entry per organisation.
- **C — keep as is.** Multi-organisation members whose role requires MFA stay stuck.

**Recommendation** — **B.** It matches every query already written and keeps each
tenant's security posture its own. The migration relaxes one unique index, and
`StartMFAEnrolment`'s upsert target moves from `(user_id)` to `(user_id, tenant_id)`.

**Cost of delay** — Low today (multi-organisation accounts are rare), high for any MSP-style
customer.

**Blocks** — #897.

### D-070 — Vendors: ship without domains and review dates? · decided 2026-10-11
**Decided** — Option A. #908 ships with the weak points and the questionnaire due date; questionnaire domains and a review cadence are built in #942.
**Rationale (owner)** — Matches the recommendation: the page is honest and useful now, and #942 is a model change that deserves its own review.
**Consequence** — #908 criteria 2 and 3 are met as delivered in PR #943, the "by domain" and "next review" parts moving to #942, which still needs its Definition of Done and a milestone.
**Unblocked** — #908 (PR #943).

**Raised by** — #908, tracked in #942. It narrows two acceptance criteria of a milestone
issue, so it is escalated rather than decided in place.

**Context**
- The vendors design shows a score per questionnaire domain and a "prochaine revue" date.
- Questions have no domain, and there is no review cadence. Both would be invented.
- #908 shows instead the five answers that weigh most in the latest score (same
  contributions as the score itself) and the questionnaire due date while one is open.

**Options**
- **A — ship #908 as is**, and do domains and cadence in #942 (a migration on
  questionnaire questions, a setting per service criticality).
- **B — hold #908** until #942 is done.

**Recommendation** — **A**. The page is honest and useful today; #942 is a model change
that deserves its own review.

**Cost of delay** — Low for A. B holds the whole vendors redesign.

**Blocks** — #908 criteria 2 and 3 (the "next review" and "by domain" parts only).

### D-068 — Loss-exceedance curve: sample how often losses happen? · decided 2026-10-11
**Decided** — Option B, FAIR-lite 1.1: events per year drawn from Poisson(ARO), in a dedicated release.
**Rationale (owner)** — Matches the recommendation: frequency is half of FAIR, and a curve saying a calm year is impossible should not reach a risk committee.
**Consequence** — #931 follows its option-2 criteria: Poisson draws, `FormulaVersion` bump, FR/EN methodology text, convergence test (mean within 1 % of LEF × PERT mean), release note saying the bands moved. The ALE does not change. The frozen Risk.Score formula is not touched.
**Unblocked** — #931 (still needs a Definition of Done and a milestone).

**Raised by** — #904, tracked in #931. A change to the quantification model, so it is
escalated rather than made in place.

**Context**
- The financial page now draws the loss-exceedance curve from the portfolio Monte Carlo
  (FAIR-lite 1.0). That model fixes each risk's yearly frequency at its ARO and samples
  only the loss size, so every simulated year contains every expected event.
- Result: the curve is an S between the best and worst plausible totals, and the
  probability of a quiet year is 0. On the parity dataset it reads 100 % up to ~90 M FCFA,
  then falls to 0 % by ~180 M. The mockup shows a decaying curve, which is what a model
  that also samples the number of events produces.
- The ALE (the mean) does not depend on this choice; the P10/P50/P90/P95 band and the
  curve do.

**Options**
- **A — keep FAIR-lite 1.0.** The page shows the S honestly; nothing else moves.
- **B — FAIR-lite 1.1.** Draw events per year from Poisson(ARO). ALE unchanged, bands
  widen, the curve decays like the mockup. `FormulaVersion` bump and a release note,
  because every band on every screen moves.

**Recommendation** — **B**, in its own release. Frequency is half of FAIR, and a curve
that says "a calm year is impossible" is not one a risk committee should read.

**Cost of delay** — Low. The page is correct for the model it states.

**Blocks** — #931 only.

### D-064 — Sign-in lock: anyone can keep an address locked · decided 2026-10-11
**Decided** — Option B, a trusted-device cookie (OWASP "device cookies").
**Rationale (owner)** — Matches the recommendation: it removes the lock-out where it hurts, the owner on their usual device, without loosening anything for an unknown device, and needs no third party.
**Consequence** — #879 criterion 1: a successful sign-in plants a signed cookie tied to the account; a locked address still accepts attempts from a browser carrying a valid cookie for it, with its own small budget. The key is a server secret with rotation, and the cookie is revoked with the sessions. Until it ships, A stands: the lock is bounded and the reset works.
**Unblocked** — #879 criterion 1.
**Applied** — #879 (2026-10-21). Every sign-in that ends in a full session plants the cookie, through `/auth/login` or the MFA challenge:
- **The cookie:** `__Secure-or_trusted_device` over HTTPS. HttpOnly, Lax, `Path=/api/v1/auth`, 90 days. It is signed with HMAC-SHA256 and carries the account, a random device id and the issue time in µs.
- **The key:** `DEVICE_COOKIE_KEY`, optional, derived from `AUDIT_HASH_KEY` when unset; at least 32 characters in production when set. `DEVICE_COOKIE_PREVIOUS_KEY` handles rotation.
- **On a locked address:** a valid cookie **for that account** is evaluated against its own budget, 5 failures in 15 min, then a 15 min lock. All the account's devices share a ceiling of 20 failures an hour. A success clears only the device budget, never the address lock. Anything else gets the same 429 as before, and the account is looked up by the cookie's id, so timing tells nothing about the typed address.
- **Revocation:** the cookie is revoked with the sessions through `users.devices_revoked_at` (migration 0080), stamped by password reset, password change and "sign out other devices". The generic user `Update` never writes that column, so a sign-in in progress cannot undo a revocation. After a password change, the browser that made it gets a fresh cookie; after "sign out other devices", only if it already held one.

**Raised by** — #688 (PR #874), tracked in #879. Since #688, 10 failed sign-ins on one
address, from any source, lock that address for 15 minutes. The lock is bounded (refused
attempts don't extend it) and a password reset ends it. Changing who gets through a lock
changes the auth design, which CLAUDE.md reserves to the owner.

**Context**
- Anyone who knows an address can re-lock it every 15 minutes, without its password. They
  gain nothing, but the owner is kept out until they reset their password.
- The MFA challenge lock (#689) has the same property, already accepted. There it needs the
  password; here it needs only the address, which is often public (a CISO's email address
  appears on the bank's website).
- The per-IP buckets don't help: the attacker controls their sources.

**Options**
- **A — keep it as is.** The way out is the password reset, already documented in the spec.
  No code.
- **B — trusted-device cookie (OWASP "device cookies").** A successful sign-in plants a
  signed cookie tied to the account. A locked address still accepts attempts from a browser
  carrying a valid cookie for that account, with its own small budget. The attacker locks
  out only unknown devices. Cost: a new signed cookie (key, rotation, revocation with the
  sessions), about one issue of backend work plus tests.
- **C — progressive delay instead of a hard lock.** Each failure beyond N adds a growing
  server-side delay for that address, capped. The owner can still get in, slowly. Still
  denial-of-service-able, and it ties up a request worker for the length of the delay.
- **D — CAPTCHA after N failures.** Turns the lock into a human check. Cost: an external
  dependency (often paid, and it sends visitor data to a third party), a hard sell for a
  self-hosted GRC product; poor accessibility.

**Recommendation** — **B.** It removes the denial of service where it hurts (the owner on
their usual device) without loosening anything for a new device. It is the mechanism OWASP
recommends for exactly this case, and it needs no third party. A stays acceptable in the
meantime: the lock is bounded and the reset works.

**Cost of delay** — Low. No abuse observed; the reset is the workaround.

**Blocks** — #879 criterion 1.

### D-065 — Audit trail: hash the address with a key, not plain SHA-256 · decided 2026-10-11
**Decided** — Option B, HMAC-SHA256 with a dedicated server key (`AUDIT_HASH_KEY`, required in production).
**Rationale (owner)** — Matches the recommendation: the trail keeps the "one address hammered from many IPs" signal and becomes useless for re-identification without the key.
**Consequence** — #879 criterion 2: audit entries and the Redis lock keys use the keyed hash; the reset limiter may follow (only in-flight one-hour counters reset). Boot in production refuses a missing key with a message naming the variable; self-hosting docs list it. Rotating the key breaks correlation between periods of the trail, which the docs say.
**Unblocked** — #879 criterion 2.
**Applied** — #879 (2026-10-21): `domain.HashEmailForReset` is HMAC-SHA256 under `AUDIT_HASH_KEY`, so the audit trail (label `email_hmac=`), the Redis keys of the sign-in and sign-up limits, and the reset limiter all use it. Production boot refuses a missing key, or one under 32 characters (`backend/cmd/server/audit_hash_key_wiring.go`). The installer fills it on new and existing `.env` files; `docs/SELF_HOSTING.md` gives the upgrade step and says what rotation breaks. Entries written before the switch could not be re-keyed without the addresses; per D-074 they are redacted, and expired `password_reset_tokens` rows purged (migration 0079). Helm takes the key from `secrets.inline.auditHashKey` into the `openrisk-secrets` Secret, and the render fails without it.

**Raised by** — #688 (PR #874), tracked in #879. Every failed sign-in is audited with
`email_sha256=<hex>`. Changing that hash means a server key, so a crypto design choice.

**Context**
- An unsalted SHA-256 of an address can be reversed by anyone holding a list of candidate
  addresses (the client directory, a LinkedIn export): hash each one and compare. Reading the
  audit trail is already a privileged action, but an audit export travels (to auditors, to
  a SIEM).
- The same function, `domain.HashEmailForReset`, keys the password-reset limiter
  (`password_reset_tokens.email_hash`) and the sign-in lock keys in Redis.

**Options**
- **A — keep SHA-256.** Consistent everywhere, no key to manage.
- **B — HMAC-SHA256 with a dedicated server key** (for example `AUDIT_HASH_KEY`, required
  in production) for the audit trail and the Redis keys. The reset limiter can follow: its
  window is one hour, so switching only resets the counters in flight. Cost: one secret to
  provision and keep. Rotating it breaks correlation between the old and new periods of the
  trail.
- **C — no address in the audit trail.** The "one address hammered from many IPs" signal is
  lost, which is the reason #688 added it.

**Recommendation** — **B.** It keeps the correlation signal while making the trail useless
for re-identification without the key. It's a real cost for self-hosters (one more secret),
so the boot should say clearly which variable is missing.

**Cost of delay** — Low. The trail is only readable by privileged roles today.

**Blocks** — #879 criterion 2.

### D-069 — Console redesign: the owner's review of the epic · decided 2026-10-09
**Decided** — Comments on #899, applying to every child issue still open:
- **A. Risk score, no ambiguity.** The frozen formula is never bent to the mockup (no
  "sur 25"). One source of truth for the computation; one display format in the register,
  the matrix, the risk detail and exports; inherent and residual scores always labelled
  as such; automated tests on both the figures and how they are shown.
- **B. Dashboard keeps role and period.** The role selector stays where switching really
  changes the view (it does: counters and priorities differ per business role). The
  period control stays, and applies consistently to every period-bound indicator without
  recomputing scores over another window. Alerts form a compact stack under the title,
  critical first: active P1 incident, security block (e.g. MFA obligation), onboarding or
  configuration action.
- **C. One shared Select.** A single design-system Select replaces native selects:
  keyboard navigation and visible focus, search on long lists, disabled / loading / error
  states, accessible labels, menus not clipped by containers, Escape closes without
  losing the value. Shared by filters, infrastructure forms, roles and mitigation owners.
- **D. Topology keeps its power.** Zoom and pan, search and centre on an asset, node
  selection with details, critical assets distinguished, an accessible list/table of
  dependencies. Labels adapt to zoom; details on hover or selection.
- **E. AI and Threat Intel claim no certainty.** Threat Intel relevance is explained
  (assets, CVEs, sector, sources). The AI assistant entry stays on recommendations with
  the risk's context, and is never the sole justification of a risk or compliance
  decision. IOC matches are absent or explicitly unavailable until log ingestion exists.
- **Validation checklist** (16 items) posted on #899; every child PR checks itself
  against it, including 1440 px, 1280 px and a narrow viewport.
**Supersedes** — D-067's "the design's role switch is not built".
**Consequence** — #901 merged without the role switch, the period control and the
alert stack: tracked as a follow-up. The shared Select is its own issue, a prerequisite
for #912, #913, #914 and #923. A, D and E are noted on #913, #907, #911 and #920.

### D-067 — Console redesign: four calls made at kick-off · decided 2026-10-08
**Decided** — For the October 2026 redesign (#899), the owner chose:
1. **Exposure score keeps its direction.** The design draws a security score
   where higher is better; ours is an exposure score where 0 is no exposure.
   It stays as it is and is labelled "Score d'exposition" everywhere. No
   formula change, no ADR.
2. **Automatic vulnerability scanning** goes through the agent's package
   inventory (osquery) matched against OSV/NVD in the backend (#910). No paid
   service, no new scanner embedded in the agent.
3. **Blocks with no data source**: built when the backend work is small; when a
   new source is needed (log ingestion for IOC matches) the block keeps the
   design's layout with an honest empty state and a follow-up issue.
4. **Default theme** follows the OS, as before.
**Also** — the dashboard's view follows the account's business role; the
design's role switch is not built. The 3D tilt of D-063 does not survive the
redesign: the new score card has none, and the owner asked for the design as
drawn.
**Unblocked** — #900 to #924.

### D-063 — 3D tilt on the overall score card: ship it · decided 2026-10-01
**Decided (owner)** — Option A: ship a restrained tilt now. The owner's answer was
"livre maintenant la phase 5", read as "ship the tilt", so the agents' recommendation (B,
drop it) is overruled.
**Rationale (owner)** — The tilt was part of the phase 5 plan, and the restraints in option
A answer the objections raised: at most 2° per axis, 800px perspective, only with
`(hover:hover) and (pointer:fine)` under `motion-safe`, no glare and no moving shadow.
It sits on the `DashboardPage.tsx` wrapper and never inside `ScoreGauge`.
**Consequence** — #751 is closed (phase 5 merged in #847), so the work is tracked in
**#856** (`status:ready`, milestone `ds-v1`) with those restraints as acceptance criteria.
**Numbering** — This entry was raised as "D-061" on 2026-09-29, a number already used by
the SSO/MFA decision below. It was renumbered D-063 so every number is unique.
**Unblocked** — #856.

### D-062 — Asset-criticality term of a risk with no linked asset: 1.0 · decided 2026-10-01
**Decided (owner)** — Option A: 1.0, neutral. A risk with no linked asset scores P × I.
**Rationale (owner)** — Matches the recommendation. It is what the Score Engine worker,
the handlers and the demo seed have always stored, so no stored score moves and no
backfill is needed. Only the breakdown and score-working views, which displayed 1.5,
change.
**Consequence** — `domain.NoAssetCriticalityFactor = 1.0` and
`domain.RiskAssetCriticality` are the single derivation for every score writer and
reader (PR #855). Moving to 1.5 later means changing that constant and writing a backfill
of stored scores.
**Unblocked** — PR #855 / #792 can merge with no open question.

### D-061 — SSO accounts turn MFA off with an authenticator code · decided 2026-09-30
**Decided (owner)** — An account with no local password (identity-provider sign-in)
confirms turning MFA off with a **current TOTP code** from its authenticator app. Backup
codes are not accepted for this. Accounts with a password keep confirming with the
password, and a code does not replace it.

**Why it came here** — #754 made the disable endpoint re-verify the password. An SSO account
has no password to re-verify, so the first version refused it outright (409
`no_local_password`). Letting it through some other way changes the auth design, which
CLAUDE.md says the owner decides. The owner asked for it directly on 2026-09-30.

**Consequence** — `DisableMFAUseCase.WithTOTPKey` decrypts the stored secret and checks the
code. A wrong or missing code gets 401 `wrong_code` and counts against the same 5-per-15-minute
per-account budget. Without the key wired, SSO accounts are still refused, so a
misconfiguration fails closed. `/auth/me` now returns `has_password` (a boolean, never the
hash) so the dialog asks for the right proof. Backup codes are left out because they are the
factor most often written down next to the workstation, which is the threat #754 is about.
A TOTP code is valid for about 90 s (±1 step) and is not marked as used, the same as at login:
someone who watched a code being typed could replay it inside that window. That matches the
existing login challenge and is not made worse here.

**Unblocked** — #754, PR #848.

### D-060 — animated KPI counters: an in-house rolling counter on the three KPIs of #751 · decided 2026-09-28
**Decided (owner)** — **A, against the recommendation** (B, change once).
An in-house slot-reel counter (transitions.dev `spinning-counter`) goes on the three KPIs of
#751 phase 3. RareUI stays excluded (D-059). The `@number-flow/react` ban in
`frontend/eslint.config.js` stays, because it is a third-party dependency, but the phase 3
PR rewords its message so that an in-house ticker is allowed. With reduced motion the final
value shows at once. Whether `useCountUp` and its duplicate are replaced by the new counter
is left to the phase 3 implementation.

**Consequence, stated plainly** — for about a second after load, each of the three KPIs shows
a number that is not the data; a screenshot taken in that window is wrong. The owner accepted
that cost.

**Raised by** — #751, phase 3. It asks for "KPIs (risk score, open findings, % compliance) →
`animatedcounter` + `spinning-counter`". The house rule points the other way, so the choice
belongs to the owner before any phase 3 code.

**Context** — Three facts pull in different directions:
- `frontend/eslint.config.js:178` bans `@number-flow/react` because "animated number tickers
  make a figure unreadable while it settles. Render the value; if it must change visibly,
  change it once."
- A count-up already ships anyway. `useCountUp` (1100 ms ease-out from 0, reduced-motion
  shows the value at once) runs on the dashboard KPIs (`features/dashboard/DashboardPage.tsx:431`,
  `features/dashboard/shared.tsx:120`), `shared/ScoreGauge.tsx:56`, `shared/ui.tsx:338` and two
  onboarding pages. There are two copies of it (`shared/ui.tsx:19`, `features/dashboard/shared.tsx:17`).
- D-059 makes any counter an in-house build; RareUI's `animatedcounter` is out either way.

**Options**
- **A — follow the issue.** Build a slot-reel counter (transitions.dev `spinning-counter`) and
  put it on the three KPIs. Relax the lint message to allow in-house tickers. For about a
  second, every KPI shows a number that isn't the data.
- **B — change once (the lint rule's wording).** No counting. When a KPI's value changes,
  swap it with the transitions.dev `number-pop-in` (a short blur-slide of the new digits,
  about 250 ms), and render it plainly on first paint. Remove `useCountUp` and its duplicate
  (shrinks the code; rule-consistent).
- **C — status quo.** Keep `useCountUp` where it is, add nothing, and strike the KPI line from
  #751.

**Recommendation** — **B.** A GRC dashboard gets screenshotted into board decks and read by
auditors. A figure that is mid-count when the page is captured is wrong in the capture. B
still gives the "premium" moment the issue wants on the event that matters, a value changing,
and it resolves the contradiction instead of papering over it.

**Cost of delay** — Low. Phase 3 is the only thing waiting, and phase 2 can go first.

**Blocks** — #751 phase 3 KPI line.

### D-057 — CIS Controls and PCI DSS stay at family level for the launch; licence question later · decided 2026-09-28
**Decided (owner)** — **C for the launch, then A or B, matching the recommendation.**
`cis-v8` (18 rows) and `pci-dss-4.0` (12 rows) stay at family level for January, and the
product and the README say so. After the launch the question is revisited: reference-only
rows reviewed by counsel (A), or a licence from CIS / PCI SSC (B). #809 deepens NIST 800-53,
NIS2 and DORA only.

**Raised by** — #809. Licensing is the owner's call (CLAUDE.md).

**Context** — `cis-v8` ships 18 rows and `pci-dss-4.0` ships 12, against 153 safeguards and
about 250 sub-requirements. CIS Controls v8 is published under CC BY-NC-ND 4.0, and OpenRisk is
also sold under `LICENSE.commercial`. The PCI DSS text is copyrighted by PCI SSC. Going deeper
means either reproducing text we may not have the right to ship, or writing our own wording
against their identifiers.

**Options**
- **A — reference-only rows**: identifier plus our own short wording, no reproduced text,
  reviewed by counsel.
- **B — ask CIS and PCI SSC** for a licence or a membership that covers the use.
- **C — leave both at top level**, and state it in the product and the README.

**Recommendation** — **C for the launch, then A or B.** NIST, NIS2 and DORA (#809) can be
deepened without a licence question; CIS and PCI wait for a written answer.

**Cost of delay** — Low for the launch. Medium for payment-sector prospects.

**Blocks** — any extension of #809 to CIS or PCI.

### D-056 — the legacy `control_evidences` table is dropped, once #813 criterion 1 is proven · decided 2026-09-28
**Decided (owner)** — **A, matching the recommendation.** The table is dropped, on one
condition: #813 criterion 1, a SQL check on a production-like database proving every row
exists in the evidence library, is pasted on the issue first. The migration `down` recreates
an empty table; the data loss that implies is accepted. #813 is unblocked.

**Raised by** — #813. Dropping a table is irreversible (CLAUDE.md: "any schema migration
that drops or renames a column").

**Context** — The evidence library (`domain.Evidence`, migration 0052) is the only register
the product reads. `control_evidences` is backfilled into it at every boot
(`cmd/server/main.go:1408-1415`) and kept "for a release" (`cmd/server/schema.go:155-158`).
The Evidence Fabric (#554) adds a hash and a chain of custody, and a second table outside
that chain would be a gap an auditor can find.

**Options**
- **A — drop it** once a SQL check proves every row exists in the library on a
  production-like database, with a migration `down` that recreates the empty table.
- **B — keep it read-only** (revoke writes, keep the rows) for one more release.
- **C — keep as is.**

**Recommendation** — **A**, gated by the SQL proof of #813 criterion 1. B only if a
self-hosted customer is known to run a version older than migration 0052.

**Cost of delay** — Low now, higher once #554 seals evidence.

**Blocks** — #813.

### D-055 — structural tenant guard: a GORM callback now, Postgres RLS after the launch · decided 2026-09-28
*Implemented by #808; see D-111 and ADR 0011.*

**Decided (owner)** — **C, matching the recommendation.** The GORM callback (A) is built
inside #808 before the launch. Postgres Row-Level Security (B) comes after the launch, behind
its own ADR. Neither covers #807 (P0, `status:ready`): a query that is filtered but acts on
the wrong scope passes both. #807 stays a separate fix.

**Raised by** — #808. It touches the design of tenant isolation, which CLAUDE.md reserves to
the owner.

**Context** — Tenant filtering is enforced by review. On `master` `6a8c964` there are 100
direct `database.DB` calls in `internal/handler`. #807 is a defect that passed that review:
each query was fine, but the effect crossed the tenant boundary.

**Options**
- **A — a GORM callback (tests and staging)** that fails any query on a tenant-scoped table
  whose `WHERE` has no `tenant_id`, with an explicit allowlist. Reversible and cheap. It catches
  missing filters, not wrong ones.
- **B — Postgres Row-Level Security** with `SET app.tenant_id` per transaction. It is enforced
  by the database even against a buggy query, but it touches every connection, the workers
  and the migrations, and it needs an ADR.
- **C — both, A now and B after the launch.**

**Recommendation** — **C.** A fits in #808 before the launch at no design risk. B is the
defence-in-depth a regulated buyer's security review asks about. It gets its own ADR after
January.

**Cost of delay** — Medium. Each new handler written the old way adds to the debt.

**Blocks** — criterion 5 of #808 (RLS evaluated, not implemented).

### D-054 — the January 2027 launch keeps every release train in scope · decided 2026-09-28
**Decided (owner)** — **C, keep everything, against the recommendation** (A, Trust +
Engine + Evidence Fabric). No issue moves to `tier:5-deferred`, and the `v1.0 — Launch`
milestone is not created.

**Consequence, stated plainly** — the entry below said twelve sprints; the real figure is
**eight two-week sprints** (16 weeks from 2026-09-28 to mid-January). With four release
trains sharing that capacity, none of them is expected to be finished in January. The scope
question will come back, and the brief will raise it again as soon as the burn-down shows it.

**Raised by** — the direction audit of 2026-09-25 and the launch board #815. Cutting a
milestone's scope is the owner's call (CLAUDE.md, Autonomy).

**Context** — 298 issues are open. The engine the differentiating workflows sit on is not
specified yet: #541 and #553 are `status:needs-refinement`, and the Closed-loop and Evidence
Automation KPIs are at 0 % (ROADMAP, "L'étoile polaire"). Twelve two-week sprints separate
28 September from mid-January (wrong: it is eight, see above). What does not fit has to be named, not left to slip silently.

**Options**
- **A — launch on Trust + Engine + Evidence Fabric (killer workflow B).** trust-v1 complete,
  the GRC slice of the canonical model (#541, #553), then #554, #555, #811, #809, #556, #489.
  Release 1.3 (auto-draft), 1.5 (governed AI) and 1.6 (ecosystem) come after the launch.
  The vision issues (no-code #385-#389, marketplace/SDK #390-#393, predictive AI #394-#401,
  Wave 2/3/5 features #202-#221) move to `tier:5-deferred`.
- **B — launch on Trust + killer workflow A (Signal → Risk).** Needs #541-#545 (ingestion,
  normalisation) plus #547-#550 (auto-draft, validation queue). More differentiating, but it
  depends on connectors and on the canonical model shipping in the same window: higher risk.
- **C — keep every release train in scope for January.** Not achievable. It spreads the
  capacity over the four trains and ends with none of them finished.

**Recommendation** — **A.** Evidence and time-bound decisions are what the regulated buyers
of #494 (a COBAC-supervised bank, a microfinance institution) test first. It reuses what
already exists (evidence library, crosswalks, governed acceptance) and it is the part where
Vanta and Drata win today. Workflow A remains the first release after the launch.

**Also needed from the owner** — (1) the GA date: the proposal is the week of
**18 January 2027**; (2) a `v1.0 — Launch` milestone with that due date, because the session
that built #815 could not create milestones; (3) confirmation to apply `tier:5-deferred` to
the vision issues listed in option A (nothing is closed, D-031 is the precedent).

**Cost of delay** — High. Every week without a scope decision is a week the board orders but
does not bind.

**Blocks** — the binding order of #815; the `tier:5-deferred` sweep.

### D-053 — the audit journal's retention floor goes from 30 to 365 days · decided 2026-09-28
**Decided (owner)** — **B, matching the recommendation.** The floor rises from 30 to 365
days; 0 (keep forever) stays the default. The implementation is follow-up issue #821, since
#486 is closed. The check is `AuditRetentionPolicy.Validate` in `internal/domain/audit_chain.go`
(lines 211-224 on 2026-09-28), and the panel copy in `AuditIntegrityPanel.tsx` still says
"Minimum 30 days". No customer-facing claim is written before a compliance check.

**Raised by** — #486 task 3 ("a configurable retention policy, with a floor configuration
cannot lower"). Choosing the value is a compliance and product decision.

**Context** — The floor exists and is in code, not configuration: `AuditRetentionPolicy.Validate`
accepts 0 (keep forever, the default) or 30 to 3 650 days. Nothing in the environment or the API
can go below 30. But 30 days is short for the markets we sell to: banking supervisors commonly
expect several years of records.

**Options**
- **A — keep 30 days.** The floor is a safety net against mistakes, not a legal minimum.
- **B — raise it to 365 days.**
- **C — raise it to 5 years (1 825 days)**, closer to what a supervised bank keeps.

**Recommendation** — **B.** It stops the obvious mistake without imposing a banking rule on
every customer; a stricter tenant can already set a longer window. Needs a compliance check
before it is written into any customer-facing claim.

**Cost of delay** — Low. The default is "keep forever".

**Blocks** — nothing; task 3 of #486 is met as the code stands.

### D-052 — legacy Postgres audit rows get tolerant verification; nothing is rewritten · decided 2026-09-28
**Decided (owner)** — **A, matching the recommendation.** For a row sealed before #486
that fails verification, the verifier tries the sub-microsecond values Postgres may have
rounded away (±500 ns). No stored row is rewritten. #486 is closed, so the work is
follow-up issue #820.

**Raised by** — #486. It touches the tamper-evidence design and any fix to past rows is
irreversible, so it is the owner's call.

**Context** — `AuditEvent.SealChain` hashed `created_at` with Go's nanoseconds. Postgres stores
microseconds, so no row read back from Postgres could re-hash to its sealed value: on a real
database `GET /governance/audit-events/verify` reported **every** entry as `hash_mismatch`.
Every earlier proof of the chain ran on sqlite, which keeps nanoseconds, so nobody saw it.
#486 truncates to the microsecond before hashing (`internal/domain/audit_chain.go`) and adds
`audit_chain_pg_test.go`, which fails without the fix and passes with it. New entries verify.
Entries already written on a Postgres deployment still carry hashes over nanoseconds that the
database threw away; they will keep failing verification.

**Options**
- **A — tolerant verification for legacy rows.** For a row that fails, try the 1 000 possible
  sub-microsecond values (Postgres rounds to the nearest microsecond, so the lost part is in
  ±500 ns). A row whose content was edited still fails: only the timestamp's lost digits are
  searched. Cost: up to 1 000 SHA-256 per legacy row, once per verification. Rewrites nothing.
- **B — seal the past.** Write one `AuditChainSeal` per tenant marking every entry up to the
  fix as "sealed before verification was sound", and verify only after it. Honest, but it
  declares a stretch of history unverifiable.
- **C — re-hash legacy rows.** Rewrites the audit trail. Not recommended: it is exactly the
  operation the chain exists to make detectable.

**Recommendation** — **A.** It recovers the integrity proof for existing customers' history
without touching a single stored row, and it does not widen what an attacker can change.

**Cost of delay** — On any existing Postgres deployment the integrity panel shows the whole
journal as altered. An auditor who opens it before this is settled sees a false alarm.

**Blocks** — the Definition of Done of #486 on existing deployments (new ones are fine).

### D-051 — pilots start on synthetic data; an external pentest comes before any production data · decided 2026-09-28
**Decided (owner)** — **B, with A's scope fixed now, matching the recommendation.**
The pilots of #494 start on synthetic or non-sensitive data. An external penetration test
happens before any production data enters the platform. Its scope is fixed today so quotes can
be collected: authentication and sessions, tenant isolation, the file and import endpoints,
the Helm and self-host deployments. No spend is committed today.

**Raised by** — #485 task 6, linked to #494 (recruiting three pilot organisations: a bank under
COBAC supervision, a microfinance institution, a GRC consultancy). It costs money, so it is
the owner's call.

**Context** — No external penetration test has ever been run; SECURITY.md now says so
openly. The internal audit (`docs/security/AUDIT_2026-07.md`) is not independent, and it marked
finding F-08 (example credentials in the guides) as fixed while about fifteen guides still
showed `admin123` until #485. A supervised bank will almost certainly ask for a recent
third-party report during procurement.

**Options**
- **A — budget a scoped test before the first pilot handles real data.** Scope: authentication
  and sessions, tenant isolation, the file and import endpoints, the Helm and self-host
  deployments. Quotes need to be collected; no amount is assumed here.
- **B — start the pilots on synthetic or non-sensitive data, and test before any production
  data.** Keeps the calendar of #494, and moves the cost a few months later.
- **C — no test for now.** Rely on the disclosure policy and the internal audits. Likely to block
  the banking pilot at procurement.

**Recommendation** — **B, with A's scope fixed now.** It keeps #494 moving without putting
real customer data on an untested platform, and gives time to collect quotes.

**Cost of delay** — The bank pilot in #494 may stall at the security questionnaire; the other
two are less likely to ask.

**Blocks** — #485 task 6; possibly the banking pilot in #494.

### D-050 — no history rewrite for the old default credentials; they are rotated · decided 2026-09-28
**Decided (owner)** — **A, matching the recommendation.** History is not rewritten.
**Owner action**: rotate the administrator password on staging, on the demo, and on the
2026-09-09 manual install.

**Raised by** — #485 task 2 ("décider si une réécriture d'historique est nécessaire").
A rewrite is irreversible, so it is not an agent's call.

**What `git log -S` and a full gitleaks scan found** (gitleaks 8.21.2 over 1 496 commits, 2026-09-24)
- `admin123`: present since 2025-11-24 (`df7ab12b`) in the seed, the E2E workflow, and about
  fifteen guides. It is a default, not a secret: anyone who has read the source knows it. It is
  gone from every live path since #485; only a detection constant and the history still hold it.
- Two 32-character example passwords in README.md and docs/SELF_HOSTING.md (`8xKq2m…`,
  `e7733bb5`/`16d60194`, then `ccsc7T…`, `95695f79`, 2026-09-09). The second was added the
  day the self-host install was "verified by hand on a clean stack", so it may be a password an
  installer actually printed. Replaced with a placeholder in #485.
- 33 other hits, all checked by hand: documentation placeholders (`YOUR_TOKEN`, truncated JWTs,
  `opnrsk_abcd1234…`), test fixtures, a `k8s/secret.yaml` whose value decodes to the text
  `base64encodedvalue`, and a local invitation token in a `.playwright-mcp/` snapshot
  (localhost, test domain, expired after 72 h). No live key, token or cloud credential.

**Options**
- **A — no rewrite, rotate.** Change the administrator password on every instance seeded before
  #485, and on any instance that ever used the `ccsc7T…` password. The backend now logs a
  `SECURITY WARNING` at every boot while `admin@opendefender.io` still accepts `admin123`.
- **B — rewrite history** (`git filter-repo`) to drop those values. It does not unpublish them
  (forks, clones, caches and archives keep them), it invalidates every clone, fork and open PR,
  and it breaks the commit references in `docs/JOURNAL.md`, the CHANGELOG and the issues.

**Recommendation** — **A.** Once published, a credential is neutralised by rotating it, not
by editing history. B has a certain cost and no security benefit.

**Owner action needed either way** — rotate the administrator password of every instance you
run that was first started before #485 (staging, demo, the 2026-09-09 manual install).

### D-049 — the first administrator must change the generated password, enforced server-side · decided 2026-09-28
**Decided (owner)** — **A, matching the recommendation.** A `password_change_required`
flag on the user, set by the seed and enforced by a server-side middleware: until the password
changes, the session only reaches `POST /auth/password/change` (#720) and `/auth/me`. One
column is added, nothing is dropped. Clearing the flag deletes the generated password file.
#485 is closed, so the work is follow-up issue #822.

**Raised by** — #485. The issue asks that "le premier démarrage génère un mot de passe aléatoire
et impose son changement". The first half is implemented; the second is auth design, so it
comes here instead of into the PR.

**Context** — Since #485 the first boot never seeds `admin123`. The backend uses
`INITIAL_ADMIN_PASSWORD`, or generates 32 random characters (about 190 bits) into a `0600`
file and logs only the path (`backend/internal/handler/seed_admin.go`). Nothing yet stops that
administrator from keeping the generated password forever, and the file stays on disk until
someone deletes it. The only existing mechanism, `password_reset_required` (#784), goes through
the emailed reset flow, which a fresh self-hosted instance often cannot use (no SMTP).

**Options**
- **A — `password_change_required` flag on the user.** Set by the seed. Sign-in succeeds, but
  the session is restricted to `POST /auth/password/change` (#720) and `/auth/me` by a
  middleware until the password changes. The frontend sends the user to the change-password
  screen. Changing the password clears the flag and deletes the generated file. Needs a
  migration (one column added, nothing dropped), a middleware and a guarded route. The
  restriction must be enforced server-side, or the flag is cosmetic.
- **B — the generated password expires.** It is valid for N hours, after which only the reset
  flow works. Simpler, but it depends on SMTP and does not force anything within those N hours.
- **C — stay as built.** A strong random password plus the documentation telling people to
  change it. The warning at boot covers only the old `admin123`.

**Recommendation** — **A.** It is the only option that actually forces the change, and it
reuses the password-change endpoint decided in D-047. B fails exactly where self-hosters are,
without mail.

**Cost of delay** — Low to medium. The generated password is strong and never logged. The
exposure is a readable file left in the secrets volume and an administrator password that
may never be rotated.

**Blocks** — #485 task 1, second half ("impose son changement").

### D-059 — RareUI's real licence is MIT + Commons Clause + Attribution: declined, the six components are built in-house · decided 2026-09-25
**Decided (owner)** — **A, matching the recommendation.** No RareUI code enters the repository. The six
components #751 names are built in-house on `framer-motion` and transitions.dev. RareUI
may be used as a visual reference only: no file, no line and no port of its source.

**What this does to D-058** — its RareUI half is **void**. The `motion` ban at
`frontend/eslint.config.js:183` **stays** (D-024 §2 is not lifted, since nothing needs
`motion`), and D-019 is not amended: the six components are in-house builds like every other
primitive. What D-058 still decides is that #751 proceeds with its phases as written, with
in-house components wherever the issue names a RareUI one.

**Raised by** — #751, Step 0. The install was stopped before any file was copied. D-058 was
decided on the licence of the wrong repository, and the correct one changes the question.

**Facts, checked 2026-09-25**
- The source of rareui.com is **`swamimalode07/rare-ui`**: 1455 stars, pushed
  2026-09-25, homepage `rareui.com`. It is not `Codewithswappy/RareUI`, the MIT repo cited
  in D-058. That repo has none of the six components.
- Its `LICENSE` is **"MIT + Commons Clause License Condition v1.0 + Attribution"**,
  © 2026 Swami Malode. On top of MIT's terms it adds two conditions:
  - *Attribution*: any project that ships part of it must carry "a visible link to
    https://rareui.com", in a footer, an about page, a credits screen or the README.
  - *Commons Clause*: "you do not sell, sublicense, or redistribute the components
    themselves, whether alone, in a bundle, or as a ported version."
- `registry.json`: all six components depend on `motion`, and `notification-bell` also on
  `@radix-ui/react-slot`. Each one is a single file under `components/ui/`.

**Why this can't be settled by an agent**
- OpenRisk is published as source under **AGPL-3.0-only**, with an EE under
  `LicenseRef-OpenRisk-Commercial`, and `shared/ds/` is Apache-2.0 (D-014/D-016).
  Committing these files to a public repository redistributes the components' source.
  That looks like exactly what the Commons Clause forbids. AGPL-3.0 §7 and §10 also forbid
  imposing "further restrictions" on recipients, which the Commons Clause is. The two
  licences look incompatible whichever directory the files land in.
- The EE is sold, and "sell … in a bundle" is also restricted.
- This is licensing, so it goes to the owner under CLAUDE.md, and to `legal-counsel` for
  an opinion. It isn't a decision about the design.

**Options**
- **A — decline RareUI and build the six in-house** on `framer-motion` and transitions.dev.
  RareUI can serve as a visual reference, but no code is copied. No new dependency, and
  the `motion` ban stays useful.
- **B — ask the author for a written exception** (a dual licence or an MIT grant for
  OpenRisk), then vendor under D-020 with the notice. #751 stays blocked until the reply.
- **C — vendor anyway, with the attribution link.** This is not recommended: it looks like
  an infringement in a public repository, and it can't be withdrawn once published.

**Recommendation** — **A**, with B in parallel if the owner wants a specific RareUI
component. Every component in the list is buildable in-house at a few hundred lines. The
AGPL is not negotiable; the author's goodwill is.

**Cost of delay** — Low. Phases 1–5 of #751 that rely only on transitions.dev (CSS, no
licence issue) can go ahead. The six RareUI components are blocked.

**Reversible** — A and B, yes. C is not, once pushed to the public repository.

**Blocks** — #751, Step 0 (the RareUI half), and every phase item that names a RareUI
component.

### D-058 — #751 "premium visual overhaul": RareUI adopted as written · decided 2026-09-25
**Decided (owner)** — **Option C, as written.** RareUI goes in through the shadcn CLI, as
#751 specifies.

**Rationale (owner)** — Chosen **over the recommendation**, which was A: transitions.dev
only, on the existing `shared/ds/` primitives, with no new dependency. The owner accepts
the cost of a second animation runtime and duplicated primitives in exchange for the
RareUI components as they are published. This is recorded plainly because the argument
runs the other way. A future reader shouldn't have to work out that it was considered.

> **Correction, 2026-09-25, same day** — the licence facts below are about the wrong
> repository. rareui.com is `swamimalode07/rare-ui`, licensed **MIT + Commons Clause +
> Attribution**, not plain MIT. Nothing was installed. The question this raises is
> open as **D-059** and suspends the RareUI half of this decision until it is answered.
> **D-059 = A (same day)**: the RareUI half is void, and the `motion` ban stays. See D-059.

**Facts this was decided on, checked 2026-09-25**
- The only public RareUI repository found, `Codewithswappy/RareUI`, is MIT ("Copyright (c)
  2025 Swapnil Kalambe (RareUI)") and `"private": true`. It depends on
  **`motion ^12.23.24`** and **`three ^0.181.2`**.
- Its homepage is `rareui.in`. #751 links `rareui.com`, whose registry (`/r/*.json`) was
  behind a Vercel bot checkpoint and couldn't be read.
- `shared/ds/` already ships `Tabs`, `Menu`, `Modal`, `Tooltip`, `Checkbox`, `OtpField`
  and `Drawer` (D-019, D-023).
- transitions.dev is CSS only. Its skills are already installed.

**What this amends**
- **D-024 consequence 2 is lifted for `motion`.** The `no-restricted-imports` entry for
  `motion` in `frontend/eslint.config.js` may be removed by the PR that first installs a
  RareUI component. `@number-flow/react` stays banned; nothing here concerns it.
- **D-019 is amended for the RareUI components #751 names**: `tasklist`,
  `animatedcounter`, `proximitysidebar`, `otpinput`, `deletebutton` and
  `notificationbell`. Everything else is still built in-house.

**What still binds, because it isn't a design choice**
- **MIT notice retention (D-020).** MIT requires the copyright line and permission notice
  to travel with the code. Each installed RareUI file keeps its notice, and a row goes into
  `frontend/design-system/NOTICE` when the file lands under the Apache-2.0 boundary. The
  first PR confirms that the `rareui.com` registry is the `Codewithswappy/RareUI` source,
  or records where it actually comes from.
- **The 180 KB preloaded budget may only be lowered**
  (`frontend/scripts/check-bundle-budget.mjs`). `motion` and `three` stay out of the
  preloaded graph, in a lazy chunk if needed. If a component can't be loaded lazily, that
  goes back to the owner; the ceiling isn't raised by default.
- **`prefers-reduced-motion` and AA contrast**, as #751 already requires. The keyboard and
  focus contract of any `shared/ds/` primitive that is replaced must hold. Its existing
  tests are kept and must still pass against the RareUI version.

**Reversible** — yes, while it stays uncommitted to a release: uninstall the components and
restore the lint rule. After that the cost grows with every call site.

**Unblocked** — #751, back to `status:ready`. As #751 itself says, each phase lands as
atomic commits and is reviewed before merge.

### D-047 — authenticated password change: kept as built · decided 2026-09-24
**Decided (owner)** — **A, keep as built.** The owner asked for a test before closing it; the
test below was run first.

**Context** — #720 added `POST /auth/password/change` (PR #726, merged 2026-09-21). It needs
the current password, applies the same `pwpolicy` as reset and registration, sits behind the
existing `authRateLimit`, revokes every session and re-issues one for the calling device, answers
409 to accounts without a local password, and writes an audit event plus a dedicated email.

**Options put to the owner**
- **A.** Keep as built.
- **B.** Revoke everything and force a fresh sign-in on the calling device too.

**Verification before closing (2026-09-24)**
- On `master` (917e13c): `go test ./internal/application/auth/ ./internal/handler/auth/
  ./internal/handler/ -run 'ChangePassword|Authz'`: the 7 `TestChangePassword_*` tests,
  `TestChangePasswordHTTP` and the authz matrix all pass. `vitest run
  changePasswordCard.test.tsx`: 4 passed.
- Live, on the local stack (backend image built 2026-09-23), two devices signed in to one
  account, with CSRF tokens sent as the browser does:
  - wrong current password → 403 `wrong_current_password`;
  - change from device A → 200 with `reauthenticate: false`; A's `/auth/me` and refresh → 200;
  - device B's refresh → **401** (revoked); B's access token still answers 200, as documented
    (valid until it expires, 15 min);
  - old password → 401, new password → 200;
  - `auth_audit_logs` holds `password_change` failure (`wrong_current_password`) and success.
- **Not verified live:** the notification email (the local stack has no SMTP transport), the
  409 for an SSO-only account, and the rate limit (not exercised, to avoid locking the local IP).

**Rationale** — The behaviour matches what was described. It reuses mechanisms the product
already relied on, and the caller is not signed out after proving their password.
The missing per-account counter stays tracked by #688.

### D-048 — refresh rotation gets a grace window, and a derived successor · decided 2026-09-23
**Decided (owner)** — **Add the window, with an idempotent replay.** Escalated because it
changes what reuse detection means, which is auth design and not a fix.

**Context** — #775 showed a family revocation could leave behind the token the winning
rotation was about to insert. Fixing that (#776) made the outcome consistent: a concurrent
refresh of one token signed the client out entirely, winner included. That is faithful to
reuse detection as written, and wrong in practice — two tabs waking together, a retry after a
timeout or an app resuming from background produce exactly that pattern, and none of them is
a theft.

**What changes** — A token rotated less than `RotationGracePeriod` (10s) ago and presented
again is served the successor the first rotation already minted, rather than a sibling of its
own. The successor is `HMAC(server key, family_id || presented token)`: deterministic, so
every request in a burst converges on it; keyed, so holding a token does not let anyone
compute the rest of the chain offline. Past the window, when the device fingerprints
disagree, or when the successor has itself been spent, reuse detection applies unchanged and
takes every token of the family. Implemented in #777.

**Why not a sibling per replay** — It was the first design, and it trades a visible failure
for an invisible one. Two live tokens under one `family_id` both rotate happily, neither ever
replays a spent token, and reuse detection never fires again: a thief runs alongside the owner
indefinitely. One live token per family is what keeps the lineage detectable.

**Why not a `refresh_token_families` table** — A row carrying `revoked_at`, checked at insert,
closes the #775 race too, but it still revokes on every concurrent refresh, so the user is
signed out just the same. It costs a migration for no change to what the user sees. It becomes
worth doing the day a lineage must record *why* it died, or be revoked from outside the
refresh path.

**Cost of the window** — A thief replaying a stolen token within 10 seconds of its rotation is
served the same token the owner holds. They share one live token, so the next rotation by
either side spends it and the other's use is caught as reuse. Nothing durable is gained.

**No new secret** — The HMAC key is derived from the RSA signing key the token manager already
holds. Rotating that key at worst makes a replay in flight at that instant mint a sibling.

### D-046 — ADR 0004 D6: the reminder worker's two departures are accepted as built · decided 2026-09-15
**Decided (owner)** — **Keep both departures that PR #679 flagged, and amend D6 to match.** Both
answers match the recommendation.

**Context** — Building #672 (PR #679), two sentences of ADR 0004 D6 could not be honoured as
written. The implementation departed from them and flagged both for confirmation instead of
deciding alone:
1. D6 says every reminder mints a new token that supersedes the previous one. On a server with
   no mail transport, that token reaches nobody, and the vendor's working link would answer 410.
2. D6 says minting the token, stamping the reminder and writing the audit event are one
   transaction. The audit recorder writes to its own hash-chained store, which cannot join a
   TPRM transaction.

**Options put to the owner**
- On 1:
  - **A.** Keep the link: stamp the reminder, mint nothing, and tell the owner in-app
    (`mail_unavailable`).
  - **B.** Follow D6 literally: mint anyway, which strands the vendor until someone resends.
  - **C.** Skip the reminder entirely without mail: no stamp and no owner notice.
- On 2:
  - **A.** Write the audit event best-effort immediately after the commit, as every other TPRM
    audit event is.
  - **B.** Guarantee it through an outbox in the TPRM transaction, relayed to the audit store:
    an audit redesign, which needs its own ADR.

**Decided** — 1 → **A**, 2 → **A**.

**Rationale**
- **On 1:** a reminder exists to get an answer, and superseding the one link the vendor can use
  works against that. The owner still learns that a chase is needed.
- **On 2:** it matches every other TPRM audit event and needs no change to the audit design. The
  accepted cost, stated: a crash between the commit and the audit write loses that one
  reminder's audit event. The reminder itself stays stamped, and the mail and the owner's
  notice are unaffected.

**Reversibility, stated** — both are reversible.
- **On 1:** a later change only affects reminders sent after it.
- **On 2:** an outbox can be added later without changing stored data.

**Consequence**
- ADR 0004 D6 is amended in place to describe the built behaviour.
- No code change: PR #679 already implements both, and its tests pin them.
- #672 is not blocked.

**Unblocked** — nothing was blocked; this confirms PR #679 as reviewable against its ADR.

### D-045 — ADR 0004 (Vendor and Assessment, TPRM v1) is accepted as written · decided 2026-09-15
**Decided (owner)** — **A.** Accepted as written, with no amendment. Matches the recommendation.

**Context** — D-030 forbids code on `Vendor` and `Assessment` before their ADR. ADR 0004 (#668,
PR #675) specified both inside D-044's four answers. It also made choices of its own, which were
put to the owner explicitly:
- score thresholds 70 / 40 / 20;
- an unanswered question counts as unfavourable, and N/A is excluded;
- every reminder issues a new link, and the previous one answers 410;
- 7 days of grace after the due date;
- no IP address or user agent stored;
- no pre-filled regulatory questionnaire in v1.

All six stand as written.

**Rationale** — every choice follows from D-044 or from a pattern already in the code: ADR 0001's
vendor-as-asset, the invitation token, and `MitigationDueWorker`.

**Reversibility, stated** — the ADR can still be amended cheaply until #670 merges. After that,
two things are partly irreversible:
- **mailed link format** — once the link format has been sent to vendors, links already in their mailboxes keep it;
- **stored scores** — scores stored as `vendorscore/1` are never silently recomputed, so a formula change needs a new version.

**Consequence**
- ADR 0004 status becomes `accepted`.
- #669 and #670 move to `status:ready`: their only block was this ADR.
- #671, #672, #673 and #674 stay `status:blocked`, now only on sibling issues, as listed in epic #214.
- Epic #214 moves to `status:in-progress`.

**Unblocked** — #669 · #670.

### D-044 — TPRM v1 is built, and its slice of the canonical model is specified first · decided 2026-09-15
**Decided (owner)** — four answers, given together:
1. **Order: ADR first.** `Vendor` and `Assessment` are specified in ADR 0004 (#668) before any
   code. This respects D-030 without waiting for all 17 entities of #541.
2. **Public link: an opaque token, and nothing else.** 256 random bits, **stored hashed
   only**, bound to one assessment, with expiry, revocation and rate limiting. No vendor
   accounts and no one-time code.
3. **Scoring: a separate vendor score** from 0 to 100, from weighted answers. It is **never** an
   input to `Risk.Score`, SmartScore or asset criticality, so the frozen Score Engine does not
   change and needs no ADR.
4. **Plan: Business and Enterprise.** Free and Pro do not get TPRM.

Choices 1 to 3 match the recommendation. No recommendation was made on the plan: it is a
pricing decision.

**Context** — the request was "TPRM v1: registre fournisseurs, questionnaire envoyable par lien
public, scoring, relances J-7/J-3/J-1, lien fournisseur→actif→risque". The spike meant to decide
whether OpenRisk has TPRM at all (#495) was open with no answer. #214 already held this scope
under a retired Wave milestone (D-029). `Vendor` and `Assessment` are canonical entities of
#541, which D-030 forbids coding before its ADR.

What exists was read, not assumed:
- A vendor is already an asset of category `vendor`, with an attribute schema
  (`backend/internal/domain/asset_schema_defaults.go`) and a drawer type (ADR 0001, D5b).
- Asset-to-asset edges exist (`AssetDependency`), and risks link to assets through `risk_assets`.
- **Nothing exists** for questionnaires, assessments, public links, vendor scores, reminders,
  or plan gating of TPRM.

**Consequence**
- #495 is answered.
- ADR 0004 is proposed on #668.
- Six implementation issues are opened `status:blocked` on its acceptance, under epic #214.
- #541 must adopt or explicitly supersede ADR 0004's shapes; it must not define competing ones.

**Not decided here** — the content of ADR 0004. It needs its own acceptance.
**Unblocked** — #668.

### D-043 — what the PR-blocking E2E gate should be, now that it can run · decided 2026-09-15
**Decided (owner)** — **B.** Pull requests run a curated blocking set,
`journey.members` included, within the 25-minute budget; the full suite runs nightly.
The set lives in `tests/e2e/pr-gate.txt`. A spec joins it once it passes in CI, is held
out only with an issue number, and is re-admitted when that issue makes it green.
Implemented on #297 / PR #661.

**Context** — `E2E (chromium + Mobile Chrome)` in `.github/workflows/e2e.yml` has been
blocking every PR without running a single test. Its backend could not start: first it had
no RS256 keys, then no migrations directory. #297 (PR #661) fixes both. On the PR's own run
(job 104040601377, `ec52b0b`), the backend and frontend came up and `global-setup` seeded,
and Playwright started **284 tests with 1 worker and 2 retries**. After 20 min 43 s the job
hit its **25-minute budget** (`timeout-minutes: 25`) and was cancelled. By then it had
reached only 4 spec files, with **24 passed and 16 failed** as the final state of each test
(73 result lines including retries, 14.8 s average).

At that rate the suite needs well over an hour. `journey.members.spec.ts`, the spec #297
must prove, is alphabetically later and was never reached. Locally, on a CI-equivalent
stack, it passes 12/12 on both projects. The failures sit in specs that had not been
running either, so they are drift that nobody saw, not regressions from #661.

So merging #661 turns the check from "red at startup" into "red, or cancelled at 25
minutes". Deciding what blocks a merge, and how many CI minutes it may cost, is a
merge-policy and budget question, not an implementation detail.

**Options**
- **A — Merge #661 as it is.** The whole suite stays the PR gate. The check stays red until
  every failing spec is fixed, and journey coverage further down the alphabet stays
  unproven meanwhile. Cheapest now. A permanently red required check teaches people to
  ignore it.
- **B — A curated blocking set on PRs, the full suite nightly.** PRs run the specs that pass
  today, `journey.members` included, within the 25-minute budget. The full suite moves to
  the scheduled job, which already exists. Each failing spec is fixed under its own issue
  and re-admitted to the PR set when green. The PR gate becomes meaningful immediately.
  Risk: a spec left out of the PR set can regress unnoticed until the nightly run.
- **C — Raise the timeout (about 90 min) and drop PR retries to 0.** Everything runs on
  every PR. Slow feedback, the check is still red until every spec is fixed, and it costs
  more CI minutes.
- **D — Shard the suite across parallel jobs.** Each shard needs its own Postgres, Redis,
  backend and frontend. Full coverage within the budget, at several times the CI minutes,
  which is money, plus workflow complexity.

**Recommendation** — **B.** It is the only option where a red E2E check means "this PR broke
a journey that worked" from day one. A gate that is red for other reasons protects nothing.
The re-admission rule keeps the blocking set growing, not frozen.

**Cost of delay** — every PR merged meanwhile is still unchecked in a browser, exactly as
before #661. #297 cannot meet its criteria 1–2 (a CI run proving `journey.members`) under
the current 25-minute gate.

**Blocks** — #297 / PR #661 criteria 1–2.

### D-042 — ADR 0003's residual constants are accepted as written · decided 2026-09-10
**Decided (owner)** — the credit table and both scaling constants stand:
`implemented` with evidence **1.00**, `implemented` without **0.70**,
`in_progress` **0.30**, `not_implemented` **0**, `not_applicable` **excluded from
numerator and denominator**; `effectiveness = 0.80 × coverage`;
`residual = inherent × (1 − effectiveness)`.

ADR 0003 moves to `accepted` and `Risk.ResidualRisk` may be written.

**Rationale (owner)** — matches the recommendation. It is the only table
currently defensible without inventing data: nothing in the framework catalogues
carries a per-control weight or importance, so any finer weighting would be
authored rather than sourced, which RULE #12 forbids. The two numbers that carry
a product judgement rather than a technical one were weighed and kept:

- **0.80** is a FLOOR ON THE RESIDUAL, not a cap on ambition. A fully covered
  risk keeps 20% of its inherent exposure, because a product that lets a control
  set drive a risk to zero teaches its users that paperwork eliminates risk.
- **0.70** for an unevidenced `implemented` will visibly cost tenants points and
  will be the first thing a customer asks about. That is the intended teaching:
  an auditor discounts a control that is claimed but not proven, and so does the
  product. Worth saying plainly in the UI copy rather than letting them discover
  it.

**Consequence** — **IRREVERSIBLE FROM THE FIRST WRITE.** D-013 made this
reversible only while nothing persisted; once tenant rows carry a residual,
changing any of these five numbers silently restates their history. A later
formula therefore takes a NEW version — `ResidualFormulaVersion` is stamped on
every computed result and must be persisted alongside any stored value, so a
`residual-v1` figure is never reinterpreted under `residual-v2` rules
(`pkg/scoring/residual.go`).

**Process note, recorded against myself** — CLAUDE.md says agents escalate by
appending to THIS FILE. This decision was flagged only in #438's issue comments
and PR bodies for four PRs, so `/decide` would have shown an empty register while
the one thing blocking persistence sat elsewhere. Escalation means writing here.

**Unblocked** — #438: ADR 0003 → `accepted`, and the reveal's write path.

### D-040 — what a self-hosted instance gets · decided 2026-09-09
**Decided (owner)** — "Si une personne veut héberger lui-même tout sera gratuit
sauf ce qui nécessite un appel API que j'ai configuré, un peu comme avec l'IA —
il ne l'aura pas."

Self-hosting is **free and complete**. The line is not features-versus-features
and not volume: it is **who pays for the outbound call**. Anything that runs on
the operator's own infrastructure is included. Anything that consumes an API the
owner configures and is billed for is not.

**Mapping, established from the code rather than assumed:**

| Capability | Outbound call the owner pays for? | Self-hosted |
|---|---|---|
| Smart risk score, financial quantification, executive dashboard | no — local computation | included |
| Infra scanner | no — the agent registers with the operator's own instance (`/scanner/agents/register`) | included |
| Threat intel (CTI) | no — NVD and CISA KEV, free public feeds (`pkg/cti/client.go`) | included |
| Compliance frameworks, automation, governance, REST API, SSO, multi-tenant | no | included |
| **AI advisor** | **yes — `ANTHROPIC_API_KEY` (`pkg/ai/claude_advisor.go`)** | operator's own key, or the existing no-LLM template fallback |
| Support, SLA | a service the owner renders, not software | community support, no SLA |
| Users / risks / assets / integrations | it is the operator's own hardware | uncapped |

**Reading applied to the AI row** — the owner's objection is to paying for other
people's inference, not to the feature existing. A self-hoster who supplies their
own `ANTHROPIC_API_KEY` costs the owner nothing, and `pkg/ai` already degrades to
`template_advisor.go` when no key is present ("Réponse générée sans LLM"). So the
feature is granted and simply does nothing without a key, rather than being
blocked. **If the intent was that self-hosted has no AI at all even with the
operator's own key, say so and the row flips.**

**Consequence** — self-hosted can no longer resolve to `PlanFree`, which caps it
at 2 users and 50 risks. It needs its own entitlement set. Implementation is
issue #612; #415 is unaffected, since that issue is about the hosted plan matrix
and this decision is about self-hosting.


<!-- Append: date · decision · rationale · issues unblocked -->

### D-036 — bulk mutations are all-or-nothing · 2026-09-07
**Decided** — **Option A**, all-or-nothing. A bulk action either applies to every
named risk or to none of them. Raised by `po-openrisk` while refining **#235**;
the entry was written on `chore/decisions-round-2026-09-07` (commit `773fd80`)
but PR #579 merged that branch at an earlier commit, so D-036 never reached
`master` and this is its first appearance in the register.

**The question** — `POST /api/v1/risks/bulk` applied what it could, per item, in
a loop with no transaction, and reported a tally. The file's own doc comments
claimed *"MANDATORY: All operations must be atomic within a transaction"* and
*"all succeed or all fail"*. The comments described option A; the code
implemented option B. Both could not stay.

**Rationale** — For an institution supervised by COBAC or the BCEAO, "31 of your
40 risks were reassigned and we cannot tell you which" is a supervisory finding;
a clean rollback is not. Option B (governed partial success, with a reversal
entry per applied item) was materially more work and contradicted both the
acceptance criterion and ABSOLUTE RULE 7.

**The cost the register weighed against A turned out to be zero.** D-036 priced
option A as a breaking change because "any client reading `Failed` must change".
Measured on the tree: no client reads it. `riskService.bulkAction` returned
`Promise<void>` and discarded the body, and its only consumer invalidated a query
cache `onSettled`. The response shape could be corrected with no behavioural
frontend work at all.

**Found while implementing, and worth recording** — the endpoint was **not
reachable**. `POST /api/v1/risks/bulk` was mounted only inside
`RegisterRoutes` on `internal/api/http/handlers`, a package nothing imports and
whose `RegisterRoutes` is never called — already documented at
`gorm_risk_repository.go:638`. The frontend's `bulkAction` was called by no
component, and its request shape (`action` + a nested `payload`) did not match
the API's (`type` + flat parameters) either. So the harm #581 described could not
actually occur; the defects were real, the user impact was not. The endpoint is
now wired behind `risks:update`, which is what makes #581's criteria 4 and 8
testable rather than hypothetical.

**Issues unblocked** — **#581** (child B of #235) moves from `status:blocked`.
Child C (bulk for the other six registers) stays blocked behind #581 by design,
so the corrected pattern is the one that gets copied.

### D-034 — billing: the trial stays self-service, checkout goes admin-only · 2026-09-07
**Decided** — Option B, **against the implementation on the branch** (which was A, both
admin-only). `POST /billing/checkout` keeps `middleware.RequireRole("admin", "root")`;
`POST /billing/trial` returns to any authenticated member.

**Rationale (owner)** — Checkout opens a hosted payment session in the organisation's name
and belongs with `change-plan` and `cancel`. Burning a trial window is recoverable, and the
trial sits on the activation path, which is the one place friction costs deals. The
asymmetry the #529 audit flagged was real for checkout and not for trial.

**Consequence** — one line changed on PR #577 before merge. `POST /billing/trial` therefore
stays in `routesWithoutPermissionGuard` in
`backend/internal/handler/authz_route_coverage_test.go` (78 entries, not 77), with the
reason at its mount site: **the guard is deliberately absent, not missing.** `GET /billing`
and `GET /entitlements` were never in question. The audit's verdict on the other 16 findings
is unaffected.
**Unblocked** — PR #577 may merge.

### D-033 — the positioning line and the internal framing · 2026-09-07
**Decided** — *The Operating System for Organizational Cyber Risk*, chosen **over the
recommendation**, which was to defer until #492 settles the name. Internal framing: **both**
— "anti-spreadsheet" facing customers, "anti-manual-control-plane" in specs and
architecture.

**Rationale (owner)** — Decided now rather than sequenced behind #492 and the killer
workflow. Recorded plainly because the recommendation cut the other way and a future reader
should not have to reconstruct that the sequencing argument was made and overruled.

**Consequence, and the two things this does NOT unblock —**
1. **The name is still open.** #492 has not settled OpenRisk versus Karath. The line is
   decided; the word in front of the dash is not. If #492 lands on Karath, the line survives
   and the name in it changes.
2. **ABSOLUTE RULE 12 still gates publication.** "Operating system for organizational cyber
   risk" is a claim about behaviour, and #571's own criteria 3-4 require `product-verifier`
   to clear it against the codebase before it reaches any public surface. That check is not
   waived by this decision — it is what the decision now has to pass. #571 moves from
   `status:blocked` to `status:needs-refinement`: its criterion 1 is satisfied, and the
   remaining criteria describe real work.

**Why "both" on the framing** — the two phrases do different jobs. A customer says
"spreadsheets"; a spec has to name the chain — collect, copy, classify, correlate, score,
ticket, evidence, report — that the automation roadmap actually attacks. Using the precise
phrase outward would be jargon, and the plain one inward would understate the target.
**Unblocked** — #571 (to refinement, not to implementation).

### D-032 — a `tier:` label prefix is authorised, with exactly six values · 2026-09-07
**Decided** — Authorise `tier:`. Matches the recommendation.

**Consequence** — **This amends CLAUDE.md's "fixed, never invent one" label table**, which is
why it needed the owner. The six values are fixed and there is no seventh:
`tier:0-trust` · `tier:1-product-engine` · `tier:2-killer-workflow` · `tier:3-ecosystem` ·
`tier:4-ux` · `tier:5-deferred`. A tier is orthogonal to `priority:`: priority says how
urgent, tier says how strategic, and conflating the two is the confusion the founder's note
of 2026-09-04 exists to end. Holding tiers in milestone names only would mean an issue's tier
changed when it was *scheduled*, which inverts the concept.

**Note on the premise** — the register said "#570 proceeds either way". **#570 is closed**;
its PR merged. Backfilling `tier:` onto the existing backlog is therefore new work, not part
of #570.
**Unblocked** — tiers become filterable.

### D-031 — the nine Tier 5 deferrals are confirmed · 2026-09-07
**Decided** — Confirm all nine. Matches the recommendation.
**Issues** — #509, #510, #511, #512, #513 (charts) · #397, #222 (Digital Twin), #205 (Attack
Graph), #403 (blast radius).

**Consequence** — nothing is closed. Every spec survives intact in `Backlog — deferred
(Tier 5)` and returns the moment a Tier 1 or Tier 2 issue names it as a requirement, which is
a stronger position than being built speculatively. Each move reverses in one command.

**One finding that strengthens the deferral** — #511 (Candlestick / Profit-Loss) turns out to
be unbuildable as specified, independently of having no consumer.
`frontend/src/shared/ds/charts/CartesianChart.tsx:160` builds its y scale as
`domain: [0, max === 0 ? 1 : max]` with no escape hatch, deliberately ("truncating a bar axis
is a lie with a chart around it"). A Profit/Loss series would therefore render every loss
clamped to the zero baseline — **silently wrong, not merely unsupported**. Before that issue
can be ready, someone must decide when a chart in this layer may use a domain that excludes
zero. Recorded on #511.
**Unblocked** — nothing was blocked; the register entry closes.

### D-030 — the OpenRisk Canonical Model and OSCAL are both adopted, model first · 2026-09-07
**Decided** — Option A. Accept the canonical model **and** commit to OSCAL as the interchange
format, in that order, with an ADR on #541 **before any code**. Matches the recommendation.

**Rationale (owner)** — Without a canonical model we accumulate connectors until they are
unmaintainable, and every automation ambition in the roadmap sits on current table shapes.
OSCAL is the smaller commitment and a large credibility return with regulated and
public-sector buyers, and it is coherent only *after* the model, because it then maps onto
something stable.

**Consequence — this is the largest architectural commitment in the project's history, and
half of it is irreversible.** The ADR and the internal Go types are reversible. **Publishing
`openrisk-schema.json` with a semver compatibility promise is not**: once external parties
build against it, breaking it costs them, not us. The sequence therefore matters and is not
an optimisation —
1. **#541** — the ADR: 17 entities, the mandatory envelope (`source`, `source_id`,
   `source_version`, `observed_at`, `confidence`, `provenance`, `relationships`), the fixed
   relationship vocabulary, and an explicit out-of-scope list. **No code until it is accepted.**
2. **#542** — publish the schema and its compatibility policy. This is the irreversible step.
3. **#543** — the Data Contract, so a source is a declarative mapping rather than a connector.
4. **#566** — OSCAL import/export with a proven round-trip, after 1-3.

Per CLAUDE.md the ADR is required anyway for a change of this reach; what this decision adds
is that it is required *first*, and that #542 must not land before #541 is accepted.
**Unblocked** — #535 (epic) · #541 · #542 · #543 · #566, and behind them #536 (killer
workflow A). All five remain `status:needs-refinement`: the architectural question is
answered, the specs still need their criteria.

### D-029 — the wave milestones are retired, and the `*-v1` family folds in with them · 2026-09-07
**Decided** — Option C. One milestone family: the release trains. Both the eight `Wave`
milestones and `trust-v1` / `gtm-v1` / `ds-v1` are retired into them, staged smallest first.

**Rationale (owner)** — Matches the recommendation. Option A (retire the waves only) leaves a
third family standing and re-raises this same question within a month.

**Three corrections to the register entry, all verified 2026-09-07 —**
1. **The waves hold 89 open issues, not 44.** The original count omitted `Wave 8 — Launch
   polish`, which alone holds 47. Verified: Wave 8 (47) · Wave 1 (11) · Wave 4 (9) ·
   Wave 7 (7) · Wave 5 (6) · Wave 2 (5) · Wave 3 (4) · Wave 6 (0).
2. **There were three families, not two.** `trust-v1` (21) · `gtm-v1` (8) · `ds-v1` (2) hold
   31 more, against 103 in the release trains.
3. **#570 is closed.** It is not the vehicle for this work.

**Consequence** — ~120 issues change milestone. That is a planning pass, not a mechanical
one: each issue needs a release train chosen for it, which is `/plan-milestone` work.
**Nothing is deleted** — a retired milestone is *closed*, so its history survives and nothing
new can be filed into it. Staging, smallest first, so the sort is interruptible:
Wave 6 (0) → Wave 3 (4) → Wave 2 (5) → Wave 5 (6) → Wave 7 (7) → Wave 4 (9) → Wave 1 (11) →
`ds-v1` (2) → `gtm-v1` (8) → `trust-v1` (21) → Wave 8 (47).

`trust-v1` is deliberately late: it is the security-hardening milestone that #529 and its
siblings are landing into right now, and moving live work mid-flight is how issues get lost.
**Unblocked** — `/plan-milestone` has one family to read. Redistribution is tracked as its own
issue.

### D-035 — `Idempotency-Key`: a PostgreSQL record, optional on every mutation endpoint · 2026-09-07
**Decided** — Option A, with an ADR. Matches the recommendation.

**Renumbered.** This was raised on 2026-09-03 as a second **D-028**, colliding with the
anime.js decision of the same day. The anime.js number keeps it: it is cited in commit
history (`ci: gate anime.js on staying lazy and within its ceiling (#445, D-028)`) and in
`scripts/check-anime-budget.mjs`, so renumbering it would orphan those references. The
idempotency question becomes **D-035**.

**Rationale (owner)** — Redis is attractive until you write the sentence we would have to
publish: *"retrying is safe unless the cache evicted your key"*, which is not a guarantee an
integrator can build on. A durable record that commits in the same transaction as the write it
protects is the only version that is true. Optional rather than required, because requiring the
header is a breaking change for every existing client for a benefit only retrying clients
need — honour it when present, and document it.

**Consequence** — #517 gains a table and a migration, and an ADR, because this touches every
mutation endpoint and the reasoning should outlive the issue. The three remaining design
questions — key scope (key alone, or key + tenant + body hash), concurrency semantics, and
retention — are `tech-lead`'s to settle now that storage and reach are fixed. #517 stays
`status:needs-refinement` until they are.

**Scope reminder** — #335 already removed the duplicates users actually report. What this
covers is only the retry after a response that never arrived.
**Unblocked** — #517 may be refined. The forcing function is Wave 8 planning, and Wave 8 is
the largest milestone at 47 open issues.

### D-028 — anime.js is admitted as a second animation runtime, for SVG entry draw only · 2026-09-03
**Decided** — Adopt anime.js as #445 specifies. It enters as a real dependency
(`animejs@^4.5.0`), confined to one hook — `frontend/src/shared/ds/useAnimeScope.ts` —
and used for one job: drawing chart geometry once on first view.

**Rationale (owner)** — Chosen **over the recommendation**, which was to decline it and
use `framer-motion`, already a dependency in 57 files, whose SVG `pathLength` animation
covers the same case. The standing argument against a second runtime is the repository's
own lint rule on the banned `motion` package — *"Two animation runtimes in one bundle is
the size budget spent twice."* The owner accepts that cost for anime.js's SVG and scope
primitives. Recorded plainly because the reasoning cuts the other way and a future reader
should not have to reconstruct that it was considered.

**What it costs, measured 2026-09-03 on this branch —**
```
dist/assets/anime-*.js    37.31 KB raw    14.95 KB gzip   ← its own lazy chunk
preloaded initial bundle  170.6 KB ≤ 180 KB               ← unchanged by this work
```
anime.js gets its **own** `manualChunks` entry rather than riding in `charts`. That is
what makes the ceiling assertable at all: mixed in with visx there would be no number to
measure. `check-bundle-budget.mjs` counts only preloaded JS and therefore cannot see it,
so `scripts/check-anime-budget.mjs` is a **new, separate gate**.

**Three corrections to #445, all measured —**
1. **The topology use case does not exist.** #445 justifies anime.js partly by *"topology
   graph edge sequencing"* and scopes itself *"SVG uniquement"*.
   `features/attackSurface/TopologyView.tsx` draws its edges with the **Canvas 2D** API
   (`ctx.beginPath/moveTo/lineTo/stroke`, 13 canvas references); its one `<svg>` is a 26×6
   legend swatch. anime.js cannot animate a canvas. **Struck** — one use case, not two.
2. **The 12 KB ceiling is not reachable as specified.** #445 budgets
   "Timer 5.60 + Animation 5.20 + SVG 0.35 + Stagger 0.48 = 11.63 KB" but omits the
   **Scope** module, which its own first task mandates (`createScope` + `scope.revert()`,
   without which StrictMode's double mount leaks). Scope is ~3 KB. The measured floor for
   the module set the issue REQUIRES is **14.95 KB**, so the gate is set at **15.5 KB**.
   This is a new gate at its measured floor, not the relaxation of an existing one, and
   like every budget here it may only ever be lowered.
3. **`createDrawable` is deliberately unused.** It draws a path by driving
   `stroke-dasharray`/`stroke-dashoffset`, and the chart layer already spends
   `strokeDasharray` on the per-series DASHES pattern that satisfies *"colour is never the
   only encoding"*. Using it would animate that encoding away and land every line solid.
   Entry draw is done by clipping instead, which leaves the dash pattern intact.

**What binds —**
- **`useAnimeScope` is the only entry point.** Named imports only; no namespace import.
- **The `Scroll` module stays banned** (#445, 4.30 KB): *"the console never animates on
  scroll."* First-view detection uses a plain `IntersectionObserver`.
- **Never re-exported from `shared/ds/index.ts`.** That barrel is on the preloaded path;
  a re-export is exactly how anime.js would stop being lazy. `check-anime-budget.mjs`
  fails the build if it reaches the preloaded graph.
- **Reduced motion short-circuits the hook entirely** — the scope is never created — and
  callers must render their FINAL state when `willAnimate` is false. *"Reduced motion is
  not 'less motion'"*: a draw that never plays must not leave an empty frame.

**Reversible** — yes, and cheaply. One hook, one chunk, one dependency; the chart falls
back to its finished state by construction, so removing anime.js means deleting the hook
and the clip animation, not redesigning anything.

**Unblocked** — #445. #444's unticked "entry draw" task, which closed unbuilt, lands here.

### D-027 — Prettier is adopted and the tree is swept now, not at a later boundary · 2026-09-02
**Decided** — Option A. Prettier is adopted, the sweep is taken immediately in its
own PR (#505), and `format:check` becomes a blocking CI gate with no `||` fallback.
**Rationale (owner)** — Accepted the revised recommendation. The original advice was
to defer to the ds-v1 boundary because a repo-wide mechanical diff would collide
with the open ds-v1 PRs; on re-measurement that reason had evaporated — #497, #498
and #499 had all merged and the only open PR in the repo was #500 itself. The tree
was quiet at the moment of asking, and #475, #457 and #438 are `status:ready` and
would have ended that as soon as anyone started them. Deferring would have bought
nothing and cost the window.
**Consequence** — `prettier@3` is a devDependency; `.prettierrc` encodes the
measured house style (single quotes, semicolons, 2-space, printWidth 100) rather
than Prettier's defaults; 414 files are reformatted in one mechanical commit kept
separate from the tooling commit so the diff can be reviewed by ignoring it.
`eslint-config-prettier` is deliberately absent — the ESLint config carries no
stylistic rules, and the lint ratchet holding at exactly 321 across a 414-file
reformat is the evidence. Sweeping also surfaced the one file in the tree PostCSS
cannot parse, `NotificationBadge.css`, which had two lines of JavaScript at the top.
**Depends on** — #500 (#341), which rewrote the frontend lint job this gate lives
in. #500 merged on 2026-09-03; #506 was rebuilt on the resulting master.
**Unblocked** — #341 criterion "eliminate ESLint errors" keeps its ratchet; the
frontend lint job gains its third real gate.

---

### D-025 — the ExecutiveDashboard doughnut is converted to bars plus a KPI figure · 2026-09-02
**Decided** — Option A. `features/analytics/ExecutiveDashboard.tsx`'s risk-distribution doughnut
becomes severity **bars**, with the total shown as a KPI figure rather than sitting inside a ring.
The hand-rolled `Ring` component in the same file (per-framework compliance donuts) is converted
with it, so the file is not left half-compliant.

**Rationale (owner)** — Matches the recommendation. The chart is verbatim what #444's anti-cliché
table bans `RingChart` for — *"never a doughnut with a number in the middle that a KPI tile would say
better"* — and it carries up to **four** slices, past the three-slice pie limit as well. #444 exists
in part to make that doctrine executable; shipping the new chart layer while leaving in place the one
chart the doctrine names by description would make the rule decorative. #446 landed the deny-list at
`error` on 2026-09-01 and is not reopened.

**The facts —** the doughnut is `innerRadius={58} outerRadius={82}` with an absolutely-positioned
centre showing `fmtInt(total)`; its slices are critical/high/medium/low. `Ring` is a separate
hand-rolled SVG ring, not a Recharts component, so no charting migration would have touched it.

**Consequence** — this is a **visible redesign of an executive-facing view**, deliberately. It also
unblocks the last step of D-024 option A: with `ExecutiveDashboard` migrated, `recharts` can leave
`package.json` and PR #498 can leave draft.

**Reversible** — yes, cheaply. Presentation only; no data, schema, licence or dependency decision
rides on it, and the previous chart is one revert away.

**Unblocked** — #444, step 2 of the checkpoint on PR #498.

---

### D-026 — `ComplianceReportDashboard` is deleted; `AnalyticsDashboard` is kept · 2026-09-02
**Decided** — Option C. `pages/ComplianceReportDashboard.tsx` is **deleted**.
`pages/AnalyticsDashboard.tsx` is **kept**, already migrated off Recharts.

**Rationale (owner)** — Matches the recommendation. Both files import Recharts, nothing imports
either of them, and neither appears in the build output at all — they are dead code, and Recharts
cannot be removed from `package.json` while their imports stand. `AnalyticsDashboard`'s migration was
already done, so keeping it costs nothing further; migrating `ComplianceReportDashboard`'s thirteen
Recharts symbols would be work on a file no user can reach.

**Reversible** — yes. The deletion is in git history and restorable.

**Unblocked** — #444, step 3 of the checkpoint on PR #498.

---

### D-024 — bklit ui: declined on re-measurement; the chart layer is built in-house on visx · 2026-09-02, amended 2026-09-03
> **AMENDMENT — 2026-09-03, and this is the decision of record. Everything below the
> amendment box is the ORIGINAL 2026-09-02 decision, kept for the reasoning it carries
> and SUPERSEDED on the vendoring question.**
>
> **Decided (owner, 2026-09-03)** — amend to Option A. No bklit source is vendored.
> `frontend/src/shared/ds/charts/` is original work: `CartesianChart`, `PieChart` and
> `RadarChart`, all `Copyright (c) 2026 OpenDefender Contributors`, `Apache-2.0`, built
> on `@visx/*` as a normal npm dependency in the lazy `charts` chunk. The
> THIRD-PARTY COMPONENTS table in `frontend/design-system/NOTICE` therefore has no rows
> for this work, and consequence 5's "record each vendored component with its upstream
> SHA" is void rather than outstanding.
>
> **Why the reversal** — the implementation reached Option A and the record was not
> updated to match, which is the discrepancy this amendment exists to close. Measured on
> `master` at `7c50d3c`, the outcome is better than what Option B was chosen for:
>
> | | Option B baseline (recharts) | shipped (visx, in-house) |
> |---|---|---|
> | lazy `charts` chunk, gzipped | 87.0 KB | **16.2 KB** |
> | preloaded initial bundle | 172.1 KB | **170.6 KB** |
>
> The chart payload fell 81% and the preloaded bundle ended up 1.5 KB *below* master.
> Option B's own "facts" section already recorded the maintenance case against it:
> `@bklitui/ui` is `version: 0.0.0`, `"private": true`, never published — *"no version to
> pin, no changelog and no upgrade path — only a SHA and a manual re-diff."* Building
> in-house also disposes of consequences 2, 3 and 4 by construction: there is no vendored
> source importing `motion/react`, no transitive `@base-ui/react@1.0.0-alpha.8`, and no
> `GaugeChart` to drop. Verified on `master`: 0 files reference any of them.
>
> **What still binds** — consequence 1 (charts stay lazy, the budget may only ever be
> lowered) and consequence 5's *destination* half (`frontend/src/shared/ds/`, the
> Apache-2.0 half, per D-020). Consequence 6 (the risk matrix is built, not vendored)
> was always the plan and shipped as `RiskMatrix.tsx`.
>
> **What this does NOT license** — vendoring stays governed by D-020. If bklit source is
> ever taken, its notice is sourced and recorded first. This amendment declines the
> vendoring; it does not pre-approve a later one.
>
> **Scope consequence** — #444 closes at **Recharts parity**, which is what was built.
> The rest of its "Composants à adopter" table is split into #509 (Sankey), #510
> (Choropleth), #511 (Candlestick + Profit/Loss), #512 (Scatter) and #513 (Brush,
> Reference Area, Legend), each `status:needs-refinement` pending a named consuming
> screen. They are deliberately not built speculatively.
>
> **Reversible** — yes. Nothing is relicensed and no upstream is now depended on, so
> reversing means vendoring later under D-020, not undoing anything.

**Superseded — the original decision, 2026-09-02:** Option B. A **hard subset** of
`bklit/bklit-ui` charts is vendored at the pinned SHA
`c57f66bfa7c3198edb677b567ce08cbf364ae159` (2026-07-28, tip of `main`). `@visx/*` is
accepted as a real dependency set, in the **lazy** `charts` chunk. **The bundle gate is
NOT raised** — see the correction below. *(The `@visx/*` and lazy-chunk halves of this
survived the amendment; only the vendoring did not.)*

**Rationale (owner)** — Chosen over the recommendation, which was A (decline and
build in-house). The owner accepts the pre-1.0 upstream in exchange for a chart
layer that exists now rather than one built primitive by primitive.

**Correction, 2026-09-02, after the decision was taken —** the weight argument put
to the owner was **wrong**, and it was the main cost cited against Option B. Two
errors, both measured and corrected here:
1. **The budget is 180 KB, not 248 KB.** #462 closed and superseded D-018's 248 KB.
2. **Charts are not counted by the gate at all.** `frontend/scripts/check-bundle-budget.mjs`
   sums only the JS the entry HTML *preloads*, and its header says so explicitly:
   "Route-split chunks and on-demand chunks (**charts**, zxcvbn dictionaries, the
   command palette, forms…) are NOT counted." Recharts already lives in a lazy
   `charts` chunk (87.0 KB gzipped) that the budget ignores.

Measured on `master` at `f310440` after `vite build`:
```
172.1 KB  TOTAL (preloaded)      Budget: 180 KB      ✓ 7.9 KB of headroom
 87.0 KB  assets/charts-*.js     ← lazy, NOT counted
```
So the ~8.1 KB of `@visx` lands in a chunk the gate does not measure, and costs
**nothing** against the 180 KB ceiling. The decision stands and is cheaper than it
was presented; the obligation to raise the gate is withdrawn, not deferred.

**The facts this was decided on, measured 2026-09-02 —**
- **Licence: clean.** A real MIT licence *text* with a copyright line exists at the
  repository root `LICENSE` ("MIT License / Copyright (c) 2026 uixmat"), so unlike
  the coss ui case of D-020 there is something to retain and a `NOTICE` entry can be
  written honestly. Two caveats: `packages/ui/package.json` is `"private": true`
  carrying a `"license": "MIT"` field — the exact coss smell, here backed by real
  root text — and the MIT grant is **not repo-wide**. `LICENSE-STUDIO.md` places
  `packages/studio` under a proprietary all-rights-reserved licence, and
  `packages/studio/src/components/charts/heatmap-studio-preview.tsx` is **not MIT**.
  **Vendoring is pinned to `packages/ui` only.**
- **Upstream: no release.** `@bklitui/ui` is `version: 0.0.0`, `"private": true`. It
  has never been published. There is no version to pin, no changelog and no upgrade
  path — only a SHA and a manual re-diff.
- **Weight.** #444's body describes bklit ui as "a bespoke renderer over `d3-scale` /
  `d3-shape` / `d3-geo`. That is wrong: `packages/ui` depends on **14 `@visx/*`
  packages** (most pinned at `4.0.1-alpha.0`), plus `d3-array`, `d3-geo`, `d3-scale`,
  `d3-shape`, `topojson-client`, `react-use-measure`, `tailwind-merge`,
  `motion ^12.27.0`, `@number-flow/react ^0.5.4` and **`@base-ui/react ^1.0.0-alpha.8`**.
  Gzipped ESM for the cheapest item on the adopt list, the Heatmap:
  `@visx/heatmap` 0.9 KB · `@visx/responsive` 3.0 KB · `@visx/scale` 4.2 KB =
  **~8.1 KB**, before any `d3-*`, before `motion`, before the vendored source. Per
  the correction above this lands in the **lazy** `charts` chunk, which the budget
  gate does not count, so it is a download cost on the routes that show a chart and
  **not** a charge against the 180 KB initial-bundle ceiling.
- **What it displaces: Recharts `^3.5.0`.** This is the D-019 test-3 question that was
  recorded as unanswered when the decision was put. Recharts is already a dependency,
  imported by six files — `features/financial/FinancialDashboard.tsx`,
  `features/risks/components/SmartRiskRadar.tsx`, `features/analytics/ExecutiveDashboard.tsx`,
  `pages/ComplianceReportDashboard.tsx`, `pages/Analytics.tsx`, `pages/AnalyticsDashboard.tsx` —
  and `frontend/src/shared/ds/chart.ts` is written as a token contract to be spread
  onto Recharts primitives. A vendored visx layer either replaces Recharts across
  those six files or ships **beside** it, and shipping both is the outcome to avoid.

**Consequence — what Option B obliges, none of it optional —**
1. **The bundle gate is NOT raised, and the charts stay lazy.** Superseded by the
   correction above. `check-bundle-budget.mjs` states "THIS BUDGET MAY ONLY EVER BE
   LOWERED. Raising it to accommodate a new dependency is the decision that makes it
   meaningless; the dependency goes in a lazy chunk instead, or it does not go in."
   The obligation is therefore the opposite of what was first written: keep every
   vendored chart out of the preloaded graph, and confirm with
   `node scripts/check-bundle-budget.mjs` that the preloaded total has not moved.
2. **`motion` and `@number-flow/react` stay banned.** They are `no-restricted-imports`
   at `error` (`frontend/eslint.config.js`) and D-024 does not lift that. Vendored
   source that imports `motion/react` — `heatmap-chart.tsx` does — must be rewritten
   onto `framer-motion`, already a dependency. Vendor the source; do not install
   these two packages.
3. **`@base-ui/react` arrives transitively at `1.0.0-alpha.8`** — the package D-019
   declined on its own merits. Either it is stripped from the vendored subset or
   D-019 is explicitly amended. It may not enter by omission.
4. **`GaugeChart` is still banned.** It sits in #444's "adopt" table *and* in the
   `no-restricted-imports` deny-list at `frontend/eslint.config.js:271` that #446
   landed. B does not resolve this contradiction: either `GaugeChart` is dropped from
   the subset, or the deny-list entry is removed by a decision that overrides the
   design guide's angle-encoding rule. Until then it is out.
5. **The destination path in #444 is outside the licence boundary.** #444 says vendor
   into `frontend/src/components/ui/charts/`. `frontend/design-system/NOTICE` scopes
   Apache-2.0 to exactly `frontend/design-system/` and `frontend/src/shared/ds/` and
   states everything else is AGPL. Per D-020 the destination must be one of those two,
   so charts land in **`frontend/src/shared/ds/`**, with each vendored component
   recorded in `frontend/design-system/NOTICE` with its upstream SHA.
6. **The Heatmap does not do what #444 wants.** It is asked for as a "5×5 risk matrix,
   inherent vs residual" — a categorical grid. Upstream's `heatmap-chart.tsx` imports
   `scaleTime` and the directory carries `heatmap-week-start`, `heatmap-week-range`
   and `generate-heatmap-skeleton-data`: it is a calendar/contributions heatmap. The
   risk matrix is built, not vendored.

**Reversible** — yes, up to first publication. Nothing is relicensed by this decision;
the vendored files are MIT-in-Apache-2.0 recorded in `NOTICE`, and the subset can be
dropped later. The raised bundle ceiling is the part that is hard to walk back.

**Unblocked** — #444 moves off `status:blocked`. It goes to `status:needs-refinement`,
not `status:ready`: consequences 1, 3, 4 and 5 above each contradict a task currently
written in its body, so its acceptance criteria must be corrected before it is
workable. #439's charts line follows #444.

---

### D-021 — `EmptyState.tsx` is relicensed to Apache-2.0 and moves into `shared/ds/` · 2026-09-02
**Decided** — Option A. `src/shared/EmptyState.tsx` becomes `Apache-2.0` and moves
into `frontend/src/shared/ds/`, exported from its `index.ts` as the design
system's `Empty`. Its 22 importers keep working through the barrel; per
Résolution 1 point 4 of #443 no call site is rewritten in that issue.

**Rationale** — `shared/ds/` is Apache-2.0 (D-014, D-016) and may not depend on
or re-export AGPL code; the dependency runs one way only, and `DangerConfirm`
(AGPL) importing `Button`/`Modal` (Apache) is the correct direction. That left
three options and only A leaves the product with **one** empty state AND a
complete primitive layer. Option B was declined because a generic `Empty` beside
`EmptyState` is a second empty state in practice, which #443 explicitly forbids
and which the codebase has already had to consolidate away once. Option C was
declined because an incomplete primitive layer is the thing #443 exists to fix.

**Irreversible.** Apache-2.0 publication cannot be withdrawn, exactly as in D-014
and D-016. This extends the boundary those two drew rather than opening a new
question: the artefact people copy is the components.

**Issues unblocked** — #443 (the `Empty` item of PR 2, carried unresolved through
the PR 3, 4 and 5 checkpoints). #443 is the last open blocker inside ds-v1's
primitive work.

---

### D-022 — the frontend lint gate is ratcheted at 321, not swept and not downgraded · 2026-09-02
**Decided** — Option A. The `Frontend Lint & Format` job freezes the current count
of **321 `@typescript-eslint/no-explicit-any` errors** as a ceiling and fails only
on an increase; `@vitest/coverage-v8` is added as a devDependency; and the
`type-check`, `format` and `format:check` scripts the CI job already invokes are
added to `frontend/package.json`.

**Rationale** — `master` CI has been red since at least `c1d0f8f`. `eslint .`
reports 337 problems / 321 errors, `vitest --coverage` aborts with
`MISSING DEPENDENCY Cannot find dependency '@vitest/coverage-v8'`, and CI calls
three npm scripts that do not exist. The practical effect is that **no frontend
PR is actually checked** — #472 and #473 both inherit a red gate they did not
cause, and a genuine regression would be indistinguishable from the standing
noise. Option B (sweep all 321 now) is the correct end state but is a repo-wide
mechanical diff across `src/utils/` and `src/features/` that would collide with
the open ds-v1 PRs. Option C (downgrade to `warning`) was declined: ABSOLUTE
RULE 5 is "zero `any`", and a rule nothing enforces is not a rule.

The ratchet is the compromise that restores a working gate this week while
keeping Rule 5 enforceable — new code cannot add an `any`, and the 321 are paid
down opportunistically under #341.

**Reversible.** The ceiling is one number in a config; B remains available at any
time and is the intended destination.

**Issues unblocked** — #341 (`[OR-P0-07] … establish clean-tree frontend CI
gates`), which now has a decided approach. Indirectly #472 and #473, whose red
checks are inherited rather than caused.

---

### D-023 — `Command` and `OtpField` get consumer-migration issues; OTP lands in ds-v1 · 2026-09-02
**Decided** — Option A. Two follow-up issues are opened. The **OTP call-site
migration** (`AuthScreen` ×2, `MFAEnrollmentDialog`) goes into **ds-v1**; the
**`CommandPalette` rewire** is opened and backlogged.

**Rationale** — #443's Résolution 1 point 4 forbids rewriting call sites, so both
primitives shipped ahead of their consumers. These are not equivalent: the three
hand-rolled OTP inputs carry a live user-facing defect — a code pasted as
"123 456" is rejected without reaching the server, and `MFAEnrollmentDialog`
accepts `maxLength={8}` for a six-digit code — which is **fixed in the primitive
but not yet for users**. That earns a milestone. `Command` having no call site is
a tidiness problem, not a defect, and waits.

**Reversible.** Both are ordinary scheduling calls.

**Issues unblocked** — closes the "Next" items left by the #443 PR 5 checkpoint.

---

### D-019 — Base UI is declined; only `@tanstack/react-table` is approved · 2026-09-01
**Decided** — Option B. `@tanstack/react-table@9.2.4` is approved as a pinned
dependency. **`@base-ui-components/react` is declined.** The ~17 primitives
`shared/ds/` still lacks are built in-house, against the WAI-ARIA authoring
practices — not by copying coss ui source.
**Rationale (owner)** — Matches the recommendation. `react-table` is headless,
stable, MIT and 6.3 KB gzipped, and it solves sort/filter/group coordination that
is expensive to build well. Base UI is roughly twenty times the weight for the
families #443 lists, has never shipped a stable release, and would replace the
internals of the eight primitives whose 34-test keyboard and focus contract is
the most valuable thing in `shared/ds/`.
**The facts this was decided on, measured 2026-09-01 from the published tarballs —**
- `@tanstack/react-table` — `latest` = `9.2.4` (stable), MIT, **6.3 KB** ESM gzipped.
- `@base-ui-components/react` — `latest` = **`1.0.0-rc.0`**, MIT. Version history
  runs `1.0.0-beta.4 … beta.7 → 1.0.0-rc.0`: **there has never been a stable
  release.** Per-component ESM gzip for exactly the families #443 names:
  button 0.8 · input 0.7 · field 7.4 · fieldset 1.2 · select 17.5 · checkbox 4.2 ·
  checkbox-group 2.5 · radio-group 2.3 · switch 2.9 · dialog 7.2 ·
  alert-dialog 1.3 · menu 18.0 · popover 11.9 · tooltip 10.1 · toast 12.9
  = **100.9 KB**, plus ~20.5 KB of shared internals.
- The console's initial budget is **248 KB with 245.8 KB used — 2.2 KB of
  headroom** (D-018), and it is already 66 KB above the guide's 180 KB target.
**Consequence** — **#443 is superseded as written.** Its title, its build-order
mapping and its ~50-component vendoring plan all assume Base UI, and none of that
survives this decision. It is re-scoped to "extend `frontend/src/shared/ds/`
in-house, and adopt `@tanstack/react-table` for the Table primitive", and moves to
`status:needs-refinement` — not `status:ready`, because the tasks no longer match
the decision. #439's DoD needs the same correction. #444 (bklit ui) is a sibling
vendoring issue and is **not** decided here, but the same three tests apply to it:
stability, weight against the budget, and what it would displace.
`@tanstack/react-table` is **not** added to `package.json` by this decision — it is
added, pinned, by the PR that first uses it, so no dependency lands without a consumer.
**Unblocked** — #443 blocker 3 · #439's dependency question.

### D-020 — a prose MIT grant is not enough to vendor; the notice must exist first · 2026-09-01
**Decided** — Option A. No third-party file is vendored into
`frontend/src/shared/ds/` until the MIT copyright line and permission notice are
sourced and recorded, per component, in `frontend/design-system/NOTICE`.
**Rationale (owner)** — Matches the recommendation. MIT requires the notice to be
retained in redistributions; at the candidate SHA there is nothing to retain, and
Apache-2.0 publication of a defective third-party notice in a public repository
cannot be withdrawn.
**The facts, verified 2026-09-01 at `cosscom/coss` SHA
`758e6535ae0143dce8c85f12e33eebf60b6b2ecb` (default branch `main`, 2026-08-31) —**
- Supporting the MIT claim: root `README.md` states *"**MIT**: The `apps/origin/`
  and `apps/ui/` directories are licensed under their original MIT license"*;
  `LICENSING.md` lists both directories under an `## MIT` heading;
  `apps/ui/package.json` carries `"license": "MIT"`.
- Against it: the repository root `LICENSE` is **AGPL-3.0** and GitHub reports the
  repo as AGPL-3.0. **No MIT licence text exists anywhere at that SHA** —
  `apps/ui/` contains no `LICENSE` file, and `LICENSING.md` asserts the grant
  without reproducing the notice, its sentence breaking off at *"licensed under
  their original"*. `apps/ui/package.json` is `"private": true`, so its `license`
  field describes a package that is never published.
**Consequence** — Standing policy, not a one-off: it binds #444 and any future
vendoring, not just #443. Under D-019 = B nothing is vendored from coss ui today,
so this is a constraint held in reserve rather than an active blocker. If vendoring
is ever revisited, the notice most likely has to come from Origin UI upstream,
which `apps/ui/` derives from.
**Unblocked** — #443 blocker 4 (by removing the need for it).

### D-018 — 248 KB is the standing bundle budget; 180 KB becomes its own issue · 2026-09-01
**Decided** — Option A. The ratcheted **248 KB** gate is the standing budget and
stays blocking. The guide's 180 KB target is pursued in a dedicated performance
issue, scheduled on its own merits.
**Rationale (owner)** — Matches the recommendation. Setting the gate to a number
the console is 66 KB away from would redden every PR, which is how a budget gets
deleted rather than met; putting the 66 KB where the work actually is keeps the
gate honest and green.
**The measurement, 2026-09-01** — initial (preloaded) JS, gzipped: vendor 79.8 ·
react 59.1 · index 38.8 · motion 24.6 · query 17.5 · icons 13.1 · router 12.8 =
**245.8 KB**.
**Consequence** — `frontend/scripts/check-bundle-budget.mjs` keeps
`BUNDLE_BUDGET_KB = 248`, blocking in CI, and the budget may only ever be lowered.
D-019 = B materially helps here: declining Base UI keeps ~121 KB out of the tree,
which is most of the 66 KB gap. The FR/EN Playwright snapshot work noted alongside
this decision also becomes its own issue — the visual harness has no language axis
today, and French running ~20% longer than English is a layout risk worth its own
review.
**Reversible** — Yes; the budget is one constant.
**Unblocked** — #446 closed out with no open remainder.

### D-017 — `react-leaflet` is removed and a real licence gate replaces the fake one · 2026-09-01
**Decided** — Option A, both halves. `react-leaflet` is removed from
`frontend/package.json`, along with `leaflet` and the orphan
`import 'leaflet/dist/leaflet.css'` in `src/main.tsx`. Separately,
`.github/workflows/security.yml`'s `license-check` job is replaced with a gate
that actually fails the build on a non-allowlisted licence, in **both** the Go
and npm trees.
**Rationale (owner)** — Matches the recommendation. The removal turned out to be
free, and the gate is the half with lasting value: this dependency entered
unnoticed, and without a gate the next one will too.
**How it was found** — While executing #452's task "check whether any repo-wide
licence tooling asserts everything under `frontend/src/**` is AGPL". The answer
was that no such tooling exists, and the job that looks like it does is not doing
it.
**The facts, verified 2026-09-01 —**
- `frontend/package.json:43` declared `react-leaflet ^5.0.0`.
  `require('react-leaflet/package.json').license` → `"Hippocratic-2.1"`, as does
  its own `@react-leaflet/core`. Hippocratic-2.1 imposes ethical-use restrictions
  on the licensee; it is **not OSI-approved and not a free-software licence**, so
  it is not compatible with redistributing a combined work under `AGPL-3.0-only`,
  and it sits worse with an EE build under a commercial agreement.
- **Nothing imports it.** Zero hits for `react-leaflet`, `MapContainer`,
  `TileLayer` or `useMap` in `frontend/src/`. The only leaflet trace is
  `src/main.tsx:11`, a CSS import belonging to `leaflet` itself
  (`BSD-2-Clause`, unproblematic but equally unused). No map feature appears in
  `ROADMAP.md` or in any open issue. It is declared, not bundled — the exposure
  is the dependency manifest and every SBOM built from it, not shipped code.
  **This corrects the entry as first raised**, which framed the choice as
  replacing a shipped map binding; there was nothing to replace.
- Full frontend licence census, same date: 356 MIT · 27 ISC · 21 Apache-2.0 ·
  9 BSD-2-Clause · 6 BSD-3-Clause · 4 MPL-2.0 · 4 Unlicense · 2 MIT-0 ·
  2 Hippocratic-2.1 (both the react-leaflet family) · 1 Python-2.0 · 1 CC-BY-4.0.
  The two packages reporting `UNKNOWN` (`fast-shallow-equal`,
  `react-universal-interface`, both transitive via `react-use`) carry the
  Unlicense public-domain text and are merely missing the SPDX field. **Nothing
  else in the tree is non-permissive.**
- `.github/workflows/security.yml` `license-check` writes `backend/modules.json`,
  never reads it, and `echo`s `"✅ License check completed"`. It covers Go modules
  only and asserts nothing; the frontend tree was never gated at all.
**Consequence** — Reversible. Re-adding a map binding is trivial if a map feature
ever lands, and an allowlist can be loosened. The gate must fail the build rather
than warn, or it reproduces the defect it replaces.
**Not touched by #452 / PR #456**, which relicenses the design system and changes
no dependency.
**Unblocked** — #457 opened to execute both halves.
**Outcome (2026-10-28, #457)** — `leaflet`, `react-leaflet` and the
`leaflet.css` import are gone, along with the dead `maps` chunk rule in
`vite.config.ts`. The CSS shipped shrinks from 116,160 to 100,553 bytes. The
old job had already been deleted by #978, so nothing gated licences at all; the
new `license-gate.yml` runs `backend/cmd/licensegate` over the npm tree (510
packages, dev included) and the Go modules of `backend/` and `agent/`
(classified by Trivy, already pinned for the vulnerability gate, so no new
tool). It fails on any licence outside `security/license-policy.yaml`, on
UNKNOWN, and on a stale exception. The licences found since the census are in
D-079.

### D-016 — the Apache-2.0 boundary is both design-system directories · 2026-08-31
**Decided** — Option A. "The design system" in D-014 means **`frontend/design-system/`
and `frontend/src/shared/ds/`**, both. Every file in both takes an `Apache-2.0`
SPDX header. The AGPL-3.0-only core and the `LicenseRef-OpenRisk-Commercial` EE
boundary are unchanged.
**Rationale (owner)** — Same reason as D-014: **the artifact people copy is the
components, not the token file.** Relicensing only `frontend/design-system/`
would leave the exact auditor argument D-014 was resolved to remove sitting one
directory over — `frontend/src/features/reports/BoardReportPage.tsx`
(`LicenseRef-OpenRisk-Commercial`) imports `shared/ds`
(`import { Button, cn } from '../../shared/ds'`), not the tokens. And #443 is
about to add ~50 vendored components to `frontend/src/shared/ds/`: executed now
they are born Apache-2.0; executed later that is ~50 fresh headers to rewrite
plus the 14 existing ones.
**Consequence** — Irrevocable for anything published, as D-014. Scope is 16 files
across the two directories. `LICENSING.md` gains **one row per directory**, not
one row. The boundary is precise and does not widen by adjacency:
`frontend/src/shared/ui.tsx` (61 importers) and
`frontend/src/shared/EmptyState.tsx` (22 importers) stay AGPL-3.0-only — they are
product code that happens to live nearby. `frontend/src/shared/ds/` carries no
`LICENSE`/`NOTICE` of its own; the ones in `frontend/design-system/` name it
explicitly and cover it.
**Unblocked** — #452 executes D-014 and D-016 together in one PR, before any
vendoring. It gates #443 and #444. #443 stays `status:blocked` on its three
remaining non-licensing blockers (#446, two undeclared dependencies, upstream MIT
verification at the vendored commit) — this decision closes the licensing line of
its blocking table only.
**Record note** — This entry was transcribed into the register on 2026-09-01 while
executing #452, from the issue body and `po-openrisk`'s timestamped comment of
2026-08-31. The decision is the owner's and dates from 2026-08-31; only the
register entry is late. `LICENSING.md` and `frontend/design-system/README.md`
cite it. **Transcription confirmed faithful by the owner on 2026-09-01** — the
entry is ratified, not assumed, and is not to be relitigated on the grounds that
it was written down late.

### D-015 — CLA acceptance is enforced by a DCO check · 2026-08-31
**Decided** — Option A. A GitHub Action asserts the `Signed-off-by` trailer on
every commit. No third-party service, revisit at the first corporate contribution.
**Rationale (owner)** — Matches the recommendation. The trailer is already a real,
timestamped, per-commit record in git history, so the gap was enforcement rather
than evidence, and enforcement costs one workflow file. `cla-assistant` is a new
external service holding contributor personal data — the stronger artifact, but
not worth the data-processing question before a single corporate contribution has
arrived.
**Consequence** — A DCO workflow is added under `.github/workflows/` and made a
required check. `CONTRIBUTING.md` must state that `git commit -s` is mandatory.
Switching to `cla-assistant` later is a workflow change; commits merged under DCO
keep their trailer as their record, so nothing has to be re-signed.
**Unblocked** — executed by #455 (#453, its duplicate, was closed). Enforcement is not live
until the owner flips the required-check setting by hand; #455 says so in its DoD.

### D-014 — `design-system/` is relicensed to Apache-2.0 · 2026-08-31
**Decided** — Option A. `design-system/` becomes `Apache-2.0` and gains a
`design-system/NOTICE`. The AGPL-3.0-only core and the
`LicenseRef-OpenRisk-Commercial` EE boundary are unchanged; only the design
system moves.
**Rationale (owner)** — Matches the recommendation. The design system is the
artifact the project *wants* copied and extended, and its value is protected by
trademark rather than by copyleft, so copyleft on it bought nothing and cost an
audit conversation on every enterprise deal. Option C — moving the two EE
consumers off the design system — was the worst available, because it forces the
EE surfaces to reinvent primitives, which is the exact fragmentation epic #439
exists to end.
**Consequence** — Irrevocable for anything published under it; future versions
can be relicensed but what ships cannot be clawed back. `LICENSING.md` gains a
`design-system/` row, every file under it takes an `Apache-2.0` SPDX header, and
`design-system/NOTICE` is created and thereafter records each vendored
third-party component with its upstream commit. `frontend/src/features/ai/` and
`frontend/src/features/reports/BoardReportPage.tsx` may import it with no
ownership argument required. Note the register's own path ambiguity: the vendored
design system lives at `frontend/design-system/` and no top-level
`design-system/` exists — the relicensing applies to the directory that exists.
**Unblocked** — #452 opened to execute the relicensing (`status:ready`, milestone `ds-v1`),
and it gates #443 and #444. Both of those remain `status:blocked` — D-014 was one of four
blockers on #443, not the only one; #446 must still land first, two dependencies are still
undeclared, and two spec gaps are still open. See the readiness report on #443.

### D-013 — Residual score is additive, in the SmartScore mould · 2026-08-31
**Decided** — Option A. A new `pkg/scoring` function computes residual from
`risk_control_mappings`. `Risk.Score` is untouched and stays frozen. One ADR is
written before PR 2 of #438 opens.
**Rationale (owner)** — Matches the recommendation. Option B answers a different
question — portfolio money, not this risk's posture — and putting a CFO figure
into a first-run teaching step is the wrong number in the wrong place. Option C
removes the one moment in the funnel where the product demonstrates something a
spreadsheet cannot, which is the reason step A5 exists.
**Consequence** — The ADR is the long pole, not the code, and it must land before
PR 2 opens. Reversible only while nothing persists to `Risk.ResidualRisk`; once
tenant rows carry computed residuals, changing the formula silently restates
their history, so the ADR fixes the formula before the first write.
**Unblocked** — #438, step A5 of PR 2.

### D-012 — `origin: "starter"` is a new `RiskSource` enum value · 2026-08-31
**Decided** — Option A. `SourceStarter RiskSource = "starter"` is added to the
enum and to `ParseRiskSource`.
**Rationale (owner)** — Matches the recommendation. `Risk.Source` is already the
field that answers "where did this risk come from", the column is `varchar(20)`
so no migration is needed, and the value inherits the existing validation. B adds
a second column answering the same question; C hides provenance in a
`CustomFields` blob that nothing indexes or validates, which PR 4 would then have
to grep to prove the starter rows are real.
**Consequence** — Reversible: an unused enum value is inert. PR 4 proves the
starter rows by querying `source = 'starter'`.
**Unblocked** — #438, PR 2.

### D-011 — `posture.revealed` is a non-catalogue key with its own assertion · 2026-08-31
**Decided** — Option A. `EventKeyPostureRevealed` is added,
`ValidateActivationSteps()` is left untouched, and a sibling
`ValidateNonChecklistEventKeys()` asserts that `posture.revealed` and
`aha.reached` are absent from `activationSteps`.
**Rationale (owner)** — Matches the recommendation. The mechanism the W1-05 brief
asked for already exists — `ActivationAhaReached` is a non-catalogue key today
and the validator iterates `activationSteps` only, so no amendment was ever
needed. What was missing is the assertion that a non-catalogue key never leaks
into the catalogue, which is exactly where a future edit would break it. Option C
would put a server-recorded outcome into a list of user chores and is refused by
the brief's own invariant 2.
**Consequence** — Reversible; an unused event key costs nothing to drop before
any row is written.
**Unblocked** — #438, PR 1.

### D-010 — Aha switches definition; `time_to_aha_seconds` gains an `aha_definition` label · 2026-08-31
**Decided** — Option A. `monitoring.TimeToAha` becomes a
`HistogramVec{aha_definition}`: v1 freezes, v2 starts empty, and
`SlowTimeToAha` in `deployment/monitoring/alerts.yml` selects
`aha_definition="v2"`.
**Rationale (owner)** — Matches the recommendation. Option B splices two
incomparable definitions into one P50 and makes the alert lie the moment the
switch lands; option C leaves the Posture Reveal decorative, which is the thing
the brief exists to fix. The label is what makes a wrong definition survivable.
**Consequence** — **Irreversible once v2 observations are written**: the v1
series cannot be reconstructed from them. Record for whoever implements this: the
real switch is executive-dashboard score computation → posture-summary
computation. The W1-05 brief's framing of it as "`first_risk` → `posture.revealed`"
is **wrong** and must not be copied forward — `aha.go:44` tests
`ScoreComputed && OwnDataPoints > 0 && ComplianceGaps > 0`, and `first_risk` is a
checklist step that has never defined the Aha. Carry forward one existing defect
that A must not inherit: `AhaReachedTotal.Inc()` sits *inside*
`ObserveTimeToAha` (`pkg/monitoring/activation.go:81`), so a tenant with no
signup anchor reaches Aha without being counted — `openrisk_reveal_reached_rate`
must not be derived from that counter.
**Unblocked** — #438, PR 1.

### D-009 — W1-05 base branch: resolved by events, #234 is merged · 2026-08-31
**Decided** — Option A, and it has already happened without the owner having to
act. The question was whether to merge #234 before cutting the W1-05 branches;
#234 merged as PR #437 on 2026-08-31 at 10:35Z.
**Rationale (owner)** — Not a judgement call any more. Verified rather than
assumed: `origin/234-w1-04-…` is **0 ahead of `master`** and 9 behind, and every
artefact the entry named is on `master` —
`backend/internal/infrastructure/repository/gorm_activation_repository.go`,
`tests/e2e/activation.spec.ts`, and `BackfillExistingMembers` in
`gorm_activation_backfill.go`, `membership/service.go` and `cmd/server/main.go`.
**Consequence** — All four W1-05 PRs are cut from `master`, not stacked. The
drift the entry warned about did not accumulate. Nothing to stack, nothing to
rebase.
**Unblocked** — #438, all four PRs.

### D-008 — One Time to First Value number: 8 minutes · 2026-08-31
**Decided** — Option A. The committed public promise is **8 minutes** from
signup to the Aha moment.
**Rationale (owner)** — Matches the recommendation. Eight is the only number an
automated test asserts, so it is the only one defensible under RULE #12. Five
minutes through a five-step wizard, a framework import and a first risk is not
provable today; publishing it would be the exact failure the claim matrix exists
to prevent, on a launch-gate claim.
**Consequence** — `AHA_BUDGET_MS` in `tests/e2e/activation.spec.ts` stays at
8 minutes and its assertion is the proof. `docs/MARKETING_CLAIM_MATRIX.md` C-002
carries the promise and names the test; the same file states explicitly that the
12-minute `SlowTimeToAha` threshold in `deployment/monitoring/alerts.yml` is an
operational warning with deliberate headroom and **not** the promise.
`ROADMAP.md` 17.6 no longer says 5. Changing the number later means changing all
three in one commit.
**Unblocked** — #234 needed no label change: it was never blocked on this, and
shipped on 8 in PR #437. The decision confirms what is already in review.

### D-007 — #411 criterion 14: universal drawer keeps an "Open full view" action · 2026-08-31
**Decided** — Option B. Every register row opens the universal drawer, and the
drawer carries a prominent action that opens the rich view where one exists.
**Rationale (owner)** — Matches the recommendation. Navigation becomes uniform
without deleting capability: the 9-tab risk surface (details · lifecycle · score
· smart · financial · miti · ai · timeline · cti, inline in
`features/risks/RiskRegisterPage.tsx`), the Evidence approve/reject editor and
the Infrastructure scanner-config editor all stay reachable, one click deeper.
Option D was rejected because it ships a visible capability regression on the
product's most important screen; option A because the issue's own PO note
forbids mixed navigation, and forbids it for a good reason.
**Consequence** — The universal drawer gains an "open full view" affordance, a
design change beyond #411 as originally written: `art-director` and
`ux-designer` should confirm the pattern and its copy before it is built. The
per-register mapping in criterion 14 still needs the per-feature check for
Incidents, Compliance and Vulnerabilities; Assets and Inventory remain pure gain.
**Unblocked** — nothing yet, and this needs saying: **#411 is already CLOSED**
(a merged PR closed it while criterion 14 was unfinished) and still carries a
stale `status:in-progress`. Option B therefore has no home. It needs either a
reopen of #411 or a new issue carrying criterion 14 plus this decision; see the
comment posted on #411.

### D-001 — Brand: OpenRisk everywhere · 2026-08-28
**Decided** — Option A. OpenRisk is both the company and the product name.
Karath is not adopted.
**Rationale (owner)** — The descriptive name's organic search equity is worth
more than a defensible mark at this stage. Recommendation was C (Karath company
/ OpenRisk product); the owner chose A.
**Consequence** — This is the status quo, so no rework: every existing package
identifier, domain and page already says OpenRisk. The trademark position is
knowingly weak — "OpenRisk" is descriptive, so a competitor may use the phrase.
Revisit only if a mark becomes commercially necessary, and note this decision is
effectively irreversible once the site is indexed.
**Unblocked** — every `area:marketing` and `area:docs` issue.

### D-002 — Cameroonian framework `cm-loi-2024-017`: dropped · 2026-08-28
**Decided** — Option C. The claim is removed entirely rather than shipped as a
placeholder or marked `PLANNED`.
**Rationale (owner)** — Recommendation was A-or-B; the owner chose C. A
regulatory claim with no resolvable citation to official source text is exactly
the liability the compliance doctrine exists to prevent, and carrying it as
`PLANNED` still advertises coverage the product does not have.
**Consequence** — `cm-loi-2024-017` comes out of the framework catalogue and out
of any marketing or docs that reference it. The African catalogue's differentiator
narrows to the frameworks that are actually sourced. If the official text is
obtained later, it returns as a new issue with a full citation.
**Unblocked** — the framework catalogue can ship without a placeholder row.

### D-003 — Label taxonomies: keep both · 2026-08-28
**Superseded by D-128 (2026-11-24)** — one family, the CLAUDE.md table; the rest of this
entry is history.
**Decided** — Option C. Both label families stay; every new issue carries both.
**Rationale (owner)** — Recommendation was A (declare the wave family canonical);
the owner chose C. Neither family is retired and no backlog migration happens.
**Consequence** — **Every new issue must be dual-labelled**, as #409-#412 already
are: one `area:` and `priority:` from the wave family, one from the Constitution
family, plus a `status:`. Agents opening issues must apply both. CLAUDE.md's
label table stays as written and is not amended. The cost is a permanently
doubled label set per issue; that is accepted deliberately.
**Unblocked** — `issue-triage` may proceed; dual-labelling is now the rule, not a
transitional state.

### D-004 — Audit trail: observable best-effort now, guaranteed later · 2026-08-28
**Decided** — Option A now, Option B before any regulated-customer commitment.
**Rationale (owner)** — Matches the recommendation. Failing a user's successful
mutation in order to record it (option C) is worse than the gap; but silent
incompleteness is the wrong default for the ISO 27001 A.8.15 / A.5.28 artefact
sold to COBAC- and BCEAO-supervised institutions.
**Consequence** — `middleware.AuditMutations` keeps `_ = appender.Append(...)`,
and a dropped write becomes observable through an error log and a counter. That
work is #410 criteria 40-41. The outbox/queue (option B) is **not** in any child
issue today and must be opened and scheduled before a regulated customer is
signed — it is a commitment, not an aspiration.
**Unblocked** — #410 criteria 40-41 · #412 criterion 22.

### D-005 — ADR-0001 accepted: panic at boot, raw sequential ids · 2026-08-28
**Decided** — Accept the ADR. D2-A (panic at boot on an incomplete registration)
and D4-A (keep raw sequential incident ids, mitigate enumeration rather than
hide it).
**Rationale (owner)** — Matches the recommendation. A registry that boots with an
ungated type is the exact defect W1-02 exists to prevent, and opaque ids are a
migration this milestone cannot absorb.
**Consequence** — `docs/adr/0001-polymorphic-entity-contract-and-registry.md`
moves to `Status: accepted`. D2-A was already implemented and verified in
`9fb2305`, so the code and the ADR now agree. D4-A is **irreversible once deep
links are in the wild**: incident URLs will carry sequential integers
permanently, and the enumeration mitigation (tenant filtering on every read,
identical 404s for forged and foreign ids) is what makes that safe. It is
declared in the registry as `EnumerationMitigation` and enforced by
`TestRegistry_SequentialIDRequiresAnEnumerationMitigation`.
**Unblocked** — #410 criteria 1-2 · the #200 umbrella DoD.

### D-006 — Plan matrix reverted out of the chore commit · 2026-08-28
**Decided** — Option B. The entitlements rewrite is reverted off
`feat/w1-02-universal-entity-drawer` and re-proposed as its own issue.
**Rationale (owner)** — Matches the recommendation. The new matrix may well be
right, but it changes what the product gives away, and nobody reviewing
"agent company v3" was reviewing pricing.
**Consequence** — `backend/pkg/entitlements/entitlements.go` and its test return
to their `master` state on this branch, which turns `TestAllowed_FeatureGate`
green again. The volume-throttled model is re-proposed on a dedicated issue so
it is reviewed as a pricing change, with the stale
`internal/application/entitlements/service_test.go` updated as part of THAT work.
**Unblocked** — `feat/w1-02-universal-entity-drawer` stops carrying a red test
unrelated to its own scope.
