# Runbook — Roll back a release

<!-- runbook-steps -->

Use it when release N+1 is live and must go: the backend does not become Ready,
a regression blocks users, or the incident runbook
([incident-response.md](incident-response.md)) says to go back. It takes a Helm
install from N+1 back to N. On path A nothing users wrote is lost; on path C,
everything written since the pre-upgrade dump is. Each step states what it
loses.

Steps 1 to 7 are rehearsed by `.github/workflows/rollback-rehearsal.yml` on a
kind cluster, `v1.1.0-rc.9` back to `v1.1.0-rc.8`: it runs this file's own
commands (`scripts/release/runbook-steps.mjs`). The kind values run one backend
replica with autoscaling off, so the autoscaled case of step 6 is not
rehearsed.

What this runbook does not cover:

- backups on a schedule, RPO and RTO figures, and the proof that a dump restores:
  #320 owns them. Step 3 takes a one-off dump; restoring it (path C) is written
  here but was not rehearsed;
- a Docker Compose install: see [Compose install](#compose-install) at the end,
  which was not rehearsed either.

## The rule that decides the path

The schema has two layers (see [migrations.md](migrations.md)): GORM
AutoMigrate, which only adds, and the SQL files in `migrations/`, which are
additive too. Under D-089 a release never drops or renames a column it
still needs: it ships in two releases, expand then contract. So the previous
release runs on the newer schema. It only refuses to boot because
golang-migrate finds a version it has no file for. **Roll back the
application, not the schema**: tell golang-migrate the version N knows, then
deploy N.

| What N+1 changed in `migrations/` | Path | What is lost |
|---|---|---|
| Nothing | A: steps 1 to 7, step 5 is a no-op | Nothing |
| Added tables, nullable columns or columns with a default, indexes (expand) | A: steps 1 to 7 | Nothing is deleted. What N+1 wrote in its new columns stays in the database, unread by N, and goes stale while N runs |
| Added a `NOT NULL` column without a default, a `CHECK` constraint or a trigger on a table N writes | Neither A nor C as is: N's inserts into that table fail. Fix forward with a new release, or take path C | With path C, everything written since the dump |
| Rewrote rows to values N also understands (a backfill, a retired value mapped to one N knows) | A: steps 1 to 7 | The rewritten rows keep their new values after the rollback |
| Dropped or renamed something N reads (contract), left values N does not know, or deleted rows whose old values must come back | C: restore the dump taken before the upgrade | Everything written since that dump |

A `down` migration (`make migrate-rollback`) is allowed only when all of these
hold: N+1 never served a user (its backend never became Ready, or was scaled
to zero before anyone signed in); a dump was taken after it stopped; and the
`.down.sql` drops only what its own `.up.sql` created. Otherwise never: a `down`
deletes what users stored in the new tables and columns.

## Before you start

You need `helm`, `kubectl`, `git`, `jq` and `curl` on a machine that can reach
the cluster, a clone of this repository, and for the smoke suite of step 7
`node` and `npm`. Set these once, in the shell you will use:

```bash
umask 077
export DUMP_DIR="$HOME/openrisk-dumps"
mkdir -p -m 700 "$DUMP_DIR"
export HELM_NS=default
export NS=openrisk
export RELEASE=openrisk
export N=1.1.0-rc.8
export N1=1.1.0-rc.9
```

`umask 077` and `DUMP_DIR` keep every dump readable by you only and outside
the repository clone, so no `git add` or sync of the clone can carry one.

`HELM_NS` is the namespace that holds the Helm release (`helm list -A` shows
it). `NS` is `global.namespace` in your values, where the pods run. `N` and `N1`
are the versions without the `v`, as `VERSION` and `/api/v1/health` write them.

Tell the people who use the instance that it will be unavailable for about
15 minutes (step 4 to step 6). Whoever runs the rollback says so in the release
issue, or the incident channel if one is open.

### 1. Record where you are

**Run**
```bash
helm -n "$HELM_NS" history "$RELEASE"
kubectl -n "$NS" get deploy backend frontend -o wide
kubectl -n "$NS" exec deploy/backend -- sh -c 'PATH=/app:$PATH openrisk migrate version'
```

**Check** — `helm history` shows the revision of N+1 as `deployed` and an
earlier revision whose `APP VERSION` is N as `superseded`. Write both numbers
down, and the backend's `READY` count:

```bash
export REV_N=1
export BACKEND_REPLICAS=1
```

The last command prints `migrate: version=<n> dirty=false`: the SQL layer of
N+1. If it says `dirty=true`, the upgrade failed half-way: read
[migrations.md](migrations.md) "Recovering a DIRTY database" first.

**Data loss** — none, read only.

### 2. Choose the path

**Run**
```bash
git fetch --tags origin
git diff --stat "v$N" "v$N1" -- migrations/
git diff "v$N" "v$N1" -- 'migrations/*.up.sql' | grep -inE '^\+.*(drop |rename |alter column .* type |delete from |update |not null|check *\(|constraint|trigger)' || echo "no destructive statement"
git diff --stat "v$N" "v$N1" -- backend/internal/domain/
git ls-tree --name-only "v$N" migrations/ | grep -E '\.up\.sql$' | tail -1
```

**Check** — the last command prints N's last SQL migration, for example
`migrations/0081_notice_email_outbox.up.sql`. Its number, without the leading
zeros, is `V_N`:

```bash
export V_N=81
```

The fourth command lists the GORM models N+1 changed: AutoMigrate applies
them at boot, outside `migrations/`. Read each one for a new field tagged
`not null` without a `default`, which has the same effect as the row of the
table above.

If the third command prints `no destructive statement` and no model gained
such a field, take path A and go on. If it prints a line, open that migration
and decide with the table above:

- a `DROP` or `RENAME` of something N reads, an `UPDATE` that leaves a value
  N's code does not know, or a `DELETE` of rows the users need back: path C;
- an `UPDATE` that fills a new column, or maps a value to one N's code also
  knows (search N's code for it: `git grep -n "<value>" "v$N" -- backend/`):
  path A, and write in the incident log which rows keep their new value.

Rehearsal example: `v1.1.0-rc.9` carries
`UPDATE organizations SET plan = 'free' WHERE plan = 'starter'` (0082).
`v1.1.0-rc.8` defines `PlanFree = "free"`, so it is path A, and those
organisations stay on `free` after the rollback. 0083 adds
`scan_type ... NOT NULL DEFAULT 'vulnerability'` to `scan_jobs`: it has a default,
so N's inserts still work, and it is path A too.

**Data loss** — none, read only.

### 3. Take a dump of the database

**Run**
```bash
kubectl -n "$NS" run pre-rollback-dump --rm -i --quiet --restart=Never --image=postgres:16-alpine \
  --overrides='{"spec":{"containers":[{"name":"pre-rollback-dump","image":"postgres:16-alpine","stdin":true,"stdinOnce":true,"command":["pg_dump","--clean","--if-exists","--dbname=$(DATABASE_URL)"],"env":[{"name":"DATABASE_URL","valueFrom":{"secretKeyRef":{"name":"openrisk-secrets","key":"database-url"}}}]}]}}' \
  > "$DUMP_DIR/pre-rollback-$N1.sql"
tail -5 "$DUMP_DIR/pre-rollback-$N1.sql"
```

The database URL comes from the chart's Secret inside the pod: it never
appears in your shell, its history, or the pod's spec. Use the client major
version of your server (`postgres:16-alpine` for PostgreSQL 16).

**Check** — `head -3 "$DUMP_DIR/pre-rollback-$N1.sql"` shows
`-- PostgreSQL database dump` and the last lines include
`-- PostgreSQL database dump complete`. Without both the dump is incomplete
(an attached `kubectl run` can lose the start of a short pod's output): stop
and find out why before you go on.

The file holds every tenant's data, the audit trail included. Keep it where
you keep backups, never in the repository or a ticket, and delete it when
#320's retention says so. On path C it is the only copy of what C2 removes.

**Data loss** — none. It is your way back if a later step goes wrong.

### 4. Stop the N+1 backend

**Run**
```bash
kubectl -n "$NS" scale deploy/backend --replicas=0
kubectl -n "$NS" wait --for=delete pod -l app=openrisk-backend --timeout=180s
```

**Check** — `kubectl -n "$NS" get pods -l app=openrisk-backend` prints
`No resources found`. No N+1 process can now re-apply its migrations behind
you.

**Data loss** — requests in flight fail and users see an error until step 6.
Every transaction already committed stays. Background jobs that were running
(a scan, a scheduled export) stop and run again on their next schedule.

### 5. Tell golang-migrate the version N knows

**Run**
```bash
export IMAGE_N="$(helm -n "$HELM_NS" get values "$RELEASE" --revision "$REV_N" --all -o json | jq -r '.backend.image.repository + ":" + .backend.image.tag')"
echo "$IMAGE_N"
kubectl -n "$NS" run migrate-force --rm -i --quiet --restart=Never --image="$IMAGE_N" \
  --overrides='{"spec":{"containers":[{"name":"migrate-force","image":"'"$IMAGE_N"'","stdin":true,"stdinOnce":true,"command":["sh","-c","export PATH=/app:$PATH; openrisk migrate force '"$V_N"' && openrisk migrate version"],"env":[{"name":"DATABASE_URL","valueFrom":{"secretKeyRef":{"name":"openrisk-secrets","key":"database-url"}}}]}]}}'
```

The image is N's, read from revision `REV_N`, so the binary is the one that
will run. `force` sets the recorded version and clears the dirty flag; it runs
no SQL.

**Check** — the output ends with
`migrate: forced version to <V_N> (dirty flag cleared)` and
`migrate: version=<V_N> dirty=false`. If the output is empty, the attach
missed it: `kubectl -n "$NS" exec` is not possible with the backend at zero,
so run the same command again; `force` to the same version is harmless.

**Data loss** — none. The tables and columns N+1 added stay with their data.
N does not read them.

### 6. Deploy N

**Run**
```bash
helm -n "$HELM_NS" rollback "$RELEASE" "$REV_N" --wait --timeout 10m
kubectl -n "$NS" scale deploy/backend --replicas="$BACKEND_REPLICAS"
kubectl -n "$NS" rollout status deploy/backend --timeout=300s
kubectl -n "$NS" rollout status deploy/frontend --timeout=180s
kubectl -n "$NS" logs deploy/backend | grep -E 'migrations: (already up to date|applied successfully)'
```

`helm rollback` restores revision N's manifests, images and values. With
autoscaling on, the chart's Deployment sets no replica count, so the rollback
leaves the backend at zero: the `scale` line brings it back to what step 1
recorded, and the autoscaler takes over from there.

**Check** — both rollouts end with `successfully rolled out`, and the log line
is `migrations: already up to date`. If the backend logs
`no migration found for version`, step 5 used the wrong `V_N`: go back to
step 4.

**Data loss** — none.

### 7. Prove N is back

**Run**
```bash
helm -n "$HELM_NS" history "$RELEASE" --max 3
kubectl -n "$NS" get deploy backend -o jsonpath='{.spec.template.spec.containers[0].image}{"\n"}'
kubectl -n "$NS" port-forward svc/frontend 18080:80 >/dev/null 2>&1 &
sleep 3
curl -fsS http://localhost:18080/api/v1/health
```

On a production instance, sign in as an administrator and open the dashboard
and one risk. On staging or a rehearsal cluster, also run the smoke suite of
N, from a checkout of N's tag, with the admin password the instance was
installed with:

```bash
git worktree add ../openrisk-rollback-check "v$N"
cd ../openrisk-rollback-check
npm ci
npx playwright install --with-deps chromium
E2E_NO_WEBSERVER=1 E2E_BASE_URL=http://localhost:18080 E2E_API_URL=http://localhost:18080/api/v1 E2E_ADMIN_PASSWORD="$ADMIN_PASSWORD" npx playwright test tests/e2e/smoke.routes.spec.ts --project=chromium --grep-invert "this-route-does-not-exist"
```

The one test left out asserts that an unknown address redirects to `/`, while
the product shows its 404 page there, on N as on `develop`: the test is wrong,
not the release (#596). Drop `--grep-invert` once #596 is closed.

**Check** — `helm history` shows a new revision, `deployed`, described
`Rollback to <REV_N>`. The backend image is `IMAGE_N` from step 5. `/health`
answers `"status":"UP"` and `"db":"CONNECTED"`. Its `version` is N on an image
built with the version; the image `release.yml` publishes reports `dev`
(#1623), so the image reference is the proof. The smoke suite ends with
`passed` and no `failed`.

**Data loss** — none on production. The smoke suite seeds test users and
records, so it never runs against production.

### 8. Close the loop

**Run**
```bash
gh issue create --title "bug: v$N1 rolled back to v$N: <what broke>" --label type:bug --label priority:P1-high --label status:needs-refinement --body-file rollback-report.md
```

`rollback-report.md` says what broke, when N+1 went live and when N was back,
the steps run and their output, and the path taken (A or C).

If the rollback follows a security incident, or anything involving tenant
data, do not run this command: the issue is public and would disclose a flaw
that has no fix yet. Report privately as `SECURITY.md` says
([incident-response.md](incident-response.md) step 5). No report, public or
private, carries dump content or tenant names.

**Check** — the issue exists and the release issue links to it. Before N+1 (or
its fix) is deployed again, its migrations run a second time from `V_N`: the
fix is tried on staging first ([staged-rollout.md](staged-rollout.md)), and
every migration after `V_N` must be idempotent (`docs/MIGRATIONS.md`).

**Data loss** — none.

## Path C — restore the dump taken before the upgrade

Only when step 2 found a destructive change. You need the dump taken before
N+1 was deployed ([staged-rollout.md](staged-rollout.md) step 7 takes it) to
load, and the one from step 3 as the record of what the load removes. Not rehearsed by #1614; the restore proof is #320.

### C0. Keep what C2 will remove

**Run**
```bash
ls -l "$DUMP_DIR/pre-rollback-$N1.sql" "$DUMP_DIR/pre-upgrade-$N1.sql"
```

Step 3 must have run first. The pre-upgrade dump is the one
[staged-rollout.md](staged-rollout.md) stage 7 wrote as
`pre-upgrade-X.Y.Z.sql`, where X.Y.Z is N+1: name it `pre-upgrade-$N1.sql` or
change the command. Step 3's dump is the only record of the rows and audit
events written since the pre-upgrade dump: a dump made with `--clean` drops
and recreates every table when it loads, `audit_events` included, and the
append-only trigger of migration 0055 stops `UPDATE` and `DELETE` row by row,
not the removal of the whole table.

**Check** — both files exist, and step 3's ends with
`-- PostgreSQL database dump complete`. Keep it as evidence.

**Data loss** — none.

### C1. Stop the backend

**Run**
```bash
kubectl -n "$NS" scale deploy/backend --replicas=0
kubectl -n "$NS" wait --for=delete pod -l app=openrisk-backend --timeout=180s
```

**Check** — no backend pod is left.

**Data loss** — as step 4.

### C2. Load the pre-upgrade dump

**Run**
```bash
kubectl -n "$NS" run restore --rm -i --quiet --restart=Never --image=postgres:16-alpine \
  --overrides='{"spec":{"containers":[{"name":"restore","image":"postgres:16-alpine","stdin":true,"stdinOnce":true,"command":["psql","-v","ON_ERROR_STOP=1","--single-transaction","--dbname=$(DATABASE_URL)"],"env":[{"name":"DATABASE_URL","valueFrom":{"secretKeyRef":{"name":"openrisk-secrets","key":"database-url"}}}]}]}}' \
  < "$DUMP_DIR/pre-upgrade-$N1.sql"
```

**Check** — the command exits 0 and prints no `ERROR`. One transaction: an
error leaves the database as it was before C2. The likely error is a table
N+1 created with a foreign key to a table the dump recreates. Then load the
dump into a new, empty database instead, and point release N at it in C3. The
URL never goes on a command line, where `ps` shows it to other users:

```bash
read -rs NEW_DB_URL && printf '%s' "$NEW_DB_URL" > "$DUMP_DIR/new-db-url" && unset NEW_DB_URL
kubectl -n "$NS" create secret generic openrisk-restore-db --from-file=database-url="$DUMP_DIR/new-db-url"
```

Then run C2's command again with `"name":"openrisk-restore-db"` in place of
`"name":"openrisk-secrets"`. This branch is not rehearsed.

**Data loss** — **everything written since the pre-upgrade dump** is removed
from the live database: risks, evidence records, comments, audit events,
sign-ins. It survives only in step 3's dump (C0). Files uploaded since then
stay in the uploads volume with no row pointing at them. Say so to the users
before C2, with the dump's time.

### C3. Deploy N

Two branches, depending on where C2 loaded the dump. Never run `helm rollback`
in the new-database branch. With `backend.autoscaling.enabled=false` (required
for ReadWriteOnce uploads, and the setting of `helm/kind/values.yaml`), the
rollback restores N's replica count and N starts at once on the old database
URL. The chart puts no checksum of the Secret on the pods, so changing the URL
afterwards would not restart them either.

**Run** — if C2 loaded the dump into the existing database (with autoscaling
off, N starts here, on the restored database):
```bash
helm -n "$HELM_NS" rollback "$RELEASE" "$REV_N" --wait --timeout 10m
```

Only if C2 loaded the dump into a new database: deploy N's chart from a
checkout of N's tag, with revision N's values, the URL from the file C2 wrote,
and the backend held at zero. The values file holds secrets: it stays in
`$DUMP_DIR` (mode 700) and is removed with the URL file and the temporary
Secret:

```bash
git checkout "v$N"
helm -n "$HELM_NS" get values "$RELEASE" --revision "$REV_N" -o yaml > "$DUMP_DIR/values-n.yaml"
helm -n "$HELM_NS" upgrade "$RELEASE" helm/openrisk -f "$DUMP_DIR/values-n.yaml" --set-file secrets.inline.databaseUrl="$DUMP_DIR/new-db-url" --set backend.replicaCount=0 --wait --timeout 10m
kubectl -n "$NS" get deploy backend -o jsonpath='{.spec.replicas}{"\n"}'
rm "$DUMP_DIR/values-n.yaml" "$DUMP_DIR/new-db-url"
kubectl -n "$NS" delete secret openrisk-restore-db
```

The `get deploy` line must print `0` before you go on. No backend pod may run
until the Secret holds the new URL; pods started after that read it. This
assumes `secrets.inline`. With an existing or external Secret, change the URL
in that store before the `helm upgrade` and drop the `--set-file`.

Then, in both branches, start the backend:

```bash
kubectl -n "$NS" scale deploy/backend --replicas="$BACKEND_REPLICAS"
kubectl -n "$NS" rollout status deploy/backend --timeout=300s
```

After the new-database branch, the release keeps `backend.replicaCount=0` in
its values, and `kubectl scale` changes only the live Deployment. With
autoscaling off, the next `helm upgrade` or `helm rollback` of this release
would scale the backend to zero again: pass
`--set backend.replicaCount="$BACKEND_REPLICAS"` on the next upgrade.

**Check** — as steps 6 and 7. The dump carries N's `schema_migrations`, so no
`force` is needed. In the new-database branch, `helm history` shows the last
revision as `Upgrade complete` on N's chart, not `Rollback to`, and the
backend's sign-in finds the accounts as they were at the dump's time. This
branch is not rehearsed.

**Data loss** — none beyond C2. In the new-database branch no backend runs
between C1 and the scale-up, so nothing is written to the database that is
thrown away.

## Compose install

For an install from `deploy/selfhost/docker-compose.yml`, which builds from the
checkout. Not rehearsed by #1614.

### S1. Back up

**Run**
```bash
./scripts/backup.sh
```

**Check** — it prints `[backup] ✅ wrote backups/openrisk-backup-<stamp>.tar.gz`.

**Data loss** — none.

### S2. Build N and force its version

**Run**
```bash
git fetch --tags origin
git checkout "v$N"
cd deploy/selfhost
docker compose build backend frontend
docker compose stop backend
docker compose run --rm backend migrate force "$V_N"
```

`V_N` is found as in step 2.

**Check** — `migrate: forced version to <V_N> (dirty flag cleared)`.

**Data loss** — as steps 4 and 5: none committed is lost.

### S3. Start N

**Run**
```bash
docker compose up -d
docker compose logs backend | grep -E 'migrations: (already up to date|applied successfully)'
```

**Check** — the log line is `migrations: already up to date`, and
`/api/v1/health` reports version N. If N+1 destroyed data (path C), restore
instead with `./scripts/restore.sh backups/openrisk-backup-<stamp>.tar.gz`,
using the backup taken before the upgrade; it overwrites the database, the
secrets and `.env`.

**Data loss** — none on path A. With `scripts/restore.sh`, everything written
since that backup.
