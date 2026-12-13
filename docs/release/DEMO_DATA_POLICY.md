# Demonstration data policy

Issue #1615 · parent #233 (release gates) · enforced by `scripts/release/check-demo-profiles.mjs`

A customer who finds invented risks in a production workspace stops trusting every figure on the
platform. A demo workspace taken for real data can end up in an audit file. This policy says where
demonstration data may exist, how it is labelled, and what stops it reaching a production install.

## What counts as demonstration data

The only demonstration dataset is `dev/fixtures/demo.json`. One piece of code loads it:
`backend/internal/infrastructure/demoseed/demoseed.go`, and only when the backend starts with
`DEMO_MODE=true` (exactly `true`, case-insensitive; `1`, `yes` or `on` leave it off).

The development and end-to-end datasets (`dev/fixtures/dev-dataset.json`,
`dev/fixtures/e2e-dataset.json`) are not demonstration data in this sense. `scripts/seed-dev.mjs` and
`scripts/seed-e2e.mjs` load them through the public API, on a developer machine or in CI.
`seed-dev.mjs` refuses any API that is not on loopback unless `SEED_DEV_ALLOW_REMOTE=true`. They do
not turn the banner on. They are covered here only by the rule that they never target a customer
install.

## Where it is allowed

| Environment | Demo data | How it is set | Profile |
|---|---|---|---|
| Developer machine | Allowed | `DEMO_MODE=true` in the shell that starts the backend; `docker-compose.yaml` does not set it | `docker-compose.yaml` |
| CI (unit, integration, e2e) | Allowed, test fixtures only | per job; the e2e banner check is `frontend/e2e/empty-states.spec.ts` | `.github/workflows/` |
| Staging | Allowed, off by default | set in neither staging profile today; turning it on is a reviewed change to one of them | `docker-compose.staging.yaml`, `helm/values-staging.yaml` |
| Public demo | Allowed, and the banner must show | not hosted yet (out of scope of #1615) | none |
| Hosted production (customer tenants) | **Forbidden** | must stay absent or `false` | `helm/values-prod.yaml` |
| Helm chart defaults (what a self-hosted Kubernetes install inherits) | **Forbidden** | must stay absent or `false` | `helm/openrisk/values.yaml` |
| Self-hosted Docker Compose install | **Forbidden** | must stay absent or `false` | `deploy/selfhost/docker-compose.yml` |

"Forbidden" also rules out handing the switch to the install's environment: a compose
interpolation such as `DEMO_MODE: ${DEMO_MODE:-false}`, a compose pass-through (`- DEMO_MODE`,
or `DEMO_MODE:` with no value), a compose `env_file:`, or a Kubernetes `valueFrom` fails the check,
as does any line naming `DEMO_MODE` in a shape the check cannot read. In a production profile the
value is written out as `false`, or the variable is left out.

## How it is labelled

- `GET /api/v1/health` returns `demo_mode`, computed by `demoseed.Enabled` and wired in
  `backend/cmd/server/main.go` (`healthHandler(..., demoseed.Enabled, ...)`, handler in
  `backend/cmd/server/health_wiring.go`).
- The frontend reads that flag and shows `frontend/src/shared/DemoBanner.tsx` at the top of every
  page. The banner cannot be dismissed. It is driven by the backend, not by a frontend build flag,
  so the two cannot disagree.
- Seeded assets carry `source = 'DEMO'`.
- Everything the seeder writes goes to one tenant: the default organisation of the initial
  administrator `admin@opendefender.io` (`InitialAdminEmail` in
  `backend/internal/handler/seed_admin.go`). If that user or its default organisation is missing,
  `main.go` logs it and seeds nothing. It writes in a single transaction and does nothing if that
  tenant already holds an asset; data in other tenants does not stop it.

## How it is reset

There is no in-app reset. To start a demo again from a clean state:

1. Stop the stack and drop its database. With the development stack that means removing its
   volumes (`docker compose -f docker-compose.yaml down -v`). Elsewhere, drop and recreate the database.
2. Start the backend with `DEMO_MODE=true`. On an empty database the boot creates the initial
   administrator (`handler.SeedAdminUser`), then the seeder fills that administrator's default
   organisation from `dev/fixtures/demo.json`, or logs why it skipped.

A database that has been seeded is never reused with `DEMO_MODE` off: see the limitations below.

## What enforces it

| Rule | Check | Where it runs |
|---|---|---|
| Production profiles and chart templates leave `DEMO_MODE` off | `scripts/release/check-demo-profiles.mjs`, tests in `scripts/release/check-demo-profiles.test.mjs` (each shape that could turn it on must fail, CRLF, flow style and pass-through included) | `ci.yml` › Backend Lint & Format, every pull request |
| No image copies `dev/` or the fixtures; the backend build context denies everything but `backend/` and `migrations/` | same script, over every `Dockerfile*` in the repository (continuations, JSON form, globs and heredocs read) and `backend/Dockerfile.dockerignore` | same |
| No Go file embeds a demo fixture | same script: no `//go:embed` under `backend/` names `fixtures` or `demo`, and no `demo*.json` sits inside `backend/` | same |
| The seeder writes nothing unless `DEMO_MODE` is exactly `true`, and only into the tenant it is given | `backend/internal/infrastructure/demoseed/demoseed_test.go` (`TestSeed_Unauthorized`, `TestSeed_Success`, `TestEnabled_OnlyLiteralTrue`) | `ci.yml` › Backend Unit Tests |
| `/health` reports `demo_mode` true with `DEMO_MODE=true`, false when unset | `backend/cmd/server/health_wiring_test.go` (`TestHealthHandler_DemoModeOn`, `TestHealthHandler_DemoModeUnset`, `TestHealthHandler_DemoModeOnlyLiteralTrue`) | same |
| No frontend module holds fabricated data | `frontend/eslint-rules/no-mock-data.js`, `frontend/src/__tests__/deceptive-ui.test.ts` | frontend lint and unit tests |

The fixtures are therefore not in the production binary, and this is checked, not just stated: the
backend has no `//go:embed` of them and no image copies them. The comment in `main.go` is not the
proof; the script is.

## Known limitations

- **The flag is per instance, not per tenant.** `demo_mode` comes from the process environment, so
  on an instance started with `DEMO_MODE=true` every tenant sees the banner, including tenants the
  seeder never touched. No column marks a tenant as a demo. This errs on the side of over-labelling,
  never under-labelling.
- **Turning `DEMO_MODE` off does not remove seeded data.** Restart a seeded database without the
  flag and the demo rows stay, with no banner. Only the assets keep a mark (`source = 'DEMO'`);
  risks are stored with `source = 'import'`. The reset procedure above, dropping the database, is
  the only supported way out of a demo. Tracked by #1655.
- **What the check cannot see.** It reads the three profiles and the chart templates of this
  repository line by line, failing closed on any `DEMO_MODE` it cannot prove is `false`. It does not
  render the chart, and it cannot see `helm --set backend.env.DEMO_MODE=true` or an operator's own
  environment or `.env`. It matches the literal token, so a key spelled with a YAML escape
  (`"DEMO_\u004DODE"`) is left to the pull request's human review. It looks for
  `//go:embed` lines naming `fixtures` or `demo` and for a
  `demo*.json` file inside `backend/`; Go cannot embed `dev/fixtures/` from the backend module.
- **The backend does not refuse `DEMO_MODE=true` at runtime in production.** The enforcement is the
  profile check above, on the profiles this repository ships. An operator who sets the variable by
  hand on their own install is not stopped by the binary, and the seeder then fills the real initial
  administrator's organisation, if it holds no asset yet.
- **Docker images seed nothing.** Because no image carries `dev/fixtures/demo.json`, a container
  started with `DEMO_MODE=true` shows the banner but finds no fixture unless `DEMO_FIXTURES_DIR`
  points at a mounted copy (#1202).

## Release checklist

Before a release candidate is cut:

1. `node scripts/release/check-demo-profiles.mjs` passes on the candidate commit (it runs in CI on
   every pull request).
2. No profile added since the last release enables demo data. A new production profile is added to
   `PRODUCTION_PROFILES` in the script and to the table above in the same pull request.
