#!/bin/sh
# Starts the panel in the development container (dev/api.Dockerfile): compile, migrate, serve.
# compose.yaml sets the environment.
set -eu
data=$DOKYR_DATA_DIR
db=${DATABASE_URL#sqlite:}

# A container that exits cannot receive the edit that fixes it, so wait for the restart.
if ! go build -o /usr/local/bin/panel .; then
  echo "dev-api: the panel does not compile; waiting for the next edit" >&2
  trap 'exit 0' TERM INT
  while :; do sleep 1; done
fi

# One key per data volume: a new one would sign everybody out.
[ -s "$data/app.key" ] || (umask 077 && head -c 32 /dev/urandom | base64 >"$data/app.key")
APP_KEY="base64:$(cat "$data/app.key")"
export APP_KEY

# The pages load their scripts from the Vite container, whose hot file is not in this one.
printf '%s' "$VITE_DEV_URL" >public/hot

# `migrate` takes no backup of its own: keep a copy of the database from before each change.
mkdir -p "$data/backups"
chmod 700 "$data/backups"
copy=$data/backups/pre-migrate.tmp
rm -f "$copy"
[ ! -s "$db" ] || sqlite3 "$db" "VACUUM INTO '$copy'"
out=$(panel migrate 2>&1) || { printf '%s\n' "$out"; exit 1; }
printf '%s\n' "$out"
case $out in
  *"No pending migrations"*) rm -f "$copy" ;;
  *) [ ! -f "$copy" ] || mv "$copy" "$data/backups/pre-migrate-$(date -u +%Y%m%dT%H%M%SZ).db" ;;
esac

exec panel
