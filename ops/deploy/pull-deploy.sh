#!/usr/bin/env bash
# Pull deployer for the dev and staging stacks on the owner's machine (#1246,
# ADR 0009 D4). Nothing listens and no runner runs here: a systemd user timer
# calls this script, which reads where a branch tag points in GHCR and, if
# that is not what runs, pulls it and restarts that stack only.
#
#   pull-deploy.sh deploy   <dev|staging> [<40-hex sha>]
#   pull-deploy.sh rollback <dev|staging>
#   pull-deploy.sh status   <dev|staging>
#
# deploy    Resolves the `develop` (dev) or `staging` (staging) image tag, or the
#           sha-<sha> images when a sha is given, and switches the stack to them
#           by digest. Then it waits for /api/v1/health to report that commit
#           and runs the smoke check. On failure it returns to the previous
#           deployment on its own and records the failure.
#           A commit that failed, or that was rolled back by hand, is held: the
#           timer does not retry it until the tag moves to another commit.
#           Giving its sha explicitly lifts the hold.
# rollback  Returns to the deployment that ran before the current one, in one
#           command, and holds the commit it leaves.
# status    Prints what runs, what ran before and what is held.
#
# Each environment is one Compose project (openrisk-dev, openrisk-staging,
# #1243). Every docker compose call names its project, its file and its env
# file explicitly, so a run for one environment never touches the other.
#
# Configuration: environment variables, else
# ${XDG_CONFIG_HOME:-~/.config}/openrisk-deploy/deploy.conf (KEY=VALUE lines,
# read as data, never sourced). See ops/deploy/README.md.
#
# Secrets: the GHCR token is read from a 0600 file and handed to docker and
# curl on stdin, never on a command line. Nothing here prints it, nor the
# contents of the env files.
set -euo pipefail
umask 077

readonly PROG="pull-deploy"

log() { printf '%s[%s] %s\n' "$PROG" "${ENV_NAME:-}" "$*"; }
err() { printf '%s[%s] error: %s\n' "$PROG" "${ENV_NAME:-}" "$*" >&2; }
die() { err "$*"; exit 1; }
usage() {
  echo "usage: $0 deploy <dev|staging> [<40-hex sha>] | rollback <dev|staging> | status <dev|staging>" >&2
  exit 2
}

# --- configuration ---------------------------------------------------------

CONF_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/openrisk-deploy"

# A file that holds a secret or names a command: ours, and no one else's.
private_file() { # <path>
  local owner mode
  read -r owner mode < <(stat -c '%U %a' "$1")
  [ "$owner" = "$(id -un)" ] || die "$1 belongs to ${owner}, not $(id -un)"
  [ "$mode" = 600 ] || [ "$mode" = 400 ] || die "$1 is mode ${mode}; make it 600"
}

# Reads OPENRISK_DEPLOY_* keys from deploy.conf. A variable already set in
# the environment wins. Values are literal: no expansion, no command.
load_conf() {
  local file="${OPENRISK_DEPLOY_CONF:-$CONF_DIR/deploy.conf}" line key value
  [ -f "$file" ] || return 0
  # It can name a command (OPENRISK_DEPLOY_SMOKE_CMD) and where the token goes.
  private_file "$file"
  while IFS= read -r line || [ -n "$line" ]; do
    line="${line#"${line%%[![:space:]]*}"}"
    case "$line" in ''|'#'*) continue ;; esac
    [[ "$line" =~ ^(OPENRISK_DEPLOY_[A-Z0-9_]+)=(.*)$ ]] || { err "ignored line in ${file}: not KEY=VALUE"; continue; }
    key="${BASH_REMATCH[1]}" value="${BASH_REMATCH[2]}"
    if [[ "$value" =~ ^\"(.*)\"$ || "$value" =~ ^\'(.*)\'$ ]]; then value="${BASH_REMATCH[1]}"; fi
    [ -n "${!key+x}" ] || printf -v "$key" '%s' "$value"
  done < "$file"
}

setup() {
  local env="$1"
  load_conf
  REPO="${OPENRISK_DEPLOY_REPO:-opendefender/OpenRisk}"
  IMAGE_PREFIX="${OPENRISK_DEPLOY_IMAGE_PREFIX:-ghcr.io/${REPO,,}}"
  GIT_URL="${OPENRISK_DEPLOY_GIT_URL:-https://github.com/${REPO}.git}"
  GITHUB_API="${OPENRISK_DEPLOY_GITHUB_API:-https://api.github.com}"
  [[ "$GITHUB_API" == https://* ]] || die "OPENRISK_DEPLOY_GITHUB_API must be https: it receives the token"
  TOKEN_FILE="${OPENRISK_DEPLOY_TOKEN_FILE:-$CONF_DIR/token}"
  REGISTRY_USER="${OPENRISK_DEPLOY_REGISTRY_USER:-openrisk-deploy}"
  HEALTH_TIMEOUT="${OPENRISK_DEPLOY_HEALTH_TIMEOUT:-180}"
  SMOKE_CMD="${OPENRISK_DEPLOY_SMOKE_CMD:-}"
  local state_root="${OPENRISK_DEPLOY_STATE_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/openrisk-deploy}"
  local data_root="${OPENRISK_DEPLOY_DATA_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/openrisk-deploy}"

  case "$env" in
    dev)
      TAG=develop BRANCH=develop PROJECT=openrisk-dev COMPOSE_FILE_NAME=docker-compose.yaml
      SVC_BACKEND=backend SVC_FRONTEND=frontend
      ENV_FILE="${OPENRISK_DEPLOY_DEV_ENV_FILE:-$CONF_DIR/dev.env}" ;;
    staging)
      TAG=staging BRANCH=staging PROJECT=openrisk-staging COMPOSE_FILE_NAME=docker-compose.staging.yaml
      SVC_BACKEND=backend-staging SVC_FRONTEND=frontend-staging
      ENV_FILE="${OPENRISK_DEPLOY_STAGING_ENV_FILE:-$CONF_DIR/staging.env}" ;;
    *) usage ;;
  esac
  ENV_NAME="$env"
  STATE="${state_root}/${env}"
  SRC="${data_root}/${env}/src"
  mkdir -p "$STATE/failures" "$(dirname "$SRC")"
}

# --- docker, kept apart from the owner's own docker login ------------------

# The registry login lives in a docker config of its own, so it neither reads
# nor writes the owner's ~/.docker/config.json and its credential store. The
# daemon is the one of the owner's current context (Docker Desktop on Linux
# uses its own socket), unless OPENRISK_DEPLOY_DOCKER_HOST says otherwise.
setup_docker() {
  if [ -z "${DOCKER_HOST:-}" ]; then
    DOCKER_HOST="${OPENRISK_DEPLOY_DOCKER_HOST:-$(docker context inspect --format '{{.Endpoints.docker.Host}}' 2>/dev/null || true)}"
    [ -n "$DOCKER_HOST" ] && export DOCKER_HOST
  fi
  export DOCKER_CONFIG="${OPENRISK_DEPLOY_DOCKER_CONFIG:-$CONF_DIR/docker}"
  mkdir -p "$DOCKER_CONFIG"
  [ -f "$DOCKER_CONFIG/config.json" ] || printf '{}\n' > "$DOCKER_CONFIG/config.json"
  docker info --format '{{.ServerVersion}}' > /dev/null 2>&1 || die "the docker daemon is not reachable (DOCKER_HOST=${DOCKER_HOST:-default})"
}

TOKEN_SCOPES=""
HAVE_TOKEN=false

# A classic token with read:packages, and repo_deployment for the deployment
# statuses, is all this needs (criterion 6). Anything broader is refused: a
# token stored here must not be able to push, merge or change a workflow.
check_token() {
  [ -f "$TOKEN_FILE" ] || { log "no token file (${TOKEN_FILE}): anonymous pull, no deployment status"; return 0; }
  private_file "$TOKEN_FILE"
  local headers scope
  headers="$(printf 'Authorization: token %s\n' "$(< "$TOKEN_FILE")" \
    | curl -sS --max-time 20 -o /dev/null -D - -H @- "${GITHUB_API}/rate_limit")" \
    || die "could not reach ${GITHUB_API} to check the token's scopes"
  grep -qiE '^HTTP/[0-9.]+ 200' <<< "$headers" || die "the token in ${TOKEN_FILE} was refused by GitHub"
  TOKEN_SCOPES="$(sed -n 's/^[Xx]-[Oo][Aa]uth-[Ss]copes:[[:space:]]*//p' <<< "$headers" | tr -d '\r' | tr -d ' ')"
  [ -n "$TOKEN_SCOPES" ] || die "the token in ${TOKEN_FILE} reports no scopes: use a classic token with read:packages (and repo_deployment)"
  local IFS=,
  for scope in $TOKEN_SCOPES; do
    case "$scope" in
      read:packages|repo_deployment) ;;
      *) die "the token in ${TOKEN_FILE} has the scope '${scope}'; only read:packages and repo_deployment are allowed" ;;
    esac
  done
  case ",${TOKEN_SCOPES}," in *,read:packages,*) ;; *) die "the token in ${TOKEN_FILE} lacks read:packages" ;; esac
  HAVE_TOKEN=true
  local registry="${IMAGE_PREFIX%%/*}"
  docker login "$registry" --username "$REGISTRY_USER" --password-stdin < "$TOKEN_FILE" > /dev/null \
    || die "docker login to ${registry} failed"
}

can_post_status() { $HAVE_TOKEN && case ",${TOKEN_SCOPES}," in *,repo_deployment,*) true ;; *) false ;; esac; }

# --- GitHub deployments (criterion 7) ---------------------------------------

# Never fails the deploy: the stack matters more than the board. The token goes
# to curl on stdin as a header file.
github_post() { # <path> <json> -> response body
  printf 'Authorization: token %s\nAccept: application/vnd.github+json\nX-GitHub-Api-Version: 2022-11-28\n' "$(< "$TOKEN_FILE")" \
    | curl -sS --max-time 20 --fail-with-body -H @- -X POST --data-binary "$2" "${GITHUB_API}/repos/${REPO}$1"
}

DEPLOYMENT_ID=""
deployment_start() { # <sha>
  DEPLOYMENT_ID=""
  can_post_status || return 0
  local body resp
  body="$(jq -nc --arg ref "$1" --arg env "$ENV_NAME" \
    '{ref:$ref, environment:$env, auto_merge:false, required_contexts:[], production_environment:false,
      description:("pull deployer on the owner machine (#1246)")}')"
  if resp="$(github_post /deployments "$body" 2>&1)"; then
    DEPLOYMENT_ID="$(jq -r '.id // empty' <<< "$resp" 2>/dev/null || true)"
    deployment_status in_progress "switching ${ENV_NAME} to ${1:0:12}"
  else
    err "could not create the GitHub deployment: $(jq -r '.message // empty' <<< "$resp" 2>/dev/null | head -c 200)"
  fi
}

deployment_status() { # <state> <description>
  [ -n "$DEPLOYMENT_ID" ] || return 0
  local body resp
  body="$(jq -nc --arg s "$1" --arg d "${2:0:140}" '{state:$s, description:$d, auto_inactive:true}')"
  resp="$(github_post "/deployments/${DEPLOYMENT_ID}/statuses" "$body" 2>&1)" \
    || err "could not post the deployment status '$1': $(jq -r '.message // empty' <<< "$resp" 2>/dev/null | head -c 200)"
}

# --- images ----------------------------------------------------------------

# Prints "<digest> <revision>" for an image reference.
resolve() {
  local ref="$1" digest revision
  digest="$(docker buildx imagetools inspect "$ref" --format '{{.Manifest.Digest}}' 2>/dev/null)" || return 1
  [[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || return 1
  revision="$(docker buildx imagetools inspect "${ref%:*}@${digest}" --format '{{json .Image.Config.Labels}}' 2>/dev/null \
    | jq -r '."org.opencontainers.image.revision" // empty')" || return 1
  printf '%s %s\n' "$digest" "$revision"
}

# Sets T_SHA, T_BACKEND, T_FRONTEND (digests) for a tag or a sha- tag. Returns
# 3 when the two components do not agree yet (a promotion half done).
resolve_target() { # <tag> [<sha>]
  local tag="$1" want="${2:-}" b f
  b="$(resolve "${IMAGE_PREFIX}-backend:${tag}")" || die "cannot read ${IMAGE_PREFIX}-backend:${tag}"
  f="$(resolve "${IMAGE_PREFIX}-frontend:${tag}")" || die "cannot read ${IMAGE_PREFIX}-frontend:${tag}"
  T_BACKEND="${b%% *}" T_FRONTEND="${f%% *}"
  local rb="${b#* }" rf="${f#* }"
  [[ "$rb" =~ ^[0-9a-f]{40}$ ]] || die "${IMAGE_PREFIX}-backend:${tag} carries no commit revision label"
  if [ "$rb" != "$rf" ]; then
    log "backend:${tag} is ${rb:0:12} and frontend:${tag} is ${rf:0:12}: tags in transit, next run"
    return 3
  fi
  if [ -n "$want" ] && [ "$rb" != "$want" ]; then
    die "${tag} is labelled ${rb}, not ${want}"
  fi
  T_SHA="$rb"
}

# --- state -----------------------------------------------------------------
# current, previous: {"sha","backend","frontend","at"}; held: a sha.

read_state() { # <name> <field>
  [ -f "$STATE/$1" ] || return 0
  jq -r --arg f "$2" '.[$f] // empty' "$STATE/$1"
}

write_state() { # <name> <sha> <backend> <frontend>
  jq -nc --arg sha "$2" --arg b "$3" --arg f "$4" --arg at "$(date -u +%FT%TZ)" \
    '{sha:$sha, backend:$b, frontend:$f, at:$at}' > "$STATE/$1.tmp"
  mv -f "$STATE/$1.tmp" "$STATE/$1"
}

record_failure() { # <sha> <reason> <rolled back to sha or empty>
  local file
  file="$STATE/failures/$(date -u +%Y%m%dT%H%M%SZ)-${1:0:12}.json"
  jq -nc --arg env "$ENV_NAME" --arg sha "$1" --arg reason "$2" --arg back "$3" \
    --arg at "$(date -u +%FT%TZ)" --arg unit "openrisk-deploy@${ENV_NAME}.service" \
    '{environment:$env, sha:$sha, reason:$reason, rolled_back_to:(if $back=="" then null else $back end),
      at:$at, journal:("journalctl --user -u " + $unit)}' > "$file"
  log "failure recorded in ${file}"
}

# The state files say what should run; this says they may be wrong: a switch
# changed the stack and nothing brought it back to a known deployment.
mark_suspect() { # <why>
  printf '%s %s\n' "$(date -u +%FT%TZ)" "$1" > "$STATE/suspect"
  err "the stack may not be running what 'status' says: $1"
}

# --- the stack -------------------------------------------------------------

compose() {
  docker compose --project-name "$PROJECT" --project-directory "$SRC" \
    --file "$SRC/$COMPOSE_FILE_NAME" --file "$STATE/images.override.yaml" \
    --env-file "$ENV_FILE" "$@"
}

ensure_clone() {
  [ -d "$SRC/.git" ] || git clone --quiet --no-checkout --filter=blob:none -- "$GIT_URL" "$SRC"
}

# The image label names the commit, and the label is only as trustworthy as
# whoever can move the tag. Whatever moved it, the commit must be on the
# protected branch, fetched now: its compose file is reviewed code, a commit
# from another branch or a fork is not.
on_branch() { # <sha>
  ensure_clone || return 2
  git -C "$SRC" fetch --quiet origin "+refs/heads/${BRANCH}:refs/remotes/origin/${BRANCH}" || return 2
  git -C "$SRC" merge-base --is-ancestor "$1" "refs/remotes/origin/${BRANCH}"
}

checkout() { # <sha>
  ensure_clone || return 1
  if ! git -C "$SRC" cat-file -e "$1^{commit}" 2>/dev/null; then
    git -C "$SRC" fetch --quiet origin "$1" || return 1
  fi
  git -C "$SRC" checkout --quiet --force --detach "$1" || return 1
  [ "$(git -C "$SRC" rev-parse HEAD)" = "$1" ]
}

# The images replace the build: sections, by digest, already pulled.
write_override() { # <backend digest> <frontend digest>
  cat > "$STATE/images.override.yaml" <<EOF
# Written by pull-deploy.sh (#1246). Do not edit.
services:
  ${SVC_BACKEND}:
    build: !reset null
    image: ${IMAGE_PREFIX}-backend@$1
    pull_policy: never
  ${SVC_FRONTEND}:
    build: !reset null
    image: ${IMAGE_PREFIX}-frontend@$2
    pull_policy: never
EOF
}

host_port() { # <service> <container port>
  local p
  p="$(compose port "$1" "$2" 2>/dev/null | tail -n1)"
  [ -n "$p" ] && printf '%s\n' "${p##*:}"
}

# /api/v1/health must answer UP with the deployed commit. Prints the last body.
wait_health() { # <sha>
  local port deadline body=""
  deadline=$(( $(date +%s) + HEALTH_TIMEOUT ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    port="$(host_port "$SVC_BACKEND" 8080 || true)"
    if [ -n "$port" ] && body="$(curl -sS --max-time 5 "http://127.0.0.1:${port}/api/v1/health" 2>/dev/null)"; then
      if [ "$(jq -r '.status // empty' <<< "$body" 2>/dev/null)" = UP ] \
        && [ "$(jq -r '.commit // empty' <<< "$body" 2>/dev/null)" = "$1" ]; then
        HEALTH_BODY="$body"; return 0
      fi
    fi
    sleep 5
  done
  HEALTH_BODY="${body:-no answer}"
  return 1
}

# Until the smoke suite of #1255 exists: the frontend serves the app and its
# proxy reaches the backend. OPENRISK_DEPLOY_SMOKE_CMD replaces it, run with
# OPENRISK_BASE_URL set to the frontend.
smoke() {
  local port html
  port="$(host_port "$SVC_FRONTEND" 5173)" || { SMOKE_REASON="the frontend publishes no port"; return 1; }
  local base="http://127.0.0.1:${port}"
  if [ -n "$SMOKE_CMD" ]; then
    OPENRISK_BASE_URL="$base" bash -c "$SMOKE_CMD" || { SMOKE_REASON="smoke command failed"; return 1; }
    return 0
  fi
  html="$(curl -sS --max-time 10 --fail "$base/" 2>/dev/null)" || { SMOKE_REASON="GET / on the frontend failed"; return 1; }
  grep -q 'id="root"' <<< "$html" || { SMOKE_REASON="GET / did not serve the app"; return 1; }
  [ "$(curl -sS --max-time 10 "$base/api/v1/health" 2>/dev/null | jq -r '.status // empty' 2>/dev/null)" = UP ] \
    || { SMOKE_REASON="the frontend proxy does not reach the backend"; return 1; }
}

# Switches the stack to a deployment and checks it. Returns 1 with REASON set,
# TOUCHED=true once the stack was changed, and BAD=true when the commit itself
# is at fault (the timer must not retry it) rather than the network or the
# machine (the next run retries).
switch_to() { # <sha> <backend digest> <frontend digest>
  REASON="" TOUCHED=false BAD=false
  local ref out
  for ref in "${IMAGE_PREFIX}-backend@$2" "${IMAGE_PREFIX}-frontend@$3"; do
    docker pull --quiet "$ref" > /dev/null || { REASON="docker pull ${ref} failed"; return 1; }
  done
  checkout "$1" || { REASON="git checkout of $1 failed"; return 1; }
  [ -f "$SRC/$COMPOSE_FILE_NAME" ] || { REASON="$1 has no ${COMPOSE_FILE_NAME}"; BAD=true; return 1; }
  # The commit's own file must hold both services, read without the overlay,
  # which names them itself: a file of the other environment would not.
  if ! out="$(docker compose --project-name "$PROJECT" --project-directory "$SRC" \
      --file "$SRC/$COMPOSE_FILE_NAME" --env-file "$ENV_FILE" config --services 2>&1)"; then
    # Compose quotes the offending env file content in its error, so only the
    # line number leaves this function (CLAUDE.md rule 6).
    REASON="docker compose config failed$(grep -oE ' line [0-9]+' <<< "$out" | head -n1 | sed 's/^/ at/'); run it by hand to see why (not logged: it can echo env values)"; return 1
  fi
  if ! grep -qx "$SVC_BACKEND" <<< "$out" || ! grep -qx "$SVC_FRONTEND" <<< "$out"; then
    REASON="${COMPOSE_FILE_NAME} at $1 has no ${SVC_BACKEND}/${SVC_FRONTEND}"; BAD=true; return 1
  fi
  write_override "$2" "$3"
  TOUCHED=true BAD=true
  compose up --detach --no-build --quiet-pull || { REASON="docker compose up failed"; return 1; }
  if ! wait_health "$1"; then
    REASON="/api/v1/health did not report UP on $1 within ${HEALTH_TIMEOUT}s: $(head -c 300 <<< "$HEALTH_BODY")"
    return 1
  fi
  SMOKE_REASON=""
  smoke || { REASON="smoke: ${SMOKE_REASON}"; return 1; }
}

# --- commands --------------------------------------------------------------

cmd_deploy() {
  local explicit="${1:-}"
  if [ -n "$explicit" ]; then
    [[ "$explicit" =~ ^[0-9a-f]{40}$ ]] || die "'$explicit' is not a full commit sha"
    resolve_target "sha-${explicit}" "$explicit" || return 0
  else
    resolve_target "$TAG" || return 0
  fi

  local cur_sha cur_b cur_f
  cur_sha="$(read_state current sha)" cur_b="$(read_state current backend)" cur_f="$(read_state current frontend)"
  if [ "$cur_sha" = "$T_SHA" ] && [ "$cur_b" = "$T_BACKEND" ] && [ "$cur_f" = "$T_FRONTEND" ]; then
    log "up to date on ${T_SHA:0:12}"
    return 0
  fi
  if [ -z "$explicit" ] && [ -f "$STATE/held" ] && [ "$(< "$STATE/held")" = "$T_SHA" ]; then
    log "${T_SHA:0:12} is held (failed or rolled back); waiting for ${TAG} to move. 'deploy ${ENV_NAME} ${T_SHA}' lifts the hold"
    return 0
  fi
  local branch_check=0
  on_branch "$T_SHA" || branch_check=$?
  case "$branch_check" in
    0) ;;
    2) die "could not fetch ${BRANCH} to check ${T_SHA}" ;;
    *) die "${T_SHA} is not on ${BRANCH}: refusing an image whose commit is off the protected branch" ;;
  esac
  # A tag that moves back to an older commit than the one running is not a
  # merge: only a sha given by hand may go backwards.
  if [ -z "$explicit" ] && [ -n "$cur_sha" ] && [ "$T_SHA" != "$cur_sha" ] \
    && git -C "$SRC" merge-base --is-ancestor "$T_SHA" "$cur_sha" 2>/dev/null; then
    die "${TAG} points at ${T_SHA}, older than the running ${cur_sha}: refusing to go backwards; 'deploy ${ENV_NAME} ${T_SHA}' does it on purpose"
  fi
  rm -f "$STATE/held"

  log "switching from ${cur_sha:-nothing recorded} to ${T_SHA} (backend ${T_BACKEND}, frontend ${T_FRONTEND})"
  deployment_start "$T_SHA"

  if switch_to "$T_SHA" "$T_BACKEND" "$T_FRONTEND"; then
    # What ran until now becomes the way back for `rollback`.
    if [ -n "$cur_sha" ]; then write_state previous "$cur_sha" "$cur_b" "$cur_f"; fi
    write_state current "$T_SHA" "$T_BACKEND" "$T_FRONTEND"
    rm -f "$STATE/suspect"
    log "running ${T_SHA}"
    deployment_status success "${ENV_NAME} runs ${T_SHA:0:12}"
    return 0
  fi

  local reason="$REASON"
  err "deploy of ${T_SHA} failed: ${reason}"
  if $BAD; then printf '%s\n' "$T_SHA" > "$STATE/held"; fi
  if ! $TOUCHED; then
    # Nothing moved: the running stack is still the recorded one.
    record_failure "$T_SHA" "$reason" ""
    if $BAD; then deployment_status failure "not deployed: ${reason}"
    else deployment_status error "not deployed, retried on the next run: ${reason}"; fi
    return 1
  fi
  if [ -z "$cur_sha" ]; then
    record_failure "$T_SHA" "$reason" ""
    deployment_status failure "failed, nothing recorded to roll back to: ${reason}"
    mark_suspect "${T_SHA} failed and there was nothing to roll back to"
    err "no previous deployment recorded: the stack is left as it is"
    return 1
  fi
  log "rolling back to ${cur_sha}"
  if switch_to "$cur_sha" "$cur_b" "$cur_f"; then
    record_failure "$T_SHA" "$reason" "$cur_sha"
    rm -f "$STATE/suspect"
    deployment_status failure "rolled back to ${cur_sha:0:12}: ${reason}"
    log "rolled back: running ${cur_sha}"
  else
    record_failure "$T_SHA" "${reason}; the rollback failed too: ${REASON}" ""
    deployment_status error "rollback to ${cur_sha:0:12} failed: ${REASON}"
    mark_suspect "the rollback from ${T_SHA} to ${cur_sha} failed: ${REASON}"
    err "the rollback to ${cur_sha} failed: ${REASON}"
  fi
  return 1
}

cmd_rollback() {
  local prev_sha prev_b prev_f cur_sha cur_b cur_f
  prev_sha="$(read_state previous sha)" prev_b="$(read_state previous backend)" prev_f="$(read_state previous frontend)"
  cur_sha="$(read_state current sha)" cur_b="$(read_state current backend)" cur_f="$(read_state current frontend)"
  [ -n "$prev_sha" ] || die "no previous deployment recorded for ${ENV_NAME}"
  log "rolling back from ${cur_sha:-nothing recorded} to ${prev_sha}"
  deployment_start "$prev_sha"
  if ! switch_to "$prev_sha" "$prev_b" "$prev_f"; then
    record_failure "$prev_sha" "manual rollback failed: ${REASON}" ""
    deployment_status failure "manual rollback failed: ${REASON}"
    if $TOUCHED; then mark_suspect "the manual rollback to ${prev_sha} failed: ${REASON}"; fi
    die "rollback to ${prev_sha} failed: ${REASON}"
  fi
  # The two swap, so a second rollback goes forward again. The commit left
  # behind is held, or the next timer run would bring it straight back.
  if [ -n "$cur_sha" ]; then
    write_state previous "$cur_sha" "$cur_b" "$cur_f"
    printf '%s\n' "$cur_sha" > "$STATE/held"
  fi
  write_state current "$prev_sha" "$prev_b" "$prev_f"
  rm -f "$STATE/suspect"
  deployment_status success "${ENV_NAME} rolled back to ${prev_sha:0:12}"
  log "rolled back: running ${prev_sha}; ${cur_sha:0:12} is held"
}

cmd_status() {
  printf 'environment %s (project %s, tag %s)\n' "$ENV_NAME" "$PROJECT" "$TAG"
  printf 'current  %s  %s\n' "$(read_state current sha)" "$(read_state current at)"
  printf 'previous %s  %s\n' "$(read_state previous sha)" "$(read_state previous at)"
  printf 'held     %s\n' "$( [ -f "$STATE/held" ] && printf '%s (not retried while the tag points at it)' "$(< "$STATE/held")" )"
  printf 'suspect  %s\n' "$( [ -f "$STATE/suspect" ] && cat "$STATE/suspect" )"
  printf 'failures %s\n' "$(find "$STATE/failures" -name '*.json' | wc -l)"
}

main() {
  [ "$#" -ge 2 ] || usage
  local cmd="$1" env="$2"; shift 2
  case "$cmd" in deploy) [ "$#" -le 1 ] || usage ;; rollback|status) [ "$#" -eq 0 ] || usage ;; *) usage ;; esac
  setup "$env"
  if [ "$cmd" = status ]; then cmd_status; return 0; fi

  # One run per environment at a time; the timer and a manual rollback wait
  # for each other instead of interleaving.
  # A timer run gives up at once; a command typed by hand waits for the timer.
  local wait=0
  if [ "$cmd" = rollback ] || [ -n "${1:-}" ]; then wait=900; fi
  exec 9> "$STATE/lock"
  if ! flock -w "${OPENRISK_DEPLOY_LOCK_WAIT:-$wait}" 9; then
    log "another run holds the lock; skipping"
    return 0
  fi
  command -v jq > /dev/null || die "jq is required"
  setup_docker
  check_token
  case "$cmd" in
    deploy) cmd_deploy "${1:-}" ;;
    rollback) cmd_rollback ;;
  esac
}

main "$@"
