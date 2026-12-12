# shellcheck shell=bash
# OpenRisk — settings, success record and retention of scripts/backup.sh (#1629).
#
# Sourced, never run. backup.sh calls backup_settings_load before the dump,
# then backup_record_success and backup_prune once the archive is verified and
# pushed. scripts/ci/selfhost-backup-proof.sh exercises every path.

BACKUP_SETTING_KEYS="BACKUP_AGE_RECIPIENT BACKUP_PUSH_CMD BACKUP_RETENTION_DAYS BACKUP_KEEP_MIN"
# Archive names backup.sh writes; retention never touches any other file.
BACKUP_NAME_RE='^openrisk-backup-[0-9]{8}T[0-9]{6}Z\.tar\.gz(\.age)?$'

# backup_settings_load <file>
# Reads KEY=VALUE lines for the keys above from <file>, if it exists. The value
# is everything after the first '=', taken literally: no quotes are removed and
# nothing is expanded, so the file is data, never sourced. A variable already
# set in the environment wins. The file names a command run by backup.sh,
# often as root: it is refused when anyone but its owner can write to it.
backup_settings_load() {
  local file="$1" line key value
  if [ -f "$file" ]; then
    if [ -n "$(find "$file" -prune \( -perm -g+w -o -perm -o+w \))" ]; then
      echo "$file is writable by group or others; it names a command backup.sh runs. Fix: chmod 600 $file" >&2
      return 1
    fi
    while IFS= read -r line || [ -n "$line" ]; do
      case "$line" in ''|'#'*) continue ;; esac
      key="${line%%=*}"
      value="${line#*=}"
      case " $BACKUP_SETTING_KEYS " in
        *" $key "*) ;;
        *) echo "$file: unknown setting '$key' (known: $BACKUP_SETTING_KEYS)" >&2; return 1 ;;
      esac
      if [ -z "${!key+set}" ]; then printf -v "$key" '%s' "$value"; fi
    done < "$file"
  fi
  BACKUP_AGE_RECIPIENT="${BACKUP_AGE_RECIPIENT:-}"
  BACKUP_PUSH_CMD="${BACKUP_PUSH_CMD:-}"
  BACKUP_RETENTION_DAYS="${BACKUP_RETENTION_DAYS:-30}"
  BACKUP_KEEP_MIN="${BACKUP_KEEP_MIN:-3}"
  case "$BACKUP_RETENTION_DAYS" in ''|*[!0-9]*) echo "BACKUP_RETENTION_DAYS must be a whole number of days, got '$BACKUP_RETENTION_DAYS'" >&2; return 1 ;; esac
  case "$BACKUP_KEEP_MIN" in ''|*[!0-9]*) echo "BACKUP_KEEP_MIN must be a whole number, got '$BACKUP_KEEP_MIN'" >&2; return 1 ;; esac
  if [ "$BACKUP_KEEP_MIN" -lt 1 ]; then echo "BACKUP_KEEP_MIN must be at least 1: the newest archive is always kept" >&2; return 1; fi
}

# backup_stamp_days_ago <days>: the UTC stamp, in backup.sh's format, of now
# minus <days>. GNU date, then BSD date.
backup_stamp_days_ago() {
  date -u -d "$1 days ago" +%Y%m%dT%H%M%SZ 2>/dev/null ||
    date -u -v-"$1"d +%Y%m%dT%H%M%SZ 2>/dev/null
}

# backup_record_success <dir> <archive-name>
# Writes "<epoch> <archive-name>" to <dir>/.last-success, atomically.
backup_record_success() {
  local dir="$1" name="$2" tmp
  tmp="$(mktemp "$dir/.last-success.XXXXXX")" || return 1
  if ! { printf '%s %s\n' "$(date -u +%s)" "$name" > "$tmp" && mv "$tmp" "$dir/.last-success"; }; then
    rm -f "$tmp"
    return 1
  fi
}

# backup_archives <dir>: the archive names in <dir>, one per line, unsorted.
backup_archives() {
  local path name
  for path in "$1"/openrisk-backup-*; do
    name="${path##*/}"
    if [ -f "$path" ] && [[ "$name" =~ $BACKUP_NAME_RE ]]; then printf '%s\n' "$name"; fi
  done
}

# backup_prune <dir> <days> <keep-min>
# Deletes the archives of <dir> whose stamp is older than <days>, except the
# <keep-min> newest, which are always kept whatever their age. The age is the
# UTC stamp in the name, so copying or touching a file does not change it.
# Called only after a successful backup.
backup_prune() {
  local dir="$1" days="$2" keep="$3" cutoff name stamp i=0 removed=0
  cutoff="$(backup_stamp_days_ago "$days")" || { echo "cannot compute the date $days days ago" >&2; return 1; }
  while IFS= read -r name; do
    [ -n "$name" ] || continue
    i=$((i + 1))
    [ "$i" -le "$keep" ] && continue
    stamp="${name#openrisk-backup-}"; stamp="${stamp%%.*}"
    if [[ "$stamp" < "$cutoff" ]]; then
      rm -f -- "${dir:?}/$name" || return 1
      echo "[backup] retention: removed $name (older than $days days, beyond the $keep newest)"
      removed=$((removed + 1))
    fi
  done < <(backup_archives "$dir" | sort -r)
  echo "[backup] retention: $removed archive(s) removed; kept the $keep newest and everything from the last $days days."
}
