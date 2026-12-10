# Release checklist — `staging → master`

The owner merges `staging` into `master` (D-101). Before merging, the owner works through this
list for the exact commit being released and attaches the output to the release PR (#233, #1613).
Nothing here runs on its own and nothing here blocks the merge by itself: the list is the
owner's record of what was checked.

## 1. Automated gates — `verify-rc.mjs`

From an up-to-date checkout of `develop` (the manifest and the exceptions are read from the
checkout, the check results from GitHub), with `gh` logged in:

```bash
SHA=$(git rev-parse origin/staging)
node scripts/release/verify-rc.mjs "$SHA"
echo "exit=$?"
```

- One line per required gate: the eleven families of [`release/gates.yaml`](../../release/gates.yaml)
  marked `required: true` ([table](GATES.md)), plus `staging-verified`, the commit status of the
  local proof on the staging stack (D-100).
- **PASS**: every non-advisory workflow job listed for the family has a successful job on this
  commit (latest attempt; the newest run in which the job ran decides; skipped does not count).
- **EXCUSED**: not green, but covered by a valid, unexpired exception in
  [`release/exceptions/`](../../release/exceptions/README.md). The line names the approver, the
  expiry and the follow-up issue.
- **FAIL**: not green and not excused. An expired or malformed exception is listed with the reason.
- Exit `0`: every gate is PASS or EXCUSED. Exit `1`: at least one FAIL. Exit `2`: usage or API error.

A gate whose jobs run only on a schedule or on path-filtered pull requests (see the notes in
[GATES.md](GATES.md)) usually has no run on the candidate. Either run its workflow on the
candidate, or file an exception with a reason, an approver, an expiry of at most 14 days and the
issue that closes the gap.

- [ ] `verify-rc.mjs` exits `0` on the `staging` SHA
- [ ] Its full output is pasted into the release PR
- [ ] Every EXCUSED gate's follow-up issue is open and on a milestone

## 2. Manual live proof — LAUNCH_PLAN_2026 §6

Checked by hand on the deployed stack. Record for each: the command, its output, the
environment and the date.

- [ ] **`/metrics`** — the Prometheus endpoint answers with metrics
      (`curl -fsS https://<host>/metrics | head`). The route is served by
      `backend/cmd/server/main.go`.
- [ ] **`/ready` + `/deep`** — **does not exist yet**: the backend serves `/api/v1/health` only.
      Until #1621 settles it, record the `/api/v1/health` answer
      (`curl -fsS https://<host>/api/v1/health`) and mark this item as not available.
- [ ] **`AUDIT_EXPORT_KEY`** — configured on the deployed stack. The server starts without it (it
      is optional in `backend/cmd/server/production_secrets.go`), so a running stack proves
      nothing. Export the audit trail as an administrator
      (`GET /api/v1/governance/audit-events/export`) and check that its `signature` block carries a
      `value` and a `key_id`, not the reason "AUDIT_EXPORT_KEY is not configured on this
      deployment" (`backend/internal/application/governance/audit_chain_usecases.go`). Record the
      key id, never the key.
- [ ] **Onboarding canary** — **does not exist yet**: there is no `onboarding-canary.spec.ts` and no
      schedule for one (#1621). Mark this item as not available.

## 3. Merge

- [ ] The release PR carries the `verify-rc.mjs` output and the live-proof record above
- [ ] The FR/EN release notes are in the PR (D-101)
- [ ] The owner merges with a merge commit; the release workflow tags `vX.Y.Z` on the soaked
      `staging` commit (D-101)
