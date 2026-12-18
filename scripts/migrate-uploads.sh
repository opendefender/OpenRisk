#!/usr/bin/env bash
# OpenRisk — one-time move of uploaded files into the `openrisk_uploads` volume (#1502).
#
# Before #1502 the self-hosted compose kept only /app/uploads/exports on a
# volume (`openrisk_exports`). Every evidence file lived in the backend
# container's own layer and was lost the next time that container was
# recreated, which every upgrade does. The compose file now mounts one volume,
# `openrisk_uploads`, on the whole /app/uploads.
#
# Run this BEFORE the backend container is recreated with the new compose file:
# once the old container is gone, the files it held are gone too.
# scripts/install.sh runs it before its `up -d --build`; the upgrade in
# docs/SELF_HOSTING.md runs it after the backup and before `up -d --build`.
#
# It is safe to run again, and safe after an interruption:
#   - it does nothing once the marker `.migrated-uploads-v1` is in the volume;
#   - every copy is no-clobber: a file already in the volume is never replaced;
#   - it never deletes anything, the legacy volume and the old container included;
#   - the marker is written last, only when every copy succeeded.
#
#   ./scripts/migrate-uploads.sh
set -euo pipefail

HERE="$(cd "$(dirname "$0")/.." && pwd)"
cd "$HERE/deploy/selfhost"
if docker compose version >/dev/null 2>&1; then DC="docker compose"; else DC="docker-compose"; fi
# shellcheck source=scripts/lib/uploads.sh
. "$HERE/scripts/lib/uploads.sh"

log()  { echo "[migrate-uploads] $*"; }
fail() { echo "[migrate-uploads] FAILED: $*" >&2; exit 1; }

uploads_init || fail "step 0, resolving the compose project"

# (1) Already done.
if uploads_migrated; then
  log "already migrated ($UPLOADS_VOLUME holds $UPLOADS_MARKER), nothing to do."
  exit 0
fi

# (2) The new volume.
ensure_uploads_volume || fail "step 2, creating volume $UPLOADS_VOLUME"
log "volume $UPLOADS_VOLUME ready."

# (3) The legacy exports volume, into exports/.
if volume_exists "$UPLOADS_LEGACY_VOLUME"; then
  log "copying $UPLOADS_LEGACY_VOLUME into $UPLOADS_VOLUME/exports ..."
  out="$(helper -v "$UPLOADS_LEGACY_VOLUME:/src:ro" -v "$UPLOADS_VOLUME:/data" -- \
    "mkdir -p /data/exports && sh -c '$NOCLOBBER_SH' _ /src /data/exports")" ||
    fail "step 3, copying the legacy exports volume $UPLOADS_LEGACY_VOLUME"
  log "  exports: $out"
else
  log "no legacy exports volume ($UPLOADS_LEGACY_VOLUME), skipping."
fi

# (4) The files still in the old backend container's layer.
containers="$(backend_containers)"
if [ -n "$containers" ]; then
  for c in $containers; do
    log "copying /app/uploads out of backend container ${c:0:12} ..."
    out="$(docker cp "$c:/app/uploads" - | helper -i -v "$UPLOADS_VOLUME:/data" -- \
      "mkdir /stage && tar -x -C /stage && sh -c '$NOCLOBBER_SH' _ /stage/uploads /data")" ||
      fail "step 4, copying /app/uploads out of container ${c:0:12}"
    log "  container ${c:0:12}: $out"
  done
else
  log "no backend container in project $UPLOADS_PROJECT (fresh install), skipping."
fi

# (6) The marker, last.
helper -v "$UPLOADS_VOLUME:/data" -- \
  "date -u +%Y-%m-%dT%H:%M:%SZ > /data/$UPLOADS_MARKER" ||
  fail "step 6, writing the marker"
log "✅ done; marker $UPLOADS_MARKER written to $UPLOADS_VOLUME."
