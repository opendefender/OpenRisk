#!/usr/bin/env bash
# OpenRisk — restore from a backup tarball produced by scripts/backup.sh.
# ⚠️ This OVERWRITES the current database, secrets and .env, and replaces the
# uploaded files of the same name. Files absent from the backup are left alone.
#
#   ./scripts/restore.sh path/to/openrisk-backup-YYYY...tar.gz
#
# An encrypted archive (.tar.gz.age, #1629) is decrypted first with age -d.
#
# uploads.tgz is extracted into the `openrisk_uploads` volume and every file is
# checked against uploads.sha256. A backup made before #1502 has no uploads.tgz
# but an exports.tgz: its exports are restored under /app/uploads/exports. Any
# failed step, a hash mismatch included, stops with a non-zero exit.
set -euo pipefail
umask 077

[ $# -ge 1 ] || { echo "usage: $0 <backup.tar.gz>"; exit 1; }
BACKUP="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
[ -f "$BACKUP" ] || { echo "no such file: $1"; exit 1; }
case "$BACKUP" in
  *.age) echo "$1 is encrypted (#1629). Decrypt it first, with the private key kept off this machine:"
         echo "  age -d -i openrisk-backup.key -o openrisk-backup.tar.gz $1"
         echo "  $0 openrisk-backup.tar.gz"
         exit 1 ;;
esac

HERE="$(cd "$(dirname "$0")/.." && pwd)"
COMPOSE_DIR="$HERE/deploy/selfhost"
# Inside the clone, not /tmp: the helper container bind-mounts this directory,
# and Docker Desktop shares only some host paths (/tmp is not one of them).
# The clone is always shared, since compose already mounts ./secrets from it.
WORK="$(mktemp -d "$HERE/.restore-work.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

fail() { echo "[restore] FAILED: $*" >&2; exit 1; }

tar -C "$WORK" -xzf "$BACKUP" || fail "extracting $BACKUP"
cd "$COMPOSE_DIR"
if docker compose version >/dev/null 2>&1; then DC="docker compose"; else DC="docker-compose"; fi
# shellcheck source=scripts/lib/uploads.sh
. "$HERE/scripts/lib/uploads.sh"

echo "[restore] restoring secrets + .env ..."
cp -a "$WORK/.env" .env || fail "restoring .env"
rm -rf secrets || fail "removing secrets/"
cp -a "$WORK/secrets" secrets || fail "restoring secrets/"

# A backend container of the old layout still holds files in its own layer, and
# the `up -d` below recreates it. Move them into the volume first: the restored
# files are written afterwards and win on a name clash.
bash "$HERE/scripts/migrate-uploads.sh" || fail "moving the uploads into the volume (scripts/migrate-uploads.sh)"

echo "[restore] starting database ..."
$DC up -d db
# Wait for it to accept connections.
DB_USER="$(grep -E '^DB_USER=' .env | cut -d= -f2)"; DB_USER="${DB_USER:-openrisk}"
DB_NAME="$(grep -E '^DB_NAME=' .env | cut -d= -f2)"; DB_NAME="${DB_NAME:-openrisk}"
for _ in $(seq 1 30); do
  $DC exec -T db pg_isready -U "$DB_USER" >/dev/null 2>&1 && break
  sleep 2
done

echo "[restore] loading database dump ..."
$DC exec -T db psql -U "$DB_USER" -d "$DB_NAME" < "$WORK/database.sql" || fail "loading database.sql"

uploads_init || fail "resolving the compose project"
ensure_uploads_volume || fail "creating volume $UPLOADS_VOLUME"
# The helper sees only the upload archives, never the dump, secrets/ or .env.
mkdir "$WORK/u"
for f in uploads.tgz uploads.sha256 exports.tgz; do
  if [ -f "$WORK/$f" ]; then mv "$WORK/$f" "$WORK/u/"; fi
done
if [ -f "$WORK/u/uploads.tgz" ]; then
  [ -f "$WORK/u/uploads.sha256" ] || fail "uploads.tgz has no uploads.sha256 next to it"
  echo "[restore] restoring uploaded files into $UPLOADS_VOLUME ..."
  # shellcheck disable=SC2016 # expanded by the helper's shell
  n="$(helper -v "$UPLOADS_VOLUME:/data" -v "$WORK/u:/backup:ro" -- 'set -eu
    tar -C /data -xzf /backup/uploads.tgz
    cd /data
    if [ -s /backup/uploads.sha256 ]; then sha256sum -c -s /backup/uploads.sha256; fi
    wc -l < /backup/uploads.sha256')" ||
    fail "extracting uploads.tgz or a SHA-256 mismatch against uploads.sha256"
  echo "[restore] $n files restored, $n SHA-256 verified."
elif [ -f "$WORK/u/exports.tgz" ]; then
  echo "[restore] backup made before #1502: restoring its exports only into $UPLOADS_VOLUME/exports ..."
  helper -v "$UPLOADS_VOLUME:/data" -v "$WORK/u:/backup:ro" -- \
    'set -eu; mkdir -p /data/exports && tar -C /data/exports -xzf /backup/exports.tgz' ||
    fail "extracting exports.tgz"
  echo "[restore] exports restored (this backup format holds no evidence files and no hashes)."
else
  echo "[restore] WARNING: this backup holds no uploaded files (no uploads.tgz, no exports.tgz)."
fi

echo "[restore] bringing the full stack up ..."
$DC up -d
echo "[restore] ✅ done."
