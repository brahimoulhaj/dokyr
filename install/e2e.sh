#!/bin/sh
# End-to-end test of the installer on a fresh machine: installs the panel from a locally
# built image with the rendered bin/install.sh, then checks what a person would find.
#
#   make installer-e2e          (builds the image and the installer, then runs this)
#
# It installs for real: Docker networks, /var/lib/<slug>, ports 80 and 18443, a command in
# /usr/local/bin. So it only runs where that is the point: in CI, or with E2E_FRESH_VM=1
# on a machine made for it.
set -eu

SLUG=${1:?usage: e2e.sh SLUG ENV_PREFIX IMAGE}
PREFIX=${2:?}
IMAGE=${3:?}

[ "${CI:-}" = "true" ] || [ "${E2E_FRESH_VM:-}" = "1" ] || {
  echo "refusing to install on this machine: set E2E_FRESH_VM=1 on a throwaway VM" >&2
  exit 2
}
[ -f bin/install.sh ] || { echo "bin/install.sh is missing: run make installer" >&2; exit 2; }

fail() { echo "FAIL: $*" >&2; sudo docker logs --tail 80 "$SLUG" 2>&1 || true; exit 1; }
ok() { echo "ok: $*"; }

run_installer() {
  # Hosted runners can have a listener on 443. Keep HTTP on 80 for the proxy check.
  sudo env "$@" "${PREFIX}IMAGE=$IMAGE" "${PREFIX}PULL=never" "${PREFIX}PUBLIC_URL=http://127.0.0.1" "${PREFIX}PROXY_HTTPS_PORT=18443" sh bin/install.sh
}

# The last release before Laravel, installed by its own installer, then updated by this one.
if [ "${E2E_MODE:-standalone}" = upgrade ]; then
  PANEL=http://127.0.0.1:8080
  PASSWORD="e2e-Passw0rd-$$"
  data=/var/lib/$SLUG
  post() { curl -fsS -H "Origin: $PANEL" -H 'Content-Type: application/json' "$@"; }
  jar=$(mktemp)
  trap 'rm -f "$jar"' EXIT

  echo "== install v0.57.0"
  curl -fsSL --retry 3 https://github.com/brahimoulhaj/dokyr/releases/download/v0.57.0/install.sh |
    sudo env "${PREFIX}PUBLIC_URL=http://127.0.0.1" "${PREFIX}PROXY_HTTPS_PORT=18443" sh || fail "v0.57.0 did not install"
  TOKEN=$(sudo "$SLUG" setup-token | grep -Eo 'token=[A-Za-z0-9_-]+' | head -n1 | cut -d= -f2)
  post -o /dev/null -d "{\"token\":\"$TOKEN\",\"email\":\"owner@example.test\",\"password\":\"$PASSWORD\"}" "$PANEL/api/setup"

  echo "== an update whose migration fails"
  sudo docker run --rm -v "$data:$data" alpine:3.22 sh -c "apk add -q sqlite && sqlite3 $data/$SLUG.db 'CREATE TABLE panel_jobs (blocks INTEGER)'"
  if run_installer; then fail "an update with a failed migration passed"; fi
  curl -fsS --retry 30 --retry-all-errors --retry-delay 1 -o /dev/null "$PANEL/api/health" || fail "v0.57.0 does not answer"
  post -o /dev/null -d "{\"email\":\"owner@example.test\",\"password\":\"$PASSWORD\"}" "$PANEL/api/auth/login" || fail "v0.57.0 did not come back"
  sudo grep -q 'image: .*:0\.57\.0' "$data/compose.yaml" || fail "compose.yaml does not name v0.57.0"
  ok "v0.57.0 runs again"
  sudo docker run --rm -v "$data:$data" alpine:3.22 sh -c "apk add -q sqlite && sqlite3 $data/$SLUG.db 'DROP TABLE panel_jobs'"

  echo "== update"
  OUT=$(run_installer) || { echo "$OUT"; fail "the update failed"; }
  echo "$OUT" | grep -q "Already set up" || fail "the installation was not recognized"
  sudo sh -c "ls $data/backups/pre-migrate-*.db" >/dev/null || fail "no database from before the migration"
  curl -fsS -c "$jar" -o /dev/null http://127.0.0.1/login
  csrf=$(awk '$6=="XSRF-TOKEN"{print $7}' "$jar" | python3 -c 'import sys, urllib.parse; print(urllib.parse.unquote(sys.stdin.read().strip()))')
  curl -fsS -b "$jar" -c "$jar" -o /dev/null -H 'Origin: http://127.0.0.1' -H 'Content-Type: application/json' -H "X-XSRF-TOKEN: $csrf" \
    -d "{\"email\":\"owner@example.test\",\"password\":\"$PASSWORD\"}" http://127.0.0.1/login
  CODE=$(curl -sS -b "$jar" -o /dev/null -w '%{http_code}' http://127.0.0.1/projects)
  [ "$CODE" = 200 ] || fail "the account from before cannot sign in ($CODE)"
  ok "the account from before signs in"
  echo "installer upgrade: passed"
  exit 0
fi

# A panel installed from a registry, updated by the panel itself. "update": from the page, then
# on its own. "rollback": back again when the new version does not start, then from the command line.
if [ "${E2E_MODE:-standalone}" = update ] || [ "${E2E_MODE:-standalone}" = rollback ]; then
  panel=http://127.0.0.1
  jar=$(mktemp)
  # Both the daemon and the panel's container reach the registry at the bridge's address.
  REGISTRY=$(docker network inspect bridge --format '{{(index .IPAM.Config 0).Gateway}}'):5001
  trap 'rm -f "$jar"; docker rm -f e2e-registry >/dev/null 2>&1 || true' EXIT
  if ! docker info --format '{{json .RegistryConfig}}' | grep -q "\"$REGISTRY\""; then
    sudo python3 - "$REGISTRY" <<'PY'
import json, os, sys
path = "/etc/docker/daemon.json"
config = json.load(open(path)) if os.path.exists(path) else {}
config["insecure-registries"] = config.get("insecure-registries", []) + [sys.argv[1]]
json.dump(config, open(path, "w"))
PY
    sudo systemctl restart docker
  fi
  docker run -d --name e2e-registry -p 5001:5000 registry:3.0.0 >/dev/null
  i=0
  until curl -fsS -o /dev/null "http://$REGISTRY/v2/"; do i=$((i + 1)); [ "$i" -lt 30 ] || fail "no registry"; sleep 1; done
  release() { # publishes image $1 as version $2
    docker tag "$1" "$REGISTRY/$SLUG:$2"
    docker push -q "$REGISTRY/$SLUG:$2" >/dev/null
    docker rmi "$REGISTRY/$SLUG:$2" >/dev/null
  }
  page() { # as the signed-in owner: METHOD PATH [JSON]
    csrf=$(awk '$6=="XSRF-TOKEN"{print $7}' "$jar" | python3 -c 'import sys, urllib.parse; print(urllib.parse.unquote(sys.stdin.read().strip()))')
    curl -fsS -X "$1" -b "$jar" -c "$jar" -H "Origin: $panel" -H 'Accept: application/json' -H 'Content-Type: application/json' \
      -H "X-XSRF-TOKEN: $csrf" ${3:+-d "$3"} "$panel$2"
  }
  finished() { # waits for the panel's report of the update to version $1; $2 is "true" or "false"
    i=0
    until page GET /updates 2>/dev/null | grep -q "\"to\":\"$REGISTRY/$SLUG:$1\",\"ok\":$2"; do
      i=$((i + 1))
      [ "$i" -lt 100 ] || { sudo docker logs "$SLUG-updater" 2>&1 || true; fail "no result (ok: $2) for the update to $1"; }
      sleep 2
    done
  }
  runs() {
    [ "$(sudo docker container inspect --format '{{.Config.Image}}' "$SLUG")" = "$REGISTRY/$SLUG:$1" ] || fail "the panel does not run $1"
    sudo grep -q "image: $REGISTRY/$SLUG:$1\$" "/var/lib/$SLUG/compose.yaml" || fail "compose.yaml does not name $1"
  }
  built=$IMAGE

  echo "== install 1.0.0 from a registry"
  release "$built" 1.0.0
  IMAGE=$REGISTRY/$SLUG:1.0.0
  docker pull -q "$IMAGE" >/dev/null
  OUT=$(run_installer) || { echo "$OUT"; fail "the installer exited with an error"; }
  TOKEN=$(printf '%s' "$OUT" | grep -Eo 'token=[A-Za-z0-9_-]+' | head -n1 | cut -d= -f2)
  curl -fsS -c "$jar" -o /dev/null "$panel/setup"
  page POST /setup "{\"token\":\"$TOKEN\",\"email\":\"owner@example.test\",\"password\":\"e2e-Passw0rd-$$\"}" >/dev/null || fail "setup failed"
  "$SLUG" update --check | grep -q "Up to date" || fail "1.0.0 is not up to date"
  ok "up to date"

  if [ "$E2E_MODE" = update ]; then
    echo "== update from the page"
    release "$built" 1.1.0
    page POST /updates/check | grep -q '"available":true,"latest":"1.1.0"' || fail "the page does not see 1.1.0"
    page POST /updates/apply >/dev/null || fail "the page could not start the update"
    finished 1.1.0 true
    runs 1.1.0
    ok "the panel updated to 1.1.0, and the owner is still signed in"

    echo "== automatic update"
    page PUT /settings/data/updates/settings '{"auto":true}' >/dev/null || fail "automatic updates could not be switched on"
    release "$built" 1.2.0
    sudo docker restart "$SLUG" >/dev/null # the first check is a minute after a start
    finished 1.2.0 true
    runs 1.2.0
    ok "the panel updated itself to 1.2.0"
    expected="panel.updated panel.updated"
  else
    echo "== an update that does not start"
    printf 'FROM alpine:3.22\nENTRYPOINT ["sleep", "600"]\n' | docker build -q -t e2e-broken - >/dev/null
    release e2e-broken 1.1.0
    "$SLUG" update --yes || true # the session ends with the panel
    finished 1.1.0 false
    runs 1.0.0
    ok "1.0.0 runs again"

    echo "== update from the command line"
    release "$built" 1.2.0
    "$SLUG" update --check | grep -q "Available 1.2.0" || fail "the command does not see 1.2.0"
    "$SLUG" update </dev/null | grep -q "Not updated" || fail "the command updated without a yes"
    "$SLUG" update --yes || true
    finished 1.2.0 true
    runs 1.2.0
    ok "the panel updated to 1.2.0"
    expected="panel.updated panel.update_failed" # newest first
  fi

  actions=$(curl -fsS -b "$jar" "$panel/activity" | grep -Eo '"action":"panel\.update(d|_failed)"' | cut -d'"' -f4 | tr '\n' ' ')
  [ "$actions" = "$expected " ] || fail "Activity shows: $actions"
  ok "Activity shows both results"
  echo "panel $E2E_MODE: passed"
  exit 0
fi

echo "== fresh install"
if [ "${E2E_MODE:-standalone}" = swarm ]; then
  set -- "${PREFIX}SWARM=true"
else
  set --
fi
OUT=$(run_installer "$@") || { echo "$OUT"; fail "the installer exited with an error"; }
echo "$OUT" | grep -q "is running" || fail "the installer did not say the panel is running"
echo "$OUT" | grep -Eq 'https?://[^ ]+' || fail "no setup link was printed"
ok "installer finished and printed a setup link"

curl -fsS http://127.0.0.1:8080/api/health >/dev/null || fail "the panel does not answer on 127.0.0.1:8080"
ok "panel answers on its recovery port"
curl -fsS http://127.0.0.1:8080/api/meta | grep -q '"setup_required":true' || fail "a fresh install must wait for its owner"
ok "fresh install waits for setup"

# Through the proxy, as a browser reaches it: the server's address on port 80.
i=0
until curl -fsS -o /dev/null http://127.0.0.1/api/health; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || fail "the proxy does not serve the panel on port 80"
  sleep 1
done
ok "proxy serves the panel on port 80"

"$SLUG" panel:version >/dev/null || fail "the host command $SLUG does not work"
ok "host command works: $("$SLUG" panel:version)"
[ -f "/var/lib/$SLUG/compose.yaml" ] || sudo test -f "/var/lib/$SLUG/compose.yaml" || fail "no compose file in the data directory"

# The owner, made with the token the installer gives out.
TOKEN=$(printf '%s' "$OUT" | grep -Eo 'token=[A-Za-z0-9_-]+' | head -n1 | cut -d= -f2)
[ -n "$TOKEN" ] || fail "setup:token printed no token"
cookies=$(mktemp)
trap 'rm -f "$cookies"' EXIT
curl -fsS -c "$cookies" -o /dev/null http://127.0.0.1/setup
csrf=$(awk '$6=="XSRF-TOKEN"{print $7}' "$cookies" | python3 -c 'import sys, urllib.parse; print(urllib.parse.unquote(sys.stdin.read().strip()))')
[ -n "$csrf" ] || fail "missing setup CSRF cookie"
CODE=$(curl -sS -b "$cookies" -o /dev/null -w '%{http_code}' -H 'Origin: http://127.0.0.1' \
  -H 'Content-Type: application/json' -H "X-XSRF-TOKEN: $csrf" \
  -d "{\"token\":\"$TOKEN\",\"email\":\"owner@example.test\",\"password\":\"e2e-Passw0rd-$$\"}" http://127.0.0.1/setup)
case "$CODE" in 302|303) ok "owner created with the setup token" ;; *) fail "setup answered $CODE" ;; esac
curl -fsS http://127.0.0.1:8080/api/meta | grep -q '"setup_required":false' || fail "setup did not complete"

echo "== second run (an update in place)"
OUT=$(run_installer) || { echo "$OUT"; fail "a second run of the installer failed"; }
echo "$OUT" | grep -q "Already set up" || fail "a second run did not find the existing installation"
curl -fsS http://127.0.0.1:8080/api/meta | grep -q '"setup_required":false' || fail "the owner did not survive a second run"
ok "second run keeps the installation and its data"
if [ "${E2E_MODE:-standalone}" = swarm ]; then
  sudo docker network inspect --format '{{.Driver}}:{{.Attachable}}' "$SLUG" | grep -qx overlay:true || fail "missing attachable overlay"
  sudo grep -qx "${PREFIX}SWARM=true" "/var/lib/$SLUG/panel.env" || fail "lost Swarm mode"
else
  sudo docker network inspect --format '{{.Driver}}' "$SLUG" | grep -qx bridge || fail "expected bridge"
  if run_installer "${PREFIX}SWARM=true" >/dev/null 2>&1; then fail "converted existing installation"; fi
fi

echo "installer end-to-end: passed"
