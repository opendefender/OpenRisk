# shellcheck shell=bash disable=SC2034 # the variables set here are read by the scripts that source it
# OpenRisk — helpers shared by migrate-uploads.sh, backup.sh and restore.sh (#1502).
#
# Sourced, never run. The caller has already `cd`'d into deploy/selfhost and
# set DC to its compose command.
#
# Evidence lives in the named volume `openrisk_uploads`, mounted on the whole
# /app/uploads of the backend. Every file operation on it runs in a throwaway
# helper container that mounts the volume directly, so it needs neither the
# backend image nor a running backend. The helper is redis:7-alpine because the
# stack pulls that image anyway: no new image enters the install.

UPLOADS_HELPER_IMAGE="${OPENRISK_HELPER_IMAGE:-redis:7-alpine}"
UPLOADS_MARKER=".migrated-uploads-v1"

# The compose project name, as compose itself resolves it (COMPOSE_PROJECT_NAME
# in the environment or in .env, else the directory name). Volume and container
# names derive from it.
uploads_project() {
  local name
  name="$($DC config 2>/dev/null | sed -n 's/^name: *//p' | head -1)"
  if [ -z "$name" ]; then
    echo "cannot resolve the compose project name (is .env present and valid? try: $DC config)" >&2
    return 1
  fi
  printf '%s' "$name"
}

uploads_init() {
  UPLOADS_PROJECT="$(uploads_project)" || return 1
  UPLOADS_VOLUME="${UPLOADS_PROJECT}_openrisk_uploads"
  UPLOADS_LEGACY_VOLUME="${UPLOADS_PROJECT}_openrisk_exports"
}

# A no-clobber merge of SRC into DST, run inside the helper: `sh -c
# "$NOCLOBBER_SH" _ SRC DST`. A file already in DST is never overwritten. It
# prints `copied=N kept=M` and exits non-zero on the first failed copy.
# Not `cp -a -n`: busybox's skips a whole directory that already exists in DST,
# and `tar -k` aborts on the first existing file.
# shellcheck disable=SC2016 # expanded by the helper's shell, not this one
NOCLOBBER_SH='set -eu
src="$1"; dst="$2"; copied=0; kept=0
cd "$src"
find . -type d | while IFS= read -r d; do mkdir -p "$dst/$d"; done
tmp=$(mktemp)
find . ! -type d > "$tmp"
while IFS= read -r f; do
  if [ -e "$dst/$f" ] || [ -L "$dst/$f" ]; then
    kept=$((kept + 1))
  else
    cp -a "$f" "$dst/$f" || { echo "copy failed: $f" >&2; exit 1; }
    copied=$((copied + 1))
  fi
done < "$tmp"
echo "copied=$copied kept=$kept"'

volume_exists() { docker volume inspect "$1" >/dev/null 2>&1; }

# Creates the uploads volume with the labels compose puts on the volumes it
# creates, so a later `docker compose up` adopts it without warning and
# `docker compose down -v` removes it like any other volume of the project.
ensure_uploads_volume() {
  volume_exists "$UPLOADS_VOLUME" && return 0
  docker volume create \
    --label "com.docker.compose.project=$UPLOADS_PROJECT" \
    --label "com.docker.compose.volume=openrisk_uploads" \
    "$UPLOADS_VOLUME" >/dev/null
}

# helper <docker run options...> -- <shell script>
helper() {
  local opts=()
  while [ $# -gt 0 ] && [ "$1" != "--" ]; do opts+=("$1"); shift; done
  shift
  docker run --rm ${opts[@]+"${opts[@]}"} --entrypoint sh "$UPLOADS_HELPER_IMAGE" -c "$1"
}

# True when the marker is in the volume. A helper that cannot run (image not
# pullable offline, daemon error) stops the caller rather than reading as
# "not migrated", which would send backup.sh down the pre-migration path.
uploads_migrated() {
  local out
  volume_exists "$UPLOADS_VOLUME" || return 1
  if ! out="$(helper -v "$UPLOADS_VOLUME:/data:ro" -- \
      "if [ -f /data/$UPLOADS_MARKER ]; then echo yes; else echo no; fi")"; then
    echo "cannot run the helper image $UPLOADS_HELPER_IMAGE to read $UPLOADS_VOLUME (set OPENRISK_HELPER_IMAGE to a local alpine-based image if you are offline)" >&2
    exit 1
  fi
  [ "$out" = "yes" ]
}

# Backend containers of this project, running or stopped.
backend_containers() {
  docker ps -a -q \
    --filter "label=com.docker.compose.project=$UPLOADS_PROJECT" \
    --filter "label=com.docker.compose.service=backend"
}
