# Runbook — Staged rollout of a release

<!-- runbook-steps -->

The order a change follows from `develop` to an install, and where to stop at
each stage. It writes down the decisions D-088 (merge queue, 48 h soak),
D-099 (versions from `scripts/release/cut.mjs`), D-100 (local proof on the
staging stack), D-101 and D-105 (the owner merges `staging` and `master`, and
says OK before a tag). When a decision changes, this file changes with it.

```text
develop ──(1 images built)──▶ (2 proof on openrisk-staging) ──▶ (3 rc PR + 4 promotion, tag vX.Y.Z-rc.N)
        ──▶ (5 soak 48 h) ──▶ (6 final: staging → master, tag vX.Y.Z) ──▶ (7 upgrade an install)
```

Every stage has an abort point. Aborting never rewrites history: no tag is
moved or deleted, no branch is force-pushed (`docs/VERSIONING.md` §5). A bad
change is fixed by a new commit on `develop`, and the rollout starts again at
stage 1.

Two parts of the decisions are not built yet, and this runbook does them by
hand until they are: the pull deployer that keeps the staging stack on the
promoted image and posts the `staging-verified` status (#1246), and the
fast-forward promotion of `develop` to `staging` (#1255).

Set once, in the shell you will use:

```bash
umask 077
export DUMP_DIR="$HOME/openrisk-dumps"
mkdir -p -m 700 "$DUMP_DIR"
export SHA="$(git rev-parse origin/develop)"
export REPO=opendefender/OpenRisk
```

`umask 077` and `DUMP_DIR` keep the dump of stage 7 readable by you only and
outside the repository clone.

### 1. The candidate is green and built on develop

**Run**
```bash
git fetch origin
gh run list --repo "$REPO" --commit "$SHA" --limit 20
```

**Check** — every run for `$SHA` is `completed success`, including `Images`,
which pushed `ghcr.io/opendefender/openrisk-backend:sha-<SHA>` and
`ghcr.io/opendefender/openrisk-frontend:sha-<SHA>`. Promotion never builds:
`scripts/images/promote.sh` refuses a commit that has no image.

**Abort** — a red run, or no `Images` run: do not promote. Fix on `develop`.

**Data loss** — none, read only.

### 2. Local proof on the staging stack (D-100)

**Run**
```bash
git checkout --detach "$SHA"
docker compose -f docker-compose.staging.yaml --env-file .env.staging up -d --build
docker compose -f docker-compose.staging.yaml --env-file .env.staging ps
curl -fsS http://localhost:8082/api/v1/health
E2E_NO_WEBSERVER=1 E2E_BASE_URL=http://localhost:3001 E2E_API_URL=http://localhost:8082/api/v1 E2E_ADMIN_PASSWORD="$STAGING_ADMIN_PASSWORD" npx playwright test --project=chromium
```

`.env.staging` is made once from `.env.staging.example`. The stack runs next to
the development stack, on its own ports (see the head of
`docker-compose.staging.yaml`).

**Check** — every service is `healthy`, `/health` answers `"status":"UP"` and
`"db":"CONNECTED"`, and the suite, `tests/e2e/smoke.routes.spec.ts` included,
ends with no `failed`. Then record the proof on the commit, with the test
summary and the time:

```bash
gh api -X POST "repos/$REPO/statuses/$SHA" -f state=success -f context=staging-verified -f description="health UP, e2e+smoke passed on openrisk-staging"
```

Known limit: the staging stack runs the production API quotas, and
`tests/e2e/global-setup.ts` stops the suite before it seeds when `/health`
answers 429 (see `docs/CI_CD.md`, the E2E table). Until #1246 sets the two
quota switches on the staging backend, the suite cannot run there and this
stage has no proof: do not post `staging-verified`.

**Abort** — a failure: put the staging stack back on the commit it ran before,
with [rollback.md](rollback.md) "Compose install" (steps S2 and S3, with
`docker compose -f docker-compose.staging.yaml --env-file .env.staging` in
place of the self-host directory), and open a P1 bug (D-100).

**Data loss** — staging data only. The suite seeds test users and records into
the staging database. A rollback of the staging stack keeps every row, as in
[rollback.md](rollback.md) path A.

### 3. Cut the release candidate

**Run**
```bash
git switch -c "chore/release-rc" "$SHA"
node scripts/release/cut.mjs rc --dry-run
node scripts/release/cut.mjs rc
make sync-version
make check-version
```

**Check** — the dry run prints the next `X.Y.Z-rc.N` and the commits it counts.
`make check-version` exits 0. Commit `chore(release): X.Y.Z-rc.N`, open the
version PR into `develop`, and write `docs/releases/<version>.fr.md` next to
the English `CHANGELOG.md` section. `product-verifier` checks every claim in
both before the PR merges.

**Abort** — a claim that the code does not back, or a version that is not the
one you expected: fix the notes or pass the version explicitly
(`node scripts/release/cut.mjs 1.2.0-rc.1`). Nothing is tagged yet.

**Data loss** — none.

### 4. Promote to staging and tag the rc

**Run**
```bash
gh pr create --repo "$REPO" --base staging --head develop --title "chore(release): promote X.Y.Z-rc.N to staging" --body-file promotion.md
git tag -a "vX.Y.Z-rc.N" -m "OpenRisk X.Y.Z-rc.N" "$RC_SHA"
git push origin "vX.Y.Z-rc.N"
gh run list --repo "$REPO" --workflow release.yml --limit 1
```

`promotion.md` carries the `staging-verified` proof of stage 2. The owner
merges the PR with a merge commit (D-105). The tag goes on the `develop` commit
the merge brought in (`RC_SHA`), only after the owner's OK, and only if that
commit's tree equals the tip of `staging`
(`git diff --quiet "$RC_SHA" origin/staging`).

**Check** — `release.yml` ends `success` and `gh release view vX.Y.Z-rc.N`
shows a pre-release with its notes and image. `Images` points the `staging`
tag at the same digest as `sha-<RC_SHA>` (`scripts/images/promote.sh` prints
`OK: … is the digest built for …`).

**Abort** — `release.yml` red (its guard refuses a tag that differs from
`VERSION`): the release is not published. Fix on `develop` with a new commit,
then cut `rc.N+1`. A published rc that turns out bad stays published; the next
rc replaces it.

**Data loss** — none.

### 5. Soak for 48 hours (D-088)

**Run**
```bash
curl -fsS http://localhost:8082/api/v1/health
docker compose -f docker-compose.staging.yaml --env-file .env.staging logs --since 48h backend-staging | grep -ciE 'panic|level":"(error|fatal)'
gh issue list --repo "$REPO" --state all --search "label:priority:P0-critical,priority:P1-high created:>=YYYY-MM-DD"
```

`YYYY-MM-DD` is the day the rc was tagged. Prometheus for the staging stack
answers on `http://localhost:9090`.

**Check** — 48 hours after the tag, `/health` is still `UP`, the error count
has an explanation for every line, and no P0 or P1 bug was opened against the
rc.

**Abort** — a P0 or P1 against the rc: no final. Fix it on `develop` and start
again at stage 1 with `rc.N+1`. The soak restarts from that rc's tag.

**Data loss** — none.

### 6. Cut the final and merge to master

**Run**
```bash
git switch -c "chore/release-final" origin/staging
node scripts/release/cut.mjs final --dry-run
node scripts/release/cut.mjs final
make sync-version
gh pr create --repo "$REPO" --base master --head staging --title "chore(release): X.Y.Z" --body-file final.md
```

The version PR goes into `staging`, then `staging → master`. The owner alone
merges into `master`. After the owner's OK, the final tag `vX.Y.Z` goes on the
release commit, and `release.yml` publishes `ghcr.io/opendefender/openrisk:X.Y.Z`.
Then a PR `staging → develop` brings the tag and `CHANGELOG.md` back.

**Check** — `cut.mjs final` refuses when a `feat`, `fix`, `perf`, `security` or
`revert` commit landed after the rc: then the final would ship something the
soak did not prove. `gh release view vX.Y.Z` shows a release, not a
pre-release.

**Abort** — `cut.mjs final` refuses, or the owner does not merge: no final.
Start again at stage 1 with a new rc.

**Data loss** — none.

### 7. Upgrade an install

**Run**
```bash
kubectl -n "$NS" run pre-upgrade-dump --rm -i --quiet --restart=Never --image=postgres:16-alpine \
  --overrides='{"spec":{"containers":[{"name":"pre-upgrade-dump","image":"postgres:16-alpine","stdin":true,"stdinOnce":true,"command":["pg_dump","--clean","--if-exists","--dbname=$(DATABASE_URL)"],"env":[{"name":"DATABASE_URL","valueFrom":{"secretKeyRef":{"name":"openrisk-secrets","key":"database-url"}}}]}]}}' \
  > "$DUMP_DIR/pre-upgrade-X.Y.Z.sql"
helm -n "$HELM_NS" history "$RELEASE" --max 1
helm -n "$HELM_NS" upgrade "$RELEASE" helm/openrisk --reuse-values --set backend.image.repository=ghcr.io/opendefender/openrisk --set backend.image.tag=X.Y.Z --set frontend.image.repository=ghcr.io/opendefender/openrisk-frontend --set frontend.image.tag="sha-$RC_SHA" --wait --timeout 10m
kubectl -n "$NS" logs deploy/backend | grep -E 'migrations: (already up to date|applied successfully)'
```

Run it from a checkout of the tag `vX.Y.Z`, so `helm/openrisk` is that
release's chart. `release.yml` publishes one versioned image, the backend
(`ghcr.io/opendefender/openrisk:X.Y.Z`); it publishes no versioned frontend
image, so the frontend runs the image that soaked, `sha-<RC_SHA>` from
`Images` (#1623). `NS`, `HELM_NS` and `RELEASE` are as in
[rollback.md](rollback.md). A Compose install upgrades as in
`docs/SELF_HOSTING.md` "Upgrade", which runs `./scripts/backup.sh` first.

**Check** — the dump ends with `-- PostgreSQL database dump complete`; write
down the revision `helm history` printed: it is the `REV_N` a rollback goes
back to. After the upgrade, the log shows the migrations applied and
`/api/v1/health` answers `UP`.

**Abort** — the backend does not become Ready, or users report a regression:
[rollback.md](rollback.md). The pre-upgrade dump is the one its path C needs.

**Data loss** — none. The dump holds every tenant's data: store it as a
backup, never in the repository or a ticket.
