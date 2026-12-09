#!/usr/bin/env bash
# OpenRisk — scripted proof that uploaded files survive an upgrade, a container
# recreation and a backup/restore on the self-hosted compose stack (#1502).
#
#   scripts/ci/selfhost-persistence-proof.sh               # non-destructive checks only
#   scripts/ci/selfhost-persistence-proof.sh --destructive # every scenario
#
# Run it from a clone whose deploy/selfhost holds the .env of a stack built by
# scripts/install.sh. One line per check, PASS / FAIL / SKIP with the SHA-256
# compared; the exit status is non-zero if any check failed.
#
# Without --destructive it still writes to the stack: it uploads one evidence
# record ("persistence proof c5") as the administrator and recreates the backend.
#
# ⚠️ --destructive runs `docker compose down -v` (twice) and restores backups
# over the stack: every database row and uploaded file of this stack is
# destroyed. It is meant for CI and throwaway stacks, never for a stack with
# data you want to keep.
#
# Scenarios (criteria of #1502):
#   C1  compose config: one mount on /app/uploads, none on /app/uploads/exports
#   C2  legacy layout → backup.sh → migrate-uploads.sh → new compose: files kept
#   C3  migrate-uploads.sh re-run, and re-run after an interruption: nothing changes
#   C5  docker compose up -d --force-recreate backend: evidence kept
#   C6  backup.sh → down -v → restore.sh: evidence and export kept, hashes verified
#   C8  backup.sh with a failing copy, restore.sh with a SHA-256 mismatch: non-zero
#   C7  restore.sh of a backup in the previous format (exports.tgz only)
set -euo pipefail

DESTRUCTIVE=0
[ "${1:-}" = "--destructive" ] && DESTRUCTIVE=1

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT/deploy/selfhost"
if docker compose version >/dev/null 2>&1; then DC="docker compose"; else DC="docker-compose"; fi
# shellcheck source=scripts/lib/uploads.sh
. "$ROOT/scripts/lib/uploads.sh"
uploads_init

command -v jq >/dev/null || { echo "jq is required"; exit 2; }
PORT="$(grep -E '^BACKEND_PORT=' .env | cut -d= -f2)"; PORT="${PORT:-8080}"
API="http://localhost:${PORT}/api/v1"
ADMIN_EMAIL="admin@opendefender.io" # fixed by handler.SeedAdminUser
ADMIN_PASSWORD="$(grep -E '^INITIAL_ADMIN_PASSWORD=' .env | cut -d= -f2-)"
WORK="$(mktemp -d)"
LEGACY_COMPOSE="docker-compose.legacy-proof.yml"
trap 'rm -rf "$WORK"; rm -f "$ROOT/deploy/selfhost/$LEGACY_COMPOSE"' EXIT

FAILED=0; PASSED=0; SKIPPED=0
pass() { PASSED=$((PASSED + 1)); echo "PASS  $*"; }
fail() { FAILED=$((FAILED + 1)); echo "FAIL  $*"; }
skip() { SKIPPED=$((SKIPPED + 1)); echo "SKIP  $*"; }
say()  { echo "----  $*"; }
# check <label> <expected sha> <actual sha>
check() {
  if [ -n "$2" ] && [ "$2" = "$3" ]; then pass "$1  sha256 $2 = $3"
  else fail "$1  sha256 expected=${2:-none} got=${3:-none}"; fi
}

wait_healthy() {
  for _ in $(seq 1 60); do
    curl -fsS "$API/health" >/dev/null 2>&1 && return 0
    sleep 3
  done
  echo "backend not healthy on $API" >&2; return 1
}

TOKEN=""
login() {
  local body res
  body="$(jq -n --arg e "$ADMIN_EMAIL" --arg p "$ADMIN_PASSWORD" '{email:$e,password:$p}')"
  for attempt in $(seq 1 10); do
    res="$(curl -sS -w '\n%{http_code}' -X POST "$API/auth/login" -H 'Content-Type: application/json' -d "$body")"
    [ "$(tail -1 <<<"$res")" = "429" ] || break
    sleep $((attempt * 6))
  done
  TOKEN="$(sed '$d' <<<"$res" | jq -r '.token_pair.access_token // empty')"
  [ -n "$TOKEN" ] || { echo "login gave no session (HTTP $(tail -1 <<<"$res"), keys: $(sed '$d' <<<"$res" | jq -c keys))" >&2; return 1; }
}

# upload <name> → sets EV_ID and EV_SHA
upload() {
  local f="$WORK/$1.txt"
  openssl rand -hex 4096 > "$f"
  EV_SHA="$(sha256sum < "$f" | cut -d' ' -f1)"
  EV_ID="$(curl -fsS -X POST "$API/evidence" -H "Authorization: Bearer $TOKEN" \
    -F "title=persistence proof $1" -F "file=@$f;type=text/plain" | jq -r '.id // empty')"
  [ -n "$EV_ID" ] || { echo "upload of $1 failed" >&2; return 1; }
}
download_sha() {
  curl -fsS "$API/evidence/$1/download" -H "Authorization: Bearer $TOKEN" | sha256sum | cut -d' ' -f1
}
# put_export <name> → prints the sha of a random file written under /app/uploads/exports
put_export() {
  openssl rand -hex 2048 > "$WORK/$1"
  $DC exec -T backend sh -c "mkdir -p /app/uploads/exports && cat > /app/uploads/exports/$1" < "$WORK/$1"
  sha256sum < "$WORK/$1" | cut -d' ' -f1
}
export_sha() {
  $DC exec -T backend sh -c "sha256sum < /app/uploads/exports/$1" 2>/dev/null | cut -d' ' -f1 || true
}
# Every file of the uploads volume with its hash, sorted; the marker left out.
volume_manifest() {
  helper -v "$UPLOADS_VOLUME:/data:ro" -- \
    "cd /data && find . -type f ! -name '$UPLOADS_MARKER' -exec sha256sum {} + | sort -k2"
}
# The stamp in the name sorts in time order.
latest_backup() { { find "$ROOT/backups" -name 'openrisk-backup-*.tar.gz' 2>/dev/null || true; } | sort | tail -1; }

# --- C1 ----------------------------------------------------------------------
mounts="$($DC config --format json | jq -c '[.services.backend.volumes[] | select(.target | startswith("/app/uploads")) | {source, target}]')"
if [ "$mounts" = '[{"source":"openrisk_uploads","target":"/app/uploads"}]' ]; then
  pass "C1 backend mounts under /app/uploads: $mounts"
else
  fail "C1 backend mounts under /app/uploads: $mounts"
fi

if [ "$DESTRUCTIVE" -ne 1 ]; then
  wait_healthy && login
  upload c5
  $DC up -d --force-recreate backend >/dev/null 2>&1
  wait_healthy && login
  check "C5 evidence after force-recreate" "$EV_SHA" "$(download_sha "$EV_ID")"
  for c in C2 C3 C6 C8 C7; do skip "$c destroys the stack: run with --destructive"; done
  echo "==== $PASSED passed, $FAILED failed, $SKIPPED skipped"
  [ "$FAILED" -eq 0 ]; exit
fi

# --- C2: an install of the previous layout, then the documented upgrade ------
say "C2 rebuilding the stack with the previous compose layout (down -v) ..."
sed 's#- openrisk_uploads:/app/uploads$#- openrisk_exports:/app/uploads/exports#' docker-compose.yml > "$LEGACY_COMPOSE"
grep -q 'openrisk_exports:/app/uploads/exports' "$LEGACY_COMPOSE" || { echo "could not derive the legacy compose file"; exit 2; }
$DC down -v --remove-orphans >/dev/null 2>&1
$DC -f "$LEGACY_COMPOSE" up -d >/dev/null 2>&1
wait_healthy && login
upload legacy; LEGACY_ID="$EV_ID"; LEGACY_SHA="$EV_SHA"
LEGACY_EXPORT_SHA="$(put_export legacy-export.txt)"
if volume_exists "$UPLOADS_VOLUME"; then
  fail "C2 setup: $UPLOADS_VOLUME exists on the legacy layout"
else
  say "C2 legacy stack: evidence $LEGACY_ID in the container layer, export in $UPLOADS_LEGACY_VOLUME"
fi

say "C2 upgrade step 1: scripts/backup.sh (before the migration)"
bash "$ROOT/scripts/backup.sh" > "$WORK/backup-legacy.log" 2>&1 || { cat "$WORK/backup-legacy.log"; fail "C2 backup.sh on the legacy layout exited non-zero"; }
mkdir "$WORK/b0" && tar -C "$WORK/b0" -xzf "$(latest_backup)" && tar -C "$WORK/b0" -xzf "$WORK/b0/uploads.tgz" ./exports/legacy-export.txt
if grep -q "  ./exports/legacy-export.txt$" "$WORK/b0/uploads.sha256" && [ "$(grep -c '' "$WORK/b0/uploads.sha256")" -ge 2 ]; then
  check "C2 pre-migration backup holds the legacy export" "$LEGACY_EXPORT_SHA" "$(sha256sum < "$WORK/b0/exports/legacy-export.txt" | cut -d' ' -f1)"
  pass "C2 pre-migration backup holds $(grep -c '' "$WORK/b0/uploads.sha256") files (evidence from the container layer included)"
else
  fail "C2 pre-migration backup manifest: $(cat "$WORK/b0/uploads.sha256")"
fi

say "C2 upgrade step 2: scripts/migrate-uploads.sh"
bash "$ROOT/scripts/migrate-uploads.sh" || fail "C2 migrate-uploads.sh exited non-zero"
say "C2 upgrade step 3: docker compose up -d (new compose file, backend recreated)"
$DC up -d --remove-orphans >/dev/null 2>&1
wait_healthy && login
check "C2 legacy evidence (container layer) after upgrade" "$LEGACY_SHA" "$(download_sha "$LEGACY_ID")"
check "C2 legacy export (openrisk_exports) under exports/ after upgrade" "$LEGACY_EXPORT_SHA" "$(export_sha legacy-export.txt)"

# --- C3: idempotence ---------------------------------------------------------
before="$(volume_manifest)"
bash "$ROOT/scripts/migrate-uploads.sh" > "$WORK/m2.log" 2>&1 && rc=0 || rc=$?
after="$(volume_manifest)"
if [ "$rc" -eq 0 ] && [ "$before" = "$after" ] && grep -q "already migrated" "$WORK/m2.log"; then
  pass "C3 second run: exit 0, volume unchanged ($(grep -c '' <<<"$after") files, manifest sha256 $(sha256sum <<<"$after" | cut -c1-16))"
else
  fail "C3 second run: exit $rc, volume changed or no 'already migrated'"
fi
# An interrupted run left no marker, and a file of the same name was written
# since: the re-run must keep the newer file.
helper -v "$UPLOADS_VOLUME:/data" -- "rm /data/$UPLOADS_MARKER && echo newer > /data/exports/legacy-export.txt"
before="$(volume_manifest)"
bash "$ROOT/scripts/migrate-uploads.sh" > "$WORK/m3.log" 2>&1 && rc=0 || rc=$?
after="$(volume_manifest)"
if [ "$rc" -eq 0 ] && [ "$before" = "$after" ] && uploads_migrated; then
  pass "C3 re-run after interruption: exit 0, newer file kept, volume unchanged, marker rewritten"
else
  fail "C3 re-run after interruption: exit $rc; diff: $(diff <(echo "$before") <(echo "$after") || true)"
fi

# --- C5 ----------------------------------------------------------------------
upload c5; C5_ID="$EV_ID"; C5_SHA="$EV_SHA"
$DC up -d --force-recreate backend >/dev/null 2>&1
wait_healthy && login
check "C5 evidence after force-recreate" "$C5_SHA" "$(download_sha "$C5_ID")"

# --- C6 ----------------------------------------------------------------------
C6_EXPORT_SHA="$(put_export c6-export.txt)"
bash "$ROOT/scripts/backup.sh" > "$WORK/backup.log" 2>&1 || { cat "$WORK/backup.log"; fail "C6 backup.sh exited non-zero"; }
BACKUP="$(latest_backup)"
say "C6 $(grep 'uploads.tgz:' "$WORK/backup.log")"
say "C6 destroying the stack with its volumes (down -v) ..."
$DC down -v --remove-orphans >/dev/null 2>&1
volume_exists "$UPLOADS_VOLUME" && fail "C6 $UPLOADS_VOLUME survived down -v"
bash "$ROOT/scripts/restore.sh" "$BACKUP" > "$WORK/restore.log" 2>&1 || { cat "$WORK/restore.log"; fail "C6 restore.sh exited non-zero"; }
wait_healthy && login
check "C6 evidence after restore on a fresh stack" "$C5_SHA" "$(download_sha "$C5_ID")"
check "C6 legacy evidence after restore on a fresh stack" "$LEGACY_SHA" "$(download_sha "$LEGACY_ID")"
check "C6 export after restore on a fresh stack" "$C6_EXPORT_SHA" "$(export_sha c6-export.txt)"
if v="$(grep -E '^\[restore\] [0-9]+ files restored, [0-9]+ SHA-256 verified' "$WORK/restore.log")"; then
  pass "C6 restore.sh printed: ${v#\[restore\] }"
else
  fail "C6 restore.sh did not print the number of hashes verified"
fi

# --- C8 ----------------------------------------------------------------------
if OPENRISK_HELPER_IMAGE=localhost:1/openrisk-proof-none bash "$ROOT/scripts/backup.sh" "$WORK/bad" > "$WORK/b8.log" 2>&1; then
  fail "C8 backup.sh with a failing copy exited 0"
else
  pass "C8 backup.sh with a failing copy exited non-zero: $(grep -E 'FAILED|cannot run' "$WORK/b8.log")"
fi
mkdir "$WORK/t8" && tar -C "$WORK/t8" -xzf "$BACKUP"
# Alter one character of the first hash.
awk 'NR == 1 { c = substr($0, 1, 1); $0 = (c == "0" ? "1" : "0") substr($0, 2) } 1' \
  "$WORK/t8/uploads.sha256" > "$WORK/t8/m" && mv "$WORK/t8/m" "$WORK/t8/uploads.sha256"
tar -C "$WORK/t8" -czf "$WORK/tampered.tar.gz" .
if bash "$ROOT/scripts/restore.sh" "$WORK/tampered.tar.gz" > "$WORK/r8.log" 2>&1; then
  fail "C8 restore.sh with a SHA-256 mismatch exited 0"
else
  pass "C8 restore.sh with a SHA-256 mismatch exited non-zero: $(grep FAILED "$WORK/r8.log")"
fi

# --- C7 ----------------------------------------------------------------------
mkdir -p "$WORK/t7/x"
tar -C "$WORK/t7" -xzf "$BACKUP" && rm "$WORK/t7/uploads.tgz" "$WORK/t7/uploads.sha256"
openssl rand -hex 2048 > "$WORK/t7/x/c7-export.txt"
C7_SHA="$(sha256sum < "$WORK/t7/x/c7-export.txt" | cut -d' ' -f1)"
tar -C "$WORK/t7/x" -czf "$WORK/t7/exports.tgz" . && rm -r "$WORK/t7/x"
tar -C "$WORK/t7" -czf "$WORK/legacy-format.tar.gz" .
if bash "$ROOT/scripts/restore.sh" "$WORK/legacy-format.tar.gz" > "$WORK/r7.log" 2>&1; then
  wait_healthy
  check "C7 previous-format backup: export restored under /app/uploads/exports, exit 0" "$C7_SHA" "$(export_sha c7-export.txt)"
else
  cat "$WORK/r7.log"; fail "C7 restore.sh of a previous-format backup exited non-zero"
fi

echo "==== $PASSED passed, $FAILED failed, $SKIPPED skipped"
[ "$FAILED" -eq 0 ]
