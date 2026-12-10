# Release gates

<!-- Generated from release/gates.yaml by `node scripts/release/check-gates-manifest.mjs --write`.
     Do not edit by hand: CI fails when this file and the manifest disagree. -->

The test families a release candidate must have passed before `staging` is merged into
`master` (#233), and where each one runs. The source is [`release/gates.yaml`](../../release/gates.yaml);
CI checks that every workflow job it names exists (#1612).

- **enforced**: a listed job runs on every pull request or merge-queue run, with no job-level condition, and fails it.
- **partial**: something runs, but not on every change or not over the whole family. The issue closes the gap.
- **missing**: nothing runs. The issue builds it.
- **advisory**: the job runs but does not fail on a finding (or has job-level `continue-on-error`).
- **conditional**: a job-level `if:` keeps the job off some runs (for example the merge queue or pull requests).

`enforced` says a blocking job exists and runs on pull requests. It does not say the job is a required
check of the branch ruleset, nor that it was green on a given commit: the release candidate verifier reads that (#1613).

3 enforced · 8 partial · 0 missing, of 11 families.

| Family | Required | Status | Checks (workflow › job) | Owner issue | Note |
|---|---|---|---|---|---|
| Unit tests (`unit`) | yes | **enforced** | `ci.yml` › `backend-unit-tests`<br>`ci.yml` › `frontend-unit-tests` | — | go test -race over ./... with a 44.0% coverage floor; frontend unit suite. Both are needs of CI Status. |
| Integration tests (`integration`) | yes | **enforced** | `ci.yml` › `backend-integration-tests` | — | go test -tags=integration on Postgres 16 and Redis, schema built by one server boot. A need of CI Status. |
| API contract (`api-contract`) | yes | **partial** | `ci.yml` › `frontend-typecheck` | #239 | docs/openapi.yaml is linted and the generated client types must match it. Nothing checks that the running server answers what the spec says. |
| End-to-end tests (`e2e`) | yes | **partial** | `e2e.yml` › `e2e`<br>`e2e.yml` › `e2e-crossbrowser` (conditional) | #664 | Pull requests run only the specs in tests/e2e/pr-gate.txt (4 files on 2026-12-10). The full suite and Firefox/WebKit run nightly, on schedule only. |
| Accessibility (`accessibility`) | yes | **partial** | `ci.yml` › `frontend-design-system` | #232 | Pull requests run contrast checks and axe on the design-system gallery and overlays. tests/e2e/a11y.spec.ts (axe on app screens) is not in pr-gate.txt and runs nightly only. |
| Security (`security`) | yes | **partial** | `ci.yml` › `backend-lint`<br>`security-scanning.yml` › `secret-scan`<br>`dependency-gate.yml` › `gate`<br>`security.yml` › `asvs-register` (conditional)<br>`security-scanning.yml` › `sast` (advisory)<br>`dast.yml` › `zap-baseline` (advisory) | #988 | Go only: gosec runs blocking inside golangci-lint (Backend Lint); the SARIF upload runs it with -no-fail. No static scan of the frontend, Dockerfiles or workflows (Semgrep, #988). Secret Detection fails on verified secrets only (#1618). DAST is passive, push and nightly only (D-082). No manual penetration test. |
| Performance (`performance`) | yes | **partial** | `ci.yml` › `frontend-design-system`<br>`ci.yml` › `build-frontend` | #231 | Only the frontend bundle budget is gated. No API latency, query-plan or data-volume test runs in CI. |
| Multi-tenant isolation (`multi-tenant`) | yes | **enforced** | `ci.yml` › `cross-tenant-suite`<br>`security.yml` › `tenant-isolation` | — | Two tenants on the booted binary over Postgres, probing the routes that take an id (extended by #1521), plus the isolation decision gate on every parameterised route. |
| Database migrations (`migration`) | yes | **partial** | `ci.yml` › `backend-unit-tests`<br>`ci.yml` › `backend-integration-tests`<br>`selfhost-install.yml` › `clean-vm-install` | #1617 | The chain test and every boot apply the migrations to an empty database. Nothing upgrades a database holding the previous release's data. |
| Backup and restore (`backup-restore`) | yes | **partial** | `selfhost-install.yml` › `clean-vm-install` | #320 | One backup.sh then restore.sh round trip with a /health check, on the compose install only. Runs monthly and on pull requests that touch the install surface. |
| Smoke tests (`smoke`) | yes | **partial** | `selfhost-install.yml` › `clean-vm-install`<br>`helm-kind.yml` › `install` | #1255 | Install-time checks only: the stack comes up, migrations ran, /health answers. Both run on path-filtered pull requests. No smoke suite runs against a deployed stack. |
