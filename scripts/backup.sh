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
#
# Optional settings (#1629), from the environment or deploy/selfhost/backup.env
# (see backup.env.example; the environment wins):
#   BACKUP_AGE_RECIPIENT   an age public key (age1...), or the path of a file of
#                          recipients: the archive is written encrypted, as
#                          openrisk-backup-<stamp>.tar.gz.age, and never in clear.
#   BACKUP_PUSH_CMD        a shell command that copies the archive off the
#                          machine; it gets the archive path as $1. A non-zero
#                          exit fails the backup. Refused without a recipient.
#   BACKUP_RETENTION_DAYS  archives older than this are deleted (default 30)...
#   BACKUP_KEEP_MIN        ...except the newest N, always kept (default 3).
# After the archive is verified and pushed, <output-dir>/.last-success records
# when (scripts/backup-status.sh reads it); only then are old archives pruned.
# A failed backup changes neither .last-success nor any existing archive.
set -euo pipefail
# The tarball and its work directory hold the DB dump and the keys: owner only.
umask 077

HERE="$(cd "$(dirname "$0")/.." && pwd)"
COMPOSE_DIR="$HERE/deploy/selfhost"
OUT_DIR="${1:-$HERE/backups}"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
WORK=""
PARTIAL=""
trap 'if [ -n "$WORK" ]; then rm -rf "$WORK"; fi; if [ -n "$PARTIAL" ]; then rm -f "$PARTIAL"; fi' EXIT

fail() { echo "[backup] FAILED: $*" >&2; exit 1; }

# shellcheck source=scripts/lib/backup-settings.sh
. "$HERE/scripts/lib/backup-settings.sh"
backup_settings_load "$COMPOSE_DIR/backup.env" || fail "reading $COMPOSE_DIR/backup.env"

# Everything that can be refused is refused here, before the dump: an off-site
# push of a clear archive would leak the database and the keys (#1629).
if [ -n "$BACKUP_PUSH_CMD" ] && [ -z "$BACKUP_AGE_RECIPIENT" ]; then
  fail "BACKUP_PUSH_CMD is set but BACKUP_AGE_RECIPIENT is not: an archive is never pushed off the machine unencrypted. Set BACKUP_AGE_RECIPIENT to an age public key (age-keygen -y <key-file>)."
fi
AGE_ARGS=()
if [ -n "$BACKUP_AGE_RECIPIENT" ]; then
  command -v age >/dev/null 2>&1 ||
    fail "BACKUP_AGE_RECIPIENT is set but the age command is not installed (apt install age, or https://github.com/FiloSottile/age/releases)"
  if [ -f "$BACKUP_AGE_RECIPIENT" ]; then AGE_ARGS=(-R "$BACKUP_AGE_RECIPIENT"); else AGE_ARGS=(-r "$BACKUP_AGE_RECIPIENT"); fi
  printf 'probe' | age "${AGE_ARGS[@]}" >/dev/null ||
    fail "age refused BACKUP_AGE_RECIPIENT: it must be an age public key (age1...) or a file of recipients"
fi

mkdir -p "$OUT_DIR" || fail "creating $OUT_DIR"
OUT_DIR="$(cd "$OUT_DIR" && pwd)" || fail "resolving $OUT_DIR"
# One backup at a time per clone: the timer and a manual run must not prune or
# record over each other, nor clean up each other's work directory.
if command -v flock >/dev/null 2>&1; then
  exec 9>>"$HERE/.backup.lock" || fail "opening $HERE/.backup.lock"
  flock -n 9 || fail "another backup of this clone is running"
  # A run killed outright (SIGKILL, power loss) skips its EXIT trap and leaves
  # its work directory, the dump and the keys in clear. The lock is held: no
  # other run owns one, so remove them now.
  for stale in "$HERE"/.backup-work.*; do
    if [ -d "$stale" ]; then
      if rm -rf -- "$stale"; then echo "[backup] removed $stale, left by an interrupted run"
      else echo "[backup] warning: could not remove $stale, left by an interrupted run: it holds a database dump and keys in clear" >&2; fi
    fi
  done
else
  echo "[backup] warning: flock is not installed: concurrent runs are not prevented, and a work directory left by an interrupted run is not removed" >&2
fi
# Inside the clone, not /tmp: the helper container bind-mounts this directory,
# and Docker Desktop shares only some host paths (/tmp is not one of them).
# The clone is always shared, since compose already mounts ./secrets from it.
WORK="$(mktemp -d "$HERE/.backup-work.XXXXXX")" || fail "creating a work directory in $HERE"

cd "$COMPOSE_DIR"
if docker compose version >/dev/null 2>&1; then DC="docker compose"; else DC="docker-compose"; fi
# shellcheck source=scripts/lib/uploads.sh
. "$HERE/scripts/lib/uploads.sh"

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

# Written under a dot name, renamed once complete: an interrupted run never
# leaves a file that looks like an archive, nor one that retention would count.
NAME="openrisk-backup-$STAMP.tar.gz"
if [ ${#AGE_ARGS[@]} -gt 0 ]; then NAME="$NAME.age"; fi
ARCHIVE="$OUT_DIR/$NAME"
PARTIAL="$OUT_DIR/.$NAME.partial"
[ ! -e "$ARCHIVE" ] || { PARTIAL=""; fail "$ARCHIVE already exists (two backups in the same second?): it is left as it is"; }
if [ ${#AGE_ARGS[@]} -gt 0 ]; then
  # Piped: the clear archive never touches the disk, only the encrypted one.
  tar -C "$WORK" -czf - . | age "${AGE_ARGS[@]}" -o "$PARTIAL" || fail "writing and encrypting $ARCHIVE"
else
  tar -C "$WORK" -czf "$PARTIAL" . || fail "writing $ARCHIVE"
fi
mv "$PARTIAL" "$ARCHIVE" || fail "renaming the archive to $ARCHIVE"
PARTIAL=""
if [ ${#AGE_ARGS[@]} -gt 0 ]; then
  echo "[backup] ✅ wrote $ARCHIVE (encrypted with age; decrypt with age -d -i <key-file>)"
else
  echo "[backup] ✅ wrote $ARCHIVE"
fi

if [ -n "$BACKUP_PUSH_CMD" ]; then
  echo "[backup] pushing off-site (BACKUP_PUSH_CMD) ..."
  OPENRISK_BACKUP_ARCHIVE="$ARCHIVE" sh -c "$BACKUP_PUSH_CMD" openrisk-backup-push "$ARCHIVE" ||
    fail "BACKUP_PUSH_CMD exited non-zero: $ARCHIVE is kept here but was not pushed; .last-success not updated, nothing pruned"
  echo "[backup] pushed."
else
  echo "[backup] not pushed off-site (BACKUP_PUSH_CMD unset): store this off-box; it contains your DB and encryption keys."
fi

backup_record_success "$OUT_DIR" "$NAME" || fail "writing $OUT_DIR/.last-success"
backup_prune "$OUT_DIR" "$BACKUP_RETENTION_DAYS" "$BACKUP_KEEP_MIN" ||
  fail "the backup succeeded ($ARCHIVE, .last-success updated) but pruning old archives failed"
