#!/usr/bin/env bash
# shellcheck disable=SC2012 # every name it lists is one it made: ls is safe
# OpenRisk — scripted proof of the scheduled, encrypted, retained backups (#1629).
#
#   scripts/ci/selfhost-backup-proof.sh               # every check but the restore
#   scripts/ci/selfhost-backup-proof.sh --destructive # also C3's down -v + restore
#
# Run it from a clone whose deploy/selfhost holds the .env of a running stack
# built by scripts/install.sh, as a user with passwordless sudo, systemd running
# the machine, and age installed. One line per check, PASS / FAIL; the exit
# status is non-zero if any check failed.
#
# It installs and removes the openrisk-backup systemd timer and cron file, and
# writes archives into throwaway directories of the clone, never into backups/.
# ⚠️ --destructive runs `docker compose down -v` and restores a backup over the
# stack: meant for CI and throwaway stacks only.
#
# Criteria of #1629:
#   C1  backup-schedule.sh install twice: one timer at 02:00 UTC (and the cron fallback)
#   C2  retention: after a success only archives > 30 days beyond the 3 newest go;
#       after a failure nothing goes
#   C3  BACKUP_AGE_RECIPIENT: only a .tar.gz.age is written, it decrypts and restores
#   C4  BACKUP_PUSH_CMD without a recipient: refused before the dump, naming it
#   C5  BACKUP_PUSH_CMD=false: backup.sh exits non-zero, .last-success untouched
#   C6  backup-status.sh: non-zero and the age past 26 h, or missing; zero when recent
set -euo pipefail

DESTRUCTIVE=0
[ "${1:-}" = "--destructive" ] && DESTRUCTIVE=1

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"
command -v age >/dev/null || { echo "age is required (apt install age)"; exit 2; }
[ ! -e deploy/selfhost/backup.env ] || { echo "deploy/selfhost/backup.env exists: it would change what is proven here"; exit 2; }
if [ "$(id -u)" = 0 ]; then SUDO=(); else SUDO=(sudo -n); fi

WORK="$(mktemp -d "$ROOT/.backup-proof.XXXXXX")"
cleanup() {
  rm -rf "$WORK"
  "${SUDO[@]}" "$ROOT/scripts/backup-schedule.sh" uninstall >/dev/null 2>&1 || true
}
trap cleanup EXIT

FAILED=0; PASSED=0
pass() { PASSED=$((PASSED + 1)); echo "PASS  $*"; }
fail() { FAILED=$((FAILED + 1)); echo "FAIL  $*"; }
say()  { echo "----  $*"; }
stamp() { date -u -d "$1 days ago" +%Y%m%dT%H%M%SZ; }
# seed <dir>: four archives 35 to 50 days old, one a day old, one unrelated file.
seed() {
  mkdir -p "$1"
  for d in 50 45 40 35 1; do : > "$1/openrisk-backup-$(stamp "$d").tar.gz"; done
  : > "$1/notes.txt"
}
listing() { (cd "$1" && ls -1A | { grep -v '^\.lock$' || true; } | sort); }
# run_backup <log> <out-dir> [VAR=value...]: backup.sh with a clean settings env.
run_backup() {
  local log="$1" out="$2"; shift 2
  env -u BACKUP_AGE_RECIPIENT -u BACKUP_PUSH_CMD -u BACKUP_RETENTION_DAYS -u BACKUP_KEEP_MIN \
    "$@" "$ROOT/scripts/backup.sh" "$out" > "$log" 2>&1
}

age-keygen -o "$WORK/key" 2>/dev/null
RECIPIENT="$(age-keygen -y "$WORK/key")"

# --- C1 -------------------------------------------------------------------
say "C1 backup-schedule.sh install, twice, with systemd"
"${SUDO[@]}" "$ROOT/scripts/backup-schedule.sh" install >/dev/null
"${SUDO[@]}" "$ROOT/scripts/backup-schedule.sh" install
timers="$(systemctl list-timers --all --no-legend 'openrisk-backup*' | wc -l)"
calendar="$(systemctl show -p TimersCalendar --value openrisk-backup.timer)"
echo "      list-timers: $(systemctl list-timers --all --no-legend 'openrisk-backup*')"
echo "      TimersCalendar: $calendar"
OWNER="$(stat -c %U "$ROOT")"
job_user="$(systemctl show -p User --value openrisk-backup.service)"
if [ "$timers" = 1 ] && grep -q '02:00:00 UTC' <<<"$calendar" && systemctl is-enabled -q openrisk-backup.timer; then
  pass "C1 one enabled timer after two installs, OnCalendar 02:00:00 UTC"
else fail "C1 expected one enabled timer at 02:00 UTC, got $timers timer(s): $calendar"; fi
if [ "$job_user" = "$OWNER" ] && [ "$OWNER" != root ]; then
  pass "C1 the service runs as $job_user, the clone's owner, not root"
else fail "C1 the service runs as '$job_user', expected the clone's owner $OWNER (not root)"; fi

say "C1 cron fallback (BACKUP_SCHEDULER=cron), twice"
"${SUDO[@]}" mkdir -p /etc/cron.d
"${SUDO[@]}" env BACKUP_SCHEDULER=cron "$ROOT/scripts/backup-schedule.sh" install >/dev/null
"${SUDO[@]}" env BACKUP_SCHEDULER=cron "$ROOT/scripts/backup-schedule.sh" install
jobs="$(grep -c 'scripts/backup.sh' /etc/cron.d/openrisk-backup || true)"
cat /etc/cron.d/openrisk-backup | sed 's/^/      /'
if [ "$jobs" = 1 ] && grep -qx 'CRON_TZ=UTC' /etc/cron.d/openrisk-backup &&
   grep -q "^0 2 \* \* \* $OWNER $ROOT/scripts/backup.sh " /etc/cron.d/openrisk-backup &&
   [ ! -e /etc/systemd/system/openrisk-backup.timer ] &&
   [ "$(systemctl list-timers --all --no-legend 'openrisk-backup*' | wc -l)" = 0 ]; then
  pass "C1 one cron job at 0 2 * * * CRON_TZ=UTC as $OWNER, and the systemd timer it replaced is gone"
else fail "C1 cron fallback: $jobs job line(s), or the systemd timer is still there"; fi
"${SUDO[@]}" "$ROOT/scripts/backup-schedule.sh" uninstall >/dev/null
if [ ! -e /etc/cron.d/openrisk-backup ] && [ ! -e /etc/systemd/system/openrisk-backup.timer ]; then
  pass "C1 uninstall leaves no schedule"
else fail "C1 uninstall left a schedule behind"; fi

# --- C4 -------------------------------------------------------------------
say "C4 BACKUP_PUSH_CMD set, no BACKUP_AGE_RECIPIENT"
OUT4="$WORK/c4"
if run_backup "$WORK/c4.log" "$OUT4" BACKUP_PUSH_CMD="touch $WORK/c4.pushed"; then
  fail "C4 backup.sh succeeded without a recipient"
elif grep -q 'BACKUP_AGE_RECIPIENT' "$WORK/c4.log" && ! grep -q 'dumping database' "$WORK/c4.log" &&
     [ ! -e "$WORK/c4.pushed" ] && [ ! -e "$OUT4" ]; then
  pass "C4 refused before the dump: $(grep FAILED "$WORK/c4.log" | cut -c1-110)..."
else cat "$WORK/c4.log"; fail "C4 failed, but not before the dump or without naming BACKUP_AGE_RECIPIENT"; fi

# --- C5 + C2 (failure path) ------------------------------------------------
say "C5 BACKUP_PUSH_CMD=false, with a recipient, over old archives"
OUT5="$WORK/c5"
seed "$OUT5"
echo "1000000000 openrisk-backup-previous.tar.gz.age" > "$OUT5/.last-success"
before="$(listing "$OUT5")"
if run_backup "$WORK/c5.log" "$OUT5" BACKUP_AGE_RECIPIENT="$RECIPIENT" BACKUP_PUSH_CMD=false; then
  fail "C5 backup.sh exited 0 although BACKUP_PUSH_CMD failed"
else
  grep FAILED "$WORK/c5.log" | sed 's/^/      /'
  if [ "$(cat "$OUT5/.last-success")" = "1000000000 openrisk-backup-previous.tar.gz.age" ]; then
    pass "C5 non-zero exit, .last-success unchanged"
  else fail "C5 .last-success was rewritten by a failed backup"; fi
  after="$(listing "$OUT5" | grep -v '\.tar\.gz\.age$' || true)"
  if [ "$before" = "$after" ]; then pass "C2 failed backup: none of the 5 old archives removed"
  else fail "C2 failed backup removed files: before=[$before] after=[$after]"; fi
fi

# --- C2 (success path) + C3 ------------------------------------------------
say "C2+C3 encrypted, pushed backup over 4 archives > 30 days and 1 newer"
OUT2="$WORK/c2"; PUSHED="$WORK/pushed"
seed "$OUT2"; mkdir -p "$PUSHED"
# The two newest seeded archives (1 and 35 days) are the ones the 3-newest rule keeps.
kept_seeded="$(cd "$OUT2" && ls -1 openrisk-backup-*.tar.gz | sort -r | head -2)"
if run_backup "$WORK/c2.log" "$OUT2" BACKUP_AGE_RECIPIENT="$RECIPIENT" BACKUP_PUSH_CMD="cp \"\$1\" $PUSHED/"; then
  grep -E 'wrote|pushed|retention' "$WORK/c2.log" | sed 's/^/      /'
  new="$(cd "$OUT2" && ls -1 openrisk-backup-*.tar.gz.age 2>/dev/null || true)"
  expected="$(printf '%s\n' "$new" "$kept_seeded" notes.txt | sort)"
  got="$(listing "$OUT2" | { grep -v '^\.last-success$' || true; })"
  if [ -n "$new" ] && [ "$expected" = "$got" ]; then
    pass "C2 kept the new archive, the 1-day and the 35-day one (3 newest) and notes.txt; removed the 40, 45 and 50-day ones"
  else fail "C2 expected [$expected] got [$got]"; fi
  if [ -n "$new" ] && [ "$(wc -l <<<"$new")" = 1 ] && ! compgen -G "$OUT2/.*.partial" >/dev/null &&
     [ ! -e "$OUT2/${new%.age}" ]; then
    pass "C3 one $new written, no plaintext twin, no partial file"
  else fail "C3 unexpected files: $(listing "$OUT2" | tr '\n' ' ')"; fi
  if [ "$(head -c 21 "$OUT2/$new")" = "age-encryption.org/v1" ] && cmp -s "$OUT2/$new" "$PUSHED/$new"; then
    pass "C3 the archive is an age file and BACKUP_PUSH_CMD received it byte for byte"
  else fail "C3 the archive is not an age file, or the pushed copy differs"; fi
  if read -r _ name < "$OUT2/.last-success" && [ "$name" = "$new" ]; then
    pass "C5 .last-success names $new after a verified, pushed backup"
  else fail "C5 .last-success does not name $new"; fi
  if ! "$ROOT/scripts/restore.sh" "$OUT2/$new" > "$WORK/c3-refused.log" 2>&1 && grep -q 'age -d' "$WORK/c3-refused.log"; then
    pass "C3 restore.sh refuses the encrypted file and says how to decrypt it"
  else fail "C3 restore.sh did not refuse the .age file"; fi
  if age -d -i "$WORK/key" -o "$WORK/decrypted.tar.gz" "$OUT2/$new" &&
     tar -tzf "$WORK/decrypted.tar.gz" > "$WORK/decrypted.list" && grep -qx './database.sql' "$WORK/decrypted.list"; then
    pass "C3 decrypts with the private key into an archive holding database.sql"
    if [ "$DESTRUCTIVE" = 1 ]; then
      cd deploy/selfhost
      if docker compose version >/dev/null 2>&1; then DC="docker compose"; else DC="docker-compose"; fi
      users_before="$($DC exec -T db psql -U openrisk -d openrisk -tAc 'SELECT count(*) FROM users')"
      $DC down -v >/dev/null 2>&1
      cd "$ROOT"
      if ./scripts/restore.sh "$WORK/decrypted.tar.gz" > "$WORK/c3-restore.log" 2>&1; then
        port="$(grep -E '^BACKEND_PORT=' deploy/selfhost/.env | cut -d= -f2)"; port="${port:-8080}"
        healthy=0
        for _ in $(seq 1 60); do
          if curl -fsS "http://localhost:$port/api/v1/health" >/dev/null 2>&1; then healthy=1; break; fi
          sleep 3
        done
        users_after="$(cd deploy/selfhost && $DC exec -T db psql -U openrisk -d openrisk -tAc 'SELECT count(*) FROM users')"
        if [ "$healthy" = 1 ] && [ "$users_after" = "$users_before" ]; then
          pass "C3 down -v, restore.sh of the decrypted archive: healthy, users $users_before = $users_after"
        else fail "C3 after restore: healthy=$healthy users before=$users_before after=$users_after"; fi
      else cat "$WORK/c3-restore.log"; fail "C3 restore.sh of the decrypted archive failed"; fi
    fi
  else fail "C3 the archive did not decrypt with the private key"; fi
else
  cat "$WORK/c2.log"; fail "C2/C3 the encrypted, pushed backup failed"
fi

# --- C2 (recent archives beyond the 3 newest) --------------------------------
say "C2 backup_prune over 1, 2, 5, 10, 35 and 40-day archives"
OUTP="$WORK/c2p"; mkdir -p "$OUTP"
for d in 40 35 10 5 2 1; do : > "$OUTP/openrisk-backup-$(stamp "$d").tar.gz"; done
recent="$(cd "$OUTP" && ls -1 | sort -r | head -4)"
# shellcheck source=scripts/lib/backup-settings.sh
. "$ROOT/scripts/lib/backup-settings.sh"
backup_prune "$OUTP" 30 3 >/dev/null
if [ "$(listing "$OUTP")" = "$(sort <<<"$recent")" ]; then
  pass "C2 every archive of the last 30 days kept (4, more than the 3 newest); the 35 and 40-day ones removed"
else fail "C2 expected [$recent] got [$(listing "$OUTP")]"; fi

# --- C6 -------------------------------------------------------------------
say "C6 backup-status.sh"
OUT6="$WORK/c6"; mkdir -p "$OUT6"
if out="$("$ROOT/scripts/backup-status.sh" "$OUT6")"; then fail "C6 exit 0 with no .last-success"
else pass "C6 missing .last-success: non-zero ($out)"; fi
echo "$(( $(date -u +%s) - 27 * 3600 )) openrisk-backup-old.tar.gz.age" > "$OUT6/.last-success"
if out="$("$ROOT/scripts/backup-status.sh" "$OUT6")"; then fail "C6 exit 0 for a 27-hour-old backup ($out)"
elif grep -q '27h' <<<"$out"; then pass "C6 27 hours old: non-zero, prints the age ($out)"
else fail "C6 non-zero but the age is not printed ($out)"; fi
echo "$(( $(date -u +%s) - 3600 )) openrisk-backup-new.tar.gz.age" > "$OUT6/.last-success"
if out="$("$ROOT/scripts/backup-status.sh" "$OUT6")"; then pass "C6 1 hour old: exit 0 ($out)"
else fail "C6 non-zero for a 1-hour-old backup ($out)"; fi

echo
echo "$PASSED passed, $FAILED failed"
[ "$FAILED" = 0 ]
