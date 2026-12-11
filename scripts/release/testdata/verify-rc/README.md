# Recorded API payloads for verify-rc.test.mjs

Responses of the GitHub REST API to the exact paths `verify-rc.mjs` requests, recorded with
`gh api` on 2026-12-10 and keyed by path. Each file is one commit of opendefender/OpenRisk:

| File | Commit | What it shows |
|---|---|---|
| `b54cdd92.json` | `b54cdd9295d9a3b10e00d5b1cd2eb667fcdaafa7` | develop head; its merge-queue runs were green, the nightly cross-browser and conditional jobs skipped, no selfhost or helm run |
| `dd54989f.json` | `dd54989fd8445ea600341e88a34bee244b038001` | a merge-queue commit whose `Frontend Design Tokens` job failed |

Only bulky fields the verifier never reads were dropped: `repository`, `head_repository`,
`head_commit`, `actor`, `triggering_actor` and `referenced_workflows` from workflow runs,
`steps` from jobs. Every other field is as GitHub returned it.

No commit of the repository carries a commit status yet (`commits/<sha>/statuses` returns an
empty list for both), so the tests add the `staging-verified` status of D-100 to that recorded
list in the shape GitHub documents. That entry, and the extra runs some tests derive from the
recorded ones to model a re-run or a later pull-request run, are the only synthetic data.
