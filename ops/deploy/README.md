# Pull deployer — dev and staging on the owner's machine

ADR 0009 D4, #1246. Nothing listens on the machine and no runner runs there. A systemd user
timer calls `pull-deploy.sh`. The script reads where an image tag points in GHCR and, if that
is not what runs, pulls it and restarts that stack only.

| Environment | Image tag | Compose project | Compose file | Backend · frontend services |
|---|---|---|---|---|
| `dev` | `develop` | `openrisk-dev` | `docker-compose.yaml` | `backend` · `frontend` |
| `staging` | `staging` | `openrisk-staging` | `docker-compose.staging.yaml` | `backend-staging` · `frontend-staging` |

The tags are moved by `.github/workflows/images.yml` (#1245): `develop` after each build,
`staging` on a promotion. Both point at the `sha-<commit>` digest built once on `develop`.

## Install

```sh
ops/deploy/install.sh            # dev and staging; or: install.sh dev
```

It copies the script to `~/.local/libexec/openrisk-deploy/`, the units to
`~/.config/systemd/user/`, writes `~/.config/openrisk-deploy/deploy.conf` if there is none,
and enables `openrisk-deploy@<env>.timer`. A second run changes nothing.

Then:

1. Point `deploy.conf` at each stack's env file (`OPENRISK_DEPLOY_DEV_ENV_FILE`,
   `OPENRISK_DEPLOY_STAGING_ENV_FILE`). These are the `.env` and `.env.staging` you already use.
2. The packages are private, so the script needs a token. Create a **classic** token with
   exactly `read:packages` and, for the deployment statuses, `repo_deployment` (D-142). Save
   it as `~/.config/openrisk-deploy/token`, mode 600. The script refuses a token with any
   other scope. With `read:packages` alone it deploys and posts no status. With no token file
   it pulls anonymously.
3. Timers stop at logout unless lingering is on: `loginctl enable-linger $USER`.

## Use

```sh
pull-deploy.sh deploy   dev               # what the timer runs every 5 minutes
pull-deploy.sh deploy   staging <sha>     # a given commit's sha- images; lifts a hold
pull-deploy.sh rollback dev               # back to the deployment before this one
pull-deploy.sh status   dev
journalctl --user -u openrisk-deploy@dev  # every run, never a token or an env file value
```

On a switch the script:

1. resolves the backend and frontend images of the tag, by digest, and checks that both carry
   the same commit label. If they don't, a promotion is half done and it waits for the next run;
2. refuses the commit unless it is on the `develop` (dev) or `staging` (staging) branch, fetched
   at that moment. The label is only as trustworthy as whoever moved the tag. The branch is
   protected, so the compose file that runs has been reviewed. A commit from another branch or
   a fork has not. A force-moved branch is refused the same way. The timer also refuses a tag
   that moved back to an ancestor of the running commit; `deploy <env> <sha>` goes back on
   purpose;
3. pulls both by digest, checks out that commit's compose file into
   `~/.local/share/openrisk-deploy/<env>/src`, and runs `docker compose up -d`. Each call names
   that environment's project, compose file and env file, so the other stack is never touched;
4. waits for `/api/v1/health` to answer `UP` with that exact commit
   (`OPENRISK_DEPLOY_HEALTH_TIMEOUT`, default 180 s);
5. runs the smoke check. Until #1255's suite exists, it checks that the frontend serves the app
   and that its `/api` proxy reaches the backend. `OPENRISK_DEPLOY_SMOKE_CMD` replaces it and
   runs with `OPENRISK_BASE_URL` set.

If the health check or the smoke check fails, the script returns to the previous deployment on
its own. It then writes `~/.local/state/openrisk-deploy/<env>/failures/<time>-<sha>.json`
(for #1254) and posts a `failure` deployment status. The failed commit is **held**: the timer
leaves it alone until the tag moves to another commit. A manual `rollback` holds the commit it
leaves, for the same reason. `deploy <env> <sha>` lifts the hold.

A failure before the stack is touched (a pull, a fetch, an env file that compose rejects) changes
nothing and holds nothing: the next run tries again. A commit whose own compose file lacks the
two services is held without touching the stack.

The first deployment has nothing to roll back to. If it fails, the stack stays on the failed
images and the failure is recorded. When a rollback fails too, automatic or manual, the script
writes `suspect`: the state files no longer prove what runs. `status` shows it, and the next
successful deploy or rollback clears it.

`current` is the last deployment this script made. If you run `docker compose` on the same
project by hand, `status` and `rollback` do not know about it.

## Files

- `~/.local/state/openrisk-deploy/<env>/`: `current`, `previous` (commit and both digests),
  `held`, `suspect`, `failures/`, `images.override.yaml` (the image overlay of the running deployment),
  `lock`.
- `~/.config/openrisk-deploy/`: `deploy.conf` and `token` (both must be yours and mode 600, or
  the script refuses to run), and `docker/`, the deployer's own registry login.

## Test

```sh
ops/deploy/pull-deploy.test.sh   # stubs docker, curl, git and systemctl; runs in CI
```
