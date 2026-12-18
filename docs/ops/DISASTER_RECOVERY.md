# Disaster recovery statement

[Version française](DISASTER_RECOVERY.fr.md)

This page answers one question: if an OpenRisk instance is lost, how much data
can be lost, and how long until it is back? It is written for a customer's CISO
or compliance officer and for an auditor. Decided in D-142 (#1631).

## Targets

| | Target | Status |
|---|---|---|
| **RPO** (data that can be lost) | **24 hours** | Target. Follows from the nightly backup. |
| **RTO** (time until the service is back) | **8 hours** | Target. Not measured yet (#488). |
| **Backup retention** | **30 days** (the 3 newest archives are always kept) | Set by `BACKUP_RETENTION_DAYS` and `BACKUP_KEEP_MIN`. |

These are targets, not commitments. They become measured figures when a dated
restore report exists (#488, restore drill #1630), and that report replaces them
in the [last measured](#last-measured) table. There is no SLA and no uptime
commitment (D-136).

They apply to the loss of a whole instance:

- a self-hosted Docker Compose install that runs the nightly backup described in
  [SELF_HOSTING.md](../SELF_HOSTING.md#backup--restore) and pushes it off the machine;
- the hosted instance, once it is provisioned on these same scripts (#1591). It
  is not provisioned today.

## How the targets are derived

**RPO 24 h.** `scripts/backup-schedule.sh install` runs `scripts/backup.sh`
every day at 02:00 UTC. A loss just before the next run loses at most the
24 hours since the previous archive. This holds only when the last archive left
the machine: `BACKUP_PUSH_CMD` copies it off-site, and `backup.sh` refuses to
push an archive that is not encrypted (`BACKUP_AGE_RECIPIENT`). An install that
keeps its archives only on the machine it backs up loses them with it.

A missed or failed run makes the gap longer. `scripts/backup-status.sh` exits
non-zero when the last successful backup is older than 26 hours (a nightly run
plus two hours), so a monitor can alert on it.

**RTO 8 h.** The time to provision a replacement machine with Docker, clone the
repository, decrypt the latest off-site archive with the age private key, run
`scripts/restore.sh` and check that the service answers. Nobody has timed this
sequence end to end. The figure is a target until #488 measures it.

## What a backup holds

`scripts/backup.sh` writes one archive, encrypted with age when
`BACKUP_AGE_RECIPIENT` is set:

| Data | In the archive as | Checked on restore |
|---|---|---|
| Database: every tenant's risks, controls, assets, users, settings | `database.sql` (pg_dump) | Loaded by `restore.sh`; any error stops it |
| Audit trail | Part of `database.sql`: the audit chain lives in the database | Restored with the database. Its hash chain is not re-verified by `restore.sh` (drill #1630) |
| Evidence files and generated exports | `uploads.tgz` (the whole `/app/uploads`) | Every file against `uploads.sha256` |
| Secrets: the token signing keys, and the MFA, scanner-credential and audit-hash keys | `secrets/` (signing keys) and `.env` (the other keys and the settings) | Copied back as they were |

## Restore procedure

The commands and their options are in
[SELF_HOSTING.md, Backup & restore](../SELF_HOSTING.md#backup--restore). In short, decrypt the archive on the new machine with the private key
(`age -d -i openrisk-backup.key -o openrisk-backup.tar.gz openrisk-backup-<stamp>.tar.gz.age`),
then:

```bash
./scripts/restore.sh openrisk-backup.tar.gz
curl -fsS http://localhost:8080/api/v1/health
```

`scripts/restore.sh` overwrites the database, the secrets and `.env`, restores
the uploaded files, checks each one against its SHA-256 and brings the stack up.
Any failed step stops it with a non-zero exit.

## What is not covered

- **Redis.** It is a cache and is not backed up. It holds rate-limit and
  lockout counters, scan locks and previews, cached lookups and the list of
  access tokens revoked at logout. After a restore these start empty: counters
  reset, and a token revoked shortly before the loss is no longer listed.
  Access tokens live 15 minutes (`backend/internal/auth/token.go`), so one
  revoked before the loss has expired by the time a restore of several hours
  ends.
- **Data written after the last off-site archive.** Up to 24 hours, more if a
  run was missed.
- **Point-in-time recovery.** A restore returns the instance to the moment of
  one archive, not to an arbitrary minute.
- **Per-tenant restore.** A restore replaces the whole instance, every tenant
  at once. One organization cannot be rolled back alone.
- **Multi-region or standby failover.** There is one instance and no replica.
- **Kubernetes and Helm installs.** The backup scripts drive the Docker Compose
  stack in `deploy/selfhost/`. A Helm deployment relies on the operator's own
  database and volume backups, which this statement does not cover.
- **A lost age private key.** The archives are encrypted for it. Without it they
  cannot be read. It is kept off the server by design and is the operator's to
  keep safe.
- **Off-site retention.** The 30-day pruning applies to the local `backups/`
  directory. What the off-site destination keeps, and for how long, is set by
  that storage.
- **Monitoring data** (Prometheus, Grafana, Loki), when deployed.

## ISO 27001 and SOC 2 mapping

| Control | What OpenRisk provides | Where |
|---|---|---|
| ISO 27001:2022 A.5.29, information security during disruption | Archives are encrypted before they leave the machine; a push in clear is refused. Restore re-checks every evidence file's hash. | `scripts/backup.sh`, `scripts/restore.sh`, `deploy/selfhost/backup.env.example` |
| ISO 27001:2022 A.5.30, ICT readiness for business continuity | Recovery targets set (this page). A nightly schedule, a freshness probe for alerting, and a backup and restore round-trip run by CI on every change to these scripts. Timed recovery: not yet (#488). | `scripts/backup-schedule.sh`, `scripts/backup-status.sh`, `.github/workflows/selfhost-install.yml`, `scripts/ci/selfhost-backup-proof.sh` |
| SOC 2 A1.2, backup and recovery infrastructure | Nightly, encrypted, retained backups pushed off-site. | `scripts/backup.sh`, `scripts/backup-schedule.sh`, `docs/SELF_HOSTING.md` |
| SOC 2 A1.3, recovery plan testing | Partial: CI restores a backup onto a destroyed stack. No timed drill on production-sized data yet (#488, #1630). | `scripts/ci/selfhost-backup-proof.sh` |

## Last measured

| Date | What | Duration | Report |
|---|---|---|---|
| 2026-12-17 | CI backup and restore round-trip on a throwaway stack: encrypted archive, `down -v`, restore, health check. Small CI dataset. It proves the scripts work, not the RTO. | not timed | [run 50009103738](https://github.com/opendefender/Risk/actions/runs/50009103738) (`.github/workflows/selfhost-install.yml`) |
| — | Timed restore of a whole instance | not measured | #488 |

When #488 produces a dated restore report, its measured RTO and RPO go in this
table and replace the targets above.
