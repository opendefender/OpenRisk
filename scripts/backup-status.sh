#!/usr/bin/env bash
# OpenRisk — is the last successful backup recent enough? (#1629)
#
#   ./scripts/backup-status.sh [backup-dir]     # default: backups/ of this clone
#
# Reads <backup-dir>/.last-success, which scripts/backup.sh writes only after an
# archive is verified and, when BACKUP_PUSH_CMD is set, pushed off-site. Exits 0
# when it is at most BACKUP_MAX_AGE_HOURS old (default 26: a nightly run plus
# two hours of slack), 1 when it is older, missing or unreadable. It prints the
# age and the archive either way: an alert can run it as is.
set -euo pipefail

HERE="$(cd "$(dirname "$0")/.." && pwd)"
DIR="${1:-$HERE/backups}"
MAX_HOURS="${BACKUP_MAX_AGE_HOURS:-26}"
case "$MAX_HOURS" in ''|*[!0-9]*) echo "BACKUP_MAX_AGE_HOURS must be a whole number of hours, got '$MAX_HOURS'" >&2; exit 2 ;; esac
FILE="$DIR/.last-success"

if [ ! -f "$FILE" ]; then
  echo "[backup-status] FAIL: no successful backup recorded ($FILE does not exist)"
  exit 1
fi
read -r epoch name < "$FILE" || true
case "${epoch:-}" in
  ''|*[!0-9]*) echo "[backup-status] FAIL: $FILE is unreadable (expected '<epoch> <archive>')"; exit 1 ;;
esac
now="$(date -u +%s)"
age=$((now - epoch))
if [ "$age" -lt 0 ]; then
  echo "[backup-status] FAIL: $FILE is dated in the future ($((-age))s ahead): check the clock"
  exit 1
fi
human="$((age / 3600))h$(printf '%02d' $(((age % 3600) / 60)))m"
when="$(date -u -d "@$epoch" '+%Y-%m-%d %H:%M UTC' 2>/dev/null || date -u -r "$epoch" '+%Y-%m-%d %H:%M UTC')"
if [ "$age" -gt $((MAX_HOURS * 3600)) ]; then
  echo "[backup-status] FAIL: last successful backup is $human old (limit ${MAX_HOURS}h): ${name:-?} at $when"
  exit 1
fi
echo "[backup-status] OK: last successful backup is $human old (limit ${MAX_HOURS}h): ${name:-?} at $when"
