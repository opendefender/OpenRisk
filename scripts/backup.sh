#!/usr/bin/env bash
# OpenRisk — backup the database + secrets + every uploaded file.
# Produces a single timestamped tarball you can move off-box.
#
#   ./scripts/backup.sh [output-dir]
#
# The tarball holds database.sql, secrets/, .env, uploads.tgz (the whole
# /app/uploads: evidence files and generated exports) and uploads.sha256 (the
# SHA-256 of every file in uploads.tgz, checked again by restore.sh). Any failed
# step stops the script with a non-zero exit and names the step (#1502).
set -euo pipefail
# The tarball and its work directory hold the DB dump and the keys: owner only.
umask 077

HERE="$(cd "$(dirname "$0")/.." && pwd)"
COMPOSE_DIR="$HERE/deploy/selfhost"
OUT_DIR="${1:-$HERE/backups}"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
# Inside the clone, not /tmp: the helper container bind-mounts this directory,
# and Docker Desktop shares only some host paths (/tmp is not one of them).
# The clone is always shared, since compose already mounts ./secrets from it.
WORK="$(mktemp -d "$HERE/.backup-work.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

cd "$COMPOSE_DIR"
if docker compose version >/dev/null 2>&1; then DC="docker compose"; else DC="docker-compose"; fi
# shellcheck source=scripts/lib/uploads.sh
. "$HERE/scripts/lib/uploads.sh"

fail() { echo "[backup] FAILED: $*" >&2; exit 1; }

DB_USER="$(grep -E '^DB_USER=' .env | cut -d= -f2)"; DB_USER="${DB_USER:-openrisk}"
DB_NAME="$(grep -E '^DB_NAME=' .env | cut -d= -f2)"; DB_NAME="${DB_NAME:-openrisk}"

echo "[backup] dumping database $DB_NAME ..."
$DC exec -T db pg_dump -U "$DB_USER" -d "$DB_NAME" --clean --if-exists > "$WORK/database.sql" ||
  fail "pg_dump of $DB_NAME"

echo "[backup] copying secrets + .env ..."
cp -a secrets "$WORK/secrets" || fail "copying secrets/"
cp -a .env "$WORK/.env" || fail "copying .env"

# Hash every file, archive the directory, then prove the archive: extract it
# and check every hash against it. A file changed between the hash and the
# archive fails the backup instead of producing one restore.sh would reject.
# The helper sees only $WORK/u, never the dump, secrets/ or .env next to it.
mkdir "$WORK/u"
# shellcheck disable=SC2016 # expanded by the helper's shell
ARCHIVE_SH='set -eu
cd /src
find . -type f -exec sha256sum {} + > /backup/uploads.sha256
tar -C /src -czf /backup/uploads.tgz .
mkdir /verify && tar -C /verify -xzf /backup/uploads.tgz
cd /verify
if [ -s /backup/uploads.sha256 ]; then sha256sum -c -s /backup/uploads.sha256; fi
wc -l < /backup/uploads.sha256'

uploads_init || fail "resolving the compose project"
if uploads_migrated; then
  echo "[backup] archiving volume $UPLOADS_VOLUME (/app/uploads) ..."
  n="$(helper -v "$UPLOADS_VOLUME:/src:ro" -v "$WORK/u:/backup" -- "$ARCHIVE_SH")" ||
    fail "archiving or verifying volume $UPLOADS_VOLUME"
else
  # Not migrated yet (an upgrade, before scripts/migrate-uploads.sh): the
  # evidence is still in the backend container's layer. Archive it from there,
  # merged with the legacy exports volume, so the backup taken before the
  # upgrade holds every file.
  containers="$(backend_containers)"
  [ -n "$containers" ] ||
    fail "no $UPLOADS_VOLUME volume with its marker and no backend container: nothing to archive. Is the stack up?"
  c="$(echo "$containers" | head -1)"
  echo "[backup] not migrated yet: archiving /app/uploads from backend container ${c:0:12} ..."
  legacy=()
  if volume_exists "$UPLOADS_LEGACY_VOLUME"; then legacy=(-v "$UPLOADS_LEGACY_VOLUME:/legacy:ro"); fi
  n="$(docker cp "$c:/app/uploads" - | helper -i ${legacy[@]+"${legacy[@]}"} -v "$WORK/u:/backup" -- \
    "set -eu; mkdir /stage && tar -x -C /stage && mv /stage/uploads /src && mkdir -p /src/exports
     if [ -d /legacy ]; then sh -c '$NOCLOBBER_SH' _ /legacy /src/exports >/dev/null; fi
     $ARCHIVE_SH")" || fail "archiving or verifying /app/uploads from container ${c:0:12}"
fi
mv "$WORK/u/uploads.tgz" "$WORK/u/uploads.sha256" "$WORK/" || fail "moving uploads.tgz into the backup"
rmdir "$WORK/u" || fail "removing $WORK/u"
echo "[backup] uploads.tgz: $n files, every SHA-256 checked against the archive (uploads.sha256)."

mkdir -p "$OUT_DIR"
TARBALL="$OUT_DIR/openrisk-backup-$STAMP.tar.gz"
tar -C "$WORK" -czf "$TARBALL" . || fail "writing $TARBALL"
echo "[backup] ✅ wrote $TARBALL"
echo "[backup] store this off-box; it contains your DB and encryption keys."
