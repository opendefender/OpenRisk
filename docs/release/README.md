# Release documents

Everything the owner needs to approve a release (`staging → master`, D-101) and everything the
person on call needs if it goes wrong, on one page (#233, #1714). Each entry says what the
document is for; the document itself is the reference.

## Before the merge

| Document | Use it to |
|---|---|
| [`release/gates.yaml`](../../release/gates.yaml) | See the source list of test families a candidate must pass, the job behind each one and its honest status (#1612). |
| [`GATES.md`](GATES.md) | Read the same list as a table. Generated from the manifest; CI fails when they disagree. |
| [`CHECKLIST.md`](CHECKLIST.md) | Work through the owner's checklist for the exact commit being released, and attach its output to the release PR. |
| [`release/exceptions/README.md`](../../release/exceptions/README.md) | Excuse a gate that is not green: the file format, the named approver, the 14-day limit and the tracking issue (#1613). |
| [`DEMO_DATA_POLICY.md`](DEMO_DATA_POLICY.md) | Check that no production profile turns on demonstration data, and what the policy does not cover (#1615). |

The verifier reads the gates and the exceptions for one commit and prints PASS, EXCUSED or FAIL
per required gate. It takes the full 40-character SHA; [`CHECKLIST.md`](CHECKLIST.md) §1 gives
the exact commands and how to read the output:

```bash
node scripts/release/verify-rc.mjs <sha> --ref origin/develop
```

Source: [`scripts/release/verify-rc.mjs`](../../scripts/release/verify-rc.mjs). It has not yet
been run on a real `staging` candidate, and no tool sets the `staging-verified` status yet
(#1246, #1255), so that gate fails until it is excused.

## During and after the rollout

| Runbook | Use it when |
|---|---|
| [`staged-rollout.md`](../runbooks/staged-rollout.md) | Moving a change from `develop` to an install, and deciding where to stop. |
| [`incident-response.md`](../runbooks/incident-response.md) | An install is down, wrong, or exposed, and you are on call. |
| [`rollback.md`](../runbooks/rollback.md) | Release N+1 is live and must go back to N. |

Steps 1 to 7 of `rollback.md` are rehearsed by
[`.github/workflows/rollback-rehearsal.yml`](../../.github/workflows/rollback-rehearsal.yml) on a
throwaway kind cluster. Step 8, the autoscaled case of step 6, path C (restoring the
pre-upgrade dump) and the Compose install are written but not rehearsed: `rollback.md` claims
only steps 1 to 7 and states the other limits where they apply. The runbooks' paths, `make`
targets and step structure are checked in CI (`ci.yml` › Runbook references) by
`scripts/release/check-runbooks.mjs`.
