#!/usr/bin/env bash
# Installs the pull deployer for the current user (#1246). Running it twice
# changes nothing the second time.
#
#   ops/deploy/install.sh [dev] [staging]      # default: dev staging
#
# - copies pull-deploy.sh to ~/.local/libexec/openrisk-deploy/, so the timer
#   never runs a script from a checkout that a branch switch can change;
# - copies the systemd user units to ~/.config/systemd/user/;
# - creates ~/.config/openrisk-deploy/ (0700) and a deploy.conf template, never
#   overwriting one that exists;
# - reloads systemd only when a unit changed, and enables the timers.
#
# It stores no token. Put a classic token with read:packages (and
# repo_deployment for the deployment statuses) in
# ~/.config/openrisk-deploy/token, mode 600. See ops/deploy/README.md.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
envs=("$@")
[ "${#envs[@]}" -gt 0 ] || envs=(dev staging)
for e in "${envs[@]}"; do
  case "$e" in dev|staging) ;; *) echo "usage: $0 [dev] [staging]" >&2; exit 2 ;; esac
done

bin_dir="$HOME/.local/libexec/openrisk-deploy"
unit_dir="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
conf_dir="${XDG_CONFIG_HOME:-$HOME/.config}/openrisk-deploy"
changed_units=false

# install_if_changed <src> <dest> <mode>: prints what it did.
install_if_changed() {
  if [ -f "$2" ] && cmp -s "$1" "$2"; then
    echo "unchanged  $2"
    return 1
  fi
  install -D -m "$3" "$1" "$2" || { echo "error: could not install $2" >&2; exit 1; }
  echo "installed  $2"
}

install_if_changed "$here/pull-deploy.sh" "$bin_dir/pull-deploy.sh" 0755 || true
for unit in openrisk-deploy@.service openrisk-deploy@.timer; do
  if install_if_changed "$here/systemd/$unit" "$unit_dir/$unit" 0644; then changed_units=true; fi
done

install -d -m 0700 "$conf_dir"
if [ -f "$conf_dir/deploy.conf" ]; then
  echo "kept       $conf_dir/deploy.conf"
else
  cat > "$conf_dir/deploy.conf" <<'EOF'
# OpenRisk pull deployer (#1246). KEY=VALUE, read as data, never sourced.
# The env files hold the stack secrets (see .env.example, .env.staging.example).
OPENRISK_DEPLOY_DEV_ENV_FILE=
OPENRISK_DEPLOY_STAGING_ENV_FILE=
# Seconds to wait for /api/v1/health after a switch.
#OPENRISK_DEPLOY_HEALTH_TIMEOUT=180
# Replaces the minimal smoke check; runs with OPENRISK_BASE_URL set.
#OPENRISK_DEPLOY_SMOKE_CMD=
EOF
  chmod 600 "$conf_dir/deploy.conf"
  echo "created    $conf_dir/deploy.conf (fill in the env files)"
fi

if $changed_units; then
  systemctl --user daemon-reload
  echo "reloaded   systemd user units"
fi
for e in "${envs[@]}"; do
  if systemctl --user is-enabled --quiet "openrisk-deploy@${e}.timer" 2>/dev/null \
    && systemctl --user is-active --quiet "openrisk-deploy@${e}.timer"; then
    echo "enabled    openrisk-deploy@${e}.timer (already)"
  else
    systemctl --user enable --now "openrisk-deploy@${e}.timer"
    echo "enabled    openrisk-deploy@${e}.timer"
  fi
done

if [ "$(loginctl show-user "$USER" -p Linger --value 2>/dev/null)" != yes ]; then
  echo "note: lingering is off, so the timers stop when you log out: loginctl enable-linger $USER"
fi
[ -f "$conf_dir/token" ] || echo "note: no $conf_dir/token yet: pulls are anonymous and no deployment status is posted"
