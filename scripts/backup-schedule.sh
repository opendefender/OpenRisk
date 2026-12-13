#!/usr/bin/env bash
# OpenRisk — run scripts/backup.sh every night at 02:00 UTC (#1629).
#
#   sudo ./scripts/backup-schedule.sh install     # idempotent: run it again at will
#   sudo ./scripts/backup-schedule.sh uninstall
#   ./scripts/backup-schedule.sh status
#
# Installs a systemd timer (openrisk-backup.timer) when systemd runs the
# machine, otherwise a cron file (/etc/cron.d/openrisk-backup). Installing one
# removes the other, so exactly one schedule exists. BACKUP_SCHEDULER=cron
# forces the cron file on a systemd machine.
#
# The job runs backup.sh from this clone as the user who owns the clone, never
# as root: root running files that user can edit would hand that user root.
# That user must be able to run docker (the docker group). Output goes to
# backups/ of the clone. Encryption, the off-site push and
# retention are read by backup.sh from deploy/selfhost/backup.env, so changing
# them needs no reinstall. A missed run (machine off at 02:00) runs at the next
# boot with systemd; cron skips it. backup-status.sh tells you either way.
set -euo pipefail

HERE="$(cd "$(dirname "$0")/.." && pwd)"
UNIT=openrisk-backup
SYSTEMD_DIR=/etc/systemd/system
CRON_FILE=/etc/cron.d/openrisk-backup
LOG_FILE="$HERE/backups/backup.log"

fail() { echo "[backup-schedule] FAILED: $*" >&2; exit 1; }
usage() { echo "usage: $0 install|uninstall|status" >&2; exit 2; }

has_systemd() { [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; }
scheduler() {
  case "${BACKUP_SCHEDULER:-}" in
    systemd) has_systemd || fail "BACKUP_SCHEDULER=systemd but systemd is not running this machine"; echo systemd ;;
    cron) echo cron ;;
    '') if has_systemd; then echo systemd; else echo cron; fi ;;
    *) fail "BACKUP_SCHEDULER must be systemd or cron, got '$BACKUP_SCHEDULER'" ;;
  esac
}
need_root() { [ "$(id -u)" = 0 ] || fail "$1 writes to /etc: run it with sudo"; }

# A path with a space or a quote would need escaping in both unit and cron
# syntax; refuse it rather than write a schedule that runs something else.
case "$HERE" in *[!A-Za-z0-9/._+-]*) fail "the clone path '$HERE' has characters a unit or cron file cannot carry safely; move the clone" ;; esac

# The clone's owner, who runs the job. Root only when root owns the clone.
job_user() {
  local u
  u="$(stat -c %U "$HERE")" || fail "reading the owner of $HERE"
  if [ "$u" != root ]; then
    case " $(id -nG "$u") " in
      *" docker "*) ;;
      *) fail "$u owns $HERE but is not in the docker group, so the job could not reach docker. Fix: usermod -aG docker $u" ;;
    esac
  fi
  printf '%s' "$u"
}

remove_systemd() {
  if has_systemd; then
    systemctl disable --now "$UNIT.timer" >/dev/null 2>&1 || true
  fi
  if [ -e "$SYSTEMD_DIR/$UNIT.timer" ] || [ -e "$SYSTEMD_DIR/$UNIT.service" ]; then
    rm -f "$SYSTEMD_DIR/$UNIT.timer" "$SYSTEMD_DIR/$UNIT.service"
    if has_systemd; then systemctl daemon-reload; fi
    echo "[backup-schedule] removed the systemd timer $UNIT.timer"
  fi
}
remove_cron() {
  if [ -e "$CRON_FILE" ]; then
    rm -f "$CRON_FILE"
    echo "[backup-schedule] removed $CRON_FILE"
  fi
}

install_systemd() {
  umask 022
  cat > "$SYSTEMD_DIR/$UNIT.service" <<UNITEOF
# Written by $HERE/scripts/backup-schedule.sh (#1629). Rewritten on every install.
[Unit]
Description=OpenRisk nightly backup (scripts/backup.sh)
Wants=docker.service
After=docker.service

[Service]
Type=oneshot
User=$JOB_USER
WorkingDirectory=$HERE
ExecStart=$HERE/scripts/backup.sh
UNITEOF
  cat > "$SYSTEMD_DIR/$UNIT.timer" <<UNITEOF
# Written by $HERE/scripts/backup-schedule.sh (#1629). Rewritten on every install.
[Unit]
Description=OpenRisk nightly backup at 02:00 UTC

[Timer]
OnCalendar=*-*-* 02:00:00 UTC
Persistent=true
Unit=$UNIT.service

[Install]
WantedBy=timers.target
UNITEOF
  systemctl daemon-reload
  local out
  out="$(systemctl enable --now "$UNIT.timer" 2>&1)" || fail "systemctl enable --now $UNIT.timer: $out"
  echo "[backup-schedule] ✅ systemd timer $UNIT.timer: every day at 02:00 UTC, runs $HERE/scripts/backup.sh as $JOB_USER"
  echo "[backup-schedule] logs: journalctl -u $UNIT.service"
}

install_cron() {
  umask 022
  local tmp
  tmp="$(mktemp "$CRON_FILE.XXXXXX")"
  cat > "$tmp" <<CRONEOF
# Written by $HERE/scripts/backup-schedule.sh (#1629). Rewritten on every install.
CRON_TZ=UTC
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
0 2 * * * $JOB_USER $HERE/scripts/backup.sh >> $LOG_FILE 2>&1
CRONEOF
  chmod 0644 "$tmp"
  mv "$tmp" "$CRON_FILE"
  echo "[backup-schedule] ✅ $CRON_FILE: every day at 02:00 UTC, runs $HERE/scripts/backup.sh as $JOB_USER"
  echo "[backup-schedule] logs: $LOG_FILE"
  if [ "$(date +%z)" != "+0000" ]; then
    echo "[backup-schedule] note: this machine's clock is not UTC ($(date +%Z)). The file sets CRON_TZ=UTC, but not every cron honours it: check man 5 crontab, or the job runs at 02:00 local time."
  fi
}

[ $# -eq 1 ] || usage
case "$1" in
  install)
    need_root install
    [ -x "$HERE/scripts/backup.sh" ] || fail "$HERE/scripts/backup.sh is missing or not executable"
    S="$(scheduler)"
    JOB_USER="$(job_user)"
    # The job's output directory and log, owned by the job's user.
    # Root would chmod and chown the target of a symlink planted there.
    [ ! -L "$HERE/backups" ] || fail "$HERE/backups is a symbolic link: make it a real directory"
    install -d -m 0700 -o "$JOB_USER" "$HERE/backups" || fail "creating $HERE/backups"
    # The new schedule is in place before the other is removed: a failed
    # install never leaves the machine with no schedule.
    if [ "$S" = systemd ]; then
      install_systemd
      remove_cron
    else
      [ -d "$(dirname "$CRON_FILE")" ] || fail "$(dirname "$CRON_FILE") does not exist: install cron (cronie or cron) first"
      install_cron
      remove_systemd
    fi
    ;;
  uninstall)
    need_root uninstall
    remove_systemd
    remove_cron
    echo "[backup-schedule] ✅ no backup schedule installed"
    ;;
  status)
    found=0
    if [ -e "$SYSTEMD_DIR/$UNIT.timer" ]; then
      found=1
      echo "[backup-schedule] systemd timer $SYSTEMD_DIR/$UNIT.timer"
      if has_systemd; then systemctl list-timers --all "$UNIT.timer" --no-pager || true; fi
    fi
    if [ -e "$CRON_FILE" ]; then
      found=1
      echo "[backup-schedule] cron file $CRON_FILE:"
      grep -v '^#' "$CRON_FILE"
    fi
    [ "$found" = 1 ] || { echo "[backup-schedule] no backup schedule installed"; exit 1; }
    ;;
  *) usage ;;
esac
