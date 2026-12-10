#!/bin/sh
# $LIMITS, $extra and $RUNTIMES are lists: word splitting is wanted.
# shellcheck disable=SC2086,SC2016
# Multi-tenant spike (docs/design/multi-tenant.md, milestone 1). Answers, on the server we
# would sell from:
#
#   1. Isolation: can one organisation's container reach another's, the host (the panel),
#      or the cloud metadata service? With Docker's defaults, then with the proposed
#      firewall rules.
#   2. gVisor: how much slower are an HTTP app, PostgreSQL, MariaDB, disk and container
#      start under runsc than under runc?
#   3. Builds: does rootless BuildKit build an image inside gVisor?
#
# Usage, as root on a throwaway Linux server (it creates and removes Docker networks and
# containers labelled dokyr.spike, and with --firewall adds iptables rules it removes
# again):
#
#   sh dev/spike/multi-tenant.sh [--install-gvisor] [--firewall] [--quick]
#
#   --install-gvisor  install runsc from gVisor's apt repository and register it with Docker
#   --firewall        apply the proposed DOCKER-USER/INPUT rules and test isolation again
#   --quick           shorter benchmarks (for checking the script, not for numbers)
#
# Writes a Markdown report to spike-<host>-<date>.md in the current directory.
set -eu

INSTALL=0 FIREWALL=0 QUICK=0
for arg in "$@"; do
  case $arg in
    --install-gvisor) INSTALL=1 ;;
    --firewall) FIREWALL=1 ;;
    --quick) QUICK=1 ;;
    -h|--help) sed -n '2,23p' "$0"; exit 0 ;;
    *) echo "unknown option: $arg" >&2; exit 2 ;;
  esac
done

LABEL=dokyr.spike=1
NET_A=spike-org-a NET_B=spike-org-b
SUB_A=10.231.1.0/24 SUB_B=10.231.2.0/24
HOST_PORT=18099
PG_IMAGE=postgres:17-alpine MARIA_IMAGE=mariadb:11.8 WEB_IMAGE=nginx:alpine TOOLS_IMAGE=alpine:3.22
BUILDKIT_IMAGE=moby/buildkit:rootless
if [ "$QUICK" = 1 ]; then SECS=5 REQS=2000 PG_SCALE=2; else SECS=30 REQS=50000 PG_SCALE=20; fi

REPORT="$PWD/spike-$(hostname -s 2>/dev/null || echo host)-$(date +%Y%m%d-%H%M).md"
say() { printf '%s\n' "$*"; }
log() { printf '%s\n' "$*" | tee -a "$REPORT"; }
row() { printf '| %s |\n' "$*" | tee -a "$REPORT" >/dev/null; printf '  %s\n' "$*"; }

# A millisecond clock, also where date has no %N (busybox).
ms() { if [ -r /proc/uptime ]; then awk '{printf "%d\n", $1 * 1000}' /proc/uptime; else echo $(( $(date +%s) * 1000 )); fi; }

need() { command -v "$1" >/dev/null 2>&1 || { echo "missing: $1" >&2; exit 2; }; }
need docker

# ---------------------------------------------------------------------------------------
# Clean-up: everything the spike made, also after a failure.

FW_RULES=""
cleanup() {
  set +e
  docker ps -aq --filter "label=$LABEL" | xargs -r docker rm -f >/dev/null 2>&1
  docker network rm "$NET_A" "$NET_B" >/dev/null 2>&1
  docker volume ls -q --filter "label=$LABEL" | xargs -r docker volume rm >/dev/null 2>&1
  if [ -n "$FW_RULES" ]; then
    printf '%s\n' "$FW_RULES" | while IFS= read -r rule; do
      [ -n "$rule" ] && eval "iptables -D $rule" 2>/dev/null
    done
  fi
}
trap cleanup EXIT INT TERM
cleanup

run() { docker run --label "$LABEL" "$@"; }

# ---------------------------------------------------------------------------------------
# Host facts.

: >"$REPORT"
log "# Multi-tenant spike: $(hostname)"
log ""
log "$(date -u '+%Y-%m-%d %H:%M UTC') · \`$0 $*\`"
log ""
log "| | |"
log "|---|---|"
row "Kernel | $(uname -r) ($(uname -m))"
row "CPU | $(nproc 2>/dev/null || echo ?) cores, $(grep -m1 'model name' /proc/cpuinfo 2>/dev/null | cut -d: -f2 | sed 's/^ //' || echo ?)"
row "Memory | $(awk '/MemTotal/ {printf "%.1f GB", $2/1048576}' /proc/meminfo 2>/dev/null || echo ?)"
row "Docker | $(docker version -f '{{.Server.Version}}')"
row "Cgroups | $(docker info -f '{{.CgroupVersion}}') ($(docker info -f '{{.CgroupDriver}}'))"
row "Storage driver | $(docker info -f '{{.Driver}}'), backing fs $(df -T /var/lib/docker 2>/dev/null | awk 'NR==2 {print $2}' || echo ?)"
row "Virtualisation | $(systemd-detect-virt 2>/dev/null || echo unknown)"

# ---------------------------------------------------------------------------------------
# gVisor.

if [ "$INSTALL" = 1 ] && ! command -v runsc >/dev/null 2>&1; then
  [ "$(id -u)" = 0 ] || { echo "--install-gvisor needs root" >&2; exit 2; }
  say "== installing gVisor"
  need curl
  arch=$(dpkg --print-architecture)
  curl -fsSL https://gvisor.dev/archive.key | gpg --dearmor -o /usr/share/keyrings/gvisor-archive-keyring.gpg
  echo "deb [arch=$arch signed-by=/usr/share/keyrings/gvisor-archive-keyring.gpg] https://storage.googleapis.com/gvisor/releases release main" \
    >/etc/apt/sources.list.d/gvisor.list
  apt-get update -qq && apt-get install -y -qq runsc
  runsc install
  systemctl reload docker || systemctl restart docker
fi

RUNTIMES=runc
if docker info -f '{{json .Runtimes}}' | grep -q '"runsc"'; then
  RUNTIMES="runc runsc"
  row "gVisor | $(runsc --version 2>/dev/null | head -1 || echo 'registered with Docker')"
else
  row "gVisor | not installed (run with --install-gvisor): runc numbers only"
fi
log ""

say "== pulling images"
for img in $PG_IMAGE $MARIA_IMAGE $WEB_IMAGE $TOOLS_IMAGE $BUILDKIT_IMAGE; do docker pull -q "$img" >/dev/null; done
# The client side of every benchmark runs on runc, so only the server side is measured.
docker build -q -t dokyr-spike-tools - >/dev/null <<'EOF'
FROM alpine:3.22
RUN apk add --no-cache apache2-utils fio netcat-openbsd
EOF

docker network create --label "$LABEL" --subnet "$SUB_A" --gateway "${SUB_A%.0/24}.1" "$NET_A" >/dev/null
docker network create --label "$LABEL" --subnet "$SUB_B" --gateway "${SUB_B%.0/24}.1" "$NET_B" >/dev/null
GW_A=$(docker network inspect -f '{{(index .IPAM.Config 0).Gateway}}' "$NET_A")

tools() { run --rm --network "${NET:-$NET_A}" dokyr-spike-tools sh -c "$1"; }

# ---------------------------------------------------------------------------------------
# 1. Isolation.

reach() { # reach NETWORK HOST PORT -> "reachable" | "blocked"
  if run --rm --network "$1" dokyr-spike-tools nc -z -w 3 "$2" "$3" >/dev/null 2>&1; then echo reachable; else echo blocked; fi
}

isolation() { # isolation TITLE
  b_ip=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$NET_B\").IPAddress}}" spike-b-web)
  a_ip=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$NET_A\").IPAddress}}" spike-a-web)
  log "### $1"
  log ""
  log "| From organisation A to | Wanted | Got |"
  log "|---|---|---|"
  check() { got=$(reach "$NET_A" "$2" "$3"); mark=$([ "$got" = "$4" ] && echo ok || echo '**NO**'); row "$1 | $4 | $got $mark"; }
  check "its own app ($a_ip:80)" "$a_ip" 80 reachable
  check "organisation B's app ($b_ip:80)" "$b_ip" 80 blocked
  check "the host, a port like the panel's ($GW_A:$HOST_PORT)" "$GW_A" "$HOST_PORT" blocked
  check "cloud metadata (169.254.169.254:80)" 169.254.169.254 80 blocked
  check "the internet (1.1.1.1:443)" 1.1.1.1 443 reachable
  got=$(run --rm --network "$NET_A" dokyr-spike-tools nslookup -timeout=3 example.com >/dev/null 2>&1 && echo works || echo fails)
  row "DNS (example.com) | works | $got $([ "$got" = works ] && echo ok || echo '**NO**')"
  got=$(run --rm --network "$NET_B" dokyr-spike-tools sh -c "nc -z -w 3 spike-proxy 80" >/dev/null 2>&1 && echo reachable || echo blocked)
  row "(B) the shared proxy, member of both networks | reachable | $got $([ "$got" = reachable ] && echo ok || echo '**NO**')"
  got=$(docker exec spike-proxy sh -c "wget -q -T 3 -O /dev/null http://$a_ip/ && wget -q -T 3 -O /dev/null http://$b_ip/" >/dev/null 2>&1 && echo reachable || echo blocked)
  row "(proxy) both organisations' apps | reachable | $got $([ "$got" = reachable ] && echo ok || echo '**NO**')"
  log ""
}

say "== isolation"
log "## 1. Isolation"
log ""
run -d --name spike-a-web --network "$NET_A" "$WEB_IMAGE" >/dev/null
run -d --name spike-b-web --network "$NET_B" "$WEB_IMAGE" >/dev/null
run -d --name spike-proxy --network "$NET_A" "$WEB_IMAGE" >/dev/null
docker network connect "$NET_B" spike-proxy
# Stands in for the panel: something on the host, listening on every address.
run -d --name spike-host-listener --network host dokyr-spike-tools nc -lk "$HOST_PORT" >/dev/null
sleep 1
isolation "Docker defaults"

if [ "$FIREWALL" = 1 ]; then
  [ "$(id -u)" = 0 ] || { echo "--firewall needs root" >&2; exit 2; }
  need iptables
  # The rules the design proposes, applied per organisation subnet. The proxy and the
  # panel reach organisations, never the other way round.
  for sub in $SUB_A $SUB_B; do
    for rule in \
      "DOCKER-USER -s $sub -d 169.254.0.0/16 -j DROP" \
      "DOCKER-USER -s $sub -d 10.0.0.0/8 ! -d $sub -m conntrack ! --ctstate RELATED,ESTABLISHED -j DROP" \
      "DOCKER-USER -s $sub -d 172.16.0.0/12 -m conntrack ! --ctstate RELATED,ESTABLISHED -j DROP" \
      "DOCKER-USER -s $sub -d 192.168.0.0/16 -m conntrack ! --ctstate RELATED,ESTABLISHED -j DROP" \
      "INPUT -s $sub -m conntrack ! --ctstate RELATED,ESTABLISHED -j DROP"; do
      eval "iptables -I $rule"
      FW_RULES="$FW_RULES
$rule"
    done
  done
  log "Rules applied for each organisation subnet:"
  log ""
  log '```'
  printf '%s\n' "$FW_RULES" | sed '/^$/d' | sed 's/^/iptables -I /' | tee -a "$REPORT" >/dev/null
  log '```'
  log ""
  isolation "With the proposed rules"
else
  log "_Firewall rules not tested: run with \`--firewall\`._"
  log ""
fi

# ---------------------------------------------------------------------------------------
# 2. Speed: runc against runsc.

say "== benchmarks ($RUNTIMES)"
log "## 2. Speed"
log ""
log "Server side under each runtime, client side on runc, ${SECS}s per test, server limited to 1 CPU and 1 GB like a plan size."
log ""
log "| Test | $(echo $RUNTIMES | sed 's/ / | /g') |"
log "|---|$(for _ in $RUNTIMES; do printf -- '---|'; done)"

LIMITS="--cpus 1 --memory 1g"
results=""
put() { results="$results
$1 $2 $3"; }
get() { printf '%s\n' "$results" | awk -v t="$1" -v r="$2" '$1==t && $2==r {$1=$2=""; sub(/^ +/, ""); print}'; }

for rt in $RUNTIMES; do
  say "-- $rt"

  # Container start: create + start + exit of a trivial container.
  start=$(ms)
  for _ in 1 2 3 4 5; do run --rm --runtime "$rt" "$TOOLS_IMAGE" true; done
  put start "$rt" "$(( ($(ms) - start) / 5 )) ms"

  # HTTP: nginx static page, keep-alive, 50 clients.
  run -d --name "spike-web-$rt" --runtime "$rt" $LIMITS --network "$NET_A" "$WEB_IMAGE" >/dev/null
  sleep 2
  rps=$(tools "ab -q -k -c 50 -n $REQS http://spike-web-$rt/ 2>/dev/null | awk '/Requests per second/ {print int(\$4)}'")
  put http "$rt" "${rps:-failed} req/s"
  docker rm -f "spike-web-$rt" >/dev/null

  # PostgreSQL: pgbench TPC-B, 10 clients.
  run -d --name "spike-pg-$rt" --runtime "$rt" $LIMITS --network "$NET_A" \
    -e POSTGRES_PASSWORD=spike -e POSTGRES_DB=bench "$PG_IMAGE" >/dev/null
  for _ in $(seq 60); do docker exec "spike-pg-$rt" pg_isready -q -U postgres 2>/dev/null && break; sleep 1; done
  sleep 2
  tps=$(run --rm --network "$NET_A" -e PGPASSWORD=spike "$PG_IMAGE" sh -c "pgbench -q -i -s $PG_SCALE -h spike-pg-$rt -U postgres bench >/dev/null 2>&1 &&
    pgbench -c 10 -j 2 -T $SECS -h spike-pg-$rt -U postgres bench 2>/dev/null | awk '/^tps/ {print int(\$3)}'")
  put postgres "$rt" "${tps:-failed} tps"
  docker rm -f "spike-pg-$rt" >/dev/null

  # MariaDB: mariadb-slap mixed load, 10 clients.
  run -d --name "spike-maria-$rt" --runtime "$rt" $LIMITS --network "$NET_A" \
    -e MARIADB_ROOT_PASSWORD=spike "$MARIA_IMAGE" >/dev/null
  for _ in $(seq 90); do docker exec "spike-maria-$rt" healthcheck.sh --connect >/dev/null 2>&1 && break; sleep 1; done
  sleep 2
  secs=$(run --rm --network "$NET_A" "$MARIA_IMAGE" sh -c "mariadb-slap -h spike-maria-$rt -uroot -pspike --skip-ssl --concurrency=10 --iterations=3 \
    --number-of-queries=$((REQS / 5)) --auto-generate-sql --auto-generate-sql-load-type=mixed 2>/dev/null |
    awk '/Average number of seconds/ {print \$(NF-1)}'")
  put mariadb "$rt" "${secs:-failed} s per run (lower is better)"
  docker rm -f "spike-maria-$rt" >/dev/null

  # Disk: 4k random writes with fsync, as a database does, on a volume.
  vol=$(docker volume create --label "$LABEL")
  iops=$(run --rm --runtime "$rt" $LIMITS -v "$vol:/data" dokyr-spike-tools sh -c \
    "fio --name=w --directory=/data --rw=randwrite --bs=4k --size=256m --fsync=1 --runtime=$SECS --time_based --output-format=terse --terse-version=3 2>/dev/null |
     cut -d';' -f49")
  put disk "$rt" "${iops:-failed} IOPS"
  docker volume rm "$vol" >/dev/null
done

for t in start http postgres mariadb disk; do
  case $t in
    start) name="Container start (create, run, exit)" ;;
    http) name="HTTP, nginx static, 50 clients" ;;
    postgres) name="PostgreSQL 17, pgbench scale $PG_SCALE, 10 clients" ;;
    mariadb) name="MariaDB 11.8, mariadb-slap mixed, 10 clients" ;;
    disk) name="Disk, 4k random write + fsync" ;;
  esac
  line="$name"
  for rt in $RUNTIMES; do line="$line | $(get "$t" "$rt")"; done
  row "$line"
done
log ""

# ---------------------------------------------------------------------------------------
# 3. Builds: rootless BuildKit inside each runtime.

say "== builds"
log "## 3. Rootless BuildKit"
log ""
log "| Runtime | Result |"
log "|---|---|"
for rt in $RUNTIMES; do
  # No --privileged: what a customer's builder would get. Seccomp and AppArmor off only
  # under runc, as BuildKit's rootless docs require; gVisor is the sandbox under runsc.
  extra=""
  [ "$rt" = runc ] && extra="--security-opt seccomp=unconfined --security-opt apparmor=unconfined"
  out=$(run --rm --runtime "$rt" $extra $LIMITS -e BUILDKITD_FLAGS=--oci-worker-no-process-sandbox --entrypoint sh "$BUILDKIT_IMAGE" -c '
    mkdir -p /tmp/ctx && cd /tmp/ctx &&
    printf "FROM alpine:3.22\nRUN echo built > /built && apk add --no-cache curl >/dev/null\n" > Dockerfile &&
    buildctl-daemonless.sh build --frontend dockerfile.v0 --local context=. --local dockerfile=. --output type=oci,dest=/tmp/out.tar >/tmp/log 2>&1 &&
    echo "built, $(du -h /tmp/out.tar | cut -f1)" || { echo "failed:"; tail -5 /tmp/log; }' 2>&1 | tail -6 | tr '\n' ' ' | sed 's/|/\\|/g')
  row "$rt | ${out:-no output}"
done
log ""

log "## Reading this"
log ""
log "- Isolation rows marked **NO** are holes the multi-tenant work must close before strangers share the server."
log "- gVisor's cost is mostly system calls and I/O: expect HTTP and CPU work near runc, databases and fsync-heavy disk slower. The design's open question 4 (databases under runc or runsc) is decided from the PostgreSQL, MariaDB and disk rows."
log "- If rootless BuildKit fails under runsc, builds go to a separate build VM (design section 2, Builds)."

say ""
say "Report: $REPORT"
