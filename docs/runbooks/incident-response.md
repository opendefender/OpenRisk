# Runbook — Incident response

<!-- runbook-steps -->

What the person on call does when an OpenRisk install is down, wrong, or
exposed: the first 30 minutes, who is told, and the branch to take when one
tenant may have seen another tenant's data. It follows the structure of
ISO/IEC 27001:2022 controls A.5.24 to A.5.26 (plan, assess, respond). It is
not a claim that any install is certified.

It relies on nothing outside the repository: `kubectl`, `helm`, `gh` and
`curl`, as the other runbooks. There is no paging service (a new one would be
a D-089 decision); the on-call person is reached the way the install's owner
decided.

## Roles

| Role | Who | Decides |
|---|---|---|
| Incident lead | Whoever is on call, or whoever saw the problem first until they hand over | Severity, the steps below, when to escalate |
| Decision owner | The owner of the install. For this repository's releases and for security reports on its code: the repository owner | Resuming service after a containment, a rollback that loses data (path C), what customers are told |
| Customer notice owner | The decision owner, unless they name someone else in the incident log | Sends the notice the decision owner approved. The legal wording and any regulatory deadline come from legal counsel, not from this runbook |

## Severity

| Level | When | Label on the follow-up issue | First response |
|---|---|---|---|
| SEV1 | One tenant can read or change another tenant's data, or secrets leaked, or the install is down for everyone. A cross-tenant flaw is always SEV1, whatever its score (`SECURITY.md`) | `priority:P0-critical` | Now, day or night |
| SEV2 | A main flow is broken for every tenant (sign-in, risks, evidence upload) or data is wrong | `priority:P1-high` | Within the hour |
| SEV3 | A secondary feature is broken, or one tenant is affected | `priority:P2-medium` | Next working day |
| SEV4 | Cosmetic, or a workaround is easy | `priority:P3-low` | Through the backlog |

When unsure between two levels, take the higher one. Lowering it later costs
nothing.

Set once, as in [rollback.md](rollback.md):

```bash
export HELM_NS=default
export NS=openrisk
export RELEASE=openrisk
export REPO=opendefender/OpenRisk
```

## The first 30 minutes

### 1. Start the incident log (minute 0)

**Run**
```bash
umask 077
export INCIDENT="incident-$(date -u +%Y%m%dT%H%MZ)"
mkdir -p -m 700 "$HOME/$INCIDENT"
echo "$(date -u +%FT%TZ) opened by $USER: <what was seen, by whom>" | tee -a "$HOME/$INCIDENT/log.txt"
```

Every later action gets one line in this log, with its UTC time. The folder
is yours alone (`umask 077`) and outside the repository: it will hold logs and
perhaps a dump with every tenant's data.

**Check** — `cat "$HOME/$INCIDENT/log.txt"` shows the first line.

**Data loss** — none.

### 2. Look before touching (minutes 0 to 10)

**Run**
```bash
curl -fsS "$OPENRISK_URL/api/v1/health"
kubectl -n "$NS" get pods -o wide
kubectl -n "$NS" get events --sort-by=.lastTimestamp | tail -30
helm -n "$HELM_NS" history "$RELEASE" --max 5
kubectl -n "$NS" logs deploy/backend --since=1h --tail=200
```

`OPENRISK_URL` is the install's address, for example
`https://openrisk.example.com`.

**Check** — you can say which of these it is, and you write it in the log:
the install is down (pods not Ready, `/health` fails); a release changed
something (`helm history` shows a revision in the last hours); or one feature
misbehaves. Set the severity from the table above.

If the problem started with a release, the answer is usually
[rollback.md](rollback.md). If it may expose one tenant's data to another,
go now to the [tenant-isolation branch](#tenant-isolation-breach) below.

**Data loss** — none, read only.

### 3. Keep the evidence (minutes 10 to 15)

**Run**
```bash
kubectl -n "$NS" logs -l app=openrisk-backend --all-containers --prefix --since=24h --tail=-1 --max-log-requests=50 > "$HOME/$INCIDENT/backend.log"
kubectl -n "$NS" logs -l app=openrisk-frontend --all-containers --prefix --since=24h --tail=-1 --max-log-requests=50 > "$HOME/$INCIDENT/frontend.log"
kubectl -n "$NS" get events --sort-by=.lastTimestamp > "$HOME/$INCIDENT/events.txt"
helm -n "$HELM_NS" history "$RELEASE" > "$HOME/$INCIDENT/helm-history.txt"
```

Do this before a restart, a rollback or a scale-down: a pod that is replaced
takes its log with it. The label selector reads every replica, each line
prefixed with its pod; `--tail=-1` is required, because with a selector
`kubectl logs` keeps only the last 10 lines of each container by default. Older lines, or those of a container that restarted
(`--previous`), come only from a log store such as Loki, if the install runs
one. The audit trail (`audit_events`) is kept by the database: trigger 0055
refuses to update or delete its rows unless the `openrisk.audit_maintenance`
switch is set. Never set it during an incident.

**Check** — the four files exist and `backend.log` is not empty.

**Data loss** — none. The logs may contain e-mail addresses and tenant names:
they stay in the incident folder.

### 4. Mitigate (minutes 15 to 25)

**Run**
```bash
helm -n "$HELM_NS" history "$RELEASE" --max 2
```

Then one of:

- a release caused it: follow [rollback.md](rollback.md) from step 1;
- a pod is stuck: `kubectl -n "$NS" rollout restart deploy/backend`, after
  step 3;
- a tenant-isolation exposure: the [branch below](#tenant-isolation-breach);
- none of these: keep the install up, and escalate to the decision owner.

**Check** — `/health` answers `UP` again, or the decision owner knows it does
not and why.

**Data loss** — none for a restart. For a rollback, what
[rollback.md](rollback.md) states at each step.

### 5. Tell the people who need to know (by minute 30)

**Run**
```bash
gh issue create --repo "$REPO" --title "incident: <one line, no tenant name>" --label type:bug --label priority:P1-high --label status:needs-refinement --body-file "$HOME/$INCIDENT/summary.md"
```

Use that command only for an incident that exposes nothing: the issue is
public. For a security incident or anything involving tenant data, nothing
goes into a public issue: report it privately as `SECURITY.md` says (the
repository's Security tab, *Report a vulnerability*, or
security@opendefender.app), and tell the decision owner directly.

Who is told, by severity:

| | Decision owner | Users of the install | Repository maintainers (`SECURITY.md`) |
|---|---|---|---|
| SEV1 | At once | When the decision owner approves the wording | At once, privately, if the flaw is in OpenRisk's code |
| SEV2 | Within the hour | When the cause is known, or after 2 hours | Through an issue, if the flaw is in OpenRisk's code |
| SEV3, SEV4 | Next working day | Through the release notes | Through an issue |

**Check** — the log has one line per person told, with the time and the
channel.

**Data loss** — none.

## Tenant-isolation breach

Take this branch as soon as anything suggests that one tenant read, changed or
received another tenant's data: a screenshot from a customer, a log line with
the wrong `tenant_id`, an export with someone else's rows. It is SEV1.

**First containment action**: the incident lead stops the API at once, without
waiting for anyone (step T1). Stopping is reversible and loses nothing stored.
**Decision owner**: the owner of the install decides when it serves again
(step T5) and what each affected customer is told (step T4).

### T1. Stop the API

**Run**
```bash
kubectl -n "$NS" logs -l app=openrisk-backend --all-containers --prefix --since=24h --tail=-1 --max-log-requests=50 > "$HOME/$INCIDENT/backend-t1.log"
export BACKEND_REPLICAS="$(kubectl -n "$NS" get deploy backend -o jsonpath='{.spec.replicas}')"
echo "$(date -u +%FT%TZ) backend replicas before T1: $BACKEND_REPLICAS" | tee -a "$HOME/$INCIDENT/log.txt"
kubectl -n "$NS" scale deploy/backend --replicas=0
kubectl -n "$NS" wait --for=delete pod -l app=openrisk-backend --timeout=180s
```

The first line keeps the log of every backend pod; it takes seconds, and the
scale-down deletes the pods and their logs. It is not optional. It writes
`backend-t1.log`, so it never replaces step 3's `backend.log`.

**Check** — `kubectl -n "$NS" get pods -l app=openrisk-backend` prints
`No resources found`, and `/api/v1/health` no longer answers through the
frontend. `BACKEND_REPLICAS` holds the count to restore in T5, and the log keeps it if
the shell is lost.

**Data loss** — none stored. Every user of every tenant loses access until T5,
and requests in flight fail.

### T2. Preserve the state

**Run**
```bash
kubectl -n "$NS" run incident-dump --rm -i --quiet --restart=Never --image=postgres:16-alpine \
  --overrides='{"spec":{"containers":[{"name":"incident-dump","image":"postgres:16-alpine","stdin":true,"stdinOnce":true,"command":["pg_dump","--dbname=$(DATABASE_URL)"],"env":[{"name":"DATABASE_URL","valueFrom":{"secretKeyRef":{"name":"openrisk-secrets","key":"database-url"}}}]}]}}' \
  > "$HOME/$INCIDENT/database.sql"
tail -3 "$HOME/$INCIDENT/database.sql"
```

Also keep step 3's files if they are not taken yet. Do not delete, fix or
migrate anything in the database before this dump: the rows as they are now
show who saw what.

**Check** — the dump ends with `-- PostgreSQL database dump complete`. Record
its size and `sha256sum` in the log, and send both at once to the decision
owner by another channel, so the dump can be shown unchanged later. Encrypt
it before it leaves the host.

**Data loss** — none. The dump holds every tenant's data: it is kept as
evidence, encrypted at rest, and handed only to the people the decision owner
names.

### T3. Find the cause and who is affected

**Run**
```bash
helm -n "$HELM_NS" history "$RELEASE" --max 5
grep -c '"tenant_id"' "$HOME/$INCIDENT/backend.log"
```

Then read what reached whom: which endpoint, since which release, which
tenants. The code that decides it is the tenant filter every query carries
(`CLAUDE.md` rule 2); the cross-tenant suite that should have caught the flaw
is `scripts/ci/cross-tenant.sh`. A flaw in the code is reported privately as
`SECURITY.md` says.

**Check** — the log names the release that introduced it, the endpoints, the
list of affected tenants and the time window, or says which of these is still
unknown.

**Data loss** — none, read only.

### T4. Notice to the affected customers

**Run**
```bash
echo "$(date -u +%FT%TZ) notice approved by <decision owner>, sent to <tenants> by <customer notice owner>" | tee -a "$HOME/$INCIDENT/log.txt"
```

The decision owner approves the notice; the customer notice owner sends it.
What it must say, to whom else it goes (a data-protection authority, for
example) and by when are legal questions: ask legal counsel, and do not copy a
deadline from this runbook, because it holds none.

**Check** — every affected tenant has a line in the log.

**Data loss** — none.

### T5. Resume service

**Run**
```bash
kubectl -n "$NS" scale deploy/backend --replicas="$BACKEND_REPLICAS"
kubectl -n "$NS" rollout status deploy/backend --timeout=300s
curl -fsS "$OPENRISK_URL/api/v1/health"
```

Only on the decision owner's word, and only once the exposure is closed: by a
rollback to a release without the flaw ([rollback.md](rollback.md)), or by a
fixed release rolled out as in [staged-rollout.md](staged-rollout.md).
`BACKEND_REPLICAS` is the count T1 exported; in a new shell, read it from the
log.

**Check** — the rollout ends with `successfully rolled out`, `/health` answers
`UP`, and the decision owner's OK is in the log with its time.

**Data loss** — none.

## After the incident

### 6. Review it

**Run**
```bash
gh issue list --repo "$REPO" --search "incident in:title" --state all --limit 5
```

Within five working days of a SEV1 or SEV2, the incident lead writes the
review: timeline from the log, cause, what worked, what did not, and one issue
per change to make, each with the three labels. Changes to this runbook are
among them.

OpenRisk can hold that review itself: under **Incidents**, open the incident
and choose **Post-mortem**, next to **War Room**. The product requires a
published post-mortem before it lets a `critical` incident be closed. Record
the review there only when the install is healthy again, and never paste
tenant data from the other tenants into it.

**Check** — the review exists, and each follow-up issue is linked from it.

**Data loss** — none.
