#!/bin/sh
# shellcheck disable=SC3043 # local: dash, ash and bash all have it
#
# Moves the apps of a CapRover server into a Dokyr panel on the same server, and back.
# Run as root on the server, with an API token of a Dokyr admin (Settings → API tokens):
#
#   export DOKYR_TOKEN=dk_...
#   sh migrate.sh plan       # what would be created; changes nothing
#   sh migrate.sh import     # creates the apps in Dokyr, stopped; CapRover keeps running
#   sh migrate.sh cutover    # stops CapRover's apps and proxy, moves Dokyr's proxy to 80/443,
#                            # routes the domains and starts the apps in Dokyr
#   sh migrate.sh status     # each app in Dokyr: running, last deployment, its error
#   sh migrate.sh rollback   # stops them in Dokyr and starts CapRover's again
#
# Options (environment):
#   DOKYR_PROJECT   project the apps go in (default CapRover; created if missing)
#   DOKYR_API       panel API (default http://127.0.0.1:8080, the panel's recovery port)
#   CAPROVER_CONFIG CapRover's config (default /captain/data/config-captain.json)
#   DOKYR_DIR       Dokyr's data directory (default /var/lib/dokyr)
#   SIDE_PORTS      Dokyr's proxy ports while CapRover holds 80/443 (default "8880 8443")
#
# Data: each app mounts CapRover's own Docker volume (captain--<name>), so nothing is
# copied. Cutover stops a CapRover app before its Dokyr app starts: two containers never
# write the same database files. CapRover itself (captain-captain) keeps running, which
# is what rollback relies on.
set -eu

API="${DOKYR_API:-http://127.0.0.1:8080}"
PROJECT="${DOKYR_PROJECT:-CapRover}"
CONFIG="${CAPROVER_CONFIG:-/captain/data/config-captain.json}"
DIR="${DOKYR_DIR:-/var/lib/dokyr}"
STATE="$DIR/caprover-cutover.state"
SIDE_PORTS="${SIDE_PORTS:-8880 8443}"

say() { printf '  %s\n' "$*"; }
step() { printf '\n\033[1m==> %s\033[0m\n' "$*"; }
die() { printf '\n\033[31merror:\033[0m %s\n' "$*" >&2; exit 1; }

need() {
  [ "$(id -u)" -eq 0 ] || die "run as root"
  for c in docker curl jq; do command -v "$c" >/dev/null 2>&1 || die "$c is needed"; done
  [ -n "${DOKYR_TOKEN:-}" ] || die "set DOKYR_TOKEN to an API token of a Dokyr admin"
  [ -r "$CONFIG" ] || die "cannot read $CONFIG"
}

# api METHOD PATH [BODY-FILE]: the JSON answer; dies on an error status.
api() {
  local out code
  out=$(mktemp)
  if [ $# -ge 3 ]; then
    code=$(curl -sS -o "$out" -w '%{http_code}' -X "$1" -H "Authorization: Bearer $DOKYR_TOKEN" \
      -H 'Content-Type: application/json' --data-binary @"$3" "$API$2")
  else
    code=$(curl -sS -o "$out" -w '%{http_code}' -X "$1" -H "Authorization: Bearer $DOKYR_TOKEN" "$API$2")
  fi
  case "$code" in
    2??) cat "$out"; rm -f "$out" ;;
    *) printf '%s %s answered %s: %s\n' "$1" "$2" "$code" "$(jq -r '.error.message // .' "$out" 2>/dev/null)" >&2; rm -f "$out"; exit 1 ;;
  esac
}

project_id() {
  local id body
  id=$(api GET /api/projects | jq -r --arg n "$PROJECT" '.[] | select(.name == $n) | .id' | head -n1)
  if [ -z "$id" ]; then
    body=$(mktemp)
    jq -n --arg n "$PROJECT" '{name: $n}' >"$body"
    id=$(api POST /api/projects "$body" | jq -r .id)
    rm -f "$body"
    say "created the project $PROJECT" >&2
  fi
  echo "$id"
}

# import_body DRY ROUTES: the request, with the config read here (it stays on this server).
import_body() {
  local body
  body=$(mktemp)
  jq --argjson dry "$1" --argjson routes "$2" '{config: ., dry_run: $dry, routes: $routes}' "$CONFIG" >"$body"
  echo "$body"
}

run_import() { # DRY ROUTES
  local pid body
  pid=$(project_id)
  body=$(import_body "$1" "$2")
  api POST "/api/projects/$pid/import/caprover" "$body"
  rm -f "$body"
}

show() {
  jq -r '
    "root domain: \(.root_domain)",
    (.apps[] | "  \(.name) [\(.status)] \(.image)" +
      (if .web then " → " + (.domains | join(", ")) else " (not web)" end) +
      (if (.ports | length) > 0 then "  ports " + ([.ports[] | "\(.host_port)→\(.container_port)"] | join(" ")) else "" end) +
      (if (.volumes | length) > 0 then "  volumes " + (.volumes | join(" ")) else "" end)),
    (if (.notes | length) > 0 then "notes:" else empty end),
    (.notes[] | "  [\(.kind)] \(.app): \(.text)")'
}

set_ports() { # HTTP HTTPS: Dokyr's proxy ports, applied by recreating the panel
  local env="$DIR/panel.env"
  for kv in "DOKYR_PROXY_HTTP_PORT=$1" "DOKYR_PROXY_HTTPS_PORT=$2"; do
    k=${kv%%=*}
    if grep -q "^$k=" "$env"; then sed -i "s|^$k=.*|$kv|" "$env"; else echo "$kv" >>"$env"; fi
  done
  docker compose -f "$DIR/compose.yaml" up -d --force-recreate >/dev/null
  say "Dokyr's proxy now on $1 and $2 (the panel recreates it)"
  i=0
  until curl -fsS "$API/api/health" >/dev/null 2>&1; do
    i=$((i + 1)); [ "$i" -lt 60 ] || die "the panel did not come back; see: docker logs dokyr"; sleep 1
  done
}

# published SERVICE: its published ports as publish-add arguments, one per line.
published() {
  docker service inspect "$1" --format '{{json .Endpoint.Spec.Ports}}' 2>/dev/null |
    jq -r '(. // [])[] | "published=\(.PublishedPort),target=\(.TargetPort),protocol=\(.Protocol),mode=\(.PublishMode)"'
}

wait_gone() { # SERVICE: until its last task has stopped
  i=0
  while [ -n "$(docker service ps "$1" -q --filter desired-state=running 2>/dev/null)" ] ||
    docker ps -q --filter "label=com.docker.swarm.service.name=$1" | grep -q .; do
    i=$((i + 1)); [ "$i" -lt 90 ] || die "$1 did not stop"; sleep 1
  done
}

cmd_plan() {
  need
  step "What the import would create (nothing changes)"
  run_import true false | show
}

cmd_import() {
  need
  step "Creating the apps in Dokyr, stopped"
  run_import false false | show
  say "CapRover still serves everything. Check the apps in Dokyr, then: sh $0 cutover"
}

cmd_cutover() {
  need
  # Run again after a cutover, it stops what the first run missed and deploys what does
  # not run yet.
  local result apps again=false
  [ ! -f "$STATE" ] || again=true
  result=$(run_import true false)
  apps=$(echo "$result" | jq -r '.apps[] | select(.status == "exists") | .name')
  [ -n "$apps" ] || die "no imported app: run: sh $0 import"

  step "Stopping CapRover's apps and proxy"
  [ "$again" = true ] || : >"$STATE"
  for name in captain-nginx $apps; do
    # CapRover names an app's service srv-captain--<app>, or <app> for some.
    svc=""
    for candidate in "srv-captain--$name" "$name"; do
      if docker service inspect "$candidate" >/dev/null 2>&1; then svc=$candidate; break; fi
    done
    [ -n "$svc" ] || continue
    if grep -q "^$svc|" "$STATE"; then continue; fi # stopped by an earlier run
    replicas=$(docker service inspect "$svc" --format '{{if .Spec.Mode.Replicated}}{{.Spec.Mode.Replicated.Replicas}}{{else}}global{{end}}')
    ports=$(published "$svc" | tr '\n' ' ')
    printf '%s|%s|%s\n' "$svc" "$replicas" "$ports" >>"$STATE"
    # A swarm service holds its published ports even with no task: they go too.
    args=""
    for p in $ports; do
      t=${p#*target=}
      args="$args --publish-rm ${t%%,*}"
    done
    if [ "$replicas" = global ]; then
      # shellcheck disable=SC2086
      docker service update --detach $args --constraint-add 'node.labels.dokyr-cutover==1' "$svc" >/dev/null
    else
      # shellcheck disable=SC2086
      docker service update --detach $args --replicas 0 "$svc" >/dev/null
    fi
    say "$svc stopped (was $replicas${ports:+, ports $ports})"
  done
  while IFS='|' read -r svc _ _; do wait_gone "$svc"; done <"$STATE"

  step "Moving Dokyr's proxy to 80 and 443"
  if [ "$again" = true ] && grep -q '^DOKYR_PROXY_HTTP_PORT=80$' "$DIR/panel.env"; then
    say "already there"
  else
    set_ports 80 443
  fi

  step "Routing the domains and starting the apps in Dokyr"
  result=$(run_import false true)
  echo "$result" | show
  # Apps that are not web first: the databases the others connect to.
  for id in $(echo "$result" | jq -r '.apps | sort_by(.web) | .[].id'); do
    if [ "$again" = true ] && [ "$(api GET "/api/apps/$id" | jq -r '.runtime_state // ""')" = running ]; then
      continue
    fi
    api POST "/api/apps/$id/deploy" >/dev/null && say "deploying $(echo "$result" | jq -r --arg id "$id" '.apps[] | select(.id == $id) | .name')"
  done
  say "Done. Follow the deployments in Dokyr. To go back: sh $0 rollback"
}

cmd_status() {
  need
  local result
  result=$(run_import true false)
  printf '%-18s %-10s %-12s %s\n' APP RUNNING DEPLOYMENT ERROR
  for id in $(echo "$result" | jq -r '.apps[] | select(.status == "exists") | .id'); do
    app=$(api GET "/api/apps/$id")
    dep=$(api GET "/api/apps/$id/deployments" | jq -c 'if type == "array" then .[0] else (.deployments // .items // [])[0] end')
    printf '%-18s %-10s %-12s %s\n' "$(echo "$app" | jq -r .name)" "$(echo "$app" | jq -r '.runtime_state // "-"')" \
      "$(echo "$dep" | jq -r '.status // "-"')" "$(echo "$dep" | jq -r '.error // ""' | head -c 120)"
  done
  echo
  echo "CapRover services still running:"
  docker service ls --format '{{.Name}} {{.Replicas}}' | grep -v ' 0/' || true
}

cmd_rollback() {
  need
  [ -f "$STATE" ] || die "no cutover recorded in $STATE"
  local result
  result=$(run_import true false)

  step "Stopping the apps in Dokyr"
  ids=$(echo "$result" | jq -r '.apps[] | select(.status == "exists") | .id')
  for id in $ids; do api POST "/api/apps/$id/stop" >/dev/null || true; done
  for id in $ids; do # until no container of it runs: CapRover's must not share its volume
    i=0
    while [ "$(api GET "/api/apps/$id" | jq -r '.runtime_state // ""')" = running ]; do
      i=$((i + 1)); [ "$i" -lt 60 ] || die "app $id did not stop"; sleep 1
    done
  done

  step "Moving Dokyr's proxy back to $SIDE_PORTS"
  # shellcheck disable=SC2086
  set_ports $SIDE_PORTS

  step "Starting CapRover's apps and proxy again"
  while IFS='|' read -r svc replicas ports; do
    args=""
    for p in $ports; do args="$args --publish-add $p"; done
    if [ "$replicas" = global ]; then
      # shellcheck disable=SC2086
      docker service update --detach $args --constraint-rm 'node.labels.dokyr-cutover==1' "$svc" >/dev/null
    else
      # shellcheck disable=SC2086
      docker service update --detach $args --replicas "$replicas" "$svc" >/dev/null
    fi
    say "$svc back to $replicas"
  done <"$STATE"
  mv "$STATE" "$STATE.rolled-back"
  say "CapRover serves again. The apps stay in Dokyr, stopped; their routes too."
}

case "${1:-}" in
  plan) cmd_plan ;;
  import) cmd_import ;;
  cutover) cmd_cutover ;;
  status) cmd_status ;;
  rollback) cmd_rollback ;;
  *) sed -n '3,25p' "$0"; exit 2 ;;
esac
