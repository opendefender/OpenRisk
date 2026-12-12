#!/usr/bin/env bash
# Tests ops/deploy/pull-deploy.sh and ops/deploy/install.sh (#1246) without a
# daemon, a registry or GitHub: docker, curl, git, systemctl and loginctl are
# stubs that record every call. A stack is "healthy" when /health reports the
# commit labelled on the backend image that compose last started, unless the
# image is listed as bad.
#
#   ops/deploy/pull-deploy.test.sh
# shellcheck disable=SC2016 # bash -c and jq programs read their own arguments
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
deploy="${here}/pull-deploy.sh"
install_sh="${here}/install.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

FAKE="$work/fake"
mkdir -p "$FAKE" "$work/bin" "$work/home/.config/openrisk-deploy"
export FAKE HOME="$work/home"
export XDG_CONFIG_HOME="$HOME/.config" XDG_STATE_HOME="$HOME/.local/state" XDG_DATA_HOME="$HOME/.local/share"
export OPENRISK_DEPLOY_IMAGE_PREFIX=reg.test/opendefender/openrisk
export OPENRISK_DEPLOY_GITHUB_API=https://api.test
export OPENRISK_DEPLOY_HEALTH_TIMEOUT=2
unset DOCKER_HOST
conf="$HOME/.config/openrisk-deploy"
printf 'OPENRISK_DEPLOY_DEV_ENV_FILE=%s\nOPENRISK_DEPLOY_STAGING_ENV_FILE="%s"\n' "$work/dev.env" "$work/staging.env" > "$conf/deploy.conf"
: > "$work/dev.env"; : > "$work/staging.env"; chmod 600 "$conf/deploy.conf"
TOKEN="ghp_TESTTOKENtesttoken0123456789abcdefXYZ"
printf '%s\n' "$TOKEN" > "$conf/token"; chmod 600 "$conf/token"
echo "read:packages, repo_deployment" > "$FAKE/scopes"
: > "$FAKE/reg"; : > "$FAKE/bad"; : > "$FAKE/calls"; : > "$FAKE/github"
: > "$FAKE/offbranch"; : > "$FAKE/unpullable"; : > "$FAKE/nosmoke"; : > "$FAKE/noservices"

# --- stubs -----------------------------------------------------------------
cat > "$work/bin/docker" <<'EOF'
#!/usr/bin/env bash
printf 'docker %s\n' "$*" >> "$FAKE/calls"
case "$1" in
  context) echo unix:///fake.sock ;;
  info) echo 27.0.0 ;;
  login) [ "$(cat)" = "$(cat "$HOME/.config/openrisk-deploy/token")" ] || exit 1
         [ -n "$DOCKER_CONFIG" ] && [ "$DOCKER_CONFIG" != "$HOME/.docker" ] || exit 1 ;;
  pull) ref="${*: -1}"; ! grep -qx "${ref#*@}" "$FAKE/unpullable" && grep -q "${ref#*@}" "$FAKE/reg" ;;
  buildx) ref="$4" fmt="$6"
    if [[ "$ref" == *@* ]]; then line="$(awk -v d="${ref#*@}" '$2==d' "$FAKE/reg" | tail -n1)"
    else line="$(awk -v r="$ref" '$1==r' "$FAKE/reg" | tail -n1)"; fi
    [ -n "$line" ] || exit 1
    read -r _ digest rev <<< "$line"
    case "$fmt" in *Digest*) echo "$digest" ;; *) printf '{"org.opencontainers.image.revision":"%s"}\n' "$rev" ;; esac ;;
  compose)
    shift; project="" override="" dir=""
    while [ "$#" -gt 0 ]; do
      case "$1" in
        --project-name) project="$2"; shift 2 ;;
        --file) override="$2"; shift 2 ;;
        --project-directory) dir="$2"; shift 2 ;;
        --env-file) shift 2 ;;
        *) break ;;
      esac
    done
    case "$1" in
      config) [[ "$override" == *override* ]] && exit 9   # the check reads the commit's file alone
              [ -e "$FAKE/badenv" ] && { echo 'failed to read dev.env: line 2: unterminated quoted value "SuperSecretValue42' >&2; exit 1; }
              grep -qx "$(cat "$dir/.git/FAKE_HEAD")" "$FAKE/noservices" && { echo db; exit 0; }
              [ "$project" = openrisk-dev ] && printf 'db\nredis\nbackend\nfrontend\n' || printf 'postgres-staging\nbackend-staging\nfrontend-staging\n' ;;
      up) grep -q '!reset null' "$override" || exit 1
          sed -n 's/.*openrisk-backend@//p' "$override" > "$FAKE/running-$project" ;;
      port) case "$project/$3" in
              openrisk-dev/8080) echo 0.0.0.0:18080 ;; openrisk-dev/5173) echo 0.0.0.0:15173 ;;
              openrisk-staging/8080) echo 0.0.0.0:18082 ;; openrisk-staging/5173) echo 0.0.0.0:13001 ;;
            esac ;;
    esac ;;
esac
EOF
cat > "$work/bin/curl" <<'EOF'
#!/usr/bin/env bash
printf 'curl %s\n' "$*" >> "$FAKE/calls"
url="${*: -1}" data=""
for ((i=1; i<=$#; i++)); do [ "${!i}" = --data-binary ] && { j=$((i+1)); data="${!j}"; }; done
health() { # <project>
  local d rev; d="$(cat "$FAKE/running-$1" 2>/dev/null)"
  rev="$(awk -v d="$d" '$2==d {print $3}' "$FAKE/reg" | tail -n1)"
  grep -qx "$d" "$FAKE/bad" && rev=0000000000000000000000000000000000000000
  printf '{"status":"UP","commit":"%s"}\n' "$rev"
}
case "$url" in
  */rate_limit) grep -q "Authorization: token $(cat "$HOME/.config/openrisk-deploy/token")" || exit 1
    printf 'HTTP/2 200\r\nx-oauth-scopes: %s\r\n\r\n' "$(cat "$FAKE/scopes")" ;;
  https://api.test/*) cat > /dev/null; printf '%s %s\n' "${url#https://api.test}" "$data" >> "$FAKE/github"; echo '{"id":42}' ;;
  http://127.0.0.1:18080/api/v1/health|http://127.0.0.1:15173/api/v1/health) health openrisk-dev ;;
  http://127.0.0.1:18082/api/v1/health|http://127.0.0.1:13001/api/v1/health) health openrisk-staging ;;
  http://127.0.0.1:15173/) grep -qx "$(cat "$FAKE/running-openrisk-dev")" "$FAKE/nosmoke" && echo '<p>502</p>' || echo '<div id="root"></div>' ;;
  http://127.0.0.1:13001/) echo '<div id="root"></div>' ;;
  *) exit 7 ;;
esac
EOF
cat > "$work/bin/git" <<'EOF'
#!/usr/bin/env bash
printf 'git %s\n' "$*" >> "$FAKE/calls"
if [ "$1" = clone ]; then dir="${*: -1}"; mkdir -p "$dir/.git"; exit 0; fi
dir="$2"; shift 2
case "$1" in
  cat-file) exit 1 ;;
  fetch) exit 0 ;;
  checkout) echo "${*: -1}" > "$dir/.git/FAKE_HEAD"; touch "$dir/docker-compose.yaml" "$dir/docker-compose.staging.yaml" ;;
  rev-parse) cat "$dir/.git/FAKE_HEAD" ;;
  merge-base) case "$4" in
                refs/*) ! grep -qx "$3" "$FAKE/offbranch" ;;
                *) grep -qx "$3 $4" "$FAKE/older" 2>/dev/null ;;   # <ancestor> <descendant>
              esac ;;
esac
EOF
cat > "$work/bin/sleep" <<'EOF'
#!/usr/bin/env bash
exec /usr/bin/env -S sleep 0.2
EOF
cat > "$work/bin/systemctl" <<'EOF'
#!/usr/bin/env bash
printf 'systemctl %s\n' "$*" >> "$FAKE/calls"
case "$*" in
  *is-enabled*|*is-active*) grep -qx "enabled ${*: -1}" "$FAKE/timers" 2>/dev/null ;;
  *"enable --now"*) echo "enabled ${*: -1}" >> "$FAKE/timers" ;;
esac
EOF
printf '#!/usr/bin/env bash\necho yes\n' > "$work/bin/loginctl"
chmod +x "$work/bin/"*
# The sleep stub must not find itself.
sed -i "s|exec /usr/bin/env -S sleep 0.2|exec $(command -v sleep) 0.2|" "$work/bin/sleep"
export PATH="$work/bin:$PATH"

# --- helpers ---------------------------------------------------------------
# A commit and a digest named after a letter, of the real lengths.
sha() { printf '%s' "commit-$1" | sha1sum | cut -c1-40; }
dig() { printf 'sha256:%s\n' "$(printf '%s' "image-$1" | sha256sum | cut -c1-64)"; }
tag() { # <tag> <revision letter> [frontend revision letter]: pushes both images
  local f="${3:-$2}"
  echo "${OPENRISK_DEPLOY_IMAGE_PREFIX}-backend:$1 $(dig "b$2") $(sha "$2")" >> "$FAKE/reg"
  echo "${OPENRISK_DEPLOY_IMAGE_PREFIX}-frontend:$1 $(dig "f$f") $(sha "$f")" >> "$FAKE/reg"
}
state() { jq -r ".sha // empty" "$XDG_STATE_HOME/openrisk-deploy/$1/$2" 2>/dev/null || true; }

fail=0
check() { # <name> <expected exit> <command...>
  local name="$1" want="$2"; shift 2
  local got=0
  : > "$FAKE/calls"
  "$@" > "$work/out" 2>&1 || got=$?
  if [ "$got" -eq "$want" ]; then echo "ok   ${name}"
  else echo "FAIL ${name}: exit ${got}, want ${want}"; sed 's/^/     /' "$work/out"; fail=1; fi
}
expect() { # <name> <command...>
  if "${@:2}"; then echo "ok   $1"; else echo "FAIL $1"; sed 's/^/     /' "$work/out"; fail=1; fi
}
ups() { grep -c 'compose.* up ' "$FAKE/calls" || true; }

# --- deploy, idempotence, rollback ------------------------------------------
tag develop a
check "first deploy of dev" 0 "$deploy" deploy dev
expect "dev runs a" test "$(state dev current)" = "$(sha a)"
expect "a deployment and its success status are posted" grep -q '"state":"success"' "$FAKE/github"
expect "the deployment names the dev environment and the sha" grep -q "\"ref\":\"$(sha a)\",\"environment\":\"dev\"" "$FAKE/github"

check "second run with the tag unchanged" 0 "$deploy" deploy dev
expect "... is a no-op" test "$(ups)" -eq 0
expect "... and says so" grep -q "up to date" "$work/out"

tag develop b
check "develop moves to b" 0 "$deploy" deploy dev
expect "dev runs b, a is the way back" test "$(state dev current)/$(state dev previous)" = "$(sha b)/$(sha a)"

check "rollback in one command" 0 "$deploy" rollback dev
expect "dev runs a again, b is the way forward" test "$(state dev current)/$(state dev previous)" = "$(sha a)/$(sha b)"
check "the timer leaves a rolled-back commit alone" 0 "$deploy" deploy dev
expect "... no compose up while held" test "$(ups)" -eq 0
expect "... and says it is held" grep -q "is held" "$work/out"

tag "sha-$(sha b)" b
check "an explicit sha lifts the hold" 0 "$deploy" deploy dev "$(sha b)"
expect "dev runs b" test "$(state dev current)" = "$(sha b)"

# --- a bad image rolls back on its own --------------------------------------
tag develop c
dig bc >> "$FAKE/bad"
: > "$FAKE/github"
check "a bad image fails the run" 1 "$deploy" deploy dev
expect "... and dev is back on b" test "$(state dev current)" = "$(sha b)"
expect "... the stack was restarted on b" test "$(cat "$FAKE/running-openrisk-dev")" = "$(dig bb)"
expect "... the failure is recorded for #1254" \
  jq -e --arg c "$(sha c)" --arg b "$(sha b)" 'select(.sha==$c and .rolled_back_to==$b and (.reason|test("health")))' \
  "$XDG_STATE_HOME"/openrisk-deploy/dev/failures/*-"$(sha c | head -c 12)".json
expect "... the deployment status is failure" grep -q "\"state\":\"failure\",\"description\":\"rolled back to $(sha b | head -c 12)" "$FAKE/github"
check "the next timer run does not retry it" 0 "$deploy" deploy dev
expect "... no compose up" test "$(ups)" -eq 0
tag develop j
check "the hold ends when the tag moves on" 0 "$deploy" deploy dev
expect "... dev runs j" test "$(state dev current)" = "$(sha j)"

tag develop k
dig bk > "$FAKE/nosmoke"
check "healthy but the smoke check fails" 1 "$deploy" deploy dev
expect "... rolled back to j, k held" test "$(state dev current)/$(cat "$XDG_STATE_HOME/openrisk-deploy/dev/held")" = "$(sha j)/$(sha k)"
expect "... the reason names the smoke check" grep -q "smoke: GET / did not serve the app" "$work/out"

# --- refused before anything moves -----------------------------------------
tag develop m
sha m > "$FAKE/offbranch"
: > "$FAKE/github"
check "a tag whose commit is off the protected branch" 1 "$deploy" deploy dev
expect "... is refused before any compose call or deployment" bash -c '! grep -q compose "$1" && test ! -s "$2"' _ "$FAKE/calls" "$FAKE/github"
expect "... and says why" grep -q "is not on develop" "$work/out"
tag "sha-$(sha m)" m
check "... also when the sha is given by hand" 1 "$deploy" deploy dev "$(sha m)"
: > "$FAKE/offbranch"

tag develop n
dig fn > "$FAKE/unpullable"
check "a pull that fails" 1 "$deploy" deploy dev
expect "... leaves the stack and holds nothing" bash -c '! grep -q " up " "$1" && test ! -e "$2/held" && test "$(cat "$3")" = "$4"' \
  _ "$FAKE/calls" "$XDG_STATE_HOME/openrisk-deploy/dev" "$FAKE/running-openrisk-dev" "$(dig bj)"
: > "$FAKE/unpullable"
check "... and the next run retries it" 0 "$deploy" deploy dev
expect "... dev runs n" test "$(state dev current)" = "$(sha n)"

tag develop o
sha o > "$FAKE/noservices"
check "a commit whose compose file lacks the services" 1 "$deploy" deploy dev
expect "... is held without touching the stack" bash -c '! grep -q " up " "$1" && grep -qx "$2" "$3/held"' _ "$FAKE/calls" "$(sha o)" "$XDG_STATE_HOME/openrisk-deploy/dev"
: > "$FAKE/noservices"

touch "$FAKE/badenv"
tag develop s
check "an env file compose cannot read" 1 "$deploy" deploy dev
expect "... gives the line, never the value" bash -c 'grep -q "config failed at line 2" "$1" && ! grep -rq SuperSecretValue42 "$1" "$2" "$3"' \
  _ "$work/out" "$FAKE/github" "$XDG_STATE_HOME"
rm -f "$FAKE/badenv"
check "... and the next run deploys" 0 "$deploy" deploy dev

tag develop j
echo "$(sha j) $(sha s)" > "$FAKE/older"
check "a tag moved back to an older commit" 1 "$deploy" deploy dev
expect "... is refused" bash -c 'grep -q "refusing to go backwards" "$1" && ! grep -q " up " "$2"' _ "$work/out" "$FAKE/calls"
tag develop n
echo "$(sha n) $(sha s)" > "$FAKE/older"

# --- when the way back fails too --------------------------------------------
tag develop p
printf '%s\n%s\n' "$(dig bp)" "$(dig bs)" > "$FAKE/bad"
check "a bad image whose rollback fails too" 1 "$deploy" deploy dev
expect "... marks the state suspect" grep -q "the rollback from $(sha p)" "$XDG_STATE_HOME/openrisk-deploy/dev/suspect"
check "status shows it" 0 "$deploy" status dev
expect "... on the suspect line" grep -q "^suspect .*rollback" "$work/out"
dig bc > "$FAKE/bad"
tag develop q
check "the next good deploy" 0 "$deploy" deploy dev
expect "... clears the suspect mark" test ! -e "$XDG_STATE_HOME/openrisk-deploy/dev/suspect"
dig bs > "$FAKE/bad"
check "a manual rollback that fails" 1 "$deploy" rollback dev
expect "... marks the state suspect" grep -q "manual rollback to $(sha s)" "$XDG_STATE_HOME/openrisk-deploy/dev/suspect"
dig bc > "$FAKE/bad"
check "a manual rollback that works" 0 "$deploy" rollback dev
expect "... clears it" test ! -e "$XDG_STATE_HOME/openrisk-deploy/dev/suspect"
tag "sha-$(sha q)" q
check "back to q by hand" 0 "$deploy" deploy dev "$(sha q)"

# --- tags in transit, the other environment, a broken pull ------------------
tag develop d e
check "backend and frontend tags disagree" 0 "$deploy" deploy dev
expect "... nothing moves" test "$(ups)" -eq 0 -a "$(state dev current)" = "$(sha q)"

tag staging r
dig br >> "$FAKE/bad"
check "a first staging deploy that fails" 1 "$deploy" deploy staging
expect "... has nothing to roll back to and says so" bash -c 'grep -q "nothing to roll back to" "$1" && test -e "$2/suspect"' _ "$work/out" "$XDG_STATE_HOME/openrisk-deploy/staging"
tag staging a
check "deploy staging" 0 "$deploy" deploy staging
expect "staging runs a" test "$(state staging current)" = "$(sha a)"
expect "every compose call named openrisk-staging" test "$(grep -c 'compose' "$FAKE/calls")" -eq "$(grep -c 'compose --project-name openrisk-staging ' "$FAKE/calls")"
expect "... with the staging file" grep -q 'docker-compose.staging.yaml' "$FAKE/calls"
expect "dev was not touched" test "$(cat "$FAKE/running-openrisk-dev")/$(state dev current)" = "$(dig bq)/$(sha q)"

# --- the token -------------------------------------------------------------
check "full run for the token checks" 0 "$deploy" status dev
tag develop g
check "deploy with the token" 0 "$deploy" deploy dev
expect "the token is on no command line and in no output" \
  bash -c '! grep -rqF "$1" "$2" "$3" "$4" "$5"' _ "$TOKEN" "$FAKE/calls" "$work/out" "$FAKE/github" "$XDG_STATE_HOME"
expect "docker logs in with its own config, not ~/.docker" grep -q '^docker login reg.test --username openrisk-deploy --password-stdin' "$FAKE/calls"

echo "read:packages, repo" > "$FAKE/scopes"
check "a token with the repo scope is refused" 1 "$deploy" deploy dev
expect "... naming the scope" grep -q "scope 'repo'" "$work/out"
echo "repo_deployment" > "$FAKE/scopes"
check "a token without read:packages is refused" 1 "$deploy" deploy dev
echo "read:packages" > "$FAKE/scopes"
chmod 644 "$conf/token"
check "a token file readable by others is refused" 1 "$deploy" deploy dev
chmod 600 "$conf/token"
tag develop h
: > "$FAKE/github"
check "read:packages alone deploys" 0 "$deploy" deploy dev
expect "... without posting a deployment" test ! -s "$FAKE/github"
mv "$conf/token" "$work/token.bak"
tag develop i
check "no token: anonymous pull" 0 "$deploy" deploy dev
expect "... no login, no deployment" bash -c '! grep -q "docker login" "$1" && test ! -s "$2"' _ "$FAKE/calls" "$FAKE/github"
mv "$work/token.bak" "$conf/token"

chmod 644 "$conf/deploy.conf"
check "a deploy.conf readable by others is refused" 1 "$deploy" deploy dev
chmod 600 "$conf/deploy.conf"
check "a GitHub API that is not https is refused" 1 env OPENRISK_DEPLOY_GITHUB_API=http://api.test "$deploy" deploy dev

# --- usage -----------------------------------------------------------------
check "unknown environment" 2 "$deploy" deploy prod
check "short sha" 1 "$deploy" deploy dev abc1234
check "rollback takes no sha" 2 "$deploy" rollback dev "$(sha a)"

# --- install.sh ------------------------------------------------------------
rm -f "$conf/deploy.conf"
check "install" 0 "$install_sh"
expect "... installs the script and both units, reloads, enables both timers" bash -c \
  'grep -q "^installed .*libexec/openrisk-deploy/pull-deploy.sh" "$1" && grep -q "^reloaded" "$1" &&
   grep -q "enable --now openrisk-deploy@dev.timer" "$2" && grep -q "enable --now openrisk-deploy@staging.timer" "$2"' _ "$work/out" "$FAKE/calls"
expect "... the config dir is 0700 and the template 0600" test "$(stat -c %a "$conf")/$(stat -c %a "$conf/deploy.conf")" = 700/600
echo "OPENRISK_DEPLOY_DEV_ENV_FILE=/kept" >> "$conf/deploy.conf"
check "install again" 0 "$install_sh"
expect "... changes nothing" bash -c '! grep -qE "^(installed|reloaded|created)" "$1" && ! grep -q "daemon-reload\|enable --now" "$2"' _ "$work/out" "$FAKE/calls"
expect "... keeps the edited config" grep -q /kept "$conf/deploy.conf"

exit "$fail"
